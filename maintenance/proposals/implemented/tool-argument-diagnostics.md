# 提案：让 Agent 从一次参数拒绝定位字段并完成修正

状态：已实现并归档。实现提交 `fd57e813fb4b93e125aa59c809872b1549419b6a`，2026-12-26。§0–10 保留确认时的调查与计划；实际结果见 §11。

基线提交：`616b27da2c97e848d2cfa1a95949f7afb6ee5fd7`（分支 `master`，2026-12-26）。

适用范围：14 个公开工具的参数接入，包括直接 HTTP 请求体、进入 MCP 工具处理器的 arguments 及两者共享的协议校验。

影响范围：`internal/protocol`、`internal/httpapi`、`internal/mcp`、它们的测试、发布探针验证、正式接口与发布文档、共同版本源及生成文件。

契约（`/api/*` 字段与 `contract_version`）：改变。为参数接入的 `invalid_request` 定义必有的 `error.details.reason`、条件出现的 `field` 和可操作的 `message`。提升共同契约号。

文中行号、默认值与样本均以该提交为准。实现前若 HEAD 前进，重新核对工具目录、解码入口、既有错误码优先级、各路请求体限额与版本源。

## 0. 摘要

Agent 收到参数错误后，需要知道改哪里、改成哪种形状，以及是否涉及改变自己的操作意图。
由现有拒绝点生成一个受控原因、一条可安全定位的工具内路径和一句中文修正提示。HTTP 与 MCP 交付同一份错误事实。单错样本按提示修正一次即可通过参数接入，多错样本每次给出稳定的主因。

## 1. 问题

### 1.1 现象与代价

`notify` 使用旧键 `body` 和使用数值型 `message` 都会收到“请求参数不符合工具契约”。前者要改键，后者要改值的类型。仓库早期的[通知提案](notify-title-message-and-queued/README.md)记录过字段误用导致的额外 1–2 次尝试。这个数字只适用于该记录，当前所有工具的线上发生率未知。

在 Windows、Go 1.27.1、`GOEXPERIMENT=jsonv2` 下，以仓库外的临时 `go test -overlay` 调用 14 个现行 `Decode*`，观察 53 份合成请求。6 份通过解码，1 份返回既有 `unsupported_key`，46 份返回 `422 invalid_request`。后者中 17 份的消息是上述通用句，4 份带 `field`，0 份带 `reason`。这是刻意选取的诊断样本，不是生产频率。另运行 `go test ./internal/httpapi ./internal/mcp -run '^(TestEveryAPIRouteRejectsStrictAdmissionViolations|TestStrictAdmission)$' -count=1`，两包通过。这些基线测试证明现行拒绝路径，不证明拟议提示已经可用。

### 1.2 证据链

**从哪个入口返回。** HTTP 路由在 `internal/httpapi/server.go:135` 注册；各处理器先限流读取、再调用协议解码器，例见 `:524`，失败在 `:833` 生成公开 Result。MCP 用 SDK 原始处理器（`internal/mcp/server.go:86`），未传 arguments 时按 `{}` 处理（`:734`）；`prepareCall` 按工具调用解码器（`:743`），`run` 在分配工作 P 之前交付接入错误（`:193`）。`apiErr.Public()` 保留 details（`internal/protocol/errors.go:75`）。文本投影已经显示紧凑 details（`internal/mcp/result_text.go:1947`），结构化错误经过 `internal/protocol/decode_response.go:136`。故接入拒绝可以在源头丰富，一份事实供各模式读取。

**信息在哪里丢失。** `decodeStrict` 分存在性与类型两次解码，`invalidDecode` 丢掉失败类别和位置，`checkNulls` 遍历 map 值时丢掉字段名（`internal/protocol/requests.go:1600–1633`）。`inspect/wait_for` 走另一套 `Decode`、`member[T]` 和内层子文档解码（`internal/protocol/query.go:187,223,271`，`decode_response.go:40`）。正则分支自行填相对路径，外层复用时直接返回（`requests.go:846,1100`）。例如同一个非法正则在 standalone 和 `act.wait_for` 下都回 `field=target.text`。部分语义校验合并了不同原因，如 `snap` 的节点编号、引用种类和选区互斥（`requests.go:128`）。

