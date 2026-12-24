package consumer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/volcengine/volc-sdk-golang/service/tls"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

type checkpointRead struct {
	shard  int
	cursor string
}

type checkpointServer struct {
	mu         sync.Mutex
	stored     string
	writes     []string
	written    chan string
	describes  chan checkpointRead
	fetches    chan checkpointRead
	fetch      func(string) (string, []byte)
	fetchCount *int
	fetchError func(string) string
	modify     func(string) int
}

func (s *checkpointServer) replaceStored(cursor string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stored = cursor
}

func (s *checkpointServer) checkpointWrites() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.writes...)
}

func newCheckpointTestConsumer(t *testing.T, s *checkpointServer, callback func(string, int, *pb.LogGroupList)) *consumer {
	t.Helper()
	s.written = make(chan string, 16)
	s.describes = make(chan checkpointRead, 16)
	s.fetches = make(chan checkpointRead, 256)
	c := newOriginalPBConsumer(t, func(req *http.Request) (*http.Response, error) {
		body := []byte("{}")
		switch req.URL.Path {
		case tls.PathDescribeConsumerGroups:
			body = []byte(`{"ConsumerGroups":[{"ConsumerGroupName":"group"}]}`)
		case tls.PathConsumerHeartbeat:
			body = []byte(`{"Shards":[{"TopicId":"topic","ShardId":7}]}`)
		case tls.PathDescribeCheckPoint:
			shard, err := strconv.Atoi(req.URL.Query().Get("ShardId"))
			if err != nil {
				return nil, err
			}
			s.mu.Lock()
			cursor := s.stored
			s.mu.Unlock()
			s.describes <- checkpointRead{shard, cursor}
			body = []byte(fmt.Sprintf(`{"Checkpoint":%q}`, cursor))
		case tls.PathConsumeLogs:
			shard, err := strconv.Atoi(req.URL.Query().Get("ShardId"))
			if err != nil {
				return nil, err
			}
			var request struct{ Cursor string }
			if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
				return nil, err
			}
			select {
			case s.fetches <- checkpointRead{shard, request.Cursor}:
			default:
			}
			if shard == 7 {
				if s.fetchError != nil {
					if code := s.fetchError(request.Cursor); code != "" {
						return originalPBResponse(req, http.StatusConflict, 0, "", "heartbeat-expired", false,
							[]byte(fmt.Sprintf(`{"ErrorCode":%q,"ErrorMessage":"consumer shard ownership expired"}`, code))), nil
					}
				}
				cursor, packet := s.fetch(request.Cursor)
				var count int
				if len(packet) != 0 {
					count = 1
				}
				if s.fetchCount != nil {
					count = *s.fetchCount
				}
				return originalPBResponse(req, http.StatusOK, count, cursor, "fetch", false, packet), nil
			}
			return originalPBResponse(req, http.StatusOK, 0, request.Cursor, "sentinel", false, nil), nil
		case tls.PathModifyCheckPoint:
			var request struct{ Checkpoint string }
			if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
				return nil, err
			}
			s.mu.Lock()
			s.writes = append(s.writes, request.Checkpoint)
			s.mu.Unlock()
			status := http.StatusOK
			if s.modify != nil {
				status = s.modify(request.Checkpoint)
			}
			if status != http.StatusOK {
				s.written <- request.Checkpoint
				return originalPBResponse(req, status, 0, "", "commit-error", false,
					[]byte(`{"ErrorCode":"Unavailable","ErrorMessage":"fixture checkpoint failed"}`)), nil
			}
			s.replaceStored(request.Checkpoint)
			s.written <- request.Checkpoint
		default:
			return nil, fmt.Errorf("unexpected request %s", req.URL.Path)
		}
		return originalPBResponse(req, http.StatusOK, 0, "", "control", false, body), nil
	}, callback)
	c.conf.Original = false
	c.conf.DataFetchIntervalInMillisecond = 5
	c.conf.FlushCheckpointIntervalSecond = 300
	return c
}

func waitCheckpointRead(t *testing.T, ch <-chan checkpointRead, shard int, cursor string) checkpointRead {
	t.Helper()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case item := <-ch:
			if item.shard == shard && (cursor == "" || item.cursor == cursor) {
				t.Logf("shard=%d cursor=%s", item.shard, item.cursor)
				return item
			}
		case <-timer.C:
			t.Fatalf("no read shard=%d cursor=%q", shard, cursor)
		}
	}
}

func waitCheckpointSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("operation did not reach its checkpoint gate")
	}
}

func triggerCheckpointUpload(t *testing.T, c *consumer, s *checkpointServer, want string) {
	t.Helper()
	select {
	case c.commitCh <- struct{}{}:
	case <-time.After(2 * time.Second):
		t.Fatal("checkpoint goroutine did not accept a flush")
	}
	select {
	case cursor := <-s.written:
		require.Equal(t, want, cursor)
	case <-time.After(2 * time.Second):
		t.Fatal("checkpoint goroutine did not call ModifyCheckPoint")
	}
}

func TestCheckpointAdvancingEmptyPageSurvivesRestart(t *testing.T) {
	for _, tc := range []struct {
		name, responseCursor string
		want                 []string
	}{
		{"advances", "empty-end", []string{"empty-end"}},
		{"same EOF", "start", nil},
		{"absent cursor", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &checkpointServer{stored: "start", fetch: func(cursor string) (string, []byte) {
				if cursor == "start" {
					return tc.responseCursor, nil
				}
				return cursor, nil
			}}
			c := newCheckpointTestConsumer(t, s, func(string, int, *pb.LogGroupList) {
				t.Error("an empty page entered the callback")
			})
			t.Cleanup(c.Stop)
			require.NoError(t, c.Start())
			expected := "start"
			if tc.responseCursor != "" {
				expected = tc.responseCursor
			}
			for i := 0; i < 3; i++ {
				waitCheckpointRead(t, s.fetches, 7, expected)
			}
			c.Stop()
			require.Equal(t, tc.want, s.checkpointWrites())
			require.NoError(t, c.Start())
			require.Equal(t, "start", waitCheckpointRead(t, s.describes, 7, "").cursor)
			require.Equal(t, expected, waitCheckpointRead(t, s.describes, 7, "").cursor)
			c.Stop()
			require.Equal(t, tc.want, s.checkpointWrites())
		})
	}
}

func TestCheckpointRejectsOrdinaryResponseCountMismatch(t *testing.T) {
	count := 1
	s := &checkpointServer{stored: "start", fetchCount: &count, fetch: func(string) (string, []byte) {
		return "unverified-tail", nil
	}}
	var callbacks int32
	c := newCheckpointTestConsumer(t, s, func(string, int, *pb.LogGroupList) {
		atomic.AddInt32(&callbacks, 1)
	})
	require.NoError(t, c.Start())
	t.Cleanup(c.Stop)
	first := waitCheckpointRead(t, s.fetches, 7, "")
	second := waitCheckpointRead(t, s.fetches, 7, "")
	c.Stop()
	require.Equal(t, "start", first.cursor)
	require.Equal(t, "start", second.cursor)
	require.Empty(t, s.checkpointWrites())
	require.Zero(t, atomic.LoadInt32(&callbacks))
}

func TestCheckpointRevokedCallbackCannotOverwriteNewOwner(t *testing.T) {
	oldBatch, newBatch := originalPBData(t, "old"), originalPBData(t, "new")
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	var fetchesAtStart int
	var fetchMu sync.Mutex
	s := &checkpointServer{stored: "C0", fetch: func(cursor string) (string, []byte) {
		if cursor != "C0" {
			return cursor, nil
		}
		fetchMu.Lock()
		defer fetchMu.Unlock()
		fetchesAtStart++
		if fetchesAtStart == 1 {
			return "C1", oldBatch
		}
		return "C2", newBatch
	}}
	c := newCheckpointTestConsumer(t, s, func(_ string, _ int, logs *pb.LogGroupList) {
		if logs.LogGroups[0].Source == "old" {
			close(entered)
			<-release
		}
	})
	t.Cleanup(func() { unblock(); c.Stop() })
	require.NoError(t, c.Start())
	waitCheckpointSignal(t, entered)
	require.Equal(t, "C0", waitCheckpointRead(t, s.describes, 7, "").cursor)
	c.heartbeat.setShards([]*tls.ConsumeShard{{TopicID: "topic", ShardID: 8}})
	waitCheckpointRead(t, s.describes, 8, "")
	c.heartbeat.setShards([]*tls.ConsumeShard{{TopicID: "topic", ShardID: 7}})
	require.Equal(t, "C0", waitCheckpointRead(t, s.describes, 7, "").cursor)
	waitCheckpointRead(t, s.fetches, 7, "C2")
	triggerCheckpointUpload(t, c, s, "C2")
	unblock()
	c.Stop()
	require.Equal(t, []string{"C2"}, s.checkpointWrites())
}

