# gostress architecture (v1)

gostress is a single-binary Go load generator with an embedded web UI.

## Packages

| package | responsibility |
|---|---|
| internal/model | shared JSON/domain types (RunConfig, Snapshot, Report, Rate, ...) |
| internal/exec | boundary contract between scenario runtimes and the load engine (Host, HTTPRequest/Response) |
| internal/scenario | YAML scenario IR, parser, validation, templates, extraction/assertion |
| internal/script | Starlark runtime (tasks, hooks, http API, transactions, sandbox) |
| internal/engine | VU loop, spawner, HTTP driver, transaction accounting, IR executor |
| internal/metrics | counters, HDR latencies, 1s series, snapshots |
| internal/health | runtime/metrics process health monitor, thresholds, preflight warnings |
| internal/hostmon | machine-level CPU/memory/disk/network/IO sampler, host health, preflight |
| internal/platform | build-tagged OS resource limits (ports/fds/rss) |
| internal/control | single-active-run manager, lifecycle state machine, report finalization |
| internal/store | file persistence for scripts and runs |
| internal/api | REST + SSE + embedded static assets |
| web | zero-build HTML/CSS/ES module UI, embedded with go:embed |
| cmd/gostress | CLI: serve, run, validate, selftest, version |

## Data flow

```
Web UI/CLI -> control.RunManager -> compiled scenario or Starlark program
  -> N VU goroutines -> exec.Host (HTTP + metrics + health) -> target
  -> metrics.Collector -> Snapshot (REST/SSE) / Report (disk)
hostmon (always-on) -> SystemSnapshot/SystemPoint -> control tick + /host API/SSE
```

## Invariants

- Only one active run per process.
- QPS counts target-facing HTTP requests; TPS counts completed business transactions.
- Generator-side failures (`generator_error`) are excluded from target QPS/TPS quality.
- Per-request hot path: no logging, no JSON, no channels, no global locks.
- Every run is reproducible from the stored script snapshot + config + seed.
