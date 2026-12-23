# snap 节点、原屏矩形与纵向分区验证记录

**涉及实机。** 2026-12-24（UTC+8），主代理在 OnePlus PKR110 上完成同签名覆盖部署、手机 HTTP MCP 独立验证、虚拟屏合成场景与用户 STOP 验证。截图业务只针对 `com.mobileuse.probe`。测试结束及归档前复查，会话为 `ended`，收尾为 `complete`，`can_start=true`。

[归档提案](../proposals/implemented/snap-node-and-region.md) · [接口契约](../../docs/interface.md) · [独立探针运行说明](../../docs/runbook.md)

| 范围 | 结果与证据边界 |
| --- | --- |
| 已实现 | 取舍类提案 R4，实现提交 `fb5a6c1804740e2d02829566fb96d5f8df2120d7`。保留全屏，新增节点、可选严格重验、矩形、三个预设。原帧先裁后缩，成功的局部图附 `image.crop`。不消费 O，不重放图片。 |
| 已单测 | 协议、HTTP 并发、选区留存、严格身份与几何、终态、编码、SDK、MCP 和独立探针。五处反向对照均暴露错误。两份全量脚本各跑一次，首跑失败修复后复测关联的三个包及引擎 92 项，详见 §1。 |
| 已实测 | 同一源码构建手机单 APK 与 Windows 探针。`both`、`text`、`structured` 三次独立运行各 47 项符合预期，共 117 次交付单图、24 次预期无图、0 项跳过。另有 5 次预热、100 次稳定采样与 1 组实际用户 STOP。 |
| 审查与接入 | 用户确认实施并明确跳过独立文档及实现审查。主代理自查代码、规范和 11 份正式文档，检查两份 README、仓库调用指南、版本、指纹、示例及链接。依赖 Agent 的配置和重连由用户处理，未切换依赖进程。 |

## 1. 主机验证与故障归因

Windows amd64，PowerShell 7.7.0，Go 1.27.1，`GOEXPERIMENT=jsonv2`。版本冻结基线为 `d638e6cea167ec2cf962d136a5fbec1690f2b55e`。以下命令在仓库根目录执行。构建目标变量仅在对应构建进程设置。

```powershell
$env:GOEXPERIMENT='jsonv2'
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
go run ./scripts/toolcatalog
pwsh -NoProfile -File ./scripts/test-nonengine.ps1
pwsh -NoProfile -File ./scripts/test-engine.ps1
```

工具仍为 14 个，仅 `snap` 入参 schema 改变。schema 结构摘要 `e39fb779af20cecab0b3106661fa878da6a801ab7654e87827a4c16adb8359fa`，发现内容摘要 `a6c71aa9bc6c53b7d1277265d9bb8ca2f56e28b60c6b602517569d0390a1634b`。保留 `result v4`、`tree v6`、`inspect v4`、`shell v2`。版本生成校验、格式与差异检查通过。实现阶段核对 188 个 Markdown 相对链接目标及锚点。正式文档无新增过程性措辞。全文件复核时，基线的“等待下一步”是 App 状态文案，`P3` 是示例操作 ID，两者均予保留。

### 1.1 首次失败与修正

新增请求与局部输出用例先暴露原接口缺口。以下归因中的基线行号均取自 `d638e6c`，回归用例随实现提交保留。

