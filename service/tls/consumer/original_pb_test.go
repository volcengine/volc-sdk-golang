package consumer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/gogo/protobuf/proto"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/volcengine/volc-sdk-golang/service/tls"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
	"google.golang.org/protobuf/encoding/protowire"
)

type originalPBTransport func(*http.Request) (*http.Response, error)

func (f originalPBTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newOriginalPBConsumer(t *testing.T, transport originalPBTransport, consume func(string, int, *pb.LogGroupList)) *consumer {
	t.Helper()
	cfg := GetDefaultConsumerConfig()
	cfg.Endpoint = "http://example.com"
	cfg.Region = "cn-beijing"
	cfg.AccessKeyID = "test-ak"
	cfg.AccessKeySecret = uuid.New().String()
	cfg.ProjectID = "project"
	cfg.TopicIDList = []string{"topic"}
	cfg.ConsumerGroupName = "group"
	cfg.ConsumerName = "consumer"
	cfg.CompressType = tls.CompressNone
	cfg.Original = true
	cfg.MaxFetchLogGroupCount = 13
	instance, err := NewConsumer(context.Background(), cfg, consume)
	require.NoError(t, err)
	c := instance.(*consumer)
	require.NoError(t, c.client.SetHttpClient(&http.Client{Transport: transport}))
	c.client.SetRetryPolicy(tls.RetryPolicy{MaxAttempts: 1})
	return c
}

func marshalOriginalPBFixture(t *testing.T, m proto.Message) []byte {
	t.Helper()
	body, err := proto.Marshal(m)
	require.NoError(t, err)
	return body
}

func originalPBData(t *testing.T, source string) []byte {
	t.Helper()
	return marshalOriginalPBFixture(t, &pb.LogGroupList{LogGroups: []*pb.LogGroup{
		{Source: source, Logs: []*pb.Log{{Time: 1}}},
	}})
}

func originalPBPacket(t *testing.T, packages ...*pb.RawLogGroupList) []byte {
	t.Helper()
	return marshalOriginalPBFixture(t, &pb.RawLogGroupListList{RawLogGroupLists: packages})
}

func originalPBResponse(req *http.Request, status int, count int, cursor, requestID string, original bool, body []byte) *http.Response {
	headers := make(http.Header)
	headers.Set("x-tls-count", strconv.Itoa(count))
	headers.Set("x-tls-cursor", cursor)
	headers.Set("x-tls-original", strconv.FormatBool(original))
	headers.Set("x-tls-bodyrawsize", strconv.Itoa(len(body)))
	headers.Set("x-tls-log-data-type", "PB")
	headers.Set(tls.RequestIDHeader, requestID)
	return &http.Response{StatusCode: status, Header: headers, Body: ioutil.NopCloser(bytes.NewReader(body)), Request: req}
}

func TestOriginalPBPartialResponseIsError(t *testing.T) {
	first := &pb.RawLogGroupList{Data: originalPBData(t, "first"), CompressType: "NONE", Cursor: "start"}
	last := &pb.RawLogGroupList{Data: originalPBData(t, "last"), CompressType: "NONE", Cursor: "last"}
	tests := []struct {
		name    string
		packet  []byte
		sources []string
	}{
		{"invalid inner protobuf", originalPBPacket(t, first, &pb.RawLogGroupList{Data: []byte{0x0a}, Cursor: "bad"}, last), []string{"first", "last"}},
		{"invalid inner LZ4", originalPBPacket(t, first, &pb.RawLogGroupList{Data: []byte{0x10}, CompressType: "LZ4", OriginLen: 16, Cursor: "bad"}, last), []string{"first", "last"}},
		{"invalid outer protobuf", []byte{0x0a}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			c := newOriginalPBConsumer(t, func(req *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, tls.PathConsumeOriginalLogs, req.URL.Path)
				return originalPBResponse(req, http.StatusOK, 3, "batch-tail", "original-request", true, tt.packet), nil
			}, nil)

			res, err := c.client.ConsumeLogs(&tls.ConsumeLogsRequest{TopicID: "topic", Cursor: "start", Original: true})
			require.Equal(t, 1, calls)
			require.Error(t, err)
			require.Equal(t, tls.ErrInvalidContent, tls.NewClientError(err).Code)
			require.Equal(t, "original-request", tls.NewClientError(err).RequestID)
			require.Equal(t, "batch-tail", res.Cursor)
			require.Equal(t, 3, res.Count)
			payload, marshalErr := json.Marshal(res)
			require.NoError(t, marshalErr)
			if tt.sources == nil {
				require.Empty(t, res.InvalidOriginalFrames)
				require.NotContains(t, string(payload), `"InvalidOriginalFrames"`)
			} else {
				require.Len(t, res.InvalidOriginalFrames, 1)
				frame := res.InvalidOriginalFrames[0]
				require.Equal(t, 1, frame.Index)
				require.Equal(t, "bad", frame.Cursor)
				require.Error(t, frame.Err)

				var encoded struct {
					InvalidOriginalFrames []struct{ Err string }
				}
				require.NoError(t, json.Unmarshal(payload, &encoded))
				require.Len(t, encoded.InvalidOriginalFrames, 1)
				require.Equal(t, frame.Err.Error(), encoded.InvalidOriginalFrames[0].Err)
			}
			var sources []string
			for _, group := range res.Logs.GetLogGroups() {
				sources = append(sources, group.Source)
			}
			require.Equal(t, tt.sources, sources)
		})
	}
}

