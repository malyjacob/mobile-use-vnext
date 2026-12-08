# `ShizukuU2Main` 剪贴板监听移除与 Issue #37 收口验证记录

**是否涉及实机**：是（Redmi `24117RK2CC`，HyperOS 3.0 / Android 16，Root 模式 UID 0，同签名覆盖安装 `0.61.0/63`，完成主屏与虚拟屏剪贴板全闭环及同源 Windows 独立进程 HTTP MCP 探针验收）。

2026-12-09 在 Windows amd64、Go 1.27.1（`GOEXPERIMENT=jsonv2`）、PowerShell 7.6.6、Redmi `24117RK2CC`（Android 16，Root UID 0）完成验证。发行版 `0.61.0`，共同契约 `47`，Android versionCode `63`。

- **实现提交**：`9f5055776ace044371e966bdb276acb9a6123b19`（分支 `master`，双清单均记录 `source_dirty=false`）。
- **流程说明**：按用户讨论后明确指示跳过提案流程，直接完成根因归因、先红复现、修复、独立文档审计、集中全量测试、发布构建与实机闭环验证；关联 Issue #37。

---

## 1. 缺陷归因与已实现范围

### 1.1 根因归因（实机 + 字节码定位）

1. **直接触发点**：`android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java:155-161` 启动时实例化固定 `u2.jar` 中的 `com.wetest.uia2.stub.AutomatorServiceImpl`。
2. **`u2.jar` 内部副作用**：`AutomatorServiceImpl.<init>`（`classes8.dex`）注册全局 `IOnPrimaryClipChangedListener`（`AutomatorServiceImpl$1`），每当整机剪贴板变化即回调 `proxy.wrappers.ClipboardManager.getText()`（`classes2.dex`，硬编码 `callingPackage="com.android.shell"`）并将结果以 `Ln.i("clipboard changes to:" + text)` 输出至 `logcat`（tag `uidumper`）。
3. **双模式后果**：
   - **Root 模式（UID 0，Redmi `24117RK2CC` 实测复现）**：`ShizukuU2Main` 以 `UID 0` 运行，复制后约 4 ms 回调以 `UID 0` + `com.android.shell` 访问 `IClipboard`，触发 Android `ClipboardService` 输出 `Could not grant permission to primary clip. Clearing clipboard. pkg = com.android.shell`，将全机剪贴板清空为 `null`，导致主屏与虚拟屏上所有 `CTRL+C/V`、`COPY/CUT/PASTE` 与长按「复制/粘贴」全部失效。
   - **Shell 模式（UID 2000，如 OnePlus `PKR110`）**：`UID 2000` 匹配 `com.android.shell` 且持有 `READ_CLIPBOARD_IN_BACKGROUND`，虽不清空剪贴板，但会在后台读取全机剪贴板并将明文打印进 `logcat`，构成隐私泄露风险。
4. **同类核查与 Issue #37**：
   - Go 后端（`internal/android/`）实际仅调用 `dumpWindowHierarchy`、`getTextOnDisplay`、`setTextOnDisplay` 三个 JSON-RPC，从未调用 `u2.jar` 的任何剪贴板 RPC。
   - `internal/mcp/schema.go:544`、`skills/mobile-use/SKILL.md:96` 与 `docs/mcp.md:51` 此前仍将 `shell` 描述为可用于剪贴板，而 Android 16 `ClipboardService` 未实现 `cmd clipboard` shell 命令（`exit_code=0` 返回 `No shell command implementation.`），对应 Issue #37。

### 1.2 已实现修复

1. **严格白名单代理（零改动 `u2.jar`）**：
   - `ShizukuHierarchyXml.createService` 替代 `wrapService`，仅暴露 `dumpWindowHierarchy(boolean)`、`dumpWindowHierarchy(boolean, int)`、`getTextOnDisplay(...)`、`setTextOnDisplay(...)` 与 `Object` 基础方法；其余未列示 RPC（含 `getClipboard`/`setClipboard`/`pasteClipboard`）统一抛 `NoSuchMethodException`，`serviceFailure` 支持递归解包 `InvocationTargetException` 与 `UndeclaredThrowableException`。
   - `ShizukuHierarchyDumper` 在构造阶段配置与原服务一致的 5 项 `Configurator` 超时（`0`/`0`/`500`/`200`/`0`），并实现 `DisplayTextService` 直接反射调用 `u2.jar` 中静态方法 `DisplayBoundTextService.getTextOnDisplay` / `setTextOnDisplay`。
   - `ShizukuU2Main` 彻底移除对 `AutomatorServiceImpl` 的实例化，不注册全局剪贴板监听器。
2. **Issue #37 文案收口**：
   - 清理 `internal/mcp/schema.go`、`skills/mobile-use/SKILL.md` 与 `docs/mcp.md` 中 `shell` 用于剪贴板的误导表述，明确不支持 `cmd clipboard` 且 UI 复制粘贴请走 `act.key`；更新 `docs/architecture.md` 对 `ShizukuU2Main` 白名单代理的描述；更新工具目录指纹基线为 `6d5e804679710094e698c2301b210a2923b52ad78707602cec21ebd0c6367d43`。
