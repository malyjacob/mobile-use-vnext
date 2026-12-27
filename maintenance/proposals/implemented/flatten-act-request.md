# 提案：将 act 的动作类型和参数提升到请求顶层

状态：已实现（实现提交 `1fe0cd27729e642474570f28421e3b43e959b08b`，2026-12-27）。
[实现与验证记录](../../verification/flatten-act-request.md)。
基线提交：`1708260444f75efdff1c02194b78b45aebbb5d20`（分支 `master`，`2026-12-27`）。
适用范围：HTTP /api/act、MCP act、Go 客户端、探针和 eval 调用方。
影响范围：internal/{protocol,httpapi,client,mcp,engine} 相关代码或测试、scripts/mcp-probe、eval、版本生成物与正式文档。
契约（`/api/*` 字段与 `contract_version`）：改变。act 请求删除 operation，以顶层 kind 和动作参数替代，共同契约拟从 73 升至 74。

本文引用的函数名、行号、常量与默认值均以该基线提交为准。代码前进后须重新核对，重点是 protocol 编解码、参数诊断、MCP 工具目录与 release/versions.json。

## 0. 摘要

分诊为公开契约取舍。用户已同意采用与 app 一致的顶层 kind，并严格隔离动作参数。
每次 act 仍只做一个动作。保留结构化目标、后观察选项和内部 Operation。
建议合并 MCP 重复字段，由两条入口共用的严格解码器检查动作分支。
离线候选节省 387 个 o200k_base token，代价是客户端预检覆盖面缩小。尚未改动服务。

## 1. 问题

### 1.1 现象与代价

同一次点击，当前写法和候选写法依次为

```json
{"reference":"O1","operation":{"type":"tap","target":{"ref":"n6"}}}
```

```json
{"reference":"O1","kind":"tap","target":{"ref":"n6"}}
```

按 §7 口径，请求体从 67 降至 53 字节，21 降至 17 token。每次调用都可少写一层。工具定义的代价按实际加载次数另计。

### 1.2 证据链

- [接口契约](../../../docs/interface.md) 第 387–419、1046 行分别要求 act 的 operation 和 app 的 kind。app 允许已知但不生效的成员。act 的分支白名单见 internal/protocol/argument_diagnostics.go:61–67，实际拒绝路径见 requests.go:1229–1290、1441。
- HTTP 在 internal/httpapi/server.go:529–534 解码失败即写错返回。MCP 在 internal/mcp/server.go:811–820 解码失败即返回，成功后才安排 client.Act。internal/client/client.go:244–260 经 internal/protocol/encode.go:218 起重新编码后 POST。只改 MCP 目录会导致请求无法通过解码。
- internal/protocol/requests.go:598–604、1076–1125 分隔动作与后观察并检查字段出现性。internal/engine/act.go:40–70 在认领前检查默认值、等待查询与连拍。internal/protocol/errors.go:177、333–335 定义 invalid_request 与 422。
- internal/mcp/server.go:81 直接采用 definition.schema。internal/mcp/schema.go:382–839 的七组分支覆盖八种动作，tap 和 long_press 共用一组。internal/mcp/schema_slimming_test.go:11–22 固定结构摘要，scripts/mcp-probe/catalog.go:104–109 要求七组。eval/mobile_use_eval/mcp_client.py:472 组装旧请求，paired.py:131 读取旧层级。
- 诊断同样依赖旧结构，见 internal/protocol/argument_diagnostics.go:52–53、216–218、311–335 和 argument_relations.go:22–31。argument_rules.go:26–40、140 起也按旧层级检查必填与值域。argument_diagnostics.go:301–302 仅按键名 kind 附加 AppKinds，直接复用会误报应用枚举。

### 1.3 为什么直觉会出错

JSON 少一层不保证 Schema 更短。若每组仍拒绝额外属性，公共字段也要在每组获得许可。合并属性能去重，却失去一部分按动作选择必填项的机器约束。两者需分别比较。

## 2. 目标与非目标