func TestInvalidOriginalFrameJSONNilErr(t *testing.T) {
	frame := tls.InvalidOriginalFrame{Index: 4, Cursor: "tail", CompressType: "LZ4", OriginLen: 16, LogCount: 2}
	payload, err := json.Marshal(frame)
	require.NoError(t, err)
	require.JSONEq(t, `{"Index":4,"Cursor":"tail","CompressType":"LZ4","OriginLen":16,"LogCount":2,"Err":null}`, string(payload))
}

func TestOriginalPBServerTags(t *testing.T) {
	const (
		clientIP    = "__tag____client_ip__"
		receiveTime = "__tag____receive_time__"
		customKey   = "custom_new_tag"
		emptyKey    = "outer_empty_tag"
		presetKey   = "preset_empty_tag"
		duplicate   = "duplicate_tag"
	)
	packet := marshalOriginalPBFixture(t, &pb.LogGroupList{LogGroups: []*pb.LogGroup{
		{Source: "preset", LogTags: []*pb.LogTag{
			{Key: clientIP, Value: "caller-ip"},
			{Key: presetKey, Value: ""},
			{Key: duplicate, Value: "first"},
			{Key: duplicate, Value: "second"},
		}},
		{Source: "no tags"},
	}})
	body := originalPBPacket(t, &pb.RawLogGroupList{
		CompressType: "NONE",
		Data:         packet,
		ExtendFields: map[string]string{
			clientIP:    "192.0.2.1",
			receiveTime: "1750000000123",
			customKey:   "custom-value",
			duplicate:   "server-duplicate",
			presetKey:   "server-value",
			emptyKey:    "",
		},
	}, &pb.RawLogGroupList{Data: originalPBData(t, "next")})
	c := newOriginalPBConsumer(t, func(req *http.Request) (*http.Response, error) {
		return originalPBResponse(req, http.StatusOK, 2, "next", "tags-request", true, body), nil
	}, nil)
	res, err := c.client.ConsumeLogs(&tls.ConsumeLogsRequest{TopicID: "topic", Cursor: "start", Original: true})
	require.NoError(t, err)
	require.Len(t, res.Logs.LogGroups, 3)
	pairs := func(group *pb.LogGroup) [][2]string {
		got := make([][2]string, 0, len(group.LogTags))
		for _, tag := range group.LogTags {
			got = append(got, [2]string{tag.Key, tag.Value})
		}
		return got
	}
	first := pairs(res.Logs.LogGroups[0])
	require.Len(t, first, 7)
	require.Equal(t, [][2]string{{clientIP, "caller-ip"}, {presetKey, ""}, {duplicate, "first"}, {duplicate, "second"}}, first[:4])
	require.ElementsMatch(t, [][2]string{{receiveTime, "1750000000123"}, {customKey, "custom-value"}, {emptyKey, ""}}, first[4:])
	require.ElementsMatch(t, [][2]string{
		{clientIP, "192.0.2.1"}, {receiveTime, "1750000000123"}, {customKey, "custom-value"},
		{duplicate, "server-duplicate"}, {presetKey, "server-value"}, {emptyKey, ""},
	}, pairs(res.Logs.LogGroups[1]))
	require.Empty(t, pairs(res.Logs.LogGroups[2]))
}