3. **版本推进**：`release/versions.json` 推进至 `0.61.0` / 契约 `47` / versionCode `63`（基准 `485ad45`），同步生成常量与 7 份 `docs/` + `README.md` 版本基线。

---

## 2. 已单测（含先红证据）

### 2.1 先红复现

在修复前，于 `ShizukuHierarchyXmlTest` 新增 `rejectsClipboardRpc()` 用例执行 `pwsh ./android-control/test.ps1 -SkipWeb`，在旧 `wrapService` 下复现失败：

```text
Exception in thread "main" java.lang.AssertionError: unlisted clipboard RPC must be rejected, got: leaked-secret
	at com.mobileuse.vnext.shizuku.ShizukuHierarchyXmlTest.rejectsClipboardRpc(ShizukuHierarchyXmlTest.java:195)
```

### 2.2 集中全量测试结果

| 命令或检查 | 实际结果 |
| :--- | :--- |
| `pwsh ./scripts/generate-version.ps1 -Check` | PASS（`release=0.61.0 contract=47 android_version_code=63`） |
| `pwsh ./android-control/test.ps1 -SkipWeb` | PASS（19 项纯 JVM 测试全绿，含 `ShizukuHierarchyXmlTest` 路由与拒绝 `getClipboard`/`setClipboard`/`echo`） |
| Android SDK 37 `javac` 校验 4 个 `shizuku` 包装类 | PASS（零错误） |
| `GOEXPERIMENT=jsonv2 go vet ./...` | PASS |
| `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | PASS |
| `pwsh ./scripts/test-nonengine.ps1` | PASS（17 个非引擎包全部 `ok`，含 `internal/mcp` 目录指纹与发现字节预算 `<=20,000 B` 校验） |
| `pwsh ./scripts/test-engine.ps1` | 首轮 15/16 组通过、未改动包 `G1c` 偶发 `TestActRevalidateTransientSingleRetryAndStop/stop_interrupts_wait` `synctest` 退出竞态；复跑全量 16 组 884 顶层用例全部 `ok`（wall `97.8s`） |

---

## 3. 已实测

### 3.1 构建与双清单核验（干净提交 `9f50557`）

```powershell
pwsh ./scripts/build-release.ps1
pwsh ./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh ./scripts/build-host-tools.ps1
pwsh ./scripts/build-host-tools.ps1 -VerifyOnly
```

两项核验均 `PASS`：`release=0.61.0 contract=47 vc=63 source_commit=9f5055776ace044371e966bdb276acb9a6123b19`，工具目录 `14/6d5e804679710094e698c2301b210a2923b52ad78707602cec21ebd0c6367d43`，签名证书 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。

| 制品（磁盘替换） | 字节数 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | `23,170,277` | `b2a90192a9ef8daee01bfaf841026c9f2bd3edfe5369ae8b4e3630e1c8e7f03a` |
| `build/mcp-probe.exe` | `10,053,120` | `f65a9e27cc3026db00cd6e616d4d7fe0483497882a6d1d08ce612d4e146d6c7e` |

### 3.2 手机同签名覆盖安装与启动核验（Redmi `24117RK2CC`，HyperOS 3.0 / Android 16）

```powershell
adb -s 17efb04a install -r build/release/control.apk
adb -s 17efb04a shell am start -n com.mobileuse.vnext/.MainActivity
```

- 覆盖安装前：`versionCode=62`、`versionName=0.60.0`、`firstInstallTime=2026-12-03 07:59:15`；
- 覆盖安装后：`Success`，`versionCode=63`、`versionName=0.61.0`、`firstInstallTime=2026-12-03 07:59:15`（App 私有数据、密钥、账本与消息保留）；
- `/health` 返回 `{"status":"ok","contract_version":"47","service_instance_id":"d4b9826f-450f-46eb-b1ef-bd9e48a4c8e7","release_version":"0.61.0"}`；
- 新 `ShizukuU2Main` 进程以 `root`（UID 0）运行（PID `14490`）。

### 3.3 Windows 独立进程探针（双端口转发直连手机 HTTP MCP）

```powershell
adb -s 17efb04a forward tcp:18881 tcp:18880
adb -s 17efb04a forward tcp:18883 tcp:18882
./build/mcp-probe.exe -transport http-remote -config <临时探针配置> `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -result-mode text
```

`RESULT PASS`。关键明细：

- `service_remote contract=47 release=0.61.0 process_managed=false`；
- `auth_missing status=401`、`origin_denied status=403`、`origin_allowed status=200`、`wrong_token_rejected status=401`；
- `catalog tools=14 names=set_equal description=identical schema=semantic_equal`；
- 两份清单 `count=14 release=0.61.0 contract=47 sha256=match`，目录指纹 `6d5e8046…`；
- `start`、`app`、`observe`、`snap`、`wait_for`、`shell`、`timeline`、`inspect`、`act`、`end` 与取消路径全部 `PASS`。

