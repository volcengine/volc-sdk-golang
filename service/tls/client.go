package tls

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/go-kit/kit/log/level"
	"github.com/volcengine/volc-sdk-golang/base"
	"github.com/volcengine/volc-sdk-golang/internal/signbody"
	"github.com/volcengine/volc-sdk-golang/service/tls/innerlogger"
)

type gzipReadCloser struct {
	reader *gzip.Reader
	body   io.Closer
}

func (r *gzipReadCloser) Read(p []byte) (int, error) {
	return r.reader.Read(p)
}

func (r *gzipReadCloser) Close() error {
	err1 := r.reader.Close()
	err2 := r.body.Close()
	if err1 != nil {
		return err1
	}
	return err2
}

var (
	defaultHttpClient *http.Client

	defaultUserAgent = fmt.Sprintf("%s/%s", base.SDKName, base.SDKVersion)
)

func init() {
	defaultHttpClient = &http.Client{
		Timeout: time.Second * 60,
		Transport: &http.Transport{
			MaxIdleConns:        1000,
			MaxIdleConnsPerHost: 50,
			IdleConnTimeout:     10 * time.Second,
			DisableCompression:  true,
			DialContext: (&net.Dialer{
				Timeout:   10 * time.Second,
				KeepAlive: 10 * time.Second,
			}).DialContext,
		},
	}
}

type LsClient struct {
	Client          *http.Client
	Endpoint        string
	accessLock      *sync.RWMutex
	AccessKeyID     string
	AccessKeySecret string
	SecurityToken   string
	APIKey          string
	UserAgent       string
	RequestTimeOut  time.Duration
	Region          string
	APIVersion      string
	CustomUserAgent string

	retryPolicy atomic.Value
}

const (
	defaultRetryTimeout = 90 * time.Second
)

func NewClient(endpoint, accessKeyID, accessKeySecret, securityToken, region string) Client {
	return newClient(endpoint, accessKeyID, accessKeySecret, securityToken, region, "")
}

func NewClientWithAPIKey(endpoint, region, apiKey string, credentials ...string) Client {
	var accessKeyID, accessKeySecret, securityToken string
	if len(credentials) > 0 {
		accessKeyID = credentials[0]
	}
	if len(credentials) > 1 {
		accessKeySecret = credentials[1]
	}
	if len(credentials) > 2 {
		securityToken = credentials[2]
	}
	return newClient(endpoint, accessKeyID, accessKeySecret, securityToken, region, apiKey)
}

func newClient(endpoint, accessKeyID, accessKeySecret, securityToken, region, apiKey string) Client {
	apiVersion := APIVersion3
	client := &LsClient{
		// Shallow-copy the shared default client so per-instance SetTimeout
		// never mutates defaultHttpClient; Transport stays shared.
		Client:          cloneHttpClient(defaultHttpClient),
		Endpoint:        endpoint,
		accessLock:      &sync.RWMutex{},
		AccessKeyID:     accessKeyID,
		AccessKeySecret: accessKeySecret,
		SecurityToken:   securityToken,
		APIKey:          apiKey,
		Region:          region,
		APIVersion:      apiVersion,
	}
	client.retryPolicy.Store(DefaultRetryPolicy())
	return client
}

func (c *LsClient) SetAPIVersion(version string) {
	c.APIVersion = version
}

func (c *LsClient) SetCustomUserAgent(customUserAgent string) {
	c.CustomUserAgent = customUserAgent
}

// ResetAccessKeyToken reset client's access key token
func (c *LsClient) ResetAccessKeyToken(accessKeyID, accessKeySecret, securityToken string) {
	mu := c.accessMutex()
	mu.Lock()
	c.AccessKeyID = accessKeyID
	c.AccessKeySecret = accessKeySecret
	c.SecurityToken = securityToken
	mu.Unlock()
}

func (c *LsClient) SetAPIKey(apiKey string) {
	mu := c.accessMutex()
	mu.Lock()
	c.APIKey = apiKey
	mu.Unlock()
}

// cloneHttpClient returns a shallow copy of src. Transport (and other
// function/interface fields such as Jar and CheckRedirect) is shared on
// purpose: http.Transport is safe for concurrent use and owns the connection
// pool. Mutating the copy's fields therefore never affects src or other
// clients.
func cloneHttpClient(src *http.Client) *http.Client {
	if src == nil {
		src = defaultHttpClient
	}
	if src == nil {
		return &http.Client{}
	}
	copied := *src
	return &copied
}

