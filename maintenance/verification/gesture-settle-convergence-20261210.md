# 0.64.1 swipe/scroll 后置采样收敛取证

## 1. 目的

[工具调用延迟记录](tool-call-latency-20261210.md) 给出了 `act(scroll)`/`act(swipe)` 的端到端耗时与若干偏离判据，但没有解释这些耗时花在哪里、`observation.quality` 分布如何。本次取证回答两个问题：

1. 手势档的三帧位移证明（[docs/interface.md](../../docs/interface.md) §"收敛采样点"、[docs/architecture.md](../../docs/architecture.md) §4）在实机上是否真的放行过仍在运动的帧。
2. 若没有生效，具体卡在哪一条判据上，以便对症决定下一步。

本次为现有发行版取证，不改生产实现、不改契约，无需提案。

## 2. 环境与通道限制

- 设备 OnePlus `PKR110`，Android 16，Shizuku Shell UID 2000，虚拟显示 1264×2780；运行正式版 `0.64.1`、共同契约 `48`、`versionCode=67`（与延迟取证同一部署，`/health` 报 `48`）。
- 取证分支 `codex/tool-call-latency-experiment`（`511e21f`），复用 `maintenance/experiments/tool-call-latency/client.py` 的 `Phone` 通道，经既有 `adb forward tcp:18881/18883` 串行调用手机 MCP（`structured` 回包）。
- **通道限制**：设备服务的诊断日志写 stderr，控制 App 将其重定向到 `/dev/null`（`android-control/app/src/main/java/com/mobileuse/vnext/SelfDeploySupervisor.java:476`）。因此服务端 `observation.settle` 的 `stop_reason`、`scroll.effect` 的 `reason/anchors/coverage` 在实机上不可读取。本取证只使用公开面：`observation.quality{state,samples,stop_reason}`、`effect.state`，以及 `act` 返回后连续 `observe(full=true)` 推导的位移与身份换绑计数。

## 3. 执行方式

实机脚本 `.state/gesture-settle-20261210/probe{,2,3,5}.py`（`.state/` 不入库），逐次样本写同目录 `trials.jsonl`、`phase2.jsonl`、`phase3.jsonl`、`phase5.jsonl`：

- 每次 `act` 之后连读 5–8 次 `observe(full=true)`，以 `(role, label, resource)` 唯一键匹配相邻两帧，取中位平移量、匹配锚点数、消失/新增计数；相邻读间隔约 90–110 ms，与 `settle.act_gesture` 的 `MinDwell=175 ms` 起算网格同量级。
- 只用 full 格式帧做几何比较（delta 帧不带完整属性），位移判定阈值 4 px，与 `effectMinDisplacementPx` 一致。
- phase1：设置主页 15 个用例 ×5；phase2：位置×时长/档位 66 次；phase3：滑动路径整体在容器内缩 300 px、时长 50–1200 ms 六档 ×5 = 30 次；phase5：单子容器页面对照 4 次。合计 **168 次带 `act` 的取证样本**。

本地门级取证用例：`internal/engine/settle_gesture_forensic_test.go`（仅测试代码，不改生产行为），按 `gestureSettleProves` 的判据顺序逐条镜像，并在每个场景断言镜像结果与真实函数一致。该文件只存在于取证分支 `codex/tool-call-latency-experiment` 的提交 `2a88ac8`，未并入主线；因此 §4.3 的门级表在本主线记录里是**引用其结论**，主线无法直接重跑。复现命令（在取证分支上执行）：

```powershell
GOEXPERIMENT=jsonv2 go test ./internal/engine -run TestForensicGesture -count=1 -v   # 全部 PASS
```

## 4. 结果

### 4.1 三帧位移证明没有放行过仍在运动的帧

| 统计 | 数值 |
| --- | --- |
| 全部带 `act` 的取证样本 | 168 |
| `samples` 分布 | 2 → 43，3 → 62，4 → 63 |
| `stop_reason` 分布 | `stable` 137，`max_samples` 31，**`budget` 0** |
| 返回后首读位移 ≥4 px（仍在滑行） | 19 次，**19/19 均为 `unstable` + `max_samples`** |
| `stable` 且返回后仍在运动 | **0 次** |

