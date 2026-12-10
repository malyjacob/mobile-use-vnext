# wait_for 正则查询实现与实机验证记录

日期：`2026-12-11`。
提案：[`maintenance/proposals/implemented/wait-for-regex-query.md`](../proposals/implemented/wait-for-regex-query.md)。
基线提交：`d3d41ab8bad41fa0db7d33792e177552d181b6f8`（`master`，`2026-12-11`）。
实现提交：`412a20de5b050fe057d1f39bb69c546f356d59eb`（`2026-12-11`）。
发行：`0.66.0` / 契约 `50` / Android versionCode `69`；工具目录 `14` 项，指纹
`59f76edfa70d9f6471ac63a79f68dba3519b6d2bb0bba559852ce5778b255f3b`。

## 1. 结论

- 已实现 `wait_for` 的可选 `query_mode`（`literal`/`regex`，默认 `literal`）。
  `regex` 使用 Go RE2，逐字段、非锚定、默认忽略大小写；准入期拒绝语法错误、
  最小匹配宽度为 0 与超过 4096 条编译指令的模式。字面模式、`trigger`/
  `matched`/`quality`、工作位、采样与期限均未改变。
- 两份全量测试脚本在执行时通过：非引擎 17 包；引擎 `937` 个顶层用例、`16` 组
  全部 `ok`。全量运行后仅追加/调整了实现审查要求的协议错误映射与 benchmark，
  未再执行第二次全量；修复后以定向用例覆盖（见 §3）。
- 独立实现审查（deepseek-qoder）最终 `CLEAN`；独立只读文档审计（qwen-flash）
  首轮 1 项低危措辞修正后复检 `CLEAN`。
- 发行构建、双清单核验、同签名覆盖安装、最小实机闭环与同源 Windows 探针双端口
  验证均完成；手机端 `device-service` 与手机 HTTP MCP 以 `0.66.0`/契约 `50`
  运行，App 私有数据与配对保留。

## 2. 实现与测试

### 2.1 实现落点

| 项 | 落点 |
| --- | --- |
| 请求字段与严格解码 | `internal/protocol/requests.go`：`WaitForRequest.QueryMode`、`EffectiveQueryMode`、`CompileWaitQuery`、`MaxQueryRegexProgram=4096` |
| 编码 | `internal/protocol/encode.go`：省略不写，显式 `literal`/`regex` 保留线上 presence |
| 引擎匹配 | `internal/engine/wait_for.go`：`waitMatcher`、模式相关矛盾检查、轮询与终帧复评 |
| 字段枚举 | `internal/engine/inspect.go`：字面与正则共用 `nodeMatchesAnyField` |
| MCP | `internal/mcp/schema.go` 增加 `query_mode` 枚举；`internal/mcp/server.go` 透传 |
| 客户端/测试工具 | `internal/client` 经既有 `Encode` 透传；`eval/mobile_use_eval/mcp_client.py` 增加可选 `query_mode` |
| 版本 | `release/versions.json` 与生成常量：`0.66.0`/`50`/`69`，`source_commit=d3d41ab` |

### 2.2 全量测试（一次）

| 命令 | 结果 |
| --- | --- |
| `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/test-nonengine.ps1` | `17` 包全部 `ok`（含 `internal/protocol`、`internal/mcp`、`internal/httpapi`） |
| `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/test-engine.ps1` | `937` 个顶层用例、`16` 个互斥分组全部 `ok`；wall time `91.6s` |

全量运行后，实现审查要求补充 `BenchmarkWaitRegexMatch` 的两路子用例、恢复解析期
`ErrLarge` 的受控规模消息并新增一条 `internal/protocol` 用例。按用户“只允许一次
全量测试”的约束，未重跑全量；修复后定向运行：

| 命令 | 结果 |
| --- | --- |
| `go test ./internal/protocol -run 'TestDecodeWaitForRegexAdmission|TestDecodeWaitForQueryModeStrict|TestRegexCanMatchEmptyWidth'` | `ok` |
| `go test ./internal/engine -run 'TestWaitForRegex'` | `ok` |
| `go test ./internal/protocol ./internal/mcp ./internal/httpapi` | 三包 `ok` |

