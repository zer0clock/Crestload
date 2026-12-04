# Internal package contracts (v1)

These APIs are consumed by other packages. Keep the exported signatures stable;
message the lead before changing one.

## internal/metrics

```go
package metrics

type Options struct {
    RunID      string
    RunName    string
    StartedAt  time.Time
    Config     model.RunConfig
    Script     model.ScriptInfo
    SeriesLimit int // default 14400 (4h at 1Hz)
}

func New(opts Options) *Collector
func (c *Collector) RecordRequest(name string, outcome model.Outcome, elapsed time.Duration, bytesIn, bytesOut int64, errClass string)
func (c *Collector) RecordTransaction(name string, outcome model.Outcome, elapsed time.Duration)
func (c *Collector) RecordError(class, side, message, sample string)
func (c *Collector) SetUsers(users model.UsersSnapshot)
// Tick closes one interval. It snapshots+resets interval histograms and appends
// one model.SeriesPoint. now must be the interval-close time (taken after the
// health sample) so counts and dt cover the same window. gen is the latest
// health sample.
func (c *Collector) Tick(now time.Time, gen model.GeneratorSnapshot) model.SeriesPoint
// TickFinal is Tick for the last, partial interval (SeriesPoint.Partial=true).
func (c *Collector) TickFinal(now time.Time, gen model.GeneratorSnapshot) model.SeriesPoint
// Snapshot returns an immutable snapshot. includeSeries limits series to the
// most recent 600 points when false (API default) or all points when true.
func (c *Collector) Snapshot(now time.Time, includeSeries bool) model.Snapshot
// FinalSnapshot uses the final elapsed duration and marks quality.
func (c *Collector) FinalSnapshot(now time.Time) model.Snapshot
func (c *Collector) Series() []model.SeriesPoint
``

Semantics:
- Requests: outcome counts; qps = (success + target_errors)/elapsed, generator
  errors excluded from qps but included in total/generator_errors.
- Latency HDR: 1µs..120s, 3 significant digits, per metric name under a mutex.
  Generator errors do not record latency. Target errors and successes do.
- TPS: transactions_total; tps = (success + target_errors)/elapsed.
- Failure rates per the formulas in the v1 plan.
- Current rates use the last 10 complete 1s buckets.
- Snapshot returns requests/transactions sorted by name; errors capped (50 classes,
  3 samples each); metric cardinality capped at 1000 names.
- Quality.health_state from gen.State; GeneratorLimited = gen.State == critical.
- No calls into other internal packages except model.

## internal/health

```go
package health

type Config struct {
    Thresholds model.HealthThresholds // zero fields = defaults
    CPUs       int
}

func New(cfg Config) *Monitor
func (m *Monitor) Sample(now time.Time) model.GeneratorSnapshot
func (m *Monitor) Current() model.GeneratorSnapshot
func (m *Monitor) Limited() bool
func (m *Monitor) State() model.HealthState

func Preflight(cfg model.RunConfig, dataDir string) []model.PreflightWarning
func Environment() model.Environment
``

- Use runtime/metrics: process CPU busy fraction from /cpu/classes/total and
  /cpu/classes/idle; GC share from /cpu/classes/gc/total; scheduler P99 from
  /sched/latencies:seconds; goroutines /sched/goroutines:goroutines; heap from
  /memory/classes/total:bytes. No third-party metrics lib.
- Default thresholds: CPU warn 0.85 / crit 0.95 (3 consecutive samples); GC warn
  0.10 / crit 0.20; sched P99 warn 2ms / crit 10ms. State ok/warn/critical.
- Keep up to 100 HealthEvents, record only state changes and critical entries.
- Preflight warnings: data dir writable, connection budget from platform, DNS
  resolve of base_url and ws_base_url hosts (3s each), resource info. Warnings only, never block.
- Environment(): hostname, OS, arch, CPUs, Go version, crestload version via
  internal/version, started_at = now, limits map from platform.
- Health may import platform, model, version.

## internal/platform

```go
package platform

type Limits struct {
    DynamicPorts int
    MaxOpenFiles int
    Detail       map[string]string
}

func Detect() Limits
func RSSMB() float64
``

- Windows: dynamic port range (default 49152-65535 = 16384) and handle limits;
  read registry if easy, otherwise return the standard default in Detail.
- Unix: syscall.Getrlimit(RLIMIT_NOFILE); port range from /proc if available.
- RSS via OS-specific APIs; return 0 when unavailable.
- Use build tags (windows.go / unix.go).

## internal/script

```go
package script

