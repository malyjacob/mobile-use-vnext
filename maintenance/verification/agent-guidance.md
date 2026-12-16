# MCP 发现信息和可选 Skill 交付验证

涉及实机。2026-12-16 至 17 日（北京时间），主代理亲测。取舍类变更，见[归档提案与四份附件](../proposals/implemented/agent-guidance/README.md)。产品实现提交 `7b8a4debb4fc02a5e1e24e22dd9f97594f6c27e4`，正式发行 `0.71.0`，共同契约 `52`，Android versionCode `74`。独立 [eval 设施和行为评测](eval-agent-guidance.md) 随 `61ce14c` 提交，方案冻结在 `48d14be`。本记录验证交付内容、兼容性与发布闭环。

## 1. 环境与实现

- Windows amd64，PowerShell 7.7，Go 1.27.1、`GOEXPERIMENT=jsonv2`、Go MCP SDK 1.8.0。发行脚本使用 JDK 17、Android SDK 37.0、Build Tools 36.0.0、Node 24.10.0、pnpm 11.21.0。eval 使用仓库虚拟环境、Inspect AI 0.3.295。
- OnePlus PKR110，Android API 36，USB ADB，虚拟屏。安装前后均核对 `adb devices -l` 和 `adb forward --list`，复用该设备的 `18881 → 18880`、`18883 → 18882`。按用户级优先、同名进程级回退读取 OnePlus 专用环境变量。记录不含凭据、设备序列号或业务正文。
- B3 包含 Instructions V3、14 个 Description V4、输入 Schema V1。只有 `act` 改变剥离说明后的结构。保留应用扁平结构、14 个注册名称与顺序、五项只读提示。正式英文 Skill V2 单独交付。未改 HTTP 字段、协议解码器、运行时引擎和控制同步。

## 2. 内容与回归

下列命令在仓库根执行，最后一项在 eval 目录执行。Go 目录导出经管道在内存解析，未保留原始响应。

```powershell
$env:GOEXPERIMENT='jsonv2'
go run ./eval/fixture -export
go test ./scripts/mcp-probe ./internal/mcp -run 'Catalog|Schema|Instructions|ActBranch|Discovery|Skill|Description' -count=1
go vet ./internal/mcp ./scripts/mcp-probe ./eval/fixture
go mod tidy -diff
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
git diff --check
git diff --cached --check
$env:INSPECT_EVAL_TELEMETRY='0'
eval/.venv/Scripts/python.exe .state/agent-guidance/check-production.py
Set-Location eval
.venv/Scripts/python.exe -m pytest tests -q --tb=short --show-capture=no
```

| 证据 | 结果 |
| --- | --- |
| 冻结稿对照 | Go 导出的 Instructions 和 14 项定义与 B3 完整快照相等。按提案 §6.3 规范化的 SHA-256 为 `5e7be2937529e5351d489a0368a753f30f5984df549eb0e49511c2360b5449f8`。Skill 按 LF 计 13,794 B，SHA-256 为 `30b6d727cca252664addef24d8cb9c7f7c95124c7edbcb7a2fe788a504e2cfca` |
| SDK 实际体积 | Instructions 16,800 B，工具数组 37,217 B，合计 54,017 B。数组内描述正文合计 16,017 B、Schema 合计 20,069 B。合计不含 Skill 或 RPC 外壳 |
| 正反向检查 | 初次定向运行命中旧指纹、结构基线、固定措辞、旧探针测试夹具。确认正式导出与冻结稿相同后同步基线，改用真实目录构造变异样本。定向检查通过。八个分支逐个比较 JSON Schema 验证与实际接纳，另区分 app 和等待的跨字段拒绝。删除或重复分支、错置方向和档位、放开坐标、错误默认值、应用根联合、字段说明漂移均能被对应检查发现 |
| 静态检查 | go vet、版本检查、工作区及暂存区空白检查通过。新增测试直接导入已有的 jsonschema-go。首次 tidy 检出原有 x/sys 也由 Android 源码直接导入，执行 `go mod tidy` 归类后 `-diff` 通过，版本未变 |
| Inspect 投影 | 本地临时脚本使用 `mobile_use_behavior("H07")` 默认正式目录与 mockllm。Instructions 和 Skill 各自开关组合 4/4 通过，逐项核对提示正文、14 个工具描述、8 个动作类型和 9 个 app 根属性。模型入口未保留 `not`、`minItems`、`maxItems`、`uniqueItems`。eval 离线套件 64 项通过，32.51 秒 |

