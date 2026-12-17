# 编辑器来源、写入与提交复核验证

涉及实机。2026-12-18，主代理执行，基线 `e2b8827`，实现 `dbd9c2bbfba3d4d2bc81b0c018d7ee0909d85d04`，见[归档提案](../proposals/implemented/text-source-identity-and-write-evidence.md)。Windows、PowerShell 7、Go 1.27.1（jsonv2）、JDK 17、OnePlus PKR110 Android 16/API 36 虚拟屏、小红书 9.20.0。固定 u2.jar SHA-256 为 `28361193de3d13303543c13bdcaaace7e6decabfa4e68e6fbdfc35fffe1406a3`，未修改。

## 1. 归因与反例

现行契约取舍。旧版 `internal/engine/act.go:2524–2555,2628` 在过滤焦点前要求唯一锚点，重复资源名无法识别标题和正文。旧版 `internal/engine/text_submit.go:19–72,352–391` 按展示值确认，边界变化后重绑也要求全文相等。旧版 `text_submit.go:545` 的按钮分支重验按钮但没有独立读编辑器。核查 ref、委托框、过滤背景的坐标路径、两种提交、撤权冻结、状态投影和探针。提案 §1 的独立诊断与下面的正式 APK 测试分开。

- 改动前 `GOEXPERIMENT=jsonv2 go test ./internal/engine -count=1 -run '^TestTextSubmitRefClearedBeforeTap$'` 先红。置空后仍 executed，按钮 1 次，写入 1 次。修改后 partial，按钮及 ENTER 均 0 次。来源绑定与 RPC 也由协作作者先执行针对性反例。
- 同机 0.76.0 复测搜索，首次写入 188 ms 返回 readback_unavailable，含空格及非 BMP 的替换 450 ms 返回 readback_mismatch。旧版诊断页普通框 ENTER 成功，HTTP 584 ms，编辑器回调距写入 29 ms。加工展示框 HTTP 349 ms，返回不匹配、实际文字完整，无提交。
- 引擎脚本覆盖无来源拒绝、多解、焦点冲突、换窗换代、选区冲突、仅被动、主动、恢复失败、撤权及两种提交。可控时钟见 `TestTextSourceClock`，无冲突精确初值用时 0，三次退避合计 270 ms，阻塞读回 1000 ms 截止，原期限 200 ms 时不续期，晚到改写在提交复核时被拒绝。单测核对快路径自动提交只额外读取一次。

## 2. 工程验证

```powershell
./scripts/generate-version.ps1
pwsh -NoProfile -File android-control/test.ps1 -SkipWeb
pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
git diff --cached --check
git checkout-index -a --prefix="<仓库外临时目录>/src/"
```

首次 JVM 通过，含来源参数、事件时序与 XML。非引擎脚本误收被 Git 忽略的 build 下历史诊断包，同时发现 Skill 摘要过期。引擎 G3a 的 TestLayerRefSubmitDispatch 没有模拟新增的提交前读回。补齐夹具、同步摘要并增加选区说明断言后，在上述暂存区导出的源码上各复验一次两份 Go 脚本。非引擎 18 包通过，1028 个顶层引擎用例分 16 组全部通过（135.6 s）。保留原工作区既有诊断源码，因此直接在含这些文件的目录执行非引擎脚本仍会收集它们。未改 Web 或 eval 行为，未单独跑前端及 eval 测试。正式文档独立只读审计三项全部采纳，复检 Clean。

## 3. 构建、部署与独立探针

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
adb devices
adb forward --list
adb -s $serial shell getprop ro.product.model
adb -s $serial install --no-incremental -r build/release/control.apk
adb -s $serial shell am start -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell pm path com.mobileuse.vnext
adb -s $serial shell sha256sum $path
adb -s $serial shell dumpsys package com.mobileuse.vnext
Invoke-RestMethod http://127.0.0.1:18881/health
./build/mcp-probe.exe -transport http-remote -config $file -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