func TestOriginalPBConsumerUsesServerCursor(t *testing.T) {
	before := &pb.RawLogGroupList{Data: originalPBData(t, "first"), Cursor: "start"}
	bad := &pb.RawLogGroupList{Data: []byte{0x0a}, Cursor: "bad"}
	after := &pb.RawLogGroupList{Data: originalPBData(t, "last"), Cursor: "last"}
	fromStart := originalPBPacket(t, before, bad, after)
	fromBad := originalPBPacket(t, bad, after)

	for _, skip := range []bool{true, false} {
		t.Run(fmt.Sprintf("SkipInvalidIo=%v", skip), func(t *testing.T) {
			persisted := "start"
			var fetches, callbacks, checkpoints []string
			c := newOriginalPBConsumer(t, func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case tls.PathDescribeCheckPoint:
					return originalPBResponse(req, http.StatusOK, 0, "", "describe", false, []byte(fmt.Sprintf(`{"Checkpoint":%q}`, persisted))), nil
				case tls.PathModifyCheckPoint:
					var body map[string]interface{}
					require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
					persisted = body["Checkpoint"].(string)
					checkpoints = append(checkpoints, persisted)
					t.Logf("checkpoint %s", persisted)
					return originalPBResponse(req, http.StatusOK, 0, "", "commit", false, nil), nil
				case tls.PathConsumeOriginalLogs, tls.PathConsumeLogs:
					require.Equal(t, http.MethodGet, req.Method)
					require.Equal(t, "topic", req.URL.Query().Get("TopicId"))
					require.Equal(t, "7", req.URL.Query().Get("ShardId"))
					require.Equal(t, "group", req.Header.Get("ConsumerGroupName"))
					require.Equal(t, "consumer", req.Header.Get("ConsumerName"))
					require.Contains(t, req.Header.Get("Authorization"), "Credential=test-ak/")
					var body map[string]interface{}
					require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
					cursor, ok := body["Cursor"].(string)
					require.True(t, ok)
					require.Equal(t, map[string]interface{}{
						"Cursor": cursor, "LogGroupCount": float64(13), "Compression": "none",
						"Size": float64(4096), "LogCount": float64(123),
					}, body)
					fetches = append(fetches, req.URL.Path+"@"+cursor)
					t.Logf("%s cursor=%s group=group consumer=consumer limit=13", req.URL.Path, cursor)
					if req.URL.Path == tls.PathConsumeOriginalLogs {
						if cursor == "start" {
							return originalPBResponse(req, http.StatusOK, 3, "batch-tail", "raw-start", true, fromStart), nil
						}
						require.Equal(t, "bad", cursor)
						return originalPBResponse(req, http.StatusOK, 2, "batch-tail", "raw-bad", true, fromBad), nil
					}
					if !skip {
						return originalPBResponse(req, http.StatusInternalServerError, 0, "", "server-decode-error", false,
							[]byte(`{"ErrorCode":"InternalError","ErrorMessage":"server rejected malformed payload"}`)), nil
					}
					if cursor == "start" {
						return originalPBResponse(req, http.StatusOK, 1, "bad", "server-prefix", false, before.Data), nil
					}
					require.Equal(t, "bad", cursor)
					return originalPBResponse(req, http.StatusOK, 1, "batch-tail", "server-suffix", false, after.Data), nil
				default:
					t.Fatalf("unexpected request %s", req.URL.Path)
					return nil, nil
				}
			}, func(_ string, _ int, logs *pb.LogGroupList) {
				for _, group := range logs.LogGroups {
					callbacks = append(callbacks, group.Source)
					t.Logf("callback %s", group.Source)
				}
			})

			// Opt out of local skipping to keep the server-directed fallback contract.
			c.conf.DisableSkipInvalidOriginalFrame = true
			size, count := 4096, 123
			c.conf.MaxFetchLogSize, c.conf.MaxFetchLogCount = &size, &count
			for i := 0; i < 2; i++ {
				lc := &logConsumer{ctx: context.Background(), client: c.client, logger: c.logger, conf: c.conf,
					shard: &tls.ConsumeShard{TopicID: "topic", ShardID: 7}, checkpoint: c.checkpoint, consumeFunc: c.consumeFunc}
				require.NoError(t, lc.init())
				t.Logf("worker init checkpoint=%s", lc.nextCheckpoint)
				err := lc.fetchData()
				if !skip {
					require.Error(t, err)
					require.Equal(t, "server-decode-error", tls.NewClientError(err).RequestID)
					require.Equal(t, "start", lc.nextCheckpoint)
					require.Nil(t, lc.currLogGroupList)
				} else {
					require.NoError(t, err)
					require.NoError(t, lc.consume())
				}
				c.checkpoint.uploadCheckpoint()
			}
			if skip {
				require.Equal(t, []string{"/ConsumeOriginalLogs@start", "/ConsumeLogs@start", "/ConsumeOriginalLogs@bad", "/ConsumeLogs@bad"}, fetches)
				require.Equal(t, []string{"first", "last"}, callbacks)
				require.Equal(t, []string{"bad", "batch-tail"}, checkpoints)
			} else {
				require.Equal(t, []string{"/ConsumeOriginalLogs@start", "/ConsumeLogs@start", "/ConsumeOriginalLogs@start", "/ConsumeLogs@start"}, fetches)
				require.Empty(t, callbacks)
				require.Empty(t, checkpoints)
			}
		})
	}
}

