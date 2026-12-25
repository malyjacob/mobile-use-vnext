# MCP 调用指引与发现投影验证

涉及实机。2026-12-25，主代理执行定向测试、正式构建、OnePlus 覆盖安装、独立探针与页面闭环。只记录受控事实，不留手机树、截图、消息、令牌、序列号或原始响应。

## 1. 范围与结论

分诊为取舍。按[提案](../proposals/implemented/workflow-first-mcp-guidance.md)路线 B 重新分配英文指引。问题证据见提案 §1。用户确认实施、推送及按上一版发布，并明确要求本次只跑定向测试、跳过文档审核。未执行全量脚本及独立文档审计，不作相应通过声明。

- 已实现。基线 `8053230b1aab7067371a7637b56839d8b698b963`，交付源码 `9b633a85024525007d5cebe4bb68015eecc12e26`。发行 0.96.0，契约 70，Android versionCode 102。仅发现正文、等价 Schema、可选手册、探针守卫、测试和版本材料变化。严格接入、执行和结果投影未改。
- 已单测。Windows 10.0.19044，PowerShell 7.7.0，Go 1.27.1 / jsonv2，Go MCP SDK v1.8.0，eval 虚拟环境 Python 3.13.15，Inspect AI 0.3.295。4 个 Go 包 124 个顶层定向测试通过，无跳过。离线投递与投影共 14 项通过，含下述单项修正复验。
- 已实测。OnePlus PKR110 / Android 16 / 虚拟屏，同签名覆盖后原接入密钥可用。独立进程与受控窗口闭环通过。未模拟真实用户提交，未操作用户业务应用。

## 2. 定向检查与反例

在仓库根目录执行。旧目录和新版分别导出到仓库外临时文件，测试不依赖本机取证资料。

```powershell
$env:GOEXPERIMENT='jsonv2'
go test ./internal/mcp -run '^(TestDiscoveryFootprint|TestPublishedSchemas|TestDiscoveryContent|TestMobileUseSkillSync|TestDiscoveryCatalogStyleGuards)$' -v -count=1
go run ./eval/fixture -export
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
go run ./scripts/toolcatalog
go test ./internal/mcp ./scripts/mcp-probe ./internal/observation ./internal/protocol -run '^Test(Discovery.*|Tool.*|ServerInstructions.*|Catalog.*|MobileUse.*|DescriptionCounterexamples|PublishedSchemas|App.*|Snap.*|ActWait.*|ActWatch.*|LiveQuerySchemaMinimum|MCPSharedQuery.*|MCPWaitEmptyDeltaThenInspect|QueuedStatusDiscoveryAliases|WaitEntrySchemas|WorkflowSchemaRejectsDrift|StripSchemaAnnotations|Query.*|DecodeWaitForRegexAdmission|CheckSchemas|CheckLiveCatalog|Schema.*|InstructionsCheck|CompatibilityInstructionsCheck|ActBranchMutations|CheckActKeySchema|HTTPHandlerAuthOriginAndCatalog)$' -count=1 -v
./eval/.venv/Scripts/python.exe -m pytest -q eval/tests/test_delivery.py eval/tests/test_discovery_projection.py eval/tests/test_behavior.py::test_discovery_only_overlay eval/tests/test_behavior.py::test_model_visible_guidance_and_failed_score --tb=short
./eval/.venv/Scripts/python.exe -m pytest -q eval/tests/test_delivery.py eval/tests/test_discovery_projection.py eval/tests/test_behavior.py::test_discovery_only_overlay eval/tests/test_behavior.py::test_model_visible_guidance_and_failed_score --tb=short -k field_hints_survive_projection
```

