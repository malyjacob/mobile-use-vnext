# 滚动起点锚定轨迹 `0.83.1` 补丁发布、基准与加固实机矩阵验证记录

**范围声明：本次包含完整双端发布构建与清单核验、OnePlus 实机同签名覆盖安装、Windows 独立 HTTP MCP 探针验收、24 例加固探针 App 物理矩阵及 Go 性能基准。**

本记录承接 [scroll-trajectory-post-review-fixes-and-docs-sync.md](scroll-trajectory-post-review-fixes-and-docs-sync.md)（引擎缺陷修复、单测补齐与正式文档同步，实现提交 `8a6f9c8`），完成该记录 §6 原暂缓的第 3 项：探针驱动断言加固、性能基准采集、`0.83.1`（契约 `59`、versionCode `88`）双端构建核验与 OnePlus 实机闭环。

## 对应提交与版本

- 引擎缺陷修复、单测与正式文档同步：`8a6f9c8`
- `0.83.1` 版本同步、探针驱动加固与 APK/主机探针构建提交：`9fee6da`（双清单 `source_commit` 指向此干净提交）
- 探针驱动 `delta` 观察 `blocking_refs` 核验修正与本验证记录：本记录所在提交（未改动生产 Go/Java 代码、版本源或正式文档）
- 版本源：`release_version=0.83.1`、`contract_version=59`、`android_version_code=88`、`source_commit=8a6f9c8`

## 环境与设备

- 主机：Windows PowerShell、AMD Ryzen 7 5700X 8-Core Processor、Go `1.27.1`（`GOEXPERIMENT=jsonv2`）、JDK 17、Android SDK / build-tools 36、pnpm 11
- 手机：OnePlus `PKR110`，Android 16 / API 36，arm64，非 root，序列号 `3B1F4SE75CY4B0NW`
- 端口转发：复用并核对 `3B1F4SE75CY4B0NW tcp:18881 tcp:18880`、`3B1F4SE75CY4B0NW tcp:18883 tcp:18882`
- 虚拟屏显示：`1264 × 2780 @ 560dpi`
- 认证密钥仅从 Windows 用户级 `MOBILE_USE_TEST_TOKEN_ONEPLUS` 读取，未回显或写入命令行参数、仓库、日志与本记录

## 门禁与 Go 性能基准

1. **版本一致性与独立只读文档审计**
   - `./scripts/generate-version.ps1 -Check`：`version source consistent: release=0.83.1 contract=59 android_version_code=88`
   - 独立只读文档审计子代理按 `AGENTS.md` 第 15 条全量复核全部 12 份 `docs/*.md`（含 6 份 `0.83.1` 版本同步文档）、`release/versions.json`、生成常量与 `scripts/toolcatalog`，结论 **`AUDIT CLEAN`**（零旧版本残留、零过程性措辞、129 处相对/锚点链接全过）。
   - `8a6f9c8` 已通过全量测试（`./scripts/test-nonengine.ps1` 19 包、`./scripts/test-engine.ps1` 1,116 顶层用例 / 16 组、`linux/arm64` 交叉编译与 `go vet`）；`9fee6da` 仅更新生成版本常量、文档与独立探针驱动。

