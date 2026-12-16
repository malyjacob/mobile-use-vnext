# Agent 消息横幅验证

涉及实机。2026-12-16，主代理执行。实现提交 `7762997c54a70a3f7ed8bbbf5800fc5361531ab6`，发行 0.70.0，契约 52，versionCode 73。[归档提案](../proposals/implemented/agent-message-banner/README.md)。

## 环境与检查

Windows，PowerShell，Go 1.27.1 / jsonv2，JDK 17，Android SDK 37.0 / Build Tools 36.0.0，OnePlus PKR110（API 36，1264 × 2780，560 dpi）。使用 USB ADB 和既有回环转发，无新增远端连接。

- 在 `android-control/web` 运行 `./node_modules/.bin/vitest.cmd run -t '消息弹窗开关'`，原界面失败于找不到消息弹窗按钮。接线后在仓库根运行 `./android-control/test.ps1`，25 项 JVM、TypeScript、Vitest 91 项通过。覆盖新保存、失败重试、重投、已读与淘汰过滤、独立通知、八项上限、过期回调、期限、避让、快照及开关。另用 aapt2 compile/link 和 javac --release 8 检查资源与源码。
- `pwsh -NoProfile -File scripts/test-engine.ps1` 960 个顶层用例、16 组通过，108.5 秒。并行运行的 `pwsh -NoProfile -File scripts/test-nonengine.ps1` 在工作区失败。失败包均来自被 Git 忽略的 `build/`（旧实验 Go 文件和 `ref-bench-old` 中缺失依赖的源码），项目包未报错。保留现场，用 `git checkout-index --all --prefix=<临时目录>/` 导出本次暂存树，在该树执行同一非引擎脚本，17 包通过。未重跑引擎。
- 按用户要求免提案与实现审查。独立只读正式文档审计指出控制协议漏列首页摘要、快速入门把列表入口写成直达详情。依据 Home.tsx 的调用与渲染采纳两项，复检 8 份正式文档 clean。

## 发布与独立验证

以下命令在干净实现提交上执行。私有探针配置位于仓库外，命令以占位符替换实际路径。

~~~powershell
./scripts/generate-version.ps1
./scripts/build-release.ps1
./scripts/build-host-tools.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1 -VerifyOnly
Get-FileHash build/release/control.apk,build/mcp-probe.exe
adb forward --list
adb install -r build/release/control.apk
adb shell am start -W -n com.mobileuse.vnext/.MainActivity
adb shell dumpsys package com.mobileuse.vnext
./build/mcp-probe.exe -transport http-remote -config '<私有配置>' -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
~~~

版本生成在实现提交前执行。两份清单 PASS，源码一致，14 工具指纹一致。

| 交付 | 结果 |
| --- | --- |
| 手机单 APK | 23547272 B，SHA-256 `634a2d234299fa8577feaf83bbdc07d45a6cbe19be7a6edc7e9fd7a9c8397cf4`。从 0.69.0/72 同签名覆盖成功，未清库、未卸载。旧消息仍在，原有效密钥可用，App 显示 0.70.0/52，系统报告 versionCode 73。 |
| 服务 | 原有旧临时配置只读 status 返回 401。改用用户提供的有效密钥，安装前 status 显示上次会话 ended 且 can_start=true。安装后 GET /health 为 ok、0.70.0/52，POST /api/status 的 can_start=true。未轮换密钥，已删除本次临时私有配置。 |
| Windows 磁盘 | 替换 `build/mcp-probe.exe`，10150912 B，SHA-256 `d6be671e37a85cd57d2bb9847ef0910b1515ead1ff014d961617394d5c285559`，与主机清单一致。 |
| 独立进程 | 沿用 18881→18880、18883→18882 转发，独立 http-remote 探针 RESULT PASS，三协议、14 工具与旧版会话删除及复用检查通过。未修改既有转发。 |
| 依赖方 | Agent 配置和重连由用户处理，未验证宿主切换。 |

## 实机闭环

用 Python urllib 通过服务转发端口调用 `POST /api/notify`，每次使用独立 P、契约 52 和合成文本。返回 executed、pending，随后以 `adb shell dumpsys window windows` 的窗口名采样、`adb exec-out screencap -p` 内存目视检查和 `adb shell input tap/swipe` 操作交叉核对。未保存截图、树、消息正文或原始响应。窗口存在时间是采样近似值，不能代表逐帧绘制时间。实际产生 12 条合成消息，保留本机消息与已读状态，未操作全部已读。

| 场景 | 实测 |
| --- | --- |
| 深色、其他应用前台 | 系统设置保持焦点，横幅在贴边把手下方，长消息四行省略，蓝线可见。一次调用至检测窗口约 0.50 秒，可见约 8.00 秒，收起后仍未读。短消息高度缩小，点击后详情 ID 与返回 ID 一致，仅该条已读。 |
| 开关与重启 | 关闭后新消息只进入列表，无横幅。执行 `adb shell am force-stop com.mobileuse.vnext`，重新启动后仍关闭。重开未补弹。 |
| 浅色与连续消息 | 连发两条按序出现，点 × 后切到第二条，上滑关闭。两条均未读。通过首页主题按钮切换并恢复深色。 |
| 频道独立 | 从 `android.settings.CHANNEL_NOTIFICATION_SETTINGS` 暂时关闭 agent-messages，控制通知保持开启，仍能看到自定义横幅。已恢复消息频道。 |
| 旋转 | 展示中运行 `adb shell wm user-rotation lock 1` 后恢复 `lock 0`，横屏仍可见，总计约 8.16 秒。 |
| 无悬浮权限 | `adb shell cmd appops set com.mobileuse.vnext SYSTEM_ALERT_WINDOW ignore` 后开关保留开启并显示授权提示，消息进入列表，无窗口。用同命令设回 allow 并核对。 |
| 熄屏和锁屏 | 展示中执行 `adb shell input keyevent KEYCODE_SLEEP`，从检测到窗口至撤窗约 0.84 秒（含主动等待）。锁屏后再次投递未检测到窗口，KEYCODE_WAKEUP 后安全锁屏仍无横幅。未绕过解锁。 |

实机未切换主屏共享，避免改变交互授权。没有人为制造窗口挂载失败、导航失败、存储故障或系统资源耗尽。未单独量测展示中主题热切换、面板拖动重叠或超过 8 条的实机突发。队列上限和过期回调由 JVM 检查。消息闭环使用 HTTP，手机 HTTP MCP 单独由探针验收。
