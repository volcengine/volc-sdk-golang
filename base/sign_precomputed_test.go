package base

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/ioutil"
	"net/http"
	"testing"
	"time"

	"github.com/volcengine/volc-sdk-golang/internal/signbody"
)

type portTrackingReadCloser struct {
	*bytes.Reader
	reads  int
	closes int
}

func (r *portTrackingReadCloser) Read(p []byte) (int, error) {
	r.reads++
	return r.Reader.Read(p)
}

func (r *portTrackingReadCloser) Close() error {
	r.closes++
	return nil
}

func TestPortSignPrecomputedMatchesOrdinaryAtFixedTime(t *testing.T) {
	fixedTime := time.Date(2024, time.January, 2, 3, 4, 5, 0, time.UTC)
	oldNow := now
	now = func() time.Time { return fixedTime }
	defer func() { now = oldNow }()

	body := []byte{0x00, 0x01, 0x02, 0x03, 'p', 'o', 'r', 't'}
	sum := sha256.Sum256(body)
	bodyHash := hex.EncodeToString(sum[:])
	credentials := Credentials{
		AccessKeyID:     "port-ak",
		SecretAccessKey: "port-sk",
		Region:          "cn-beijing",
		Service:         "TLS",
	}

	newRequest := func() *http.Request {
		req, err := http.NewRequest(http.MethodPost, "https://tls.example.com/PutLogs?TopicId=port-topic", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("NewRequest failed: %v", err)
		}
		req.Header.Set("Content-Type", "application/x-protobuf")
		return req
	}

	ordinary := newRequest()
	credentials.Sign(ordinary)

	fast := newRequest()
	fast.Body = signbody.New(fast.Body, bodyHash)
	credentials.Sign(fast)

	for _, header := range []string{"X-Date", "X-Content-Sha256", "Authorization", "Host", "Content-Type"} {
		if got, want := fast.Header.Get(header), ordinary.Header.Get(header); got != want {
			t.Fatalf("%s mismatch: fast=%q ordinary=%q", header, got, want)
		}
	}
	if got := fast.Header.Get("X-Content-Sha256"); got != bodyHash {
		t.Fatalf("X-Content-Sha256=%q, want %q", got, bodyHash)
	}

	gotBody, err := ioutil.ReadAll(fast.Body)
	if err != nil {
		t.Fatalf("read restored body failed: %v", err)
	}
	if !bytes.Equal(gotBody, body) {
		t.Fatalf("restored body mismatch: got %q want %q", gotBody, body)
	}
	if fast.GetBody == nil {
		t.Fatal("expected GetBody to remain available")
	}
	replayBody, err := fast.GetBody()
	if err != nil {
		t.Fatalf("GetBody failed: %v", err)
	}
	defer replayBody.Close()
	replayed, err := ioutil.ReadAll(replayBody)
	if err != nil {
		t.Fatalf("read GetBody failed: %v", err)
	}
	if !bytes.Equal(replayed, body) {
		t.Fatalf("GetBody replay mismatch: got %q want %q", replayed, body)
	}
}

func TestPortSignPrecomputedDoesNotReadBody(t *testing.T) {
	body := []byte("precomputed-body-must-not-be-read")
	sum := sha256.Sum256(body)
	tracker := &portTrackingReadCloser{Reader: bytes.NewReader(body)}

	req, err := http.NewRequest(http.MethodPost, "https://tls.example.com/PutLogs", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest failed: %v", err)
	}
	req.Body = signbody.New(tracker, hex.EncodeToString(sum[:]))
	credentials := Credentials{AccessKeyID: "ak", SecretAccessKey: "sk", Region: "cn-beijing", Service: "TLS"}

	credentials.Sign(req)

	if tracker.reads != 0 {
		t.Fatalf("precomputed sign read body %d times", tracker.reads)
	}
	if tracker.closes != 0 {
		t.Fatalf("precomputed sign closed body %d times", tracker.closes)
	}
	if req.Body != tracker {
		t.Fatal("Sign did not restore the original request body")
	}
	got, err := ioutil.ReadAll(req.Body)
	if err != nil {
		t.Fatalf("read restored body failed: %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("body mismatch: got %q want %q", got, body)
	}
}