**逐工具盘点。** 下表的“反例”均为合成输入的关键片段，未列出的前置参数取合法值。行号指向当前协议代码；HTTP 与 MCP 目录另可对照 [HTTP 接入用例](../../../internal/httpapi/admission_test.go) 和 [MCP 工具目录](../../../internal/mcp/schema.go)。

| 工具 | 接入形状与分支 | 调查中的反例或对照；实施要区分的事实 | 源码 |
| --- | --- | --- | --- |
| start | 空对象 | 多一个键、HTTP 空体、尾随第二个值都会落通用句；合法修正为单一 `{}` | `requests.go:772` |
| status | 可省略 `reference`，提供时走 O/P 形状检查 | `null` 与省略有不同结果；提示可给“省略以查当前状态” | `requests.go:781,1587` |
| diagnose | 可省略 `reference` | 数字得到通用句；有意省略表示查自身近期记录 | `surface.go:504` |
| observe | 必填 `reference`，可选 `full/image/wait_ms` | `image/full` 同为 null 时目前没有字段；`wait_ms` 允许整数 0–10000，区分类型与范围 | `requests.go:804` |
| end | 必填 `reference`，可选布尔 `allow_borrowed` | 字符串 `"false"`；修正应能保留 false 意图 | `requests.go:1020` |
| keepalive | 必填 `reference`，可选 `duration_minutes` | 0 越界；5–120 整数分钟，省略取 30 | `surface.go:162,472` |
| shell | 必填 `reference/command`，可选 `root/timeout_s` | 旧键 `timeout`、秒数越界、空命令、NUL、超 4096 码点；`timeout_s` 为 1–900，默认 60 | `surface.go:133,422` |
| notify | 必填字符串 `title/message` | 未知字段、类型、缺失、null、全空白和超长的修法不同；分别上限 128/4096 码点 | `surface.go:386` |
| snap | `reference`；整屏、预设、四整数矩形或 `node`；可选 `strict` | `region[1]` 错形与矩形长度错应分开；显式 `strict=false` 也要求 node；节点及矩形要求 O。屏幕内几何判定另归引擎 | `requests.go:121,171,929` |
| watch | `reference`，可选 `fps/frames` | `frames:"6"` 报通用句；fps 在 0.5/1/2 中选择，frames 为 2–12 整数。对应嵌套位置见 act | `requests.go:211,223,977,1124` |
| inspect | 必填 O；整树、单 `ref` 或 `target` 查询；可带 `state` | `ref+target` 冲突；`state.enabled:"false"` 应定位叶子；空串可作为 `state.value` 条件，布尔 false 是有效要求 | `query.go:41,97,187,223` |
| wait_for | `reference/timeout_s`；可选 `target/state/until/stable/full/image` | 单独调用缺时限，`stable=true` 时 1 秒过短；类型、依赖、正则语法/零宽/编译预算应各有修法。时限 1–40 秒，稳定分支至少 2 秒 | `query.go:166,247,271`，`requests.go:846` |
| act | `reference/operation`；可选 `image/watch/wait_for` | 缺 type 目前提示“不支持”；嵌套路径须带 `operation./watch./wait_for.`。独立 wait 要求时限，嵌套 `wait_for:{}` 合法且默认 5 秒；`watch` 与 `wait_for`、`image=true` 分别互斥 | `requests.go:1050,1124,1203`，`query.go:142` |
| app | `kind` 必填；9 个声明成员共享，不同 kind 取不同生效成员 | `list` 缺引用已有 `field=reference`。非生效成员也校验形状，形状合法时可忽略；query 数组仅 find 接受 | `surface.go:175,208,331,349,362` |

