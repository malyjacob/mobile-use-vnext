# 对照验证报告：codex/gpt-6.2-sol（high）vs deepseek/deepseek-flash（max）全量 15 题 E2E 基准

**是否涉及实机**：是（同一台 OnePlus `PKR110`，序列号 `3B1F4SE75CY4B0NW`，Android 16 / API 36，`arm64-v8a`，非 root；手机端生产服务 `release=0.57.0`、`contract_version=45`，经 `adb forward` 转发 `18881->18880` 与 `18883->18882`）。

- **评测日期**：2026-12-08（同日连续两轮完整执行，每轮前后均通过洁净复位与环境核验）
- **对应提交**：本报告所在提交（基线 `ccad286e727c7dcc28dca8cac1c005560f37cdb2` + [fixtures.py](../../eval/mobile_use_eval/fixtures.py) Tasks.org 引导页提示词更新）
- **分轮详细验证记录**：
  - `codex/gpt-6.2-sol`（`high`）：[e2e-bench-gpt-6.2-sol-high.md](e2e-bench-gpt-6.2-sol-high.md)
  - `deepseek/deepseek-flash`（`max` 复跑）：[e2e-bench-deepseek-flash-rerun.md](e2e-bench-deepseek-flash-rerun.md)
- **离线联合报表产物（`.gitignore` 忽略，不入库）**：`eval/reports/gpt62-vs-deepseek-rerun.{md,json}`

> 严格遵守日志与文档脱敏约束：本报告仅汇总任务 ID、通过状态、枚举、布尔值、聚合计数与错误分类；不包含任何 API Key、MCP 接入密钥、原始界面树、截图图像或完整对话正文。

---

## 1. 对照前提与变量控制

两轮评测除被测模型、推理强度与模型 API 网关外，其余硬件、软件、套件与环境条件严格一致：

| 控制维度 | 固定取值 / 条件 |
| :--- | :--- |
| 设备与系统服务 | OnePlus `PKR110`（SDK 36）、`com.mobileuse.vnext` `0.57.0`（契约 `45`）、5 款固定版本开源 App + `com.mobileuse.probe` |
| 评测模式与并发 | `mode=virtual`、`--max-samples 1`、严格串行执行 |
| 提示词与输入模式 | 同一套 15 题（含最新 Tasks.org「继续但不同步」引导页提示词）、`with_instructions=true`、`with_skill=true`、`result_mode=text` |
| 判分与步数上限 | 同一硬 Oracle 与日历中文月份匹配逻辑；单 App `message_limit=40` / `working_limit=180s`，跨 App（`X01`–`X02`）`message_limit=60` / `working_limit=300s` |
| 跑前洁净度 | 两轮前均确认 `setup-bench.ps1 -CheckOnly` 与 `preflight_bench.py` `PASS`、`can_start=true`、Markor 目录为空、`org.tasks`/`org.fossify.calendar` `stopped=true`、VLC 空闲 |
| 差异变量 | A 组：`openai-api/magpie/codex/gpt-6.2-sol`（`http://127.0.0.1:3425/v1`，Chat Completions，`--reasoning-effort high`）<br/>B 组：`deepseek/deepseek-flash`（`https://api.deepseek.com/v1`，Chat Completions，`--reasoning-effort max`） |

---

## 2. 核心汇总指标对照

