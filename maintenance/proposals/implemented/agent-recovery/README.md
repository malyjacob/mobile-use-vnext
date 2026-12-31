# 提案：按工具给出可执行的恢复建议，并为 status 增加有限等待

状态：已实现并发布，验证缺口见 §11.2。实现提交 `ad46dc6a64787c18a818b4a6c461f5c48084c279`（`2026-12-31`，`0.112.0` / 契约 `81` / versionCode `118`），见[验证记录](../../../verification/agent-recovery.md)。
基线提交：`afd788f257e42b1428bd492cf441a19c7bc5c809`（分支 `master`，`2026-12-31`）。
适用范围：14 个手机工具、HTTP 接入、控制同步的契约拒绝、Go 客户端、手机 MCP 与 Windows 独立探针。
影响范围：internal/{engine,protocol,httpapi,client,mcp}、scripts/mcp-probe、release/versions.json 及生成物、对应测试和 docs。按 §6 核对其他直接消费者。
契约（`/api/*` 字段与 `contract_version`）：改变。替换 recovery，status 新增 wait_ms。基线 80，若无并行发布则升至 81。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 HEAD 重新核对，重点是恢复规划、状态和等待通知、文本协议、探针及版本源。按用户要求采用目录式提案。主文和所有链接的同目录规则作为一份提案共同确认和归档。

## 0. 摘要

Agent 遇到问题时，应能分清已发生的事实和下一步建议。选用五种恢复意图，只有 check 可附完整信息查询。status 可以等待同一事实变化，已等过不再建议重复等。按工具逐项决定何时省略，不增加自动重试、自动采集或自动重放。以下为交给另一会话的实施说明，用户确认后方可修改产品。

## 1. 问题

### 1.1 现象与代价

抽象 P/O 需要调用方重新确定对象；同一错误码在不同阶段需要不同处理。首响已有图时重复取图会增加一次设备访问，历史查询盲目 observe 还可能替换当前 O。busy 后连续即时查询没有等待边界。此处只描述可到达路径，不推算频率。

### 1.2 证据链

- internal/protocol/responses.go:918、internal/engine/recovery.go:57–410、internal/mcp/result_text.go:2031–2336 分别定义旧对象、规划入口、在文本侧猜具体引用。探针 scripts/mcp-probe/result_semantics.go:627–714 还要再次判断。
- internal/engine/operations.go:330–353 对图像工具直接清空，snap.go:425–444 未附首响建议；inspect.go:31–85 走无 P 错误出口；engine.go:1714–1739 回放旧建议。只改公共映射覆盖不了这些通路。
- internal/httpapi/server.go:415–429、internal/client/client.go:218、internal/mcp/server.go:758 目前只传 reference；internal/engine/status.go:29–71 的自身查询与 :110–158 的显式查询续租语义有别。
- 各工具页列出其余入口。基线版本见 release/versions.json:2–5。分诊为公开契约取舍，沿用[结果分工指导](../../../agent-result-guidance.md)与[工程流程](../../../process.md)。无独立缺陷修复结论。

### 1.3 为什么直觉会出错

发布 O 不证明调用方收到了 O。等待超时不证明目标不成立。读图失败不证明重新读树有效。原 P 查询若已终结，重复查询不能把缺失的执行证据变成成功。Agent 身份相同也不证明任务相同。

## 2. 目标与非目标

所有工具有独立判据、反例及建议省略条件。只给当前最重要的一步，无法证明参数有效时不拼调用。保留现行自动恢复、所有执行权、错误与警告分层。暂不扩展公开状态字段，不重整 error.details、warnings、note，不增加查询历史、隐藏自动调用或设备探测。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 保持契约 | 只改说明 | 最小 | 引用推断和轮询继续分散 |
| R2 补旧映射 | 扩充 entry 和错误码表 | 局部迁移 | 难表达核验目的、重放与待用户处理的区别 |
| R3 选用 | action + 可选 call/message，有限等待 | 全链路破坏性升级，需同步发布 | 依靠封闭校验、分支表和建议链测试控制漂移 |

等待选择请求级预算，不设按 Agent 累计次数。后者会把并发对话混在一起。保持默认立即查询。

