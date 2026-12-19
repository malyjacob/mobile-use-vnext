# 提案：保留完整采集结构，用属性、动作声明与局部结构识别 tap 并交付 tap_confidence

状态：已实现（实现提交 `9383a5db7008be124559a4c5e39531c2fb4d0298`，2026-12-19）。
基线提交：`b82b0a08e18a205d94f921770961d8d8da8b656b`（分支 `master`，`2026-12-19`）。
适用范围：普通与维护采集，观察、等待、预览及判稳，完整树与阅读树，`act` 的 ref 点击、冒泡、共位、委托、提交点击及共享触摸边界，HTTP、MCP、客户端、主机探针与评测夹具。
影响范围：`android-control` 的 Shizuku 采集与测试目标，`internal/{android,device,observation,engine,protocol,treetext,mcp,client}`，`cmd/device-service`，`scripts/{evidence-export,mcp-probe}`，`eval`、`skills/mobile-use`、正式文档及版本生成链。文件与责任见 §6.1。
契约（`/api/*` 字段与 `contract_version`）：改变。公开节点、节点差异及含动作的错误候选增加 `tap_confidence`，部分节点的角色、动作、归属、拒绝与重验结果会改变。共同契约 `58 → 59`，发行号 `0.81.0 → 0.82.0`，Android versionCode `85 → 86`。MCP 阅读块 `tree v5 → v6`、`inspect v3 → v4`。无新入参、工具或执行通道。