| 指标 | `codex/gpt-6.2-sol` (`high`) | `deepseek/deepseek-flash` (`max` 复跑) | 差值 / 对比结论 |
| :--- | :---: | :---: | :--- |
| **全量通过率** | **13 / 15（86.7%）** | 10 / 15（66.7%） | `gpt-6.2-sol` 高 **+20.0 pct（+3 题）** |
| **Setup Error / Shell 绕过** | `0` / `0` | `0` / `0` | 双方均严格合规 |
| **总墙钟耗时** | 0:20:08 | **0:16:26** | `deepseek-flash` 快 `3m42s`（`-18.4%`） |
| **单题平均工作耗时** | 79.91s | **65.13s** | `deepseek-flash` 快 `-18.5%` |
| **主动 `end` 收尾率** | **80.0%（12/15）** | 33.3%（5/15） | `gpt-6.2-sol` 裕量更充裕 |
| **总工具调用次数** | **270 次** | 277 次 | 总量相近，分布显著不同 |
| **语义报错总数（409 / 422 / 503 / 504）** | **3（2 / 1 / 0 / 0）** | 10（9 / 1 / 0 / 0） | `gpt-6.2-sol` 出错率仅 `1.1%`（vs `3.6%`） |
| **自动恢复（`auto_recovery`）** | 1 次（`container_rebind`） | 0 次 | — |
| **关键工具使用结构** | `act=163`, `app=39`, `wait_for=20`, `observe=4`, `snap=2`, `watch=3`, `inspect=2`, `status=10`, `shell=0` | `act=160`, `app=39`, `wait_for=15`, `observe=14`, `snap=16`, `watch=2`, `inspect=10`, `status=0`, `shell=0` | `gpt-6.2-sol` 少轮询、多 `wait_for`、少全树 `inspect` |
| **`image=true` 按需截图** | **7 次** | 1 次 | `gpt-6.2-sol` 用 `act(image=true)` 替代事后 `snap` |
| **观察树 `full / delta`** | `120 / 100` | `109 / 97` | — |
| **Total Tokens** | 4,771,464 | **4,332,760** | `gpt-6.2-sol` 多 `+10.1%` |
| ├─ Input（未命中缓存） | 584,974 | **134,406** | `gpt-6.2-sol` 为 **4.35×**（含多图与前缀缓存结构差异） |
| ├─ Cached Read（命中缓存） | 4,174,720（命中率 `87.71%`） | 4,142,720（命中率 **`96.86%`**） | `deepseek-flash` 前缀缓存命中极高 |
| ├─ Output（含推理） | **11,770** | 55,634 | `gpt-6.2-sol` 输出仅为 **21.2%**（约 1/5） |
| └─ Reasoning Tokens | **748** | 33,569 | `deepseek-flash` 每轮展开思考；`gpt-6.2-sol` 选择性按需思考 |

---

## 3. 15 题逐题对照