HTTP 和 MCP 接受同一新形状。除结构迁移、错误路径与既有体积上限按新字节数计算外，相同动作应得到相同内部参数、默认值与执行语义。拒绝旧请求和串参，不消费 O。保留 14 个工具，不引入批量、别名、兼容开关或额外重试。不改 app、查询语言、响应结构或引擎授权。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 保持现状 | 保留 operation.type | 无迁移，仍有两种调用风格 | 顶层 kind 请求继续失败 |
| R2 拍平并保留分支 | 根属性列全字段，根 anyOf 各分支仍封闭并允许公共字段 | 可继续做分支预检，样本多 162 token | 丢弃根组合规则的客户端仅看到空的动作字段定义 |
| R3 拍平并合并属性（建议） | 单份属性表、kind 枚举和参数说明，服务端严格分支校验 | 样本少 387 token，调用方需迁移 | 只看 Schema 可能放过缺参或串参，调用时被拒 |

R3 同时满足调用统一和缩短目录的目标。若必须维持客户端逐分支预检，应在确认前改选 R2。两条路线均禁止按 app 的方式忽略无关参数。

## 4. 判据

顶层只允许公共字段和下表所选行的字段。公共必填 reference（当前 ready O）、kind（区分大小写），可选 image、watch、wait_for。保留原字段类型、范围、显式值与缺省行为。所有对象严格封闭。

| kind | 另需 | 可选 | 限制 |
| --- | --- | --- | --- |
| tap、long_press | target | bubble | ref 或完整 x,y 二选一，只有 ref 可带 bubble |
| text | target、text | auto_submit、submit_ref | 空串清空，submit_ref 要求显式 auto_submit=true |
| swipe | from、to | duration_ms | 两个不同的坐标点 |
| scroll | container、direction | amount | ref 或坐标，方向 up/down/left/right，幅度 step/half/page/full，默认 page |
| key | key | modifiers | 保持键白名单、组合和模式限制 |
| double_tap | target | 无 | 仅坐标 |
| pinch | target、direction | amount | 中点仅坐标，expand/contract，small/normal，默认 normal |

watch 与 wait_for 或 image=true 互斥，允许 image=false。动作 target 和 wait_for.target 分别解码，后者继续用查询语法。例如

```json
{"reference":"O1","kind":"tap","target":{"ref":"n6"},"wait_for":{"target":{"text":"搜索","role":"input","action":"text"},"until":"unique"},"image":true}
```

旧 operation、顶层 type、新旧混用、tap 携带 auto_submit=false 等均拒绝。保持严格 JSON 检查，包括重复键、大小写变体、尾随值、错型和未声明可空的 null。合法 JSON 中的上述结构错误走 422 invalid_request，MCP 沿用现有错误投影，保留既有专用错误与传输错误。

## 5. 算法

```text
接入 → 严格读取根对象并保留出现性 → 检查 reference、kind 和公共选项
     → 按 kind 查允许/必需字段 → 解析原动作参数与后观察选项
     → ActRequest{Reference, Operation{Type: kind, ...}, Image, Watch, WaitFor}
     → 原引擎静态校验 → 工作位和 O 认领 → 原派发、观察、提交
```

任何静态错误在认领前结束，不派发、不自动换形重试。诊断先辨认 kind，再按现行优先级选择主因，与键序无关。已知字段路径去除 operation 前缀，原 operation.type 对应 kind，未知键不回显。编码按原分支规则写顶层成员，保留显式 false、合法零坐标和空串。禁止先解成普通 map 丢掉重复键。

