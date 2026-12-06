# 提案：新增只读连续画面观察工具 `watch` 并升级底层抓帧为 Raw RGBA 路径

状态：已实现（实现提交 `54c826131556e38a5a05bb4431e4c9ec3487fb1c`，实机启动修复 `8e8c5ca35bd9cd5656186e76e9889fbb425e63e0`，2026-12-06）。
实现与验证记录：[Watch 与 Raw 抓帧验证记录](../../verification/watch-and-raw-capture.md)。
基线提交：`e110fb4dd4311487745030f1ab3d4905faf47fee`（分支 `master`，`2026-12-06`）。
适用范围：新增只读连续画面采样工具 `watch`（HTTP `/api/watch`、Go 客户端、MCP 第 14 个工具与控制端工作展示）；同步升级全链路底层截图抓取与缩放算法（覆盖 `watch`、`snap`、`observe(image=true)`、`wait_for(image=true)`、`act(image=true)`）。
影响范围：`release/versions.json`、`internal/protocol/`、`internal/imaging/`、`internal/android/`、`internal/engine/`、`internal/httpapi/`、`internal/client/`、`internal/mcp/`、`cmd/device-service/`、`scripts/mcp-probe/`、`android-control/`（`ShizukuUserService.java`、`ShizukuPrimitive.java`、`AppShizukuBridge.java`、`UiSnapshotCodec.java`、`ControlState.java`、`ControlCopy.java` 及测试）、`docs/`。
契约（`/api/*` 字段与 `contract_version`）：改变（新增 `POST /api/watch`、新增 `Result.watch` 对象与 MCP 第 14 个工具 `watch`；`contract_version` 由 `43` 升至 `44`，发行号由 `0.54.0` 升至 `0.55.0`，`android_version_code` 由 `56` 升至 `57`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，
须按当时的 `HEAD` 重新核对（重点：`internal/engine/snap.go`、`internal/engine/capture.go`、`internal/imaging/imaging.go`、`internal/android/device.go`、`internal/protocol/requests.go`、`internal/protocol/responses.go`、`internal/mcp/schema.go`、`internal/mcp/server.go`、`internal/mcp/result_text.go`、`android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java`、`ShizukuPrimitive.java`、`AppShizukuBridge.java`）。

---

## 0. 摘要

当前 Agent 需要观察手机上的动态画面（如播放中的短视频、加载动效、画面演进）时，只能连续调用单帧 `snap`；由于每次 `snap` 都经历全分辨率 PNG 压缩、Go 侧 PNG 解码与接口式逐像素重采样，实测单次调用约 1–1.5s，且在多轮调用间还叠加模型往返，难以稳定采样一段连续画面。本提案采取两条耦合但边界清晰的改动：（1）将底层截图从 `screencap -p`（PNG）升级为无压缩 `screencap` Raw RGBA，并用直接字节切片重采样替换接口版 `boxResample`，使 `snap`/`observe(image=true)`/`wait_for(image=true)`/`act(image=true)` 与新工具同时提速；（2）新增只读工具 `watch(reference, fps, frames)`，在单次调用内按绝对节拍连续采集 `2–12` 帧（`fps ∈ {0.5, 1, 2}`），即时缩入格内并拼为单张最大长边 `2048px`、带像素编号角标的分镜 JPEG 返回，兼顾电脑端与手机端 MCP 宿主兼容性。本提案不引入 CLI/SDK、不引入通用 `batch` 宏、不录制 MP4/音频，也不为 `app` 新增 `image` 请求字段。

## 1. 问题

### 1.1 现象与代价

1. **连续观察动态画面延迟大、帧率低**：用户尝试让 Agent 点击播放视频后连发 `snap`，单帧返回体感约 `1.5s`（有效采样率 `< 0.7 fps`），难以看清几秒内的画面变化与字幕演进。
2. **单图抓帧与缩放存在大量可消除开销**：2026-12-06 在真机 `PKR110`（Android 16，`1264×2780`）上运行本机基准（`.state/bench_capture/results.json`），拆解结果如下：
   - 现行 `screencap -p -d <sfid>`（Android 侧 CPU PNG 压缩）：均耗时 **`412.5 ms`**（p50 `427.7 ms`，max `536.4 ms`，产出 `583 KiB` PNG）；
   - Go 侧 `png.Decode`：均耗时 **`72.0 ms`**；
   - Go 侧 `boxResample`（逐像素调 `src.At(sx, sy).RGBA()`）：均耗时 **`91.2 ms`**；
   - Go 侧 `jpeg.Encode`（1024px）：均耗时 `11.8 ms`；
   - 机内端到端合计 **`587.5 ms`**（max `701.9 ms`），再叠加 `ProbeDisplay` 前后两次 `dumpsys`（每次 ~25ms）、Shizuku Pipe + `AppShizukuBridge` + HTTP/MCP 与客户端调度，构成 ~1–1.5s 的单次延迟。
3. **对比优化路径实测数据**：同机同条件下执行无 `-p` 的 `screencap -d <sfid>`（输出 16 字节头 + `13.4 MiB` `RGBA_8888`）+ 直接 `[]byte` `boxResampleRGBA`：
   - `screencap` raw 均耗时 **`151.7 ms`**（p50 `140.7 ms`，快 2.7×）；
   - `png.Decode` 降至 **`0 ms`**；
   - `boxResampleRGBA` 均耗时 **`9.8 ms`**（p50 **`5.7 ms`**，快 9–16×）；
   - 机内端到端单帧（1024px）降至 **`169.3 ms`**（快 3.5×）；
   - 背靠背 8 帧连拍单帧均耗时 `142.8 ms`（物理极限 **`6.37 fps`**）；
   - 2 fps（500 ms 节拍）连续 6 帧抓帧并实时缩入格内，单帧处理仅 **`190.1 ms`**（max `212.2 ms`），节拍偏移为 `0.05 / 500.14 / 1000.65 / 1501.09 / 2000.74 / 2501.09 ms`（抖动 ~1 ms）；
   - 2048px 长边分镜拼图：6 帧（`3×2`，单格 `464×1022`）拼+编 `68.8 ms`、`379 KiB`（Base64 `506 KiB`）；8 帧（`4×2`，单格 `464×1022`）拼+编 `91.5 ms`、`506 KiB`（Base64 `674 KiB`）。

### 1.2 证据链

- **通路 1：Android 侧截图抓取与桥接传输**
  - `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java:61,178-186,515-527`：`SCREENSHOT_LIMIT = 24 << 20`（24 MiB）；`parseScreenshot` 硬编码执行 `/system/bin/screencap -p -d <sfid>`，将输出经 `StreamDrain` 流式写入 `ParcelFileDescriptor`。
  - `android-control/app/src/main/java/com/mobileuse/vnext/ShizukuPrimitive.java:40-41,100-101,526-608`：`MAX_SCREENSHOT = 24 << 20`，`CHUNK = 64 * 1024`；`StreamReader` 当前用默认初始容量的 `ByteArrayOutputStream` 收集，结束后 `buffer.toByteArray()` 再做一次全量拷贝；传输 `13.4 MiB` raw 帧时会产生不必要的 Java 堆扩容与双份拷贝。
  - `android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java:436-477`：`writeReply` 已采用原生二进制帧直接向 `LocalSocket` 写 `stdout` 字节流（无 JSON/Base64 膨胀）。
