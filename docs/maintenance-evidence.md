# 维护观察证据

维护采证用于比较同一次采集的 XML、原始节点和公开投影。引擎持有唯一证据槽和导出权限；
端点不访问第二条设备通道。维护版本为 `1`，共同契约为 `69`，维护接口独立于 MCP 工具和 `/api/*`。

## 开启和关闭

服务启动配置 `maintenance.evidence_enabled` 缺省为 false。为 true 时才注册两个维护端点，
否则返回 404。正式 APK 通过显式构建参数开启：

```powershell
./scripts/build-release.ps1 -MaintenanceEvidence
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
```

清单的 `maintenance_evidence` 布尔字段须与签名 APK 内嵌清单一致。核验后按
[发布流程](release.md)同签名覆盖安装。App 在旧受管进程退出、配置事务恢复后，只原子同步
服务配置的维护布尔值，再启动服务；保留令牌、超时、路径和私有数据。
普通构建省略此参数，覆盖安装并启动后同步为 false。开关不热切换，须核对新
`service_instance_id` 和端点可用性，不能仅以安装完成判断生效。

开启不等于自动保存：普通 observe、act 和 start 均不保存额外 XML，只有显式维护 capture 采证。

## 请求

全部为 POST、请求上限 8 KiB，使用 Agent bearer，另带三个精确匹配的头：

```text
X-Mobile-Use-Contract: 69
X-Mobile-Use-Evidence-Version: 1
X-Mobile-Use-Service-Instance: <GET /health 的 service_instance_id>
```

拒绝未知或大小写变体字段、重复键、尾随值、类型混用和显式 null。
维护版本不符为 `409 evidence_version_mismatch`；实例不符为 `409 evidence_instance_mismatch`。

| 路径 | 请求 | 结果 |
| --- | --- | --- |
| `/maintenance/evidence` | `{"kind":"status"}` | 当前 Agent 的槽元数据；空槽返回下一可用 generation |
| 同上 | `{"kind":"capture","reference":"O…或P…","expected_generation":1}` | `{"result":普通结果,"evidence":槽元数据}`；必须另带 `X-Mobile-Use-Operation: P…` |
| 同上 | `{"kind":"discard","reference":"O…"}` | 匹配已提交槽则 `{"state":"discarded"}` |
| 同上 | `{"kind":"discard","reference":"P…","expected_generation":1}` | 仅取消匹配 P 和原代次的 preparing 请求 |
| `/maintenance/evidence/export` | `{"reference":"O…"}` | `application/x-tar` 未压缩完整包 |

元数据包含 `version`、`state`、`generation`，已知时附 `capture_operation_id`、`observation_id`、
`captured_at`、`committed_at`、`expires_at`、`xml_bytes`、`member_bytes`、`reason`。
`member_bytes` 为包含 manifest 的实际成员总字节数；未知计数省略。槽状态为 empty/preparing/ready/failed；原请求完成但包不再保留时重放返回 unavailable。
其他 Agent 的槽内容不可见。失败包仍占槽，可 discard；不存在、已过期、错误 O 或归属不符统一
为 `409 evidence_unavailable`。新采证遇非空槽或未释放的在途资源为 `409 evidence_busy`。

capture 复用 observe，固定 full=true、image=false、wait_ms=0，遵守原工作位、会话、显示、
期限和发布门禁。只执行一次 Capture，请求 `compressed=false`、`max_depth=50`，404 回退沿用相同参数和期限。
同 P 同指纹只返回普通操作视图及维护元数据，不重采、不重放完整 observation；不同指纹或将普通 P
用于维护 capture 为 `409 evidence_request_conflict`；普通入口复用仍受保护的维护 P 只返回原操作视图，不重新执行。代次单调增加且失败不回退，旧请求不能在 P 淘汰后重采，
此时返回 `409 evidence_request_stale`。响应丢失先查 status，不能换新代次盲重试。

## 内容、预算与生命周期

固定成员为 `manifest.json`、`hierarchy.xml`、`capture.json`、`public-tree.json`、`source.json`、
`context-source.json`、`compact-tree.json`。manifest 记录 O/P、Agent、会话、显示代次、revision、
采集/提交时间、服务实例、发行/契约/维护版本、源码提交、实际来源及各非 manifest 成员大小和 SHA-256。

`hierarchy.xml` 是该次 parser 实际消费的 UTF-8 字节；来源为 hierarchy 或 legacy_rpc。
`capture.json` 保留 Capture 的原始字段、RawNode 的 Has* 存在性标志、窗口及显示事实，字段名沿用
Go 原始事实类型。Source/ContextSource 的索引指向这个 Capture.Nodes；公开树使用最终发布 ref，
compact 单独保存。采集请求关闭层级压缩，系统可见性、深度上限和 Java 遍历仍会过滤节点。
“同帧”表示同次采集来源，不保证 Android 全树是原子瞬时快照。