**分支与共享子对象。** 八种 act 动作均已取样。tap/long_press 接受 ref 或坐标，bubble 限 ref；text 的空串有效，submit_ref 依赖显式有效的 auto_submit=true；swipe 是两个不同坐标点与可选毫秒数；scroll 是 container 与上下左右方向及滚动量；key 有按键与有序归一化的修饰键；double_tap 限坐标；pinch 限坐标且方向、幅度各有自己的枚举。八个分支的已知异支字段应指到多余成员。区分 `operation.from.x`、`operation.target.x`、`operation.container.x`。键名/修饰键值不支持已有 `unsupported_key`；其中“重复修饰键优先于未知修饰键”的现有判据见 `requests.go:710–740,1237–1423,1518–1584`。

app.find 的 query 可以是字符串或 1–16 项非空白字符串数组，每项最多 256 码点；list 有 scope/app 筛选，open 限 `target.app`，claim/handoff/close/kill 均可用 task_id 或 app 二选一，后三者各有独有布尔选项。七个 kind 均已取样。实测 `find` 附无效枚举的闲置 scope 和形状正确但内容无效的闲置 target 可通过；该 target 的 task_id 若改为字符串则拒绝。不能复用 act 的跨分支成员拒绝规则。详见 `surface.go:191–383` 及[现行接口](../../../docs/interface.md#post-apiapp)。

**其他同码出口。** HTTP 业务体有不同字节上限（`internal/httpapi/server.go:397–684,804`），app 解码器另有 8 KiB 入口门禁（`surface.go:61,208`）。Go 客户端主动构造请求时，部分 Encode 错误会被改写成通用句（`internal/protocol/encode.go:218`，`internal/client/client.go:273`）；MCP 无服务结果时另走本地错误投影（`internal/mcp/server.go:534,614`）。引擎在已经登记 P 后也可能因设备事实返回相同大码，例如行动时屏幕信息无效（`internal/engine/act.go:85,707`）。单凭错误码无法判定是工具参数错。

### 1.3 为什么直觉会出错

错误字符串和 JSON Pointer 都可能含任意调用方键名；未知键本身就可能是正文。直接暴露解析器错误会把这类输入送到 Agent，HTTP 还会把公开 field 送入日志（`internal/httpapi/server.go:282,825`）。另一方面，笼统提示“省略字段”对必填成员无效，笼统提示“打开开关”可能让一次纯文字输入意外提交。

## 2. 目标与非目标

覆盖已到达 14 个公开工具的参数拒绝。保留原有接受集合、HTTP 状态、专有码、O/P 和设备执行语义；只丰富由入参引起的 `invalid_request`。MCP 整个 JSON-RPC 消息的解析、工具名、鉴权、版本、结果模式头、HTTP 方法、连接读取失败、操作编号头、控制同步/STOP、维护端点及仅 Go 调用方能构造的无效内部状态均在边界外。引擎的会话、引用归属、屏幕、目标能力和授权判据继续由引擎决定。只有成功解码的调用才可能走到这些判据。

## 3. 路线对比

| 路线 | 做法 | 代价与失败模式 |
| --- | --- | --- |
| R1 | 给几个常见错误补中文句子 | 改动小；新工具和嵌套调用仍缺字段，机器调用方只能猜文案。 |
| R2（选择） | 在原接入点保留原因和位置，复用同一错误投影 | 须覆盖两族解码器、子对象和分支优先级；有明确的全工具回归入口。 |
| R3 | 从 Schema 单独校验并汇总所有问题 | 多一次约束维护；app 非生效字段、正则预算和已有专有码难以等价；错分支可派生一串误导错误。 |

## 4. 判据

`error.code=invalid_request`。参数诊断必含一个 `details.reason`；能定位的 `details.field` 为相对于**工具参数根对象**的规范路径。对象段只取本工具该位置声明的名称，点号连接；数组下标从 0 起，取实际数组位置，如 `query[1]`、`operation.modifiers[1]`。超出长度上限指数组本身。相互排斥的对等选项用共同父对象（根则省略 field），依赖问题指需要调整的成员；中文同时写明两方。字段缺失时可指缺失的已声明字段。路径不带工具名、JSON-RPC 外壳、调用方未知键或请求值。

| 受控 reason | 适用情形与提示内容 |
| --- | --- |
| `invalid_json`、`expected_object`、`trailing_value` | 缺少或截断 JSON、完整根值非对象、首个完整值后另有完整 JSON 值。提示发送单个有效对象；空体提示该工具的最小形状。尾部非法碎片归 invalid_json。 |
| `body_too_large` | 仅已有工具请求体上限触发。省略 field，提示当前入口允许的字节数及缩减请求；不推导哪个字段过长。 |
| `unknown_field`、`field_case`、`duplicate_field` | 未知键指最近已知父对象，提示该位置适用的公开成员；仅 ASCII 大小写变体与已知名唯一对应时给规范字段；重复已知键给该字段并提示只保留一次。 |
| `missing_field`、`null_not_allowed`、`wrong_type` | 分别提示补哪个字段、应省略还是必须提供值、需要的 JSON 类型与单位。整数成员的字符串或带小数点/指数的数字按现行整数编码给出修正。 |
| `invalid_enum`、`out_of_range`、`invalid_format`、`empty_value` | 提示当前分支可用的枚举、闭区间与单位、合法形状或非空要求。编号只说形状和用途；空白串、空对象按该字段已生效的规则处理。 |
| `invalid_length`、`duplicate_item` | 字符串码点、数组项数、固定矩形长度分清单位；重复项定位第二次出现的位置，提示去重。 |
| `field_not_allowed`、`conflicting_fields`、`requires_field_value` | 已声明但该分支禁止的成员、不可同存或按规则必须不同的选项、缺前置字段或条件。当前分支有两种合法选择且均缺失时取 missing_field，定位已知父对象。如仅有一种合法选择则定位该叶子。 |
| `invalid_regex`、`regex_empty_match`、`regex_too_complex` | 指实际的 text 路径，分别提示合法 RE2 写法、至少消费一个字符、简化以满足编译限制。 |

现有 `limit/limit_ms/limit_s/allowed_kinds/allowed_scopes` 等事实及含义保留。已有路径在嵌套处可被校正，这是可见契约变化。枚举归属于本错误码，调用方按 code 和 reason 联合解释。`message` 是受控中文模板，参数只能来自合法路径、现有规则常量与封闭词表。数值范围、选择项或布尔依赖直接写进句子，无需新增 hint 字段。

| 关键输入 | reason / field | 给 Agent 的提示示例 |
| --- | --- | --- |
| notify 用旧键传正文 | unknown_field / 省略 | notify 只接受 title 和 message，请将通知正文放在 message。 |
| act 的 watch.frames 是字符串 | wrong_type / `watch.frames` | watch.frames 请传 2–12 的整数，例如 6。 |
| act 的 text 未启用提交却带 submit_ref | requires_field_value / `operation.submit_ref` | 仅输入文字请移除 operation.submit_ref；确需提交时才将 operation.auto_submit 设为 true。 |
| app.find 的 query 第二项为 null | null_not_allowed / `query[1]` | query[1] 请传非空白字符串，或移除该项并保留 1–16 项。 |
| app.open 的 target 是空对象 | missing_field / `target.app` | open 的 target 请提供 app，值为要打开的应用包名。 |
| app.open 同时提供合法 target.app 和 target.task_id | field_not_allowed / `target.task_id` | open 使用 target.app；请移除 target.task_id。 |
| app 仅将分支键写成 Kind | field_case / `kind` | 请把分支字段名改为小写 kind，保留原值。 |
| observe 同时将 full 和 image 设为 null | null_not_allowed / `full` | full 请传布尔值；使用默认值时省略该字段。 |

## 5. 算法

1. 保留现有接入顺序和成功路径。HTTP 工具请求体超过该路限额时在读限额处返回 body_too_large；控制与维护共用的读函数要保留原调用口径。MCP 只解释实际交给工具的 arguments。两者对同一形状校验给出同一结果；传输边界和既有体积预算按原入口执行。
2. 在现有规则的拒绝点区分存在、显式 null、类型、值域和组合。共享校验使用相对路径，调用者进入子对象/数组时累积路径；标量转换前保留 token 类型及存在性。对已知字段以类型化错误、位置和本地声明生成诊断。Go 标准库可识别 `json.ErrUnknownName`、`jsontext.ErrDuplicateName`、`SemanticError/SyntacticError.JSONPointer`（Go 1.27.1，`src/encoding/json/v2/errors.go:25,76`、`jsontext/errors.go:50`）。不得解析 err.Error() 文案或直接输出 Pointer。局部 Decode 的指针由外层加前缀；已经是全路径的指针只转换一次。
3. 在基线原本返回 invalid_request 的路径内选择主因。先处理体积与 JSON 字节流；无法形成无重复键的单对象时按读取顺序返回首个阻断解析的问题。对可解析对象，先识别分支选择器（若存在 operation 对象先检查 type；app 先检查 kind）。判为缺失之前检查 ASCII 大小写：唯一变体提示改为规范名，规范名和变体并存则提示保留规范名、移除变体；多个变体归并为“只保留一个规范名”，均用 field_case。再看其他未知/大小写成员、当前分支禁止的成员，然后看字段缺失、null、类型、值域、组合依赖。相同层级按规范字段路径字典序、数组下标数值序，未知键只比较安全父路径，不按其内容生成提示。同位置同优先级适用多条具体规则时沿现有领域检查次序。保留专有码的既有优先判定，如修饰键重复与未知值混合的例子。同一原始输入总是同一主因；可解析且错误码相同的对象仅交换成员顺序，主因相同。
4. 快速解码已经拒绝、但只保留了首个线序错误时，可在**失败路径**用 jsontext 有界读取原对象，供相同父路径排序、判别根类型/尾随值及恢复子成员位置。只检查既有声明和规则，复用校验函数。无需对成功请求再跑 Schema，也无需持有全部错误列表；保留当前排名最前的候选即可。无法再向下定位时用可靠父路径和具体的规则提示。
5. 从同一诊断构造 `protocol.APIError`。成功请求继续沿原客户端、引擎、设备路径。MCP 经预解码后应检查可由合法解码对象触发的本地编码拒绝；若存在则在该拒绝点保留受控诊断并透过 client/MCP 传回。区分本地 P 与服务端登记，不补造服务 Result。已由服务端产生的 P、outcome 或 recovery 原样传递。接入过程未持引擎锁，无设备等待、自动重试或新超时。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 变更落点 |
| --- | --- |
| `internal/protocol/errors.go` 及包内参数诊断函数 | 构造受控原因、受限路径与模板。只对工具接入使用。 |
| `internal/protocol/requests.go`、`surface.go`、`query.go` | 覆盖 §1.2 各解码族、八动作、七 kind。复用原常量及分支规则。区分入参专用逻辑与 `DecodeAppSync`、响应解码共用的 helper。 |
| `internal/httpapi/server.go`、`internal/mcp/server.go`、`result_text.go` | HTTP 工具体积出口；核对服务错误及 MCP 本地错误交付；用现有投影验证三种模式。 |
| `internal/protocol/encode.go`、`internal/client/{client,errors}.go` | 做 Decode→Encode→适配器交叉核查；仅对公开工具可触发的本地丢失路径补传递。程序私有调用选项、nil context 和仅由手工拼 Go 结构产生的无效组合单列对照。 |
| `internal/{protocol,httpapi,mcp}/*_test.go`、必要的 client 测试 | 按 §8 建立原因、路径、文案修法与成功对照。 |

### 6.2 配置与取值

固定按共同契约发布原因、路径语法及优先级；沿用各工具的有效范围、默认值、正则和大小预算。没有用户配置。错误消息列举合法成员须取当前对象或有效分支的小范围词表；对当前分支未生效但须过形状校验的 app 字段，文案可提示移除该字段。

### 6.3 日志与可观测性

HTTP 现有日志会取 `details.field`，MCP 的 `mcp.tool` 当前取 code（`internal/httpapi/server.go:282,769,825`，`internal/mcp/server.go:159–187`）。新增诊断只使用契约白名单成员和经数组上下文确认的下标。保留日志白名单，不记录提示全文、原始异常、未知键或输入值，不引入遥测事件。用同一敏感标记覆盖字段名和值的反向测试。

### 6.4 与既有不变式的关系

| 不变式 | 实施检查 |
| --- | --- |
| 原有接纳、专有码与工作归属 | 已接受的包仍接受；畸形参数仍在原阶段拒绝。以 snap 屏幕外几何、act 的 unsupported_key、app 闲置成员、act 解码接受 P 后的引擎事实作对照。 |
| STOP、短锁与单向 O | 参数诊断没有设备 I/O、派发、取位与认领。已有 P 的下游响应保留原有阶段事实。 |
| 私密正文、存在性、三态 | 保留省略、null、false、0、空串及数组的差别。只传受控说明与既有可公开事实。 |

### 6.5 契约与文档影响

实施时同步 [接口](../../../docs/interface.md)、[MCP](../../../docs/mcp.md)、[接入指南](../../../docs/integration.md) 和[发布](../../../docs/release.md)，检查客户端说明及仓库内明示当前版本的引用。工具名、请求 Schema 与描述没有改动理由，目录指纹应与基线一致。按 `docs/release.md:40`，本基线建议发行 `0.98.0`、共同契约 `72`、versionCode `104`；如版本已占用，按实施基线递增。只手改 [versions.json](../../../release/versions.json)，运行生成脚本并以 `-Check` 校验。

## 7. 预期效果与能力边界

### 7.1 能治什么

单处可纠正的入参错误，Agent 能看出字段位置、必要的输入形状与单位。多个错误逐次修正。具体提示指出哪种修改会主动提交或允许额外操作，调用方可按自己的原意选择。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 修正后收到会话、引用、权限或设备错误 | 参数通过只代表到达下一道判据；会话与设备事实由引擎持有。 |
| 用户把任意文本当作未知键，无法从错误里逐字看到它 | 仅能安全指到父对象并给出合法成员；多个完全陌生的键可共用相同诊断。 |
| 宿主本地 Schema 校验或 JSON-RPC 层先拒绝 | 工具处理器未收到 arguments；应用层无法交付该诊断。 |
| 一次更正后仍有另一处错误，或参数合法但不合用户意图 | 返回当前一个主因；不推测用户意图或执行修复。 |

### 7.3 成本

错误时可能额外扫描一次有界请求体，并增加短句和少量 JSON 字节。正确请求无需增加网络往返或完整二次校验。实施时比较典型 `act`、`app.find` 的成功及多错输入的耗时和分配；本调查没有给出延迟或线上重试率结论。

## 8. 验证计划

### 8.1 单元测试

| 组别 | 用例与可观察的通过条件 |
| --- | --- |
| 逐入口 | 对照真实 HTTP 路由及 MCP catalog，去重集合均为 14；每工具至少一组“非法→按提示只改该处→原解码器接纳”。覆盖本表 8 个 act 分支、7 个 app kind、嵌套/独立 watch 和 wait、inspect 三种形态。 |
| 原因覆盖 | 每个 §4 枚举至少一个正例；对每个公开参数拒绝点登记对应样本或可证同一共享分支，通用文案或缺 reason 的工具参数拒绝算失败。覆盖重复键、大小写、尾随、深层错类型、数组长度/下标、语法错、零宽和超预算正则。 |
| 等价与顺序 | 同一输入重复运行、交换可解析对象的键序、多个 null、无效 type 混其他错误、已知重复修饰键混未知值。检查单一主因及既有专有码；合法 false/0/空串、空嵌套 wait、app 闲置成员作为反向对照。 |
| 一次修正的分支对照 | 仅写 `Kind`、仅写 `operation.Type` 时更名即过；有规范名时去掉多余变体即过。`app.open` 空 target 补 `target.app`、合法包名旁多传 task_id 则移除该项；同样的空/双键 target 在 claim 仍提示两种合法选择。 |
| 路径与隐私 | 对同一 watch/查询分支分别走独立与嵌套入口；未知键含点、方括号、斜线、转义、长串或合成私密标记时只输出合法父路径。通知正文、命令、正则、输入与未知键标记在 HTTP 原始回包、MCP 可见输出和捕获日志均为零命中。 |
| 通道与时序 | 使用现有 `internal/httpapi/admission_test.go:129`、`internal/mcp/server_test.go:544` 夹具。HTTP 在正确鉴权/版本下检查 422、未触及引擎。MCP 本地预校验拒绝检查 isError、未分配 P、无上游调用；若已发出上游请求，按实际阶段检查。text/both 读 result v4，structured/both 读 structuredContent。对后端原已返回的业务错误另验 P/recovery；Go 接收服务 Result 保留 details。 |
| 码点合法、上游字节超限 | notify 用短标题和 4096 个四字节 Unicode 字符，正文通过 MCP 码点校验，重新编码后的 HTTP 体超过 16 KiB（`surface.go:413`，`internal/httpapi/server.go:632`）。直连 HTTP 返回 body_too_large、无结果 P；MCP 发一次上游请求、isError=true、同一 reason，按 `internal/mcp/server.go:208,549` 保留本地 P，两者均未登记服务端工作。缩短为 4000 个同类字符后以测试替身确认通过接入。 |
| 预算、隔离与反向对照 | 工具体积恰等于限额/多 1 字节，独立控制/维护入口保留原行为；HTTP 读取失败、405、MCP 外壳 400/413 不加虚假字段。将新诊断撤掉后，notify 类型 vs 未知键、act.wait_for 正则完整路径、数组 null 这三组回归必须失败。 |

### 8.2 实机/系统级

实现由主代理在干净实现提交构建手机单 APK（含 HTTP MCP），运行 `scripts/build-release.ps1`、`scripts/verify-manifest.ps1` 后同签名覆盖安装并保留私有数据。由同一提交运行 `scripts/build-host-tools.ps1`、再 `-VerifyOnly`，核对手机/主机清单的提交、版本、目录指纹和两个产物哈希，确认 Windows `build/mcp-probe.exe` 已替换。

核对目标手机、序列号和现有转发归属；建立指向同一设备的两条 ADB 转发（设备服务 18880、手机 HTTP MCP 18882）。按设备从用户级、再进程级读取对应测试令牌；探针私有配置放仓库外，用后删除。通过新探针独立进程核验手机 HTTP MCP 和清单。用经转发的 HTTP 与真实 MCP tools/call 对同一合成请求做最小闭环：`status(reference:null) → status({})` 可验证无需会话的单次修正；再以 `act` 含错误 `watch.frames` 验证深路径，单测覆盖其正确动作以避免为测诊断而派发输入。记录每个入口的错误码、原因、路径、是否通过接入以及独立进程结果。依赖 Agent 的配置与重连由用户处理。

### 8.3 记录

实施后写 `maintenance/verification/tool-argument-diagnostics.md`，区分协议单测、HTTP/MCP 夹具、手机实测、主机探针磁盘替换、独立运行及依赖方切换。按实际结果记录版本、环境、命令、样本覆盖和未测事项。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 用户已确认的方向 | 全部公开工具；多错稳定返回一个主因；受控 reason、可确定的路径、具体修正提示。 |
| 本稿待整体确认的细化 | 复用现有 details；数组实际下标与父路径回退；拒绝时才补诊断；保留旧专有码和工具分支判据；版本与交付见 §6.5、§8.2。 |
| 独立审阅取舍 | 采纳选择器大小写、open 唯一合法选择器和 notify 上游字节预算三项意见。前两项防止建议引发第二次参数错误，后一项区分本地分配 P 与服务端登记。相应规则及反向用例见 §4、§5、§8.1；实施验证记录留存处理结果。 |

### 9.2 未决

由用户在独立审阅收敛后确认本稿。发布号按实现时版本源复核，手机选择取决于实施时已确认的目标与转发归属。现阶段没有实机部署或变更行为验证。

## 10. 实施顺序

1. 用户确认提案后，用成对夹具固定当前接受集合和旧专有码，先记录新诊断断言的反向失败；完成逐拒绝点的覆盖表。
2. 实现共享诊断、结构错误与稳定选择，逐个移植 §1.2 中的解码入口、嵌套路径及其现有业务校验。
3. 核对两端与 Go 客户端的传递，检查日志边界，按 §8.1 验证，再更新正式文档和共同版本。交独立只读审计者审核所有涉及的 docs。
4. 代码与文档收敛后由主代理各运行一次 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`。审计收敛、测试通过后提交实现。
5. 同一实现提交完成 §8.2 的手机覆盖安装、最小实机闭环以及 Windows 探针替换与独立验证；依赖方切换单列。
6. 以实现提交 hash 归档提案，补 §11、审阅意见取舍与验证记录，单独提交归档。

## 11. 实现结果

### 11.1 已落地

实现提交 `fd57e813fb4b93e125aa59c809872b1549419b6a`。0.98.0 / 契约 72 / versionCode 104 同时交付手机 APK 和 Windows 探针。[验证记录](../../verification/tool-argument-diagnostics.md)列有两份产物的哈希、逐工具矩阵、基准测量和实机结果。

| 提案项 | 结果 |
| --- | --- |
| §4–5 原因、路径与稳定主因 | 14 个公开解码器均在原有拒绝路径交付诊断。受控原因覆盖语法、结构、值域、分支、依赖及正则。 |
| §6 通道与工作归属 | HTTP 和 MCP 共用协议错误。区分本地预检无 P 与已分配本地 P 后收到上游字节超限。合成隐私标记未出现在受检回包或日志。 |
| §8.1 逐工具验收 | 60 组单错及对应修正通过，含八种动作、七种 app kind。三组多错各两种键序、每种十次，主因稳定。两份全量 Go 脚本通过。 |
| §8.2 交付 | 手机和主机清单均验证通过。OnePlus PKR110 保数据覆盖安装，HTTP 与手机 MCP 对 14 工具逐项比对，实测 status 一次修正成功、observe 键序交换仍指向 full，Windows 新探针独立运行 smoke 通过。 |

### 11.2 与提案不同或未执行的部分、审阅取舍

- 具体落点采用各工具已有解码器加共享的拒绝诊断。原解码器保留接纳、规范化及专用错误码的决定权。MCP 和客户端原投影已能传递 details，三种模式和修正请求的规范编码往返检查通过，因此这些生产文件沿用原实现。
- 采纳提案审阅关于仅有大小写变体与两者并存区分、app.open 唯一选择器、notify 码点与上游字节预算的三项反馈。这些情况分别影响一次修正和 P 的解释。正式文档独立审计提出的消息位置、数组先判长度及专用错误码边界均已采纳，复检 clean。
- Windows 探针实际从限定当前用户、核验读取进程的一次性命名管道读取私有配置，避免把令牌写入磁盘。实机额外对 14 个工具各核对了拒绝样本。线上重试率、其他机型与依赖方重连均超出本次验证样本。

## 附：本提案不改变的事项

公开请求形状、专用执行错误码、现有工作归属、STOP、认领、重验与派发判据沿用正式契约。错误正文只经现有响应路径交付。
