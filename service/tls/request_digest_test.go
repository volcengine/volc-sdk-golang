package tls

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/ioutil"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

type portDigestCall struct {
	body          []byte
	contentMD5    string
	sha256        string
	authorization string
	securityToken string
	anonymous     string
}

func portDigestResponse(statusCode int) *http.Response {
	header := make(http.Header)
	header.Set(RequestIDHeader, "port-request-id")
	return &http.Response{StatusCode: statusCode, Header: header, Body: ioutil.NopCloser(strings.NewReader(`{}`))}
}

func portDigestClient(t *testing.T, rt http.RoundTripper) *LsClient {
	t.Helper()
	client := NewClient("http://port-digest.invalid", "port-ak-1", "port-sk-1", "port-token-1", "cn-beijing").(*LsClient)
	require.NoError(t, client.SetHttpClient(&http.Client{Transport: rt}))
	client.SetRetryPolicy(RetryPolicy{TotalTimeout: RetryPolicyTotalTimeoutMin, InitialInterval: RetryPolicyInitialIntervalMin, MaxInterval: RetryPolicyMaxIntervalMin, Multiplier: 1.0, RandomizationFactor: RetryPolicyRandomizationMin, MaxAttempts: 3})
	return client
}

func portReadCall(t *testing.T, req *http.Request) portDigestCall {
	t.Helper()
	body, err := ioutil.ReadAll(req.Body)
	require.NoError(t, err)
	return portDigestCall{body: body, contentMD5: req.Header.Get(ContentMd5Header), sha256: req.Header.Get("X-Content-Sha256"), authorization: req.Header.Get("Authorization"), securityToken: req.Header.Get("X-Security-Token"), anonymous: req.Header.Get(AnonymousIdentityHeader)}
}

func portDigestHex(body []byte) (string, string) {
	md5Sum, shaSum := md5.Sum(body), sha256.Sum256(body)
	return fmt.Sprintf("%X", md5Sum), hex.EncodeToString(shaSum[:])
}

func TestPortPutLogsRetryReplayAndCredentialRotation(t *testing.T) {
	logBody := &pb.LogGroupList{LogGroups: []*pb.LogGroup{{Logs: []*pb.Log{{Time: 1700000000000, Contents: []*pb.LogContent{{Key: "message", Value: "port-digest"}}}}}}}
	wantBody, _, err := GetPutLogsBody(CompressNone, logBody)
	require.NoError(t, err)
	wantMD5, wantSHA := portDigestHex(wantBody)

	var client *LsClient
	var calls []portDigestCall
	rt := rtFunc(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, portReadCall(t, req))
		if len(calls) == 1 {
			client.ResetAccessKeyToken("port-ak-2", "port-sk-2", "port-token-2")
		}
		if len(calls) < 3 {
			return portDigestResponse(http.StatusTooManyRequests), nil
		}
		return portDigestResponse(http.StatusOK), nil
	})
	client = portDigestClient(t, rt)

	response, err := client.PutLogs(&PutLogsRequest{TopicID: "port-topic", CompressType: CompressNone, LogBody: logBody})
	require.NoError(t, err)
	require.Equal(t, "port-request-id", response.RequestID)
	require.Len(t, calls, 3)

	wantKeys := []string{"port-ak-1", "port-ak-2", "port-ak-2"}
	wantTokens := []string{"port-token-1", "port-token-2", "port-token-2"}
	for i, call := range calls {
		require.True(t, bytes.Equal(call.body, wantBody), "attempt %d body not replayed", i+1)
		require.Equal(t, wantMD5, call.contentMD5, "attempt %d content-md5", i+1)
		require.Equal(t, wantSHA, call.sha256, "attempt %d sha256", i+1)
		require.True(t, strings.Contains(call.authorization, "Credential="+wantKeys[i]+"/"), "attempt %d credential not rotated", i+1)
		require.True(t, call.securityToken == wantTokens[i], "attempt %d token not rotated", i+1)
	}
}

