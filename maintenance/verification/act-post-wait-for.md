# act 后等待与 0.92.0 双通道验证

涉及实机。2026-12-25，在 Windows 主机和一台 OnePlus PKR110 完成测试、同源构建、保数据覆盖安装、手机 HTTP 与手机 HTTP MCP 验证。实现提交 `564e8ca773e200f0e0935698f16de793380b3d0f`，基线 `4981d4a`。参见[归档提案 §11](../proposals/implemented/act-post-wait-for.md#11-实现结果)和[现行契约](../../docs/interface.md#6-post-apiact)。

## 1. 改动与证据范围

分诊为取舍。用户确认 R4，普通动作保留后观察，指定 `wait_for` 时由等待选择终帧。完整执行后等待，目标、稳定和定时共用独立等待的逻辑，嵌套超时默认 5 秒。原 P、原工作位、至多一个新 O。使用顶层单图，连拍与等待互斥。执行、等待、观察、滚动效果和文字阶段各自保留。

- 已实现的接口覆盖八种操作，见 [DecodeAct](../../internal/protocol/requests.go)、[Engine.Act](../../internal/engine/act.go) 和 [act_wait.go](../../internal/engine/act_wait.go)。版本源为 [0.92.0 / 67 / 98](../../release/versions.json)。工具 14 个，文本格式保留 result v4、tree v8、inspect v5。
- 主机用例覆盖三模式、严格输入、时限和并发边界。极端时限采用 Go `testing/synctest`，明确传入合法短期限或直接断言生效预算。离线评测用逻辑样本，不作为设备计时证据。
- 实机采用自有隔离靶，比较从点击到可读输入框所需的调用和观察。每条路径各取一次，结果不能外推到所有页面。没有验证跨帧对象身份或业务成功。

## 2. 复现、归因与审查

| 项 | 实施证据与取舍 |
| --- | --- |
| 提案送审 | 采纳三项建议并复检。把终帧验证时限带到第一次公共状态修改前，保留发布后撤权时的历史摘要，说明只在有目标且发布 O 时报告条件。前两项避免迟到材料或丢失事实，后一项避免将时间触发等同于命中。 |
| 未交付的 O 仍可输入 | 审查发现组合路径的两个结案分支只移除响应图树。先在 [TestActWaitPublicationBeforeTerminal](../../internal/engine/act_wait_stage_test.go#L79) 补断言，handler / clock 均失败，`status(O)` 仍为 ready。采纳修正，两处分别在 [处理器](../../internal/engine/act_watch.go#L422) 和 [时钟](../../internal/engine/retirement.go#L235) 锁内按原会话、原编号和当前 ready 条件退役。复测拒绝新输入、无二次派发，撤权和工作到期分别投影 status 与 observe。 |
| 纯稳定越过等待窗口 | 同类核查发现基线 `internal/engine/wait_for.go:397–405` 在 Preview 与摘要计算后未复核截止，`:318–320` 直接触发 stable。目标查询已有 `:329` 的时限复查。按现行时限契约归为缺陷。[TestActWaitLateStablePreview](../../internal/engine/act_wait_stage_test.go#L261) 让第三帧额外耗时一秒，先复现独立与组合两分支在 2 秒窗口、2200 ms 时均报 stable。采纳修正，在 [sampleWaitFrame 与 pollWaitConditions](../../internal/engine/wait_for.go) 共用路径检查单帧截止和稳定出口，复测两者均为 timeout。 |
| 确认和提交时刻 | 采纳实现审查的另两项建议。[纯写入](../../internal/engine/act.go#L2606) 保留写入确认时的起点，提交动作按提交确认计时，避免重复补等。[滚动效果](../../internal/engine/operations.go#L254) 取得锁后取时，避免等锁期间过期仍记录位移。 |
| 正式文档 | 按 AGENTS 第 15 条另行独立只读审核，采纳三组修正。树和视觉变化覆盖等待终帧，查询对象说明覆盖三个入口并修正标题链接，图树顺序限定到对应采集路径。复检 11 份正式文档与双语 README 的 211 处链接和锚点，结论 clean。 |

### 反向对照

MCP 先保留旧的手组请求和取消逻辑，运行 `go test ./internal/mcp -run '^TestActWait(ForwardingAndProjection|Cancellation)$' -count=1`。五个转发用例检出丢失嵌套请求，取消用例检出残留 wait。改为透传完整请求，取消投影清除等待摘要后通过。

引擎用 `go test -overlay <临时映射> ./internal/engine -count=1 -run <用例>` 分别替换单个源文件副本。三个对照都按预期失败。映射和临时副本用后删除，正式测试使用工作树源文件。

| 临时改动 | 捕获用例与现象 |
| --- | --- |
| 组合路径命中后重读树 | `TestActWaitFirstHitAndImage` 原 unique 触发对应的短暂目标消失，终帧变成 unmet。 |
| 等待起算退回动作确认时刻 | `TestActWaitModes/duration` 定时耗时断言失败。 |
| 提前把动作阶段上限扩大 50 秒 | `TestActWaitStageBudget` 读到 100 秒，预期 50 秒。 |

## 3. 主机测试

Windows amd64，PowerShell 7.7，Go 1.27.1，Temurin 17.0.20.1，eval Python 3.13.15。以下为主要命令。主代理在实现和文档收敛后集中运行两份 Go 全量脚本、Android 脚本和离线套件，各执行一次。

```powershell
$env:GOEXPERIMENT='jsonv2'
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
go run ./scripts/toolcatalog
Push-Location internal/engine
go test . -run '^TestActWait' -count=1 -timeout 90s
Pop-Location
./scripts/test-nonengine.ps1
./scripts/test-engine.ps1
./android-control/test.ps1
Push-Location eval
./.venv/Scripts/python.exe -m pytest -q
Pop-Location
```

| 范围 | 结果 |
| --- | --- |
| 版本与目录 | 版本一致，14 个工具。发现信息摘要 `835d95bc7811d07992a0306aa93e298b3d8abdec239fc7295f93fd70967724a5`。仓库 Skill SHA-256 为 `fe3bdf37503758ea89b57d75841732c6d413d7c41e838722261d61d1bcbb7ea8`。 |
| 非引擎 Go | 20 个包，18 个有测试的包通过，两个无测试文件。脚本约 38.1 秒。 |
| 引擎 Go | 1,189 个顶层用例，16 个互斥组全通过，脚本约 134.3 秒。 |
| Android 与 Web | 35 项 Java 测试及 AndroidNodeAdapterTest、相关 Go 检查通过，Vitest 两个文件 91 项通过。构建提示现有弃用 API，未影响结果。 |
| 离线评测 | 79 passed，41.55 秒。包含内嵌等待、模拟验证失败、结果模式和配对路径统计。未进行在线模型评分。 |

### 关键检查

- [协议](../../internal/protocol/act_wait_test.go)、[Go 客户端](../../internal/client/act_wait_test.go)、[HTTP 路由](../../internal/httpapi/act_wait_test.go) 核对八种操作、默认和显式时限、层级及互斥。非法参数、写期限设置失败和交付额度不足均未认领 O。组合写期限默认 115 秒、最大 150 秒，交付前切换到 15 秒发送限额。客户端默认 155 秒、最大 190 秒，显式超时与父上下文可先到期。
- [引擎模式与采集](../../internal/engine/act_wait_test.go)、[阶段、文字与竞争](../../internal/engine/act_wait_stage_test.go) 检查稳定三帧、80 样本上限、失败重置、空根、失效候选、重验交付、焦点未确认、partial、读回警告、自动提交和滚动单样本。原计时器不取消只读阶段。验证到期、STOP、end、显示代次变化均不能提交迟到 O。验证单独到期时 revision、下一个 O 和基线不动，HTTP 503 保留 executed、触发原因与 observe(P)。
- [两入口相同样本](../../internal/engine/wait_target_test.go) 覆盖同名开关、未知状态、20/21 截断、timeout 同时 met、历史基线编号和空/非空 delta，核对 inspect、status 和重复 P。[图片比较](../../internal/engine/visual_change_test.go) 检查变化分级和图源复用。
- [MCP](../../internal/mcp/act_wait_test.go)、[Skill](../../internal/mcp/skill_test.go)、[探针](../../scripts/mcp-probe/result_query_test.go) 检查 text / structured / both、取消与回放。后观察失败仍保留 executed，HTTP 503 与 MCP 非取消 isError=false 可同时成立。HTTP 响应连接取消后仍可查原 P。等待持位期间其他普通工作 busy，app.find 排队。
- 在同一实现提交另用临时 Go 测试文件映射运行 `go test -overlay <临时映射> ./internal/engine -count=1 -run '^TestExtraActWait' -v`，三项通过。确认 double_tap 组合 40 秒定时只派发一次，手势收到的期限仍为动作起点后 50 秒。确认 wait.done 出现且不含测试正则标记。把单图时间设为超出允许跨度一秒，结果为 partial、image_stale、条件 met，仅读图一次。临时用例未入库。

## 4. 同源构建、签名与覆盖安装

先提交实现，确认工作树干净，再执行以下命令。两份清单均指向 `564e8ca773e200f0e0935698f16de793380b3d0f`，共同契约 67，工具目录 SHA-256 为 `94606974369ffd4e0ed1d4ea37135735bf98275f3e2ee959f198c916f07ee7a8`。发布清单及载荷核验通过，主机清单 VerifyOnly 通过。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
./scripts/build-probe.ps1 -Isolated
```

| 产物 | 字节 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | 24841608 | `466c5e64b8314f958e837ea135a0532d5128c6de0e300d6a38fb56b7c7d552c1` |
| `build/mcp-probe.exe` | 10709504 | `8aa4f248710d22cac4b1f90acfc892a666071f4b092f34d55756e458415a41d0` |
| `android-control/build-probe/test-target/probe.apk`（隔离靶） | 119258 | `b447a36988cda99ac660c6efd6e98e3ed01212075ff91d768f8d487a0bef7142` |

Windows 原探针 10688000 字节，SHA-256 为 `c1b65dc07138617926a09bcfeed0db31ba802f7d4d94e0a7fd7e6f4e2642aef2`，磁盘文件已替换。

目标为 OnePlus PKR110，Android 16 / API 36。核对唯一在线设备、序列号、对应厂商与转发归属。原手机服务 0.91.0 / 66，旧会话 ended、清理 complete、可准入，虚拟屏模式，无在运行的隔离靶 Activity。核查现装两个包的 SHA-256 与[上版签名和产物记录](compact-target-inspect-wait.md#52-单-apk-和测试靶)完全相同。用 apksigner 验证新包，正式证书为 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`，靶证书为 `3edce8dc443bdac533f1d65c94a33aa1c81f9e6519e1785e9dd42c6d1cc8cc36`，与各自原包一致。

```powershell
adb devices -l
adb -s $serial shell getprop ro.product.manufacturer
adb -s $serial shell getprop ro.product.model
adb forward --list
adb -s $serial forward --no-rebind tcp:18885 tcp:18880
adb -s $serial forward --no-rebind tcp:18887 tcp:18882
adb forward --list
adb -s $serial shell pm path $pkg
adb -s $serial shell dumpsys package $pkg
adb -s $serial shell sha256sum $path
& "$env:ANDROID_HOME/build-tools/36.0.0/apksigner.bat" verify --print-certs $apk
adb -s $serial install -r build/release/control.apk
adb -s $serial install --no-incremental -r android-control/build-probe/test-target/probe.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
```

两次覆盖均返回 Success。唯一发布包为 `com.mobileuse.vnext`，内含手机 HTTP MCP。另一个包仅提供测试界面。复查两个包首次安装时间保持，设备 APK 哈希分别等于表中产物。未卸载、清库或重新配对。控制 App 启动后，`/health` 为 0.92.0 / 67，versionCode 为 98。使用原配对认证，`POST /api/status` 携带 67 返回 200，携带 66 返回 409 contract_mismatch。

## 5. 独立探针与手机闭环

### 5.1 探针

按设备归属使用对应的 OnePlus 测试环境变量，用户级优先。配置文件随机创建在仓库外，用后删除。Windows 新进程经过 18885 / 18887 双转发连接手机。

```powershell
./build/mcp-probe.exe -transport http-remote -config $privateConfig -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
```

退出码 0，`RESULT PASS`。覆盖线上 14 工具、发现信息和 Schema 校验、虚拟屏准入、只读图、独立定时等待、普通 BACK 附图、end 和取消。组合调用另用真实 API 与手机 MCP 验证。探针更换和独立进程验收完成，外部 Agent 连接及私有 Skill 切换由用户处理。

### 5.2 点击一次，等待输入框

使用临时 PowerShell 验证脚本，通过 Invoke-WebRequest 请求裸 HTTP 与手机 MCP。MCP 使用 2026-07-28，先 server/discover 再 tools/call，结果模式 both。以下是实际执行的测试入口和靶场命令，脚本及任何原始内容均未入库。

```powershell
. ./build/act-wait-validation-helpers.ps1
. ./build/act-wait-cases.ps1
# 分别设置 $mode 为 HTTP 和 MCP
try {
    Start-ControlledSession
    Test-ActWaitCase plain
    Test-ActWaitCase split
    Test-ActWaitCase combined
    Test-ActWaitCase image
    Test-ActWaitCase stable
    Test-ActWaitCase timed
    Test-TwoSwitches
} finally { Close-ControlledSession }
```

每通道独立 start，确认虚拟屏和 app.open 的隔离靶包名。每次用会话 shell 执行 `am start -W --display <本次显示> -f 0x10008000 -n com.mobileuse.probe/.RefIntentActivity --es scene act_wait`，随后 observe(full=true, wait_ms=350)。确认显示、前台包和初始计数，用当前 O 的 Open Search 编号点击。[隔离靶](../../android-control/test-target/app/src/main/java/com/mobileuse/probe/RefIntentActivity.java#L84) 首次点击即更新计数，约 1.8 秒后显示 Search 输入框。

组合请求使用 `wait_for={"target":{"text":"Search","match":"exact","role":"input","action":"text"},"until":"unique"}`，省略超时。分步组按同一目标独立等待，显式给 5 秒。下表为所比较的 act、必要时另一次 wait_for 的调用数、新 O 数、请求墙钟毫秒之和与响应体字节之和。计时从各次请求发送前到收到响应，字节取 RawContentLength。场景初始化、读计数、inspect、重放、清理等额外校验均不计入。分步组中间曾检查页面，所列时间不含这段间隔。

| 路径 | 调用 / 新 O / 点击 | HTTP 毫秒 / 字节 | MCP 毫秒 / 字节 | 观察 |
| --- | --- | ---: | ---: | --- |
| 普通 act | 1 / 1 / 1 | 524 / 790 | 534 / 1267 | 两个样本，输入框尚未出现 |
| act 再独立等待 | 2 / 2 / 1 | 2376 / 1544 | 2367 / 2589 | 第一份观察未见目标，第二份 unique / met |
| act 内嵌目标等待 | 1 / 1 / 1 | 2095 / 782 | 2088 / 1343 | 四个样本，unique / met，delta |
| 同上并附单图 | 1 / 1 / 1 | 2365 / 17141 | 2352 / 17771 | unique / met，图树完整 |
| 纯稳定 | 1 / 1 / 1 | 1500 / 600 | 1523 / 1057 | 三个样本，stable，尚未出现输入框 |
| 纯定时 1 秒 | 1 / 1 / 1 | 1310 / 605 | 1308 / 1065 | 零轮询样本，elapsed，尚未出现输入框 |

两个通道每条搜索路径都核对计数为一次和观察 revision 的递增。目标等待的 `wait.observation_id`、`matches` 与同 O 的 inspect 一致。带图时两条通道均解码 JPEG 为 466 × 1024、12180 字节。MCP 文本的触发与条件对应结构化结果。纯稳定与纯定时均无 condition 或 observation_id，实测 wait.elapsed_ms 分别为 1260 / 1266 和 1054 / 1056（HTTP / MCP）。

- 带图组先用同一 O 提交 `watch={}` 和 `wait_for`，省略图片以单独验证互斥。HTTP 返回 422 invalid_request，MCP 返回 HTTP 200、isError=true、invalid_request。随后同一 O 的合法带图调用成功。两通道 status(P) 保留等待编号与耗时，无旧树。HTTP 以原 P 重放也无图树，随后可用新 O 观察。
- 另用 `switches` 场景，先核对两个同名 Updates 开关，点击其中一个并等待同名开关 unique，窗口 1 秒。两通道结果均为 executed、timeout / unmet、total=2，仍有新 O。wait.elapsed_ms 为 1030 / 1034，整次请求 1268 / 1280 ms。两个通道分别 end，均确认 ended、complete、can_start=true。
- 这些数据说明指定条件在这一场景省去一次调用和一份中间观察。纯稳定命中时页面仍可能只显示加载状态。

### 5.3 长等待中停止

用 HTTP 预分配 P，点击同一入口，等待不存在的精确文字，窗口 35 秒。通过 `. ./build/act-wait-stop.ps1` 用异步 HttpClient 发起请求，3.1 秒后查 status(P)，确认为 running，尚无 wait。前两次检查因窗口焦点判断和预览小窗遮住按钮中央而在点击前退出，用 end 收尾。重新按显示 0 核对控制 App，并在内存确认按钮露出区域，全程未改预览偏好。

```powershell
adb -s $serial shell dumpsys window displays
adb -s $serial exec-out screencap -p
adb -s $serial shell input -d 0 tap 115 2598
adb -s $serial forward --remove tcp:18885
adb -s $serial forward --remove tcp:18887
adb forward --list
```

坐标仅适用于当时核对过的布局。点击 STOP 到 HTTP 返回约 148 ms，含 ADB 开销。HTTP 200，executed、session ended、status / executed_revoked，未返回 wait 或观察。清理 complete 后再等 2 秒查证，原 P finished，重放仍为 executed，未产生迟到 O 或等待摘要。已派发的输入不保证撤回。最后确认可重新准入，仅移除本次创建的两条转发，保留原有 18881 和 18883。

## 6. 覆盖边界

真机使用一台 OnePlus 的虚拟屏，验证了点击、等待、观察和撤权闭环。复杂输入、极端时限、错误注入、历史换号和多种交错顺序由主机测试覆盖。未对每个动作、每个撤权点及每种手机逐一做笛卡尔组合，未把 App 等待文案的定向 Java 检查写成逐字实机验收。测试脚本、临时配置与反向对照副本已清理。没有把原始树、图片、日志、个人信息或凭据写入仓库。
