# 提案：统一控制 App Web 与原生视图视觉语言并增设四段工作进度轨

状态：已实现（实现提交 `4245845`，2026-12-10）。
基线提交：`f0c9e793573812902444b97b7f2b55ec3acdaa89`（分支 `master`，`2026-12-10`）。
适用范围：控制 App（`android-control`，包名 `com.mobileuse.vnext`）Web SPA 主界面与弹窗、原生回退层、独立全屏实时监控页（`VirtualDisplayPreviewActivity`）、桌面悬浮小窗预览（`VirtualDisplayPreviewOverlay`）及四态悬浮控制窗（`StatusOverlay`）。
影响范围：`android-control/web/src/{styles.css,Home.tsx,Messages.tsx,RuntimeSheet.tsx,App.tsx,ui.tsx,bridge/types.ts,bridge/mock.ts,tests/App.test.tsx}`、`android-control/app/src/main/java/com/mobileuse/vnext/{ControlCopy.java,ControlState.java,UiSnapshotCodec.java,OverlayPalette.java,PreviewLogic.java,StatusOverlay.java,VirtualDisplayPreviewActivity.java,VirtualDisplayPreviewOverlay.java,MainActivity.java}`、`android-control/app/src/main/res/{values/styles.xml,values/colors_overlay.xml,values/strings.xml,layout/activity_virtual_display_preview.xml,layout/overlay_status.xml,layout/overlay_preview.xml,drawable/overlay_background.xml,drawable/overlay_danger_button_background.xml,drawable/overlay_secondary_button_background.xml}`（`values-night/styles.xml` 仅 4 行继承 `AppThemeDark`，无需改动）、`android-control/tests/com/mobileuse/vnext/{ControlCopyTest.java,UiSnapshotCodecTest.java,OverlayPaletteTest.java,PreviewLogicTest.java}`、`release/versions.json` 及生成常量文件、`docs/{control-protocol.md,phone-operations.md,release.md,architecture.md,benchmark.md,interface.md,runbook.md}`。
契约（`/api/*` 字段与 `contract_version`）：不改变（`/api/*`、`/v1/control/sync`、`/v1/control/stop`、`contract_version = 48`、工具目录指纹及 `BRIDGE_VERSION = 1` 均不变）；仅修订 `docs/control-protocol.md` §5（L194）补一条许可，允许控制 App 将既有受控 `work.phase` 映射为首卡四段只读进度轨阶段（随发行仅递增 `release_version` `0.63.0` → `0.64.0` 与 `android_version_code` `65` → `66`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`android-control/web/src/{styles.css,Home.tsx,Messages.tsx,RuntimeSheet.tsx,tests/App.test.tsx}`、`android-control/app/src/main/java/com/mobileuse/vnext/{ControlCopy.java,ControlState.java,UiSnapshotCodec.java,OverlayPalette.java,StatusOverlay.java,VirtualDisplayPreviewActivity.java,VirtualDisplayPreviewOverlay.java,MainActivity.java}`、`docs/control-protocol.md`、`release/versions.json`）。

---

## 0. 摘要

