package producer

import (
	"sync"
	"testing"
	"time"

	"github.com/go-kit/kit/log"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

// newPortScheduleProducer builds a fully initialized producer without
// starting workers or touching the network. The caller replaces the send
// task channel to control delivery handoff.
func newPortScheduleProducer(t *testing.T, linger time.Duration, taskChan chan *Batch) *producer {
	t.Helper()
	cfg := GetDefaultProducerConfig()
	cfg.LingerTime = linger
	cfg.TotalSizeLnBytes = 1024 * 1024
	cfg.MaxProducerMemoryBytes = 1024 * 1024
	p := newProducer(cfg)
	p.threadPool.taskChan = taskChan
	return p
}

func startPortChecker(t *testing.T, d *Dispatcher) *sync.WaitGroup {
	t.Helper()
	var wg sync.WaitGroup
	wg.Add(1)
	go d.checkBatchTime(&wg, d.producerConfig)
	return &wg
}

func stopPortChecker(t *testing.T, d *Dispatcher, wg *sync.WaitGroup) {
	t.Helper()
	close(d.forceQuitCh)
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("checkBatchTime did not stop after forceQuit")
	}
}

func recvPortBatch(t *testing.T, ch <-chan *Batch, timeout time.Duration) *Batch {
	t.Helper()
	select {
	case batch := <-ch:
		if batch == nil {
			t.Fatalf("unexpected nil batch on taskChan")
		}
		return batch
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for batch after %v", timeout)
		return nil
	}
}

// TestPortDispatcherSendsAgedBatchImmediately covers a batch whose createTime
// already predates LingerTime: the first scan must hand it to the task pool.
func TestPortDispatcherSendsAgedBatchImmediately(t *testing.T) {
	taskChan := make(chan *Batch, 4)
	p := newPortScheduleProducer(t, time.Second, taskChan)
	d := p.dispatcher

	aged := &Batch{topic: "aged", createTime: time.Now().Add(-time.Hour)}
	d.lock.Lock()
	d.logGroupData["aged"] = aged
	d.lock.Unlock()

	d.checkBatches(d.producerConfig)

	got := recvPortBatch(t, taskChan, time.Second)
	if got != aged {
		t.Fatalf("expected the aged batch to be delivered, got %q", got.topic)
	}

	d.lock.RLock()
	_, stillPresent := d.logGroupData["aged"]
	d.lock.RUnlock()
	if stillPresent {
		t.Fatalf("delivered batch must be removed from logGroupData")
	}
}

// TestPortDispatcherShortRetryScheduledBeforeLongLinger proves the scheduler
// takes the earlier retry heap-top deadline when LingerTime is long.
func TestPortDispatcherShortRetryScheduledBeforeLongLinger(t *testing.T) {
	const linger = 5 * time.Second
	taskChan := make(chan *Batch, 8)
	p := newPortScheduleProducer(t, linger, taskChan)
	d := p.dispatcher

	active := &Batch{topic: "long-linger", createTime: time.Now()}
	d.lock.Lock()
	d.logGroupData["long-linger"] = active
	d.lock.Unlock()

	pushAt := time.Now()
	retry := &Batch{topic: "short-retry", nextRetryMs: GetTimeMs(pushAt.UnixNano()) + 200}
	if !d.retryQueue.addToRetryQueue(retry, log.NewNopLogger()) {
		t.Fatalf("expected retry batch to be accepted")
	}

	wg := startPortChecker(t, d)
	defer stopPortChecker(t, d, wg)

	got := recvPortBatch(t, taskChan, 3*time.Second)
	elapsed := time.Since(pushAt)
	if got != retry {
		t.Fatalf("expected short retry first, got %q", got.topic)
	}
	if elapsed < 120*time.Millisecond {
		t.Fatalf("retry delivered too early: %v", elapsed)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("retry was delayed by long linger scheduling: %v", elapsed)
	}

	select {
	case extra := <-taskChan:
		t.Fatalf("unexpired long-linger batch delivered early: %q", extra.topic)
	case <-time.After(300 * time.Millisecond):
	}

	d.lock.RLock()
	n := len(d.logGroupData)
	d.lock.RUnlock()
	if n != 1 {
		t.Fatalf("expected long-linger batch to remain pending, got %d batches", n)
	}
}

// TestPortDispatcherWakesIdleOnEarlyRetry verifies a retry inserted while the
// checker is parked in the idle sleep wakes it instead of waiting out the
// full LingerTime.
func TestPortDispatcherWakesIdleOnEarlyRetry(t *testing.T) {
	const linger = 5 * time.Second
	taskChan := make(chan *Batch, 8)
	p := newPortScheduleProducer(t, linger, taskChan)
	d := p.dispatcher

	wg := startPortChecker(t, d)
	defer stopPortChecker(t, d, wg)

	// Let the checker enter the idle wait before inserting the retry.
	time.Sleep(150 * time.Millisecond)

	pushAt := time.Now()
	retry := &Batch{topic: "early-retry", nextRetryMs: GetTimeMs(pushAt.UnixNano()) + 200}
	if !d.retryQueue.addToRetryQueue(retry, log.NewNopLogger()) {
		t.Fatalf("expected retry batch to be accepted")
	}

	got := recvPortBatch(t, taskChan, 3*time.Second)
	elapsed := time.Since(pushAt)
	if got != retry {
		t.Fatalf("expected early retry, got %q", got.topic)
	}
	if elapsed < 120*time.Millisecond {
		t.Fatalf("retry delivered too early: %v", elapsed)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("new retry did not wake the idle sleep in time: %v", elapsed)
	}
}

