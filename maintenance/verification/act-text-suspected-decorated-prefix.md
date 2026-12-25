# act(text) 疑似装饰前缀验证

涉及实机。2026-12-25，主代理亲自完成测试、安装、独立探针和原任务验证。只保留受控计数、判定、操作号和构建标识，不保存截图、树、输入或读回正文、设备序列号、密钥及原始响应。

## 1. 范围与结论

分诊为取舍。原契约要求非空写入与回读精确相等才能进入自动提交复核。小红书搜索框的原始展示值比请求多四个码点，基线给出 `length_changed`。原生字段与裁剪反例见[提案证据链](../proposals/implemented/act-text-suspected-decorated-prefix.md#12-证据链)。用户选择路线 D，明确跳过独立提案审阅，随后确认实施、版本、上限与实机范围。正式文档单独审计。

| 项目 | 记录 |
| --- | --- |
| 基线 | `17a904c9884e1e4bbe567598aa7b72796bda117e`，0.94.0 / 69 / 100 |
| 主体实现 | `ef7c4c15edbf59bc085e4f232069803773b9fd20`，0.95.0 / 70 / 101 |
| 最终交付源码 | `5f0b0a57f6f8e9e4c0b912fb5b2772f5de6633a9`，只追加一项 Python 夹具修正。版本源 `source_commit=17a904c` 指向冻结基线，两份清单使用最终交付源码完整提交号。 |
| 主机 | Windows 10.0.19044，PowerShell 7.7.0，Go 1.27.1，`GOEXPERIMENT=jsonv2`，OpenJDK 17.0.20.1，Python 3.12.16 |
| 手机 | OnePlus PKR110，Android 16 / SDK 36，虚拟模式，小红书 9.20.0 |

新原因 `suspected_decorated_prefix` 仅用于 `text_readback_mismatch` 的 `stage=verify`。原生写前提示态快照最多 4096 个 Unicode 码点。无证据或写前已有正文时不猜测。实机证明了两个缓冲区内容不同的控件可给出相同读回和警告，故不能用该警告确认正文或放行提交。

## 2. 用例先红、定向测试与反向对照

在仓库根目录设置 `$env:GOEXPERIMENT='jsonv2'`。先加解码与协议用例，随后加私有承载字段和引擎用例，保持原分类不变。执行下列命令。

```powershell
go test ./internal/android ./internal/protocol ./scripts/mcp-probe -run '^(TestSourceTextHintSnapshot|TestWarningsDecoratedPrefix)$' -count=1
go test ./internal/engine -run '^TestTextDecoratedPrefixNoSubmit$' -count=1
```

三处校验按预期失败。基线 `internal/android/source_text.go:54` 仅接受八项来源回执，`internal/protocol/warnings.go:77` 与 `scripts/mcp-probe/result_v4.go:2221` 各有封闭原因列表。基线 `internal/engine/text_submit.go:139,185` 对即时和轮询的每个不符样本仅按正文分类。只写、回车、按钮分别返回 `length_changed` 和 4/8、8/12、4/8。原零提交断言通过。

接入实现后定向执行以下检查。JVM 命令中的 `$javaBin` 为 JDK 17 的 bin 目录，`$src`、`$tests` 分别为 `android-control/app/src/main/java/com/mobileuse/vnext/shizuku` 和 `android-control/app/src/test/java/com/mobileuse/vnext/shizuku`，输出在忽略目录 `build/source-text-tests`。

```powershell
& "$javaBin/javac.exe" --release 8 -encoding UTF-8 -d build/source-text-tests "$src/ShizukuSourceRequest.java" "$tests/ShizukuSourceRequestTest.java"
& "$javaBin/java.exe" -classpath build/source-text-tests com.mobileuse.vnext.shizuku.ShizukuSourceRequestTest
go test ./internal/android ./internal/protocol ./scripts/mcp-probe -run '^(TestSourceText.*|TestWarnings.*)$' -count=1
go test ./internal/engine -run '^TestTextDecoratedPrefix' -count=1
go test ./internal/engine -run '^TestTextDecoratedPrefixPrivacy$' -count=1
go test ./internal/httpapi ./internal/client ./internal/mcp -run 'Test(FinishDecoratedPrefix|DecoratedPrefixWarningsOverHTTP|WarningsDecoratedPrefixModes)$' -count=1
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
go run ./scripts/toolcatalog
go test ./internal/mcp -run '^Test(Catalog.*|ServerInstructions.*|MobileUseSkillSync|ToolDescriptions.*|Discovery.*)$' -count=1
```

上述检查通过。首次发现内容检查因指引改变而与旧摘要不符。核对 Server Instructions 与工具描述后同步 `discovery_test.go` 的内容摘要，再次定向检查通过。未移除摘要校验。

- JVM 核对可变字符序列、非提示态、清空、读取异常、4096/4097 码点、代理项、写后归一化、失效清理及超限只重新编码一次。边界通过受控编码器模拟，未向手机发送 64 MiB 载荷。
- Android 解码区分八项、九项、仅 get、遗留方法和非法组合。损坏的写回执停在未知结果，不重发。协议、HTTP、Go 客户端、MCP 三模式及探针分别覆盖新原因与错误外形。
- 引擎验证 ref 与坐标、即时和轮询间证据替换、空串与缺值、精确吻合优先、后续提交复核独立失败、超时、撤权、重放、焦点警告合并、原始公开值、内联等待和跨 P 隔离。哨兵未进入日志、私有字段的通用序列化和不含正文的响应夹具。公共观察仍可正常显示节点上报的文本。
- 在忽略目录临时生成 Go overlay，将 `internal/engine/text_submit.go` 映射为受控变体。各执行 `go test -overlay $mapping ./internal/engine -run '^TestTextDecoratedPrefixNoSubmit$' -count=1`。停用分类时三个用例均退回旧原因。改成仅比较后缀时三个用例均失败，强化聚焦条件和原语计数后，回车分支实发模拟按键一次，按钮分支实发模拟点击一次。仅作用于单测，删除临时映射与变体，不进入构建。

## 3. 全量验证与正式文档审计

独立只读审计检查所有 11 份变更文档、182 个仓库内链接、111 个锚点和 5 个相关 JSON 示例，结论 clean。主代理核对版本、封闭枚举、提交门槛、图片交付路径与脚本后采纳，无需修正。审计期间未改审计文件。

```powershell
$env:GOOS='linux'
$env:GOARCH='arm64'
$env:CGO_ENABLED='0'
go build ./...
```

交叉构建通过。在独立的 PowerShell 7 进程中使用主机默认目标、`GOEXPERIMENT=jsonv2`，集中执行三份脚本。

| 命令 | 结果 |
| --- | --- |
| `./android-control/test.ps1` | JVM、生产适配器夹具、TypeScript 与 Vitest 通过。前端 2 个测试文件共 113 项。 |
| `./scripts/test-nonengine.ps1` | 枚举 20 个非引擎包，18 个测试通过，`eval/fixture` 和 `scripts/toolcatalog` 无测试文件。 |
| `./scripts/test-engine.ps1` | 1212 个顶层名称，16 组互斥且完整覆盖。各组 5 分钟超时，全部通过，脚本墙钟 140.8 秒。 |

全量检查针对主体实现集中执行一次。后续只有隔离 Python 驱动变更，按实际改动复验隔离用例并重新完成交付。

## 4. 构建、覆盖与独立进程

两次均先提交再从干净工作树按顺序执行以下命令，未启用维护构建或脏源码豁免。首次来源 `ef7c4c1`，发现 §5 的验收脚本问题后，最终来源 `5f0b0a5`。下表只列最终交付字节。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

| 核验项 | 最终结果 |
| --- | --- |
| `build/release/manifest.json` | PASS，`source_dirty=false`、`maintenance_evidence=false`，含设备服务与手机 HTTP MCP 的单一正式包 |
| `build/release/control.apk` | 24,890,760 字节，SHA-256 `f798292a81dd3a7c97e331bb8da5e25fdb11a4562bde9c6ecbdf06616843b898`。安装后读取手机 `base.apk` 摘要相等。 |
| `build/host-tools-manifest.json` | PASS，`source_dirty=false`，共同提交、版本、契约与工具目录一致 |
| `build/mcp-probe.exe` | 10,709,504 字节，SHA-256 `a33a50c636527e8d889bcb2a66da4e535fe0bbe08921abfabb268f84aa1f7b39`。覆盖前为 `3af1b9057425a4877d120dda4edbb19e60965811d84b020f9e6b55fce432417e`。两次同版本构建的探针字节相同。 |
| 工具目录 | 14 个，SHA-256 `bc782e350d2c18bb3c744d18cff257d50c66f13792f21673dfc3a40fe986f469` |

### 4.1 设备和安装

以下 `$serial` 代表已核对的 OnePlus。`$port` 为本次 `tcp:0` 分配的主机端口。保留用户原有的两条转发。原有 18881 的目标不是设备服务端口，未向它发送认证数据。主机 18883 已对应目标手机 18882。调用前均核对设备及转发。先从 Windows 用户环境读取 `MOBILE_USE_TEST_TOKEN_ONEPLUS`，为空才用同名进程变量。令牌不进入参数和记录。

```powershell
adb devices -l
adb forward --list
adb -s $serial shell getprop ro.product.brand
$port = (adb -s $serial forward --no-rebind tcp:0 tcp:18880).Trim()
adb forward --list
adb -s $serial install -r build/release/control.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell dumpsys package com.mobileuse.vnext
```

覆装前原会话为 `ended` 且 `can_start=true`，原主屏处在小红书搜索页。第一次额外的本地核对误读清单根字段，在安装前停止。按实际嵌套字段 `android.version_code` 校正后确认 101。第一次从 0.94.0 同签名覆盖到 0.95.0，第二次同版同签名覆盖最终包，均返回 `Success`。没有卸载、清库或重新配对。使用 `Invoke-RestMethod` 检查本地转发的 `GET /health` 与认证 `POST /api/status {}`。原凭据继续有效，契约 70，虚拟模式可启动。独立探针连接前复核准入。

### 4.2 主机替换与线上验证

主机清单核验后在仓库外创建短期私有配置，服务指向 `127.0.0.1:$port`，HTTP MCP 指向 `127.0.0.1:18883`。每次探针退出后均删除临时配置并检查不存在。

```powershell
./build/mcp-probe.exe -transport http-remote -config $privateConfig `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

两次独立进程均返回 `RESULT PASS`。最终探针验证线上 Server Instructions 与源码一致（22,996 字节），支持列表依次为 `2026-07-28`、`2025-11-25`、`2025-06-18`。两种旧版会话均确认 14 工具、删除后不可复用。两份目录指纹、校验错误、观察、会话结束与取消检查通过。磁盘替换和独立连接均有证据。未更改外部 Agent 配置或全局 Skill，未验证依赖宿主重连。

## 5. 隔离控件闭环与驱动修正

```powershell
./scripts/build-probe.ps1 -Isolated
adb -s $serial shell pm path com.mobileuse.probe
adb -s $serial pull -q $existingApkPath $existingFixture
& "$toolsDir/aapt2.exe" dump badging $fixture
& "$toolsDir/apksigner.bat" verify --print-certs $fixture
& "$toolsDir/apksigner.bat" verify --print-certs $existingFixture
adb -s $serial install -r android-control/build-probe/test-target/probe.apk
$env:PROBE_SERIAL=$serial
$env:PROBE_SERVICE_PORT=[string]$port
$env:PROBE_MCP_PORT='18883'
& $python -B android-control/test-target/text_redesign_cases.py --decorated-prefix
```

夹具包 `com.mobileuse.probe`，与原有测试包签名一致。`$toolsDir` 为 Android Build Tools 36.0.0，`$fixture` 为隔离 APK，`$existingFixture` 为临时读取的原夹具安装包，核验后删除。隔离包 SHA-256 `f0e4f30d8e88ac4fce844fdaa8e4e4a074b440893ca8a4e2bc8baba91b26839a`。只安装于测试验证路径，不加入正式发行包。调用 Python 前在子进程环境中传入对应变量并为回环地址禁用代理。

**现场先红与归因。** 在 `ef7c4c1` 上，前两项纯写通过，首次自动提交的 `status(P)` 检查抛出 `rest_error / status / text_submit_not_executed`。该提交 `android-control/test-target/text_redesign_cases.py:466` 使用通用 `call`，第 84–87 行将查询中保留的原操作错误判成查询失败。同文件 `assert_partial_replay_status` 与 `assert_focus_delivery_replay_status` 使用 `rest_raw`。沿用同类方法检查响应状态、原结论、验证错误和警告，保留原有失败断言。脚本修正后原手机包通过七项，再从 `5f0b0a5` 重建并在最终包重复七项，全部通过。未重跑不相关夹具矩阵。

| 场景 | HTTP | 真实缓冲区长度 | 写入次数 | 回车 / 按钮 / 主动选区 |
| --- | --- | --- | --- | --- |
| 仅展示前缀，只写 | 200 | 4 | 1 | 0 / 0 / 0 |
| 前缀写入缓冲区，只写 | 200 | 8 | 1 | 0 / 0 / 0 |
| 仅展示前缀，自动回车 | 409 | 4 | 1 | 0 / 0 / 0 |
| 前缀写入缓冲区，自动回车 | 409 | 8 | 1 | 0 / 0 / 0 |
| 仅展示前缀，指定按钮 | 409 | 4 | 1 | 0 / 0 / 0 |
| 前缀写入缓冲区，指定按钮 | 409 | 8 | 1 | 0 / 0 / 0 |
| 精确吻合，指定按钮 | 200 | 4 | 1 | 0 / 1 / 0 |

前六项请求与回读均为 4/8，警告相同，公开值保留前缀。四项自动拦截均为 `partial`，重放未重复写入。第五项检查完成后，使用返回的新 O 单独点击测试按钮，按钮累计一次，写入累计仍为一次。第七项自动提交一次，无回读警告。

## 6. 小红书原任务闭环

在最终手机包上通过转发后的手机 HTTP MCP `tools/call` 执行，使用上述 Python 驱动的 `mcp_result`，协议 `2026-07-28`。动作使用 `both`，其余主要用 `structured`。借入前核对主屏原任务，启动 `P3597_17`，`app(list, scope=primary)` 唯一定位目标，`app(claim)` 返回 `borrowed` 且 `state_preserved=true`。每次写入前用 `observe(full=true)` 与 `inspect` 复核当前任务、唯一聚焦输入框及先前测试状态，按钮使用当次观察的 ref。首次 `snap(node, strict=true)` 确认只有提示，无用户正文。未用清空来校准待测操作。

| 操作号 | 独立条件 | 请求 / 回读码点 | 警告原因 | 结论 |
| --- | --- | --- | --- | --- |
| `P3597_23` | 空框，只写并请求附图 | 4 / 8 | `suspected_decorated_prefix` | `executed`，有图片 |
| `P3597_26` | 非空覆盖，指定按钮 | 6 / 10 | `length_changed` | `partial` |
| `P3597_31` | 空框，默认回车 | 4 / 8 | `suspected_decorated_prefix` | `partial` |
| `P3597_36` | 空框，指定按钮 | 6 / 10 | `suspected_decorated_prefix` | `partial` |
| `P3597_41` | 空框，请求自身含同一前缀 | 8 / 12 | `suspected_decorated_prefix` | `executed`，可见正文含请求自身的前缀 |
| `P3597_46` | 空框，请求包含非 BMP 字符 | 4 / 8 | `suspected_decorated_prefix` | `executed`，码点计数正确 |

- 三个 `partial` 均返回新观察、`isError=true`、`text_submit_not_executed`、`verify/readback_mismatch`、`write=executed`、`submit=not_executed` 和 `dispatch.submit=not_attempted`，未返回内联 `wait`。两个空框自动提交请求含 `image=true`，MCP 错误响应未带图片，均另用严格节点 `snap` 核对。六次写入的文本警告行和结构化结果一致，`status(P)` 保持终态与警告且不附观察。
- 首写与覆盖各在同一新 O 对输入框做两次 `inspect(target={role:input,action:text},state={value:…})`。纯正文匹配 0 个，完整展示值匹配 1 个。局部画面与预期正文一致。这里确认的是可见内容，无法独立读取小红书内部缓冲区。未触发真实搜索，成功补点由 §5 隔离按钮验证。
- `P3597_29 / 34 / 39 / 44 / 49` 均只清空本次测试内容，`executed` 且无警告。最终观察确认恢复空态。`P3597_51` 将原任务交回主屏，`state_preserved=true`、`foreground_restore=confirmed`，主屏列表与系统前台任务均确认原搜索页。`P3597_53` 结束会话，首次为 `pending`，后续 `status(P)` 为 `cleanup=complete`，`status({})` 返回 `can_start=true`。
- 最后通过 `adb -s $serial shell pm path com.mobileuse.vnext` 和设备 `sha256sum` 核对在用 APK，执行 `adb -s $serial forward --remove tcp:$port` 并复核 `adb forward --list`。仅移除本次临时转发，原有映射不变。

实测范围限上述设备和应用版本，未验证其他机型。该诊断不能区分所有控件的真实正文和无障碍装饰，也不改变旧 O 的输入资格。
