package vms

import (
	"fmt"
	"strings"
	"time"

	"github.com/volcengine/volc-sdk-golang/base"
)

const TIME_LAYOUT = "2006-01-02 15:04:05"

type JsonTime struct {
	time.Time
}

// 实现它的json序列化方法
func (jt *JsonTime) MarshalJSON() ([]byte, error) {
	var stamp = fmt.Sprintf("\"%s\"", jt.Time.Format(TIME_LAYOUT))
	return []byte(stamp), nil
}

func (jt *JsonTime) UnmarshalJSON(bytes []byte) error {
	location, _ := time.LoadLocation("Asia/Shanghai")

	str := string(bytes)
	str = strings.Trim(str, "\"")
	t, err := time.ParseInLocation(TIME_LAYOUT, str, location)
	if err == nil {
		jt.Time = t
	}
	return err
}

type BindAXBRequest struct {
	PhoneNoA        string
	PhoneNoB        string
	PhoneNoX        string
	NumberPoolNo    string
	ExpireTime      int64
	AudioRecordFlag int32
	CallDisplayType int32
	UserData        string
	OutId           string
	OrderId         string
	IndustrialId    string
	VerifyFlag      int32
	VoiceCode       string `json:",omitempty"`
}

type SelectNumberAndBindAXBRequest struct {
	PhoneNoA          string
	PhoneNoB          string
	NumberPoolNo      string
	ExpireTime        int64
	AudioRecordFlag   int32
	CallDisplayType   int32
	AxConflictAxbFlag int32
	CityCode          string
	CityCodeByPhoneNo string
	DegradeCityList   string
	UserData          string
	RandomFlag        int32
	IdempotentId      string
	OutId             string
	OrderId           string
	IndustrialId      string
	VerifyFlag        int32
	VoiceCode         string `json:",omitempty"`
}

type SecretBindResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           SecretBindResult
}

type SecretBindResult struct {
	PhoneNoX         string
	PhoneNoE         string
	SubId            string
	Status           int32
	PhoneNoXCityCode string
	PhoneNoA         string
	PhoneNoACityCode string
	PhoneNoB         string
	PhoneNoBCityCode string
	PhoneNoY         string
	YbSubId          string
	YbStatus         int32
	GroupId          string
}

type RouteAAuthResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           RouteAAuthResult
}

type RouteAAuthResult struct {
	Code    string
	Message string
}

type AuthQueryRequest struct {
	Phone string
}

type AuthQueryResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           AuthQueryResult
}

type AuthQueryResult struct {
	Status     int32
	FailReason string
}

type OperationResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           bool
}

type OperateResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           BaseOperateResponseData
}

type BaseOperateResponseData struct {
	Success bool
}

type SpecificSubIdRequest struct {
	NumberPoolNo string
	SubId        string
}

type UnbindAXGRequest struct {
	NumberPoolNo string
	SubId        string
	DelGroup     bool
}

type QuerySubscriptionResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           Subscription
}

type QuerySubscriptionForListRequest struct {
	NumberPoolNo string
	PhoneNoX     string
	PhoneNoA     string
	PhoneNoB     string
	Status       int32
	SubId        string
	Offset       int32
	Limit        int32
	OutId        string
	Number       string
	PhoneNoY     string
}

type QuerySubscriptionForListResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           SubscriptionList
}

type SubscriptionList struct {
	Records []Subscription
	Offset  int32
	Limit   int32
	Total   int32
}

type Subscription struct {
	SubId               string
	PhoneNoA            string
	PhoneNoB            string
	PhoneNoX            string
	PhoneNoY            string
	Status              int32
	RecordFlag          int32
	EnableTime          int64
	ExpireTime          int64
	CallDisplayType     int32
	CallDisplayTypeName string
	UserData            string
	OutId               string
	PhoneNoE            string
	GroupId             string
	OrderId             string
	IndustrialId        string
}

type UpgradeAXToAXBRequest struct {
	NumberPoolNo    string
	SubId           string
	PhoneNoB        string
	CallDisplayType int32
	UserData        string
	OutId           string
}

type UpdateAXBRequest struct {
	UpdateType     string
	NumberPoolNo   string
	SubId          string
	ExpireTime     int64
	PhoneNoA       string
	PhoneNoB       string
	PhoneNoX       string
	UserData       string
	AutoCreateFlag int32
	OutId          string
	OrderId        string
	IndustrialId   string
}

