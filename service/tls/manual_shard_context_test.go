package tls

import (
	"context"
	"errors"
	"io/ioutil"
	"net/http"
	"strings"
	"testing"
	"time"
)

type alignShardReadFunc func([]byte) (int, error)

func (f alignShardReadFunc) Read(p []byte) (int, error) { return f(p) }

func TestAlignManualShardContext(t *testing.T) {
	operations := []struct {
		name string
		call func(Client, context.Context) error
	}{
		{"split", func(c Client, ctx context.Context) error {
			_, err := c.ManualShardSplit(ctx, &ManualShardSplitRequest{TopicID: "topic", ShardID: 0, Number: 2})
			return err
		}},
		{"merge", func(c Client, ctx context.Context) error {
			_, err := c.ManualMergeShard(ctx, &ManualMergeShardRequest{TopicID: "topic", ShardID: 0})
			return err
		}},
	}

	for _, operation := range operations {
		for _, phase := range []string{"before_send", "awaiting_headers", "reading_body", "before_retry", "retry_succeeds"} {
			t.Run(operation.name+"/"+phase, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if phase == "before_send" {
					cancel()
				}

				attempts := 0
				c := NewClient("https://example.invalid", "ak", "sk", "", "cn-test")
				c.SetRetryPolicy(RetryPolicy{
					MaxAttempts:     2,
					InitialInterval: time.Millisecond,
					MaxInterval:     time.Millisecond,
					TotalTimeout:    time.Second,
				})
				err := c.SetHttpClient(&http.Client{Transport: alignTransport(func(r *http.Request) (*http.Response, error) {
					attempts++
					switch phase {
					case "awaiting_headers":
						cancel()
						if err := r.Context().Err(); !errors.Is(err, context.Canceled) {
							t.Errorf("transport context after cancel = %v", err)
						}
						return nil, context.Canceled
					case "reading_body":
						return &http.Response{
							StatusCode: http.StatusOK,
							Body: ioutil.NopCloser(alignShardReadFunc(func([]byte) (int, error) {
								if err := r.Context().Err(); err != nil {
									t.Errorf("request context before reading body = %v", err)
								}
								cancel()
								if err := r.Context().Err(); !errors.Is(err, context.Canceled) {
									t.Errorf("body context after cancel = %v", err)
								}
								return 0, context.Canceled
							})),
						}, nil
					case "before_retry":
						cancel()
						fallthrough
					case "retry_succeeds":
						if attempts == 1 {
							return &http.Response{
								StatusCode: http.StatusTooManyRequests,
								Body:       ioutil.NopCloser(strings.NewReader(`{"errorCode":"TooManyRequests","errorMessage":"slow down"}`)),
							}, nil
						}
					}
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       ioutil.NopCloser(strings.NewReader(`{"Shards":[]}`)),
					}, nil
				})})
				if err != nil {
					t.Fatal(err)
				}

				err = operation.call(c, ctx)
				wantAttempts := 1
				switch phase {
				case "before_send":
					wantAttempts = 0
				case "retry_succeeds":
					wantAttempts = 2
				}
				if attempts != wantAttempts {
					t.Errorf("HTTP attempts = %d, want %d", attempts, wantAttempts)
				}
				if phase == "retry_succeeds" {
					if err != nil {
						t.Errorf("retry failed: %v", err)
					}
				} else if !errors.Is(err, context.Canceled) {
					t.Errorf("call error = %v, want context.Canceled", err)
				}
			})
		}
	}
}
