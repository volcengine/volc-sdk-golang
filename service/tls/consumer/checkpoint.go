package consumer

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-kit/kit/log"
	"github.com/go-kit/kit/log/level"
	"github.com/volcengine/volc-sdk-golang/service/tls"
)

type checkpointManager struct {
	logger log.Logger
	conf   *Config
	client tls.Client

	mapLock        *sync.RWMutex
	checkpointMap  map[string]*checkpointInfo
	assignments    atomic.Value // immutable map[string]uint64, read without blocking callbacks on mapLock
	nextAssignment uint64
	uploadKey      string
	uploadDone     chan struct{}
	commitCh       <-chan struct{}
	stopCh         chan struct{}

	// Observer-only O(1) queue facts. They are updated only while collection is
	// enabled and initialized from checkpointMap on a runtime Off -> On change.
	pendingCount  int64
	highWatermark int64

	stats *consumerStatsState
}

func (c *checkpointManager) run(ctx context.Context, wg *sync.WaitGroup) {
	_ = level.Info(c.logger).Log("msg", "checkpoint manager start")
	if c.stats != nil {
		c.stats.incCheckpointRunning()
		defer c.stats.decCheckpointRunning()
	}
	defer wg.Done()

	uploadCheckpointTicker := time.NewTicker(time.Duration(c.conf.FlushCheckpointIntervalSecond) * time.Second)
	defer uploadCheckpointTicker.Stop()

	for {
		select {
		case <-c.stopCh:
			c.uploadCheckpoint()
			_ = level.Info(c.logger).Log("msg", "checkpoint manager quit")
			return
		case <-c.commitCh:
			c.uploadCheckpoint()
		case <-uploadCheckpointTicker.C:
			c.uploadCheckpoint()
		}
	}
}

func shardKey(shard *tls.ConsumeShard) string {
	return fmt.Sprintf("%s%s%d", shard.TopicID, Delimiter, shard.ShardID)
}

// Revoke pending writes at heartbeat time. A shard can leave and return
// between scheduler ticks, even though both ticks see the same shard list.
func (c *checkpointManager) updateAssignments(shards []*tls.ConsumeShard) {
	next := make(map[string]uint64, len(shards))
	c.mapLock.Lock()
	defer c.mapLock.Unlock()
	previous := c.currentAssignments()
	for _, shard := range shards {
		if shard == nil {
			continue
		}
		key := shardKey(shard)
		id := previous[key]
		if id == 0 {
			c.nextAssignment++
			id = c.nextAssignment
		}
		next[key] = id
	}
	for key, pending := range c.checkpointMap {
		if next[key] != pending.assignment {
			c.removeCheckpointLocked(key)
		}
	}
	c.assignments.Store(next)
}

func (c *checkpointManager) currentAssignments() map[string]uint64 {
	assignments, _ := c.assignments.Load().(map[string]uint64)
	return assignments
}

func (c *checkpointManager) ownsAssignment(key string, id uint64) bool {
	current := c.currentAssignments()
	// Before the first heartbeat there is no assignment snapshot. An empty
	// snapshot, in contrast, explicitly revokes every shard.
	return current == nil || (id != 0 && current[key] == id)
}

func (c *checkpointManager) addCheckpoint(worker *logConsumer, cursor string) bool {
	c.mapLock.Lock()
	defer c.mapLock.Unlock()

	key := shardKey(worker.shard)
	if atomic.LoadInt32(&worker.retired) == 1 || !c.ownsAssignment(key, worker.assignment) {
		return false
	}
	_, existed := c.checkpointMap[key]
	c.checkpointMap[key] = &checkpointInfo{shardInfo: worker.shard, checkpoint: cursor, assignment: worker.assignment}
	if !existed && c.stats != nil && c.stats.gaugesTracked() {
		current := atomic.AddInt64(&c.pendingCount, 1)
		c.observeHighWatermark(current)
	}
	return true
}

func (c *checkpointManager) discardWorker(worker *logConsumer) {
	c.mapLock.Lock()
	defer c.mapLock.Unlock()
	if atomic.LoadInt32(&worker.retired) == 1 {
		// An expired response can arrive after the scheduler revoked this worker.
		return
	}
	worker.markRetired()
	key := shardKey(worker.shard)
	if pending := c.checkpointMap[key]; pending != nil && pending.assignment == worker.assignment {
		c.removeCheckpointLocked(key)
	}
}

func (c *checkpointManager) removeCheckpointLocked(key string) {
	delete(c.checkpointMap, key)
	if c.stats != nil && c.stats.gaugesTracked() {
		decrementPositiveInt64(&c.pendingCount, 1)
	}
}

func (c *checkpointManager) waitForUpload(ctx context.Context, shard *tls.ConsumeShard) error {
	c.mapLock.RLock()
	uploadKey, done := c.uploadKey, c.uploadDone
	c.mapLock.RUnlock()
	if uploadKey == shardKey(shard) {
		select {
		case <-ctx.Done():
		case <-done:
		}
	}
	return ctx.Err()
}

