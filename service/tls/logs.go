package tls

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"math/bits"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gogo/protobuf/proto"
	lz4v4 "github.com/pierrec/lz4/v4"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

const (
	rawBodySizeHeader = "x-tls-bodyrawsize"
	tlsCountHeader    = "x-tls-count"
	tlsOriginalHeader = "x-tls-original"
	tlsCursorHeader   = "x-tls-cursor"
)

func (c *LsClient) PutLogs(request *PutLogsRequest) (r *CommonResponse, e error) {
	if err := request.CheckValidation(); err != nil {
		return nil, NewClientError(err)
	}

	var (
		logCnt           int
		minLogTime       int64
		maxLogTime       int64
		statsInitialized bool
		logGroups        []*pb.LogGroup
	)
	useProvidedStats := request.LogCount != nil && request.EarliestLogTime != nil && request.LatestLogTime != nil

	for _, logGroup := range request.LogBody.LogGroups {
		if len(logGroup.Logs) == 0 {
			continue
		}

		logGroups = append(logGroups, logGroup)

		for _, log := range logGroup.Logs {
			if log.Time <= 0 {
				now := time.Now().UnixNano()
				log.Time = now / int64(1e6)
				if request.EnableNanosecond && log.OptionalTimeNs == nil {
					log.OptionalTimeNs = &pb.Log_TimeNs{TimeNs: uint32(now % int64(1e6))}
				}
			}

			logCnt++
			if !useProvidedStats {
				normalizedTime := log.Time
				if log.Time > 0 && log.Time < int64(1e10) {
					normalizedTime = log.Time * 1000
				} else if log.Time >= int64(1e15) {
					normalizedTime = log.Time / int64(1e6)
				}
				if !statsInitialized {
					minLogTime = normalizedTime
					maxLogTime = normalizedTime
					statsInitialized = true
					continue
				}
				if normalizedTime >= maxLogTime {
					maxLogTime = normalizedTime
				}
				if normalizedTime <= minLogTime {
					minLogTime = normalizedTime
				}
			}
		}
	}
	if len(logGroups) == 0 {
		return nil, nil
	}
	request.LogBody.LogGroups = logGroups

	params := map[string]string{
		"TopicId": request.TopicID,
	}

	if request.CompressType == "" {
		request.CompressType = CompressLz4
	}

	bodyBytes, originalLength, err := GetPutLogsBody(request.CompressType, request.LogBody)
	if err != nil {
		return nil, err
	}

	headers := map[string]string{
		rawBodySizeHeader:    strconv.Itoa(originalLength),
		"Content-Type":       "application/x-protobuf",
		"x-tls-hashkey":      request.HashKey,
		"x-tls-compresstype": request.CompressType,
	}
	if useProvidedStats {
		headers["log-count"] = strconv.Itoa(*request.LogCount)
		headers["earliest-log-time"] = strconv.FormatInt(*request.EarliestLogTime, 10)
		headers["latest-log-time"] = strconv.FormatInt(*request.LatestLogTime, 10)
	} else {
		headers["log-count"] = strconv.Itoa(logCnt)
		headers["earliest-log-time"] = strconv.FormatInt(minLogTime, 10)
		headers["latest-log-time"] = strconv.FormatInt(maxLogTime, 10)
	}

	rawResponse, err := c.requestWithContext(context.Background(), http.MethodPost, PathPutLogs, params, c.assembleHeader(request.CommonRequest, headers), bodyBytes, 3)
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

	if rawResponse.StatusCode != http.StatusOK {
		return nil, errors.New(string(responseBody))
	}

	response := &CommonResponse{}
	response.FillRequestId(rawResponse)

	return response, nil
}

func (c *LsClient) PutLogsV2(request *PutLogsV2Request) (r *CommonResponse, e error) {
	if len(request.Logs) == 0 {
		return nil, nil
	}
	var realRequest = &PutLogsRequest{
		TopicID:          request.TopicID,
		HashKey:          request.HashKey,
		CompressType:     request.CompressType,
		EnableNanosecond: request.EnableNanosecond,
	}
	realRequest.LogBody = &pb.LogGroupList{
		LogGroups: []*pb.LogGroup{
			{
				Source:   request.Source,
				FileName: request.FileName,
				Logs: func() []*pb.Log {
					var v = make([]*pb.Log, 0)
					for i := range request.Logs {
						var log = &pb.Log{}
						log.Time = request.Logs[i].Time
						if request.Logs[i].TimeNs != nil {
							log.OptionalTimeNs = &pb.Log_TimeNs{TimeNs: *request.Logs[i].TimeNs}
						}
						for _, logValue := range request.Logs[i].Contents {
							log.Contents = append(log.Contents, &pb.LogContent{
								Key:   logValue.Key,
								Value: logValue.Value,
							})
						}
						v = append(v, log)
					}
					return v
				}(),
			},
		},
	}
	return c.PutLogs(realRequest)
}

