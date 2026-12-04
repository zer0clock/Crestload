#!/usr/bin/env python3
"""Run one tool at N users as ceil(N/500) target-port shards.

One target listener accepts about 500 mixed HTTP+WS VUs on this host, so every
tool gets one port per 500 users.  crestload/k6 use one process per port.
Locust is one greenlet runtime per worker; it needs roughly one Python process
per 125 users to use more than one CPU core, so each port gets ceil(500/125)
independent Locust processes.  The caller wraps this script in run_one.py so
the whole process tree is measured together.
"""
import argparse
import json
import math
import os
import subprocess
import sys
import time

CRESTLOAD = "/opt/bench/tools/crestload-linux-amd64-new"
K6 = "/opt/bench/tools/k6"
LOCUST = "/opt/bench/venv/bin/locust"
JMETER = "/opt/bench/tools/apache-jmeter-5.6.3/bin/jmeter"
SCEN_JMETER = "/opt/bench/scenarios/loadtest.jmx"
SCEN_CRESTLOAD = "/opt/bench/scenarios/crestload.yaml"
SCEN_K6 = "/opt/bench/scenarios/k6.js"
SCEN_LOCUST = "/opt/bench/scenarios/locustfile.py"
TARGET_IP = os.environ.get("TARGET_IP", "192.0.2.107")
PORT_BASE = int(os.environ.get("PORT_BASE", "8080"))
LOCUST_USERS_PER_PROC = int(os.environ.get("LOCUST_USERS_PER_PROC", "125"))