// zeroValueAccessLock guards LsClient values built as &LsClient{} without an
// explicit accessLock. It is shared by all such zero-value clients; the pointer
// is never written back to c.accessLock.
var zeroValueAccessLock = &sync.RWMutex{}

// accessMutex returns the instance lock. A nil accessLock (manually constructed
// zero value) falls back to the package-level lock so those clients stay
// concurrent-safe without lazy pointer initialization.
func (c *LsClient) accessMutex() *sync.RWMutex {
	if c.accessLock != nil {
		return c.accessLock
	}
	return zeroValueAccessLock
}

// SetTimeout uses copy-on-write: it clones the current http.Client (sharing the
// Transport) and publishes the clone. A client injected via SetHttpClient is
// never mutated.
func (c *LsClient) SetTimeout(timeout time.Duration) {
	mu := c.accessMutex()
	mu.Lock()
	copied := cloneHttpClient(c.Client)
	copied.Timeout = timeout
	c.Client = copied
	mu.Unlock()
}

func (c *LsClient) GetHttpClient() *http.Client {
	mu := c.accessMutex()
	mu.RLock()
	defer mu.RUnlock()
	return c.Client
}

func (c *LsClient) SetHttpClient(client *http.Client) error {
	if client == nil {
		return errors.New("client can not be nil")
	}
	mu := c.accessMutex()
	mu.Lock()
	c.Client = client
	mu.Unlock()
	return nil
}

func (c *LsClient) SetRetryPolicy(policy RetryPolicy) {
	normalized := policy.Normalize()
	c.retryPolicy.Store(normalized)
}

func (c *LsClient) GetRetryPolicy() RetryPolicy {
	if policy, ok := c.retryPolicy.Load().(RetryPolicy); ok {
		return policy.Normalize()
	}
	return DefaultRetryPolicy()
}

func (c *LsClient) Request(method, uri string, params map[string]string, headers map[string]string, body []byte) (rsp *http.Response, e error) {
	if body != nil {
		copiedBody := make([]byte, len(body))
		copy(copiedBody, body)
		body = copiedBody
	}
	return c.requestWithContext(context.Background(), method, uri, params, headers, body, 4)
}

func (c *LsClient) requestWithContext(ctx context.Context, method, uri string, params map[string]string, headers map[string]string, body []byte, callerDepth int) (rsp *http.Response, e error) {
	defer func() {
		if e != nil {
			level.Error(innerlogger.DefaultLogger).Log(
				"sdk", GetCallerFuncName(callerDepth),
				"uri", fmt.Sprintf("%v", uri),
				"params", fmt.Sprintf("%+v", params),
				"headers", fmt.Sprintf("%+v", headers),
				"error", e,
			)
		}
		if innerlogger.DefaultLogger.GetLogLevel() <= innerlogger.LogLevelDebug {
			level.Debug(innerlogger.DefaultLogger).Log(
				"sdk", GetCallerFuncName(callerDepth),
				"uri", fmt.Sprintf("%v", uri),
				"params", fmt.Sprintf("%+v", params),
				"headers", fmt.Sprintf("%+v", headers),
				"body", requestBodyForDebugLog(uri, body),
				"error", e,
			)
		}
	}()

	var r *http.Response
	var iErr error
	var realUri string = uri

	// 检查是否正确配置了 Region/AK/SK/Endpoint
	{
		if len(c.Region) <= 0 {
			return nil, NewClientError(errors.New("Empty Region; 请在初始化时填入 Region"))
		}
		if len(c.Endpoint) <= 0 {
			return nil, NewClientError(errors.New("Empty Endpoint; 请在初始化时填入 Endpoint"))
		}
	}

	if len(params) != 0 {
		realUri = appendParam(uri, params)
	} else {
		realUri = uri
	}

	policy := c.GetRetryPolicy()
	// Retries run serially on this goroutine, so one digest cache is safe to reuse.
	var digest requestBodyDigest

	// 为当前请求创建独立的上下文，限定重试的最大耗时
	retryCtx, cancel := context.WithTimeout(ctx, policy.TotalTimeout)
	defer cancel()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if headers == nil {
		headers = make(map[string]string)
	}
	// Prepare headers once. Each attempt gets a fresh signature.
	c.prepareRequestHeaders(headers, body)
	attempts := 0
	retryOp := func() (bool, error) {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		attempts++
		// The response body remains open for the caller after the retry loop returns.
		r, iErr = c.realRequestWithDigest(ctx, method, realUri, headers, body, &digest)
		if iErr != nil {
			level.Error(innerlogger.DefaultLogger).Log("msg", "Request failed", "reason", iErr)
			// Gate requestBodyForDebugLog (which copies/redacts the body) on the
			// debug level before evaluating its arguments.
			if innerlogger.DefaultLogger.GetLogLevel() <= innerlogger.LogLevelDebug {
				level.Debug(innerlogger.DefaultLogger).Log("method", method, "uri", realUri, "headers", headers, "body", requestBodyForDebugLog(uri, body))
			}
		}
		if iErr == nil {
			return false, nil
		}
		need := needRetryError(iErr)
		if need {
			// 检查是否超过最大重试次数
			if policy.MaxAttempts <= 0 || attempts < policy.MaxAttempts {
				return true, iErr
			}
		}
		return false, iErr
	}
	// 使用 RetryWithConditionTicker + backoff.ExponentialBackOff
	exp := policy.ExponentialBackOff()

	retryErr := RetryWithConditionTicker(retryCtx, backoff.WithContext(exp, retryCtx), retryOp)

	if err := ctx.Err(); err != nil && (retryErr != nil || r == nil) {
		return nil, err
	}
	if retryErr != nil {
		return r, retryErr
	}
	return r, iErr
}

