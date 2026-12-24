package tls

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const (
	decisionProjectID = "c7e0e442-19bf-4fb3-b547-5992fb8b0001"
	decisionSourceID  = "c7e0e442-19bf-4fb3-b547-5992fb8b0002"
	decisionTargetID  = "c7e0e442-19bf-4fb3-b547-5992fb8b0003"
)

func decisionBackFlowRequest() *CreateLogBackFlowTaskRequest {
	return &CreateLogBackFlowTaskRequest{
		TaskName:          "sdk-contract-backflow",
		BackFlowStartTime: 1700000000,
		LogBackFlowTaskSource: &LogBackFlowTaskSource{
			SourceType: "Topic",
			LogBackFlowTaskTopicSource: &LogBackFlowTaskTopicSource{
				ProjectID: decisionProjectID,
				TopicID:   decisionSourceID,
			},
		},
		ETLTaskInfo: &LogBackFlowETLTaskInfo{
			Script: `f_set("message", "ok")`,
			TargetResources: []TargetResource{{
				Alias: "target", TopicID: decisionTargetID,
			}},
		},
	}
}

func TestFixedCreateLogBackFlowTaskRequest(t *testing.T) {
	falseValue, zero := false, 0
	trueValue := true
	query := &LogBackFlowQueryParams{
		Asc:   &falseValue,
		Limit: &zero,
		Order: "message",
		Fields: []LogBackFlowQueryField{
			{Column: "message", Alias: "content"},
		},
		Filters: []LogBackFlowQueryFilter{
			{Field: "is_error", Operator: "=", Value: false},
			{Field: "count", Operator: "=", Value: 0},
			{Field: "status", Operator: "IN", ValuesAny: []interface{}{1, "warning"}},
		},
	}
	cases := []struct {
		name        string
		query       *LogBackFlowQueryParams
		enableMedia *bool
		want        string
	}{
		{name: "query_omitted"},
		{name: "media_enabled", enableMedia: &trueValue},
		{
			name: "query_false_zero_and_array", query: query,
			want: `{"Asc":false,"Limit":0,"Order":"message","Fields":[{"Column":"message","Alias":"content"}],"Filters":[{"Field":"is_error","Operator":"=","Value":false},{"Field":"count","Operator":"=","Value":0},{"Field":"status","Operator":"IN","Values":[1,"warning"]}]}`,
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			req := decisionBackFlowRequest()
			req.QueryParams = tt.query
			req.ETLTaskInfo.TargetResources[0].EnableMedia = tt.enableMedia
			client := alignClient(t, func(r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != PathCreateLogBackFlowTask || r.URL.RawQuery != "" {
					t.Fatalf("unexpected target %s %s", r.Method, r.URL)
				}
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if _, exists := body["ScheduleSqlTaskInfo"]; exists {
					t.Fatal("unsupported ScheduleSqlTaskInfo was sent")
				}
				var source map[string]json.RawMessage
				if err := json.Unmarshal(body["LogBackFlowTaskSource"], &source); err != nil {
					t.Fatal(err)
				}
				var topic map[string]string
				if err := json.Unmarshal(source["LogBackFlowTaskTopicSource"], &topic); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(topic, map[string]string{"ProjectId": decisionProjectID, "TopicID": decisionSourceID}) {
					t.Fatalf("source topic = %+v", topic)
				}
				var etl struct {
					Script          string
					TargetResources []map[string]json.RawMessage
				}
				if err := json.Unmarshal(body["ETLTaskInfo"], &etl); err != nil {
					t.Fatal(err)
				}
				if etl.Script != req.ETLTaskInfo.Script || len(etl.TargetResources) != 1 {
					t.Fatalf("ETLTaskInfo = %s", body["ETLTaskInfo"])
				}
				target := etl.TargetResources[0]
				if string(target["TopicId"]) != `"`+decisionTargetID+`"` || string(target["Alias"]) != `"target"` {
					t.Fatalf("target = %s", body["ETLTaskInfo"])
				}
				if region := string(target["Region"]); region != "" && region != `""` {
					t.Fatalf("SDK populated default Region: %s", region)
				}
				if role := string(target["RoleTrn"]); role != "" && role != "null" {
					t.Fatalf("SDK sent a RoleTrn value: %s", role)
				}
				wantMedia := ""
				if tt.enableMedia != nil {
					wantMedia = "true"
				}
				if media := string(target["EnableMedia"]); media != wantMedia {
					t.Fatalf("target EnableMedia = %q, want %q", media, wantMedia)
				}
				got := body["QueryParams"]
				if tt.query == nil {
					if got != nil {
						t.Fatalf("unset QueryParams sent as %s", got)
					}
					return
				}
				var actual, expected map[string]interface{}
				if err := json.Unmarshal(got, &actual); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal([]byte(tt.want), &expected); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(actual, expected) {
					t.Fatalf("QueryParams = %s, want %s", got, tt.want)
				}
			}, `{"TaskId":"backflow-task"}`)
			resp, err := client.CreateLogBackFlowTask(req)
			if err != nil || resp.TaskID != "backflow-task" || resp.RequestID != "test-id" {
				t.Fatalf("response=%+v error=%v", resp, err)
			}
			if req.ETLTaskInfo.TargetResources[0].Region != "" {
				t.Fatal("SDK modified caller target Region")
			}
		})
	}
}

