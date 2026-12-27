# 提案：允许调用方为 ref 点击与长按显式假定目标自身的动作能力

状态：已实现（实现提交 `caf3a5de8a4437782539c8fbc5ab1b8f9e5c193e`，2026-12-28）。
[实现与验证记录](../../verification/assume-action.md)
基线提交：`3d5e96da4ffd08b95c923b310704a41b270a5fa6`（分支 `master`，`2026-12-28`）。
适用范围：HTTP / MCP act 的 tap、long_press ref，终态回放与调用指导。
影响范围：internal/{protocol,engine,client,mcp}、scripts/mcp-probe、skills/mobile-use、docs、release/versions.json 及生成文件，详见 §6。
契约（`/api/*` 字段与 `contract_version`）：改变，新增可选 assume_action 与封闭 warning 码 action_assumed，共同契约递增。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，
须按当时的 HEAD 重新核对（重点为 §1.2、§6.1 各文件和版本源）。

---

## 0. 摘要

部分 App 的真实触摸响应无法从公开动作列表确认。调用方可凭独立证据，为单次 ref 请求补充所需能力。
仅跳过因缺少该动作进入的冒泡、替代查找或拒绝，沿原直接目标路径规划与重验。
实际依赖假定且已派发时追加警告，保留原有错误和警告。不给观察树补动作，不自动重试。

## 1. 问题

### 1.1 现象与代价

分诊为契约取舍。用户报告可点击目标可能没有公开动作。普通请求可能转到祖先或返回 422 unsupported_node_action。
拒绝后改用坐标至少多一次 act，且坐标请求不再绑定原节点。特定 App 的响应尚未实测。

### 1.2 证据链

- internal/observation/build.go:603–610 分别读取 EffectiveTap 与长按标记。internal/engine/act.go:786–792 将两种 ref 请求送入 staticTapRefCheck。
- internal/engine/tap_scope.go:2976–3023 在摘要、几何、禁用等检查后判断 hasAction。缺能力时可能冒泡、共位、同范围子委托或拒绝。docs/interface.md:523 仅为部分拒绝给出中心坐标。
- internal/engine/tap_scope.go:2525–2563 和 ref_overlap.go:237–265 先规划直接目标，允许既有同范围子委托，再尝试 L3。ref_overlap.go:106–135、225–235 用静态落点命中的局部遮挡者生成 overlapped_point。
- internal/engine/act.go:2001–2057、1078–1091 在新帧检查匹配、TapProof、映射和公开能力。act.go:1625–1637 分查委托父与子。act_rebind.go:901、924、1287 也检查能力。
- internal/engine/act.go:447 合并计划警告。internal/protocol/warnings.go:57 与 internal/mcp/result_text.go:581 有封闭码分支。docs/interface.md:134–144 规定派发门槛、容量与回放。

- scripts/mcp-probe/catalog.go:152–154 校验字段数，checks.go:511–516 核查分支参数，result_v4.go:2249、2350、2404–2445 独立校验警告和提示。仅替换二进制而不更新校验会拒绝新目录或结果。

### 1.3 为什么直觉会出错

仅改静态 hasAction 会在新帧因同一缺失再次拒绝。全局修改 hasAction 或原始节点会污染其他目标的竞争判断、能力变化检测和后续观察。坐标中心也可能落在别的控件上。

## 2. 目标与非目标

只允许指定 ref 自身在本次 tap 或 long_press 规划中满足对应能力前提。两类动作已有的适用错误、警告和恢复路径均保留。排除 text（含 submit_ref）、scroll、坐标及其他动作，不扩大推断、不承诺业务成功。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 保持现状 | 选候选或坐标 | 拒绝后多一次请求 | 坐标缺少原身份约束 |
| R2 加推断 | 全局扩充能力规则 | 需跨 App 证据与维护 | 误报改变其他调用方行为 |
| R3 单次显式假定 | 调用方指定，返回警告 | 修改契约，调用方核验 | App 可能忽略或由其他控件响应 |

选 R3。独立视觉或业务证据可以在第一次调用前存在，不强制先失败、附理由或设置配额。

## 4. 判据

