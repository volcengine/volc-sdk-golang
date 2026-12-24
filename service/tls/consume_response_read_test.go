package tls

import (
	"bytes"
	"io"
	"io/ioutil"
	"net/http"
	"strconv"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"
)

type consumeChunkProbe struct {
	*bytes.Reader
	largest  int
	finalErr error
}

func (p *consumeChunkProbe) Read(dst []byte) (int, error) {
	if len(dst) > p.largest {
		p.largest = len(dst)
	}
	n, err := p.Reader.Read(dst)
	if p.Len() == 0 && p.finalErr != nil {
		return n, p.finalErr
	}
	return n, err
}

func TestConsumeLargeResponseFallback(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 384<<10)
	for _, tc := range []struct {
		name, path string
		length     int64
		finalErr   error
	}{
		{"unknown length", PathConsumeLogs, -1, nil},
		{"ordinary above hint", PathConsumeLogs, int64(len(data)), io.EOF},
		{"chunked original above hint", PathConsumeOriginalLogs, -1, nil},
		{"error with last bytes", PathConsumeOriginalLogs, -1, io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := make(http.Header)
			h.Set(rawBodySizeHeader, strconv.Itoa(len(data)))
			if tc.path == PathConsumeOriginalLogs {
				h.Set(tlsOriginalHeader, "true")
			}
			p := &consumeChunkProbe{Reader: bytes.NewReader(data), finalErr: tc.finalErr}
			resp := &http.Response{StatusCode: http.StatusOK, ContentLength: tc.length, Header: h, Body: ioutil.NopCloser(p)}
			body, err := readConsumeResponseBody(tc.path, resp)
			require.Zero(t, p.Len())
			if tc.finalErr == io.ErrUnexpectedEOF {
				require.Equal(t, io.ErrUnexpectedEOF, err)
				require.True(t, body == nil, "read error returned a partial page")
			} else {
				require.NoError(t, err)
				require.True(t, bytes.Equal(data, body), "body changed during chunked read")
			}
			require.LessOrEqual(t, p.largest, 256<<10)
		})
	}
}

func TestConsumeReadChunkBoundaries(t *testing.T) {
	read := func(r io.Reader) ([]byte, error) {
		return readConsumeResponseBody(PathConsumeLogs, &http.Response{
			StatusCode: http.StatusOK, ContentLength: -1, Body: ioutil.NopCloser(r),
		})
	}
	for _, size := range []int{0, 1, 511, 512, 513, 768, 769, 64<<10 + 1} {
		data := bytes.Repeat([]byte{0x42}, size)
		got, err := read(iotest.HalfReader(bytes.NewReader(data)))
		require.NoError(t, err)
		require.Equal(t, data, got)
	}
	// A full chunk can arrive together with a terminal non-EOF error.
	for _, size := range []int{512, 768} {
		data := bytes.Repeat([]byte{0x42}, size)
		for _, end := range []error{io.EOF, io.ErrUnexpectedEOF} {
			p := &consumeChunkProbe{Reader: bytes.NewReader(data), finalErr: end}
			got, err := read(p)
			if end == io.EOF {
				require.NoError(t, err)
				require.Equal(t, data, got)
			} else {
				require.Equal(t, end, err)
				require.Nil(t, got)
			}
		}
	}
}

func BenchmarkConsumeResponseRead(b *testing.B) {
	for _, tc := range []struct {
		name string
		size int
		hint int64
	}{
		{"unknown_1KiB", 1 << 10, -1},
		{"unknown_64KiB", 64 << 10, -1},
		{"hint_1MiB", 1 << 20, 1 << 20},
		{"above_1MiB", 1<<20 + 1, 1<<20 + 1},
		{"unknown_6MiB", 6 << 20, -1},
		{"above_20MiB", 21 << 20, 21 << 20},
	} {
		b.Run(tc.name, func(b *testing.B) {
			data := bytes.Repeat([]byte("x"), tc.size)
			resp := &http.Response{StatusCode: http.StatusOK, ContentLength: tc.hint}
			b.SetBytes(int64(tc.size))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				resp.Body = ioutil.NopCloser(bytes.NewReader(data))
				buf, err := readConsumeResponseBody(PathConsumeLogs, resp)
				if err != nil || len(buf) != tc.size {
					b.Fatalf("length=%d err=%v", len(buf), err)
				}
			}
		})
	}
}
