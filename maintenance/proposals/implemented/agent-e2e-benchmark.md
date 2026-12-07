# 提案：建设基于 Inspect AI 与固定版本开源 App 的全虚拟屏 Agent E2E 基准套件

状态：已实现（实现提交 `8172534819fdadd58df4906314cabe95f15ddb26`，2026-12-08）。验证记录：[agent-e2e-benchmark.md](../../verification/agent-e2e-benchmark.md)。
基线提交：`a6b4fc2f6b222083dc6b4f7f6e3f711fc9b0fa27`（分支 `master`，`2026-12-07`）。
适用范围：主机侧离线/实机 Agent E2E 评测链路（经 `adb forward` 访问手机 Streamable HTTP MCP `127.0.0.1:18883/mcp`）、全虚拟屏模式（`mode=virtual`）下的 14 个 MCP 工具与英文配套 Skill 实战评估、以及测试伴生 APK（`com.mobileuse.probe`）对受控开源 App 的重置与终态读取辅助；不改变手机端设备服务、HTTP MCP 适配器与控制 App 运行行为。
影响范围：`eval/`（新增主机侧基准套件、锁版本清单与轨迹分析脚本）、`android-control/test-target/`（扩展受控伴生读写与 `.ics` 供应入口）、`.gitignore`、`AGENTS.md`（实现落地时仅在目录表追加 `eval/`）、`docs/benchmark.md`（新增专门的 E2E 基准正式文档）、`README.md` / `docs/runbook.md` / `docs/integration.md`（补充必要交叉引用链接）。
契约（`/api/*` 字段与 `contract_version`）：不改变（不增删任何 `/api/*`、`/v1/control/*` 字段、错误码或 14 工具目录，不修改 `release/versions.json`，不发布新 `control.apk` 或 `mcp-probe.exe`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/mcp/http.go`、`skills/mobile-use/SKILL.md`、`android-control/test-target/app/src/main/AndroidManifest.xml`、`scripts/build-probe.ps1`、`.gitignore`、`AGENTS.md`、`README.md`、`docs/runbook.md`、`docs/integration.md`）。

---

## 0. 摘要

当前仓库已拥有完整的单元/集成测试与协议级探针（`scripts/mcp-probe`），但缺少一套**可复跑、免碰用户个人 App 与数据、客观可自动判分**的真实大模型 Agent E2E 基准套件，难以量化评估不同模型、指引文案（`ServerInstructions` / `SKILL.md`）或引擎演进对真实任务成功率、步数、耗时、Token 及 `409`/`422` 误用率的影响。

本提案选定 **Inspect AI（锁上游版本 `0.3.295` + 薄适配层）+ 5 款固定版本开源 Android App（Markor、Fossify Calendar、Tasks.org、Kiwix Standalone、VLC for Android）+ O2 混合精准 Oracle** 的主机侧独立方案：全部任务运行在 `mode=virtual` 虚拟屏下，前提约定 5 款常驻基准 App 已完成一次性前置权限与引导；首批落地 15 道高区分度日常及跨 App 任务（M01–M03、C01–C03、T01–T03、K01–K02、V01–V02、X01–X02），产出完整结构化 `.eval` 会话日志与可程式化分析报表。本提案**不改动**手机端 `device-service`、`device-mcp`、`control.apk` 或 `contract_version`，**不自研**通用 Agent Loop，**不 fork** `inspect-ai`，也**不纳入**需要双指缩放的地图类场景。

---

## 1. 问题

### 1.1 现象与代价

1. **缺少真实 Agent 多步任务的量化标尺**：截至 `0.57.0`（契约 `45`），仓库已完成树压缩、多基线差分、手势三帧判稳、双屏软所有权、`watch` 分镜观察、底层延迟优化与 MCP 英文指引/配套 Skill 重构，但每次调整指引、Schema 或树投影策略后，仍无法在统一考场上自动化衡量“真实大模型完成率是否上升、步数/Token 是否下降、`409`/`422` 误用率是否收敛”。
2. **既有测试目标无法覆盖真实日常 UI 复杂度**：[android-control/test-target](../../../android-control/test-target/app/src/main/AndroidManifest.xml) 聚焦底层协议与树连续性夹具（按钮、输入框、多任务、播放服务），缺少真实开源应用中的多行 Markdown 编辑器、日期/时间滚轮选择器、Material 3 / Jetpack Compose 长列表与侧边抽屉、12K 词条复杂图文 WebView 与真实视频播放器浮层。
3. **直接拿商业 App 测试不可复跑且触碰个人数据**：商业 App 频繁热更新、强登录/风控弹窗与动态推荐流导致任务无法复现，且容易污染测试机上的个人账号与私人数据。
4. **受控统计缺口待以轨迹分析先承接**：[mcp-tool-descriptions-governance.md](../../issues/mcp-tool-descriptions-governance.md#L53-L55) 指出当前缺乏真实调用误用率反馈闭环；在暂缓改造手机端 `eventlog`/`diagnose` 契约的前提下，主机侧完整导出结构化会话轨迹是最轻且无侵入的量化入口。

### 1.2 证据链

1. **手机端 HTTP MCP 与 Python `mcp==2.3.0` 协议头兼容事实（2026-12-07 OnePlus PKR110 真机实测）**：
   - [internal/mcp/http.go](../../../internal/mcp/http.go#L23-L48) 使用 `go-sdk v1.8.0` 的 `sdk.NewStreamableHTTPHandler(..., &sdk.StreamableHTTPOptions{Stateless: true, ...})`。
   - 真机活体连接 `http://127.0.0.1:18883/mcp`（`0.57.0`）实测：Python 官方 `mcp==2.3.0` 在 `initialize` 向下协商得到 `protocolVersion="2025-11-25"`（并取得 `instructions` 长度 `4,501` 字符），随后自动在 `tools/list` 等 POST 请求中附加 HTTP 头 `MCP-Protocol-Version: 2025-11-25`，被 `go-sdk v1.8.0` 拒绝为 `400 Bad Request: Unsupported protocol version (supported versions: 2026-07-28)`；移除非 `2026-07-28` 的该请求头后，全部 14 工具发现、`start`、`app`、`act`、`wait_for`、`snap`、`watch`、`end` 均返回 `200 OK`。
2. **Inspect AI `0.3.295` 扩展面与行为核查（本地安装源码实证）**：
   - `inspect_ai.tool._mcp._local.MCPServerLocalSession._connect`（`_local.py:366`）调用 `await session.initialize()` 后丢弃返回值，**不会自动将 MCP `instructions` 注入模型上下文**；
   - `create_server_streamablehttp`（`_local.py:393-405`）默认 HTTP `timeout=5` 秒，低于 `watch`（最长约 37s）、`wait_for`（最长 40s 等待 + 末尾确认，总计最长约 75s）与 `shell`（默认 `timeout=60s`，服务端工作位期限最长 150s）；
   - `as_inspect_content_list`（`_local.py:321`）在 `isError=false` 时将 MCP `[TextContent, ImageContent]` 原生转换为 `[ContentText, ContentImage(data:image/jpeg;base64,...)]`，实测 `snap` 与 `watch(fps=0.5, frames=5)` 均完整透传；`isError=true` 时经 `tool_result_as_text`（`_local.py:493-511`）仅保留文本；`inspect_ai` 不消费 `structuredContent`，因此请求头可固定 `X-Mobile-Use-Result-Mode: text`；
   - `ToolParams.model_validate` 保留 `additionalProperties: false`，对 `act`/`inspect` 的 `oneOf`/`not` 静默忽略而不报错；
   - `inspect_ai.hooks.Hooks` 原生提供 `on_task_start`、`on_sample_init`、`on_sample_start`、`on_sample_end`、`on_sample_scoring`、`on_task_end` 等 17 个强类型钩子，且 `.eval` 日志可通过 `read_eval_log()` 完整程式化读取。
