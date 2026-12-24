package consumer

import (
	"context"
	"errors"
	"net/http"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-kit/kit/log"
	"github.com/go-kit/kit/log/level"
	"github.com/volcengine/volc-sdk-golang/service/tls"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

var (
	errBusy             = errors.New("server is busy")
	errHeartbeatExpired = errors.New("heartbeat expired")
)

type logConsumer struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     *sync.WaitGroup
	client tls.Client
	logger log.Logger

	conf               *Config
	statusLock         *sync.RWMutex
	status             int
	shard              *tls.ConsumeShard
	assignment         uint64
	consumeFunc        func(topicID string, shardID int, l *pb.LogGroupList)
	checkpoint         *checkpointManager
	heartbeatRestartCh chan<- struct{}
	commitCh           chan<- struct{}

	nextCheckpoint            string
	batchCheckpoint           string
	currLogGroupList          *pb.LogGroupList
	lastBackoffTime           time.Time
	dispatchStartTime         time.Time // set when batch handed to SDK; read by consume via statusLock happens-before
	dispatchLatencyGeneration uint64

	// Protected by statusLock. Preserve the old callback slot and the time
	// spent in a slow callback without retaining a successfully delivered page.
	consumeTickPending bool
	resumeAt           time.Time

	stats *consumerStatsState

	// retired is set to 1 (atomically) when the worker is removed from
	// workerMap by rebalance or shutdown. An in-flight task that observes
	// retired must not leave a held/ready batch; it calls
	// releaseHeldBatchIfAny() on exit. Constant-space per worker.
	retired int32

	// held is 1 when this worker currently holds a fetched, not-yet-consumed
	// batch (i.e. it has incremented the global heldBatchRefs/readyToProcess
	// counters). releaseHeldBatch() uses a CAS on held 1->0 to decrement the
	// global counters exactly once per batch; both consume() (normal pickup)
	// and releaseHeldBatchIfAny() (rebalance/shutdown/retired-exit) funnel
	// through it, so concurrent release attempts cannot double-decrement.
	held           int32
	heldGeneration uint64
}

func (lc *logConsumer) run() {
	switch lc.statusForTick(time.Now()) {
	case pending:
		lc.setStatus(initializing)
		lc.wg.Add(1)
		go lc.runWithStatus(lc.init, readyToFetch, pending, pending, nop)
	case initializing:
	case readyToFetch:
		lc.setStatus(fetching)
		lc.wg.Add(1)
		go lc.fetchAndConsume()
	case fetching:
	case readyToConsume:
		lc.setStatus(consuming)
		lc.wg.Add(1)
		go lc.runWithStatus(lc.consume, readyToFetch, readyToConsume, readyToConsume, nop)
	case consuming:
	case backoff:
		lc.wg.Add(1)
		go lc.runWithStatus(lc.backoff, readyToFetch, nop, backoff, backoff)
	case waitForRestart:
	}
}

func (lc *logConsumer) statusForTick(now time.Time) int {
	lc.statusLock.Lock()
	defer lc.statusLock.Unlock()
	if lc.consumeTickPending {
		lc.consumeTickPending = false
		if lc.status == consuming {
			// The old scheduler would have started this callback now.
			lc.resumeAt = now
		}
		return nop
	}
	if now.Before(lc.resumeAt) {
		return nop
	}
	return lc.status
}

func (lc *logConsumer) fetchAndConsume() {
	defer lc.wg.Done()
	if lc.stats != nil {
		defer lc.releaseIfRetired()
	}
	if lc.ctx.Err() != nil {
		return
	}
	if next := lc.step(lc.fetchData, readyToConsume, readyToFetch, readyToFetch, backoff); next != readyToConsume {
		lc.setStatus(next)
		return
	}

	lc.statusLock.Lock()
	lc.status = consuming
	lc.consumeTickPending = true
	lc.resumeAt = time.Time{}
	lc.statusLock.Unlock()

	started := time.Now()
	next := lc.step(lc.consume, readyToFetch, readyToConsume, readyToConsume, nop)
	elapsed := time.Since(started)

	lc.statusLock.Lock()
	if !lc.resumeAt.IsZero() {
		lc.resumeAt = lc.resumeAt.Add(elapsed)
	}
	lc.status = next
	lc.statusLock.Unlock()
}

// markRetired flags the worker as removed from workerMap. Called under
// stateMu during rebalance/shutdown. After this is set, any in-flight task
// that holds a batch will release it on exit (see releaseIfRetired).
func (lc *logConsumer) markRetired() {
	atomic.StoreInt32(&lc.retired, 1)
}

