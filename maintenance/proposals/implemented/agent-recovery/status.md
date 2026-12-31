# status · 查询、有限等待与终态投影

[总案](README.md) · [先读公共记号](contract.md)。基线 internal/engine/status.go:10–71、94–227，engine.go:919–1056、1307–1315、1664–1744，capture.go:751–812，act_wait.go:86–93。原 Status 是立即查询。下列等待与投影变化均待实施。

## 请求和时限

- 仅新增顶层可选 `wait_ms`，JSON 十进制整数字面量 0–5000，省略或 0 立即返回。拒绝 null、负数、5001、1.0、1e3、字符串、布尔、重复键、大小写及多余成员。O 引用只允许省略或 0，正值 422 invalid_request。P 与无引用允许正值。保留原 reference 规则及 16 KiB 限制。无新响应字段，无操作 P，无 wait 对象。
- 建议值自身 3000、P 5000；显式任意正值均算已等待请求，包括 1 和提前唤醒。参数上限是墙钟等待预算，不包含收发和排版。HTTP、MCP 两端必须传透，禁止客户端循环模拟。不要修改 observe.wait_ms、wait_for.timeout_s 或 end 适配器内部预算。
- `Status(agent, reference)` 和 Go 客户端 `Status(ctx, reference)` 保留即时包装，新增接收 ctx 和完整 StatusRequest 的入口。internal/protocol/requests.go:80、783，encode.go:35，internal/httpapi/server.go:415，internal/client/client.go:218，internal/mcp/server.go:758、schema.go:94 必须端到端覆盖。保留 HasWaitMS 区别省略与显式 0。MCP catalogue 的 O 组合限制也做运行时校验。

## 等待算法

1. 入口设单一绝对截止，取调用上下文较早者。持锁确认 Agent、引用与身份，显式 P/O 仍按原语义只在入口对当前活会话续租一次。自身不续租。未知、外部或已封闭记录直接返回现行结果。记录请求起点的 STOP 序号和当前会话代次，P 同时固定登记身份，禁止换绑。先检查取消。
2. 无引用仅等待下表首列中的 W 行，比较 `can_start, blocking_code` 以及原阻塞工作、会话、控制实例和模式代次；阻塞原因或拥有者变化、可准入、撤权即退出，普通心跳不算进展。特别覆盖 busy → session_exists，不能只等 can_start=true。已有会话、人工条件、旧收尾不单独等待。
3. P 在开始时 running 则等到离开 running（仅 phase 变化不退出）。开始时已 finished 且同归属 cleanup.pending 则只等该收尾退出 pending。一次请求只等一个阶段，running 变为 finished + pending 即返回。其余即返。原 P 被淘汰按原未知或已封闭语义返回。
4. 建议新增 engine 专用可广播的变化通道，锁内在读状态的同一轮取得当前通道，解锁后 select ctx、一次截止 timer、变化通道。变更时锁内 close 旧通道并替换，共享广播，禁止用单个消费信号。覆盖 work/FIFO 安装与释放、操作终结/冻结/淘汰、会话/模式、设备、控制同步、账本、安装、恢复与收尾变更。STOP 先撤权，再通知，不等待等候者。到租期、心跳失鲜或交接截止等纯时间边界也需用最近将来的截止唤醒。不得仅依赖 appNotify 或逐毫秒探测。每次唤醒锁内只读重验，不调用会续租的旧查询函数循环。
5. 预算耗尽即按当前事实返回，状态不变仍为正常查询，不造 timeout 错误。取消/断连立即释放 timer 和等待者，沿用原取消路径，不封闭或 end 被查询 P。原上下文在等待中遭 STOP 时立即返回可见状态，建议 T，不能等待后续同步自动继续；若需记忆事件仅增内存单调序号，不能靠瞬时 pending 判断。无锁等待、无设备访问、不进普通工位、FIFO 或截图交付队列。
6. 正 wait_ms 返回时禁止附带再次等待的 W/B，包括 status(P) 代入的原工具建议；不同阻塞也只给相应文字或人工指导。禁止即时 S→S、P(x)→P(x)。不保存轮询次数。有限等待仅约束建议链，不禁止调用者自行查询。

## 自身决策表

| 当前事实 | 即时 | 正 wait_ms 返回 |
| --- | --- | --- |
| 可准入，包括旧 cleanup.pending/unconfirmed | — | — |
| 自身活动或启动中会话是唯一阻塞 | — | — |
| 他人会话 | C Wait for the other session to finish before starting a new one. | 同左 |
| device_busy、shell_pending | W | C Allow the current work to finish before checking again. |
| recovering、recovery_pending，仍有进展 | W | C Allow service recovery to finish before checking again. |
| control_sync_pending | W | 预算耗尽仍未同步 U Ask the user to open the control app and check its service. |
| device_unavailable，无确证永久故障 | W | 仍有初始化证据则 C Allow the device connection to finish. 否则预算耗尽 U Ask the user to check Shizuku and the control app's authorization. |
| ledger_unavailable，有正在推进的写入或恢复 | W | 仍推进 C Allow storage recovery to finish. 否则按下一行 |
| ledger_unavailable，无推进证据 | U Ask the user to check storage availability and the control app's service. | 同左 |
| 锁定、未唤醒、无模式、STOP 通道不可用、控制端失联、账本损坏、明确授权故障 | 公共 U | 同左 |
| 用户 STOP | T | T |

