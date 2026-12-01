# Shizuku 06 应用生命周期与受管 shell 验证记录

日期 2026-12-02。实现提交 `30f5e1f5b09cd8e70318715beb75c054166b743e`，提案基线 `892e438`。前置为 [04 主屏设备后端](04-shizuku-device-backend.md)（实现提交 `6be3970` + 失联修复提交 `a138322`）及 [05 虚拟屏与实时预览](05-shizuku-virtual-display-and-preview.md)（实现提交 `b2f4749`）。归档提案见 [06 应用生命周期与受管 shell](../../proposals/implemented/shizuku-self-deploy/06-app-lifecycle-and-managed-shell.md)。

## 编译、静态检查与定向测试

Windows Go 1.27.1（`GOEXPERIMENT=jsonv2`），Android SDK 平台 37.0、build-tools 36.0.0、JDK 17、Node 24、pnpm 11。按用户确认跳过全库测试与耗时较长的 `internal/engine` 运行时测试，并跳过本次 `docs/` 同步与独立文档审核（统一延后到 07）。

| 检查 | 结果 |
| --- | --- |
| `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOEXPERIMENT=jsonv2 go build ./...` | 退出码 0。 |
| `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOEXPERIMENT=jsonv2 go vet ./...` | 退出码 0。 |
| `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOEXPERIMENT=jsonv2 go test -c ./internal/engine` 与 `go test -c ./internal/android/shizuku` | 均编译通过（临时测试二进制验证后已删除），覆盖 `app_shizuku_test.go`、`app_kill_v31_test.go`、`fake_shell_test.go` 及 Linux AF_UNIX 桥接测试代码。 |
| `GOEXPERIMENT=jsonv2 go test ./internal/android -run 'TestShell\|TestShizuku\|TestParseStartTicks\|TestPackageProcesses\|TestForceStop\|TestAppList\|TestLaunch\|TestRootAvailable\|TestEnsureAppList\|TestParseAppList' -count=1` | 通过（6.485 s），覆盖 `ForceStopAvailable`、无跨代次缓存、`proc_stat` 跳过 `su -c`、受管 shell `root=true` 入桥前拒绝、`PrepareManagedShell` 二进制流、`ReadManagedShellOutput` `69632 B` 正常 EOF、旧代/未绑定代次零派发及受影响 ADB 用例。 |
| `GOEXPERIMENT=jsonv2 go test ./internal/android/shizuku ./cmd/device-service -count=1` | 通过（`internal/android/shizuku` 1.052 s，`cmd/device-service` 0.767 s），覆盖 `net.Pipe` 帧测试、新原语参数与 `30_000 ms` / `15_000 ms` 预算校验、`ShellSnapshot.EffectiveLiveness` 与 Shizuku `AppListDexPath` 默认配置。 |
| `pwsh -File android-control/test.ps1 -SkipWeb` | 退出码 0，全部 11 项 JVM 单测通过（新增 `ShizukuRulesTest`、`ShizukuBridgeRulesTest` 随原有 9 项全部通过）。 |
| `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOEXPERIMENT=jsonv2 go build -o build/verify/06/device-service ./cmd/device-service` | 通过，ARM64 ELF 14,624,337 B，SHA-256 `2912ef1320f86ecf5f171efe8443320d1a0e03bb066980c7c90ed97da7bb9634`。 |
| `pwsh -File android-control/build.ps1 -ShizukuDevelopment -DeviceService build/verify/06/device-service` | 通过，开发 APK 18,177,099 B，SHA-256 `a9e6f2989face142f2e53df093513c07854856ee521ff04b799a438a8ee91043`；内嵌 `applist.dex` SHA-256 `63818f32f7263d6be9136b2c5cb08c32e6eb1473c10ca1908f63f98c1f94dba8`、`u2.jar` SHA-256 `28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3`、控制证书 SHA-256 `2a5cc325aae4a4573d2bd7e5816b4f1396c955260c1e22b359ee644ced015d24`（v3 校验通过），发行号 `0.44.0`、契约 `37`、`versionCode=46`。 |

### 先红复现与转绿（`internal/android/shell_test.go`）