- **通路 2：Go 侧图片校验、缩放编码与引擎调用**
  - `internal/android/device.go:285-327`、`internal/android/shizuku.go:1270-1278`：`maxScreenshotBytes = 24 << 20`；`finishScreenshot` 当前仅接受 `\x89PNG\r\n\x1a\n` 魔数，拒绝非 PNG 字节；`captureShizukuImage` 当前固定下发 `d.screenshotTimeout()`（`max(10s, d.timeout)`）而不收敛到调用方 `ctx` 剩余期限，而 `AppShizukuBridge.java:91-92,223-232` 为单工作线程+深度 1 队列（满队抛 `call_queue_full` 断链）。
  - `internal/imaging/imaging.go:34-40,57-125,175-223`：当前仅调用 `png.DecodeConfig`/`png.Decode`，默认 `defaultMaxLongSide = 1024`、`defaultQuality = 80`、`defaultMaxBytes = 512 * 1024`、`maxSourcePixels = 16_000_000`；`boxResample` 内层循环调用 `src.At(sx, sy).RGBA()`。
  - `internal/engine/capture.go:1234-1308`：`readImageForAcquisitionOnDisplay` 在每次抓图后都再执行一次 `verifyImageTarget`（`ProbeDisplay`）；所有带图采集（`observe(image=true)`、`wait_for(image=true)`、`act(image=true)`、`snap`）共用 `readImage` + `encodeImageForDisplay`。核查 `internal/protocol/requests.go:50-78,272-277`：`app` 当前无 `image` 请求字段。
  - `internal/engine/snap.go:28-287`、`operations.go:234-240`、`retirement.go:186-190,668-674`、`control_activity.go:441,517`：定义了只读图像工具 `WorkSnap` 的原子准入、独立提交门禁、无 `recovery`、冻结不交付图片与控制端展示。
- **通路 3：HTTP 交付限流、MCP 工具目录与控制端文案**
  - `internal/httpapi/delivery.go:15-25`：`deliveryMaxActive = 2`、`deliveryMaxBytes = 4 << 20`、`deliveryReserveImage = 1 << 20`。
  - `internal/httpapi/server.go:58-83`：注册 13 个 `/api/*` 路由，同步 `WriteTimeout = 90s`。
  - `internal/mcp/schema.go:9-23,55-134`、`internal/mcp/server.go:174-202,236-256`、`internal/mcp/result_projection.go:5-38`：`toolCatalog` 固定 13 个工具；`snap` 标记 `readOnlyHint=true` 且取消时不发 `end`、不交付图片；单条 `CallToolResult` 输出一个 `ImageContent`。
  - `android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotCodec.java:743-754`、`ControlState.java:299-322,396`、`ControlCopy.java:274-289`：对已知 `work.kind` 白名单映射中文状态文案。

### 1.3 为什么直觉会出错

1. **新增 CLI、SDK 或通用 `batch` 不能解决看视频卡顿**：底层单帧抓图本身受 `screencap -p` 与 PNG 编解码制约；从客户端或 `batch` 循环调 `snap` 仍被锁在低帧率，且手机 App（弹窗/广告/频繁跳转）不适合盲目长批处理，通用 `batch` 还会复杂化 `O/P` 单步重验语义。
2. **返回 MP4 视频或单条 MCP 多张 `ImageContent` 兼容性差**：主流电脑端 Coding Agent 与手机端 MCP 宿主（如 RikkaHub）普遍不支持在 MCP 工具返回里直接消费 MP4；不同宿主对单条结果返回多张 `ImageContent` 也存在截断、只取首图或总载荷超限的风险。拼成单张标准 JPEG 分镜图可实现跨宿主 100% 兼容且 Token 可控。
3. **长边拉到 `4096px` 收益低于代价**：Claude（~1568px）与 GPT（2048px）等模型会对超大图强制下采样，而 4096px 拼图在手机端瞬时画布内存大、编码耗时长（279–413 ms）且 Base64 易达 1.8–3+ MB；实测 `2048px` 下 6–8 帧单格已达 `464×1022`（与当前单帧 `snap` 接近），体积与耗时均处于甜蜜点。
4. **不能把 12 张 raw 帧全部留在内存再拼图**：12 × 13.4 MiB ≈ 160 MiB 会造成显著内存峰值；必须每采一帧立即按目标格尺寸降采样并释放原始 13.4 MiB 缓冲。

## 2. 目标与非目标

**目标**：
1. 底层截图抓取切换为无压缩 `screencap -d <sfid>`（Raw `RGBA_8888` / `RGBX_8888`），同时在 Go 侧保留 PNG 解码兼容；缩放算法改用直接 RGBA 切片实现，使 `snap`、`observe(image=true)`、`wait_for(image=true)`、`act(image=true)` 与 `watch` 全部受益。
2. 优化 Java 侧 `ShizukuPrimitive` 截图缓冲路径，消除 `13.4 MiB` raw 帧的 `toByteArray()` 二次拷贝。
3. 新增只读工具 `watch(reference, fps, frames)`（HTTP `/api/watch`、Go `client.Watch`、MCP 第 14 个工具），支持 `fps ∈ {0.5, 1, 2}`（默认 `1`）与 `frames ∈ [2, 12]`（默认 `6`），按绝对节拍采集，单次返回带像素序号角标、最大长边 `2048px` 的单张分镜 JPEG 与如实记录实际相对时间戳的 `WatchResult`。
4. 严格保持既有硬约束：`watch` 不读树、不消费 `O`、不发布 `O`、不续租、不改 `revision`；STOP、会话撤销、客户端取消可立即打断采样循环并丢弃未提交图片；MCP 取消 `watch` 不发 `end`、不交付图片。
5. 同步更新控制 App 工作状态文案、正式文档、`release/versions.json`（`contract_version=44`、`release_version=0.55.0`、`android_version_code=57`）及完成发布交付三件套。

**非目标**：
1. 不新增 CLI、Python/TS SDK 或通用 `batch` 宏工具。
2. 不录制 MP4/WebM 视频，不采集设备或 App 音频。
3. 不改变虚拟屏 `VirtualDisplayHost` / `ImageReader` 实时预览路径，不在 App 控制通道新增另一套截图来源。
4. 不为 `app` 工具新增 `image` 请求参数；不更改 `snap`、`observe`、`wait_for`、`act` 的请求字段。
5. 不对 `watch` 做静止帧自动删除/跳帧（默认按节拍如实保留全部采集帧，避免看视频停顿或字幕停留时丢失时间感）。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 什么都不做 | 维持现状，继续靠连发 `snap` 观察动态画面 | 零改动 | 单帧 ~1–1.5s 且叠加模型往返，无法稳定按帧率看连续视频 |
| R2 仅新增 `watch`（继续用 `screencap -p` PNG） | 只新增上层工具，不改底层抓帧与缩放 | 改动集中在 Go 层，不改 `ShizukuUserService` 抓帧命令 | 单帧机内耗时 ~587ms + 桥接，无法稳定支撑 `2 fps`（500ms 节拍），且日常 `snap`/带图观察无提速 |
| R3 虚拟屏专属 `ImageReader` 抓帧 + `watch` | 在 Java `VirtualDisplayHost` 暴露取帧接口，经控制通道传图 | 跨 Java/Go 新增第二套图像传输与安全校验通道，改动面大 | 不覆盖主屏共享模式，导致虚/实屏两条截然不同的图像管线与维护双轨 |
| **R4（选定）通用 `screencap` Raw RGBA 提速 + 新增只读 `watch` 分镜拼图** | `ShizukuUserService` 去掉 `-p` 改 Raw 抓帧并消掉 Java 二次拷贝；Go `imaging` 支持 Raw/PNG 双解码 + 直接切片缩放 + 2048px 拼图；新增只读工具 `watch` | 同步触及 Android 桥接、Go 全链路与 `contract_version` 升级（43→44） | 极高分辨率屏幕（>629 万像素，单帧 Raw >24 MiB）会触发 `output_too_big`；高纹理 12 帧分镜偶发逼近 JPEG 字节预算 |