func (lc *logConsumer) retire() {
	lc.checkpoint.discardWorker(lc)
	lc.cancel()
	lc.releaseHeldBatchIfAny()
}

// releaseIfRetired is deferred in every worker task goroutine. If the worker
// was retired (removed by rebalance/shutdown) while the task ran, the task
// may have left a held/ready batch that will never be consumed — release it
// idempotently so the global counters stay balanced. No-op if not retired.
func (lc *logConsumer) releaseIfRetired() {
	if atomic.LoadInt32(&lc.retired) == 1 {
		lc.releaseHeldBatchIfAny()
	}
}

// Both worker entry points release retired batches before signaling completion.
func (lc *logConsumer) runWithStatus(f func() error, ifDone int, ifErr int, ifPanic int, ifBusy int) {
	defer lc.wg.Done()
	if lc.stats != nil {
		defer lc.releaseIfRetired()
	}
	if lc.ctx.Err() != nil {
		return
	}
	lc.setStatus(lc.step(f, ifDone, ifErr, ifPanic, ifBusy))
}

// Keep recovery local to the stage: fetch failures retry the cursor, while
// callback failures retain the same page. Older Go versions recover panic(nil)
// with a nil value, so establish the retry state before invoking f.
func (lc *logConsumer) step(f func() error, ifDone, ifErr, ifPanic, ifBusy int) (next int) {
	next = ifPanic
	defer func() {
		if r := recover(); r != nil {
			_ = level.Error(lc.logger).Log("panic", "consumer worker panic. info: "+string(debug.Stack()))
		}
	}()

	if err := f(); err != nil {
		switch err {
		case errBusy:
			return ifBusy
		case errHeartbeatExpired:
			return waitForRestart
		default:
			return ifErr
		}
	}
	return ifDone
}

func (lc *logConsumer) setStatus(status int) {
	lc.statusLock.Lock()
	defer lc.statusLock.Unlock()

	oldStatus := lc.status
	lc.status = status
	if oldStatus != backoff && status == backoff && lc.stats != nil {
		lc.stats.incBackoffEvents()
	}
}

func (lc *logConsumer) loadStatus() int {
	lc.statusLock.RLock()
	defer lc.statusLock.RUnlock()

	return lc.status
}

func (lc *logConsumer) init() error {
	if err := lc.checkpoint.waitForUpload(lc.ctx, lc.shard); err != nil {
		return err
	}
	checkpointResp, err := lc.client.DescribeCheckPoint(&tls.DescribeCheckPointRequest{
		ProjectID:         lc.conf.ProjectID,
		TopicID:           lc.shard.TopicID,
		ConsumerGroupName: lc.conf.ConsumerGroupName,
		ShardID:           lc.shard.ShardID,
	})
	if err != nil {
		_ = level.Error(lc.logger).Log("msg", "init get checkpoint failed", "topic", lc.shard.TopicID, "shard", lc.shard.ShardID, "error", err.Error())

		return err
	}

	if len(checkpointResp.Checkpoint) != 0 {
		lc.nextCheckpoint = checkpointResp.Checkpoint

		return nil
	}

	descCursorResp, err := lc.client.DescribeCursor(&tls.DescribeCursorRequest{
		TopicID: lc.shard.TopicID,
		ShardID: lc.shard.ShardID,
		From:    lc.conf.ConsumeFrom,
	})
	if err != nil {
		_ = level.Error(lc.logger).Log("msg", "init get cursor failed", "topic", lc.shard.TopicID, "shard", lc.shard.ShardID, "from", lc.conf.ConsumeFrom, "error", err.Error())

		return err
	}

	lc.nextCheckpoint = descCursorResp.Cursor
	lc.lastBackoffTime = time.Time{}

	return nil
}

