#!/usr/bin/env python3
"""Summarize the matrix: tool results + generator resources + target resources."""
import csv
import glob
import json
import os

BASE = os.environ.get("MATRIX_BASE", "/opt/bench/matrix")
MON = "/opt/bench/local-target/monitor.csv"


def target_window(a, b):
    rows = list(csv.DictReader(open(MON)))
    win = [r for r in rows if a <= float(r["epoch"]) <= b]
    if len(win) < 2:
        return None
    f, l = win[0], win[-1]
    dt = float(l["epoch"]) - float(f["epoch"])
    return {
        "cpu_cores": (float(l["cpu_s"]) - float(f["cpu_s"])) / dt if dt > 0 else 0,
        "rss_mb": float(l["rss_mb"]),
        "procs": int(l["procs"]),
    }


def p95_crestload(d):
    http = [r["p95_ms"] for r in d.get("requests", []) if r["name"].startswith("http")]
    ws = [r["p95_ms"] for r in d.get("requests", []) if r["name"].startswith("ws")]
    return (max(http) if http else 0, max(ws) if ws else 0)


def parse_crestload(out):
    qps = tps = errs = 0.0
    hp = wp = 0.0
    count = 0
    for p in glob.glob(os.path.join(out, "crestload-*.json")):
        d = json.load(open(p))
        qps += d["qps"]["avg"]
        tps += d["tps"]["avg"]
        errs += d["qps"].get("target_errors", 0) + d["qps"].get("generator_errors", 0)
        a, b = p95_crestload(d)
        hp = max(hp, a)
        wp = max(wp, b)
        count += d["qps"].get("total", 0)
    return {"qps": qps, "tps": tps, "fail": errs, "http_p95": hp, "ws_p95": wp, "requests": count}


def parse_k6(out, duration):
    http = ws = tx = failed = werr = berr = 0
    hp = wp = 0.0
    for p in glob.glob(os.path.join(out, "k6-*.json")):
        d = json.load(open(p))["metrics"]
        http += d.get("http_reqs", {}).get("values", {}).get("count", 0)
        ws += d.get("ws_msgs_sent", {}).get("values", {}).get("count", 0)
        for k in ["tx_http_read", "tx_http_write", "tx_ws_echo", "tx_ws_fixed"]:
            tx += d.get(k, {}).get("values", {}).get("count", 0)
        failed += d.get("http_req_failed", {}).get("values", {}).get("passes", 0)
        werr += d.get("ws_errors", {}).get("values", {}).get("count", 0)
        berr += d.get("body_errors", {}).get("values", {}).get("count", 0)
        hp = max(hp, d.get("http_req_duration", {}).get("values", {}).get("p(95)", 0))
        wp = max(wp, d.get("ws_latency", {}).get("values", {}).get("p(95)", 0))
    return {"qps": (http + ws) / duration, "tps": tx / duration, "fail": failed + werr + berr,
            "http_p95": hp, "ws_p95": wp, "requests": http + ws, "http": http, "ws": ws}


def parse_locust(out, duration):
    http = ws = tx = failed = 0
    hp = wp = 0.0
    seen = set()
    for p in glob.glob(os.path.join(out, "locust-*_stats.csv")):
        if "history" in p:
            continue
        key = os.path.basename(p)
        if key in seen:
            continue
        seen.add(key)
        for row in csv.DictReader(open(p)):
            if not row.get("Type") or row.get("Name") == "Aggregated":
                continue
            c = int(float(row["Request Count"]))
            f = int(float(row["Failure Count"]))
            typ = row["Type"]
            if typ == "TX":
                tx += c
                continue
            if typ == "WS":
                ws += c
                wp = max(wp, float(row["95%"]))
            else:
                http += c
                hp = max(hp, float(row["95%"]))
            failed += f
    return {"qps": (http + ws) / duration, "tps": (tx + ws) / duration, "fail": failed,
            "http_p95": hp, "ws_p95": wp, "requests": http + ws, "http": http, "ws": ws}


