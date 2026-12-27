# 0.104.0 诊断历史分组与合并发布

涉及实机。2026-12-28，OnePlus PKR110，Windows amd64，PowerShell，Go 1.27.1，GOEXPERIMENT=jsonv2。实现提交 `b95856a183fa771f02295194a1565d8497786c98`，契约 76，versionCode 110。[提案归档](../proposals/implemented/diagnose-session-history.md)。

## 1. 范围与审阅

按确认的 R3 调整无参诊断。采纳提案审阅的主机构建脚本修正和无参探针对照，原入口构建测试 APK，原探针只查指定 P。正式文档审计指出计时、时间线与计数为空时可省略，按编码器修正，11 份文档复检 clean。

用户要求合并此前工作。[ref 提示](assume-action-hint.md)、[compact 折叠](compact-context-folding.md)、[显式 end](mcp-end-cleanup.md) 和[文本历史回归](text-terminal-history.md)的原记录描述各自开发阶段，发布结果以本记录为准。文本历史未改生产逻辑。

## 2. 主机验证

修改前在旧实现上运行更新后的 TestDiagnoseScheduleLimit、TestDiagnoseOwnDeduplicatesRepeatedIssues、TestDiagnoseOwnCleanState，三项按旧截断及摘要行为失败。定向测试发现通用响应解码容忍多余成员，历史项改为独立严格解码。探针模拟服务补齐无参和指定 P 分支。

```powershell
$env:GOEXPERIMENT='jsonv2'
go test ./internal/engine -run '^TestDiagnose(ScheduleLimit|OwnDeduplicatesRepeatedIssues|OwnCleanState)$' -count=1
pwsh -NoProfile -File scripts/generate-version.ps1
pwsh -NoProfile -File scripts/generate-version.ps1 -Check
go run ./scripts/toolcatalog
go test ./internal/protocol ./internal/client ./scripts/mcp-probe -run 'Test(DiagnosisHistoricalIssues|ClientDiagnosisHistory|DecodeResultTextDiagnosisHistory)$' -count=1
go test ./internal/httpapi ./internal/mcp -run '^Test(DiagnoseContract|ToolDescriptionsAreCallerOriented|DiscoveryFootprint|AllToolResultFixturesParity)$' -count=1
pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
go test ./internal/mcp -count=1
git diff --cached --check
```

生成与定向验证通过。引擎 1237 个顶层用例、16 组全部通过，170.9 秒。非引擎脚本唯一失败 TestDiscoveryContent，工具说明已更新而独立摘要仍是旧值。核对目录差异后仅更新测试基准，MCP 全包复测通过（1.612 秒），未重跑全量。差异检查通过。

## 3. 产物与安装

以下命令中的设备号、临时文件路径省略。按设备厂商和 adb forward 归属读取 OnePlus 用户级密钥，未输出凭据。

```powershell
adb devices -l
adb forward --list
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
adb -s $serial install --no-incremental -r build/release/control.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell dumpsys package com.mobileuse.vnext
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
adb -s $serial shell pm path com.mobileuse.vnext
adb -s $serial shell sha256sum $apk
Get-FileHash build/release/control.apk -Algorithm SHA256
```

手机与主机清单均通过，干净源码提交相同，14 工具指纹 `c188d9ab79cf7c2a58006f2f7402e109ae7dc103bbf72b943767dc325e886ce4`。从 0.103.0/109 同签名覆盖至 0.104.0/110，保留私有数据，原接入密钥有效。/health 返回 0.104.0/76。已装 base.apk 与正式 APK 的 SHA-256 均为 `29bb1c239acfe3ea6882caba3784e5d76013797696577a5b735e9f58359db703`。

## 4. OnePlus 最小闭环

自动审批拒绝自定义合并脚本，仅给出策略阻止，未执行脚本中的设备动作。改用已连接的 OnePlus MCP 逐步调用。未收录原始设备内容。

1. HTTP 和 MCP 无参诊断都有真实历史提示。确认 can_start 后启动虚拟会话，连续 9 次 app.list 均成功。无参诊断只列第 9 至第 2 次，truncated=false、issues 为空，摘要“当前会话未记录到问题”，historical_issues 单列 retired_cleanup_dropped。指定 start P 为 original_record、executed，无历史组。
2. 打开已安装的受控测试页，确认 owned。无能力目标被静态拒绝后，主组出现 admission/unsupported_node_action，历史组仍独立。点击能力页 TouchOnly 的普通 ref 点击返回 no_interactive_ancestor、target_center 和受限提示。根据测试页触摸处理器证据，以同一 O 和 ref、新 P 传 assume_action=true，返回 action_assumed，delta 显示命中一次。
3. 读取同一观察的详细树。该页没有匹配的纯 context 链，实际折叠与双向 delta 由合成测试覆盖，未量化真实页面节省。显式 MCP end 首次工具返回 cleanup=complete，无需再查 P。未测内部轮询次数，5 秒边界由模拟时钟证明。结束后摘要切换到无活动会话的近期窗口。

## 5. Windows 独立进程与依赖方

磁盘已替换 `build/mcp-probe.exe`，SHA-256 为 `8ba6767bc0eb2d009ae7a14d0f8c99eb7ffe9f1813a4c2879bd9be1fb7ac9baa`。沿用 OnePlus 既有 18881→18880、18883→18882 双转发。首次综合命令被自动审批拒绝，核对归属后以独立探针执行，系统临时文件在仓库外创建，finally 删除。

```powershell
./build/mcp-probe.exe -transport http-remote -config $file -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

独立进程退出 0，RESULT PASS。三版本发现、两个旧版本会话、14 工具、diagnosis_own、timeline_projection 与 end 均通过。最终 status 显示 can_start=true，session ended，cleanup complete。未修改依赖 Agent 配置或代做重连，未推送或创建公开 GitHub Release。
