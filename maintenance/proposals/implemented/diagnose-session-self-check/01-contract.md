# 01 请求、响应与 MCP 投影

回到[主文](README.md)。本册定义公共形状。实现时先做类型和反向校验，再接数据。下面的字段列表是允许集合，禁止开放式透传。

## 1. 请求与查询效应

HTTP POST /api/diagnose 维持原 8 KiB 上限。MCP 工具名 diagnose。仅允许 reference 和 detail 两个可选成员。reference 沿用现行非空 O/P 解析与归属校验，detail 只接 JSON boolean，省略和 false 等价。拒绝重复键、大小写变体、unknown、null、字符串布尔、第二个 JSON 值。同步 DiagnoseRequest、DecodeDiagnose、Encode、schema 和两种客户端路径。调用不分配 P、不占工作位、不做设备 I/O。

| 请求 | coverage | 窗口 |
| --- | --- | --- |
| 无引用，本人有 starting / active | session | 本会话，含归入该窗口的本人无归属操作 |
| 无引用，只有本人最近结束会话 | last_session | 按最近仍可定位的本人会话选，EndedAt 最大者优先，同刻按代次，不能按最近清理完成时间选 |
| 无可用会话对象 | own_records | 本人保留 P 的近期汇总，缺失时允许空 |
| 指定本人可查 O/P | original_record | 仅原记录及其原归属 |
| 未知、已淘汰、他人引用 | record_unavailable | 完全相同的普通查询回执，summary、coverage、truncated、空 issues，禁止 ID、计时、统计或存在性侧信道 |

无参不续租。本人 P 不保证其暂挂的 SessionOrigin 属本人。独立验证 Agent 和原代次，失败时只返回本人操作事实，隐藏 origin、会话、收尾、会话计时和会话边界事件，禁止续租。显式引用仅按原规则为本人未过期活动会话续租，detail 不影响行为。查询成功即 result v4 ok。原操作失败也不将查询转成 err。不产生 recovery，不嵌套原始 Result。

无活动时只查本人最近会话。若仍有该会话对象而内存统计失去，按同归属保留 P 构造 partial_session，不能混入更早会话。无会话时 own_records 以 retained_records 标记。当前可用性、跨会话调度样本独立于被选统计窗口。本人最近结束后新发生的无归属操作不回填已结束会话，仍可按 P 单查。

## 2. 结构化对象与排版约定

HTTP 与 MCP structuredContent 复用同一 diagnosis 结构。沿用现行 result v4 外壳及其他工具格式。所有新对象固定成员、显式校验，所有字段 lower_snake_case。下表中的路径均在 diagnosis 下。整数为非负整型，node_delta 允许负数，时间点复用引擎公开 RFC3339 偏移，时长为整数毫秒。枚举采用基线协议或本册列举集合。未知枚举、重复成员、错误引用类型、非法组合一律拒绝。已知零保留，未采集/不适用省略，不用 null。已知 false 不能因 omitempty 消失。计数 map 的键限定为对应闭集，单项为零时省略。多个层面的数允许重叠。

首行 diagnosis summary="…" coverage=… truncated=… [op=…] [outcome=…]，op 对应结构化 operation 字符串，outcome 沿用原义。summary 用受控模板，顺序为执行不确定、当前可用性/收尾问题、操作错误、部分执行、观察失败、提交警告、等待超时、其他警告、运行中、未记录到异常。无记录、历史会话、统计不完整时明示范围。用确定的枚举描述，禁止推断业务成功、具体 App 原因或建议重试。

沿用 issues 必出数组、historical_issues 可选、error_counts 可选、schedule 可选。单层对象按下表字段顺序输出 diagnosis.<名称> key=value，字符串标签与枚举使用既有安全 token 或 JSON 引号。计数 map、timing_ms、issues、historical_issues、schedule 用 diagnosis.<名称>=紧凑 JSON，map 键按字典序。数组块按第 5 节。除下段外仅以下别名允许：operation_info → diagnosis.operation，observation.id → O，event/source/slowest 中 operation_id → op，tool 和 action 可在 event/source/slow 中合写 tool=act.text。引用别名只在文本层使用。明确实现逆向解析，所有模式同义。

