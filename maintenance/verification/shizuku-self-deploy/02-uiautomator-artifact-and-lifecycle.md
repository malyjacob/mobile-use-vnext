# Shizuku 专题 02：固定制品与 uiautomator 进程生命周期

日期：2026-12-01。实现提交：`9faa59c`（`refactor(android): 归拢固定制品与 u2 生命周期（契约 37 不变）`）。
提案：[02-uiautomator-artifact-and-lifecycle.md](../../proposals/implemented/shizuku-self-deploy/02-uiautomator-artifact-and-lifecycle.md)（已实现）。
提案修订提交：`bdb35d3`。改前基线：`28db856`（01 已实现并归档）。依赖：01（实现提交 `ffd0095`，[01 验证记录](01-command-execution-boundary.md)）。

## 1. 范围与授权

用户 2026-12-01 确认开工，并确定当次范围：**只做定向测试**（`internal/android` 全包、`-race`、引擎会话生命周期冒烟与 `go build`/`go vet`/交叉构建），不执行全量 `go test ./...`；实机按提案 §8.2 的 **A（env 门控用例）+ B（真实 `device-service`）**；`-race` 因 Windows 宿主没有 C 编译器，在 WSL2 的 Linux Go 1.27.1 执行。该范围偏离已写入实现提交说明。

提案在开工后经独立、只读 subagent 审阅两轮：首轮 18 条发现项、复检 7 条，均逐条处理并留痕于提案修订稿。**流程偏差**：本次曾把实现与提案送审并行开始；用户指出后暂停实现、回到“审阅收敛后确认再实现”的流程，实现提交在复检收敛与用户确认后落盘。

分诊：一处**缺陷**（`boundedBuffer` 与 `os/exec` 拷贝协程的并发数据竞争）加一组**取舍**（制品传输与长进程句柄的边界位置），均由本提案覆盖；未涉及规范变更。

## 2. 单元与集成

环境：Windows 主机、go1.27.1 windows/amd64、`GOEXPERIMENT=jsonv2`、`CGO_ENABLED=0`；stub adb 为测试二进制自身的重放（`fake_test.go`），不接触硬件。`-race` 环境：WSL2（Ubuntu 24.04、内核 6.18.40.1）、go1.27.1 linux/amd64、`CGO_ENABLED=1`、gcc 13.3.0。

