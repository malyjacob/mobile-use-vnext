# 验证记录：基于 Inspect AI 与固定版本开源 App 的全虚拟屏 Agent E2E 基准套件

- 对应提案：[agent-e2e-benchmark.md](../proposals/implemented/agent-e2e-benchmark.md)
- 实现提交：`8172534819fdadd58df4906314cabe95f15ddb26`（`8172534`，分支 `master`）
- 验证日期：2026-12-08
- 主机环境：Windows，Python `3.13.15`（`eval/.venv`，`uv` 锁定 `inspect-ai==0.3.295`、`mcp==2.3.0`、`pytest==9.2.0`）
- 实机环境：OnePlus `PKR110`（序列号 `3B1F4SE75CY4B0NW`，Android 16 / API 36，`arm64-v8a`，非 root）；手机端生产服务 `release=0.57.0`、`contract_version=45`（未改动），经 `adb forward` 转发 `18881->18880`（HTTP）与 `18883->18882`（MCP）

> 严格遵守日志与文档脱敏约束：本记录不包含任何 MCP 接入密钥、`DEEPSEEK_API_KEY`、原始界面树文本、截图图像或 `.eval` 原始对话内容。

---

## 1. 已实现范围

1. **主机侧 Inspect AI E2E 基准套件（`eval/`）**：
   - `eval/pyproject.toml`、`eval/uv.lock`（锁 `inspect-ai==0.3.295`、`mcp==2.3.0` 等）与 `.gitignore`（忽略 `.state/`、`eval/.venv/`、`eval/logs/`、`eval/reports/`、`eval/.pytest_cache/`，豁免 `!eval/uv.lock`）。
   - `eval/apps-manifest.json` 与 `eval/scripts/setup-bench.ps1`（5 款固定版本开源 App、离线中文维基化学 `.zim`、10s 测试视频 `bench_watch_10s.mp4`、`com.mobileuse.probe` 伴生权限与 Fossify Calendar 隐私隔离校验）。
   - `eval/mobile_use_eval/{mcp_client.py,adb.py,fixtures.py,oracles.py,tasks.py,report.py}`：协议头兼容薄适配层、15 道虚拟屏任务（`M01–M03`、`C01–C03`、`T01–T03`、`K01–K02`、`V01–V02`、`X01–X02`）、O2 混合确定性 Oracle、防 `shell` 绕过与 `max_samples=1` 守卫、白名单轨迹汇总报表。
2. **O2 伴生测试目标扩展（`android-control/test-target/`）**：
   - 新增 `BenchTasksBridgeReceiver.java`（受 `android.permission.DUMP` 保护，支持 `com.mobileuse.probe.action.BENCH_QUERY_TASKS`、`BENCH_SEED_TASKS`、`BENCH_CREATE_LIST`、`BENCH_GRANT_ICS_URI`，通过 `content://org.tasks.api/v0/{accounts,lists,tasks}` 读写本地 Tasks.org 数据）与纯 Android SDK `BenchFileProvider.java`。
3. **正式文档与目录表**：
   - 新增 `docs/benchmark.md`，在 `README.md`、`docs/runbook.md`、`docs/integration.md` 建立交叉引用链接，在 `AGENTS.md` 目录表追加 `eval/` 行。

---

## 2. 离线单测与反向对照（已实测）

主代理亲自执行全量 Python 测试套件：

```powershell
& eval/.venv/Scripts/pytest.exe eval/tests -v
```

真实结果：**`25 passed in 4.46s`**（0 failed, 0 skipped），其中 4 项提案必选反向对照全部通过：
- `test_reverse_missing_proto_strip_fails_compat_server`：不剥离 `MCP-Protocol-Version: 2025-11-25` 时，严格模拟 `go-sdk v1.8.0` 的本地服务端返回 `400` 失败。
- `test_reverse_max_samples_not_one_rejected`：`max_samples=2` 或 `None` 被 `validate_max_samples` 显式拒绝。
- `test_reverse_shell_bypass_rejected_on_ui_task`：UI 任务轨迹中通过 `shell` 写入 `trip_plan.md` 即使落盘内容正确仍被判定 `INCORRECT`。
- `test_reverse_calendar_system_permission_guard`：`org.fossify.calendar` 持有 `READ_CALENDAR`/`WRITE_CALENDAR` `granted=true` 时触发隐私守卫中止。

其余 21 项覆盖清单完整性、禁止 `pm clear` 保护、`tasks.py` 经 Inspect AI 文件路径加载器在 Python 3.13 下无报错加载、UUID `sample_id` 钩子解析、动态日期跨年滚动、`ERROR_HTTP_STATUS_MAP` 与 `internal/protocol/errors.go` 对齐、15 题 Oracle、`BENCH_GRANT_ICS_URI` 与 `inspect` 视图切换、以及白名单报告聚合。