type BindAXNRequest struct {
	PhoneNoA        string
	PhoneNoB        string
	PhoneNoX        string
	NumberPoolNo    string
	ExpireTime      int64
	AudioRecordFlag int32
	CallDisplayType int32
	UserData        string
	OutId           string
}

type BindAXBForAXNERequest struct {
	ParentSubId       string
	PhoneNoB          string
	PhoneNoX          string
	NumberPoolNo      string
	EnableDuration    int32
	AudioRecordFlag   int32
	CityCode          string
	CityCodeByPhoneNo string
	DegradeCityList   string
	UserData          string
	OutId             string
}

type SelectNumberAndBindAXNRequest struct {
	PhoneNoA          string
	PhoneNoB          string
	NumberPoolNo      string
	ExpireTime        int64
	AudioRecordFlag   int32
	CallDisplayType   int32
	CityCode          string
	CityCodeByPhoneNo string
	DegradeCityList   string
	UserData          string
	RandomFlag        int32
	OutId             string
	IdempotentId      string `json:",omitempty"`
}

type UpdateAXNRequest struct {
	UpdateType     string
	NumberPoolNo   string
	SubId          string
	ExpireTime     int64
	PhoneNoB       string
	PhoneNoA       string
	PhoneNoX       string
	UserData       string
	AutoCreateFlag int32
	OutId          string
	IdempotentId   string `json:",omitempty"`
}

type BindAXNERequest struct {
	PhoneNoA             string
	PhoneNoB             string
	PhoneNoX             string
	PhoneNoE             string
	NumberPoolNo         string
	ExpireTime           int64
	AudioRecordFlag      int32
	CityCode             string
	CityCodeByPhoneNo    string
	DegradeCityList      string
	UserData             string
	OutId                string
	RandomFlag           int32
	AutoCreateFlag       int32
	AxbNumberPoolNo      string
	AxbEnableDuration    int32
	AxbAudioRecordFlag   int32
	AxbCityCode          string
	AxbCityCodeByPhoneNo string
	AxbDegradeCityList   string
}

type UpdateAXNERequest struct {
	UpdateType     string
	NumberPoolNo   string
	SubId          string
	PhoneNoA       string
	PhoneNoB       string
	PhoneNoX       string
	ExpireTime     int64
	UserData       string
	OutId          string
	AutoCreateFlag int32
}

type BindAXGRequest struct {
	PhoneNoA          string
	PhoneNoB          string
	PhoneNoX          string
	NumberPoolNo      string
	ExpireTime        int64
	AudioRecordFlag   int32
	UserData          string
	OutId             string
	GroupId           string
	GroupName         string
	GroupNumbers      []string
	IdempotentId      string
	CityCode          string
	CityCodeByPhoneNo string
	DegradeCityList   []string
	RandomFlag        int32
	OrderId           string
	IndustrialId      string
}

type UpdateAXGRequest struct {
	UpdateType   string
	NumberPoolNo string
	SubId        string
	PhoneNoA     string
	PhoneNoB     string
	PhoneNoX     string
	ExpireTime   int64
	UserData     string
	OutId        string
	GroupId      string
	OrderId      string
	IndustrialId string
	IdempotentId string
}

type CreateAXGGroupRequest struct {
	NumberPoolNo string
	GroupName    string
	Numbers      []string
	ExpireTime   int64
}

type CreateAXGGroupResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           CreateAXGGroupData
}

type CreateAXGGroupData struct {
	GroupId string
}

type UpdateAXGGroupRequest struct {
	NumberPoolNo     string
	GroupId          string
	SubId            string
	UpdateType       string
	OverflowStrategy string
	ExpireTime       int64
	GroupName        string
	Numbers          []string
}

type DeleteAXGGroupRequest struct {
	NumberPoolNo string
	GroupId      string
}

type RegisterIndustrialIdRequest struct {
	NumberPoolNo string
	OrderId      string
}

type RouteAAuthRequest struct {
	RequestId   string
	IdType      int32
	Name        string
	PhoneNumber string
	IdNumber    string
	Photo       string
}

type Click2CallRequest struct {
	Caller                      string
	CallerNumber                string
	CallerNumberPoolNo          string
	CallerNumberCityCode        string
	CallerNumberDegradeCityList string
	Callee                      string
	CalleeNumber                string
	CalleeNumberPoolNo          string
	CalleeNumberCityCode        string
	CalleeNumberDegradeCityList string
	MaxTime                     int32
	PreVoice                    string
	PreVoicePlay                bool
	LastMinutes                 int32
	LastVoice                   string
	LastVoiceTo                 string
	UserData                    string
	CityCodeByPhoneNo           string
	IvrId                       int64
	TtsContentMap               string
	CallerDegradeToCapital      *int32 `json:",omitempty" volcform:"optional"`
	CalleeDegradeToCapital      *int32 `json:",omitempty" volcform:"optional"`
}

