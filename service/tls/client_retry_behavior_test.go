package tls

import (
	"context"
	"errors"
	"io"
	"io/ioutil"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

func TestPutLogsUsesClientRetryPolicyBeforeReturningToCaller(t *testing.T) {
	transport := &retryCountingRoundTripper{}
	client := NewClient("http://example.com", "ak", "sk", "", "cn-north-1")
	if err := client.SetHttpClient(&http.Client{Transport: transport, Timeout: time.Second}); err != nil {
		t.Fatalf("SetHttpClient failed: %v", err)
	}
	client.SetRetryPolicy(RetryPolicy{
		TotalTimeout:        30 * time.Second,
		InitialInterval:     100 * time.Millisecond,
		MaxInterval:         100 * time.Millisecond,
		Multiplier:          1,
		RandomizationFactor: 0.1,
		MaxAttempts:         2,
	})

	_, err := client.PutLogs(&PutLogsRequest{
		TopicID:      "topic",
		CompressType: CompressLz4,
		LogBody: &pb.LogGroupList{LogGroups: []*pb.LogGroup{{
			Logs: []*pb.Log{{Time: 1, Contents: []*pb.LogContent{{Key: "k", Value: "v"}}}},
		}}},
	})
	if err != nil {
		t.Fatalf("PutLogs failed: %v", err)
	}
	if got := atomic.LoadInt32(&transport.calls); got != 2 {
		t.Fatalf("expected one client-level retry before returning, got %d calls", got)
	}
}

func TestRequestDelayedResponseBody(t *testing.T) {
	const payload = `{"Topics":[]}`
	for _, test := range []struct {
		name     string
		timeout  time.Duration
		sendBody bool
	}{
		{"read_after_request_returns", 2 * time.Minute, true},
		{"http_client_timeout", 500 * time.Millisecond, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			startBody := make(chan struct{})
			done := make(chan struct{})
			defer close(done)
			var requestCtx context.Context
			client := newTestClient(rtFunc(func(req *http.Request) (*http.Response, error) {
				requestCtx = req.Context()
				reader, writer := io.Pipe()
				go func() {
					defer writer.Close()
					select {
					case <-startBody:
						_, _ = io.WriteString(writer, payload)
					case <-req.Context().Done():
						_ = writer.CloseWithError(req.Context().Err())
					case <-done:
					}
				}()
				return &http.Response{StatusCode: http.StatusOK, Body: reader}, nil
			}))
			client.Client.Timeout = test.timeout
			client.SetRetryPolicy(RetryPolicy{TotalTimeout: RetryPolicyTotalTimeoutMin})

			response, err := client.Request(http.MethodGet, PathDescribeTopics, nil, map[string]string{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if test.sendBody {
				if err := requestCtx.Err(); err != nil {
					t.Fatalf("request context completed before reading body: %v", err)
				}
				deadline, ok := requestCtx.Deadline()
				if !ok || time.Until(deadline) <= RetryPolicyTotalTimeoutMin {
					t.Fatalf("HTTP timeout replaced by retry window: %v", deadline)
				}
				close(startBody)
				body, err := ioutil.ReadAll(response.Body)
				if err != nil || string(body) != payload {
					t.Fatalf("body=%q error=%v", body, err)
				}
			} else {
				_, err := ioutil.ReadAll(response.Body)
				var timeoutErr net.Error
				if !errors.As(err, &timeoutErr) || !timeoutErr.Timeout() || !errors.Is(requestCtx.Err(), context.DeadlineExceeded) {
					t.Fatalf("read error = %v, request context = %v, want the HTTP client timeout", err, requestCtx.Err())
				}
			}
		})
	}
}

type retryCountingRoundTripper struct {
	calls int32
}

func (rt *retryCountingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	call := atomic.AddInt32(&rt.calls, 1)
	if call == 1 {
		return &http.Response{
			StatusCode: http.StatusTooManyRequests,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"errorCode":"TooManyRequests","errorMessage":"slow down"}`)),
			Request:    req,
		}, nil
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(`{}`)),
		Request:    req,
	}, nil
}