func TestOriginalPBConsumerDoesNotFallbackOnHTTPError(t *testing.T) {
	for _, path := range []string{tls.PathConsumeOriginalLogs, tls.PathConsumeLogs} {
		t.Run(strings.TrimPrefix(path, "/"), func(t *testing.T) {
			calls := 0
			c := newOriginalPBConsumer(t, func(req *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, path, req.URL.Path)
				return originalPBResponse(req, http.StatusBadRequest, 0, "", "http-error", false,
					[]byte(`{"ErrorCode":"InvalidContent","ErrorMessage":"HTTP failure"}`)), nil
			}, nil)
			c.conf.Original = path == tls.PathConsumeOriginalLogs
			lc := &logConsumer{ctx: context.Background(), client: c.client, logger: c.logger, conf: c.conf,
				shard: &tls.ConsumeShard{TopicID: "topic", ShardID: 7}, nextCheckpoint: "start"}
			err := lc.fetchData()
			require.Error(t, err)
			require.Equal(t, "http-error", tls.NewClientError(err).RequestID)
			require.Equal(t, 1, calls)
			require.Equal(t, "start", lc.nextCheckpoint)
			require.Nil(t, lc.currLogGroupList)
		})
	}
}

func TestOriginalPBInvalidFrameUsesOrdinaryCursor(t *testing.T) {
	goodData := originalPBData(t, "unsafe-prefix")
	prefix := originalPBPacket(t, &pb.RawLogGroupList{Data: goodData, Cursor: "start"})
	// LogCount is wire field 6 in the service's RawLogGroupList message.
	withLogCount := protowire.AppendVarint(protowire.AppendTag(nil, 6, protowire.VarintType), 5)
	withLogCount = protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), withLogCount)
	emptyWithSize := originalPBPacket(t, &pb.RawLogGroupList{CompressType: "NONE", OriginLen: 32})
	shortPlainFrame := originalPBPacket(t, &pb.RawLogGroupList{
		CompressType: "NONE", OriginLen: int32(len(goodData) + 1), Data: goodData,
	})
	tooLongData := append(append([]byte{}, goodData...), originalPBData(t, "another group")...)
	tooLongZlib, _, err := tls.ZLibCompress(tooLongData)
	require.NoError(t, err)
	longZlibFrame := originalPBPacket(t, &pb.RawLogGroupList{
		CompressType: "ZLIB", OriginLen: int32(len(goodData)), Data: tooLongZlib,
	})
	groupsWithoutLogs := marshalOriginalPBFixture(t, &pb.LogGroupList{LogGroups: []*pb.LogGroup{
		{Source: "one"}, {Source: "two"},
	}})
	logCountWithoutLogs := originalPBPacket(t, &pb.RawLogGroupList{
		CompressType: "NONE", Data: groupsWithoutLogs, OriginLen: int32(len(groupsWithoutLogs)), LogCount: 5,
	})
	badOriginLen := originalPBPacket(t, &pb.RawLogGroupList{
		CompressType: "LZ4", OriginLen: -1, Data: goodData,
	})
	for _, tc := range []struct {
		name          string
		body          []byte
		count         int
		fallbackCount int
	}{
		{name: "truncated at frame boundary", body: prefix, count: 2},
		{name: "missing advertised frames", count: 1},
		{name: "unexpected frame for zero count", body: prefix},
		{name: "empty frame with positive byte count", body: emptyWithSize, count: 1},
		{name: "empty frame with positive log count", body: withLogCount, count: 1},
		{name: "short uncompressed frame is a valid PB prefix", body: shortPlainFrame, count: 1},
		{name: "zlib frame expands beyond a valid PB prefix", body: longZlibFrame, count: 1},
		{name: "multiple groups omit all advertised logs", body: logCountWithoutLogs, count: 1},
		{name: "negative origin length", body: badOriginLen, count: 1},
		{name: "fallback has inconsistent group count", body: []byte{0x0a}, count: 1, fallbackCount: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var routes []string
			var callbacks, checkpoints []string
			c := newOriginalPBConsumer(t, func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case tls.PathConsumeOriginalLogs:
					routes = append(routes, req.URL.Path)
					return originalPBResponse(req, http.StatusOK, tc.count, "unsafe-tail", "truncated-original", true, tc.body), nil
				case tls.PathConsumeLogs:
					routes = append(routes, req.URL.Path)
					var request struct{ Cursor string }
					require.NoError(t, json.NewDecoder(req.Body).Decode(&request))
					require.Equal(t, "start", request.Cursor)
					return originalPBResponse(req, http.StatusOK, tc.fallbackCount, "verified-tail", "normal-authority", false, nil), nil
				case tls.PathModifyCheckPoint:
					var request struct{ Checkpoint string }
					require.NoError(t, json.NewDecoder(req.Body).Decode(&request))
					checkpoints = append(checkpoints, request.Checkpoint)
					return originalPBResponse(req, http.StatusOK, 0, "", "commit", false, nil), nil
				default:
					return nil, fmt.Errorf("unexpected request %s", req.URL.Path)
				}
			}, func(_ string, _ int, list *pb.LogGroupList) {
				for _, group := range list.LogGroups {
					callbacks = append(callbacks, group.Source)
				}
			})
			var res *tls.ConsumeLogsResponse
			var err error
			c.conf.DisableSkipInvalidOriginalFrame = true
			require.NotPanics(t, func() {
				res, err = c.client.ConsumeLogs(&tls.ConsumeLogsRequest{TopicID: "topic", Cursor: "start", Original: true})
			})
			require.Error(t, err)
			require.Equal(t, tls.ErrInvalidContent, tls.NewClientError(err).Code)
			require.Equal(t, "truncated-original", tls.NewClientError(err).RequestID)
			require.NotNil(t, res)
			lc := &logConsumer{ctx: context.Background(), client: c.client, logger: c.logger, conf: c.conf, shard: &tls.ConsumeShard{TopicID: "topic", ShardID: 7},
				checkpoint: c.checkpoint, consumeFunc: c.consumeFunc, nextCheckpoint: "start"}
			err = lc.fetchData()
			c.checkpoint.uploadCheckpoint()
			if tc.fallbackCount != 0 {
				require.Error(t, err)
				require.Equal(t, tls.ErrInvalidContent, tls.NewClientError(err).Code)
				require.Equal(t, "normal-authority", tls.NewClientError(err).RequestID)
				require.Equal(t, "start", lc.nextCheckpoint)
				require.Empty(t, checkpoints)
			} else {
				require.NoError(t, err)
				require.NoError(t, lc.consume())
				require.Equal(t, "verified-tail", lc.nextCheckpoint)
				require.Equal(t, []string{"verified-tail"}, checkpoints)
			}
			require.Empty(t, callbacks)
			require.Equal(t, []string{tls.PathConsumeOriginalLogs, tls.PathConsumeOriginalLogs, tls.PathConsumeLogs}, routes)
		})
	}
}

