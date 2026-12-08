# 验证记录：deepseek/deepseek-flash（max）同条件全量 15 题 E2E 基准复跑

**是否涉及实机**：是（OnePlus `PKR110`，序列号 `3B1F4SE75CY4B0NW`，Android 16 / API 36，`arm64-v8a`，非 root；手机端生产服务 `release=0.57.0`、`contract_version=45`，经 `adb forward` 转发 `18881->18880` 与 `18883->18882`）。

- **验证日期**：2026-12-08
- **基线提交**：`ccad286e727c7dcc28dca8cac1c005560f37cdb2`（分支 `master`）
- **实现与记录提交**：本记录所在提交（基线 `ccad286e727c7dcc28dca8cac1c005560f37cdb2`，含 [fixtures.py](../../eval/mobile_use_eval/fixtures.py) 与 [test_oracles.py](../../eval/tests/test_oracles.py) 的 Tasks.org 引导页提示词更新及 `ccad286` 已并入的日历中文月份日期判分修复；未改动 Go/Java/XML 生产源码与 `docs/`）
- **主机环境**：Windows，Python `3.13.15`（`eval/.venv`，`inspect-ai==0.3.295`、`mcp==2.3.0`、`pytest==9.2.0`）；模型接口 `https://api.deepseek.com/v1`（环境变量 `DEEPSEEK_API_KEY`），`NO_PROXY`/`no_proxy=localhost,127.0.0.1,::1`

> 严格遵守日志与文档脱敏约束：本记录仅保留任务 ID、通过状态、枚举、布尔值、聚合计数与错误摘要；不包含任何 `DEEPSEEK_API_KEY`、MCP 接入密钥、原始界面树文本、截图图像或完整对话正文。

---

## 1. 复跑背景与跑前清理核验