// TestPortDispatcherWakesIdleOnNewAggregateBatch verifies inserting the first
// aggregate batch while idle wakes the checker and still honors LingerTime.
func TestPortDispatcherWakesIdleOnNewAggregateBatch(t *testing.T) {
	const linger = 400 * time.Millisecond
	taskChan := make(chan *Batch, 8)
	p := newPortScheduleProducer(t, linger, taskChan)
	d := p.dispatcher

	wg := startPortChecker(t, d)
	defer stopPortChecker(t, d, wg)

	time.Sleep(150 * time.Millisecond)

	insertAt := time.Now()
	d.handleLogs(&BatchLog{
		Key: BatchKey{Topic: "aggregate-wake", Source: "src", FileName: "file"},
		Log: &pb.Log{Time: 1},
	})

	got := recvPortBatch(t, taskChan, 3*time.Second)
	elapsed := time.Since(insertAt)
	if got.topic != "aggregate-wake" {
		t.Fatalf("expected aggregate batch, got %q", got.topic)
	}
	if elapsed < 250*time.Millisecond {
		t.Fatalf("aggregate batch delivered before linger deadline: %v", elapsed)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("new aggregate batch did not wake idle scheduler promptly: %v", elapsed)
	}
}

// TestPortGetRetryBatchFalsePopsDueOnly locks the unified non-drain path: it
// shares popDueLocked (<= deadline), leaves the future heap top untouched,
// refreshes observedDepth, and stopFlag=true still drains everything.
func TestPortGetRetryBatchFalsePopsDueOnly(t *testing.T) {
	q := newRetryQueue()
	q.setMetricsEnabled(true)

	nowMs := GetTimeMs(time.Now().UnixNano())
	due := &Batch{topic: "due", nextRetryMs: nowMs}
	future := &Batch{topic: "future", nextRetryMs: nowMs + 60000}
	if !q.addToRetryQueue(due, log.NewNopLogger()) {
		t.Fatalf("due batch rejected")
	}
	if !q.addToRetryQueue(future, log.NewNopLogger()) {
		t.Fatalf("future batch rejected")
	}

	got := q.getRetryBatch(false)
	if len(got) != 1 || got[0] != due {
		t.Fatalf("expected only the due batch, got %d", len(got))
	}
	if q.Len() != 1 || q.batch[0] != future {
		t.Fatalf("future heap top must remain untouched")
	}
	if depth, _ := q.snapshot(); depth != 1 {
		t.Fatalf("observedDepth not refreshed after due pop: %d", depth)
	}

	if rest := q.getRetryBatch(true); len(rest) != 1 || rest[0] != future {
		t.Fatalf("stopFlag=true must drain the remaining batch, got %d", len(rest))
	}
}

// TestPortDispatcherRecomputesDeadlineAfterBlockedHandoff covers a batch that
// expires while an earlier handoff is blocked on a full task channel: once
// delivery unblocks, the next scan must recompute time.Until and send the
// newly expired batch immediately rather than sleeping on a stale deadline.
func TestPortDispatcherRecomputesDeadlineAfterBlockedHandoff(t *testing.T) {
	const linger = 400 * time.Millisecond
	// Unbuffered channel makes every handoff a rendezvous the test controls.
	taskChan := make(chan *Batch)
	p := newPortScheduleProducer(t, linger, taskChan)
	d := p.dispatcher

	scanStart := time.Now()
	d.lock.Lock()
	d.logGroupData["a"] = &Batch{topic: "a", createTime: scanStart.Add(-linger - time.Second)}
	d.logGroupData["b"] = &Batch{topic: "b", createTime: scanStart.Add(-linger - time.Second)}
	d.logGroupData["c"] = &Batch{topic: "c", createTime: scanStart}
	d.lock.Unlock()

	wg := startPortChecker(t, d)
	defer stopPortChecker(t, d, wg)

	first := recvPortBatch(t, taskChan, 3*time.Second)
	if first.topic != "a" && first.topic != "b" {
		t.Fatalf("first delivery should be an already-due batch, got %q", first.topic)
	}

	// Hold the second handoff well past the fresh batch's linger deadline.
	time.Sleep(linger + 300*time.Millisecond)

	secondAt := time.Now()
	second := recvPortBatch(t, taskChan, 3*time.Second)
	if (second.topic != "a" && second.topic != "b") || second.topic == first.topic {
		t.Fatalf("second delivery should be the other due batch, got %q after %q", second.topic, first.topic)
	}

	third := recvPortBatch(t, taskChan, 3*time.Second)
	if third.topic != "c" {
		t.Fatalf("expected newly expired batch c after blocked handoff, got %q", third.topic)
	}
	// A stale deadline sleep would take roughly another linger interval; the
	// absolute-deadline recompute must rescan and deliver c almost immediately.
	if gap := time.Since(secondAt); gap > 300*time.Millisecond {
		t.Fatalf("expired batch was not rescanned promptly after handoff: %v", gap)
	}
}
