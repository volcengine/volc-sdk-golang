package consumer

import (
	"errors"
	"github.com/go-kit/kit/log"
	"github.com/volcengine/volc-sdk-golang/service/tls"
	"regexp"

	"github.com/volcengine/volc-sdk-golang/service/tls/common"
)

type Config struct {
	common.LoggerConfig
	common.ClientConfig
	ProjectID                      string
	TopicIDList                    []string
	ConsumerGroupName              string
	ConsumerName                   string
	ConsumeFrom                    string
	CompressType                   string
	HeartbeatIntervalInSecond      int
	DataFetchIntervalInMillisecond int64
	FlushCheckpointIntervalSecond  int
	MaxFetchLogGroupCount          int
	OrderedConsume                 bool
	Original                       bool
	Logger                         *log.Logger
	// ProcessorID selects normal consumption even when Original is true.
	ProcessorID string

	// MetricsLevel controls stats collection granularity.
	// Zero value (MetricsLevelOff) stops business-metric collection while
	// retaining minimal lifecycle facts. Adding this exported field is
	// source-incompatible with external unkeyed Config literals; users should
	// construct Config with keyed fields.
	MetricsLevel MetricsLevel

	// DisableSkipInvalidOriginalFrame requests the ordinary ConsumeLogs
	// fallback for individual bad frames too. By default a complete Original
	// PB page with an advancing cursor skips only the undecodable frames.
	DisableSkipInvalidOriginalFrame bool
	// MaxFetchLogSize sets the per-shard Size threshold in stored bytes.
	// It does not bound decoded memory. Nil omits the field, including on fallback.
	MaxFetchLogSize *int `json:",omitempty" yaml:",omitempty"`
	// MaxFetchLogCount sets the per-shard LogCount threshold. Nil omits it.
	MaxFetchLogCount *int `json:",omitempty" yaml:",omitempty"`
}

func GetDefaultConsumerConfig() *Config {
	return &Config{
		LoggerConfig: common.LoggerConfig{
			LogLevel:      "info",
			LogFileName:   "",
			IsJsonType:    false,
			LogMaxSize:    10,
			LogMaxBackups: 10,
			LogCompress:   false,
		},
		ConsumeFrom:                    ConsumeFromBegin,
		HeartbeatIntervalInSecond:      20,
		DataFetchIntervalInMillisecond: 200,
		MaxFetchLogGroupCount:          100,
		FlushCheckpointIntervalSecond:  5,
		OrderedConsume:                 false,
		CompressType:                   tls.CompressLz4,
		Original:                       true,
	}
}

func validateConsumerConfig(c *Config) error {
	if !validMetricsLevel(c.MetricsLevel) {
		return ErrInvalidMetricsLevel
	}
	if len(c.CompressType) == 0 {
		c.CompressType = tls.CompressLz4
	}

	if len(c.ProjectID) == 0 {
		return errors.New("empty ProjectID")
	}

	if len(c.TopicIDList) == 0 {
		return errors.New("empty TopicIDList")
	}

	if len(c.ConsumerGroupName) == 0 {
		return errors.New("empty ConsumerGroupName")
	}

	// ConsumeFrom specify the cursor position. If it's not "begin" or "end", it must be a timestamp string.
	if c.ConsumeFrom != ConsumeFromBegin && c.ConsumeFrom != ConsumeFromEnd {
		ok, _ := regexp.MatchString("\\d+", c.ConsumeFrom)
		if !ok {
			return errors.New("invalid ConsumeFrom. valid options: \"begin\", \"end\" or timestamp")
		}
	}

	if c.HeartbeatIntervalInSecond <= 0 || c.HeartbeatIntervalInSecond > 300 {
		return errors.New("invalid HeartbeatIntervalInSecond. acceptable range: (1, 300]")
	}

	if c.DataFetchIntervalInMillisecond <= 0 || c.DataFetchIntervalInMillisecond > 300000 {
		return errors.New("invalid DataFetchIntervalInMillisecond. acceptable range: (1, 300000]")
	}

	if c.FlushCheckpointIntervalSecond <= 0 || c.FlushCheckpointIntervalSecond > 300 {
		return errors.New("invalid FlushCheckpointIntervalSecond. acceptable range: (1, 300]")
	}

	if c.MaxFetchLogGroupCount <= 0 || c.MaxFetchLogGroupCount > 1000 {
		return errors.New("invalid MaxFetchLogGroupCount. acceptable range: (1, 1000]")
	}
	if size := c.MaxFetchLogSize; size != nil && (*size < 0 || *size > 20<<20) {
		return errors.New("invalid MaxFetchLogSize. acceptable range: [0, 20971520] bytes")
	}
	if count := c.MaxFetchLogCount; count != nil && (*count < 0 || *count > 100000) {
		return errors.New("invalid MaxFetchLogCount. acceptable range: [0, 100000]")
	}

	return nil
}
