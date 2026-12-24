package producer

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

func sharedLogTagsTestGroup(count int) *pb.LogGroup {
	group := &pb.LogGroup{
		Logs:    make([]*pb.Log, count),
		LogTags: []*pb.LogTag{{Key: "metadata", Value: strings.Repeat("x", 512)}},
	}
	for i := range group.Logs {
		group.Logs[i] = &pb.Log{Time: 1, Contents: []*pb.LogContent{{Key: "msg", Value: "example"}}}
	}
	return group
}

func TestSharedLogTagsFitMemoryBudget(t *testing.T) {
	const count = 4000
	for _, name := range []string{"before-start", "running"} {
		t.Run(name, func(t *testing.T) {
			p := newWriteContractProducer(t, func(cfg *Config) {
				cfg.BatchQueueSize = 5000
				cfg.MaxBlockSec = 0
				cfg.TotalSizeLnBytes = 1 << 20
				cfg.MaxProducerMemoryBytes = 2 << 20
				cfg.MaxBatchSize = 256 << 10
				cfg.LingerTime = time.Minute
			}, func(req *http.Request) (*http.Response, error) {
				return writeContractResponse(req, http.StatusOK, ""), nil
			})
			if name == "running" {
				p.Start()
			}
			group := sharedLogTagsTestGroup(count)
			callback := newWriteContractCallback(count)
			if err := p.SendLogs("", "topic", "", "", group, callback); err != nil {
				t.Fatalf("shared tags exhausted the reservation before the group could enqueue: %v", err)
			}
			if got := p.memoryLimiter.Used(); got <= 0 || got > p.memoryLimiter.payloadLimit {
				t.Fatalf("held reservation = %d, payload limit = %d", got, p.memoryLimiter.payloadLimit)
			}
			p.Close()
			if got := len(callback.success); got != count || len(callback.failure) != 0 {
				t.Fatalf("accepted logs were not all delivered: success=%d failed=%d", got, len(callback.failure))
			}
			if got := p.memoryLimiter.Used(); got != 0 {
				t.Fatalf("graceful Close left %d bytes reserved", got)
			}
		})
	}
}

func TestSharedLogTagsFollowRetainedBatches(t *testing.T) {
	p := newWriteContractProducer(t, func(cfg *Config) {
		cfg.MaxBatchCount = 2
		cfg.MetricsLevel = MetricsLevelDetailed
	}, nil)
	group := sharedLogTagsTestGroup(3)
	tagBytes := int64((&pb.LogGroup{LogTags: group.LogTags}).Size())
	logBytes := int64((&pb.LogGroupList{LogGroups: []*pb.LogGroup{{Logs: group.Logs[:1]}}}).Size())
	if err := p.SendLogs("", "topic", "", "", group, nil); err != nil {
		t.Fatal(err)
	}
	// This call owns a separate tag copy until the dispatcher merges it into
	// the tail group of the earlier call.
	last := sharedLogTagsTestGroup(1)
	if err := p.SendLogs("", "topic", "", "", last, nil); err != nil {
		t.Fatal(err)
	}
	check := func(want [4]int64) {
		t.Helper()
		ingress, aggregate, send, retry, ok := p.memoryLimiter.payloadBreakdown()
		total := want[0] + want[1] + want[2] + want[3]
		got := [4]int64{ingress, aggregate, send, retry}
		if !ok || got != want || p.memoryLimiter.Used() != total {
			t.Fatalf("reservations by stage = %v, total = %d, want %v (%d)", got, p.memoryLimiter.Used(), want, total)
		}
	}
	check([4]int64{4*logBytes + 2*tagBytes, 0, 0, 0})
	for i := 0; i < 4; i++ {
		p.dispatcher.handleLogs(<-p.dispatcher.newLogRecvChan)
	}
	// Both sealed batches reference the first copy.
	first, second := <-p.threadPool.taskChan, <-p.threadPool.taskChan
	check([4]int64{0, 0, 4*logBytes + tagBytes, 0})
	first.movePayloadTo(p.memoryLimiter, payloadStageRetry)
	check([4]int64{0, 0, 2*logBytes + tagBytes, 2 * logBytes})
	p.releaseBatchResources(second)
	check([4]int64{0, 0, 0, 2*logBytes + tagBytes})
	p.releaseBatchResources(first)
	check([4]int64{})
}