修复 `internal/android/shell.go` 前先执行 `GOEXPERIMENT=jsonv2 go test -v ./internal/android -run 'TestShellIdentityAliveTriState|TestTerminateManagedShellKillSignalAndReverify|TestInspectManagedShellTriState' -count=1` 录得完整 FAIL（`10.511s`）：
- `TestShellIdentityAliveTriState`（7 项全红）：传输失败 / 非零退出 / `EACCES` 误返回 `false`（期望 `unknown`），含空格 `comm` 与 leader 退出但同 `PGID` 子进程存活误返回 `false`（期望 `alive`），`boot_id` 不匹配与 `StartTicks=0` 误返回 `true`（期望 `gone`/`unknown`）。
- `TestTerminateManagedShellKillSignalAndReverify`（4 项全红）：需要 `KILL` 时错报 `Signal:TERM`；`ShellTermWait` 期间变为 `EACCES` 或传输失败仍继续发 `KILL` 并错报 `Confirmed:true`；`boot_id` 变化未即时确认消失。
- `TestInspectManagedShellTriState`（6 项全红）：`Liveness` 为空且 `comm` 含空格、同 `PGID` 子进程、`boot_id` 不匹配与 `EACCES` 均给出错误布尔判活。

完成 `shell.go`、`shellrunner.sh` 与 `ShizukuUserService.java` 修复后，上述 3 组共 17 个子测试及关联受管 shell 测试全部转绿。

## OnePlus 实机验证

唯一在线 `OnePlus PKR110`（Android 16 / API 36，ARM64，SELinux `Enforcing`，无 root）。使用 `adb install -r` 同签名覆盖安装 `control-shizuku.apk`，保留 App 私有配置、`files/shizuku-development.json` 与 Shizuku 授权；端口 `19880` 经 `adb forward` 调用；受控测试目标为 `com.mobileuse.probe`（`android-control/test-target/`）。

### 1. 受管 shell 路径（虚拟屏会话，UID 2000）

| 验证项 | 实测结果 |
| --- | --- |
| `root=true` 落盘前拒绝 | 在设备端确认 `/data/local/tmp/mobile-use-shell-runner.sh` 不存在的前提下调用 `POST /api/shell`（`root=true`），返回 HTTP `409`、`code="root_unavailable"`，设备侧仍无 runner 文件，`O` 保持可用。 |
| `root=false` 正常退出 | `id -u` 返回 `outcome="executed"`、`shell.termination="exited"`、`shell.exit_code=0`、`output` 为 `2000`；设备侧 `/data/local/tmp/mobile-use-shell-runner.sh` 权限 `-rwxr-xr-x`（`7722 B`、`version=1`，SHA-256 `8c5fea0e9df55c3c5efc11894ce39cf4f2adb6f06b9a34fdfc5c325f1ac99d9e`）。 |
| 非零退出与 `exit 124` 区分 | `exit 7` 返回 `executed`、`termination="exited"`、`exit_code=7`；`exit 124` 返回 `executed`、`termination="exited"`、`exit_code=124`（不误判超时）。 |
| 大输出有界截断 | 75,000 字节输出返回 `executed`、`exit_code=0`、`truncated=true`、`output` 长度精确 `65536 B`，未触发传输溢出错误。 |
| 同 `PGID` 子进程与含空格 `comm` | `sh -c "sleep 1; echo child_done" & echo parent_done; wait` 返回 `executed`、`exit_code=0`、`parent_done;child_done`；含空格可执行名 `"/data/local/tmp/my sh"` 在 `service.log` 录得 `shell.finish termination="exited" bytes=8 exit_code=0`。 |
| 30s 监管超时 watchdog | `sleep 45` 实测 `30,486 ms` 返回 `outcome="executed"`、`shell.termination="timeout"`、`exit_code=null`，`ps -A` 确认无残留 `sleep 45` 进程。 |

### 2. 虚拟屏应用生命周期与 `app.kill`（`com.mobileuse.probe`）

