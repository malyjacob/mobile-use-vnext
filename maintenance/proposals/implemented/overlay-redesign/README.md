# 提案：控制 App 悬浮控件精简三态与交互重设计

状态：已实现（实现提交 `5a53f827230e191644bd15fcad846123f80cbe79`，2026-11-30）。
基线提交：`99f0b32f84cb46ec61dbb499824668e9dc2398bf`（分支 `master`，`2026-11-30`）。
实现与验证：[验证记录](../../../verification/overlay-redesign.md)。
适用范围：控制 App（`android-control`，`com.mobileuse.vnext`）主屏原生悬浮控件 `StatusOverlay` 及其视觉调色板、布局/矢量资源与单元测试。
影响范围：`android-control/app/src/main/java/com/mobileuse/vnext/`（`StatusOverlay.java`、`OverlayPalette.java`、新增 `OverlayLogic.java`、`ControlState.java`）、`android-control/app/src/main/res/`（`layout/`、`drawable/`、`values/`）、`android-control/tests/`（`OverlayPaletteTest.java`、新增 `OverlayLogicTest.java`）、`android-control/test.ps1`、`release/versions.json` 及生成文件、`docs/`（`architecture.md`、`control-protocol.md`、`interface.md`、`release.md`、`phone-operations.md`）。
契约（`/api/*` 字段与 `contract_version`）：不改变。`/api/*`、`/v1/control/sync`、`/v1/control/stop`、`contract_version`（保持 `37`）与工具目录指纹不变；随发行仅递增 `release_version`（`0.42.0` → `0.43.0`）与 `android_version_code`（`44` → `45`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`StatusOverlay.java`、`OverlayPalette.java`、`ControlState.java`、`ControlService.java`、`MainActivity.java`、`OverlayPaletteTest.java`、`android-control/test.ps1`、`release/versions.json`）。

---

## 0. 摘要

控制 App 主界面已完成现代 WebView SPA 重构（含完整「运行详情」底部抽屉），但主屏原生悬浮控件 `StatusOverlay` 仍沿用四态结构（`ball` / `edge_handle` / `bar` / `window`），存在贴边把手过厚且文字挤裁、悬浮栏/悬浮窗主文案最多重复 3 次、详情 8 行硬截断、三颗 48dp 大按钮冗余占屏以及展开/收起交互生硬等问题。本提案采用已通过离线交互预览（[交互预览原型](preview/overlay-preview.html)，仅作 `maintenance/` 设计参考，不打包进 `control.apk`）确认的**精简三态方案**：

1. **贴边把手（`edge_handle`）**：收窄为 `14dp × 60dp` 半透明耳片，去掉所有文字，仅显示一枚 `10dp × 26dp` 宽幅向内矢量箭头与顶部 `5dp` 未读红点；轻点直接展开面板（1 步直达「停止操作」），沿边上下拖动调高度，向屏内拉出 `>44dp` 可恢复悬浮球。
2. **悬浮球（`ball`）**：保留现行 `48dp × 48dp` 圆形双行 + `2dp` 语义状态环样式；拖动到屏边 `<=16dp` 松手自动吸边收起，轻点展开面板。
3. **极简悬浮面板（`panel`，合并原 `bar` 与 `window`）**：`260dp` 宽单卡片，整行可拖动顶栏（状态圆点 + 可选脉冲 + 单行主标题 + `缩为球`/`贴边收起` 图标按钮）+ 按需副文案（正常待命完全隐藏，绝不重复主标题或堆砌诊断键值）+ 单行操作区（`停止操作`/`停止中`、`消息` 带右上角未读浮标、`控制`）；通过 `FLAG_NOT_FOCUSABLE | FLAG_WATCH_OUTSIDE_TOUCH` 实现点击面板外部时透传下层应用点击并自动缩回悬浮球。

本提案**不改变** `/api/*` 或 `/v1/control/*` 协议、不修改 `ControlService` 停止/授权权威、不修改 `UiSnapshotMapper` / WebView 快照字段，也不改变现有 `OverlayPalette.Colors` 不透明色板契约。

---

## 1. 问题

### 1.1 现象与代价

1. **贴边把手占据过大边缘宽度且文字被裁切**：实机视觉上呈现一块 `40dp × 48dp` 的不透明白块，内部塞入 `‹ 虚\n待命` 两行文字；为了避让小米约 22dp 返回手势条，又在内侧加了 `18dp` padding，实际可用于排字的宽度仅约 `22dp`，导致左箭头与文字紧贴圆角边缘被挤压裁切。
2. **悬浮栏（`bar`）主文案重复，按钮组过重**：待命时标题行与进度行紧挨着显示完全相同的 `虚拟屏 · 待命`（连接失鲜与停止待同步时亦呈近似重复）；下方并排三颗 `48dp` 高全宽大按钮（`停止操作`、`缩为球`、`贴边收起`），卡片高度虚胖。
3. **悬浮窗（`window`）信息严重冗余且 8 行硬截断**：展开后卡片里 `虚拟屏 · 待命` 连续出现 3 次；详情区罗列 10 余行静态诊断键值（`停止同步`、`6 秒失鲜`、`可用性`、`会话：无`、`设备操作：无`、`资源清理：不适用` 等），被 `setLines(8)` 在中部截成 `...`；底部再叠两颗 `48dp` 全宽大按钮，与已上线的新版控制 App 首页和「运行详情」底部抽屉职责重叠。
4. **状态转换交互隐蔽且缺少自然收起机制**：`bar ↔ window` 仅靠点击标题文字切换，界面无任何可展开提示；贴边把手依赖横拉 `>48dp` 恢复球，容易与系统边缘返回手势竞争；展开面板后点击屏幕其他应用区域不会自动缩回悬浮球。

### 1.2 证据链

