package tls

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

func TestDescribeIndexOptionalFieldLists(t *testing.T) {
	empty := &[]KeyValueInfo{}
	tests := []struct {
		name                  string
		body                  string
		wantKeyValue          *[]KeyValueInfo
		wantUserInnerKeyValue *[]KeyValueInfo
	}{
		{
			name:                  "null KeyValue",
			body:                  `{"KeyValue":null,"UserInnerKeyValue":[{"Key":"inner","Value":{"Delimiter":"\t"}}]}`,
			wantUserInnerKeyValue: &[]KeyValueInfo{{Key: "inner", Value: Value{Delimiter: `\t`}}},
		},
		{
			name:         "null UserInnerKeyValue",
			body:         `{"KeyValue":[{"Key":"custom","Value":{"Delimiter":"\n"}}],"UserInnerKeyValue":null}`,
			wantKeyValue: &[]KeyValueInfo{{Key: "custom", Value: Value{Delimiter: `\n`}}},
		},
		{
			name:                  "missing KeyValue",
			body:                  `{"UserInnerKeyValue":[]}`,
			wantUserInnerKeyValue: empty,
		},
		{
			name:         "missing UserInnerKeyValue",
			body:         `{"KeyValue":[]}`,
			wantKeyValue: empty,
		},
		{
			name:                  "empty arrays",
			body:                  `{"KeyValue":[],"UserInnerKeyValue":[]}`,
			wantKeyValue:          empty,
			wantUserInnerKeyValue: empty,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			client := NewClient(server.URL, "test-ak", "test-sk", "", "cn-beijing")
			response, err := client.DescribeIndex(&DescribeIndexRequest{TopicID: "test-topic"})
			require.NoError(t, err)
			require.NotNil(t, response)
			require.Equal(t, tt.wantKeyValue, response.KeyValue)
			require.Equal(t, tt.wantUserInnerKeyValue, response.UserInnerKeyValue)
		})
	}
}

type SDKIndexTestSuite struct {
	suite.Suite

	cli     Client
	project string
	topic   string
}

func (suite *SDKIndexTestSuite) SetupTest() {
	suite.cli = NewClientWithEnv()

	projectId, err := CreateProject("golang-sdk-create-project-"+uuid.New().String(), "test",
		os.Getenv("LOG_SERVICE_REGION"), suite.cli)
	suite.NoError(err)
	suite.project = projectId

	topicId, err := CreateTopic(projectId, "golang-sdk-create-topic-"+uuid.New().String(),
		"test", 1, 1, suite.cli)
	suite.NoError(err)
	suite.topic = topicId
}

func (suite *SDKIndexTestSuite) TearDownTest() {
	_, deleteTopicErr := suite.cli.DeleteTopic(&DeleteTopicRequest{TopicID: suite.topic})
	suite.NoError(deleteTopicErr)
	_, deleteProjectErr := suite.cli.DeleteProject(&DeleteProjectRequest{ProjectID: suite.project})
	suite.NoError(deleteProjectErr)
}

func (suite *SDKIndexTestSuite) validateError(err error, expectErr *Error) {
	sdkErr, ok := err.(*Error)

	if sdkErr == nil {
		suite.Nil(sdkErr)
		return
	}

	suite.Equal(true, ok)
	suite.Equal(expectErr.HTTPCode, sdkErr.HTTPCode)
	suite.Equal(expectErr.Code, sdkErr.Code)
	suite.Equal(expectErr.Message, sdkErr.Message)
}

func TestSDKIndexTestSuite(t *testing.T) {
	if !hasLogServiceEnv() {
		t.Skip()
	}
	suite.Run(t, new(SDKIndexTestSuite))
}

