package tls

import (
	"context"
	"fmt"
	"io/ioutil"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/volcengine/volc-sdk-golang/service/tls/innerlogger"
)

type portLogRecord struct {
	level  string
	fields map[string]string
}

// portRecordingLogger captures go-kit calls without level filtering.
type portRecordingLogger struct {
	mu      sync.Mutex
	records []portLogRecord
}

func (l *portRecordingLogger) Log(kv ...interface{}) error {
	f := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		f[fmt.Sprint(kv[i])] = fmt.Sprint(kv[i+1])
	}
	l.mu.Lock()
	l.records = append(l.records, portLogRecord{f["level"], f})
	l.mu.Unlock()
	return nil
}

func (l *portRecordingLogger) snapshot() []portLogRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]portLogRecord(nil), l.records...)
}

const portBadRequestPayload = `{"ErrorCode":"InvalidArgument","ErrorMessage":"bad request"}`

func portJSONResp(req *http.Request, code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: ioutil.NopCloser(strings.NewReader(body)), Request: req}
}

// portFastRetry uses the smallest bounded policy so the retry path is fast.
func portFastRetry(c *LsClient) {
	c.SetRetryPolicy(RetryPolicy{TotalTimeout: RetryPolicyTotalTimeoutMin, InitialInterval: RetryPolicyInitialIntervalMin,
		MaxInterval: RetryPolicyInitialIntervalMin, Multiplier: 1, RandomizationFactor: 0.1, MaxAttempts: 2})
}

func TestPortAccessMutexAndTimeoutIsolation(t *testing.T) {
	orig := defaultHttpClient.Timeout
	a := NewClient("https://port-isolation.invalid", "ak", "sk", "", "cn-test").(*LsClient)
	b := NewClient("https://port-isolation.invalid", "ak", "sk", "", "cn-test").(*LsClient)
	require.NotSame(t, a.accessMutex(), b.accessMutex())
	require.Same(t, defaultHttpClient.Transport, a.GetHttpClient().Transport)
	a.SetTimeout(123 * time.Millisecond)
	require.Equal(t, 123*time.Millisecond, a.GetHttpClient().Timeout)
	require.Equal(t, orig, b.GetHttpClient().Timeout)
	require.Equal(t, orig, defaultHttpClient.Timeout)
	require.Equal(t, orig, NewClient("https://port-isolation.invalid", "ak", "sk", "", "cn-test").GetHttpClient().Timeout)
	// Explicit pointer is honored; nil falls back to the shared zero-value lock.
	explicit := &sync.RWMutex{}
	require.Same(t, explicit, (&LsClient{accessLock: explicit}).accessMutex())
	require.Same(t, zeroValueAccessLock, (&LsClient{}).accessMutex())
	// SetTimeout copy-on-write never mutates a caller-injected client.
	injected := &http.Client{Timeout: time.Second, Transport: &http.Transport{}}
	require.NoError(t, a.SetHttpClient(injected))
	a.SetTimeout(2 * time.Millisecond)
	require.Equal(t, time.Second, injected.Timeout)
	require.Error(t, a.SetHttpClient(nil))
}

func TestPortZeroValueClientConcurrentReadWrite(t *testing.T) {
	c := &LsClient{}
	c.SetTimeout(321 * time.Millisecond)
	c.SetAPIKey("api-key") // SetAPIKey returns no value.
	c.ResetAccessKeyToken("ak", "sk", "")
	hc := c.GetHttpClient()
	require.NotNil(t, hc)
	require.Equal(t, 321*time.Millisecond, hc.Timeout)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 60; j++ {
				c.SetTimeout(time.Duration(100+i*10+j) * time.Millisecond)
				c.SetAPIKey("k")
			}
		}(i)
		go func() {
			defer wg.Done()
			for j := 0; j < 60; j++ {
				_ = c.GetHttpClient().Timeout
				c.ResetAccessKeyToken("ak", "sk", "")
			}
		}()
	}
	wg.Wait()
}

func TestPortConcurrentClientAccess(t *testing.T) {
	var calls int32
	rt := rtFunc(func(req *http.Request) (*http.Response, error) {
		atomic.AddInt32(&calls, 1)
		return portJSONResp(req, http.StatusOK, `{}`), nil
	})
	c := newTestClient(rt)
	portFastRetry(c)
	// Mixed writers/readers/Do callers; snapshot under the lock, Do outside it.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 40; j++ {
				c.SetTimeout(time.Duration(100+i*10+j) * time.Millisecond)
				_ = c.GetHttpClient().Timeout
				_ = c.SetHttpClient(&http.Client{Transport: rt, Timeout: time.Duration(500+j) * time.Millisecond})
				resp, err := c.realRequest(context.Background(), http.MethodGet, "/port-health", map[string]string{}, nil)
				if err != nil {
					t.Errorf("concurrent realRequest: %v", err)
					return
				}
				_ = resp.Body.Close()
			}
		}(i)
	}
	wg.Wait()
	require.Greater(t, atomic.LoadInt32(&calls), int32(0))
}

func TestPortNonDebugFailureRetryLogs(t *testing.T) {
	saved := innerlogger.DefaultLogger
	t.Cleanup(func() { innerlogger.DefaultLogger = saved })
	const marker = "PortDebugPayloadMarker-7c2f"
	body := []byte(marker)
	failRT := rtFunc(func(req *http.Request) (*http.Response, error) {
		return portJSONResp(req, http.StatusInternalServerError, portBadRequestPayload), nil
	})
	// At every non-debug level the gated debug branch must not build/log the body.
	for _, level := range []string{"info", "warn", "error", ""} {
		t.Run("level="+level, func(t *testing.T) {
			rec := &portRecordingLogger{}
			lg := innerlogger.NewLogger(&innerlogger.LoggerConfig{LogLevel: level})
			lg.Logger = rec
			innerlogger.DefaultLogger = lg
			c := newTestClient(failRT)
			portFastRetry(c)
			_, err := c.Request(http.MethodPost, "/port-debug-uri", nil, map[string]string{"Content-Type": "application/json"}, body)
			require.Error(t, err)
			retryFails := 0
			for _, r := range rec.snapshot() {
				require.Equal(t, "error", r.level, "only error records at non-debug level %q", level)
				if r.fields["msg"] == "Request failed" {
					retryFails++
				}
				for _, v := range r.fields {
					require.False(t, strings.Contains(v, marker), "payload leaked at level %q", level)
				}
			}
			require.GreaterOrEqual(t, retryFails, 2, "each failed retry attempt must be logged")
		})
	}
}
