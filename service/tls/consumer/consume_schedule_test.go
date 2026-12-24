package consumer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/volcengine/volc-sdk-golang/service/tls"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

func TestScheduledDeliveryCadenceAndStats(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		original, empty, fallback bool
	}{
		{name: "normal"},
		{name: "original", original: true},
		{name: "empty", original: true, empty: true},
		{name: "fallback", original: true, fallback: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, mc := newLatencyConsumer(t, MetricsLevelDetailed)
			c.conf.Original = tc.original
			mc.emptyResponse = tc.empty
			mc.consumeLogsInvalidContent = tc.fallback
			w := newWorker(t, c)
			defer w.cancel()
			w.setStatus(readyToFetch)
			var calls uint64
			w.consumeFunc = func(string, int, *pb.LogGroupList) { calls++ }
			for i := uint64(1); i <= 3; i++ {
				runAndWait(t, w)
				wantCalls, fetches := i, i
				if tc.empty {
					wantCalls = 0
				}
				if tc.fallback {
					fetches *= 2
				}
				require.Equal(t, wantCalls, calls, "callback must run in the fetch tick")
				require.Nil(t, w.currLogGroupList)
				require.Empty(t, w.batchCheckpoint)
				require.Equal(t, w.nextCheckpoint, c.checkpoint.checkpointMap[shardKey(w.shard)].checkpoint)
				runAndWait(t, w)
				st := c.collectMeasurements()
				require.Equal(t, fetches, *st.FetchCalls, "the old delivery slot cannot fetch again")
				require.Equal(t, fetches, st.FetchCallDurationMs.Count)
				require.Equal(t, wantCalls, *st.ProcessAttempts)
				require.Equal(t, wantCalls, st.DispatchDelayMs.Count)
				require.Equal(t, wantCalls, st.ProcessDurationMs.Count)
				require.Zero(t, *st.HeldBatchReferences)
				require.Zero(t, *st.ReadyToProcess)
			}
		})
	}
}

func TestScheduledRetryKeepsPageAndCheckpoint(t *testing.T) {
	var cursors []string
	var pages []*pb.LogGroupList
	w := newCounterTestConsumer(t, &mockClient{consumeLogsFn: func(r *tls.ConsumeLogsRequest) (*tls.ConsumeLogsResponse, error) {
		cursors = append(cursors, r.Cursor)
		switch len(cursors) {
		case 1:
			return nil, errors.New("fetch failed")
		case 2:
			panic("fetch panic")
		case 3:
			return &tls.ConsumeLogsResponse{Cursor: "next", Logs: nonEmptyBatch()}, nil
		default:
			return nil, &tls.Error{HTTPCode: 429}
		}
	}})
	w.consumeFunc = func(_ string, _ int, l *pb.LogGroupList) {
		pages = append(pages, l)
		if len(pages) == 1 {
			panic("retry")
		}
		if len(pages) == 2 {
			panic(nil)
		}
	}
	key := shardKey(w.shard)
	tick := func() { runAndWait(t, w) }
	for i := 1; i <= 2; i++ {
		tick()
		require.Len(t, cursors, i)
		require.Empty(t, pages)
		require.Equal(t, readyToFetch, w.loadStatus())
	}
	tick()
	require.Len(t, pages, 1)
	require.Same(t, pages[0], w.currLogGroupList)
	require.Empty(t, w.checkpoint.checkpointMap)
	tick() // reserved callback slot
	require.Len(t, pages, 1)
	tick() // retry the same page
	require.Len(t, pages, 2)
	require.Same(t, pages[0], pages[1])
	require.Empty(t, w.checkpoint.checkpointMap)
	tick()
	require.Len(t, pages, 3)
	require.Same(t, pages[0], pages[2])
	require.Nil(t, w.currLogGroupList)
	require.Equal(t, "next", w.checkpoint.checkpointMap[key].checkpoint)
	require.Equal(t, []string{"cursor-0", "cursor-0", "cursor-0"}, cursors)
	tick()
	require.Equal(t, backoff, w.loadStatus())
	require.Equal(t, int64(1), backoffEventCount(w))
	require.Equal(t, "next", cursors[3])
}

func TestScheduledFetchRechecksCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newCounterTestConsumer(t, &mockClient{consumeLogsFn: func(*tls.ConsumeLogsRequest) (*tls.ConsumeLogsResponse, error) {
		cancel()
		return &tls.ConsumeLogsResponse{Cursor: "stale", Logs: nonEmptyBatch()}, nil
	}})
	w.ctx = ctx
	called := false
	w.consumeFunc = func(string, int, *pb.LogGroupList) { called = true }
	runAndWait(t, w)
	require.False(t, called)
	require.Nil(t, w.currLogGroupList)
	require.Empty(t, w.checkpoint.checkpointMap)
	h, r := heldReady(w.stats)
	require.Zero(t, h)
	require.Zero(t, r)
}

func TestScheduledCallbackSpansTicks(t *testing.T) {
	fetchingPage, inCallback := make(chan struct{}), make(chan struct{})
	fetchGate, finishFetch := context.WithCancel(context.Background())
	callbackGate, finishCallback := context.WithCancel(context.Background())
	cli := &mockClient{consumeLogsFn: func(*tls.ConsumeLogsRequest) (*tls.ConsumeLogsResponse, error) {
		close(fetchingPage)
		<-fetchGate.Done()
		return &tls.ConsumeLogsResponse{Cursor: "next", Logs: &pb.LogGroupList{LogGroups: []*pb.LogGroup{{}}}}, nil
	}}
	w := newCounterTestConsumer(t, cli)
	w.consumeFunc = func(string, int, *pb.LogGroupList) {
		close(inCallback)
		<-callbackGate.Done()
	}
	defer w.wg.Wait()
	defer finishFetch()
	defer finishCallback()

	w.run()
	waitCheckpointSignal(t, fetchingPage)
	w.run() // A tick while fetching cannot count as the old callback slot.
	start := time.Now()
	finishFetch()
	waitCheckpointSignal(t, inCallback)
	entered := time.Now()
	slot := entered.Add(time.Minute) // synthetic scheduler time
	require.Equal(t, nop, w.statusForTick(slot))
	require.Equal(t, consuming, w.statusForTick(slot.Add(time.Nanosecond)))
	require.Empty(t, w.checkpoint.checkpointMap)
	minDuration := time.Since(entered)
	finishCallback()
	w.wg.Wait()
	maxDuration := time.Since(start)
	require.Nil(t, w.currLogGroupList)
	require.Equal(t, "next", w.checkpoint.checkpointMap[shardKey(w.shard)].checkpoint)
	// The same callback starting on the old tick would still be running
	// at the lower bound and would have completed by the upper bound.
	require.Equal(t, nop, w.statusForTick(slot.Add(minDuration-time.Nanosecond)))
	require.Equal(t, readyToFetch, w.statusForTick(slot.Add(maxDuration)))
}
