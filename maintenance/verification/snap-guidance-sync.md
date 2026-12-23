# 局部截图的 Skill 与 MCP 全局指引同步

**涉及实机。** 2026-12-24（UTC+8），OnePlus PKR110，Android 16 / SDK 36。`0.88.1` 覆盖安装成功，原配对可用。手机三种 MCP 协议返回同一份新指引。仓库与本机安装的 `mobile-use` Skill 逐字节一致。

## 1. 现象与分诊

在基线 `351081cae52285fa51726e9eb33a216a2550feb5`，手机 `0.88.0` 的 `tools/list` 能看到 `snap` 的 `node`、`region`、`strict` 与工具说明。仅查看 Skill 的触发描述或 MCP 全局指引时，调用方无法获知局部截图用法。本机安装副本仍与局部截图发布前的内容相同。此差异不产生 API 错误码。

按已确认的[局部截图契约](../../docs/interface.md#51-post-apisnap)同步使用说明。用户指定同步范围与重新部署，不改变公开参数、执行判据或时序，跳过另行讨论与提案。按用户指示由主代理自查，跳过独立文档与实现审查。

## 2. 先红复现与回归

**已单测。** 在 Windows amd64、PowerShell 7.7.0、Go 1.27.1 环境中，先增加用例再改正文。

```powershell
$env:GOEXPERIMENT='jsonv2'
go test -count=1 ./internal/mcp -run '^(TestSnapInstructionExamples|TestMobileUseSkillSync)$'
```

- [TestSnapInstructionExamples](../../internal/mcp/schema_test.go#L73) 在旧指引找不到普通节点、严格节点、矩形和 P 分区的合法示例，缺少 `image.crop`、`target_changed` 和 `stale_screen`。更新后从指引提取 JSON，调用 `protocol.DecodeSnap` 验证四个真实请求形状与引用组合。
- [TestMobileUseSkillSync](../../internal/mcp/skill_test.go#L22) 先在顶部描述报缺少 `screenshot`、`node`、`region`。正文出现同名词不能代替触发描述。更新后保留原有文件大小、正文覆盖、英文与摘要检查。
- 对照修改前后的文本后，先看到 `TestDiscoveryContent` 和 `TestMobileUseSkillSync` 的预期摘要差异，再同步两处内容摘要。schema 结构基线保持原值。下列定向检查、格式检查、构建和两份全量脚本均通过。

```powershell
./scripts/generate-version.ps1
./scripts/generate-version.ps1 -Check
go run ./scripts/toolcatalog
go test -count=1 -v ./internal/mcp -run '^(TestDiscoveryContent|TestMobileUseSkillSync|TestSnapInstructionExamples|TestServerInstructionsAreCallerOriented|TestDiscoverySchemaStructureBaseline|TestDiscoveryFootprint|TestDiscoveryCatalogStyleGuards|TestSnapStructuredSchemaIsClosed)$'
go vet ./internal/mcp ./cmd/device-mcp ./scripts/mcp-probe
git diff --check
pwsh -NoProfile -File ./scripts/test-nonengine.ps1
pwsh -NoProfile -File ./scripts/test-engine.ps1
```

另在 `GOOS=linux`、`GOARCH=arm64`、`CGO_ENABLED=0` 下执行 `go build ./...`。两份全量脚本由主代理分别执行一次。非引擎 20 包中 18 个通过、2 个无测试，23.756 秒。引擎 1,164 个顶层用例、16 个互斥分组均通过，脚本报告 139.4 秒。自查 8 份正式文档及 Skill 共 117 个相对链接和锚点，无断链或新增过程性措辞。

## 3. 根因

基线行号取自 `351081c`。

| 入口 | 差异原因 |
| --- | --- |
| `skills/mobile-use/SKILL.md:3` | 第 38、40 行已经解释局部读图和坐标回投，宿主选择 Skill 时先读取的 YAML 描述仍只覆盖一般操作。 |
| `internal/mcp/schema.go:168`、`internal/mcp/server.go:73` | `server/discover` 和兼容 `initialize` 共用 `ServerInstructions()`。原 `callerGuide` 仅举全屏调用。工具级描述和 schema 分别从目录注册，更新它们不会改写全局说明。 |
| `internal/mcp/catalog.go:59`、`docs/integration.md:83` | 目录指纹覆盖工具数量、注册顺序、名称、描述和入参 schema。全局指引与本地 Skill 有各自的发布和加载路径。用户级 Skill 入口是指向 Cherry Studio 安装目录的 Junction，未指向仓库。 |

## 4. 实现、安装与部署

**已实现**于 `6a481659d9d53b5f15c6b238dd969072d7aa797a`，发行号 `0.88.1`、契约 `63`、Android versionCode `94`。更新[Skill 描述](../../skills/mobile-use/SKILL.md#L3)与[全局取图指引](../../internal/mcp/schema.go#L168)，沿用 `snap` 工具级描述和入参 schema。各选择器用实际 O、P 和节点编号替换示例值。严格模式仍裁原位置，局部图片按原屏偏移换算。引擎和协议字段均无变化。

### 本机副本

先核对目录链接及新旧文件的 SHA-256。组合暂存命令被自动审批拦截，改用仅操作指定文件的 `Copy-Item`，保留目录链接。下列变量表示经核对的本机安装文件和 `skill-creator` 自带校验脚本。

```powershell
Copy-Item -LiteralPath 'skills/mobile-use/SKILL.md' -Destination $localSkill
python $validator skills/mobile-use
python $validator $junction.FullName
```

结构校验均通过。按仓库文件、用户入口 `.agents/skills/mobile-use/SKILL.md`、Cherry Studio 实体文件三处回读，均为 14,958 B，SHA-256 `ff318d7188c6e72b62a1b8eb1e1728a109057fc9608a1e7d632ac8947ce4df1f`。原安装副本为 14,998 B，SHA-256 `f2576a0683a7d18a1f291510dbfa42b8b3238f722fb4b89b0e3a01ae29fe1774`。

### 双清单与实机安装

在干净实现提交上执行以下步骤。安装前检查目标手机、原有两条转发、`GET /health`、`POST /api/status`、已安装 APK 和签名。旧会话已结束，收尾完成。`$serial` 代表核对过的 OnePlus 设备。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
adb devices -l
adb forward --list
adb -s $serial install -r build/release/control.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
adb -s $serial forward tcp:18881 tcp:18880
adb -s $serial forward tcp:18883 tcp:18882
adb forward --list
```

两份清单的完整源码提交相同，`source_dirty=false`，发行版与契约一致。目录仍为 14 工具，指纹 `222957900295eb9a791523ffe2892ab8bfcbe89e7c375628f3b1a050ed38ff33`。正式签名证书 SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。

| 产物 | 字节 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | 24,841,608 | `ae9d42540e6244f9f221ec684d1fb976416d5befe655dfd993d69af33cf9174a` |
| `build/mcp-probe.exe` 替换前 | 10,648,064 | `fa9239b348fdb1cff2d98ea6c01b45e2c05d157172a15a09072cf4f1338d5f65` |
| `build/mcp-probe.exe` 替换后 | 10,649,088 | `3398b1e0ee2c342ad1f970db336df83eedb0149ce05ac8fa45b744d1884898ed` |

`install -r` 成功，`dumpsys package` 显示 `0.88.0 / 93` 升至 `0.88.1 / 94`，首次安装时间保持不变。用 `pm path` 与手机 `sha256sum` 回读两个已安装 APK。首次汇总时，转发检查覆盖了用于保存哈希的临时变量，造成一次误报。改用独立变量逐包比对，控制 APK 与正式清单一致，未改动的测试包 `com.mobileuse.probe`（`0.1.0 / 1`）与本机测试 APK 一致。无卸载、清库、密钥更换或重复安装。

## 5. 同类核查与独立进程验证

**已实测。** 每次访问前核对设备与两条原有转发。沿用用户级优先的 `MOBILE_USE_TEST_TOKEN_ONEPLUS`。设备服务 `GET /health` 返回 `ok / 0.88.1 / 63`。分别读取手机 MCP `server/discover` 和 `tools/list`，对比全局正文、工具说明与 schema。新指引中的四个请求均能从手机返回内容独立解析。

| 直接读取的全局指引 | UTF-8 字节 | SHA-256 |
| --- | ---: | --- |
| `0.88.0` | 19,249 | `77e9813fef82e69f0369a735f5204022585d6eacf32b25a8711a4ed770b3baf3` |
| `0.88.1` | 20,379 | `47cdf112ee27c74cf5db488bd7262bdf33caec689a445472e5367469c939556a` |

新 Windows 探针按 `both`、`text`、`structured` 各启动一个独立进程。`$configPath` 代表本次运行的仓库外临时文件，每次均在 `finally` 删除并确认不存在。

```powershell
./build/mcp-probe.exe -transport http-remote -config $configPath -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite snap -result-mode $mode -timeout 480
```

- 三次均核实 `2026-07-28` 的 `server/discover` 及 `2025-11-25`、`2025-06-18` 的 `initialize` 与本次源码指引逐字节相同。两个兼容版本的协议会话删除返回 204、复用返回 404。目录 14 项，工具 description、入参 schema 与只读注解一致。
- 测试仅使用 1264×2780 受控虚拟屏的 `com.mobileuse.probe`。逐组核对折叠节点和 `inspect` 前后范围、四边与四角、原屏矩形、转屏、三个分区、严格身份与 20/21 px 边界、HTTP 与 MCP 单图交付、排队和撤销。每种模式的 47 项均通过，未跳过。

| 模式 | 单图 | 预期无图 | 稳定采样 | 结束状态 |
| --- | ---: | ---: | --- | --- |
| `both` | 39 | 8 | 五类各 20/20，另各预热一次 | `complete` |
| `text` | 39 | 8 | 仅 `both` 采样 | `complete` |
| `structured` | 39 | 8 | 仅 `both` 采样 | `complete` |

合计 117 次单图、24 次无图。每组无图项为越界、移动 21 px、改型号、改订单号、旧屏、排队中旋转、取消和 `end` 撤权。每次用 `end` 结束原会话后确认收尾完成，点击计数为零。最终 `can_start=true`，`execution`、`tasks`、`recents`、`display` 均为 `confirmed`，没有活动测试页或可见的测试最近任务。保留部署前已有且归属相同的两条转发。实测后复核两份清单通过。

## 6. 未覆盖项与原因

本次只更新说明和发布标识。未调整 `snap` 工具说明、入参 schema、协议或引擎，无新增 `outputSchema`。未引入其他业务应用、设备或 Agent E2E 评测。自动套件 F 以 `end` 验证排队撤权，未重复操作控制页的用户 STOP。该路径的独立实测见[原功能记录](snap-node-and-region.md#32-控制-app-的用户-stop)。

本机 Skill 已更新到磁盘。未重启依赖 Agent、修改其配置或强制重连，未确认其现有会话的缓存刷新和自动触发行为。独立探针结论仅适用于新进程。
