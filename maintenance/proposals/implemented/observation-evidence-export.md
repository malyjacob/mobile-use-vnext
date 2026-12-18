# 提案：由引擎按输入 O 保留并导出同帧观察证据

状态：已实现（实现提交 8443e92a92d8cfc203fa1ea20c4386fae5d0b35e，2026-12-18）。
基线提交：`37f49f0acf766b1215f046be28febf9fd0f88832`（分支 `master`，`2026-12-18`）。
适用范围：显式启用的维护诊断采集、按 O 导出历史证据；用于百度贴吧两处 ref 点击拒绝的继续取证。
影响范围：`internal/engine`、`internal/android`、`internal/device`、`internal/httpapi`、服务启动配置、控制 App 自部署配置、构建/清单核验脚本、主机维护下载脚本、正式文档与验证记录。
契约（`/api/*` 字段与 `contract_version`）：不改变现有 `/api/*` 字段、14 个 MCP 工具及共同 `contract_version`；新增默认关闭的维护 HTTP 契约及独立 `evidence_version=1`，见 §6.1。

实现与验证记录：[维护观察证据导出](../../verification/observation-evidence-export.md)。正文方案保留设计基线，实际结果与偏差见 §11。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，
须按当时 HEAD 重新核对，重点为 `capture.go`、`observe.go`、`inspect.go`、
`android/device.go`、`observation/read.go`、`httpapi/delivery.go` 和 App 自部署配置。

---

## 0. 摘要

提案基线的 O 保留 RawNode、窗口事实、完整公开树和来源映射，但不保留原 XML，也没有原始证据导出入口。
新增请求内一次采证：沿原有 observe 路径取得新 O，只保留最终提交帧的完整证据。
全服务一个 O 槽，XML 8 MiB，完整包未压缩成员总量 16 MiB，提交后固定保留 30 分钟。
STOP 禁止迟到候选提交，但不禁止同 Agent 导出此前已提交的历史包；导出不恢复执行权。
本提案属于诊断能力取舍，不确认贴吧现象是引擎缺陷，也不改变采集参数、投影和点击判据。

## 1. 问题

### 1.1 现象与代价

2026-12-18 在 OnePlus PKR110、贴吧 `22.15.5.0`、virtual `1264×2780` 中，两条路径各复现一次：
“我的收藏”和“我关注的吧”右侧“全部”的 ref tap（省略 bubble）返回
`unsupported_node_action / no_interactive_ancestor`，status(P) 为 admission / not_executed。
立即新观察后，以错误中心发起独立坐标 tap，分别进入收藏列表和“我的吧”，status(P) 为 executed。
详细公开树上目标及祖先没有 tap/long_press/text，滚动祖先只有 swipe。
这些事实不足以判断原始能力是否在采集、XML 解析或公开投影过程中丢失。

前次完整请求、树、截图与系统 dump 保存在调查主机的仓库外私有目录，不是本仓库构建或验证前置。
公开维护材料不复制原始树、截图、日志、账户文案或设备凭据。前次没有同 O 原 XML，不能事后还原。
本提案不以“坐标成功”构造 ref 理应成功的测试断言。

### 1.2 证据链

| 事实 | 基线位置 | 含义 |
| --- | --- | --- |
| Capture 取得 XML 后解析，返回值不含 XML | `internal/android/device.go:622`、`:628`、`:661`；`internal/device/types.go:142` | 必须在新采集时额外保留原字节，历史 O 无法补回 |
| Capture 含节点、窗口列表及完整性标志、显示证据 | `internal/device/types.go:79`、`:142` | 窗口事实应取这个 Capture，不另跑 dumpsys 拼接 |
| Projection 含 Tree、Capture、Source、ContextSource | `internal/engine/engine.go:330` | 已有原始来源关联，导出不能从 compact 反推 |
| O 保存选定 Projection 和 Compact | `internal/engine/capture.go:649` | 导出绑定实际提交对象及其来源 |
| observe 采用单次 Capture，不启用收敛采样 | `internal/engine/settle.go:163`；`internal/engine/capture.go:246`；`docs/interface.md:183` | 本入口绑定这一帧，不增添收敛或二次采集 |
| compact 为完整树的独立投影，详细视图不做 compact 裁剪 | `internal/observation/read.go:12`、`:59`、`:88` | 精简阅读结构与执行结构需要分层对照 |
| ref 规划取完整树及 Capture | `internal/engine/tap_scope.go:283`、`:2851` | 不能把 compact 折叠祖先直接判为拒绝根因 |
| inspect 仅返回公开详细树，允许保留中的历史 O | `internal/engine/inspect.go:98`、`:120` | 没有原始导出能力，但历史只读语义已有先例 |
| 采集固定 compressed=true；Java 设置压缩并过滤不可见子节点 | `internal/android/device.go:622`；`ShizukuHierarchyDumper.java:128`；`ShizukuHierarchyXml.java:510`（后两文件在 `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/`） | XML 不是未经处理的 Android 全部内部节点 |
| 普通快照上限单份 4 MiB、总计 32 MiB；HTTP 大响应池 4 MiB / 2 项 | `internal/engine/engine.go:236`；`internal/httpapi/delivery.go:17` | 证据预算须独立有界，不扩大普通预算或阻塞普通交付 |
| 服务 bearer 与契约版本验证位于 HTTP 包装，状态由 engine 持有 | `internal/httpapi/server.go:141` | 维护端点也必须走认证及引擎归属检查 |

