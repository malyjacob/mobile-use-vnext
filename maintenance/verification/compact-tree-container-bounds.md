# 精简节点树去除中心点的实现与实机验证

**涉及实机。** 2026-12-24（UTC+8），在一台 OnePlus PKR110（Android 16，SDK 36）的虚拟屏上使用本仓库合成测试页。卡片水平移动 20 px 后，compact 差分为空，两次观察的详细矩形仍可区分。改价后相对同一 full 只更新一项标签，最新观察可按 ref 点击。

## 1. 变更范围

按取舍类处理。用户在讨论中明确选择 B，确认[提案](../proposals/implemented/compact-tree-container-bounds.md)后实施。基线 `d3f976d5576c95faef5f96521db06170c25057e9`，实现提交 `d22dd697888bcb4a2b495e237b575f3805461d2b`。版本源的 `source_commit=d3f976d` 标识冻结基线，两份发布清单的 `source_commit` 均为实现提交全哈希。

- **已实现**　HTTP、Go 客户端、MCP 正文与结构化结果共用 compact 投影。已知矩形仅随 `root` 和 `scroll` 交付，源未知仍用 `null` 或 `-`。读树点类型及二元数组已移除。详细树、动作解析和截图继续使用完整几何。
- **已单测**　角色和状态转换、非法定义与回放、增删和重排、字节门槛、历史补看、视觉比较分支、双通道校验、离线模拟等见 §2。
- **已实测**　同源发布、覆盖安装、独立接入、滚动页和卡片页的结果见 §3–5。未从样本推断线上 token、时延、delta 命中率或第三方应用成功率。

## 2. 对照与回归

Windows amd64，PowerShell 7.7.0，Go 1.27.1，`GOEXPERIMENT=jsonv2`。离线评测使用仓库虚拟环境 Python 3.13.15。以下为仓库根目录下的主要执行命令。反向对照在基线的隔离副本中单独运行。

```powershell
$env:GOEXPERIMENT='jsonv2'
go test -count=1 ./internal/engine -run '^TestCompactContainerBoundsBlocks$'
go test -count=1 ./internal/engine -run '^Test(CompactContainerBoundsBlocks|ActTreeChangeMatrix|I04ActualProjectionPruningDeltaTopology|DeltaCostGate.*|CompactFullTreeBudgetBoundary)$' -timeout 5m
go test -count=1 ./internal/engine -run '^Test(CompactContainerBoundsBlocks|DeltaCostGate.*)$' -timeout 5m
go test -count=1 ./internal/httpapi ./internal/client ./internal/engine -run '^Test(CompactButtonAndInspectHTTP|SnapHTTPQueue|ObservationTreeTriStateDecode|BaselineSelection.*|I0[12].*|InspectReturnsTreeAndSubtree)$' -timeout 5m
go test -count=1 ./internal/engine -run '^TestBaselineSelectionFallsBackWhenShortestHasNoRetentionPlan$' -timeout 5m
go test -count=1 ./scripts/mcp-probe -run '^TestV7DeltaEmptyBlockAndEmptySet$'
go test -count=1 ./scripts/mcp-probe -run '^TestV7Delta'
./eval/.venv/Scripts/python.exe -m pytest -q eval/tests/test_behavior.py eval/tests/test_transfer.py eval/tests/test_oracles.py eval/tests/test_report.py --tb=short
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
go run ./scripts/toolcatalog
pwsh -NoProfile -File ./scripts/test-nonengine.ps1
pwsh -NoProfile -File ./scripts/test-engine.ps1
go vet ./internal/observation ./internal/protocol ./internal/treetext ./internal/client ./internal/httpapi ./internal/engine ./internal/mcp ./scripts/mcp-probe
$env:GOOS='linux'
$env:GOARCH='arm64'
$env:CGO_ENABLED='0'
go build ./...
```

### 2.1 先红对照与失败归因

将 [TestCompactContainerBoundsBlocks](../../internal/engine/compact_container_test.go) 单独带入 `d3f976d` 的 `go.mod`、`go.sum` 与 `internal/` 副本。旧实现保留中心点，普通控件平移仍生成差分，逐字和长度断言失败。新实现通过。测量范围从 `tree` 块头到 `end tree` 后的 LF，按 UTF-8 计，不含外层结果和其他字段。

| 同一合成样本 | 旧 v6 | 新 v7 | 差值 |
| --- | ---: | ---: | ---: |
| 八节点 full | 321 B | 281 B | −40 B |
| 仅一枚普通按钮平移 | 65 B | 43 B | −22 B |