---

## 3. 伴生 APK 构建与实机 O2 闭环（已验证）

1. **隔离构建与覆盖安装**：
   - 命令：`./scripts/build-probe.ps1 -Isolated` → 退出码 `0`，产出 `android-control/build-probe/test-target/probe.apk`（未改动生产 `control.apk` 或既有 `probe` 密钥别名）。
   - 命令：`adb install -r android-control/build-probe/test-target/probe.apk` + `pm grant com.mobileuse.probe org.tasks.permission.READ_TASKS/WRITE_TASKS` → `Success`，`dumpsys package com.mobileuse.probe` 确认两项权限 `granted=true`。
2. **环境体检脚本**：
   - 命令：`./eval/scripts/setup-bench.ps1 -CheckOnly`
   - 真实结果：`[PASS] All benchmark preflight checks passed.`（确认 5 款 App 版本精确匹配、Markor `MANAGE_EXTERNAL_STORAGE=allow`、Fossify Calendar `READ_CALENDAR/WRITE_CALENDAR granted=false`、双素材设备侧 SHA-256 一致、伴生权限就绪、`http://127.0.0.1:18881/health` 返回 `release=0.57.0 contract=45`）。
3. **Tasks.org O2 读写与 UI 可见性实机验证（关闭 U1）**：
   - 验证 `pm clear org.tasks` → `warm_tasks_app_virtual` 解除 `stopped=true` → `BENCH_SEED_TASKS` 自动引导默认本地账户并写入自定义列表与任务 → `BENCH_QUERY_TASKS` 读回精确 JSON（`title`/`priority`/`due_date`/`completed`/`notes`/`list_name`）→ 虚拟屏 UI 正确展示。
4. **Fossify Calendar C03 清理、`.ics` 受控导入与列表/详情回读实机验证**：
   - 执行 `reset_sample_environment(C03)` + `readback_calendar_events_virtual`：
     - `BENCH_GRANT_ICS_URI` 返回 `result=-1`（`ok: true`），受控虚拟屏 `am start` 打开导入弹窗并点击可点按钮 `"确定"` 完成导入。
     - `readback_calendar_events_virtual` 经全量 `inspect` 切换至 `"简单活动列表"` 并读回全部 3 条种子事件（`[C03] 临时取消会议`、`[C03] 保留例会A`、`[C03] 保留例会B`）及详情页日期/时间/备注/本地日历信息（`exit 0`）。

---

## 4. Inspect AI 实机 E2E 与报表闭环（已验证）

### 4.1 离线可控回退路径（`mockllm/model`）

```powershell
& eval/.venv/Scripts/inspect.exe eval eval/mobile_use_eval/tasks.py `
  --model mockllm/model --max-samples 1 -T task_ids=M01 --log-dir eval/logs/mock-smoke
```

真实结果：退出码 `0`（总耗时 `0:00:05`，0 hook 异常），完整走通 `on_task_start`（健康/清单/隐私/虚拟屏预检）→ `on_sample_start`（M01 重置）→ `react` → `mobile_use_scorer`（`accuracy=0.000`）→ `on_sample_end`（会话清理与强停）→ `on_task_end`。

### 4.2 真实大模型代表性子集（`deepseek/deepseek-flash`，`M01,T01,V01`）

```powershell
& eval/.venv/Scripts/inspect.exe eval eval/mobile_use_eval/tasks.py `
  --model deepseek/deepseek-flash `
  --model-base-url https://api.deepseek.com/v1 `
  --reasoning-effort max `
  --max-samples 1 `
  -T task_ids=M01,T01,V01 `
  --log-dir eval/logs/deepseek-live
```

真实结果：退出码 `0`，总耗时 `0:02:10`，**`accuracy = 1.000`（3/3 PASS）**，总 Token `576,763`（Input `25,766` / Cache Read `540,288` / Output `10,709` / Reasoning `7,095`）。

随后执行白名单轨迹报表导出：

```powershell
& eval/.venv/Scripts/python.exe -m mobile_use_eval.report `
  eval/logs/deepseek-live/2026-12-07T18-40-00-00-00_mobile-use-e2e_88pSAj6Jtqd67A28YtwZK4.eval `
  --json-out eval/reports/deepseek-live.json `
  --md-out eval/reports/deepseek-live.md
