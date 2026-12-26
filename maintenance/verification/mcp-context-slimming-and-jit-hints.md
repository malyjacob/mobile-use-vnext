# MCP 发现与 Skill 上下文精简及运行时按需提示验证记录

2026-12-26。**本记录涉及实机验证**（Redmi `24117RK2CC`，设备序列号 `17efb04a`；仅在 Redmi 一台真机上执行本次默认三项实机交付，未在 OnePlus 上重复实机验证）。

实现提交：`1712dceaad9cb51d131d96423b9e2913a36e8c91`（短哈希 `1712dce`），维护预备/版本冻结基线提交：`aa0efadd965b0db8845d1ca3d1d483882f1466ac`（提案基线写作提交为 `1e784bef890f452d548a60c4df1524c5ec94bbd2`）。发行版 `0.99.0`，共同契约 `72`（不变），Android `versionCode` `105`。[归档提案](../proposals/implemented/mcp-context-slimming-and-jit-hints/README.md) · [正式文档](../../docs/mcp.md) · [发布与回退](../../docs/release.md)。

## 1. 分诊、流程与独立审查结论

- **分诊**：取舍。按已确认提案选定的 `R4`（杠杆 1 + 2B + 轻量杠杆 3 + S1）实施。不改变 `/api/*` 请求/响应 JSON 字段、严格 JSON 接入集合、HTTP 状态、错误码、`error.details` 白名单、`outcome`/`isError`/`recovery` 判定或 `contract_version`（维持 `72`）；不增删/合并 14 工具，不改变 5 个 `readOnlyHint`；不在 `structuredContent`、HTTP JSON、`diagnostic v1` 或事件日志中新增 `note`。
- **提案复审跳过（人指定）**：用户明确指示“提案审核直接越过，已经审核过了”，并指令按提案实施。依 `process.md` §2“人可以直接指定跳过”执行，跳过理由已写入维护提交 `aa0efad` 与实现提交 `1712dce` 的提交信息；提案在实现提交落盘时保持 `提案，未实现` 原状态，未在实现前改状态或暗改参考稿一字（四份参考稿文件与提案正文判据零改动，仅归档时移动路径并重写相对链接、补头部与 §11）。
- **独立只读实现审查（用户额外要求环节，指定 `kimi-flash`）**：只读静态核对全部源码与测试 diff、四份参考稿、9 条 `note` 文本三处副本、15 组引擎消息、尾段绕过输入推演、探针 `watch ` 解码互逆、`indexActBranches` 鸽巢完备性与 Inspect `_local.py` 源码。结论：`IMPLEMENTATION_REVIEW_CLEAN`（0 阻断、0 重要、0 次要、0 代码建议修改项），主代理无需返工。其标注“待核实”的 `TestErrorMessageSlim*` 引擎分组归属经核实为 `G2b`（`^Test[D-I]`），并由全量 `scripts/test-engine.ps1` 的分组互斥与并集门禁实测通过。
- **正式文档审计门禁（第 15 条，指定 `deepseek-workbuddy`）**：审计 8 份改动 `docs/`（`mcp.md`、`integration.md`、`release.md`、`interface.md`、`architecture.md`、`benchmark.md`、`control-protocol.md`、`runbook.md`）。首轮返回 `AUDIT FINDINGS`（1 项重要：`interface.md:94` 把 `inspection_too_large` 与淘汰提示括注写在一起易误读；2 项次要：`integration.md:81`/`mcp.md:45` 沿革式措辞、`mcp.md:106` 既有句只列 `focus_unconfirmed` 的 409 一支漏列 504 一支）。主代理对照源码核实后**全部采纳**并做最小修正（另将同段“原句不改/不常驻”等对比措辞一并改为纯当前态表述，第 3 点补充保留 409 判稳交付的精确归属与 504 不进入判稳交付的事实），送回原审计者复检。复检结论：**`AUDIT CLEAN`**（8/8 份，链接锚点 0 缺失，无过程性措辞）。
- **审查/测试/提交次序说明**：为遵守 `AGENTS.md` 第 24 条“代码与文档收敛后集中执行全量测试、不反复重跑”，实际顺序为代码与文档收敛 → 并行独立实现审查与文档审计 → 修正收敛至 clean → 主代理一次集中执行全量测试 → 提交实现。实现提交前两类 clean 结论与全量通过证据均已具备。

