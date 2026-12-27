# 公开树装饰摘要与资源省略验证

涉及实机。2026-12-27，取舍类，见[归档提案](../proposals/implemented/public-tree-decoration-folding.md)。产品与测试提交 `a5bf68ef89ad6b3d6e49c2dcbe4eeee983362920`，最终夹具与发布提交 `e1b3701cb9e708a23d6b979da6bfb10438b2b46d`。Windows amd64、PowerShell 7.7、Go 1.27.1、Ryzen 7 5700X。实机仅用 OnePlus PKR110、虚拟屏、测试包 `com.mobileuse.probe`，控制 App 用于启动服务。

## 1. 实现与离线验证

基线 `1834271` 的 `internal/observation/build.go:146–188` 从投影直接进入普通保号，`build.go:524–527,559–564` 与 `match.go:167–170` 同时公开无字点击目标的占位资源。先加 `TestDecorationBaseline` 和 `TestDecorationThreshold`，实测 153 个子项且资源断言失败，20、21 位和 8 项正例也失败。保留原始资源键、动作复验与 80% 阈值。完整树、compact、历史、查询、输入与截图落点见提案 §11。

在仓库根目录运行，定向用例随实现分阶段扩充。

~~~powershell
$env:GOEXPERIMENT='jsonv2'
go test ./internal/observation -run '^TestDecoration'
go test ./internal/engine ./internal/observation ./scripts/mcp-probe ./cmd/device-service -run '^TestDecoration'
go test ./internal/observation ./internal/engine -run '^TestDecoration' -count=1
go test ./internal/observation ./internal/engine ./internal/mcp ./scripts/mcp-probe -run '^TestDecoration' -count=1 -bench '^BenchmarkDecoration$' -benchmem
go test ./internal/observation ./internal/engine ./scripts/mcp-probe -run '^Test(Decoration|HistoryVotes|ScrollAxisFromChildLayout|ActTapBubble|ActPointLayers|SnapLocalModes)' -count=1
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
./scripts/test-nonengine.ps1
./scripts/test-engine.ps1
./android-control/test.ps1
$env:GOOS='linux'
$env:GOARCH='arm64'
$env:CGO_ENABLED='0'
go build ./...
~~~

- 定向通过。中间一项错误地要求自带标签的可点击父不是按钮，按原角色规则改为断言 compact 保留完整树角色。覆盖数字与码点阈值、阻断、原始和公开键、摘要歧义、预算和取消、历史跳过、差分还原、滚动轴、父资源与文字、查询及两类等待、输入拒绝原因、父级点击规划、空隙与成员命中、滚动内容和遮挡、来源损坏、截图选区及 MCP 标签编码。
- 开发阶段基准 `BenchmarkDecoration-16`（52 同文、100 数字、一个按钮，构建与 compact）14,529 次，80,185 ns/op、119,337 B/op、604 allocs/op。单机样本，不推断手机耗时。
- 正式文档独立只读审计 clean，8 份文件，162 处本地链接与锚点。接受审计关于旧清单的提示，发布时重建。
- 集中全量一次通过。非引擎 20 包（含 2 个无测试文件的包），引擎 1,230 个顶层用例、16 组、151.7 秒，Android JVM、配套 Go 与 Vitest 115 项通过，Linux ARM64 构建退出 0。其后仅改测试 App 布局，重新构建夹具并实测，未重复全量。

## 2. 构建、安装、认证

新 PowerShell 会话执行。先核对设备与已有转发归属，使用用户级优先的 OnePlus 环境密钥，私有配置在仓库外创建，探针退出后删除。未更改配对。基线临时探针以版本变更前的工作区构建，按旧版逐项断言，使用相同 6 次操作。最终探针使用两份清单。

~~~powershell
adb devices -l
adb forward --list
./scripts/build-probe.ps1 -Isolated
adb -s $serial install -r android-control/build-probe/test-target/probe.apk
$env:GOEXPERIMENT='jsonv2'
go build -o $exe ./scripts/mcp-probe
& $exe -transport http-remote -config $file -suite decoration
./scripts/generate-version.ps1 -Check
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
adb -s $serial install -r build/release/control.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell dumpsys package com.mobileuse.vnext
adb -s $serial shell pm path com.mobileuse.vnext
adb -s $serial shell sha256sum $installedApk
./build/mcp-probe.exe -transport http-remote -config $file -suite decoration -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
~~~

