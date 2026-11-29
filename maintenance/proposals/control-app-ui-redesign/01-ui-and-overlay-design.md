# 分册 01：界面架构、交互设计与悬浮窗视觉对齐

状态：提案，未实现。
基线提交：`b350f4206697f147c745ee40d3aee85a00c14c45`（分支 `master`，`2026-11-29`；代码前进后须重新核对）。
适用范围：控制 App 主界面信息架构、路由页面、外观主题与原生 `StatusOverlay` 视觉对齐（方案 B）。
影响范围：`android-control/web/src/`、`ThemePreference.java`、`OverlayPalette.java`、`StatusOverlay.java`、`android-control/app/src/main/res/`。
契约（`/api/*` 字段与 `contract_version`）：不改变。

所属总览：[README.md](README.md)。交互原型参考：[preview/control-app-preview.html](preview/control-app-preview.html)（仅作 `maintenance/` 内设计与验收参考，不打包进 `control.apk`）。

---

## 1. 设计语言与主题系统

### 1.1 视觉方向：极简冷静仪表盘（Calm Instrument Panel）

参照已确认的 [control-app-preview.html](preview/control-app-preview.html)：

- **表面与层级**：浅色模式为柔和中性灰底（`#F6F7F9`）配纯白卡片（`#FFFFFF`）与 1px 细腻描边（`rgba(15,23,42,0.08)`）；深色模式为低饱和深炭底（`#0B0D12`）配深灰卡片（`#141821`）与克制高光描边（`rgba(255,255,255,0.09)`）。
- **克制语义色（五色体系）**：
  - `blue`（`#2563EB` / `#3B82F6`）：Agent 设备操作进行中、主要导航强调；
  - `green`（`#16A34A` / `#22C55E`）：会话有效空闲、系统就绪；
  - `amber`（`#D97706` / `#F59E0B`）：主屏共享模式警戒、核验中（`recovering`）、非致命权限提醒；
  - `red`（`#DC2626` / `#EF4444`）：停止操作、停止待同步、控制不可用（`blocked`）、连接失鲜；
  - `neutral`（`#64748B`）：待命、后台未启动、已结束摘要。
- **排版与动效**：系统无衬线字体，时间/代次/计数/尺寸等数值使用 `tabular-nums` 或等宽字体；仅在**正在执行设备操作 / 正在准备 / 停止待同步**时呈现状态点脉冲动画，并严格遵守 `@media (prefers-reduced-motion: reduce)`；全部图标使用内联 SVG，不引入第三方图标字体包。

### 1.2 三态外观偏好与跨表面同步

引入纯 Java `ThemeLogic`（白名单归一化 `system` / `light` / `dark` 与 `resolveDark(mode, systemDark)`，供 JVM 单测）与 Android 侧 `ThemePreference` 包装类，读写私有 `SharedPreferences("control_ui", MODE_PRIVATE)` 中的单一键 `theme_mode`：

- 允许取值白名单：`system`（默认）、`light`、`dark`。非法或缺失值一律回退 `system`。
- **存储隔离**：严禁写入 `control-lifecycle`（[ControlService.java:57](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L57)）或 `overlay_ui`（[StatusOverlay.java:54](../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L54)），不参与任何会话授权或服务同步。
- **联动范围**：切换主题后必须同时更新：
  1. WebView 内 `ControlUI.config({ resolvedDark, themeMode, ... })`；
  2. `MainActivity` 的系统状态栏/导航栏图标深浅色（`WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS` / `APPEARANCE_LIGHT_NAVIGATION_BARS`）与根窗口底色；
  3. 原生冷启动/崩溃遮罩与主屏确认 `AlertDialog`（按对应 Light/Dark Theme 上下文构造）；
  4. `ControlService` 持有的原生 `StatusOverlay`（通过显式进程内刷新 Action 或 `Application` 主题回调刷新调色板；系统配置变化时显式传入新 `Configuration`）。

---

## 2. 页面路由与异常优先布局

砍掉原草稿中的 `/setup` 独立页面，全应用固定 3 个 SPA 路由 + 1 个底部抽屉：

