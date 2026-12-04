#!/usr/bin/env bash
# 端口/TIME_WAIT 风暴回归：压测机本地可控靶机，不依赖 192.0.2.107。
#
#   ./scripts/bottleneck-repro.sh [users] [timeout] [duration] [scenario]
#
# 默认 3000 VU / 500ms / 60s：足以在默认 28k 端口池上复现
# "cannot assign requested address"，用来验证生成端在风暴下的自保行为。
# 目标地址刻意用本机非回环 IP：tcp_tw_reuse=2 只对回环生效，会掩盖问题。
#
# 产物（默认 /tmp/crestload-storm）：report.json、cpu.pprof、run.*.log。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
USERS="${1:-3000}"
TIMEOUT="${2:-500ms}"
DURATION="${3:-60s}"
SCENARIO="${4:-$ROOT/examples/benchmark.yaml}"
OUT="${OUT:-/tmp/crestload-storm}"
TARGET_IP="${TARGET_IP:-$(hostname -I | awk '{print $1}')}"
PORT="${PORT:-19200}"
PROFILE_SECONDS="${PROFILE_SECONDS:-15}"
MOCK_DELAY_MS="${MOCK_DELAY_MS:-1200}"

mkdir -p "$OUT"
# rz/scp 上传的二进制会丢失可执行位，这里补一次。
chmod +x "$ROOT/dist/crestload-linux-amd64" "$ROOT/dist/mockapi-linux-amd64" 2>/dev/null || true

# blackhole 靶机：accept 后既不读也不关，客户端超时关闭的 socket 会停在
# FIN_WAIT_2 并继续占用本地端口 60s——这是本地复现 EADDRNOTAVAIL 的关键。
# mockapi --delay-ms 会在 ctx 取消时立刻关连接，反而看不到端口积压。
if [ "${TARGET_MODE:-mockapi}" = "blackhole" ]; then
  python3 -u - "$PORT" >"$OUT/blackhole.log" 2>&1 <<'PY' &
import resource, socket, sys, time
try:
    resource.setrlimit(resource.RLIMIT_NOFILE, (1048576, 1048576))
except Exception:
    pass
port = int(sys.argv[1])
srv = socket.socket()
srv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
srv.bind(("0.0.0.0", port))
srv.listen(65535)
held = []
while True:
    try:
        conn, _ = srv.accept()
    except OSError:
        time.sleep(0.01)
        continue
    held.append(conn)
PY
  MOCK_PID=$!
else
  "$ROOT/dist/mockapi-linux-amd64" --listen "0.0.0.0:$PORT" --body-size 64 --delay-ms "$MOCK_DELAY_MS" >"$OUT/mockapi.log" 2>&1 &
  MOCK_PID=$!
fi
cleanup() {
  kill "$MOCK_PID" 2>/dev/null || true
  wait "$MOCK_PID" 2>/dev/null || true
}
trap cleanup EXIT

sleep 1
# 黑盒靶机要持有上万个 socket，默认 fd 上限会让 accept 先失败。
ulimit -n 1048576 2>/dev/null || true

echo "storm: users=$USERS timeout=$TIMEOUT duration=$DURATION target=http://$TARGET_IP:$PORT delay=${MOCK_DELAY_MS}ms"

"$ROOT/dist/crestload-linux-amd64" run -f "$SCENARIO" \
  --base-url "http://$TARGET_IP:$PORT" \
  --users "$USERS" --spawn-rate "$USERS" --duration "$DURATION" \
  --timeout "$TIMEOUT" --no-http-trace \
  --report "$OUT/report.json" --pprof 127.0.0.1:6061 \
  >"$OUT/run.out" 2>"$OUT/run.err" &
RUN_PID=$!

sleep 5
curl -s -o "$OUT/goroutines.txt" "http://127.0.0.1:6061/debug/pprof/goroutine?debug=1" || true
curl -s -o "$OUT/mutex.txt" "http://127.0.0.1:6061/debug/pprof/mutex?debug=1" || true
curl -s -o "$OUT/cpu.pprof" "http://127.0.0.1:6061/debug/pprof/profile?seconds=$PROFILE_SECONDS" || true
wait "$RUN_PID" || true

python3 - "$OUT/report.json" <<'PY'
import json, sys
report = json.load(open(sys.argv[1]))
gen = report.get("generator") or {}
quality = report.get("quality") or {}
print("status=%s users=%s elapsed=%.0fs" % (report.get("status"), (report.get("config") or {}).get("users"), report.get("elapsed_seconds") or 0))
print("qps=%.0f fail=%.3f target_errors=%d generator_errors=%d" % (
    (report.get("qps") or {}).get("avg") or 0,
    (report.get("qps") or {}).get("failure_rate") or 0,
    (report.get("qps") or {}).get("target_errors") or 0,
    (report.get("qps") or {}).get("generator_errors") or 0))
print("cpu=%.3f cores=%.2f sched99=%.1fms mutex=%.0fms/s state=%s" % (
    gen.get("cpu") or 0, gen.get("cpu_cores") or 0, gen.get("sched_p99_ms") or 0,
    gen.get("mutex_wait_ms") or 0, gen.get("state")))
print("generator_limited=%s reasons=%s" % (quality.get("generator_limited"), quality.get("generator_reasons")))
PY