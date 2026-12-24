package tls

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/gogo/protobuf/proto"
	lz4v2 "github.com/pierrec/lz4"
	"github.com/stretchr/testify/require"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
	"google.golang.org/protobuf/encoding/protowire"
)

type portReadProbe struct {
	reader    io.Reader
	firstRead int
}

func (p *portReadProbe) Read(b []byte) (int, error) {
	if p.firstRead == 0 {
		p.firstRead = len(b)
	}
	return p.reader.Read(b)
}

type portErrReader struct {
	err error
}

func (r *portErrReader) Read([]byte) (int, error) { return 0, r.err }

type portRoundTripFunc func(*http.Request) (*http.Response, error)

func (f portRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func portStringPtr(s string) *string { return &s }

func portNewClient(t *testing.T, rt http.RoundTripper) *LsClient {
	t.Helper()
	client := NewClient("http://example.com", "ak", "sk", "", "cn-north-1").(*LsClient)
	require.NoError(t, client.SetHttpClient(&http.Client{Transport: rt}))
	return client
}

func portTestLogGroupList(name string, payloadSize, fields int) *pb.LogGroupList {
	contents := make([]*pb.LogContent, fields)
	for i := range contents {
		contents[i] = &pb.LogContent{Key: fmt.Sprintf("field-%02d", i), Value: name + strings.Repeat("x", payloadSize/fields)}
	}
	return &pb.LogGroupList{LogGroups: []*pb.LogGroup{{Source: "source-" + name, FileName: "file-" + name,
		LogTags: []*pb.LogTag{{Key: "existing", Value: "original-" + name}},
		Logs:    []*pb.Log{{Time: 1700000000, Contents: contents}, {Time: 1700000001, Contents: []*pb.LogContent{{Key: "other", Value: name}}}}}}}
}

func portCompressLZ4(t testing.TB, input []byte) []byte {
	t.Helper()
	compressed := make([]byte, lz4v2.CompressBlockBound(len(input)))
	var hashTable [1 << 16]int
	n, err := lz4v2.CompressBlock(input, compressed, hashTable[:])
	require.NoError(t, err)
	require.Positive(t, n)
	return compressed[:n]
}

func portLZ4Frame(t testing.TB, name string, payloadSize, fields int) (*pb.RawLogGroupList, *pb.LogGroupList) {
	t.Helper()
	logs := portTestLogGroupList(name, payloadSize, fields)
	decoded, err := logs.Marshal()
	require.NoError(t, err)
	return &pb.RawLogGroupList{OriginLen: int32(len(decoded)), CompressType: CompressLz4, Data: portCompressLZ4(t, decoded)}, logs
}

func portEnvelope(t testing.TB, frames ...*pb.RawLogGroupList) []byte {
	t.Helper()
	wire, err := (&pb.RawLogGroupListList{RawLogGroupLists: frames}).Marshal()
	require.NoError(t, err)
	return wire
}

// TestPortOriginalPBBlocksBorrowAndSemantics verifies Data borrowing and parity
// with the generated decoder on edge inputs, including duplicate Data suffix-wins.
func TestPortOriginalPBBlocksBorrowAndSemantics(t *testing.T) {
	logs := portTestLogGroupList("borrow", 1024, 4)
	data, err := logs.Marshal()
	require.NoError(t, err)
	wire := portEnvelope(t, &pb.RawLogGroupList{CompressType: CompressNone, Data: data})
	blocks, err := unmarshalOriginalPBBlocks(wire)
	require.NoError(t, err)
	require.Len(t, blocks, 1)
	require.Equal(t, data, blocks[0].Data)
	start := bytes.Index(wire, data)
	require.GreaterOrEqual(t, start, 0)
	require.True(t, &wire[start] == &blocks[0].Data[0], "Data must borrow the envelope bytes")
	require.Equal(t, len(data), cap(blocks[0].Data), "borrowed slice must own its full capacity")

	firstFrame, err := (&pb.RawLogGroupList{Data: []byte("first")}).Marshal()
	require.NoError(t, err)
	duplicateFrame := append(append([]byte(nil), firstFrame...),
		protowire.AppendBytes(protowire.AppendTag(nil, 5, protowire.BytesType), []byte("last"))...)
	cases := []struct {
		name  string
		input []byte
	}{
		{"valid two frames", portEnvelope(t, &pb.RawLogGroupList{Data: data}, &pb.RawLogGroupList{Data: data})},
		{"unknown outer field", append([]byte{0x10, 0x01}, wire...)},
		{"duplicate Data last wins", protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), duplicateFrame)},
		{"Data wrong wire type", protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), []byte{0x28, 0x01})},
		{"truncated Data length", protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), []byte{0x2a, 0x05, 0x01})},
		{"truncated outer frame", []byte{0x0a, 0x05, 0x0a}},
		{"empty", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var baseline pb.RawLogGroupListList
			baseErr := proto.Unmarshal(tc.input, &baseline)
			got, gotErr := unmarshalOriginalPBBlocks(tc.input)
			if baseErr != nil {
				require.Error(t, gotErr)
				require.EqualError(t, gotErr, baseErr.Error())
				return
			}
			require.NoError(t, gotErr)
			require.Equal(t, baseline.RawLogGroupLists, got)
		})
	}
}

