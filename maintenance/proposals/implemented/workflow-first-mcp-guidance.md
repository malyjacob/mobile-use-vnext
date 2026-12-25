# 提案：按调用决策重排 MCP 发现指引、输入 Schema 与可选 Skill

状态：已实现（实现提交 `9b633a85024525007d5cebe4bb68015eecc12e26`，2026-12-25）。
基线提交：`8053230b1aab7067371a7637b56839d8b698b963`（分支 `master`，2026-12-25）。
适用范围：手机 HTTP MCP 的 `server/discover`、兼容 `initialize`、`tools/list`，加载或不加载英文 mobile-use Skill 的调用方。
影响范围：`internal/mcp/schema.go` 及发现、投影对照和内容测试，`skills/mobile-use/SKILL.md`，`scripts/mcp-probe/` 的目录守卫与反例，`eval/tests/` 的离线投影检查，§6.5 所列正式文档，`release/versions.json` 及版本生成文件。
契约（`/api/*` 字段与 `contract_version`）：不改变，维持 `70`。发现正文、目录指纹与 Skill 内容会变。仅允许 §4.4 列明的等价结构改写，不改变请求接纳集合、执行与结果语义。

[实现结果](#11-实现结果)与[验证记录](../../verification/workflow-first-mcp-guidance.md)。以下 §0–10 保留提案时的判断和计划，实际执行范围见 §11。

本文行号、函数名、常量和默认值以此基线为准。代码前进后须重新核对，尤其是 [发现目录](../../../internal/mcp/schema.go)、[Skill](../../../skills/mobile-use/SKILL.md)、[严格请求解码](../../../internal/protocol/requests.go)、[MCP 契约](../../../docs/mcp.md)、探针、评测依赖锁与[版本源](../../../release/versions.json)。方向与边界已经讨论，方案细节待用户确认。

## 0. 摘要

分诊为**取舍**。采用已讨论的路线 B，按“进入会话、选择任务、判断已有证据、定位、执行、核验、恢复、交还”重新组织四层指引。
全局说明提供决策顺序和跨工具不变式，工具描述处理本次调用的风险，Schema 负责构造请求，可选 Skill 用案例教授取舍。
以 310 次 OnePlus 调用中的正反例、14 工具源码和两种宿主可见形态检查信息能否到达决策点。保留必要的安全重复，不设置篇幅上限。
不新增工具、参数、等待表达式、错误分类或运行时自动恢复。本文定义设计、审查结果和验收条件，不交付可安装的改写稿。

## 1. 问题

### 1.1 现象与代价

**取证来源。** 本地 `.state/mobile-use-oneplus-20261225-231708.md` 第 3–35、37–57 行及第 67 行后的序号表，配套分析 `.state/mobile-use-oneplus-maintainer-analysis-20261225-232729.md`。下文 # 均为该报告的调用序号。两份记录不作为构建、测试或审查的必备输入。报告未核验手机制品与当前 HEAD 的对应关系。下列观察用于选择案例，不能证明某句说明导致了某次操作，也不能推算改写后的模型成功率。

OnePlus 虚拟屏四个 App，310 次调用，305 个 ok、5 个 err。10 次超时和 2 次警告已包含在 ok 内。共 77 次 act、47 次 inspect、58 次 snap、36 次独立等待、40 次随动作等待，触及 10/14 工具。未实测 shell、notify、diagnose、keepalive。73 次主动完整 observe 含测试取证，不能一概计为浪费。客户端中位耗时分别为 inspect 12、observe 83、snap 317、wait_for 565、act 974 毫秒，混有失败、传输与内联等待。只能说明选错证据可能多一次往返。

| 现场证据 | 需要在决策点解决的问题 | 不据此改变的语义 |
|---|---|---|
| #3–4 用 action 查找遭 invalid_request，改 kind 成功 | 让第一个可复制的 app 示例直接体现 kind，区别 act.operation.type 与查询 action | 不放宽接入或改错误体 |
| #11–18 弹窗换任务，截图、点击均遭 foreground_changed，点击未派发且有新 O，等原页面搜索又超时 | 截图拒绝时暂停旧计划，已有新 O 先读弹窗。#18 的 delta 回指弹窗前的 full | 不跨任务追点，不把多个 delta 串接 |
| #79–80、#163–165 两次严格截图 target_changed 后仍点旧 ref | 调用方跳过了已有刷新指引。把“仍有输入权”和“仍有定位依据”拆开 | 后续页面出现不能证明失败当时身份未变 |
| #51–56 写入警告、原值零匹配、严格截图核对后单点搜索 | 保留核对全文及目的地的正例。#53 为本地展示失败 | 不推断前缀来源，不自动剥离、重写或提交 |
| #90–91 最热目标 1、状态匹配 0。#95–100、#112–116 命中回复或歌单仍显示加载 | 目标、选中状态与业务结果分开。等列表独有信号并核对同帧 | 不推断实际排序，不将标题当内容完成 |
| #121、125、132、175 弹窗、简繁差异或入口文案未在目标页出现，#127、177 正则唯一命中 | 先读实际标签，必要时有限备选，入口名不能代替期号 | 不默认做简繁归一化 |
| #117、212、279、293 仅等稳定，均以 2 秒预算超时 | 先读终帧决定能否继续。不知道具体采样原因 | 不改连续三帧判据，不把总耗时直接当等待预算 |
| #200–202 十个匹配只展开五块，截图当时显示一条，坐标有 ambiguous_point | 缩小查询，核对位置，再以新观察确认输入框 | 不提高展开上限，不据警告猜测触摸归属 |
| #222–227 星标和计数共同变化，#254–257 缩放树不变、视觉变化大 | 选择局部核验，区分信号与目标证据 | 不推断服务端持久化，不以树不变重放手势 |
| #272、307 四个 owned，#308–310 end 撤权后 pending，可准入，随后按结束 P 确认清理 | 结束前保护待编辑窗口，结束后区分准入与收尾 | 不延迟撤权，不对普通结束强制轮询 |

### 1.2 证据链

#### 历史决策与现行约束

- [0.71.0 提案](agent-guidance/README.md) 第 42–72、98–112、138–162、307–325 行。继承发现自足、Skill 可选、按决策审核、八个封闭动作分支、app 平面对象、内容与结构双基线、SDK 实测和探针反例。该版通过四份附件固定交付文字，也记录了宿主裁剪风险及未对最终文案专项复测的边界。旧查询 OR 示例已不适用于现行单目标，不能回填旧附件。
- [0.78.0 提案](guidance-realignment-post-071.md) 第 13–30、120、159、180、294–313 行。保留 FIFO 的排队与采集时机、find 数组与截断、宿主丢条件时的字段提示、全英文与方言限制、探针精确例外。其时的 selection_restore 说明以现行 [docs/mcp.md](../../../docs/mcp.md) 第 101–102 行的 write/submit 两阶段为准。历史评测数组缺陷已处理，不重复立项。
- [统一目标查询提案](compact-target-inspect-wait.md) 第 287 行及 [docs/mcp.md](../../../docs/mcp.md) 第 36 行取消了旧 Skill 16 KiB 门槛。四层体积只作诊断。不会借整顿恢复字节、token 或百分比上限。

#### 当前产品路径

下文 S 表示 [internal/mcp/schema.go](../../../internal/mcp/schema.go)，K 表示 [skills/mobile-use/SKILL.md](../../../skills/mobile-use/SKILL.md)。数字为基线行号。

| 路径 | 入口、数据来源和失败边界 |
|---|---|
| 发现与注册 | S:25–30、277–289、356 起定义单份 callerGuide 与固定目录。[server.go](../../../internal/mcp/server.go):57–102 将说明、描述、Schema 和只读注解交给 SDK。[schema_test.go](../../../internal/mcp/schema_test.go):484、501 分测 discover 与兼容 initialize。目录由 [catalog.go](../../../internal/mcp/catalog.go):25–80 导出。发布指纹只含数量、源顺序、名称、描述、Schema，漏改全局说明或只读注解不能靠指纹发现 |
| 请求 | [server.go](../../../internal/mcp/server.go):193–217、743–894 按工具准备请求，准备失败返回接入错误，工作工具在其后才分配 P。[discovery_test.go](../../../internal/mcp/discovery_test.go):90–224 分别检查 Schema 形状与 prepareCall 接纳。例：list 缺 reference、空白数组项、独立 stable 加一秒可通过形状而被解码拒绝。不得把建议发送的字段误述为所有组合的拒绝规则 |
| 观察与查询 | S:210–239、289–354，[inspect.go](../../../internal/engine/inspect.go):32–95、146–188 读存量树并选择展开块。[query.go](../../../internal/observation/query.go):85–114、193–218 分开目标、命中、未知；[wait_for.go](../../../internal/engine/wait_for.go):178–201、220–352 用发布帧重判目标，采样失败打断连续计数。[act_wait.go](../../../internal/engine/act_wait.go):17–63 与独立等待共享等待逻辑，预算入口不同 |
| 截图与失败 | [requests.go](../../../internal/protocol/requests.go):120–149、928 起区分 O/P、节点、矩形和预设，strict 即使为 false 也须有 node。[snap_strict.go](../../../internal/engine/snap_strict.go):43–55、96–177 单次核验，前台变化、候选不唯一、裁剪不合等不能视为一次成功定位，不产生替代 O。S:170 已说刷新，S:443–449 的本工具描述只泛称界面变化，K:48 提示夹在选区说明末尾 |
| 结果读法 | S:261、381以 operation_state=running 表述排队。[result_text.go](../../../internal/mcp/result_text.go):396–416 和 [docs/mcp.md](../../../docs/mcp.md):163 的 v4 文本头为 state=running，结构化键为 operation_state。指引应标明两种读法。质量对象在文本中省略，见 result_text.go:74–78、155–158。不能教 Agent 查找文本中没有的字段 |
| 离线与在线 | [eval/fixture/main.go](../../../eval/fixture/main.go):151–154 直接导出说明与目录，[guidance.py](../../../eval/mobile_use_eval/guidance.py):49–60、98–117 加载和投递，[behavior.py](../../../eval/mobile_use_eval/behavior.py):34–58 组装提示。[checks.go](../../../scripts/mcp-probe/checks.go):272–315、381–402、447–558 和 [探针目录](../../../scripts/mcp-probe/catalog.go):27–103、600–662 分别核对双入口、目录与清单。宿主加载的 Skill 为另一条交付路径，见 [integration.md](../../../docs/integration.md):79–83 |

#### 量化与宿主审查

基线 Windows Go 1.27.1，`GOEXPERIMENT=jsonv2`。本次只运行既有定向基线检查，未修改实现。以下命令中的五项通过。

```powershell
$env:GOEXPERIMENT = 'jsonv2'
go test ./internal/mcp -run '^(TestDiscoveryFootprint|TestPublishedSchemas|TestDiscoveryContent|TestMobileUseSkillSync|TestDiscoveryCatalogStyleGuards)$' -v -count=1
go run ./eval/fixture -export
```

| 口径（UTF-8 字节） | 0.71.0 | 0.78.0 | 0.95.0 基线 |
|---|---:|---:|---:|
| Instructions | 16,800 | 18,297 | 22,996 |
| 14 描述正文 | 16,017 | 17,981 | 20,661 |
| SDK 工具数组 | 37,217 | 39,775 | 49,480 |
| 发现合计（说明 + 数组） | 54,017 | 58,072 | 72,476 |
| Skill 单列（LF） | 13,794 | 13,584 | 20,469 |

前两版分别取提交 `7b8a4de`、`3f00142` 的 S、K 原文与前述归档 §11、[0.78 验证记录](../../verification/guidance-realignment-post-071.md):27–34，0.71 数组由合计减说明。基线 [TestDiscoveryFootprint](../../../internal/mcp/schema_test.go#L415) 测得 Schema 合计 27,612 B，已含在数组中，不能重复累加。此前 64,126 B 是说明、描述和 Skill 三项正文之和，不是 SDK 目录体积。

- **宿主一，当前会话可见工具元数据。** 取 mobile-use-oneplus 前缀的工具，逐项检查是否包含导出的自身 description 与完整 instructions，均为 14/14。act 的 TypeScript 声明可见联合类型，未呈现嵌套字段说明。此为会话包装观察，不能断言 SDK 在线重复发送 14 份，也不能推算模型实际 token、缓存或计费。后续不要求用户重连来复现此包装。
- **宿主二，离线投影。** 按 [锁定版本](../../../docs/benchmark.md#L3) Inspect AI 0.3.295 的 `inspect_ai/tool/_mcp/_local.py:335`，对导出的每份 schema 做 `ToolParams.model_validate(s).model_dump(by_alias=True, exclude_none=True)`，递归按属性及数组下标比较。实测 snap.region 丢 oneOf，投影仅余 description。app.query 数组丢 minItems/maxItems。inspect 与独立等待丢 minProperties、if/then，inspect 还丢 not。act 有分支和顶层 not、if/then、修饰键数量与唯一性以及内联等待条件丢失。其余九项在这一轮键路径比较中未发现缺键，不保证所有模型供应商保留相同内容。
- **等价性预查。** 仅将内存副本的 snap.region.oneOf 键替换为 anyOf 再投影，可见三项枚举和 integer 数组，仍丢 minItems/maxItems。只证明该版本投影可表达两支。未修改源文件、未实测新目录，未把合法 oneOf 归为引擎缺陷。
- **重复度。** 以说明、14 描述、Skill 共 16 份独立文本，按正则 `(?<=[.!?])\s+|\n+` 分句，依次 strip、lstrip("- ")、去反引号、转小写，保留至少 50 字符。按句统计出现过的不同文本数 n，基线 n≥2 有 9 句，Σ(n−1)=13。例为连续三帧、先看 outcome 和 trigger、不能仅凭变化信号重放。未计 Schema 字段、同义改写和宿主拼接。§4 用语义矩阵补足这项统计，不能靠换同义词验收。

### 1.3 为什么直觉会出错

1. S:32–47 已有决策循环，K:36 已要求先读现有结果。再加一遍口号不能解决 #79 之后的具体分支。要把失败后的动作直接放到拒绝发生的位置。
2. 将规则全移入 Schema 会遇到宿主裁剪。将所有规则留在 Instructions 又会放大部分宿主的重复。按可见性分配主说明，并为高代价错误保留短提醒。
3. 替换 oneOf 仅因当前两个类型互斥才等价。不能将此作为全目录机械替换原则，也不能为了“严格”把 app 的建议字段集改成七个封闭分支。
4. 旧版本的字节目标、旧查询字段和历史输出词汇不能直接照搬。删短全文、强制固定调用序列、要求每步都等稳定，均无法作为任务质量判据。

## 2. 目标与非目标

目标是无 Skill 时可独立完成从开会话到交还的判断，有 Skill 时能用正反案例选择更少且充分的证据。九段说明、十四对描述与 Schema、八种动作、七种 app 操作和 Skill 八节及附段均有去向。每条高风险规则有落点、对应反例和退化路径。

不改变工具集、只读提示、输入输出字段、默认值、错误码、响应投影、权限、调度、引擎、应用与设备行为。排除 invalid_request 原因细化、超时质量摘要、严格截图失败分类、组合等待、自动翻译、自动重试与新别名。不改第三方 SDK、模型路由、宿主配置、评测计分或用户本地 Skill。无真模型 A/B 批次或再次 300 步压力测试要求。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
|---|---|---|---|
| R0 保持现状 | 由调用者自行补足 | 无迁移成本，保留原有定位成本 | 旧引用、加载页和投影裁剪仍需临场处理 |
| A 局部校订 | 保持章序，补 snap、状态读法和 Schema 提示，清理重复 | 变动小，仍需刷新目录及测试 | 跨工具决策散落，Skill 与全局手册继续同步扩张 |
| B 按任务流程重排（选定） | 建决策矩阵，重排四层，按两种加载方式和宿主裁剪验证 | 迁移内容守卫、文档、探针与发布，需逐条核对遗漏 | 过度去重会损失安全提示，靠 §4、§8 的独立覆盖与反例拦截 |

用户已确认 B 和本提案边界。若出现需改变接纳集合或强依赖 Skill 才能交付的情形，退回讨论，不静默扩大范围。

## 4. 判据

### 4.1 四层职责与全局九段去向

每个决策有一个主讲位置。其他层只保留现场必需的短提示或演示不同后果。三层 MCP 合读必须自足，Skill 缺席时仍能正确调用。禁止把“详见 Skill”作为唯一的恢复依据。所有产品正文与示例使用英文，技术键名保持原样。下面的章序是任务分支，不能写成每步都必须调用工具的流水线。

| 目标决策 | Instructions 原段 → 新落点 | 工具描述 / Schema 的职责 | Skill 的增量 |
|---|---|---|---|
| 现在需要什么证据 | S:30–49、91–118 → 开篇先问“已有结果够吗、是否授权、什么能证明完成” | 各描述首句区分相邻工具，Schema 给合法参数 | 用同一任务比较直接行动、补局部和重新观察 |
| 会话与任务归属 | S:50–66、67–90 → 进入、暂停、引用短表 | start/status/app/keepalive 讲模式、续期和窗口，字段明确 O/P | 复用已有任务、借入后交还、用户回来后的恢复 |
| 读树和定位 | S:210–232、119–125 → 在选择输入前读懂 O | inspect 讲命中与来源，observe 讲新鲜度，act 讲自身动作和遮挡 | 从卡片子按钮、截断、弹窗三例决定是否重取 |
| 选择动作及后续证据 | S:126–139、140–176 → 新页面探索、已知条件、静态视觉、瞬态四选 | 两种等待和两种连拍入口保留差异。Schema 负责范围、互斥和层级 | 页面标题提前命中、操作前就存在的词、最终画面与过程对照 |
| 判断执行与恢复 | S:233–241、242–265 → 执行、观察、业务、收尾分开，恢复表紧邻 | act 讲阶段结果。snap 明说三类刷新。status/diagnose 给证据范围 | 输入回读、选中状态、触摸警告、未确认提交案例 |
| 人机协作与结束 | S:177–209、266–275 → 请求帮助、保留窗口、结束 | app/notify/end 保留授权与拒绝后果 | 区分用户需要数值、仍需编辑、还需继续自动化 |

Instructions 保留以下全局信息，避免只有逐个查看全部工具才懂结果。

- 首次进入、现有会话、空虚屏和主屏的区别，租约与 O 输入窗口分离，P 定位操作但不授予输入。完整引用、禁止未声明 null、只发所选操作适用字段。O 认领后单向消费，静态拒绝按证据判断，绝不凭可读性判断可输入。
- 保留紧凑树图例和一份 delta 还原例。root/scroll 几何、@ 与未知、隐含角色/动作及 !、tap_confidence 只对有 tap 的节点生效。updates 替换自有字段，children 是最终列表，空表清空，refs 可复用，rest 及排除项保序。空差异仍按指定 full 读，遇缺失基线才补 full，检查树和结果结束标记。
- 保留一份内联等待完整示例和现行四类 snap 示例（普通节点、严格节点、O 矩形、P 分带），展示 JPEG 像素中心按 crop 分轴缩放、加原点、向下取整、不再旋转。全局只讲一次布局和分镜坐标区别。
- 在结果读法中明确文本与结构化键别名、成功 act 可省略 executed、树和视觉变化各自的限制、警告 ref 属请求 O、等待匹配 ref 属新 O。完整解释通用恢复入口、占位引用替换、未知 P 与已撤权的处理。
- 把 FIFO 共性集中到一处。仅缓存未命中的 find、list、snap、watch 在工作位排队，最多 6 项、每项 45 秒，准入后才读取。拥塞可无 blocking_operation_id。不要由 readOnlyHint 推导排队资格。各工具仍保留采集时机和是否续租的短提醒。

### 4.2 十四工具逐项审查与目标分配

下表按源注册顺序列出描述 D、输入 Schema J 及 [prepareCall](../../../internal/mcp/server.go#L743) 分支行。D/J 位于 S，末列为必保或拟增强的调用决策。未列出的原有参数限制同样受 §4.4 结构对照保护。无需为产生差异改动已清楚的字段。

| 工具 | D / J / 分支 | 审查与描述去向 | Schema 与调用边界 |
|---|---|---|---|
| start | 361 / 368 / 747 | 当前重复展示模式与收尾。聚焦何时复用、何时 start，首树失败但会话存在则用起始 P observe，避免重复启动 | 保留封闭空对象、30 分钟会话、fg=none 正常。can_start=false 先查阻因 |
| status | 377 / 384 / 754 | 分清无参准入、O 输入、P 执行与清理。文本 state=running 与结构化 operation_state=running 并列，phase=queued 不证明已开始设备工作 | 可选完整 O/P。无参不续期，已结束记录和未知 P 均不能证明当前可输入或从未派发 |
| observe | 402 / 407 / 763 | 首句限定重新取实时树，原快照细节用 inspect，仅视觉用 snap。替换旧 ready O，不作为动作后的固定附加步骤 | reference 必填，P 强制 full，full/image 默认 false，wait_ms 为 0–10000 单次延迟，非条件等待 |
| snap | 443 / 450 / 777 | 把“准入时的画面、原位置、严格失败先重新定位”放在一起，明确 target_changed、stale_screen、foreground_changed。重放和 status 无图 | O/P 全屏或分带，节点和矩形仅 O。node 与 region 互斥，strict 只随 node。region 两支详见 §4.4 |
| wait_for | 486 / 495 / 802 | 正在进行才单独等待。讲首帧可能已满足、超时仍读终帧、最多各 20 个引用与总数。不把三帧稳定当页面可用 | reference 与 timeout_s 必填，1–40 秒，stable 至少 2。终验另有最多 35 秒。P 强制 full。无目标且不等稳定则定时取帧 |
| act | 531 / 559 / 811 | 现有 5,086 B 横跨定位、输入、采图、等待与恢复。改为“认领前选证据、分支风险、读结果”，保留下述宿主裁剪后仍需知道的互斥与恢复红线 | ready O 与 operation 必填，八分支，wait_for/image/watch 为顶层同级；内联不含 reference/image，full 在 wait_for 内。详见 §4.3 |
| inspect | 1247 / 1254 / 820 | 先区分已有 O 和实时画面。明确省略 ref **和 target** 才是全树，修清 S:121 的简写歧义。说明 hit 来源、嵌套命中和缩窄查询 | 仅存量 O，ref 与 target 路径互斥，state 依附 target。整树 128 KiB，独立块最多 5 个共 32 KiB，截断查 total；content_unavailable 不能复原旧屏 |
| keepalive | 1281 / 1286 / 829 | 与 status 区分，强调等待用户前按需设置，从现在计算可缩短现有租约，不能延长输入权或复活会话 | O/P，duration_minutes 默认 30、5–120。正常合格读取续至至少 20 分钟，约 15 分钟的 O 窗口另算 |
| end | 1312 / 1321 / 841 | 保留草稿、借入、拒绝与待清理四种后果。已派发动作仍可能生效，待清理按需查 P | O/P，allow_borrowed 默认 false。拒绝后会话仍在，按任务交还。允许移除全部剩余借入任务才可置 true |
| app | 1345 / 1361 / 850 | 3,004 B 中优先露出 kind 与两个 JSON 正例。把用户沟通细节归回全局。查找截断不能断言未安装 | 九属性平面、七 kind，query 保留标量与数组，建议最小发送集不同于实际接纳集合。详见 §4.3 |
| notify | 1462 / 1469 / 860 | 只讲何时需要手机提醒、入队可证明什么。在线优先聊天，待处理不重发，不能把入队当授权 | 仅 text 必填，1–4096，免会话、不续期。禁止要求回复凭据 |
| shell | 1487 / 1494 / 869 | 仅经授权的非 UI 诊断和文件工作，不绕过 app/act，未自动绑定虚屏。执行与退出码、超时、截断分开 | reference、command 必填，root 默认 false，timeout_s 默认 60、1–900。无新 O，若界面可能改变则刷新 |
| diagnose | 1532 / 1537 / 884 | 重复故障或排队才升级诊断。与 status 单次核验区分，schedule 至多 8 项，检查 coverage、truncated | 可选 O/P，只有当前会话显式引用续期。record_unavailable 回查 status，缺记录不推断未执行 |
| watch | 1555 / 1562 / 787 | 区分未来过程、动作起始和最终静帧。仅准入后采样，无树，不补过去，核对帧号、偏移和丢帧 | O/P，fps 0.5、1、2，默认 1；frames 2–12，默认 6。跨度 (frames−1)/fps，重放和 status 不补图 |

### 4.3 动作、应用和共用查询的高风险边界

**act。** 工具描述必须在嵌套 Schema 提示不可见时仍能避免以下误用。详细类型和取值由各分支给出。

| 分支（S 行） | 决策与最低提示 |
|---|---|
| tap 578、long_press 655 | target 选 ref 或 x/y。bubble 只给 ref，默认可提升，不用坐标穿透 blocking_refs、no_safe_point 或 no_safe_trajectory。declared/inferred 也要检查结果 |
| text 732–817 | text 必填，可置空。默认只写，submit_ref 必须显式 auto_submit=true，省略用一次 ENTER，指定按钮失败不降级到 ENTER。先判写、交两阶段再考虑缺失的授权提交。禁止成功后再提交 |
| swipe 826、scroll 893 | 前者 from/to 指定手指路径，50–2000 ms 默认 300。后者 container 和揭示内容方向，amount 默认 page，边缘项目与 effect 共同判断，缺失 effect 代表未知 |
| key 974–1080 | 保持 59 键和一至四个互异修饰键。普通按键省略 modifiers，HOME/APP_SWITCH 禁修饰，二者与 META 快捷键限主屏 |
| double_tap 1086、pinch 1124 | 仅屏幕坐标，pinch 用中点、expand/contract 和默认 normal。App 的缩放效果看视觉证据 |
| 动作后证据 1175–1243 | 已知目标才附 wait_for，确认执行后开始，默认 5 秒，空对象是延迟。watch 与 wait_for 或 image=true 互斥，image=false 可与 watch 共存。watch 从动作确认开始，独立调用不能补过去 |

**app。** 保留 [docs/mcp.md:76](../../../docs/mcp.md#L76) 的有意宽形状和 [discovery_test.go:173–203](../../../internal/mcp/discovery_test.go#L173) 的接纳差异。描述中把签名简写与 JSON 正例分开。首个正例应能原样送入解码器，如 `{"kind":"find","query":["Mail","com.example.mail"]}`，再给 `{"kind":"open","reference":"O1","target":{"app":"com.example.mail"}}`。示例里的 O 和包需替换。

- find 免会话、无引用、不续期，空标量与空白项数组的规则不同。1–16 项 OR，保留空格、目录顺序和包去重，截断只代表前缀。list 用 ready O 或活动 P，scope 默认 session，可选 primary，顶层 app 仅用于过滤。
- open 用 target.app，可能复用或借入，尊重 open_refused_primary_foreground。claim 与 handoff 选唯一任务，优先 task_id，认领后即 borrowed，restore_foreground 仅尽力。close 可匹配多个窗口，核对逐任务结果。kill 即使按任务选取也停整包，全部活任务须归属本显示且 owned。allow_borrowed、allow_stop_playback 各自按明确授权使用。
- 后五种变更用 ready O，认领后消费，先查执行再恢复观察。主屏仅 find/list/open。服务对已声明但不生效的字段仍有类型检查，不能写成一律拒绝或一律忽略，尤其是非 find 的数组 query。

**共用查询。** 保留 S:289–354 单源拼接。inspect、独立与内联等待均在同一 compact 对象上应用非空 target，text/role/action 至少一项，match 依赖 text。匹配逐段检查公开标签、值和提示，支持提升文字，不搜索资源名、隐藏文字或截断后缀。默认 contains，exact 为完整段，两者忽略大小写。regex 为默认不区分大小写的非锚定 RE2，保留空匹配等禁用规则。state 非空且依赖 target，value 精确、区分空格和大小写，未知与 false 分开。until 仅随目标，unique 先计对象再判状态，absent 要求树可读、无匹配也无未决候选。独立与内联的时间预算、引用、图像放置分别说明，不能机械复用整个根 Schema。

### 4.4 Schema 变化白名单和维护规则

1. 14 根对象封闭，按 S:356 起的源注册顺序和 §4.2 工具行核对。只读提示仅 status、snap、inspect、diagnose、watch。SDK 返回按名对齐，不能拿网络排序覆盖源顺序。仍禁数组型 type、const、隐藏实现术语及非英文产品正文。不把中文实测词带入英文示例。
2. **唯一拟改变的结构**为 `snap.properties.region.oneOf → anyOf`。预设是 string，矩形是 array，不存在两支同时满足的实例。保留枚举、四个整数、minItems=maxItems=4、原分支顺序和其余约束。描述显式写三个预设、四个整数、半开边界、O/P 区别及节点互斥。若将来分支可能相交，重新评估。其余 13 项递归去除 description 后完全相同，snap 对该路径归一后亦相同，属性名恰为 description 时不得删除业务属性。
3. app.query 的 anyOf 仍是 app 内唯一条件例外，act.operation.anyOf、引用/坐标分支、两个等待入口的现有差异均保留。不统一默认值，不将条件默认写成无条件自动填充。ToolParams 会丢失的数量、依赖、互斥、唯一性规则要在字段旁明确，act 还须在 D 层保留短提醒。
4. 审查后续每条新规则时，先指定主讲位置、触发它的用户决策、缺失会造成的错误、宿主可能裁剪的位置及一个反例。安全、不可逆、宿主丢失和不同入口默认值可重复提醒。相同解释或长例只保留一处。以 §4 表作本次迁移清单，正式分工沉淀在 docs/mcp.md 与相关测试注释，不能让运行时读取提案。

## 5. 算法

本节是指引的决策顺序与维护方法，不增设引擎状态机。每一步可以直接利用已有证据，缺少何种证据才调用对应工具。

```text
先确定目标、授权、完成证据及结束时仍需保留的窗口
若已完成 → 交还或收尾，不为补过程图重做动作
若会话不明 → status；需要且允许新会话才 start
若前台或任务不符 → 确认模式、归属、弹窗，选择 app 路径
若现有证据足够 → 直接行动或结束
若只缺当前 O 的局部信息 → inspect
若缺实时状态 → 页面在变化则等信号，否则 observe
若只缺视觉证据 → 按所需时点选 snap 或 watch
动作前 → 核对当前 ready O、目标、授权及是否要提交
       → 未知结果用普通 act，已知条件可内联等待，需要起始时序才附 watch
动作后 → 分开读取执行、观察、等待与用户目标，按最新证据分支
```

**时间线。** 请求 O → 认领或静态拒绝 → 执行证据 → 可选的等待或连拍 → 返回观察及独立结果 → 核对目标。静态拒绝不认领，认领后不归还。等待超时或图片失败不改写主动作。只读截图失败本身不发布 O，不能把“未消费”当“目标仍可靠”。若用户停止或会话撤权，停止旧输入，不等刷盘或清理，不声称撤回已派发命令。

### 5.1 Skill 八节重排与场景

保留 YAML 触发词、独立可选交付和 14 工具可检索覆盖。首屏提供三问和简短恢复表。后文按任务分支展开，英文示例使用合成内容，不包含本次真实账户、画面、原始树、中文标签或私有请求。

| 原位置 | 新任务场景与取舍 |
|---|---|
| K:8–19 | 用户只要答案、要继续编辑、要借用主屏窗口三种目标决定结束条件。已知包可直接 open，不确定才 find。示例用真实 kind 字段，解释 app(find) 只是简写 |
| K:20–33 与 174 起 | 合并遮挡、坐标和目标恢复。卡片与子按钮、置信度、警告引用和阻挡并列。用跨 full 回跳展示为什么不能叠加 delta，缺基线才重取 |
| K:34–70 | 从“同一份 O 看局部”与“新鲜画面”对照进入，保留 inspect(ref/target)、局部裁剪映射、连拍时间线。加入严格截图拒绝后先重新定位的反例 |
| K:71–113 | 从标题提前出现转向结果项、空结果或页面独有按钮。用英文地区拼写备选演示 RE2，例如 `^Colou?r$`。动态标题用实际期号。无固定条件才考虑稳定或定时 |
| K:114–136 | 同一字段分写草稿、允许搜索、后果重大提交三条路。展示 suspected_decorated_prefix、length_changed、text_focus_conflict、text_readback_unavailable 与 focus_unconfirmed 的不同后果。保留 write-only 警告与自动提交 partial 对照 |
| K:137–146 | 通用恢复表前置。反复失败才看 schedule、coverage。设备 UI 工作不转 shell。给出可执行的下一步与何时停止重试 |
| K:147–160 | 用户需决策与需亲自操作分开。按所在渠道提醒一次，必要时续租。虚屏先确认 handoff，不能观察主屏进展，得到证据后才按需 claim；主屏直接交互后刷新 |
| K:161–173 | 已完成的 owned 查询窗口可结束。编辑中的 owned 和借入窗口分别保护。对照 end_refused_borrowed 与已撤权 cleanup pending，明确重试参数不授予权限 |

### 5.2 首屏恢复表的行为判据

| 已知事实 | 应采取的下一步 | 禁止从中推出 |
|---|---|---|
| snap 返回 target_changed 或 stale_screen | 重取实时观察，复核显示、位置和对象，再选新 ref | 旧 O 仍 ready 就沿用原计划，或降级为非严格截图证明身份 |
| foreground_changed | 若错误已附新 O 先读它，否则获取当前树，辨认任务、窗口和提示 | 跨任务查找相似控件并自动重放 |
| not_executed | 查有无新 O、是否已认领及 recovery，纠正原因 | 所有拒绝都保留旧输入权 |
| executed 但观察、图像或连拍失败 | 只恢复缺失证据。已错过瞬间如实说明 | 为补图重复动作 |
| partial 或 uncertain | 已知未提交且授权仍在才补缺失一步。提交不明先查 P 和当前回执，无法确认且有重复风险时停下 | 草稿仍在或未找到回执即证明从未提交 |
| 读回警告 | 不删前缀、不重写。搜索核清完整可见内容和目的地，缺图可用新 O 严格截图。重要提交需独立证据 | 将提示态前缀视为一定无效，或凭长度改写 |
| timeout、匹配为空或树未变 | 读终帧、弹窗、匹配对象和未知数。若仍在加载，单独等新信号。若所需证据齐全则继续 | 超时等于动作失败、没有 unknown 就代表业务成立 |
| 取消、控制权失效、借入拒绝、清理未确认 | 分别按返回的会话事实与 recovery 处理，撤权后停止派发。借入拒绝仍可交还。清理仅在需要时查 P | 取消等于物理撤回、可新开等于旧清理完成 |

等待证据排序为明确业务状态、新页独有可操作对象、实际结果或空态、已观察到的加载提示消失、整体稳定、纯延迟。按任务选择，禁止把顺序变成逐项等待。状态未命中时核对目标与 hit 的层级、未知候选、视觉样式和业务内容。对两个同时要求的条件，优先等较晚信号并在同一 O 核对两项，不引入 all/any。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 拟改动 |
|---|---|
| [schema.go](../../../internal/mcp/schema.go) | 保留单份 callerGuide、toolCatalog 和 queryProperties/waitProperties/waitDependencies。按 §4 迁移正文和字段提示，只在 snap.region 替换联合关键字 |
| [SKILL.md](../../../skills/mobile-use/SKILL.md) | 按 §5 重排英文任务手册，保留触发元数据、案例、恢复表与交还场景 |
| [schema_test.go](../../../internal/mcp/schema_test.go):25–127、270–415，[skill_test.go](../../../internal/mcp/skill_test.go):15–106，[catalog_test.go](../../../internal/mcp/catalog_test.go) | 将旧整句定位断言逐条映射到新主讲位置和必要短提醒。保留负例、示例解码、禁词和摘要，不能仅更新哈希或改成全目录任意命中 |
| [discovery_test.go](../../../internal/mcp/discovery_test.go)、[schema_slimming_test.go](../../../internal/mcp/schema_slimming_test.go)、[result_parity_test.go](../../../internal/mcp/result_parity_test.go#L700) | 覆盖结构白名单、内容与发布指纹、snap 双支及现有 shape/admit 差异。同步检查 app、snap、act_wait、act_watch、排队投影相关测试 |
| [探针 checks.go](../../../scripts/mcp-probe/checks.go#L542)、[catalog.go](../../../scripts/mcp-probe/catalog.go#L154)、相应 catalog_test.go 和 probe_test.go | 现有 snap 分支检查根字段。补 region 类型、枚举、项数、整型和说明的受控检查及反向破坏例；保留 app 例外、八动作与键约束、双入口逐字比对 |
| [eval/tests](../../../eval/tests) | 用既有 fixture 导出和锁定 ToolParams 复查投影，补有无 Skill 的离线投递断言。只动测试，不改生产评测适配、场景标准、模型或依赖 |
| [release/versions.json](../../../release/versions.json)、[生成脚本](../../../scripts/generate-version.ps1):8–16、§6.5 文档 | 只手改版本源，脚本生成 Go/Java/XML。按真实新目录生成指纹并核对两份清单 |

### 6.2 配置与取值

不增加运行开关、环境依赖或默认参数。基线为 0.95.0 / 70 / 101。拟按下一次独立功能发布取 0.96.0 / 70 / 102，数字为待本提案确认的发布安排，当前未改版本。若被其他发布占用，实施前重新核定基线和发行编号。保持正文英文、无 BOM，Skill 按 LF 归一后比较，示例按实际入口解码。内容摘要只在人工核对差异后更新。

### 6.3 日志与可观测性

不加运行日志、响应键、诊断字段或上报。验证只记版本、目录指纹、摘要、计数、批准的枚举、测试结论和差异路径。重复度及字节统计见 §1.2，前后用同一程序、相同 SDK 和序列化口径。另列每条必要重复的理由与移除或迁移去向。测试失败不打印线上正文、树、图片、输入、命令载荷、令牌或原始响应。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
|---|---|
| engine 独占权威、O/P、STOP、条件提交、工作位与 FIFO | 只解释已有行为，不在 Skill、MCP、探针增加执行权、提交策略、轮询器或重试器 |
| 严格 JSON、三态、省略与只读语义 | 不改解码、delta、查询、空值与提示。宿主丢约束不改变服务接纳 |
| 事实分层、借用和恢复 | 执行、观察、实际效果、终态与物理清理分别判读。文字不授予额外输入或删除权限 |
| 日志、消息、发布与资料边界 | 只用合成示例，通知只证明入队。无用户正文或私有测试资料进入仓库。保持签名、私有数据、单一版本源与清单链 |

### 6.5 契约与文档影响

以 [docs/mcp.md](../../../docs/mcp.md):36–43、76、101–102、163 和 [docs/integration.md](../../../docs/integration.md):79–83 同步分层、等价写法、读法和刷新边界。保持现有全局四种截图示例及图像映射承诺。目录指纹变化不等于 HTTP 契约变化。同步 [release.md](../../../docs/release.md):34–42、[architecture.md](../../../docs/architecture.md):410、[benchmark.md](../../../docs/benchmark.md):5、[control-protocol.md](../../../docs/control-protocol.md):40、[interface.md](../../../docs/interface.md):642、[runbook.md](../../../docs/runbook.md):58 的发行、示例与相关指纹。核查其它受影响引用，只改涉及内容。正式文档不得写测试过程、提案或结论进度。

## 7. 预期效果与能力边界

### 7.1 能治什么

让模型在相应工具旁看到可执行的恢复选择，使正常调用可以复用已有观察，避免把错误、警告和超时混成一次失败。补齐已测投影中 region 的可见类型。为后续新增能力建立明确的主讲位置、必要重复理由与可重放的审查方法。

### 7.2 不能治什么

| 现象 | 原因 |
|---|---|
| 模型仍然写错参数、跳过刷新或重复提交 | 指引不具有引擎强制力，宿主也可能裁剪、重排或使用缓存 |
| 无法从 target_changed 得知具体失败分支，无法从文本得知等待连续帧数 | 本项不变更错误体或质量投影 |
| 弹窗、列表刷新、文字本地化、节点缺失、输入前缀 | 由页面及观测证据决定。手册只提供核对路径，不保证匹配 |
| 所有宿主都保留 Schema 或模型一定更省 token | 本次仅检查特定投影。序列化字节、宿主可见内容、实际推理计费是不同指标 |
| 自动提高任务成功率、降低延迟或证明取消已撤回命令 | 无行为对照数据，不改执行路径和已派发事实 |

### 7.3 成本

不增加业务调用中的设备读取、等待、日志或强制额外调用。发现和 Skill 装载成本随正文变化，验收记录实数，不承诺固定降幅。主要成本是四层英文改写、旧断言迁移、离线投影、文档审计与同源发布。少量安全提醒有意跨层保留。

## 8. 验证计划

以下是确认后的验收计划。§1.2 的旧基线检查不算新方案验证。

### 8.1 单元测试

| 用例 | 期望 |
|---|---|
| 目录与双入口 | TestDiscoveryContent、TestDiscoveryCatalogStyleGuards、TestServerInstructionsDiscovery、TestServerInstructionsCompatibilityInitialize、TestDiscoveryFootprint 及目录指纹测试。14 个名称、源顺序、5 个只读注解、单份英文指引、SDK 按名等价。公布四层前后体积、重复句数和必要重复清单，数字不作门槛 |
| 结构等价与反向对照 | 从固定基线对 14 份 Schema 递归去说明，只归一 snap.region 的联合键再逐项比对。新结构摘要另行锁定。恢复旧 oneOf 必须使 ToolParams 双支可见性测试失败。删任一预设、改为 number、放宽数组长度或改别处结构应被结构或探针反例拦截 |
| 请求形状与实际解码 | 扩展 TestPublishedSchemas。14 项每项至少一合法、一非法。snap 覆盖 O 矩形、P 分带、节点、P 矩形、node+region、孤立 strict=false、3/5 项、非整数。形状通过但 DecodeSnap 拒绝的要单列，屏幕内界限由已有运行时校验。app 七 kind、错误 action、query 数组与标量边界按现有接纳。act 八分支、submit_ref、修饰键、内联与独立预算差异、互斥组合均有正反例 |
| 共用查询与结果 | 三入口比较 target/state 子结构与语义，两种等待对照 until/stable、空对象延迟和图像位置。保留错误正则、未知与 false、unique 先计数、超时仍可能 met、空 delta 的引用归属。排队样本同时核对结构化 operation_state 与 v4 state，不改投影 |
| 发现自足与 Skill | 逐条核对 §4–5，有无 Skill 各检查一遍。无 Skill 只检查 MCP 三层，涉及安全的禁止推论均有依据。保留 YAML、14 工具、禁词、摘要、至少 2 个 inspect 和 4 个独立等待有效示例、act 内联等待带图及连拍示例。新增 app/snap 示例逐个送对应 prepareCall，不把所有 JSON 围栏硬当 act。移除 snap 的刷新动作、把 pending 改写为送达或遗漏提交互斥，守卫应失败 |
| 宿主投影与离线投递 | 通过 eval/fixture -export、ToolParams 与已有内存 MCP/mockllm 路径，在开关 Skill 两种输入下核对相同 14 工具、相同 Instructions、Skill 按开关出现、八动作、九 app 属性、snap 双支。列出丢失关键字及文字替代。预设调用只验投递，不给模型行为打分 |
| 探针 | 源目录、线上目录、两份 manifest、指纹和独立 Instructions 比对。保留 stale 说明、隐藏词、app 例外越界、Schema 方言、条件与键分支反例，新增 snap 结构反例。不得用仅更新期望摘要代替语义测试 |

**场景审查。** 以 §1.1 十行和 §5.2 八行为核对表，另加未实测的续租、通知、诊断、shell 以及借入与自有草稿交还。每行记录“已有证据、可接受下一步、禁止推论、MCP 主落点、Skill 增量”。全部风险都有可定位依据，允许多条安全路径。对照删除一处必要短提示，确认局部断言能发现缺口。避免把字符串命中当成理解能力证明。

主代理执行定向 Go 测试、现有 eval 离线投递测试及新增投影用例。代码和文档收敛后由主代理集中执行 `pwsh -NoProfile -File scripts/test-nonengine.ps1` 与 `pwsh -NoProfile -File scripts/test-engine.ps1` 各一轮，核对退出码和分组覆盖。失败先定位，不反复重跑碰结果。

### 8.2 实机/系统级

仅涉及发现、宿主投影和英文指引，选 OnePlus 虚拟屏。以下由主代理亲自执行，不操作旧仓库。按 [发布说明](../../../docs/release.md) 和 [工程约束](../../../AGENTS.md) 核验。

**接入前提。** 安装前核对 OnePlus 目标序列。按[运行手册](../../../docs/runbook.md#L52)为该机建立或复用主机到手机的转发，设备服务 `18881 → 18880`，HTTP MCP `18883 → 18882`。安装后、首次 HTTP 请求前及启动新探针前复核 `adb forward --list` 中的设备归属。已有转发不符时先查明，不能直接当成有效路径。仅用 MOBILE_USE_TEST_TOKEN_ONEPLUS，Windows 用户级优先、为空时读同名进程变量。临时配置在仓库外，用后删除，密钥不进参数、输出、日志或记录。目标不明、变量缺失或核对后仍 401 时按规则停下。

1. 从同一干净实现提交执行 `scripts/build-release.ps1` 与 `scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`，核对源码、版本、工具指纹、APK 大小及 SHA-256、签名和载荷。核实目标与签名一致后仅以清单中的单个 control.apk 同签名覆盖安装，保留 App 私有数据和内置 HTTP MCP。启动控制 App，复核转发后确认 /health、契约和 status。不得卸载、清库、绕过清单或强制重配对。
2. 同一提交执行 `scripts/build-host-tools.ps1` 构建替换 Windows `build/mcp-probe.exe`，执行 `scripts/build-host-tools.ps1 -VerifyOnly`，两端清单身份相同、磁盘产物核验成功后才用新探针。
3. 新独立进程以 `-transport http-remote -config <仓库外临时配置路径> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both` 运行。核对双入口与支持版本、14 工具和 Schema、指纹、查询、观察、截图、等待和会话结束。以 [checks.go:88–180](../../../scripts/mcp-probe/checks.go#L88) 的实际检查项为准，跳过或无法准入不能记通过。
4. 补一个真实调用闭环，使用同一转发上的独立 MCP 客户端读取新目录，避免依赖宿主缓存。status → start 确认虚屏 → app.find 数组查询 → open 可用的自有普通测试窗口 → inspect 定位一个可安全导航的控件 → act 内联等待已知目标 → 读新 O，分别 snap 分带与屏内四整数矩形，核对返回 crop 和屏幕映射 → 需要时单独等待而不重放 → 核对任务归属、交还必要窗口、end，按需查 P。坐标、目标和引用现场获取。至少一条有实际命中和页面证据的动作路径、两种 region 均成功，未取得证据则记录缺口。无需为了文字改写安装附加测试 APK、模拟发送或执行破坏性操作。
5. 分开记录磁盘替换、独立进程验收、依赖方切换。用户负责依赖 Agent 的配置、重连、目录刷新和本地 Skill 副本更新。未重连不能宣称已切换。清单、签名或发现内容不符时停止对应交付，保留事实并按正式回退边界处理。

### 8.3 记录

实现后写 `maintenance/verification/workflow-first-mcp-guidance.md`，注明是否涉及实机、实现提交、主机和设备环境、脱敏命令、各口径统计、场景对照、反例、投影缺失、版本和清单一致性、实机证据及未执行项和原因。分别标注已实现、已单测、已实测。审阅意见及采纳或不采纳理由在 §11.2 或验证记录留痕。

**草案审阅处置。** 首审三项均采纳。按运行手册和控制 App 的端口常量修正设备服务目标端口，将接入核对移至步骤前以消除顺序歧义，正则示例采用等价可选字符写法以避免表格分列。归档时将理由转入 §11.2 或验证记录。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
|---|---|
| 用户已确认 | 路线 B 与四层全覆盖、测试与探针联动、前后对比、保持业务与协议边界。当前只起草和审阅 |
| 提案内建议，随整案复核 | 唯一等价结构改写为 snap.region 的 anyOf。英文原文由实施阶段按矩阵编写，保留必要安全重复，体积仅报告。拟发布号见 §6.2，验收采用 OnePlus、离线投影和独立探针 |
| 明确分离 | 参数诊断、超时质量信息、严格截图错误分类、组合等待和引擎修改均在范围外。提案审阅与正式文档审计分开 |

### 9.2 未决

用户在实施前确认整案，包括 §4.4 的等价改写和 §6.2 的发布安排。无其它需要单独拍板的选项。没有确认不进入实施。若新增证据改变范围、判据或契约，修订后重新送审、确认。

## 10. 实施顺序

1. 当前仅完成取证、起草和独立只读提案审阅。说明意见取舍，重大修订复检，待用户明确确认。
2. 确认后重新核对 HEAD、版本与两端投影，冻结旧目录、场景与去描述结构基线。先验证有意破坏可被发现。不得将本机 .state 变成实施依赖。
3. 按 §4–5 改写全局与十四对条目，按场景重组 Skill。可并行核对不同层，但按共用名词、默认值、禁用推论统一复核。同步测试、探针和投影检查。运行定向及反向对照。
4. 单一版本源更新并运行 `scripts/generate-version.ps1`，以 `go run ./scripts/toolcatalog` 核对指纹，同步正式文档。主代理集中运行两份全量脚本。提交前由另一独立只读文档审计 subagent 按 AGENTS.md 第 15 条审核变更的 docs，修正复检 clean 后提交实现，注明审计结论。此时提案状态仍为“提案，未实现”。
5. 按 §8.2 由主代理从同一干净提交构建核验手机单 APK、核对设备与转发后保留数据覆盖安装，构建替换并核验 Windows 探针，经归属已核对的双端口转发独立验证手机 HTTP MCP 和最小实机闭环。依赖方配置和重连归用户。
6. 先有实现提交，再单独归档。移入 implemented、改写相对链接，头部写实现 hash，补 §11.1 和 §11.2、验证记录、审阅意见取舍及缺口。仅实测结论变化时更新维护状态。未执行项目写明理由。

## 11. 实现结果

### 11.1 已落地

| 条目 | 交付位置与结果 |
| --- | --- |
| §4.1、§5 决策顺序 | [schema.go](../../../internal/mcp/schema.go) 的 callerGuide 将旧九段合入七个一级主题。先读已有证据和授权，按显示与任务定位，再选动作后证据，分开判断结果、恢复和交还。ServerInstructions 仍为单源。 |
| §4.2–4.4 发现与结构 | toolCatalog 重排 14 项描述和字段提示，queryProperties、waitProperties、waitDependencies 共用。只把互斥的 snap.region 两支改用 anyOf，未改业务解码和结果。 |
| §5.1–5.2 可选手册 | [Skill](../../../skills/mobile-use/SKILL.md) 保留 YAML 与 14 工具，三问、八行恢复表、八节任务案例。[skill_test.go](../../../internal/mcp/skill_test.go) 的 skillOmissions、checkSkillExamples 核对落点与 19 个完整请求。 |
| §6、§8.1 双基线与反例 | [schema_test.go](../../../internal/mcp/schema_test.go) 的 TestDescriptionCounterexamples、TestAppDescriptionExamples 和分层守卫，[discovery_test.go](../../../internal/mcp/discovery_test.go) 的 TestPublishedSchemas、TestWaitEntrySchemas、TestQueuedStatusDiscoveryAliases，[结构对照](../../../internal/mcp/schema_slimming_test.go) 的 matchesWorkflowSchema 及 [目录指纹](../../../internal/mcp/result_parity_test.go) 同步。 |
| §8.1 投影和探针 | [离线投递](../../../eval/tests/test_discovery_projection.py) 比较开关 Skill 的模型输入、逐路径缺键与字段提示。[checkSnapRegionSchema](../../../scripts/mcp-probe/catalog.go) 由 checkSchemas 调用，核对结构、裁剪提示和破坏例。 |
| §6.5、§8.2 发布 | [发现分工](../../../docs/mcp.md)、[接入](../../../docs/integration.md)、[版本源](../../../release/versions.json)及相关正式说明同步。实现提交 `9b633a85024525007d5cebe4bb68015eecc12e26` 构建 0.96.0 / 70 / 102 双清单，OnePlus 单包保数据覆盖、Windows 探针替换及独立手机 MCP 两条路径通过。 |

### 11.2 与提案不同或未执行

| 事项 | 处理与理由 |
| --- | --- |
| 草案审阅 | 三项均采纳。按控制 App 监听常量改正设备服务端口；前移设备与转发归属核对以防误发认证；正则例用可选字符避免 Markdown 表格分列。原提案中的讨论、基线与待确认文字均为当时记录，用户随后明确要求直接实施并发布。 |
| §8.1、§10 全量与正式文档审核 | 用户在实施时明确指定略过两者，仅做定向测试。未跑全量脚本，未委派文档审计，不宣称审计 clean。同步正式说明并自行核对版本与指纹。 |
| §8.2 服务转发 | 主机 18881 已指向同机 1888。为了保留既有映射，沿用上一版 tcp:0 方式，核验 59815 → 18880 与 18883 → 18882。设备端口与验收条件不变。 |
| 复用已有检查 | [catalog_test.go](../../../internal/mcp/catalog_test.go) 的指引与退役词断言保持有效，沿用原测试。新增落点检查集中在 schema_test.go。未改评测生产适配或计分。 |
| 交付边界 | 内联等待一次达成，未追加独立等待，独立入口由 smoke 覆盖。没有借入窗口，无需交还。无真实模型 A/B 或压力复跑。外部宿主配置、重连和本地 Skill 更新由用户负责。 |

## 附：本提案不改变的事项

- 引擎唯一执行权威、严格接入、O/P 单向消费、恢复屏障与 STOP。
- 现行 14 工具、输出格式、身份重验、查询匹配、等待时序、图像与连拍算法。
- 签名、私有数据、消息与日志边界，依赖方自行刷新和重连的分工。
