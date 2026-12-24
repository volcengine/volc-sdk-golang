package tls

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"math/rand"
	"strings"
	"sync"
	"testing"

	"github.com/gogo/protobuf/proto"
	lz4v4 "github.com/pierrec/lz4/v4"
	"github.com/stretchr/testify/require"
	"github.com/volcengine/volc-sdk-golang/internal/pbscratch"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

func portLogList(n int, bad bool) *pb.LogGroupList {
	g := &pb.LogGroup{Logs: []*pb.Log{{Time: 1710000000000}}}
	if bad {
		r := rand.New(rand.NewSource(0x5eed))
		raw := make([]byte, n)
		_, _ = r.Read(raw)
		g.Logs[0].Contents = []*pb.LogContent{{Key: "raw", Value: string(raw)}}
		return &pb.LogGroupList{LogGroups: []*pb.LogGroup{g}}
	}
	p := "tls-port-pool-line-"
	v := strings.Repeat(p, n/len(p)+1)
	if len(v) > n {
		v = v[:n]
	}
	g.Source, g.FileName = "127.0.0.1", "/var/log/port.log"
	g.Logs[0].Contents = []*pb.LogContent{{Key: "seq", Value: "0"}, {Key: "msg", Value: v}}
	return &pb.LogGroupList{LogGroups: []*pb.LogGroup{g}}
}

func portDecode(ct string, p []byte, n int) ([]byte, error) {
	if ct == CompressLz4 {
		dst := make([]byte, n)
		m, err := lz4v4.UncompressBlock(p, dst)
		return dst[:m], err
	}
	if ct == CompressZlib {
		r, err := zlib.NewReader(bytes.NewReader(p))
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return ioutil.ReadAll(r)
	}
	return p, nil
}
func portMustDecode(t *testing.T, ct string, p []byte, n int) []byte {
	t.Helper()
	d, err := portDecode(ct, p, n)
	require.NoError(t, err)
	return d
}
func portCheckBody(t *testing.T, ct string, list *pb.LogGroupList, wire []byte) {
	t.Helper()
	out, n, err := GetPutLogsBody(ct, list)
	require.NoError(t, err)
	require.Equal(t, len(wire), n)
	if ct == CompressLz4 && len(wire) == 0 {
		require.Equal(t, []byte{0}, out)
	}
	require.Equal(t, wire, portMustDecode(t, ct, out, n))
}
func TestPortPutLogsBodyNilSemantics(t *testing.T) {
	for _, ct := range []string{CompressLz4, CompressZlib, CompressNone, ""} {
		body, n, err := GetPutLogsBody(ct, nil)
		require.Equal(t, proto.ErrNil, err, ct)
		require.Nil(t, body)
		require.Equal(t, -1, n)
	}
}
func TestPortPutLogsBodyScratchPoolBoundaries(t *testing.T) {
	// Pinned thresholds for the shared fine-grained rule: exact tier caps
	// and the first size that rounds up into the next tier.
	for _, tc := range []struct {
		n, wantIndex, wantCap int
	}{
		{0, -1, 0},
		{1, -1, 1},
		{pbscratch.MinCapacity - 1, -1, pbscratch.MinCapacity - 1},
		{pbscratch.MinCapacity, 0, pbscratch.MinCapacity},
		{pbscratch.MinCapacity + 1, 1, 80},
		{80, 1, 80},
		{81, 2, 96},
		{112, 3, 112},
		{113, 4, 128},
		{128, 4, 128},
		{65536, 40, 65536},
		{65537, 41, 81920},
		{81920, 41, 81920},
		{81921, 42, 98304},
		{1 << 20, pbscratch.BucketCount - 1, 1 << 20},
		{(1 << 20) + 1, -1, (1 << 20) + 1},
	} {
		wantIndex, wantCap := pbscratch.Bucket(tc.n)
		require.Equal(t, tc.wantIndex, wantIndex, "pbscratch.Bucket index n=%d", tc.n)
		require.Equal(t, tc.wantCap, wantCap, "pbscratch.Bucket cap n=%d", tc.n)
		require.Equal(t, tc.wantCap, pbscratch.Capacity(tc.n), "pbscratch.Capacity n=%d", tc.n)

		buf, bucket, ptr := acquirePutLogsPBScratch(tc.n)
		require.Equal(t, tc.wantIndex, bucket, "acquire bucket n=%d", tc.n)
		require.Len(t, buf, tc.n)
		require.Equal(t, tc.wantCap, cap(buf), "real borrowed cap n=%d", tc.n)
		if tc.n > 0 {
			buf[0], buf[tc.n-1] = 0xAB, 0xCD
		}
		releasePutLogsPBScratch(bucket, ptr)
	}
}