func requestBodyForDebugLog(uri string, body []byte) string {
	if i := strings.IndexByte(uri, '?'); i >= 0 {
		uri = uri[:i]
	}
	switch uri {
	case PathCreateImportTask, PathModifyImportTask:
		return ""
	default:
		return string(body)
	}
}

func (c *LsClient) assembleHeader(request CommonRequest, headers map[string]string) map[string]string {
	newHeaders := map[string]string{}
	for key, value := range request.Headers {
		newHeaders[key] = value
	}
	for key, value := range headers {
		newHeaders[key] = value
	}
	return newHeaders
}

func (c *LsClient) assembleMultiTopicHeaders(request CommonRequest, headers map[string]string, multiTopic bool) map[string]string {
	if multiTopic {
		headers[IsMultiTopicSearch] = "true"
	}
	merged := c.assembleHeader(request, headers)
	// Send a single value for each header set by the SDK, regardless of the caller's casing.
	for name := range request.Headers {
		for sdkName := range headers {
			if name != sdkName && strings.EqualFold(name, sdkName) {
				delete(merged, name)
				break
			}
		}
	}
	return merged
}

func appendParam(originalURL string, params map[string]string) string {
	if len(params) == 0 {
		return originalURL
	}
	values := make(url.Values, len(params))
	for key, value := range params {
		values.Set(key, value)
	}
	return originalURL + "?" + values.Encode()
}

type requestBodyDigest struct {
	sha256Hex string
}

func (d *requestBodyDigest) sha256(body []byte) string {
	if d.sha256Hex == "" {
		sum := sha256.Sum256(body)
		d.sha256Hex = hex.EncodeToString(sum[:])
	}
	return d.sha256Hex
}

// prepareRequestHeaders applies SDK default headers and the body checksum.
func (c *LsClient) prepareRequestHeaders(headers map[string]string, body []byte) {
	if len(c.CustomUserAgent) == 0 {
		headers[AgentHeader] = defaultUserAgent
	} else {
		headers[AgentHeader] = c.CustomUserAgent
	}

	// 如果header没有配置api version，增加默认的api version 0.3.0
	if _, ok := headers[HeaderAPIVersion]; !ok {
		headers[HeaderAPIVersion] = c.APIVersion
	}

	// The service compares Content-MD5 as uppercase hexadecimal when present.
	if body != nil {
		bodyMD5 := fmt.Sprintf("%X", md5.Sum(body))
		headers[ContentMd5Header] = bodyMD5
	}
}

