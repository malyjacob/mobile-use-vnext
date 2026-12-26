# 公开工具参数诊断验证记录

2026-12-26。实现提交 `fd57e813fb4b93e125aa59c809872b1549419b6a`，基线 `616b27da2c97e848d2cfa1a95949f7afb6ee5fd7`。发行版 0.98.0，契约 72，Android versionCode 104。[归档提案](../proposals/implemented/tool-argument-diagnostics.md) · [公开契约](../../docs/interface.md)。

## 1. 取舍和复现

现行契约允许不同参数错误共用一句通用文案。调查基线的 14 个解码器时，53 个刻意选取的输入中有 46 个返回 `invalid_request`，其中 4 个带字段，0 个带原因。提案 §1.2 记录了各工具的拒绝点与分支。此次按公开契约取舍实施。

先加协议成对用例，在旧解码器上执行 `go test ./internal/protocol -run '^TestArgument(Repair|StablePrimary)$' -count=1` 出现预期失败，包括 notify 未声明成员与正文类型、snap 矩形元素类型、嵌套等待正则路径、两个显式 null 的排序。实现后相同断言通过。Windows amd64，Go 1.27.1，Go 测试使用 `GOEXPERIMENT=jsonv2`。

## 2. 单错修正和多错选择

[协议用例](../../internal/protocol/argument_diagnostics_test.go)保存每组原请求、预期原因、路径、提示关键词和更正后的请求。60 组均通过。每组先检查原始拒绝，再让修正后的请求通过原工具解码、规范编码和再次解码。下表的修正验证发生在参数层。

| 工具 | 成对用例 | 涵盖的代表性拒绝 |
| --- | ---: | --- |
| start | 4 | 根对象、语法、尾随值、未知键 |
| status / diagnose | 1 / 1 | 省略可选引用、改为规范大小写 |
| observe / end / keepalive | 1 / 1 / 1 | 等待毫秒、布尔类型、分钟数界限 |
| shell / notify | 2 / 5 | 超时字段、命令含 NUL、正文与标题的形状或空白、同名键 |
| snap / watch | 4 / 2 | 矩形数量和元素位置、节点与 strict 的依赖、帧数和帧率 |
| inspect / wait_for | 6 / 5 | 整树、节点或查询、state、独立时限、正则语法、可匹配空串及编译预算 |
| act | 15 | 八种动作、分支成员、缺失坐标、修饰键重复、提交依赖、watch、嵌套 wait_for |
| app | 12 | 七种 kind、选择器大小写、闲置成员形状、query 数组、open 与其他 target 的不同修法 |

`TestArgumentStablePrimary` 对 observe、act、app 各使用两种键序，每种执行 10 次。60 次诊断均命中各自预期的 reason、field 和同一提示。原有 `TestActKeyModifiersRejected` 等用例继续覆盖 `unsupported_key` 与重复修饰键的既有分流。60 组协议样本和 HTTP 超体积样本合计覆盖正式契约的 22 个原因。

## 3. HTTP、MCP 和隐私

- [HTTP 路由用例](../../internal/httpapi/admission_test.go)遍历公开路由。适用的未知键、重复键、大小写、尾随值、混用类型和显式 null 均先于引擎返回 422，结果未携带 P 或执行事实。app、watch 另有恰等于请求体限额及多 1 字节的既有用例。
- [MCP 通道用例](../../internal/mcp/argument_diagnostics_test.go)逐个取工具目录的 14 项，对照真实 HTTP handler 和 MCP 的 text、structured、both 三种模式。MCP 本地预检拒绝的上游请求数为 0。测试把合成私密标记放进未知键、文字输入、命令、通知、查询正则，检查可见输出、结构化错误和捕获日志。
- 同一 notify 合法码点数超过 HTTP 字节预算时，4096 个四字节字符在直连 HTTP 得到 `body_too_large`，无 P。经 MCP 则发一次 HTTP 请求，带已分配的本地 P，服务端同样在登记前拒绝。减至 4000 个字符后，以真实解码器和交付替身验证接纳。
- 补充仓库外 `go test -overlay <overlay> ./internal/httpapi -run '^TestDiagnosticReleaseEdges$' -count=1` 通过。对带点、方括号、斜线、引号及 2000 字符的合成未知键检查，由嵌套 wait_for.target 与 app.target 的未知 / 重复键返回规范父路径，回包无标记。HTTP 405、读取中断，以及控制同步和维护日志入口超过读取上限的对照均未带工具参数原因。
- 主代理执行 `./scripts/test-nonengine.ps1`（20 包，其中 2 包无测试文件）及 `./scripts/test-engine.ps1`（1,213 个顶层测试，16 个互斥分组，160.5 秒）。两脚本退出码均为 0。`./scripts/generate-version.ps1 -Check` 通过。11 份正式文档由独立只读审计者复检，结论 clean。

### 拒绝路径的额外开销

