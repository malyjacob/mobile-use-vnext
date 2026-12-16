# 显式 ref 优先执行的验证记录

涉及实机。2026-12-16，基线 `9412c0be9dc483f664a5d4cb66e46c72d7e7f8ba`，实现 `e503f75f5087816f2d5f8efe77e91bb6705b4d0d`，见[归档提案](../proposals/implemented/ref-intent-first-tap-scroll.md)。发行 0.69.0、契约 52、versionCode 72。Windows amd64、Go 1.27.1、jsonv2、JDK 17、Android SDK 平台 android-37.0 / Build Tools 36.0.0。手机 PKR110、Android 16 / API 36，控制 App 选择虚拟屏。全量脚本、部署、实机验证均由主代理执行。

## 1. 改动与先红证据

现行策略取舍，用户在讨论后确认 B+A 和整稿。按用户明确要求跳过独立提案审阅和独立实现审查，保留正式文档审计。入口、原规则和同类核查见提案 §1.2。基线 `internal/engine/scroll.go:264,535,764,1004,1870` 的作用域扣除、比例下限、三线和轴冲突，以及 `tap_scope.go:1014,1151` 的外部被动归属限制分别可复现。先改期望与增补输入，生产逻辑改动前执行：

```powershell
$env:GOEXPERIMENT='jsonv2'
go test ./internal/engine -run '^Test(RefIntent.*|ScrollRevalidateLayoutOnly.*|ScrollOverlayOccludedCandidatesExcluded)$/^(drawer_list|step|side)$' -count=1
go test ./internal/engine -run '^TestRefIntentPassiveTap$' -v
```

首次编辑误把抽屉分支插在另一测试中，编译错误修正后才取先红证据。drawer_list、step、side、横排布局重验和被动文字点击均未执行，预期执行，最后一项为 no_safe_point/ambiguous。修改后上述场景全部通过。测试夹具拆开 known false 与未知，保留未知竞争拒绝。

## 2. 自动检查与复检

```powershell
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
go test ./internal/engine ./internal/android -run '^Test(PrivateDrawingOrder|RefIntentScroll|ScrollRevalidateLayoutOnly.*|ScrollOverlayOccludedCandidatesExcluded)$/^(drawer_list|step|side)$' -count=1
go test ./internal/engine -run '^Test(ActRecoveryRejectedDiagnostics|ProposalTargetChangedNineReasonMatrix|ScrollStaticCandidatesCrossWindowIsolationOrderIndependent|ScrollRevalidateLogSeparatesSegment|Tier4RejectsExternalOverlayOnLandingPoint)$/^(coordinate_tap_with_a_new_competing_owner|trajectory_blocked|dialog_first|app_first|partial|full)$/^folded_windows_no_scrim$' -count=1
pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
git diff --check
```