结论：所有被观察到的 `stable` 都由"相邻两帧三层 digest 相等"给出；四帧窗口内位移证明未产出任何一次可判定的放行。同时 `budget` 从不触发，说明 `settle.act_gesture` 真正生效的是 `MaxSamples=4`，`MaxBudget=2500ms` 在当前设备与页面上不是约束。

### 4.2 惯性长度决定结果（设置主页，路径 1,200 px，每档 5 次）

| `duration_ms` | 内容位移 | `samples` | `state`/`stop_reason` | 返回后首读位移 | 换绑锚点 |
| --- | ---: | --- | --- | --- | ---: |
| 30 | — | — | `invalid_request`（协议下限 50 ms，`internal/protocol/requests.go:199`） | — | — |
| 50 | −256 px | 4 ×5 | `stable`/`stable` ×5 | 0 | 24 |
| 80 | −256 px | 4 ×5 | `stable`/`stable` ×5 | 0 | 24 |
| 150 | −256 px | 4 ×5 | `unstable`/`max_samples` ×5 | 0 | 24 |
| 300 | −2,182…−2,156 px | 4 ×5 | `unstable`/`max_samples` ×5 | 12…34 px | 18–19 |
| 600 | −1,614…−1,626 px | 4 ×5 | `unstable`/`max_samples` ×5 | 7…14 px | 12–13 |
| 1200 | −1,297…−1,303 px | 4 ×5 | `unstable`/`max_samples` ×5 | 4…6 px | 9 |

- 50/80/150 ms 三档的位移与换绑计数相同，但 50/80 收敛、150 打满四帧仍 `unstable`：列表恰好在第 3/4 帧边界停下，结果对时长极其敏感。
- 对照页面「显示与亮度」（原点到 1 个 scroll 容器、位移 −615 px）：`samples=2`、`stable`、`act=1,136 ms`、换绑 2/10 —— 手势在 `InitialDelay=500ms` 内就走完时，收敛不需要松弛。

### 4.3 门级归因（本地用例，与真实函数逐条一致）

| 场景 | 首个拒绝门 | 关键数值 |
| --- | --- | --- |
| 三帧无位移 | `anchor_count` | `moving=0` |
| 匀速 40 px/帧 | `deceleration` | `vAB=152.9`、`vBC=167.3 px/s` |
| 60→15 减速 | **accepted** | `drift=17 < margin=74` |
| 120→80 减速 | `margin_size` | `drift=84 > margin=24` |
| 行移出视口（0→−200→−350） | `content_alignment` | 可见子节点集合改变 |
| 末行改名（回收再绑定） | `content_alignment` | 同上 |
| 状态行文本变化 | `content_alignment` | 同上 |
| 新行自底部进入 | `content_alignment` | 同上 |
| 某行移动→停住→再移动 | `content_alignment` | `moveAB≠0 而 moveBC=0` |
| 一列比其余慢 10 px（视差） | `anchor_spread` | `AB=50..60` |
| 行在三帧内始终钉住 | **accepted** | `anchors=4`、`margin=49` |
| 帧间隔 120 ms < `MinDwell` | `dwell` | — |

位移包络扫描（行高 150 px、行距 200 px、帧间隔 250 ms、`AB` 后接 `1.25×AB`）：`AB=10/20/40/60/80/100/130` 全部 accepted（`drift` 4→35 px，`margin` 74→43 px）；`AB=160` → `margin_size`（`drift=43 > margin=24`）；`AB≥200` → `content_alignment`。换算上界约 **130 px/250 ms ≈ 520 px/s**。

据此排序：实机返回后的残余速度实测 120–330 px/s **落在**该上界内，因此 `deceleration` 与 `margin_size` 不是主因；主因是三帧要求"逐 index 同语义键、同一可见集合"，而 RecyclerView 在位移过程中持续再绑定行（实测换绑 9–24 个锚点），命中 `content_alignment`。

### 4.4 另两类噪声源