- 冻结旧版指引、目录、Skill 和提案 §1、§5 的场景。旧目录的 `TestDiscoverySchemaStructureBaseline` 对目标结构先红，只有 snap 有差异。另以原版 fixture 验证旧 oneOf 经 ToolParams 只余说明，新双支测试先红。首次迁移定向运行仅旧内容摘要与指纹不符，核对分层正文、例子、结构后更新。
- 两次实际导出的 14 份 Schema 递归省去说明，保留名为 description 的业务属性。仅把新 snap.region.anyOf 映回 oneOf 后，逐项相等，顺序相同。仅 status、snap、inspect、diagnose、watch 有只读提示。去说明总摘要从 `e376e5c3ae1518090e5535344ea4c0260cb0ed20ff0afdf01b499869dd1371e4` 到 `3d8b8c5dfc4dcfdb4734921bd8f5fc7cffe8b2ebfc5d880beb17d895f9b7ebaa`。含 Instructions、注解和目录的内容摘要为 `7cedef6e91425d266d98ffb844092650590534c091df1c9bab60718967ffe6fb`。
- 结构反例 8 项。恢复旧关键字、删任一枚举、改整数为 number、放宽任一数组边界或误改 app.query 均被拦截。探针独立破坏 region 结构 12 项、局部说明 6 项，另测过期指引、隐藏词、方言、app 例外、动作和按键。说明层删除刷新、把排队说成送达、允许无授权参数的 submit_ref 或错误放行连拍组合均触发对应局部守卫。
- `TestPublishedSchemas` 分开比较形状和 prepareCall。14 工具、8 动作、7 种 app 操作、单独和内联时限、修饰键与提交依赖均覆盖。P 矩形、P 节点、node 与 region 同传、单独 strict=false 均形状可过但解码拒绝。三项、五项或小数矩形两者均拒绝。越屏判断留给运行时。另核对共用查询、正则、未知与假、唯一性、超时仍命中、空差分与排队双键。
- Skill 触发元数据和 14 工具覆盖保留。19 个完整示例经 prepareCall，包括 app 3、snap 4、inspect 2、独立等待 6、act 2（内联等待带图、连拍）及 status、start 各 1。全局另验四类 snap、内联等待与 app 描述两例。
- 首次主代理离线测试 13 通过、1 失败。字段提示断言把内联的 “with” 写死为独立入口的 “when”。改查同字段的 `Minimum 2` 和 `stable=true` 后单项通过。没有改动产品默认值或评测生产代码。

## 3. 体积、重复与宿主投递

按相同 SDK 的 TestDiscoveryFootprint 和 LF 正文统计 UTF-8 字节。数组已含描述与 Schema。

| 口径 | 0.95.0 | 0.96.0 |
| --- | ---: | ---: |
| Instructions | 22,996 | 16,219 |
| 14 描述 | 20,661 | 14,900 |
| 14 Schema | 27,612 | 28,157 |
| SDK 工具数组 | 49,480 | 44,187 |
| Instructions 加数组 | 72,476 | 60,406 |
| 可选 Skill | 20,469 | 21,745 |

act 描述 5,086 → 3,592，app 描述 3,004 → 2,268。Skill 的 LF SHA-256 为 `e8a70746a74fdc2bea249dc89a04416074374f3b9f4dc550a8b8b150b470cf74`。字节仅作诊断。

两版均以 16 份文本按 `(?<=[.!?])\s+|\n+` 分句，去首尾空白、前导连字符与空格、反引号后转小写，计长度至少 50 的句子出现过的文本数 n。重复句 9 → 5，Σ(n−1) 为 13 → 5。保留的五项各有调用点。

| 重复 | 原因 |
| --- | --- |
| snap 与 watch 准入续租且保留 O | 两种时点均不能从排队推断已采集 |
| act 与 Skill 的自动提交后禁二次提交 | 避免不可逆重复 |
| status 与 diagnose 的显式引用续租 | 防止用无参查询保活 |
| wait_for 与 Skill 的连续三帧 | 短预算反例需要精确判据 |
| app 与 Skill 的数组 find 正例 | 两种阅读入口都可直接复制 kind |

完整 FIFO 限制归全局。用户沟通从 app 移到交还段。等待预算、退出原因和状态读法在工具旁保留短提示，标题早到、同帧双条件与写入分支交给案例。delta 还原和分轴公式在全局，Skill 用跨 full 回跳和像素算例演示。树与视觉限制、严格失败重新定位、借入与草稿保护涉及重放和丢失风险，各自保留现场提醒。

内存 MCP 与 mockllm 两种 Skill 开关均收到相同 14 工具、同一说明及描述。Skill 仅开启时投递。act 八分支、app 九属性、snap 字符串三枚举和整数数组均可见。固定投影仍丢失 33 个键路径，见 [逐路径断言](../../eval/tests/test_discovery_projection.py)。

| 位置 | 丢失项 | 保留的调用提示 |
| --- | --- | --- |
| snap 2、app 2 | 数组 minItems / maxItems | 四整数及半开边界，1–16 个非空白词 |
| inspect 7、wait_for 6、act 内联共用部分 6 | 各入口 if / then、target 的 minProperties、if / then 及 state 的 minProperties，另有 inspect.not | 目标至少一项，match 需 text，state 非空及依赖目标，until 依赖目标，ref 排除 target |
| act 其余 10 | 根和内联 not，tap、long_press、key 分支 not，text 的 if / then，修饰键 minItems / maxItems / uniqueItems | 连拍互斥、稳定最短时限、bubble 仅引用、提交与快捷键限制 |

