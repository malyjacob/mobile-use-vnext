# 02 引擎记账、观察发布与留存

[字段表](01-contract.md)定义对外语义。[性能分册](03-metrics.md)定义计时与事件。下文是对实现者的约束，函数名示意。

## 1. 数据放在哪里

| 所有者 | 增量数据 | 不允许 |
| --- | --- | --- |
| 内存 sessionState | 统计代次、累计标量、有限样本、频数树 | 写入 Ledger、App 或另建持久化统计 |
| operationState | 统计归属代次、封账位、已验证输入 ID、动作和等待计划枚举、阶段计时、发布摘要 | 指向整个 session、旧 O、请求、设备响应或树 |
| observationState | 来源 P/工具/动作、选中 base、可比 previous、交付与变化、节点摘要 | 新建历史 O 池或保护更多基线 |
| 工作局部 | 候选计时与比较的暂存值 | 工作撤权后改写公共摘要 |

统计归属用原 origin 加内部代次匹配，禁止让 P 的指针延长退休统计生命。跟随现有当前会话和退休对象，retirement.go:457 起按 8 条及 24 KiB 账本编码等原条件裁减。统计本身永不进入编码。退休对象压缩/删除同步丢弃其统计，不把统计复制进 SessionSnapshot。P/O 仍可复用原有 SessionSnapshot/CleanupSnapshot，必须区分冻结快照与实时状态，原归属不存在才使用快照，禁止猜测之后的物理收尾。最近结束优先仅限仍持有本人会话对象，按 status.go:74–91 的最近仍可定位本人会话选窗，不承诺识别已彻底淘汰的更晚会话，不增加历史水位。

## 2. 注册与归属

1. 只有真实接纳、登记新 P 才进入统计。重复 P、封闭标记、HTTP/MCP 入参拒绝、inspect/status/diagnose 均不计。notify.go:23 的 notify 登记独立 P，按本人活动窗口计一次，重复不计，不留标题、正文、消息 ID。inspect.go:27–31 不建 P。keepalive.go:34 建 P。工具名取登记 Kind，不能把某工具所有调用一概假定有 P。
2. 从 operations.go:161 和 start.go:114–135 两处同时看。start 的成功建会话 P 早于新 session，先不要归到旧会话。创建 starting 的同一临界区将其作为首个 P 加入新代次。未创建会话的 start 按其真实原归属，否则按注册时本人活动窗口决定。禁止跨 Agent 计数。
3. 其他 P 优先用确定的 SessionOrigin。无归属且登记时本人有未结束会话，从其起点起计入该代次。无归属且无活动会话只留近期 P。若登记后才解析历史归属，先存登记时窗口标记，归属确定前不永久入账。用锁内有限扫描把未封账运行 P 纳入查询快照，明确归属优先，终态后不得迁移。不得为统计修改 SessionOrigin 或续租。登记时处于当前会话、终态时已换代仍归原窗口。
4. 建议只对 finished 做累计，total=累计 finished+当前窗口在册 running；工具、动作也加运行项。避免注册后被 end.go:102 等删除的未接纳占位计进终态。retained 对相同窗口实际在册 P 计数。所有查询先按 Agent 过滤，不能从全局 256 减推某人数量。
5. 无活动时以现有 latestSessionForAgentLocked 及代次校验选最近结束会话，end 自身按原会话归属计入。旧会话仍有 running 时展示 running，终态可继续归入其退休统计，session_elapsed 始终停在 EndedAt。统计链断开后不得把旧完成项塞入新会话。
6. 未经历本进程完整会话起点的对象标 partial_session。恢复合成 start、shell 重建 P 等只作既有单条记录，禁止按本进程新完成操作再次记账。无活统计时可从保留 P 重建一次保留窗口投影，按 ID 去重，标 partial_session 或 retained_records。不得把该结果加回累计数。若只剩 P/O 快照，指定引用照常可查。

### 两次归属校验和引用复用

