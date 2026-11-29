# 验证记录：控制 App 悬浮控件精简三态与交互重设计

本记录涉及**实机**（Xiaomi `24117RK2CC`，Android 16 / SDK 36，MIUI V816，逻辑 `1080×2400` @ `450dpi`（物理 `1440×3200`），`adb` 序列 `17efb04a`，Magisk root）。

- 日期：2026-11-30
- 范围：控制 App 原生悬浮控件 `StatusOverlay` 四态（`ball` / `edge_handle` / `bar` / `window`）→ 三态（`ball` / `edge_handle` / `panel`）
- 实现提交：`5a53f827230e191644bd15fcad846123f80cbe79`（分支 `master`，单提交，含代码、`docs/`、`release/versions.json` 与生成文件）
- 基线提交：`99f0b32f84cb46ec61dbb499824668e9dc2398bf`
- 提案：[overlay-redesign](../proposals/implemented/overlay-redesign/README.md)
- 发行：`release_version=0.43.0`、`contract_version=37`（未变）、`android_version_code=45`（`source_commit=99f0b32`，`scripts/generate-version.ps1 -Check` 通过）
- 依据：提案 §8 验证计划；本记录区分「已实现 / 已单测 / 已实测」，实测只写真实执行过的动作。

---

## 1. 变更边界（分诊结论）

需求/取舍类变更，提案经用户确认后实施。`StatusOverlay` 由四态收束为三态；`/api/*`、`/v1/control/sync`、`/v1/control/stop`、`contract_version`（保持 `37`）与 13 个 MCP 工具目录均未改变；随发行仅递增 `release_version`（`0.42.0` → `0.43.0`）与 `android_version_code`（`44` → `45`）。

---

## 2. 已实现

| 项 | 落点 |
| --- | --- |
| 纯 Java 决策核心 | `OverlayLogic.java`（新增）：`parseForm`（旧 `bar`/`window` → `panel`，未知 → `ball`）、`panelSubtitle`（待命/`recovering` 隐藏、`dedupe` 不等于主标题）、`shouldDock`/`shouldRestoreBall` 阈值、`anchorForTransition`/`ballAnchor`/`pulledBallAnchor` 锚点 |
| 贴边半透明调色板 | `OverlayPalette.EdgeColors` 与 `edgeOf(dark, tone)`（5 色调 × 深浅主题） |
| 三态重构 | `StatusOverlay.Form { ball, edge_handle, panel }`；`attach`、`applyEdgeChrome`、`applyPanelChrome`、`renderContents`/`renderBall`/`renderPanel`、`change`、`drag`、`bindPanel`、`updatePulse`/`cancelPulse` |
| 删除旧详情 | `ControlState.overlayDetail()` 与 6 个私有辅助（`appendSession`、`appendWork`、`appendLocalFacts`、`cleanupText`、`appendPart`、`reasonLine`）删除 |
| 布局与资源 | `overlay_status.xml`（260dp 单卡）、`overlay_edge_handle.xml`（14×60dp 耳片）、`overlay_background.xml`、`overlay_edge_background.xml`、8 个 `ic_overlay_*.xml` 矢量；`strings.xml` 删除 `message_center_button` / `message_center_button_initial` |
| 测试 | `OverlayLogicTest.java` 新增；`OverlayPaletteTest.java` 扩充 `EdgeColors`；`test.ps1` 接入第 7 个纯 JVM 测试 |
| 版本 | `release/versions.json` `0.43.0` / `37` / `45` 与生成文件；`README.md` 与 `docs/` 版本号、测试清单同步 |

---

## 3. 已单测 / 已构建（主代理亲自执行）

### 3.1 单元测试与前端检查

```powershell
pwsh ./android-control/test.ps1
```

