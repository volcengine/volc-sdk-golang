package tls

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

func TestAlignAddedProcessorAndBackflowRoutes(t *testing.T) {
	zero := 0
	no := false
	type item struct {
		name, method, key string
		value             interface{}
		call              func(*LsClient) error
	}
	tests := []item{
		{"CreateProcessor", "POST", "ProjectId", "project", func(c *LsClient) error {
			r, e := c.CreateProcessor(&CreateProcessorRequest{ProjectID: "project", ProcessorName: "name", DSLContent: "script", ProcessorType: ProcessorType("consumer")})
			if e == nil && r.ProcessorID != "processor" {
				t.Errorf("processor response: %#v", r)
			}
			return e
		}},
		{"DeleteProcessor", "DELETE", "ProcessorId", "processor", func(c *LsClient) error {
			r, e := c.DeleteProcessor(&DeleteProcessorRequest{ProcessorID: "processor"})
			if e == nil && r.Message != "OK" {
				t.Errorf("missing Message: %#v", r)
			}
			return e
		}},
		{"ModifyProcessor", "PUT", "TimeoutMs", float64(0), func(c *LsClient) error {
			_, e := c.ModifyProcessor(&ModifyProcessorRequest{ProcessorID: "processor", TimeoutMs: &zero})
			return e
		}},
		{"DescribeProcessor", "GET", "ProcessorId", "processor", func(c *LsClient) error {
			r, e := c.DescribeProcessor(&DescribeProcessorRequest{ProcessorID: "processor"})
			if e == nil && r.ProcessorID != "processor" {
				t.Errorf("processor response: %#v", r)
			}
			return e
		}},
		{"DescribeProcessors", "GET", "OrderByProject", "false", func(c *LsClient) error {
			_, e := c.DescribeProcessors(&DescribeProcessorsRequest{OrderByProject: &no, ProcessorName: "a+b&x=z"})
			return e
		}},
		{"ExecProcessor", "POST", "ExecAction", "debug", func(c *LsClient) error {
			_, e := c.ExecProcessor(&ExecProcessorRequest{ExecAction: "debug", ProcessorType: ProcessorType("consumer"), DSLContent: "script", LogSample: map[string]interface{}{"key": "value"}})
			return e
		}},
		{"OperateProcessor", "PUT", "OperateAction", "enable", func(c *LsClient) error {
			r, e := c.OperateProcessor(&OperateProcessorRequest{ProcessorID: "processor", OperateAction: "enable"})
			if e == nil && r.Message != "OK" {
				t.Errorf("missing Message: %#v", r)
			}
			return e
		}},
		{"DescribeTopicsByProcessor", "GET", "PageNumber", "2", func(c *LsClient) error {
			_, e := c.DescribeTopicsByProcessor(&DescribeTopicsByProcessorRequest{ProcessorID: "processor", PageNumber: 2})
			return e
		}},
		{"BindTopicProcessor", "PUT", "TopicId", "topic", func(c *LsClient) error {
			r, e := c.BindTopicProcessor(&BindTopicProcessorRequest{ProcessorID: "processor", TopicID: "topic"})
			if e == nil && r.Message != "OK" {
				t.Errorf("missing Message: %#v", r)
			}
			return e
		}},
		{"BatchBindTopics", "PUT", "TopicIds", []interface{}{"topic"}, func(c *LsClient) error {
			r, e := c.BatchBindTopics(&BatchBindTopicsRequest{ProcessorID: "processor", TopicIDs: []string{"topic"}})
			if e == nil && r.Message != "OK" {
				t.Errorf("missing Message: %#v", r)
			}
			return e
		}},
		{"UnbindTopicProcessor", "DELETE", "TopicId", "topic", func(c *LsClient) error {
			r, e := c.UnbindTopicProcessor(&UnbindTopicProcessorRequest{TopicID: "topic"})
			if e == nil && r.Message != "OK" {
				t.Errorf("missing Message: %#v", r)
			}
			return e
		}},
		{"DescribeProcessorByTopic", "GET", "TopicId", "topic", func(c *LsClient) error {
			_, e := c.DescribeProcessorByTopic(&DescribeProcessorByTopicRequest{TopicID: "topic"})
			return e
		}},
		{"DescribeProcessorBindings", "GET", "PageSize", "5", func(c *LsClient) error {
			_, e := c.DescribeProcessorBindings(&DescribeProcessorBindingsRequest{ProjectID: "project", PageSize: 5})
			return e
		}},
		{"DescribeProcessorFunctions", "GET", "ProcessorType", "consumer", func(c *LsClient) error {
			_, e := c.DescribeProcessorFunctions(&DescribeProcessorFunctionsRequest{ProcessorType: ProcessorType("consumer")})
			return e
		}},
		{"CreateLogBackFlowTask", "POST", "TaskName", "backflow", func(c *LsClient) error {
			r, e := c.CreateLogBackFlowTask(&CreateLogBackFlowTaskRequest{TaskName: "backflow", BackFlowStartTime: 1, LogBackFlowTaskSource: &LogBackFlowTaskSource{SourceType: "Topic", LogBackFlowTaskTopicSource: &LogBackFlowTaskTopicSource{ProjectID: "project", TopicID: "source"}}, ETLTaskInfo: &LogBackFlowETLTaskInfo{Script: "script", TargetResources: []TargetResource{{Alias: "dst", TopicID: "target"}}}})
			if e == nil && r.TaskID != "task" {
				t.Errorf("create response: %#v", r)
			}
			return e
		}},
		{"DeleteLogBackFlowTask", "DELETE", "TaskId", "task", func(c *LsClient) error {
			_, e := c.DeleteLogBackFlowTask(&DeleteLogBackFlowTaskRequest{TaskID: "task"})
			return e
		}},
		{"DescribeLogBackFlowTasks", "GET", "PageNumber", "1", func(c *LsClient) error {
			page := 1
			r, e := c.DescribeLogBackFlowTasks(&DescribeLogBackFlowTasksRequest{PageNumber: &page, TopicIDList: []string{"topic+1", "topic&2"}})
			if e == nil && (r.Total != 1 || len(r.LogBackFlowTasks) != 1 || r.LogBackFlowTasks[0].TaskID != "task") {
				t.Errorf("describe response: %#v", r)
			}
			return e
		}},
		{"ModifyLogBackFlowTask", "PUT", "TaskId", "task", func(c *LsClient) error {
			_, e := c.ModifyLogBackFlowTask(&ModifyLogBackFlowTaskRequest{TaskID: "task"})
			return e
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			c := alignClient(t, func(r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != "/"+tc.name {
					t.Errorf("target = %s %s", r.Method, r.URL)
				}
				var got interface{}
				if tc.method == "GET" {
					got = r.URL.Query().Get(tc.key)
					if tc.name == "DescribeProcessors" && r.URL.Query().Get("ProcessorName") != "a+b&x=z" {
						t.Errorf("query: %s", r.URL.RawQuery)
					}
					if tc.name == "DescribeLogBackFlowTasks" && !reflect.DeepEqual(r.URL.Query()["TopicIDList"], []string{"topic+1", "topic&2"}) {
						t.Errorf("query: %s", r.URL.RawQuery)
					}
				} else {
					var body map[string]interface{}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					got = body[tc.key]
					if tc.name == "CreateLogBackFlowTask" {
						source, ok := body["LogBackFlowTaskSource"].(map[string]interface{})
						if !ok {
							t.Fatalf("source: %#v", body)
						}
						topic, ok := source["LogBackFlowTaskTopicSource"].(map[string]interface{})
						if !ok || topic["TopicID"] != "source" || topic["ProjectId"] != "project" {
							t.Errorf("source: %#v", source)
						}
					}
				}
				if !reflect.DeepEqual(got, tc.value) {
					t.Errorf("%s: got %#v want %#v", tc.key, got, tc.value)
				}
			}, `{"Message":"OK","ProcessorId":"processor","TaskId":"task","Total":1,"Items":[],"LogBackFlowTasks":[{"TaskId":"task"}]}`)
			if err := tc.call(c); err != nil {
				t.Fatal(err)
			}
			if !called {
				t.Fatal("request was not sent")
			}
		})
	}
}