func lz4Decompress(input []byte, rawLength int64) ([]byte, error) {
	if rawLength < 0 {
		return nil, fmt.Errorf("invalid originSize %d", rawLength)
	}
	decompressedBuffer := make([]byte, rawLength)
	n, err := lz4v4.UncompressBlock(input, decompressedBuffer)
	if err != nil {
		return nil, err
	}
	if int64(n) != rawLength {
		return nil, fmt.Errorf("lz4 decompressed size %d does not match originSize %d", n, rawLength)
	}

	return decompressedBuffer, nil
}

func ZLibDecompress(input []byte, rawLength int64) ([]byte, error) {
	if rawLength < 0 || int64(int(rawLength)) != rawLength {
		return nil, fmt.Errorf("invalid zlib raw length %d", rawLength)
	}
	zlibReader, err := zlib.NewReader(bytes.NewReader(input))
	if err != nil {
		return nil, err
	}
	defer zlibReader.Close()

	outputBuffer := make([]byte, rawLength)
	if _, err = io.ReadFull(zlibReader, outputBuffer); err != nil {
		return nil, err
	}
	// ReadFull discards an error returned alongside the last requested byte.
	// Consume the trailer too, checking the checksum and the exact size.
	var extra [1]byte
	if _, err = io.ReadFull(zlibReader, extra[:]); err != io.EOF {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("decoded zlib data exceeds raw length %d", rawLength)
	}
	return outputBuffer, nil
}

func parseOriginalLogList(input []byte, count int64) (*pb.LogGroupList, []InvalidOriginalFrame, error) {
	ret := &pb.LogGroupList{LogGroups: make([]*pb.LogGroup, 0)}
	blocks, err := unmarshalOriginalPBBlocks(input)
	if err != nil {
		return nil, nil, &Error{HTTPCode: -1, Code: ErrInvalidContent, Message: err.Error()}
	}
	if frames := len(blocks); int64(frames) != count {
		return nil, nil, &Error{
			HTTPCode: -1,
			Code:     ErrInvalidContent,
			Message:  fmt.Sprintf("original log frame count %d does not match response count %d", frames, count),
		}
	}
	// One decoder owns the LZ4 scratch for this whole response; Deserialize
	// copies the decoded protobuf fields, so its buffer is safe to reuse.
	decoder := &originalFrameDecoder{}
	var invalid []InvalidOriginalFrame
	for i, rawList := range blocks {
		lgList, errInner := decoder.decode(rawList, blocks[i+1:])
		if errInner != nil {
			if err == nil {
				err = &Error{HTTPCode: -1, Code: ErrInvalidContent, Message: errInner.Error()}
			}
			invalid = append(invalid, InvalidOriginalFrame{
				Index: i, Cursor: rawList.Cursor, CompressType: rawList.CompressType,
				OriginLen: rawList.OriginLen, LogCount: rawList.LogCount, Err: errInner,
			})
			continue
		}
		// Append frame fields only when the group has no tag with the same key.
		if len(rawList.ExtendFields) > 0 {
			for _, group := range lgList.LogGroups {
				existingKeys := make(map[string]struct{}, len(group.LogTags))
				for _, tag := range group.LogTags {
					existingKeys[tag.Key] = struct{}{}
				}
				for key, value := range rawList.ExtendFields {
					if _, exists := existingKeys[key]; exists {
						continue
					}
					group.LogTags = append(group.LogTags, &pb.LogTag{Key: key, Value: value})
				}
			}
		}
		ret.LogGroups = append(ret.LogGroups, lgList.LogGroups...)
	}
	return ret, invalid, err
}

// originalFrameDecoder decodes the frames of one Original response. Its scratch
// buffer is reused by every LZ4 frame; Deserialize copies the decoded fields,
// so a later frame may overwrite the buffer safely.
type originalFrameDecoder struct {
	scratch []byte
}

