# 提案：分开报告树与画面变化，移除观察级 visual 和 hint（契约 54）

状态：已实现（实现提交 `1a3332af624926653baec42bb436bda1ab6be77d`，2026-12-17）。
[实现结果](#11-实现结果) · [验证记录](../../verification/tree-and-visual-change-separation.md)。§0–10 保留决策时的计划和基线口径，验收范围以 §11 为准。
基线提交：`03f9776ce6d3ac1e12ad7f9540959f26f2509d06`（分支 `master`，`2026-12-17`）。
适用范围：所有返回 `Observation` 的入口，`act` 的双轨缩略图采样，HTTP 客户端、MCP 三种结果模式、发现指引、Skill、独立探针与发布交付。
影响范围：`release/versions.json` 及生成文件，`android-control/`，`internal/{device,android,imaging,observation,engine,protocol,mcp}`，`cmd/device-service/`，`scripts/mcp-probe/`，相关测试、`skills/mobile-use/SKILL.md`、`docs/`、`README.md`、`README.zh-CN.md`（分工见 §6）。
契约（`/api/*` 字段与 `contract_version`）：改变。拟由 [版本源](../../../release/versions.json) `0.74.0 / 53 / 77` 升至 `0.75.0 / 54 / 78`（发行号 / 契约号 / Android versionCode）。删除 `Observation.visual` 和整个 `Observation.hint`，新增可选非空、非 nullable 的 `visual_change`。MCP `obs` 行将 `change=` 改为 `tree_change=`，移除 `visual=`、`hint=`，新增 `visual_change=`。请求结构不变。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对，重点为 §1.2 的观察、重验、采样和投影路径及 §6 的版本与发布入口。

---

## 0. 摘要

无障碍树相同，画面可能已经缩放或平移。视频持续播放时，即使点偏了，画面也可能大幅变化。
保留 `tree_change`，在 `act` 常规成功交付树时按需报告两次缩略图的差异程度 `visual_change`。虚屏优先读现有渲染器，主屏和虚屏降级走流式截图。
删除观察级页面分类和工具建议。调用方结合任务目标和证据选择是否截图、等待或继续，任何等级都不触发工具建议。
首版只比较两个时点，不识别持续运动，不维护历史画面，不推断动作成败或变化原因。

## 1. 问题

### 1.1 现象与代价

本项分诊为**契约与采样策略取舍**。现行 [接口约定（基线 L549-L552）](../../../docs/interface.md) 允许树不变时建议截图。用户提供的五类场景说明这套信号难以回答下一步决策所需的问题。下表是需求来源，尚未用新算法复测。

| 场景 | 树能看到什么 | 还缺什么证据 |
| --- | --- | --- |
| X 图片缩放 | 树可能不变 | 视口是否明显变化 |
| X 图片拖动 | 树可能不变 | 画面是否平移 |
| 小黑盒图片缩放 | 树可能不变 | 是否还有可见缩放差异 |
| 小黑盒价格图切换 | 折线和高亮可能不入树 | 图表区域有无可检测的变化 |
| 网易云音乐切换罗马音 | 可能只看到时间文本更新 | 歌词区是否变化，旋转封面也可能干扰 |

把树未变当作失败可能导致重复手势或把开关切回去。每次补图又有成本。[设置页历史样本](../../verification/tool-call-latency-20261210.md#L41-L45) 中单次 `snap` 的手机 HTTP MCP / 裸 HTTP p50 分别为 246.9 / 273.5 ms，尚未计模型读图。没有现成数据证明删提示会减少多少次调用。

### 1.2 证据链

1. **树与基线。** [act.go:379-409](../../../internal/engine/act.go) 将认领的 O 传给常规后观察，并区分撤权、树失败和动作事实。[capture.go:488-496](../../../internal/engine/capture.go) 比较前台、几何与两层树内容；[同文件:536-624](../../../internal/engine/capture.go) 按提交时仍可用的基线和留存预算选择 delta，最后才能判定 `matched_base`。空 delta 相对指定 full 基线，未必相对上一个 O。
2. **树分类和提示。** `03f9776:internal/observation/visual.go:80–145` 用单帧文字、控件、原始类名和收敛质量分类。[capture.go:697-746](../../../internal/engine/capture.go) 做去重和建议，[act.go:413-425](../../../internal/engine/act.go) 再按滚动结果抑制建议。历史记录有[冷启动稀疏页命中](../../verification/signal-precision-schema-slimming-and-diagnostics.md#L127)和[相机预览面未入树](../../verification/observation-change-loading-and-snap-hint.md#L59)的实例。删除提示会损失部分原始进度条和未收敛线索。
3. **接入与调用方。** [responses.go:633-635](../../../internal/protocol/responses.go) 与 [decode_response.go:482-518](../../../internal/protocol/decode_response.go) 使用 `tree_change`。[result_text.go:1039-1047](../../../internal/mcp/result_text.go) 缩写成 `change`，[探针:1200-1255](../../../scripts/mcp-probe/result_v4.go) 按旧列解码。现有 [视觉证据说明（基线 L145-L167）](../../../internal/mcp/schema.go) 和 [等待说明（基线 L394-L410）](../../../internal/mcp/schema.go) 已引导调用方按目标选择工具，普通文本[省略 quality（基线 L151）](../../../internal/mcp/result_text.go)。
4. **输入时序。** [act.go:152-207](../../../internal/engine/act.go) 先取位和认领，再重验。[普通入口与 key（基线 L669-L745）](../../../internal/engine/act.go) 已在读树或前台前探测显示，[手势（基线 L551）](../../../internal/engine/gesture.go)和[滚动（基线 L1874）](../../../internal/engine/scroll.go)复用普通入口。主屏[探测结果带 SFID（基线 L386-L402）](../../../internal/android/device.go)。[派发（基线 L2116-L2131）](../../../internal/engine/act.go)使用重验坐标，[最终授权（基线 L100-L136）](../../../internal/engine/ui_execution.go)不重新定位按钮。把截图插在重验后会增加坐标过时风险。
5. **两条图像来源。** [VirtualDisplayRenderer.java:313-365](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayRenderer.java) 在 GL 线程更新纹理并递增消费计数；[着色器（基线 L52-L60）](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayRenderer.java)仅取一次纹理样本。[桥接显示守卫（基线 L352-L375）](../../../android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java)及 [Shizuku 截图（基线 L289-L300）](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java) 提供另一条路径。[后观察附图（基线 L262-L343）](../../../internal/engine/capture.go)已有目标复核和时距校验，失败可保留树。

### 1.3 为什么直觉会出错

- 从历史 O 到动作之间可能隔着模型思考时间。树比较沿用该 O，像素比较另取靠近动作的前帧。两者时间窗不同，不能相互推导。
- 旧草稿的分块均差判据有两个反例。在 90 像素块内，3 点各差 200 就能使块均差超过 6，跨两块的 6 点会报 `minor`。全屏各差 6 还会报 `major`。改用有噪声下限、有单点上限的全图权重。
- `1080×2400 → 72×160` 时，每个输出像素对应 15×15 原像素。一次 [GL_LINEAR](https://docs.gl/es2/glTexParameter) 插值可能跳过整条细线。讨论时的理想坐标模拟中，白底黑色水平线长 810px、宽 2px、纵移 45px，15 种行偏移中单次采样只在 2 种看到差异，盒式平均在 15 种看到差异。这是采样反例，不能当作实机检出率。
- [SurfaceTexture](https://developer.android.com/reference/android/graphics/SurfaceTexture) 更新可跳帧。消费序号相等只说明渲染器未消费更新帧。高帧率也无法区分视频、局部光标和真实手势。把运动区域排除可能把视频缩放本身滤掉。

## 2. 目标与非目标

- 首要目标是用稳定的词义分别报告树变化和采样差异，次要目标是减少无谓读图与重试。后者由任务级数据评估。
- 所有观察统一删除 `visual` 与 `hint`，包括首次打开、冷启动、等待终帧、滚动和错误交付。保留 `quality` 的结构化表达及普通文本省略规则。
- 不新增请求开关、工具、持续运动识别、`motion` 字段、背景采样、文本区域掩码、页面类别或替代建议字段。不把像素用于输入授权、等待完成、执行结果、滚动位移、恢复或 O 的可用性判断。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 最小改动 | 只改列名和指引 | 无额外采集 | 无法看见树外变化，旧建议仍可能诱发多余调用 |
| R2 限定手势 | 仅缩放、拖动等抓双帧 | 普通点击没有开销 | 普通 ref 点击切图表或歌词时没有前帧 |
| R3 单轨 | 两种显示均用截图 | 路径少，每次合资格动作要启动截图进程 | 虚屏也承担完整截图延迟 |
| R4 双轨，选定 | 前帧靠近重验，后帧按需，同轨比较，移除建议 | 维护两种降采样和比较门禁 | 动画可能干扰，主屏仍有前帧成本 |
| R5 增加运动分析 | 额外采样或保存短期历史 | 增加延迟、常驻 GPU 工作或像素留存 | 运动区域也可能是目标，错误降级会漏报 |

R4 保留普通点击覆盖，虚屏可复用现有纹理。首版接受自然运动产生的大差异。仅当任务对照证明它持续造成误判时，再单独讨论运动分析。

## 4. 判据

### 4.1 观察字段与投影

`Observation` 顺序为 `status id origin revision captured_at actionable_until quality screen foreground tree_change visual_change tree missing image error`。空可选项省略。在观察对象本层显式检查并拒绝已删除的 `visual`、`hint`，包括值为 null 的情况。沿用[已移除成员检查方式（基线 L106-L120）](../../../internal/protocol/decode_response.go)，其余未知响应成员保持[前向兼容（基线 L10-L17）](../../../internal/protocol/decode_response.go)，不递归封禁同名字段。`tree_change` 和 `visual_change` 一旦出现，严格拒绝 null、空串、错型和闭集外值。

- `tree_change` 只在常规 `act` 成功并交付树时按现行顺序裁定。同前台、同几何，忽略 Ref，紧凑树与完整树均相等为 `unchanged`，仅紧凑树相等为 `detail_only`。其余若最终采用空 delta 则为 `matched_base`，否则省略。
- `visual_change` 的 `unchanged` 表示可比样本未达到显著变化阈值，`minor` 和 `major` 分别表示较小和较大的有效变化面积。`unknown` 表示符合输出条件但没有可靠的可比证据。省略表示本次不适用或没有进入比较路径，不代表静止。
- `result v4` 的列序为 `obs [O] [status=…] [fg=…] [at=…] [tree_change=…] [visual_change=…] [screen=…] [rot=…] [missing=…]`。只改观察行。保留节点 `hint`、`delta.set.hint` 的三态、`inspect`、`readOnlyHint` 和 `recovery`。对仍解析旧列的客户端属于破坏性变更。

示例（只摘取观察行）：

```text
obs O101 tree_change=unchanged visual_change=major
obs O102 tree_change=detail_only visual_change=minor
obs O103 tree_change=unchanged visual_change=unknown
obs O104 tree_change=matched_base
```

### 4.2 采集和发布条件

1. 仅生产 `act` 在认领 O 后有资格采前帧，排除 `text` 且 `EffectiveAutoSubmit()==false`。纯写入完全不适用，前后帧均不采，即使树相同也省略 `visual_change`。服务组装注入采样器。静态拒绝、未取位、认领失败和非 `act` 不采。重验最终失败可能已经付过前帧成本，但绝不交付视觉信号。
2. 必须是 `outcome=executed` 的常规后观察，带可发布的树，且前一个 O 与后树通过现有 `sameForeground` 和 `sameScreenGeometry`（[capture.go:748-775](../../../internal/engine/capture.go)）。有树但请求的图片失败仍可比较。无树、重验交付、复合文本部分执行、撤权和冻结不出。`act(watch)` 仍先完成既有连拍，后续只比较常规后观察，不用分镜替代样本。
3. 在上述条件下，紧凑树相同、仅极小被动文本变化、`pinch` 或 `double_tap` 四者满足任一项才尝试比较。`swipe` 与 `scroll` 没有手势特例。一般树变化跳过后帧。最终 `matched_base` 一律省略，优先于上述条件。锁外不知道最终基线时允许已有一次候选比较，提交时丢弃，不为节约一次采样提前固定基线。
4. 极小文本只决定是否比较。展开历史链，紧凑树同构，忽略 Ref 后仅 1–2 个非 Context 的无动作 `RoleText` 叶只有 Label 改变，其余字段全部相等。按两帧各自的 Ref 在对应完整树唯一定位，前后裁屏矩形均正面积且各小于屏幕 5%，任一不确定就不命中。禁止按两种树的遍历位置猜测对应关系（[折叠与提升（基线 L205-L229）](../../../internal/observation/read.go)）。不识别时间字符串，不排除任何像素。
5. 已进入比较但前帧缺失时直接给 `unknown`，不再采后帧。来源、显示代次、SFID、原始尺寸、旋转或缩略图几何无法确认一致，样本非法、超时、过旧或渲染状态不可信均给 `unknown`。两帧各自至少 99.5% 像素满足 `max(R,G,B) ≤ 2` 也给 `unknown`。单侧黑按普通差异处理。若触发现有显示失效、工作撤销或树提交拒绝，仍按原路径退出。

### 4.3 按全图有效面积分级

对同轨且同几何的 RGB888 样本，令 `N` 为全部缩略图像素数。每个像素取三通道绝对差最大值 `d`。按以下整数公式计算，乘法使用 64 位，不预先截断百分比。

```text
S = sum(clamp(d - 10, 0, 22))
D = 22 * N
S * 250 < D    → unchanged    (R < 0.4%)
S * 10  < D    → minor        (0.4% ≤ R < 10%)
其余            → major        (R ≥ 10%)
```

`R=S/D`。`d≤10` 无贡献，`d≥32` 为完整一票。`72×160` 时分别需要至少 47 和 1152 个等效整票。网格数量、位置、帧率、文本和触摸点不参与分级。对比度较低但覆盖全屏的变化仍可能报 `major`。§8 单独检查这种情况。

### 4.4 调用方决策

替换 [ServerInstructions 的旧提示说明（基线 L231-L237）](../../../internal/mcp/schema.go)，结合已有视觉证据章节精简去重。建议文案如下，`act`、`snap`、`wait_for` 描述和 Skill 同步保留关键边界。

> Tree changes describe accessibility content. An empty delta matches its named base. The screen may still look different.
> visual_change compares sampled appearance around an action. unchanged means no significant difference was detected. minor and major describe the extent of differences. unknown means comparison was unreliable. An omitted field gives no comparison.
> Playback and animations can change the screen independently. Neither signal proves success or failure. Never repeat an action based only on these signals.
> Use snap when the next decision needs visual detail you lack. If expected content is missing or loading, use wait_for with a meaningful readiness condition. A sparse or stable tree alone cannot establish readiness.

任何等级都不自动建议截图或等待。任务要读取价格曲线时，即使 `unchanged` 也可能需要看图；只需确认树上音量值时，即使视频导致 `major` 也可以结束。

## 5. 算法

### 5.1 时间轴与提交

```text
静态检查 → 取唯一工作位 → 认领 O → 进入既有重验循环
  每次尝试先复核授权，按原路径 ProbeDisplay
  第一次探测通过且有采样资格时，借用本次 SFID 取得前帧（锁外）
  复核工作、期限、代次 → 实时读树或 key 前台 → 正常目标证明
  如按原规则需第二次尝试，丢弃第一次前帧，不追加采样
  重验失败 → 原零派发出口，无视觉信号
  重验通过 → commitActDispatch → 原派发门禁 → 派发
非 executed → 原分支
executed → 可选 act(watch) → 常规后观察
  ProbeDisplay → settleCapture → 可选读源图、复核目标、编码及刷新树
  树失败 → 原失败或只读图分支
  锁外按 §4.2 计算候选资格，按 §5.2 取后帧并比较
  锁外构建基线候选 → 短锁重验并选定实际基线和留存计划
  按原规则定 tree_change，matched_base 清除视觉候选
  通过全部提交门禁才发布 O 与两个可选字段 → 锁外记录
```

前帧属于本次调用的临时材料。第二次尝试若最终符合比较资格，因前帧丢弃返回 `unknown`。同一次重验用已有帧重锚成功可以沿用原样本。采样期间不提交 `auto_recovery`，不进入 `dispatch`，不在重验通过至派发之间插入视觉 I/O。主采集入口仍各自执行原有显示探测，不跨前后观察复用 SFID 作为授权。比较采用 §1.2 所述树内容，提交时以实际选中的 delta 裁定历史命中。

### 5.2 双轨采样

1. 复用认证桥接和 `DisplayInputGuard.acceptsDisplayRequest`，新增 `visual_sample`。所有请求带本次探测的十进制 uint64 `sfid`，按截图路径绑定 `app_instance`、`create_command` 和传输代次。`command` 为固定次序 ASCII `track=auto&max=160&since=0&w=1080&h=2400&rot=0&until=123456789`。`track` 限 `auto/renderer/screencap/geometry`（最后一种只复核几何），`max` 32–256，`since` 为 uint64，宽高 1–16384，旋转 0–3。`until` 为本机开机以来含休眠的绝对截止毫秒（正 int64，Go 设备端 CLOCK_BOOTTIME 与 Android elapsedRealtime 同基准，不能取得时跳过采样）。只允许 `renderer` 带非零 `since`。拒绝重复、多余、越界参数。单次请求超时 1–2000 ms，stdout ≤256 KiB。超时回执仅允许空负载，错误不夹带像素。
2. 前帧 `auto` 在非主屏、旋转 0、代次和尺寸匹配时优先渲染器。无首帧、ImageReader、EGL 异常或 GL 等待超时时，仅在守卫仍通过、请求有效且预算足够时于同一请求内降级到截图。主屏及非零旋转直接取截图。后帧锁定前帧轨道，快轨失败即 `unknown`，不抓一张无法比较的跨轨截图。
3. 虚屏将一次性读取投递到现有 GL 线程，核对 active generation、attached、有效首帧和最近消费状态。记录消费失败，直至同代次下次成功更新才恢复可信。健康且同代次、`since == frame > 0` 可返回同帧标记，Go 先对前帧执行黑屏守卫，再决定 `unknown/unchanged`。其余按纹理变换矩阵绘制到离屏 FBO，翻转回顶到底 RGB888。按 §9.2 对照单次线性采样和分级缩小，候选默认每级宽高各至多缩小两倍，末级到目标尺寸。恢复预览所需 GL 状态，EGL 销毁时释放附件。到期任务跳过或丢弃迟到数据，不等待 GL 清理。无常驻缩略图或额外消费循环。
4. 截图轨经现有 AIDL `run("screenshot_thumb", "<sfid> <max>", …)` 调固定 `/system/bin/screencap -d <sfid>`。只接受 16 字节小端头、格式 1/2、匹配的尺寸、≤1600 万像素且含头 ≤24 MiB，先用宽整数验限。按 [outputSize（基线 L179-L197）](../../../internal/imaging/imaging.go) 等比不放大，按 [boxResampleSource（基线 L347-L400）](../../../internal/imaging/imaging.go) 的整数分区与取整逐行平均 RGB。工作缓冲按源行和目标行分配，另计结果及管道内存。严格校验 EOF 和退出码，超时中止读取并有界清理子进程。
5. 截图轨前帧可用且已有附图请求时，在原 `readImage` 紧邻前后各做一次只读几何复核（见下），即使后续树判据不触发，也可能付出复核成本。两次均通过后，截图轨后帧复用 `act(image=true)` 已过目标、尺寸和图树时距校验的原始源图，使用 Go 同公式缩小，不比较 JPEG。若已请求图但无可信源则报 `unknown`，不为补偿失败再抓图。虚屏渲染轨仍读同轨。独立截图采样沿用目标前后 SFID 核验，额外复核计入采样预算。前后绑定不一致丢弃视觉证据；原路径自身的显示错误仍按原规则处理。
6. 像素采样采用 `MUVS` v1 固定头，所有多字节数小端。0–3 魔数，4 版本 1，5 来源（1 渲染器、2 截图），6 标志（只允许 bit 0 同帧），7 保留零，8–15 帧号 uint64（渲染器正值、截图零），16–23 原宽高各 uint32，24–27 缩略宽高各 uint16。普通负载恰为 `宽×高×3` 字节，按行 RGB888。同帧标志仅限同代次渲染器后帧且序号与请求非零值相等，负载为空。Go 严格验证总长、枚举、尺寸与期望输出、请求绑定及帧号，拒绝截断和尾随字节。

**实时几何证据。** [显示探测（基线 L266-L269）](../../../internal/device/types.go)仅提供存在性与 SFID，[树采集（基线 L1243-L1249）](../../../internal/engine/capture.go)又会写入会话几何。主屏旋转[不更换授权代次（基线 L1238-L1254）](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java)。故两轨均由 App 在取样前后按守卫绑定的逻辑屏实时查询 DisplayManager，主屏取 DEFAULT_DISPLAY，虚屏按创建代次映射当前 id，读取有效性、真实宽高与 getRotation()（参照[虚屏读数（基线 L364-L372）](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java)，只读，不调会产生生命周期副作用的方法）。两次均须与请求一致，同帧快路径同样复核；实际旋转非零不得读渲染轨。仅核验通过才返回成功，不能用请求值回填实测值。截图轨复用原图时，`track=geometry` 仅执行一次上述实时核对，成功为空负载，不返回 MUVS，不读像素；其余轨道拒绝空成功回执。两次复核各自绑定同一屏和请求几何。缺读、失配（含同尺寸 180° 旋转）或预算不足仅使视觉证据无效，不改变原附图和输入授权规则。两次读数不能排除间隔内转动后又恢复。

### 5.3 失败、撤销与时限

| 情况 | 行为 |
| --- | --- |
| 单次采样失败或子预算用尽 | 不以视觉失败拒绝输入或更改原动作结果。原工作仍有权时继续，符合 §4.2 才输出 `unknown` |
| 前帧期间 STOP、会话撤权 | 停止采样，走原重验撤权出口，零输入派发，已认领 O 不归还 |
| 已派发但回执不完整 | 保持 `uncertain` 或原复合动作出口，观察不能补证执行 |
| 已确认执行，后帧期间撤权 | 丢弃候选，沿用 `executed_revoked` 路径，无新观察。工作已冻结时服从已有冻结结果 |
| 传输断链、原探测失败、显示代次变更 | 执行原有断链、撤权或拒绝规则，不能作为单纯采样失败吞掉 |
| 剩余预算不足、图树间隔过长 | 先放弃可选采样。原工作期限、树龄、附图时距或留存门禁失效时原判据优先，不保证一定发布 O |

采样使用工作上下文的子期限，不续租、不重置重验或收敛计时。每次采样以 §6.2 上限、工作剩余时间及后帧树龄剩余时间的最小值为界，并预留提交时间。获取前后和发布前分别重验，取消只中止自身等待。STOP 不等待连接、日志、GPU、管道或物理命令撤回。

**串行通道的退出。** [App 桥接只有一个执行线程（基线 L121-L129）](../../../android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java)。[普通管道调用（基线 L593-L607）](../../../android-control/app/src/main/java/com/mobileuse/vnext/ShizukuPrimitive.java)会同步等待 Binder 并分别追加读取宽限，[Go 关闭数据连接（基线 L595-L598）](../../../internal/android/shizuku/listener.go)不能保证对端已结束。视觉原语按同一绝对截止时间和请求剩余时限取较早者，排队、守卫、GL、降级、AIDL、管道、复核和回传均扣减，不逐段重置，不套用普通管道的额外宽限。复用原图的两次几何检查共用后帧额外预算，原图读取仍按原期限执行；若原图读完已越过视觉截止点则放弃复用。

可能阻塞的 Android 调用采用单个在途、无队列的受限辅助任务，串行线程只等剩余预算。数据连接取消或到期后停止接纳该请求的新阶段，关闭可关闭的管道，释放串行线程并丢弃晚到结果，不等 Binder 或进程物理退出。旧辅助任务未退时新视觉请求快速失败，普通重验和 STOP 不依赖辅助任务。不得为每次超时无限增开线程，不改变普通截图等待策略。

## 6. 实现方案

### 6.1 接口与文件

| 文件或包 | 拟改动 |
| --- | --- |
| `internal/device/types.go`、`internal/imaging/visual_diff.go` | 定义采样选项和只读样本、严格解帧、源图缩小及纯函数差分。设备类型不做 I/O |
| `android-control` 的 `VirtualDisplayRenderer`、`ControlService`、`SelfDeployShizuku` | 注入只读采样回调，按代次管理 GL 资源，不暴露显示写权限 |
| `AppShizukuBridge`、`ShizukuBridgeRules`、`ShizukuPrimitive`、`ShizukuUserService`、`ShizukuServiceRules`、新增 `VisualThumbnailSampler` | 校验、超时、轨道选择、流式缩小及 JVM 测试。保持 AIDL 事务表 |
| `internal/android/shizuku/{bridge,listener}.go`、`internal/android/{shizuku,device}.go` | 增加原语、大小与超时校验、传输代次和显示绑定，保留原请求串行通道 |
| `internal/observation/{visual,read,match,doc}.go` | 移除只为观察分类存在的逻辑，增加极小文本检测。保留 [match.go:415](../../../internal/observation/match.go) 复用的 visualKnownDefaultState（`03f9776:internal/observation/visual.go#L325-L335`） 等共享语义，移到合适文件 |
| `internal/engine/{engine,act,capture,visual_change}.go`、`cmd/device-service/main.go` | 注入 `VisualSampler`，控制时序、预算与发布。删除 `VisualKind`、旧分类去重、`observationHint` 和滚动提示抑制，保留 `inferScrollEffect` 及其提交 |
| `internal/protocol/{responses,decode_response}.go` | 显式拒绝观察级旧键，删除旧字段、常量、校验器，新增四值与严格编解码，核对客户端解码 |
| `internal/mcp/{result_text,schema}.go`、`skills/mobile-use/SKILL.md` | 更新字段登记、列序、回退与发现说明，刷新目录指纹及一致性测试 |
| `scripts/mcp-probe/{result,result_v4,tree_body_consistency}.go` | 更新观察视图和独立闭集校验，拒绝旧观察列。保留[节点 hint 解析（基线 L876-L877）](../../../scripts/mcp-probe/result_text.go) |

### 6.2 配置与取值

以下均为本提案建议的内部初值，调用方不能指定。主代理在 §8 标定，公开判据或时序调整须按 §9.2 重新确认。

| 取值 | 理由与边界 |
| --- | --- |
| 长边 160px；强度 10/32；面积 0.4%/10% | 控制传输、抑制弱噪声和孤点。按 §4.3 检查边界 |
| 黑色通道上限 2，比例 ≥99.5% | 防止将接近全黑的不可读画面当作可靠静止 |
| 1–2 个文本叶，各 <5% | 限制触发范围，不决定分级 |
| 每次样本含复核与降级合计 ≤2s，GL 等待 ≤150ms，工作和后帧树龄分别留 250ms 余量 | 仅是最坏等待上限。扣除余量不足 1ms 就跳过。后帧另要求读图与树读取起点之差的绝对值不超过现行 `ImageMaxSpan`（[默认 3s（基线 L256-L257）](../../../internal/engine/engine.go)）；前帧不以动作持续时间判过期 |

### 6.3 日志与可观测性

拟仅在锁外发受控调试事件 `observation.visual_sample`，每个采样阶段至多一条。复用[白名单（基线 L70-L121）](../../../internal/eventlog/log.go)中的 `operation_id`、`stage`（pre/post）、`strategy`（renderer/screencap/image_reuse/unavailable）、`reason`（sampled/same_frame/black/timeout/invalid/budget）、`ms`。采样诊断不证明已发布，实际等级以响应为准。禁止像素、坐标、哈希、树、内容、命令、原始错误与密钥进入日志、错误消息、账本或清单。

### 6.4 与既有不变式的关系

| 不变式 | 保障 |
| --- | --- |
| 唯一执行权威、单向消费 | 采样在原工作位内，App 只读图，Go 引擎裁定。不得新增工作队列、认领、派发或重试输入 |
| STOP、条件提交、短锁 | 锁外采样与计算，锁内沿用原会话、代次、工作、终态、期限、基线和留存门禁。迟到材料不发布 |
| 事实分层、严格接入 | 不改变 `outcome/effect/text_input/auto_recovery/act_watch/recovery`。不在 `status(P)` 或重复 P 中重放观察，不给 O 附加可复用像素 |
| 文档、版本、发布 | 仅版本源手改，正式文档独立审计，按清单核验，主代理执行全测和实机交付 |

### 6.5 契约与文档影响

按 [发布约定（基线 L31-L40）](../../../docs/release.md) 更新版本源及冻结基线，运行 `scripts/generate-version.ps1` 和 `-Check`。发布清单记录实际构建提交。更新 `docs/{interface,mcp,architecture,client,integration,benchmark,control-protocol,phone-operations,release,runbook}.md` 中受影响的契约、示例、版本和目录指纹，以及两份 README 的 [英文（基线 L190）](../../../README.md)和[中文（基线 L190）](../../../README.zh-CN.md)示例。保留 `result v4`、`tree v5`、`inspect v3` 头，调用方须按契约 54 同步解析器，不能仅凭文本头兼容旧列。

## 7. 预期效果与能力边界

### 7.1 能治什么

当树证据有限时提供独立的变化量信号。调用方可按任务选择核对画面、等待明确条件或继续。取消由变化等级直接诱发工具调用的服务端建议，避免集中维护滚动、加载、历史基线、附图和提示之间的联动规则。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 视频、旋转封面或广告让点偏和点中都报 `major` | 两个时点无法分离背景运动与动作效果，动画区域仍参与全图统计 |
| 细折线、微小红点、低对比高亮漏报 | 缩小和面积门槛会丢信息。`unchanged` 不能排除业务状态改变 |
| 局部受保护、延迟加载、先变后恢复 | 双黑守卫不能识别局部遮挡，两个时点也不能还原期间或之后的变化 |
| 歌词切换时树结构同时大变，或前台切换 | 可能根本不触发比较。不能保证五类场景每次都有字段 |
| 冷启动、纯图首屏缺少原建议 | MCP 文本仍看不到全部原始进度和收敛线索。调用方需结合预期内容判断，静止中间页也可能满足稳定条件 |

### 7.3 成本

- 每个合资格动作至多一张前帧及一张按需后帧。一般跳转、重验失败也可能付前帧成本。虚屏快轨的毫秒级耗时只是待验证目标。`72×160` 一张 RGB 负载 33.75 KiB，另有帧头。同帧仅回 28 字节。
- [旧设备实测](watch-and-raw-capture.md#L30-L35) raw 截图 p50 为 140.7 ms，不能直接代替新路径端到端耗时。截图轨仍须读完整源流，减少跨桥传输，另有目标复核和计算成本。无图时至多两次额外截图，已有图的截图轨复用后帧。虚屏旋转或快轨不可用时同样支付降级成本。
- 非 `act` 无新增设备采集。每个动作至多两条调试事件。任务收益需连同调用次数、时延和误判一起看。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| Java / Go 共享合成向量 | 尺寸舍入、奇数边长、16 字节头、RGBA/RGBX、逐行缩小与 Go 同源输出逐字节一致。拒绝超限、截断、尾随、进程失败、错代次、错误轨道与非法同帧标记 |
| 差分 | 校验 d=10/11/31/32，面积阈值下方、等于及上方，零差、全屏差 6/11/13 分别为 unchanged/minor/major、六个强孤点、两侧近黑、单侧黑、同帧、跨轨、尺寸不符。使用非黑底隔离噪声测试。去掉强度下限或双黑守卫必须有用例失败 |
| 观察构建 | 1–2 个被动文本叶只触发比较，区域内像素仍计分。按钮、缺失映射、提升、拓扑变化、面积达到 5% 不命中。节点匹配和节点 hint 三态不变 |
| 引擎时序 | 用阻塞采样器与可控时钟证明前帧结束后才实时重验，期间移动目标不会按旧证据输入。覆盖第二次重验、重锚、key、手势、滚动、纯写入、撤权、冻结、采样超时与提交余量。把采样移到重验后应使顺序断言失败 |
| 采样通道与旋转 | 两轨及复用图覆盖实测与请求不符、同尺寸 180°、读数缺失、同帧时旋转，均不得报有效等级。模拟 GL 降级后 Binder 或管道阻塞、过期排队请求和迟到回执，超时后立即重验应能进入串行通道，不等待额外宽限或旧任务。重复超时无任务堆积 |
| 引擎发布 | 覆盖 §4.2 全矩阵、空 delta 候选过期改选 full、实际 matched_base 抑制、图失败有树、无树有图、复用源图、连拍及滚动 effect 独立。无有效前帧不读后帧。晚到候选不发布 |
| 协议、MCP、客户端及探针 | 所有观察路径不含旧两字段，旧观察键、错列序、非法枚举、null、显式空串和无树携带信号均拒绝。验证额外未知响应字段仍可读。覆盖 text/both/structured 一致、quality 分层、节点 hint 保留、发现说明及目录指纹 |

### 8.2 实机 / 系统级验证与发布交付

以下全部为实施期计划，由主代理亲自执行。本次提案修订不构建、不安装、不接入手机。

1. **手机交付。** 从干净实现提交执行 `scripts/build-release.ps1`、`scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`。核对目标设备、签名、版本、源码提交、APK 大小、SHA-256、契约和目录指纹后，以 `adb -s <serial> install -r build/release/control.apk` 单 APK 覆盖安装，保留配对和私有数据。启动控制 App 及手机 HTTP MCP。
2. **接入与最小闭环。** 按[运行手册（基线 L46-L58）](../../../docs/runbook.md) 核实设备和两条转发归属（18881→18880、18883→18882）。按 [AGENTS.md](../../../AGENTS.md) 第 26 条针对 Redmi / OnePlus 读取对应测试变量，用户级优先、进程级兜底，不跨设备试密钥。确认 `/health` 的 `release_version="0.75.0"`、`contract_version="54"` 及 `status` 准入。核验下表。若现场不可构造，如实区分替代页、未执行及原因。
3. **Windows 探针。** 同一源码提交运行 `scripts/build-host-tools.ps1` 替换 `build/mcp-probe.exe`，再以 `scripts/build-host-tools.ps1 -VerifyOnly` 核验主机清单。复核双端口转发和目标后，按[独立探针命令（基线 L75-L94）](../../../docs/runbook.md) 用新进程、两份清单和仓库外临时私有配置核验手机 HTTP MCP，要求 `RESULT PASS`，核对 14 工具、指纹、发现说明和受支持协议。三模式按实际执行分别记录，不能用一次默认模式证明全覆盖。用后删除临时配置并清理本次转发，密钥不得出现在命令参数、日志或记录中。
4. **交付边界。** 分列磁盘替换、独立进程验证、依赖方切换。依赖 Agent 配置和重连由用户处理。

| 核验项 | 口径和验收 |
| --- | --- |
| 双轨基础 | 两轨各用静态页、明显缩放或拖动页及普通跳转。受控静态应 `unchanged`，大片高对比变化应 `major`，普通充分树变化无额外后帧，历史命中无视觉字段。核对实际轨道、复用及降级，不能用降级成功代替快轨验证 |
| 细线与噪声 | 按 §1.3 的 1080×2400 白底合成向量，黑线 x∈[135,945)，上沿从 y=630+i 移至 675+i，厚 2px，i=0…14。每个偏移配一对不移动的静态样本，保证树不变。单次线性仅作对照。两轨分别以固定 15 个偏移为分母，移动要求 15/15 为 `minor` 或 `major`，静态要求 15/15 为 `unchanged`。`unknown`、省略、未触发、错轨、错误均单列且不计通过。设备尺寸不符时用等尺寸离屏测试向量验证对应采样链，注明与端到端实机的区别。实测时钟、光标、小进度条另列四值计数，检查是否出现 `major`。不达目标按 §9.2 处理 |
| 用户场景 | 分别记录 §1.1 五类，配对成功变化和边界/点偏样本，人工依据独立画面判断，列出树类别、比较触发率、四值、遗漏和干扰。播放中无操作效果也允许 `major`，不得从该值判成功 |
| 删除建议的影响 | 冷启动、首次纯图页、持续稀疏页、等待终帧和有图滚动均无观察级旧字段。核对新指引可见、等待及恢复契约不变。对可重复任务记录额外截图、等待、重复输入和任务结果；无真实 Agent 对照不声称减少调用 |
| 性能与异常 | 同机、同轨、同场景与旧版可比样本分别列样本数、前后帧与端到端 p50/p95、降级和 unknown 次数。快轨采样合计 p95 目标 ≤15ms。验证预览开关、旋转降级、采样超时后重验通道可用、STOP 和取消无迟到发布。主屏单列实际开销，不套用虚屏标准 |

### 8.3 记录

按[工程流程](../../process.md) 写 `maintenance/verification/tree-and-visual-change-separation.md`，分开列出实现、单测、实机、未覆盖项和原因。记录实际提交、环境、命令、统计、发布交付和审阅取舍，不入库原始图像、树、日志、个人信息与密钥。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 用户确认的方向 | 提供观察事实优先。取消 `Observation.visual` 与整个 `Observation.hint`，保留结构化质量和独立恢复。`minor`、`major` 均只提供信息 |
| 范围 | 双轨、按需后帧，不做持续运动识别、历史采样、文本掩码和新请求开关。调用指引进入 MCP 与 Skill |
| 送审与交付 | 修订后交独立只读子代理审阅，重大修订复检，收敛后交用户确认。实现期另做正式文档审计及默认三项交付 |

**初审取舍。** 采纳独立审阅者关于旋转证据、串行通道超时与固定验收分母的三项意见，避免同尺寸误比、可选采样拖住重验和缺证误通过。同步采纳旧键显式拒绝、纯写入省略、低对比边界和提案纳入版本控制四项建议，分别保留响应兼容性、区分不适用与缺证、补齐数值用例和满足干净构建要求。归档时在 §11.2 或验证记录保留取舍。

### 9.2 未决

- 由用户在实施前确认本稿具体判据与时序，尤其是 §4 的触发范围、强度和面积阈值、重验前采样及 §6.2 的预算。方向共识不等于批准实施。
- 由实施主代理在同一提案内用 §8 对照标定虚屏缩小方法，优先分级缩小，单次线性仅作对照。未达到检出或时延目标时记录具体缺口，回到讨论，不降低验收门槛。若需调整算法判据、契约或时序，先修订、复检并取得用户重新确认，再更新实现、测试与文档。实现提交后如有调整，以最终干净提交重新核验受影响路径及两端产物。

## 10. 实施顺序

1. 完成只读提案审阅，说明采纳与否及理由，重大修订复检。用户确认后方可进入以下步骤。
2. 复核基线、版本和变更面。保留可比的旧版任务样本。纯算法、协议向量及 Android 双轨采集可并行开发。
3. 接入引擎重验与提交路径，删除观察分类、建议及其专用状态。更新 MCP、Skill、客户端验证、探针及目录指纹。定向测试与反向对照。
4. 同步正式文档和两份 README，独立只读文档审计并处理至 clean。代码和文档收敛后由主代理集中执行 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1`、目标平台交叉编译和版本校验。
5. 先提交实现和文档，注明审计结论。确认后的提案若尚未跟踪，随该提交纳入版本控制，状态仍为“提案，未实现”。核对[发布源码状态（基线 L70-L80）](../../../scripts/release-apk.ps1)干净后再构建。按 §8.2 完成清单核验后的手机单 APK 覆盖、最小实机闭环和同提交 Windows 探针替换及独立验证。
6. 再单独归档提交，移至 `maintenance/proposals/implemented/` 并重写链接，填写实现提交、§11、验证记录和审阅取舍。实测结论变化时更新 `maintenance/status.md`，有缺口明确标为部分实现。

## 11. 实现结果

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §4.1、§4.4 协议和调用方 | `0139ee3bf85b91cc5511cc2872214e8b167d2094`。协议 `Observation.UnmarshalJSONFrom`、MCP `renderObservationV4` 与 `ServerInstructions`、Skill 和独立探针同步。保留节点 hint 及 delta 三态。契约 54，工具仍为 14 个 |
| §4.2、§5.1 输入前采样与条件发布 | 同一提交。`internal/engine/act.go` 的 `Act`、`captureForActRevalidation` 和 `revalidateKeyTarget` 接入 `visual_change.go` 的 `sampleBeforeProof`。`internal/observation/passive_text.go` 的 `TinyPassiveTextChange` 控制比较资格。`compareActionVisual` 在锁外产生候选，`capture.go` 的 `publishTreeAttempt` 按实际基线裁决 |
| §4.3、§5.2 画面证据 | 同一提交。`internal/imaging/visual_diff.go` 的 `DecodeVisual`、`VisualFromSource` 和 `VisualChange` 核验 MUVS、缩小原图和比较。App 的 `VisualSample.collect` 选择来源，`VirtualDisplayRenderer.sample` 与 `VisualGlSampler` 分级缩小，`ShizukuUserService.runThumbnail` 与 `VisualThumbnailSampler.read` 处理截图流 |
| §5.3、§6 限时和绑定 | 同一提交。`internal/android/visual.go` 的 `SampleVisual`、`visualDisplayBound` 配合 `AppShizukuBridge.handleVisual`、`ShizukuPrimitive.visual`、`VisualDeadline` 与 `VisualFd`。引擎 `visualDeadline`、`beginVisualReuse`、`endVisualReuse` 和 `logVisual` 管理余量、原图复核和受控诊断 |
| §8、§10 验证和发布 | 首个实现提交包含双轨向量、测试、版本源、正式文档与原提案。`1a3332af624926653baec42bb436bda1ab6be77d` 修正 `scripts/mcp-probe/checks.go` 的 `actCheck` 成功摘要及三模式断言。最终两端均从该提交干净构建，见[验证记录](../../verification/tree-and-visual-change-separation.md) |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| §9.2 实施授权与算法选择 | 用户在独立复检后确认实施。采用分级缩小，末级四点平均。离屏双轨 15 个移动偏移全部检出，保留原门槛、时序和预算。持续运动识别按用户决定排除 |
| §5.2–5.3 运行时细节 | 为使额外 SFID 复核也遵守同一绝对期限，仅两条固定只读显示查询可带内部 `command.visual_until`。修正基线开机时间整秒重复累加。主屏按模式代次和空创建命令绑定，虚屏按创建代次绑定。无新公开参数或 AIDL 事务 |
| §8.2 端到端与离屏 | 受控虚屏实测静态、计数、跳转、双击和独立探针。真机尺寸与指定向量不同，两条缩小链及预览接收用等尺寸离屏输入。未切主屏共享，未强制旋转或中断系统服务。实际轨道、降级率、复用率、分阶段耗时缺少生产诊断，完整快轨 p95 ≤15 ms 未证实。空虚屏附图 BACK 三次均为 unknown，耗时增加 |
| §8.2 场景与收益 | 五个用户场景未执行，缺可重复且可独立判断的目标页。时钟、光标和进度条只做了合成替代。未运行真实 Agent 对照，不能推断调用次数或误判率下降。具体原因与异常样本分列于验证记录 |
| §9.1 审阅和交付 | 采纳初审七项和正式审计六项，理由见[验证记录](../../verification/tree-and-visual-change-separation.md)。主代理完成部署、磁盘替换和独立验证。保留既有转发，依赖 Agent 配置和重连由用户处理 |

---

## 附：本提案不改变的事项

- 14 个工具的名称、顺序、请求结构、读写注解及认证边界。
- 树正文、节点 hint 及 delta 三态、基线策略、等待条件、输入重验判据、滚动位移、恢复和会话终态语义。
- 现有 JPEG 预算、连拍参数、固定 uiautomator 制品与 AIDL 事务编号。非 `act` 路径无新增像素采集。
