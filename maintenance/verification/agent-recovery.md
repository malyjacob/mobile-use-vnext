# Agent Recovery（v81）与 status 有限等待验证记录

涉及实机。2026-12-31，Windows amd64、Go 1.27.1、`GOEXPERIMENT=jsonv2`，真机 Redmi K80（`24117RK2CC`，Android 16，序列号 `17efb04a`，虚拟屏默认模式）。

- **提案提交**：`586d9dcd3e137e26c008640ac9b4af717d03754b`
- **实现提交**：`ad46dc6a64787c18a818b4a6c461f5c48084c279`（`ad46dc6`）
- **发行与契约版本**：`release_version=0.112.0`、`contract_version=81`、`android_version_code=118`（仅手改 `release/versions.json`，其余 Go/Java/XML 常量由 `scripts/generate-version.ps1` 生成）
- **提案归档**：[Agent Recovery 目录式提案](../proposals/implemented/agent-recovery/README.md)

---

## 1. 已实现范围

按已确认提案完整实施（不新增自动恢复行为、不系统重整 `error.details`/`warnings`/`note`、不新增提案外公开状态字段、生产路径不输出 `retry`）：

1. **公共 Recovery 契约与严格编解码**（`internal/protocol/recovery.go`、`requests.go`、`encode.go`、`responses.go`、`decode_response.go`、`errors.go`）：
   - `Recovery` 替换为封闭结构 `{action, call?, message?}`；5 种封闭动作 `retry` / `revise` / `check` / `user` / `stop`；仅 `check` 可携带封闭只读 `call`（`status` / `observe` / `snap` / `app`）；`message` 为 1–192 字节单行可打印去首尾空白 ASCII。
   - 保留独立 `status(O)` 顶层 `input_state`（`effective`/`expired`/`revoked`/`claimed`/`retired`）；移除旧 `Recovery.Entry`/`Reference`/`InputState`/`Cause`。
   - `status` 新增可选顶层 `wait_ms`（精确十进制整数字面量 `0–5000`）；`O` 引用配合正 `wait_ms` 严格返回 `422 invalid_request`。
   - `internal/imaging/imaging.go` 新增 `ErrOutputTooLarge` 包装 `ErrTooLarge` 区分输出预算超限与源图超限。
2. **引擎动态恢复与有限等待**（`internal/engine/recovery_facts.go`、`recovery.go`、`status_wait.go`、`recovery_status.go`、全部 14 工具与 15 子分支独立决策文件）：
   - 移除缓存型 `op.Recovery`；首响、重复 `P`、`status(P)` 与冻结终态均从有界 `opRecoveryRecord` + 当前锁内实时事实动态投影 `recovery`，绝不回放首响候选或已失效引用。
   - `status(wait_ms>0)` 使用每等待者独立缓冲通知通道集合 `statusWaiters`（无跨 `synctest` bubble `close`、空闲零分配）、单调 `stopEventSeq`、纯时间边界唤醒、单阶段等待及正等待返回禁止再推 `W`/`B` 的反循环约束；锁内不等待 I/O 或通道、不占普通工作位、不重复续租。
   - 覆盖全部 14 个工具、8 个 `act` 子分支（`tap`/`long_press`/`double_tap`/`pinch`/`swipe`/`scroll`/`key`/`text`）、7 个 `app` 子分支（`find`/`list`/`open`/`claim`/`handoff`/`close`/`kill`）与 `status` 三视图；`inspect` 与 `status` 业务错误改走可承载 `recovery` 的 409 结果出口。
3. **传输、客户端、手机 MCP、Windows 探针、评测与正式文档**：
   - `internal/httpapi`、`internal/client`（`StatusWithRequest`、`Error.MayHaveSent`）、`internal/mcp`（14 工具 schema 与目录指纹 `04b901ff230f93b29c574ae0e6b575ef284803d00cfe1ec6e87cfb9bc4ca0026`、取消与异常兜底、`result v4` 规范 `recovery` 文本行）、`scripts/mcp-probe`、`eval/`（发现摘要 `49783ef5d0e87eee83ab27fcb490d2c9b1cec911940eb4ba4cae242b0141d26e`）同步迁移。
   - 同步 11 份正式文档（`docs/interface.md`、`docs/mcp.md`、`docs/architecture.md`、`docs/client.md`、`docs/control-protocol.md`、`docs/integration.md`、`docs/runbook.md`、`docs/release.md`、`docs/quickstart.md`、`docs/benchmark.md`、`docs/maintenance-evidence.md`）；`docs/phone-operations.md` 核验无陈旧引用。

---

## 2. 独立只读审查与文档审计取舍

### 2.1 三路独立只读实现审查（Gemini Helium High）

