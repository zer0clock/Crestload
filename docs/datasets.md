# 数据参数化（datasets）

没有数据参数化，压测会反复使用同一个账号/SKU/ID，测到的是“最热缓存路径”而不是真实容量。
crestload 用场景顶层 `datasets` 声明 CSV 数据，并在每个 VU 迭代开始时取一行注入模板。

实现：`internal/dataset`（加载/游标/模式）、`internal/scenario`（声明与校验）、
`internal/runtime`（运行前加载）、`internal/engine`（每迭代注入变量）。

## 声明

```yaml
version: 2
datasets:
  - name: users
    file: data/users.csv          # 相对进程工作目录（不得绝对路径/不得 .. 越界）
    mode: per-vu                  # shared | per-vu | unique | random
    cycle: loop                   # loop | once | fail（unique 忽略 cycle）
  - name: orders
    file: data/orders.csv
    mode: unique
endpoints:
  - name: login
    protocol: http
    http:
      method: POST
      path: /login
      body: '{"user":"{{data.users.username}}","pass":"{{data.users.password}}"}'
```

约束：

| 项 | 限制 |
|---|---|
| 数据文件 | CSV，首行必须是表头；≤64MiB |
| 行数 | ≤1,000,000 |
| 列数 | ≤64；列名 `[A-Za-z_][A-Za-z0-9_-]*`，同文件内唯一 |
| 单元格 | ≤8192 字节 |
| 数据集数量 | ≤20 |
| 路径 | 必须相对；禁止绝对路径、盘符、`..` 越界（防任意文件读取） |

模板访问：`{{data.<数据集名>.<列名>}}`，未取到行时按普通未定义变量报场景错误。

## 模式与游标

| mode | 语义 |
|---|---|
| `shared` | 全局一个游标，所有 VU 依次取行（默认） |
| `per-vu` | 每个 VU 独立游标，互不影响 |
| `unique` | 全局游标且每行只发一次；耗尽后每次迭代报错（配合 `fail` 语义） |
| `random` | 每次迭代随机取一行 |

| cycle | 到达末尾时 |
|---|---|
| `loop`（默认） | 回到第一行 |
| `once` | 保持最后一行 |
| `fail` | 报 `dataset exhausted` 错误（错误表 class=`dataset`，不中断压测） |

取值时机：每个 VU 迭代开始时对**每个**数据集取一行，写入本 VU 变量
`data.<name>.<column>`，随后整个迭代（所有请求/事务）复用同一行。因此同一事务内的
登录、下单使用同一用户，符合真实会话语义。

## 与脚本/报告的关系

- 数据集文件不随报告保存（运行前加载）；报告脚本快照里保留声明，复现需同时保留 CSV。
- 错误表可见 `dataset` class（例如 unique 模式耗尽、文件被删除后不会发生——数据在运行
  开始前一次性加载）。
- 变量注入发生在模板渲染之前，YAML v1/v2 的 path/body/headers/args 都可用；Starlark
  暂不支持 datasets（用 `ctx.set` 自行准备数据）。

## 示例

仓库暂无内置 CSV 示例；最小验证：

```powershell
mkdir data
@"
username,password
u1,p1
u2,p2
"@ | Set-Content data/users.csv
crestload validate -f scenario.yaml
crestload run -f scenario.yaml --base-url http://127.0.0.1:8080 --users 4 --duration 30s
```
