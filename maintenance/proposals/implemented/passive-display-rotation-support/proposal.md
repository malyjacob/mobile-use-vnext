# 提案：为虚拟屏与主屏共享模式提供被动横竖屏旋转支持及旋转态 GL 视觉快轨

状态：已实现（实现提交 `656ec53da9d864a88156004cb39cf998805c066f`，2026-12-23）。
基线提交：`a9a0d5f30e381517bc631d8ad6d6d417714294f3`（分支 `master`，`2026-12-22`）。
实现与验证记录：[passive-display-rotation-support.md](../../../verification/passive-display-rotation-support.md)
适用范围：`virtual` 与 `primary` 两种模式下的 `start`、`observe`、`act`（含 `act(image=true)`、`act(watch)` 与视觉变化采样）、`wait_for`、`snap`、`watch`、`app` 后观察，以及控制 App 虚拟屏创建、悬浮小窗预览、独立全屏预览页与 `VisualGlSampler` 缩略采样。
影响范围：`internal/device`、`internal/android`、`internal/engine`、`internal/imaging`、`android-control/app`（`DisplayHelperCore`、`RootDisplayProtocol`、`RootDisplayConnection`、`DiagnosticLog`、`VirtualDisplayHost`、`ControlService`、`VirtualDisplayRenderer`、`VisualGlSampler`、`VisualSample`、`ShizukuBridgeRules`、`PreviewLogic`、`VirtualDisplayPreviewOverlay`、`VirtualDisplayPreviewActivity` 及对应单测）、`release/versions.json` 与 `scripts/generate-version.ps1` 生成常量、全部相关 `docs/` 文档（不改动 14 工具 MCP Schema 与工具目录指纹）。
契约（`/api/*` 字段与 `contract_version`）：`/api/*` 公开请求/响应 JSON 字段与 MCP 工具 Schema、文本格式均**不改变**（`observation.screen` 与 `image.screen` 既有 `width`/`height`/`rotation`/`display_id` 字段原样复用，MCP 已在 `rotation != 0` 时输出 `rot=<1|2|3>`）；但因 `/v1/control/sync` 中虚拟屏 `display` 上报口径调整为“旋转后的逻辑宽高”且私有桥 `visual_sample` 的 `renderer` 轨放开 `rotation ∈ {0,1,2,3}`，`release/versions.json` 同步递增 `contract_version`（`60` → `61`）、`release_version`（`0.84.0` → `0.85.0`）、`android_version_code`（`89` → `90`）与 `source_commit`，确保 Go 服务与控制 App 严格版本锁步。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/device/types.go`、`internal/device/visual.go`、`internal/android/device.go`、`internal/android/dumpsys.go`、`internal/android/hierarchy.go`、`internal/engine/capture.go`、`internal/engine/control.go`、`internal/engine/act.go`、`internal/engine/gesture.go`、`internal/engine/text_submit.go`、`internal/engine/app.go`、`internal/engine/query_commit.go`、`internal/engine/snap.go`、`internal/engine/watch.go`、`internal/engine/act_watch.go`、`internal/engine/wait_for.go`、`internal/engine/visual_change.go`、`internal/imaging/visual_diff.go`、`android-control/app/src/main/java/com/mobileuse/vnext/DisplayHelperCore.java`、`RootDisplayProtocol.java`、`RootDisplayConnection.java`、`DiagnosticLog.java`、`VirtualDisplayHost.java`、`ControlService.java`、`VirtualDisplayRenderer.java`、`VisualGlSampler.java`、`VisualSample.java`、`ShizukuBridgeRules.java`、`PreviewLogic.java`、`VirtualDisplayPreviewOverlay.java`、`VirtualDisplayPreviewActivity.java`）。共识备忘录见 [README.md](README.md)。

---

## 0. 摘要

本提案在不改变虚拟屏基础自然分辨率与 DPI（与主屏 1:1 对齐，守住 `app.claim`/`app.handoff` 跨屏状态安全）的前提下，解决两大问题：① 虚拟屏因系统默认 `mFixedToUserRotation=true` 而忽略视频全屏等应用横屏请求；② 虚拟屏或主屏发生旋转后，Go 引擎冻结旧几何导致截图编码失败（`image_capture_failed`）、节点树被旧竖屏尺寸裁切、坐标越界（`invalid_coordinates`）、手势报错（`stale_screen`）及视觉快轨退化。选定路线为：**虚拟屏建屏时施加仅作用于该虚拟屏的 `fixed-to-user-rotation=disabled` + `user-rotation=lock 0`（绝不干扰主屏与物理传感器）**；Go 引擎建立以采集帧 `DisplayEvidence` 为第一权威、控制心跳与 `ProbeDisplay` 辅助同步的动态几何更新机制（同时覆盖 `virtual` 与 `primary`）；控制 App 区分悬浮小窗（自适应横向正向显示）与独立全屏预览页（保留原竖长画布框、横屏内容 90° 填满大框），并同步升级 `VisualGlSampler` 支持四向旋转采样。本提案不做主动切方向工具/按钮，不做自定义分辨率/比例/DPI。

---

## 1. 问题

### 1.1 现象与代价

在 OnePlus `PKR110`（Android 16 / SDK 36）实机上分别以虚拟屏（哔哩哔哩全屏）和主屏共享（YouTube 全屏）复现了全部可观测故障：

1. **虚拟屏无法响应应用横屏请求**：
   - 新建虚拟屏（`displayId=1064`，`1264×2780`，`560dpi`）上 `dumpsys window displays` 显示 `mFixedToUserRotation=true`。在哔哩哔哩视频页点击「展开全屏」后，屏幕拒绝旋转，视频停留在原竖屏小窗位置。
2. **旋转发生后，采集、截图、点击与手势在虚拟屏和主屏上以完全相同的 4 种错误失效**：
   - 当虚拟屏通过 `wm fixed-to-user-rotation -d 1064 disabled` 进入横屏（`real 2780×1264, rotation=1`），或主屏共享模式中 YouTube 点击「进入全屏模式」进入横屏（`real 2780×1264, rotation=1`）时：
     - `observe(image=true)`：返回 `status=partial, missing=image`，报错 `image_capture_failed ("截图与目标屏幕不匹配")`，同时节点树根容器被硬裁为 `n1 root 0,0,1264,2780`，全屏播放器节点中心被裁成 `632,632`（`x ≥ 1264` 的右半屏 UI 全部丢失）；
     - `snap`：直接返回 `503 image_capture_failed ("截图与目标屏幕不匹配")`；
     - `act(tap {x:1390, y:632})`：返回 `422 invalid_coordinates ("坐标超出目标屏幕")`，横屏右半边不可达；
     - `act(double_tap {x:600, y:600})`：即使点击左半屏，也返回 `409 stale_screen ("目标屏幕身份或几何已变化，本次未派发")`。
3. **预览画布与视觉快轨未适配旋转**：
   - SurfaceFlinger 的 `CompositionEngine` 实测显示：虚拟屏旋转为 `ROTATION_90` 后，`layerStackSpace` 与 `screencap -d <sfid>` 均为 `2780×1264`，但底层消费 `RenderSurface`（`SurfaceTexture`）尺寸仍固定为 `1264×2780`，由 SurfaceFlinger 施加 `transform (ROT_90)` 写入。因此悬浮小窗若不按旋转调整窗口比例与纹理旋转，会保持竖长条且画面横躺；`VisualGlSampler` 与桥门禁在 `rotation != 0` 时直接拒收，迫使横屏下所有动作视觉比较退化为全量 `screencap`。

### 1.2 证据链

按独立通路分别取证（均基于基线提交 `a9a0d5f30e381517bc631d8ad6d6d417714294f3`）：

1. **通路 A：虚拟屏建屏未配置旋转策略，系统默认 `mFixedToUserRotation=true`**
   - [DisplayHelperCore.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/DisplayHelperCore.java#L43) 与 [DisplayHelperCore.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/DisplayHelperCore.java#L384-L401)：`createDisplay` 以 `DISPLAY_FLAGS = 1 | 8 | (1 << 8) | (1 << 10)` 创建虚拟屏，随后仅调用 `applyImePolicy(id, imeMode)`，未通过 `IWindowManager` 设置单屏 `setFixedToUserRotation` 或 `freezeDisplayRotation`。
   - 实机验证（OnePlus `PKR110`，Android 16）：默认创建的虚拟屏 `mFixedToUserRotation=true`；仅对该虚拟屏设置 `fixed-to-user-rotation=disabled` + `user-rotation=lock 0` 后，哔哩哔哩点击「展开全屏」立即进入 `real 2780×1264, rotation=1`，按 `BACK` 自动恢复 `1264×2780, rotation=0`，且 `display 0` 的 `DisplayRotation` 状态全程零干扰。

2. **通路 B：Go 引擎冻结 `session.Display` 且节点解析以旧尺寸裁剪**
   - [control.go](../../../../internal/engine/control.go#L112-L120)：`SyncApp` 仅在 `e.session.State == SessionStarting` 时将 `*e.app.Display` 写入 `e.session.Display`；进入 `SessionActive` 后，无论是虚拟屏 `req.Display` 还是主屏 `req.PrimaryDisplay`（尽管 [ControlService.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L1279-L1292) 的 `primaryDisplay()` 已通过 `getRealMetrics` 与 `getRotation()` 持续上报最新旋转后宽高），引擎均不再更新 `e.session.Display`。
   - [device.go](../../../../internal/android/device.go#L639-L674) 与 [hierarchy.go](../../../../internal/android/hierarchy.go#L135-L185)：`parseHierarchyFrame` 虽在 `#L153-L154` 就从 `<hierarchy>` 根属性解析出包含真实 `display-width` / `display-height` / `display-rotation` 的 `frame.evidence`，但 `#L147-L150` 的 `builder.bounds` 与 `device.go#L651,L656,L674` 的空根/多窗连接/输出 `capture.Display` 全部使用了调用方传入的旧 `display.Width, display.Height`。
   - [capture.go](../../../../internal/engine/capture.go#L1197)：`captureValidated` 强行执行 `cap.Display = session.Display`，把采集层读到的任何几何信息彻底覆盖回旧值；`publishTreeAttempt`（[capture.go](../../../../internal/engine/capture.go#L665)）将旧 `e.session.Display` 写入 `obs.Screen`，且基线池（[capture.go](../../../../internal/engine/capture.go#L469-L497)）未检查 `baseline` 与当前帧的几何一致性。
   - [capture.go](../../../../internal/engine/capture.go#L272-L284)、[wait_for.go](../../../../internal/engine/wait_for.go#L536) 与 [wait_for.go](../../../../internal/engine/wait_for.go#L554)：`captureAndPublishWithSettle` 在 `captureTree` 之前就用旧 `session.Display` 启动后台 `e.imaging.Encode`，`wait_for` 在无树只读图与常规附图路径也均对旧 `session.Display` 调用 `encodeImage`；而 [imaging.go](../../../../internal/imaging/imaging.go#L128-L130) 严格比对 `decoded.width == display.Width && decoded.height == display.Height`，导致返回 `ErrGeometry` → `image_capture_failed`。
   - [gesture.go](../../../../internal/engine/gesture.go#L140-L145) 与 [gesture.go](../../../../internal/engine/gesture.go#L218-L237)：`gestureDisplayFact` 比对帧内 `DisplayEvidence` 与 `obs.Screen`，因 `obs.Screen` 被冻结在竖屏而恒报 `409 stale_screen`。
   - [act.go](../../../../internal/engine/act.go#L699-L734) 与 [text_submit.go](../../../../internal/engine/text_submit.go#L624-L641)：`captureForActRevalidation` 取得重验帧后，普通 `tap`/`long_press`/`text`/`scroll`/`swipe` 重验未统一拦截跨帧屏幕旋转；`textSubmitCaptureTrusted` 与 `textSubmitDisplayCurrent` 仅比较 `Width/Height`，未检查 `Rotation` 与 `!DisplayEvidence.Conflict`（漏掉 `0↔2`/`1↔3` 翻转）。
   - [dumpsys.go](../../../../internal/android/dumpsys.go#L38) 与 [device.go](../../../../internal/android/device.go#L534-L550)：`rotationPattern` 写成 `\brotation (\d+), state ON,`，与真实 Android 14–16 `DisplayInfo`（`rotation 1,` 后接其他字段再出现 `state ON,`）不匹配，且 `parseDisplayInfoFields` 无 `hasRotation bool` 返回值，解析失败时会静默输出零值 `rotation = 0`。
   - [snap.go](../../../../internal/engine/snap.go#L115-L236)、[watch.go](../../../../internal/engine/watch.go#L71-L188)、[act_watch.go](../../../../internal/engine/act_watch.go#L97-L233)、[app.go](../../../../internal/engine/app.go#L504) 与 [query_commit.go](../../../../internal/engine/query_commit.go#L29)：只读 FIFO 等待与 `app.list` 复用含宽高/旋转的 `sameImageDisplay`，且 `snap`/`watch` 未利用 `ProbeDisplay` 实况对齐捕获前几何。

3. **通路 C：控制 App 虚拟屏描述符、预览画布与 GL 视觉快轨均硬编码 `rotation == 0`**
   - [VirtualDisplayHost.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L345-L358)：Shizuku 模式下 `descriptor()` 仅读取 `visible.getRotation()`，宽高却写死为创建时的 `candidate.width, candidate.height`，未随旋转返回逻辑宽高，且未在 `finishCreate` / `onDisplayChanged` 时通知渲染器更新旋转角。
   - [VirtualDisplayRenderer.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayRenderer.java#L380-L404) 与 [VirtualDisplayRenderer.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayRenderer.java#L426-L470)：`sample` 硬编码 `current.width != request.size.width || current.height != request.size.height || request.rotation != 0` 且以自然尺寸构造 `Size`；`drawLatestFrame` 仅按 `(generation, frame)` 去重（`0↔2`/`1↔3` 静态旋转不会触发重绘）；`drawQuad` 未按 `SINK_PIP` 与 `SINK_ACTIVITY` 槽位区分旋转补偿。
   - [VisualSample.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VisualSample.java#L110)、[ShizukuBridgeRules.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ShizukuBridgeRules.java#L168-L169)、[visual.go](../../../../internal/device/visual.go#L26-L27) 以及 [visual_diff.go](../../../../internal/imaging/visual_diff.go#L48-L57)：四处均显式限制 `renderer` 轨仅允许 `rotation == 0`。
   - [RootDisplayProtocol.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayProtocol.java#L1-L27) 与 [RootDisplayConnection.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayConnection.java#L290-L321)：`DisplayHelperCore` 运行在独立 helper 进程，不直接写 App 私有 `DiagnosticLog`，现行 `CREATE_RESULT` 仅回传 `imePolicy`，缺少回传旋转策略结果的字段。
   - [PreviewLogic.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/PreviewLogic.java#L117-L132)：`computeWindowSize` 仅按固定下限 `MIN_WIDTH_DP = 96` 与 `MIN_CANVAS_HEIGHT_DP = 64` 钳位；在横屏宽长比（如 `2780/1264 ≈ 2.2`）下，小档位 `116dp` 算出高度 `53dp` 被钳到 `64dp`，导致 `116×64dp`（`1.81:1`）横向压扁变形。
   - [VirtualDisplayPreviewOverlay.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewOverlay.java#L132-L135)：`geometryChanged` 未检查 `this.display.rotation != display.rotation`（对 0↔2 或 1↔3 的 180° 翻转会漏刷新）。
   - [VirtualDisplayPreviewActivity.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewActivity.java#L191-L204)：`fitCanvas` 直接使用 `display.width / display.height`，当 `display` 上报横屏逻辑宽高 `2780×1264` 时，会把全屏预览页中间画布压扁为横条，不符合已确认的“保持原竖长画布框（理解 2）”交互。

### 1.3 为什么直觉会出错

1. **“旋转时通过 `IDisplayManager.resizeVirtualDisplay(H, W, dpi)` 直接交换虚拟屏物理宽高，让 `rotation` 永远保持 `0`”行不通**：
   - 本期是**被动跟随 App 请求**，并非主动切方向；在 `mFixedToUserRotation=true` 下系统本来就不会发出旋转事件，而解锁后 Android 原生就是保持 `RenderSurface` 为 `W×H`、在 `mOverrideDisplayInfo` 中将 `rotation` 置为 `1/3` 且逻辑宽高变为 `H×W`。反过来若强行调用 `resizeVirtualDisplay` 改虚拟屏自然宽高，会额外触发全屏级 `CONFIG_SCREEN_SIZE` 重配置震荡，还需重建/重配 `SurfaceTexture` 缓冲区并改变 `mBaseDisplayInfo`，对 `claim`/`handoff` 埋下与主屏自然尺寸不一致的隐患。
2. **“只靠 `/v1/control/sync` 心跳更新 `session.Display` 就够了”行不通**：
   - 控制心跳是周期性异步往返。当 Agent 点击「展开全屏」后立刻进入同一轮 `act` 后观察，此时心跳大概率尚未抵达引擎；若后观察不以本帧自带的 `DisplayEvidence` 为权威，就会在同一轮直接报 `image_capture_failed` 或产出被旧竖屏尺寸裁坏的树，迫使 Agent 多走一次 `observe`。
3. **“把全屏预览页画布和悬浮小窗共用同一套渲染旋转与比例计算”行不通**：
   - 悬浮小窗需要窗口横过来、画面正向水平显示；独立全屏预览页需要页面与画布框都保持原竖长形状、横屏视频 90° 填满整块大框以便横握观看。两者在 `VirtualDisplayRenderer`（是否对 `90/270` 施加逆向旋转）与布局尺寸（逻辑宽高 vs 自然宽高）上语义不同，必须按槽位（`SINK_PIP` / `SINK_ACTIVITY`）显式区分。
4. **“关闭虚拟屏横屏任务后空屏自动恢复竖屏”并不成立**：
   - 实机已证：虚拟屏无桌面 Launcher，`am stack remove` 移除全屏 B 站后空屏（`fg=none`）停留在 `2780×1264, rotation=1`，直到下一个竖屏或 `UNSPECIFIED` 应用启动/借入才自动回 `rotation=0`。因此引擎必须按真实帧报告空屏几何，绝不能假设 `fg=none` 必然等于 `rotation=0`。

---

## 2. 目标与非目标

### 目标

1. **虚拟屏被动跟随与主副屏彻底隔离**：在虚拟屏创建时仅对该虚拟屏设置 `fixed-to-user-rotation=disabled` 与 `user-rotation=lock 0`，使 B 站/YouTube 等应用请求全屏横屏时自动旋转至 `rotation=1/3`、退出后自动恢复 `rotation=0`，且主屏与虚拟屏方向互不干扰、物理晃动手机不导致虚拟屏意外翻转。
2. **双模式（`virtual` 与 `primary`）旋转全链路可用**：屏幕处于 `rotation ∈ {0, 1, 2, 3}` 任意方向时，`observe`（含 `image=true`）、`act`（全部动作类型及 `image=true`/`watch`）、`wait_for`、`snap`、`watch`、`app` 后观察均能准确读取旋转后的逻辑宽高、完整节点树、正向截图与安全动作派发。
3. **动作安全门禁不降级**：屏幕在 `O` 捕获之后、动作派发之前发生旋转时，所有依赖坐标/几何的 `act` 均在派发前拒绝并返回 `409 stale_screen`，绝不向错误方向派发触摸。
4. **两类预览体验与用户确认完全一致**：
   - 悬浮小窗（`VirtualDisplayPreviewOverlay`）自适应切换为横向小窗且画面正向，保比例不压扁，恢复竖屏后自动回到原竖屏偏好宽度；
   - 独立全屏预览页（`VirtualDisplayPreviewActivity`）保持页面竖屏与原自然竖长画布框，横屏画面 90° 填满大框，顶栏显示真实逻辑分辨率（如 `2780×1264`）。
5. **GL 视觉快轨支持四向旋转**：`VisualGlSampler`、`VirtualDisplayRenderer.sample`、`VisualSample`、`ShizukuBridgeRules`、`internal/device/visual.go` 与 `internal/imaging/visual_diff.go` 全面支持 `rotation ∈ {0, 1, 2, 3}`，横屏态下继续走低延迟 GL 缩略图快轨，且旋转采样输出与 `screencap` 同方向对齐。

### 非目标

1. 不支持自定义虚拟屏分辨率、宽高比或 DPI（留待路线 B 另案讨论）。
2. 不提供主动切换横竖屏的 MCP 工具、HTTP 参数或控制 App 旋转按钮。
3. 不修改主屏（`display 0`）的任何系统旋转设置或自动旋转开关。
4. 不改变 `/api/*` 公开 JSON 字段名/结构与 14 工具目录 Schema。
5. 不为全屏预览页增加强制横屏（`Activity.setRequestedOrientation`）或输入注入能力。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 什么都不做 | 保持虚拟屏 `mFixedToUserRotation=true` 与引擎冻结 `session.Display` | 零改动 | 虚拟屏视频/游戏无法全屏横屏；主屏共享进入横屏后 `observe(image=true)`/`snap`/`act` 全面报错 |
| R2 仅改虚拟屏 + 引擎心跳同步，横屏视觉快轨回退 `screencap` | 不改 `parseHierarchyFrame` 与 `VisualGlSampler`，仅放宽心跳更新 `session.Display` | 改动较小，但心跳滞后导致点击全屏当轮仍可能报 `image_capture_failed` 或节点裁切；横屏动作视觉比较退化为全量 `screencap` 增加延迟 | 高概率在动作触发旋转的同一轮后观察失败，需要调用方多一轮 `observe` 补救 |
| **R3（选定）帧级 `DisplayEvidence` 权威 + 心跳/`ProbeDisplay` 辅助同步 + 双模式一致 + 双槽预览区分 + `VisualGlSampler` 四向旋转** | 虚拟屏建屏施加单屏 `fixed-to-user-rotation=disabled` + `user-rotation=lock 0`；采集帧内即以 `DisplayEvidence` 确定真实几何并在发布新 `O` 时同步 `session.Display`；心跳与 `ProbeDisplay` 同步空闲/纯读图几何；`SINK_PIP` 正向横向自适应、`SINK_ACTIVITY` 保持竖长满框；`VisualGlSampler` 复合旋转矩阵 | 跨 Go（`device`/`android`/`engine`/`imaging`）与 Java（显示助手、宿主、渲染器、预览、桥校验）协同改动；须严格实测验证 OpenGL UV 旋转手性 | 若 OpenGL 旋转矩阵与 SurfaceFlinger 手性反号，会导致小窗/GL 缩略图旋转方向相反（90° 与 270° 互换）——须在单测与真机 `screencap` 像素对照中强校验 |
| R4 同时开放自定义虚拟屏分辨率/比例/DPI（路线 B） | `start` 或控制 App 支持异构规格 + 跨屏交接护栏 | 协议面、UI、跨屏 `claim`/`handoff` 保护与回归矩阵成倍扩大 | 跨屏搬移引发 App Activity 重建与状态丢失风险未先验证基础旋转稳定性就叠加复杂度 |

**选择理由**：R3 是已与用户达成共识的路线（路线 C 第一阶段 = 路线 A + 主屏共享同步受益 + `VisualGlSampler` 同步改造），从根因一次性消除“虚拟屏不能旋”“旋转当轮树裁切/图不匹配”“主屏横屏不可用”和“横屏视觉快轨退化”四类问题；R4 仅在本期实机体验稳定、且出现明确的宽屏/高密度强需求时再另案启动。

---

## 4. 判据

### 4.1 帧几何权威判据（`resolveCaptureDisplay`）

给定请求绑定的会话显示 `expected`（`ID`, `Generation`, `SFID`, `Density`）与同帧采集到的 `evidence = cap.DisplayEvidence`：

1. **冲突拒绝**：若 `evidence.Conflict == true`，判定为采集中发生旋转或显示抖动，返回 `409 stale_screen`。
2. **身份核验**：若 `evidence.Before.Present && evidence.After.Present`：
   - 必须满足 `evidence.Before.SameAs(evidence.After)`（否则返回 `409 stale_screen`）；
   - 必须满足 `fact.LogicalID == expected.ID`、`fact.Width > 0`、`fact.Height > 0`、`fact.Rotation ∈ [0, 3]`；
   - 若 `expected.ID > 0`（虚拟屏），必须满足 `fact.Name == "MobileUseAgent-" + expected.Generation`；
   - 全部满足则产出本帧权威几何：`resolved = expected` 覆写 `Width = fact.Width, Height = fact.Height, Rotation = fact.Rotation`（保留 `ID, SFID, Density, Generation`）。
3. **无证据兼容（仅限单测/旧夹具）**：若 `evidence.Before` 与 `evidence.After` 均 `!Present` 且 `!evidence.Conflict`（如不带 `<hierarchy display-before=...>` 的单元测试 XML 夹具），回退使用 `expected`；若仅一侧缺失而另一侧存在（半残读数），回退使用 `expected`（手势门禁 `gestureDisplayFact` 仍按既有更严格要求在缺失双读数时拒绝 `503 display_unavailable`）。

### 4.2 动作派发前几何不变判据

在所有依赖坐标/布局的 `act`（`tap`, `long_press`, `text`, `scroll`, `swipe`, `double_tap`, `pinch`）认领后重验阶段：
- 必须满足 `sameScreenGeometry(freshCap.Display, obs.Screen)`（即 `Width`, `Height`, `Rotation` 完全相等），且 `freshCap.DisplayEvidence.Conflict == false`；
- 任一不满足即**未派发**，保持标准不可交付 `409 stale_screen`（`outcome=not_executed`、`recovery(entry=observe, ref=P, input=retired)`，与既有 [delivery.go](../../../../internal/engine/delivery.go#L79-L85) / [recovery.go](../../../../internal/engine/recovery.go#L98-L105) 契约完全一致），调用方调 `observe` 即可立即取得新方向 `full` 观察 `O`；
- 保留 `revalidateGestureTarget`（[gesture.go](../../../../internal/engine/gesture.go#L575-L577)）对“缺失 `DisplayEvidence` 返回 `503 display_unavailable`”的既有手势语义；
- `text` 聚焦/写后验证/提交链路中的二次 `Capture` 检查（`textSubmitCaptureTrusted` / `textSubmitDisplayCurrent`）同步核验 `sameScreenGeometry`（含 `Rotation`）与 `!DisplayEvidence.Conflict`；
- `act(key)` 不依赖屏幕坐标，维持现有轻重验（`ProbeDisplay` + `Foreground`），不因旋转拒绝按键。

### 4.3 基线池与 `visual_change` 跨几何判据

- **基线池（`publishTreeAttempt`）**：仅在 `publishTreeAttempt` 的 `delta` 探测候选过滤（及 `allowedBaseID` 选择）处校验 `sameScreenGeometry(baseline.Screen, tree.capture.Display)`，使屏幕几何改变后的首个发布必为 `full` 树；**不在 `baselineEligibleLocked` 中因旋转主动裁剪备份池内的原方向基线**，以便退出全屏回竖屏后仍可复用既有竖屏历史基线；`confirmBaselineLocked` 写入 `baselineState.Screen = obs.Screen`。
- **`visual_change`**：沿用既有 `sameScreenGeometry(previousObs.Screen, tree.capture.Display)` 门禁（[capture.go](../../../../internal/engine/capture.go#L459)）；导致旋转的动作天然省略 `visual_change`。同方向（含同为横屏 `rotation=1/3` 或倒置 `rotation=2`）的动作正常执行 GL 快轨采样并比较。

### 4.4 `VisualGlSampler`、桥门禁与 Go `VisualRequest` 判据

- `internal/device/visual.go`（`VisualRequest.Valid()`）、`internal/imaging/visual_diff.go`（`ValidVisual`）、`ShizukuBridgeRules.java`、`VisualSample.java` 与 `VirtualDisplayRenderer.sample` 五处统一放宽 `renderer` 轨为 `rotation ∈ {0, 1, 2, 3}`；
- 仅当 `displayId > 0`（虚拟屏）、`generation` 匹配当前活动代次、`rotation ∈ {0, 1, 2, 3}` 且请求逻辑尺寸 `(request.size.width, request.size.height)` 满足：
  - `rotation ∈ {0, 2}`：`request.size.width == current.width && request.size.height == current.height`
  - `rotation ∈ {1, 3}`：`request.size.width == current.height && request.size.height == current.width`
  时，允许走 `renderer` GL 快轨；读取前后各核验一次 `DisplaySource.measure`（ID、逻辑宽、逻辑高、旋转角四项完全匹配），任一不符即丢弃并按规则回退或判失效。

### 4.5 虚拟屏旋转策略与跨进程诊断判据（仅单屏、可降级）

- 仅对 `DisplayHelperCore.createDisplay` 刚刚创建的 `ownedDisplayId > 0` 生效，绝不对 `displayId == 0` 调用；
- 依次尝试 `IWindowManager.setFixedToUserRotation(id, 1 /* DISABLED */)` 与 `IWindowManager.freezeDisplayRotation(id, 0 /* ROTATION_0 */, "MobileUseVirtualDisplay")`（反射找不到三参重载时回退两参 `(int, int)`）；
- 策略执行结果作为受控整数枚举（`ROTATION_POLICY_APPLIED` / `ROTATION_POLICY_DEGRADED`）随 `RootDisplayProtocol.CREATE_RESULT` 尾部传回 `RootDisplayConnection`，由 `VirtualDisplayHost.finishCreate` 在 `DISPLAY_CREATED` 旁写入独立 `DiagnosticLog` 事件（不覆盖 `DISPLAY_CREATED` 既有的 `imeOutcome()` 字段），不阻断虚拟屏创建。

### 4.6 预览画布比例与渲染判据

- **独立全屏预览页（`SINK_ACTIVITY` — 理解 2）**：
  - `fitCanvas` 使用 `display.naturalWidth` 与 `display.naturalHeight` 计算画布框尺寸，使画布框恒维持自然竖长比例；
  - `drawQuad` 对 `SINK_ACTIVITY`：在 `rotation ∈ {0, 1, 3}` 时施加 `0°` 附加旋转（`ROTATION_0` 正向竖屏；`ROTATION_90`/`270` 保持 SurfaceFlinger 满幅横躺 90° 填满大竖框），在 `rotation == 2`（倒置竖屏）时施加 `180°` 旋转保持正向竖看；
  - 顶栏规格文案显示实时逻辑尺寸 `display.width × display.height`。
- **悬浮小窗（`SINK_PIP`）**：
  - 窗口尺寸按实时逻辑 `display.width × display.height` 计算；当 `displayW > displayH` 时最小宽度下限提升为 `min(maxW, max(MIN_WIDTH_DP, ceil(MIN_CANVAS_HEIGHT_DP * aspect)))`，保证小窗绝不因 `MIN_CANVAS_HEIGHT_DP = 64` 钳位产生比例畸变；
  - 仅用户主动拖动缩放柄或双击换档时写入 `PreviewPreference`；被动切横屏导致的临时钳位不覆盖用户保存的竖屏偏好宽度，切回竖屏自动复原；
  - `drawQuad` 对 `SINK_PIP`：按 `rotation ∈ {0, 1, 2, 3}` 施加完整逆向旋转，使画面在横向/竖向小窗内始终正向显示。

---

## 5. 算法

### 5.1 采集、单次编码与提交更新流程

```text
captureAndPublishWithSettle(work, session, forceFull, wantImage, phase, prevObs):
  1. probe = ProbeDisplay(displayTarget(session.Display))
     if !probe.Exists -> return display_unavailable
  2. effectiveDisplay = session.Display
     if probe.HasGeometry:
       effectiveDisplay.{Width, Height, Rotation} = probe.{Width, Height, Rotation}
  3. if policy.Enabled (e.g. act):
       run, coreErr = settleCapture(...)  // 每帧经 parseHierarchyFrame 用自身 DisplayEvidence 裁剪
       if run != nil && run.frame != nil:
         effectiveDisplay = run.frame.capture.Display
  4. encodedDisplay = effectiveDisplay
     if wantImage:
       attempt = readImage(probe.SFID)
       if attempt.read:
         // 使用当前已知最佳几何乐观启动后台编码；单独保留 rawErr（如 imaging.ErrGeometry）
         encodeCh = go Encode(attempt.source, encodedDisplay)
         // verifyImageTarget 仍仅核验显示存在且 SFID 未变，不因旋转误报 503 display_unavailable
         verifyImageTarget(probe.SFID)
  5. tree, coreErr = captureSettledTree(...) or captureTree(...)
     // captureTree 内部:
     //   parseHierarchyFrame 先 parseFrameMetadata 得到 DisplayEvidence
     //   若 DisplayEvidence 确认无冲突，则以 confirmed.{Width,Height} 作为 builder.bounds 与 root 尺寸
     //   captureValidated 核验 DisplayEvidence（冲突报 409 stale_screen），保留确认几何到 cap.Display
  6. awaitImageEncode(encodeCh, attempt)
     if tree == nil:
       // 若树失败但已有成功编码的只读附图，screen 使用 encodedDisplay（而非旧 session.Display）
     else if wantImage && attempt.read:
       // 情况 6a：图拍于旋转后（新尺寸）、乐观编码用了旧几何 -> ErrGeometry
       if errors.Is(attempt.rawErr, imaging.ErrGeometry) &&
          !sameScreenGeometry(encodedDisplay, tree.capture.Display):
         attempt.err, attempt.rawErr = nil, nil
         encodeImageForDisplay(attempt, tree.capture.Display)
       // 情况 6b：图拍于旋转前（旧尺寸编码成功）、树拍于旋转后（新几何）-> 严禁错向混装
       else if attempt.meta != nil &&
          !sameScreenGeometry(encodedDisplay, tree.capture.Display):
         attempt.meta, attempt.data = nil, nil
         attempt.err = protocol.NewError(503, protocol.CodeImageCapture, "截图与目标屏幕不匹配")
  7. publishTreeAttempt:
     - baseline 探测候选过滤：仅保留 sameScreenGeometry(baseline.Screen, tree.capture.Display)（不裁剪备份池）
     - 加锁最终提交门禁：校验会话活跃、work 授权、Display.ID 与 Display.Generation 一致、CaptureMaxAge
     - 更新 e.session.Display.{Width, Height, Rotation} = tree.capture.Display.{Width, Height, Rotation}
     - 清空 session.pendingAppGeometry（以本帧 DisplayEvidence 为更新权威）
     - obs.Screen = tree.capture.Display
     - 发布 obs
```

时间轴示意（点击「展开全屏」`act(tap, image=true)`）：

```text
t0  act(ref=全屏按钮, image=true) 基于 O1(1264x2780, rot=0)
t1  captureForActRevalidation: 实时屏仍为 1264x2780, rot=0 -> 通过几何门禁 -> 派发 tap
t2  App 请求 SCREEN_ORIENTATION_LANDSCAPE -> Android 切至 2780x1264, rot=1
t3  settleCapture: 读到稳定帧 run.frame.capture.Display=(2780x1264, rot=1) -> effectiveDisplay 更新
t4  readImage(SFID) -> 得 2780x1264 原图 -> 后台 Encode(2780x1264) 一次成功
t5  publishTreeAttempt: 与 O1 几何不同 -> 跳过 delta 与 visual_change -> 发布 full O2(2780x1264, rot=1)
    同步 e.session.Display = 2780x1264, rot=1
```

### 5.2 `snap`、`watch`、`act(watch)` 与心跳防回卷的状态机

1. **心跳防回卷与只读 FIFO 身份解耦**：
   - 拆分 `sameDisplayIdentity(a, b)`（仅比较 `ID` 与 `Generation`）与 `sameImageDisplay(a, b)`（含 `Width/Height/Rotation`）。
   - `app.list` 出队重验与提交门禁（`app.go:504`、`query_commit.go:29`）以及 `snap`/`watch` 的 FIFO 排队等待回调（`snap.go:126`）改为校验 `sameDisplayIdentity`；`snap`/`watch` 实际出队进入工作位时按最新 `current.session.Display` 初始化 `work.Display`。
   - `SyncApp` 在 `SessionActive` 期间记录上一拍 App 自身上报几何 `session.lastAppGeometry`：仅当本拍上报几何与 `lastAppGeometry` 发生真实变化时写入 `session.pendingAppGeometry`；若此时 `e.work == nil` 立即同步到 `e.session.Display` 并清空暂存，否则等 `releaseWork` 时同步（若期间 `publishTreeAttempt` 已提交更新帧，则以帧权威为准直接清空暂存）。由此杜绝在途旧心跳回卷新鲜帧权威，也不打断进行中的 `readVisual` / `textSubmit` / `snap` / `watch` / `act_watch`。

2. **`snap` 与 `watch` 的捕获前对齐与中段旋转拦截**：

```text
runSnap / runWatch:
  1. probe = ProbeDisplay(displayTarget(work.Display))
     if !probe.Exists || probe.SFID == 0 -> return 503 display_unavailable
  2. if probe.HasGeometry && !sameScreenGeometry(work.Display, probe):
       // 捕获尚未开始且心跳尚未追上已完成的旋转：在锁内校验同会话/同代次后同步刷新
       lock:
         if session valid && same ID/Generation && work still authorized:
           e.session.Display.{Width, Height, Rotation} = probe.{Width, Height, Rotation}
           e.session.pendingAppGeometry = nil
           work.Display.{Width, Height, Rotation} = probe.{Width, Height, Rotation}
  3. 执行单帧捕获（snap）或连拍（watch），按 work.Display 编码/拼图；
     runSnap 若遇 imaging.ErrGeometry 显式映射为 409 stale_screen（与 watch.go:159 一致）
  4. probeAfter = verifyImageTargetWithGeometry(target, probe.SFID, work.Display):
     - 显示不存在或 SFID 变化 -> return 503 display_unavailable
     - probeAfter.HasGeometry 且 !sameScreenGeometry(work.Display, probeAfter) -> return 409 stale_screen
  5. commitSnap / commitWatch 维持 sameImageDisplay(e.session.Display, work.Display) 门禁（不符报 409 stale_screen）
```

3. **`act(watch)`（`runActWatchBurst`）**：
   - 第 0 帧前经 `ProbeDisplay` 取得 `burstDisplay = session.Display`（若 `probe.HasGeometry` 则以实况对齐 `burstDisplay`，同步用于 `PlanContactSheet` 与 `burst.meta.Screen`，且若此时 `burstDisplay` 与 `session.Display` 不同则同步局部对比基准，不再因动作刚触发旋转而立刻自我判失败）；
   - 连拍循环中若屏幕继续旋转，单帧 `DecodeCell` 返回 `imaging.ErrGeometry` 或末次 `verifyImageTargetWithGeometry` 检测到几何变化，连拍按 `409 stale_screen` 失败，**绝不影响**主动作 `outcome=executed` 及随后的新方向后观察树发布。

- **撤销/超时/失败处理**：任意阶段 STOP、上下文取消或期限耗尽均立即中止并返回原定撤销/超时语义，不提交迟到候选、不修改 `e.session.Display`。

### 5.3 OpenGL 纹理旋转变换算法（`VirtualDisplayRenderer` 与 `VisualGlSampler` 共用）

`SurfaceTexture.getTransformMatrix(stMatrix)` 产出将标准 OpenGL 纹理坐标 $u \in [0,1]^2$（左下为原点）映射到缓冲区采样坐标的 $4\times 4$ 矩阵 $M_{\text{ST}}$。对需要正向显示/采样的显示旋转角 $r \in \{0, 1, 2, 3\}$（分别对应 `Surface.ROTATION_0 / 90 / 180 / 270`），定义围绕纹理中心 $(0.5, 0.5)$ 的纯 2D 旋转矩阵 $M_{\text{rot}}(r)$，并在着色器前右乘复合为 $M_{\text{final}} = M_{\text{ST}} \cdot M_{\text{rot}}(r)$：

- `r = 0`（0°）：$(u, v) \mapsto (u, v)$
- `r = 1`（`ROTATION_90`）：需将 SurfaceFlinger 施加的 `ROT_90` 逆转回正向逻辑坐标（$(u, v) \mapsto (v, 1-u)$ 或 $(1-v, u)$，精确手性由单测与真机 `screencap` 对照锁定，并在 `DisplayRotationMatrix` 静态纯工具类集中封装，渲染器与 `VisualGlSampler` 唯一共用）
- `r = 2`（`ROTATION_180`）：$(u, v) \mapsto (1-u, 1-v)$
- `r = 3`（`ROTATION_270`）：与 `r = 1` 互逆

规则：
- `SINK_PIP` 与 `VisualGlSampler`：传入 `effectiveRot = rotation`；
- `SINK_ACTIVITY`（理解 2）：`rotation == 2` 时传入 `effectiveRot = 2`，`rotation ∈ {0, 1, 3}` 时传入 `effectiveRot = 0`（不旋转，横屏内容保持 90° 横躺铺满原竖长画布）。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/device/types.go` | `DisplayState` 增加可选几何字段 `Width`, `Height`, `Rotation`, `HasGeometry bool`（仅在显式解析到合法宽高与旋转角时为 `true`） |
| `internal/device/visual.go` | `VisualRequest.Valid()` 移除 `VisualRenderer` 分支的 `d.Rotation == 0` 限制（复用第 20 行既有 `0 <= d.Rotation <= 3` 边界） |
| `internal/android/dumpsys.go` | 修正 `rotationPattern` 为 `\brotation ([0-3])\b`，与 `state ON` 解耦，兼容真实 Android 14–16 `DisplayInfo`（`rotation <r>,` 后紧跟 `renderFrameRate` 等字段） |
| `internal/android/device.go` | `parseDisplayInfoFields` 返回显式 `hasRotation bool`；`ProbeDisplay`（主屏与虚拟屏共用已执行的 `dumpsys display`，虚拟屏同时校验 `displayId <N>,` 与 `MobileUseAgent-<gen>` 归属）解析 `mOverrideDisplayInfo`/`mBaseDisplayInfo` 填充 `DisplayState.{Width, Height, Rotation, HasGeometry}`；`capture` 优先采用 `parseHierarchyFrame` 确认的 `DisplayEvidence` 几何构造空根、多窗连接与 `capture.Display` |
| `internal/android/hierarchy.go` | `parseHierarchyFrame` 先执行 `parseFrameMetadata(root)`；当 `DisplayEvidence` 无冲突且双读一致匹配 `targetDisplay` 时，以 `confirmed.Width, confirmed.Height` 初始化 `builder.bounds`，避免以旧竖屏尺寸裁切横屏节点 |
| `internal/engine/capture.go` | `baselineState` 增加 `Screen device.Display` 并在 `confirmBaselineLocked` 写入；`captureValidated` 校验 `DisplayEvidence`（冲突或身份不符报 `409 stale_screen`），保留确认几何而非覆盖为旧 `session.Display`；`captureAndPublishWithSettle` 记录 `encodedDisplay` 与 `attempt.rawErr`，补齐 `ErrGeometry` 重试编码（清空 `attempt.err` 后单次编码）与“先旧图后新树”反方向丢弃（转 `partial`），并在 `tree == nil` 只读图使用 `encodedDisplay`；保持 `verifyImageTarget` 仅校验 `Exists && SFID`，新增 `verifyImageTargetWithGeometry` 供读图工具区分 `503` 与 `409 stale_screen`；`publishTreeAttempt` 仅在 delta 探测候选处过滤跨几何基线（不裁剪备份池），提交时同步 `e.session.Display`、清空 `pendingAppGeometry` 并以 `tree.capture.Display` 写入 `obs.Screen` |
| `internal/engine/control.go`、`engine.go` | `sessionState` 增加 `lastAppGeometry` 与 `pendingAppGeometry`；`SyncApp` 在 `SessionActive` 期间防回卷更新并在 `e.work == nil` 或 `releaseWork` 时同步 `e.session.Display.{Width, Height, Rotation}`（覆盖 `virtual` 的 `req.Display` 与 `primary` 的 `req.PrimaryDisplay`） |
| `internal/engine/act.go` | 在 `captureForActRevalidation` 统一出口对全部 7 类几何动作（`tap`、`long_press`、`text`、`scroll`、`swipe`、`double_tap`、`pinch`）核验 `sameScreenGeometry(freshCap.Display, obs.Screen)` 与 `!freshCap.DisplayEvidence.Conflict`，不符即拒为标准不可交付 `409 stale_screen`（并保留 `revalidateGestureTarget` 对缺失 `DisplayEvidence` 报 `503 display_unavailable` 的既有语义） |
| `internal/engine/text_submit.go` | `textSubmitCaptureTrusted` 与 `textSubmitDisplayCurrent` 升级为校验 `sameScreenGeometry`（含 `Rotation`），前者同时校验 `!capture.DisplayEvidence.Conflict` |
| `internal/engine/app.go`、`query_commit.go` | 拆分 `sameDisplayIdentity`（仅 `ID` + `Generation`）与 `sameImageDisplay`；`app.list` 出队重验与提交门禁改用 `sameDisplayIdentity` |
| `internal/engine/wait_for.go` | `completeWaitCapture` 在无树只读图（`#L536`）与常规附图（`#L554`）路径分别使用有效显示几何 / `tree.capture.Display` 编码并生成 `screen` |
| `internal/engine/snap.go`、`watch.go`、`act_watch.go` | `admitImageRead` FIFO 等待期改用 `sameDisplayIdentity`，出队时按最新 `session.Display` 绑定 `work.Display`；`runSnap`/`runWatch`/`runActWatchBurst` 捕获前根据 `ProbeDisplay` 实况对齐未落盘心跳的新几何；`runSnap` 将 `imaging.ErrGeometry` 映为 `409 stale_screen`；末次校验调用 `verifyImageTargetWithGeometry` 严格区分 `503` 与 `409 stale_screen` |
| `internal/imaging/visual_diff.go` | `ValidVisual` 移除 `renderer` 轨与 `NoFrame` 的 `s.Display.Rotation == 0` 限制，放宽为 `Rotation >= 0 && Rotation <= 3` |
| `android-control/.../DisplayHelperCore.java` | `createDisplay` 在 `applyImePolicy` 后增加单屏 `applyRotationPolicy(id)`（反射调用 `IWindowManager.setFixedToUserRotation(id, 1)` 与 `freezeDisplayRotation(id, 0, caller)`，三参不可用时回退两参，失败安全降级，绝不触碰 `display 0`），并将结果枚举随 `CREATE_RESULT` 回传 |
| `android-control/.../RootDisplayProtocol.java`、`RootDisplayConnection.java`、`DiagnosticLog.java` | `RootDisplayProtocol` 新增 `ROTATION_POLICY_APPLIED` / `ROTATION_POLICY_DEGRADED`；`RootDisplayConnection` 扩展 `CREATE_RESULT` 尾部读取并暴露 `rotationOutcome()`；`DiagnosticLog` 新增 `DISPLAY_ROTATION_POLICY("display.rotation_policy")` 受控事件 |
| `android-control/.../VirtualDisplayHost.java` | `Descriptor` 增加进程内只读字段 `naturalWidth`/`naturalHeight`（保留原 6 参构造器委托兼容 `primaryDisplay()` 与单测，不写入 `toJson()`）；`descriptor()` 在 Shizuku 模式下通过 `Display.getRealMetrics`（回退按 `rotation` 交换 `candidate.width/height`）上报逻辑宽高；`finishCreate` 写入 `DISPLAY_ROTATION_POLICY` 并与 `onDisplayChanged` 同步更新渲染器当前代次 `rotation` |
| `android-control/.../VirtualDisplayRenderer.java` | `Generation` 记录 `volatile int rotation` 并提供 `setGenerationRotation`；`Sink` 记录 `lastDrawnRotation` 避免 `0↔2`/`1↔3` 静态旋转早退；抽取纯工具 `DisplayRotationMatrix`；`drawQuad` 传入槽位标识区分 `SINK_PIP`（全四向正向）与 `SINK_ACTIVITY`（0/90/270 原缓冲、180 摆正）；`sample` 放开 `rotation ∈ {0..3}`、以 `request.size`（旋转后逻辑宽高）和复合旋转矩阵调用 `thumbnails.read` |
| `android-control/.../VisualGlSampler.java` | 接收已复合旋转矩阵的 `transform` 与逻辑目标尺寸 `Size(rotW, rotH, max)`，保持分级降采样与四向旋转一致 |
| `android-control/.../VisualSample.java`、`ShizukuBridgeRules.java` | 移除 `renderer` 轨的 `rotation == 0` 门禁，允许 `rotation ∈ {0..3}` |
| `android-control/.../PreviewLogic.java` | `computeWindowSize` 在 `displayW > displayH` 时按 `MIN_CANVAS_HEIGHT_DP * aspect` 保护最小宽度下限，避免横屏小窗压扁变形 |
| `android-control/.../VirtualDisplayPreviewOverlay.java` | `geometryChanged` 增加 `this.display.rotation != display.rotation` 检查；被动旋转触发的尺寸重算不写入 `PreviewPreference` |
| `android-control/.../VirtualDisplayPreviewActivity.java` | `fitCanvas` 使用 `display.naturalWidth / naturalHeight` 保持原竖长画布框（理解 2）；顶栏继续展示实时逻辑 `display.width × display.height` |
| `release/versions.json` 及生成文件 | 递增 `release_version`（`0.84.0` → `0.85.0`）、`contract_version`（`60` → `61`）、`android_version_code`（`89` → `90`），运行 `scripts/generate-version.ps1` 同步常量 |
| `docs/`（9 份文件） | 同步更新功能与契约描述及版本号/契约号（详见 §6.5） |

### 6.2 配置与取值

- 不新增用户可配项或请求参数。
- 固定系统常量：
  - `FIXED_TO_USER_ROTATION_DISABLED = 1`（Android `IWindowManager` 固定枚举）；
  - `Surface.ROTATION_0 = 0`（虚拟屏锁定基准用户方向，防止传感器误翻）；
  - 预览小窗 `MIN_WIDTH_DP = 96`、`MAX_WIDTH_DP = 280`、`MIN_CANVAS_HEIGHT_DP = 64` 维持不变，仅在 `displayW > displayH` 时把实际生效最小宽抬升至 `min(maxW, max(MIN_WIDTH_DP, ceil(MIN_CANVAS_HEIGHT_DP * aspect)))`。

### 6.3 日志与可观测性

- 严格遵守 `AGENTS.md` #10 日志白名单：不记录窗口标题、节点文本、图像像素或异常字符串。
- Java 侧通过 `RootDisplayProtocol.CREATE_RESULT` 将旋转策略结果枚举回传至 `RootDisplayConnection`，由 `VirtualDisplayHost.finishCreate` 在 `DISPLAY_CREATED` 旁写入独立 `DiagnosticLog.Event.DISPLAY_ROTATION_POLICY` 事件（封闭枚举：`rotation_policy_applied` / `rotation_policy_degraded`，不覆盖 `DISPLAY_CREATED` 的 `imeOutcome()` 字段）。
- Go 侧维持现有 `observation.visual_sample` 与 `control.display_reported` 事件，不新增响应字段。

### 6.4 与既有不变式的关系

| 不变式（`AGENTS.md`） | 影响 |
| --- | --- |
| #1 唯一权威 | 维持。`internal/engine` 仍唯一持有 `session.Display`；控制 App 只上报本地物理事实，不反向改写会话与输入授权 |
| #2 STOP 不等待 | 维持。所有几何更新与重验均检查 `workRevoked`/`ctx.Done()`，STOP 后迟到帧与编码直接丢弃 |
| #3 单向消费 | 维持。`act` 因旋转在重验阶段返回不可交付的 `409 stale_screen` 时已按既定规则消耗 `O`，调用方按 `recovery(entry=observe, ref=P)` 获取新方向观察 |
| #4 提交条件化 | 增强。提交前重验 `ID`、`Generation`、`CaptureMaxAge` 及 `DisplayEvidence` 无冲突，旋转态下不发布脏帧 |
| #5 状态锁短小 | 维持。所有 `ProbeDisplay`、树解析、GL 采样、JPEG 编码与反射调用均在状态锁外执行 |
| #7 三态与省略 | 维持。不改公开树与 `delta.set` 语义；跨几何强制发 `full` 避免错误差分 |
| #8 事实分层 | 维持。`act` 派发成功并导致旋转时 `outcome=executed`，后观察按新几何如实报告 |
| #10 日志白名单 | 维持。仅记录封闭枚举、显示 ID、尺寸与旋转角数值 |
| #13 单一版本源 | 维持。仅修改 `release/versions.json` 并由脚本生成全仓常量 |
| #14 消息边界 | 无影响 |

### 6.5 契约与文档影响

- `/api/*` 请求/响应字段、严格 JSON 接入与 14 工具 MCP Schema **零变化**，工具目录 SHA-256 保持不变；
- `/v1/control/sync` 虚拟屏 `display.width / height` 改为旋转后逻辑宽高，`visual_sample` `renderer` 轨开放 `rotation ∈ {0..3}`，因此递增 `contract_version`（`60` → `61`）与发行版本号；
- 须同步更新并经独立只读文档审计的 `docs/` 文件（共 9 份）：
  - 内容与版本号同步：`docs/architecture.md`（虚拟屏旋转隔离与四向 `VisualGlSampler`）、`docs/interface.md`（`visual_change` 不再限定未旋转虚屏）、`docs/phone-operations.md`（横屏小窗自适应与全屏预览页竖长满框说明）、`docs/control-protocol.md`（`display` 上报旋转逻辑宽高说明与契约号）、`docs/release.md`（版本号与契约号同步）；
  - 版本号/契约号引用同步：`docs/benchmark.md`、`docs/mcp.md`、`docs/quickstart.md`、`docs/runbook.md`（实现前另用 `rg` 复查是否还有其他引用 `0.84.0` 或契约号 `60` 的 `docs/` 文件）。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. 虚拟屏内哔哩哔哩、YouTube、横屏视频/游戏等应用请求全屏横屏时，自动旋转为 `2780×1264`（`rotation=1/3`）且退出后自动回正，同时主屏 `display 0` 与虚拟屏方向完全隔离、互不干扰。
2. 虚拟屏与主屏共享模式处于任意方向（`0/1/2/3`）时，`observe`、`act`、`wait_for`、`snap`、`watch` 均能正常获取完整节点树、正向截图与安全动作派发；点击全屏触发旋转的同一轮后观察即直接收敛到新方向 `full` 树与截图。
3. 虚拟屏横屏状态下悬浮小窗自动变为正向横向小窗且不变形，独立全屏预览页保持大面积竖长框横躺满幅预览，动作视觉比较继续走低延迟 GL 缩略图快轨。
4. `app.claim` / `app.handoff` 跨屏交接保持与主屏一致的基础规格，不引入异构分辨率/DPI 重建风险。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| App 自身未请求横屏（仅依赖重力传感器且未提供全屏按钮）时虚拟屏不会自动横屏 | 本期有意将虚拟屏 `user-rotation` 锁定在 `ROTATION_0` 且不做主动切方向入口，以换取与物理手机姿态和主屏方向的完全隔离 |
| 某些 App 在主屏/虚拟屏旋转时自身内部重建 Activity 或重置播放进度 | 这是 Android 应用自身 `configChanges` 实现决定，属于 App 内部行为而非平台缺陷 |
| 移除虚拟屏最后一个横屏任务后，空屏（`fg=none`）暂时停留在 `rotation=1` | Android 虚拟屏无桌面 Launcher 改写 `mLastOrientation`；打开或借入下一个竖屏/未指定方向 App 后会立即自动恢复 `rotation=0` |
| 部分深度魔改 OEM ROM 若禁止 Shell UID 调用 `IWindowManager.setFixedToUserRotation` 或 `freezeDisplayRotation` | 本方案采用安全降级不阻断建屏；在此类 ROM 上虚拟屏会退回系统默认锁定竖屏（但主屏共享模式横屏链路与引擎几何动态更新仍完全生效） |
| 跨屏交接正在全屏横屏中的任务（`handoff` 一个当前处于 `SCREEN_ORIENTATION_LANDSCAPE` 的任务回竖屏主屏） | 若主屏本身允许该 App 横屏则主屏也会随之横屏，若主屏有其他方向约束仍受 Android 自身配置变更规则制约 |
| 无法使用平板宽屏布局或自定义低分辨率省流量 | 属于二期路线 B，不在本期范围 |

### 7.3 成本

- **建屏阶段**：虚拟屏创建时增加 2 次进程内 Binder 反射调用（`setFixedToUserRotation` + `freezeDisplayRotation`，耗时 < 2ms，零额外进程启动）。
- **常规采集阶段**：零额外设备 I/O（`parseHierarchyFrame` 与 `ProbeDisplay` 均复用既有 XML 与 `dumpsys display` 输出）。
- **旋转当轮 `observe(image=true)`**：仅在先图后树且屏幕恰巧刚旋转、心跳未及的极少数边界帧上，首次编码在几何校验阶段返回 `ErrGeometry`（原生 raw RGBA 帧仅读 16 字节头即微秒级返回，PNG 源解包后亦早于重采样与 JPEG 编码），再用新几何执行唯一一次重采样与 JPEG 编码；常规帧零额外编码开销。
- **GL 渲染与采样**：每次绘制增加一次 4×4 矩阵乘法（CPU 纳秒级），且横屏下回归 GL 快轨后**降低**了原回退 `screencap` 的动作延迟。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `internal/android`: `parseHierarchyFrame` 在传入旧竖屏尺寸 `1264×2780` 但 XML `DisplayEvidence` 为 `2780×1264, rot=1` 时 | 使用 `2780×1264` 裁剪节点，右半屏节点（`x ∈ [1264, 2780)`）完整保留；**反向对照**：注释掉 `DisplayEvidence` 接管后该用例必红 |
| `internal/android`: `ProbeDisplay` 解析真实 Android 16 主屏与虚拟屏 `mOverrideDisplayInfo`（含 `rotation 1, renderFrameRate ... state ON` 及无 `rotation` 字段的异常行） | 合法样本正确填充 `DisplayState.{Width, Height, Rotation, HasGeometry: true}`；缺失 `rotation` 字段时 `HasGeometry == false` 不静默报 `0` |
| `internal/engine`: `captureValidated` 遇 `DisplayEvidence.Conflict=true` 或身份不符 | 返回 `409 stale_screen`，绝不更新 `session.Display` |
| `internal/engine`: `act`（含 `tap`、`scroll`、`text`、`swipe`、`double_tap`、`pinch`）派发前屏幕由 `rot=0` 变为 `rot=1`；以及 `text` 聚焦/提交后二次采集发生 `0↔2` 旋转 | 派发前拒绝并返回标准不可交付 `409 stale_screen`、`outcome=not_executed`（`recovery.entry=observe`）；`text` 二次采集 `0↔2` 翻转被 `textSubmitCaptureTrusted` / `textSubmitDisplayCurrent` 拦截；**反向对照**：去掉通用重验几何检查后 `tap`/`swipe` 用例必红 |
| `internal/engine`: `act` 派发成功并导致后观察变为 `2780×1264, rot=1`（含 `image=true`），随后切回竖屏 `rot=0` | 旋转后发布 `full` 观察（跳过旧竖屏基线 `delta` 且不裁剪竖屏备份基线），省略 `visual_change`，附图一次编码成功，且 `session.Display` 同步更新；回竖屏后仍可复用备份基线 |
| `internal/engine`: `observe(image=true)` 双向跨旋转竞态（① 图新/几何旧；② 图旧/树新） | ① 清空 `attempt.err` 后用树几何单次编码成功并更新 `session.Display`；② 丢弃旧方向附图并以 `partial`（`missing=image`）发布新方向树 |
| `internal/engine`: `SyncApp` 防回卷与只读 FIFO（在途旧心跳、`app.list` 及排队 `snap`/`watch` 遇旋转、捕获中段旋转） | 在途旧心跳不回卷 `publishTreeAttempt` 的新几何；`app.list` 与排队中 `snap`/`watch` 不被误杀；捕获中段旋转 `snap`/`watch`/`act_watch` 均返回 `409 stale_screen` |
| `internal/device` & `internal/imaging`: `VisualRequest.Valid()`、`DecodeVisual` / `ValidVisual` 对 `renderer` 轨 `rotation ∈ {0, 1, 2, 3}` | 全部合法通过；尺寸与旋转角不符或越界仍拒绝 |
| `android-control` JVM 单测：`PreviewLogic`、`VirtualDisplayHost`、`RootDisplayConnection`、`VirtualDisplayRenderer` / `DisplayRotationMatrix`、`VisualSample`、`ShizukuBridgeRules` | 横屏小窗保比例不压扁；`RootDisplayConnection` 正确解包并记录 `DISPLAY_ROTATION_POLICY`；`DisplayRotationMatrix` 四向与双槽规则正确；静态 `0↔2`/`1↔3` 旋转触发重绘；`VisualSample` / `ShizukuBridgeRules` 放行 `renderer` `rot=0..3` |

### 8.2 实机/系统级与发布交付范围

遵循 `AGENTS.md` #19 默认发布交付范围与 #24/#26 约束（由主代理亲自执行）：

1. **产物构建与双清单核验**：
   - 提交实现与经独立只读审计 clean 的 `docs/` 后，执行 `./scripts/build-release.ps1` 与 `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`；
   - 同一源码提交执行 `./scripts/build-host-tools.ps1` 构建替换 Windows 主机 `build/mcp-probe.exe`，再运行 `./scripts/build-host-tools.ps1 -VerifyOnly`。
2. **手机单 APK 同签名覆盖安装**：
   - 先正常结束旧会话，再以 `adb install -r build/release/control.apk` 覆盖安装（保留 App 私有数据、含手机 HTTP MCP）。
3. **独立探针验收**：
   - 经 `adb forward` 转发手机服务端口与 HTTP MCP 端口，按 `AGENTS.md` #26 读取目标设备测试密钥环境变量，使用新构建的 `build/mcp-probe.exe` 独立验证手机 HTTP MCP 与健康状态（临时配置放仓库外，用后删除）。
4. **覆盖变更行为的最小实机闭环（OnePlus `PKR110`，Android 16）**：
   - **虚拟屏被动横屏闭环（哔哩哔哩）**：
     - 建屏后检查 `dumpsys window displays` 确认 `mFixedToUserRotation=false`、`mUserRotationMode=USER_ROTATION_LOCKED`、`mUserRotation=ROTATION_0`，且 `display 0` 策略未改动；
     - 打开哔哩哔哩并点击「展开全屏」→ 同一轮后观察直接返回 `2780×1264, rot=1` 完整树（及 `image=true` 截图成功），验证 `display 0` 仍保持 `rotation=0`；
     - 在横屏态执行 `observe(image=true)`、`snap`、`act`（点击右半屏控件或交互）与 GL 视觉快轨采样（核对 `observation.visual_sample` 日志命中 `renderer` 轨，且横屏 GL 缩略图方向与 `screencap` 一致、无 90°/270° 倒置）；
     - 人工/截图确认：悬浮小窗自动切为正向横向小窗；独立全屏预览页保持竖长画布框、横屏内容 90° 满幅显示且顶栏显示 `2780×1264`；
     - 退出全屏回竖屏 → 自动恢复 `1264×2780, rot=0`，小窗恢复原竖屏偏好宽度；
     - 回归检查：虚拟屏竖屏态 `app.claim` / `app.handoff` 正常工作。
   - **主屏共享横屏闭环（YouTube）**：
     - 切换至 `primary` 模式，打开 YouTube 并点击「进入全屏模式」→ 验证 `observe(image=true)`、`snap`、横屏右半屏 `act(tap)` 与 `act(double_tap)` 均正常工作，退出全屏后恢复 `1264×2780, rot=0`。
5. **责任边界**：
   - 依赖 Agent 宿主配置与重连默认由用户自行处理，不计入本次发布验收阻塞；验证记录严格区分“磁盘替换 / 独立进程验证 / 依赖方切换”以及“已实现 / 已单测 / 已实测”。

### 8.3 记录

归档时写入 `maintenance/verification/passive-display-rotation-support.md`，注明实现提交、环境、实际执行的命令、全量测试（`scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1`）与真机闭环真实结果。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 本期范围 | 路线 C 第一阶段（路线 A）：虚拟屏自然宽高/DPI 恒与主屏一致、仅被动跟随 App 请求旋转，并同步打通主屏共享模式（`primary`）旋转支持 |
| 主动切方向入口 | 本期不做（无新增工具、参数或 UI 按钮） |
| 主副屏隔离策略 | 仅对虚拟屏（`displayId > 0`）施加 `fixed-to-user-rotation=disabled` + `user-rotation=lock 0`，绝不触碰 `display 0` |
| 几何权威分层 | 采集帧 `DisplayEvidence` 为第一权威；控制心跳 `SyncApp` 辅助同步；`snap`/`watch` 借 `ProbeDisplay` 对齐捕获前几何 |
| 独立全屏预览页表现 | 理解 2：页面保持竖屏，画布框保持自然竖长比例，横屏画面横躺 90° 满幅显示（`ROTATION_180` 摆正）；顶栏展示实时逻辑分辨率 |
| 悬浮小窗表现 | 按逻辑宽高比自适应切为横向小窗、画面正向显示，不覆盖用户保存的竖屏宽度偏好 |
| 视觉快轨 | 同步改造 `VisualGlSampler` 与桥门禁，支持 `rotation ∈ {0, 1, 2, 3}` |
| 版本与契约 | `/api/*` 与 MCP 14 工具目录不变；`release/versions.json` 递增 `contract_version`（`60→61`）、`release_version`（`0.84.0→0.85.0`）、`android_version_code`（`89→90`） |

### 9.2 未决

- **OpenGL `SurfaceTexture` 纹理旋转手性符号（`ROTATION_90` 与 `ROTATION_270` 的 UV 映射方向）**：由实现阶段在真机 `OnePlus PKR110` 上通过比对 `VisualGlSampler` 输出与 `screencap` 同帧缩略图（要求两者差异为 `unchanged`）及预览小窗目视检查唯一确定，确认后固化为 JVM 单元回归测试；不在实施后悬空。

---

## 10. 实施顺序

1. **Android 虚拟屏策略、跨进程诊断通道与描述同步**（可与步骤 2 并行）：修改 `DisplayHelperCore`、`RootDisplayProtocol`、`RootDisplayConnection`、`DiagnosticLog`、`VirtualDisplayHost` 及对应 JVM 单测。
2. **Go 设备层与成像层**（可与步骤 1 并行）：修改 `internal/device/types.go`、`internal/device/visual.go`、`internal/android/dumpsys.go`、`internal/android/device.go`、`internal/android/hierarchy.go`、`internal/imaging/visual_diff.go` 并补齐单测（含 Android 16 真实样本与反向对照）。
3. **Go 引擎层动态几何、防回卷与门禁**：修改 `internal/engine/capture.go`、`control.go`、`engine.go`、`act.go`、`text_submit.go`、`app.go`、`query_commit.go`、`wait_for.go`、`snap.go`、`watch.go`、`act_watch.go`，补齐单元与反向对照用例。
4. **Android 预览渲染、小窗布局与 `VisualGlSampler`**：修改 `VirtualDisplayRenderer`、`VisualGlSampler`、`VisualSample`、`ShizukuBridgeRules`、`PreviewLogic`、`VirtualDisplayPreviewOverlay`、`VirtualDisplayPreviewActivity`，补齐 JVM 单测。
5. **版本源与文档同步**：更新 `release/versions.json` 并运行 `scripts/generate-version.ps1`，同步修订受影响的 `docs/` 文档。
6. **集中全量测试与独立文档审计**（主代理亲测）：运行 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1`，发起独立只读 `docs/` 审计 subagent 直至 clean。
7. **实现提交 → 构建与发布交付**：完成实现提交，执行手机单 APK 构建与清单核验、Windows `build/mcp-probe.exe` 构建替换与清单核验、同签名覆盖安装、独立探针验证及哔哩哔哩（虚拟屏）+ YouTube（主屏共享）实机闭环（同步确认 `ROTATION_90/270` 纹理方向精确无误）。
8. **归档提交**：将本目录移至 `maintenance/proposals/implemented/passive-display-rotation-support/`，重写相对链接，补写 §11 与 `maintenance/verification/passive-display-rotation-support.md` 并更新 `maintenance/status.md`。

---

## 11. 实现结果

实现提交：`656ec53da9d864a88156004cb39cf998805c066f`。实现与验证记录：[passive-display-rotation-support.md](../../../verification/passive-display-rotation-support.md)

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 虚拟屏单屏旋转策略与回传 | `android-control/app/src/main/java/com/mobileuse/vnext/DisplayHelperCore.java`（`applyRotationPolicy` 仅对 `displayId > 0` 设置 `fixed-to-user-rotation=disabled` + `user-rotation=lock 0`，失败安全降级）、`RootDisplayProtocol.java` / `RootDisplayConnection.java`（`ROTATION_POLICY_APPLIED` / `ROTATION_POLICY_DEGRADED` 回传）、`DiagnosticLog.java`（`display.rotation_policy`）、`VirtualDisplayHost.java`（建屏策略诊断、Shizuku 逻辑宽高与渲染器代次旋转同步）；对应 JVM 测试 `DisplayRotationPolicyTest`、`RootDisplayConnectionRotationTest`、`VirtualDisplayHostRotationSyncTest`。 |
| Go 设备与成像层 | `internal/device/types.go`（`DisplayState` 可选几何字段）、`internal/device/visual.go`（`renderer` 轨允许 `rotation 0..3`）、`internal/android/dumpsys.go`（`rotationPattern` 与 `state ON` 解耦）、`internal/android/device.go`（`ProbeDisplay` 填充几何，`HasGeometry` 仅在确认时置真）、`internal/android/hierarchy.go`（`parseFrameMetadata`/`DisplayEvidence` 确认几何裁剪）、`internal/imaging/visual_diff.go`（`ValidVisual` 放开 `renderer` 四向）；对应 `internal/android/display_rotation_test.go`、`internal/device/visual_test.go`、`internal/imaging/visual_diff_test.go`。 |
| Go 引擎动态几何、防回卷与门禁 | `internal/engine/capture.go`（`captureValidated` 冲突/身份不符 `409 stale_screen`；`publishTreeAttempt` 同步几何、跨几何强制 `full`、基线探测过滤；`verifyImageTargetWithGeometry`）、`control.go` / `engine.go`（`SyncApp` 防回卷与 `pendingAppGeometry`）、`act.go` / `gesture.go`（七类几何动作派发前 `sameScreenGeometry` 硬门禁）、`text_submit.go`（二次采集几何检查）、`app.go` / `query_commit.go`（`sameDisplayIdentity` 与 `sameImageDisplay` 拆分）、`snap.go` / `watch.go` / `act_watch.go`（`ProbeDisplay` 对齐、捕获中段旋转、只读 FIFO 身份校验）、`wait_for.go`；对应 `internal/engine/display_rotation_test.go` 等。 |
| Android 预览、渲染与全屏页 | 新增 `DisplayRotationMatrix.java`（`M_ST * M_rot(r)` 四向矩阵，渲染器与 `VisualGlSampler` 共用）；`VirtualDisplayRenderer.java`（代次 `rotation`、静态旋转重绘、`SINK_PIP` 四向正向 / `SINK_ACTIVITY` 0/90/270 原缓冲与 180 摆正）、`VisualSample.java` / `ShizukuBridgeRules.java`（桥门禁放开 `renderer` 四向）、`PreviewLogic.java`（横屏小窗最小宽度保比例）、`VirtualDisplayPreviewOverlay.java`（旋转变化检测，被动旋转不写偏好）、`VirtualDisplayPreviewActivity.java`（`naturalWidth`/`naturalHeight` 竖长画布框、顶栏逻辑尺寸）；对应 `DisplayRotationMatrixTest`、`PreviewLogicTest`、`VisualSampleTest`、`ShizukuBridgeRulesTest`。 |
| 版本源与正式文档 | `release/versions.json` 升至 `0.85.0` / 契约 `61` / `versionCode 90`，并由 `scripts/generate-version.ps1` 同步生成常量；`docs/` 实际同步 12 份（见验证记录）。 |
| 测试、审查与发布验证 | `scripts/test-nonengine.ps1`（19 包）、`scripts/test-engine.ps1`（1143 顶层用例/16 组）、`android-control/test.ps1`、`go vet ./...` 与 `linux/arm64` 构建全绿；独立只读实现审查复检 `CLEAN`、独立文档审计 `AUDIT CLEAN`；同源构建 APK/探针、双清单、OnePlus 覆盖安装与独立 HTTP MCP 探针通过；虚拟屏哔哩哔哩与主屏共享 YouTube 实机闭环通过（详见验证记录）。 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| `snap` 末次校验 | 提案 §5.2 写为捕获后单次 `verifyImageTargetWithGeometry`；实现保留既有“编码前丢弃脏帧”契约，在读图成功后先校验一次、编码后再末次校验，较提案多一次轻量探测；未放宽几何门禁。 |
| `VisualGlSampler` | 既有接口已接受由 `DisplayRotationMatrix` 复合后的 `transform` 与旋转后逻辑目标尺寸，无需功能改动，本次仅补充类注释；四向矩阵由 `DisplayRotationMatrix` 统一承载。 |
| 文档同步范围 | 提案 §6.5 原列 9 份，实际全仓引用复核后同步 12 份，增加 `docs/client.md`、`docs/integration.md`、`docs/maintenance-evidence.md`；已经独立只读文档审计 `AUDIT CLEAN`。 |
| 既有测试断言 | 既有 `act_recovery` 子测 `rotation uses page ranking even when old coordinates intersect` 按新硬门禁改为 `rotation rejects stale_screen before dispatch even when old coordinates intersect`，断言 `409 stale_screen`、`outcome=not_executed` 与零派发。 |
| 旋转态 `observation.visual_sample` / `renderer` 轨实机核对 | **未取得日志证据**：安装版中 Go 服务的 stderr 由自部署监督重定向到 `/dev/null`，本次未改构建以暴露私有日志。虚拟屏横屏 `double_tap` 实测得到 `visual_change=minor`；悬浮小窗和全屏预览页与采样共用 `DisplayRotationMatrix` 且实机方向正确；JVM/Go 单测覆盖四向矩阵与 `renderer` 门禁。未做 GL 缩略图与同帧 `screencap` 的像素差对比。 |
| 真机旋转角度覆盖 | 真机仅触发到 `rotation=1`；`rotation=2/3`、`0↔2`/`1↔3` 与 `r=3` 的真机样本未取得，由 Go/JVM 单测覆盖；`r=1` 的小窗与预览页方向已由实机截图确认。 |
| 实机未逐项触发的辅助路径 | `watch`、`act(watch)`、`wait_for` 的旋转态与 `text` 二次采集的 `0↔2` 由引擎单测覆盖，未纳入本次最小实机闭环；独立全屏预览页与悬浮小窗竖屏恢复由用户在主屏操作并截图确认，未自动化控制 App 自身界面。 |
| 依赖方 Agent 宿主切换 | 未修改外部 Agent 的 MCP 配置或触发重连，按 AGENTS.md #19 由用户处理。 |

---

## 附：本提案不改变的事项

- 不改变虚拟屏基础自然分辨率、宽高比与 DPI（始终继承主屏 `wm size` / `wm density`）。
- 不改变 `app.claim`、`app.handoff`、`app.open`、`app.close`、`app.kill` 的所有权、账本与清理语义。
- 不改变 `/api/*` 公开请求/响应 JSON 字段结构、错误码枚举、严格 JSON 解码器与 14 工具 MCP 目录指纹。
- 不改变主屏（`display 0`）的系统旋转开关、用户旋转设置与 IME 策略。
- 不改变预览严格只读边界，不新增任何预览输入通道。
- 不改变单普通工作位、只读 FIFO（6 项、45 秒）、STOP 不等待与日志白名单约束。
