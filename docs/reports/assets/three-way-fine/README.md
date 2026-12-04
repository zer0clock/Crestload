# 四工具对比产物（2026-11-30）

本目录是 [四工具压测机瓶颈拐点分析](../../2026-11-30-bottleneck-knee-analysis.md) 的原始脚本与数据。
工具：crestload / k6 / Locust / JMeter，同一份 HTTP+WebSocket 场景，13 个并发档位。

## 文件

| 文件 | 说明 |
|---|---|
| summary.csv | 52 组（4 工具 × 13 档）汇总：QPS/TPS/延迟/CPU/内存/靶机 CPU |
| fine-overview.png | 吞吐、生成端 CPU、整机 CPU、单位请求 CPU 四联图 |
| fine-knee.png | 相对峰值吞吐与整机饱和度（拐点图） |
| fine-memory.png | 压测机内存（RSS）随并发变化 |
| loadtest.jmx | JMeter 测试计划（4 个 Thread Group，权重 3:1:3:1，WebSocket 插件） |
| gen_jmx.py | JMeter 测试计划生成器 |
| run_shards.py | 分片运行器（crestload / k6 / locust / jmeter 四种工具） |
| analyze.py | 汇总解析（含 JMeter JTL 解析） |
| knee.py | 边际吞吐与拐点判定 |
| charts_fine.py | 四工具图表生成 |
| conn1.yaml … conn5.yaml | 连接数对照场景：每 VU 1–5 条连接（1 HTTP 池 + N-1 条 WS） |
| gen_conn_scenarios.py | 连接数场景生成器 |
| run_connctl.py / run_connctl_locust.py | 连接数对照实验的 crestload / Locust 运行器 |
| conn_charts.py | 连接数对照图表 |
| connctl.csv / connctl.json | 连接数对照数据（crestload 500/1000 VU、Locust 500 VU） |
| connctl.png | 连接数对 CPU / 内存 / 吞吐的影响 |

## 环境

- 压测机：i7-12650H，16 线程，31.8 GB，Ubuntu 24.04，governor performance，PL1=45W。
- 靶机：压测demo 的 stock loadtarget（Linux/amd64），20 个实例监听 127.0.0.1:18080–18099。
- crestload dev（go1.27.4）；k6 v2.4.0；Locust 2.47.0（Python 3.12.3）；JMeter 5.6.3（OpenJDK 17）
  + WebSocket Samplers 1.2.10。
- 每档 45 s，预热 8–12 s，尾部 3 s 不计入。

## 连接数对照实验

为了验证“k6/JMeter 每 VU 只有 1 条连接所以更省 CPU”的假设，用 crestload 与 Locust 各跑了一组
只改变每 VU 连接数的实验：

- conn1：HTTP-only（1 条连接基线）；
- conn2–conn5：HTTP 部分不变，WebSocket 连接 1–4 条；所有档位的 WS 权重和都是 4，
  **工作量完全相同，只有连接数不同**；
- 结果：CPU 与吞吐在 2–5 条连接之间基本不变（±4%，噪声内）；内存每条连接约 +25 KB（crestload），
  Locust 的 RSS 不随连接数变化。

## JMeter 特殊说明

- 官方 JMeter 不含 WebSocket 采样器，使用第三方插件 net.luminis.jmeter:jmeter-websocket-samplers。
- 插件每个线程只缓存 1 条 WebSocket 连接，因此每个 JMeter VU 只持有 1 条连接
  （crestload/Locust 为 3 条），横向对比 CPU 时需注意这一点。
- 每 500 VU 一个 JVM；JVM 基线约 500–570 MB。

## 复现

脚本按服务器路径 /opt/bench 写死；复用前把路径改成自己的目录。

    # JMeter 安装
    curl -O https://mirrors.tuna.tsinghua.edu.cn/apache/jmeter/binaries/apache-jmeter-5.6.3.tgz
    tar xzf apache-jmeter-5.6.3.tgz -C /opt/bench/tools
    curl -O https://repo1.maven.org/maven2/net/luminis/jmeter/jmeter-websocket-samplers/1.2.10/jmeter-websocket-samplers-1.2.10.jar
    cp jmeter-websocket-samplers-1.2.10.jar /opt/bench/tools/apache-jmeter-5.6.3/lib/ext/

    # 启动 20 个回环靶机
    for i in $(seq 0 19); do
      nohup ./loadtarget-linux -addr 127.0.0.1:$((18080+i)) >target-$i.log 2>&1 &
    done

    # 四工具矩阵
    MATRIX_BASE=/opt/bench/fine python3 run_matrix.py \
      --levels 100,500,1000,1200,1400,1600,1800,2000,2200,2500,3000,4000,5000 \
      --tools crestload,k6,locust,jmeter --duration 45 --warmup 8 --tail 3

    # 汇总 + 拐点 + 图表
    MATRIX_BASE=/opt/bench/fine python3 analyze.py
    MATRIX_BASE=/opt/bench/fine python3 knee.py
    MATRIX_BASE=/opt/bench/fine CHART_DIR=/opt/bench/fine-charts python3 charts_fine.py

## 注意

- 单 loadtarget 监听约 500 VU 后进入超时；500 VU/端口是 10000 并发能建立连接的前提。
- 回环实验里靶机与压测机共享 16 线程；2000 并发以上整机饱和。
- JMeter 10000 并发（20 JVM / 10000 平台线程）在 16 线程单机上不可用：45 s 计划实际跑 105.7 s。
- 笔记本 PL1=45W 导致持续负载下降频，绝对 QPS 有 ±20% 漂移。