func (suite *SDKIndexTestSuite) TestCreateIndexNormally() {
	testcases := map[*CreateIndexRequest]*Error{
		{
			TopicID: suite.topic,
			FullText: &FullTextInfo{
				CaseSensitive:  false,
				IncludeChinese: false,
				Delimiter:      ",",
			},
			KeyValue: &[]KeyValueInfo{
				{
					Key: "test-key-1",
					Value: Value{
						ValueType:      "text",
						Delimiter:      ",",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
						AutoIndexFlag:  BoolPtr(false),
					},
				},
				{
					Key: "test-key-2",
					Value: Value{
						ValueType:      "long",
						Delimiter:      "",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
						AutoIndexFlag:  BoolPtr(false),
					},
				},
			},
			MaxTextLen:      Int32Ptr(2048),
			EnableAutoIndex: BoolPtr(true),
		}: nil,
		{
			TopicID: suite.topic,
			KeyValue: &[]KeyValueInfo{
				{
					Key: "test-key-1",
					Value: Value{
						ValueType:      "text",
						Delimiter:      ",",
						CaseSensitive:  true,
						IncludeChinese: false,
						SQLFlag:        false,
					},
				},
				{
					Key: "test-key-2",
					Value: Value{
						ValueType:      "long",
						Delimiter:      "",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        true,
					},
				},
			},
			UserInnerKeyValue: &[]KeyValueInfo{
				{
					Key: "__content__",
					Value: Value{
						ValueType:      "text",
						Delimiter:      ",:-/ ",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
					},
				},
			},
			MaxTextLen:      Int32Ptr(2048),
			EnableAutoIndex: BoolPtr(true),
		}: nil,
	}

	for req, expectedErr := range testcases {
		_, err := suite.cli.CreateIndex(req)
		suite.validateError(err, expectedErr)

		_, err = suite.cli.DeleteIndex(&DeleteIndexRequest{TopicID: suite.topic})
		suite.NoError(err)
	}
}

func (suite *SDKIndexTestSuite) TestCreateIndexAbnormally() {
	testcases := map[*CreateIndexRequest]*Error{
		{
			TopicID: suite.topic,
		}: {
			HTTPCode: http.StatusBadRequest,
			Code:     "InvalidIndexArgument",
			Message:  "At least one of full-text indexing and key-value indexing must be turned on",
		},
	}

	for req, expectedErr := range testcases {
		_, err := suite.cli.CreateIndex(req)
		suite.validateError(err, expectedErr)

		if err == nil {
			_, err = suite.cli.DeleteIndex(&DeleteIndexRequest{TopicID: suite.topic})
			suite.NoError(err)
		}
	}
}

func (suite *SDKIndexTestSuite) TestDeleteIndexAbnormally() {
	_, err := suite.cli.DeleteIndex(&DeleteIndexRequest{TopicID: suite.topic})
	expectedErr := &Error{
		HTTPCode: http.StatusNotFound,
		Code:     "IndexNotExists",
		Message:  "Index does not exist.",
	}
	suite.validateError(err, expectedErr)
}

func (suite *SDKIndexTestSuite) TestModifyIndexNormally() {
	createIndexReq := &CreateIndexRequest{
		TopicID: suite.topic,
		FullText: &FullTextInfo{
			CaseSensitive:  false,
			IncludeChinese: false,
			Delimiter:      ", ?",
		},
		KeyValue: nil,
	}
	_, err := suite.cli.CreateIndex(createIndexReq)
	suite.NoError(err)

	testcases := map[*ModifyIndexRequest]*DescribeIndexResponse{
		{
			TopicID: suite.topic,

			FullText: &FullTextInfo{
				CaseSensitive:  false,
				IncludeChinese: false,
				Delimiter:      ",",
			},
			KeyValue: &[]KeyValueInfo{
				{
					Key: "test-key-1",
					Value: Value{
						ValueType:      "text",
						Delimiter:      ",",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
						AutoIndexFlag:  BoolPtr(false),
					},
				},
				{
					Key: "test-key-2",
					Value: Value{
						ValueType:      "long",
						Delimiter:      "",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
						AutoIndexFlag:  BoolPtr(false),
					},
				},
				{
					Key: "test-key-3",
					Value: Value{
						ValueType:      "json",
						Delimiter:      "",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        true,
						IndexAll:       true,
						AutoIndexFlag:  BoolPtr(false),
					},
				},
			},
			MaxTextLen:      Int32Ptr(2048),
			EnableAutoIndex: BoolPtr(true),
		}: {
			TopicID: suite.topic,
			FullText: &FullTextInfo{
				CaseSensitive:  false,
				IncludeChinese: false,
				Delimiter:      ",",
			},
			KeyValue: &[]KeyValueInfo{
				{
					Key: "test-key-1",
					Value: Value{
						ValueType:      "text",
						Delimiter:      ",",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
						AutoIndexFlag:  BoolPtr(false),
					},
				},
				{
					Key: "test-key-2",
					Value: Value{
						ValueType:      "long",
						Delimiter:      "",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
						AutoIndexFlag:  BoolPtr(false),
					},
				},
				{
					Key: "test-key-3",
					Value: Value{
						ValueType:      "json",
						Delimiter:      "",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        true,
						IndexAll:       true,
						AutoIndexFlag:  BoolPtr(false),
					},
				},
			},
			MaxTextLen:      2048,
			EnableAutoIndex: true,
		},
	}

	for updateIndexReq, expectGetIndexResp := range testcases {
		_, err := suite.cli.ModifyIndex(updateIndexReq)
		suite.NoError(err)

		actualGetIndexResp, err := suite.cli.DescribeIndex(&DescribeIndexRequest{TopicID: suite.topic})
		suite.NoError(err)
		suite.Equal(expectGetIndexResp.TopicID, actualGetIndexResp.TopicID)
		suite.Equal(expectGetIndexResp.FullText, actualGetIndexResp.FullText)
		suite.Equal(expectGetIndexResp.KeyValue, actualGetIndexResp.KeyValue)
		// 验证新增字段
		suite.Equal(expectGetIndexResp.MaxTextLen, actualGetIndexResp.MaxTextLen)
		suite.Equal(expectGetIndexResp.EnableAutoIndex, actualGetIndexResp.EnableAutoIndex)
	}

	_, err = suite.cli.DeleteIndex(&DeleteIndexRequest{TopicID: suite.topic})
	suite.NoError(err)
}