```

导出指标摘要（脱敏白名单）：

| Task | Result | SetupErr | Time (s) | Messages | Tokens | Tools | 409 | 422 | watch | snap | img=true | full/delta | End | Bypass |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| M01 | PASS | False | 35.80 | 38 | 231,664 | 16 | 1 | 0 | 0 | 0 | 0 | 6/6 | True | False |
| T01 | PASS | False | 62.62 | 40 | 265,606 | 19 | 0 | 0 | 0 | 1 | 0 | 5/8 | False | False |
| V01 | PASS | False | 26.52 | 16 | 79,493 | 6 | 0 | 0 | 1 | 0 | 0 | 3/0 | True | False |

- 工具分布：`start=3, end=2, observe=1, wait_for=1, snap=1, watch=1, inspect=5, act=21, app=6`；语义错误：`node_disabled=1`（M01 中 Agent 自愈通过）；T01 触及 `message_limit=40` 后由 `SampleEnd` 钩子自动安全回收会话，V01 顺利接续执行。
- 评测结束后实机检查 MCP `status`：`can_start=True`、`session_state=ended`、`is_error=False`。

---

## 5. 正式文档审计与未执行项

1. **正式文档审计（`AGENTS.md` 第 15 条）**：独立只读审计 subagent（`docs-auditor`）对 `docs/benchmark.md`、`README.md`、`docs/runbook.md`、`docs/integration.md` 开展审计；首轮发现 `docs/benchmark.md` 3 处措辞与源码微小漂移（广播动作前缀与排障表两条错误字符串），修正后复检结论 **`AUDIT CLEAN`**。
2. **未执行项与理由**：
   - **Go 引擎与非引擎全量测试**：用户明确指示本次未影响引擎可跳过；实际零改动 `cmd/*`、`internal/*`、`android-control/app/*` 与 `release/versions.json`。
   - **生产单 APK（`control.apk`）与 `build/mcp-probe.exe` 发布**：本提案不涉及手机端生产代码或契约变更，不在交付范围内。
   - **全量 15 题真机 LLM 跑分**：初次验收按提案范围实跑 3 道跨类别代表题（`M01`、`T01`、`V01`）+ Calendar `C03` 与 Tasks.org 实机 O2 闭环，其余题目由 25 项离线单测覆盖；2026-12-08 后续按用户要求补跑剩余 12 题，见 §6。

---

## 6. 2026-12-08 剩余 12 题补跑（同一模型配置）

- **运行配置**：`deepseek/deepseek-flash`、`--model-base-url https://api.deepseek.com/v1`、`--reasoning-effort max`、`--max-samples 1`，题目 `M02,M03,C01,C02,C03,T02,T03,K01,K02,V02,X01,X02`；其余任务参数与 §4.2 相同（`with_instructions=true`、`with_skill=true`、`result_mode=text`）。
- **主机适配**：本机 `no_proxy` 含 `[::1]`，`httpx 0.29` 在创建客户端时把它当作非法端口并在任何请求前抛 `InvalidURL: Invalid port: ':1]'`。使用 `.state/eval-probe/run_inspect_sanitized.py` 在 Python 进程内把 `NO_PROXY/no_proxy` 收敛为 `localhost,127.0.0.1,::1` 后运行；该启动器位于被忽略的 `.state/`，不修改评测源码。
- **实际命令**：

  ```powershell
  $env:DEEPSEEK_API_KEY = [Environment]::GetEnvironmentVariable('DEEPSEEK_API_KEY','User')
  ./eval/.venv/Scripts/python.exe .state/eval-probe/run_inspect_sanitized.py eval eval/mobile_use_eval/tasks.py `
    --model deepseek/deepseek-flash `
    --model-base-url https://api.deepseek.com/v1 `
    --reasoning-effort max `
    --max-samples 1 `
    -T task_ids=M02,M03,C01,C02,C03,T02,T03,K01,K02,V02,X01,X02 `
    --log-dir eval/logs/deepseek-live
  ```
- **前置与收尾**：运行前后 `./eval/scripts/setup-bench.ps1 -CheckOnly` 均为 `[PASS] All benchmark preflight checks passed.`；`com.mobileuse.probe` 已安装且 `BENCH_QUERY_TASKS` 广播返回 `result=-1`，READ_TASKS/WRITE_TASKS 均 `granted=true`。服务 `release=0.57.0`、`contract_version=45`。结束后 `can_start=true`。
- **结果**：12 题全部完成，**5/12 PASS（41.7%）**，总耗时 `0:14:17`，总 Token `3,857,226`。
  - PASS：`C03`、`T02`、`T03`、`K02`、`V02`。
  - FAIL：`M02`、`M03`、`C01`、`C02`、`K01`、`X01`、`X02`。
- **失败归因**：7 题均为 `message_limit` 到达（单 App `40` / 跨 App `60`），`setup_error=false`，轨迹均为 `mode=virtual` 且未触发 `violated_shell_ui_bypass`；轨迹显示截止时仍在保存/收尾步骤（如 `C01`/`C02` 在保存对话框、`K01` 在提交最终回答前）。这是固定步数上限下的模型效率结果，不是探针/设备/服务故障。后续复核发现 `C02` 的失败属于日历日期格式假阴性，修复后复跑通过，见 §7。
- **全量合计**：连同 §4.2 的 `M01`/`T01`/`V01`，15 题单轮累计 **8/15 PASS（53.3%）**。
- **报表**：[剩余 12 题报告](../../eval/reports/deepseek-live-remaining.md)、[全量 15 题报告](../../eval/reports/deepseek-live-full.md)。

---

## 7. 2026-12-08 日历日期判分假阴性修复与复跑

- **发现**：Fossify Calendar 活动列表把日期显示为 `十二月 13 星期日`，而 `eval/mobile_use_eval/oracles.py` 的 `_date_matches_text()` 只识别 `2026-12-13`、`12月13日`、`13.12.`、`12/13` 等数字格式，导致 `C02` 与 `X02` 等日期型日历题在数据实际正确时被判 FAIL。首轮 `X02` 运行后的设备回读显示 `客户现场回访`（2026-12-13 15:00–16:00，四楼接待室）与 `inbox.md` 的 `[x]` 均正确，但原评分器报告 `X02 ... not found`，确认是假阴性。
- **先红复现**：新增 `eval/tests/test_oracles.py::test_x02_calendar_localized_month_date_is_recognized`，修复前运行失败并复现 `X02 calendar event (...) not found`；修复后通过。
- **修复**：`_date_matches_text()` 先归一化树文本中的 ` | ` 分隔符，再补充中文月份数字（`一月`–`十二月`）与日期数字的匹配；未改变 Oracle 判据字段（标题、日期、起止时间、备注）或任务步数限制。
- **回归**：`./eval/.venv/Scripts/pytest.exe eval/tests -q` → **26 passed**。
- **修复后复跑（同一模型配置）**：`C01,C02,X02` 三题，结果 `C02 PASS`、`C01 FAIL`、`X02 FAIL`；其中 `C02` 的 PASS 证明日期格式问题已修复。`C01` 仍为 `message_limit=40` 截止；`X02` 的两次修复后复跑未在 `60` 条消息内完成日程创建（模型采样波动），不改变首轮实际数据已满足判据的事实，但最终报告保留原始运行记录并在 §6/§7 分列。
- **报表**：[修复后复跑报告](../../eval/reports/deepseek-live-oraclefix.md)。
- **设备清理**：删除 `/sdcard/Documents/markor/inbox.md` 测试文件；`pm clear org.fossify.calendar` 与 `pm clear org.tasks` 后重新授予 `POST_NOTIFICATIONS`；五款基准 App 均 `force-stop`。清理后 `setup-bench.ps1 -CheckOnly` 再次 `PASS`，全部 App 版本/权限/素材不变。

---

## 8. 2026-12-08 一键预检、评测与清理脚本

- **新增脚本**：
  - `eval/scripts/preflight_bench.py`：检查 `/health`、读取 MCP 密钥、完成 MCP initialize、虚拟屏 start/end 并确认 `can_start=true`；不启动任何样本。
  - `eval/scripts/cleanup_bench.py`：强制停止 5 款 App，清空 Markor 基准目录，重置 Calendar/Tasks 私有数据并重新授予 `POST_NOTIFICATIONS`，清理伴生 APK 临时文件，最后再次 force-stop。
  - `eval/scripts/run-bench.ps1`：串联 `setup-bench.ps1 -CheckOnly` → `preflight_bench.py` → `inspect eval` → `cleanup_bench.py`；清理放在 `finally`，Inspect 退出码非零或抛异常也会执行。
- **命令级验证**：
  - `preflight_bench.py`：`[PASS] Runtime preflight checks passed.`（`mode=virtual can_start=True`）。
  - `cleanup_bench.py`：`[PASS] Benchmark cleanup and restore complete`（设备在线、5 App force-stop、Markor 清空、Calendar 隐私守卫、Tasks 通知权限、探针临时文件清理均成功）。
  - `run-bench.ps1 -PreflightOnly`：两阶段预检均 `PASS`，未启动样本。
  - `run-bench.ps1 -TaskIds M01 -Model mockllm/model ...`：Inspect 退出 `0`，随后自动清理 `PASS`。
  - `run-bench.ps1 -TaskIds INVALID ...`：Inspect 退出 `1`（未知任务被拒绝），随后仍自动清理 `PASS`，验证失败路径的收尾。
- **主机代理环境修复**：`mcp_client.py` 的 `check_health()` 与 `httpx2.AsyncClient` 对 loopback 使用 `trust_env=False`，避免主机 `no_proxy` 中的 `[::1]` 被 httpx 解析成非法端口；新增 `test_check_health_ignores_host_proxy_environment`，`eval/tests` 共 **27 passed**。
- **文档**：`docs/benchmark.md` 新增 §3.3 一键运行说明。独立只读文档审计首轮发现 3 项（检查范围措辞、`-PreflightOnly` 依赖 API Key、`-HealthUrl` 透传），修正后复检 **`AUDIT CLEAN`**。
