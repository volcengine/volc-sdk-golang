package tls

import (
	"context"
	"encoding/json"
	"io/ioutil"
	"math"
	"net/http"
	"strings"
	"testing"
)

type alignTransport func(*http.Request) (*http.Response, error)

func (f alignTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func alignClient(t *testing.T, hook func(*http.Request), body string) *LsClient {
	t.Helper()
	c := NewClient("https://example.invalid", "ak", "sk", "", "cn-test").(*LsClient)
	if err := c.SetHttpClient(&http.Client{Transport: alignTransport(func(r *http.Request) (*http.Response, error) {
		hook(r)
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"X-Tls-Requestid": []string{"test-id"}}, Body: ioutil.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}); err != nil {
		t.Fatal(err)
	}
	return c
}
func TestAlignManualMergeShard(t *testing.T) {
	c := alignClient(t, func(r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/ManualMergeShard" {
			t.Errorf("unexpected target %s %s", r.Method, r.URL.Path)
		}
		var b map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Fatal(err)
		}
		if b["TopicId"] != "topic" || b["ShardId"] != float64(0) {
			t.Errorf("unexpected body %#v", b)
		}
	}, `{"Shards":[{"ShardId":3,"TopicId":"topic","Status":"readwrite","ExclusiveEndKey":"ff"}]}`)
	out, err := c.ManualMergeShard(context.Background(), &ManualMergeShardRequest{TopicID: "topic", ShardID: 0})
	if err != nil || len(out.Shards) != 1 || out.Shards[0].ShardID != 3 || out.Shards[0].ExclusiveEndKey != "ff" {
		t.Fatalf("response=%+v error=%v", out, err)
	}
}
func TestAlignDescribeTopicsQueryEncoding(t *testing.T) {
	c := alignClient(t, func(r *http.Request) {
		if got := r.URL.Query().Get("FuzzySearchKey"); got != "a+b&extra=c" {
			t.Errorf("got %q", got)
		}
		if _, ok := r.URL.Query()["extra"]; ok {
			t.Errorf("unexpected extra param %s", r.URL.RawQuery)
		}
	}, `{"Topics":[]}`)
	if _, err := c.DescribeTopics(&DescribeTopicsRequest{FuzzySearchKey: "a+b&extra=c"}); err != nil {
		t.Fatal(err)
	}
}
func TestAlignIndexAndDownloadOptionalBooleans(t *testing.T) {
	falseValue := false
	for _, req := range []interface{}{
		&CreateIndexRequest{TopicID: "topic", EnablePhraseIndex: &falseValue},
		&ModifyIndexRequest{TopicID: "topic", EnablePhraseIndex: &falseValue},
		&CreateDownloadTaskRequest{TopicID: "topic", MustComplete: &falseValue},
	} {
		b, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]interface{}
		if err = json.Unmarshal(b, &fields); err != nil {
			t.Fatal(err)
		}
		name := "EnablePhraseIndex"
		if _, ok := req.(*CreateDownloadTaskRequest); ok {
			name = "MustComplete"
		}
		value, ok := fields[name]
		if !ok || value != false {
			t.Errorf("%T: missing explicit false: %s", req, b)
		}
	}
	var response DescribeIndexResponse
	if err := json.Unmarshal([]byte(`{"EnablePhraseIndex":true}`), &response); err != nil || !response.EnablePhraseIndex {
		t.Fatalf("response=%+v error=%v", response, err)
	}
}
func TestAlignDescribeCursorTime(t *testing.T) {
	c := alignClient(t, func(r *http.Request) {
		query := r.URL.Query()
		_, hasCursor := query["Cursor"]
		if r.Method != http.MethodPost || r.URL.Path != "/DescribeCursorTime" || query.Get("ShardId") != "0" || query.Get("TopicId") != "topic" || hasCursor {
			t.Errorf("unexpected target %s %s", r.Method, r.URL)
		}
		var b map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Fatal(err)
		}
		if b["Cursor"] != "cursor" {
			t.Errorf("body %#v", b)
		}
	}, `{"CursorTime":123}`)
	shard := 0
	out, err := c.DescribeCursorTime(&DescribeCursorTimeRequest{TopicID: "topic", ShardID: &shard, Cursor: "cursor"})
	if err != nil || out.CursorTime != 123 {
		t.Fatalf("response=%+v error=%v", out, err)
	}
}
func TestAlignDescribeCursorTimeRejectsInvalidInput(t *testing.T) {
	shard := 0
	negative := -1
	outsideInt32 := int64(math.MaxInt32) + 1
	tooLarge := int(outsideInt32)
	tests := []struct {
		name    string
		request DescribeCursorTimeRequest
	}{
		{"missing_topic", DescribeCursorTimeRequest{ShardID: &shard, Cursor: "cursor"}},
		{"missing_shard", DescribeCursorTimeRequest{TopicID: "topic", Cursor: "cursor"}},
		{"missing_cursor", DescribeCursorTimeRequest{TopicID: "topic", ShardID: &shard}},
		{"negative_shard", DescribeCursorTimeRequest{TopicID: "topic", ShardID: &negative, Cursor: "cursor"}},
		{"outside_int32", DescribeCursorTimeRequest{TopicID: "topic", ShardID: &tooLarge, Cursor: "cursor"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := alignClient(t, func(r *http.Request) {
				t.Fatalf("invalid request sent to %s", r.URL)
			}, "")
			if response, err := c.DescribeCursorTime(&tt.request); response != nil || err == nil {
				t.Fatalf("response=%+v error=%v", response, err)
			}
		})
	}
}

