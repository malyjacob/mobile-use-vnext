# 统一 Go 前两层白名单结构化日志与双端导出实现及 0.87.0 实机验证记录

**范围声明：本次包含 Go 前两层（`device-mcp` 与 `device-service`）统一 JSONL 白名单结构化日志、四级关联主键、关键路口补齐、全仓 AST 防漂移守卫、有界轮转落盘、常驻 `POST /maintenance/logs/export` + 主机一键拉取脚本、Android 控制 App「运行详情 · 导出日志」最小配合、8 份正式文档同步、全量测试、独立审查与文档审计、跨平台双清单构建与核验、OnePlus `PKR110` 同签名覆盖安装、Windows 独立 HTTP MCP 探针，以及电脑端与手机端双通道导出实机闭环。**

## 对应提交与版本

- 实现提交：`a42fb7c94086a9cacf794eecdc205df11f632aef`
- 基线提交：`e90e7bb9144149b0665dcbcda61eca479c95193c`（分支 `master`）
- 版本源：`release_version=0.87.0`、`contract_version=62`、`android_version_code=92`
- 提案归档：[unified-go-whitelisted-logging-and-export.md](../proposals/implemented/unified-go-whitelisted-logging-and-export.md)

## 环境与设备

- 主机：Windows PowerShell 7；Go `1.27.1`（`GOEXPERIMENT=jsonv2`，交叉目标 `linux/arm64`、`CGO_ENABLED=0`）；OpenJDK 17；Node / pnpm
- 手机：OnePlus `PKR110`，Android 16 / API 36，非 root，序列号 `3B1F4SE75CY4B0NW`
- 实机测试期间临时端口转发：`3B1F4SE75CY4B0NW tcp:18881 tcp:18880`、`3B1F4SE75CY4B0NW tcp:18883 tcp:18882`（验证完成后已清除）
- 测试认证密钥仅从 Windows 用户级环境变量 `MOBILE_USE_TEST_TOKEN_ONEPLUS` 读取并经内存环境变量或标准输入传递，未回显或写入命令行参数、仓库、日志与本记录。

## 提案审阅、实现审查与文档审计

- **独立只读提案审阅**：发现并收敛 3 项 Blocker、5 项 Major 与 2 项 Minor（含 `sendMu` 无竞态关闭、`work.Ctx` 仅复制值不继承取消、流式 `Lstat`/`Open`/`SameFile` 防 symlink TOCTOU、`http.delivery.rejected` 移出 `tryReserve`、双端 `manifest.json` 规范与 `suppressNextAutoStartForExport` 守卫），复检收敛后呈交用户确认。
- **独立只读实现审查**（`Gemini Helium`）：两阶段复查均 **`CLEAN`**；采纳并落地 4 项细节加固（`RotatingFile.openActive` `Lstat`/`SameFile`/`IsRegular` + `f.Chmod(0o600)`、`MainActivity.java` 增补 `catch (RuntimeException)` 重置单飞与防自启标志、`httpapi` 流式导出中途终止记 `WARN`、`scripts/log-export` 空 `ReleaseVersion`/ZIP mode 校验与 `export-logs.ps1` `$LASTEXITCODE` 守卫），同时移除仓库根目录误残留的临时编译产物 `device-mcp`。
- **独立只读文档审计**（按 `AGENTS.md` #15）：覆盖本次涉及的全部 8 份正式文档（`docs/architecture.md`、`docs/benchmark.md`、`docs/control-protocol.md`、`docs/interface.md`、`docs/mcp.md`、`docs/phone-operations.md`、`docs/release.md`、`docs/runbook.md`）；修正 4 处表述精度问题（`architecture.md:51` 补 `treetext`、`runbook.md:138` "验签" 改 "SHA-256 与 manifest.json 完整性校验"、`runbook.md:135` "整包解压" 改 "日志正文解压合计"、`mcp.md:24` `-log-file` 阐明）后复检 **`AUDIT CLEAN`**。

## 全量测试与构建（主代理于提交 `a42fb7c` 前集中执行）