## 4. 判据

**实施必读**：[公共字段、记号与优先级](contract.md) → [状态与重放](status.md) → [接入与投影](transport.md) → 本工具页。表中英文为建议字面量，记号只用于提案，不能上网线。每行均包含正向或省略断言。全局安全边界优先，专属行优先于同码通用映射。历史响应按 status 页重新校验。普通无异常成功不附建议。

| 入口 | 关注点 |
| --- | --- |
| [start](start.md) | 自身会话、设备准入、首帧、创建不确定 |
| [status](status.md) | 三种查询、有限等待、历史事实 |
| [observe](observe.md) | 树与图的四种组合 |
| [inspect](inspect.md) | 历史补看、三种范围预算 |
| [snap](snap.md) | 全屏、区域、节点、严格重验 |
| [watch](watch.md) | 分镜专属失败与基础读图 |
| [wait_for](wait-for.md) | trigger、condition、quality、缺终帧 |
| [act](act/README.md) | [tap](act/tap.md)、[long_press](act/long-press.md)、[double_tap](act/double-tap.md)、[pinch](act/pinch.md)、[swipe](act/swipe.md)、[scroll](act/scroll.md)、[text](act/text.md)、[key](act/key.md) |
| [app](app/README.md) | [find](app/find.md)、[list](app/list.md)、[open](app/open.md)、[claim](app/claim.md)、[handoff](app/handoff.md)、[close](app/close.md)、[kill](app/kill.md) |
| [shell](shell.md) | 开始、终止、输出证据 |
| [keepalive](keepalive.md) | 显式租期覆盖 |
| [end](end.md) | 先撤权、借入保护与独立收尾 |
| [notify](notify.md) | 保存与队列、传输漏收 |
| [diagnose](diagnose.md) | 禁止递归恢复 |

## 5. 算法

```text
收到请求 → 严格接入；status 正预算按 status 页订阅变化
业务按原入口执行 → 原有提交/冻结决定执行、会话、观察和收尾
取本次实际能交付的事实 + 锁内有界快照 → 工具决策 → 检查归属和组合 → 输出至多一步
重复 P / status(P) → 原事实 + 当前快照重新规划，不重采、不重派发
服务结果缺失 → 仅适配器按 transport 页兜底
```

建议引入内部 recoveryFacts：工具/分支、首响或重放、phase/outcome/错误级别、是否认领和跨派发、会话及显示代次、阻塞 P、当前有效 O 与发布 O 的关系、交付树图/等待判据、原选择种类、已有受控失败来源。只持必要枚举、布尔、数值及已校验 ID。新 O 的候选不得保存在重放快照。不能依靠结构化结果之外的原始字符串。原实现未保留足够的历史细节时采用保守省略或文字核验，不补采。

## 6. 实现方案

### 6.1 接口与文件

| 所有者 | 独占文件与交接 |
| --- | --- |
| 集成人 | internal/engine/recovery.go、operations.go、engine.go、text_recovery.go、ui_execution.go、retirement.go 及统一测试夹具。先定快照、只读 planner、首响与重放投影；迁移旧属性引用，禁保留两套决定权 |
| 协议 | internal/protocol 下请求、响应、校验、错误投影、编解码与负测。先给其他人固定 Recovery、RecoveryCall、StatusRequest 和构造器签名 |
| 等待 | status.go 与新增状态等待文件，HTTP/client/MCP 入口改动由对应适配负责人合入；共享状态变化通知点提交给集成人 |
| 工具 | 每个工具或子分支各写独有 `recovery_<tool>[_<kind>].go` 和同名测试。父入口统一接线。snap/watch 共用 snap.go，wait_for/act.wait_for 共用采集，分别只指定一人改共享路径 |
| 适配与探针 | HTTP、client、MCP、scripts/mcp-probe 分别独占各自目录；具体路径和规范样例见 transport 页 |

旧调用点清查范围含生产与测试。搜 RecoveryEntry、RecoveryReference、RecoveryCause、RecoveryInput、recoveryReplay、.Recovery、adapterRecovery、resolveRecoveryReference、entry=、status schema。保留仍用于独立业务事实的枚举。禁止批量把旧断言改成非空检查。分支作者须列出命中出口及不可达项证据。

