#!/usr/bin/env python3
"""Summarise and chart the connection-count control experiment."""
import glob, json, os, csv
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt

BASE = "/opt/bench/connctl"
OUT = "/opt/bench/conn-charts"
os.makedirs(OUT, exist_ok=True)


def load(fmt, users):
    rows = []
    for k in range(1, 6):
        d = os.path.join(BASE, fmt % (k, users))
        p = os.path.join(d, "meta.json")
        if not os.path.exists(p):
            continue
        m = json.load(open(p))
        s = m.get("summary", {})
        r = m.get("result", {})
        rows.append({
            "conn": k,
            "qps": r.get("qps", 0),
            "tps": r.get("tps", 0),
            "cpu": s.get("cpu_cores", 0),
            "rss": s.get("rss_mb_avg", 0),
            "fds": s.get("fds_max", 0),
            "sys": s.get("sys_cpu_pct", 0),
            "fail": r.get("fail", 0),
        })
    return rows


data = {
    "crestload500": load("conn%d-%d", 500),
    "crestload1000": load("conn%d-%d", 1000),
    "locust500": load("locust-conn%d-%d", 500),
}
with open(os.path.join(OUT, "connctl.json"), "w") as f:
    json.dump(data, f, indent=2)
with open(os.path.join(OUT, "connctl.csv"), "w", newline="") as f:
    w = csv.writer(f)
    w.writerow(["series", "conns_per_vu", "qps", "tps", "cpu_cores", "rss_mb", "fds", "sys_cpu_pct", "fail"])
    for name, rows in data.items():
        for r in rows:
            w.writerow([name, r["conn"], round(r["qps"]), round(r["tps"]), round(r["cpu"], 2),
                        round(r["rss"]), r["fds"], round(r["sys"], 1), r["fail"]])

fig, axes = plt.subplots(1, 3, figsize=(15, 4.6))
series = [
    ("crestload500", "crestload @500 VU", "#1f77b4", "o"),
    ("crestload1000", "crestload @1000 VU", "#1f77b4", "s"),
    ("locust500", "Locust @500 VU", "#2ca02c", "^"),
]
for ax, key, title, ylabel in [
    (axes[0], "cpu", "Load-generator CPU vs connections", "CPU cores"),
    (axes[1], "rss", "Load-generator memory vs connections", "MiB"),
    (axes[2], "qps", "Throughput vs connections", "QPS"),
]:
    for name, label, color, marker in series:
        rows = data[name]
        if not rows:
            continue
        xs = [r["conn"] for r in rows]
        ys = [r[key] for r in rows]
        ls = "-" if marker == "o" else ("--" if marker == "s" else "-")
        ax.plot(xs, ys, marker=marker, color=color, label=label, linewidth=2, linestyle=ls, markersize=6)
    ax.set_title(title, fontsize=12)
    ax.set_xlabel("Connections per VU (HTTP pool + WS)")
    ax.set_ylabel(ylabel)
    ax.set_xticks([1, 2, 3, 4, 5])
    ax.grid(True, alpha=0.25)
    if key == "qps":
        ax.set_ylim(bottom=0)
    ax.legend(frameon=False, fontsize=9)
fig.tight_layout()
fig.savefig(os.path.join(OUT, "connctl.png"), dpi=160)
plt.close(fig)

print("wrote charts")
for name, rows in data.items():
    print(name)
    for r in rows:
        print("  conn%d qps=%.0f cpu=%.2f rss=%.0f fds=%d sys=%.1f fail=%d" % (
            r["conn"], r["qps"], r["cpu"], r["rss"], r["fds"], r["sys"], r["fail"]))
