package vms

import (
	"crypto/md5"
	"fmt"
	"io/ioutil"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	n "github.com/volcengine/volc-sdk-golang/service/vms"
)

const (
	testAk = ""
	testSk = ""
)

func TestCreateTask(t *testing.T) {
	n.DefaultInstance.Client.SetAccessKey(testAk)
	n.DefaultInstance.Client.SetSecretKey(testSk)

	phoneParam := &n.PhoneParam{Phone: "1990000000"}
	request := &n.CreateTaskRequest{Name: "kaede1", PhoneList: []*n.PhoneParam{phoneParam}, Resource: "1c9c65e4ea50417b8dfe234963350218",
		StartTime: &n.JsonTime{Time: time.Now()}, EndTime: &n.JsonTime{Time: time.Now().Add(time.Duration(1) * time.Hour)}, Start: true, MaxRingDuration: 20, RingAgainInterval: 5,
		RingAgainTimes: 0, Unique: false, NumberPoolNo: "NP162160143010909069", SelectNumberType: 0, Type: 0}

	response, statusCode, err := n.DefaultInstance.CreateTask(request)
	t.Logf("response = %+v\n", response)
	t.Logf("statusCode = %+v\n", statusCode)
	t.Logf("err = %+v\n", err)
}

func TestQuerySingleInfo(t *testing.T) {
	n.DefaultInstance.Client.SetAccessKey(testAk)
	n.DefaultInstance.Client.SetSecretKey(testSk)

	response, statusCode, err := n.DefaultInstance.SingleInfo("832a5c905c98480ba764928f3cd98c28")
	t.Logf("response = %+v\n", response)
	t.Logf("statusCode = %+v\n", statusCode)
	t.Logf("err = %+v\n", err)
}

func TestOpenUpdateResource(t *testing.T) {
	n.DefaultInstance.Client.SetAccessKey(testAk)
	n.DefaultInstance.Client.SetSecretKey(testSk)

	response, statusCode, err := n.DefaultInstance.OpenUpdateResource("1ca08a45a937411ebd78e572cef87086", "12345.mp3")
	t.Logf("response = %+v\n", response)
	t.Logf("statusCode = %+v\n", statusCode)
	t.Logf("err = %+v\n", err)
}

func TestQueryUsableResource(t *testing.T) {
	n.DefaultInstance.Client.SetAccessKey(testAk)
	n.DefaultInstance.Client.SetSecretKey(testSk)

	response, statusCode, err := n.DefaultInstance.QueryUsableResource("0")
	t.Logf("response = %+v\n", response)
	t.Logf("statusCode = %+v\n", statusCode)
	t.Logf("err = %+v\n", err)
}

func TestQueryOpenGetResource(t *testing.T) {
	n.DefaultInstance.Client.SetAccessKey(testAk)
	n.DefaultInstance.Client.SetSecretKey(testSk)

	req := &n.QueryOpenGetResourceRequest{
		Type:   0,
		Limit:  1,
		Offset: 2,
	}
	response, statusCode, err := n.DefaultInstance.QueryOpenGetResource(req)
	t.Logf("response = %+v\n", response)
	t.Logf("statusCode = %+v\n", statusCode)
	t.Logf("err = %+v\n", err)
}

func demoClient(t *testing.T) *n.Vms {
	t.Helper()
	if testAk == "" || testSk == "" {
		t.Skip("请先配置 AK、SK 并替换示例参数，再单独运行对应接口")
	}
	client := n.NewInstance()
	client.SetAccessKey(testAk)
	client.SetSecretKey(testSk)
	return client
}

func TestCreatePausedTask(t *testing.T) {
	client := demoClient(t)
	now := time.Now()
	req := &n.CreateTaskRequest{
		Name: "配送通知", Resource: "<resource-key>", NumberPoolNo: "<number-pool-no>",
		PhoneList: []*n.PhoneParam{{Phone: "<phone>"}},
		StartTime: &n.JsonTime{Time: now}, EndTime: &n.JsonTime{Time: now.Add(time.Hour)},
		Concurrency:       1,
		CallRecordPostUrl: "https://example.invalid/cdr",
	}
	// 直接给字段赋 false 会被省略，使用 Setter 明确创建暂停任务。
	req.SetStart(false).SetFinishWhenListEnd(false)
	response, statusCode, err := client.CreateTask(req)
	if err != nil || statusCode != 200 || response.ResponseMetadata == nil || response.ResponseMetadata.Error != nil || response.Result == nil {
		t.Fatalf("statusCode = %d, response = %+v, err = %v", statusCode, response, err)
	}
	t.Logf("TaskOpenId = %s", response.Result.TaskOpenId)
}

