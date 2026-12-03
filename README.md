# mobile-use-vnext

mobile-use-vnext 是一套运行在 Android 手机上的设备控制服务。正式签名的单 APK 包含
Java 控制 App（`com.mobileuse.vnext`）、Go 设备服务、Streamable HTTP MCP 适配器与固定
uiautomator 制品。控制 App 管理 Shizuku 授权和双 Go 进程，Go 引擎统一管理会话、观察、
操作授权与收尾。

- 发行版本 `0.51.0`，共同契约 `40`，Android versionCode `53`。版本定义见 [版本源](release/versions.json)。
- 手机需要 ARM64、Android 16（API 36）或更高版本，以及已启动并授权的 Shizuku。
- Go 模块为 `github.com/malyjacob/mobile-use-vnext`，工具链为 Go 1.27.1，启用 `GOEXPERIMENT=jsonv2`。

## 快速接入

1. 按 [发布与回退](docs/release.md) 核验正式 APK，安装或同签名覆盖安装 `control.apk`。
2. 启动 Shizuku，再打开「Mobile Use 控制」，授权 Shizuku 并启用停止通知。默认使用虚拟屏，
   切到主屏时在 App 中确认共享。Root（UID 0）和 Shell（UID 2000）均支持两种显示模式。
3. 在「接入信息」复制接入密钥，用同一密钥为裸 HTTP 或 Streamable HTTP MCP 配置
   `Authorization: Bearer <接入密钥>`。裸 HTTP 工具请求另带 `X-Mobile-Use-Contract: 40`。

| 入口 | 手机本机 | Windows 经 ADB 转发 |
| --- | --- | --- |
| 裸 HTTP | `http://127.0.0.1:18880/api/<tool>` | `http://127.0.0.1:18881/api/<tool>` |
| Streamable HTTP MCP | `http://127.0.0.1:18882/mcp` | `http://127.0.0.1:18883/mcp` |

```powershell
adb forward tcp:18881 tcp:18880
adb forward tcp:18883 tcp:18882
```

手机本机使用回环地址直接连接。发起 `start` 前通过 `status` 确认 `can_start=true`。
宿主配置、结果模式与错误恢复见 [Agent 接入指南](docs/integration.md)。停止操作、关闭后台及
组件故障处置见 [运行手册](docs/runbook.md)。

## 能力边界

- Agent 工具为 `POST /api/<tool>`，共 13 个：`start`/`status`/`observe`/`snap`/`wait_for`/
  `act`/`inspect`/`keepalive`/`end`/`app`/`notify`/`shell`/`diagnose`；`app` 以一个工具承载
  `find`/`list`/`open`/`claim`/`handoff`/`close`/`kill` 七个互斥 kind。逐项字段、错误码与
  空值规则见 [接口契约](docs/interface.md)。
- `observe`/`act`/`wait_for` 的 `image=true` 返回与本次观察同次采集的一张 JPEG 图片；图片
  元数据在 `observation.image`，HTTP 载体为 `observation.image.base64`。`snap` 单独读取当前屏
  的一张图片，成功只含 `operation_id` 与顶层 `image`，不读树、不发布观察。
- 默认观察树（`view=compact`）交付二元中心点几何：已交付的 `root` 与 `scroll` 为四元矩形，
  其余已交付节点为可见区域中心点 `[x,y]`；省略几何的节点包括无动作 `text`、匿名普通
  `view`/`group`，以及其余无动作节点中与父链最近交付矩形完全相同或裁屏后小于屏幕面积 1% 的
  节点。普通树还会剪除无标注非交互 `image` 叶、被祖先复合标签覆盖的纯被动 `text` 叶和
  `<=4px` 露边 `view` 细条，按裁剪后孩子的原顺序扁平化隐藏匿名容器（单子与多子一致）后再把无字
  可点击 `view` 的纯文本子叶合并为 `button`，去重 `input` 的重复标签/值并截短 `resource`
  尾名；清理因此变空的匿名容器。公开 label 仅在含固定零宽与占位码点时剔除这些码点并把残留
  连续空行折叠为单个换行，随后无条件去掉
  首尾空白（纯空白与 `U+00A0` 归空，内部非占位换行保留）；有动作、非 `input`、非 `context`
  节点中超过 250 个 Unicode 码点的 label 段前置截取前 250 个码点，并在 `resource=` 之后标记
  `truncated=true`；未超过的段不截断、不置位，无动作正文与 `input.value` 保留全文，被动文本
  提升为 `button` 的 label 也不再二次截断。同一候选
  的保号在静止页面上按纯装饰
  图子树识别等价静态图标容器并按真叶/图标容器分桶，透明匿名包装层限深穿透，列表回收与同
  坐标换卡仍分配新号。`inspect` 的 `detailed` 视图仍交付保留快照的全部节点、完整未截断的
  label 与已知四元矩形，节点定义不出现 `truncated`。
