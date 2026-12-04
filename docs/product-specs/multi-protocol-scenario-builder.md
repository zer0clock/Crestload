# 多协议场景构建器产品规格

- 状态：shipped（2026-11-26 验收通过）
- 日期：2026-11-26
- 关联计划：[exec plan](../exec-plans/completed/2026-11-26-multi-protocol-scenario-builder.md)

## 用户与场景

- 性能工程师：不想手写 YAML，想在 UI 里把 HTTP、WebSocket、数据库、消息队列接口拼成业务事务，按权重混合压测。
- 测试/开发工程师：需要保存、校验、导出/导入场景，交给同事或 CI 复跑。
- 现有 HTTP 用户：v1 YAML/Starlark 与旧报告继续可用。

## 核心用户故事

1. 新建场景 → 添加 HTTP 接口 → 添加 MySQL 点击查询 → 放到同一事务 → 保存 → 去压测。
2. 定义 browse(3) / checkout(1) 两个事务，压测后看到两个事务各自 TPS。
3. 配置 Kafka produce 与 consume 接口，验证消息链路吞吐。
4. 导出场景 JSON，在另一台 crestload 导入并运行。

## 功能需求

- 接口协议：HTTP、WebSocket、MySQL（query/exec）、ClickHouse（HTTP JSON）、Kafka（produce/consume）。
- 连接：MySQL、ClickHouse、Kafka；密码建议 env 模板，明文警告。
- 事务：权重、思考时间、continue_on_error、按序引用接口；支持 sleep。
- 图形化构建器：事务/接口/连接/场景设置四区；校验、保存、导出、导入、删除、保存并压测。
- 场景文件：v2 JSON（合法 YAML），与 v1 互斥；构建器可导入自身导出的 JSON。
- 指标：协议操作计 QPS；事务整体计 TPS；失败/生成端错误分类沿用现有口径。

## 非功能需求

- 单二进制、零前端构建、无 CDN/外部字体。
- 连接/WS/Kafka consumer 生命周期正确关闭；热路径不新增锁/日志/不必要的 JSON。
- 100% 覆盖率门禁；旧数据/旧客户端兼容。

## 验收

见 exec plan 第 13 节 Definition of Done；以真实命令和覆盖率结果为证据。