撤销、超时、预算耗尽继续走原工作路径，STOP 先撤权，迟到候选不提交，认领后不归还 O，同一 P 不再派发。等待和连拍仍在原工作位，后观察失败不改写动作事实。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| internal/protocol/{requests,encode,argument_diagnostics,argument_relations,argument_rules}.go 及同类诊断 | 用扁平 wire 读写，复用 parseOperation 的分支判定，公共字段不参与串参判断，迁移必填、值域、路径与提示。仅 app 的 kind 枚举错误附加 AppKinds |
| internal/httpapi、internal/client、internal/engine | 保留强类型入口，更新请求夹具、错误断言与端到端回归 |
| internal/mcp/{schema,server,catalog}.go 及测试 | 按 §7 候选更新 inputSchema、工具说明和初始化指引，核对注册及目录指纹，只更新受影响基线 |
| scripts/mcp-probe/{catalog,checks,query_schema,decoration}.go 与测试 | 用根属性、枚举、公共约束和实际拒绝断言替代七分支索引，保留实时目录对照 |
| eval/mobile_use_eval 与测试 | 迁移构造、场景、配对分析及投影，区分历史记录解析和在线发送，禁止旧格式上线重试 |

### 6.2 配置与取值

不加配置。根 required 仅为 reference、kind，additionalProperties=false。kind 说明列各动作必填和可选字段。合并 target、direction、amount，后两者枚举取并集，amount 不设全局 default。保留 watch 排斥规则、坐标与 bubble、特定键与 modifiers 的排斥规则以及 submit_ref 依赖。分支必填、跨分支禁用、坐标专属及方向幅度配对由 DecodeAct 强制执行。共同契约、发行号与 Android versionCode 拟按基线顺延至 74、0.102.0、108，仅手改 release/versions.json，走仓库生成和核验脚本。

### 6.3 日志与可观测性

复用受控动作枚举、错误码和既有事件。诊断仅返回白名单路径与提示，不记录参数、正文、坐标、原始请求或密钥。无新增事件或仅日志可见的业务事实。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威、单向消费 | 无新增会话状态，静态拒绝仍在认领前 |
| STOP、条件提交 | 不改变锁、期限、派发和提交检查 |
| 事实分层 | operation_id、P、结果、控制端 action 与工作 kind 均不改名 |

### 6.5 契约与文档影响

破坏性升级，不双读。同步 docs/interface.md §6、诊断、MCP 与客户端说明、架构版本和仓内使用示例，检查其他 docs 引用。旧调用方需刷新目录并改写请求。Go 调用方保留 ActRequest.Operation，重新构建以使用新编码。

## 7. 预期效果与能力边界

### 7.1 能治什么

离线实测基线源码中的 14 份 inputSchema 及两份构造候选。每份按键排序、紧凑 UTF-8 JSON 单独计数再求和，保留 Schema 内 description。未计外层工具说明、协议封装、服务端指引、缓存或模型私有格式。下表顺序为 R1 / R2 / R3。

| 范围 | 基线 | 保留七组 | 合并字段 | R3 相对基线 |
| --- | ---: | ---: | ---: | ---: |
| act 字节 | 7790 | 8208 | 6078 | −1712（22.0%） |
| act，o200k_base | 1947 | 2109 | 1560 | −387（19.9%） |
| 14 份之和，o200k_base | 4086 | 4248 | 3699 | −387（9.5%） |
| act，cl100k_base | 1861 | 2016 | 1498 | −363（19.5%） |
| 14 份之和，cl100k_base | 3907 | 4062 | 3544 | −363（9.3%） |

另计请求体，§1 点击和 key BACK 在 o200k_base 下分别节省 4 和 3 token。目录差额不能逐次累加到每次动作。基线来自源码注册值，候选尚无运行中的 tools/list。以下复算脚本在仓库根目录用 Python 和 tiktoken 0.12.0 执行，不作为运行依赖。

