package vms_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"github.com/volcengine/volc-sdk-golang/base"
	"github.com/volcengine/volc-sdk-golang/service/vms"
)

func TestVmsTaskDefaults(t *testing.T) {
	const defaults = `{"Name":"","PhoneList":null,"Resource":"","StartTime":null,"EndTime":null,"Concurrency":0,"Unique":false,"NumberPoolNo":"","SelectNumberType":0,"SelectNumberRule":0,"Type":0}`
	for _, enabled := range []bool{false, true} {
		expected := defaults
		if enabled {
			expected = defaults[:len(defaults)-1] + `,"Start":true,"FinishWhenListEnd":true}`
		}
		c := mockVms(t, "POST", "CreateTask", `{}`, wantJSON(t, expected))
		if _, _, err := c.CreateTask(&vms.CreateTaskRequest{Start: enabled, FinishWhenListEnd: enabled}); err != nil {
			t.Fatal(err)
		}
	}
	c := mockVms(t, "POST", "CreateTask", `{}`, wantJSON(t, defaults[:len(defaults)-1]+`,"Start":false}`))
	if _, _, err := c.CreateTask(new(vms.CreateTaskRequest).SetStart(false)); err != nil {
		t.Fatal(err)
	}
	c = mockVms(t, "POST", "CreateTask", `{}`, wantJSON(t, defaults[:len(defaults)-1]+`,"Start":true,"FinishWhenListEnd":false}`))
	if _, _, err := c.CreateTask((&vms.CreateTaskRequest{Start: true}).SetFinishWhenListEnd(false)); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{false, true} {
		check := func(r *http.Request) {
			var body map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["Start"] != enabled || body["FinishWhenListEnd"] != enabled || body["CallRecordPostUrl"] != "https://example.invalid/cdr" || body["SelectNumberRule"] != float64(2) {
				t.Fatalf("task: %v", body)
			}
		}
		c = mockVms(t, "POST", "CreateTask", `{"TaskOpenId":"task"}`, check)
		req := &vms.CreateTaskRequest{CallRecordPostUrl: "https://example.invalid/cdr", SelectNumberRule: 2}
		req.SetStart(enabled).SetFinishWhenListEnd(enabled)
		resp, _, err := c.CreateTask(req)
		if err != nil || resp.Result.TaskOpenId != "task" {
			t.Fatalf("%+v %v", resp, err)
		}
	}
}

func TestVmsSingle(t *testing.T) {
	minutes := int64(15)
	first := vms.SingleParam{MaxQueueWaitMinutes: &minutes, Phone: "A", SelectNumberRule: 3, ForbidTimeList: []*vms.ForbidTimeItem{{Times: []string{"10:00-11:00"}}}}
	next := vms.SingleParam{Phone: "B"}
	c := mockVms(t, "POST", "SingleBatchAppend", `{"SuccessList":[{"SingleOpenId":"one"}]}`, func(r *http.Request) {
		var body struct{ List []map[string]interface{} }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.List) != 2 || body.List[0]["MaxQueueWaitMinutes"] != float64(minutes) || body.List[0]["SelectNumberRule"] != float64(3) || body.List[0]["ForbidTimeList"] == nil || body.List[0]["Phone"] != "A" {
			t.Fatalf("%+v", body)
		}
		if _, ok := body.List[1]["MaxQueueWaitMinutes"]; ok {
			t.Fatal("unexpected wait time")
		}
	})
	resp, _, err := c.SingleBatchAppend(&vms.SingleAppendRequest{List: []*vms.SingleParam{&first, &next}})
	if err != nil || len(resp.Result.SuccessList) != 1 || resp.Result.SuccessList[0].SingleOpenId != "one" {
		t.Fatalf("%+v %v", resp, err)
	}
	c = mockVms(t, "GET", "SingleInfo", `{"CallUuid":"call","SingleOpenId":"one","Duration":9}`, wantParams(t, url.Values{"SingleOpenId": {"one"}}))
	record, _, err := c.SingleInfo("one")
	if err != nil || record.Result.CallUuid != "call" || record.Result.Duration != 9 {
		t.Fatalf("%+v %v", record, err)
	}
}

