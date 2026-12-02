# 控制 App「接入信息」卡片优化与「运行详情」补齐验证记录

涉及实机与发布交付。正式包 `0.46.0`、共同契约 `37`、Android `versionCode=48`。实现提交 `9e7a01f697aff505bee144beac614f8bf7aba23d`，基线 `3972a8f`。归档提案见 [README.md](../proposals/implemented/access-card-and-runtime-details-redesign/README.md)，离线预览参考见 [access-card-preview.html](../proposals/implemented/access-card-and-runtime-details-redesign/preview/access-card-preview.html)。

---

## 1. 单测、静态检查与反向对照

- **版本生成核验**：修改 `release/versions.json`（`release_version=0.46.0`、`contract_version=37`、`android_version_code=48`、`source_commit=3972a8f`），运行 `./scripts/generate-version.ps1` 与 `./scripts/generate-version.ps1 -Check` 通过。
- **Android JVM 与 Web 前端测试**：在最终代码上执行 `./android-control/test.ps1` 全绿：
  - **14 项纯 JVM 测试**全部通过（含 `UiSnapshotCodecTest` 的 `selfDeployProjectionIsControlledAndTokenFree` 与 `selfDeployStaysOutOfRuntimeSummary`）；
  - `pnpm --dir android-control/web exec tsc --noEmit` 零诊断通过；
  - **61 项 Vitest**（`source-guard.test.ts` 7 项 + `App.test.tsx` 54 项）全部通过，覆盖路线 B 折展/复位、冷启动与轮换 `stopped` 不误报红灯、`bridge: 'lost'` / `userService: false` / `shizuku.state: 'denied'` / 顶层故障自动展开与 `accessBadge` 对齐，以及 `RuntimeSheet` 第五分组 8 行状态与防泄露断言。
- **反向对照**：临时删除 [Home.tsx](../../android-control/web/src/Home.tsx) 中 `allHealthy` 的 `deploy!.shizuku.bridge === 'connected'` 条件后执行 `pnpm --dir android-control/web test`，`App.test.tsx` 在 `bridge: 'lost'` 自动展开断言处按预期失败；还原后全绿。
- **Go 测试**：
  - 全量非 `internal/engine` Go 包（`cmd/device-mcp`、`cmd/device-service`、`internal/android`、`internal/android/shizuku`、`internal/client`、`internal/device`、`internal/eventlog`、`internal/httpapi`、`internal/imaging`、`internal/mcp`、`internal/observation`、`internal/process`、`internal/protocol`、`internal/store`、`internal/treetext`、`scripts/mcp-probe`）在 `GOEXPERIMENT=jsonv2` 下全部通过；
  - 定向运行 `go test -v ./internal/engine -run TestContractVersionMatchesGenerated` 通过（0.063s）；
  - 记录两次完整 `go test ./...` 失败/超时现象：首轮未设 `-timeout` 在 10 分钟处超时；第二轮显式传 `-timeout 15m` 时 `internal/engine` 发生 `TestRecoveryPendingCreateCannotExpireAwayReportedDisplay` 失败（`recovery_test.go:259`）且整包于 `900.951s` 超时。按用户随后要求，本次非引擎修改不再重跑全量 `internal/engine`。

## 2. 产物构建、清单核验与主机磁盘替换

在干净实现提交 `9e7a01f697aff505bee144beac614f8bf7aba23d` 上由主代理亲自构建与核验：

- `./scripts/build-release.ps1` 与 `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` 均 **PASS**：
  - `control.apk`：`23,006,437` 字节，SHA-256 `cc5bb7dc7673f82e8ad1ad730a8592c13f02114a69da4574e8728d655baac170`，`release_version=0.46.0`、`contract_version=37`、`android.version_code=48`、`source_dirty=false`；
  - 正式签名证书 SHA-256：`85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`；
  - 工具目录：`13` 项，SHA-256 `19cb4aa389e227cda892d727a270aa118c57951d0434c282169a819c6526ebae`。
- `./scripts/build-host-tools.ps1` 与 `./scripts/build-host-tools.ps1 -VerifyOnly` 均 **PASS**：
  - 磁盘替换 `build/mcp-probe.exe`（`probe_sha256=2f84996a439f13376df8b397315a35b1ab9ca2a91814812e83a99702d2aa1240`），`build/host-tools-manifest.json` 与手机清单互为同源同目录 companion。