// TestPortOriginalScratchMixedFramesAndOwnership covers alternating
// LZ4/Zlib/plain frames and survival after envelope mutation and a later response.
func TestPortOriginalScratchMixedFramesAndOwnership(t *testing.T) {
	small, smallLogs := portLZ4Frame(t, "small", 1024, 8)
	large, largeLogs := portLZ4Frame(t, "large", 128<<10, 1)
	tiny, tinyLogs := portLZ4Frame(t, "tiny", 256, 2)
	large.CompressType = "LZ4"
	plainLogs := portTestLogGroupList("plain", 512, 3)
	plainData, err := plainLogs.Marshal()
	require.NoError(t, err)
	plain := &pb.RawLogGroupList{CompressType: CompressNone, OriginLen: int32(len(plainData)), Data: plainData}
	zlibLogs := portTestLogGroupList("zlib", 2048, 2)
	zlibData, err := zlibLogs.Marshal()
	require.NoError(t, err)
	zlibCompressed, _, err := ZLibCompress(zlibData)
	require.NoError(t, err)
	zlibFrame := &pb.RawLogGroupList{CompressType: CompressZlib, OriginLen: int32(len(zlibData)), Data: zlibCompressed}

	wire := portEnvelope(t, small, large, zlibFrame, tiny, plain, small)
	want := &pb.LogGroupList{LogGroups: []*pb.LogGroup{
		smallLogs.LogGroups[0], largeLogs.LogGroups[0], zlibLogs.LogGroups[0],
		tinyLogs.LogGroups[0], plainLogs.LogGroups[0], smallLogs.LogGroups[0],
	}}
	input := append([]byte(nil), wire...)
	got, invalid, err := parseOriginalLogList(input, 6)
	require.NoError(t, err)
	require.Empty(t, invalid)
	require.Equal(t, want, got)
	for i := range input {
		input[i] = 0xff
	}
	require.Equal(t, want, got)
	later, _, err := parseOriginalLogList(portEnvelope(t, large, small, large), 3)
	require.NoError(t, err)
	require.Equal(t, &pb.LogGroupList{LogGroups: []*pb.LogGroup{largeLogs.LogGroups[0], smallLogs.LogGroups[0], largeLogs.LogGroups[0]}}, later)
}

func TestPortOriginalBadFramesKeepGoodNeighbors(t *testing.T) {
	before, beforeLogs := portLZ4Frame(t, "before", 4096, 3)
	after, afterLogs := portLZ4Frame(t, "after", 2048, 2)
	for _, tc := range []struct {
		name string
		bad  *pb.RawLogGroupList
	}{
		{"invalid lz4 block", &pb.RawLogGroupList{CompressType: CompressLz4, OriginLen: before.OriginLen, Data: []byte{0xff}}},
		{"negative origin length", &pb.RawLogGroupList{CompressType: CompressLz4, OriginLen: -1}},
		{"missing data", &pb.RawLogGroupList{CompressType: CompressLz4, OriginLen: 64}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, invalid, err := parseOriginalLogList(portEnvelope(t, before, tc.bad, after), 3)
			require.Error(t, err)
			require.Len(t, invalid, 1)
			require.Equal(t, 1, invalid[0].Index)
			require.Error(t, invalid[0].Err)
			var sdkErr *Error
			require.True(t, errors.As(err, &sdkErr))
			require.Equal(t, ErrInvalidContent, sdkErr.Code)
			require.Equal(t, []*pb.LogGroup{beforeLogs.LogGroups[0], afterLogs.LogGroups[0]}, got.LogGroups)
		})
	}
}