引擎顶层用例数量保持 `937`（修复仅涉及既有引擎测试断言与 benchmark，不新增引擎
顶层用例）；协议包新增 `ErrLarge` 用例属于非引擎包，不改变引擎分组计数。

### 2.3 benchmark

`BenchmarkWaitRegexMatch` 在约 `129,000 B` 的合成公开树上、`-benchtime=20x`：

| 子用例 | 结果 | 说明 |
| --- | --- | --- |
| `literal-prefix`（`(?i)第\s*\d+\s*页`） | `9,385 ns/op` | 有必经字面前缀，属于快路径；小样本，只作数量级参考 |
| `no-prefix`（`(?i)\d+%`） | `1,731,510 ns/op` | 无字面前缀，逐字节扫描；更接近单帧成本上界 |

两者不构成严格最坏界；`§7.3` 的成本模型仍按 `O(树文本量 × 编译指令数)`，指令数受
`4096` 约束。

## 3. 审查

### 3.1 实现审查（deepseek-qoder）

- 首轮：3 个测试区分力缺陷（per-field、absent、终帧复评）、1 个缺失用例
  （stable 门禁与 benchmark）、4 个低危（注释、错误映射、eval 参数顺序）。
- 修订后复审：仅余 benchmark 前缀偏置与 `ErrLarge` 映射两项低危；已拆分
  benchmark 子用例、恢复 `ErrLarge` 的受控规模消息并用
  `(?:(?:abcd){1000}){1000}` 钉住。
- 最终复审：`CLEAN`。

### 3.2 文档审计（qwen-flash）

- 首轮：1 项低危措辞（`^`/`$` 缺“默认”限定），修正为默认锚定字段首尾并说明
  `(?m)`/`(?s)` 覆盖。
- 复检：`CLEAN`；`docs/`、`README.md`、`skills/mobile-use/SKILL.md` 版本与契约
  落点一致，无过程性措辞或旧版本残留。

## 4. 构建与产物

构建时工作树为干净实现提交 `412a20d`。为满足干净工作树要求，构建前将未跟踪的
后续提案 `maintenance/proposals/act-double-tap-and-pinch.md` 临时移出仓库、构建后
原样恢复；该文件未进入本次提交。

| 命令 | 结果 |
| --- | --- |
| `pwsh ... scripts/build-release.ps1` | `PASS`；`release=0.66.0 contract=50 vc=69 source_commit=412a20d… signer=85d99205…` |
| `pwsh ... scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` | `PASS`（版本、提交、契约、工具指纹、签名一致） |
| `pwsh ... scripts/build-host-tools.ps1` | `PASS`；`source_commit=412a20d…`、`source_dirty=False` |
| `pwsh ... scripts/build-host-tools.ps1 -VerifyOnly` | `PASS`（两端清单、探针、工具目录指纹一致） |

| 产物 | 大小 | SHA-256 |
| --- | ---: | --- |
| `control.apk` | `23,252,197 B` | `c67b192d65fa216089ab1e2c3157558ce4a260b81907a2737a0d4b6a2246367f` |
| `mcp-probe.exe` | `10,073,088 B` | `736be9114dd0c11a67b154bf50cfa3e63a44bf2eb2897a057cfc24b601cdd09d` |

工具目录：`14` 项，指纹
`59f76edfa70d9f6471ac63a79f68dba3519b6d2bb0bba559852ce5778b255f3b`。

## 5. 设备与环境

- 设备：OnePlus `PKR110`（非 root，Android 16），USB 调试；`adb forward`
  `tcp:18881→18880` 与 `tcp:18883→18882`。
- 安装前：控制 App `0.65.0` / versionCode `68` / 契约 `49`；无活动会话
  （旧会话 `state=ended`，`reason=service_restarted`）。
- `adb install -r build/release/control.apk` 成功（同签名覆盖，未卸载、未清数据）；
  启动 `com.mobileuse.vnext/.MainActivity` 后 versionCode `69`，`/health` 返回
  `release_version=0.66.0`、`contract_version=50`。
- 权限/模式：Shizuku 虚拟屏模式可启动；`start` 返回 `mode=virtual`、显示
  `1264×2780`、`display_id=571`。

