# 多协议连接与接口语义（v1.2）

本文是 v2 场景的协议参考；语法总览见 [scenarios.md](scenarios.md)，产品规格见
[product-specs/multi-protocol-scenario-builder.md](product-specs/multi-protocol-scenario-builder.md)。

## 连接

| kind | 必填 | 可选/默认 | 备注 |
|---|---|---|---|
| mysql | host, user, database | port=3306；password；params；tls=disabled/true/skip-verify；max_open=32；max_idle=8；conn_max_lifetime_ms=300000；dial_timeout_ms=5000 | 每 run 一个 database/sql 池 |
| clickhouse | base_url | database；username；password；headers；params；tls_skip_verify=false | 使用 ClickHouse HTTP 接口，响应 JSON |
| kafka | brokers | client_id=crestload；tls_skip_verify=false；sasl.mechanism=plain/scram-sha-256/scram-sha-512；sasl.username/password；acks=all/1/0；dial_timeout_ms=5000 | producer 每 run 共享；consumer 每 VU |

- 连接名唯一、≤120 字符；一个连接恰好一个匹配 kind 的配置块。
- 字符串字段只允许 {{env.X}}（可带默认值）；禁止 {{vu.*}}/{{vars.*}}/{{run.*}}。
  连接在运行开始前解析一次，失败即拒绝启动。
- 密码建议使用环境变量；明文字面量会在校验 warnings 中提示，因为脚本内容会随报告保存。

## 接口

| protocol | 必填 | 可选/默认 |
|---|---|---|
| http | path | method=GET；headers；body；expect.status/body_contains/json；extract；timeout_ms；continue_on_error=false |
| websocket | url（绝对 ws/wss；origin 可被运行级 ws_base_url 覆盖） | headers；send_type=text/binary；send；expect.body_contains/json；extract；timeout_ms；reuse=false；continue_on_error=false |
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

## HTTP 网络行为配置（运行配置）

`RunConfig.http` 与 CLI 支持模拟真实网络条件：

| 字段 | CLI | 默认 | 说明 |
|---|---|---|---|
| `disable_compression` | `--no-compression` | false（gzip 开启） | Go transport 自动发送 `Accept-Encoding: gzip` 并透明解压；断言/提取看到解压后的 body |
| `proxy_url` | `--proxy` | 空 | HTTP(S) 代理；`http` 目标走绝对 URI，`https` 走 CONNECT |
| `ca_file` | `--ca-file` | 空 | 自定义 CA（PEM），用于私有证书目标 |
| `cert_file`/`key_file` | `--cert-file`/`--key-file` | 空 | 客户端证书（mTLS）；必须成对出现 |
| `dns_ttl_ms` | `--dns-ttl` | 0（不缓存） | DNS 结果缓存时长；>0 时按 TTL 复用解析结果，多地址按顺序尝试 |
| `host_header` | `--host-header` | 空 | 覆盖 HTTP `Host`（虚拟主机/网关压测） |
| `base_urls` | `--base-urls url=w,url2` | 空 | 按权重把 VU 分布到多个目标；每 VU 固定一个目标，报告/指标不区分目标（多实例应作为独立运行） |
| `ws_base_url` | `--ws-base-url ORIGIN` | 空 | 统一覆盖所有 WS endpoint 的 scheme/host/port（origin-only）；path/query 保留；留空不改变脚本内绝对 ws URL |

行为说明：

- TLS 握手使用进程级会话缓存（LRU 1024），新建连接可复用会话。
- 自定义 CA/客户端证书文件在引擎创建时加载，失败即拒绝启动（错误路径含文件名）。
- 代理/CA/mTLS 属于本机可信配置；脚本不能改变这些设置。
- 多 `base_urls` 时报告 `config.base_urls` 保留权重；相对路径请求使用本 VU 分配的目标。
- `ws_base_url` 是运行级 origin 覆盖：所有 WS 连接改用它的 scheme/host/port，
  endpoint 的 path/query 仍取脚本；与 `base_urls` 加权解耦，WS 为单目标。

~~~yaml
# 运行配置（API/UI）示例
http:
  disable_compression: false
  proxy_url: http://127.0.0.1:3128
  ca_file: certs/ca.pem
  cert_file: certs/client.pem
  key_file: certs/client.key
  dns_ttl_ms: 30000
  host_header: api.internal
base_urls:
  - {url: "https://api-1.internal", weight: 2}
  - {url: "https://api-2.internal", weight: 1}
~~~

## gRPC（v2）

