package tls

import (
	"context"
	"encoding/json"
	"errors"
	"io/ioutil"
	"net/http"
)

// ManualMergeShardRequest identifies the shard to merge with its right neighbor.
type ManualMergeShardRequest struct {
	CommonRequest
	TopicID string `json:"TopicId"`
	ShardID int    `json:"ShardId"`
}

func (request *ManualMergeShardRequest) CheckValidation() error {
	if request.TopicID == "" {
		return errors.New("Invalid argument, empty TopicID")
	}
	if request.ShardID < 0 {
		return errors.New("Invalid argument, negative ShardID")
	}
	return nil
}

type ManualMergeShardResponse struct {
	CommonResponse
	Shards []*ShardInfo `json:"Shards"`
}

// ManualMergeShard merges the specified shard with its adjacent right shard.
func (c *LsClient) ManualMergeShard(ctx context.Context, request *ManualMergeShardRequest) (*ManualMergeShardResponse, error) {
	if err := request.CheckValidation(); err != nil {
		return nil, NewClientError(err)
	}
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	headers := c.assembleHeader(request.CommonRequest, map[string]string{"Content-Type": "application/json"})
	resp, err := c.requestWithContext(ctx, http.MethodPost, PathManualMergeShard, nil, headers, body, 3)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, NewClientError(errors.New("nil http response"))
	}
	defer resp.Body.Close()
	data, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	response := &ManualMergeShardResponse{}
	if err := json.Unmarshal(data, response); err != nil {
		return nil, err
	}
	response.FillRequestId(resp)
	return response, nil
}