```text
/                    主控制页（异常优先首页 + 底部固定 STOP/启动栏）
 ├─ 顶部修复卡        仅异常时浮现（控制通知关闭 / 悬浮窗未授权 / displayError）
 ├─ 运行详情行        → 打开「运行详情」底部抽屉（Bottom Sheet）
 └─ Agent 消息卡      → /messages
                          └─ 消息条目 → /messages/:id（打开即标本地已读）
```

### 2.1 主控制页（`/`）结构

自上而下严格控制首屏信息量：

1. **顶栏**：App 图标 + `Mobile Use 控制` + 版本副标（`v<release_version> · 契约 <contract_version>`）；右侧为连接状态 Pill（`已连接` / `连接中断` / `未启动`）与三态主题切换按钮（`自动` / `浅色` / `深色`）。
2. **顶部按需修复横幅（异常优先）**：
   - 当且仅当以下条件之一成立时渲染对应行动卡：
     - `backgroundRunning && !controlNotificationsEnabled`（提示“控制通知权限或频道已关闭，普通准入已被安全拦截”，按钮跳转 `openControlNotificationSettings()`；若 `POST_NOTIFICATIONS` 已被系统永久拒绝，则自动回退打开系统应用通知设置页）；
     - `backgroundRunning && !overlayGranted`（提示“悬浮窗权限未授予”，按钮跳转 `openOverlaySettings()`）；
     - `displayError != null`（显示具体受控报错，按钮展开运行详情抽屉）。
   - `stopError` 属于停止待同步阶段的重试状态说明，保留在状态英雄卡副文案与运行详情抽屉中展示，不重复生成顶部横幅。
   - 所有前置条件健康时，此区域**完全隐藏（0 高度）**，不占据首屏空间。
3. **状态英雄卡（Hero Card）**：
   - 顶部行：状态色点（按规则决定是否脉冲）+ 当前模式 Badge（`虚拟屏` / `主屏共享`）+ 同步新鲜度（`<N> 秒前同步` / `同步失鲜（>6s）` / `未连接服务`）。
   - 主文案：直接渲染 Java 侧 `UiSnapshotCodec` 按 `docs/control-protocol.md` §5 生成的受控 `primaryText`（前端不做字符串反解析或自行拼接协议状态）。
   - 副文案：展示当前阶段（`阶段：<phaseLabel>`）、来源 `origin` 与有效期，或在失鲜/停止待同步/阻塞时展示对应原因说明。
   - 空闲历史提示：当当前无会话且存在 `lastEndedSessionSummary` 或 `cleanupUnconfirmed` 时，在卡片底部显示一条可点击的紧凑摘要条，点击直接打开运行详情抽屉。