这是能力提案而非已定位缺陷，故当前不存在“贴吧根因先红用例”。若证据揭示实现偏离契约，
另按 [工程流程](../../process.md) 写先红用例、归因、同类核查；根因在契约则重新讨论取舍。

### 1.3 为什么直觉会出错

- 重新 dump 是另一次采集，不能标为旧输入 O 的原始证据。
- RawNode 反序列化为 XML 不会恢复字段缺失、源层级、原字节或 Java 过滤前节点。
- XML 内缺少能力仍不能直接归因 App；Android 压缩与 Java 序列化在 XML 之前。
- 公开 ref 在选择基线后可能重新分配；使用早期候选 Source 会得到错误配对。
- 把树输出到 stdout、stderr、诊断日志或恢复账本违反日志与隐私边界。

## 2. 目标与非目标

目标：对一次维护 capture 发布的 O，取得可以逐层比较 XML → RawNode → 完整公开树 → compact
的证据包；可在 ref 操作拒绝、后续 observe、STOP/end 后按原 O 导出，明确过期与缺失。
关闭维护配置时普通流程不保留额外 XML；开启后普通 `/api/observe` 也不自动采证。

非目标：不修复贴吧、不自动把 ref 改为坐标、不改变 compressed/max_depth/settle 参数，
不采集 Java 过滤前全部 AccessibilityNodeInfo、不部署第二个 UiAutomation 采集器，
不新增 MCP 工具、不做任意文件读取、截图/日志打包或手机端长期归档。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 保持现状 | inspect + 独立系统 dump | 无代码改动 | 无法证明同帧来源，原始能力归因悬空 |
| R2 仅导出已有 Projection | 输出 RawNode、窗口和映射 | 较小改动 | XML 之前与解析阶段无法区分 |
| R3 本提案 | 请求内保留原 XML，与最终 O 原子绑定，维护入口导出 | 增加有界内存及维护契约 | 超限/失败时不能得到完整包，须明确报告 |
| R4 常设 raw inspect/MCP | 原始材料作为日常工具响应 | 扩大正式工具面、输出量及隐私交付范围 | 大包挤占正常工具，长期维护成本高 |

用户已确认 R3 的方向和 §6.2 核心预算。R2 不满足此次 XML 取证要求；R4 当前不需要。
若 R3 证据表明问题发生在 XML 之前，再讨论同次 Java 遍历源属性旁证，不在本提案偷偷扩展。

## 4. 判据

1. **同帧**指同一次已完成的 Capture 来源及其最终投影，不声称 Android 整棵树是原子瞬时快照。
   原始 XML 为该次解析实际消费的 UTF-8 字节；记录传输来源 hierarchy/legacy_rpc、compressed、
   max_depth。legacy 回退导出解码后的 XML 原字节，不把 JSON-RPC 外壳称为 XML。
2. **完整包**必须含所有固定成员、无静默截断，并可核验字节数与 SHA-256。
   `Source` 的 raw index 指向包内 Capture.Nodes；ContextSource 单列；原始节点的存在性、
   false/0/空串/空数组与可空值按诊断 DTO 明确保留，不使用 omitempty 抹掉差别。
3. **唯一归属**绑定服务实例、Agent、来源会话、显示代次、O、revision、captured_at、提交时间。
   凭据、bearer、内部 socket token、连接配置绝不入包。TextSource 是节点私有来源标识，
   属于敏感证据而非授权凭据，按原值保留在私有包中，不入状态/日志。
4. **完整性与观察分离**：observe 成功而证据超限/编码失败时，O 正常发布，但 evidence=failed，
   没有可下载半包。observe 本身失败或提交门禁拒绝时，没有该次完整证据，也不保留迟到结果。
5. **历史证据不授权**：导出不认领 O、不续租、不发布新 O、不读设备、不复活会话。
   O 在普通保留池被淘汰不影响已冻结证据槽；证据槽也不阻挡新会话准入。
6. **不可替代**：不使用坐标操作后树代替 ref 输入树，不借另一次非压缩采集冒充同帧材料。

## 5. 算法

### 5.1 请求内采集与提交

```text
认证/版本/严格解码 → engine 校验来源、P 幂等及唯一证据槽
  → 预留 preparing 槽（只存归属和取消句柄，无设备权威）
  → 原 Observe 核心：工作位立即准入、续租/基线确认、原有单次 Capture
      请求局部标记 → 接收该帧 xml 或明确 oversize 标记
      构造最终 full Projection/Compact → 锁外预编码固定证据成员
  → 原发布门禁：会话/显示代次/工作拥有者/STOP/期限/普通预算重验
      成功：同一短锁内提交 O、最终 Projection 及已准备成员引用，绑定 evidence=ready
      证据失败但普通观察有效：同锁提交 O 和 evidence=failed 小元数据
      原观察失败或撤权：无新证据，释放准备槽
  → 返回普通观察结果 + 维护 evidence 元数据
```

请求限定 full=true、image=false、wait_ms=0，不从公共 ObserveRequest 增加字段。
重用 Observe 核心的请求局部采证选项，不通过全局“下一次 observe”开关传递。
不能在 HTTP 侧二次调用设备采集。静态业务动作不因采证改变判据。