- **采纳并修正（13 项，均补单测回归）**：
  1. `status.go:153` / `operations.go:158`（引擎审查 HIGH）：未接纳 `e.closed` 的 `P` 无会话归属，不再被无关活动 `LiveUserStop` 误覆写为 `T`。
  2. `read_queue.go:140,215,227`（引擎审查 MED）：直入/入队及 `WorkAppQuery` 撤权补发 `broadcastStatusLocked()`。
  3. `shell.go:856,987`、`shell_recovery.go:162`、`ui_execution.go:341`（引擎审查 MED）：shell 清理、孤儿收尾完成与 UI 回执停止补发 `broadcastStatusLocked()`。
  4. `status.go:286-299`（引擎审查 MED）：`statusObservationLocked` 与 `recovery_facts.go` 对齐 `!e.shuttingDown`、`AppInstanceID`/`Mode`/`ModeGeneration` 与活动模式切换 `ObsSessionStop` 判定。
  5. `recovery_facts.go:661-680` + `text_partial.go:214` / `act_uncertain.go:91`（引擎/工具审查 MED）：`partial`/`uncertain` 交付记录 `HasPublishedObs`/`PublishedObsID`，`CurrentOIsNewerOrSame` 按同 epoch `Revision` 与严格时间比较。
  6. `status_wait.go:442`（引擎审查 LOW）：`stopEventAffectsOpLocked` 增加 `e.session.State != SessionEnded` 守卫。
  7. `internal/mcp/server.go:706-710`（传输审查 HIGH）：调用取消后自动 `end` 返回无会话 `operation_unknown` 时保留 `"call_cancelled"` 丢响恢复 `P(p)`。
  8. `internal/mcp/server.go:715-738`（传输审查 MED）：`isConfirmedUserStop` 为 `CodeStopped` 增加 `res.Session == nil || !isKnownNonStopSessionReason(res.Session.Reason)` 守卫。
  9. `internal/mcp/server.go:695`（传输审查 LOW）：非 `act` 取消写操作已证 `not_executed` 且 `sessionRevoked` 时省略恢复而非返回 `P(p)`。
  10. `app_close.go:40`、`app_kill.go:55`、`app_transfer.go:207,561`（工具审查 HIGH）：控制 App 目标拒绝设置 `op.rec.AppTargetControlUI = true`，返回 `revise`（`msgAppTargetControlUI`）而非 `user`。
  11. `recovery_facts.go:387`（工具审查 MED）：`ImageCapUnavailable` 对齐 `capture.go:1531`（`e.imaging == nil`）。
  12. `snap.go:274`（工具审查 LOW）：`snapReasonOutputTooLarge` 仅在可缩小选区（`full`/`preset`/`rect`）生效，不对单节点裁剪误报。
  13. 集成复核补充：`recovery_end.go` 正常显式 `end` 不受无关 STOP 覆写而 `end_refused_borrowed` 遇 STOP 返回 `T`；`recovery_status.go` Rule 7 覆盖 `Warnings`/空树 `wait_for`/后观察缺失；`diagnose` 在 `CodeContractMismatch` 前直接省略恢复。
- **全量引擎测试期间发现并修正的 2 项真实缺陷**：
  1. `engine.go` / `status_wait.go`：原共享 `statusNotify chan struct{}` 跨 `testing/synctest` bubble `close` 触发运行时 fatal；改为每等待者独立缓冲通道集合 `statusWaiters`，空闲零分配且全量 `synctest` 通过。
  2. `act.go` / `recovery_facts.go`：原提前写入 `op.ActAction` 破坏 `scroll` 静态拒绝不记录 action 事实（`TestScrollDefensiveValidation` 及 `diagnose`/HUD/日志原契约）；改为将恢复所需动作分支记入 `op.rec.ActAction`，`op.ActAction` 完整保留原写入时机。
- **不采纳 / 延后（3 项，均留痕）**：
  1. `LiveManualExecAuth` 独立永久授权标记（引擎审查 LOW）：引擎不新增提案外探测或持久化字段，3000ms `device_unavailable` 预算耗尽升级 `user` 已覆盖。
  2. `end.go` `closed_before_admission` 在活动 STOP 下不覆写为 `T`（工具审查 LOW）：与引擎审查 HIGH 一致，`e.closed` 无会话归属，遵循 `end.md` 省略规则。
  3. 保留 `op.rec` 有界布尔标记（工具审查 LOW）：零运行代价，由纯规划单测直接覆盖。

### 2.2 正式文档独立只读审计（AGENTS.md 第 15 条，Gemini Helium High）

- 首轮审计 11 份修改文档及 `docs/phone-operations.md`：零禁用过程措辞、零失效链接/锚点、零旧 `recovery` 字段残留；发现 3 处精度项（`docs/interface.md:242`、`docs/interface.md:174`、`docs/client.md:165-166`）。
- 3 处全部修正后复检结论：**`CLEAN`**。

