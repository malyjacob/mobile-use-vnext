# `act.text` 默认 `auto_submit=false` 与 `submit_ref` 严格准入

2026-12-17，不涉及实机行为测试（按用户调整后的交付范围仅完成构建、清单核验、Windows 探针替换与手机单 APK 覆盖部署）。分诊为**取舍（公开契约默认值变更）**。用户确认采用路线 B（`auto_submit` 省略默认 `false`，且省略或 `auto_submit=false` 时携带 `submit_ref` 在认领前以 `422 invalid_request` 拒绝），并指定跳过提案，补验证记录。基线提交 `538e9c4`，版本源更新为 `0.76.0` / 契约 `56` / Android `versionCode` `80`。

## 1. 现象与触发条件

旧契约（55）将 `act` 的 `text` 分支 `auto_submit` 默认定义为 `true`（省略时写后自动发送一次 ENTER），且在 `auto_submit=false` 时对合法语法的 `submit_ref` 采取静默忽略策略。实际大量草稿、多框填表、清空和复核场景需要不自动提交，调用方常需显式传 `auto_submit=false` 才能避免误提交；若仅改默认值为 `false` 而不收紧 `submit_ref`，调用方省略 `auto_submit` 仅传 `submit_ref` 时会被静默吞参并返回 `executed`。

## 2. 复现用例与测试

- **先红对照（变更实现前）**：先将 [action_contract_test.go](../../internal/protocol/action_contract_test.go) 与 [text_submit_contract_test.go](../../internal/protocol/text_submit_contract_test.go) 更新为路线 B 契约断言并运行：
  - `GOEXPERIMENT=jsonv2 go test ./internal/protocol -run 'TestActEffective|TestActEncoder|TestSubmitRef|TestDirectOperation|TestEffectiveSubmit' -count=1`
  - 在未修改 `internal/protocol/requests.go` 前，上述 6 组用例全部失败（红）：省略 `auto_submit` 仍返回 `EffectiveAutoSubmit()==true`，且省略或 `auto_submit=false` 携带 `submit_ref` 未被拒绝。修改 `internal/protocol/requests.go` 后全部转绿。
- **专项回归**：
  - `internal/protocol`、`internal/client`、`internal/httpapi`、`internal/mcp`（含 `TestPublishedSchemas` 验证 `if`/`then` 与严格解码一致、四份发现与 Skill 摘要基线）、`scripts/mcp-probe`（含 `checkSchemas` 校验 `auto_submit.default==false` 及 `checkActSchemas` 校验 `submit_ref` 条件）全部通过。
  - `eval/.venv/Scripts/pytest.exe eval/tests -q`：**64 passed**（102.53s），覆盖 `scenarios.py` 默认不提交与拒收无效 `submit_ref`、`paired.py` 步骤白名单分类及 `test_behavior.py` 正反用例。
- **主代理全量测试**（Windows amd64，Go 1.27.1，`GOEXPERIMENT=jsonv2`；因忽略目录 `build/` 下存在历史临时 `.go` 文件干扰 `go list ./...`，使用 `git checkout-index --all --prefix=<临时导出目录>/` 从暂存源码干净导出执行 ARM64 交叉编译与非引擎脚本，随后清理临时目录；其余命令在仓库执行）：

```powershell
pwsh -NoProfile -File scripts/generate-version.ps1 -Check
# 干净导出目录内：
# GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...
# pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File android-control/test.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
```

- **结果**：
  - `scripts/generate-version.ps1 -Check` 通过（`release=0.76.0 contract=56 android_version_code=80`）。
  - `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` 通过。
  - `scripts/test-nonengine.ps1`：18 个非引擎 Go 包全部通过（49s）。
  - `android-control/test.ps1`：JVM 全部测试套件 + Web Vitest 91 项（2 文件）全部通过（23s）。
  - `scripts/test-engine.ps1`：1,020 个顶层用例分 16 组并行全部通过（墙钟 136.1s）。
- **独立只读正式文档审计（AGENTS.md 第 15 条）**：
  - 初审发现 4 处细节漂移（`docs/benchmark.md:234`、`docs/mcp.md:97-98`、`docs/architecture.md:184`、`docs/integration.md:92-93`），已全部按最小修正采纳落盘；复检结论 **CLEAN**（0 断链、0 过程性措辞，版本源与 14 工具目录指纹一致）。

## 3. 变更锚点

以下行号指改动前的基线 `538e9c4`：

- `internal/protocol/requests.go:384-386`：`Operation.EffectiveAutoSubmit()` 原为 `o == nil || !o.HasAutoSubmit || o.AutoSubmit`，改为 `o != nil && o.HasAutoSubmit && o.AutoSubmit`。
- `internal/protocol/requests.go:439-443`：`Operation.ValidateEffectiveDefaults()` 的 `text` 分支新增守卫：若 `o.HasSubmitRef && !o.EffectiveAutoSubmit()`，返回 `422 invalid_request`（`submit_ref 仅在 auto_submit=true 时允许`）。
- `internal/mcp/schema.go:114,482,666,713-734,956`：同步更新 Server Instructions（`callerGuide`）、`act` 工具描述、`text` 分支字段描述、`auto_submit.default`（`true` → `false`）、`text` 分支 `if`/`then` 约束（带 `submit_ref` 要求 `auto_submit=true`）以及 `key` 提示。
- `skills/mobile-use/SKILL.md:77,120`：同步文本输入与草稿窗口保留指引。
- `scripts/mcp-probe/checks.go:481` 与 `catalog.go:243-250`：更新探针 Schema 校验基线（`auto_submit.default == false` 及 `submit_ref` 约束正反用例）。
- `eval/mobile_use_eval/scenarios.py:382-396` 与 `paired.py:120-121`：同步离线行为夹具与轨迹标签分类。