func TestOriginalPBMatchingFrameMayContainZeroGroups(t *testing.T) {
	emptyZlib, _, err := tls.ZLibCompress(nil)
	require.NoError(t, err)
	for _, tc := range []struct {
		name  string
		frame *pb.RawLogGroupList
	}{
		{name: "legacy frame with absent fields", frame: &pb.RawLogGroupList{}},
		{name: "zlib empty stream", frame: &pb.RawLogGroupList{CompressType: "ZLIB", Data: emptyZlib}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			packet := originalPBPacket(t, tc.frame)
			c := newOriginalPBConsumer(t, func(req *http.Request) (*http.Response, error) {
				require.Equal(t, tls.PathConsumeOriginalLogs, req.URL.Path)
				resp := originalPBResponse(req, http.StatusOK, 1, "next", "empty-group-list", true, packet)
				resp.Header.Del("x-tls-log-data-type")
				return resp, nil
			}, nil)
			res, err := c.client.ConsumeLogs(&tls.ConsumeLogsRequest{TopicID: "topic", Cursor: "start", Original: true})
			require.NoError(t, err)
			require.Empty(t, res.Logs.GetLogGroups())
			require.Equal(t, "next", res.Cursor)
		})
	}
}

func TestOriginalPBValidFrameWithOptionalMetadata(t *testing.T) {
	logs := &pb.LogGroupList{LogGroups: []*pb.LogGroup{{Source: "test", Logs: []*pb.Log{{Time: 1}}}}}
	for _, compression := range []string{tls.CompressNone, tls.CompressLz4, tls.CompressZlib} {
		t.Run(compression, func(t *testing.T) {
			data, size, err := tls.GetPutLogsBody(compression, logs)
			require.NoError(t, err)
			packet := originalPBPacket(t, &pb.RawLogGroupList{
				CompressType: compression, Data: data, OriginLen: int32(size), LogCount: 5,
			})
			c := newOriginalPBConsumer(t, func(req *http.Request) (*http.Response, error) {
				return originalPBResponse(req, http.StatusOK, 1, "next", "checked-group-list", true, packet), nil
			}, nil)
			res, err := c.client.ConsumeLogs(&tls.ConsumeLogsRequest{TopicID: "topic", Cursor: "start", Original: true})
			require.NoError(t, err)
			require.Equal(t, logs, res.Logs)
		})
	}
}

