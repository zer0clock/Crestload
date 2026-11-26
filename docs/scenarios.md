# YAML 场景语法（gostress v1）

YAML 场景在编译期转换为不可变执行计划，热路径不经过解释器，适合追求极限吞吐的压测。

## 顶层结构

```yaml
version: 1                 # 必填，当前仅支持 1
name: 商城下单             # 可选，默认 "scenario"
description: 演示场景      # 可选
defaults:
  base_url: "{{env.BASE_URL|http://127.0.0.1:8080}}"
  timeout_ms: 10000
  headers:
    Content-Type: application/json
variables:
  email: "user-{{vu.id}}@example.com"
flows:
  - name: browse
    weight: 3
    wait_ms: {min_ms: 200, max_ms: 800}
    continue_on_error: false
    steps:
      - request:
          name: 商品列表
          method: GET
          path: /api/products
          expect:
            status: 200
            body_contains: items
          extract:
            first_id: {json: "items.0.id", required: true}
      - transaction:
          name: 查看详情
          steps:
            - request:
                name: 商品详情
                method: GET
                path: "/api/products/{{first_id}}"
                expect: {status: 200}
```

## flows 与权重

- 每个 VU 每轮按 weight 加权随机选择一个 flow；weight 缺省或 <=0 视为 1。
- flow 的 wait_ms 是 flow 结束后的思考时间（事务外）。
- continue_on_error: true 时，请求步骤失败后继续执行后续步骤；false（默认）中止当前 flow 迭代。
- 若 flow 内没有任何显式 transaction，整个 flow 迭代自动记为一个事务 flow:<flow名称>；有显式 transaction 时不再重复记 flow 级事务。

## steps

每个 step 必须且只能包含 request / transaction / sleep / set 之一。

### request

| 字段 | 必填 | 说明 |
|---|---|---|
| name | 否 | 指标名；缺省为 "METHOD path"（去掉 query/#） |
| method | 否 | 默认 GET；大写 HTTP 方法 |
| path | 是 | 支持绝对 URL；相对路径用 base_url 拼接 |
| headers | 否 | 模板化 header，覆盖 defaults 和运行级 headers |
| body | 否 | 模板化请求体，最大 1MB |
| expect.status | 否 | 整数或整数列表；缺省 200–399 |
| expect.body_contains | 否 | 响应体必须包含的字符串 |
| expect.json | 否 | JSON path -> 期望值（字符串比较） |
| extract | 否 | 响应提取器，见下 |
| timeout_ms | 否 | 覆盖运行级超时（100–300000） |
| continue_on_error | 否 | 该请求失败后是否继续当前步骤序列 |

### extract

每个提取器必须且只能设置 json / header / regex 之一：

```yaml
extract:
  first_id:
    json: "items.0.id"   # gjson 语法
    required: true       # 默认 true；缺失即请求失败
  session:
    header: "X-Session"
  csrf:
    regex: "csrf_token=([A-Za-z0-9]+)"
    group: 1
```

- 提取结果写入当前 VU 变量，可在后续模板中以 {{变量名}} 使用。
- 变量是字符串；JSON 对象/数组取原始 JSON 文本。
- 正则使用 Go regexp 语法，在编译期预编译。

### transaction

```yaml
- transaction:
    name: 下单事务
    continue_on_error: false
    steps:
      - request: {name: 加购, method: POST, path: /api/cart, body: "{}"}
      - request: {name: 下单, method: POST, path: /api/orders, expect: {status: 201}}
```

- 事务内的所有请求计入 QPS；事务整体计入 TPS。
- 事务延迟包含事务内请求与 sleep，不包含 flow 结束后的 wait。
- 事务内任一 target/generator 错误都会使事务失败；成功 TPS 只统计完全成功的事务。
- **不支持嵌套 transaction**；校验阶段拒绝。

### sleep / set

```yaml
- sleep: {min_ms: 50, max_ms: 150}
- set: {name: trace_id, value: "{{uuid}}"}
```

## 模板变量

| 表达式 | 说明 |
|---|---|
| {{vu.id}} | 当前 VU 编号 |
| {{vu.iteration}} | 当前迭代序号 |
| {{run.id}} | 运行 ID |
| {{env.NAME}} | 环境变量 |
| {{env.NAME|默认值}} | 环境变量，缺失时使用默认值 |
| {{变量名}} 或 {{vars.变量名}} | 当前 VU 变量（由 variables/set/extract 产生） |
| {{uuid}} | 随机 UUID（crypto/rand，热路径慎用） |
| {{now_ms}} | 当前毫秒时间戳 |

- 不支持函数调用/表达式；复杂逻辑请使用 Starlark。
- 模板在请求前渲染；未定义变量且无默认值会导致该次迭代产生 scenario 错误（不会发请求）。

## variables

```yaml
variables:
  email: "user-{{vu.id}}@example.com"
  trace: "{{uuid}}"
```

变量在每个 VU 启动时按名称排序求值一次；可以引用 env/run/vu 信息。运行配置中的 variables 会先注入，同名时以运行配置为准。

