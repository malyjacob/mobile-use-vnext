# 提案：为 act 增加坐标双击和双指缩放

状态：已实现。

基线提交：`a8fff1d2e1c9165b7eab348497f69b02f100ce84`（分支 `master`，2026-12-11）。

实现提交：`34320dacace67abb2bedfb7ee9e821849ca3c822`（分支 `master`，2026-12-11）。

适用范围：HTTP、Go 客户端与手机 HTTP MCP 的 `act`，主屏与虚拟屏上的图像、地图等触屏场景。

影响范围：请求编解码与工具目录、引擎坐标重验与执行回执、Shizuku 桥与 UserService、控制 App 动作摘要、正式文档和发布制品。

契约（`/api/*` 字段与 `contract_version`）：改变。`act.operation.type` 新增 `double_tap`、`pinch`，后者接受可选 `amount`（`small` 或 `normal`，默认 `normal`），控制同步扩展动作枚举和 App 发来的 `input_generation`，共同契约 `50 → 51`。

本文引用的函数、行号和现行默认值以该提交为准。实现前按届时的 `HEAD` 重验请求分支、窗口与显示事实、桥派发门和发布版本源。

上一版草案以动作后连拍的 `0.65.0 / 49 / 68` 为起点。其后 `412a20d` 已将正则查询随 `0.66.0 / 50 / 69` 发行。本提案从这个已发布的接口和工具目录继续扩展。发布探针对比目录时，应能同时发现现行 `wait_for.query_mode` 和拟新增的两个动作。 [正则查询归档 §11](wait-for-regex-query.md#L431) · [发布验证记录](../../verification/wait-for-regex-query.md#L97) · [版本源](../../../release/versions.json)

## 0. 摘要

在同一发行加入 `double_tap(target)` 和 `pinch(target, direction[, amount])`。两者都以当前 `O` 的显示坐标定位。引擎为每次手势认领一个 `O` 并派发一项工作。Shizuku 在目标屏生成完整触摸序列，整段返回一个回执。验收同时检查触摸事件、屏幕隔离和真实 App 的响应。

## 1. 问题

### 1.1 现象与代价

看图有双击放大场景，地图有双指张开和收拢场景。当前尝试两种新动作类型都会在解码层收到 `422 invalid_request`。原生 `tap` 消费一个 `O`，下一次 `act` 需要新的 ready `O` 并再次重验。历史 `0.64.1` 虚拟屏计算器无图点按的完整调用 p50 为 `721.5 ms`。这个口径包含后观察，用来说明串接工具调用的代价。Android 双击识别看第一次抬起至第二次按下的设备端时间。 [现行接入](../../../internal/protocol/requests.go#L1296) · [认领与重验](../../../docs/interface.md#L359) · [历史耗时](../../verification/tool-call-latency-20261210.md#L63) · [Android 双击时限](https://developer.android.com/reference/android/view/ViewConfiguration#getDoubleTapTimeout())

### 1.2 证据链

| 现行事实 | 位置 |
| --- | --- |
| HTTP 解码互斥动作，Go 客户端按分支编码，MCP 发布闭集 | [requests.go:1133](../../../internal/protocol/requests.go#L1133) · [encode.go:259](../../../internal/protocol/encode.go#L259) · [schema.go:240](../../../internal/mcp/schema.go#L240) |
| `tap(ref)` 根据 `ActionTap` 与 `bubble` 选落点，树的 `tap` 来源是 `clickable` | [tap_scope.go:2781](../../../internal/engine/tap_scope.go#L2781) · [build.go:531](../../../internal/observation/build.go#L531) |
| 引擎以不可变观察做锁外静态规划，随后认领并在派发时复核会话和显示代次 | [act.go:101](../../../internal/engine/act.go#L101) · [act_recovery.go:37](../../../internal/engine/act_recovery.go#L37) |
| `ProbeDisplay` 回存在性与 SFID，`Capture.Display` 来自传入的描述。层级把窗口范围用于裁剪节点，且 `UiDevice` 给出的尺寸与旋转未按目标屏查询。新手势需要独立的实时显示几何和原始窗口事实 | [types.go:155](../../../internal/device/types.go#L155) · [device.go:657](../../../internal/android/device.go#L657) · [ShizukuHierarchyDumper.java:109](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L109) · [ShizukuHierarchyXml.java:350](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java#L350) |
| Go 装配 `input` 命令并收回执。App 桥校验 `app_instance/create_command`，另从命令提取正显示 ID 检查活动屏。UserService 当前走 `IBinder.shellCommand` | [foreground.go:211](../../../internal/android/foreground.go#L211) · [shizuku.go:512](../../../internal/android/shizuku.go#L512) · [AppShizukuBridge.java:317](../../../android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java#L317) · [ShizukuPrimitive.java:416](../../../android-control/app/src/main/java/com/mobileuse/vnext/ShizukuPrimitive.java#L416) · [ShizukuUserService.java:829](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L829) |
| Go 取消时关闭本轮数据连接，当前 App 同步等待 UserService 返回。新手势需要把本轮失效传到事件循环 | [listener.go:595](../../../internal/android/shizuku/listener.go#L597) · [AppShizukuBridge.java:329](../../../android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java#L329) |
| Android 16 的 `input` 触摸命令用单触点 `MotionEvent`，向系统输入管理器递交时携带 `display_id`。平台 Shell 声明了注入权限 | [AOSP InputShellCommand](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/services/core/java/com/android/server/input/InputShellCommand.java#218) · [AOSP Shell 权限](https://android.googlesource.com/platform/frameworks/base/+/android16-release/packages/Shell/AndroidManifest.xml#180) |
| UI 派发门持有恢复账本证据，设备回执决定派发结局，后观察在执行确认后进行 | [ui_execution.go:100](../../../internal/engine/ui_execution.go#L100) · [act.go:2096](../../../internal/engine/act.go#L2096) · [act.go:334](../../../internal/engine/act.go#L334) |

### 1.3 为什么直觉会出错

串接普通点按把后观察、调用端往返和下一次重验放进双击时间窗。用 `tap(ref)` 复用单击规划会把能否双击画布变成能否证明单击能力，还可能通过 `bubble` 改变落点。双指缩放需要同一事件流里有两个同时活动的触点，两次单指滑动各自只有一个。 [单击规划](../../../internal/engine/tap_scope.go#L2804) · [Android 多触点事件](https://developer.android.com/develop/ui/views/touch-and-input/gestures/multi)

## 2. 目标与非目标

- 通过一次 `act` 在指定屏内同点完成双击，或绕指定中心按小幅或常规幅度完成双指张开或收拢。
- 一项手势对应一次输入派发。保留 `O/P` 单向消费、显示重验、完成证据和 STOP 撤权。
- 首版公开面是两种坐标手势。调用方选择方向和幅度，服务端按档位规划行程并控制时序，应用决定实际缩放比例。
- 任意触点序列、旋转、三指操作、节点语义定位和业务效果推断在范围之外。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 维持基线 | 使用应用提供的按钮或由人接手 | 零契约改动 | 手势独占页面中断自动化 |
| R2 共用 `tap` 接口，分别实现 | `tap(count=2)` 在手机端编排两次现有点按，`pinch` 使用多触点注入 | 两条回执与设备时序路径，`count` 条件化 `tap` 的目标规则 | 复用单击定位时可能选错画布落点。双击间隔越界时可能已发生一次单击 |
| R3 两个类型共用按屏注入 | `double_tap` 和 `pinch` 都由 Shizuku UserService 生成同一注入接口可接受的事件 | 一次版本切换。新增结构化桥请求、坐标证明和实机验证 | ROM 的非 SDK 接口或虚拟屏路由可能拒绝注入。中断时可能只有前段事件 |

选择 R3。用户已确认两种手势同批交付，首版都使用坐标，手机端共用 Shizuku 按屏注入。公共类型固定手势意图，设备端复用派发边界、事件注入和回执。

## 4. 判据

### 4.1 请求与坐标

| 类型 | 精确接受成员 | 含义 |
| --- | --- | --- |
| `double_tap` | `type`、`target: {x, y}` | `target` 是两次接触的同一个像素 |
| `pinch` | `type`、`target: {x, y}`、`direction: "expand" \| "contract"`、可选 `amount` | `target` 是两触点的固定中点。张开增大触点间距，收拢减小 |

`x` 和 `y` 必填且为非负整数。只接受指定分支的成员，沿用严格 JSON 接入。pinch 的 `amount` 只接受字符串 `small` 或 `normal`；仅省略时取 `normal`。显式 null、空串、其他值（含 scroll 的 `page`）或在双击分支传 `amount` 均给 `422 invalid_request`。负数、`ref`、`bubble`、`duration_ms` 或额外触点均给 `422 invalid_request`。坐标属于 `O.screen` 的原始像素网格。用图取点时按该图的 `screen.width/height` 与 JPEG 尺寸换算。横纵坐标达到或超过对应屏幕尺寸时给 `422 invalid_coordinates`。原有 `image`、`watch` 与互斥规则适用于两个新动作。 [屏幕与图像坐标基准](../../../docs/interface.md#L619)

以下是两次独立调用的拟议请求体。第一例在照片中心双击，请求附上后观察图。第二例在地图中心小幅张开两指；删去 `amount` 即按常规幅度张开。若在同一会话连续调用，第二次须填写届时返回的 ready `O`。HTTP 的操作标识仍由现有请求机制传递，MCP 仍在调用时生成它。

```json
{"reference":"O1","operation":{"type":"double_tap","target":{"x":540,"y":1200}},"image":true}
```

```json
{"reference":"O2","operation":{"type":"pinch","target":{"x":540,"y":1200},"direction":"expand","amount":"small"}}
```

以 `1080 × 2400` 原屏和 `461 × 1024` 单帧 JPEG 为例，图中央对应原屏中心附近的 `(540,1200)`。应先确认图和观察属于同一显示，再按两个轴分别换算。连拍分镜还包含格子和编号，整张拼图的像素不能直接用于定位。坐标 `(0,0)` 在请求层合法，实际能否以该点为中心派发，由窗口与轨迹检查决定。 [单帧与分镜](../../../docs/interface.md#L623)

### 4.2 规划与重验

1. 给按屏 `GET /hierarchy` 附上私有显示和窗口证据，随原 `O` 的内部采集保存。包围窗口和节点采集的两次系统读数均取自 `IDisplayManager.getDisplayInfo(displayId)`，记录逻辑 ID、系统唯一标识、名称、逻辑宽高、旋转。两次读数需一致，屏幕几何须与 `O.screen` 一致，虚拟屏名称须绑定该创建 UUID。窗口记录从目标屏列表取 `window_id`、`type`、`layer`、可触区域外接矩形、区域是否为单一矩形，以及可访问根节点的应用包。节点归属以同帧窗口 ID 关联。手势使用节点在通用序列化裁剪前的屏幕范围，若与现有 `bounds` 不同则用私有属性保留，之后按该屏和窗口裁剪。无可访问根节点的窗口仍提供遮挡几何。窗口上限 `64`。系统读数缺失或不一致、窗口列表或成员证据无效时保留普通层级，标记相应手势证据不可用。旧 RPC 回退也无此证据。 [现行窗口枚举](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L163) · [Android 窗口区域](https://developer.android.com/reference/android/view/accessibility/AccessibilityWindowInfo) · [Android 16 显示读取](https://github.com/aosp-mirror/platform_frameworks_base/blob/android-16.0.0_r1/core/java/android/hardware/display/IDisplayManager.aidl)
#### 静态规划：只读原 `O`

先检查请求坐标是否在屏内，再检查显示、前台、窗口和节点证据，最后选轨迹。显示读数缺失给 `503 display_unavailable`；读数齐全但采前采后不一致，或与原观察的屏绑定冲突，给 `409 stale_screen`。因此采集端须保留“缺失”和“已见冲突”的区别。原观察须有确定的前台包，否则给 `409 foreground_unknown`。窗口列表缺失、超过 64 项、重复窗口 ID 或节点归属无法可靠关联，给 `503 hierarchy_unavailable`。无根窗口有可用区域时仍参与遮挡检查。不得截取前 64 项再从中选窗口。

1. **选窗口。** 在目标屏上收集外接矩形覆盖中心的全部窗口，取最高层。该层有多个候选给 `422 ambiguous_point(competing_targets)`。没有候选，或唯一最高窗口无法证明是前台包的矩形应用窗口，给 `422 invalid_target(no_geometry)`。即使下层窗口符合条件也到此结束。其余同层或更高层窗口的外接矩形留作轨迹障碍，列表枚举顺序不参与选择。
2. **定中心。** 在该窗口内按最深命中与祖先关系归约交互拥有者，此处无需节点声明单击能力。超过现有 64 个最深命中的上限，或有多个竞争拥有者，给 `422 ambiguous_point(competing_targets)`。再扫描同窗全部可见交互、可编辑或可滚动对象，包括较浅的其他分支。唯一拥有者及其祖先属于同一范围；其余这些对象的裁剪矩形都留作轨迹障碍，其中任何一个覆盖中心，也按中心竞争拒绝。只有完整证据显示中心没有交互拥有者时，才能以窗口承接画布。证据缺失或树被截断而无法排除竞争时给 `503 hierarchy_unavailable`。 [点命中与半开矩形](../../../internal/engine/point.go#L67) · [命中集上限分支](../../../internal/engine/point.go#L164)
3. **选轨迹。** 矩形统一取左、上含，右、下不含。双击只检查中心。pinch 的范围是屏、窗口可触矩形及中心拥有者裁剪矩形的交集；以窗口承接时取前两者。按 §5 算出请求档位的半距，先试水平、再试垂直。两次尝试用同一档位；若请求 normal 而水平只容得下 small，下一步检查垂直轴能否按 normal 执行。两轴均失败就按本档证据拒绝，不自动降档。中心和两指各自的整条闭线段（含起止点）均须在范围内，且均避开前两步确定的障碍。中心与两条线段之间未被触点经过的空隙无需额外净空。两个轴都放不下固定行程给 `422 no_safe_trajectory(insufficient_travel)`；至少一轴放得下、所有可行轴均受阻给 `422 no_safe_trajectory(trajectory_blocked)`。沿用 `scope=point`。

**交给认领阶段的计划。** 保存原观察及其显示身份、前台包和已有任务证据、选中的窗口 ID/类型/包/矩形、中心坐标和中心归属（窗口承接或已绑定的节点）。pinch 另存生效的 amount（省略也记为 normal）、方向、轴、半距和两指端点。静态失败时原 `O` 保持 ready；静态成功仍须在短锁内确认此 `O` 仍可认领，工作位冲突按现行 busy 处理。认领成功后原 `O` 单向退役。原工作绑定的 App 实例、显示代次和 `input_generation` 一并传往派发阶段。

#### 认领后重验：用新帧证明原计划

| 顺序 | 通过条件 | 失败处理 |
| --- | --- | --- |
| 显示 | 新帧采前、采后读数均与原计划的逻辑 ID、系统唯一标识、名称、逻辑宽高和旋转一致 | 缺读数给 `503 display_unavailable`，有冲突给 `409 stale_screen`。两者均弃用新帧。同 ID、同尺寸、同旋转的另一块显示也算冲突 |
| 前台与接收 UID | 新帧有唯一的同屏前台包、任务及 Android user。包与原计划一致；原观察有任务 ID 时也须一致。用本次确认的 user 和包查询唯一 UID | 已证实换包或换任务给 `409 foreground_changed`；无法确定归属、user 或 UID 给 `409 foreground_unknown` |
| 窗口和中心 | 按静态规则在原像素重新选窗，仍得到原 ID、类型、包和矩形。窗口承接须两帧都无交互拥有者；节点承接须在同窗唯一匹配原拥有者并仍覆盖原点。复用原始节点绑定和祖先证据，关闭平移匹配；单凭数组下标、坐标或相同外框不足以证明身份 | 缺完整窗口或节点证据仍给 `503 hierarchy_unavailable`。证据齐全但窗口、中心归属或中心竞争判据失败，给 `409 target_changed(point_changed)` |
| pinch 两条线段 | 在新帧按原档位、原轴、原端点重复范围和障碍检查；远离中心和轨迹的对象可变动。双击跳过此步 | 中心仍成立，但原轨迹越出可用范围或遇到障碍，给 `409 target_changed(trajectory_blocked)` |

短锁外读取设备，提交派发前再核对原工作、会话、显示代次、STOP 和期限。沿用现有瞬态复检：首帧的 `point_changed` 或 `trajectory_blocked` 可在仍有授权与预算时，经可中断的 150 ms 等待再读一帧，至多两帧。每次都与同一原计划比对，不重锚、不改轴、不降档或缩短行程。显示冲突、证据不可用及前台错误直接结束重验。末次失败时零派发；仅当既有错误交付路径允许且末次新帧通过显示和提交检查时，才可交付新观察。 [复检入口](../../../internal/engine/act.go#L199) · [前台比对](../../../internal/engine/act.go#L2026) · [节点绑定依据](../../../internal/engine/point.go#L737) · [任务 user](../../../internal/android/dumpsys.go#L288) · [包 UID](../../../internal/android/package_identity.go#L83)

例如，工具栏出现在原水平轨迹上时，静态规划可以选垂直轴。若认领后才出现工具栏，复检只回答它是否仍挡住原水平轨迹。障碍已消失且其他证据均成立才可派发；障碍仍在则结束这次操作。调用方若想换轴，应依据新观察发起另一项操作。

### 4.3 执行与观察

| 证据 | 动作结局 |
| --- | --- |
| 在第一项事件派发边界之前已证实拒绝 | `not_executed` 与相应准入、重验或派发错误 |
| 可能已跨事件派发边界，整段回执缺失、超时、中途失败或错过时序 | `uncertain`。活动工作走现有派发不确定错误（HTTP `504`），撤权或冻结按其既有终态。重复 `P` 读取原结果 |
| 系统输入注入接口确认每项必需事件且满足规定时序，整段回执由原工作确认 | `executed`。以完成确认时刻作为后观察的静默起点。后观察、图或连拍失败独立投影 |

私有回执为 `not_dispatched`（在首事件尝试前已封闭执行）、`unknown`（可能跨过首事件）或 `completed`（时序及注入均确认）。Go 验证回复属于同一请求、桥代次、UID 与工作。`injectInputEvent=false`、首事件尝试后的异常或传输失联进入未知分支，除非另有确定的零派发事实。只把 `completed` 映射为成功执行证据。引擎在同一短锁内重验原工作、会话、显示、原期限、STOP 及操作未冻结，并提交已知执行事实。确认先于冻结时保留已知结果。撤权或冻结先取得终态时，迟到回执仅按原 token 补充物理收尾事实。引擎打开 UI 派发门、App 收到邀请和首个系统事件登记是三个不同位置。只要设备仍能返回绑定本轮的确定回执，首个登记前封闭可证明零派发；首个登记后发生相同的显示冲突或超时，整段只能按未知结算。邀请送出后若回执丢失，Go 不能凭“尚未看到登记”推定零派发，更不能补发第二份计划。 [现有命令回执](../../../internal/android/shizuku.go#L819) · [现有执行确认](../../../internal/engine/operations.go#L578) · [冻结投影](../../../internal/engine/retirement.go#L244)

以第二次按下前发生 STOP 为例，第一击可能已经触发页面响应。此时整段双击缺少完成证据，收到第一击的事实也使“零派发”无法成立。同一 `P` 的查询或重放只读取已记录的结果。相反，若四项事件已经由原工作及时确认，即使随后抓图失败，动作结果仍为 `executed`；调用方从观察字段读取抓图或树的结局。 [现行动作确认和后观察入口](../../../internal/engine/act.go#L334)

应用对手势的业务响应以画面或应用状态验证。`scroll.effect` 的单轴位移模型与三帧位移快捷判稳不用于缩放。两种手势采用普通 `act` 后观察档。 [现有结算](../../../internal/engine/act.go#L2050) · [现有收敛分档](../../../internal/engine/settle.go#L251)

## 5. 算法

```text
静态规划
  double_tap: 绑定显示、窗口和中心归属，记下原点
  pinch: r_near = max(32px, floor(min(screen.width, screen.height) / 10))
         r_far  = floor(3 × r_near / 2)  当 amount=small
                  2 × r_near              当 amount=normal 或省略
         依次尝试水平轴、垂直轴，选择首条通过 §4.2 的轨迹
         expand 从 ±r_near 到 ±r_far，contract 反向
认领 O → 探测同屏与新帧 → 复核原计划 → 进入 UI 派发门
一次受管请求 → 桥核对身份与显示 → UserService 调用 Android 输入管理器
  double_tap: DOWN → UP → DOWN → UP
  pinch:      DOWN → POINTER_DOWN → MOVE × 15 → POINTER_UP → UP
完成回执 → 可选 act(watch) → 正常后观察 → 条件提交
```

两档共用近端半距。small 将远端半距取为近端的 1.5 倍并向下取整到像素；normal 取 2 倍。中心为 `(cx,cy)` 时，水平轴上第一、二指的位置分别为 `(cx-r,cy)`、`(cx+r,cy)`，垂直轴上分别为 `(cx,cy-r)`、`(cx,cy+r)`。两档沿用同一组 MOVE 节拍，只改变每一步的位移；收拢按同一档位反向走。档位描述注入的指距变化，应用的实际缩放量另行观察。

**轨迹算例。** 在 `1080 × 2400` 屏上选 `(540,1200)`，两档近端半距均为 108 px，small 和 normal 的远端半距分别为 162 px 和 216 px。水平轴通过时，各行均按同一根手指从起点读到终点。

| 档位与方向 | 第一指（左）起点 → 终点 | 第二指（右）起点 → 终点 | 两指间距 |
| --- | --- | --- | --- |
| small 张开 | (432,1200) → (378,1200) | (648,1200) → (702,1200) | 216 → 324 px |
| small 收拢 | (378,1200) → (432,1200) | (702,1200) → (648,1200) | 324 → 216 px |
| normal 张开 | (432,1200) → (324,1200) | (648,1200) → (756,1200) | 216 → 432 px |
| normal 收拢 | (324,1200) → (432,1200) | (756,1200) → (648,1200) | 432 → 216 px |

若水平轴不可用，改试垂直轴时所有触点的 x 都是 540。近端两指的 y 为 `1092、1308`，small 远端为 `1038、1362`，normal 远端为 `984、1416`。例如请求 normal，垂直轨迹也放不下，但两轴都容得下 small，此次仍静态拒绝，原 O 保持 ready。调用方可以用新 P 显式选择 small。

**事件时序。** 手势用 `uptimeMillis()` 记录实际事件时刻。双击的每段以自身 `DOWN` 作为 `downTime`，计划持触 `40 ms`，实际允许 `40–80 ms`。从首段实际 `UP` 起计划间隔 `80 ms`，实际允许 `80–120 ms`。第二次 `DOWN` 还须早于首次 `DOWN` 加设备标准双击时限。四事件的时间跨度至多 `280 ms`。下一事件发出前超窗即终止序列，按已尝试的事件结算回执，不补发抬指或取消事件。验收测两段持触、间隔、总时序以及应用双击回调。 [Android 双击检测](https://github.com/aosp-mirror/platform_frameworks_base/blob/android-16.0.0_r1/core/java/android/view/GestureDetector.java#L593)

Pinch 第一指按下后 `40 ms` 内落第二指。基于 `POINTER_DOWN` 的实际时刻在 `300 ms` 内规划每 `20 ms` 一步的线性移动。每步最多迟到 `20 ms`，两指抬起事件需在双触点阶段起算 `360 ms` 内完成。错过任何一步时停止本序列。所有事件使用同一 `downTime`、触屏来源和稳定触点 ID，抬指事件带正确的触点与索引。 [Android 多触点事件](https://developer.android.com/develop/ui/views/touch-and-input/gestures/multi)

按屏采集服从现有动作预算。通过引擎派发门后，Go 在进入桥调用前用 `CLOCK_BOOTTIME` 计算绝对截止点，预算取 `2s`、设备命令预算和原工作剩余时间的最小值。App 和 UserService 用 `elapsedRealtime()` 复用这个截止点，覆盖队列、IPC、注入和回执。等待回执与可阻塞的系统注入分离。有界执行池拒绝且尚未跨首事件边界时可证零派发。等待方到期能结束等待并封闭本轮。 [Android 时钟来源](https://developer.android.com/reference/android/os/SystemClock) · [现有桥预算起点](../../../internal/android/shizuku/listener.go#L537)

App 在生命周期开始、用户 STOP、模式切换或服务实例更换时更新 `input_generation`，通过常规控制同步报告。同步字段缺失时该实例的手势证据不可用。引擎在原工作接纳时冻结该值，随请求带往设备。App 从同一份跨线程可见的活动快照联合核对 App 实例、该值、模式、屏 ID 和显示代次，并显式检查本地 STOP 待确认状态。主屏传 `0` 与模式代次，虚拟屏正 ID 带创建代次。迟读旧邀请也只能携带原工作的旧值。注册本轮取消管道和撤权更新在短内存临界区中排序。App 持写端，UserService 持读端。STOP 先封闭本地本轮并安排关闭管道。数据连接提前 EOF、桥代次或 UID 变化、屏失效也触发本轮信号，且这些变化都使新请求按原绑定复核。 [引擎原工作绑定](../../../internal/engine/operations.go#L293) · [现有独立屏号与代次检查](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L521) · [App STOP 入口](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L519)

UserService 在每项事件前将实时显示身份和几何与原计划逐项比对。每个 `DOWN` 及 `POINTER_DOWN` 还须重查可能重新选中的接收窗口。在当前受管 u2 包装进程的同一 `UiAutomation` 上提供私有按屏短查询，读取前清理 accessibility 缓存，只返回该屏有界窗口记录，延续 u2 代次与认证。双击的两个 `DOWN` 分别检查原中心。pinch 的首个 `DOWN` 检查第一指的实际起点（张开用近端，收拢用远端），`POINTER_DOWN` 检查当时两个实际触点。每个被检查的点均须由原应用窗口唯一覆盖在最高层，窗口 ID、类型、包和矩形须符合原计划。此短查询仅能证明窗口；节点归属和完整轨迹的最近一次证明来自引擎新帧。引擎重验之后的同窗内容变化属于采样间隙。以期望 UID 调用三参数 `InputManagerGlobal.injectInputEvent`，模式为 `WAIT_FOR_RESULT`。多阶段检查属于采样，系统重新选窗口时的 UID 门用于挡住其他 UID，无法消除最终窗口检查到注入之间的同 UID 换窗竞态。 [Android UiAutomation 查询](https://developer.android.com/reference/android/app/UiAutomation) · [Android 16 注入入口](https://github.com/aosp-mirror/platform_frameworks_base/blob/android-16.0.0_r1/core/java/android/hardware/input/InputManagerGlobal.java#L1549) · [Android 16 触摸目标选择](https://android.googlesource.com/platform/frameworks/native/+/refs/heads/android16-release/services/inputflinger/dispatcher/InputDispatcher.cpp#2493)

桥握手核对的是 Shizuku 执行进程的 UID；每个系统注入调用携带的是前台应用在对应 Android user 下的接收 UID。二者分别绑定，回执归属于原请求。

可能阻塞的检查全部在前。每项事件跨入系统调用前，读本轮取消信号并同时检查绝对截止点和该事件的节拍窗口，再登记本次尝试。窗口查询耗尽节拍时就地终止；不得用查询前的时间补写事件。等待线程封闭本轮与该登记可判定先后。Go 撤权即时生效，数据连接 EOF 和管道关闭传到设备前存在传播窗口，已经通过最终门的单项调用也可能继续。失效或时序超出后停止继续派发。首版中断路径不造新的抬指或取消事件，因为注入返回值不能独立证明原触点流仍活动。部分输入和触点状态按未知结算，独立收尾与最多 5 秒的旧逻辑交接照常。 [Go 取消关闭连接](../../../internal/android/shizuku/listener.go#L597) · [AOSP 策略丢弃回执](https://android.googlesource.com/platform/frameworks/native/+/refs/heads/android16-release/services/inputflinger/dispatcher/InputDispatcher.cpp#2096) · [STOP 与收尾](../../../docs/architecture.md#L264)

## 6. 实现方案

### 6.1 接口与文件

| 文件或目录 | 改动 |
| --- | --- |
| `internal/protocol/requests.go`、`encode.go`、`internal/client`、`internal/mcp/schema.go` | 加两个互斥分支并更新强类型与工具说明。复用 `target`、`direction`、`amount` 字段。MCP 用按 `type` 生效的 schema 条件表达必填坐标、成员互斥以及各分支允许的方向和档位。探针分别检查 `scroll` 的四方向、四档位及默认 page，`pinch` 的两方向、两档位及默认 normal。服务端与强类型编码都执行分支校验，保留既有发现说明字节预算 |
| `internal/engine/act.go`、点证明与控制摘要相关文件 | 规划并重验手势，复用现有工作位及 UI 派发门。控制摘要在 `action` 投影 `double_tap`、`pinch`，App 显示双击或双指缩放 |
| `internal/device`、`internal/android`、`internal/android/shizuku` | 从私有层级收录窗口与手势节点几何，定义有限计划与回执。私有 `gesture` 请求携带必填整数 `display_id`、模式、App 实例、显示代次、`input_generation`、已核对的系统显示身份、窗口和期望 UID、绝对期限及手势计划 |
| `ShizukuU2Main.java`、`ShizukuHierarchyDumper.java`、`ShizukuHierarchyXml.java` | 按屏层级附带 §4.2 的私有事实。在已有认证连接范围内提供无 `waitForIdle` 的目标屏窗口短查询，旧连接不可用于本轮 |
| 控制请求与引擎绑定、`ControlService.java`、`AppShizukuBridge.java`、`IShizukuUserService.aidl`、`ShizukuUserService.java` | 扩展控制同步手势绑定。为结构化请求补联合显示检查、取消管道和绝对期限。两种动作经同一受管入口发送触摸事件，系统显示检查代码复用 |
| `release/versions.json`、生成常量、制品清单与 `scripts/mcp-probe` | 实现时由单一版本源推进正式版和共同契约，构建同提交手机 APK 和 Windows 探针。核对工具目录包含两种动作 |

手势私有 AIDL 在现有事务号后追加能力查询和单次执行，现有事务保持编号。推进通用 UserService 绑定版本。当前 UID 和新事务读取的能力版本由真实服务返回，覆盖安装后冷启动复核两项。握手或能力不足在首个事件前拒绝。UserService 显式设置每个事件的显示 ID。App 的显示快照与绑定只检查设备事实，工作许可归 `engine`。 [现有 AIDL](../../../android-control/app/src/main/aidl/com/mobileuse/vnext/shizuku/IShizukuUserService.aidl#L8) · [现有绑定版本](../../../android-control/app/src/main/java/com/mobileuse/vnext/ShizukuUserServiceSession.java#L180) · [现有 MCP 探针](../../../scripts/mcp-probe/catalog.go#L179)

落地时需要一并核对三个入口：

1. HTTP 解码器先按成员是否出现检查分支，再校验值；例如 `double_tap` 即使带 `bubble:false` 也应拒绝。Go 客户端编码前走同一套分支校验，保留显式零坐标。MCP 执行路径已经调用 `DecodeAct` 并转交解析后的 `Operation`，可复用这条链路。 [分支校验](../../../internal/protocol/requests.go#L375) · [客户端编码](../../../internal/protocol/encode.go#L259) · [MCP 执行入口](../../../internal/mcp/server.go#L699)
2. MCP 工具发现还需独立核对。目前探针直接读取 `operation.properties.direction` 并要求恰好四个滚动方向。扩展后，应分别验证 `scroll + down`、`pinch + expand` 合法，交换方向值均被各自分支拒绝。同样校验 `scroll + page`、`pinch + small` 合法，交换档位后拒绝，双击禁止传档位。只把顶层枚举放宽到六个值会让发现结果错误地允许 `pinch + down`。 [目录探针](../../../scripts/mcp-probe/catalog.go#L179)
3. 引擎在静态检查后取得工作位并认领，再由实时检查决定是否进入设备派发。手势规划要把绑定窗口、原中心以及选定的轴和端点传过这条链路，避免桥收到坐标后依据设备当时的画面自行选轴。设备端遇到证据冲突就返回对应回执。 [静态规划](../../../internal/engine/act.go#L111) · [工作位与认领](../../../internal/engine/act.go#L138) · [现有设备派发](../../../internal/engine/act.go#L2054)

### 6.2 配置与取值

§5 的档位到半距的映射、时序和子期限为首版服务端固定策略，一次调用只生成一个有限计划。桥按模式校验显示 ID（主屏恰为 0，虚拟屏为绑定的正 ID），并校验坐标数值上限，所有实际触点再服从 §4 的屏内几何。设备验证须记录实际节拍和识别结果，策略值由维护者根据两端数据复核，修改判据或时序走提案修订。 [当前设备数值上限](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java#L53)

### 6.3 日志与可观测性

复用动作相态、派发失败和 UI 回执的白名单日志，可记录动作枚举、操作 ID、错误码、计数、耗时。控制摘要仅写动作语义。坐标、轨迹、原始事件、截图及异常正文不入运行日志或恢复账本。设备验收用测试页输出计数和时差汇总。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 单向消费、唯一执行权威 | 一项手势消费一个 `O` 并关联一个 `P`。重复或关闭的 `P` 走原有投影。Android 只执行收到的有界计划 |
| 账本与版本 | UI 账本持久记录采用既有触摸类别，`double_tap` 记 `tap`，`pinch` 记 `swipe`。一条记录覆盖整段手势，沿用 `scroll` 将持久类别记为 `swipe` 的做法。具体动作由控制摘要和操作记录表达。账本 v5 可读既有数据 |
| 锁与期限 | 规划、等待和 Android 注入均在锁外。已有普通工作位管理冲突。返回候选按原会话、屏代次、拥有者、期限和撤权复核提交 |
| STOP 与执行 liveness | STOP 先封闭派发并取消原工作，独立收尾记录已送 Android 的事件及仍未知的物理状态。原工作事实无法作后续授权 |

[现有持久类别](../../../internal/store/ledger.go#L311) · [scroll 的 UI 账本写入](../../../internal/engine/scroll.go#L1950)

### 6.5 契约与文档影响

拟发行为 `0.67.0`、共同契约 `51`、Android versionCode `70`（届时按最新版本源复核）。同步 `docs/interface.md`、`mcp.md`、`client.md`、`integration.md` 的动作和坐标说明，`architecture.md` 的执行路径、`control-protocol.md` 的受控动作值，以及所有现行版本和示例。将 `docs/benchmark.md` 的双指说明收口为题集覆盖范围，更新仓库随附 `skills/mobile-use/SKILL.md`。正式文档随实现接受独立只读审计。 [基线版本源](../../../release/versions.json) · [版本规则](../../../docs/release.md#L30)

## 7. 预期效果与能力边界

### 7.1 能治什么

Agent 可以在带图观察的图片、地图或类似画布上发双击或双指缩放。一次请求提供一个输入完成事实，并可附同屏后观察以核对画面变化。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| App 忽略手势、到达缩放上限、按自己算法放大或响应第一次点按 | 注入回执证明触摸序列的接纳。缩放量、业务切换和识别器由 App 决定 |
| 中心靠边、路径被按钮覆盖或当前层级无法证明同一个目标窗口 | 固定中心和有限行程以可用几何为派发前提。调用方可选择另一处确知可用的坐标 |
| 层级未提供覆盖层、同 UID 窗口在两次采样间更换或 App 有内部触摸路由 | 窗口检查来自离散采样。系统 UID 约束、窗口检查与应用接收具有各自的证据边界。最终业务效果靠接收端或画面取证 |
| 已派发部分接触后中断 | 现有注入回执无法证明触点仍由原窗口接收。STOP 即时撤权，设备上既有接触和后续恢复以实情记录 |
| ROM 拒绝非 SDK 入口或无法投递到目标虚拟屏 | 平台源码表明有候选入口。真实权限、路由及回执由 §8 的设备证据决定 |

### 7.3 成本

每次使用一个普通工作位、一次输入派发、原有前后采集周期及锁外目标身份和几何检查。每事件核对显示。会选择目标的按下事件还查窗口。按屏观察记录新增的私有证据大小与抓帧开销。计划双击约 `160 ms`，pinch 双触点移动 `300 ms`，实际墙钟还包含前置、桥接、系统调用和观察耗时。设备验证记录分项耗时。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| 严格接入和目录 | HTTP、客户端与 MCP 两分支同语义，接受零坐标。拒绝缺失、`null`、重复、大小写变体、分数或字符串坐标、`ref`、跨分支字段与非法方向。调用方可按说明区分 `expand/contract` |
| 档位请求与算法 | 逐方向比较省略与显式 normal 的计划及事件坐标，二者完全相同。按 §5 四行核对两档双向的端点、中点及指距。另取近端半距 33 px，small 远端应为 49 px；核对两档事件数和节拍一致。HTTP 解码、Go 编码和 MCP 分支分别覆盖合法档位、空串、null、数值、跨分支枚举及双击携带 amount 的拒绝 |
| 固定档位与工作归属 | 设置水平只容 small、垂直容 normal 的窗口，请求 normal 应走垂直。再收窄到两轴都只容 small：normal 报 insufficient_travel，原 O 仍 ready、设备零事件；以新 P 显式 small 可通过。另以障碍仅挡两轴 normal 的远端验证 trajectory_blocked。认领后才加入持续遮挡原远端的障碍，即使 small 或另一轴仍可用，复检仍报 target_changed(trajectory_blocked)，原 O 已消费、零派发 |
| 静态与重验 | 两种方向同一中心，横轴失败可在静态规划选择垂直轴。越界、跨窗、浅层外窗覆盖深层画布、同包同形换窗按 §4 结算。原 `O` 来自显示 A 而重验均在同 ID、同尺寸、同旋转的 B 时零派发。首尾采样见旋转 180° 或尺寸变化时弃用该候选。缺窗口证据时拒绝，窗口顺序变化可保留身份 |
| 事件、节拍、平台边界 | 断言每项事件的显示、触点、顺序、预期 UID 和时钟。首击换窗或次指被新窗口覆盖时在下一次按下前停止。旧桥请求遇同屏号新代次，断言 AIDL 调用零次。App 放行后再替换系统显示身份，断言 Android 注入零次。分别移除相应守卫作为反向对照。假 UID、权限失配、首事件后注入返回 `false`、旧 AIDL 和尾端超时各有证据断言 |
| 阶段交接对照 | 同一工具栏分别在静态、首个重验帧、两个重验帧覆盖水平轨迹：依次断言静态改轴、障碍消失后仍按原轴派发、持续受阻且零派发。窗口承接变为节点承接、同矩形拥有者被替换时断言中心失证。对张开和收拢分别在引擎重验通过后用更高层窗口只遮挡第一指起点（中心清晰），断言首事件零尝试；只在第二指按下前遮挡其起点，断言已尝试第一指、整段未知。两组均核对原 `O` 的消费和 UI 派发次数 |
| 回执、重放与 STOP | 在 Go 写邀请后 App 读取前触发 STOP，旧轮于 pending 和确认后均零 AIDL 调用。在 UserService 的耗时窗口或显示检查中触发取消，确认返回后在最终事件门停止。用可控时钟、阻塞注入与回执临界区两侧的闸点证明 STOP 返回、未知投影、已知投影和迟到发布约束。用旧 `O` 与另一 ready `O` 重复同一个 `P`，验原摘要、零新增事件与零认领。后观察失败保留已确认执行事实 |
| 回归与控制摘要 | 现有动作入参与注入保持原契约。账本 v5 能保存并恢复既有类别，具体手势类型与坐标不写入账本。控制同步只交付允许的动作摘要 |

验证人员由主代理担任。代码和文档收敛后集中运行 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`，加 Android 的 `android-control/test.ps1`。超时测试使用入口实收的预算或可控时钟。

### 8.2 实机/系统级

1. 给 `android-control/test-target` 增加触摸计数页，复用 `scripts/build-probe.ps1` 构建同一页面的两个测试包。主屏计数包使用单独测试 Manifest 与绝对 Activity 类名。先在明确授权的主屏测试会话证明同一坐标能使计数页收到两类手势，清零后由实际受管虚拟屏接收，主屏计数继续为零。虚拟页断言实际屏 ID、双击原点与回调恰一次、两段持触和间隔，以及 pinch 的实际中点、两个触点同时活动、small、normal 各自张开和收拢的实收起止指距及最终释放。按实测屏幕尺寸用 §5 计算预期坐标，核对四组输入；另比较省略档位与显式 normal 的端点。先验证 Android 16 非 Root 的 Shizuku Shell，再以 Root 路径复核。 [测试 APK 构建入口](../../../scripts/build-probe.ps1#L12)
2. 用干净的实验提交构建同签名实验 APK，核验清单后在验证机覆盖安装。记录提交、制品及 §8.2 第 1 步 的注入证据。这一步用于决定路线在设备上能否成立。对发布版另从同一干净实现提交用 `scripts/build-release.ps1` 和 `scripts/build-host-tools.ps1` 产出手机单 APK 和 Windows `build/mcp-probe.exe`。核验 `build/release/manifest.json` 及主机清单中的源码、契约、目录指纹、产物和 APK 签名。同签名 `adb install -r` 覆盖安装，保留 App 私有数据和配对。打开控制 App，确认新 UserService 能力和手机 HTTP MCP，使用替换后的新探针并运行 `scripts/build-host-tools.ps1 -VerifyOnly`。经 `adb forward` 转发手机服务端口和 HTTP MCP 端口，使用 `http-remote` 带两端清单独立核对连接与目录。依赖 Agent 的配置与重连由用户处理。 [发布核验](../../../docs/release.md#L49) · [双端口验证先例](../../verification/act-post-watch.md#L94)
3. 在正式 APK 上，经手机 HTTP MCP 复跑双屏计数，确认主屏计数页仍覆盖测试坐标，虚拟页接收、主屏零事件，`outcome` 与观察屏核对通过。另做图片页及离线地图业务对照，验证双击后图幅放大，从相同地图状态分别试两档的张开和收拢，核对可读比例尺变化方向并记录小档能否被应用识别；应用可按离散级别缩放，倍率不作为指距验收值。记录原 `O`、图像屏幕几何、公开 `outcome`、目标页计数或业务效果。用计数页和直接 HTTP 固定 `P` 验证重放时返回原摘要，当前 ready `O` 与事件计数维持原状。重建虚拟屏后用旧 `O` 验证入口拒绝。STOP 的精确闸点证据由 §8.1 和实验夹具提供。

实机结果按三个问题分别验收：

| 问题 | 应留下的证据 | 失败时如何解释 |
| --- | --- | --- |
| 系统是否把整段触摸送到指定屏？ | 同一坐标先取得主屏阳性对照，清零后记录虚拟屏接收页的显示 ID、事件计数和主屏同期计数。一次完整双击为 4 个事件，按 §5 计划生成的一次 pinch 为 19 个注入事件；接收端按触点、历史采样与最终释放核对移动过程 | 只有主屏零事件无法证明投递成功。接收端的 MOVE 可能合批，回调条数与计划步数应分别记录 |
| 时序和方向是否正确？ | 在接收页按事件时间核对双击的两段持触与间隔，查看双击回调次数；对 pinch 核对稳定的触点 ID、共同中点、起止间距和两指释放 | 仅有画面变化无法证明收到了完整序列。例如，图片页也可能在第一击时切换工具栏 |
| 用户可见的动作是否生效？ | 同一照片比较双击前后的图幅；在固定地图中心分别记录张开、收拢前后的同一比例尺指标及其变化方向，同时记录各次公开动作结果 | 分开记录输入已确认、应用未响应、缺少可读业务指标等情形，按实际证据填写业务验收结论 |

### 8.3 记录

写入 `maintenance/verification/act-double-tap-and-pinch.md`。记录实现提交、构建和命令、Android 版本与实际执行 UID、显示模式、通过的事件/业务判据、拒绝及 STOP 路径。分别记 APK 覆盖安装、探针磁盘替换、新进程验证和依赖方切换。截至提案阶段，实机取证待执行。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 讨论共识 | 两种动作同批。独立 `double_tap` 和 `pinch`，均以坐标为目标，手机端共用 Shizuku 按屏注入 |
| 提案取值 | `target: {x,y}` 共用，pinch 的 `direction` 取 `expand/contract`。`amount` 为可选 small/normal，默认 normal。静态只在同档内换轴，认领后冻结档位和轨迹。参数与判据按 §4、§5。优先验证非 Root 的真实虚拟屏 |

### 9.2 未决

实现主代理在 §10 步骤 1 确定目标 ROM 的调用方式和返回证据，并记录照片与地图夹具的 App 版本、页面及可观测标志。改动共用链路、契约、判据或时序前返回提案讨论和确认。

## 10. 实施顺序

1. 提案审阅和用户确认后，以独立干净实验提交的同签名 APK 验证受管 Shizuku 的按屏注入、手势节拍和跨屏隔离。保存实验提交与清单，采用 §8.2 的测试夹具。遇到失败先归因，再决定现有路线内的最小调整。
2. 补齐严格请求、客户端和 MCP schema。实现锁外手势规划、新帧重验、工作位与 UI 回执。接上私有桥和控制摘要。可并行整理测试夹具和正式文档变更，同步准备反向对照，集中测试安排在步骤 3。
3. 同步正式文档与生成版本，完成独立只读文档审计并处理发现项。收敛后集中执行测试并提交实现。用同一干净提交核验与同签名覆盖安装手机单 APK，替换 Windows `build/mcp-probe.exe`，核验主机清单并经双端口转发独立验证手机 HTTP MCP。主代理完成图片、地图和边界最小实机闭环。依赖 Agent 配置及重连由用户处理。
4. 用实现提交与实际验证结果归档提案、写验证记录和 §11，单独提交归档。

## 11. 实现结果

实现提交：`34320dacace67abb2bedfb7ee9e821849ca3c822`。实现与验证记录：
[act-double-tap-and-pinch.md](../../verification/act-double-tap-and-pinch.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 两个坐标动作与严格成员 | `internal/protocol/requests.go`、`encode.go`；`internal/protocol/act_gesture_test.go` |
| MCP schema 与目录探针 | `internal/mcp/schema.go`；`scripts/mcp-probe/catalog.go` 及测试 |
| 静态规划、重验、派发 | `internal/engine/gesture.go`；`internal/engine/act.go`、`control_activity.go`；`internal/engine/gesture_test.go` |
| 显示/窗口证据 | `internal/device/types.go`；`internal/android/hierarchy.go`、`device.go`、`gesture.go`；`ShizukuHierarchyEvidence.java`、`ShizukuHierarchyDumper.java`、`ShizukuHierarchyXml.java` |
| Shizuku 多点注入 | `IShizukuUserService.aidl`；`ShizukuGestureRequest.java`、`ShizukuGestureRules.java`、`ShizukuGestureWindowQuery.java`、`ShizukuUserService.java`、`ShizukuPrimitive.java` |
| App 授权与控制摘要 | `AppShizukuBridge.java`、`ControlService.java`、`DisplayInputGuard.java`、`ControlCopy.java` |
| 触摸计数夹具 | `TouchCounterActivity.java`、`touch-primary/AndroidManifest.xml`、`scripts/build-probe.ps1`、`android-control/test.ps1` |
| 版本与文档 | `release/versions.json` 生成 `0.67.0` / 契约 `51` / versionCode `70`；`docs/`、README、Skill 与 MCP 目录指纹同步 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 主屏阳性对照 | 未执行。主屏模式只能由用户在控制 App UI 明确选择，外部 Intent 或 Agent 命令不授予主屏访问；正式 APK 验证全程为虚拟屏，主屏计数为零只证明未串屏 |
| Root 路径 | 未执行。验证机为非 root，仅覆盖 Shizuku Shell |
| MCP 层手势调用 | 未单独复跑。双端口 MCP 探针验证连接、目录、清单与 `act` 基线；双击与四组 pinch 经裸 HTTP 执行 |
| 图片/地图业务效果 | 未执行。以触摸计数页的完整事件序列和方向作为手势验收，不以应用缩放倍率作为判据 |
| 固定 `P` 重放 | 未执行。旧观察在新虚拟屏上被 `observation_not_found` 拒绝已验证 |
| STOP 精确闸点 | 未在设备上强制构造；由单元用例与实现审查覆盖，未写成实测结论 |
| 首次合并会话 | 双击后一次 pinch 返回 `uncertain`；随后每个变体独立会话重跑，六轮全部 `executed`。按已知 pinch 时序边界如实记录，不宣称单次必成 |
| 文档审计复检 | 独立审计者修正 8 项并自复检；用户明确取消追加的独立只读复检 |

## 附：本提案不改变的事项

- 14 个工具的注册入口，观察节点的 `actions` 取值及现有六种动作的语义。
- 运行账本版本、停止入口、观察和会话的归属投影。