- 版本生成与检查通过。定向核查覆盖直接/坐标和委托隔离、遮罩、同视口、半屏竞争、被动路径、短距及新窗口重验。修正了把直接放宽带给委托的尝试，新增同视口小徽标覆盖落点时沿用双绑定拒绝。原始几何检查与面向调用者的直接干跑分离。
- 非引擎脚本退出 0，16 个有测试的包通过。引擎第一次全量 958 项、91.6s，5 个顶层测试失败。坐标拒绝后不再推荐被盖住的 OK，未知层序的全屏对话框下列表不可执行。三线之外有通道和 100px 段按新规则可执行，反例改为 10px 侧带与 90px 短段，仍检查两端可用但整段受阻。Tier 4 部分遮挡检查同一按钮内避让，全遮挡继续零派发。逐项修正后 5 项定向复测通过。另加带宽/边界预算和上窗突入测试。带宽用例修正了未排除已采样中心及相邻间隔中点计算的夹具错误。
- 引擎第二次全量 960 项、91.7s，只有 TestBaselineSelectionFallsBackWhenShortestHasNoRetentionPlan 失败。独立定位至基线 `internal/engine/baseline_selection_integration_test.go:358–392` 对预览帧精确计价后重新生成目标帧。`internal/observation/read.go:879–884` 的 SnapshotCost 包含 CapturedAt，时间小数位可变。临时 overlay 将预览时间截到 100ms、实际帧增加 1234567ns，执行 `go test '-overlay=build/ref-cost-overlay.json' ./internal/engine -run '^TestBaselineSelectionFallsBackWhenShortestHasNoRetentionPlan$' -count=1` 稳定构造同一失败。发布与计价共用目标帧后去掉 overlay 定向通过。核对 baseline_pool_test.go、tree_budget_test.go 的同类上限设置，生产预算及保留算法无改动。
- 固定该夹具后引擎全量 960 个顶层测试、16 个互斥分组全部通过，91.8s，退出 0。各次重跑间均有明确失败归因及修正。
- 独立文档审计首轮 3 项均采纳。按实际码区分 unsupported_node_action 与 axis_mismatch，补上弱轴委托失败优先级，补上双击可用范围为空时的 no_safe_trajectory（依据 `gesture.go:155,368–374` 的共享检查）。10 份 docs 复检 **CLEAN**。

| 矩阵 | 证据与边界 |
| --- | --- |
| W1–W3 | TestPrivateDrawingOrder、TestRefIntentWindowAndOrder 检查字段、层序、交换列表、重复/溢出、绘制次序和抽屉反向保护。临时 TestOrderContinuity 对同内容只改绘制顺序，公开树、Source 和 Diff 与空变化相同 |
| S1–S6 | TestRefIntentScroll、TestRefIntentTravel、TestRefIntentBandBudget、TestScrollRevalidateLayoutOnlyConflictKeepsContainer、TestRefIntentRecheckExcludesNewWindow 及原有 Issue #42、overlay、动态段和效果回归。临时 TestDirectOnlyShort 对照 200px 容器 step，直接通过而坐标拒绝 |
| T1–T3 | TestRefIntentPassiveTap、TestActRevalidatePassiveClassifiesSameDepthExternalPeer、TestTier4RejectsExternalOverlayOnLandingPoint 等。原有浅层交互覆盖、载体和委托限制仍有负例 |
| X1–X3 | 全量中的接入、生命周期、撤权与派发边界测试，额外直接测试取消时无法形成轴线计划，实机双入口和同 P 回放。未为每个新增循环插入并发暂停点，未用真实手机模拟派发回执丢失 |
| X4 | 同一 Windows 主机 go test overlay 对比 270 个宽 2px 的全高竞争列表和一个主列表，100 次 resolveScrollPlan，见下表。只度量局部静态计算，不代表网络或手机端到端耗时 |

```powershell
go test ./internal/engine -run '^Test(RefIntentWindowAndOrder|RefIntentTravel|StaticScrollIssue52RefusesMultipleOrOccludedLists|StaticScrollSameAxisExtraLineKeepsOuter|StaticScrollWrapperFallback|StaticTapPassiveRecoveryRejectsShallowerInteractiveOwner|ScrollOverlayOccludedCandidatesExcluded)$/^(lower|equal|higher|overflow|duplicate|ordered|absent|reversed|drawer|preceding_modal_scrim|cross_window_scrim|masked|drawer_foreground_first)
go test '-overlay=build/ref-old.json' ./internal/engine -run '^$' -bench '^BenchmarkAdmission$' -benchtime=100x -benchmem
go test '-overlay=build/ref-new.json' ./internal/engine -run '^$' -bench '^BenchmarkAdmission$' -benchtime=100x -benchmem
go test '-overlay=build/ref-new.json' ./internal/engine -run '^Test(OrderContinuity|DirectOnlyShort)$' -count=1
```

| resolveScrollPlan | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| 9412c0b | 144051 | 127619 | 391 |
| e503f75 | 221396 | 154123 | 414 |

