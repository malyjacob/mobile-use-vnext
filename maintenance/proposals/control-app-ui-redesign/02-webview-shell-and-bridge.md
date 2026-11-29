# 分册 02：WebView 壳、0ms STOP 兜底、资产拦截与桥接契约

状态：提案，未实现。
基线提交：`b350f4206697f147c745ee40d3aee85a00c14c45`（分支 `master`，`2026-11-29`；代码前进后须重新核对）。
适用范围：`MainActivity` 容器重构、原生冷启动/故障遮罩、无 AndroidX 同源资源拦截、安全配置与 Java/JS 双向桥接契约。
影响范围：`MainActivity.java`、`AndroidManifest.xml`、`DiagnosticLog.java`、新增 `WebAssetPath.java`、`WebAssetInterceptor.java`、`UiSnapshotCodec.java`、`UiSnapshotMapper.java`、`ControlBridge.java`、`ThemeLogic.java`、`ThemePreference.java`。
契约（`/api/*` 字段与 `contract_version`）：不改变。

所属总览：[README.md](README.md)。配合阅读：[01 界面架构与悬浮窗视觉对齐](01-ui-and-overlay-design.md)。

---

## 1. `MainActivity` 壳结构与 0ms STOP 兜底

### 1.1 双层视图布局

`MainActivity` 的 `activity_main.xml` 改写为以 `FrameLayout` 为根容器的双层架构：

1. **底层 `WebView`（`@id/control_webview`）**：承载打包在 APK `assets/ui/` 内的 React SPA（`https://appassets.local/`）。
2. **顶层 `native_fallback_layer`（`@id/native_fallback_layer`）**：纯原生 XML 轻量视图，包含：
   - 状态标签（冷启动提示 / WebView 异常提示）；
   - 当前主状态文案（`ControlState.primaryText()`）与连接副文案；
   - 立即可点击的原生按钮：**停止操作**（后台运行中）或 **启动后台服务**（后台未运行）；
   - 仅在 WebView 加载失败或渲染进程崩溃时显现的 **重新加载界面** 按钮。

### 1.2 冷启动与故障切换时序

```text
MainActivity.onCreate()
  ├─ ensurePrimaryDisplay("onCreate")           // 保持主屏强制校验
  ├─ 先渲染 native_fallback_layer (mode=cold_start)  // 0ms STOP 立即可达
  ├─ 消费 Launch Intent 深链写入 pendingNavigationRoute
  ├─ 若 !application.state().backgroundRunning 则调 startBackground() // 保持现有自动启动后台语义
  ├─ 初始化 WebView (WebAssetInterceptor + ControlBridge + WebChromeClient)
  └─ webView.loadUrl("https://appassets.local/")
        │
        ├─ 正常路径: React 首帧挂载后调 ControlNative.pageReady()
        │     ├─ 主线程推送首帧 config + snapshot + pendingNavigationRoute(如有)
        │     └─ 渐隐并隐藏 native_fallback_layer (GONE)
        │
        └─ 异常路径: onReceivedError(主文档) / onReceivedHttpError(主文档>=400) / onRenderProcessGone
              ├─ 记录 DiagnosticLog 受控事件（不含 URL/正文/异常串）
              ├─ 强制注销 OnBackInvokedCallback（canGoBack=false）
              ├─ 立即显示 native_fallback_layer (mode=error, 显示"重新加载界面"与原生 STOP)
              └─ 若 onRenderProcessGone: 从父容器移除并 destroy 旧 WebView；用户点"重新加载界面"时创建全新 WebView 实例重建并重新挂载
```

**不变量**：原生层的 `停止操作` 按钮仅在 `backgroundRunning && !stopPending` 时启用（与 [MainActivity.java:301](../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L301) 一致），点击直接调用 `startService(new Intent(this, ControlService.class).setAction(ControlService.ACTION_STOP))`（不使用 `startForegroundService` 避免在服务停止态误拉起），**绝不经过 JS 或等待 WebView 状态**。

### 1.3 生命周期、配置变更、Insets 与深链防重放

