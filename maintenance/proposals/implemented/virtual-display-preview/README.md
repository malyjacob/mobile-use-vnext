# 提案：虚拟屏实时只读预览（独立悬浮小窗、控制页入口与独立预览页）

状态：已实现（实现提交 `10e7132436e87268019ef3a8c7dbbf442c95372c`，2026-11-30）。
基线提交：`5a877263972b737b75337dce84d3fdd8c1b4a022`（分支 `master`，`2026-11-30`）。
实现与验证：[验证记录](../../../verification/virtual-display-preview.md)。
适用范围：控制 App（`android-control`，`com.mobileuse.vnext`）虚拟屏消费底座、独立画中画悬浮预览窗、三态悬浮面板快捷入口、WebView 主页预览卡片及原生独立预览页。
影响范围：`android-control/app/src/main/java/com/mobileuse/vnext/`（新增 `PreviewLogic.java`、`PreviewPreference.java`、`VirtualDisplayRenderer.java`、`VirtualDisplayPreviewOverlay.java`、`VirtualDisplayPreviewActivity.java`；修改 `VirtualDisplayHost.java`、`ControlApplication.java`、`ControlService.java`、`StatusOverlay.java`、`ControlBridge.java`、`MainActivity.java`、`UiSnapshotMapper.java`、`UiSnapshotCodec.java`、`DiagnosticLog.java`）、`android-control/app/src/main/AndroidManifest.xml`、`android-control/app/src/main/res/`（`layout/`、`drawable/`、`values/`）、`android-control/web/src/`（`bridge/types.ts`、`bridge/mock.ts`、`Home.tsx`、`ui.tsx`、`styles.css`、`tests/App.test.tsx`）、`android-control/tests/`（新增 `PreviewLogicTest.java`、更新 `UiSnapshotCodecTest.java`）、`android-control/test.ps1`、`release/versions.json` 及生成文件、`README.md`、`docs/`（`architecture.md`、`control-protocol.md`、`interface.md`、`phone-operations.md`、`release.md`）。
契约（`/api/*` 字段与 `contract_version`）：不改变。`/api/*`、`/v1/control/sync`、`/v1/control/stop`、`contract_version`（保持 `37`）与 MCP 工具目录指纹均不变；WebView 桥接保持 `BRIDGE_VERSION = 1`（在 `local` 下增补向后兼容字段，并在 `ControlNative` 新增固定方法）；随发行递增 `release_version`（`0.43.0` → `0.44.0`）与 `android_version_code`（`45` → `46`），同步更新 `source_commit` 冻结基线。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`VirtualDisplayHost.java`、`ControlService.java`、`ControlApplication.java`、`StatusOverlay.java`、`MainActivity.java`、`ControlBridge.java`、`UiSnapshotMapper.java`、`UiSnapshotCodec.java`、`Home.tsx`、`android-control/test.ps1`、`release/versions.json`）。

---

## 0. 摘要

控制 App 主界面已完成 WebView 单页重构、原生悬浮控件已收束为精简三态（`ball` / `edge_handle` / `panel`），但虚拟屏在后台运行期间，用户只能看见轮询的状态/阶段文案，无法实时直观查看 Agent 实际操作画面。本提案在**不改变任何后端接口与 `contract_version=37`** 的前提下，利用虚拟屏在控制 App 进程内自带的 `Surface` 消费底座，设计一套纯客户端闭环的**虚拟屏实时只读预览**能力（已通过离线交互原型 [virtual-display-preview.html](preview/virtual-display-preview.html) 确认交互与视觉，原型仅作设计参考，不打包进 `control.apk`）：

1. **GPU 硬件直绘底座**：将 `VirtualDisplayHost` 当前丢弃帧的 `ImageReader` 消费底座升级为 `SurfaceTexture(false)` + `EGL14/GLES20`（`GL_TEXTURE_EXTERNAL_OES`）单路直绘渲染器，支持 24–30+ FPS 流畅预览（小窗限 30 FPS、独立预览页限 60 FPS），零 CPU 像素拷贝，息屏/无预览目标时零渲染开销，且绝不触碰虚拟屏底层 `Surface` 或干扰服务端 `screencap`。
2. **独立画中画悬浮预览窗（R2 路线）**：新增与 `StatusOverlay` 解耦的 `VirtualDisplayPreviewOverlay`（`FLAG_NOT_FOCUSABLE`，点击窗外不收起、严格只读），外置 `28dp` 极薄顶栏提供语义色圆点、短状态、**一键急停 `停止`** 与 **`×` 本会话临时收起**；支持单指拖动、**双击画布切换小/中/大三档**与**右下角拖柄等比自由缩放**；三态悬浮面板顶栏在虚拟屏运行期提供快捷拉回图标。
3. **控制页入口与独立原生预览页**：控制 App 主页「操作屏幕」下方新增「虚拟屏实时预览」卡片（右侧为持久化记忆的胶囊开关，开关下方不写“已记住”等提示字；左侧仅在「开关开启 + 虚拟屏模式 + 虚拟屏已创建」时允许点击进入原生 `VirtualDisplayPreviewActivity`）。打开控制 App 主页/消息页时悬浮预览窗继续浮在上方；仅进入独立预览页时双悬浮窗同时隐藏，由独立页单路 60 FPS 承接，并在虚拟屏中途关闭时原地停留提示。

---

## 1. 问题

### 1.1 现象与代价

1. **虚拟屏运行黑盒**：Agent 在独立虚拟屏上执行 `open`/`act`/`wait_for` 时，用户只能通过每秒 1 次的 `/v1/control/sync` 看到粗粒度短文案（如 `正在操作（采集中）`），无法判断目标应用是否被开屏广告、系统弹窗、登录过期页或加载动画阻塞，往往要等动作超时或收到报错消息才发现问题。
2. **主屏并发监控缺位**：用户希望在主屏继续使用手机其他应用或停留在控制 App 主页查看详情时，能像系统画中画一样在屏幕一角实时盯住虚拟屏动态并在异常时一键刹停，同时在需要看清细节时进入全屏监控页。

### 1.2 证据链

