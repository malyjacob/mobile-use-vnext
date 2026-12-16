# 七类触摸动作的前景判定与物理阻塞验证

涉及实机。2026-12-17，实施提交 `d7a740948e7f65d96eab84b8586cd1a8d9415163`，[归档提案](../proposals/implemented/act-layer-aware-touch.md)。业务场景只操作隔离探针 App。全量测试、手机操作、部署和验收均由主代理执行。Windows amd64，PowerShell，Go 1.27.1、GOEXPERIMENT=jsonv2，JDK 17、Android Build Tools 36.0.0。OnePlus PKR110，Android 16 / API 36，虚拟屏 1264×2780。

## 分诊、先红与回归

属判据取舍。基线 6b3e0a9 与提案提交 42b6fa1 的生产代码一致。基线 tap_scope.go:519–528、act_ref_evidence.go:182–270 先扣外部交互区，point.go:67–211 在证明前景前按最深命中归约，scroll.go:268–411,971–1045 及 gesture.go:128–377 分别检查候选、中心和障碍。完整归因与同类路径核查见提案 §1.2。保留原始输入与 JAR，严格比较同帧窗口或同窗分叉处的两个直接孩子。

以下为实际执行的定向命令选录。各路径先测原行为，随后接入实现。不同路径在共享工作树内并行开发，联编过程中出现过临时缺失符号，结果以收敛后的测试为准。

```powershell
$env:GOEXPERIMENT='jsonv2'
go test ./internal/engine -run '^Test(ActTapLayerForegroundSearch|ActCoordinateLayerFABForeground)$' -count=1
go test ./internal/engine -run '^TestLayerRef' -count=1
go test ./internal/engine -run '^TestActPointLayers' -count=1
go test ./internal/engine -run '^TestActPointLayersFocusTransfer$' -count=1
go test ./internal/engine -run '^TestScrollTouchLayers' -count=1
go test ./internal/engine -run '^TestGestureLayer' -count=1
go test ./internal/engine -run '^TestActTouchLayerOrderEvidence$/^context_wrapper$' -count=1
go test ./internal/engine -run '^Test(ActRecoveryStopsAtRebindBoundary|ActRecoveryRebindDispatch|LayerRefRebind)$' -count=1
```

| 范围 | 先红事实和修正后的检查 |
| --- | --- |
| 共用关系 | 搜索目标原先被挡，等深 FAB 固定点报 ambiguous_point。按原始分叉比较后命中前景。新增不可见包装节点反例曾错误判前，补充可见性条件后无豁免。验证缺失、相等、反向、深层分支、窗口矛盾和第三方竞争 |
| ref | 首批 7 个子用例失败，另复现共位身份歧义被消解、冒泡换到前景按钮。保留原绑定和作用域，检查独占优先、委托、重锚、提交及诊断。相关大组 178.198 秒，最后共位与冒泡回归组 42.022 秒，均通过 |
| 坐标及 swipe | 首批 5 项失败。另有错焦后恢复反例曾写入 1 次，修正后零写入、零额外取帧。坐标等 63 项定向回归 65.522 秒，焦点相关组 46.589 秒通过 |
| 滚动 | 原 ref 报 no_safe_trajectory，坐标报 ambiguous_point。翻层、段中障碍、候选、同容器重验及 effect 归属两组通过，分别 143.335、56.511 秒 |
| 双击、缩放 | 原中心歧义和缩放误选轴。检查前景中心、画布、轨迹中段、重验保持原轴、命中上限与取消。定向回归通过 |
| 撤权 | 重锚的原帧与新帧扫描接入请求撤权检查。末组重锚及 STOP 回归通过。代次变化、预算、损坏元数据与迟到工作依赖合成帧、fake 设备及已有回归，不作实机结论 |

```powershell
pwsh -NoProfile -File scripts/generate-version.ps1
pwsh -NoProfile -File scripts/generate-version.ps1 -Check
pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
git checkout-index -a --prefix=build/_layer-test-42b6fa1/
pwsh -NoProfile -File build/_layer-test-42b6fa1/scripts/test-nonengine.ps1
git diff --cached --check
```

