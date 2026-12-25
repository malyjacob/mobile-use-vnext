# 虚拟屏待命画面与空闲复核验证

2026-12-25 · OnePlus PKR110 实机验证 · [归档提案](../proposals/implemented/virtual-preview-standby.md) · [控制协议](../../docs/control-protocol.md#预览画布的内容状态)

| 项目 | 结果 |
| --- | --- |
| 实现提交 | `bbb9493143e55536fb9392ac79b98a87f5c9d49a`，正式包首帧修正 `60c1b5ea88df57e27dc524cb2fdedecdf30c259d` |
| 实现边界 | B 复用提交观察，C3 只在预览可见且设备空闲时复核前台。原生画布处理待命、异常和实况。共同契约 68，工具目录与业务参数不变 |
| 手机 | OnePlus PKR110，Android 16，竖屏 1264×2780，560 dpi。签名一致、保数据覆盖安装，服务与手机 HTTP MCP 使用原配对 |
| 实测 | 小窗、全屏各 3 次无人操作自退均在 3 秒内见待命标题。正常请求 40 个计时样本无错误或 busy。普通工作、STOP 与读取实际重叠见 §5 |
| 限制 | 冷启动空屏观察偶见约 5 秒。此时可短暂显示异常。旧版残影未在此机稳定复现。未测其他 ROM，不给出续航结论 |

## 1. 基线和复现

主代理在 Windows、PowerShell、Go 1.27.1、`GOEXPERIMENT=jsonv2`、JDK 17、Android SDK 37.0 / build-tools 36.0.0 下执行全套测试与设备交付。工作树基线为 `c1195acfb904bfeae5db89b73818f8e06de26aca`。手机原装 `0.92.0 / 67 / 98` 对应上次发行实现 `564e8ca`，在机 APK SHA-256 与原清单一致，为 `466c5e64b8314f958e837ea135a0532d5128c6de0e300d6a38fb56b7c7d552c1`。

实机先核对设备厂商、型号、包名、证书、转发和悬浮权限。前后皆用同一隔离靶 `com.mobileuse.probe/.PreviewFixtureActivity`。亮度 1428，三项系统动画比例均为 1.0，电量约 95%，基线电池温度 26.6 °C，末次性能对照 27.9 °C。始终用同一主机经回环转发请求手机 HTTP。密钥仅从对应设备的用户级环境变量读取，缺省才回退进程变量。未保存密钥、截图、节点树或原始响应到仓库。

```powershell
adb -s $serial shell getprop ro.product.manufacturer
adb -s $serial shell getprop ro.product.model
adb forward --list
./scripts/build-probe.ps1 -Isolated
adb -s $serial install --no-incremental -r android-control/build-probe/test-target/probe.apk
```

隔离靶为 119258 字节，设备与磁盘 SHA-256 均为 `38c10954d645ad38933ed33b6f1be09b43e26a1ad5a1ffc4e934647b28990cdb`，未装入控制 APK。在空虚拟屏上先 `start`，再 `app.open` 靶包。测试时通过 `/api/shell` 用当前虚拟显示 ID 执行以下固定场景，随后观察一次。0 表示不定时退出，纯黑场景用 `black=true`。

```text
am start -W --display <id> -f 0x10008000 -n com.mobileuse.probe/.PreviewFixtureActivity --ei exit_ms <ms> --ez black false
```

旧包小窗首次显示黑框，静态页正常。按 BACK 取得 `fg=none` 后、定时自退后，目标显示任务数均为 0，小窗回到黑框。用户报告的旧应用页残留未稳定复现。基线两端仅按显示存在性展示纹理，渲染器可重画缓存，证据见[提案 §1.2](../proposals/implemented/virtual-preview-standby.md#12-证据链)。此项按体验与契约取舍实施。

## 2. 回归、审查和首帧修正

- 同步解码、引擎初始快照和小窗布局的新增用例均先失败。分别见 [协议测试](../../internal/protocol/preview_content_test.go)、[引擎测试](../../internal/engine/preview_content_test.go)、[布局测试](../../android-control/tests/com/mobileuse/vnext/PreviewOverlayLayoutTest.java)。配套 HTTP 用例覆盖错型、缺少可见期、无匹配会话、旧契约拒绝及跨版 STOP。
- B 与 C3 覆盖空根、真实窗口、过期证据、帧与读取交叠、工作预留、FIFO、取消、同代次限速、清理及撤权。用 Go 临时 overlay 将最终身份重验换成只查空闲，两次读取与 find 重叠的用例都因迟到提交而失败。临时将帧门改成只要求正时刻，JVM 的旧缓存用例失败。还原后通过。
- 共享合成样例覆盖前台解析。定向 Go 测试确认正常采集仍各一次 hierarchy 与 foreground，私有短读阻塞期间普通 Tap 先完成。JVM 回环实测卡住预览时原 8 条普通连接全部在解除阻塞前收到应答。覆盖超时、断开、重定向、截断、厂商异常、大小上限与单个 Binder 在途。
- 采纳独立审查两项建议。厂商可见任务缺少星号时不应报空，先红的 VendorTask、TaskRecord 用例改为要求 unknown。连续空屏边界推进时仅展示本拍最终状态，避免每次观察重播淡入。首个隔离编译发现 Host 仍调用单参数清槽，保留原关闭入口并核实所有调用方。独立文档审计指出接口摘要遗漏预览字段，补齐并交原审计者复检，12 份正式文档结论 clean。

主代理集中执行以下命令，三套均通过。非引擎约 37.2 秒，引擎 1201 个顶层用例分 16 组约 134.3 秒，Android 约 14.5 秒，含 91 个 Web 用例。

```powershell
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
$env:GOEXPERIMENT='jsonv2'
go run ./scripts/toolcatalog
go test ./internal/protocol ./internal/httpapi -run 'PreviewContent' -count=1
./scripts/test-nonengine.ps1
./scripts/test-engine.ps1
./android-control/test.ps1
```

### 首次正式包在旧图封盖后重开静态页

在 `bbb9493` 上执行静态靶 → BACK → 空屏观察及 snap → 重开静态靶，只给一帧时可停在「预览异常」。在独立测试副本 `a492423` 仅显示绑定的计数及时间差，实机复现为前台 present、源帧晚于边界、已交换、仅一次更新回调，回调时纹理时间戳为 0，随后同一纹理已为正。根因是该提交 `PreviewCanvas.java:140` 在唯一更新回调丢弃零戳。全屏和小窗共用此入口，另一个空回调只属于正在回收的旧输出。GL 静态帧判重符合预期，不能伪造新源帧。

在原有门限下加入 [delayedTextureTimestamp](../../android-control/tests/com/mobileuse/vnext/PreviewContentTest.java)，先见 `static frame latched after its only callback` 失败。修正后检查同一绑定、真实更新、时间戳、交换和空屏边界，下一帧复核一次，后续复用已有同步。无更新仅时间戳变正、更新后仍为零、旧输出迟到均不可揭盖。定向 javac / java 及 `./android-control/test.ps1 -SkipWeb` 通过。该修正只动 Java 与 JVM 用例，Go 和 Web 沿用上文测试。重新构建双端，用 `60c1b5e` 复验下文实机场景。

## 3. 正式构建与交付

两次实现提交均在干净树上运行以下构建与核验，正式交付取最后一次。版本冻结基线 `c1195ac`，两份清单的实际源码为 `60c1b5ea88df57e27dc524cb2fdedecdf30c259d`。发行 `0.93.0`，契约 `68`，versionCode `99`。工具目录 14 项，指纹 `94606974369ffd4e0ed1d4ea37135735bf98275f3e2ee959f198c916f07ee7a8` 保持一致。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
adb -s $serial install --no-incremental -r build/release/control.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell pm path com.mobileuse.vnext
adb -s $serial shell sha256sum $installedApk
adb -s $serial pull $installedApk "$scratch/official.apk"
& "D:\Android\Sdk\build-tools\36.0.0\apksigner.bat" verify --print-certs "$scratch/official.apk"
```

| 交付 | 字节 | SHA-256 |
| --- | ---: | --- |
| 手机单 APK，含手机 HTTP MCP | 24857992 | `a1ad75172eb86134d287792207acf774504d4aa576747d3e34466eccb036ee47` |
| Windows `build/mcp-probe.exe` | 10709504 | `8c6a8a13de0f78ae4fc723ced8116ef7efc70f42086b2bf88ecd3ca619587750` |

手机在机哈希与最终清单相同，证书 SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7` 与原包一致，首次安装时间维持 2026-12-03 08:13:48。无卸载、清库或重新配对。原密钥访问成功，预览开关、主题和小窗宽度均恢复。最终服务无隔离计时响应头，健康检查为 0.93.0，结束后 `can_start=true`。

核对已有转发确属这台 OnePlus，主机 18881 → 手机 18880、18883 → 18882。复用现有转发，未抢占端口。Windows 探针已在磁盘替换，再启动独立进程，临时配置存仓库外，退出时确认其临时目录已删除。

```powershell
./build/mcp-probe.exe -transport http-remote -config $privateConfig -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
```

退出码 0，`RESULT PASS`。包含手机服务和 MCP 目录核对、工具投影、图像、等待、输入、结束与取消。未改依赖 Agent 的配置或代其重连，独立进程结果不证明依赖方已经切换。

## 4. 两种预览的实机结果

### 使用和恢复

- 正式包的全屏和小窗均可从准备进入待命，有效显示保留停止入口。浅色、深色、窄至 96 dp 的小窗均能读到标题。切换窗口、收起预览让应用自行退出、重开确认待命，检查点未见旧图或旧轨迹重现。实机检查用离散采样，没有连续逐帧排除极短闪回。
- 空屏观察只有一个根，根无子节点。待命时 `snap` 的 466×1024 JPEG 三通道极值均为 0。受控纯黑页保持前台超过 3 秒，实况为黑色，未误盖待命。靶页上打开系统设置，目标屏任务数为 2，BACK 返回测试包。切换 HudFixtureActivity 的 `orientation=landscape` 和 `portrait`，观察 rotation 分别为 1 和 0，小窗跟随宽高，全屏满幅。重开静态页后 BACK 取得 none 并回空。
- 全屏待命点击停止后显示「虚拟屏已关闭」。在受控静态页执行 `adb -s $serial shell am force-stop com.mobileuse.vnext` 验证失联，健康检查断开。重新打开 MainActivity，原密钥可用，重新启动会话后空屏不显示先前页面。此测试覆盖进程中断和重建，控制失鲜而进程仍在的分支由 JVM 用例覆盖。
- 有慢启动样本。全屏新会话约 0.66～4 秒为准备中，4.67 秒采到「预览暂不可用」，首观察随 start 在 5338.1 ms 返回，6 秒采到待命。关闭实时预览、重新启动控制 App 后，start 为 5369.9 ms，随后空屏 observe 为 5039.4 ms。重新启用预览时下一次 start 为 540.6 ms。冷启动慢路径在关闭预览时也能复现，未确定底层原因。保留已确认的激活后 3 秒提示上限，不将首次采集与自退恢复混算。

### 无工具调用时定时退出

靶页面设置 `exit_ms` 后只在初始阶段做一次观察确认前台，稳定展示至待命标题出现之间没有工具请求。主机从同一台设备运行 `adb exec-out` 读取 `/proc/uptime`、`screencap -p` 及再次读取 uptime。检查实况色块、浅色背景与标题区域的深色文字，事后核对目标显示任务数和恢复活动均为 0。表中时间均为同机开机毫秒。

取「发启动命令前的 uptime + 定时长度」为最早可能退出请求，比实际调用 finishAndRemoveTask 更早。取首次看到标题的一次采屏结束时间，另加 10 ms 读数余量。区间包含启动开销、退出调度、真正移窗、采样与传输开销，是恢复延迟的保守上界。未把靶的退出请求当作窗已消失。

| 画布 | 定时 ms | 最早退出 ms | 标题采屏结束 ms | 上界 ms |
| --- | ---: | ---: | ---: | ---: |
| 小窗 | 3090 | 2372625230 | 2372627740 | 2520 |
| 小窗 | 3800 | 2372631810 | 2372633900 | 2100 |
| 小窗 | 4700 | 2372638840 | 2372639660 | 830 |
| 全屏 | 3090 | 2372583900 | 2372586530 | 2640 |
| 全屏 | 3800 | 2372590570 | 2372592480 | 1920 |
| 全屏 | 4700 | 2372597410 | 2372598640 | 1240 |

六次有效样本均低于 3000 ms。3090 ms 组针对初次观察后约 2 秒的读取刚完成便退出的相位。隔离计数包同场景 3120 ms 定时，上界 2490 ms，最近三次派发包括单读和后续双读，最后一次读取起点 2371948067。按 2 秒周期及 120 ms 间隔回推，最早退出时刻 2371946160 约在单读后 0.2 秒。正式包没有计时标记，未单独测量每次物理采样的相位。

同时保留两组异常。初版正式包有静态页未出画，未进入稳定展示条件，按 §2 修复。末版首组小窗因实际位置移动，旧标题区域计数三次均为 0，检测器到 4180、4140、4300 ms 才超时退出。三次末帧均已显示待命，不能据此判定首次出现时刻。按实际标题位置修正测量区域，固定相同定时长度重新完整采集，结果见表。没有剔除有效的慢样本。

## 5. 操作延迟、抢占与开销

### 相同设备和静态页

主机 Python requests 连接复用，使用单调高精度时钟，计请求发起至收齐响应。预览可见、同一静态靶、同页 ESCAPE 按键。各预热 3 次后取 20 次，中位数与最近秩 p95 单位 ms。两版正式包都列出，未合并不同提交样本。

| 入口 | 0.92.0 中位 / p95 | bbb9493 中位 / p95 | 60c1b5e 中位 / p95 | 末版相对基线 | 错误 / 新增 busy |
| --- | ---: | ---: | ---: | ---: | ---: |
| observe(full) | 23.85 / 52.4 | 27.45 / 37.9 | 24.45 / 34.9 | +0.60 / −17.5 | 0 / 0 |
| act(key ESCAPE) | 532.15 / 541.9 | 534.60 / 553.3 | 530.15 / 544.1 | −2.00 / +2.2 | 0 / 0 |

两次均在提案警戒线内。末版按键最长样本 670.8 ms，未排除。样本只覆盖指定场景，不能推导所有应用的性能。B 在采集原证据时读本机时钟，提交时投影，不增加普通操作的设备往返。

### 确认真实重叠

在同仓库隔离 worktree 构建带测试计数的签名包，先核验清单再覆盖。仅该副本记录单调毫秒和计数，在专用实际读取线程中加入延迟，测试后移除设备侧临时标记。与 `bbb9493` 的差异仅为计时与测试控制。末次正式包修正只动画布回调，未改变引擎与读取路径。以下为隔离提交 `4964725` 的 145 ms 延迟样本。所有时刻均为 CLOCK_BOOTTIME / elapsedRealtime 毫秒。

| 入口 | Go 发起 | 专用读取进入 | 请求到达 | 取得位置或撤权完成 | 专用读取退出 | 结果 |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| observe(full) | 2371867804 | 2371867809 | 2371867821 | 2371867822 | 2371867954 | HTTP 200，完整观察 33.4 ms，迟到提交 0 |
| 小窗停止 | 2371869839 | 2371869843 | 2371869910 | 2371869935 | 2371869988 | 2371869936 返回处理结果，到达至处理完成 26 ms，迟到提交 0 |

小窗通过真实按钮触发，记录独立 STOP 与携带 stop_pending 同步中先到的一次。首个隔离副本 `adc1b87` 的普通观察也在读退出前完成，40.9 ms。其停止时间被稍后送达的确认覆盖，无法还原到达顺序，故修正记录点后重新取证。测试卡住的是专用读取线程，取消时可在实际 Binder 调用前退出，不能据此推断系统已派发命令被撤回。

### 每种状态 60 秒

用 `adb shell ps -A -o PID,PPID,NAME` 区分控制 App、Go 设备服务、u2 和 Shizuku UserService。两端分别读取 `/proc/<pid>/stat` 第 14、15 项之和，实机 `getconf CLK_TCK` 为 100。下表各进程列依次为这四者的 CPU 秒数。帧数来自 `dumpsys gfxinfo com.mobileuse.vnext` 的增量，覆盖整个控制 App，不能等同于虚拟屏源帧。

| 场景 | 基线 CPU 秒 | 隔离包 CPU 秒 | 基线帧 / 卡顿 | 隔离包帧 / 卡顿 | 隔离包 C3 派发 |
| --- | --- | --- | ---: | ---: | ---: |
| 静态应用，60.2 s | 1.98 / 1.93 / 0.02 / 0.05 | 2.10 / 1.74 / 0.33 / 0.05 | 0 / 0 | 0 / 0 | 31 |
| 连续按键，60.3 / 60.6 s | 30.55 / 6.03 / 0.91 / 1.10 | 30.56 / 5.46 / 0.99 / 1.13 | 12384 / 97 | 12465 / 100 | 0 |
| 稳定空屏，60.2 s | 1.99 / 2.03 / 0.02 / 0.05 | 3.98 / 1.54 / 0.02 / 0.05 | 0 / 0 | 468 / 0 | 0 |
| 已隐藏，60.2 s | 0.61 / 0.51 / 0.03 / 0.04 | 0.53 / 0.49 / 0.02 / 0.05 | 0 / 0 | 0 / 0 | 0 |

基线无 C3，连续操作分别完成 111 与 112 个按键。静态、连续、隐藏为 `adc1b87` 的计数，静态 31 次均返回明确结果，跨采样两端的窗口略大于 60 秒。该版空屏光标跟随屏幕刷新，CPU 为 15.72 / 1.14 / 0.01 / 0.03，7067 帧、2 卡顿、0 次读取。将光标降到约 8 Hz 后在 `4964725` 复测空屏得到表内值。相较旧版黑底，待命动画仍多消耗控制 App 约 1.99 CPU 秒/分钟。没有可靠的整机功耗证据。