func TestFixedCreateLogBackFlowTaskRejectsInvalidETL(t *testing.T) {
	cases := []struct {
		name   string
		field  string
		mutate func(*CreateLogBackFlowTaskRequest)
	}{
		{"missing_etl", "ETLTaskInfo", func(r *CreateLogBackFlowTaskRequest) {
			r.ETLTaskInfo = nil
		}},
		{"empty_script", "ETLTaskInfo", func(r *CreateLogBackFlowTaskRequest) {
			r.ETLTaskInfo.Script = ""
		}},
		{"zero_targets", "ETLTaskInfo", func(r *CreateLogBackFlowTaskRequest) {
			r.ETLTaskInfo.TargetResources = nil
		}},
		{"two_targets", "ETLTaskInfo", func(r *CreateLogBackFlowTaskRequest) {
			r.ETLTaskInfo.TargetResources = append(r.ETLTaskInfo.TargetResources, TargetResource{
				Alias: "second", TopicID: "c7e0e442-19bf-4fb3-b547-5992fb8b0004",
			})
		}},
		{"role_trn", "RoleTrn", func(r *CreateLogBackFlowTaskRequest) {
			role := "test-role"
			r.ETLTaskInfo.TargetResources[0].RoleTrn = &role
		}},
		{"empty_role_trn", "RoleTrn", func(r *CreateLogBackFlowTaskRequest) {
			role := ""
			r.ETLTaskInfo.TargetResources[0].RoleTrn = &role
		}},
		{"old_sql_only", "ScheduleSqlTaskInfo", func(r *CreateLogBackFlowTaskRequest) {
			r.ETLTaskInfo = nil
			r.ScheduleSqlTaskInfo = &LogBackFlowScheduleSqlTaskInfo{DestTopicID: decisionTargetID}
		}},
		{"old_sql_with_etl", "ScheduleSqlTaskInfo", func(r *CreateLogBackFlowTaskRequest) {
			r.ScheduleSqlTaskInfo = &LogBackFlowScheduleSqlTaskInfo{DestTopicID: decisionTargetID}
		}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			req := decisionBackFlowRequest()
			tt.mutate(req)
			client := alignClient(t, func(r *http.Request) {
				t.Fatalf("invalid create request reached the transport: %s", r.URL.Path)
			}, "{}")
			resp, err := client.CreateLogBackFlowTask(req)
			if resp != nil || err == nil || !strings.Contains(err.Error(), tt.field) {
				t.Fatalf("response=%+v error=%v, want error about %s", resp, err, tt.field)
			}
		})
	}
}

