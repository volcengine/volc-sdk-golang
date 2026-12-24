package consumer

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"net/http"
	"strconv"
	"testing"

	"github.com/go-kit/kit/log"
	"github.com/stretchr/testify/require"
	"github.com/volcengine/volc-sdk-golang/service/tls"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

// Exercise the SDK's real HTTP decoding, callback and checkpoint request paths.
type ioPageHarness struct {
	c                     *consumer
	worker                *logConsumer
	requests, checkpoints []string
	batches               [][]string
	warnings              bytes.Buffer
}

func newIOPageHarness(t *testing.T, read func(*http.Request, string) *http.Response) *ioPageHarness {
	t.Helper()
	h := &ioPageHarness{}
	h.c = newOriginalPBConsumer(t, func(r *http.Request) (*http.Response, error) {
		var body struct{ Cursor, Checkpoint string }
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		switch r.URL.Path {
		case tls.PathModifyCheckPoint:
			h.checkpoints = append(h.checkpoints, body.Checkpoint)
			return originalPBResponse(r, 200, 0, "", "commit", false, nil), nil
		case tls.PathConsumeOriginalLogs, tls.PathConsumeLogs:
			h.requests = append(h.requests, r.URL.Path+"@"+body.Cursor)
			return read(r, body.Cursor), nil
		default:
			return nil, fmt.Errorf("unexpected route %s", r.URL.Path)
		}
	}, func(_ string, _ int, page *pb.LogGroupList) {
		var names []string
		for _, g := range page.LogGroups {
			names = append(names, g.Source)
		}
		h.batches = append(h.batches, names)
	})
	h.worker = h.c.newLogConsumer(&tls.ConsumeShard{TopicID: "topic", ShardID: 7})
	h.worker.logger = log.NewLogfmtLogger(&h.warnings)
	h.worker.nextCheckpoint = "start"
	t.Cleanup(h.worker.cancel)
	return h
}

func TestOriginalMixedAndAllInvalidPages(t *testing.T) {
	first := &pb.RawLogGroupList{Data: originalPBData(t, "first"), LogCount: 1}
	last := &pb.RawLogGroupList{Data: originalPBData(t, "last"), LogCount: 1}
	badPB := &pb.RawLogGroupList{Data: []byte{0x0a}, CompressType: "NONE", Cursor: "bad-pb", LogCount: 2}
	badLZ4 := &pb.RawLogGroupList{Data: []byte{0x10}, OriginLen: 16, CompressType: "LZ4", Cursor: "bad-lz4", LogCount: 3}
	badCount := &pb.RawLogGroupList{Data: originalPBData(t, "bad-count"), LogCount: -1}
	badZlib, rawSize, err := tls.ZLibCompress(originalPBData(t, "bad-zlib"))
	require.NoError(t, err)
	badZlib[len(badZlib)-1] ^= 1
	broken := &pb.RawLogGroupList{Data: badZlib, OriginLen: int32(rawSize), CompressType: "ZLIB", LogCount: 4}
	pages := map[string][]*pb.RawLogGroupList{
		"start":      {first, badPB, badCount, broken, badLZ4, last},
		"mixed-tail": {badLZ4, badPB},
		"bad-tail":   {last},
	}
	tails := map[string]string{"start": "mixed-tail", "mixed-tail": "bad-tail", "bad-tail": "good-tail"}
	h := newIOPageHarness(t, func(r *http.Request, cursor string) *http.Response {
		require.Equal(t, tls.PathConsumeOriginalLogs, r.URL.Path)
		frames := pages[cursor]
		return originalPBResponse(r, 200, len(frames), tails[cursor], "page-id", true, originalPBPacket(t, frames...))
	})
	w := h.worker
	require.NoError(t, w.fetchData())
	h.c.checkpoint.uploadCheckpoint()
	require.Empty(t, h.checkpoints)
	require.Empty(t, h.batches)
	require.NoError(t, w.consume())
	require.Equal(t, [][]string{{"first", "last"}}, h.batches)
	h.c.checkpoint.uploadCheckpoint()
	require.Equal(t, []string{"mixed-tail"}, h.checkpoints)
	require.NoError(t, w.fetchData())
	require.Equal(t, "bad-tail", h.c.checkpoint.checkpointMap[shardKey(w.shard)].checkpoint)
	require.NoError(t, w.consume())
	require.Len(t, h.batches, 1)
	h.c.checkpoint.uploadCheckpoint()
	require.Equal(t, []string{"mixed-tail", "bad-tail"}, h.checkpoints)
	require.NoError(t, w.fetchData())
	require.NoError(t, w.consume())
	h.c.checkpoint.uploadCheckpoint()
	require.Equal(t, [][]string{{"first", "last"}, {"last"}}, h.batches)
	require.Equal(t, []string{"mixed-tail", "bad-tail", "good-tail"}, h.checkpoints)
	require.Equal(t, []string{"/ConsumeOriginalLogs@start", "/ConsumeOriginalLogs@mixed-tail", "/ConsumeOriginalLogs@bad-tail"}, h.requests)
	for _, field := range []string{"level=warn", "request_id=page-id", "topic=topic", "shard=7", "invalid_frame_count=4", "invalid_frame_count=2", "skipped_log_count=9", "first_invalid_frame_cursor=bad-pb", "first_invalid_frame_index=1"} {
		require.Contains(t, h.warnings.String(), field)
	}
}