| 命令 | 真实结果 |
| --- | --- |
| `./scripts/generate-version.ps1 -Check` | `version source consistent: release=0.87.0 contract=62 android_version_code=92` |
| `GOEXPERIMENT=jsonv2 go vet ./...` | 通过 |
| `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | 通过 |
| `./scripts/test-nonengine.ps1` | 20 个非引擎 Go 包全部 `ok`（含 `internal/eventlog` 全仓 AST 白名单守卫 `TestRepoWhitelistClean`、`internal/client`、`internal/mcp`、`internal/httpapi`、`internal/android`、`scripts/log-export`、`scripts/mcp-probe`、`cmd/*`） |
| `./scripts/test-engine.ps1` | `1,152` 个顶层用例、`16` 个互斥分组全部 `ok`，墙钟 `140.1s` |
| `./android-control/test.ps1` | 36 项纯 Java JVM 单测（含 `SelfDeployPolicyTest`、`LogBundleExporterTest`）、`AndroidNodeAdapterTest PASS`、`tsc --noEmit`、Vitest `2 files / 91 tests passed` |

## 双端发布产物、清单核验与交付区分（`AGENTS.md` #19）

从干净实现提交 `a42fb7c94086a9cacf794eecdc205df11f632aef` 执行：

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

- **清单核验**：
  - `build/release/manifest.json`：`PASS`，`source_commit=a42fb7c94086a9cacf794eecdc205df11f632aef`，`source_dirty=false`，`maintenance_evidence=false`，`release_version=0.87.0`，`contract_version=62`，Android `versionName=0.87.0` / `versionCode=92`，签名证书 SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`，工具目录 `14 / 2140e7288f672014113109a682f103ee62e01042a70fd21b317d053d1dfe160b`。
  - `build/host-tools-manifest.json`：`PASS`，`source_dirty=false`，与手机清单 `source_commit`、发行号、契约号与工具目录指纹完全一致。

| 产物 | 字节数 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | `24,513,928` | `cf91cb54a43492e2301baea46fc4ac6ad92422560e56874e6defc4fa19391732` |
| `build/mcp-probe.exe` | `10,407,424` | `275706f58b16e0eb84dd182fcdd62a2b8d1d00d38c50edae943b924d4fb2e17f` |

- **主机磁盘替换**：`build/mcp-probe.exe` 与 `build/host-tools-manifest.json` 已以同源码提交 `a42fb7c` 替换并通过 `-VerifyOnly`。
- **手机单 APK 同签名覆盖安装**：
  - `adb -s 3B1F4SE75CY4B0NW install -r build/release/control.apk` 成功；`com.mobileuse.vnext` 升至 `versionName=0.87.0` / `versionCode=92`，`firstInstallTime=2026-12-03 08:13:48` 安装前后保持不变（App 私有数据与配对密钥完整保留）。
  - `GET http://127.0.0.1:18881/health` 返回 `{"status":"ok","contract_version":"62","service_instance_id":"4b3c56d1-b409-48cc-aca1-9225922ef7da","release_version":"0.87.0"}`。
- **独立进程验证（手机 HTTP MCP）**：将含接入密钥的临时配置写于仓库外系统临时目录并在完成后删除，运行：

```powershell
./build/mcp-probe.exe -transport http-remote -config <仓库外临时配置> -result-mode text `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -timeout 240
```

  输出 **`RESULT PASS`**（退出码 `0`）：认证 401、Origin 403/200、14 工具目录与双清单指纹一致、`2026-07-28` / `2025-11-25` / `2025-06-18` 三版本协议、以及虚拟屏 `start → observe → snap → wait_for → shell → inspect → act → end → cancel` 完整闭环全部通过。
- **依赖方切换**：本次未修改外部 Agent 宿主 MCP 配置或触发重连，按 `AGENTS.md` #19 由用户自行处理。

## 变更行为实机闭环（双端日志落盘、串联与 ZIP 导出）

### 1. 电脑端一键拉取（`scripts/export-logs.ps1` → `POST /maintenance/logs/export`）

在 OnePlus `PKR110` 跑完上述 `mcp-probe` 完整业务闭环后，执行主机拉取脚本输出到仓库外临时 `.zip`：

```powershell
./scripts/export-logs.ps1 -Device 3B1F4SE75CY4B0NW -Port 18881 -OutPath <仓库外临时路径>.zip
```

- **结果**：`PASS`（`scripts/log-export` 自动校验 `/health`、`manifest.json`、防路径穿越/未知条目与各成员 SHA-256 全部通过）。
- **包内结构与内容统计**：
  - `manifest.json`：`logs_export_version=1`、`source="service_http"`、`release_version="0.87.0"`、`contract_version="62"`、`live_snapshot=true`、`service_instance_id="4b3c56d1-b409-48cc-aca1-9225922ef7da"`、`service_dropped=0`、`skipped=[]`。
  - `logs/service.log`：`49,909 B`，`169` 行合法单行 JSONL，`seq` 从 `1` 至 `169` 严格递增，覆盖 `41` 种事件（含 `service.start`、`http.request`、`session.start`/`activated`/`end`、`op.finished`、`android.capture.done`/`probe_display`/`screenshot`/`input.done`/`shizuku.call_failed`、`observation.*` 等）。
  - `logs/mcp.log`：`10,524 B`，`34` 行合法单行 JSONL，`seq` 从 `1` 至 `34` 严格递增，覆盖 `6` 种事件（`mcp.start`、`mcp.http.rejected`、`mcp.session.created`/`closed`、`mcp.tool`、`mcp.tool.cancelled`）。
- **跨进程关联实测**：抽检取消调用样本 `request_id=R4db6c54461cc`，在 `logs/mcp.log` 命中 `mcp.tool`（`tool=observe`, `operation_id=P5916_15`）与 `mcp.tool.cancelled`，并在 `logs/service.log` 同时串联到原调用与取消自动补发的 `end` 调用（双条 `op.finished` 与 `http.request` 共享同一 `request_id`）；核查无树/正文/命令/截图/令牌泄露。
- 核验完毕后已删除仓库外临时 ZIP 与临时探针配置。

### 2. 手机端一键导出（控制 App「运行详情 → 导出日志」，用户协助实机操作）

由用户在 OnePlus `PKR110` 控制 App 上连续完成在线与关闭后台两次手动导出并保存至 `/sdcard/Download/`，主代理经 `adb pull` 至仓库外临时目录核验两份 ZIP 后清理临时副本：

1. **后台运行态导出**（`mobile-use-logs-20261223T140614Z.zip`，`7,172 B`）：
   - `manifest.json`：`logs_export_version=1`、`source="control_app"`、`release_version="0.87.0"`、`contract_version="62"`、`live_snapshot=true`、`service_instance_id="4b3c56d1-b409-48cc-aca1-9225922ef7da"`、`skipped=[]`。
   - `logs/service.log`：`50,151 B`，`170` 行 JSONL，`seq=1..170` 严格递增（`42` 种事件）；`logs/mcp.log`：`10,524 B`，`34` 行 JSONL，`seq=1..34` 严格递增（`6` 种事件）；全成员字节数与 SHA-256 100% 匹配。
2. **「关闭后台」态导出**（`mobile-use-logs-20261223T140645Z.zip`，`7,370 B`）：
   - 用户先点击「关闭后台」，再进「运行详情」点击「导出日志」并从系统文档选择器返回：确认导出成功、无崩溃且**未意外重新拉起后台服务**（随后用户手动恢复后台）。
   - `manifest.json`：`logs_export_version=1`、`source="control_app"`、`release_version="0.87.0"`、`contract_version="62"`、`live_snapshot=false`（按规范省略 `service_instance_id`）、`skipped=[]`。
   - `logs/service.log`：`51,601 B`，`176` 行 JSONL，`seq=1..176` 严格递增（`46` 种事件，含优雅退出排空事件）；`logs/mcp.log`：`10,738 B`，`35` 行 JSONL，`seq=1..35` 严格递增（`6` 种事件，含优雅退出落盘）；全成员字节数与 SHA-256 100% 匹配。

## 已实现 / 已单测 / 已实测 与 证据边界

| 项 | 状态与说明 |
| --- | --- |
| `internal/eventlog` 统一 JSONL、保留头防覆盖、`sendMu` 无竞态关闭、单写协程严格递增 `seq`、全仓 AST 白名单零漂移守卫 | **已实现 / 已单测 / 已实测**（`internal/eventlog` 含 `TestRepoWhitelistClean` 全绿 + OnePlus 实机 `service.log` / `mcp.log` 逐行验证） |
| 四级关联主键（`request_id`/`operation_id`/`origin`/`observation_id`）、`work.Ctx` 值拷贝取消隔离与 6 大域主干路口埋点 | **已实现 / 已单测 / 已实测**（`client`/`mcp`/`httpapi`/`engine`/`android` 全量单测 + OnePlus 实机跨进程含取消 `P_end` 串联核验） |
| 电脑端 `POST /maintenance/logs/export` + `scripts/export-logs.ps1` + `scripts/log-export` 完整性核验 | **已实现 / 已单测 / 已实测**（Go 单测 + OnePlus 实机拉取与校验通过） |
| 手机端控制 App「运行详情 · 导出日志」（`LogBundleExporter` + `ACTION_CREATE_DOCUMENT` + `suppressNextAutoStartForExport`） | **已实现 / 已单测 / 已实测**（JVM + Vitest 单测 + OnePlus 实机在线态与关闭后台态两次导出并核验 ZIP 内容与 SHA-256） |
| 磁盘满/超 `2 MiB`/`1 MiB` 多文件滚动（`.1`/`.2`）、`10 MiB` 整包截断、`eventlog.dropped` 满队丢弃与 5s 写失败退避 | **已实现 / 已单测，未单独实机**：由 `internal/eventlog` 轮转、压力与故障注入单测覆盖 |
| `POST /maintenance/logs/export` `409 logs_export_busy` / `409 logs_version_mismatch` / `409 logs_unavailable` / 关停中止与手机端空目录 Toast 分支 | **已实现 / 已单测，未单独实机**：由 `internal/httpapi`、`LogBundleExporterTest` 与 `App.test.tsx` 覆盖 |
| 外部 Agent 宿主配置与重连 | 未执行，按 `AGENTS.md` #19 由用户自行处理 |

实机结论严格限定于 OnePlus `PKR110`（Android 16，非 root）本次部署版本与实测路径。