完整成员在锁外限量编码并计算哈希。O ID 在现有提交锁内生成，故预编码正文不依赖 O ID；
提交仅附加有限元数据（O 等），为导出 manifest 预留 16 KiB，固定成员预算为 16 MiB 减此预留。
manifest 锁外编码，固定大小字段必须有长度界限并在提交前验证；不能提交 ready 后才发现包缺成员。
16 KiB 是保守子预算：正文超过 16 MiB 减16 KiB 时即失败，即使实际 manifest 更小也不借用预留。
这是低于总上限的明确拒绝边界，不承诺任意恰好16 MiB的成员组合都能接纳；不增大用户预算。
capture 只走 full 分支，但仍以实际最终 Projection 为准，禁止自行另造 ref。
本入口不进入 act/app/start 的收敛流程；多帧轮换、附图刷新均不在此次采证范围。

XML 用请求局部的 `CaptureWithEvidence` 结果旁证（或等价的独立返回载体）交给引擎，
不添加到普通 `device.Capture` 可持久引用字段。正常 Capture 方法及返回值保持原状。
Projector/Candidate、普通 O.Projection.Capture、基线池、操作记录不得持有 XML 或证据包引用。
只有请求局部准备任务、证据槽及有界导出任务持有额外字节；编码后释放原始临时引用。
普通 SnapshotCost 无需排除新增字段，因为 XML 从未进入其对象图；discard/到期之后即使
普通 O/基线仍保留，也不能继续牵住 XML。准备期间该 O 尚未发布，不会有其它线程复用其旁证。

### 5.2 槽、失败与期限

- 状态为 empty / preparing / ready / failed；槽含同一捕获请求的 P 及最终 O（若存在）。
- engine 为每次 capture 接纳分配单调槽代次。空槽 status 返回下一可用代次，capture 必须带
  expected_generation；同一短锁比较并递增，失败也不回退。旧代次永不再次启动采集。
  客户端丢失响应时先 status 查询，不能换新代次盲重试。该代次只防维护请求重入，不授予设备权限。
- preparing、ready 或 failed 非空时，新 capture 返回 409 evidence_busy，不排队、不覆盖。
- preparing 受原工作期限与取消约束；原 observe 失败/STOP/客户端取消后释放，
  迟到物理采集不得转为 ready。此类完成记录只留普通 P 结果与受控失败元数据。
- ready/failed 从 O 成功提交的单调时钟时刻起固定 30 分钟；status/export 不延长。
  失败元数据也占一个槽，避免下一次采证悄悄覆盖失败归属；可立即 discard。
- 状态检查惰性过期并安排定时释放；服务退出/重启不恢复证据。对失败包 export 返回
  409 evidence_unavailable，不另采集。对错误 O、他人 O、已过期/丢失的包统一返回
  409 evidence_unavailable，不泄露其它归属；同 Agent status 可查看当前槽的已知状态。
- discard 仅同 Agent 对匹配 O（已提交槽）或匹配 capture P 及其原 expected_generation（preparing 槽）有效。
  取消 preparing 也取消该维护 capture 请求，不调用 end、不撤销其它工作；迟到候选不得发布。

### 5.3 导出与并发

export 在引擎内按 O 校验归属、服务实例、期限、ready 状态及唯一导出名额，取不可变引用。
不占普通工作位、不进只读 FIFO；忙立即返回 409 evidence_export_busy。
锁外生成 manifest，并以未压缩 TAR 流导出，Content-Type=application/x-tar、Cache-Control=no-store。
只用固定文件名，不接受任意路径；原 XML 不经 JSON/base64 转义。成员大小总和≤16 MiB，
TAR 头/填充等容器开销另限 64 KiB，超界属于编码失败；不使用压缩率掩盖内容超限。
发送期限 15 秒，从取得导出名额起算；取消、断连或超时只结束该传输，保留槽供重试。
发送响应头之前失败返回维护 JSON error；开始 TAR 后失败只中断传输，不能追加 JSON 冒充成员。
主机先写仓库外 .partial，校验归属、所有成员大小/哈希、TAR 结束标志及传输完成后原子改名；
验收后显式 discard。服务端“发送完毕”不等于主机已验收，绝不自动清槽。

discard/到期使槽立即不可再次获取并取消正在进行的导出；已发字节不可撤回。
在途导出及编码的物理资源仍计费，释放前新的 capture 立即 busy，不能反复 discard 绕过上限。
这项诊断 busy 不阻挡普通工具和新会话。STOP 本身不走 discard，见下一节。

### 5.4 STOP / end 边界

| 时点 | 行为 |
| --- | --- |
| preparing 或未过 O 提交门禁 | 撤权并取消，迟到候选不发布；STOP 不等编码、网络或释放 |
| O 与 ready 包已经提交 | 只保留不可变历史材料至原定期限，不触及设备 |
| 导出已开始 | STOP 不等待也不取消这份已提交历史包的有界传输 |
| STOP 后发起 status/export/discard | 同 Agent、同服务实例可操作已提交槽，不续租 |
| STOP 后发起 capture | 必须经普通会话准入；旧会话不得继续采集 |
| 新会话启动 | 旧槽不构成准入屏障；旧历史包仍受原 Agent/实例/期限约束 |

维护历史读取是显式定义的例外，不复用要求当前 read epoch 的活动设备查询门禁，
也不放宽普通 app.find/list/snap/watch 的 STOP 交付规则。认证失效、服务重启、到期、
显式 discard 仍使读取失效。不能宣称撤回已发送数据或已派发 Android 命令。

## 6. 实现方案

### 6.1 接口与文件

