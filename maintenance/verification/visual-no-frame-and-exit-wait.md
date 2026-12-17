# 虚屏无首帧与缩略图进程退出等待

2026-12-17，涉及 OnePlus 实机。分诊为采样策略与可选字段交付条件取舍，另有截图退出等待的性能问题。用户确认采用方案 A 和明确无首帧时省略，指定跳过提案。基线 `f1bdecc`，对照产物 `1a3332a`（0.75.0 / 54 / 78）。

## 1. 现象与触发条件

OnePlus PKR110、Android 16、1264×2780，未旋转的新虚屏。旧版独立 HTTP MCP 探针在 text、both、structured 执行附图 BACK，均为 executed、tree_change=unchanged、visual_change=unknown，内部耗时 1,142、1,128、1,119 ms。见[旧版验证记录](tree-and-visual-change-separation.md)。

从旧发布提交派生的临时诊断包 `6fe8f54`、`3c4cf92` 各运行三种模式，均记录到未消费首帧、前帧降级截图、后帧复用附图、双黑保护。六次逐次计算，新增视觉耗时中位数 314.1 ms，前帧约 300.4 ms，GL 尝试仅 0.15 ms，差分仅 0.068 ms。第二轮读到 EOF 后等退出分别耗时 100.220、100.215、100.190 ms。诊断结束已恢复原包，临时计时改动没有进入本次发布。

## 2. 复现和测试

- 先红。`VisualThumbnailSamplerTest.testProcessExit` 以可控时钟复现单次请求等待 12 ms 超过 5 ms 的上限。`VisualSampleTest.testNoFrame` 原来无法交付明确的无首帧标志，`TestDecodeVisualNoFrame` 原来拒绝相同头部，引擎 `TestActVisualNoFrame` 未做省略处理时仍返回 unknown。
- 定向复验。JDK 17 用 `javac --release 8` 编译并运行 `VisualSampleTest` 和 `VisualThumbnailSamplerTest`，以及 `go test ./internal/imaging -run '^TestDecodeVisual' -count=1`、`go test ./internal/engine -run '^TestActVisual(NoFrame|BeforeProof)$' -count=1` 通过。覆盖错误和过期回执、退出码、尾随字节、取消、等待期限和中断。覆盖首帧更新失败、旋转、错误来源或长度、附图有无和下一动作恢复正常采样。附图成功用例首次漏设模拟图源，补入有效图源并断言读取次数。
- 主代理全测。Windows amd64、Go 1.27.1、`GOEXPERIMENT=jsonv2`。忽略的 `build/ref-*.go` 干扰包枚举，使用 `git checkout-index --all --prefix=<临时导出目录>/` 导出暂存源码，执行 `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`，恢复主机环境后执行非引擎脚本。其余命令在仓库执行。

```powershell
pwsh -NoProfile -File scripts/generate-version.ps1 -Check
pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File android-control/test.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
```

版本校验和交叉编译通过。非引擎 18 包退出码 0，Android JVM 和前端 91 项通过，engine 1,019 个顶层用例分 16 组全部通过，墙钟 108.4 s。独立只读正式审计核对变更的 10 份文档、两份 README、源码、生成文件与发布脚本，结论 clean，无修订意见。

## 3. 根因

以下行号指基线。Android 类位于 `android-control/app/src/main/java/com/mobileuse/vnext/`。

- `shizuku/VisualThumbnailSampler.java:86` 在 EOF 后将全部剩余预算一次传给带超时的 waitFor。该机使用 java.lang.Process 默认的轮询实现。单独对照中观察到短进程约 40 ms 已退出，带超时等待约 100 ms 才返回。EOF 本身无法证明退出码为零。
- `VirtualDisplayRenderer.java:390` 将初始无帧与读取故障一起返回 null。`VisualSample.java:106–115` 的 auto 选择截图，双黑保护在 `internal/imaging/visual_diff.go:117` 给出 unknown。只将前帧置空会命中 `internal/engine/visual_change.go:171` 的缺证出口，无法表达主动跳过。

## 4. 实现与边界

实现提交 `09091c5bf3bafce2918092c88077f5f769c3a6ed`。发行 0.75.1，Android versionCode 79。响应字段的交付条件变化，共同契约递增到 55。无新增公开字段、参数、工具或 AIDL 事务。

- 缩略图进程按 min(5 ms, 剩余预算) 分段等待，每段复核连接和期限。保留原绝对截止时间、退出码、EOF、单在途工作与清理。5 ms 限制单次请求值，实际调度可能超出。
- 通过 GL、代次、表面及几何守卫后，只有 auto 前帧可返回明确的 NO_FRAME。MUVS v1 来源 1、标志 2、序号零、仅 28 字节头。Java 与 Go 均严格校验。引擎仅在本动作内记录跳过，不为比较抓图，不读后帧，仍交付请求的图片和树。不依赖前台为空，不等待首帧。
- Android 协作者提交的局部方案保留末段余量及结束前的期限复核，采纳原因是对端检查也可能耗尽剩余时间。无额外线程。

## 5. 同类核查及实机对照