func TestOriginalIncompletePageCannotCommitUntrustedCursor(t *testing.T) {
	good := originalPBPacket(t, &pb.RawLogGroupList{Data: originalPBData(t, "unverified")})
	verified := originalPBData(t, "verified")
	for _, test := range []struct {
		name, header string
		fallbackOK   bool
	}{
		{"too large", strconv.Itoa(len(good) + 1), true},
		{"too small", strconv.Itoa(len(good) - 1), false},
		{"negative", "-1", false},
		{"empty", "", false},
		{"bad number", "bogus", true},
		{"missing", "missing", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newIOPageHarness(t, func(r *http.Request, cursor string) *http.Response {
				require.Equal(t, "start", cursor)
				if r.URL.Path == tls.PathConsumeOriginalLogs {
					resp := originalPBResponse(r, 200, 1, "unsafe-tail", "incomplete", true, good)
					if test.header == "missing" {
						resp.Header.Del("x-tls-bodyrawsize")
					} else {
						resp.Header.Set("x-tls-bodyrawsize", test.header)
					}
					return resp
				}
				if !test.fallbackOK {
					return originalPBResponse(r, 500, 0, "", "fallback-failure", false, []byte(`{"ErrorCode":"InternalError"}`))
				}
				return originalPBResponse(r, 200, 1, "safe-tail", "fallback", false, verified)
			})
			err := h.worker.fetchData()
			h.c.checkpoint.uploadCheckpoint()
			require.Empty(t, h.checkpoints)
			require.Empty(t, h.batches)
			if test.fallbackOK {
				require.NoError(t, err)
				require.NoError(t, h.worker.consume())
				h.c.checkpoint.uploadCheckpoint()
				require.Equal(t, [][]string{{"verified"}}, h.batches)
				require.Equal(t, []string{"safe-tail"}, h.checkpoints)
			} else {
				require.Error(t, err)
				require.Equal(t, "start", h.worker.nextCheckpoint)
				require.Nil(t, h.worker.currLogGroupList)
				require.Empty(t, h.worker.batchCheckpoint)
			}
			require.Equal(t, []string{"/ConsumeOriginalLogs@start", "/ConsumeLogs@start"}, h.requests)
		})
	}
}

func TestOriginalSkipRequiresCompletePageAndNewCursor(t *testing.T) {
	packet := originalPBPacket(t, &pb.RawLogGroupList{Data: originalPBData(t, "untrusted")},
		&pb.RawLogGroupList{Data: []byte{0x0a}})
	for _, tc := range []string{"same cursor", "missing cursor", "wrong count", "bad count", "invalid envelope", "short read", "fallback incomplete"} {
		t.Run(tc, func(t *testing.T) {
			h := newIOPageHarness(t, func(r *http.Request, cursor string) *http.Response {
				require.Equal(t, "start", cursor)
				if r.URL.Path == tls.PathConsumeLogs {
					if tc == "fallback incomplete" {
						resp := originalPBResponse(r, 200, 0, "unsafe-normal", "fallback", false, nil)
						resp.Header.Set("x-tls-bodyrawsize", "12")
						return resp
					}
					return originalPBResponse(r, 500, 0, "", "failure", false, []byte(`{"ErrorCode":"InternalError"}`))
				}
				resp := originalPBResponse(r, 200, 2, "unsafe-original", "original", true, packet)
				switch tc {
				case "same cursor":
					resp.Header.Set("x-tls-cursor", "start")
				case "missing cursor":
					resp.Header.Del("x-tls-cursor")
				case "wrong count", "fallback incomplete":
					resp.Header.Set("x-tls-count", "3")
				case "bad count":
					resp.Header.Set("x-tls-count", "bad")
				case "invalid envelope":
					return originalPBResponse(r, 200, 2, "unsafe-original", "original", true, []byte{0x0a})
				case "short read":
					resp.Body = ioutil.NopCloser(io.LimitReader(bytes.NewReader(packet), int64(len(packet)-1)))
					resp.Body = &shortPageReader{ReadCloser: resp.Body}
				}
				return resp
			})
			err := h.worker.fetchData()
			if err == nil {
				require.NoError(t, h.worker.consume())
			}
			h.c.checkpoint.uploadCheckpoint()
			require.Error(t, err)
			require.Equal(t, "start", h.worker.nextCheckpoint)
			require.Empty(t, h.batches)
			require.Empty(t, h.checkpoints)
			require.NotContains(t, h.warnings.String(), "skip invalid original log frames")
			want := []string{"/ConsumeOriginalLogs@start"}
			if tc != "short read" {
				want = append(want, "/ConsumeLogs@start")
			}
			require.Equal(t, want, h.requests)
		})
	}
}

