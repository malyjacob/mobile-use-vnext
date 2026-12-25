# 手机侧运维

本页说明控制 App 的界面职责、手机私有目录与分域路径、进程自部署监督机制、密钥轮换以及备份边界。安装接入与日常排障见 **[运行手册](runbook.md)**，版本构建与回退见 **[发布与回退](release.md)**。

---

## 1. 组件与职责

控制 App（`com.mobileuse.vnext`）以 App UID 运行，统一托管私有配置、Shizuku 授权、双 Go 子进程监督、停止通知、虚拟屏显示宿主与只读预览；设备控制原语由获授权的 Shizuku UserService 执行，所有会话、租约、输入授权、`O/P`、工作归属与收尾判定仍由 `internal/engine` 唯一持有。

### 控制 App 首页结构导览

- **当前焦点首卡**：主标题以用户可理解的动作与状态为主（如 `正在点击「搜索」`、`Agent 运行中 · 等待下一步`），副文案展示受控参数摘要，紧凑焦点行展示最近一步动作与结果；执行中同时以四段只读进度轨（准入 → 派发 → 执行 → 提交）点亮当前阶段（未知相态四段全灭并提示「当前阶段：未知」，不伪造历史、不回显服务原文）；待命与停止态不显示握手回执或原始 UTC 截止串（技术细节统一留在「运行详情」与原生回退层）。
- **画面变化**。动作前后的缩略采样不要求开启预览。主屏共享和虚屏降级路径需要读取截图，可能增加动作耗时。受保护画面可能全黑，`visual_change=unknown` 时不能推断屏幕静止。
- **操作屏幕与只读预览**：「虚拟屏」与「主屏共享」可按卡片提示切换；开启「虚拟屏实时预览」后可点击进入全屏监控，或授悬浮窗权限后在桌面小窗围观（纯只读消费帧，不构成输入通路）。虚拟屏可被动跟随前台应用的全屏方向请求旋转（仅对虚拟屏设置 `fixed-to-user-rotation=disabled` 与 `user-rotation=lock 0`，不修改主屏）：旋转后悬浮小窗按实时逻辑宽高比自适应为横向小窗并正向显示，独立全屏预览页保持原竖长画布框、横屏内容 90° 满幅显示且顶栏显示实时逻辑分辨率，退出全屏自动恢复竖屏。全屏监控页顶栏展示等宽显示规格，虚拟屏已创建且会话有效时，底栏展示状态点、运行标题与「只读监控」胶囊，并提供全宽实心红停止按钮。准备、待命和预览异常时仍可停止。未持有显示时按关闭提示处理。
- **预览待命画面**。刚打开时先显示「正在准备虚拟屏」，确认没有前台应用后显示「虚拟屏已就绪」，小窗分别显示「准备中」和「等待应用」。应用打开后自动出画，退出最后一个应用后恢复待命。应用自行退出时，预览持续可见、设备空闲且读取与同步正常的情况下通常等待 2～3 秒。正常操作和停止优先。预览无法取得有效画面时显示「预览暂不可用」或「预览异常」。
  - 待命图案只在本机预览中绘制，不会出现在虚拟屏的截图、节点树或动作前后采样中。深色主题沿用 App 设置，系统关闭动画后保持静态。纯黑但有前台应用的画面仍属实况。
- **预览操作轨迹 HUD**：开启「虚拟屏实时预览」后，悬浮小窗与独立全屏预览页默认自动叠加纯本地、非交互的 `PreviewHudView` 指示层（不设独立开关；主屏共享模式不叠加）：
  - 覆盖全部 8 类 `act` 操作（`tap`、`long_press`、`double_tap`、`swipe`、`scroll`、`pinch`、`text` 含无点击快轨与 `auto_submit`、`key`）、目标控件与滚动容器轮廓、`revalidate` 预瞄准呼吸框，以及失败（红色虚线 + `×`）与未确认/部分完成（琥珀色虚线 + `!`）高亮；`key` 摘要以深色半透胶囊形式始终水平正向显示在画布顶部居中并按可用宽度自动限宽（不随画面 90° 侧躺）。
  - 随四向旋转（`r=0/1/2/3`，含全屏预览页横屏 90° 满幅）精确映射坐标；绘制尺寸按画布短边钳位缩放（`s ∈ [0.45, 1.0]`）；面积超过画布 `60%` 的大目标框与 `scroll` 容器不填充内部色罩，仅画边框/角标。
  - 同屏最多保留 `3` 条空间轨迹与 `1` 条按键胶囊；`succeeded` 淡出 `1.2s`（`450ms` 保持 + `750ms` 缓出），`failed`/`uncertain`/`partial` 淡出 `1.8s`（`1000ms` 保持 + `800ms` 缓出），未终态安全兜底 `8s`；旋转、显示代次变更、断线失鲜或 STOP 时立即清屏且往返旋转不重播旧轨迹。
  - 严格零侵入：不写入虚拟屏 `Surface`，不污染截图、节点树或视觉变化采样，不消费触摸事件。
