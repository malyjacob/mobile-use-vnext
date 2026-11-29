# 验证记录：控制 App UI 重设计（WebView 单页界面、原生 STOP 兜底与悬浮窗视觉对齐）

本记录涉及**实机**（Xiaomi `24117RK2CC` / `zorn`，Android 16 / API 36，`1080×2400` @ `450dpi`，`adb` 序列 `17efb04a`）。

- 实现提交：`2ca0b9de2a06cf54af755334691b8e4d9aff1751`（分支 `master`）
- 提案：[control-app-ui-redesign](../proposals/implemented/control-app-ui-redesign/README.md)
- 发行：`release_version=0.42.0`、`contract_version=37`（未变）、`android_version_code=44`
- 依据：提案 §8 验证计划；本记录区分「已实现 / 已单测 / 已实测」，实测只写真实执行过的动作。

---

## 1. 变更边界（分诊结论）

需求/取舍类变更，提案已由用户确认，按 `maintenance/process.md` §6 执行。`/api/*`、`/v1/control/*`、
`contract_version`（37）与 13 个 MCP 工具目录指纹均未改变——构建清单的工具目录指纹
`13/19cb4aa389e227cda892d727a270aa118c57951d0434c282169a819c6526ebae` 与 `0.40.0`/`0.41.0` 相同。

---

## 2. 已实现

| 项 | 落点 |
| --- | --- |
| React 19 + Vite + TypeScript + Tailwind v4 单页界面 | `android-control/web/`（`App.tsx`、`Home.tsx`、`Messages.tsx`、`RuntimeSheet.tsx`、`ui.tsx`、`styles.css`、`bridge/{types,mock}.ts`） |
| 同源资产拦截 | `WebAssetPath.java`（路由/MIME/缓存白名单、编解码双防穿越）、`WebAssetInterceptor.java`（CSP、`nosniff`、主文档错误与渲染进程退出回调） |
| 只读快照 + 受控标签 | `UiSnapshotCodec.java`（纯 Java，`statusKind`/`tone`/`pulse`/JSON/摘要）、`UiSnapshotMapper.java`（映射 + 三类固定串脱敏） |
| 桥接 | `ControlBridge.java`（15 个 `@JavascriptInterface` 入口，主线程派发 + 参数白名单） |
| 双层壳与 0ms STOP 兜底 | `MainActivity.java`、`activity_main.xml`（WebView + `native_fallback_layer`） |
| 三态外观 | `ThemeLogic.java`（纯 Java）、`ThemePreference.java`（`SharedPreferences("control_ui")` 的 `theme_mode`）、`values/styles.xml`、`values-night/styles.xml` |
| 悬浮窗视觉对齐 | `OverlayPalette.java`（纯 Java）、`ControlTone.java`（委托 codec 派生，避免两套判据）、`StatusOverlay.java`、`overlay_*.xml` |
| 诊断白名单 | `DiagnosticLog.java` 新增 `control.webview.main_frame_error`、`control.webview.render_gone` |
| 构建与测试入口 | `android-control/build.ps1`（pnpm/Vite → `assets/ui/` → `aapt2 -A`）、`android-control/test.ps1`（JVM + `tsc`/Vitest） |
| 版本 | 仅 `release/versions.json` 与生成文件 |

删除：`MessageCenterUi.java`、`res/values/ids.xml`（其 4 个 id 只被已删除的原生消息弹窗使用），以及已无引用的原生布局文案与样式。

---

## 3. 已单测 / 已实测的实际执行

### 3.1 单元测试（主代理亲自执行）

```powershell
./android-control/test.ps1
```

真实输出：`DisplayAttemptGateTest`、`MessageListTest`、`WebAssetPathTest`、`ThemeLogicTest`、
`OverlayPaletteTest`、`UiSnapshotCodecTest` 全部 `passed`；随后 `pnpm exec tsc --noEmit` 零诊断、
Vitest `Test Files 2 passed (2)` / `Tests 44 passed (44)`；退出码 `0`。

```powershell
./android-control/test.ps1 -SkipWeb
```