func TestAlignParquetContentRequestAndResponse(t *testing.T) {
	c := alignClient(t, func(r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/CreateShipper" {
			t.Errorf("target: %s %s", r.Method, r.URL)
		}
		var body map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		content := body["ContentInfo"].(map[string]interface{})
		parquet := content["ParquetInfo"].(map[string]interface{})
		fields := parquet["Fields"].([]interface{})
		field := fields[0].(map[string]interface{})
		if field["Key"] != "message" || field["TransType"] != "string" {
			t.Errorf("field: %#v", field)
		}
	}, `{"ShipperId":"shipper"}`)
	_, err := c.CreateShipper(&CreateShipperRequest{TopicId: "topic", ShipperName: "shipper", ShipperType: "tos", ContentInfo: &ContentInfo{Format: "parquet", ParquetInfo: &ParquetInfo{Fields: []ParquetField{{Key: "message", TransType: "string"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	var out DescribeShipperResponse
	if err = json.Unmarshal([]byte(`{"ContentInfo":{"Format":"parquet","ParquetInfo":{"Fields":[{"Key":"message","TransType":"string"}]}}}`), &out); err != nil {
		t.Fatal(err)
	}
	if out.ContentInfo == nil || out.ContentInfo.ParquetInfo == nil || out.ContentInfo.ParquetInfo.Fields[0].Key != "message" {
		t.Fatalf("response: %#v", out)
	}
}

func TestAlignDescribeProjectsTopicTypes(t *testing.T) {
	c := alignClient(t, func(r *http.Request) {
		if !reflect.DeepEqual(r.URL.Query()["TopicTypes"], []string{"0", "2"}) || r.URL.Query().Get("ProjectName") != "a+b&c" {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
	}, `{"Projects":[]}`)
	if _, err := c.DescribeProjects(&DescribeProjectsRequest{ProjectName: "a+b&c", TopicTypes: []int{0, 2}}); err != nil {
		t.Fatal(err)
	}
}

func TestAlignTraceBackendConfig(t *testing.T) {
	c := alignClient(t, func(r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/CreateTraceInstance" {
			t.Errorf("target: %s %s", r.Method, r.URL)
		}
		var body map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		config, ok := body["BackendConfig"].(map[string]interface{})
		if !ok || config["Ttl"] != float64(30) || config["AutoSplit"] != true {
			t.Errorf("body: %#v", body)
		}
	}, `{"TraceInstanceId":"trace"}`)
	_, err := c.CreateTraceInstance(&CreateTraceInstanceRequest{ProjectID: "project", TraceInstanceName: "trace", BackendConfig: &BackendConfig{TTL: 30, AutoSplit: true}})
	if err != nil {
		t.Fatal(err)
	}
	var out DescribeTraceInstanceResponse
	if err = json.Unmarshal([]byte(`{"BackendConfig":{"Ttl":30,"AutoSplit":true}}`), &out); err != nil {
		t.Fatal(err)
	}
	if out.BackendConfig == nil || out.BackendConfig.TTL != 30 || !out.BackendConfig.AutoSplit {
		t.Fatalf("response: %#v", out)
	}
}

func TestAlignHostGroupHiddenAndTraceList(t *testing.T) {
	no := false
	hostClient := alignClient(t, func(r *http.Request) {
		if r.URL.Query().Get("Hidden") != "false" {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
	}, `{"HostGroupHostsRulesInfos":[]}`)
	if _, err := hostClient.DescribeHostGroupsV2(&DescribeHostGroupsRequestV2{Hidden: &no}); err != nil {
		t.Fatal(err)
	}

	channel := "web+x&y"
	traceClient := alignClient(t, func(r *http.Request) {
		if r.URL.Query().Get("CsAccountChannel") != channel {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
	}, `{"Total":1,"TraceInstances":[{"CsAccountChannel":"web","BackendConfig":{"Ttl":30}}]}`)
	out, err := traceClient.DescribeTraceInstances(&DescribeTraceInstancesRequest{CsAccountChannel: &channel})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.TraceInstances) != 1 || out.TraceInstances[0].CsAccountChannel != "web" || out.TraceInstances[0].BackendConfig == nil || out.TraceInstances[0].BackendConfig.TTL != 30 {
		t.Fatalf("response: %#v", out)
	}
}

func TestAlignNestedPublicFields(t *testing.T) {
	no := false
	shipperClient := alignClient(t, func(r *http.Request) {
		var body map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		tos := body["TosShipperInfo"].(map[string]interface{})
		if v, ok := tos["EnablePartitionKV"]; !ok || v != false {
			t.Errorf("tos: %#v", tos)
		}
		partition := tos["PartitionFromValue"].(map[string]interface{})
		if partition["Key"] != "customer" || partition["Position"] != "before_time" {
			t.Errorf("partition: %#v", partition)
		}
	}, `{"ShipperId":"shipper"}`)
	if _, err := shipperClient.CreateShipper(&CreateShipperRequest{TopicId: "topic", ShipperName: "shipper", ShipperType: "tos", TosShipperInfo: &TosShipperInfo{EnablePartitionKV: &no, PartitionFromValue: &PartitionFromValue{Key: "customer", Regex: ".*", Position: "before_time"}}}); err != nil {
		t.Fatal(err)
	}

	sourceClient := alignClient(t, func(r *http.Request) {
		var body map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		source := body["ImportSourceInfo"].(map[string]interface{})["TosSourceInfo"].(map[string]interface{})
		if source["import_archived"] != true || source["incremental"] != false {
			t.Errorf("source: %#v", source)
		}
	}, `{"TaskId":"task"}`)
	yes := true
	if _, err := sourceClient.CreateImportTask(&CreateImportTaskRequest{ImportSourceInfo: &ImportSourceInfo{TosSourceInfo: &TosSourceInfo{ImportArchived: &yes, Incremental: &no}}}); err != nil {
		t.Fatal(err)
	}

	keys := []KeyValueInfo{{Key: "k", Value: Value{ValueType: "text", Description: "description"}}}
	indexClient := alignClient(t, func(r *http.Request) {
		var body map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		value := body["KeyValue"].([]interface{})[0].(map[string]interface{})["Value"].(map[string]interface{})
		if value["Description"] != "description" {
			t.Errorf("value: %#v", value)
		}
	}, `{"TopicId":"topic"}`)
	if _, err := indexClient.CreateIndex(&CreateIndexRequest{TopicID: "topic", KeyValue: &keys}); err != nil {
		t.Fatal(err)
	}

	var downloads DescribeDownloadTasksResponse
	if err := json.Unmarshal([]byte(`{"Tasks":[{"MustComplete":true}]}`), &downloads); err != nil || len(downloads.Tasks) != 1 || !downloads.Tasks[0].MustComplete {
		t.Fatalf("downloads: %#v error: %v", downloads, err)
	}
	var tasks DescribeScheduleSqlTasksResponse
	if err := json.Unmarshal([]byte(`{"Tasks":[{"DestProjectID":"project"}]}`), &tasks); err != nil || len(tasks.Tasks) != 1 || tasks.Tasks[0].DestProjectID != "project" {
		t.Fatalf("tasks: %#v error: %v", tasks, err)
	}
}
