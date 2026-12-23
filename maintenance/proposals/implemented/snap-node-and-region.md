# 提案：为 `snap` 增加节点截图、自由矩形和纵向分区

状态：已实现（实现提交 `fb5a6c1804740e2d02829566fb96d5f8df2120d7`，`2026-12-24`）。
实现与验证记录：[snap-node-and-region.md](../../verification/snap-node-and-region.md)。

§0–§10 保留提案基线时的判断与验证计划。用户随后确认实施并指定由主代理自查，实际结果见 §11。

基线提交：`d638e6cea167ec2cf962d136a5fbec1690f2b55e`（分支 `master`，`2026-12-23`）。
适用范围：手机 `POST /api/snap`、Go `Client.Snap`、手机 HTTP MCP `snap` 的单帧只读截图。实机验证涉及 Android 探针 App 和 Windows 独立探针。
影响范围：`internal/{protocol,httpapi,engine,observation,imaging,client,mcp}`、`cmd/device-service`、`scripts/mcp-probe`、`android-control/test-target`、`skills/mobile-use/SKILL.md`、版本源与生成文件、相关测试和正式文档。文件分工见 §6.1。
契约（`/api/*` 字段与 `contract_version`）：改变。`snap` 请求增可选 `node`、`region`、`strict`，局部成功响应增必带的 `image.crop`。共同契约按基线由 `62` 升至 `63`，更新工具目录指纹，保留 14 个工具和 `result v4`。

本文引用的函数名、行号、常量与默认值均以该基线提交为准。实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点为 `internal/engine/{snap,capture,act_revalidation_policy}.go`、`internal/observation/read.go`、`internal/imaging/imaging.go`、`internal/mcp/{schema,server,result_text}.go`、`scripts/mcp-probe` 及 `release/versions.json`）。

---

## 0. 摘要

调用方可以直接用精简树上的 `ref` 查看一张卡片，也可以在没有合适节点时选定屏幕矩形或上、中、下分区。
引擎从当前原始帧先裁剪，再等比缩小并编码一次。全屏调用和输出保持原样，局部调用用 `crop` 交代原屏位置。
节点默认按原观察的位置取图。显式 `strict=true` 时先采一次实时树，确认身份和位置，无法确认就不交图。
所有模式都只读，不消费或发布观察，不追踪移动目标，不缓存旧帧，不增加工具。

## 1. 问题

### 1.1 现象与代价