## 校验与错误

- 使用严格 YAML 解码：未知字段报错。
- 错误信息带字段路径，YAML 步骤错误尽量带行号；Starlark 错误带 file:line:col。
- 限制：脚本 2MB、body 1MB、flow 最多 1000、单 flow 步骤最多 1000、总请求步骤最多 10000、headers 最多 100。
- CLI：

```powershell
.\dist\gostress.exe validate -f examples/shop.yaml
.\dist\gostress.exe validate -f examples/shop.yaml --json
```

- Web UI 的 POST /api/v1/scripts/validate 返回 errors[].line/column。

## 完整示例

参见：
- examples/simple.yaml（最小健康检查）
- examples/shop.yaml（登录、Token 提取、加权 browse/checkout、两个事务）
- examples/error.yaml（期望 404 + body 断言）
- examples/benchmark.yaml（无障碍吞吐基准）

## v2 多协议场景（v1.2）

v2 用 connections + endpoints + transactions 描述多协议业务；v1 YAML/Starlark 完全保留。
图形化构建器保存的就是 v2 JSON（JSON 是合法 YAML），因此同一份脚本既可被构建器编辑，也可被
validate/run/API 直接执行。

### 顶层结构

~~~yaml
version: 2
name: 订单链路
description: ""
defaults:
  base_url: "{{env.BASE_URL|http://127.0.0.1:8080}}"
  timeout_ms: 10000
  headers: {Content-Type: application/json}
variables:
  user: "u-{{vu.id}}"
connections: [...]      # 见 docs/protocols.md
endpoints: [...]        # 具名接口，按协议配置
transactions: [...]     # 带权重的事务
~~~

v2 与 v1 互斥：v2 不允许 flows，v1 不允许 connections/endpoints/transactions。
默认值/变量/模板语法与 v1 相同；defaults.headers 只作用于 HTTP 接口。

### connections

每个连接有唯一 name 与 kind（mysql/clickhouse/kafka），并包含一个同名的配置块。
完整字段、默认值与安全建议见 [protocols.md](protocols.md)。

### endpoints

每个 endpoint 有唯一 name（指标名）与 protocol，恰好一个协议块：

~~~yaml
endpoints:
  - name: login
    protocol: http
    http: {method: POST, path: /login, body: '{"user":"{{user}}"}', expect: {status: 200}}
  - name: read-user
    protocol: mysql
    mysql:
      connection: mysql-main
      mode: query
      sql: "SELECT id FROM users WHERE id = ?"
      args: ["1"]
      max_rows: 100
  - name: ws-ping
    protocol: websocket
    websocket:
      url: "ws://127.0.0.1:8080/ws"
      send_type: text
      send: '{"type":"ping"}'
      expect: {body_contains: pong}
      reuse: false
  - name: ck-count
    protocol: clickhouse
    clickhouse: {connection: ck-main, query: "SELECT count() AS n FROM events"}
  - name: kafka-emit
    protocol: kafka
    kafka:
      connection: kafka-main
      action: produce
      topic: loadtest
      key: "{{user}}"
      value: '{"id":"{{uuid}}"}'
~~~

### transactions

每个事务有唯一 name、weight、可选 wait_ms、continue_on_error，步骤按顺序引用接口：

~~~yaml
transactions:
  - name: browse
    weight: 3
    wait_ms: {min_ms: 100, max_ms: 300}
    steps:
      - endpoint: login
      - endpoint: ws-ping
      - sleep: {min_ms: 10, max_ms: 20}
  - name: checkout
    weight: 1
    continue_on_error: false
    steps:
      - endpoint: login
      - endpoint: ck-count
      - endpoint: kafka-emit
~~~

- 每个事务编译为一个 Flow + 显式 TransactionStep，TPS 使用用户事务名（不是 flow:name）。
- VU 每轮按 weight 加权选一个事务；wait_ms 在事务结束后生效。
- continue_on_error 在事务级与 endpoint 级都可用；步骤也支持 sleep/set。
- 事务步骤不支持嵌套 transaction/request；需要 HTTP 原生步骤请用 endpoint 或 v1。

### base_url

- v2 纯 WS/MySQL/ClickHouse/Kafka 场景允许 base_url 为空。
- 存在 HTTP 相对路径时必须有 base_url（运行配置覆盖或 defaults）。
- 所有 HTTP path 都是绝对 http(s) URL 时也可为空。

### 校验与限制

- 严格 YAML/JSON 解码；未知字段报错。
- 未知连接引用、kind/protocol 不匹配、重复名、空事务/接口、错误 enum、超限都会给出错误路径。
- 未使用的 endpoint/connection 给出 warning；连接密码为明文字面量时给出安全 warning。
- v2 示例：examples/multi-protocol.yaml、examples/multi-protocol.scenario.json。
- 图形化构建器：#/scenario，保存为 v2 JSON；导入只接受构建器导出的 JSON，手写 YAML 用源码编辑器。