| 验证项 | 实测结果 |
| --- | --- |
| `applist.dex` 提取与 `app find` | 安装启动后私有目录自动释放 `files/shizuku-runtime/applist.dex`（`4316 B`）；首次 `app find`（`query="probe"`）将 `applist.dex` 推送至 `/data/local/tmp/mobile-use-vnext-shizuku/applist.dex`（`4316 B`、SHA-256 `63818f32...`）并返回 `total=1` 命中 `com.mobileuse.probe`。 |
| `app open` 与 `app list` | 虚拟屏 `open` 返回 `executed`、`ownership="owned"`、与会话相同虚拟 `display_id`；`app list(scope="session")` 确认登记为 `owned`。 |
| `claim` / `close` 借用保护 / `handoff` | 主屏启动 `ProbeSecondActivity` 后经 `app list(scope="primary")` 检出并通过 `app claim` 迁入虚拟屏（`ownership="borrowed"`）；`app close(allow_borrowed=false)` 拒为 `409 close_refused_borrowed` 且 `O` 保持有效；`app handoff` 成功迁回主屏（`display_id=0`）。 |
| `ProbePlaybackService` 播放保护与实机强停 | 在虚拟屏 `observe(full=true)` + `act(tap)` 启动 `ProbePlaybackService` 后，`app kill(allow_stop_playback=false)` 拒为 `409 kill_refused_playback`；带 `allow_stop_playback=true` 再次 `app kill` 返回 `outcome="executed"`、`target_pids=[22532]`、`remaining_pids=[]`、`package_state="stopped_at_check"`，`ps -A` 确认 `com.mobileuse.probe` 进程完全清除（同时实证 UID 2000 实时 `check_force_stop` 放行与对三方 `untrusted_app` `/proc/<pid>/stat` 完整可读）。 |
| 关闭资格强停与 `end` | `open -> close`（`owned` 任务移除后）执行 `app kill` 返回 `executed`；再 `open` 后 `POST /api/end` 返回 HTTP `200`，`can_start=true`。 |

## 续验与缺陷归因

2026-12-02 在同一 PKR110、同一契约 37 实测。续验修复提交为 `1117d36`、`fa2df2d`、`f9fa852`。初次安装包哈希与上表一致。修复构建用 `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o <service> ./cmd/device-service` 和 `pwsh -File android-control/build.ps1 -ShizukuDevelopment -DeviceService <service>`，核验签名后用 `adb install -r` 覆盖，保留控制 App 私有数据和现有授权。手机主屏共享由用户在原生确认框确认；其余 shell 与强停场景均在虚拟会话使用测试目标。测试经端口转发访问服务 HTTP，故障注入及证据采集由主代理执行。

### 先红复现、修复与定向回归