type Click2CallResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           Click2CallResult
}

type Click2CallResult struct {
	CallId string
}

type CancelClick2CallRequest struct {
	CallId string
}

type CancelClick2CallResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           bool
}

type Click2CallLiteRequest struct {
	Caller          string
	Callee          string
	NumberPoolNo    string
	AudioRecordFlag int32
	UserData        string
	IdempotentId    string `json:",omitempty"`
}

type Click2CallLiteResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           Click2CallLiteResult
}

type Click2CallLiteResult struct {
	CallId string
}

type QueryAudioRecordFileUrlRequest struct {
	CallId string
}

type QueryAudioRecordFileUrlData struct {
	AudioRecordFileUrl      string
	AudioRecordLeftFileUrl  string
	AudioRecordRightFileUrl string
}

type QueryAudioRecordFileUrlResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           QueryAudioRecordFileUrlData
}

type QueryAudioRecordToTextFileRequest struct {
	CallIdList string
}

type QueryAudioRecordToTextFile struct {
	CallId                   string
	AudioRecordToTextFileUrl string
}

type QueryAudioRecordToTextFileResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           []QueryAudioRecordToTextFile
}

type QueryCallRecordMsgRequest struct {
	CallIdList string
}

type QueryCallRecordMsg struct {
	AccountId              string
	CallId                 string
	ServiceType            int32
	SubServiceType         int32
	Caller                 string
	CallerCountryIsoCode   string
	CallerProvinceCode     string
	CallerCityCode         string
	Callee                 string
	CalleeCountryIsoCode   string
	CalleeProvinceCode     string
	CalleeCityCode         string
	BeginCallTime          string
	EndTime                string
	ReleaseType            int32
	CallDuration           int32
	CallResult             int32
	AudioRecordFlag        int32
	CdrCreateTime          string
	UserData               string
	CallType               int32
	CallerShowNumber       string
	CallerShowNumberPoolNo string
	CalleeShowNumber       string
	CalleeShowNumberPoolNo string
	CallerCallingTime      string
	CallerRingingTime      string
	CallerDuration         int32
}

type QueryCallRecordMsgResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           []QueryCallRecordMsg
}

type QueryCallRecordMsgNew struct {
	AccountId              string
	CallId                 string
	ServiceType            int32
	SubServiceType         int32
	Caller                 string
	CallerCountryIsoCode   string
	CallerProvinceCode     string
	CallerCityCode         string
	Callee                 string
	CalleeCountryIsoCode   string
	CalleeProvinceCode     string
	CalleeCityCode         string
	BeginCallTime          int64
	EndTime                int64
	ReleaseType            int32
	CallDuration           int32
	CallResult             int32
	AudioRecordFlag        int32
	CdrCreateTime          int64
	UserData               string
	CallType               int32
	CallerShowNumber       string
	CallerShowNumberPoolNo string
	CalleeShowNumber       string
	CalleeShowNumberPoolNo string
	CallerCallingTime      int64
	CallerRingingTime      int64
	CallerDuration         int32
	SubscriptionId         string
}

type QueryCallRecordMsgNewResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           []QueryCallRecordMsgNew
}

type CreateNumberPoolRequest struct {
	Name           string
	ServiceType    string
	SubServiceType string
	Scene          int32
}

type CreateNumberPoolData struct {
	Name           string
	NumberPoolNo   string
	ServiceType    int32
	SubServiceType int32
}

type CreateNumberPoolResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           CreateNumberPoolData
}

type UpdateNumberPoolRequest struct {
	NumberPoolNo   string
	Name           string
	ServiceType    string
	SubServiceType string
	Scene          int32
}

type UpdateNumberPoolResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           bool
}

type NumberPoolListRequest struct {
	QueryAccountId string
	NumberPoolNo   string
	NumberPoolName string
	ServiceType    string
	SubServiceType string
	Limit          string
	Offset         string
}

type NumberPoolData struct {
	NumberPoolName     string
	NumberPoolNo       string
	ServiceType        int32
	ServiceTypeName    string
	SubServiceType     int32
	SubServiceTypeName string
	NumberCount        int32
	Scene              int32
}