func TestPortReadConsumeResponseBodyHint(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 4096) // 64 KiB
	for _, tc := range []struct {
		name                              string
		path                              string
		contentLength                     int64
		original, rawSize, encoding       string
		uncompressed, readError, wantHint bool
	}{
		{name: "known length", path: PathConsumeLogs, contentLength: int64(len(data)), wantHint: true},
		{name: "exact lower bound", path: PathConsumeLogs, contentLength: minConsumeResponseReadHint, wantHint: true},
		{name: "exact upper bound", path: PathConsumeLogs, contentLength: maxConsumeResponseReadHint, wantHint: true},
		{name: "just above upper bound", path: PathConsumeLogs, contentLength: maxConsumeResponseReadHint + 1},
		{name: "small length", path: PathConsumeLogs, contentLength: 32},
		{name: "chunked ignores rawsize", path: PathConsumeLogs, contentLength: -1, rawSize: strconv.Itoa(len(data))},
		{name: "original chunked rawsize", path: PathConsumeOriginalLogs, contentLength: -1, original: "true", rawSize: strconv.Itoa(len(data)), wantHint: true},
		{name: "original chunked false flag", path: PathConsumeOriginalLogs, contentLength: -1, original: "false", rawSize: strconv.Itoa(len(data))},
		{name: "original chunked invalid rawsize", path: PathConsumeOriginalLogs, contentLength: -1, original: "true", rawSize: "invalid"},
		{name: "original chunked oversized rawsize", path: PathConsumeOriginalLogs, contentLength: -1, original: "true", rawSize: strconv.Itoa(2 << 20)},
		{name: "original content length preferred", path: PathConsumeOriginalLogs, contentLength: 32 << 10, original: "true", rawSize: strconv.Itoa(2 << 20), wantHint: true},
		{name: "gzip content encoding", path: PathConsumeLogs, contentLength: int64(len(data)), encoding: CompressGz},
		{name: "transparent gzip uncompressed", path: PathConsumeLogs, contentLength: int64(len(data)), uncompressed: true},
		{name: "read failure after hint", path: PathConsumeLogs, contentLength: int64(len(data)), readError: true, wantHint: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := make(http.Header)
			if tc.original != "" {
				header.Set(tlsOriginalHeader, tc.original)
			}
			if tc.rawSize != "" {
				header.Set(rawBodySizeHeader, tc.rawSize)
			}
			if tc.encoding != "" {
				header.Set("Content-Encoding", tc.encoding)
			}
			var reader io.Reader = bytes.NewReader(data)
			if tc.readError {
				reader = io.MultiReader(reader, &portErrReader{err: io.ErrUnexpectedEOF})
			}
			probe := &portReadProbe{reader: reader}
			resp := &http.Response{StatusCode: http.StatusOK, Header: header, ContentLength: tc.contentLength,
				Uncompressed: tc.uncompressed, Body: ioutil.NopCloser(probe)}
			out, err := readConsumeResponseBody(tc.path, resp)
			if tc.readError {
				require.Error(t, err)
				require.True(t, errors.Is(err, io.ErrUnexpectedEOF))
				return
			}
			require.NoError(t, err)
			require.Equal(t, data, out)
			require.Equal(t, tc.wantHint, probe.firstRead >= minConsumeResponseReadHint)
		})
	}
}

func TestPortConsumeLogsHintWiredAndHeaderErrors(t *testing.T) {
	logs := &pb.LogGroupList{LogGroups: []*pb.LogGroup{{Source: "hint-wire",
		Logs: []*pb.Log{{Time: 1, Contents: []*pb.LogContent{{Key: "k", Value: strings.Repeat("v", 20000)}}}}}}}
	body, err := logs.Marshal()
	require.NoError(t, err)
	require.Greater(t, len(body), minConsumeResponseReadHint)

	t.Run("successful consume uses preallocated read", func(t *testing.T) {
		probe := &portReadProbe{reader: bytes.NewReader(body)}
		client := portNewClient(t, portRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			header := make(http.Header)
			header.Set(tlsCountHeader, "1")
			header.Set(tlsCursorHeader, "next")
			header.Set(RequestIDHeader, "rid")
			return &http.Response{StatusCode: http.StatusOK, Header: header, ContentLength: int64(len(body)), Body: ioutil.NopCloser(probe), Request: req}, nil
		}))
		resp, err := client.ConsumeLogs(&ConsumeLogsRequest{TopicID: "topic", Cursor: "start"})
		require.NoError(t, err)
		require.Equal(t, logs, resp.Logs)
		require.GreaterOrEqual(t, probe.firstRead, minConsumeResponseReadHint)
	})

	for _, tc := range []struct {
		name        string
		original    bool
		compression *string
		headers     map[string]string
		want        string
	}{
		{"invalid body raw size", false, portStringPtr(CompressLz4), map[string]string{tlsCountHeader: "1", rawBodySizeHeader: "not-a-number"}, "not-a-number"},
		{"invalid count", false, nil, map[string]string{tlsCountHeader: "bad-count"}, "bad-count"},
		{"invalid original flag", true, nil, map[string]string{tlsCountHeader: "1", tlsOriginalHeader: "maybe"}, "maybe"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := portNewClient(t, portRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				header := make(http.Header)
				for k, v := range tc.headers {
					header.Set(k, v)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: header, Body: ioutil.NopCloser(bytes.NewReader(nil)), Request: req}, nil
			}))
			_, err := client.ConsumeLogs(&ConsumeLogsRequest{TopicID: "topic", Cursor: "start", Original: tc.original, Compression: tc.compression})
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.want)
		})
	}
}

