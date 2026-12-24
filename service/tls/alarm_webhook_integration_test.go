package tls

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

func TestWebhookIntegrationWireTypes(t *testing.T) {
	for _, tc := range []struct{ input, wire string }{
		{WebhookTypeGeneralWebhook, "custom"}, {"custom", "custom"},
		{WebhookTypeLark, "lark"}, {"lark", "lark"},
		{WebhookTypeDingTalk, "dingtalk"}, {"dingtalk", "dingtalk"},
		{WebhookTypeWeChat, "wechat"}, {"wechat", "wechat"},
		{"future-type", "future-type"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			create := &CreateAlarmWebhookIntegrationRequest{
				WebhookName: "sample-hook", WebhookUrl: "https://example.test/hook", WebhookType: tc.input,
			}
			modify := &ModifyAlarmWebhookIntegrationReq{
				WebhookID: "00000000-0000-4000-8000-000000000001", WebhookName: create.WebhookName,
				WebhookUrl: create.WebhookUrl, WebhookType: tc.input,
			}
			if tc.wire == "custom" {
				post, put, key, value := "POST", "PUT", "x-custom", "sample"
				create.WebhookMethod, modify.WebhookMethod = &post, &put
				modify.WebhookHeaders = []GeneralWebhookHeaderKV{{Key: &key, Value: &value}}
				create.WebhookHeaders = &modify.WebhookHeaders
			}
			filter := tc.input
			var paths []string
			client := alignClient(t, func(r *http.Request) {
				paths = append(paths, r.Method+" "+r.URL.Path)
				require.NotEmpty(t, r.Header.Get("Authorization"))
				if r.Method == http.MethodGet {
					require.Equal(t, tc.wire, r.URL.Query().Get("WebhookType"))
					return
				}
				var body map[string]interface{}
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				require.Equal(t, tc.wire, body["WebhookType"])
				if tc.wire == "custom" {
					require.Equal(t, r.Method, body["WebhookMethod"])
					require.Equal(t, []interface{}{map[string]interface{}{"key": "x-custom", "value": "sample"}}, body["WebhookHeaders"])
				} else {
					require.NotContains(t, body, "WebhookHeaders")
					require.NotContains(t, body, "WebhookMethod")
				}
			}, `{}`)
			_, err := client.CreateAlarmWebhookIntegration(create)
			require.NoError(t, err)
			_, err = client.ModifyAlarmWebhookIntegration(modify)
			require.NoError(t, err)
			_, err = client.DescribeAlarmWebhookIntegrations(&DescribeAlarmWebhookIntegrationsRequest{WebhookType: &filter})
			require.NoError(t, err)
			require.Equal(t, []string{
				"POST /CreateAlarmWebhookIntegration",
				"PUT /ModifyAlarmWebhookIntegration",
				"GET /DescribeAlarmWebhookIntegrations",
			}, paths)
			require.Equal(t, tc.input, create.WebhookType)
			require.Equal(t, tc.input, modify.WebhookType)
			require.Equal(t, tc.input, filter)
		})
	}
}

func TestWebhookIntegrationTypeScope(t *testing.T) {
	client := alignClient(t, func(r *http.Request) {
		require.NotContains(t, r.URL.Query(), "WebhookType")
	}, `{"WebhookIntegrations":[{"WebhookType":"custom"}]}`)
	result, err := client.DescribeAlarmWebhookIntegrations(&DescribeAlarmWebhookIntegrationsRequest{})
	require.NoError(t, err)
	require.Len(t, result.WebhookIntegrations, 1)
	require.Equal(t, "custom", result.WebhookIntegrations[0].WebhookType)

	receiver := Receiver{ReceiverChannels: []ReceiverChannel{
		WebhookTypeGeneralWebhook, WebhookTypeLark, WebhookTypeDingTalk, WebhookTypeWeChat,
	}}
	raw, err := json.Marshal(receiver)
	require.NoError(t, err)
	var got struct{ ReceiverChannels []string }
	require.NoError(t, json.Unmarshal(raw, &got))
	require.Equal(t, []string{"GeneralWebhook", "Lark", "DingTalk", "WeChat"}, got.ReceiverChannels)
}

func TestCustomWebhookRejectedBeforeTransport(t *testing.T) {
	post, get, empty, key, value := "POST", "GET", "", "x-custom", "sample"
	valid := GeneralWebhookHeaderKV{Key: &key, Value: &value}
	for _, tc := range []struct {
		name    string
		method  *string
		headers []GeneralWebhookHeaderKV
	}{
		{"missing-method", nil, []GeneralWebhookHeaderKV{valid}},
		{"unsupported-method", &get, []GeneralWebhookHeaderKV{valid}},
		{"missing-headers", &post, nil},
		{"empty-headers", &post, []GeneralWebhookHeaderKV{}},
		{"missing-key", &post, []GeneralWebhookHeaderKV{{Value: &value}}},
		{"empty-key", &post, []GeneralWebhookHeaderKV{{Key: &empty, Value: &value}}},
		{"missing-value", &post, []GeneralWebhookHeaderKV{{Key: &key}}},
		{"empty-second-value", &post, []GeneralWebhookHeaderKV{valid, {Key: &key, Value: &empty}}},
	} {
		for _, typ := range []string{"custom", WebhookTypeGeneralWebhook} {
			t.Run(typ+"/"+tc.name, func(t *testing.T) {
				client := alignClient(t, func(*http.Request) { t.Fatal("invalid webhook reached transport") }, `{}`)
				create := &CreateAlarmWebhookIntegrationRequest{
					WebhookName: "sample-hook", WebhookUrl: "https://example.test/hook", WebhookType: typ, WebhookMethod: tc.method,
				}
				if tc.headers != nil {
					create.WebhookHeaders = &tc.headers
				}
				_, err := client.CreateAlarmWebhookIntegration(create)
				require.Error(t, err)
				_, err = client.ModifyAlarmWebhookIntegration(&ModifyAlarmWebhookIntegrationReq{
					WebhookID: "00000000-0000-4000-8000-000000000001", WebhookName: create.WebhookName,
					WebhookUrl: create.WebhookUrl, WebhookType: typ, WebhookMethod: tc.method, WebhookHeaders: tc.headers,
				})
				require.Error(t, err)
			})
		}
	}
}

type SDKAlarmWebhookIntegrationTestSuite struct {
	suite.Suite
	cli Client
}

func TestSDKAlarmWebhookIntegrationTestSuite(t *testing.T) {
	if !hasLogServiceEnv() {
		t.Skip()
	}
	suite.Run(t, new(SDKAlarmWebhookIntegrationTestSuite))
}

func (suite *SDKAlarmWebhookIntegrationTestSuite) SetupTest() {
	suite.cli = NewClientWithEnv()
}

func (suite *SDKAlarmWebhookIntegrationTestSuite) TestDescribeAlarmWebhookIntegrations() {
	resp, err := suite.cli.DescribeAlarmWebhookIntegrations(&DescribeAlarmWebhookIntegrationsRequest{
		PageNumber: 1,
		PageSize:   20,
	})
	suite.NoError(err)
	suite.GreaterOrEqual(resp.Total, 0)
}