真实结果：7 个 JVM 测试（`DisplayAttemptGateTest`、`MessageListTest`、`WebAssetPathTest`、`ThemeLogicTest`、`OverlayPaletteTest`、`OverlayLogicTest`、`UiSnapshotCodecTest`）全部 `passed`；`pnpm exec tsc --noEmit` 通过；Vitest `44 passed`（2 个文件）。

### 3.2 构建与包体

```powershell
pwsh ./android-control/build.ps1
```

真实结果：构建成功，`control.apk` 大小 `211,339 B`，SHA-256 `5A2D29B3C8DC223168DED2278E73430CAEC27851DDDE3ABC662610A4DA0B2E5A`；`aapt2 dump badging` 输出 `com.mobileuse.vnext versionCode=45 versionName=0.43.0 minSdk=36 targetSdk=36`；v3 签名与 ZIP 对齐校验通过。

未执行 Go 全量测试与服务端/MCP 测试（用户当次范围）。

---

## 4. 独立审查

- **只读实现审查（codex 子代理）**：共 4 项发现，采纳 3 项——窄视口锚点/收起侧别（`anchorForTransition` 上界钳位与对称边距）、字号截断（三按钮权重/内边距/auto-size）、极小可用区域（球/把手尺寸按可用边界收窄、手势排除使用最终窗口尺寸）；拒绝 1 项——窗口 inset 可见性口径差异为基线既有、非本次回归，审阅者已确认。审查未发现既有契约回归。
- **独立只读 docs 审计（`docs/`/`README` 版本与测试清单）**：结论 `AUDIT CLEAN`，并确认 `docs/phone-operations.md` 无本次漂移；其两条可选建议（`source_commit`“仅供校验”措辞、断行排版）为既有/排版偏好，未采纳。

---

## 5. 实机环境

- `adb` 序列：`17efb04a`
- 机型：`24117RK2CC`
- 系统：Android 16 / SDK 36，MIUI V816
- 显示：逻辑 `1080×2400` @ `450dpi`（物理 `1440×3200`）
- Root：Magisk
- 设备服务：`0.42.0` 保持运行、未改动

---

## 6. 部署

```powershell
adb install -r android-control/build/control.apk
```

- 覆盖安装，保留 App 私有数据。
- 安装后重新 `adb shell appops set com.mobileuse.vnext SYSTEM_ALERT_WINDOW allow`（覆盖安装会把该 appop 重置为 `ignore`）与 `adb shell pm grant com.mobileuse.vnext android.permission.POST_NOTIFICATIONS`。
- `adb shell su -c "am start-foreground-service -n com.mobileuse.vnext/.ControlService -a com.mobileuse.vnext.START"` 启动控制服务。
- 安装前后 `files/messages.json` SHA-256 均为 `5e9b74cff9e4d9d517cf492b6cc02e4f0da3b5b22a3890d629cbd97eb4cf92f1`（12,602 B），`overlay_ui` 偏好保留；安装后 `versionName=0.43.0 versionCode=45`。

---

## 7. 实机闭环