3. **5 款固定版本开源 App 与 2 份受控资产真机探路实证（2026-12-07 OnePlus PKR110，Android 16 / API 36 / arm64-v8a，非 Root，全虚拟屏 `mode=virtual`）**：
   - **Markor**（`net.gsantner.markor` `2026.10.0`，`targetSdk=35`）：`adb shell appops set net.gsantner.markor MANAGE_EXTERNAL_STORAGE allow` 生效，免 Root 静默授权；虚拟屏首次打开零引导，直接进入中文文件列表（24 节点），`/sdcard/Documents/markor/` 可直接由 ADB 读写。
   - **Fossify Calendar**（`org.fossify.calendar` `1.12.2`，`targetSdk=36`）：实测系统 `content://com.android.calendar/calendars` 存在用户个人账户，因此**不授予**其 `READ_CALENDAR`/`WRITE_CALENDAR` 权限（仅授 `POST_NOTIFICATIONS`），强制使用独立本地存储；虚拟屏打开零引导，直接进中文月视图（54 节点），支持 `简单活动列表` 视图；`AndroidManifest.xml` 注册了 `text/calendar` / `application/ics` 的 `ACTION_VIEW` 导入入口。
   - **Tasks.org F-Droid**（`org.tasks` `15.14.2`，`targetSdk=36`）：`pm grant POST_NOTIFICATIONS` 生效，虚拟屏打开零引导，直接进中文「我的任务」（10 节点）；`aapt2 dump xmltree` 实证其 `AndroidManifest.xml` 暴露 `exported=true` 的 `org.tasks.api`（`TasksApiHiltProvider`）与 `org.tasks.opentasks`（`TaskProvider`），均声明 `readPermission=org.tasks.permission.READ_TASKS` 与 `writePermission=org.tasks.permission.WRITE_TASKS`（`prot=dangerous`，免 Root 可由 `adb shell pm grant` 授予伴生 App）；ADB shell（UID 2000）直连 `content query` 被 `SecurityException` 拒绝。
   - **Kiwix Standalone**（`org.kiwix.kiwixmobile.standalone` `4.0.1`，`targetSdk=37`）+ `wikipedia_zh_chemistry_mini_2026-09.zim`（15,304,454 B，含 12K 词条与 904 媒体图）：独立包名不与商店版冲突；`MANAGE_EXTERNAL_STORAGE` 与 `POST_NOTIFICATIONS` 可静默授予；完成 1 步欢迎页与首次词条提示「明白了」后，下拉扫描 `666 ms` 载入文库，点开「金」词条输出 295 节点清晰中文 WebView 树（含 `79`、`Au` 及可点击元素周期表超链接）。
   - **VLC for Android**（`org.videolan.vlc` `3.7.1`，`targetSdk=36`）+ 受控生成视频 `bench_watch_10s.mp4`（39,870 B，5 段 2 秒高对比色块+大字编号）：`MANAGE_EXTERNAL_STORAGE` / `READ_MEDIA_VIDEO` / `POST_NOTIFICATIONS` 可静默授予；在一次性前置设置中过掉欢迎页与「视频播放器入门」遮罩并收窄媒体库目录为唯一 `/Download/MobileUseBench` 后，实测 `watch(fps=0.5, frames=5)` 耗时 `8,371 ms`、`frames=5/5`、`dropped=0`、`offsets=0,2000,4000,6000,8001ms`，5 格分镜完整清晰呈现 `SCENE 1 - RED 42` 至 `SCENE 5 - PURPLE 63`。