**选择理由**：实测证明 R4 在 `1264×2780` 真机上即可达到 `6.37 fps` 物理上限与 `2 fps` 毫秒级稳帧，同时**虚拟屏与主屏共享共用一条采集链路**，并让现有全部单图路径一并受益；R3 仅在未来确实需要 `>= 5 fps` 高帧率虚拟屏采样且主屏可降级时才考虑触发。

## 4. 判据

### 4.1 Raw 抓帧格式判定（`internal/android` 与 `internal/imaging` 共用）
- **Raw `screencap` 合法判据**（满足全部条件）：
  1. 总字节数 `<= 24 MiB`（`maxScreenshotBytes`），且至少 12 字节；超过 `maxScreenshotBytes` 在 `android` 层返回 `CodeOutputTooBig`、在 `imaging` 层返回 `ErrTooLarge`；
  2. 小端读取 `width = uint32(raw[0:4])`、`height = uint32(raw[4:8])`、`format = uint32(raw[8:12])`；
  3. `width > 0 && height > 0`，`int64(width)*int64(height) <= maxSourcePixels`（`16_000_000`；超出像素上限在 `imaging` 层仍返回 `ErrTooLarge`，维持既有 `TestEncodeRejectsOversizedSources` 语义）；
  4. `format == 1`（`RGBA_8888`）或 `format == 2`（`RGBX_8888`，重采样/构造 RGBA 时第 4 字节强制置 `0xff`，不依赖脏 X 字节），其他未知像素格式一律拒绝（防错色）；
  5. `len(raw) == 16 + width*height*4`（Android 8+ 含 `colorspace` 头）或 `len(raw) == 12 + width*height*4`（旧 12 字节头）；
  6. 在 `imaging` 编码前仍严格校验 `width == display.Width && height == display.Height`（与既有 PNG 几何门禁完全一致，未放松）。
- **PNG 兼容判据**：若字节以 `\x89PNG\r\n\x1a\n` 开头且 `<= 24 MiB`，继续走既有 PNG 解码与几何校验（保障既有单测夹具与兼容性）。仅在未超限但魔数/头长度/格式非法时，在 `android` 层返回 `CodeAvailability`、在 `imaging` 层返回 `ErrInvalidSource`。

### 4.2 `watch` 入参判定（严格 JSON）
- `reference`：必填，非空字符串，长度 `1–64`，首字符 `O` 或 `P`（同 `snap`）。
- `fps`：可选 JSON 数值，省略默认 `1`；显式传 `null`、字符串、布尔、非有限数或不在闭合集合 `{0.5, 1, 2}` 内一律返回 `422 invalid_request`（对应节拍间隔：`2000ms` / `1000ms` / `500ms`）。Go 侧 `WatchRequest` 仿照 `KeepaliveRequest`/`WaitForRequest` 携带 `HasFPS bool` 与 `HasFrames bool`，`Encode()` 仅在存在位为真时写入对应成员并在显式非法值时拒绝编码。
- `frames`：可选 JSON 整数，省略默认 `6`；显式传 `null`、小数或超出 `[2, 12]` 一律返回 `422 invalid_request`。
- 未知键、重复键、大小写变体、尾随 JSON 值一律 `422 invalid_request`。
- 总计划跨度 `plannedSpan = (frames - 1) * interval` 自动落入 `[0.5s, 22.0s]`，不存在非法跨字段时长组合。

### 4.3 `watch` 成功、降级与失败判据
- **成功提交条件**：
  1. 采样开始前 `ProbeDisplay` 解析目标 `sfid` 成功；
  2. 采样窗口内实际成功采集并校验几何通过的帧数 `captured_frames >= 2`（即使个别节拍因瞬态超期被跳过或单帧读失败）；
  3. 采样结束后执行一次 `verifyImageTarget(work.Ctx, target, sfid)`，确认整个窗口期间目标显示 `sfid` 未变化；
  4. 拼图 JPEG 编码成功且 `<= WatchMaxBytes`（`2 MiB`）；
  5. 在短状态锁 `e.mu` 内重验会话活跃、display ID/generation/宽高/旋转未变、无 STOP/取消/工作超时，且**最后一帧**的 `CapturedAt` 满足 `now.Sub(lastCapturedAt) <= CaptureMaxAge`（`15s`）。
- **失败条件**：
  - 采集窗口内若发生显示尺寸/旋转不匹配 → 立即中止并返回 `409 stale_screen`；
  - 若 `work.Ctx` 取消/超时或会话撤销 → 按固定优先级（`revoked` > `cancelled` > `work_deadline`）终止，绝不返回部分图片；
  - 单帧 `CaptureImage` 若因 `frameCtx` 超时或桥接超时失败 → 立即中止循环并返回 `503 image_capture_failed`（不继续向 `AppShizukuBridge` 单线程+队列深度 1 连续灌入后续帧，避免触发 `call_queue_full` 导致 Shizuku 断链换代）；仅当帧采集快速返回非超时读取/解码错误时记 `dropped_frames++` 并推进至下一拍；
  - 窗口结束时 `captured_frames < 2` → 返回 `503 image_capture_failed`（不把 0 或 1 帧伪装成多帧观察）；
  - 结束时 `verifyImageTarget` 失败 → 丢弃全部帧并返回 `503 display_unavailable`；
  - 编码超限 → `503 image_too_large`；其他编码错误 → `503 image_encode_failed`。
- **时间戳与耗时零点定义**：
  - `frame_offsets_ms[i] = max(0, captured[i].capturedAt.Sub(t0).Milliseconds())`（以采样循环起始时刻 `t0` 为 `0ms` 基准；若 Beat #0 掉拍，Beat #1 如实体现实际偏移而非伪装成 `0ms`）；
  - `elapsed_ms = max(0, now.Sub(started).Milliseconds())`（以准入后进入 `runWatch` 起始时刻 `started` 至提交前 `now` 计，与 `WaitResult.ElapsedMS` 口径一致）。
- **不进判据的字段**：不做帧间像素差异去重，不读取 UI 树，不检验前台包名变化（用户看视频或切页演示时前台切换属于合法观察对象）。