func (suite *SDKIndexTestSuite) TestModifyIndexNewFields() {
	// 创建索引
	createIndexReq := &CreateIndexRequest{
		TopicID: suite.topic,
		FullText: &FullTextInfo{
			CaseSensitive:  false,
			IncludeChinese: false,
			Delimiter:      ", ?",
		},
		MaxTextLen:      Int32Ptr(1024),
		EnableAutoIndex: BoolPtr(false),
	}
	_, err := suite.cli.CreateIndex(createIndexReq)
	suite.NoError(err)

	// 验证创建时的字段值
	getIndexResp, err := suite.cli.DescribeIndex(&DescribeIndexRequest{TopicID: suite.topic})
	suite.NoError(err)
	suite.Equal(int32(1024), getIndexResp.MaxTextLen)
	suite.Equal(false, getIndexResp.EnableAutoIndex)

	// 修改索引，更新新字段
	modifyIndexReq := &ModifyIndexRequest{
		TopicID: suite.topic,
		FullText: &FullTextInfo{
			CaseSensitive:  false,
			IncludeChinese: false,
			Delimiter:      ",",
		},
		MaxTextLen:      Int32Ptr(2048),
		EnableAutoIndex: BoolPtr(true),
	}
	_, err = suite.cli.ModifyIndex(modifyIndexReq)
	suite.NoError(err)

	// 验证修改后的字段值
	getIndexResp, err = suite.cli.DescribeIndex(&DescribeIndexRequest{TopicID: suite.topic})
	suite.NoError(err)
	suite.Equal(int32(2048), getIndexResp.MaxTextLen)
	suite.Equal(true, getIndexResp.EnableAutoIndex)

	_, err = suite.cli.DeleteIndex(&DeleteIndexRequest{TopicID: suite.topic})
	suite.NoError(err)
}

func (suite *SDKIndexTestSuite) TestModifyIndexAbnormally() {
	createIndexReq := &CreateIndexRequest{
		TopicID: suite.topic,
		FullText: &FullTextInfo{
			CaseSensitive:  false,
			IncludeChinese: false,
			Delimiter:      ", ?",
		},
		KeyValue: nil,
	}
	_, err := suite.cli.CreateIndex(createIndexReq)
	suite.NoError(err)

	testcases := map[*ModifyIndexRequest]*Error{
		{
			TopicID: suite.topic,
		}: {
			HTTPCode: http.StatusBadRequest,
			Code:     "InvalidIndexArgument",
			Message:  "At least one of full-text indexing and key-value indexing must be turned on",
		},
	}

	for req, expectedErr := range testcases {
		_, err := suite.cli.ModifyIndex(req)
		suite.validateError(err, expectedErr)
	}

	_, err = suite.cli.DeleteIndex(&DeleteIndexRequest{TopicID: suite.topic})
	suite.NoError(err)
}