4. **操作屏幕（Mode Switcher）**：
   - 并排两张模式卡：`虚拟屏` 与 `主屏共享`（主屏卡使用琥珀色警戒边框与提示）。
   - **安全不对称确认**：
     - 点击 `主屏共享`：JS 调 `ControlNative.selectMode('primary')` → Java 弹出原生 `AlertDialog`（复用 [MainActivity.java:94-99](../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L94-L99) 权威确认边界与 [strings.xml:14-15](../../../android-control/app/src/main/res/values/strings.xml#L14-L15) 文案）；点击“取消”不产生任何状态变更；点击“使用主屏（共享）”才发送 `ControlService.selectModeIntent(..., MODE_PRIMARY)`。
     - 从主屏切回 `虚拟屏`：JS 调 `ControlNative.selectMode('virtual')` → Java 直接向 `ControlService` 提交切换（触发立即 STOP 原主屏会话并零阻力降权回虚拟屏）。
5. **系统就绪条（System Readiness Bar）**：
   - 正常状态下折叠为单行卡片，展示「系统就绪 · 全部就绪」及 4 枚紧凑状态芯片（`后台`、`通知`、`悬浮`、`屏幕`）。
   - 点击可展开内联详情，提供三个独立系统设置直达按钮：`控制通知频道`（`agent-control`）、`消息通知频道`（`agent-messages`）和`悬浮窗设置`。
6. **Agent 消息入口卡**：
   - 显示未读角标（`unread > 0` 时蓝色 Pill 展示 `未读 N`，否则展示 `共 N 条`）、最新一条消息的单行摘要（或空态引导），以及在 `agent-messages` 频道关闭时的温和提示；点击导航至 `/messages`。
7. **运行详情触发行**：
   - 显示当前屏幕精简摘要（如 `VD ID 12 · 1080×2400 · 420dpi` 或 `主屏 ID 0 · 1080×2400`），点击打开底部抽屉。
8. **底部固定 STOP / 启动栏**：
   - 脱离滚动容器固定底部，带半透明背景与顶部分割线：
     - 后台未运行：全宽蓝色主按钮 `启动后台服务`；
     - 后台运行且 `!stopPending`：全宽红色高对比按钮 `停止操作`；
     - `stopPending`：禁用态按钮 + 旋转指示 `正在停止，等待服务同步…`。

### 2.2 消息中心（`/messages`）与消息详情（`/messages/:id`）

- **`/messages`**：
  - 顶栏：返回按钮、`Agent 消息` 标题、`全部已读` 按钮（`unread === 0` 时禁用）。
  - 分段过滤：`全部（N）` / `未读（M）`。
  - 频道关闭提示条：仅当 `!messageNotificationsEnabled` 时显示，点击跳转 `openMessageNotificationSettings()`。
  - 消息列表：只接收元数据与截断摘要（`id`、`seq`、`createdAt`、`read`、`snippet`），避免传全量正文；未读行显示蓝色圆点与加粗摘要；处于 `/messages` 时监听快照 `messages.revision` 变化并自动触发 `ControlNative.requestMessages()` 刷新列表（对齐 [MessageCenterUi.java:42-45](../../../android-control/app/src/main/java/com/mobileuse/vnext/MessageCenterUi.java#L42-L45) 语义）。
  - 底部隐私注记：`消息正文与已读状态仅保存在本机，不会同步给服务或日志`。
- **`/messages/:id`**：
  - 进入页时先展示加载态或立即渲染来自 `ControlNative.requestMessageDetail(id)` 的单条完整数据；Java 侧在读取该条时于 `MessageStore` 原子标记本地已读并回推更新后的未读数。
  - 顶栏含 `复制全文` 按钮：调用 `ControlNative.copyMessage(id)`，由原生端直接从 `MessageStore` 取全文写入系统 `ClipboardManager` 并反馈 Toast，不经由 DOM 反取。
  - 正文严格通过 React 文本节点渲染（`whitespace-pre-wrap select-text`），禁止 `dangerouslySetInnerHTML`。
  - 消息已被淘汰或不存在时，展示「消息已不存在」引导返回 `/messages`。

### 2.3 运行详情底部抽屉（Runtime Details Sheet）

点击触发行或历史提示打开底部抽屉，分组展示全部 `ControlState` 事实：

1. **连接与版本**：连接状态与距今同步秒数、`contract_version` / `app_version`、`service_instance_id` 截断显示、停止同步序号与 `stopError`。
2. **会话与当前工作**：`availability.state` 与 `reason`、当前会话（`origin` / `agent` / `mode` / `state` / `started_at` / `expires_at` or `ended_at` / `reason`）、当前设备操作（`work.kind`、`work.appKind`、`work.phase` 中文受控标签）、空闲期历史摘要（`lastEndedSessionSummary` / `lastObservedWorkSummary`）。
3. **屏幕描述**：所选模式、物理显示参数（`display_id`、`width × height`、`density_dpi`、`rotation`）、等宽 `generation`、`displayError`。
4. **资源清理与本机能力**：`cleanup.state` 与四项分项（执行链 / 任务 / 最近任务 / 显示）状态、`cleanupUnconfirmed` 标记、后台/控制通知/消息通知/悬浮窗权限与可见性、`overlayIssue`。
5. **复制摘要**：右上角提供 `复制摘要` 按钮，调用 `ControlNative.copyRuntimeSummary()` 由 Java 从当前 `ControlState` 拼接结构化纯文本摘要写入剪贴板（明确排除消息正文、`connection.json` 与 `control_token`）。

### 2.4 Android 16 预测性返回导航

`MainActivity`（`targetSdkVersion=36`）注册 `OnBackInvokedCallback`（优先级 `PRIORITY_DEFAULT`），仅当**WebView 正常显示且存在内部可回退层级**（原生弹窗打开、底部抽屉打开、或 WebView 处于 `/messages` / `/messages/:id`）时启用拦截，触发 `ControlUI.back()` 或关闭原生弹窗；当处于 `/` 且无抽屉/弹窗，或处于 `native_fallback_layer` 故障兜底态时**强制注销回调**，把返回手势交还 Android 系统执行标准退场，防止回调投递到已销毁的 WebView。

### 2.5 无障碍与 UI 自动化可观测性

为兼容 TalkBack 与实机 `uiautomator` 节点检查：

- 所有可交互元素必须使用原生 `<button>` 或带明确 `role="button"` 与完整中文可见文本/`aria-label` 的语义元素；
- 关键文案（如 `虚拟屏 · 待命`、`主屏共享`、`使用主屏（共享）`、`Agent 消息`、`运行详情`、`停止操作`、抽屉内全部受控详情键名）以真实文本节点渲染，不以纯 Canvas/图片替代文字；
- 连接/控制主状态区设置 `aria-live="polite"`。

---

## 3. 原生悬浮窗视觉对齐（方案 B）

保持 [StatusOverlay.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java) 的全部结构与交互不变：

- 保留四种形态枚举 `Form { ball, edge_handle, bar, window }`、`FLAG_NOT_FOCUSABLE`、小米边缘返回手势排除矩形（`setSystemGestureExclusionRects`）、拖动阈值与吸边逻辑、`overlay_ui` 位置偏好、以及 `MainActivity` 可见时 `setTemporarilyHidden(true)` 与 `InputChannel` 瞬态错误恢复。
- **视觉对齐改造**：
  - 新增纯 Java 色彩映射类 `OverlayPalette`（可通过 JVM 单测覆盖），以 `(resolvedDark, statusTone)` 为输入输出对应的背景色、1dp 描边色、主/副文字色与停止/次级按钮底色，色值与 [control-app-preview.html](preview/control-app-preview.html) 中的设计 Token 一致；
  - **悬浮球（48dp）**：替代原硬编码蓝渐变（[overlay_ball_background.xml](../../../android-control/app/src/main/res/drawable/overlay_ball_background.xml)），改为中性卡片底 + 2dp 语义状态色环（`blue`/`green`/`amber`/`red`/`neutral`），中心两行展示「虚/主 + 两字短状态」，右上角保留未读红点角标；
  - **贴边把手（40dp）**：移除 [StatusOverlay.java:94](../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L94) 的硬编码 `0xFF334155`，使用 `OverlayPalette` 的表面底色与对应侧半圆角 1dp 语义状态描边；保留内侧留白以避让小米返回条（[StatusOverlay.java:102-104](../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L102-L104)）；
  - **状态条 / 展开窗**：圆角维持 20dp，标题左侧新增动态着色的状态小圆点，详情区改用柔和次级表面底色块与 12dp 圆角按钮，停止按钮与次级按钮采用语义淡底配高对比文字；动态生成按钮 `GradientDrawable` 时保留 `stopPending` 下的禁用态视觉区分；
  - **主题变更响应**：在 `StatusOverlay.render(ControlState)` 与 `ControlService.onConfigurationChanged(Configuration newConfig)` 中显式传入新配置读取 `ThemePreference.isDark(context, newConfig)`；当深浅色切换时动态刷新背景 `GradientDrawable` 与文字色，并在 `Bar`/`Window` 复用视图时平滑更新而不销毁窗口位置。

---

## 4. 本分册能力边界（不能治什么）

| 现象 | 原因 |
| --- | --- |
| 无法在手机端预览虚拟屏画面 | 第一版明确不做实时推流；`VirtualDisplayHost` 不暴露帧或 Surface 给 UI |
| 无 `SYSTEM_ALERT_WINDOW` 权限时仍无法显示悬浮球 | 原生悬浮窗受系统权限与厂商后台弹框策略约束，Web UI 仅提供引导入口，不绕过系统权限 |
| 部分定制 ROM 强制深色反色可能影响 WebView 元素 | 本提案显式声明 `color-scheme: light dark` 与禁止强制反色设置（API 33+ `setAlgorithmicDarkeningAllowed(false)`），但仍依赖系统 WebView 遵循标准 CSS `color-scheme` |
| WebView 首次打开仍受系统 Chromium 初始化耗时制约 | 无法消除 WebView 进程拉起物理耗时，通过分册 02 的原生 0ms STOP 遮罩保证用户在首帧完成前仍可立即停机 |