## 2. 体积与发现前后实测（区分 Go 与线上口径）

### 2.1 源码侧 Go SDK 实测（`TestDiscoveryFootprint -v`）

基线取自基线提交导出（与 `0.98.0` 一致）与 `0.98.0` 记录口径，本次实现实测由主代理执行及 2a 定向用例输出核对（`TestDiscoveryFootprint` 包含在全量 `scripts/test-nonengine.ps1` 内通过）：

| 口径（UTF-8 字节） | `0.98.0` 基线 | `0.99.0` 实测 | 净变化 |
| --- | ---: | ---: | ---: |
| `Instructions` | `16,269` | **`5,321`** | **−10,948（−67.29%）** |
| 14 工具 `Descriptions` 合计 | `14,927` | **`7,313`** | **−7,614（−51.03%）** |
| 14 工具紧凑 `Schemas` 合计 | `28,392` | **`16,493`** | **−11,899（−41.89%）** |
| `act` 单项（Description + Schema） | `17,372` | **`9,390`**（`1,600` + `7,790`） | **−7,982（−45.94%）** |
| SDK `tools/list` 数组（`json.Marshal`） | `44,449` | **`24,899`** | **−19,550（−43.99%）** |
| **MCP 发现总计（Go SDK，`Instructions` + `tools/list`）** | **`60,718`** | **`30,220`** | **−30,498（−50.23%）** |
| 可选 `SKILL.md`（LF） | `21,745` | **`4,808`** | **−16,937（−77.88%）** |

- 参考稿确认原文零偏差：`Instructions`（含末尾换行 `5,321 B`）、14 段描述（`7,313 B`）、`Schemas` 紧凑 `16,493 B`、独立 `act` `9,390 B` 与提案 §7.3 完全一致；`SKILL.md` 与提案参考 `SKILL.md` 逐字节相等，SHA-256 `c005bcb83c8837c416d7cb2956d65a88bb97ba2bc1c41b0197098cb1ad722339`。
- **与提案 §7.3 参考总计 `30,105 B` 的差异（`+115 B`）**：差额来自当前 `go-sdk v1.8.0` 对 5 个只读工具额外序列化 `,"idempotentHint":false`（`23 B × 5 = 115 B`），非描述或 Schema 内容差异。§6.2 规定发现字节只作诊断不设硬上限；实测降幅 `50.23%` 达成目标 1“腰斩以上”。
- **跨附件摘要**：按 `eval/mobile_use_eval/guidance.py` `Guidance.load` 规范（`json.dumps(data, sort_keys=True, separators=(",", ":"))` 默认 `ensure_ascii=True`）对 `server-instructions.md` 原文与 `CatalogSnapshot()` 组包计算，SHA-256 实测为 `d9ad253cd5510d0a834ff5066d2241bdae1724736f722d0dd7771a6fb31bc17c`，与 §4.1.3 完全一致（由 `eval/tests/test_discovery_projection.py::test_discovery_bundle_digest` 锁定）。
- Go `TestDiscoveryContent` 新摘要为 `ed8dabf0c87b8a35dc81102179eea8850f5f5bf032e77bd0474a96fa1e103cb7`（Go `json.Marshal` 对 `>=` 中的 `>` 做 `\u003e` 转义，属预期 Go 序列化口径）。
- 新 `CatalogFingerprint`（14 工具）为 `d851794a27b883c506a8aa25b8703eaba07251ad3fff2208d53ff84564aba84e`，独立于共同契约号（契约仍为 `72`）。

### 2.2 同一台 Redmi 线上发现实测（升级前 `0.98.0` vs 升级后 `0.99.0`）

由主代理在升级前与覆盖安装升级后分别运行同一独立 Python 客户端（仓库外临时脚本，经 `18883/mcp` 线上 `server/discover` 与 `tools/list`，无会话发现请求）测得：