type Options struct {
    Filename string
    BaseURL  string
    MaxValidationSteps uint64 // default 2_000_000
}

type Task struct {
    Name       string
    Weight     int
    WaitMinMS  int
    WaitMaxMS  int
}

type Program struct{ /* opaque */ }

// Compile parses and registers tasks/hooks. It must not perform HTTP calls.
func Compile(source string, opts Options) (*Program, error)
// Validate returns structured errors/warnings and a summary. It runs only the
// registration phase and never contacts the network.
func Validate(source string, opts Options) model.ValidationResult
// Tasks returns registered tasks in registration order.
func (p *Program) Tasks() []Task
func (p *Program) NewVU(host exec.Host) *VU

type VU struct{ /* opaque */ }

func (v *VU) Start(ctx context.Context) error
// Iterate selects a weighted task, executes it, applies think time and returns
// any script error. HTTP errors are not returned as Go errors; they are recorded
// through the host and visible on the response.
func (v *VU) Iterate(ctx context.Context) error
func (v *VU) Stop(ctx context.Context)
``

Starlark builtins (predeclared globals):
- http.get/post/put/patch/delete/request(ctx, path, name="", headers={}, body="",
  expect_status=[], timeout_ms=0)
- Response: .status .ok .error .elapsed_ms .json(path) .text() .header(name)
- ctx: .vu_id .iteration .get(k, default) .set(k,v) .unset(k) .vars
- transaction(ctx, name, fn, continue_on_error=False)
- add_task(name, fn, weight=1, wait_min=0, wait_max=0)
- add_vu_start(fn), add_vu_stop(fn)
- util.sleep(seconds), util.rand_int(a,b), util.choice(seq), util.uuid(),
  util.now_ms(), util.env(name, default)
- No file/OS/external load access. print is rate-limited through host.Logf.
- Registration phase must reject host/network calls.
- Think time: after each task, sleep uniform wait_min..wait_max seconds.
- Auto transaction: if a task iteration recorded no explicit transaction, call
  host.RecordAutoTransaction with the task name. Nested explicit transactions
  are an error.
- Script errors: call host.RecordScriptError("script", err) and return err.
- The script package must import only stdlib, go.starlark.net, model, exec.
``

## internal/exec（协议契约，v1.2）

```go
package exec

type ProtocolKind string // websocket|mysql|clickhouse|kafka

type Connection struct { Name string; Kind ProtocolKind; MySQL *MySQLConfig; ClickHouse *ClickHouseConfig; Kafka *KafkaConfig }
type ProtocolRequest struct { Kind ProtocolKind; Name, Connection string; Timeout time.Duration; Capture bool; MaxBodyBytes int64; Check func(*HTTPResponse) error; WebSocket *WebSocketRequest; SQL *SQLRequest; Kafka *KafkaRequest }

type ProtocolHost interface {
    DoProtocol(ctx context.Context, req *ProtocolRequest) *HTTPResponse
}
```

- Host.Do 保持不变；协议操作通过可选 ProtocolHost 执行，Starlark/旧 Host 不受影响。
- 所有协议结果复用 HTTPResponse（Body/Header/Status/Elapsed/Err/Outcome），引擎统一记录一次请求指标。
- exec 还提供 ClassifyNetworkError 与 TruncateString 供引擎/驱动共享。

## internal/proto（协议驱动，v1.2）

```go
package proto

func NewRuntime(runID string, conns map[string]exec.Connection) (*Runtime, error)
func (r *Runtime) NewVU(id int) *VU
func (r *Runtime) Close()
func (v *VU) Do(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse
func (v *VU) Close()
```

- Runtime 持有 run 级 MySQL pool / ClickHouse HTTP client / Kafka producer；VU 持有 WS 连接与 Kafka consumer。
- 错误 class 见 docs/protocols.md；Close/VU.Close 幂等，engine 在 run/VU 结束时调用。
- 驱动不写日志、不访问 model/metrics；只依赖 exec/model 与第三方客户端。

## internal/engine（协议集成，v1.2）

- `YAMLFactory` 额外实现 `Protocols() *proto.Runtime` 与 `Close()`，engine.New 检测后创建 VU 级协议状态。
- `vuHost.DoProtocol` 实现 exec.ProtocolHost；超时/取消/Check/指标/错误记录与 Host.Do 对齐。
- engine 只导入 execution 层内部包（scenario/proto）与 foundation。
