package producer

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

func newPortPreflightProducer(t *testing.T, mutate func(*Config)) *producer {
	t.Helper()
	cfg := GetDefaultProducerConfig()
	cfg.MaxBlockSec, cfg.BatchQueueSize, cfg.MaxProducerMemoryBytes = 0, 100, 1024*1024
	if mutate != nil {
		mutate(cfg)
	}
	p := newProducer(cfg)
	t.Cleanup(func() { p.ForceClose() })
	return p
}

func portLog(value string, time int64) *pb.Log {
	return &pb.Log{Time: time, Contents: []*pb.LogContent{{Key: "k", Value: value}}}
}

func TestPortSendLogsRejectsInvalidAndOversizeBeforeCommit(t *testing.T) {
	var nilTimeNs *pb.Log_TimeNs
	tooLarge := strings.Repeat("a", int(MaxBatchSize)+1024)
	tooLargeTags := strings.Repeat("t", int(MaxBatchSize))
	tests := []struct {
		name   string
		logs   []*pb.Log
		tags   []*pb.LogTag
		mutate func(*Config)
		want   string
	}{
		{name: "nil log", logs: []*pb.Log{nil, portLog("ok", 1)}, want: "log is nil"},
		{name: "nil content", logs: []*pb.Log{portLog("ok", 1), &pb.Log{Time: 1, Contents: []*pb.LogContent{nil}}}, want: "nil content"},
		{name: "nil time nanos", logs: []*pb.Log{portLog("ok", 1), &pb.Log{Time: 1, OptionalTimeNs: nilTimeNs}}, want: "TimeNs is nil"},
		{name: "nil tag", logs: []*pb.Log{portLog("ok", 1)}, tags: []*pb.LogTag{nil}, want: "nil tag"},
		{name: "log over max size", logs: []*pb.Log{&pb.Log{Time: 1}, &pb.Log{Time: 1, Contents: []*pb.LogContent{{Key: "k", Value: tooLarge}}}}, mutate: func(c *Config) { c.TotalSizeLnBytes = 1 << 62 }, want: "larger than the max batch size"},
		{name: "log over total size", logs: []*pb.Log{makeMemoryBudgetLog(16)}, mutate: func(c *Config) { c.TotalSizeLnBytes = 1 }, want: "larger than the total size"},
		{name: "tags over max size", logs: []*pb.Log{&pb.Log{Time: 1}}, tags: []*pb.LogTag{{Key: "k", Value: tooLargeTags}}, mutate: func(c *Config) { c.TotalSizeLnBytes = 1 << 62 }, want: "encoded log group size"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, callback := newPortPreflightProducer(t, tc.mutate), &countingCallback{}
			err := p.SendLogs("", "topic", "source", "file", &pb.LogGroup{Logs: tc.logs, LogTags: tc.tags}, callback)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
			if got := len(p.dispatcher.newLogRecvChan); got != 0 {
				t.Fatalf("expected no queued logs, got %d", got)
			}
			if got := p.memoryLimiter.Used(); got != 0 {
				t.Fatalf("expected no retained memory, got %d", got)
			}
			if atomic.LoadInt32(&callback.successes) != 0 || atomic.LoadInt32(&callback.failures) != 0 {
				t.Fatal("expected no callbacks after rejection")
			}
		})
	}
}