补充闭集与逆解析规则如下。

- 仅无参顶层可有 events_limited=true，投影到 diagnosis 首行 truncated 后。仅 P 的 operation_info 可有 stages_partial=true，放在 operation 行末。两者未触发均省略。
- 仅 performance_ms、performance[]、会话 stages[] 可有 metric_limited=true 及 03 的 overflow_count、p50_lower_ms/p50_upper_ms、p95_lower_ms/p95_upper_ms。界限成对、下界严格小于上界、与同分位单值互斥。出现界限必须有正 overflow_count 和标志。溢出但仍能精确确定的分位保留单值。非频数的数值算术溢出在顶层置 arithmetic_limited=true（首行可选布尔），相关计数采用 uint64 饱和并禁止声称完整统计，stats.coverage 降为 partial_session（retained_records 保持原值）。禁止回绕。
- warnings[] 逐条对应 diagnosis.warning。events[] 的 kind 与 code 由唯一一个 outcome/error/warning/wait/observation/act_watch 键值恢复；拒绝多个或零个。tool=act.tap 按点拆回 tool 与 action，只有已声明分支可以合写。timeline v2 JSON 不转换字段。所有文本别名均需正反向夹具。

## 3. 无参字段字典

按表顺序。D 表示仅详细，C 表示有适用事实才输出，其他为两种密度均输出。详细模式保留默认事实。没有样本不要捏造性能值。

| 对象 | 成员或值域 | 规则 |
| --- | --- | --- |
| session C | origin,state,mode,elapsed_ms,reason,started,ended | 最后两项 D，reason 仅 ended。无会话不出 |
| stats | coverage | full_session / partial_session / retained_records，独立于顶层 coverage |
| timing_ms D | service_uptime,session_elapsed,cleanup | 替换 since_start。cleanup 沿用未 complete 时长 |
| operations | total,retained,finished,running,errors,uncertain,partial | total=finished+running。retained 为该窗口仍在 P 表的数量。errors 为有原操作 Error 的完成 P 数 |
| retention C | operations_evicted,observations_retained | D 或有淘汰时。仅全程时给淘汰数，按真实淘汰记，O 仅本人本会话 |
| tools | 按 op.Kind 计数 | 与 total 同口径，非 MCP 调用数，空为 {} |
| actions,app_actions D | 按 act 动作与 app 分支计数 | 全部登记的 P，入口未知用 unknown，禁止从文本猜测 |
| issues | [{phase,code}] | 最多 8，见下文 |
| historical_issues C | [{phase,code}] | 保留原匿名全局提示及本人最近已结束会话收尾问题，最多 2，独立于 issues |
| error_counts,warning_counts C | 闭集码 → 次数 | 错误按现行 diagnosisFailureCode，每 P 最多一个，含无 Error 的 uncertain。警告按终态去重后每 P 每码一次 |
| wait C | total,timeout,timeout_met,timeout_unmet,timeout_unknown,timeout_unspecified | total 仅已有 Wait 结果。超时条件显式 unknown 与缺失分开 |
| wait_breakdown D | standalone,attached,exists,absent,unique,stable,elapsed,timeout | 前两项按入口分组，后六项按真实 Trigger 互斥计数，不创造 matched 枚举 |
| wait_ms D | total,max | 对已保存 Wait.ElapsedMS 求和与最大 |
| observation | published,complete,partial,failed | published=complete+partial，failed 只计明确的失败。没有后观察计划不算失败 |
| quality C | stable,unstable,unknown | 按已发布且有质量事实的 O 统计，禁止合成 degraded |
| quality_stop D | 按 Quality.StopReason 计数 | 有值才计 |
| tree D | full,delta,unchanged,matched_base,detail_only | 后三项按已有 tree_change，缺失不等于 changed |
| visual D | major,minor,unchanged,unknown | 仅按显式 visual_change |
| nodes D | samples,min,avg,max | 紧凑公开树逻辑节点数，avg 向下取整 |
| identity D | comparisons,retained,created,retired | 按 02 的可比帧累加，非唯一节点总数 |
| scroll D | total,observed,not_observed,unknown,not_executed | 有终态的 scroll，effect 按 status 同源，未执行单列，无证据缺项不补 |
| text D | total,submit_requested,submit_executed,readback_mismatch,enter_newline | 终态 text 请求、执行与警告分开，后两项按对应 warning code |
| auto_recovery D | total,transient_retry,text_rebind,container_rebind,scroll_rebind | 按最终保存策略一次，不以 attempts 为次数 |
| watch D | standalone,attached,complete,failed,not_started,dropped | 独立与附加分别计已知终态，dropped 仅累计已有摘要 |
| queue C | queued,timeout,rejected,wait_ms | D 或有排队/拒绝时。按本窗口 enqueue、queue_timeout、queue_full、累计实际等待 |
| cache D | app_find_hits,app_find_misses | 只数 cache_hit 已知的 find |
| performance_ms C | p50,p95,max | 全部有终态时长 P，分位缺失规则见 03 |
| cleanup C | state,exec,tasks,recents,display | 仅可归属的实际收尾事实，复用原字段枚举，缺项不补 |
| schedule D | 现行 DiagnosisSchedule[] | 保留本人跨会话最近 8 项，不参与本会话汇总。MCP 工具说明明确窗口 |
| performance,stages,slowest D | 见 03 | 有样本才输出 |
| events C,timeline D | 见 03 | 代表事件与最近终态同时存在 |

