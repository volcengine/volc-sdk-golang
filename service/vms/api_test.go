package vms_test

import (
	"encoding/json"
	"io/ioutil"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/volcengine/volc-sdk-golang/service/vms"
)

type transport func(*http.Request) (*http.Response, error)

func (fn transport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func mockVms(t *testing.T, method, action, result string, check func(*http.Request)) *vms.Vms {
	t.Helper()
	c := vms.NewInstance()
	c.SetAccessKey("local")
	c.SetSecretKey("local")
	c.Client.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if r.Method != method || r.URL.Path != "/" || q.Get("Action") != action || q.Get("Version") != "2022-01-01" || r.Header.Get("Authorization") == "" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
		}
		if check != nil {
			check(r)
		}
		body := `{"ResponseMetadata":{"RequestId":"test"},"Result":` + result + `}`
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: ioutil.NopCloser(strings.NewReader(body))}, nil
	})}
	return c
}

func wantJSON(t *testing.T, expected string) func(*http.Request) {
	return func(r *http.Request) {
		t.Helper()
		if r.Header.Get("Content-Type") != "application/json" {
			t.Fatal("expected JSON")
		}
		var want, got interface{}
		if err := json.Unmarshal([]byte(expected), &want); err != nil {
			t.Fatal(err)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	}
}

func wantParams(t *testing.T, want url.Values) func(*http.Request) {
	return func(r *http.Request) {
		t.Helper()
		got := r.URL.Query()
		got.Del("Action")
		got.Del("Version")
		if r.Method == "POST" {
			if len(got) > 0 || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Fatal("expected form body")
			}
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			got = r.PostForm
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestVmsAuthAndRisk(t *testing.T) {
	c := mockVms(t, "POST", "Click2CallCompanyAuth", `{"code":"ok","message":"accepted","requestId":"id"}`,
		wantJSON(t, `{"companyName":"example","companyCreditCode":"abc","scriptList":[{"scriptScene":"test","scriptContent":"hello"}]}`))
	company, status, err := c.Click2CallCompanyAuth(&vms.Click2CallCompanyAuthRequest{CompanyName: "example", CompanyCreditCode: "abc", ScriptList: []vms.Click2CallScript{{ScriptScene: "test", ScriptContent: "hello"}}})
	if err != nil || status != 200 || company.Result.RequestId != "id" || company.Result.Code != "ok" || company.ResponseMetadata.RequestId != "test" {
		t.Fatalf("%+v %d %v", company, status, err)
	}
	c = mockVms(t, "POST", "Click2CallNumberAuth", `{"Code":"ok"}`, wantJSON(t, `{"action":"add","aNumbers":"A,B","script":"test"}`))
	number, _, err := c.Click2CallNumberAuth(&vms.Click2CallNumberAuthRequest{Action: "add", ANumbers: "A,B", Script: "test"})
	if err != nil || number.Result.Code != "ok" {
		t.Fatalf("%+v %v", number, err)
	}
	zero := int32(0)
	c = mockVms(t, "POST", "QueryRiskDenyInfo", `{"AccountRequestId":"rid","Mobile":"test","Level":2,"Score":99}`, wantJSON(t, `{"AccountRequestId":"rid","Mobile":"test","EncryptType":0}`))
	risk, _, err := c.QueryRiskDenyInfo(&vms.QueryRiskDenyInfoRequest{Mobile: "test", AccountRequestId: "rid", EncryptType: &zero})
	if err != nil || risk.Result.Level != 2 || risk.Result.Score != 99 {
		t.Fatalf("%+v %v", risk, err)
	}
	c = mockVms(t, "POST", "RegisterIndustrialId", `{"Success":true}`, wantJSON(t, `{"NumberPoolNo":"NP","OrderId":"order"}`))
	reg, _, err := c.RegisterIndustrialId(&vms.RegisterIndustrialIdRequest{NumberPoolNo: "NP", OrderId: "order"})
	if err != nil || !reg.Result.Success {
		t.Fatalf("%+v %v", reg, err)
	}
}

func TestVmsQueryTaskList(t *testing.T) {
	zero := int32(0)
	req := &vms.QueryTaskListRequest{Keyword: "demo", State: []int32{0, 2}, ResourceType: &zero}
	c := mockVms(t, "POST", "QueryTaskList", `{"Records":[{"TaskOpenId":"task","StartTime":"2026-01-01 10:00:00","EndTime":null,"FinishRate":0.75,"ThroughRate":0.5}],"Total":4294967296,"Limit":10}`, wantJSON(t, `{"Keyword":"demo","State":[0,2],"ResourceType":0,"Limit":10,"Offset":0}`))
	resp, _, err := c.QueryTaskList(req)
	if err != nil || req.Limit != 0 || resp.Result.Total != 4294967296 || len(resp.Result.Records) != 1 {
		t.Fatalf("%+v %v", resp, err)
	}
	task := resp.Result.Records[0]
	if task.StartTime == nil || task.StartTime.Hour() != 10 || task.EndTime != nil || task.FinishRate != 0.75 || task.ThroughRate != 0.5 {
		t.Fatalf("%+v", task)
	}
}

func TestVmsNumberQueries(t *testing.T) {
	c := mockVms(t, "GET", "NumberListScroll", `{"Records":[{"Number":"X"}],"HasMore":true,"NextToken":"next","NextTokenExpireAt":1750000000000,"Total":5000000000}`, wantParams(t, url.Values{
		"NumberList": {"A,B"}, "Limit": {"5"}, "NumberStatusCode": {"0"}, "NextToken": {"a+b/= %"},
	}))
	page, _, err := c.NumberListScroll(&vms.NumberListScrollRequest{NumberList: []string{"A", "B"}, Limit: "5", NumberStatusCode: "0", NextToken: "a+b/= %"})
	if err != nil || !page.Result.HasMore || page.Result.NextTokenExpireAt != 1750000000000 || len(page.Result.Records) != 1 || page.Result.Records[0].Number != "X" || page.Result.NextToken != "next" {
		t.Fatalf("%+v %v", page, err)
	}
	c = mockVms(t, "GET", "SelectNumber", `["X","Y"]`, wantParams(t, url.Values{
		"NumberPoolNo": {"NP"}, "CandidateNumberList": {"X,Y"}, "DegradeCityList": {"01,02"}, "SelectType": {"0"}, "NumberCount": {"2"},
	}))
	numbers, _, err := c.SelectNumber(&vms.SelectNumberRequest{NumberPoolNo: "NP", CandidateNumberList: []string{"X", "Y"}, DegradeCityList: []string{"01", "02"}, NumberCount: "2", SelectType: "0"})
	if err != nil || !reflect.DeepEqual(numbers.Result, []string{"X", "Y"}) {
		t.Fatalf("%+v %v", numbers, err)
	}
}

func TestVmsMultipart(t *testing.T) {
	data := []byte("a\x00b\xff")
	name := "语音 1.wav"
	check := func(field, key, value string) func(*http.Request) {
		return func(r *http.Request) {
			if err := r.ParseMultipartForm(1024); err != nil {
				t.Fatal(err)
			}
			defer r.MultipartForm.RemoveAll()
			file, h, err := r.FormFile(field)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			got, err := ioutil.ReadAll(file)
			if err != nil || !reflect.DeepEqual(data, got) || h.Filename != name || r.PostForm.Get(key) != value || len(r.PostForm) != 1 || len(r.MultipartForm.File) != 1 {
				t.Fatalf("unexpected multipart: %v %v", h, r.PostForm)
			}
		}
	}
	c := mockVms(t, "POST", "UploadVoiceFile", `{"ResourceKey":"resource","Suffix":"wav"}`, check("voiceFile", "ReqSourceType", "3"))
	voice, _, err := c.UploadVoiceFile(&vms.UploadVoiceFileRequest{FileName: name, File: data})
	if err != nil || voice.Result.ResourceKey != "resource" {
		t.Fatalf("%+v %v", voice, err)
	}
	c = mockVms(t, "POST", "UploadQualificationFile", `"file-key"`, check("file", "fileType", "test"))
	q, _, err := c.UploadQualificationFile(&vms.UploadQualificationFileRequest{FileName: name, File: data, FileType: "test"})
	if err != nil || q.Result != "file-key" {
		t.Fatalf("%+v %v", q, err)
	}
	for _, req := range []*vms.UploadVoiceFileRequest{nil, {FileName: name}, {FileName: " ", File: data}, {FileName: "bad\r\nname", File: data}} {
		if _, status, err := c.UploadVoiceFile(req); err == nil || status != 0 {
			t.Fatalf("invalid file accepted: %d %v", status, err)
		}
	}
	if _, _, err := c.UploadQualificationFile(&vms.UploadQualificationFileRequest{FileName: name, File: data}); err == nil {
		t.Fatal("empty type accepted")
	}
}

func TestVmsResponseErrors(t *testing.T) {
	c := vms.NewInstance()
	c.SetAccessKey("local")
	c.SetSecretKey("local")
	for _, tc := range []struct {
		status        int
		body          string
		businessError bool
	}{
		{400, `{"message":"bad request"}`, false},
		{200, `{"Result":`, false},
		{200, `{"ResponseMetadata":{"Error":{"Code":"InvalidParameter","Message":"bad parameter"}}}`, true},
	} {
		c.Client.Client = &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Header: make(http.Header), Body: ioutil.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		res, status, err := c.UploadVoiceFile(&vms.UploadVoiceFileRequest{FileName: "sample.wav", File: []byte("test")})
		if status != tc.status {
			t.Fatalf("status %d, want %d", status, tc.status)
		}
		if tc.businessError {
			if err != nil || res == nil || res.ResponseMetadata == nil || res.ResponseMetadata.Error == nil || res.ResponseMetadata.Error.Code != "InvalidParameter" {
				t.Fatalf("metadata: %+v, %v", res, err)
			}
		} else if err == nil || res != nil {
			t.Fatalf("expected error, got %+v", res)
		}
	}
}
