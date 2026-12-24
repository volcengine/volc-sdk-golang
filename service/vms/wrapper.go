package vms

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/volcengine/volc-sdk-golang/base"
)

func (p *Vms) CreateNumberApplication(req *CreateNumberApplicationRequest) (*CreateNumberApplicationResponse, int, error) {
	resp := new(CreateNumberApplicationResponse)
	if statusCode, err := HandlerJson("CreateNumberApplication", req, resp, *p.Client); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) BindAXB(req *BindAXBRequest) (*SecretBindResponse, int, error) {
	resp := new(SecretBindResponse)
	if statusCode, err := p.Handler("BindAXB", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) SelectNumberAndBindAXB(req *SelectNumberAndBindAXBRequest) (*SecretBindResponse, int, error) {
	resp := new(SecretBindResponse)
	if statusCode, err := p.Handler("SelectNumberAndBindAXB", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UnbindAXB(req *SpecificSubIdRequest) (*OperationResponse, int, error) {
	resp := new(OperationResponse)
	if statusCode, err := p.Handler("UnbindAXB", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) QuerySubscription(req *SpecificSubIdRequest) (*QuerySubscriptionResponse, int, error) {
	resp := new(QuerySubscriptionResponse)
	if statusCode, err := p.Handler("QuerySubscription", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) QuerySubscriptionForList(req *QuerySubscriptionForListRequest) (*QuerySubscriptionForListResponse, int, error) {
	resp := new(QuerySubscriptionForListResponse)
	if statusCode, err := p.Handler("QuerySubscriptionForList", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UpgradeAXToAXB(req *UpgradeAXToAXBRequest) (*SecretBindResponse, int, error) {
	resp := new(SecretBindResponse)
	if statusCode, err := p.Handler("UpgradeAXToAXB", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UpdateAXB(req *UpdateAXBRequest) (*OperationResponse, int, error) {
	resp := new(OperationResponse)
	if statusCode, err := p.Handler("UpdateAXB", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) BindAXN(req *BindAXNRequest) (*SecretBindResponse, int, error) {
	resp := new(SecretBindResponse)
	if statusCode, err := p.Handler("BindAXN", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) SelectNumberAndBindAXN(req *SelectNumberAndBindAXNRequest) (*SecretBindResponse, int, error) {
	resp := new(SecretBindResponse)
	if statusCode, err := p.Handler("SelectNumberAndBindAXN", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UpdateAXN(req *UpdateAXNRequest) (*OperationResponse, int, error) {
	resp := new(OperationResponse)
	if statusCode, err := p.Handler("UpdateAXN", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UnbindAXN(req *SpecificSubIdRequest) (*OperationResponse, int, error) {
	resp := new(OperationResponse)
	if statusCode, err := p.Handler("UnbindAXN", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) BindAXNE(req *BindAXNERequest) (*SecretBindResponse, int, error) {
	resp := new(SecretBindResponse)
	if statusCode, err := p.Handler("BindAXNE", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) BindAXBForAXNE(req *BindAXBForAXNERequest) (*SecretBindResponse, int, error) {
	resp := new(SecretBindResponse)
	if statusCode, err := p.Handler("BindAXBForAXNE", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UnbindAXNE(req *SpecificSubIdRequest) (*OperationResponse, int, error) {
	resp := new(OperationResponse)
	if statusCode, err := p.Handler("UnbindAXNE", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UpdateAXNE(req *UpdateAXNERequest) (*OperationResponse, int, error) {
	resp := new(OperationResponse)
	if statusCode, err := p.Handler("UpdateAXNE", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) RouteAAuth(req *RouteAAuthRequest) (*RouteAAuthResponse, int, error) {
	resp := new(RouteAAuthResponse)
	if statusCode, err := p.Handler("RouteAAuth", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) QueryAuth(req *AuthQueryRequest) (*AuthQueryResponse, int, error) {
	resp := new(AuthQueryResponse)
	if statusCode, err := p.Handler("QueryAuth", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) Click2Call(req *Click2CallRequest) (*Click2CallResponse, int, error) {
	resp := new(Click2CallResponse)
	if statusCode, err := p.Handler("Click2Call", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) CancelClick2Call(req *CancelClick2CallRequest) (*CancelClick2CallResponse, int, error) {
	resp := new(CancelClick2CallResponse)
	if statusCode, err := p.Handler("CancelClick2Call", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) Click2CallLite(req *Click2CallLiteRequest) (*Click2CallLiteResponse, int, error) {
	resp := new(Click2CallLiteResponse)
	if statusCode, err := p.Handler("Click2CallLite", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) BindAxyb(req *BindAxybRequest) (*SecretBindResponse, int, error) {
	resp := new(SecretBindResponse)
	if statusCode, err := p.Handler("BindAxyb", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) BindYbForAxyb(req *BindYbForAxybRequest) (*SecretBindResponse, int, error) {
	resp := new(SecretBindResponse)
	if statusCode, err := p.Handler("BindYbForAxyb", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UnbindAxyb(req *SpecificSubIdRequest) (*OperationResponse, int, error) {
	resp := new(OperationResponse)
	if statusCode, err := p.Handler("UnbindAxyb", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UpdateAxyb(req *UpdateAxybRequest) (*OperationResponse, int, error) {
	resp := new(OperationResponse)
	if statusCode, err := p.Handler("UpdateAxyb", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) CreateNumberPool(req *CreateNumberPoolRequest) (*CreateNumberPoolResponse, int, error) {
	resp := new(CreateNumberPoolResponse)
	if statusCode, err := Handler("CreateNumberPool", req, resp, *p.Client); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UpdateNumberPool(req *UpdateNumberPoolRequest) (*UpdateNumberPoolResponse, int, error) {
	resp := new(UpdateNumberPoolResponse)
	if statusCode, err := Handler("UpdateNumberPool", req, resp, *p.Client); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) NumberPoolList(req *NumberPoolListRequest) (*NumberPoolListResponse, int, error) {
	resp := new(NumberPoolListResponse)
	if statusCode, err := Handler("NumberPoolList", req, resp, *p.Client); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) NumberList(req *NumberListRequest) (*NumberListResponse, int, error) {
	resp := new(NumberListResponse)
	if statusCode, err := Handler("NumberList", req, resp, *p.Client); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) EnableOrDisableNumber(req *EnableOrDisableNumberRequest) (*EnableOrDisableNumberResponse, int, error) {
	resp := new(EnableOrDisableNumberResponse)
	if statusCode, err := Handler("EnableOrDisableNumber", req, resp, *p.Client); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) QueryNumberApplyRecordList(req *QueryNumberApplyRecordListRequest) (*QueryNumberApplyRecordListResponse, int, error) {
	resp := new(QueryNumberApplyRecordListResponse)
	if statusCode, err := Handler("QueryNumberApplyRecordList", req, resp, *p.Client); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) QueryAudioRecordFileUrl(req *QueryAudioRecordFileUrlRequest) (*QueryAudioRecordFileUrlResponse, int, error) {
	resp := new(QueryAudioRecordFileUrlResponse)
	if statusCode, err := p.Handler("QueryAudioRecordFileUrl", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) QueryAudioRecordToTextFileUrl(req *QueryAudioRecordToTextFileRequest) (*QueryAudioRecordToTextFileResponse, int, error) {
	resp := new(QueryAudioRecordToTextFileResponse)
	if statusCode, err := p.Handler("QueryAudioRecordToTextFileUrl", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) QueryCallRecordMsg(req *QueryCallRecordMsgRequest) (*QueryCallRecordMsgResponse, int, error) {
	resp := new(QueryCallRecordMsgResponse)
	if statusCode, err := p.Handler("QueryCallRecordMsg", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) QueryCallRecordMsgNew(req *QueryCallRecordMsgRequest) (*QueryCallRecordMsgNewResponse, int, error) {
	resp := new(QueryCallRecordMsgNewResponse)
	if statusCode, err := p.Handler("QueryCallRecordMsgNew", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) CreateTask(req *CreateTaskRequest) (*TaskAppendResponse, int, error) {
	resp := new(TaskAppendResponse)
	statusCode, err := p.doJson("CreateTask", req, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) BatchAppend(req *BatchAppendRequest) (*TaskAppendResponse, int, error) {
	resp := new(TaskAppendResponse)
	statusCode, err := p.doJson("BatchAppend", req, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) UpdateTask(req *EditTaskRequest) (*TaskAppendResponse, int, error) {
	resp := new(TaskAppendResponse)
	statusCode, err := p.doJson("UpdateTask", req, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) PauseTask(taskOpenId string) (*CommonResponse, int, error) {
	resp := new(CommonResponse)
	query := url.Values{}
	query.Add("TaskOpenId", taskOpenId)

	statusCode, err := p.doQuery("PauseTask", query, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) ResumeTask(taskOpenId string) (*CommonResponse, int, error) {
	resp := new(CommonResponse)
	query := url.Values{}
	query.Add("TaskOpenId", taskOpenId)

	statusCode, err := p.doQuery("ResumeTask", query, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) StopTask(taskOpenId string) (*CommonResponse, int, error) {
	resp := new(CommonResponse)
	query := url.Values{}
	query.Add("TaskOpenId", taskOpenId)

	statusCode, err := p.doQuery("StopTask", query, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) SingleInfo(taskOpenId string) (*SingleInfoResponse, int, error) {
	resp := new(SingleInfoResponse)
	query := url.Values{}
	query.Add("SingleOpenId", taskOpenId)

	statusCode, err := p.doQuery("SingleInfo", query, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) SingleBatchAppend(req *SingleAppendRequest) (*SingleAppendResponse, int, error) {
	resp := new(SingleAppendResponse)
	statusCode, err := p.doJson("SingleBatchAppend", req, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) SingleCancel(taskOpenId string) (*CommonResponse, int, error) {
	resp := new(CommonResponse)
	query := url.Values{}
	query.Add("SingleOpenId", taskOpenId)

	statusCode, err := p.doQuery("SingleCancel", query, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) FetchVoiceResourceByUrl(req *FetchVoiceResourceRequest) (*BasicResourceResponse, int, error) {
	resp := new(BasicResourceResponse)
	req.ReqSourceType = 3
	statusCode, err := p.doJson("FetchResource", req, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) CreateTtsResource(req *CreateTtsResourceRequest) (*BasicResourceResponse, int, error) {
	resp := new(BasicResourceResponse)
	req.ReqSourceType = 3
	statusCode, err := p.doJson("OpenCreateTts", req, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) DeleteResourceByResourceKey(resourceKey string) (*CommonResponse, int, error) {
	resp := new(CommonResponse)
	query := url.Values{}
	query.Add("ResourceKey", resourceKey)

	statusCode, err := p.doQuery("OpenDeleteResource", query, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) GenerateVoiceResourceUploadUrl(req *UploadVoiceResourceRequest) (*BasicResourceResponse, int, error) {
	resp := new(BasicResourceResponse)
	req.ReqSourceType = 3
	statusCode, err := p.doJson("GetResourceUploadUrl", req, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) CommitVoiceResourceUpload(req *UploadVoiceResourceRequest) (*BasicResourceResponse, int, error) {
	resp := new(BasicResourceResponse)
	req.ReqSourceType = 3
	statusCode, err := p.doJson("CommitResourceUpload", req, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) OpenUpdateResource(resourceKey string, name string) (*BasicResourceResponse, int, error) {
	resp := new(BasicResourceResponse)
	query := url.Values{}
	query.Add("ResourceKey", resourceKey)
	query.Add("Name", name)

	statusCode, err := p.doQuery("OpenUpdateResource", query, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) QueryUsableResource(resourceType string) (*QueryUsableResourceResponse, int, error) {
	resp := new(QueryUsableResourceResponse)
	query := url.Values{}
	query.Add("Type", resourceType)

	statusCode, err := p.doQuery("QueryUsableResource", query, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) QueryOpenGetResource(req *QueryOpenGetResourceRequest) (*QueryOpenGetResourceResponse, int, error) {
	resp := new(QueryOpenGetResourceResponse)
	statusCode, err := p.doJson("QueryOpenGetResource", req, resp)

	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) AddQualification(req *AddQualificationRequest) (*AddQualificationResponse, int, error) {
	resp := new(AddQualificationResponse)
	req.QualificationMainInfoFormDO.ReqSourceType = 3
	if statusCode, err := HandlerJson("AddQualification", req, resp, *p.Client); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UpdateQualification(req *UpdateQualificationRequest) (*UpdateQualificationResponse, int, error) {
	resp := new(UpdateQualificationResponse)
	req.QualificationMainInfoFormDO.ReqSourceType = 3
	if statusCode, err := HandlerJson("UpdateQualification", req, resp, *p.Client); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) AddQualificationScene(req *AddQualificationSceneRequest) (*AddQualificationSceneResponse, int, error) {
	resp := new(AddQualificationSceneResponse)
	if statusCode, err := HandlerJson("AddQualificationScene", req, resp, *p.Client); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UpdateQualificationScene(req *UpdateQualificationSceneRequest) (*UpdateQualificationSceneResponse, int, error) {
	resp := new(UpdateQualificationSceneResponse)
	if statusCode, err := HandlerJson("UpdateQualificationScene", req, resp, *p.Client); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) QueryQualification(req *QueryQualificationRequest) (*QueryQualificationResponse, int, error) {
	resp := new(QueryQualificationResponse)
	if statusCode, err := HandlerJson("QueryQualification", req, resp, *p.Client); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) QueryCanCall(req *RiskControlReq) (*RiskControlResponse, int, error) {
	resp := new(RiskControlResponse)
	if statusCode, err := p.Handler("QueryCanCall", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) AddBlackList(req *AddBlackListReq) (*AddBlackListResponse, int, error) {
	resp := new(AddBlackListResponse)
	if statusCode, err := p.Handler("AddBlackList", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) DeleteBlackList(req *DeleteBlackListReq) (*DeleteBlackListResponse, int, error) {
	resp := new(DeleteBlackListResponse)
	if statusCode, err := p.Handler("DeleteBlackList", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) BindAXG(req *BindAXGRequest) (*SecretBindResponse, int, error) {
	resp := new(SecretBindResponse)
	if statusCode, err := p.doJson("BindAXG", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UpdateAXG(req *UpdateAXGRequest) (*OperateResponse, int, error) {
	resp := new(OperateResponse)
	if statusCode, err := p.doJson("UpdateAXG", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UnbindAXG(req *UnbindAXGRequest) (*OperateResponse, int, error) {
	resp := new(OperateResponse)
	if statusCode, err := p.doJson("UnbindAXG", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) CreateAXGGroup(req *CreateAXGGroupRequest) (*CreateAXGGroupResponse, int, error) {
	resp := new(CreateAXGGroupResponse)
	if statusCode, err := p.doJson("CreateAXGGroup", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) UpdateAXGGroup(req *UpdateAXGGroupRequest) (*OperateResponse, int, error) {
	resp := new(OperateResponse)
	if statusCode, err := p.doJson("UpdateAXGGroup", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) DeleteAXGGroup(req *DeleteAXGGroupRequest) (*OperateResponse, int, error) {
	resp := new(OperateResponse)
	if statusCode, err := p.doJson("DeleteAXGGroup", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) registerIndustrialId(req *RegisterIndustrialIdRequest) (*OperateResponse, int, error) {
	resp := new(OperateResponse)
	if statusCode, err := p.doJson("RegisterIndustrialId", req, resp); err != nil {
		return nil, statusCode, err
	} else {
		return resp, statusCode, nil
	}
}

func (p *Vms) RegisterIndustrialId(req *RegisterIndustrialIdRequest) (*OperateResponse, int, error) {
	if req == nil {
		return nil, 0, errors.New("vms: RegisterIndustrialId request is nil")
	}
	return p.registerIndustrialId(req)
}

func (p *Vms) Click2CallCompanyAuth(req *Click2CallCompanyAuthRequest) (*Click2CallAuthResponse, int, error) {
	if req == nil {
		return nil, 0, errors.New("vms: Click2CallCompanyAuth request is nil")
	}
	resp := new(Click2CallAuthResponse)
	statusCode, err := p.doJson("Click2CallCompanyAuth", req, resp)
	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) Click2CallNumberAuth(req *Click2CallNumberAuthRequest) (*Click2CallAuthResponse, int, error) {
	if req == nil {
		return nil, 0, errors.New("vms: Click2CallNumberAuth request is nil")
	}
	resp := new(Click2CallAuthResponse)
	statusCode, err := p.doJson("Click2CallNumberAuth", req, resp)
	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) QueryRiskDenyInfo(req *QueryRiskDenyInfoRequest) (*QueryRiskDenyInfoResponse, int, error) {
	if req == nil {
		return nil, 0, errors.New("vms: QueryRiskDenyInfo request is nil")
	}
	resp := new(QueryRiskDenyInfoResponse)
	statusCode, err := p.doJson("QueryRiskDenyInfo", req, resp)
	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) QueryTaskList(req *QueryTaskListRequest) (*QueryTaskListResponse, int, error) {
	if req == nil {
		return nil, 0, errors.New("vms: QueryTaskList request is nil")
	}
	params := *req
	if params.Limit == 0 {
		params.Limit = 10
	}
	resp := new(QueryTaskListResponse)
	statusCode, err := p.doJson("QueryTaskList", &params, resp)
	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) NumberListScroll(req *NumberListScrollRequest) (*NumberListScrollResponse, int, error) {
	if req == nil {
		return nil, 0, errors.New("vms: NumberListScroll request is nil")
	}
	query := base.ToUrlValues(req)
	setList(query, "NumberList", req.NumberList)
	resp := new(NumberListScrollResponse)
	statusCode, err := p.doQuery("NumberListScroll", query, resp)
	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) SelectNumber(req *SelectNumberRequest) (*SelectNumberResponse, int, error) {
	if req == nil {
		return nil, 0, errors.New("vms: SelectNumber request is nil")
	}
	query := base.ToUrlValues(req)
	setList(query, "DegradeCityList", req.DegradeCityList)
	setList(query, "BindNumberList", req.BindNumberList)
	setList(query, "CandidateNumberList", req.CandidateNumberList)
	resp := new(SelectNumberResponse)
	statusCode, err := p.doQuery("SelectNumber", query, resp)
	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) UploadVoiceFile(req *UploadVoiceFileRequest) (*BasicResourceResponse, int, error) {
	if req == nil {
		return nil, 0, errors.New("vms: UploadVoiceFile request is nil")
	}
	resp := new(BasicResourceResponse)
	statusCode, err := p.uploadFile("UploadVoiceFile", "voiceFile", req.FileName, req.File, base.CreateMultiPartItemFormField("ReqSourceType", "3"), resp)
	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func (p *Vms) UploadQualificationFile(req *UploadQualificationFileRequest) (*UploadQualificationFileResponse, int, error) {
	if req == nil {
		return nil, 0, errors.New("vms: UploadQualificationFile request is nil")
	}
	if strings.TrimSpace(req.FileType) == "" {
		return nil, 0, errors.New("vms: file type is empty")
	}
	resp := new(UploadQualificationFileResponse)
	statusCode, err := p.uploadFile("UploadQualificationFile", "file", req.FileName, req.File, base.CreateMultiPartItemFormField("fileType", req.FileType), resp)
	if err != nil {
		return nil, statusCode, err
	}
	return resp, statusCode, nil
}

func setList(values url.Values, key string, items []string) {
	if len(items) == 0 {
		values.Del(key)
		return
	}
	values.Set(key, strings.Join(items, ","))
}

func (p *Vms) uploadFile(action, field, filename string, data []byte, param *base.MultiPartItem, resp interface{}) (int, error) {
	if strings.TrimSpace(filename) == "" || strings.ContainsAny(filename, "\r\n\x00") || len(data) == 0 {
		return 0, errors.New("vms: invalid file name or empty file")
	}
	form := []*base.MultiPartItem{param, base.CreateMultiPartItemFormFile(field, filename, bytes.NewReader(data))}
	body, status, err := p.Client.CtxMultiPart(context.Background(), action, nil, form)
	if err != nil {
		return status, err
	}
	return status, json.Unmarshal(body, resp)
}

func (p *Vms) Handler(api string, req interface{}, resp interface{}) (int, error) {
	form := base.ToUrlValues(req)
	respBody, statusCode, err := p.Client.Post(api, nil, form)
	if err != nil {
		return statusCode, err
	}
	if statusCode >= 500 {
		respBody, statusCode, err = p.Client.Post(api, nil, form)
		if err != nil {
			return statusCode, err
		}
	}

	return statusCode, decodeResponse(api, respBody, resp)
}

func Handler(api string, req interface{}, resp interface{}, p base.Client) (int, error) {
	form := base.ToUrlValues(req)
	apiInfo := p.ApiInfoList[api]
	var respBody []byte
	var statusCode int
	var err error
	if http.MethodGet == apiInfo.Method {
		respBody, statusCode, err = p.Query(api, form)
	} else {
		respBody, statusCode, err = p.Post(api, nil, form)
	}
	if err != nil {
		return statusCode, err
	}
	if statusCode >= 500 {
		if http.MethodGet == apiInfo.Method {
			respBody, statusCode, err = p.Query(api, form)
		} else {
			respBody, statusCode, err = p.Post(api, nil, form)
		}
		if err != nil {
			return statusCode, err
		}
	}

	return statusCode, decodeResponse(api, respBody, resp)
}

// 只在 SDK 发送请求时补上显式指定的零值，避免影响嵌入请求结构体的自定义 JSON。
func jsonPayload(req interface{}) interface{} {
	switch r := req.(type) {
	case CreateTaskRequest:
		return jsonPayload(&r)
	case *CreateTaskRequest:
		if r == nil || (!r.startSet && !r.finishWhenListEndSet) {
			return req
		}
		payload := struct {
			*CreateTaskRequest
			Start             *bool `json:",omitempty"`
			FinishWhenListEnd *bool `json:",omitempty"`
		}{CreateTaskRequest: r}
		if r.startSet || r.Start {
			payload.Start = &r.Start
		}
		if r.finishWhenListEndSet || r.FinishWhenListEnd {
			payload.FinishWhenListEnd = &r.FinishWhenListEnd
		}
		return payload
	case QueryOpenGetResourceRequest:
		return jsonPayload(&r)
	case *QueryOpenGetResourceRequest:
		if r != nil && r.stateSet {
			return struct {
				*QueryOpenGetResourceRequest
				State int32
			}{r, r.State}
		}
	}
	return req
}

func HandlerJson(api string, req interface{}, resp interface{}, p base.Client) (int, error) {
	jsonBody, _ := json.Marshal(jsonPayload(req))
	respBody, statusCode, err := p.Json(api, nil, string(jsonBody))
	if err != nil {
		return statusCode, err
	}
	if statusCode >= 500 {
		respBody, statusCode, err = p.Json(api, nil, string(jsonBody))
		if err != nil {
			return statusCode, err
		}
	}

	return statusCode, decodeResponse(api, respBody, resp)
}

func (p *Vms) doJson(api string, req interface{}, resp interface{}) (int, error) {
	reqJ, _ := json.Marshal(jsonPayload(req))
	respBody, statusCode, err := p.Client.Json(api, nil, string(reqJ))
	if err != nil {
		return statusCode, err
	}

	//log.Print(string(respBody))
	if err := json.Unmarshal(respBody, resp); err != nil {
		return statusCode, err
	}
	return statusCode, nil
}

func (p *Vms) doQuery(api string, query url.Values, resp interface{}) (int, error) {
	respBody, statusCode, err := p.Client.Query(api, query)
	if err != nil {
		return statusCode, err
	}

	return statusCode, decodeResponse(api, respBody, resp)
}

func decodeResponse(api string, data []byte, resp interface{}) error {
	if info, ok := resp.(*SingleInfoResponse); ok && api == "SingleInfo" {
		if err := json.Unmarshal(data, info); err != nil || info.Result == nil || info.Result.Resource != "" {
			return err
		}
		// 仅在旧字段缺失时使用 ResourceKey，保留显式空值和 null 的原有行为。
		var wire struct {
			Result struct {
				Resource    json.RawMessage
				ResourceKey string
			}
		}
		if err := json.Unmarshal(data, &wire); err == nil && wire.Result.Resource == nil {
			info.Result.Resource = wire.Result.ResourceKey
		}
		return nil
	}
	common, ok := resp.(*CommonResponse)
	if !ok || common == nil {
		return json.Unmarshal(data, resp)
	}
	common.Result = nil
	if api != "OpenDeleteResource" {
		return json.Unmarshal(data, common)
	}
	var wire struct {
		ResponseMetadata *base.ResponseMetadata
		Result           json.RawMessage
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	common.ResponseMetadata = wire.ResponseMetadata
	if len(wire.Result) > 0 && wire.Result[0] == '{' {
		return json.Unmarshal(wire.Result, &common.Result)
	}
	return nil
}
