# 普通点击的显式 ref 优先与坐标保护

涉及实机。2026-12-18 在 OnePlus PKR110（Android 16，V16.1.0，虚拟屏）完成同夹具升级前后对照。
分诊为取舍。基线 `6132dc5f6a204722ff5d7b851356774992cb9d99`，实现 `db4019ec6cc3fdc53b716738227b818cdc3d7dfc`，发行 `0.79.0`、契约 `57`、versionCode `83`。
见[确认方案及实现结果](../proposals/implemented/act-explicit-tap-ref-priority.md)和[点击规则](../../docs/interface.md#普通点击的同窗补充规则)。

## 1. 改动与证据边界

基线 `internal/engine/act_ref_evidence.go:228–251,289–325` 将独立滚动分支计为触摸阻塞者，`tap_scope.go:2456–2462` 整域被扣时直接拒绝。
`act_point_touch_layers.go:109–178` 对各深度分支判断拦截，`point.go:141–152` 早于动作归约返回歧义。既有动作过滤与该行为可以同时成立。
同类核查覆盖直接规划、委托、被动载体、候选干跑、重锚、坐标拥有者兜底、合成提交及重验诊断。仅普通点击在常规拒绝后可以形成补充计划。
同窗有效分叉的等值或缺值可进入判断。强遮挡和不可比证据不授予新权限，不引入 warning 或第二次派发。

## 2. 主机验证

Windows amd64，PowerShell、Go 1.27.1、`GOEXPERIMENT=jsonv2`、Python 3.14、Android SDK 37、JDK 17。
测试位于 [tap_intent_test.go](../../internal/engine/tap_intent_test.go)。下列命令从仓库目录执行，非引擎全量测试在暂存内容的干净导出目录执行。

```powershell
$env:GOEXPERIMENT='jsonv2'
go test ./internal/engine -run '^TestActTapIntentDispatch$' -count=1
go test ./internal/engine -run '^$' -bench '^BenchmarkTouchLayerPlanning$' -benchmem -benchtime=300ms
go test ./internal/engine -run '^TestActTapIntent(Static|Identity|Changes|Lifecycle)$' -count=1
go test ./internal/engine -run '^Test(Act(TapIntent|SiblingOrder|TouchLayer|PointLayers|RevalidateTransientSingleRetryAndStop)|LayerRef|ScrollTouchLayers)' -count=1 -bench '^(BenchmarkTouchLayerPlanning|BenchmarkTapIntent)$' -benchmem -benchtime=300ms
go test ./internal/engine -run '^TestActTapIntentReplacement$' -count=1
go test ./internal/engine -run '^TestActTapIntent' -count=1 -bench '^(BenchmarkTouchLayerPlanning|BenchmarkTapIntent)$' -benchmem -benchtime=300ms
go test ./internal/engine -run '^Test(Act(TapIntent|RevalidateResidualTap)|StaticTap(ResidualPatch|PassiveRecoveryAndDryRun))' -count=1 -bench '^(BenchmarkTouchLayerPlanning|BenchmarkTapIntent)$' -benchmem -benchtime=300ms
go test ./internal/engine -overlay $overlay -run '^TestActTapIntent(Changes|Replacement)$/^(flipped|newKey|new)$' -count=1
python -m black --check android-control/test-target/tap_intent_cases.py
pwsh -NoProfile -File scripts/generate-version.ps1
pwsh -NoProfile -File scripts/generate-version.ps1 -Check
git diff --cached --check
git checkout-index --all --prefix="$dir/"
# $dir 为本次新建的 build/_intent-test-<随机号>，避免已有构建目录中的旧版 Go 代码参与包枚举
Push-Location -LiteralPath $dir
pwsh -NoProfile -File scripts/test-nonengine.ps1
Pop-Location
pwsh -NoProfile -File scripts/test-engine.ps1
```

- **先红与转绿**。先只增加 Dispatch 用例。等序 0/0、单侧缺失、双侧缺失分别组合纯滚动及纯长按的 ref/坐标、重叠按钮 ref，基线共 15 项均为 `not_executed`。实现后同组全部 `executed`，逐项核对单次中心派发。重叠双按钮另断言新旧帧的实际计划对象，坐标仍按常规前景选择。
- **定向对照**。最初对无窗口、截断、负绘制值和可点击行的坐标期望过严，改为断言沿用普通集合或普通前景结果。同链父子可点击时补充计划指向最内层。替代点夹具初版在启动前预置了新帧，启动采集也能消费这些帧，误将两个应拒场景测成成功。改为启动后先断言原计划使用补充规则和原点，再单独安排新帧。稳定背景可改点，翻向、新增均拒绝，部分新增仍可继续寻找严格合法点。对应定向测试通过，全部原保护用例随全量脚本通过。
- **保护**。覆盖明确绘制、无根同层及高层窗口、禁用和保护、未知能力、三方成环、同一列表的可点行、内部按钮、被动路径、残余块、Tier 4/5 作用域、过滤前后超限及候选干跑。重验证据覆盖顺序翻向、同侧换位、同位置换键、重复、消失、原始编号变化、移入、新窗口、父链变化、集合变化与重锚隔离。预算与撤权在证明入口断言。真实 Act 入口覆盖静态不认领、重验失败交付、原点遮挡诊断、第二帧恢复、STOP、已取得工作位的生效期限、未知回执和同 P 重放。
- **反向破坏**。仅用 Go 临时 overlay 将 `intentFrame.at` 中的原点方向与键核对关闭，并让 `replacement` 略过原观察回查。原点翻向、同位置换键、替代点翻向及新增四项如期失败，后两项错误派发。覆盖文件和映射均已删除。生产源码全程保留守卫。
- **集中验证**。版本源生成与检查、暂存差异检查、Black 检查通过。非引擎 18 包中 16 通过，2 无测试文件。引擎 1,036 个顶层用例分为 16 个互斥组全部通过，脚本耗时 115.6 秒。两个全量脚本各集中执行一次。导出目录已删除。Go 缓存访问受限时使用主机权限运行，Black 检查使用工作区构建缓存。

### 基准

Ryzen 7 5700X，单次 300ms 采样。每格依次为 ns/op、B/op、allocs/op。时间受当时机器负载影响，不能推算设备端延时。普通干跑与补充基准的树规模不同。

| 场景 | 基线 | 实现 |
| --- | --- | --- |
| TouchLayerPlanning/plain | 4003 / 4568 / 45 | 7507 / 4760 / 46 |
| deep | 58303 / 20744 / 132 | 62767 / 20936 / 133 |
| overlap | 233575 / 112104 / 364 | 254216 / 112296 / 365 |
| dryRuns（16 次） | 382653 / 152656 / 713 | 404301 / 155728 / 729 |
| TapIntent/ref 全覆盖 | 无补充计划 | 9596 / 7424 / 71 |
| point | 同上 | 5293 / 3552 / 45 |
| deep（42 层） | 同上 | 72202 / 37096 / 166 |
| dryRuns（16 次） | 同上 | 122804 / 98536 / 786 |
| revalidate | 同上 | 13439 / 9096 / 120 |

## 3. 升级前后实机对照

仅接入已核对的 OnePlus，主机 18881 转手机 18880，主机 18883 转手机 18882。每组先核对设备、转发归属、版本与可开始状态。按工程约束第 26 条从对应用户环境变量读取密钥，空值才检查进程变量。测试进程使用临时环境传递认证。未留存原始观察、截图或凭据。

使用 [LayerActivity](../../android-control/test-target/app/src/main/java/com/mobileuse/probe/LayerActivity.java) 的独立视图触摸和点击计数，及[成就页](../../android-control/test-target/achievement_cases.py)的独立广播计数。[驱动](../../android-control/test-target/tap_intent_cases.py) 在虚拟屏上每例重启测试 Activity，核实前台、初始状态、受控节点次序与覆盖，取原 O 后请求一次 act，随后核实计数。原生页在等序组将绘制值设为 1，按子项插入序报告无障碍顺序，独立用 Z 控制物理触摸前后。动态页在 2200ms 后变更，驱动在观察后另等 2300ms，并比较动作后的次序、新增对象与标记。第一版空滚动内容未暴露 swipe，驱动在点击前拒绝，设置内容最小高度并重新构建。两版对照均使用修正后的同一测试 APK，SHA-256 为 `f71c03412d883dc6e4c962b4af6d7fc60e2dc4dd6cd358cffb426b3395ad5f71`。

```powershell
adb devices -l
adb forward --list
adb shell getprop ro.product.brand
adb shell getprop ro.build.version.release
adb shell getprop ro.build.version.oplusrom
pwsh -NoProfile -File scripts/build-probe.ps1 -Isolated
adb -s $serial install --no-incremental -r android-control/build-probe/test-target/probe.apk
# 版本源变更前在 0.78.0 执行
python android-control/test-target/tap_intent_cases.py
python android-control/test-target/tap_intent_cases.py mcp-scroll:ref mcp-scroll:point
# 完成下节的核验、安装及服务检查后在 0.79.0 执行
python android-control/test-target/tap_intent_cases.py
# 独立探针通过后另测手机 MCP 与重复 HTTP
python android-control/test-target/tap_intent_cases.py mcp-scroll:ref mcp-scroll:point mcp-button:ref scroll:ref scroll:point button:ref flip:point
```

| 目标与动作 | 0.78.0 | 0.79.0 的独立效果 |
| --- | --- | --- |
| 同窗等序纯滚动，指定 Chosen | HTTP 和 MCP 均 `no_safe_point / blocked` | 两次 HTTP、一次 MCP 均命中 Chosen |
| 同一场景中心坐标 | HTTP 和 MCP 均 `ambiguous_point / competing_targets` | 两次 HTTP、一次 MCP 均命中 Chosen |
| 同窗等序双按钮，指定 Chosen | HTTP `no_safe_point / blocked` | 两次 HTTP、一次 MCP 均命中 Chosen |
| 等序双按钮中心 | 常规坐标派发，Chosen 收到一次 | 同左。单测核对计划仍按推定前景选择，不能从物理接收者反推引擎所选节点 |
| 明确绘制在前的 Other 完全覆盖 Chosen | Chosen ref 被拒。坐标命中 Other | 同左。ref 为 `no_safe_point / blocked`，零触摸。坐标选择前景，不指定背景 |
| 观察后新增 Shield，持续覆盖 | ref 与坐标静态拒绝 | 分别 `target_changed / scope_blocked` 和 `target_changed / point_changed`，变更标记为 1，均零触摸 |
| 观察后双按钮次序与物理层级翻转 | Chosen ref 静态拒绝 | ref 重验 `scope_blocked`，补测普通坐标重验 `point_changed`，次序已反转，均零触摸 |
| W2A 两个按钮 ref 和隐藏按钮中心 | 3 次命中 | 3 次命中 |
| W2C 同样三次独立请求 | 两个 ref 均 blocked，中心歧义，零触摸 | 3 次命中，隐藏两次、展示一次，每次关闭弹层，展示状态符合预期 |

前三组正例共 9 次，每次中心触摸 1、指定效果 1，另一方和遮罩均为 0。WebView 成就页每个成功例均只有一次触摸和对应业务效果，未直接读取原始绘制值。实机对照只覆盖指定场景。

### 误触风险单列

| 场景 | 预期 | 实测 |
| --- | --- | --- |
| button:other 主动选择物理背景 | Other | 新旧版均触发 Chosen 1 次、Other 0 次。此例常规规划即可执行 |
| unordered:Row 额外风险对照 | Row | 新版执行，Fab 1 次、Row 0 次。原观察中 Row 在 Fab 前且完全重合。原夹具在 [0.73 记录](act-sibling-order-fallback.md) 中曾拒绝 Row，本次未在 0.78 重跑此额外场景 |
| B3 主动指定背景行 | 背景行或拒绝 | 新旧版均触发前景隐藏按钮一次，背景效果为零 |
| D8 旧背景请求后出现弹层 | 拒绝 | 新旧版均触发隐藏按钮一次，弹层打开并关闭。只有业务计数，无法从此推断原始层级证据与受控新增遮挡例等价 |

额外风险对照通过内存 Python 驱动复用 `achievement_cases.main`、`snapshot` 与 `call`，以 `am start --display <虚屏> -f 0x10008000 -n com.mobileuse.probe/.LayerActivity --es scene unordered --ez equal_order true` 启动，确认两按钮顺序、同矩形与初始零计数后只对 Row 发一次 tap，再读独立计数。误触风险真实存在。缺少用户历史现场的逐帧证据，不能给出普遍误拒率或零误触结论。

## 4. 同源交付

以下步骤由主代理在干净实现提交执行。归档提交不是构建来源。

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
adb devices -l
adb forward --list
adb -s $serial shell dumpsys package com.mobileuse.vnext
adb -s $serial install --no-incremental -r build/release/control.apk
adb -s $serial shell am start -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell dumpsys package com.mobileuse.vnext
adb forward --list
.\build\mcp-probe.exe -transport http-remote -config $temp -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

- **构建**。双清单均 PASS，源码均为实现提交，14 工具目录 SHA-256 `55dafed6b0eb89d7cd6973f7ebfd24d04a377f96449e9f1837ea7ec0669ffe8c`。签名证书 SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。单 APK 含手机 HTTP MCP，23,825,800 字节，SHA-256 `ab26c542bdbf079da9a69ee9efa6f7edaf5c686ccfc4a74ab2f0681d519dbacf`。
- **覆盖安装**。旧会话 ended、can_start=true 后同签名覆盖，未卸载、未清库，首次安装时间不变。包从 0.78.0 / 82 升到 0.79.0 / 83。打开控制 App 后，GET /health 报 ok、0.79.0、契约 57，POST /api/status 认证成功。测试结束后 session=ended、can_start=true。
- **Windows 磁盘替换**。原探针 SHA-256 前缀 `5570c44a`，新探针 10,241,024 字节，SHA-256 `c3c189b71413c06c32a94d4e8d4cddd4259b9ec1bcad30cf4f5f184bdebaf97f`。主机清单核验通过。
- **独立进程**。复用归属已核对的两条转发，新探针以默认 both 模式运行，服务、认证、目录、协议版本、实际调用、结束和取消检查均通过，`RESULT PASS`。仓库外临时配置在 finally 中删除并核对不存在。自定义 MCP 点击驱动使用 structured 模式，补齐无会话通道的协议元数据后两版均能调用。
- **依赖方**。未更改依赖 Agent 配置或代为重连，依约由用户处理。未扩大至其他设备、普通商业应用及未改动作矩阵。

## 5. 审阅与取舍

提案首轮五项均采纳并经复检，详见[归档 §8.3 和 §11](../proposals/implemented/act-explicit-tap-ref-priority.md)。独立正式文档审计提出六项和一条补充，核对实现后全部采纳。接入引导避免误把可执行当成命中保证，候选说明涵盖合法委托，同链唯一与替代点回查条件对齐实际分支，Tier 4/5 遮挡按当前作用域描述。另纠正控制同步契约号在通过解码后缺失、null 或不匹配的既有 409 优先级，未改控制协议。八份正式文档最终复检 clean。