维护入口只在服务启动配置 `maintenance.evidence_enabled=true` 时注册，默认 false；
缺省和 false 均不可访问（404）。所有请求仍要求 Agent bearer、当前共同 contract header，
并要求 `X-Mobile-Use-Evidence-Version: 1`；维护版本不匹配返回 409 evidence_version_mismatch。
请求上限 8 KiB，严格拒未知字段、重复键、大小写变体、尾随值、错误类型与显式 null。

| 路径 | 请求体 | 返回 |
| --- | --- | --- |
| POST /maintenance/evidence | `{kind:capture, reference:O或P, expected_generation:整数}` | 首次正常 observe result 及维护 evidence 元数据；强制 full、无图、无等待 |
| 同上 | `{kind:status}` | 当前 Agent 的唯一槽状态及已知归属元数据，空槽返回 empty |
| 同上 | `{kind:discard, reference:O}` 或 `{kind:discard, reference:capture P, expected_generation:原请求代次}` | 匹配当前槽则 discarded；槽不存在或归属/代次不匹配则 unavailable，不操作后来另一槽 |
| POST /maintenance/evidence/export | `{reference:O}` | 有界 TAR；响应头前错误返回维护 JSON error，开始发送后失败中断流 |

表内为字段形状说明，实际 JSON 所有键和值按类型编码。所有维护请求再带
`X-Mobile-Use-Service-Instance`，须匹配当前 health 中的 service_instance_id；重启后旧请求
明确拒绝，不能碰巧匹配重置后的槽代次。capture 的 expected_generation 为正整数、不得溢出；
从同 Agent 的 empty status 获取。status/export 不登记 P、不消费 O。

capture 必须提供现有 operation header P，格式沿用普通 P 规则。槽保留 P、Agent、reference、
expected_generation 构成的指纹及有限操作结果元数据，不保存完整 observation 重放副本。
现有 registerOperation 不比较 reference（operations.go:75），不能误称已有指纹检查。
本次只为维护 capture 增加此检查；普通工具彼此之间的 P 重放行为不改变。

| 场景 | 响应与防重入 |
| --- | --- |
| 首次接纳 | generation 匹配、P 未用于其它请求才登记 observe 操作并开始一次采集；首次成功含新 observation |
| 同 P/同指纹进行中 | 普通 running 操作视图及 preparing 元数据，无 observation、不再采集 |
| 同 P/同指纹已完成且槽仍保留 | 普通 finished 操作视图及原 O 的维护元数据，无 observation、不重采 |
| 同 P/不同指纹或普通请求 P 被用于 capture | 维护入口返回409 evidence_request_conflict，不能把普通重放当作采证结果 |
| 普通入口使用仍受保护的维护 P | 沿用普通重复 P 操作视图，不返回证据、不执行新工作；不新增普通错误码 |
| 普通操作记录在包保留期间面临淘汰 | 仅保护这个维护 P 的有限操作记录直至槽释放；槽自身仍保留指纹，双向检查在引擎登记临界区完成 |
| discard/到期/原 observe 失败后旧请求重试 | 记录存在则返回原有限视图并 evidence=unavailable；记录已淘汰则由旧 generation 返回409 evidence_request_stale，绝不重新采集 |
| 服务重启 | instance 不符拒绝；不恢复旧包或维护幂等权威 |

保护一个诊断 P 不得让普通操作/新会话容量永久受阻；需要普通记录容量时可先淘汰该普通视图，
以槽的小元数据对仍保留维护 P 提供同等重复操作视图，登记入口也须先查槽绑定后再决定新登记。
槽已释放后的普通入口遵循原普通 P 记录/关闭记录规则；本提案不修订普通 P 淘汰后的通用语义，
维护入口的防二次采集始终由 instance + generation 保证。
discard 引用 O 时不得携带 expected_generation；引用 capture P 时该字段必填，并须原子匹配
Agent、服务实例、P、原 expected_generation 与 preparing 状态。即使普通 P 记录已淘汰、同 P
被用于另一代次，旧 discard 也不得取消后来槽。字段省略/跨分支携带按严格请求错误拒绝，
已知字段但代次不匹配返回 unavailable。
discard 仅对当前匹配 O 或上述 preparing 绑定生效；槽已无此引用时返回 unavailable，客户端可把它视为
“当前已不可读取”，但不能宣称知道此前是 discard、过期还是淘汰。不得删除后来另一槽。
普通 status(P) 保持普通操作视图语义，不返回证据正文或完整 observation。

维护 capture 成功返回的 evidence 字段包括 version、state、observation_id、capture_operation_id、
captured_at、committed_at、expires_at、xml_bytes、member_bytes、可选 stage/reason/limit。
ready 之外不得出现“完整包”标志；失败计数字段仅在已知时出现，不伪造零。
失败枚举固定为 xml_over_limit/member_over_limit/encoding_failed/capture_cancelled；
普通观察失败使用其原错误，不把错误响应串写入诊断元数据。

包内固定成员：`manifest.json`、`hierarchy.xml`、`capture.json`、`public-tree.json`、
`source.json`、`context-source.json`、`compact-tree.json`。
manifest 记录来源元数据、构建源码提交/发行号/共同契约与维护版本、实际采集参数、
每个非 manifest 成员的长度和 SHA-256；manifest 不做自身哈希递归。
capture.json 用诊断 DTO 保留 Capture 全部原始事实；没有的事实如实保留未知，不补采。
XML 到 raw index 可按同一 parser 的遍历及合成根规则离线复核，Source 不从文字/坐标猜配。

