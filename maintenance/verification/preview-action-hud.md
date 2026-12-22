# 虚拟屏只读预览画布操作轨迹 HUD 实现及 0.86.0 实机验证记录

**范围声明：本次包含实现代码与 12 份正式文档、Android JVM/tsc/Vitest 与 Go 全量测试、独立只读实现审查、独立只读文档审计、跨平台构建与双清单核验、OnePlus 同签名覆盖安装、Windows 独立 HTTP MCP 探针，以及 OnePlus `PKR110` 虚拟屏上探针 App（`com.mobileuse.probe/.HudFixtureActivity`）在悬浮小窗（`SINK_PIP`）与独立全屏预览页（`SINK_ACTIVITY`）的全量实机 HUD 闭环。**

## 对应提交与版本

- 实现提交：
  - `61cf89ab430d8e75cba524c511c55cf6c2edab1e`（主实现、测试、探针夹具与正式文档同步）
  - `1eb4496124babbb0daa37e455ff6a5a7a69dadbe`（实机截屏复核发现的 `422 no_safe_point` 零值落点过滤与 `PreviewHudView` 无落点徽标居中修复，带先红单测与同类核查）
- 基线提交：`f577256ae63d877191c4a8a8eab85dab87a3f938`（分支 `master`）
- 版本源：`release_version=0.86.0`、`contract_version=62`、`android_version_code=91`
- 提案归档：[preview-action-hud.md](../proposals/implemented/preview-action-hud.md)

## 环境与设备

- 主机：Windows PowerShell；Go `1.27.1`（`GOEXPERIMENT=jsonv2`，交叉目标 `linux/arm64`、`CGO_ENABLED=0`）；OpenJDK `17.0.20.1`；Node `v24.10.0`；pnpm `11.21.0`
- 手机：OnePlus `PKR110`，Android 16 / API 36，非 root，序列号 `3B1F4SE75CY4B0NW`
- 已确认端口转发：`3B1F4SE75CY4B0NW tcp:18881 tcp:18880`、`3B1F4SE75CY4B0NW tcp:18883 tcp:18882`
- 测试认证密钥仅从 Windows 用户级环境变量 `MOBILE_USE_TEST_TOKEN_ONEPLUS` 读取并经内存环境变量传递，未回显或写入命令行参数、仓库、日志与本记录。

## 实现审查与文档审计

- **独立只读实现审查**（`Gemini Helium (XHigh)`）：初审发现 1 项 IMPORTANT（`HudFixtureActivity` 同窗遮挡节点在引擎同窗 L2 规则下不会返回 `422 no_safe_point`，已改为独立 `PopupWindow` 并移出滚动容器）与 3 项 MINOR（`PreviewHudWireRules` 收紧为小写 UUID、`ControlService` 唤醒补 `!powerInteractiveNow()`、`PreviewHudView` 缓存 `DashPathEffect`），全部采纳修正并复检 **`CLEAN`**。
- **独立只读文档审计**（`Gemini Helium (High)`，按 `AGENTS.md` #15）：覆盖全部 12 份 `docs/*.md`（`architecture.md`、`benchmark.md`、`client.md`、`control-protocol.md`、`integration.md`、`interface.md`、`maintenance-evidence.md`、`mcp.md`、`phone-operations.md`、`quickstart.md`、`release.md`、`runbook.md`）；修正 2 处心跳节拍措辞漂移（`docs/control-protocol.md:11` 与 `docs/interface.md:546`）后复检 **`CLEAN`**。另同步 `README.md:98` 与 `README.zh-CN.md:98` 的契约号至 `62`。

## 全量测试与构建（主代理于最终修复提交 `1eb4496` 后集中执行）