func (lc *logConsumer) fetchData() error {
	compressType := lc.conf.CompressType
	consumeReq := tls.ConsumeLogsRequest{
		TopicID:           lc.shard.TopicID,
		ShardID:           lc.shard.ShardID,
		Cursor:            lc.nextCheckpoint,
		LogGroupCount:     &lc.conf.MaxFetchLogGroupCount,
		LogSize:           lc.conf.MaxFetchLogSize,
		LogCount:          lc.conf.MaxFetchLogCount,
		Compression:       &compressType,
		ConsumerGroupName: &lc.conf.ConsumerGroupName,
		ConsumerName:      &lc.conf.ConsumerName,
		Original:          lc.conf.Original && lc.conf.ProcessorID == "",
		ProcessorID:       lc.conf.ProcessorID,
	}

	_ = level.Debug(lc.logger).Log("msg", "fetch start", "topic", lc.shard.TopicID, "shard", lc.shard.ShardID, "req_cursor", consumeReq.Cursor, "count_req", lc.conf.MaxFetchLogGroupCount, "compress", compressType, "original", consumeReq.Original)

	fetchResp, err, fetchGeneration := lc.fetch(&consumeReq)
	if err != nil && fetchResp != nil && consumeReq.Original && lc.ctx.Err() == nil {
		if clientErr := tls.NewClientError(err); clientErr.HTTPCode == -1 && clientErr.Code == tls.ErrInvalidContent {
			if !lc.conf.DisableSkipInvalidOriginalFrame && len(fetchResp.InvalidOriginalFrames) != 0 &&
				fetchResp.Cursor != "" && fetchResp.Cursor != consumeReq.Cursor {
				lc.logSkippedFrames(consumeReq.Cursor, fetchResp)
				err = nil
			} else {
				// Incomplete pages have no trusted partial result. Only the
				// ordinary response can authorize progress from this cursor.
				_ = level.Warn(lc.logger).Log("msg", "retry invalid original data using ConsumeLogs", "topic", lc.shard.TopicID, "shard", lc.shard.ShardID, "req_cursor", consumeReq.Cursor, "request_id", clientErr.RequestID, "error", clientErr.Message)
				consumeReq.Original = false
				fetchResp, err, fetchGeneration = lc.fetch(&consumeReq)
			}
		}
	}
	if err != nil {
		clientErr := tls.NewClientError(err)
		if clientErr.HTTPCode == http.StatusTooManyRequests {
			lc.lastBackoffTime = time.Now()
			return errBusy
		}

		if clientErr.Code == tls.ErrConsumerHeartbeatExpired {
			// The server has rejected this worker's assignment. Discard its
			// pending cursor before asking the heartbeat and checkpoint loops to run.
			lc.checkpoint.discardWorker(lc)
			// Both channels are unbuffered and their receivers (heartbeat runner
			// / checkpoint manager) may have exited after Stop() cancelled the
			// runtime context. A blocking send here would wedge the worker
			// forever, so workerWG never drains and Stop() never finalizes.
			// Make the sends cancel-aware: if the context is done, abort and
			// return errHeartbeatExpired so the worker exits cleanly.
			select {
			case lc.heartbeatRestartCh <- struct{}{}:
			case <-lc.ctx.Done():
				return errHeartbeatExpired
			}
			select {
			case lc.commitCh <- struct{}{}:
			case <-lc.ctx.Done():
				return errHeartbeatExpired
			}
			return errHeartbeatExpired
		}

		_ = level.Error(lc.logger).Log("msg", "fetch failed", "topic", lc.shard.TopicID, "shard", lc.shard.ShardID, "req_cursor", lc.nextCheckpoint, "compress", compressType, "original", consumeReq.Original, "http_code", clientErr.HTTPCode, "code", clientErr.Code, "error", err.Error())

		return err
	}

	if err := lc.ctx.Err(); err != nil {
		return err
	}
	lc.currLogGroupList = fetchResp.Logs
	// dispatch_delay start: batch handed to SDK. Set before status change
	// (statusLock provides happens-before for consume to read). time.Now()
	// only when latency is on.
	var dispatchGeneration uint64
	if lc.stats != nil {
		dispatchGeneration = lc.stats.currentDetailedGeneration()
	}
	if dispatchGeneration != 0 {
		lc.dispatchStartTime = lc.stats.nowFunc()
		lc.dispatchLatencyGeneration = dispatchGeneration
	} else {
		lc.dispatchStartTime = time.Time{}
		lc.dispatchLatencyGeneration = 0
	}
	lc.batchCheckpoint = ""
	if fetchResp.Cursor != "" && fetchResp.Cursor != consumeReq.Cursor {
		lc.nextCheckpoint = fetchResp.Cursor
		lc.batchCheckpoint = fetchResp.Cursor
	}
	if len(lc.currLogGroupList.GetLogGroups()) == 0 {
		lc.enqueueCheckpoint()
	}
	if lc.stats != nil && fetchResp.Logs != nil {
		groups := int64(len(fetchResp.Logs.LogGroups))
		var logs int64
		for _, lg := range fetchResp.Logs.LogGroups {
			logs += int64(len(lg.Logs))
		}
		lc.stats.addFetchedFor(fetchGeneration, groups, logs)
		// Worker now holds a batch and is ready to process. Only non-empty
		// batches are held; consume() returns early on empty batches and
		// would otherwise never balance these counters.
		if groups > 0 {
			if lc.stats.generationEnabled(fetchGeneration) {
				lc.stats.incHeldBatchRefs()
				lc.stats.incReadyToProcess()
				atomic.StoreUint64(&lc.heldGeneration, fetchGeneration)
				atomic.StoreInt32(&lc.held, 1)
			}
		}
	}
	_ = level.Debug(lc.logger).Log("msg", "fetch ok", "topic", lc.shard.TopicID, "shard", lc.shard.ShardID, "req_cursor", consumeReq.Cursor, "resp_count", fetchResp.Count, "resp_cursor", fetchResp.Cursor)

	return nil
}