| 线上口径（UTF-8 字节） | Redmi 升级前 `0.98.0` | Redmi 升级后 `0.99.0` |
| --- | ---: | ---: |
| `server/discover` `instructions` 字节数 | `16,269` | `5,321`（与 `server-instructions.md` 原文逐字相等） |
| 14 工具 `description` 字节合计 | `14,927` | `7,313`（14 条全部与 V5 逐字相等） |
| 14 工具紧凑 `inputSchema` 字节合计（UTF-8 不转义非 ASCII） | `28,392`（对应未转义紧凑 JSON） | `16,493`（对应未转义紧凑 JSON；线上 `inputSchema` 字典逐项等于 `tool-schemas.json`） |
| 14 工具数组紧凑 JSON 字节（UTF-8 不转义非 ASCII） | `44,449` | `24,889`（比 Go `json.Marshal` 口径少 `10 B`，即 `>` 的 HTML 转义差 `30,220 − 30,210`） |
| `instructions` + 未转义紧凑 `tools/list` 合计 | `60,718` | `30,210` |

线上 `supportedVersions` 升级前后均为 `["2026-07-28", "2025-11-25", "2025-06-18"]`；`readOnlyHint=true` 工具集合均为 `{status, inspect, diagnose, snap, watch}` 5 项；线上 `act` `operation.anyOf` 7 支 `type.enum` 依次为 `[["tap","long_press"],["text"],["swipe"],["scroll"],["key"],["double_tap"],["pinch"]]`。`2025-11-25` 与 `2025-06-18` 独立旧协议 `initialize`→`tools/list`→`DELETE`（`204`）→复用（`404`）在升级前与升级后均通过，`instructions` 与 `server/discover` 完全一致（升级后均为 `5,321 B`）。

## 3. 单元测试、反向对照与全量验证（主代理亲测）

以下全量命令在代码与 8 份 `docs/` 收敛、两类独立审查 clean 之后，由主代理在同一工作树上**一次性集中执行**（未重跑“碰结果”），全部通过：