- **依赖方切换说明**：本验证仅覆盖磁盘 `build/mcp-probe.exe` 替换与独立探针运行；任何依赖本仓库产物的外围 Agent 宿主进程重启、重连与配置更新由用户处理，不以磁盘替换代替宿主切换。

## 3. OnePlus PKR110 实机部署与独立探针闭环

- **环境**：OnePlus PKR110（`3B1F4SE75CY4B0NW`，Android 16 / API 36，无 root）。
- **同签名覆盖安装与私有数据保留**：
  - 升级前包版本 `0.45.0 / versionCode=47`；执行 `adb -s 3B1F4SE75CY4B0NW install -r build/release/control.apk` 后，核验包版本 `0.46.0 / versionCode=48`，设备端 `pm path` APK SHA-256 为 `cc5bb7dc7673f82e8ad1ad730a8592c13f02114a69da4574e8728d655baac170`（与发布清单逐字节一致）；
  - 启动 `com.mobileuse.vnext/.MainActivity` 后实机截图确认既有消息（`共 2 条`）与自部署授权配置完整保留。
- **实机界面与交互核验**：
  - **「接入信息」排版与主题**：深色与浅色模式下，`HTTP-MCP`（带 `推荐` 标签）与 `裸 HTTP` 均独占单行完整展示且左边缘垂直对齐，无 `/m` + `cp` 断裂；`接入密钥` 槽位独立居中展示 `••••••`，无折行；点击 `HTTP-MCP` 复制按钮弹出 `已复制 HTTP-MCP 地址`。
  - **路线 B 组件状态**：默认就绪态收起为 `组件状态  Shizuku 与双服务正常`；点击展开显示 5 枚胶囊（`Shizuku 已授权`、`UserService · 已连接`、`桥接已连接`、`本机服务 · 运行中`、`HTTP-MCP · 运行中`），无 `Shizuku：Shizuku` 重复前缀；再次点击收起。
  - **「运行详情」第五分组**：打开抽屉滚动至底部，实机截图确认第 5 分组 `自部署与组件状态` 渲染全部 8 行（`后台监督：已发布 · 配置就绪`、`Shizuku：Shizuku 已授权`、`UserService：已连接`、`本地桥接：桥接已连接`、`本机服务：运行中`、`HTTP-MCP：运行中`、`密钥状态：已就绪`、`监督故障：无`），不含入口地址与任何令牌。
  - **「关闭后台」与恢复**：点击右侧描边按钮 `关闭后台` 弹出二次确认框；确认后进入 `后台未运行` / `双服务已停止`（操作按钮正确禁用），`18881` 与 `18883` 均不可达；点击底部 `启动后台服务` 后恢复 `服务就绪`，`18881/health` 返回 HTTP `200`（`release_version="0.46.0"`），匿名 `POST 18883/mcp` 返回 HTTP `401`。
  - **人工查看/隐藏与密钥轮换确认**：用户手动在实机测试了密钥「查看 / 隐藏」与「重新生成」流程并确认界面表现正常。
- **独立远程探针验证**：
  - 建立 `adb forward tcp:18881 tcp:18880` 与 `adb forward tcp:18883 tcp:18882`，使用用户在实机轮换后提供的临时鉴权凭据写入工作区外临时配置（未入库），执行 `./build/mcp-probe.exe -transport http-remote -config <临时配置> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json`，**全部 32 项检查输出 `RESULT PASS`**（覆盖 `401`/`403`/`200`、双清单工具目录指纹匹配、`status` `can_start=true`、虚拟屏 `start -> app_find/app_list -> observe -> snap -> wait_for -> shell -> timeline -> inspect -> act(BACK) -> end -> cancel`）。
  - 探针完成后已立即删除临时配置并清理 `18881`/`18883` 端口转发；该临时令牌随后由用户在实机自行轮换。

## 4. 证据边界与未在本轮构造项

- **实机未单独注入的异常流**：无 root 设备未实机构造服务端异常退出码、`bridge === 'lost'` 瞬间态或 Shizuku 撤权再授权；上述分支均由前端 `App.test.tsx`（含反向对照）与静态交互预览覆盖。
- **未修改 `docs/`**：按提案 §6.5 与用户当次明确确认，本轮不触动任何 `docs/` 文件。