| 文件/模块 | 拟改动 |
| --- | --- |
| internal/engine/evidence.go（新增）、observe.go、capture.go | 请求局部采证、唯一槽、短锁提交、P 归属、历史导出授权、期限/取消 |
| internal/device/types.go、internal/android/device.go | 独立的可选采集旁证返回载体，不挂到普通 Capture；只传纯数据，不持会话权威 |
| internal/android/rpc.go | 复用原请求与回退路径，记录真实来源；不增加第二次抓树 |
| internal/observation/read.go | 不改 SnapshotCost 语义；用测试核验普通对象图没有旁证，保持原4/32 MiB预算 |
| internal/httpapi/evidence.go（新增）、server.go | 维护严格接入、认证、版本、二进制响应；引擎决定归属与名额 |
| cmd/device-service/config.go、main.go | 默认关闭的启动配置，传入引擎和路由装配；无运行期全局开启开关 |
| android-control 自部署配置及构建脚本 | 显式维护构建参数生成启动开关，迁移既有/事务恢复配置，普通构建强制 false；同签名同包覆盖 |
| scripts/build-release.ps1、release-apk.ps1、verify-manifest.ps1 | 清单记录/核验维护模式，拒绝 APK 内开关与清单不符 |
| scripts/export-observation-evidence.ps1（新增） | 主机发起维护 capture/status/export/discard；仓库外暂存与校验；不访问 u2 |
| docs/interface.md、architecture.md、runbook.md、integration.md | 实施后写维护入口、同帧来源、预算/STOP 与部署说明；不把调查过程放 docs |

不新增 Android 探针 App，不读取 u2 私有 bearer，不通过 ADB shell 绕过引擎采集。
Java 节点采集与 XML 序列化算法保持不变；本次 App 变更只为构建开关进入受管服务配置。

### 6.2 配置与取值

| 项目 | 固定值/依据 |
| --- | --- |
| 开启 | 服务 maintenance.evidence_enabled，默认 false；构建显式 -MaintenanceEvidence 才生成 true 的 App 自部署配置 |
| 唯一槽 | 全服务 1 个 O，preparing/failed 也占槽，不跨 Agent共享 |
| XML | 8 MiB，按实际 UTF-8 字节，不按字符计 |
| 成员总预算 | 16 MiB，包含 manifest；正文子预算为16 MiB减16 KiB，保守预留不借用 |
| 保留 | O 提交起 30 分钟，单调时钟截止，读取不续期；wall clock 只作展示 |
| 导出 | 全服务 1 个；15 秒；分块缓冲≤256 KiB；TAR 容器额外≤64 KiB |
| 额外内容预算 | retained 成员≤16 MiB；单次采集 XML≤8 MiB、编码成员≤16 MiB，新增内容峰值计费≤24 MiB；无旧包/在途资源时才可准备 |
| 超限 | 完整证据失败，不改变正常采集深度/压缩/投影；不静默截断 |

8/16 MiB 和 30 分钟为用户明确确认值，不得在实施中悄悄增大以通过贴吧取证。
24 MiB 是新增证据内容计费上限，不是进程 RSS：已有解析对象、普通快照、Go 堆与运行时开销另计。
此入口单次 Capture，不存在收敛样本旁证；XML 临时引用在编码完成/失败后解除，普通池不得持有它。
分阶段使用计数写入器/有界缓冲，不能先无限 marshal 再检查大小；普通抓树现有 64 MiB 传输上限不改。
超过 8 MiB 的 XML 仍按原路径解析供正常观察使用，但不为证据额外保留它。
导出直接流用已编码成员，不构造另一份 16 MiB TAR 全缓冲；并发、超时、discard 的旧引用仍计费。

构建开关由显式参数生成到 App 配置与清单，不手改手机私有配置、不增加第二份发行号源。
发行号/Android versionCode 在实现交付时按 release/versions.json 单点递增并生成；共同契约不因维护入口变更。
维护开关关闭的下一次普通覆盖安装恢复 false；维护包开启状态必须在清单及运行说明可见。
具体迁移沿 SelfDeployConfig.prepare（基线:77）进行：先完成现有 recoverTransaction 或
loadIfValid，再在所有成功返回分支共同执行维护标志同步，不能只改新安装的 serviceJson。
保留已有 access/internal token、超时、路径及其它有效配置，只原子替换配置中的维护布尔字段；
不写 mcp-config/connection、不轮换令牌、不改账本/消息文件。新字段缺省按 false 载入，
校验器须兼容旧配置；恢复出的旧事务配置也必须再次同步到当前 APK 内标志。
此单文件更新在已有组事务恢复完成之后执行，采用同目录临时文件、刷盘与原子替换；
中断后启动重做幂等同步，不把局部更新当首次安装。同步失败不得启动配置与 APK 标志不符的新服务。
先通过现有受管退出/重启生命周期停止旧进程，再完成配置同步并启动新进程；无运行中热切换，
不启动第二个服务实例。覆盖安装后由新版 App 的服务启动路径完成生效，不能仅凭磁盘 APK 更新
就报告开关生效；须核验端点可用/关闭及新 service_instance_id。

### 6.3 日志与可观测性