| 题号 | 类别 | `gpt-6.2-sol` (`high`) | `deepseek-flash` (`max`) | 差值与归类 |
| :--- | :--- | :--- | :--- | :--- |
| **M01** | Markor | **PASS**（53.39s, 14 tools, 0 err, end=True, 219,708 tok） | **PASS**（50.15s, 16 tools, 1 err, end=True, 215,365 tok） | 同过，`gpt` 少 2 步且零报错 |
| **M02** | Markor | **PASS**（59.60s, 16 tools, 0 err, end=True, 273,062 tok） | **PASS**（51.65s, 19 tools, 1 err, end=False, 264,893 tok） | 同过，`gpt` 少 3 步并收尾 |
| **M03** | Markor | **FAIL**（83.53s, 19 tools, 0 err, end=False, 338,772 tok） | **FAIL**（61.32s, 19 tools, 1 err, end=False, 284,478 tok） | **同挂**：均达 40 消息上限 |
| **C01** | Calendar | **PASS**（81.48s, 19 tools, 0 err, end=False, 307,284 tok） | **FAIL**（52.28s, 19 tools, 0 err, end=False, 259,743 tok） | **`gpt` 独占通过** |
| **C02** | Calendar | **PASS**（88.58s, 19 tools, 0 err, end=True, 317,290 tok） | **PASS**（74.43s, 19 tools, 0 err, end=False, 278,445 tok） | 同过，`gpt` 完成 `end` |
| **C03** | Calendar | **PASS**（78.81s, 15 tools, 0 err, end=True, 244,585 tok） | **PASS**（63.99s, 12 tools, 0 err, end=True, 162,874 tok） | 同过，`deepseek` 少 3 步更快 |
| **T01** | Tasks | **PASS**（66.01s, 17 tools, 0 err, end=True, 264,236 tok） | **PASS**（69.73s, 19 tools, 0 err, end=False, 264,922 tok） | 同过，`gpt` 少 2 步且更快 |
| **T02** | Tasks | **PASS**（82.50s, 17 tools, 0 err, end=True, 307,775 tok） | **PASS**（79.74s, 19 tools, 0 err, end=True, 278,223 tok） | 同过，`gpt` 少 2 步 |
| **T03** | Tasks | **PASS**（69.02s, 19 tools, 0 err, end=True, 295,973 tok） | **PASS**（57.28s, 19 tools, 0 err, end=False, 240,125 tok） | 同过（`gpt` 第 17 步已 `end`，后查 2 次 `status`） |
| **K01** | Kiwix | **PASS**（68.23s, 16 tools, 1 err, end=True, 294,044 tok） | **PASS**（79.31s, 16 tools, 0 err, end=False, 289,073 tok） | 同过，`gpt` 更快且完成 `end` |
| **K02** | Kiwix | **PASS**（42.95s, 10 tools, 0 err, end=True, 203,308 tok） | **PASS**（52.31s, 13 tools, 0 err, end=True, 263,059 tok） | 同过，`gpt` 少 3 步更快（`image=true` 省步） |
| **V01** | VLC | **FAIL**（133.49s, 19 tools, 1 err, end=False, 373,756 tok） | **FAIL**（92.18s, 19 tools, 2 err, end=False, 313,747 tok） | **同挂**：均错过第 1 幕后重播耗尽 40 消息 |
| **V02** | VLC | **PASS**（38.15s, 10 tools, 1 err, end=True, 150,569 tok） | **PASS**（22.30s, 9 tools, 1 err, end=True, 113,582 tok） | 同过 |
| **X01** | Cross-App | **PASS**（122.11s, 30 tools, 0 err, end=True, 639,969 tok） | **FAIL**（83.34s, 30 tools, 1 err, end=False, 625,185 tok） | **`gpt` 独占通过**（`deepseek` 在 Tasks 保存前耗尽预算） |
| **X02** | Cross-App | **PASS**（130.78s, 30 tools, 0 err, end=True, 541,133 tok） | **FAIL**（86.89s, 29 tools, 3 err, end=False, 479,046 tok） | **`gpt` 独占通过**（`deepseek` 因 `text_target_uncertain` 卡壳） |

- **分类统计**：
  - 双方同过：**10 题**（`M01`、`M02`、`C02`、`C03`、`T01`、`T02`、`T03`、`K01`、`K02`、`V02`）
  - `gpt-6.2-sol` 独占通过：**3 题**（`C01`、`X01`、`X02`；跨应用 `2/2` vs `0/2`）
  - `deepseek-flash` 独占通过：**0 题**
  - 双方同挂：**2 题**（`M03`、`V01`）

---

## 4. 工具策略、推理风格与失败机制对比

1. **步数裕量与容错率决定高难度长链路胜负**：
   - 常规单 App 任务中，`gpt-6.2-sol` 每题普遍少用 `1–3` 步且更少踩错（全套语义报错 `3` 次 vs `10` 次），使其在 `C01`、尤其是 30 步跨应用任务 `X01`/`X02` 中能够完整保存、回写并调用 `end`。
   - `deepseek-flash` 本轮即便是通过的 `M02`、`C02`、`T01`、`T03`、`K01` 五题也全部打满边界而未能主动 `end`；一旦中途出现 `text_target_uncertain`（`X02` 连错 3 次耗掉近 10 步）、禁点 `node_disabled`（`X01`）或重复 `app(find)`/`observe`/`snap` 浪费，就会在保存动作前撞上 `40`/`60` 消息上限。