| 命令（均于仓库根执行） | 真实结果 |
| --- | --- |
| `pwsh -NoProfile -File scripts/generate-version.ps1 -Check` | 退出码 `0`：`version source consistent: release=0.99.0 contract=72 android_version_code=105` |
| `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | 退出码 `0` |
| `pwsh -NoProfile -File scripts/test-nonengine.ps1` | 退出码 `0`：列出 `20` 个非引擎包（排除 `internal/engine`），其中 `18` 个有测试包全部 `ok`，`0` 失败（含 `internal/mcp`、`scripts/mcp-probe`） |
| `pwsh -NoProfile -File scripts/test-engine.ps1` | 退出码 `0`：`1216 top-level names, 16 disjoint groups`（默认 16 组并行、单组 5 分钟超时、脚本自检互斥且并集覆盖全部 `-list '^Test'` 顶层用例），16 组全部 `ok`，墙钟 `143.5s` |
| `pwsh -NoProfile -File android-control/test.ps1` | 退出码 `0`：JVM 测试套件全部通过（含 `AndroidNodeAdapterTest PASS` 等），Vitest `2` 个文件 `115` 项测试全部通过 |
| `eval/.venv/Scripts/python.exe -B -m pytest -q eval/tests` | 退出码 `0`：`85 passed in 44.51s` |

测试环境：Windows 10（10.0.19044）amd64，Go `1.27.1`（`GOEXPERIMENT=jsonv2`），JDK `17`（`D:\Android\Jdk\17`），Node `v24.10.0`，pnpm `11.21.0`，Inspect AI `0.3.295`（`eval/.venv`）。

### 反向对照与先红后绿证据（子代理仅跑精确 `-run` 定向测试，未跑引擎全量）

1. **引擎消息先红后绿（2c 定向）**：先写断言后改生产代码，在旧文案下分两批运行精确枚举 `-run` 定向命令（日志存于当时临时工作记录）：
   - 批次 A：12 个顶层测试全部失败（0 通过），32 条子测试失败行、38 处 `error.message` 精确不匹配；
   - 批次 B：21 个顶层测试全部失败（0 通过），18 条子测试失败行、31 处 `error.message` 精确不匹配；
   - 修改生产消息后以**完全相同的两条定向命令**复跑：两批分别 `12/12` 与 `21/21` 顶层测试通过（`43` + `36` 个子测试通过）。全部 33 个顶层用例在后续主代理 `scripts/test-engine.ps1` 全量中再次通过。
   - 覆盖要点：15 组消息精确相等、`Code`/`Details`/`Outcome` 不变、后缀去重不重复、`PRIVACY_CANARY_*` 与树/包名注入标记不出现在 `Message`、无 Markdown 反引号，以及 `app_kill.go:423` 未知播放态原句与无 `retry_parameter` 不变。3 个新顶层测试 `TestErrorMessageSlim*` 均唯一映射到 `G2b`（总顶层数由 `1,213` 变为 `1,216`）。
2. **`note` 编码/双解码器反向对照**：`internal/mcp` 与 `scripts/mcp-probe` 各自的 `TestResultV4DerivedNotesDecoderRejectsTampering` 均先断言基线合法串通过，再断言 12 类篡改必须被拒绝（删一条应出 `note`、多塞无关合法 `note`、颠倒顺序、改动文案 1 字符、第 4 条、重复 `kind`、未知 `kind`、`note` 置于 `recovery` 前、`note` 后插 `json v1`/正文/块/空行等）；另有 `json v1` 兜底抑制（`/warnings`、`/image`、`/image/error`、`/watch`、`/act_watch`、`/wait`、`phase`）与 `structured`/`diagnostic v1` 不含 `note` 的断言。实现审查者静态隔离推演了 5 类关键反例确实只由对应 oracle/守卫捕获。
3. **目录结构反向对照**：`TestWorkflowSchemaRejectsDrift` 新增 4 个 `act` 结构破坏（删 `long_press`、放宽 `double_tap` 收 `ref`、去 `additionalProperties:false`、破坏 `minProperties`）；探针 `TestActOperationSevenBranchesV2`（10 个分支破坏）与 `TestActSelectorSingleLayerMutations`（17 个选择器破坏，含 `snap.region`/`app.query` 守护）均验证拒绝，并验证 `actBranchProperties` 对 `tap`/`long_press` 共享分支的兼容性。
4. **`ToolParams` 离线投影**：35 处 `lost` 集合精确相等（与基线 33 处相比少 1 处 `not`、多 3 处选择器 `minProperties`），4 个选择器字段在投影中 `minProperties` 被剥离且紧邻 `description` 保留 `{ref}`/`{x,y}`/`never mix` 提示。

## 4. 同源干净提交构建与双清单核验

构建源码：干净已提交实现提交 `1712dceaad9cb51d131d96423b9e2913a36e8c91`（构建前 `git status --porcelain` 为空，构建后与探针运行后亦为空）。

由主代理在 PowerShell 中执行（签名密钥库环境变量从用户级读入子进程环境，不回显、不写盘到仓库）：

```text
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