旧 oneOf 的内存反例再次仅余说明。上述检查验证投递，未测真实模型决策、费用、成功率或其它宿主的裁剪。

## 4. 场景对照

下表为人工核对指引，不把历史样本计入本次实测。I1–I7 按 [Instructions](../../internal/mcp/schema.go) 一级标题顺序编号，D 为具体工具描述，J 为字段，K 为 [Skill](../../skills/mobile-use/SKILL.md) 节号，K0 是开头恢复表。

| 已有证据 | 可接受下一步 | 禁止推论 | MCP 主落点 | Skill 增量 |
| --- | --- | --- | --- | --- |
| #3–4 查找误用 action | 用 kind 和查询数组 | 误用属于别名 | D app、I2 | K1 给出可复制请求 |
| #11–18 弹窗与基线变化 | 先看新 O，按 base 复原 | 横跨任务重放或串接 delta | I3、I6 | K2 跨 full 回跳 |
| #79–80、163–165 严格截图拒绝 | 刷新定位 | ready 证明身份 | D snap | K3 普通旧裁剪反例 |
| #51–56 写后警告 | 核清全文、目标与缺失步骤 | 前缀一定是提示 | D act、I6 | K5 草稿、搜索、重要提交 |
| #90–116 标签提前出现 | 查选中状态、未知和实际列表 | 标题证明排序或加载完成 | I4、J state | K4 回复与热门页 |
| #121–177 标签差异 | 看实际期号或有限正则 | 入口文案必定出现 | J match | K4 地区拼写 |
| #117、212、279、293 稳定超时 | 读终帧决定是否继续 | 超时即失败 | D wait_for | K4 短预算案例 |
| #200–202 展开截断与触摸警告 | 缩窄、核对新焦点 | 五块就是全部候选 | D inspect、I5 | K2 十个匹配与坐标竞争 |
| #222–257 星标和缩放 | 比较局部变化或取图 | 已持久化或需重放 | I5、D act | K2 星标和 K3 图表 |
| #272、307–310 自有任务与收尾 | 保护编辑窗口，按需查 end P | 可准入即清完 | I7、D end | K8 区分查询和编辑 |
| target_changed、stale_screen | 观察并重定位 | 降低严格性可核实身份 | D snap | K0、K3 |
| foreground_changed | 优先读附带 O 和提示 | 可跨窗追点 | I6、D act | K0、K2 |
| not_executed | 核认领、恢复和输入权 | 一定还可用旧 O | I2、I6 | K0 纠正原因 |
| executed 后缺图或树 | 只补缺证，说明错过时刻 | 为补图重做 | I4–6 | K0、K3 闪现 |
| partial 或 uncertain | 核阶段、查 P 和回执 | 草稿仍在即未提交 | D act、I6 | K0、K5 旧回执 |
| 读回警告 | 核对完整值与目的地 | 据长度重写 | I6 | K0、K5 两阶段 |
| 超时、无匹配、树未变 | 查终帧和未知候选 | 无未知即达成 | I4–5 | K0、K4 双条件 |
| 取消、撤权、借入拒绝、清理待定 | 按会话事实停手或交还 | 取消等于撤回 | I6–7 | K0、K8 |
| 等用户返回 | 按需 keepalive | O 窗口也延长 | D keepalive | K7 暂停前决策 |
| 手机提醒 pending | 等用户或可靠证据 | 已读、授权或应重发 | D notify | K7 选一个渠道 |
| 重复排队 | 看 schedule 和 coverage | 缺记录证明未执行 | D diagnose | K6 改变路线 |
| 非界面诊断 | 核退出、截断和授权 | shell 自动绑定虚屏 | D shell | K6 回到 UI 入口 |
| 借入任务和 owned 草稿 | 逐窗交还并查位置 | 重试选项授予移除权限 | D app、end | K7–8 交还后再认领 |

## 5. 正式交付与实机