```python
import json,re,tiktoken,subprocess,copy
src=subprocess.check_output(['git','show','1708260444f75efdff1c02194b78b45aebbb5d20:internal/mcp/schema.go']).decode()
schemas=[json.loads(x) for x in re.findall(r'schema:\s+json.RawMessage\(`(\{.*?\})`',src,re.S)]
assert len(schemas)==14
old,= [s for s in schemas if 'operation' in s['properties']]
new=copy.deepcopy(old)
p=new['properties']
branches=p.pop('operation')['anyOf']
new['required']=['reference','kind']
p['kind']=dict(type='string',enum=[],description='Only use fields for the selected action. tap/long_press: target, optional bubble. text: target and text, optional auto_submit and submit_ref. swipe: from and to, optional duration_ms. scroll: container and direction, optional amount. key: key, optional modifiers. double_tap: target (x,y). pinch: target (x,y) and direction, optional amount.')
for b in branches:
    for k,v in b['properties'].items():
        if k=='type': p['kind']['enum']+=v['enum']
        elif k not in p: p[k]=copy.deepcopy(v)
        elif k in ('direction','amount'): p[k]['enum']+=v['enum']
    for k in ('if','then'):
        if k in b: new[k]=b[k]
new['not']=dict(anyOf=[new['not']]+[b['not'] for b in branches if 'not' in b])
p['amount'].pop('default')
p['amount']['description']='Scroll: step 15%, half 30%, page 60% (default), full 85%. Pinch: small or normal (default).'
p['direction']['description']='Scroll: up/down/left/right to reveal content. Pinch: expand/contract.'
strict={k:v for k,v in old.items() if k!='properties'}
strict['required']=['reference','kind']
common={k:v for k,v in old['properties'].items() if k!='operation'}
strict['properties']={**common,**{k:{} for k in p if k not in common}}
strict['anyOf']=[]
for b in branches:
    a=copy.deepcopy(b)
    q=a['properties']
    q['kind']=q.pop('type')
    q.update(dict.fromkeys(common,{}))
    a['required'][0]='kind'
    strict['anyOf'].append(a)
for enc in ('o200k_base','cl100k_base'):
    codec=tiktoken.get_encoding(enc)
    def count(x):
        s=json.dumps(x,sort_keys=True,ensure_ascii=False,separators=(',',':'))
        return len(codec.encode(s)),len(s.encode())
    for x in (old,strict,new):
        print(enc,count(x),sum(count(x if s is old else s)[0] for s in schemas))
    for op in [dict(type='tap',target=dict(ref='n6')),dict(type='key',key='BACK')]:
        print(count(dict(reference='O1',operation=op)),count(dict(reference='O1',kind=op.pop('type'),**op)))
```

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 调用方选错动作或传错字段 | 合并后 Schema 允许部分无效组合，服务端会拒绝。没有 Agent 成功率对照数据 |
| 页面变化、动作不确定、网络超时 | 本案不改设备、重验和恢复 |
| 实际计费与表格不同 | 客户端可能改写 Schema，分词与缓存策略不同 |

### 7.3 成本

迁移和刷新工具目录由调用方承担。每次仍只解析有界请求，无额外设备读取、网络往返或日志。未测 CPU 和延迟差值。错误调用可能需要调用方修正后再发。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| 八动作正例、旧夹具迁移、编码再解码 | 内部字段和有效默认值相同，顶层无 operation/type。反向对照用基线解码新 tap 必须失败 |
| 每种动作逐项删必填、插入外分支字段，重复键、错型、null、尾随、旧形及混用 | 两入口拒绝，零派发，同一 O 后续合法请求可认领。多错换序保持主因和安全路径 |
| act(kind=open) 与 app(kind=tap) | 均报 kind 的 invalid_enum，只有 app 返回应用 allowed_kinds |
| false、空串、零坐标、submit_ref 依赖、pinch 与 scroll 互换、key 限制 | 合法值保留，非法组合拒绝，默认幅度分别 normal/page |
| wait_for.target 与动作 target 并存、watch 冲突与 image=false | 查询不串用，互斥与原预算一致 |
| 目录、探针、eval 离线测试 | 14 工具，其他 13 份 Schema 不变。校验候选允许但解码拒绝的串参样例。基线摘要反向对照能识别旧目录 |

### 8.2 实机/系统级

未执行。实施时由主代理核验手机发布清单、签名和源码提交后同签名覆盖安装单 APK（含手机 HTTP MCP），保留私有数据，打开控制 App。用同一源码提交构建 Windows 探针，核验主机清单后替换 build/mcp-probe.exe。核对设备、adb forward 双端口归属及对应用户级优先的测试密钥，私有配置在仓外临时使用并清理。