- 两个实现提交分别从干净工作树构建，手机与主机清单核验均通过。最终发行 0.101.0、versionCode 107、契约 73。14 工具指纹 `d851794a27b883c506a8aa25b8703eaba07251ad3fff2208d53ff84564aba84e` 与升级前一致。
- 最终单 APK 25,152,904 B，签名证书 SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。已安装 base.apk 与清单 SHA-256 均为 `a8bebb89a89846724a183d4d4fbd67e686de2e609b508c8e03da585327d92c12`。从 0.100.0/106 同签名覆盖，首次安装时间保持 2026-12-03 08:13:48，原密钥仍有效。未卸载、清库。夹具 APK 独立安装。
- 磁盘 `build/mcp-probe.exe` 从 SHA-256 `9fcc39c0e44d24be51ab104dd03e0bf24ea060252776e8a0d5772d99c1349834` 替换为 `17c4060548a7d979f266a3b7102c5e990695c24919cd469bbe8a26fc9e41afd3`。独立进程经 18881→18880、18883→18882 访问服务与手机 HTTP MCP。最终 `RESULT PASS`，认证、Origin、协议发现、目录与双清单匹配。结束返回 ended、cleanup pending，随后 `/health` 0.101.0，带契约 73 的 `status` 返回 `can_start=true`。不由准入推定物理收尾。依赖方重连由用户处理。
- 初查 status 漏契约头返回 409，补头后正常。组合认证与部署命令被执行环境拒绝，分开只读状态检查和无密钥的 ADB 安装后成功。

## 3. 实机窗口与数据

每步显式 full 观察，统计 MCP 文本内容的 UTF-8 字节（含外壳，非 token）、compact 定义数和相对前一次 full 新出现的 ref 数。动作后的自动观察另计 full 比例。操作顺序为增加水印、移相、破坏周期、点空隙、点旁侧、点无字占位控件。

首版夹具在旧版和新版使用相同 APK。新版单段断言先失败。通过仓库外 `go build -overlay` 临时探针只输出段计数与间隔位置，确认 Android 按空间顺序将按钮插在第 20 项后。两段同键不能保号，临时双段断言中要求延续的检查也按预期失败。按歧义不继承验证完整序列通过，未放宽产品判据。临时文件已删除。

| 首版同场 | 初始节点 | 7 帧文本字节 | 后 6 帧新增 ref | 动作后 full |
| --- | ---: | --- | --- | ---: |
| 0.100.0 | 170 | 2299 / 2369 / 2394 / 2394 / 2394 / 2395 / 2396 | 53 / 100 / 20 / 1 / 1 / 1 | 0/6 |
| 0.101.0 双段 | 21 | 476 / 476 / 476 / 1402 / 1402 / 1403 / 1404 | 2 / 2 / 102 / 3 / 3 / 3 | 1/6 |

初始文本下降约 79.3%。破周期时双段场景回退 full，不能推断折叠总能改善差分比例。

最终夹具将空隙按钮放在末行最后一格，仍在包围盒内。未在旧版复测该布局，不对跨布局数据计算降幅。最终清单探针测得 7 帧节点数 20 / 20 / 20 / 119 / 119 / 119 / 119，文本字节 450 / 450 / 450 / 1364 / 1365 / 1366 / 1367，新增 ref 为 0 / 0 / 100 / 1 / 1 / 1。动作后 0/6 full，6 次均为 delta。

- 水印和循环数字各一个摘要。原文 exact 查询 total=1，详情根与摘要 ref、两段标签相符，未展开成员。普通截图交付一张图，严格请求返回 invalid_target。52→53 和移相均保号，破坏周期后恢复 100 个单数字。
- 8 个有效原始 ID 文本保留。无字正常控件保留资源，另一个省略占位资源。空隙、旁侧和无字按钮各触发一次，计数依次为 1、2、3。含摘要父容器的直接点击规划由离线测试覆盖。未测试业务 App 或其他设备。
