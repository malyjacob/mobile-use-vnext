# `act.text` 两档风险分层底座实现与 `0.84.0` 实机验证记录

**范围声明：本次包含实现代码与正式文档、Android JVM/Vitest 与 Go 全量测试、跨平台构建、独立只读实现审查、独立只读文档审计、双端发布产物清单核验、OnePlus 实机同签名覆盖安装、Windows 独立 HTTP MCP 探针验收与 11 组 `com.mobileuse.probe` 隔离探针实机矩阵。**

## 对应提交与版本

- 实现主体与正式文档：`420f9e9cf6dcf8789244d5ce17ed797a19e59320`
- 探针 App 夹具与实机驱动加固：`a31efac0b5935dada848039e04075cceed1013a8`（最终实现提交，发布清单 `source_commit` 指向此提交）
- 版本源：`release_version=0.84.0`、`contract_version=60`、`android_version_code=89`、版本冻结基线 `source_commit=c628972`
- 提案归档：[act-text-two-tier-redesign.md](../proposals/implemented/act-text-two-tier-redesign.md)

## 环境与设备

- 主机：Windows PowerShell，Go `1.27.1`（`GOEXPERIMENT=jsonv2`），JDK 17，Android SDK 平台 `android-37.0` / build-tools `36.0.0`，Node `v24.10.0`，pnpm `11.21.0`
- 手机：OnePlus `PKR110`，Android 16 / API 36，arm64，非 root，序列号 `3B1F4SE75CY4B0NW`
- 端口转发：复用并核对 `3B1F4SE75CY4B0NW tcp:18881 tcp:18880` 与 `3B1F4SE75CY4B0NW tcp:18883 tcp:18882`
- 虚拟屏：`1264 × 2780 @ 560dpi`
- 测试认证密钥仅从 Windows 用户级 `MOBILE_USE_TEST_TOKEN_ONEPLUS` 读取，经进程环境变量传入，未回显或写入命令行参数、仓库、日志与本记录；认证结果只记录状态码与 `can_start`。

## 实现门禁与全量测试

1. **版本源一致性**
   - `./scripts/generate-version.ps1 -Check`：`version source consistent: release=0.84.0 contract=60 android_version_code=89`。
   - 工具目录指纹：`go run ./scripts/toolcatalog` 输出 count=14、SHA-256 `2140e7288f672014113109a682f103ee62e01042a70fd21b317d053d1dfe160b`，与发布清单、`docs/release.md`、`internal/mcp/result_parity_test.go` 一致。

2. **独立只读实现审查（`deepseek-qoder`）**
   - 审查返回 11 项发现（3 blocker、2 high、3 medium、3 low），涵盖探针驱动初始断言/文本模式解析、`commitTextWrite(..., false)` 冻结竞态、公开 Schema 旧光标措辞、`WarningView` 空字符串扩展字段、聚焦轮询超时误报撤权、测试缺口与旧注释/文档偏差。
   - 全部 blocker/high/medium/low 均已处理或补测试：驱动断言与解析修复；`commitTextWrite` 仅在纯写入设置 `KnownOutcome=executed`；Schema 移除旧措辞；`WarningView` 拒绝显式空 `stage`/`reason`；聚焦轮询经 `textDeliveryAuthorityLocked` 区分 `deadline_exceeded`；补齐 `readback_timeout` 两档、坐标延迟获焦、`enter_key` 冲突消退正向、`focus_unconfirmed` ref 路径/`wantImage` 失败占位/冻结、partial 真实 submit 写入冻结等用例。
   - 复检回复无新增或遗留发现项；未新增独立“异步 STOP 发生在 `focus_unconfirmed` 交付采帧瞬间”竞态用例，理由为该路径复用同一终态权限判定与短锁提交闸门，经审查确认可由现有终态/freeze 测试覆盖。