func TestAlignConsumeLogsLimits(t *testing.T) {
	c := alignClient(t, func(r *http.Request) {
		var b map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Fatal(err)
		}
		if b["LogCount"] != float64(0) || b["Size"] != float64(0) {
			t.Errorf("body %#v", b)
		}
	}, "")
	c.Client.Transport = alignTransport(func(r *http.Request) (*http.Response, error) {
		var b map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Fatal(err)
		}
		if b["LogCount"] != float64(0) || b["Size"] != float64(0) {
			t.Errorf("body %#v", b)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"X-Tls-Count": []string{"0"}}, Body: ioutil.NopCloser(strings.NewReader("")), Request: r}, nil
	})
	zero := 0
	_, err := c.ConsumeLogs(&ConsumeLogsRequest{TopicID: "topic", Cursor: "cursor", LogCount: &zero, LogSize: &zero})
	if err != nil {
		t.Fatal(err)
	}
}
func TestAlignDownloadContextDoesNotRequireSearchOnlyOptions(t *testing.T) {
	contextFlow, source := "flow", "host"
	offset := uint64(0)
	c := alignClient(t, func(r *http.Request) {
		var b map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Fatal(err)
		}
		info, ok := b["LogContextInfos"].(map[string]interface{})
		if !ok || info["PackageOffset"] != float64(0) {
			t.Errorf("body=%#v", b)
		}
	}, `{"TaskId":"task"}`)
	req := &CreateDownloadTaskRequest{TopicID: "topic", TaskName: "task", TaskType: 2, StartTime: 1, EndTime: 2, Compression: "none", DataFormat: "json", LogContextInfos: &DownloadTaskLogContextInfos{Source: &source, ContextFlow: &contextFlow, PackageOffset: &offset}}
	if _, err := c.CreateDownloadTask(req); err != nil {
		t.Fatal(err)
	}
}

func TestAlignListTagsForResourcesMaxResults(t *testing.T) {
	tests := []struct {
		name string
		max  int
		want int
	}{
		{"default", 0, 20},
		{"explicit", 37, 37},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := alignClient(t, func(r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != PathListTagsForResources {
					t.Errorf("unexpected target %s %s", r.Method, r.URL)
				}
				var body struct {
					MaxResults   int
					ResourceType string
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.MaxResults != tt.want || body.ResourceType != "project" {
					t.Fatalf("body = %+v, want MaxResults=%d, ResourceType=project", body, tt.want)
				}
			}, `{"ResourceTags":[]}`)
			request := &ListTagsForResourcesRequest{ResourceType: "project", MaxResults: tt.max}
			if _, err := c.ListTagsForResources(request); err != nil {
				t.Fatal(err)
			}
			if request.MaxResults != tt.max {
				t.Fatalf("modified caller request: MaxResults=%d, want %d", request.MaxResults, tt.max)
			}
		})
	}
}