### 6.2 配置与取值

status 上限 5000ms 以限制单次查询占用；建议自身 3000ms、操作 5000ms。message 最多 192 字节，受控常量。无新增用户配置。手改版本仅 release/versions.json，拟 0.112.0 / 81 / 118；基线变化时由发布负责人核对递增，执行 scripts/generate-version.ps1 和 -Check。

### 6.3 日志与可观测性

不新增日志键、原始恢复对象或请求副本。保持白名单与 stdout 限制。测试以计数器和内存断言检查调用数量，不打印树、图、正文、命令、凭据或原始响应。

### 6.4 与既有不变式的关系

| 不变式 | 约束 |
| --- | --- |
| STOP 与短锁 | 等待不占工位，锁内不等通知或 I/O，先撤权再唤醒 |
| 单向 O/P | recovery 不能认领、归还、自动执行或修改派发证据 |
| 严格接入 | 不放宽 required、类型、重复键和显式 null |
| 数据边界 | 不新增账本字段、执行权、已读通道或消息副本 |

### 6.5 契约与文档影响

实施后同步 docs/interface.md、architecture.md、mcp.md、client.md、control-protocol.md、integration.md、runbook.md、release.md 及实际命中引用的其他正式文档。核对仓库内 Skill、服务发现描述、工具指纹、版本头、旧 contract_mismatch、文本例子和探针。另走独立只读正式文档审计。

## 7. 预期效果与能力边界

### 7.1 能治什么

完整引用可直接查询，已等待请求不推荐相同等待。树图降级有方向，旧 P 无法诱导重放副作用。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 旧截图、过期树或丢失的执行证据 | 建议不制造历史材料 |
| 使用者自行无限轮询、建议发出后现场变化 | 协议无法控制后续行为或预留权限 |
| 未知故障能否立刻恢复 | 不加采集、瞬态分类探测或自动重试 |

### 7.3 成本

增加受控小对象、等待者的上下文、定时器和唤醒开销。每次显式等待最多 5 秒预算。多等待者广播需测取消、并发和释放。工具目录、客户端与文本解析器需要同步迁移。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| 每个工具表每行及父页公共分支 | 比较完整 action/call/arguments/message 或严格省略；复核 HTTP 状态、outcome、树图、O/P、副作用计数 |
| 反向对照 | 基线拒绝合法 status.wait_ms、旧解析器不识别新对象、只读图错误无建议；新断言能发现删除相应实现的回退 |
| 并发与接入 | status 页时序，含真实请求重叠、FIFO 交接、交付容量不足、出队重验、STOP、断连。无死锁、丢唤醒、附加租期或迟到发布 |
| 跨工具与多模式 | contract 页三条链和 transport 页负例；text/structured/both 等价、探针解析无 fallback、旧字段零输出 |

使用 Go 1.27、GOEXPERIMENT=jsonv2。先定向验证改动，收敛后由实施主代理集中执行 ./scripts/test-nonengine.ps1 和 ./scripts/test-engine.ps1。按仓库构建约束检查 linux/arm64、CGO_ENABLED=0 的 go build ./...，探针如不在脚本范围单独测其包。不得反复重跑碰结果。

### 8.2 实机/系统级

尚未执行。实施主代理按[发布说明](../../../../docs/release.md)用同一干净源码提交执行 ./scripts/build-release.ps1，./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json。确认版本、签名、大小、哈希、提交及目录指纹，adb -s 指定设备 install -r build/release/control.apk 单 APK 覆盖，保留私有数据。严禁卸载清库。启动控制 App 后核对服务与 MCP。

执行 ./scripts/build-host-tools.ps1 替换 Windows build/mcp-probe.exe，./scripts/build-host-tools.ps1 -VerifyOnly 核验主机清单和两端一致性。按[运行手册](../../../../docs/runbook.md)核对设备和转发归属，adb -s 同一序列号 forward tcp:18881 tcp:18880 和 tcp:18883 tcp:18882。按 AGENTS.md 第 26 条读取对应手机密钥，仓库外临时私有配置用后删除，独立启动新探针验证手机 HTTP MCP。依赖方配置和重连由用户处理。