func TestFixedCreateLogBackFlowTaskJSONConfig(t *testing.T) {
	cases := []struct {
		name   string
		etl    bool
		legacy json.RawMessage
		errSQL bool
	}{
		{name: "current", etl: true},
		{name: "null_legacy_value", etl: true, legacy: json.RawMessage("null")},
		{name: "legacy_with_etl", etl: true, legacy: json.RawMessage(`{"DestTopicID":"legacy"}`), errSQL: true},
		{name: "legacy_only", legacy: json.RawMessage(`{"DestTopicID":"legacy"}`), errSQL: true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := json.Marshal(decisionBackFlowRequest())
			if err != nil {
				t.Fatal(err)
			}
			var config map[string]json.RawMessage
			if err := json.Unmarshal(raw, &config); err != nil {
				t.Fatal(err)
			}
			if !tt.etl {
				delete(config, "ETLTaskInfo")
			}
			if tt.legacy != nil {
				config["ScheduleSqlTaskInfo"] = tt.legacy
			}
			raw, err = json.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			var req CreateLogBackFlowTaskRequest
			if err := json.Unmarshal(raw, &req); err != nil {
				t.Fatal(err)
			}

			encoded, err := json.Marshal(&req)
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &body); err != nil {
				t.Fatal(err)
			}
			if _, exists := body["ScheduleSqlTaskInfo"]; exists != tt.errSQL {
				t.Fatalf("config JSON changed the recorded ScheduleSqlTaskInfo: %s", encoded)
			}
			sent := false
			client := alignClient(t, func(*http.Request) { sent = true }, `{"TaskId":"backflow-task"}`)
			resp, err := client.CreateLogBackFlowTask(&req)
			if tt.errSQL {
				if sent || resp != nil || err == nil || !strings.Contains(err.Error(), "ScheduleSqlTaskInfo") {
					t.Fatalf("legacy config sent=%t response=%+v error=%v", sent, resp, err)
				}
				return
			}
			if !sent || err != nil || resp == nil || resp.TaskID != "backflow-task" {
				t.Fatalf("valid config sent=%t response=%+v error=%v", sent, resp, err)
			}
		})
	}
}

func TestFixedDescribeConsumerGroupsTopicOnly(t *testing.T) {
	client := alignClient(t, func(r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != PathDescribeConsumerGroups {
			t.Fatalf("unexpected target %s %s", r.Method, r.URL)
		}
		query := r.URL.Query()
		if len(query) != 1 || query.Get("TopicId") != decisionSourceID {
			t.Fatalf("topic-only query = %s", r.URL.RawQuery)
		}
	}, `{"Total":1,"ConsumerGroups":[{"ConsumerGroupName":"test-group","topic_id":["`+decisionSourceID+`"]}]}`)
	resp, err := client.DescribeConsumerGroups(&DescribeConsumerGroupsRequest{TopicID: decisionSourceID})
	if err != nil || resp.Total != 1 || len(resp.ConsumerGroups) != 1 ||
		!reflect.DeepEqual(resp.ConsumerGroups[0].TopicIDList, []string{decisionSourceID}) {
		t.Fatalf("response=%+v error=%v", resp, err)
	}
}

func TestBackFlowRequestsPreserveAnonymousEmbeddingJSON(t *testing.T) {
	const region = "cn-beijing"
	fixture := uuid.New().String()
	taskName := "backflow-embedding-" + fixture
	taskID := "fixture-backflow-task-" + fixture
	retiredID := "fixture-schedule-sql-task-" + fixture
	legacy := &LogBackFlowScheduleSqlTaskInfo{DestTopicID: "fixture-topic-" + fixture}
	for _, tc := range []struct {
		name, field, want, legacyField string
		legacyValue, config            interface{}
	}{
		{"create", "TaskName", taskName, "ScheduleSqlTaskInfo", legacy, struct {
			CreateLogBackFlowTaskRequest
			Region string
		}{CreateLogBackFlowTaskRequest{TaskName: taskName, ScheduleSqlTaskInfo: legacy}, region}},
		{"modify", "TaskId", taskID, "ScheduleSqlTaskInfo", legacy, &struct {
			*ModifyLogBackFlowTaskRequest
			Region string
		}{&ModifyLogBackFlowTaskRequest{TaskID: taskID, ScheduleSqlTaskInfo: legacy}, region}},
		{"describe", "TaskName", taskName, "ScheduleSQLTaskId", retiredID, struct {
			*DescribeLogBackFlowTasksRequest
			Region string
		}{&DescribeLogBackFlowTasksRequest{TaskName: &taskName, ScheduleSQLTaskID: &retiredID}, region}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := json.Marshal(tc.config)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatal(err)
			}
			for field, want := range map[string]interface{}{"Region": region, tc.field: tc.want, tc.legacyField: tc.legacyValue} {
				wantJSON, err := json.Marshal(want)
				if err != nil {
					t.Fatal(err)
				}
				if string(fields[field]) != string(wantJSON) {
					t.Errorf("config JSON field %s = %s, want %s", field, fields[field], wantJSON)
				}
			}
		})
	}
}