type NumberPoolListPagedResponse struct {
	Records []NumberPoolData
	Limit   int32
	Offset  int32
	Total   int32
}

type NumberPoolListResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           NumberPoolListPagedResponse
}

type NumberListRequest struct {
	QueryAccountId     string
	Number             string
	NumberPoolNo       string
	NumberPoolTypeCode string
	NumberStatusCode   string
	NumberTypeCode     string
	Limit              string
	Offset             string
	NumberList         string `json:",omitempty"`
}

type NumberData struct {
	Number              string
	NumberStatusCode    int32
	NumberStatusDesc    string
	NumberTypeCode      int32
	NumberTypeDesc      string
	NumberLocation      string
	NumberPurchaseTime  string
	NumberPoolNo        string
	NumberPoolName      string
	NumberPoolTypeCode  int32
	NumberPoolTypeDesc  string
	ServiceTypeCode     int32
	ServiceTypeDesc     string
	QualificationNo     string
	QualificationEntity string
	CurrentBindCount    int32
}

type NumberListPagedResponse struct {
	Records []NumberData
	Limit   int32
	Offset  int32
	Total   int32
}

type NumberListResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           NumberListPagedResponse
}

type EnableOrDisableNumberRequest struct {
	NumberList string
	EnableCode string
	Id         *int32 `json:",omitempty" volcform:"optional"`
	IdList     string `json:",omitempty"`
	Number     string `json:",omitempty"`
	Remark     string `json:",omitempty"`
}

type EnableOrDisableNumberResponse struct {
	ResponseMetadata base.ResponseMetadata
}

type QueryNumberApplyRecordListRequest struct {
	ApplyBillId          string
	QueryAccountId       string
	ApplyStatusCode      string
	ApplyTimeLowerBound  string
	ApplyTimeUpperBound  string
	SubServiceType       string
	NumberType           string
	UpdateTimeLowerBound string
	UpdateTimeUpperBound string
	Limit                string
	Offset               string
}

type NumberApplyRecordDetail struct {
	NumberLocation    string
	ApplyNumberCount  int32
	ImportNumberCount int32
}

type NumberApplyRecordData struct {
	Id                  int32
	ApplyTime           string
	ApplyStatusCode     int32
	ApplyStatusDesc     string
	SubServiceTypeCode  int32
	SubServiceTypeDesc  string
	NumberPoolNo        string
	NumberPoolName      string
	NumberTypeCode      int32
	NumberTypeDesc      string
	ApplyUserId         string
	ApplyUserName       string
	UpdateTime          string
	Notes               string
	DetailList          []NumberApplyRecordDetail
	ApplyBillId         string
	QualificationId     int32
	QualificationEntity string
	MobileTypeCode      int32
	MobileTypeDesc      string
}

type QueryNumberApplyRecordListPagedResponse struct {
	Records []NumberApplyRecordData
	Limit   int32
	Offset  int32
	Total   int32
}

type QueryNumberApplyRecordListResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           QueryNumberApplyRecordListPagedResponse
}

type NumberApplicationCityItem struct {
	NumberCount    string
	CountryIsoCode string
	ProvinceCode   string
	CityCode       string
}

type CreateNumberApplicationRequest struct {
	QualificationId               string
	QualificationNo               string
	NumberPoolNo                  string
	NumberPurpose                 string
	NumberType                    string
	SubServiceType                string
	Remark                        string
	MobileType                    int32
	NumberApplicationCityItemList []NumberApplicationCityItem
}

type CreateNumberApplicationData struct {
	ApplyBillId string
}

type CreateNumberApplicationResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           CreateNumberApplicationData
}

type AddQualificationRequest struct {
	QualificationMainInfoFormDO         QualificationMainInfoFormDO
	QualificationAdminInfoFormDO        QualificationAdminInfoFormDO
	QualificationScenarioInfoFormDOList []QualificationScenarioInfoFormDO
}

type QualificationMainInfoFormDO struct {
	QualificationId                                int32
	AccountId                                      string
	QualificationEntity                            string
	CertificateThreeInOne                          int32
	EnterpriseAddress                              string
	LegalRepresentativeName                        string
	LegalRepresentativeId                          string
	LegalRepresentativeFrontIdPhotoFileCode        string
	LegalRepresentativeBackIdPhotoFileCode         string
	DocOfNumberApplyPhotoFileCode                  string
	CommitmentLetterOfNetAccessPhotoFileCode       string
	UnitSocialCreditCode                           string
	ThreeInOneBusinessLicensePhotoFileCode         string
	CodeOfOrganizationCertificate                  string
	BusinessLicensePhotoFileCode                   string
	CertificateOfOrganizationCodesPhotoFileCode    string
	CertificateOfTaxationRegistrationPhotoFileCode string
	QualificationNo                                string
	ReqSourceType                                  int32
}