最小实机闭环：空闲 status 即返；start 后同 Agent 再 start 得到旧 P 的 observe 建议，核对实际参数；合法 O 配不存在的 ref 走 inspect/snap revise；在独立测试会话通过 HTTP `X-Mobile-Use-Operation` 预分配独立 P 发起短 wait_for，确认 running 后用同一 Agent 的第二条连接对该 P 调带等待 status，验证早退和短时到期无自循环；等待中用户 STOP 立即撤权。用无副作用测试界面验证至少一条 act 静态拒绝不消费 O、一次正常超时交付 O 无建议、一次 app 查询及 end 收尾。核对 HTTP JSON 与独立 MCP 输出。未实测分支逐项标为单测或未测，不强制制造存储损坏、丢失权限或破坏性任务。

### 8.3 记录

写 maintenance/verification/agent-recovery.md，记录源码 hash、环境、命令、结果、证据层级、未执行理由、审阅取舍。分开记录磁盘替换、独立进程、依赖方切换。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 用户已认可方向 | 五意图、只有 check 可带信息调用、有限等待与反循环、前七项工具页（start 至 wait_for）讨论方向、不新增状态字段或自动恢复 |
| 草案选定供复核 | 5 秒上限、正 wait_ms 不推荐重复等待、封闭调用子集、英文文案、保留 v4 外壳、其他工具和传输按各页默认方案 |

### 9.2 未决

用户在实施前统一确认整份目录，重点复核未逐项讨论的 act/app、其余工具与接入规则、版本及等待参数。未确认不实施。此处不将审阅意见当作用户确认。

## 10. 实施顺序

1. 对齐基线和版本，先跑针对旧行为的反向对照，再由协议及集成人确定字段、函数签名、固定样例和共享文件所有权。
2. 协议稳定后，并行开发 status 等待、各工具纯判据和适配器。分支实现者先读 §4 指定的三页及父页，交付分支测试及文件清单；共享入口一次接线，不同时修改公用模块。集成人复核迟到、取消、重放和跨工具建议链。
3. 同步正式文档和版本，执行定向测试、独立只读文档审计及修正复检。实施主代理完成 §8.1 全量检查，提交实现，提交说明含审计结论。
4. 同一实现提交核验手机清单、单 APK 覆盖安装、最小实机闭环、构建替换并核验 Windows 探针、双转发独立验证。依赖方重连由用户处理。
5. 写验证记录。先有实现提交再另提交归档，补 §11、实现 hash、差异及理由，整目录移到 implemented/agent-recovery/ 并重写外部相对链接。未完成的交付逐项如实记录。

## 11. 实现结果（归档时补写）

### 11.1 已落地

- 实现提交：`ad46dc6a64787c18a818b4a6c461f5c48084c279`（`0.112.0` / 契约 `81` / `android_version_code` `118`，仅手改 `release/versions.json` 并由 `scripts/generate-version.ps1` 同步生成物）。
- 完整落地新 `Recovery`（`{action, call?, message?}`、5 动作封闭集合、仅 `check` 可携封闭只读 `call`、1–192 字节受控 ASCII 文案、生产不输出 `retry`、保留独立 `status(O)` `input_state`）、`status.wait_ms`（`0–5000` 精确整数字面量、`O` + 正 `wait_ms` 返 `422`、单阶段有限等待与反自循环）以及全部 14 工具、8 `act` 子分支、7 `app` 子分支与 `status` 三视图动态规划。
- 同步 `internal/protocol`、`internal/imaging`、`internal/engine`、`internal/httpapi`、`internal/client`、`internal/mcp`（14 工具目录指纹 `04b901ff230f93b29c574ae0e6b575ef284803d00cfe1ec6e87cfb9bc4ca0026`、`result v4` 规范文本行）、`scripts/mcp-probe`、`eval/`（发现摘要 `49783ef5…`）及 11 份正式文档（独立只读文档审计复检 `CLEAN`）。
- 全量测试通过：`./scripts/generate-version.ps1 -Check`、`./scripts/test-nonengine.ps1`（21/21 包含 `scripts/mcp-probe`）、`./scripts/test-engine.ps1`（16/16 组、1,329 顶层用例，91.7s）、`GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` 及 `eval/tests`（85 passed）。
- 基于干净提交 `ad46dc6` 完成手机发布构建与清单核验（`control.apk` `a2c2e771…`、`25,677,192 B`）、Redmi K80（`17efb04a`，Android 16）单 APK 同签名保数据覆盖安装、Windows `build/mcp-probe.exe` 同源替换与主机清单核验（`fdc48c51…`）、独立探针 `http-remote`（`both`/`text`/`structured`）与 `p-recovery` 全部 `RESULT PASS`，以及 HTTP 与手机 HTTP MCP 最小实机闭环（含预分配 `P` 并发 `wait_for` 早退与短时到期反自循环、`end` `pending→complete` 等待、空屏 `wait_for→snap` 首响/回放与 `text`/`structured` 逐项核对）。详见[验证记录](../../../verification/agent-recovery.md)。

