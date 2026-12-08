# 扩展 `act.key` 与修饰键组合验证记录

**是否涉及实机**：是（Redmi `24117RK2CC`，Android 16 / API 36，同签名覆盖安装 `0.60.0/62`，完成 Windows 独立进程 HTTP MCP 探针与新增按键/组合键最小实机闭环）。

2026-12-09 在 Windows amd64、Go 1.27.1（`GOEXPERIMENT=jsonv2`）、PowerShell 7.6.6、Redmi `24117RK2CC`（Android 16）完成验证。发行版 `0.60.0`，共同契约 `47`，Android versionCode `62`。

- **实现提交**：`96a4dcbbed8f05b9563b383d7776edad02d844a1`（分支 `master`，双清单均记录 `source_dirty=false`）。
- **归档提案**：[act-key-expansion-and-modifiers.md](../proposals/implemented/act-key-expansion-and-modifiers.md)

---

## 1. 已实现范围

1. **按键白名单**：`act.key` 由 9 键扩至 59 键；新增 `DPAD_LEFT`/`DPAD_RIGHT`/`DPAD_CENTER`、`FORWARD_DEL`、`MOVE_HOME`/`MOVE_END`、`PAGE_UP`/`PAGE_DOWN`、`SPACE`、`MENU`、`SEARCH`、`COPY`/`CUT`/`PASTE`、`A`–`Z`、`0`–`9`。不接受 `KEYCODE_` 前缀、数字码别名及音量/媒体/电源等设备控制键。
2. **修饰键**：`operation.modifiers` 仅限 `key` 分支；`CTRL`/`ALT`/`SHIFT`/`META` 非空、无重复、≤4 项，统一归一化为 `CTRL→ALT→SHIFT→META`。显式 `null`、空数组、超长、非字符串元素、重复项与跨分支携带返回 `422 invalid_request`；未知键名/修饰键返回 `422 unsupported_key`；`HOME`/`APP_SWITCH` 不接受修饰键。`ValidateEffectiveDefaults` 对 Go 直调同样校验键集、修饰键与 key 分支成员形状。
3. **虚拟屏门禁**：`screen.ID != 0` 时静态拒绝 `HOME`、`APP_SWITCH` 与含 `META` 的组合键，返回 `422 unsupported_key` 且不认领 `O`。
4. **Android 适配层**：单键为 `input -d <id> keyevent KEYCODE_<KEY>`；组合键为一次 `input -d <id> keycombination KEYCODE_<MOD>_LEFT ... KEYCODE_<KEY>`。适配层与 `ShizukuServiceRules.parseInput` 独立校验封闭键集与修饰键顺序，非法输入在传输前拒绝。
5. **收敛分档**：编辑/光标/方向/剪贴板/字母数字单键与仅 `SHIFT` 的上述键及 `ENTER` 走 `ActKeyEdit`；导航与命令键、含 `CTRL`/`ALT`/`META` 的组合及 `SHIFT` + 非编辑导航组合走 `Act`。
6. **控制摘要**：单按及仅 `SHIFT` 的字母/数字在引擎侧脱敏为 `CHAR`/`DIGIT`，其余单功能键原样、组合键按规范顺序拼接；控制 App 仅渲染受控中文，非法/逆序/重复/`HOME`/`APP_SWITCH` 组合与纯 `SHIFT` 字母数字回落 `按键`。
7. **版本与文档**：`release/versions.json` 推进至 `0.60.0` / 契约 `47` / versionCode `62`；MCP schema 发布 59 键枚举与 `modifiers`（无 `default`），探针新增结构校验；`docs/` 与 README 同步。

---

## 2. 已单测

| 命令或检查 | 实际结果 |
| :--- | :--- |
| `pwsh ./scripts/generate-version.ps1 -Check` | PASS（`release=0.60.0 contract=47 android_version_code=62`） |
| `pwsh ./scripts/test-nonengine.ps1` | PASS（17 个非引擎包全部 `ok`，含 `internal/protocol`、`internal/android`、`internal/mcp`、`scripts/mcp-probe`） |
| `pwsh ./scripts/test-engine.ps1` | PASS（884 个顶层用例，16 个互斥分组并行全部 `ok`，wall `98.6s`） |
| `pwsh ./android-control/test.ps1 -SkipWeb` | PASS（全部 JVM 用例，含 `ShizukuRulesTest`、`ControlCopyTest`） |