不新增正文日志。仅按现有白名单机制增加或复用证据事件 ID、阶段/原因枚举、O/P、
布尔、字节数、耗时；具体事件集合在实现中收敛，不记录文件路径、应用文案、XML、
节点、截图、TextSource、异常字符串、token 或 manifest 正文。
主服务 stdout 仍只交付启动就绪回执，维护导出是认证 HTTP 二进制响应，不经 stdout。
维护 status 是受控小元数据，不提供原始证据片段或错误响应正文。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| engine 唯一权威 | 唯一槽、会话/O 绑定、导出名额及期限由 engine 管；适配器仅执行采集/传输 |
| STOP 不等待 | 仅有限内存撤权并触发取消，不等待采集/编码/HTTP；已提交历史读不带执行权 |
| O 单向消费 | capture 按 observe 发布新 O；export/status/discard 不认领、不归还、不发布 O |
| 条件提交 | 原发布门禁与证据同锁绑定；撤权后未提交材料永不发布 |
| 短锁与工作位 | 树算法/哈希/编码在锁外；capture 复用 WorkObserve 冲突即 busy；历史读取无设备工作 |
| 恢复屏障 | 不绕过运行目录锁、不保存恢复账本；旧包不阻挡新会话 |
| 日志/版本/消息 | 不记树、不含 notify 消息存储；发行号单源，维护版本与共同契约分开 |
| 隐私边界 | 完整 XML 是用户授权的私有诊断材料，不是脱敏公开文档；只导出目标 Capture，不读取其它存储 |

### 6.5 契约与文档影响

新增维护命名空间、启用配置、构建清单标志和维护版本，属于明确的诊断契约变化，
不是“没有任何公开面变化”。不改变 `/api/*`、MCP schema/工具目录或其 contract_version。
维护 DTO 独立于 protocol.Result，普通结果包装内不偷偷新增 evidence 字段。
正式文档只在实现后同步；本提案送审不修改 docs，不触发正式文档审计。
实施提交涉及 docs 时必须另行独立只读审计，不能用此次提案审阅代替。

## 7. 预期效果与能力边界

### 7.1 能治什么

给每个实际输入 O 建立可复盘的 XML/RawNode/窗口/完整树/映射/compact 链，
允许在原 O 已被后观察替换或会话 STOP 后导出；据此定位能力/祖先首次变化的层次。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 前次 O 的 XML 缺失 | 当时没有保留，无法回溯生成 |
| Android 压缩或 Java 过滤前缺节点 | 包从真实 XML 开始，不含之前的所有 AccessibilityNodeInfo |
| App 内部事件委托/DOM handler | 无障碍证据不是完整触摸分发实现 |
| ref 拒绝而坐标成功 | 本提案只取证，不改变两条路径的授权判据 |
| 包超限、服务重启、过期 | 显式无法导出，禁止新帧补齐旧包 |
| 整棵树原子瞬时一致 | 同次 Capture 也有系统遍历时间，包保留真实显示/窗口证据而不夸大 |

### 7.3 成本

没有额外设备采集往返；开启的单次请求增加 XML 生命周期、成员编码/哈希与导出 CPU/内存。
编码耗时计入原采集工作期限，不延长 observe/STOP 预算。普通请求不携带或计算证据正文。
真实延迟、峰值内存与贴吧 XML 大小尚未测量，在 §8 分别报告，不能先写成性能验证结论。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| 请求未开启/普通 observe/默认构建 | 无维护路由或无 XML 旁证；原观察行为不变 |
| 唯一槽与并发 capture | 仅一项准备；其它立即 busy；失败不窃取其它工作 |
| XML 字节、RawNode、Source 对齐 | 源字段 false/缺失/空值、窗口/父子/合成根按实际 parser 可复核 |
| 单帧次数与绑定 | 每次维护 observe 恰一次 Capture；XML与最终O/Projection来自同次调用，不因取证增采样 |
| 完整投影与 compact | Source 指最终树；中间祖先折叠不改变完整树能力 |
| XML/成员边界 | 恰好8 MiB XML及正文子预算可接纳，超1字节失败；manifest≤16 KiB、总成员≤16 MiB；普通O有效时仍发布，无半包 |
| STOP 与提交竞态 | 提交前取消零发布；提交后保留历史包；STOP 不等阻塞编码/发送 |
| 过期/时钟跳变/重启/池淘汰 | 固定单调 30 分钟，旧 O 被淘汰不丢包，进程重启不恢复 |
| 他人/错误 O/版本/严格 JSON | 无越权、无字段歧义、不泄露其它包 |
| capture P 重放/跨入口冲突 | 首次有observation、重放无；generation拒绝淘汰后旧重试，普通入口在绑定仍存时只回原操作视图 |
| 旧O仍在池内而包释放 | discard/到期后XML无普通池引用；释放在途任务后新capture可接纳，不绕过普通预算 |
| 既有配置迁移 | 普通→维护→普通保留凭据/路径/私有数据；事务恢复及中断重启后按当前APK标志同步，不起双进程 |
| 导出慢客户端/断线/重复 | 单名额、15 秒超时、不自动删除，重试字节/哈希一致 |
| discard 与在途释放 | 旧引用仍计费，不能绕过资源上限；不取消其它业务工作 |
| 延迟preparing discard | P1/g1释放并淘汰普通P记录后接纳P1/g2；延迟discard(P1,g1)返回unavailable，P1/g2继续 |
| 日志与普通预算 | 无正文/异常串，原 4/32 MiB 和普通交付池额度不变 |
| 反向对照 | 去掉 XML 保留或最终帧绑定后，同帧内容与哈希断言必须失败 |