type QualificationAdminInfoFormDO struct {
	QualificationId               int32
	ApprovalInstanceCode          string
	AccountId                     string
	Name                          string
	ContactNumber                 string
	IdCardNumber                  string
	IdCardFrontPhotoFileCode      string
	IdCardBackPhotoFileCode       string
	IdCardPhotoWithPeopleFileCode string
}

type QualificationScenarioInfoFormDO struct {
	QualificationId   int32
	QualificationNo   string
	AccountId         string
	SceneType         int32
	Description       string
	ScenarioOfCalling string
}

type AddQualificationResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           AddQualificationData
}

type AddQualificationData struct {
	QualificationNo string
}

type UpdateQualificationRequest struct {
	QualificationMainInfoFormDO         QualificationMainInfoFormDO
	QualificationAdminInfoFormDO        QualificationAdminInfoFormDO
	QualificationScenarioInfoFormDOList []QualificationScenarioInfoFormDO
}

type UpdateQualificationResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           string
}

type AddQualificationSceneRequest struct {
	QualificationScenarioInfoFormDOList []QualificationScenarioInfoFormDO
}

type AddQualificationSceneResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           string
}

type UpdateQualificationSceneRequest struct {
	QualificationScenarioInfoFormDOList []QualificationScenarioInfoFormDO
}

type UpdateQualificationSceneResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           string
}

type QueryQualificationRequest struct {
	AccountId                       string
	QualificationNoList             []string
	ApprovalStatus                  string
	Offset                          int32
	Limit                           int32
	QualificationEntityQueryPattern string
}

type QualificationMainInfoVO struct {
	QualificationId                           int32
	QualificationNo                           string
	QualificationEntity                       string
	AccountId                                 string
	CertificateThreeInOne                     int32
	EnterpriseAddress                         string
	LegalRepresentativeName                   string
	LegalRepresentativeId                     string
	LegalRepresentativeFrontIDPhotoURL        string
	DocOfNumberApplyPhotoURL                  string
	CommitmentLetterOfNetAccessPhotoURL       string
	UnitSocialCreditCode                      string
	ThreeInOneBusinessLicensePhotoURL         string
	CodeOfOrganizationCertificateURL          string
	BusinessLicensePhotoURL                   string
	CertificateOfOrganizationCodesPhotoURL    string
	CertificateOfTaxationRegistrationPhotoURL string
	ApprovalStatus                            int32
	CreateTime                                string
	UpdateTime                                string
	ApprovalDoneReason                        string `json:",omitempty"`
	CertificateThreeInOneStr                  string `json:",omitempty"`
	CodeOfOrganizationCertificate             string `json:",omitempty"`
	CreateApprovalStatus                      int32  `json:",omitempty"`
	LegalRepresentativeBackIdPhotoURL         string `json:",omitempty"`
	QualificationRelatedToThirdParty          int32  `json:",omitempty"`
}

type QualificationAdminInfoVO struct {
	QualificationId          int32
	ApprovalInstanceCode     string
	AccountId                string
	Name                     string
	ContactNumber            string
	IdCardNumber             string
	IdCardFrontPhotoURL      string
	IdCardBackPhotoURL       string
	IdCardPhotoWithPeopleURL string
}

type QualificationScenarioInfoVO struct {
	QualificationId   int32
	AccountId         string
	SceneType         int32
	SceneTypeStr      string
	Description       string
	ScenarioOfCalling string
	SceneId           int32
}

type QueryQualificationVO struct {
	QualificationMainInfoVO         QualificationMainInfoVO
	QualificationAdminInfoVO        QualificationAdminInfoVO
	QualificationScenarioInfoVOList []QualificationScenarioInfoVO
}

type QueryQualificationData struct {
	Records []QueryQualificationVO
	Limit   int32
	Offset  int32
	Total   int32
}

type QueryQualificationResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           QueryQualificationData
}

