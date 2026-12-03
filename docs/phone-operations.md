# 手机侧运维

安装与探针见 [运行手册](runbook.md)，发布与回退见 [发布与回退](release.md)。

## 1. 组件与职责

控制 App 负责私有配置、Shizuku 授权、双 Go 进程监督、停止通知、显示宿主和只读预览。
设备服务与 MCP 适配器以 App UID 运行，设备原语由获授权的 Shizuku UserService 执行。
`internal/engine` 持有会话、租约、输入授权、O/P、工作归属与收尾判定。

首页「接入信息」提供 HTTP-MCP 地址、裸 HTTP 地址和接入密钥。「组件状态」和「运行详情」
展示 Shizuku 状态、接入模式和双服务状态。运行详情还包含显示、会话、工作、最近一步操作与
收尾等受控字段，「复制摘要」用于排障。虚拟屏预览仅消费显示帧。悬浮预览依赖悬浮窗权限，
独立预览页可由主页进入。

首页第一张卡片以「当前焦点」为主：主标题显示当前状态或用户动作（如 `正在点击「搜索」`、
`Agent 运行中 · 等待下一步`），副文案显示受控参数或状态说明，紧凑焦点条显示最近一步动作与
结果；Web 首卡在待命与停止态不显示同步握手回执、`来源 P` 或原始 UTC 截止串，WebView
不可用时的原生回退层与「运行详情」仍显示连接诊断。`260dp` 悬浮面板保持主标题加 1–2 行
副文案，悬浮球维持两字短态；输入正文只以字符数与提交方式摘要出现，命令正文只以权限与字符数
摘要出现，技术细节留在「运行详情」。控制同步与文案边界见
[控制端协议](control-protocol.md#5-最低控制视图文案映射)。

## 2. 文件、权限与容量

以下路径相对于控制 App 私有数据目录。自部署目录为 `files/self-deploy/`，私有目录和配置
分别按 `0700`、`0600` 管理。服务的 `shizuku.timeout_seconds` 由 App 生成，默认 8 秒，
服务校验上限为 15 秒。

| 路径 | 内容 |
| --- | --- |
| `files/self-deploy/config.json` | 设备服务监听、状态目录、Shizuku 通道、固定制品和令牌 |
| `files/self-deploy/mcp-config.json` | 手机 MCP 的上游服务、监听、接入密钥和来源列表 |
| `files/self-deploy/connection.json` | 控制同步地址与内部令牌 |
| `files/self-deploy/artifacts/` | APK 提取并核验的固定 JAR 与 DEX |
| `files/self-deploy/control.sock` | 控制 App 与 Go 服务之间的 Unix 套接字 |
| `files/self-deploy/state/device-service.lock` | 设备服务的运行目录进程锁 |
| `files/self-deploy/state/recovery-ledger.json` | 版本 5 恢复账本 |
| `files/self-deploy/state/messages.json` | 有界的未确认 Agent 消息 |
| `files/self-deploy/logs/supervisor.log`、`files/diagnostics.log` | 有界的 App 私有诊断 |
| `files/messages.json` | App 消息列表、已读与去重记录 |

| Shizuku 接入模式 | 固定制品与 u2 临时目录 | 固定 runner 脚本 | 受管 shell 工作目录根 |
| --- | --- | --- | --- |
| Shell（UID 2000） | `/data/local/tmp/mobile-use-vnext-shizuku/` 下的 `u2.jar`、`applist.dex`、`u2-tmp` | `/data/local/tmp/mobile-use-shell-runner.sh` | `/data/local/tmp/mobile-use-shell/` |
| Root（UID 0） | `/data/local/tmp/mobile-use-vnext-shizuku-root/` 下的 `u2.jar`、`applist.dex`、`u2-tmp` | `/data/local/tmp/mobile-use-shell-runner-root.sh` | `/data/local/tmp/mobile-use-shell-root/` |

分域资源由对应的执行 UID 管理。受管文件和目录须由进程自身 UID 持有，且 `(mode & 0022) == 0`。
两套路径各自写入和清理，切换接入模式时保留另一域的文件。

- 账本 v5 按实际序列化分区：完整账本 ≤64 KiB；base（不含 `retired` 与 `task_transfers`）
  ≤20 KiB；`retired` ≤8 项且 ≤24 KiB；`task_transfers` ≤16 项、每项 ≤1000 B、数组 ≤16 KiB。
- `retired` 仅在超过 8 条或序列化集合超过 24 KiB 时进入容量裁剪。裁剪时先压缩一条尚未
  压缩且单条编码超过 21 KiB 的退休记录，停止其 cleanup、收缩归属摘要，再重新检查容量；
  没有可压缩记录时才驱逐。
- 驱逐顺序为 `complete` → `unconfirmed` → `pending`，仅适用于实际移除记录；同状态先驱逐
  开始时间更早者。被压缩或驱逐的未完成清理记为 `unconfirmed` 并计入
  `dropped_unconfirmed`，不能写成 `complete`。保护池项的回收必须晚于所有可能删除同一任务
  的引用；`prepared`/`may_dispatch`/`unknown` 的出站记录不得为腾空间丢弃。
- 受管 shell 在对应工作目录根下建立 `<run-id>/`。旧运行归派发时的 UID 域。更换接入身份
  时，对另一域无法确认的终止如实保留为 `execution=unconfirmed`。确认结束后由服务移除其工作
  文件。禁止手工删除在途目录、猜测 PID 杀进程或改写账本。
- 保留账本及消息文件。账本损坏或不可写会阻断准入，消息文件写失败走有界运行期投递。
  日志和摘要仅包含批准的事件和字段。凭据、树、截图、命令、输入和消息正文须留在各自的私有通道。

## 3. 自部署与恢复

打开 App 后，监督器检查内嵌制品和配置，取得 Shizuku 授权，按角色启动设备服务和手机 MCP。
Go 进程绑定监听后在 stdout 写一条就绪回执。App 校验角色、版本、地址和实例，再按角色探测
`/health` 或认证后的 MCP 入口。Go 诊断走 stderr，App 托管时将其重定向到 `/dev/null`，
并将受控状态写入私有诊断。App 保持子进程 stdin，管道 EOF 触发子进程退出。每个角色独立
监督，可重试故障按 1、2、4、8、15 秒退避，重试耗尽后在 App 处理。组件故障可在「运行详情」
查看。

重新启动时检查当前 App、显示模式、STOP、设备、锁屏及账本。旧收尾可与当前准入并存。
服务实例更换使旧命令失效，旧资源按原归属核验。App 重建默认虚拟屏，主屏共享由用户重新确认。
Shizuku 服务器更换后，旧 u2 包装进程通过服务器身份监视退出，以释放原 UiAutomation；
旧进程和资源仍按各自的证据结算。接入模式的 UID 与显示模式是两个独立选择。

## 4. 停止与关后台

- 「停止操作」、常驻通知和悬浮入口执行同一 STOP。WebView 故障时原生回退层仍提供停止按钮。
  本地先撤权和封闭派发，独立同步服务；查看原会话的 `status.cleanup` 核对执行与物理收尾。
- 「关闭后台」需确认，停止两个本机进程和前台服务，保留 App 私有数据。需要恢复时从桌面打开
  控制 App。
- 最小 STOP 是使用内部控制身份的 `POST /v1/control/stop`，载体与确认语义见
  [控制端协议](control-protocol.md#4-独立-stop)。日常由 App 发起，接入密钥只供 Agent 使用。

## 5. 电池、后台与权限

- App 使用 `specialUse` 前台服务与部分唤醒锁维持控制同步及停止入口。Android 的锁屏、熄屏、
  电池及后台限制仍适用。划掉最近任务卡片或系统强停可能使两个端口离线，重新打开 App 后查看
  组件状态。系统重启后先确认 Shizuku 可用，再打开控制 App。
- 通知权限和 `agent-control` 频道是 `stop_ready` 的必要条件，缺失会阻止普通准入。
  `agent-messages` 独立控制新消息提醒，消息仍保存在 App 私存。
- 悬浮窗权限控制状态悬浮入口与预览小窗；可在 Android 设置中单独管理。锁屏和熄屏分别按当前
  条件返回 `device_locked`、`device_not_interactive`。

## 6. 凭据与轮换

「接入信息」的接入密钥用于裸 HTTP 的 Agent Bearer 和手机 MCP 的 HTTP Bearer。默认遮罩，
查看与复制由用户触发。内部令牌用于控制同步、最小 STOP 和私有 Shizuku 桥接，留在 App 私存。

在接入卡片确认「重新生成」会中止活动会话并重启双服务。轮换成功后旧接入密钥失效。
使用新密钥重新配置所有 Agent 并重连。轮换保留内部令牌、账本和消息，界面恢复密钥遮罩。
运行摘要、日志和工单均应排除密钥。

## 7. 备份与恢复边界

Android 自动备份已关闭。私有配置、状态账本、服务消息和 App 消息属于当前安装。覆盖安装保留
这些文件。需要一致的运维备份时，先在 App 关闭后台，再使用有权读取 App 私有存储的渠道保存。
恢复旧快照前须核对安装签名、账本版本和实例归属，避免在进程运行时替换私有文件。升级、回退
与 Android 版本限制见 [发布与回退](release.md)。