新增/更新的反向对照覆盖：

- 59 键逐键解码/编码；`modifiers` 乱序归一化、`null`/空数组/超长/非字符串/重复/未知值/`HOME`/`APP_SWITCH` 组合与跨分支携带；混合重复+未知值优先归 `invalid_request`；Go 直调口与 key 分支成员形状。
- 虚拟屏 `HOME`/`APP_SWITCH`/`META` 静态拒绝且 `O` 保持 ready；`CTRL`/`SHIFT` 组合在虚拟屏放行；`Engine.Act` 向设备转发规范顺序且不修改调用方请求；`text_submit` 仍只发送无修饰 `ENTER`。
- `inputArgv` 为数字 `0`/`3` 强制 `KEYCODE_` 前缀；组合键一次 `keycombination` 且主键最后；非法键/重复/未知修饰键在传输前零派发。
- 控制摘要 `CHAR`/`DIGIT`、`CTRL+A`、`SHIFT+ENTER`、`CTRL+SHIFT+DPAD_LEFT`；控制 App 非法组合回落。
- MCP `act` 参数规范化后透传、strict admission 拒绝修饰键跨分支/重复；schema 59 键枚举、`modifiers` 结构且无 `default`；`ShizukuRulesTest` 覆盖四修饰键上限、主键超长与非法字符。

定向复验：`TestScrollDefensiveValidation`、`TestActKeyForwardsCanonicalModifiers`、`TestActKeyMetaRejectedBeforeClaimOnVirtualDisplay`、`TestTextRefNoTapAutoSubmitSendsOneEnter`、`TestActKeySchema` 均通过。

---

## 3. 已实测

### 3.1 构建与双清单核验（干净提交 `96a4dcb`）

```powershell
pwsh ./scripts/build-release.ps1
pwsh ./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh ./scripts/build-host-tools.ps1
pwsh ./scripts/build-host-tools.ps1 -VerifyOnly
```

两项核验均 `PASS`：`release=0.60.0 contract=47 vc=62 source_commit=96a4dcbbed8f05b9563b383d7776edad02d844a1`，工具目录 `14/e52d04e92c3b2ac21266a2bfe936adfee62ed400409e4854a99e4801d87b9c3e`，签名证书 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。

| 制品（磁盘替换） | 字节数 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | `23,170,277` | `8b3446f7801c27f5c1472af089916603df3b4d55adb3961bf2b5869d85407532` |
| `build/mcp-probe.exe` | `10,053,120` | `31e8cb6280e1a9f18ed1ee96d8e4e0898cb9e60ef7a5bc7d29d553a853f8e051` |

### 3.2 手机同签名覆盖安装与启动核验

```powershell
adb install -r build/release/control.apk
adb shell am start -n com.mobileuse.vnext/.MainActivity
```

- 覆盖安装前：`versionCode=61`、`versionName=0.59.0`、`firstInstallTime=2026-12-03 07:59:15`；
- 覆盖安装后：`Success`，`versionCode=62`、`versionName=0.60.0`、`firstInstallTime=2026-12-03 07:59:15`（App 私有数据、密钥、账本与消息保留）；
- `/health` 返回 `{"status":"ok","contract_version":"47","service_instance_id":"…","release_version":"0.60.0"}`；
- 匿名请求 `http://127.0.0.1:18883/mcp` 返回 `401`；
- `POST /api/status {}` 返回 `can_start=true`，升级前的活动会话以 `ended` / `reason=service_restarted` 收束，`cleanup=complete`。

### 3.3 Windows 独立进程探针（双端口转发直连手机 HTTP MCP）