func TestPortSendLogsCommitsIndependentPreparedLogsAndReleases(t *testing.T) {
	p, callback := newPortPreflightProducer(t, nil), &countingCallback{}
	original := []*pb.Log{portLog("first", 0), portLog("second", 100), portLog("third", 200)}
	values := []string{"first", "second", "third"}
	tags := []*pb.LogTag{{Key: "env", Value: "port-preflight"}}
	group := &pb.LogGroup{ContextFlow: "context-flow", LogTags: tags, Logs: original}
	if err := p.SendLogs("", "topic", "source", "file", group, callback); err != nil {
		t.Fatalf("SendLogs failed: %v", err)
	}
	if got := len(p.dispatcher.newLogRecvChan); got != len(original) {
		t.Fatalf("expected %d queued logs, got %d", len(original), got)
	}
	received := make([]*BatchLog, 0, len(original))
	for range original {
		received = append(received, <-p.dispatcher.newLogRecvChan)
	}
	var sharedTags *sharedLogTags
	for i, batchLog := range received {
		if batchLog.Log.Contents[0].Value != values[i] {
			t.Fatalf("log %d value = %q", i, batchLog.Log.Contents[0].Value)
		}
		if batchLog.Key.ContextFlow != "context-flow" || batchLog.Key.CallBackFun != CallBack(callback) {
			t.Fatalf("log %d lost key or callback", i)
		}
		if batchLog.cachedLogSize() != GetLogSize(batchLog.Log) {
			t.Fatalf("log %d size was not cached from preparation", i)
		}
		if sharedTags == nil {
			sharedTags = batchLog.logTags
		} else if batchLog.logTags != sharedTags {
			t.Fatalf("log %d did not share tags", i)
		}
		if i == 0 {
			if original[0].Time != 0 || batchLog.Log == original[0] || batchLog.Log.Time <= 0 {
				t.Fatal("zero-time log must be copied with time and caller value unchanged")
			}
		} else if batchLog.Log != original[i] || batchLog.Log.Time != original[i].Time {
			t.Fatalf("explicit-time log %d was copied or modified", i)
		}
		if i > 0 && batchLog == received[i-1] {
			t.Fatalf("commit reused the template BatchLog at %d", i)
		}
		p.releaseBatchLog(batchLog)
	}
	if got := p.memoryLimiter.Used(); got != 0 {
		t.Fatalf("expected all reservations released, got %d", got)
	}
}

func TestPortPreflightPreparationSharedBySingleAndDirectPut(t *testing.T) {
	p := newPortPreflightProducer(t, nil)
	zeroLog := portLog("single", 0)
	if err := p.SendLog("", "topic", "source", "file", zeroLog, nil); err != nil {
		t.Fatalf("SendLog failed: %v", err)
	}
	single := <-p.dispatcher.newLogRecvChan
	if zeroLog.Time != 0 || single.Log == zeroLog || single.Log.Time <= 0 {
		t.Fatal("zero-time SendLog must be copied with automatic time")
	}
	p.releaseBatchLog(single)

	explicitLog := portLog("direct", 1)
	direct := &BatchLog{Key: BatchKey{Topic: "topic"}, Log: explicitLog}
	if err := p.putToDispatcher(direct); err != nil {
		t.Fatalf("putToDispatcher failed: %v", err)
	}
	if direct.Log != explicitLog || direct.cachedLogSize() <= 0 {
		t.Fatal("direct preparation must retain explicit log and cache size")
	}
	if queued := <-p.dispatcher.newLogRecvChan; queued != direct {
		t.Fatal("direct BatchLog must be enqueued unchanged")
	} else {
		p.releaseBatchLog(queued)
	}
	if err := p.putToDispatcher(&BatchLog{Key: BatchKey{Topic: "topic"}, Log: nil}); err == nil {
		t.Fatal("expected nil direct log to fail")
	}
	if got := len(p.dispatcher.newLogRecvChan); got != 0 || p.memoryLimiter.Used() != 0 {
		t.Fatalf("invalid direct put left queue=%d memory=%d", got, p.memoryLimiter.Used())
	}
}

// A single sender with a 1 MiB budget leaves 512 KiB for payloads.
func newFixedPayloadLimitPreflightProducer(t *testing.T, metrics bool) *producer {
	t.Helper()
	cfg := GetDefaultProducerConfig()
	cfg.MaxBlockSec = 0
	cfg.TotalSizeLnBytes = 1 << 20
	cfg.MaxProducerMemoryBytes = 1 << 20
	cfg.MaxBatchSize = 1 << 20
	cfg.BatchQueueSize = 128
	cfg.MaxSenderCount = 1
	if metrics {
		cfg.MetricsLevel = MetricsLevelCore
	}
	p := newProducer(cfg)
	t.Cleanup(func() { p.ForceClose() })
	return p
}