func TestVmsSingleInfoResource(t *testing.T) {
	for _, tc := range []struct {
		name, result, want string
	}{
		{"legacy", `{"Resource":"old"}`, "old"},
		{"current", `{"ResourceKey":"new"}`, "new"},
		{"both", `{"ResourceKey":"new","Resource":"old"}`, "old"},
		{"empty legacy", `{"Resource":"","ResourceKey":"new"}`, ""},
		{"null legacy", `{"Resource":null,"ResourceKey":"new"}`, ""},
		{"missing", `{}`, ""},
		{"empty key", `{"ResourceKey":""}`, ""},
		{"null key", `{"ResourceKey":null}`, ""},
		{"invalid key", `{"ResourceKey":42}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := mockVms(t, "GET", "SingleInfo", tc.result, wantParams(t, url.Values{"SingleOpenId": {"one"}}))
			resp, status, err := c.SingleInfo("one")
			if err != nil || status != 200 || resp == nil || resp.Result == nil || resp.Result.Resource != tc.want {
				t.Fatalf("SingleInfo: %+v, status=%d, err=%v, want Resource=%q", resp, status, err, tc.want)
			}
		})
	}

	c := mockVms(t, "GET", "SingleInfo", "null", nil)
	resp, _, err := c.SingleInfo("one")
	if err != nil || resp == nil || resp.Result != nil || resp.ResponseMetadata == nil || resp.ResponseMetadata.RequestId != "test" {
		t.Fatalf("null result: %+v, %v", resp, err)
	}
	c = mockVms(t, "GET", "SingleInfo", `{"Resource":42,"ResourceKey":"new"}`, nil)
	if _, _, err := c.SingleInfo("one"); err == nil {
		t.Fatal("invalid Resource must still return an error")
	}
}

func TestVmsResourceDefaultsAndAuditTime(t *testing.T) {
	c := mockVms(t, "POST", "QueryOpenGetResource", `{}`, wantJSON(t, `{"Type":0}`))
	if _, _, err := c.QueryOpenGetResource(&vms.QueryOpenGetResourceRequest{State: 0}); err != nil {
		t.Fatal(err)
	}
	c = mockVms(t, "POST", "QueryOpenGetResource", `{}`, wantJSON(t, `{"Type":0,"State":2}`))
	if _, _, err := c.QueryOpenGetResource(&vms.QueryOpenGetResourceRequest{State: 2}); err != nil {
		t.Fatal(err)
	}

	c = mockVms(t, "POST", "QueryOpenGetResource", `{"Total":3,"Records":[{"ID":123,"State":0,"AuditTime":0},{"ID":456,"AuditTime":null},{"ID":789}]}`, wantJSON(t, `{"Type":0,"State":0}`))
	res, _, err := c.QueryOpenGetResource(new(vms.QueryOpenGetResourceRequest).SetState(0))
	if err != nil || res.Result.Total != 3 || len(res.Result.Records) != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	list := res.Result.Records
	if list[0].ID != 123 || list[0].AuditTime == nil || *list[0].AuditTime != 0 || list[1].AuditTime != nil || list[2].AuditTime != nil {
		t.Fatal("unexpected audit data")
	}
	c = mockVms(t, "POST", "QueryUsableResource", `[{"ResourceKey":"k","AuditTime":1750000000000,"ID":999}]`, func(r *http.Request) {
		if r.URL.Query().Get("Type") != "0" {
			t.Fatal("missing Type")
		}
	})
	usable, _, err := c.QueryUsableResource("0")
	if err != nil || len(usable.Result) != 1 || usable.Result[0].ResourceKey != "k" || usable.Result[0].AuditTime == nil || *usable.Result[0].AuditTime != 1750000000000 {
		t.Fatalf("%+v %v", usable, err)
	}
	c = mockVms(t, "POST", "OpenDeleteResource", `{"ResourceKey":"k"}`, func(r *http.Request) {
		if r.URL.Query().Get("ResourceKey") != "k" {
			t.Fatal("missing ResourceKey")
		}
	})
	deleted, _, err := c.DeleteResourceByResourceKey("k")
	if err != nil || deleted.Result.ResourceKey != "k" {
		t.Fatalf("%+v %v", deleted, err)
	}
}

func TestVmsLegacyTaskResult(t *testing.T) {
	c := mockVms(t, "GET", "SingleCancel", `"cancelled"`, wantParams(t, url.Values{"SingleOpenId": {"one"}}))
	res, _, err := c.SingleCancel("one")
	if err != nil || res.ResponseMetadata.RequestId != "test" || res.Result != nil {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestVmsNumberFields(t *testing.T) {
	c := mockVms(t, "GET", "NumberList", `{"Total":5000,"Offset":3000,"Records":[{"QualificationEntity":"test"}]}`, wantParams(t, url.Values{"NumberList": {"A,B"}, "NumberPoolNo": {"pool"}}))
	page, _, err := c.NumberList(&vms.NumberListRequest{NumberPoolNo: "pool", NumberList: "A,B"})
	if err != nil || page.Result.Total != 5000 || page.Result.Offset != 3000 || len(page.Result.Records) != 1 || page.Result.Records[0].QualificationEntity != "test" {
		t.Fatalf("%+v %v", page, err)
	}
	old := vms.EnableOrDisableNumberRequest{NumberList: "A,B", EnableCode: "1"}
	c = mockVms(t, "POST", "EnableOrDisableNumber", "null", wantParams(t, url.Values{"EnableCode": {"1"}, "NumberList": {"A,B"}}))
	if _, _, err := c.EnableOrDisableNumber(&old); err != nil {
		t.Fatal(err)
	}

	c = mockVms(t, "POST", "EnableOrDisableNumber", "null", wantParams(t, url.Values{"EnableCode": {"1"}, "IdList": {"2,3"}, "Remark": {"测试 & 确认"}}))
	if _, _, err := c.EnableOrDisableNumber(&vms.EnableOrDisableNumberRequest{EnableCode: "1", IdList: "2,3", Remark: "测试 & 确认"}); err != nil {
		t.Fatal(err)
	}
}

func TestVmsNumberById(t *testing.T) {
	id := int32(123)
	c := mockVms(t, "POST", "EnableOrDisableNumber", "null", wantParams(t, url.Values{"EnableCode": {"1"}, "Id": {"123"}, "Number": {"A"}, "NumberList": {"A,B"}}))
	if _, _, err := c.EnableOrDisableNumber(&vms.EnableOrDisableNumberRequest{Id: &id, Number: "A", NumberList: "A,B", EnableCode: "1"}); err != nil {
		t.Fatal(err)
	}
}

func TestVmsQualificationFields(t *testing.T) {
	c := mockVms(t, "POST", "QueryQualification", `{"Records":[{"QualificationMainInfoVO":{"ApprovalDoneReason":"ok","QualificationRelatedToThirdParty":1,"CreateApprovalStatus":-1,"CertificateThreeInOneStr":"yes","CodeOfOrganizationCertificate":"code","CodeOfOrganizationCertificateURL":"file","LegalRepresentativeBackIdPhotoURL":"back"}}]}`, wantJSON(t, `{"AccountId":"","QualificationNoList":null,"ApprovalStatus":"2","Limit":0,"Offset":0,"QualificationEntityQueryPattern":""}`))
	resp, _, err := c.QueryQualification(&vms.QueryQualificationRequest{ApprovalStatus: "2"})
	if err != nil || len(resp.Result.Records) != 1 {
		t.Fatalf("%+v %v", resp, err)
	}
	item := resp.Result.Records[0].QualificationMainInfoVO
	if item.ApprovalDoneReason != "ok" || item.CreateApprovalStatus != -1 || item.QualificationRelatedToThirdParty != 1 || item.CertificateThreeInOneStr != "yes" || item.CodeOfOrganizationCertificate != "code" || item.CodeOfOrganizationCertificateURL != "file" || item.LegalRepresentativeBackIdPhotoURL != "back" {
		t.Fatalf("%+v", item)
	}
}

func TestVmsLegacyForms(t *testing.T) {
	c := mockVms(t, "POST", "Click2Call", "null", wantParams(t, url.Values{"IvrId": {"0"}, "LastMinutes": {"0"}, "MaxTime": {"0"}, "PreVoicePlay": {"false"}}))
	if _, _, err := c.Click2Call(&vms.Click2CallRequest{}); err != nil {
		t.Fatal(err)
	}
	c = mockVms(t, "POST", "BindYbForAxyb", "null", wantParams(t, url.Values{"AudioRecordFlag": {"0"}, "EnableDuration": {"0"}}))
	if _, _, err := c.BindYbForAxyb(&vms.BindYbForAxybRequest{}); err != nil {
		t.Fatal(err)
	}
}

func TestVmsPrivacyFields(t *testing.T) {
	zero, one := int32(0), int32(1)
	t.Run("BindAXB", func(t *testing.T) {
		c := mockVms(t, "POST", "BindAXB", "null", wantParams(t, url.Values{"ExpireTime": {"0"}, "AudioRecordFlag": {"0"}, "CallDisplayType": {"0"}, "VerifyFlag": {"0"}, "VoiceCode": {"v"}}))
		if _, _, err := c.BindAXB(&vms.BindAXBRequest{VoiceCode: "v"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("SelectNumberAndBindAXB", func(t *testing.T) {
		c := mockVms(t, "POST", "SelectNumberAndBindAXB", "null", wantParams(t, url.Values{"ExpireTime": {"0"}, "AudioRecordFlag": {"0"}, "CallDisplayType": {"0"}, "AxConflictAxbFlag": {"0"}, "RandomFlag": {"0"}, "VerifyFlag": {"0"}, "VoiceCode": {"v"}}))
		if _, _, err := c.SelectNumberAndBindAXB(&vms.SelectNumberAndBindAXBRequest{VoiceCode: "v"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("SelectNumberAndBindAXN", func(t *testing.T) {
		c := mockVms(t, "POST", "SelectNumberAndBindAXN", "null", wantParams(t, url.Values{"ExpireTime": {"0"}, "AudioRecordFlag": {"0"}, "CallDisplayType": {"0"}, "RandomFlag": {"0"}, "IdempotentId": {"id"}}))
		if _, _, err := c.SelectNumberAndBindAXN(&vms.SelectNumberAndBindAXNRequest{IdempotentId: "id"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("UpdateAXN", func(t *testing.T) {
		c := mockVms(t, "POST", "UpdateAXN", "null", wantParams(t, url.Values{"ExpireTime": {"0"}, "AutoCreateFlag": {"0"}, "IdempotentId": {"id"}}))
		if _, _, err := c.UpdateAXN(&vms.UpdateAXNRequest{IdempotentId: "id"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("BindYbForAxyb", func(t *testing.T) {
		c := mockVms(t, "POST", "BindYbForAxyb", "null", wantParams(t, url.Values{"EnableDuration": {"0"}, "AudioRecordFlag": {"0"}, "RandomFlag": {"0"}}))
		if _, _, err := c.BindYbForAxyb(&vms.BindYbForAxybRequest{RandomFlag: &zero}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Click2CallLite", func(t *testing.T) {
		c := mockVms(t, "POST", "Click2CallLite", "null", wantParams(t, url.Values{"AudioRecordFlag": {"0"}, "IdempotentId": {"id"}}))
		if _, _, err := c.Click2CallLite(&vms.Click2CallLiteRequest{IdempotentId: "id"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Click2Call", func(t *testing.T) {
		c := mockVms(t, "POST", "Click2Call", "null", wantParams(t, url.Values{"MaxTime": {"0"}, "PreVoicePlay": {"true"}, "LastMinutes": {"0"}, "IvrId": {"0"}, "CallerDegradeToCapital": {"0"}, "CalleeDegradeToCapital": {"1"}}))
		if _, _, err := c.Click2Call(&vms.Click2CallRequest{CallerDegradeToCapital: &zero, CalleeDegradeToCapital: &one, PreVoicePlay: true}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestVmsCommonResponseCompatibility(t *testing.T) {
	for _, result := range []string{`"single-123"`, `null`, `false`, `[]`} {
		var resp vms.CommonResponse
		if err := json.Unmarshal([]byte(`{"ResponseMetadata":{"RequestId":"test"},"Result":`+result+`}`), &resp); err != nil {
			t.Fatalf("result %s: %v", result, err)
		}
		if resp.ResponseMetadata == nil || resp.ResponseMetadata.RequestId != "test" || resp.Result != nil {
			t.Fatalf("unexpected response: %+v", resp)
		}
	}

	var custom struct {
		vms.CommonResponse
		Result string
	}
	if err := json.Unmarshal([]byte(`{"ResponseMetadata":{},"Result":"single-123"}`), &custom); err != nil || custom.Result != "single-123" || custom.ResponseMetadata == nil {
		t.Fatalf("embedded response: %+v %v", custom, err)
	}
}

func TestVmsCommonResponseHandler(t *testing.T) {
	var resp vms.CommonResponse
	deleteReq := &struct{ ResourceKey string }{"k"}
	c := mockVms(t, "POST", "OpenDeleteResource", `{"ResourceKey":"k"}`, wantParams(t, url.Values{"ResourceKey": {"k"}}))
	if _, err := vms.Handler("OpenDeleteResource", deleteReq, &resp, *c.Client); err != nil || resp.Result == nil || resp.Result.ResourceKey != "k" {
		t.Fatalf("OpenDeleteResource: %+v %v", resp, err)
	}

	req := &struct{ SingleOpenId string }{"one"}
	c = mockVms(t, "GET", "SingleCancel", `"one"`, wantParams(t, url.Values{"SingleOpenId": {"one"}}))
	status, err := vms.Handler("SingleCancel", req, &resp, *c.Client)
	if err != nil || status != 200 || resp.ResponseMetadata == nil || resp.ResponseMetadata.RequestId != "test" || resp.Result != nil {
		t.Fatalf("SingleCancel: %+v %d %v", resp, status, err)
	}
}

func TestVmsCustomFormCompatibility(t *testing.T) {
	type customCall vms.Click2CallRequest
	type customBind vms.BindYbForAxybRequest
	type customNumber vms.EnableOrDisableNumberRequest
	zero, one := int32(0), int32(1)
	old := url.Values{"IvrId": {"0"}, "LastMinutes": {"0"}, "MaxTime": {"0"}, "PreVoicePlay": {"false"}}
	c := mockVms(t, "POST", "Click2Call", "null", wantParams(t, old))
	if _, err := vms.Handler("Click2Call", &customCall{}, &vms.Click2CallResponse{}, *c.Client); err != nil {
		t.Fatal(err)
	}
	c = mockVms(t, "POST", "BindYbForAxyb", "null", wantParams(t, url.Values{"AudioRecordFlag": {"0"}, "EnableDuration": {"0"}}))
	if _, err := c.Handler("BindYbForAxyb", &customBind{}, &vms.SecretBindResponse{}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		req  interface{}
		want url.Values
	}{
		{&customCall{}, old},
		{&customCall{CallerDegradeToCapital: &zero, CalleeDegradeToCapital: &one}, url.Values{
			"IvrId": {"0"}, "LastMinutes": {"0"}, "MaxTime": {"0"}, "PreVoicePlay": {"false"},
			"CallerDegradeToCapital": {"0"}, "CalleeDegradeToCapital": {"1"},
		}},
		{&customBind{RandomFlag: &zero}, url.Values{"AudioRecordFlag": {"0"}, "EnableDuration": {"0"}, "RandomFlag": {"0"}}},
		{&customNumber{NumberList: "A,B"}, url.Values{"NumberList": {"A,B"}}},
		{&customNumber{Id: &one}, url.Values{"Id": {"1"}}},
	} {
		if got := base.ToUrlValues(tc.req); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%T: got %v, want %v", tc.req, got, tc.want)
		}
	}
}

func TestVmsFormOnlySendsBusinessFields(t *testing.T) {
	for _, req := range []interface{}{new(vms.CreateTaskRequest).SetStart(false).SetFinishWhenListEnd(false), new(vms.QueryOpenGetResourceRequest).SetState(0), &vms.SingleParam{}} {
		values := base.ToUrlValues(req)
		for _, key := range []string{"startSet", "finishWhenListEndSet", "stateSet", "MaxQueueWaitMinutes"} {
			if _, ok := values[key]; ok {
				t.Errorf("%T unexpectedly sent %s", req, key)
			}
		}
	}
}

func TestVmsSetterHandlerJSON(t *testing.T) {
	task := new(vms.CreateTaskRequest)
	task.SetStart(true).SetStart(false)
	c := mockVms(t, "POST", "CreateTask", "{}", func(r *http.Request) {
		var body map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["Start"] != false || body["FinishWhenListEnd"] != nil {
			t.Fatalf("unexpected task: %v", body)
		}
	})
	if _, err := vms.HandlerJson("CreateTask", task, &vms.TaskAppendResponse{}, *c.Client); err != nil {
		t.Fatal(err)
	}

	resources := vms.QueryOpenGetResourceRequest{Type: 1, Limit: 10}
	resources.SetState(2).SetState(0)
	c = mockVms(t, "POST", "QueryOpenGetResource", "{}", wantJSON(t, `{"Type":1,"Limit":10,"State":0}`))
	if _, err := vms.HandlerJson("QueryOpenGetResource", resources, &vms.QueryOpenGetResourceResponse{}, *c.Client); err != nil {
		t.Fatal(err)
	}
}
