package producer

import (
	"errors"
	"io/ioutil"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-kit/kit/log"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/volcengine/volc-sdk-golang/service/tls"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

type contractTransport func(*http.Request) (*http.Response, error)

func (f contractTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type writeContractCallback struct {
	success chan *Result
	failure chan *Result
}

func newWriteContractCallback(capacity int) *writeContractCallback {
	return &writeContractCallback{make(chan *Result, capacity), make(chan *Result, capacity)}
}

func (c *writeContractCallback) Success(result *Result) { c.success <- result }
func (c *writeContractCallback) Fail(result *Result)    { c.failure <- result }

func newWriteContractProducer(t *testing.T, change func(*Config), transport contractTransport) *producer {
	t.Helper()
	cfg := GetDefaultProducerConfig()
	cfg.Endpoint = "http://tls.test"
	cfg.Region = "cn-beijing"
	cfg.AccessKeyID = "local-test"
	// The client signs before reaching the test transport. Use a per-test secret.
	cfg.AccessKeySecret = uuid.New().String()
	cfg.BatchQueueSize = 100
	cfg.MaxSenderCount = 1
	cfg.LingerTime = 101 * time.Millisecond
	cfg.BaseRetryBackoffMs = 1
	cfg.MaxRetryBackoffMs = 10
	cfg.ClientRetryPolicy = &tls.RetryPolicy{MaxAttempts: 1}
	var logger log.Logger = log.NewNopLogger()
	cfg.Logger = &logger
	if change != nil {
		change(cfg)
	}
	p := NewProducer(cfg).(*producer)
	require.NoError(t, p.cli.SetHttpClient(&http.Client{Transport: transport}))
	t.Cleanup(p.ForceClose)
	return p
}

func writeContractResponse(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		Request:    req,
		StatusCode: status,
		Header:     http.Header{"X-Tls-Requestid": []string{"test-request"}},
		Body:       ioutil.NopCloser(strings.NewReader(body)),
	}
}

type capturedProducerWrite struct {
	method string
	path   string
	topic  string
	header http.Header
	body   []byte
}

func TestProducerSharedWriteWire(t *testing.T) {
	const topic = "b1020acd-cc63-4239-a213-b4a779e182b7"
	baseTime := time.Now().Add(-time.Hour).Unix() * 1000
	captures := make(chan capturedProducerWrite, 8)
	callback := newWriteContractCallback(8)
	p := newWriteContractProducer(t, func(cfg *Config) {
		cfg.EnableNanosecond = true
		cfg.LingerTime = 30 * time.Second
	}, func(req *http.Request) (*http.Response, error) {
		body, err := ioutil.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		captures <- capturedProducerWrite{req.Method, req.URL.Path, req.URL.Query().Get("TopicId"), req.Header.Clone(), body}
		return writeContractResponse(req, http.StatusOK, ""), nil
	})
	var api Producer = p
	api.Start()
	first := &pb.LogGroup{
		Source:      "body-source",
		FileName:    "body-filename",
		ContextFlow: "ctx",
		LogTags:     []*pb.LogTag{{Key: "env", Value: "first"}, {Key: "empty", Value: ""}},
		Logs: []*pb.Log{
			{Contents: []*pb.LogContent{{Key: "test", Value: "auto-nanos"}}},
			{Time: baseTime, OptionalTimeNs: &pb.Log_TimeNs{TimeNs: 0}},
			{Time: baseTime / 1000, OptionalTimeNs: &pb.Log_TimeNs{TimeNs: 123456}},
		},
	}
	require.NoError(t, api.SendLogs("0", topic, "arg-source", "arg-file", first, callback))
	require.Zero(t, first.Logs[0].Time)
	require.Nil(t, first.Logs[0].OptionalTimeNs)
	first.LogTags[0].Value = "modified after submission"
	require.NoError(t, api.SendLogs("0", topic, "arg-source", "arg-file", &pb.LogGroup{
		ContextFlow: "ctx",
		LogTags:     []*pb.LogTag{{Key: "env", Value: "second"}},
		Logs:        []*pb.Log{{Time: baseTime + 1}},
	}, callback))
	require.NoError(t, api.SendLog("", topic, "arg-source", "arg-file", &pb.Log{Time: baseTime + 2}, callback))
	api.Close()

	require.Len(t, callback.success, 5)
	require.Empty(t, callback.failure)
	require.Zero(t, atomic.LoadInt64(&p.producerLogGroupSize))
	require.Len(t, captures, 2)
	for len(captures) > 0 {
		request := <-captures
		require.Equal(t, http.MethodPost, request.method)
		require.Equal(t, "/PutLogs", request.path)
		require.Equal(t, topic, request.topic)
		require.Equal(t, "application/x-protobuf", request.header.Get("Content-Type"))
		require.NotEmpty(t, request.header.Get("Authorization"))
		require.Equal(t, "lz4", request.header.Get("x-tls-compresstype"))
		rawSize, err := strconv.ParseInt(request.header.Get("x-tls-bodyrawsize"), 10, 64)
		require.NoError(t, err)
		payload, err := tls.GetLogGroupList("lz4", rawSize, request.body)
		require.NoError(t, err)
		require.Equal(t, rawSize, int64(payload.Size()))
		groups := payload.LogGroups
		if request.header.Get("x-tls-hashkey") == "" {
			require.Equal(t, "1", request.header.Get("log-count"))
			require.Equal(t, strconv.FormatInt(baseTime+2, 10), request.header.Get("earliest-log-time"))
			require.Equal(t, strconv.FormatInt(baseTime+2, 10), request.header.Get("latest-log-time"))
			require.Len(t, groups, 1)
			require.Equal(t, "arg-source", groups[0].Source)
			require.Equal(t, "arg-file", groups[0].FileName)
			require.Empty(t, groups[0].LogTags)
			require.Len(t, groups[0].Logs, 1)
			require.Nil(t, groups[0].Logs[0].GetOptionalTimeNs())
			continue
		}

		require.Equal(t, "0", request.header.Get("x-tls-hashkey"))
		require.Equal(t, "4", request.header.Get("log-count"))
		require.Equal(t, strconv.FormatInt(baseTime, 10), request.header.Get("earliest-log-time"))
		require.Len(t, groups, 2)
		for _, group := range groups {
			require.Equal(t, "arg-source", group.Source)
			require.Equal(t, "arg-file", group.FileName)
			require.Equal(t, "ctx", group.ContextFlow)
		}
		require.Equal(t, []*pb.LogTag{{Key: "env", Value: "first"}, {Key: "empty", Value: ""}}, groups[0].LogTags)
		require.Equal(t, []*pb.LogTag{{Key: "env", Value: "second"}}, groups[1].LogTags)
		logs := groups[0].Logs
		require.Len(t, logs, 3)
		require.Len(t, groups[1].Logs, 1)
		require.Positive(t, logs[0].Time)
		require.Equal(t, strconv.FormatInt(logs[0].Time, 10), request.header.Get("latest-log-time"))
		require.NotNil(t, logs[0].GetOptionalTimeNs())
		require.Less(t, logs[0].GetTimeNs(), uint32(1_000_000))
		require.NotNil(t, logs[1].GetOptionalTimeNs())
		require.Zero(t, logs[1].GetTimeNs())
		require.Equal(t, uint32(123456), logs[2].GetTimeNs())
		require.Nil(t, groups[1].Logs[0].GetOptionalTimeNs())
	}
}

func TestProducerSharedAdmissionRejectsOversizeEnvelope(t *testing.T) {
	p := newWriteContractProducer(t, nil, nil)
	entry := &pb.Log{Time: 1, Contents: []*pb.LogContent{{Value: strings.Repeat("x", int(MaxBatchSize)-32)}}}
	fileName := strings.Repeat("f", 128)
	envelope := &pb.LogGroupList{LogGroups: []*pb.LogGroup{{FileName: fileName, Logs: []*pb.Log{entry}}}}
	require.Less(t, int64(entry.Size()), MaxBatchSize)
	require.Greater(t, int64(envelope.Size()), MaxBatchSize)
	require.Error(t, p.SendLog("", "topic", "source", fileName, entry, nil))
	require.Empty(t, p.dispatcher.newLogRecvChan)
}

func TestProducerSharedAdmissionRejectsMalformedLog(t *testing.T) {
	p := newWriteContractProducer(t, nil, nil)
	require.Error(t, p.SendLog("", "topic", "", "", nil, nil))
	require.Error(t, p.SendLogs("", "topic", "", "", nil, nil))
	require.Error(t, p.SendLogs("", "topic", "", "", &pb.LogGroup{Logs: []*pb.Log{nil}}, nil))
	require.Error(t, p.SendLog("", "topic", "", "", &pb.Log{Contents: []*pb.LogContent{nil}}, nil))
	var nilNanos *pb.Log_TimeNs
	require.Error(t, p.SendLog("", "topic", "", "", &pb.Log{Time: 1, OptionalTimeNs: nilNanos}, nil))
	require.Error(t, p.SendLogs("", "topic", "", "", &pb.LogGroup{Logs: []*pb.Log{{Time: 1}}, LogTags: []*pb.LogTag{nil}}, nil))
	require.Empty(t, p.dispatcher.newLogRecvChan)
}

func TestProducerSharedRetryAndPermanentFailure(t *testing.T) {
	var retryRequests, permanentRequests int64
	p := newWriteContractProducer(t, func(cfg *Config) {
		cfg.MaxBatchCount = 1
		cfg.Retries = 1
	}, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Query().Get("TopicId") {
		case "retry":
			if atomic.AddInt64(&retryRequests, 1) == 1 {
				return writeContractResponse(req, http.StatusServiceUnavailable, `{"ErrorCode":"Unavailable","ErrorMessage":"retry"}`), nil
			}
			return writeContractResponse(req, http.StatusOK, ""), nil
		default:
			atomic.AddInt64(&permanentRequests, 1)
			return writeContractResponse(req, http.StatusBadRequest, `{"ErrorCode":"InvalidArgument","ErrorMessage":"permanent"}`), nil
		}
	})
	p.Start()
	callback := newWriteContractCallback(4)
	require.NoError(t, p.SendLog("0", "retry", "source", "file", &pb.Log{Time: 1}, callback))
	require.NoError(t, p.SendLog("", "permanent", "source", "file", &pb.Log{Time: 1}, callback))
	select {
	case result := <-callback.success:
		require.True(t, result.SuccessFlag)
		require.Len(t, result.Attempts, 2)
		require.False(t, result.Attempts[0].SuccessFlag)
		require.True(t, result.Attempts[1].SuccessFlag)
	case <-time.After(5 * time.Second):
		t.Fatal("503 and subsequent successful retry did not finish")
	}
	select {
	case result := <-callback.failure:
		require.False(t, result.SuccessFlag)
		require.Len(t, result.Attempts, 1)
	case <-time.After(5 * time.Second):
		t.Fatal("permanent failure did not invoke the callback")
	}
	p.Close()
	require.EqualValues(t, 2, atomic.LoadInt64(&retryRequests))
	require.EqualValues(t, 1, atomic.LoadInt64(&permanentRequests))
	require.Empty(t, callback.success)
	require.Empty(t, callback.failure)
	require.Zero(t, atomic.LoadInt64(&p.producerLogGroupSize))
	retryBatches := p.dispatcher.retryQueue.batch
	require.Empty(t, retryBatches)
	for _, retainedBatch := range retryBatches[:cap(retryBatches)] {
		require.Nil(t, retainedBatch)
	}
}

