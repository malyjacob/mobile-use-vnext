# 滚动轴向、效果与静态拒绝验证

涉及实机。2026-12-31，Windows amd64、Go 1.27.1、GOEXPERIMENT=jsonv2，OnePlus PKR110。实现提交 `f3ac9eeef854f8a44ea12a5959cc2849d274c5c2`，版本冻结基线 `611dff2`。见[提案归档](../proposals/implemented/scroll-axis-effect-and-error-guidance.md)。

## 已实现与归因

按提案取舍执行。e8bed5b 的 internal/observation/build.go:693–785 让子项覆盖固定类、解包单页并仅看相邻重叠。ScrollClassAxis 同时影响直接引用与重叠分类。internal/mcp/result_text.go:766 和 scripts/mcp-probe/result_v4.go:776、2143 分别吞掉和拒收 unknown。internal/engine/scroll.go:586 与 scroll_touch_layers.go:173 附加候选却没有区分全页为空、遮挡和不可执行。保留双参照效果判据、静态拒绝的恢复与接纳语义、契约 80。独立只读 docs 审计 8 文件 clean，采纳结论，核对版本源与目录摘要一致。

## 已单测与构建

- 先运行 `go test ./internal/observation ./internal/engine ./internal/mcp ./scripts/mcp-probe -run 'ScrollAxis|ScrollGuidance|Effect|CatalogFingerprintBaseline|DiscoveryContent'` 与 `go test ./internal/engine -run ScrollGuidance -v`。旧版网格误报、固定类被覆盖、缺行、探针拒收和两种提示缺失均先红。Pager2 用例最初夹具缺 byRaw 拓扑，改用 trajectoryView 后以独立反向对照为准。
- `go test ./internal/observation ./internal/mcp ./scripts/mcp-probe`、引擎 `-run 'TestScrollAxisPager2|TestScrollGuidance|TestScrollRevalidateLayoutOnlyConflictKeepsContainer'` 与 `-run 'ScrollGuidance|ScrollOverlayOccluded|ScrollStaticCandidates|Decoration|Issue42|ProposalScroll'` 通过。临时 `go test -overlay <外部文件>` 分别撤掉交轴共交、折返上限、双项比例、固定类限制，separate_rows、shadow_fold、tall_pair、TestScrollAxisPager2 分别失败，未改工作树。
- `./scripts/generate-version.ps1` 和 `-Check` 通过。集中执行 `./scripts/test-nonengine.ps1`（21 包）、`./scripts/test-engine.ps1`（1284 顶层，16 组，83 秒）、`./android-control/test.ps1 -SkipWeb`、设置 GOOS=linux、GOARCH=arm64、CGO_ENABLED=0 后 `go build ./...` 均通过。
- 干净实现提交依次运行 `./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`、`./scripts/build-host-tools.ps1`、`./scripts/build-host-tools.ps1 -VerifyOnly`。两清单同提交，0.111.0 / 80，versionCode 117。14 工具指纹 `b5cfc8df75c223edd2b2b2accde6b7fb976df4a3a752c6a181c7d3635bc036d7`。control.apk SHA-256 `da88bedbc1063f8434d284604e6eadab4aa0fcd292ecfdd8243e380965e7f0e4`，磁盘 build/mcp-probe.exe 替换后 SHA-256 `9794a8f25e50e27b281c5edc61b560c36679fbf4ef11d49d870364fc53a626c5`。

## 已实测

1. `adb devices -l`、`adb forward --list` 核对 OnePlus 和既有 18881→18880、18883→18882。旧会话 ended。首次 status 漏契约头返回 409，补 X-Mobile-Use-Contract 后确认可启动。执行 `adb -s <serial> install -r build/release/control.apk`、`adb -s <serial> shell am start -n com.mobileuse.vnext/.MainActivity`，保留数据。独立 `./scripts/build-probe.ps1 -Isolated` 后执行 `adb -s <serial> install --no-incremental -r android-control/build-probe/test-target/probe.apk`。/health ok、0.111.0、80，status 可启动。
2. `build/mcp-probe.exe -transport http-remote -config <仓库外临时配置> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -result-mode <both或text>` 两次 RESULT PASS，discover 三协议版本、14 工具描述与 schema、清单指纹、会话收尾均通过。配置已删除，保留原有转发。未切换依赖 Agent。
3. 临时 Python 驱动经 /mcp 的 2026-07-28 tools/call，补全客户端协商元数据后 start P2946_33，虚屏 1264×2780，app.open com.mobileuse.probe。ProbeActivity 的 O1680_13 坐标与 TAP 引用分别返回 invalid_target/no_scroll_container、unsupported_node_action/not_scrollable，文本与结构化消息一致，含 swipe，两次 status 均 ready。回到该页用 /api/act 在 O1680_40 核实两次 HTTP 422 和 ready。
4. 用 `adb -s <serial> shell am start --display <虚屏> --task <测试任务> -n com.mobileuse.probe/.ObservationFixtureActivity --es scene axis-<场景>` 后 observe(full)，act(scroll,down,step)。two 的 O1680_14/16、four 的 O1680_17/19 在动作前后均无轴，卡片数分别为 2 和 4。x、y 分别显示对应轴，标题区 (500,165) 竖滑在 O1680_20 仅返回基础句，O1680_21 提示 details.candidates，两次均 ready。
5. y、empty、four 的 both 输入 O1680_21/25/29 分别得到 observed、unknown、not_observed，逐一断言文本行等于结构化 state。text 输入 O1680_23/27/31 分别输出相同三态。另在同一任务启动 ScrollTrajectoryActivity（--ei scene 4 --ei generation 1），O1680_33 外层竖滚为 observed。直接启动 ProbeActivity 未切回根页面，经两次 act key BACK 返回。end executed，cleanup complete，can_start=true，`adb shell dumpsys activity activities` 和 `recents` 无测试任务。

本次实机窗口只涵盖受控探针，未验证第三方页面。全遮罩、装饰摘要、缺滑动能力、外层平移由自动化用例覆盖，实机采用正交候选与无锚点路径。未对提案中的性能估算做基准测试。