- **接入信息与组件状态**：展示 `HTTP-MCP`（推荐）、`裸 HTTP` 地址与默认遮罩的 `接入密钥`，折叠面板「组件状态」及「运行详情」抽屉展示 Shizuku 状态、接入模式与双进程状态，并提供去隐私后的「复制摘要」以及只读「导出日志」（流式导出前两层 Go 进程的白名单 JSONL 日志 ZIP）。
- **文案与摘要红线**：输入正文仅以字符数与提交方式摘要出现，命令正文仅以权限与字符数摘要出现；原始坐标与受保护控件文本绝不进入 `ControlView`、`ControlState`、`UiSnapshot`、首页文案、「运行详情」、「复制摘要」或日志（仅虚拟屏预览画布通过顶层独立 `preview_hud` 接收有界绘制几何与脱敏键名）；完整文案映射规范见 [控制端协议 §5](control-protocol.md#5-最低控制视图文案映射)。

---

## 2. 文件、权限与容量

### App 私有目录（相对于控制 App 数据根）

私有目录与配置文件分别按 `0700`、`0600` 权限管理。服务使用的 `shizuku.timeout_seconds` 由 App 生成，默认 `8` 秒（服务校验上限 `15` 秒）。

| 路径 | 用途 |
| --- | --- |
| `files/self-deploy/config.json` | 设备服务监听地址、状态目录、Shizuku 通道、固定制品与令牌配置 |
| `files/self-deploy/mcp-config.json` | 手机 HTTP MCP 适配器配置（上游地址、监听、接入密钥与 `allowed_origins`） |
| `files/self-deploy/connection.json` | 控制同步地址与内部控制令牌 |
| `files/self-deploy/artifacts/` | 从 APK 提取并校验的固定 JAR 与 DEX 制品 |
| `files/self-deploy/control.sock` | 控制 App 与 Go 服务间的 Unix 域套接字 |
| `files/self-deploy/state/device-service.lock` | 设备服务运行目录 `flock` 进程锁 |
| `files/self-deploy/state/recovery-ledger.json` | 版本 5 恢复账本 |
| `files/self-deploy/state/messages.json` | 有界的未确认 Agent 消息队列 |
| `files/self-deploy/logs/service.log*` | `device-service` 自管理轮转 JSONL 白名单日志（`2 MiB × 3`，总计 `≤ 6 MiB`，权限 `0600`） |
| `files/self-deploy/logs/mcp.log*` | `device-mcp` 自管理轮转 JSONL 白名单日志（`1 MiB × 2`，总计 `≤ 2 MiB`，权限 `0600`） |
| `files/self-deploy/logs/supervisor.log`、`files/diagnostics.log` | 有界的 App 私有受控诊断 |
| `files/messages.json` | App 消息中心列表、本机已读状态与去重记录 |

### Shizuku 按实际 UID 分域的设备路径

受管文件和目录必须由进程自身 UID 持有且满足 `(mode & 0022) == 0`，Shell 与 Root 域各自写入与清理，切换模式时互不干涉：

| Shizuku 接入模式 | 固定制品与 u2 临时目录 | 固定 runner 脚本 | 受管 shell 工作目录根 |
| --- | --- | --- | --- |
| **Shell（UID 2000）** | `/data/local/tmp/mobile-use-vnext-shizuku/`（`u2.jar`、`applist.dex`、`u2-tmp`） | `/data/local/tmp/mobile-use-shell-runner.sh` | `/data/local/tmp/mobile-use-shell/` |
| **Root（UID 0）** | `/data/local/tmp/mobile-use-vnext-shizuku-root/`（`u2.jar`、`applist.dex`、`u2-tmp`） | `/data/local/tmp/mobile-use-shell-runner-root.sh` | `/data/local/tmp/mobile-use-shell-root/` |

<details>
<summary>展开查看：恢复账本 v5 分区容量与受管 shell 目录生命周期边界</summary>

1. **账本 v5 容量分区（按实际序列化大小计量）**：
   - 完整账本 ≤ `64 KiB`；base（不含 `retired` 与 `task_transfers`）≤ `20 KiB`；`retired` ≤ `8` 项且 ≤ `24 KiB`；`task_transfers` ≤ `16` 项、每项 ≤ `1000 B`、数组 ≤ `16 KiB`。
   - `retired` 超限进入容量裁剪时，先压缩一条尚未压缩且单条编码超过 `21 KiB` 的退休记录（停止其 cleanup、收缩归属摘要）并复核；无此类记录时才按 `complete` → `unconfirmed` → `pending`（同状态先早）顺序驱逐。被压缩或驱逐的未完成清理记为 `unconfirmed` 并计入 `dropped_unconfirmed`（绝不写成 `complete`）。
   - `task_transfers` 回收必须晚于所有可删除同一目标的引用；`prepared`/`may_dispatch`/`unknown` 的出站迁移记录不得为腾空间被丢弃。
2. **受管 shell 目录归属**：每个运行在对应工作目录根下创建 `<run-id>/`，归属派发时的 UID 域。切换接入身份后，另一域无法确认的旧运行保留为 `execution=unconfirmed`；确认结束后由服务清理目录。**禁止手工删除在途目录、猜测 PID 强杀或手工改写账本**。
3. **账本与消息保护**：账本损坏或不可写直接阻断准入；消息文件写失败降级为有界运行期投递。日志与摘要只含批准字段，凭据、树、截图、命令、输入和消息正文均不越界。

</details>

---

## 3. 自部署与恢复

打开控制 App 后，监督器自动校验内嵌制品与配置文件、取得 Shizuku 授权并拉起 `device-service` 与 `device-mcp`：
- **启动握手与保活**：Go 进程绑定回环端口后向 `stdout` 写入单条启动就绪回执；监督器启动 `device-service` 与 `device-mcp` 时分别传入 `-log-file` 指向 `files/self-deploy/logs/service.log` 与 `mcp.log`，由进程自身按单行 JSONL 轮转落盘，进程 `stderr` 保持重定向至 `/dev/null`。App 校验角色、版本、地址与实例后探测 `/health` 与认证 MCP 入口，并通过保持子进程 `stdin` 管道（EOF 即触发退出）完成生命绑定。
- **独立监督退避**：每个角色独立按 `1、2、4、8、15` 秒退避自愈，重试耗尽后在「运行详情」呈报可控故障。
- **重启与身份切换**：重启时核对 App、模式、STOP、设备、锁屏与账本（旧收尾可与新准入并存）。服务实例变更使旧命令失效；App 重建默认恢复虚拟屏（主屏共享须重新确认）；Shizuku 服务重启后旧 u2 包装进程会自动探测服务器身份变更并退出释放原 UiAutomation。UID 接入模式与显示模式（`virtual`/`primary`）是两个完全独立的选择。

---

## 4. 停止与关后台

- **统一本地 STOP**：App 底部「停止操作」、常驻通知停止按钮、悬浮入口（及 WebView 故障时的原生回退停止按钮）全部执行同一个本地 STOP —— 先本地撤权、封闭派发，再由独立线程调用 `POST /v1/control/stop`（不校验普通契约版本，详见 [控制端协议 §4](control-protocol.md#4-独立-stop)）。停止后的物理确认读取原会话 `status.cleanup`。
- **关闭后台**：需经二次确认，停止双 Go 进程及前台服务，但保留密钥、账本与私有消息；再次从桌面点开 App 即可恢复。

---

## 5. 电池、后台与权限

- 控制 App 使用 `specialUse` 前台服务与部分唤醒锁维持每秒同步与停止响应，但仍受 Android 系统锁屏、熄屏与厂商后台省电策略约束。划掉最近任务或被系统强杀可能导致端口离线，重新打开 App 即可自愈；手机重启后须先确认 Shizuku 可用再开控制 App。
- **控制通知权限（`agent-control` 频道）** 是 `stop_ready=true` 的硬条件，关闭通知会导致服务安全拦截新会话准入；**消息通知频道（`agent-messages`）** 只控制系统消息通知，与「Agent 消息」页的「消息弹窗」开关相互独立。两者同时开启时可能收到两种提醒，关闭任一或两者均不影响消息保存与查看。
- **消息弹窗** 默认开启，需要悬浮窗权限。主屏共享期间也会展示，摘要可能被旁人看到或遮挡主屏操作，敏感场景可在「Agent 消息」页关闭。锁屏、熄屏、权限不足或没有空间避让停止控件时不显示横幅。
- **悬浮窗权限**控制桌面悬浮停止入口与小窗预览；锁屏与熄屏会实时返回 `device_locked` / `device_not_interactive`。

---

## 6. 凭据与轮换

- **两套凭证分离**：首页「接入信息」展示的 **接入密钥** 仅用于 Agent 侧访问裸 HTTP 与 HTTP MCP（默认遮罩，手动点「查看」/「复制」）；内部控制同步、最小 STOP 与私有 Shizuku 桥接使用另一套不外显的内部令牌。
- **重新生成密钥**：在「接入信息」确认「重新生成」后，将立即中止活动会话、重启双 Go 进程并作废旧接入密钥（保留内部令牌、账本与本地消息）。轮换后须为所有 Agent 与 MCP 客户端更新新密钥并重连。请勿将密钥写入日志、摘要或排查工单。

---

## 7. 备份与恢复边界

控制 App 已关闭 Android 自动备份（`allowBackup="false"`）。私有配置、恢复账本、服务端未确认消息与 App 本地消息随当前安装留存，同签名覆盖安装会完整保留这些数据。

如需运维备份，请先在 App 内执行「关闭后台」确保无写者活动，再通过具备 App 私有存储权限的渠道读取目录。恢复快照前务必核验安装签名、账本版本与实例归属，禁止在服务运行期直接覆盖私有文件。升级降级策略见 [发布与回退](release.md)。
