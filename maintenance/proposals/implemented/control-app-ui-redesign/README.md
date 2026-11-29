# 提案总览：控制 App 现代化 UI 重设计、原生 STOP 兜底与悬浮窗视觉对齐

状态：已实现（实现提交 `2ca0b9de2a06cf54af755334691b8e4d9aff1751`，2026-11-29）。
基线提交：`b350f4206697f147c745ee40d3aee85a00c14c45`（分支 `master`，`2026-11-29`）。
实现与验证：[验证记录](../../../verification/control-app-ui-redesign.md)。
适用范围：控制 App（`android-control`，包名 `com.mobileuse.vnext`）主界面、消息中心、原生悬浮窗视觉对齐及 Android 构建链。
影响范围：`android-control/web/`（新增前端源码）、`android-control/app/src/main/`（`MainActivity`、WebView 壳/桥接/资产拦截/快照编解码与映射/主题逻辑与偏好、`StatusOverlay` 视觉资源、`AndroidManifest.xml`、`res/`）、`android-control/build.ps1`、`android-control/test.ps1`、`.gitignore`、`release/versions.json` 及生成文件、`docs/control-protocol.md`、`docs/phone-operations.md`、`docs/release.md`、`docs/runbook.md`。
契约（`/api/*` 字段与 `contract_version`）：不改变。`/api/*`、`/v1/control/sync`、`/v1/control/stop`、`contract_version`（保持 `37`）与工具目录指纹不变；随发行仅递增 `release_version`（`0.41.0` → `0.42.0`）与 `android_version_code`（`43` → `44`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`MainActivity.java`、`ControlService.java`、`ControlState.java`、`MessageCenterUi.java`、`StatusOverlay.java`、`android-control/build.ps1`、`release/versions.json`）。

---

## 0. 摘要与分册导航

本提案将控制 App 的主屏界面（主控制页、消息中心与详情、运行详情抽屉）由原生单列 `ScrollView` + `AlertDialog` 重构为运行在 Android 系统 `WebView` 内的 **React 19 + Vite + TypeScript + Tailwind CSS v4** 单页应用，同时保留原生 `ControlService`、虚拟屏执行链、原生冷启动/崩溃 0ms STOP 兜底、原生主屏共享确认框及四态 `StatusOverlay`（同步完成视觉对齐）。构建继续沿用 Windows 原生 Android SDK 工具链（`aapt2 → javac --release 8 → d8 → zipalign → apksigner`），不引入 Gradle、AndroidX 或 Kotlin。

| 分册 / 参考 | 职责 | 必须守住的边界 |
| --- | --- | --- |
| [01 界面架构、交互与悬浮窗视觉对齐](01-ui-and-overlay-design.md) | 视觉语言、三态主题偏好、异常优先首页、消息中心/详情、运行详情抽屉、Android 16 预测性返回、悬浮窗方案 B 对齐 | 控制界面仅驻留主屏；不新增 `/setup` 独立阻断页；主屏共享确认仍走原生弹窗；悬浮窗交互/防误触几何不变 |
| [02 WebView 壳、0ms STOP 兜底与桥接契约](02-webview-shell-and-bridge.md) | `MainActivity` 双层壳、冷启动/崩溃原生 STOP 遮罩、无 AndroidX 资产拦截器、CSP/WebSettings、`ControlNative`/`ControlUI` 契约与 `UiSnapshotCodec` | 不向 JS 暴露 `control_token`、`connection.json`、显示控制权或全量 1 MiB 消息正文；STOP 永远不等待 JS 或服务响应 |
| [03 构建流水线、验证计划与交付门禁](03-build-verification-and-delivery.md) | 文件清单、Vite 产物流向与干净工作树保障、APK 体积/内存边界、JVM/Web 单元测试与反向对照、实机闭环与发布三项交付、S0–S9 实施顺序 | 不写产物进源码树导致 `source_dirty`；仅改 `release/versions.json` 生成版本常量；`docs/` 提交前须通过独立只读审计 |
| [交互原型预览（设计参考）](preview/control-app-preview.html) | 已确认的手机视口交互与视觉参考（含 9 种状态预设、原生遮罩与四态悬浮窗联动） | 仅作 `maintenance/` 内实现参考，**不打包进 `control.apk`** |