真实输出：仅 6 个 JVM 测试 `passed`；退出码 `0`。

覆盖的新增判据（含反向对照，证据见各子任务记录与本轮复核）：
`WebAssetPath` 的同源/方法/编解码双防穿越/路由白名单/MIME/缓存与 `/index.html` 不缓存；
`UiSnapshotCodec` 的 10 种 `statusKind`、失鲜六项置空、整数 `ageSec`、`primary` 升琥珀、
`work.kindLabel`、摘要不含 token/正文；`ThemeLogic` 白名单与 `resolveDark`；`OverlayPalette`
20 组配色与 `stopPending` 禁用态对比度。

### 3.2 构建与包体

```powershell
./android-control/build.ps1
```

真实输出：`Control APK size: 202496 bytes; front-end artifacts: 3 files`，签名 v3 校验通过。
APK 内 `assets/ui/index.html`（423 B）、`assets/ui/assets/index-D4k2zeyL.css`（19,388 B）、
`assets/ui/assets/index-Dk890YuF.js`（240,134 B）；硬门限 `524288` 字节内。产物只写
`android-control/build/`，`git status --porcelain` 无构建产物、无 `node_modules`、无 `*.tsbuildinfo`。

构建期发现并修复的事实：本机 `aapt2 2.20-13193326` 在 Windows 下把 `-A` 资产条目写成
`assets/ui\...`（反斜杠），`AssetManager.open("ui/index.html")` 按 `/` 精确查找会取不到；
`build.ps1` 在链接后把资产条目名归一化为 `/` 并断言 `assets/ui/index.html` 已入包。

