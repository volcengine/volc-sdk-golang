package tls

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

const searchFieldsTopic = "22222222-2222-4222-8222-222222222222"

func TestPublicSearchContinuationAndVersion(t *testing.T) {
	const cursor = "0,1700000000124,9007199254740993,1"
	request := &SearchLogsRequest{
		TopicID: searchFieldsTopic, Query: "error", Limit: 1,
		StartTime: 1700000000000, EndTime: 1700003600000,
	}
	page := alignClient(t, func(r *http.Request) {
		fields := requirePublicLogRequest(t, r, "/SearchLogs")
		if r.Header.Get(HeaderAPIVersion) != APIVersion2 {
			t.Fatalf("SearchLogs version: %v", r.Header.Values(HeaderAPIVersion))
		}
		if fields["Offset"] != "" || fields["MustComplete"] != "" || r.Header.Get("SourceType") != "" {
			t.Fatalf("unexpected defaults: %+v", fields)
		}
	}, `{"ResultStatus":"complete","Count":1,"Limit":1,"ListOver":false,"Context":"0,1700000000124,9007199254740993,1","Logs":[{"__time__":1700000000124,"__context_flow__":"1700000000124#load-2","__package_offset__":"9007199254740993"}],"AnalysisResult":{"Schema":[],"Type":{},"Data":[]}}`)
	first, err := page.SearchLogs(request)
	if err != nil {
		t.Fatal(err)
	}
	if first.Context != cursor || first.ListOver || first.Status != "complete" || first.Count != 1 ||
		first.Logs[0]["__package_offset__"] != "9007199254740993" ||
		first.Logs[0]["__time__"] != json.Number("1700000000124") {
		t.Fatalf("first page: %+v", first)
	}

	request.Context = first.Context
	page = alignClient(t, func(r *http.Request) {
		fields := requirePublicLogRequest(t, r, "/SearchLogs")
		if r.Header.Get(HeaderAPIVersion) != APIVersion2 || fields["Context"] != `"`+cursor+`"` {
			t.Fatalf("continuation %q, headers %v", fields["Context"], r.Header.Values(HeaderAPIVersion))
		}
	}, `{"ResultStatus":"complete","Count":0,"Limit":1,"ListOver":true,"Context":"","Logs":[],"AnalysisResult":{"Schema":[],"Type":{},"Data":[]}}`)
	second, err := page.SearchLogs(request)
	if err != nil {
		t.Fatal(err)
	}
	if !second.ListOver || second.Count != 0 || second.Logs == nil || second.AnalysisResult == nil ||
		second.AnalysisResult.Schema == nil || second.AnalysisResult.Type == nil || second.AnalysisResult.Data == nil {
		t.Fatalf("second page: %+v", second)
	}
}