- 观察可带可选 `visual` 分类（`loading`、`image_heavy(<pct>%)`、`media_surface` 或
  `sparse_tree`）。`full` 给出本次非空分类；`delta` 始终保留 `loading` 和 `wait_for` 终帧的
  `sparse_tree`，其余同态分类省略。`act` 常规成功另可带 `tree_change`
  （`unchanged`/`detail_only`/`matched_base`）。服务按[观察契约](docs/interface.md#observation-与-quality)
  给出只读 `hint`（`snap`/`wait_for`）。普通树文本块为 `tree v5`。
- 控制端为 `POST /v1/control/sync|stop`；同步下发控制视图、当前工作与最近一步操作摘要、
  至多一条显示命令与未确认的 Agent 消息，独立 STOP 只绑定停止边界，见
  [控制端协议](docs/control-protocol.md)。控制视图只含受控动作、非敏感短标签、字符数与闭合
  结果枚举，不含输入正文、命令正文、受保护控件文本或原始坐标。
- `notify` 保存的消息通过控制同步进入 App 消息中心与系统通知；`notification.state=pending`
  只表示已保存入队，已读仅存在 App 本地，不回报 Agent。
- `cmd/device-mcp` 提供手机回环 Streamable HTTP，`internal/client` 提供 Go 客户端。
  见 [MCP 入口](docs/mcp.md)与 [Go 客户端](docs/client.md)。
  `text`/`both` 的结果文本是紧凑的 `result v4` 外壳：头行给 `ok`/`err`、调用编号与 outcome；
  观察合并为单行 `obs`；复合 text 另带 `text_input write=… submit=…`，写入已确认而提交确定
  未派发时 `outcome=partial` 并附新的 ready O；经零派发重验自动恢复并进入派发时另带
  `Result.auto_recovery`（仅覆盖 `tap`/`long_press`/`text`/`scroll` 四种 kind；`original_ref`/`recovered_ref` 按[接口契约 §2](docs/interface.md#2-结果分层与错误)条件出现，纯坐标省略；`strategy` 与 `attempts` 见同节）；静态自动解析与委托沿用静默语义，不写该字段；可读块沿用 `tree v5`、`inspect v3`、`shell v2`
  与 `timeline v1` 语法；`recovery` 行在可判定时直接给出精确 `O`/`P` 编号。`text` 按清单省略
  固定元信息，`structured` 的 `structuredContent` 保留完整 `Result` JSON。

## 目录

```text
cmd/device-service/     设备服务进程组装、进程锁、启动与退出
cmd/device-mcp/         手机 Streamable HTTP MCP 适配进程
internal/protocol/      公共数据、严格 JSON 接入、错误码与可读排版
internal/device/        原始设备事实类型（不执行 I/O、不持运行状态）
internal/treetext/      引擎与 MCP 共用的普通树 tree v5 文本编码
internal/observation/   公开树构造、保守保号、full/delta 计算与还原（纯算法）
internal/imaging/       等比缩小与单次 JPEG 编码（纯算法）
internal/engine/        唯一业务入口：会话、O/P、工作位置、STOP、收尾、恢复
internal/android/       Shizuku、u2 RPC、制品管理与受管执行链
internal/httpapi/       认证 HTTP 接入、/api/<tool>、控制端同步与最小 STOP
internal/client/        强类型 HTTP 客户端（发送前 P、结构化结果、图片字节）
internal/mcp/           13 工具注册/schema/结果投影、取消包装、HTTP 认证与 Origin
internal/store/         私有恢复账本与 Agent 消息文件（原子文件、单写者）
internal/eventlog/      有界事件/字段白名单日志
android-control/        Java 控制 App、Web 界面与构建入口
third_party/uiautomator/固定 JAR 输入/补丁/哈希/来源/许可证
release/versions.json   发行号、共同契约号与 Android versionCode 的唯一来源
scripts/                构建、清单核验、Windows 探针与测试入口
docs/                   正式文档
maintenance/            决策、验证记录、spike 与未决项
```

## 构建与发布

在同一干净提交的工作树构建并核验手机和 Windows 产物：

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

手机交付为 `build/release/control.apk` 和 `build/release/manifest.json`。Go 载荷面向
linux/arm64，构建禁用 CGO。Windows 交付为 `build/mcp-probe.exe` 和
`build/host-tools-manifest.json`。正式签名、SDK/JDK 与 Web 构建依赖见
[发布与回退](docs/release.md)。

核验通过后可执行 `adb install -r build/release/control.apk` 覆盖安装，保留 App 私有配置、
账本和消息。打开控制 App 后由它启动设备服务和 MCP。正式发布的独立探针通过双端口转发验证
手机 HTTP MCP，具体命令见 [运行手册](docs/runbook.md#6-windows-独立探针)。

## 测试

```powershell
./scripts/test-nonengine.ps1
./scripts/test-engine.ps1
./android-control/test.ps1
```

两份 Go 脚本分别覆盖非引擎包和引擎包。引擎顶层测试分六组并行运行，单组默认超时 20 分钟。
控制 App 脚本执行 JVM、TypeScript 和 Vitest 检查。手机行为以实机验证为准。

## 接口

Agent 工具（`POST /api/<tool>`，`Authorization: Bearer <接入密钥>`，
`X-Mobile-Use-Contract: 40`）：

| 工具 | 说明 |
| --- | --- |
| `start` | 请求体必须为 `{}`；创建/绑定目标屏幕并发布首个 full 观察；初始化、激活与首观察成功发布使用五分钟租期 |
| `status` | 无参数、`{"reference":"O…"}` 或 `{"reference":"P…"}`；只读查询 |
| `observe` | `reference`（O/P）；按服务端基线池返回 full 或 delta。当前基线跨度为 1–12，其他备用 full 为 1–10，采集龄 `< 180s`，池为 1 条当前基线加至多 4 条备用 full（容量 5）；合格候选按实际 `tree v5` 树块字节数取最短 delta，平手优先当前基线、再取较新修订，默认差分必须严格小于对应 full 的 80%；`observe(P)` 与 `full=true` 强制 full；`image=true` 附加本次图片 |
| `snap` | `reference`（O/P）；立即读取当前屏的一张图，不读树、不发布观察；成功只含 `operation_id` 与顶层 `image` |
| `wait_for` | `reference` + `timeout`（必填 1～40，`stable=true` 时至少 2）+ 可选 `query`/`absent_query`/`stable`/`full`/`image`；在唯一工作位上等待后发布一个新 `O` |
| `act` | `reference` + `operation`：`tap`、`long_press`、`swipe`（可选 `duration_ms`）、`scroll`（`container`/`direction`/`amount`）、`key`、`text`；`tap`/`long_press` 的 ref 目标按固定 4 级（含 3×3 网格）、2D 残余安全区、被动多命中三段定位，并可委托唯一同视口子容器；默认 `bubble=true` 时按视觉区锚定提升最近交互祖先或吸附唯一局部共位控件，目标自身可交互但缺本次动作且 `bubble=true` 时先向下委托唯一同视口子容器、绝不向上；`scroll` 的 `amount` 为闭合四档 `step`/`half`/`page`/`full`（可用跨度 15%/30%/60%/85%，注入 500/450/400/300ms，省略为 `page`，不接受 `duration_ms`）；支持双向同视口滚动栈、非滚动 ref 自动祖先提升、坐标最内层/回退/消歧与居中 3 轴线轨迹；内层自动委托仅限 `container.ref`：轴向不兼容时先回退兼容外层滚动祖先，均失败后仍试唯一轴向兼容内层容器（含同视口），内层也失败才返回首个规划错误（无规划错误则 `422 axis_mismatch`）；缺 `swipe` 的未禁用 `role=scroll` 与最近祖先缺 `swipe` 时向兼容祖先提升；非滚动 ref 仅在“无滚动祖先，或至少一个有效祖先仅因轴失配被跳过且无兼容祖先进入规划、且无最近祖先禁用/无几何硬拒”时，才在唯一内层容器覆盖目标至少 50% 面积时委托；同轴 3 轴轨迹兜底仍非同视口，遮挡过滤同样作用于内层委托；仍无解返回 `422 unsupported_node_action`（`reason=axis_mismatch` 等）；`act` 目标解析与规划类静态 422 使用 `invalid_target`/`unsupported_node_action`/`ambiguous_point`/`no_safe_point`/`no_safe_trajectory`，有候选时附统一 `candidates`；`422 text_target_uncertain`（`stage=target`、`reason=target_not_editable`）在有合法输入框候选时也附 `candidates`；无交互祖先且有屏内裁剪几何时可带 `target_center`，静态自动解析与委托不写 `Result.auto_recovery`；`text` 默认 `auto_submit=true`、`submit_ref="enter_key"`：`text(ref)` 的直接输入框目标要求 `role=input`、公开动作含 `text`、未禁用、非受保护与正面积几何（不要求 `tap`），包装壳/占位子/共位输入框按定向解析绑定唯一合法输入框（任一路径失败即硬停）且不绕过密码或禁用框，已聚焦零点击直写、未聚焦在目标子树内点按一次可证明的安全位置（可委托唯一同视口合法输入子框）；写入后 `0ms` 读回精确相等即完成，否则至多 3 次短退避只读读回（总上限约 1 秒，候选数变为 0 时至多一次严格的写后重新采集与读回），始终只写一次并要求全文精确相等；聚焦、写入、读回确认后至多一次 ENTER；`submit_ref="n…"` 写后点击提交按钮且失败不补发 ENTER；`auto_submit=false` 只写不提；`text_input` 报告 `write`/`submit`，`write=executed` 且提交确定未派发时 `outcome=partial` 并附新的 ready O；`image=true` 为后观察附图 |
| `inspect` | `reference` 可选 `node` 或 `query`；只读历史树 |
| `keepalive` | `reference`（O/P）+ 可选 `duration_minutes`（1～120，默认 2）；从应用时重设当前活动会话租期，可延长或缩短；普通活动仅按两分钟取最大值 |
| `end` | `reference`（O/P）；撤权并启动独立收尾 |
| `app` | `kind` + 七个分支；根对象与 `target` 嵌套对象严格封闭，七个 kind 都接受全部已声明顶层成员而只按生效成员处理（`find` 的 `query`；`list` 的 `reference`/`scope`/`app`；`open` 的 `target.app`；`claim`/`handoff`/`close`/`kill` 的 `target`；`handoff` 的 `restore_foreground`；`close` 的 `allow_borrowed`；`kill` 的 `allow_stop_playback`）；`find`/`list` 查询应用与 live task 且不消费 O，`open`/`claim`/`handoff`/`close` 管理会话窗口，`kill` 按 Android 用户对整个包执行一次 `force-stop` 并支持 `target.task_id` 或 `target.app` 两入口与关闭资格；引用字段统一为 `reference`，变更的终态定格摘要可由 `status(P)` 或重复 P 重放 |
| `notify` | `text`；保存一条 Agent 消息，经控制同步投递到 App 消息中心 |
| `shell` | `reference` + `command` + 可选 `root`/`timeout`（1–900 秒，省略 60）；受管命令沿用当前 Shizuku UID；`root=true` 要求 Root 模式；原 O 仍可用 |
| `diagnose` | 可选 `reference`；无参时优先查看当前未结束会话的有界记录，可返回 `error_counts` |

普通 `observe`、`wait_for(O)`、`act` 后观察与文本 `partial` 交付共享同一基线池选择。
`start`、`observe(P)`、`wait_for(P)`、`full=true` 与 app 变更后的强制 full 观察不参与全池选择；
`act` 重验失败交付只在原引用为 `full` O 时允许使用该次认领的 full，引用 delta O 时交付 full。

控制端（`POST /v1/control/sync|stop`，`Authorization: Bearer <control_token>`）：心跳同步
下发控制视图、未确认消息与至多一条显示命令；独立 STOP 只绑定停止边界、不等待清理。
`GET /health` 无认证，只表示进程可应答。

严格字段、错误码与空值规则见 [接口契约](docs/interface.md)；控制端协议细节见
[控制端协议](docs/control-protocol.md)；整组发布与回退见 [发布与回退](docs/release.md)。

## 边界

- Agent 已读、消息历史补取、优先级或定时投递不提供；消息按有界队列保存与投递。
- 历史图片补取、图片差异、裁剪/质量参数与第二套观察配置不提供。
- 覆盖安装或密钥轮换后，MCP 宿主需重新连接并刷新工具目录。

## 文档

- [架构](docs/architecture.md)：进程分层、唯一权威、O/P 生命周期、full/delta、图片附加材料、STOP 与收尾、恢复屏障、账本、消息与发布边界。
- [接口契约](docs/interface.md)：逐端点 JSON、空值规则、错误码、图片与工具支持范围。
- [Agent 接入指南](docs/integration.md)：主机/手机内宿主、HTTP 与 MCP、凭据、启动顺序与错误恢复。
- [运行手册](docs/runbook.md)：手机环境、部署/启动/停止、健康检查、消息中心、MCP 入口与常见故障。
- [手机侧运维](docs/phone-operations.md)：进程/文件/容量、重启、权限、凭据轮换、备份与手机侧故障处置。
- [控制端协议](docs/control-protocol.md)：同步、消息投递、显示命令、独立 STOP。
- [发布与回退](docs/release.md)：单一版本源、整组产物与清单、受控部署顺序、回退边界。
- [MCP 入口](docs/mcp.md)：Streamable HTTP、工具 schema、结果投影、取消与漏收边界。
- [Go 客户端](docs/client.md)：P、结构化错误、发现与图片字节。
- [工程决策](maintenance/decisions.md) 与 `maintenance/verification/`。

`docs/` 只写正式架构、现行契约与运行说明；提案、决策、验证记录和未决项放在
`maintenance/`。原始日志、节点树、截图、坐标与个人信息不入库。
