# 分册 03：构建流水线、验证计划、交付门禁与实施顺序

状态：已实现（实现提交 `2ca0b9d`，2026-11-29）。
基线提交：`b350f4206697f147c745ee40d3aee85a00c14c45`（分支 `master`，`2026-11-29`；代码前进后须重新核对）。
适用范围：前端与 APK 联合构建、测试矩阵（单元/反向对照与实机闭环）、发布三项交付与 S0–S9 实施顺序。
影响范围：`android-control/web/`、`android-control/build.ps1`、`android-control/test.ps1`、`.gitignore`、`release/versions.json` 及生成文件、`docs/`。
契约（`/api/*` 字段与 `contract_version`）：不改变。

所属总览：[README.md](README.md)。对应模板章节：`§6 实现方案`、`§7 预期效果与能力边界`、`§8 验证计划`、`§9 已定与未决`、`§10 实施顺序`。

---

## §6 实现方案

### 6.1 接口与文件清单

| 位置 | 改动类型 | 说明 |
| --- | --- | --- |
| `android-control/web/` | 新增目录 | React 19（在 S1 按 npm 最新稳定版锁定精确版本并提交 `pnpm-lock.yaml`）、Vite、TypeScript、`@tailwindcss/vite`（Tailwind CSS v4）、Vitest 测试 |
| `android-control/web/src/bridge/` | 新增前端桥接与类型 | `ControlNative` / `ControlUI` TS 契约；仅在 `import.meta.env.DEV` 下加载多状态 Mock 调试器，生产构建通过 tree-shaking 完全剔除 |
| `android-control/app/src/main/java/com/mobileuse/vnext/WebAssetPath.java` | 新增纯 Java 类 | 同源校验、编/解码态双重防路径穿越、SPA 路由白名单与 MIME 映射（无 Android/org.json 依赖，供 JVM 单测） |
| `android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotCodec.java` | 新增纯 Java 类 | 接收纯 Java `Input`，以纯 Java 状态逻辑与 RFC 8259 转义生成 `UiSnapshot` JSON 与受控摘要文本（无 Android/org.json 依赖，供 JVM 单测） |
| `android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotMapper.java` | 新增 Android 适配类 | 读取 `ControlState`、`ControlApplication.messages()`、权限开关与 `ThemePreference` 构造 `UiSnapshotCodec.Input` |
| `android-control/app/src/main/java/com/mobileuse/vnext/ThemeLogic.java` | 新增纯 Java 类 | 三态主题（`system`/`light`/`dark`）白名单归一化与 `resolveDark`（无 Android 依赖，供 JVM 单测） |
| `android-control/app/src/main/java/com/mobileuse/vnext/ThemePreference.java` | 新增 Android 包装类 | 基于 `SharedPreferences("control_ui")` 与 `Configuration` 委托 `ThemeLogic` 读写与解析深浅色 |
| `android-control/app/src/main/java/com/mobileuse/vnext/OverlayPalette.java` | 新增纯 Java 类 | 悬浮窗四态颜色映射表（含 `stopPending` 禁用态，无 Android 依赖，供 `StatusOverlay` 与 JVM 单测共用） |
| `android-control/app/src/main/java/com/mobileuse/vnext/WebAssetInterceptor.java` | 新增 Java 类 | 包装 `WebViewClient.shouldInterceptRequest`、CSP 头注入与主文档异常回调 |
| `android-control/app/src/main/java/com/mobileuse/vnext/ControlBridge.java` | 新增 Java 类 | `@JavascriptInterface` 方法白名单、参数校验、主线程派发、剪贴板操作与 `ControlUI` 投递 |
| `android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java` | 修改 | 替换为 WebView + 原生 0ms STOP 兜底双层壳、深链缓冲、预测性返回、`onResume`/`onRequestPermissionsResult` 刷新与 `configChanges` 热更新 |
| `android-control/app/src/main/java/com/mobileuse/vnext/MessageCenterUi.java` | 删除 | 原 `AlertDialog` 消息中心已由 SPA `/messages` 与 `/messages/:id` 完整替代 |
| `android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java` | 修改 | 接入 `OverlayPalette`，移除硬编码 `0xFF334155`，保留 `stopPending` 禁用态并响应主题切换与配置变更 |
| `android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java` | 最小修改 | 在 `onConfigurationChanged(Configuration newConfig)` 显式传递新配置并刷新 `overlay.render(...)` |
| `android-control/app/src/main/java/com/mobileuse/vnext/DiagnosticLog.java` | 最小修改 | 新增 WebView 渲染退出/主文档错误白名单事件枚举 |
| `android-control/app/src/main/AndroidManifest.xml` | 修改 | 为 `MainActivity` 增加 `android:configChanges`（避免切暗黑/旋转重建 WebView） |
| `android-control/app/src/main/res/` | 修改 | 更新 `activity_main.xml`（双层壳）、`values-night/` 主题与原 `overlay_*.xml` 视觉对齐 |
| `android-control/tests/` | 新增 JVM 单测 | 新增 `WebAssetPathTest.java`、`UiSnapshotCodecTest.java`、`ThemeLogicTest.java`、`OverlayPaletteTest.java` |
| `android-control/build.ps1` | 修改 | 清理并重建 `build/web-assets/ui/`，检查无 `.map` 后通过 `aapt2 link -A` 打入 APK |
| `android-control/test.ps1` | 修改 | 在保留现有测试基础上接入新增纯 JVM 单元测试与前端 Vitest/TypeScript 检查 |
| `.gitignore` | 修改 | 排除 `android-control/web/node_modules/` |
| `release/versions.json` 及生成文件 | 修改 | `release_version`: `0.41.0 → 0.42.0`、`android_version_code`: `43 → 44`、`contract_version` 维持 `37` |
| `docs/` | 同步更新 | 按实际落地行为更新 `docs/phone-operations.md`、`docs/release.md`、`docs/runbook.md`（若构建/页面说明有涉及）及 `docs/control-protocol.md`（如有 UI 叙述涉及） |