func fixedLimitLargeLog(valueBytes int) *pb.Log {
	return &pb.Log{Time: 1700000000123, Contents: []*pb.LogContent{{Key: "key", Value: strings.Repeat("a", valueBytes)}}}
}

func fixedLimitTags(valueBytes int) []*pb.LogTag {
	return []*pb.LogTag{{Key: "region", Value: strings.Repeat("x", valueBytes)}}
}

func TestPortSendLogsFixedPayloadLimitRejectsImpossibleLogBeforeEnqueue(t *testing.T) {
	tests := []struct {
		name string
		logs []*pb.Log
		tags []*pb.LogTag
	}{
		{name: "oversize alone", logs: []*pb.Log{fixedLimitLargeLog(600 << 10)}},
		{name: "oversize after small log", logs: []*pb.Log{portLog("small", 1), fixedLimitLargeLog(600 << 10)}},
		{name: "large with tags alone", logs: []*pb.Log{fixedLimitLargeLog(470 << 10)}, tags: fixedLimitTags(64 << 10)},
		{name: "large with tags after small log", logs: []*pb.Log{portLog("small", 1), fixedLimitLargeLog(470 << 10)}, tags: fixedLimitTags(64 << 10)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, callback := newFixedPayloadLimitPreflightProducer(t, true), &countingCallback{}
			if got := p.memoryLimiter.payloadLimit; got != 512<<10 {
				t.Fatalf("payloadLimit = %d, want 512KiB", got)
			}
			err := p.SendLogs("", "topic", "foo", "file", &pb.LogGroup{Logs: tc.logs, LogTags: tc.tags}, callback)
			if !errors.Is(err, ErrMemoryTimeout) {
				t.Fatalf("SendLogs err = %v, want ErrMemoryTimeout", err)
			}
			if got := len(p.dispatcher.newLogRecvChan); got != 0 {
				t.Fatalf("queue length = %d, want zero enqueued logs", got)
			}
			if got := p.memoryLimiter.Used(); got != 0 {
				t.Fatalf("reserved memory = %d, want zero", got)
			}
			if got := p.memoryLimiter.PayloadRejected(); got != 1 {
				t.Fatalf("payloadRejected = %d, want exactly one", got)
			}
			if got := atomic.LoadInt64(&p.stats.rejectedManagedAdmission); got != 1 {
				t.Fatalf("rejectedManagedAdmission = %d, want exactly one", got)
			}
			if got := atomic.LoadInt64(&p.stats.rejectedInvalidArgument); got != 0 {
				t.Fatalf("rejectedInvalidArgument = %d, want zero", got)
			}
			if got := atomic.LoadInt64(&p.stats.rejectedClosed); got != 0 {
				t.Fatalf("rejectedClosed = %d, want zero", got)
			}
			if atomic.LoadInt32(&callback.successes) != 0 || atomic.LoadInt32(&callback.failures) != 0 {
				t.Fatal("impossible preflight rejection must not invoke any callback")
			}
		})
	}
}