3. **独立只读文档审计（`deepseek-official`）**
   - 首轮发现 6 项文档/实现偏差（`warning` 仍称仅规划降级、`not_executed` `text_input` 表述、`WarningView` 空字符串一致性、504 `dispatch.focus` 注释、客户端 `text_result_uncertain` 阶段矩阵等）。
   - 已修正代码与文档并复检，结论 **`AUDIT CLEAN`**；覆盖全部 11 个变更 `docs/*.md`，版本/契约/工具指纹、链接、禁用过程措辞与实现一致。

4. **全量测试与构建（主代理执行，于代码/文档收敛后集中运行）**
   - `./android-control/test.ps1`：JVM 测试通过（含 `ShizukuSourceRequestTest`、`AndroidNodeAdapterTest` 等），Vitest `2 files / 91 tests passed`。
   - `./scripts/test-nonengine.ps1`：19 个非引擎 Go 包全部 `ok`（含 `internal/protocol`、`internal/android`、`internal/client`、`internal/mcp`、`scripts/mcp-probe`、`cmd/*`）。
   - `./scripts/test-engine.ps1`：`1130` 个顶层用例、`16` 个互斥分组全部 `ok`，墙钟 `118.1s`。
   - `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`：通过。
   - 新增引擎用例覆盖：`readbackMatches`/不吻合分类、纯写入与自动提交不符/不可用两档矩阵、`accepted=false` 不确定无警告无观察、hint 采信规则、双焦点告警与 refs 映射、`enter_key` 冲突拦截/消退放行/来源门禁、`focus_unconfirmed` 交付/重放/`status(P)`/失败丢弃占位/504 不交付/冻结、`readback_timeout`、坐标延迟获焦、真实 `commitTextWrite` partial 冻结等。

## 双端发布产物与清单核验

从最终干净提交 `a31efac0b5935dada848039e04075cceed1013a8` 执行：

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
./scripts/build-probe.ps1 -Isolated
```

核验结论：
- `build/release/manifest.json`：`PASS`，`source_dirty=false`，`release_version=0.84.0`，`contract_version=60`，`android_version_code=89`，签名证书 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`，工具目录 `14 / 2140e7288f672014113109a682f103ee62e01042a70fd21b317d053d1dfe160b`。
- `build/host-tools-manifest.json`：`PASS`，`source_dirty=false`，与手机清单 `source_commit`、版本和工具目录指纹一致，`mcp-probe.exe` 已替换到 `build/`。
- 测试用 `probe.apk` 由 `./scripts/build-probe.ps1 -Isolated` 独立构建，不进入控制 APK 或正式发布清单。

| 产物 | 字节数 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | `24,087,944` | `fee5e74f05c672262b3c015c9a55742bd64034f6cce58a9051a7bc15fea806cf` |
| `build/mcp-probe.exe` | `10,294,272` | `0c8f03ed74bebda414e76338fc4f5f568cacabe8cafb99b46d8053b6c4e711e5` |
| `android-control/build-probe/test-target/probe.apk` | `102,874` | `2b14e9ed8a84e023f462338b144fe8b799b9dc60c24f3ca65c9dcc0c8343cb5d` |

## 覆盖安装、健康核验与独立 HTTP MCP 探针

安装前核对无本次遗留活动会话。依次同签名覆盖安装隔离测试 APK 与正式控制 APK（不卸载、不清库）：

```powershell
adb -s 3B1F4SE75CY4B0NW install --no-incremental -r android-control/build-probe/test-target/probe.apk
adb -s 3B1F4SE75CY4B0NW install -r build/release/control.apk
adb -s 3B1F4SE75CY4B0NW shell am start -n com.mobileuse.vnext/.MainActivity
```

