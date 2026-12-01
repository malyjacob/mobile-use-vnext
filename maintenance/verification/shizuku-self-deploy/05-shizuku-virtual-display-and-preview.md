# Shizuku 05 虚拟屏与实时预览验证记录

日期 2026-12-01。实现提交 `b2f47499221b20debea9e0a3b5f3dbd89c8ea851`。基线 `509e7e741d9543478a223898a3246e85db884918`。前置为 04 实现提交 `6be3970d1fc2b6ca493215a4a1cfaeb8dd97f996` 与失联修复提交 `a138322c66eac07c6fbe4aec299df459f3f1008c`，记录见 [04 主屏设备后端](04-shizuku-device-backend.md)。

## 定向检查与构建

Windows Go 1.27.1（`GOEXPERIMENT=jsonv2`），Android SDK 平台 37.0、build-tools 36.0.0、JDK 17、Node 24、pnpm 11。按用户确认只运行必要定向检查，跳过全库测试与 Go 引擎测试。

| 检查 | 结果 |
| --- | --- |
| `go build ./...` | 退出码 0。 |
| `go vet ./internal/device ./internal/android ./internal/android/shizuku ./internal/engine ./cmd/device-service` | 退出码 0。新增引擎用例只经 vet 编译，未运行。 |
| `go test ./internal/android -run 'TestProbeDisplay|TestParseDisplayIDs|TestPrepareShizukuDisplay' -count=1` | 通过（0.304 s），覆盖代次名称匹配、ID 复用与 SF 滞后分流、孤屏按名称核验、准备身份与 UID 回执。 |
| `go test ./internal/android/shizuku -run 'TestBridgePrepareDisplay|TestCallRoundTrip' -count=1` | 通过（0.029 s）。Windows 实际运行新增的 `net.Pipe` 帧测试；`TestCallRoundTrip` 带 Linux 构建标签，AF_UNIX 往返未在 Windows 执行。 |
| `pwsh -File android-control/test.ps1 -SkipWeb` | 退出码 0，九个 JVM 测试通过：`DisplayAttemptGateTest`、`MessageListTest`、`WebAssetPathTest`、`ThemeLogicTest`、`OverlayPaletteTest`、`OverlayLogicTest`、`UiSnapshotCodecTest`、`PreviewLogicTest`、`VerifyEpochTest`。 |
| `pwsh -File android-control/build.ps1 -ShizukuDevelopment` | 退出码 0。开发 APK 13,433,859 B，SHA-256 `05f3a83c5f5e62d3801ec3d1bc27c86b8158f03d365d9bd74731b048eb6fb90e`；内嵌 device-service SHA-256 `79609381ef6b5589295645ccada9168c070fe9ca915cfbeda33e7bd4dffe68ca`；`assets/shizuku/u2.jar` SHA-256 `28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3`。契约 37，版本 0.44.0，Android versionCode 46，控制证书不变。 |

`VerifyEpoch` 先红复现为 `AssertionError: the first request must still be current`（`build/verify/05/01-verify-epoch-red.txt`），修复为预增量后九个 JVM 测试转绿（`02-verify-epoch-green.txt`）。

### 构建缺陷修复

`android-control/build.ps1` 原先把多个 AIDL 输入与分离形式 `-o DIR` 交给 `aidl.exe`。build-tools 36.0.0 的用法是 `[OPTION]... INPUT [OUTPUT]`，最后一个位置参数被当作 OUTPUT，导致第二个 `.aidl` 源文件被生成的 Java 覆盖、生成目录为空、后续 `javac` 失败。修复为对每个 AIDL 文件单独调用一次 `aidl.exe`，共用输出目录。修复后用真实仓库路径逐个验证，两个生成类齐全，`javac` 通过。

## OnePlus 实机

唯一在线 PKR110，Android 16 / API 36，ARM64，物理主屏 1264×2780、密度 560 dpi；Shizuku 13.6.0 以 UID 2000 运行。`adb install -r` 覆盖安装同一控制证书的开发包，保留 App 私有数据与 `files/shizuku-development.json`（端口 19880、`timeout_seconds` 15）；ADB 只用于布置受控测试目标、注入与读取证据，服务入口经 `adb forward` 调用。受控目标为夹具 `com.mobileuse.probe`。

### 里程碑 0：R3 前置事实

| 事实 | 实测 | 判据 |
| --- | --- | --- |
| 按次绑定冷启动 | 四次 `display_bind_start`→`display_bound`：353 ms、326 ms、242 ms、221 ms；准备回执紧随绑定，未见 8 秒等待与 10 秒预算被触达。 | 开发包 `dev.log` 的毫秒时间戳。 |
| `unbindUserService(remove=true)` 隔离 | 每个创建尝试独立进程 `com.mobileuse.vnext:displayN`（UID 2000），释放后进程消失；04 常驻执行服务 `com.mobileuse.vnext:shizuku`（PID 9719）在全部尝试与覆盖安装后持续存活。 | `ps -A` 与尝试级释放事件。 |
| App 可见性 | 四次 Shizuku 显示创建均记录 `display.visible`，代码值 `visible`；App 进程可通过 `DisplayManager` 读得 UID 2000 创建的显示。 | App 本地诊断日志的布尔结论，未使用降级路径。 |
| App UID 跨 UID `Capability.release()` | 正常结束、用户 STOP 与助手死亡三种收尾均记录 `display.released`/`app_compensation_allowed`，随后助手显式释放确认 `display_release_confirmed`。Android 16 对 App UID 释放 UID 2000 创建的显示放行。 | App 本地诊断日志的受控代码。 |