正预算未达到 3000ms（包括 1ms 耗尽）或提前唤醒，且没有明确人工阻塞时，control_sync_pending 和 device_unavailable 均不得升级 user。只有同一暂态持续等待至少 3000ms 且预算耗尽才适用表中基于超时的 U。先按实际新状态处理。同一暂态等待不足 3000ms 或提前遇到新暂态时，统一给 C “Check device readiness again after the current transition.”。未知原因省略。旧会话的 STOP 历史不覆盖当前可准入事实。

## 操作 P、重复 P 与冻结回放

先处理本次查询自身错误，再按当前可核实的事实投影。status(P) 和原工具重复 P 共享终态策略，重复 P 不等待、不重派发、不返回树图。恢复依据不能只用 op.Delivered（仅部分路径设置），也不能将 op.ObservationID 当作收到响应的确认。不得因投影改写 op.Error、原结果或 cleanup。

| 顺序 | 条件 | 预期 |
| --- | --- | --- |
| 1 | 本次查询目标 P 自身无法解析（operation_unknown/not_found），含淘汰且无未接纳证明 | C Verify the reference and the operation's effect before repeating it. |
| 2 | request_closed=true 且有未接纳证据 | —，明确 STOP 仍 T |
| 3 | running（含 queued） | B(p)；正等待后仍运行 C Allow the operation to finish before checking again. |
| 4 | end_refused_borrowed | 按 end 页，不附 cleanup |
| 5 | 已结束且关联 cleanup.pending | B(p)；正等待后 C Check later if cleanup confirmation is needed. |
| 6 | 原会话结束、切换或无法证实仍归原操作，且原 P 曾归属会话 | 正常完成 —；uncertain/partial 给 C Verify the previous effect before attempting it again. ；STOP 仍 T。收尾 unconfirmed 本身不触发查询 |
| 7 | 原结果仍有错误、未核实效果、未恢复的观察缺失 | 按原工具页，代入当前事实，禁重放旧建议；有更新有效 O 时优先核验已有材料。原静态拒绝所需 O 已失效且仍需现场时改 O(s)。不得把历史动作 retry 用于 status |
| 8 | 正常完成，本应交付 O、原会话活动、确无有效 O、无其他在途认领/工作 | O(s) |
| 9 | 正常完成的其他情况、信息不足或有效 O 已存在 | — |

第 1 行不包括已找到的历史记录内保存 operation_unknown 的情况，后者按原工具处理。第 7 行原建议为 W/B 且本次指定正等待时，统一改 C “Check readiness again after the current work or transition finishes.”，不覆盖第 3、5 行特定文案。即使本次立即读到 finished 也适用。对照同一 wait_ms=1 分别查询已结束的 start busy、已记录的未知引用业务失败、查询目标 P 不存在。

第 8 行白名单为 start、observe、wait_for、act 和 app 五个变更分支的正常产帧路径。仅在可证实时触发，不包括 snap/watch、app 查询、shell、notify、keepalive、end。第 7 行重放不带首响的 candidates/blocking_refs，不建议不存在的 o；原引用已无法确认时放弃具体调用。若原 P 只得到 W/S、原操作已脱离会话且状态查询不能新增证据，不循环指回原 P。任何路径都不添加 observation_id/current_O 等公开字段。

## 观察 O

| 事实 | 预期 |
| --- | --- |
| observation_not_found | S Check the intended session and observation reference. |
| effective | — |
| expired/retired，仍属活动会话 | O(s) |
| claimed，可证实同 Agent、同源、登记一致、认领 P 仍在运行 | B(b) |
| claimed，无法确认关联 | 公共 claimed 文字，不猜 P |
| revoked | 用户 STOP 则 T；自然过期、断连 S；正常结束 —。如确有待核实的同源 pending 且非 STOP，可用 B(原会话可查 P)，不使用已失效 O 等待 |

## 必测时序

假时钟或显式屏障验证即时、1ms 与 3000ms 的同步阻塞升级差异、明确锁屏立即 user、5000ms、入等前已完成、读状态和订阅间并发完成、无关广播、busy 转 session_exists、同码工作换人、running 转 pending、pending 转 unconfirmed、过期、淘汰、STOP 紧接新同步、取消和多个并发等待者。断言所有等待都退出，无额外工作位、续租或派发。真实 HTTP 断连和 MCP 取消分别测，测试用有效 wait_ms，不靠调小普通工作超时。旧操作有更新 O、当前 O 过期、当前 O 已认领和会话刚替换各一例。
