# Shizuku 专题 03：签名 APK 内的 Go 运行与 Shizuku 通道

日期：2026-12-01。实现提交：`1d06abf`（`feat(android-control): 实现 Shizuku 03 APK 运行探针（契约 37 不变）`）。
提案：[03-apk-runtime-probe.md](../../proposals/implemented/shizuku-self-deploy/03-apk-runtime-probe.md)（已实现）。
提案修订提交：`9841acd`；提案经三轮独立只读审阅收敛为可开工。依赖：无编码前置；实机基线含 01（`ffd0095`）与 02（`9faa59c`）。

## 1. 范围与授权

用户 2026-12-01 确认按修订稿开工，当次范围：**只做定向测试**（不执行全库 `go test ./...`）；结果回传用屏幕摘要 + App 内只读回环结果页；安装与 Shizuku 授权弹窗由实现 agent 经 `adb` 点击；AF_UNIX 同 UID 对端用独立只读 Go 探针；验证后停进程、解绑、删临时目录并卸载。R2 若被拒即停下汇报。另按用户要求把安装拦截与授权弹窗自动化进 `run.ps1`。

分诊：本阶段是**取舍**（新增诊断能力与打包方式），由提案覆盖；未涉及规范变更，未改 `docs/`、`release/versions.json`、`cmd/`、`internal/`。

## 2. 单元、集成与构建自检

环境：Windows 宿主；JDK 17（`D:\Android\Jdk\17`）；Android SDK `android-37.0` 与 build-tools `36.0.0`；Go `1.27.1 windows/amd64`、`GOEXPERIMENT=jsonv2`。

| 命令 | 真实结果 |
| --- | --- |
| `pwsh -File android-control/runtime-probe/test.ps1` | `BoundedStreamReaderTest PASS`、`StreamVerdictTest PASS`（`javac --release 8` + `java`，不需要 Android SDK/设备） |
| 反向对照：临时移除 `StreamVerdict` 的 `read.bytes < expectedBytes → TRUNCATED` 分支 | `BoundedStreamReaderTest` 失败：`AssertionError: early verdict`（`BoundedStreamReaderTest.java:65`），exit 1；复原后同一命令两个 `PASS` |
| `GOEXPERIMENT=jsonv2 go build ./...` | exit 0（`!linux` 桩使 Windows 构建成立） |
| `go vet ./android-control/runtime-probe/go/unixprobe` | exit 0 |
| `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOEXPERIMENT=jsonv2 go build ./android-control/runtime-probe/go/unixprobe` | exit 0 |
| `gofmt -l android-control/runtime-probe/go/unixprobe` | 无输出（格式化后） |
| `pwsh -File android-control/runtime-probe/build.ps1` | APK `22,655,604 B`、SHA-256 `5a56782e53b27fc9f05fd7e945e5338cf9549a81951a69d26d084a40c086e669`、`versionName=0.44.0-probe`、`versionCode=1` |

构建自检（脚本断言，实跑通过）：三个 `lib/arm64-v8a/*.so` 为 STORED（`compressed == size`）；`zipalign -c -P 16 -v 4` 三个条目落在 `65536`、`9453568`、`19234816`（16 KB 对齐）；`apksigner verify` v3 通过、证书 `CN=Mobile Use Probe Development`（SHA-256 `a6d51bcf236b6084262c6381530b984e0f2f4e7f341ebd7e4386d125f987ab22`）；`aapt2 dump badging` 得 `native-code: 'arm64-v8a'` 且无 `application-debuggable`；`aapt2 dump xmltree` 得 `extractNativeLibs(...)=true`、`debuggable(...)=false`，并含自写的 `rikka.shizuku.ShizukuProvider`、authority `com.mobileuse.vnext.probe.shizuku`、`API_V23` 与 `V3_SUPPORT`。

ELF 哈希与构建输入、设备侧 `exec.*_sha256` 一致：

- `libdevice_service.so` 9,765,024 B `744439452d8b3dbb714453932e80b3543b54d2163a80ad58ac88646c3992840e`
- `libdevice_mcp.so` 9,371,808 B `f02536c75f9b90edf4f514442f55655524fb1c32e5780a0ad3a4542d7c3a75e0`
- `libunixprobe.so` 3,411,660 B `2a17f6424da037e78952925cb06afc0493b3ff8fa01e72321e1aff7d810e434d`

