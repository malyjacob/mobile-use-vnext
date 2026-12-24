# compact 树的卡片文字、资源名与两块差分验证

涉及实机。2026-12-24 在 OnePlus PKR110 的虚拟屏上验证，业务应用未参与。主代理执行两份全量脚本、同源构建、覆盖安装、探针接入和实机判定。

## 1. 范围和环境

- [归档提案](../proposals/implemented/compact-tree-presentation.md)按取舍处理。实施前复核基线 `b7c14df25a2a395a67be734c7d5d4b111ffc0049`。实现提交 `d49ebf71de20ddaa3c550c7622a438cb6a17c61f`，发行 `0.90.0`、共同契约 `65`、Android versionCode `96`。版本源中的 `source_commit=b7c14df` 标记冻结基线，发布清单的源码字段指向实际实现提交。
- Windows amd64、PowerShell 7、Go 1.27.1、`GOEXPERIMENT=jsonv2`。手机为 Android 16（SDK 36），原控制 App 为 `0.89.0 / 64 / 95`。
- 公开差分由五块迁移到 `updates` 和 `children`。HTTP、Go 与 MCP 共用结构，MCP 普通树正文升级为 `tree v8`。详细树、`inspect v4`、`result v4`、输入授权、内部 `delta.set` 与工作调度不变。

## 2. 回归、反向对照和审查

### 2.1 定向命令与归因

在仓库根目录运行。下列命令包括首次复现和修正后的检查。`$overlay` 表示各次在仓库外临时创建的 Go 替换表，未修改发布源码。

```powershell
$env:GOEXPERIMENT='jsonv2'
go test ./internal/observation -run '^TestReadV8FixedBaseline$' -count=1
go test ./internal/observation -run '^TestCompact(Card|Resource)' -count=1
go test ./internal/observation -run '^TestCompact(Card|Resource|Purification|Projection|Geometry|Pruning)' -count=1
go test ./scripts/mcp-probe -run '^Test(V8EmptyDeltaFallbackNeverHidesUpdates|BothModeComparesDeltaBodyAgainstStructured)$' -count=1
go test ./internal/protocol -run '^TestReadDeltaRejectWire$' -count=1
go test -count=1 ./internal/protocol ./internal/observation ./internal/treetext ./internal/mcp ./internal/httpapi ./internal/client ./scripts/mcp-probe ./internal/engine -run '^Test(ReadDelta.*|ReadV8.*|V8.*|TreeText.*|ObserveCompact.*|CompactPresentation.*|ObserveRejectsMalformedCompact.*|I04ActualProjectionPruningDeltaTopology|DeltaCostGate.*|CanonicalJSONCoversManifest|Discovery.*|MobileUseSkillSync)$' -timeout 5m
go test ./internal/mcp -run 'TreeText|Result|Canonical|Catalog|MobileUseSkill|Caller|Discovery|ServerInstructions|Parity' -count=1 -timeout 4m
go test -overlay $overlay ./internal/observation -run '^TestCompact(CardProtectedShapes|ResourceAfterHoist|ResourceActionBoundary)$' -count=1
go test -overlay $overlay ./internal/observation -run '^TestRead(DeltaInvalidFinalGraph|V8RestExhaustive|V8LongAppend)$' -count=1
go test -overlay $overlay ./internal/observation -run '^TestCompactVerificationSizePairs$' -count=1 -v
```