早期 `deepseek/deepseek-flash` 基线（见 [agent-e2e-benchmark.md](agent-e2e-benchmark.md#L118-L153)）分为两批执行且当时尚未加入 Tasks.org 引导页提示词、首轮尚存在日历中文月份日期判分假阴性，后续亦做过定向补跑。为与 [codex/gpt-6.2-sol（high）](e2e-bench-gpt-6.2-sol-high.md) 在完全一致的套件版本与设备洁净基线下作严格对照，本轮重跑全量 15 题。

### 1.1 跑前环境与设备清理核验（已实测）

| 核验项 | 命令 / 检查方式 | 实测结果 |
| :--- | :--- | :--- |
| 会话与清理状态 | `MobileUseControlClient.status()` | `can_start=true`，`session ended mode=virtual`，`cleanup complete exec=confirmed tasks=confirmed recents=confirmed display=confirmed` |
| 虚拟屏与显示器 | `adb shell dumpsys display` | 仅存在主屏 `Display Id=0` 与投屏 `Display Id=327 ("scrcpy")`，无残留 `MobileUse` 虚拟屏 |
| 进程与任务栈 | `adb shell ps -A` / `dumpsys activity recents` / `check_vlc_idle()` | 5 款基准 App（Markor、Fossify Calendar、Tasks.org、Kiwix、VLC）均无存活进程与活跃任务；VLC 状态 `vlc idle` |
| 存储与伴生文件 | `ls -la /sdcard/Documents/markor`、`run-as com.mobileuse.probe ls -la files` | Markor 目录 `total 0`；伴生 App `files/` 无 `bench-tasks-result.json`、`bench-tasks-seed.json`、`bench-ics` 残留 |
| 包复位与权限守卫 | `dumpsys package org.tasks` / `org.fossify.calendar` | 两款应用均处于 `stopped=true`（已 `pm clear`），`POST_NOTIFICATIONS granted=true`；Fossify Calendar `READ_CALENDAR`/`WRITE_CALENDAR` 均为 `granted=false` |
| 设备唤醒与供电 | `dumpsys power` / `window` / `battery` / `settings` | `mWakefulness=Awake`、`isKeyguardShowing=false`、`stay_on_while_plugged_in=7`、`USB powered=true`、电量 `54%` |
| 两阶段一键预检 | `./eval/scripts/run-bench.ps1 -PreflightOnly -Model "deepseek/deepseek-flash" -ModelBaseUrl "https://api.deepseek.com/v1" -ReasoningEffort "max"` | `[PASS] All benchmark preflight checks passed.` 与 `[PASS] Runtime preflight checks passed.`（`release=0.57.0`、`contract=45`、`mode=virtual`、`can_start=True`） |
| 模型接口连通 | `GET https://api.deepseek.com/v1/models` | HTTP `200`，可用模型含 `deepseek-flash` |

---

## 2. 执行参数与总体指标（已实测）

- **实际执行命令**：
  ```powershell
  ./eval/scripts/run-bench.ps1 `
    -Model "deepseek/deepseek-flash" `
    -ModelBaseUrl "https://api.deepseek.com/v1" `
    -ReasoningEffort "max" `
    -LogDir "eval/logs/deepseek-flash-rerun"
  ```
- **运行配置**：`with_instructions=true`、`with_skill=true`、`result_mode=text`、`--max-samples 1`、`--reasoning-effort max`。
- **总体结果**：Inspect 退出码 `0`（`status=success`），总墙钟耗时 **`0:16:26`**，单题平均工作耗时 **`65.13s`**，**通过率 `10/15`（`66.7%`）**，`setup_error_count=0`，`violated_shell_ui_bypass=0`。
- **Token 汇总**：`total_tokens=4,332,760`（`input_tokens=134,406`、`cached_tokens=4,142,720` [提示词缓存命中率 `96.86%`]、`output_tokens=55,634`、`reasoning_tokens=33,569`）。
- **工具调用汇总（共 `277` 次）**：`act=160`、`app=39`、`snap=16`、`wait_for=15`、`start=16`、`observe=14`、`inspect=10`、`end=5`（`agent_called_end_rate=33.3%`）、`watch=2`、`shell=0`、`keepalive=0`、`notify=0`、`status=0`、`diagnose=0`；`image_true_calls=1`；`full/delta=109/97`。
- **错误与自愈汇总**：HTTP `409=9`（`node_disabled=3`、`text_target_uncertain=3`、`node_not_found=2`、`target_changed=1`）、`422=1`（`unsupported_node_action=1`）、`503=0`、`504=0`；`auto_recovery_total=0`。
- **本地报表与日志产物（已由 `.gitignore` 忽略，不入库）**：
  - `eval/logs/deepseek-flash-rerun/2026-12-08T07-55-27-00-00_mobile-use-e2e_ULwzoPAAUe4aNmhkgNTzsQ.eval`
  - `eval/reports/deepseek-flash-rerun.json` 与 `eval/reports/deepseek-flash-rerun.md`

---

## 3. 分题明细表（脱敏白名单）

| Task | Result | SetupErr | Time (s) | Messages | Tokens | Tools | 409 | 422 | watch | snap | img=true | full/delta | End | Bypass |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| C01 | FAIL | False | 52.28 | 40 | 259743 | 19 | 0 | 0 | 0 | 0 | 0 | 7/9 | False | False |
| C02 | PASS | False | 74.43 | 40 | 278445 | 19 | 0 | 0 | 0 | 0 | 0 | 9/8 | False | False |
| C03 | PASS | False | 63.99 | 28 | 162874 | 12 | 0 | 0 | 0 | 0 | 0 | 5/5 | True | False |
| K01 | PASS | False | 79.31 | 36 | 289073 | 16 | 0 | 0 | 0 | 5 | 0 | 5/5 | False | False |
| K02 | PASS | False | 52.31 | 32 | 263059 | 13 | 0 | 0 | 0 | 3 | 0 | 2/5 | True | False |
| M01 | PASS | False | 50.15 | 36 | 215365 | 16 | 1 | 0 | 0 | 1 | 0 | 5/7 | True | False |
| M02 | PASS | False | 51.65 | 40 | 264893 | 19 | 1 | 0 | 0 | 0 | 0 | 7/8 | False | False |
| M03 | FAIL | False | 61.32 | 40 | 284478 | 19 | 1 | 0 | 0 | 0 | 0 | 12/2 | False | False |
| T01 | PASS | False | 69.73 | 40 | 264922 | 19 | 0 | 0 | 0 | 4 | 0 | 6/7 | False | False |
| T02 | PASS | False | 79.74 | 40 | 278223 | 19 | 0 | 0 | 0 | 0 | 0 | 8/9 | True | False |
| T03 | PASS | False | 57.28 | 40 | 240125 | 19 | 0 | 0 | 0 | 0 | 1 | 9/6 | False | False |
| V01 | FAIL | False | 92.18 | 40 | 313747 | 19 | 2 | 0 | 2 | 1 | 0 | 6/6 | False | False |
| V02 | PASS | False | 22.30 | 22 | 113582 | 9 | 0 | 1 | 0 | 0 | 0 | 5/1 | True | False |
| X01 | FAIL | False | 83.34 | 60 | 625185 | 30 | 1 | 0 | 0 | 1 | 0 | 14/9 | False | False |
| X02 | FAIL | False | 86.89 | 60 | 479046 | 29 | 3 | 0 | 0 | 1 | 0 | 9/10 | False | False |

---

## 4. 关键现象与 5 道未通过任务归因

1. **Tasks.org 引导页验证**：回查工具界面树轨迹，空库题 `T01` 与 `X01` 打开 `org.tasks` 时均实际出现了引导页按钮 `"继续但不同步"`，模型按提示词点击继续；带种子题 `T02`、`T03` 未出现引导页。Tasks.org 单应用 `T01`–`T03` 全部 `PASS`（其中 `T01` 与 `T03` 均在接近或达到 40 消息上限时完成了写入操作）。
2. **全部 5 道 `FAIL` 均因到达 `message_limit`（40 或 60）所致，无 `setup_error`、无服务故障、无 `shell` 绕过**：
   - **`C01`（40 消息，0 错误）**：前期执行了 2 次 `app(find)`，在日期与时间选择器交互耗时过多，未及点击保存即耗尽 40 消息上限。
   - **`M03`（40 消息，`node_not_found=1`）**：打开 `report_q4.md` 后先向上滚动 5 次到首段并用 `inspect` 读出首段，再向下滚动期间夹杂 1 次额外 `inspect` 查询且遇 1 次 `node_not_found`，在第 19 次工具调用时耗尽预算，未提交最终回答。
   - **`V01`（40 消息，`node_not_found=1`、`target_changed=1`）**：点击播放后 `watch` 抓取时已过前 2 秒的第 1 幕（`RED 42`），模型为补全片头退出并尝试重播共执行 2 次 `watch` 与 1 次 `snap`，在第 19 次工具调用耗尽预算。
   - **`X01`（60 消息，`node_disabled=1`）**：在 Kiwix 与 Markor 环节额外消耗数步（分开 3 次 `app(find)`、1 次 `snap` 与 1 次 Markor 禁点 `node_disabled` 重试），切换至 Tasks.org 点击「继续但不同步」并填写标题与计算结果备注后，刚好在第 30 次工具调用耗尽 60 消息上限，未及保存任务。
   - **`X02`（60 消息，`text_target_uncertain=3`）**：首步传入非法参数导致重调 `start`（`start=16`），随后在 Fossify Calendar 备注框连续触发 3 次 `text_target_uncertain` 并穿插 `snap`/`inspect`/`long_press`/`observe` 排障，耗尽 60 消息上限未能完成日程保存与 `inbox.md` 回写。

---

## 5. 跑后清理与边界

- `run-bench.ps1` `finally` 自动执行 `eval/scripts/cleanup_bench.py` 退出码 `0`；
- 跑后执行 `./eval/scripts/setup-bench.ps1 -CheckOnly` 输出 `[PASS] All benchmark preflight checks passed.`；
- 跑后复查 `MobileUseControlClient.status()`：`can_start=true`，`session ended mode=virtual`，`cleanup complete exec=confirmed tasks=confirmed recents=confirmed display=confirmed`。
- **未覆盖边界**：本轮仅执行主模型 `deepseek/deepseek-flash`（`--reasoning-effort max`、`with_instructions=true`、`with_skill=true`、`result_mode=text`），未改动生产代码与 `docs/`，未重跑 Go/Android 全量测试或构建发布产物。