- operations.go:167–168 的 SessionOrigin 可能暂挂他人会话。B 在 A 活动时发起 start 被拒，B 有权查自己的拒绝记录，无权查 A。统计绑定、原会话或快照投影、cleanup、session 事件、时间和 renewCurrentSessionLocked 前分别核实原 Agent、代次与 origin。未通过则不绑定、不输出相关信息、不续租。拒绝详情中的其他 Agent 引用也不能透传。
- operations.go:125–170 的在册去重不构成永久 ID 唯一性。真实 P 每次登记分配引擎内单调 registration_seq，恢复重建记录也分配独立实例号但不重复入账。O 来源、认领、P 引用 P、事件、慢样本、时间线留 (Agent,P,registration_seq) 的必要标量，查询 retained 须三个都匹配；序号只内部使用。新登记同名 P 不会复活旧追查关系，历史 ID 可显示但必须标不可追查。references.input 为 P 时增加 input_retained 布尔，O 的 claimed_by 同理使用 claimed_by_retained。检测序号耗尽后新关联保守标不可追查，不影响接纳。session 的身份另核对代次，禁止仅按 origin 关联。

## 3. 首次权威终态

先用源码搜索所有写入 OperationFinished、op.Error、op.Wait、op.Warnings、op.ActWatch、op.Effect 和调度 release/exit 的路径。基线至少检查以下位置，不能只在普通 HTTP 返回前统计。

| 位置 | 风险及处理 |
| --- | --- |
| operations.go:292–345 | finishOperationLocked 有已完成早退和多条恢复早退。先固定 Outcome、最终警告、Phase、FinishedAt、Error 等，再在首个返回前封账 |
| app.go:493、519 | 查询超时、有意取消直接写终态。取消可能无 outcome 和 Error，仍记 finished，不能补错误 |
| shell.go:1240、shell_recovery.go:111、control.go:1001 | 区分在进程内真实完成、恢复合成记录、已有 P 补写，按真实来源显式标记 |
| retirement.go:179、293、315，act_watch.go、act_uncertain.go | 冻结主结果和附件的顺序必须先于摘要。物理迟到不得重计 |
| capture.go:785–797、wait_for.go:181、act_wait.go:133–136 | 不确定路径会在发布锁内完成 P，必须先写 P 发布摘要。独立等待和附加等待分别核查终态前是否绑定 Wait |
| operations.go:173–197，end.go:102 | 真正淘汰已完成 P 时记 eviction。删除临时占位、封闭标记不计淘汰 |

```text
sealLocked(op):
    若非真实 P、非终态或已封账，返回
    固定安全终态标量，标记 sealed
    查同 Agent 同代次统计；若已淘汰，仅保留 P 摘要
    累加一次终态、工具、效果、错误、警告、等待、观察与已完成计时
    生成一次完成序号，更新代表样本、最近时间线与慢操作
```

先设计终态不可变快照再接各路径，不以把 seal 调到 defer 最后替代锁内原子性。若 schedule.release 在终态后才产生，保留原 schedule 生命周期；统计排队等待只取取位或未取位退出已确定值，可用独立一次性标记在两者齐备时封存，不把后续 release 延迟冒充 queue。执行现场不能等待采样线程结束。尚未完成的阶段没有完成耗时，冻结时省略该阶段或明确 stages_partial=true。撤权时禁止等待统计后台任务。

### 统计交叉关系

- errors 数有 op.Error 的 P；error_counts 与现有 failure code 一致，因此无 Error 的 uncertain 可以使码表合计大于 errors。有错误又 uncertain 时只计一次错误码，但两个维度各加一。
- outcome 只读最终公开值。没有 outcome 的独立等待或查询不填 executed。partial outcome 与 observation.status=partial 独立。
- warnings 取 finishWarningsLocked 后公开集合。同一 P 同码只计一次。待确认警告、文本长度推测不算。提交 method 由解析后的枚举保存，禁止从按键效果或按钮标签反推。
- wait 取 op.Wait。独立入口的 EffectiveUntil、附加等待的有效计划、实际 stable 与预算在各自解析处保存。不复制 selector。等待结果缺失不计 trigger，只有 condition 明确为 met 才归 timeout_met。原有条件未满足、终帧失败、只等稳定应可区分。
- 计时与事件按 03。只记录已有正式的滚动效果、恢复策略、watch 结论。若某分支结论目前仅在原始回执形成，需将同一标量前移到权威终态，不能事后从执行结论编造。

