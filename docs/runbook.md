# 运行手册

本页覆盖正式单 APK 的安装、启动、接入与故障处置。构建与回退见 [发布与回退](release.md)。
手机私有文件、后台权限和密钥轮换见 [手机侧运维](phone-operations.md)。

## 1. 环境与端口

手机需支持 ARM64 并运行 Android 16（API 36）或更高版本。控制 App 包名为 `com.mobileuse.vnext`。Shizuku 可由手机上的 root 环境启动，也可按 Shizuku 的 Shell 启动流程启用。控制 App 从实际授权取得执行身份。手机内客户端直接
使用手机回环，Windows 使用 ADB 安装或建立回环转发。

| 入口 | 手机回环 | Windows 转发示例 |
| --- | --- | --- |
| 设备服务 | `http://127.0.0.1:18880` | `http://127.0.0.1:18881` |
| Streamable HTTP MCP | `http://127.0.0.1:18882/mcp` | `http://127.0.0.1:18883/mcp` |

两个监听均限制为回环。固定制品与 UID 分域路径见 [手机侧运维](phone-operations.md#2-文件权限与容量)。

## 2. 安装与首次启动

1. 按 [发布与回退](release.md) 核验清单和 APK。先结束旧活动会话，再执行
   `adb install -r build/release/control.apk` 或用手机安装器覆盖安装。
2. 启动 Shizuku，打开「Mobile Use 控制」并授权。按提示启用常驻停止通知。需要悬浮入口
   时，在 Android 设置中授予悬浮窗权限。
3. 从「接入信息」查看或复制接入地址及密钥。展开「组件状态」或打开「运行详情」，查看
   Shizuku 接入模式、设备服务和 MCP 适配器的状态。
4. 默认使用虚拟屏。使用主屏时在 App 中确认主屏共享。虚拟会话启动后可在 App 打开只读预览；
   空虚拟屏只有根节点是有效观察，可通过 `app open` 打开目标应用。

## 3. 启停与切换

- **停止操作**结束当前会话并启动独立收尾。App 内、常驻通知和悬浮入口走同一本地 STOP。
  已派发命令的结果和物理收尾按证据判断，见 [控制端协议](control-protocol.md)。
- **关闭后台**需在「接入信息」内确认，随后关闭双 Go 进程及前台服务，保留接入密钥和私有数据。
  从桌面重新打开控制 App 可恢复后台。退到桌面、划掉最近任务、系统强停对后台的影响受系统
  策略约束，见 [手机侧运维](phone-operations.md#5-电池后台与权限)。
- **切换 Shizuku 接入模式**在 Shizuku 中停服并以目标身份重新启动。原活动或启动中的会话在
  通道断开时以 `device_unavailable` 撤权。新代次核验 UID 与能力后，确认 `can_start=true`，
  使用新 P 重新建立会话。两种接入模式均支持主屏与虚拟屏。

## 4. 健康检查与准入

从 Windows 连接手机时，在连接目标设备后执行：

```powershell
adb devices
adb forward tcp:18881 tcp:18880
adb forward tcp:18883 tcp:18882
Invoke-RestMethod http://127.0.0.1:18881/health
curl.exe -s -o NUL -w "%{http_code}" http://127.0.0.1:18883/mcp
```

`/health` 返回当前服务实例、发行号和契约号（`0.49.0`、`"38"`）。匿名 `/mcp` 返回
`401` 表明认证入口可达。使用从 App 获取的接入密钥调用 `POST /api/status`（请求体 `{}`、
契约头 `X-Mobile-Use-Contract: 38`），从 `can_start` 和 `blocking_code` 确认当前准入。
认证与调用示例见 [Agent 接入指南](integration.md)。

## 5. 停止后的资源确认

对同一原会话查询 `status`，同时读取 `session` 和 `cleanup`。主动补偿最多 12 秒、三轮。
`pending` 表示补偿仍在运行，`complete` 表示适用事实已确认，`unconfirmed` 保留缺少证据的
事实。旧工作、UI 和 shell 的逻辑交接最多 5 秒。旧物理收尾可以和新会话准入并存。

## 6. Windows 独立探针

先按 [发布与回退](release.md) 核验双清单，从 §4 建立双端口转发。将以下模板另存为仓库外
私有文件，将两个占位值替换为 App「接入信息」中的同一接入密钥：

```json
{
  "service": {"base_url": "http://127.0.0.1:18881", "agent_token": "<接入密钥>"},
  "transport": "http",
  "http": {"listen": "127.0.0.1:18883", "token": "<接入密钥>", "allowed_origins": []}
}
```

`http.listen` 在探针配置中指转发后的远端 MCP 地址。先结束占用设备的其他会话并确认模式及 STOP
就绪，再执行：

```powershell
./build/mcp-probe.exe -transport http-remote -config '<私有探针配置路径>' `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

判读 `RESULT PASS` 和各项检查。探针对照线上工具目录、说明与两份清单，并执行会话闭环。
完成后移除专用转发与临时凭据文件。探针结果对应独立进程的连接和调用，宿主切换由使用者单独确认。

## 7. 常见故障

| 现象 | 处置 |
| --- | --- |
| 手机端口不可达或主机转发失败 | 打开 App，查看「组件状态」和「运行详情」，检查 Shizuku 是否运行并授权。若手机回环可达，核对 ADB 目标及转发。 |
| `401` | 核对 Bearer 头和 App 当前接入密钥。 |
| MCP 返回 `403` | 正式 APK 的 MCP 来源列表为空，使用不带 `Origin` 的原生 HTTP MCP 客户端。 |
| `stop_unavailable`、`mode_not_selected` | 恢复停止通知或前台服务，在 App 选择虚拟屏或确认主屏共享。 |
| `device_locked`、`device_not_interactive` | 解锁并点亮屏幕。 |
| `device_unavailable`、`recovery_pending`、`control_sync_pending` | 检查 Shizuku 当前执行身份、App 同步、模式、STOP 和账本。等待当前能力恢复后重新查询 `status`。 |
| `start` 在准备阶段失败并返回 `not_executed` | 检查 Shizuku 和该次专用显示服务的绑定。等待准入恢复，再用新 P 重试。 |
| 会话因 `display_lost` 结束 | 查询原会话与收尾，根据当前准入用新 P 重建会话。 |
| `shell_pending` | 受管执行屏障最长到 `run.deadline_at + ShellConfirmTimeout + 3s`；`deadline_at` 在派发时为 `dispatch_at + 53s + timeout`，收到启动证据后收敛为 `start_at + timeout`。工作位总期限为 `timeout + 90s`，到界后未证明结束的链以 `termination=unknown` 让位并保留执行未确认事实；活动会话的租期已按结案规则补齐。 |
| 受管 `shell` 越跑越慢、`start`/`app find` 同时失败，或 Shizuku 进程文件描述符接近上限 | 用 `adb shell pidof com.mobileuse.vnext:shizuku` 定位 UserService，统计 `/proc/<pid>/fd` 总数及指向 `/proc/*/stat` 的项；持续增长且重启 App 后台后暂时恢复，说明旧版本受管文件操作泄漏描述符。升级到包含 FD 所有权修复的发行版（`0.49.0` 起），不要通过调高 ulimit、外部杀进程或清空 App 数据绕过。 |
| `409 root_unavailable` | `shell(root=true)` 要求当前就绪的 Root 代次。可使用当前执行 UID 的命令传 `root=false`。 |
| `device_busy` | 查 `blocking_operation_id`，等待当前工作结束或最多 5 秒的旧逻辑交接，再串行发起调用。 |
| `ledger_corrupt`、`ledger_unavailable` | 核对 App 私有状态目录、磁盘和权限，保留账本和现场。 |
| `409 contract_mismatch` | 核对 `X-Mobile-Use-Contract: 38` 及 App/服务版本，用同一套产物覆盖升级。 |
| 动作结果为 `uncertain` 或传输漏收 | 使用原 P 查询 `status`，再按结果给出的恢复入口核验现场。保留原动作事实。 |

## 8. 消息中心

- Agent 调用 `POST /api/notify` 后，消息先进入服务有界队列；App 每秒同步取下未确认消息，
  写入私有 `messages.json` 后在下一次同步确认。确认只释放服务端队列，不代表已显示/已读。
- 消息中心是界面内的单页应用路由 `/messages`：列表只承载元数据与单行摘要，摘要按
  Unicode 码点截断至 120 个；正文按消息 ID 按需从本机存储读取，显示在 `/messages/<M id>`
  详情页。列表提供「全部」/「未读」过滤与「全部已读」，详情页提供「复制全文」，运行详情
  抽屉提供「复制摘要」。
- 新消息发到独立通知频道 `agent-messages`；点击通知打开对应消息详情，消息已在本机淘汰时
  回落到列表。打开详情或点「全部已读」才在本机标记已读并更新角标，单纯浏览列表不改变已读；
  任何已读都不向服务或 Agent 回报。
- 服务重启后未确认消息按原 ID 重发；App 按 ID 去重，不会重复列表项或重复通知。App 私有
  消息与已读不因服务实例变化、App 覆盖安装或 Activity 重建而清空。
- 不把消息正文写入服务日志、App 诊断、账本或发布清单。需要排查投递时只看受控计数/ID 与
  App 消息列表的摘要，不导出正文。
