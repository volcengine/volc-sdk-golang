package tls

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPublicMultiTopicRequestWire(t *testing.T) {
	const topicID = "22222222-2222-4222-8222-222222222222"
	regionTopics := []*RegionTopic{
		{Region: "cn-beijing", Topic: topicID},
		{Region: "cn-shanghai", Topic: "33333333-3333-4333-8333-333333333333"},
	}
	for _, endpoint := range []struct {
		name, path, version string
		search              func(*LsClient, *SearchLogsRequest) (*SearchLogsResponse, error)
	}{
		{"SearchLogs", PathSearchLogs, APIVersion2, (*LsClient).SearchLogs},
		{"SearchLogsV2", PathSearchLogs, APIVersion3, (*LsClient).SearchLogsV2},
		{"DescribeHistogramV1", PathDescribeHistogramV1, APIVersion3, nil},
	} {
		for _, tc := range []struct {
			name, topic string
			regions     []*RegionTopic
			headers     map[string]string
			wantFlags   []string
		}{
			{name: "region topics only", regions: regionTopics, wantFlags: []string{"true"}},
			{name: "explicit flag and region topics only", regions: regionTopics,
				headers: map[string]string{IsMultiTopicSearch: "true"}, wantFlags: []string{"true"}},
			{name: "colliding flag variants", topic: topicID, regions: regionTopics,
				headers: map[string]string{IsMultiTopicSearch: "false", strings.ToLower(IsMultiTopicSearch): "0"}, wantFlags: []string{"true"}},
			{name: "single topic", topic: topicID, regions: []*RegionTopic{}},
			{name: "single topic with explicit flag", topic: topicID,
				headers: map[string]string{strings.ToLower(IsMultiTopicSearch): "false"}, wantFlags: []string{"false"}},
			{name: "missing topic"},
		} {
			t.Run(endpoint.name+"/"+tc.name, func(t *testing.T) {
				var calls int
				c := alignClient(t, func(r *http.Request) {
					calls++
					require.Equal(t, http.MethodPost, r.Method)
					require.Equal(t, endpoint.path, r.URL.Path)
					require.Equal(t, endpoint.version, r.Header.Get(HeaderAPIVersion))
					require.Equal(t, tc.wantFlags, r.Header.Values(IsMultiTopicSearch))
					var body struct {
						TopicID      *string        `json:"TopicId"`
						RegionTopics []*RegionTopic `json:"RegionTopics"`
					}
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					if tc.topic == "" {
						require.Nil(t, body.TopicID)
					} else {
						require.Equal(t, &tc.topic, body.TopicID)
					}
					if len(tc.regions) == 0 {
						require.Empty(t, body.RegionTopics)
					} else {
						require.Equal(t, tc.regions, body.RegionTopics)
					}
				}, `{}`)
				common := CommonRequest{Headers: tc.headers}
				var err error
				if endpoint.search == nil {
					_, err = c.DescribeHistogramV1(&DescribeHistogramV1Request{CommonRequest: common,
						TopicID: tc.topic, RegionTopics: tc.regions, Query: "*", StartTime: 1700000000000, EndTime: 1700003600000})
				} else {
					_, err = endpoint.search(c, &SearchLogsRequest{CommonRequest: common, TopicID: tc.topic,
						RegionTopics: tc.regions, Query: "*", StartTime: 1700000000000, EndTime: 1700003600000})
				}
				if tc.topic == "" && len(tc.regions) == 0 {
					require.Error(t, err)
					require.Contains(t, err.Error(), "empty TopicID")
					require.Zero(t, calls)
					return
				}
				require.NoError(t, err)
				require.Equal(t, 1, calls)
				if tc.name == "colliding flag variants" {
					require.Equal(t, "false", tc.headers[IsMultiTopicSearch])
					require.Equal(t, "0", tc.headers[strings.ToLower(IsMultiTopicSearch)])
				}
			})
		}
	}
}

func TestPublicSearchPreservesTopicErrors(t *testing.T) {
	const first = "22222222-2222-4222-8222-222222222222"
	const second = "33333333-3333-4333-8333-333333333333"
	const result = `{"ResultStatus":"complete","Count":1,"Limit":1,"Logs":[{"message":"ok"}],"AnalysisResult":null,"Errors":[{"TopicId":"` + second + `","ErrorMsg":"remote timeout"}]}`
	for _, endpoint := range []struct {
		name   string
		search func(*LsClient, *SearchLogsRequest) (*SearchLogsResponse, error)
	}{
		{"SearchLogs", (*LsClient).SearchLogs},
		{"SearchLogsV2", (*LsClient).SearchLogsV2},
	} {
		t.Run(endpoint.name, func(t *testing.T) {
			c := alignClient(t, func(r *http.Request) {
				require.Equal(t, []string{"true"}, r.Header.Values(IsMultiTopicSearch))
			}, result)
			resp, err := endpoint.search(c, &SearchLogsRequest{
				CommonRequest: CommonRequest{Headers: map[string]string{IsMultiTopicSearch: "true"}},
				TopicID:       first, Query: "*", Limit: 1, StartTime: 1700000000000, EndTime: 1700003600000,
				RegionTopics: []*RegionTopic{{Region: "cn-beijing", Topic: first}, {Region: "cn-shanghai", Topic: second}},
			})
			require.NoError(t, err)
			require.Equal(t, "complete", resp.Status)
			require.Equal(t, []map[string]interface{}{{"message": "ok"}}, resp.Logs)
			require.Nil(t, resp.AnalysisResult)
			require.Equal(t, []SearchLogError{{TopicID: second, ErrorMsg: "remote timeout"}}, resp.Errors)
		})
	}
}

func TestPublicDescribeTopicsCrossRegionWire(t *testing.T) {
	const cursor = "topic,2022-07-08 11:46:20"
	for _, tc := range []struct {
		name      string
		request   DescribeTopicsRequest
		wantFlags []string
	}{
		{name: "ordinary pagination", request: DescribeTopicsRequest{ProjectID: "project", PageNumber: 2}},
		{name: "region", request: DescribeTopicsRequest{Region: "cn-beijing,cn-shanghai"}, wantFlags: []string{"true"}},
		{name: "cursor", request: DescribeTopicsRequest{Cursor: cursor}, wantFlags: []string{"true"}},
		{name: "colliding flag variants", request: DescribeTopicsRequest{Region: "cn-shanghai", Cursor: cursor,
			CommonRequest: CommonRequest{Headers: map[string]string{IsMultiTopicSearch: "false", strings.ToLower(IsMultiTopicSearch): "0"}}},
			wantFlags: []string{"true"}},
		{name: "explicit flag", request: DescribeTopicsRequest{CommonRequest: CommonRequest{
			Headers: map[string]string{strings.ToLower(IsMultiTopicSearch): "true"}}}, wantFlags: []string{"true"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := alignClient(t, func(r *http.Request) {
				require.Equal(t, http.MethodGet, r.Method)
				require.Equal(t, PathDescribeTopics, r.URL.Path)
				require.Equal(t, tc.wantFlags, r.Header.Values(IsMultiTopicSearch))
				query := r.URL.Query()
				require.Equal(t, tc.request.Region, query.Get("Region"))
				require.Equal(t, tc.request.Cursor, query.Get("Cursor"))
				require.Equal(t, tc.request.ProjectID, query.Get("ProjectId"))
				if tc.request.PageNumber != 0 {
					require.Equal(t, "2", query.Get("PageNumber"))
				}
			}, `{"Topics":[]}`)
			_, err := c.DescribeTopics(&tc.request)
			require.NoError(t, err)
		})
	}
}