`runThumbnail` 的退出等待只有这一条。普通命令、独立附图及进程生命周期等待的语义各异，未改动。首帧消费失败、GL 失败、ImageReader、旋转屏和主屏保留既有截图路径。已有帧而双黑、后帧缺失或超时仍属不可靠证据。输入授权、结果事实、树比较和连拍独立。

主代理在同机用 `javac -source 17 -target 17`、`d8 --min-api 30` 分别编译基线和修订后的 VisualThumbnailSampler、VisualDeadline 与临时 ExitVector，以 `adb push`、`app_process /system/bin com.mobileuse.vnext.shizuku.ExitVector` 运行，结束移除临时 dex。子进程给出 1×1 合成 RGBA 流，关闭 stdout 后执行 20 ms sleep。两版各 7 次均得到完整缩略图与零退出码。readProcess 用时中位数 115.375 → 68.328 ms，含流读取和实际子进程退出。这一对照不含真实截图采集。

### 正式交付

主代理从干净实现提交 `09091c5bf3bafce2918092c88077f5f769c3a6ed` 构建并核验两端。按 [AGENTS.md](../../AGENTS.md) 第 26 条核实 OnePlus 和两条既有转发 18881→18880、18883→18882，取 OnePlus 用户级测试变量，进程级兜底。仅使用仓库外的临时私有配置，退出时删除，保留原转发。

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
adb devices
adb forward --list
adb -s $dev shell getprop ro.product.brand
adb -s $dev install --no-incremental -r build/release/control.apk
adb -s $dev shell am start -n com.mobileuse.vnext/.MainActivity
adb -s $dev shell pm path com.mobileuse.vnext
adb -s $dev shell sha256sum $apk
foreach ($mode in 'text','both','structured') {
    ./build/mcp-probe.exe -transport http-remote -config $cfg -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -result-mode $mode
}
```

- 手机清单通过。同签名覆盖，证书 SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。APK 23,760,264 B，安装后摘要与清单相同，为 `4195e6003f35c63e242dabe1dd335606f765a4f9ce89f8e76908652596c0ba3f`。首次安装时间不变，保留私有数据，原密钥可用。版本 0.75.1 / 55 / 79。
- 磁盘替换和主机清单通过。Windows `build/mcp-probe.exe` 为 10,211,328 B，SHA-256 `ff6914682cde800fabd327706ce9b0176365ff37900013c03d2ca8a5c2db6196`。
- 新探针独立进程逐模式验证，三次均为 RESULT PASS，取消和会话结束通过。工具 14 个，目录指纹 `56e2f325db2f6890161bc9ef0bf3f7bf96584ea552e4f080bc58ab1e1a2d1476`，17,436 B 发现说明与源码匹配，协议 2026-07-28、2025-11-25、2025-06-18。
- 依赖方没有代为切换或重连。裸 HTTP 的契约头须使用 55。

### 空虚屏附图 BACK

同机正式包，按探针内部 act 计时，每版本每模式一次，单位 ms。旧版三次均为 unknown。新版三次均 executed、树 unchanged、观察完整，附图为 JPEG。探针摘要中的 none 是空值显示，由 [reporter.go](../../scripts/mcp-probe/reporter.go#L101) 生成，公开结果没有新增枚举。

| 模式 | 0.75.0 | 0.75.1 | 减少 |
| --- | ---: | ---: | ---: |
| text | 1,142 | 826 | 316 |
| both | 1,128 | 757 | 371 |
| structured | 1,119 | 813 | 306 |
| 三模式中位数 | 1,128 | 813 | 315 |

### 裸 HTTP 复核

临时源码导出内用 `go build -o ../compare.exe compare.go` 构建强类型客户端驱动。start 后确认虚屏无前台，逐次用新 O 交替发送附图与无图 BACK，在内存中检查原始观察对象是否含 visual_change，并核对附图存在性。另测 act(watch)，再打开受控 `com.mobileuse.probe` 并核对包与标题，交替执行静态 ESCAPE，最后 end。

| 同一虚屏上的动作 | 三次 act 耗时 ms | 结果 |
| --- | --- | --- |
| 空虚屏 BACK 附图 | 825、796、737 | 树 unchanged，省略视觉字段，附图可解码 |
| 空虚屏 BACK 无图 | 552、521、519 | 树 unchanged，省略视觉字段，无附图 |
| 受控页 ESCAPE 附图 | 826、816、758 | 两项均 unchanged，附图可解码 |
| 受控页 ESCAPE 无图 | 529、577、550 | 两项均 unchanged，无附图 |

额外一次空虚屏 BACK 连拍（2 fps、2 帧）为 complete，交付分镜图，观察省略视觉字段。同一代次后续已绘制页面仍能正常比较。最终 status 为 ended、cleanup complete、can_start=true。

## 6. 未覆盖项与原因

样本量仅支持本机对照，未在正式包重新插入阶段计时，不推断所有设备的 p95 或等待改动单独贡献了多少端到端降幅。未切换主屏共享，未制造驱动异常、旋转和受保护页面。短进程对照无法推出主屏截图收益。临时诊断中从已打开的 App 退出后再按 BACK 的一次 504 位于输入派发阶段，不属于本次两项改动，未调整输入超时或补发策略。