- **贴边把手尺寸、不透明底色与挤裁实现**：
  - 窗口宽高固定 `width()=dp(40)`、高 `dp(48)`，且内侧保留 `18dp` padding：[StatusOverlay.java:102-120](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L102-L120)、[StatusOverlay.java:176-179](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L176-L179)。
  - 贴边背景使用 `colors.surface` 不透明底 + `dp(24)` 半圆角 + `dp(1)` 描边：[StatusOverlay.java:288-300](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L288-L300)、[overlay_edge_handle.xml:1-45](../../../../android-control/app/src/main/res/layout/overlay_edge_handle.xml#L1-L45)。
  - 文案固定拼入 `"‹ "` / `"› "` 与两行状态文本：[StatusOverlay.java:368-380](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L368-L380)。
- **悬浮栏 / 悬浮窗文案重复与 8 行截断**：
  - `ControlState.overlayProgress()` 在 `stopPending || !fresh() || control.session == null` 时直接返回 `primaryText()`：[ControlState.java:172-181](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L172-L181)，导致与 `overlayTitle()`（[ControlState.java:161-169](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L161-L169)）逐字重复。WebView 已单独做过防重（[App.test.tsx:108](../../../../android-control/web/src/tests/App.test.tsx#L108)），但原生 `StatusOverlay.renderStatus()` 直接把两者同时填进两行 `TextView`：[StatusOverlay.java:384-387](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L384-L387)。
  - `ControlState.overlayDetail()` 以 `new StringBuilder(primaryText())` 开头并拼接停止同步/连接/可用性/会话/工作/清理/本机能力等 10 余行：[ControlState.java:187-281](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L187-L281)；而 `StatusOverlay` 对其硬限制 `setLines(8)` 与 `maxLines="8"`：[StatusOverlay.java:127](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L127)、[overlay_status.xml:134-143](../../../../android-control/app/src/main/res/layout/overlay_status.xml#L134-L143)。
  - `bar` / `window` 按钮布局堆叠：[overlay_status.xml:78-162](../../../../android-control/app/src/main/res/layout/overlay_status.xml#L78-L162)。
- **现有交互与持久化约束**：
  - `Form.valueOf(preferences.getString("form", "ball"))` 直接枚举反序列化：[StatusOverlay.java:43](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L43)、[StatusOverlay.java:75-79](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L75-L79)。
  - 紧凑态单击一律切 `Form.bar`，`bar` 单击标题才切 `Form.window`；贴边恢复球靠横拉 `> dp(48)`：[StatusOverlay.java:111-124](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L111-L124)、[StatusOverlay.java:444-454](../../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L444-L454)。
  - 既有共享调用方：`UiSnapshotMapper.java:30` 读取 `state.overlayProgress()`；`MainActivity.java:428-429` 消费 `OverlayPalette.of(resolvedDark, OverlayPalette.TONE_NEUTRAL, ...)`；`OverlayPaletteTest.java:103-112` 强制断言 `OverlayPalette.Colors` 全部 10 个色值 `alpha == 0xFF`。`ControlService.java:172, 741-777, 810` 通过 `refreshPermission()`、`setTemporarilyHidden()`、`render()`、`reposition()`、`close()` 驱动悬浮窗。

### 1.3 为什么直觉会出错

1. **不能直接修改 `ControlState.overlayProgress()` 来消除重复**：`UiSnapshotMapper.java:30` 将 `state.overlayProgress()` 写入 WebView `UiSnapshot`（且 `android-control/web/src/tests/App.test.tsx` 依赖其语义）。直接把 `overlayProgress()` 改成在待命时返回 `null` 会破坏既有 WebView 快照契约与前端单测。正确做法是**保持 `ControlState.overlayProgress()` 不变**，由新增纯 Java `OverlayLogic.panelSubtitle(...)` 单独推导悬浮面板的可选副文案。
2. **不能把 `14dp` 细窄贴边把手的唯一展开方式设为“横拉出球”**：小米等全面屏设备最外侧约 `22dp` 为系统边缘返回热区。当把手收窄到 `14dp` 后，横向往屏幕中心拉动在部分手势起始角度下易被系统边缘返回拦截；相反，垂直滑动（配合 `setSystemGestureExclusionRects` 覆盖把手自身 `14dp × 60dp` 区域）和轻点（Tap）稳定可靠。因此**轻点必须直接展开面板**，横拉仅保留为可选顺手恢复球的辅助手势。
3. **不能把 `OverlayPalette.Colors` 的字段改成半透明**：`MainActivity.java:428-438` 原生回退层与 `OverlayPaletteTest.java:103-112` 明确要求 `Colors` 全字段不透明且满足 WCAG 2.1 对比度。正确做法是在 `OverlayPalette` 中**新增独立的 `EdgeColors` 结构与 `edgeOf(dark, tone)`**，既不破坏现有调色板与回退层，又可对半透明贴边做专项单测。
4. **删除 `bar`/`window` 枚举时不能直接沿用 `Form.valueOf(...)`**：覆盖部署保留 App 私有目录（`AGENTS.md` #19），升级前 `overlay_ui` `SharedPreferences` 里可能持久化了 `"bar"` 或 `"window"`。若直接删去枚举并调用 `Form.valueOf`，升级首拍即抛 `IllegalArgumentException` 导致服务崩溃。必须通过 `OverlayLogic.parseForm(...)` 做向前归一化映射。
5. **未读计数不能直接作为行内文本放进 `260dp` 底部操作行**：实测预览已证明，当 `停止操作` 与 `消息 99+`、`控制` 同处一行流式布局时，`控制` 按钮会右移溢出面板边界。必须将未读角标从行内流抽离为 `消息` 按钮右上角浮标（外层容器设 `clipChildren="false"` 与 `clipToPadding="false"`），使三颗按钮宽度与未读数解耦。

---

## 2. 目标与非目标

### 目标

1. **三态统一模型**：将 `StatusOverlay` 从四态收束为 `edge_handle`、`ball`、`panel` 三态，并兼容旧 `overlay_ui` 偏好迁移。
2. **极窄半透明贴边把手**：实现 `14dp × 60dp`、无文字、仅含 `10dp × 26dp` 宽幅向内矢量箭头与 `5dp` 顶部未读红点的贴边耳片。
3. **零冗余极简悬浮面板**：`260dp` 宽卡片内主标题只显示 1 次；正常待命态隐藏副文案块；单行操作栏集成 `停止操作`/`停止中`、`消息`（带角标）、`控制`；`288dp` 旧大面板与 8 行截断诊断墙全部移除（`ControlState.overlayDetail()` 若全仓无其他引用一并清理）。
4. **优雅易用的交互**：
   - 贴边把手轻点直接展开 `panel`（1 步达 STOP），沿边上下拖动调整高度，向内拉出 `>44dp` 恢复 `ball`；
   - 悬浮球保留现行样式，轻点展开 `panel`，拖到左右 `<=16dp` 边缘松手自动吸边为 `edge_handle`；
   - 展开 `panel` 后使用 `FLAG_NOT_FOCUSABLE | FLAG_WATCH_OUTSIDE_TOUCH`，点击面板外屏幕区域时**不消费下层点击**且自动缩回 `ball`；顶栏整行可拖动；右上角提供清晰的 `缩为球`、`贴边收起` 图标按钮。
5. **跨主题与可观测一致性**：继续共享 `ThemePreference` + `OverlayPalette` 深浅色与五种语义色调，仅在 `ControlTone.pulse(state)` 为真时呈现克制脉冲动画（尊重系统动画开关）。

### 非目标

- **不改变**任何 Go 服务端代码、`/api/*`、`/v1/control/*`、`contract_version`（保持 `37`）或 MCP 工具目录。
- **不改变**控制 App WebView 页面、`UiSnapshotCodec` / `UiSnapshotMapper`、`MainActivity` 原生 0ms STOP 遮罩与 `ControlService` 后台生命周期。
- **不改变**悬浮球 `48dp × 48dp` 圆形外观与语义双行结构。
- **不试图**在悬浮窗中提供完整诊断日志、虚拟屏参数或模式切换入口（这些仍由控制 App 与其「运行详情」底部抽屉承担）。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R0 什么都不做 | 保持现有四态 `StatusOverlay` 与 `overlay_status.xml` | 零开发成本 | 贴边过厚且文字裁切、标题重复 3 次、详情 8 行截断、按钮堆叠占屏及交互晦涩持续存在 |
| R1 保留四态，仅做局部瘦身 | 仍保留 `bar`（单行胶囊）+ `window`（展开卡），重写 `edge_handle` | 需同时维护 4 套布局与切换逻辑；单行胶囊在 `260dp` 内放状态+停止+展开+收起极易挤字省略 | 用户仍需在 `bar` 与 `window` 间多点一层，与已内置详情抽屉的控制 App 存在职责重复 |
| **R2 精简三态（选定）** | **合并 `bar` 与 `window` 为单一 `panel`（`260dp`），重做 `14×60dp` 半透明箭头 `edge_handle`，保留 `ball`，接入 `ACTION_OUTSIDE` 自动缩球** | **需重构 `StatusOverlay` 与 XML 资源、迁移旧 `overlay_ui` 偏好，并更新 `docs/` 与发布版本** | **失去“不含消息/App 入口的超薄单行常驻条”；若展开且不点屏外，面板高度约 `90–124dp`** |

**选择理由**：用户已结合静态交互预览明确确认选定 R2（精简三态 + 点外部自动缩球 + 轻点贴边直接展开面板）。控制 App 已具备完善的主屏控制与「运行详情」抽屉，悬浮层聚焦“低干扰状态提示 + 1 步急停 + 直达消息/控制 App”最符合移动端悬浮控件职责。

---

## 4. 判据

以下条目全部满足方可视为实现达标：

1. **三态枚举与迁移兼容性**：`StatusOverlay` 仅存在 `ball`、`edge_handle`、`panel` 三种运行形态；`OverlayLogic.parseForm(raw)` 对 `"ball"` / `null` / 未知字符串返回 `"ball"`，对 `"edge_handle"` 返回 `"edge_handle"`，对 `"panel"` / `"bar"` / `"window"` 返回 `"panel"`（保证旧版本保留私有数据覆盖安装后不崩溃）。
2. **贴边把手几何与外观**：`edge_handle` 窗口宽度固定 `min(dp(14), availableBounds.width())`、高度 `dp(60)`；包含 0 个文字 `TextView`；仅渲染 `10dp × 26dp` 指向屏内的箭头矢量图与可选 `5dp` 顶部居中未读红点；背景为 `OverlayPalette.edgeOf(dark, tone)` 半透明着色，且通过 `LayerDrawable` 将屏边一侧描边 `inset` `-dp(1)` 隐藏，不出现贴边白边/接缝；保留 `setSystemGestureExclusionRects` 仅覆盖自身 `14dp × 60dp` 矩形。
3. **极简面板去重与精简度**：
   - `panel` 宽度固定 `min(dp(260), availableBounds.width())`，卡片圆角 `18dp`；
   - 主标题单行 `ellipsize="end"`，只出现 1 次；
   - `OverlayLogic.panelSubtitle(...)` 在正常待命（`!stopPending && fresh && availability == ready && session == null`）与连接已中断且无附加说明时返回 `null`（UI 设为 `View.GONE`）；其余有增量语境时最多展示 2 行短文案，且绝不等于主标题原文；
   - 操作行仅一行（`38dp` 高）：左侧 `停止操作` / `停止中`（`weight=1`，保留 `stopPending` 及 `!backgroundRunning` 禁用低对比态），右侧两枚紧凑按钮 `消息`（右上角悬浮未读红点/数字，上限 `99+`，不撑开按钮）与 `控制`，三者总宽严格在 `260dp` 卡片内不溢出截断。
4. **交互与外部点击自动缩回**：
   - `panel` 使用 `FLAG_NOT_FOCUSABLE | FLAG_WATCH_OUTSIDE_TOUCH`；在 `root == view && !temporarilyHidden && !dragging && form == Form.panel` 时收到 `MotionEvent.ACTION_OUTSIDE` 立即缩回 `ball` 并持久化，且不截获/消耗下层应用触摸事件；`drag()` 在 `ACTION_UP` 与 `ACTION_CANCEL` 末尾（以及 `attach()` / `close()` / `setTemporarilyHidden(true)`）必须将 `dragging` 复位为 `false`；
   - `ball` 拖动松手在左右 `<= dp(16)` 边缘内自动收起为对应侧 `edge_handle`；
   - `edge_handle` 轻点直接展开为同侧对齐的 `panel`；沿边上下拖动更新 `y` 并靠边对齐；向屏内拉出 `> dp(44)` 松手恢复为 `ball`；
   - 顶栏整行可拖动 `panel`，不强制吸边。
5. **脉冲动效安全与生命周期**：仅当 `ControlTone.pulse(state)` 为真、`form == Form.panel` 且 `!temporarilyHidden` 且 `ValueAnimator.areAnimatorsEnabled()` 为真时驱动状态点脉冲光环动画；当 `ControlTone.pulse(state)` 由 `true` 变为 `false`、切换形态、`setTemporarilyHidden(true)` 或 `close()` 时必定 `cancel()` 并隐藏光环视图/清理句柄；`setTemporarilyHidden(false)` 恢复可见后若仍为脉冲态须重启；每秒一次的 `render(snapshot)` 若动画已在运行不得从头重播。
6. **不变式与既有接口**：`ControlState.overlayProgress()` 保持原语义（`UiSnapshotMapper` 与 WebView 不受影响）；`OverlayPalette.Colors` 仍为全不透明；`ControlService` 传给 `StatusOverlay` 的接口（`refreshPermission`、`setTemporarilyHidden`、`render`、`reposition`、`ready`、`visible`、`issue`、`close`）保持兼容。

---

## 5. 算法

### 5.1 形态状态机与交互转换

```text
  [edge_handle (14×60dp)]
     │  ▲
     │  └── ball 松手距左右边 <=16dp / panel 点右上角「贴边」图标
     │
     ├─ 轻点 (Tap) ─────────────────────────► [panel (260dp 极简卡片)]
     ├─ 沿边上下拖 ─► 保持 edge_handle，更新 Y     │  ▲
     └─ 向内拉 >44dp 松手 ─► [ball (48×48dp)] ◄────┘  └─ 轻点 ball
                               ▲                      │
                               └── 点缩为球图标 / 点面板外(ACTION_OUTSIDE)
```

### 5.2 纯 Java 核心规则（`OverlayLogic.java`）

```java
// 1. 偏好归一化（兼容旧版 "bar" / "window"）
static String parseForm(String raw) {
    if ("edge_handle".equals(raw)) return "edge_handle";
    if ("panel".equals(raw) || "bar".equals(raw) || "window".equals(raw)) return "panel";
    return "ball";
}

// 2. 面板可选副文案（纯 Java，返回 null 表示隐藏副文案容器，绝不等于 title）
static String panelSubtitle(Input in) {
    if (in.stopPending) {
        return "序号 " + in.stopSeq + (in.stopError ? " · 同步重试中" : " · 正在同步服务");
    }
    if (!in.fresh) {
        return in.backgroundRunning ? "连接重试中 · 停止入口仍可用" : "后台未运行";
    }
    if ("recovering".equals(in.availabilityState)) return null; // 主标题已表达“正在核验当前控制能力”
    if ("blocked".equals(in.availabilityState)) {
        return hasText(in.availabilityReasonLabel) ? "原因：" + in.availabilityReasonLabel : null;
    }
    if (!in.hasSession) return null; // 虚拟屏/主屏 · 待命：零冗余隐藏副文案
    if ("starting".equals(in.sessionState)) {
        return hasText(in.sessionModeLabel) ? in.sessionModeLabel + " · 初始化会话" : null;
    }
    if ("ended".equals(in.sessionState)) {
        return hasText(in.sessionModeLabel) ? "上次模式：" + in.sessionModeLabel : null;
    }
    if (!in.hasWork) {
        StringBuilder sb = new StringBuilder();
        if (hasText(in.sessionModeLabel)) sb.append(in.sessionModeLabel);
        if (hasText(in.sessionOrigin)) {
            if (sb.length() > 0) sb.append(" · ");
            sb.append("来源 ").append(in.sessionOrigin.trim());
        }
        return sb.length() > 0 ? sb.toString() : null;
    }
    StringBuilder workLine = new StringBuilder();
    if (in.primaryMode) {
        workLine.append("主屏共享 · ");
    }
    workLine.append("阶段：").append(hasText(in.workText) ? in.workText.trim() : "执行中");
    if (hasText(in.phaseLabel) && !"未知".equals(in.phaseLabel.trim())) {
        workLine.append("（").append(in.phaseLabel.trim()).append("）");
    }
    return workLine.toString();
}
```

*(注：`OverlayLogic` 为无 Android 依赖的纯 Java 类，直接接收基本类型/短字符串参数，由 `StatusOverlay` 提取自 `ControlState`，避免 `OverlayLogic` 依赖 `android.*` 或 `ServiceClient` 造成纯 JVM 编译链膨胀。)*

### 5.3 贴边半透明调色板（`OverlayPalette.edgeOf(dark, tone)`）

| 主题 | 语义色调 | `surface`（ARGB） | `border`（ARGB） | `arrow`（ARGB） | `unreadDot` |
| --- | --- | --- | --- | --- | --- |
| 浅色 | `neutral` | `0x94FFFFFF`（~58% 白） | `0x240F172A`（14% 深墨） | `0xB80F172A`（72% 深墨） | `0xFFDC2626` |
| 浅色 | `blue`/`green`/`amber`/`red` | `0xA8FFFFFF`（~66% 白） | 对应 `accent` 45% alpha（`0x73......`） | 对应 `accent` 全不透明（`0xFF......`） | `0xFFDC2626` |
| 深色 | `neutral` | `0x94141821`（~58% 深炭） | `0x29FFFFFF`（16% 白） | `0xC7F1F5F9`（78% 亮灰白） | `0xFFEF4444` |
| 深色 | `blue`/`green`/`amber`/`red` | `0xAD141821`（~68% 深炭） | 对应 `accent` 45% alpha（`0x73......`） | 对应 `accent` 全不透明（`0xFF......`） | `0xFFEF4444` |

### 5.4 锚点、预测量与外部点击定位算法

1. **展开至 `panel`（来自 `ball` 或 `edge_handle`）**：
   - 切换 `attach()` 添加窗口前，先对 `panel` 执行离屏测量（`MeasureSpec.EXACTLY` 宽 `width()`、`MeasureSpec.AT_MOST` 高 `boundsH`）取得预估高度；
   - 由 `OverlayLogic.anchorForTransition(...)` 一次算出过渡后的 `(x, y)`：`x = right ? max(margin, boundsW - panelW - margin) : min(margin, max(0, boundsW - panelW))`（`margin = dp(12)`），`y` 保持原纵向位置并 `clamp(0, boundsH - panelH)`；
   - 将 `(x, y)` 直接写入 `placement` 后调用 `addView()` 并立即 `rememberPosition()` 写回归一化比例，避免首帧左上角闪现与旧 `positionX` 覆盖 `12dp` 边距；`view.post()` 仅按真实 `root.getHeight()` 做纵向边界钳位，不重新按 `positionX` 覆盖横向过渡锚点。
2. **从 `panel` / `edge_handle` 切换为 `ball`**：
   - 来自 `panel` 缩球：贴靠当前侧 `right ? boundsW - ballW - dp(12) : dp(12)`，保留 `y` 并 clamp，立即 `rememberPosition()`；
   - 来自 `edge_handle` 向内拉出 `> dp(44)`：放置在松手 `x` 处（距边至少 `dp(20)`，避免松手立刻重新触发 `<=16dp` 吸边），保留 `y` 并 clamp，立即 `rememberPosition()`。
3. **外部点击（`ACTION_OUTSIDE`）与拖动/重入安全**：
   - 仅 `form == Form.panel` 在 `WindowManager.LayoutParams.flags` 中附加 `FLAG_WATCH_OUTSIDE_TOUCH`；`ball` 与 `edge_handle` 仅用 `FLAG_NOT_FOCUSABLE`。
   - `drag()` 必须在 `ACTION_UP`、`ACTION_CANCEL` 末尾以及 `attach()`、`close()`、`setTemporarilyHidden(true)` 中显式复位 `dragging = false`（防止在视图未重建的 `panel` 拖动一次后残留 `dragging == true` 导致后续外部点击失效）。
   - 在 `panel` 根视图的 `OnTouchListener` 中检测 `event.getActionMasked() == MotionEvent.ACTION_OUTSIDE`：当 `root == view && !temporarilyHidden && !dragging && form == Form.panel` 时，直接调用 `change(Form.ball)`（内部先 `rememberPosition()` 再切回 `ball` 锚点并保存偏好）。因窗口带 `FLAG_NOT_FOCUSABLE`，Android WindowManager 会照常把该次触摸派发给下层焦点应用。
   - 若在 `panel` 顶栏拖动期间收到意外 `ACTION_OUTSIDE`，因 `dragging == true` 忽略；若同一手势已触发 `change()` 移除原 `panel` 视图，后续残余事件因 `root != view` 被忽略。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动类型 | 说明 |
| --- | --- | --- |
| `android-control/app/src/main/java/com/mobileuse/vnext/OverlayLogic.java` | 新增（纯 Java） | `parseForm`、三态尺寸/吸边/拉出判定、`anchorForTransition`、`panelSubtitle`（无 Android 依赖，供 JVM 单测） |
| `android-control/app/src/main/java/com/mobileuse/vnext/OverlayPalette.java` | 修改 | 保持 `Colors` / `of(...)` 不变；新增 `EdgeColors`（允许半透明 `surface`/`border`/`arrow` 与 `unreadDot`）及 `edgeOf(boolean dark, String tone)` |
| `android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java` | 修改 | 切换为 `Form { ball, edge_handle, panel }`；重构 `attach()`、`applyEdgeChrome()`（`LayerDrawable` 隐藏贴边缝隙）、`applyPanelChrome()`、`renderEdge()`、`renderPanel()`、`pulse` 动画生命周期、`ACTION_OUTSIDE` 自动缩球与过渡锚点计算 |
| `android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java` | 最小修改 | 删除已无任何调用方的 `overlayDetail()` 及仅被其调用的 6 个私有辅助方法（`appendSession`、`appendWork`、`appendLocalFacts`、`cleanupText`、`appendPart`、`reasonLine`）；保留 `timeLabel()`（供 `historySession` 调用）、`cleanupLabel()`（供 `UiSnapshotMapper` 调用）、`overlayTitle()` 与 `overlayProgress()` 不改 |
| `android-control/app/src/main/res/layout/overlay_edge_handle.xml` | 修改 | 重写为 `14dp × 60dp` 半透明耳片 + `10dp × 26dp` `ImageView` 箭头 + `5dp` 顶部居中红点（零 `TextView`） |
| `android-control/app/src/main/res/layout/overlay_status.xml` | 修改 | 重写为 `260dp` 极简面板（32dp 顶栏含脉冲光环层+单行标题+2 图标按钮、可选 `overlay_subtitle`、单行 38dp 操作区含 `消息` 右上角浮标容器）；清理冗余 `overlay_details` 块 |
| `android-control/app/src/main/res/drawable/overlay_edge_background.xml` | 修改 | 更新 `10dp` 圆角与半透明兜底色 |
| `android-control/app/src/main/res/drawable/overlay_background.xml` | 修改 | 更新 `18dp` 圆角兜底 |
| `android-control/app/src/main/res/drawable/ic_overlay_*.xml` | 新增（8 个矢量 XML） | `chevron_left`、`chevron_right`、`ball`、`dock_left`、`dock_right`、`stop`、`mail`、`app` 内联 `<vector>` 资源 |
| `android-control/app/src/main/res/values/colors_overlay.xml` 与 `strings.xml` | 检查与清理 | 为新增布局增加必要语义色/无障碍描述；确认 `message_center_button(_initial)` 无其他引用后清理或保留最小集合 |
| `android-control/tests/com/mobileuse/vnext/OverlayLogicTest.java` | 新增（纯 JVM 测试） | 覆盖 `parseForm`（含 `bar`/`window` 迁移）、`panelSubtitle`（待命为空、不与主标题重复、停止/断线/阻塞/主屏语义）、吸边与拉出阈值、锚点边界钳位及反向对照 |
| `android-control/tests/com/mobileuse/vnext/OverlayPaletteTest.java` | 修改 | 在保留全部既有不透明断言前提下，补充 `EdgeColors` alpha 边界、语义箭头对比度与未知 tone 回退断言 |
| `android-control/test.ps1` | 修改 | 接入 `OverlayLogic.java` 与 `OverlayLogicTest` 编译执行，并同步第 2 行注释（6 个 → 7 个纯 JVM 测试） |
| `release/versions.json` 及 `scripts/generate-version.ps1` 生成文件 | 修改 | `release_version`: `0.42.0 → 0.43.0`，`android_version_code`: `44 → 45`，`contract_version` 维持 `37`（若同步更新 `source_commit`，同步更新 `docs/release.md`） |
| `docs/` | 同步更新 | 更新 `architecture.md`、`control-protocol.md`、`interface.md` 里的版本号示例/说明；同步 `docs/release.md` §2 版本号（及 `source_commit` 说明）与 §3 纯 JVM 测试数量和类名清单（6 → 7，增列 `OverlayLogicTest`）；检查 `docs/phone-operations.md` 保持悬浮入口描述一致 |

### 6.2 配置与取值

- **偏好存储 `SharedPreferences("overlay_ui", MODE_PRIVATE)`**：保持键名 `"form"`、`"right"`、`"x"`、`"y"` 不变，绝不写入 `control-lifecycle` 或 `control_ui`。旧取值 `"bar"` / `"window"` 在读取时由 `OverlayLogic.parseForm` 映射为 `"panel"` 并在下次保存时自然落盘为 `"panel"`。
- **关键尺寸常量**：
  - `edge_handle`：`14dp × 60dp`，内侧圆角 `10dp`，向内拉出恢复球阈值 `> 44dp`，贴边矩形自身注册 `setSystemGestureExclusionRects(0, 0, dp(14), dp(60))`；
  - `ball`：`48dp × 48dp`，自动吸边松手阈值 `<= 16dp`；
  - `panel`：宽 `min(dp(260), availableBounds.width())`，卡片圆角 `18dp`，内部按钮圆角 `10dp`，展开边距 `12dp`。

### 6.3 日志与可观测性

- 不新增敏感日志字段；继续遵守 `AGENTS.md` #10，禁止记录位置坐标详情、树、截图或消息正文。
- `ControlService` 对外发布的 `overlayReady`、`overlayVisible`、`overlayIssue` 与既有 `InputChannel` 瞬态错误容错逻辑保持完全不变。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（`AGENTS.md` #1） | 不变：悬浮控件仍仅渲染 `ControlState` 快照，不持有会话或 ADB 权威 |
| STOP 不等待（`AGENTS.md` #2） | 更优：贴边与球均只需 1 次轻点即露出「停止操作」且仍走 `ControlService` 同一个停止回调，按钮在 `stopPending` 时呈低对比禁用态 |
| 无焦点不抢输入（`FLAG_NOT_FOCUSABLE`） | 不变：`panel` 增加 `FLAG_WATCH_OUTSIDE_TOUCH` 但严格维持 `FLAG_NOT_FOCUSABLE`，不拦截或吞掉目标应用焦点与点击 |
| 升级保留 App 私有数据（`AGENTS.md` #19） | 兼容：`OverlayLogic.parseForm` 无缝吸收旧 `"bar"`/`"window"` 偏好，不要求清库或重置 |

### 6.5 契约与文档影响

- `/api/*`、`/v1/control/sync`、`/v1/control/stop`、`contract_version=37` 及 MCP 工具目录指纹**均不变**。
- `docs/architecture.md`、`docs/control-protocol.md`、`docs/interface.md`、`docs/release.md` 需随 `release/versions.json` 同步 `release_version=0.43.0` 与 `android_version_code=45`（若更新 `source_commit` 亦同步 `docs/release.md` §2 基线说明）；`docs/release.md` §3 须同步 `android-control/test.ps1` 的纯 JVM 测试数量与类名清单（6 个 → 7 个，增列 `OverlayLogicTest`）；`docs/phone-operations.md` 检查并保持与现行悬浮入口行为一致。所有 `docs/` 改动在实现提交前须经独立只读文档审计 subagent 取得 `clean` 结论（`AGENTS.md` #15）。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

- 消除贴边把手过宽、文字被半圆裁切与视觉突兀问题，待命时几乎不遮挡屏幕内容；
- 彻底消除悬浮栏/悬浮窗主文案重复 2–3 次、诊断键值墙被 8 行硬截断和冗余大按钮占屏问题；
- 优化高频操作流：贴边 1 点展开即停机、球贴边自动收起、点面板外区域不丢下层操作且自动缩回悬浮球。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 在部分开启系统全面屏手势的 ROM 上，从 `14dp` 贴边把手最外缘斜向横拉可能偶发触发系统返回 | Android 10+ 系统保留屏边返回优先级，`StatusOverlay` 仅对自身 `14×60dp` 申请手势排除区且受系统高度/宽度策略制约；因此本设计将「轻点」作为贴边展开主入口，横拉仅作辅助 |
| 无 `SYSTEM_ALERT_WINDOW` 权限或后台弹窗受限时仍无法显示悬浮控件 | 原生 `TYPE_APPLICATION_OVERLAY` 仍受系统权限约束，需通过控制 App 引导授权，常驻通知仍保留停止入口 |
| 不缩短服务端停止同步或设备收尾耗时 | 本提案只重构 UI 呈现与交互路径，不改变 `ControlService` / `engine` 停止时序 |
| 极窄屏或超小多窗口（可用宽 `<260dp`）下悬浮面板横向会被钳位压缩 | 受 `Math.min(dp(260), availableBounds.width())` 保护防止越界，极端窄视口会优先保证不溢出窗口 |
| 悬浮面板不再承载完整清理五项、历史摘要或模式切换 | 完整诊断与 `虚拟屏 ↔ 主屏共享` 确认保留在控制 App（点击面板「控制」按钮直达），避免悬浮窗退化回重卡片 |

### 7.3 成本

- **APK 体积**：新增 8 个小型矢量 XML 与约 100 行纯 Java 逻辑，同时精简旧 `overlay_status.xml` 布局与 `overlayDetail()` 方法，预计 APK 体积净变化 `< 5 KiB`。
- **运行时开销**：脉冲光环仅在活跃状态 + 面板可见 + 系统开启动画时运行单个低功耗属性动画，待命与后台收起态零动画消耗。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `OverlayLogicTest` — 偏好迁移与边界 | `"bar"`/`"window"`/`"panel"` 归一化为 `"panel"`；`null`/未知串回退 `"ball"`；反向对照：将 `"bar"` 改为回退 `"ball"` 时断言失败 |
| `OverlayLogicTest` — 副文案去重与精简 | 待命（`session == null`）与 `recovering` 返回 `null`；`stopPending` / `stale` / `blocked` / `active` 返回非重复短文案且 `!= title`；反向对照：若副文案返回 `title` 原文或待命非空，断言失败 |
| `OverlayLogicTest` — 吸边、拉出与锚点 | `<=16dp` 触发吸边、横拉 `>44dp` 触发恢复球、窄视口下 `anchorForTransition` 坐标不越界（`>=0` 且 `x+w <= boundsW`） |
| `OverlayPaletteTest` — 扩展 `EdgeColors` | 保留既有 20 组全不透明 + WCAG 对比度 + `stopPending` 禁用态断言；新增验证 10 组 `EdgeColors` 浅/深色半透明 alpha 区间、语义箭头高对比及未知 `tone` 回退 `neutral` |
| 既有 JVM 与前端回归 | `./android-control/test.ps1` 全部 7 个 JVM 测试 + 前端 `tsc --noEmit` + Vitest 全绿 |
| Go 全量后端回归 | 主代理在收敛后亲自执行 `GOEXPERIMENT=jsonv2 go test ./...`（超时设为 15 分钟），证明零回归 |

### 8.2 实机/系统级（`AGENTS.md` #19 默认三项交付）

由主代理亲自执行：

1. **手机整组覆盖部署（含手机 MCP、保留 App 私有数据）**：
   - 在已提交的干净源码树上运行 `./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`、`./scripts/deploy.ps1 -SkipBuild -Manifest build/release/manifest.json`；
   - 核验手机 `control.apk` 为 `0.43.0`（`versionCode=45`）、`contract_version=37`、保留既有 App 私有数据、`can_start=true`。
2. **覆盖变更行为的最小实机闭环**：
   - **升级迁移检查**：覆盖安装后确认未因历史 `overlay_ui` 偏好崩溃；
   - **三态与视觉核验**：在浅色、深色主题及浅蓝/深色壁纸上实机观察 `14×60dp` 半透明贴边箭头（无文字、无贴边接缝）、`48×48dp` 悬浮球及 `260dp` 极简面板（待命态隐藏副文案、`控制` 按钮不溢出）；
   - **完整交互链路**：贴边上下拖动调高度 → 轻点直达 `panel` → 点击下层应用空白/按钮验证点击透传且 `panel` 自动缩回 `ball` → 拖动 `ball` 到左右屏边松手自动吸边为 `edge_handle` → 向内拉出 `>44dp` 恢复 `ball`；
   - **未读与状态同步**：在 `agent-messages` 未读 `>0` 与 `>=100` 时验证贴边红点、球角标与面板 `消息` 右上角 `99+` 浮标均不挤占布局；点 `消息` 直达消息中心、点 `控制` 直达主界面；在运行态验证脉冲光环与点击 `停止操作` 进入 `stopPending` 低对比禁用态；断网失鲜（>6s）确认不保留旧 active 态；横竖屏旋转位置保持不越界。
3. **同源码提交构建替换 Windows 主机工具与双端独立探针**：
   - 在同一干净实现提交上运行 `./scripts/build-host-tools.ps1` 与 `./scripts/build-host-tools.ps1 -VerifyOnly`，核验替换磁盘 `build/device-mcp.exe` 与 `build/mcp-probe.exe`；
   - 运行新 `build/mcp-probe.exe` 分别验证主机 stdio（`build/device-mcp.exe`）与手机 HTTP MCP（`http://127.0.0.1:18883/mcp`）。
   - 依赖该服务的外围 Agent 客户端配置与托管 MCP 进程重连由用户处理。

### 8.3 记录

实际命令、环境、产物哈希、单测与实机结论写入 `maintenance/verification/overlay-redesign.md`，严格区分「已实现 / 已单测 / 已实测」。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 形态模型 | 选定 R2：精简 3 态（`edge_handle` ↔ `ball` ↔ `panel`），参考 [overlay-preview.html](preview/overlay-preview.html) |
| 贴边把手尺寸与外观 | `14dp × 60dp` 半透明耳片，无文字，仅 `10dp × 26dp` 宽幅向内箭头 + `5dp` 顶部红点 |
| 贴边把手主交互 | 轻点直接展开为 `panel`；沿边上下拖调高度；向内拉出 `>44dp` 恢复 `ball` |
| 悬浮面板规格与外部点击 | 宽 `260dp`，正常待命隐藏副文案，单行操作栏（`停止操作` + `消息` 带角标 + `控制`）；`FLAG_WATCH_OUTSIDE_TOUCH` 点屏外自动缩回 `ball` 并透传下层点击 |
| 协议与版本号 | `/api/*`、`/v1/control/*`、`contract_version=37` 不变；`release_version`: `0.42.0 → 0.43.0`，`android_version_code`: `44 → 45` |
| 发布交付范围 | 按 `AGENTS.md` #19 执行全部三项交付 |

### 9.2 未决

- **本提案确认**：需待独立只读审阅收敛后，由用户明确确认方可进入实施阶段。

---

## 10. 实施顺序

1. **S0 版本准备**：修改 `release/versions.json`（`0.43.0` / `45`）并运行 `scripts/generate-version.ps1` 生成常量，校验 `-Check` 通过。
2. **S1 纯 Java 逻辑与调色板单测（可先于 UI 布局完成并跑通）**：实现 `OverlayLogic.java`、`OverlayPalette.EdgeColors`、`OverlayLogicTest.java`、更新 `OverlayPaletteTest.java` 与 `android-control/test.ps1` 并运行全部 JVM + Web 测试，确认反向对照失败、正向全绿。
3. **S2 原生资源与 `StatusOverlay` 重构**：新增 8 个 `<vector>` 图标，重写 `overlay_edge_handle.xml`、`overlay_status.xml`、`overlay_edge_background.xml`、`overlay_background.xml`，重构 `StatusOverlay.java` 三态逻辑、`ACTION_OUTSIDE` 缩球、动画生命周期与 `ControlState.overlayDetail()` 清理。
4. **S3 本地构建校验**：执行 `android-control/build.ps1` 验证 APK 编译、打包与签名正常。
5. **S4 文档同步与独立文档审计**：同步更新 `docs/` 版本号与必要运维说明，发起独立只读文档审计 subagent 并处理至 `clean`。
6. **S5 全量回归与实现提交**：主代理亲自执行 `GOEXPERIMENT=jsonv2 go test ./...`（15 分钟超时）及 `./android-control/test.ps1` 后，提交实现与 `docs/` 改动。
7. **S6 三项发布交付与实机闭环**：在干净实现提交上构建核验发布清单、整组覆盖部署手机、完成最小实机闭环验收、重建替换 Windows `build/device-mcp.exe` 与 `build/mcp-probe.exe` 并运行双路探针验证。
8. **S7 归档**：将本提案移至 `maintenance/proposals/implemented/overlay-redesign/README.md`，重写相对链接，补全 §11、写入 `maintenance/verification/overlay-redesign.md` 并更新 `maintenance/status.md` 后单独提交归档。

---

## 11. 实现结果

实现提交：`5a53f827230e191644bd15fcad846123f80cbe79`（单提交，含代码、`docs/`、`release/versions.json` 与生成文件）。
实现与验证记录：[overlay-redesign 验证记录](../../../verification/overlay-redesign.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §0/§3 R2：三态模型与 `overlay_ui` 迁移 | `OverlayLogic.parseForm`（`"ball"`/`null`/未知 → `ball`，`"edge_handle"` 保持，`"panel"`/`"bar"`/`"window"` → `panel`）；`StatusOverlay.Form { ball, edge_handle, panel }`，构造时经 `parseForm` 归一化，`attach()` 按形态选择 `overlay_ball`/`overlay_edge_handle`/`overlay_status`。 |
| §4.2 贴边把手几何与外观 | `overlay_edge_handle.xml`（14dp × 60dp、零 `TextView`、`10dp × 26dp` 向内箭头 + `5dp` 顶部未读红点）；`OverlayPalette.EdgeColors` 与 `edgeOf(dark, tone)`（5 色调 × 深浅主题半透明）；`StatusOverlay.applyEdgeChrome`（`LayerDrawable` 将屏边侧描边 `inset -dp(1)` 隐藏）；`setGestureExclusion` 仅覆盖把手自身窗口矩形。 |
| §4.3 260dp 极简面板与去重副文案 | `overlay_status.xml`（260dp 单卡、32dp 顶栏 + 单行标题 + 2 图标按钮、`overlay_subtitle` 默认 `GONE`、38dp 单行操作区、`消息` 右上角浮标容器；旧 `overlay_details` 诊断墙与 288dp 大面板删除）；`OverlayLogic.panelSubtitle`（待命/`recovering` 返回 `null`，所有非空分支经 `dedupe` 不等于主标题）；`StatusOverlay.renderPanel`（标题只渲染一次，副文案按 `null` 隐藏）。 |
| §4.4 交互与外部点击缩球 | `StatusOverlay.change`（三态转场与同侧保持）、`drag`/`finishDrag`（ball 吸边、edge 沿边拖动与拉出、panel 顶栏拖动）、`bindPanel`（`ACTION_OUTSIDE` 缩球与顶栏整行拖动）；`FLAG_NOT_FOCUSABLE` + `FLAG_WATCH_OUTSIDE_TOUCH`；`OverlayLogic.anchorForTransition`/`ballAnchor`/`pulledBallAnchor` 过渡锚点与 `shouldDock`/`shouldRestoreBall` 阈值。 |
| §4.5 脉冲动效与生命周期 | `StatusOverlay.updatePulse`/`cancelPulse`（仅 `panel` + `ControlTone.pulse(state)` + `!temporarilyHidden` + `ValueAnimator.areAnimatorsEnabled()` 时运行；切形态、隐藏、关闭或失活时取消并隐藏光环；每秒 `render` 不从头重播）。 |
| §4.6 既有契约不回归 | `ControlState.overlayProgress` 未改（`UiSnapshotMapper` 与 WebView 继续消费）；`OverlayPalette.Colors` 仍为 10 色全不透明（`OverlayPaletteTest` 既有断言保留）；`ControlService` 的 `refreshPermission`/`setTemporarilyHidden`/`render`/`reposition`/`ready`/`visible`/`issue`/`close` 八入口不变。 |
| §6.1 `ControlState.overlayDetail` 与私有辅助清理 | `ControlState.overlayDetail()` 与 `appendSession`/`appendWork`/`appendLocalFacts`/`cleanupText`/`appendPart`/`reasonLine` 6 个私有辅助删除（`ControlState.java` 净减 121 行）；`timeLabel`/`cleanupLabel`/`overlayTitle`/`overlayProgress` 保留。 |
| §6.1 布局、矢量与文案资源 | 8 个 `ic_overlay_*.xml` 矢量（`chevron_left`、`chevron_right`、`ball`、`dock_left`、`dock_right`、`stop`、`mail`、`app`）；`overlay_background.xml` 18dp 圆角与 `overlay_edge_background.xml` 10dp 圆角；`colors_overlay.xml` 新增贴边语义色，`strings.xml` 清理按钮文案。 |
| §8.1 `OverlayLogicTest` 与 `test.ps1` | `tests/com/mobileuse/vnext/OverlayLogicTest.java`（`parseForm` 迁移、`panelSubtitle` 待命/去重/停止/断线/阻塞/主屏、吸边与拉出阈值、锚点边界钳位及反向对照）；`OverlayPaletteTest` 扩充 `EdgeColors` 10 组 alpha/对比度断言；`test.ps1` 接入 `OverlayLogic` 并更新为 7 个纯 JVM 测试。 |
| §6.5 版本与文档 | `release/versions.json` `0.43.0` / `37` / `45`（`source_commit=99f0b32`）与 `GeneratedVersion.java`、`version_generated.go`、`strings_version.xml`、`AndroidManifest.xml` 生成文件；`README.md`、`docs/architecture.md`、`docs/control-protocol.md`、`docs/interface.md` 版本示例与 `docs/release.md` 版本/测试清单同步。 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| `anchorForTransition` 右贴公式 | **偏离（加固）**：右贴 x 在 `max(margin, boundsWidth - panelWidth - margin)` 基础上追加 `[0, boundsWidth - panelWidth]` 上界钳位，并在窄视口（可移动宽度 `< 2 × margin`）把两侧边距压到可移动宽度一半，保持左右对称。理由：提案 §5.4 伪代码只有下界、无上界/对称处理；窄视口下会算出负 x 或同侧收起跳到对侧，独立实现审查发现项。 |
| `panelSubtitle` 的“不等于主标题”守卫 | **实现收紧**：提案伪代码只在末尾对最终结果写 `!= title`；实现统一经 `dedupe(result, title)`，对 `stopPending`、`!fresh`、`blocked`、`starting`、`ended`、无工作、有工作等所有非空返回分支都执行“不等于主标题”守卫，空白结果也返回 `null`。 |
| 大字号下操作行 | **偏离（加固）**：三按钮布局权重 `1 / 0.62 / 0.62`，内边距收紧（`停止` 6dp、`消息`/`控制` 5dp），启用 `autoSizeTextType="uniform"`（`停止` 8–12sp、`消息`/`控制` 9–12sp）并在 `bindPanel` 对三按钮 `setHorizontallyScrolling(false)`。理由：独立审查发现默认/放大字号下 `消息`/`控制` 会截断。 |
| 极小可用区域 | **偏离（加固）**：`StatusOverlay.windowHeight(bounds)` 对球/把手按 `min(dp(48/60), bounds.height())` 收窄，宽度同样按 `min(dp(...), bounds.width())`；`setGestureExclusion` 直接使用最终 `placement.width`/`placement.height`（而非固定 dp 值）。理由：多窗口/极小可用区域下防止窗口越界。 |
| 窗口 inset 可见性口径 | **不修（基线既有局限）**：`availableBounds()` 使用 `getInsetsIgnoringVisibility(WindowInsets.Type.systemBars() + WindowInsets.Type.displayCutout())` 扣除不可见 inset，而窗口 `setFitInsetsTypes(...)` 默认按可见 inset 适配，两者口径不同属基线既有行为；本次未改，独立审查确认非本次回归。 |
| 真机旋转 | **未执行（改用等价配置变更）**：本机 MIUI 拒绝 `settings put system user_rotation` / `cmd window user-rotation`，无法触发真实旋转；改用 `wm size 2400x1080` 触发同一次配置变更，验证 panel 重排不越界、无崩溃（见验证记录 §7 第 12 项）。 |
| 未实机执行项 | **未实机执行**：断网失鲜 >6s、运行态（active work）脉冲、主屏共享未构造；`stopPending` 脉冲已实测（220ms 内截到“停止待同步”与状态点脉冲光环）。 |
| 整组发布构建/清单核验、手机整组覆盖部署（含手机 MCP 适配器）、Windows 主机工具替换、双端探针、Go 全量测试 | **未执行（用户当次调整范围）**：用户当次明确“本任务不涉及服务本身改动，服务端以及 MCP 适配器不用测试”，交付范围调整为 APK 覆盖部署 + 实机交互闭环；`/api/*` 与契约 `37` 未变。 |
| “控制”拉起 `MainActivity` 后 WebView 路由 | **既有行为（未改）**：点“控制”拉起 `MainActivity` 后 WebView 保留上次路由（消息页）是既有 `MainActivity`/WebView 行为，本次未改。 |
| `message_center_button` / `message_center_button_initial` | **实现清理**：确认无引用后删除。 |

---

## 附：本提案不改变的事项

- Go 服务端（`cmd/`、`internal/`）全部代码与状态机；
- `/api/*`、`/v1/control/sync`、`/v1/control/stop` 请求/响应结构、`contract_version`（保持 `37`）与 MCP 工具目录指纹；
- `ControlService` 的停止权威、`stopPending` / `stopSeq` / `VirtualDisplayHost` / 通知频道逻辑；
- `MainActivity`、WebView 前端 `android-control/web/`、`ControlBridge` 与 `UiSnapshotCodec` / `UiSnapshotMapper`（保留 `ControlState.overlayProgress()` 语义不改）；
- 悬浮球 `48dp × 48dp` 圆形外观与语义双行显示规则；
- `OverlayPalette.Colors` 既有不透明色值体系与 `MainActivity` 原生回退层的配色消费方式。