---

## 3. 已单测与交叉构建（主代理亲自执行）

全部在 `ad46dc6` 最终源码状态集中执行通过：

| 检查项 | 命令 | 结果 |
| --- | --- | --- |
| 版本源一致性 | `./scripts/generate-version.ps1 -Check` | PASS（`release=0.112.0 contract=81 android_version_code=118`） |
| 非引擎全量 Go 测试（含 `scripts/mcp-probe`） | `./scripts/test-nonengine.ps1` | PASS（21/21 包，28s） |
| 引擎全量分组测试 | `./scripts/test-engine.ps1` | PASS（16/16 组，1,329 顶层用例，91.7s） |
| 目标平台交叉构建 | `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | PASS（退出码 0） |
| Host 侧评测离线套件 | `./eval/.venv/Scripts/pytest.exe -q eval/tests` | PASS（85 passed） |

---

## 4. 正式构建、清单核验、磁盘替换与实机部署

全部从干净实现提交 `ad46dc6a64787c18a818b4a6c461f5c48084c279` 执行：

1. **手机发布构建与清单核验**：
   - `./scripts/build-release.ps1` → PASS
   - `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` → `PASS`
   - 清单摘要：`release=0.112.0`、`contract=81`、`vc=118`、`source_commit=ad46dc6a64787c18a818b4a6c461f5c48084c279`、`source_dirty=false`、`tool_catalog=14/04b901ff230f93b29c574ae0e6b575ef284803d00cfe1ec6e87cfb9bc4ca0026`、`signer=85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`、`control.apk` 大小 `25,677,192` 字节、SHA-256 `a2c2e771754078f0a1b65727399ca18ef1d536e95620bce74d227cc69603cbda`（`device-service` `4e5aa1ff…`、`device-mcp` `8777ccc1…`）。
2. **Windows 主机探针磁盘替换与清单核验**（磁盘替换层）：
   - `./scripts/build-host-tools.ps1` → `RESULT PASS`（`source_dirty=False`）
   - `./scripts/build-host-tools.ps1 -VerifyOnly` → `PASS`（两端清单版本、提交、契约与 14 工具目录指纹一致）
   - `build/mcp-probe.exe` SHA-256：`fdc48c51a41c9d070d17fdb51805e9d548a77b10c12d37b95137c712363288e7`。
3. **手机单 APK 覆盖安装（保留私有数据）**：
   - `adb devices -l` 与 `getprop` 核对目标设备：`17efb04a`（Redmi `24117RK2CC` / REDMI K80，Android 16），原有 `adb forward`（`18881→18880`、`18883→18882`）归属同一设备；按 AGENTS.md 第 26 条从用户级环境变量读取 `MOBILE_USE_TEST_TOKEN_REDMI`（未回显、未入仓、未上命令行）。
   - 安装前 `/health`：`0.111.0` / 契约 `80`。
   - 执行 `adb -s 17efb04a install -r build/release/control.apk` → `Success`（同签名覆盖，未卸载或清库）；启动 `com.mobileuse.vnext` 后 `/health` 返回 `200`（`release_version=0.112.0`、`contract_version=81`、`service_instance_id=ebb4fcd0-771d-433b-8a23-d9455df26d73`），匿名请求 `http://127.0.0.1:18883/mcp` 返回 `401`。

---

## 5. 已实测（独立进程探针 + 最小实机闭环）

### 5.1 Windows 独立进程探针验证（独立进程层）

临时配置写入系统 `%TEMP%` 仓库外路径并在 `finally` 中立即删除（`TEMP_CONFIG_REMOVED=True`），使用替换后的 `build/mcp-probe.exe` 经双端口转发独立验证手机 HTTP MCP：

| 套件 / 模式 | 结果 | 关键核验点 |
| --- | --- | --- |
| `http-remote`（`smoke`, `both`） | **RESULT PASS** | 14 工具目录/双清单指纹、`2026-07-28`/`2025-11-25`/`2025-06-18`、`status`/`start`/`app`/`observe`/`snap`/`wait_for`/`shell`/`diagnose`/`inspect`/`act`/`end`/取消 |
| `http-remote`（`smoke`, `text`） | **RESULT PASS** | 全套 `result v4` 文本路径与 `recovery` 解析一致 |
| `http-remote`（`smoke`, `structured`） | **RESULT PASS** | 全套结构化路径一致 |
| `p-recovery` | **RESULT PASS** | 丢响 `P` 恢复、单派发证明、`observe(P)` 与重复 `P` 终态投影 |

### 5.2 提案 §8.2 最小实机闭环（HTTP + 手机 HTTP MCP）