对比使用同一夹具，将 BenchmarkRefIntentAxes 的 256 改成 270，循环改为对主容器 down/page 调用 resolveScrollPlan。旧版 overlay 以基线替换有差异的 internal Go 文件。首次编译未用 import 已移除。临时 overlay 与实机驱动位于忽略的 build 目录，不作发行输入。仓库内保留 BenchmarkRefIntentAxes。未测极深包装的最坏内存峰值，未对全部可选证据组合做笛卡尔积验证。

## 3. 构建、覆盖与独立探针

```powershell
pwsh -File scripts/build-probe.ps1 -Isolated
adb install --no-incremental -r android-control/build-probe/test-target/probe.apk
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
adb forward --list
adb -s <目标设备> install --no-incremental -r build/release/control.apk
adb -s <目标设备> shell am start -n com.mobileuse.vnext/.MainActivity
./build/mcp-probe.exe -transport http-remote -config '<仓库外私有配置>' -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

独立测试夹具包 com.mobileuse.probe，发布交付仅 control.apk。首次夹具安装使用 adb install -r，流式安装成功。初始模态弹窗使目标不公开，改为独立非模态覆盖窗，重建夹具并在旧版复测 dialog。手机和主机清单均为实现提交、source_dirty=false、14 工具指纹 `f5e342ab9b6a1ea4a24add797f30d71868f752e98e6269ccee27ac32ef016501`，均核验通过。

- 手机 control.apk 23530725 字节，SHA-256 `ac00b00e3be6040b93233d383c5fb3e3c13b7fba1c206b7f07409f90fe6fa4a0`。覆盖 0.68.0/71，保留私有数据，原凭据可用，虚拟模式持续，包版本 0.69.0/72、health 契约 52。未卸载或清库。
- Windows 磁盘 build/mcp-probe.exe 10150912 字节，SHA-256 `e57c9a67501feb97bb5afe65efcaf1acab15a30bd4a316d59625fbeb3ea42ae5`。使用既有 adb 转发 18881→18880、18883→18882，未改动用户转发。独立探针三协议、目录、双清单与闭环 RESULT PASS。依赖 Agent 的配置及重连由用户处理，未切换或验证。
- 旧临时探针配置的只读 status 返回 401。经授权使用本次有效密钥与仓库外新临时配置，验收后删除新配置，未修改旧文件。未执行密钥轮换。

## 4. 实机对照

通过已认证的 start 创建虚拟屏，受管 shell 在该显示启动 `com.mobileuse.probe/.RefIntentActivity` 并传入 scene。每例重置，observe(full) 按夹具标签取 ref，发送 act，后观察复核前景、背景、卡片与其他控件计数。passive 用同一 P 回放，计数仍为 1。背景与抽屉使用同一页面结构。每批 finally 调 end，最终 status 可再开始。

```powershell
python build/ref_live.py 51 drawer background side step axis passive blocked partial dialog list plain
python build/ref_live.py 51 dialog
python build/ref_live.py 51 mcp-passive mcp-drawer
python build/ref_live.py 52 drawer background side step axis passive blocked partial dialog list plain mcp-passive mcp-drawer mcp-blocked mcp-partial
python build/ref_live.py 52 mcp-passive mcp-drawer mcp-background mcp-partial mcp-blocked mcp-dialog mcp-side mcp-step mcp-axis
python build/ref_live.py 52 mcp-background mcp-partial mcp-blocked mcp-dialog mcp-side mcp-step mcp-axis
```

| 场景 | 0.68.0 HTTP | 0.69.0 HTTP | 0.69.0 手机 HTTP MCP |
| --- | --- | --- | --- |
| drawer half | trajectory_blocked | 前景 +611px | 前景 +611px，面板仍在 |
| background | insufficient_travel | trajectory_blocked | trajectory_blocked，面板仍在 |
| side 三线被占 | trajectory_blocked | 主列表 +658px | +664px |
| step 高 200px | insufficient_travel | +4px | +4px |
| axis 横排文本、公开 x，要求 down | axis_mismatch | 纵向 +662px | +658px |
| passive 被动文字 | ambiguous | 卡片 +1 | 卡片 +1 |
| blocked 外部全覆盖按钮 | 误触外部 +1 | blocked | blocked |
| partial 部分遮挡 | 误触外部 +1 | 卡片 +1 | 卡片 +1 |
| dialog 上层窗口 | 误触弹窗 +1 | blocked | blocked |
| list 普通列表 | +668px | +661px | 未单列 |
| plain 普通卡片 | 卡片 +1 | 卡片 +1 | 未单列 |

以每种场景一笔为口径，重复诊断批次和同 P 回放不计新样本。HTTP 11 例，旧版静态拒绝 6、执行 5（3 次误触），新版静态拒绝 3、执行 8（8 次命中原对象）。新版 MCP 9 例，静态拒绝 3、执行 6。新版两入口均无重验拒绝、无错对象计数或可见重复效果。未注入设备级独立事件记录器，派发次数由 fake 设备测试，实机凭执行回执与效果分别判定。step 注入行程下限 32px 不代表内容位移，实际仅 4px。

MCP 首批文本解析将省略 outcome 的成功标成 other，改用结果头 P 查询 status(P) 并交叉检查 isError。中间一次把 status 回放中的动作拒绝当查询异常，已按回放语义修正驱动并复测剩余场景。旧版 MCP 单独复现 passive 和 drawer 拒绝。未用商业应用、主屏或其他手机推算总体误拒率。
 -bench BenchmarkRefIntentAxes -benchtime=100x -count=1
go test '-overlay=build/ref-old.json' ./internal/engine -run '^$' -bench '^BenchmarkAdmission$' -benchtime=100x -benchmem
go test '-overlay=build/ref-new.json' ./internal/engine -run '^$' -bench '^BenchmarkAdmission$' -benchtime=100x -benchmem
go test '-overlay=build/ref-new.json' ./internal/engine -run '^Test(OrderContinuity|DirectOnlyShort)$' -count=1
```