2. **Go 滚动性能基准实测**

   命令：
   ```powershell
   $env:GOEXPERIMENT='jsonv2'
   go test ./internal/engine -run '^$' -bench '^(BenchmarkScrollTrajectory|BenchmarkScrollRiskReselect|BenchmarkActRevalidationB05|BenchmarkRefIntentAxes)$' -benchmem -count=1
   ```

   实测结果（`windows/amd64`，AMD Ryzen 7 5700X，`go1.27.1`）：

   | 基准用例 | `ns/op` | `B/op` | `allocs/op` | 说明 |
   | --- | ---: | ---: | ---: | --- |
   | `BenchmarkScrollTrajectory/clean` | `2,092` | `1,944` | `22` | 干净列表快路径 |
   | `BenchmarkScrollTrajectory/feed_a` | `7,136` | `5,176` | `51` | 双屏信息流首屏同构 |
   | `BenchmarkScrollTrajectory/feed_b` | `9,268` | `6,256` | `56` | 双屏信息流次屏同构 |
   | `BenchmarkScrollTrajectory/dense` | `12,423` | `9,208` | `65` | 密排正交子列表 |
   | `BenchmarkScrollTrajectory/grid` | `980,021` | `511,577` | `187` | 128×128 满网格边线 |
   | `BenchmarkScrollTrajectory/overflow` | `113,877` | `120,016` | `196` | 超 128 边线确定性采样 |
   | `BenchmarkScrollTrajectory/branches` | `40,527` | `39,424` | `195` | 8 路短分支坐标全败 |
   | `BenchmarkScrollRiskReselect/distinct_false` | `59,132` | `28,480` | `34` | 96 块同签名 L3 重选 |
   | `BenchmarkScrollRiskReselect/distinct_true` | `57,120` | `28,488` | `35` | 96 块异签名 L3 重选 |
   | `BenchmarkRefIntentAxes` | `214,901` | `291,083` | `379` | 显式 ref 滚动规划 |
   | `BenchmarkActRevalidationB05/scroll_replan_large_tree` | `14,828,274` | `6,347,988` | `20,485` | 20,000 节点大树重规划 |

   说明：同次命令顺带触发了非滚动子基准 `BenchmarkActRevalidationB05/ancestor_mismatch_depth1_20k`，该既有非滚动用例报 `state = 2, want none`（与本变更无关）；上表全部 11 项滚动基准正常完成。本次未在旧基线提交 `5b13876` 上重跑历史对照组。

## 双端发布产物与清单核验

从干净提交 `9fee6daf5563c8e0e40f96e168b746b349552771` 依次执行：

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
./scripts/build-probe.ps1 -Isolated
```

核验结论：
- `build/release/manifest.json`：`PASS`，`source_dirty=false`，`release=0.83.1`，`contract=59`，`version_code=88`，签名证书 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`，14 工具目录指纹 `5da88484175285a55abd28103cc144dd66b27bdd72e9607e7525166d23b58929`
- `build/host-tools-manifest.json`：`PASS`，`source_dirty=false`，与手机清单 `source_commit`、版本和工具目录指纹完全一致（Windows `build/mcp-probe.exe` 已在磁盘替换）

| 产物 | 字节数 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | `24,087,944` | `fb569ee95a307d5a1a31f1528002b2065f1120b60125ba92013604039af3c5f4` |
| `build/mcp-probe.exe` | `10,283,008` | `580c5a2fd0ec8c95c97e00504ae38de0817f5ac9563647d2c85414215729e1ad` |
| `android-control/build-probe/test-target/probe.apk` | `94,682` | `73234bbf93704888de291e3f67c0912e936d33ffb675a0979e4b2007daa73a57` |

## 实机覆盖安装与独立 HTTP MCP 验证

安装前核对设备无活动会话（`status.can_start=true`，`session.state=ended`）。依次覆盖安装隔离测试 APK 与正式控制 APK（不卸载、不清库）：

```powershell
adb -s 3B1F4SE75CY4B0NW install --no-incremental -r android-control/build-probe/test-target/probe.apk
adb -s 3B1F4SE75CY4B0NW install -r build/release/control.apk
```

安装与健康核验结果：
- `com.mobileuse.vnext` 升级为 `versionName=0.83.1`、`versionCode=88`，`firstInstallTime=2026-12-03 08:13:48` 保持不变，确认保留 App 私有数据与接入密钥；
- `/health` 返回 `{"status":"ok","contract_version":"59","release_version":"0.83.1"}`，认证 `POST /api/status {}` 返回 `can_start=true`；
- **独立进程验证**：以仓库外临时私有配置运行本次磁盘替换后的 `./build/mcp-probe.exe -transport http-remote -config <temp> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json`，输出 **`RESULT PASS`**（覆盖认证、Origin、14 工具目录与双清单指纹、三版本 MCP 协议 `2026-07-28`/`2025-11-25`/`2025-06-18`、旧会话 `DELETE 204` / 复用 `404`、虚拟屏 `start → app → observe → snap → wait_for → shell → timeline → inspect → act → end → cancel` 闭环），进程结束后立即删除临时配置，确认 `can_start=true`。
- **依赖方切换边界**：本次未操作宿主 Agent 的配置或重连，按仓库约定由用户处理。

