# Starlark 脚本参考（crestload）

crestload 内嵌 [Starlark](https://github.com/bazelbuild/starlark)（Python 的一个确定性、沙箱化子集）作为脚本场景格式。
脚本在注册阶段声明任务与生命周期钩子，随后由每个 VU 反复执行任务；所有 HTTP 请求与事务都经由引擎的
`exec.Host` 记录，因此 QPS/TPS/延迟/错误统计始终只记一次。

- 示例：[examples/login.star](../examples/login.star)（登录 / Token / 加权 / 事务 / 条件）
- 示例：[examples/complex.star](../examples/complex.star)（全 API 回归样例：多方法 HTTP、自动/显式事务、util、钩子）
- 实现包：`internal/script`（仅依赖标准库、`go.starlark.net`、`internal/model`、`internal/exec`）

---

## 1. 两阶段模型

| 阶段 | 何时执行 | 允许 | 禁止 |
|---|---|---|---|
| 注册阶段 | 编译时执行一次（顶层语句） | `add_task` / `add_vu_start` / `add_vu_stop`、常量声明、纯函数 `util.*`（除 `sleep`） | `http.*`、`util.sleep`、`transaction`（宿主相关内建直接返回错误） |
| VU 执行阶段 | 每个 VU 反复调用 | `http.*`、`transaction`、`ctx.*`、`util.*`、`print` | `add_task` 等注册函数（会报错） |

注册阶段结束后，模块全局变量被 Starlark 运行时**冻结**，不可再修改；每个 VU 的可变状态放在
`ctx` 与 `host.Vars()` 中，天然按 VU 隔离。

### 最小示例

```python
def login(ctx):
    r = http.post("/v1/login", body='{"user":"demo"}',
                  headers={"Content-Type": "application/json"},
                  expect_status=[200])
    if not r.ok:
        fail("login failed: " + str(r.status) + " " + r.error)
    ctx.set("token", r.json("data.token"))

add_task("login", login, weight=1, wait_min=1, wait_max=2)
```

任务函数可以：

- 声明一个参数（推荐）：`def task(ctx):`，运行时会传入当前 VU 的 ctx；
- 声明零参数：`def task():`，运行时不会传参；
- 直接传 lambda：`add_task("ping", lambda: http.get("/ping"))`。

---

## 2. 顶层 API（注册阶段）

### add_task(name, fn, weight=1, wait_min=0, wait_max=0)

注册一个任务。

| 参数 | 类型 | 说明 |
|---|---|---|
| `name` | str | 任务名（= 自动事务名，同时用于区分事务指标）；非空、≤128 字符、同脚本内唯一 |
| `fn` | callable | 任务函数，见上文签名 |
| `weight` | int | 相对权重，默认 1；0 表示不会被选中；全部为 0 时编译报错 |
| `wait_min` / `wait_max` | int/float（秒） | 任务执行后的思考时间范围，默认 0；按均匀分布取 `[wait_min, wait_max]`，上限 600 秒 |

任务按注册顺序保存在 `Program.Tasks()` 中；每次迭代按累计权重随机选择一个任务（每个 VU 有独立、
可复现的随机数种子）。

### add_vu_start(fn) / add_vu_stop(fn)

注册 VU 生命周期钩子，各自最多调用一次：

- `vu_start`：在 VU 第一次 `Iterate` 之前执行一次（适合登录、初始化变量）。钩子失败会让
  `VU.Start` 返回错误并记录脚本错误。
- `vu_stop`：VU 停止时执行一次（适合登出、清理）。即使运行 ctx 已被取消，也会用最多 10 秒的
  宽限 ctx 执行，便于 best-effort 清理；错误只记录、不返回。

钩子与任务函数一样可以接收 `ctx` 参数。

### 思考时间与加权

- 加权只影响“选择哪个任务”，不影响失败统计。
- 想在所有请求之间加固定间隔时，用 `util.sleep(seconds)`（可被取消/看门狗中断）或
  `add_task(..., wait_min=..., wait_max=...)`。
- 运行配置里的 `think_time_ms` 由引擎按其配置处理，与任务级 `wait_*` 相互独立。

---

## 3. ctx：每个 VU 的上下文

任务/钩子函数收到的 `ctx` 是 VU 级对象；也可以显式传给 `http.request(ctx, ...)` 和
`transaction(ctx, ...)`（可选，类型不符会报错）。所有可变状态最终落在 `host.Vars()`。

| 属性/方法 | 说明 |
|---|---|
| `ctx.vu_id` | int，当前 VU 编号（来自 `exec.Host.VUID()`） |
| `ctx.iteration` | int，当前 VU 的迭代序号，从 1 开始；`vu_start` 时为 0，`vu_stop` 时为最后一次迭代号 |
| `ctx.get(key, default=None)` | 读取变量（str）；不存在时返回 default |
| `ctx.set(key, value)` | 写入变量；value 支持 str/int/float/bool，`None` 表示删除；其他类型报错 |
| `ctx.unset(key)` | 删除变量，返回 bool 表示是否存在 |
| `ctx.vars` | 当前变量的只读快照 `dict`（str → str） |

> ctx 变量是**字符串**键值（与 `host.Vars()` 和运行配置的 `variables` 一致）。
> 需要结构化数据时，用 `r.json(...)` 就地解析，或存 JSON 字符串后自行处理。

示例：

```python
def task(ctx):
    ctx.set("token", "t-123")
    ctx.set("attempt", 0)
    if ctx.get("missing", "fallback") != "fallback":
        fail("ctx.get default is broken")
    for k in ctx.vars.keys():
        print(k, ctx.vars[k])
```

> Starlark 没有 `assert`；断言请写成 `if not cond: fail("...") `。

---

## 4. HTTP API

所有请求都通过 `exec.Host.Do` 执行；脚本本身不建立网络连接。

### 方法签名

```python
http.get(path, name="", headers={}, body="", expect_status=[], timeout_ms=0)
http.post(path, ...)
http.put(path, ...)
http.patch(path, ...)
http.delete(path, ...)

http.request(ctx, method, path, name="", headers={}, body="",
             expect_status=[], timeout_ms=0)
```

`ctx` 参数在 `http.*` 中是可选的（线程内部已绑定当前 VU），提供它是为了可读性并与
`http.request` 规范一致；传入别的 VU 的 ctx 会报错。

| 参数 | 说明 |
|---|---|
| `path` | 相对路径会拼接到运行配置的 `base_url`；`http://`/`https://` 开头的绝对 URL 原样使用 |
| `method` | `http.request` 必填，大小写不敏感，统一转大写 |
| `name` | 请求指标名；默认 `"METHOD path"`（如 `GET /v1/products`）。高基数（URL 带 ID）建议显式命名，如 `"GET /v1/products/{id}"` |
| `headers` | `dict[str, str]`，逐请求头；运行配置里的公共 headers 由引擎补充 |
| `body` | str（或 bytes）；不做 JSON 自动序列化 |
| `expect_status` | `int` 或 `list[int]`；空表示交给引擎默认（200–399）。不符合期望状态时该请求记为 target_error 且 `r.ok == False` |
| `timeout_ms` | int，0 表示使用引擎默认超时；上限 300000（5 分钟） |

URL 拼接规则：

- base `http://host/api` + path `/v1/x` → `http://host/api/v1/x`
- path 为绝对 URL → 原样保留
- path 以 `?`/`#` 开头 → 直接接在 base 后面（`http://host/api?q=1`）

### 错误语义

HTTP 失败**不会**抛成 Go error，也不会计入脚本错误：

- 传输失败、超时、连接拒绝、期望状态不匹配等 → `r.ok == False`，`r.error` 为描述；
- 脚本可以 `if not r.ok:` 决定重试/降级/继续；
- 失败会按 `exec.HTTPResponse.Outcome`（target_error / generator_error）计入指标，并影响当前事务 outcome。

真正会中断脚本的是**参数错误**（类型不对、路径为空等）与显式 `fail(...)`。

### 参数校验错误示例

```text
http.star:7:5: http.get: expect_status must be an int or a list of ints, got string
```

---

## 5. Response 对象

| 成员 | 类型 | 说明 |
|---|---|---|
| `r.status` | int | HTTP 状态码（传输失败时为 0） |
| `r.ok` | bool | `Err == nil` 且 outcome 为 success |
| `r.error` | str | 失败描述；成功时为空串 |
| `r.elapsed_ms` | int | 本次请求耗时（毫秒） |
| `r.text()` | str | 原始响应体 |
| `r.header(name)` | str | 响应头（大小写不敏感），不存在返回 `""` |
| `r.json(path="")` | value | 解析 JSON 并取路径；路径不存在返回 `None`，JSON 非法则报脚本错误 |

`json(path)` 路径语法：

- 空串 / `"$"` → 整个文档；
- `data.token` → 嵌套字段；
- `data.items[0].id` → 数组下标；
- 数字解析为 int（整数）或 float，`true/false` 为 bool，`null` 为 `None`，对象为 dict、数组为 list。

示例：

```python
r = http.get("/v1/profile")
if not r.ok:
    fail("profile failed: " + str(r.status))
token = r.json("data.token")
if token == None:
    fail("token missing")
print("elapsed", r.elapsed_ms, "request-id", r.header("X-Request-Id"))
```

---

## 6. 事务

```python
transaction(ctx, name, fn, continue_on_error=False)
```

- `name`：事务指标名（非空）。
- `fn`：事务体，无参可调用对象（通常是任务内定义的闭包）。返回值被忽略。
- `continue_on_error`：见下文。

### 显式事务

`transaction` 通过 `host.BeginTransaction/EndTransaction` 记录一个业务事务（TPS 来源）：

1. 事务内任何请求的 outcome 为 target_error / generator_error 时，事务 outcome 相应记为
   `target_error` / `generator_error`（generator 优先）；
2. 事务体内 `fail(...)` 或运行时错误 → 事务 outcome 记为 `generator_error`，错误继续向上传播
   （脚本错误由运行时记录）；
3. **禁止嵌套**：事务体内再调用 `transaction` 会直接报错；
4. 事务体即使出错也一定会调用 `EndTransaction` 收尾。

### continue_on_error

`continue_on_error` 只影响**脚本错误**（`fail`/运行时错误），不影响 HTTP 失败：

| 取值 | 事务体内脚本错误时 |
|---|---|
| `False`（默认） | `EndTransaction(generator_error)` 后错误向上传播，本次迭代失败 |
| `True` | 记录脚本错误、`EndTransaction(generator_error)`，`transaction` 正常返回 `None`，脚本继续执行 |

> 失败响应（`r.ok == False`）不会中断事务体，脚本总能自行判断；无论是否 continue_on_error，
> 事务 outcome 都会被正确标记。

### 自动事务

如果一次迭代里任务**没有**开启显式事务（`host.TransactionsStarted()` 未变化），运行时会调用
`host.RecordAutoTransaction(ctx, taskName, startedAt, outcome)`：

- 事务名 = 任务名；
- outcome：本次迭代无失败 → success；有失败响应 → 对应 target/generator_error；脚本错误 →
  generator_error；
- 这样每个任务迭代都会产生一个 TPS 样本，且不会被显式事务重复统计。

---

## 7. util 工具

| 调用 | 说明 |
|---|---|
| `util.sleep(seconds)` | 睡眠（秒，int/float，≤3600）。可被 run 取消或看门狗打断；注册阶段禁止 |
| `util.rand_int(a, b)` | 闭区间 `[a, b]` 内的随机整数（VU 独立种子，可复现） |
| `util.choice(seq)` | 从 list/tuple 中随机取一个元素；空序列报错 |
| `util.uuid()` | 随机 UUID v4 字符串 |
| `util.now_ms()` | 当前 Unix 毫秒时间戳 |
| `util.env(name, default="")` | 读取环境变量；未设置时返回 default（显式传 `None` 则返回 `None`） |

`util.rand_int/choice/uuid/now_ms/env` 在注册阶段也可用（例如生成脚本级常量）；`util.sleep`
与所有 `http.*`、`transaction` 一样只在 VU 执行阶段可用。

> 随机数使用每个 VU 独立的 `math/rand` 源，种子由 VU 编号确定性推导：相同用户数、相同脚本的
> 两次运行序列一致，便于复现问题。

---

## 8. print 与日志

`print(...)` 会把参数用空格连接后写入运行日志（`host.Logf`，宿主会做限流）。

- 注册阶段的 `print` 被收集为校验警告（不会发网络、不会污染运行日志）；
- VU 执行阶段的 `print` 走 `host.Logf`，频繁打印会占用日志限流额度，压测热路径不建议使用。

---

## 9. 编译与校验（Go API）

```go
type Options struct {
    Filename string  // 错误信息中的文件名，默认 "script.star"
    BaseURL  string  // 相对路径拼接前缀
    MaxValidationSteps uint64 // 注册阶段步数上限，默认 2_000_000
}

func Compile(source string, opts Options) (*Program, error)
func Validate(source string, opts Options) model.ValidationResult
func (p *Program) Tasks() []Task
func (p *Program) NewVU(host exec.Host) *VU
func (v *VU) Start(ctx context.Context) error
func (v *VU) Iterate(ctx context.Context) error
func (v *VU) Stop(ctx context.Context)
```

### 错误格式

语法/求值/解析错误都带 `file:line:col:` 位置：

```text
login.star:12:5: add_task: duplicate task name "browse"
login.star:3:1: no tasks registered: call add_task(name, fn, ...) at the top level
login.star:7:2: fail: login failed: status=401
```

### Validate 结果

`Validate` 只运行注册阶段，不创建 VU、不接触网络：

- `Valid`：是否通过注册校验；
- `Type`：固定为 `"starlark"`；
- `Errors`：`[{line, column, message}]`（语法、解析、注册错误）；
- `Warnings`：注册阶段 `print` 的内容（最多 10 条）；
- `Summary`：`{tasks, requests, transactions}`——`tasks` 为注册任务数，`requests` 为源码中
  `http.*` 调用点的粗估数量，`transactions` 固定为 0（运行期才知道事务数量）。

---

## 10. 沙箱与运行时限制

| 限制 | 行为 |
|---|---|
| 无文件 / OS / 网络模块 | Starlark 只暴露本文档列出的内建；`load()` 不可用（运行时报 “load not implemented”） |
| 无 `while`、无顶层 `if/for`、禁止全局重赋值、禁止递归 | 由 Starlark 解析/解析器选项强制，编译期报错 |
| 注册阶段步数上限 | `Options.MaxValidationSteps`，默认 2,000,000 步 |
| 单次执行看门狗 | 单个任务/钩子连续执行（含其 HTTP 调用）超过 **60 秒** 会被取消，记为脚本错误；任务后的 think time 不计入 |
| 运行期步数上限 | 单次任务/钩子约 1 亿步的上限作为看门狗之外的第二道保护 |
| 取消 | `Iterate/Start` 的 ctx 被取消时立即返回 `ctx.Err()`；`util.sleep` 等阻塞内建可被打断 |
| 全局只读 | 注册结束后模块全局被冻结；跨迭代状态只能放 ctx/host.Vars |

---

## 11. 性能提示

1. **避免高基数指标名**：动态 URL 用固定 name，如 `name="GET /v1/products/{id}"`。
2. **热路径不要 print**：日志有限流，但格式化与锁仍会产生开销。
3. **JSON 解析有成本**：只对需要的响应调用 `r.json(path)`，并取最小路径；大响应优先用
   `r.text()` 长度判断或服务端裁剪。
4. **headers 复用**：在任务内构造一次 dict 复用，避免每次请求重建（Starlark 字面量在热路径也会分配）。
5. **ctx 变量是字符串**：频繁读写大对象不如在单次任务内用局部变量。
6. **不要用 Starlark 做大规模计算**（例如百万次循环）；计算应放在目标服务或预生成数据。
7. **每 VU 一个线程**：任务函数在 VU 内串行执行；需要并发由 users/spawn_rate 控制，脚本内不要自旋等待。
8. **失败处理**：`if not r.ok` 分支比 `fail()` 更轻量；`fail` 会产生脚本错误指标与日志。

---

## 12. 常见问题

**Q: 为什么顶层 `http.get(...)` 报 “not allowed during registration phase”？**
A: 注册阶段只允许声明式配置。把请求移入任务函数或 `add_vu_start` 钩子。

**Q: 任务函数必须带 ctx 参数吗？**
A: 不必。`def task():` 或 `lambda: ...` 都可以；需要 VU 上下文时才声明 `def task(ctx):`。

**Q: 登录一次、所有后续请求复用 token 怎么写？**
A: 在 `add_vu_start` 里登录并 `ctx.set("token", ...)`；任务里 `ctx.get("token")`。参考
[examples/login.star](../examples/login.star)。

**Q: 事务里的 5xx 会让脚本中断吗？**
A: 不会。`r.ok == False`，事务 outcome 记为 target_error；`fail()` 才会中断（或在
`continue_on_error=True` 时被事务吞掉并记录）。

**Q: 显式事务和自动事务会重复统计吗？**
A: 不会。一次迭代内只要调用过 `transaction`，该次迭代就不再记录自动事务。

---

## 13. 更多示例

- [examples/login.star](../examples/login.star)：登录 / Token 复用 / 加权 / 事务 / 条件
- [examples/complex.star](../examples/complex.star)：多方法 HTTP、`expect_status`、自动与显式事务、
  `continue_on_error`、ctx 变量、util、VU 钩子

示例脚本由 `internal/script/examples_test.go` 在 `go test` 中自动校验，保证与运行时能力同步。

---

## 14. 自定义指标（metric.*）

```python
orders = metric.counter("orders")
depth = metric.gauge("queue_depth")
latency = metric.trend("checkout_latency")

def task():
    orders.add(1)
    depth.add(8)
    latency.add(42.5)
add_task("task", task)
```

| API | 语义 | 报告字段 |
|---|---|---|
| `metric.counter(name)` | 累加计数（`add(v)`） | `count/sum/min/max` |
| `metric.gauge(name)` | 取最后值（`add(v)`） | `last/min/max` |
| `metric.trend(name)` | 观测分布（`add(v)`） | `p50/p95/count/min/max` |

- 只能在 VU 执行阶段调用 `add`；注册阶段会报错。
- 指标名限制 `[A-Za-z_][A-Za-z0-9_.-]{0,63}`；总数上限 100（超出折叠 `other`）。
- 数值支持 int/float；非数值参数报脚本错误；NaN/Inf 被忽略。
- 自定义指标不参与 QPS/TPS/阈值，只作为业务观测附加到报告。

---

## 15. 运行级钩子：setup / teardown / summary

```python
def setup(ctx):
    # 运行开始前执行一次（可发 HTTP，例如准备测试数据）
    r = http.post("/api/testdata", body='{"reset":true}')
    if not r.ok:
        fail("seed failed: " + str(r.status))

def teardown(ctx):
    http.delete("/api/testdata")

def summary():
    return {"summary.md": "# my report", "junit.xml": "<testsuite/>"}

add_setup(setup)
add_teardown(teardown)
add_summary(summary)
add_task("task", task)
```

| 钩子 | 时机 | 说明 |
|---|---|---|
| `add_setup(fn)` | 所有 VU 启动前一次 | 失败即终止运行（错误表 class=setup）；预算 60s |
| `add_teardown(fn)` | 所有 VU 停止后一次 | 失败只记录告警（class=teardown）；预算 10s |
| `add_summary(fn)` | 报告生成后 | 返回 `{文件名: 内容}`，存入运行目录 artifacts/ 并进入 ZIP |

- setup/teardown 可以接收 `ctx`（也可零参）；summary 必须零参。
- summary 文件名必须是纯文件名（≤128 字符），最多 10 个文件，单文件 ≤1MiB。
- artifacts 同时写入报告的 `artifacts[]` 字段与 ZIP 的 `artifacts/` 目录。
- 每个钩子只能注册一次；在任务函数内调用注册 API 会报错。