### 3.3 整组发布与部署（主代理亲自执行）

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/deploy.ps1 -SkipBuild -Manifest build/release/manifest.json
```

- 清单：`release=0.42.0 contract=37 android=0.42.0/44 artifacts=6
  tool_catalog=13/19cb4aa389e227cda892d727a270aa118c57951d0434c282169a819c6526ebae
  source_commit=2ca0b9de2a06cf54af755334691b8e4d9aff1751 source_dirty=False` → `VERIFY_EXIT=0`（PASS）。
- 产物：`device-service` 9,765,024 B `730002f1…`；`device-mcp` 9,371,808 B `4c568dcf…`；
  `control.apk` 202,496 B `f10c4a0a…`；`u2.jar` 3,306,229 B `28361193…`；
  `applist.dex` 4,316 B `63818f32…`；`service.sh` 3,643 B `4b568a9a…`。
- 部署（含手机 MCP 适配器，**未**使用 `-SkipPhoneMcp`）：`device-service`、`u2.jar`、`applist.dex`、
  `service.sh`、`config.json`、`device-mcp`、`mcp-config.json`、`connection.json` 逐个 `(match)`；
  覆盖安装 `adb install -r` 保留 App 私有数据，`installed App: versionName=0.42.0 versionCode=44`；
  `version match: PASS (health release=0.42.0 contract=37)`、`App pairing: PASS`、
  `recovery barrier: PASS`、`STOP availability: PASS`、`phone MCP HTTP adapter: PASS
  listen=127.0.0.1:18882`。退出码 `0`。

部署时 `deploy.ps1` 报告「手机 MCP stdio 适配器仍有 1 个旧进程」——按 `AGENTS.md` 第 19 条，
依赖方宿主进程的重启与重连由用户处理，本记录不就其状态作结论。

### 3.4 实机最小闭环（主代理亲自执行）

以下均在同一台设备、同一份已部署产物上执行；截图与节点证据保存在仓库外的本地工作目录。

| # | 动作 | 真实结果 |
| --- | --- | --- |
| 1 | 覆盖安装后冷启动 `am start -W -n com.mobileuse.vnext/.MainActivity` | `Status: ok`、`LaunchState: COLD`、`TotalTime: 320`；先出现原生回退层，随后交棒 WebView 并渲染首页 |
| 2 | 未授权通知/悬浮窗时首屏 | 顶部两张某点修复卡分别显示「控制通知权限或频道已关闭」与「悬浮窗权限未授予」，各只暴露自己的修复按钮；就绪条 4 枚芯片显示 `通知·关闭`、`悬浮·未授` |
| 3 | 授予 `POST_NOTIFICATIONS` 与 `SYSTEM_ALERT_WINDOW` 后重启 | 两张卡**完全消失（0 高度）**，就绪条变「全部就绪」，提供/悬浮/后台芯片转绿 |
| 4 | 通知频道关闭且服务 `blocked` | 英雄卡红色状态点、主文案「控制不可用 · 查看原因」，副文案「控制同步已确认（blocked）」 |
| 5 | 点击「主屏共享」 | 弹出**原生** `AlertDialog`（浅/深色随当前主题）标题「共享本机主屏给 Agent？」、按钮「取消 / 使用主屏（共享）」；点「取消」后模式与页面状态不变 |
| 6 | 主题三态切换（`自动`→`浅色`→`深色`） | 页面配色、系统栏图标深浅、原生确认框主题三者同步切换；`浅色` 下页面为白卡灰底，`深色` 下为深炭底；重启 App 后仍是 `深色`（偏好持久化在 `control_ui`） |
| 7 | 打开消息中心 | 顶栏「Agent 消息」+「全部已读」（`unread=0` 时禁用）、分段「全部（49）/未读（0）」、每行消息 ID/已读/时间/单行摘要、底部隐私注记「消息正文与已读状态仅保存在本机，不会同步给服务或日志」 |
| 8 | 打开消息详情 | 顶栏「消息详情」+「复制全文」、元信息（消息 ID / 创建时间 / 本机收到）与正文按文本节点渲染 |
| 9 | 预测性返回链（系统返回键 ×3） | 详情 → 消息列表 → 首页两次均由 `OnBackInvokedCallback` 消费（`mCurrentFocus` 仍是 `MainActivity`）；首页第三次返回交出前台（焦点转到其它应用），符合「`/` 无抽屉时注销回调、交还系统退场」 |
| 10 | 运行详情行与底部固定栏 | 滚动后「运行详情」行完整可见、底部 STOP 栏固定不遮最后一行；行内显示 `VD ID 344 · 1080×2400 · 450dpi` |
| 11 | 离开 App 看悬浮窗 | 悬浮球为方案 B 视觉：中性深色卡片底 + 中性状态环 + 两行「虚 / 待命」；`overlay_ui` 偏好仍为 `form=ball`、`x=0.801`、`y=0.130` |
| 12 | 真实会话 `POST /api/start`（`Authorization: Bearer` + `X-Mobile-Use-Contract: 37`） | 会话 `state=active`、`virtual`、`O9339_1`、`display_id=344`；界面转 `active_idle`：**绿色**状态点与连接 pill、主文案「local-agent · 会话有效，当前无设备操作」、副文案「阶段：空闲 · 来源 P9339_1 · 有效至 …」、就绪条 `屏幕·ID 344` |
| 13 | 会话内 `POST /api/shell`（`sleep 6`） | 界面转 `recovering` 的**琥珀**色：主文案「正在核验当前控制能力」、副文案「阶段：正在执行命令（已接纳）· 来源 P9339_1 · 有效至 …」 |
| 14 | WebView 底栏「停止操作」 | App 诊断日志在 `23:13:12` 记录 `control.stop.requested`（`code=user_stop`）、`control.stop.seq_advanced`、两条 `control.stop.confirmed`，随后未再出现 `stop.requested`：JS→`ControlNative.requestStop`→`ACTION_STOP`→服务受理并确认的链路成立 |
| 15 | `POST /api/end` | `end outcome=executed`；界面回到 `standby`（中性状态点、「虚拟屏 · 待命」） |

三种活/死色调（`standby` 中性、`active_idle` 绿、`recovering` 琥珀）与 `blocked` 红均已在实机看到，
说明 `statusKind`/`tone`/受控标签单一来源在「原生快照 → JSON → WebView」全链路无漂移。

触摸注入的现场约束（不影响产品，但影响验证手法）：本机 HyperOS 会过滤 `adb shell input tap` 合成的
点击（滑动可过、点击时常被吞），需改用同一 `adb shell` 会话内的
`input motionevent DOWN <x> <y>; sleep 0.12; input motionevent UP <x> <y>`；若前一次注入残留按下态，
需先发一次 `CANCEL` 复位。上表第 5–9、11、14 项均以此方式驱动。

---

## 4. 未执行项与原因

| 项 | 原因 |
| --- | --- |
| 主屏共享**确认后真正切入主屏**、再切回虚拟屏 | 本轮只验证了原生确认框出现与「取消」零副作用；切入主屏会改变这台在用设备的主屏归属，留待后续按需执行 |
| 悬浮窗「贴边把手 / 状态条 / 展开窗」三态实机 | 可注入的点击在本机 OEM 过滤下不稳定（见 §3.4 末段），球 → 条 的展开手势未能稳定驱动；两套主题下的取色由 `OverlayPalette` 单测覆盖 |
| `复制全文` / `复制摘要` 的剪贴板内容 | `dumpsys clipboard` 在本机不可用，剪贴板内容无法从外部读取；Toast 亦未截到可读帧 |
| 横竖屏旋转下 WebView 不重建 | 未单独构造；`AndroidManifest` 的 `configChanges` 与 WebView 实例生命周期由代码审阅确认 |
| 断网失鲜（>6 秒）后首页与悬浮窗不保留缓存活动会话 | 未注入；该判据由 `UiSnapshotCodec` 单测（`!fresh` 六项置空、`ageSec=-1`）覆盖 |
| 渲染进程崩溃后的「重新加载界面」重建 | 无故障注入面（`onRenderProcessGone` 不可外部触发） |
| 通知 → 点击 → 直达 `/messages/:id` | 本轮未构造新的 `notify` 投递与通知点击；深链解析（`ACTION_OPEN_MESSAGE` + `EXTRA_MESSAGE_ID` → `/messages/<id>`，非法或已淘汰回落 `/messages`）由代码审阅确认 |
| Go 全量测试（`go test ./...`） | 用户明确本次不改服务端，按当次约束不执行 |
| `scripts/build-host-tools.ps1`、主机 `device-mcp.exe`/`mcp-probe.exe` 替换、`mcp-probe` 主机 stdio 与手机 HTTP 双端独立探针 | 用户明确 MCP 适配器侧不测试；手机侧适配器仍随整组部署覆盖并启动（`-SkipPhoneMcp` 未使用） |

---

## 5. 观察到的既有异常（不在本次范围，未修改）

联调时发现 `ControlService` 在**服务启动后**每秒向 `/v1/control/stop` 重发一次停止，并把每个
回执记成 `control.response.discarded`（`code=stop_superseded`），使诊断日志每秒增长一行。根因在
`ControlService.sendStop()` 只判 `stopInFlight || !foreground`、没有 `stopPending` 守卫，而 1 Hz
`tick` 无条件调用它（`ControlService.java:115-126`、`418-421`）。

该行为在基线 `b350f42` 上完全相同（`git show b350f42:android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java`
的 `sendStop()` 与 tick 调用一致），本次变更只在 `onConfigurationChanged` 追加了一次按新配置重渲染
（`git diff --numstat` 为 `6 0`），未触及 STOP 同步语义；提案也明确「不改变 `ControlService` 的会话、
O/P、STOP 与显示执行权威」。因此本轮只如实记录，未在实现里暗改；如需收口应另立提案。

---

## 6. 文档门禁

独立只读文档审计 subagent 首轮返回 5 项发现：4 项已修（`README.md` 发行号与 versionCode、
`docs/runbook.md` 「全部已读」措辞、`docs/phone-operations.md` 三态外观名称与固定动作清单）；
第 5 项（`docs/control-protocol.md:201` 的「强制停止应用」与 `ControlState.appKindText` 的「终止进程」）
按提案 §2 非目标 6「维持各自既有定义」判为**已裁决不修**，审阅者复核该理由成立。复检结论
`AUDIT CLEAN`，`docs/` 与 `README.md` 无断链、无过程性措辞、版本值一致。
