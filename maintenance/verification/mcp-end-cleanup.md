# MCP 显式 end 收尾等待

## 1. 现象与分诊

取舍类变更。显式 end 经常在物理收尾仍为 pending 时返回，Agent 需要再调用 status。用户确认仅由 MCP 显式入口等待，跳过提案直接实施。引擎或 HTTP 层等待会同时改变其他调用方的时延，因此保留这两层的立即返回行为。

## 2. 复现与验证

Windows amd64，Go 1.27.1，PowerShell。internal/mcp/end_cleanup_test.go 的 TestExplicitEndRefreshesCleanup 使用本地模拟设备服务，首次 end 返回 pending，status 可返回 complete。修改前测试失败，status 请求数为 0。修改后只发送一次 end，查询本次操作编号并返回 complete，清除原恢复建议，保留目标引用与执行事实。

```powershell
$env:GOEXPERIMENT='jsonv2'; go test ./internal/mcp -count=1 -run '^TestExplicitEnd'
$env:GOEXPERIMENT='jsonv2'; go test ./internal/mcp -count=1
git diff --check -- internal/mcp docs/mcp.md
gofmt -l internal/mcp/end_cleanup.go internal/mcp/end_cleanup_test.go
```

定向测试通过，完整 MCP 包通过（2.754s）。差异检查仅提示工作区换行转换，新增 Go 文件格式检查无输出。

## 3. 原因

基线 d33b20b 的 internal/mcp/server.go:848 直接调用 EndWithOptions，:285 收到首次结果后直接投影。引擎独立启动物理收尾，首次回执不保证终态。internal/engine/status.go:94 的操作查询可以按该 P 读取更新的收尾和恢复建议。

## 4. 实现范围

修复提交为本记录所在提交。internal/mcp/server.go:287 仅对显式 end 调用 waitEndCleanup。首次成功执行且 pending 时启用 5 秒总预算，等待从 100 毫秒起倍增，封顶 1 秒，查询也使用同一截止时间。只采用同一 P 已结束且执行结果一致的有效收尾状态和 recovery。查询失败、结果不匹配或超时均保留最后可信回执。独立只读文档审计对 docs/mcp.md:36 给出 clean，核对触发条件、预算和取消路径后采纳。

## 5. 同类核查

TestExplicitEndBudget 使用模拟时钟验证无额外开销时查询发生在 100、300、700、1500、2500、3500、4500 毫秒，第七次查询阻塞到 5 秒，迟到结果不覆盖第六次进度。TestExplicitEndStopConditions 覆盖终态、错误、错误编号、取消和 unconfirmed。TestCancellationWorkToolDirect 验证取消自动补发 end 收到 pending 也不查询。未改 STOP、HTTP、Go 客户端、引擎或工具参数。

## 6. 未覆盖项

本次仅变更 MCP，未跑仓库全量。按用户要求不实机测试、部署或发版。模拟时钟验证的是轮询预算，未测设备收尾时延和实际减少的 Agent 调用次数。