// Log once per page, including the first bad frame for diagnosis. Counts
// come from frame metadata and may be missing or invalid.
func (lc *logConsumer) logSkippedFrames(cursor string, resp *tls.ConsumeLogsResponse) {
	first := resp.InvalidOriginalFrames[0]
	var skipped int64
	for _, frame := range resp.InvalidOriginalFrames {
		if frame.LogCount > 0 {
			skipped += int64(frame.LogCount)
		}
	}
	_ = level.Warn(lc.logger).Log("msg", "skip invalid original log frames",
		"topic", lc.shard.TopicID, "shard", lc.shard.ShardID, "request_id", resp.RequestID,
		"req_cursor", cursor, "resp_cursor", resp.Cursor, "resp_count", resp.Count,
		"invalid_frame_count", len(resp.InvalidOriginalFrames), "skipped_log_count", skipped,
		"first_invalid_frame_index", first.Index, "first_invalid_frame_cursor", first.Cursor,
		"compress", first.CompressType, "origin_len", first.OriginLen, "log_count", first.LogCount, "error", first.Err)
}

// Observe each ConsumeLogs call, including the normal-route fallback.
func (lc *logConsumer) fetch(req *tls.ConsumeLogsRequest) (*tls.ConsumeLogsResponse, error, uint64) {
	if lc.stats == nil {
		resp, err := lc.client.ConsumeLogs(req)
		return resp, err, 0
	}
	generation := lc.stats.beginFetchCall()
	failed := true
	defer func() { lc.stats.finishFetchCall(generation, failed) }()

	latencyGeneration := lc.stats.currentDetailedGeneration()
	var start time.Time
	if latencyGeneration != 0 {
		start = lc.stats.nowFunc()
	}
	resp, err := lc.client.ConsumeLogs(req)
	if lc.stats.detailedGenerationEnabled(latencyGeneration) {
		lc.stats.fetchCallDuration.observeSince(start, lc.stats.nowFunc)
	}
	failed = err != nil
	return resp, err, generation
}

func (lc *logConsumer) consume() error {
	if lc.currLogGroupList == nil {
		return nil
	}

	if len(lc.currLogGroupList.LogGroups) == 0 {
		return nil
	}

	// Picking up the held batch for processing: no longer "held" or "ready".
	// Funnel through releaseHeldBatch() so consume() competes with the
	// rebalance/shutdown/retired-exit path on the same CAS 1->0. Exactly one
	// winner decrements the global counters per batch; if rebalance already
	// released the batch, this CAS fails and consume() must NOT decrement
	// again (no double-decrement / underflow).
	lc.releaseHeldBatch()
	if lc.ctx.Err() != nil || atomic.LoadInt32(&lc.retired) != 0 || !lc.checkpoint.ownsAssignment(shardKey(lc.shard), lc.assignment) {
		lc.currLogGroupList = nil
		lc.batchCheckpoint = ""
		return errHeartbeatExpired
	}

	// dispatch_delay: time from batch handed to SDK to process callback start.
	// Read dispatchStartTime (set by fetchData, published via statusLock
	// happens-before), observe, then clear to avoid stale value for next batch.
	if lc.stats != nil && lc.stats.detailedGenerationEnabled(lc.dispatchLatencyGeneration) &&
		!lc.dispatchStartTime.IsZero() {
		lc.stats.dispatchDelay.observeSince(lc.dispatchStartTime, lc.stats.nowFunc)
	}
	lc.dispatchStartTime = time.Time{}
	lc.dispatchLatencyGeneration = 0

	// process_duration: time for user callback ONLY (not terminal accounting/
	// addCheckpoint). Private method scopes the defer to consumeFunc; defer
	// still observes on panic (defer runs during panic unwind). No closure
	// allocation: method receiver is existing pointer, defer args evaluated
	// at registration (no capture).
	groups := int64(len(lc.currLogGroupList.LogGroups))
	var logs int64
	for _, group := range lc.currLogGroupList.LogGroups {
		logs += int64(len(group.Logs))
	}
	lc.processCurrentBatch(groups, logs)
	lc.enqueueCheckpoint()

	// Drop only the worker's reference to the page after the user callback and
	// checkpoint enqueue have both succeeded. The callback may retain the same
	// pointer itself; clearing this field never clears user-owned data. A panic
	// unwinds before this point, so the page stays attached and is redelivered
	// on retry. Empty pages return early above and keep their existing handling.
	lc.currLogGroupList = nil

	return nil
}

