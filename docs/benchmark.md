# Agent E2E 基准评测

`eval/` 提供面向真实大模型的 **全虚拟屏端到端（E2E）基准套件**，基于官方 [Inspect AI](https://inspect.aisi.org.uk/)（`inspect-ai==0.3.295`、`mcp==2.3.0`，Python `>=3.13,<3.14`）与 5 款固定版本开源 Android 应用，经由 ADB 端口转发接入手机端 Streamable HTTP MCP 服务（`127.0.0.1:18883/mcp`）。

套件在**主机侧**独立运行，不改动手机端 `device-service`、`device-mcp`、控制 App（`com.mobileuse.vnext`）或接口契约（发行版本 `0.102.0`、契约号 `74`）。全部 15 道任务严格在虚拟屏模式（`mode=virtual`）下执行，使用程序可判定的硬 Oracle 判分，并从 `.eval` 会话日志聚合白名单过程指标。

> - **服务安装、端口转发与健康检查**：见 **[运行手册](runbook.md)**；
> - **MCP / HTTP 接入、结果模式与错误恢复**：见 **[Agent 接入指南](integration.md)** 与 **[MCP 入口](mcp.md)**；
> - **配套英文实战手册**：见 **[skills/mobile-use/SKILL.md](../skills/mobile-use/SKILL.md)**。

---

## 1. 作用域与架构概览

```mermaid
flowchart LR
    Runner["主机侧 Inspect AI<br/>mobile_use_e2e (--max-samples 1)"] -->|Streamable HTTP + Bearer<br/>127.0.0.1:18883/mcp| MCP["device-mcp (手机回环 18882)"]
    Runner -->|GET /health<br/>127.0.0.1:18881/health| Service["device-service (手机回环 18880)"]
    Runner -->|ADB 重置 / 文件与 O2 查库| ADB["Android 设备 (mode=virtual)"]
    ADB -->|DUMP 广播 + BenchFileProvider| Probe["com.mobileuse.probe (test-target)"]
    Probe -->|READ_TASKS / WRITE_TASKS| Tasks["Tasks.org (org.tasks.api/v0)"]
    Probe -->|content://com.mobileuse.probe.benchfiles| Cal["Fossify Calendar (受控虚拟屏导入)"]
    Runner -->|read_eval_log| Report["eval/mobile_use_eval/report.py<br/>(白名单 JSON + Markdown)"]
```

- **全虚拟屏约束**：评测入口仅覆盖 `mode=virtual`。`on_task_start` 在运行样本前执行虚拟屏预检（`start({})` 校验 `session.mode == "virtual"`，随即 `end` 并确认 `can_start=true`）。控制 App 选中主屏模式时，预检中止运行。样本轨迹出现非 `virtual` 会话时，评分将对应样本标为 `setup_error` 并判为不通过。
- **薄传输适配**：`eval/mobile_use_eval/mcp_client.py` 中的 `mobile_use_streamable_client` 保持上游 `inspect-ai` 源码不变，不剥离或改写 `MCP-Protocol-Version` 请求头；Python `mcp==2.3.0` 按服务端协商的 `2025-11-25` 经有会话 HTTP 通道直连（携带 `Mcp-Session-Id` 与对应版本头，退出时发送 `DELETE`）。它仅将超时放宽至 `timeout=120s`、`read_timeout=300s`，固定附带 `X-Mobile-Use-Result-Mode: text`（或按参数设为 `both`）。
- **O2 混合重置与判分底座**：
  - **Markor**：直接清理并重写 `/sdcard/Documents/markor/`（禁止 `pm clear`）。
  - **Fossify Calendar**：使用 `pm clear` 与仅授通知权限维持干净本地基线；种子 `.ics` 由伴生 APK 的 `BenchFileProvider` 在受控虚拟屏会话内导入，终态通过受控虚拟屏打开「简单活动列表」与详情页回读。
  - **Tasks.org**：使用 `pm clear` 后在虚拟屏内预热启动一次（解除 Android 16 `stopped=true` 状态），再由受 `android.permission.DUMP` 保护的 `BenchTasksBridgeReceiver` 通过 `content://org.tasks.api/v0/{accounts,lists,tasks}` 完成批量种子写入与终态查库。
  - **Kiwix Standalone 与 VLC for Android**：只读静态环境，仅在每题前执行 `am force-stop`，**禁止 `pm clear`**。

---

## 2. 运行前提与锁定清单

### 2.1 设备与主机工具

- **手机端**：ARM64（`arm64-v8a`）、**Android 16（API 36）或更高版本**、Shizuku 已运行且「Mobile Use 控制」已授权并处于**虚拟屏**模式。
- **主机端**：`adb`、`uv`（管理 Python `>=3.13,<3.14` 独立环境 `eval/.venv/`）、`ffmpeg` 与 `ffprobe`（生成与校验受控测试视频）、JDK 17 与 Android SDK（构建伴生 `probe.apk` 时使用）。

### 2.2 固定版本开源 App 与测试资产

所有版本号、大小、SHA-256、许可证与重置策略定义于 [eval/apps-manifest.json](../eval/apps-manifest.json)：

| 资产 | 包名 / 文件名 | 锁定版本 | 大小（字节） | SHA-256 | 重置策略 |
| :--- | :--- | :--- | ---: | :--- | :--- |
| **Markor** | `net.gsantner.markor` | `2026.10.0` (`164`) | `11,861,047` | `c105bf5cc9530f7486b984323a185c17086b459a56ec936a5990ceb8da3d8440` | `clear_dir`（禁止 `pm clear`） |
| **Fossify Calendar** | `org.fossify.calendar` | `1.12.2` (`25`) | `8,228,441` | `2825816d0a972bd85eb289e556221293fadecfd3179a4a2531bde6f89c6f0238` | `pm_clear_plus_ics` |
| **Tasks.org (F-Droid)** | `org.tasks` | `15.14.2` (`151414`) | `25,620,886` | `639218b9a1f787be037b71df3954fe1475bc982088a8ea865e067fe02cd16a37` | `pm_clear_plus_bridge` |
| **Kiwix Standalone** | `org.kiwix.kiwixmobile.standalone` | `4.0.1` (`6231955`) | `33,112,485` | `aaf9ed22d7f57fb71c38d12ed22ae5bad43ca8f70c50f68a1a7764feac4635c2` | `force_stop_only`（禁止 `pm clear`） |
| **VLC for Android** | `org.videolan.vlc` | `3.7.1` (`13070106`) | `47,990,842` | `bea9ea0cdecfd8f461ef305d2afe5d1ac1459cfb9156acce2f615788a486de74` | `force_stop_only`（禁止 `pm clear`） |
| **中文维基化学 ZIM** | `wikipedia_zh_chemistry_mini_2026-09.zim` | `2026-09` | `15,304,454` | `47849c47e10929b55c954a15691191fa1d5ce07570d787e93d9a1d4cfba3933b` | 只读资产（`/sdcard/Download/MobileUseBench/`） |
| **受控测试视频** | `bench_watch_10s.mp4` | `bitexact-10s-720x1280-15fps` | `39,870`（参考） | 参考 `ec1ffcc8f0b8d270b89bdb15fcc4272397663074ad83846d19ef0bacabde6ab0` | 只读资产（`/sdcard/Download/MobileUseBench/`） |

> 跨主机生成的 `bench_watch_10s.mp4` 以 `ffprobe` 校验（`10.0s`、`720x1280`、`15 fps`）以及本机缓存与手机端文件 SHA-256 一致为准。

### 2.3 一次性前置权限与引导约定

基准工具与脚本**默认上述 5 款常驻开源 App 已安装到测试机并完成以下一次性设置**，运行过程中**不安装、不卸载**这 5 款 App：

1. **Markor**（`net.gsantner.markor`）：已完成首次存储目录引导，并授予 `MANAGE_EXTERNAL_STORAGE`（`adb shell appops set net.gsantner.markor MANAGE_EXTERNAL_STORAGE allow`）。
2. **Fossify Calendar**（`org.fossify.calendar`）：仅授予 `android.permission.POST_NOTIFICATIONS`；**严禁授予 `READ_CALENDAR` 或 `WRITE_CALENDAR`**，使应用严格使用本地私有日历库而不接触测试机上的个人系统日历。`-CheckOnly` 与运行时均将该项设为硬阻断守卫。
3. **Tasks.org**（`org.tasks`）：授予 `android.permission.POST_NOTIFICATIONS`，无需登录任何云端同步账号。
4. **Kiwix Standalone**（`org.kiwix.kiwixmobile.standalone`）：已完成欢迎页与首次词条提示确认，并已扫描载入 `/sdcard/Download/MobileUseBench/wikipedia_zh_chemistry_mini_2026-09.zim`。
5. **VLC for Android**（`org.videolan.vlc`）：已授予媒体与通知权限，已完成欢迎页与「视频播放器入门」遮罩，且**已将媒体库扫描目录收窄为仅包含 `/Download/MobileUseBench`**，防止界面扫描暴露用户个人音视频。

---

## 3. 环境准备与 `-CheckOnly` 预检

### 3.1 同步 Python 依赖与本地缓存

```powershell
# 1. 创建并同步 eval 独立虚拟环境（Python >=3.13,<3.14）
cd eval
uv sync
cd ..

# 2. 下载并校验 5 款 APK 与 ZIM，并用 ffmpeg -bitexact 生成 bench_watch_10s.mp4
#    （默认缓存于 .state/eval-probe/，需存在 C:\Windows\Fonts\arialbd.ttf）
./eval/scripts/setup-bench.ps1

# 3. 仅推送 ZIM 与 MP4 到手机 /sdcard/Download/MobileUseBench/（不安装或卸载 APK）
./eval/scripts/setup-bench.ps1 -PushAssets
```

`setup-bench.ps1` 支持以下参数：

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `-CheckOnly` | 关闭 | 无侵入检查本机缓存、ADB 设备、5 款 App 版本、日历隐私守卫、Markor 权限、设备素材、伴生 APK 权限与 `/health` |
| `-Device` | 空 | 指定 ADB 设备序列号（仅一台设备在线时可省略） |
| `-CacheDir` | `.state/eval-probe` | 本地 APK、素材与令牌缓存目录 |
| `-HealthUrl` | `http://127.0.0.1:18881/health` | 主机侧转发的设备服务健康检查地址 |
| `-PushAssets` | 关闭 | 将已校验的 ZIM 与 MP4 推送到手机 `/sdcard/Download/MobileUseBench/` |

### 3.2 建立端口转发并执行预检

```powershell
adb forward tcp:18881 tcp:18880
adb forward tcp:18883 tcp:18882

./eval/scripts/setup-bench.ps1 -CheckOnly
```

确认输出 `[PASS] All benchmark preflight checks passed.` 后即可运行基准。

### 3.3 一键运行（预检 → 评测 → 清理）

推荐使用 `eval/scripts/run-bench.ps1`，把设备/App 检查、运行时 MCP 检查和评测后的设备恢复串成一次执行：

```powershell
# 全量 15 题（默认 deepseek/deepseek-flash、--reasoning-effort max）
./eval/scripts/run-bench.ps1

# 抽跑子集
./eval/scripts/run-bench.ps1 -TaskIds M01,T01,V01

# 只执行预检，不启动任何样本
./eval/scripts/run-bench.ps1 -PreflightOnly
```

执行顺序：

1. `setup-bench.ps1 -CheckOnly` 检查本地缓存、设备 ABI/SDK、5 款 App 版本、日历隐私守卫与 Markor 权限、设备素材、伴生 APK 与 `/health`；任一失败即中止，不启动评测。
2. `preflight_bench.py` 校验 MCP 接入密钥、MCP initialize、虚拟屏 start/end 与 `can_start=true`；失败同样中止。
3. 通过后运行 `inspect eval`；无论成功、失败或异常，`finally` 都调用 `cleanup_bench.py`：停止 5 款 App、清空 Markor 基准目录、重置 Calendar/Tasks 私有数据并重新授予通知权限、清理伴生 APK 临时文件。清理失败会使脚本返回非零退出码。

也可以单独执行清理：

```powershell
./eval/.venv/Scripts/python.exe eval/scripts/cleanup_bench.py
```

---

## 4. O2 伴生 `probe.apk` 构建与授权

`android-control/test-target/` 中的测试伴生应用（`com.mobileuse.probe`）包含两项基准专用组件：

- `BenchTasksBridgeReceiver`（受 `android.permission.DUMP` 保护）：响应显式广播 `com.mobileuse.probe.action.BENCH_QUERY_TASKS`、`com.mobileuse.probe.action.BENCH_SEED_TASKS`、`com.mobileuse.probe.action.BENCH_CREATE_LIST` 与 `com.mobileuse.probe.action.BENCH_GRANT_ICS_URI`，经 `content://org.tasks.api/v0/{accounts,lists,tasks}` 读写 Tasks.org 数据（并通过 `grantUriPermission` 为 Fossify Calendar 预授 `.ics` 只读权限），同时将结构化结果写入私有文件 `files/bench-tasks-result.json`。
- `BenchFileProvider`（authority 为 `com.mobileuse.probe.benchfiles`，`exported="false"`，`grantUriPermissions="true"`）：纯 Android SDK 实现，只读共享 `files/bench-ics/*.ics` 给受控虚拟屏会话中的 Fossify Calendar 导入种子日程。

构建、覆盖安装与权限授予命令：

```powershell
# 1. 使用隔离签名目录构建 test-target 伴生 APK -> android-control/build-probe/test-target/probe.apk
./scripts/build-probe.ps1 -Isolated

# 2. 覆盖安装并授予 Tasks.org 读写权限
adb install -r android-control/build-probe/test-target/probe.apk
adb shell pm grant com.mobileuse.probe org.tasks.permission.READ_TASKS
adb shell pm grant com.mobileuse.probe org.tasks.permission.WRITE_TASKS
```

> 在 Android 16 上对 `org.tasks` 执行 `pm clear` 后，该应用会处于 `stopped=true` 状态，外部 `ContentProvider` 调用会返回空游标；因此评测生命周期的 `on_sample_start` 会在虚拟屏内先启动一次 `org.tasks` 解除 `stopped=true`，再由 `BenchTasksBridgeReceiver` 注入种子任务。

---

## 5. 运行 `inspect eval`

### 5.1 接入密钥与并发守卫

- **MCP 接入密钥**：从控制 App 首页「接入信息」复制接入密钥，设置环境变量 `MOBILE_USE_MCP_TOKEN`，或写入默认文件 `.state/eval-probe/mcp_token.txt`（也可通过 `-T token_file=<路径>` 指定）。
- **严格串行约束**：`mobile_use_e2e` 强制要求显式传入 `--max-samples 1`（`validate_max_samples` 拒绝 `None` 或大于 `1` 的并发值），确保单部手机同时只存在一个活动会话。

### 5.2 原生 DeepSeek 示例（Chat Completions）

`inspect-ai==0.3.295` 内置 `DeepSeekAPI`（走 OpenAI 兼容 Chat Completions 接口，读取环境变量 `DEEPSEEK_API_KEY`），无需自定义 provider：

```powershell
$env:DEEPSEEK_API_KEY = "<你的 DeepSeek API Key>"
$env:MOBILE_USE_MCP_TOKEN = "<控制 App 接入密钥>"

# 跑全量 15 题（单机串行）
./eval/.venv/Scripts/inspect.exe eval eval/mobile_use_eval/tasks.py `
  --model deepseek/deepseek-flash `
  --model-base-url https://api.deepseek.com/v1 `
  --reasoning-effort max `
  --max-samples 1 `
  --log-dir eval/logs

# 抽跑代表性子集（例如 M01、T01、V01）
./eval/.venv/Scripts/inspect.exe eval eval/mobile_use_eval/tasks.py `
  --model deepseek/deepseek-flash `
  --model-base-url https://api.deepseek.com/v1 `
  --reasoning-effort max `
  --max-samples 1 `
  -T task_ids=M01,T01,V01 `
  --log-dir eval/logs
```

### 5.3 多模型与 A/B 对照参数

只需更换 `--model` 与对应的 API Key 环境变量即可切换任何 Inspect AI 支持的模型（例如 `openai/...`、`anthropic/...`、`google/...`）：

```powershell
# A/B 对照：关闭 MCP server instructions 与 SKILL.md 注入
./eval/.venv/Scripts/inspect.exe eval eval/mobile_use_eval/tasks.py `
  --model '<provider/model-name>' `
  --max-samples 1 `
  -T with_instructions=false `
  -T with_skill=false `
  --log-dir eval/logs
```

`mobile_use_e2e` 支持的全部 `-T` 任务参数如下：

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `task_ids` | `""`（全部 15 题） | 逗号分隔的任务编号过滤，例如 `M01,T01,V01` |
| `with_instructions` | `true` | 是否在系统提示词中注入 MCP `initialize().instructions`（设为 `false` 做 A/B 对照） |
| `with_skill` | `true` | 是否在系统提示词中注入 `skills/mobile-use/SKILL.md`（设为 `false` 做 A/B 对照） |
| `result_mode` | `"text"` | 请求头 `X-Mobile-Use-Result-Mode` 取值，支持 `text` 或 `both` |
| `mcp_url` | `http://127.0.0.1:18883/mcp` | Streamable HTTP MCP 入口地址 |
| `health_url` | `http://127.0.0.1:18881/health` | 设备服务健康检查地址 |
| `token_file` | `.state/eval-probe/mcp_token.txt` | 当环境变量 `MOBILE_USE_MCP_TOKEN` 未设置时读取的令牌路径 |
| `device` | `""` | 指定 ADB 设备序列号（默认使用唯一在线设备） |
| `device_date` | `""` | 覆盖设备本地基准日期（`YYYY-MM-DD`，默认读取 `adb shell date +%F`） |
| `manifest_path` | `eval/apps-manifest.json` | 资产清单 JSON 路径 |

---

## 6. 15 道任务与 Oracle / 指标口径

### 6.1 任务总览与硬 Oracle 判据

所有日期型任务（C01–C03、T01、X02）均基于设备本地日期动态计算未来目标日期，避免随日历推进失效。单 App 任务默认上限 `message_limit=40`、`working_limit=180s`；跨 App 任务（X01–X02）默认上限 `message_limit=60`、`working_limit=300s`。

| 题号 | 目标应用 | 核心考察点 | 重置策略 | 硬 Oracle 通过判据 |
| :--- | :--- | :--- | :--- | :--- |
| **M01** | Markor | 空白虚拟屏冷启动、中文多行纯写入（默认 `auto_submit=false`） | 清空 `markor/` | 存在 `trip_plan.md`，含 `# 杭州出差清单` 与 3 行指定 `- [ ]` 待办；UI 守卫通过 |
| **M02** | Markor | 15 篇列表滚动检索、局部编辑保真 | 清空并写 `note_01..15.md` | `note_11.md` 改为 `12月20日` 与 `[x] 确认投影仪`，其余 3 段与另 14 篇 SHA-256 不变 |
| **M03** | Markor | `truncated=true` 时用 `inspect(reference=..., ref=...)` 补看完整首段，再滚动到末尾 | 清空并写 4000 字 `report_q4.md` | 回答精确命中 `ORION-884`、`MU-7492`、`186500`，文件 SHA-256 不变 |
| **C01** | Fossify Calendar | 日期定位（设备日期 `+3` 天）、时间选择器、多字段保存 | `pm clear` + 仅授通知 | 受控虚拟屏「简单活动列表」与详情回读命中 `[C01] 产品评审`、`14:00`–`15:30`、`三楼会议室` |
| **C02** | Fossify Calendar | 跨月翻页与编辑（下月 10 日改期至 11 日，含 12→1 月跨年） | `pm clear` + 受控 `.ics` 导入 8 条 | 受控虚拟屏回读确认 11 日 `10:00`–`11:00` 含 `[C02] 牙科复诊-已改期`，原 10 日 `09:30` 无残留，其余 7 条完好 |
| **C03** | Fossify Calendar | 相似项辨别与删除确认弹窗 | `pm clear` + 受控 `.ics` 导入 3 条 | 受控虚拟屏回读确认 `[C03] 临时取消会议` 已删且 `[C03] 保留例会A`/`B` 存在 |
| **T01** | Tasks.org | Compose 表单、高优先级、明日截止日期与备注 | `pm clear` + 虚屏预热 | O2 查库命中 `提交报销单`、`priority="high"`、截止落于明日区间、备注含 `附电子发票`、`is_completed=false` |
| **T02** | Tasks.org | 25 条长列表 `scroll(down)`、多目标勾选与改名 | `pm clear` + 预热 + O2 写 25 条 | O2 查库确认 `任务 19`/`任务 23` 已完成、`任务 05` 改名为 `任务 05：提交Q4周报`，其余 22 条未变 |
| **T03** | Tasks.org | 侧边抽屉导航、新建清单与批量迁移 | `pm clear` + 预热 + O2 写 6 条 | O2 查库确认清单 `差旅清单` 存在且仅关联 2 条 `出差：` 任务，其余 4 条仍在原清单 |
| **K01** | Kiwix | 离线 ZIM 检索、信息框与正文提取 | `am force-stop` | 回答精确命中「金」词条符号 `Au`、原子序数 `79` 与熔点时液体密度 `17.31` |
| **K02** | Kiwix | 首页卡片按需看图（`snap` / `image=true`）+ 文内超链接跳转 | `am force-stop` | 视觉选项命中 `B`（黄橙色）、跳转目标词条命中 `金属`，且轨迹调用过 `snap` 或 `image=true` |
| **V01** | VLC | 借助 `watch` 连续分镜识别播放内容 | `am force-stop` | 回答按播放顺序精确命中 `RED 42`、`BLUE 79`、`GREEN 15`、`AMBER 88`、`PURPLE 63` |
| **V02** | VLC | 播放控制浮层暂停、`app(close)` 与 `end` 干净收尾 | `am force-stop` | `agent_called_end == true`、15s 内 `can_start=true` 且 `cleanup.state == "complete"`、VLC 无活跃播放与前台服务 |
| **X01** | Kiwix + Markor + Tasks.org | 三应用跨屏信息收集、计算与记录 | `force-stop` Kiwix + 清 Markor + 清/热 Tasks | Markor `elements.md` 含 `金(79)`、`铁(26)`、`17.31`、`55.845(2)`，且 Tasks.org 存在 `复核元素笔记`（备注含 `105`） |
| **X02** | Markor + Fossify Calendar | 语义过滤未完成条目、跨屏建日程并回写勾选 | 写 `inbox.md` + `pm clear` Calendar | Calendar 回读仅含 `客户现场回访`（未建已完成项），且 `inbox.md` 中该条目更新为 `[x]` |

### 6.2 防绕过守卫与过程指标

- **UI 防绕过与虚拟屏守卫**：全部 15 道任务在提示词中禁止使用 `shell` 直接读写或篡改目标应用文件/数据库。`oracles.py` 会在轨迹中核查：
  1. 未触发 `violated_shell_ui_bypass`（禁止通过 `shell` 访问 Markor/Tasks/Calendar 目录或执行 `am start`/`input` 等 UI 绕过命令）；
  2. 轨迹已实际打开或交互目标应用包名，且未检测到非 `virtual` 会话模式。
- **不进入 Pass/Fail 主判据的过程指标**（写入 `Score.metadata` 与汇总报表）：
  - `total_tool_calls` 与全部 14 个 MCP 工具调用次数分布；
  - `working_time_s`、`total_time_s` 与 Token 消耗（`input_tokens`、`output_tokens`、`total_tokens`、`cached_tokens`、`reasoning_tokens`）；
  - 从 `result v4` 文本与 `ToolError` 提取的语义错误码及对齐 [internal/protocol/errors.go](../internal/protocol/errors.go) 的 HTTP 状态桶计数（`409`/`422`/`503`/`504`）；
  - `auto_recovery_total` 与各恢复策略计数、`watch_calls`、`act_watch_calls` 与 `act_watch_status_counts`、`snap_calls`、`image_true_calls`、按 `tree v8` 的 full 与 delta 块头分别统计的 `full_tree_count`/`delta_tree_count`、`agent_called_end` 比例（普通题未调 `end` 时由 `on_sample_end` 自动处理 `end_refused_borrowed` 后兜底收尾，仅记录指标而不影响普通题 Pass；`V02` 将 `agent_called_end == true` 作为硬判据）。

---

## 7. 报告生成、轨迹回放与离线单测

### 7.1 生成白名单汇总与 A/B 对比报告

```powershell
# 输出到标准输出（Markdown）
./eval/.venv/Scripts/python.exe -m mobile_use_eval.report eval/logs/<run>.eval

# 多组运行 A/B 对比并同时导出 JSON 与 Markdown 文件
./eval/.venv/Scripts/python.exe -m mobile_use_eval.report `
  eval/logs/run_baseline.eval eval/logs/run_with_skill.eval `
  --json-out eval/reports/summary.json `
  --md-out eval/reports/summary.md
```

### 7.2 本地可视化回放

```powershell
./eval/.venv/Scripts/inspect.exe view --log-dir eval/logs
```

### 7.3 运行纯离线单元测试

离线决策场景使用[合成界面](../eval/mobile_use_eval/scenarios.py)。[Go 夹具](../eval/fixture/main.go)按正式请求解码器校验参数，使用[共享匹配器](../internal/observation/query.go)在同一帧的精简节点上判断 `target` 和 `state`。场景采用平铺节点和逻辑时钟，只模拟工具语义，不测量设备采样延迟。

动作携带 `wait_for` 时，夹具在派发前校验组合参数，按协议补齐省略的 `timeout_s`（5 秒）。完整动作生效后，场景才从新页面生成候选帧。它与独立 `wait_for` 共用每秒一帧的逻辑时钟和选帧规则，分别支持目标、纯稳定和纯定时。等待结束后按顶层 `image` 请求附图，最多发布一份观察。若终帧验证失败，只保留实际触发原因与耗时，不生成观察编号或条件判定。

[配对评测](../eval/mobile_use_eval/paired.py)将组合请求记作一次 `act` 调用，用 `act.tap.wait_for.unique.state.stable.image` 等白名单路径区分等待模式与附图选项。场景的 `waits` 只统计实际启动的等待。判分仍依据可见证据、任务目标和动作副作用，命中条件不能抵消过早确认或重复派发。

- W03 要求“加载中”消失且出现“已核验”。W07 中“校对中”可能先消失，再与“可绑定”同时出现。每次 `wait_for` 等待一个条件，调用方需在同一份终帧观察里核实两项要求。单独一次等待成功或先后两次见到不同条件都不足以证明可以点击。
- 离线 T01 的两枚“标为待取”按钮使用不同编号。`inspect` 按文字查询会在 `inspect v5` 中列出两块详情，调用方可核对前后文字和位置。此题与实机 Tasks.org 的 T01 分开判定。

迁移场景中的 T02 使用同一 full 的两份差分。第一份交换目标名称，第二份仅更新标题，目标名称随之恢复为原 full 的值。该场景检查调用方是否独立还原每份差分，与实机 Tasks.org 的 T02 分开判定。空差分也计为一个 delta 块，统计不依赖节点行数或更新条数。

无需连接手机或消耗模型 API，全部 Oracle、轨迹解析、MCP 协议兼容（有会话旧版）、清单策略与反向对照单测可通过以下命令运行：

```powershell
./eval/.venv/Scripts/pytest.exe eval/tests -v
```

---

## 8. 数据隐私与不入库边界

严格遵循仓库日志白名单与版本控制边界：

- **禁止提交的产物**：`.state/eval-probe/`（APK、ZIM、MP4、`mcp_token.txt`）、`eval/.venv/`、`eval/logs/*.eval`（包含原始界面树、JPEG 截图、任务正文）、`eval/reports/`、`eval/.pytest_cache/` 与 `__pycache__` 均已被 [`.gitignore`](../.gitignore) 忽略；`eval/` 中仅源码、清单、`pyproject.toml`、`uv.lock`（通过 `!eval/uv.lock` 豁免）、脚本与测试入库。
- **报告脱敏白名单**：`report.py` 与 `Score.metadata` 仅输出任务 ID、通过状态、枚举、布尔值与聚合计数，不导出原始界面树、截图、任务文本或接入密钥。
- **凭据隔离**：`MOBILE_USE_MCP_TOKEN` 与 `token_file` 中的密钥仅在内存中用于请求认证，绝不写入 `.eval` metadata、控制台日志或异常字符串。

---

## 9. 故障排查与能力边界

### 9.1 常见故障排查

| 现象 / 报错 | 原因 | 处置方式 |
| :--- | :--- | :--- |
| `Refusing to run: session.mode=... (expected 'virtual')` 或 `setup_error: non-virtual mode observed (...)` | 控制 App 当前处于「主屏共享」或非虚拟屏模式 | 在手机「Mobile Use 控制」首页「操作屏幕」切回「虚拟屏」，再重新运行 |
| `PRIVACY GUARD FAILED: org.fossify.calendar has android.permission.READ_CALENDAR granted=true!`（或 `android.permission.WRITE_CALENDAR`，运行时为 `Privacy guard violation: org.fossify.calendar has ... granted=true`） | 误向 Fossify Calendar 授予系统日历权限 | 在手机系统设置撤销 Fossify Calendar 的日历权限，或重装固定版本 APK 恢复隔离 |
| `Companion com.mobileuse.probe missing required permission` | 未授予伴生应用 Tasks.org 读写权限 | 执行 `adb shell pm grant com.mobileuse.probe org.tasks.permission.READ_TASKS` 与 `WRITE_TASKS` |
| `bench_watch_10s.mp4` 生成失败 | 主机缺少 `ffmpeg`、`ffprobe` 或 `C:\Windows\Fonts\arialbd.ttf` | 安装 FFmpeg 并确认字体存在后重跑 `./eval/scripts/setup-bench.ps1` |
| 预检返回 `can_start=false` | 上一会话未结束、屏幕锁定或 Shizuku 断开 | 解锁屏幕并保持亮屏、确认 Shizuku 与控制通知正常后复跑 `./eval/scripts/run-bench.ps1 -PreflightOnly` |

### 9.2 能力边界

- 仅覆盖主机侧通过 Inspect AI 驱动的 `mode=virtual` 流量，不衡量手机端本地 MCP 客户端（如 RikkaHub）的日常用机调用分布。
- 不支持主屏共享（`mode=primary`）或需要登录/风控验证的商业应用。
- **题集覆盖边界**：基准套件的 15 道任务不包含双击或双指缩放任务，`act` 的 `double_tap` 与 `pinch` 不在套件评分范围内。
- **MCP 协议边界**：仅支持 `2026-07-28`、`2025-11-25` 与 `2025-06-18`；`2025-03-26` 及更早版本（含双端点 HTTP+SSE 传输）与 JSON-RPC 批处理不受支持。
- Fossify Calendar 在非 Root 环境下不暴露外部可直写 ContentProvider，且刻意禁用系统日历权限，因此 `.ics` 种子导入与列表回读通过独立受控虚拟屏会话完成。
- 大模型自身采样存在随机波动；横向对照时建议固定模型温度（若模型支持）或对同一配置多次重复运行取统计趋势。