Windows 本机使用 `go test ./internal/protocol -run '^$' -bench '^BenchmarkToolArguments$' -benchtime=200ms`。每格依次为 ns/op、B/op、allocs/op。

| 输入 | 基线 | 实现后 |
| --- | --- | --- |
| act，合法 | 1746 / 969 / 9 | 1775 / 969 / 9 |
| app.find，合法 | 1361 / 552 / 8 | 1402 / 552 / 8 |
| act，多错 | 1597 / 761 / 11 | 6542 / 3647 / 58 |
| app.find，多错 | 807 / 584 / 9 | 7056 / 3861 / 61 |

两组合法输入的分配数相同。两组拒绝输入额外花费约 5–6 微秒以定位和排序。该测量限于本机合成输入。

## 4. 两份交付清单和手机安装

从干净的实现提交依次执行 `./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`、`./scripts/build-host-tools.ps1` 与 `./scripts/build-host-tools.ps1 -VerifyOnly`。手机清单与主机清单均通过，来源提交相同，工具目录 14 项，目录 SHA-256 为 `7d6648e655eabc5a7a972c9e5e8ef08ce39fa0314802c97b291880786bc6fcef`。

| 产物 | 字节 | SHA-256 |
| --- | ---: | --- |
| build/release/control.apk | 25,087,368 | `c30b78710243da752917e5d835f62ed9ea6d3c87de6b4305e2ed654ba39fbf6f` |
| build/mcp-probe.exe | 10,702,336 | `2f1762d7d88cdd0360c8b9d539d1759df74a6447feed23e818064642d7155e2d` |

主代理先以 `adb devices -l`、设备厂商/型号和 `adb forward --list` 核对 OnePlus PKR110。运行 `adb -s <serial> install -r build/release/control.apk` 返回 Success，控制 App 通过 `shell am start -W -n com.mobileuse.vnext/.MainActivity` 冷启动成功。安装前为 0.97.0 / 103，安装后为 0.98.0 / 104。在用 base.apk 的 SHA-256 与手机清单一致，原配对令牌在覆盖安装后可用。

## 5. 手机上的逐工具对照与独立探针

设备服务使用临时 `tcp:0 → tcp:18880`，手机 HTTP MCP 使用核对过归属的既有 `tcp:18883 → tcp:18882`。`GET /health` 返回 ok、0.98.0、契约 72。直连使用 `POST /api/<tool>` 和契约头 72；手机 MCP 使用 `POST /mcp` 的 `tools/call`、协议 2026-07-28 和 both 模式。表中各次拒绝在 HTTP 均为 422，在 MCP 均为工具错误。两端逐次比对错误码、原因、字段、完整提示和接入阶段无 P，MCP 文本也可读到原因与提示。

| 工具与合成输入的错误 | 原因 | 实机返回的字段 |
| --- | --- | --- |
| start 带额外成员 | unknown_field | 省略 |
| status 显式 null | null_not_allowed | reference |
| diagnose 将字段写为 Reference | field_case | reference |
| end 布尔值写为字符串 | wrong_type | allow_borrowed |
| keepalive 传 0 分钟 | out_of_range | duration_minutes |
| shell 命令为 null | null_not_allowed | command |
| notify 正文传数字 | wrong_type | message |
| snap 矩形第二项为字符串 | wrong_type | region[1] |
| watch 帧数用字符串 | wrong_type | frames |
| inspect 节点编号格式错误 | invalid_format | ref |
| wait_for 正则语法错误 | invalid_regex | target.text |
| app.open 传空 target | missing_field | target.app |
| act 的嵌套帧数用字符串 | wrong_type | watch.frames |
| observe 同时给 full、image 传 null，两种相反键序 | null_not_allowed | full |

合计 15 份拒绝输入，每份走两端。在 HTTP 和 MCP 上各自按 status 提示省略 `reference`，紧随其后的 `status({})` 成功并取得 `can_start`。act 的两端提示均为“watch.frames 请传 2–12 的整数，例如 6”。该例的正向动作在协议测试中核对；实机只发送错误输入。observe 交换两个成员顺序后，两端均返回同一条针对 full 的布尔值修正提示。

磁盘上的新探针作为独立 Windows 进程实际运行：

```text
build/mcp-probe.exe -transport http-remote -config <private-config> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
```

探针得到 `RESULT PASS`。输出确认手机服务为 0.98.0 / 72、14 工具的描述及 Schema 与源码一致、双清单目录指纹一致、end 为 executed、取消检查返回会话已结束且 can_start=true。探针配置经过仓库外的 Windows 本地一次性命名管道传递，限定当前用户并在发送前核对读取方为新探针的进程 ID。管道已关闭，临时设备服务转发已移除，结束时仍为原两条转发。

## 6. 证据边界

独立探针连接的是已覆盖安装的 OnePlus。外部 Agent 的配置刷新与重连由用户处理。上述单错修正率适用于列明的测试样本，线上 Agent 的实际重试率及其他机型未采样。
