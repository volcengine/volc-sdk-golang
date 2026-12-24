package tls

import (
	"bytes"
	"compress/zlib"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/pierrec/lz4"

	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

func TestPublicRuleResponseIncludesTypeAndMetricConfig(t *testing.T) {
	request := &DescribeRuleRequestV2{RuleID: searchFieldsTopic}
	client := alignClient(t, func(r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/DescribeRuleV2" || r.URL.Query().Get("RuleId") != searchFieldsTopic {
			t.Fatalf("rule request %s %s", r.Method, r.URL)
		}
	}, `{"RuleInfo":{"RuleType":2,"MetricScrapeConfig":"metrics_path: /metrics"}}`)
	result, err := client.DescribeRuleV2(request)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(result.RuleInfo)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["RuleType"]) != "2" || string(fields["MetricScrapeConfig"]) != `"metrics_path: /metrics"` {
		t.Fatalf("server rule fields lost: %s", raw)
	}
}

func TestPublicSearchTracesDefaultsLimit(t *testing.T) {
	falseValue := false
	zero := 0
	for _, tc := range []struct {
		name     string
		limit    *int
		wantWire string
	}{{"omitted", nil, "10"}, {"explicit-zero", &zero, "0"}} {
		t.Run(tc.name, func(t *testing.T) {
			request := &SearchTracesRequest{
				TraceInstanceId: searchFieldsTopic,
				Query:           TraceQueryParameters{Limit: tc.limit, Asc: &falseValue, Offset: &zero},
			}
			client := alignClient(t, func(r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/SearchTraces" || r.URL.RawQuery != "" {
					t.Fatalf("trace request %s %s", r.Method, r.URL)
				}
				var body struct {
					TraceInstanceId string
					Query           map[string]json.RawMessage
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.TraceInstanceId != searchFieldsTopic || string(body.Query["Limit"]) != tc.wantWire ||
					string(body.Query["Asc"]) != "false" || string(body.Query["Offset"]) != "0" {
					t.Fatalf("trace body: %+v", body)
				}
			}, `{"Total":0,"TraceInfos":[]}`)
			if _, err := client.SearchTraces(request); err != nil {
				t.Fatal(err)
			}
			if request.Query.Limit != tc.limit {
				t.Fatalf("caller Query.Limit mutated: %+v", request.Query)
			}
		})
	}
}

func TestPublicModifyBackFlowRejectsRetiredSQLAndRole(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		request    func(*testing.T) *ModifyLogBackFlowTaskRequest
	}{
		{"legacy-json", "ScheduleSqlTaskInfo", func(t *testing.T) *ModifyLogBackFlowTaskRequest {
			var request ModifyLogBackFlowTaskRequest
			if err := json.Unmarshal([]byte(`{"TaskId":"task","ScheduleSqlTaskInfo":{"DestTopicID":"old"}}`), &request); err != nil {
				t.Fatal(err)
			}
			return &request
		}},
		{"role", "RoleTrn", func(t *testing.T) *ModifyLogBackFlowTaskRequest {
			original := decisionBackFlowRequest()
			role := ""
			original.ETLTaskInfo.TargetResources[0].RoleTrn = &role
			return &ModifyLogBackFlowTaskRequest{TaskID: "task", ETLTaskInfo: original.ETLTaskInfo}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := alignClient(t, func(r *http.Request) {
				t.Fatalf("unexpected request %s %s", r.Method, r.URL)
			}, "{}")
			if _, err := client.ModifyLogBackFlowTask(tc.request(t)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %s error, got %v", tc.want, err)
			}
		})
	}
}

func TestPublicDescribeBackFlowRejectsRetiredFilterFromJSON(t *testing.T) {
	var request DescribeLogBackFlowTasksRequest
	if err := json.Unmarshal([]byte(`{"ETLTaskId":"etl","ScheduleSQLTaskId":"old"}`), &request); err != nil {
		t.Fatal(err)
	}
	client := alignClient(t, func(r *http.Request) {
		t.Fatalf("unexpected widened list request %s %s", r.Method, r.URL)
	}, "{}")
	if _, err := client.DescribeLogBackFlowTasks(&request); err == nil || !strings.Contains(err.Error(), "ScheduleSQLTaskID") {
		t.Fatalf("expected unsupported filter error, got %v", err)
	}
}