func TestPortAPIKeyPutLogsSkipsSignatureAndSHA(t *testing.T) {
	logBody := &pb.LogGroupList{LogGroups: []*pb.LogGroup{{Logs: []*pb.Log{{Time: 1700000000000, Contents: []*pb.LogContent{{Key: "k", Value: "v"}}}}}}}
	var call portDigestCall
	client := NewClient("http://port-api-key.invalid", "", "", "", "cn-beijing").(*LsClient)
	client.SetAPIKey("port-api-key")
	require.NoError(t, client.SetHttpClient(&http.Client{Transport: rtFunc(func(req *http.Request) (*http.Response, error) {
		call = portReadCall(t, req)
		return portDigestResponse(http.StatusOK), nil
	})}))

	response, err := client.PutLogs(&PutLogsRequest{TopicID: "port-topic", CompressType: CompressNone, LogBody: logBody})
	require.NoError(t, err)
	require.Equal(t, "port-request-id", response.RequestID)

	require.Equal(t, "port-api-key", call.anonymous)
	require.True(t, call.authorization == "", "APIKey request must not be signed")
	require.True(t, call.securityToken == "", "APIKey request must not carry token")
	require.True(t, call.sha256 == "", "APIKey request must not carry sha256")
	require.NotEmpty(t, call.contentMD5, "APIKey PutLogs should still send Content-MD5")
}

func TestPortRealRequestNilAndEmptyBodyDigests(t *testing.T) {
	emptySHA := fmt.Sprintf("%x", sha256.Sum256(nil))
	emptyMD5 := fmt.Sprintf("%X", md5.Sum(nil))
	for _, tc := range []struct {
		name    string
		body    []byte
		wantMD5 bool
	}{
		{name: "nil", body: nil, wantMD5: false},
		{name: "empty", body: []byte{}, wantMD5: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var call portDigestCall
			client := portDigestClient(t, rtFunc(func(req *http.Request) (*http.Response, error) {
				call = portReadCall(t, req)
				require.NotNil(t, req.GetBody)
				replay, err := req.GetBody()
				require.NoError(t, err)
				replayed, err := ioutil.ReadAll(replay)
				require.NoError(t, err)
				require.NoError(t, replay.Close())
				require.Empty(t, replayed)
				return portDigestResponse(http.StatusOK), nil
			}))

			response, err := client.realRequest(context.Background(), http.MethodPost, PathPutLogs, map[string]string{}, tc.body)
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())

			require.Empty(t, call.body)
			require.Equal(t, emptySHA, call.sha256)
			if tc.wantMD5 {
				require.Equal(t, emptyMD5, call.contentMD5)
			} else {
				require.True(t, call.contentMD5 == "", "nil body must omit Content-MD5")
			}
		})
	}
}

func TestPortWebTracksDigestAndSignature(t *testing.T) {
	request := &WebTracksRequest{TopicID: "port-topic", ProjectID: "port-project", CompressType: CompressNone, Logs: []map[string]string{{"message": "web-tracks"}}}
	wantBody, _, err := GetWebTracksBody(CompressNone, request)
	require.NoError(t, err)
	wantMD5, wantSHA := portDigestHex(wantBody)

	var calls []portDigestCall
	client := portDigestClient(t, rtFunc(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, portReadCall(t, req))
		return portDigestResponse(http.StatusOK), nil
	}))

	response, err := client.WebTracks(request)
	require.NoError(t, err)
	require.Equal(t, "port-request-id", response.RequestID)
	require.Len(t, calls, 1)

	call := calls[0]
	require.True(t, bytes.Equal(call.body, wantBody))
	require.Equal(t, wantMD5, call.contentMD5)
	require.Equal(t, wantSHA, call.sha256)
	require.True(t, call.authorization != "")
	require.True(t, call.securityToken == "port-token-1")
}

func TestPortPublicRequestBodyIndependentAfterReturn(t *testing.T) {
	original := bytes.Repeat([]byte("port-caller-body-"), 64)
	caller := append([]byte(nil), original...)

	var request *http.Request
	client := portDigestClient(t, rtFunc(func(req *http.Request) (*http.Response, error) {
		request = req
		return portDigestResponse(http.StatusOK), nil
	}))

	response, err := client.Request(http.MethodPost, PathPutLogs, nil, map[string]string{}, caller)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())

	for i := range caller {
		caller[i] ^= 0xff
	}

	require.NotNil(t, request.GetBody)
	replay, err := request.GetBody()
	require.NoError(t, err)
	replayed, err := ioutil.ReadAll(replay)
	require.NoError(t, err)
	require.NoError(t, replay.Close())
	require.True(t, bytes.Equal(replayed, original), "GetBody must not reflect caller mutation")

	sent, err := ioutil.ReadAll(request.Body)
	require.NoError(t, err)
	require.True(t, bytes.Equal(sent, original), "request Body must not reflect caller mutation")
}