结果：
- `com.mobileuse.vnext` 升级为 `versionName=0.84.0`、`versionCode=89`，`firstInstallTime=2026-12-03 08:13:48` 保持不变（App 私有数据与密钥保留）；`com.mobileuse.probe` 覆盖成功。
- `GET /health` 返回 `{"status":"ok","contract_version":"60","release_version":"0.84.0"}`；认证 `POST /api/status {}` 返回 `can_start=true`。
- **主机磁盘替换**：`build/mcp-probe.exe` 与 `build/host-tools-manifest.json` 已替换并通过 `-VerifyOnly`。
- **独立进程验证**：将含接入密钥的临时配置写入仓库外临时文件，运行 `./build/mcp-probe.exe -transport http-remote -config <out-of-repo-temp> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json`，输出 **`RESULT PASS`**（`contract=60 release=0.84.0`；认证 401/403/200、工具目录与双清单指纹、`server/discover` 与三协议支持、14 工具目录一致、虚拟屏 `start → app_find/list → observe → snap → wait_for → shell → timeline → inspect → act → end → cancel` 闭环均 `PASS`）；临时配置在 `finally` 中立即删除，未落库或回显密钥。
- **依赖方切换**：本次未修改外部 Agent 的 MCP 配置或触发重连，按仓库约定由用户处理。

## `com.mobileuse.probe` 11 组实机矩阵

命令（密钥经 PowerShell 用户级环境变量读取并注入进程环境，输出不含明文、refs 或坐标）：

```powershell
python -B android-control/test-target/text_redesign_cases.py
```

驱动内部逐场景执行：独立引擎 `shell` 以 `am start --display <display_id> --activity-clear-top -n com.mobileuse.probe/.TextRedesignActivity --es scene <scene> --ei generation <n>` 洁净拉起；校验受限 `DUMP` 广播的初始零计数与 `ready/main_resumed/display_id`；通过 `observe(full=true)` + `inspect` 动态解析目标（不硬编码 `n...`）；每个子例发起正式 `act(text)` 并断言 HTTP 状态、`outcome`、`error`、`text_input`、`warnings`、`observation`、`recovery`；partial/focus 子例重放同 `P` 与 `status(P)`；最后读取探针内存物理计数做独立交叉断言。全部 11 组通过，汇总 `{"pass": true, "count": 11}`：