- 两份清单核验 PASS，来源均为上述干净实现提交。0.77.0 / 57 / 81，14 工具指纹 `3459defc1cecb9056132e45dbe4657abf6be6163b6aa29d2e52fbff4d969731f`。
- 签名证书 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。含手机 HTTP MCP 的单 APK 23,825,800 B，手机安装文件与本地 SHA-256 同为 `9b2f1b56883d69b7e5588e4f13abbc914735d51a42476a4c061ae387060233c9`。覆盖前后 firstInstallTime 均为 2026-12-03 08:13:48，配对仍可用，health 返回 0.77.0 / 57。
- Windows 磁盘探针 10,223,104 B，SHA-256 `f215458c37ffc1a0e19b6aeca22ac871ee6b95b2a06fc0af8b23cec7a2fb0b53`。核对同一 OnePlus 的既有双转发 18881→18880、18883→18882 后独立进程验证。临时配置的删除时关闭模式与探针读共享冲突，首次 config_unreadable，改用仓库外独立配置、finally 删除后 RESULT PASS。三协议发现、双清单、14 工具、虚屏会话、动作、观察、取消及结束通过。未代切依赖 Agent、未改宿主 Skill 副本。

## 4. 正式服务实测

使用 PowerShell Invoke-WebRequest 对转发服务调用 status、start、app(open)、observe(full)、act、end，按当前契约和最新 O 逐步操作。只对无权限临时页使用 `adb shell run-as dev.local.edittrial cat files/result` 取编辑器内部分类、次数和单调时钟。该页在仓库外用 javac、jar、d8、aapt2、zipalign、apksigner 构建，以 `adb install --no-incremental -r` 安装。以下均为单次样本，HTTP 耗时包含动作后观察，不能直接当作确认等待时间。

### 小红书

- 搜索首次写入 750 ms，首尾空格和 Emoji 替换 895 ms，带展示前缀的原文 835 ms，清空 487 ms，自动搜索 995 ms，均 executed。自动搜索写入和提交分别 executed，结果页显示目标查询。无障碍展示仍可能裁剪，未从第三方应用私有存储核对全文。
- 写想法预览进入发布编辑页，标题、正文各用未聚焦和已聚焦 ref 写一次。4/4 均为目标获得焦点且值精确，另一框不变。依次 714、400、877、500 ms。25 位数字保留，25 和 120 个汉字均截至 20，均 readback_mismatch，无补写或提交。未发布笔记。
- 正式发行服务未对外公开每次内部读回和成功聚焦点击次数，未插桩。点击与读取计数由引擎夹具核对，不据第三方页面耗时断言具体分支。

### 受控页

原 14 组加 5 组对照。每组请求自动提交，内部记录 ACTION_SET_TEXT 均为 1 次。按提交回调当下判断，8 组各提交 1 次，均全文相等，11 组 0 次。表内时间单位为 ms。

| 模式 | HTTP | 编辑器事实与提交 |
| --- | ---: | --- |
| plain | 830 | 309 提交，零选区动作 |
| limit / syncFormat | 352 / 350 | 即时截断 / 1 格式化，均未提交 |
| clip60 / format240 | 346 / 346 | 62 截断 / 243 格式化，均未提交 |
| clear600 / clip1250 | 617 / 880 | 83 / 335 提交后，602 清空 / 1252 截断 |
| bounce | 834 | 39 提交，82 截断，363 恢复 |
| prefix | 986 | 移动、恢复各一次，445 提交 |
| prefixClip / hidden | 363 / 335 | 241 截断 / 243 隐藏追加空格，均未提交 |
| quiet / sameLength | 356 / 348 | 242 静默截断 / 241 同长度替换，均未提交 |
| visual / active | 996 / 1033 | 展示格式化 / 仅移动后开放事件，各往返一次，442 / 510 提交 |
| masked | 538 | 无原文事件，往返一次，恢复成功，未提交 |
| plainButton | 879 | 按钮 350 提交，零选区动作 |
| clearNow / clearButton | 357 / 348 | 立即清空，ENTER 与按钮均未提交 |

每次往返均恢复到 UTF-16 末尾。另测 prefix 按钮一次提交，480 ms 时原文精确，再用同一原文替换，实际写入计数加一、选区动作计数不变，648 ms 确认加工展示，符合被动证据路径。普通框端到端耗时高于旧版样本，未证明性能等价。没有固定延迟不代表设备回调必然更快。

单独对 prefixClip 在写入后发 end，主机在第 75 ms 看到写入，end 用时 7 ms，原 P 返回 verify / control_revoked / uncertain，submit=not_executed。700 ms 后无选区动作和提交，cleanup=complete，can_start=true。移动后撤权、选区恢复失败及提交前精确清空的时序由单测构造，未在实机强制造出这些竞态。没有测试不同 ROM 或同窗业务对象复用。临时页已用 `adb -s $serial uninstall dev.local.edittrial` 移除，仓库外测试材料、签名材料与源码副本已清理。
