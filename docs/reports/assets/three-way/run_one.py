#!/usr/bin/env python3
"""Run one load generator and sample its process tree.

Usage:
  run_one.py --out-dir DIR --duration 60 --warmup 10 -- cmd...
Writes samples.csv and meta.json.  CPU is summed over the whole process tree
using /proc/<pid>/stat utime+stime, so forked locust workers are included.
"""
import argparse, csv, json, os, resource, signal, subprocess, sys, time

CLK_TCK = os.sysconf(os.sysconf_names["SC_CLK_TCK"])


def read_children(pid):
    try:
        with open(f"/proc/{pid}/task/{pid}/children") as f:
            return [int(x) for x in f.read().split()]
    except (FileNotFoundError, ProcessLookupError, PermissionError):
        return []


def proc_tree(roots):
    seen, stack = set(), [int(r) for r in roots]
    while stack:
        p = stack.pop()
        if p in seen:
            continue
        seen.add(p)
        stack.extend(read_children(p))
    return sorted(seen)


def read_cpu(pid):
    try:
        with open(f"/proc/{pid}/stat", "rb") as f:
            data = f.read()
        rest = data[data.rfind(b")") + 2:].split()
        return (int(rest[11]) + int(rest[12])) / CLK_TCK
    except (FileNotFoundError, ProcessLookupError, PermissionError, IndexError):
        return 0.0


def read_status(pid):
    rss = threads = 0
    try:
        with open(f"/proc/{pid}/status") as f:
            for line in f:
                if line.startswith("VmRSS:"):
                    rss = int(line.split()[1])
                elif line.startswith("Threads:"):
                    threads = int(line.split()[1])
    except (FileNotFoundError, ProcessLookupError, PermissionError):
        pass
    return rss, threads


def read_pss(pid):
    try:
        with open(f"/proc/{pid}/smaps_rollup") as f:
            for line in f:
                if line.startswith("Pss:"):
                    return int(line.split()[1])
    except (FileNotFoundError, ProcessLookupError, PermissionError):
        pass
    return 0


def read_fds(pid):
    try:
        return len(os.listdir(f"/proc/{pid}/fd"))
    except (FileNotFoundError, ProcessLookupError, PermissionError):
        return 0


def read_net(iface):
    try:
        with open("/proc/net/dev") as f:
            for line in f:
                if ":" not in line:
                    continue
                name, vals = line.split(":", 1)
                if name.strip() != iface:
                    continue
                fields = vals.split()
                return int(fields[0]), int(fields[8])
    except OSError:
        pass
    return 0, 0