## 探针 App 24 例加固物理矩阵

命令：`python -B android-control/test-target/scroll_trajectory_cases.py`（密钥经子进程瞬态环境变量传入并随即清除；首轮运行暴露驱动自身将 `409` 新交付 `delta` 观察按 `full` 树 `tree.root` 解析的缺陷，改为通过 `inspect(reference=fresh_obs.id, node=ref)` 核验 `blocking_refs` 归属后完整复跑通过）。

断言覆盖范围（全部严格校验通过）：
- 每例独立 `force-stop`、启动复位并校验初始零计数、`ready=1`/`idle=1`、前台包与显示归属，以及 `inspect(view=detailed)` 核验目标容器；
- 全部成功例校验 `outcome=executed`、`observation.status=complete`、`down=1`/`up=1`/`move≥1`/`cancel=0`、`drift≤1`、`click=0`/`mask=0`/`other=0`/`popup*` 全零、`dy0>0` 与警告 `refs` 归属原 `O`；
- `amount_960` / `amount_961` 覆盖全部 4 档（`step`/`half`/`page`/`full`），且对 `page`/`full` 严格校验 `travel=959/960`（零容差）、`edge=1`、`zero=1` 及成对差值精确等于 `1px`；
- 全部拒绝例校验全窗口（含独立弹窗 `dialogTrace`）零触摸、零滚动、零点击，静态 `422` 核对 `code`/`reason`/`scope`/`scope_ref`（`window_point` 确认省略 `scope_ref`），动态 `409` 核对 `phase=revalidate`/`kind=scroll`/`reason=trajectory_blocked`/`original_ref`/`recovery_attempted` 含 `transient_retry` 及新观察 `blocking_refs` 归属；
- 两个 HTTP MCP 子例校验结构化响应与 `status(P)` 操作回放的 `outcome`/`effect`/`warnings` 完全一致。