type BindAxybRequest struct {
	PhoneNoA           string
	PhoneNoX           string
	NumberPoolNo       string
	ExpireTime         int64
	AudioRecordFlag    int32
	CityCode           string
	CityCodeByPhoneNo  string
	DegradeCityList    string
	UserData           string
	RandomFlag         int32
	AutoCreateFlag     int32
	PhoneNoY           string
	PhoneNoB           string
	NumberPoolNoY      string
	YbEnableDuration   int32
	YbAudioRecordFlag  int32
	YCityCode          string
	YCityCodeByPhoneNo string
	YDegradeCityList   string
	RandomFlagY        int32
	OrderId            string
	IndustrialId       string
}

type BindYbForAxybRequest struct {
	ParentSubId       string
	PhoneNoB          string
	PhoneNoY          string
	NumberPoolNo      string
	EnableDuration    int32
	AudioRecordFlag   int32
	CityCode          string
	CityCodeByPhoneNo string
	DegradeCityList   string
	UserData          string
	RandomFlag        *int32 `json:",omitempty" volcform:"optional"`
}

type UpdateAxybRequest struct {
	UpdateType     string
	NumberPoolNo   string
	SubId          string
	ExpireTime     int64
	PhoneNoA       string
	PhoneNoB       string
	PhoneNoX       string
	UserData       string
	AutoCreateFlag int32
	OutId          string
	OrderId        string
	IndustrialId   string
}

type PhoneParam struct {
	Phone      string
	PhoneParam map[string]interface{}
	TtsContent string
	Ext        string
	SmsParam   map[string]interface{}
}

type ForbidTimeItem struct {
	//星期几，不填代表每天都生效,1表示周日，2表示周一，以此类推
	Weekdays []int32 `json:",omitempty"`

	//时间段，至少应该有一个时间段,example:["09:00-10:00","15:00-16:00"]
	Times []string
}

type CreateTaskRequest struct {
	Name            string
	PhoneList       []*PhoneParam
	Resource        string
	StartTime       *JsonTime
	EndTime         *JsonTime
	Concurrency     int32
	Start           bool  `json:",omitempty"`
	MaxRingDuration int32 `json:",omitempty"`
	//max 3
	RingAgainTimes int32 `json:",omitempty"`
	//min 5
	RingAgainInterval int32 `json:",omitempty"`
	Unique            bool
	ForbidTimeList    []*ForbidTimeItem `json:",omitempty"`
	NumberPoolNo      string
	NumberList        []string `json:",omitempty"`
	SelectNumberType  int32
	SelectNumberRule  int32
	Type              int32
	FinishWhenListEnd bool `json:",omitempty"`

	CallRecordPostUrl string `json:",omitempty"`

	startSet             bool `volcform:"-"`
	finishWhenListEndSet bool `volcform:"-"`
}

// SetStart 显式指定任务是否启动，直接赋值 false 会沿用旧行为并省略该字段。
func (r *CreateTaskRequest) SetStart(value bool) *CreateTaskRequest {
	r.Start = value
	r.startSet = true
	return r
}

// SetFinishWhenListEnd 显式指定名单拨完后是否结束任务，包括 false。
func (r *CreateTaskRequest) SetFinishWhenListEnd(value bool) *CreateTaskRequest {
	r.FinishWhenListEnd = value
	r.finishWhenListEndSet = true
	return r
}

type FailItem struct {
	Index int32
	Phone string
	Type  string
}

type TaskAppendResult struct {
	TaskOpenId string
	FailList   []*FailItem
}

type TaskAppendResponse struct {
	ResponseMetadata *base.ResponseMetadata
	Result           *TaskAppendResult
}

type CommonResponse struct {
	ResponseMetadata *base.ResponseMetadata
	// Only OpenDeleteResource has a resource result. Other actions can return a string.
	Result *BasicResourceResult `json:"-" volcform:"-"`
}

type BatchAppendRequest struct {
	TaskOpenId string
	PhoneList  []*PhoneParam
}

type CreateTtsResourceRequest struct {
	Name               string
	TtsTemplateContent string
	Remark             string
	ReqSourceType      int32
}

type EditTaskRequest struct {
	TaskOpenId  string
	StartTime   *JsonTime
	EndTime     *JsonTime
	Recall      bool
	Concurrency int32
	//max 3
	RingAgainTimes int32
	//min 5
	RingAgainInterval int32
	ForbidTimeList    []*ForbidTimeItem `json:",omitempty"`
}

type FetchVoiceResourceRequest struct {
	Url           string
	Name          string
	ReqSourceType int32
}