## 3. 实机

设备：无 root `OnePlus PKR110`，Android 16 / API 36，构建类型 `user`，`Enforcing`，物理屏 `1264×2780`；ADB shell UID `2000`。目标机 Shizuku `13.6.0.r1086.2650830c`，ADB 模式运行；探针使用的客户端常量 `SERVER_VERSION=13`、`SERVER_PATCH_VERSION=5`。

### 3.1 部署与弹窗交互（用户要求记录）

1. **安装会被系统拦截。** 首次新装（同签名 APK `8434ffad…`）被 ColorOS 包详情页拦截：`com.oplus.appdetail/.model.guide.ui.InstallGuideActivity` 先显示“正在准备…”约数秒，随后出现按钮 `继续安装`（bounds `[84,2486][618,2640]`）与 `取消安装`。按 §9.1 用 `adb exec-out screencap` 定位、`adb shell input tap 351 2563` 点击 `继续安装` 后安装完成。**后续同签名 `adb install -r`（含脚本后台安装）为静默**：`Performing Incremental Install` / `Streamed Install` / `Success`（`build-probe/runs/install.log`）。`run.ps1` 对两种情形都处理。
2. **启动探针会弹 Shizuku 授权框。** 前台为 `moe.shizuku.privileged.api/moe.shizuku.manager.authorization.RequestPermissionActivity`，按钮 `始终允许`（`[200,1433][1064,1629]`）与 `拒绝`（`[200,1643][1064,1839]`）。`run.ps1` 在 1–3 秒内按轮次点击其一。
3. **一次手动流程的操作事实**：先用 `uiautomator dump` 定位再点“拒绝”，dump 耗时使探针 30 秒等待先到期，首轮记 `permission_state=timeout`；改由 `run.ps1` 快速点击后得到干净的 `permission_state=denied`。探针对未授权只给有界失败：不绑定 UserService、不产生 UID 2000 证据。

两轮使用同一安装（同一 APK、同一 UID `10044`），由 `run.ps1` 驱动；结果文件在已忽略的 `android-control/build-probe/runs/`。

### 3.2 A. 第一轮（拒绝）

命令：`pwsh -File android-control/runtime-probe/run.ps1 -Permission deny`

| 项目 | 事实 |
| --- | --- |
| App 身份 | UID `10044`，`debuggable=false`，`extract_native_libs=true`，ABI `arm64-v8a`，`nativeLibraryDir=/data/app/~~BGWavLHwq5fvonJpQgds-w==/com.mobileuse.vnext.probe-oyqPa7zkiXH0fXi4IfbLfw==/lib/arm64` |
| Go 进程 | 两个 `-version` 均 `0.44.0`、exit 0；ELF 摘要与构建输入一致 |
| 设备服务 | `/health` `status=ok`、`contract_version=37`、`release_version=0.44.0`；`POST /api/status {}`（agent Bearer + 契约头）`can_start=false`、`blocking_code=recovery_pending` |
| 目录锁 | 同配置第二实例 exit `3`；随后原实例 `/health` 仍 200 |
| MCP | 未认证 `401` + `WWW-Authenticate: Bearer`；认证 initialize `200`、`text/event-stream`、`protocolVersion=2025-11-25`、`serverInfo.name=mobile-use-vnext` |
| AF_UNIX | Go 监听 `files/probe.sock`、`mode=600`；两侧 `SO_PEERCRED` 均为 `10044`；token 回显一致；Go 退出码 0 |
| Shizuku | binder 存活；`permission_requested=true`、`permission_state=denied`；无绑定、无 UserService、无数据流 |
| 停止 | 设备服务 `sigterm`/exit 0/端口关闭；MCP `destroy`/exit 0/端口关闭 |

证据：`run-1-deny.json`、`run-1-deny-host.txt`（ps 仅 App 进程；`19880`/`19882` 无监听；`19884` 由 App 监听）。

### 3.3 B. 第二轮（允许）

命令：`pwsh -File android-control/runtime-probe/run.ps1 -Permission allow -NoInstall -Uninstall`