这些是能力测试计划，不能包装为贴吧已定位缺陷的先红用例。
原始实机树不作为仓库 fixture；后续缺陷测试只使用脱敏最小合成数据。

### 8.2 实机/系统级

以下为原验收计划，实际执行结果与未执行项见 §11 及验证记录；测试、部署和实机由主代理亲自执行。

1. 代码/文档收敛并完成正式 docs 独立审计后，集中执行 scripts/test-nonengine.ps1 与
   scripts/test-engine.ps1；变更所涉 Java/构建配置检查按实际路径执行，不反复碰结果。
2. 同一源码实现提交构建维护 APK，scripts/verify-manifest.ps1 核验清单、签名、版本、
   工具目录和维护开关后，同签名覆盖安装 OnePlus，保留 App 私有数据，含手机 HTTP MCP。
   核验既有普通安装→维护包→同源码普通包的开启/关闭及实际服务重启；中断恢复在可控配置夹具验证，
   不故意损坏真实手机配置。完成证据采集后覆盖恢复普通构建并确认维护端点关闭；两种构建均核验清单。
3. 从同一源码提交构建并替换 Windows build/mcp-probe.exe；核验主机清单后，
   用新探针经 adb forward 转发服务端口与 HTTP MCP 端口，独立验证手机 HTTP MCP。
   转发前核对设备；按 AGENTS.md 第26条从 User 再 Process 读取 MOBILE_USE_TEST_TOKEN_ONEPLUS，
   不回显密钥、不写命令行参数；临时私有配置在仓库外，用后删除。
4. 每条贴吧路径：通过维护 capture 取得实际 O → inspect → ref tap（省略 bubble）→
   status(P) → 立即 observe/inspect/snap → 导出原 O 证据并校验完整性；坐标对照使用
   当前 O 与错误中心独立执行。不得复用历史 ref/O，不把坐标成功判为 ref 应成功。
5. 两条路径依次完成，第一包在主机验收后 discard 才采第二包；验证一个包在 STOP 后
   能由同 Agent 导出。验证无输入权恢复、无额外抓树、后续新会话不受旧包阻塞。
6. 逐层核对目标/最近相关原始祖先的 capability presence/value、窗口归属、几何、
   XML 到 RawNode、Source 到完整树、compact 的差异；有缺失如实记录，不猜测 App 事件机制。
7. 超限/超时/异常网络等可控失败优先在系统级测试服务验证，不为验证去修改用户真实 App 数据。
   记录采证额外时间、内容峰值与实际 RSS 测量，区分保证上限与观测数据。

依赖 Agent 配置及重连由用户处理。记录必须分开写磁盘探针替换、独立进程验证、依赖方切换。
此处包含仓库默认的三项发布交付，不因“维护构建”跳过清单或 Windows 探针。
不需要探针 App；如实施出现确有必要的新安装，沿用户已授予的安装确认范围处理系统提示，
不得扩展为卸载/清库、替换签名或绕过系统安全机制。

### 8.3 记录

实施后写 `maintenance/verification/observation-evidence-export.md`，注明实现提交、构建命令、
清单核验、手机/主机环境、真实命令及结果、未执行项。私有证据包在仓库外保存，公开记录只写
脱敏结论及受控元数据。实际记录已落盘，见头部链接。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 用户确认的方向 | 维护诊断、请求内一次采证、全服务一次一个 O、原采集语义、完整同帧证据 |
| 用户确认的预算 | XML 8 MiB、完整成员16 MiB、保留30分钟 |
| 用户确认的 STOP 边界 | 同 Agent 可导出已提交历史包；未提交候选不可迟到发布 |
| 实施授权 | 用户在审阅和解释后明确要求开始实现；独立探针执行后经用户同意列为未执行 |
| 经确认的工程方案 | 两个维护路由、启动默认关闭、维护版本1、请求全量无图、单导出15秒、TAR流、显式discard |
| 不改语义 | 不新增 ref 自动坐标回退，不改 compressed、max_depth、动作准入、普通工具目录 |

### 9.2 未决

- 独立审阅发现项已收敛，未改变用户确认的点击判据。
- 用户已确认实施，实际边界及未执行验证见 §11。
- 发行号为 0.80.0，Android versionCode 为 84，共同契约保持 57，唯一版本源不变。
- 若实测 XML 超8 MiB或完整包超16 MiB，本提案只能如实失败；扩大预算或拆包由用户另行决定。

## 10. 实施顺序

1. 独立只读 subagent 审阅此草案；主代理处理、说明采纳/不采纳理由，重大修改复检；呈用户确认。
2. 用户确认实施后复核 HEAD、接口与行号，先建立同帧/预算/STOP 的反向对照用例，再实施私有载体与 engine 槽。
3. 实施维护 HTTP、主机下载校验和构建开关/清单核验；同步正式文档，不能让接口绕过 engine。
4. 独立只读 docs 审计；收敛后由主代理集中执行两份全量测试脚本及相关 Java/构建检查。
5. 提交实现，注明审阅处理与文档审计结论；同一源码提交构建手机 APK、主机探针并完成 §8.2 三项交付。
6. 用户要求的两处实机证据取齐后再作缺陷/取舍分诊；不把取证能力上线等同于贴吧根因解决。
7. 写真实验证记录，再单独提交提案归档：头部写实现 hash，补 §11、移 implemented 并修正相对链接。

## 11. 实现结果

实现提交：
- 014e1b3a1621208d0ccc80bf048bcae5324b0c61：完整诊断能力、构建与正式文档。
- 8443e92a92d8cfc203fa1ea20c4386fae5d0b35e：未知时间字段省略修正。

