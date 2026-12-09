# 验证记录：统一控制 App Web 与原生视图视觉语言并增设四段只读进度轨

- 日期：2026-12-10
- 实现提交：`4245845df602e1f4003aaa05a56663117569fa1c`（分支 `master`，单提交，含代码、`docs/`、`release/versions.json` 与生成文件、提案）
- 基线提交：`f0c9e793573812902444b97b7f2b55ec3acdaa89`
- 提案：[control-app-telemetry-console](../proposals/implemented/control-app-telemetry-console/README.md)
- 发行：`release_version=0.64.0`、`contract_version=48`（未变）、`android_version_code=66`；`source_commit=4245845`、`source_dirty=false`
- 实机：OnePlus `PKR110`，Android 16 / SDK 36，逻辑 `1264×2780` @ `560dpi`，`adb` 序列 `3B1F4SE75CY4B0NW`，非 root（Shizuku Shell UID 2000）
- 依据：提案 §8 验证计划与 `AGENTS.md`；本记录区分「已实现 / 已单测 / 已实测」，未执行项如实列出。

## 1. 变更边界

- 仅控制 App（`android-control`，`com.mobileuse.vnext`）：Web SPA 视觉重构与首卡进度轨、纯 Java `ControlCopy.phaseStage`、`UiSnapshotCodec` App 本地字段 `work.phaseStage`、`OverlayPalette` 全量重写、`StatusOverlay`/`VirtualDisplayPreviewOverlay`/`VirtualDisplayPreviewActivity`/`MainActivity` 回退层与 `res/` 资源、`PreviewLogic.displaySummary`。
- `/api/*`、`/v1/control/sync`、`/v1/control/stop`、`contract_version=48`、14 个 MCP 工具注册表与工具目录指纹不变；`work.phase` 枚举未扩展，`phaseStage` 不进入同步响应载荷。
- 服务端（`cmd/`、`internal/`）、手机 MCP 适配器与固定制品未改动。

## 2. 已实现

