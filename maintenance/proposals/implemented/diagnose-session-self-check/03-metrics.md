# 03 分位、阶段、代表事件和时间线

[归属](02-engine.md)决定统计哪些操作。[契约](01-contract.md)决定如何输出。下面只统计服务端事实。

## 1. 分位与内存的决定

采用全会话毫秒精确频数，按需分配。允许任意长尾样本进入 count/sum/max。只有能证明精确的秩才输出 p50 / p95。拒绝用近似直方图、截尾样本或最近 256 个 P 的分位数冒充全程值。这里明确给出容量边界，不能保证在任意多种不同毫秒值下仍精确且内存固定。

- 时长取非负单调时钟差的整毫秒，先向下取整再入账。零耗时合法，缺失时间和负差不计，不能夹成 0。operation 从实际 CreatedAt 到 FinishedAt；running 只给查询时长，不进入分布。服务时长从引擎构造，会话从 StartedAt 到 min(查询时刻,已结束时刻)，cleanup 只沿用有起点且尚未 complete 的原义。
- 为 all、每个登记工具、每个阶段分别建流。每会话最多 24 流（1+14+9，工具按顶层 Kind，不按动作拆）。每流 count、sum_ms、max、min 用 uint64，有效值检查加法溢出。avg=floor(sum/count)。nearest-rank 的秩为 ceil(n×p/100)，从 1 起，按商余计算防溢出。n=1 时两个分位均等于该样本。空流省略。超过整型表示范围时不得回绕，按 01 标顶层 arithmetic_limited，性能流另标 metric_limited=true 并省受影响的派生数值。
- 每流保留至多 **8192 个不同毫秒值** 的精确频数。未满时包括任意长耗时，绝不把 shell 60 秒当全工具上限。满后仍精确增加已有键。新键超限时另记 overflow_count、overflow_min、overflow_max，并继续更新总体 count/sum/max。绝不丢弃慢操作候选。分布不保存 ID、顺序或原始请求。
- 锁外将超限次数全部放在 overflow_min 求下界，再全部放在 overflow_max 求上界。两遍相同的秩仍为精确值。若不同，仅缺失该分位，在对应 perf/stage/performance_ms 对象输出 p50_lower_ms、p50_upper_ms 或 p95_lower_ms、p95_upper_ms，并带 metric_limited=true。超限时即使两个分位都可精确判定也带 metric_limited=true 与 overflow_count。该标志独立于 stats.coverage 和 truncated。无分位样本则整个统计行省略。
- 例：测试把流容量设为 2，序列 [1,2,3,4]，已知 1、2，未知两项范围 [3,4]。p50=2，p95 仅能给 [3,4]。若超限样本全为 3，则 p95=3。生产容量不可由请求修改。

### 实现选型与开销

采用下面的不可变树。禁止在 e.mu 中复制整张频数表、全量扫描分位或为每次查询持有写锁。

1. 用不可变平衡二叉搜索树，键为毫秒、值为次数，带高度和左右子树。每个更新仅复制搜索和旋转路径，最多 8192 个叶键的 AVL 树高度有界。作为纯函数先测插入、相同键更新、旋转和旧根不变，再接入锁内有限转换。无需引入第三方库。一个查询锁内只取根、标量和小数组快照，锁外遍历。禁止读快照与写入共享可变节点。
2. 节点按两个 uint64、两个指针和高度、对齐约 40 B 估算，24×8192×40 约 7.5 MiB/会话，当前加 8 个退休对象理论约 67.5 MiB 纯节点极限，另有分配器、旧根短时存活和 GC 成本。按实际不同值增长，严禁预分配所有键。此为估算，绝非实测。控制并发快照生命周期，编码前释放大引用，不缓存旧根。用基准记录典型、饱和、并发查询时分配和锁占用，不把统计挂入 P。若实测影响原有 STOP 或超出设备预算，先带证据回到取舍，不擅自缩减精度。
3. 单次工作可能多次采集，不能在终态锁内回放整个采样列表。阶段分布定义为**每个完成 P 在该阶段的累计时长**，每阶段每 P 最多一个样本。另有 calls 表示实际完成的阶段次数。这样每次封账最多更新 all、一个工具和九个阶段。P 局部每阶段只存次数与累计时长，禁止无限数组。

## 2. 阶段边界

统计是旁路读时钟。复用现有已完成计时优先。一个阶段执行多次先累计原始 duration，再取整毫秒；只有已有整数毫秒时直接使用。缺失省略。按调用路径找到实际执行点，不能在每个调用者和其公共 helper 双计同一阶段。

