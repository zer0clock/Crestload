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