func TestProducerSharedCloseRacingWithRetryEnqueue(t *testing.T) {
	beforeRetry := make(chan struct{})
	resumeRetry := make(chan struct{})
	var resumeOnce sync.Once
	resume := func() { resumeOnce.Do(func() { close(resumeRetry) }) }
	p := newWriteContractProducer(t, func(cfg *Config) {
		cfg.MaxBatchCount = 1
		var logger log.Logger = log.LoggerFunc(func(keyvals ...interface{}) error {
			for _, val := range keyvals {
				if val == "Send to retry queue" {
					close(beforeRetry)
					<-resumeRetry
				}
			}
			return nil
		})
		cfg.Logger = &logger
	}, func(req *http.Request) (*http.Response, error) {
		return writeContractResponse(req, http.StatusServiceUnavailable, `{"ErrorCode":"Unavailable","ErrorMessage":"retry"}`), nil
	})
	t.Cleanup(resume)
	p.Start()
	callback := newWriteContractCallback(4)
	require.NoError(t, p.SendLog("", "topic", "source", "file", &pb.Log{Time: 1}, callback))
	select {
	case <-beforeRetry:
	case <-time.After(5 * time.Second):
		t.Fatal("sender did not reach the retry queue")
	}
	finished := make(chan struct{})
	go func() {
		p.Close()
		close(finished)
	}()
	select {
	case <-p.threadPool.stopCh:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not drain the queue before the in-flight sender finished")
	}
	resume()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not finish after the sender resumed")
	}
	require.Empty(t, callback.success)
	require.Len(t, callback.failure, 1)
	require.Len(t, (<-callback.failure).Attempts, 1)
	require.Empty(t, p.dispatcher.retryQueue.batch)
	require.Zero(t, atomic.LoadInt64(&p.producerLogGroupSize))
}

