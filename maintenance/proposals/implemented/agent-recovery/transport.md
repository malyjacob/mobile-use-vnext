# 接入、客户端、MCP 与独立探针

[总案](README.md) · [公共契约](contract.md)。此页专管进入业务前和离开业务后的异常，不新增业务授权。

## 接入和漏收

| 出口 | 唯一处理 |
| --- | --- |
| HTTP method、认证、Origin、路由、协议解析、schema/参数错误（含 reference_invalid、invalid_request）、本地发送前失败 | 保留原诊断，省略，不附虚构 P。业务层可修正的有效请求拒绝按工具页 |
| HTTP contract_mismatch，含控制同步 | U Ask the user to update the client and service to matching contract versions. 保持 409 和最小 STOP 免普通契约检查 |
| API 交付额度不足 delivery_unavailable | 公共交付文字，不假定已登记 P；HTTP 直接拒绝时与 engine FIFO 出口相同 |
| MCP 已发送或可能已发送，无可信结果，已有本次合法 P，call_cancelled、transport_unavailable、invalid_response、response_too_large | P(p) Check the operation before repeating it. 即使图片不可恢复也只查原 P。未分配 P、发送前校验失败、status/inspect/diagnose 不兜底 |
| 可信服务结果存在 | 保留原事实及建议。仅图片载体失败且主事实可信不覆盖原建议，不臆造执行状态。已证实的 STOP 优先 |
| 其余适配器内部失败 | — |

internal/protocol/errors.go:160、internal/httpapi/server.go:391、577、internal/client/client.go:608–640、internal/mcp/server.go:382、473、536–613 是独立出口。Go 客户端仍返回受控 Error 和已知 OperationID，不另造服务 Result。区分 transport 前后及可信解码阶段；不得仅因 MCP 预分配了 P 就认为已派发。取消仍按现行规则封闭/收尾，恢复建议不触发额外 end。HTTP 和 MCP 不得从详情或 session.origin 猜设备业务引用。

## MCP 取消覆盖规则

internal/mcp/server.go:378–474、result_value.go:43–50 的取消投影在一般漏收表之前生效。保留原有清除材料和独立收尾路径，在合并 end 事实之后决定建议，禁止通用兜底再覆盖。按序命中即止。

1. app.find/list 取消仍无 outcome 和 recovery。无 P 的查询取消也省略。
2. 有明确用户 STOP 证据给 T。适配器因取消自行请求 end 不据此推定用户按下 STOP。
3. 取消导致图、O、wait、分镜被剥离或确认会话已撤权时，丢弃依赖原现场的建议。snap/watch 仅损失图片时省略；已知 act 执行完成且无待核实事实时省略。原始执行或冻结摘要仍需核验、存在真实原 P 且可能发出时用 P(p) Check the operation before repeating it.，不可查补发 end 的 P。无正面未派发证据的未知结果不能推定为未执行。
4. 其他有可信且未受影响的结果按业务建议，无可信结果走一般漏收表。测试：查询取消无建议；act 已有 O 又被取消，剥离后不再建议查看该 O；执行结果漏收有原 P；用户 STOP 与适配器自动 end 区分；snap/watch 不指向丢失图片。

## 编解码

- internal/protocol/responses.go:918、1142 和 decode_response.go:683–771。将 recovery 改为强类型嵌套对象，使用 presence-aware 解码检测显式 null，连 Result 外层也要拒绝 recovery:null。出站校验同入站；调用参数只表示 contract 页白名单。保留其他顶层 input_state、auto_recovery、warnings、details 原有省略语义。对未知键、大小写变体、重复键、尾随值和跨字段组合做负测。旧结构明确拒绝。
- internal/mcp/schema.go:61、94 同步英文说明和工具输入，保留工具总数。同步 Skill、示例和目录指纹测试，核对其他提及旧 entry 或抽象引用的发现内容。structuredContent 与 HTTP recovery 同形。保留 result v4 外壳和行位置，契约升级后只接受新行；不双写旧语法。部署时两端及探针须同步升级。
- internal/mcp/result_text.go:70、2031–2336 和第二份字段清单同步替换，删除 recovery 专用的猜引用逻辑，保留其他渲染仍用的 helpers。规范行按下面顺序，用一个 ASCII 空格分隔。action 必填，call 和 message 各自整段可省略。call 使用工具名后紧跟括号，括号内为完整单行紧凑 JSON 对象。message 使用 JSON 双引号字符串。arguments 键固定顺序 kind、reference、scope、wait_ms（跳过缺席项）。解析用 JSON 解码边界，不按空格、括号拆字符串。正常结果不得走 json v1 fallback。未知或损坏投影沿用受控失败/兜底，不执行其内容。

```text
recovery retry
recovery revise "Choose a node from the referenced observation."
recovery check status({})
recovery check status({"reference":"P123","wait_ms":5000})
recovery check observe({"reference":"P123"}) "Check the current screen without repeating the action."
recovery check app({"kind":"list","reference":"P123","scope":"session"})
recovery check "Verify the previous effect before attempting it again."
recovery user "Ask the user to unlock the device."
recovery stop
```

- scripts/mcp-probe/result_v4.go:724、2075，result_semantics.go:627–714，result.go、checks.go、precovery.go 和相关 fixtures 同步去掉旧 entry/ref 等价判断。text、both 模式需从行无损还原 recovery；structured 直接验证，both 做语义一致性比较。校验 status 等待实际穿透、动作首响与历史建议不同、不可用 P 不被猜测。不要挪用独立的 auto_recovery parser。核查 eval 和其他本仓库解析方，只改被影响的路径。
- 保留 end_cleanup.go:12–44 当前轮询策略，内部 Status 始终无 wait_ms；若复制了更新的 cleanup 也复制该次有效建议，不能遗留旧 pending 指引。

## 反向对照

call 工具 act/shell、嵌套 node、抽象 P、arguments 缺失、非法 scope、仅 check、user 带 call、retry 带 message、旧 entry、message 非 ASCII/超长均拒；含转义引号的合法 message 往返一致。模拟已写出请求后坏 JSON/超大响应与本地编码拒绝，只有前者带 P 查询。检查 text/both 均无旧标记、重复行和敏感输入。