func (c *checkpointManager) uploadCheckpoint() {
	c.mapLock.RLock()
	checkpointSnapshot := make(map[string]*checkpointInfo, len(c.checkpointMap))
	for k, checkpoint := range c.checkpointMap {
		checkpointSnapshot[k] = checkpoint
	}
	c.mapLock.RUnlock()

	// checkpoint_call_duration: time for each ModifyCheckPoint call (incl. retry).
	// time.Now() only when latency is on.
	for k, checkpoint := range checkpointSnapshot {
		c.mapLock.Lock()
		if c.checkpointMap[k] != checkpoint || !c.ownsAssignment(k, checkpoint.assignment) {
			c.mapLock.Unlock()
			continue
		}
		// Mark the upload in flight in the same critical section as validating
		// the queued checkpoint. A new worker for this shard waits before reading.
		c.uploadKey, c.uploadDone = k, make(chan struct{})
		c.mapLock.Unlock()

		var generation uint64
		if c.stats != nil {
			generation = c.stats.beginCheckpointCall()
		}
		var ckptStart time.Time
		var latencyGeneration uint64
		if c.stats != nil {
			latencyGeneration = c.stats.currentDetailedGeneration()
		}
		if latencyGeneration != 0 {
			ckptStart = c.stats.nowFunc()
		}
		_, err := c.client.ModifyCheckPoint(&tls.ModifyCheckPointRequest{
			ProjectID:         c.conf.ProjectID,
			TopicID:           checkpoint.shardInfo.TopicID,
			ConsumerGroupName: c.conf.ConsumerGroupName,
			ShardID:           checkpoint.shardInfo.ShardID,
			Checkpoint:        checkpoint.checkpoint,
		})
		if err != nil {
			_ = level.Error(c.logger).Log("msg", "upload checkpoint failed", "topic", checkpoint.shardInfo.TopicID, "shard", checkpoint.shardInfo.ShardID, "checkpoint", checkpoint.checkpoint, "error", err.Error())
		}
		if c.stats != nil {
			c.stats.finishCheckpointCall(generation, err != nil)
		}
		if c.stats != nil && c.stats.detailedGenerationEnabled(latencyGeneration) {
			c.stats.checkpointCallDuration.observeSince(ckptStart, c.stats.nowFunc)
		}
		c.mapLock.Lock()
		if err == nil && c.checkpointMap[k] == checkpoint {
			c.removeCheckpointLocked(k)
		}
		close(c.uploadDone)
		c.uploadKey, c.uploadDone = "", nil
		c.mapLock.Unlock()
	}
}

// snapshot returns pre-aggregated queue facts without touching checkpointMap,
// so GetStats latency is independent of checkpoint backlog size.
func (c *checkpointManager) snapshot() *queueMeasurements {
	return &queueMeasurements{
		CurrentItems:       uint64(maxInt64(atomic.LoadInt64(&c.pendingCount), 0)),
		HighWatermarkItems: uint64(maxInt64(atomic.LoadInt64(&c.highWatermark), 0)),
		Bounded:            false,
	}
}

func (c *checkpointManager) observeCurrentHighWatermark() {
	if c == nil {
		return
	}
	c.mapLock.Lock()
	defer c.mapLock.Unlock()
	current := int64(len(c.checkpointMap))
	atomic.StoreInt64(&c.pendingCount, current)
	// Collection is already published at this point. An add that raced before
	// this lock may therefore have observed a transient depth greater than the
	// current map length. Preserve that valid peak instead of overwriting it.
	c.observeHighWatermark(current)
}

func (c *checkpointManager) resetObservation() {
	if c == nil {
		return
	}
	c.mapLock.Lock()
	atomic.StoreInt64(&c.pendingCount, 0)
	atomic.StoreInt64(&c.highWatermark, 0)
	c.mapLock.Unlock()
}

func (c *checkpointManager) observeHighWatermark(value int64) {
	for {
		current := atomic.LoadInt64(&c.highWatermark)
		if value <= current || atomic.CompareAndSwapInt64(&c.highWatermark, current, value) {
			return
		}
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

type checkpointInfo struct {
	shardInfo  *tls.ConsumeShard
	checkpoint string
	assignment uint64
}

func newCheckpointManager(logger log.Logger, conf *Config, client tls.Client, commitCh chan struct{}, stats *consumerStatsState) *checkpointManager {
	return &checkpointManager{
		logger:        logger,
		conf:          conf,
		client:        client,
		mapLock:       &sync.RWMutex{},
		checkpointMap: make(map[string]*checkpointInfo),
		commitCh:      commitCh,
		stopCh:        make(chan struct{}),
		stats:         stats,
	}
}