def read_syscpu():
    try:
        with open("/proc/stat") as f:
            parts = f.readline().split()[1:]
        vals = [int(x) for x in parts]
        total = sum(vals)
        idle = vals[3] + (vals[4] if len(vals) > 4 else 0)
        return total, idle
    except OSError:
        return 0, 0


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--out-dir", required=True)
    ap.add_argument("--duration", type=float, default=60.0)
    ap.add_argument("--warmup", type=float, default=10.0)
    ap.add_argument("--tail", type=float, default=3.0)
    ap.add_argument("--interval", type=float, default=0.5)
    ap.add_argument("--timeout", type=float, default=0.0)
    ap.add_argument("--iface", default="wlp4s0")
    ap.add_argument("cmd", nargs=argparse.REMAINDER)
    args = ap.parse_args()
    cmd = args.cmd
    if cmd and cmd[0] == "--":
        cmd = cmd[1:]
    if not cmd:
        ap.error("no command")

    os.makedirs(args.out_dir, exist_ok=True)
    log_path = os.path.join(args.out_dir, "stdout.log")
    timeout = args.timeout or (args.duration + 120.0)
    before = resource.getrusage(resource.RUSAGE_CHILDREN)

    env = dict(os.environ)
    t0 = time.time()
    with open(log_path, "wb") as log:
        proc = subprocess.Popen(cmd, stdout=log, stderr=subprocess.STDOUT,
                                start_new_session=True, env=env)
        samples = []
        killed = False
        while True:
            now = time.time()
            if now - t0 > timeout:
                killed = True
                try:
                    os.killpg(proc.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
                break
            pids = proc_tree([proc.pid])
            cpu = sum(read_cpu(p) for p in pids)
            rss = 0
            pss = 0
            threads = 0
            fds = 0
            for p in pids:
                r, th = read_status(p)
                rss += r
                threads += th
                pss += read_pss(p)
                fds += read_fds(p)
            rx, tx = read_net(args.iface)
            st, si = read_syscpu()
            samples.append({
                "t": round(now - t0, 3), "procs": len(pids),
                "cpu_s": round(cpu, 4),
                "rss_mb": round(rss / 1024.0, 2),
                "pss_mb": round(pss / 1024.0, 2),
                "threads": threads, "fds": fds,
                "net_rx": rx, "net_tx": tx,
                "sys_total": st, "sys_idle": si,
            })
            if proc.poll() is not None:
                break
            time.sleep(args.interval)
        try:
            rc = proc.wait(timeout=30)
        except subprocess.TimeoutExpired:
            try:
                os.killpg(proc.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            rc = proc.wait()
    after = resource.getrusage(resource.RUSAGE_CHILDREN)
    finished = time.time()

    # final sample
    with open(os.path.join(args.out_dir, "samples.csv"), "w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=list(samples[0].keys()) if samples else ["t"])
        w.writeheader()
        w.writerows(samples)

    def window(a, b):
        return [s for s in samples if a <= s["t"] <= b]

    win = window(args.warmup, max(args.warmup, args.duration - args.tail))
    if len(win) >= 2:
        fs, ls = win[0], win[-1]
        dt = max(ls["t"] - fs["t"], 1e-9)
        cpu_cores = (ls["cpu_s"] - fs["cpu_s"]) / dt
        rx_mbps = (ls["net_rx"] - fs["net_rx"]) * 8 / dt / 1e6
        tx_mbps = (ls["net_tx"] - fs["net_tx"]) * 8 / dt / 1e6
        sys_busy = 0.0
        if ls["sys_total"] > fs["sys_total"]:
            sys_busy = 1.0 - (ls["sys_idle"] - fs["sys_idle"]) / (ls["sys_total"] - fs["sys_total"])
        summary = {
            "window": [fs["t"], ls["t"]],
            "cpu_cores": round(cpu_cores, 4),
            "rss_mb_avg": round(sum(s["rss_mb"] for s in win) / len(win), 2),
            "rss_mb_max": round(max(s["rss_mb"] for s in win), 2),
            "pss_mb_avg": round(sum(s["pss_mb"] for s in win) / len(win), 2),
            "pss_mb_max": round(max(s["pss_mb"] for s in win), 2),
            "threads_max": max(s["threads"] for s in win),
            "procs_max": max(s["procs"] for s in win),
            "fds_max": max(s["fds"] for s in win),
            "net_rx_mbps": round(rx_mbps, 3),
            "net_tx_mbps": round(tx_mbps, 3),
            "sys_cpu_pct": round(sys_busy * 100, 2),
        }
    else:
        summary = {}

    meta = {
        "cmd": cmd,
        "started_at": t0,
        "finished_at": finished,
        "elapsed": round(finished - t0, 3),
        "exit_code": rc,
        "killed": killed,
        "duration": args.duration,
        "warmup": args.warmup,
        "tail": args.tail,
        "usage_children": {
            "user_s": round(after.ru_utime - before.ru_utime, 3),
            "sys_s": round(after.ru_stime - before.ru_stime, 3),
            "maxrss_mb": round(after.ru_maxrss / 1024.0, 2),
        },
        "summary": summary,
    }
    with open(os.path.join(args.out_dir, "meta.json"), "w") as f:
        json.dump(meta, f, indent=2)
    print(json.dumps(meta, indent=2))


if __name__ == "__main__":
    main()
