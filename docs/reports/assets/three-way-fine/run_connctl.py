#!/usr/bin/env python3
"""Connection-count control sweep for crestload.

Each connN.yaml gives every VU (N-1) WebSocket connections plus a shared HTTP
keep-alive pool; N=1 is HTTP-only, N=2..5 carry identical work (same weights,
same message volume) and differ only in WS connection count.
"""
import glob
import json
import os
import subprocess
import sys

RUN_ONE = "/opt/bench/harness/run_one.py"
CRESTLOAD = "/opt/bench/tools/crestload-linux-amd64-new"
BASE_OUT = os.environ.get("CONN_BASE", "/opt/bench/connctl")
TARGET_IP = os.environ.get("TARGET_IP", "127.0.0.1")
PORT_BASE = int(os.environ.get("PORT_BASE", "18080"))
DURATION = int(os.environ.get("CONN_DURATION", "45"))


def shard_cmd(n_conn, users, port, out_dir, idx):
    return [
        CRESTLOAD, "run", "-f", "/opt/bench/scenarios/conn%d.yaml" % n_conn,
        "--users", str(users), "--spawn-rate", str(max(1, users // 5)),
        "--duration", "%ds" % DURATION, "--quiet", "--log-level", "error",
        "--report", os.path.join(out_dir, "report-%d.json" % idx),
        "--env", "BASE_URL=http://%s:%d" % (TARGET_IP, port),
        "--env", "WS_URL=ws://%s:%d/ws" % (TARGET_IP, port),
    ]


def main():
    users = int(sys.argv[1])
    conns = [int(x) for x in sys.argv[2].split(",")]
    os.makedirs(BASE_OUT, exist_ok=True)
    shards = max(1, (users + 499) // 500)
    for k in conns:
        out = os.path.join(BASE_OUT, "conn%d-%d" % (k, users))
        if os.path.exists(os.path.join(out, "meta.json")):
            print("skip", out, flush=True)
            continue
        os.makedirs(out, exist_ok=True)
        lines = ["#!/bin/bash", "set -u"]
        for i in range(shards):
            n = min(500, users - i * 500)
            cmd = shard_cmd(k, n, PORT_BASE + i, out, i)
            lines.append(" ".join("'%s'" % x for x in cmd) + " &")
        lines.append("wait")
        script = os.path.join(out, "run.sh")
        with open(script, "w") as f:
            f.write("\n".join(lines) + "\n")
        os.chmod(script, 0o755)
        subprocess.call([sys.executable, RUN_ONE, "--out-dir", out,
                         "--duration", str(DURATION), "--warmup", "8", "--tail", "3",
                         "--timeout", str(DURATION + 60), "--iface", "lo", "--", script],
                        stdout=subprocess.DEVNULL)
        qps = tps = err = 0.0
        for p in glob.glob(os.path.join(out, "report-*.json")):
            d = json.load(open(p))
            qps += d["qps"]["avg"]
            tps += d["tps"]["avg"]
            err += d["qps"].get("target_errors", 0) + d["qps"].get("generator_errors", 0)
        meta = json.load(open(os.path.join(out, "meta.json")))
        meta["result"] = {"qps": qps, "tps": tps, "fail": err, "conn": k, "users": users,
                          "shards": shards}
        json.dump(meta, open(os.path.join(out, "meta.json"), "w"), indent=2)
        print("conn%d users=%d qps=%.0f tps=%.0f fail=%d cpu=%.2f rss=%.0f fds=%d sys=%.1f" % (
            k, users, qps, tps, err, meta["summary"].get("cpu_cores", 0),
            meta["summary"].get("rss_mb_avg", 0), meta["summary"].get("fds_max", 0),
            meta["summary"].get("sys_cpu_pct", 0)), flush=True)


if __name__ == "__main__":
    main()