| 命令 | 真实结果 |
| --- | --- |
| `./scripts/generate-version.ps1 -Check` | `version source consistent: release=0.86.0 contract=62 android_version_code=91` |
| `GOEXPERIMENT=jsonv2 go vet ./...` | 通过 |
| `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | 通过 |
| `./android-control/test.ps1` | 全部纯 Java JVM 单测（含 `PreviewHudWireRulesTest`、`PreviewHudGeometryTest`、`PreviewHudTrackerTest`、`PreviewSyncCadenceTest`、`PreviewOverlayLayoutTest`）、`AndroidNodeAdapterTest`、`internal/android` 与 Vitest `2 files / 91 tests passed` |
| `./scripts/test-nonengine.ps1` | 19 个非引擎 Go 包全部 `ok`（含 `internal/protocol`、`internal/httpapi`、`internal/client`、`internal/mcp`、`scripts/mcp-probe`、`cmd/*`） |
| `./scripts/test-engine.ps1` | `1148` 个顶层用例、`16` 个互斥分组全部 `ok`，墙钟 `132.4s` |

## 双端发布产物、清单核验与交付区分（`AGENTS.md` #19）

从干净实现提交 `1eb4496124babbb0daa37e455ff6a5a7a69dadbe` 执行：

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
./scripts/build-probe.ps1 -Isolated
```

- **清单核验**：
  - `build/release/manifest.json`：`PASS`，`source_commit=1eb4496124babbb0daa37e455ff6a5a7a69dadbe`，`release_version=0.86.0`，`contract_version=62`，Android `versionName=0.86.0` / `versionCode=91`，签名证书 SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`，工具目录 `14 / 2140e7288f672014113109a682f103ee62e01042a70fd21b317d053d1dfe160b`。
  - `build/host-tools-manifest.json`：`PASS`，`source_dirty=False`，与手机清单 `source_commit`、发行号、契约号与工具目录指纹一致。

| 产物 | 字节数 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | `24,251,784` | `efc600e8b5dc5fd4f7372f65eb7679cb04a901686f020364086da6f5465d9cb2` |
| `build/mcp-probe.exe` | `10,294,272` | `1ec26d4a629f7db326b4be589195bc3b460c9a79a3244d94f36e9d47cdc29a52` |

- **主机磁盘替换**：`build/mcp-probe.exe` 与 `build/host-tools-manifest.json` 已以同源码提交 `1eb4496` 替换并通过 `-VerifyOnly`。
- **手机单 APK 同签名覆盖安装**：
  - `adb -s 3B1F4SE75CY4B0NW install -r build/release/control.apk` 成功；`com.mobileuse.vnext` 升至 `versionName=0.86.0` / `versionCode=91`，`firstInstallTime=2026-12-03 08:13:48` 保持不变（App 私有数据与配对密钥完整保留），`lastUpdateTime=2026-12-23 04:35:38`。
  - `GET /health` 返回 `{"status":"ok","contract_version":"62","service_instance_id":"92e8309f-4338-4072-95d4-d212d5a40895","release_version":"0.86.0"}`，认证 `POST /api/status {}` 返回 `can_start=true`。
  - 探针 App：`adb -s 3B1F4SE75CY4B0NW install -r android-control/build-probe/test-target/probe.apk` 同签名覆盖安装成功。
- **独立进程验证（手机 HTTP MCP）**：将含接入密钥的临时配置写于仓库外系统临时目录并在 `finally` 中删除，运行：

```powershell
./build/mcp-probe.exe -transport http-remote -config <仓库外临时配置> -result-mode text `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -timeout 240
```

  输出 **`RESULT PASS`**（退出码 `0`）：`service_remote transport=http-remote contract=62 release=0.86.0 process_managed=false`；认证 401/403/200 与 Origin 门禁；`instructions` `19249` 字节与源一致；`2026-07-28` / `2025-11-25` / `2025-06-18` 三协议发现、会话与 `DELETE 204`/复用 `404`；14 工具目录及双清单指纹 `2140e7288f672014113109a682f103ee62e01042a70fd21b317d053d1dfe160b` 一致；虚拟屏 `start → app_find/app_list → observe → snap → wait_for → shell → timeline → inspect → act(BACK) → end → cancel` 闭环全过。
- **依赖方切换**：本次未修改外部 Agent 宿主 MCP 配置或触发重连，按 `AGENTS.md` #19 由用户自行处理。

## 实机 HUD 闭环验证（`com.mobileuse.probe/.HudFixtureActivity`）

### 1. 悬浮预览小窗（`VirtualDisplayPreviewOverlay` / `SINK_PIP`）

所有场景均在 OnePlus 虚拟屏运行并并行通过 `adb exec-out screencap -p` 抓取主屏截屏至仓库外临时目录目视核对（原始截屏未入库）：

- **全部 8 类 `act` 竖屏（`r=0`，`1264×2780`）**：
  - `tap`（ref + 坐标）：ref 展示目标框与落点波纹，坐标展示无框波纹，均 `200 executed`；
  - `long_press`（ref）：700ms 蓄力期截屏确认目标框与顺时针圆弧及圆心，`200 executed`；
  - `double_tap`（坐标）：双层同心波纹精准居中于 `HUD Double Tap Target`，`200 executed`；
  - `swipe`（700ms）：轨迹线段、动态光点与终点箭头落在 `HUD Swipe Track` 内，`200 executed`；
  - `scroll`（`HUD Scroll List` 容器 ref，`direction=down, amount=half`）：虚线无填充容器框与滑行箭头精准贴合滚动区，`200 executed`；
  - `pinch`（`expand` / `contract`）：双向双指轨迹箭头与中心十字精准居中于 `HUD Pinch Zone`，`200 executed`；
  - `text` 三路径：未聚焦 + `submit_ref` 同屏呈现输入框高亮/光标与提交按钮点击波纹（`200 executed`）；已聚焦快轨 + `ENTER` 呈现输入框高亮/光标与顶部 `ENTER` 胶囊（`200 executed`）；自动禁用提交按钮稳定触发 `409 outcome=partial`（`text_submit_not_executed`），截屏确认提交按钮显示琥珀虚线框 + 居中 `!` 徽标；
  - `key` 脱敏：`BACK`（经 API 36 `OnBackInvokedCallback` 拦截留在当前页，`HUD Key Log` 递增）、`A` → `CHAR`、`1` → `DIGIT`、`CTRL+C` → `CTRL+C`，四项顶部胶囊均准确脱敏且水平居中。
- **失败高亮与实机缺陷闭环**：
  - `revalidate` 失败：通过 `singleTop` `onNewIntent` 将 `HUD Shift Target` 偏移 `140dp` 后以旧观察触发 `act(tap)`，确定性返回 `409 target_changed`，截屏确认旧目标位置原地翻红虚线并居中显示 `×`；
  - 静态 `422 no_safe_point`：首轮（`61cf89a`）截屏暴露 `×` 落在画布左上角 `(0, 0)`，归因并修复于 `1eb4496`；复测截屏确认红虚线框贴合 `HUD Occluder Cover` 且 `×` 精准居中于框内，左上角零残留。
- **零侵入对照**：在 `422 no_safe_point` 红虚线框于悬浮小窗持续显示期间同步调用虚拟屏 `POST /api/snap`（`466×1024` JPEG，`61,951 B`），目视核对虚拟屏图像与节点树中**零 HUD 痕迹**。
- **横屏 `r=1` / `r=3`、中途清零与往返不重播**：
  - 切至横屏 `r=1`（`2780×1264`）与反向横屏 `r=3`（`2780×1264`），小窗自动横向正向渲染；左半屏 `HUD Tap Target`、右半屏 `HUD Pinch Zone` 与 `HUD Double Tap Target` 截屏均精准对齐，`BACK`/`CTRL+C` 胶囊顶部居中清晰可读；
  - 在 `r=1` 触发 `422 no_safe_point` 红框停留期内立即旋转至 `r=3`，截屏确认旧红框瞬间清零；随后 `r=3 → r=0` 往返旋转回竖屏，截屏确认未重播早期 `r=0` 轨迹；`end` 后小窗关闭且 HUD 清零。

### 2. 独立全屏预览页（`VirtualDisplayPreviewActivity` / `SINK_ACTIVITY`）

由用户在主屏点击首页「虚拟屏实时预览」卡片进入全屏预览页（`VD ID 1081`）后自动执行全量动作并截屏核对：

- **竖屏 `r=0`**：`long_press` 蓄力弧、`swipe` 轨迹箭头、`422 no_safe_point` 红虚线框与居中 `×`、`key CTRL+C` 顶部胶囊全部像素级对齐；
- **横屏 `r=1`（90° 顺时针横躺画布）**：`HUD Tap Target`、`HUD Pinch Zone`（双指箭头随画布竖向 90° 精确对齐）与 `HUD Double Tap Target` 均与横躺靶点吻合；`key BACK` 胶囊保持与顶/底栏一致的**水平正向顶部居中**；`422 no_safe_point` 期间旋转至 `r=3` 立即清零；
- **反向横屏 `r=3`（90° 逆时针横躺画布）**：`HUD Tap Target` 与 `HUD Pinch Zone` 按 `(ly, 1-lx)` 反向映射精准对齐，`key CTRL+C` 胶囊仍保持水平正向顶部居中；
- **收尾**：恢复竖屏并执行 `end`，最终 `/api/status` 确认 `can_start=true` 且 `cleanup` 四项（`execution`/`tasks`/`recents`/`display`）均为 `confirmed`。

## 已实现 / 已单测 / 已实测 与 证据边界

| 项 | 状态与说明 |
| --- | --- |
| 引擎 `preview_hud` 投影、8 类 `act` 演化、锁守卫、隔离与严格线协议 | **已实现 / 已单测 / 已实测**（Go 协议与引擎单测 + OnePlus 实机全量闭环） |
| Android 四向几何、去重防重播追踪、250ms/80ms 尾沿合并节拍、通知去重与双预览出口渲染 | **已实现 / 已单测 / 已实测**（36 项 JVM 单测 + 91 项 Web 单测 + OnePlus PIP & 全屏页实机截屏） |
| 底层 `uiautomator` 横屏跨 `x=1264` 节点截断现象 | **实机观察（既有上游行为，未改动）**：虚拟屏横屏（`2780×1264`）下，跨 `x=1264` 的节点（如居中按钮与全宽底栏）在 `u2` 原始 dump 中 `bounds.right` 被截断为 `1264`，HUD 如实绘制引擎拿到并点击的几何；不跨界的左右半屏靶点均完整对齐。 |
| `96dp` 极窄小窗手动缩放、`rotation=2` 与非 root `diagnostics.log` 直读 | **已实现 / 已单测，未单独实机**：由 `PreviewHudGeometryTest`、`PreviewHudTrackerTest`、`PreviewOverlayLayoutTest` 与引擎零泄露单测覆盖；非 root 正式签名包无法 `run-as` 读取应用私有目录日志。 |
| 主屏共享模式（`mode="primary"`）输出空数组 `[]` | **已实现 / 已单测**（`TestPreviewHudPrimaryModeAlwaysEmpty` 与协议/追踪单测覆盖），本次未另切主屏模式实机复测。 |
| 外部 Agent 宿主配置与重连 | 未执行，按 `AGENTS.md` #19 由用户自行处理。 |

实机结论严格限定于 OnePlus `PKR110`（Android 16）本次部署版本与 `com.mobileuse.probe/.HudFixtureActivity` 受控夹具路径。