由主代理从干净实现提交依次执行。签名与载荷、共同提交、版本和指纹核验通过，`source_dirty=false`，手机清单 `maintenance_evidence=false`。

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
```

| 产物 | 核对结果 |
| --- | --- |
| 工具目录 | 14 项，`bffa54b6dfab985d4b9c96292506a3440704348e7a89f0de384f5ccb5886ace0` |
| control.apk | 24,825,224 字节，SHA-256 `dc02137086f02a7a94c38ca4aac78c3da27bd3ad4b1860583bb104aeb7438e2e` |
| manifest.json | SHA-256 `21e93a965d1639e6c2885f8c57d05eaceed0b2ff5935d3f20305ecd9419be349` |
| 正式签名证书 | SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7` |
| Windows 探针 | 10,700,800 字节，SHA-256 从 `a33a50c636527e8d889bcb2a66da4e535fe0bbe08921abfabb268f84aa1f7b39` 变为 `cf7b443f65c64397bd1ae84b359e4c1eed02f9f03f985fed15ef10ee843d7a2b`，磁盘与主机清单一致 |

`$serial` 是已核对的 OnePlus。原 18881 指向同机 1888，实际服务监听 18880，未向 1888 发送认证数据。保留原映射，为设备服务用 tcp:0 分配 59815 → 18880，MCP 复用同机 18883 → 18882。访问前、安装后、启动探针及独立客户端前分别复核归属。仅用 MOBILE_USE_TEST_TOKEN_ONEPLUS，Windows 用户级优先，进程级兜底。组合命令受执行环境策略拒绝，拆分身份核对、安装、启动与受控临时配置步骤后完成。

```powershell
adb devices -l
adb forward --list
adb -s $serial shell getprop ro.product.brand
adb -s $serial shell pm path com.mobileuse.vnext
adb -s $serial shell sha256sum $base
$port = (adb -s $serial forward --no-rebind tcp:0 tcp:18880).Trim()
adb forward --list
adb -s $serial install -r build/release/control.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell dumpsys package com.mobileuse.vnext
./build/mcp-probe.exe -transport http-remote -config $cfg -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
$token | & ./eval/.venv/Scripts/python.exe -X utf8 "$env:TEMP/workflow-first-096/verify.py"
adb -s $serial forward --remove tcp:59815
adb forward --list
```

- 安装前旧 base.apk 与 v0.95.0 正式发布附件 SHA-256 相同。通过转发用 Invoke-RestMethod 检查 GET /health 和认证 POST /api/status，原会话 ended，can_start=true。覆盖安装 Success，冷启动正常，在用 APK 与清单摘要相同，102 / 0.96.0，health 正常、契约 70、原密钥认证 200、虚拟模式可准入。未卸载、清库或重新配对。
- 新独立探针 RESULT PASS，无跳过。两种发现入口说明均为 16,219 字节且与源码一致，支持 2026-07-28、2025-11-25、2025-06-18。两个兼容版本各 14 工具，删除会话 204、复用 404。目录与两份清单一致。准入、查询、观察、截图、等待、投影、补看、动作、结束和取消通过。仓库外私有配置在 finally 删除并确认不存在。
- 另用仓库外临时 Python 标准库客户端经 18883 发起无会话 JSON-RPC，标准输入接收密钥。先比较 server/discover 和 tools/list 与新导出，14 项描述、Schema、只读提示及全局说明一致。status 可准入，start `P1691_17` 开虚屏，数组 find 只命中受控测试包一次。先确认同包主屏任务为零，再 open 手机已有的 `com.mobileuse.probe`，任务 3200 为 owned，无需另装测试 APK。
- `O5993_7` 上 inspect 唯一定位同任务第二页导航按钮 n14，目的页按钮此前不存在。`P1691_21` 点击一次，内联 wait_for 指定唯一目的控件、full=true、省略时限，executed，trigger=unique、condition=met、total=1。核对 `O5993_8` 同任务、匹配 ref 和第二页状态。证据足够，没有额外等待或重放。
- 屏幕 1264×2780。两次 snap 各返回一张 JPEG，核对 JPEG 头尺寸、整屏元数据和预期 crop。每张抽取左上、中心及右下像素，按两个轴分别缩放像素中心、加原点并下取整，均在半开区域内。未对映射坐标派发输入。

| 入口 | crop | JPEG | 三处回投 |
| --- | --- | --- | --- |
| 起始 P 分带 middle，`P1691_22` | [0,834,1264,1946) | 1024×901 | (0,834)、(632,1390)、(1263,1945) |
| 新 O 屏内矩形，`P1691_23` | [126,173,1137,1390) | 851×1024 | (126,173)、(631,782)、(1136,1389) |

两次只读后 status(O) 为 ready / effective。list 核对仅一个自有测试窗口，无借入任务或草稿。`P1691_25` 结束后先 pending，1.5 秒后按结束 P 复查 complete，status({}) 再次可准入。仅移除本次临时映射，原有两条不变。依赖 Agent 的配置、重连、目录与本地 Skill 副本由用户管理，本次未切换。
