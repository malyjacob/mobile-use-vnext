# 树与画面变化分离验证记录

2026-12-17，涉及 OnePlus 实机。分诊为契约与采样策略取舍，按[归档提案](../proposals/implemented/tree-and-visual-change-separation.md)实施。主代理执行全测、覆盖安装和实机验证。

**结论。** 契约 54、手机 APK 和 Windows 探针已交付。受控静态页能得到两项 `unchanged`，计数已增加时视觉仍可为 `unchanged`。离屏细线的固定分母验收通过。空虚屏附图 BACK 变慢且三次均为 `unknown`。没有足够证据判定完整快轨耗时达标，也没有五个用户场景的成功率或 Agent 调用量对照。

## 1. 版本、环境与审查

- 设计基线 `03f9776ce6d3ac1e12ad7f9540959f26f2509d06`。手机旧产物来自 `2f4b350392fc065372df2524836d8ac8a297b9fe`，发行 0.74.0、契约 53。
- 实现与正式文档 `0139ee3bf85b91cc5511cc2872214e8b167d2094`。最终发布 `1a3332af624926653baec42bb436bda1ab6be77d` 仅追加探针成功摘要修正及测试。两次均为 0.75.0、契约 54、versionCode 78。
- Windows amd64，PowerShell 7.7，Go 1.27.1，`GOEXPERIMENT=jsonv2`。设备为 OnePlus PKR110、Android 16，物理屏 1264×2780。公开接口验证使用虚拟屏。
- 独立只读提案审阅和复检在实施确认前完成。采纳旋转复核、串行通道时限、固定分母，防止同尺寸误比、阻塞重验和选择性计数。采纳旧键显式拒绝、纯写入省略、低对比边界和提案纳入版本控制，分别保护响应扩展性、区分缺证和不适用、锁定分级边界并保证构建可追溯。
- 实施阶段另做独立只读正式审计，覆盖变更的 11 份 `docs/` 和两份 README。六项均采纳并反馈。主屏代次与虚屏创建命令分开，额外 SFID 复核受原截止点约束，复用仅接纳 16 字节头的合规 raw，防止过期或误比。两份 README 修正旧契约号，集成示例校正 O 的交付时序，三种投影分别说明质量字段，避免调用方误读。复检 clean。Android 协作者也指出主屏绑定差异，按同一理由采纳。

## 2. 主机测试与反向对照

在首个实现提交前集中执行。工作区忽略的 `build/ref-*.go` 会干扰包枚举，因此用 `git checkout-index --all --prefix=<临时导出目录>/` 导出已暂存源码执行交叉编译和非引擎测试。其余在仓库工作区运行。

```powershell
$env:GOEXPERIMENT='jsonv2'
pwsh -NoProfile -File scripts/generate-version.ps1 -Check
# 在干净导出的源码中，交叉编译环境变量仅用于 go build
$env:GOOS='linux'
$env:GOARCH='arm64'
$env:CGO_ENABLED='0'
go build ./...
# 另用主机默认 GOOS、GOARCH 和 CGO_ENABLED 的 PowerShell 执行各测试脚本，保留 GOEXPERIMENT=jsonv2
pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File android-control/test.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
```

| 范围 | 结果和证明窗口 |
| --- | --- |
| 版本与编译 | 生成文件校验通过，linux/arm64 无 CGO 编译通过 |
| Go 非引擎 | 18 包退出码 0，16 个含测试，2 个无测试。覆盖编解码、原语绑定、图像算法、被动文本、客户端、MCP 与探针 |
| Android | JVM 26 项和前端 91 项通过，包括 `VisualSampleTest`、`VisualThumbnailSamplerTest`。Java 与 Go 共享 67×35 → 32×17 的 RGBA/RGBX 向量，SHA-256 为 `d06017417fb278733d60516500bd70900d60021e4dc06b418ef24ccb40f88a84` |
| 引擎 | 16 组、1,018 个顶层用例全部通过，墙钟 112.2 s。定向断言覆盖重验顺序、目标移动、超时、跨轨、双黑、STOP 前后帧、截图与原图复用、几何失配、手势特例及实际基线抑制 |
| 反向对照 | 仓库外 `go test -overlay` 去掉强度下限、移除双黑守卫、将前帧移至实时 Capture 后，分别使 `TestVisualChangeThresholds`、`TestVisualEvidence`、`TestActVisualBeforeProof/tap` 如期失败。变体未进入构建 |