gRPC 是二进制协议，crestload 支持**一元调用**，请求体用 protojson，响应同样转 JSON，
因此断言、提取、分组与 HTTP 一致。

~~~yaml
version: 2
connections:
  - name: api
    kind: grpc
    grpc:
      target: "127.0.0.1:50051"     # 必填 host:port；TLS 时可直接写域名
      tls: false                     # true 启用 TLS；tls_skip_verify 跳过校验
      authority: api.internal        # 可选 :authority
      reflection: true               # 默认：无 proto_files 时自动用服务端反射
      proto_files: [protos/health.proto]   # 可选：本地 .proto
      proto_imports: [protos]              # proto_files 的 import 目录
      dial_timeout_ms: 5000
endpoints:
  - name: check
    protocol: grpc
    grpc:
      connection: api
      method: /grpc.health.v1.Health/Check   # 必须 /package.Service/Method
      body: '{"service": ""}'                 # protojson；可含模板变量
      metadata: {x-tenant: "acme"}            # 请求 metadata（模板可用）
      expect: {body_contains: SERVING}
      extract: {status: {kind: jsonpath, path: "$.status"}}
transactions:
  - name: t
    steps: [{endpoint: check}]
~~~

要点：

- **方法格式**：`/package.Service/Method`；缺失前导斜杠会自动补齐。
- **描述符来源**：没有 `proto_files` 时默认开启服务端反射（要求目标开启
  `reflection.Register`）；有 `proto_files` 时按本地文件编译，`proto_imports` 为
  import 根目录，绝对路径会自动追加其所在目录。
- **请求体**：protojson（字段名支持 lowerCamelCase / proto 原名）；未知字段忽略。
  响应体为 protojson，可直接 `body_contains` / `jsonpath` / `extract`。
- **metadata**：作为 gRPC metadata 发送（小写键）；响应 header 会写入
  `HTTPResponse.Header`（供脚本侧观测）。
- **错误分类**：gRPC 状态码映射为 `grpc_<snake_case>`（如 `grpc_not_found`、
  `grpc_invalid_argument`）；超时为 `grpc_timeout`；传输失败按网络错误分类。
  描述符/请求体问题属于 `generator_error`（`grpc_descriptor`/`grpc_request`）。
- **限制**：暂不支持流式 RPC；状态码断言只适用于 HTTP/ClickHouse，gRPC 用 body/JSON 断言。

## PostgreSQL（v2）

`kind: postgres` + `protocol: postgres`，走 `database/sql`（pgx 驱动），查询结果转 JSON
供断言/提取；与 MySQL 的端点语义一致。

~~~yaml
version: 2
connections:
  - name: pg
    kind: postgres
    postgres:
      host: db.internal
      port: 5432
      user: app
      password: "{{env.PG_PASSWORD}}"
      database: load
      sslmode: require            # disable|allow|prefer|require|verify-ca|verify-full
      params: {application_name: crestload-load}
      max_open: 16
      max_idle: 4
      conn_max_lifetime_ms: 300000
      dial_timeout_ms: 5000
endpoints:
  - name: read
    protocol: postgres
    postgres:
      connection: pg
      mode: query                 # query|exec
      sql: "SELECT id, name FROM users WHERE id = $1"
      args: ["{{vu.id}}"]
      max_rows: 10
      expect: {body_contains: rows}
      extract: {first_id: {kind: jsonpath, path: "$.rows[0].id"}}
transactions:
  - name: t
    steps: [{endpoint: read}]
~~~

- `query`：返回 `{columns, rows, row_count, truncated}`；`exec`：返回 `{rows_affected, last_insert_id}`。
- `$1/$2` 占位符由 pgx 处理；参数值来自模板。
- 错误分类 `postgres_<phase>`（query/exec/scan/columns/rows/pool/mode）。
- 状态码断言不适用；用 body/JSON 断言与 extract。

## Redis（v2）

`kind: redis` + `protocol: redis`，内置 RESP2 客户端：任意命令、参数模板、AUTH/SELECT 握手、
断线重连一次；回复转 JSON（string/int/array/null）。

~~~yaml
version: 2
connections:
  - name: cache
    kind: redis
    redis:
      addr: "cache:6379"
      username: ""                # 可选 ACL 用户名
      password: "{{env.REDIS_PASSWORD}}"
      db: 1
      tls: false                  # true 时走 TLS；tls_skip_verify 跳过校验
      dial_timeout_ms: 5000
endpoints:
  - name: get
    protocol: redis
    redis:
      connection: cache
      command: GET                # 大小写不敏感
      args: ["user:{{vu.id}}"]
      expect: {body_contains: alice}
      extract: {value: {kind: jsonpath, path: "$"}}