## 4. P/O 的双向关联

输入请求引用与认领是两个不同事实。operations.go:356 的 Reference 只含类型。沿每个使用 reference 的工具，在通过本人归属核对后保留实际 O/P ID。静态拒绝若尚未核实归属，允许仅在原锁内查本人记录，查不到则省输入 ID。不回显外部任意 reference。act.go:914–918 及所有 mutating app 认领点在原状态转换内记 claimed 和 ClaimedBy；只读不伪造 claimed=false。

act.go:110 的 Activity.Action 在静态规划前已填。用受控动作枚举，不能把 op.ActAction 空值当作非动作，也不能把控制 App 的 Target/Key/SubmitTarget 直接输出。app.go:121 用 AppKind，wait_for.go:112 的 controlWaitActivity 只对独立等待适用。

```text
锁外：形成 compact、最终比较所需标量和局部计时
原发布锁：重验会话、显示代次、工作所有者、撤权、终态、期限、保留预算
失败：不产生 O、不写 ID、不更新连续性或节点统计
通过：分配 O → 写 source/previous/base → 复制安全发布摘要给 P
      → 原提交与退休路径 → 允许在同一锁内冻结不确定终态
```

capture.go:398–424 里请求图片失败可发布 partial，保留 image_missing 和公开图片错误码。完整观察失败没有新 O，在真实失败终态路径直接给 P 留 status=failed 和受控错误码。仅因没有输出 O 不能判断 failed。例如静态拒绝、纯查询、STOP 前未进入采集。成功自愈交付但主动作未执行时仍按实际发布记录。成功发布与最终 P 封账之间，运行中 P 允许显示已经提交的 O，累计发布统计在首次终态一次性入账，不能在两处加一。

O 留来源 P ID、工具与分支。P 留输出 ID、status、质量三元组、格式、base、previous、变化、节点与身份摘要、图片缺失码。仅复制标量，不能让 P 引用整棵树、原始 payload 的子串或切片。retained 在查询时按本人和原登记实例查，不在终态固定。生命周期按 status(O) 共用的有效状态判断，不能因查询使 O 复活。claimed_by 保留历史 ID，未认领即被后续观察取代也可能 retired。

## 5. 节点规模和身份

比较对象是同一会话、同一显示代次、发布前紧邻的上一份 O。使用 capture.go:518 附近已有不可变 previousObs 与候选 compact。最终提交复核比较来源仍正确，不满足则省比较字段，不重新读取设备。base 仅来自最终选中 delta.Base。Full 不带 base。上一帧可以与基线不同。

- 在锁外遍历完整紧凑读树 Root，每个实际读节点计 1，含无引用节点。不要数原始 Android 节点、投影 Source 长度或 delta 编辑条数。
- 比较集合为紧凑读树每个节点的非空 Ref（Chain 仅为折叠链，不重复计），逐帧去重。旧集合 A、新集合 B。retained=交集大小，created=新独有，retired=旧独有。节点总数变化单独使用新旧树节点数相减。保号不保证业务对象同一。
- 首帧、跨显示代次、没有合法前帧时无 comparison 和 identity。显式 0 与缺失分开。tree_change=unchanged 也比较引用，不能提前返回。matched_base 服从原 visual_change 互斥规则。
- 复用既有遍历或在锁外一次线性扫描，临时集合仅存在于工作局部。沿已有取消检查中断，禁止为诊断延长工作时限。样本缺失时省略，并让 samples/comparisons 如实反映有效分母。禁止把临时集合带入 P 或统计。
