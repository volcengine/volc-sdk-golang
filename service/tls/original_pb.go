package tls

import (
	"github.com/gogo/protobuf/proto"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
	"google.golang.org/protobuf/encoding/protowire"
)

// unmarshalOriginalPBBlocks may borrow Data from input. The caller must
// consume the blocks synchronously without retaining or mutating their Data.
func unmarshalOriginalPBBlocks(input []byte) ([]*pb.RawLogGroupList, error) {
	var blocks []*pb.RawLogGroupList
	remaining := input
	for len(remaining) > 0 {
		field, wireType, tagLen := protowire.ConsumeTag(remaining)
		if tagLen < 0 || field != 1 || wireType != protowire.BytesType {
			break
		}
		message, n := protowire.ConsumeBytes(remaining[tagLen:])
		if n < 0 {
			break
		}
		block := &pb.RawLogGroupList{}
		if err := unmarshalOriginalPBBlock(block, message); err != nil {
			return nil, err
		}
		blocks = append(blocks, block)
		remaining = remaining[tagLen+n:]
	}
	if len(remaining) == 0 {
		return blocks, nil
	}

	// Preserve the generated decoder's handling of unknown fields and errors.
	var list pb.RawLogGroupListList
	if err := proto.Unmarshal(input, &list); err != nil {
		return nil, err
	}
	return list.RawLogGroupLists, nil
}

func unmarshalOriginalPBBlock(block *pb.RawLogGroupList, input []byte) error {
	for remaining := input; len(remaining) > 0; {
		field, wireType, tagLen := protowire.ConsumeTag(remaining)
		if tagLen < 0 {
			break
		}
		value := remaining[tagLen:]
		if field == 5 && wireType == protowire.BytesType {
			data, n := protowire.ConsumeBytes(value)
			if n < 0 {
				break
			}
			// Decode metadata on both sides of Data with the generated decoder.
			// A duplicate Data field in the suffix still wins. Assign the
			// borrowed slice only after Unmarshal can no longer write into it.
			if block.Unmarshal(input[:len(input)-len(remaining)]) == nil && block.Data == nil &&
				block.Unmarshal(value[n:]) == nil {
				if block.Data == nil {
					block.Data = data[:len(data):len(data)]
				}
				return nil
			}
			break
		}
		n := protowire.ConsumeFieldValue(field, wireType, value)
		if n < 0 {
			break
		}
		remaining = value[n:]
	}

	block.Reset()
	return block.Unmarshal(input)
}