由新探针独立进程连手机 HTTP MCP，核对 tools/list、契约和目录指纹，按 §7 复算实际 act 及总量，要求均低于同口径基线，记录与样本的差异。受控页面 start 取得 O，HTTP 以旧形、MCP 以 tap 携带 auto_submit=false 分别验证拒绝，再用同一 O 发合法扁平 tap 加 wait_for，检查一次执行、预期页面信号和新 O，最后 end。拒绝路径与授权由单测配合证明。依赖 Agent 配置及重连由用户处理。

### 8.3 记录

写入 maintenance/verification/flatten-act-request.md，分列实现提交、环境、命令、测试与实机结果、清单、磁盘替换、独立进程验证、依赖方切换及未执行理由。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 讨论共识 | 顶层 kind、动作参数上移、目标与后观察保留对象、严格拒绝串参、内部 Operation 保留 |
| 提案选型 | R3，统一两入口、一次切换，保留服务端严格性，以有限的客户端预检换取更短目录 |
| 计量 | 双编码离线对照，实施后以实际目录复测 |

### 9.2 未决

独立只读审阅已复算两种编码，计数一致。采纳诊断隔离和行号校正建议，避免同名 kind 误导调用方，并让证据覆盖完整 pinch 分支。其余无阻断项。

由用户在实施前确认整案，重点是 R3 的客户端预检取舍和版本切换。未确认前不实施。

## 10. 实施顺序

1. 复核基线与版本，先固定迁移样例和反向对照，再改编解码与诊断。
2. MCP 目录、探针和 eval 迁移可并行，收敛后做定向测试、版本生成及文档同步。
3. 独立只读 docs 审计并收敛，主代理集中执行 scripts/test-nonengine.ps1、scripts/test-engine.ps1 及相关探针和 eval 测试。通过后先提交实现。
4. 主代理按同一提交构建、核验清单，完成手机单 APK 保数据覆盖安装和 Windows 探针替换，双端口转发后独立验证 HTTP MCP 与 §8 最小实机闭环。依赖 Agent 切换由用户负责。
5. 记录实际结果和审阅取舍，移入 implemented、重写链接、补 §11，单独提交归档。

## 11. 实现结果

实现提交：`1fe0cd27729e642474570f28421e3b43e959b08b`。用户已在实现前确认 R3。§0–10 保留提案时点与基线，实际结果见[验证记录](../../verification/flatten-act-request.md)。

### 11.1 已落地

| 条目 | 落点 |
| --- | --- |
| §4–5 扁平请求、严格分支、出现性 | internal/protocol/requests.go 的 decodeAct、parseOperation 与 encode.go 的 ActRequest.Encode、encodeOperation，保留内部 Operation |
| §6 诊断 | argument_diagnostics.go 的 selectBranch、allowedFields、object，argument_rules.go 的 required 与 argument_relations.go 的 relations |
| §6–7 目录 | internal/mcp/schema.go 的 toolCatalog 及初始化说明、scripts/mcp-probe/catalog.go 的 checkActSchemas、checks.go 的 checkSchemas，更新目录、Skill 与投影基线 |
| §6 调用方 | eval/mobile_use_eval/mcp_client.py 的 MobileUseControlClient.act、scenarios.py 的 act、oracles.py 调用、paired.py 离线分析及相关夹具 |
| §8–10 回归与发布 | 0.102.0 / 74 / 108。双清单同源，OnePlus 覆盖安装与点击闭环、Windows 探针替换与独立验收通过。实际目录计数与 §7 一致 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 送审意见 | 采纳两项。将 allowed_kinds 限定到 app，防止 act 的同名 kind 返回应用枚举，补双向负例。扩展行号覆盖整个 pinch 定义，补齐诊断依据 |
| 旧记录 | 仅离线 paired.py 读取历史 operation.type，便于比较既有轨迹。两条在线入口均拒绝旧格式 |
| 依赖方切换 | 按约定由用户负责，未改外部 Agent 配置、重连或替换仓库外 Skill。未测模型计费或成功率，目录计量无法证明这些指标 |