type SingleParam struct {
	SingleOpenId string
	Phone        string
	Resource     string
	TriggerTime  *JsonTime `json:",omitempty"`
	//max 3
	RingAgainTimes int32 `json:",omitempty"`
	//min 5
	RingAgainInterval int32 `json:",omitempty"`
	PhoneParam        map[string]interface{}
	TtsContent        string
	Ext               string
	NumberPoolNo      string
	NumberList        []string `json:",omitempty"`
	NumberType        int32
	Type              int32
	SelectNumberRule  int32             `json:",omitempty"`
	ForbidTimeList    []*ForbidTimeItem `json:",omitempty"`

	MaxQueueWaitMinutes *int64 `json:",omitempty" volcform:"optional"`
}

type SingleAppendRequest struct {
	List []*SingleParam
}

type UploadVoiceResourceRequest struct {
	FileName      string
	ReqSourceType int32
}

type BasicResourceResult struct {
	ResourceKey string
	Suffix      string
	Name        string
	UploadUrl   string
}

type SingleResultItem struct {
	Phone        string
	SingleOpenId string
	Type         string
}

type SingleInfo struct {
	SingleOpenId string
	Resource     string
	Phone        string
	Ext          string
	CreateTime   *JsonTime
	State        string
	ReleaseTime  *JsonTime
	Duration     int32
	CallUuid     string `json:",omitempty"`
}

type SingleInfoResponse struct {
	ResponseMetadata *base.ResponseMetadata
	Result           *SingleInfo
}

type SingleAppendResult struct {
	SuccessList []*SingleResultItem
	FailList    []*SingleResultItem
}

type SingleAppendResponse struct {
	ResponseMetadata *base.ResponseMetadata
	Result           *SingleAppendResult
}

type BasicResourceResponse struct {
	ResponseMetadata *base.ResponseMetadata
	Result           *BasicResourceResult
}

type QueryUsableResourceResponse struct {
	ResponseMetadata *base.ResponseMetadata
	Result           []*Resource
}

type Resource struct {
	ResourceKey string
	Suffix      string
	Name        string
	Duration    int32
	State       int32
	CreateTime  string
	Type        int32
	Remark      string
	ID          int64  `json:",omitempty"`
	AuditTime   *int64 `json:",omitempty"`
}

type GetResourceResult struct {
	Records []*Resource
	Total   int32
	Limit   int32
	Offset  int32
}

type QueryOpenGetResourceRequest struct {
	Type    int32
	Keyword string `json:",omitempty"`
	State   int32  `json:",omitempty"`
	Limit   int32  `json:",omitempty"`
	Offset  int32  `json:",omitempty"`

	stateSet bool `volcform:"-"`
}

// SetState 显式指定审核状态，传 0 只查审核中的资源。
func (r *QueryOpenGetResourceRequest) SetState(value int32) *QueryOpenGetResourceRequest {
	r.State = value
	r.stateSet = true
	return r
}

type QueryOpenGetResourceResponse struct {
	ResponseMetadata *base.ResponseMetadata
	Result           *GetResourceResult
}

type RiskControlReq struct {
	CustomerNumberList string
	BusinessLineId     string
	CallType           int32
}

type RiskControlResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           []NumberStatus
}

type AddBlackListReq struct {
	CustomerNumber string
	ServiceType    int32
	SubServiceType int32
	Type           int32
	FreezeTime     int32
	Remark         string
}

type AddBlackListResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           string
}

type DeleteBlackListReq struct {
	CustomerNumber string
	ServiceType    int32
	SubServiceType int32
	Type           int32
}

type DeleteBlackListResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           string
}

type NumberStatus struct {
	CustomerNumber string
	BusinessLineId int32
	Status         int32
	StartTime      string
	ExpiryTime     string
	Reason         string
	HighRisk       int32
	TreatmentId    int32
	TreatmentName  string
}

type Click2CallScript struct {
	ScriptContent string `json:"scriptContent,omitempty"`
	ScriptScene   string `json:"scriptScene,omitempty"`
}