真实结果（四条全部 `PASS`/退出码 `0`）：
- 手机清单 `build/release/manifest.json` 与主机清单 `build/host-tools-manifest.json`：`release_version=0.99.0`、`contract_version=72`、`source_commit=1712dceaad9cb51d131d96423b9e2913a36e8c91`、`source_dirty=false`、`maintenance_evidence=false`（手机清单）、`tool_catalog` 均为 `{count: 14, sha256: d851794a27b883c506a8aa25b8703eaba07251ad3fff2208d53ff84564aba84e}`；手机清单 `android.version_code=105`、签名证书 SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`；`mcp` 协议为 `2026-07-28` 且支持列表顺序 `2026-07-28, 2025-11-25, 2025-06-18`。

| 产物 | 字节数 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | `25,021,832` | `a903faa1cd9fbbb238a7df0de4bd7d541172f748558f8015381bb9413ebc0604` |
| `build/release/manifest.json` | `1,199` | `5a66c1527f8c63f0303ab7d4ae75990d06243d1f1dc1fb61ad6d13473273d097` |
| `build/mcp-probe.exe`（磁盘已替换） | `10,871,296` | `5d05fc5e2424609bf07ce596d814192220d3e4d1a76014578e1de5f701477a91` |

## 5. Redmi 单 APK 保数据覆盖安装

- **设备与转发核对**：`adb devices -l` 仅一台设备 `17efb04a`（`brand=Redmi`、`model=24117RK2CC`、`product=zorn`、`ro.serialno=17efb04a`）。`adb forward --list` 原有且仅有该设备两条归属明确的转发：`17efb04a tcp:18881 tcp:18880`（设备服务）与 `17efb04a tcp:18883 tcp:18882`（手机 HTTP MCP）。本次未新增或删除任何 `adb forward`。
- **安装前状态**：已装 `versionName=0.98.0`、`versionCode=104`、`firstInstallTime=2026-12-03 07:59:15`。准备构建期间 Redmi 控制 App 主进程曾自行退出（只读 `ps`/`dumpsys activity services` 核实主进程不在、`shizuku_server` 在跑，手机 `18880`/`18882` 暂停监听，Windows 侧 `adb forward` 项仍保留故 `18881` 连接被关闭），此前会话已结束且无借入遗留（最后一次会话 `P5288_16` `state=ended`、`cleanup.state=complete`）。因此在无活动会话下安全执行覆盖安装。
- **覆盖安装**：仅执行 `adb -s 17efb04a install -r build/release/control.apk`（未卸载、未清除数据）→ 输出 `Performing Streamed Install` / `Success`。
- **安装后与私有数据保留核对**：`versionName=0.99.0`、`versionCode=105`，`firstInstallTime` 仍为 `2026-12-03 07:59:15`（未变）。`adb -s 17efb04a shell am start -W -n com.mobileuse.vnext/.MainActivity` 冷启动 `Status: ok` / `LaunchState: COLD`。
  - `GET http://127.0.0.1:18881/health` 返回 `{"status":"ok","contract_version":"72","release_version":"0.99.0",...}`。
  - 使用原 `MOBILE_USE_TEST_TOKEN_REDMI`（用户级环境变量读取，未回显、未入库、未作命令行参数）调用 `POST http://127.0.0.1:18881/api/status {}`（带 `X-Mobile-Use-Contract: 72`）返回 HTTP `200`，`can_start=true`，旧会话记录为 `service_restarted` 结束且 `cleanup` 全确认——**原配对/接入密钥在覆盖安装后继续有效**。
  - 从手机 `pm path` 拉取在用 `base.apk` 到临时目录计算 SHA-256：`a903faa1cd9fbbb238a7df0de4bd7d541172f748558f8015381bb9413ebc0604`，与发布清单完全一致（比对后已删除临时拉取副本）。
  - 手机 HTTP MCP（`18883/mcp`）在线，§2.2 线上发现与三协议检查通过。

## 6. Windows 独立探针验证手机 HTTP MCP（磁盘替换 + 独立进程）

- **磁盘替换核验**：运行前计算磁盘 `build/mcp-probe.exe` 的 SHA-256 为 `5d05fc5e2424609bf07ce596d814192220d3e4d1a76014578e1de5f701477a91`，与 `build/host-tools-manifest.json` 记录完全一致。
- **私有配置**：在仓库外 `$env:TEMP\mu-verify-0990\probe-config.json` 生成一次性配置（`base_url=http://127.0.0.1:18881`，`http.listen=127.0.0.1:18883`，`transport=http`，`allowed_origins=[]`，token 从 `MOBILE_USE_TEST_TOKEN_REDMI` 环境变量写入）。运行后立即删除（`Test-Path` 返回 `False` 确认删除）。
- **实际执行命令**（由主代理执行）：

```text
build/mcp-probe.exe -transport http-remote -config <仓库外临时私有配置路径> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
```