### 3.4 红米 Root 模式（UID 0）剪贴板主屏与虚拟屏全闭环

| 验证项 | 修复前（`0.60.0`） | 修复后（`0.61.0`） |
| :--- | :--- | :--- |
| 虚拟屏 `ProbeActivity` `CTRL+C/V` | 失效（值不变） | PASS（`REDMI_FIX_1` → `REDMI_FIX_1REDMI_FIX_1`） |
| 虚拟屏 `ProbeActivity` `COPY/PASTE` | 失效（值不变） | PASS（`REDMI_FIX_2` → `REDMI_FIX_2REDMI_FIX_2`） |
| 虚拟屏 `ProbeActivity` `CUT → PASTE` | `CUT` 清空后 `PASTE` 无效 | PASS（清空为提示词后再 `PASTE` 恢复 `REDMI_FIX_2REDMI_FIX_2`） |
| 虚拟屏 `ProbeActivity` 长按 UI `复制/粘贴` | `粘贴` 按钮不出现 | PASS（`复制` 后再次长按出现 `粘贴`，贴出 `UI_COPY_OKUI_COPY_OK`） |
| 虚拟屏跨应用 `Probe → 设置搜索框` `CTRL+V` | 失效 | PASS（贴出 `UI_COPY_OK`） |
| 虚拟屏 `设置搜索框` 应用内 `CTRL+C/V` 与 `COPY/PASTE` | 失效 | PASS（`SET_FIX_1SET_FIX_1`、`SET_FIX_2SET_FIX_2`） |
| 虚拟屏跨应用 `设置 → 小米应用商店搜索框` `CTRL+V` | 失效 | PASS（贴出 `SET_FIX_2`） |
| 虚拟屏 `小米应用商店搜索框` 应用内 `CTRL+C/V` | 失效 | PASS（`MKT_FIX_1MKT_FIX_1`） |
| 虚拟屏跨应用 `小米应用商店 → Probe`（三方 App）`CTRL+V` | 失效 | PASS（`P:MKT_FIX_1`） |
| 主屏桌面抢焦点后，虚拟屏首键单独 `CTRL+V` | 失效且报 `Denying clipboard access` | PASS（焦点切回虚拟屏并贴出 `D0:MKT_FIX_1`） |
| 主屏（display 0）`ProbeActivity` `CTRL+C` + `CTRL+V` 回读 | 失效（`READ_CLIPBOARD` 未触发） | PASS（主屏写入 `D0_CLIP_OK` 复制粘贴再复制，虚屏贴出 `D0_CLIP_OKD0_CLIP_OK`） |
| `logcat` 零清空 / 零泄露核验 | 每次复制触发 `Clearing clipboard` 与 `uidumper: clipboard changes to:null` | PASS（`Clearing clipboard` `0` 条、`clipboard changes to:` `0` 条） |
| 会话收尾 | — | PASS（`cleanup=complete`、`can_start=true`） |

---

## 4. 未覆盖项与边界

- **Shell 模式（UID 2000）`0.61.0` 升级后实机复测**：本轮已先在 OnePlus `PKR110`（Shell UID 2000）完成 `0.60.0` 对照探测，并在 Redmi `24117RK2CC`（Root UID 0）完成 `0.61.0` 全闭环；尚未切回 OnePlus 安装 `0.61.0` 复测 Shell 模式 `logcat` 零输出（同源 `ShizukuU2Main` 已完全移除 `AutomatorServiceImpl` 实例化与剪贴板监听，且由 `ShizukuHierarchyXmlTest` 证明未列示剪贴板 RPC 拒绝）。
- **控制 App 前端（`android-control/web`）**：本次零改动前端代码，执行 `-SkipWeb` 仅跑纯 JVM 测试。
- **依赖 Agent 宿主**：MCP/Agent 宿主配置与重连由用户自行处理。

---

## 5. 交付分层记录

- **磁盘替换**：`build/release/control.apk` 与 `build/mcp-probe.exe` 已按 `0.61.0` 清单哈希替换；
- **独立进程验证**：新 `mcp-probe.exe` 经双端口转发独立连接红米手机 HTTP MCP，输出 `RESULT PASS`；
- **依赖方切换**：Agent 宿主配置与重连由用户自行处理。

---

## 6. 审计记录

- **文档审计**：独立只读轻量级（`flash`）subagent 审计本次涉及的全部 7 份 `docs/` 文件与 `README.md`；首轮发现 `docs/architecture.md:335` 版本基线滞后与 `docs/mcp.md:51` 字面包含 `未实现`，逐项修正并排查全库 `0.60.0` 漂移后复检 `CLEAN`。