func TestPortSendLogsFixedPayloadLimitFlowsFittingLogsAndTags(t *testing.T) {
	p, callback := newFixedPayloadLimitPreflightProducer(t, true), &countingCallback{}
	logs := []*pb.Log{portLog("small", 1), fixedLimitLargeLog(100 << 10)}
	tags := fixedLimitTags(64 << 10)
	if err := p.SendLogs("", "topic", "foo", "file", &pb.LogGroup{Logs: logs, LogTags: tags}, callback); err != nil {
		t.Fatalf("fitting group rejected: %v", err)
	}
	if got := len(p.dispatcher.newLogRecvChan); got != len(logs) {
		t.Fatalf("queue length = %d, want %d", got, len(logs))
	}
	if got := p.memoryLimiter.Used(); got <= 0 || got > p.memoryLimiter.payloadLimit {
		t.Fatalf("used = %d, want within (0, %d]", got, p.memoryLimiter.payloadLimit)
	}
	for range logs {
		p.releaseBatchLog(<-p.dispatcher.newLogRecvChan)
	}
	if got := p.memoryLimiter.Used(); got != 0 {
		t.Fatalf("released memory = %d, want zero", got)
	}
	if got := p.memoryLimiter.PayloadRejected(); got != 0 {
		t.Fatalf("PayloadRejected = %d, want zero", got)
	}
}

func TestPortSendLogsFixedPayloadLimitDoesNotPreRejectGroupByTotalSize(t *testing.T) {
	p := newFixedPayloadLimitPreflightProducer(t, false)
	// Each ~300KiB log fits the 512KiB empty-queue limit, but two exceed it.
	// The group preflight must not reject the whole group; the first log flows
	// and the second hits the unchanged runtime budget path.
	logs := []*pb.Log{fixedLimitLargeLog(300 << 10), fixedLimitLargeLog(300 << 10)}
	err := p.SendLogs("", "topic", "foo", "file", &pb.LogGroup{Logs: logs}, nil)
	if !errors.Is(err, ErrMemoryTimeout) {
		t.Fatalf("SendLogs err = %v, want runtime ErrMemoryTimeout", err)
	}
	if got := len(p.dispatcher.newLogRecvChan); got != 1 {
		t.Fatalf("queue length = %d, want exactly the first fitting log", got)
	}
	if got := p.memoryLimiter.Used(); got <= 0 {
		t.Fatalf("first log must retain its reservation, got %d", got)
	}
}