def crestload_cmd(users, port, duration, out_dir, idx):
    base = "http://%s:%d" % (TARGET_IP, port)
    return [
        CRESTLOAD, "run", "-f", SCEN_CRESTLOAD,
        "--users", str(users), "--spawn-rate", str(max(1, users // 5)),
        "--duration", "%ds" % duration, "--quiet", "--log-level", "error",
        "--report", os.path.join(out_dir, "crestload-%d.json" % idx),
        "--env", "BASE_URL=" + base,
        "--env", "WS_URL=ws://%s:%d/ws" % (TARGET_IP, port),
        "--env", "WS_FIXED_URL=ws://%s:%d/ws?mode=fixed" % (TARGET_IP, port),
    ]


def k6_cmd(users, port, duration, out_dir, idx):
    base = "http://%s:%d" % (TARGET_IP, port)
    return [
        K6, "run", "--quiet",
        "-e", "USERS=%d" % users,
        "-e", "RUN_SECONDS=%d" % duration,
        "-e", "BASE_URL=" + base,
        "-e", "WS_URL=ws://%s:%d/ws" % (TARGET_IP, port),
        "-e", "WS_FIXED_URL=ws://%s:%d/ws?mode=fixed" % (TARGET_IP, port),
        "-e", "SUMMARY_PATH=" + os.path.join(out_dir, "k6-%d.json" % idx),
        SCEN_K6,
    ]


def locust_cmd(users, port, duration, out_dir, idx, wid):
    prefix = os.path.join(out_dir, "locust-%d-%d" % (idx, wid))
    return [
        LOCUST, "-f", SCEN_LOCUST, "--headless",
        "--users", str(users), "--spawn-rate", str(max(1, users // 5)),
        "--run-time", "%ds" % duration,
        "--host", "http://%s:%d" % (TARGET_IP, port),
        "--csv", prefix,
        "--only-summary", "--loglevel", "WARNING", "--stop-timeout", "10",
    ]


def jmeter_cmd(users, port, duration, out_dir, idx):
    read = int(round(users * 3 / 8.0))
    write = int(round(users * 1 / 8.0))
    wse = int(round(users * 3 / 8.0))
    wsf = max(0, users - read - write - wse)
    return [
        JMETER, "-n",
        "-t", SCEN_JMETER,
        "-Jhost=" + TARGET_IP,
        "-Jport=" + str(port),
        "-Jtg_read=" + str(read),
        "-Jtg_write=" + str(write),
        "-Jtg_wsecho=" + str(wse),
        "-Jtg_wsfixed=" + str(wsf),
        "-Jrampup=5",
        "-Jduration=" + str(duration),
        "-l", os.path.join(out_dir, "jmeter-%d.jtl" % idx),
        "-j", os.path.join(out_dir, "jmeter-%d.log" % idx),
    ]


def launch(cmd, out_dir, name, env):
    log = open(os.path.join(out_dir, name + ".log"), "wb")
    p = subprocess.Popen(cmd, stdout=log, stderr=subprocess.STDOUT, env=env)
    return p, log


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--tool", required=True, choices=["crestload", "k6", "locust", "jmeter"])
    ap.add_argument("--users", type=int, required=True)
    ap.add_argument("--duration", type=int, default=60)
    ap.add_argument("--shard-size", type=int, default=500)
    ap.add_argument("--out-dir", required=True)
    args = ap.parse_args()

    shards = max(1, math.ceil(args.users / args.shard_size))
    os.makedirs(args.out_dir, exist_ok=True)
    procs, per_shard = [], []
    remaining = args.users
    for i in range(shards):
        n = min(args.shard_size, remaining)
        remaining -= n
        port = PORT_BASE + i
        env = dict(os.environ)
        env["WS_URL"] = "ws://%s:%d/ws" % (TARGET_IP, port)
        env["WS_FIXED_URL"] = "ws://%s:%d/ws?mode=fixed" % (TARGET_IP, port)
        env["LOCUST_TARGET"] = "http://%s:%d" % (TARGET_IP, port)
        env["K6_NO_USAGE_REPORT"] = "true"
        if args.tool == "crestload":
            cmd = crestload_cmd(n, port, args.duration, args.out_dir, i)
            p, log = launch(cmd, args.out_dir, "crestload-%d" % i, env)
            procs.append((p, log))
            per_shard.append({"index": i, "users": n, "port": port, "pid": p.pid})
        elif args.tool == "jmeter":
            cmd = jmeter_cmd(n, port, args.duration, args.out_dir, i)
            env["HEAP"] = "-Xms512m -Xmx1g"
            p, log = launch(cmd, args.out_dir, "jmeter-%d" % i, env)
            procs.append((p, log))
            per_shard.append({"index": i, "users": n, "port": port, "pid": p.pid})
        elif args.tool == "k6":
            cmd = k6_cmd(n, port, args.duration, args.out_dir, i)
            p, log = launch(cmd, args.out_dir, "k6-%d" % i, env)
            procs.append((p, log))
            per_shard.append({"index": i, "users": n, "port": port, "pid": p.pid})
        else:
            workers = max(1, math.ceil(n / LOCUST_USERS_PER_PROC))
            base, extra = divmod(n, workers)
            for w in range(workers):
                u = base + (1 if w < extra else 0)
                cmd = locust_cmd(u, port, args.duration, args.out_dir, i, w)
                p, log = launch(cmd, args.out_dir, "locust-%d-%d" % (i, w), env)
                procs.append((p, log))
                per_shard.append({"index": i, "port": port, "worker": w, "users": u, "pid": p.pid})
        print("shard %d users=%d port=%d started" % (i, n, port), flush=True)

    started = time.time()
    rc = 0
    for p, log in procs:
        code = p.wait()
        log.close()
        if code != 0:
            rc = code
    meta = {
        "tool": args.tool,
        "users": args.users,
        "duration": args.duration,
        "shards": per_shard,
        "started_at": started,
        "elapsed": round(time.time() - started, 3),
        "exit_code": rc,
    }
    with open(os.path.join(args.out_dir, "shards.json"), "w") as f:
        json.dump(meta, f, indent=2)
    return rc


if __name__ == "__main__":
    sys.exit(main())