| resolveScrollPlan | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| 9412c0b | 144051 | 127619 | 391 |
| e503f75 | 221396 | 154123 | 414 |

对比使用同一夹具，将 BenchmarkRefIntentAxes 的 256 改成 270，循环改为对主容器 down/page 调用 resolveScrollPlan。旧版 overlay 以基线替换有差异的 internal Go 文件。首次编译未用 import 已移除。临时 overlay 与实机驱动位于忽略的 build 目录，不作发行输入。仓库内保留 BenchmarkRefIntentAxes。未测极深包装的最坏内存峰值，未对全部可选证据组合做笛卡尔积验证。

## 3. 构建、覆盖与独立探针

```powershell
pwsh -File scripts/build-probe.ps1 -Isolated
adb install --no-incremental -r android-control/build-probe/test-target/probe.apk
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
adb forward --list
adb -s <目标设备> install --no-incremental -r build/release/control.apk
adb -s <目标设备> shell am start -n com.mobileuse.vnext/.MainActivity
./build/mcp-probe.exe -transport http-remote -config '<仓库外私有配置>' -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

独立测试夹具包 com.mobileuse.probe，发布交付仅 control.apk。首次夹具安装使用 adb install -r，流式安装成功。初始模态弹窗使目标不公开，改为独立非模态覆盖窗，重建夹具并在旧版复测 dialog。手机和主机清单均为实现提交、source_dirty=false、14 工具指纹 `f5e342ab9b6a1ea4a24add797f30d71868f752e98e6269ccee27ac32ef016501`，均核验通过。

- 手机 control.apk 23530725 字节，SHA-256 `ac00b00e3be6040b93233d383c5fb3e3c13b7fba1c206b7f07409f90fe6fa4a0`。覆盖 0.68.0/71，保留私有数据，原凭据可用，虚拟模式持续，包版本 0.69.0/72、health 契约 52。未卸载或清库。
- Windows 磁盘 build/mcp-probe.exe 10150912 字节，SHA-256 `e57c9a67501feb97bb5afe65efcaf1acab15a30bd4a316d59625fbeb3ea42ae5`。使用既有 adb 转发 18881→18880、18883→18882，未改动用户转发。独立探针三协议、目录、双清单与闭环 RESULT PASS。依赖 Agent 的配置及重连由用户处理，未切换或验证。
- 旧临时探针配置的只读 status 返回 401。经授权使用本次有效密钥与仓库外新临时配置，验收后删除新配置，未修改旧文件。未执行密钥轮换。

## 4. 实机对照

通过已认证的 start 创建虚拟屏，受管 shell 在该显示启动 `com.mobileuse.probe/.RefIntentActivity` 并传入 scene。每例重置，observe(full) 按夹具标签取 ref，发送 act，后观察复核前景、背景、卡片与其他控件计数。passive 用同一 P 回放，计数仍为 1。背景与抽屉使用同一页面结构。每批 finally 调 end，最终 status 可再开始。

```powershell
python build/ref_live.py 51 drawer background side step axis passive blocked partial dialog list plain
python build/ref_live.py 51 dialog
python build/ref_live.py 51 mcp-passive mcp-drawer
python build/ref_live.py 52 drawer background side step axis passive blocked partial dialog list plain mcp-passive mcp-drawer mcp-blocked mcp-partial
python build/ref_live.py 52 mcp-passive mcp-drawer mcp-background mcp-partial mcp-blocked mcp-dialog mcp-side mcp-step mcp-axis
python build/ref_live.py 52 mcp-background mcp-partial mcp-blocked mcp-dialog mcp-side mcp-step mcp-axis
```

| 场景 | 0.68.0 HTTP | 0.69.0 HTTP | 0.69.0 手机 HTTP MCP |
| --- | --- | --- | --- |
| drawer half | trajectory_blocked | 前景 +611px | 前景 +611px，面板仍在 |
| background | insufficient_travel | trajectory_blocked | trajectory_blocked，面板仍在 |
| side 三线被占 | trajectory_blocked | 主列表 +658px | +664px |
| step 高 200px | insufficient_travel | +4px | +4px |
| axis 横排文本、公开 x，要求 down | axis_mismatch | 纵向 +662px | +658px |
| passive 被动文字 | ambiguous | 卡片 +1 | 卡片 +1 |
| blocked 外部全覆盖按钮 | 误触外部 +1 | blocked | blocked |
| partial 部分遮挡 | 误触外部 +1 | 卡片 +1 | 卡片 +1 |
| dialog 上层窗口 | 误触弹窗 +1 | blocked | blocked |
| list 普通列表 | +668px | +661px | 未单列 |
| plain 普通卡片 | 卡片 +1 | 卡片 +1 | 未单列 |

以每种场景一笔为口径，重复诊断批次和同 P 回放不计新样本。HTTP 11 例，旧版静态拒绝 6、执行 5（3 次误触），新版静态拒绝 3、执行 8（8 次命中原对象）。新版 MCP 9 例，静态拒绝 3、执行 6。新版两入口均无重验拒绝、无错对象计数或可见重复效果。未注入设备级独立事件记录器，派发次数由 fake 设备测试，实机凭执行回执与效果分别判定。step 注入行程下限 32px 不代表内容位移，实际仅 4px。

MCP 首批文本解析将省略 outcome 的成功标成 other，改用结果头 P 查询 status(P) 并交叉检查 isError。中间一次把 status 回放中的动作拒绝当查询异常，已按回放语义修正驱动并复测剩余场景。旧版 MCP 单独复现 passive 和 drawer 拒绝。未用商业应用、主屏或其他手机推算总体误拒率。