[实现结果](#11-实现结果)与[验证记录](../../../verification/tap-capability-and-confidence.md)列出实际改动、设备结果和适用边界。

本文引用的仓库函数名、行号、常量与默认值均以该基线提交为准。实现落地前若代码已前进，须按当时的 `HEAD` 重新核对，重点复核采集适配器、原始身份与同窗签名、提交重验、树差异与文本解析、版本源及清单脚本。
[共识备忘录](README.md) 解释做出这些取舍的原因。[同日补证](../../../verification/xiaoheihe-a11y-live-evidence.md) 及对[首次记录](../../../verification/xiaoheihe-a11y-attribute-investigation.md)的补注随提案位于同一工作区，记录以该基线为对象的调查，不声称它们已包含在该提交中。

---

## 0. 摘要

当应用把触摸绑在外层、却没有报告可点击属性或标准点击动作时，调用方可能只看到一段文字，连尝试正确容器的 ref 都拿不到。
本提案按顺序保留三类证据。先显式关闭上游压缩，纠正未知窗口的归属。再独立读取标准点击声明。最后只对缺少两种直接正证据的局部单元应用三条可逐项检验的组合规则。
同一节点按 `native`、`declared`、`inferred` 归一。三档都能成为独立点击目标，参加原有冒泡、共位、委托、避让和重验。调用方通过 `tap_confidence` 看出证据强弱。
小黑盒的目标形态是 compact 直接给出外层按钮。详细树仍能解释数字与外层的关系。引擎只派发原有屏幕动作，不调用无障碍动作，不为其他动作推断能力。

---

## 1. 问题

### 1.1 现象与代价

历史观察 `O6742_98` 中，对点赞数字 `n162` 发起 ref 点击，得到 `422 unsupported_node_action`，`reason=no_interactive_ancestor`，`target_actions=[]`。拒绝发生在认领前。后来换了一次观察，用另一个 P 请求坐标，后观察记录数字加一。两次请求的区别包括目标、观察和落点，不能把后一次效果解释成前一次 ref 准入本来就应该成功。

| 位置 | 几何事实 | 能推出什么 |
| --- | --- | --- |
| 历史拒绝与相邻观察 | 给出的中心为 `(875,2685)`，相邻观察的数字框为 `[835,2664,915,2706]` | 中心是几何提示，旧观察已不能重新取回 |
| 历史坐标请求 | `(875,2643)`，高 42 px，位于上述数字框之外 | 后观察数字变化，数字中心的业务效果仍未知 |
| 本次主屏同类页面 | 点赞外层 `[802,2580,949,2706]`，图标 `[837,2580,914,2657]`，数字 `[845,2664,905,2706]` | 外层中心与历史坐标相同，正落在图标内 |
| 正式 HTTP 借入后的观察 | 整组下移 56 px。详细 71 个节点，compact 22 个。点赞外层 `n36` 与文字 `n39` 均无动作 | 复用旧像素有风险，当前帧已有更好的操作单元可供识别 |

可观测的代价是一次明确的拒绝、额外观察与独立坐标请求，以及调用方自行猜测落点的工作。现有记录不能分离每一层的净耗时，也没有“数字中心点不中”的实测结论。本次补证没有对帖子发送输入。

### 1.2 证据链

**分诊**。现行算法按照已有属性构造动作，事故页在这一语义下拒绝符合契约。扩大点击资格属于取舍。将未知窗口误写成主屏是能独立复现的缺陷。压缩请求和实际状态不一致另有实机对照。三者放在一份提案中协调采集、身份和验收，分别证明结果。

**A. 同页触摸分发和无障碍事实。** [补证 §2–4](../../../verification/xiaoheihe-a11y-live-evidence.md) 给出版本、哈希、布局、DEX 偏移、主屏探针与对照顺序。OnePlus PKR110，Android 16 / API 36，小黑盒 1.3.375，`PicturePostPageActivity`。普通控制 APK 0.81.0 对应源码 `310dcc3`，到本基线仅有文档差异。维护导出当时关闭。

1. 该版本点赞绑定经 `setLikeTouchListener` 落到外层 `RelativeLayout.setOnTouchListener`。收藏、评论分别对外层 `LinearLayout` 调用 `setOnClickListener`。这是安装包静态绑定和当前界面对应关系，没有动态跟踪每次触摸。
2. Android 16 的 [触摸监听器注册](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/core/java/android/view/View.java#8366)与[事件分发](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/core/java/android/view/View.java#16632)允许监听器消费触摸。[点击监听器注册](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/core/java/android/view/View.java#7874)和[默认无障碍初始化](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/core/java/android/view/View.java#11516)解释了另两项的差异。[重要性判定](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/core/java/android/view/View.java#15733)会考虑[多种监听器](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/core/java/android/view/View.java#15907)，无法据此反查某一种监听器。
3. 同次读取的点赞外层、内层、图标和数字重要性依次为 `1 / 0 / 0 / 1`，均无点击、长按、上下文点击、可聚焦标志或标准点击动作。数字的 19 个原始祖先也没有可承接的触摸动作。收藏、评论外层均可点击且有动作 16。常规 80 个 App 节点中有 30 个重要，17 个重要节点没有点击动作，其中 10 个是 TextView。单独使用重要性会把大量展示内容带进候选。
4. 五次带旁证遍历共 350 条 App 节点样本，属同页重复测量。逐节点 12 项布尔与 XML、其中 10 项与 Go 一致，每次均有 13 个公开点击。另有第六次原版 Dumper 对照。用于对账的属性集合不包含本提案全部新排除项，不能声称新规则已经跑过实机。

**B. 压缩开关。** [device.go:632](../../../../internal/android/device.go#L632) 请求 true，[同文件:691](../../../../internal/android/device.go#L691) 的维护旁证另填请求值。[Dumper:128–130](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L128) 先设置 wrapper，再等待空闲、取得自动化对象。固定制品与本机常规请求中，服务 flags 由 `10052 → 10050 → 10052`（十六进制），在等待返回时已重新包含不重要 View。把 wrapper 和 UiDevice 同步设为 true 后，App 由 80 个节点减到 30 个，点击仍为 13 个，点赞内层与图标消失。同步关闭后结构恢复。请求 true、实际压缩、Go 的 compact 是三件不同的事。详见[补证 §4.2](../../../verification/xiaoheihe-a11y-live-evidence.md)。

**C. 窗口缺陷，有先红用例。** [目标屏窗口缓存](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L214)和 [lookupWindow:78–98](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java#L78) 先按窗口 ID 查缓存。未命中且窗口读取为空时，[适配器:583](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L583) 写入 0。[XML:489](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java#L489) 本可表达属性缺失。[解析:308–358](../../../../internal/android/hierarchy.go#L308) 先继承再应用显式显示值，[连接根:458](../../../../internal/android/hierarchy.go#L458) 会重接断开的分支。

| JVM 合成条件，目标屏 47 | 基线结果 | 归因 |
| --- | --- | --- |
| 父窗口 8 已缓存，桩会返回空 | 窗口读取 0 次，父链完整 | 同窗缓存命中不受假设中的空读影响 |
| 未缓存的父窗口 9 读到屏 47 | 读取 1 次，父节点保留 | 有显式跨窗口归属 |
| 未缓存的父窗口 9 读空，根和子仍属 8 | 写屏 0，父被过滤，子重挂。断言“未知不得写 0”实际失败 | 错误赋值点已定位，不能通过把 9 默认为 8 所在屏来修 |
| 孤立根无法解析窗口，以屏 0 解析 | 基线可能把它当主屏内容 | 同一赋值会同时造成错删和错收 |

[补证 §6.2](../../../verification/xiaoheihe-a11y-live-evidence.md) 的 JVM 对照调用真实适配器和序列化器，Go 对照验证当前后果。此目标采集路径只发现上述一处同类显示兜底。小黑盒同次读取的祖先均有元数据，不能拿跨窗合成反例解释这次点赞事故。

**D. 只声明标准动作的盲区。** [Dumper:519–542](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L519) 读取 `isClickable`，[XML:466](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java#L466) 写出布尔，[hierarchy.go:377–395](../../../../internal/android/hierarchy.go#L377) 保留其存在性。[文本来源:382](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuTextSources.java#L382) 使用的动作查询服务于文本选择。固定 `clickable=false`，仅把动作列表由空改为含 16，合成 JVM 输出逐字节相同，子项仍拒绝。此对照证明接口缺口。该页全部实测样本中两种点击来源恰好一致。

**E. 从 XML 到输入。** [保留语义节点](../../../../internal/observation/build.go#L314)、[分类](../../../../internal/observation/build.go#L354)、[动作](../../../../internal/observation/build.go#L531)、[保号掩码](../../../../internal/observation/match.go#L118)分别使用点击属性。[compact](../../../../internal/observation/read.go#L202) 只对满足[提升条件](../../../../internal/observation/read.go#L314)的外层收拢被动文字。[交互边界](../../../../internal/engine/tap_scope.go#L538)、[祖先](../../../../internal/engine/tap_scope.go#L1213)、[共位](../../../../internal/engine/act_target_shared.go#L588)及[拒绝分支](../../../../internal/engine/tap_scope.go#L2791)消费已有能力。[补证 §5](../../../verification/xiaoheihe-a11y-live-evidence.md) 的 21 个临时 Go 子用例覆盖了静态回放等对照。只改外层类名为 Button 仍拒绝，只改其 clickable 则全页 tap 由 13 变 14，compact 出现按钮，数字可提升。这个单变量对照可用于归因，无法测出新算法的成功率。

**F. 样本外边界。** [贴吧两例](../../../verification/observation-evidence-export.md) 的最早材料是 XML。可以复核 XML 之后的投影，缺少同次上游动作与实际绑定。不得预填相同根因、规则命中或修复结论。

### 1.3 为什么直觉会出错

- 确保压缩真实生效只能证明开关工作。本例会失去图文结构，不能因此取得动作 16。
- `ACTION_CLICK` 是无障碍声明，当前设备操作是屏幕触摸。两者既可能分别存在，也可能都存在却由不同代码处理。按标准 ID 补齐一类漏认，仍需第三层处理无声明的容器。
- 名称里有 Button、资源尾名带 button、文本很短、图标醒目、节点重要，都能在纯展示内容中出现。将它们直接变成 tap 会改变周围对象的可用点，影响远超新增一个按钮。
- 只给阅读树增加提示会产生点不动的 ref。只改 `actionsOf` 又会让同窗阻塞、保号、被动透传和重验以另一套事实工作。识别必须在所有消费者分叉前完成。

## 2. 目标与非目标

| 目标 | 可验收结果 |
| --- | --- |
| 一次遍历保留足够证据 | 正常路径与维护路径请求一致，布尔、标准声明、结构证据可分别回放。未知窗口不会被伪造成主屏或借错父屏 |
| 优先保留可操作身份 | 所有原生点击保留。仅有标准声明的子级单独可寻址。纯推断每个单元至多一个真实承接节点 |
| 调用方能直接选目标 | 同一观察的 full、delta、inspect、错误候选能还原相同等级。原生按钮继续紧凑，疑似点击一眼可辨 |
| 保住已有输入约束 | 旧观察只供静态准入和绑定。每次实际派发前用新帧重算，失效不能降格借用旧点 |
| 能作为下一种动作的范例 | 分开定义原始事实、动作判定、交互边界、线格式、重验、反例和成本，各有独立断言 |

范围仅含 `tap`。不新增长按、滑动、双击、缩放、滚动或文本能力，不推导它们的可信度。不读取应用内部对象、运行时监听器或历史成功坐标，不依赖包名特判、文案词典、截图识别、OCR、模型、Hook 或第二次探测输入。调查时使用的安装包分析不进入产品。无障碍服务本来就未交付的内容仍有边界。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式与结论 |
| --- | --- | --- | --- |
| R0 保持现状 | 沿用属性和调用方坐标兜底 | 无契约成本 | 拒绝与错点风险照旧，不能区分两种直接证据 |
| R1 只改采集 | 关压缩，修显示归属，读标准动作 | 一次遍历增加少量元数据 | 能处理仅声明点击的节点。本案外层仍无正证据，保留为前两层 |
| R2 只改展示或限制疑似 ref | 提示可能可点，或只对显式 ref 例外放行 | 调用方要理解提升条件，树与规划器另有特殊分支 | 文字入口、共位及父级避让会看到不一致的边界，放弃 |
| R3-A 加权评分 | 将重要性、类名、短文字、资源、重复度累加 | 需有标注的样本和阈值校准 | 多个弱信号可以补偿本应否决的冲突，分数没有可靠概率含义，放弃 |
| **R3-B 明确组合** | **R1 加三条局部规则，冻结直接参照，统一身份和三档输出** | 需要控制误识别、字节、帧间变化和兼容性 | 仍会漏掉极简控件，也可能误识别结构相同的展示项。能够逐条回放和反证，采用 |
| R4 扩大采集或试点 | 双抓树、跨帧投票、探测点击、泛化委托热区 | 新增设备工作、时序歧义或真实副作用 | 不能保证两帧相同，也不能保证探测无害，排除 |

本版选择 R3-B。只在同一个原始节点上取最强证据。不同节点即使完全重合，也不靠等级决定谁接收输入。后续若发现一类稳定误判，先保留最小反例，再修对应组合或作用域，不在通用选择器中加入 App 名单。

## 4. 判据

### 4.1 先固定识别的单位

判定单位是**同一采集内有原始索引的一个节点**。原始节点携带采集事实，派生表按索引保存一次计算的有效点击和主规则。原始索引仅在该帧内有效。跨帧仍走原有来源关联、保守保号和重验。公开 ref 只属于本观察中的实际投影对象。

- **有能力**指该节点自己的 `actions` 包含 `tap`。这决定它是否是操作边界。禁用、遮挡、状态变化或无法选点都可能使这次请求不能执行。
- **可借用**指一个无自身点击的 ref 能按既有规则绑定另一个有能力的对象。调用方不会在被动文字上读到祖先的 `tap_confidence`。是否借用由操作类型、`bubble`、作用域和几何共同决定。
- **能执行**还要求有效 O、会话、工作位、显示代次、前台与窗口、未停止、未超时、绑定未变、存在合规落点和派发授权。证据等级不参与这些检查的放宽。
- **业务命中**须有实际接收者或业务后果证据。`native` 也不承诺命中。`executed`、观察成功和业务成功分别记录。

### 4.2 第一层：一份未主动压缩的采集

**请求和实际开关。** 普通与维护入口共用一个不可变配置 `compressed=false, maxDepth=50`。目标 GET 发 `compressed=0`，原有 404 回退使用同一个 false 和深度，消耗原期限。Java 在等待空闲前将 wrapper 和固定 UiDevice 自身的压缩设置同步为该次入参，保留低层布尔参数的测试能力。对外不增加切换项。正常请求不依赖制品默认值、不做强制清缓存、不额外切换回 true。设置方法绑定或调用失败走既有采集错误，不能静默宣称成功。

`compressed=false` 表示请求保留不重要 View。维护 manifest 写本次实际请求，不能用作服务 flags 的实测回执。生效检查在受控设备对照中读取 `FLAG_INCLUDE_NOT_IMPORTANT_VIEWS`，不得把探针、第二次自动化连接或逐节点服务查询放入日常请求。Java 对不可见孩子的过滤、深度截断、窗口裁剪与 Go 的 compact 分工不变。“完整”限于本次可取得的无障碍结构。

**显示归属。** 新生产者保留明确的 `display-id=0`。仅在窗口元数据读取成功时给出显示值。原来 `meta == null ? 0` 的分支改为省略 `display-id` 并写私有 `window-meta-missing="true"`。同时保留真实、有效的 `window-id`（若有）。不伪造窗口边界、触摸区域或 `text-source`。缺失标记只允许值 true，和显式显示值互斥。 [主屏活动根选择](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L215)中，读不到窗口时暂列入根候选不等于已经证明归属。若其后可从目标窗口列表缓存取得有效元数据，按实际值绑定。到序列化时仍未知则同样走下表，不能利用入口请求的是屏 0 来豁免。

| 原始证据 | Go 绑定与失败处理 |
| --- | --- |
| 自身有有效的显示归属 | 按显式归属处理。真实 0、目标虚拟屏、明确其他屏分别对待。切屏不能保留跨屏父边 |
| 新标记，当前节点有有效窗口 ID，直接原始父链连续、绑定有效且窗口 ID 相同 | 可沿这一段继承已经证明的屏。缺失处记录私有不完整位，不能作为第三层结构依据，也不能凭继承构造可写文本来源或窗口可触证据 |
| 新标记，但根孤立、ID 缺失或无效、父窗口不同、链已断、证据冲突 | 整次层级不可用。进入现有层级采集失败路径，不能作为空屏成功，不能发布看似正常的断父子树，也不能在输入时忽略未知阻塞者 |
| 旧 XML 没有标记、也没有显式屏 | 保留既有缺省继承和无目标根语义，不回猜历史的 0。不得因旧 XML 缺新属性而整体拒读 |
| 确实没有目标屏窗口且没有归属错误 | 仍可合成空显示根。根只服务阅读 |

新标记仅由新适配器在确定“查过但未知”时产生。对未解析的跨窗分支选择放弃该帧，会增加存在此类窗口记录的页面的采集失败风险。目前没有发生率数据。采用此取舍是因为错接会影响输入归属、遮挡分析和控制 App 隔离。缓存命中的同窗读取次数必须仍为 0。

### 4.3 第二层：两个原始判断，一份有效能力

令 C 为有存在位的 `isClickable()`，A 为 [getActionList()](https://developer.android.com/reference/android/view/accessibility/AccessibilityNodeInfo#getActionList()) 中是否存在标准 [ACTION_CLICK](https://developer.android.com/reference/android/view/accessibility/AccessibilityNodeInfo.AccessibilityAction#ACTION_CLICK)。各取真、假、未知。仅比较 `action.getId() == AccessibilityNodeInfo.ACTION_CLICK`（十进制 16）。有自定义标签的标准 ID 有效，标签相同的其他 ID、包含 16 对应二进制位的其他整数、选择、焦点、滚动到可见位置和自定义动作均无效。

| C ＼ A | 真 | 假 | 未知 |
| --- | --- | --- | --- |
| 真 | `tap / native` | `tap / native` | `tap / native` |
| 假 | `tap / declared` | 进入 §4.4 | 不新增 |
| 未知 | `tap / declared` | 不新增 | 不新增 |

1. 原生真值是已有正证据。A 缺失不得删除它。仅 A 为真的对象拥有自己的 `tap`、ref 和交互边界，C 保持原值。不得在 Java 做 `clickable = C || A`。在同一对象上直接正证据结束判定，推断不得覆盖它。
2. 动作表完整读到且没有 16 才能给 A 赋假，空列表属于此类。缺字段、读不到、无法可靠枚举且没找到 16 时是未知。已经准确读到 16 的正证据不因其他条目异常被抹掉。常规采集整体失败、取消与超时仍按原入口处理。
3. 第三层需要**两项均明确为假**。缺少来源可能意味着旧版、截断或暂时读失败，不能将缺失本身作为“应用只收触摸”的旁证。此选择牺牲一部分旧 XML 的召回，不影响任何已知正证据。
4. 启用状态独立。`enabled=false` 与 `tap=native/declared` 可以共存，仍按原禁用门禁处理。原生布尔、原生存在位、声明存在位、有效动作、禁用、受保护、角色不得互相覆盖。没有独立身份的合成根、纯 context 和不可见内容不因新增事实而变为可操作 ref。
5. 若原生父节点和声明子节点均可点击，二者均保留。直接点子级先在子级作用域规划，绝不因父级置信度更高而向上穿透。直接点父级仍做内部交互扣除，必要时走已有同视口委托。父级没有安全点时允许按原规则失败。

### 4.4 第三层：需要哪些事实

判定只读一次采集中已经取得的对象。Java 导出两项相互独立的私有属性，Go 区分缺失和已知零。下列位号从低到高。不上传动作名、任意 ID 列表、额外正文、委托目标、区域坐标或 extras 字典。

| 属性 | 编码与来源 | 用途 |
| --- | --- | --- |
| `a11y-click` | 仅 `true` 或 `false`，未知省略 | A，直接正证据只依赖这一项 |
| `tap-hints` 的位 0 | `isImportantForAccessibility` | 独立图文规则需要外层为真 |
| 位 1、2、3 | `isContextClickable`、`isScreenReaderFocusable`、`isHeading` | 识别其他交互或朗读目的 |
| 位 4、5、6 | 窗格标题非空、live region 非 NONE、存在 RangeInfo | 排除窗格、播报和数值控制语义 |
| 位 7、8 | 原始文字或描述中有可点击 span、存在 [TouchDelegateInfo](https://developer.android.com/reference/android/view/accessibility/AccessibilityNodeInfo.TouchDelegateInfo) | 有更细粒度接收者或委托疑点。只读存在性，不调用目标解析 |
| 位 9、10 | 动作表有标准长按或上下文点击、状态描述非空 | 排除其他操作声明或状态语义。不给长按授予新能力 |
| 位 11、12 | 工具提示非空、已有 hint 非空 | 避免将另有说明的容器或占位内容当作无语义包装 |
| 位 13 | 读取孩子返回 null，存在未能检查的直接子槽 | 上卷为结构不完整。明确不可见并按原规则过滤的孩子不等同于读取失败 |
| 位 14、15 | 保留为零 | 新位须先修改内部格式与对照测试 |

`tap-hints` 为恰好四个小写十六进制字符，无前缀。已知全假写 `0000`。一项必要读数不可得则省略整组，保留已知的 C、A。新增可选 getter 的局部读失败只降级该来源，不捕获取消、进程级错误或原本必需的采集错误。XML 中新属性显式畸形、未知保留位、重复属性或矛盾的显示归属均按层级格式错误处理。缺失的可选属性不报格式错。位 13 可在同一次枚举中回填固定宽度占位，不能为写这位再取一次孩子。

已有 XML 的 `focusable`、`visible-to-user`、`editable` 补齐用于推断的存在位。[现有 editable 缺失时的 EditText 回退](../../../../internal/android/hierarchy.go#L389)只保留在原用途。不能用兜底值证明“明确不可编辑”。对 span 只检测已经取得的非受保护 CharSequence，遇到受保护对象直接排除推断，不额外读取隐私文本。

**旧布尔的有效性。** [boolAttr](../../../../internal/android/hierarchy.go#L494) 会把存在但无法识别的值记为已提供的假，[visible-to-user](../../../../internal/android/hierarchy.go#L412) 也有兼容回退。推断另存原始字面值是否合法的有效位，不能只靠 `Has*` 或当前可见结果。只有精确小写 `true`、`false` 能证明所需真值或假值，缺属性与畸形分别可辨，两者都不能证明否定。应用到 C 与所有必要的启用、可见、焦点、选择、勾选、密码、长按、滚动和编辑属性。原有展示与输入的兼容回退不随之扩大或缩小。即便 C 畸形或缺失，A 确实为真仍为 declared。已有直接证据作为 D 时，不要求另一种冗余点击来源也已知。

**先保留序位再过滤。** [目标屏遍历](../../../../internal/android/hierarchy.go#L308)及[按保留父边重建孩子](../../../../internal/android/hierarchy.go#L429)会丢掉中间被筛掉的原始项。在按屏筛选之前，用 XML 中同一原始父节点的直接 node 出现次序，从 0 编录序位。它不同于 XML `index`，后者还会跳过 Java 已过滤的不可见槽。每个保留节点额外记录直接子分支是否被过滤、自己是否由缺失原始父边而重挂。被过滤子树内重新进入目标屏的节点必须带断边标记，不能冒充自然的窗口根。

- U 或 D 整棵证据子树内出现上述缺口、断边或异窗路径，否决该单元。完整性按后序上卷，不能把多一项的内容在筛选后误当作纯图文。
- G、R 的三个直接孩子必须同原始父节点且序位为 `k,k+1,k+2`。P 在三项之外另有正常筛掉的异屏孩子，不单独否决连续的这一组。`D₁, X(异屏), D₂, U` 在目标屏看似相邻，仍不能组成三项。此检查不改原有保留节点顺序或直接点击。

**窗口矩形的来源。** [Java:275–298](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L275) 对空 Region 或异常可能保留 `touchable=bounds, rect=true`，[Go:257–264](../../../../internal/android/hierarchy.go#L257) 对错误 touchable 也可能回退到 bounds。原有执行路径继续按原契约使用这些值。第三层另要求 XML 的 window 私有属性 `region-read="true"`，只在 `getRegionInScreen` 成功读到非空区域时设置。空、异常、无此 API 写 `false`，旧 XML 缺失不作真，显式非法值按新私有字段格式错处理。

Go 在任何回退前记录 `region-read 为真 ∧ touchable 原值严格可解析且正面积 ∧ rect 原值为 true`。三者同时满足才可将窗口区域用于结构推断。非矩形、缺值、坏值及兜底矩形不能证明这一点。只在层级 XML 传该来源，单独的窗口查询 JSON 与坐标规划不引入新门禁。即便取得真实单矩形，也不能证明事件接收者。其他高层窗口的遮挡由既有规划与重验决定。

**共同条件。** 以下规则只对可见原始树有效。候选 U、选用的参照、包装、叶及连接它们的局部路径都须通过适用的条件。超限或未知只使依赖它的规则不成立。任何否决都不能抹掉 §4.3 的直接点击。

| 检查 | 通过条件 |
| --- | --- |
| 归属和几何 | 同一目标屏、同一非空包名、同一有效窗口 ID。窗口表已知、未溢出、未损坏且该 ID 唯一。窗口可触区域按上文确认来自实际读到的正面积单矩形，包名与节点一致。U 和参照完全位于屏、本窗边界与可触矩形内。局部每个节点的 `screen-bounds`、XML `bounds` 和屏内裁剪矩形相等、正面积，孩子包含在直接父框内 |
| 证据完整 | 局部路径无合成根、跨窗、断边、标记缺失元数据、无效证据或深度截断。可见与启用明确为真。用于该单元的节点都持有完整提示位。位 13 为零 |
| 候选根及单元内部 | C、A 均为假。长按、滚动、可编辑、可勾选、密码、可聚焦、已聚焦、选中、已勾选均明确为假。位 1–12 全零。U 无自身净化文字或描述，不是输入、选择或滚动控件。存在任何独立交互后代就否决整个 U |
| 直接参照的例外 | 根改为要求 §4.3 已有 `native` 或 `declared`，允许该根可聚焦，仍须启用、未聚焦且无其他冲突，后代仍须被动。参照不能是当前候选、其祖先或后代 |
| 共同原始父节点 P | G、R 需要有真实 P，满足归属、可见启用、未截断、无密码/编辑/独立点击/长按/可勾选或委托冲突。G 要求 P 不滚动，R 要求 P 滚动。P 的尺寸、标签与焦点不套用 U 的形态条件 |
| 委托冲突 | U 子树或其至本窗口原始根的连续祖先链发现触摸委托即不推断。该链缺少判断委托的必要信息也不推断。不存在直接读取此次委托接收者的补抓路径 |

这里的“局部”包含 U 与参照各自的整棵可见子树，G、R 再包括 P 及三个直接孩子间的连续关系。P 本身不计入子单元。向上检查委托和路径完整性止于最上方同窗原始节点，合成显示根不作为祖先证据。其他分支的普通滚动容器、焦点或文字不会对整屏一票否决。

### 4.5 组合规则 B 的精确定义

**共同记号。** 矩形沿用左闭右开、上闭下开。`S = min(屏宽, 屏高)`，`w,h` 是当前单元宽高。百分比均含界，按整数交叉相乘判断，中心用边界和表示两倍中心。实现先校验尺寸和乘积，使用有溢出保护的整数，无法比较就不命中。下列常量是首版工程取值，目的是让规则能被反例推翻。没有从五轮重复样本估计成功概率。

**可比单元的构造。**

1. 从真实容器 U 向下，只认当前采集内的可见直接孩子。每条根到叶路径在 U 与叶之间最多有两层包装，一棵单元子树连根最多 9 个节点。包装必须无净化标签、无自身状态或操作、重要性为假，具备 1–3 个可见孩子。允许存在资源 ID，不能据此把包装提升成操作对象。只能在**比对形态**时跳过包装，不能改写原树或借此绕过身份重验。
2. **图**是无净化标签、无操作、按现有基础分类为 image 的可见叶。**文**是被动 TextView 类文本叶，恰有一个净化后的非空文字段、没有不同的第二段说明。使用 [labelParts 与清理逻辑](../../../../internal/observation/build.go#L392)，按 Unicode 码点计数，不能用截短后的 compact 标签。文字内容不作词义判断。无障碍类名明确为按钮的对象不作被动图或文。
3. 叶按原树顺序展开，禁止任何额外叶、未知类型叶、重复来源或有正面积的叶间重叠。独立图文及同组规则只接受“一图一文”。图与文在一条轴上完全分离，另一轴投影重合至少占较短投影的 1/2。分离轴上间距不超过单元该轴长度的 1/3。记录上下或左右及图在先还是文在先。几何和树序分别比较，不能用文本排序。
4. 图文单元宽高各为 `4%–28% S`，长边至多是短边的 3 倍。图的宽、高分别至少为单元对应边的 1/5。文字 1–16 码点。避免几乎占满页面的手势层、只露一点的单元、长正文和微型装饰。没有 dp 或特定机型坐标依赖。

**I：独立重要图文容器。** 满足共同条件、图文单元条件，并且 U 重要、图不重要、文重要。U 的重要性在已采事实中不能由自身文字、操作、焦点、状态、范围、标题、朗读、动态区域或委托解释。图文位置允许图在上、下、左或右。I 不要求有邻居。它能覆盖只有一项的工具入口，也是最容易把“显式重要的统计项”误判为按钮的一条。重要性本身永远不够。无法从这些条件证明现场安装了触摸监听器。

**G：同组明确按钮之间或边缘的遗漏项。** 不要求 U 重要，要求两份独立的同组直接证据。

1. 在 P 的**原始直接孩子顺序**中按 §4.4 过滤前序位取包含 U 的连续三项，仅允许 `U,D,D`、`D,U,D`、`D,D,U`。D 是冻结的直接参照。每个 U 至多检查三个三元组，不跳过分隔项、不可解析项或其他候选。以原始 XML 中已出现的孩子为准，不尝试还原 Java 已过滤的隐藏项。
2. 三项都符合图文单元条件。展开后的叶类型顺序、分离轴与图文朝向相同。容器类名、容器资源名、具体文字、数字位数和包装层数不要求相同。三项宽度的最大值不超过最小值的 1.20 倍，高度同理。
3. 整组呈横排或纵列。沿排列轴，三项按原序严格单调递增或递减、相邻投影不重叠，两个间隙均不超过三项最短主轴长度的 1/2。交轴上三项投影的公共交集至少占最大交轴长度的 4/5。两种排列均不能确定时放弃。
4. 多个合格三元组若排列轴或方向冲突，G 不成立。否则只认一个 U，记录最左侧原始起始序号对应的证明，不能按邻居级别或遍历先后派发多次。相邻两项都缺直接证据时，不可把推断出来的第一项用于补齐第二项。

**R：同一滚动列表中的重复行。** 不把一般大卡片和横向工具条混在一起。沿用 G 的三项连续位置和冻结要求，P 明确可滚动，三行自上而下排列且不重叠。附加条件全部成立才授予 U。

| 条件 | 判定 |
| --- | --- |
| 大小与位置 | 每行宽至少为 P 宽的 70%，高为 `6%–24% S`，宽至少为高的 2 倍。三行最大高度不超过最小高度的 1.25 倍。左右边各自极差不超过 P 宽的 5%，两个行间距分别不超过最小行高的 1/3 |
| 行结构 | 使用同一包装和 9 节点上限。按原序恰为“图、文”“文、文”或“图、文、文”，每段文字 1–48 码点。三行叶类型序列相同。各叶相对行左上角的中心坐标分别除以行宽、高，对应 x、y 分量在三行间的极差分别不超过 0.15 |
| 重复结构证据 | 三个根类名相同且非空。至少有一个对应位置的文字叶三者资源 ID 非空、完全相同，且该 ID 在各自行内只出现一次。比原始资源全名，不能用 compact 尾名、猜测性关键词或文字相同替代 |
| 排除 | 分隔线、广告位、缺角首尾、仅一个文本叶、二级操作、选择框、滑块、独立图标按钮、标题、状态区或任何额外内容使对应三元组不合格。广告等仅按结构差异排除，不声称能识别业务语义 |

**收敛到真实对象。**

- 冻结集合 D 只包含同一帧 §4.3 的正证据。组合评估时不写回任何点击位。一个 U 同时命中多条时只记一个主规则，次序 `G → R → I`，先采用有直接参照的完整证明。规则名仅用于内部重验和测试。
- 对同一组终端叶的嵌套候选，先按上述主规则顺序选择。仍相同时，仅在矩形相同、原始祖先链连续时取最外候选。若同级证明对应不同矩形或彼此不可比，整组放弃。不同叶组之间若存在祖孙候选或同窗等矩形的竞争推断，双方均放弃。用冻结的候选集合标记冲突后统一删除，不能因遍历顺序复活某项。
- 以上嵌套冲突是收敛函数的防御规则。按当前生成条件，内层若满足 I，就不可能同时是不重要的包装。若内层由 G 或 R 证明，其直接参照也会构成外层的独立操作后代。小黑盒夹具的内层在生成阶段就被排除。不得为了让嵌套分支可达而放宽生成条件。
- 直接证据不参与上述淘汰。直接父级不吞直接子级。直接子级导致推断外层不满足“无独立动作后代”。推断子级若位于直接父级内，仍按原有内部边界参加规划。普通相交、外部直接对象及无法由结构证明的遮挡交还现有触摸规划器。
- 只有现有 U 获得 `tap / inferred`。没有新增承载节点、扩框、移动矩形、复制给每个孩子或修改原生布尔。若某一规则失败，其他规则仍按自己的全部前提独立判定，不能把失败规则中的部分条件拼成第四条规则。

### 4.6 小黑盒逐项推演

[补证](../../../verification/xiaoheihe-a11y-live-evidence.md)记录的主屏形态可作为构造合成夹具的依据。为避免把未读的排除位填成“实测为假”，下表分开列出已知值和夹具约束。实际复查必须用新采集判断，不承诺某版本、某帧一定匹配。

| 步骤 | 事实或合成输入 | 规则结果 |
| --- | --- | --- |
| 外层 | 同页实测 C 假、A 假、重要，内层同矩形且不重要 | 不能走直接证据。内层可作为一层包装 |
| 尺寸 | `S=1264`，外层 `147×126`，宽高占短边约 11.6% 与 10.0%。图 `77×77`、文 `60×42`，纵向间隔 7 px，横向交集 60 px | 图文尺寸、间距、重合及长宽比均通过 |
| 补齐合成前提 | 夹具明确同窗、完整可触、无裁剪，新排除位全假，标签采用短合成数字。两项参照按同类图文、相邻横排构造 | I 成立。另两项的外层有直接点击，三个外框相接，G 同时成立，主规则取 G |
| 去掉一路证据 | 只移除一个直接参照，保持独立重要图文 | G 失败，I 仍能给同一个外层 `inferred`。若同时把外层重要性改为假则两路均失败 |
| 反向改变 | 内层文字改为仅有动作 16 | 文字有 `declared`，外层不能再靠 I 或 G 取得推断点击。若外层另有原生证据则父子各自保留 |

不能从“只改 clickable 后有 14 个 tap”推出新算法在整页恰好产生 14 个。验收先看目标分支和已知对照，再逐一审查同屏其他新增对象。原始调查材料已清理，自动化用可重建、无业务正文的合成结构。

### 4.7 角色、保号与阅读树

**角色优先级。** 先沿用 editable、checkable 细分、scrollable。再处理按钮和现有 image/text/view 回退。明确按钮类名只接受以下完整字符串，大小写精确匹配。

```text
android.widget.Button
android.widget.ImageButton
androidx.appcompat.widget.AppCompatButton
androidx.appcompat.widget.AppCompatImageButton
com.google.android.material.button.MaterialButton
com.google.android.material.floatingactionbutton.FloatingActionButton
```

- 标签非空且有有效点击，沿用 button。没有自身标签、存在可见孩子且有点击的容器继续为 view，保留 compact 归并机会，包括命中上述类名的容器。其他明确按钮（含无标签叶或无动作按钮）可归为 button。其余无标签点击区域仍为 view。类名、resource 与 label 均不能单独添加动作。`ShineButton`、`RadioButton`、`ToggleButton` 或 `NotAButtonLayout` 不因名称子串被赋予普通按钮身份。
- [投影:237–268](../../../../internal/observation/build.go#L237) 在裁无语义叶前已知有效点击。无字声明叶不会被裁。`labelParts`、保护输入脱敏、资源提示适用条件、轴向、动作固定顺序不另造一套。原先由 clickable 决定是否给无字交互对象资源提示的地方改用有效点击，角色与动作分别计算。
- [保号:90–132](../../../../internal/observation/match.go#L90) 用有效动作掩码。置信度与主规则不加入 ref 身份键，不因仅改变等级强制换号。角色、动作、内容或拓扑变化仍可能换号。不能保证多个不可区分的兄弟在任何重排后都保号。
- 详细树保留真实层级和矩形。compact 仍按现有露边、裁图、文字去重、拍平、提升、资源短尾和截短顺序执行。[提升逻辑](../../../../internal/observation/read.go#L314) 只接受无字、有 tap 的 view 且剩余直接孩子全为被动文字叶。沿用父 ref、几何、动作、等级和状态，移除被吸收文字及父资源提示。独立有动作的孩子阻止提升。任何读取路径都不以 compact 反建输入树。

下例取借入后外框作坐标示意，标签为合成值。先给详细节点行片段（略去其他分支与可能的资源标志），再给 compact 行。完整块的语法在 §6.5 定义。

```text
n36 [802,2636,949,2762] tap tap_confidence=inferred
  n37 [802,2636,949,2762]
    n38 image [837,2636,914,2713]
    n39 text [845,2720,905,2762] "12"
```

```text
n36 button 875,2699 "12" tap_confidence=inferred
n40 button 1022,2699 "45"
n43 button 1169,2699 "6"
```

调用方直接使用 `n36` 即可。它不必先知道 `n39` 或推断是否要冒泡。若从同一观察的详细树选择 `n39`，依然有独立的局部规划语义。若装饰图保留了说明、包装有独立状态或文字有动作，compact 可以保留多行。不能为得到上面的一行而删除这些证据。

### 4.8 进入引擎后如何选目标

原则是把有效点击放进原有动作集合，在原有动作决定流程的所有位置使用。**不增加** `allow_inferred`、`min_confidence`、二次确认、显式 ref 限制或者按可信度排序的候选池。直接声明和推断都参加正常的 `bubble`。从原生变为声明或推断可能使上一次拒绝变为本次可规划，也可能使上一次安全的背景点被新的子级挡住。

| 请求或用途 | 归属与落点 |
| --- | --- |
| `tap(n36)`，自身 inferred | 直接规划整个外层有效矩形。无其他遮挡时可以采用外层中心 `(875,2699)`。实际点仍由已有规划器选择 |
| `tap(n39)`，文字无动作、默认 bubble | 可按 `bubble_ancestor` 绑定 `n36`。先尝试文字与父作用域的交集，文字中心约 `(875,2741)`。只有原有局部、竞争与扩域条件满足时才试父级整域。不能保证得到上一行的点 |
| `tap(n39, bubble=false)` | 禁止祖先提升及共位。没有自身动作时保持原静态拒绝。直接 `tap(n36, bubble=false)` 仍可使用自身点击 |
| 文字本身有 declared，祖先有 native | 按文字自身框规划。一次请求不能先对子级派发，再向父级补发。可用点不足时按该路径的拒绝条件处理 |
| 被动锚点没有合格祖先 | 继续按原 `bubble_colocated` 的中心、重叠、屏占比、同视口折叠与唯一性判定，合格集合包含三档。不同等级之间的歧义仍是歧义 |
| 已交互对象缺所求动作 | 只能按该入口向下委托唯一合格同视口子容器，禁止向上越过本对象。`bubble=false` 关闭这种异动作委托 |
| 自身有动作但常规选点全部失败 | 满足原有双向同视口 ≥85%、额外阻塞及双绑定条件时可走 `coextensive_child`。自身已有所求动作的这条委托不受 `bubble=false` 关闭 |
| `submit_ref=n…` | 复用现行提交点击的静态规划及写后重验，见 §4.9。`enter_key` 无此身份，也不判断可信度 |
| `{x,y}`、坐标手势 | 点不移动。新的交互边界参与原本需要的命中、归属与 warning。普通坐标仍用窗口级重验，不因 ref 的置信度变化而加一层坐标节点身份门禁 |
| `long_press`、`scroll`、原始 `swipe`、`text` 聚焦等 | 只在原先消费点击身份的地方承认新增边界，可能改变透传、遮挡、候选或绑定。所求动作的资格仍各取自己的属性，原始滑动仍按原有起点证据执行 |

**同窗重叠。** 沿用[当前四级梯队](../../../../docs/interface.md#同窗重叠四级梯队)及[上一版提案](../same-window-overlap-relaxation-and-warnings/proposal.md)的作用域。L1 常规避让，L2 允许证明合格的完全包围者让位，L3 允许带 warning 的最小局部重叠，L4 拒绝。原目标先试 L2、再试允许的委托、最后才考虑原目标 L3。祖先、共位、委托仍限 L1/L2。直接 ref 的被动扩展按原入口启用，提交点击不额外取得它。

内部独立操作、异窗、禁用、受保护、外部真子集小控件等永久禁区不降级。`tap_confidence` 不替代可触区域、绘制顺序或候选归属。所有以往比较点击能力的阻塞者签名改用**有效 tap 有无**，不按等级拆分同一阻塞者。若仅外部竞争者从 declared 转为 native、能力和原有签名其余项不变，不凭此升级梯队或新增竞争。有效点击从无到有则必须重新计算。执行目标的证据绑定比外部阻塞者签名更严格。

### 4.9 认领后重验，含写后提交

静态计划在原有目标、被动锚点、承载者、祖先、共位对象和委托双方的绑定旁，按实际用途保存点击证明。证明取 `无 / native / declared / inferred(G) / inferred(R) / inferred(I)`。只在依赖点击身份的槽位上核对，不能把外部全部节点绑定到一次操作。禁止按 raw index 跨帧找人。由 [四条重验路径](../../../../internal/engine/act.go#L1171) 在新帧完成原有身份及关系匹配，并从新帧的派生表独立取证。

| 变化 | 普通 ref tap 的处理 |
| --- | --- |
| 同一执行对象，同档且主规则相同 | 继续原有属性、身份、拓扑、同窗签名、梯队和安全落点检查。主规则相同不豁免其他检查 |
| C 持续真，只有 A 变化 | 仍为 native。只要其他原有条件通过，不因冗余来源变化单独拒绝 |
| 对象已唯一匹配，点击消失、出现、升级、降级，或 inferred 的主规则改变 | `409 target_changed / capability_changed`，零派发。新证据更强也不原地更换计划。调用方可据新观察重新选择 |
| G 或 R 的邻居换号或换成另一组有效直接参照 | 同一已绑定单元在新帧必须独立满足同一主规则。邻居的原 ref、原始序号、文字和证据档位不构成额外身份锁。不能区分所有同结构替换 |
| 被动锚点变为独立按钮，最近交互祖先改变，或原委托关系不成立 | 失去被动资格不能沿旧计划穿透。已匹配槽位发生能力变化按上述能力错误处理，纯关系或子级变化走原有 `lineage_changed`、`child_changed` 等分支 |
| 无法唯一匹配、窗口/前台失效、遮挡改变或层级损坏 | 各自沿用原有缺失、歧义、屏幕、前台、范围或采集错误。不得靠推断补齐缺失身份、伪装成已绑定后再比较等级 |

**检查顺序。** STOP、工作、显示、任务、前台及采集有效性继续优先。对能唯一定位的绑定，先核对本次依赖的点击证明，再允许原计划沿其关系选点。现有原始三态比较仍保留，不放宽因布尔冲突而失败的身份。若原匹配器已经丢失身份，不能放松匹配来强求 `capability_changed` 这一归因。任何恢复候选、同级重选、目标重锚在使用前都必须通过原计划对应证明。绑定对象、有效侧及被动侧缺一不可。

普通 `capability_changed` 不加入[瞬态重试名单](../../../../internal/engine/act.go#L18)或[重锚名单](../../../../internal/engine/act_recovery.go#L80)。其他原因按原白名单处理，至多两帧、一次可中断 150 ms 间隔。L2/L3 不重锚，冒泡、共位和委托不转直接目标。禁止在重验时改用另一种绑定策略、把原生属性当作推断规则的替代凭据，或自动转为坐标输入。已认领 O 仍单向退休。若有合规新帧，按现有零派发交付门禁返回新 O 和恢复提示，原 O 不复活。

**首帧重锚的错误优先级。** [现有分支](../../../../internal/engine/act.go#L223)通常把重锚返回的 `target_changed` 留在内部，外层仍按原 `target_missing / lineage_changed` 决定是否复检。仅修改瞬态名单拦不住这种情况。本版在[容器重锚](../../../../internal/engine/act_rebind.go#L314)按原动作资格、几何、锚与歧义规则确定唯一对象后，才比较旧计划依赖的点击证明。不得先筛等级再选唯一，更不能为制造能力错误而删除原有的动作资格检查。

- 找不到唯一合格对象时，保留原有错误与复检规则。若已有两个候选，不能因为仅一个与旧等级一致就将它选中。
- 唯一对象已找到，且本次绑定的点击证明发生变化时，由重锚结果明确传出“唯一候选证明不符”。在 [act.go:229–254](../../../../internal/engine/act.go#L229) 优先处理撤权、显示与前台终结错误，随后只对这个明确分支把外层原因改为 `capability_changed` 并终止本次重验。记录实际尝试的 `container_rebind`，不记 `transient_retry`，无成功 `auto_recovery`，不等 150 ms，不读第二帧，不派发。其他重锚失败不借此改变原恢复策略。
- 该终止规则作用于普通 ref 点击恢复。写后提交继续使用下述独立分类。

**提交点击单列。** [写前规划](../../../../internal/engine/text_submit.go#L210)允许初始禁用、按 `bubble=true` 做提交点击。若提交执行侧本身禁用，它须已具备直接证据才能借这个例外通过能力检查，第三层本身仍要求启用。写前无 tap 的禁用展示容器不能预支写后的推断。只有指定 `auto_submit=true` 且目标为节点 ref 才涉及本分支。

- 输入框独立校验编辑能力、密码、任务、真实焦点与精确读回。现有对输入框本身聚焦相关 clickable/longClickable 的有限容忍不扩展到提交按钮或交互祖先。新识别的按钮既不能授予 `text`，也不能替代确认写入的证据。
- [写后节点提交循环](../../../../internal/engine/text_submit.go#L567) 每帧重新核对任务、提交目标启用、点击证明、关系和点位。保留[现有提交专用重试分类](../../../../internal/engine/text_submit.go#L652)。此处 `capability_changed` 归入 `submit_target_unconfirmed`，可在原有两帧总额度内再读一次。每次都与写前计划比，不因第二次机会接受另一等级。选区探测可能滚屏时丢弃旧计划的规则不变。
- 写入已确认、提交确定未派发且无恢复异常时，沿用 `409 text_submit_not_executed`、`partial` 及实际 `submit_target_unconfirmed / submit_disabled / submit_scope_blocked` 等原因。授权撤销、写入或选区恢复未确认、派发回执缺失保留原来的分类。绝不因提交证据改变重写文字、改按 Enter 或重复提交。

## 5. 算法

### 5.1 单帧计算与数据所有权

在 `internal/observation` 提供一个纯准备函数，输入为一次原始 `device.Capture` 和可中断检查，输出为同一帧的只读副本。原始属性不变。派生表按 raw index 存放，每项用一个封闭枚举表达 `none / native / declared / inferred_G / inferred_R / inferred_I`。另有“尚未准备”的内部状态，不能把零值当成已确认的无点击。保存到该帧私有数据中，和 Source、节点索引一起随快照保留、随快照释放。不得有第二份跨帧缓存。

```text
Prepare(frame, stopped)
    拒绝无效索引、循环、重复父边或不一致的节点关系
    读取原始序位、断边、布尔有效位和窗口区域来源，检查窗口重复、溢出与损坏
    前序计算同窗连续性、路径完整性、委托冲突
    对每个节点 i
        D[i] = native     若 C[i] 为真
             = declared   否则若 A[i] 为真
             = none       其余
    冻结 D
    后序计算每个子树的大小、被过滤的分支、最大包装深度、冲突位、图文和行形态
    对每个没有直接证据且 C、A 均为假的候选 i
        使用冻结 D 和局部摘要计算 G、R、I
        只登记最先成立的主规则与叶索引，不更新 D
    对终端叶组、祖孙关系和等矩形分组，按 §4.5 标记冲突与唯一承接者
    一次合并直接集合和剩余推断，不再开启第二轮
    检查取消，整体返回只读结果
```

**准备位置。** 引擎对从设备成功返回的普通、轮询、维护旁证、输入重验、写后提交和后观察帧，统一在锁外、任何消费有效交互位之前准备。采集必须先通过各入口原有的显示、控制 App 与有效性检查，不能因引入准备函数改变错误优先级。新增派生表随 Capture 的私有副本传入投影器。原始采集对象可能由测试设备复用，不就地修改节点切片或发布对象。

[Build / Candidate / CandidateAgainst / Preview](../../../../cmd/device-service/main.go#L300) 全部接受同一准备结果。独立构造器调用（离线回放、单测）收到未准备帧时走同一函数。标记只在当前内存中由准备函数建立，不承认反序列化输入携带的派生结论。已准备帧禁止换节点再复用旧表。候选比较不同 full 基线时可以多次保号，不重复推断。

**消费接口。** 用一个按原始索引查得的 `EffectiveTap` 和一个 `TapProof` 取得是否有点击与重验证明。需要原始事实的接口仍读取 C 及其存在位。只收到 `*RawNode` 的旧函数增加帧或已配对的证据参数，不允许在找不到派生表时悄悄回落到 `raw.Clickable`。公开投影完成后，公开消费者只问 `actions` 和 `tap_confidence`。每一对普通已发布节点与其 Source 的有效点击必须一致。context、合成根及被裁节点分别按原有约束处理。

### 5.2 观察、选择基线和动作时序

```text
T0  工作位和原期限生效
T1  一次 Capture，普通和维护共用请求配置，原始节点与证据来自同帧
T2  锁外准备有效点击，投影完整树，生成 compact 与预算成本
T3  基于合格 full 候选分别保号、计算并验证 delta，选择交付
T4  短锁重验会话、显示代次、归属、STOP、终态与期限，成功才发布 O

A0  读取指定 ready O，解析真实 ref，在原 O 上静态干跑及记录绑定
A1  拒绝则不认领。通过后在引擎中取得工作位并一次性认领给 P
A2  读取新帧，独立准备，匹配目标与关系，检查点击证明、边界和落点
A3  只对原有可恢复原因在原期限内恢复或复检。每个新帧从头取证
A4  最终派发屏障检查。按原操作派发一次，按实际回执定执行事实
A5  依原流程尝试后观察、条件提交、退休与恢复提示
```

时间轴说明依赖关系，不能理解成在采集时新建 O 或在锁内遍历树。复合文本操作仍由各阶段的派发屏障约束。没有对疑似目标的“先试一下”。纯预览、判稳样本和未选中的基线候选不分配对外可执行的观察，不推进公开 ref 状态。

### 5.3 复杂度、预算和中止

设 N 为本帧原始节点数，B 为所检查的文本、资源、类名等总字节数，A 为 Java 实际枚举的动作项数。固定深度、每单元 9 节点、每个候选最多三个相邻三元组。后序摘要对超限子树只记“超限”，不能对每个祖先重新遍历整棵后代树。每个父节点按直接孩子建立一次顺序索引，连续三项滑动检查。路径状态按前序传播。

- Java 局部字段和动作扫描增量为 `O(N + A + B)`，不为每个节点发第二次设备 RPC。已有 `getWindow` 异常路径的缓存策略不变。读取跨度、Hint 或说明只作存在性判断，不按内容分类。
- Go 预处理、局部规则和按叶去重为 `O(N + B)`。使用固定长度键的散列表处理等矩形，均摊同阶。若改用可中断排序分组，上界 `O(N log N + B)`。祖孙冲突可用前后序区间与子树候选计数判定。临时空间 `O(N + B)`，持久增量为每节点固定数量的位和一个证明值。禁止全屏两两比较和递归传播。
- Go 各轮开始、结束、每处理至多 128 个节点或相邻组时检查撤销与期限。大段字符串沿用已有长度与读取预算。若选择排序，分段或比较过程中同样可中止。STOP 先封闭派发与提交，不等待这次检查、设备返回或日志。
- 继续使用 [XML 上限](../../../../internal/android/hierarchy.go#L15) 的 50 层、20,000 元素、64 窗口，GET/RPC 的既有响应保护，以及[内部快照和阅读预算](../../../../internal/engine/engine.go#L236)的单快照 4 MiB、保留合计 32 MiB、compact full 128 KiB、详细检查单元 32 KiB。快照按 [RawCapture 与 FullTree 的确定性 JSON 成本](../../../../internal/observation/read.go#L888)计入新增事实和派生结果，不因字段私有而免费。不能用删掉低等级点击、去标志或临时开启压缩来挤进预算。
- [维护包](../../../../internal/engine/evidence.go#L268) 保持 XML 8 MiB、总计 16 MiB 及原有 manifest 预留。超过旁证上限只按该端点的既有原因报告，不能悄悄拼接另一份树。正式观察自己的预算独立。

### 5.4 失败与返回边界

| 时点与条件 | 一定遵守的处理 |
| --- | --- |
| 局部可选事实缺失或条件不足 | 按证据矩阵降级，只关闭依赖该事实的组合。无正证据不给自身点击，不影响其他直接点击 |
| 结构、显示绑定或新私有属性格式损坏 | 失败帧不进入授权或发布。普通读树走 `503 hierarchy_unavailable`，更高优先级的停止、显示和任务错误保留。写后阶段按已有部分执行事实映射 |
| 单元过大、不是连续三项、算术不可靠 | 该规则不命中。不会退化成只根据类名或资源名判断 |
| 阅读/内部快照超预算 | 保持 `tree_too_large` 及原区分项，详细检查继续按 `inspection_too_large` 处理。无合法 delta 时试合规 full，不绕过 full 的上限 |
| 静态目标缺少动作、禁用、歧义或无安全点 | 保留原错误、候选与提示适用条件。既不认领 O，也不派发 |
| 认领后重验失败 | 不派发目标输入，不退还 O。依 §4.9 及既有恢复规则如实交付。观察失败不能重写已经确认的主动作事实 |
| 取消、超时、STOP 或会话/代次变化 | 丢弃未获提交权的候选。不能发布半棵树或部分推断。已派发命令不声称撤回，回执不足按 `uncertain` 和对应阶段处理 |

## 6. 实现方案

### 6.1 接口与文件

表内给出基线落点与应承担的行为。Java 文件均位于 [shizuku](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/) 下。实现时按职责拆文件，不能只在某条成功路径加判断。

| 落点 | 改动与必须一起核对的消费者 |
| --- | --- |
| [device.go:600–609、632、691](../../../../internal/android/device.go#L600)、[rpc.go:80–110](../../../../internal/android/rpc.go#L80)、[rpc_test.go:447](../../../../internal/android/rpc_test.go#L447) | 统一请求配置，明确 GET 与旧 RPC 的参数和剩余预算。维护 sidecar 来自同一次请求。区分低层支持 true 的测试与正式 Capture 必发 false 的断言 |
| [ShizukuHierarchyDumper.java:49、128、214、519、583](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L49)、[ShizukuHierarchyXml.java:78、447–521](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java#L447) | 绑定并同步两个压缩设置，复用已取的窗口、文字、范围及 hint，增加 A、提示位和窗口缺失标记。动作只枚举一次，孩子只读取一次。保持释放窗口与节点的 finally 路径 |
| [Dumper:275](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L275)、[ShizukuHierarchyEvidence.java:110](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyEvidence.java#L110)、[XML:433](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java#L433)、[hierarchy.go:249](../../../../internal/android/hierarchy.go#L249) | 在 WindowRecord 和层级 XML 传递区域读取来源，解析 touchable 时先记录有效性再做原有回退。新位只供推断，不能使旧窗口身份比较、另一路窗口 JSON 或坐标入口改变语义 |
| [ShizukuU2Main.java:175、482](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java#L482)、[ShizukuU2Http.java:31](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Http.java#L31) | 两入口对照，保留传参、认证、响应上限与失败语义。固定 u2.jar 不打新补丁 |
| [hierarchy.go:35、132、308、377、458](../../../../internal/android/hierarchy.go#L308)、[device/types.go:88–170](../../../../internal/device/types.go#L88) | 三态、布尔有效性、过滤前序位与结构缺口、格式校验、继承证据及显示归属，保存帧内只读派生表。保留原始属性、Source 索引、窗口列表与文本来源约束 |
| `internal/observation/tap_capability.go`（新增）、[build.go:120、237、314、354、450、513、531](../../../../internal/observation/build.go#L120)、[match.go:118](../../../../internal/observation/match.go#L118) | 单一准备函数、辅助谓词、三规则和去重。叶保留、角色、动作、资源提示、匿名包装、保号键与本次源索引一致 |
| [tree.go:28、132](../../../../internal/observation/tree.go#L28)、[read.go:151、202、314、641、751、798、849、890](../../../../internal/observation/read.go#L641)、[passive_text.go:9](../../../../internal/observation/passive_text.go#L9) | 复制、等值、规范化表达、compact 与详细读取、被动资格、截短、链展开、成本。核实提升与裁剪不遗失或复制等级 |
| [diff.go:117、608](../../../../internal/observation/diff.go#L117)、[apply.go:65、233、537](../../../../internal/observation/apply.go#L537)、[read_diff.go:134、152、201](../../../../internal/observation/read_diff.go#L152) | 两套差异生成、原子还原与根保护。校验最终 actions 和等级配对，不能只改一种树 |
| [cmd/device-service/main.go:300–355](../../../../cmd/device-service/main.go#L300)、[capture.go:460、475、1155–1259](../../../../internal/engine/capture.go#L1155) | 四类构建入口携带同一帧结论。普通、维护和轮询共用准备，基线选择与变化判定使用新语义，候选状态只在原提交点推进 |
| [act.go:713、783、2448](../../../../internal/engine/act.go#L713)、[text_submit.go:93、495、574](../../../../internal/engine/text_submit.go#L574) | 覆盖绕过普通 readCapture 的直接设备采集。任何原始匹配、作用域或签名读取前已准备。保留各自的超时、错误、回执和阶段归属 |
| [settle.go:361、639](../../../../internal/engine/settle.go#L361)、[settle_gesture.go:133、544、598、1196](../../../../internal/engine/settle_gesture.go#L544)、[wait_for.go:469](../../../../internal/engine/wait_for.go#L469)、[scroll.go:1830](../../../../internal/engine/scroll.go#L1830) | 预览与正式树相同。原先以“是否可点”衡量交互性的摘要改用有效点击，原本比较完整节点内容的地方比较等级。不得把私有规则名加入公开查询文本 |
| [tap_scope.go:538、1213、2518、2791、2877](../../../../internal/engine/tap_scope.go#L2518)、[act_target_shared.go:127、588、624、699](../../../../internal/engine/act_target_shared.go#L624) | 自身、祖先、同位置、同视口与执行侧，候选资格、干跑、排序和错误投影。核对公开 actions 与有效原始点击一致 |
| [act_touch_layers.go:46](../../../../internal/engine/act_touch_layers.go#L46)、[act_ref_evidence.go:355](../../../../internal/engine/act_ref_evidence.go#L355)、[ref_overlap.go:26、85](../../../../internal/engine/ref_overlap.go#L26)、[act_point_touch_layers.go:111](../../../../internal/engine/act_point_touch_layers.go#L111)、[gesture.go:171](../../../../internal/engine/gesture.go#L171) | 原始阻塞、被动透传、动作竞争、同窗多重集签名、坐标 warning 来源。原先的“可点击优先”只区分有无有效点击，不按三档排序 |
| [identity.go:27](../../../../internal/engine/identity.go#L27)、[act_revalidation_policy.go:90、304、410、498](../../../../internal/engine/act_revalidation_policy.go#L304)、[point.go:486](../../../../internal/engine/point.go#L486)、[act_rebind.go:379](../../../../internal/engine/act_rebind.go#L379) | 分开保存原始三态与有效交互。透明包装和被动子级须在原有已知安全条件外再无有效点击。身份、交互锚、容器重锚与文本有限例外分别测试 |
| [act.go:223、1171、1335、1499、1706–1852、2197](../../../../internal/engine/act.go#L1706)、[act_recovery.go:80](../../../../internal/engine/act_recovery.go#L80)、[text_submit.go:210、595、652](../../../../internal/engine/text_submit.go#L210) | 静态绑定保存证明，四路实时重验与恢复候选统一核对，唯一重锚对象证明变化时透传终止原因，提交点击复用同一结论。保留普通点击与写后提交不同的重试分类 |
| [node.go:128、193、384、553、580](../../../../internal/protocol/node.go#L128)、[read_tree.go:150、247、476、671、733、761、780](../../../../internal/protocol/read_tree.go#L733)、[errors.go:38](../../../../internal/protocol/errors.go#L38)、[decode_response.go:132](../../../../internal/protocol/decode_response.go#L132) | 枚举、完整节点、严格解码、复制、两类 Field、空值判定、候选与错误白名单。核实 `internal/client` 的收包和重新编码，不能靠宽松 map 吞掉错误值 |
| [treetext/encode.go:29、47、158、439、506](../../../../internal/treetext/encode.go#L158)、[mcp/tree_text.go:125、155、281](../../../../internal/mcp/tree_text.go#L281)、[mcp/result_text.go:543](../../../../internal/mcp/result_text.go#L543)、[mcp/schema.go](../../../../internal/mcp/schema.go) | 两个正文版本及列序，完整结构化结果、错误详情、工具说明和规范字节计数。工具目录指纹按实际生成值核验 |
| [act_rejection_diagnostics.go:29–78](../../../../internal/engine/act_rejection_diagnostics.go#L29)、[evidence.go:275、289、315](../../../../internal/engine/evidence.go#L275)、[evidence-export/main.go:71、115、220](../../../../scripts/evidence-export/main.go#L71) | 即时重验候选属于新交付的 O。旁证 manifest 和内容严格对应同一遍历，核对导出器的成员校验、契约与压缩标志 |
| [scripts/mcp-probe](../../../../scripts/mcp-probe/)、[eval 场景](../../../../eval/mobile_use_eval/scenarios.py#L170) | 同步 `result_v4.go` 块分派、`result_text.go` 语法、`checks.go`、`result.go`、`result_semantics.go`、`tree_body_consistency.go` 正文比对、正反夹具和离线响应。覆盖探针从文本与 structured 两端读同一节点 |
| [测试目标](../../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/ObservationFixtureActivity.java#L33)、[版本源](../../../../release/versions.json)、[生成脚本](../../../../scripts/generate-version.ps1) | 增加受控计数夹具。实施时只手改版本源，生成并校验相关常量。提案阶段不修改这些文件 |

实施收尾再逐个审查 `Clickable`、`HasClickable`、`ActionTap`、`RoleButton`、`actionsMask`、`Capture(` 和文本块版本字面量。每个保留的原始属性判断都应能解释它在比较原生事实，还是在判断可点击性。禁止机械地全局替换布尔值。

### 6.2 配置与取值

| 取值 | 决定与依据 |
| --- | --- |
| `compressed=false`、深度 50、404 原预算回退 | 统一采集配置。保持主屏样本可用结构，减少制品默认值影响，不引入额外树请求 |
| `ACTION_CLICK=16` 和六个明确按钮类名 | 前者取标准身份，后者只用于角色。按 ID 或完整类名精确匹配，不能按显示文字猜测 |
| 图文 4%–28%、3 倍长宽比、16 码点，行 6%–24%、48 码点等 | 全部边界见 §4.5。采用相对尺寸以适应不同屏幕。行允许较长标签，要求额外重复证据。每个阈值都要有等号、内侧和外侧对照 |
| 两层包装、9 节点、连续三项 | 能表达原例多一层包装，限制搜索半径与错误扩散。超限只关闭相应推断 |
| `native / declared / inferred` | 封闭小写枚举，语义按 §4.3。无 `unknown`、数值分数或第四档。无点击时不适用 |
| 发行 `0.82.0`、契约 `59`、versionCode `86` | 以本基线进入下一版。版本源 `source_commit` 取冻结基线短号 `b82b0a0`，发布清单仍必须记录实际干净构建的完整实现提交。基线发生变化时先复核版本占用与冻结点 |

这些都是随源码评审和测试的常量。无运行时按包切换、远端权重、用户配置、第二套维护默认值或每次请求覆盖。调整规则或阈值会改变可执行身份，须按[工程流程](../../../process.md)重新取证。

### 6.3 日志与可观测性

沿用 [android.capture.done](../../../../internal/android/device.go#L686) 等既有事件和批准字段，不新增生产日志键、逐节点事件、正文、动作标签、命令、资源名、矩形、异常字符串或截图。公开层只交付动作级可信度。原始 C、A、提示位、判断分支、证据冲突和内部主规则不进公开 API、MCP 文本、错误文案、通知或恢复账本。

维护导出仍由原构建选项、认证、工作位、时限、内存槽与销毁规则约束。维持 `evidence_version=1`、原端点和七个成员。格式兼容按 manifest 的共同契约区分。`hierarchy.xml` 为实际解析字节，`capture.json` 保存新原始事实及分列的派生证明表，`source.json` / `context-source.json` 继续按同一原始索引关联。维护回放必须从原始事实重新计算并核对派生表，不能把文件中的结论当作授权。原始产物只在受控临时位置使用，记录只保留脱敏统计、版本、条件与必要定位。

### 6.4 与既有不变式的关系

| 不变式 | 约束 |
| --- | --- |
| 执行权威唯一 | observation 做纯计算，engine 独占 O/P、输入和提交权。Java、HTTP、MCP、App 与探针不能各自推断第二份可执行结论 |
| STOP 不等待 | 计算、采集、基线比较和编码均在状态锁外。派发前重验授权，STOP 后不能因迟到的证据重新开门 |
| O 单向、P 不重发 | 静态拒绝不认领，认领后不归还。一个请求不会因为有多条证据或多个候选重复派发。原有复合动作各阶段保持其派发约束 |
| 提交条件化 | 候选、预览与静态干跑不推进公开状态。最终提交重新检查工作、会话、显示代次、终态与期限 |
| 原始事实与推断分层 | 原生值可追溯。没有能力的被动对象不继承字段。保号、等级、是否能点、是否已派发与实际效果互不替代 |
| 严格接入与差异三态 | 字段只出现在已规定的响应位置。完整缺省、set 省略、显式 null 各有唯一含义。空动作列表不能被吞 |
| 隔离与隐私 | 不扩大文本权限、屏幕归属、日志白名单、探针存储或普通 APK 的维护出口。控制 App 隔离检查保持有效 |

### 6.5 契约与文档影响

#### 6.5.1 字段只说明该节点的 tap

对外名称固定为 `tap_confidence`，大小写精确。它回答“这份观察把**本节点的点击能力**建立在哪一档证据上”。没有通用的 `confidence` 别名，不公开 `tap_source`、动作表或规则代号。应用同时具备点击与长按时，该字段只修饰点击。字段不能写进 `act.operation`、`target`、查询、等待、恢复或任何其他请求。严格请求解析仍拒绝未知字段、重复键、错误大小写与未声明的 null。

| 内存中的逻辑值 | 含义 | 完整 JSON 节点的规范写法 |
| --- | --- | --- |
| 不适用 | actions 无 tap | 不写该字段 |
| `native` | 原生点击属性为真 | actions 有 tap，省略默认等级 |
| `declared` | 仅标准动作给出明确正证据 | `"tap_confidence":"declared"` |
| `inferred` | 由一条完整组合规则识别 | `"tap_confidence":"inferred"` |

`Node` 和 `ReadNode` 使用同一个封闭类型。完整对象解码先恢复 actions，再解释等级。JSON 完整节点省略 actions 仍表示空动作集，**没有按 button 角色自动补 tap 的 JSON 规则**。仅 MCP compact 的短写有角色默认动作。完整 JSON 输入允许有 tap 时显式 `"native"`，重编码归一为省略。无 tap 却带任意等级、完整对象显式 null、空串、未知枚举、数字或布尔均为格式错。root、context、匿名链定义禁止带等级。复制与相等比较使用归一化逻辑值。

以下是 compact JSON 的独立节点示例，省略与示例无关的默认字段。最后一行的按钮明确无动作。

```json
[
  {"ref":"n36","role":"button","label":["12"],"actions":["tap"],"tap_confidence":"inferred","bounds":[875,2699]},
  {"ref":"n40","role":"button","label":["45"],"actions":["tap"],"bounds":[1022,2699]},
  {"ref":"n44","role":"button","label":["分项"],"actions":["tap","long_press"],"tap_confidence":"declared","bounds":[410,300]},
  {"ref":"n45","role":"button","label":["暂不可用"],"bounds":[410,420],"enabled":false}
]
```

#### 6.5.2 固定基线差异与还原

在 `SetNode`、`ReadSetNode` 使用能表达三态的 `Field[*TapConfidence]` 或同等表示。字段未出现是“不改”，显式非空是“设为该等级”，显式 null 是“取消适用”。在 set 中 `native` 也必须能明确写出。两套空值判断、根交互检查、规范表达、复制与字节计算都包括这个字段。

**对每个保号、同角色节点，比较基线与当前逻辑值。** 表内是 `set.n7` 的内容，示例假定除表中列出的字段外均未变化。每一行都相对于其左侧所述的独立 full。`actions` 如有其他能力必须给出完整新动作数组，不能只发增量动作名。

| 基线 → 当前 | 规范 JSON 变更 | 还原结果 |
| --- | --- | --- |
| 无 tap → native | `{"actions":["tap"],"tap_confidence":"native"}` | 第一次取得原生点击，不能沿用“不适用” |
| 无 tap → declared | `{"actions":["tap"],"tap_confidence":"declared"}` | 同一原子变更新增点击和声明等级 |
| native → declared | `{"tap_confidence":"declared"}` | 只有来源变化也是一次可见变化 |
| declared → inferred | `{"tap_confidence":"inferred"}` | 不能把含相同动作的两棵树判为相等 |
| inferred → native | `{"tap_confidence":"native"}` | 不可通过省略字段恢复默认值 |
| 任一有 tap → 无任何动作 | `{"actions":[],"tap_confidence":null}` | 同时清空点击与等级，空数组保留 |
| 有 tap 和长按 → 只留长按 | `{"actions":["long_press"],"tap_confidence":null}` | 不产生长按等级 |
| inferred 且增加长按，点击证据不变 | `{"actions":["tap","long_press"]}` | 沿用原来的 inferred |
| 只有推断主规则从 G 改为 I，其他公开内容完全相同 | 不产生该字段变更 | 公开值仍为 inferred。新快照必须保留新证明，旧绑定重验仍按 §4.9 拒绝 |

先对照指定 full 的**逻辑值**，原子应用 `set / add / remove / children / replace`，再校验最终图。无基线解码时先校验成员类型和枚举，能本地判断的矛盾立即拒绝。需要基线才能判断的配对在 Apply / ReadApply 完成前检查。禁止修改原基线后再尝试回滚。下面三种输入都不能悄悄修成 native。

1. 基线无 tap，set 只增加 tap，缺少显式等级。
2. 基线有 tap，set 删掉 tap 却没有清除等级，或只清等级而保留 tap。
3. 任何最终无 tap 的节点带有非空等级，或 root/context 通过 set 写入这一交互字段。

`add` 和合法 `replace` 内是完整定义，使用完整节点默认值，不继承被替换对象。删除节点不另发清除 set。保持[同一 ref 角色改变或根改变不可生成差异](../../../../internal/observation/diff.go#L103)的限制。例如同号 view 经 compact 变成 button，先放弃这份基线，若无其他合规基线则发 full。不能靠 replace 绕过角色门禁。

[等值与基线选择](../../../../internal/engine/capture.go#L455)要区分公开可见变化和纯私有规则变化。仅等级变化不能被 `EqualCompactContent`、`EqualPublicTreeContent`、规范摘要、差异优化或缓存命中吃掉。若对象只存在于详细树，compact 可以无变化，完整树仍不同。无论是否复用对外表示，本次观察绑定的 Capture、Source 和证明必须来自本次合法候选。

#### 6.5.3 MCP 文本、结构化投影和探针

`result v4`、`shell v2`、`timeline v1`、MCP 传输协商与 14 个工具保持原版本或数量。节点正文增加封闭标志，严格读者需要同时升级。compact 升 `tree v6`，详细块升 `inspect v4`。块头其他字段、缩进、结束标记、几何短写、短 base、转义和已有动作顺序不变。工具描述如包含旧说法同步更新，工具目录指纹以实际构建为准。

| 位置 | 编码 |
| --- | --- |
| `tree v6` 完整节点、`+`、`=` | 恢复角色默认动作和 `!tap` 后才解释等级。在全部动作词及默认动作否定后、`enabled` 等状态标志前写 `tap_confidence=declared` 或 `tap_confidence=inferred`。默认 native 省略 |
| `inspect v4` | 详细树必须有显式 `tap` 才能带等级。动作词之后、其他标志之前写同一标志。沿用几何、角色省略和两空格缩进，不靠 button 默认动作 |
| `~` 行 | 字段顺序为 `label → actions → tap_confidence → bounds → enabled → focused → selected → checked → value → hint → protected → axis → resource → truncated`。等级可为三个小写词或字面量 `null`，无引号。actions 仍是 JSON 数组 |
| HTTP、structured、MCP 嵌入 JSON | 统一使用协议对象的 JSON 语义，不能用文本中省略了默认 tap 的表象替代实际动作数组 |

以下是完整节点与相对不同 full 的独立差异行示例，不能拼成针对同一个 ref 的一份 delta。

```text
n40 button 1022,2699 "45"
n44 button 410,300 "分项" long_press tap_confidence=declared
n45 button 410,420 "暂不可用" !tap enabled=false
n46 310,760 tap tap_confidence=inferred
~ n7 tap_confidence=declared
~ n7 tap_confidence=inferred
~ n7 tap_confidence=native
~ n7 actions=[] tap_confidence=null
```

标志按规范顺序唯一出现。完整文本出现冗余 `tap_confidence=native`、null、未知值、重复或乱序、`!tap` 和非空等级同时出现、详细树没写 tap 却带等级，探针均判不合规。不要把引号内的 `"tap_confidence=inferred"` 当标志。老文本可用于历史离线对照，新版在线链路必须核对当前块头，不能吞掉未知标志。完整性仍以 `end tree / end inspect / end result` 等终止行为准。

[固定基线选择](../../../../internal/engine/capture.go#L881) 仍只选同会话、同显示、年龄严格小于 180 秒的合格 full，当前基线跨度 1–12，备用 1–10。按本次观察 ID 和实际 `tree v6` UTF-8 字节比较，delta 必须严格小于对应 full 的 80%，等于 80% 回 full。新标志和短 base 都计费。客户端始终对照命名的 full 独立应用，不能叠在上一份 delta 上。缺基线或跨契约升级时重新取 full。

#### 6.5.4 错误候选和调用方决策

[现有候选结构](../../../../internal/engine/act_target_shared.go#L699) 保留 `ref / role / actions / bounds / relation / executable` 六个必备成员，增加一个可选 `tap_confidence`，按候选自身完整动作集使用完整节点默认值。所有通过同一构造器输出的静态、文本、滚动和零派发候选同规。动作不是 tap 的候选若同时有 tap，字段仍只解释其点击。干跑的 `executable` 继续对应**本次所求动作**，不能从等级推出。最多四项的筛选、顺序和关系名不变。

```json
{"ref":"n44","role":"button","actions":["tap"],"tap_confidence":"declared","bounds":[360,240,460,360],"relation":"child","executable":true}
```

**两类候选有不同的生命周期。** 新增的等级跟随候选原有生命周期，不新增记录通道。

- **认领前的静态指导。** ref 属于原 O。候选及其 `tap_confidence` 作为历史操作错误的一部分保留在该 P 的现有记录内。首次响应、`status(P)` 与重复 P 的嵌套对象分别深复制，互不污染。即使 O 已退休，也只回放当时事实，不重采、不改判、不给旧 ref 授权。见[深复制与历史重放测试](../../../../internal/engine/act_tap_scope_test.go#L1671)。
- **认领后零派发的即时诊断。** 仅在成功交付新 O 后，按新 O 追加 `candidates` 和 `blocking_refs`。它们及其中的等级不进入已保存的错误，不随 `status(P)` 或重复 P 返回。见[先保存再加诊断](../../../../internal/engine/act_recovery.go#L165)及[重放断言](../../../../internal/engine/act_recovery_integration_test.go#L534)。同步修订 [errors.go:38–43](../../../../internal/protocol/errors.go#L38) 注释时要写明适用分支。

`target_actions`、`ancestor_actions`、`blocking_refs`、`target_center`、既有 warning 和恢复结构均不扩字段。调用方需要核对原目标、祖先或阻塞者时，用对应观察的 ref 做 inspect。无 `tap_confidence` 的拒绝详情不能推导出目标有原生点击。

**本次不增加派发结果上的可信度。** 对被动标签请求，可信度在实际承接点击的候选节点上。通过冒泡或委托时，快捷结果不保证列出执行侧等级。调用方若需要明确选择某个等级的对象，优先直接选择阅读树给出的操作单元。等级不构成最终接收者回执，涉及业务状态变化时仍须核对后观察。不能因为疑似操作的效果不显眼而自动重试。

#### 6.5.5 文档与版本同步

实施时同步[接口](../../../../docs/interface.md)、[MCP](../../../../docs/mcp.md)、[架构](../../../../docs/architecture.md)、[客户端](../../../../docs/client.md)、[维护采证](../../../../docs/maintenance-evidence.md)、[控制协议](../../../../docs/control-protocol.md)、[接入](../../../../docs/integration.md)、[发布](../../../../docs/release.md)及实际受版本、示例、命令影响的[运行手册](../../../../docs/runbook.md)、[快速上手](../../../../docs/quickstart.md)、[评测说明](../../../../docs/benchmark.md)。检查根目录两种语言的 README、[仓库内调用指引](../../../../skills/mobile-use/SKILL.md)及评测离线响应，不改用户机器上的外部技能或宿主配置。

正式文档只写落地后的行为。共同契约按当前精确匹配规则隔离新旧接入，独立 STOP 的例外不变。接口文档要有“无 tap 不适用”“完整节点默认”“set 省略沿用”“角色变化退 full”四类例子。调用指引使用三档的操作含义，避免要求调用方了解 Java API。正式文档审计在实施阶段另行执行，本次提案审阅不替代该审计。

## 7. 预期效果与能力边界

### 7.1 能治什么

| 场景 | 预期改变 | 如何证明 |
| --- | --- | --- |
| 原生属性真、动作表未报告 16 | 保持原生点击和既有禁用状态 | 同一个 ref 对照动作表正常、空、读取失败三份夹具 |
| 原生不为真、存在标准 16 | 声明节点自身可点，标签不再自动穿透已有父级 | 父子不同计数器，分别命中各自安全区 |
| 有触摸监听器的紧凑图文单元 | 外层有可操作身份，符合既有提升条件时直接看到一个带等级的 button | 看完整树 Source、compact 归并、真实接收者和后观察 |
| 一组明确入口中漏一项，或同列表少报一行 | 在限定同构证据下补齐该项，不能扩散到没有直接依据的相邻项 | 固定其他条件，逐一移走直接参照或重复锚 |
| 标准按钮仅有角色 | 仍能读出 button 和禁用等状态，无点击时显示 `!tap` | 对照类名、无动作和其他优先角色 |
| 只变证据等级 | 读者能还原变化，新计划基于新证据。旧计划不能在降级后继续执行 | 同号差异回放和跨帧拒绝对照 |
| 稀有窗口元数据缺失 | 不再错写主屏，不输出看似完整的错误父链 | 缓存零读、未命中、孤立根和跨屏控制组分别断言 |

### 7.2 不能治什么

| 现象 | 原因与残余风险 |
| --- | --- |
| 完全自绘、无语义子树、只留孤立图标或一串数字 | 缺少承接单元或组合证据。不能凭短文本、资源、重要性或历史点位推断热区 |
| 和触摸控件完全同形的静态计数器 | 应用可显式标重要或提供相同无障碍属性。两份可见事实相同，纯函数必须输出相同结果，至少可能误判其中一份 |
| 声明 16 仅为无障碍服务实现，实际屏幕触摸未消费 | 应用可以分别处理无障碍动作和触摸。declared 仍可能点不动，不能自动改用 `performAction` |
| 可点击父级与声明子级共享整块区域 | 独立子级会缩小父级可用区，可能触发合法委托或让父级无点可选。这是保留子级身份的真实代价 |
| 同一个 ref 的不同路径打到不同子区 | 直接按钮和文字冒泡各有选点约束。触摸监听器可能按局部坐标、手势时长、按下或抬起处理 |
| 多层级、动态占位、图片带描述、按钮带二级操作、被裁剪或有触摸委托 | 为避免猜错承接对象，有意拒绝一部分推断。委托存在性不能证明被代理方、真实区域或接收优先级 |
| Android 未返回节点、权限隐藏内容、嵌入页语义不全、无窗口清单的旧回退 | 关闭请求压缩不能恢复系统未提供的节点。旧格式可读不代表拥有新推断必需的证据 |
| 动画中换页、同签名替换、应用临时拦截触摸 | 新帧也只是提交前证据。两次同级、同规则仍不能证明物理接收者不变 |
| 贴吧两例或所有其他应用同样恢复 | 只有 XML 下游证据，不能把小黑盒静态绑定或合成夹具的结果推广过去 |
| 对推断准确率给出一个稳定百分比 | 本次调查集中于一个版本的一页。重复遍历不能当成独立应用样本，标记也不代表经过校准的概率 |

### 7.3 成本

- **设备与时序。** 不增加正常观察、预览或重验的设备读取轮数。现有回退和条件重试照旧。每个可见节点增加动作枚举和局部 getter，Java 增加 XML，Go 增加解析、一次帧内分析以及投影与重验字段。若旧设备原先真正压缩，节点本身也会增加。现有同机样本的 80 → 30 是打开压缩的对照，不能倒推本次变更一定增加 50 个节点或节省多少毫秒。
- **字节。** 仅两项新增 XML 属性，若均出现，ASCII 片段 ` a11y-click="false" tap-hints="0000"` 为 36 字节，true 少 1 字节。可选窗口缺失标记另计。普通 MCP 行 ` tap_confidence=inferred` 或 ` tap_confidence=declared` 各增加 24 字节。完整节点 native 不增加该标志的字节。实际总成本还有新增的动作、节点、角色、资源、归并结果、JSON、快照与基线选择，必须按实测分栏。
- **调用方。** 疑似按钮可能节省一次 inspect、拒绝或人工选点。误识别也可能增加静态阻塞、警告和认领后的重验拒绝。不能只比较最终树的字符数或成功发出多少次点击。
- **日志和存储。** 不增加生产事件与文本日志。维护包沿用原有生命周期与预算。正式版不会因此把额外 XML 或动作列表长期存入账本。

## 8. 验证计划

以下全是实施后的验收要求。§1 的实机与合成调查只能证明旧行为。提案阶段不报告这些用例已通过，不部署 APK，也不对真实内容执行点击。

### 8.1 单元测试与离线回放

先将 [JVM 先红条件](../../../verification/xiaoheihe-a11y-live-evidence.md)固化为可重复测试，用真实适配器或从它抽取且由它调用的最小生产函数覆盖赋值点。保留至少一条经过真实适配器、序列化器和 Go 解析器的跨层对照，不能只在测试里手写已经“修好”的 XML。另建面向新语义的红例。初次失败要区分基线符合旧契约和确有实现缺陷。

**采集与原始事实。**

| 编号 | 控制变量 | 预期与反向对照 |
| --- | --- | --- |
| A01 | 普通、维护、GET 命中、404 回退、其他错误与预算耗尽 | 正式请求一律 false、50，manifest 一致。非 404 不追加回退，404 不重置期限。恢复 `device.go:632` 或 `:691` 的 true 时分别失败 |
| A02 | wrapper 与 UiDevice 上次状态相反，先 true 后 false，再重复 false | 在等待前同步两处。探针读回 flags 与预期同向。设置失败不可继续生成伪成功 |
| A03 | 缓存 8 命中、窗口 9 未命中可读、9 读空、孤立未知根、真实屏 0、目标屏 47、已知其他屏 | 8 零读，9 已知保留，9 未知不写 0、跨窗不借父屏。恢复原三元表达式必须使“未知不得标 0”断言失败 |
| A04 | 新同窗连续继承、ID 缺失/无效、标记与显示冲突、旧 XML 缺省、合法空屏 | 只允许已证明的同窗继承。缺失位不造 text-source。冲突失败，旧 XML 可读，真空屏仍可观察 |
| A05 | C、A 三态全笛卡尔积，叠加启用真/假/未知 | 按 §4.3 逐格断言原始存在位、有效动作、投影、门禁。无新证据时不改变旧版原生动作 |
| A06 | ID 16、16 带任意标签、空表、重复 16、非 16 同名、含相同 bit 的其他 ID、焦点/选择、部分枚举失败 | 仅精确 16 给声明正证据。读取未知不作假。去掉标准动作采集后仅声明点击用例必须红 |
| A07 | 新提示位逐位切换、未知或越界位、格式错、重复属性、空子槽、不可见子与深度截断 | 已知零不同于省略。提示源失败不抹掉独立 A。空子槽阻断对应推断，原有隐藏孩子过滤不重复访问 |
| A07a | C、long-clickable、checkable、visible-to-user 等原始值分别缺失、合法假、畸形和真 | 不可解析值不满足任何推断所需的已知布尔。C 畸形且 A 真仍产生 declared。既有无关展示兼容性保留 |
| A07b | XML 依次为 `D₁,X(异屏),D₂,U`，或 U 多一条被异屏过滤的分支，另有 Java 过滤不可见槽的对照 | 前两种均不得靠筛选后的结构命中有关规则。后者按 XML 已出现的连续孩子判定。断边重挂不恢复推断，直接证据不变 |
| A07c | 真单矩形、非矩形、Region 为空或异常、旧 XML 无来源、新字段非法、原始 touchable 缺失或错误 | 仅成功读取且严格解析的单矩形可供推断。非法新字段报格式错。既有窗口与坐标路径的兼容矩形处理不变 |
| A08 | 维护包同帧 XML、Capture、Source、完整树、compact 与 manifest，旁证超限 | 逐索引核对，证明回算一致。故意篡改派生表不会被当作有效输入。源超限保留原错误和槽行为 |

**组合判断和角色。** 对各规则单独建立一个只依赖它的正例。验证某条规则失败时要先使另两条不成立，避免仍有另一条完整规则导致测试误读。

| 编号 | 控制变量 | 预期与反向对照 |
| --- | --- | --- |
| B01 | §4.6 的四层结构加两个直接邻居，另造无邻居 I 对照 | 外层唯一 inferred，G 优先。拿走一个邻居后为 I。再关重要性则无自身点击。内层、图、文不复制动作 |
| B02 | I 的重要性、焦点、标题、窗格、状态、live、range、span、hint、委托、自身说明分别单独改变 | 任一必要条件不满足则 I 失败。孤立重要 TextView、单个 image、资源尾名含 button 均不授权 |
| B03 | G 的三种缺项位置、横竖、反序、native/declared 混合参照、不同包装和容器类名 | 合格项都可补齐。去掉任一直接证据、插入额外兄弟、改变图文方向或只保留等宽外框则失败 |
| B04 | `D,D,U,U`、`D,U,U,D`、反向遍历和多个等价三元组 | 前者只有靠两个 D 的 U 可由 G 补齐，后者不能靠 G 补齐。反向枚举候选不改变结果，推断永不当参照 |
| B05 | R 的三个行模板、非空重复文字资源、相同尾名不同全名、重复两次的同 ID、标题或行内按钮 | 只接受完整重复行。去掉可滚动父级、任一必要锚、改成一段纯文或加入子按钮均失败 |
| B06 | 形态尺寸、比例、间距、公共交集、叶中心极差、Unicode 长度、包装深度与节点数的临界值 | 在界、界内、最小可表达越界分别断言。清理前后长度不同、零宽字符、代理对和极端整数不造成溢出或错误授权 |
| B07 | 收敛纯函数直接注入同叶等框嵌套、同级异框与祖孙不同叶。另从合法原树构造同窗等框兄弟、独立交互后代、G 与 I 同时成立 | 防御测试按冻结集合唯一化或放弃。端到端测试覆盖可达冲突和遍历顺序不变性。直接点击始终保留 |
| B08 | 新排除位缺失、跨窗、屏裁剪、自身窗口区域来源不可信或非单矩形、损坏或溢出清单、禁用、受保护、焦点和滚动冲突 | 拒绝依赖这些证据的推断。已有 native/declared 不被改写，另用已知上层窗口遮挡的正例确认身份保留、点位受阻，执行门禁不变 |
| B09 | 六个明确类名、有相同后缀的自定义类、可勾选、可编辑、可滚动、无标签容器、无字叶 | 角色顺序、动作独立、无字容器可提升、无动作 button 为 `!tap`。仅改类名不能产生点击 |

**树、协议与工具。**

| 编号 | 控制变量 | 预期与反向对照 |
| --- | --- | --- |
| C01 | 同一帧经 Build、Candidate、CandidateAgainst、Preview、详细及 compact 投影 | 同一来源动作与等级一致。提升使用外层 ref 和几何。增加独立声明孩子后不归并 |
| C02 | 完整对象、链、add、replace、只改等级、删除 tap、恢复原生、其他动作同时变化 | 按 §6.5 逐例 JSON 与文本往返。完整和阅读两套均满足 `Apply(base, Diff(base, current)) == current`（可表示时）。删除任一复制或比较分支测试必须红 |
| C03 | 完整 null、无 tap 带等级、未知值、大小写、复写、错误类型、根或 context 写入、错误省略、跨基线 | 严格拒绝，原基线保持不变。明确 `native` 的 set 和取消适用的 null 都不能被空值优化吞掉 |
| C04 | 同号角色变化、替换闭合区域、不同 full 基线、短 base、精确 80%、跨度和 180 秒边界 | 角色变化淘汰相应基线。按真实 v6 字节选最短合法结果。等于 80% 不发 delta，不能串联两份差异 |
| C05 | 仅等级改变、仅 G → I、只在详细树改变，另造等值候选与保号冲突 | 公开变化可见，私有规则单独变化不泄漏，最新 Capture 仍更新。既不滥换 ref，也不复用旧证明 |
| C06 | 候选六字段加可选等级、动作否定、详细显式动作、乱序标志、引号内伪标志、截断正文和错版本 | HTTP、typed client、MCP structured 与规范正文一致。探针能拒绝人为删除等级、假冒默认和不完整正文。静态候选携等级历史重放且深复制，修改首次候选的等级、bounds 或 actions 不污染后两者。重验即时诊断不重放 |
| C07 | XML、内部快照、保留总量、compact、inspect、维护包各自的临界字节 | 触发真正生效的上限与对应错误，不能通过删等级、裁动作或改采集开关回避。对照超限前后边界 |

**输入、恢复与并发。**

| 编号 | 控制变量 | 预期与反向对照 |
| --- | --- | --- |
| D01 | 三档分别作为直接、祖先、共位、同视口执行对象，切换 bubble | 同一规则下均可入选。关闭 bubble 只影响原定分支，验证局部优先和整域回退的真实点位 |
| D02 | 原生父、声明子、被动孙，另造父子同框、存在小控件或同等级歧义 | 子级独立，父级避让，孙按最近合格边界。改变等级不能消除歧义或越过内部禁区 |
| D03 | 静态与新帧的三档互换、主规则互换、丢 tap、被动变主动、邻居换号、冗余 A 翻转 | 唯一匹配且证明失效时 `capability_changed`、零派发、原 O 退休。A 冗余变化不单独拒绝。恢复候选也不可绕过该检查 |
| D03a | L1 容器点击。首帧原目标丢失，唯一合格重锚对象换档，预置第二帧恢复原档 | 重验只取首帧，返回 `capability_changed`，仅记容器重锚，零派发。去掉外层错误优先分支后该例必须红 |
| D03b | 两个合格重锚对象中仅一个等级相同，另造无唯一候选和唯一同档对照 | 不用等级消歧。无唯一对象维持原恢复边界，唯一同档者仍要通过完整作用域与落点检查 |
| D04 | 四级梯队、同窗多重集、被动透传、祖先事后新增动作、坐标固定点、双击或缩放竞争、原始滑动 | 依入口使用有效边界。保留原有硬禁区、同级重验、warning 与坐标窗口语义。无新增非 tap 动作 |
| D05 | 初始禁用后启用、推断提交、写后目标变化、选择导致滚屏、提交未派发或回执丢失 | 提交与普通重试分类分开，写入至多一次、提交至多一次。partial、uncertain 与实际阶段证据相符 |
| D06 | 编辑框焦点使属性改变、近邻声明按钮、密码输入框、只有可点击容器而无编辑器 | 不扩大文本写入、焦点容忍或自动提交权限，确认原有编辑器约束仍有效 |
| D07 | 准备途中取消、基线选择中 STOP、认领后截止、派发前代次变化、迟到候选和重复 P | STOP 不等树算法，迟到不发布，不二次派发，不归还已认领 O。用可控阻塞和实际入口期限证明 |
| D08 | 伪设备复用同一原始切片、跨工作预览、不同屏同 index、异常图和最大兄弟数 | 源数据不被回写，帧间不串表、不泄露，计算有界、可中断。集成入口未准备即消费有效身份应使测试失败 |

### 8.2 实机与系统级

#### 8.2.1 测什么，谁来测

由实施主代理亲自执行全量测试、实机部署、验证与结果判定。先用离线反馈收敛，再集中执行正式回归。不让子代理代跑，也不对真实帖子试点。测试目标 APK 只用于可控夹具，与正式手机单 APK 交付、Windows 主机探针分别记录。

1. JVM 入口为 `./android-control/test.ps1 -SkipWeb`。覆盖真实适配边界，必要的 Android 桩只模拟系统输入。评测离线夹具按 [评测说明](../../../../docs/benchmark.md) 使用 `./eval/.venv/Scripts/pytest.exe eval/tests -v`。针对基线红例可单独运行限定名称的测试。
2. 代码和文档收敛后，使用 Go 1.27 系列、`GOEXPERIMENT=jsonv2`，集中执行 `./scripts/test-nonengine.ps1` 与 `./scripts/test-engine.ps1`。记录非引擎包和引擎组覆盖、失败与原因。不得反复重跑同一部分挑选结果。超时用例确认真实入口的默认时限、传参和优先级。
3. 使用 `./scripts/build-probe.ps1 -Isolated` 构建 Android 测试目标。场景在既有 ObservationFixtureActivity 中扩展，使用本地计数、可复位状态和无外部副作用的模拟提交。真实设备上的计数放在测试单元之外，不能作为规则的文字锚。对照两组时保持屏幕、字号、密度、横竖方向和布局一致。
4. 对照组用相同夹具和固定输入分别记录基线与候选实现。优先在同次原始事实上离线切换旧、新投影，单独比较采集请求的差异。需要旧版真机读数的，在覆盖安装前完成，不能为比较卸载、清库或反复降级。明确区分真实基线、离线重算与合成输入。

#### 8.2.2 可控命中试验

每个可点场景准备一个独立可读的事件计数或接收者标识。记录原始属性、预期操作单元、详细 ref 与 compact ref 的关系、静态判定、是否认领、重验结果、实际派发次数、接收者变化和后观察。不同路径用新的合法 O 和 P。直接与冒泡不能分享一次输入结果。

| 场景 | 操作与通过条件 |
| --- | --- |
| 原生按钮组 | 常规 Button、可点击但去掉 16 的按钮、禁用按钮、相邻可点参照。原动作保留，启用者各自计数加一，禁用者拒绝且无输入 |
| 声明子级 | 父级原生，子级在无障碍初始化时保持 clickable 假、增加标准 16，子级真实触摸单独计数。先验证系统实际交付了这组冲突，再分别点子级和父级剩余区域。每次只有预期接收者加一 |
| 仅无障碍声明的反例 | 保留 16，却没有消费屏幕点击的实现。观察应是 declared。记录屏幕输入回执和未触发无障碍动作处理的事实，不得追加 `performAction` 或补点 |
| 小黑盒同构夹具 | 左侧外层触摸、中右两项正常点击，左有等框内层、图、短文字。验证外层唯一 inferred，详细文字无 tap，compact 给出一个按钮。分别直接点外层、默认冒泡点文字，二者各命中一次。关闭冒泡点文字应在认领前拒绝 |
| I、G、R 分离 | I 无邻居。G 使用重要性为假的候选与两份直接参照。R 使用三行重复资源及真实滚动父级。检查每条规则有单独真阳性，逐项撤掉必要条件后不能凭同一条规则继续获得 tap |
| 交互与遮挡 | 同框委托、被动共位、独立子按钮、异窗遮挡、同窗小控件和被动展示行。合格者按现行资格进入，永久禁区不让位，至少各有一个通过与一个拒绝的系统对照 |
| 旧 O 失效 | 保持目标唯一可匹配，确保变化实际导致 `declared → 无`、`G → I` 或 `I → 无`，普通点击零派发、原 O retired。新 O 交付成功时按新事实读树，G → I 的公开值仍是 inferred。写后整个重验额度内持续失效时，确认一次写入、零次提交及部分结果 |
| 旧 O 仍有同一证明 | 分别令 C 始终真而只改 A，G 的两份合格参照换号，G 成立时切换 U 的重要性。其他身份与安全条件都通过时不得仅因这些变化拒绝。另测提交首帧换档、第二帧恢复原证明，确认只提交一次 |
| 相同事实的双胞胎 | 同一布局分别安装、移除真实监听器，用显式重要性让可观测输入相同。先核对参与判定的每一项，确实相同才归为双胞胎。两者必须同判。未消费触摸的一项若获 tap，按误报计入，禁止藏在“已派发”中 |

**通过口径。** 每个独立正例至少复位后重复 3 次，每次重新观察；每个明确反例至少检查一次。原生和已知声明不得漏认，I、G、R 各自的确定正例必须命中正确对象，指定反例中不能出现规则外授权。受控可消费正例每次目标计数恰加一，非目标增量为零。静态拒绝、耗尽重验和 STOP 反例均无未授权输入。若 Android 没有实际产生设计的冲突组合，说明夹具未命中，不能用它证明实现通过。

**统计口径。** 运行前按夹具定义固定独立控件清单，使用“场景、布局变体、实际承接对象”去重，预标注真实可消费触摸与否、预期证据类别、预期接收者。双胞胎的两种变体各计一个对象。预期类别从原生属性、标准声明、组合证据或已知超出首版能力的情况划分，不使用本轮预测生成真值。重复三次仅报告稳定性。

| 指标 | 计数依据 |
| --- | --- |
| 总体精确率与召回率 | 对有接收者真值的独立控件，正确识别可消费对象为 TP，给不可消费对象授予点击为 FP，可消费却漏认目标为 FN。给错误对象授予点击同时漏掉正确对象时，两项分别计入。报告 `TP / (TP + FP)` 和 `TP / (TP + FN)` 的分子、分母，零分母记不适用 |
| 分档精确率 | 以**实际输出等级**分组，分母为该档有真值的所有预测点击，分子为其中真实可消费的正确对象 |
| 分档召回率 | 以**运行前标注的预期证据类别**分组，分母为该组全部真实可消费对象，分子为其中被识别出自身 tap 的正确对象。漏认没有输出等级，仍留在原组。已知超出规则的触摸对象也进入总体分母 |
| 证据等级与物理效果 | 另列预期档位与输出档位交叉表（含未识别）、原生损失、新增目标、邻近目标退化、误命中、未消费、未知接收者及派发次数。命中正确对象但档位错误属于等级错误，不能由总体召回掩盖 |

仅无障碍声明且不消费屏幕触摸的反例可以在声明识别上正确，同时在屏幕识别中计 FP。双胞胎同判导致的误报也必须进入总表。真实可消费对象因某次选点未能触发，单列为实际命中失败，不倒改夹具真值。无接收者标注的业务页面只报告可观察现象，不能当作负例。

#### 8.2.3 受控复查真实页面与成本

- 主设备以已核实的 OnePlus 为对照。若同类页面仍可借入且有相应操作授权，先确认主屏任务与空闲状态，再按正式引擎 `start → app list → claim → observe / inspect → handoff(restore_foreground=true) → end → status` 复查。只读核对外层、包装、图、文字、两个参照、其他新增目标和恢复事实。不发送真实帖子 `act`，包括预期拒绝的请求。旧 ref、旧 task、旧中心不可复用。
- 对新样本记录每条必要条件的真、假或未知。若确实满足 §4，则必须产生对应的点击和阅读形态。若未命中，定位第一个不满足的条件以及其他独立规则能否通过。页面、版本、授权或前台条件不具备时如实列为未执行，不能把同构夹具当成真实页面验证。不得为了一个页面静默删掉反例门禁。
- 正常采集和维护逻辑共用同一 Java / Go 路径。使用同版本的受控取证测试检查真实服务开关和未压缩结构。维护导出格式优先用 JVM、Go 与离线包验证。正式交付保持 `maintenance_evidence=false`，不能为了检查 manifest 在发布 APK 内开启维护端点。若实施另行使用维护构建，单独核验其清单、记明环境，在交付前恢复普通签名版并重做正式闭环。
- 在同一静态小页、重复列表页和较大层级上，各取基线与候选至少 20 份有效样本。记录预热与失败次数、采集/解析/推断/投影/端到端时间的中位数和 p95、XML 和快照字节、完整与 compact 节点数、阅读正文与 delta 字节、full 回退次数。设备端不能拆分的耗时标为合并测量，离线分段另列。p95 用升序第 `ceil(0.95 × n)` 个值，超时另计，不能通过删除慢样本证明更快。
- 验收硬条件是正常采集次数不增加、限额不放宽、同一受控业务页不产生新增超时或超限、无因复用旧证明导致的误派发。压力夹具刻意越界时必须命中正确拒绝。耗时报告绝对值、差值和测量条件，不能将节点数变化代替性能测量或宣称未测量的提升。

#### 8.2.4 发布与主机独立验证

在正式文档审计、测试和实现提交完成后，由主代理基于**同一个干净实现提交**执行[发布流程](../../../../docs/release.md)与[运行手册](../../../../docs/runbook.md)。以下是实施阶段指令，示例不含任何私密值。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

1. 对照手机和 Windows 主机清单的完整源码提交、干净状态、版本、共同契约、工具目录指纹、文件大小和 SHA-256，另核对 APK 签名、Android versionCode 与普通构建标志。确认没有旧活动会话、目标手机与配对归属无误后才执行 `adb -s <已核实设备> install -r build/release/control.apk`。保留私有数据、日志边界、密钥和原配对，不卸载不清库。控制 App 启动手机服务及 HTTP MCP 后核实新实例。
2. Windows 磁盘替换目标为 `build/mcp-probe.exe`，主机清单为 `build/host-tools-manifest.json`。Android 的 `probe.apk` 和 Windows 的独立探针不可互相替代。先检查 `adb devices -l`、`adb forward --list` 与设备归属，按需要建立或复用同设备的 `18881 → 18880` 与 `18883 → 18882`。有冲突选空闲本机端口，不覆盖无关转发。
3. 目标 OnePlus 使用 `MOBILE_USE_TEST_TOKEN_ONEPLUS`，Windows 优先读用户级环境变量，为空才读同名进程变量。若换用已明确核实的 Redmi，改用对应的 `MOBILE_USE_TEST_TOKEN_REDMI`。不跨设备试密钥。缺失或归属无误仍返回 401 时停在认证步骤，不能回显、要求粘贴或自行轮换。临时配置只放仓库外，凭据不进进程参数、日志或记录。
4. 新探针执行下列命令，检查 `RESULT PASS`、工具目录、发现说明、协商与独立会话闭环。[默认 smoke](../../../../scripts/mcp-probe/main.go#L63) 的[动作检查](../../../../scripts/mcp-probe/checks.go#L1543)发的是 BACK。它证明独立进程和协议通路，不能代替下面的带标记点击验收。分别记录磁盘替换、独立进程、专项行为与依赖方切换。依赖 Agent 的配置与宿主重连由用户处理，探针通过不能代替宿主切换。
5. smoke 收尾后，用独立的受控 Streamable HTTP MCP 客户端通过同一已核实转发，以 `both` 模式执行下列专项流程，不新增生产工具。结束专项会话后再用正式 HTTP 进行同场景字段和状态对照。各会话独立创建 O、P 和 ref，不能跨会话套用。
6. 结束并核实会话清理，仅移除本次建立的临时转发、私有配置与受控临时样本。出现签名、配对、预算或契约不一致时保留可诊断的脱敏结果，禁止跳过清单或强行降级。

```powershell
./build/mcp-probe.exe -transport http-remote -config '<仓库外私有配置路径>' -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

**专项 MCP 客户端的复现顺序。**

1. 初始化并检查目录，`start` 后在受控显示打开测试目标。准备能稳定保号的同一带标签按钮，初始 C 真，A 真。另有固定的 I 或 G 夹具。加足稳定的无关内容，使单字段差异相对 full 有明显字节优势。
2. 用 `observe(full=true)` 固定一份 full。比较同一次响应的 `tree v6` 与 `structuredContent`，确认原生默认值、推断外层的 ref 与等级。用同 O 的 `inspect` 核对 `inspect v4` 及详细层级。
3. 由夹具把目标改为 C 假、A 真，保持动作、标签、角色、位置和其他身份条件不变。在原会话取新观察，不强制 full。要求取得基于已知 full 的非空等级差异，逐项解析 `~` 与 JSON 后还原。若未保号、基线不合格或收到 full，保留原因并修正夹具或实现，不能当作该项已覆盖。
4. 对当前观察检查同 ref 已变 declared，点击它并读出独立计数。用下一份有效 O 对推断外层做同类测试，检查另一个计数和无额外派发。按 `end`、`status` 收尾。
5. **反向差异单独固定基线。** 另起干净会话，先把夹具置为 declared 再打开该页，取得带 declared 的 full。仅把 C 恢复为真，读取差异，实际解开 `base` 短写，核实它指向同 ref 为 declared 的 full，再断言 `tap_confidence=native` 与 JSON 显式赋值。若选择了早先的原生 full，零差异可能完全合法，但没有覆盖这项恢复测试。不能把上一份 delta 当作基线。核实收尾并将专项结果与 smoke 的 `RESULT PASS` 分列。

### 8.3 验证记录

实施时新建 `maintenance/verification/tap-capability-and-confidence.md`。记录实现提交、构建命令、设备与系统、应用版本、数据来自原始观察还是合成、首次失败与修正、逐条执行结果及未执行原因。包括主机两份清单的核对、APK 覆盖与数据保留、临时资源清理以及依赖方是否切换。日志中没有的结论不要靠猜测补齐。

建议每个动作留一行可复核统计，列出场景编号、C/A、主规则、预期与实际承接者、静态结果、认领、重验、派发次数、回执、业务计数变化、树变化、后观察和结论。误报、漏报、同形不可分样本与非目标计数变化各有位置。保留汇总和合成用例，不提交原始业务树、截图、账号、正文、令牌、私有路径或设备标识。

## 9. 已定事项

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 范围与交付 | 目录式备忘与正式提案。仅 tap，其他动作复用流程样板，不能直接继承本版规则 |
| 上游 | 正式关闭压缩，同一遍历，保留深度、可见性与预算。窗口缺陷独立修复、独立验收 |
| 冲突 | C 真保留 native，仅 A 真保留 declared，父子都有身份。仅双假且证据完整才考虑推断 |
| 推断 | 方案 B，三条规则与固定阈值、冻结直接参照、真实容器唯一化、委托只排除不扩区 |
| 调用与重验 | 疑似点击正常参与全部现有 tap 入口。不要求显式 ref，不增加开关。重验依赖同档及同主规则 |
| 字段 | `tap_confidence`，封闭三档。完整对象有 tap 才有默认。set 未写沿用、复原写 native、移除写 null |
| 阅读与兼容 | 按钮提升保留外层身份，类名只增强角色。更新契约、阅读块、严格解析器与固定基线计费 |
| 证据与风险 | 执行与命中分开评估。不能区分的展示项如实计入误报。真实业务页只读复查，触摸验证在可复位夹具完成 |

### 9.2 决策范围

本稿设计项均已给出结论。确认对象是整份方案。实际阈值效果、设备表现与误判数量是实施验证结果，不能提前当作已知事实。若实施中需要修改判据、契约或时序，按[流程](../../../process.md)回到提案确认。

## 10. 实施顺序

1. **确认与冻结。** 提案审阅收敛、用户确认整稿后复核 HEAD、版本占用、受影响路径及设备条件。先固化窗口错误的先红对照和旧版行为，再为新矩阵、推断、线格式与重验增加各自反向用例。
2. **采集。** 修正窗口缺失与显示继承，统一关闭压缩，补 A 与提示位。验证缓存零读、错误路径、GET/回退、旁证来源和三态。此步与协议类型及离线夹具准备可并行。
3. **帧内识别。** 建立唯一准备入口与冻结表，逐条实现 I/G/R、去重和边界检查。将所有直接 Capture 与预览消费者接入。先证明原始属性未变、同索引同结论、旧帧不受污染。
4. **投影和交付。** 贯通角色、保号、两种树、完整定义与差异、compact 提升、MCP 文本与主机读者，补齐错误候选、维护包与评测夹具。对真实字节和原子还原做交叉检查。
5. **输入。** 在第 3 步的统一身份上贯通四种绑定、候选干跑、遮挡、重锚、提交与判稳。可同第 4 步分模块推进，合并后跑跨层对照。执行权威留在 engine。
6. **版本与收敛。** 只手改 `release/versions.json`，运行 `./scripts/generate-version.ps1` 及 `./scripts/generate-version.ps1 -Check`。按已落地行为同步正式文档、README 和技能。由独立只读正式文档审计者按仓库门禁审核实际涉及的 docs，处理发现并复检。主代理集中执行两份全量脚本、相关 JVM 与评测验证。
7. **先提交实现。** 保持本提案状态不变。按流程记录审阅取舍、测试和正式文档审计结论。使用该干净提交构建、核验两份清单，手机同签名单 APK 覆盖安装，保留数据。同提交替换 Windows `build/mcp-probe.exe` 并单独核验。
8. **实机与独立进程。** 主代理执行 §8.2 的受控命中、重验拒绝、最小业务闭环、可用的真实页面只读对照和双转发 HTTP MCP 探针。核实恢复与清理。依赖 Agent 配置和重连由用户处理，分开记录证据。
9. **再归档。** 写入实际验证与偏离理由，补 §11 和实现提交 hash，按真实覆盖选择归档状态。整目录迁入 `maintenance/proposals/implemented/`，重写并复核两份文件的相对链接，同步维护状态，另行提交归档。

## 11. 实现结果

主体实现 `03491b6a42411aa0628004e6b6a1300ba6385d17`，连续同窗证明补修及最终发布源码 `9383a5db7008be124559a4c5e39531c2fb4d0298`。[验证记录](../../../verification/tap-capability-and-confidence.md)按版本列出先红、实际命令、接收者、成本和部署事实。§0–§10 保留确认时的设计语境与基线行号。

### 11.1 已落地

| 提案条目 | 实际实现 | 检查结果 |
| --- | --- | --- |
| §4.2 完整采集 | [ShizukuHierarchyDumper.applyLayoutAndWait](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java) 在等待前同步两处设置。[设备采集](../../../../internal/android/device.go)的请求、回退和维护旁证共用 false 与深度 50 | JVM 适配器、GET/404 期限与实机 flags 三次切换通过 |
| §4.2 显示归属 | [ShizukuHierarchyXml](../../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java) 标记空元数据。[hierarchyBuilder.visit](../../../../internal/android/hierarchy.go) 在过滤前保留序位和连续窗口证明 | 混合格式的断档和跨窗也被拒绝。明确的屏 0 保留。纯旧格式对照可读 |
| §4.3–4.4 直接证据 | Java `collectTapEvidence`，Go [readTapEvidence](../../../../internal/android/tap_evidence.go) 与 [RawNode.DirectTap](../../../../internal/device/tap.go) 分开保存原始属性与标准声明 | 原生优先、声明子级独立、缺失不冒充假。受控父子分别命中 |
| §4.5–4.6、§5 组合规则 | [PrepareTap、scan、summarize、infer](../../../../internal/observation/tap_capability.go)、[几何与行匹配](../../../../internal/observation/tap_geometry.go)、[resolve](../../../../internal/observation/tap_resolve.go) 和 `WithTapProofs` 冻结本帧证据 | 三条规则独立覆盖。小黑盒只读观察得到一个推断外层，真实按钮未点。双胞胎同判且有一项误报 |
| §4.7–4.8 投影、保号和交付 | [Builder.buildAgainst、publicTapConfidence](../../../../internal/observation/build.go)、[ProjectCompactTree](../../../../internal/observation/read.go)、[ApplyTapSet](../../../../internal/protocol/tap_confidence.go) 及两套差异还原 | 无字外壳按原 ref 提升。两方向等级差异与完整定义省略均经实机核对 |
| §4.9 输入与重验 | [prepareCaptureTap](../../../../internal/engine/capture.go)、[tapPlan.changedTapProof](../../../../internal/engine/tap_scope.go)、[四路重验](../../../../internal/engine/act.go)、[容器重锚](../../../../internal/engine/act_rebind.go)、[提交](../../../../internal/engine/text_submit.go) | 直接、祖先、共位与同框均可用。相同公开等级内切换主规则也会拒绝旧计划。写后未提交保留已确认写入 |
| §6 协议和工具 | [EncodeFull、EncodeDelta](../../../../internal/treetext/encode.go)、[详细正文](../../../../internal/mcp/tree_text.go)、[checkTapConfidence](../../../../scripts/mcp-probe/tap_confidence.go)、[validateTAR](../../../../scripts/evidence-export/main.go) 与 [版本源](../../../../release/versions.json) | 0.82.0、契约 59、versionCode 86、tree v6、inspect v4。正式双清单和独立进程通过，评测 65 项通过 |
| §7–§8 测试与交付 | [TapCapabilityFixture](../../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/TapCapabilityFixture.java) 记录 DOWN、接收者、无障碍动作、写入和临时变档 | 30 个预标注对象，26 条正向路径各 3 次，7 条换证反例零触摸。三页两版各 20 对测时。最终普通版同签名覆盖，双转发探针通过 |

### 11.2 与提案不同或未执行

| 项目 | 处理及理由 |
| --- | --- |
| 起草与审核 | 按用户指定，提案使用继承本次讨论上下文的只读审阅者。两轮意见均采纳，逐项理由及复检见[备忘录 §7](README.md#7-起草审阅与取舍)。用户在实施阶段明确要求略过文档审核，未另做独立正式文档审计 |
| 两次实现提交 | 归档前混合 XML 对照表明，旧层级可读的显示值不足以证明连续同窗。补修在 `9383a5d` 单独落盘并从该提交重建两个发布产物。主体提交的完整动作矩阵没有全部重放，最终版重跑两份 Go 全量、独立探针、正反差异与点击、30 对象、三页成本和真实页只读闭环 |
| 同组等价参照 | 原始序位从小到大扫描，仅保留主规则，未另存最左三元组的序号。等价参照换号不能改变证明，冲突方向仍否决。处理次序与目标唯一性由遍历和冻结表保证 |
| 证据边界 | 正式页面未试点赞。维护样本用于受控事实和离线对账，未向调用方暴露私有规则。缺失窗口、取消、STOP 和预算压力使用合成或离线测试，未在业务手机逐项制造。未逐一对全部预算做带新字段的单字节邻界实机对照 |
| 计时与覆盖范围 | 不向生产采集加入额外插桩，真机记录合并时延，离线分段另列。旧 XML 字节按同一源去除新增属性还原。样本统计只解释这批测试对象。其他动作不扩展等级，依赖方重连与配置按约定由用户处理 |

---

## 附：本提案不改变的事项

- 会话、租约、唯一工作位、STOP、撤权、O/P 单向消费、派发与提交的唯一权威。
- 同窗梯队、窗口硬边界、命中和有效区域算法本身。参与这些判断的对象集合会随有效点击变化。
- 屏幕输入原语、坐标请求语义、执行回执与后观察的事实分层。禁止试点、自动替换坐标和重复派发。
- 长按、文本、滑动和其他动作各自的能力来源、独立字段和实际授权要求。
- 固定 uiautomator 制品、普通 APK 的维护端点默认关闭、日志白名单、原始产物与凭据的存储边界。
- 工具数量、消息与恢复账本协议、独立 STOP 接入、应用私有数据和用户管理依赖方配置的边界。