### 4.4 分镜拼图网格判定
- 对实际采集的 `N` 帧（`2 <= N <= 12`）与单帧源尺寸 `(srcW, srcH)`，在所有满足 `cols >= 1, rows >= 1, cols*rows >= N, (rows-1)*cols < N, (cols-1)*rows < N` 的 `(cols, rows)` 中，选使等比缩放系数 `scale = min((maxLongSide - (cols-1)*gap)/(cols*srcW), (maxLongSide - (rows-1)*gap)/(rows*srcH))` 最大的网格（`gap = 4px`）；平手优先空位 `cols*rows - N` 更少者，再优先 `cols` 更大者（偏横向阅读流）。
- 当实际采集帧数 `K < req.Frames` 且已按 `req.Frames` 预缩至 `(actualCellW, actualCellH)` 时，按实际帧数 `K` 重算最优网格 `(cols, rows)` 与目标格尺寸 `(targetCellW, targetCellH)`：
  - 若 `targetCellW >= actualCellW && targetCellH >= actualCellH`：直接以 `(actualCellW, actualCellH)` 紧凑拼图（绝不放大、不留多余黑边）；
  - 若 `targetCellW < actualCellW || targetCellH < actualCellH`（例如重排后行数或列数变大导致单格上限收紧）：对已采格图再做一次等比下采样至 `(targetCellW, targetCellH)`，确保最终画布长边严格 `<= 2048px`。
- 帧按行优先（左到右、上到下）填入，每格左上角用纯 Go 5×7 像素位图（2× 放大）在深色底条上绘制高对比白色编号 `#1`..`#N`（零外部字体依赖）。

## 5. 算法

### 5.1 `watch` 服务端执行伪代码

```text
Watch(ctx, agent, p, req):
  1. admitWatch(ctx, agent, p, req)  [短锁 e.mu]
     - registerOperationLocked(p, agent, WorkWatch, false)（重复 P 直接回冻结摘要，不带图）
     - 校验 shuttingDown / reference!=op.ID / resolveObserveTargetLocked / liveSessionBeforeDeadlineLocked
       / deviceReady / appInstance / mode / ordinaryBarrier / work==nil / parentCtx.Err()
     - 计算 interval = 1000ms / fps (500/1000/2000ms)
     - plannedSpan = (frames - 1) * interval
     - workTimeout = plannedSpan + cfg.WatchWorkReserve (默认 15s，最大 22+15=37s < 90s)
     - workCtx, cancel := context.WithTimeout(e.bindWorkDeviceLocked(parentCtx, target.session), workTimeout)
     - 绑定 e.work (Kind=WorkWatch, Phase="admitted", Parent=parentCtx, Display=target.session.Display, Activity={Count:&frames})
  2. runWatch(work, op)  [锁外执行]
     - started = now
     - setOperationPhase(op, "capture"); setWorkPhase(work, "watch.capture")
     - ProbeDisplay(5s) -> sfid；失败则 finishWatchPhase("failed", 503 display_unavailable)
     - 预计算 req.Frames 对应的单格尺寸 (cellW, cellH)（立即降采样，峰值内存仅 1 张 Raw + N 格小图）
     - t0 = now; captured = []; dropped = 0
     - for k = 0; k < req.Frames; k++:
         targetAt = t0 + k * interval
         if wait := targetAt - now; wait > 0:
             select <-timer(wait) 或 <-work.Ctx.Done()（立即退出）
         if work.Ctx.Err() != nil: break
         // 防慢帧堆积导致后续节拍连环失真：若当前已越过下一拍，记掉拍并推进
         if k < req.Frames-1 && now >= t0 + (k+1)*interval:
             dropped++; continue
         frameCtx = withTimeout(work.Ctx, min(remaining(work.Deadline), 5s))
         // CaptureImage 底层同步收敛下发 Android TimeoutMS = min(screenshotTimeout, ctxRemaining)
         src, err = dev.CaptureImage(frameCtx, sfid)
         if work.Ctx.Err() != nil: break
         if err != nil:
             if frameCtx.Err() == context.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded):
                 return finishWatchPhase("failed", 503 image_capture_failed)
             dropped++; continue
         cellRGBA, err = watchEncoder.DecodeCell(src, work.Display, cellW, cellH)
         if errors.Is(err, ErrGeometry):
             return finishWatchPhase("failed", 409 stale_screen)
         if err != nil:
             dropped++; continue
         // 立即释放 src.Data（13.4 MiB），仅保留压缩后 cellRGBA
         captured.append({capturedAt: src.CapturedAt, cell: cellRGBA})
     - 检查 work.Ctx.Err() -> 若已撤权/取消/超时，走 finishWatchPhase 返回冻结结果
     - 若 len(captured) < 2 -> finishWatchPhase("failed", 503 image_capture_failed)
     - 采样末重验一次 verifyImageTarget(work.Ctx, target, sfid)；失败 -> finishWatchPhase("failed", 503 display_unavailable)
     - setOperationPhase(op, "image"); setWorkPhase(work, "watch.image")
     - 调用 watchEncoder.EncodeContactSheet 按 §4.4 规则重排（不放大、不超 2048px）、绘 #1..#K 角标并单次 JPEG 编码（WatchMaxLongSide=2048, WatchQuality=75, WatchMaxBytes=2MiB）
     - setOperationPhase(op, "commit"); setWorkPhase(work, "watch.commit")
     - commitWatch(work, op, sheet, watchSummary)  [短锁 e.mu]
         - 复用 snapUncommittedOutcomeLocked（按 revoked > cancelled > work_deadline 分类）
         - 重验 display ID / Generation / Width / Height / Rotation（变化 -> 409 stale_screen）
         - 校验 now.Sub(lastCapturedAt) <= cfg.CaptureMaxAge（超龄 -> 503 image_stale）
         - 构造 WatchResult（fps, requested_frames, captured_frames, dropped_frames, cols, rows, elapsed_ms, frame_offsets_ms）并存入 op.Watch（operationViewLocked 深拷贝返回，供重复 P / status(P) 复现摘要，不存 Image）
         - 构造 ImageMeta（CapturedAt=末帧时间, Width, Height, MediaType=image/jpeg, ReadOnly=true, Screen, Base64）
         - finishOperationLocked(op, "", "finished", nil)
         - 返回 Result{OperationID: op.ID, Watch: watchSummary, Image: &meta}
```

### 5.2 时间轴示意（`fps=2, frames=6`，`interval=500ms`）

```text
t=0ms        ProbeDisplay(1x) -> t0
t=0ms        Beat #0: CaptureImage(~150-220ms) -> Downscale -> 释放 Raw
t=500ms      Beat #1: CaptureImage -> Downscale -> 释放 Raw
t=1000ms     Beat #2: CaptureImage -> Downscale -> 释放 Raw
t=1500ms     Beat #3: CaptureImage -> Downscale -> 释放 Raw
t=2000ms     Beat #4: CaptureImage -> Downscale -> 释放 Raw
t=2500ms     Beat #5: CaptureImage -> Downscale -> 释放 Raw
t≈2720ms     verifyImageTarget(1x) -> 拼图+角标+JPEG(~70ms) -> commitWatch(<1ms) -> 返回
```