| 场景 | 档位 | outcome | 实测行程 / drift | 主位移 / 非目标位移 | 关键物理与协议读数 | effect |
| --- | --- | --- | ---: | ---: | --- | --- |
| `feed_a` | `page` | `executed` | `1098 / 0` | `1360 / 0` | `card=0`, `warnings=0`, `obs=complete` | `observed` |
| `feed_b` | `page` | `executed` | `1098 / 0` | `1360 / 0` | `card=0`, `warnings=0`, `obs=complete` | `observed` |
| `dense` | `page` | `executed` | `1098 / 0` | `1360 / 0` | `card=1`, `child_down=1`, `child_cancel=1`, `warnings=0` | `observed` |
| `dense_point` | `page` | `executed` | `1098 / 0` | `1360 / 0` | `card=1`, `child_down=1`, `child_cancel=1`, `warnings=0` | `observed` |
| `amount_960_step` | `step` | `executed` | `240 / 0` | `232 / 0` | `card=1`, `edge=0`, `zero=0`, `child_cancel=1` | `observed` |
| `amount_960_half` | `half` | `executed` | `480 / 0` | `529 / 0` | `card=1`, `edge=0`, `zero=0`, `child_cancel=1` | `observed` |
| `amount_960_page` | `page` | `executed` | `959 / 0` | `1267 / 0` | `card=1`, `edge=1`, `zero=1`, `move=48` | `observed` |
| `amount_960_full` | `full` | `executed` | `959 / 0` | `1360 / 0` | `card=1`, `edge=1`, `zero=1`, `move=35` | `observed` |
| `amount_961_step` | `step` | `executed` | `240 / 0` | `228 / 0` | `card=1`, `edge=0`, `zero=0`, `child_cancel=1` | `observed` |
| `amount_961_half` | `half` | `executed` | `480 / 0` | `538 / 0` | `card=1`, `edge=0`, `zero=0`, `child_cancel=1` | `observed` |
| `amount_961_page` | `page` | `executed` | `960 / 0` | `1277 / 0` | `card=1`, `edge=1`, `zero=1`（较 960 精确 +1px） | `observed` |
| `amount_961_full` | `full` | `executed` | `960 / 0` | `1360 / 0` | `card=1`, `edge=1`, `zero=1`（较 960 精确 +1px） | `observed` |
| `wheel` | `page` | `executed` | `48 / 0` | `19 / 0` | `start_in_view=1`, `end_in_view=0`, `onscreen=1` | `unknown` |
| `wheel_edge` | `page` | `not_executed` | `0 / 0` | `0 / 0` | `422 no_safe_trajectory / insufficient_travel / scope=target(ref)` | `—` |
| `nested` | `page` | `executed` | `1098 / 0` | `1360 / 0` | `barrier=0`, `cross=1`, `other=0`, `warnings=0` | `observed` |
| `unknown` | `page` | `executed` | `1098 / 0` | `1360 / 0` | `card=1`, `child_cancel=1`, `warnings=1 [overlapped_trajectory]`（原 O `risk_ref`） | `observed` |
| `risk_swap` | `page` | `not_executed` | `0 / 0` | `0 / 0` | `409 target_changed / trajectory_blocked`, `rev=1`, `transient_retry`, 新 O `blocking_refs` 经 `inspect` 核验 | `—` |
| `reselect` | `page` | `executed` | `1098 / 0` | `1360 / 0` | `rev=1`, `barrier=0`, `mask=0`, `warnings=0` | `observed` |
| `new_cover` | `page` | `not_executed` | `0 / 0` | `0 / 0` | `409 target_changed / trajectory_blocked`, `rev=1`, `transient_retry`, 新 O `blocking_refs` 经 `inspect` 核验 | `—` |
| `drawer` | `page` | `not_executed` | `0 / 0` | `0 / 0` | `422 no_safe_trajectory / trajectory_blocked / scope=target(ref)` | `—` |
| `window_point` | `page` | `not_executed` | `0 / 0` | `0 / 0` | `422 no_safe_trajectory / trajectory_blocked / scope=point`（省略 `scope_ref`）, `popup*=0` | `—` |
| `window_pass` | `page` | `executed` | `1098 / 0` | `1360 / 0` | `cross=1`, `popup*=0`, `warnings=0` | `observed` |
| `mcp_dense_point` | `page` | `executed` | `1098 / 0` | `1360 / 0` | `card=1`, `child_cancel=1`, `warnings=0`, `status(P)` 一致 | `observed` |
| `mcp_unknown` | `page` | `executed` | `1098 / 0` | `1360 / 0` | `card=1`, `warnings=1 [overlapped_trajectory]`, `status(P)` 一致 | `observed` |

矩阵执行结束后确认会话已释放（`post_matrix_can_start=True`，`session_state=ended`）。

## 覆盖范围与未覆盖项

- **已实测**：OnePlus `PKR110` 虚拟屏上的 `0.83.1` 正式控制 APK（同签名覆盖、保留私有数据）、独立 Windows `mcp-probe.exe`（`RESULT PASS`）及 `com.mobileuse.probe` 全量 24 例加固物理/MCP 矩阵。
- **未实测 / 未执行**：
  - 实机矩阵聚焦 `down` 方向（`amount_960/961` 覆盖四档，其余 `page`）；`up`/`left`/`right` 四方向对称与穷举属性由 `TestScrollTrajectoryFourDirectionsProperty` 单测覆盖，未做实机验证；
  - 探针场景全部在隔离测试 App `com.mobileuse.probe` 中完成，未外推至第三方应用、其他 ROM 或自定义手势分发；
  - 性能基准记录了 `0.83.1` 当前实测值，未在历史提交 `5b13876` 上重跑基线对照；
  - 未执行 `git push`、未创建远端标签或更新 GitHub Release（等待用户按需指令）；依赖方 Agent 宿主配置与重连由用户自行处理。
