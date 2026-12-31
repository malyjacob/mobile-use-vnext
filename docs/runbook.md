# 运行手册

本手册面向**运维人员与开发/验证环境使用者**，覆盖正式单 APK 的安装、启停切换、健康检查、Windows 独立探针验收与常见故障排查。

> - **非编程用户入门**请先看 **[零基础安装与接入教程](quickstart.md)**；
> - **源码构建与版本回退**见 **[发布与回退](release.md)**；
> - **私有目录布局、后台保活与密钥轮换**见 **[手机侧运维](phone-operations.md)**；
> - **主机侧全虚拟屏 Agent E2E 基准**见 **[E2E 基准评测](benchmark.md)**。

---

排查只读冲突时，先区分 queue_full、queue_timeout 与交付容量不足。用同一 Agent 的 `diagnose({"detail":true})` 核对调度序号；前一项取位后、释放前出现另一项入队才说明真实重叠。详见[只读工作排队](interface.md#只读工作排队)。

## 1. 环境与端口

- **设备要求**：ARM64（`arm64-v8a`）、**Android 16（API 36）或更高版本**。
- **控制 App 包名**：`com.mobileuse.vnext`。
- **Shizuku 授权**：支持 Root 模式（UID 0）和 Shell 模式（UID 2000，通过无线调试/ADB 启动），控制 App 按实际授权身份向服务端发布执行能力，两种模式均支持虚拟屏与主屏共享。

| 服务组件 | 手机本机回环 | Windows ADB 转发示例 |
| --- | --- | --- |
| 设备服务（REST API & `/health`） | `http://127.0.0.1:18880` | `http://127.0.0.1:18881` |
| Streamable HTTP MCP 适配器 | `http://127.0.0.1:18882/mcp` | `http://127.0.0.1:18883/mcp` |

两个端口均仅绑定 `127.0.0.1` 回环。固定制品与 UID 分域路径见 [手机侧运维 §2](phone-operations.md#2-文件权限与容量)。

---

## 2. 安装与首次启动

1. 按 [发布与回退](release.md) 核验清单和 APK 签名。升级前先结束旧活动会话，再执行 `adb install -r build/release/control.apk` 或在手机上同签名覆盖安装。
2. 先确保 **Shizuku** 正在运行，再打开桌面上的 **「Mobile Use 控制」** 授予 Shizuku 权限，并按页面提示开启常驻停止通知（需要切出页面操作时同时授予悬浮窗权限）。
3. 在首页「接入信息」查看或复制服务地址与 **接入密钥**；展开「组件状态」或打开「运行详情」核对 Shizuku 状态、接入模式（Shell/Root）和双服务运行态。
4. 默认运行模式为 **虚拟屏**（需要操控主屏时可在「操作屏幕」切换「主屏共享」并确认「共享本机主屏给 Agent？」原生对话框）。虚拟屏启动后可在 App 中开启「虚拟屏实时预览」；刚创建尚无应用的空虚拟屏只有根节点是合法观察，可通过 `app(open)` 打开目标应用。

---

## 3. 启停与接入模式切换

- **停止操作**：App 底部红色「停止操作」、通知栏常驻停止按钮和悬浮入口触发同一本地 STOP（先本地撤权并封闭派发，再独立同步服务；已派发 Android 命令的结果与物理收尾按事实证据判定，见 [控制端协议](control-protocol.md)）。
- **关闭后台**：在「接入信息」点击「关闭后台」并确认后，停止设备服务、HTTP MCP 与前台服务，**保留接入密钥、账本和本地消息**；从桌面重新打开 App 即可恢复。划掉最近任务卡片或被系统强停的影响见 [手机侧运维 §5](phone-operations.md#5-电池后台与权限)。
- **切换 Shizuku 接入模式**：在 Shizuku 中停止服务并以目标身份（Shell 或 Root）重新启动。通道断开时引擎自动以 `device_unavailable` 撤销活动或启动中的会话；新代次完成 UID 与能力核验后，确认 `status` 返回 `can_start=true`，用新 `P` 重新发起 `start`。

---

## 4. 健康检查与准入

从 Windows 连接手机后，执行以下命令完成通道、健康检查与准入校验：

```powershell
adb devices
adb forward tcp:18881 tcp:18880
adb forward tcp:18883 tcp:18882
Invoke-RestMethod http://127.0.0.1:18881/health
curl.exe -s -o NUL -w "%{http_code}" http://127.0.0.1:18883/mcp
```

- `/health` 返回 `200` 及服务实例 ID、发行版本 `0.112.0` 和契约号 `"81"`，说明设备服务进程可达。
- 匿名请求 `/mcp` 返回 `401`，说明 MCP 认证入口可达。
- `/health` 正常不代表可开始工作：正式发起 `start` 前，必须带上 `Authorization: Bearer <接入密钥>` 与 `X-Mobile-Use-Contract: 81` 调用 `POST /api/status {}`（可选 `wait_ms` `0–5000` 做有限等待，正值仅适用于无引用自身查询与 `P` 引用），确认 `can_start=true`（若为 `false`，查看 `blocking_code` 与 `recovery`）。调用示例见 [Agent 接入指南](integration.md)。

---

## 5. 停止后的资源确认

对原会话查询 `status` 可同时读取 `session` 与 `cleanup`（主动补偿最多 12 秒、三轮）：
- `pending`：有限自动补偿仍在执行；
- `complete`：适用物理事实已确认释放；
- `unconfirmed`：主动补偿已停止并如实保留缺证事实，不再无限重试。

会话撤权后，旧 work、UI 与 shell 的逻辑交接最多 5 秒；旧物理收尾可以与新会话准入并存。

---

## 6. Windows 独立探针

先按 [发布与回退](release.md) 核验两份清单，并按 §4 建立双端口转发。将下方配置另存为**仓库外的私有临时文件**，并将两个占位值替换为控制 App「接入信息」中的同一接入密钥：

```json
{
  "service": {"base_url": "http://127.0.0.1:18881", "agent_token": "<接入密钥>"},
  "transport": "http",
  "http": {"listen": "127.0.0.1:18883", "token": "<接入密钥>", "allowed_origins": []}
}
```

> `http.listen` 在探针的 `http-remote` 模式下指向转发后的远端 MCP 地址。运行前先结束占用设备的其他会话，并确认模式及 STOP 就绪：

```powershell
./build/mcp-probe.exe -transport http-remote -config '<私有探针配置路径>' `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

核对输出中的 `RESULT PASS` 与各项明细（探针会核对线上工具目录、`server/discover` 说明与三版本支持列表、两份清单指纹，验证 `2025-11-25`/`2025-06-18` 有会话 HTTP 流程，并跑通会话闭环）。验收完成后及时移除临时转发与私有配置文件；探针验收代表独立进程通路，依赖方 Agent 宿主的重连需另行在宿主侧确认。如需在真实大模型上做全虚拟屏多任务量化评测，请参阅 **[E2E 基准评测](benchmark.md)**。

### 6.1 局部截图验收

`snap` 套件仅在虚拟屏运行，目标固定为 `com.mobileuse.probe`。单独构建合成测试页，核对其包名、测试签名与设备上同包安装的一致性。确认没有其他会话或正在使用该测试应用的任务。下列命令沿用 §4 的设备序列号、转发与 §6 的私有配置。

```powershell
./scripts/build-probe.ps1 -Isolated
adb -s $serial install --no-incremental -r android-control/build-probe/test-target/probe.apk
foreach ($mode in 'both','text','structured') {
  ./build/mcp-probe.exe -transport http-remote -config '<私有探针配置路径>' `
    -manifest build/release/manifest.json -manifest build/host-tools-manifest.json `
    -suite snap -result-mode $mode -timeout 480
  if ($LASTEXITCODE) { throw '截图验收失败' }
}
```

逐项核对节点与折叠、贴边与自由矩形、分区与转屏、严格重验、HTTP 与 MCP 交付、排队与撤销的检查结果。`both` 还对五种读取方式各预热一次并交替采样。结束后以 `status` 确认没有遗留活动会话、工作位或测试任务，移除本次创建的临时转发与私有配置。

---

## 7. 常见故障

使用控制 App 内的[关于与更新](phone-operations.md#关于与更新)时，安装确认期间两个托管服务会暂时离线。安装完成后重新打开 App，按[健康检查与准入](#4-健康检查与准入)核对版本与服务，重连客户端并刷新工具列表。

| 现象 / 错误码 | 处置方法 |
| --- | --- |
| **无法检查更新或下载** | 在「关于」手动检查，核对 [GitHub 附件要求和网络范围](release.md#6-github-正式版与-app-内更新)、系统通知及「更新下载」频道。限流时稍后重试。为安装包和系统暂存保留空间 |
| **已有新版却没有弹窗** | 打开「关于」查看更新行。保持手机解锁、控制服务就绪，等待会话和工作结束。检查是否关闭自动检查、选择过稍后提醒或跳过此版本 |
| **系统拒绝安装或状态不明** | 在系统设置中确认安装来源权限。若显示「安装待确认」，在「关于」点「重新检查安装状态」或「取消安装并恢复服务」。系统安装仍未结束或状态不可查询时，服务保持暂停。请勿清库或卸载 |
| **手机端口不可达或主机转发失败** | 打开控制 App 查看「组件状态」和「运行详情」，确认 Shizuku 正在运行且已授权；若手机回环可达，核对 `adb devices` 目标序列号与 `adb forward` 映射。 |
| **`401 unauthorized`** | 核对 `Authorization: Bearer <接入密钥>` 格式与 App「接入信息」当前密钥（密钥是否已重新生成）。 |
| **MCP 返回 `403 forbidden`** | 正式 APK 的 `allowed_origins` 为空，请改用不带浏览器 `Origin` 头的原生 HTTP MCP 客户端。 |
| **`stop_unavailable` / `mode_not_selected`** | 恢复系统控制通知与前台服务权限；在 App 中选择「虚拟屏」或完成「主屏共享」原生对话框确认。 |
| **`device_locked` / `device_not_interactive`** | 解锁并点亮手机屏幕。 |
| **`device_unavailable` / `recovery_pending` / `control_sync_pending`** | 检查 Shizuku 运行态与执行 UID、App 心跳同步、所选模式、STOP 状态与账本状态，等待能力恢复后重新调 `status`。 |
| **`start` 准备阶段失败并返回 `not_executed`** | 检查 Shizuku 状态及该次专用显示服务的绑定能力，待准入恢复后用新 `P` 重试。 |
| **会话因 `display_lost` 结束** | 查询原会话与收尾状态，核对当前准入条件后用新 `P` 重新发起 `start`。 |
| **`shell_pending`** | 受管命令执行屏障最长持续至 `run.deadline_at + ShellConfirmTimeout + 3s`（`deadline_at` 派发时为 `dispatch_at + 53s + timeout_s`，收到启动证据后收敛为 `start_at + timeout_s`）。工作位总期限为 `timeout_s + 90s`，到界仍未证实结束则以 `termination=unknown` 让位。已派发的 `shell` 在活动会话内结案时按 `max(expires_at, settle_at + 20min)` 补齐租期，到达工作位截止时 `settle_at` 取 `work_deadline`。短暂退避后观察现状即可。 |
| **受管 `shell` 变慢、`start`/`app find` 同时失败，或 Shizuku 进程 FD 接近上限** | 用 `adb shell pidof com.mobileuse.vnext:shizuku` 定位 UserService 并检查 `/proc/<pid>/fd` 及指向 `/proc/*/stat` 的项；若旧版存在文件描述符泄漏，请升级到 `0.49.0` 及以上正式发行版，**不要**靠调高 ulimit、强杀进程或清空 App 数据绕过。 |
| **`409 root_unavailable`** | `shell(root=true)` 需要当前处于 Root（UID 0）的 Shizuku 代次；若只需要 Shell 权限，改传 `root=false`。 |
| **`409 device_busy`** | 查看可用的 `blocking_operation_id`，等待当前工作结束或最多 5 秒的旧逻辑交接后串行发起新调用。`watch` 采样期间同样独占工作位。安装预留不附带阻塞操作 ID，需等预留释放或安装结束并恢复服务后再查 `status` |
| **`503 image_capture_failed` / `503 image_too_large`** | 连续观察有效帧不足 2 帧、单帧读取超时，或分镜 JPEG 超出 `2 MiB`。确认屏幕点亮、未被 DRM/`FLAG_SECURE` 保护，降低 `fps` 或 `frames` 后用新 `P` 重试；只需单帧细节时改用 `snap`。 |
| **`409 stale_screen`** | 帧尺寸与快照不符，或会话显示 ID、代次、尺寸或旋转变化。重新 `observe` 取新 `O` 后用新 `P` 重试。 |
| **`503 display_unavailable`** | 无法探得目标 SFID，或首尾 SFID 不一致。确认会话显示可用后用新 `P` 重试。 |
| **`503 image_stale`** | 末帧超出 15s 时效。用新 `P` 重试。 |
| **`ledger_corrupt` / `ledger_unavailable`** | 检查 App 私有状态目录、存储空间与权限，**保留账本与现场**排查原因，勿随意删除。 |
| **`409 contract_mismatch`** | 核对请求头 `X-Mobile-Use-Contract: 81` 及服务端/App/客户端版本，用同一套发行产物覆盖升级。 |
| **`409 target_changed`** | 按封闭 9 值 `details.reason` 与受控 `error.message` 判断。全部 7 种空间动作不再输出 `phase`/`kind`/`original_ref`/`changed_ref`/`recovery_attempted`；失败的零派发恢复尝试按时间顺序逐条写入 `act.auto_recovery` 日志（不含节点 `ref`）。首次响应附新 `O` 时用新 `O` + 新 `P` 重试；`details.blocking_refs`（至多 3 项）与瘦身 `details.candidates`（`{ref, relation, executable[, tap_confidence]}`，至多 4 项）仅在 `tap`/`long_press`/`text`/`scroll` 首次成功交付新 `O` 时出现，`status(P)` 与重复 `P` 不携带。`scroll` 候选保持遮罩/跨窗过滤与面积降序；非 `scroll` 候选按原目标语义、前景窗口、尺寸与距离排序，并按前景/其余分层过滤 ≥50% 屏巨型容器与 ≥4 倍包裹祖先。 |
| **动作 `uncertain` 或传输漏收** | 收到 `uncertain` 时先读随附的新 O，传输漏收才按 `recovery` 中的 `status({"reference":"<P>"})` 查询原 `P`。无新 O 时遵循 `recovery.action` / `recovery.call` / `recovery.message` 核验现场，保留原动作事实，勿盲目重放。 |

---

## 8. 消息中心

- Agent 调用 `POST /api/notify`（必填 `title` 与 `message`）后，消息进入服务有界队列（返回 `notification.state="queued"`，无需轮询 `status(P)` 或重发）；控制 App 每秒同步拉取未确认消息，写入私有 `messages.json`（写格式版本 `2`，读兼容版本 `1` 与 `2`）后在下次同步确认（确认仅释放服务端队列，不代表用户已读）。
- 控制 App 消息中心为单页路由 `/messages`（列表展示元信息、标题与按 120 Unicode 码点截断的正文摘要，无标题的历史记录在列表标题位回落 `"Agent 消息"`；点击进入 `/messages/<M id>` 按需读取标题与正文，有标题时「复制全文」复制 `title + "\n\n" + message`），支持「全部」/「未读」筛选、「全部已读」、详情页「复制全文」及运行详情「复制摘要」。
- 在「Agent 消息」列表顶部可切换「消息弹窗」，默认开启，偏好保存在本机。主屏解锁、亮屏并允许悬浮显示时，新保存的未读消息可在顶部显示固定来源栏、标题（最多 2 行）与正文摘要（最多 3 行）。蓝线指示剩余时间，显示 8 秒后自动收起。点击横幅进入详情，点 ×、上滑或到期收起均不标已读。
- 横幅和系统通知独立。横幅同时只展示一条，含当前项最多保留 8 个 ID，溢出时舍弃最早等待项。点击横幅进入详情、关闭开关、熄屏、锁屏、失去权限或无安全位置时清空横幅候选。重开不重放历史。主屏共享期间同样显示，横幅避让悬浮停止控件。上述行为均不改变消息中心的存储和同步确认。
- 新消息通过独立通知频道 `agent-messages` 提醒（通知标题取 `title`，无标题的历史记录回落 `"Agent 消息"`）；打开详情或点「全部已读」仅在本机标记已读，**任何已读状态均不向服务或 Agent 回报**。
- 服务重启后未确认消息按原 ID 重投，App 按 ID 去重；App 私有消息与已读记录不因覆盖安装或服务重启而清空。`title` 与 `message` 均绝不写入服务日志、App 诊断、恢复账本或发布清单。

## 导出白名单日志

`device-service` 与 `device-mcp` 落盘的 JSONL 白名单日志可通过手机端或主机端只读导出为 `.zip` 归档（含固定 5 文件白名单 `logs/service.log`、`service.log.1`、`service.log.2`、`mcp.log`、`mcp.log.1` 与带成员 SHA-256 的 `manifest.json`，单文件上限为轮转配额加 `256 KiB`，日志正文解压合计 `≤ 10 MiB`）。

- **手机端**：在控制 App 打开「运行详情」，点击「导出日志」并经系统文件选择器保存 `.zip`。若 5 个白名单文件均不存在，App 直接提示暂无可导出的服务日志。
- **主机端**：先按 §4 建立设备服务端口转发，再运行仓库脚本将 `.zip` 拉取到**仓库外**的新文件路径（脚本自动核对 `adb forward`、设备厂商与对应环境变量密钥，经 `POST /maintenance/logs/export` 携带 `X-Mobile-Use-Logs-Version: 1` 下载，并在 SHA-256 与 `manifest.json` 完整性校验通过后原子落盘）：

```powershell
./scripts/export-logs.ps1 -Device OnePlus -Serial <设备序列号> -Port 18881 -Output '<仓库外绝对路径.zip>'
```

导出包仅含前两层白名单日志，不含 UI 树、输入正文、命令正文、截图、接入密钥或 `notify` 消息标题与正文。

## 维护采证

临时开启维护端点须使用 `./scripts/build-release.ps1 -MaintenanceEvidence`，核验清单后同签名覆盖安装，并核对新服务实例。完成后用普通构建覆盖恢复关闭。采证与仓库外下载命令见[维护观察证据](maintenance-evidence.md)。