### 5.3 异常与终态保证（永远返回什么）
- **STOP / 会话结束 / App 变更 / 模式切换 / 租期到期**：取消 `work.Ctx`，循环在毫秒内跳出，不交付图片；返回 `409 stopped`（`phase=revoked`），不产生 `recovery`。
- **调用方 HTTP/MCP 取消**：Engine 侧冻结为 `phase=cancelled`（无图片）；MCP 适配器按 `snap` 同级只读图像规则**不发起 `end`**，返回取消诊断且不交付图片。
- **工作总期限耗尽**：冻结为 `phase=work_deadline`（`503 image_capture_failed`），绝不交付图片。
- **重复 `P` 或 `status(P)`**：回放 `operation_id`、`operation_state`、`phase`、`watch` 摘要（成功时）或 `error`（失败时），**永不携带 `image`**。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `release/versions.json` + 生成文件（`scripts/generate-version.ps1`） | `release_version: "0.55.0"`、`contract_version: 44`、`android_version_code: 57` |
| `android-control/.../shizuku/ShizukuUserService.java` | `parseScreenshot` 改为 `argv("/system/bin/screencap", "-d", arg)`（去 `-p`）；同步更新相关 Java 单元测试 |
| `android-control/.../ShizukuPrimitive.java`、`AppShizukuBridge.java` | 新增包私有无二次拷贝缓冲区（暴露 `buf` + `len`），`writeReply` 直接 `output.write(buf, 0, len)`，避免 13.4 MiB 截图 `toByteArray()` 双份堆拷贝；`StreamReader` 大上限时用较合理初始容量减少扩容次数 |
| `android-control/.../UiSnapshotCodec.java`、`ControlState.java`、`ControlCopy.java` 及测试 | `work.kind` 白名单与文案新增 `"watch"`（“正在连续观察画面”/“连续观察画面”）、`hasPhasePrefix(prefix, "watch")` 与 `ControlCopy.workDetailLine` 渲染 `"采样 " + work.count + " 帧"`（补 `ControlCopyTest.java`） |
| `internal/android/device.go`、`internal/android/shizuku.go`、`shizuku_test.go`、`transport_test.go` | `finishScreenshot` 同时接受合法 Raw `screencap`（16/12 字节头 + `RGBA_8888`/`RGBX_8888` + 精确字节长度）与 PNG 魔数；`captureShizukuImage` 将下发 Android 的 `TimeoutMS` 收敛为 `min(d.screenshotTimeout(), ctxRemaining)` 防止桥接积压；补 Raw/坏格式/超限/超时收敛单测 |
| `internal/imaging/imaging.go`、`internal/imaging/contact_sheet.go`（新）、测试 | 提取公共源图解码（支持 Raw RGBA/RGBX 与 PNG，`RGBX_8888` alpha 强制 `0xff`；超字节/超像素维持 `ErrTooLarge`）；用直接 `[]byte` 切片版 `boxResampleRGBA` 替换接口循环；新增 `DecodeCell` 与 `EncodeContactSheet`（网格选择、不放大/不超 2048px 重排、5×7 像素位图 `#1`..`#12` 角标、单次 JPEG 编码） |
| `internal/protocol/requests.go`、`encode.go`、`responses.go`、`decode_response.go` 及测试 | 新增 `WatchRequest`（`Reference string`、`FPS float64`、`HasFPS bool`、`Frames int`、`HasFrames bool`）、`DecodeWatch`、`WatchRequest.Encode`；新增 `WatchResult`（顺序固定：`FPS float64`、`RequestedFrames int`、`CapturedFrames int`、`DroppedFrames int`、`Cols int`、`Rows int`、`ElapsedMS int64`、`FrameOffsetsMS []int64`）并加入 `Result.Watch`（位于 `Wait` 与 `Notification` 之间）；`WatchResult.UnmarshalJSONFrom` 严格校验范围、格数覆盖与偏移数组长度 |
| `internal/engine/engine.go`、`watch.go`（新）、`snap.go`、`operations.go`、`retirement.go`、`control_activity.go`、`capture.go` 及测试 | 新增 `WorkWatch = "watch"`、配置 `WatchMaxLongSide`/`WatchQuality`/`WatchMaxBytes`/`WatchWorkReserve`、独立 `WatchEncoder` 接口与 `WithWatchEncoder`（不破坏既有 `ImageEncoder` 测试替身）；实现 `Engine.Watch`（`work.Parent = parentCtx`、`setWorkPhase("watch.*")`）；在 `engine.go` 的 `operationState`/`operationViewLocked` 深拷贝 `op.Watch`；在 `operations.go`、`retirement.go`、`control_activity.go` 将 `WorkWatch` 与 `WorkSnap` 按同一只读图像工具类纳入终态/冻结/控制活动映射 |
| `cmd/device-service/main.go` | 将 `imaging` 拼图编码器经 `WithWatchEncoder` 接入 `engine` |
| `internal/httpapi/server.go`、`delivery.go`、`admission_test.go` 及测试 | 注册 `POST /api/watch`（请求体上限 `8 KiB`）；新增 `deliveryReserveWatch = 3 << 20`（在 `deliveryMaxBytes = 4 << 20` 内）；`admission_test.go` 纳入 `/api/watch` 严格 JSON 变异矩阵 |
| `internal/client/client.go` 及测试 | 新增 `Client.Watch(ctx, req, opts...)`（预分配 `P`、严格编码、解码顶层 `Image` 与 `Watch`）；成功响应严格校验组合载体（`Watch` 要求 `result.Watch != nil && result.Image != nil`，`Snap` 要求 `result.Watch == nil && result.Image != nil`） |
| `internal/mcp/schema.go`、`server.go`、`catalog.go`、`result_text.go` 及 `catalog_test.go`/`snap_test.go`/`server_test.go`/`result_manifest_test.go`/`schema_slimming_test.go`/`watch_test.go`（新） | 注册第 14 个工具 `watch`（`readOnlyHint=true`、非 `end` 取消语义）；`server.go` 新增 `isError` 的 `case "watch"`（校验 `result.Watch != nil && result.Image != nil && len(e.image.Data) > 0`），取消路径同时清理 `base.Watch = nil`/`base.Image = nil`/`base.Observation = nil` 并使用专用取消文案；`result_text.go` 新增 `watch` 行（`watch fps=<fps> frames=<c>/<r> dropped=<d> grid=<cols>x<rows> elapsed=<ms>ms offsets=<o0>,...ms`）并同步 `v4ResultFields`/`resultFields`（diagnostic v1 透出非图像摘要字段）；同步更新 `rmfCompositeInventory["WatchResult"]`、`rmfResultFixtures()`、`callerGuide`、`snap_test.go`（`TestReadOnlyToolAnnotations`）、`server_test.go`（`TestToolCatalog`）与指纹测试 |
| `scripts/mcp-probe/`（`checks.go`、`catalog.go`、`catalog_test.go`） | 更新 `checks.go` 硬编码 `toolNames`（13→14）与 `checkSchemas`（校验 `watch` 字段与 `readOnlyHint=true`），更新 `catalog_test.go`（13→14） |
| `docs/`（`interface.md`、`mcp.md`、`client.md`、`integration.md`、`architecture.md`、`control-protocol.md`、`quickstart.md`、`release.md`、`runbook.md`、`README.md`） | 同步 14 工具、`watch` 契约、契约版本 `44`、发行号 `0.55.0` 与 Raw 图像抓取说明（实现阶段经独立文档审计） |