func TestOriginalPBRejectsExplicitUnsupportedFormat(t *testing.T) {
	packet := originalPBPacket(t, &pb.RawLogGroupList{Data: originalPBData(t, "not-a-public-format")})
	for _, format := range []string{"CODEC", "UNKNOWN"} {
		t.Run(format, func(t *testing.T) {
			calls := 0
			c := newOriginalPBConsumer(t, func(req *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, tls.PathConsumeOriginalLogs, req.URL.Path)
				response := originalPBResponse(req, http.StatusOK, 1, "unsafe-tail", "unsupported-format", true, packet)
				response.Header.Set("x-tls-log-data-type", format)
				return response, nil
			}, nil)
			lc := &logConsumer{ctx: context.Background(), client: c.client, logger: c.logger, conf: c.conf,
				shard: &tls.ConsumeShard{TopicID: "topic", ShardID: 7}, nextCheckpoint: "start"}
			err := lc.fetchData()
			require.Error(t, err)
			require.Equal(t, "ClientError", tls.NewClientError(err).Code)
			require.Equal(t, "unsupported-format", tls.NewClientError(err).RequestID)
			require.Equal(t, 1, calls)
			require.Equal(t, "start", lc.nextCheckpoint)
			require.Nil(t, lc.currLogGroupList)
		})
	}
}