func TestProducerSharedForceCloseReleasesPending(t *testing.T) {
	callback := newWriteContractCallback(2)
	p := newWriteContractProducer(t, nil, nil)
	require.NoError(t, p.SendLog("", "topic", "source", "file", &pb.Log{Time: 1}, callback))
	require.Len(t, p.dispatcher.newLogRecvChan, 1)
	p.ForceClose()
	require.Empty(t, p.dispatcher.newLogRecvChan)
	require.Empty(t, callback.success)
	require.Empty(t, callback.failure)
	require.Error(t, p.SendLog("", "topic", "source", "file", &pb.Log{Time: 1}, callback))
	require.Error(t, p.SendLogs("", "topic", "source", "file", &pb.LogGroup{}, callback))
}

func TestProducerSharedCloseDrainsAcceptedLogs(t *testing.T) {
	const workers = 24
	const logsPerWorker = 24
	const total = workers * logsPerWorker
	callback := newWriteContractCallback(total)
	p := newWriteContractProducer(t, nil, func(req *http.Request) (*http.Response, error) {
		return writeContractResponse(req, http.StatusOK, ""), nil
	})
	p.Start()
	var accepted int64
	var senders sync.WaitGroup
	firstWrite := make(chan struct{}, workers)
	for i := 0; i < workers; i++ {
		senders.Add(1)
		go func(i int) {
			defer senders.Done()
			for j := 0; j < logsPerWorker; j++ {
				err := p.SendLog("", "topic", strconv.Itoa(i), "file", &pb.Log{Time: 1}, callback)
				if err == nil {
					atomic.AddInt64(&accepted, 1)
				} else if !errors.Is(err, errProducerClosed) &&
					!(errors.Is(err, ErrMemoryTimeout) && atomic.LoadInt32(&p.closing) != 0) {
					t.Errorf("SendLog: %v", err)
				}
				if j == 0 {
					firstWrite <- struct{}{}
				}
			}
		}(i)
	}
	<-firstWrite
	p.Close()
	senders.Wait()
	require.Positive(t, accepted)
	require.Len(t, callback.success, int(accepted))
	require.Empty(t, callback.failure)
	require.Zero(t, atomic.LoadInt64(&p.producerLogGroupSize))
}

