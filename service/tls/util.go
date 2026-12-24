package tls

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/gogo/protobuf/proto"
	lz4v4 "github.com/pierrec/lz4/v4"
	"github.com/volcengine/volc-sdk-golang/internal/pbscratch"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

func GetCallerFuncName(step int) string {
	// 1 = GetCallerFuncName()
	// 2 = Caller
	// 3 = Caller's caller
	pc, _, _, _ := runtime.Caller(step)
	return runtime.FuncForPC(pc).Name()
}

func CopyIncompressible(src, dst []byte) (int, error) {
	lLen, dn := len(src), len(dst)

	di := 0
	if lLen < 0xF {
		dst[di] = byte(lLen << 4)
	} else {
		dst[di] = 0xF0
		if di++; di == dn {
			return di, nil
		}
		lLen -= 0xF
		for ; lLen >= 0xFF; lLen -= 0xFF {
			dst[di] = 0xFF
			if di++; di == dn {
				return di, nil
			}
		}
		dst[di] = byte(lLen)
	}
	if di++; di+len(src) > dn {
		return di, nil
	}
	di += copy(dst[di:], src)
	return di, nil
}

// lz4CompressorPool reuses the hash-table-backed v4 block compressor. The
// returned compressed slices are always freshly allocated; pooled compressors
// never own the output buffer.
var lz4CompressorPool = sync.Pool{
	New: func() interface{} {
		return new(lz4v4.Compressor)
	},
}

func compressLZ4Block(src []byte) ([]byte, error) {
	out := make([]byte, lz4v4.CompressBlockBound(len(src)))
	c := lz4CompressorPool.Get().(*lz4v4.Compressor)
	n, err := c.CompressBlock(src, out)
	lz4CompressorPool.Put(c)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		n, _ = CopyIncompressible(src, out)
	}
	return out[:n], nil
}

// putLogsPBScratchPools holds one lazy pool per pbscratch tier.
var putLogsPBScratchPools [pbscratch.BucketCount]sync.Pool

// acquirePutLogsPBScratch returns a buffer sliced to size. When bucket is -1
// the buffer is an unpooled exact-size allocation and bufPtr is nil.
func acquirePutLogsPBScratch(size int) ([]byte, int, *[]byte) {
	index, capacity := pbscratch.Bucket(size)
	if index < 0 {
		if size <= 0 {
			return []byte{}, -1, nil
		}
		return make([]byte, size), -1, nil
	}
	bufPtr, _ := putLogsPBScratchPools[index].Get().(*[]byte)
	if bufPtr == nil {
		buf := make([]byte, capacity)
		bufPtr = &buf
	}
	return (*bufPtr)[:size], index, bufPtr
}

func releasePutLogsPBScratch(bucket int, bufPtr *[]byte) {
	if bucket >= 0 && bufPtr != nil {
		putLogsPBScratchPools[bucket].Put(bufPtr)
	}
}

func GetPutLogsBody(compressType string, logGroupList *pb.LogGroupList) ([]byte, int, error) {
	if logGroupList == nil {
		return nil, -1, proto.ErrNil
	}

	var (
		out       []byte
		rawLength int
		body      []byte
		err       error
	)

	isCompressed := compressType == CompressLz4 || compressType == CompressZlib

	if isCompressed {
		size := logGroupList.Size()
		if size == 0 {
			body = []byte{}
		} else {
			scratch, bucket, bufPtr := acquirePutLogsPBScratch(size)
			defer releasePutLogsPBScratch(bucket, bufPtr)
			n, marshalErr := logGroupList.MarshalToSizedBuffer(scratch)
			if marshalErr != nil {
				return nil, -1, marshalErr
			}
			body = scratch[size-n : size]
		}
	} else {
		body, err = proto.Marshal(logGroupList)
		if err != nil {
			return nil, -1, err
		}
	}

	rawLength = len(body)

	switch compressType {
	case CompressLz4:
		out, err = compressLZ4Block(body)
		if err != nil {
			return nil, -1, err
		}
		return out, rawLength, nil
	case CompressZlib:
		out, _, err = ZLibCompress(body)
		if err != nil {
			return nil, -1, err
		}
		return out, rawLength, nil
	default:
		return body, rawLength, nil
	}
}

func GetWebTracksBody(compressType string, request *WebTracksRequest) ([]byte, int, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return nil, -1, err
	}
	rawLength := len(body)

	switch compressType {
	case CompressLz4:
		out, err := compressLZ4Block(body)
		if err != nil {
			return nil, -1, err
		}
		return out, rawLength, nil
	default:
		return body, rawLength, nil
	}
}

func GetLogsFromMap(logTime int64, logMap map[string]string) *pb.Log {
	log := &pb.Log{
		Time: logTime,
	}

	for k, v := range logMap {
		log.Contents = append(log.Contents, &pb.LogContent{Key: k, Value: v})
	}

	return log
}

func ReplaceWhiteSpaceCharacter(str string) string {
	replaceMap := map[string]string{"\r": "\\r", "\n": "\\n", "\t": "\\t"}
	for origin, new := range replaceMap {
		str = strings.ReplaceAll(str, origin, new)
	}
	return str
}

func ZLibCompress(input []byte) ([]byte, int, error) {
	var in bytes.Buffer

	w := zlib.NewWriter(&in)

	n, err := w.Write(input)
	if err != nil {
		return nil, -1, err
	}

	_ = w.Close()

	return in.Bytes(), n, nil
}

func GoWithRecovery(f func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				fmt.Printf("panic happens: %v, stack: %s", r, string(debug.Stack()))
			}
		}()
		f()
	}()
}