func TestPublicPutLogsProtobufEncoding(t *testing.T) {
	const timestamp int64 = 1700000000123
	group := &pb.LogGroupList{LogGroups: []*pb.LogGroup{{
		Source: "192.0.2.30", FileName: "sdk-contract.log",
		LogTags: []*pb.LogTag{{Key: "tag", Value: "value"}},
		Logs: []*pb.Log{{
			Time: timestamp, OptionalTimeNs: &pb.Log_TimeNs{TimeNs: 456789},
			Contents: []*pb.LogContent{{Key: "message", Value: "value\x00"}},
		}},
	}}}
	client := alignClient(t, func(r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/PutLogs" || r.URL.Query().Get("TopicId") != searchFieldsTopic ||
			r.Header.Get("Content-Type") != "application/x-protobuf" || r.Header.Get("x-tls-hashkey") != "a+b" {
			t.Fatalf("unexpected PutLogs wire target %s %s", r.Method, r.URL)
		}
		payload := readPublicZlibBody(t, r)
		var decoded pb.LogGroupList
		if err := decoded.Unmarshal(payload); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(decoded.LogGroups, group.LogGroups) {
			t.Fatalf("protobuf roundtrip: %v", &decoded)
		}
	}, "{}")
	if _, err := client.PutLogs(&PutLogsRequest{TopicID: searchFieldsTopic, HashKey: "a+b", CompressType: CompressZlib, LogBody: group}); err != nil {
		t.Fatal(err)
	}
}

func TestPublicWebTracksStringMapEncoding(t *testing.T) {
	logs := []map[string]string{{"service": "api", "message": "a+b&c=d"}}
	client := alignClient(t, func(r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/WebTracks" || r.URL.Query().Get("TopicId") != searchFieldsTopic ||
			r.URL.Query().Get("ProjectId") != decisionProjectID || r.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("unexpected WebTracks wire target %s %s", r.Method, r.URL)
		}
		if r.Header.Get("x-tls-compresstype") != CompressLz4 {
			t.Fatalf("unexpected WebTracks compression: %v", r.Header.Get("x-tls-compresstype"))
		}
		encoded, err := ioutil.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		rawSize, err := strconv.Atoi(r.Header.Get("x-tls-bodyrawsize"))
		if err != nil || rawSize <= 0 {
			t.Fatalf("invalid WebTracks raw body length: %d, %v", rawSize, err)
		}
		payload := make([]byte, rawSize)
		if n, err := lz4.UncompressBlock(encoded, payload); err != nil || n != rawSize {
			t.Fatalf("WebTracks decompression: %d/%d, %v", n, rawSize, err)
		}
		var decoded struct {
			Source string
			Logs   []map[string]string
		}
		if err := json.Unmarshal(payload, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.Source != "192.0.2.30" || !reflect.DeepEqual(logs, decoded.Logs) {
			t.Fatalf("WebTracks data %s", payload)
		}
	}, "{}")
	if _, err := client.WebTracks(&WebTracksRequest{
		TopicID: searchFieldsTopic, ProjectID: decisionProjectID, CompressType: CompressLz4,
		Source: "192.0.2.30", Logs: logs,
	}); err != nil {
		t.Fatal(err)
	}
}

func readPublicZlibBody(t *testing.T, request *http.Request) []byte {
	t.Helper()
	encoded, err := ioutil.ReadAll(request.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got := request.Header.Get("Content-MD5"); got != fmt.Sprintf("%X", md5.Sum(encoded)) ||
		request.Header.Get("x-tls-compresstype") != CompressZlib {
		t.Fatalf("body metadata: MD5=%q, compression=%q", got, request.Header.Get("x-tls-compresstype"))
	}
	reader, err := zlib.NewReader(bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	raw, err := ioutil.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if got := request.Header.Get("x-tls-bodyrawsize"); got != strconv.Itoa(len(raw)) {
		t.Fatalf("raw body size %q, want %d", got, len(raw))
	}
	return raw
}