| 先红的用例或检查 | 现象、根因和同类核查 |
| --- | --- |
| `TestSnapLocalCommitAuthority` | `transport`、`revoked` 在编码后仍能交图，`transport_cancel` 的撤权优先级错误。基线 `internal/engine/snap.go:312` 的手写判定漏掉显式撤权和设备传输代次。改用 `workAuthorizedIgnoringDeadlineLocked`，同时核查共用终态判定的 `watch`，覆盖显示换代、租约、取消与并发终态。 |
| `TestSnapWorkDeadlineFreezesBeforeLateCommit` | 全量首跑把应为 `work_deadline` 的请求判成 `revoked`。基线 `internal/engine/retirement.go:186` 先设置冻结标记，再进入图片分类。接入撤权检查后读到了自身写入的标记。改为在同一时刻取冻结前授权，区分原有撤权和工作到期。复测包含 `Watch` 和 `ActWatch`。 |
| `TestSnapInvalidImageLosesCropBeforeProjection` | SDK 拒绝与预设不符的图后，`both` 仍有图片元数据。基线 `internal/client/client.go:752` 将完整结果交给错误对象，`internal/mcp/server.go:595` 又选用该结果。在无效响应的共同出口复制摘要并剔除被拒的顶层图，保留其他已确认事实。三个投影均断言无图、无 `crop`、无 Base64。 |
| 全屏中断回归与 `TestSnapHTTPQueue` | 局部新增的提前中断检查一度改变全屏编码调用次数，改为仅对局部生效。原占位夹具先于队列超时结束，改用生效时限 60 秒的阻塞 `snap` 加可控时钟，确认 45 秒进入队列超时，未改变线上默认时限。 |
| `test-nonengine.ps1`，30.829 秒 | 20 个包，16 个通过、2 个无测试、2 个失败。`internal/mcp` 的发现摘要仍用旧值、测试文本解析器不识别 `crop`、调用指南 LF 长度 16,129 B 超过 15,000 B。核对差异后同步摘要和解析器，压缩至 14,937 B。`scripts/mcp-probe` 的模拟适配器和真实适配器集成夹具沿用 4,096 B 占位数据，改用真实 461×1024 JPEG，保留完整解码校验。 |
| `test-engine.ps1`，133.5 秒 | 1,164 个顶层用例，16 个互斥分组并发，每组 5 分钟。15 组通过，G5e 的 74 项中只有上表的冻结分类失败。 |

修正后按受影响范围复测。三个包分别通过，耗时 1.621、2.437、18.223 秒。引擎覆盖完整 G5e 及 `Watch`、`ActWatch`，92 项通过，耗时 81.114 秒。两份全量脚本没有重复执行。以下静态检查和目标构建通过。

```powershell
go test -count=1 ./internal/client ./internal/mcp ./scripts/mcp-probe -timeout 5m
go test -count=1 -timeout 5m -run '^Test(?:S(?:$|[^cht])|ScrollDynamic|Watch|ActWatch)' ./internal/engine
go vet ./internal/protocol ./internal/client ./internal/engine ./internal/imaging ./internal/mcp ./internal/observation ./internal/httpapi ./scripts/mcp-probe ./cmd/device-service
git diff --check
$env:GOOS='linux'
$env:GOARCH='arm64'
$env:CGO_ENABLED='0'
go build ./...
```

### 1.2 测试窗口与反向对照

| 入口与用例 | 实际断言 |
| --- | --- |
| [协议](../../internal/protocol/snap_region_test.go)、[HTTP](../../internal/httpapi/snap_region_test.go) | 组合校验含显式 `false`、非法 O/P、重复或变体键、空值、非整数与溢出。预设高度 1 至 4,097，宽 1、93、2,400。以重叠的 HTTP 请求验证交付预留不足、6 项排队、第 7 项被拒、45 秒超时和额度释放。 |
| [投影](../../internal/observation/snap_test.go)、[引擎](../../internal/engine/snap_region_test.go) | 折叠扩展不连锁。树的（宽、深）组合为 (1,256)、(512,1)、(30,12)，访问次数等于完整树与 compact 节点总数。单份及总留存预算均测试恰好足够和少 1 B 两种情况。历史基线空 delta 与仅详细几何变化各自取框。普通读取移除后代后仍直接查表。 |
| `TestSnapStrictSingleCapture` 等 | 成功时普通与严格的采树、读帧、编码次数分别为 0/1/1 和 1/1/1。实时身份失配为 1/0/0。3 秒树图间隔通过，多 1 ns 拒绝。核对双框双向 95%、换窗、任务、反向歧义、证据截断、预算与字段来源。数字例外覆盖金额、相对时间和进度，拒绝规格、同名项、字段互换及越界进度等。 |
| `TestSnapLocalQueuedEvictionAndCancellation`、`TestSnapStrictInterruptedStages`、`TestSnapLocalCommitAuthority` | 等位时淘汰原 O，取位后拒绝。取树、预览投影、读帧各注入请求取消和会话结束，另在编码到提交间注入 8 种归属、终态和时限变化。核对释放工作位、原 O、无图重放及优先级。 |
| [图像内核](../../internal/imaging/crop_test.go) | 137×89 合成色带，PNG 与 12/16 字节头的 RGBA、RGBX 共 5 种来源，5 个矩形和 2 种长边限制。与逐像素复制选区后编码的结果逐字节相等，包括末像素 1×1、窄列、偏移和全幅。错屏、坏框、截断和超额均拒绝。 |
| [MCP](../../internal/mcp/snap_test.go)、[探针](../../scripts/mcp-probe/snap_result_test.go) | 逐字段透传、文本词序、单图、结构化与文本一致。拒绝错位、篡改原点、非整数、空选区、重复选区、双投影冲突和损坏 JPEG。 |

