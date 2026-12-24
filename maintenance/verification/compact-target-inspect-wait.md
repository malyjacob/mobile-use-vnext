# 精简树查询、补看详情与等待终帧验证

**涉及实机。** 2026-12-25（UTC+8），OnePlus PKR110，Android 16，虚拟屏和隔离测试靶。主代理亲自执行全量测试、构建部署、独立探针与手机验证。只保留命令、汇总、合成用例和受控结论。

| 项 | 结论 |
| --- | --- |
| 已实现 | [提案 §11](../proposals/implemented/compact-target-inspect-wait.md#11-实现结果) 对应提交 `4b164996cf290ada4591695b1890d0336e7371c9`，基线 `d5b8d046de7b2ed3cfaead34c1dcc907d88f5957`。发行 `0.91.0`、契约 66、versionCode 97。旧请求不兼容。 |
| 已单测 | 非引擎 Go、Android 控制端和评测离线测试通过。引擎首跑 15 组通过，G2b 的三个用例因两处旧夹具假设失败，修正后该组 140 项通过。四项反向对照均能检出故意引入的错误。 |
| 已实测 | 控制 APK 保数据覆盖安装，Windows 探针替换，新进程独立验证手机 HTTP MCP 通过。HTTP 和 MCP 各完成卡片、两只同名开关、非空差分三个场景。另验证控制 App 停止和定时等待文案。 |
| 未验证 | 依赖 Agent 的私有 Skill 和连接由用户管理。未知状态、历史换号等分支仅做主机验证，未运行外部模型评测。 |

## 1. 变更边界和环境

按取舍类推进。调用方看见的是精简对象，按文字补看需要知道标签由哪些完整节点提供。两工具改为先匹配同一个精简快照。补看按公开完整树解释命中，等待只返回新观察与终帧摘要。动作仍使用原目标和输入授权。没有新增设备操作、工具或会话权威。

- Windows amd64，AMD Ryzen 7 5700X，PowerShell 7.7，Go 1.27.1，`GOEXPERIMENT=jsonv2`。设备构建目标 linux/arm64，探针 windows/amd64，均为 `CGO_ENABLED=0`。
- JDK 17.0.20.1，Android SDK 37、Build Tools 36.0.0，Node 24.10、pnpm 11.21.0，评测虚拟环境 Python 3.13.15。
- [版本源](../../release/versions.json) 的 `source_commit=d5b8d04` 标记冻结基线，两份构建清单的 `source_commit` 均为干净实现提交 `4b16499` 的完整哈希，`source_dirty=false`。归档提交不参与本次构建。

## 2. 定向测试、审查和反向对照

### 2.1 关键命令与证明窗口

在仓库根执行，评测命令以 `eval/` 为工作目录。下列是针对本次路径的主要命令。版本生成及反查、格式和差异检查均通过。

```powershell
$env:GOEXPERIMENT='jsonv2'
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
go run ./scripts/toolcatalog
git diff --check
go test ./internal/engine ./internal/client ./internal/httpapi -run '^Test(Inspect|WaitFor|CompactPresentation|CompactTree|ControlWait)' -count=1
go test ./internal/engine -run '^Test(Inspect|WaitFor|CompactPresentation|ControlWait|ControlActivity|ObservationContinuity)' -count=1
go test ./internal/engine -run '^TestWaitFor(PublishedRefs|CompactCard|StateSummaries)' -count=1
go test ./internal/protocol ./internal/observation ./internal/httpapi ./internal/mcp -run '^Test(WaitResult|QueryConditions|CompactPresentationHTTP|CompactButtonAndInspectHTTP|MCPWaitEmptyDeltaThenInspect)' -count=1
go test ./internal/engine ./internal/eventlog -run '^(TestControlLastWorkDetail|TestWaitTriggerEnumOnly|TestWaitForRegexDoesNotLogPattern|TestControlLastWorkShellAndWait|TestInspectDetailedTreeBudgetBoundary)$' -count=1
```

首条三包测试中 client、httpapi 通过。引擎的 `wait_content_test.go` 仍引用已删除的 `newWaitMatcher`，稳定性专用夹具迁移后，随后两组引擎测试分别用时 59.870 s 和 7.297 s，均通过。跨包、控制与日志定向测试通过。

| 关注点 | 证据与范围 |
| --- | --- |
| 准入、文字和状态 | [协议测试](../../internal/protocol/query_test.go) 覆盖旧形状、错误组合和零值往返。[投影与查询测试](../../internal/observation/query_test.go) 覆盖逐段匹配、角色与动作、来源、已知与未知、取消、普通树和差分编码不变。 |
| 详情和预算 | [只读测试](../../internal/engine/readonly_test.go) 核对历史归属、拒绝、租约、整树和独立块字节边界、命中前缀、嵌套去重、未知祖先与上下文。[协议结果校验](../../internal/protocol/query_results.go) 验证详情结构和计数。 |
| 采样与提交 | [等待测试](../../internal/engine/wait_for_test.go) 在 `timeout_s=1` 下直接计数，纯定时零轮询、一次终采且无匹配字段。命中帧复用、失败重置、样本上限（默认 80，守卫用例设为 4）、最后成功帧过旧、图失败、显示变更和撤权分别覆盖。[内容稳定性](../../internal/engine/wait_content_test.go) 核对连续帧和验证阶段摘要。 |
| 终帧与重放 | [跨工具测试](../../internal/engine/wait_target_test.go) 在历史基线还原、空与非空差分下核对最终编号。40、42 个候选分别产生每类 20、21 个对象，检查截断、全量计数与补看前缀。主动修改返回副本，重查 P 时原事实不变且不再采集。覆盖未知导致 absent 无法成立、稳定门未过但终帧 met。 |
| 传输与使用方 | HTTP、Go 客户端、MCP 三种结果模式、探针与 eval 的测试随全量执行。核对正文和结构化事实、旧 OR 迁移、脱敏、Skill 和发现信息一致性。取消篇幅失败条件，保留请求、结果及传输上限。 |

### 2.2 审阅和先失败的用例

草案意见及理由见[提案 §8.3](../proposals/implemented/compact-target-inspect-wait.md#83-记录)。实现审查和正式文档审计分开执行。均接受相应意见，并向审阅者说明理由。下表行号按定位问题时的代码记录。

| 发现及归因 | 修正与复查 |
| --- | --- |
| 实现审查发现 `internal/protocol/query_results.go:58` 的 `WaitResult.Validate` 可接受与计数相悖的结论。新增 `TestWaitResultRejectsContradictoryCondition`，absent 已有命中、unique 有两个候选一个命中却声称 met，修正前均未被拒绝。 | 协议和引擎复用 `QueryCondition`。核对触发与终帧是两个事实，仍允许超时后终帧 met。定向测试通过。 |
| 实现审查发现 `eval/mobile_use_eval/scenarios.py:374` 附近将被动标题变化计入稳定摘要，与 `internal/engine/wait_content.go:48` 不同。W03 等待“已核验”，stable 为真且窗口 5 秒，新增回归修正前模拟到 5000 ms 超时。 | 用 `stability_key` 保持被动文字规则，稳定后再看当前帧。运行 `./.venv/Scripts/python.exe -m pytest -q tests/test_behavior.py -k wait_stability_ignores_passive_title`，修正后模拟 4000 ms 触发 exists，相关行为测试 7 项通过。 |
| 文档核查发现 `internal/engine/control_activity.go:572` 用已冻结的触发原因盖过验证失败。扩展 `TestControlLastWorkDetail`，elapsed 后失败、exists 后撤权和 absent 后取消三例先失败。 | 仅 `controlLastWorkStatus` 为成功时生成等待详情。同步核查控制端、等待重放及错误投影，三例通过。 |
| 同类核查发现 `internal/eventlog/log.go:462` 只过滤字段名，未知触发字符串可写入。新增 `TestWaitTriggerEnumOnly` 先失败。 | 编码器仅接纳六个触发枚举，配合不泄露正则正文的回归通过。 |
| 文档审计发现 `docs/interface.md:1081` 需区分验证未交付树的两种结果。 | 明确 failed 与仅有只读图的 partial 均为 HTTP 503，后者带 `image.read_only=true`。独立只读复检涉及 11 份正式文档和双语 README，208 个本地链接及锚点核查通过，结论 clean。 |

### 2.3 四项反向对照

通过仓库外临时 Go overlay 每次只改一项，以下命令按对应包和用例运行。去掉 overlay 后原用例均通过。临时副本已清理。

```powershell
go test "-overlay=$overlay" ./internal/observation -run '^TestQueryConditions$' -count=1
go test "-overlay=$overlay" ./internal/observation -run '^TestQueryOrigins$' -count=1
go test "-overlay=$overlay" ./internal/engine -run '^TestWaitForPublishedRefsFollowHistoricalBaseline$' -count=1
go test ./internal/observation ./internal/engine -run '^(TestQueryConditions|TestQueryOrigins|TestWaitForPublishedRefsFollowHistoricalBaseline)$' -count=1
```

| 故意改动 | 用例失败的判据 |
| --- | --- |
| unique 只判断 M=1 | 两个同名目标中只有一个满足状态时，误判为唯一。 |
| 允许未知满足 absent | M=0、U>0 时，丢失 unknown。前两项在真值函数移至协议层后也分别检出。 |
| 用父对象编号替代文字来源 | 合成卡片应指向 n9，错误返回 n2。 |
| 用预览编号替代最终快照编号 | 历史基线选中的 n14 被错误写成 n15。 |

## 3. 集中回归

```powershell
pwsh -NoProfile -File ./scripts/test-nonengine.ps1
./scripts/test-engine.ps1
go test ./internal/engine -list '^Test'
go test ./internal/engine -run '^Test[D-I]' -count=1 -timeout 5m
./android-control/test.ps1
# eval/ 目录
./.venv/Scripts/python.exe -m pytest -q
```

| 范围 | 实际结果 |
| --- | --- |
| 非引擎 Go 包 | 20 包通过检查，含 2 个无测试文件的包，40.39 s。 |
| 引擎 | 默认 16 组、1172 个顶层测试，首跑 151.6 s。15 组通过，G2b 中 I01、I02、I03 失败。修正夹具后只重跑受影响的 G2b，按顶层名称清单核对 D–I 共 140 个，127.203 s 通过。 |
| 控制 App | 脚本退出 0，约 15.23 s。包括 JVM 控制提示映射及 Web Vitest 91 项。 |
| 离线评测 | 74 项通过，38.37 s。包括 W03、W07 和同名对象场景。 |

三个失败都定位到 [observation_continuity_integration_test.go](../../internal/engine/observation_continuity_integration_test.go)，只改测试。

- `TestI01EntryPathObservationContinuityAndInspect` 和 `TestI02FixedBaselineDeltaChain` 共用的断言（原第 554 行附近）仍要求整树在外层重复声明详细视图。按 v5 同时断言外层省略、`tree.view=detailed`。
- `TestI03LateCandidateAndPreviewRejected`（原第 1612 行附近）用 `stable=true, timeout_s=1`，准入静态拒绝，无法进入 Preview 屏障。改用合法最短窗口 2 秒，保留 STOP、end、显示代次、显示 ID、归属、到期六类变更。原提交门禁未改动。

## 4. 主机性能对照

下表中三元组依次为 **ns/op、B/op、allocs/op**。单次微基准用于比较工作量，不能据此推断手机响应、模型调用轮次或 token 收益。

### 4.1 精简投影与单帧匹配

运行 [BenchmarkCompactQuery](../../internal/observation/query_benchmark_test.go)。Evaluate 读取已投影的完整快照，Inspect 列测量带来源复核的单帧查询，不含引擎详情分块和传输。

```powershell
go test ./internal/observation -run '^$' -bench '^BenchmarkCompactQuery$' -benchmem -benchtime=300ms -count=1
```

| 合成场景 | Projection | Evaluate | Inspect |
| --- | ---: | ---: | ---: |
| 多段卡片 | 4283 / 4482 / 98 | 264.1 / 32 / 3 | 5412 / 4768 / 109 |
| 64 层重复 | 84093 / 73246 / 710 | 11883 / 1520 / 70 | 56777 / 83809 / 851 |
| 256 长文字叶命中 | 394633 / 87917 / 2313 | 1707419 / 115697 / 262 | 2141975 / 240303 / 2840 |
| 同树无命中 | 395501 / 87917 / 2313 | 1710650 / 114689 / 256 | 2106000 / 202606 / 2569 |

### 4.2 基线与实现的 Engine.Inspect

实现提交前，以当时 HEAD `d5b8d04` 导出临时基线，分别对基线与工作树挂载临时基准。直接注入保留的 O，按 `word` 查找，零命中改用 `lost`。测量引擎调用，计时外单独编码 inspection 对象计算结果字节，未计入 HTTP、MCP 外壳。临时基准及导出目录用后清理。

```powershell
git archive --format zip --output $tempArchive HEAD go.mod go.sum internal
go test "-overlay=$overlay" ./internal/engine -run '^$' -bench '^BenchmarkCompareInspection$' -benchmem -benchtime=250ms -count=1
```

| 输入 | compact 字节 | 基线 | 现实现 | 结果字节，基线 → 现实现 |
| --- | ---: | ---: | ---: | ---: |
| 4 个三段按钮 | 852 | 13160 / 6353 / 92 | 33889 / 14881 / 130 | 969 → 1129 |
| 64 个按钮单链 | 10183 | 4169290 / 1580534 / 15679 | 364319 / 164144 / 1222 | 22650 → 14237 |
| 256 个叶，每项 444 个 ASCII 字符 | 144498 | 2546434 / 472834 / 3255 | 2448793 / 342644 / 1612 | 32325 → 4542 |
| 同树无命中 | 144498 | 1934803 / 119964 / 523 | 2104280 / 198599 / 1037 | 162 → 174 |

深层重复命中的独立展开减少。小卡片及零命中多付出了来源追溯和校验开销。最后两行略超 128 KiB，属于直接注入的压力输入，不能证明超额整树可经接口交付。实际交付边界以专项预算测试为准。来源索引只在需要的补看调用中存在，常驻快照未增加该字段。

## 5. 构建、清单和覆盖安装

### 5.1 构建与主机替换

```powershell
pwsh -NoProfile -File ./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
./scripts/build-probe.ps1 -Isolated
```

发布和主机清单核验均通过。14 个工具，目录 SHA-256 为 `ca1f21dfc79204f217fd2ad4fd13afb4569894f7c417ac20c1759158603e1b38`。发现信息摘要 `bf5142895efa1ba62b57624741d4519372b7a430190d201f8be289855a21e9d7`，仓库 Skill SHA-256 为 `33cbda3565fb4cd7e782dd6f40e00c8b41f91712e611603c5f9ae9be5370bbfe`。

| 磁盘产物 | 字节 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | 24776072 | `4446fa4d7ab7bc912fd700fa5c2cf26cc63442480278ad5ca7722abd0c3653d1` |
| `build/mcp-probe.exe` | 10688000 | `c1b65dc07138617926a09bcfeed0db31ba802f7d4d94e0a7fd7e6f4e2642aef2` |
| `android-control/build-probe/test-target/probe.apk`（隔离靶） | 119258 | `b89db296b7fa423f846244dcc0073e488e6df08f82c519eb8ad60d810a8be7d2` |

旧 Windows 探针 10610176 字节，SHA-256 为 `7c665ef625beae5e40e4ac5a635cbe5756c40896b600afda3e49bbf0bb4c781f`。磁盘文件已替换，独立进程验证见 §6。

### 5.2 单 APK 和测试靶

操作前按 `adb devices -l`、厂商、型号和转发清单核对唯一目标，旧服务会话已结束且可准入，未发现需保留的测试靶任务。以下用变量代替序列号和临时路径。安装前核对现装包与新包的签名，安装后复核包路径、首次安装时间和设备端文件哈希。

```powershell
adb devices -l
adb -s $serial shell getprop ro.product.manufacturer
adb forward --list
adb -s $serial forward --no-rebind tcp:18881 tcp:18880
adb -s $serial forward --no-rebind tcp:18883 tcp:18882
adb forward --list
adb -s $serial shell pm path com.mobileuse.vnext
adb -s $serial shell pm path com.mobileuse.probe
apksigner verify --print-certs $apk
adb -s $serial install -r build/release/control.apk
adb -s $serial install --no-incremental -r android-control/build-probe/test-target/probe.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell sha256sum $installedApk
```

- 正式交付仅 `com.mobileuse.vnext` 一个 APK，内含手机 HTTP MCP。签名证书 SHA-256 为 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。隔离靶 `com.mobileuse.probe` 单独覆盖以提供同名开关场景，证书为 `3edce8dc443bdac533f1d65c94a33aa1c81f9e6519e1785e9dd42c6d1cc8cc36`。
- 两包的新旧签名分别一致，覆盖成功，首次安装时间保持，设备 APK 哈希与对应新产物一致。未卸载、清库或更换配对。按设备归属读取用户级测试环境变量，保留的配对可直接认证。`/health` 确认 0.91.0 / 66，`/api/status` 使用契约 66 返回 200，旧契约 65 返回 409。

## 6. 手机验证

### 6.1 新探针独立接入

核对两条转发同属目标机后，在仓库外创建只供本次运行的私有配置。用已替换的 exe 新启独立进程。

```powershell
./build/mcp-probe.exe -transport http-remote -config $privateConfig -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
```

结果为 `RESULT PASS`。核查在线 Instructions（22085 字节，仅统计）、14 个工具的目录与 Schema，以及 `2026-07-28`、`2025-11-25`、`2025-06-18` 协商。旧会话删除 204，再用 404。正负检查、`inspect v5`、纯时间等待（elapsed，1047 ms）、动作、取消与 end 闭环通过。已删除临时私有配置。

### 6.2 相同场景分别走 HTTP 和手机 HTTP MCP

在同一设备上使用临时断言脚本，认证材料经标准输入传入，不出现在参数中。实际调用如下。脚本只作现场核验，用后删除，复现时可按下述固定步骤重新发请求。

```powershell
$token | ./eval/.venv/Scripts/python.exe -B -X utf8 .state/query66_live.py http card
$token | ./eval/.venv/Scripts/python.exe -B -X utf8 .state/query66_live.py http switches
$token | ./eval/.venv/Scripts/python.exe -B -X utf8 .state/query66_live.py http delta
$token | ./eval/.venv/Scripts/python.exe -B -X utf8 .state/query66_live.py mcp card
$token | ./eval/.venv/Scripts/python.exe -B -X utf8 .state/query66_live.py mcp switches
$token | ./eval/.venv/Scripts/python.exe -B -X utf8 .state/query66_live.py mcp delta
```

每个场景从可准入状态独立 start。用 app.open 确认隔离靶为当前会话所有，检查虚拟屏 ID，再由会话 shell 执行 `am start -W --display <本次显示> -f 0x10008000 -n com.mobileuse.probe/.RefIntentActivity --es scene <场景>`。取 full，确认目标包和显示一致。每次等待核对新 O 及 revision 递增，有 target 时还核对 `wait.observation_id`。MCP 使用 `2026-07-28` 和 `both`，同时比对正文中的观察归属、标记、触发、编号和计数。六个会话共 20 次等待，分别执行 end 并确认 `ended / complete / can_start=true`。

| 场景和条件 | HTTP / MCP 的 elapsed_ms | 两个通道的终帧事实 |
| --- | ---: | --- |
| card，精确 Title A + button + tap，unique | 94 / 51 | 空 delta 仍有唯一父对象。同一 O 补看编号一致，status(P) 可重放。 |
| card，同目标 stable=true、full=true | 1251 / 1241 | exists，质量 stable，交付 full。 |
| card，仅等待 1 秒，附图 | 1301 / 1280 | elapsed，质量 unknown、0 样本、not_sampled，带图。等待结果只含触发和耗时。 |
| card，仅要求稳定 | 1264 / 1239 | stable，质量 stable。 |
| switches，精确 Updates + switch，要求 checked=false，exists | 33 / 33 | 两个同名目标一开一关，T=2、M=1、U=0。met，只返回关闭者。 |
| switches，同条件 unique，窗口 1 秒 | 1026 / 1024 | timeout，unmet。状态过滤后仅一个命中，原目标仍有两个。 |
| switches，同条件 absent，窗口 1 秒 | 1027 / 1018 | timeout，unmet，仍保留该命中编号。 |
| switches，再要求 enabled=false，absent | 36 / 23 | T=2、M=0、U=0，absent、met，matches 为空数组。 |
| switches，正则匹配 Waiting 或 Loading 的完整段，absent | 31 / 28 | absent、met，matches 为空数组。 |
| delta，点击 Toggle 后按 Item 1 和 selected=true 等待 | 82 / 93 | exists、met。以原 full 为基线，更新和子项变更各一条，等待编号与同一 O 补看一致。 |

卡片额外核对了同一对象按 `ref` 和按 `target` 返回相同的完整子树及上下文。精简 button 在详细树上是 view，match 指向卡片，hit 指向原文字子项。详细树独有的子项能按 ref 直接读取，独立角按钮保留。相同条件改查 Title B 或 Title C 均为 0。

### 6.3 控制端 STOP 和文案

```powershell
$token | ./eval/.venv/Scripts/python.exe -B -X utf8 .state/query66_live.py http stop
$token | ./eval/.venv/Scripts/python.exe -B -X utf8 .state/query66_live.py http copy
```

- 独立 card 会话等待不存在的按钮，unique 窗口 35 秒。先确认 `status(P)=running`，检查控制 App 在主屏前台且内存识别到“停止操作”，再用 `adb -s $serial shell input -d 0 tap` 点击已核实的按钮。约 140 ms 后请求返回 `control_revoked`（含 ADB 开销），无等待摘要、无新 O。清理结束后再过 2 秒查原 P，状态 finished，仍无树和等待事实，允许新会话。该窗口只证明撤权和无迟到发布，不承诺撤回既有 Android 命令。
- 定时等待文案检查使用 8 秒窗口。最初虚拟屏预览小窗遮住控制页标题。空虚拟屏一次耗时 13036 ms，隔离靶两次为 8047、8044 ms，均返回 elapsed。核对控制 App 和预览窗位置后仅临时收起当前代次的小窗，不改预览偏好。最后一次隔离靶实读到“正在定时等待”“最多等待 8 秒”和“定时等待结束”，返回 elapsed，8035 ms。计时包含到期后的验证采集。其余枚举文案由 [ControlCopyTest](../../android-control/tests/com/mobileuse/vnext/ControlCopyTest.java) 覆盖，未逐个做手机视觉确认。
- 各次正常会话均已结束。最终重新核对转发归属和状态，`health=ok`、HTTP 200、`ended`、`cleanup=complete`、无当前工作、`can_start=true`。图片仅在内存中查验。未入库原始树、屏幕、日志、私有配置或凭据。

```powershell
adb -s $serial forward --remove tcp:18881
adb -s $serial forward --remove tcp:18883
adb forward --list
Remove-Item -LiteralPath .state/query66_live.py,.state/query66_ocr.ps1
```

仅移除本次建立的两条转发，复核清单为空。外部 Agent 的连接、配置和私有 Skill 未切换。未知值、历史重编号、截断和竞争分支用主机可控夹具验证，手机验证范围限于上述隔离场景。

归档检查覆盖提案、验证记录及状态新增行的 128 个本地链接。文件目标存在，行号按提案基线核对。复核两份清单的源码提交、工具目录和磁盘产物大小与 SHA-256，均与本记录一致。
