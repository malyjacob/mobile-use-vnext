# 验证记录：codex/gpt-6.2-sol（high）全量 E2E 基准评测与 Tasks.org 引导页提示词更新

**是否涉及实机**：是（OnePlus `PKR110`，序列号 `3B1F4SE75CY4B0NW`，Android 16 / API 36，`arm64-v8a`，非 root；手机端生产服务 `release=0.57.0`、`contract_version=45`，经 `adb forward` 转发 `18881->18880` 与 `18883->18882`）。

- **验证日期**：2026-12-08
- **基线提交**：`ccad286e727c7dcc28dca8cac1c005560f37cdb2`（分支 `master`）
- **实现与记录提交**：本记录所在提交（基线 `ccad286e727c7dcc28dca8cac1c005560f37cdb2`，改动 [fixtures.py](../../eval/mobile_use_eval/fixtures.py) 与 [test_oracles.py](../../eval/tests/test_oracles.py)；未改动 Go/Java/XML 生产源码与 `docs/`）
- **主机环境**：Windows，Python `3.13.15`（`eval/.venv`，`inspect-ai==0.3.295`、`mcp==2.3.0`、`pytest==9.2.0`）；模型网关 `http://127.0.0.1:3425/v1`（环境变量 `MAGPIE_BASE_URL` / `MAGPIE_API_KEY`，OpenAI Chat Completions 接口）

> 严格遵守日志与文档脱敏约束：本记录仅保留任务 ID、通过状态、枚举、布尔值、聚合计数与错误摘要；不包含任何 `MAGPIE_API_KEY`、MCP 接入密钥、原始界面树文本、截图图像或完整对话正文。

---

## 1. 现象、触发条件与分诊

1. **现象与触发条件**：Tasks.org（`org.tasks`）执行 `pm clear` 并在虚拟屏预热后，若题前未注入任务数据（如 `T01`、`X01` 等空库场景），再次打开时界面会停留在账号引导页（显示「添加账号」「继续但不同步」「导入 Tasks.org 备份」三项按钮）。同时，本轮需针对指定模型配置 `codex/gpt-6.2-sol`（`reasoning_effort=high`，走 `MAGPIE_BASE_URL` / `MAGPIE_API_KEY` 与 OpenAI Chat Completions 接口）执行全量 15 题 E2E 基准评测。
2. **分诊与流程裁剪（`maintenance/process.md` §1、§2、§7.2）**：提示词补充属于单点需求、无路线取舍、影响面局限在 `eval/` 测试套件内部，且不修改 MCP 契约、设备服务、Oracle 判分逻辑或公开面，因此跳过讨论与提案，直接修改提示词、补全先红后绿单测，并通过本记录归档验证证据。

---

## 2. 复现用例与离线单测（先红后绿）