func TestCheckpointNewOwnerWaitsForLocalUpload(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusBadRequest} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			packet := originalPBData(t, "batch")
			entered, release := make(chan struct{}), make(chan struct{})
			var once, enterOnce sync.Once
			var fromStart int32
			unblock := func() { once.Do(func() { close(release) }) }
			s := &checkpointServer{stored: "C0",
				fetch: func(cursor string) (string, []byte) {
					if cursor == "C0" && atomic.AddInt32(&fromStart, 1) == 1 {
						return "C1", packet
					}
					return cursor, nil
				},
				modify: func(string) int {
					enterOnce.Do(func() { close(entered) })
					<-release
					return status
				},
			}
			c := newCheckpointTestConsumer(t, s, func(string, int, *pb.LogGroupList) {})
			t.Cleanup(func() { unblock(); c.Stop() })
			require.NoError(t, c.Start())
			require.Equal(t, "C0", waitCheckpointRead(t, s.describes, 7, "").cursor)
			waitCheckpointRead(t, s.fetches, 7, "C1")
			c.commitCh <- struct{}{}
			waitCheckpointSignal(t, entered)
			c.heartbeat.setShards([]*tls.ConsumeShard{{TopicID: "topic", ShardID: 8}})
			waitCheckpointRead(t, s.describes, 8, "")
			c.heartbeat.setShards([]*tls.ConsumeShard{{TopicID: "topic", ShardID: 7}})
			select {
			case item := <-s.describes:
				t.Fatalf("new owner read checkpoint before local upload completed: %+v", item)
			case <-time.After(40 * time.Millisecond):
			}
			unblock()
			want := "C1"
			if status != http.StatusOK {
				want = "C0"
			}
			require.Equal(t, want, waitCheckpointRead(t, s.describes, 7, "").cursor)
			// The new worker reads the stored position. Its EOF has no new
			// cursor, so even a failed old upload must have only one attempt.
			waitCheckpointRead(t, s.fetches, 7, want)
			c.Stop()
			require.Equal(t, []string{"C1"}, s.checkpointWrites())
		})
	}
}

func TestCheckpointHeartbeatExpiryDiscardsPendingBeforeReplacement(t *testing.T) {
	packet := originalPBData(t, "batch")
	var fromStart, expired int32
	s := &checkpointServer{
		stored: "C0",
		fetch: func(cursor string) (string, []byte) {
			if cursor == "C0" {
				if atomic.AddInt32(&fromStart, 1) == 1 {
					return "C1", packet
				}
				return "C2", packet
			}
			return cursor, nil
		},
		fetchError: func(cursor string) string {
			if cursor == "C1" && atomic.CompareAndSwapInt32(&expired, 0, 1) {
				return tls.ErrConsumerHeartbeatExpired
			}
			return ""
		},
	}
	c := newCheckpointTestConsumer(t, s, func(string, int, *pb.LogGroupList) {})
	t.Cleanup(c.Stop)
	require.NoError(t, c.Start())
	require.Equal(t, "C0", waitCheckpointRead(t, s.describes, 7, "").cursor)
	require.Equal(t, "C0", waitCheckpointRead(t, s.describes, 7, "").cursor)
	require.Empty(t, s.checkpointWrites())
	waitCheckpointRead(t, s.fetches, 7, "C2")
	c.Stop()
	require.Equal(t, []string{"C2"}, s.checkpointWrites())
}
func TestCheckpointActiveOwnerRetriesAfterUploadFailure(t *testing.T) {
	var attempt int
	packet := originalPBData(t, "batch")
	s := &checkpointServer{stored: "C0",
		fetch: func(cursor string) (string, []byte) {
			switch cursor {
			case "C0":
				return "C1", packet
			case "C1":
				return "C2", packet
			default:
				return cursor, nil
			}
		},
		modify: func(string) int {
			attempt++
			if attempt == 2 {
				return http.StatusOK
			}
			return http.StatusBadRequest
		},
	}
	c := newCheckpointTestConsumer(t, s, func(string, int, *pb.LogGroupList) {})
	t.Cleanup(c.Stop)
	require.NoError(t, c.Start())
	waitCheckpointRead(t, s.fetches, 7, "C2")
	triggerCheckpointUpload(t, c, s, "C2")
	triggerCheckpointUpload(t, c, s, "C2")
	c.Stop()
	require.NoError(t, c.Start())
	require.Equal(t, "C0", waitCheckpointRead(t, s.describes, 7, "").cursor)
	require.Equal(t, "C2", waitCheckpointRead(t, s.describes, 7, "").cursor)
	c.Stop()
	require.Equal(t, []string{"C2", "C2"}, s.checkpointWrites())
}