在仓库外用同一份临时 Go overlay 注入五处回退，运行下列定向命令。`<overlay>` 为临时文件占位，未修改工作树。预期失败均命中。正常实现通过相应用例。

```powershell
go test -overlay '<overlay>' -count=1 ./internal/mcp ./internal/engine ./internal/imaging -run 'TestSnapLocalProjectionAndForwarding|TestSnapLocalModesAndReplay|TestSnapStrictSingleCapture|TestEncodeCropPixelReference'
```

| 注入的错误 | 失败用例 |
| --- | --- |
| MCP 只转发 `reference` | `TestSnapLocalProjectionAndForwarding` |
| 去除 O 原屏校验 | `TestSnapLocalModesAndReplay` |
| 覆盖率只验一侧 | `TestSnapStrictSingleCapture/one_way`、`only_base` |
| 不复核折叠内容 | `TestSnapStrictSingleCapture/model`、`spec`、`same_resource_changed`、`truncated` |
| 全屏缩小后才裁 | `TestEncodeCropPixelReference` |

### 1.3 合成树开销

运行 `go test ./internal/observation -run '^$' -bench '^BenchmarkSnapProjection$' -benchtime=1s -benchmem`。Windows，AMD Ryzen 7 5700X，100 张均产生扩展的合成卡片。两组均构造 compact，对照组不向成本计算传入 compact。`retained-B` 是有序序列化的留存预算值。

| 选区归集 | 迭代 | ns/op | 分配 B/op | allocs/op | retained-B |
| --- | ---: | ---: | ---: | ---: | ---: |
| 关 | 7,368 | 138,824 | 81,329 | 1,514 | 14,488 |
| 开 | 6,561 | 190,963 | 119,725 | 1,542 | 18,245 |

这组合成树每次构造平均增加 52,139 ns，额外分配 28 次、共 38,396 B，计入快照的成本增加 3,757 B。预算值不能换算为手机常驻堆内存。

## 2. 构建、安装与独立接入

实现提交工作树干净。JDK 17，Android Build Tools 36.0.0。设备目标 Linux arm64，主机目标 Windows amd64，均关闭 CGO。控制 APK 内含手机服务与 HTTP MCP。合成探针 App 独立构建并安装，仅作测试靶。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
./scripts/build-probe.ps1 -Isolated
```

正式清单 `build/release/manifest.json` 与主机清单 `build/host-tools-manifest.json` 在部署前和归档前均核验通过。两者 `source_commit` 与上列完整实现提交相同，`source_dirty=false`，发行号 `0.88.0`、共同契约 `63`、14 工具目录 SHA-256 `222957900295eb9a791523ffe2892ab8bfcbe89e7c375628f3b1a050ed38ff33` 一致。正式清单 `maintenance_evidence=false`。后续归档只改维护材料。

| 磁盘产物 | 字节 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | 24,841,608 | `83eebebc6bab2ab6534f9e59afd2709bda2b971872da5442abf8f3ab422a96ea` |
| `build/mcp-probe.exe` 替换前 | 10,407,424 | `275706f58b16e0eb84dd182fcdd62a2b8d1d00d38c50edae943b924d4fb2e17f` |
| `build/mcp-probe.exe` 替换后 | 10,648,064 | `fa9239b348fdb1cff2d98ea6c01b45e2c05d157172a15a09072cf4f1338d5f65` |
| `android-control/build-probe/test-target/probe.apk` | 115,162 | `c5be4f85a73b09fefd88416f32a0c61a52eb0f86ee1d380e0018b613781a2ee9` |

### 2.1 OnePlus 覆盖部署

目标 OnePlus PKR110，Android 16，SDK 36。先核对 `adb devices -l` 和 `adb forward --list` 的设备与归属，后续 `$serial` 仅表示已确认设备。检查旧端 `0.87.0 / 62 / 92` 已无活动会话、收尾完成。用 `aapt2 dump badging`、`apksigner.bat verify --print-certs-pem`、手机 `dumpsys package` 检查包名、版本与签名。以下为两包签名证书 SHA-256。

- `com.mobileuse.vnext`，`0.88.0`，versionCode 93，`85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。
- `com.mobileuse.probe`，`0.1.0`，versionCode 1，`3edce8dc443bdac533f1d65c94a33aa1c81f9e6519e1785e9dd42c6d1cc8cc36`。