### 6.2 配置与取值

| 配置项 | 默认值 | 依据 | 校验与修改边界 |
| --- | --- | --- | --- |
| `WatchFPS` 集合 | `{0.5, 1, 2}`，默认 `1` | 真机 Raw 抓帧+缩放 ~190ms（加桥接约 220–260ms），`2 fps`（500ms）留足 ~2× 余量 | 协议层闭合枚举，调用方选择 |
| `WatchFrames` 范围 | `[2, 12]`，默认 `6` | 覆盖 0.5s–22s 观察窗；12 格在 2048px 下单格仍有 `340×748` 可辨识度 | 协议层闭区间整数，调用方选择 |
| `WatchMaxLongSide` | `2048` | 实测 6–8 帧每格 `464×1022`（接近单帧 `snap`），且处于 Claude/GPT 缩图甜蜜点 | 服务端 `engine.Config` 常量，非请求字段 |
| `WatchQuality` | `75` | 兼顾分镜清晰度与高纹理视频帧体积控制（比 Q=80 省 ~15–20% 字节） | 服务端 `engine.Config` |
| `WatchMaxBytes` | `2 << 20`（2 MiB） | 覆盖高纹理 12 帧 2048px JPEG；Base64 约 2.67 MiB，配合 `deliveryReserveWatch = 3 MiB` 落在 `deliveryMaxBytes = 4 MiB` 与客户端 `8 MiB` 响应上限内 | 服务端 `engine.Config` |
| `WatchWorkReserve` | `15s` | 覆盖前后 `ProbeDisplay`、尾帧采集与拼图编码，最大总工作期限 `22s + 15s = 37s`，远低于 90s HTTP `WriteTimeout` 与客户端默认超时 | 服务端 `engine.Config` |

### 6.3 日志与可观测性

- 严格遵守日志白名单（硬约束 10）：不记录像素、Base64、帧内容或异常原文。
- `eventlog` 复用现有操作/工作事件并记录白名单数值：`tool="watch"`、`fps`、`requested_frames`、`captured_frames`、`dropped_frames`、`elapsed_ms`、`width`、`height`、`bytes`、`phase`、`code`。
- MCP 侧 `mcp.tool` 日志自动记录 `tool="watch"`、`duration_ms`、`is_error`、`code`、`result_mode`。
- 诊断窗口 `diagnose` 复用既有工作耗时统计；单帧实际耗时与掉帧数只在 `WatchResult` 与白名单事件日志中表达。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 1. 唯一权威 | 维持：`watch` 的准入、工作位占有、取消与提交全部由 `internal/engine` 独占 |
| 2. STOP 不等待 | 维持：节拍等待使用 `select` 监听 `work.Ctx.Done()`，STOP 立即中断循环并冻结为 `revoked`，绝不等待后续帧 |
| 3. 单向消费 | 维持：`watch` 不认领、不消费、不发布 `O`；预分配 `P` 仍唯一且不重复派发 |
| 4. 提交条件化 | 维持：`commitWatch` 在短锁下重验会话、显示代次/几何、STOP 与末帧时效；迟到拼图丢弃 |
| 5. 状态锁短小 | 维持：抓帧、降采样、拼图与 JPEG 编码全在锁外执行；独占单一设备工作位，冲突立即 `device_busy` |
| 6. 严格接入 | 维持：`/api/watch` 经 `decodeStrict` 拒绝未知键、重复键、显式 `null` 与非法类型/范围 |
| 8. 事实分层 | 维持：`watch` 无动作 `outcome`，独立表达 `WatchResult`（如实汇报 `captured_frames`/`dropped_frames`/`frame_offsets_ms`）与 `ImageMeta` |
| 10. 日志白名单 | 维持：仅记录受控 ID、数值与枚举 |
| 13. 单一版本源 | 维持：仅改 `release/versions.json` 并运行 `scripts/generate-version.ps1`，全产物走清单核验 |

### 6.5 契约与文档影响

- **契约变化**：共同契约版本 `43` → `44`；工具数 `13` → `14`（新增 `watch`）；新增 `POST /api/watch`、`WatchRequest`、`Result.watch`、`result v4` 的 `watch` 渲染行；工具目录指纹更新。
- **需同步修订的 `docs/`**：`docs/interface.md`、`docs/mcp.md`、`docs/client.md`、`docs/integration.md`、`docs/architecture.md`、`docs/control-protocol.md`、`docs/quickstart.md`、`docs/release.md`、`docs/runbook.md`、`README.md`（凡提及“13 个工具”、契约版本 `43` 或发行号 `0.54.0` 处均需逐一核对）。实施提交前须经独立只读文档审计 subagent 审阅并取得 clean 结论（AGENTS.md 第 15 条）。

## 7. 预期效果与能力边界

### 7.1 能治什么

1. **连续观察动态画面**：Agent 单次调用 `watch` 即可按 `0.5 / 1 / 2 fps` 采集 `2–12` 帧（覆盖 `0.5s–22s`），拿到单张带 `#1..#N` 序号与精确相对时间戳的 `2048px` 分镜图，无需多轮思考往返即可理解短视频、动画、加载过程与画面变化。
2. **全链路截图明显提速**：`snap`、`observe(image=true)`、`wait_for(image=true)`、`act(image=true)` 全部切换至 Raw RGBA + 直接切片缩放，实测机内处理从 ~588 ms 降至 ~169 ms（端到端单帧预计显著低于原 1.5s）。
3. **跨宿主稳定兼容**：输出仍为单张标准 `image/jpeg`，电脑端 Coding Agent 与手机端 RikkaHub 均可直接展示与推理，Token 占用恒定为单图级。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| DRM / `FLAG_SECURE` 受保护视频黑屏 | Android SurfaceFlinger 硬件安全层策略禁止 `screencap` 读取受保护表面，Raw 路径同样受此限制 |
| 无字幕纯口播视频的语音内容 | `watch` 仅采集屏幕视觉帧，不采集音频、不做 ASR |
| 超过 `2 fps` 的高速瞬态动画（如 60fps 逐帧卡顿分析） | 通用 `screencap` 经 Shizuku 管道受 ~150–250ms 单帧物理耗时限制，本方案上限锁定 `2 fps` |
| 单屏超过 `6,291,452` 像素的超高分设备（Raw > 24 MiB） | 受 `24 MiB` `maxScreenshotBytes` 安全上限约束，超限会返回溢出错误 |
| 12 帧分镜里的极小弹幕/细字 | 12 帧塞进 2048px 时单格约 `340×748`，不如单张高清 `snap` 锐利；需要细看单帧时应暂停后用 `snap` |
| `watch` 运行期间的并发操作 | `watch` 占用设备唯一普通工作位，采样期间其他普通工具会立即返回 `device_busy` |
| 跨多步的连续 UI 动作（如看小说连滑多次） | 属短链批处理范畴，不在本次 `watch` 范围内 |

### 7.3 成本

