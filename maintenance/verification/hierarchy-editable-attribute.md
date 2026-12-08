# 层级 editable 属性验证

涉及实机。2026-12-09 在小米 `24117RK2CC`（Android 16 / API 36，应用商店 `4.127.11`）完成前后对照。主机为 Windows，使用 PowerShell 7.6.6、Go 1.27.1 和 JDK 17。
实现提交 `a297214af06360c602a2852a2d67cb452d82bac2`。发行 `0.59.0`、契约 `46`、Android versionCode `61`。
[归档提案](../proposals/implemented/hierarchy-editable-attribute.md)

## 1. 分诊与实现

层级采集与实时写入对可编辑能力的判据不一致。固定 JAR 的旧 XML 无 `editable`，基线 `c116073:internal/android/hierarchy.go:218` 只能用类名后缀推断。同类检查确认这是一处把类名映射为 `RawNode.Editable` 的位置，实时 `setTextOnDisplay` 和 `getTextOnDisplay` 已按节点的 `isEditable()` 执行。

同进程的 `ShizukuHierarchyDumper` 采集真实标志，`ShizukuHierarchyXml` 序列化并处理两个 RPC 重载。Go 解析优先采信 XML 标志，显式非法值按不可编辑处理，缺席时按旧类名后缀回退。
固定 `u2.jar` 的 SHA-256 为 `28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3`。

## 2. 单测、构建检查与文档审计