```powershell
adb forward tcp:18881 tcp:18880
adb forward tcp:18883 tcp:18882
./build/mcp-probe.exe -transport http-remote -config <本地私有探针配置> `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -result-mode text
```

`RESULT PASS`。关键明细：

- `service_remote contract=47 release=0.60.0 process_managed=false`；
- `auth_missing status=401`、`origin_denied status=403`、`origin_allowed status=200`、`wrong_token_rejected status=401`；探针配置的 `allowed_origins` 与当前适配器一致为空，`origin_allowed` 以无 `Origin` 请求验证；
- `catalog tools=14 names=set_equal description=identical schema=semantic_equal`；
- 两份清单 `count=14 release=0.60.0 contract=47 sha256=match`；目录指纹 `e52d04e9…`；
- `act_key_schema keys=59 modifiers=CTRL/ALT/SHIFT/META modifiers_default=absent`；
- `start`、`observe`、`snap`、`wait_for`、`shell`、`inspect`、`act`（`key=BACK`、`outcome=executed`）、`end` 与取消路径全部 `PASS`。

### 3.4 变更行为最小实机闭环（虚拟屏模式，受控 `com.mobileuse.probe` 页面）

测试目标为受控 `ProbeActivity` 的单行输入框 `n6`。会话内先用 `act(text, auto_submit=false)` 写入 `hello`，再逐项派发按键并读取完整树中的 `input.value`：

| 步骤 | 实测结果 |
| :--- | :--- |
| `MOVE_HOME` + `FORWARD_DEL` | `outcome=executed`，值 `hello → ello` |
| `MOVE_END` + `SPACE` + `A` | `outcome=executed`，值 `ello → ello a` |
| `SHIFT+A` | `outcome=executed`，值 `ello a → ello aA` |
| `CTRL+A` + `DEL` | `outcome=executed`，字段清空（空字段树回显提示词 `输入文字…`） |
| 重写 `hello` 后 `MOVE_END` + `DPAD_LEFT` + `FORWARD_DEL` | `outcome=executed`，值 `hello → hell` |
| `SHIFT+ENTER`、`SHIFT+DPAD_LEFT`、`CTRL+SHIFT+DPAD_LEFT`、`COPY` | 均 `outcome=executed`，发布新 `O` |
| 单键 `0`、`3` | 均 `outcome=executed`，未触发桌面/返回等系统键 |
| 虚拟屏 `A` + `META` | `422 unsupported_key`；随后同一 `O` 执行 `DPAD_UP` 成功，证明静态拒绝未消费 `O` |
| `end` | `outcome=executed`；随后 `status` 为 `can_start=true`、会话 `ended/client_end`、`cleanup=complete` |

共 31 项断言通过；唯一脚本断言差异是空字段回读为提示词而非空串，属受控页面 `EditText` 的空值呈现，不影响“`CTRL+A` 全选后 `DEL` 清空”的结论。

---

## 4. 未覆盖项与原因

- **控制 App 视觉文案**：`ControlCopy` 的 59 键/`CHAR`/`DIGIT`/组合中文由 JVM 测试覆盖；未在手机上逐键人工核对控制面板文案。
- **剪贴板跨应用粘贴**：`COPY`/`CTRL+C` 仅验证 `KeyEvent` 注入成功；实际粘贴受 Android 剪贴板隐私与焦点策略约束，未作为本原语的成功条件。
- **长按/连按、设备控制键、标点与 `F1`–`F12`**：提案明确不在范围。
- **依赖 Agent 宿主**：MCP/Agent 宿主的配置更新与重连由用户处理，未纳入本次验收。

---

## 5. 交付分层记录

- **磁盘替换**：`build/release/control.apk` 与 `build/mcp-probe.exe` 已按清单哈希替换；
- **独立进程验证**：新 `mcp-probe.exe` 经双端口转发独立连接手机 HTTP MCP，输出 `RESULT PASS`；
- **依赖方切换**：Agent 宿主的服务配置与重连不在本记录内，由用户自行完成。

---

## 6. 归档与审查

- 提案归档：[act-key-expansion-and-modifiers.md](../proposals/implemented/act-key-expansion-and-modifiers.md)
- 实现审查：独立只读 `gpt` subagent 两轮审查；发现的调用方回写、`ValidateEffectiveDefaults` key 分支形状、控制 App 非法摘要、MCP 文案、测试替身与 Java 边界问题均已修正并复检。
- 文档审计：独立只读 `deepseek-workbuddy` subagent 审计全部 10 个 `docs/` 变更文件；发现 `integration` 两处契约 `46` 与 `architecture` `DPAD_*` 漂移，修正后复检 `CLEAN`。
