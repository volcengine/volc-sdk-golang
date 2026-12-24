package tls

import (
	"encoding/json"
	"io/ioutil"
	"net/http"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

const historicalImportSource = `{
	"endpoint":"https://es.example.invalid","username":"test-user","password":"synthetic-test-password",
	"index":"logs-*","query_string":"level:error","import_mode":"full","max_import_time_delay_second":0,
	"log_time_config":{"query_start_time":0,"query_end_time":1700003600000,"log_time_field":"timestamp",
		"log_time_format":"yyyy-MM-dd","log_time_zone":"UTC"}
}`

func TestHistoricalImportSourceWire(t *testing.T) {
	var source EsSourceInfo
	if err := json.Unmarshal([]byte(historicalImportSource), &source); err != nil {
		t.Fatal(err)
	}
	create := &CreateImportTaskRequest{
		TopicID: "22222222-2222-4222-8222-222222222222", TaskName: "audit-es", SourceType: "elasticsearch",
		ImportSourceInfo: &ImportSourceInfo{EsSourceInfo: &source},
		TargetInfo:       &TargetInfo{Region: "cn-beijing", LogType: "json_log"},
	}
	makeClient := func(t *testing.T, method, path, response string, inspectBody func(map[string]json.RawMessage)) *LsClient {
		t.Helper()
		return alignClient(t, func(r *http.Request) {
			if r.Method != method || r.URL.Path != path || r.Header.Get("Authorization") == "" {
				t.Fatalf("unexpected signed request: %s %s", r.Method, r.URL.Path)
			}
			if inspectBody == nil {
				return
			}
			var body map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			inspectBody(body)
		}, response)
	}
	t.Run("create-elasticsearch", func(t *testing.T) {
		client := makeClient(t, http.MethodPost, PathCreateImportTask, `{"TaskId":"created"}`, func(body map[string]json.RawMessage) {
			var sources map[string]json.RawMessage
			if err := json.Unmarshal(body["ImportSourceInfo"], &sources); err != nil {
				t.Fatal(err)
			}
			if len(sources) != 1 {
				t.Fatalf("unexpected source selection: %s", body["ImportSourceInfo"])
			}
			var want, got map[string]interface{}
			if err := json.Unmarshal([]byte(historicalImportSource), &want); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(sources["EsSourceInfo"], &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatal("ES import fields were changed when constructing the request")
			}
		})
		if response, err := client.CreateImportTask(create); err != nil || response.TaskID != "created" {
			t.Fatalf("create import: response=%v error=%v", response, err)
		}
	})
	t.Run("create-existing-tos", func(t *testing.T) {
		request := *create
		request.SourceType = "tos"
		request.ImportSourceInfo = &ImportSourceInfo{TosSourceInfo: &TosSourceInfo{Bucket: "existing", Region: "cn-beijing", CompressType: "none", Prefix: "logs/"}}
		client := makeClient(t, http.MethodPost, PathCreateImportTask, `{}`, func(body map[string]json.RawMessage) {
			var sources map[string]json.RawMessage
			if err := json.Unmarshal(body["ImportSourceInfo"], &sources); err != nil {
				t.Fatal(err)
			}
			if len(sources) != 1 || len(sources["TosSourceInfo"]) == 0 {
				t.Fatalf("unexpected source selection: %s", body["ImportSourceInfo"])
			}
		})
		if _, err := client.CreateImportTask(&request); err != nil {
			t.Fatal(err)
		}
	})
	const item = `{"TaskId":"historic","SourceType":"elasticsearch","ImportSourceInfo":{"EsSourceInfo":` + historicalImportSource + `}}`
	assertSource := func(t *testing.T, info *ImportTaskInfo) {
		t.Helper()
		if info == nil || info.ImportSourceInfo == nil || !reflect.DeepEqual(info.ImportSourceInfo.EsSourceInfo, &source) {
			t.Fatal("ES fields were not decoded from the import task response")
		}
	}
	t.Run("describe-single", func(t *testing.T) {
		client := makeClient(t, http.MethodGet, PathDescribeImportTask, `{"TaskInfo":`+item+`}`, nil)
		response, err := client.DescribeImportTask(&DescribeImportTaskRequest{TaskID: "33333333-3333-4333-8333-333333333333"})
		if err != nil {
			t.Fatal(err)
		}
		assertSource(t, response.TaskInfo)
	})
	t.Run("describe-list", func(t *testing.T) {
		client := makeClient(t, http.MethodGet, PathDescribeImportTasks, `{"Total":1,"TaskInfo":[`+item+`]}`, nil)
		response, err := client.DescribeImportTasks(&DescribeImportTasksRequest{SourceType: "elasticsearch"})
		if err != nil || response.Total != 1 || len(response.TaskInfo) != 1 {
			t.Fatalf("list import: response=%v error=%v", response, err)
		}
		assertSource(t, response.TaskInfo[0])
	})
	t.Run("modify-rejects-elasticsearch-config", func(t *testing.T) {
		client := alignClient(t, func(*http.Request) { t.Fatal("unsupported ES update reached the transport") }, `{}`)
		if _, err := client.ModifyImportTask(&ModifyImportTaskRequest{
			TaskID: "historic", SourceType: "elasticsearch", ImportSourceInfo: create.ImportSourceInfo,
		}); err == nil {
			t.Fatal("expected an error for an Elasticsearch import update")
		}
	})
}

func TestHistoricalShipperRequestWire(t *testing.T) {
	serviceTrn := "trn:iam:::role/tls-audit"
	roleTrn := "trn:iam::1000000001:role/TLSAuditAccess"
	startTime, endTime := int64(1700000000000), int64(1700003600000)
	emptyServiceTrn := ""
	want := []struct {
		name, method, path string
		fields             map[string]string
		omitted            []string
		send               func(*LsClient) error
	}{
		{"create-service-trn", http.MethodPost, PathCreateShipper, map[string]string{
			"ServiceTrn": `"trn:iam:::role/tls-audit"`, "RoleTrn": `"trn:iam::1000000001:role/TLSAuditAccess"`,
		}, nil, func(client *LsClient) error {
			_, err := client.CreateShipper(&CreateShipperRequest{
				TopicId: "22222222-2222-4222-8222-222222222222", ShipperName: "audit-shipper", ShipperType: "tos",
				RoleTrn: roleTrn, ServiceTrn: &serviceTrn,
				TosShipperInfo: &TosShipperInfo{Bucket: "audit-bucket"},
				ContentInfo:    &ContentInfo{Format: "json", JsonInfo: &JsonInfo{Enable: true}},
			})
			return err
		}},
		{"modify-service-trn-and-times", http.MethodPut, PathModifyShipper, map[string]string{
			"ServiceTrn": `"trn:iam:::role/tls-audit"`, "ShipperStartTime": "1700000000000", "ShipperEndTime": "1700003600000",
		}, nil, func(client *LsClient) error {
			_, err := client.ModifyShipper(&ModifyShipperRequest{
				ShipperId: "33333333-3333-4333-8333-333333333333", ShipperType: "tos",
				ShipperStartTime: &startTime, ShipperEndTime: &endTime, RoleTrn: roleTrn, ServiceTrn: &serviceTrn,
			})
			return err
		}},
		{"modify-clears-service-trn", http.MethodPut, PathModifyShipper, map[string]string{
			"ServiceTrn": `""`,
		}, []string{"ShipperStartTime", "ShipperEndTime"}, func(client *LsClient) error {
			_, err := client.ModifyShipper(&ModifyShipperRequest{
				ShipperId: "33333333-3333-4333-8333-333333333333", ShipperType: "tos", ServiceTrn: &emptyServiceTrn,
			})
			return err
		}},
		{"modify-omits-absent-options", http.MethodPut, PathModifyShipper, nil,
			[]string{"ServiceTrn", "ShipperStartTime", "ShipperEndTime", "KafkaShipperInfo"}, func(client *LsClient) error {
				_, err := client.ModifyShipper(&ModifyShipperRequest{ShipperId: "33333333-3333-4333-8333-333333333333"})
				return err
			}},
	}
	for _, tc := range want {
		t.Run(tc.name, func(t *testing.T) {
			client := alignClient(t, func(r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path || r.Header.Get("Authorization") == "" {
					t.Fatalf("unexpected signed request: %s %s", r.Method, r.URL.Path)
				}
				raw, err := ioutil.ReadAll(r.Body)
				if err != nil {
					t.Fatal(err)
				}
				var body map[string]json.RawMessage
				if err := json.Unmarshal(raw, &body); err != nil {
					t.Fatal(err)
				}
				for key, value := range tc.fields {
					if string(body[key]) != value {
						t.Errorf("%s = %s, want %s", key, body[key], value)
					}
				}
				for _, key := range tc.omitted {
					if _, found := body[key]; found {
						t.Errorf("unexpected %s in request body", key)
					}
				}
			}, `{}`)
			if err := tc.send(client); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestKafkaShipperHashFieldsRoundTrip(t *testing.T) {
	const detail = `{"ShipperId":"shipper","ShipperType":"kafka","KafkaShipperInfo":{"Instance":"instance","KafkaTopic":"logs","Compress":"snappy","HashFields":["tenant_id","app"]}}`
	for _, list := range []bool{false, true} {
		path, body := PathDescribeShipper, detail
		if list {
			path, body = PathDescribeShippers, `{"Total":1,"Shippers":[`+detail+`]}`
		}
		t.Run(path[1:], func(t *testing.T) {
			reader := alignClient(t, func(r *http.Request) {
				require.Equal(t, path, r.URL.Path)
			}, body)
			var info *KafkaShipperInfo
			if list {
				res, err := reader.DescribeShippers(&DescribeShippersRequest{ShipperType: "kafka"})
				require.NoError(t, err)
				require.Len(t, res.Shippers, 1)
				info = res.Shippers[0].KafkaShipperInfo
			} else {
				res, err := reader.DescribeShipper(&DescribeShipperRequest{ShipperId: "shipper"})
				require.NoError(t, err)
				info = res.KafkaShipperInfo
			}
			require.NotNil(t, info)
			info.Compress = "gzip"
			writer := alignClient(t, func(r *http.Request) {
				require.Equal(t, PathModifyShipper, r.URL.Path)
				var req struct{ KafkaShipperInfo json.RawMessage }
				require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
				require.JSONEq(t, `{"Instance":"instance","KafkaTopic":"logs","Compress":"gzip","HashFields":["tenant_id","app"]}`, string(req.KafkaShipperInfo))
			}, `{}`)
			_, err := writer.ModifyShipper(&ModifyShipperRequest{ShipperId: "shipper", KafkaShipperInfo: info})
			require.NoError(t, err)
		})
	}
}

func TestKafkaShipperHashFieldsPresence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields *[]string
		want   string
	}{
		{"absent", nil, ""},
		{"empty", &[]string{}, "[]"},
		{"ordered", &[]string{"tenant_id", "app"}, `["tenant_id","app"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := alignClient(t, func(r *http.Request) {
				require.Equal(t, PathCreateShipper, r.URL.Path)
				var body struct{ KafkaShipperInfo map[string]json.RawMessage }
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				require.Equal(t, tc.want, string(body.KafkaShipperInfo["HashFields"]))
			}, `{}`)
			_, err := client.CreateShipper(&CreateShipperRequest{
				TopicId: "22222222-2222-4222-8222-222222222222", ShipperName: "audit-shipper", ShipperType: "kafka",
				KafkaShipperInfo: &KafkaShipperInfo{Instance: "instance", KafkaTopic: "logs", Compress: "gzip", HashFields: tc.fields},
				ContentInfo:      &ContentInfo{Format: "json", JsonInfo: &JsonInfo{Enable: true, Keys: []string{"__content__"}}},
			})
			require.NoError(t, err)
		})
	}
}

func TestPublicShipperServiceTrnResponse(t *testing.T) {
	const shipper = `{"ShipperId":"shipper","ServiceTrn":"fixture-service","RoleTrn":"fixture-role"}`
	for _, tc := range []struct{ path, body string }{
		{PathDescribeShipper, shipper},
		{PathDescribeShippers, `{"Total":1,"Shippers":[` + shipper + `]}`},
	} {
		t.Run(tc.path[1:], func(t *testing.T) {
			client := alignClient(t, func(r *http.Request) {
				require.Equal(t, http.MethodGet, r.Method)
				require.Equal(t, tc.path, r.URL.Path)
			}, tc.body)
			var detail *DescribeShipperResponse
			if tc.path == PathDescribeShipper {
				response, err := client.DescribeShipper(&DescribeShipperRequest{ShipperId: "shipper"})
				require.NoError(t, err)
				detail = response
			} else {
				response, err := client.DescribeShippers(&DescribeShippersRequest{})
				require.NoError(t, err)
				require.Len(t, response.Shippers, 1)
				detail = response.Shippers[0]
			}
			require.Equal(t, "fixture-role", detail.RoleTrn)
			require.Equal(t, "fixture-service", detail.ServiceTrn)
		})
	}
}

func TestHistoricalDescribeAlarmsIAMProjectQuery(t *testing.T) {
	projectID := "22222222-2222-4222-8222-222222222222"
	iamProject := "audit-team"
	cases := []struct {
		name    string
		request *DescribeAlarmsRequest
		query   string
	}{
		{"iam-project-only", &DescribeAlarmsRequest{IamProjectName: &iamProject}, "IamProjectName=audit-team"},
		{"log-project-only", &DescribeAlarmsRequest{ProjectID: projectID}, "ProjectId=" + projectID},
		{"no-filters", &DescribeAlarmsRequest{}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.request.CheckValidation(); err != nil {
				t.Fatal(err)
			}
			client := alignClient(t, func(r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != PathDescribeAlarms || r.Header.Get("Authorization") == "" {
					t.Fatalf("unexpected signed request: %s %s", r.Method, r.URL.Path)
				}
				if r.URL.RawQuery != tc.query {
					t.Fatalf("query = %q, want %q", r.URL.RawQuery, tc.query)
				}
			}, `{"Alarms":[],"Total":0}`)
			if _, err := client.DescribeAlarms(tc.request); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestHistoricalRegionTopicsWire(t *testing.T) {
	const first = "22222222-2222-4222-8222-222222222222"
	const second = "33333333-3333-4333-8333-333333333333"
	regionTopics := []*RegionTopic{{Region: "cn-beijing", Topic: first}, {Region: "cn-shanghai", Topic: second}}
	for _, test := range []struct {
		name, path, version string
		search              func(*LsClient, *SearchLogsRequest) (*SearchLogsResponse, error)
	}{
		{"search-v02", PathSearchLogs, APIVersion2, (*LsClient).SearchLogs},
		{"search-v03", PathSearchLogs, APIVersion3, (*LsClient).SearchLogsV2},
		{"histogram-v1", PathDescribeHistogramV1, APIVersion3, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			var want []*RegionTopic
			makeQuery := func(headers CommonRequest, topics []*RegionTopic, client *LsClient) error {
				if test.search == nil {
					_, err := client.DescribeHistogramV1(&DescribeHistogramV1Request{CommonRequest: headers,
						TopicID: first, Query: "*", StartTime: 1700000000000, EndTime: 1700003600000, RegionTopics: topics})
					return err
				}
				_, err := test.search(client, &SearchLogsRequest{CommonRequest: headers, TopicID: first,
					Query: "*", StartTime: 1700000000000, EndTime: 1700003600000, RegionTopics: topics})
				return err
			}
			c := alignClient(t, func(r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != test.path || r.Header.Get("Authorization") == "" {
					t.Fatalf("unexpected signed request: %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get(HeaderAPIVersion); got != test.version {
					t.Errorf("API version = %q, want %q", got, test.version)
				}
				flags := r.Header.Values(IsMultiTopicSearch)
				if len(want) != 0 && !reflect.DeepEqual(flags, []string{"true"}) {
					t.Fatalf("expected a single explicit multi-topic flag, got %v", flags)
				}
				if len(want) == 0 && len(flags) != 0 {
					t.Fatalf("multi-topic flag leaked into the following single-topic call: %v", flags)
				}
				var body struct {
					TopicID      string         `json:"TopicId"`
					RegionTopics []*RegionTopic `json:"RegionTopics"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.TopicID != first || !reflect.DeepEqual(body.RegionTopics, want) {
					t.Fatalf("incorrect topic selection: %+v", body)
				}
			}, `{}`)
			want = regionTopics
			headers := CommonRequest{Headers: map[string]string{IsMultiTopicSearch: "true"}}
			if err := makeQuery(headers, regionTopics, c); err != nil {
				t.Fatal(err)
			}
			want = nil
			if err := makeQuery(CommonRequest{}, nil, c); err != nil {
				t.Fatal(err)
			}
		})
	}
}
