#!/usr/bin/env python3
"""Connection-count control sweep for Locust (mirrors run_connctl.py)."""
import glob
import json
import os
import subprocess
import sys

RUN_ONE = "/opt/bench/harness/run_one.py"
LOCUST = "/opt/bench/venv/bin/locust"
BASE_OUT = os.environ.get("CONN_BASE", "/opt/bench/connctl")
TARGET_IP = os.environ.get("TARGET_IP", "127.0.0.1")
PORT_BASE = int(os.environ.get("PORT_BASE", "18080"))
DURATION = int(os.environ.get("CONN_DURATION", "45"))
USERS_PER_PROC = 125


def main():
    users = int(sys.argv[1])
    conns = [int(x) for x in sys.argv[2].split(",")]
    os.makedirs(BASE_OUT, exist_ok=True)
    shards = max(1, (users + 499) // 500)
    for k in conns:
        out = os.path.join(BASE_OUT, "locust-conn%d-%d" % (k, users))
        if os.path.exists(os.path.join(out, "meta.json")):
            print("skip", out, flush=True)
            continue
        os.makedirs(out, exist_ok=True)
        lines = ["#!/bin/bash", "set -u", "export N_CONNS=%d" % k,
                 "export WS_URL='ws://%s:%d/ws'" % (TARGET_IP, PORT_BASE)]
        idx = 0
        for s in range(shards):
            n_total = min(500, users - s * 500)
            workers = max(1, (n_total + USERS_PER_PROC - 1) // USERS_PER_PROC)
            base, extra = divmod(n_total, workers)
            for w in range(workers):
                n = base + (1 if w < extra else 0)
                prefix = os.path.join(out, "locust-%d-%d" % (s, w))
                cmd = [
                    LOCUST, "-f", "/opt/bench/scenarios/locustfile_conn.py",
                    "--headless", "--users", str(n), "--spawn-rate", str(max(1, n // 5)),
                    "--run-time", "%ds" % DURATION,
                    "--host", "http://%s:%d" % (TARGET_IP, PORT_BASE + s),
                    "--csv", prefix, "--only-summary", "--loglevel", "WARNING",
                    "--stop-timeout", "10",
                ]
                env = "LOCUST_TARGET=http://%s:%d WS_URL=ws://%s:%d/ws" % (
                    TARGET_IP, PORT_BASE + s, TARGET_IP, PORT_BASE + s)
                lines.append(" ".join("'%s'" % x for x in cmd) + " >%s.log 2>&1 &" % prefix)
                lines.append("# " + env)
                idx += 1
        lines.append("wait")
        script = os.path.join(out, "run.sh")
        with open(script, "w") as f:
            f.write("\n".join(lines) + "\n")
        os.chmod(script, 0o755)
        env = dict(os.environ)
        env["N_CONNS"] = str(k)
        env["WS_URL"] = "ws://%s:%d/ws" % (TARGET_IP, PORT_BASE)
        subprocess.call([sys.executable, RUN_ONE, "--out-dir", out,
                         "--duration", str(DURATION), "--warmup", "10", "--tail", "3",
                         "--timeout", str(DURATION + 90), "--iface", "lo", "--", script],
                        stdout=subprocess.DEVNULL, env=env)
        http = ws = tx = fail = 0
        for p in glob.glob(os.path.join(out, "locust-*_stats.csv")):
            if "history" in p:
                continue
            import csv
            for row in csv.DictReader(open(p)):
                if not row.get("Type") or row.get("Name") == "Aggregated":
                    continue
                c = int(float(row["Request Count"]))
                f = int(float(row["Failure Count"]))
                if row["Type"] == "TX":
                    tx += c
                elif row["Type"] == "WS":
                    ws += c
                    fail += f
                else:
                    http += c
                    fail += f
        meta = json.load(open(os.path.join(out, "meta.json")))
        meta["result"] = {"qps": (http + ws) / DURATION, "tps": (tx + ws) / DURATION,
                          "fail": fail, "conn": k, "users": users, "shards": shards}
        json.dump(meta, open(os.path.join(out, "meta.json"), "w"), indent=2)
        print("locust conn%d users=%d qps=%.0f tps=%.0f fail=%d cpu=%.2f rss=%.0f fds=%d sys=%.1f" % (
            k, users, meta["result"]["qps"], meta["result"]["tps"], fail,
            meta["summary"].get("cpu_cores", 0), meta["summary"].get("rss_mb_avg", 0),
            meta["summary"].get("fds_max", 0), meta["summary"].get("sys_cpu_pct", 0)), flush=True)


if __name__ == "__main__":
    main()
