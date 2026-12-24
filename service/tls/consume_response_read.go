package tls

import (
	"bytes"
	"io"
	"io/ioutil"
	"net/http"
	"strconv"
	"strings"
)

const (
	minConsumeResponseReadHint = 16 << 10
	maxConsumeResponseReadHint = 1 << 20
)

// readConsumeResponseBody reads the body of a successful ConsumeLogs /
// ConsumeOriginalLogs response. When a trustworthy size hint lands in the
// [16KiB, 1MiB] window it preallocates a bounded buffer before reading.
// Gzip responses and small known lengths retain the existing read path.
func readConsumeResponseBody(path string, resp *http.Response) ([]byte, error) {
	if resp.Uncompressed || strings.EqualFold(strings.TrimSpace(resp.Header.Get("Content-Encoding")), CompressGz) {
		return ioutil.ReadAll(resp.Body)
	}

	sizeHint := resp.ContentLength
	if path == PathConsumeOriginalLogs {
		// Match ConsumeLogs' accepted boolean values; it reports invalid flags.
		if original, _ := strconv.ParseBool(resp.Header.Get(tlsOriginalHeader)); original && sizeHint < 0 {
			// For Original responses the server writes the envelope as-is, even
			// when the embedded blocks are compressed and HTTP uses chunking.
			// Only a chunked response (no Content-Length) may fall back to the
			// raw body size header.
			if originalSize, err := strconv.ParseInt(resp.Header.Get(rawBodySizeHeader), 10, 64); err == nil {
				sizeHint = originalSize
			}
		}
	}

	if sizeHint < 0 || sizeHint > maxConsumeResponseReadHint {
		if format := resp.Header.Get("x-tls-log-data-type"); format != "" && format != "PB" {
			return ioutil.ReadAll(resp.Body)
		}
		return readConsumePBChunks(resp.Body)
	}
	if sizeHint < minConsumeResponseReadHint {
		return ioutil.ReadAll(resp.Body)
	}

	var responseBody bytes.Buffer
	// Leave room for ReadFrom to observe EOF without growing at the hint.
	responseBody.Grow(int(sizeHint) + bytes.MinRead)
	if _, err := responseBody.ReadFrom(resp.Body); err != nil {
		return nil, err
	}
	return responseBody.Bytes(), nil
}

// For missing or excessive hints, grow from bytes actually read. Like
// io.ReadAll in Go 1.26, join once at EOF, but bound each temporary chunk.
func readConsumePBChunks(r io.Reader) ([]byte, error) {
	const maxChunk = 256 << 10
	chunks := make([][]byte, 0, 8)
	buf := make([]byte, bytes.MinRead)
	used, next := 0, bytes.MinRead/2
	for {
		n, err := r.Read(buf[used:])
		used += n
		if err != nil {
			if err != io.EOF {
				return nil, err
			}
			if len(chunks) == 0 {
				return buf[:used], nil
			}
			return bytes.Join(append(chunks, buf[:used]), nil), nil
		}
		if used < len(buf) {
			continue
		}
		chunks = append(chunks, buf)
		buf = make([]byte, next)
		used = 0
		next += next / 2
		if next > maxChunk {
			next = maxChunk
		}
	}
}