JM_HTTP = ("GET /ping", "GET /json", "POST /api/echo")
JM_WS = ("ws-echo", "ws-fixed")
JM_OPEN = ("open ws-echo", "open ws-fixed")


def pct(values, q):
    if not values:
        return 0.0
    values = sorted(values)
    k = max(0, min(len(values) - 1, int(round((q / 100.0) * (len(values) - 1)))))
    return values[k]


def parse_jmeter(out, duration):
    http = ws = tx = failed = 0
    http_lat = []
    ws_lat = []
    for p in glob.glob(os.path.join(out, "jmeter-*.jtl")):
        for row in csv.DictReader(open(p)):
            label = row.get("label", "")
            ok = row.get("success") == "true"
            el = float(row.get("elapsed") or 0)
            if label in JM_OPEN:
                if not ok:
                    failed += 1
                continue
            if label in JM_HTTP:
                http += 1
                http_lat.append(el)
                if not ok:
                    failed += 1
                if label == "GET /ping":
                    tx += 1
            elif label in JM_WS:
                ws += 1
                ws_lat.append(el)
                if not ok:
                    failed += 1
                tx += 1
            elif not ok:
                failed += 1
    return {"qps": (http + ws) / duration, "tps": tx / duration, "fail": failed,
            "http_p95": pct(http_lat, 95), "ws_p95": pct(ws_lat, 95),
            "requests": http + ws, "http": http, "ws": ws}


def main():
    rows = []
    for tool in ["crestload", "k6", "locust", "jmeter"]:
        levels = []
        for d in os.listdir(os.path.join(BASE, tool)) if os.path.isdir(os.path.join(BASE, tool)) else []:
            if d.isdigit() and os.path.exists(os.path.join(BASE, tool, d, "meta.json")):
                levels.append(int(d))
        for n in sorted(levels):
            out = os.path.join(BASE, tool, str(n))
            mp = os.path.join(out, "meta.json")
            if not os.path.exists(mp):
                continue
            m = json.load(open(mp))
            s = m.get("summary", {})
            if tool == "crestload":
                r = parse_crestload(out)
            elif tool == "k6":
                r = parse_k6(out, m["duration"])
            elif tool == "jmeter":
                r = parse_jmeter(out, m["duration"])
            else:
                r = parse_locust(out, m["duration"])
            tw = target_window(m["started_at"] + m["warmup"], m["finished_at"] - m["tail"])
            row = {
                "tool": tool, "users": n, "qps": round(r["qps"], 1), "tps": round(r["tps"], 1),
                "http_p95_ms": round(r["http_p95"], 2), "ws_p95_ms": round(r["ws_p95"], 2),
                "fail": r["fail"], "requests": r["requests"],
                "gen_cpu_cores": s.get("cpu_cores", 0), "gen_rss_avg_mb": s.get("rss_mb_avg", 0),
                "gen_rss_max_mb": s.get("rss_mb_max", 0), "gen_pss_avg_mb": s.get("pss_mb_avg", 0),
                "gen_fds_max": s.get("fds_max", 0), "gen_net_rx_mbps": s.get("net_rx_mbps", 0),
                "gen_net_tx_mbps": s.get("net_tx_mbps", 0), "sys_cpu_pct": s.get("sys_cpu_pct", 0),
                "target_cpu_cores": round(tw["cpu_cores"], 2) if tw else None,
                "target_rss_mb": round(tw["rss_mb"], 1) if tw else None,
                "elapsed": m.get("elapsed"), "exit_code": m.get("exit_code"),
            }
            if row["qps"]:
                row["cpu_us_per_req"] = round(row["gen_cpu_cores"] * 1e6 / row["qps"], 1)
                row["rss_kb_per_user"] = round(row["gen_rss_avg_mb"] * 1024 / n, 1)
            rows.append(row)
    fields = list(rows[0].keys()) if rows else []
    out_csv = os.path.join(BASE, "summary.csv")
    with open(out_csv, "w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=fields)
        w.writeheader()
        w.writerows(rows)
    print(open(out_csv).read())


if __name__ == "__main__":
    main()