func (d *originalFrameDecoder) decode(frame *pb.RawLogGroupList, remaining []*pb.RawLogGroupList) (*pb.LogGroupList, error) {
	if frame.LogCount < 0 {
		return nil, fmt.Errorf("invalid original log count %d", frame.LogCount)
	}
	size := int(frame.OriginLen)
	if size < 0 {
		return nil, fmt.Errorf("invalid original log frame origin length %d", size)
	}
	if size > 0 && len(frame.Data) == 0 {
		return nil, fmt.Errorf("original log frame has no data for origin length %d", size)
	}
	data := frame.Data
	switch strings.ToLower(frame.CompressType) {
	case CompressLz4:
		decoded, err := d.decodeLZ4(data, size, remaining)
		if err != nil {
			return nil, fmt.Errorf("decompress original lz4 log frame: %w", err)
		}
		data = decoded
	case CompressZlib:
		decoded, err := ZLibDecompress(data, int64(size))
		if err != nil {
			return nil, fmt.Errorf("decompress original zlib log frame: %w", err)
		}
		data = decoded
	}
	if size > 0 && len(data) != size {
		return nil, fmt.Errorf("original log frame size %d does not match origin length %d", len(data), size)
	}
	logs, err := Deserialize(data)
	if err != nil || frame.LogCount <= 0 {
		return logs, err
	}
	for _, group := range logs.LogGroups {
		if len(group.GetLogs()) != 0 {
			return logs, nil
		}
	}
	return nil, fmt.Errorf("original log frame has no logs for log count %d", frame.LogCount)
}

// Only grow ahead within the current power-of-two size class. Keep the
// first allocation exact and never reserve space for a larger class.
func originalLZ4ScratchCap(previous, size int, remaining []*pb.RawLogGroupList) int {
	if previous == 0 || size < 64<<10 || size > 1<<20 {
		return size
	}
	limit := 1 << bits.Len(uint(size-1))
	for _, block := range remaining {
		if block == nil || int(block.OriginLen) <= size {
			continue
		}
		if block.LogCount < 0 || len(block.Data) == 0 || !strings.EqualFold(block.CompressType, CompressLz4) {
			continue
		}
		if int(block.OriginLen) > limit {
			break
		}
		size = int(block.OriginLen)
	}
	return size
}

// decodeLZ4 decompresses one LZ4 block into the reused scratch. The buffer is
// zeroed before every use so a corrupt block cannot observe bytes left by an
// earlier, larger frame. The returned bytes alias the scratch and are only
// valid until the next decode call; callers must finish deserializing first.
func (d *originalFrameDecoder) decodeLZ4(input []byte, size int, remaining []*pb.RawLogGroupList) ([]byte, error) {
	if cap(d.scratch) < size {
		d.scratch = make([]byte, size, originalLZ4ScratchCap(cap(d.scratch), size, remaining))
	} else {
		d.scratch = d.scratch[:size]
		for i := range d.scratch {
			d.scratch[i] = 0
		}
	}
	n, err := lz4v4.UncompressBlock(input, d.scratch)
	if err != nil {
		return nil, err
	}
	if n != size {
		return nil, fmt.Errorf("lz4 decompressed size %d does not match origin length %d", n, size)
	}
	return d.scratch[:n], nil
}

func Decompress(compress string, originLen int64, logData []byte) (bodyBytes []byte, err error) {
	switch compress {
	case CompressLz4:
		bodyBytes, err = lz4Decompress(logData, originLen)
		if err != nil {
			return nil, fmt.Errorf("decompress lz4 log error, originSize %v, %v", originLen, err)
		}
	case CompressZlib:
		bodyBytes, err = ZLibDecompress(logData, originLen)
		if err != nil {
			return nil, fmt.Errorf("decompress zlib log error, originSize %v, %v", originLen, err)
		}
	default:
		bodyBytes = logData
	}
	return
}

func Deserialize(input []byte) (*pb.LogGroupList, error) {
	logs := &pb.LogGroupList{}
	if err := proto.Unmarshal(input, logs); err != nil {
		return nil, err
	}
	return logs, nil
}

func GetLogGroupList(compress string, originLen int64, logData []byte) (*pb.LogGroupList, error) {
	bodyBytes, err := Decompress(compress, originLen, logData)
	if err != nil {
		return nil, err
	}

	return Deserialize(bodyBytes)
}