版本检查、格式和差异检查通过。引擎一次全量 1002 个顶层测试、16 个互斥组通过，墙钟 102 秒。非引擎首次枚举 23 包，误收 Git 忽略的 build 下 5 个旧基准目录，其中 3 个因缺失 newErr、matchStats、captureStep 等符号编译失败。用相同暂存内容导出干净源码再次执行原脚本，18 包中 16 个通过、2 个无测试文件。没有调整分组或时限。自动审批拦截了临时导出目录的清理，该副本留在本机忽略目录内。7 份 docs 独立只读审计经两轮修正复检 clean，采纳理由见提案 §11.2。

## 本地计算成本

`go test ./internal/engine -run '^$' -bench '^BenchmarkTouchLayerPlanning$' -benchtime=100x -count=1`。AMD Ryzen 7 5700X，原生产代码和最终实现用同一夹具。各单元格按 ns/op、B/op、allocs/op 排列。

| 夹具 | 基线 | d7a7409 |
| --- | --- | --- |
| 普通 | 6183 / 4424 / 44 | 6767 / 4568 / 45 |
| 42 层、4 个重叠对象 | 23482 / 16592 / 108 | 68393 / 20744 / 132 |
| 256 个重叠对象 | 127321 / 139107 / 339 | 169213 / 112106 / 364 |
| 64 个重叠对象，同一候选直接规划 16 次 | 122842 / 224465 / 345 | 363196 / 152707 / 713 |

基线在整域遮挡时可提前拒绝。新实现逐分支核实并寻找可用点，深树和多次试算的 CPU 成本上升。已合并整域背景，跳过注定无独占点的一轮。稳定路径不另取设备帧、不增加派发与日志，未放宽预算。以上为单次短基准，不能推断手机端到端延迟。

## 探针 App 的同机对照

主代理用 `adb devices -l` 与 `adb forward --list` 核实唯一目标，复用同机 18881→18880、18883→18882。仅使用该机对应的环境密钥，用户级优先。两次均为同一虚拟模式，分别跑旧版 0.71.0 / 52 / 74 和新版 0.72.0 / 52 / 75。夹具完善初始化和写后监听后重新构建、安装并重做旧版基线。以最终相同的探针 APK 为准，SHA-256 为 `1ebafe77f380f040f39be51b0f4d231e413ae11f9d96e6a596254ca331fe4f45`。

```powershell
pwsh -NoProfile -File scripts/build-probe.ps1 -Isolated
adb -s $serial install --no-incremental -r android-control/build-probe/test-target/probe.apk
python build/layers_live.py 52 bars:Search bars:Action bars:Nav bars:New overlay:Accept overlay:Behind dialog:Accept dialog:Behind intercept:Accept fab_partial:Fab fab_full:Fab fab_full:point unordered:point flip:point long:Front long:Back scroll:Front scroll:point swipe:Front swipe_flip:Front gesture:double gesture:pinch gesture_flip:double blocked:pinch text:Editor text:point wrong_focus:point after_write:Editor
python build/layers_live.py 52 bars:Search bars:Action bars:Nav bars:New overlay:Accept overlay:Behind dialog:Accept dialog:Behind intercept:Accept fab_partial:Fab fab_full:Fab fab_full:point unordered:point flip:point long:Front long:Back scroll:Front scroll:point swipe:Front swipe_flip:Front gesture:double gesture:pinch gesture_flip:double blocked:pinch text:Editor text:point wrong_focus:point after_write:Editor mcp-bars:Search mcp-overlay:Behind mcp-fab_full:point mcp-gesture:pinch mcp-gesture:double mcp-scroll:Front
```

以上最后两条分别在正式升级前和升级后执行。临时驱动仅本机使用，不含密钥。复现步骤为 status 可开始后 start，以 shell 执行 `am start --display <显示号> -f 0x10008000 -n com.mobileuse.probe/.LayerActivity --es scene <场景> --ei delay_ms 2100`。等待 600 ms，observe(full) 确认前台包、目标唯一公开、所有计数清零。从该帧取 ref 或目标中心，翻层场景在观察后等 2050 ms 再请求。每例只调用一次 act，380 ms 后再观察计数，最后 end。滚动 down/half，滑动向上 420 px、350 ms，缩放 expand/small。编辑器用合成测试值并指定提交按钮，错焦场景不提交。MCP 组用 2025-11-25 的 tools/call 调用 act，并按操作号查询 HTTP status 核对结果。无原始树、输入值或截图入库。