1. **复现用例**：[test_tasks_prompts_include_onboarding_continue_without_sync](../../eval/tests/test_oracles.py#L145-L152)（校验 `T01`、`T02`、`T03`、`X01` 的 `spec.prompt` 均包含 `"继续但不同步"`，其余 11 题不包含）。
2. **修改前运行（先红）**：
   ```powershell
   ./eval/.venv/Scripts/pytest.exe eval/tests/test_oracles.py -k test_tasks_prompts_include_onboarding_continue_without_sync -v
   ```
   真实结果：`1 failed, 10 deselected in 2.70s`（`AssertionError: T01` 缺失 `"继续但不同步"` 指引）。
3. **修改后全量离线回归**：
   ```powershell
   ./eval/.venv/Scripts/pytest.exe eval/tests -v
   ```
   真实结果：**`28 passed in 4.70s`**（0 failed, 0 skipped）。

---

## 3. 根因、改动边界与同类核查

1. **根因与修改落点**：
   - 在 [eval/mobile_use_eval/fixtures.py](../../eval/mobile_use_eval/fixtures.py#L42-L45) 新增常量 `TASKS_ONBOARDING_INSTRUCTION`（明确打开 Tasks.org 若出现引导页直接点击「继续但不同步」进入本地列表、无需添加账号）。
   - 在 `build_task_specs()`（[fixtures.py](../../eval/mobile_use_eval/fixtures.py#L559-L564) 与 [L841](../../eval/mobile_use_eval/fixtures.py#L841)）中以 `_finalize_spec` 按 `PKG_TASKS in spec.target_packages` 统一注入该指引，位于 `NO_SHELL_BYPASS_INSTRUCTION` 之前。
2. **同类核查结论**：
   - 全局检索 `PKG_TASKS` / `org.tasks` 任务定义，确认全部 15 道题目中仅 `T01`、`T02`、`T03`、`X01` 目标包含 Tasks.org；4 题均已由统一路径覆盖并通过单测断言。
   - 其余 4 款应用（Markor、Fossify Calendar、Kiwix、VLC）分别在各自前置引导或受控导入流程中完成初始化，不存在同类云账号同步引导页。
   - 正式文档 [docs/benchmark.md](../../docs/benchmark.md#L65) 第 2.3 节已写明 Tasks.org 无需登录任何云端同步账号，与本次提示词一致，未改动 `docs/`。
3. **改动边界**：未修改 `cmd/*`、`internal/*`、`android-control/*`、`release/versions.json`、Oracle 判分条件及样本 `message_limit` / `working_limit` 预算。

---

## 4. 指定模型配置与实机全量 15 题评测（已实测）

### 4.1 模型接入与运行时预检

- **Inspect AI 模型映射**：使用 `openai-api/magpie/codex/gpt-6.2-sol`（由 `OpenAICompatibleAPI` 自动解析 `MAGPIE_BASE_URL` 与 `MAGPIE_API_KEY`，强制走 `/v1/chat/completions` 接口）并传入 `--reasoning-effort high`。
- **接口与多轮冒烟检查**：
  - `/v1/models` 确认存在 `codex/gpt-6.2-sol`；
  - 实测 `/v1/chat/completions` 在 `reasoning_effort="high"` 下返回 `reasoning_content` 与 `usage.completion_tokens_details.reasoning_tokens`；
  - 实测加载全部 14 个 MCP 工具 Schema 后可正常生成无显式 `null` 的 `act` 参数、处理工具附带截图回传以及带 `reasoning_tokens` 的多轮工具调用回放。
- **一键预检**：
  ```powershell
  ./eval/scripts/run-bench.ps1 -PreflightOnly -Model "openai-api/magpie/codex/gpt-6.2-sol" -ModelBaseUrl $env:MAGPIE_BASE_URL -ReasoningEffort "high"
  ```
  真实结果：`setup-bench.ps1 -CheckOnly` 输出 `[PASS] All benchmark preflight checks passed.`；`preflight_bench.py` 输出 `[OK] MCP virtual preflight passed: mode=virtual can_start=True` 与 `[PASS] Runtime preflight checks passed.`。

### 4.2 全量 15 题执行与汇总指标

- **实际执行命令**：
  ```powershell
  ./eval/scripts/run-bench.ps1 -Model "openai-api/magpie/codex/gpt-6.2-sol" -ModelBaseUrl $env:MAGPIE_BASE_URL -ReasoningEffort "high" -LogDir "eval/logs/gpt-6.2-sol-high"
  ```
- **运行参数**：`with_instructions=true`、`with_skill=true`、`result_mode=text`、`--max-samples 1`、`--reasoning-effort high`。
- **总体结果**：Inspect 退出码 `0`（`status=success`），总墙钟耗时 **`0:20:08`**，单题平均工作耗时 **`79.91s`**，**通过率 `13/15`（`86.7%`）**，`setup_error_count=0`，`violated_shell_ui_bypass=0`。
- **Token 汇总**：`total_tokens=4,771,464`（`input_tokens=584,974`、`cached_tokens=4,174,720`、`output_tokens=11,770`、`reasoning_tokens=748`）。
- **工具调用汇总（共 `270` 次）**：`act=163`、`app=39`、`wait_for=20`、`start=15`、`end=12`（`agent_called_end_rate=80.0%`）、`status=10`、`observe=4`、`watch=3`、`snap=2`、`inspect=2`、`shell=0`、`keepalive=0`、`notify=0`、`diagnose=0`；`image_true_calls=7`；`full/delta=120/100`。
- **错误与自愈汇总**：HTTP `409=2`（`target_changed=2`）、`422=1`（`unsupported_node_action=1`）、`503=0`、`504=0`；`auto_recovery_total=1`（`C01` 触发 `container_rebind`）。
- **本地报表与日志产物（已由 `.gitignore` 忽略，不入库）**：
  - `eval/logs/gpt-6.2-sol-high/2026-12-08T07-08-39-00-00_mobile-use-e2e_VHNfiyNKZLA9L2RgvQnTjw.eval`
  - `eval/reports/gpt-6.2-sol-high.json` 与 `eval/reports/gpt-6.2-sol-high.md`（由 `./eval/.venv/Scripts/python.exe -m mobile_use_eval.report` 生成）

### 4.3 分题明细表（脱敏白名单）

| Task | Result | SetupErr | Time (s) | Messages | Tokens | Tools | 409 | 422 | watch | snap | img=true | full/delta | End | Bypass |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| C01 | PASS | False | 81.48 | 40 | 307284 | 19 | 0 | 0 | 0 | 0 | 0 | 9/9 | False | False |
| C02 | PASS | False | 88.58 | 40 | 317290 | 19 | 0 | 0 | 0 | 0 | 0 | 10/7 | True | False |
| C03 | PASS | False | 78.81 | 33 | 244585 | 15 | 0 | 0 | 0 | 0 | 0 | 5/7 | True | False |
| K01 | PASS | False | 68.23 | 34 | 294044 | 16 | 1 | 0 | 0 | 0 | 0 | 10/2 | True | False |
| K02 | PASS | False | 42.95 | 23 | 203308 | 10 | 0 | 0 | 0 | 0 | 1 | 4/3 | True | False |
| M01 | PASS | False | 53.39 | 31 | 219708 | 14 | 0 | 0 | 0 | 0 | 0 | 5/6 | True | False |
| M02 | PASS | False | 59.60 | 35 | 273062 | 16 | 0 | 0 | 0 | 0 | 0 | 9/4 | True | False |
| M03 | FAIL | False | 83.53 | 40 | 338772 | 19 | 0 | 0 | 0 | 0 | 0 | 9/8 | False | False |
| T01 | PASS | False | 66.01 | 36 | 264236 | 17 | 0 | 0 | 0 | 1 | 1 | 5/7 | True | False |
| T02 | PASS | False | 82.50 | 37 | 307775 | 17 | 0 | 0 | 0 | 0 | 5 | 6/8 | True | False |
| T03 | PASS | False | 69.02 | 40 | 295973 | 19 | 0 | 0 | 0 | 0 | 0 | 8/7 | True | False |
| V01 | FAIL | False | 133.49 | 40 | 373756 | 19 | 1 | 0 | 3 | 0 | 0 | 6/8 | False | False |
| V02 | PASS | False | 38.15 | 23 | 150569 | 10 | 0 | 1 | 0 | 0 | 0 | 5/1 | True | False |
| X01 | PASS | False | 122.11 | 60 | 639969 | 30 | 0 | 0 | 0 | 1 | 0 | 13/12 | True | False |
| X02 | PASS | False | 130.78 | 60 | 541133 | 30 | 0 | 0 | 0 | 0 | 0 | 16/11 | True | False |

### 4.4 观察结论与 2 道 FAIL 归因

1. **Tasks.org 引导页实战验证**：回查工具结果轨迹，空库题目 `T01` 与 `X01` 在打开 `org.tasks` 时实际出现了引导页（工具界面树含 `"继续但不同步"`），模型按新增提示词继续操作后均 **`PASS`**；带种子题目 `T02` 与 `T03` 未出现引导页且均 **`PASS`**（Tasks.org 相关 `4/4 PASS`）。
2. **`M03` FAIL（到达消息上限）**：`Message limit reached. count: 40; limit: 40`。打开 `report_q4.md` 后先连续向上滚动 5 次到达首段并用 `inspect` 读出首段代号，随后向下滚动 9 次至第 19 次工具调用时触及 40 条消息上限，未及提交最终回答。
3. **`V01` FAIL（到达消息上限）**：`Message limit reached. count: 40; limit: 40`。受控 10 秒视频的第 1 幕（前 2 秒）在 `act(tap)` 判稳与模型响应间隙内已播放完毕，模型为抓全片头反复退出重播并累计执行 3 次 `watch`，至第 19 次工具调用时触及 40 条消息上限。两道失败均无 `setup_error`、无服务端异常、无 `shell` 绕过。

---

## 5. 设备清理与跑后核验

- `run-bench.ps1` `finally` 自动执行 `eval/scripts/cleanup_bench.py` 退出码 `0`（5 款 App `force-stop`、Markor 目录清空、Fossify Calendar 重置及隐私守卫校验、Tasks.org 重置并重授 `POST_NOTIFICATIONS`、伴生 APK 临时文件清理）。
- 跑后复查 `./eval/scripts/setup-bench.ps1 -CheckOnly` 输出 `[PASS] All benchmark preflight checks passed.`。
- 跑后复查 MCP `status`：`can_start=true`，最近虚拟屏会话 `session ended mode=virtual`（本机 ROM 存在既有 `recents_cleanup_unconfirmed` 边界，不阻断 `can_start=true`）。

---

## 6. 未覆盖项与边界

1. **Go 与 Android 全量测试及生产构建发布**：未执行。本次改动仅涉及 `eval/` 测试套件提示词与离线单测，零改动 Go/Java/XML 生产源码与契约。
2. **`docs/` 正式文档审计（`AGENTS.md` 第 15 条）**：未触发。本次未新增或修改任何 `docs/` 文件。
3. **A/B 消融对照与 `result_mode=both`**：未执行。本次仅运行 `with_instructions=true`、`with_skill=true`、`result_mode=text` 默认基线配置。
4. **`codex/gpt-6.2-sol` 的 OpenAI Responses API（`/v1/responses`）运行**：未执行。本次按要求仅测试 OpenAI Chat Completions 接口路径。