### 虚拟屏闭环

| 样本 | 实测结果 |
| --- | --- |
| 名称与身份 | 逻辑 ID 9：`DisplayInfo` 名称 `MobileUseAgent-0b62d23c-a63b-4b3d-9340-ef08455f55eb`（51 字符），uniqueId `virtual:com.android.shell,2000,MobileUseAgent-0b62d23c-a63b-4b3d-9340-ef08455f55eb,6`，owner `com.android.shell`（UID 2000），1264×2780、560 dpi，flags `OWN_CONTENT_ONLY`、`DESTROY_CONTENT_ON_REMOVAL`、`TRUSTED`。`dumpsys SurfaceFlinger --display-id` 对同一名称给出 `Display 11529215047318016213 (Virtual display)`. |
| 启动与首帧 | `POST /api/start` 返回 `executed`、`mode=virtual`、display_id 9；首拍为合法空树（无窗口），`foreground=none`。 |
| 受控目标与树 | 经 ADB 在显示 9 启动 `com.mobileuse.probe` 后，`observe` 返回该夹具完整树（`mobile-use probe`、`TAP`、`taps: 0`、输入框等），`foreground.package=com.mobileuse.probe`。 |
| 截图 | `/api/snap` 返回 466×1024 JPEG、34,426 B，`screen.display_id=9`，与树同代；图像内容与树一致。 |
| 定向输入 | `act` 点击 `TAP` 后树中计数由 `taps: 0` 变为 `taps: 1`、状态文案变为“状态：已点击 1 次”；`act` 文本写入后读回 `05虚拟屏定向输入`。点击与文本均经 `input -d 9`/RPC 在 UID 2000 助手执行。 |
| 预览 | 打开 App 预览开关后，悬浮预览与独立预览页（`VirtualDisplayPreviewActivity`）都实时显示同一屏同一代内容，且与 `/api/snap` 的显示内容一致。 |
| IME | 四个会话的 `display.created` 均记录 `ime_hide_confirmed`；未见降级或未确认。 |
| 正常结束 | `POST /api/end` 返回 `client_end`；收尾 `display=confirmed`、`execution=confirmed`、`tasks/recents=unconfirmed`（`transport_unavailable`），不阻塞显示结算；App 记录 `display_release_confirmed` 后显示消失，`:displayN` 进程消失，`can_start=true`。 |
| 助手死亡与丢屏 | 会话 active 时直接结束 `:displayN` 进程：App 记录同代 `display.lost`/`system_display_lost`，引擎在约 1,118 ms 内将会话终结为 `display_lost`、旧 O `observe` 返回 409、`can_start=true`；无需下一次工具调用。 |
| 用户 STOP | active 会话点 App 停止：约 226 ms 内会话终结为 `user_stop`；`control.stop.requested` 到 `control.stop.confirmed` 约 17 ms，早于助手显式释放确认；旧 O `observe` 返回 409；显示与 `:displayN` 进程回收，收尾后 `can_start=true`。 |
| 06 操作门禁 | Shizuku 虚拟会话对 `app claim` 返回 `not_executed`/`unsupported_feature`，恢复建议为 `retry` 且 O 仍有效；同一 O 随后成功用于 `observe`，证明拒绝发生在认领之前。主屏会话返回既有的 `window_action_primary`。 |
| 主屏回归 | 经 App 原生确认切换到主屏共享后，`start`/`observe`/`end` 正常：`mode=primary`、display_id 0，首拍读取主屏树，收尾显示/任务/recents 均为 `not_applicable`。 |
| 连续尝试 | 连续四次虚拟屏尝试分别得到显示 ID 9、10、11、12，各自专属名称、逻辑 ID、SurfaceFlinger 条目与 `:displayN` 进程；每次结束都释放对应显示与进程。 |

## 未执行与证据边界

- 派发三态的实机计数（0/1/1）、回执缺失与重复投递：需要 App/助手侧的故障注入通道，本次未构造。判据由 `DisplayAttemptGate` 的 JVM 用例、`internal/engine` 的创建回执与收尾用例（vet 编译，未运行）以及代码复核覆盖。
- 准备取消竞态（异步登记完成前收到 `cancel_create`）与 8 秒回收：未注入延迟，未实机计时；由 `ShizukuDevelopment` 的取消标记与 `ShizukuDisplaySession` 的绑定上限代码复核覆盖。
- IME 明确拒绝与读回不完整的注入：本次未提供注入通道，只实测到 `ime_hide_confirmed`；默认与未知分支由代码复核。
- 启动窗口丢屏、STOP 与丢屏同拍：实机只覆盖已激活窗口丢屏；启动窗口否决与同拍 STOP 优先级由新增引擎用例（vet 编译，未运行）与 `SyncApp` 锁内顺序代码复核覆盖。
- 数字显示 ID 复用与两代自然共存：宿主按一次尝试串行创建并在收尾后释放，目标机无法自然构造两代共存；由 `internal/android/display_generation_test.go` 的适配器夹具覆盖，属夹具证据。
- root 显示路径：目标机无 root，未执行；04 与既有阶段结论不因本次改动重验。
- Go 重启恢复、通知 STOP 与项目解绑：04 已验收，本次未重复执行；本次 STOP 仅覆盖 App 停止入口。
- AF_UNIX 桥接往返：Windows 只运行 `net.Pipe` 帧测试，未在 Linux 执行 `TestCallRoundTrip`。
- 全库测试与 Go 引擎测试按用户确认跳过；原始日志、截图、树、输入正文、凭据与设备串号未入库。本地 `build/verify/05/` 只保留未入库的临时证据。
