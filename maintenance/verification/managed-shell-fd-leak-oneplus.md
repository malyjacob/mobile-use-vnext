# OnePlus 受管 shell 文件描述符泄漏复现

- 日期：2026-12-03，UTC+08:00。
- 分诊：实现缺陷。短命令正常退出后，Shizuku UserService 持续保留命令和进程状态文件的描述符。描述符耗尽后，执行链无法取得回执，同进程的其它设备原语也失败。
- 环境：OnePlus PKR110、Android API 36、未 root，受管命令 `id -u` 返回 UID 2000。手机运行 `0.48.0`、契约 `37`、versionCode `50`。
- 构建：使用手机上的既有正式 APK。通过 `adb shell pm path com.mobileuse.vnext` 和 `adb shell sha256sum <base.apk>` 核验，散列与本地发行清单一致，来源提交为 `e31dd424b2d631b0d3fcc8617c02992e23ede18f`。本次检查的工作树基线为 `7d197f04c15381eb94cf1384d7f90579d0e21333`。

## 历史现场

在对应报告两条命令的受管运行目录中，按命令特征定位原现场，只读取回执字段和文件时间。两条命令都写出 `done_v1`、`termination=exited` 和 `exit_code=0`。

| 报告操作 | 命令类型 | 从写入命令到写出回执 | 输出字节 |
| --- | --- | ---: | ---: |
| `P8155_13` | `grep -n … \| cut -c1-60` | 416 ms | 928 |
| `P7919_13` | `curl -s -i -m 3 http://127.0.0.1:18882/api/status` | 424 ms | 199 |

## 实机复现

通过 `adb forward tcp:0 tcp:18880` 建立独立转发。向 `POST /api/status`、`/api/start`、`/api/shell`、`/api/end` 和 `/api/app` 发送 JSON，使用 App 接入密钥和 `X-Mobile-Use-Contract: 37`。在同一会话串行调用 `shell`，填写 `reference=<start P>` 和 `root=false`。用 `adb shell pidof com.mobileuse.vnext:shizuku` 定位进程，通过 `/proc/<pid>/fd` 聚合计算描述符数和指向 `/proc/*/stat` 的数量，并从 `/proc/<pid>/limits` 核对打开文件上限。

| 观测点 | Shell 或设备工具结果 | 打开描述符 | 其中 `/proc/*/stat` |
| --- | --- | ---: | ---: |
| 初次 `start({})` 之前及之后 | `start` 200 | 71 | 0 |
| `id -u` 后 | 200，`exited/0` | 3,101 | 3,014 |
| 小输入 `grep \| cut` 后 | 200，`exited/0`，14 字节 | 5,125 | 5,026 |
| 同一条 `curl -i` 后 | 200，`exited/0`，199 字节 | 8,158 | 8,044 |
| `echo probe-ok` 后 | 200，`exited/0` | 10,178 | 10,052 |
| 结束会话后再启动，串行追加 11 次 `echo probe-ok` | 11 次均为 200，`exited/0` | 32,246 | 31,996 |
| 追加的第 12 次 `echo probe-ok` | 504，`shell_result_unconfirmed`，用时 30,405 ms | 32,764 | 32,509 |
| 故障后续检查 | 下文列出 | 32,766 | 32,509 |

打开文件上限为 32,768。故障操作 `P46d479bc17a5_13` 的 runner 在命令文件写入后 164 ms 写出 `exited`、退出码 0、9 字节输出。HTTP 返回 `uncertain/unknown`。以该 P 调用 `status` 得到 `operation_state=finished`、`outcome=uncertain`、`phase=executed_revoked`。

- 后续 `echo probe-ok`（`P46d479bc17a5_14`）返回 503、`shell_start_failed`。
- `end`（`P46d479bc17a5_15`）返回 200、会话已结束、执行收尾未确认。等待 5.2 秒后，`status({})` 返回 `can_start=true`，收尾为 `unconfirmed`。
- 新 `start({})`（`P46d479bc17a5_16`）返回 503、`device_unavailable`。随后 `app({"kind":"find","query":"com.android.settings"})`（`P46d479bc17a5_17`）返回 503、`app_list_unavailable`。
- 用户关闭后台并重开控制 App 后，设备服务实例更换，Shizuku UserService 从 PID 17408 更换为 19477，描述符降至 71。用 HTTP 验证 `start`、`echo probe-ok`、`app find` 均为 200，随后 `end`（`P7942_4`）返回 200。新进程执行一条 `shell` 后描述符又升至 2,095。

## 归因与同类核查

[`readSmallFile`](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L1425) 用 `Os.open` 取得描述符，交给 `FileInputStream(FileDescriptor)` 后把局部变量置为 `null`。Android 的这个构造函数不转移描述符所有权，因此关闭流后，`finally` 中的 `Os.close` 也被跳过。[Android libcore 所有权说明](https://android.googlesource.com/platform/libcore/+/6b0ec6aa3395d4799ec10063f7e96ec07f1ebfca%5E2..6b0ec6aa3395d4799ec10063f7e96ec07f1ebfca/)

[`probeShellLiveness`](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L1330) 在进程组组长无法证明仍存活时遍历 `/proc`，反复走同一个读取函数。扫描放大泄漏。描述符接近上限时，受管链无法提交可靠的终止证据，设备原语也无法正常打开文件或启动所需的子进程。

同类代码在同一 UserService 的 [输出读取](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L1152)、[命令写入](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L957)、[制品写入](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L822) 和 [停止标记写入](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L1492) 也存在。实机已测到受管链描述符和 `/proc` 描述符增长。本次未独立触发制品写入或停止标记写入，也未修改实现或重新构建。

## 超过 30 秒的命令对照

在同一 APK、重启后的 UserService（PID 19477）上通过 HTTP 建立虚拟会话，描述符基线为 2,094。派发预期自然运行 35 秒的 `sleep 35`（`Pad06b4203a10_2`），30,479 ms 后返回 HTTP 200、`outcome=executed`、`termination=timeout`、`exit_code=null`。查询原 P 返回 `operation_state=finished`，会话仍活动。

随后同会话的 `echo probe-ok`（`Pad06b4203a10_3`）在 273 ms 内正常返回 `exited/0`，`app find` 也返回 HTTP 200。描述符在长命令后为 4,856，短命令后为 6,850，进程 PID 一致。`end`（`Pad06b4203a10_5`）返回 HTTP 200、会话已结束、`cleanup.execution=confirmed`。这一次确实达到监管超时，后续工具仍可执行。两条命令都使描述符数继续增长。
