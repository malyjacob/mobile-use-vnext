# 公共契约与决策顺序

[总案](README.md) · [接入与投影](transport.md) · [状态等待](status.md)

## 字段与组合约束

一个 Result 顶层最多一个 `recovery`。省略表示没有值得推荐的下一步，不能推导为成功、未执行或允许重放。禁止 null、空对象、额外键、同义旧键。字段顺序用于规范输出，读入不依赖顺序。只改变建议，不修改 HTTP 状态、MCP isError、执行证据或输入权。

| action | call | message | 调用者的第一步 |
| --- | --- | --- | --- |
| retry | 禁止 | 禁止 | 立即原样重试当前工具，需 P 时生成新 P。本版保留解码及测试，生产路径均不生成，新增分支须拿出明确瞬态证据 |
| revise | 禁止 | 必填 | 重新选择目标、范围或参数 |
| check | 可选 | 无 call 时必填 | 核验已有材料或调用所给信息工具 |
| user | 禁止 | 必填 | 用户能解决具体阻塞，说明所需操作 |
| stop | 禁止 | 可选 | 停止本次设备操作流程，不要求用户恢复授权 |

```json
{"recovery":{"action":"check","call":{"tool":"status","arguments":{"reference":"P123","wait_ms":5000}},"message":"Check the operation before repeating it."}}
```

`message` 使用下表及各页给出的固定英文单行常量，1–192 字节可打印 ASCII，禁止首尾空白、插值、用户数据、异常文本、动态 ID。解码器检查形状和长度，生产端使用常量表。`call` 恰好含 `tool` 与 `arguments`，后者必须是完整对象。封闭到以下子集，禁止递归 recovery、P 请求头、占位符、显式 null 或跨工具成员。按原始 JSON 严格校验，先检查重复键再构造类型，不用 map 覆盖重复键。

| 表内记号 | action=check 的 call | 附加要求 |
| --- | --- | --- |
| S | `{"tool":"status","arguments":{}}` | 当前 Agent 自身 |
| W | `{"tool":"status","arguments":{"wait_ms":3000}}` | 等当前阻塞变化 |
| P(x) / B(x) | `{"tool":"status","arguments":{"reference":"P123"}}` / 再加 `"wait_ms":5000` | x 为目标操作，B 用于确在推进的工作或收尾 |
| O(x) | `{"tool":"observe","arguments":{"reference":"P123"}}` | 同一活动会话可解析 P，强制 full。无 image、wait_ms |
| F(x) | `{"tool":"snap","arguments":{"reference":"O123"}}` | 保留的本会话 O 或可解析 P，仅全屏，不带 node、strict、region |
| L(x) / LP(x) | `{"tool":"app","arguments":{"kind":"list","reference":"P123","scope":"session"}}` / scope 为 `primary` | 仅在原意图已涉及对应范围时使用，不加包名 |
| Find | `{"tool":"app","arguments":{"kind":"find"}}` | 返回应用清单，仅用于明确的应用发现需求，不回显 query |

表中编号均为示意，生成时使用实际 ID，遵守现有长度和语法，拒绝裸 P/O。以上仅限所列参数组合，包括等待值。每个 call 测试均把 arguments 送入对应工具真实严格解码器和 MCP schema。即使是只读调用也可能续租或替换 O，不能自动执行。`inspect`、`wait_for`、`watch` 等未列工具这版不生成 call。

## 如何读工具决策表

每行均为一条最小表驱动验收用例。`—` 断言整个对象省略。`C`、`R`、`U` 后的英文分别为 check、revise、user 的完整 message；`T` 是 stop 无 message；调用记号后有英文时同时附 message，无英文时省略。`主` 指原工具结果保留的非恢复字段。多个适用分支按下面顺序处理，页内从上到下首次匹配，子页在父页标出的分派点执行。不要解析 error.message 选择分支。

