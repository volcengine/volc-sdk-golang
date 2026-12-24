package consumer

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/volcengine/volc-sdk-golang/service/tls"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

// portPageHarness wires a bare worker to the real checkpoint manager and a
// local HTTP transport that records ModifyCheckPoint payloads. No network is
// used; the worker is never Start()ed.
type portPageHarness struct {
	c      *consumer
	lc     *logConsumer
	writes []string
}

func newPortPageHarness(t *testing.T, cb func(string, int, *pb.LogGroupList)) *portPageHarness {
	t.Helper()
	h := &portPageHarness{}
	c := newOriginalPBConsumer(t, func(req *http.Request) (*http.Response, error) {
		require.Equal(t, tls.PathModifyCheckPoint, req.URL.Path)
		var body struct {
			Checkpoint string `json:"Checkpoint"`
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		h.writes = append(h.writes, body.Checkpoint)
		return originalPBResponse(req, http.StatusOK, 0, "", "port-commit", false, nil), nil
	}, cb)
	h.c = c
	h.lc = &logConsumer{
		ctx:         context.Background(),
		client:      c.client,
		logger:      c.logger,
		conf:        c.conf,
		shard:       &tls.ConsumeShard{TopicID: "topic", ShardID: 7},
		checkpoint:  c.checkpoint,
		consumeFunc: c.consumeFunc,
	}
	return h
}

func portTestPage(source string, time int64) *pb.LogGroupList {
	return &pb.LogGroupList{LogGroups: []*pb.LogGroup{
		{Source: source, Logs: []*pb.Log{{Time: time}}},
	}}
}

// TestPortConsumeReleasesPageAfterCallback verifies that after the callback and
// checkpoint enqueue succeed the worker drops its own reference to the page,
// while the pointer retained by the callback/user stays valid and unchanged.
func TestPortConsumeReleasesPageAfterCallback(t *testing.T) {
	page := portTestPage("port-page", 123)
	want, err := page.Marshal()
	require.NoError(t, err)

	var got *pb.LogGroupList
	h := newPortPageHarness(t, func(_ string, _ int, logs *pb.LogGroupList) {
		got = logs
	})

	h.lc.currLogGroupList = page
	h.lc.batchCheckpoint = "cursor-1"
	require.NoError(t, h.lc.consume())

	require.Nil(t, h.lc.currLogGroupList, "worker must release the page after success")
	require.Same(t, page, got, "callback must receive the same page")
	userCopy, err := got.Marshal()
	require.NoError(t, err)
	require.Equal(t, want, userCopy, "user-retained page must not be mutated")

	key := shardKey(h.lc.shard)
	require.Contains(t, h.c.checkpoint.checkpointMap, key)
	require.Equal(t, "cursor-1", h.c.checkpoint.checkpointMap[key].checkpoint)

	h.c.checkpoint.uploadCheckpoint()
	require.Equal(t, []string{"cursor-1"}, h.writes)
	require.Empty(t, h.c.checkpoint.checkpointMap)
}

// TestPortConsumePanicKeepsPageForRetry verifies a panicking callback leaves the
// page attached (no release, no checkpoint enqueue), the retry redelivers the
// same page, and checkpoints are committed in page order.
func TestPortConsumePanicKeepsPageForRetry(t *testing.T) {
	first := portTestPage("first", 1)
	second := portTestPage("second", 2)
	wantFirst, err := first.Marshal()
	require.NoError(t, err)
	wantSecond, err := second.Marshal()
	require.NoError(t, err)

	var delivered []*pb.LogGroupList
	h := newPortPageHarness(t, func(_ string, _ int, logs *pb.LogGroupList) {
		delivered = append(delivered, logs)
		if len(delivered) == 1 {
			panic("port callback failure")
		}
	})
	key := shardKey(h.lc.shard)

	// First delivery panics: the page stays referenceable for retry and the
	// checkpoint must not be enqueued before the callback succeeds.
	h.lc.currLogGroupList = first
	h.lc.batchCheckpoint = "cursor-1"
	require.Panics(t, func() { _ = h.lc.consume() })
	require.Same(t, first, h.lc.currLogGroupList, "panic path must not release the page")
	require.Empty(t, h.c.checkpoint.checkpointMap)
	require.Empty(t, h.writes)
	require.Equal(t, "cursor-1", h.lc.batchCheckpoint, "retry must still own the pending cursor")

	// Retry succeeds: same page redelivered, then released and checkpointed.
	require.NoError(t, h.lc.consume())
	require.Nil(t, h.lc.currLogGroupList)
	require.Len(t, delivered, 2)
	require.Same(t, first, delivered[0])
	require.Same(t, first, delivered[1])
	require.Equal(t, "cursor-1", h.c.checkpoint.checkpointMap[key].checkpoint)

	h.c.checkpoint.uploadCheckpoint()
	require.Equal(t, []string{"cursor-1"}, h.writes)
	require.Empty(t, h.c.checkpoint.checkpointMap)

	// The next page advances the checkpoint after the previous one committed.
	h.lc.currLogGroupList = second
	h.lc.batchCheckpoint = "cursor-2"
	require.NoError(t, h.lc.consume())
	require.Nil(t, h.lc.currLogGroupList)
	h.c.checkpoint.uploadCheckpoint()
	require.Equal(t, []string{"cursor-1", "cursor-2"}, h.writes, "checkpoint upload order")
	require.Empty(t, h.c.checkpoint.checkpointMap)

	gotFirst, err := delivered[0].Marshal()
	require.NoError(t, err)
	require.Equal(t, wantFirst, gotFirst)
	gotSecond, err := second.Marshal()
	require.NoError(t, err)
	require.Equal(t, wantSecond, gotSecond)
}

// TestPortConsumeEmptyPageKeepsReference preserves the empty-page semantics:
// consume() must not invoke the callback and must not drop the empty page
// reference itself (the empty-page checkpoint is enqueued by fetchData).
func TestPortConsumeEmptyPageKeepsReference(t *testing.T) {
	calls := 0
	h := newPortPageHarness(t, func(string, int, *pb.LogGroupList) { calls++ })
	empty := &pb.LogGroupList{}
	h.lc.currLogGroupList = empty

	require.NoError(t, h.lc.consume())
	require.Same(t, empty, h.lc.currLogGroupList)
	require.Zero(t, calls)
	require.Empty(t, h.c.checkpoint.checkpointMap)
	require.Empty(t, h.writes)
}
