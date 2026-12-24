# TLS Go Consumer

日志服务提供消费日志的OpenAPI接口ConsumeLogs，支持实时消费采集到服务端的日志数据。
在使用ConsumeLogs接口时，需要按照日志分区维度消费日志数据，消费时自行指定日志主题ID、Shard ID和起始结束游标（Cursor），所以消费日志的进度受限于单个Shard的读写能力，还需要自行维护消费进度，在Shard自动分裂的场景下消费逻辑与流程繁琐。

日志服务通过SDK提供了消费组（ConsumerGroup）功能，支持通过消费组消费日志数据，通过消费组消费时，日志服务会自动均衡各个消费者的消费能力与进度，自动分配Shard，您无需关注消费组的内部调度细节及消费者之间的负载均衡、故障转移等，只需要专注于业务逻辑。

日志服务提供了Consumer异步日志消费库，支持消费同一个日志项目下多个日志主题，具有异步消费、高性能、失败重试、优雅关闭等特性。

关于通过消费组消费数据的基本概念和限制说明等更多信息，请您参阅[通过消费组消费数据](https://www.volcengine.com/docs/6470/1152208)。

## 示例代码

```go
package tls

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/pkg/errors"
	log_consumer "github.com/volcengine/volc-sdk-golang/service/tls/consumer"
	"github.com/volcengine/volc-sdk-golang/service/tls/pb"
)

func launchConsumer() error {
	// 获取消费组的默认配置
	consumerCfg := log_consumer.GetDefaultConsumerConfig()
	// 请配置您的Endpoint、Region、AccessKeyID、AccessKeySecret等基本信息
	consumerCfg.Endpoint = os.Getenv("VOLCENGINE_ENDPOINT")
	consumerCfg.Region = os.Getenv("VOLCENGINE_REGION")
	consumerCfg.AccessKeyID = os.Getenv("VOLCENGINE_ACCESS_KEY_ID")
	consumerCfg.AccessKeySecret = os.Getenv("VOLCENGINE_ACCESS_KEY_SECRET")
	// 请配置您的日志项目ID和日志主题ID列表
	consumerCfg.ProjectID = "<YOUR-PROJECT-ID>"
	consumerCfg.TopicIDList = []string{"<YOUR-TOPIC-ID>"}
	// 请配置您的消费组名称（若您未创建过消费组，SDK将默认为您创建指定名称的消费组）
	consumerCfg.ConsumerGroupName = "<CONSUMER-GROUP-NAME>"
	// 请配置消费者名称（同一个消费组的不同消费者需要保证不同名）
	consumerCfg.ConsumerName = "<CONSUMER_NAME>"

	// 定义日志消费函数，您可根据业务需要，自行实现处理LogGroupList的日志消费函数
	// 下面展示了逐个打印消费到的每条日志的每个键值对的代码实现示例
	var handleLogs = func(topicID string, shardID int, l *pb.LogGroupList) {
		fmt.Printf("received new logs from topic: %s, shard: %d\n", topicID, shardID)
		for _, logGroup := range l.LogGroups {
			for _, log := range logGroup.Logs {
				for _, content := range log.Contents {
					fmt.Printf("%s: %s\n", content.Key, content.Value)
				}
			}
		}
	}

	// 创建消费者
	consumer, err := log_consumer.NewConsumer(context.TODO(), consumerCfg, handleLogs)
	if err != nil {
		return errors.Wrap(err, "get new consumer failed.")
	}

	// 启动消费者消费
	if err := consumer.Start(); err != nil {
		return errors.Wrap(err, "start consumer failed.")
	}

	// 等待消费
	<-time.After(time.Second * 60)

	// 停止消费
	consumer.Stop()

	return nil
}

func main() {
	if err := launchConsumer(); err != nil {
		fmt.Println(err.Error())
	}
}
```

## Consumer配置

### 拉取节奏与业务回调

每个 Shard 拉取成功后立即执行非空页的业务回调。同一 Shard 的拉取和回调串行执行。SDK 仍保留原先用于回调的调度时隙，拉取和回调都很快时，每两个调度周期拉取一次，默认约 400 ms。空页也遵循此节奏。慢回调会推迟下一次拉取。

回调正常返回后，SDK 将有效新游标加入 checkpoint 队列，释放对本页数据的引用。回调 panic 时，SDK 保留当前页重试，业务应能处理重复交付。

### 单次拉取的大小和条数

创建消费者前可以独立设置每次请求的字节数和日志条数。配置作用于该消费者负责的所有 Shard，每个 Shard 独立计量。普通消费、指定 Processor 的消费、原文消费及其回退请求均携带已设置的参数。

```go
size, count := 2<<20, 5000
consumerCfg.MaxFetchLogSize = &size
consumerCfg.MaxFetchLogCount = &count
```

`nil` 表示省略参数，沿用服务端默认值。显式传入 `0` 会发送数值 `0`。服务端按完整写入批次检查批次数、日志条数和存储字节数，任一达到阈值即停止读取，最后一个批次可能超过设定值。压缩写入时，`Size` 按压缩后的存储字节数计量，无法限制解压后内存。

### 原文消费遇到坏数据时的行为

使用 `GetDefaultConsumerConfig()` 时，消费组默认通过 `ConsumeOriginalLogs` 读取日志。每个 IO 是一个写入批次，可能包含多条日志。**默认跳过完整响应中无法解压或解析的 IO，被跳过的日志不会交给业务回调。** 该策略仅用于 Original PB 消费。

| 场景 | 业务回调与 checkpoint |
|---|---|
| 完整页内同时有正常和异常 IO，服务端返回了有效的新游标 | 按原顺序把正常日志交给回调。回调正常返回后，将页尾游标加入提交队列。回调 panic 时保留本页重试。 |
| 整页 IO 都异常，但外层完整且有新游标 | 不调用业务回调，将页尾游标加入提交队列，继续读取下一页。 |
| 外层 PB 无法解析、声明长度或帧数不符，或坏帧所在页没有新游标 | 从原游标回退调用一次普通 `ConsumeLogs`，只采纳回退成功且通过校验的结果。回退失败时保留原位点。 |
| 传输中断、普通消费 zlib 校验失败 | 不交付异常响应，不提交该页游标。 |

每个发生本地跳过的页会输出一条 WARN 日志 `skip invalid original log frames`。可通过 `topic`、`shard`、`request_id` 和游标定位。日志包含 `invalid_frame_count`、首个异常 IO 的索引、游标、压缩格式、原始长度及错误。`skipped_log_count` 仅累加帧中声明的正数日志条数，元数据缺失或损坏时无法精确统计。

若要让服务端决定如何处理坏 IO，在创建消费者前设置 `consumerCfg.DisableSkipInvalidOriginalFrame = true`。此时单个 IO 损坏也会从原游标回退到普通消费。服务端拒绝该页时，对应分片会停留在原游标重试。

直接调用 `Client.ConsumeLogs` 时，SDK 不自动跳过或提交位点。若完整原文页内存在坏帧，方法同时返回 `InvalidContent` 错误和响应，`Logs` 保留正常日志，`InvalidOriginalFrames` 列出各个坏帧的元数据和错误。

### PB 响应缓冲

普通消费和原文消费的非 HTTP gzip 响应会使用 16 KiB 到 1 MiB 范围内的长度提示预分配。长度未知或超过上限时，SDK 按实际读取量申请临时块，每块最大 256 KiB，读到 EOF 后合并为完整响应。合并时临时块与最终响应会短暂共存。上述缓冲大小不限制单页数据量。

同一响应内的 LZ4 帧复用临时解压缓冲。首次按当前帧大小分配，后续扩容时只为 64 KiB 到 1 MiB 范围内同档的后续帧预留空间，减少连续扩容。更大的帧仍按需分配。回调持有的日志对象不依赖临时缓冲。

### Consumer Config可配置参数

日志服务SDK支持通过参数配置消费组消费的各种细节配置，例如是否开启顺序消费、Consumer心跳上报时间间隔等，您可以通过这些配置管理消费组的各种消费逻辑。

例如，在上述Go SDK示例代码中，log_consumer.GetDefaultConsumerConfig()函数返回了消费组的默认配置consumerCfg，并向您展示了如何配置您的Endpoint、Region、AccessKeyID、AccessKeySecret等基本信息、日志项目ID和日志主题ID列表、消费组名称和消费者名称。

除此之外，您还可通过consumerCfg的其他字段进行其他自定义配置。consumerCfg支持的字段如下所示。


| 参数                             | 类型           | 示例值   | 描述                                                                                                                                                                      |
|:-------------------------------|:-------------|:------|:------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| MaxFetchLogGroupCount          | int          | 100   | 单次拉取的批次数阈值，对应 `LogGroupCount`，默认 100，范围 1 到 1000。 |
| MaxFetchLogSize                | `*int`       | 2097152 | 存储字节数阈值，对应 `Size`，默认 nil，范围 0 到 20971520 字节（20 MiB）。 |
| MaxFetchLogCount               | `*int`       | 5000 | 日志条数阈值，对应 `LogCount`，默认 nil，范围 0 到 100000。 |
| DisableSkipInvalidOriginalFrame | bool | false | 设为 true 可关闭 Original PB 单个坏 IO 的本地跳过，改为同游标回退到普通消费。 |
| HeartbeatIntervalInSecond      | int          | 20    | Consumer心跳上报时间间隔，单位为秒。                                                                                                                                                  |
| DataFetchIntervalInMillisecond | int64        | 200   | 消费组调度周期，单位为毫秒。每个 Shard 的拉取频率见上文「拉取节奏与业务回调」。 |
| FlushCheckpointIntervalSecond  | int          | 5     | Consumer上传消费进度的时间间隔，单位为秒。                                                                                                                                               |
| ConsumeFrom                    | str          | begin | 开始消费时的默认消费位点，与DescribeCursor的From参数一致，仅在该消费者从未上传过消费位点时有效。                                                                                                               |
| OrderedConsume                 | bool         | false | 是否开启顺序消费。开启顺序消费后，消费者会根据Shard分裂的父子关系进行消费。例如Shard0分裂为Shard1与Shard2，而Shard1又分裂为Shard3与Shard4。在开启顺序消费之后，会根据(Shard0) -> (Shard1, Shard2) -> (Shard2, Shard3, Shard4)的顺序进行消费。 |
| LoggerConfig                   | LoggerConfig |       | 日志相关配置                                                                                                                                                                  |

### LoggerConfig可配置参数

| 参数          | 类型     | 示例值   | 描述                                           |
|-------------|--------|-------|----------------------------------------------|
| LogLevel    | string | info  | 设置日志输出级别，支持设置为debug、info、warn和error，默认为info。 |
| LogFileName | string | 50    | 日志文件输出路径，默认输出到stdout。                        |
| IsJsonType  | bool   | false | 是否格式化文件输出格式，默认为false。                        |
| LogMaxSize  | int    | 10    | 单个日志存储数量，默认为10M。                             |
| LogCompress | bool   | false | 日志是否开启压缩。                                    |