func (suite *SDKIndexTestSuite) TestDescribeIndexNormally() {
	testcases := map[*CreateIndexRequest]*DescribeIndexResponse{
		{
			TopicID: suite.topic,
			FullText: &FullTextInfo{
				CaseSensitive:  false,
				IncludeChinese: false,
				Delimiter:      ",",
			},
			KeyValue: &[]KeyValueInfo{
				{
					Key: "test-key-1",
					Value: Value{
						ValueType:      "text",
						Delimiter:      ",",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
					},
				},
				{
					Key: "test-key-2",
					Value: Value{
						ValueType:      "long",
						Delimiter:      "",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
					},
				},
			},
		}: {
			TopicID: suite.topic,
			FullText: &FullTextInfo{
				CaseSensitive:  false,
				IncludeChinese: false,
				Delimiter:      ",",
			},
			KeyValue: &[]KeyValueInfo{
				{
					Key: "test-key-1",
					Value: Value{
						ValueType:      "text",
						Delimiter:      ",",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
						AutoIndexFlag:  BoolPtr(false),
					},
				},
				{
					Key: "test-key-2",
					Value: Value{
						ValueType:      "long",
						Delimiter:      "",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
						AutoIndexFlag:  BoolPtr(false),
					},
				},
			},
		},
		{
			TopicID: suite.topic,
			UserInnerKeyValue: &[]KeyValueInfo{
				{
					Key: "__content__",
					Value: Value{
						ValueType:      "text",
						Delimiter:      ",:-/ ",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
					},
				},
			},
		}: {
			TopicID: suite.topic,
			UserInnerKeyValue: &[]KeyValueInfo{
				{
					Key: "__content__",
					Value: Value{
						ValueType:      "text",
						Delimiter:      ",:-/ ",
						CaseSensitive:  false,
						IncludeChinese: false,
						SQLFlag:        false,
						AutoIndexFlag:  BoolPtr(false),
					},
				},
			},
		},
	}

	for createIndexReq, expectGetIndexResp := range testcases {
		_, err := suite.cli.CreateIndex(createIndexReq)
		suite.NoError(err)

		actualGetIndexResp, err := suite.cli.DescribeIndex(&DescribeIndexRequest{TopicID: suite.topic})
		suite.NoError(err)
		suite.Equal(expectGetIndexResp.TopicID, actualGetIndexResp.TopicID)
		suite.Equal(expectGetIndexResp.FullText, actualGetIndexResp.FullText)
		if expectGetIndexResp.KeyValue != nil {
			suite.Equal(expectGetIndexResp.KeyValue, actualGetIndexResp.KeyValue)
		} else {
			suite.Equal(0, len(*actualGetIndexResp.KeyValue))
		}
		if expectGetIndexResp.UserInnerKeyValue != nil {
			suite.Equal(expectGetIndexResp.UserInnerKeyValue, actualGetIndexResp.UserInnerKeyValue)
		} else {
			suite.Equal(0, len(*actualGetIndexResp.UserInnerKeyValue))
		}
		// 验证新增字段
		suite.Equal(expectGetIndexResp.MaxTextLen, actualGetIndexResp.MaxTextLen)
		suite.Equal(expectGetIndexResp.EnableAutoIndex, actualGetIndexResp.EnableAutoIndex)

		_, err = suite.cli.DeleteIndex(&DeleteIndexRequest{TopicID: suite.topic})
		suite.NoError(err)
	}
}

func (suite *SDKIndexTestSuite) TestDescribeIndexAbnormally() {
	testcases := map[*DescribeIndexRequest]*Error{
		{
			TopicID: suite.topic,
		}: {
			HTTPCode: http.StatusNotFound,
			Code:     "IndexNotExists",
			Message:  "Index does not exist.",
		},
	}

	for req, expectedErr := range testcases {
		_, err := suite.cli.DescribeIndex(req)
		suite.validateError(err, expectedErr)
	}
}
