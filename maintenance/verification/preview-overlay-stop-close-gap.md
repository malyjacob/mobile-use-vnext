# 验证记录：悬浮预览窗停止与关闭按钮间距修复

- 日期：2026-12-10
- 实现提交：`c2a94f01b4b840659bfe84b55c0d2c0c21eec47c`（分支 `master`，单提交，含代码、测试、`docs/` 版本引用、`release/versions.json` 与生成文件）
- 基线提交：`4a083d32a1e63ae23c1bd8db7624a7c4ee31ea79`
- 发行：`release_version=0.64.1`、`contract_version=48`（未变）、`android_version_code=67`；`source_commit=c2a94f0`、`source_dirty=false`
- 实机：OnePlus `PKR110`，Android 16 / SDK 36，逻辑 `1264×2780` @ `560dpi`，`adb` 序列 `3B1F4SE75CY4B0NW`（非 root）
- 依据：`maintenance/process.md` 与 `AGENTS.md`；本记录区分「已实现 / 已单测 / 已实测」。

## 1. 分诊与归因

- **分诊：缺陷**。虚拟屏悬浮预览窗（`VirtualDisplayPreviewOverlay`）顶栏的红色「停止」与 `×`（收起本会话预览）水平间距为 `0dp`，两个高影响控件直接相邻，用户报告存在误按急停风险。
- **归因**：`android-control/app/src/main/res/layout/overlay_preview.xml:42-69`——`preview_stop` 无右边距，`preview_close` 紧随其后；点击绑定见 `VirtualDisplayPreviewOverlay.java:167-172`（停止直接触发 `requestStop`，`×` 仅写 `dismissedGeneration`）。
- **同类核查**：`overlay_status.xml` 面板的停止位于独立动作行（与消息/控制按钮等距）；`activity_virtual_display_preview.xml` 与 `MainActivity` 回退层均为全宽停止按钮，不存在其它“破坏性动作紧邻关闭”的布局。
- **取舍声明**：0.44.0 归档提案 `virtual-display-preview` 曾写「关闭按钮与快捷停止按钮在顶栏内紧凑排布」；本次按用户明确要求改为留出明确间距，属规范取舍，由用户直接指定方向、单点改动且不改公开面，故跳过讨论与提案（提交信息已声明）。

## 2. 已实现（先红后绿）

- 新增结构守卫 `android-control/tests/com/mobileuse/vnext/PreviewOverlayLayoutTest.java`：读取 `overlay_preview.xml`，断言 `preview_stop` 与 `preview_close` 直接位于 `preview_topbar`、`close` 紧随 `stop` 且为最右控件、二者水平间距（`stop.marginEnd + close.marginStart`）`≥8dp`。
- 先红证据（修复前）：`AssertionError: stop/close horizontal gap >= 8dp, actual 0dp`（`android-control/test.ps1 -SkipWeb`）。
- 修复：`preview_stop` 增加 `android:layout_marginEnd="10dp"`；测试转为绿。
- `android-control/test.ps1` 接线新测试并传入 `-Dmobileuse.androidRes=<app/src/main/res>`。

## 3. 已单测 / 构建（干净提交）

- `./scripts/generate-version.ps1 -Check`：`version source consistent: release=0.64.1 contract=48 android_version_code=67`。
- `./android-control/test.ps1`：JVM 25 项全绿（含 `PreviewOverlayLayoutTest`）→ `tsc --noEmit` 零诊断 → Vitest 90 项全绿。
- `./scripts/test-nonengine.ps1`：17 包（16 个含测试包 `ok`，`scripts/toolcatalog` 无测试文件）。
- `./scripts/test-engine.ps1`：911 用例 / 16 组全绿，墙钟 89.7s。
- 独立只读文档审计：**`AUDIT CLEAN`**（7 份 `docs/` + README 的版本同步与 `release/versions.json`、生成常量、`AndroidManifest.xml` 一致；无过程性措辞）。
- 发布构建（`pwsh` 7.6.6，`source_dirty=false`）：APK `23,186,661 B`、`sha256=b3e7bd68ecd99849fa91af70feb0a8a45d19fd862bb8525024805be4b1d99b1b`、签名证书 `85d99205…`、工具目录 `6d5e8046…`/14；Windows 探针 `10,053,120 B`、`sha256=e665b3086a5ecf7fa352cd3ef305cc63945895991b96088624c50b7a78ce7e83`；`verify-manifest.ps1` 与 `build-host-tools.ps1 -VerifyOnly` 均 `PASS`。

## 4. 磁盘替换与实机观测

- `adb install -r build/release/control.apk`：`0.64.0/66` → `0.64.1/67`，`firstInstallTime=2026-12-03 08:13:48` 保留；`/health` 返回 `release_version=0.64.1`、`contract_version=48`（实例 `7eaae032-9ce2-4b5d-9805-76042758b12e`）。
- 会话启动后悬浮预览窗自动浮出：顶栏「停止」与 `×` 之间现在有清晰的 `10dp` 水平间距（截图比对修复前后，与 0dp 相邻状态明显可辨）。
- 误按边界实测：点 `×` 后预览窗收起，`status` 显示会话仍为 `active`（`can_start=false`、`blocking_code=session_exists`），未触发急停。
- 重新开启预览窗后点「停止」：会话 `ended/user_stop`、`cleanup` 四项 `confirmed`、`can_start=true`，停止功能未受影响。

## 5. 独立进程验证（手机 HTTP MCP）

- 本次构建替换的 `build/mcp-probe.exe` 经 `adb forward` 转发 `18880`/`18882`，独立跑 `-transport http-remote -result-mode both -manifest build/release/manifest.json -manifest build/host-tools-manifest.json` → **`RESULT PASS`**；探针会话 `P1387_14` 以 `client_end` 结束、`can_start=true`。
- 临时配置位于仓库外并已在验证后删除；接入密钥仅会话内使用，未写入仓库或本记录。

## 6. 未执行 / 已知缺口

- 未逐档截图 `116dp` 最小预设宽度下的顶栏文案挤压表现（间距修复与文案字号无引用关系，自动字号已存在）。
- 浅色主题下的间距未单独复测（同一 XML 几何，与主题渲染无关）。
- 依赖 Agent 宿主配置与重连由用户自行处理。