func (lc *logConsumer) enqueueCheckpoint() {
	if lc.batchCheckpoint != "" && lc.checkpoint.addCheckpoint(lc, lc.batchCheckpoint) {
		_ = level.Debug(lc.logger).Log("msg", "checkpoint enqueue", "topic", lc.shard.TopicID, "shard", lc.shard.ShardID, "checkpoint", lc.batchCheckpoint)
	}
	lc.batchCheckpoint = ""
}

// processCurrentBatch scopes process in-flight and outcome facts to the user
// callback. The deferred finish also records a failure if the callback panics;
// checkpoint bookkeeping is deliberately outside this boundary.
func (lc *logConsumer) processCurrentBatch(groups, logs int64) {
	var processGeneration uint64
	processSucceeded := false
	if lc.stats != nil {
		processGeneration = lc.stats.beginProcessAttempt()
		defer func() {
			lc.stats.finishProcessAttempt(processGeneration, groups, logs, processSucceeded)
		}()
	}
	var processLatencyGeneration uint64
	if lc.stats != nil {
		processLatencyGeneration = lc.stats.currentDetailedGeneration()
	}
	lc.consumeWithTiming(processLatencyGeneration)
	processSucceeded = true
}

// consumeWithTiming invokes consumeFunc, optionally measuring process_duration.
// The defer is scoped to this method so it times ONLY the callback (not
// terminal accounting/checkpoint work which run in the caller). On panic the
// defer still observes (defer runs during unwind). No closure allocation:
// lc is the existing receiver pointer, procStart is passed to defer by value.
func (lc *logConsumer) consumeWithTiming(latencyGeneration uint64) {
	if latencyGeneration == 0 {
		lc.consumeFunc(lc.shard.TopicID, lc.shard.ShardID, lc.currLogGroupList)
		return
	}
	procStart := lc.stats.nowFunc()
	defer lc.observeProcessDuration(procStart, latencyGeneration)
	lc.consumeFunc(lc.shard.TopicID, lc.shard.ShardID, lc.currLogGroupList)
}

func (lc *logConsumer) observeProcessDuration(start time.Time, generation uint64) {
	if lc.stats != nil && lc.stats.detailedGenerationEnabled(generation) {
		lc.stats.processDuration.observeSince(start, lc.stats.nowFunc)
	}
}

// releaseHeldBatch atomically claims ownership of releasing the held batch by
// CAS-ing the per-worker `held` flag 1->0. The winner — exactly one of normal
// consume pickup, rebalance, shutdown, or a retired task's exit path —
// decrements the global heldBatchRefs/readyToProcess counters once. Returns
// true if this call won the CAS and decremented; false if held was already 0
// (batch already released by a concurrent path, or never held). This is the
// single release path: both consume() and releaseHeldBatchIfAny() funnel
// through it so concurrent release attempts cannot double-decrement (which
// would underflow the uint64 counters read by GetStats).
func (lc *logConsumer) releaseHeldBatch() bool {
	if lc.stats == nil {
		return false
	}
	if !atomic.CompareAndSwapInt32(&lc.held, 1, 0) {
		return false // no batch currently held, or already released
	}
	generation := atomic.LoadUint64(&lc.heldGeneration)
	if lc.stats.generationEnabled(generation) {
		lc.stats.decHeldBatchRefs()
		lc.stats.decReadyToProcess()
	}
	return true
}

// releaseHeldBatchIfAny balances the held-batch counters when a worker is
// removed (rebalance/shutdown) before it could consume its fetched batch, or
// when a retired worker's task exits having just fetched a batch that will
// never be consumed. Idempotent: it funnels through releaseHeldBatch(), whose
// CAS on the per-worker `held` flag ensures the global counters are
// decremented at most once per batch, so concurrent calls from the rebalance
// path, the shutdown path, and the retiring task's exit path cannot
func (lc *logConsumer) releaseHeldBatchIfAny() {
	lc.releaseHeldBatch()
}

func (lc *logConsumer) backoff() error {
	if time.Since(lc.lastBackoffTime) > time.Second*5 {
		return nil
	}

	return errBusy
}