issues 延续可用性、当前收尾、最近不同失败的优先级。按 phase/code 去重。当前可用性仍检查查询时事实。保留至多 8 个不同操作问题及溢出标记，不能从代表事件重建 issues。警告、等待和正常结束不加入错误表。指定引用原会话结束改由 session.state/reason 表达，原操作若实际返回 session_ended 仍保留该错误。收尾 pending/unconfirmed 或缺失按原事实表达。

## 4. 指定引用字段字典

无参和指定记录中的同名字段采用按 coverage 区分的类型，建议用独立 Go 视图及自定义编解码。先确定 coverage 与 operation 是否存在，再按分支验证，不依赖 JSON 成员顺序。不要把统计对象直接当单条事实解码。

| 对象 | 适用 | 成员与条件 |
| --- | --- | --- |
| operation_info | P | tool,action,state,phase,origin。分支、阶段、归属有值才出，running 不得伪造终态 |
| session | P/O | state,mode,reason,origin。已结束或 D，使用原会话或有标记的退休事实，不能借用新会话 |
| references | P | input 为本人已核实的 O/P，P 输入时必带 input_retained 布尔，output 为已发布 O。无法核实他人引用不回显 |
| input | P | claimed，仅有认领语义且已知时，静态拒绝 false |
| lifecycle | P D | created_at,finished_at。运行中无后者 |
| timing_ms | P | operation、queue_wait、wait，D 增 service_uptime、session_elapsed、session_offset、cleanup。offset 为创建相对会话开始，start 早于会话时省略 |
| timing_ms | O D | service_uptime、session_elapsed、cleanup |
| text_input | P | write,submit,method。复用已公开的阶段结论，method 为 enter_key 或 tap，仅已确认计划有值时 |
| scroll | P | direction,amount,effect，按原计划和冻结事实 |
| auto_recovery | P | strategy,original_ref,recovered_ref,attempts，直接复用公开结构 |
| wait_plan | P D | until,stable,timeout_ms，已解析的实际生效值，纯定时不编目标 |
| wait | P | until（有目标时）、trigger,condition,total,elapsed_ms。D 复用 WaitResult 其余可用字段，含 observation_id 和受限匹配引用，不能裸用原目标内容 |
| watch,act_watch | P | 原摘要的数值、状态和失败码，不含图片和错误正文 |
| warnings | P | 按现行 warning 顺序逐行 diagnosis.warning，保留 code,stage,reason,expected_len,actual_len,refs 中适用项 |
| error | P | phase,code 及受控 reason,scope,stage,retry_parameter。按错误码对应的既有闭集逐一允许，禁止拷贝自由字符串 |
| observation | P/O | id,status,error。O 增 origin,revision。P 失败时无 id。D 增 retained、image_missing、image_error。发布状态 complete/partial，明确失败 failed |
| source | O | operation_id,tool,action，retained 表示源 P 原登记实例是否仍可查，false 在两种模式必出，true 仅默认可省 |
| capture | O | age_ms，D 增 captured_at |
| screen | O D | width,height,rotation,display（原显示 ID） |
| quality | P/O | state,samples,stop_reason，沿用现行 Quality |
| tree | P/O | format,base,previous,nodes,tree_change。P 默认只出已有 tree_change。O 默认省 previous，base 仅 delta |
| comparison | P/O D | previous_nodes,node_delta。只在有可比帧时输出 |
| identity | P/O D | retained,created,retired。只有成功比较才出 |
| visual | P/O | change，缺失省略，不能把缺失当 unchanged |
| lifecycle | O | state,claimed_by，有 claimed_by 时必带 claimed_by_retained（按原登记实例）。D 增 retired_at,actionable_until。仅历史关系，不授予输入权 |
| cleanup | P/O | 同上，按原归属，不能用当前无关收尾代替 |
| schedule | P | 默认只在排队或异常时输出完整单项数组，D 有记录即出。沿用序号、queue_depth、exit_reason、cache_hit 之间的原严格约束；validateSchedule 无参允许 session、last_session、own_records |
| stages | P D | 见 03，仅已封存阶段 |
| issues | P/O | 必出，原操作错误与关联问题，具体 error 行不能代替必出数组 |
| timeline | P/O D | 原记录会话边界和操作创建、终态或观察采集、退休，按实际已知时间升序，未知认领时刻不造时间 |