- 扁平 act 示例 `{"reference":"O1","kind":"tap","target":{"ref":"n42"},"assume_action":true}`。字段与 bubble 同级，仅上述两类 ref 可出现，布尔值，省略等于 false。其他入口即使 false 也拒绝。拒绝 null、非布尔、重复、大小写变体与未知键，沿用严格接入错误。
- 先过原目标合法性检查。仅当显式 true 且原 O 中目标缺请求动作时记 used，包含仅有其他动作的节点。即使 bubble 省略或为 true 也不走缺能力分支。已具备能力时完全沿用原行为，后来丢失能力不得补救。
- 仅为本次原目标的“具备请求动作”判定提供例外。保留直接规划本来允许的同范围子委托，子节点必须真实具备能力。禁止把假定传播给祖先、载体、候选建议、其他控件或其他请求。重锚仅限原规则证明的同一逻辑目标，仍须满足原有身份、唯一性、几何、真实能力变化及证明约束。
- 以正常直接路径为对照，除被替代的缺能力分支外保留错误码、HTTP 状态、reason、scope、阻塞与候选详情、恢复提示及适用警告。无法规划仍报 no_safe_point 等原错误，动态变化仍按 target_changed 等处理。不得把失败改报为成功或自动裸点。
- used 且已派发的 executed / uncertain / partial 终态，向原警告追加一次 `{"code":"action_assumed","refs":["n42"]}`。必带且仅带请求 O 的目标 ref，其他可选字段均禁用。即便后续委托或重锚也标原目标。running、未派发及 not_executed 不出。保留既有顺序、去重和四项上限，两种 ref 直接路径的 L3 风险与假定合计两项。首次终态、重复 P、终态 status(P) 一致。
- 例如 n42 的 L3 静态落点也被局部遮挡者 n57 覆盖，保留 `{"code":"overlapped_point","refs":["n57"]}`，再追加上述 n42 警告。前者只说明原规划风险，不能确定实际接收者。L1/L2 不因假定新增重叠警告。

## 5. 算法

```text
严格接入 → 定位原 O / ref → 原合法性门禁
used = request.assume_action && !hasAction(target, requestedAction)
if !used: 原流程
else: planDirectTapRef(原目标, 允许原有同范围子委托)
规划失败 → 原静态错误，不认领
规划成功 → 将 used 与原 ref 绑定到该计划 → 原条件认领
新帧匹配 / 重验 / 允许的恢复 → 原派发门禁 → 派发 → 后观察与终态
```

重验时只在计划标记对应的目标位置允许持续缺失，保留真实 raw、TapProof、匹配键、窗口和遮挡签名。不得升级梯队或扩大重试预算。警告并入计划后由原派发事实门控，不以成功后观察推定派发。取消、超时、预算耗尽、STOP 均走原错误与终态路径，认领后不归还 O，证据不全保持 uncertain，迟到结果不能发布。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| internal/protocol/{requests,encode,argument_diagnostics,argument_relations}.go、internal/client | 按 bubble 的存在性模式补充 Operation 字段、严格解码、分支校验、编码及客户端往返测试 |
| internal/engine/{tap_scope,act,act_rebind,ref_overlap}.go | 在静态直接入口记录使用事实，核对直接目标、委托父、瞬态重试、重锚候选与最终绑定，保留真实能力比较，复用计划警告合并 |
| internal/protocol/{warnings,responses}.go、internal/mcp/{schema,result_text}.go | 校验新码，检查序列化、结构化投影与文本 note，更新 act 描述、参数、分支白名单、工具指纹与相关快照 |
| skills/mobile-use/SKILL.md | 更新决策示例和效果核验指引 |
| scripts/mcp-probe/{catalog,checks,result_v4}.go 及测试 | 同步字段清单、布尔类型与无 schema 默认值检查、分支样本、警告还原及 note 一致性校验 |
| release/versions.json 及生成文件 | 仅改版本源，按现有脚本生成 |

### 6.2 配置与取值