### 点击证据与回放

- manifest 中 `compressed=false`、`max_depth=50` 标明实际请求策略。确认 Android 的生效开关还需查看同实例的 `FLAG_INCLUDE_NOT_IMPORTANT_VIEWS`。
- `hierarchy.xml` 中的 `a11y-click` 仅记录标准点击声明，缺失表示未知。`tap-hints` 是四位小写十六进制，位 0–13 依次记录重要性、上下文点击、朗读焦点、标题、窗格标题、动态区域、范围、可点击 span、触摸委托、长按或上下文动作、状态说明、工具提示、输入提示和缺失子槽。位 14、15 为零。全假写 `0000`，整组缺失不能解释为全假。
- `window-meta-missing="true"` 与显式 `display-id` 互斥。窗口 `region-read="true"` 仅说明区域读取成功且非空，还须验证原始 `touchable` 和 `rect`。回退到窗口边界的值不作为推断依据。
- `capture.json` 的 `TapEvidence` 保留原始序位、缺失及过滤事实。`TapProofs` 与 `Nodes` 一一对应，可取 `none`、`native`、`declared`、`inferred_G`、`inferred_R`、`inferred_I`。导出工具核对版本、采集策略、成员长度与哈希后，从解码的原始节点重算并比较证明表。离线分析也须重新准备采集，不能从表值直接授予动作。通过 `source.json` 对照外层 ref 的详细与 compact 等级，规则定义见[架构](architecture.md#点击证据的生成与重验)。

| 资源 | 限制 |
| --- | --- |
| 全服务槽 | 1 个 O，preparing/failed 同样占用 |
| XML | 8 MiB，按 UTF-8 字节 |
| 完整成员 | 16 MiB；正文上限为 16 MiB 减 16 KiB，manifest 固定预留不借用 |
| 额外内容峰值 | XML 与编码成员合计至多 24 MiB；不代表进程 RSS 上限 |
| 保留 | O 提交起 30 分钟，单调时钟截止，读取不续期 |
| 导出 | 1 项，15 秒，分块至多 256 KiB；TAR 开销另限 64 KiB |

证据预算/编码失败时，普通观察有效则仍提交 O，证据为 failed；原因枚举为
xml_over_limit/member_over_limit/encoding_failed/capture_cancelled，不提供截断包。
普通观察失败或撤权时不发布新证据。所有材料只在手机进程内存保留，不写日志、恢复账本或截图包。

STOP/end 立即撤权，不等待采证、编码或导出。提交前的候选不得迟到发布；已提交包仍允许同 Agent
在原服务实例内按原期限导出。历史读取不占普通工作位、不续租、不恢复输入权，也不阻挡新会话准入。
discard/到期取消在途导出；已发字节无法撤回，在途引用释放前仍计费。导出忙为
`409 evidence_export_busy`。断线或发送失败保留槽供重试；响应头前返回 JSON 错误，TAR 开始后失败
中断流，不追加 JSON。服务重启不恢复包。

## 主机保存

使用 PowerShell 7 的 `scripts/export-observation-evidence.ps1`，先核对设备和 ADB 转发归属。
脚本从对应设备的 User 环境变量读取密钥，空时回退同名 Process 变量；不经命令行参数传递密钥。

```powershell
./scripts/export-observation-evidence.ps1 -Action status -Device OnePlus -Serial <序列号> -Port 18881
./scripts/export-observation-evidence.ps1 -Action capture -Device OnePlus -Serial <序列号> -Port 18881 `
  -ServiceInstance <实例> -Reference <当前O或P> -Operation <新P> -Generation <status返回代次> `
  -Output C:\PrivateEvidence\capture-response.json
./scripts/export-observation-evidence.ps1 -Action export -Device OnePlus -Serial <序列号> -Port 18881 `
  -ServiceInstance <实例> -Reference <采证O> -Output C:\PrivateEvidence\observation.tar
./scripts/export-observation-evidence.ps1 -Action discard -Device OnePlus -Serial <序列号> -Port 18881 `
  -ServiceInstance <实例> -Reference <采证O>
```

输出目录须事先存在且位于仓库外。capture 请求发送前排他预留 `.partial` 文件，完整观察响应写入并校验 JSON 后改名，控制台仅输出小元数据。
export 先保存 `.partial`，验证 O/实例、固定成员、大小、哈希和 TAR 结束标志后原子改名；失败保留
partial。验收后显式 discard，服务器发送完毕不会自动清槽。树、截图、日志与个人信息不得提交入库。