| name | 起点到终点 | 反例 |
| --- | --- | --- |
| queue | 既有 scheduler 排队到取位/退出，复用 wait_ms | 未排队的缓存命中不算一次排队 |
| revalidate | 目标实时重验入口至结论，含实际重验重试 | 不含最初静态参数检查 |
| dispatch | 主动作或变更型 app 真正调用设备执行接口到返回确认/失败 | 不把后观察并入，不从计时推断执行结果 |
| settle | settle.go 实际进入收敛循环到结束 | 不以策略配置延迟代替实际耗时 |
| capture | 已有观察/截图/连拍的原始设备读取调用到返回 | 失败读有耗时，未开始不计 |
| projection | 现有公开树构建、compact 与差异构建的非重叠区段 | 不含设备 I/O，不新增一次建树 |
| image | 实际缩放、编码与分镜组装的本地处理区间 | 不含图片内容或传输 |
| wait | 独立或附加 Wait.ElapsedMS | 未形成结果不按请求 timeout 补值 |
| watch | 实际进入独立/附加采样到阶段结束 | not_started 不计 |

普通工作局部记完后在现有同步边界交给 P。并发连拍使用分支局部值并在原有汇合点按一次性规则合并。冻结时只读已安全交付的完成值，不能读仍在运行的局部变量。缺少本应有的阶段时 P.operation_info.stages_partial=true，汇总 stages 的每项只数有证据样本。阶段可以嵌套，不能累加得到 operation 或用相减猜网络耗时。

performance 按 all、工具名字典序。每行 tool,count,avg,p50,p95,max 和适用的精度字段。会话 stages 按表序，name,count,calls,avg,p50,p95,max，count 为有该阶段的 P 数，calls 为实际完成区段数。P stages 用 name,calls,elapsed。最近窗口回退仅用仍保留摘要重算相同口径，禁止拼接全会话分布。

## 3. 三种独立有界样本

同一个完成 P 可以同时进入以下三组。只留标量、短枚举和 ID，不能保存原始回执。查询时按本人 P 表和原 registration_seq 决定 retained，规则见 02，未知他人 ID 不可暴露。样本正常轮转不置 truncated。近期回退从保留记录按完成时刻、ID 重建，若无历史顺序证据，标 stats.coverage=retained_records，不造历史序号。

### 3.1 代表事件 events

按 (kind,tool,action,code,reason,condition) 聚合，未适用字段用内部空槽，不把 P、节点、时间或正文当键。kind 及优先级如下，同一级按最新完成序号优先，再按键字典序。每个 P 对同一键至多贡献一次：

1. uncertain、partial 执行。
2. 明确观察失败、text_enter_newline、text_readback_mismatch、action_completion_unknown。
3. 操作 Error、附加连拍失败。
4. 等待 timeout，区分条件；观察 partial。
5. 其他正式 warning，含 action_assumed。

保存最多 32 组。命中更新最近 P、at、该事件时长和 count。新键超容量时按上述排序取最优 32，淘汰后再进入从 1 起，标 events_limited=true（diagnosis 顶层，文本放首行），表明组内 count 仅为连续保留期计数。完整错误、警告和等待表不随样本淘汰。计数为 1 可省略，count>1 指同键累计次数，op 始终是最近代表。默认取优先级前 8，详细取前 16；两者选出后按完成序号升序展示。运行中 P 另由 operations.running 与 schedule 表达，不伪造终态事件。

结构字段 operation_id,tool,action,kind,code,reason,condition,elapsed_ms,count,retained,at，按实际有值输出。kind 为 outcome/error/warning/wait/observation/act_watch，code 对应受控值。MCP 合并为例如 wait=timeout。at 在详细模式输出，retained=false 必出，true 也显式保留。禁止在摘要中写入标签、任意 reason 或输入。

### 3.2 严格近期时间线 timeline

对 session/last_session 维护最近 8 个**真实终态 P**的环，含正常、静态拒绝、取消、失败。completion_seq 在原权威终态锁内单调递增，按它而非 P 序号、开始时间或墙钟决定先后。一个 P 一行，不去重，不按严重程度重排。events 与 timeline 不能共用同一组选样。字段 seq,at,operation_id,tool,action,phase,outcome,error,wait_trigger,condition,warning_codes,observation_status,retained。可选字段只在适用时出。详细模式才展示。回退无 seq 时按完成时间及 ID 定序。指定 P/O 的边界事件改用 at,phase,code 和可用 operation_id，phase 固定 session/operation/observation，code 使用真实状态、结束原因或 captured/retired；禁止虚构认领时间。

### 3.3 slowest

累计维护最慢 5 个已完成且有真实时间差的 P，按 operation_ms 降序、同值取较新完成序号优先。字段 operation_id,tool,action,operation_ms,retained，可选 queue_wait_ms,wait_ms,settle_ms。包含有意等待，不扣减嵌套区间，也不把慢操作归为错误。