| 命令 | 结果与证明范围 |
| --- | --- |
| `GOEXPERIMENT=jsonv2 go test ./internal/android -run '^TestParseHierarchyEditableAttributeOverridesClassHeuristic$' -count=1` | 在基线用例先红。两种非 `EditText` 真值是假阴性，只读和三种非法值被误判为真，缺省回退用例通过。改动后全绿，`parseHierarchy` 的结果通过真实 `observation.Builder.Build` 投影出 `role=input`、`text` 动作和原样 `value`。 |
| `./android-control/test.ps1` | JVM 全绿，含 `ShizukuHierarchyXmlTest` 的两种重载、代理异常解包、空字符串属性、Unicode/XML 转义、裁剪、可见性、深度和异常回收，TypeScript 通过，Vitest 75 项通过。 |
| `./scripts/test-nonengine.ps1` | 17 个包检查通过，显式排除引擎。 |
| `./scripts/test-engine.ps1` | 879 个顶层用例归入 16 个互斥组，全部通过，墙钟 120.3 秒。 |
| `GOEXPERIMENT=jsonv2 go vet ./...` | 通过。 |
| `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | 通过。 |
| `./scripts/generate-version.ps1 -Check`、`git diff --cached --check` | 版本一致，待提交补丁通过空白检查。 |

独立只读审计覆盖本次触及的六份正式文档。主代理接受了可由现行代码和脚本复核的修正，涵盖写后确认的额外读回与共享预算、主屏同步和准入分层、分镜示例、shell 结案续租、双清单核验、评测预检和单样本评分。核验命令补齐 `-Manifest`，评测故障条目限定为预检返回 `can_start=false`。两轮复检后结论为 `CLEAN`。

## 3. 签名发布与独立探针

从干净实现提交执行以下命令，双清单核验通过：

```powershell
./scripts/build-release.ps1
./scripts/build-host-tools.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1 -VerifyOnly
```

| 本地制品 | 字节 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | 23,170,277 | `f67bb9f230c4f42730d5095b4a258cf3df1d473593093f1bd147d625fcc81a67` |
| `build/mcp-probe.exe` | 10,043,392 | `5598b082f24cbffaf777d185921bab41dde7bdc0a910e111a7d08d3154f04854` |

工具目录 `14/be322434dc04c77f317266c5d9e38075d5593084880f9d16bf8e4857aa61734c`，签名指纹 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。

```powershell
adb install -r build/release/control.apk
adb shell am start -n com.mobileuse.vnext/.MainActivity
adb shell dumpsys package com.mobileuse.vnext
adb shell pm path com.mobileuse.vnext
adb shell sha256sum '<pm path 返回的 APK 路径>'
adb forward tcp:0 tcp:18880
adb forward tcp:0 tcp:18882
./build/mcp-probe.exe -transport http-remote -config '<私有临时配置>' `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

- 部署前 `0.58.0/60`，覆盖安装返回 `Success`，部署后 `0.59.0/61`。安装路径处 APK SHA-256 与清单一致，`firstInstallTime` 保持一致，原密钥认证成功。
- `GET /health` 返回 `0.59.0/46`，原密钥的 `POST /api/status {}` 返回 `can_start=true`，匿名 `GET /mcp` 返回 `401`。
- Windows 磁盘探针已替换。独立进程经临时双端口转发直连手机 HTTP MCP，`RESULT PASS`。认证负例、`initialize`、说明、14 工具及 Schema、两份清单指纹、虚拟屏 `start`、`observe`、`snap`、`wait_for`、`shell`、`inspect`、`act(BACK)`、`end` 与取消通过。临时配置和验证新增转发均已移除。

## 4. 改动路径实机闭环

HTTP 驱动从专用临时转发走设备服务，接入密钥从进程环境读取，原始树和节点文本只在进程内断言。具体会话开关使用 `POST /api/start {}`、`POST /api/observe {"reference":"<start P>"}`、`POST /api/end {"reference":"<start P>"}` 及 `POST /api/status {}`。
Windows 端使用本地 `python -u build/hierarchy-release-verification.py`，子命令依次为 `check 0.58.0`、`market_baseline`、`check 0.59.0`、`probe`、`market` 和 `fixture`。临时驱动和凭据均在 Git 跟踪范围之外。

| 证明窗口 | 实际操作与结果 |
| --- | --- |
| 发布前 `0.58.0`，虚拟屏 456 | 经 `shell` 运行 `am start -W --display 456 -n com.xiaomi.market/.ui.SearchActivityPhone`，退出码 0。全量观察中唯一聚焦且支持长按的搜索控件是 `role=button`，无 `text` 动作。会话结束，`cleanup=complete`。 |
| 发布后 `0.59.0`，虚拟屏 459 | 经同一路径打开同一组件，`am start -W --display 459 -n com.xiaomi.market/.ui.SearchActivityPhone` 退出码 0。观察到唯一 `role=input`，含 `text` 动作及 `value`。以当前 `O`、目标 ref 和 `auto_submit=false` 调用 `act(text)`。HTTP 200、`outcome=executed`，后观察的输入值精确等于测试中文和非 BMP 表情，响应省略提交事实。 |
| 普通控件与隔离，虚拟屏 460 | 用 `./scripts/build-probe.ps1 -Isolated` 构建并以 `adb install --user 0 -r android-control/build-probe/test-target/probe.apk` 临时安装受控夹具。`app(open)` 打开控制 App 返回 `409 control_ui_on_virtual_display`，同一个 `O` 可用于打开夹具。普通 `EditText` 同样写入成功，后观察值精确。对普通按钮调用 `act(text)` 得 HTTP 422、`text_target_uncertain`、`stage=target`、`reason=target_not_editable`。所有派发阶段均为 `not_attempted`，`status(O)` 仍为 `ready`。 |
| 发布后收尾 | 两个专用实机闭环的 `end` 均结束会话，最终 `cleanup=complete`，`can_start=true`。测试专用夹具在测试前未安装，结束后用 `adb shell pm uninstall --user 0 com.mobileuse.probe` 移除，并核对该用户下无此包。 |

首轮发布前探查以 compact 树的资源短名定位，搜索框带标签时该字段可能省略，因此未命中。上述发布前对照改按聚焦与长按能力定位，并核对前台包。发布后按同一组件前台的唯一输入节点定位。

## 5. 交付边界

- 只读 `EditText`、非法/缺席属性、多种 Unicode 和代理异常有单测覆盖。实机覆盖小米搜索框、普通可写 `EditText`、普通按钮、虚拟屏隔离与收尾，未覆盖其他机型或主屏模式。
- 未注入 Binder 断连或超大树。现有请求取消只证明停止等待，Android 命令能否抢占与请求取消是不同事实。
- 手机和 Windows 产物在同一实现提交核验。清单核验绑定构建时完整 HEAD，归档提交完成后，现有清单仍指向已核验的实现提交。
- Windows 磁盘替换和独立进程验证均完成。依赖 Agent 的配置与重连由使用者处理。
