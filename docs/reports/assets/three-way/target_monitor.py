#!/usr/bin/env python3
import csv, os, time

PIDS = [int(x) for x in open("/opt/bench/local-target/pids").read().split()]
OUT = "/opt/bench/local-target/monitor.csv"
CLK = os.sysconf(os.sysconf_names["SC_CLK_TCK"])


def cpu(pid):
    try:
        with open("/proc/%d/stat" % pid, "rb") as f:
            d = f.read()
        r = d[d.rfind(b")") + 2:].split()
        return (int(r[11]) + int(r[12])) / CLK
    except Exception:
        return 0.0


def mem(pid):
    rss = th = 0
    try:
        with open("/proc/%d/status" % pid) as f:
            for line in f:
                if line.startswith("VmRSS:"):
                    rss = int(line.split()[1])
                elif line.startswith("Threads:"):
                    th = int(line.split()[1])
    except Exception:
        pass
    return rss, th


with open(OUT, "w", newline="") as f:
    w = csv.writer(f)
    w.writerow(["epoch", "cpu_s", "rss_mb", "threads", "procs"])
    while True:
        c = sum(cpu(p) for p in PIDS)
        rss = th = n = 0
        for p in PIDS:
            r, t = mem(p)
            if r:
                n += 1
            rss += r
            th += t
        w.writerow([round(time.time(), 3), round(c, 3), round(rss / 1024.0, 2), th, n])
        f.flush()
        time.sleep(1)