// Regression: this repeated-half LZ4 block failed in the v2 decoder under Go 1.24.
func TestPortLZ4RepeatedHalfCompatibility(t *testing.T) {
	sample := make([]byte, 4096)
	rand.New(rand.NewSource(1)).Read(sample[:2048])
	for i := range sample[:2048] {
		sample[i] = 32 + sample[i]%95
	}
	copy(sample[2048:], sample[:2048])

	want := &pb.LogGroupList{LogGroups: []*pb.LogGroup{{Logs: []*pb.Log{{
		Time:     1700000000123,
		Contents: []*pb.LogContent{{Key: "k", Value: string(sample)}},
	}}}}}
	raw, err := want.Marshal()
	require.NoError(t, err)
	compressed := portCompressLZ4(t, raw)

	ordinary, err := parseLogList(compressed, CompressLz4, int64(len(raw)), 1)
	require.NoError(t, err)
	require.Equal(t, want, ordinary)

	frame := &pb.RawLogGroupList{OriginLen: int32(len(raw)), CompressType: CompressLz4, Data: compressed}
	original, _, err := parseOriginalLogList(portEnvelope(t, frame), 1)
	require.NoError(t, err)
	require.Equal(t, want, original)

	_, err = lz4Decompress(compressed, int64(len(raw)+1))
	require.Error(t, err)
}

func TestOriginalResponseScratchGrowth(t *testing.T) {
	// All frames fit one 128 KiB class. Reversing them changes only the
	// order of growth, not the fields or the number of decoded objects.
	const n = 12
	var ascending, descending [n]*pb.RawLogGroupList
	for i := range ascending {
		block, _ := portLZ4Frame(t, "growth", (68+4*i)<<10, 1)
		ascending[i], descending[n-1-i] = block, block
	}
	allocs := func(blocks []*pb.RawLogGroupList) float64 {
		wire := portEnvelope(t, blocks...)
		want := &pb.LogGroupList{}
		for _, f := range blocks {
			page, err := GetLogGroupList(CompressLz4, int64(f.OriginLen), f.Data)
			require.NoError(t, err)
			want.LogGroups = append(want.LogGroups, page.LogGroups...)
		}
		got, invalid, err := parseOriginalLogList(wire, n)
		require.NoError(t, err)
		require.Empty(t, invalid)
		require.Equal(t, want, got)
		return testing.AllocsPerRun(10, func() {
			if _, _, err := parseOriginalLogList(wire, n); err != nil {
				t.Fatal(err)
			}
		})
	}
	// One exact first allocation, then at most one growth in this class.
	require.LessOrEqual(t, allocs(ascending[:]), allocs(descending[:])+1)
}

func TestOriginalLZ4ScratchCapacity(t *testing.T) {
	const first = 64 << 10
	const grown = 70 << 10
	frames := []*pb.RawLogGroupList{
		nil,
		{OriginLen: 104 << 10, CompressType: CompressZlib, Data: []byte{1}},
		{OriginLen: 112 << 10, CompressType: CompressLz4, LogCount: -1, Data: []byte{1}},
		{OriginLen: 120 << 10, CompressType: CompressLz4, LogCount: 1},
		{OriginLen: 96 << 10, CompressType: "LZ4", Data: []byte{1}},
		{OriginLen: 132 << 10, CompressType: CompressLz4, Data: []byte{1}},
		{OriginLen: 128 << 10, CompressType: CompressLz4, Data: []byte{1}},
	}
	require.Equal(t, grown, originalLZ4ScratchCap(0, grown, frames))
	require.Equal(t, 96<<10, originalLZ4ScratchCap(first, grown, frames))
	require.Equal(t, grown, originalLZ4ScratchCap(first, grown, nil))
	require.Equal(t, 8192, originalLZ4ScratchCap(4096, 8192, frames))
	require.Equal(t, 2<<20, originalLZ4ScratchCap(first, 2<<20, frames))
}

func BenchmarkOriginalResponseScratch(b *testing.B) {
	for _, tc := range []struct {
		name        string
		first, step int
	}{
		{"increasing", 64, 48}, {"decreasing", 784, -48}, {"equal", 424, 0},
	} {
		b.Run(tc.name, func(b *testing.B) {
			frames := make([]*pb.RawLogGroupList, 16)
			var raw int64
			for i := range frames {
				frames[i], _ = portLZ4Frame(b, "growth", (tc.first+i*tc.step)<<10, 1)
				raw += int64(frames[i].OriginLen)
			}
			wire := portEnvelope(b, frames...)
			b.SetBytes(raw)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				logs, _, err := parseOriginalLogList(wire, int64(len(frames)))
				if err != nil || len(logs.GetLogGroups()) != len(frames) {
					b.Fatal("failed to decode complete page", err)
				}
			}
		})
	}
}