func TestCheckpointFailedFinalUploadRestartsFromServer(t *testing.T) {
	packet := originalPBData(t, "batch")
	s := &checkpointServer{stored: "C0",
		fetch: func(cursor string) (string, []byte) {
			if cursor == "C0" {
				return "C1", packet
			}
			return cursor, nil
		},
		modify: func(string) int { return http.StatusBadRequest },
	}
	c := newCheckpointTestConsumer(t, s, func(string, int, *pb.LogGroupList) {})
	t.Cleanup(c.Stop)
	require.NoError(t, c.Start())
	waitCheckpointRead(t, s.fetches, 7, "C1")
	c.Stop()
	require.Equal(t, []string{"C1"}, s.checkpointWrites())
	s.replaceStored("new-server-cursor")
	require.NoError(t, c.Start())
	require.Equal(t, "C0", waitCheckpointRead(t, s.describes, 7, "").cursor)
	require.Equal(t, "new-server-cursor", waitCheckpointRead(t, s.describes, 7, "").cursor)
	waitCheckpointRead(t, s.fetches, 7, "new-server-cursor")
	c.Stop()
	require.Equal(t, []string{"C1"}, s.checkpointWrites())
}

func TestCheckpointGracefulStopFlushesRunningCallback(t *testing.T) {
	packet := originalPBData(t, "tail")
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	s := &checkpointServer{stored: "C0",
		fetch: func(cursor string) (string, []byte) {
			if cursor == "C0" {
				return "tail", packet
			}
			return cursor, nil
		},
	}
	c := newCheckpointTestConsumer(t, s, func(string, int, *pb.LogGroupList) {
		close(entered)
		<-release
	})
	t.Cleanup(func() { unblock(); c.Stop() })
	require.NoError(t, c.Start())
	waitCheckpointSignal(t, entered)
	stopped := make(chan struct{})
	go func() { c.Stop(); close(stopped) }()
	select {
	case <-stopped:
		t.Fatal("Stop returned before the current callback acknowledged its batch")
	case <-time.After(30 * time.Millisecond):
	}
	require.Empty(t, s.checkpointWrites())
	unblock()
	waitCheckpointSignal(t, stopped)
	require.Equal(t, []string{"tail"}, s.checkpointWrites())
}

func TestCheckpointLateExpiryKeepsNewOwnersPendingCursor(t *testing.T) {
	packet := originalPBData(t, "batch")
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	var fromStart, expired int32
	s := &checkpointServer{
		stored: "C0",
		fetch: func(cursor string) (string, []byte) {
			if cursor == "C0" {
				if atomic.AddInt32(&fromStart, 1) == 1 {
					return "C1", packet
				}
				return "C2", packet
			}
			return cursor, nil
		},
		fetchError: func(cursor string) string {
			if cursor == "C1" && atomic.CompareAndSwapInt32(&expired, 0, 1) {
				close(entered)
				<-release
				return tls.ErrConsumerHeartbeatExpired
			}
			return ""
		},
	}
	c := newCheckpointTestConsumer(t, s, func(string, int, *pb.LogGroupList) {})
	t.Cleanup(func() { unblock(); c.Stop() })
	require.NoError(t, c.Start())
	waitCheckpointSignal(t, entered)
	require.Equal(t, "C0", waitCheckpointRead(t, s.describes, 7, "").cursor)
	c.heartbeat.setShards([]*tls.ConsumeShard{{TopicID: "topic", ShardID: 8}})
	waitCheckpointRead(t, s.describes, 8, "")
	c.heartbeat.setShards([]*tls.ConsumeShard{{TopicID: "topic", ShardID: 7}})
	require.Equal(t, "C0", waitCheckpointRead(t, s.describes, 7, "").cursor)
	waitCheckpointRead(t, s.fetches, 7, "C2")
	unblock()
	c.Stop()
	require.Equal(t, []string{"C2"}, s.checkpointWrites())
}