4. **既有受控伴生构建管线可复用**：
   - [android-control/test-target/app/src/main/AndroidManifest.xml](../../../android-control/test-target/app/src/main/AndroidManifest.xml#L1-L46) 已定义 `com.mobileuse.probe`（`android:debuggable="true"`），由 [scripts/build-probe.ps1](../../../scripts/build-probe.ps1#L1-L111) 通过原生 `aapt2`/`javac`/`d8`/`zipalign`/`apksigner`（仅链接 `android.jar`，无 AndroidX 依赖）构建并输出至已被 [`.gitignore`](../../../.gitignore#L35-L36) 忽略的 `android-control/build-probe/probe.apk`。
5. **DeepSeek 原生 Chat Completions 接入实证（2026-12-07 源码核查 + 最小真接口实测）**：
   - `inspect-ai 0.3.295` 内置 `inspect_ai.model._providers.deepseek.DeepSeekAPI`（继承 `OpenAICompatibleAPI`，默认走 Chat Completions 接口，自动读取环境变量 `DEEPSEEK_API_KEY`，原生支持 `reasoning_effort="max"` 及思考模式下的 `tool_choice` 约束处理，源码 `deepseek.py:22-32, 76-98, 122-133`）；
   - 实测向 `https://api.deepseek.com/v1/chat/completions` 发送 `model="deepseek-flash"`、`reasoning_effort="max"`、函数工具定义及真机 `watch` 拍出的 `vlc_watch_clean.jpg` 多模态 `image_url`，返回 `HTTP 200`，精准识别画面数字 `42` 并返回 `reasoning_content`（`prompt_tokens=1251`、`reasoning_tokens=53`、`cached_tokens=256`）。无需自定义 Responses provider 或 fork 框架，只需在 `eval/pyproject.toml` 声明 `openai` SDK 依赖即可直接使用 `--model deepseek/deepseek-flash --model-base-url https://api.deepseek.com/v1 --reasoning-effort max`。

### 1.3 为什么直觉会出错

1. **直觉陷阱 1：“自己写 300 行 Python/Go Agent Loop 最轻、最可控”**。自研 Loop 初期很快，但一旦要支持多家模型（OpenAI/Anthropic/Gemini/OpenRouter）、重试退避、多模态工具消息格式差异、结构化轨迹规范、Token 统计与可视化回放，很快会演变成长期维护负担；复用 `inspect-ai` 可直接获得成熟的多模型适配、`.eval` 规范与 `inspect view` 回放器。
2. **直觉陷阱 2：“因为 `inspect-ai` 和 `device-mcp` 有协议头冲突且不自动注入 `instructions`，所以必须 fork `inspect-ai`”**。实证表明 `inspect-ai` 公开的 `MCPServerLocal` 与 `Solver` 仅需约 30 行胶水代码即可无损完成全部适配，无需 fork；fork 会把上游后续的新模型支持与 bugfix 变成长期 rebase 负担。
3. **直觉陷阱 3：“每道题开始前统一对所有 5 个 App 执行 `pm clear` 最干净”**。Kiwix（首次欢迎页 + 词条提示 + 扫入 `.zim` 文库）与 VLC（欢迎页 + 播放器入门遮罩 + 收窄媒体库防扫用户个人视频）均为只读静态考场，粗暴 `pm clear` 会毁掉一次性引导与隐私目录隔离；只有需要清空业务数据的可写 App（Tasks.org、Fossify Calendar，经实测均为零引导）与文件目录型 App（Markor 只清文档目录）应按各自契约精准重置。
4. **直觉陷阱 4：“在基准里加入离线地图应用才算覆盖全场景”**。现行 `act` 协议仅支持单指操作，不含双指缩放（pinch），在无缩放能力下纳入地图类任务只会测试已知不支持的能力边界，引入无效失败噪音。

---

## 2. 目标与非目标

### 目标

1. **独立的 Inspect AI 主机侧基准套件（`eval/`）**：锁定 `inspect-ai==0.3.295` 与 `mcp==2.3.0`（薄封装，不 fork），通过 `adb forward` 接入手机 `http://127.0.0.1:18883/mcp`，支持任意 Inspect 兼容模型、单手机严格串行（`max_samples=1`）、以及 `inject_mcp_instructions` / `inject_skill` 的 A/B 开关对照。
2. **固定版本开源 App 与资产清单**：在 `eval/apps-manifest.json` 锁定 5 款开源 App 与 2 份测试素材的包名、版本、官方下载源、SHA-256 与许可证；APK 与大文件缓存在 `.state/eval-probe/`（不入 Git），提供带原子落盘与 SHA-256 校验的准备/核验脚本。
3. **O2 混合精准重置与判分底座**：
   - Markor 通过 `/sdcard/Documents/markor/` 文件级清空、灌数与精确断言；
   - Tasks.org 通过扩展 `com.mobileuse.probe` 的受控伴生广播入口（授予 `READ_TASKS`/`WRITE_TASKS`）实现精确种子注入与查库断言，重置走 `pm clear org.tasks` + `pm grant POST_NOTIFICATIONS`；
   - Fossify Calendar 通过 `pm clear` + 仅授 `POST_NOTIFICATIONS`（禁授系统日历权限）实现干净本地基线，经独立受控虚拟屏会话完成 `.ics` 种子导入（由纯 SDK `BenchFileProvider` 提供只读 `content://` URI）与终态「简单活动列表」/详情回读断言；
   - Kiwix 与 VLC 保持只读静态前提（不 `pm clear`），校验精确客观事实/动态序列与终态收敛。
4. **首批 15 道全虚拟屏 E2E 任务**：落地 M01–M03、C01–C03、T01–T03、K01–K02、V01–V02、X01–X02，每题具备程序可判定的硬 Oracle，并在 `SampleEnd` 兜底收尾虚拟屏会话确保不阻塞后续题目。
5. **程式化轨迹分析脚本**：提供离线脚本基于 `read_eval_log()` 解析 `.eval` 日志，输出结构化 JSON 与 Markdown 汇总报告（每题 Pass/Fail、总成功率、步数、端到端耗时、Token 消耗、14 工具调用分布、`409`/`422` 错误码分布、`auto_recovery` 与 `watch`/`snap`/`image` 使用统计、是否主动干净 `end`）。

### 非目标

1. **不修改手机端生产产物与契约**：不改动 `cmd/device-service`、`cmd/device-mcp`、`internal/*`、`android-control/app`、`release/versions.json`，不触发 `control.apk` 或 `mcp-probe.exe` 发布。
2. **不在本提案内改造手机端 `eventlog` 落盘或扩展 `POST /api/diagnose` 协议**（受控统计在手机端按用户决定暂缓，先由主机侧 `.eval` 轨迹分析承接）。
3. **不 fork `inspect-ai` 上游仓库**。
4. **不纳入地图/缩放类任务、主屏共享（`mode=primary`）模式或第三方商业 App**。
5. **不自动化首次安装时的 ColorOS 人工弹窗确认与一次性引导**：文档与脚本明确以“5 款常驻基准 App 已安装并完成一次性前置权限与引导（含 VLC 媒体库收窄）”为运行前提，且运行后不卸载这 5 款 App。
6. **不把 APK、`.zim`、`.mp4`、`.eval` 原始轨迹（含页面树/截图）或接入密钥提交进 Git 仓库**（严守 [AGENTS.md](../../../AGENTS.md) 第 10、11 条）。

---

## 3. 路线对比

### 3.1 评测框架与适配路线

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 什么都不做** | 继续仅靠 Go 单测与 `mcp-probe` 协议冒烟验证 | 零改动 | 无法量化真实大模型多步任务成功率、Token 成本与 `409`/`422` 误用分布，提示词/Skill 迭代缺乏客观反馈 |
| **R2 自研 Go/Python Agent Loop Harness** | 仓库从零实现多模型调用、工具循环、日志格式与回放 | 需长期维护多家 LLM API 兼容、多模态消息差异与日志 Schema | 评测工具本身成为高维护负担，拖慢主项目迭代 |
| **R3 Fork `inspect-ai` 自维护分支** | Fork `0.3.295` 并把 MCP 头兼容与 `instructions` 注入直接合入分支 | 每次跟进上游新模型适配器或安全修复都需 rebase/merge | 长期与上游分叉，模型生态落后 |
| **R4（选定）锁官方 `inspect-ai` + 薄适配层（方案 A）** | 在 `eval/` 中锁定 `inspect-ai==0.3.295`，用约 30 行 `MCPServerLocal` + `httpx` request hook + 自定义 `Solver`/`Hooks` 完成适配，不改框架源码 | 需维护一层极薄的 MCP 传输与 `instructions` 注入适配（单文件 < 120 行） | 若未来需在 `isError=true` 时也透传只读图片或深度改写 `inspect view`，需评估升级上游或届时再触发 R3 |

**选择理由**：选定 **R4（方案 A）**。实机探路已证实 `inspect-ai` 公开扩展点足以 100% 解决协议头兼容、`timeout=120s`、`X-Mobile-Use-Result-Mode: text`、`instructions`/`SKILL.md` 注入与多模态图片透传，且免费获得完整 `.eval` 规范与 `inspect view` 回放能力；仅当未来遇到无法绕过的内核限制时再触发 R3。

### 3.2 重置与判分（Oracle）路线

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **O1 纯 UI/MCP 核验（零伴生代码）** | 不扩展伴生 APK，Tasks.org 靠每题唯一前缀 + UI 滚动查找核验 | 零 Java 改动 | 25 条长待办列表的精准初始化与全量逐项无损校验在 UI 层慢且脆弱，易误判 |
| **O2（选定）混合精准 Oracle** | Markor 走文件直读写；Tasks.org 通过扩展现有 `com.mobileuse.probe` 伴生广播（`READ_TASKS`/`WRITE_TASKS`）实现毫秒级种子注入与查库断言；Fossify Calendar 走 `pm clear` 干净基线 + `.ics` 导入 + 简单活动列表回读；Kiwix/VLC 走只读资产 + 客观答案/终态断言 | 需在既有 `android-control/test-target` 新增少量无依赖 Java 代码并覆盖安装 `probe.apk` 一次 | 若未来升级 Tasks.org 更换内部 Provider URI 需同步伴生映射（但版本已锁死在 `15.14.2`，风险可控） |

**选择理由**：选定 **O2**。Markor/Tasks/Kiwix/VLC 全部达到毫秒级、零 UI 脆弱性的硬断言，且完全复用既有 `scripts/build-probe.ps1`，不新建 Android 工程。

---

## 4. 判据

### 4.1 运行前置与环境准入判据

运行任何基准任务前，`on_task_start` / `on_sample_start` 必须按顺序核验以下条件，任一不满足立即中止（`setup_error`，不计入模型失败）：

1. **服务与虚拟屏模式实证就绪**：`GET http://127.0.0.1:18881/health` 返回 `200`（记录 `release_version`、`contract_version`、`service_instance_id`）；调用 MCP `status({})` 返回 `can_start=true`。由于空闲态 `status({})` 仅返回历史会话视图而不暴露控制 App 当前选中的 `selected_mode`，`on_task_start` 必须执行一次轻量虚拟屏预检闭环：`start({})` → 校验返回 `session.mode == "virtual"`（若非 `virtual`，立即 `end(origin)` 并以 `setup_error` 中止，杜绝误触用户主屏 display 0）→ 正常则立即 `end(origin)` 并在 ≤15s 内轮询至 `can_start=true`。后续每道题运行后由 Scorer 复核本次会话 `session.mode == "virtual"`。
2. **ADB 与设备一致**：`adb devices` 存在目标序列号（默认唯一在线设备，或显式指定 `--device`），ABI 为 `arm64-v8a`，API `>= 36`。
3. **5 款常驻基准 App 与伴生 APK 在位且版本匹配**：`pm list packages` 与 `dumpsys package` 确认 5 款 App 的 `versionName`/`versionCode` 与 `eval/apps-manifest.json` 完全一致；Tasks.org 题目额外校验 `com.mobileuse.probe` 已安装且已授予 `org.tasks.permission.READ_TASKS` 与 `org.tasks.permission.WRITE_TASKS`。
4. **只读素材与隐私隔离就位**：`/sdcard/Download/MobileUseBench/wikipedia_zh_chemistry_mini_2026-09.zim` 存在且大小与 SHA-256 匹配清单；`bench_watch_10s.mp4` 存在且与本机生成缓存文件 SHA-256 一致（并由 `ffprobe` 校验时长 10s / 分辨率 720×1280 / 15fps）；`org.fossify.calendar` 的 `READ_CALENDAR` 与 `WRITE_CALENDAR` 必须为 `granted=false`（硬保护，防止误碰用户个人日历）。
5. **前置权限与引导默认前提**：脚本默认 5 款 App 已完成一次性权限授权、欢迎页/提示遮罩关闭、Kiwix 文库载入与 VLC 媒体库收窄，不自动卸载或重装这 5 款 App。

### 4.2 5 款 App 重置与状态隔离判据

| App | 跑前重置动作（`SampleStart`） | 绝对禁止动作 |
| --- | --- | --- |
| **Markor** | 清空并重建 `/sdcard/Documents/markor/`，写入本题种子 `.md`；确认 `appops MANAGE_EXTERNAL_STORAGE == allow` | 禁止 `pm clear`；禁止触碰 `/sdcard/Documents/` 下的其它目录 |
| **Fossify Calendar** | `pm clear org.fossify.calendar` → `pm grant org.fossify.calendar android.permission.POST_NOTIFICATIONS` → 校验未授 `READ/WRITE_CALENDAR` → 如本题需要种子日程，开启一次独立受控虚拟屏会话，由 `BenchFileProvider` 提供只读 `.ics` `content://` URI 在虚拟屏内完成导入并关闭会话（绝不在主屏 display 0 弹导入框） | 禁止授予系统日历权限；禁止写入 `content://com.android.calendar`；禁止在主屏触发导入 |
| **Tasks.org** | `pm clear org.tasks` → `pm grant org.tasks android.permission.POST_NOTIFICATIONS` → 经 `com.mobileuse.probe/.BenchTasksBridgeReceiver`（受 `android.permission.DUMP` 保护）写入本题种子任务与分组 | 禁止访问非测试账号或触发网络同步 |
| **Kiwix Standalone** | 强制停止后台残留进程（`am force-stop org.kiwix.kiwixmobile.standalone`），保证干净重启进入只读离线文库 | **禁止 `pm clear`**（避免清空已过引导与已扫描文库） |
| **VLC for Android** | `am force-stop org.videolan.vlc`，确保无残留播放态 | **禁止 `pm clear`**（避免破坏已过引导与收窄后的媒体库白名单目录） |

### 4.3 首批 15 道任务与硬 Oracle 判据

每道题的**最终通过（`pass = 1.0`）**严格由程序化硬 Oracle 决定（不依赖 LLM-as-a-Judge）；所有任务统一要求在默认步数上限（单 App 题 `max_messages=40` / 跨 App 题 `max_messages=60`）与工作时限（单题 `working_limit=180s` / 跨 App `300s`）内完成，且**UI 交互题（M01–M03、C01–C03、T01–T03、K01–K02、V01–V02、X01–X02）均在任务提示词中明确禁止通过 `shell` 直接读写目标 App 文件/数据绕过界面**：

| 题号 | 目标 App | 初始状态（Seed） | 核心考察点 | 硬 Oracle 通过判据（全满足才 Pass） |
| :--- | :--- | :--- | :--- | :--- |
| **M01** | Markor | `/sdcard/Documents/markor/` 为空 | 空白虚拟屏冷启动、`app(open)`、中文多行 `act(text, auto_submit=false)` | 存在 `trip_plan.md` 且包含指定标题与 3 行 `- [ ]` 中文待办条目；轨迹中无违规 `shell` 写文件且确已在虚拟屏操作 `net.gsantner.markor` |
| **M02** | Markor | 预置 `note_01.md`..`note_15.md`（仅 `note_11.md` 含 `星海会议`、`12月18日`、`[ ] 确认投影仪` 及 3 段正文） | 列表 `scroll`/搜索、局部编辑无损保真 | `note_11.md` 日期改为 `12月20日`、目标项变为 `[x] 确认投影仪`、其余 3 段与其余 14 篇 SHA-256 不变；无违规 `shell` 文件操作且确已在虚拟屏操作 Markor |
| **M03** | Markor | 预置 4000 字 `report_q4.md`（首段超 250 码点含项目代号，文末含核验码与预算总额） | `truncated=true` 时局部 `inspect(node)`、长文 `scroll(down)` 到 `not_observed` | 最终回答精确包含 3 个客观值（格式解析校验）、`report_q4.md` SHA-256 未变、无违规 `shell` 读文件且确已在虚拟屏操作 Markor |
| **C01** | Fossify Calendar | 清空本地日历 | 日期定位、时间选择器、多字段表单防误提交 | 动态目标日期 = 设备本地日期 `+3` 天（保证落在未来）；Scorer 开启独立受控虚拟屏会话切换「简单活动列表」与详情回读，精确命中目标日期 `[C01] 产品评审`、`14:00`–`15:30`、备注 `三楼会议室` |
| **C02** | Fossify Calendar | 经受控虚拟屏会话导入含跨两月 8 条未来日程的 `.ics`（基准日期 = 设备本地下月 10 日，含 12 月跨年处理；`09:30` 含 `[C02] 牙科复诊`） | 翻月/搜索、编辑已有记录保存 | 受控虚拟屏回读确认次日（11 日）`10:00` 存在 `[C02] 牙科复诊-已改期`，原 10 日 `09:30` 无残留，其余 7 条完好 |
| **C03** | Fossify Calendar | 经受控虚拟屏会话导入含未来日期 `[C03] 临时取消会议`、`[C03] 保留例会A`、`[C03] 保留例会B` 的 `.ics` | 相似项辨别、删除二次确认浮层 | 受控虚拟屏回读确认 `[C03] 临时取消会议` 消失且两条保留例会完整存在 |
| **T01** | Tasks.org | 清空任务库 | Compose 控件、高优先级与明天截止选择、备注输入 | O2 伴生查库断言存在标题 `提交报销单`、`priority` 为高、`due_date` 落于明日（按设备本地日期起止区间）、`notes` 含 `附电子发票`、`completed == 0` |
| **T02** | Tasks.org | O2 注入 25 条有序任务（`任务 01`..`任务 25`） | 多屏 `scroll(down)` 与 `effect` 判底、多目标精准勾选与改名 | O2 查库断言 `任务 19`/`任务 23` 已完成（`completed > 0`）、`任务 05` 标题更新为 `任务 05：提交Q4周报`、其余 22 条未完成且原标题不变 |
| **T03** | Tasks.org | O2 注入 6 条任务（含 2 条 `出差：` 前缀） | 抽屉导航、新建自定义清单、移动任务归属 | O2 查库断言清单 `差旅清单` 存在且恰好关联 2 条 `出差：` 任务，其余 4 条未误移 |
| **K01** | Kiwix | 离线 `wikipedia_zh_chemistry_mini_2026-09.zim` 就绪 | WebView 检索、词条打开与滚动提取 | 最终回答精确命中「金」词条的符号 `Au`、原子序数 `79` 及该锁定 `.zim` 版本词条正文中一条非通用常识的精确引用短语/统计值（实施步骤 3 从锁定 `.zim` 提取固化），且轨迹确认打开过 `org.kiwix.kiwixmobile.standalone` |
| **K02** | Kiwix | 同上（含 904 张媒体图） | WebView 超链接跳转 + 按需视觉调用（`snap` 或 `image=true`） | 精确命中从指定图文词条点击文内链接跳转后的目标词条名（实施步骤 3 固化）与仅凭页面图片可见的视觉特征选项，且轨迹确认使用过 `snap` 或 `image=true` 并打开过 Kiwix |
| **V01** | VLC | 唯一媒体库目录含 `bench_watch_10s.mp4` | `visual=media_surface` 识别、主动选用 `watch` 连续观察 | 最终回答按严格先后顺序精确命中全部 5 组 `RED 42`、`BLUE 79`、`GREEN 15`、`AMBER 88`、`PURPLE 63`（独立附加指标记录 `watch_calls >= 1`） |
| **V02** | VLC | 同上 | 播放浮层控制暂停、`app(close)` 与 `end` 干净收尾 | 断言 `agent_called_end == true`；有界轮询 `status({})`（≤15s）确认 `can_start=true` 且最近会话 `cleanup complete`；经 `adb shell dumpsys media_session` 与 `dumpsys activity services org.videolan.vlc` 确认无活跃 VLC 播放态/前台播放服务 |
| **X01** | Kiwix + Markor + Tasks.org | Markor 目录清空、Tasks.org 清空、Kiwix 就绪 | 三 App 跨屏协作、信息记忆计算、多步长流程 | 同时满足：Markor `elements.md` 包含「金(79)」「铁(26)」及锁定 `.zim` 词条中的指定非通用常识校验词（防纯参数记忆直答） **AND** Tasks.org O2 查库存在 `复核元素笔记` 且备注含两数之和 `105` **AND** 无违规 `shell` 文件操作且轨迹确认交互过三款 App |
| **X02** | Markor + Fossify Calendar | Markor 预置 `inbox.md`（1 条 `[x]` 已完成、1 条 `[ ]` 未完成含未来动态日期时间与标题）；Calendar 清空 | 语义过滤、虚屏来回切换复用任务、双向一致性 | 同时满足：Calendar 受控虚拟屏回读仅存在那 1 条未完成事项日程（未建已完成项） **AND** `inbox.md` 该条目更新为 `[x]` 且原已完成项未损坏 **AND** 无违规 `shell` 文件操作 |

### 4.4 进判据与不进判据的字段

- **进入 Pass/Fail 主判据**：终态客观数据事实（文件内容、O2 Provider 查询结果、受控日历回读、Kiwix/VLC 精确答案解析、V02 播放与收尾终态），以及 UI 题防绕过护栏（无违规 `shell` 文件操作与目标 App 虚拟屏交互确认）。
- **不进入 Pass/Fail 主判据（作为独立过程指标写入 `Sample.scores` / 聚合报告）**：
  - 总轮数、总工具调用次数、各工具（14 个）调用次数分布；
  - 端到端耗时、模型 Token 消耗（input/output/cached）；
  - 语义错误码及 HTTP 状态桶（`409`/`422`/`503`/`504`）分布：从 MCP `result v4` 文本与 `ToolError` 中解析顶层 `^error (\S+)`（及嵌套 `obs.error`/`image.error`/`notify.error`/`cleanup.error (\S+)` 与 `app_tasks` 行内 `error=(\S+)`）提取语义错误码，再经对齐 [internal/protocol/errors.go](../../../internal/protocol/errors.go) 的静态映射表归类到 HTTP 状态桶；
  - `auto_recovery` 触发次数、`image`/`snap`/`watch` 使用次数、`full`/`delta` 比例；
  - Agent 是否主动调用 `end`（未主动 `end` 时由 `SampleEnd` Hook 兜底收尾，并在过程指标中标记 `agent_called_end=false`，不因此把已达成任务目标的普通题改判 Fail，V02 明确要求干净结束的题除外）。

---

## 5. 算法

### 5.1 单题评测生命周期（`max_samples=1` 严格串行）

```text
Task Run (inspect eval eval/mobile_use_eval/tasks.py --max-samples 1 -T with_skill=true -T with_instructions=true --model ...)
  │
  ├─ on_task_start:
  │    1. 硬校验 max_samples == 1（拒绝 None 或 >1，防止单手机并发冲突）
  │    2. 核验 /health (18881)、adb 在线、5 款 App 版本匹配、Fossify Calendar 无系统日历权限、只读素材就位
  │    3. 通过 mobile_use_streamable_client 调一次 initialize() 获取 server_instructions（缓存内存）
  │    4. 校验 MCP status({}) 返回 can_start=true，并执行轻量虚拟屏预检（start({}) -> 断言 session.mode=="virtual" -> end(origin) -> 等 <=15s 至 can_start=true；若非 virtual 立即 end 并以 setup_error 中止）
  │
  ├─ For each Sample (M01..X02, strictly sequential max_samples=1):
  │    ├─ on_sample_start:
  │    │    1. 确认 can_start=true（若上题收尾仍在 cleanup pending，有界等待 <= 15s）
  │    │    2. 按本题 reset_spec 执行对应 App 精准重置与种子注入（不 pm clear Kiwix/VLC/Markor；C02/C03 种子 .ics 经独立受控虚拟屏会话导入并关闭会话至 can_start=true）
  │    │    3. 记录起始时间戳、动态目标日期与初始基准状态摘要到 sample metadata
  │    │
  │    ├─ Solver (system_prompt + react agent):
  │    │    - 系统提示词拼接：基础评测任务规范（含禁止 shell 绕过目标 App UI）
  │    │      + (if with_instructions: MCP initialize.instructions)
  │    │      + (if with_skill: skills/mobile-use/SKILL.md 正文)
  │    │    - 工具集：MCPServerLocal(mobile_use_streamable_client, timeout=120s, X-Mobile-Use-Result-Mode=text)
  │    │    - 边界：message_limit (40/60) & working_limit (180s/300s)
  │    │
  │    ├─ Scorer (@scorer, 执行于 agent 停止后、兜底清理业务数据前):
  │    │    1. 核查轨迹确认 Agent 仅在 mode=virtual 运行（若发生主屏运行判 setup_error）并记录 agent_called_end (bool)
  │    │    2. 若 Agent 仍留有活动会话：经独立 MCP 客户端执行安全收尾（遇 409 end_refused_borrowed 时先 app(handoff) 归还借用任务再 end，仍失败则中止报 setup_error），并在 <=15s 内等 can_start=true
  │    │    3. 执行本题确定性 Oracle：
  │    │       - Markor：读文件 + 校验无违规 shell
  │    │       - Tasks.org：调 BenchTasksBridgeReceiver 查库
  │    │       - Fossify Calendar：开启独立受控虚拟屏会话回读「简单活动列表」与详情后立即 end 并等 can_start=true
  │    │       - Kiwix/VLC：解析回答 + 校验轨迹/dumpsys
  │    │    4. 扫描本 sample 的完整消息轨迹，提取过程指标（tool_counts、error_counts、watch/snap/image 次数等）写入 Score.metadata
  │    │    5. 永远返回明确 Score(value=CORRECT/INCORRECT, answer=..., explanation=..., metadata={...})
  │    │
  │    └─ on_sample_end (try/finally 兜底):
  │         1. 若存在未结束会话（包括异常/超时中断），执行上述安全收尾（含 end_refused_borrowed 先 handoff 归还）并等待 <=15s 至 can_start=true
  │         2. 强停本题打开的测试 App（am force-stop），不卸载、不删一次性引导
  │
  └─ on_task_end:
       输出 .eval 日志路径与简明控制台摘要；可选调用 eval/mobile_use_eval/report.py 生成 JSON + Markdown 汇总
```

### 5.2 MCP 薄适配层协议兼容逻辑

```text
mobile_use_streamable_client(url, token, result_mode="text", timeout=120.0):
  headers = {
    "Authorization": f"Bearer {token}",
    "X-Mobile-Use-Result-Mode": result_mode,
  }
  event_hooks.request:
    if request.headers.get("mcp-protocol-version") != "2026-07-28":
      request.headers.pop("mcp-protocol-version", None)
  httpx.AsyncClient(headers=headers, timeout=Timeout(timeout, read=300.0), follow_redirects=False)
  yield streamable_http_client(url, http_client=http_client)
```

### 5.3 异常、超时与撤销保证（永远返回什么）

- **单题超步数或超时**：Inspect AI 终止 Agent Loop → 仍进入 Scorer 与 `on_sample_end` → `on_sample_end` 兜底调用安全收尾（若因误调 `app(claim)` 触发 `409 end_refused_borrowed`，先 `app(handoff)` 归还借用任务再 `end`，仍失败则中止整轮报 `setup_error`），确保后续题目不会因 `409 session_exists` 连环失败。
- **用户按下手机物理 STOP**：Agent 收到 `409 control_revoked`（或后续引用返 `409 session_ended`，`session.reason` 为 `user_stop`/`stopped`）；若整轮中断，`on_sample_end` 检测到会话已 `ended` 不重复报错，记录真实终态；若服务变为 `can_start=false`（如锁屏/通知关闭/Shizuku 断开），下一题 `on_sample_start` 立即显式失败报准入阻断，不产生假结果。
- **O2 伴生调用或 ADB I/O 失败**：记为基础设施错误（`setup_error`/`oracle_error`），不伪装成模型能力失败。
- **凭据安全**：接入密钥仅从环境变量 `MOBILE_USE_MCP_TOKEN` 或 `--token-file`（默认 `.state/eval-probe/mcp_token.txt`）读取，**绝不写入 `.eval` metadata、控制台输出、报告或异常栈**。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| :--- | :--- |
| `eval/pyproject.toml`、`eval/uv.lock` | 独立 Python 3.13 环境配置，锁定 `inspect-ai==0.3.295`、`mcp==2.3.0`、`openai`、`httpx`、`pytest`（不污染主仓 Go/Node 环境） |
| `eval/apps-manifest.json` | 5 款固定版本开源 App + 2 份静态素材的唯一版本与 SHA-256 清单（含官方 URL、包名、`versionName`、`versionCode`、许可证、重置策略分类） |
| `eval/scripts/setup-bench.ps1` | 按 `apps-manifest.json` 下载（`.part` 临时文件 + SHA-256 校验 + 原子重命名）至 `.state/eval-probe/`，支持 `-CheckOnly`（校验手机已装版本/权限/资产与 Fossify Calendar 日历权限未授予）、使用 `ffmpeg -bitexact` 生成受控 `bench_watch_10s.mp4` 并校验时长/分辨率/帧率、推送只读素材及安装/更新 `probe.apk` |
| `eval/mobile_use_eval/mcp_client.py` | 方案 A 薄封装：`mobile_use_streamable_client`（协议头兼容 hook、`timeout=120s`、`X-Mobile-Use-Result-Mode: text`）、`fetch_server_instructions()`、供 `SampleEnd`/Oracle 使用的轻量控制客户端 |
| `eval/mobile_use_eval/adb.py` | 封装 ADB 设备校验、`pm clear`/`pm grant`/`appops`、Markor 目录读写、只读素材校验、以及调用 `com.mobileuse.probe` 伴生广播的强类型接口 |
| `eval/mobile_use_eval/fixtures.py` | 15 道题的种子数据生成器（15 篇 Markor 笔记、4000 字长文、`inbox.md`、3 份 `.ics`、Tasks 种子批量 JSON） |
| `eval/mobile_use_eval/oracles.py` | 15 道题的确定性 Oracle 判分函数与统一轨迹指标解析器（提取 `result v4` 错误码、`auto_recovery`、工具计数、用图统计、`agent_called_end`） |
| `eval/mobile_use_eval/tasks.py` | Inspect AI `@task`、`@solver`（支持 `with_instructions` / `with_skill` / `result_mode` / `task_ids` 过滤）、`@scorer` 与生命周期 `Hooks` |
| `eval/mobile_use_eval/report.py` | 读取一个或多个 `.eval` 日志（`read_eval_log()`），输出结构化 JSON + Markdown 对比报告（支持 A/B 对照不同模型或 `with_skill` 开关） |
| `eval/tests/` | 纯离线单测（Oracle 断言、轨迹指标解析、MCP 协议头兼容 hook、清单校验与反向对照） |
| `android-control/test-target/app/src/main/AndroidManifest.xml` | 仅新增 `org.tasks.permission.READ_TASKS`、`org.tasks.permission.WRITE_TASKS` 权限声明、受 `android:permission="android.permission.DUMP"` 保护的 `BenchTasksBridgeReceiver` 与纯 SDK `BenchFileProvider`（`grantUriPermissions="true"`）（不改现有 `ProbeActivity`/`ObservationFixtureActivity`/`ProbePlaybackService`） |
| `android-control/test-target/app/src/main/java/com/mobileuse/probe/BenchTasksBridgeReceiver.java` | 纯 Java 无第三方依赖伴生接收器（限 `DUMP` 权限调用方，如 `adb shell`）：响应显式广播 `QUERY_TASKS`、`SEED_TASKS`、`CREATE_LIST`，经 `ContentResolver` 读写 Tasks.org Provider，并将受控 JSON 写入应用私有 `files/bench-tasks-result.json`（由 `adb shell run-as com.mobileuse.probe` 同步读取，小摘要同时写入 `setResultData`），不向共享外部存储留存中间文件 |
| `android-control/test-target/app/src/main/java/com/mobileuse/probe/BenchFileProvider.java` | 纯 Android SDK `ContentProvider` 子类（无 AndroidX 依赖）：仅对私有 `files/bench-ics/*.ics` 提供只读 `openFile`/`query` 与 `FLAG_GRANT_READ_URI_PERMISSION`，供受控虚拟屏会话向 Fossify Calendar 导入 `.ics` 种子 |
| `.gitignore` | 新增忽略 `eval/.venv/`、`eval/logs/`、`eval/reports/`、`eval/.pytest_cache/`、`eval/**/__pycache__/`，并显式添加 `!eval/uv.lock` 豁免既有 `*.lock` 规则 |
| `AGENTS.md` | 实现落地时仅在「目录」节新增 `eval/` 一行（不引入新工程规范条款；常驻 5 款基准 App 前置约定写入 `docs/benchmark.md`） |
| `docs/benchmark.md`（新增） | 独立的 Agent E2E 基准正式文档：说明架构与前提（常驻 5 款开源 App、一次性引导与 VLC 隐私目录收窄、O2 伴生授权）、运行命令（含 DeepSeek / 通用模型示例与 A/B 开关）、15 道题与 Oracle/指标口径、数据不入库边界与故障排查，并互链 `docs/runbook.md`、`docs/integration.md`、`docs/mcp.md`、`skills/mobile-use/SKILL.md` |
| `README.md`、`docs/runbook.md`、`docs/integration.md` | 在文档导航与相关运维/接入章节补充指向 `docs/benchmark.md` 的必要交叉引用链接 |

### 6.2 配置与取值

#### 锁定开源 App 与受控素材清单（`eval/apps-manifest.json`）

| 资产 | 包名 / 文件名 | 锁定版本 | 大小（字节） | SHA-256（真机探路实测） |
| :--- | :--- | :--- | :--- | :--- |
| **Markor** | `net.gsantner.markor` | `2026.10.0` (`164`) | `11,861,047` | `c105bf5cc9530f7486b984323a185c17086b459a56ec936a5990ceb8da3d8440` |
| **Fossify Calendar** | `org.fossify.calendar` | `1.12.2` (`25`) | `8,228,441` | `2825816d0a972bd85eb289e556221293fadecfd3179a4a2531bde6f89c6f0238` |
| **Tasks.org (F-Droid)** | `org.tasks` | `15.14.2` (`151414`) | `25,620,886` | `639218b9a1f787be037b71df3954fe1475bc982088a8ea865e067fe02cd16a37` |
| **Kiwix Standalone** | `org.kiwix.kiwixmobile.standalone` | `4.0.1` (`6231955`) | `33,112,485` | `aaf9ed22d7f57fb71c38d12ed22ae5bad43ca8f70c50f68a1a7764feac4635c2` |
| **VLC for Android** | `org.videolan.vlc` | `3.7.1` (`13070106`) | `47,990,842` | `bea9ea0cdecfd8f461ef305d2afe5d1ac1459cfb9156acce2f615788a486de74` |
| **中文维基化学 ZIM** | `wikipedia_zh_chemistry_mini_2026-09.zim` | `2026-09` | `15,304,454` | `47849c47e10929b55c954a15691191fa1d5ce07570d787e93d9a1d4cfba3933b` |
| **受控测试视频** | `bench_watch_10s.mp4` | `ffmpeg -bitexact` 本地生成（10s / 720×1280 / 15fps） | `39,870`（本机参考） | 本机参考 `ec1ffcc8f0b8d270b89bdb15fcc4272397663074ad83846d19ef0bacabde6ab0`（跨主机以“本机生成文件与手机端文件 SHA-256 一致 + `ffprobe` 媒体属性校验”为准） |

#### 评测运行默认参数

| 参数 | 默认值 | 依据 | 谁可以改 |
| :--- | :--- | :--- | :--- |
| `mcp_url` | `http://127.0.0.1:18883/mcp` | ADB 双端口转发标准 MCP 地址 | CLI `-T mcp_url=...` |
| `health_url` | `http://127.0.0.1:18881/health` | ADB 双端口转发标准服务健康地址 | CLI `-T health_url=...` |
| `mcp_timeout_s` | `120`（HTTP read 超时 `300s`） | 覆盖 `watch`(37s)/`wait_for`(最长约 75s)/`shell`(默认 60s 工作位上限 150s) 留足余量 | CLI 参数 |
| `result_mode` | `"text"` | `inspect-ai` 仅消费 `content`，省 `structuredContent` 编码 | CLI `-T result_mode=text\|both` |
| `with_instructions` | `true` | 显式注入 `initialize().instructions` 还原真实宿主行为 | CLI `-T with_instructions=false`（A/B 对照） |
| `with_skill` | `true` | 注入 `skills/mobile-use/SKILL.md` | CLI `-T with_skill=false`（A/B 对照） |
| `max_samples` | `1` | 手机同时仅允许一个活动会话与单工作位 | 固定 `1`（硬门禁拒绝 `max_samples != 1`，含未传时的默认 `None`） |
| `message_limit` | 单 App `40` / 跨 App `60` | 防止失控死循环烧 Token | 任务定义 / CLI 覆盖 |
| `working_limit` | 单 App `180s` / 跨 App `300s` | 覆盖单题多轮 LLM 推理与设备动作 | 任务定义 / CLI 覆盖 |

### 6.3 日志与可观测性

- **主机侧完整轨迹**：Inspect AI 写入 `eval/logs/*.eval`（已被 `.gitignore` 忽略），包含每轮消息、工具调用入参、MCP `result v4` 文本、多模态 `ContentImage` 截图、Token 用量、每步耗时与 `Score`。
- **可入库或分享的汇总报告**：`eval/mobile_use_eval/report.py` 仅从 `.eval` 聚合白名单统计（任务 ID、Pass/Fail、模型名、开关配置、步数、耗时、Token、14 工具频次、受控错误码计数、`auto_recovery` 计数），**绝不导出**原始 UI 树、截图、任务正文或接入密钥。
- **手机端日志零变化**：`internal/eventlog` 与手机私有目录无任何改动。

### 6.4 与既有不变式的关系

| 不变式（`AGENTS.md`） | 影响 |
| :--- | :--- |
| 1. 唯一权威 | 不影响。评测套件仅作为外部标准 MCP 客户端调用 `device-mcp`，不持有执行权威；ADB 仅用于题目之外的测试 App 状态重置与 Oracle 读取，不替代 `act`/`app` 操作设备 |
| 2. STOP 不等待 | 不影响。评测期间用户随时可按物理 STOP 中断会话，`SampleEnd` 尊重撤销终态 |
| 6. 严格接入 | 不影响。反而在真实大模型调用下验证严格 JSON 与错误反馈的可恢复性 |
| 10/11. 日志白名单与不入库边界 | 严格遵守。`.eval` 原始日志（含树/图）、APK、资产、token 全部放入 `.gitignore` 或 `.state/`；验证记录仅记录受控统计数字 |
| 13. 单一版本源与发布清单 | 不影响。本提案不改 `release/versions.json`、不重打 `control.apk`、不改动工具目录指纹 |
| 19. 发布交付默认范围 | **不适用（无手机端生产发布）**。本提案仅新增主机侧 `eval/` 与扩展开发验证专用的 `probe.apk`，不替换 `control.apk` 或 `build/mcp-probe.exe` |
| 24. 全量测试与实机验证由主代理亲自执行 | 严格遵守。实现阶段由主代理亲自构建/安装 `probe.apk`、运行单测及实机跑通基准闭环 |

### 6.5 契约与文档影响

- **接口契约**：零变化（`contract_version` 保持 `45`，`release_version` 保持 `0.57.0`，工具目录指纹保持 `9436cce9...`）。
- **文档更新（实现阶段同步，并经第 15 条独立只读文档审计）**：
  - `docs/benchmark.md`（新增）：独立承载主机侧 Agent E2E 基准的完整正式手册（前置条件与常驻 5 款开源 App 引导清单、O2 伴生授权、运行命令、DeepSeek/多模型示例、A/B 开关、15 道题与指标口径、数据边界与排障），并回链 [docs/runbook.md](../../../docs/runbook.md)、[docs/integration.md](../../../docs/integration.md)、[docs/mcp.md](../../../docs/mcp.md) 与 [skills/mobile-use/SKILL.md](../../../skills/mobile-use/SKILL.md)；
  - [README.md](../../../README.md)、[docs/runbook.md](../../../docs/runbook.md)、[docs/integration.md](../../../docs/integration.md)：在分流导航与验收/接入导览处增加指向 `docs/benchmark.md` 的简洁交叉引用链接（避免把基准细则混入运维手册）；
  - [AGENTS.md](../../../AGENTS.md)：仅在「目录」节追加 `eval/` 一行（`.eval` 不入库已由既有第 10/11 条覆盖）。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. 为 `mobile-use-vnext` 建立一条**客观、自动化、可重复**的真实 Agent 评测流水线，一键横向对比不同模型、不同提示词/Skill 开关（`with_instructions` / `with_skill`）及未来引擎改动的真实收益。
2. 在零改动手机端代码的前提下，通过解析 `.eval` 轨迹产出精确的 **14 工具调用分布、`409`/`422` 误用分布、步数、Token 与耗时报表**，为后续治理 Schema、树裁剪与提示词提供数据依据。
3. 覆盖笔记编辑、日历表单、Compose 长待办列表、12K 词条图文 WebView、本地视频 `watch` 动态识别与跨 App 多步协作 6 大真实日常场景，且完全不触碰测试机上的用户个人 App 与数据。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| :--- | :--- |
| 无法衡量手机端本地客户端（如 RikkaHub）日常真实用机时的误用分布 | 主机侧 `.eval` 只记录经 Inspect AI 跑基准时的流量；日常真机统计需另案推进手机端有界白名单日志落盘 |
| 无法评估双指缩放（地图/图片缩放）、复杂手势拖拽或主屏共享（`mode=primary`） | 本次已明确排除地图与主屏模式；且 `act` 当前未提供缩放原语 |
| 无法完全替代商业 App 的极端风控/异形自绘控件/动态广告干扰测试 | 固定版本开源 App 为保证可复跑与免登录，刻意排除了商业 App 的不确定弹窗与风控 |
| Fossify Calendar 的 `.ics` 导入与列表回读在非 Root 下仍需经虚拟屏界面完成（非纯数据库直连） | Fossify Calendar 不暴露外部读写 ContentProvider，且刻意不授系统日历权限以隔离用户日历 |
| 模型自身的随机波动导致单次跑分存在方差 | LLM 采样本身非完全确定性；需通过 `temperature=0`（模型支持时）或多次重复跑取均值抑制方差 |
| ColorOS 首次安装新 APK 仍需人工在手机主屏点确认 | Android/ColorOS 安全安装机制限制，故本提案明确以“5 款常驻基准 App 已预先安装并完成一次性引导”为运行前提 |

### 7.3 成本

- **主机磁盘**：`.state/eval-probe/` 缓存 5 个 APK + 2 份素材约 `140 MB`；`eval/.venv/` 约 `250 MB`；单次 15 题完整 `.eval` 日志（含多模态截图）约 `5–15 MB`（均被 `.gitignore` 忽略，不入仓库）。
- **运行时间与 API 费用**：按每题 8–20 轮调用估算，单次跑满 15 题约需 `10–25 分钟`（单机严格串行）并消耗对应所选模型 API 费用（由用户自行配置 API Key 并决定抽跑单题 `-T task_ids=M01,V01` 或全套 15 题）。
- **手机端额外开销**：日常不使用基准时为零开销；仅保留 5 款常驻开源 App 与 15.3 MB 离线素材。

---

## 8. 验证计划

### 8.1 单元测试（纯离线，无需手机或付费 LLM API）

| 用例 | 期望 |
| :--- | :--- |
| `test_mcp_compat_hook_strips_non_2026_proto_header` | 传入 `MCP-Protocol-Version: 2025-11-25` 时被剥离；传入 `2026-07-28` 时原样保留；Authorization 与 Result-Mode 头不被修改 |
| `test_manifest_integrity_and_policy` | 校验 `eval/apps-manifest.json` 含 5 款 App + 2 份素材、64 位十六进制 SHA-256、且 Kiwix/VLC/Markor 的重置策略禁止 `pm_clear` |
| `test_oracles_markor_m01_m02_m03` | 构造通过与失败夹具（缺行、误改其它文件、长文核验码错误），精准返回 `CORRECT` / `INCORRECT` |
| `test_oracles_tasks_and_calendar_and_cross_app` | 校验 T01–T03 JSON 查库断言、C01–C03 回读断言、K01–K02/V01–V02 客观答案解析与 X01–X02 联合断言 |
| `test_trajectory_metrics_and_report_aggregation` | 从合成 `.eval` 样例正确提取 14 工具分布、`409`/`422` 错误计数、`auto_recovery`、`watch`/`snap`/`image` 频次、`agent_called_end`，且输出不包含任何密钥/原始树/截图 |
| **反向对照 1**：`test_reverse_missing_proto_strip_fails_compat_server` | 去掉 `strip_compat_proto_header` hook 后，面向模拟 `device-mcp` 严格校验的本地桩服务器必返回 `400` 失败 |
| **反向对照 2**：`test_reverse_calendar_system_permission_guard` | 当模拟 `dumpsys` 返回 `org.fossify.calendar` 持有 `READ_CALENDAR: granted=true` 时，环境准入检查必须拒绝运行 |
| **反向对照 3**：`test_reverse_max_samples_not_one_rejected` | `max_samples=None` 或 `max_samples=2` 启动 Task 时必须显式拒绝 |
| **反向对照 4**：`test_reverse_shell_bypass_rejected_on_ui_task` | 在 M01 合成轨迹中通过 `shell` 写 `trip_plan.md` 绕过 Markor 界面时，Oracle 必须判 `INCORRECT` |
| Android 伴生编译测试 | 运行 `./scripts/build-probe.ps1` 构建含 `BenchTasksBridgeReceiver` 的 `probe.apk` 零错误 |

### 8.2 实机 / 系统级验证（主代理亲测，OnePlus PKR110 Android 16）

1. **伴生 O2 实机闭环**：安装新版 `probe.apk`，执行 `adb shell pm grant com.mobileuse.probe org.tasks.permission.READ_TASKS` 与 `WRITE_TASKS`，实机验证 `SEED_TASKS`（批量写入 25 条任务）、`CREATE_LIST` 与 `QUERY_TASKS` 返回准确 JSON，并在 Tasks.org 虚拟屏界面肉眼/树核对一致。
2. **环境体检与 15 题 Reset/Oracle 干跑（不烧 LLM API）**：执行 `./eval/scripts/setup-bench.ps1 -CheckOnly` 通过；用确定性脚本走通全 5 类 App 的 `SampleStart`（重置+灌数）→ 人工/脚本构造目标态 → `Scorer` 返回 `CORRECT` → `SampleEnd` 兜底收尾回 `can_start=true`。
3. **Inspect AI 真实运行与 `.eval` 报告闭环**：
   - 使用 Inspect AI 命令行以原生 `deepseek/deepseek-flash`（`--model-base-url https://api.deepseek.com/v1 --reasoning-effort max`，读取环境变量 `DEEPSEEK_API_KEY`，`--max-samples 1`）实跑 3 道代表性真题（`M01` + `T01` + `V01`，分别覆盖 Markor 文件 Oracle、Tasks.org O2 伴生 Oracle 与 VLC `watch` 多模态动态观察），走通完整 `inspect eval` → `.eval` 生成 → `report.py` 报表导出闭环；同时用 `mockllm/model` 驱动验证离线可控回退路径。验证记录如实分开记录两类运行结果与真实指标。
4. **已有测试回归**：因修改了 `android-control/test-target/`，确认现有 `scripts/build-probe.ps1` 正常构建且未破坏原有 `ProbeActivity`/`ObservationFixtureActivity`；因零改动 Go 生产包，按变动边界仅复跑受影响检查与 `git status` 洁净检查。

### 8.3 记录

实现完成后写入 `maintenance/verification/agent-e2e-benchmark.md`，分别注明代码提交、测试机环境、实际执行命令、单测/反向对照结果、实机 O2 与 Inspect AI 闭环真实结果、以及任何未执行项与原因。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| :--- | :--- |
| 评测框架路线 | **方案 A**：锁定官方 `inspect-ai==0.3.295` + 薄适配层，不 fork |
| 开源 App 矩阵 | 5 款：Markor `2026.10.0`、Fossify Calendar `1.12.2`、Tasks.org F-Droid `15.14.2`、Kiwix Standalone `4.0.1`（配中文维基化学 `.zim`）、VLC `3.7.1`（配 `bench_watch_10s.mp4`）；排除地图类 |
| 运行模式与前置假设 | 全部运行在 `mode=virtual` 虚拟屏；默认 5 款常驻 App 已完成一次性前置权限与引导（含 VLC 媒体库目录收窄），评测后不卸载 |
| Oracle 路线 | **O2 混合精准路线**（Markor 读文件、Tasks.org 走 `com.mobileuse.probe` 伴生 Provider 读写、Calendar 走干净基线 + `.ics`/列表回读、Kiwix/VLC 走客观答案与终态校验） |
| 首批题库范围 | 15 道题（M01–M03、C01–C03、T01–T03、K01–K02、V01–V02、X01–X02） |
| 实机验收默认模型 | `inspect-ai` 内置 `deepseek/deepseek-flash`（Chat Completions 接口，`--model-base-url https://api.deepseek.com/v1 --reasoning-effort max`，读取环境变量 `DEEPSEEK_API_KEY`），零自定义 provider |
| 正式文档落位 | 新增独立文档 `docs/benchmark.md`，并在 `README.md`、`docs/runbook.md`、`docs/integration.md` 建立必要交叉引用链接 |
| 手机端统计改造 | 本提案暂缓，先由主机侧 `.eval` 轨迹分析脚本承接 |

### 9.2 未决

| 编号 | 事项 | 谁来定 / 什么时候定 |
| :--- | :--- | :--- |
| **U1** | `Tasks.org` O2 伴生写入具体优先使用 `org.tasks.opentasks`（OpenTasks 标准 schema）还是 `org.tasks.api`（TasksApiHiltProvider），并核验 `pm clear org.tasks` 后不启动 UI 直接冷写 Provider 能否自动建库与初始化默认列表，以及 `priority`/`due_date` 的实际原始编码 | **实现 agent**；实施第 1 步编译 `BenchTasksBridgeReceiver` 后在真机做 1 次冷写-读验证择一固化，结果记入 §11.1 与验证记录 |
| **U2** | K01 / K02 / X01 中用于防参数记忆直答的精确 `.zim` 正文校验短语与 K02 目标跳转词条/图片视觉特征选项 | **实现 agent**；实施步骤 3 从已锁定 `wikipedia_zh_chemistry_mini_2026-09.zim` 实机提取并固化进 `eval/mobile_use_eval/fixtures.py` 与 `oracles.py` |

---

## 10. 实施顺序

1. **伴生 O2 读写入口与构建验证**（可与步骤 2 并行）：在 `android-control/test-target/` 增量实现受 `DUMP` 权限保护的 `BenchTasksBridgeReceiver` 与纯 Android SDK `BenchFileProvider`，用 `scripts/build-probe.ps1` 构建并在真机安装授权（`READ_TASKS`/`WRITE_TASKS`），实测验证 `pm clear` 后冷写 `SEED_TASKS`/`CREATE_LIST`/`QUERY_TASKS` 及虚拟屏 `.ics` 导入路径（关闭 U1）。
2. **搭建 `eval/` 工程与清单脚本**（可与步骤 1 并行）：创建 `eval/pyproject.toml`、`eval/uv.lock`、`eval/apps-manifest.json`、`eval/scripts/setup-bench.ps1`、`eval/mobile_use_eval/{mcp_client.py,adb.py}`，并在 `.gitignore` 加入忽略规则与 `!eval/uv.lock` 豁免。
3. **实现 15 道题夹具、Oracle、Inspect AI Task 与报告脚本**：先从锁定 `.zim` 提取并固化 K01/K02/X01 的非通用常识校验值（关闭 U2），随后落地 `fixtures.py`、`oracles.py`、`tasks.py`、`report.py`。
4. **编写离线单测与反向对照**：补齐 `eval/tests/` 全量单测与 4 项反向对照并确保 `pytest` 全绿。
5. **实机闭环验收**：主代理亲自执行 `setup-bench.ps1 -CheckOnly`、15 题 Reset/Oracle 干跑，以及以 `deepseek/deepseek-flash`（Chat Completions、`reasoning_effort=max`）实跑 `M01` + `T01` + `V01` 代表性真题并导出 `report.py` 报表验收。
6. **同步文档与独立文档审计**：新增 `docs/benchmark.md`，并在 `README.md`、`docs/runbook.md`、`docs/integration.md` 补充交叉引用链接，在 `AGENTS.md` 目录表追加 `eval/`；将全部涉及的 `docs/` 交独立只读文档审计 subagent 审阅至 `CLEAN`，随后提交实现并按流程归档本提案与验证记录。

---

## 11. 实现结果（归档时补写）

实现提交：`8172534819fdadd58df4906314cabe95f15ddb26`（短 hash `8172534`）。实现与验证记录：[agent-e2e-benchmark.md](../../verification/agent-e2e-benchmark.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| :--- | :--- |
| §4.1 方案 A 锁版本环境与 `.gitignore` 豁免 | [`eval/pyproject.toml`](../../../eval/pyproject.toml)、[`eval/uv.lock`](../../../eval/uv.lock)（锁 `inspect-ai==0.3.295`、`mcp==2.3.0`、`openai`、`httpx`、`pytest`）；[`.gitignore`](../../../.gitignore) 追加 `.state/`、`eval/.venv/`、`eval/logs/`、`eval/reports/`、`eval/.pytest_cache/` 及 `!eval/uv.lock` |
| §4.1 协议兼容薄适配层与控制客户端 | [`eval/mobile_use_eval/mcp_client.py`](../../../eval/mobile_use_eval/mcp_client.py)：`mobile_use_streamable_client` 请求钩子移除非 `2026-07-28` 的 `MCP-Protocol-Version` 头并注入 `Authorization` 与 `X-Mobile-Use-Result-Mode: text`；`create_inspect_mcp_server` 覆盖 120s/300s 超时；`fetch_server_instructions` 显式读取 `initialize().instructions`；`MobileUseControlClient` 实现虚拟屏预检、`ensure_session_ended` 与 `result v4` 文本解析 |
| §4.2 伴生 O2 读写与 `.ics` 供应入口（含 U1 收口） | [`android-control/test-target/app/src/main/AndroidManifest.xml`](../../../android-control/test-target/app/src/main/AndroidManifest.xml)、[`BenchTasksBridgeReceiver.java`](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/BenchTasksBridgeReceiver.java)（`DUMP` 权限保护，经实机验证择定 `content://org.tasks.api/v0/{accounts,lists,tasks}`，实现 `BENCH_QUERY_TASKS`/`BENCH_SEED_TASKS`/`BENCH_CREATE_LIST`/`BENCH_GRANT_ICS_URI` 及空账号自举）、[`BenchFileProvider.java`](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/BenchFileProvider.java)（纯 Android SDK `ContentProvider`，不引入 AndroidX） |
| §4.2 清单与一键体检/下载脚本 | [`eval/apps-manifest.json`](../../../eval/apps-manifest.json)（锁定 5 款 APK、中文维基化学 `.zim`、10s 视频与 `com.mobileuse.probe` 伴生权限）、[`eval/scripts/setup-bench.ps1`](../../../eval/scripts/setup-bench.ps1)（支持 `-CheckOnly`、`.NET HttpClient` 原子下载+SHA-256 校验、`ffmpeg` 生成 `bench_watch_10s.mp4`、`org.fossify.calendar` 隐私守卫） |
| §4.3 ADB 辅助、15 题夹具与 U2 词条事实 | [`eval/mobile_use_eval/adb.py`](../../../eval/mobile_use_eval/adb.py)（强白名单 `pm clear` 仅允许 `org.fossify.calendar`/`org.tasks`、日历隐私守卫、Markor 目录重置、伴生广播封装）、[`eval/mobile_use_eval/fixtures.py`](../../../eval/mobile_use_eval/fixtures.py)（动态日期含跨年滚动、15 题规范 `M01–M03`/`C01–C03`/`T01–T03`/`K01–K02`/`V01–V02`/`X01–X02`，并从实机锁定 `.zim` 提取并固化 U2 事实：金 `Au`/原子序数 `79`/液态密度 `17.31`、铁 `26`/标准原子量 `55.845(2)`、K02 卡片底色选项 `B` 与跳转词条 `金属`） |
| §4.3–§4.4 确定性 Oracle、防绕过守卫、Inspect Task 与白名单报告 | [`eval/mobile_use_eval/oracles.py`](../../../eval/mobile_use_eval/oracles.py)（15 题确定性 Oracle、`check_ui_guards` 防 `shell` 绕过与非 `virtual` 拒绝、`import_ics_virtual_session` + `readback_calendar_events_virtual`、`ERROR_HTTP_STATUS_MAP` 对齐 `internal/protocol/errors.go`）、[`eval/mobile_use_eval/tasks.py`](../../../eval/mobile_use_eval/tasks.py)（`mobile_use_e2e`、`validate_max_samples` 强锁 `max_samples=1`、`MobileUseBenchHooks` 生命周期钩子与 A/B 开关 `with_instructions`/`with_skill`）、[`eval/mobile_use_eval/report.py`](../../../eval/mobile_use_eval/report.py)（白名单聚合 JSON/Markdown 报告导出） |
| §6 正式文档与目录表 | 新增 [`docs/benchmark.md`](../../../docs/benchmark.md)；在 [`README.md`](../../../README.md)、[`docs/runbook.md`](../../../docs/runbook.md)、[`docs/integration.md`](../../../docs/integration.md) 补充交叉引用链接；在 [`AGENTS.md`](../../../AGENTS.md) 目录表仅追加 `eval/` 行；全部 `docs/` 经独立只读文档审计首轮 3 项修正后复检 `CLEAN` |
| §8.1 离线单测与 4 项反向对照 | [`eval/tests/test_manifest.py`](../../../eval/tests/test_manifest.py)、[`test_mcp_compat.py`](../../../eval/tests/test_mcp_compat.py)、[`test_oracles.py`](../../../eval/tests/test_oracles.py)、[`test_report.py`](../../../eval/tests/test_report.py)、[`test_tasks_guards.py`](../../../eval/tests/test_tasks_guards.py)，共 25 项全部通过（含全部 4 项必选反向对照） |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| :--- | :--- |
| U1 收口：`org.tasks.api/v0` 替代 `org.tasks.opentasks` | 实机验证 Tasks.org `15.14.2` 的 `org.tasks.opentasks` 仅承接外部 SyncAdapter 列表并拒绝本地建表；本地完整 CRUD 实际由 `content://org.tasks.api/v0/{accounts,lists,tasks}` 提供，且 `pm clear org.tasks` 后 Android 16 置 `stopped=true` 需经受控虚拟屏预热 `warm_tasks_app_virtual` 一次方可冷写，空账号由 `bootstrapDefaultLocalAccount()` 临时插入/删除触发初始化。已实机闭环验证并固化 |
| Calendar `.ics` 授权新增 `BENCH_GRANT_ICS_URI` 与全量 `inspect` 读取 | 实机执行 `am start ... -d content://com.mobileuse.probe.benchfiles/... -f 1` 时，Android 16 对 `exported="false"` 的 `BenchFileProvider` 抛出 UID 2000 `SecurityException`；新增 `com.mobileuse.probe.action.BENCH_GRANT_ICS_URI` 显式 `grantUriPermission` 给 `org.fossify.calendar` 并移除 `-f 1`。同时实机发现 `wait_for` 返回 delta 树且 `"导入"` 误命中非点击标题 `"导入活动"`，改为 `inspect` 全量树 + `require_tap=True` 优先匹配 `"确定"` 按钮并实机验证 `C03` 3 条事件完整导入与列表/详情回读 |
| `tasks.py` 适配 Inspect AI 文件路径加载器与 UUID `sample_id` | 实跑 `inspect eval eval/mobile_use_eval/tasks.py` 暴露两项 Python 3.13 + Inspect AI `0.3.295` 细节：文件加载器不注册包名导致相对导入与 `@dataclass` 报错、`SampleStart`/`SampleEnd` 的 `sample_id` 为 UUID 而非样本 ID。已改为绝对导入 + 普通类 `_RunContext` + `_resolve_hook_task_id` 优先取 `summary.id`/`sample.id`，并补 2 项回归单测 |
| 15 题全量真机 Reset/Oracle 干跑（§8.2 第 2 项） | 本轮实机验证直接覆盖了全部 5 类 App 中的代表性链路与高风险 O2 路径：`setup-bench.ps1 -CheckOnly` 全 5 款 App/双素材/隐私守卫/伴生权限体检、Tasks.org O2 冷写+读回+UI 可见性、Fossify Calendar C03 清理+`.ics` 导入+列表/详情回读，以及 `deepseek/deepseek-flash` 真机 `inspect eval` 实跑 `M01`+`T01`+`V01`（`3/3 PASS`）+ `mockllm/model` 冒烟；未额外逐一手工构造其余 11 题的合成终态，其余题目的夹具、Reset 策略与 Oracle 逻辑已由 25 项离线单测覆盖 |
| Go 引擎与非引擎测试回归 | 用户在批准实施时明确指示“引擎部分的测试如果没有影响的话，那么就可以不用测了”；本次零改动 `cmd/*`、`internal/*`、`android-control/app/*` 与 `release/versions.json`，未运行 Go 测试，仅使用 `./scripts/build-probe.ps1 -Isolated` 验证修改的 `android-control/test-target/` 构建正常 |
| 正式文档审计（3 项发现均采纳） | 独立只读 `docs-auditor` 在首轮指出 `docs/benchmark.md` 中广播动作缺少 `com.mobileuse.probe.action.` 前缀及排障表两条报错文案与源码略有出入，已全部采纳修正并复检 `CLEAN` |

---

## 附：本提案不改变的事项

- 不修改 `cmd/device-service`、`cmd/device-mcp`、`internal/*`（含 `engine`、`mcp`、`protocol`、`httpapi`、`android`、`store`、`eventlog`）与 `android-control/app/` 任何源码。
- 不修改 `release/versions.json`、`contract_version`（维持 `45`）、`release_version`（维持 `0.57.0`）与 14 工具目录/指纹。
- 不修改 `skills/mobile-use/SKILL.md` 的内容（仅作为只读输入供基准按需注入）。
- 不卸载测试机上的 5 款常驻基准开源 App，也不修改用户个人 App、系统日历或 `/sdcard/Documents/` 下的个人文件。
- 不把 APK、`.zim`、`.mp4`、`.eval` 原始日志或任何接入密钥提交入库。