type Click2CallCompanyAuthRequest struct {
	CompanyName                                string             `json:"companyName,omitempty"`
	CompanyCreditCode                          string             `json:"companyCreditCode,omitempty"`
	BusinessLicensePicUrl                      string             `json:"businessLicensePicUrl,omitempty"`
	BusinessLicensePicFilename                 string             `json:"businessLicensePicFilename,omitempty"`
	ProprietorIdcardPicUrl                     string             `json:"proprietorIdcardPicUrl,omitempty"`
	ProprietorIdcardPicFilename                string             `json:"proprietorIdcardPicFilename,omitempty"`
	OperatorIdcardPicUrl                       string             `json:"operatorIdcardPicUrl,omitempty"`
	OperatorIdcardPicFilename                  string             `json:"operatorIdcardPicFilename,omitempty"`
	OperatorIdcardInhandPicUrl                 string             `json:"operatorIdcardInhandPicUrl,omitempty"`
	OperatorIdcardInhandPicFilename            string             `json:"operatorIdcardInhandPicFilename,omitempty"`
	NetworkaccessCommitmentletterPicUrl        string             `json:"networkaccessCommitmentletterPicUrl,omitempty"`
	NetworkaccessCommitmentletterPicFilename   string             `json:"networkaccessCommitmentletterPicFilename,omitempty"`
	NumberapplicationOfficialletterPicUrl      string             `json:"numberapplicationOfficialletterPicUrl,omitempty"`
	NumberapplicationOfficialletterPicFilename string             `json:"numberapplicationOfficialletterPicFilename,omitempty"`
	CalleeSource                               string             `json:"calleeSource,omitempty"`
	BusinessCarrier                            string             `json:"businessCarrier,omitempty"`
	ScriptList                                 []Click2CallScript `json:"scriptList,omitempty"`
}

type Click2CallNumberAuthRequest struct {
	CompanyName                              string `json:"companyName,omitempty"`
	CompanyCreditCode                        string `json:"companyCreditCode,omitempty"`
	Action                                   string `json:"action,omitempty"`
	ANumbers                                 string `json:"aNumbers,omitempty"`
	BusinessUsageCommitmentletterPicUrl      string `json:"businessUsageCommitmentletterPicUrl,omitempty"`
	BusinessUsageCommitmentletterPicFilename string `json:"businessUsageCommitmentletterPicFilename,omitempty"`
	Script                                   string `json:"script,omitempty"`
	ScriptScene                              string `json:"scriptScene,omitempty"`
}

type Click2CallAuthResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           Click2CallAuthResult
}

type Click2CallAuthResult struct {
	Code      string
	Message   string
	RequestId string
}

type QueryRiskDenyInfoRequest struct {
	Mobile           string
	AccountRequestId string
	EncryptType      *int32 `json:",omitempty"`
}

type QueryRiskDenyInfoResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           QueryRiskDenyInfoResult
}

type QueryRiskDenyInfoResult struct {
	AccountRequestId string
	Level            int32
	Mobile           string
	Score            int32
}

type QueryTaskListRequest struct {
	Keyword      string  `json:",omitempty"`
	State        []int32 `json:",omitempty"`
	ResourceType *int32  `json:",omitempty"`
	Resource     string  `json:",omitempty"`
	Phone        string  `json:",omitempty"`
	Limit        int32
	Offset       int32
}

type QueryTaskListResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           QueryTaskListResult
}

type QueryTaskListResult struct {
	Records []TaskListItem
	Total   int64
	Limit   int32
	Offset  int32
}

type TaskListItem struct {
	TaskOpenId   string
	Name         string
	Resource     string
	ResourceType int32
	ResourceName string
	State        int32
	StartTime    *JsonTime
	EndTime      *JsonTime
	ListNum      int32
	CalledNum    int32
	ThroughNum   int32
	ThroughRate  float64
	FinishRate   float64
}

type NumberListScrollRequest struct {
	Limit              string
	QueryAccountId     string
	Number             string
	NumberList         []string
	NumberStatusCode   string
	NumberTypeCode     string
	NumberPoolNo       string
	NumberPoolTypeCode string
	NextToken          string
}

type NumberListScrollResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           NumberListScrollResult
}

type NumberListScrollResult struct {
	Limit             int32
	Total             int64
	Records           []NumberData
	NextToken         string
	NextTokenExpireAt int64
	HasMore           bool
}

type SelectNumberRequest struct {
	NumberPoolNo        string
	CityCode            string
	NumberType          string
	DegradeCityList     []string
	NumberCount         string
	BindNumberList      []string
	SelectType          string
	CandidateNumberList []string
}

type SelectNumberResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           []string
}

type UploadVoiceFileRequest struct {
	FileName string
	File     []byte
}

type UploadQualificationFileRequest struct {
	FileName string
	File     []byte
	FileType string
}

type UploadQualificationFileResponse struct {
	ResponseMetadata base.ResponseMetadata
	Result           string
}