| 证据 | 结果与处置 |
| --- | --- |
| A、B 先红 | 原有 [projectCompactNodes](../../internal/observation/read.go#L151) 只提升纯文字且在提升时移除资源名，未处理被动后代的证据。首轮 5 项失败。增加[卡片复核](../../internal/observation/card_text.go#L10)和[结构完成后的资源名处理](../../internal/observation/read.go#L355)后，定向与全包测试通过。 |
| A、B 反向对照 | 临时放行仅露 4 px 的第二按钮、允许匿名操作条、放宽角区 1 px、清掉数字短名、允许跨动作传播，均触发对应反例。正式实现中 `TestCompactCardProtectedShapes` 的 8 个合法负例与展开对照的逻辑树、规范 JSON、正文相同，误合并 0。另测原节点 32/33、角色变化、几何边界及四种动作。 |
| C 先红与迁移 | 固定 full 用例在旧实现得到五块 JSON、v7 短头，不能按新模型读取 `updates`。改用 [ReadDiff 与 ReadApply](../../internal/observation/read_diff.go)。迁移中嵌套子项解码及 I04 空标签对照暴露了定义嵌入和空切片复制问题，按专用子项解码，`CloneOwn` 保留空标签。更新 MCP 旧计数、列表结构及指引摘要断言后通过。 |
| C 反向对照 | 临时禁用 `rest` 或只收集其前面的显式引用，分别出现成本选择错误、长追加正文增至 7,953 B 和重复边漏检。正式实现 1,500 项尾部追加只写继承和新增项，树块不超过 100 B。 |
| 独立只读实现审查 | 采纳无基线也能识别的图冲突检查，理由是 JSON 与正文必须拒绝相同的已知矛盾。新增 7 个错误输入在修正前被接受，覆盖自引用、已知根被引用或排除、多根、同一旧孩子被多个父排除等。[ReadDelta.Validate](../../internal/protocol/read_delta.go#L70) 和 [deltaRefs.list](../../internal/protocol/read_delta.go#L137) 修正后通过。有赖原 full 的存续、迁移与环仍由还原校验。 |
| 探针 | [result_semantics.go](../../scripts/mcp-probe/result_semantics.go#L300) 的空差分兜底曾漏掉更新。两项对照先红，改用实际可读块标志后通过。另核对双通道中正文中段失行、尾标仍在时不能误报成功。 |
| 输入及消费端 | [引擎用例](../../internal/engine/compact_presentation_test.go) 覆盖父子点击、目标变化拒绝、严格截图、补看、视觉与等待、角色变化换基线及回退。候选正文 799/1,000 可选，800/1,000 与 801/1,000 拒绝。HTTP、客户端、MCP 三种结果模式、探针及离线历史消费分别有回归。上面的跨包正则未匹配 `treetext` 包用例，该包由全量脚本覆盖。 |
| 独立只读文档审计 | 审计 11 份正式文档及两份 README。采纳 `docs/architecture.md:255` 的位置变化分类条件与 `docs/interface.md:736` 的图片及包装节点裁剪前提，避免把条件分支写成普遍规则。复检 clean，198 个链接目标通过。实现与文档审查取舍已分别反馈。 |

### 2.2 同一 v8 编码器下的合成树

临时 `TestCompactVerificationSizePairs` 复用 [newCardFixture](../../internal/observation/card_text_test.go) 与 [resourceCardTree](../../internal/observation/resource_text_test.go)。A 对照只关闭卡片分支，双方均处理 B。B 对照取最终资源名处理前的相同结构。组合样本同时放置两种对象。逐例确认原完整树字节不变，数值为整份 compact full 的字节，行数扣除根、头、空行和尾标。此表不计外层消息。

| 合成输入 | JSON 字节 | 正文字节 | 非根节点行 |
| --- | ---: | ---: | ---: |
| 右角按钮，标题高 141 | 435 → 299 | 120 → 103 | 6 → 2 |
| 左角按钮，标题高 127 | 435 → 299 | 120 → 103 | 6 → 2 |
| 说明文字跨角区 1 px | 435 → 435 | 120 → 120 | 6 → 6 |
| 被动中文，另有独立操作 | 339 → 320 | 109 → 92 | 3 → 3 |
| 被动时长，另有独立操作 | 332 → 332 | 102 → 102 | 3 → 3 |
| 卡片与资源名组合 | 614 → 459 | 180 → 146 | 9 → 5 |

### 2.3 生成与字节成本

```powershell
go test ./internal/observation -count=1 -v -run '^TestReadV8' -bench '^BenchmarkReadV8$' -benchtime=5x -benchmem
```

[小列表穷举](../../internal/observation/read_v8_test.go#L57)固定 0–4 个旧孩子，加入一个外父引用和一个新增定义。2,364 个变化序列逐一实编显式列表与所有可继承片段，最短字节及同长顺序一致。提案中 125,663 个序列来自设计阶段的独立模型，未计入产品测试。

[合成基准](../../internal/observation/delta_benchmark_test.go#L156)在 Ryzen 7 5700X 主机上每项 5 次。前三列成本包含生成、还原检查和编码。三基线行的成本包含三次计算，大小取最后一份。单位均为字节，时间与分配次数另列。

| 输入 | ns/op | B/op | allocs/op | delta JSON | delta 正文 | full JSON | full 正文 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| long | 1025920 | 692212 | 2065 | 12391 | 12339 | 24761 | 16467 |
| dense | 963060 | 804548 | 3905 | 13057 | 4656 | 13240 | 4946 |
| alternating | 1994920 | 1696870 | 6626 | 15965 | 5781 | 23908 | 7486 |
| deep | 1001300 | 846486 | 4204 | 5928 | 6534 | 18321 | 10760 |
| near_budget | 1835620 | 1516505 | 2064 | 118701 | 118649 | 131071 | 122777 |
| three_bases | 3240840 | 1758897 | 6196 | 108 | 56 | 12478 | 4184 |

将上述正文大小代入引擎门槛，`dense` 和 `near_budget` 会回退 full。这是由主机字节数推算的选择，不能据此判断手机端耗时或业务页面收益。

## 3. 集中测试和静态检查

```powershell
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
$env:GOEXPERIMENT='jsonv2'
go run ./scripts/toolcatalog
go vet ./internal/observation ./internal/protocol ./internal/treetext ./internal/client ./internal/httpapi ./internal/engine ./internal/mcp ./scripts/mcp-probe
./eval/.venv/Scripts/python.exe -m pytest -q eval/tests/test_behavior.py eval/tests/test_transfer.py eval/tests/test_oracles.py eval/tests/test_report.py --tb=short
pwsh -NoProfile -File ./scripts/test-nonengine.ps1
pwsh -NoProfile -File ./scripts/test-engine.ps1
go test -count=1 ./internal/observation
go vet ./internal/observation
```

目标构建在独立 PowerShell 环境执行。

```powershell
$env:GOEXPERIMENT='jsonv2'
$env:GOOS='linux'
$env:GOARCH='arm64'
$env:CGO_ENABLED='0'
go build ./...
```

- 版本生成及检查、目录校验、改动包静态检查、linux/arm64 目标构建通过。离线 25 项通过，用时 85.63 秒。T02 的两次差分共用同一 full，后一次只更新标题。换父、恢复默认和清空另有离线对照。
- 非引擎脚本运行一次，40.49 秒，20 个包中 17 个通过、2 个无测试，观察包失败。`TestCheckedWireAndStrictTriBool` 的 10 个分支在原 `internal/observation/purification_test.go:659` 要求公开更新行显式给出五种布尔的已知默认值。该要求适用于内部字段补丁。保留内部断言，公开完整行改查默认省略、非默认与未知值，以及JSON 解码后还原。[修正后的测试](../../internal/observation/purification_test.go#L657)随观察包全部通过，6.553 秒，单包 `go vet` 通过。未重跑全量脚本。
- 引擎脚本运行一次，1,171 个顶层用例，16 组全部通过，133.7 秒。

## 4. 同源构建和设备安装

在干净实现提交上构建。手机与主机清单的 `source_commit` 均为 `d49ebf71de20ddaa3c550c7622a438cb6a17c61f`，`source_dirty=false`，版本和契约一致。目录含 14 个工具，SHA-256 均为 `222957900295eb9a791523ffe2892ab8bfcbe89e7c375628f3b1a050ed38ff33`。

```powershell
pwsh -NoProfile -File ./scripts/build-release.ps1
pwsh -NoProfile -File ./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File ./scripts/build-host-tools.ps1
pwsh -NoProfile -File ./scripts/build-host-tools.ps1 -VerifyOnly
pwsh -NoProfile -File ./scripts/build-probe.ps1 -Isolated
Get-FileHash -Algorithm SHA256 -LiteralPath 'build/mcp-probe.exe','build/release/control.apk','android-control/build-probe/test-target/probe.apk','skills/mobile-use/SKILL.md'
```

两份清单均核验通过。磁盘文件及签名另以 `Get-FileHash`、`aapt2 dump badging`、`apksigner verify --print-certs` 和 APK 内文件检查核对。

| 文件 | 字节 | SHA-256 |
| --- | ---: | --- |
| 原 Windows 探针 | 10,641,408 | `1ee8c06409847f1837db79db264eba3ad839e232ccb10202aebd6b96c3903da7` |
| `build/mcp-probe.exe` | 10,610,176 | `7c665ef625beae5e40e4ac5a635cbe5756c40896b600afda3e49bbf0bb4c781f` |
| `build/release/control.apk` | 24,645,000 | `d27d43e5f89da19b996d6a4534c8a81c280d6a6d95ef222255e2a9fe2e611640` |
| `android-control/build-probe/test-target/probe.apk` | 119,258 | `6029d90162ef77f0cae025d8a8e3c0c7bad5264c4ef6f99abad24c6d9f30ad79` |

正式交付为单个 `com.mobileuse.vnext`，签名证书 SHA-256 为 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。APK 中 `lib/arm64-v8a/libdevice_service.so` 11,141,280 B，`lib/arm64-v8a/libdevice_mcp.so` 9,765,024 B，`assets/shizuku/u2.jar` 3,306,229 B。隔离测试靶 `com.mobileuse.probe` 签名证书 SHA-256 为 `3edce8dc443bdac533f1d65c94a33aa1c81f9e6519e1785e9dd42c6d1cc8cc36`，单独安装用于实测。

以下命令的 `$serial` 为核对后的唯一 OnePlus 设备。接入前用 `adb devices -l`、设备厂商、型号及转发表核对目标。主机两端口原无转发，使用 `--no-rebind` 建立。按[密钥规则](../../AGENTS.md)读取对应变量，未记录密钥、私有配置或设备原始响应。

```powershell
adb devices -l
adb -s $serial shell getprop ro.product.manufacturer
adb -s $serial shell getprop ro.product.model
adb forward --list
adb -s $serial forward --no-rebind tcp:18881 tcp:18880
adb -s $serial forward --no-rebind tcp:18883 tcp:18882
adb forward --list
py -3 -B -X utf8 .state/compact_v8_live.py status 64
adb -s $serial install -r build/release/control.apk
adb -s $serial install --no-incremental -r android-control/build-probe/test-target/probe.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
py -3 -B -X utf8 .state/compact_v8_live.py status 65
```

前后分别用 `dumpsys package`、`pm path` 和设备 `sha256sum` 核对。控制 App 旧包 SHA-256 为 `70f69963f4ebf89f6eccbf6e47cc5bc57d11c8381bd3aad71cd9b07a83b0d94d`，测试靶旧包为 `c5be4f85a73b09fefd88416f32a0c61a52eb0f86ee1d380e0018b613781a2ee9`。安装前会话已结束且收尾完成。两次同签名覆盖均成功，安装后两包哈希与表中各自文件一致，首次安装时间不变。没有卸载或清库，原凭据仍可使用。`/health` 返回 200 和 `0.90.0 / 65`，当前可准入。旧契约 64 的普通 `status` 返回 `409 contract_mismatch`。

## 5. 独立进程与宿主状态

`py -3 -B -X utf8 .state/compact_v8_live.py smoke` 在仓库外创建私有临时配置，启动以下独立进程，结束后核实配置已删除。

```powershell
./build/mcp-probe.exe -transport http-remote -config $privateConfig -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
```

- 新探针通过手机 HTTP MCP 返回 `RESULT PASS`。`2026-07-28` 的 `server/discover` 与 `2025-11-25`、`2025-06-18` 的兼容初始化均取得匹配的 20,956 B 指引。14 工具和双清单一致。认证、Origin、v8 full、`inspect v4`、等待、图片、动作、收尾与取消检查通过。
- [发现回归](../../internal/mcp/discovery_test.go)与 [schema 回归](../../internal/mcp/schema_slimming_test.go)核对发现内容及请求结构。发现摘要 `92173a9bb9f23609a5b339bce940b604b9b620466a8f0910c5f44c96bfb85ae2`，输入结构摘要保持 `e39fb779af20cecab0b3106661fa878da6a801ab7654e87827a4c16adb8359fa`。
- [仓库 skill](../../skills/mobile-use/SKILL.md)原始与 LF 均为 14,967 B，SHA-256 为 `7e2ab872d2c4f0a7a3c0fa51c698d1b987496c1cbb8e5046de0f968cb33dd515`。英文、14 工具、示例与大小门槛由 [skill_test.go](../../internal/mcp/skill_test.go) 校验。宿主 `.agents/skills/mobile-use/SKILL.md` 仍为 14,958 B，SHA-256 为 `ff318d7188c6e72b62a1b8eb1e1728a109057fc9608a1e7d632ac8947ce4df1f`。按约定未刷新该副本，未修改依赖 Agent 配置或重连。可确认磁盘替换和新进程接入，不能据此确认依赖方切换。

## 6. 两条通道分别复位实测

以下为实机步骤的临时驱动入口。驱动只在内存中处理树，结束后已移除。场景入口见 [RefIntentActivity](../../android-control/test-target/app/src/main/java/com/mobileuse/probe/RefIntentActivity.java)。每次调用前核对 OnePlus 和两条转发的归属。

```powershell
py -3 -B -X utf8 .state/compact_v8_live.py mcp card
py -3 -B -X utf8 .state/compact_v8_live.py mcp card resource delta
py -3 -B -X utf8 .state/compact_v8_live.py http card resource delta
py -3 -B -X utf8 .state/compact_v8_live.py status 65
adb -s $serial forward --remove tcp:18881
adb -s $serial forward --remove tcp:18883
adb forward --list
Remove-Item -LiteralPath .state/compact_v8_live.py
```

### 6.1 方法与异常

- 每个场景先确认 `can_start`，经服务进入新的虚拟会话。用 `app open` 确认测试包归属为 `owned`、显示与会话一致。在受管 `shell` 中以 `am start -W --display <本会话显示> -f 0x10008000 -n com.mobileuse.probe/.RefIntentActivity --es scene <card、resource 或 delta>` 复位。核对前台、显示、初始计数和完整观察。各通道分别执行 `observe`、`inspect` 和所需的 `act`，会话准备、状态与收尾经 HTTP。
- MCP 使用 `2025-11-25`、`both`，根据结构化结果在驱动内独立拼出规范树块，与实际正文核对。检查 `result v4`、完整 base、compact 无计数、空行、尾标和 `inspect v4` 的同 O 与计数。HTTP 只返回结构化树。下表 JSON 为树对象按无空格 UTF-8 重排后的字节，正文为树块字节，HTTP 列按规则推算。两者都不含传输封装。
- A、C 各先强制 full F，再用 `observe(reference=F, full=false)` 确认 F。每个用作输入的 O 均检查 `ready` 和 `effective`，动态取 ref，每次使用新 P。两个动作各自返回 `executed`。还原时每次读取原 F，在独立副本中应用当份更新和列表，对照预期树并确认原 F 未变。
- 首次单独执行 MCP 卡片场景时，父点击已执行。驱动假定计数节点固定 ref，错误地只检索 `updates`，遇到真实的换号和 `children` 后断言失败。会话正常结束。修正驱动，只允许计数节点编号和标签按实际结果变化，仍要求完整树其他部分一致。在新会话重新初始化场景，未复用旧 O 或 P。
- 首次 HTTP 三场景进程结束后输出被截断，无法复核逐项断言。确认会话结束、收尾完成、可准入后，按同一 HTTP 命令在新会话完整复位取证。以下仅计输出完整的一组。两次处理都未修改产品代码或放宽点击判据。

### 6.2 观察、还原与字节

每行的两个 O 分别属于独立的 MCP 与 HTTP 场景。字节数在两组一致。`U/C` 为更新行数和父列表数，末列为对应目标 full 的正文字节。

| 场景与步骤 | MCP O | HTTP O | U/C | JSON | 正文 | 目标 full |
| --- | --- | --- | ---: | ---: | ---: | ---: |
| A 卡片 F | `O4614_13` | `O4614_43` | — | 786 | 221 | 221 |
| A 空差分 | `O4614_14` | `O4614_44` | 0/0 | 53 | 38 | 221 |
| A 父点击 | `O4614_15` | `O4614_45` | 0/1 | 159 | 84 | 221 |
| A 子点击 | `O4614_16` | `O4614_46` | 0/1 | 159 | 84 | 221 |
| B 资源名 F | `O4614_19` | `O4614_49` | — | 862 | 326 | 326 |
| C 列表 F | `O4614_22` | `O4614_52` | — | 900 | 295 | 295 |
| C 空差分 | `O4614_23` | `O4614_53` | 0/0 | 53 | 38 | 295 |
| C 选中并追加 | `O4614_24` | `O4614_54` | 1/1 | 297 | 142 | 359 |
| C 恢复并保留追加 | `O4614_25` | `O4614_55` | 0/1 | 222 | 105 | 345 |

- **A**　两端各命中 1 张。详细树 22 个节点，原卡片有封面、两段文字与独立按钮，实际矩形有效。compact 仅保留父按钮的两段标签和无字子目标，两者原生可点。同页双按钮、标题旁按钮各 1 张均展开，每端误合并 0/2。父子计数 `(0,0) → (1,0) → (1,1)`，另两计数始终为 0。三份差分分别指向各自的 A 基线。父子 ref 稳定，外部计数节点换号，两份非空差分用最终列表表达。
- **B**　同 O 的详细树 16 个节点，核实两组双层点击容器与原资源 ID。中文组只省内层，外层保留。时长组两层均保留，另一个纯数字容器提升为按钮且保留短名。每端应省 1、实省 1，应留 4、实留 4，两个独立操作均可定位。此场景未点击，动态显隐由回归测试覆盖。
- **C**　详细树初始 20 个节点，稳定列表有 12 个直接孩子。每端三份差分均指向各自的 C 基线。第一份非空差分包含一行选中更新和一个父列表，第二份只包含同一父列表。两次列表均用 `rest` 继承后定义一个新增组。从 F 各自还原后，第一项由选中回到默认态，新增组各出现一次。两次同 O 补看各 22 个节点，分别可找到新增动作。新增目标相对 F 可获得不同 ref，未用旧 ref 代替当前结果。
- **完整性与收尾**　两端 A、C 空差分均省略两块，MCP 头与尾标之间只有一个空行。两条通道共 8 份非空动作差分逐份小于各自目标 full 正文的 80%，预期差分处意外 full 为 0。各场景 `end` 后 `status` 均为 `ended`、`cleanup=complete`、`can_start=true`。MCP 会话删除返回 204。最终健康检查、旧契约拒绝和准入状态再次符合预期，移除本次两条转发后列表为空。

## 7. 证明范围

单机实测覆盖两条访问路径和受控测试靶。正式版只覆盖安装一个控制 APK，附带的测试靶用于隔离输入。未在真实业务应用执行点击，未把主机基准外推到手机，未测模型 token 或业务成功率。实机独立探针和行为闭环使用 `both`，单独 `text`、`structured` 由主机测试覆盖。外部 Agent 切换及宿主 skill 刷新按提案交付分工留给用户。
