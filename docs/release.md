# 发布与回退

本文面向项目维护者与构建发布人员，说明单一版本源、正式签名 APK 与 Windows 探针的清单核验、受控部署顺序以及降级回退边界。

> 终端用户直接安装发行版请查看 **[零基础安装与接入教程](quickstart.md)**；日常启停与独立探针命令见 **[运行手册](runbook.md)**。

---

## 1. 发布单位

### 手机端交付（`build/release/`）

包含正式签名 `control.apk`（包名 `com.mobileuse.vnext`）与 `manifest.json`。APK 封装控制界面、Shizuku UserService、虚拟屏显示服务及四项受清单指纹保护的载荷（Go 二进制以 `linux/arm64`、`CGO_ENABLED=0` 构建，安装后由控制 App 解压与监督）：

| APK 内嵌路径 | 组件说明 |
| --- | --- |
| `lib/arm64-v8a/libdevice_service.so` | Go 设备服务主程序 |
| `lib/arm64-v8a/libdevice_mcp.so` | 手机端 Streamable HTTP MCP 适配器 |
| `assets/shizuku/u2.jar` | 固定 uiautomator 服务端制品 |
| `assets/shizuku/applist.dex` | 固定应用名称清单读取制品 |

### Windows 端交付（`build/`）

使用同一源码提交构建 `build/mcp-probe.exe` 及 `build/host-tools-manifest.json`，用于通过手机端双端口转发独立验收线上 HTTP 服务与 MCP 目录。连接说明见 [Agent 接入指南](integration.md)。

---

## 2. 单一版本源

[release/versions.json](../release/versions.json) 是全部版本号的唯一手动修改源：

| 字段 | 当前值 | 说明 |
| --- | --- | --- |
| `release_version` | `0.112.0` | 产物发行标识 |
| `contract_version` | `81` | 普通 `/api/*` 与 `/v1/control/sync` 共同契约（须精确匹配；独立 STOP 不校验此值） |
| `android_version_code` | `118` | Android APK 整数递增版本号 |
| `source_commit` | `586d9dc` | 版本冻结基线（发布清单 `source_commit` 记录实际构建时的完整 HEAD） |