---

## 1. 问题

### 1.1 现象与代价

1. **信息密度失衡与交互笨重**：当前主界面是单列 `ScrollView` 长列表（[activity_main.xml:1-93](../../../../android-control/app/src/main/res/layout/activity_main.xml#L1-L93)），将核心控制状态、4 段长篇本地状态说明（后台、通知、悬浮窗、停止）、7 个动作按钮、屏幕参数与服务连接信息纵向平铺。正常待命状态下，“消息中心”及连接详情等核心入口在常见手机视口下会被推到首屏折叠线以下，必须向下滚动才能看到。
2. **消息中心阅读体验受限**：基线 `MessageCenterUi.java:108-242`（已由本次实现删除）通过嵌套 `AlertDialog` 承载列表与全文详情，不支持“全部/未读”筛选与一键复制，且每次 `revision` 变化全量 `removeAllViews()` 重建行视图（`MessageCenterUi.java:153-176`）。
3. **视觉语言割裂且缺少深色模式**：[styles.xml:9-15](../../../../android-control/app/src/main/res/values/styles.xml#L9-L15) 固定继承 `Theme.Material.Light.NoActionBar` 与 `#FAFAFA` 背景，不支持深色模式；[StatusOverlay.java:93-98](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L93-L98) 与 `overlay_*.xml` 使用独立硬编码色值，和主界面无统一设计系统。
4. **Java View 代码迭代成本高**：主界面的任何现代排版、响应式抽屉、状态过渡或深浅色适配都要在无 AndroidX/ConstraintLayout 的原始 Java 8 View API 中手工编写与维护。

### 1.2 证据链

- 主界面布局与长列表平铺：[activity_main.xml:1-93](../../../../android-control/app/src/main/res/layout/activity_main.xml#L1-L93)、[MainActivity.java:251-325](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L251-L325)。
- 每次打开 App 自动启动后台（无需独立阻塞式 `/setup` 向导）：[MainActivity.java:116-118](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L116-L118)。
- 主屏共享必须由主屏原生确认对话框授权，外部 Intent/缓存/Agent 均不能授予：[MainActivity.java:27-30](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L27-L30)、[MainActivity.java:94-99](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L94-L99)、[PrimaryDisplayUi.java:11-32](../../../../android-control/app/src/main/java/com/mobileuse/vnext/PrimaryDisplayUi.java#L11-L32)。
- 现有独立双通知频道（`agent-control` 管后台与停止入口、`agent-messages` 管 Agent 消息通知）：[ControlService.java:50-56](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L50-L56)、[ControlService.java:138-149](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L138-L149)、[ControlService.java:702-709](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L702-L709)。
- 本地消息上限为 256 条、UTF-8 正文总计 1 MiB（`1 << 20`），已读状态仅保存在本机 `files/messages.json`：[MessageList.java:16-17](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MessageList.java#L16-L17)、[MessageStore.java:22-33](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MessageStore.java#L22-L33)。
- 现有原生 SDK 构建链为 `aapt2 → javac --release 8 → d8 → zipalign → apksigner`：[android-control/build.ps1:11-110](../../../../android-control/build.ps1#L11-L110)；纯 JVM 测试入口为 [android-control/test.ps1:1-40](../../../../android-control/test.ps1#L1-L40)。
- 发布清单要求源码树干净（忽略 `build/` 与 `.state/`）：[scripts/build-release.ps1:191-221](../../../../scripts/build-release.ps1#L191-L221)。

### 1.3 为什么直觉会出错

1. **为什么不直接引入 Jetpack Compose / Gradle**：引入 Kotlin + Gradle + AndroidX 会彻底替换现有秒级原生 SDK 工具链，并将 APK 体积由 104 KB 膨胀至数 MB，与仓库“原生工具链轻量构建、小包体、AI 友好的标准前端栈”目标背道而驰。
2. **为什么不保留独立 `/setup` 向导页**：实机日常使用中后台在 `onCreate` 自动启动且权限由部署预授（[MainActivity.java:116-118](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L116-L118)、[docs/runbook.md:102-103](../../../../docs/runbook.md#L102-L103)）。若因某一项权限被撤销而强制跳转 `/setup`，反而会在紧急时刻遮挡当前控制状态、STOP 按钮与消息入口。改为首页顶部按需浮出修复卡更安全且零阻塞。
3. **为什么不能用 AndroidX `WebViewAssetLoader` 或 `file://` 加载前端资产**：本仓库不引入 AndroidX，因此不存在 `androidx.webkit.WebViewAssetLoader`；若改用 `file:///android_asset/` 并开启文件访问权限，会扩大攻击面且易触发现代 SPA 路由与 ESM 模块 CORS 限制。正确做法是在 `WebViewClient.shouldInterceptRequest` 中实现不到百行的原生同源资源拦截器，映射虚拟源 `https://appassets.local/`。
4. **为什么消息列表不能一次把全量正文传给 WebView**：本地存储上限允许 256 条共 1 MiB 正文（[MessageList.java:16-17](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MessageList.java#L16-L17)）。每次状态变化或切页都通过 `evaluateJavascript` 传输 1 MiB JSON 会导致明显掉帧与 GC 抖动。改为列表只传元数据 + 单行摘要、详情页按 `id` 按需拉取全文，可彻底消除桥接阻塞。
5. **为什么 STOP 不能只放在 WebView 首屏**：系统 `WebView` 冷启动拉起 Chromium 渲染进程有百毫秒级延迟，且存在 `onRenderProcessGone` 异常退出风险。必须由原生壳先挂载带当前状态与 STOP 按钮的零延迟兜底遮罩，待 JS `pageReady()` 回调后再无缝切至 WebView。

---

## 2. 目标与非目标

### 目标
1. 以 **React 19 + Vite + TypeScript + Tailwind CSS v4** 重写主屏控制界面与消息中心，呈现“冷静仪表盘”极简仪器风格，支持 `跟随系统 / 浅色 / 深色` 三态切换。
2. 首页采用**异常优先**信息架构：系统正常时将“系统就绪”收拢为紧凑单行条，异常时顶部动态浮出单点修复卡；详情收进底部抽屉；底部 STOP/启动栏固定可达。
3. 提供原生**冷启动与 WebView 故障 0ms STOP 兜底**，并保持主屏共享必须经过原生 `AlertDialog` 授权的边界。
4. 保持原生 `StatusOverlay` 四态交互与防误触几何不变，实现与主界面统一的视觉对齐（方案 B）。
5. 保持零 Gradle/AndroidX/Kotlin 与干净源码树，完整通过 JVM/Web 单元测试、适配后的实机验收闭环与整组发布门禁。

### 非目标
1. **不做**虚拟屏实时画面预览（`VirtualDisplayHost` 的 `ImageReader` 继续仅排空帧）。
2. **不改**为 WebView 悬浮窗或自定义 Web 通知；`StatusOverlay` 保持原生窗口，通知保持 `Notification.Builder`。
3. **不改变** `/api/*`、`/v1/control/sync`、`/v1/control/stop`、`contract_version`（保持 `37`）与工具目录指纹。
4. **不改变** `ControlService`、`VirtualDisplayHost`、`RootDisplayConnection`、`RootDisplayMain` 的会话、O/P、STOP 与显示执行权威。
5. **不提供**消息删除/清空入口，**不向服务端或日志上报**消息正文、已读状态或 `control_token`。
6. **不把**控制界面投放到虚拟屏，**不修改**基线 [ControlState.java:380](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L380) 与 [docs/control-protocol.md:201](../../../../docs/control-protocol.md#L201) 既有的 `"终止进程"` / `"强制停止应用"` 文案差异（维持各自既有定义）。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 原生 View 小修 | 保留 `activity_main.xml` 与 `MessageCenterUi` 弹窗，仅调整颜色、间距与补 `values-night` | 改动最小；但现代抽屉动效、状态排版、复杂响应式列表仍受限于原生无 AndroidX View API，后续样式迭代效率低 | 视觉仍显零碎，消息中心受限于 `AlertDialog` 视野与交互局限 |
| R2 Jetpack Compose | 引入 Kotlin、Gradle、Compose BOM 与 Material3 | 需重写整个 Android 构建体系，引入数十个外部 AAR 依赖与数 MB 运行时，APK 体积暴增 | 破坏仓库轻量原生 SDK 工具链约束，构建与离线依赖复杂度大幅上升 |
| R3 本提案（System WebView + React 19 + 原生兜底 + 悬浮窗方案 B） | WebView 承载 React 19 + TS + Tailwind v4 SPA；原生壳承担资产拦截、0ms STOP 遮罩、主屏 `AlertDialog` 与权限；`StatusOverlay` 同步做 `OverlayPalette` 视觉对齐；保持原生 SDK 构建链 | 需在 `android-control/build.ps1` 增加 Vite 构建步骤并维护一套薄 JS/Java 桥接契约；构建主机需具备 Node 24 / pnpm 11 | 若系统 WebView 异常或冷启动慢，无兜底会延迟 STOP；已通过“原生 0ms STOP 遮罩 + 严格资产拦截 + 纯 JVM 桥接测试”消除 |

**选择理由**：R3 在不破坏仓库原生 SDK 工具链与轻量包体原则的前提下，一步到位解决了界面现代化、深浅色同步、消息分页按需加载与可读性问题；同时通过原生兜底遮罩与严格权限隔离守住了 STOP 优先与安全边界。

---

## 4. 工程不变式与共同边界

| 约束来源 | 本提案中的落实方式 |
| --- | --- |
| `AGENTS.md` #1 唯一权威 | `ControlService` 与 `engine` 仍是唯一权威；JS 只消费只读 `UiSnapshot` 并提交固定动作请求，不保存任何执行状态、显示代次或会话权威 |
| `AGENTS.md` #2 STOP 不等待 | `ControlNative.requestStop()` 直接发往 `ControlService.ACTION_STOP`；原生冷启动/崩溃遮罩保证 WebView 未就绪或挂掉时仍 0ms 可停 |
| `AGENTS.md` #10 日志白名单 | `DiagnosticLog` 仅允许新增受控 WebView 异常枚举事件（如 `control.webview.render_gone`），禁止记录消息正文、URL、JS 报错原文或 Throwable 字符串 |
| `AGENTS.md` #13 单一版本源 | 仅修改 `release/versions.json`（`0.41.0 → 0.42.0`、`android_version_code: 43 → 44`、`contract_version` 维持 `37`），所有常量由 `scripts/generate-version.ps1` 生成 |
| `AGENTS.md` #14 消息边界 | `requestMessages()` 与 `requestMessageDetail(id)` 仅在 App 进程内读取 `MessageStore`；已读仍仅落本机 `files/messages.json`，不进入 `DiagnosticLog`、同步请求或运行摘要复制 |
| `AGENTS.md` #15 文档审计门禁 | 实施同步更新 `docs/` 后，提交前必须由独立只读 subagent 审计并取得 `clean` 结论 |
| `AGENTS.md` #19 发布交付默认范围 | 实施阶段完成：整组清单构建与核验、手机覆盖部署（保留 App 私有数据含手机 MCP）、最小实机闭环、同提交 Windows 主机工具替换与独立探针双路验证 |
| `PrimaryDisplayUi` 约束 | `MainActivity` 所有生命周期（含 `onConfigurationChanged`）继续强制校验 `Display.DEFAULT_DISPLAY`，绝不把控制界面放到虚拟屏 |

---

## 5. 提案审阅记录

- **审阅方式**：由独立、只读 `research` subagent（角色 `Proposal Reviewer`，会话 `1cf06393-3dc3-4bce-9255-e99aac8557f3`）对照基线 `b350f4206697f147c745ee40d3aee85a00c14c45` 全量核对引用行号、流程合规、安全边界、纯 JVM/Android 测试环境与预览一致性。
- **首轮发现与处置**（全部采纳）：
  - **【严重】1（纯 JVM 测试隔离）**：由于 `android-control/test.ps1` 不引入 `android.jar` 与 `org.json`，将原直连 `ControlState`/`SharedPreferences` 的设计拆分为纯 Java 的 `UiSnapshotCodec`、`ThemeLogic` 与 Android 侧适配层 `UiSnapshotMapper`、`ThemePreference`（更新 `01`、`02`、`03`）。
  - **【严重】2（`serviceInstanceId` 与未读刷新链路）**：在 `UiSnapshot.connection` 补齐 `serviceInstanceId`，明确 `UiSnapshot.messages` 直接读取共享 `ControlApplication.messages()`，在 `!backgroundRunning` 时亦可在主线程直接重推未读快照并仅在服务运行时发 `ACTION_REFRESH`（更新 `02`）。
  - **【一般】1–5 与【建议】1–4**：补充 `POST_NOTIFICATIONS` 永久拒绝回退、`onResume`/`onRequestPermissionsResult` 主动重推、单一 `WindowInsets` 策略、故障态强制注销 `OnBackInvokedCallback` 与 `onRenderProcessGone` 重建全新 `WebView`、保留 `onCreate` 自动启动后台、`WebAssetPath` 编/解码态双重防穿越、`build.ps1` 清空 `build/web-assets/` 与 `tsconfig` 防脏树、`verify-m6.ps1` 逐行断点清单、整数秒 `ageSec`、`StatusOverlay` 传入新 `Configuration` 及保留 `stopPending` 禁用态、原生 `WebChromeClient` 抑制弹窗与 console 日志，并同步补全 `preview/control-app-preview.html` 抽屉 `最近任务` 与原生遮罩 `stopPending` 禁用态（更新 `01`、`02`、`03`、`preview`）。
- **复检结论**：审阅者对修订后全目录完成只读复检，返回 **`clean`**（无剩余阻断项）。本次审阅未修改任何产品代码或 `docs/`，状态仍为 `状态：提案，未实现。`。
- **审阅后用户拍板调整**：经确认，自契约 11（`4fc86cf`）起停更的旧验证脚本 `scripts/verify-m6.ps1` 已从仓库移除，本提案同步移除对该脚本的适配与执行条目，实机验收统一执行本提案 §8.2 的最小 UI 实机闭环与 `mcp-probe.exe` 双端独立探针。

---

## 11. 实现结果

实现提交：`2ca0b9de2a06cf54af755334691b8e4d9aff1751`（单提交，含代码、`docs/`、`release/versions.json` 与生成文件）。
验证记录：[control-app-ui-redesign](../../../verification/control-app-ui-redesign.md)。

### 11.1 已落地

| 提案条目 | 代码落点 |
| --- | --- |
| §0/§3 R3：React 19 + Vite + TypeScript + Tailwind v4 单页界面 | `android-control/web/src/{App,Home,Messages,RuntimeSheet,ui}.tsx`、`styles.css`、`bridge/{types,mock}.ts`；`pnpm-lock.yaml` 入库 |
| 01 §1.2 三态外观与跨表面同步 | `ThemeLogic.java`（纯 Java 归一化/`resolveDark`）、`ThemePreference.java`（`SharedPreferences("control_ui")`）、`values/styles.xml` + `values-night/styles.xml`、`App.tsx`（`config()` → `.dark` + CSS 变量） |
| 01 §2 三条路由 + 运行详情抽屉 + 异常优先首页 | `App.tsx`（history 路由、抽屉、幂等 `navigate`）、`Home.tsx`（修复横幅/英雄卡/模式双卡/就绪条/消息入口/触发行/固定 STOP 栏）、`RuntimeSheet.tsx` |
| 01 §2.2 消息中心与详情 | `Messages.tsx`、`ControlBridge.pushMessages/pushMessageDetail`、`MessageList.oneLineSnippet`（120 码点） |
| 01 §2.4 预测性返回 | `MainActivity.updateBackCallback/unregisterBackCallback`、`ControlBridge.setCanGoBack`、`App.tsx`（`back()` 返回是否消费） |
| 01 §2.5 无障碍 | 全部交互元素为 `<button>`/`role="button"`、受控中文标签原样渲染、`aria-live` 在主状态与连接 pill |
| 01 §3 悬浮窗视觉对齐（方案 B） | `OverlayPalette.java`（5 色调 × 2 主题 × `stopPending`）、`ControlTone.java`、`StatusOverlay.applyChrome/applyCompactChrome/applyStatusChrome`、`overlay_*.xml`、`values/colors_overlay.xml` |
| 02 §1 双层壳与 0ms STOP 兜底 | `activity_main.xml`、`MainActivity.loadWebView/onPageReady/presentReadyPage/onMainFrameError/onRendererExit/destroyWebView/showFallback/renderFallback`；回退层 STOP 直发 `ACTION_STOP` |
| 02 §1.3 生命周期、Insets、深链 | `MainActivity`（`configChanges`、单一 Insets 消费、`pendingNavigationRoute`、`onResume`/`onRequestPermissionsResult` 重采集）、`AndroidManifest.xml` |
| 02 §2.1/§2.2 资产拦截 | `WebAssetPath.java`、`WebAssetInterceptor.java`（CSP/`nosniff`/`Cache-Control`、`shouldOverrideUrlLoading` 恒 `true`） |
| 02 §2.3 WebSettings 最小权限 | `MainActivity.configureWebSettings`、`QuietChromeClient` |
| 02 §3.1 JS→Native 15 入口 | `ControlBridge.java` |
| 02 §3.2 Native→JS 回调 | `MainActivity.sendControlUi/pushSnapshot/pushConfig`、`ControlBridge.pushMessages/pushMessageDetail` |
| 02 §3.3 `UiSnapshot` 与失鲜不变式 | `UiSnapshotCodec.java`、`UiSnapshotMapper.java`（含三类固定串脱敏） |
| 02 §3.4 诊断白名单 | `DiagnosticLog.Event.WEBVIEW_MAIN_FRAME_ERROR`、`WEBVIEW_RENDER_GONE` |
| 03 §6.1/§6.2 构建集成 | `android-control/build.ps1`（node/pnpm 校验 → 清空 `web-assets` → `install --frozen-lockfile` → `build` → `index.html`/无 `.map`/`.js`+`.css` 断言 → `aapt2 -A` → 512 KiB 门限）、`android-control/test.ps1`、`.gitignore` |
| 03 §6.1 JVM 单测 | `tests/com/mobileuse/vnext/{WebAssetPath,ThemeLogic,OverlayPalette,UiSnapshotCodec}Test.java` |
| 03 §6.1 版本 | `release/versions.json`（`0.42.0` / `37` / `44`）与生成常量 |
| 03 §6.3 `docs/` 同步 | `docs/release.md`、`docs/runbook.md`、`docs/phone-operations.md`；`docs/architecture.md`、`docs/interface.md`、`docs/control-protocol.md` 仅同步版本示例 |
| 03 §8.1 实机前删除项 | `MessageCenterUi.java`、`res/values/ids.xml` 及已无引用的原生文案/样式 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 02 §3.3 示例 JSON 的键集合 | **偏离（补键）**：实际实现另增 `mode.selectedLabel`、`session.modeLabel`、`work.appKindLabel`、`work.kindLabel` 与 `cleanup.stateLabel`。原因：抽屉与英雄卡要求渲染中文受控标签而前端不得自建「协议枚举→中文」映射；`kindLabel` 是审查发现的必需项（`work.kind` 原值 `act`/`observe` 属协议码）。示例未回写提案正文，以本表为准。 |
| 02 §3.3 强约束 1 的置空范围 | **偏离（收紧）**：`!fresh` 时除提案列出的 `availability`/`session`/`work`/`cleanup` 四项外，`lastEndedSessionSummary` 与 `lastObservedWorkSummary` 也输出 `null`。理由：两条历史摘要同样来自 `ControlState` 缓存的服务事实，按同一防缓存泄露不变式一并置空。已在 `UiSnapshotCodec` 类注释与单测中固定。 |
| 02 §3.3 `cleanup` 四个分项 | **实现选择**：`state` 保留协议原值并配 `stateLabel` 中文标签，四个分项 `execution`/`tasks`/`recents`/`display` 直接传 `ControlState.cleanupLabel` 的中文标签，前端原样渲染。 |
| 03 §6.2 `aapt2 link -A` | **补丁**：本机 `aapt2 2.20-13193326` 在 Windows 下把 `-A` 资产条目写成 `assets/ui\...`，`AssetManager.open("ui/index.html")` 取不到；`build.ps1` 在链接后把资产条目名归一化为 `/` 并断言 `assets/ui/index.html` 已入包。 |
| 03 §8.2 第 2 项「主屏共享确认后真正切入主屏」 | **部分执行**：只实测了原生确认框弹出与「取消」零副作用；切入主屏会改变在用设备的主屏归属，未执行。 |
| 03 §8.2 第 2 项「悬浮窗四态」 | **部分执行**：实测悬浮球（方案 B 视觉与两行短状态）；把手/条/窗三态未实机驱动（本机 OEM 过滤合成点击，见验证记录 §3.4 末段），配色由 `OverlayPalette` 单测覆盖。 |
| 03 §8.2 第 2 项「复制全文 / 复制摘要」 | **部分执行**：按钮存在与桥接入口已验证；剪贴板内容无法从外部读取（`dumpsys clipboard` 不可用），未取得内容证据。 |
| 03 §8.2 第 3 项 主机工具替换与双端探针 | **未执行**：用户当次明确「服务端与 MCP 适配器不用测试」；手机侧 MCP 适配器仍随整组部署覆盖并启动（未使用 `-SkipPhoneMcp`）。 |
| 03 §8.1 第 3 项 Go 全量回归 | **未执行**：用户当次明确本次不改服务端。 |
| `docs/control-protocol.md` 的「强制停止应用」 | **不修**：按本提案 §2 非目标 6「维持各自既有定义」，独立文档审计将该差异判为已裁决不修。 |
| 原生 `strings.xml` / `styles.xml` 残留 | **清理**：随 `MessageCenterUi` 与旧 `activity_main.xml` 删除后，移除已无引用的文案与样式，`app_name` 等仍被引用的保留。 |
| 观察到的既有异常 | **不修并留痕**：`ControlService.sendStop()` 无 `stopPending` 守卫，1 Hz tick 每秒重发停止并记 `stop_superseded`；基线 `b350f42` 相同，本次未触及 STOP 语义，记入验证记录 §5。 |


---

## 附：本提案不改变的事项

- Go 服务端（`cmd/`、`internal/`）全部业务代码、状态锁、会话/O/P/清理语义与 `/api/*`、`/v1/control/*` 协议字段。
- `contract_version`（保持 `37`）与 13 个 MCP 工具目录及指纹。
- `VirtualDisplayHost.java`、`RootDisplayConnection.java`、`RootDisplayMain.java`、`RootDisplayProtocol.java`、`DisplayAttemptGate.java`、`ServiceClient.java`、`ConnectionConfig.java`、`MessageList.java`、`MessageStore.java`（仅新增必要只读/单条查询方法时不变更淘汰与持久化语义）。
- `StatusOverlay.java` 的四态状态机、拖动/贴边手势、小米返回手势排除区、`FLAG_NOT_FOCUSABLE`、位置偏好键与瞬态 `InputChannel` 容错逻辑。
- `ControlService` 的常驻通知频道与小米 `miui.showAction` 停止 action、`WakeLock`、1Hz 同步与独立 `stopWorker` 通道。