## 6. 最小实机闭环

命令经 `http://127.0.0.1:18881`（ADB 转发）与 `X-Mobile-Use-Contract: 50` 执行；
`Authorization` 使用控制 App 接入密钥，记录中不保留密钥。

| 步骤 | 请求 | 结果 |
| --- | --- | --- |
| 1 | `start {}` | `P5668_1`/`O5668_1`，`mode=virtual` |
| 2 | `app(open, com.android.settings)` | `P5668_2`/`O5668_2`，`task_id=1595`，`display_id=571` |
| 3 | `wait_for(query="设.*置\|Settings", query_mode="regex", timeout_s=10)` | `P5668_3`，`trigger=query`，`matched=["query"]`，`elapsed_ms=94`，新 `O5668_3` |
| 4 | `wait_for(query="设置", timeout_s=5)`（字面回归） | `P5668_4`，`trigger=query`，`matched=["query"]`，`elapsed_ms=75`，新 `O5668_4` |
| 5 | `wait_for(absent_query="不存在的文案.*", query_mode="regex", timeout_s=5)` | `P5668_5`，`trigger=absent_query`，`matched=["absent_query"]`，`elapsed_ms=106`，新 `O5668_5` |
| 6 | `wait_for(query="查询(", query_mode="regex")` | HTTP `422`，`invalid_request`，消息“query 正则语法无效”，`details.field=query` |
| 7 | `wait_for(query=".*", query_mode="regex")` | HTTP `422`，消息“query 正则最小匹配宽度必须大于 0”，`details.field=query` |
| 8 | `wait_for(query="(?:abcdefghij){500}", query_mode="regex")` | HTTP `422`，消息“query 正则编译规模超过上限”，`details.field=query`、`limit=4096` |
| 9 | `end(reference=O5668_5)` | `P5668_6`，会话 `ended`，`reason=client_end`；随后 `cleanup.state=complete`，四项收尾均 `confirmed` |

`(?-i)` 的真机大小写反例未单独执行：当前设置页文本为中文，没有可稳定复现的
英文大小写对；该分支由 `TestWaitForRegexInlineCaseSensitive` 覆盖。正则的
`(?s)`/`(?m)` 亦未单独做真机反例，按同一单元用例覆盖范围记录。

## 7. 独立探针

使用同源 `build/mcp-probe.exe`、两份清单与仓库外的临时私有配置
（验收后删除；配置含接入密钥，不入库）：

```powershell
./build/mcp-probe.exe -transport http-remote -config <私有配置> `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

结果 `RESULT PASS`。关键明细：

- `service_remote transport=http-remote contract=50 release=0.66.0`；
- `auth_missing 401`、`origin_denied 403`、`wrong_token_rejected 401`；
- `tools count=14 source_count=14`，目录语义一致，两份清单的工具目录指纹匹配；
- `start`/`observe`/`snap`/`wait_for`/`shell`/`inspect`/`act`/`end`/取消路径全部
  `PASS`；`wait_for` 探针路径为纯 sleep（`trigger=timeout`，`elapsed≈1040ms`），
  正则命中与拒绝路径由 §6 的裸 HTTP 闭环覆盖。

交付边界：磁盘上的 `build/release/control.apk`、`build/release/manifest.json` 与
`build/mcp-probe.exe` 已替换；独立探针进程验证完成；依赖 Agent 宿主的配置与重连
由使用者处理，本次未执行宿主侧切换。

## 8. 边界与未执行

- 正则模式的既有边界不变：不支持 lookaround/backreference；`straße`↔`STRASSE`
  等多码点大小写展开不覆盖；逐字段匹配不跨字段/跨节点；视口外与隐私抑制内容
  不参与。
- `inspect.query`、`app(find)` 仍为字面语义。
- 全量测试只执行一次；实现审查后的协议错误映射与 benchmark 以定向运行覆盖，
  不宣称“第二次全量通过”。
- `(?-i)` 真机反例未单独执行，已注明由单元用例覆盖。
- 并行提案 `act-double-tap-and-pinch` 按用户决定排在本次之后；若其先落地，契约与
  versionCode 将顺延，需重新生成版本源与清单。