| # | 场景 | 观测结论与独立物理断言 |
| --- | --- | --- |
| 1 | `clear_hint_match` | 清空 `executed`、无 warning、附后观察，`primary_set_text_calls=1`、`primary_buffer_len=0`；非空写入返回 `executed` + `warning code=text_readback_mismatch stage=verify reason=length_changed expected_len=4 actual_len=5`；`set_selection_calls=0` |
| 2 | `clear_hint_unexposed` | 纯写入 `executed` + `warning text_readback_mismatch stage=verify reason=cleared_non_empty expected_len=0 actual_len=4`、附后观察、`text_input` 省略；自动提交返回 `409 text_submit_not_executed`（`partial`、`stage=verify`、`reason=readback_mismatch`）、`text_input={executed,not_executed}`、新 `ready O`、省略 `recovery`、同 warning；`enter_key_calls=0`；同 `P` 重放与 `status(P)` 无观察且 `recovery=observe(P, retired)` |
| 3 | `clear_null_id_churn` | 清空 `executed`、无 warning、附后观察；`primary_set_text_calls=1`、`primary_buffer_len=0`、`id_churn_count>=1`、`set_selection_calls=0` |
| 4 | `clear_auto_blur` | 纯写入 `executed`、无 warning、附后观察、`primary_focused=false`；自动提交 `partial`（`stage=submit`、`reason=submit_target_unconfirmed`）、新 `ready O`、无 `enter_key`；重放/`status(P)` 投影一致 |
| 5 | `dual_focus_ref_and_submit` | ref 纯写 `executed` + `text_focus_conflict`（`stage=focus`、`reason=multiple_focused_editors`、`refs` 属请求原 `O`）；`auto_submit=true` + `enter_key` 返回 `409 partial`（`stage=submit`、`reason=submit_context_unconfirmed`、同 warning、新 `ready O`、省略 `recovery`、`enter_key_calls=0`）；`submit_ref` 按钮提交 `executed`、`text_input={executed,executed}`、`submit_btn_clicks=1`；`ghost_set_text_calls=0` |
| 6 | `dual_focus_coord_delayed` | 坐标点击在副框持续聚焦下第 2 帧绑定主框并写入，`executed` + `text_focus_conflict` refs 指向原 `O` 副框；`primary_focus_taps=1`、`primary_set_text_calls=1`、`ghost_set_text_calls=0` |
| 7 | `richtext_normalize` | 换行归一化：`executed` + `text_readback_mismatch(whitespace_normalized, expected_len=3, actual_len=3)`；自动提交同原因 `409 partial`（`stage=verify`、`reason=readback_mismatch`、新 `ready O`、`enter_key_calls=0`）；截断 `length_changed(7,5)`；清空保留换行 `cleared_non_empty(0,1)`；纯写入均省略 `text_input`、全程 `set_selection_calls=0` |
| 8 | `write_rejected_false` | `accepted=false` 两档均返回 `409 text_result_uncertain`（`uncertain`、`stage=verify`、`reason=readback_mismatch`）、无观察、无 `text_readback_*` warning、`recovery=observe(P, retired)`；自动提交附 `text_input={uncertain,not_executed}`；`primary_set_text_calls=1`、`primary_buffer_len=4`、`enter_key_calls=0` |
| 9 | `fake_box_jump` | `ref` 假框静态 `422 text_target_uncertain`（`stage=target`、`reason=target_not_editable`、全 `not_attempted`、无触摸/无启动）；坐标点击 `409 text_target_uncertain`（`stage=focus`、`reason=focus_unconfirmed`、`dispatch={focus:dispatched,write:not_attempted,submit:not_attempted}`）、附新 `ready O'`（含目标真实 `EditText`）并省略 `recovery`；重放/`status(P)` 无观察且 `observe(P, retired)`；使用 `O'` 写入 `executed`（无 warning、附后观察、`target_set_text_calls=1`、`target_buffer_len=12`），随后清空 `executed`（`target_buffer_len=0`）；`fake_btn_clicks=1`、`set_selection_calls=0`；步骤②→⑤未额外 `observe` |
| 10 | `boundary_non_editable_and_password` | 密码框静态 `422 text_target_uncertain`（`stage=target`、`reason=target_protected`、无 `candidates`、原 `O1` 保持可用、零写入）；复用同一 `O1` 对非可编辑垫片坐标操作返回 `409 text_target_uncertain`（`stage=focus`、`reason=focus_unconfirmed`）、附判稳新 `ready O2` 并省略 `recovery`；`non_editable_clicks=1`、`primary_set_text_calls=0`、`set_selection_calls=0` |
| 11 | `mcp_modes_parity` | 独立起停手机 HTTP MCP 会话（`18883→18882`），在 `text`/`structured`/`both` 三模式对场景 5 纯写与 `enter_key` partial、场景 7 归一化、场景 9 坐标换页共 12 次 `act`/`status(P)` 断言全部通过；文本模式 warning 行固定键序（`code → stage → reason → expected_len → actual_len → refs`）、`text_input` 仅 `write`/`submit` 两字段、无 `selection_restore` 与 `json v1` 整字段退化；`focus_unconfirmed` 首响带新 `ready O'` 且省略 `recovery`，`status(P)` 返回 `observe(P, retired)`；三模式一致 |

## 清理与边界

- 本记录及实机矩阵不操作任何现有第三方或系统 App；全部场景仅在隔离 `com.mobileuse.probe` 上执行。
- 独立探针的仓库外临时配置已删除；未创建新转发（复用既有双端口转发）；所有会话已结束，最终 `status.can_start=true`。
- 实机结论严格限定在 `com.mobileuse.probe` 与本次部署设备，不外推到未实测第三方 App；未执行项仅限于第 11.2 节已说明的异步 STOP 采帧竞态独立用例与依赖方 Agent 配置/重连（由用户处理）。