| 命令 | 真实结果 |
| --- | --- |
| `go build ./...` | exit 0 |
| `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | exit 0 |
| `go vet ./...` | exit 0 |
| `go test ./internal/android -count=1 -timeout 300s` | `ok` 13.278s |
| `go test -race ./internal/android -count=1 -timeout 600s`（WSL2） | `ok` 156.637s，无 `DATA RACE` |
| `go test ./internal/engine -run '^(TestStartObserveActTextEnd\|TestStopRevokesAndCleans\|TestSessionExpiryRevokes\|TestStartRejectedWithoutPairedApp\|TestStartInitialLeaseFiveMinutes\|TestRecoveryInvariants)$' -count=1 -timeout 600s` | `ok` 4.509s |
| `gofmt -l <本次改动的 11 个 Go 文件>` | 无输出；`git diff --check` exit 0 |

新增与加强的用例：

| 用例 | 结果 |
| --- | --- |
| `TestEnsurePinnedArtifactReusesMatchingCopy`、`TestEnsurePinnedArtifactPushesMissingCopyOnce`、`TestEnsureU2RejectsCopyThatDoesNotVerify` | 匹配零推送；缺失一次推送并复核通过；推送成功但复核不符时 `CodeArtifact` 且不启动（`starts=0`、`d.server==nil`） |
| `TestEnsureAppListReusesMatchingHelper`、`TestEnsureAppListPushesMissingHelperOnce`、`TestEnsureAppListRejectsHelperThatDoesNotVerify` | 同上，DEX 走 `EnsureAppList` 入口 |
| `TestEnsureU2RejectsUnpinnedArtifactBeforeDevice`、`TestEnsureAppListRejectsWrongLocalArtifact` | 本地哈希拒绝时零 `RunShell`、零 `PushFile`、零 `Start` |
| `TestArtifactTransportPushArgv` | 真实 `adbArtifactTransport` 的 argv 为 `-s <serial> push <local> <remote>` |
| `TestEnsureU2ReusesHealthyServer` | 两次 `EnsureU2`：`Start` 1 次、`StopRemote` 1 次、零推送；复用句柄未被停止 |
| `TestU2LauncherStartOnlyStarts` | `Start` 只发一次 `shell` 启动命令，argv 不含 `pkill` |
| `TestStopU2StopsLocalHandleAndRemote` | `StopU2` 段释放本地句柄 1 次（`d.server==nil`），`StopRemote` 合计 2 次（准备前 + 停止时），不发生整段等待 |
| `TestWaitReadyReadsChattyServerOutput` | 长寿命进程持续写 stdout、端点不应答时按预算失败；`-race` 下无竞争 |
| `TestServerProcessFailedFastDiagnostics` | 输出溢出与 `already registered` 判为 `failedFast`；健康输出与已退出不误报 |
| `TestEnsureU2StartsAndStopsWithStubTransport`（加强） | 增加“准备返回后 RPC 仍可用”断言（`dumpWindowHierarchy` 调用成功） |

**先红证据**：改前在 `28db856` 上用等价夹具（长寿命进程持续写 stdout + 端点不应答）运行 `go test -race`，报 `WARNING: DATA RACE`——写方 `device.go:245`（`boundedBuffer.Write`，`os/exec` 拷贝协程），读方 `u2.go:128`（`waitReady` → `Bytes()`）。复现用临时探针文件已删除，结论与访问点记入提案开工复核。

**反向对照**（先红、复原后绿）：

1. 临时把 `ensurePinnedArtifact` 的推送后复核改为恒假（`if false && …`）：
   `go test ./internal/android -run '^TestEnsureU2RejectsCopyThatDoesNotVerify$|^TestEnsureAppListRejectsHelperThatDoesNotVerify$'` 得到两条失败
   （`code="u2_server_start_failed"` 与 `code="" err=<nil>`，即拒绝被绕过）；复原后同一命令 `ok` 0.069s。
2. 临时移除 `boundedBuffer` 的互斥锁后，WSL2 的 `go test -race ./internal/android -run '^TestWaitReadyReadsChattyServerOutput$'` 报 4 组 `WARNING: DATA RACE`
   （`boundedBuffer.Write` ↔ `boundedBuffer.snapshot`/`serverProcess.ExitStatus`/`Device.waitReady`）；复原后整包 `-race` `ok`。

## 3. 实机

设备：无 root `OnePlus PKR110`，Android 16 / API 36（SDK `36`），构建类型 `user`；ADB shell UID `2000`、SELinux 域 `u:r:shell:s0`、`Enforcing`。执行前 `mWakefulness=Awake`、`isKeyguardShowing=false`。
制品身份：`third_party/uiautomator/u2.jar` = `28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3`；`third_party/android-applist/applist.dex` = `63818f32f7263d6be9136b2c5cb08c32e6eb1473c10ca1908f63f98c1f94dba8`（与代码 pin 一致）。串号按仓库约束不入库。

### A. env 门控实机用例

```text
MOBILE_USE_LIVE_ADB_SERIAL=<serial> MOBILE_USE_LIVE_ADB_PATH=D:\platform-tools\adb.exe \
  go test ./internal/android -run '^TestLiveADBU2ArtifactAndLifecycle$' -count=1 -v -timeout 300s