transactions:
  - name: t
    steps: [{endpoint: get}]
~~~

- 回复映射：simple string → JSON 字符串；integer → 数字；bulk → 字符串；array → JSON 数组；nil → `null`。
- 服务端错误（`-ERR`/`-WRONGTYPE`）→ `redis_<错误前缀小写>` 的 target_error；网络/协议错误按
  `redis`、`redis_timeout` 分类。
- 连接按 connection 名每 VU 复用；命令失败且是网络错误时丢弃旧连接并重连一次。
- 适用于计数、缓存、限流、队列等场景；不支持发布订阅长连接与集群 MOVED 重定向。

## MQTT（v2）

内置 MQTT 3.1.1 客户端（无外部依赖），支持发布与订阅消费，TLS 与用户名/密码认证。

~~~yaml
version: 2
connections:
  - name: broker
    kind: mqtt
    mqtt:
      addr: "broker:1883"
      username: "{{env.MQTT_USER}}"
      password: "{{env.MQTT_PASSWORD}}"
      tls: false                 # true 时走 TLS；tls_skip_verify 跳过校验
      keepalive_ms: 30000
      dial_timeout_ms: 5000
endpoints:
  - name: pub
    protocol: mqtt
    mqtt:
      connection: broker
      action: publish            # publish|subscribe（默认 publish）
      topic: "load/{{vu.id}}"
      payload: '{"id": {{vu.id}}}'
      qos: 1                     # 0|1
      retain: false
      expect: {body_contains: accepted}
  - name: sub
    protocol: mqtt
    mqtt:
      connection: broker
      action: subscribe
      topic: "load/#"
      qos: 0
      expect: {body_contains: done}
transactions:
  - name: t
    steps: [{endpoint: pub}, {endpoint: sub}]
~~~

- **publish**：QoS 0 直接返回；QoS 1 等待 PUBACK。响应 body 为空（可用 group/指标观测）。
- **subscribe**：SUBSCRIBE → SUBACK，等待下一条 PUBLISH，body 为消息 payload；
  QoS 1 投递会回 PUBACK；SUBACK 拒绝（0x80）报错。
- 连接按 VU 复用（client id `crestload-<vu>-<seq>`），网络错误丢弃并重连一次。
- CONNACK 拒绝（鉴权/配额）→ `mqtt_connack` target_error；拨号/握手失败 → `mqtt_dial` generator_error；
  超时/取消按网络分类（取消保持中性）。
- 限制：暂不支持订阅多主题、持久会话与 QoS 2。

## RocketMQ（v2）

基于官方纯 Go 客户端（rocketmq-client-go v2），支持消息生产与拉取消费；
消费组、NameServer、ACL 与命名空间由连接统一配置。

```yaml
version: 2
connections:
  - name: rmq
    kind: rocketmq
    rocketmq:
      name_server: ["rmq-ns:9876"]
      group: crestload-load
      access_key: "{{env.RMQ_AK}}"
      secret_key: "{{env.RMQ_SK}}"
      namespace: ""            # 可选
      send_timeout_ms: 3000
      consume_where: last      # first|last
endpoints:
  - name: produce
    protocol: rocketmq
    rocketmq:
      connection: rmq
      action: produce          # produce|consume（默认 produce）
      topic: "load/{{vu.id}}"
      tag: bench
      key: "key-{{vu.id}}"
      body: {"id": {{vu.id}}, "ts": {{util.now_ms()}}}
      expect: {body_contains: message_id}
  - name: consume
    protocol: rocketmq
    rocketmq:
      connection: rmq
      action: consume
      topic: load/topic
      tag: bench
transactions:
  - name: t
    steps: [{endpoint: produce}, {endpoint: consume}]
```

- **produce**：共享 producer（每连接一个，线程安全）；SendSync 返回 message id，响应 body 为
  {"message_id": "..."}，可用于断言/提取。
- **consume**：每 VU 每 topic/tag 一个 push consumer（广播模式），消息进入内部 channel，
  每次 consume 步骤等待一条消息并返回 payload；consume_where 控制起始位点。
- 错误分类：超时 → rocketmq_timeout，其它 → rocketmq；构造/启动失败 → rocketmq_producer/rocketmq_consumer。
- 依赖体积：引入官方客户端（纯 Go），未在 E2E 中连接真实集群；驱动层用注入 seam 单测，
  真实集成建议在隔离环境用 --duration 30s 做冒烟。