| 初查失败 | 归因与处理 | 复验 |
| --- | --- | --- |
| `TestDeltaCostGateExactByteRatioBoundary` | 容器必须有几何列，原合成根节点隐藏，改用四元矩形后多项未知标志使固定字节样本超长。调整 [commit_test.go](../../internal/engine/commit_test.go) 的合成根为已知默认状态。 | 接受 799/1000，拒绝 800/1000。 |
| `TestBaselineSelectionFallsBackWhenShortestHasNoRetentionPlan` | 备用基线靠三次普通位移构造长差分，新投影中它变成空差分。改用三处标签变动保留原测试目的。 | 最短候选无留存方案时按原规则回退。 |
| `TestV7DeltaEmptyBlockAndEmptySet` | 独立审查指出 [result_text.go:494](../../scripts/mcp-probe/result_text.go#L494) 的唯一 `~` 解析分支只要求两个词。反例复现无字段的修改行被计为一条。要求至少一个修改字段。 | 纯文本拒绝空修改行，合法的 `changes=0` 空块仍通过。 |

### 2.2 覆盖结论

- [读树几何](../../internal/observation/read_bounds_test.go)和[协议反例](../../internal/protocol/geometry_visual_test.go)覆盖根、滚动容器、普通角色、源未知、显式隐藏、嵌套非法几何和最终角色校验。失败回放不改原基线。
- [动作分类](../../internal/engine/tree_change_test.go)在同语境下模拟按钮移动，得到 `detail_only`。视觉桩返回 `unchanged`，旧新观察的详细矩形不同。这条结论来自引擎测试，实机位移步骤使用 `observe`。
- HTTP、Go 客户端、MCP 与探针覆盖 `text`、`both`、`structured`。篡改任一通道标签、保留合法语法和条数时，[双通道检查](../../scripts/mcp-probe/tree_body_consistency_test.go)仍能发现不一致。离线行为、迁移、Oracle 与报告共 25 项通过（89.90 秒）。
- 版本一致性与目录核验通过。主代理在代码和正式文档收敛后将两份全量脚本各运行一次。非引擎 20 包（18 包通过，2 包无测试文件），23.9 秒。引擎 1,165 个顶层用例、16 个互斥组，单组上限 5 分钟，全部通过，墙钟 139.4 秒。改动包 `go vet` 与 linux/arm64 编译通过。
- 独立只读文档审计首查发现旧示例、字段全集、候选淘汰和角色推断四处偏差，逐项按实现修正。复检 11 份正式文档、两份 README 与 188 个链接及锚点，结论 clean。提案与实现审阅取舍见归档 §11.2。

## 3. 同源发布

在干净的实现提交上用独立 PowerShell 进程构建。未启用脏源码或维护取证构建选项。

```powershell
pwsh -NoProfile -File ./scripts/build-release.ps1
pwsh -NoProfile -File ./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File ./scripts/build-host-tools.ps1
pwsh -NoProfile -File ./scripts/build-host-tools.ps1 -VerifyOnly
```

两份清单均通过，`source_dirty=false`，版本 `0.89.0`，契约 `64`。目录 14 工具，SHA-256 为 `222957900295eb9a791523ffe2892ab8bfcbe89e7c375628f3b1a050ed38ff33`。手机包名 `com.mobileuse.vnext`，versionCode 95，签名证书 SHA-256 为 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。APK 含设备服务、手机 HTTP MCP 和固定制品。

| 产物 | 字节 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | 24,841,608 | `70f69963f4ebf89f6eccbf6e47cc5bc57d11c8381bd3aad71cd9b07a83b0d94d` |
| 替换前 `build/mcp-probe.exe` | 10,649,088 | `3398b1e0ee2c342ad1f970db336df83eedb0149ce05ac8fa45b744d1884898ed` |
| 替换后 `build/mcp-probe.exe` | 10,641,408 | `1ee8c06409847f1837db79db264eba3ad839e232ccb10202aebd6b96c3903da7` |

## 4. 手机安装与独立进程

ADB 37.0.0。先确认唯一设备的厂商、型号、原包版本与端口空闲情况。安装前 `0.88.1 / 63` 的 `status` 显示最近会话已结束，旧收尾为 `unconfirmed`，无活动会话，允许开始。旧事实单独保留。复用同包测试靶，手机安装文件与本地测试 APK 的 SHA-256 均为 `c5be4f85a73b09fefd88416f32a0c61a52eb0f86ee1d380e0018b613781a2ee9`。

以下命令以 `$serial` 代替已核对的设备编号，`$privateConfig` 代表仓库外私有临时配置。每次接入前均复核设备及两条转发归属。按 OnePlus 对应的用户级环境变量优先、进程级其次读取原密钥。

```powershell
adb devices -l
adb forward --list
adb -s $serial forward --no-rebind tcp:18881 tcp:18880
adb -s $serial forward --no-rebind tcp:18883 tcp:18882
adb forward --list
adb -s $serial install -r build/release/control.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell dumpsys package com.mobileuse.vnext
adb -s $serial shell pm path com.mobileuse.vnext
adb -s $serial shell sha256sum $apk
./build/mcp-probe.exe -transport http-remote -config $privateConfig -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
```

- **手机安装**　同签名覆盖成功，未卸载或清库。首次安装时间不变，已安装 APK 哈希与核验产物一致。原密钥可用。`/health` 返回 `0.89.0 / 64`。带契约 64 的 `POST /api/status` 返回 200、`can_start=true`，旧 63 返回 `409 contract_mismatch`。虚拟会话实际启动成功，授权、显示模式与 STOP 准入条件满足。未另行触发用户 STOP。
- **Windows 磁盘替换**　新文件大小和 SHA-256 见 §3。主机清单核验通过。
- **独立进程**　新探针直连转发后的手机服务，`RESULT PASS`。验证认证与 Origin、三种协议的发现与会话流程、14 个工具及两份清单指纹。线上指引 20,371 字节，与源码一致。`tree v7`、`inspect v4`、观察、输入与收尾通过。临时配置通过 Python 3.14 的临时文件上下文自动移除并复核。
- **依赖方切换**　未改其他 Agent 的配置，未代为重连。以上结果仅证明新探针的独立进程通路。

## 5. 受控页面闭环

主代理在 Windows 使用临时 Python 驱动，经 HTTP API 获取会话、打开测试靶与切换场景。通过手机 HTTP MCP `2025-11-25` 的 `both` 模式逐次核对正文和结构化结果。每次场景操作均绑定已确认的虚拟屏和测试包。卡片广播还绑定前台任务，检查焦点回执和 50 项布局报告。驱动只在内存中解析页面，未存档真实树、响应、命令正文、截图或凭据。

```powershell
py -3 -B .state/compact_verification.py
py -3 -B .state/compact_cards.py
```

上面是当次执行入口，临时文件已清理。复验使用[提案 §8.2](../proposals/implemented/compact-tree-container-bounds.md#82-实机系统级)的合成场景和判据。各场景在 `app(open)` 后核实 `owned` 和前台包，独立 `end` 收尾。

| 证明窗口 | 输入与核对方法 | 真实结果 |
| --- | --- | --- |
| 滚动页 D03 | 分别用 HTTP 和 MCP 获取 full，核对节点编号、角色与几何形式。 | 两次各 13 个节点。1 个根、1 个滚动容器有四元矩形，11 个普通节点省略几何。二元点和点引用均为 0。 |
| 卡片基线 F | 打开合成场景，核对 `base` 布局后强制 full。动态定位卡片及子控件，按卡片 ref 补看。 | F 为 `O1867_18`。1 个根有矩形，12 个普通节点无几何。compact 卡片是 `button`，详细原节点为 `view`，矩形与夹具报告相符。 |
| 只移动 | `move20` 的布局报告仅卡片和标题横坐标增加 20。使用 F 请求 `full=false`，按同一 ref 分别补看 F 和新 O。 | `O1867_19` 指向 F，五块条目数均为 0，正文 `changes=0`。新 O 为 `ready/effective`，旧框未改，新框左右边均增加 20 px，上下边不变。 |
| 改价 | `price` 的布局报告与 F 一致。以移动后的 O 请求 `full=false`，从返回值指定的 F 独立还原。 | `O1867_20` 仍指向 F。仅 1 个 `set`，只含卡片的 `label`，两通道价格一致，其余四块为空。没有几何更新。 |
| 按 ref 点击 | 从还原树取得 `SNAP_CHILD` 的动态 ref，确认最新 O 有效。点击前后独立解析计数。 | `executed`，计数从 0 到 1。后观察 `O1867_21` 仍相对 F 只有同一条标签更新，v7 正文和结构化结果一致。 |

卡片初查两次停在补看正文断言，均已结束会话。临时驱动先假设详细节点也是 `button`，随后假设 `view` 必须显式写出。[详细编码器](../../internal/mcp/tree_text.go#L258) 的原规则允许四元矩形作为首列时省略默认 `view`。校正临时驱动后重做完整闭环，保留原 ref、矩形和输入断言。没有改动已部署的实现。

最终 `status` 返回会话 `ended`、`cleanup.state=complete`、`can_start=true`。执行、任务、最近任务和显示清理均为 `confirmed`。临时 MCP 会话删除返回 204，两条临时转发移除后对应端口的转发条目为 0。

```powershell
adb -s $serial forward --remove tcp:18881
adb -s $serial forward --remove tcp:18883
adb forward --list
```

实机只覆盖上述虚拟屏窗口。源未知、同框缩写、坏包、复杂基线竞争和完整视觉分支由自动化测试覆盖。未重测主屏或其他设备，未进行外部发布。