| HTTP 场景及例数 | 0.71.0 | 0.72.0 |
| --- | --- | --- |
| bars 四个目标、overlay 正向、fab_full ref，共 6 | 全部 no_safe_point / blocked | 各正确点击 1 次 |
| dialog 正向、fab_partial ref，共 2 | 各命中 1 次，部分覆盖使用独占区 | 同样命中，独占标记 1 |
| fab_full 原点、双击、缩放、坐标输入，共 4 | 全部 ambiguous_point | FAB 命中原点、双击识别 1 次、完整扩大 1 次、坐标输入匹配并提交各 1 次 |
| scroll ref 与坐标，共 2 | trajectory_blocked、competing_scroll_containers | 前景分别移动 587、589 px，背景 0 |
| 前景长按、普通滑动、ref 输入，共 3 | 均符合 | 长按 1 且短点 0，前景滑动 1，指定框匹配写入并提交各 1 次 |
| 两种弹层反向、intercept、unordered，共 4 | 前三例 blocked、无序点 ambiguous_point | 保持拒绝，触摸计数 0 |
| 请求背景长按、滑动前翻层、写后遮挡，共 3 | 分别误触前景长按、背景滑动、提交遮罩各 1 次 | no_safe_point、target_changed / point_changed、partial / text_submit_not_executed / submit_scope_blocked。末例已正确写入 1 次，遮罩与提交计数 0 |
| 点按与双击前翻层、缩放轨迹受阻、坐标输入错焦，共 4 | 均过早报 ambiguous_point | 两例翻层标记 1，重验 target_changed / point_changed。缩放 no_safe_trajectory / trajectory_blocked。错焦标记 1，uncertain / text_target_uncertain / focus_unconfirmed，两个框均零写入 |

旧版 17 个正例中 5 个命中、12 个误拒。11 个保护例中 4 个符合、4 个未到预期判定、3 个出现禁止效果。新版 17/17 正例命中，11/11 保护例符合，其中 3 例在翻层后重验拒绝。没有错对象动作效果或重复效果。错焦例刻意转移了焦点，写后遮挡例已有写入，两者均保留原阶段结果。没有不可构造的表内场景。独立窗用非模态 Dialog 与两侧守卫确保背景可读且无可用区。同窗播放用运动指示条和可点列表模拟，未验证商业 App、真实协议弹窗、其他 ROM 与自定义事件分发。

手机 HTTP MCP 另测 6/6。搜索和 FAB 各 1 次，原点未偏移，双击识别与扩大各 1 次，前景滚动 592 px，反向点背景被 blocked。无误拒、误触或重复效果。测试会话 end 成功。

## 正式发布和独立验证

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
adb -s $serial install --no-incremental -r build/release/control.apk
adb -s $serial shell am start -n com.mobileuse.vnext/.MainActivity
./build/mcp-probe.exe -transport http-remote -config $temp -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

两份清单均确认干净提交 d7a7409、版本 0.72.0、契约 52 和 14 项工具目录 SHA-256 `0bdfa7134836baead01a8f2006fa15e936263649aaaf5dcc439ac7404e5ab43b`。版本源的 42b6fa1 为冻结基准。探针 App 为独立测试夹具，正式交付只用一个 control.apk。

| 项目 | 证据 |
| --- | --- |
| 手机安装 | APK 23,612,808 B，SHA-256 `284dfd93f3589d04c0ba6d3ad5dd3facb577441bf89e66bcfb767d9f6d18bd76`。aapt2 核对包名，apksigner verify --print-certs 比较已装包与新包，签名 SHA-256 一致，值为 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。空闲时同签名覆盖成功，versionCode 75，首次安装时间不变。未卸载或清库。/health 0.72.0 / 52、原认证与虚拟模式可用 |
| Windows 磁盘替换 | build/mcp-probe.exe 10,190,848 B，SHA-256 `2b4891df3eb10b1d7e0587918508ff43117d41a468a61a5ef0f8184261eb616f`。主机清单和两端一致性核验通过 |
| 独立进程 | 经既有双转发，使用仓库外自动清理的临时私有配置运行新探针，RESULT PASS。认证、Origin、14 项工具、双清单、2026-07-28 发现和两旧版会话 2025-11-25、2025-06-18 均通过。虚拟会话 start、observe、snap、act、end 和取消闭环通过。end 当时 cleanup 为 pending，最终 status 可开始，未将准入恢复视为全部物理清理凭证。临时配置已确认删除 |
| 依赖方 | 未改 Agent 宿主配置或重连，按约定由用户处理。保留既有转发 |