```powershell
adb devices -l
adb forward --list
adb -s $serial install -r build/release/control.apk
adb -s $serial install --no-incremental -r android-control/build-probe/test-target/probe.apk
adb -s $serial shell am start -n com.mobileuse.vnext/.MainActivity
adb -s $serial forward tcp:18881 tcp:18880
adb -s $serial forward tcp:18883 tcp:18882
adb forward --list
```

两次覆盖安装成功。用手机 `pm path`、`sha256sum` 回读两份已安装的 base.apk，均与表中产物一致。保留 App 私有数据，原配对继续可用。HTTP `GET /health` 返回 `ok / 0.88.0 / 63`，`POST /api/status` 返回虚拟屏模式且允许启动。签名预检、安装和操作控制页时，部分组合命令被自动审批拦截，拆成只读核验和限定设备的单项操作后完成。未卸载、清库或更换密钥。

### 2.2 新 Windows 进程

每次先复核两条转发与设备。按 Windows 用户级优先、同名进程变量兜底规则读取 `MOBILE_USE_TEST_TOKEN_ONEPLUS`。下列 `$config` 指仓库外临时私有文件，逐次使用后删除。三个模式分别启动独立进程，HTTP 服务由主机 18881 转至手机 18880，HTTP MCP 由 18883 转至 18882 的 `/mcp`。

```powershell
./build/mcp-probe.exe -transport http-remote -config $config -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite snap -result-mode $mode -timeout 480
```

依次设 `$mode` 为 `both`、`text`、`structured`，三次首次执行均通过。未认证请求 401，拒绝的 Origin 403，允许的 Origin 200。`2026-07-28`、`2025-11-25`、`2025-06-18` 握手与兼容检查通过，旧协议会话删除返回 204，复用返回 404。工具名称、描述、schema 与两份清单的目录指纹吻合。磁盘替换与上述独立进程均已验证，未代替外部 Agent 重新配置或重连。

## 3. 实机逐项结果

每次均通过 `start`、`app(kind=open)` 取得受控虚拟屏探针任务，核对前台包、屏幕、任务和场景标记。用 `observe(full=true)` 的 compact 动态查找 ref。测试页按实际屏幕位置回报布局，驱动仅限测试包的受控场景。竖屏 1264×2780。选区逐边比对，JPEG 解码尺寸按原选区独立推算，误差均为 0 px。色标取中心 3×3 像素的 RGB 均值，与调色板按最小平方距离判定。页面报告的点击计数为 0。

| 组 | 证明窗口与结论 |
| --- | --- |
| A | 全屏没有 `crop`。400×200 的折叠按钮并入外伸 20 px 的标题，忽略超出 80 px 的装饰框，得到 420×200。`inspect` 前后范围一致。详细标题和保留子项的组各按自身框取图。`status(P)` 无图。 |
| B | 左上、上、右上、左、右、左下、下、右下依次为 0 至 7。每处比较部分离屏节点与对应可见矩形，四个色块位置和图片尺寸吻合。越界 1 px 拒绝。 |
| C | 竖屏、横屏分别验证三个全宽分区和重叠带色标。横屏再转 180°，宽高相同，旧 O 仍命中 `stale_screen`。当前会话 P 与新 O 的三组分区几何一致。 |
| D | 以同一个 O 为基准。横移 20 px 严格模式通过，按原框取图。21 px 严格模式拒绝，默认模式得到旧位置的实时像素。只改价格通过，改型号或订单号拒绝。严格拒绝对应 MCP `isError=true` 且无图。 |
| E | 同一稳定场景的直接 HTTP 与各 MCP 模式均交付 1 张 7,919 B 的严格节点 JPEG。SDK 字节与结构化元数据分离，两份选区一致。读后原 O 仍为 `ready`。 |
| F | 用直接 HTTP 的 `observe(wait_ms=3200)` 占位，核实持有者在 `wait`、局部图在 `queued`。排队期间转屏后拒绝旧屏，请求取消后终态为 `cancelled` 且无服务端错误，通过 MCP `end` 撤权后排队读取以 `admission / control_revoked` 结束。三种情况都无图。`end` 初返 `pending`，随后 `complete`。 |

