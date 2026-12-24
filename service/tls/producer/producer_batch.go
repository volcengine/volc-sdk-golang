package producer

import (
	"sync"
	"time"

	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

func normalizeLogTime(t int64) int64 {
	if t <= 0 {
		return 0
	}
	if t < int64(1e10) {
		return t * 1000
	}
	if t < int64(1e15) {
		return t
	}
	return t / int64(1e6)
}

type Batch struct {
	totalDataSize              int64
	lock                       sync.RWMutex
	logGroupList               *pb.LogGroupList
	logGroupSizes              []int
	logGroupTagReservations    []*sharedLogTags
	logCount                   int
	minLogTime                 int64
	maxLogTime                 int64
	attemptCount               int
	retryBackoffMs             int64
	baseRetryBackoffMs         int64
	baseIncreaseRetryBackoffMs int64
	nextRetryMs                int64
	maxRetryIntervalInMs       int64
	callBackList               []CallBack
	metricsTracking            *batchMetricsTracking
	createTime                 time.Time
	// latencyAnchorElapsedNanos is the queue-entry time until the first send
	// starts, then becomes the first-send time used by delivery latency. Zero
	// means the complete interval was not collected.
	latencyAnchorElapsedNanos int64
	latencyGeneration         uint64
	maxRetryTimes             int
	topic                     string
	shardHash                 *string
	result                    *Result
	maxReservedAttempts       int
	reservedBytes             int64
	reservationReleased       bool
	circuitPermitCount        int
	memoryStage               payloadMemoryStage
}

// batchMetricsTracking is allocated only for a batch containing work admitted
// while collection was enabled.
type batchMetricsTracking struct {
	generation     uint32
	acceptedLogs   int64
	acceptedGroups int64
}

func newProducerBatch(batchLog *BatchLog, config *Config) *Batch {
	currentTime := time.Now()
	producerBatch := &Batch{
		logGroupList:               &pb.LogGroupList{LogGroups: []*pb.LogGroup{}},
		logGroupSizes:              []int{},
		attemptCount:               0,
		maxRetryIntervalInMs:       config.MaxRetryBackoffMs,
		callBackList:               []CallBack{},
		createTime:                 currentTime,
		maxRetryTimes:              config.Retries,
		retryBackoffMs:             0,
		baseRetryBackoffMs:         config.BaseRetryBackoffMs,
		baseIncreaseRetryBackoffMs: 1000,
		topic:                      batchLog.Key.Topic,
		result:                     newResult(),
		maxReservedAttempts:        config.MaxReservedAttempts,
		memoryStage:                payloadStageAggregate,
	}

	producerBatch.shardHash = parseHash(batchLog.Key.ShardHash)

	return producerBatch
}

func (batch *Batch) getLogCount() int {
	defer batch.lock.RUnlock()
	batch.lock.RLock()

	return batch.logCount
}

func (batch *Batch) getMinLogTime() int64 {
	defer batch.lock.RUnlock()
	batch.lock.RLock()

	return batch.minLogTime
}

func (batch *Batch) getMaxLogTime() int64 {
	defer batch.lock.RUnlock()
	batch.lock.RLock()

	return batch.maxLogTime
}

func (batch *Batch) tryAddLog(batchLog *BatchLog, callBack CallBack) (bool, int64, bool) {
	batch.lock.Lock()
	defer batch.lock.Unlock()

	var logTags []*pb.LogTag
	if batchLog.logTags != nil {
		logTags = batchLog.logTags.values
	}
	group, groupSize, newGroup := batch.getOrCreateTailGroup(batchLog.Key, logTags)

	logMsgSize := batchLog.size()
	logFieldSize := sizeOfBytesField(logMsgSize)
	if batch.logCount+1 > MaxBatchCount {
		return false, 0, false
	}

	var deltaTotal int
	var newGroupSize int
	if newGroup {
		newGroupSize = groupSize + logFieldSize
		deltaTotal = sizeOfBytesField(newGroupSize)
	} else {
		oldGroupSize := batch.logGroupSizes[len(batch.logGroupSizes)-1]
		newGroupSize = oldGroupSize + logFieldSize
		deltaTotal = logFieldSize + (varintLen(newGroupSize) - varintLen(oldGroupSize))
	}

	if batch.totalDataSize+int64(deltaTotal) > MaxBatchSize {
		return false, 0, false
	}

	if newGroup {
		batch.logGroupList.LogGroups = append(batch.logGroupList.LogGroups, group)
		batch.logGroupSizes = append(batch.logGroupSizes, newGroupSize)
	} else {
		batch.logGroupSizes[len(batch.logGroupSizes)-1] = newGroupSize
	}

	group.Logs = append(group.Logs, batchLog.Log)
	batch.logCount++
	batch.totalDataSize += int64(deltaTotal)

	normalizedTime := normalizeLogTime(batchLog.Log.Time)
	if batch.logCount == 1 {
		batch.minLogTime = normalizedTime
		batch.maxLogTime = normalizedTime
	} else {
		if normalizedTime < batch.minLogTime {
			batch.minLogTime = normalizedTime
		}
		if normalizedTime > batch.maxLogTime {
			batch.maxLogTime = normalizedTime
		}
	}

	if batchLog.metricsTracked() {
		if batch.metricsTracking == nil {
			batch.metricsTracking = &batchMetricsTracking{
				generation: batchLog.metricsGeneration(),
			}
		}
		batch.metricsTracking.acceptedLogs++
		if newGroup {
			batch.metricsTracking.acceptedGroups++
		}
	}
	if callBack != nil {
		batch.callBackList = append(batch.callBackList, callBack)
	}
	reservedBytes := batchLog.reservedMemoryBytes()
	if reservedBytes > 0 && !batch.reservationReleased {
		batch.reservedBytes += reservedBytes
		if newGroup && batchLog.logTags != nil {
			batch.logGroupTagReservations = append(batch.logGroupTagReservations, batchLog.logTags)
		}
	}
	if batchLog.hasCircuitPermit() {
		batch.circuitPermitCount++
	}
	batchLog.clearReservation()

	return true, int64(deltaTotal), newGroup
}

// statsCounts returns only work admitted while metrics were enabled. The
// caller must use these values for terminal accounting across collection
// generations; otherwise an Off -> On transition could produce terminal >
// accepted and break the published conservation invariant.
func (batch *Batch) statsCounts() (logs, groups int64) {
	if batch == nil {
		return 0, 0
	}
	batch.lock.RLock()
	defer batch.lock.RUnlock()
	if batch.metricsTracking == nil {
		return 0, 0
	}
	return batch.metricsTracking.acceptedLogs, batch.metricsTracking.acceptedGroups
}

func (batch *Batch) meetSendCondition(config *Config) bool {
	return batch.totalDataSize >= config.MaxBatchSize || batch.logCount >= config.MaxBatchCount
}

func (batch *Batch) releaseReservedBytes(limiter *memoryLimiter) {
	if batch == nil {
		return
	}
	batch.lock.Lock()
	if batch.reservationReleased {
		batch.lock.Unlock()
		return
	}
	reservedBytes := batch.reservedBytes
	stage := batch.memoryStage
	logGroupTags := batch.logGroupTagReservations
	batch.logGroupTagReservations = nil
	batch.reservedBytes = 0
	batch.reservationReleased = true
	batch.lock.Unlock()

	if limiter != nil {
		for _, tags := range logGroupTags {
			tags.moveReference(limiter, stage, payloadStageUnowned)
		}
		limiter.releasePayloadFrom(stage, reservedBytes)
	}
}

func (batch *Batch) movePayloadTo(limiter *memoryLimiter, target payloadMemoryStage) {
	if batch == nil || limiter == nil {
		return
	}
	batch.lock.Lock()
	defer batch.lock.Unlock()
	if batch.reservationReleased || batch.memoryStage == target {
		return
	}
	limiter.movePayload(batch.memoryStage, target, batch.reservedBytes)
	for _, tags := range batch.logGroupTagReservations {
		tags.moveReference(limiter, batch.memoryStage, target)
	}
	batch.memoryStage = target
}

func (batch *Batch) getTotalDataSize() int64 {
	if batch == nil {
		return 0
	}
	batch.lock.RLock()
	defer batch.lock.RUnlock()
	return batch.totalDataSize
}

func (batch *Batch) setTotalDataSize(size int64) int64 {
	if batch == nil {
		return 0
	}
	batch.lock.Lock()
	defer batch.lock.Unlock()
	delta := size - batch.totalDataSize
	batch.totalDataSize = size
	return delta
}

func (batch *Batch) getCircuitPermitCount() int {
	if batch == nil {
		return 0
	}
	batch.lock.RLock()
	defer batch.lock.RUnlock()
	return batch.circuitPermitCount
}

func (batch *Batch) addCircuitPermit() {
	if batch == nil {
		return
	}
	batch.lock.Lock()
	batch.circuitPermitCount++
	batch.lock.Unlock()
}

func (batch *Batch) takeCircuitPermitCount() int {
	if batch == nil {
		return 0
	}
	batch.lock.Lock()
	defer batch.lock.Unlock()
	count := batch.circuitPermitCount
	batch.circuitPermitCount = 0
	return count
}

func parseHash(inputHash string) *string {
	if inputHash == "" {
		return nil
	}

	return &inputHash
}

func newLogGroup(key BatchKey, logTags []*pb.LogTag) *pb.LogGroup {
	return &pb.LogGroup{
		Source:      key.Source,
		FileName:    key.FileName,
		ContextFlow: key.ContextFlow,
		LogTags:     logTags,
	}
}

func (batch *Batch) getOrCreateTailGroup(key BatchKey, logTags []*pb.LogTag) (*pb.LogGroup, int, bool) {
	if n := len(batch.logGroupList.LogGroups); n > 0 {
		lastGroup := batch.logGroupList.LogGroups[n-1]
		if len(lastGroup.Logs) < MaxLogGroupCount && lastGroup.Source == key.Source &&
			lastGroup.FileName == key.FileName && lastGroup.ContextFlow == key.ContextFlow &&
			equalLogTags(lastGroup.LogTags, logTags) {
			return lastGroup, batch.logGroupSizes[n-1], false
		}
	}
	group := newLogGroup(key, logTags)
	return group, group.Size(), true
}

func equalLogTags(left, right []*pb.LogTag) bool {
	if len(left) != len(right) {
		return false
	}
	for i, tag := range left {
		if *tag != *right[i] {
			return false
		}
	}
	return true
}

func sizeOfBytesField(payloadSize int) int {
	return 1 + varintLen(payloadSize) + payloadSize
}

func varintLen(x int) int {
	if x < 0 {
		return 10
	}
	n := 1
	for x >= 1<<7 {
		n++
		x >>= 7
	}
	return n
}