- **真实结果**：退出码 `0`，末行 `RESULT PASS`，各项关键检查：
  - `service_remote`：`contract=72 release=0.99.0`；认证与 Origin 门禁（无 token `401`、带 `Origin` `403`、错误 token `401`）均通过；
  - `instructions`：`bytes=5321 source_bytes=5321 source_match=true`（`protocol=2026-07-28`）；兼容 `initialize` `2025-11-25` 同为 `bytes=5321 source_match=true`；
  - `discover_versions`：`2026-07-28,2025-11-25,2025-06-18` 顺序精确；`legacy_2025-11-25` 与 `legacy_2025-06-18` 有会话检查均 `instructions_bytes=5321 tools=14 delete=204 reuse=404`；
  - `catalog`：`tools=14 description=identical schema=semantic_equal`；双清单 `catalog_manifest` 均 `release=0.99.0 contract=72 sha256=match`；`catalog_fingerprint sha256=d851794a…a84e tools=14`；`act_scroll_schema`、`act_key_schema` 与封闭 Schema 守卫全过；
  - 完整 smoke 会话闭环：`status can_start=true` → `start`（`session_mode=virtual`）→ `app_find`/`app_list`/`observe`/`snap`/`wait_for`/`shell_projection`/`timeline_projection`/`inspect`/`act` 全部通过（`both` 模式下所有 `result v4` 文本经探针 `decodeResultText` 解码与 `note` oracle 校验通过）→ `end outcome=executed` → 取消后状态检查 `can_start=true`。

## 7. 覆盖变更行为的最小实机闭环（独立 MCP 客户端 + 探针解码器 oracle）

由主代理在仓库外运行一次性 Python MCP 客户端（仅标准库，`result-mode=both` 请求头 `X-Mobile-Use-Result-Mode: both`，协议 `2026-07-28` 无会话通道并带规范的 `Mcp-Method`/`Mcp-Name` 头与 `_meta`），密钥仅从进程环境变量 `MOBILE_USE_TEST_TOKEN_REDMI` 读取。全部检查 PASS，脚本输出 `CLOSED_LOOP PASS`（退出码 `0`）：

| 验证点 | 线上实测结果 |
| --- | --- |
| 线上 `server/discover` 与 `tools/list` 字节与结构 | `instructions` `5,321 B`（与参考稿原文逐字相等），14 工具描述与 Schema 分别与 V5/V2 相等，`act` 7 支枚举顺序正确（见 §2.2） |
| 局部 `snap(region=[l,t,r,b])` → `note crop_map` | `isError` 为假，`result v4` 末尾紧邻 `end result` 输出唯一 1 条：`note crop_map "map image pixel (x,y) to screen: (floor(l+(x+0.5)*(r-l)/W), floor(t+(y+0.5)*(b-t)/H)); do not rotate; input needs a ready O"`；`structuredContent.image.crop` 存在且 `structuredContent` 递归检查**不含**任何 `note` 键 |
| 独立 `watch` → `note contact_sheet` | `watch`（`fps=2, frames=3`）成功，`result v4` 含规范 `watch ` 行且尾段输出：`note contact_sheet "contact sheet frames are tiled and scaled separately; never use sheet coordinates as screen coordinates"`；`structuredContent` 无 `note` 键 |
| 短时 `wait_for` 超时 → `note wait_timeout` | `wait_for`（`timeout_s=1`、不存在目标文本）返回规范 `wait ` 行含 `trigger=timeout`，尾段输出：`note wait_timeout "wait timed out without cancelling any executed action; read the returned frame or recover a missing observation before waiting again"`；`structuredContent` 无 `note` 键 |
| §4.3 引擎低频错误新 `error.message` 送达（#9 `foreground_changed`） | 对旧 `O` 节点先 `act` 切页后调用 `snap(node=..., strict=true)`，第 1 次即触发 `foreground_changed`（未返回新 O）：MCP `error` 行与 `structuredContent.error.message` 为 `截图目标的前台或任务已变化且未返回新 O；请先 observe 辨认当前窗口与弹窗，勿跨任务沿用旧目标`；同一请求直连 HTTP `POST /api/snap` 返回 HTTP `409`，`error.code` 与 `error.message` 与 MCP **逐字一致** |
| 干净结束会话恢复准入 | `end` 正常返回，轮询 `status({})` 恢复 `can_start=true`；最终复核 `session.state=ended`、`reason=client_end`、`cleanup={state:complete, execution:confirmed, tasks:confirmed, recents:confirmed, display:confirmed}` |