每次显式选择，无会话开关。MCP act 描述及字段说明强调默认关闭，优先真实动作与正常冒泡，仅在视觉或上下文独立支持该目标自身响应时启用。拒绝本身、文案匹配、遮挡、失效均不足以启用。保持全局指引简短，不在通用错误中推荐开启。
Skill 对照独立自绘按钮与卡片标题，提示高风险操作先核对授权与对象，派发后核实效果，未见变化不盲重试。仅改仓库技能源。指导不能强制客户端诚实判断。

### 6.3 日志与可观测性

不加日志、正文或新顶层字段。按 internal/mcp/result_text.go:369–395 复用 touch_warning 的固定位置与三条 note 上限。存在 action_assumed 时单码或双码均只派生一条 touch_warning，固定文案为 `action assumed; warning refs belong to the request O, not the new O; verify which control responded before retrying`。其他情况不改原文案，不额外挤占 wait_timeout 等提示。文本警告行与结构化结果分别保留所有适用警告。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 引擎唯一权威、短锁、STOP | 仅计划内布尔事实，锁内不加树遍历或 I/O，不增加派发 |
| O/P 与提交 | 静态拒绝可用原 O 新 P，认领后不归还，重复 P 不重派，发布前仍重验 |
| 事实分层 | 警告不改执行、观察、会话或收尾事实，不修改公开 actions |

### 6.5 契约与文档影响

基线 release/versions.json:2–4 为 0.102.0 / 74 / 108，拟按下一次功能发布递增至 0.103.0 / 75 / 109，若基线前进按最新源顺延。同步 docs/interface.md、integration.md、mcp.md、client.md 中相关参数、封闭码、重验、回放与调用示例，核对其他版本引用。共同契约不匹配按原机制拒绝。

## 7. 预期效果与能力边界

### 7.1 能治什么

目标可定位、可通过直接规划和重验，唯独缺少公开动作时，可直接凭 ref 尝试一次输入。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 无节点、失效、禁用、只有摘要、硬遮挡 | 原门禁仍生效 |
| 已派发但无反馈或别的控件响应 | Android 分发与业务状态无法由假定证明 |
| 调用方总传 true | 指引降低误用，不能验证调用方意图 |

### 7.3 成本

无额外设备采集、持久化或日志。依赖假定的请求承担正常规划与重验成本，相对早拒绝可能增加计算与设备往返。响应增加一条有界警告及按需文本提示。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| HTTP、强类型客户端、MCP 两动作 × 省略/false/true，非法类型、重复键、大小写、null、坐标及其他动作含 false | 正确往返，非法组合在接入层拒绝 |
| 主机探针目录与分支样本、单码/双码文本还原、与 wait_timeout 并存、错误 note | 两动作合法与非法组合判定一致，逐码还原原 refs，提示顺序与内容一致，拒绝不匹配结果 |
| 两动作各用无能力、无祖先、无竞争的稳定目标 | 普通请求 422，原 O 新 P 假定后同目标一次派发并警告；移除实现后后者失败 |
| 可冒泡祖先、只有其他动作、三种 bubble 取值、已有能力 | 用计划绑定与落点区分祖先和目标；已有能力无新警告 |
| 同范围子委托、L1/L2、局部重叠 L3、硬阻塞 L4 | 对照正常直接规划，子能力不可假定，L3 两码各自 refs 正确，L4 保留错误详情且未派发 |
| 摘要、根、上下文、禁用、无几何、未知 ref、候选干跑 | 原拒绝与候选能力语义不变 |
| 新帧持续缺失、真实能力变化、原有能力丢失、换窗、遮挡加重、瞬态恢复、重锚唯一与歧义 | 仅放行持续缺失这一条件，保留原匹配/证明与错误，重锚不换警告 ref |
| STOP、超时、未派发、已派发不确定、后观察失败、重复 P、status、非法警告形状 | 终态与派发次数正确，回放一致，拒绝缺失或多 ref 的新码，MCP 文本和结构化均不吞原警告 |

### 8.2 实机/系统级

