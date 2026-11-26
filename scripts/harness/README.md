# Harness checks

统一入口：

~~~powershell
node scripts/harness/check-all.mjs
node scripts/harness/check-all.mjs --only=dependencies,coverage
~~~

规则、例外和覆盖率策略见 docs/enforcement/index.md 与 .harness.json。
脚本只用 Node 内置模块，Windows/Linux/macOS 同一命令。