- **内存**：Go 端 `watch` 峰值约 1 张 Raw（~13.4 MiB）+ 最多 12 张已降采样格图（合计 ~10–16 MiB）+ 拼图画布（<= 16 MiB）与 JPEG 输出（<= 2 MiB）；Java 端消除二次拷贝后单帧峰值降为 1 份缓冲区（~14–16 MiB）。
- **CPU / 功耗**：单帧去掉 Android CPU PNG 压缩与 Go PNG 解码，CPU 消耗反而显著低于现行 `snap`；一次 6–12 帧 `watch` 额外增加约 70–130 ms 拼图与 JPEG 编码。
- **带宽 / Token**：`watch` 响应 Base64 体积约 `0.5–2.6 MiB`（典型 6–8 帧 ~0.5–1.0 MiB），高于单帧 `snap`（~70–150 KiB），但远低于连发 6–12 次 `snap` 的多图 Token 与多轮上下文总成本。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `internal/android`：`finishScreenshot` 接受 16 字节与 12 字节 Raw `RGBA_8888`/`RGBX_8888`、继续接受 PNG，拒绝未知像素格式（如 `format=5`）、长度不匹配、超 `24 MiB`（`CodeOutputTooBig`）与损坏魔数；`captureShizukuImage` 将 `TimeoutMS` 收敛至 `min(screenshotTimeout, ctxRemaining)` | 合法 Raw/PNG 通过并记录 `CapturedAt`；非法返回对应受控错误；短 `ctx` 下发精确 `TimeoutMS` |
| `internal/imaging`：Raw 与 PNG 双路径编码一致（像素均值对齐、`RGBX_8888` alpha 置 `0xff`）；超 `maxSourceBytes`/`maxSourcePixels` 维持 `ErrTooLarge`；`EncodeContactSheet` 覆盖 2/4/6/8/9/12 帧（竖屏与横屏）及 `len(captured) < req.Frames` 重排不放大/不超 `2048px`，验证网格选择、角标渲染、`ErrTooLarge`、`ErrGeometry` | 全部断言通过；**反向对照**：注释 Raw 识别或去掉角标绘制/尺寸约束时对应测试必须失败 |
| `internal/protocol`：`DecodeWatch` / `WatchRequest.Encode` 严格校验（`HasFPS`/`HasFrames` 省略与零值区分、`fps ∈ {0.5,1,2}`、`frames ∈ [2,12]`、拒绝 `null`/未知字段/小数 `frames`/字符串 `fps`）；`WatchResult` 严格编解码与字段顺序 | 合法通过、非法 `422 invalid_request` |
| `internal/engine`：`watch` 正常 2/6/12 帧成功（验证 `ProbeDisplay` 前后各 1 次、不消费 `O`、不发布 `O`、不续租、重复 `P` 与 `status(P)` 省略 `Image` 深拷贝保留 `Watch` 摘要）；单帧快速失败/掉拍降级（`>=2` 成功并如实记 `dropped_frames`、`frame_offsets_ms` 以 `t0` 为零点，`<2` 失败 `503`）；单帧 `frameCtx` 超时立刻中止不连发下一帧；中途尺寸变化 `409 stale_screen`；中途 STOP/取消立刻中断且不交付图片；尾帧超龄 `503 image_stale`；工作位并发冲突 `409 device_busy` | 全部状态机分支、冻结语义与不变量通过；**反向对照**：去掉 `commitWatch` 显示代次校验或末帧时效校验时用例必须失败 |
| `internal/httpapi` & `internal/client`：`/api/watch` 认证/契约头/严格 JSON（纳入 `admission_test.go`）/交付限流（`deliveryReserveWatch` 占槽与并发超限 `503 delivery_unavailable`）；`client.Watch` 预分配 `P` 与解码校验 `Image`+`Watch` 组合 | 通过 |
| `internal/mcp` & `scripts/mcp-probe`：工具数更新为 `14`、`watch` 发布 `readOnlyHint=true`（同步 `snap_test.go`/`server_test.go`/`catalog_test.go`）、`isError("watch")` 正常成功返回 `IsError=false`、取消 `watch` 不调用 `end` 且清空 `Image` 与 `Watch`、`result v4` 与 `diagnostic v1` 文本渲染及 `result_manifest_test.go` 零漂移 | 通过 |
| `android-control` Java 测试：`ShizukuUserService` `parseScreenshot` 无 `-p`、`ShizukuPrimitive` 无二次拷贝读缓冲边界与溢出、`ControlCopyTest` / `UiSnapshotCodec` / `ControlState` 对 `watch` 文案与白名单 | 通过 |

全量测试按 AGENTS.md 第 24 条由主代理亲自执行 `scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1` 及 Android 单元测试。

### 8.2 实机/系统级（含发布交付默认范围）

按 AGENTS.md 第 19 条完成三项发布交付与实机闭环：
1. **清单核验与手机单 APK 覆盖安装**：构建正式签名 `build/release/control.apk`（含手机 Go 设备服务、手机 HTTP MCP 与固定制品），运行 `scripts/verify-manifest.ps1` 核验 `build/release/manifest.json`（源码提交、发行号 `0.55.0`、契约号 `44`、APK SHA-256、工具目录指纹），以 `adb install -r` 覆盖安装并保留 App 私有数据。
2. **覆盖变更行为的最小实机闭环**：
   - 在手机启动控制 App 双服务后，执行 `status` → `start`；
   - 实测新 Raw 路径下的单次 `snap`、`observe(image=true)`、`act(image=true)`（验证图片可解码、方向正确，并对比单次 `snap` 耗时较原 ~1.5s 明显下降）；
   - 在视频/动态画面上实测 `watch`（至少覆盖默认 `fps=1, frames=6` 与高频 `fps=2, frames=8`、大帧数 `fps=0.5, frames=12` 或 `fps=2, frames=12`），核验返回单张 `<= 2048px` 分镜 JPEG、真实 `frame_offsets_ms` 抖动可控、控制 App 展示“连续观察”状态、原 `O` 未被消费且后续 `act` 可继续使用；
   - 实测 `watch` 进行中触发物理 STOP 或取消，验证立即中断且无迟到图交付；
   - `end` 干净收尾。
3. **Windows 主机探针替换与独立验证**：同一源码提交构建替换 Windows 主机 `build/mcp-probe.exe`，核验主机清单后经 `adb forward tcp:18881 tcp:18880` 与 `adb forward tcp:18883 tcp:18882` 独立运行新探针验证手机 HTTP MCP（14 工具目录、指纹、instructions、契约 `44`）。依赖 Agent（如 Cursor/Antigravity/RikkaHub）的配置重连由用户自行处理。

### 8.3 记录

写入 `maintenance/verification/watch-and-raw-capture.md`，注明实现提交、设备/环境、实际命令与真实结果，并严格区分：磁盘替换证据、独立探针进程验证、最小实机闭环结果与依赖方切换边界。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 新接口形态 | 不做 CLI/SDK/通用 `batch`，新增只读工具 `watch` |
| 工具名 | `watch`（MCP 第 14 个工具，`readOnlyHint=true`） |
| 底层采集范围 | 同步升级通用截图链路为 Raw RGBA + 直接切片缩放，覆盖 `watch`/`snap`/`observe(image=true)`/`wait_for(image=true)`/`act(image=true)` |
| 帧率与帧数入参 | 选项 A：`fps ∈ {0.5, 1, 2}`（默认 `1`），`frames ∈ [2, 12]`（默认 `6`） |
| 分镜图规格 | 单张 JPEG，最大长边 `2048px`，自适应网格，纯像素位图 `#1..#N` 角标，保留全部采集帧并在结果中给出精确 `frame_offsets_ms` |
| 取消与 `O` 语义 | 不读树、不消费/发布 `O`、不续租；MCP 取消不发 `end` 且不交付图片 |
| 契约与版本 | `contract_version: 44`，`release_version: 0.55.0`，`android_version_code: 57` |