func TestPublicSearchAnalysisAndExplicitFields(t *testing.T) {
	falseValue := false
	var zero int64
	client := alignClient(t, func(r *http.Request) {
		fields := requirePublicLogRequest(t, r, "/SearchLogs")
		if r.Header.Get(HeaderAPIVersion) != APIVersion3 || r.Header.Get("SourceType") != "" {
			t.Fatalf("analysis version or highlight header: %v %q", r.Header.Values(HeaderAPIVersion), r.Header.Get("SourceType"))
		}
		for key, want := range map[string]string{
			"HighLight": "false", "AccurateQuery": "false", "MustComplete": "false", "Limit": "0", "Offset": "0",
		} {
			if fields[key] != want {
				t.Errorf("%s = %q, want %s", key, fields[key], want)
			}
		}
	}, `{"ResultStatus":"complete","HitCount":1,"Count":1,"Limit":2,"Analysis":true,"ListOver":true,"Logs":[],"Context":"","ElapsedMillisecond":41,"AnalysisResult":{"Schema":["__time__","__time_ns_part__","total","note"],"Type":{"__time__":"long","__time_ns_part__":"long","total":"long","note":"text"},"Data":[{"__time__":1700000000123,"__time_ns_part__":456789,"total":"9007199254740993","note":null}]},"ProcessedRows":8589934601,"ProcessedBytes":9007199254740993}`)
	got, err := client.SearchLogsV2(&SearchLogsRequest{
		TopicID: searchFieldsTopic, Query: "* | select bytes limit 2",
		StartTime: 1700000000000, EndTime: 1700003600000,
		AccurateQuery: &falseValue, MustComplete: &falseValue, Offset: &zero,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "complete" || got.HitCount != 1 || got.Count != 1 || got.Limit != 2 ||
		!got.Analysis || !got.ListOver || got.Context != "" || got.Logs == nil || len(got.Logs) != 0 ||
		got.ElapsedMillisecond != 41 || got.AnalysisResult == nil || len(got.AnalysisResult.Data) != 1 {
		t.Fatalf("analysis response: %+v", got)
	}
	result := got.AnalysisResult
	if len(result.Schema) != 4 || result.Schema[2] != "total" || result.Type["total"] != "long" {
		t.Fatalf("analysis schema/type: %+v", result)
	}
	row := result.Data[0]
	if note, present := row["note"]; !present || note != nil || row["total"] != "9007199254740993" ||
		row["__time__"] != json.Number("1700000000123") || row["__time_ns_part__"] != json.Number("456789") {
		t.Fatalf("analysis data: %+v", row)
	}
}

func TestPublicSearchHighlightAnd64BitOffset(t *testing.T) {
	trueValue := true
	offset := int64(8589934601)
	client := alignClient(t, func(r *http.Request) {
		fields := requirePublicLogRequest(t, r, "/SearchLogs")
		if r.Header.Get(HeaderAPIVersion) != APIVersion3 || r.Header.Get("SourceType") != "front" {
			t.Fatalf("search version or highlight header: %v %q", r.Header.Values(HeaderAPIVersion), r.Header.Get("SourceType"))
		}
		for key, want := range map[string]string{
			"HighLight": "true", "AccurateQuery": "true", "MustComplete": "true", "Offset": "8589934601", "Sort": `"asc"`,
		} {
			if fields[key] != want {
				t.Errorf("%s = %q, want %s", key, fields[key], want)
			}
		}
	}, `{"ResultStatus":"incomplete","ListOver":false,"Context":"765432,1700000000126,9007199254740996,1","Logs":[{"__time__":1700000000126,"__time_ns_part__":765432,"__package_offset__":"9007199254740996"}],"HighLight":[{"message":["<em>error</em> precise"]}]}`)
	got, err := client.SearchLogsV2(&SearchLogsRequest{
		TopicID: searchFieldsTopic, Query: "error", Limit: 2, Sort: "asc", HighLight: true,
		StartTime: 1700000000000, EndTime: 1700003600000,
		AccurateQuery: &trueValue, MustComplete: &trueValue, Offset: &offset,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "incomplete" || got.ListOver || got.Context != "765432,1700000000126,9007199254740996,1" ||
		len(got.Logs) != 1 || got.Logs[0]["__time_ns_part__"] != json.Number("765432") || len(got.HighLight) != 1 {
		t.Fatalf("search response: %+v", got)
	}
	fragments, ok := got.HighLight[0]["message"].([]interface{})
	if !ok || len(fragments) != 1 || fragments[0] != "<em>error</em> precise" {
		t.Fatalf("highlight: %+v", got.HighLight)
	}
}

func TestPublicSearchProtocolHeadersOverrideCaseInsensitively(t *testing.T) {
	request := &SearchLogsRequest{
		CommonRequest: CommonRequest{Headers: map[string]string{
			"X-Tls-Apiversion": "0.2.0",
			"sourcetype":       "custom",
			"X-Tenant-Tag":     "customer",
		}},
		TopicID: searchFieldsTopic, Query: "error", Limit: 1, HighLight: true,
		StartTime: 1700000000000, EndTime: 1700003600000,
	}
	client := alignClient(t, func(r *http.Request) {
		if got := r.Header.Values(HeaderAPIVersion); !reflect.DeepEqual(got, []string{APIVersion3}) {
			t.Errorf("version values %v", got)
		}
		if got := r.Header.Values("SourceType"); !reflect.DeepEqual(got, []string{"front"}) {
			t.Errorf("highlight source values %v", got)
		}
		if got := r.Header.Get("X-Tenant-Tag"); got != "customer" {
			t.Errorf("custom header %q", got)
		}
	}, "{}")
	if _, err := client.SearchLogsV2(request); err != nil {
		t.Fatal(err)
	}
	if request.Headers["X-Tls-Apiversion"] != "0.2.0" || request.Headers["sourcetype"] != "custom" {
		t.Fatalf("caller headers mutated: %v", request.Headers)
	}
}

func TestPublicDescribeLogContextFields(t *testing.T) {
	var zero, two int64 = 0, 2
	const flow = "1700000000124#load-2"
	for _, tc := range []struct {
		name, source, wireOffset string
		offset                   uint64
		prev, next               *int64
	}{
		{name: "64-bit", source: "192.0.2.30", wireOffset: "9007199254740993", offset: 9007199254740993},
		{name: "zero", source: "192.0.2.30", wireOffset: "0", prev: &zero, next: &two},
		{name: "server-default-source", source: "null", wireOffset: "0"},
		{name: "explicit-empty-source", source: "", wireOffset: "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := alignClient(t, func(r *http.Request) {
				fields := requirePublicLogRequest(t, r, "/DescribeLogContext")
				source, err := json.Marshal(tc.source)
				if err != nil {
					t.Fatal(err)
				}
				if fields["Source"] != string(source) || fields["ContextFlow"] != `"`+flow+`"` ||
					fields["PackageOffset"] != tc.wireOffset {
					t.Fatalf("context request: %+v", fields)
				}
				if tc.prev != nil {
					if fields["PrevLogs"] != "0" || fields["NextLogs"] != "2" {
						t.Fatalf("context request with explicit limits: %+v", fields)
					}
				} else if fields["PrevLogs"] != "" || fields["NextLogs"] != "" {
					t.Fatalf("context request with default limits: %+v", fields)
				}
			}, `{"LogContextInfos":[{"__time__":1700000000123,"__time_ns_part__":456789,"__package_offset__":"9007199254740993","__context_flow__":"1700000000123#load-2"}],"PrevOver":true,"NextOver":false}`)
			got, err := client.DescribeLogContext(&DescribeLogContextRequest{
				TopicId: searchFieldsTopic, ContextFlow: flow, Source: tc.source, PackageOffset: tc.offset,
				PrevLogs: tc.prev, NextLogs: tc.next,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !got.PrevOver || got.NextOver || len(got.LogContextInfos) != 1 {
				t.Fatalf("context response: %+v", got)
			}
			row := got.LogContextInfos[0]
			if row["__time__"] != float64(1700000000123) || row["__time_ns_part__"] != float64(456789) ||
				row["__package_offset__"] != "9007199254740993" || row["__context_flow__"] != "1700000000123#load-2" {
				t.Fatalf("context log: %+v", row)
			}
		})
	}
}

func TestPublicDescribeLogContextPreservesLargeJSONIntegers(t *testing.T) {
	client := alignClient(t, func(*http.Request) {}, `{"LogContextInfos":[{"normal":42,"fraction":1.25,"negative":-9007199254740993,"wide":9007199254740993,"exact":9007199254740994,"nested":[{"unsigned":18446744073709551615},0,1000]}],"PrevOver":false,"NextOver":true}`)
	got, err := client.DescribeLogContext(&DescribeLogContextRequest{TopicId: searchFieldsTopic, ContextFlow: "flow", Source: "192.0.2.30"})
	if err != nil {
		t.Fatal(err)
	}
	row := got.LogContextInfos[0]
	if row["wide"] != json.Number("9007199254740993") || row["negative"] != json.Number("-9007199254740993") {
		t.Fatalf("wide/negative: %T=%v, %T=%v", row["wide"], row["wide"], row["negative"], row["negative"])
	}
	if row["normal"] != float64(42) || row["fraction"] != float64(1.25) || row["exact"] != float64(9007199254740994) {
		t.Fatalf("legacy float64 mappings: %+v", row)
	}
	nested := row["nested"].([]interface{})
	if nested[0].(map[string]interface{})["unsigned"] != json.Number("18446744073709551615") ||
		nested[1] != float64(0) || nested[2] != float64(1000) {
		t.Fatalf("nested numbers: %+v", nested)
	}
}

func TestPublicDescribeLogContextRejectsTrailingData(t *testing.T) {
	client := alignClient(t, func(*http.Request) {}, `{"LogContextInfos":[]} {}`)
	if _, err := client.DescribeLogContext(&DescribeLogContextRequest{
		TopicId: searchFieldsTopic, ContextFlow: "flow", Source: "192.0.2.30",
	}); err == nil {
		t.Fatal("expected an error for trailing JSON")
	}
}

func requirePublicLogRequest(t *testing.T, r *http.Request, path string) map[string]string {
	t.Helper()
	if r.Method != http.MethodPost || r.URL.Path != path || r.URL.RawQuery != "" ||
		r.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("unexpected HTTP request: %s %s with content type %q", r.Method, r.URL, r.Header.Get("Content-Type"))
	}
	var body map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	fields := make(map[string]string, len(body))
	for name, raw := range body {
		fields[name] = string(raw)
	}
	if fields["TopicId"] != `"`+searchFieldsTopic+`"` {
		t.Fatalf("TopicId: %q", fields["TopicId"])
	}
	return fields
}