当前控制 App 历经主界 WebView 重构、虚拟屏实时预览与自部署「接入信息」重设计后，Web 端与原生端已分属不同时期的视觉产物：Web SPA 保留 Slate 蓝灰底色、20px 大圆角、投影阴影与胶囊按钮（[styles.css](../../../../android-control/web/src/styles.css#L4-L66)），原生 `OverlayPalette` 在悬浮面板、全屏监控页与原生回退层沿用旧 Slate 配色与各异的圆角/无边框按钮（[OverlayPalette.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/OverlayPalette.java#L35-L67)、[VirtualDisplayPreviewActivity.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewActivity.java#L195-L248)），同时首卡缺少对 `work.phase` 所处宏观阶段的直观可视化。

本提案结合已确认的离线静态视觉预览（[静态视觉预览](preview/index.html)，已取代旧版 [已作废草稿](preview/_superseded/control-app-telemetry-preview.html)，两者均仅驻留 `maintenance/`，**不打包进 `control.apk`**），选定**单一 Zinc 中性色设计 Token 表同步重绘 Web SPA 与原生视图 + 基于既有受控 `work.phase` 白名单的四段单调只读进度轨**：

1. **视觉统一不改架构**：全量切换至 `index.html` 确立的 Zinc 灰阶（浅 `#FAFAFA / #FFFFFF / #F4F4F5 / #E4E4E7`，深 `#09090B / #111113 / #18181B / #27272A`）、1px 细描边、去卡片阴影、规范圆角（卡片 `10px` / 按钮 `7px` / 状态胶囊 `999px`）与 `tabular-nums` 等宽数值；保留浅/深语义文字阶（`--*-ink`）确保小字号对比度，保留实心红急停主按钮与低对比禁用态。
2. **结构微调拉开主次**：待命/未启动/已结束首卡保持纯白冷静面，执行中/失鲜/阻塞/修复条启用浅语义底与淡描边（`.tinted`）；主页未读角标与消息圆点统一使用蓝色，将红色收敛给停止/失鲜/阻塞与原生角标红点；全屏监控页顶栏改展示等宽显示规格、底栏置放动作标题与无边框 `只读监控` 胶囊。
3. **四段只读进度轨（准入 → 派发 → 执行 → 提交）**：在 [ControlCopy.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlCopy.java) 复用既有 `work.phase` 白名单语法，导出纯只读枚举 `phaseStage`（仅 `admitted` / `dispatch` / `execute` / `commit` / `unknown` 五值），点亮当前单段（绝不伪造累计历史），未命中一律全灭并显示 `当前阶段：未知`。
4. **明确不做**：不把 `VirtualDisplayPreviewActivity` 塞进 WebView，不改造系统授权/确认 `AlertDialog`，不依赖 Android 跨机型背景模糊（除贴边把手外悬浮窗主体保持不透明），不改动 Go 服务端业务与任何 `/api/*`、`/v1/control/*` 协议字段。

---

## 1. 问题

### 1.1 现象与代价

1. **Web 与原生表面视觉语言割裂**：Web 主界面采用 Slate 色板、20px 圆角与多层阴影（`--card-shadow` / `--sheet-shadow`），而原生悬浮球、展开面板、悬浮小窗与全屏实时监控页各自混用 `10dp` / `12dp` / `14dp` / `18dp` 圆角、无边框色块按钮与旧底色，在「点击实时预览卡片 → 跳转全屏监控页 → 切小窗/悬浮面板」的连续用户路径中观感跳跃明显。
2. **可交互按钮与只读标签边界模糊**：全屏监控页底栏 `只读监控`（无底色无胶囊容器）与顶栏 `小窗`、Web 侧部分无框文字按钮与胶囊芯片之间缺少一致的形状区分规则；「操作屏幕」选中态与首卡异常态仅靠细微字色或浅背景区分，在手机强光下层级偏平。
3. **小字号与深色三级字对比度偏弱**：在 `index.html` 早期单色提案与旧 CSS 交界处，直接拿高亮绿（`#16A34A`）/ 琥珀（`#D97706`）写 `11px` 浅底标签文本会低于 WCAG AA 4.5:1（实测约 2.8–2.9:1）；深色三级灰 `#71717A` 叠在 `#18181B` 上仅约 3.67:1，不利于等宽时间戳与键值表阅读。
4. **首卡工作进展缺少结构化锚点**：执行操作时首卡虽展示 `primaryText` 与单行 `heroSubline`，但用户难以一眼看出当前阻塞在「准入」、「确认目标/派发命令」、「屏幕采集/命令运行」还是「候选提交」阶段，只能打开「运行详情」抽屉看原始 `work.phase`。

### 1.2 证据链

- **Web 现有 Slate 色板、圆角、阴影与消息色系**：
  - [styles.css:4-66](../../../../android-control/web/src/styles.css#L4-L66) 使用 `--app-bg: #F6F7F9` / `#0B0D12`、`--app-surface: #FFFFFF` / `#141821`、`--app-surface-2: #F1F3F6` / `#1B202C`、20px 卡片圆角（[styles.css:176](../../../../android-control/web/src/styles.css#L176) `border-radius: 1.25rem`）与 `--card-shadow`、`--sheet-shadow`；[styles.css:365, 555](../../../../android-control/web/src/styles.css#L365) 已将未读徽标与消息圆点设为蓝色（`--solid-blue` / `--app-blue`）；[styles.css:511-526](../../../../android-control/web/src/styles.css#L511-L526) 将底栏主按钮设为实心红（`--solid-red`）与实心蓝（`--solid-blue`）。
  - [Home.tsx:66-92](../../../../android-control/web/src/Home.tsx#L66-L92) 的 `Hero` 卡片在待命、执行、失鲜、阻塞下使用相同纯白/深蓝灰底，仅靠圆点与文字颜色区分。
  - [Home.tsx:103-112](../../../../android-control/web/src/Home.tsx#L103-L112) 的 `Modes` 选中态使用 `--tone-soft` + `--tone` 边框 + `::after` 圆点；[Home.tsx:128-147](../../../../android-control/web/src/Home.tsx#L128-L147) 的 `PreviewCard` 为左主按钮 + 右 `pill-switch` 双区结构。
- **原生端旧 Slate 调色板、不透明约束与碎片化圆角**：
  - [OverlayPalette.java:35-67](../../../../android-control/app/src/main/java/com/mobileuse/vnext/OverlayPalette.java#L35-L67) 硬编码旧 `#141821` / `#0F172A` / `#F1F3F6` / `#E6E9EF` 取值；全类注释与 [OverlayPaletteTest.java:199-208](../../../../android-control/tests/com/mobileuse/vnext/OverlayPaletteTest.java#L199-L208) 强制 `Colors` 全部输出 `0xFF` 不透明 ARGB 且禁用态满足 `< 3.0` 低对比度（[OverlayPaletteTest.java:58-64](../../../../android-control/tests/com/mobileuse/vnext/OverlayPaletteTest.java#L58-L64)）；仅 `EdgeColors` 允许半透明耳片（[OverlayPalette.java:151-201](../../../../android-control/app/src/main/java/com/mobileuse/vnext/OverlayPalette.java#L151-L201)）。
  - [StatusOverlay.java:367-411](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L367-L411) 使用 `18dp` 面板圆角、`10dp` 按钮/副文案圆角且无按钮描边；[VirtualDisplayPreviewOverlay.java:218-221, 250, 259](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewOverlay.java#L218-L221) 使用 `12dp` 外框、`colors.accent` 边框、`6dp` 按钮圆角与 `9dp` 画布圆角。
  - [VirtualDisplayPreviewActivity.java:157-248](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewActivity.java#L157-L248) 顶栏副标题与底栏状态均显示 `state.compactStatus()`（两处重复），底栏使用 `colors.stopSurface`（浅红底而非实心红），舞台背景使用 `colors.buttonSurface`，且无顶/底栏 `1dp` 分隔线；`canvasFrame`（`:210`）与 `empty_card`（`:211`）为 `12dp`/`14dp` 无边框，`buttonBackground`（`:247`）为 `10dp` 无边框，`readOnly` 为无底框纯文本（[activity_virtual_display_preview.xml:168-173](../../../../android-control/app/src/main/res/layout/activity_virtual_display_preview.xml#L168-L173)）。
  - [styles.xml:8-30](../../../../android-control/app/src/main/res/values/styles.xml#L8-L30)（[values-night/styles.xml:1-4](../../../../android-control/app/src/main/res/values-night/styles.xml#L1-L4) 仅继承 `AppThemeDark`）与 [MainActivity.java:458-498](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L458-L498) 的窗口底色与原生回退层使用 `#F6F7F9` / `#0B0D12` 与旧 `OverlayPalette`（其中 `styleFallbackButton` 在 `:494` 用 `setBackgroundTintList`，无法画出 `1dp` 描边）。
- **Go 引擎真实 `work.phase` 集合与现有阶段映射**：
  - `internal/engine` 实际设置的工作相态覆盖：`admitted`（[operations.go:364, 462](../../../../internal/engine/operations.go#L364)、[app.go:500](../../../../internal/engine/app.go#L500)、[snap.go:136](../../../../internal/engine/snap.go#L136)）、`read`（[app_query.go:62, 221](../../../../internal/engine/app_query.go#L62)）、`act.revalidate` 与 `act.dispatch`（[act.go:141, 252](../../../../internal/engine/act.go#L141)）、`shell.preparing` / `shell.dispatch` / `shell.running` / `shell.terminating`（[shell.go:497, 571, 628, 797, 811](../../../../internal/engine/shell.go#L497)）、`snap.capture` / `snap.commit`（[snap.go:156, 181](../../../../internal/engine/snap.go#L156)）、`watch.capture` / `watch.image` / `watch.commit`（[watch.go:67, 94, 109](../../../../internal/engine/watch.go#L67)）、`wait_for.poll` / `wait_for.capture`（[wait_for.go:122, 144](../../../../internal/engine/wait_for.go#L122)），以及 `captureAndPublish` / `settleCapture` / `projectCapture` / `publishTreeAttempt` 为各工具（`observe`、`act`、`act.partial`、`act.delivery`、`app.<kind>`、`start`、`wait_for`）生成的 `.capture` / `.settle.*` / `.tree` / `.project` / `.image` / `.baseline` / `.commit`（[capture.go:220, 457, 498, 1220, 1270, 1357](../../../../internal/engine/capture.go#L220)、[settle.go:355](../../../../internal/engine/settle.go#L355)）。
  - [ControlState.java:356-442](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L356-L442) 已维护完整白名单与 `lastIndexOf('.')` 工具前缀匹配；[docs/control-protocol.md:194](../../../../docs/control-protocol.md#L194) 当前仅约定 `work.phase` 用于特定阶段文案映射；[UiSnapshotCodec.java:544-566](../../../../android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotCodec.java#L544-L566) 已将 `phase` 与 `phaseLabel` 序列化进 `control.work`（并在 `!fresh` 时整块置 `null`）。
- **现有 Web 单测与安全门禁**：
  - [App.test.tsx](../../../../android-control/web/src/tests/App.test.tsx) 依赖 `.hero`、`.tone-*`、`.pulse-ring`、`.hero-last-work`、`.history-hint`、`.mode-card`、`.preview-entry-main`、`.preview-switch-zone`、`.readiness-chip`、`#readiness-settings`、`.message-row`、`.message-dot`、`.detail-body`、`#access-component-layers`、`.access-layer-chip`、`.sheet-group` 等类名与 `aria-label`。
  - [source-guard.test.ts:21-39](../../../../android-control/web/src/tests/source-guard.test.ts#L21-L39) 严禁源码出现敏感令牌字段名与危险 DOM API。

### 1.3 为什么直觉会出错

1. **不能直接采用全半透明悬浮窗加 CSS `backdrop-filter`**：早期视觉预览想法曾给展开面板与小窗配 92% 半透明与背景模糊，但 Android `WindowManager` 悬浮窗在不同厂商 ROM 上对跨窗口实时模糊支持不一致（且受系统性能限制）。保持面板/球/小窗主体不透明（仅贴边把手半透明）才能做到预览与真机效果完全一致，并守住 `OverlayPaletteTest` 的不透明与对比度不变量。
2. **不能直接把 `act.revalidate` 放进「执行」同时把 `act.dispatch` 放进「派发」**：`act.go:141` 的 `act.revalidate` 发生在 `act.go:252` 的 `act.dispatch` 之前，若前者点亮第 3 段而后者点亮第 2 段，进度轨会在单次操作内**倒退（1 → 3 → 2 → 3 → 4）**；同样，`app(find/list)` 在 `app_query.go:62` 发出的是裸 `read` 而非派发动作，不能放进「仅 `act` 与 `shell` 经过的派发段」。把 `act.revalidate` / `act.dispatch` / `shell.dispatch` 统一归入第 2 段「派发」、`read` 归入第 3 段「执行」、`shell.preparing` 归入第 1 段「准入」，才能让全部工具时间轴严格单调向前。
3. **不能在 TypeScript 侧再写一份 `work.phase` 解析逻辑**：[ControlState.java:356-442](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L356-L442) 已有完整白名单解析器，[App.test.tsx:438-448](../../../../android-control/web/src/tests/App.test.tsx#L438-L448) 也明确约束前端不从协议枚举自建映射。将 `phaseStage` 派生留在纯 Java `ControlCopy` 并由 `UiSnapshotCodec` 透传，既消除双份维护漂移，也使纯 JVM 单测可直接验证。
4. **不能为改视觉而删掉 `styles.css` 与组件里被 `App.test.tsx` 依赖的类名挂钩**：重构视觉样式应保留语义类名并替换其视觉规则（或在组件上叠加新类名），避免破坏既有状态机与无障碍回归测试。
5. **不能为了追求“高冷统一”去掉 `--*-ink` 或改亮 `stopPending` 禁用态**：去掉深一档语义文字色会让浅色小字低于可读标准；调亮停止禁用态对比度则会让用户在停止同步中误以为按钮仍可点击。

---

## 2. 目标与非目标

### 目标

1. **单一设计 Token 驱动跨端一致**：Web SPA、原生回退层、全屏实时监控页与桌面三态/小窗悬浮控件共用同一张 Zinc 灰阶、语义色（含 `--*-ink`、`--*-border`、`--solid-*`）、圆角（`10 / 7 / 999 px`）与低对比禁用规则取值表。
2. **主次与互动可辨识**：
   - 状态胶囊（`999px` 无框淡底）与交互按钮（`7px` 边框或实底）全界面严格区分；
   - 首卡在执行/失鲜/阻塞/活动空闲/修复条采用 `.tinted` 淡底与淡边框，待命/未启动/已结束保持冷静纯白/深灰底；
   - 底部全宽急停维持实心红 + 方块图标，主页消息角标与列表未读圆点统一蓝色。
3. **四段单调进度轨落地**：在 `ControlCopy` / `UiSnapshotCodec` 导出只读 `phaseStage`（`admitted | dispatch | execute | commit | unknown`），首卡仅点亮当前段（`unknown` 时全灭并显示「当前阶段：未知」）。
4. **守住全部测试与发布门禁**：通过 `android-control/test.ps1`（纯 JVM 单测 + `tsc` + Vitest 含新增反向对照）、Go 全量测试、清单构建核验与实机三项交付。

### 非目标

- **不改**交互逻辑架构：不把 `VirtualDisplayPreviewActivity` 放入 WebView，不修改 `ensurePrimaryDisplay`、sink 归属、`replaceCanvas`、O/P 认领、STOP 语义、1Hz 同步与唤醒节拍。
- **不改**系统原生授权/确认界面：主屏共享 `AlertDialog`、原生回退层「关闭后台」`AlertDialog`、Shizuku 授权、系统权限页与 MediaProjection 弹窗维持系统默认外观。
- **不改**服务端 Go 代码（`cmd/`、`internal/`）与 `/api/*`、`/v1/control/*` 字段、`contract_version`（`48`）、14 个 MCP 工具指纹或 `ControlTone` 五态语义判定。
- **不新增**本地字体打包文件、网络加载字体、桌面模糊效果或消息删除/已读回传。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 什么都不做 | 保持现有 Web Slate + 大圆角阴影与原生各异配色/圆角 | 零改动 | Web 与原生视觉持续割裂，按钮与只读标签混淆，首卡缺少阶段进度感 |
| R2 仅调整 Web SPA CSS | 只替换 `styles.css`，不动原生 `OverlayPalette`、`VirtualDisplayPreviewActivity`、`VirtualDisplayPreviewOverlay` 与 `ControlCopy` | 改动较小，不改 `docs/` | Web 与全屏监控页/悬浮窗彻底脱节（跳转全屏页即跳回旧灰蓝圆角风格），且无四段进度轨 |
| **R3 单一 Token 统一 Web + 原生 + 受控四段进度轨（选定）** | **以 `preview/index.html` 单表同步更新 Web CSS/TSX、`OverlayPalette` 与原生布局/着色；纯 Java `ControlCopy` 派生 `phaseStage` 并修订 `docs/control-protocol.md` §5（L194）许可条** | **需同步修改 Web 与原生多处 UI 染色及单测，并执行 `docs/` 审计与整组发布交付** | **若 `OverlayPalette` 常量与 CSS token 手工漂移会再次失调，通过单一取值对照表与单测断言消除** |

**选择理由**：用户已审定 [静态视觉预览](preview/index.html) 确定的 Zinc 克制风格、语义文字阶、实心急停权重、胶囊/按钮形状区隔与四段进度轨方向；R3 一次打通 Web 与原生全部自绘表面，代价可控且不触碰 Go 引擎权威。

---

## 4. 判据

以下条目全部满足方可视为实现达标：

1. **设计 Token 与对比度达标**：
   - Web (`styles.css`) 与原生 (`OverlayPalette.java`、`values/styles.xml`、`colors_overlay.xml`) 严格使用 §6.2 取值表，无残留旧 Slate 色（`#F6F7F9`、`#0B0D12`、`#141821`、`#F1F3F6`、`#0F172A`）。
   - `OverlayPaletteTest` 覆盖全部 `5 tones × 2 themes × 2 stopPending` 共 20 组不透明组合与 10 组 `edgeOf` 半透明组合：`primaryText` / `secondaryText` / `buttonText` 对比度 `>= 4.5`、`mutedText` 相对于 `surface` 与 `buttonSurface` 对比度 `>= 4.5`、`accent` / `edge.arrow` 对比度 `>= 3.0`、`solidRedSurface`/`solidBlueSurface` 叠白字 `>= 4.5`、`unreadBadge`/`unreadDot` 统一 `0xFFDC2626`（白字对比 `4.83 >= 4.5`）、`stopPending` 禁用态内外对比度 `< 3.0`、可点 `stopText` vs `stopSurface` `> 3.0`。
   - 浅色语义文字（`--*-ink`）叠在对应 `--*-soft` 上对比度 `>= 4.5`（实测 `#1D4ED8` 5.82、`#166534` 6.31、`#92400E` 6.25、`#B91C1C` 5.54）。
2. **控件形状与首卡分层**：
   - `.pill`（连接状态、模式标签、就绪芯片、组件状态芯片、推荐角标、未读角标）与全屏页 `只读监控` 均使用 `999px` 全圆角、无边框（在 `.card.tinted` 内时使用 `--surface` 底 + `--tone-border` 以与底色分离）；交互按钮统一采用 `7px` 圆角（`--r-ctl`），并按 [preview/index.html:117-125](preview/index.html#L117-L125) 明确分成五类边界：**主动作实底**（`solid-danger`/`solid-primary`，`border: 0`）、**标准按钮 `.btn`**（`--surface` + `1px solid --border-strong`）、**轻按钮 `.btn.subtle`**（`--surface-2` + `1px solid --border`，含主题按钮 `自动`、端点/密钥操作、`全部已读`、`复制全文`、`复制摘要`、`关闭`、`小窗`）、**次级危险 `.btn.danger`**（`--red-soft` + `--red-ink` + `1px solid --red-border`）与**纯图标返回 `.btn.icon-only`**（透明无框，保留 `7px` 圆角）。
   - 首卡仅在 `standby`、`inactive`、`ended` 时保持 `--surface` 常规底；在 `working`、`starting`、`active_idle`、`recovering`、`blocked`、`stale`、`stop_pending` 时启用 `.tinted`（`--tone-soft` + `--tone-border`）；「修复横幅」同步启用 `.tinted`。
   - 「操作屏幕」选中卡带 `--tone-soft` 底、`--tone` 边框与标题右端圆点；「虚拟屏实时预览」维持左主点击区 + 右独立开关结构；底栏主操作为实心红 `停止操作`（带方块图标） / 实心蓝 `启动后台服务`（带播放图标） / 低对比禁用 `正在停止，等待服务同步…`（带旋转图标）；主页未读角标与消息列表未读圆点为蓝色。
3. **四段进度轨边界**：
   - `ControlCopy.phaseStage(String phase)` 仅返回 `"admitted"`、`"dispatch"`、`"execute"`、`"commit"`、`"unknown"` 之一，复用与 `ControlState.phaseLabel` 一致的白名单与 `lastIndexOf('.')` 规则；任意未知/空/超长原文回落 `"unknown"` 且绝不回显原文。
   - `UiSnapshotCodec` 在 `fresh == true && control.work != null` 时于 `appendControl` 的 `work` 分支内、`appendWorkFields(work, view.work)` 之后追加 `"phaseStage"`（不影响 `lastWork` 与既有字符串前缀）；在 `!fresh` 时整块 `control.work` 仍输出 `null`（不泄漏缓存阶段）。
   - `Home.tsx` 仅在 `control?.work != null && statusKind !== 'stop_pending' && statusKind !== 'inactive'` 时在首卡渲染 4 段轨（`准入 / 派发 / 执行 / 提交`），仅点亮匹配当前 `phaseStage` 的 1 段（无累计点亮、命中时不再重复打印「当前阶段」文本行）；`phaseStage === 'unknown'` 或缺失时 4 段全灭并显示 `当前阶段：未知`。
4. **原生预览与悬浮控件对齐**：
   - `StatusOverlay`（面板 `12dp` 圆角、子框/按钮 `7dp` 圆角 + `1dp` `borderStrong`/`stopBorder` 描边、悬浮球 `48dp` + `2dp` 色环、贴边把手半透明且不依赖模糊）与 `VirtualDisplayPreviewOverlay`（`10dp` 外框 + `1dp borderStrong` 描边、`28dp` 顶栏继续显示 `state.compactStatus()`、`7dp` 关闭按钮 + `1dp borderStrong`、`5dp` 软红停止标签 + `1dp stopBorder`、`10dp` 画布框）均采用新 Zinc 调色板且主体保持 `0xFF` 不透明。
   - `VirtualDisplayPreviewActivity` 采用 `pageBackground` 舞台底、顶/底栏 `1dp border` 分隔线、`canvasFrame` `10dp` 圆角 + `borderStrong`、`empty_card` `10dp` 圆角 + `border`、`returnButton` `7dp`（`surface` + `1dp borderStrong`）、`pip` `7dp`（`buttonSurface` + `1dp border`，对齐 `.btn.subtle`）、`back` `7dp` 透明无框；`stop` 从 `buttonBackground` 独立拆出为无描边 `7dp` 实底（`solidRedSurface` / `disabledSurface`，`border: 0`）；顶栏副标题展示 `PreviewLogic.displaySummary(...)`（或 `虚拟屏未创建`）；有画面时底栏显示状态点 + `state.overlayTitle()` + `999dp` 无框 `只读监控` 胶囊 + 全宽 `7dp` 实心红急停按钮（`stopPending` 时低对比禁用）；空态时隐藏状态点、状态文本、停止按钮与只读胶囊，底栏仅显示 `无画面时不显示停止按钮与只读徽标`。
5. **结构不变与回归兼容（静态预览的豁免边界）**：
   - 保持 `AccessCard` 在首页常驻展开（仅内部 `组件状态` `#access-component-layers` 按健康度折叠）、保持 `.hero-last-work` 与 `.history-hint` 留在 `.hero` 内部、保持 `Readiness` 固定渲染全部 4 枚 `.readiness-chip`（即使 `preview/index.html` 在待命总览帧中对 `AccessCard` 做了篇幅缩略，实装仍严格按 `App.test.tsx:150-171, 327, 563-746` 保持结构不变）。
   - 保留 `App.test.tsx` 依赖的 DOM 类名与无障碍标签；`source-guard.test.ts` 与 `UiSnapshotCodecTest.selfDeployStaysOutOfRuntimeSummary` 全绿；`android-control/test.ps1`、Go 全量测试、`build-release.ps1`、`verify-manifest.ps1` 及 `docs/` 审计均通过。

---

## 5. 算法

### 5.1 `ControlCopy.phaseStage(String phase)` 白名单映射

`ControlCopy` 中复用与 [ControlState.java:356-442](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L356-L442) 完全一致的工具前缀与步骤集合（同时可将 `phaseLabel` 逐步收拢到 `ControlCopy` 或保持双方前缀/步骤表同步校验），保证每个工具在完整生命周期内**严格单调向前**（绝不出现 `1 → 3 → 2` 回跳）：

```text
phaseStage(phase):
  if phase == null || phase.trim().isEmpty(): return "unknown"
  p = phase.trim()

  // 1. 裸短码精确匹配
  switch p:
    "admitted"                                   -> return "admitted"
    "dispatch"                                   -> return "dispatch"
    "read" | "capture" | "observe" | "running"   -> return "execute"
    "finished"                                   -> return "commit"

  // 2. <prefix>.<step>（按最后一个 '.' 拆分）
  dot = p.lastIndexOf('.')
  if dot <= 0 || dot == p.length() - 1: return "unknown"
  prefix = p.substring(0, dot)
  step   = p.substring(dot + 1)

  if hasToolPrefix(prefix, "wait_for"):
    "poll" | "capture" | "tree" | "image" | "project" | "baseline" -> return "execute"
    "commit"                                                       -> return "commit"
    else                                                           -> return "unknown"

  if hasToolPrefix(prefix, "snap") || hasToolPrefix(prefix, "watch"):
    "capture" | "image"                               -> return "execute"
    "commit"                                          -> return "commit"
    else                                              -> return "unknown"

  if hasToolPrefix(prefix, "observe") || hasToolPrefix(prefix, "act")
     || hasToolPrefix(prefix, "start") || hasToolPrefix(prefix, "open_app")
     || hasToolPrefix(prefix, "app") || hasToolPrefix(prefix, "shell"):
    "preparing"                                       -> return "admitted"
    "revalidate" | "dispatch"                         -> return "dispatch"
    "capture" | "tree" | "image" | "project" | "settle"
      | "read" | "baseline" | "post_observation"
      | "running" | "terminating"                     -> return "execute"
    "commit"                                          -> return "commit"
    else                                              -> return "unknown"

  return "unknown"

hasToolPrefix(prefix, tool):
  return prefix.equals(tool) || prefix.startsWith(tool + ".")
```

**典型工具时间轴校验**：

- `act(tap/scroll/swipe/text/key)`：`admitted`(1) → `act.revalidate`(2) → `act.dispatch`(2) → `act.settle.*` / `act.capture` / `act.tree` / `act.project` / `act.image` / `act.baseline`(3) → `act.commit` / `act.partial.commit` / `act.delivery.commit`(4)。
- `shell`：`admitted`(1) → `shell.preparing`(1) → `shell.dispatch`(2) → `shell.running` / `shell.terminating`(3) → `finished`(4)。
- `observe` / `start` / `app(open|claim|handoff|close|kill)` / `snap` / `watch` / `wait_for`：`admitted`(1) → [跳过第 2 段] → `capture`/`poll`/`tree`/`image`/`project`/`settle`/`baseline`(3) → `*.commit`(4)。
- `app(find|list)`：`admitted`(1) → [跳过第 2 段] → `read`(3)。

### 5.2 Web 首卡 `.tinted` 与四段进度轨投影（`Home.tsx`）

```text
isTintedHero(statusKind):
  return statusKind in {'working','starting','active_idle','recovering','blocked','stale','stop_pending'}
  // 'standby' | 'inactive' | 'ended' 返回 false，保持纯白/深灰冷静底

renderTrack(work, statusKind):
  if work == null || statusKind === 'stop_pending' || statusKind === 'inactive': return null
  segments = [
    ['admitted', '准入'],
    ['dispatch', '派发'],
    ['execute',  '执行'],
    ['commit',   '提交'],
  ]
  stage = work.phaseStage ?? 'unknown'
  渲染 4 格，仅当 key === stage 时附加 .on（亮条 + --tone-ink 加粗）
  if stage === 'unknown':
    在轨道下渲染受控提示「当前阶段：未知」
```

### 5.3 原生 `OverlayPalette` 合成与对比度不变量

- `OverlayPalette.Colors` 新增字段：`pageBackground`（`#FAFAFA` / `#09090B`）、`mutedText`（`#6B6B74` / `#8E8E98`，即 `--text-3`）、`borderStrong`（`rgba(9,9,11,.20)` / `rgba(255,255,255,.20)` 叠在 `surface` 上合成的 `0xFF` ARGB）、`stopBorder`（可点时为 `--red-border` 叠 `surface`，`stopPending` 时与 `disabledSurface` 同色无边）、`solidRedSurface`（`#DC2626`）、`solidBlueSurface`（`#2563EB`）、`solidButtonText`（`0xFFFFFFFF`）、`disabledSurface`（`#E4E4E7` / `#27272A`）。
- 明确 `TONE_NEUTRAL` `accent` 取 `--neutral`（`0xFF71717A`），而三级文字 `Colors.mutedText` 取 `--text-3`（`#6B6B74` / `#8E8E98`）；`OverlayPaletteTest` 断言 `contrast(surface, mutedText) >= 4.5` 与 `contrast(buttonSurface, mutedText) >= 4.5`。
- `unreadBadge` 与 `EdgeColors.unreadDot` 双主题统一取 `solidRedSurface`（`0xFFDC2626`），确保深色模式下红底白字角标对比度同样达标（`4.83 >= 4.5`）。
- 悬浮面板与小窗停止按钮继续使用 `stopSurface`（`red-soft` 叠 `surface`）+ `stopText`（`--red-ink`）+ `1dp stopBorder`（浅/深对比均 `> 5.5`）；全宽底栏（全屏监控页、原生回退层）使用 `solidRedSurface` + `solidButtonText`（对比度 `4.83`）及 `solidBlueSurface` + `solidButtonText`（对比度 `5.17`）。
- 仅 `EdgeColors`（贴边把手）保留半透明表面：neutral `surface` 为浅 `0xADFFFFFF`（68%）/ 深 `0xB8111113`（72%）、`border` 为 `--border-strong`（浅 `0x3309090B` / 深 `0x33FFFFFF`）、`arrow` 为 `--overlay-arrow`（浅 `0xC718181B` / 深 `0xD1FAFAFA`）；语义色取对应不透明 `accent` 箭头、`EDGE_TONE_BORDER_ALPHA = 0x73` 描边、不透明 `unreadDot = 0xFFDC2626`。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `android-control/app/src/main/java/com/mobileuse/vnext/ControlCopy.java` | 新增纯 Java `phaseStage(String phase)` 与 `hasToolPrefix`；不改既有文案函数返回 |
| `android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java` | `:391-394` `wait_for` 分支补入 `case "baseline": return "基线确认";`，与 `ControlCopy.phaseStage` 及 `capture.go:457` 对齐 |
| `android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotCodec.java` | 在 `appendControl`（`:507-509`）写出 `control.work` 时，于 `appendWorkFields(work, view.work)` **之后**追加 `work.string("phaseStage", ControlCopy.phaseStage(view.work.phase))`；不改 `lastWork` 与 `runtimeSummary()` |
| `android-control/app/src/main/java/com/mobileuse/vnext/PreviewLogic.java` | 新增纯 Java `displaySummary(int displayId, int width, int height, int densityDpi)`：仅当 `displayId > 0 && width > 0 && height > 0 && densityDpi > 0` 时返回 `VD ID <id> · <w>×<h> · <dpi>dpi`，否则回落 `虚拟屏未创建` |
| `android-control/app/src/main/java/com/mobileuse/vnext/OverlayPalette.java` | 全量切换至 Zinc Token（含 `--*-ink`、`--*-border`、`--solid-blue`/`--solid-red`、`--text-3` 提亮、`--neutral = 0xFF71717A`），扩展 `Colors`（`pageBackground`、`mutedText`、`borderStrong`、`stopBorder`、`solidRedSurface`、`solidBlueSurface`、`solidButtonText`、`disabledSurface`）与 `EdgeColors`（`unreadBadge`/`unreadDot` 统一 `0xFFDC2626`） |
| `android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java` | 对齐圆角（面板 `12dp`、子条/按钮 `7dp`）与 `1dp` `borderStrong`/`stopBorder` 描边，保持不透明主体与既有手势/排除区 |
| `android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewOverlay.java` | `:218-221` 外框改 `10dp` 圆角 + `borderStrong` 1dp 描边；`:250` 关闭按钮 `7dp` 圆角 + `borderStrong` 描边、停止标签 `5dp` 圆角 + `stopBorder` 1dp 描边；`:259` 画布框 `10dp` 圆角；保持 `28dp` 顶栏、`state.compactStatus()` 文案与 `0xFF` 不透明主体 |
| `android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewActivity.java` & `res/layout/activity_virtual_display_preview.xml` & `res/values/strings.xml` | 舞台底色切换 `pageBackground`；顶/底栏补 `1dp border` 分隔线；`canvasFrame`（`:210`）改 `10dp` + `borderStrong`；`empty_card`（`:211`）改 `10dp` + `border`；将 `stopBackground`（`:233`）从 `buttonBackground` 拆出为无描边 `7dp` 实底（`solidRedSurface` / `disabledSurface`）；`buttonBackground` 改 `7dp`（`returnButton` 用 `surface` + `1dp borderStrong`，`pip` 用 `buttonSurface` + `1dp border`，`back` 用 `7dp` 透明无框）；顶栏副标题展示 `PreviewLogic.displaySummary(...)`；`preview_activity_tone_dot` 移至底栏；有画面时底栏显示状态点 + `state.overlayTitle()` + `999dp` 无框 `只读监控` 胶囊 + 全宽 `7dp` 实心红急停按钮（`stopPending` 时低对比禁用）；空态时隐藏底栏状态行与按钮，仅保留 `无画面时不显示停止按钮与只读徽标` 提示 |
| `android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java` | `applyTheme`（`:483-487`）与 `styleFallbackButton`（`:492-498`）改用 `RippleDrawable` + `GradientDrawable` 替换 `setBackgroundTintList`：`7dp` 圆角，`fallbackStop` 用 `solidRedSurface` + `solidButtonText`（`stopPending` 时切 `disabled` 低对比），`fallbackStart` 用 `solidBlueSurface` + `solidButtonText`，`fallbackShutdown`/`fallbackReload` 用 `buttonSurface` + `primaryText` + `1dp borderStrong` 描边 |
| `android-control/app/src/main/res/{values/styles.xml,values/colors_overlay.xml,layout/overlay_*.xml,drawable/overlay_*.xml}` | 同步 `AppThemeLight`/`AppThemeDark` 底色（`#FAFAFA`/`#FFFFFF` 与 `#09090B`/`#111113`）、XML 兜底色与默认圆角（`12dp`/`7dp`）；`values-night/styles.xml` 仅继承 `AppThemeDark` 无需修改 |
| `android-control/web/src/styles.css` | 替换为 §6.2 Zinc CSS Token 表；去掉卡片与抽屉阴影；更新 `.card.tinted`、`.pill`（999px）、五类 `.btn` 边框规则（实底/`.btn`/`.btn.subtle`/`.btn.danger`/`.btn.icon-only`）、`.mode-card` 选中态、`.preview-entry-card`、`.track` 四段轨、`.message-dot`（蓝）、`.stop-dock` 实心按钮与低对比禁用态；显式重写/移除 `.mode-pill:not(.tone-amber)`（`:202`）、`.readiness-chip`（`:349`）、`.access-layer-chip.tone-green`（`:463-467`）及 `.unread-badge` 实蓝底（`:365` 改为 `--blue-soft` + `--blue-ink`）；保留 `.stop-pending:disabled { opacity: 1 }`（`:526`）与既有语义类选择器 |
| `android-control/web/src/{Home.tsx,Messages.tsx,RuntimeSheet.tsx,App.tsx,ui.tsx,bridge/types.ts,bridge/mock.ts}` | `Work` 类型补充可选 `phaseStage`；`Home.tsx` 接入首卡 `.tinted` 分级、四段进度轨（`stop_pending`/`inactive` 隐藏，命中仅亮单段，仅 `unknown` 显字）、主题按钮统一采用 `.btn.subtle`（`7px` + `--border` + 图标）、`PreviewCard` 与 `AccessCard` 保持原有 DOM 结构与折叠边界仅换新样式；`mock.ts` 同步 `0.64.0`/`48` 及 `phaseStage` 示例 |
| `android-control/tests/com/mobileuse/vnext/{ControlCopyTest.java,UiSnapshotCodecTest.java,OverlayPaletteTest.java,PreviewLogicTest.java}` | 增补 `phaseStage` 白名单/未知收敛/单调性/反向对照、`OverlayPalette` 新色值与 `mutedText >= 4.5` 等对比度断言、`PreviewLogic.displaySummary` 用例 |
| `android-control/web/src/tests/App.test.tsx` | 增补首卡 `.tinted` 分级、四段进度轨（单段点亮/不累计/`stop_pending` 隐藏/未知全灭 + 反向对照）、蓝色未读徽标等测试，并保持既有全部用例通过 |
| `release/versions.json` 及生成文件 | 仅改 `release_version`（`0.63.0` → `0.64.0`）、`android_version_code`（`65` → `66`）、`source_commit`，`contract_version` 维持 `48`；运行 `scripts/generate-version.ps1` 更新 4 个生成文件 |
| `docs/{control-protocol.md,phone-operations.md,release.md,architecture.md,benchmark.md,interface.md,runbook.md}` | 修订 `docs/control-protocol.md` §5（L194）补「`work.phase` 四段只读进度轨映射许可」；更新 `docs/phone-operations.md` §1 首页/监控页描述；同步全部 6 处 `docs/` 中的 `release_version`（`0.64.0`）与 `android_version_code`（`66`）引用；提交前必过独立只读文档审计 |

### 6.2 配置与取值

不新增持久化偏好、`SharedPreferences` 键、HTTP 端点或超时常量；Web 与原生共用以下单一视觉 Token 表（与 [preview/index.html](preview/index.html#L9-L47) 一致）：

| 用途 | Web 变量 / 原生常量 | 浅色 | 深色 |
| --- | --- | --- | --- |
| 页面底 | `--bg` / `SURFACE_0` | `#FAFAFA` | `#09090B` |
| 卡片底 | `--surface` / `SURFACE` | `#FFFFFF` | `#111113` |
| 次级面 / 控件底 | `--surface-2` / `SURFACE_2` | `#F4F4F5` | `#18181B` |
| 轨道未点亮 / 禁用底 | `--surface-3` / `SURFACE_3` | `#E4E4E7` | `#27272A` |
| 1px 描边 | `--border` / `BORDER` | `rgba(9,9,11,.10)` | `rgba(255,255,255,.10)` |
| 强描边 / 按钮边界 | `--border-strong` / `BORDER_STRONG` | `rgba(9,9,11,.20)` | `rgba(255,255,255,.20)` |
| 主文字 | `--text` / `TEXT` | `#18181B` | `#FAFAFA` |
| 次文字 | `--text-2` / `TEXT_2` | `#52525B` | `#A1A1AA` |
| 三级文字 / 标签 | `--text-3` / `TEXT_3` | `#6B6B74` | `#8E8E98` |
| 五态强调（点 / 线 / 环） | `--blue` `--green` `--amber` `--red` `--neutral` | `#2563EB` `#16A34A` `#D97706` `#DC2626` `#71717A` | `#3B82F6` `#22C55E` `#F59E0B` `#EF4444` `#71717A` |
| 语义文字阶 | `--*-ink` / `*_INK` | `#1D4ED8` `#166534` `#92400E` `#B91C1C` `#52525B` | `#60A5FA` `#4ADE80` `#FBBF24` `#F87171` `#A1A1AA` |
| 语义淡底 / 淡描边 | `--*-soft` / `--*-border` | `10–12%` 底 / `22–32%` 描边 | `14–16%` 底 / `24–34%` 描边 |
| 实心主动作底（启动 / 急停） | `--solid-blue` / `--solid-red` | `#2563EB` / `#DC2626` | `#2563EB` / `#DC2626` |
| 停止禁用文字 | `--stop-disabled-text` | `rgba(24,24,27,.30)` | `rgba(250,250,250,.30)` |
| 贴边把手底 / 箭头 | `--overlay-handle` / `--overlay-arrow` | `rgba(255,255,255,.68)` / `rgba(24,24,27,.78)` | `rgba(17,17,19,.72)` / `rgba(250,250,250,.82)` |
| 圆角体系（卡 / 按钮 / 胶囊） | `--r-card` / `--r-ctl` / `--r-pill` | `10 px / 7 px / 999 px` | `10 px / 7 px / 999 px` |

### 6.3 日志与可观测性

- 不新增或修改任何 `DiagnosticLog` 事件与字段。
- `UiSnapshotCodec.runtimeSummary()` 保持既有的六组受控摘要与不含 URL/令牌/新开关不变式。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（`AGENTS.md` #1） | 不变：JS 与原生视觉层仅只读消费快照，`phaseStage` 在纯 Java 侧投影且绝不参与会话/显示/输入判定 |
| STOP 不等待（`AGENTS.md` #2） | 不变且可辨识度增强：全宽实心红急停按钮 + 原生回退 0ms STOP 保持，`stopPending` 维持低对比不可误点禁用态 |
| 严格接入与三态（`AGENTS.md` #6/#7） | 不变：不触碰 Go JSON 解码、O/P 认领或协议结构 |
| 日志与消息边界（`AGENTS.md` #10/#14） | 不变：未命中 `work.phase` 白名单回落 `"unknown"` 绝不回显原文；消息仍仅存本机不上报 |
| 单一版本源与文档审计（`AGENTS.md` #13/#15） | 遵循：仅改 `release/versions.json` 生成常量；修订 `docs/` 后提交前必须由独立只读审计 subagent 给出 `clean` 结论 |
| 主屏驻留（`PrimaryDisplayUi`） | 不变：控制页与全屏监控页均继续在主屏运行校验 |

### 6.5 契约与文档影响

- **协议契约**：`/api/*` 与 `/v1/control/*` 字段及 `contract_version = 48` **不变**。
- **`docs/` 同步修订**：
  1. [docs/control-protocol.md](../../../../docs/control-protocol.md#L194) §5（L194）补一条许可：允许控制 App 复用同一受控白名单将 `work.phase` 映射为首卡四段只读进度轨阶段（未知回落 `"unknown"` 且四段全灭，不回显服务原文，不参与授权/停止/完成判定），并同步 L40 `"app_version": "0.64.0"`。
  2. [docs/phone-operations.md](../../../../docs/phone-operations.md#L11-L16) §1 简要更新首页进度轨与全屏监控页只读状态展示描述（不涉及过程词或未实现承诺）。
  3. 随本次版本源变更（`0.64.0` / `66` / 契约 `48`），同步更新其余 5 处现行版本引用：[docs/release.md](../../../../docs/release.md#L32-L37) §2、[docs/architecture.md](../../../../docs/architecture.md#L336) §10（L336）、[docs/benchmark.md](../../../../docs/benchmark.md#L5)（L5）、[docs/interface.md](../../../../docs/interface.md#L471) §10（L471）与 [docs/runbook.md](../../../../docs/runbook.md#L56) §4（L56）。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. 消除 Web 主界、原生回退层、全屏实时监控页与三态/小窗悬浮窗之间的色板、圆角、阴影与按钮边界割裂。
2. 修复浅底语义小字与深色三级灰文本的对比度隐患，统一 `pill`（胶囊）与 `btn`（矩形按钮）形状语义，降低误触与扫视成本。
3. 在首页首卡提供受控、单调、诚实的四段执行阶段指示，且未知相态绝不猜词或回显服务原文。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 主屏共享确认框、关后台原生确认框及系统权限弹窗仍呈系统原生风格 | 这些弹窗是授权闸门或系统级对话框（[MainActivity.java:859, 900](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L859)），故意保留系统权威样式不改造 |
| 快速短操作（< 1 秒）在四段进度轨上可能跳过中间段（如直接从 `admitted` 跳到 `commit`） | 控制同步通常约 1 Hz（[docs/control-protocol.md:32](../../../../docs/control-protocol.md#L32)），前端仅拿到当前快照而非历史流；为防止伪造历史，设计上只点亮当前段不做累计点亮 |
| 悬浮面板与悬浮小窗在桌面不呈毛玻璃半透明 | Android 不同系统对跨窗口模糊支持不一；为保障叠在任意应用上的可读性与 `OverlayPaletteTest` 不透明不变量，主体保持纯色不透明，仅贴边把手半透明 |
| 无法解决服务连接中断、虚拟屏创建失败或 Shizuku 授权缺失本身的根因 | 本提案只改 UI 视觉与只读阶段投影，不改变设备执行链与恢复引擎 |

### 7.3 成本

- **包体与运行时成本**：不引入任何字体文件或新 npm/AAR 依赖；`ControlCopy.phaseStage` 为纯内存 `switch` 与前缀判断，耗时可忽略；`control.work` 仅增加一个固定短枚举键 `"phaseStage"`（在 `!fresh` 时整块置 `null`）。
- **无额外 IPC/网络成本**：不增加任何 `/v1/control/sync` 往返、磁盘读写或诊断日志量。

---

## 8. 验证计划

### 8.1 单元测试与构建检查

| 用例 / 命令 | 期望 |
| --- | --- |
| `ControlCopyTest`（新增 `phaseStage` 用例 + **反向对照**） | 覆盖 `admitted`、`shell.preparing`、`dispatch`、`act.revalidate`、`act.dispatch`、`shell.dispatch`、`read`、`observe.*`、`snap.*`、`watch.*`、`wait_for.*`（含 `wait_for.baseline`）、`app.open.*`、`act.partial.*`、`*.settle.*`、`*.commit`、`finished` 全白名单与单调顺序；未知字符串/`null`/空白/超长报文回落 `"unknown"`；**反向对照**：移除或篡改 `phaseStage` 匹配分支后测试必红 |
| `UiSnapshotCodecTest`（含 `!fresh` 抑制与 `runtimeSummary` 守卫） | `work` 写出 `"phaseStage"` 仅取受控五值且置于 `appendWorkFields` 之后；`!fresh` 时 `work` 整块为 `null` 不泄露旧 `phaseStage`；`lastWork` 与 `runtimeSummary()`（6 组不含 URL/令牌）零回归 |
| `OverlayPaletteTest`（更新至 Zinc Token + **反向对照**） | 验证全部 20 组 `Colors` 全不透明、10 组 `EdgeColors` 半透明对比达标、`mutedText` 相对 `surface` 与 `buttonSurface` 均 `>= 4.5`、`solidRedSurface`/`solidBlueSurface` 与白字 `>= 4.5`、`unreadBadge`/`unreadDot` 为 `0xFFDC2626`、`stopPending` 内外对比 `< 3.0`；**反向对照**：把暗色 `--text-3` 改回 `#71717A` 或把 `stopPending` 改亮后测试必红 |
| `PreviewLogicTest`（新增 `displaySummary` 用例） | 验证正常 `VD ID <id> · <w>×<h> · <dpi>dpi` 与 `displayId <= 0`/非法/空尺寸回落 `虚拟屏未创建` |
| `App.test.tsx` + `source-guard.test.ts`（`./android-control/test.ps1` 全量跑通） | 保留既有全部用例通过（含 `AccessCard` 首屏常驻、`.hero-last-work`/`.history-hint` 在 `.hero` 内、4 枚 `.readiness-chip`）；新增验证首卡 `.tinted`（执行/失鲜/阻塞有、待命/未启/已结束无）、四段轨单段点亮（含 `act.revalidate` → `派发`、`app.open.capture` → `执行`、`stop_pending` 隐藏、`unknown` 全灭 + `当前阶段：未知`）及**反向对照**（未传或 `unknown` 时不得点亮任意段）、蓝色未读徽标；`tsc --noEmit` 与安全守卫全绿 |
| Go 全量测试（`./scripts/test-nonengine.ps1` 与 `./scripts/test-engine.ps1`） | 确认 `version_generated.go` 与全仓 Go 测试无回归 |

### 8.2 实机 / 系统级与发布交付（`AGENTS.md` 第 19 条）

按发布交付默认范围执行三项交付：

1. **构建与双清单核验（干净已提交源码树）**：
   - 运行 `./scripts/generate-version.ps1 -Check`、`./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`；
   - 运行 `./scripts/build-host-tools.ps1` 与 `./scripts/build-host-tools.ps1 -VerifyOnly`，完成同源码提交 `build/mcp-probe.exe` 磁盘替换与清单校验。
2. **手机单 APK 覆盖安装（保留 App 私有数据）与最小实机闭环**：
   - 确认无在途活动会话后执行 `adb install -r build/release/control.apk`；验证现有私有配置、接入密钥、恢复账本与本地消息完整保留；
   - 打开控制 App（在浅色与深色模式均抽检）：核对首页 Zinc 卡片/描边/胶囊与按钮形状区分、`.tinted` 首卡与修复横幅、主屏共享模式选中态及原生 `AlertDialog` 保持系统样式；
   - 启动会话并触发 `act`/`observe` 操作，实机观察首卡四段进度轨单段点亮与刷新，进入全屏实时监控页核对顶栏等宽规格、底栏状态点、`只读监控` 胶囊与实心红急停按钮，切至悬浮球/贴边把手/展开面板/悬浮小窗核对实体不透明底、把手半透明与 1Hz 更新，并通过控制页/悬浮窗执行一次真实 `STOP` 确认立刻切入低对比禁用态并收敛。
3. **独立探针验证与宿主边界**：
   - 使用本次构建替换的 `build/mcp-probe.exe` 经 `adb forward` 转发手机设备服务端口（`18880`）与 HTTP MCP 端口（`18882`），独立验证手机端 HTTP MCP 与受控会话闭环；
   - 依赖方 Agent 的配置更新与重连由用户自行处理，不作为本提案阻塞条件。

### 8.3 记录

验证结果写入 `maintenance/verification/control-app-telemetry-console.md`，写明实现提交 hash、构建环境、测试命令与真实输出，并按规则严格区分**磁盘替换**、**独立进程验证**、**实机观测项**与**依赖方切换**。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 整体视觉基准 | 采用 Zinc 灰阶、1px 细描边、`10 / 7 / 999 px` 圆角体系，Web 卡片与抽屉去阴影，原生浮层主体不透明 |
| 对比度与文字阶 | 保留 `--*-ink` 语义文字阶（`>= 4.5`）并提亮深色 `--text-3` 至 `#8E8E98`（浅色 `#6B6B74`） |
| 急停按钮与颜色分工 | 全宽底栏「停止操作」保持实心红 + 方块图标（`stopPending` 低对比禁用态 + 旋转图标）；次级危险动作走浅红底 + 红描边；主页消息未读角标/圆点统一蓝色 |
| 首卡与控件区分 | 待命/未启/已结束保持纯白/深灰底，其余活动/异常/修复态启用 `.tinted`；胶囊与按钮形状彻底分离 |
| 四段进度轨归属 | 纯 Java `ControlCopy.phaseStage` 衍生（单调白名单映射 + `unknown` 兜底全灭），前端仅作只读投影 |
| 系统弹窗与模糊边界 | 授权/确认 `AlertDialog` 保持系统样式；桌面悬浮窗主体不依赖跨机型背景模糊 |

### 9.2 未决

- **无未决项**：视觉方案、轨道白名单边界、原生/Web 落点及 `docs/` 修订范围已在本提案内闭环（若用户对 `docs/control-protocol.md` §5（L194）修订或默认发布三项交付范围有调整，请在确认本提案时一并指定）。

---

## 10. 实施顺序

1. **S0（版本与分支基线确认）**：确认当前工作树干净，按 `release/versions.json` 更新版本号（`0.64.0` / `66` / `48`）并立即运行 `./scripts/generate-version.ps1` 生成常量文件。
2. **S1（纯 Java 核心与单测，可与 S2 并行）**：实现 `ControlCopy.phaseStage`、`ControlState.phaseLabel`（`wait_for.baseline`）、`UiSnapshotCodec` 的 `work.phaseStage` 序列化、`PreviewLogic.displaySummary` 与新版 `OverlayPalette`；补齐并跑通 `ControlCopyTest`、`UiSnapshotCodecTest`、`OverlayPaletteTest`、`PreviewLogicTest`（含反向对照）。
3. **S2（Web SPA 视觉重构与单测，可与 S1 并行）**：更新 `styles.css`、`Home.tsx`、`Messages.tsx`、`RuntimeSheet.tsx`、`ui.tsx`、`types.ts`、`mock.ts` 与 `App.test.tsx`。
4. **S3（Android 原生视图与资源接线）**：更新 `StatusOverlay.java`、`VirtualDisplayPreviewOverlay.java`、`VirtualDisplayPreviewActivity.java`、`MainActivity.java` 及 `res/` 下样式、颜色、文案、布局与 drawable 资源。
5. **S4（文档同步、集中全量测试与文档审计）**：同步更新 7 份受影响 `docs/`；代码与文档全部收敛后集中运行 `./scripts/generate-version.ps1 -Check`、`./android-control/test.ps1`、`./scripts/test-nonengine.ps1` 与 `./scripts/test-engine.ps1`（遵循 `AGENTS.md` 第 24 条）；提交前交**独立只读文档审计 subagent** 取得 `clean` 结论。
6. **S5（提交实现与发布构建核验）**：提交代码、`docs/` 与生成常量文件；在干净已提交树下运行 `build-release.ps1`、`verify-manifest.ps1`、`build-host-tools.ps1` 与 `-VerifyOnly`。
7. **S6（实机覆盖部署、最小闭环与独立探针）**：执行 `adb install -r build/release/control.apk`、实机视觉与功能闭环验收、双端口转发下的 `build/mcp-probe.exe` 独立验证。
8. **S7（提案归档与验证记录）**：另起提交将本目录移入 `maintenance/proposals/implemented/control-app-telemetry-console/`，重写相对链接、补写 §11 并落盘 `maintenance/verification/control-app-telemetry-console.md` 与 `maintenance/status.md`。

---

## 11. 实现结果

实现提交：`4245845df602e1f4003aaa05a56663117569fa1c`（分支 `master`，2026-12-10）。
实现与验证记录：[control-app-telemetry-console.md](../../../verification/control-app-telemetry-console.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 单一 Zinc Token 表（Web CSS + 原生 `OverlayPalette`） | `android-control/web/src/styles.css` 全量重写（移除 `--app-*`/Slate 底色、大圆角、投影与 `backdrop-filter`；语义 ink/soft/border 文字阶、圆角 `10/7/999px`、实心红 `#DC2626`/蓝 `#2563EB`）；`OverlayPalette.java` 重写为 16 色合成表 + `EdgeColors`，对比度不变量（文字 `≥4.5`、accent `≥3.0`、禁用停止 `<3.0`）由单测覆盖 |
| 首卡 `.tinted` 区分与胶囊/按钮形状分离 | `Home.tsx` 的 `tintedStatusKinds`（working/starting/active_idle/recovering/blocked/stale/stop_pending）与 `.card.tinted`；`.pill` 全圆角无边框、`.btn` 5 类边界；`Messages.tsx`/`RuntimeSheet.tsx` 按钮改 `btn subtle`/`btn icon-only` |
| 四段只读进度轨（准入 → 派发 → 执行 → 提交） | 纯 Java `ControlCopy.phaseStage`（单调白名单映射 + `unknown` 兜底）→ `UiSnapshotCodec` 写入 App 本地快照字段 `work.phaseStage`（不进入 `/v1/control/sync` 载荷）→ `Home.tsx` 单段点亮、未知四段全灭并提示「当前阶段：未知」 |
| `wait_for.baseline` 文案补齐 | `ControlState.java` 新增 `case "baseline": return "基线确认";` |
| 全屏预览页重绘 | `VirtualDisplayPreviewActivity.java`：等宽规格行（`PreviewLogic.displaySummary`）、顶/底栏单边 1dp 分隔线、底栏状态点+运行标题+「只读监控」胶囊、全宽实心红停止、空态隐藏停止与徽标并显示新底栏提示 |
| 原生浮层重绘 | `StatusOverlay.java`（面板 12dp + borderStrong 描边、副标题胶囊、按钮 7dp+1dp 描边、停止用 stopBorder；小球 accent 环与边缘把手 token）、`VirtualDisplayPreviewOverlay.java`（外框 10dp + borderStrong 前景描边、关闭/停止/提示圆角）、`MainActivity.java`（回退层 Ripple+StateList：停止实心红、启动实心蓝、次级按钮实底+描边） |
| 资源与文案 | `res/values(-night)/styles.xml`、`colors_overlay.xml`、`drawable` 圆角 12/7、`strings.xml` 新增 `preview_empty_footer_hint`、预览页布局等宽顶栏与胶囊内边距 |
| 版本与契约 | `release/versions.json` → `0.64.0` / Android `66` / 契约 `48`，`scripts/generate-version.ps1` 生成常量；`docs/` 7 处版本引用与 `control-protocol.md` §5 许可条、`phone-operations.md` §1 描述同步修订 |
| 单测 | `ControlCopyTest`（phaseStage 白名单/时间线/`stageOrdinal` 单调/反向对照）、`UiSnapshotCodecTest`（`phaseStage` 受控五值、非 fresh 不泄漏、历史摘要不带该字段）、`OverlayPaletteTest`（重写：20 组合不透明与对比度、实心面、禁用 `<3.0` 反向对照、Edge token）、`PreviewLogicTest`（`displaySummary` 格式化）、`App.test.tsx` 新增 15 项（tinted 集合、单段点亮、无轨分支、反向对照） |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| `App.tsx`、`ui.tsx` 未改动 | S2 核对现有结构与无障碍标记后无必要改动；实际变更集中在 `styles.css`、`Home.tsx`、`Messages.tsx`、`RuntimeSheet.tsx`、`bridge/*` 与测试 |
| 全屏页空态底栏复用 `preview_activity_status` | 未新增独立提示视图；无画面时同一控件显示新字符串 `preview_empty_footer_hint`，停止按钮与只读徽标隐藏 |
| `MainActivity` 回退层次级按钮禁用态无描边 | 启用时实底+描边，禁用时仅切底色与文字色；与预览页按钮在禁用帧存在 1dp 描边差异，属实现取舍 |
| 顶/底栏分隔线实现 | 以 `LayerDrawable` 单边外移裁剪出一条 1dp 线，未新增分隔 View |
| mock `lastWork` 显式构造 | 避免对象展开把 `phaseStage` 意外带入历史摘要；`UiSnapshotCodecTest` 断言历史摘要不含该字段 |
| 独立实现审核后的修正 | 审核发现并修正：README 徽标与版本基线（`0.63.0/65` → `0.64.0/66`）、`release.md` 的 `source_commit`、`StatusOverlay` 面板描边改 borderStrong、Activity 顶/底栏改为单边分隔线；`.btn.solid-danger`/`.solid-primary` 按提案五类按钮定义保留 |

---

## 附：本提案不改变的事项

- Go 服务端（`cmd/`、`internal/`）全部源码、状态锁、会话/O/P 认领、设备执行链与 `/api/*`、`/v1/control/*` 协议字段及 `contract_version`（`48`）。
- 14 个 MCP 工具注册表、Schema、描述与工具目录指纹。
- `ControlTone` 五态语义分类（`blue`/`green`/`amber`/`red`/`neutral`）与 `UiSnapshotCodec.runtimeSummary()` 六组剪贴板摘要结构。
- `MainActivity` 0ms 原生 STOP 兜底机制、主屏驻留校验（`PrimaryDisplayUi`）、接入密钥按需揭示与切走清除安全边界、本地消息 256 条 / 1 MiB 存储与不上报已读边界。
- `VirtualDisplayHost`、`VirtualDisplayRenderer`、`RootDisplayConnection`、`VirtualDisplayPreviewActivity` 的纹理绑定、sink 切换与 `replaceCanvas` 正确性逻辑。
- `StatusOverlay` 与 `VirtualDisplayPreviewOverlay` 的触摸拖动、贴边、双击缩放、手势排除区与 `FLAG_NOT_FOCUSABLE` 交互几何。
- 系统原生 `AlertDialog`（主屏共享确认、回退层关闭后台确认）、Shizuku 授权与系统设置跳转界面样式。
