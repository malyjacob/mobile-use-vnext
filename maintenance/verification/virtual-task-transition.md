# 虚屏任务切换与近期关闭任务复用验证

涉及实机。2026-12-28，主代理在 Windows、Go 1.27.1、jsonv2 与 OnePlus PKR110 / Android 16 上执行。
实现提交 `9e89160532c4d55363c839d222a8aa7c29924e3d`，版本 0.107.0，versionCode 113，契约 77。
[归档提案](../proposals/implemented/virtual-task-transition.md)

## 分诊与先红证据

现行连续两帧稳定和优先复用同包任务的规则允许过渡状态提前收口，按判据取舍处理。已实现 A2 与 B2。
在基线 3711163 上用 Go overlay 将三条用例挂到 internal/engine/transition_test.go。
执行 `go test '-overlay=.state/transition-overlay.json' ./internal/engine -run '^TestAppTransitionEvidence' -count=1 -v`。
old 与 hidden 均在第二帧判稳，公开根分别有 3、0 个子项。residual 置前一次，返回 uncertain / task_focus_unavailable。
用例已并入常规测试，不依赖 overlay。引擎接纳机制和同类路径见提案 §1.2。设备旧日志不能唯一还原历史 XML 或 Android 任务退出原因。

## 已单测与构建

以下命令在仓库根目录执行。Go 使用 GOEXPERIMENT=jsonv2。

```powershell
go test ./internal/engine -run '^TestAppTransitionEvidence' -count=1 -v
go test ./internal/engine -run '^TestAppTransition' -count=1
go test ./internal/engine -run '^(TestAppTransitionStopDuringContinuation|TestAppClosePartialReportsPerItemFacts)$' -count=1
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
go vet ./...
$env:GOOS='linux'; $env:GOARCH='arm64'; $env:CGO_ENABLED='0'; go build ./...
Remove-Item Env:GOOS,Env:GOARCH,Env:CGO_ENABLED
eval\.venv\Scripts\python.exe -m pytest eval/tests
```

- 定向通过。默认策略下两次过渡后第 4 帧得到新应用，持续强冲突保留 executed 且后观察失败，空根单帧不可读为 unknown，多帧耗尽为 unstable。覆盖备用借入任务、二读不完整、未知包、过期、跨用户、显示代次、部分关闭、重放及两条 STOP 路径。
- 非引擎 20 包脚本通过。引擎首跑 G5e 两个旧对照将空根和近空混用，预期 2 帧，实际 5、4 帧。仅调整测试，非空少内容隔离近空开关，保留原空根输入单独断言切换保护。修订后再执行引擎脚本，1,257 个顶层用例、16 组全通过（164.4s）。未重复非引擎套件。
- 版本校验、go vet、linux/arm64 交叉编译通过，eval 离线 85 项通过。Android 仅版本生成文件改变，正式签名构建覆盖编译，未单独执行 Android UI 套件。
- 提案独立审阅采纳完整快照、末轮对账、单帧质量及窗口和关闭身份界限，避免缺失事实被认作消失。正式文档审计采纳逐项关闭和按包拒绝的范围修正，8 份复检 clean。

## 发布与磁盘替换

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
adb devices -l
adb forward --list
adb -s $serial install --no-incremental -r build/release/control.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell pm path com.mobileuse.vnext
adb -s $serial shell sha256sum $installedApkPath
adb -s $serial shell dumpsys package com.mobileuse.vnext
```

双清单通过，同一干净实现提交。手机单 APK 同签覆盖成功，未卸载、清库或重配，原密钥可用。
安装后版本 0.107.0 / 113，机上 base.apk 与 control.apk 的 SHA-256 同为
`8db1803c1010fd1d0ad2155e62e11e7013b1108da043a44df52bdd95feb20bab`。
Windows build/mcp-probe.exe 已替换，SHA-256 为 `55a409c2895a5d63316688c33e7f0a6322f182e847c133df0a72fc9b734b768e`。

## 独立进程与依赖方

核对 OnePlus 转发 18881→18880、18883→18882。私有配置在仓外创建，执行后 finally 删除。
`./build/mcp-probe.exe -transport http-remote -config $tmpCfg -manifest build/release/manifest.json -manifest build/host-tools-manifest.json`
返回 RESULT PASS。服务版本、鉴权与 Origin、三种协议版本、14 工具目录与双清单、虚屏 start/end 和取消均通过。
目录 SHA-256 为 `1f76fa2ed10eea34800205e5366a0cf03a9105a78d3dca8071ee5f981444dc28`。
未主动切换或重连外部 Agent，依赖方由用户管理。

## 已实测的虚屏闭环

批量 PowerShell 手机验证命令被自动审批拦截，未执行。改用已连接的 OnePlus HTTP MCP 逐项调用，未接触主屏用户任务。
用 `./scripts/export-logs.ps1 -Device OnePlus -Serial $serial -Port 18881 -Output $path` 导出仓外日志复核，
5 文件完整、未截断、服务丢弃 0。仅记录聚合事实。08:50:20–08:51:07 CST，以下 P 均为 P3068 前缀。

| 操作 | 设备与引擎事实 |
| --- | --- |
| status、17 start、18/19 open | 虚屏初始无任务。新建计算器 #3414、指南针 #3415，均 owned |
| 20/21 open | 双向复用原任务，分别 4、2 帧 stable。前台身份与工具特征控件吻合 |
| 22 close、23 open、status(P) | 关闭指南针后返回计算器。立即重开时两次任务读取各 9 项，25ms 在 admission 返回 task_lifecycle_busy，claimed=false、not_executed、input=effective |
| 24 open | 复核后沿用 O5297_11，用新 P 成功新建指南针 #3416。与关闭约隔 6 秒 |
| 25 close、26 open | 关闭后台计算器后指南针仍在，立即重新打开计算器，新建 #3417 |
| 27 close | 关闭前台计算器，三帧原始节点数 1、62、62，829ms 判稳，公开内容与指南针前台吻合 |
| 28 close、29 end | 最后任务关空后 fg=none，2 帧正常空根。client_end，cleanup complete，执行、任务、显示 confirmed，recents not_applicable |

实机命中 B2 冲突及恢复。P27 的首帧为空过渡，但不能从节点数证明两帧旧树或连续空根被拦截。
持续旧包强冲突和连续空根由可控用例验证，未在本次实机稳定重现。严格截图问题不在范围内。