func (c *LsClient) realRequestWithDigest(ctx context.Context, method, uri string, headers map[string]string, body []byte, digest *requestBodyDigest) (*http.Response, error) {
	urlStr := fmt.Sprintf("%s%s", c.Endpoint, uri)
	req, err := http.NewRequestWithContext(ctx, method, urlStr, bytes.NewReader(body))
	if err != nil {
		return nil, NewClientError(err)
	}

	for k, v := range headers {
		req.Header.Add(k, v)
	}

	mu := c.accessMutex()
	mu.RLock()
	accessKeyID := c.AccessKeyID
	accessKeySecret := c.AccessKeySecret
	securityToken := c.SecurityToken
	apiKey := c.APIKey
	httpClient := c.Client
	mu.RUnlock()
	if httpClient == nil {
		// Keep &LsClient{} usable; the default client carries the default policy.
		httpClient = defaultHttpClient
	}

	if apiKey != "" && isAnonymousAction(uri) {
		req.Header.Set(AnonymousIdentityHeader, apiKey)
		req.Header.Del("Authorization")
		req.Header.Del("X-Security-Token")
	} else {
		if accessKeyID == "" || accessKeySecret == "" {
			return nil, NewClientError(errors.New("Missing AK/SK credentials; anonymous API key is only supported for PutLogs"))
		}
		credential := base.Credentials{
			AccessKeyID:     accessKeyID,
			SecretAccessKey: accessKeySecret,
			Region:          c.Region,
			Service:         ServiceName,
			SessionToken:    securityToken,
		}
		bodyHash := digest.sha256(body)
		req.Body = signbody.New(req.Body, bodyHash)
		req = credential.Sign(req)
	}

	// Get ready to do request. The client snapshot was taken under the lock
	// above; Do is a network call and must never hold accessLock.
	resp, err := httpClient.Do(req)
	if err != nil {
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		return nil, err
	}
	if resp.Header.Get("Content-Encoding") == CompressGz {
		rawBody := resp.Body
		resp.Body, err = gzip.NewReader(rawBody)
		if err != nil {
			_ = rawBody.Close()
			return nil, err
		}
		resp.Body = &gzipReadCloser{
			reader: resp.Body.(*gzip.Reader),
			body:   rawBody,
		}
	}
	if resp.StatusCode != http.StatusOK {
		err := &Error{}
		err.HTTPCode = (int32)(resp.StatusCode)
		defer resp.Body.Close()
		buf, ioErr := ioutil.ReadAll(resp.Body)
		if ioErr != nil {
			return nil, NewBadResponseError(ioErr.Error(), resp.Header, resp.StatusCode)
		}
		if jErr := json.Unmarshal(buf, err); jErr != nil {
			return nil, NewBadResponseError(string(buf), resp.Header, resp.StatusCode)
		}
		err.RequestID = resp.Header.Get(RequestIDHeader)
		return nil, err
	}

	return resp, nil
}

func isAnonymousAction(uri string) bool {
	path := uri
	if idx := strings.Index(path, "?"); idx >= 0 {
		path = path[:idx]
	}
	return path == PathPutLogs
}

func (c *LsClient) Close() error {
	return nil
}

func (c *LsClient) String() string {
	return c.Endpoint + " " + c.Region
}

func (c *LsClient) DescribeScheduleSqlTasks(request *DescribeScheduleSqlTasksRequest) (*DescribeScheduleSqlTasksResponse, error) {
	if err := request.CheckValidation(); err != nil {
		return nil, NewClientError(err)
	}

	reqHeaders := map[string]string{
		"Content-Type": "application/json",
	}

	params := make(map[string]string)
	if request.ProjectId != nil {
		params["ProjectId"] = *request.ProjectId
	}
	if request.ProjectName != nil {
		params["ProjectName"] = *request.ProjectName
	}
	if request.IamProjectName != nil {
		params["IamProjectName"] = *request.IamProjectName
	}
	if request.TopicId != nil {
		params["TopicId"] = *request.TopicId
	}
	if request.SourceTopicName != nil {
		params["SourceTopicName"] = *request.SourceTopicName
	}
	if request.TaskId != nil {
		params["TaskId"] = *request.TaskId
	}
	if request.TaskName != nil {
		params["TaskName"] = *request.TaskName
	}
	if request.Status != nil {
		params["Status"] = *request.Status
	}
	if request.PageNumber != nil {
		params["PageNumber"] = strconv.Itoa(*request.PageNumber)
	}
	if request.PageSize != nil {
		params["PageSize"] = strconv.Itoa(*request.PageSize)
	}

	body := map[string]string{}
	bytesBody, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	rawResponse, err := c.Request(http.MethodGet, PathDescribeScheduleSqlTasks, params, c.assembleHeader(request.CommonRequest, reqHeaders), bytesBody)
	if err != nil {
		return nil, err
	}
	if rawResponse == nil {
		return nil, fmt.Errorf("raw response is nil")
	}
	defer rawResponse.Body.Close()

	responseBody, err := ioutil.ReadAll(rawResponse.Body)
	if err != nil {
		return nil, err
	}

	var response = &DescribeScheduleSqlTasksResponse{}
	response.FillRequestId(rawResponse)

	if err := json.Unmarshal(responseBody, response); err != nil {
		return nil, err
	}

	return response, nil
}
