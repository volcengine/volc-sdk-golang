package tls

import (
	"bytes"
	"encoding/json"
	"io/ioutil"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

func TestOrdinaryConsumePageContract(t *testing.T) {
	group := &pb.LogGroup{Source: "wire fixture", Logs: []*pb.Log{{Time: 1}, {Time: 2}}}
	for _, tc := range []struct {
		name, compression string
		groups, count     int
		originalRequest   bool
		invalidRawSize    bool
		wantError         string
	}{
		{name: "legacy no compression", groups: 1, count: 1},
		{name: "case-insensitive ZLIB", compression: "ZLIB", groups: 1, count: 1},
		{name: "case-insensitive LZ4", compression: "Lz4", groups: 1, count: 1},
		{name: "compressed empty page", compression: "ZLIB"},
		{name: "negative raw size in compressed empty page", compression: "zlib", invalidRawSize: true, wantError: "ClientError"},
		{name: "empty LZ4 page", compression: "lz4"},
		{name: "empty uncompressed page", compression: "none"},
		{name: "empty body with nonzero count", count: 1, wantError: ErrInvalidContent},
		{name: "zero count with data", groups: 1, wantError: ErrInvalidContent},
		{name: "truncated complete group list", groups: 1, count: 2, wantError: ErrInvalidContent},
		{name: "too many groups", groups: 2, count: 1, wantError: ErrInvalidContent},
		{name: "original route with ordinary body", compression: "ZLIB", groups: 1, count: 1, originalRequest: true},
		{name: "original route with inconsistent ordinary body", count: 1, originalRequest: true, wantError: ErrInvalidContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := &pb.LogGroupList{}
			for i := 0; i < tc.groups; i++ {
				logs.LogGroups = append(logs.LogGroups, group)
			}
			var packet []byte
			var rawSize int
			if tc.compression != CompressLz4 || tc.groups != 0 {
				var err error
				packet, rawSize, err = GetPutLogsBody(strings.ToLower(tc.compression), logs)
				require.NoError(t, err)
			}
			if tc.invalidRawSize {
				rawSize = -1
			}
			var compression *string
			if tc.compression != "" {
				compression = &tc.compression
			}
			path := PathConsumeLogs
			if tc.originalRequest {
				path = PathConsumeOriginalLogs
			}
			c := newTestClient(rtFunc(func(r *http.Request) (*http.Response, error) {
				require.Equal(t, http.MethodGet, r.Method)
				require.Equal(t, path, r.URL.Path)
				var request struct{ Compression *string }
				require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
				require.Equal(t, compression, request.Compression)
				header := make(http.Header)
				header.Set(tlsCountHeader, strconv.Itoa(tc.count))
				header.Set(tlsCursorHeader, "next")
				header.Set(RequestIDHeader, "page-request")
				if tc.compression != "" {
					header.Set(rawBodySizeHeader, strconv.Itoa(rawSize))
				}
				if tc.originalRequest {
					header.Set(tlsOriginalHeader, "false")
				}
				return &http.Response{StatusCode: http.StatusOK, Header: header, Request: r,
					Body: ioutil.NopCloser(bytes.NewReader(packet))}, nil
			}))
			resp, err := c.ConsumeLogs(&ConsumeLogsRequest{TopicID: "topic", Cursor: "start",
				Compression: compression, Original: tc.originalRequest})
			if tc.wantError != "" {
				require.Error(t, err)
				require.Nil(t, resp)
				clientErr := NewClientError(err)
				require.Equal(t, tc.wantError, clientErr.Code)
				require.Equal(t, "page-request", clientErr.RequestID)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.count, resp.Count)
			require.Equal(t, "next", resp.Cursor)
			if tc.count == 0 {
				require.Nil(t, resp.Logs)
			} else {
				require.Equal(t, logs, resp.Logs)
			}
		})
	}
}