下表按实际执行顺序排列。每列表示一次套件运行，E_http 和 F 的读图均走 HTTP，E_mcp 指该列选中的 MCP 模式。时间为主机整数毫秒，F 包含等待并回收占位请求的时间，不能当作 STOP 延迟。三次相应用例的 JPEG 字节数或无图原因均相同。

| 合成用例 | both（ms） | text（ms） | structured（ms） | JPEG（B）或无图原因 |
| --- | ---: | ---: | ---: | --- |
| `A_full` | 302 | 309 | 299 | 18999 |
| `A_card` | 323 | 292 | 254 | 7919 |
| `A_after_inspect` | 298 | 260 | 261 | 7919 |
| `A_detailed` | 281 | 249 | 297 | 2471 |
| `A_group` | 170 | 210 | 250 | 3662 |
| `B_node_0` | 186 | 191 | 193 | 855 |
| `B_rect_0` | 209 | 212 | 189 | 855 |
| `B_node_1` | 179 | 190 | 224 | 939 |
| `B_rect_1` | 279 | 235 | 174 | 939 |
| `B_node_2` | 221 | 239 | 226 | 855 |
| `B_rect_2` | 248 | 245 | 266 | 855 |
| `B_node_3` | 208 | 200 | 298 | 966 |
| `B_rect_3` | 244 | 215 | 210 | 966 |
| `B_node_4` | 197 | 295 | 219 | 966 |
| `B_rect_4` | 172 | 310 | 242 | 966 |
| `B_node_5` | 255 | 239 | 243 | 852 |
| `B_rect_5` | 249 | 261 | 263 | 852 |
| `B_node_6` | 237 | 268 | 261 | 936 |
| `B_rect_6` | 228 | 249 | 261 | 936 |
| `B_node_7` | 236 | 233 | 250 | 852 |
| `B_rect_7` | 229 | 262 | 239 | 852 |
| `B_outside` | 17 | 33 | 18 | 无图，`invalid_coordinates` |
| `D_static` | 203 | 217 | 283 | 7919 |
| `D_move20` | 269 | 279 | 202 | 7700 |
| `D_move21` | 29 | 30 | 35 | 无图，`target_changed` |
| `D_position` | 214 | 212 | 205 | 8161 |
| `D_price` | 285 | 290 | 268 | 7919 |
| `D_model` | 36 | 28 | 31 | 无图，`target_changed` |
| `D_order` | 37 | 28 | 31 | 无图，`target_changed` |
| `E_http` | 268 | 290 | 264 | 7919 |
| `E_mcp` | 274 | 282 | 316 | 7919 |
| `C_portrait_top` | 332 | 310 | 314 | 30225 |
| `C_portrait_middle` | 311 | 330 | 321 | 20146 |
| `C_portrait_bottom` | 313 | 333 | 316 | 20056 |
| `C_landscape_top` | 285 | 293 | 238 | 8687 |
| `C_landscape_middle` | 269 | 222 | 248 | 8779 |
| `C_landscape_bottom` | 261 | 206 | 272 | 5774 |
| `C_stale` | 13 | 31 | 15 | 无图，`stale_screen` |
| `C_live_p_top` | 296 | 213 | 219 | 8696 |
| `C_live_p_middle` | 264 | 266 | 255 | 8769 |
| `C_live_p_bottom` | 274 | 288 | 281 | 5774 |
| `C_fresh_o_top` | 308 | 260 | 277 | 8696 |
| `C_fresh_o_middle` | 252 | 240 | 251 | 8769 |
| `C_fresh_o_bottom` | 281 | 275 | 297 | 5774 |
| `F_rotate` | 3266 | 3264 | 3259 | 无图，`stale_screen` |
| `F_cancel` | 3258 | 3257 | 3241 | 无图，`cancelled` |
| `F_stop` | 94 | 93 | 103 | 无图，`control_revoked` |