- **虚拟屏画面消费链路已在控制 App 进程内**：
  - `VirtualDisplayHost.create(...)` 在控制 App 主进程内创建 `ImageReader.newInstance(width, height, PixelFormat.RGBA_8888, 3)`，将其 `Surface` 通过 `RootDisplayConnection` 送往 `RootDisplayMain` 创建虚拟屏（[VirtualDisplayHost.java:123-139](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L123-L139)）；每帧到达由 `drain()` 调用 `acquireLatestImage()` 后直接 `close()` 丢弃（[VirtualDisplayHost.java:215-222](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L215-L222)）。
  - `VirtualDisplayHost` 依赖 `createSettled()` 在本地取消/释放前持续保留消费侧与回调资源，直到 `RootDisplayMain` 返回终态或 Binder 死亡（[VirtualDisplayHost.java:399-401](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L399-L401)、[RootDisplayMain.java:27-29, 385-386](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayMain.java#L27-L29)）。
  - `RootDisplayMain.createDisplay(...)` 使用 `PUBLIC | OWN_CONTENT_ONLY | DESTROY_CONTENT_ON_REMOVAL | TRUSTED` 标志创建名为 `"MobileUseAgent"` 的虚拟屏（[RootDisplayMain.java:296-303](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayMain.java#L296-L303)），`RootDisplayProtocol` 仅定义 `CREATE`/`CLOSE`/`VERIFY` 三种事务（[RootDisplayProtocol.java:11-13](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayProtocol.java#L11-L13)）。
- **服务端截图与隔离约束独立于 App 消费侧**：
  - Go 服务端通过 `screencap -p -d <sfid>` 从 SurfaceFlinger 读取虚拟屏图像（[device.go:589-616](../../../../internal/android/device.go#L589-L616)），不占用 App 侧 `Surface` 生产者-消费者队列。
  - `Device.Capture(...)` 明确禁止虚拟屏节点树出现 `com.mobileuse.vnext`（[device.go:863-870](../../../../internal/android/device.go#L863-L870)）；`PrimaryDisplayUi` 强制控制 UI 仅驻留 `Display.DEFAULT_DISPLAY`（[PrimaryDisplayUi.java:14-32](../../../../android-control/app/src/main/java/com/mobileuse/vnext/PrimaryDisplayUi.java#L14-L32)、[MainActivity.java:198-208](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L198-L208)）。
- **虚拟屏生命周期与控制视图同步边界**：
  - `engine` 仅在虚拟屏会话 `start` 时下发 `create_display`（[start.go:114-124](../../../../internal/engine/start.go#L114-L124)）；本地 STOP、切主屏共享或服务实例变更时 `ControlService` 立即调用 `displays.release()`（[ControlService.java:234, 524](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L234)），待命、主屏共享与已结束态下 `displays.descriptor()` 为 `null`（[VirtualDisplayHost.java:226-245](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L226-L245)）。
- **现有悬浮控件、WebView 与构建边界**：
  - `StatusOverlay` 挂载于 `Display.DEFAULT_DISPLAY` 的 `TYPE_APPLICATION_OVERLAY` 窗口（[StatusOverlay.java:71-73](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L71-L73)），仅 `panel` 附加 `FLAG_WATCH_OUTSIDE_TOUCH` 用于点外缩回球（[StatusOverlay.java:98-101, 150-157](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L98-L101)），顶栏为 `260dp` 卡片内的 `32dp` 行（[overlay_status.xml:13-83](../../../../android-control/app/src/main/res/layout/overlay_status.xml#L13-L83)）。
  - `ControlApplication` 当前只维护单个 `visibleMainActivities` 集合，`ControlService` 据此直接调用 `overlay.setTemporarilyHidden(visible)`（[ControlApplication.java:18, 65-93](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlApplication.java#L18)、[ControlService.java:741, 761-767](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L741)）。
  - 主界面是 `MainActivity` 托管的系统 WebView SPA（[MainActivity.java:221-263](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L221-L263)），通过 `ControlBridge` 与 `UiSnapshotCodec`/`UiSnapshotMapper` 双向通信（[ControlBridge.java:19-125](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlBridge.java#L19-L125)、[UiSnapshotMapper.java:20-68](../../../../android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotMapper.java#L20-L68)、[UiSnapshotCodec.java:29-30, 70-116, 442-458](../../../../android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotCodec.java#L29-L30)）。
  - `Home.tsx` 当前在 `Modes`（「操作屏幕」）下方直接排布 `Readiness`、`Agent 消息` 与 `运行详情`（[Home.tsx:181-205](../../../../android-control/web/src/Home.tsx#L181-L205)）。
  - 构建锁定 `minSdk=36 / targetSdk=36`，且 `control.apk` 有 `524288` 字节（512 KiB）硬上限（[build.ps1:158, 188](../../../../android-control/build.ps1#L158)）。

### 1.3 为什么直觉会出错

1. **不能直接把 `VirtualDisplay` 的底层 `Surface` 换成悬浮窗 `TextureView`/`SurfaceView` 的 `Surface`**：`VirtualDisplay` 需要一条从 `CREATE` 到 `close` 全程有效且独立的 `Surface`（[RootDisplayMain.java:385-386](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayMain.java#L385-L386)）。一旦把窗口 UI 的 `Surface` 直接交给系统虚拟屏，用户收起悬浮窗、切进独立预览页或系统重建窗口时就会销毁 `Surface`，导致虚拟屏失效并意外中断 Agent 会话（违背 [docs/architecture.md:97](../../../../docs/architecture.md#L97)）。正确做法是**固定以 `SurfaceTexture` 的 `Surface` 作为虚拟屏唯一永久消费者**，预览窗口只作为可随时挂接/摘除的 EGL 渲染输出目标。
2. **不能把 30 FPS 画面通过 `ControlBridge` + Base64 塞进 WebView SPA**：即便每帧 720p JPEG 也有 50–150 KiB，每秒 30 次跨 JS 桥序列化与解码会制造严重的 CPU/内存/GC 抖动，并拖慢控制界面响应。独立预览页必须使用原生 `VirtualDisplayPreviewActivity` + `TextureView` 共享同一 GPU 纹理输出。
3. **悬浮预览窗不能使用 `SurfaceView`**：在 `WindowManager` 悬浮窗中拖动、圆角裁剪或拖柄连续缩放时，`SurfaceView` 的独立 SurfaceFlinger 挖洞合成层在部分 Android ROM（含小米 HyperOS）上会出现黑边滞后、穿帮或闪烁；`TextureView` 参与常规硬件加速视图树合成，支持圆角裁切、平滑缩放和自由拖动。
4. **不能把实时画面塞进现行 `StatusOverlay` 面板**：`StatusOverlay` 的 `panel` 带有 `FLAG_WATCH_OUTSIDE_TOUCH`，点击面板外部会自动缩回悬浮球（[StatusOverlay.java:150-157](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L150-L157)），无法满足“边用主屏其他应用、边在角落盯住虚拟屏”的核心场景。
5. **不能共用单一 `mainActivityVisible()` 同时隐藏所有悬浮窗**：控制 App 首页本身就是观察/管理台，用户希望打开控制 App 时**预览悬浮窗继续浮着**，同时隐藏三态 `StatusOverlay`；只有进入 `VirtualDisplayPreviewActivity` 时才把悬浮预览窗也隐藏（避免自己看自己/双路渲染）。因此 `ControlApplication` 必须拆出独立可见性信号。
6. **点悬浮预览窗 `×` 收起不能用简单布尔值，也不能改写持久化总开关**：若用全局布尔值记录收起，则一次 `×` 后跨会话都会再也弹不出来；若覆盖持久化总开关，则与用户期望“本会话暂时不看，下次虚拟屏启动仍自动弹出”相悖。必须把临时收起绑定到**当前虚拟屏代次 `Descriptor.generation`**（即 `dismissedGeneration`），新会话更换 `generation` 时自动失效。

---

## 2. 目标与非目标

### 目标

1. **24–30+ FPS GPU 硬件直绘与零会话破坏**：以 `SurfaceTexture(false)` + `EGL14/GLES20`（`GL_TEXTURE_EXTERNAL_OES`）替代 `VirtualDisplayHost` 的丢帧 `ImageReader` 底座；悬浮窗限帧 `30 FPS`、独立预览页限帧 `60 FPS`；息屏或无显示目标时仅做无渲染 `updateTexImage()`（`0 FPS` 渲染消耗）；任何窗口开关/异常绝不触发 `VirtualDisplayHost.retire()` 或破坏服务端 `screencap`。
2. **独立画中画悬浮预览窗（`VirtualDisplayPreviewOverlay`）**：
   - 严格只读（`FLAG_NOT_FOCUSABLE`，不向虚拟屏注入触摸/按键，不带 `FLAG_WATCH_OUTSIDE_TOUCH`）；
   - 视觉遵循 `OverlayPalette` 浅/深色与五种语义色边框；
   - 外置 `28dp` 极薄顶栏（语义圆点 + 短状态 + 一键红色 `停止` + `×` 收起），不遮挡虚拟屏画面；
   - 支持单指拖动、**双击画布循环切换小/中/大三档（`116 / 168 / 224 dp`）**与**右下角拖柄 `[96, 280] dp` 等比自由缩放**，位置与宽度持久化；
   - 虚拟屏关闭/STOP/失鲜时自动移除悬浮窗。
3. **三态悬浮面板快捷入口**：虚拟屏运行时，`StatusOverlay` 的 `panel` 顶栏新增 1 枚 `30dp` 小窗开关按钮，可在不切回控制 App 的情况下随时拉回或收起当前会话的悬浮预览窗。
4. **控制 App 主页卡片与记忆胶囊开关**：在 `Home.tsx`「操作屏幕」下方新增「虚拟屏实时预览」卡片；右侧胶囊开关持久化到独立 `SharedPreferences("preview_ui")`（默认关闭，**开关下方不渲染“已记住”等冗余文字**）；仅当「开关开启 + `virtual` 模式 + 虚拟屏已创建」时点击卡片主体进入独立预览页，其余状态明确不可进入并给出动态说明。
5. **独立原生预览页（`VirtualDisplayPreviewActivity`）**：驻留主屏，与悬浮窗共享**单路 GPU 输出**；顶部返回控制页 / `小窗` 切回主屏悬浮预览；底部带全宽 `停止操作` 按钮；虚拟屏中途关闭/STOP 时原地保留页面并显示受控关闭原因与「返回控制」按钮。
6. **精确的双可见性耦合**：打开控制 App 主页/消息页时隐藏 `StatusOverlay`、**保留 `VirtualDisplayPreviewOverlay` 继续浮着**；进入 `VirtualDisplayPreviewActivity` 时**双悬浮窗同时隐藏**；退出独立预览页后立即按当前条件恢复。

### 非目标

- **不改变** Go 服务端（`cmd/`、`internal/`）、`/api/*`、`/v1/control/*`、`contract_version`（保持 `37`）或 13 个 MCP 工具。
- **不向虚拟屏注入**任何点击、滑动、按键或文本（严格只读监控，保持 `internal/engine` 为唯一执行权威）。
- **不在画面上叠画** Agent 坐标、ref 框、节点树或工作输入正文（遵守 [docs/control-protocol.md:114](../../../../docs/control-protocol.md#L114)）。
- **不绕过** Android 系统 `FLAG_SECURE` 保护窗口黑屏机制，也不提供截屏保存、录像或帧数据日志输出。
- **不修改** `StatusOverlay` 三态交互状态机与既有 `overlay_ui` / `control_ui` 偏好语义。

---

## 3. 路线对比

### 3.1 悬浮展示形态路线

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R0 不做悬浮预览 | 仅依赖状态文字或控制 App 详情页 | 零开发成本 | 用户无法看到虚拟屏实际界面、广告弹窗或加载卡死，仍需盲等报错 |
| R1 合入 `StatusOverlay` 四态/面板下挂 | 将实时画面嵌入现行三态悬浮面板或新增第四态 | 需改写刚定型的三态状态机，260dp 下挂 9:20 竖屏画面过长 | 与 `panel` 的 `FLAG_WATCH_OUTSIDE_TOUCH` 点外自动缩球冲突；且监控与状态球互斥，无法在主屏操作时常驻角落盯屏 |
| **R2 独立画中画悬浮窗 + 主页开关 + 独立预览页（选定）** | **新增独立的 `VirtualDisplayPreviewOverlay` 与原生 `VirtualDisplayPreviewActivity`，并在 `Home.tsx` 加开关卡片、三态 `panel` 加快捷图标** | **需协调双窗口与 `ControlApplication` 双可见性、维护独立 `preview_ui` 偏好与单路 GPU 输出切换** | **主屏同时可出现状态球与预览窗两个浮层（可通过状态球贴边成 14dp 细条缓解）** |

**选择理由**：用户已结合交互原型确认 R2 方案，既保留了刚完成的三态悬浮控件零干扰交互，又能实现“边用主屏（含控制 App 主页）边盯虚拟屏 + 随时进独立全屏页”。

### 3.2 画面采集与渲染路线

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| T0 ADB `screencap` 轮询 | 复用服务端或本地命令行抓 PNG 再解码显示 | 每次数百毫秒且高发热/抢 CPU，帧率仅 ~2–5 FPS | 远达不到 24–30+ FPS 跟手流畅度 |
| T1 CPU `ImageReader` 降采样 | 保留 `ImageReader(RGBA_8888, 3)` 并在后台线程读 `Plane[0]` 步进缩放成 `Bitmap` | 实现简单但每帧涉及内存带宽拷贝与 `Canvas.drawBitmap` | 24–30+ FPS 下 1080×2400 RGBA 内存带宽与 CPU 占用偏高、易掉帧发热 |
| **T2 `SurfaceTexture(false)` + `EGL14/GLES20` GPU 硬件直绘（选定）** | **以 `SurfaceTexture(false)` 创建虚拟屏永久 `Surface`，专用 GL 线程绑定 `GL_TEXTURE_EXTERNAL_OES`，按需切换 `EGLSurface` 直绘到 `TextureView`** | **需维护 EGL 上下文、1×1 Pbuffer 兜底、窗口销毁同步锁存与两级退避逻辑** | **受系统 `FLAG_SECURE` 限制隐私窗口呈黑屏；窗口 `EGLSurface` 异常时退回 Pbuffer + `updateTexImage()` 排空，EGL 初始化不可用时由 `VirtualDisplayHost` 回退到现有 `ImageReader` 排空，确保绝不阻塞虚拟屏** |

**选择理由**：用户明确要求 24–30+ FPS 投屏级流畅跟手；T2 是 Android 原生系统级零拷贝通路，且已验证不干扰 SurfaceFlinger 截图。

---

## 4. 判据

以下条目全部满足方可视为实现达标：

1. **虚拟屏生命周期零干扰**：`VirtualDisplayHost` 中每个 `Attempt` 仍持有独立的永久 `Surface` 直至 `createSettled()`（EGL 可用时为 `SurfaceTexture(false)` 构造的 `Surface`，`egl_init_failed` 时回退为现行 `ImageReader` 排空底座），预览窗开启/关闭/拖动/缩放/切入 `VirtualDisplayPreviewActivity`/发生 `EGL` 失败时，均**不得**使 `Attempt` 退休、`descriptor()` 变为空，也不得阻断或污染服务端 `screencap`。
2. **GPU 单路输出优先级、双槽位与安全销毁**：`VirtualDisplayRenderer` 独立持有 `activitySink` 与 `pipSink` 两个槽位，按 `sinkId` 精确清理，同一时刻最多只向高优先级有效槽位（`VirtualDisplayPreviewActivity(60 FPS)` > `VirtualDisplayPreviewOverlay(30 FPS)` > `IdleDrain(0 FPS)`）提交渲染；目标不可见或主屏非交互态（`!powerInteractive`）时仅在 `Pbuffer` 上下文执行 `updateTexImage()` 排空帧队列、不调用 `eglSwapBuffers`；`VirtualDisplayPreviewActivity.onStop()` 立即 `clearSink(SINK_ACTIVITY)`、`onStart()` 若可用则重新绑定；`onSurfaceTextureDestroyed` 同步阻塞等待 GL 线程销毁对应 `EGLSurface`（`CountDownLatch` 等待 `200ms` 成功时返回 `true`；超时则标记由 GL 线程在销毁 `EGLSurface` 后自行 `surfaceTexture.release()` 并向系统返回 `false`，避免 `USE_AFTER_FREE`）。
3. **纯 Java 逻辑可测性与不变量（`PreviewLogic`）**：
   - `canEnterPreviewPage(enabled, mode, hasVirtualDisplay)` 仅在 `enabled && "virtual".equals(mode) && hasVirtualDisplay` 时返回 `true`；
   - `shouldShowFloatingPreview(enabled, mode, hasVirtualDisplay, currentGeneration, dismissedGeneration, overlayGranted, previewPageVisible)` 仅在 `enabled && "virtual".equals(mode) && hasVirtualDisplay && overlayGranted && !previewPageVisible && !isDismissedForGeneration(currentGeneration, dismissedGeneration)` 时返回 `true`；
   - `computeWindowSize(widthDp, displayW, displayH, boundsW, boundsH, topBarDp)` 严格保持 `displayW / displayH` 宽高比，画布最大高 `maxCanvasH = min(floor(boundsH * 0.74), boundsH - topBarDp - 16)`，画布宽度钳位在 `[96dp, min(280dp, boundsW - 16dp, floor(maxCanvasH * aspect))]`；
   - `nextPresetWidth(currentWidthDp, maxWidthDp)` 在 `116 / 168 / 224 dp`（每档均先按 `maxWidthDp` 钳位）间循环前进：跳向首个满足 `currentWidthDp < clampedPreset - 4` 的档位，否则回绕至首个档位（保证小屏或横屏下永不卡死在被钳位的最大档）。
4. **双可见性解耦、旋转随动与生命周期收口**：
   - `MainActivity` 在前台时隐藏 `StatusOverlay`，**保持 `VirtualDisplayPreviewOverlay` 显示**；
   - `VirtualDisplayPreviewActivity` 在前台时**同时隐藏 `StatusOverlay` 与 `VirtualDisplayPreviewOverlay`**，且该 Activity 必须通过 `PrimaryDisplayUi` 在 `Display.DEFAULT_DISPLAY` 校验并驻留；
   - `VirtualDisplayPreviewOverlay` 在 `stopPending`、虚拟屏丢失/释放、切往 `primary` 模式或 `previewPageVisible` 时立即调用 `windows.removeView` 移除窗口并同步释放 `TextureView` Sink（不依赖 `View.GONE`）；收到虚拟屏旋转导致的 `Descriptor` 宽高变化或系统 `onConfigurationChanged` 时，即时重算等比窗口尺寸、刷新调色板并调用 `updateViewLayout`；
   - `VirtualDisplayPreviewActivity` 在会话结束/虚拟屏关闭时**留在当前页**，显示「虚拟屏已关闭」+ 受控原因文案 + 「返回控制」按钮，底部停止按钮进入与首页一致的禁用/隐藏态；虚拟屏宽高旋转变化时实时重算居中容器比例。
5. **交互、防误触与快捷入口规则**：
   - `VirtualDisplayPreviewOverlay` 使用 `FLAG_NOT_FOCUSABLE`（**不加** `FLAG_WATCH_OUTSIDE_TOUCH`），点窗外不关闭；画布点击不向虚拟屏注事件；容器启用 `setClipToOutline(true)` 真实裁切圆角；右下角 `22×22dp` 拖柄注册 `setSystemGestureExclusionRects`；仅在 `ACTION_UP`/`ACTION_CANCEL`/双击时持久化 `PreviewPreference`，不在 `ACTION_MOVE` 高频写盘；
   - 外置顶栏高 `28dp`，右侧红色 `停止` 按钮在 `stopPending` 时呈低对比禁用态；点 `×` 仅把当前 `Descriptor.generation` 写入 `dismissedGeneration`，**绝不修改 `PreviewPreference` 的 `enabled` 持久化值**；下次新建虚拟屏获得新 `generation` 时自动恢复弹出；
   - 三态悬浮面板 `panel` 顶栏右侧（缩球按钮左侧）的 `overlay_pip` 按钮仅在 `selectedMode == virtual && display != null` 时显示：若当前悬浮预览窗正在显示，点击则写入 `dismissedGeneration` 临时收起；若当前未显示（无论因开关关闭还是曾点 `×` 收起），点击则置 `PreviewPreference.enabled = true` 并清空 `dismissedGeneration` 立即弹出；
   - 拖动顶栏或画布自由移位并持久化归一化 `(x, y)`；双击画布切换三档并弹短暂尺寸提示；拖动右下角 `22×22dp` 抓手连续等比缩放并持久化 `width_dp`。
6. **控制页卡片与开关规范**：
   - `Home.tsx` 在「操作屏幕」卡片正下方渲染「虚拟屏实时预览」卡片；右侧独立胶囊开关（`role="switch"`）点击不触发卡片主体点击；**开关下方不显示“已记住”字样**；
   - 仅当 `canEnterPreviewPage` 为真时卡片主体可点击并调用 `ControlNative.openVirtualDisplayPreview()`，否则禁用点击且在副文案解释当前不可进入原因。
7. **构建与体积门禁**：`android-control/test.ps1`（8 个纯 JVM 测试 + `tsc --noEmit` + Vitest）全绿，`android-control/build.ps1` 产出的 `control.apk` 仍严格小于 `524288` 字节（512 KiB）。

---

## 5. 算法

### 5.1 GPU 直绘与消费底座状态机（`VirtualDisplayRenderer`）

```text
启动初始化探测（VirtualDisplayHost / VirtualDisplayRenderer）:
  GL 线程尝试初始化 EGL14Display + EGL14Context + 1×1 PbufferSurface
     ├─ 失败（egl_init_failed）──▶ 记录受控白名单事件，标记 rendererUnavailable=true
     │                            VirtualDisplayHost 回退到现有 ImageReader.acquireLatestImage().close() 排空底座
     └─ 成功 ──▶ 后续创建 Attempt 直接走 GPU 纹理消费底座

主线程（创建 Attempt，EGL 可用时）:
  SurfaceTexture st = new SurfaceTexture(false)  // Android 上构造后即处于 detached 状态，绝不在主线程调 detachFromGLContext()
  st.setDefaultBufferSize(width, height)
  st.setOnFrameAvailableListener(onFrame, glHandler)
  new Surface(st) ──▶ 送入 RootDisplayConnection CREATE
  renderer.registerAttempt(generation, st) ──▶ 提交 GL 线程排队：st.attachToGLContext(texId)，置 attached=true，并安全执行一次初始 updateTexImage()

虚拟屏生产新帧（Binder/BufferQueue）:
  onFrameAvailable(st) on GL 线程:
     │  若 !attached 则跳过，等待 attachToGLContext 后的初始排空
     ▼
  eglMakeCurrent(pbufferSurface) + st.updateTexImage()   // 始终在有效的当前 EGLContext 上排空帧
     │
     ├─ [target = pickActiveSink() 为空 || screenOff || (now - lastDrawNs < frameIntervalNs)]
     │     ──▶ 结束本帧（0 GPU 渲染，仅排空）
     │
     └─ [target != null && !screenOff && 满足帧率间隔（activitySink 60 FPS > pipSink 30 FPS）]
           ──▶ eglMakeCurrent(target.eglSurface)
           ──▶ glViewport(0, 0, target.w, target.h)
           ──▶ 采样 st.getTransformMatrix(mtx) 绘制全屏四边形（GL_TEXTURE_EXTERNAL_OES）
           ──▶ eglSwapBuffers(target.eglSurface)
           （若特定窗口交换失败：记 egl_swap_failed，销毁故障 target.eglSurface，切回 Pbuffer 继续 updateTexImage() 排空）

窗口切换 / TextureView 销毁与 Activity 生命周期:
  Activity.onStart() / TextureView.onSurfaceTextureAvailable(surface, w, h)
     ──▶ post GL 线程 setSink(sinkId, surface, w, h)（pipSink 与 activitySink 独立槽位，互不误删）
  onSurfaceTextureSizeChanged(surface, w, h) ──▶ post GL 线程 resizeSink(sinkId, w, h)
  Activity.onStop() ──▶ post GL 线程 clearSink(SINK_ACTIVITY)（不等 onDestroy，立刻让出槽位给悬浮预览窗）
  onSurfaceTextureDestroyed(surfaceTexture):
     ├─ 若渲染器已关闭或 !glThread.isAlive() ──▶ 立即返回 true（不等待 200ms）
     └─ 否则提交 GL 线程 clearSinkAndDestroySurface(sinkId, surfaceTexture) 并 CountDownLatch.await(200ms):
           ├─ 等到确认 ──▶ 返回 true（GL 线程已销毁 EGLSurface 并切回 Pbuffer，系统安全回收 SurfaceTexture）
           └─ 超时未回 ──▶ 标记由 GL 线程在销毁 EGLSurface 后自行调用 surfaceTexture.release()，向系统返回 false（防止 USE_AFTER_FREE）
```

> **为什么使用 `new SurfaceTexture(false)`（singleBufferMode=false）+ 独立 `EGLContext` + 1×1 Pbuffer**：
> 1. Android 中 `new SurfaceTexture(false)` 构造后本身即处于 detached 状态，无需也**禁止**在无 `EGLContext` 的主线程调用 `detachFromGLContext()`；主线程设置默认尺寸和 `glHandler` 监听后即可 0ms 非阻塞拿到 `Surface`，再由 GL 线程用 `st.attachToGLContext(texId)` 完成单次绑定；
> 2. 独立 1×1 `EGLSurface` Pbuffer 作为常驻默认表面，保证即使预览悬浮窗和预览页同时销毁（无任何 `TextureView` 存在），GL 线程仍保有有效的 `EGLContext` 来执行 `st.updateTexImage()` 排空帧；若 `EGL14` 初始化本身失败（无可用 `EGLContext`），则不能用 `updateTexImage()` 排空，而由 `VirtualDisplayHost` 回退到现有 `ImageReader` 底座保住虚拟屏；
> 3. 每一代 `Attempt` 独立创建与释放自己的 `SurfaceTexture` 和 `Surface`；`createSettled()` 后由 `VirtualDisplayHost` 通知渲染器销毁该代次纹理，与现行 `closeReaderIfCreateSettled` 守卫一一对应。

### 5.2 双可见性与单路 GPU 输出矩阵

| 当前前台界面 | `MainActivity` 可见 | `PreviewActivity` 可见 | `StatusOverlay`（三态） | `VirtualDisplayPreviewOverlay`（悬浮预览） | `VirtualDisplayRenderer` 有效 Sink |
| --- | --- | --- | --- | --- | --- |
| 其他 App / 桌面 | `false` | `false` | **显示**（含虚拟屏期 `panel` 快捷按钮） | 若满足条件则**显示**（`30 FPS`） | 悬浮预览窗（若显示）或空排空（`0 FPS`） |
| 控制 App 主页/消息 | `true` | `false` | **隐藏** | 若满足条件则**继续显示**（`30 FPS`） | 悬浮预览窗（若显示）或空排空（`0 FPS`） |
| 独立预览页 | `false`/`true` | `true` | **隐藏** | **隐藏**（防自拍与双路输出） | 独立预览页（`60 FPS`；无虚拟屏时为空态 `0 FPS`） |

### 5.3 纯 Java 决策核心（`PreviewLogic.java`）

```java
static boolean isDismissedForGeneration(String currentGeneration, String dismissedGeneration) {
    return currentGeneration != null && !currentGeneration.isEmpty()
            && currentGeneration.equals(dismissedGeneration);
}

static boolean canEnterPreviewPage(boolean enabled, String mode, boolean hasVirtualDisplay) {
    return enabled && "virtual".equals(mode) && hasVirtualDisplay;
}

static boolean shouldShowFloatingPreview(boolean enabled, String mode, boolean hasVirtualDisplay,
        String currentGeneration, String dismissedGeneration,
        boolean overlayGranted, boolean previewPageVisible) {
    return canEnterPreviewPage(enabled, mode, hasVirtualDisplay)
            && overlayGranted
            && !previewPageVisible
            && !isDismissedForGeneration(currentGeneration, dismissedGeneration);
}

static int nextPresetWidth(int currentWidthDp, int maxWidthDp) {
    // PRESETS = {116, 168, 224}
    for (int preset : PRESETS_DP) {
        int clamped = Math.max(MIN_WIDTH_DP, Math.min(maxWidthDp, preset));
        if (currentWidthDp < clamped - 4) return clamped;
    }
    return Math.max(MIN_WIDTH_DP, Math.min(maxWidthDp, PRESETS_DP[0]));
}

static WindowSize computeWindowSize(int requestedWidthDp, int displayW, int displayH,
        int boundsWidthDp, int boundsHeightDp, int topBarDp) {
    int safeDisplayW = displayW > 0 ? displayW : 1080;
    int safeDisplayH = displayH > 0 ? displayH : 2400;
    double aspect = (double) safeDisplayW / (double) safeDisplayH;
    int maxCanvasH = Math.max(64, Math.min(
            (int) Math.floor(boundsHeightDp * 0.74),
            boundsHeightDp - topBarDp - 16));
    int maxWByHeight = (int) Math.floor(maxCanvasH * aspect);
    int maxW = Math.max(MIN_WIDTH_DP, Math.min(MAX_WIDTH_DP, Math.min(boundsWidthDp - 16, maxWByHeight)));
    int w = Math.max(MIN_WIDTH_DP, Math.min(maxW, requestedWidthDp));
    int canvasH = Math.max(64, (int) Math.round(w / aspect));
    return new WindowSize(w, canvasH, canvasH + topBarDp, maxW);
}
```

### 5.4 中途关闭 / STOP / 旋转 / 失鲜处理

- **悬浮预览窗**：`ControlService.publishState()` 与 `onConfigurationChanged()` 调用 `previewOverlay.render(snapshot, displays.descriptor(), configuration)`。一旦 `shouldShowFloatingPreview(...)` 为假（含 `stopPending`、`selectedMode != "virtual"`、`descriptor == null`、`previewPageVisible == true` 或权限丢失），`previewOverlay` 立即 `windows.removeView` 关闭窗口（触发 `onSurfaceTextureDestroyed` 释放 `SINK_PIP`），不留黑屏或隐藏残留渲染；当 `descriptor` 宽高随虚拟屏旋转变化或屏幕配置变更时，重算等比尺寸、刷新调色板并调用 `updateViewLayout`。
- **独立预览页（`VirtualDisplayPreviewActivity`）**：订阅 `ControlApplication.state()` 与 `VirtualDisplayRenderer`；`onStart()` 检查 `textureView.isAvailable()` 绑定 `SINK_ACTIVITY`，`onStop()` 立即 `clearSink(SINK_ACTIVITY)`（不待 `onDestroy()`，让悬浮窗即时恢复）；虚拟屏旋转导致 `display` 宽高变化时同步重算居中容器比例；当 `descriptor == null`（含点击本页底栏 `停止操作`、服务端结束会话或模式切换）时，不 `finish()` 闪退，而是平滑切换为原地空态卡片（`虚拟屏已关闭` + 受控状态/原因标签 + `返回控制` 按钮），同时底部保留状态条并在非 `stopPending` / 已结束时禁用停止按钮。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动类型 | 说明 |
| --- | --- | --- |
| `android-control/app/src/main/java/com/mobileuse/vnext/PreviewLogic.java` | 新增（纯 Java） | 无 `android.*` 依赖的准入判定、代次防重弹判定、三档轮转、等比尺寸钳位与归一化位置算法，供 JVM 单测直接覆盖 |
| `android-control/app/src/main/java/com/mobileuse/vnext/PreviewPreference.java` | 新增 | 读写独立 `SharedPreferences("preview_ui", MODE_PRIVATE)`（`enabled`、`width_dp`、`x`、`y`），只做本机 UI 偏好持久化，不写入同步请求或 `control-lifecycle` |
| `android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayRenderer.java` | 新增 | 专用 `HandlerThread("control-display-gl")` + `EGL14/GLES20`（`GL_TEXTURE_EXTERNAL_OES`）单路渲染器；探测 EGL 可用性并持 `activitySink`/`pipSink` 独立双槽位、1×1 Pbuffer 兜底、30/60 FPS 限帧、息屏停帧及带关闭短路/超时兜底的同步 `EGLSurface` 摘除 |
| `android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewOverlay.java` | 新增 | 独立画中画悬浮窗（`TYPE_APPLICATION_OVERLAY`、`FLAG_NOT_FOCUSABLE`、无 `FLAG_WATCH_OUTSIDE_TOUCH`）；`28dp` 外置顶栏（语义点 + 短状态 + 一键 `停止` + `×`）、`TextureView` 只读画布、`setClipToOutline(true)` 圆角裁切、单指拖动、双击切三档、右下角 `22×22dp` 拖柄自由缩放（带 `setSystemGestureExclusionRects`）、短暂尺寸浮标、对齐 `OverlayPalette`、`SecurityException`/`BadTokenException`/`InputChannel` 瞬态容错，且仅在 `ACTION_UP`/`ACTION_CANCEL`/双击时 `apply()` 偏好 |
| `android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewActivity.java` | 新增 | 原生独立预览页；强制 `PrimaryDisplayUi.isPrimary(this)` 主屏隔离；`onStart()`/`onStop()` 主动绑定与释放 `SINK_ACTIVITY`；顶栏返回 / `小窗`（发 `ACTION_SHOW_PREVIEW` 切回悬浮窗）、居中自适应旋转的 `TextureView`（60 FPS）、原地空态卡片、底栏状态 + 全宽 `停止操作` 按钮 |
| `android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java` | 修改 | EGL 可用时将每个 `Attempt` 的消费底座切换为向 `VirtualDisplayRenderer` 注册的 `SurfaceTexture(false)`，不可用时无缝回退现行 `ImageReader` 排空；保持 `createSettled()` 资源窗口、退休集合及 `Descriptor` 对外契约不变；新增供服务与独立页绑定的渲染器访问入口 |
| `android-control/app/src/main/java/com/mobileuse/vnext/ControlApplication.java` | 修改 | 拆分 `visibleMainActivities` 与 `visiblePreviewActivities`：提供 `controlUiVisible()`（任一在前台为真，控制 `StatusOverlay`）与 `previewPageVisible()`（仅 `VirtualDisplayPreviewActivity` 在前台为真，控制 `VirtualDisplayPreviewOverlay` 及 GPU Sink 路由）；持有一个可选的进程内活动 `VirtualDisplayRenderer` 引用（服务创建时绑定、`onDestroy` 先于 `displays.close()` 清除） |
| `android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java` | 修改 | 持有 `VirtualDisplayPreviewOverlay` 与 `dismissedGeneration`；新增非导出私有 `ACTION_SHOW_PREVIEW`（清零 `dismissedGeneration` 并即时 `publishState()`，用于主页胶囊重开、独立页点「小窗」与三态面板快捷拉回；`ACTION_REFRESH` 保持只刷新状态）；结合 `powerInteractive` 驱动渲染器息屏停帧；`onConfigurationChanged` 同步向 `previewOverlay` 传入 `configuration` 刷新位置与主题；`onDestroy()` 先关闭 `previewOverlay` 并清零 `ControlApplication` 渲染器引用后再 `displays.close()` |
| `android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java` & `overlay_status.xml` | 修改 | 仅在 `panel` 顶栏右侧图标区（缩球按钮左侧）新增 1 枚 `30dp` 小窗预览按钮（`id/overlay_pip`，仅 `selectedMode == virtual && display != null` 时显示，其余三态外观与交互不变）；将 `pipActive` 纳入 `applyChrome` 缓存键（或独立着激活色）并在点击时按显隐切换「临时收起 / 置 `PreviewPreference.enabled=true` 并发 `ACTION_SHOW_PREVIEW` 拉回」 |
| `android-control/app/src/main/java/com/mobileuse/vnext/ControlBridge.java` & `MainActivity.java` | 修改 | `ControlBridge` 新增 `setPreviewEnabled(boolean enabled)` 与 `openVirtualDisplayPreview()`；`MainActivity` 持久化 `PreviewPreference`，开启开关时发送 `ACTION_SHOW_PREVIEW`、关闭时发送 `ACTION_REFRESH` 通知运行中 `ControlService`，并在准入满足时通过 `PrimaryDisplayUi` 打开 `VirtualDisplayPreviewActivity` |
| `android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotMapper.java` & `UiSnapshotCodec.java` | 修改 | 在 `UiSnapshotCodec.Input` 与 JSON `local` 下新增 `previewEnabled`（布尔）字段；不改 `BRIDGE_VERSION = 1` 与 `runtimeSummary()` 六组摘要既有结构（或在本地能力行不增加干扰） |
| `android-control/app/src/main/java/com/mobileuse/vnext/DiagnosticLog.java` | 修改 | 新增白名单事件 `PREVIEW_RENDERER_ERROR("preview.renderer_error")`，仅记受控短码，绝不记录图像或坐标 |
| `android-control/app/src/main/AndroidManifest.xml` | 修改 | 声明非导出 `VirtualDisplayPreviewActivity`（同 `MainActivity` 配置变更属性，禁用任务多开），不增加任何新系统权限 |
| `android-control/app/src/main/res/` | 新增/修改 | 新增 `overlay_preview.xml`、`activity_virtual_display_preview.xml`、少量矢量图标（`ic_overlay_pip.xml`、`ic_overlay_close.xml`、`ic_preview_back.xml`）及 `strings.xml` 文案 |
| `android-control/web/src/` | 修改 | `bridge/types.ts`（`Snapshot.local.previewEnabled`、`ControlNative` 两新方法）、`bridge/mock.ts`、`ui.tsx`（预览图标）、`Home.tsx`（「虚拟屏实时预览」卡片 + 独立胶囊开关，开关下**不显示“已记住”**）、`styles.css`、`tests/App.test.tsx` |
| `android-control/tests/.../PreviewLogicTest.java`、`UiSnapshotCodecTest.java`、`android-control/test.ps1` | 新增/修改 | 新增 `PreviewLogicTest`（含反向对照），补全 `UiSnapshotCodecTest` 新字段断言，`test.ps1` 接入第 8 个纯 JVM 测试并同步头部第 2 行注释（`7 个` → `8 个纯 JVM 测试`） |
| `release/versions.json` 及生成文件 | 修改 | `release_version`: `0.43.0 → 0.44.0`，`android_version_code`: `45 → 46`，`contract_version` 维持 `37`，`source_commit` 同步更新 |
| `README.md` & `docs/` | 同步更新 | 同步版本号示例与运维/构建/测试列表，提交前通过独立只读文档审计 |

### 6.2 配置与取值

- **偏好存储 `SharedPreferences("preview_ui", MODE_PRIVATE)`**：
  - `enabled`（`boolean`）：默认 `false`（用户可在控制页胶囊开关随时开启并持久化记忆，覆盖安装保留）。
  - `width_dp`（`int`）：默认 `168`，有效范围 `[96, 280]`；超出时由 `PreviewLogic.normalizeWidthDp` 钳位。
  - `x` / `y`（`float`）：默认 `0.94f` / `0.56f`（右下偏中），经 `PreviewLogic.clampNormalized` 限制在 `[0f, 1f]`。
- **关键尺寸与帧率常数**：
  - 外置顶栏高度：`28dp`；关闭按钮与快捷停止按钮在顶栏内紧凑排布，不侵入画布；
  - 双击三档宽度：`116dp`（小）、`168dp`（中）、`224dp`（大）；
  - 自由缩放宽范围：`[96dp, 280dp]`；最大画布高度：`min(floor(availableBounds.height * 0.74), availableBounds.height - 28dp - 16dp)`，确保竖屏 `9:20` 在 `224dp` 大档下仍清晰可辨且不越出屏幕安全区；
  - 目标帧率上限：悬浮小窗 `30 FPS`（`33_333_333 ns`），独立全屏预览页 `60 FPS`（`16_666_666 ns`）。

### 6.3 日志与可观测性

- 严格遵守 `AGENTS.md` #10 白名单：不将任何像素、帧耗时明细、窗口坐标、屏幕分辨率或节点信息写入 `DiagnosticLog` 或系统 `Log`。
- 仅在发生 `EGL14` 初始化或渲染异常时记录一条去重后的受控事件 `preview.renderer_error`（code 如 `egl_init_failed` / `egl_swap_failed`），帮助诊断驱动兼容问题，且不影响虚拟屏继续工作。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（`AGENTS.md` #1） | 不变：预览纯只读，无输入通道、无会话权威，不修改 `/v1/control/*` 与 `/api/*` |
| STOP 不等待（`AGENTS.md` #2） | 更便捷且一致：悬浮预览窗顶栏与独立预览页底栏的一键 `停止` 都直接调用 `ControlService` 同一个 `requestStop(STOP_REASON_USER)`，0ms 本地撤权、不阻塞网络/渲染线程 |
| 会话韧性（[docs/architecture.md:97](../../../../docs/architecture.md#L97)） | 不变：`VirtualDisplayHost` 的 `SurfaceTexture` 底座完全独立于预览 `TextureView` 的 `EGLSurface`，任意 UI 开关、崩溃或 EGL 降级均不破坏虚拟屏 |
| 隔离约束（[device.go:863](../../../../internal/android/device.go#L863)） | 不变：`VirtualDisplayPreviewOverlay` 与 `VirtualDisplayPreviewActivity` 均强绑定 `Display.DEFAULT_DISPLAY`，绝不出现在虚拟屏 |
| 升级保留 App 私有数据（`AGENTS.md` #19） | 兼容：新增独立 `preview_ui` 偏好文件，缺失字段全部安全落回默认值，不触碰 `messages.json`、`control-lifecycle` 或 `overlay_ui` |
| APK 体积上限（`512 KiB`） | 可控：全部使用 Android 原生 `EGL14`/`GLES20`/`TextureView`，增量约 15–25 KiB（基线约 `211 KiB`，远低于 `512 KiB` 门限） |

### 6.5 契约与文档影响

- `/api/*`、`/v1/control/sync`、`/v1/control/stop`、`contract_version=37` 及 MCP 工具目录指纹**均不变**。
- `docs/architecture.md`、`docs/control-protocol.md`、`docs/interface.md`、`README.md` 同步版本号示例（`0.44.0` / `46`）；`docs/phone-operations.md` 补充 `preview_ui` 偏好与控制 App 悬浮预览/独立预览页说明；`docs/release.md` 同步 `0.44.0/46`、`source_commit` 说明及 `android-control/test.ps1` 纯 JVM 测试清单（7 个 → 8 个，增列 `PreviewLogicTest`）。所有 `docs/` 改动在实现提交前须经独立只读文档审计 subagent 取得 `clean` 结论（`AGENTS.md` #15）。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

- 让用户在主屏操作其他应用或停留在控制 App 主页时，以投屏级流畅度（24–30+ FPS）实时监控 Agent 在虚拟屏里的每一步界面变化；
- 发现异常弹窗或操作偏差时，可直接从预览小窗顶栏或独立预览页底栏 **1 步急停**，不再需要反复切屏或盲等超时；
- 通过持久化的主页胶囊开关与按会话代次隔离的 `×` 临时收起，兼顾“新会话自动浮出盯屏”与“本会话随时暂隐不打扰”。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 虚拟屏内打开支付/银行/密码等声明 `FLAG_SECURE` 的窗口时预览画面呈黑屏 | Android SurfaceFlinger 策略禁止非系统录制权限消费 `FLAG_SECURE` 受保护缓冲区（与服务端 `screencap` 一致），本方案不绕过系统安全策略 |
| 未授予 `SYSTEM_ALERT_WINDOW` 权限或后台弹窗被 ROM 拦截时，主屏无法弹出悬浮预览窗 | 系统限制 `TYPE_APPLICATION_OVERLAY`；此时首页卡片仍可点击进入全屏 `VirtualDisplayPreviewActivity` 完成实时预览 |
| 无法在预览小窗或独立预览页内直接点击、滑动或输入控制虚拟屏内的应用 | 严格保持只读监控以守住 `internal/engine` 唯一执行权威；如需人工接管，须通过 STOP 或 `app(handoff)` 移交主屏 |
| 待命（无会话）或「主屏共享」模式下不可进入预览，且无画面输出 | 待命时尚未创建虚拟屏（`display == null`），主屏共享时操作对象就是用户面前的默认主屏 |
| 依赖设备 GPU/EGL 能力且悬浮窗上限 30 FPS；不会缩短服务端停止同步或设备动作耗时 | 渲染仅做本地只读旁路消费；窗口表面失败退回 `Pbuffer` + `updateTexImage()` 排空，若初始化 `EGL14` 不可用则由 `VirtualDisplayHost` 回退到现行 `ImageReader` 排空底座（不显示画面但保住虚拟屏），且 STOP/设备收尾耗时仍由 `ControlService` 与 `engine` 决定 |

### 7.3 成本

- **APK 体积**：原生 Java 类 + 2 个 XML 布局 + 3 个小矢量图标 + 少量 React 卡片/样式，预计净增 `15–25 KiB`，总包仍远低于 `512 KiB` 硬限。
- **运行时功耗与内存**：1 个专用轻量 GL 线程 + 1 份外部纹理绑定；息屏或无活跃预览界面时仅执行轻量的 `updateTexImage()` 帧排空，不执行着色器渲染与 `eglSwapBuffers`；相比 CPU `ImageReader` 拷贝方案，内存与 CPU 占用更低。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `PreviewLogicTest` — 准入与代次收起判定 | 仅 `enabled && virtual && hasVirtualDisplay` 可进独立页；同 `generation` 命中 `dismissedGeneration` 抑制悬浮窗，换新 `generation` 自动失效；**反向对照**：若忽略 `dismissedGeneration` 或在 `primary` 模式放行则断言失败 |
| `PreviewLogicTest` — 尺寸钳位与三档切换 | `computeWindowSize` 严格保持宽高比且高度不越 `74%` 安全区；`nextPresetWidth` 正确在 `116 → 168 → 224 → 116` 循环；**反向对照**：去掉最大高度钳位或错算比例则断言失败 |
| `UiSnapshotCodecTest` — 桥接字段与摘要不变式 | 校验 `local.previewEnabled` 正确序列化为 JSON 布尔值，且既有 `runtimeSummary()` 六组输出与 `BRIDGE_VERSION=1` 不回归 |
| 前端 `App.test.tsx` — 首页卡片与胶囊开关 | 覆盖四态文案内核（关闭 / 主屏模式 / 待建屏 / 可预览）、点击开关只调 `setPreviewEnabled` 不触发 `openVirtualDisplayPreview`、可进入时点击主体调 `openVirtualDisplayPreview`、以及**开关区域不含“已记住”文案**断言 |
| 既有全量回归 | `./android-control/test.ps1`（8 个纯 JVM 测试 + `tsc --noEmit` + Vitest）全绿；`android-control/build.ps1` 成功产出 `< 512 KiB` APK；主代理亲自执行 `GOEXPERIMENT=jsonv2 go test ./...`（15 分钟超时）零回归 |

### 8.2 实机/系统级（`AGENTS.md` #19 默认三项交付）

由主代理亲自执行：

1. **手机整组覆盖部署（含手机 MCP、保留 App 私有数据）**：
   - 在干净实现提交上运行 `./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`、`./scripts/deploy.ps1 -SkipBuild -Manifest build/release/manifest.json`；
   - 核验手机 `control.apk` 为 `0.44.0`（`versionCode=46`）、`contract_version=37`、保留既有 `messages.json` / `overlay_ui` / `control_ui`、`can_start=true`。
2. **覆盖变更行为的最小实机闭环**：
   - **主页卡片与记忆开关**：确认开关下方无“已记住”字样；切开关、杀进程/覆盖升级后偏好保留；待命与主屏共享下卡片主体不可点击进入；
   - **GPU 实时画面与 `screencap` 共存**：启动虚拟屏会话并执行实际滚动/打开应用，实机确认悬浮预览窗（30 FPS）与独立预览页（60 FPS）画面流畅跟手、横竖屏自适应，同时调用 Agent `observe` / `snap` 验证 `screencap` 正常无黑屏/冲突；
   - **悬浮窗交互与只读边界**：主屏其他应用下点预览窗外部不收起、点下层控件透传正常；单指拖动、双击切 `116/168/224dp` 三档、右下角拖柄自由缩放；单击画面确认不注入触摸；
   - **`×` 临时收起与三态面板快捷拉回**：点 `×` 收起后胶囊开关仍为开，可通过三态面板顶栏图标重新唤出；重启新虚拟屏会话时自动弹出；
   - **双可见性切换与独立页急停**：切到控制 App 主页时 `StatusOverlay` 隐藏而预览悬浮窗继续浮着；点卡片进入 `VirtualDisplayPreviewActivity` 后双悬浮窗同时隐藏；在独立页点底栏 `停止操作` 后页面留在原地展示「虚拟屏已关闭（用户停止）」空态与返回按钮；
   - **边界场景**：息屏再亮屏恢复渲染；关闭悬浮窗权限后悬浮窗隐藏但主页仍可进独立页；深/浅色主题随动。
3. **同源码提交构建替换 Windows 主机工具与双端独立探针**：
   - 在同一干净实现提交上运行 `./scripts/build-host-tools.ps1` 与 `./scripts/build-host-tools.ps1 -VerifyOnly`，核验替换磁盘 `build/device-mcp.exe` 与 `build/mcp-probe.exe`；
   - 运行新 `build/mcp-probe.exe` 分别验证主机 stdio（`build/device-mcp.exe`）与手机 HTTP MCP（`http://127.0.0.1:18883/mcp`）。
   - 依赖该服务的外围 Agent 客户端配置与托管 MCP 进程重连由用户处理。

### 8.3 记录

实际命令、环境、产物哈希、单测与实机结论写入 `maintenance/verification/virtual-display-preview.md`，严格区分「已实现 / 已单测 / 已实测」。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 形态方案 | 选定 R2：独立画中画悬浮窗 `VirtualDisplayPreviewOverlay` + 控制页卡片开关 + 原生独立预览页 `VirtualDisplayPreviewActivity` |
| 渲染管线 | 选定 T2：`SurfaceTexture(false)` + `EGL14/GLES20` 单路硬件直绘（小窗 30 FPS，独立页 60 FPS，息屏 0 FPS 排空） |
| 控制页开关样式与位置 | 放在「操作屏幕」卡片下方，左侧点击进入独立页（仅胶囊开 + 虚拟屏模式 + 虚拟屏已创建时可进），右侧独立胶囊开关持久化记忆，开关下方不显示“已记住” |
| 悬浮窗控件与尺寸交互 | 严格只读，外置 `28dp` 顶栏含一键 `停止` + `×`；支持单指拖动、双击 `116/168/224 dp` 三档切换、右下角拖柄 `[96, 280] dp` 自由缩放 |
| `×` 关闭语义与面板入口 | 点 `×` 仅按当前 `generation` 临时收起，不关闭胶囊总开关；三态悬浮面板顶栏在虚拟屏运行期提供 `30dp` 快捷拉回按钮 |
| 双可见性与空态策略 | 控制页首页保留悬浮预览窗（仅隐藏 `StatusOverlay`）；进独立预览页时双悬浮窗同隐；独立页内虚拟屏关闭时原地停留提示与返回入口 |
| 协议与版本号 | `/api/*`、`/v1/control/*`、`contract_version=37` 不变；`release_version`: `0.43.0 → 0.44.0`，`android_version_code`: `45 → 46` |
| 发布交付范围 | 按 `AGENTS.md` #19 执行全部三项交付 |

### 9.2 未决

- **本提案确认**：用户已确认进入实施；实现审查与文档审计结论见[验证记录](../../../verification/virtual-display-preview.md)。

---

## 10. 实施顺序

1. **S0 版本准备**：修改 `release/versions.json`（`0.44.0` / `46`）并运行 `scripts/generate-version.ps1`，校验 `-Check` 通过。
2. **S1 纯 Java 逻辑与编解码单测**：实现 `PreviewLogic.java`、`PreviewPreference.java`、更新 `UiSnapshotCodec.java`、编写 `PreviewLogicTest.java` 与 `UiSnapshotCodecTest.java` 补充断言、接入 `android-control/test.ps1` 并运行纯 JVM 测试全绿（含反向对照）。
3. **S2 GPU 硬件直绘底座**：实现 `VirtualDisplayRenderer.java`（含 1×1 Pbuffer、OES 着色器、同步销毁锁与 EGL 异常降级），改造 `VirtualDisplayHost.java` 消费入口（保持 `createSettled()` 不变）。
4. **S3 服务与可见性协调**：更新 `ControlApplication.java`（双可见性通道）、`ControlService.java`（`dismissedGeneration`、息屏停帧与悬浮预览协调）、`DiagnosticLog.java`。
5. **S4 原生预览 UI 与悬浮入口**：实现 `VirtualDisplayPreviewOverlay.java`、`VirtualDisplayPreviewActivity.java`、`StatusOverlay.java` 顶栏快捷按钮及对应 XML 布局/矢量/`AndroidManifest.xml`。
6. **S5 控制桥与 WebView 前端**：更新 `ControlBridge.java`、`MainActivity.java`、`UiSnapshotMapper.java`，实现前端 `Home.tsx` 卡片与胶囊开关及 `App.test.tsx` 单测，运行 `./android-control/test.ps1` 全绿。
7. **S6 本地 APK 构建校验**：运行 `android-control/build.ps1` 确认编译通过且 `control.apk < 512 KiB`。
8. **S7 文档同步与独立文档审计**：更新 `README.md` 与受影响 `docs/`，交由独立只读文档审计 subagent 审核至 `clean`。
9. **S8 全量回归与实现提交**：主代理亲自执行 `GOEXPERIMENT=jsonv2 go test ./...`（15 分钟超时）与 `./android-control/test.ps1` 后提交实现与 `docs/`。
10. **S9 三项发布交付与实机闭环**：构建核验发布清单、手机整组覆盖部署、完成最小实机闭环验收、重建替换 Windows `build/device-mcp.exe` 与 `build/mcp-probe.exe` 并跑通双路探针验证。
11. **S10 归档**：将本提案移至 `maintenance/proposals/implemented/virtual-display-preview/README.md`，重写相对链接，补全 §11、写入 `maintenance/verification/virtual-display-preview.md` 与更新 `maintenance/status.md` 后单独提交归档。

---

## 11. 实现结果

实现提交：`10e7132436e87268019ef3a8c7dbbf442c95372c`。实现与验证记录：[virtual-display-preview.md](../../../verification/virtual-display-preview.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §5.1 GPU 直绘消费底座 | `VirtualDisplayRenderer.java`：`SurfaceTexture(false)` + `EGL14/GLES20`、1×1 Pbuffer 排空、双 Sink 30/60 FPS、强制不透明输出；`VirtualDisplayHost.java` 异步 attach 确认后再 CREATE，失败/300ms 超时回退 ImageReader，已交付消费面按退休结算释放 |
| §5.2/§5.4 双可见性与中途关闭 | `ControlApplication.java` 拆分主页/预览页可见性；`ControlService.java` 预览判据（含 `fresh && !stopPending`）、`dismissedGeneration`、`ACTION_SHOW_PREVIEW`、息屏上报；预览页原地空态、悬浮窗移除与面板触摸协调 |
| §6.1 悬浮窗 | `VirtualDisplayPreviewOverlay.java`、`overlay_preview.xml`、透明底细 L 拖柄、拖动/双击三档/自由缩放、`×` 代次收起、只读 |
| §6.1 独立预览页 | `VirtualDisplayPreviewActivity.java`、`activity_virtual_display_preview.xml`、`AndroidManifest.xml` 非导出声明 |
| §6.1 面板入口 | `StatusOverlay.java` + `overlay_status.xml` 的 `overlay_pip`，仅在 virtual 且已建屏时显示 |
| §6.1 桥接/前端 | `ControlBridge`/`MainActivity`/`UiSnapshotMapper`/`UiSnapshotCodec`；`Home.tsx` 卡片四态与胶囊开关、`types.ts`/`mock.ts`/`styles.css`/`App.test.tsx` |
| §4.3 纯 Java 决策与单测 | `PreviewLogic.java`、`PreviewPreference.java`、`PreviewLogicTest.java`、`UiSnapshotCodecTest` 补充断言 |
| 版本与文档 | `release/versions.json` 0.44.0/46 与生成文件、README 与 `docs/` 同步、独立文档审计 CLEAN |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 服务端/MCP 适配器测试与整组发布 | 用户当次范围明确排除（本任务不涉及服务改动）；未执行 Go 测试、`build-release`/`verify-manifest`/`deploy`、主机工具与双端探针，仅覆盖安装 `control.apk`。 |
| GPU 消费面释放时机 | 提案 §5.1 写“`createSettled()` 后销毁该代次纹理”；实机证明这会让预览永久无帧（`BufferQueue abandoned`）。实现改为 GPU 永久 SurfaceTexture 活到该 Attempt 退休清理确认/驱逐/Host close 5s 兜底；ImageReader 仍按 `createSettled()` 关闭。 |
| 异步 attach 确认 | 提案 §5.1 要求主线程 0ms 创建 Surface；为同时满足 STOP 不被阻塞且 attach 失败时不把失效 Surface 交给 CREATE，改为 GL 线程准备并确认 attach，主线程重验 STOP/命令代次后再派发，300ms 后回退 ImageReader。 |
| 几何边界 | §4.3 的等比/74% 与 §5.3 的 64dp/96dp 下限在极端 bounds 下不可同时满足；实现按 §5.3 公式优先并以单测锁定。 |
| STOP 空态原因 | 独立页停止后显示「虚拟屏已关闭」+受控原因；会话投影已清空时回落通用原因，未保证总是显示「用户停止」。 |
| 面板展开时的预览窗 | 两个悬浮窗重叠时预览窗改为一律 `FLAG_NOT_TOUCHABLE`，触摸交给面板；面板收起后恢复，避免点击被预览窗截获。 |
| 透明混合与手势复验 | 曾观察到预览与主屏画面混合；已加入强制 `alpha=1.0` 与 `TextureView.setOpaque(true)`，用户复测正常，根因未逐帧确认；面板协调修复后未再逐项手势复验。 |
| 未实机项 | 真实旋转、息屏恢复、悬浮窗权限撤销、深浅色切换、`FLAG_SECURE`、EGL 初始化失败强制回退、Activity/服务重建竞态未实机执行。 |

---

## 附：本提案不改变的事项

- Go 设备服务（`cmd/`、`internal/`）、`RootDisplayMain`、`RootDisplayProtocol`、`RootDisplayConnection` 协议与实现；
- `/api/*`、`/v1/control/sync`、`/v1/control/stop`、`contract_version=37`、13 个 MCP 工具及其目录指纹；
- `UiSnapshotCodec.BRIDGE_VERSION`（保持 `1`）与 `runtimeSummary()` 六组剪贴板摘要语义；
- `StatusOverlay` 的三态枚举（`ball`/`edge_handle`/`panel`）、`edge_handle` 与 `ball` 外观、外部点击缩球与 `overlay_ui` 偏好存储；
- `OverlayPalette.Colors` 与 `EdgeColors` 的全套色彩与对比度契约；
- Agent 消息中心、`control-lifecycle` 停止持久化与主屏共享原生二次确认弹窗逻辑。