## 4. 实现提交与改动边界

- **实现提交**：`ed6eb4b7cd4805afea6043ab7eecd880bd91fae3`（`0.76.0` / 共同契约 `56` / Android `versionCode` `80`）。
- **已实现与已单测**：
  - 协议解码、强类型客户端编码、HTTP 入口、MCP 适配层与引擎直接入口共用 `ValidateEffectiveDefaults()` 与 `EffectiveAutoSubmit()`：省略 `auto_submit` 与显式 `auto_submit=false` 行为完全一致（仅聚焦、写入与精确读回，不提交、省略 `Result.text_input`、省略 `visual_change`、收敛归入 `ActTextWrite` 档、控制投影 `work.auto_submit=false`）；省略或 `auto_submit=false` 时携带 `submit_ref` 在认领前被拒绝，不消费 `O`。
  - MCP 14 工具目录指纹更新为 `2aa76387d19743f286f5136e51a628b907bc6f1dec216ed8d66094d14afd5f71`；发现内容摘要更新为 `1be101311bfbca41c2991ed5d473a9b1ae5c54554db1b35d5d812c29c71b8959`；结构基线摘要更新为 `bdfdd8bc6c402008434c07d2569476b2ee253a42d60fa3f6f0e7fea2d4a79f31`；`skills/mobile-use/SKILL.md` 摘要更新为 `14d11f0dac0fe23e277c0f96dc491fae713370aa483ae895d89437195bf606ff`。
- **故意未改动**：
  - 未修改 `tap`/`long_press` 的 `bubble` 默认值（仍为 `true`）、`text` 聚焦/写入/读回/重绑定算法、显式 `auto_submit=true` 后的 `enter_key`/`submit_ref` 提交与 `outcome=partial` 语义。
  - 未修改控制 App 的 UI 逻辑（`ControlCopy.java` 与 `RuntimeSheet.tsx` 原本即按服务端显式三态投影渲染，仅重新生成版本常量）。

## 5. 同类核查结论

核查了全部读取 `AutoSubmit` / `auto_submit` / `SubmitRef` / `submit_ref` 的代码路径：

- 引擎生产代码（`internal/engine/act.go`、`settle.go`、`text_stage.go`、`text_submit.go`、`control_activity.go`）全部经由 `Operation.EffectiveAutoSubmit()` 与 `Operation.IsSubmitTap()` 判定，无第二处手写默认值。
- 控制 App（`ServiceClient.java`、`ControlCopy.java`、`RuntimeSheet.tsx`）仅消费服务端投影的可空布尔，无默认值假设。
- `internal/mcp`、`scripts/mcp-probe`、`eval/`、`docs/`、`README.md`、`README.zh-CN.md` 与 `skills/mobile-use/SKILL.md` 中所有直接及间接提及默认提交或 `submit_ref` 忽略规则的表述均已逐一核对并同步更新。

### 构建与覆盖部署

主代理从干净实现提交 `ed6eb4b7cd4805afea6043ab7eecd880bd91fae3` 执行构建、双清单核验、Windows 探针替换与 OnePlus PKR110（`3B1F4SE75CY4B0NW`）同签名覆盖安装：

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
adb -s 3B1F4SE75CY4B0NW install --no-incremental -r build/release/control.apk
adb -s 3B1F4SE75CY4B0NW shell am start -n com.mobileuse.vnext/.MainActivity
adb -s 3B1F4SE75CY4B0NW shell pm path com.mobileuse.vnext
adb -s 3B1F4SE75CY4B0NW shell sha256sum <apk_path>
Invoke-RestMethod http://127.0.0.1:18881/health
```

- **手机清单与同签名覆盖安装**：`build/release/manifest.json` 核验 `PASS`（`source_dirty=false`，`release_version=0.76.0`，`contract_version=56`，`version_code=80`，14 工具目录指纹 `2aa76387d19743f286f5136e51a628b907bc6f1dec216ed8d66094d14afd5f71`，证书 SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`）。`control.apk` 大小 `23,760,264 B`，安装前后 `firstInstallTime=2026-12-03 08:13:48` 不变（保留 App 私有数据），版本由 `0.75.1 / 79` 升至 `0.76.0 / 80`，设备端已安装 APK 的 SHA-256 与清单一致，均为 `5feba5843295f1917e910705646215be58a025734c436f74333dfbdf021990ae`。启动控制 App 后经既有转发 `18881→18880` 核验 `GET /health` 返回 `200`（`release_version=0.76.0`、`contract_version=56`）。
- **Windows 磁盘探针替换**：`build/host-tools-manifest.json` 与 `-VerifyOnly` 核验 `PASS`（`source_dirty=false`，同源提交 `ed6eb4b7cd4805afea6043ab7eecd880bd91fae3`），`build/mcp-probe.exe` 大小 `10,222,592 B`，SHA-256 `9d1fea7b5592e419d1191fbdbc0f780fe199fd415dee6302a379f6208f1abd2b`。
- **独立探针实机进程与依赖方切换**：按用户当次指令未执行实机行为测试与线上独立探针运行；依赖方 Agent 的配置、重连与本地 Skill 副本同步由用户自行处理。

## 6. 未覆盖项与原因

- **实机闭环与线上独立探针**：未执行。原因：用户在确认交付范围时明确指定“需要部署上去但是不用做实机测试”，本记录如实区分已实现、已单测、已构建部署与未实测。
- **依赖方 Agent 宿主配置与重连**：未代为修改或重连，按工程约束由用户自行处理（裸 HTTP 调用方须同步更新请求头 `X-Mobile-Use-Contract: 56`；使用 `skills/mobile-use/SKILL.md` 的宿主须按需同步本地 Skill 副本）。