func parseLogList(input []byte, compression string, rawSize, count int64) (*pb.LogGroupList, error) {
	var list *pb.LogGroupList
	if len(input) == 0 && rawSize > 0 {
		return nil, &Error{HTTPCode: -1, Code: ErrInvalidContent,
			Message: fmt.Sprintf("empty log page for raw size %d", rawSize)}
	}
	if len(input) != 0 {
		if rawSize < 0 && (compression == CompressLz4 || compression == CompressZlib) {
			return nil, fmt.Errorf("invalid log body raw size %d", rawSize)
		}
		var err error
		list, err = GetLogGroupList(compression, rawSize, input)
		if err != nil {
			return nil, err
		}
	}
	if groups := len(list.GetLogGroups()); int64(groups) != count {
		return nil, &Error{
			HTTPCode: -1,
			Code:     ErrInvalidContent,
			Message:  fmt.Sprintf("log group count %d does not match response count %d", groups, count),
		}
	}
	return list, nil
}

func (c *LsClient) ConsumeLogs(request *ConsumeLogsRequest) (r *ConsumeLogsResponse, e error) {
	if err := request.CheckValidation(); err != nil {
		return nil, NewClientError(err)
	}

	params := map[string]string{
		"TopicId": request.TopicID,
		"ShardId": strconv.Itoa(request.ShardID),
	}

	headers := map[string]string{
		"Content-Type": "application/json",
	}

	if request.ConsumerGroupName != nil {
		headers["ConsumerGroupName"] = *request.ConsumerGroupName
	}

	if request.ConsumerName != nil {
		headers["ConsumerName"] = *request.ConsumerName
	}

	reqBody := map[string]interface{}{
		"Cursor": request.Cursor,
	}
	if request.ProcessorID != "" {
		reqBody["ProcessorId"] = request.ProcessorID
	}

	if request.EndCursor != nil {
		reqBody["EndCursor"] = *request.EndCursor
	}

	if request.LogGroupCount != nil {
		reqBody["LogGroupCount"] = *request.LogGroupCount
	}
	if request.LogCount != nil {
		reqBody["LogCount"] = *request.LogCount
	}
	if request.LogSize != nil {
		reqBody["Size"] = *request.LogSize
	}

	if request.Compression != nil {
		reqBody["Compression"] = *request.Compression
	}

	bytesBody, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	path := PathConsumeLogs
	if request.Original {
		path = PathConsumeOriginalLogs
	}

	rawResponse, err := c.Request(http.MethodGet, path, params, c.assembleHeader(request.CommonRequest, headers), bytesBody)
	if err != nil {
		return nil, err
	}
	defer rawResponse.Body.Close()

	responseBody, err := readConsumeResponseBody(path, rawResponse)
	if err != nil {
		return nil, err
	}

	if rawResponse.StatusCode != http.StatusOK {
		return nil, errors.New(string(responseBody))
	}

	response := &ConsumeLogsResponse{}
	response.FillRequestId(rawResponse)
	response.Cursor = rawResponse.Header.Get(tlsCursorHeader)

	var original bool
	if request.Original {
		original, err = strconv.ParseBool(rawResponse.Header.Get(tlsOriginalHeader))
		if err != nil {
			return nil, err
		}
	}

	format := rawResponse.Header.Get("x-tls-log-data-type")
	if request.Original && format != "" && format != "PB" {
		return nil, &Error{HTTPCode: -1, Code: "ClientError", RequestID: response.RequestID,
			Message: fmt.Sprintf("unsupported original log format %q", format)}
	}
	parsedCount, err := strconv.ParseInt(rawResponse.Header.Get(tlsCountHeader), 10, 64)
	if err != nil {
		if original {
			return response, &Error{HTTPCode: -1, Code: ErrInvalidContent, Message: err.Error(), RequestID: response.RequestID}
		}
		return nil, err
	}
	response.Count = int(parsedCount)
	var list *pb.LogGroupList
	if original {
		// Only Original has an uncompressed envelope of individually encoded
		// frames. Validate the page before trusting any frame or its cursor.
		_, present := rawResponse.Header[http.CanonicalHeaderKey(rawBodySizeHeader)]
		if request.Compression != nil || present {
			header := rawResponse.Header.Get(rawBodySizeHeader)
			size, sizeErr := strconv.ParseInt(header, 10, 64)
			if sizeErr != nil || size != int64(len(responseBody)) {
				return response, &Error{HTTPCode: -1, Code: ErrInvalidContent, RequestID: response.RequestID,
					Message: fmt.Sprintf("invalid %s %q for original page of %d bytes", rawBodySizeHeader, header, len(responseBody))}
			}
		}
		list, response.InvalidOriginalFrames, err = parseOriginalLogList(responseBody, parsedCount)
	} else {
		var rawSize int64
		var compression string
		if request.Compression != nil {
			compression = strings.ToLower(*request.Compression)
			rawSize, err = strconv.ParseInt(rawResponse.Header.Get(rawBodySizeHeader), 10, 64)
			if err != nil {
				return nil, err
			}
		}
		list, err = parseLogList(responseBody, compression, rawSize, parsedCount)
	}
	if err != nil {
		var clientError *Error
		if original && errors.As(err, &clientError) && clientError.Code == ErrInvalidContent {
			response.Logs = list
			clientError.RequestID = response.RequestID
			return response, err
		}
		clientError = NewClientError(err)
		clientError.RequestID = response.RequestID
		return nil, clientError
	}

	if parsedCount != 0 {
		response.Logs = list
	}

	return response, nil
}