1. **空闲 `status` 即返**：`POST /api/status {}`（49ms）与 `POST /api/status {"wait_ms":5000}`（7ms）均立即返回 `200`、`can_start=true`、省略 `recovery`。
2. **`start` 与同 Agent 重入 `session_exists`**：预分配 `Pv81start_f511ac31` 成功交付 `O6529_36`（省略 `recovery`）；同 Agent 再次 `start` 返回 `409 session_exists`，`recovery = check observe({"reference":"Pv81start_f511ac31"}) "Check whether the existing session is suitable for the current task."`。
3. **合法 `O` + 不存在 `ref` 的 `inspect` / `snap`**：`inspect(O6529_36, ref="n999999")` 返回 `409 node_not_found`、`revise`（无 `call`）与规范文案；`snap(O6529_36, node="n999999")` 返回 `409 node_not_found`、`revise`（无 `call`）与规范文案。
4. **预分配 `P` 并发 `wait_for` 与 `status(wait_ms)`**：
   - 预分配 `Pv81wait_addb8747` 发起 3s 定时 `wait_for`（实际 3050ms，交付新 `O6529_37`，省略 `recovery`）。
   - 运行中即时 `status(Pv81wait_addb8747)` 返回 `check status({"reference":"Pv81wait_addb8747","wait_ms":5000})`。
   - 运行中 `status(Pv81wait_addb8747, wait_ms=150)` 在 158ms 到期返回 `running` + `check` 文案 `"Allow the operation to finish before checking again."`（无 `call`，验证反自循环）。
   - 运行中 `status(Pv81wait_addb8747, wait_ms=5000)` 在 2819ms 提前唤醒退出，返回 `operation_state=finished`、省略 `recovery`。
   - 附加验证：空虚拟屏上目标 `wait_for`（`until="exists"`，1s）首响返回 `check snap({"reference":"O6529_38"})`，随后 `status(P)` 回放动态投影为 `check snap({"reference":"Pv81start_f511ac31"})`。
   - `status(O6529_38, wait_ms=100)` 严格返回 `422 invalid_request`；即时 `status(O6529_38)` 返回 `200`、`input_state="effective"`、省略 `recovery`。
5. **`act` 静态拒绝不消费 `O`、`app` 查询与 `end` 收尾**：
   - `act(O6529_38, kind="tap", target={"ref":"n999999"})` 返回 `409 node_not_found`、`outcome="not_executed"`、`revise` `"Choose a node from the referenced observation."`；再查 `status(O6529_38)` 仍为 `input_state="effective"`。
   - `app(find, query="settings")`（`total=1`）与 `app(list, reference=Pv81start_f511ac31, scope="session")` 均 `200` 且省略 `recovery`。
   - `end(Pv81start_f511ac31)`（`P=Pv81end_...`）返回 `200`、`outcome="executed"`、`cleanup.state="pending"` 并附 `check status({"reference":"<Pend>","wait_ms":5000})`；随后 `status(<Pend>, wait_ms=5000)` 在 648ms 提前唤醒返回 `cleanup.state="complete"`。
6. **手机 HTTP MCP 直连文本/结构化一致性**：
   - 经 `http://127.0.0.1:18883/mcp`（`2026-07-28`）实测默认 `text` 模式及 `X-Mobile-Use-Result-Mode: both` 模式：`status(wait_ms=5000)`、`start` + 二次 `start`（`session_exists` 规范文本行与 `structuredContent.recovery` 逐字段一致）、`inspect` 缺失节点、`act` 静态拒绝、`status(O, wait_ms=100)` `invalid_request` 与 `end` 全部通过；收尾确认 `can_start=true`。

---

## 6. 依赖方切换与未实机执行项

- **依赖方配置与重连（依赖方层）**：本验证只完成磁盘替换（`build/mcp-probe.exe`）与独立进程探针/HTTP MCP 校验；外部 Agent 宿主（如已连接的 MCP 客户端）的配置、刷新工具列表与重连按 AGENTS.md 第 19 条由用户自行处理。
- **未在实机人工触发的项（已由单测完整覆盖）**：
  - `status(wait_ms>0)` 等待期间的**物理用户点击手机控制 App 停止按钮（STOP）**：本次在无人值守定时窗口执行，未由人工现场操作手机屏幕，也未伪造控制通道；该路径及并发撤权唤醒已由 `TestStatusWaitSelfStopInterruptsImmediately`、`TestStatusWaitOpStopInterruptsImmediately`、`TestStatusWaitStopPendingNotLostAcrossSync` 等单元测试完整覆盖。
  - 其余破坏性或难复现物理故障分支（存储损坏 `ledger_corrupt`、权限丢失、跨设备断开、全量 `act`/`app` 动态冲突矩阵、严格截图装饰退化等）按提案 §8.2 原则不在真机强造故障，均由对应单测文件与跨工具回归用例覆盖。