func TestPortPutLogsBodyScratchTiersAreUniqueAndOrdered(t *testing.T) {
	// Walk every tier: the queried size is the previous real capacity plus
	// one, so each boundary is checked against the rule without a table.
	size, prevCap := pbscratch.MinCapacity, 0
	for i := 0; i < pbscratch.BucketCount; i++ {
		index, capacity := pbscratch.Bucket(size)
		require.Equal(t, i, index, "size %d", size)
		require.Greater(t, capacity, prevCap)
		exactIndex, exactCap := pbscratch.Bucket(capacity)
		require.Equal(t, i, exactIndex)
		require.Equal(t, capacity, exactCap)
		if i > 0 {
			belowIndex, belowCap := pbscratch.Bucket(capacity - 1)
			require.Equal(t, i, belowIndex)
			require.Equal(t, capacity, belowCap)
		}
		prevCap, size = capacity, capacity+1
	}
	require.Equal(t, pbscratch.MaxCapacity, prevCap)
}

func TestPortPutLogsBodyRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		n    int // -1 => empty LogGroupList
		bad  bool
	}{
		{"empty", -1, false}, {"small", 128, false}, {"b1", 5000, false}, {"b2", 20000, false},
		{"b3", 80000, false}, {"b4", 300000, false}, {"b5", 600000, false}, {"big", 1100000, false},
		{"incompressible", 64 << 10, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			list := &pb.LogGroupList{}
			if tc.n >= 0 {
				list = portLogList(tc.n, tc.bad)
			}
			wire, err := proto.Marshal(list)
			require.NoError(t, err)
			for _, ct := range []string{CompressLz4, CompressZlib, CompressNone} {
				portCheckBody(t, ct, list, wire)
			}
		})
	}
}
func TestPortPutLogsBodyCrossBatchOwnership(t *testing.T) {
	lens := []int{64, 5000, 20000, 80000, 300000, 600000, 1100000} // one per bucket + oversized
	type batch struct {
		list      *pb.LogGroupList
		wire, out []byte
		raw       int
	}
	bs := make([]batch, len(lens))
	for i, n := range lens {
		list := portLogList(n, false)
		wire, _ := proto.Marshal(list)
		out, raw, err := GetPutLogsBody(CompressLz4, list)
		require.NoError(t, err)
		bs[i] = batch{list, wire, out, raw}
	}
	for i, b := range bs { // retained returns: aliasing would fail here
		require.Equal(t, b.wire, portMustDecode(t, CompressLz4, b.out, b.raw), "batch %d aliased", i)
		for j := range b.out {
			b.out[j] ^= 0xff
		} // mutation must not poison the pool
	}
	for i, b := range bs {
		out, raw, err := GetPutLogsBody(CompressLz4, b.list)
		require.NoError(t, err)
		require.Equal(t, b.raw, raw)
		require.Equal(t, b.wire, portMustDecode(t, CompressLz4, out, raw), "batch %d corrupted", i)
	}
}

func TestPortWebTracksBodyJSONRoundTrip(t *testing.T) {
	check := func(ct string, req *WebTracksRequest, want []byte) {
		out, n, err := GetWebTracksBody(ct, req)
		require.NoError(t, err)
		require.Equal(t, len(want), n)
		require.Equal(t, want, portMustDecode(t, ct, out, n))
	}
	req := &WebTracksRequest{TopicID: "t", ProjectID: "p", Source: "web", Logs: []map[string]string{
		{"idx": "0", "msg": strings.Repeat("webtracks-json-line-", 64)},
		{"idx": "1", "msg": strings.Repeat("another-json-value-", 32)},
	}}
	want, _ := json.Marshal(req)
	check(CompressLz4, req, want)
	check(CompressNone, req, want)
	r := rand.New(rand.NewSource(7)) // high-entropy valid UTF-8 JSON
	buf := make([]byte, 64<<10)
	for i := range buf {
		buf[i] = byte(33 + r.Intn(94))
	}
	rq := &WebTracksRequest{TopicID: "t", ProjectID: "p", Logs: []map[string]string{{"msg": string(buf)}}}
	rw, _ := json.Marshal(rq)
	check(CompressLz4, rq, rw)
	for _, empty := range []*WebTracksRequest{{TopicID: "t"}, nil} {
		ew, _ := json.Marshal(empty) // empty JSON shape and historical "null"
		check(CompressLz4, empty, ew)
	}
}

func TestPortConcurrentPoolReuse(t *testing.T) {
	lists := []*pb.LogGroupList{
		portLogList(128, false), portLogList(20000, false), portLogList(300000, false),
		portLogList(1100000, false), portLogList(64<<10, true),
	}
	want := make([][]byte, len(lists))
	for i, l := range lists {
		want[i], _ = proto.Marshal(l)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 4) // workers report; only the main goroutine asserts
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i, l := range lists {
				ct := CompressLz4
				if (w+i)%2 == 0 {
					ct = CompressZlib
				}
				out, n, err := GetPutLogsBody(ct, l)
				if err != nil {
					errs <- err
					return
				}
				dec, derr := portDecode(ct, out, n)
				if derr != nil || !bytes.Equal(dec, want[i]) {
					errs <- fmt.Errorf("w=%d i=%d ct=%s: %v", w, i, ct, derr)
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
}

func BenchmarkPortPutLogsBodySmallBatch(b *testing.B) {
	list := portLogList(980, false)
	if _, _, err := GetPutLogsBody(CompressLz4, list); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, _, err := GetPutLogsBody(CompressLz4, list)
		if err != nil {
			b.Fatal(err)
		}
		_ = out
	}
}