func (c *LsClient) DescribeCursor(request *DescribeCursorRequest) (r *DescribeCursorResponse, e error) {
	if err := request.CheckValidation(); err != nil {
		return nil, NewClientError(err)
	}

	params := map[string]string{
		"TopicId": request.TopicID,
		"ShardId": strconv.Itoa(request.ShardID),
	}

	headers := map[string]string{
		"Content-Type": "application/json",
	}

	reqBody := map[string]string{
		"From": request.From,
	}

	bytesBody, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	rawResponse, err := c.Request(http.MethodPost, PathDescribeCursor, params, c.assembleHeader(request.CommonRequest, headers), bytesBody)
	if err != nil {
		return nil, err
	}
	defer rawResponse.Body.Close()

	responseBody, err := ioutil.ReadAll(rawResponse.Body)
	if err != nil {
		return nil, err
	}

	var response = &DescribeCursorResponse{}
	response.FillRequestId(rawResponse)

	if err := json.Unmarshal(responseBody, response); err != nil {
		return nil, err
	}

	return response, nil
}

func (c *LsClient) DescribeLogContext(request *DescribeLogContextRequest) (r *DescribeLogContextResponse, e error) {
	if err := request.CheckValidation(); err != nil {
		return nil, NewClientError(err)
	}

	params := map[string]string{}

	headers := map[string]string{
		"Content-Type": "application/json",
	}

	reqBody := map[string]interface{}{
		"TopicId":       request.TopicId,
		"ContextFlow":   request.ContextFlow,
		"PackageOffset": request.PackageOffset,
		"Source":        request.Source,
	}

	if request.PrevLogs != nil {
		reqBody["PrevLogs"] = *request.PrevLogs
	}

	if request.NextLogs != nil {
		reqBody["NextLogs"] = *request.NextLogs
	}

	bytesBody, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	rawResponse, err := c.Request(http.MethodPost, PathDescribeLogContext, params, c.assembleHeader(request.CommonRequest, headers), bytesBody)
	if err != nil {
		return nil, err
	}
	defer rawResponse.Body.Close()

	responseBody, err := ioutil.ReadAll(rawResponse.Body)
	if err != nil {
		return nil, err
	}

	var response = &DescribeLogContextResponse{}
	response.FillRequestId(rawResponse)

	decoder := json.NewDecoder(bytes.NewReader(responseBody))
	decoder.UseNumber()
	if err := decoder.Decode(response); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		if err == nil {
			err = errors.New("unexpected trailing JSON in DescribeLogContext response")
		}
		return nil, err
	}
	for _, row := range response.LogContextInfos {
		if _, err := decodeDynamicJSONNumbers(row, keepLogContextJSONNumber); err != nil {
			return nil, err
		}
	}

	return response, nil
}

func keepLogContextJSONNumber(value json.Number, rounded float64) bool {
	original := value.String()
	return !strings.ContainsAny(original, ".eE") && strconv.FormatFloat(rounded, 'f', 0, 64) != original
}

// decodeDynamicJSONNumbers retains float64 for ordinary numbers decoded with UseNumber.
// keepExact controls how each API exposes values at and beyond the exact float64 integer range.
func decodeDynamicJSONNumbers(value interface{}, keepExact func(json.Number, float64) bool) (interface{}, error) {
	switch current := value.(type) {
	case json.Number:
		rounded, err := current.Float64()
		if err != nil {
			return nil, err
		}
		if (rounded >= 1<<53 || rounded <= -1<<53) && keepExact(current, rounded) {
			return current, nil
		}
		return rounded, nil
	case map[string]interface{}:
		for key, member := range current {
			decoded, err := decodeDynamicJSONNumbers(member, keepExact)
			if err != nil {
				return nil, err
			}
			current[key] = decoded
		}
	case []interface{}:
		for i, member := range current {
			decoded, err := decodeDynamicJSONNumbers(member, keepExact)
			if err != nil {
				return nil, err
			}
			current[i] = decoded
		}
	}
	return value, nil
}