- p 为本次已登记的操作号（查询或重复 P 时为被查操作），b 为已证实属于调用方且仍推进的阻塞 P，s 为目标活动会话可解析的 start P，o 为本次新交付的 O。O(s) 首选 s，若 s 已淘汰可用仍留存且明确同归属的 p。F(s) 同理，另可用仍保留的同会话请求 O。不能仅凭字符串前缀或最近退休会话选择引用。
- `有效 O` 要同时确认当前活动会话、Agent、epoch、显示身份和代次、e.current、ready、输入期限及未撤权。它只表明有可用输入资格，不能证明调用者收到树。认领 P 仅在归属、记录和认领关联都可证明时可用。
- 引用缺失时不得猜测。O/F/L/LP 缺少合法入口时改 S；P/B 引用丢失按 status 的未知 P 行；本工具就是 status 时禁止再转同一次查询，改 C “Check the intended session and reference before continuing.”。若明确用户 STOP 则 T。读图能力已知不可用时不发 F，按设备阻塞处理或省略。不得为了生成建议获取工作位、采集、读盘或延长租期。

## 组合顺序

1. [接入层](transport.md)先分离未进入业务的拒绝、无可信响应与完整业务结果。diagnose 业务始终省略。独立历史读取不因无关的其他会话 STOP 改判。
2. 对当前操作已证实用户 STOP、主动模式切换撤权或无法安全区分的 control_revoked 输出 T。保留 uncertain、已派发、cleanup 等原事实。正常显式 end 成功按 end 页。不能将过期或单纯设备断开伪称用户 STOP。
3. status、重复 P、冻结终态按 [status](status.md) 选择历史事实和实时限制。禁止复用首响 call。对已派发的 uncertain/partial、借入保护等先按工具专属行，不得被一般图像失败、busy 或参数分支掩盖。
4. 工具明确写出的准入例外优先，其余用下表。随后才用专属结果行。主事实需核验时优先核验。后观察缺树优先于缺图。只有图缺失时才查图片行。成功、正常空集、非故障截断、无证据的内部异常及未列组合默认省略；新增错误码必须补一个明确归类测试。
5. 在引擎锁内复制有界事实和必要 ID，锁外生成受控值。建议生成后现场仍可变化，工具接纳照常重验。业务状态仅在 engine。按原路径返回，避免把带 error 的 Result 误写为 200。

## 共用准入表

| 条件 | 建议 |
| --- | --- |
| FIFO 等待已经超时 | C Allow the current device work to finish before trying again. |
| device_busy，明确 b | B(b) |
| device_busy，无 b，未经历 FIFO 超时 | W |
| 需要原会话但 session_expired、session_ended、session_not_found，未命中 T | S |
| observation_not_found、operation_unknown、operation_not_found、request_closed、reference_has_no_session，工具未另定 | S |
| 输入工具 observation_expired、observation_retired、no_ready_observation | O(s) |
| observation_claimed，有可核验仍运行的认领 P | B(b) |
| observation_claimed，无上述证据 | C Check the operation that claimed this observation before sending input. |
| device_locked | U Ask the user to unlock the device. |
| device_not_interactive | U Ask the user to wake the device. |
| mode_not_selected | U Ask the user to select a mode in the control app. |
| stop_unavailable | U Ask the user to restore the stop controls in the control app. |
| control_unavailable | U Ask the user to check that the control app is running. |
| ledger_corrupt | U Ask the user to check the service's recovery storage. |
| 已明确执行通道需人工恢复 | U Ask the user to check Shizuku and the control app's authorization. |
| device_unavailable、ledger_unavailable、recovering、recovery_pending、control_sync_pending、shell_pending，尚无更具体判据 | W |
| 真实控制界面进入虚拟屏 | U Ask the user to move the control app off the virtual display. |
| delivery_unavailable | C Allow the current response to finish before requesting more data. |

## 重放及迁移

用有界内部事实替代依赖旧 entry 的重放决策。旧 recovery.entry/reference/input_state/cause 整体移除。保留 status(O) 顶层 input_state、phase、outcome、observation.error、cleanup 等原位置，不增加公开字段。旧 retry 不能直接改名。尤其静态拒绝通常应 revise，重验新 O 可用也不保证原请求可原样重试。旧 update 改 user，旧 end 按真实终态分支。原有 details.retry_parameter、warnings、note 的系统重整另议，本次保持其事实与既有保护文案，禁止新建议与之冲突。

跨工具验收至少跑三条建议链。严格目标改变 → O(s) → 树失败 → F(s) → 源帧失败，最后不得回 O。start busy → W → 仍 busy，无同参 call。漏收 → P(p) → 仍运行 B(p) → 等待耗尽，无同参 call。记录每跳生成的真实参数，禁止引擎自行执行下一跳。