| 缺陷 | 归因与定向检查 |
| --- | --- |
| 断连时运行中的 shell 在重连后未被回收 | 原 [cleanup.go](../../../internal/engine/cleanup.go#L161) 在约 1 秒内耗尽三次收尾尝试，实机新代次在三次尝试后才准备好。旧 [retirement.go](../../../internal/engine/retirement.go#L674) 也会在未知链探测前花掉一次终止机会。`go test ./internal/engine -run '^TestShizukuRetiredShellWaitsForReconnect$' -count=1 -timeout 15m` 先红，1.02 秒即收尾结束。修复保留原清理预算内的重连机会，各次探测和信号绑定同一代次，完成有效活性探测后才允许一次补偿终止。与 `TestShellRecoveryTerminatesLiveRunner`、`TestShellRecoveryUnknownStopsWithoutAdmissionGate`、`TestShellStopDuringRunIsBoundedAndPromotesCleanup` 合跑转绿。 |
| `app.kill` 的预检和重验可能把撤权误报为证据读取失败 | 原 [app_kill.go](../../../internal/engine/app_kill.go#L51) 从任务枚举和两次守卫直接返回错误。`go test ./internal/engine -run '^TestShizukuAppKillRevocationDuringEvidenceRead$' -count=1 -timeout 15m` 先红 5/8。核查任务、媒体、执行身份和进程读取后，对 Shizuku 三处证据错误出口统一优先返回原撤权类别。与 `TestAppKillStopBeforeDispatchNeverSignals`、`TestAppKillPlaybackRetryParameter`、`TestAppKillUnconfirmedReceiptStaysHonest` 合跑转绿。`CodeStopped` 的契约码为 `control_revoked`，HTTP 409。 |
| runner 可在受管组仍运行时提前结案 | 断开 Go 桥接，基线在 38.71 s 仍有三个忽略 `TERM` 的活成员，同时已有 `done_v1 timeout`。命令主体先以 `7` 退出、同组子进程延迟两秒输出的对照也先红，实机 1.17 s 提前返回，遗失子进程输出。原 [shellrunner.sh](../../../internal/android/shellrunner.sh#L194) 主循环遇 `stop` 或 `exit` 即退出并杀 watchdog，原 [shell.go](../../../internal/android/shell.go#L335) 两个后端均接受旧回执。`TestInspectManagedShellRequiresGoneGroupForDoneReceipt` 分两轮先红 4/6（超时和取消）、2/2（自然回执与活性矛盾）。修复等原组消失再写结案，设备 watchdog 独立监督并在信号前复核身份。适配层在已记录的组仍存活或未知时隐藏旧结案。定向 `go test ./internal/android -run 'Test(InspectManagedShell\|TerminateManagedShell\|ShellIdentityAlive\|Shizuku.*Shell\|ParseShell)' -count=1` 通过。 |

### 续验实机结果

主机用 `py -3 build/verify/06/verify_supplement.py <场景>` 驱动 HTTP 和受控故障注入。它替代本地 `verify-tail.ps1`，该旧脚本将毫秒时间戳用作 App 的 STOP 序号，并用 `timed_out` 断言契约值 `timeout`。`primary-apps` 和首个成功 `stop-shell` 用 `30f5e1f` 开发包。`disconnect-shell` 在原开发包失败后用仅含断连修复的包复验。`permissions`、`kill-stop`、`kill-disconnect`、`shell-no-start` 用隔离的同签名开发包，Go 服务含两条修复，Java 额外通过私有文件触发两处桥接等待并记录受控权限结果。测试包随后由普通开发包覆盖还原。

| 场景 | 实测结果 |
| --- | --- |
| `stop-shell`，主通知「停止操作」 | 首次点按受旧测试脚本的 STOP 序号污染。引擎账本给原 App 实例保存了毫秒时间戳量级的序号，原生 App 的进程内递增序号较小，因此被判为重复。保留私有数据，重启开发控制 App 得到新实例后复验。活进程组三个成员，通知点击至读到 `user_stop` 约 162 ms，原 P 为 `executed` / `cancelled`、无观察。检查时原组及目录均消失，清理四项 `confirmed`，新 P 返回 UID 2000。 |
| `disconnect-shell`，项目桥接断连及重连 | 原包约 532 ms 撤权，原 P 为 `504 shell_result_unconfirmed` / `uncertain`，开始后 8.20 s 检查时三成员和运行目录仍在，原清理 `unconfirmed`，新会话可准入。修复包约 228 ms 撤权，停链期间三成员及目录仍在，桥接恢复后约 4.08 s（从调用开始）三成员与目录已回收，四项收尾 `confirmed`。Go 实例未变，旧 P 保持 `uncertain` / `unknown`，新会话新 P 成功。 |
| `primary-apps`，主屏共享 | `find` 命中夹具，`open` 确认落到显示 0，`list(scope=primary/session)` 均把同一任务报告为 `shared`。`kill` 在主屏拒为 `409 window_action_not_supported_on_primary_display`。`end` 后夹具进程仍在，任务、最近任务及显示结算均为 `not_applicable`。 |
| `virtual-apps`，两个进程强停及自有任务清理 | 两个任务均由会话登记为 `owned`。无播放时整包调用 `app.kill`，原进程与 `:remote` 两个 PID 精确进入 `target_pids`，两个都终止，`remaining_pids=[]`、`package_state=stopped_at_check`。再次打开得到自有任务，`end` 后按原会话查询，执行、任务、recents、显示均 `confirmed`，设备 recents 无该任务，`can_start=true`。 |
| `kill-stop` / `kill-disconnect` | 夹具任务已打开。在派发前 `dumpsys media_session` 的设备读取完成、桥接回复前暂停。主通知 STOP 得 `409 control_revoked`、会话 `user_stop`，项目解绑得 `503 device_unavailable`、会话 `device_unavailable`。两次均 `not_executed`，强停事件增量 0，夹具 PID 不变。 |
| `shell-no-start` | 命令文件已准备，测试桥接在交给 UserService 之前暂停 `shell_start`，随后项目断连，Go 无法确认是否启动。原 P `504 shell_result_unconfirmed` / `uncertain` / `unknown`，收尾期限后目录仍在，`start`、`done`、`cmdpid` 均缺，执行 `unconfirmed`，任务、recents、显示已确认，`can_start=true`。独立确认测试暂停点未调用实际 runner 后，仅清理该测试夹具目录。 |
| `watchdog-kill`，隔离 Go 的设备侧超时 | 最终包令 Shizuku 桥接保持断开至 watchdog 完成。收到 `TERM` 后仍观察到三个活成员，复核原组并升级 `KILL` 后约 35.43 s 观察到零活成员和 `done_v1 timeout`。旧 P 保持 `uncertain`，重新接入后新会话成功。最终包主通知 STOP 约 130 ms 撤权，原组和目录消失，`cancelled` 和四项收尾确认。 |
| 主体先退，同组子进程延迟输出 | 最终包等同组子进程输出后返回，实测约 2.38 s，HTTP 200、`exited`、原始退出码 `7`，子进程输出完整。 |
| `shell-receipts`，最终开发包连接正常 | `exit 7` 和自行 `exit 124` 均返回实际退出码和 `exited`。正常连通时，30 秒预算内的等待任务返回 `HTTP 200`、`executed` / `timeout`、`exit_code=null`，无新增运行目录残留。 |
| `permissions`，实时权限检查分支 | PKR110 仅有用户 0。用户 0 在正常强停的两次守卫均走反射 `IPackageManager.checkUidPermission` 放行。测试桥接另对候选用户 10 做两次权限只读查询，均走跨用户反射分支放行。没有创建第二 Android 用户或执行跨用户强停。实机未触发 `Context.checkPermission` 退路。 |

### 套接字集成与异常复核

- 将 `internal/android/shizuku` 用 `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c` 编译为测试二进制，由 WSL Ubuntu 在原生 Linux 临时目录执行 `-test.timeout=45s`，全包 `PASS`，包含 AF_UNIX 认证、往返和代次隔离。尝试由手机 shell 在 `/data/local/tmp` 运行 Linux/ARM64 版本时，文件系统套接字 `bind` 受环境权限限制，部分子用例的完整路径也超过 AF_UNIX 地址长度。真实 App 私有目录的桥接由前述设备闭环覆盖。
- `repeat-cleanup` 独立运行三轮。每轮两次含空格进程名的普通 shell 返回预期输出，无 `output_error`，新增运行目录均消失。每轮用自有任务验证 `end`，recents 全部确认，`cleanup.recents_read` 错误增量 0。最终开发包串行运行 `disconnect-shell` 与 `repeat-cleanup` 时，后者检测到一次 `transport_unavailable`，日志归属前一场景验证新 P 后结束的空会话，恰逢再启动，传输代次未变。结果符合 [新普通工作取消后台 I/O](../../../internal/engine/operations.go#L302) 与 [适配器将读错归为 `transport_unavailable`](../../../internal/android/launch.go#L251) 的路径；未取得当次底层取消回执。随后三轮自有任务的 recents 都确认，六次 shell 均返回预期输出且无新目录残留。原 `shell_read_output` / `shell_remove` 同时报 `unknown` 的现象未重现，触发条件和根因未确定。
- 最终普通开发 APK（同签名，0.44.0/37/46）SHA-256 `9a1658c941701315da8a39fdcde41f46b1f8fb0bb728efc470d0ed05b8c2ef35`，内嵌 Go 服务 `b84fee09df96acefbc02b34aff14467e82fe0f0b269e1cc6fd07f56caf04f73b`，runner 源码 `950225b0b013f0f2590e35ad43e2c4ba2dccce42bc3d80195ecaba836a5cdfc8`。隔离注入包 `d26ec296ed6c4ce0cb55c734fe658234053c3cc4706d6a992a40fbc0c38ca0bb` 已被普通包覆盖，手机故障注入标记已清理。最终在手机端核对 APK 与 runner 哈希一致，`can_start=true`。一次连通超时紧接 `end` 时，API 已确认超时、运行目录已移除，任务、recents 和显示已确认，原会话仍保留 `cleanup.execution=unconfirmed`。记录该差异，按用户要求停止扩大续验范围。`GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go vet ./internal/android ./internal/engine ./cmd/device-service` 与 `sh -n` 通过。

## 证据边界

- 按用户确认跳过整库与引擎整包测试。引擎续验运行上述定向回归。正式文档同步及独立文档审计延期至 07。06 只部署开发 APK，正式整组发布、无电脑闭环与 Windows 工具交付由 07 负责。
- 归档准备采用独立子代理给出的链接修复和 §11 代码落点；退休 shell 重连修复的独立只读审查未发现阻断。runner 审查提出明确组活性、等待同组自然退出、单调截止及 Shizuku 测试对照，已采纳并验证。保留缺少可靠身份时不发信号及无 start 的快速自然退出兼容，使用原契约的未确认状态表达证据缺失。实机与测试由主代理执行。入库只保留允许的汇总字段，临时驱动脚本和故障注入补丁位于未入库的 `build/verify/06/`。