P/O 禁止无参统计、historical_issues。查询 P 不回放原树。P 关联的 O 被淘汰时仍显示摘要，retained=false。O 的 ready 仅为生命周期，输入资格查 status(O)。

## 5. 块、预算和覆盖

按表顺序发出；按模式省略无适用数据的可选块。块头固定为 performance v1 unit=ms、stages v1 unit=ms、slowest v1 entries=N、events v1 entries=N、timeline v2 events=N。行前缀分别 perf、stage、slow、event、event，结束行为 end 加块名。timeline v2 行用紧凑 JSON，其余用键值对。每块计数必须与实际完整行数一致。旧 timeline v1 仅保留旧契约测试材料，新服务不混发。诊断对象按 protocol.JSON 实际字节 ≤16384，锁外裁剪，结构化和文本从同一份裁剪结果投影。

先计算所有计数及 summary。正常样本窗口滚动、P/O 淘汰或 detail=false 不置 truncated。不同 issues 超 8 或预算删项置 true。依次删最旧跨会话 schedule、最旧 timeline、最慢列表中耗时最小项、低优先级 events、阶段分布尾项、非 all 工具性能尾项、身份与节点统计、其他 D 专项分组（按表逆序）、历史提示尾项、次要 issue、整张 warning_counts 再 error_counts。P 详情超限先删匹配引用组及整个 schedule，保留 condition/total/elapsed_ms 和 timing_ms.queue_wait，不能伪造 WaitResult。删分组须同步其依赖和解码规则。禁止切半个对象、伪造零计数或超预算交付。最大合法内容测试须证明剩余必需集合能放下。若实测不能满足，提交评审调整预算，不准静默放宽。