**分诊为取舍类需求。** [现行接口](../../../docs/interface.md#L215)只接受 `reference`。它满足整屏单图契约，但调用方无法让服务端在缩放前选区。在完整树里查到矩形后，调用方仍需另取图片。若先拿全屏 JPEG 再裁，第一次缩小时丢失的像素无法恢复。

以 `1080×2400` 屏幕为例，按[现行尺寸算法](../../../internal/imaging/imaging.go#L179)推算，全屏输出 `461×1024`，宽 `48px` 的图标只剩约 `20px`。原屏上 `800×300` 的卡片直接裁剪可保留 `800×300`，同一图标仍宽 `48px`。这是尺寸推演，不代表实机识别率或延迟。

另一个代价是选错目标。获取工作位时列表可能已刷新。同一位置、相同卡片布局，可以先后显示两件商品。看该位置的实时画面和核对指定商品需要不同的失败行为。

### 1.2 证据链

| 路径 | 基线事实与改动理由 |
| --- | --- |
| HTTP 与 SDK 请求 | [HTTP 入口](../../../internal/httpapi/server.go#L460)限 `8 KiB`，先[严格解码](../../../internal/protocol/requests.go#L987)再接入图片交付。当前 [SDK 编码器](../../../internal/protocol/encode.go#L166)只写 `reference`。只改引擎会在接入层拒绝新字段。 |
| MCP 请求 | [目录](../../../internal/mcp/schema.go#L372)只声明 `reference`。[适配器](../../../internal/mcp/server.go#L780)解码后又按 `Reference` 重建请求。若漏改转发，合法选区会退化成全屏。 |
| 引用、排队与抓帧 | [O/P 解析](../../../internal/engine/observe.go#L148)校验原会话和归属。[排队](../../../internal/engine/snap.go#L118)时固定显示身份，取位后更新几何。[抓帧](../../../internal/engine/snap.go#L171)先按探测对齐，再读图、复探、编码、复探并[条件提交](../../../internal/engine/snap.go#L218)。对齐后的几何不能直接套用旧 O 坐标。 |
| 节点与折叠 | [完整矩形](../../../internal/observation/build.go#L551)已裁屏。[精简投影](../../../internal/observation/read.go#L151)会删叶、扁平化、提升文字并[保留父 ref](../../../internal/observation/read.go#L216)。[卡片用例](../../../internal/observation/read_purification_test.go#L75)把图片和文字收为一个带中心点的按钮。[inspect](../../../internal/engine/inspect.go#L140)按同一 ref 查完整树。 |
| 历史与预算 | [选用历史基线](../../../internal/engine/capture.go#L630)可能改变最终采用的投影和编号。[发布](../../../internal/engine/capture.go#L723)保存选中的完整投影及 compact。[内部成本](../../../internal/observation/read.go#L881)按确定性序列化大小核算。派生数据必须随正确的候选一起选择和释放。 |
| 身份重验 | [双向唯一匹配](../../../internal/engine/act_revalidation_policy.go#L955)可能只确认容器。[原位换商品用例](../../../internal/engine/act_point_owner_fallback_test.go#L465)表明内容替换时容器仍能唯一匹配。[唯一资源例外](../../../internal/engine/act_point_owner_fallback_test.go#L507)也可能放过换内容。 |
| 数字与动作状态 | [结构比较](../../../internal/engine/act_revalidation_policy.go#L243)会提前比较文字、点击、勾选和启用状态。[现有数字规则](../../../internal/engine/act_revalidation_policy.go#L1402)会忽略部分裸数字，并将[连续数字](../../../internal/engine/act_revalidation_policy.go#L1416)换成 `#`。仅在匹配后追加一次检查，无法挽回被前置比较排除的候选。 |
| 编码与失败 | [单帧编码](../../../internal/imaging/imaging.go#L106)先验证源图与显示等大，按整图计算输出尺寸。[源图表示](../../../internal/imaging/imaging.go#L254)已有行跨度。[引擎](../../../internal/engine/capture.go#L1515)区分来源无效、编码失败与超限，`snap` 另将[几何冲突](../../../internal/engine/snap.go#L194)归为 `stale_screen`。 |
| 消费端 | [图片解码](../../../internal/protocol/decode_response.go#L217)与[顶层图片校验](../../../internal/client/client.go#L715)没有选区。[文本投影](../../../internal/mcp/result_text.go#L916)将未知字段交给 JSON 兜底。[探针的图片行解析](../../../scripts/mcp-probe/result_v4.go#L916)限制字段顺序，[图片校验](../../../scripts/mcp-probe/result.go#L820)按整屏计算预期尺寸。 |

### 1.3 为什么直觉会出错

- 精简后的中心点无法还原四边。同一个 `n20` 既可能出现在 compact，也可能出现在 detailed。根据上一次是否调用过 `inspect` 决定截图范围，会让同一请求依赖历史调用顺序。
- 无条件并入全部后代会让一张误报为全屏的装饰图吞掉局部选区。固定留白还会把相邻行带入本来贴边的按钮。
- `["订单号","12345"]` 与 `["订单号","67890"]` 去掉裸数字后都只剩“订单号”。相反，稳定商品名 `iPhone 15 Pro` 本身就含数字。仅比较无数字的文字无法区分这两类情况。
- `screen` 描述整屏，JPEG 描述交付图。只回两组尺寸缺少选区原点，无法把图中的点可靠地映射回原屏。

## 2. 目标与非目标

| 目标 | 验收边界 |
| --- | --- |
| 直接使用调用方已有的信息 | 有 ref 就能截图，无须先 `inspect`。被动文本、图片、画布和禁用控件只要有有效矩形，也可按位置读取。 |
| 精确或快速选区 | 原屏整数矩形与三个纵向预设走同一裁剪流程。每次最多一帧、一张 JPEG。 |
| 身份要求可选 | 普通位置读取不采新树。严格模式仅额外采一帧树，失配、歧义或证据不足均不交图。 |
| 保持可映射、可撤销 | 全屏结果不变。局部结果在 HTTP、MCP 两种投影、SDK 和探针中表达同一个原屏矩形。撤权后不得发布迟到结果。 |

非目标包括新增 MCP 工具、`scope`、`padding`、左右分区、九宫格、归一化坐标、多选区拼图、可调画质、自动滚动、跨屏拼接、去遮挡和回取历史图片。`watch`、`act(watch)` 和各入口的 `image=true` 保持原语义。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 维持现状 | 客户端从全屏 JPEG 裁图 | 无公共改动，调用方自己换算 | 小字已缩掉，compact 可能没有矩形 |
| R2 只给原屏矩形 | 服务端先裁再缩 | 接口最小，需自行寻框 | 无矩形时多一次 `inspect` 或凭视觉估算，无法核对目标 |
| R3 只给节点并始终重验 | 每次都取树再找节点 | 额外设备读取和匹配 | 画布内部无 ref，脆弱树会阻断读图，追踪位移还会改变所看位置 |
| R4 节点、自由矩形与三个预设共用 `snap` | 保留全屏，节点重验可选，统一返回 `crop` | 增三项可选参数、快照派生信息和消费端改动 | 普通位置可能换内容，严格模式可能保守拒绝，见 §7.2 |
| R5 每次观察保存原始截图 | 按 O 回裁历史帧 | 让无图观察承担抓帧、内存和留存成本 | 动画或刷新后看到的是旧画面，改变只读截图的时点 |

**选 R4。** 节点解决“看这个控件”，自由矩形解决“看画布里这一块”，预设解决“看屏幕上方”。只有调用方要求确认身份时才付出一次新树的成本。保持一次请求一张图，合并三种局部模式的错误处理、坐标映射和交付预算。

## 4. 判据

### 4.1 请求与取图时点

`POST /api/snap` 与 MCP `snap` 使用同一请求。`reference` 必填，沿用[非空、最多 64 字节、O/P 前缀](../../../internal/protocol/requests.go#L1612)及原 Agent、活动会话归属检查。表中请求均为合成示例，分别独立调用。

| 意图 | 请求 | 可用引用 | 新采节点树 | 成功时的 `image.crop` |
| --- | --- | --- | --- | --- |
| 全屏 | `{"reference":"O4821_72"}` | O 或 P | 0 | 省略 |
| 节点原位置 | `{"reference":"O4821_72","node":"n20"}` | O | 0 | 实际节点选区 |
| 节点严格重验 | `{"reference":"O4821_72","node":"n20","strict":true}` | O | 1 | 验证通过的原选区 |
| 自由矩形 | `{"reference":"O4821_72","region":[120,360,960,1080]}` | O | 0 | 输入矩形 |
| 预制分区 | `{"reference":"P7391_11","region":"middle"}` | O 或 P | 0 | 计算出的整数矩形 |

- `node` 是[合法公开编号](../../../internal/protocol/read_tree.go#L599)，匹配 `^n[1-9][0-9]*$`。与 `region` 互斥。两者都省略时走原全屏路径。
- `strict` 仅在有 `node` 时接受布尔值。省略与显式 `false` 等价。没有 `node` 时即使显式 `false` 也拒绝。接入层须区分字段缺席、显式值和 `null`。
- `region` 只接受小写枚举 `top`、`middle`、`bottom` 或恰好四个 JSON 整数。拒绝对象、数值字符串、小数、指数、`null` 元素、缺项、多项和溢出。不得把未知字符串解释成节点或全屏。
- 所有层沿用严格对象解码，拒绝未知字段、重复键、大小写变体、显式 `null` 和第二个 JSON 值。先校验形状及引用组合，再进入引擎。HTTP 请求体上限仍为 `8 KiB`。
- 保留中的 O 可用于读图，不要求 `ready`。读取时不得按另一份 O 解释相同编号。当前会话 P 只定位屏幕，既不回放那次操作的图，也不隐式选择该操作产生的 O。结果中的 `operation_id` 是本次新 P。
- 始终截取取得工作位后的实时画面。所有用 O 的**局部**请求都绑定该 O 的显示 ID、代次、宽高和旋转。任一不一致即 `stale_screen`，包括宽高不变的 180° 旋转。P 预设根据取位后探测到的当前几何计算。全屏 O/P 维持原来的实时对齐行为。

### 4.2 屏幕坐标与分区

使用 [O.screen 原屏像素](../../../docs/interface.md#L581)。画面左上为原点，向右、向下为正，`[l,t,r,b]` 左上含、右下不含，沿用 [Bounds](../../../internal/protocol/node.go#L74)。`S=[0,0,W,H]` 是本次显示的完整逻辑画面，包含实际显示的系统栏。不得再按自然朝向交换坐标轴。

自由矩形必须满足 `0 ≤ l < r ≤ W` 且 `0 ≤ t < b ≤ H`。右、下可以等于屏幕宽、高。反向、零面积或越界直接拒绝，不交换边、不截断。输入依据是 O 的原屏尺寸，不能直接传缩小后的 JPEG 坐标。

| 预设 | 原屏矩形 | 竖屏 1080×2400 的 y 区间 | 横屏 2400×1080 的 y 区间 |
| --- | --- | --- | --- |
| `top` | `[0,0,W,ceil(4H/10)]` | `[0,960)` | `[0,432)` |
| `middle` | `[0,floor(3H/10),W,ceil(7H/10)]` | `[720,1680)` | `[324,756)` |
| `bottom` | `[0,floor(6H/10),W,H]` | `[1440,2400)` | `[648,1080)` |

手机、平板、横屏、竖屏均沿视觉高度划分。每段约 40% 高，邻段重叠约 10% 屏高，覆盖全宽。先用宽整数乘，再下取整或按 `(k×H+9) div 10` 上取整。奇数高度允许多覆盖边缘像素，不留缝。三个预设是三种单次请求，多次调用可以读到不同帧。

### 4.3 节点范围与屏幕边界

先按原 O 的**完整公开树**解析 `ref`，取目标自身与 S 的正面积交集 B。输入法、弹层及遮挡实际出现在该区域的像素会被一起拍到。完全离屏、无矩形或只有 `context` 关系的节点不能借子节点生成 B。节点没有点击动作、处于禁用状态或在 compact 中隐藏坐标，都不单独构成拒绝理由。

| 原 O 中的节点形态 | 使用的范围 |
| --- | --- |
| 完整树原生叶节点 | B |
| 在 compact 中仍有独立子节点 | B，即使也精简掉了其他内容 |
| 只在 detailed 中存在的节点 | B，允许直接传 `inspect` 找到的 ref |
| 完整树有子节点，compact 保留同一 ref 且折叠成叶节点 | B 加下述有限扩展。判定看实际折叠结果，不限于 `role=button` |

`inspect` 无副作用。同一 O、同一 ref 在调用 `inspect` 前后得到相同范围。若想精确取折叠前的父框，可将 detailed 的矩形直接交给 `region`。

**只对折叠叶计算扩展。** 候选来自折叠进该叶的可见内容，如提升或去重的文字、被精简的图片。穿过扁平化的匿名包装层，但包装层空框、无几何的上下文、节点外的兄弟及祖先都不贡献面积。按完整公开树保留的可见部分计算，不从屏幕外的原始布局补像素。

对每个候选取 `C = bounds ∩ S`。C 必须与**原始 B** 有正面积交集，且整个 C 位于下列外框内。设 `dx = width(B) div 10`、`dy = height(B) div 10`。

```text
limit = [B.l - dx, B.t - dy, B.r + dx, B.b + dy] ∩ S
crop  = 外接矩形(B, 所有合格 C) ∩ S
```

10% 是每边上限，没有固定 Padding。候选超过上限时忽略它对扩展的贡献，不将它截成 `limit` 强行并入。始终以 B 判断，不让先合入的节点带动下一次扩张。未通过扩展条件不会抹去原框内已经可见的像素，也不导致整次截图失败。

**边界算例。** `1080×2400` 屏上，原布局 `[940,2300,1120,2420]` 先得到 `B=[940,2300,1080,2400]`，左右允许各扩 `14px`，上下允许各扩 `10px`。若一段折叠文字的可见框为 `[932,2294,1080,2350]`，结果为 `[932,2294,1080,2400]`，输出 `148×106`。不补黑边或白边，不平移框，不向对侧补偿。只剩 `1×1` 的有效区域仍可读。没有正面积则不交图。

### 4.4 严格模式的身份与位置

`strict=false` 只保证按原 O 的位置取当前画面。列表刷新后换了内容也可能成功。`strict=true` 在同一个工作位内、读图前额外采集一次节点树。以下条件全部通过才允许读图。

| 检查 | 通过条件 |
| --- | --- |
| 环境 | 显示身份和几何符合 §4.1。前台包一致，原有的任务和窗口归属证据不丢失、不冲突。核对目标所在窗口和新节点的可见性，不能仅凭同包或中心点认定目标。 |
| 身份 | 按[原始映射](../../../internal/engine/act.go#L3175)取旧节点，在实时树中正向唯一匹配，再反向唯一指回原节点。两帧的 `nXX` 数字、遍历序号、最近坐标均不作为身份证据。 |
| 结构 | 包、类、编辑属性和保护属性保持一致，资源 ID 不得冲突。允许 `checked/selected/focused/enabled/clickable` 等展示状态变化，状态本身不能证明身份。不可交互节点无需通过动作资格检查。 |
| 内容 | 折叠节点须检查参与折叠的可读内容，即使结构和位置完全相同、资源在两帧中均唯一也要查。普通节点核对自身文字和描述，按需借用同一条目内的稳定身份依据，不要求整个可滚动页面内容静止。规则见 §4.5。 |
| 位置 | 新旧 B 各自裁屏后计算双向覆盖率。再按 §4.3 分别求出新旧最终选区，做同样检查。两组都达到 95% 才通过。任一新框为空均拒绝。扩大的外框不能掩盖目标本身的大幅移动。 |

复用 [Tier 1–4](../../../docs/interface.md#L462) 的次序、祖先链、唯一性、预算与取消检查。Tier 1 要求同框同链，Tier 2 允许同链微移，Tier 3 容忍无意义包装层变化，Tier 4 仅在既有祖先失配入口下以紧几何和强身份依据处理重建。使用 [withoutTranslation](../../../internal/engine/act_revalidation_policy.go#L208) 关闭 Tier 5 及其歧义转交。歧义即止，不重锚、不委托、不冒泡、不找点击落点、不等待 150ms 重试。

对每组非空矩形 `A,B`，按[双向覆盖判据](../../../internal/engine/act_revalidation_policy.go#L1481)计算。取 `I=area(A∩B)`，同时要求 `100I ≥ 95×area(A)` 和 `100I ≥ 95×area(B)`。使用宽整数，不取整到百分数再比较。`400×200` 同尺寸纯横移 `20px` 通过，`21px` 拒绝。验证通过后仍裁**原 O 的选区**，新位置只用于判定。

### 4.5 动态数字的最小例外

**默认逐字段精确比较。** 从原始映射分别核对目标的可读文字、描述及其是否存在，保留字段与来源的对应关系。不可将一张卡片拼成一串再抹掉所有数字，也不可把两行数字互换后仍判为同一内容。允许的变化仅限下表中同类、同前后缀、同单位的数值部分。表中是首版建议的封闭语法，具体取值列入 §9.1 供复核。

| 类别 | 可变字段的完整形式 | 可以进入例外判断 | 保持严格一致 |
| --- | --- | --- | --- |
| 货币金额 | `¥` 或 `￥` 紧跟十进制金额 | `¥3999` → `¥3899` | `100元充值卡`、裸数字、货币符号改变 |
| 相对时间 | 非负整数紧跟 `秒前`、`分钟前` 或 `小时前` | `2分钟前` → `3分钟前` | 绝对日期、裸时刻、单位改变 |
| 明确进度 | `下载中`、`上传中` 或 `进度` 紧跟 0–100 的整数百分比，允许中间一个空格 | `下载中 35%` → `下载中 42%` | 裸 `35%`、折扣、任意含百分号的标题 |

数值使用 ASCII 数字。金额为一串数字，可带小数点及一至两位小数。字段必须整段命中，左右固定文字也要一致。首版不跨节点拼货币符号、标签和值，不放宽裸计数、互动数、销量、倒计时、订单号、手机号、型号、版本和规格。

命中语法后还要同时满足以下条件。

1. 在新旧同一目标或所属条目内能一一对应到同一字段。优先用稳定的字段资源及结构关系，存在多个无法区分的金额、标签与值分离或字段增删时拒绝放宽。
2. 有独立、不变、能区分该条目的业务文字或描述。例如两帧中均可唯一定位该卡片的完整商品名 `iPhone 15 Pro`，保留其中数字。只剩同一位置、一个唯一的容器资源、通用按钮名或“价格”等字段名均不足。没有独立依据时，单独的 `¥3999` 变成 `¥3899` 也要拒绝。
3. 变化字段不能给自身提供身份证据。其余受检内容逐项一致。新旧各至多检查 [64 个后代](../../../internal/engine/act_revalidation_policy.go#L1162)，只读取身份判断所需的可见、未保护内容。截断导致必要内容无法核实时拒绝，不能把未检查部分当作相等。

**同一条目如何划界。** 先看目标本身。若目标是卡片里的独立字段，只允许向上找到同时包含它和身份依据的最近一层可识别条目，例如折叠按钮或列表容器的直接条目。到达滚动容器、窗口根或显示根即停止，不借另一行的标题。新旧两侧的条目边界须能互相匹配。用独立完整文字在两帧中分别核对唯一归属，无法划界或同一证据指向多个条目时不放宽。只允许将确认属于同一条目的字段参与比较，不做商品分类或裸数字含义猜测。

例如 `["iPhone 15 Pro","256GB","¥3999"]` 只有价格变化且商品名能唯一定位时可通过。换成 `iPhone 16 Pro`、订单号从 `12345` 换成 `67890`，即使新旧卡片位于同一位置也应拒绝。此策略只作用于 `snap`，不改变 `act` 的匹配行为。

### 4.6 成功响应与坐标回投

HTTP 首次成功交付 `operation_id` 和顶层 `image`。全屏省略 `crop`。所有局部模式都给出最终原屏整数矩形，包括请求的选区恰好覆盖全屏的情况。`screen` 始终是整屏，`width/height` 是实际 JPEG 尺寸，`captured_at` 是源图读帧开始时间。无 `outcome`、`observation`、树、验证标志或请求参数回显。

以下是竖屏 `middle` 的 MCP `structuredContent` 示例。HTTP 同一对象还在 `image` 内携带 `base64`，仅用于传输。

```json
{
  "operation_id": "P7391_15",
  "image": {
    "captured_at": "2026-12-24T09:08:13+08:00",
    "width": 1024,
    "height": 910,
    "media_type": "image/jpeg",
    "read_only": true,
    "screen": {"width": 1080, "height": 2400, "rotation": 0, "display_id": 115},
    "crop": [0, 720, 1080, 1680]
  }
}
```

`text` 保持 [result v4 图片行](../../../docs/mcp.md#L223)。只在局部图的 `screen`、可选 `rot` 之后和 `at` 之前加 `crop=[l,t,r,b]`，四个整数之间无空格。下列依次为全屏、贴边节点、上例分区、横屏自由矩形、严格验证失败，均是独立响应。

```text
result v4 ok op=P7391_12
image 461x1024 read_only screen=1080x2400@115 at=09:08:07
end result

result v4 ok op=P7391_14
image 148x106 read_only screen=1080x2400@115 crop=[932,2294,1080,2400] at=09:08:11
end result

result v4 ok op=P7391_15
image 1024x910 read_only screen=1080x2400@115 crop=[0,720,1080,1680] at=09:08:13
end result

result v4 ok op=P7391_16
image 1024x683 read_only screen=2400x1080@115 rot=1 crop=[600,100,1800,900] at=09:08:15
end result

result v4 err op=P7391_17
error target_changed "目标节点已变化，无法确认截图区域"
end result
```

[三种 MCP 结果模式](../../../docs/mcp.md#L99)成功时，`structured` 给结构化元数据，`text` 给紧凑文本，`both` 同时给两者。三者均另附**一个** JPEG `ImageContent`。不在文本或结构化正文写图片字节。零旋转、默认 JPEG 类型沿用省略规则。失败、取消和无图重放都不返回 `image` 行、选区或图片块。`structured` 在出错时仍附最小 `diagnostic v1` 文本。沿用 [MCP 无完整图即 `isError=true`](../../../internal/mcp/server.go#L657) 的规则。

设 JPEG 为 `w×h`，图像边界坐标 `(u,v)` 回投到 `x=l+u×(r-l)/w`、`y=t+v×(b-t)/h`。用整数像素索引取点时，按像素中心 `u+0.5`、`v+0.5` 分别换算后向下取整，限制在 `[l,r-1]×[t,b-1]`。框选时左上向下、右下向上取整。全屏缺省矩形为 S。比如上例分区的图像几何中心 `(512,455)` 对应原屏 `(540,1200)`。不重复旋转，不把局部坐标直接交给 `act`，输入仍依赖当前有效 O。

### 4.7 拒绝、失配与无图结果

下表按原因列出错误。发生多个条件时按 §5.2 的执行顺序和停止优先级处理。接入错误在引擎登记前处理，不能凭空生成一次已执行的 P。进入工作位后的错误仍按 §5.2 统一检查撤权、取消和期限。错误码沿用[公共错误表](../../../internal/protocol/errors.go#L289)和 [snap 分支表](../../../docs/interface.md#L230)。`display_unavailable` 在截图探测阶段显式返回 503，由[阶段状态](../../../internal/engine/snap.go#L390)传递，不套用该错误码的一般状态 409。

| 条件 | 结果 | 行为 |
| --- | --- | --- |
| 字段类型、组合、引用种类、枚举、数组长度、整数表示非法 | `422 invalid_request` | 不进队列。客户端与 MCP 可提前拒绝 |
| 自由矩形为负、空、反向或超出原屏 | `422 invalid_coordinates` | 与 O 绑定后核对，不裁边、不读源图 |
| O 不存在、归属不符或已淘汰 | `409 observation_not_found` | 不借当前 O，不透露其他 Agent 信息 |
| O 仍在但节点所需的树已不可用，或原树没有 ref | `409 content_unavailable` 或 `409 node_not_found` | 分清原依据缺失与新树失配 |
| 原节点无有效屏内矩形 | `422 invalid_target` | 不选父节点，不回退全屏 |
| 屏幕代次、尺寸、旋转冲突，或解码后源图与整屏不符 | `409 stale_screen` | 放弃选区，不重算到新方向 |
| 显示不可读、局部图缺少必需的实时几何、读帧前后 SFID 不一致 | `503 display_unavailable` | 丢弃候选 |
| 严格模式前台变化或无法确认 | `409 foreground_changed` 或 `409 foreground_unknown` | 不借同包的另一个任务 |
| 新目标消失、位移超限、换窗、歧义、内容冲突或身份证据不足 | `409 target_changed` | 不返图，不降级，不附加动作的重锚或重试字段 |
| 实时树读取失败、必需窗口资料损坏或算法工作预算耗尽 | `503 hierarchy_unavailable` | 不把基础设施失败伪装成节点变更 |
| 图读取或来源无效、编码失败、超限、过期 | `503 image_capture_failed`、`image_encode_failed`、`image_too_large`、`image_stale` | 不降质量重编码，不重抓 |
| 原会话结束、授权或设备不可用、P 自引用、队满、排队超时 | 沿用原接纳错误及 `device_busy` 分支 | 不改变 FIFO、租期和交付预留口径 |

## 5. 算法

### 5.1 观察构造时确定折叠范围

在[现有 compact 投影](../../../internal/observation/read.go#L198)中保留折叠来源。为每个候选建立仅含 `ref → 扩展后矩形` 的稀疏表，只有最终矩形与 B 不同才写入。是否折叠由完整树与 compact 树共同判定，**不能通过扩展表是否命中决定是否核对内容**。

```text
构造候选(完整树):
    投影时按完整树顺序临时记录可见内容的矩形，记每个节点所辖的区间
    回溯完成删除、扁平化与文字提升后，标出仍保留 ref 的折叠叶
    对每个折叠叶，仅扫描其区间内实际被吸收的内容
        按 §4.3 对原 B 逐项筛选，求外接矩形
        仅在结果变化时写入候选私有表
    丢弃临时区间，返回 compact、私有表与计入新增数据的快照成本
```

最终保留的折叠叶互不为祖先，区间互斥。中途又被上层吸收的临时叶不单独计算。每个候选额外时间为 `O(N)`，临时空间上限 `O(N)`，留存 `O(K)`，K 为真正扩展的 ref 数。可用遍历栈标出区间，无需为各级父节点复制后代列表。仅在确定最终候选时，将表与 `chosenProjection/chosenCompact/chosenCost` 一起交付。历史基线候选、仅详细树改变的 O、空 delta 都要用各自的新几何，不得仅凭相同的 ref 跨 O 共用选区。

在 [publicCandidate](../../../internal/engine/capture.go#L1361) 中将稀疏表与 compact 一起生成。在 [SnapshotCost](../../../internal/observation/read.go#L891) 的内部核算对象中按完整树先序追加有序的 `(ref, crop)` 项，空表省略，避免空表也增加原有成本。新增成本参与每个候选的大小校验和留存判定。

普通节点截图用 [Projection.Source](../../../internal/engine/engine.go#L332) 定位原始节点，按 [displayBounds](../../../internal/observation/build.go#L553) 同样的规则裁屏，再查稀疏表。只命中 `ContextSource` 是无矩形，两个映射都没有该 ref 时，按节点不存在处理。合成根单独使用完整树根框。无需再递归合并目标子树、调用 `inspect`、编码 detailed 结果或增加公开树字段。严格模式若无可核验的真实节点身份，返回 `target_changed`。

### 5.2 一次读取的时间轴与提交点

```text
解码请求 → 登记 P、解析 reference → 等工作位 → 重查归属、绑定目标并续租一次
                                              ↓
         探测实时屏幕 → 对齐工作几何 → 局部 O 对照原屏 → 确定原选区
                                              ↓
                         仅 strict → 采一次实时树并验证 → 不通过即结束
                                              ↓
        读一次源图 → 复探 → 校验整帧、裁剪和编码 → 复探 → 锁内决定是否交图
```

1. 沿用 [withImageRead](../../../internal/engine/snap.go#L40)。排队时仅固定会话和显示身份，不对外绑定待执行的 P，也不续租。取位时在[再次解析引用](../../../internal/engine/snap.go#L119)的同一临界区，为局部 O 请求取得只读快照、显示身份和原几何。排队中 O 被淘汰就失败。取位后只持有本次读取所需的不可变数据，结束即释放。不为排队请求保活历史 O。
2. [获得工作位](../../../internal/engine/snap.go#L144)后按原规则续租一次。首次探测须有有效 SFID，局部读取还要求可信几何。[实时对齐](../../../internal/engine/snap.go#L278)可以更新工作屏幕，原 O 的 [DisplayID、DisplayGeneration 和 Screen](../../../internal/engine/engine.go#L642) 不可改写。先比对原 O 所在屏幕，再按 §4.2–4.3 定框。P 预设在此时计算。全屏保持原分支。
3. 仅严格节点执行 §5.3。通过后用原选区调用 §5.4。读帧和编码后分别[复探同一个 SFID 和整屏几何](../../../internal/engine/capture.go#L1454)。局部模式在任一复探缺少几何时也中止。若为严格节点，另用 [staleImage](../../../internal/engine/capture.go#L1501) 检查实时树和源图两次采集起点的绝对间隔，超过 `ImageMaxSpan` 就丢图。该检查不比较历史 O 与当前时刻。
4. 树读取、匹配、投影、图像处理均在状态锁外进行。在 [commitSnap](../../../internal/engine/snap.go#L218) 的既有临界区内重查工作归属、几何、图龄，再把选区值与这一帧的尺寸、时间和字节一起交付。严禁分步发布元数据和图片。失败只返回受控错误或取消结果。已有终态、重复 P、`status(P)` 均不重放图片或选区。

**停止优先级。** 在新增的耗时步骤前后检查工作上下文。任何失败都经[统一终态分类](../../../internal/engine/snap.go#L312)。若已有终态则服从原结果。否则，撤权、STOP、会话结束或租期失效优先，记 `revoked / 409 control_revoked`。其次是请求方取消，记 `cancelled`，服务端无错误，MCP 映射 `call_cancelled`。再其次是工作期限耗尽，记 `work_deadline / 503 image_capture_failed`。其余按 §4.7 归类。不得让迟到的成功或局部错误覆盖上述结果。

### 5.3 严格节点如何复用动作重验

- **采集。** 复用 [act 的几何检查](../../../internal/engine/act.go#L833)和 [foregroundMatches](../../../internal/engine/act.go#L2311) 的判断依据。`snap` 已探测显示，直接在工作上下文内调用一次 `Capture`，跳过[动作前采样](../../../internal/engine/act.go#L810)。要求前台包可确认。实时前台未知或原有任务号丢失按前台未知处理。已确认前台消失、包名变化或两次任务号冲突按前台变化处理。参考[窗口归属检查](../../../internal/engine/scroll.go#L1116)区分窗口材料损坏和目标换窗。错误文案使用截图语境。
- **候选。** 从 [probeActNodeWith](../../../internal/engine/act.go#L926) 和 [matchActTargetWithOptions](../../../internal/engine/act_revalidation_policy.go#L1055) 抽出可传比较策略的共用部分。动作默认策略保持原样。截图策略在正向和反向筛选之前生效，统一使用 §4.4 的稳定字段、几何门槛和 §4.5 可进入复核的字段。不可先用动作的全部相等条件淘汰合法候选。放宽后若出现歧义直接拒绝。
- **贴边。** [动作的微移检查](../../../internal/engine/act_revalidation_policy.go#L536)要求原框完整落在屏内。截图策略从候选筛选开始就使用分别裁屏后的 B，Tier 1 比较 B 是否相等，Tier 2–4 对 B 应用双向 95% 判据。不得因原始布局越界提前淘汰可见候选，也不得改写原始树上的 bounds。
- **复核。** 对唯一候选核对原始字段、来源及同条目依据。不能把 [Tier 4 返回的两个布尔标记](../../../internal/engine/act_revalidation_policy.go#L1674)当作内容相等。若身份只能靠坐标推断，拒绝交图。经[适配器](../../../cmd/device-service/main.go#L357)调用 [Preview](../../../internal/observation/build.go#L201)，生成不提交的临时投影。按原始节点映射定位实时对象，用相同的折叠规则计算新选区并核对两组覆盖率。若新旧有一侧为折叠叶，两侧均核对相应内容，避免借折叠形态变化跳过检查。不得分配公开 O、推进 ref 计数器、改变历史基线或调用动作派发。
- **预算。** 候选访问、祖先匹配和取消检查沿用动作匹配器上限。内容证据超出 §4.5 的局部上限属于证据不足。整个匹配器超预算、结构损坏或必需的临时投影无法构造属于 `hierarchy_unavailable`。两种情况均不尝试第二次采树。

### 5.4 先校验整帧，再建立选区视图

```text
src = 按现行限制验证并解码完整源图
要求 src.width == W 且 src.height == H
box = 局部请求的最终矩形，或全屏 S
要求 box 在 S 内且面积为正
view = src 从 t × stride + 4 × l 字节处开始的视图
view.width, view.height, view.stride = r-l, b-t, src.stride
w, h = outputSize(view.width, view.height, 1024)
pixels = 等大时按行转换，否则仅在 view 内做现有盒式重采样
jpeg = 按质量 80 编码一次，超过 512 KiB 即失败
```

沿用[来源上限](../../../internal/imaging/imaging.go#L44)与[解码分支](../../../internal/imaging/imaging.go#L264)。12/16 字节头 Raw RGBA、RGBX 和 PNG 共用视图。RGBX 的第四字节仍按不透明处理。对偏移和末行末像素做宽整数边界检查。[逐行取样](../../../internal/imaging/imaging.go#L329)保留原图行跨度，禁止把窄选区当作连续内存。缩放时长边最多 1024，短边按现行规则舍入且至少 1，不放大。元数据是否含 `crop` 由请求种类决定，不能由视图是否等于 S 推断。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| [internal/protocol/requests.go](../../../internal/protocol/requests.go#L135)、[encode.go](../../../internal/protocol/encode.go#L166) | 扩展 `SnapRequest`。`Node`、`Strict` 可用指针表达存在性，`Region` 用预设或四整数矩形的判别类型。线上的显式 `null` 由严格解码器单独拒绝。编码、解码共用组合校验，保留旧构造方式。 |
| [responses.go](../../../internal/protocol/responses.go#L78)、[decode_response.go](../../../internal/protocol/decode_response.go#L217)、[node.go](../../../internal/protocol/node.go#L74) | `ImageMeta.Crop` 复用四边表示，单独校验正面积、整屏包含关系及字段所在路径。不得改变其他节点允许的几何。显式空值与缺省严格区分。 |
| [internal/httpapi/server.go](../../../internal/httpapi/server.go#L460)、[internal/engine/snap.go](../../../internal/engine/snap.go#L28) | 保持 HTTP 体积与交付预留。透传完整请求，给 `withImageRead` 增加仅本次使用的目标数据。`watch` 继续走原路径。 |
| [internal/observation/read.go](../../../internal/observation/read.go#L198)、[build.go](../../../internal/observation/build.go#L17)、[internal/engine/capture.go](../../../internal/engine/capture.go#L630) | 折叠区间、稀疏选区和成本随投影候选一起选择。绑定到 O 后只读。裁剪数据不进公开树、树摘要、delta 比较或 inspect 分页。 |
| [internal/engine/act_revalidation_policy.go](../../../internal/engine/act_revalidation_policy.go#L1055)、[act.go](../../../internal/engine/act.go#L926) | 分离匹配框架与动作策略。新增截图私有的比较、内容复核、几何核对及错误映射。用原动作回归用例阻止策略互相渗透。 |
| [internal/engine/engine.go](../../../internal/engine/engine.go#L376)、[cmd/device-service/main.go](../../../cmd/device-service/main.go#L399)、[internal/imaging/imaging.go](../../../internal/imaging/imaging.go#L106) | 增加显式选区编码入口 `EncodeCrop`，接通生产适配器和测试替身。与 `Encode` 共用解码和采样内核。局部能力缺失时报编码失败，禁止静默调用全屏编码器。 |
| [internal/client/client.go](../../../internal/client/client.go#L256) | `Client.Snap` 向[图片校验](../../../internal/client/client.go#L641)传入本次请求的选区种类和预期值，避免只凭工具名判断。结构化元数据与 [Response.Image](../../../internal/client/client.go#L51) 保留相同选区，字节只交付一次。 |
| [internal/mcp/schema.go](../../../internal/mcp/schema.go#L372)、[server.go](../../../internal/mcp/server.go#L781) | 同步说明、参数 schema 和实际转发。`region` 描述字符串枚举与定长整数数组两种形式，跨字段约束由公共解码器兜底。直接传解码后的请求。 |
| [internal/mcp/result_text.go](../../../internal/mcp/result_text.go#L124) | 仅为顶层 `image.crop` 登记字段。在[图片行](../../../internal/mcp/result_text.go#L878)按 §4.6 输出并从[未知字段兜底](../../../internal/mcp/result_text.go#L916)中移除已处理的键。其他图片路径拒绝该字段。 |
| [scripts/mcp-probe/result.go](../../../scripts/mcp-probe/result.go#L111)、[result_v4.go](../../../scripts/mcp-probe/result_v4.go#L1021)、[result_semantics.go](../../../scripts/mcp-probe/result_semantics.go#L422) | 结构体、文本词序、矩形语法、双投影对读和 JPEG 尺寸校验一起改。探针按返回矩形独立推算尺寸，不能把服务端的输出尺寸直接当期望。 |
| [scripts/mcp-probe/main.go](../../../scripts/mcp-probe/main.go#L63)、[checks.go](../../../scripts/mcp-probe/checks.go#L129)、[Android 测试靶应用](../../../android-control/test-target/app/src/main/AndroidManifest.xml#L3) | 建议给独立探针增加显式 `-suite snap`，限既有受控包 `com.mobileuse.probe`，复用[单图检查](../../../scripts/mcp-probe/checks.go#L957)。测试界面和变化控制仅放在 `android-control/test-target`。默认冒烟与应用生命周期套件不增加设备动作。 |

**消费端必须拒绝的情况。** 对首次实际带图的响应，局部模式缺 `crop`、全屏多出 `crop`、矩形越界、自由矩形或预设与请求不符、选区与声明宽高或解码后 JPEG 尺寸不符，均为无效响应。节点模式可校验几何和输出尺寸，不能只凭 ref 猜出引擎的折叠范围。`observation.image`、`watch`、`act(watch)`、错误图片槽收到 `crop` 均拒绝。无图重放沿用现有分支，不能为满足局部验图而补一张图。

### 6.2 配置与取值

| 项目 | 取值、依据与修改边界 |
| --- | --- |
| 调用方可选项 | 仅 §4.1 的目标及严格开关。默认全屏，节点默认 `strict=false`。二者均不新增设备采树。 |
| 几何常量 | 分区覆盖 40% 并重叠 10% 屏高，避免分界切断整行。折叠扩展每边最多为对应轴的 10%，抑制异常外框。严格覆盖率双向至少 95%。三者独立，均为协议行为，不由配置文件调整。 |
| 身份规则 | §4.5 的完整字段语法由引擎维护，新增类型、放宽阈值或改变默认值须重新确认并补正反用例。不接受调用方正则或自定义阈值。 |
| 调度与图龄 | 沿用[只读队列](../../../internal/mcp/schema.go#L109)的 6 项、45 秒和[工作期限](../../../docs/interface.md#L229)的 25 秒，含首次探测最多 5 秒、一次源图读取最多 10 秒。提交图龄最多 15 秒。严格模式复用[树图间隔](../../../internal/engine/engine.go#L259)上限 3 秒，不延长工作期限。 |
| 图像预算 | 整帧最多 24 MiB、1600 万像素，两项都要满足。保持[单帧输出策略](../../../internal/engine/engine.go#L256)。仅内部配置与测试替身可提供既有策略值。局部截图不获取额外配额。 |

### 6.3 日志与可观测性

沿用 `snap.capture`、`snap.image`、`snap.commit` 和 [snap.finished 成功事件](../../../internal/engine/snap.go#L232)的宽、高、字节数、耗时。[失败事件](../../../internal/engine/snap.go#L378)沿用操作标识、阶段、错误码和耗时。匹配归入截图采集阶段，不记为动作。一次请求仍只结案一次。

耗时和编码字节数只用于诊断，不作为新增响应字段。选区只随成功的局部图交付。不得在事件、操作摘要、探针报告中增加原图、Base64、坐标、ref、节点内容、数字变化前后值或身份依据。测试用替身统计树读取、源图读取、编码和派发次数。实机报告只保留合成场景编号和脱敏指标。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 观察与动作资格 | 保持[最多一个 ready O](../../../docs/architecture.md#L108)。读取成功、拒绝和取消均不认领 O，不改变确认基线。严格重验的临时树不可用于后续输入。 |
| 租期与调度 | 仍在[取位时按 20 分钟续租](../../../docs/architecture.md#L98)一次，排队及重验不额外续租。沿用同一个工作位，不嵌套调用 `observe` 或 `inspect`。 |
| 单帧单次交付 | 一次至多读一帧、编码一次。失败不回退全屏，重复调用同一 P 不取新图，不从历史恢复图像。 |
| 预算与释放 | 稀疏表计入快照成本，与 O 一同释放。新树及中间像素只在本次工作期间使用，继续受原始帧、候选投影及交付预留约束。 |
| 输入与停止 | 不发手势、不写入、不改变动作放行条件。新步骤服从同一取消上下文和锁内撤权优先级。 |

### 6.5 契约与文档影响

按[单一版本源](../../../docs/release.md#L30)，基线 [release/versions.json](../../../release/versions.json#L2) 为 `0.87.0 / 62 / 92`。若实施时未被其他变更占用，建议更新为 `0.88.0 / 63 / 93`。普通 `/api/*` 与 `/v1/control/sync` 共同递增，保持精确匹配。独立 STOP 校验规则不变。版本冻结基线与实际构建提交分开记录。旧调用形式可继续使用，不承诺跨契约混装。

运行 `./scripts/generate-version.ps1` 和 `./scripts/generate-version.ps1 -Check`。按[发行规范](../../../docs/release.md#L39)在 `GOEXPERIMENT=jsonv2` 下运行 `go run ./scripts/toolcatalog`，核对工具仍为 14 个，更新实际目录指纹。另核对 [schema 结构摘要](../../../internal/mcp/schema_slimming_test.go#L36)的预期差异仅限目标工具。保留 `result v4`、`tree v6`、`inspect v4`、`shell v2`。依赖固定词序的文本解析器须识别可选的 `crop`。

实施时同步下列使用说明，本提案不修改现行规范。

- `docs/interface.md`、`docs/architecture.md` 写清参数、坐标、折叠判据、错误分支、严格模式一次读树及不发布 O 的边界。
- `docs/client.md`、`docs/mcp.md`、`docs/integration.md`、`skills/mobile-use/SKILL.md` 写明如何选目标、读图、回投坐标，更新全屏与局部的结构化和文本示例。
- `docs/release.md`、`docs/control-protocol.md`、`docs/runbook.md` 同步版本、指纹、安装核验及探针用法。核查 `README.md`、`README.zh-CN.md`、`docs/quickstart.md` 等处的版本号和旧有“只截整屏”“不读树”表述。仅修订受影响的事实。

## 7. 预期效果与能力边界

### 7.1 能治什么

- 已有 compact ref 时，一次 `snap` 可取整张折叠卡片的可用像素，不要求调用方先展开树、找所有子框、再拼区域。
- 精确矩形可以选取画布内无独立节点的局部。只知道内容大致方位时，预设免去先查宽高和手算坐标的步骤。
- 对同一 O 可分别验证“这里现在显示什么”和“还是刚才那个目标吗”。原位换商品时，前者给当前位置的图，后者在可判定失配时不给图。
- 局部图给出原屏落点。§1.1 的 `800×300` 卡片无须先压到整屏图中的约 `341×128` 再放大。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 严格通过后，图中内容仍可能变化 | 实时树和截屏来自先后两次设备读取。3 秒上限只约束时间差，无法锁住画面。 |
| 两个对象的无障碍属性完全相同，或页面只暴露一张画布 | 重验只能根据系统提供的证据判断。可观察属性等价时可能无法区分，缺少独立依据时也可能保守拒绝。 |
| 弹窗遮住控件、长卡片超出屏幕、标签离父框太远 | 只能读取当前显示像素。既不恢复遮挡内容，也不扩到屏外或接受异常子框。 |
| 刚好换了时间单位、价格拆成多个节点、同名商品有多种规格 | 严格模式会拒绝部分真实的同一目标。可重新观察后选定当前节点。服务端不自动降低要求。 |
| 横屏分区看小字仍模糊 | `2400×1080` 横屏的 `top` 为 `2400×432`，长边仍是 2400，输出 `1024×184`。此时缩放倍率与全屏相同，缩小横向范围才有机会保留更多细节。 |
| 只取很小的区域仍可能超限或超时 | 设备仍提供全屏源帧。原始字节数、解码像素上限、工作期限都保留。 |

### 7.3 成本

| 成本承担方 | 增量与测量方式 |
| --- | --- |
| 每次构造观察候选 | §5.1 增加一次线性量级的折叠归集及稀疏表。计入[每份 4 MiB、总计 32 MiB 的快照预算](../../../internal/engine/engine.go#L236)。临界快照可能更早超限或触发淘汰。公开完整树的 128 KiB 上限不变。 |
| 全屏、矩形、预设、普通节点 | 新采树 0 次。局部图增加定框、少量元数据和视图计算，普通节点只查单个 ref，无须递归访问其后代。仍读一次整帧。编码像素、压缩字节和耗时随内容变化。 |
| 严格节点及排在其后的请求 | 成功路径额外采树 1 次、做一次受限匹配和临时投影，再读 1 帧。重验拒绝时读图 0 次。额外耗时占用同一工作位，也会增加后续队列等待。 |
| 传输与日志 | 局部图额外传四个整数，文本多一个词项。日志事件数量不增加。JPEG 体积随细节变化，局部图也可能比全屏大。 |

尚无此功能的实测耗时、内存或字节收益。用同一构建、同一屏幕和同一合成内容做成对测量，分别报告观察构造与截图请求的成本。不能用已有 `observe` 的整次耗时推算严格模式的新增耗时。

## 8. 验证计划

本节为实施阶段的验收计划。**单元测试、构建部署和实机闭环均未执行**，当前尚无实现。

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| 请求矩阵 | §4.1 各例在 SDK 编解码、HTTP、MCP 到引擎逐字段一致。保留显式 `strict=false`。P 加节点或自由矩形、无节点带 `strict`、同时选两种目标、未知键、重复键、`null`、坏 ref、非整数、超长体均在预期层拒绝。 |
| 旧全屏回归 | 同一源帧与配置下 JPEG 字节、元数据和 `result v4` 文本不变。局部矩形恰等于 S 时 JPEG 可相同，但仍必须有 `crop`。 |
| 尺寸性质 | 遍历奇偶宽高、极小屏及四种旋转，比较 §4.2 的整数上下界。每段非空、全宽、无缝，两端贴边。合法 `1×1` 输入成功，越界 1px、反向或空框拒绝。 |
| 折叠范围 | 覆盖原生叶、保留子节点的父项、仅 detailed 可见的节点、折叠按钮、多层包装。`inspect` 前后同 ref 结果相同。§4.3 贴边示例逐边一致。框外兄弟、离屏节点、仅接触边线、超限 1px 或链式扩张均不扩大选区。 |
| 观察候选与预算 | 选择历史基线、compact 未变而详细树几何改变、旧 O 仍保留、O 被淘汰。逐 O 检查选区和成本，覆盖单份及总预算边界。构造深链和宽树，计数证明归集线性、普通截图不走后代。 |
| 引用与旋转 | 保留的非 ready O 可读。跨 Agent、错误会话、P 自引用、未知 ref、丢失树、无 B 分别命中 §4.7。取位前转屏、同宽高转 180°、读后换 SFID、编码中换代及复探无几何均不交局部图。P 预设按取位后当前屏计算。 |
| 严格位置 | `400×200` 横移 20px 与 21px 分别通过和拒绝。缩放造成仅单向达标、仅 B 达标、仅最终框达标均拒绝。贴边节点两次原始框部分超屏，裁屏之后满足判据可通过。成功时仍裁旧框。 |
| 严格身份 | 状态变化、禁用文本与无动作节点可通过身份验证。换任务、换窗、遮去必要的可见性证据、双向歧义、仅 Tier 5 才能找回、原位换商品均不交图。测试损坏窗口、匹配预算耗尽与局部证据截断的不同错误。 |
| 数字与字段来源 | 正例覆盖 §4.5 三类，含独立名称中保留数字。负例覆盖单独价格、同名条目、价格字段互换、裸数、订单号、型号、规格、单位改变、两处拆分、超过 100% 和第 65 个后代才有依据。`act` 原有数字放宽用例保持原判。 |
| 次数与间隔 | 常规成功的树读取、源图读取、编码次数分别为 `0/1/1`，严格成功为 `1/1/1`，实时目标拒绝为 `1/0/0`。严格树图相距 3 秒可通过，多 1ns 拒绝。旧 O 年龄不代入。所有路径输入派发为 0。 |
| 图像内核 | 用带行号色带和四角色块的 Raw 两种头、RGBA、RGBX、PNG，对照独立的逐像素原图裁剪再同策略编码。非零偏移、末行、缩放与不缩放、奇数边长均匹配。源图截断、整屏错配、源超限、JPEG 超限及编码器失败均不回退。 |
| 调度与终态 | 用真实重叠 HTTP 请求覆盖交付额度不足、队满、超时、出队失效。分别在取树、匹配、读帧、编码及提交前阻塞，注入取消、STOP、到期及并发终态。断言 §5.2 顺序、单次续租、工作位释放、无图重放和 O 状态。 |
| 客户端和探针 | 按 §4.6 做逐字文本对照和结构化往返。校验 `rot` 与 `crop` 的顺序、无空格四整数、无兜底行、恰好一张 JPEG、双投影相符。删除选区、篡改预设或自由矩形原点、谎报尺寸、错挂到其他图片路径或在无图结果附图均拒绝。 |
| 反向对照 | 分别恢复只转发 `reference`、去掉原屏核对、改为单向覆盖、跳过折叠内容比对、先缩全屏再裁图。对应测试必须失败。恢复实现后通过，保留能暴露问题的用例。 |

超时测试按[实际入口时限](../../../AGENTS.md#L104)使用可控时钟或显式短预算，不依赖真实长等待。主代理在代码与文档收敛后集中执行 `./scripts/test-nonengine.ps1` 和 `./scripts/test-engine.ps1`，确认引擎分组覆盖全部新增测试。保留首个失败和修复后的结果。

### 8.2 实机/系统级

**唯一实机测试目标为 Android 探针 App [com.mobileuse.probe](../../../android-control/test-target/app/src/main/AndroidManifest.xml#L3)。** 主代理亲自部署和验证。使用受控虚拟屏，在该 App 内构造合成场景，不使用系统设置页、第三方应用或个人数据。Windows `mcp-probe.exe` 作为独立调用方，负责经手机 HTTP MCP 发起请求和验收结果。

**准备和接入**

1. 在干净的同一实现提交按[发布构建步骤](../../../docs/release.md#L48)构建手机单 APK 和 Windows 独立探针，分别核验 `build/release/manifest.json`、`build/host-tools-manifest.json`。比对完整源码提交、干净状态、发行号、共同契约、目录指纹、产物哈希和大小，核实 APK 包名、版本与签名。记录磁盘 `build/mcp-probe.exe` 的替换证据。
2. `adb devices -l` 和 `adb forward --list` 确认设备、会话及转发归属。按[安装要求](../../../docs/release.md#L85)结束旧活动会话，再执行 `adb -s $serial install -r build/release/control.apk`，同签名覆盖手机控制 App，含手机 HTTP MCP，保留私有数据。签名、版本或配对异常时保留现场，禁止卸载或清库。核对授权、STOP、虚拟屏、在线版本及可启动状态。
3. 单独用 [`./scripts/build-probe.ps1 -Isolated`](../../../scripts/build-probe.ps1#L24) 构建测试靶应用，核对包名与测试签名后执行 `adb -s $serial install --no-incremental -r android-control/build-probe/test-target/probe.apk`。该 APK 只提供测试页面，不加入正式发布包。
4. 按[双端口转发](../../../docs/runbook.md#L52)将 Windows `18881 → 18880` 用于手机 HTTP 服务、`18883 → 18882` 用于手机 HTTP MCP 的 `/mcp`。显式使用 `adb -s $serial forward` 并复核归属，避免覆盖其他设备的映射。按[接入规则](../../../AGENTS.md#L109)读取对应测试密钥，Redmi 用 `MOBILE_USE_TEST_TOKEN_REDMI`，OnePlus 用 `MOBILE_USE_TEST_TOKEN_ONEPLUS`，优先用户级，缺失再查同名进程变量。不得把密钥写进参数、日志、仓库或记录。
5. 按[独立探针配置](../../../docs/runbook.md#L75)在仓库外临时创建私有文件。用核验后的新进程读取两份清单，核对在线 HTTP、MCP 初始化、工具数、schema 和指纹。以下为**拟新增测试套件实施后**的运行方式，基线脚本尚无 `-suite snap`。

```powershell
./build/mcp-probe.exe -transport http-remote -config '<私有探针配置路径>' -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite snap -result-mode both
```

**场景与取证**

参考[受控应用打开流程](../../../scripts/mcp-probe/app_suite.go#L15)，从 `start` 的 ready O 调用 `app(kind=open)` 打开固定包。核对虚拟屏 ID、任务、前台包及场景标识。缺少任一必要证据时停止该场景，不在空屏或其他应用上补做。每组用 `observe(full=true)` 取得原 O。从 compact 动态取 ref，不硬编码 `n20`。需要验证隐藏节点或原框时再调用 `inspect`。

复用 [D03 卡片与事件计数](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/ObservationFixtureActivity.java#L525)和 [HUD 横竖屏及延迟位移](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/HudFixtureActivity.java#L47)。D03 和 HUD 不提供所有精确边界。实施时在同包内补一个截图测试页，绘制已知原屏几何、四角异色色块、父框外的短标签、受控同款卡片和屏外布局。用测试页自身的定时变化或受控指令更改布局及内容，避免拿一次 `act` 消费待测 O。以页面实际布局回报的像素值为独立期望，包含窗口偏移和系统栏。先核实 O 确实呈现预期折叠形态。控制测试页时以当前虚拟屏为准。场景驱动只在测试环境使用，Windows 探针仍经 HTTP 和 MCP 访问服务，不在产品调用路径加入 ADB 或测试指令。

| 场景 | 最小闭环与通过条件 |
| --- | --- |
| A. 整屏与节点 | 同一 O 先取全屏，再取 compact 折叠按钮。整屏无 `crop`，按钮包含合格短标签、排除异常大框。记录操作计数不变。对同一按钮 `inspect` 后复取，范围不变。单取隐藏文字、保留子项的父节点，各自只取自身 B。 |
| B. 贴边与自由矩形 | 逐边和四角放置部分离屏的合成控件。逐边核对裁屏结果，框内标记在、框外标记不在，无补偿边。传相同的合法 `region` 应得到同一位置。自由矩形越界 1px 应报 `invalid_coordinates` 且无图。 |
| C. 分区与旋转 | 竖屏、横屏分别读取 `top/middle/bottom`，核对全宽、y 边界、重叠带颜色。切换横屏到反向横屏，验证同宽高旧 O 局部请求报 `stale_screen`。用当前会话 P 取预设，再取新 O 读取同一区域，几何一致。 |
| D. 严格对照 | 对 `400×200px` 卡片从同一初始位置分别横移 20px、21px。前者通过且仍取旧框，后者严格模式无图并报 `target_changed`。默认模式仍显示旧位置的实时像素。原位只改可证明的价格通过，改商品名中的型号或订单号拒绝。若平台实际布局不同，按实测宽度构造刚好通过及多 1px 的两例。 |
| E. 跨入口交付 | 对同一静态场景经 HTTP 及 MCP `both`、`text`、`structured` 各取一次局部图。各模式由对应入口分别运行。跨请求允许 P、采集时间不同。矩形、JPEG 尺寸和标记一致。每次成功一个图像载体，严格失败无图且 MCP `isError=true`。检查 `status(P)` 无图和原 O 仍可用。 |
| F. 排队与撤销 | 让带等待的 `observe` 占用工作位后发起局部读取。分别验证排队期间旋转、取消、STOP，检查无越权图片、无额外操作、释放工作位。结束会话的用例放在最后，重新启动时重新确认探针 App 与屏幕。 |

**验收口径。** 所有必须成功的请求都要成功，预期拒绝逐项核对错误码和无图结果，选区四边及 JPEG 尺寸误差均为 0px。解码 JPEG 后在预期色块中心的内区比较主色，避开文字、抗锯齿边缘和压缩边界。测试图使用相互分离的高饱和度色块，按中心 `3×3` 像素均值离预设 RGB 最近的颜色判定，内外标记均须符合预期。另以合成源逐像素对照单测验证 1px 边界。任一用例跳过都须报告原因，不能仅凭探针总行 `RESULT PASS` 判定闭环完成。

稳定场景固定设备、方向、内容和入口，分别记录全屏、普通节点、严格节点、自由矩形与预设的样本数、成功数、端到端耗时和 JPEG 字节。最小闭环逐例记录实测值及失败原因。补做性能对比时，每种先预热一次，再交替采样。各组达到 20 次后再列出 p50、p95，样本不足时只列原始数值。对比同尺寸直接矩形与节点、同一节点开关 `strict` 的差值，单独统计排队、旋转及故意失败的样本。另用合成树基准测构造耗时、分配与保留成本。无实测依据前不设加速承诺。

**收尾。** 对仍属本轮的活动会话执行 `end`，用 `status` 确认收尾，无残留受控任务或工作位。移除本次临时转发，删除仓库外私有配置。分开记录 Windows 磁盘替换、独立进程验证和依赖方切换。依赖 Agent 的配置与重连由用户处理，独立验证通过不代表宿主已切换。

### 8.3 记录

实施后写入 `maintenance/verification/snap-node-and-region.md`。开头明确是否涉及实机，分列已实现、已单测、已实测。记录实现提交、设备与系统、显示模式和尺寸、测试 App 版本、产物与清单核验、实际命令、案例及证明窗口、指标、失败与未执行原因。仅保存脱敏统计、判定结果和复现所需的合成输入。不得保存密钥、原图、节点树、私有配置或原始日志。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 讨论确定的调用方式 | 扩展原 `snap`。保留全屏，增加节点、自由矩形和上中下三个预设，不增加左右分区或 `scope`。各次仅读一张当前图。 |
| 讨论确定的节点范围 | 由引擎按原观察中的折叠结果决定。折叠为叶的目标可有限并入被吸收的内容，保留子项的节点与仅详细树可见的节点取自身。贴边裁屏，不补空白。 |
| 讨论确定的重验 | `strict` 默认关闭。开启时核对身份及双向 95% 位置覆盖，数字仅有条件放宽。失败不交图，不追踪新位置。 |
| 讨论确定的结果 | 局部图给出原屏矩形。结构化与紧凑文本表达同一选区，避免重复图片数据。 |
| 用户指定的验证环境 | 实机闭环仅使用手机上的探针 App `com.mobileuse.probe`。Windows 独立探针另负接入验证责任。 |
| 提案具体化的几何与时序 | §4 定义 O/P 组合、40% 分区、10% 重叠、折叠每边 10% 上限和候选越界整项舍弃。对自身与选区各验一次 95%，通过仍裁旧框。严格模式复用 3 秒树图间隔。 |
| 提案具体化的匹配与错误 | §4.5 采用金额、相对时间、明确进度三类完整字段和独立身份依据。§4.7 区分原引用无效、实时失配、设备与预算失败。 |
| 提案建议的工程选择 | 首选折叠时生成稀疏表、原帧视图裁剪、按请求验图。版本建议见 §6.5。独立探针增专用测试套件，同包补合成测试页。以上细节随提案一并确认。 |
| 本次交付边界 | 用户明确要求跳过[提案送审](../../../AGENTS.md#L74)，由起草者自行核对。当前仅交付提案，未授权实施。本次安排不改变实施阶段的[正式文档独立审计](../../../AGENTS.md#L48)。 |

### 9.2 未决

没有需要另开讨论的产品选项。§9.1 区分了讨论结论和本稿补充的工程细节，整份提案尚待用户确认。实现负责人在实施前按当时 HEAD 核对版本占用及源码落点，按实际生成结果填写目录指纹。若需改变判据、契约或时序，在动手实现前修订提案并由用户重新确认。

## 10. 实施顺序

1. **确认后串行准备。** 核对 HEAD、版本源、观察保留、重验和探针入口。将 §4 的接受与拒绝矩阵、四组成功文本和失败示例固化为测试输入，确认旧全屏行为可作基准。
2. **接口确定后可并行开发。** 分别完成协议与 SDK、投影稀疏表与成本、裁剪编码内核、截图匹配策略、探针 App 合成场景。各自运行对应单元测试，验证折叠、字节、身份和数值边界。
3. **串行接入引擎。** 在同一工作位贯通 §5.2，核对租期、排队、提交、撤权与重放。随后可并行接入 HTTP/MCP 投影和 Windows 探针解析。覆盖 §8.1 反向对照及既有 `act`、`watch`、观察、快照预算回归。
4. **收敛并提交实现。** 更新单一版本源并生成、核验版本与目录指纹。仅将已实现行为同步至正式文档。按[执行流程](../../process.md#L147)完成独立只读文档审计及必要修正、复检。主代理集中执行两份全量测试脚本。确认通过后先提交实现与文档，提交说明含审计结论。若提案此前尚未纳入版本控制，同次纳入原稿，仍标明“提案，未实现”。
5. **同一实现提交构建。** 在干净工作树执行 `./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`。用同一源码执行 `./scripts/build-host-tools.ps1` 替换 Windows `build/mcp-probe.exe`，再执行 `./scripts/build-host-tools.ps1 -VerifyOnly` 核验主机清单。两份清单与实际产物均符合 §8.2 后才进入部署。
6. **串行实机验收。** 主代理以同签名手机单 APK 覆盖安装，保留私有数据和手机 HTTP MCP。单独构建并安装测试用探针 App。核实双端口 `adb forward`，以本次新构建的 Windows 探针独立验证手机 HTTP MCP。在 `com.mobileuse.probe` 内完成 §8.2 最小实机闭环及收尾。分列磁盘替换、独立进程结果、依赖方状态，依赖 Agent 的配置和重连由用户处理。
7. **单独归档提交。** 按[归档顺序](../../process.md#L193)移至 `maintenance/proposals/implemented/snap-node-and-region.md`，重写并检查所有相对链接，头部写真实实现提交全哈希和日期。填 §11 与同名验证记录，列明偏差、未执行项和原因。部分实现标明缺口。仅当验证结论变化时更新 `maintenance/status.md`，最后单独提交归档。

## 11. 实现结果

### 11.1 已落地

实现提交 `fb5a6c1804740e2d02829566fb96d5f8df2120d7` 采用 R4。发布物、主机测试与逐项实机结果见[验证记录](../../verification/snap-node-and-region.md)。

| 提案条目 | 落点 |
| --- | --- |
| §4.1–4.2 请求、组合与分区 | [requests.go](../../../internal/protocol/requests.go) 的 `DecodeSnap`、`SnapRequest.Validate`、`SnapRegion.BoundsFor`、`DecodeCropBounds` 和 [encode.go](../../../internal/protocol/encode.go) 的 `SnapRequest.Encode` 共用约束。保留显式 `strict=false`，区分 O 专用目标和 O/P 通用目标。 |
| §4.3、§5.1 折叠范围与留存 | [snap.go](../../../internal/observation/snap.go) 的 `visitCrops`、`foldedCrop` 按最终折叠叶、原 B 与逐边 10% 上限归集。[read.go](../../../internal/observation/read.go) 的 `SnapshotCostAndCrops` 按先序计费。[capture.go](../../../internal/engine/capture.go) 的 `publicCandidate` 将非空变化随每份候选的 `Projection.Crops` 绑定。 |
| §4.4–4.5、§5.3 严格读取 | [snap_strict.go](../../../internal/engine/snap_strict.go) 的 `verifySnapNode` 在当前工作位只采一次树并调用 `Preview`。[matchActTargetWithOptions](../../../internal/engine/act_revalidation_policy.go) 在双向筛选前应用截图策略，限 Tier 1–4。自身框与选区分别双向核对 95%，成功仍取旧框。[verifySnapContent](../../../internal/engine/snap_content.go) 按来源检查字段，三类数字例外须有独立的同条目依据。 |
| §4.7、§5.2 取位、复探和提交 | [snap.go](../../../internal/engine/snap.go) 的 `admitImageRead` 取位后重验引用。[resolveSnapCrop](../../../internal/engine/snap_region.go) 区分丢失的树、缺失的节点与无效框。`runSnap` 在读帧、编码后调用 `verifyImageGeometry`。`commitSnap` 与 [freezeWorkLocked](../../../internal/engine/retirement.go) 使用同一撤权、取消、到期分类。全程不派发输入、不认领或发布 O。 |
| §5.4 图像 | [imageEncoder.EncodeCrop](../../../cmd/device-service/main.go) 接入 [EncodeCrop 与 encodeFrame](../../../internal/imaging/imaging.go)。验证完整 Raw/PNG，保留行跨度裁剪，再等比缩至长边最多 1024，一次 JPEG 80 编码。缺少局部编码能力即失败。 |
| §4.6、§6.1 SDK 和 MCP | [ImageMeta.UnmarshalJSONFrom](../../../internal/protocol/decode_response.go) 解析 `image.crop`。[Client.Snap](../../../internal/client/client.go) 用 `validSnapImage` 按请求验收。MCP [schema](../../../internal/mcp/schema.go)、[prepareCall](../../../internal/mcp/server.go)、[renderImageV4](../../../internal/mcp/result_text.go) 同步参数与结果。全屏省略选区，局部只在顶层成功图出现，文本在 `rot` 后、`at` 前输出。 |
| §6.5 发布和说明 | [版本源](../../../release/versions.json) 更新为 `0.88.0 / 63 / 93`，同步生成文件、[正式契约](../../../docs/interface.md)、[MCP 说明](../../../docs/mcp.md)、发布与接入文档、两份 README 和[调用指南](../../../skills/mobile-use/SKILL.md)。14 个工具，目录 SHA-256 为 `222957900295eb9a791523ffe2892ab8bfcbe89e7c375628f3b1a050ed38ff33`。 |
| §8.1–8.3 验收 | [SnapFixtureActivity.Driver.onReceive 与 report](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/SnapFixtureActivity.java) 提供受控布局。[snapRun.check](../../../scripts/mcp-probe/snap_suite.go)、[checkSnapDelivery](../../../scripts/mcp-probe/snap_result.go) 和 [v4Parser.decodeImage](../../../scripts/mcp-probe/result_v4.go) 验证几何、色标、交付与排队。OnePlus 三种结果模式各 47 项符合预期，另测稳定采样和控制 App 的用户 STOP。 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| §5.1 临时区间 | 先索引最终 compact 叶，再先序遍历完整树。遇到折叠叶就直接在其互斥子树内归集，省去逐节点存区间及复制后代列表。额外遍历线性，只有扩展项随 O 留存。深链与宽树计数、历史候选和成本边界见单测。 |
| §6.1 文件分工 | 原 HTTP 路由已经转交完整解码请求，直接以路由测试约束。沿用现成的 `probeActNodeWith`、`Preview` 和节点矩形类型，将截图判断拆入独立文件，避免改动动作入口、公开树和其他工具的图片协议。测试页沿用同包合成卡片、计数和方向控制方式，独立布局便于精确构造 1px 边界。 |
| §8.1 证明边界 | 未在匹配器循环内部植入逐指令暂停点。中断测试在取树、临时投影、读帧、编码与提交边界进行，匹配器另测取消检查与预算。原 O 淘汰由引擎夹具精确控制，HTTP 和实机分别验证并发取位与出队失效。全量脚本各执行一次，首跑失败经修正后复测受影响包和分组，避免靠反复全跑取结果。 |
| §8.2 撤权与收尾 | 自动套件 F 使用 `end` 从另一路径撤权。另在独立虚拟屏会话触发控制 App 用户 STOP 并核实 `user_stop`，分别记录。两条转发在部署前已归属目标手机，核对后保留原映射。依赖 Agent 配置与重连按范围由用户处理，未执行。 |
| §9–10 审查 | 用户在确认实施时明确要求跳过独立文档和实现审查，均由主代理自查，未委派。已核对实现、版本、工具指纹、正式文档边界与链接。此安排仅适用于本次实施。 |

---

## 附：本提案不改变的事项

- 全屏 `snap(reference)` 的请求形式、实时读取时点、图片尺寸策略及无图重放行为。
- MCP 工具数量、观察树与 `inspect` 的公开字段、ref 语义、基线确认和 O 的消费资格。
- `act` 的目标重验、动作派发、重锚、数字规则与失败恢复。
- `watch`、`act(watch)`、随观察附图与动作视觉变化采样的范围和画质。
- 单工作位、只读队列容量、原始帧与交付预算、STOP 独立撤权和设备收尾规则。
- 正式手机单 APK 的发布形态、测试 App 与生产包的隔离、依赖 Agent 的配置和重连责任。
