# 多协议连接与接口语义（v1.2）

本文是 v2 场景的协议参考；语法总览见 [scenarios.md](scenarios.md)，产品规格见
[product-specs/multi-protocol-scenario-builder.md](product-specs/multi-protocol-scenario-builder.md)。

## 连接

| kind | 必填 | 可选/默认 | 备注 |
|---|---|---|---|
| mysql | host, user, database | port=3306；password；params；tls=disabled/true/skip-verify；max_open=32；max_idle=8；conn_max_lifetime_ms=300000；dial_timeout_ms=5000 | 每 run 一个 database/sql 池 |
| clickhouse | base_url | database；username；password；headers；params；tls_skip_verify=false | 使用 ClickHouse HTTP 接口，响应 JSON |
| kafka | brokers | client_id=gostress；tls_skip_verify=false；sasl.mechanism=plain/scram-sha-256/scram-sha-512；sasl.username/password；acks=all/1/0；dial_timeout_ms=5000 | producer 每 run 共享；consumer 每 VU |

- 连接名唯一、≤120 字符；一个连接恰好一个匹配 kind 的配置块。
- 字符串字段只允许 {{env.X}}（可带默认值）；禁止 {{vu.*}}/{{vars.*}}/{{run.*}}。
  连接在运行开始前解析一次，失败即拒绝启动。
- 密码建议使用环境变量；明文字面量会在校验 warnings 中提示，因为脚本内容会随报告保存。

## 接口

| protocol | 必填 | 可选/默认 |
|---|---|---|
| http | path | method=GET；headers；body；expect.status/body_contains/json；extract；timeout_ms；continue_on_error=false |
| websocket | url（ws/wss） | headers；send_type=text/binary；send；expect.body_contains/json；extract；timeout_ms；reuse=false；continue_on_error=false |
| mysql | connection, sql | mode=query/exec；args（问号占位）；max_rows=100；expect.body_contains/json；extract；timeout_ms；continue_on_error=false |
| clickhouse | connection, query | expect.status/body_contains/json；extract；timeout_ms；continue_on_error=false |
| kafka | connection, topic | action=produce/consume；produce：key/value/headers；consume：group、start=latest/earliest、max_records=1、min_records=1；expect/extract；timeout_ms；continue_on_error=false |

公共限制：连接 ≤100、endpoint ≤1000、transaction ≤1000、单事务步骤 ≤1000、总操作 ≤10000、
args ≤100、headers ≤100、extract/assert 各 ≤50、MySQL max_rows 1..10000、Kafka max_records
1..1000、timeout_ms 100..300000、写 payload ≤1MB、读响应 ≤4MB。

## 结果与断言

- 非 HTTP 操作的结果统一包装为 exec.HTTPResponse，供现有 extract/assert 复用。
- MySQL query body：{"columns":[...],"rows":[{...}],"row_count":N,"truncated":bool}；
  exec body：{"rows_affected":N,"last_insert_id":N}。行值 []byte 转字符串、time 转 RFC3339Nano。
- ClickHouse body 为服务端 JSON（默认 FORMAT JSON），因此 data.0.x、rows 等路径可直接提取。
- WebSocket body 为收到的原始消息（text 或 binary）；响应头 X-WebSocket-Type 标明类型。
- Kafka produce body 为 {"topic","partition","offset"}；consume body 为第一条消息 value，
  元数据放在 X-Kafka-Topic/Partition/Offset/Key/Timestamp/Count 响应头，可用 header 提取。
- 状态码断言只允许 HTTP/ClickHouse；header 提取允许 HTTP/ClickHouse/Kafka；MySQL/WS 不允许 status。
- 提取器类型 json/header/regex；MySQL/WS 不允许 header，WS 可用 body_contains/json。

## 指标与错误

- 每次协议操作计一次请求指标（QPS）；事务整体计 TPS；与 HTTP 共用 success/target_error/generator_error。
- 错误 class 前缀：ws_dial/ws_send/ws_receive/ws_timeout、mysql_pool/mysql_query/mysql_exec/...、
  clickhouse_client/clickhouse_status/clickhouse_read/clickhouse_timeout、
  kafka_producer/kafka_consumer/kafka_produce/kafka_consume/kafka_empty。
- 连接拒绝/超时/DNS 等网络错误由公共分类器映射到 target/generator；context 取消按中性处理。
- 资源上限：MySQL max_open/max_idle；Kafka consume 每 VU 一个 consumer（高 VU 数时注意 broker 压力）；
  WS reuse=true 时每 VU 每接口保留一条连接，VU 结束时关闭。

## 安全与限制

- 本地工具、无鉴权；连接目标由脚本决定，等价于允许脚本访问指定网络。不要在不可信环境运行他人脚本。
- 仅支持明文/TLS（可 skip-verify）；不支持 mTLS、Kerberos、自定义 CA。
- ClickHouse 只走 HTTP 接口；Kafka 只支持 produce/consume，不做 admin/metadata/offset 管理。
- 真实 MySQL/CK/Kafka 集成测试需环境变量显式开启，默认 CI 使用 sqlmock/httptest/kfake。