由主代理执行。核实目标设备和 adb forward 归属，按 AGENTS.md §26 使用对应密钥。核验同一源码提交的发布清单、签名与工具指纹后，手机单 APK 同签覆盖，保留私有数据并启动手机 HTTP MCP。选无副作用且可复位的目标，各做 tap、long_press 普通拒绝与显式假定对照，记录原 O、新 P、outcome、警告、status 回放和可见效果，另核对已有能力开启无新增警告。无合适样本则记录缺口，不以派发代替业务响应。
核验主机清单，替换 Windows build/mcp-probe.exe，经 adb forward 转发手机服务与 HTTP MCP 两端口，以新探针独立进程核对工具 schema 和上述调用的 MCP 结果。依赖 Agent 配置和重连由用户处理。当前未执行。

### 8.3 记录

写入 maintenance/verification/assume-action.md，分别记录实现提交、环境、命令、实测结果与缺口、探针磁盘替换、独立验证、依赖方切换状态及审查取舍，不保存敏感原始材料。

提案审阅两项均采纳。探针独立封闭校验要求同步适配，复用 touch_warning 位置可避免新提示挤占原提示。归档时在 §11.2 或验证记录中保留取舍。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 讨论共识 | 两种 ref 动作、仅跳过缺能力分支、原规划及安全检查与错误警告保留、按实际使用警告、MCP 和 Skill 指导 |
| 提交确认的细节 | 与 bubble 共存、保留正常直接路径委托、警告仅指原目标、沿用现有恢复与派发门槛 |

### 9.2 未决

无独立悬项。由用户在实现前确认整份提案。

## 10. 实施顺序

1. 独立只读提案审阅、处理发现并按需复检，用户确认后实施。
2. 先建对照测试，完成严格协议与引擎，再同步客户端、MCP、技能、版本及正式文档。局部验证可分别进行。
3. 正式文档由独立只读子代理审计并收敛。代码和文档稳定后主代理集中执行 scripts/test-nonengine.ps1 与 scripts/test-engine.ps1，记录真实结果，先提交实现。
4. 主代理从同一源码提交构建并核验清单，手机单 APK 保数据覆盖安装，完成 §8.2 最小实机闭环。核验主机清单并替换 Windows build/mcp-probe.exe，经双端口转发独立验证手机 HTTP MCP。依赖方配置和重连由用户处理。
5. 补验证记录、实现 hash 与 §11，移入 implemented/ 并重写相对链接，单独提交归档。

## 11. 实现结果

### 11.1 已落地

| 提案条目 | 代码落点 |
| --- | --- |
| §4 单次布尔、严格接入 | internal/protocol/requests.go 的 Operation.ValidateEffectiveDefaults、DecodeAct，encode.go 的 encodeOperation 和参数诊断表 |
| §5 静态规划与新帧 | internal/engine/tap_scope.go 的 staticTapRefCheckWithOptions、tapPlan.acceptsTarget，act.go 的直接与委托父重验，act_rebind.go 的 buildPool、templateTargetGate 与 proveCoextensiveRebind |
| §6 终态警告与指引 | protocol.ValidWarnings、原有 act 派发警告合并，internal/mcp/result_text.go 的 deriveResultV4Notes、schema.go 和 skills/mobile-use/SKILL.md |
| §8 验证与交付 | scripts/mcp-probe 的目录、分支校验、decodeWarning 与 expectedResultV4Notes。双清单、手机覆盖、独立探针和实测见验证记录 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 审阅两项 | 均采纳并复检通过。探针独立校验目录和封闭警告码，必须同步。复用 touch_warning 同一顺位可保留其他提示预算 |
| 客户端与结果编码 | 沿用请求编码和响应校验共用路径，仅新增客户端测试。既有结果编码调用 ValidWarnings，无需重复分支 |
| 验证粒度 | STOP、超时、候选、换窗、瞬态重试等共用门禁沿用既有回归，未逐一与新参数作笛卡尔积。重叠、委托和重锚由主机验证。实机只测受控夹具，不外推第三方 App 或长按菜单效果 |
| 外部依赖 | 按约定未切换依赖 Agent 或外部技能副本，仓库内更新技能指引 |

## 附：本提案不改变的事项

- 观察与推断规则、坐标动作、输入授权、设备指令、会话与恢复账本、STOP、派发证据及既有规划风险阈值。