func TestQueryTaskList(t *testing.T) {
	client := demoClient(t)
	resourceType := int32(0)
	req := &n.QueryTaskListRequest{
		Keyword: "配送通知", State: []int32{0, 2}, ResourceType: &resourceType,
		Limit: 10, Offset: 0,
	}
	response, statusCode, err := client.QueryTaskList(req)
	if err != nil || statusCode != 200 || response.ResponseMetadata.Error != nil {
		t.Fatalf("statusCode = %d, response = %+v, err = %v", statusCode, response, err)
	}
	t.Logf("Total = %d, Records = %+v", response.Result.Total, response.Result.Records)
}

func TestSingleBatchAppend(t *testing.T) {
	client := demoClient(t)
	item := &n.SingleParam{
		Phone:        "<phone>",
		NumberPoolNo: "<number-pool-no>", Resource: "<resource-key>",
	}
	// 账号支持排队时，可为每条通知设置最长等待时间（分钟）。无需排队时省略，不能填 0。
	// minutes := int64(15)
	// item.MaxQueueWaitMinutes = &minutes
	req := &n.SingleAppendRequest{List: []*n.SingleParam{item}}
	response, statusCode, err := client.SingleBatchAppend(req)
	if err != nil || statusCode != 200 || response.ResponseMetadata == nil || response.ResponseMetadata.Error != nil || response.Result == nil {
		t.Fatalf("statusCode = %d, response = %+v, err = %v", statusCode, response, err)
	}
	t.Logf("成功 %d 条，失败 %d 条", len(response.Result.SuccessList), len(response.Result.FailList))
}

func TestUploadVoiceFile(t *testing.T) {
	client := demoClient(t)
	const filename = "notify.wav"
	data, err := ioutil.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	response, statusCode, err := client.UploadVoiceFile(&n.UploadVoiceFileRequest{FileName: filename, File: data})
	if err != nil || statusCode != 200 || response.ResponseMetadata == nil || response.ResponseMetadata.Error != nil || response.Result == nil {
		t.Fatalf("statusCode = %d, response = %+v, err = %v", statusCode, response, err)
	}
	t.Logf("ResourceKey = %s", response.Result.ResourceKey)
}

func TestQueryPendingResources(t *testing.T) {
	client := demoClient(t)
	req := &n.QueryOpenGetResourceRequest{Type: 0, Limit: 10}
	// 直接给 State 赋 0 不会按状态筛选。
	req.SetState(0)
	response, statusCode, err := client.QueryOpenGetResource(req)
	if err != nil || statusCode != 200 || response.ResponseMetadata == nil || response.ResponseMetadata.Error != nil || response.Result == nil {
		t.Fatalf("statusCode = %d, response = %+v, err = %v", statusCode, response, err)
	}
	for _, resource := range response.Result.Records {
		t.Logf("ID = %d, ResourceKey = %s", resource.ID, resource.ResourceKey)
	}
}

func TestUploadQualificationFile(t *testing.T) {
	client := demoClient(t)
	const filename = "license.jpg"
	data, err := ioutil.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	req := &n.UploadQualificationFileRequest{
		FileName: filename, File: data, FileType: "BusinessLicensePhoto",
	}
	response, statusCode, err := client.UploadQualificationFile(req)
	if err != nil || statusCode != 200 || response.ResponseMetadata.Error != nil {
		t.Fatalf("statusCode = %d, response = %+v, err = %v", statusCode, response, err)
	}
	t.Logf("文件标识 = %s", response.Result)
}

func TestNumberListScroll(t *testing.T) {
	client := demoClient(t)
	req := &n.NumberListScrollRequest{NumberPoolNo: "<number-pool-no>", Limit: "10"}
	for {
		response, statusCode, err := client.NumberListScroll(req)
		if err != nil || statusCode != 200 || response.ResponseMetadata.Error != nil {
			t.Fatalf("statusCode = %d, response = %+v, err = %v", statusCode, response, err)
		}
		page := response.Result
		t.Logf("本页 %d 条，共 %d 条", len(page.Records), page.Total)
		if !page.HasMore {
			break
		}
		if page.NextToken == "" || page.NextToken == req.NextToken {
			t.Fatal("下一页的 NextToken 为空或未更新")
		}
		req.NextToken = page.NextToken
	}
}

func TestSelectNumber(t *testing.T) {
	client := demoClient(t)
	req := &n.SelectNumberRequest{
		NumberPoolNo: "<number-pool-no>", NumberCount: "1",
		CityCode: "010", DegradeCityList: []string{"021", "020"},
		CandidateNumberList: []string{"<number-1>", "<number-2>"},
	}
	response, statusCode, err := client.SelectNumber(req)
	if err != nil || statusCode != 200 || response.ResponseMetadata.Error != nil {
		t.Fatalf("statusCode = %d, response = %+v, err = %v", statusCode, response, err)
	}
	t.Logf("选中 %d 个号码", len(response.Result))
}

