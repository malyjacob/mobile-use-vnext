# 0.106.0 统一 act.scroll 为 target、收紧 target_changed 详情与瘦身候选对象验证记录

涉及实机。2026-12-28，OnePlus PKR110，Windows amd64，PowerShell，Go 1.27.1，GOEXPERIMENT=jsonv2，Python 3.13.15（`eval/.venv`）。实现提交 `7209582e3d65ff1a103d9224acd97727496ed930`，共同契约 `77`（由 `76` 升级），`android_version_code` `112`。[提案归档](../proposals/implemented/unify-scroll-target-and-slim-act-error-details.md)。

## 1. 范围与审阅

按确认提案（R3）在单次契约升级（`76 → 77`）内交付三项联动变更：
1. `act(kind=scroll)` 统一使用 `target`（拒绝旧键 `container`，无别名），同步收拢 Go 内部 `Operation.Container` 至 `Operation.Target`，保留编码期 `validateScrollTarget` 与坐标 `scroll` `point_changed` 既有诊断边界（`act_rejection_diagnostics.go:53` 加 `&& operation.Type != "scroll"`）。
2. `act` 全部 7 种空间动作的 `409 target_changed` `error.details` 统一收敛为 `{reason[, blocking_refs][, candidates]}`（移除 `phase`/`kind`/`original_ref`/`changed_ref`/`recovery_attempted`，使详情中所有 `ref` 严格归属新交付 `O`），9 类封闭 `reason` 统一走受控文案表，重验失败路径按序暂存并逐条写入既有 `act.auto_recovery` `Warn` 日志（零新增白名单键、零 `ref`）；清理死代码 `tapTargetChanged()` 与 `staticReasonCompetingScrollContainers`。
3. 静态 `422` 与动态 `409` 共用的 `error.details.candidates` 瘦身为 `{ref, relation, executable[, tap_confidence]}`（移除 `role`/`actions`/`bounds`，协议与探针严格校验 4 键闭集、`ValidPublicRef`、5 值封闭 `relation` 与合法 `tap_confidence`）。

独立审阅与审计记录：
- **提案独立只读审阅**：初审提出 1 项阻断（多步失败日志模型与守卫/后置拒绝边界）、4 项重要发现（`act_rejection_diagnostics.go:53` 坐标 `scroll` 守卫、`validateContainer` 重命名保留校验、遗漏的 `internal/httpapi/app_test.go` / `eval/tests/test_discovery_projection.py` 摘要 / `client_test.go:2961` 及全部 11 份 `docs/` 清单）与 5 项细节校正，全部采纳修订后二轮复检 `CLEAN`。
- **跨包只读实现核验**（`verifier`，`Gemini Helium (High)`）：核验 diff、零残留键、日志边界、`linux/arm64` 构建与 `toolcatalog` 指纹，结论 `CLEAN`，按其非阻断提示清理了 `act_target_proof_test.go` 两处过期 `changed_ref` 注释与临时 `__pycache__`。
- **正式文档独立只读审计**（`Gemini Helium (High)`）：审阅全部 11 份修改文档及未修改 `docs/phone-operations.md`，首轮指出 `docs/integration.md:184,498` 两处旧契约头 `'76'` 与 `docs/interface.md:128` 歧义反引号 `` `container` ``，全部修正后复检 `CLEAN`；随后同步 `release/versions.json` 与 `docs/release.md:37` 的 `source_commit` 为 `fc086c4` 并再次复检 `CLEAN`。

## 2. 主机全量验证（主代理亲测）

代码与文档收敛后，由主代理亲自执行全量检查：

```powershell
$env:GOEXPERIMENT='jsonv2'
pwsh -NoProfile -File scripts/generate-version.ps1 -Check
go vet ./...
$env:GOOS='linux'; $env:GOARCH='arm64'; $env:CGO_ENABLED='0'; go build ./...
Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED
pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
eval\.venv\Scripts\python.exe -m pytest eval/tests
```

真实结果：
- `scripts/generate-version.ps1 -Check`：`version source consistent: release=0.106.0 contract=77 android_version_code=112`。
- `go vet ./...` 与 `linux/arm64` 交叉编译通过；`go run ./scripts/toolcatalog` 返回 `count=14`、`sha256=1f76fa2ed10eea34800205e5366a0cf03a9105a78d3dca8071ee5f981444dc28`。
- `scripts/test-nonengine.ps1`：20 个非引擎包全部通过（耗时 `28s`，含 `internal/protocol`、`internal/client`、`internal/httpapi`、`internal/mcp`、`internal/eventlog` 与 `scripts/mcp-probe`）。
- `scripts/test-engine.ps1`：1,252 个顶层用例、16 个互斥分组全部通过（墙钟 `167.7s`，含新增 `internal/engine/act_contract77_test.go` 覆盖多步失败日志、守卫早退、`continuedTextSource` 后置拒绝、Attempt 2 成功单条 `DEBUG` 日志、坐标 `scroll` `point_changed` 边界、`container` 解码拒绝保 `O` 及 `snap(strict=true)` 不受影响）。
- `eval\.venv\Scripts\python.exe -m pytest eval/tests`：`85 passed in 42.38s`（含 `test_discovery_projection.py` 新目录摘要）。

## 3. 产物构建、清单核验与手机安装

