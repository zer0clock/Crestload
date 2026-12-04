#!/usr/bin/env python3
"""Charts for the fine-grained bottleneck scan (4 tools)."""
import csv, os
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt

BASE = os.environ.get("MATRIX_BASE", "/opt/bench/fine")
OUT = os.environ.get("CHART_DIR", "/opt/bench/fine-charts")
os.makedirs(OUT, exist_ok=True)
rows = [r for r in csv.DictReader(open(os.path.join(BASE, "summary.csv")))
        if int(r["users"]) <= 5000]
tools = ["crestload", "k6", "locust", "jmeter"]
colors = {"crestload": "#1f77b4", "k6": "#ff7f0e", "locust": "#2ca02c", "jmeter": "#9467bd"}
markers = {"crestload": "o", "k6": "s", "locust": "^", "jmeter": "D"}


def series(tool, col):
    d = {int(r["users"]): float(r[col]) for r in rows if r["tool"] == tool}
    xs = sorted(d)
    return xs, [d[x] for x in xs]


def line(ax, col, title, ylabel):
    for t in tools:
        xs, ys = series(t, col)
        ax.plot(xs, ys, marker=markers[t], color=colors[t], label=t, linewidth=2, markersize=5)
    ax.set_title(title, fontsize=12)
    ax.set_xlabel("Concurrent VUs", fontsize=10)
    ax.set_ylabel(ylabel, fontsize=10)
    ax.set_xscale("log")
    ax.grid(True, which="both", alpha=0.25)
    ax.legend(frameon=False, fontsize=9)


fig, axes = plt.subplots(2, 2, figsize=(13, 9.5))
line(axes[0][0], "qps", "Throughput vs concurrency", "QPS")
line(axes[0][1], "gen_cpu_cores", "Load-generator CPU vs concurrency", "CPU cores")
axes[0][1].axhline(16, color="gray", linestyle="--", linewidth=1, label="16 hardware threads")
axes[0][1].legend(frameon=False, fontsize=9)
line(axes[1][0], "sys_cpu_pct", "Whole-machine CPU utilization (gen + target + kernel)", "System CPU %")
axes[1][0].axhline(100, color="gray", linestyle="--", linewidth=1)
line(axes[1][1], "cpu_us_per_req", "CPU cost per request", "microseconds / request")
for ax in axes.flat:
    ax.set_ylim(bottom=0)
fig.tight_layout()
fig.savefig(os.path.join(OUT, "fine-overview.png"), dpi=160)
plt.close(fig)

fig, axes = plt.subplots(1, 2, figsize=(13, 4.8))
for t in tools:
    xs, ys = series(t, "qps")
    peak = max(ys)
    axes[0].plot(xs, [y / peak * 100 for y in ys], marker=markers[t], color=colors[t], label=t, linewidth=2)
axes[0].set_title("QPS relative to each tool's peak (100% = peak)", fontsize=12)
axes[0].set_xlabel("Concurrent VUs"); axes[0].set_ylabel("% of peak throughput")
axes[0].set_xscale("log"); axes[0].grid(True, which="both", alpha=0.25); axes[0].legend(frameon=False)
axes[0].axhline(99, color="gray", linestyle="--", linewidth=1)
for t in tools:
    xs, ys = series(t, "sys_cpu_pct")
    axes[1].plot(xs, ys, marker=markers[t], color=colors[t], label=t, linewidth=2)
axes[1].set_title("Whole-machine CPU saturation", fontsize=12)
axes[1].set_xlabel("Concurrent VUs"); axes[1].set_ylabel("System CPU %")
axes[1].set_xscale("log"); axes[1].grid(True, which="both", alpha=0.25); axes[1].legend(frameon=False)
axes[1].axhline(90, color="orange", linestyle=":", linewidth=1)
axes[1].axhline(97, color="red", linestyle=":", linewidth=1)
fig.tight_layout()
fig.savefig(os.path.join(OUT, "fine-knee.png"), dpi=160)
plt.close(fig)

# Memory chart: RSS is the most differentiating dimension for JMeter.
fig, ax = plt.subplots(figsize=(8, 5))
for t in tools:
    xs, ys = series(t, "gen_rss_avg_mb")
    ax.plot(xs, [y / 1024.0 for y in ys], marker=markers[t], color=colors[t], label=t, linewidth=2, markersize=5)
ax.set_title("Load-generator memory (RSS)", fontsize=12)
ax.set_xlabel("Concurrent VUs"); ax.set_ylabel("GiB")
ax.set_xscale("log"); ax.grid(True, which="both", alpha=0.25); ax.legend(frameon=False)
ax.set_ylim(bottom=0)
fig.tight_layout()
fig.savefig(os.path.join(OUT, "fine-memory.png"), dpi=160)
plt.close(fig)
print("charts written to", OUT)