### 11.1 已落地

| 提案条目 | 代码落点与结果 |
| --- | --- |
| 请求内单次同帧旁证 | internal/android/device.go CaptureWithEvidence、rpc.go fetchHierarchySource；internal/device/types.go CaptureEvidence；不进入普通 Capture 对象图 |
| O 最终提交绑定及唯一槽 | internal/engine/observe.go observeRegistered、capture.go publishTreeAttempt、evidence.go；8 MiB XML、16 MiB 成员、30 分钟、代次和保留 P |
| STOP 后历史读取 | internal/engine/evidence.go 导出授权及句柄生命周期；实机第二包在 end 后导出通过 |
| 默认关闭的维护入口 | internal/httpapi/evidence.go、cmd/device-service 配置；鉴权、版本/实例、严格 JSON、15 秒发送期限 |
| 开关、部署和清单 | SelfDeployConfig/Manifest/Supervisor 与构建核验脚本；普通→维护→普通覆盖安装保留私有数据，最终维护端点 404 |
| 主机下载校验 | scripts/export-observation-evidence.ps1 与 scripts/evidence-export；排他 partial、成员/哈希/大小/归属和 TAR 结束校验 |
| 验证和审计 | 主代理执行全量两脚本及影响路径测试；Huygens 实现审查 clean，Galileo 正式文档审计 clean；详情见验证记录 |
| 贴吧原始证据 | 两处 ref 拒绝、坐标成功均复现；同帧 XML→RawNode→公开能力未见丢失，不改点击判据 |

### 11.2 与提案不同或未执行

| 项目 | 处理与理由 |
| --- | --- |
| Windows 独立探针进程 | 未执行：临时私有配置与启动命令遭自动审批 blocked by policy，用户明确同意本次范围调整；磁盘替换与同源清单核验通过 |
| 最终源码与取证包 | 两包来自 014e1b3；实机发现空状态零时间后以先红用例修复为 8443e92，最终普通 APK 与探针均来自后者；未再安装维护包重复无关行为 |
| 真实期限/故障验证 | 未等待真实 30 分钟，未注入慢网络、崩溃、配置恢复中断；以定向测试覆盖相关分支，未新增完整 Android 配置恢复中断夹具 |
| 性能测量 | 未测 RSS 或诊断增量延迟；两次采集至提交约150/152ms仅为整体时长，不充当额外开销基准 |
| snap | 未保存截图；完整树、inspect 与独立动作结果已能核对目标和页面变化，没有需要截图消除的视觉歧义 |
| 上游根因 | 未取得 XML 前 AccessibilityNodeInfo/DOM/触摸处理证据；不能区分上游采集处理与 App/系统能力暴露不足，不扩大实现范围 |
| 审查发现项 | 采纳取消直接检查、manifest 预验、闭包释放、发送期限、取消回调收束及元数据/测试建议，均补足已确认边界；先红后绿与同类核查见验证记录 |
| 控制 App 打开 | ADB 启动命令遭自动审批拒绝，由用户手动打开，没有换命令绕过 |

以下保留提案阶段审阅历史，实施阶段的处理、正式文档审计与验证另见验证记录。
提案首轮独立只读审阅（2026-12-18，Huygens）返回4项阻断与2项建议；主代理核对源码后处理如下，
这些是提案修订记录，不是实现结果；修订后须同一审阅者复检。

| 发现项 | 主代理处理与理由 |
| --- | --- |
| P重放不应交付完整observation；记录会淘汰 | 采纳。沿用普通操作视图，补指纹/槽代次/实例边界及跨入口处理，不另保留观察重放副本 |
| 只改新配置生成器不能切换旧安装 | 采纳。补已有/事务恢复配置共同迁移、保留凭据与受管重启及普通→维护→普通验证 |
| observe并不执行收敛采样 | 采纳并纠正前期讨论。收窄为单次Capture，不改变原采集语义；去掉轮换测试与双帧预算 |
| Capture旁证会被普通O/基线牵住 | 采纳。改为独立请求返回载体，禁止进入普通对象图；补仍保留O时释放旁证测试 |
| manifest预留与“恰好预算成功”不一致 | 采纳澄清。保留有界预留方案，明确正文子预算和保守拒绝，不改变16 MiB总上限 |
| TAR开始后不能再返回JSON错误 | 采纳。头前JSON，头后断流，主机拒收partial |

首轮修订复检发现1项阻断及1项措辞建议：preparing discard 只绑定 P 无法区分同 P 后来代次。
主代理采纳，增加 P 分支必填原 expected_generation 的原子匹配及延迟 discard 竞态用例；
O 分支不增加代次字段。统一不存在槽时 unavailable 的表述，不新增 discard 完成记录。

2026-12-18 同一独立只读审阅者最终复检结论：**clean，无剩余阻断项，无新增建议**。
该结论仅针对提案静态审阅，不代表实现、测试或实机验证通过，也不构成用户实施授权。

---

## 附：本提案不改变的事项

- 业务执行权、O/P 消费、STOP 立即撤权及独立物理收尾。
- 普通 HTTP/MCP 契约、工具目录、消息读写边界与日志白名单。
- 原始采集压缩/深度、观察收敛、公开能力投影、ref/坐标不同的校验规则。
- 原始截图、树、日志、私人信息不入库；不操作旧项目，不把旧项目作为前置。