基于干净已提交实现 `7209582e3d65ff1a103d9224acd97727496ed930` 构建并核验双清单（序列号与凭据不入库）：

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
adb -s $serial install --no-incremental -r build/release/control.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell sha256sum $installedApkPath
adb -s $serial shell dumpsys package com.mobileuse.vnext
Invoke-RestMethod http://127.0.0.1:18881/health
```

真实结果：
- 手机清单与主机清单均 `PASS`（`source_dirty=False`、`source_commit=7209582e3d65ff1a103d9224acd97727496ed930`、`release=0.106.0`、`contract=77`、`vc=112`、`tool_catalog=14/1f76fa2ed10eea34800205e5366a0cf03a9105a78d3dca8071ee5f981444dc28`、签名证书 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`）。
- `build/release/control.apk` 大小 `25,152,904` 字节，SHA-256 为 `f62de4917a765e65e11d8980e53ce1ff4a630ec6367e0fa2fe03a836ff536c18`。
- `build/release/manifest.json` SHA-256 为 `a83d8747f2f2fb72499e3ea99ddfc1ba0442125d6f2a3fe522c963fe4f8781ca`。
- OnePlus PKR110 从 `0.105.0/111` 同签名覆盖安装至 `0.106.0/112`，保留 App 私有数据，原 OnePlus 用户级环境变量测试密钥直接可用；设备已装 `base.apk` SHA-256 与构建产物逐字节一致；`/health` 返回 `release_version="0.106.0"`、`contract_version="77"`、`status="ok"`。

## 4. Windows 探针磁盘替换与独立进程验证

- **磁盘替换**：同提交 `7209582e3d65ff1a103d9224acd97727496ed930` 构建并替换 `build/mcp-probe.exe`，SHA-256 为 `b70ead03f6532bdbc2a75378b91b1485a433a8531b301af00e7c78c55f6fcf37`，`build/host-tools-manifest.json` 核验 `PASS`。
- **独立进程验收**：确认 OnePlus ADB 双端口转发（`18881→18880` 服务端口、`18883→18882` HTTP MCP 端口），按工程约束第 26 条读取 `MOBILE_USE_TEST_TOKEN_ONEPLUS` 于仓外创建临时配置并在 `finally` 删除，执行：

```powershell
.\build\mcp-probe.exe -transport http-remote -config $tmpCfg -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

  独立探针退出码 `0`、`RESULT PASS`（耗时 `13s`）：核验 `release=0.106.0` / `contract=77`、三协议版本（`2026-07-28`/`2025-11-25`/`2025-06-18`）、双清单指纹与 14 工具目录逐字节一致、`act_scroll_schema target=declared`、虚拟屏 `start`/`app`/`observe`/`snap`/`wait_for`/`shell`/`diagnose`/`inspect`/`act(BACK, image=true)`/`end`/`cancel`，最终 `can_start=true`。
- **依赖方切换**：外部 Agent 宿主的 MCP 配置刷新与重连按约定由用户自行处理，独立于本次发布验收。

## 5. OnePlus 最小实机闭环与线上目录复算

在 OnePlus 虚拟屏经 `127.0.0.1:18881`（契约 `77`）与 `127.0.0.1:18883/mcp`（`2026-07-28`）完成变更路径实机闭环，未收录原始设备树或截图：

1. **线上 `tools/list` 目录复算**：14 工具中 `act.inputSchema.properties` 不含 `container`；实测紧凑 UTF-8 字节与双编码 token 与提案 §7.1 完全一致——`act` `inputSchema` `6,335 B`（`o200k_base=1,599`、`cl100k_base=1,539`），14 工具 `inputSchema` 合计 `15,038 B`（`o200k_base=3,738`、`cl100k_base=3,585`），`act.description` `1,808 B`。
2. **废弃 `container` 拒绝且保持 `O` 有效**：虚拟屏 `start` → `app(open, com.android.settings)` 取得就绪 `O2063_13`（含滚动容器 `n6`）。依次经 HTTP 与 MCP 发送 `{"kind":"scroll","container":{"ref":"n6"},"direction":"down"}`，HTTP 返回 `422 invalid_request`（`details.reason="unknown_field"`），MCP 返回 `isError=true`；两次拒绝后 `status(O2063_13)` 均确认 `observation_state=ready`、`input_state=effective`。
3. **同 `O` 新 `target` 滚动成功**：直接复用同一 `O2063_13` 经 HTTP 发送 `{"kind":"scroll","target":{"ref":"n6"},"direction":"down","amount":"half"}` 返回 `200 outcome=executed`、`effect=observed` 并交付 `O2063_14`；随后经 MCP 发送 `{"kind":"scroll","target":{"ref":"n6"},"direction":"up","amount":"step"}` 成功（`isError=false`）并交付 `O2063_15`。
4. **实机静态 `422` 瘦身 `candidates` 核验**：对 `observe(full=true)` 刷新页的非点击文本节点发 `act(tap, bubble=false)` 触发 `422 unsupported_node_action`（`reason=target_missing_action`），`error.details.candidates` 返回 1 项，仅含 `["executable","ref","relation"]` 3 键（无 `role`/`actions`/`bounds`，整段 `details` 仅 `158 B`），且当前 `O` 保持 `ready`。
5. **会话收尾**：`end` 返回 `200 outcome=executed`、`cleanup=complete`，最终 `status({})` 确认 `can_start=true`、`session.state=ended`。

## 6. 未在实机执行项与原因

- **实机人工制造 `409 target_changed` 竞态与多步失败 `act.auto_recovery` 日志**：未在真机人工注入跨帧竞态；全部 9 类 `reason` 受控文案、5 个已移除键的缺失、`status(P)` 重放一致性、多步失败 `act.auto_recovery` 暂存逐条落盘及 `snap(strict=true)` 隔离均由 `internal/engine`、`internal/protocol`、`internal/mcp` 与 `scripts/mcp-probe` 单元测试覆盖。
- **`android-control/test.ps1`**：本次未改动 Android 控制 App 业务代码或 Web 界面（仅 `scripts/generate-version.ps1` 同步 3 份版本常量文件并通过 `scripts/build-release.ps1` 完整编译打包与清单核验），故未单独重跑 Java/Vitest 测试套件。