| # | 方法 | 结果 |
| --- | --- | --- |
| 1 | 升级迁移：安装前用 `run-as` 把 `overlay_ui` 的 `form` 改为 `"window"`，安装并启动 | 窗口标题为 `MobileUseStatusOverlay:panel`，进程存活、logcat 无 FATAL，证明旧 `bar`/`window` 兼容 |
| 2 | 三态视觉：dark 主题下观察 panel、ball、edge | panel 为 260dp（731px）单卡、标题仅一次“虚拟屏 · 待命”、待命副文案隐藏、三按钮不溢出、图标方向正确；ball 48dp 双行“虚/待命”；edge 14×60dp、无文字、只有向内箭头（截图佐证） |
| 3 | 外部点击：点面板外 `(120,2280)` | 窗口变为 `ball`（135×135 逻辑像素），截图确认面板收起 |
| 4 | 吸边：ball 拖到右屏边松手 | 变为 `edge_handle`（39×169 逻辑像素，x 贴右）；截图确认半透明耳片、无文字 |
| 5 | 同侧展开：轻点 edge | 变为 `panel`，x=315、宽 731、右边距 34px（12dp），纵向位置保持 |
| 6 | 沿边拖动：edge 纵向拖动 +200 逻辑像素 | y 720→987（物理），x 固定 1388–1440 |
| 7 | 拉出恢复：edge 向内拉 180 逻辑像素（>44dp） | 变为 `ball` 于 x=861，右边距 30dp（≥20dp），未立即重新吸边 |
| 8 | 未读角标：临时注入 120 条未读消息（备份后测试） | ball 显示 `99+`、edge 顶部 5dp 红点、panel `消息` 右上角 `99+` 且“控制”不截断；随后 force-stop、还原原 `messages.json`（SHA-256 与原文一致）并重启，角标消失 |
| 9 | 停止待同步与脉冲：点击面板“停止操作”后 220ms 内截帧 | 截取到“停止待同步 / 序号 44 · 正在同步服务 / 停止中（低对比禁用）”以及状态点脉冲光环（screenrecord 抽帧）；随后自动回到“虚拟屏 · 待命”，无崩溃 |
| 10 | 主题：`cmd uimode night no` 后观察，再切回深色 | panel 变白色卡片与浅色按钮；切回深色后恢复正常 |
| 11 | 大字号：`settings put system font_scale 1.5` 并重启进程 | 标题/按钮文字放大且“消息”“控制”“停止操作”完整无省略（auto-size），恢复 1.0 |
| 12 | 配置/边界变更：`wm size 2400x1080` 触发屏幕尺寸配置变更，再恢复 `1080x2400` | panel 重排为 x=266 且仍在界内、无崩溃；真实旋转在本机 MIUI 上无法通过命令触发（`user_rotation`/`cmd window user-rotation` 无效），记为未执行 |
| 13 | App 入口：panel“消息”打开 `MainActivity` 消息中心，HOME 后观察 | 消息中心成功打开（截图）；`MainActivity` 前台时悬浮窗不绘制（截图无悬浮窗），HOME 后 panel 恢复；“控制”同样拉起 `MainActivity`（WebView 保留上次路由，属既有行为） |
| 14 | 收尾还原：恢复 `overlay_ui`、重启服务 | `overlay_ui` 恢复为安装前原始内容（`form=ball`、x=0.8550265、y=0.22061567、right=true），`messages.json` SHA-256 与安装前一致，服务重启，最终为深色悬浮球、无未读角标、无 FATAL |

---

## 8. 未执行项与原因

| 项 | 原因 |
| --- | --- |
| 真实屏幕旋转 | 本机 MIUI 拒绝 `settings put system user_rotation` / `cmd window user-rotation`；改用 `wm size 2400x1080` 触发同一次配置变更验证重排（见 §7 第 12 项） |
| 断网失鲜 >6s | 未注入网络条件，未实机执行 |
| 运行态（active work）脉冲 | 未构造 active work 场景；`stopPending` 脉冲已实测 |
| 主屏共享 | 未构造主屏共享场景，未实机执行 |
| 整组发布构建/清单核验、手机整组覆盖部署（含手机 MCP 适配器）、Windows 主机工具替换、双端探针、Go 全量测试 | 用户当次明确“本任务不涉及服务本身改动，服务端以及 MCP 适配器不用测试”；交付范围调整为 APK 覆盖部署 + 实机交互闭环；`/api/*` 与契约 `37` 未变 |
| `docs/` 审计未运行构建/测试 | 独立文档审计为只读审计，不承担构建/测试 |

---

## 9. 结论

三态与迁移、布局/资源、交互与停止路径、配色/字号/边界重排均已实机验证；既有契约（`ControlState.overlayProgress`、`OverlayPalette.Colors`、`ControlService` 八入口）未变；未执行项与理由如上。
