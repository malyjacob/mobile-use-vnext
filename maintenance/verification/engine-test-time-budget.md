# 引擎测试虚拟时间与 16 组重平衡

仅 Windows 主机测试，不涉及实机。2026-12-30，Windows amd64、Go 1.27.1、PowerShell 7.7.0、GOEXPERIMENT=jsonv2。
基线 `54087ccd6e76c6c37cc5f5835569db0d05b23fd4`，实现 `99fe3ee73d4fbc3f0a305d0ba9a2cac0f09f662c`。[提案归档](../proposals/implemented/engine-test-time-budget.md)

## 执行与证据

主代理使用 go test 构建并运行。两次全量分别在改动前和收敛后执行，各一次。定向正则文件是 63 个改动顶层名称以竖线连接的本地清单，可按实现提交中新增 runWithVirtualTime 调用所在顶层函数还原。

```powershell
pwsh -NoProfile -File scripts/test-engine.ps1 -TimingReportPath .state/engine-1264-baseline.csv
$env:GOEXPERIMENT='jsonv2'
$pattern='^('+(Get-Content .state/engine-selected.txt)+')$'
go test ./internal/engine -count=1 -run $pattern -v -timeout 3m
go test ./internal/engine -list '^Test'
pwsh -NoProfile -File scripts/test-engine.ps1 -TimingReportPath .state/engine-1264-final.csv
```

首次定向测试在 TestProposalTargetChangedNineReasonMatrix/lineage_changed 触发嵌套 t.Run 限制。检查同类后恢复三份文件中七处父级 t.Run，叶子独立创建虚拟时间环境。修正后 63 项通过，顶层累计由基线 372.50 秒降到定向 1.06 秒，全量中为 1.19 秒。对 20 份调用文件在内存还原入口并与基线逐字比较，回调、名称和断言一致。独立只读提案审阅 CLEAN，两条建议均采纳，以避免混淆收敛与重试等待，并约束内层 t 的使用。

在内存执行脚本原分组表与预检段，分别将新表 G1a 改为仅 ActTap、额外包含 ActText，均在启动作业前按预期拒绝。基线 G1b 顶层计时合计 153.01 秒，超出整轮目标。独立枚举和前后 CSV 的 1,264 个名称均唯一且集合相同，逐名状态一致，1,263 PASS，仅 TestInstallPhoneFixture 默认 SKIP。

## 全量结果

两轮均退出 0。整轮墙钟 157.6 → 79.8 秒，缩短 49.4%。顶层报告累计 1,430.95 → 1,060.48 秒。下表按组名比较进程秒数，成员随前缀调整而变化。

| 组 | 前 | 后 | 组 | 前 | 后 |
| --- | ---: | ---: | --- | ---: | ---: |
| G1a | 104.9 | 68.7 | G4a | 85.1 | 75.6 |
| G1b | 154.9 | 69.1 | G4b | 94.2 | 64.2 |
| G1c | 104.8 | 74.5 | G5a | 58.6 | 65.9 |
| G1d | 79.9 | 69.0 | G5b | 97.9 | 68.4 |
| G2a | 63.8 | 72.1 | G5d | 70.6 | 65.3 |
| G2b | 141.1 | 73.4 | G5e | 104.1 | 65.5 |
| G3a | 89.3 | 69.7 | G6a | 94.4 | 67.2 |
| G3b | 71.1 | 73.7 | G6b | 67.0 | 71.6 |

两次 CSV 导出均有 NoTypeInformation 弃用警告，文件均可完整解析。计时限于本机本次运行，不保证冷编译或高负载下相同。变更仅涉及引擎测试与分组，未做非引擎、发布构建、手机安装或实机验证。