func TestProducerSharedCloseUnblocksMemoryAdmission(t *testing.T) {
	p := newWriteContractProducer(t, func(cfg *Config) {
		cfg.MaxBlockSec = -1
	}, nil)
	atomic.StoreInt64(&p.producerLogGroupSize, p.config.TotalSizeLnBytes+1)
	defer atomic.StoreInt64(&p.producerLogGroupSize, 0)
	finished := make(chan error, 1)
	go func() {
		finished <- p.SendLog("", "topic", "source", "file", &pb.Log{Time: 1}, nil)
	}()
	select {
	case err := <-finished:
		t.Fatalf("memory admission terminated before shutdown: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	p.Close()
	select {
	case err := <-finished:
		require.EqualError(t, err, "the producer is closed")
	case <-time.After(300 * time.Millisecond):
		t.Fatal("Close did not wake the blocked SendLog")
	}
}

func TestProducerSharedCloseDrainsBeforeStart(t *testing.T) {
	callback := newWriteContractCallback(2)
	p := newWriteContractProducer(t, nil, func(req *http.Request) (*http.Response, error) {
		return writeContractResponse(req, http.StatusOK, ""), nil
	})
	require.NoError(t, p.SendLog("", "topic", "source", "file", &pb.Log{Time: 1}, callback))
	p.Close()
	require.Len(t, callback.success, 1)
	require.Empty(t, callback.failure)
	require.Empty(t, p.dispatcher.newLogRecvChan)
}

func TestProducerClosedTakesPrecedenceOverCircuitDrop(t *testing.T) {
	p := newWriteContractProducer(t, func(cfg *Config) {
		cfg.CircuitBreaker.Enabled = true
		cfg.CircuitBreaker.ConsecutiveFailures = 1
		cfg.CircuitBreaker.OpenDuration = time.Hour
		cfg.FailurePolicy = FailurePolicyDropWithCallback
	}, nil)
	p.failureController.afterSend(classifiedFailure{Kind: FailureKindThrottled, Retryable: true}, false, 0)
	p.Close()
	callback := newWriteContractCallback(2)
	entry := &pb.Log{Time: 1}
	require.EqualError(t, p.SendLog("", "topic", "source", "file", entry, callback), "the producer is closed")
	require.EqualError(t, p.SendLogs("", "topic", "source", "file", &pb.LogGroup{Logs: []*pb.Log{entry}}, callback), "the producer is closed")
	require.Empty(t, callback.success)
	require.Empty(t, callback.failure)
}