### 3.1 稳定场景采样

仅 `both`，同一设备、竖屏、页面、O 和 HTTP MCP 入口。每类预热 1 次后轮换起始次序，交替各取 20 次。计时从主机 `s.call` 开始到该调用返回，涵盖传输、手机处理和探针响应校验。每组排序后取第 10、第 19 项。旋转、排队、预期失败与上表功能检查均未并入。

| 方式 | 成功/样本 | p50 ms | p95 ms | JPEG p50 B | JPEG p95 B |
| --- | ---: | ---: | ---: | ---: | ---: |
| 全屏 | 20/20 | 269.125 | 355.416 | 18,999 | 18,999 |
| 普通节点 | 20/20 | 242.781 | 303.798 | 7,919 | 7,919 |
| 严格节点 | 20/20 | 281.795 | 318.942 | 7,919 | 7,919 |
| 同框自由矩形 | 20/20 | 252.300 | 303.551 | 7,919 | 7,919 |
| `middle` | 20/20 | 314.913 | 337.891 | 20,146 | 20,146 |

普通节点减去同框矩形，p50 为 −9.519 ms，p95 为 +0.247 ms。开启严格重验相对普通节点增加 39.014 ms 和 15.144 ms。该卡片的 JPEG 比全屏小 58.32%，中间分区的 JPEG 则更大。这里只比较本机这一页的分位数，不据此承诺其他页面的时延或字节收益。

### 3.2 控制 App 的用户 STOP

三次套件结束后，另起一次受控虚拟屏会话，经 HTTP `start`、`app(kind=open)`、`observe(full=true)` 核对探针包、任务、场景标记、零点击计数和 1264×2780 竖屏。以 `observe(wait_ms=10000,full=true)` 占位，使用原 O 请求 `snap(region="middle")`。分别查 `status(P)` 确认操作仍在运行，阶段为 `wait` 与 `queued`。

主屏的控制 App 用于触发用户停止。`uiautomator dump` 未取得可用结果，首次检查窗口焦点也为空。使用 `adb -s $serial shell am start --display 0 -n com.mobileuse.vnext/.MainActivity` 让控制页重新获得焦点。核对 `dumpsys window`、前台 Activity、未锁屏状态和内存中底部 STOP 按钮的颜色、文字位置，确定目标后以 `adb -s $serial shell input -d 0 tap <x> <y>` 单击按钮中心。参数占位表示当次确认的位置，没有复用固定坐标。没有保存屏幕图像。

- 两个 HTTP 请求均返回 `409 control_revoked`，无图、无新观察。按各自 P 查询，均为 `finished`，对应阶段为 `wait`、`admission`。
- 按启动 P 核对 `session.reason=user_stop`。会话结束，`cleanup.state=complete`，`execution`、`tasks`、`recents`、`display` 均确认完成，`can_start=true`。设备侧未见活动探针 Activity 或可见的探针最近任务。系统历史隐藏记录不作为活动任务处理。
- 两条原有转发在操作前已归属本机，复核后保留。此次生成的私有配置均已删除。未提交原图、树、原始日志、设备序列号或密钥。

## 4. 未执行范围

- 未进行独立文档或实现审查，按用户明确要求由主代理自查。未替用户变更外部 Agent 的配置或重连。
- 实机只覆盖 OnePlus 受控虚拟屏探针场景。主屏仅操作控制 App 的 STOP。未在 Redmi、个人应用或其他模式扩展业务测试。
- 匹配器内部没有逐指令暂停注入。匹配预算、共用取消判定及各阶段中断由主机测试覆盖。历史 O 淘汰、精确 1 ns 边界及坏源图由夹具控制，未在手机制造故障。
- Windows 环境缺少 GCC，未运行 Go `-race`。未运行无关的 Android 控制页回归或 Agent E2E 基准。正式 APK 与独立合成测试 App 均实际构建并安装。
