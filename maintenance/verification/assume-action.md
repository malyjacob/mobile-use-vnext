# ref 点击和长按的单次动作假定

涉及实机。2026-12-28，契约取舍，按[确认提案](../proposals/implemented/assume-action.md)实施。实现提交 `caf3a5de8a4437782539c8fbc5ab1b8f9e5c193e`。主代理执行测试、构建、部署和实测，未保存节点树、响应正文、截图或密钥。

## 1. 已实现

仅 tap / long_press 的 ref 接受 assume_action。目标实际缺能力时走直接规划，保留各层错误及警告。按派发事实附 action_assumed。提案只读审阅的探针适配、提示顺位两项均采纳，理由见 §11.2。独立只读正式文档审计覆盖 11 份 docs，结论 clean。

## 2. 已单测

Windows amd64，PowerShell 7，Go 1.27.1，GOEXPERIMENT=jsonv2。以下为主要命令。

```powershell
$env:GOEXPERIMENT='jsonv2'
go test ./internal/engine -run '^TestActAssumeAction$'
go test ./internal/engine ./internal/client ./internal/httpapi ./internal/mcp ./scripts/mcp-probe -run 'AssumeAction|TestActRevalidateCoextensiveRecovery|TestActWarningsRunningQuery|TestActWaitHTTPBeforeClaim|Discovery|MobileUseSkillSync|TestWarnings|Catalog'
go test ./internal/mcp -run 'TestDiscoveryContent|SchemaStructureBaseline|TestWarningsModeParity'
go test ./internal/engine -run '^TestActAssumeActionFreshCapability$'
pwsh -NoProfile -File scripts/generate-version.ps1 -Check
Push-Location eval
.\.venv\Scripts\python.exe -m pytest -q tests/test_discovery_projection.py --tb=short
Pop-Location
pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
go test ./internal/mcp
```

- 基线 3d5e96d 两动作在 DecodeAct 拒绝未声明字段，接入后通过。测试覆盖同 O 新 P、重复 P 单次派发、终态查询、已有能力、显式 bubble、L2 重锚、L3 双警告、硬阻塞、真实子委托和能力变化。新帧夹具初次只改值未声明能力位，修正 HasClickable / HasLongClick 后四种变化均拒绝。警告形状及三种投影、探针提示顺序与错文案拒绝通过。
- MCP 结构、发现内容及 eval 目录摘要按实际新增字段与说明更新。版本源一致，离线发现测试 6 项通过。未跑模型基准。
- 两份全量脚本各执行一次。引擎 16 组互斥覆盖 1,235 顶层用例，全过，159 秒。非引擎 20 包含 2 个无测试包，只有 internal/mcp 失败。描述守卫仍匹配旧 bubble 原句，导致 TestToolDescriptionsAreCallerOriented 和 TestDescriptionCounterexamples 失败。仅更新守卫并增加滥用反例，单独复测整个 internal/mcp 包通过。

## 3. 发布与替换

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
Get-FileHash build/release/control.apk
Get-FileHash build/mcp-probe.exe
```

两份清单通过，均来自上述干净提交，手机 linux/arm64，主机 windows/amd64。0.103.0 / 75 / 109，14 工具目录 SHA-256 为 `2b9e2c551bc8c8e795f9bc778a964fab2d8f11e4e6d2d4a2d3ce5f5da29b9b22`。APK 25,152,904 字节，SHA-256 为 `314f4c7396c725982caaa36bbe2694cd86d80bdbdffbb9c864fe66e9d975c325`。Windows 磁盘探针由 5d84c633… 替换为 `182b52804331b07709c0f1c35758f9da5920eddfabc28dfe12e0d98a19cfb230`，读回一致。

## 4. 已实测

OnePlus PKR110，Android 16。下列 $serial 指核对的设备，$config 为仓外临时配置。两条转发原已存在且归属一致，保留原状。按用户级优先、进程级回退读取对应密钥。

```powershell
adb devices -l
adb forward --list
adb -s $serial shell getprop ro.product.manufacturer
adb -s $serial install -r build/release/control.apk
adb -s $serial shell am start -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell dumpsys package com.mobileuse.vnext
adb -s $serial shell pm path com.mobileuse.vnext
adb -s $serial shell sha256sum $remoteApk
.\build\mcp-probe.exe -transport http-remote -config $config -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

安装前 status 可准入。单 APK 从 0.102.0 / 108 同签覆盖，首次安装时间不变，设备端 APK 哈希一致，原密钥有效。经 18881→18880 检查 health 返回 0.103.0 / 75，status 旧契约 74 返回 409 contract_mismatch，新契约返回 200。独立探针首次配置因临时文件保持打开而不可读，改用仓外临时目录、写完关闭再启动进程，验证 18883→18882 手机 HTTP MCP、三个协议版本、14 工具目录与双清单，RESULT PASS。配置确认删除。

另以 Python urllib 在内存调用转发后的 HTTP MCP，协议 2025-11-25，both 模式。首次进入夹具立即观察未匹配初值，已结束该会话。重新进入后等待 1.2 秒，确认独立计数器为零再发测试动作。

1. tools/list 验证参数布尔类型，start 确认虚拟屏，app.open 打开 com.mobileuse.probe。入口按钮自带 tap，显式开启后 executed，无额外警告。
2. 受控 TouchOnly 无 actions。普通 tap 返回 not_executed / unsupported_node_action，无警告。原 O 新 P 开启假定，executed，文本 warning 和 touch_warning 提示出现，结构化仅 action_assumed，refs 为原目标。status(P) 一致。observe(full=true) 确认 down 与 hit 从 0 增至 1，最后接收者为 TouchOnly。
3. 新观察对 long_press 做同样对照。普通请求被同码拒绝，原 O 新 P 假定派发后 executed，警告和回放一致，两计数增至 2，接收者仍为 TouchOnly。
4. 对 Disabled 开启假定仍为 not_executed / node_disabled，无警告，计数维持 2。end 返回 ended，MCP DELETE 204，最终 status 可准入。

夹具用 ACTION_UP 计数，证明触摸送达，不证明系统长按菜单或第三方业务结果。未对实际用户应用操作。依赖方配置、重连和外部 Skill 更新由用户处理，未验证切换。
