#!/usr/bin/env python3
"""Fine-grained knee analysis: marginal QPS / CPU per extra 100 VUs."""
import csv, json, os

BASE = os.environ.get("MATRIX_BASE", "/opt/bench/fine")
rows = list(csv.DictReader(open(os.path.join(BASE, "summary.csv"))))
tools = ["crestload", "k6", "locust"]

def f(r, k):
    try:
        return float(r[k])
    except (KeyError, TypeError, ValueError):
        return 0.0

data = {}
for t in tools:
    data[t] = sorted([r for r in rows if r["tool"] == t], key=lambda r: int(r["users"]))

print("== 边际分析：每增加 100 VU 的增量 ==")
for t in tools:
    d = data[t]
    print("\n### %s" % t)
    print("%6s %10s %9s %8s %10s %10s %9s %9s" % ("VUs", "QPS", "dQPS/100", "CPU", "dCPU/100", "QPS/core", "sys%", "p95"))
    prev = None
    for r in d:
        n = int(r["users"]); q = f(r, "qps"); c = f(r, "gen_cpu_cores")
        if prev:
            pn, pq, pc = prev
            dq = (q - pq) / ((n - pn) / 100.0)
            dc = (c - pc) / ((n - pn) / 100.0)
        else:
            dq = dc = float("nan")
        print("%6d %10.0f %9s %8.2f %10s %10.0f %8.1f%% %8.1f" % (
            n, q, ("%.0f" % dq) if prev else "-", c, ("%.2f" % dc) if prev else "-",
            q / c if c else 0, f(r, "sys_cpu_pct"), f(r, "http_p95_ms")))
        prev = (n, q, c)

print("\n\n== 拐点判定（吞吐增长 < 5% 且 CPU 已 >90%）==")
for t in tools:
    d = data[t]
    peak = max(d, key=lambda r: f(r, "qps"))
    peak_q = f(peak, "qps")
    print("\n### %s  峰值 QPS=%.0f @ %s VU" % (t, peak_q, peak["users"]))
    prev = None
    for r in d:
        n = int(r["users"]); q = f(r, "qps"); c = f(r, "gen_cpu_cores"); s = f(r, "sys_cpu_pct")
        if prev:
            growth = (q - prev[1]) / prev[1] * 100 if prev[1] else 0
            print("  %5d: QPS=%8.0f (+%5.1f%% vs 上一档)  CPU=%5.2f  sys=%5.1f%%  距峰值=%5.1f%%" % (
                n, q, growth, c, s, (q - peak_q) / peak_q * 100))
        prev = (n, q)