### 9.2 未决

- 无未决项（已全部关闭）。`WatchQuality=75`、`WatchMaxBytes=2 MiB` 与 `fps ∈ {0.5, 1, 2}` 已在本提案 §6.2 确定；若在 §8.2 实机闭环期间经完整 `ShizukuUserService` Pipe + `AppShizukuBridge` 实测发现高纹理视频帧或负载耗时触发阈值微调需求，由**实现主代理**在实机阶段取证并**呈交用户重新确认**（回归 `maintenance/process.md` §5 修订流程），否则直接按 §6.2 落盘。

## 10. 实施顺序

1. **版本源更新**：修改 `release/versions.json` 并运行 `scripts/generate-version.ps1`。
2. **Android 端采集与控制文案**（可与步骤 3 并行）：改 `ShizukuUserService.java` 去 `-p`、`ShizukuPrimitive.java`/`AppShizukuBridge.java` 消除截图二次拷贝、补充 `UiSnapshotCodec`/`ControlState`/`ControlCopy` 对 `"watch"` 的支持及 Java 单测。
3. **Go 协议与纯图像算法**（可与步骤 2 并行）：更新 `internal/protocol`（`WatchRequest`/`WatchResult`/`Result.Watch`）与 `internal/imaging`（Raw/PNG 双解码、直接切片 `boxResampleRGBA`、`EncodeContactSheet` 与像素角标）及单测。
4. **Go Android 适配层**：更新 `internal/android/device.go` `finishScreenshot` 支持 Raw + PNG 与 `internal/android/shizuku.go` `captureShizukuImage` `TimeoutMS` 收口及单测。
5. **Go 引擎核心**：实现 `internal/engine/watch.go` 并更新 `engine.go`/`operations.go`/`retirement.go`/`control_activity.go` 与 `cmd/device-service/main.go`，补全引擎单测与反向对照测试。
6. **HTTP 边界、客户端与 MCP 适配层**：更新 `internal/httpapi`（`/api/watch`、`deliveryReserveWatch` 与 `admission_test.go`）、`internal/client`（`Watch` 与响应载体校验）、`internal/mcp`（第 14 工具 `watch`、`isError`、取消清 `Watch`、`callerGuide`、`result v4` / `diagnostic v1` 渲染与清单/目录测试）及 `scripts/mcp-probe`（`checks.go`、`catalog.go`、`catalog_test.go`）。
7. **全量测试与文档同步**：主代理亲自跑通 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1` 与 Android 测试；同步更新 `docs/` 与 `README.md`；提交独立只读文档审计 subagent 审阅至 clean。
8. **实现提交与发布交付**：提交实现 + `docs/`；按 AGENTS.md 第 19 条完成发布构建、清单核验、手机单 APK 覆盖安装、最小实机闭环、`build/mcp-probe.exe` 替换与独立 MCP 探针验证。
9. **归档提交**：将本提案移入 `maintenance/proposals/implemented/`、重写相对链接、补写 §11 与 `maintenance/verification/watch-and-raw-capture.md` 并更新 `maintenance/status.md`。

## 11. 实现结果

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| Watch 采集与终态 | [引擎](../../../internal/engine/watch.go)复用普通工作位、显示快照及取消/撤权优先级。首响应交付分镜和摘要，重复 `P` 与 `status(P)` 回放摘要。原 `O` 和租期经实机确认保持有效 |
| Raw 截图与分镜 | [Android 截图入口](../../../internal/android/device.go)与[图像校验](../../../internal/imaging/imaging.go)共用格式及边界检查。[分镜编码](../../../internal/imaging/contact_sheet.go)采用未取整网格评分、4px 间距、编号和 JPEG 预算，采样中即缩小每帧 |
| HTTP、Go 客户端、MCP | `POST /api/watch`、`Client.Watch`、第 14 个 MCP 工具、结构化摘要和 `result v4` 文本。MCP 直接实测一张 JPEG，独立 Windows 探针核对 14 项目录与两份清单 |
| 控制 App 与发布 | 采样中展示“正在连续观察画面”“采样 12 帧”。`0.55.0`、契约 `44`、versionCode `57` 完成签名 APK 覆盖安装、同提交探针磁盘替换和独立进程验证 |
| 验证 | 引擎 860 项、非引擎 17 包、Android JVM/Web、五项反向对照、独立文档审计及实现审查通过。实机采满 6、8、12 帧，并核对图片、节拍、取消和收尾 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 显示与错误码 | 逐帧核对几何及会话跟踪的显示状态，采样两端探测 SFID。两个探测之间的短暂变化超出端点证据。公开撤权错误沿用 `409 control_revoked`，对应提案的 `stopped` 内部简写 |
| 截图桥超时与终态 | 为截图回复增加独立 `timeout`，避免将桥超时当成可丢弃的一帧。操作仍以公共错误码及冻结终态分类，失败日志只含白名单字段 |
| 分镜评分与布局 | 以未取整比例选网格并回归极端小图，最终格尺寸仍受整数预算约束。窄格角标裁剪至本格，保持 4px 间距 |
| 工具目录预算与注解 | `readOnlyHint=true` 仅表达工具的设备只读语义，MCP 仍预分配 `P` 供恢复。目录 `tools/list` 为 14,998 B，沿用原 15,000 B 门禁 |
| Android 端上清单修复 | 首次覆盖安装暴露 App 仍写死 13 项。已让运行时校验读取随构建生成的目录数量与指纹，重建并覆盖安装后两端健康检查通过 |
| 性能比较 | 实机采用同机 `0.54.0` 基线，中位数 616 ms。`0.55.0` 的两组中位数为 518 ms 和 474 ms。提案早期约 1.5s 的样本未用作本机比较基线 |
| 实机范围 | §8.2 的中断检查由 HTTP 客户端断连完成。物理 STOP、受保护画面、真实显示失配未做实机专项。依赖 Agent 的配置与重连由用户处理 |

---

## 附：本提案不改变的事项

- 不新增 CLI、Python/TypeScript SDK 或通用 `batch` 批处理工具；
- 不改变 `snap`、`observe`、`wait_for`、`act`、`app` 的请求入参字段（不为 `app` 新增 `image` 字段）；
- 不改变既有单帧图片的默认上限（`ImageMaxLongSide=1024`、`ImageQuality=80`、`MaxImageBytes=512 KiB`）；
- 不改变虚拟屏 `VirtualDisplayHost` / `ImageReader` 实时预览机制与 `/v1/control/stop` 独立停止边界；
- 不改变 `O/P` 单向消费、租期续租规则与 `status`/`inspect`/`diagnose` 语义；
- 不录制视频文件或采集音频，不放宽日志白名单。