本次未重新调用真模型。用户指定的最终视觉取证和编辑窗口文案不做专项行为复测。上表的内容一致性和模拟输入验证无法证明自动触发或成功率增益。

## 3. 全量脚本、归因与审计

- 工作区执行 `pwsh -NoProfile -File scripts/test-nonengine.ps1` 枚举出 23 个包。`build/` 中曾保留的本地实验 Go 文件和 `ref-bench-old` 不完整，三个非版本控制包编译失败。所有正式包通过。未删除或修改实验文件。用 `git checkout-index --all --prefix=<临时导出目录>/` 导出暂存树 `672d624b76f03d3d0e460e58a3bb569813963635`，从其根目录执行同一脚本，18 包通过，其中 16 包有测试。与最终实现提交相比仅两份文档和一份验证记录有差异。
- `pwsh -NoProfile -File scripts/test-engine.ps1` 首轮 G3a 中一个用例失败。按[独立验证记录](recovery-test-synchronization.md)复现并修复测试等待竞态，提交 `e3a58b3`。修正后同一脚本覆盖 960 个顶层用例、16 个互斥分组，全过，91.8 秒。无运行时引擎改动。
- 用户指定跳过提案子代理审阅。正式文档由独立只读审计者核对 8 份文件。对照 `NewServer`、`prepareCall` 和 `DecodeApp` 采纳四项意见，分别澄清发现与工具列表的发布入口、MCP 错误与 HTTP 422 的区别、非生效 target 的嵌套检查和 open 的顶层 app 忽略规则。修订后复检 CLEAN。

## 4. 同源构建与手机覆盖

在干净实现提交执行构建及核验。命令中设备和私有路径均为占位符。

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
Get-FileHash build/release/control.apk,build/mcp-probe.exe
adb devices -l
adb forward --list
adb -s <设备> shell dumpsys package com.mobileuse.vnext
adb -s <设备> install -r build/release/control.apk
adb -s <设备> shell am start -W -n com.mobileuse.vnext/.MainActivity
adb -s <设备> shell dumpsys package com.mobileuse.vnext
./build/mcp-probe.exe -transport http-remote -config <仓库外私有临时文件> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

两份清单核验通过，`source_dirty=false`，实际源码均为上述实现提交。工具目录 `14/0bdfa7134836baead01a8f2006fa15e936263649aaaf5dcc439ac7404e5ab43b`。手机正式签名证书指纹与仓库固定值相符。

| 产物 | 大小 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | 23,547,272 B | `f313af67f351dfcda3d8c26833fb06c48c50471a741edbd612f466b77471fae3` |
| `build/mcp-probe.exe` | 10,190,848 B | `9dc34a7a91586cc2e00da8843aa59957418e764a7f40b12a27357be54ce8087b` |

旧会话 ended、清理 complete、可准入。同签名覆盖从 0.70.0/73 到 0.71.0/74，安装返回 Success。首次安装时间维持 2026-12-03 08:13:48。控制 App 冷启动成功，原接入凭据有效。未卸载、清库、换密钥或重新配对。通过 PowerShell `Invoke-RestMethod` 核对 `GET /health` 及带认证和契约头的 `POST /api/status`，新版本、契约与准入符合预期。

## 5. 独立进程与交付边界

- **磁盘替换**。主机探针旧摘要以 `d6be671e` 开头。新版磁盘文件与主机清单逐字节摘要相符。
- **手机 HTTP MCP**。以新版独立进程执行默认 smoke，结果 `RESULT PASS`。认证与 Origin 正反例通过。当前协议 `2026-07-28` 和兼容握手说明均为 16,800 B，源码比对通过。三个支持版本顺序一致。`2025-11-25` 与 `2025-06-18` 均建立会话、发现 14 工具、执行状态检查，删除返回 204，复用返回 404。工具名称、描述、Schema 语义、只读提示、动作分支和两份清单指纹均匹配。
- **实机闭环**。虚拟会话启动、应用查询、带图观察、独立截图、定时等待终帧、shell 与诊断投影、树检查、带图 BACK、结束、取消全部通过。正常结束回执为 ended 且清理 pending。取消检查后再读状态，确认会话 ended、清理 complete、`can_start=true`。临时配置已删除，原双端口转发保留。
- **未执行项**。未替依赖 Agent 安装 Skill 或重连，未验证外部宿主自动切换。未在手机上遍历八种动作、发送真实提醒、填写表单或借入私人任务。本次验证围绕发现内容和发布所需闭环，未改变 Android 业务逻辑或扩大设备矩阵。
