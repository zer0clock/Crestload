# 产品常识

## 用户

- 后端/性能工程师：需要快速构造复杂业务流，判断目标容量与瓶颈。
- 开发/测试工程师：需要可重复的压测脚本、CI 可跑的 headless 运行、可分享的报告。
- Agent/AI 工具：需要稳定的 repo 契约与机械检查，能安全地小步改动。

## 核心任务（Jobs）

1. “用图形化构建器或 YAML/Starlark 描述登录 + 事务，跑 N VU，看到 QPS/TPS/延迟/错误。”
2. “把 HTTP、WebSocket、数据库、Kafka 接口串成多个加权事务，混合压测并导出场景。”
3. “区分目标瓶颈与压测机瓶颈，避免错误容量结论。”
4. “从报告复现一次运行，并导出给同事。”
5. “在本地 Web UI 里改脚本、发压、看实时曲线，不用写构建配置。”

## 产品约束

- 单机、单二进制优先；不做分布式（当前版本）。
- 默认只监听 loopback、无鉴权；远程必须显式 --allow-remote。
- 生成端错误不计入目标吞吐；报告必须诚实标注 generator_limited。
- 数据默认保存在 data/，报告含脚本快照；注意 variables 可能含敏感值。
- 中文 UI 与中文 docs；代码标识符、JSON 字段英文。

## 非目标

- 当前版本不做 CSV 参数化、gRPC、鉴权；已排入 M5/M6+/M8 路线
  （见 docs/exec-plans/completed/2026-11-26-professional-capabilities.md）。
- 阈值门禁（M1）与负载模型（M2：stage/开环/退坡）已支持。
- 多协议只支持 HTTP/WebSocket/MySQL/ClickHouse/Kafka；不做 mTLS/Kerberos/自定义 CA。
- 不承诺跨平台 UI 像素级一致；以 Chromium 系为主。
