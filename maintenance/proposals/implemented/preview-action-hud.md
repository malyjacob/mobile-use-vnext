# 提案：为虚拟屏只读预览画布叠加引擎驱动的操作轨迹 HUD

状态：已实现（实现提交 `61cf89a`，实机回归修复 `1eb4496`，`2026-12-23`）。
基线提交：`f577256ae63d877191c4a8a8eab85dab87a3f938`（分支 `master`，`2026-12-23`）。
适用范围：虚拟屏模式（`mode="virtual"`）下全部 8 类 `act` 操作（`tap`、`long_press`、`double_tap`、`swipe`、`scroll`、`pinch`、`text`、`key`）的控制同步投影，以及控制 App 的悬浮预览小窗（`VirtualDisplayPreviewOverlay`）与独立全屏预览页（`VirtualDisplayPreviewActivity`）纯本地叠加渲染；主屏共享模式（`mode="primary"`）与 Agent `/api/*`、MCP 工具接口行为不变。
影响范围：`release/versions.json`、`internal/protocol/`、`internal/engine/`、`android-control/app/`、`android-control/tests/`、`android-control/test.ps1`、`android-control/test-target/`、`docs/`。
契约（`/api/*` 字段与 `contract_version`）：`/api/*` 请求/响应字段与 MCP 工具目录不改变；`POST /v1/control/sync` 响应顶层新增必填受控数组 `preview_hud`，共同 `contract_version` 由 `"61"` 升至 `"62"`（发行号 `0.86.0`、`android_version_code` `91`）；独立 `POST /v1/control/stop` 不校验普通契约版本，载体不变。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/protocol/responses.go`、`internal/engine/act.go`、`internal/engine/act_recovery.go`、`internal/engine/operations.go`、`internal/engine/control.go`、`internal/engine/text_submit.go`、`android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java`、`ServiceClient.java`、`DisplayRotationMatrix.java`、`VirtualDisplayPreviewOverlay.java`、`VirtualDisplayPreviewActivity.java`）。

---

## 0. 摘要

当前控制 App 已提供虚拟屏悬浮小窗与独立全屏预览页，但围观用户只能看到文字动作摘要与实时视频画面，无法直观看到 AI 即将确认的目标框、点击落点、滑动/滚动轨迹、双指缩放路径、按键提示或重验失败的卡点。本提案选定**路线 B（引擎唯一权威投影 + `/v1/control/sync` 顶层独立受控数组 `preview_hud` + 预览可见时低延迟同步唤醒）**，在两个虚拟屏预览出口上叠加纯本地、非交互的透明绘制层，默认跟随「虚拟屏实时预览」开启（不增独立开关）。方案严格遵守只读预览与隐私红线：绝不写入虚拟屏 Surface，不污染截图/节点树/视觉采样；`preview_hud` 在编译期不进入 `ControlState`/`ControlView`，几何坐标与按键摘要绝不进入首页文案、WebView `UiSnapshot`、「运行详情」、「复制摘要」剪贴板、事件日志与恢复账本；主屏共享模式始终输出空数组 `[]`，不在主屏叠加全局触控指示层。

---

## 1. 问题

### 1.1 现象与代价

1. **围观可见性缺口**：在虚拟屏悬浮小窗（`VirtualDisplayPreviewOverlay`）或全屏预览页（`VirtualDisplayPreviewActivity`）中，顶/底栏仅显示短状态或动作文案（如 `正在点击「搜索」`、`正在向下翻页`），用户无法判断：
   - AI 的点击/长按/双击落点位于画面哪个位置、是否对准了预期按钮；
   - `scroll` / `swipe` 实际作用的容器范围与滑动方向/行程，`pinch` 的中心与双指展开/收拢轴向；
   - 已聚焦输入框的无点击 `text` 写入正在作用于哪个输入框，以及 `auto_submit` 触发的是按钮点击还是 `ENTER`；
   - `act` 在 `revalidate` 或静态规划阶段反复被拒（如 `409 target_changed`、`422 no_safe_point`、`outcome=partial`）时，究竟卡在哪个目标上。
2. **默认同步节拍与快操作丢失风险**：控制同步默认每秒一拍（`ControlService.java:214`），单次 `tap` 派发通常仅耗时 50–150ms、整个 `act` 周期 300–1200ms；若仅依赖 1 秒定时轮询且只保留单条 `work`/`last_work`，画布指示会明显滞后于 30/60fps 实时预览，且同一秒内先后完成的短操作或 `aim → active → failed` 过渡会被覆盖丢失。

### 1.2 证据链

1. **预览渲染出口与零侵入前提**：
   - 悬浮小窗在 `overlay_preview.xml:73-107` 的 `FrameLayout`（`preview_canvas_frame`）内挂载 `TextureView`（`VirtualDisplayPreviewOverlay.java:188-205`），并在画布上同级叠放 `preview_size_hint`（居中）与右下角 `22dp×22dp` 的 `preview_resize_handle`；
   - 独立全屏预览页在 `activity_virtual_display_preview.xml:75-87` 的 `FrameLayout`（`preview_activity_canvas_frame`）内挂载 `TextureView`（`VirtualDisplayPreviewActivity.java:65-86`）；其中 `replaceCanvas()`（`VirtualDisplayPreviewActivity.java:331-352`）重建纹理时会移除再追加新 `TextureView`，叠加兄弟 `View` 时须保留原插入索引以避免遮盖；
   - 视觉变化采样 `VirtualDisplayRenderer.sample()`（`VirtualDisplayRenderer.java:397-436`）直接从消费端 `generation.texture` 采样，不读取任一预览 `TextureView` 或其 Android View 兄弟层。
2. **两个预览出口存在不同的旋转与缩放几何**：
   - `DisplayRotationMatrix.java:96-110` 锁定：`SINK_PIP` 对 `r ∈ {0,1,2,3}` 全部施加逆向旋转保持正向，`VirtualDisplayPreviewOverlay.java:400-405` 按实时逻辑宽高 `display.width × display.height` 与 `PreviewLogic.computeWindowSize()`（`PreviewLogic.java:14-35, 120-140`）计算窗口尺寸（竖窗宽 `96–280dp`，横窗画布高最低 `64dp`）；
   - `SINK_ACTIVITY` 仅对 `r=2` 旋转，对 `r=1/3` 保持 `effectiveRotation=0`，`VirtualDisplayPreviewActivity.java:191-210` 保持自然竖长画布框（`naturalWidth × naturalHeight`），横屏画面在框内 90° 横躺铺满。
3. **两条独立的输入传输通路**：
   - 通路一（`AppShizukuBridge`）：`Tap`、`LongPress`（固定 `700ms` 零位移 `swipe`）、`Swipe`、`Key` 在 `internal/android/foreground.go:15, 113-131, 184-196, 265-296` 拼装为 `input -d <displayId> ...` 经 Shizuku 桥接 `kind="command"` 执行（`AppShizukuBridge.java:376-403`、`ShizukuPrimitive.java:124-133, 640-658`）；`double_tap` / `pinch` 在 `internal/android/gesture.go:156-187, 195-268` 以结构化 JSON 经同一桥接 `kind="gesture"` 执行（`AppShizukuBridge.java:345-357, 407-449`、`ShizukuGestureRequest.java:176-215`，物理双指注入时长 `320ms` 见 `ShizukuGestureRules.java:58-59`）。
   - 通路二（`u2` HTTP JSON-RPC）：已聚焦输入框的 `act(text)` 在 `internal/engine/act.go:2334-2348` 跳过焦点点击，直接经 `internal/android/text.go:244-290` 调用 `setTextOnDisplay` / `setSourceText`，不触发 `input` 命令，桥接层无任何坐标可见。
4. **引擎持有全部空间与阶段真相**：
   - 静态规划产物在 `internal/engine/act.go:110-136` 生成：`tapPlan`（`tap_scope.go:58-80` 含 `targetRaw.Bounds` 与 planned `(x,y)`）、`pointCheck`（`point.go:27-46`）、`scrollPlan`（`scroll.go:216-231` 含 `container.Bounds` 与 `start/end`）、`gesturePlan`（`gesture.go:43-63` 含 `x,y,start1,end1,start2,end2`）、`textSubmitPlan`（定义于 `text_submit.go:422-426`，于 `act.go:646-657` 经 `planTextSubmitRef` 规划）；
   - 锁内工作授权守卫位于 `internal/engine/operations.go:570-592`：`e.workAuthorizedLocked(work, now)` 与不检 `work.Ctx` 超时的 `e.workAuthorizedIgnoringDeadlineLocked(work, now)`；注意 `act.go:174-177` 会把局部 `session` 替换为值拷贝 `&sessionSnapshot`，因此 HUD 锁内写入必须直接读写 `e.session.hudEvents`；
   - 重验产物在 `internal/engine/act.go:184-315` 与 `act_recovery.go:37-62` 生成：`tapFrame`（`act_revalidation_policy.go:1732-1740` 含 fresh `raw.Bounds` 与 `x,y`）、`scrollFrame`（`scroll.go:235-248`）、`gestureFrame`（`gesture.go:67-71`）；
   - 复合文本提交在 `internal/engine/act.go:2455-2485` 与 `internal/engine/text_submit.go:695-1049` 分别走 `dispatchTextSubmitTap`（`submit_ref`）与 `dispatchTextEnterSubmit`（`ENTER`，实际派发前仍有前景/回读/rebind/焦点冲突重验，失败可零派发直接退 `OutcomePartial`）；`finishTextFocusUnconfirmed`（`act.go:363-365`）与 `finishPartialText`（`act.go:385`）内部会执行 1–3 秒后置交付采集；
   - 按键脱敏摘要已由 `controlKeySummary()`（`internal/engine/control_activity.go:258-273`）封闭实现，主按键与修饰键白名单定义在 `internal/protocol/requests.go:564-648`。
5. **控制同步无设备 I/O、修订号边界与单槽唤醒先例**：
   - `Engine.SyncApp()`（`internal/engine/control.go:15-215`）全在短锁 `e.mu` 内完成，不等待设备 I/O；`control.revision` 仅随 `controlComparable` 变化递增（`control.go:456-561`、`docs/control-protocol.md:121`），而 `dispatchText` 期间 `setTextStage`（`text_stage.go:305-318`）不改 `controlComparable`，因此 `ControlService.acceptSync()`（`ControlService.java:1008-1023`）不能把 `preview_hud` 消费绑死在 `revision > lastRevision` 分支；
   - `ControlService.requestImmediateSync()`（`ControlService.java:606-618`）已具备单槽 `syncInFlight` / `syncRequested` 合并能力，且 `AppShizukuBridge → ControlApplication → ControlService` 已有 `DisplayPreparedListener` 回推先例（`ControlService.java:147-149`、`SelfDeployShizuku.java:508-513`、`ControlApplication.java:163-179`）；同时 `ControlService.publishState()` 第 `1336` 行当前无条件调用 `notifications.notify()`，提高同步频次时需做文案去重以避免触发系统通知限流。
6. **现行规范与测试构建边界**：
   - `docs/control-protocol.md:124, 175` 与 `docs/phone-operations.md:17` 当前声明控制视图投影“绝不含……原始坐标”；`UiSnapshotMapper.java:16-84`、`UiSnapshotCodec.java:155-202, 373-402, 408-424` 负责前端快照与复制摘要；
   - `android-control/test.ps1:91-181` 以纯 JDK `--release 8` 编译显式列出的纯 Java 源码与测试，不引入 `android.jar` 与 `org.json`，因此线协议校验逻辑必须放在无 Android/`org.json` 依赖的纯 Java 规则类中；
   - 现行版本源为 `0.85.0` / 契约 `61` / versionCode `90`（`release/versions.json:1-6`）。

### 1.3 为什么直觉会出错

1. **不能在虚拟屏 Surface 上绘制或启用系统“显示点按操作”**：任何写入虚拟屏 Surface 或系统输入反馈层的图形都会进入 `screencap`、`VisualGlSampler` 与 `watch` 截屏，破坏视觉变化采样并污染 Agent 看到的图片。
2. **不能只靠拦截 `AppShizukuBridge` 解决全部需求**：桥接层只看得见已跨入派发的 `input` 命令行与 `gesture` JSON，看不到节点目标框（`Bounds`）、看不到已聚焦 `text` 的无点击写入、区分不了 `scroll` 与 `swipe`，也看不到 `revalidate` 预瞄准及失败卡点。
3. **不能直接把几何字段塞进 `ControlWork` / `ControlLastWork` 或 `ControlState`**：`ControlWork` 与 `ControlState` 被 `ControlCopy`、`UiSnapshotMapper`、`UiSnapshotCodec` 消费；放入其中既会放大坐标泄露面，单槽 `work`/`last_work` 也无法承载复合 `text`（输入框 + 提交按钮）或同拍内快操作，且无法避免重复心跳反复重播已淡出动画。
4. **不能把两个预览出口用同一套 `(lx, ly)` 投影或固定 dp 尺寸绘制**：全屏预览页在 `r=1/3` 下画面 90° 横躺，直接用 `(lx, ly)` 会全部画偏 90°；悬浮小窗最小宽仅 `96dp`、横屏高仅 `64dp`，固定大 dp 尺寸会盖满小窗。

---

## 2. 目标与非目标

### 目标

1. **全量 `act` 空间与语义可视化**：在虚拟屏两个只读预览画布（悬浮小窗与独立全屏预览页）上，叠加纯本地短暂绘制层，覆盖 `tap`、`long_press`、`double_tap`、`swipe`、`scroll`、`pinch`、`text`（含无点击快轨与 `auto_submit`）、`key`（脱敏胶囊）、目标控件/滚动容器边框、预瞄准（`aim`）及失败/未确认/部分完成高亮。
2. **四向旋转与小窗缩放精准对齐**：提供纯 Java 几何映射与钳位缩放模块，与 `DisplayRotationMatrix` 在 `SINK_PIP` 和 `SINK_ACTIVITY` 全部四向（`r=0/1/2/3`）严格对齐；虚拟屏中途旋转/重建/`STOP`/失鲜时立即清除旧几何轨迹，且往返旋转不重播旧轨迹。
3. **低延迟且空闲零负担**：预览可见且虚拟屏会话活跃亮屏时，结合桥接派发即时唤醒（~10–30ms，尾沿合并节流防漏补拍）与有界活跃同步节拍（250ms），避免 1 秒延迟与预瞄准/无点击写入/重验失败漏帧；同步对常驻通知文案去重防限流；预览隐藏、熄屏或非活跃时自动回到 1000ms 心跳，无动画时 0 重绘。
4. **编译期与运行时双层隔离零侵入**：HUD 仅存活于 `AppSyncResponse.preview_hud` 与 `ControlApplication` 共享 `PreviewHudTracker` → `PreviewHudView`；绝不写入虚拟屏 Surface、不进入 `ControlState`/`ControlView`/`UiSnapshot`/首页文案/「运行详情」/「复制摘要」/`eventlog`/`DiagnosticLog`/`recovery-ledger.json`。
5. **探针 App 可控实机闭环**：在 `com.mobileuse.probe` 中新增受控 `HudFixtureActivity`（含 API 36 `BACK` 拦截），可在实机确定性复现全部 8 类动作、预瞄准→重验失败、静态失败、`text` `partial`、横竖屏 `r=0/1/3` 及中途旋转清零，并通过主屏并行截屏与虚拟屏 `snap` 零残留对照验证。

### 非目标

- **不新增独立 HUD 开关**：默认跟随「虚拟屏实时预览」开启，不修改首页卡片、全屏页工具栏或 `PreviewPreference` 字段。
- **不覆盖主屏共享模式（`mode="primary"`）**：主屏共享无预览画布，`preview_hud` 恒为 `[]`，绝不向主屏添加系统级触控指示悬浮窗。
- **不新增预览反向输入通道**：`PreviewHudView` 严格非交互（不拦截/消费触摸），保持预览只读属性与小窗拖动/缩放/双击手势完全不变。
- **不在画布叠加长段报错文案或任何节点/输入/命令正文**：仅用颜色、虚线与极简图标（`×`/`!`）表达失败/未确认，按键仅展示既有脱敏摘要。
- **不覆盖非 `act` 工具**（`observe`/`snap`/`watch`/`wait_for`/`app`/`shell`）：它们无触控空间几何，维持既有顶/底栏文案与四段进度轨。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 什么都不做 | 保持当前纯视频预览 + 顶/底栏动作文字 | 零改动、契约维持 `61` | 围观时无法直观看到落点、滑动方向、目标框与卡点，只能靠被测 App 自身反馈反推 |
| R2（讨论路线 A）最小改动：App 侧桥接实时旁路 | 在 `AppShizukuBridge` 派发 `input`/`gesture` 时直接推给本地 HUD，不改 Go 与契约 | 仅改 `android-control/`，零延迟、契约维持 `61` | 无法显示目标节点/容器 `Bounds`；无法区分 `scroll` 与 `swipe`；无法覆盖已聚焦无点击 `text` 写入；无法显示 `revalidate` 预瞄准与失败/卡住目标；需解析 `input -d` 字符串且旋转瞬间无随帧 `(w,h,rot)` 证明 |
| **R3（选定，讨论路线 B）引擎权威投影 + `preview_hud` 顶层受控数组 + 预览可见低延迟唤醒** | 由 `internal/engine` 在 `e.session` 内存维护有界 HUD 队列，经 `/v1/control/sync` 顶层 `preview_hud` 下发；预览可见且活跃时结合桥接唤醒与 250ms 节拍；App 共享 `PreviewHudTracker` 驱动两个预览出口的 `PreviewHudView` | 契约 `61 → 62`，跨 Go/Java/docs 改动，须同步构建替换 `control.apk` 与 `mcp-probe.exe` | 须严格校验每字段闭集与坐标范围防脏载荷；须保证 `preview_hud` 零泄露至日志/账本/快照/摘要；须用 `(id, seq)` 水位与 `display_generation + rotation` 守卫防止重复播放与跨旋转错位 |

**选择理由**：用户已明确选定路线 B，并要求覆盖目标框、预瞄准、失败/卡住高亮与按键胶囊。只有由 `internal/engine`（唯一权威，`AGENTS.md` #1）直接投影，才能在不破坏单一权威的前提下拿到全部静态/重验/提交几何与语义状态；将载体独立放在 `AppSyncResponse.preview_hud` 且不进入 `ControlState`/`ControlWork`，可同时消除多步/快操作覆盖与文案/快照泄露风险。

---

## 4. 判据

### 4.1 引擎侧发射、更新与快照判据（`internal/engine`）

所有 HUD 状态只存于 `e.session.hudEvents` 内存（不入账本、不入 `eventlog`），全部在短锁 `e.mu` 内直接读写 `e.session`（绝不操作局部值拷贝 `sessionSnapshot`），仅当以下条件**全部成立**时才允许写入或导出：

1. **虚拟屏活跃会话门禁（`hudSessionLiveLocked(now)`）**：`e.session != nil && e.session.State == SessionActive && e.session.Mode == "virtual" && e.liveSessionBeforeDeadlineLocked(e.session, now)`，且会话持有合法 UUID `Display.Generation`、正数逻辑尺寸 `Display.Width > 0 && Display.Height > 0`、`Display.Rotation ∈ {0..3}`。`SyncApp` 导出 `previewHudSnapshotLocked(now)` 同样受此门禁约束，避免租期已到但清扫定时器未跑的窗口继续输出旧轨迹。
2. **工作归属与撤权门禁（提交条件化，`AGENTS.md` #4）**：
   - **进行态（`aim` / `active`）**：必须在 `e.mu` 内同时满足 `e.workAuthorizedLocked(work, now)`（`operations.go:570-578`）与 `e.hudSessionLiveLocked(now)`；
   - **终态（`succeeded` / `failed` / `uncertain` / `partial`）**：
     - `succeeded` 须满足 `e.workAuthorizedLocked(work, now)` 与 `e.hudSessionLiveLocked(now)`；
     - `failed` / `uncertain` / `partial` 须满足 `e.workAuthorizedIgnoringDeadlineLocked(work, now)`（`operations.go:584-592`）与 `e.hudSessionLiveLocked(now)`——这样当 `act` 仅因自身 `work.Deadline` 到期而失败或 `uncertain`（会话仍 `active` 未被 STOP 撤销）时，仍可及时把 `aim`/`active` 原地收口为终态，不会卡在脉冲态 8000ms；若已因 STOP/撤权/结束失权，则拒绝写入迟到更新。
   - **静态拒绝（未占工作位）**：在锁外规划返回 `staticErr != nil` 后，排除 `staticErr.Code == protocol.CodeStopped`，进入 `e.mu` 复验 `e.work == nil && e.hudSessionLiveLocked(now) && obs != nil && e.current == obs && obs.Status == ObservationReady && obs.SessionEpoch == e.session.Epoch && obs.DisplayID == e.session.Display.ID && obs.DisplayGeneration == e.session.Display.Generation && sameScreenGeometry(obs.Screen, e.session.Display)`，且至少具备一项合法屏幕内几何（`target_rect`、`point` 或 `from+to`）时发射单条 `stage="failed"`；无合法几何的静态拒绝（如 `node_not_found`、`invalid_coordinates`、`observation_*`、`session_*`、`device_busy`）**不发射**。
3. **几何与键名合法性闭集**：
   - `point` / `from` / `to` / `from2` / `to2`：须满足 `0 <= x < screen_width` 且 `0 <= y < screen_height`；`from`/`to` 仅允许用于 `swipe`/`scroll`/`pinch` 且必须成对出现；`from2`/`to2` 仅允许用于 `pinch` 且必须与 `from`/`to` 同时成对出现；
   - `target_rect`：`[l, t, r, b]` 先与 `[0, 0, screen_width, screen_height]` 求交裁剪，仅当 `0 <= l < r <= screen_width && 0 <= t < b <= screen_height` 时附带；空矩形省略；
   - `duration_ms`：仅在 `50 <= d <= 2000` 时附带（`long_press` 固定 `700`，`swipe` 取生效时长，`scroll` 取 `scrollDurationForAmount(amount)`，`pinch` 取固定视觉时长 `450`，略长于物理注入 `320ms` 便于肉眼看清双指方向）；
   - `key`：仅 `kind == "key"` 可附带，必须符合 `controlKeySummary()`（`control_activity.go:258-273`）与 `protocol.Keys`（`requests.go:564-648`）的**封闭文法**：
     - 无修饰键：`"CHAR"`、`"DIGIT"` 或非字母/非数字的 `protocol.Keys` 白名单功能键（如 `"BACK"`、`"ENTER"`、`"DPAD_LEFT"` 等）；
     - 有修饰键：前缀为 `CTRL`、`ALT`、`SHIFT`、`META` 按该严格递增顺序无重复拼接 `+` 接 1 个 `protocol.Keys` 主按键；其中 `HOME`/`APP_SWITCH` 不得带任何修饰键，仅单修饰 `SHIFT` 时主按键不得为字母或数字（已折叠为 `"CHAR"`/`"DIGIT"`），整串长度 `1..32`。
4. **清除判据**：`revokeSessionLocked`（含 `STOP`、`end`、`display_lost`、`app_restarted`、租期过期）、新会话启动，以及 `applyAppDisplayGeometryLocked` / `applyPendingAppGeometryLocked` 确认虚拟屏逻辑几何发生真实变化时，均在 `e.mu` 临界区内同步清空 `e.session.hudEvents = nil`。

### 4.2 线协议严格解析判据（Go 编码 + Android `PreviewHudWireRules` / `ServiceClient`）

- `AppSyncResponse` 顶层新增必填数组 `"preview_hud"`（缺失、为 `null`、非数组或长度 `> 8` 一律按既有严格策略拒绝整份同步响应，不降级伪造）。
- 单条元素对象采用**白名单键集合**严格校验，**拒绝任何未知键**、拒绝显式 `null`（`JSONObject.NULL`）及非整型数值（不调用会隐式强转字符串/浮点的 `JSONObject.getInt`/`getLong`，统一经 `ControlWireRules`/`PreviewHudWireRules` 对原始 `Object` 做强类型拆包）：
  - 必填键：`id`（正整数 `>=1`）、`seq`（正整数 `>=1`）、`operation_id`（非空字符串 `<=64`）、`display_generation`（合法 UUID）、`screen_width`（整数 `1..16384`）、`screen_height`（整数 `1..16384`）、`rotation`（整数 `0..3`）、`kind`（8 值闭集）、`stage`（6 值闭集）；
  - 可选键（仅允许省略）：`duration_ms`（整数 `50..2000`）、`point`（2 整数数组且 `[0,w)×[0,h)`）、`from`/`to`（仅 `swipe`/`scroll`/`pinch` 允许，成对出现，各为 2 整数数组且在屏内）、`from2`/`to2`（仅 `pinch` 允许，成对出现且要求 `from`/`to` 同在）、`target_rect`（4 整数数组且 `0<=l<r<=w && 0<=t<b<=h`）、`key`（仅 `kind=="key"` 允许且满足 §4.1 封闭键名文法）；
  - 语义互斥守卫：`kind == "key"` 必须携带 `key` 且不得携带任何空间坐标或 `duration_ms`；`kind != "key"` 不得携带 `key` 且至少携带 `point`、`target_rect` 或 `from+to` 之一。

### 4.3 控制 App 渲染与旋转对齐判据（`PreviewHudTracker` + `PreviewHudGeometry`）

1. **显示与身份匹配**：仅当 `fresh && !stopPending && selectedMode=="virtual" && display != null` 时保留可渲染状态；每条记录仅当 `event.displayGeneration.equals(display.generation) && event.screenWidth == display.width && event.screenHeight == display.height && event.rotation == display.rotation` 时渲染；一旦 `display.generation` 或 `(width, height, rotation)` 变化，立即清空**当前可渲染活动表**（中途旋转清零），同时**保留同 `serviceInstanceId` 的有界已见去重水位**（如最近 64 个 `id → lastSeq`），确保短时间 `r=0 → r=1 → r=0` 往返旋转不会重播旋转前的旧轨迹；仅在 `serviceInstanceId` 切换或服务销毁 `clear()` 时重置去重水位。
2. **去重与原地演化**：按 `(serviceInstanceId, id)` 跟踪；同 `id` 仅当 `event.seq > seenSeq` 时插入或更新几何与 `stage` 并刷新阶段计时，相等或更小一律忽略（重复心跳绝不重播）。
3. **坐标投影与 `DisplayRotationMatrix` 一致性**：
   - 先归一化 `lx = x / (float) screenW`，`ly = y / (float) screenH`（矩形边界同除以 `screenW` / `screenH`）；
   - `SINK_PIP`（所有 `r ∈ {0,1,2,3}`）及 `SINK_ACTIVITY`（`r ∈ {0,2}`）：`(nx, ny) = (lx, ly)`；
   - `SINK_ACTIVITY`（`r == 1`）：`(nx, ny) = (1f - ly, lx)`；
   - `SINK_ACTIVITY`（`r == 3`）：`(nx, ny) = (ly, 1f - lx)`；
   - 矩形由映射后的对角端点取 `[minX, minY, maxX, maxY]`；所有画布像素坐标为 `(nx * viewW, ny * viewH)`；
   - `key` 胶囊在 `SINK_PIP` 与 `SINK_ACTIVITY` 的全部旋转角下均以预览视图**水平正向**绘制于画布顶部居中（距顶 `6dp`），最大宽度钳位于 `viewW - 2*margin`（极窄 `96dp` 小窗遇长组合键时自动微缩字号并在必要时单行截断，绝不溢出裁切）。
4. **缩放与防乱判据**：
   - 缩放系数 `s = clamp(min(canvasWidthDp, canvasHeightDp) / 320f, 0.45f, 1.0f)`，线宽下限 `1.4dp`，圆心下限 `2.8dp`；
   - 目标框面积超过画布 `60%` 或 `kind == "scroll"` 时，不填充内部色罩，仅绘制低透明度边框/四角 L 形角标；
   - 同屏最多绘制 **3 条**活跃/淡出中的空间轨迹（超出按最旧淘汰，次新/更旧淡出项按 `0.65`/`0.40` 权重降不透明度）；`key` 胶囊同屏最多 **1 条**（新 `id` 立即替换旧条）。
5. **与既有契约隔离**：`preview_hud` **完全不影响** `ControlView.revision`、会话准入、租约、O/P 认领、STOP、清理确认或任何 `/api/*` 返回值；不进入 `ControlState`、`ControlCopy`、`UiSnapshotMapper`、`UiSnapshotCodec`、`DiagnosticLog`、`eventlog` 与 `Ledger`。

---

## 5. 算法

### 5.1 引擎侧 HUD 状态演化时间轴

```text
act 请求到达
  ├─ 静态校验失败（非 CodeStopped，且满足 §4.1 静态拒绝门禁并具合法屏幕内几何）
  │    └─ emitStaticFailedHud(obs, op.ID, kind, target_rect / point / from+to)
  │       （注：planTextSubmitRef 失败时 target_rect 取自 submit_ref 节点而非输入框）
  │
  ├─ 静态规划成功 → acquireWork → claimObservationLocked
  │    ├─ (非 key) emitWorkHud(work, kind, stage="aim", planned 几何) -> hudID
  │    └─ 进入 act.revalidate（含最多 2 次瞬态重验与 rebind）
  │         ├─ 重验失败或 commitActDispatch 返回 false
  │         │    └─ finishWorkHud(work, hudID, stage="failed")   [IgnoringDeadline 门禁，原地翻红]
  │         └─ 重验通过 → commitActDispatch
  │              ├─ 非 text 动作：
  │              │    ├─ updateWorkHud(work, hudID, stage="active", fresh 几何 + duration_ms) [或 key 新建 active]
  │              │    ├─ e.dev.{Tap|LongPress|Swipe|Gesture|Key}(...)
  │              │    └─ 按 dispatch 结果立即 finishWorkHud(work, hudID, "succeeded"|"failed"|"uncertain")
  │              └─ 复合 text 动作：
  │                   ├─ 若需焦点点击：updateWorkHud(work, hudID, "active", fresh rect(若有) + point) → Tap
  │                   │    └─ focus 失败/未确认 → 在进入 finishTextFocusUnconfirmed() 之前先 finishWorkHud("failed"|"uncertain")
  │                   ├─ 进入写入：updateWorkHud(work, hudID, "active", bound.raw rect；无点击快轨不设 point) → SetText
  │                   │    ├─ write 失败/未确认 → finishWorkHud(work, hudID, "failed"|"uncertain")
  │                   │    ├─ write 成功但回读/验收退 partial → 在 finishPartialText() 之前先 finishWorkHud(work, hudID, "partial")
  │                   │    └─ write 确认：
  │                   │         ├─ !autoSubmit → finishWorkHud(work, hudID, "succeeded")
  │                   │         └─ autoSubmit  → finishWorkHud(work, hudID, "succeeded") + 提交子轨迹 hudID2：
  │                   │              ├─ submit_ref：emitWorkHud(work, "tap", "aim", planned submit rect)
  │                   │              │    → 重验通过后在 dispatchSubmitTapPrimitive 前 updateWorkHud("active", fresh rect+point)
  │                   │              │    → 在返回进入 finishPartialText() 之前先 finishWorkHud("succeeded"|"partial"|"uncertain")
  │                   │              └─ ENTER：仅在 dispatchSubmitKey 通过 beginUIDispatchStage 后才 emitWorkHud("key","active","ENTER")；
  │                   │                   若前置重验失败零派发退 partial，则在 finishPartialText() 之前直接 emitWorkHud("key","partial","ENTER")
  │
  └─ 任意时刻发生 STOP / display_lost / end / app_restarted / 租期过期 / 逻辑几何切换
       └─ 临界区内同步清空 e.session.hudEvents = nil → 后续 sync 立刻返回 preview_hud: []
```

**环缓冲维护伪代码（均在 `e.mu` 短锁内直接操作 `e.session`，不接收局部值拷贝 `sessionSnapshot`）**：

```go
func (e *Engine) emitWorkHud(work *workState, item protocol.PreviewHudEvent) int64 {
    now := time.Now()
    e.mu.Lock()
    defer e.mu.Unlock()
    if !e.workAuthorizedLocked(work, now) || !e.hudSessionLiveLocked(now) {
        return 0
    }
    return e.appendHudLocked(item)
}

func (e *Engine) finishWorkHud(work *workState, id int64, stage string) {
    if id <= 0 { return }
    now := time.Now()
    e.mu.Lock()
    defer e.mu.Unlock()
    authorized := e.workAuthorizedLocked(work, now)
    if stage != protocol.PreviewHudStageSucceeded {
        authorized = e.workAuthorizedIgnoringDeadlineLocked(work, now)
    }
    if !authorized || !e.hudSessionLiveLocked(now) {
        return
    }
    e.mutateHudLocked(id, func(ev *protocol.PreviewHudEvent) { ev.Stage = stage })
}

func (e *Engine) appendHudLocked(item protocol.PreviewHudEvent) int64 {
    e.nextHudID++
    e.nextHudSeq++
    item.ID, item.Seq = e.nextHudID, e.nextHudSeq
    if len(e.session.hudEvents) >= protocol.MaxPreviewHudEvents {
        copy(e.session.hudEvents, e.session.hudEvents[1:])
        e.session.hudEvents[len(e.session.hudEvents)-1] = item
    } else {
        e.session.hudEvents = append(e.session.hudEvents, item)
    }
    return item.ID
}
```

### 5.2 控制 App 同步节拍、低延迟唤醒与通知去重

1. **活跃预览自适应节拍（`ControlService` 主线程，纯 Java 规则类可单测）**：
   - `syncIntervalMs()` 返回 **`250ms`** 当且仅当同时满足：`foreground && !destroyed && !stopPending && controlFresh() && previewVisibleNow() && activeVirtualSession() && powerInteractiveNow()`（其中 `activeVirtualSession()` 要求 `latestControl.session != null && "active".equals(session.state) && MODE_VIRTUAL.equals(session.mode)` 且控制视图新鲜）；
   - 任一条件不满足（预览未显示、小窗收起、主屏共享、待命/结束、断线失鲜、熄屏、STOP 待同步）一律回落 **`1000ms`**。
   - 凡 `publishState()` 检测到快速节拍条件由 `false → true`（例如打开全屏页、小窗首次挂出、会话刚进入 `active`）时，执行 `main.removeCallbacks(tick); main.postDelayed(tick, 250L)` 重排下一次 `tick`，避免叠加重复 Runnable，也不会等到旧 1000ms 倒计时耗尽。
2. **桥接派发即时唤醒（`AppShizukuBridge → ControlApplication → ControlService`）**：
   - 在 `AppShizukuBridge.handleCall()` 中，把 `guardCreate` 作用域提升至鉴权块外；仅在过完 `matchesExpectedUid()` 以及手势 `AUTHORITY_LOCK` 准入之后、`ShizukuPrimitive.execute()` 之前（`AppShizukuBridge.java:445`），对虚拟屏（`!guardCreate.isEmpty()`）的 `kind == "gesture"` 或以 `"input -d "` 开头的 `kind == "command"`：
     - 前置调用 `notifyPreviewInputWake(guardCreate, false)`（非阻塞投递主线程）；
     - `ShizukuPrimitive.execute()` 返回且回复已 `writeReply` 后，再调用 `notifyPreviewInputWake(guardCreate, true)` 请求后置补拍。
   - `ControlService` 主线程收到后复检 `!destroyed && foreground && !stopPending && previewVisibleNow() && matchesCurrentDisplay(createCommand)`：
     - **尾沿合并节流（不丢短 `tap` 补拍）**：记录 `lastPreviewWakeMs` 与单槽延迟任务 `pendingPreviewWake`（捕获当前 `commandEpoch`）。前置唤醒若距 `lastPreviewWakeMs >= 80ms` 立即调用 `requestImmediateSync()` 并更新 `lastPreviewWakeMs`；后置补拍目标时刻为 `max(now + 40ms, lastPreviewWakeMs + 80ms)`，若仍在节流窗内则合并推迟到该时刻执行，而不是丢弃！
     - `requestStop()`、服务实例切换、`onDestroy()` 与预览隐藏时同步 `main.removeCallbacks(pendingPreviewWake)` 并校验 `epoch == commandEpoch`，确保旧代次补拍绝不越界执行。
3. **常驻通知文案去重**：`ControlService` 缓存 `lastNotificationSummary`；`publishState()` 仅在 `summary` 文本发生变化（或首次启动）时调用 `notifications.notify(NOTIFICATION_ID, ...)`，防止 250ms 节拍叠加即时唤醒触发 Android 16 每包通知速率限制。

### 5.3 Android 端共享追踪器与 `PreviewHudView` 绘制

- `ControlService.acceptSync()` 在 `changed || latestControl == null || response.control.revision >= lastRevision`（注意是 `>=` 而非 `>`，以接住 `dispatchText` 中途不递增 `control.revision` 的 HUD 演化）时把 `response.previewHud` 交给 `ControlApplication` 持有的主线程单例 `PreviewHudTracker`；`networkFailure()`、`requestStop()` 与 `onDestroy()` 同步清理追踪器活动表（实例切换/销毁同时重置去重水位）。
- `VirtualDisplayPreviewOverlay`（`SINK_PIP`）与 `VirtualDisplayPreviewActivity`（`SINK_ACTIVITY`）直接从 `ControlApplication.previewHudTracker()` 订阅与渲染，切换小窗↔全屏页时无缝衔接且不重播已淡出轨迹；`ControlState` 完全不携带 `previewHud`。
- **阶段时序（基于 `SystemClock.elapsedRealtime()`）**：
  - `aim`：淡蓝虚线框/十字微标，呼吸脉冲（alpha `0.35–0.65`，周期 `900ms`），安全兜底上限 `8000ms`；
  - `active`：`tap`/`double_tap` 波纹（单圈 `550ms`，双击错峰 `160ms` 两圈）、`long_press` `700ms` 顺时针蓄力弧环、`swipe`/`scroll` 按 `duration_ms` 推进轨迹光点与终点箭头（`scroll` 叠加虚线/四角容器框）、`pinch` 按 `450ms` 推进双指光点与双向箭头 + 中心十字、`text` 高亮输入框 + 脉动光标竖线（若带 `point` 叠加焦点 `tap` 波纹）；安全兜底上限 `8000ms`；
  - `succeeded`：总时长 **`1200ms`**（前 `450ms` 满对比，后 `750ms` 缓出）；
  - `failed` / `uncertain` / `partial`：总时长 **`1800ms`**（前 `1000ms` 满对比，后 `800ms` 缓出）；`failed` 主题红虚线 + `×` 微标，`uncertain`/`partial` 主题琥珀虚线 + `!` 微标；
  - `key` 胶囊：深炭半透圆角底 + 细描边 + 白色等宽受控键名（`failed`/`uncertain`/`partial` 描边与前导点切红/琥珀），画布顶部居中正向绘制并限宽防溢出。
- `PreviewHudView.onDraw()` 仅在 `tracker.hasActiveItems(now)` 为真时调用 `postInvalidateOnAnimation()`；淡出归零后立刻停止重绘。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `release/versions.json` 及 `scripts/generate-version.ps1` 生成的 4 处常量 | `release_version` → `"0.86.0"`、`contract_version` → `62`、`android_version_code` → `91` |
| `internal/protocol/preview_hud.go`（新建）与 `internal/protocol/responses.go` | 定义 `MaxPreviewHudEvents = 8`、`PreviewHudEvent`、闭集与受控键名文法校验及自定义 `MarshalJSONTo`；在 `AppSyncResponse` 增加必填 `PreviewHUD []PreviewHudEvent`（空切片编为 `[]`） |
| `internal/engine/preview_hud.go`（新建） | 封装 `e.session.hudEvents` 环缓冲、`emitWorkHud`/`updateWorkHud`/`finishWorkHud`/`emitStaticFailedHud`/裁剪矩形/键名校验/`previewHudSnapshotLocked`；全在 `e.mu` 内直接读写 `e.session`，不写账本与日志 |
| `internal/engine/engine.go`、`internal/engine/control.go` | `sessionState` 增内存字段 `hudEvents`、`Engine` 增 `nextHudID`/`nextHudSeq`；`SyncApp` 填充 `response.PreviewHUD`（不进 `controlComparable`）；`revokeSessionLocked`、新建会话及 `applyAppDisplayGeometryLocked`/`applyPendingAppGeometryLocked` 几何变更同步清空 `e.session.hudEvents` |
| `internal/engine/act.go`、`internal/engine/act_recovery.go`、`internal/engine/text_submit.go` | 在静态拒绝（含 `planTextSubmitRef` 归因）、进入 `act.revalidate`（`aim`）、重验失败/`commitActDispatch` 失败、`act.dispatch`（`active` + fresh 几何）、`dispatchText` 聚焦/写入/提交（`ENTER` 仅于 `dispatchSubmitKey` 派发前 `active`；所有终态更新置于 `finishTextFocusUnconfirmed`/`finishPartialText` 之前）接入 HUD |
| `android-control/.../PreviewHudWireRules.java`（新建，纯 Java）与 `ServiceClient.java` | 纯 Java 实现 `preview_hud` 全量白名单键、强类型数值、闭集枚举、受控键名文法、屏内坐标及互斥校验与不可变 `PreviewHudEvent` 值对象；`ServiceClient.parseSync` 做薄包装解包 `org.json` 并委派给 `PreviewHudWireRules` |
| `android-control/.../PreviewHudGeometry.java`（新建，纯 Java） | 四向旋转坐标/矩形映射（与 `DisplayRotationMatrix` 对齐）、短边钳位缩放系数、大框/滚动容器判据、按键胶囊最大宽度计算 |
| `android-control/.../PreviewHudTracker.java`（新建，纯 Java） | `(serviceInstanceId, id, seq)` 去重与原地演化、旋转/代次变化清渲染表且保留有界去重水位（防往返旋转重播）、TTL/淡出、空间 3 条与按键 1 条上限 |
| `android-control/.../PreviewSyncCadence.java`（新建，纯 Java） | 纯 Java 封装 `250ms`/`1000ms` 节拍判据与 `80ms` 尾沿合并唤醒时间计算，供 `ControlService` 调用与 JVM 直测 |
| `android-control/.../PreviewHudView.java`（新建） | 纯本地非交互透明绘制 `View`，支持 8 类动作、目标框、预瞄准、红/琥珀失败高亮、顶部正向限宽按键胶囊与双层高对比描边 |
| `android-control/.../overlay_preview.xml`、`activity_virtual_display_preview.xml` | 在 `TextureView` 同级上方、`preview_size_hint`/`preview_resize_handle` 下方加入 `PreviewHudView` |
| `android-control/.../ControlApplication.java`、`ControlService.java`、`VirtualDisplayPreviewOverlay.java`、`VirtualDisplayPreviewActivity.java` | `ControlApplication` 持有共享 `PreviewHudTracker` 与桥接输入唤醒订阅（`ControlState` 不增 `previewHud` 字段）；`ControlService` 在 `revision >= lastRevision` 馈入追踪器、接入 `PreviewSyncCadence` 与 `lastNotificationSummary` 通知去重；`VirtualDisplayPreviewActivity.replaceCanvas()` 保留 `indexOfChild(oldCanvas)` 回插避免遮盖 `PreviewHudView`；两个预览出口把当前 `Descriptor` 与 `sinkId` 绑定给 `PreviewHudView` |
| `android-control/.../AppShizukuBridge.java`、`SelfDeployShizuku.java` | `AppShizukuBridge.java:445` 鉴权通过后对虚拟屏 `input`/`gesture` 派发前后非阻塞触发只读同步唤醒通知（不改变桥接协议与执行门禁） |
| `android-control/test.ps1` 及 `android-control/tests/...` | 注册上述新增纯 Java 源文件及单测（含 `PreviewOverlayLayoutTest` 扩展验证双布局 z 序与 `replaceCanvas` 索引守卫） |
| `android-control/test-target/app/src/main/java/com/mobileuse/probe/HudFixtureActivity.java`（新建）及 `AndroidManifest.xml` | 探针 App 受控验证夹具页：含 8 类动作带边框靶点、`shift_target` 重验失败触发、遮挡静态失败、提交自动禁用 `partial` 触发、`r=0/1/3` 方向切换与 API 36 `OnBackInvokedCallback` 拦截 `BACK` |
| `docs/*.md`（见 §6.5） | 同步契约号 `62`/发行号 `0.86.0`、`preview_hud` 协议与隐私红线、预览 HUD 与活跃同步节拍说明 |

### 6.2 配置与取值

所有取值均为服务端/控制 App 固定策略常量，不暴露为工具请求参数或用户配置项：

| 常量 | 取值 | 依据 |
| --- | --- | --- |
| `MaxPreviewHudEvents` | `8` 条 | 覆盖单拍内复合 `text` + 连续短操作突发，总 JSON 载荷 < 2 KiB |
| 活跃预览同步节拍 | `250ms`（非活跃/不可见/失鲜仍 `1000ms`） | 控制预瞄准、无点击 `text` 与重验失败延迟 ≤ 250ms，空闲零增加 |
| 桥接输入唤醒节流 / 后置补拍 | `80ms` 尾沿合并 / `+40ms` | 派发期 ~10–30ms 拉到 `active`，短 `tap` 补拍在 `max(now+40, last+80)` 收割 `succeeded` 不被误杀 |
| `pinch` 视觉时长 | `450ms`（物理注入 `320ms`，`ShizukuGestureRules.java:58-59`） | 略长于物理注入，便于小窗肉眼分辨双指展开/收拢方向 |
| 缩放钳位区间 | `s = clamp(min(wDp,hDp)/320, 0.45, 1.0)` | 适配全屏页（~340dp）到最小小窗（96dp 竖 / 64dp 横） |
| 空间同屏上限 / 按键上限 / 水位容量 | `3` 条 / `1` 条 / `64` 条 | 避免快点叠成满屏涂鸦，新按键即时替换，往返旋转不重播 |
| 大框去填充阈值 | `rectArea > 0.60 * screenArea` 或 `kind == "scroll"` | 防止全屏容器/滚动列表蒙上色罩遮挡视频内容 |
| 停留淡出总时长 | 成功 `1200ms`（450+750）；失败/未确认/部分 `1800ms`（1000+800）；未终态兜底 `8000ms` | 成功干脆不挡画面，失败多留半秒看清卡点，异常断链不永驻 |

### 6.3 日志与可观测性

- **严格遵守 `AGENTS.md` #10（日志白名单）**：不新增任何包含坐标、矩形、目标标签或按键字符的事件日志与 `DiagnosticLog` 字段；HUD 仅存在于服务内存与回环 `/v1/control/sync` 响应中。
- **排障可观测性**：既有 `act` 阶段/错误日志与控制同步健康日志不变；严格解析失败沿用既有 `invalid_response` 诊断路径。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（`AGENTS.md` #1） | **保持**：全部 HUD 事实由 `internal/engine` 单一产出，控制 App 只做本地投影与绘制，不推导动作或持有第二份状态 |
| STOP 不等待（`AGENTS.md` #2） | **保持**：`STOP` 在 `e.mu` 内同步清空 `e.session.hudEvents`，App 本地 `stopPending` 立即清空 `PreviewHudTracker` 并取消 `pendingPreviewWake`；活跃唤醒绝不阻挡或进入 `stopWorker` |
| 单向消费与提交条件化（`AGENTS.md` #3/#4） | **保持**：通过 `workAuthorizedLocked` / `workAuthorizedIgnoringDeadlineLocked` 与 `hudSessionLiveLocked` 双重守卫，已撤权工作无法写入迟到 HUD 记录；不改变 `O` 认领与静态拒绝语义 |
| 状态锁短小（`AGENTS.md` #5） | **保持**：HUD 环缓冲操作为 O(8) 纯内存读写，零 I/O |
| 事实分层（`AGENTS.md` #8） | **保持**：HUD 按主动作确认的 `executed` / `not_executed` / `uncertain` / `partial` 展示，不因后观察失败改判 |
| 预览严格只读与零侵入 | **保持**：`PreviewHudView` 叠在预览 `TextureView` 的兄弟 View 层（含 `replaceCanvas` 索引守卫），不触碰虚拟屏 Surface、`VisualGlSampler` 或任何输入注入通道，且 `onTouchEvent` 恒返回 `false` |
| 日志/消息/隐私边界（`AGENTS.md` #10/#14） | **保持**：`preview_hud` 不含节点文本、输入正文、命令正文或明文按键；编译期隔离于 `ControlState` 之外，绝不进入 `UiSnapshot`、首页文案、「运行详情」、「复制摘要」、`eventlog`、`DiagnosticLog` 与 `recovery-ledger.json` |

### 6.5 契约与文档影响

- **契约变化**：`release/versions.json` 升级至 `release_version: "0.86.0"`、`contract_version: 62`、`android_version_code: 91`（由 `scripts/generate-version.ps1` 生成四处常量）。`/api/*` 与 MCP 工具契约不变；`/v1/control/sync` 响应顶层新增必填数组 `preview_hud`。
- **需同步的 `docs/`（共 12 份，全仓核对）**：
  - 核心行为与协议：`docs/control-protocol.md`（修订“控制视图不含原始坐标”条款，明确 `ControlView`/`ControlWork`/文案/摘要/日志仍禁含坐标，仅顶层 `preview_hud` 承载预览画布专用有界几何与脱敏键名；补充活跃预览 250ms 节拍与桥接输入唤醒说明）、`docs/phone-operations.md`（预览 HUD 展示规则、横竖屏与小窗行为、文案/摘要红线边界）、`docs/architecture.md`（版本/契约与预览只读叠加边界）、`docs/interface.md`（契约 `62` 与第 `548` 行 `/v1/control/sync` 响应顶层成员补充 `preview_hud`）、`docs/quickstart.md`（预览能力说明与契约 `62`）；
  - 版本与契约引用全量对齐：`docs/benchmark.md`、`docs/client.md`、`docs/integration.md`（4 处契约头 `61 → 62`）、`docs/maintenance-evidence.md`、`docs/mcp.md`、`docs/release.md`、`docs/runbook.md`。
- 涉及 `docs/` 变更，实现提交前须通过 `AGENTS.md` #15 独立只读文档审计并取得 `clean` 结论。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

- 在悬浮小窗与全屏预览页实时直观展示 AI 全部 8 类 `act` 操作的空间落点、轨迹、双指路径、目标控件/容器框与脱敏按键；
- 提前在 `revalidate` 阶段通过淡蓝预瞄准框呈现 AI 正在确认的目标，并在重验失败/静态遮挡/提交降级 `partial` 时以红/琥珀虚线高亮精确定位卡点；
- 在虚拟屏竖屏、`r=1`/`r=3` 横屏（含全屏页 90° 横躺画布）与小窗自由缩放（`96–280dp`、横屏 `64dp` 矮窗）下均保持精准对齐与清晰可读；
- 零侵入虚拟屏真实画面、截图、节点树与视觉采样。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 主屏共享模式（`mode="primary"`）不显示操作轨迹 | 主屏共享没有控制 App 预览画布；若在主屏叠系统悬浮层会污染主屏截图、视觉采样并干扰人机共享，因此显式排除在范围外 |
| 缺乏合法屏幕几何的静态拒绝（如 `node_not_found`、坐标越界、观察过期）画布无红框 | 引擎无法也不应为不存在于当前屏幕的目标伪造坐标，此类拒绝仍由顶/底栏错误状态表达 |
| 无点击快轨 `text` 或纯 `revalidate` 失败存在至多 ~250ms 呈现延迟 | 这两类路径不经 `AppShizukuBridge` 派发 `input` 命令，依赖活跃预览的 250ms 同步拍而非毫秒级桥接唤醒；不为此新增常驻推送通道 |
| 被测 App 自身在派发瞬间高速滚动或动画移位导致目标框相对新画面略有错位 | 目标框反映的是引擎重验通过那一帧的真实目标位置（AI 确实瞄准了该位置），本方案只跟踪 `act` 几何，不做视频帧光流追踪 |
| 极快连点（>3 步/秒）时更早的轨迹会提前淡出淘汰 | 同屏上限锁定 3 条空间轨迹与 1 条按键胶囊，优先保证最新操作清晰不糊画面 |

### 7.3 成本

- **服务端**：每次 `act` 多 2–3 次 `O(8)` 内存写锁（微秒级），无新增设备 I/O、无磁盘落盘、无额外日志；`preview_hud` 序列化每拍至多 ~1.5 KiB。
- **控制 App**：仅当用户**主动开启且当前正在观看虚拟屏预览、且会话活跃亮屏新鲜**时，本机回环 `/v1/control/sync` 由 1 req/s 临时升至 4 req/s（另加单次触控派发的尾沿合并唤醒，且常驻通知文案去重不额外触发系统通知）；Canvas 仅在动画活跃期（单步 ~1.2–1.8s）以屏幕刷新率绘制轻量矢量图元，静止期零绘制。预览关闭、收起或息屏后成本完全归零。

---

## 8. 验证计划

### 8.1 单元测试

| 模块与用例 | 期望 |
| --- | --- |
| `internal/protocol` 编码与校验测试 | `preview_hud` 空数组编为 `[]`；8 类 `kind`、6 类 `stage`、越界坐标、空矩形、单边 `from`/`to`、非手势带 `from`/`to`、`key` 违反封闭文法（明文字符、逆序修饰键、`CTRL+HOME`、`PASSWORD` 等）或携带坐标等非法组合全部拒绝编码；**反向对照**：注释掉校验分支后非法载荷用例必失败 |
| `internal/engine` HUD 发射与边界测试 | 覆盖 8 类 `act` 完整演化（`aim → active → succeeded`）、`text` 无点击快轨 + `submit_ref` + `ENTER`（含 `ENTER` 前置重验失败零派发直出 `partial` 且不闪 `active`、坐标 `text` 与 `planTextSubmitRef` 静态失败归因）、`revalidate` `target_changed` 原地翻红、`work.Deadline` 到期走 `workAuthorizedIgnoringDeadlineLocked` 正常收口终态、`ControlView.revision` 不因 HUD 变动而递增、静态 `no_safe_point` 发射、无几何 `node_not_found` 不发射、`primary` 模式恒 `[]`、超过 8 条环形淘汰、逻辑几何变更/`STOP`/`end`/`display_lost`/过期会话立即清空且迟到工作不可发布；验证 `eventlog` 与 `Ledger` 零坐标泄露；**反向对照**：去掉 `workAuthorizedLocked`/`workAuthorizedIgnoringDeadlineLocked` 守卫后 STOP 后迟到写入测试必失败 |
| Android JVM `PreviewHudGeometryTest` | 锁定 `SINK_PIP`（`r=0/1/2/3`）与 `SINK_ACTIVITY`（`r=0/1/2/3`）点/矩形映射与 `DisplayRotationMatrix` 数学互逆（含 `r=1` `(1-ly,lx)` 与 `r=3` `(ly,1-lx)`）；锁定缩放系数 `s` 钳位（96dp/168dp/340dp/64dp 横窗）、长按键胶囊限宽与 >60% 大框/滚动容器判据；**反向对照**：把 `SINK_ACTIVITY` 的 `r=1` 改成恒等映射后断言必失败 |
| Android JVM `PreviewHudTrackerTest` | 锁定 `(id, seq)` 去重（重复心跳不重播）、原地阶段升级、3 条空间上限与 1 条按键替换、`1200ms`/`1800ms` 淡出与 `hasActiveItems` 归零、`serviceInstanceId` 切换 / `!fresh` / `stopPending` / `generation` 变更 / `rotation` 变更立即清渲染表，且同实例 `r=0 → r=1 → r=0` 往返旋转**不重播**旧轨迹 |
| Android JVM `PreviewHudWireRulesTest` + 结构守卫测试 | 纯 JDK 直测 `PreviewHudWireRules`：覆盖合法与全部非法载荷（未知键、`null`、非整型数值、超 8 条、越界坐标、非法 `key` 文法、互斥字段）；验证 `UiSnapshotCodec.snapshotJson` / `runtimeSummary` 及 `ControlState` 零 HUD 字段泄露；扩展 `PreviewOverlayLayoutTest` 锁定双预览 XML 中 `PreviewHudView` 位于 `TextureView` 上方、`preview_size_hint`/`preview_resize_handle` 下方，以及 `VirtualDisplayPreviewActivity.replaceCanvas()` 保留索引插入 |
| Android JVM `PreviewSyncCadenceTest` | 锁定 `250ms` 仅在“预览可见 + 虚拟屏活跃 + 亮屏 + 新鲜 + 非 STOP”生效，任一条件不满足即回落 `1000ms`；锁定 `80ms` 尾沿合并使短 `tap` 的 `+40ms` 后置补拍推迟执行而不丢弃，以及通知文案去重逻辑 |

全量测试按 `AGENTS.md` #24 在代码与文档收敛后由主代理集中执行：`./scripts/generate-version.ps1 -Check`、`./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1`、`./android-control/test.ps1`、`GOEXPERIMENT=jsonv2 go vet ./...` 与 `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`。

### 8.2 实机 / 系统级（发布交付与探针 App 闭环）

按 `AGENTS.md` #19 与 #26，由主代理亲自完成三项交付与实机验证（实机密钥从对应 Windows 环境变量读取，绝不回显或落库）：

1. **双端构建、清单核验与覆盖安装**：
   - 干净实现提交后运行 `./scripts/build-release.ps1` 与 `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`；
   - 运行 `./scripts/build-host-tools.ps1` 与 `./scripts/build-host-tools.ps1 -VerifyOnly` 替换 Windows 主机 `build/mcp-probe.exe`；
   - `adb install -r build/release/control.apk` 同签名覆盖安装（保留 `firstInstallTime` 与私有数据），确认 `/health` 返回 `0.86.0` / `contract_version="62"` 且 `status` 返回 `can_start=true`；
   - 通过双端口 `adb forward` 以新构建 `build/mcp-probe.exe` 独立验证手机 HTTP MCP 闭环（临时配置写于仓库外、用后删除）；依赖 Agent 的配置与重连由用户自行处理。
2. **探针 App（`com.mobileuse.probe` / `HudFixtureActivity`）全量实机 HUD 闭环**：
   - 通过 `./scripts/build-probe.ps1` 构建并安装 `probe.apk`，在虚拟屏启动 `com.mobileuse.probe/.HudFixtureActivity`（页内注册 API 36 `OnBackInvokedCallback` 拦截 `BACK` 防止退页）；
   - **悬浮小窗（`SINK_PIP`）验证**：开启「虚拟屏实时预览」，主机脚本依次执行 `tap`（ref + 坐标）、`long_press`、`scroll`、`swipe`、`double_tap`、`pinch`（`expand`/`contract`）、`text`（未聚焦+`submit_ref`、已聚焦无点击+`ENTER`、写入后提交自动禁用触发 `partial`）、`key`（`BACK`/`A`→`CHAR`/`1`→`DIGIT`/`CTRL+C`）、重验失败（`shift_target` 触发 `409 target_changed`）、静态遮挡失败（`422 no_safe_point`），以及切至横屏 `r=1` 与反向横屏 `r=3` 复验动作对齐与中途旋转清零；同步抽查最小/大档缩放清晰度；
   - **独立全屏预览页（`SINK_ACTIVITY`）验证**：因 `VirtualDisplayPreviewActivity` 为 `exported="false"`，由用户在主屏点击首页预览卡片进入全屏页后，主机脚本自动复跑竖屏与横屏 `r=1`/`r=3` 核心动作 + 失败高亮 + `key` 胶囊，验证 90° 横躺画布上目标框/点/箭头精准对齐且顶部按键胶囊保持水平正向；
   - **客观留证与零侵入对照**：在 `long_press`（700ms）、成功停留期（~1.2s）及失败停留期（~1.8s）内，并行 `adb exec-out screencap -p` 抓取主屏截屏至仓库外临时目录核对像素对齐；同步在 HUD 绘制瞬间调用虚拟屏 `snap`，确认虚拟屏截图与节点树中**零 HUD 残留**；复核「运行详情」「复制摘要」与 `diagnostics.log` 零坐标/明文泄露。
   - **验收指标**：全部 8 类动作与 3 类异常高亮均在实机主屏截屏中观测到且与探针靶点边框吻合；`r=0/1/3` 在两个预览出口无错转；中途旋转与 `STOP` 后 1 帧内清零；虚拟屏 `snap` 零污染；独立 `mcp-probe.exe` `RESULT PASS`。

### 8.3 记录

归档时写入 `maintenance/verification/preview-action-hud.md`，开头声明是否涉及实机，并严格区分**已实现 / 已单测 / 已实测**以及**磁盘替换 / 独立进程验证 / 依赖方切换（用户处理）**，附上实现提交 hash、构建清单核验结果、实际命令、探针闭环现象与任何未覆盖项及原因（原始截屏不入库）。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 架构路线 | 路线 B：引擎唯一权威投影，通过 `/v1/control/sync` 顶层 `preview_hud` 下发，编译期隔离于 `ControlState`/`ControlView` 之外 |
| 开关策略 | 不增独立开关，默认跟随「虚拟屏实时预览」开启 |
| 适用屏幕 | 仅 `virtual` 模式的悬浮小窗与独立全屏预览页；`primary` 模式恒输出 `[]` |
| 展示内容 | 全部 8 类 `act` 空间手势/操作 + 目标控件/滚动容器框 + `revalidate` 预瞄准 + 失败（红）/未确认与部分完成（琥珀）虚线高亮 + 顶部脱敏按键胶囊 |
| 全屏页横屏按键朝向 | `r=1/3` 时保持与预览页顶/底栏一致的水平正向，居中置于画布顶部并限宽防溢出 |
| 缩放与防乱策略 | 按画布短边钳位缩放（`s ∈ [0.45, 1.0]`）、大框（>60%）及 `scroll` 容器去填充改细边/四角标、空间最多 3 条、按键最多 1 条、成功 1.2s / 失败 1.8s 淡出、不叠长报错文字 |
| 实机验证载体 | 在 `com.mobileuse.probe` 新增受控 `HudFixtureActivity` 跑完整实机闭环 |

### 9.2 未决

无悬空未决项。若实施阶段实机设备缺少可用环境或用户调整当次发布交付范围，按用户指示在验证记录与 §11.2 如实注明。

---

## 10. 实施顺序

1. **版本与协议层（Go + Java 纯规则）**：先改 `release/versions.json` 并运行 `./scripts/generate-version.ps1`；实现 `internal/protocol/preview_hud.go` 与 `AppSyncResponse.PreviewHUD` 及协议单测（含反向对照）。
2. **引擎侧 HUD 发射（Go）**：实现 `internal/engine/preview_hud.go`，接入 `control.go`、`act.go`、`act_recovery.go`、`text_submit.go` 各出口与撤权/几何变更清零，补齐引擎单测（含反向对照与日志/账本零泄露断言）。
3. **Android 纯 Java 核心与解析（可与步骤 2 后半并行）**：实现 `PreviewHudWireRules.java`、`PreviewHudGeometry.java`、`PreviewHudTracker.java`、`PreviewSyncCadence.java` 并注册进 `android-control/test.ps1`，补齐全部纯 JVM 单测（含反向对照、布局与 `replaceCanvas` 守卫及 `UiSnapshotCodec` 零泄露测试）。
4. **Android 视图与唤醒接入**：实现 `PreviewHudView.java`，接入 `ServiceClient.java`、`overlay_preview.xml`、`activity_virtual_display_preview.xml`、`VirtualDisplayPreviewOverlay.java`、`VirtualDisplayPreviewActivity.java`（含 `replaceCanvas` 保留索引）、`ControlApplication.java`、`ControlService.java`（含 `revision >= lastRevision` 消费与通知文案去重）、`AppShizukuBridge.java`、`SelfDeployShizuku.java`。
5. **探针 App 验证夹具**：新增 `HudFixtureActivity.java`（含 `OnBackInvokedCallback`）并注册到 `android-control/test-target/app/src/main/AndroidManifest.xml`。
6. **文档同步、全量测试与独立审查/审计**：更新 §6.5 所列全部 12 份 `docs/` → 代码与文档收敛后由主代理集中运行全部全量测试脚本与构建检查 → 交独立只读 subagent 分别完成实现审查与文档审计（审计期间不改 `docs/`），处理发现项并复检至 `clean`（若有改动按门禁补跑必要测试与复审）。
7. **提交实现、双端发布构建与实机闭环**：提交实现与 `docs/` → 干净工作树构建并核验 `build/release/manifest.json` 与 `build/host-tools-manifest.json` → 替换 Windows `build/mcp-probe.exe` → 同签名覆盖安装 `control.apk` → 双端口独立 `mcp-probe.exe` 验收 → 构建安装 `probe.apk` 跑通 `HudFixtureActivity` 悬浮小窗 + 全屏预览页全量实机闭环。
8. **归档提交**：移动提案至 `maintenance/proposals/implemented/preview-action-hud.md`、重写相对链接并核验无断链、补 §11 与 `maintenance/verification/preview-action-hud.md`（及视需要更新 `maintenance/status.md`），独立提交。

---

## 11. 实现结果

实现提交：`61cf89ab430d8e75cba524c511c55cf6c2edab1e`（主实现与正式文档）、`1eb4496124babbb0daa37e455ff6a5a7a69dadbe`（实机复核发现的 `no_safe_point` 零值落点过滤与矩形中心徽标修复）。实现与验证记录：[preview-action-hud.md](../../verification/preview-action-hud.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 单一版本源升版 `0.86.0` / 契约 `62` / `versionCode 91` | `release/versions.json` 及 `scripts/generate-version.ps1` 生成的 `internal/protocol/version_generated.go`、`GeneratedVersion.java`、`strings_version.xml`、`AndroidManifest.xml` |
| `/v1/control/sync` 顶层必填数组 `preview_hud` 与严格编解码校验 | `internal/protocol/preview_hud.go`、`internal/protocol/responses.go`、`internal/protocol/preview_hud_test.go`、`internal/protocol/control_wire_test.go` |
| 引擎内存 HUD 环缓冲、8 类 `act` 状态演进、锁内守卫、几何/撤权清零与零泄露隔离 | `internal/engine/preview_hud.go`、`internal/engine/engine.go`、`internal/engine/control.go`、`internal/engine/act.go`、`internal/engine/text_submit.go`、`internal/engine/preview_hud_test.go` |
| Android 纯 Java 线协议校验、四向几何映射、去重/往返旋转防重播追踪器与 250ms/80ms 尾沿合并节拍 | `PreviewHudWireRules.java`、`PreviewHudGeometry.java`、`PreviewHudTracker.java`、`PreviewSyncCadence.java`、`android-control/test.ps1` 及 `PreviewHud*Test.java`、`PreviewSyncCadenceTest.java`、`PreviewOverlayLayoutTest.java` |
| 非交互透明 `PreviewHudView`、双预览出口挂载与 `replaceCanvas` 索引守卫、编译期隔离、`revision >= lastRevision` 消费、桥接派发唤醒与通知去重 | `PreviewHudView.java`、`overlay_preview.xml`、`activity_virtual_display_preview.xml`、`ServiceClient.java`、`ControlApplication.java`、`ControlService.java`、`VirtualDisplayPreviewOverlay.java`、`VirtualDisplayPreviewActivity.java`、`AppShizukuBridge.java`、`SelfDeployShizuku.java` |
| 探针 App 受控实机夹具（8 类靶点、`shift_target`、独立 `PopupWindow` 遮挡、`text` 自动禁用 `partial`、`r=0/1/3` 与 API 36 `BACK` 拦截） | `android-control/test-target/app/src/main/java/com/mobileuse/probe/HudFixtureActivity.java`、`android-control/test-target/app/src/main/AndroidManifest.xml` |
| 12 份正式文档与双语 README 契约同步（独立只读文档审计 `CLEAN`） | `docs/architecture.md`、`benchmark.md`、`client.md`、`control-protocol.md`、`integration.md`、`interface.md`、`maintenance-evidence.md`、`mcp.md`、`phone-operations.md`、`quickstart.md`、`release.md`、`runbook.md`、`README.md`、`README.zh-CN.md` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| `internal/engine/act_recovery.go` 未改动 | 重验失败与恢复后的 HUD 状态结算均已在 `internal/engine/act.go` 与 `internal/engine/preview_hud.go` 完整覆盖，`act_recovery.go` 无需新增改动。 |
| 静态拒绝零值点过滤与无落点徽标居中（`1eb4496`） | 首轮实机截屏核对发现 `422 no_safe_point` 时 `planStaticTapRef` 返回非空 `tapPlan`（`strategy=tapModeRejected`、`x=0,y=0`），导致 `×` 徽标落在画布左上角 `(0,0)`；已在 `preview_hud.go` 过滤 `tapModeRejected` 并以先红单测锁定，同时调整 `PreviewHudView.badgeAnchor()` 在无 `point`/`to` 时居中落于 `mappedRect` 内，复测截屏确认居中对齐。 |
| `README.md` / `README.zh-CN.md` 契约头同步 | 额外将首页双语 README 中的 HTTP 直连示例 `X-Mobile-Use-Contract` 从 `60` 同步至 `62`，消除全仓文档漂移。 |
| 横屏 `r=1`/`r=3` 跨 `x=1264` 节点实机现象 | 实机发现底层既有 `uiautomator` 节点树在虚拟屏横屏下对跨 `x=1264` 的节点会把 `bounds.right` 截断至 `1264`（HUD 如实绘制了引擎收到并实际点击的坐标）；属既有 `u2` 行为，不改入本次范围。左右半屏未跨界靶点（`HUD Tap Target`、`HUD Pinch Zone`、`HUD Double Tap Target`）实机截屏均已确认在悬浮小窗与全屏预览页精准对齐。 |
| `96dp` 极窄小窗手动拖拽、`rotation=2` 与非 root `diagnostics.log` 直读 | 未单独采集真机截屏/私有日志（非 root 正式签名包不开放 `run-as`）；缩放钳位、窄胶囊限宽截断、四向矩阵 `r=2` 与日志/快照零泄露已由 `PreviewHudGeometryTest`、`PreviewHudTrackerTest`、`PreviewOverlayLayoutTest` 与引擎单测覆盖。 |
| 外部 Agent 宿主配置与重连 | 按 `AGENTS.md` #19 由用户自行处理，本次未修改外部宿主配置。 |

---

## 附：本提案不改变的事项

- Agent `/api/*` 14 工具的请求/响应 JSON 结构、错误码体系、MCP 工具目录及指纹不变；
- 独立 `POST /v1/control/stop` 端点不校验普通契约版本，不等待同步、设备工作或清理；
- `ControlView`（`availability`/`session`/`work`/`last_work`/`cleanup`）及其 `revision` 计算规则、`ControlState`、首卡四段只读进度轨、`ControlCopy` 文案、`UiSnapshot` WebView JSON 与「复制摘要」不含任何 HUD 坐标；
- `PreviewPreference` 持久化键集合、小窗拖动/双击三档/缩放抓手交互以及预览只读属性不变；
- `VisualGlSampler`、虚拟屏 `Surface`、截图编码与节点树投影流程不做任何改动；
- 恢复账本 v5 与事件日志白名单格式不变，不新增持久化或日志敏感字段；
- `notify` 消息投递边界与已读隔离不变。