- **`AndroidManifest.xml`**：为 `MainActivity` 添加 `android:configChanges="uiMode|orientation|screenSize|screenLayout|smallestScreenSize|density|fontScale"`，防止切换深浅色或旋转屏幕时销毁并重新拉起 `WebView`（消除闪屏和状态闪回）。
- **`onConfigurationChanged(Configuration newConfig)`**：保持 `ensurePrimaryDisplay("onConfigurationChanged")`；同时传入 `newConfig` 更新系统窗口 Insets、系统栏图标色、根窗口底色、原生遮罩主题，并向 JS 推送 `ControlUI.config(...)`。
- **`WindowInsets` 单一消费策略**：外层 `FrameLayout` 根容器**不调用 `setPadding`**（仅随当前主题设置窗口背景色防止白屏闪烁）；`native_fallback_layer` 独立应用 `WindowInsets`（`systemBars() | displayCutout()`）内边距；`WebView` 保持全屏边到边，通过 `ControlUI.config({ insets })` 接收换算后的 CSS 像素安全区，杜绝双重留白。
- **主屏校验不弱化**：继续在 `onCreate`、`onStart`、`onResume`、`onNewIntent`、`onConfigurationChanged`、`onWindowFocusChanged` 全部入口执行 `ensurePrimaryDisplay(...)`（[MainActivity.java:183-193](../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L183-L193)）。
- **订阅与刷新时机**：`onStart` 订阅 `ControlApplication` 并在 `ControlState`/消息版本/权限状态/主题状态变化时推送更新；`onResume` 与 `onRequestPermissionsResult` 主动重采集本机权限与双通知频道状态并刷新推送（若 `backgroundRunning` 为真同时发 `ACTION_REFRESH` 通知服务重发布）；`onStop` 取消订阅；`onDestroy` 先移除 `JavascriptInterface`、停载并从父容器摘除后调用 `webView.destroy()`。
- **深链 Intent 处理**：保留 `ACTION_OPEN_MESSAGE_CENTER`、`ACTION_OPEN_MESSAGE` 及 `EXTRA_MESSAGE_ID`（[MainActivity.java:35-37](../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L35-L37)）。`WebView` 始终固定加载 `https://appassets.local/`，所有深链统一经由 `pendingNavigationRoute`（未就绪时暂存，`pageReady()` 时投递并清空）或 `ControlUI.navigate(...)`（`onNewIntent` 且已就绪时立即投递）驱动 SPA 跳转，避免双重导航。消息 ID 格式不合法或已在存储中不存在时，退化为导航至 `/messages`（保持 [MessageCenterUi.java:57-60](../../../android-control/app/src/main/java/com/mobileuse/vnext/MessageCenterUi.java#L57-L60) 语义）。

---

## 2. 无 AndroidX 静态资产拦截器与 WebView 安全加固

### 2.1 `WebAssetPath`（纯 Java 逻辑，可 JVM 单测）

定义纯 Java 路径校验与路由映射类 `WebAssetPath`（不依赖 `android.*`）：

1. **源与方法校验**：接收原始方法与原始 URL 字符串，使用纯 Java `java.net.URI` 解析；仅允许 `GET` 方法、`https` scheme、精确小写 host `appassets.local`，且拒绝携带端口或 userinfo；不满足返回 `FORBIDDEN`。
2. **编码态与解码态双重防穿越**：对原始路径段（percent-encoded）与解码后路径字符串**双重**拒绝 `%00` / `\0`、反斜杠 `\` / `%5c`、`%2e` / `..` 路径段、控制字符与连续斜杠 `//`；去除前导 `/` 与查询串/锚点；对静态文件仅从 `assets/ui/` 前缀下解析。
3. **SPA 路由与静态文件白名单**：
   - 精确匹配 SPA 路由 `/`、`/messages`、或正则 `^/messages/M[1-9][0-9]{0,62}$` 时，映射到资产路径 `ui/index.html`；
   - 带白名单扩展名的资产路径映射到 `ui/<path>` 并附精确 MIME：
     - `.html` → `text/html; charset=utf-8`
     - `.js` / `.mjs` → `application/javascript; charset=utf-8`
     - `.css` → `text/css; charset=utf-8`
     - `.svg` → `image/svg+xml`
     - `.json` → `application/json; charset=utf-8`
     - `.png` → `image/png`
     - `.woff2` → `font/woff2`
   - 其它未知路径或未知扩展名（包含 `.map`）一律返回 `NOT_FOUND`（404）。

### 2.2 `WebAssetInterceptor` 与响应头

`WebViewClient.shouldInterceptRequest` 调用 `WebAssetPath.resolve(...)`：

- 非法来源/方法返回 HTTP `403` 空响应；资源不存在或打开 `AssetManager.open` 抛出 `IOException` 时返回 `404` 空响应。
- 合法响应统一注入响应头：
  - `Content-Security-Policy`: `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'none'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'`
  - `X-Content-Type-Options`: `nosniff`
  - `Cache-Control`: `no-store`（针对 `index.html`）或 `public, max-age=31536000, immutable`（针对带内容哈希的 `assets/*`）。
- `shouldOverrideUrlLoading` 一律返回 `true`（拦截一切外跳链接，不启动外部浏览器或隐式 Intent）。

### 2.3 `WebSettings` 最小权限配置

- `setJavaScriptEnabled(true)`（仅限 `https://appassets.local/`）；
- `setAllowFileAccess(false)`、`setAllowContentAccess(false)`、`setAllowFileAccessFromFileURLs(false)`、`setAllowUniversalAccessFromFileURLs(false)`；
- `setDomStorageEnabled(false)`、`setDatabaseEnabled(false)`、`setGeolocationEnabled(false)`；
- `setJavaScriptCanOpenWindowsAutomatically(false)`、`setSupportMultipleWindows(false)`；
- `setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW)`；
- `setSaveFormData(false)`（如平台支持）；
- **固定关闭远程调试**：`WebView.setWebContentsDebuggingEnabled(false)`（避免同机非 root 调试或跨进程检查 UI 内存中的消息正文）；
- 挂载独立 `WebChromeClient`，覆写 `onJsAlert` / `onJsConfirm` / `onJsPrompt` 一律 `result.cancel()` 返回 `true`，并屏蔽 `onConsoleMessage` 防止前端异常日志泄漏至系统 logcat；
- API 33+ 调用 `WebSettingsCompat` 等价的原生平台 API `settings.setAlgorithmicDarkeningAllowed(false)`，避免系统强行反色破坏自定义深色 Token。

---

## 3. 双向桥接契约

### 3.1 JS → Native（`window.ControlNative`）

`@JavascriptInterface` 暴露的固定方法全部通过 `mainHandler.post(...)` 切回主线程执行，任何字符串参数均经过白名单/正则校验，非法参数静默丢弃并按受控事件记日志（不含入参原文）。

| 方法 | 参数约束 | 行为 |
| --- | --- | --- |
| `pageReady()` | 无参 | 标记 WebView 就绪，隐藏冷启动遮罩，立刻下发 `config`、`snapshot` 及缓冲的 `pendingNavigationRoute` |
| `requestSnapshot()` | 无参 | 主动请求立即下发当前最新 `UiSnapshot` |
| `startBackground()` | 无参 | 启动 `ControlService` 前台服务（沿用 `MainActivity.startBackground()`） |
| `requestStop()` | 无参 | 触发 `ControlService.ACTION_STOP` |
| `selectMode(mode)` | 仅 `"virtual"` 或 `"primary"` | `"virtual"` 直接提交切换；`"primary"` 弹出原生 `AlertDialog` 授权确认框，用户确认后才提交 |
| `setTheme(mode)` | 仅 `"system"` / `"light"` / `"dark"` | 写入 `ThemePreference`，同步刷新原生系统栏、`AlertDialog` 默认样式、遮罩、`StatusOverlay` 并回推 `ControlUI.config` |
| `openControlNotificationSettings()` | 无参 | 未授 `POST_NOTIFICATIONS` 时先发起运行时授权（若在 `onRequestPermissionsResult` 拒绝且 `!shouldShowRequestPermissionRationale`，则自动回退打开系统应用通知设置），已授权则直达 `agent-control` 频道设置 |
| `openMessageNotificationSettings()` | 无参 | 未授 `POST_NOTIFICATIONS` 时先发起运行时授权（同上永久拒绝回退），已授权则直达 `agent-messages` 频道设置 |
| `openOverlaySettings()` | 无参 | 打开当前包名 `ACTION_MANAGE_OVERLAY_PERMISSION`（经 `PrimaryDisplayUi.open` 限定主屏） |
| `requestMessages()` | 无参 | 在主线程读取 `MessageStore` 列表，**仅返回元数据与 120 码点单行摘要**，经 `ControlUI.messages(...)` 推送 |
| `requestMessageDetail(id)` | 匹配 `M[1-9][0-9]{0,62}` | 查找该条消息；若存在则在 `MessageStore` 本地标为已读并立即刷新主线程 `UiSnapshot`（`backgroundRunning` 为真时同步向服务发 `ACTION_REFRESH` 刷新悬浮窗），经 `ControlUI.messageDetail(...)` 返回单条完整正文；不存在则返回 `{ missing: true, id }` |
| `markAllRead()` | 无参 | 调用 `MessageStore.markAllRead()`，立即在主线程重推 `UiSnapshot` 与消息列表摘要（`backgroundRunning` 为真时发 `ACTION_REFRESH` 刷新悬浮窗） |
| `copyMessage(id)` | 匹配 `M[1-9][0-9]{0,62}` | 原生直接从 `MessageStore` 取 `text` 写入系统 `ClipboardManager` 并弹 `ControlUI.toast("已复制消息全文")`；若消息已淘汰或不存在则弹 `ControlUI.toast("消息已不存在")` |
| `copyRuntimeSummary()` | 无参 | 原生从当前 `ControlState` 生成受控运行摘要（不含消息正文、`connection.json` 与 `control_token`）写入剪贴板并弹 Toast |
| `setCanGoBack(enabled)` | boolean | 通知 `MainActivity` 当前是否存在抽屉或子路由；`MainActivity` 据此动态注册/注销 `OnBackInvokedCallback` |

### 3.2 Native → JS（`window.ControlUI`）

Java 端通过 `JSONObject.quote(...)` 或规范化序列化构造安全载荷，经 `webView.evaluateJavascript(...)` 调用以下全局函数（Web 端未挂载时安全忽略）：

| 回调 | 载荷说明 |
| --- | --- |
| `window.ControlUI.snapshot(viewModel)` | 仅在 `MainActivity` 处于 `onStart..onStop` 且序列化 JSON 相对上次已发送内容变化时推送 |
| `window.ControlUI.messages(payload)` | `{ revision, unread, total, items: [{ id, seq, createdAt, receivedAt, read, snippet }] }` |
| `window.ControlUI.messageDetail(payload)` | `{ missing: false, id, seq, createdAt, receivedAt, read, text }` 或 `{ missing: true, id }` |
| `window.ControlUI.navigate(route)` | 如 `"/messages"` 或 `"/messages/M18"` |
| `window.ControlUI.config(env)` | `{ themeMode, resolvedDark, fontScale, reducedMotion, insets: { top, right, bottom, left } }`（insets 为 CSS px） |
| `window.ControlUI.back()` | 通知 React 优先关闭抽屉或返回上一级路由 |
| `window.ControlUI.toast(text)` | 原生发起的用户可读短提示（如剪贴板结果、启动异常） |

### 3.3 `UiSnapshot` 结构（纯 Java `UiSnapshotCodec` + Android `UiSnapshotMapper`）

为保证与 [android-control/test.ps1](../../../android-control/test.ps1) 纯 JDK 环境（无 `android.jar`、无 `org.json`）兼容，快照构造拆为两层：
- **`UiSnapshotCodec`（纯 Java，零 Android/org.json 依赖）**：接收纯 Java 不可变 `UiSnapshotCodec.Input` 数据记录，以纯 Java 状态判定与 RFC 8259 字符串转义序列化输出 `UiSnapshot` JSON 及安全运行摘要文本，由 `test.ps1` 直接做 JVM 单元测试。
- **`UiSnapshotMapper`（Android 侧薄适配）**：将 `ControlState`、共享的 `ControlApplication.messages()`（`MessageStore` 的 `unreadCount()` / `totalCount()` / `revision()`，确保在 `!backgroundRunning` 时仍准确透出本机消息计数）、本机权限/频道开关与 `ThemePreference` 映射为 `UiSnapshotCodec.Input`。

结构如下：

```json
{
  "bridgeVersion": 1,
  "appVersion": "0.42.0",
  "contractVersion": "37",
  "statusKind": "working",
  "tone": "blue",
  "pulse": true,
  "primaryText": "local-agent · 正在操作",
  "overlayProgress": "阶段：正在操作（采集中）",
  "connection": {
    "connected": true,
    "fresh": true,
    "title": "已连接 · 共同契约 37",
    "detail": "控制同步已确认（ready）",
    "ageSec": 0,
    "serviceInstanceId": "d0e1f2a3-b4c5-4d6e-8f90-1a2b3c4d5e6f"
  },
  "mode": {
    "selected": "virtual",
    "ready": true,
    "display": { "displayId": 12, "width": 1080, "height": 2400, "densityDpi": 420, "rotation": 0, "generation": "3b19c401-..." },
    "primaryDisplay": { "displayId": 0, "width": 1080, "height": 2400, "densityDpi": 420, "rotation": 0, "generation": "3b19c401-..." },
    "displayError": null
  },
  "control": {
    "availability": { "state": "ready", "reason": null, "label": "就绪" },
    "session": { "origin": "P14_3", "agent": "local-agent", "mode": "virtual", "state": "active", "stateLabel": "会话有效", "startedAt": "...", "expiresAt": "...", "endedAt": null, "reason": null, "reasonLabel": null },
    "work": { "operationId": "P14_4", "kind": "act", "appKind": null, "phase": "act.capture", "phaseLabel": "采集中" },
    "cleanup": null,
    "lastEndedSessionSummary": null,
    "lastObservedWorkSummary": null
  },
  "local": {
    "backgroundRunning": true,
    "notificationPermissionGranted": true,
    "controlNotificationsEnabled": true,
    "messageNotificationsEnabled": true,
    "overlayGranted": true,
    "overlayReady": true,
    "overlayVisible": false,
    "overlayIssue": null,
    "stopReady": true,
    "stopPending": false,
    "stopSeq": 4,
    "stopError": null,
    "cleanupUnconfirmed": false
  },
  "messages": { "unread": 2, "total": 3, "revision": 5 },
  "theme": { "mode": "system", "resolvedDark": false }
}
```

**强约束**：
1. 当 `!state.fresh()` 时，`control.availability`、`control.session`、`control.work`、`control.cleanup` 必须全部为 `null`（继承 [ControlState.java:88-108](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L88-L108) 防缓存泄露不变式），`statusKind` 取 `"stale"` 或 `"inactive"`，`connection.ageSec` 取 `-1`（稳定整数秒避免毫秒微抖击穿快照 JSON 去重）。
2. `statusKind` 为有限受控枚举：`inactive` / `stop_pending` / `stale` / `recovering` / `blocked` / `standby` / `starting` / `ended` / `active_idle` / `working`，前端只据此枚举与 `tone`/`pulse` 决定视觉表现，不反解析文案。
3. 永远不出现 `control_token`、`connection.json` 路径、服务端消息队列或消息正文。

### 3.4 诊断日志白名单扩展

在 [DiagnosticLog.java:27-44](../../../android-control/app/src/main/java/com/mobileuse/vnext/DiagnosticLog.java#L27-L44) 中按需新增至多两个受控事件枚举：

- `WEBVIEW_RENDER_GONE("control.webview.render_gone")`
- `WEBVIEW_MAIN_FRAME_ERROR("control.webview.main_frame_error")`

只附带固定原因码（如 `crashed`、`oom_killed`、`asset_error`、`http_error`），禁止记录任何 URL、JS console 消息、消息文本或异常堆栈字符串。

---

## 4. 本分册能力边界（不能治什么）

| 现象 | 原因 |
| --- | --- |
| 极端精简 ROM 彻底移除或禁用 Android System WebView | 此类设备无法渲染 React 页面，但原生 `native_fallback_layer` 仍保证控制状态展示与 STOP 按钮完全可用 |
| `evaluateJavascript` 异步投递期间界面微秒级滞后 | JS 执行与原生主线程存在一次异步投递边界；所有影响安全的状态（STOP、模式授权）均在原生侧主线程或服务侧同步生效，不等待 JS 确认 |
| 外部或第三方应用伪造 Intent 试图切入主屏共享 | `PrimaryDisplayUi` 与 `ControlService.selectModeIntent` 保持私有 Action 与显式弹窗边界，不被 JS 桥接或 Intent extra 绕过 |