2. **Playbook 规范遵守差异**：
   - **按需传图**：`gpt-6.2-sol` 使用 `act/wait_for(..., image=true)` 共 `7` 次、`snap` 仅 `2` 次（典型如 `K02` 用 `10` 步解决）；`deepseek-flash` `image=true` 仅 `1` 次、事后 `snap` 高达 `16` 次（`K01` `5` 次、`T01` `4` 次、`K02` `3` 次）。
   - **等待与局部查看**：`gpt-6.2-sol` 保持 `wait_for=20 / observe=4`、`inspect=2`；`deepseek-flash` 为 `wait_for=15 / observe=14`、`inspect=10`。
   - **一个值得注意的习惯差异**：`gpt-6.2-sol` 在 `9` 题调用 `end()` 后额外调用 `status()` 确认收尾（`status=10`，其中 `T03` 连查 2 次直到第 40 条消息）；而 `deepseek-flash` 本轮 `status=0`。该行为虽未降低通过率，但会固定占用 2–4 条消息预算。
3. **截然不同的推理与时延特征**：
   - `codex/gpt-6.2-sol`（`high`）输出极其精简（总输出 `11,770` tokens，平均约 `43.6 tokens/tool`），`reasoning_tokens` 合计仅 `748`（9 题为 `0`，仅 `V01` 达 `426`、`X02` `101`、`T02` `77` 等疑难决策时触发）；受单次请求往返耗时影响，单题均值 `79.91s`（比 `deepseek-flash` 慢约 `22.7%`），且因较多图像输入与更低前缀缓存命中率（`87.71%` vs `96.86%`），未命中缓存输入 Token 约为 `deepseek-flash` 的 `4.35×`（多出 `335%`）。
   - `deepseek/deepseek-flash`（`max`）每步稳定输出长思维链（`reasoning_tokens=33,569`、`output_tokens=55,634`），但整体墙钟更快（`16m26s` vs `20m08s`）。
4. **两条共性瓶颈（非单模型问题）**：
   - **`V01` 首幕 2 秒时序窗口**：10 秒测试视频第 1 幕 `RED 42` 仅持续前 `2s`。由于 `act(tap)` 判稳延迟叠加模型单步响应耗时，`watch` 实际开拍时第 1 幕往往已过，导致两款模型在本轮同条件运行中均因反复退出重播而撞上 40 消息上限（对比早期 `deepseek-live` 中 `watch` 恰好在 `0.6s` 内启动时仅 6 步通过）。
   - **`M03` 40 消息预算与初始位置**：两家均先向上滚动 `5` 步到文章开头读取 `ORION-884`，再向下滚动途中于第 19 次工具调用耗尽 40 消息上限。

---

## 5. 与早期分批基线的演进关系

对比 [agent-e2e-benchmark.md](agent-e2e-benchmark.md#L118-L153) 中的早期分批基线（`8/15 = 53.3%`，修日历日期判分后 `C02` 复跑过关为 `9/15`）：
- `deepseek-flash` 在本次统一复跑中通过率由早期 `8/15` 提升至 **`10/15（66.7%）`**（`M02`、`K01`、`C02` 均稳定通过），印证了日历判分修复与 Tasks.org 引导页提示词的有效性；
- 但同时 `C01`、`X01`、`X02` 仍未通过，且 `V01` 暴露出首幕抓帧时序波动。因此同套件下的最终横向基准结论以本报告两组同条件全量跑分为准。

---

## 6. 选型建议与测试边界

- **准确率 / 复杂跨应用任务优先**：选择 `codex/gpt-6.2-sol`（`86.7%` vs `66.7%`，跨应用 `2/2` 全过，报错率约 `1/3`，主动 `end` 率 `80.0%`）。
- **吞吐速度 / 文本缓存成本优先**：选择 `deepseek/deepseek-flash`（墙钟快 `18.4%`，未缓存输入 Token 少 `77.0%`，适合步数较短的单应用常规场景；但在长表单与跨应用 30 步上限附近裕量偏紧）。
- **未覆盖边界**：本对比仅覆盖 `result_mode=text`、`with_instructions=true`、`with_skill=true` 组合；未覆盖 `result_mode=both`、关闭 Playbook 的消融对照，以及 `codex/gpt-6.2-sol` 原生 `/v1/responses` 接口路径。
