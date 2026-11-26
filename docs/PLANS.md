# 如何写执行计划

1. 在 docs/exec-plans/active/ 新建 YYYY-MM-DD-<short-name>.md。
2. 必填：状态、Owner、目标、非目标、切片、验收、风险、文档影响。
3. 每个切片可独立验证；先写测试/检查，再改实现。
4. 完成时：go test/race、harness:check、相关 E2E 通过；更新受影响的 docs/ARCHITECTURE/
   QUALITY_SCORE；把文件移到 completed/。
5. 中途发现的债务立即写入 tech-debt-tracker.md。
6. 计划是活文档；范围变化要更新计划，不要藏在聊天里。