| 项目 | 事实 |
| --- | --- |
| Go/锁/MCP/AF_UNIX | 与第一轮相同（`health=ok`、`can_start=false`、锁 exit 3、MCP `401` + `2025-11-25`、AF_UNIX `600` 双向 `10044`） |
| Shizuku | `permission_state=granted`；UserService UID `2000`、PID `22055`、SELinux `u:r:shell:s0`、tag `mobileuse-probe`、suffix `probe` |
| 精确退出码 | `/system/bin/sh -c 'exit 0'` → `0`；`'exit 7'` → `7` |
| 2 MiB 样本 | `full` `complete`/2,097,152/摘要一致；`early_close` `truncated`/524,288；`over_limit` `over_limit`/1,048,576 |
| 真实截图 | `complete`、148,510 B、PNG 签名 + IHDR `1264×2780`（只在内存核对，不落盘入库） |
| 解绑/重绑 | `unbindUserService(..., true)` 后 `onServiceDisconnected=true`；重新绑定成功；主机 `ps` 无该 UserService 进程 |
| 停止 | 设备服务 `sigterm`/exit 0/端口关闭；MCP `destroy`/exit 0/端口关闭 |
| 清理 | `adb uninstall` `Success`；`pm path` 为空；`19884` 转发移除 |

证据：`run-2-allow.json`、`run-2-allow-host.txt`。后者记录：运行后仅 App 进程（UID `10044`）；`/proc/net/tcp` 中 `4DA8`/`4DAA` 无 `0A` 监听（仅客户端 `TIME_WAIT`/`CLOSE_WAIT`），`4DAC`（19884）由 UID `10044` 监听；`nativeLibraryDir` 三个 `.so` 为 `-rwxr-xr-x`、标签 `apk_data_file`。

## 4. 证据边界

- 只覆盖当前 OnePlus/API 36/`user`/`Enforcing` 与 Shizuku 13.6 ADB 模式；其他 ROM/Shizuku 版本不同。
- **R2 只证明**：安装器把三个 ELF 提取到 `nativeLibraryDir` 并置 `0755`/`apk_data_file`，App UID 能执行它们并得到预期版本与退出码。不推广为“App 可执行任意私目录代码”。
- 截图只做内存检查（PNG 签名、IHDR 宽高、长度、与服务侧摘要相等）；摘要相等证明字节一致，不证明画面内容。
- 未制造 **Shizuku 服务端整体失联/Binder 死亡**；只覆盖授权拒绝与解绑/重绑。未验证 App 作为文件系统 `AF_UNIX` 服务端（`LocalServerSocket` 只支持抽象命名空间）；本轮方向固定为 Go 监听 + App 连接。
- `destroyForcibly()` 强制停止路径未执行；两轮均为优雅退出（`sigterm`/`destroy` 均 exit 0，说明该 ROM 的 `Process.destroy()` 走 SIGTERM）。
- 未执行全库 `go test ./...`（用户范围）；引擎、HTTP、MCP 未改。
- 未执行屏幕输入、应用生命周期、虚拟屏、STOP 和手机无电脑部署；属 04–07 验收面。
- 观察到的 `blocking_code=recovery_pending` 只用于证明 `can_start=false`，不构成恢复或会话准入结论。
- 设备串号、原始 stdout/stderr、截图与令牌不入库；结果 JSON/主机检查只在已忽略的 `build-probe/runs/`。
- 未改 `docs/`；契约 37、发行 `0.44.0`、Android `versionCode 46` 不变，不触发文档审计门禁。

## 5. 交接

- 04 可使用本记录中“已实测”的项：App UID 从 `nativeLibraryDir` 执行实际 Go 制品；私有目录 + `flock` 竞争（exit 3）；`/health`、`status` 的 `can_start=false` 与 MCP `401`/legacy `initialize`；`files/` 下 `0600` AF_UNIX 的同 UID 双向 `SO_PEERCRED`（支持 I1 在“Go 监听 + App 连接”方向成立）；Shizuku UserService 的 UID 2000、精确退出码与 `ParcelFileDescriptor` 有界流；App 侧 SIGTERM 停止与端口关闭。
- 04 仍需自行完成：Shizuku 失联/会话撤权、固定 uiautomator 的进程承载、I1/I2 最终拍板、STOP 时序。
- 07 仍需自行完成：正式打包/签名、覆盖升级、手机无电脑部署闭环；探针不是发布制品，不入 `build/release`。