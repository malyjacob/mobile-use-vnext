# 控制 App 关于页与更新验证

涉及实机。2026-12-25，OnePlus PKR110，Android 16 / SDK 36。主代理执行全量测试、手机操作、部署和独立探针验证。本文只记录可复核的结果，不保存设备标识、截图、节点、原始响应、消息内容和密钥。

## 1. 范围和基线

分诊为取舍，先讨论交互与升级边界，再提交独立只读审阅、复检和用户确认。[提案实现结果](../proposals/implemented/control-app-about-and-updates.md#11-实现结果)列出审阅处理。实施中发现的两项设备兼容性缺陷在下文记录先失败用例、根因和复验。

| 项目 | 结果 |
| --- | --- |
| 基线 | `c8df5ff0538c1b67783b78433d9a282de0d69195`，0.93.0 / 契约 68 / versionCode 99 |
| 实现 | `e51ff90540c57a813d5ebf0615c8ce74a19aa20c`，0.94.0 / 契约 69 / versionCode 100 |
| 最终交付源码 | `2177206ed0dff753e612271e9c5df00adcba141a`，仅在上一提交的 MainActivity 增加系统返回兼容处理，两个正式产物均重建 |
| 主机 | Windows amd64，Go 1.27.1，`GOEXPERIMENT=jsonv2`，JDK 17，Android Build Tools 36.0.0，Node 24.10.0，pnpm 11.21.0 |
| 审计 | 独立只读审计 12 份 `docs/` 和双语 README，结论 clean。后一次修正未改正式文档和契约。 |

## 2. 自动化测试与反向对照

在实现提交前集中运行以下命令。引擎与非引擎分开执行，未重复运行全量脚本。返回兼容修正后单独编译并实测变更入口，重建和复核双清单。

```powershell
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
./android-control/test.ps1
./scripts/test-nonengine.ps1
./scripts/test-engine.ps1
$env:GOEXPERIMENT='jsonv2'
go vet ./...
$env:GOOS='linux'
$env:GOARCH='arm64'
$env:CGO_ENABLED='0'
go build ./...
```

- 全部通过。JVM 测试、节点适配检查与 113 项 Vitest 通过。非引擎脚本列出 20 包，其中 2 包无测试。引擎 1,207 个顶层测试名分为 16 个互斥组，默认并发，耗时 134.4 秒。实机夹具默认跳过，另按 §3 显式启动。
- 开发期间另运行 `pnpm exec tsc --noEmit` 和按「关于与更新」「Android 返回」「重复深链」「源码安全守卫」等筛选的 Vitest。前端覆盖两种主题、切页清密钥、消息深链、忙碌或失鲜时收起提示、焦点、动效和重复操作。桌面布局检查与实机观察分开，未将模拟尺寸当作其他机型的实测。
- Go 定向运行 `go test ./internal/engine ./internal/protocol ./internal/httpapi -run '^Test(Install|ControlInstall|DecodeAppSync|ControlSync|ControlPreviewContent|AppReadStop|AppFindReadFIFO|IdleControlBeat|OffsetSample|AppSyncResponse)' -count=1 -timeout 2m -v`。引入安装字段前，`TestDecodeAppSyncInstall`、`TestInstallOrderingAndIdentity` 失败，接入后通过。
- [TestControlInstallStartRace](../../internal/httpapi/install_test.go) 使用隔离账本、真实 HTTP 路由和引擎、可控设备替身，分别阻住 prepare 回复或 start 工作。安装先持有则 start 返回 `device_busy`，会话先占位则安装被拒。另测读队列、交付预留、同序重放和跨实例拒绝。该证据限于引擎裁决。
- 仅在临时副本中用 Go overlay 移除普通工作准入保护，`TestInstallBlocksWorkAfterStartPrecheck` 失败。去掉 Web 端空闲判断后，会话转为 activeIdle 的弹窗撤回用例失败。另用 JDK 17 编译临时 Java 副本，去掉下载代次相等条件后 `UpdateDownloadLogicTest.transfers` 失败，把下载完成提醒绑定到发现冷却后 `UpdatePolicyTest` 在 settling 失败。恢复保护后全量通过。故障注入不进入生产构建。
- [UpdateDownloadLogicTest](../../android-control/tests/com/mobileuse/vnext/UpdateDownloadLogicTest.java) 覆盖附件、正文、URL、大小、签名身份和传输末次取消等输入。[UpdatePolicyTest](../../android-control/tests/com/mobileuse/vnext/UpdatePolicyTest.java) 以可控时钟检查 24 小时、1,999 / 2,000 ms、回拨及安装预留超时、迟到回复、退出失败、重复交接。

## 3. 测试包自更新和会话重叠

在已有 Android 构建依赖的工作区执行以下命令。测试靶从版本源及其基线读取两个版本，用独立测试证书和包名 `com.mobileuse.vnext.updatetest`。测试源码使用真实 Web 和 Android 协调、系统任务、APK 校验及系统安装。传输数据来自测试资源，监督器与设备执行使用替身，隔离引擎运行在主机。正式包未接入这些测试入口。

```powershell
./android-control/test-target/updates/build.ps1
adb -s $serial reverse --no-rebind tcp:19581 tcp:19581
$env:GOEXPERIMENT='jsonv2'
$env:MOBILE_USE_UPDATE_FIXTURE_PORT='19581'
go test ./internal/engine -run '^TestInstallPhoneFixture$' -count=1 -timeout 30m -v
```

另一个终端用 `adb -s $serial install --no-incremental -r $olderApk` 覆盖安装构建输出中的 `older.apk`，用系统启动器打开。通过测试包私有文件 `pause-transfer`、`wrong-signer` 选择暂停和异常样本，`proof-kept` 作为数据保留标记。测试源和控制同步只访问隔离端口。以 `POST /fixture/restart` 模拟托管服务重新建立，最后调用 `POST /fixture/quit`，夹具通过并退出，耗时 893.54 秒。

| 操作与证明窗口 | 实测结果 |
| --- | --- |
| 首次启动与传输暂停 | 0.93.0 自动发现 0.94.0。用户点后台下载，传输停在 32,768 字节。用隔离引擎启动主屏测试会话，点 App 实际停止按钮，恢复传输前观察到 STOP 序号 2、revoked、安装序号 0，半包仍为 32,768 字节。取消后半包清除。 |
| 异签 APK | 使用长度及散列匹配、签名不同的测试包。App 显示校验失败，未保留 ready.apk，未进入安装器。另核对正式包与测试包签名不同。 |
| 后台完成与安装提醒 | 第二次启动测试会话，退到桌面，解除传输暂停。私有文件 ready.apk 达 531,551 字节，桌面未被覆盖，安装状态仍为 none。回 App 仍有会话时无安装弹窗。停留页面点 STOP，约 3.75 秒后观察到安装提示。选择稍后后可删除文件。精确 2 秒边界由 JVM 用例验证。 |
| 来源授权与取消 | 调整代码后同签覆盖测试旧版，再次手动检查并下载 535,647 字节。首次从来源设置返回未授权，准入仍开放，安装序号 0。仅对隔离包授权，再点安装，系统确认时安装预留已持有，准入为 device_busy。取消后原文件仍在，安装标记清除，隔离服务重建后准入恢复。另一次系统交互也返回取消，未推断厂商原因。 |
| 系统覆盖更新 | 再次点击并完成系统确认。系统包版本由 99 升到 100，名称为 0.94.0，私有标记仍在。升级后暴露的遗留任务见下节。 |

## 4. 两项实机回归

### 4.1 系统已装新版，仍有原安装任务

复现时系统显示安装完成，包管理器已返回 0.94.0。首次重新打开显示「安装待确认」，手动重查无变化，后台意图为真，隔离服务一直无法准入。系统保留本应用已提交但未终结的原任务。

修复前 `UpdateInstaller.java:329–335` 仅取消未提交或用户主动要求取消的会话，复查时仍把上述任务视作待确认。查遍同类路径，只有恢复逻辑枚举 `getMySessions`，另一处 abandon 仅用于提交前失败的暂存。[UpdatePolicyTest](../../android-control/tests/com/mobileuse/vnext/UpdatePolicyTest.java) 在旧判据先报 `OEM retained session after update`，修复后通过。现在 [UpdateLease.abandonSession](../../android-control/app/src/main/java/com/mobileuse/vnext/UpdateLease.java) 在已验签且本机版本达到已知目标时允许清理自己匹配的任务，[UpdateInstaller.recover](../../android-control/app/src/main/java/com/mobileuse/vnext/UpdateInstaller.java) 再查系统列表。状态未知或任务仍在时继续暂停。

以同测试签名覆盖同一版本的修正版，在启动前核对原任务仍属活跃、原标记仍存在。重新打开后该任务转入历史，旧 APK 和安装标记清除，数据标记保留，控制同步新鲜、准入恢复。该复验复用了真实遗留现场，没有降级或清库。完整自更新和修复后恢复分两步取证。

### 4.2 系统返回从关于页直接退到桌面

`e51ff90` 的 [MainActivity.java:607–615](../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L607) 仅注册预测式返回。Web 端请求接管且原生执行了注册，窗口中仍只有系统默认回调。按键和侧滑分别复现一次直接退桌面。隔离包临时计数确认提高注册优先级也没有接管，两次操作各到达旧 `onBackPressed` 一次。该诊断只在临时隔离构建中使用。

`2177206` 增加旧入口兼容，沿用同一回调生效条件。复核抽屉、消息和弹窗都走 Web 内部层级，原生确认、兜底界面、退后台和首页无可返回层时由系统处理。未改变原优先级。隔离包和最终正式包上，进入关于后，按键和侧滑都返回首页，首页再次返回正常退场。页面内返回和主题切换另做目视核对，恢复原自动主题。

以下为保留的复现步骤，坐标只适用于该台设备的 1264 × 2780 竖屏和当时布局。每次从已确认的首页开始，先人工核对标题位置。旧版在第一次返回后失去前台，修正后两种方式均通过。

```powershell
function Test-AboutBack([string]$package,[switch]$Gesture) {
    function Confirm-ControlFocus {
        $top = adb -s $serial shell dumpsys activity activities | Select-String 'topResumedActivity=' | Select-Object -First 1
        return ($top -and ($top.Line.Contains("$package/com.mobileuse.vnext.MainActivity") -or $top.Line.Contains("$package/.MainActivity")))
    }
    if (!(Confirm-ControlFocus)) { throw 'Open the control home page first' }
    adb -s $serial shell input tap 365 222
    Start-Sleep -Milliseconds 700
    if (!(Confirm-ControlFocus)) { throw 'Lost focus before Back' }
    if ($Gesture) { adb -s $serial shell input swipe 1 1470 385 1470 270 }
    else { adb -s $serial shell input keyevent KEYCODE_BACK }
    Start-Sleep -Milliseconds 800
    if (!(Confirm-ControlFocus)) { throw 'Back left the app' }
    adb -s $serial shell input keyevent KEYCODE_BACK
    Start-Sleep -Milliseconds 800
    if (Confirm-ControlFocus) { throw 'Home intercepted Back' }
    'PASS'
}
Test-AboutBack com.mobileuse.vnext
# 重新打开首页
Test-AboutBack com.mobileuse.vnext -Gesture
```

## 5. 正式交付与独立验收

初次在 `e51ff90` 上构建、核验并覆盖原 0.93.0。在首次实测发现系统返回问题后，从干净的 `2177206` 再构建和核验，按同一流程同签覆盖。每次都在手机部署前完成两份清单比对。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
adb devices -l
adb forward --list
adb -s $serial shell pm path com.mobileuse.vnext
adb -s $serial shell dumpsys package com.mobileuse.vnext
adb -s $serial install --no-incremental -r build/release/control.apk
adb -s $serial shell monkey -p com.mobileuse.vnext -c android.intent.category.LAUNCHER 1
```

- 已用 `apksigner verify --print-certs` 核对已装 APK 证书，确认与清单相同。覆盖前核对会话结束、无工作，使用 App 关闭后台，复核两个端口均停止响应。安装后抽取版本和首次安装时间，手机 `base.apk` SHA-256 与交付文件一致，首次安装时间未改变，原密钥认证成功，消息数仍为 51，预览开关保留。未卸载或清除正式 App。
- 初次打开自动检查显示「已是最新版本」。关闭自动检查后手动点击，观察到「正在检查更新」转为「已是最新版本」，随后重新开启。主机调用 `GET https://api.github.com/repos/malyjacob/mobile-use-vnext/releases/latest`，当时返回正式版本 v0.93.0。本机较新，没有降级提示。核对浅色和深色 Zinc 关于页、版本、构建号及契约。最终包再次手动检查并确认自动检查已开启。
- 最终 APK 为 `build/release/control.apk`，24,890,760 字节，SHA-256 为 `1c55012375155b5ef4793c4791f47a13479562a12e16a5726e08b284040ce6b7`。Windows `build/mcp-probe.exe` 的 SHA-256 从 `8c6a8a13…` 变为 `3af1b9057425a4877d120dda4edbb19e60965811d84b020f9e6b55fce432417e`。两份清单均为契约 69、同一交付提交、14 工具，目录指纹 `94606974369ffd4e0ed1d4ea37135735bf98275f3e2ee959f198c916f07ee7a8`。

### Windows 独立进程

保留原有 18881 和 18883 转发。另建两个临时转发，在调用 API 和探针前核对设备型号、序列归属与目标端口。按 [AGENTS.md](../../AGENTS.md) 第 26 条优先读取用户级 OnePlus 测试变量，配置仅写在仓库外的临时文件，命令行只传路径。

```powershell
adb -s $serial forward --no-rebind tcp:19881 tcp:18880
adb -s $serial forward --no-rebind tcp:19883 tcp:18882
adb forward --list
./build/mcp-probe.exe -transport http-remote -config $tempFile -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
```

`/health` 返回 ok、0.94.0 和 69，认证 status 允许启动，匿名 MCP 返回 401。独立探针退出码 0、`RESULT PASS`，在线工具名称、说明和 schema 通过，双清单均匹配。虚拟屏 start 为 active，end 为 executed，当次 end 回执的物理收尾为 pending。另以手机 API 启动真实虚拟屏会话，看到预览待命，进入关于并发起手动检查，通过底部「停止操作」停止。约 2 秒后查询为 ended、cleanup complete、can_start true。实际交付前和结束时均为虚拟屏，主屏共享场景使用 §3 的隔离引擎。未改外部 Agent 配置或代其重连。

## 6. 清理与验证边界

- 在 finally 中移除独立探针配置和两个临时转发，确认不存在。隔离引擎已退出，撤销测试反向转发。仅卸载本次新增的 `com.mobileuse.vnext.updatetest`。复核包列表、活跃安装任务、手机 Download 和 ADB 临时目录，未发现本次测试包残留。Windows 将 6 个测试构建目录及诊断、反向测试、临时签名目录共 10 个移入回收站，包含 42 个测试 APK。工作区保留正式产物、测试源码及回归用例。
- 未执行从一个已公开正式版直接自更新到另一个已公开正式版。基线没有更新入口，线上没有比本机更高的版本。未发布测试 Release，未更改正式信任根或降低版本。隔离靶两个版本共用新控制契约，不能证明旧契约客户端已切换。系统安装用例没有把生产双进程和生产网络下载同时连成一次正式升级。
- 未在真机逐项制造磁盘耗尽、真实网络限流、损坏所有安装记录、双进程只退出一个或所有生命周期交错，以保护现有配对和运行环境。部分输入、丢失与迟到回执由合成测试覆盖，未把所有场景的系统 commit 次数作为实测结果。签名拒绝以隔离异签 APK、正式与测试证书区分及身份单测为据，未尝试相互覆盖不同包名的应用。
