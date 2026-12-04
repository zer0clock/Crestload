# 三工具对比产物（2026-11-30）

本目录是 [对比报告](../../2026-11-30-k6-locust-crestload-benchmark.md) 的原始脚本与数据。

## 文件

| 文件 | 说明 |
|---|---|
| crestload.yaml | 被测场景（v2）；HTTP 与 WS 混合，事务权重 3:1:3:1 |
| k6.js | k6 v2.4.0 实现；因 k6/ws 不能跨迭代复用，按协议拆 4 个 VU 组 |
| locustfile.py | Locust 2.47.0 实现；FastHttpUser + 手写 gevent RFC6455 WS 客户端 |
| run_one.py | 采样整个压测进程树的 CPU/RSS/PSS/网络，输出 meta.json + samples.csv |
| run_shards.py | 500 VU/靶机端口分片；crestload/k6 每片 1 进程，Locust 每 125 user 1 进程 |
| target_monitor.py | 每秒汇总 20 个 loadtarget 靶机进程的 CPU/RSS |
| summary.csv | 18 组主实验的汇总（QPS/TPS/延迟/CPU/内存/目标 CPU） |
| throughput.png | 吞吐、压测机 CPU、内存、CPU/请求四联图 |
| latency.png | HTTP/WS p95 延迟 |

## 环境

- 压测机：i7-12650H，16 线程，31.8 GB，Ubuntu 24.04，governor performance。
- 靶机：压测demo 的 stock loadtarget（Linux/amd64），20 个实例监听 127.0.0.1:18080–18099。
- crestload dev（go1.27.4）；k6 v2.4.0；Locust 2.47.0（Python 3.12.3、gevent 26.9.0）。
- 每档 60 s，预热 10 s，稳态窗口 10–57 s。

## 复现

脚本按服务器路径 /opt/bench 写死；复用前把路径改成自己的目录。

    # 启动靶机（20 个端口）
    for i in $(seq 0 19); do
      nohup ./loadtarget-linux -addr 127.0.0.1:$((18080+i)) >target-$i.log 2>&1 &
    done

    # 单档：N=并发数，TOOL=crestload|k6|locust
    TARGET_IP=127.0.0.1 PORT_BASE=18080 \
    python3 run_one.py --out-dir ./out --duration 60 --warmup 10 --tail 3 --iface lo -- \
      python3 run_shards.py --tool $TOOL --users $N --duration 60 --out-dir ./out

    # 靶机资源（另起一个终端）
    python3 target_monitor.py

## 注意

- 单 loadtarget 监听约 500 VU 后进入超时；500 VU/端口是本次让 10000 并发能够建立连接的前提。
- 回环实验里靶机与压测机共享 16 线程；2000 并发以上整机饱和，绝对 QPS 是整机容量而不是工具单机上限。
- 主实验没有 TLS、HTTP/2、大响应体；远端 WiFi 对照只有 100/500 两档，1000 起链路先崩。