func TestClick2CallCompanyAuth(t *testing.T) {
	client := demoClient(t)
	client.SetScheme("https")
	// 服务端需要下载多份认证材料，超时后请先核实受理状态，避免重复提交。
	client.SetCustomTimeout(25 * time.Second)
	req := &n.Click2CallCompanyAuthRequest{
		CompanyName: "<company-name>", CompanyCreditCode: "<credit-code>",
		BusinessLicensePicUrl: "<license-url>", BusinessLicensePicFilename: "license.jpg",
		ProprietorIdcardPicUrl: "<proprietor-id-url>", ProprietorIdcardPicFilename: "proprietor.jpg",
		OperatorIdcardPicUrl: "<operator-id-url>", OperatorIdcardPicFilename: "operator.jpg",
		OperatorIdcardInhandPicUrl: "<operator-inhand-url>", OperatorIdcardInhandPicFilename: "inhand.jpg",
		NetworkaccessCommitmentletterPicUrl: "<commitment-url>", NetworkaccessCommitmentletterPicFilename: "commitment.jpg",
		NumberapplicationOfficialletterPicUrl: "<application-url>", NumberapplicationOfficialletterPicFilename: "application.jpg",
		CalleeSource: "<callee-source>", BusinessCarrier: "<business-carrier>",
		ScriptList: []n.Click2CallScript{{ScriptScene: "快递", ScriptContent: "您好，您的快递已送达。"}},
	}
	response, statusCode, err := client.Click2CallCompanyAuth(req)
	if err != nil || statusCode != 200 || response.ResponseMetadata.Error != nil {
		t.Fatalf("statusCode = %d, response = %+v, err = %v", statusCode, response, err)
	}
	if response.Result.Code != "0" {
		t.Fatalf("企业认证未受理，Code = %s，Message = %s", response.Result.Code, response.Result.Message)
	}
	t.Logf("企业认证已受理，审核结果以回调为准，RequestId = %s", response.Result.RequestId)
}

func TestClick2CallNumberAuth(t *testing.T) {
	client := demoClient(t)
	client.SetScheme("https")
	client.SetCustomTimeout(25 * time.Second)
	req := &n.Click2CallNumberAuthRequest{
		CompanyName: "<company-name>", CompanyCreditCode: "<credit-code>",
		Action: "add", ANumbers: "<number-1>,<number-2>",
		BusinessUsageCommitmentletterPicUrl: "<commitment-url>", BusinessUsageCommitmentletterPicFilename: "commitment.jpg",
		ScriptScene: "快递", Script: "您好，您的快递已送达。",
	}
	response, statusCode, err := client.Click2CallNumberAuth(req)
	if err != nil || statusCode != 200 || response.ResponseMetadata.Error != nil {
		t.Fatalf("statusCode = %d, response = %+v, err = %v", statusCode, response, err)
	}
	if response.Result.Code != "0" {
		t.Fatalf("号码认证未受理，Code = %s，Message = %s", response.Result.Code, response.Result.Message)
	}
	t.Logf("号码认证已受理，审核结果以回调为准，RequestId = %s", response.Result.RequestId)
}

func TestQueryRiskDenyInfo(t *testing.T) {
	client := demoClient(t)
	client.SetScheme("https")
	mobile := "<mobile>"
	if !regexp.MustCompile(`^[0-9]{11}$`).MatchString(mobile) {
		t.Fatal("请填写 11 位手机号码")
	}
	encryptType := int32(1)
	req := &n.QueryRiskDenyInfoRequest{
		Mobile:           fmt.Sprintf("%x", md5.Sum([]byte(mobile))),
		EncryptType:      &encryptType,
		AccountRequestId: strings.ReplaceAll(uuid.NewString(), "-", ""),
	}
	response, statusCode, err := client.QueryRiskDenyInfo(req)
	if err != nil || statusCode != 200 {
		t.Fatalf("statusCode = %d, err = %v", statusCode, err)
	}
	// 该接口成功时也可能返回 Error，Code 为 "0"。
	if apiErr := response.ResponseMetadata.Error; apiErr != nil && apiErr.Code != "0" {
		t.Fatalf("风控查询失败，Code = %s，Message = %s", apiErr.Code, apiErr.Message)
	}
	t.Logf("Level = %d, Score = %d", response.Result.Level, response.Result.Score)
}

func TestRegisterIndustrialId(t *testing.T) {
	client := demoClient(t)
	req := &n.RegisterIndustrialIdRequest{NumberPoolNo: "<number-pool-no>", OrderId: "<order-id>"}
	response, statusCode, err := client.RegisterIndustrialId(req)
	if err != nil || statusCode != 200 || response.ResponseMetadata.Error != nil || !response.Result.Success {
		t.Fatalf("statusCode = %d, response = %+v, err = %v", statusCode, response, err)
	}
	t.Logf("Success = %t", response.Result.Success)
}
