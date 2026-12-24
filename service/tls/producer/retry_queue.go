package producer

import (
	"container/heap"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-kit/kit/log"
	"github.com/go-kit/kit/log/level"
)

type RetryQueue struct {
	stopCh           <-chan struct{}
	batch            []*Batch
	mutex            sync.Mutex
	observedDepth    int64
	observedDepthMax int64
	metricsEnabled   bool
	// wakeCh is the dispatcher's coalesced wake signal. It is optional so
	// queues constructed directly in tests keep working without a scheduler.
	wakeCh chan struct{}
}

func newRetryQueue() *RetryQueue {
	retryQueue := RetryQueue{}
	heap.Init(&retryQueue)

	return &retryQueue
}

// setWakeCh attaches the dispatcher wake channel. The signal is capacity one
// and all sends are non-blocking, so a coalesced wake never blocks a retry
// producer and a pending signal is sufficient for the next scan.
func (q *RetryQueue) setWakeCh(wakeCh chan struct{}) {
	q.mutex.Lock()
	q.wakeCh = wakeCh
	q.mutex.Unlock()
}

// notifyWakeLocked signals the scheduler after the heap top may have moved.
// The caller must hold q.mutex.
func (q *RetryQueue) notifyWakeLocked() {
	if q.wakeCh == nil {
		return
	}
	select {
	case q.wakeCh <- struct{}{}:
	default:
	}
}

// setMetricsEnabled controls whether HWM is tracked.
// Called at Start() and by the runtime level setter.
func (q *RetryQueue) setMetricsEnabled(enabled bool) {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	if !enabled {
		q.metricsEnabled = false
		atomic.StoreInt64(&q.observedDepth, 0)
		atomic.StoreInt64(&q.observedDepthMax, 0)
		return
	}
	depth := int64(len(q.batch))
	atomic.StoreInt64(&q.observedDepth, depth)
	atomic.StoreInt64(&q.observedDepthMax, depth)
	q.metricsEnabled = true
}

// snapshot returns pre-aggregated observer facts without taking the business
// heap mutex. Its latency is therefore independent of retry backlog size and
// of an O(N) shutdown drain already holding that mutex.
func (q *RetryQueue) snapshot() (depth int, depthMax int64) {
	depth64 := atomic.LoadInt64(&q.observedDepth)
	depthMax = atomic.LoadInt64(&q.observedDepthMax)
	if depthMax < depth64 {
		depthMax = depth64
	}
	return int(depth64), depthMax
}

func (q *RetryQueue) addToRetryQueue(batch *Batch, logger log.Logger) bool {
	level.Debug(logger).Log("msg", "Send to retry queue")

	q.mutex.Lock()
	defer q.mutex.Unlock()
	// Shutdown drains with this same lock after closing stopCh.
	select {
	case <-q.stopCh:
		return false
	default:
	}

	heap.Push(q, batch)
	if q.metricsEnabled {
		depth := int64(len(q.batch))
		atomic.StoreInt64(&q.observedDepth, depth)
		updatePositiveHighWatermark(&q.observedDepthMax, depth)
	}
	// Only a new heap top can make the scheduler's absolute deadline earlier.
	// Equal-deadline or later inserts reuse the timer already armed.
	if q.batch[0] == batch {
		q.notifyWakeLocked()
	}
	return true
}

// popDueLocked removes every batch whose absolute retry deadline has passed.
// The caller must hold q.mutex.
func (q *RetryQueue) popDueLocked(nowMs int64) []*Batch {
	var due []*Batch
	for q.Len() > 0 && q.batch[0].nextRetryMs <= nowMs {
		due = append(due, heap.Pop(q).(*Batch))
	}
	return due
}

// popDueAndPeekNext pops all due retries and reports the absolute deadline of
// the next pending heap top. The returned time is zero when the heap is empty.
func (q *RetryQueue) popDueAndPeekNext(now time.Time) ([]*Batch, time.Time, bool) {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	due := q.popDueLocked(GetTimeMs(now.UnixNano()))
	if q.metricsEnabled {
		atomic.StoreInt64(&q.observedDepth, int64(len(q.batch)))
	}
	if q.Len() == 0 {
		return due, time.Time{}, false
	}
	nextDue := time.Unix(0, q.batch[0].nextRetryMs*int64(time.Millisecond))
	return due, nextDue, true
}

// getRetryBatch pops retry batches for delivery. With stopFlag=false only
// deadlines already reached are popped via popDueLocked; with stopFlag=true
// the whole heap is drained for shutdown. observedDepth is refreshed either way.
func (q *RetryQueue) getRetryBatch(stopFlag bool) (producerBatchList []*Batch) {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	if stopFlag {
		for q.Len() > 0 {
			producerBatchList = append(producerBatchList, heap.Pop(q).(*Batch))
		}
	} else {
		producerBatchList = q.popDueLocked(GetTimeMs(time.Now().UnixNano()))
	}
	if q.metricsEnabled {
		atomic.StoreInt64(&q.observedDepth, int64(len(q.batch)))
	}

	return producerBatchList
}

func (q *RetryQueue) Len() int {
	return len(q.batch)
}

func (q *RetryQueue) Less(i, j int) bool {
	return q.batch[i].nextRetryMs < q.batch[j].nextRetryMs
}

func (q *RetryQueue) Swap(i, j int) {
	q.batch[i], q.batch[j] = q.batch[j], q.batch[i]
}

func (q *RetryQueue) Push(x interface{}) {
	item := x.(*Batch)

	q.batch = append(q.batch, item)
}

func (q *RetryQueue) Pop() interface{} {
	old := q.batch
	n := len(old)
	item := old[n-1]
	old[n-1] = nil
	q.batch = old[0 : n-1]

	return item
}