- `swipe` 起点不在可滚动视口内时 clue 必为 nil（`internal/engine/settle_gesture.go:99-214`），位移证明按设计不可用。「关于本机」页面原点上无 scroll 节点，且该页当时仍在异步填充（前一帧锚点数 0、下一帧新增 10）→ 位移为 0 仍打满四帧 `unstable`。
- 取证夹具缺陷：慢滑起点距面板底仅 70 px 时落入系统底部手势区，phase2 的 66 次中 64 次内容位移为 0；phase3 起把路径整体内缩 300 px 后才获得真实位移。上述耗时不计入手势有效性判定。

## 5. 未验证与边界

- 未在非 RecyclerView 表面上验证包络：计算器在输入 12 位数字后树中没有横向 scroll 节点，phase4 的对照面不成立；延迟记录里的"计算器长算式横向 left/right"来自更早夹具的横向容器，本次未能复现该表面，因此其 `effect=unknown` 只有 `inferScrollEffect` 侧的解释（换手与锚点不足），未经实机证实。
- `effect` 的 `reason/anchors/coverage` 只进服务端日志（`internal/engine/scroll.go:2952-2963`），公开面只有三态，本次无法核对横向用例落在哪条拒绝上。
- 未测主屏（primary 显示）、root 代次、其它设备/ROM；未测同一会话内 UI 账本变厚后的退化；每档 5 次重复，未做交错对照与显著性检验。
- 服务不导出 clue 是否建立，也不区分 `stable` 由"严格相邻相等"还是"三帧位移证明"给出。因此 §4.1 的表述是"公开面观察不到松弛生效"，而非"该代码路径未被执行"。
- 本主线记录的可复现范围：实机部分可用主线协议与手机部署重跑（脚本在 `.state/`，不入库）；§4.3 的门级表与包络依赖取证分支的测试文件与本机逐次样本，主线内不可重算，需要复核时切 `codex/tool-call-latency-experiment` 的 `2a88ac8`。

## 6. 处理方向与本次判定（2026-12-10 与用户确认）

| 方向 | 判定 | 依据 |
| --- | --- | --- |
| 让位移证明容忍再绑定（改按可见集合的共识位移判定，`inferScrollEffect` 已有换手/共识思路） | 否决 | 会放宽 `stable` 语义。`settleCapture` 的三层比较被明确定位为实时重验比较的超集（`internal/engine/settle.go:300-308`），松绑身份判据动摇该保证，风险大于收益 |
| 前瞻余量改衰减积分，或按行高/剩余视口空间归一化 | 随上搁置 | 同一语义层改动；且 §4.3 显示实测残余 120–330 px/s 已在 ≈520 px/s 上界内，`margin_size` 不是实机上的拦路门 |
| 残余速度仍高时提前止损（例如手势档只等 2 帧） | 否决 | 发布帧即最后一帧，提前发布等于交付更旧的一屏；若改为由调用方另行确认，一次 Agent 回合（思考 + 往返）的时间代价远超省下的 0.2–0.5 s，得不偿失 |
| 调 `MinDwell`、增 `MaxSamples`、放宽 `MaxBudget` | 无收益 | §4.1：`budget` 在 168 次中从不触发，真正约束是 `MaxSamples=4`；多给几帧仍只能得到 `unstable` |

补充判定：

- `scroll amount=step` 的零位移**不作为缺陷处理**。公开面对此类事实保持克制是既有设计：MCP 正文一般不显示 `stop_reason`、`reason`、`anchors`、`coverage`，正是因为预估到调用方会据此误判；内容是否移动本就由交付的树差异表达（正文无 `effect` 行即代表树看不出来）。
- 仍然成立的缺口只有一条：**正文隐藏不等于维护者可见**。部署版把设备服务 stderr 重定向到 `/dev/null`（`android-control/app/src/main/java/com/mobileuse/vnext/SelfDeploySupervisor.java:476`），使这些已入日志白名单的诊断量任何人都取不到；`docs/control-protocol.md` 已把技术细节的归属划到原生回退层与「运行详情」，该中间态尚未实现。若要处理，范围限于控制 App 与日志侧，不改 Agent 正文、不改公开判据。
- 本次不改生产实现与契约。后续若确需调整收敛判据，按 [工程流程](../process.md) 重新讨论并立提案。