```

结果：`PASS` 9.41s；`hierarchy nodes=128`；`app list entries=108`；`stop facts: local released, port closed, remote process gone after 105.2627ms`。

| 步骤 | 事实 |
| --- | --- |
| 前置 | 记录 `adb forward --list` 为空、设备端本项目实例 0；建立 `tcp:9008` 转发后执行 `Prepare` |
| 推送与启动 | 删除远端 JAR/DEX 副本后 `EnsureU2`：远端 JAR 摘要等于固定值；`ps -A -o ARGS` 整行等于 `app_process / com.wetest.uia2.Main` 的实例恰好 1 个；`/ping` 应答 |
| 准备返回后 RPC | `ProbeDisplay(0)` 报告主屏存在，`LogicalSize` 取到尺寸，`Capture` 得到 128 个节点 |
| 重复准备 | 第二次 `EnsureU2`：实例仍为 1；远端 JAR 的 `stat -c %Y` 与第一次准备后（间隔大于 1 秒）相同，未发生推送 |
| DEX | `AppList` 推送 DEX 后读回 108 条；远端 DEX 摘要等于固定值 |
| 停止 | ① `d.server == nil`；② `U2Ready` 为假；③ 设备端精确实例在 105ms 内消失（上界 5 秒） |
| 清理 | 用例清理移除自己建立的转发（`adb forward --list` 为空），设备端实例 0 |

### B. 真实 `device-service`

临时私有配置（`build/verify/02/`，`/build/` 已在 `.gitignore`）：独立 `state_dir`、随机 agent/control 令牌、`adb.path`/`adb.serial`、`u2_jar_path`、`applist_dex_path`、`server.port=18880`、`adb.timeout_seconds=8`。重新建立 `adb -s <serial> forward tcp:9008 tcp:9008` 后删除远端 JAR 副本，再启动服务：

| 阶段 | 事实 |
| --- | --- |
| 启动 | 事件链 `service.start` → `android.transport.prepared`（`state=device`，`ms=452`）→ `android.u2.pushed`（`count=1`）→ `android.u2.started`（`count=1`，`ms=952`）→ `device.ready`；`/ping` 返回 `pong`；实例 1；远端 JAR 摘要等于固定值；`/health` 报告 `contract_version=37`、`release_version=0.44.0` |
| 关闭 | 向该控制台前台进程组发送 SIGINT，触发现有优雅关闭：`android.u2.stopped`（`count=1`）→ `service.stop` |
| 关闭后核对 | `device-service` 进程 0；设备端精确实例 0；`/ping` 不再返回 `pong`（经仍存在的转发得到空回复）；无本项目的本地 `adb shell` 子进程，仅剩测试前既有的无关 scrcpy `adb` 子进程 |
| pkill 精确性 | A 与 B 全过程中，无关的 `app_process / com.genymobile.scrcpy.*` 两个进程始终运行，未被精确模式误伤 |

关闭后已移除 `tcp:9008` 转发；临时配置与账号材料只在本地 `build/verify/02/`，不入库。

## 4. 证据边界

- 未执行全量 `go test ./...`（用户调整当次范围）。引擎只跑 6 条会话生命周期冒烟；适配器接口未变，`go build ./...` 已覆盖 `cmd/device-service` 接线。
- `-race` 只在 WSL2 Linux 宿主执行，不代表 Windows 宿主；Windows 宿主 `go test -race` 直接报 `go: -race requires cgo`（无 C 编译器）。
- A4 的“未推送”由设备端 mtime（1 秒粒度，已等待）证明，不证明字节级未重传；制品复用分支由单测覆盖。
- `runInputModeStarted` 的同型访问未单独构造 `-race` 用例（触发需子进程或其遗留后代持有 stdout 写端）；同一把锁覆盖该调用点，反向对照②在访问器层面证明锁的必要性。
- B 只覆盖 Windows 开发宿主的服务启动/关闭调用链，不构成手机端进程托管、账本耐久、断电或 SIGKILL 证据；强杀分支未执行（本次优雅关闭成功）。
- A 会 `pkill` 本项目模式、覆盖两个固定远端制品并建立端口转发，只在独占该机时运行；本次运行前确认无本项目实例与他方转发。
- 设备端 PID、串号、原始 stdout/stderr 与截图不入库，只保留哈希判定、实例数量与受控事件。
- 未改 `docs/`、`scripts/`、`release/versions.json`：行为等价，正式文档无对应内部描述（`docs/architecture.md`、`docs/runbook.md`、`docs/phone-operations.md` 对 u2/固定制品的描述仍成立），因此契约 37、发行 0.44.0、Android `versionCode` 46 不变，不触发文档审计门禁。`gofmt`/`git diff --check` 已通过；工作区为 CRLF（`core.autocrlf=true`），格式检查以本次改动的文件为准。

## 5. 交接

- 04 可实现第二个 `artifactTransport.PushFile`（有界字节流）与第二套 `u2Launcher`/`u2Handle`（动态回环端口 + 256 位 Bearer）；`waitReady`、健康复用 `ping` 与 `stopServerLocked` 已统一读 `u2Handle.Endpoint()`，`Start` 只启动、远端清理只由 `StopRemote`，`ExitStatus` 的 `failedFast` 承载“输出溢出/`already registered`”快速失败。
- 固定制品的唯一远端哈希读取是 `remoteHashOf`；共享流程是 `ensurePinnedArtifact`；JAR 与 DEX 的本地校验、错误码、事件与调用时机仍在各自入口。
- 只引用本记录中“已实测”的项（A/B 的真机事实、`-race` 的 WSL2 事实）；stub 结论不得写成手机实测，Windows 宿主不得引用 `-race` 结论。