**探针自身解码器对线上报文的验证**：随后由主代理以 `go test -overlay <仓库外 overlay.json> ./scripts/mcp-probe -run '^TestOverlayLiveResultTextFromDevice$' -count=1 -v`（仅精确运行这 1 个临时挂载的测试函数，仓库树零写入）把上述三段真实线上 `result v4` 字符串直接送入 `scripts/mcp-probe` 未导出的 `decodeResultText`：
- `crop_map`：线上文本 `253` B，`decodeResultText` 通过，含 `note` 尾段且解码对象有 `image.crop`；
- `contact_sheet`（独立 `watch`）：线上文本 `297` B，`decodeResultText` 通过（验证了新增顶层 `watch ` 解码与 `contact_sheet` oracle），解码对象 `watch`（含 `fps`）与 `image` 均存在；
- `wait_timeout`：线上文本 `373` B，`decodeResultText` 通过，解码对象含 `wait`。

三段临时 `.v4` 文件在测试通过后立即删除；整个仓库外临时目录 `mu-verify-0990`（含脚本与 overlay 文件）已在全部实机验证结束后整体删除。

## 8. 证据分层、依赖方边界与未执行项

- **已实现 / 已单测 / 已实测分层**：本提案全部代码与文档内容**已实现**；单元测试与反向对照**已单测通过**（由主代理一次集中全量验证）；Redmi `17efb04a` 上的覆盖安装、双端口转发独立探针与最小闭环**已实测通过**。单测结论不替代其他机型实测，线上实测范围限于 Redmi 与本文列出的触发项。
- **磁盘替换**：`build/mcp-probe.exe` 已由 `scripts/build-host-tools.ps1` 原子替换为同源构建产物并通过 `-VerifyOnly` 核验；`build/release/control.apk` 与 `build/release/manifest.json` 位于 `build/release/`。
- **独立进程验证**：新 `mcp-probe.exe` 作为独立 Windows 进程经既有 `adb forward` 双端口转发验收 `RESULT PASS`；最小实机闭环由独立 Python MCP 客户端与探针 `decodeResultText` 完成验证，不依赖任何外部 Agent 宿主缓存。
- **依赖方切换（未由本代理执行，按第 19 条归用户处理）**：外部 Agent/MCP 宿主的配置刷新、重连、工具目录缓存刷新与本地 `SKILL.md` 副本更新均未由本代理触碰或切换；其状态独立于上述发布验收。本次共同 `contract_version` 维持 `72`，HTTP 客户端契约头无需变更，但 MCP 宿主须重连以获取新 `Instructions` 与 `tools/list` Schema。
- **未执行项与原因**：
  1. **真模型 `eval` A/B 对照**：未执行——提案非目标及 §9.1 用户明确确认不跑；因此本记录**不能**用来定量断言真模型通过率、拒绝率或真实 token 账单变化。
  2. **线上逐组触发全部 15 组错误与 9 类 `note`**：未全部执行——§8.2.4 要求的最小闭环覆盖项均已线上实测；其余触发形态由 15 组单测、9 类 `note` 单测与探针正反解析测试覆盖。
  3. **`suite snap`（合成测试 App `com.mobileuse.probe`）与关于页 UI 点击核验**：未执行——前者需单独构建安装测试 App（`docs/runbook.md` §6.1 注明不进入发行包），不在提案 §8.2 默认三项交付范围；后者非最小闭环验收条件，版本与包完整性已由 `dumpsys package`（`0.99.0`/`105`）、`/health`（`0.99.0`/`72`）、在用 `base.apk` SHA-256 与双清单核验充分证明。
  4. **其他机型（如 OnePlus）实机复测**：未执行——用户指定现场红米手机交付，流程 §6 规定实机验证范围服从用户当次约束与变更所涉最小闭环。
