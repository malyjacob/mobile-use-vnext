# 发布与回退

## 1. 发布单位

手机交付目录 `build/release/` 包含正式签名的 `control.apk`（包名 `com.mobileuse.vnext`）与
`manifest.json`。APK 内含控制界面、Shizuku UserService、虚拟屏显示服务和四项受清单保护的载荷：

| APK 条目 | 用途 |
| --- | --- |
| `lib/arm64-v8a/libdevice_service.so` | 设备服务 |
| `lib/arm64-v8a/libdevice_mcp.so` | 手机 Streamable HTTP MCP 适配器 |
| `assets/shizuku/u2.jar` | 固定 uiautomator 制品 |
| `assets/shizuku/applist.dex` | 固定应用清单制品 |

两个 Go 可执行文件以 linux/arm64、`CGO_ENABLED=0` 构建，随 APK 由 Android 安装并由控制 App
启动。Windows 单独交付同一源码提交构建的 `build/mcp-probe.exe` 及其清单。探针通过手机的
HTTP 服务验证发行产物。客户端连接方式见 [Agent 接入指南](integration.md)。

## 2. 单一版本源

[release/versions.json](../release/versions.json) 记录发行号 `0.50.0`、共同契约号 `39`、
Android versionCode `52` 和版本冻结基线 `03add4f`。清单的 `source_commit` 是构建时的完整
HEAD。发行号仅标识产物。普通接口和控制同步要求共同契约号精确匹配，最小 STOP 独立受理。
MCP 的 `result v4`、`tree v5`、`inspect v3` 和 `shell v2` 是各自的文本编码版本。

使用 `scripts/generate-version.ps1` 同步 Go、Java 和 XML 常量及 AndroidManifest 的 versionCode。
生成文件随源码提交，使用 `scripts/generate-version.ps1 -Check` 检查一致性。新增或改变
`/api/*` 请求/响应字段、严格接入规则或控制同步契约时，必须递增 `contract_version`；发行号与
Android versionCode 随同一次发行递增。当前契约为 `contract_version=39`、
`release_version=0.50.0`、`android_version_code=52`。

## 3. 构建与清单

在同一干净提交的工作树执行：

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

构建使用 Go 1.27 系列（`GOEXPERIMENT=jsonv2`）、JDK 17、Android SDK 平台 37.0、
build-tools 36.0.0、Node 24 与 pnpm 11。手机构建委托 `android-control/build.ps1`，通过锁文件
安装 Web 依赖并构建 `assets/ui/`，编译 Java、组装载荷、对齐 APK 后签名。正式签名使用仓库外的
PKCS12 密钥库，证书须匹配 [证书指纹](../release/release-signing.json)。签名可从 Windows 用户
环境变量 `MOBILE_USE_RELEASE_KEYSTORE`、`MOBILE_USE_RELEASE_KEY_ALIAS` 和
`MOBILE_USE_RELEASE_KEYSTORE_PASS` 读取。密钥库及密码存放在发布机的私有位置。

- 手机清单格式为 `mobile-use-vnext-release`，格式版本 `1`。它记录共同版本、源码、构建目标、
  SDK/协议、Android 包名和签名指纹、工具目录指纹及 `control.apk` 的 SHA-256 和字节数。
  核验要求干净工作树与完整源码提交精确匹配，并校验 APK 身份、签名、对齐、载荷及 APK 内嵌的
  `assets/self-deploy/manifest.json`。
- Windows 清单 `build/host-tools-manifest.json` 格式为 `mobile-use-vnext-host-tools`，格式版本
  `1`。它记录 Windows/amd64 构建目标及 `mcp-probe.exe` 的 SHA-256 和字节数。
  `-VerifyOnly` 同时核验手机清单，比较源码提交、发行号、契约号及工具目录指纹；
  `-AllowDirtySource` 生成的开发清单无法通过正式核验。
- 工具目录包含 13 个工具。独立探针通过线上 `tools/list` 核对工具目录，通过 `server/discover`
  核对 server instructions。依赖宿主重新发现工具需要重新建立连接。私有配置、令牌、账本、消息、
  日志和观察内容均在发布清单之外。

控制 App 检查入口为 `android-control/test.ps1`，包含 JVM、TypeScript 与 Vitest，`-SkipWeb`
只运行 JVM 部分。Go 全量测试分别执行 `scripts/test-nonengine.ps1` 和
`scripts/test-engine.ps1`，后者将引擎顶层测试按 `Test` 后的首字母分成六组并行执行。

## 4. 部署顺序

1. 构建并核验手机和 Windows 探针的清单。升级前暂停新会话，对活动会话执行 `end` 或在
   控制 App 点「停止操作」。旧逻辑交接最多 5 秒，按原会话保留其执行、任务、最近任务与显示的收尾事实。
2. 执行 `adb install -r build/release/control.apk`，或将已核验的 APK 交给手机安装器进行同签名
   覆盖安装。多设备连接时使用 `adb -s <设备序列号>` 明确目标。安装失败时保留现场，禁止卸载、
   清除 App 数据或删除账本来解决签名、版本或配对问题。
3. 打开控制 App，确认 Shizuku 已运行并授权，开启停止通知并确认显示模式。查看「接入信息」和
   「运行详情」，核对版本和组件状态，然后读取 `/health` 与 `status`。服务可达和
   `can_start=true` 是两项不同的检查。
4. 确认磁盘上的 `build/mcp-probe.exe` 通过主机清单核验，再转发服务与手机 MCP 两个端口，
   运行独立探针和覆盖变更行为的最小实机闭环。命令见 [运行手册](runbook.md#6-windows-独立探针)。
   分别记录磁盘替换、独立进程结果和依赖宿主是否已切换。依赖 Agent 的配置与重连由其使用者处理。

## 5. 失败与回退

覆盖安装保留 App 私有配置、配对、账本、消息和偏好。服务重启后，未确认消息继续按原 ID 投递，
旧会话归属按恢复屏障处理。主屏共享须在 App 重建后重新确认。

回退使用已核验且与安装签名、Android 版本策略和现存账本兼容的 APK，仍按覆盖流程恢复。
若系统拒绝版本降级，使用满足 versionCode 约束的前滚发行。账本写版本为 5，保留其已有退休
归属和未知事实。回退后重新核对普通契约和准入，再用新 P 启动会话。