**关联缺陷。** 基线 `internal/android/boottime_linux.go:16` 在 `Timespec.Nano()` 已包含整秒时又加一次秒数。`TestBootMillis` 先红，12,345 ms 得到 24,345 ms。改为纳秒直接换算，核查共用时钟的 `internal/android/gesture.go:221`。主屏绑定用 `TestVisualDisplayBinding` 先复现再修正，模式代次仍须存在，创建命令应为空。两项随全测通过。

**发布后探针修正。** 首次三模式均通过，但成功行没有列出变化与耗时。首个实现提交的 `scripts/mcp-probe/checks.go:1430` 将诊断放在异常分支。核查同函数各出口和三种投影。`go test ./scripts/mcp-probe -run '^TestProbeActAcceptsVisualChange$' -count=1` 新增成功行断言后三模式均先红。移至 `actCheck` 成功行后 `go test ./scripts/mcp-probe -count=1` 通过，16.195 s。仅改探针与测试，按影响范围未重跑整套，重新构建和核验两端。

## 3. 构建和交付

两次均由干净实现提交构建，`source_dirty=false`。先核对唯一目标与既有转发，再核对清单、签名和产物。以下命令用变量代替设备标识和临时配置路径。

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
adb forward --list
adb -s $dev shell getprop ro.product.brand
adb -s $dev install --no-incremental -r build/release/control.apk
adb -s $dev shell am start -n com.mobileuse.vnext/.MainActivity
foreach ($mode in 'text','both','structured') {
    ./build/mcp-probe.exe -transport http-remote -config $cfg -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -result-mode $mode
}
```

| 产物 | 首次 SHA-256 | 最终大小与 SHA-256 |
| --- | --- | --- |
| `build/release/control.apk` | `29dddc471fc97d1b53ead00400abbd4a777249db2448107e19ecec844baab170` | 23,760,264 B，`21632125f557bf103e8235bfae836b69e25ea009d659f776a936898467777732` |
| `build/mcp-probe.exe` | `e484fd788802958468e9e6518c84b2557bf741d66cf9af39ef03759b8fc99b6f` | 10,211,328 B，`d4e4e45a2d53ada3e7148af7791f08434ffe1f6eaa45b0ea7b35e9be0ee98e70` |

1. **手机。** 双清单通过。签名证书 SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。两次同签名覆盖安装成功，保留私有数据，原接入凭据可用。`/health` 返回 0.75.0 / 54。
2. **磁盘替换。** Windows 探针从 `0dba5ac4459174102fd5dd89659b9eba5f37b5a658c54883c558f8eb5d936656` 替换为表中最终版本。手机和主机清单的源码提交及目录指纹一致。
3. **独立进程。** 核实既有 18881→18880 和 18883→18882 均指向该 OnePlus。按 [AGENTS.md](../../AGENTS.md) 第 26 条从用户级、进程级依次取对应密钥。只使用仓库外临时私有配置，用后删除。两轮 text、both、structured 均各自 `RESULT PASS`。14 个工具，指纹 `56e2f325db2f6890161bc9ef0bf3f7bf96584ea552e4f080bc58ab1e1a2d1476`，说明 17,436 B 与源码一致。核验 2026-07-28、2025-11-25 和 2025-06-18，包含鉴权、Origin、等待、取消和会话关闭。最终 `status` 为 ended、cleanup complete、can_start=true。既有转发保留。
4. **依赖方。** 未改依赖 Agent 的配置，未代为重连。旧解析器需要支持契约 54 的观察字段和列名，不能只检查 result v4 头。

## 4. 实机公开接口

### 4.1 受控虚屏

在仓库外分别用对应契约的 `internal/client` 构建临时驱动，运行 `old-probe.exe`、`new-probe.exe`，附图与手势另用 `go build -o ../double-probe.exe extra.go` 构建。仅在虚屏已结束且可准入时启动。依次执行 start、app.open 到 `com.mobileuse.probe`、等待 1 s、每次动作前 observe(full) 核对包和标题、act、end。计时仅含主机客户端的 act，单位 ms。p50 和 p95 用最近秩，五个样本的 p95 为最大值。

| 路径 | 旧版 | 首次实现 | 最终发布 |
| --- | --- | --- | --- |
| 静态 ESCAPE，5 次 | 502、524、515、564、540 | 543、538、562、550、550 | 512、561、591、530、540 |
| 静态 p50 / p95 | 524 / 564 | 550 / 562 | 540 / 591 |
| TAP 计数，1 次 | 560 | 585 | 564 |
| 点击打开第二页，1 次 | 552 | 576 | 565 |

最终版 7 次均为 executed。静态 5/5 两项均为 unchanged。计数点击省略 tree_change，visual_change 为 unchanged。普通跳转两项均省略。首次实现对应结果一致。只能从响应确认字段，不能用省略证明底层未读后帧。

附图另测静态 829 ms、计数点击 837 ms，均交付图片且视觉为 unchanged。动作后 500 ms 再读完整树确认计数为 1。独立会话坐标双击同一计数按钮 1,108 ms，附图成功，视觉仍为 unchanged，复读确认计数为 2。小范围文字变化可能没有足够的有效面积。

附加双击跳转实验中，首次驱动误传 ref，双击只接受坐标。改取本次观察中按钮中心后，驱动首次仅记录通用失败，另一个独立会话捕获 HTTP 504、`action_result_uncertain`。不据此推定发生了几次点击或归因于采样。该实验与上表的普通单击分开，不计入成功样本。各会话均已结束。

### 4.2 独立 HTTP MCP 探针的空虚屏

每版本每模式一次附图 BACK。主机从收到 inspect 成功行到收到 act 成功行的间隔用于跨版本对比。新版另列探针内部计时，二者的起止点不同。

| 模式 | 旧版主机 ms | 最终版主机 ms | 最终版内部 ms | 最终结果 |
| --- | ---: | ---: | ---: | --- |
| text | 741 | 1,141 | 1,142 | executed，unchanged / unknown，quality 省略 |
| both | 709 | 1,129 | 1,128 | executed，unchanged / unknown，quality stable |
| structured | 852 | 1,119 | 1,119 | executed，unchanged / unknown，quality stable |

合并三模式主机间隔 p50 / p95 从 741 / 852 ms 增至 1,129 / 1,141 ms。新版本三次均有图、树未变、视觉缺证。现场缺少分轨事件，无法确定 unknown 的原因或将增加的时间归入某一采样阶段。样本数少且是空白页，不外推到普通页面。

## 5. 手机离屏向量

在同一设备按提案的 1080×2400 尺寸验证。用 SDK 37.0 的 android.jar、构建工具 36.0.0 和仓库的 [VisualVectors](../../scripts/visual-vectors/VisualVectors.java)、[StreamVector](../../scripts/visual-vectors/StreamVector.java)。以下省略临时路径初始化，上传的文件在 finally 中移除。

```powershell
$src='android-control/app/src/main/java/com/mobileuse/vnext'
javac -source 17 -target 17 -encoding UTF-8 -cp $jar -d $vec "$src/VirtualDisplayRenderer.java" "$src/VisualSample.java" "$src/VisualGlSampler.java" "$src/DiagnosticLog.java" "$src/shizuku/VisualDeadline.java" "$src/shizuku/VisualThumbnailSampler.java" scripts/visual-vectors/VisualVectors.java scripts/visual-vectors/StreamVector.java
jar cf "$vec/classes.jar" -C $vec com
d8.bat --min-api 30 --lib $jar --output "$vec/vectors.jar" "$vec/classes.jar"
adb -s $dev push "$vec/vectors.jar" $remote
adb -s $dev shell chmod 444 $remote
adb -s $dev shell "CLASSPATH=$remote app_process /system/bin com.mobileuse.vnext.VisualVectors"
adb -s $dev shell rm -f $remote
```

实际 GL 消费 SurfaceTexture，流式链读取内存构造的 16 字节头和 RGBA 数据。白底黑线横跨 [135,945)，厚 2px，起点为 630+i，移动 45px，i=0…14。每个偏移再配一对静态图。包头、轨道、帧序及方向校验通过后，驱动按提案公式分级。Go 生产比较器另由 `TestVisualThinLine` 覆盖。单次线性理想坐标模型仅检出 2/15，分级模型 15/15。

| 手机缩小路径 | 移动 15 对 | 静态 15 对 | 前帧 p50 / p95 μs | 后帧 p50 / p95 μs | 每对合计 p50 / p95 μs | 最慢一对 μs |
| --- | --- | --- | ---: | ---: | ---: | ---: |
| 渲染器 | 15 minor | 15 unchanged | 4,126 / 6,216 | 4,415 / 6,574 | 9,044 / 12,033 | 65,688 |
| 流式 | 15 minor | 15 unchanged | 2,400 / 5,802 | 2,405 / 5,601 | 4,822 / 11,403 | 95,941 |

每轨 30 对，无错轨、无效或漏测。离屏驱动每对都直接调用缩小器，不经过树门禁和公开字段发布，unknown、未触发、字段省略不适用。GL 的生产者固定等待 50 ms 在计时外。流式计时包含合成源填充，不包含启动 screencap。两者均未计入完整桥接、显示复核和引擎处理。**不能据离屏 p95 认定完整快轨满足 15 ms 目标。**

用仓库外向量副本追加合成控制组。每个格子各 5 对，同一 1080×2400 白底，统计顺序为 unchanged / minor / major / 无效。预览组用单独 EGL 消费者接收 270×600 的 Activity sink。首次未消费纹理只收到 1 次回调，改为逐帧 updateTexImage 后收到 51 次回调，表中采用有持续消费的结果。

| 变化 | GL 无预览 | GL 接预览 | 流式 |
| --- | --- | --- | --- |
| 静态黑矩形 870×1170 | 5/0/0/0 | 5/0/0/0 | 5/0/0/0 |
| 同矩形下移 600px | 0/0/5/0 | 0/0/5/0 | 0/0/5/0 |
| 时钟数字增加 30×5 横段 | 5/0/0/0 | 5/0/0/0 | 5/0/0/0 |
| 3×70 光标显隐 | 5/0/0/0 | 5/0/0/0 | 5/0/0/0 |
| 高 8px 进度条增长 120px | 5/0/0/0 | 5/0/0/0 | 5/0/0/0 |

## 6. 验收边界

- **五个用户场景均未执行。** 三个应用在设备上。X 图片缩放、X 图片拖动、小黑盒图片缩放缺固定图片与起始视口，小黑盒价格图切换缺指定商品与图表区间，网易云音乐罗马音切换缺指定曲目、播放位置和原开关状态。未操作个人页面、播放或更改设置。无成功和点偏配对、独立画面标注、触发率、遗漏率或运动干扰统计。合成矩形仅用于大范围变化分级。
- **轨道和时延。** 未切换主屏共享，未实测主屏开销。未强制虚屏旋转或制造 GL 失效，未在发布进程采到受控分轨诊断。无法给出端到端每轨 p50/p95、降级率、同帧率、原图复用率或完整快轨达标结论。保留 15 ms 目标和分级阈值。离屏预览接收不覆盖控制 App 窗口开关。
- **故障与并发。** 独立探针覆盖实际取消。采样中的 STOP、几何失配、工作期限和迟到发布由测试替身或可控时钟覆盖，未在手机上强制阻塞 Binder、管道或中断设备工作。未将故障注入和所有重验、连拍、滚动组合逐项在设备重建。
- **取消建议的影响。** 探针验证说明、等待和实际观察投影。冷启动、首个纯图页、持续稀疏页和有图滚动未分别做端到端对照。实际时钟、光标和进度条未逐项实测。没有真实 Agent 同任务对照，不声称减少截图、等待、重复输入或任务耗时。