type shortPageReader struct{ io.ReadCloser }

func (r *shortPageReader) Read(b []byte) (int, error) {
	n, err := r.ReadCloser.Read(b)
	if err == io.EOF {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}

func TestOriginalMixedPageRetriesCallbackBeforeCheckpoint(t *testing.T) {
	packet := originalPBPacket(t, &pb.RawLogGroupList{Data: []byte{0x0a}},
		&pb.RawLogGroupList{Data: originalPBData(t, "good")})
	h := newIOPageHarness(t, func(r *http.Request, _ string) *http.Response {
		return originalPBResponse(r, 200, 2, "tail", "mixed", true, packet)
	})
	w := h.worker
	require.NoError(t, w.fetchData())
	page := w.currLogGroupList
	callback := w.consumeFunc
	w.consumeFunc = func(string, int, *pb.LogGroupList) { panic("retry") }
	require.Panics(t, func() { _ = w.consume() })
	h.c.checkpoint.uploadCheckpoint()
	require.Empty(t, h.checkpoints)
	require.Same(t, page, w.currLogGroupList)
	w.consumeFunc = callback
	require.NoError(t, w.consume())
	h.c.checkpoint.uploadCheckpoint()
	require.Equal(t, []string{"/ConsumeOriginalLogs@start"}, h.requests)
	require.Equal(t, [][]string{{"good"}}, h.batches)
	require.Equal(t, []string{"tail"}, h.checkpoints)
}

func TestOrdinaryZlibIntegrityBeforeCallback(t *testing.T) {
	raw := originalPBData(t, "original")
	for _, tc := range []string{"checksum", "trailing data", "truncated trailer", "valid"} {
		t.Run(tc, func(t *testing.T) {
			var buf bytes.Buffer
			writer, err := zlib.NewWriterLevel(&buf, zlib.NoCompression)
			require.NoError(t, err)
			_, err = writer.Write(raw)
			require.NoError(t, err)
			if tc == "trailing data" {
				_, err = writer.Write([]byte("extra"))
				require.NoError(t, err)
			}
			require.NoError(t, writer.Close())
			data := buf.Bytes()
			switch tc {
			case "checksum":
				offset := bytes.Index(data, []byte("original"))
				require.NotEqual(t, -1, offset)
				data[offset] = 'X' // The PB still parses, but the contents no longer match the checksum.
			case "truncated trailer":
				data = data[:len(data)-1]
			}
			h := newIOPageHarness(t, func(r *http.Request, _ string) *http.Response {
				require.Equal(t, tls.PathConsumeLogs, r.URL.Path)
				resp := originalPBResponse(r, 200, 1, "tail", "ordinary", false, data)
				resp.Header.Set("x-tls-bodyrawsize", strconv.Itoa(len(raw)))
				return resp
			})
			h.c.conf.Original = false
			h.c.conf.CompressType = tls.CompressZlib
			err = h.worker.fetchData()
			if err == nil {
				require.NoError(t, h.worker.consume())
			}
			h.c.checkpoint.uploadCheckpoint()
			if tc == "valid" {
				require.NoError(t, err)
				require.Equal(t, [][]string{{"original"}}, h.batches)
				require.Equal(t, []string{"tail"}, h.checkpoints)
			} else {
				require.Error(t, err)
				require.Equal(t, "start", h.worker.nextCheckpoint)
				require.Empty(t, h.batches)
				require.Empty(t, h.checkpoints)
			}
		})
	}
}