func TestSharedLogTagsRejectImpossiblePartialAdmission(t *testing.T) {
	p := newWriteContractProducer(t, func(cfg *Config) { cfg.MaxBlockSec = -1 }, nil)
	group := sharedLogTagsTestGroup(2)
	group.Logs[1].Contents[0].Value = strings.Repeat("y", 32)
	firstReservation := int64((&pb.LogGroup{LogTags: group.LogTags}).Size() +
		(&pb.LogGroupList{LogGroups: []*pb.LogGroup{{Logs: group.Logs[:1]}}}).Size())
	p.memoryLimiter = newMemoryLimiter(firstReservation+1, firstReservation+1)

	result := make(chan error, 1)
	go func() { result <- p.SendLogs("", "topic", "", "", group, nil) }()
	select {
	case err := <-result:
		if !errors.Is(err, ErrMemoryTimeout) {
			t.Fatalf("admission error = %v, want %v", err, ErrMemoryTimeout)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a log cannot wait for tags held by its own SendLogs call")
	}
	if got := len(p.dispatcher.newLogRecvChan); got != 0 {
		t.Fatalf("accepted %d logs, want zero", got)
	}
	if got := p.memoryLimiter.Used(); got != 0 {
		t.Fatalf("whole-group rejection left %d bytes reserved", got)
	}
}

func TestSharedLogTagsRuntimeBackpressureKeepsAcceptedPrefix(t *testing.T) {
	p := newWriteContractProducer(t, func(cfg *Config) { cfg.MaxBlockSec = 0 }, nil)
	group := sharedLogTagsTestGroup(2)
	tagBytes := int64((&pb.LogGroup{LogTags: group.LogTags}).Size())
	logBytes := int64((&pb.LogGroupList{LogGroups: []*pb.LogGroup{{Logs: group.Logs[:1]}}}).Size())
	oneLogWithTags := tagBytes + logBytes
	p.memoryLimiter = newMemoryLimiter(oneLogWithTags, oneLogWithTags)

	err := p.SendLogs("", "topic", "", "", group, nil)
	if !errors.Is(err, ErrMemoryTimeout) {
		t.Fatalf("admission error = %v, want %v", err, ErrMemoryTimeout)
	}
	if got := len(p.dispatcher.newLogRecvChan); got != 1 {
		t.Fatalf("accepted %d logs, want one prefix", got)
	}
	if got := p.memoryLimiter.Used(); got != oneLogWithTags {
		t.Fatalf("accepted prefix reservation = %d, want %d", got, oneLogWithTags)
	}
	p.dispatcher.releasePending()
	if got := p.memoryLimiter.Used(); got != 0 {
		t.Fatalf("releasePending left %d bytes reserved", got)
	}
}

func TestSharedLogTagsAllowConcurrentBlockingAdmissionsToDrain(t *testing.T) {
	p := newWriteContractProducer(t, func(cfg *Config) {
		cfg.MaxBlockSec = -1
		cfg.MaxBatchCount = 1
	}, func(req *http.Request) (*http.Response, error) {
		return writeContractResponse(req, http.StatusOK, ""), nil
	})
	first := sharedLogTagsTestGroup(2)
	tagBytes := (&pb.LogGroup{LogTags: first.LogTags}).Size()
	smallBytes := (&pb.LogGroupList{LogGroups: []*pb.LogGroup{{Logs: first.Logs[:1]}}}).Size()
	bigValue := strings.Repeat("y", tagBytes+8)
	first.Logs[1].Contents[0].Value = bigValue
	bigBytes := (&pb.LogGroupList{LogGroups: []*pb.LogGroup{{Logs: first.Logs[1:]}}}).Size()
	payloadLimit := 2 * (smallBytes + tagBytes)
	if bigBytes <= tagBytes+smallBytes || bigBytes+tagBytes > payloadLimit {
		t.Fatalf("test requires an entry (%d) that fits only after a tag reservation drains (%d/%d)", bigBytes, tagBytes, payloadLimit)
	}
	p.memoryLimiter = newMemoryLimiter(int64(4*payloadLimit), int64(payloadLimit))
	second := sharedLogTagsTestGroup(2)
	second.Logs[1].Contents[0].Value = bigValue
	result := make(chan error, 2)
	for i, group := range []*pb.LogGroup{first, second} {
		go func(group *pb.LogGroup) { result <- p.SendLogs("", "topic", "", "", group, nil) }(group)
		deadline := time.After(2 * time.Second)
		for len(p.dispatcher.newLogRecvChan) != i+1 {
			select {
			case err := <-result:
				t.Fatalf("admission returned before its first batch was drained: %v", err)
			case <-deadline:
				t.Fatalf("starting call %d did not enqueue its first log", i+1)
			case <-time.After(time.Millisecond):
			}
		}
	}
	p.Start()
	for i := 0; i < cap(result); i++ {
		select {
		case err := <-result:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("waiting SendLogs calls held tag memory after all of their accepted logs drained")
		}
	}
	p.Close()
	if got := p.memoryLimiter.Used(); got != 0 {
		t.Fatalf("Close left %d bytes reserved", got)
	}
}

func TestSharedLogTagsPreserveWireBatchLimit(t *testing.T) {
	p := newWriteContractProducer(t, nil, nil)
	group := &pb.LogGroup{
		Logs:    []*pb.Log{{Time: 1}},
		LogTags: []*pb.LogTag{{Key: "label", Value: strings.Repeat("x", int(MaxBatchSize))}},
	}
	err := p.SendLogs("", "topic", "", "", group, nil)
	if err == nil || !strings.Contains(err.Error(), "encoded log group size") {
		t.Fatalf("oversize tagged group returned %v", err)
	}
	if len(p.dispatcher.newLogRecvChan) != 0 || p.memoryLimiter.Used() != 0 {
		t.Fatal("oversize tagged group was held by the producer")
	}
}