### 6.2 构建产物流向与干净工作树保障

- Vite `build.outDir` 设为 `../build/web-assets/ui`（位于已被 `.gitignore:21` 忽略的 `android-control/build/` 内），**绝不输出到 `app/src/main/assets/`**；`android-control/web/tsconfig.json` 关闭 `incremental`（或将 `tsBuildInfoFile` 指向 `../build/web-cache/`），避免 `tsc` 在源码目录写出缓存文件导致 `build-release.ps1`（[scripts/build-release.ps1:210-221](../../../../scripts/build-release.ps1#L210-L221)）判定 `source_dirty=true`。
- `android-control/build.ps1` 执行流程：
  1. 校验 `node` / `pnpm` 存在；
  2. 先清空并重建 `build/web-assets/`（防止旧内容哈希资产残留打入 APK），再执行 `pnpm --dir <web> install --frozen-lockfile` 与 `pnpm --dir <web> build`；
  3. 断言 `build/web-assets/ui/index.html` 存在，且 `build/web-assets/` 下**不存在任何 `.map` 源映射文件**；
  4. 执行 `aapt2 link` 时附带 `-A (Join-Path $buildDirectory 'web-assets')`；
  5. 其余 `javac --release 8 → d8 → zipalign → apksigner` 流水线与签名密钥保持不变。
- 此设计确保执行 `./scripts/build-release.ps1` 后 `git status --porcelain` 保持绝对干净（`source_dirty=false`），不会触发 `scripts/verify-manifest.ps1` 拒绝。

### 6.3 日志、版本与文档审计门禁

- 仅手改 `release/versions.json` 并运行 `scripts/generate-version.ps1`；构建前必经 `-Check` 校验。
- `docs/` 改动严格遵守 `AGENTS.md` #11/#15：只写正式已实现架构、现行契约与运维说明，提交前由独立只读 subagent 审计取得 `clean` 结论。

---

## §7 预期效果、成本与能力边界

### 7.1 预期效果
- 主屏状态、操作模式、异常告警、消息未读与 STOP 入口层级清晰，正常待命时消息中心与模式切换均位于首屏可见范围；
- 原生冷启动/崩溃遮罩确保任何场景下 STOP 0ms 可达；
- 四态悬浮窗与主界面共用一套深浅色与语义色板。

### 7.2 不能治什么（能力边界）

| 现象 | 原因 |
| --- | --- |
| 不提供虚拟屏实时画面预览 | 第一版非目标，保持 `ImageReader` 仅排空 |
| 无系统 WebView 组件的极端裁减系统无法展现 React 界面 | 依赖系统内置 WebView 渲染容器；此时由原生兜底遮罩维持 STOP 与主状态可见 |
| 不缩短服务端停止确认或资源清理耗时 | UI 层重设计不修改 `engine`、`ControlService` 或 ADB 收尾路径 |
| Windows 构建机仍需具备 Node 24 与 pnpm 11 | 前端构建步骤在打包阶段依赖主机已安装的 Node/pnpm 工具链 |

### 7.3 成本
- **APK 体积**：基线 `104 KB` 预计增长至 **`180–260 KB`**（APK ZIP 压缩后），实施验证设硬门限 `<= 512 KB`。
- **运行时内存与寿命**：`WebView` 实例仅在 `MainActivity` 存活期间存在；`onDestroy()` 销毁实例后，后台 `ControlService` 保持零 WebView 内存占用。
- **构建耗时**：`android-control/build.ps1` 每次新增约数秒级 Vite 打包耗时，可通过 pnpm 本地缓存复用依赖安装。

---

## §8 验证计划

### 8.1 单元测试与反向对照

1. **Java 纯 JVM 单测（`./android-control/test.ps1`）**：
   - `WebAssetPathTest`：验证 `..` / `%2e` 路径穿越、`\` / `%5c`、`%00`、非 `https`、非 `appassets.local`、非 `GET` 请求均拒绝；验证 `/`、`/messages`、`/messages/M18` 命中 `ui/index.html`，未知路径（如 `/admin`、`/assets/foo.map`）返回 404，已知资产扩展名返回精确 MIME。**反向对照**：移除或破坏路径穿越校验或 host 校验后，对应负例必须失败。
   - `UiSnapshotCodecTest`：基于纯 Java `UiSnapshotCodec.Input` 覆盖全部 10 种 `statusKind`、失鲜断线时 `control.session`/`work`/`cleanup` 强制置空、`connection.serviceInstanceId` 与整数 `ageSec`、双通知频道状态独立透出、`stopError`/`displayError`/`overlayIssue`/`cleanupUnconfirmed` 与摘要无 `control_token`/消息正文泄露。**反向对照**：若失鲜时未屏蔽旧会话或摘要包含正文/token，断言必须失败。
   - `ThemeLogicTest` & `OverlayPaletteTest`：验证合法枚举白名单、非法输入回退 `system`、`resolveDark` 与 5 种语义色 × 深浅色 × `stopPending` 禁用态均输出有效对比色值。
   - 保留现有 `DisplayAttemptGateTest` 与 `MessageListTest` 回归全绿。
2. **Web 前端测试（`pnpm --dir android-control/web test` + `tsc --noEmit` + `pnpm build`）**：
   - 验证 10 种 `statusKind` 与 9 组代表场景的渲染（状态文案、颜色语义、脉冲类控制）；
   - 验证异常优先横幅在全就绪时隐藏、缺失权限时展示且仅暴露对应修复按钮；
   - 验证点击“主屏共享”仅调用 `ControlNative.selectMode('primary')` 而不会在 JS 内自切状态；
   - 验证消息过滤（全部/未读）与详情渲染使用安全文本节点，无 `innerHTML`；
   - 验证产物检查：构建输出无 `.map` 文件、无 `import.meta.env.DEV` Mock 残留、无外部 CDN 引用。
3. **Go 后端全量回归**：
   - 由主代理在提交前亲自运行 `GOEXPERIMENT=jsonv2 go test ./...`（按仓库规则单次超时 15 分钟），证明零后端及契约回归。

### 8.2 实机闭环与发布三项交付（`AGENTS.md` #19）

本提案涉及 APK 与发行版本号变更，实施阶段由主代理亲自完成三项交付：

1. **手机整组覆盖部署（含手机 MCP、保留 App 私有数据）**：
   - 在已提交的干净工作树上执行：
     - `./scripts/build-release.ps1`
     - `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`
     - `./scripts/deploy.ps1 -SkipBuild -Manifest build/release/manifest.json`
   - 核验手机 `control.apk` 版本为 `0.42.0`（versionCode `44`）、`contract_version=37`、App 私有目录（`messages.json` / `connection.json`）跨升级保留、`can_start=true`。
2. **覆盖变更行为的最小实机闭环**：
   - 冷启动阶段先观察到原生兜底后无缝切换至 WebView 首页；确认首页异常优先折叠态与悬浮窗（方案 B）四态视觉对齐；
   - 实机测试 `虚拟屏 ↔ 主屏共享` 切换：点击主屏弹出原生 `AlertDialog`、取消保持虚拟屏、确认切入主屏后切回虚拟屏零阻力恢复；
   - 触发一次 `notify` 送达 → 系统通知 → 点击直达 `/messages/:id` → 验证本地未读数递减、首页与悬浮球角标同步减少、`复制全文` 可用且服务侧消息队列已释放（不回传已读）；
   - 打开「运行详情」底部抽屉核对字段完整且 `复制摘要` 无正文/token；
   - 切换深浅色主题与横竖屏旋转，确认 WebView 不重建且系统栏/`StatusOverlay` 同步变色；
   - 验证从 WebView 底栏、原生悬浮窗、常驻通知触发 STOP 均立即撤权并同步服务，并验证断网失鲜（>6 秒）后首页与悬浮窗不保留缓存活动会话。
3. **同源码提交构建替换 Windows 主机工具与双端独立探针验证**：
   - 在同一干净实现提交上运行：
     - `./scripts/build-host-tools.ps1`
     - `./scripts/build-host-tools.ps1 -VerifyOnly`
   - 核验 `build/device-mcp.exe` 与 `build/mcp-probe.exe` 磁盘替换与 `build/host-tools-manifest.json`；
   - 分别用新构建的 `build/mcp-probe.exe` 独立验证主机 stdio（`build/device-mcp.exe`）与手机 HTTP MCP（`http://127.0.0.1:18883/mcp`）。
   - **责任边界**：依赖该服务的外围 Agent 客户端配置、其托管 MCP 进程重启与重连默认由用户处理，不作为独立探针或本仓库交付门禁。

### 8.3 验证记录

实机与单测真实执行结果写入 `maintenance/verification/control-app-ui-redesign.md`，严格区分「已实现 / 已单测 / 已实测」，注明实现提交 hash、产物哈希、设备序列、实际命令与输出。

---

## §9 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| UI 技术栈 | React 19 + Vite + TypeScript + Tailwind CSS v4，打包进 APK，运行于系统 WebView |
| 构建链与产物流向 | 沿用 Windows 原生 Android SDK 工具链（零 Gradle/AndroidX/Kotlin）；Vite 输出到 `android-control/build/web-assets/ui/` |
| 首页结构 | 异常优先（全正常折叠系统就绪条、仅异常顶部出修复卡）；砍掉 `/setup`；详情进底部抽屉；参考 `preview/control-app-preview.html` |
| STOP 兜底 | 纯 WebView 整页 + 原生冷启动/故障 0ms STOP 遮罩 |
| 模式切换确认 | 切入主屏固定原生 `AlertDialog`；主屏切回虚拟屏零阻力直接切换 |
| 主题系统 | `跟随系统 / 浅色 / 深色` 三态切换，跨 WebView、系统栏、原生弹窗、兜底遮罩与悬浮窗同步 |
| 消息加载与便利项 | 列表摘要 + 单条按需全文、`全部/未读` 过滤、详情`复制全文`、抽屉`复制摘要` |
| 悬浮窗策略 | 方案 B：四态逻辑不变，同版完成视觉与深浅色/状态环对齐 |
| 协议与版本号 | `/api/*` 与 `contract_version=37` 不变；发行号升 `0.42.0`、`android_version_code` 升 `44` |
| 发布交付范围 | 按仓库默认三项交付完整执行（手机整组部署、最小实机闭环、主机工具替换与双路探针） |

### 9.2 未决

- **本提案包确认**：需用户审阅本目录（含审阅记录）并明确确认后方可进入实施。
- **React 19 精确小版本**：在 S1 初始化 `android-control/web/package.json` 时由实现者从当前稳定 npm 19.x 锁定精确版本并提交 `pnpm-lock.yaml`，不悬空浮动范围。

---

## §10 实施顺序

按以下顺序推进（S1 与 S2/S4 在前端与纯 Java 层互不阻塞时可并行开发）：

- **S0 版本与忽略配置准备**：更新 `release/versions.json`（`0.42.0` / `44`）并执行 `scripts/generate-version.ps1`；更新 `.gitignore` 忽略 `android-control/web/node_modules/`。
- **S1 前端脚手架与界面实现**（可与 S2 并行）：搭建 `android-control/web/`（React 19 + Vite + TS + Tailwind v4），实现 3 路由、详情抽屉、桥接与开发期 Mock；补全 Vitest 测试与构建产物审计。
- **S2 纯 Java 逻辑与 JVM 单测**（可与 S1 并行）：实现 `WebAssetPath`、`UiSnapshotCodec`、`ThemeLogic`、`OverlayPalette` 及对应测试，更新 `android-control/test.ps1` 并确保先写反向对照用例验证通过。
- **S3 Android 原生壳与桥接集成**：实现 `UiSnapshotMapper`、`ThemePreference`、`WebAssetInterceptor`、`ControlBridge`，重写 `MainActivity` 与 `activity_main.xml`（双层壳 + 0ms 原生遮罩 + 单一 Insets + 深链缓冲 + 预测性返回 + `onResume`/`onRequestPermissionsResult` 刷新），更新 `AndroidManifest.xml` 与 `DiagnosticLog.java`，删除 `MessageCenterUi.java`。
- **S4 原生悬浮窗视觉对齐**：在 `StatusOverlay.java`、`ControlService.java` 与 `res/` 中接入 `OverlayPalette`，完成四态与主题对齐。
- **S5 构建集成与包体校验**：更新 `android-control/build.ps1` 串联前端构建与 `aapt2 -A`，执行构建并核对 APK 体积与签名校验。
- **S6 文档同步**：同步更新 `docs/` 相关章节。
- **S7 独立只读文档审计**：发起独立只读 subagent 审计本次全部 `docs/` 改动并修正至 `clean`。
- **S8 提交实现与全量实机验证**：运行 Go 全量回归后创建实现提交；在干净实现提交上执行 `build-release.ps1`、`verify-manifest.ps1`、`build-host-tools.ps1`（及 `-VerifyOnly`）、`deploy.ps1`、最小实机闭环验收与双路 `mcp-probe.exe` 独立验证。
- **S9 提案归档与记录**：将本目录移至 `maintenance/proposals/implemented/control-app-ui-redesign/`，重写相对链接，补全 `README.md` §11、写入 `maintenance/verification/control-app-ui-redesign.md` 并更新 `maintenance/status.md` 后单独提交归档。