- 使用 `./scripts/generate-version.ps1` 自动生成并同步 Go、Java、XML 常量与 `AndroidManifest.xml`；用 `-Check` 参数校验一致性（生成文件随源码提交）。
- 当新增或变更 `/api/*` 请求/响应字段、严格 JSON 接入规则或控制同步契约时，**必须递增 `contract_version`**，并同步递增 `release_version` 与 `android_version_code`。
- `GOEXPERIMENT=jsonv2` 下运行 `go run ./scripts/toolcatalog`，14 个工具的目录指纹（SHA-256）为 `04b901ff230f93b29c574ae0e6b575ef284803d00cfe1ec6e87cfb9bc4ca0026`。目录指纹随工具描述或 Schema 变化，独立于共同契约号。Server Instructions 与只读注解须单独核对。
- 契约 `81` 的 `recovery` 统一为 `{action[, call][, message]}` 结构（`result v4` 对应规范行 `recovery <action> [<tool>(<arguments JSON>)] ["<message>"]`），[status](interface.md#4-post-apistatus) 支持可选 `wait_ms`（`0–5000`，仅无引用自身与 `P` 引用允许正值），`409 contract_mismatch` 返回 `recovery.action="user"`。服务端、App、Go 客户端、手机 HTTP MCP 与 Windows 独立探针须同步升级。
- 契约号 `80` 的沿革：[diagnose](interface.md#post-apidiagnose) 接受 `detail`，区分会话汇总与原记录，使用 `timeline v2`。客户端、手机 HTTP MCP 与 Windows 独立探针须同步升级。
- 契约号 `80` 的 [act](interface.md#6-post-apiact) `text` 分支使用单一可选字段 `submit`（省略只写；`"enter_key"` 或 `^n[1-9][0-9]*$`），拒绝已废除的 `auto_submit` 与 `submit_ref`（`422 invalid_request`）；控件拒写（`accepted=false`）零轮询返回 `409 text_result_uncertain`（`stage=write`、`reason=write_rejected`）并按 `ActTextWrite` 档判稳交付新 `ready O`；`accepted=true` 时的读回不符/不可用降级为运行期 `warnings` 后继续进入提交阶段，废除 `stage=verify` 的 `409 text_submit_not_executed`；`warnings` 最多 6 条（含一条 `action_completion_unknown`），支持 `text_enter_newline`（`stage=submit`、`reason=newline_inserted`）及配套 `result v4` JIT `note`。控制同步的 `work.auto_submit`/`work.submit_target` 线格式保持不变。
- 契约号 77 的沿革：[act](interface.md#6-post-apiact) 使用根字段 `kind` 选择动作；`scroll` 统一使用 `target`（拒绝旧键 `container`）。`409 target_changed` 的 `error.details` 跨全部 7 种空间动作统一为 `{reason[, blocking_refs][, candidates]}`（移除 `phase`/`kind`/`original_ref`/`changed_ref`/`recovery_attempted`，失败恢复步骤逐条记录至 `act.auto_recovery` 事件日志），`error.details.candidates` 瘦身为 `{ref, relation, executable[, tap_confidence]}`（移除 `role`/`actions`/`bounds`）。引用点击和长按支持 `assume_action`，依赖假定派发时附 `action_assumed` 警告。契约 73 的 `operation` 对象和顶层 `type` 均不接受。普通 API 的契约头不匹配返回 `409 contract_mismatch`。服务、App、HTTP 与 Go 客户端和探针使用同一契约。使用者重连 MCP 宿主并刷新工具列表、Server Instructions 和本地 Skill 副本。
- 契约号 72 的沿革：为 14 个公开工具接入时返回的 `invalid_request` 提供 [受控原因、字段路径和修正提示](interface.md#工具参数诊断)。`notify` 接受必填 `title` 与 `message`（移除旧键 `text`）并返回 `notification.state="queued"`，控制同步 `messages[]` 为 `{id, seq, title, message, created_at}`（允许 `title` 为空串以承接版本 1 迁移记录），同时保留 `text_readback_mismatch` 的 `suspected_decorated_prefix` 原因与[安装预留](control-protocol.md#安装预留)。
- MCP 文本格式版本 `result v4`、`tree v8`、`inspect v5`、`shell v2` 为各自独立的协议标识。[公开差分](interface.md#tree-与-delta)使用 `updates` 与 `children`。切换协议后清除旧基线并重新取得 full。

八种 `act` 认领后返回 `uncertain` 时均尝试交付新的可操作 O。首响已交付有效新 O（或重放确认活动原会话已有同代/更新有效 O）时，`recovery` 返回 `check` 提示消息；无新 O 且会话活动、无实时阻塞时，返回 `check` 与 `observe({"reference":"<P>"})` 调用。重复 P 或终态查询不重采。`action_completion_unknown` 提示原输入可能迟到生效，即使 `quality.state=stable` 也不能据此重复操作。判稳预算耗尽仍可交付合法帧，详见[动作契约](interface.md#6-post-apiact)。

---

## 3. 构建与清单核验

在**干净已提交**的 Git 工作树中执行构建与清单校验：

```powershell
# 1. 构建并核验手机发布包
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json

# 2. 构建并核验 Windows 独立探针
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

### 构建环境与签名依赖

- **工具链**：Go `1.27` 系列（`GOEXPERIMENT=jsonv2`）、JDK `17`、Android SDK 平台 `37.0`、build-tools `36.0.0`、Node `24`、pnpm `11`。
- **签名要求**：`android-control/build.ps1` 使用锁文件构建 `assets/ui/`、编译 Java、打包对齐并签名；正式 PKCS12 密钥库存放于仓库外私有位置（证书指纹须匹配 [release/release-signing.json](../release/release-signing.json)），可通过环境变量 `MOBILE_USE_RELEASE_KEYSTORE`、`MOBILE_USE_RELEASE_KEY_ALIAS`、`MOBILE_USE_RELEASE_KEYSTORE_PASS` 传入。

### 清单内容与门禁约束

- **手机清单（`mobile-use-vnext-release` v1）**：记录共同版本、完整源码提交与脏状态、Go/SDK 信息、包名/签名指纹、工具目录指纹及 `control.apk` 的 SHA-256 与字节数；`mcp` 字段固定包含 `sdk`、`protocol`（`2026-07-28`）与有序 `supported_protocols`（`2026-07-28`、`2025-11-25`、`2025-06-18`）。核验同时验证 APK 签名、对齐、载荷及内嵌 `assets/self-deploy/manifest.json`，并强制比对 `mcp` 的 SDK、协议与支持版本顺序。
- **主机清单（`mobile-use-vnext-host-tools` v1）**。记录 `windows/amd64` 下的 `mcp-probe.exe` 大小与 SHA-256。构建后另行运行 `-VerifyOnly`，检查工作树和清单的 `source_dirty`，并核对两端的 `source_commit`、`release_version`、`contract_version` 与工具目录指纹。`-VerifyOnly` 与 `-AllowDirtySource` 互斥。
- **工具目录与隔离边界**：14 个工具目录指纹覆盖注册顺序、名称、描述与入参 Schema；探针还会线上核对 `tools/list`、`server/discover` 说明与三版本支持列表，并验证 `2025-11-25`/`2025-06-18` 有会话 HTTP 流程（会话 ID、版本头、`status` 调用、`DELETE -> 204`、复用 `404`）。私有配置、令牌、账本、消息、日志与观察内容均在清单之外。
- **测试入口**：`./android-control/test.ps1`（JVM + TypeScript + Vitest，`-SkipWeb` 仅跑 JVM）、`./scripts/test-nonengine.ps1` 与 `./scripts/test-engine.ps1`。引擎测试按 `Test` 后的固定名称前缀分组，默认并行启动所有组，单组默认超时 5 分钟。可用 `-TimeoutMinutes` 调整超时，`-ThrottleLimit` 下调并发，`-TimingReportPath` 导出顶层用例耗时 CSV。

---

## 4. 受控部署顺序

```mermaid
flowchart LR
    S1["1. 构建并核验双清单"] --> S2["2. 结束旧会话（end / App 停止）"]
    S2 --> S3["3. adb install -r 覆盖安装 APK"]
    S3 --> S4["4. 启动 App 检查状态与 /health + status"]
    S4 --> S5["5. 运行 mcp-probe.exe 独立闭环验收"]
```

1. **准备产物**：完成手机与 Windows 探针构建及清单核验。
2. **结束活动会话**：暂停新会话，对当前活动会话执行 `end` 或在控制 App 点「停止操作」（旧逻辑交接最多 5 秒，保留原会话收尾事实）。若 `end` 返回 `end_refused_borrowed`，先 `handoff` 借入任务后以新 `P` 重调 `end`，或以新 `P` 传 `allow_borrowed=true`（放行收尾允许异步清理移除仍在私屏、通过清理校验的借入任务），确认会话结束后继续覆盖安装。
3. **同签名覆盖安装**：执行 `adb install -r build/release/control.apk`（多设备加 `-s <序列号>`）或在手机端覆盖安装。**若安装失败，保留现场排查，禁止通过卸载、清除 App 数据或删除账本来绕过签名、版本或配对问题。**
4. **启动与基础核验**。打开控制 App，确认 Shizuku 授权、控制通知与显示模式，在「关于」核对发行号、构建号和契约号，在「运行详情」查看服务状态，然后核验 `/health` 与 `status`（`can_start=true`）。
5. **独立探针与宿主重连**：确认磁盘 `build/mcp-probe.exe` 过检后，建立双端口转发运行独立探针及最小实机闭环（命令见 [运行手册 §6](runbook.md#6-windows-独立探针)）。局部截图使用[虚拟屏专项探针](runbook.md#61-局部截图验收)，合成测试 App 单独构建安装，不进入发行包。分别记录磁盘替换、独立探针结果与宿主切换状态（依赖方 Agent 的配置与重连由使用者自行处理）。

---

## 5. 失败与回退

- **覆盖保留边界**：同签名覆盖安装完整保留 App 私有配置、配对、恢复账本 v5、消息与本机已读状态；服务重启后未确认消息继续按原 ID 投递，旧归属由恢复屏障处理。主屏共享授权在 App 重建后须重新由用户确认。
- **回退约束**：回退必须使用经过核验且与设备安装签名、Android `versionCode` 策略及现存账本兼容的 APK（若系统策略拒绝降级，使用满足 `android_version_code` 约束的前滚发行版）。账本写版本为 `5`，保留既有退休记录与未确认事实；回退后须重新核对共同契约与准入状态，再用新 `P` 启动会话。

---

## 6. GitHub 正式版与 App 内更新

在 [GitHub Releases](https://github.com/malyjacob/mobile-use-vnext/releases) 发布供控制 App 检查的正式版时，使用 `v<release_version>` 标签，在同一 Release 下各上传一份已核验的 `control.apk` 和 `manifest.json`。两份附件须来自同一次普通发行构建，`source_dirty` 和 `maintenance_evidence` 均为 `false`。清单的 `source_commit` 指向实际构建提交，不能用标签指向的其他提交替换。

正文首个有效段落写用户可见的变化。App 跳过开头的标题、图片和代码块，将首段转成纯文本，超过 150 个 Unicode 码点时截断并加省略号。完整说明链接指向该版本。契约变化提示来自清单中的 `contract_version`，不依赖正文措辞。

控制 App 从固定仓库的 `releases/latest` 读取正式版本，不接受草稿或预发布。检查时按附件 ID 获取小清单，核对标签、版本名、包名、构建目标、签名指纹及附件大小。以整数 `android.version_code` 比较，仅允许升级到更高版本码。发布资料不完整、网络失败或限流时不能据此判断当前已是最新版。

用户选择下载后，App 按同一发布记录的附件 ID 拉取 APK，核对字节数、SHA-256、包名、版本名和版本码。下载包与当前安装的单一签名证书、外部清单的证书指纹都须匹配[固定证书指纹](../release/release-signing.json)。包内清单的发行号、版本码、契约号、ABI、普通构建标志、构建提交和工具目录须与外部清单一致。安装前重新校验。校验失败不提交安装，禁止卸载或清库绕过。

Release 元数据上限为 512 KiB，外部和包内清单各 64 KiB，APK 为 128 MiB。元数据来自 `api.github.com`。附件仅接受 HTTPS 443，最多跟随 3 次跳转，主机限 `api.github.com`、`release-assets.githubusercontent.com` 和 `objects.githubusercontent.com`。检查预算 25 秒，单次下载含等候网络最多 30 分钟。用户操作见[关于与更新](phone-operations.md#关于与更新)。