// Drive the heartbeat and worker ticks independently: a revoke followed by
// reassignment can otherwise disappear between two scheduler snapshots.
func TestCheckpointHeartbeatRevokesBeforeNextTick(t *testing.T) {
	for _, reassign := range []bool{false, true} {
		t.Run(fmt.Sprintf("reassign=%v", reassign), func(t *testing.T) {
			packet := originalPBData(t, "batch")
			s := &checkpointServer{stored: "start", fetch: func(string) (string, []byte) { return "old", packet }}
			calls := 0
			c := newCheckpointTestConsumer(t, s, func(string, int, *pb.LogGroupList) { calls++ })
			shard := &tls.ConsumeShard{TopicID: "topic", ShardID: 7}
			key := shardKey(shard)
			tick := func() { c.handleShards(c.heartbeat.getShards()); c.workerWG.Wait() }
			c.heartbeat.setShards([]*tls.ConsumeShard{shard})
			tick()
			tick()
			tick()
			old := c.workerMap[key]
			require.NotNil(t, old)
			require.Equal(t, 1, calls)
			require.Equal(t, "old", c.checkpoint.checkpointMap[key].checkpoint)
			// An unchanged assignment must not discard queued progress.
			c.heartbeat.setShards([]*tls.ConsumeShard{shard})
			require.NotNil(t, c.checkpoint.checkpointMap[key])
			c.heartbeat.setShards(nil)
			if reassign {
				c.heartbeat.setShards([]*tls.ConsumeShard{shard})
			}
			c.checkpoint.uploadCheckpoint()
			require.Empty(t, s.checkpointWrites())
			require.False(t, c.checkpoint.addCheckpoint(old, "stale"))
			tick()
			if reassign {
				fresh := c.workerMap[key]
				require.NotNil(t, fresh)
				require.NotSame(t, old, fresh)
				require.Equal(t, "start", fresh.nextCheckpoint)
				require.True(t, c.checkpoint.addCheckpoint(fresh, "current"))
				c.checkpoint.discardWorker(old)
				c.checkpoint.uploadCheckpoint()
				require.Equal(t, []string{"current"}, s.checkpointWrites())
				fresh.cancel()
			} else {
				require.Empty(t, c.workerMap)
			}
		})
	}
}

func TestCheckpointRevokedDuringFetchDoesNotReachCallback(t *testing.T) {
	packet := originalPBData(t, "batch")
	s := &checkpointServer{stored: "start"}
	calls := 0
	c := newCheckpointTestConsumer(t, s, func(string, int, *pb.LogGroupList) { calls++ })
	sh := &tls.ConsumeShard{TopicID: "topic", ShardID: 7}
	s.fetch = func(string) (string, []byte) {
		c.heartbeat.setShards(nil)
		c.heartbeat.setShards([]*tls.ConsumeShard{sh})
		return "old", packet
	}
	c.heartbeat.setShards([]*tls.ConsumeShard{sh})
	for i := 0; i < 2; i++ {
		c.handleShards(c.heartbeat.getShards())
		c.workerWG.Wait()
	}
	w := c.workerMap[shardKey(sh)]
	defer w.cancel()
	require.Equal(t, waitForRestart, w.loadStatus())
	c.checkpoint.uploadCheckpoint()
	require.Zero(t, calls)
	require.Empty(t, s.checkpointWrites())
	require.Nil(t, w.currLogGroupList)
}

func TestCheckpointReassignedDuringCallbackRejectsOldCompletion(t *testing.T) {
	sh := &tls.ConsumeShard{TopicID: "test-topic", ShardID: 7}
	c := newTestConsumer(t, MetricsLevelCore)
	c.heartbeat.setShards([]*tls.ConsumeShard{sh})
	old := c.newLogConsumer(sh)
	defer old.cancel()
	old.currLogGroupList = &pb.LogGroupList{LogGroups: []*pb.LogGroup{{}}}
	old.batchCheckpoint = "old"
	require.True(t, c.checkpoint.addCheckpoint(old, "previous"))
	old.consumeFunc = func(string, int, *pb.LogGroupList) {
		c.heartbeat.setShards(nil)
		require.Zero(t, c.checkpoint.snapshot().CurrentItems)
		c.heartbeat.setShards([]*tls.ConsumeShard{sh})
		fresh := c.newLogConsumer(sh)
		defer fresh.cancel()
		require.True(t, c.checkpoint.addCheckpoint(fresh, "new"))
	}
	require.NoError(t, old.consume())
	c.checkpoint.discardWorker(old)
	require.Equal(t, uint64(1), c.checkpoint.snapshot().CurrentItems)
	require.Equal(t, "new", c.checkpoint.checkpointMap[shardKey(sh)].checkpoint)
}