func TestPortSendLogsExhaustedPayloadRejectsOnlyGroupHead(t *testing.T) {
	tests := []struct {
		name           string
		blockTimeout   time.Duration
		logs           []*pb.Log
		wantMemory     bool
		wantContains   string
		wantInvalid    int64
		wantRejections int64
	}{
		{
			name:           "zero timeout rejects valid head before later invalid entry",
			blockTimeout:   0,
			logs:           []*pb.Log{portLog("first", 1), nil},
			wantMemory:     true,
			wantRejections: 1,
		},
		{
			name:         "blocking timeout keeps whole-group validation",
			blockTimeout: time.Millisecond,
			logs:         []*pb.Log{portLog("first", 1), nil},
			wantContains: "log is nil",
			wantInvalid:  1,
		},
		{
			name:         "invalid first still precedes exhausted budget",
			blockTimeout: 0,
			logs:         []*pb.Log{nil, portLog("first", 1)},
			wantContains: "log is nil",
			wantInvalid:  1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, callback := newFixedPayloadLimitPreflightProducer(t, true), &countingCallback{}
			p.memoryBlockTimeout = tc.blockTimeout
			limit := p.memoryLimiter.payloadLimit
			if _, _, err := p.memoryLimiter.acquirePayloadWithCancelOutcome(limit, 0, nil); err != nil {
				t.Fatalf("fill payload budget: %v", err)
			}

			err := p.SendLogs("", "topic", "foo", "file", &pb.LogGroup{Logs: tc.logs}, callback)
			if tc.wantMemory {
				if !errors.Is(err, ErrMemoryTimeout) {
					t.Fatalf("SendLogs err = %v, want ErrMemoryTimeout", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantContains) {
				t.Fatalf("SendLogs err = %v, want %q", err, tc.wantContains)
			}
			if got := len(p.dispatcher.newLogRecvChan); got != 0 {
				t.Fatalf("queue length = %d, want zero", got)
			}
			if got := p.memoryLimiter.Used(); got != limit {
				t.Fatalf("used = %d, want unchanged budget %d", got, limit)
			}
			if got := p.memoryLimiter.PayloadRejected(); got != tc.wantRejections {
				t.Fatalf("PayloadRejected = %d, want %d", got, tc.wantRejections)
			}
			if got := atomic.LoadInt64(&p.stats.rejectedManagedAdmission); got != tc.wantRejections {
				t.Fatalf("rejectedManagedAdmission = %d, want %d", got, tc.wantRejections)
			}
			if got := atomic.LoadInt64(&p.stats.rejectedInvalidArgument); got != tc.wantInvalid {
				t.Fatalf("rejectedInvalidArgument = %d, want %d", got, tc.wantInvalid)
			}
			if atomic.LoadInt32(&callback.successes) != 0 || atomic.LoadInt32(&callback.failures) != 0 {
				t.Fatal("rejected group must not invoke callbacks")
			}
		})
	}
}

func TestPortPreparedLogWireSizeMatchesFilledTime(t *testing.T) {
	existingNs := &pb.Log_TimeNs{TimeNs: 123456}
	tests := []struct {
		name string
		log  *pb.Log
		ns   bool
	}{
		{name: "zero time", log: portLog("value", 0)},
		{name: "zero time nanosecond", log: portLog("value", 0), ns: true},
		{name: "negative time", log: portLog("value", -1700000000000)},
		{name: "negative time nanosecond", log: portLog("value", -1700000000000), ns: true},
		{name: "positive time", log: portLog("value", 1700000000123)},
		{name: "positive time nanosecond", log: portLog("value", 1700000000123), ns: true},
		{name: "existing time nanos preserved", log: &pb.Log{Time: 0, Contents: []*pb.LogContent{{Key: "k", Value: "v"}}, OptionalTimeNs: existingNs}, ns: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			originalTime := tc.log.Time
			originalTimeNs := tc.log.OptionalTimeNs
			filled := *tc.log
			EnsureLogTime(&filled, tc.ns)
			want := filled.Size()
			if got := preparedLogWireSize(tc.log, tc.ns); got != want {
				t.Fatalf("preparedLogWireSize = %d, want filled size %d", got, want)
			}
			if tc.log.Time != originalTime {
				t.Fatalf("preflight mutated caller time: %d -> %d", originalTime, tc.log.Time)
			}
			if tc.log.OptionalTimeNs != originalTimeNs {
				t.Fatal("preflight must not allocate or replace the TimeNs oneof pointer")
			}
		})
	}
}

func TestPortSendLogsPreflightAllocsStayConstantForLargeGroups(t *testing.T) {
	for _, tc := range []struct {
		name             string
		enableNanosecond bool
	}{
		{name: "millisecond", enableNanosecond: false},
		{name: "nanosecond", enableNanosecond: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newFixedPayloadLimitPreflightProducer(t, false)
			p.config.EnableNanosecond = tc.enableNanosecond
			groups := map[int]*pb.LogGroup{}
			for _, n := range []int{1, 64, 4096} {
				logs := make([]*pb.Log, n)
				for i := 0; i < n-1; i++ {
					logs[i] = portLog("small", 0)
				}
				// The impossible log is last, so the first pass walks every entry
				// before rejecting and the allocation count must not track n.
				logs[n-1] = fixedLimitLargeLog(600 << 10)
				groups[n] = &pb.LogGroup{Logs: logs}
			}
			for _, n := range []int{1, 64, 4096} {
				group := groups[n]
				var sendErr error
				allocs := testing.AllocsPerRun(20, func() {
					sendErr = p.SendLogs("", "topic", "foo", "file", group, nil)
				})
				if !errors.Is(sendErr, ErrMemoryTimeout) {
					t.Fatalf("n=%d SendLogs err = %v, want ErrMemoryTimeout", n, sendErr)
				}
				if allocs > 16 {
					t.Fatalf("n=%d preflight allocated %.2f objects per call, want a constant bound <= 16", n, allocs)
				}
			}
		})
	}
}