落点明细见提案 [§11.1](../proposals/implemented/control-app-telemetry-console/README.md#111-已落地)；差异见 [§11.2](../proposals/implemented/control-app-telemetry-console/README.md#112-与提案不同或未执行)。要点：

- 单一 Zinc Token 表同步覆盖 `styles.css` 与 `OverlayPalette`（16 色合成表 + `EdgeColors`），文字对比度 `≥4.5`、accent `≥3.0`、禁用停止 `<3.0` 由 `OverlayPaletteTest` 20 组组合断言。
- 四段进度轨：`ControlCopy.phaseStage`（单调白名单 + `unknown` 兜底）→ App 本地快照 `work.phaseStage` → `Home.tsx` 单段点亮；未知相态四段全灭并提示「当前阶段：未知」。
- 全屏预览页等宽规格行、底栏状态点/运行标题/「只读监控」胶囊、全宽实心红停止；空态隐藏停止与徽标。
- `docs/` 同步 7 处版本引用与 `control-protocol.md` §5 许可条、`phone-operations.md` §1 描述；`release/versions.json` 单源更新后由 `generate-version.ps1` 生成常量。

## 3. 已单测 / 构建（磁盘替换前，干净提交）

- `./scripts/generate-version.ps1 -Check`：通过（`0.64.0`/`66`/`48` 常量一致）。
- `./android-control/test.ps1`：24 项纯 JVM 测试全绿（`ControlCopyTest` 含 `phaseStage` 白名单/时间线/单调/反向对照；`UiSnapshotCodecTest` 断言 `phaseStage` 受控五值、非 fresh 不泄漏、历史摘要不带该字段；`OverlayPaletteTest` 重写；`PreviewLogicTest` 新增 `displaySummary`）→ `tsc --noEmit` 零诊断 → Vitest 90 项全绿（新增 15 项 tinted/轨道/无轨分支/反向对照）。
- `./scripts/test-nonengine.ps1`：14 个含测试包 `ok`，`scripts/toolcatalog` 无测试文件。
- `./scripts/test-engine.ps1`：911 个顶层用例、16 个互斥前缀组并行全绿，总墙钟 118.4s（单组上限 5m）。
- `scripts/build-release.ps1`（`pwsh` 7.6.6）：签名 APK `control.apk` **23,186,661 B**，`sha256=5e99aaf4ba26f67eb7669c6d6173f870278bd71f0119262f5b541f4acff7f828`；签名证书 `85d99205…`；工具目录 `6d5e8046…`/14。
  - 注：Windows PowerShell 5.1 重压缩 `.so` 条目导致 `STORED` 门禁失败，与既往一致，必须用 `pwsh` 构建。
- `scripts/verify-manifest.ps1`：`PASS`；`scripts/build-host-tools.ps1` 与 `-VerifyOnly`：`PASS`，替换 `build/mcp-probe.exe`（**10,053,120 B**，`sha256=9842c56c96bea98f13a206a24c8b50d0edd470451d0d451bef2695672cf86591`）。

## 4. 磁盘替换与实机观测（保留 App 私有数据）

- 覆盖安装 `0.63.0/65` → `0.64.0/66`：`adb install -r build/release/control.apk` 保留 `firstInstallTime=2026-12-03 08:13:48`；`GET /health` 返回 `release_version=0.64.0`、`contract_version=48`、实例 `ec05a41f-9984-493a-9069-1b2c379abb74`。
- 深色待命首页：Zinc 卡片 10dp 圆角细描边、选中「虚拟屏」软蓝底 + 蓝描边、胶囊 999px、底部全宽实心红「停止操作」。
- 活动态首页（会话 `P4002_1`，虚拟屏 `449`）：tinted 绿色首卡「Agent 运行中 · 等待下一步」+ 紧凑焦点行「刚刚：初始化会话画面 · 已完成」+「屏幕 · ID 449」胶囊；无工作时无进度轨。
- 进度轨：`shell sleep 14` 执行期间两张 1Hz 帧均单段点亮「执行」（准入/派发/提交 灭、标签可见）。同窗口内 availability 回落 `recovering` 属既有 `statusKind` 优先级（`fresh`→`recovering`→`working`），非本次变更。
- 悬浮窗：虚拟屏 `am start --display 449` 打开系统设置后，悬浮预览窗实时显示；`input -d 449 swipe` 滚动后画面随帧更新（1Hz 发布下画面已推进）；右缘把手点开三态面板（12dp 描边、副标题胶囊、红字「停止操作」、消息/控制描边按钮），点击面板外收起为小球（tone 绿环、两字短态「虚/空闲」）。
- 全屏预览页：顶栏等宽规格 `VD ID 449 · 1264×2780 · 560dpi`，底栏绿点 + 「Agent 运行中 · 等待下一步」+「只读监控」胶囊，全宽实心红停止。
- 真实 STOP（全屏页按钮）：停止后空态卡片「虚拟屏已关闭」、底栏新提示「无画面时不显示停止按钮与只读徽标」、停止与只读徽标隐藏、「小窗」禁用；服务侧 `status` → `ended/user_stop`、`cleanup` 四项 `confirmed`、`can_start=true`。`stopPending` 低对比禁用帧因收敛快于 `screencap` 未捕获。
- 主屏共享确认 `AlertDialog` 保持系统原生样式，取消后回到待命首页。
- 浅色主题抽样：浅色 Zinc 首页（`#FAFAFA` 页底、白卡细描边、软蓝选中、浅绿就绪胶囊、实心红按钮）正确；随后恢复深色。

## 5. 独立进程验证（手机 HTTP MCP）

- 临时配置写在仓库外（`%TEMP%/mu-verify/probe/`），`adb forward tcp:18880` 与 `tcp:18882` 后运行本次构建替换的 `build/mcp-probe.exe -transport http-remote -result-mode both -manifest build/release/manifest.json -manifest build/host-tools-manifest.json`。
- 输出 `RESULT PASS`：`contract=48 release=0.64.0`；401/403/401 认证与 Origin 拒绝、允许来源 200；`instructions` 源字节一致、两代协议握手；`tools count=14` 且双清单计数/指纹一致（`sha256=6d5e8046…`）；`act_scroll_schema`/`act_key_schema`（59 键）与 schema 结构检查通过。
- 实机闭环（经手机 HTTP MCP）：`status` → `start`（`P5347_1`，虚拟屏 `450`）→ `observe(full/image)` → `snap` → `wait_for(timeout)` → `shell` → `inspect` → `act(key BACK)` → `end`；`end` 后会话 `client_end`、`cleanup` 四项 `confirmed`、`can_start=true`。
- 探针使用的接入密钥仅在会话内使用，未写入仓库任何文件、日志或本记录。

## 6. 审查与文档门禁

- 独立实现审核（用户要求追加，只读 subagent）：无 blocker；发现项已修正——`README.md` 徽标与版本基线（`0.63.0/65`→`0.64.0/66`）、`docs/release.md` 的 `source_commit` 更新、mock `lastWork` 改为显式对象避免展开带入 `phaseStage`、`StatusOverlay` 面板描边改 `borderStrong`、预览页顶/底栏改单边 1dp 分隔线（`LayerDrawable` 外移裁剪）。
- 独立只读文档审计（`AGENTS.md` 第 15 条）：首轮发现 `control-protocol.md` §5 `phaseStage` 表述可能被读成同步响应字段，改为「App 本地快照字段……不进入同步响应载荷」后复检 **`AUDIT CLEAN`**。
- 提交说明注明上述审核与审计结论。

## 7. 未执行 / 已知缺口

- `stopPending` 的低对比禁用帧未截图捕获（STOP 收敛快于 `screencap` 采样，单测已覆盖该渲染分支）。
- 主屏共享仅验证确认对话框样式与取消路径，未开启真实共享会话（不影响本次视觉验收）。
- 旋转、息屏再亮、悬浮窗权限撤销、深浅色系统切换联动未复测（主题切换经 App 内按钮抽样验证）。
- 依赖 Agent 宿主配置更新与重连由用户自行处理，未在本记录中切换。