### 11.2 与提案不同或未执行

- **草案独立审阅取舍（实施前）**：采纳冻结 shell 不自查、取消投影清理、历史 P 区分与等待文字退路、短等待不得直接升级 user，分别避免无进展查询、失效引用及误报；采纳自身/他人会话分流、FIFO 和树图双失败优先、预分配 P 的实机并发及文件模板排版建议，以及复检关于同一暂态不足 3000ms 的固定文案建议。
- **实现细节调整（不改变对外契约）**：
  1. `status(wait_ms>0)` 唤醒机制由单共享关闭通道改为每等待者独立缓冲通知通道集合 `statusWaiters`（`internal/engine/engine.go`、`status_wait.go`）：全量引擎测试暴露共享通道在 `testing/synctest` 跨 bubble `close` 触发运行时 fatal；改为每等待者自建 1 容量通道并在退出时注销，既保持多等待者全广播与无锁等待语义，又实现空闲零分配和 `synctest` 兼容。
  2. `act` 静态拒绝期分支信息写入 `op.rec.ActAction` 而非提前写入 `op.ActAction`（`internal/engine/act.go`、`recovery_facts.go`）：避免破坏 `scroll` 静态拒绝不记录 `ActAction` 的既有契约（`TestScrollDefensiveValidation` 及 `diagnose`/HUD/日志投影）。
- **三路独立只读实现审查（Gemini Helium High）取舍**：采纳并修正 13 项（含未接纳 `e.closed` 不被无关 `LiveUserStop` 覆写、只读队列/shell/UI 状态广播补全、`status(O)` 模式切换对齐、`partial`/`uncertain` `PublishedObsID` 记录、MCP 取消丢响与非 STOP 守卫、`app` 控制 App 目标 `revise`、`ImageCapUnavailable` 判定及 `snap` 输出超限门控）；不采纳/延后 3 项低优先级建议并留痕——不新增 `LiveManualExecAuth` 持久探测字段（遵守非目标边界，由 3000ms 预算耗尽升级兜底）、`end` `closed_before_admission` 不受无关 STOP 覆写（遵循 `end.md` 与无会话归属原则）、保留 `op.rec` 有界布尔标记供纯规划单测直接覆盖。
- **未在实机执行的项及理由**：
  1. `status(wait_ms>0)` 等待期间的**物理点击控制 App 停止按钮（STOP）**：本次发布与实机验证在定时无人值守窗口执行，未由人工现场操作手机屏幕，也未绕过或伪造控制端 STOP 通道；该路径已由 `status_wait_test.go` 多项并发撤权与 STOP 唤醒单测覆盖。
  2. 破坏性或难复现物理故障分支（存储损坏、丢失权限、跨设备断连等）：按提案 §8.2 不强制制造破坏性条件，均由单元测试覆盖。
  3. 外部 Agent 宿主的 MCP 配置刷新与重连：按 AGENTS.md 第 19 条由用户自行处理。

## 附：本提案不改变的事项

不改变其他工具的请求参数、O/P 单向消费、STOP、工作位与 FIFO 容量、自动恢复策略、设备采集算法、收尾时限、日志白名单及消息边界。
