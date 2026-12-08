# 统一对外时间契约验证记录

**是否涉及实机**：是（OnePlus PKR110，Android 16，非 root，同签名覆盖安装 `0.58.0/60` 并完成 Windows 独立进程 HTTP MCP 探针与时间契约最小实机闭环）。

2026-12-08 在 Windows amd64、Go 1.27.1（`GOEXPERIMENT=jsonv2`）、PowerShell 7.6.6、OnePlus PKR110（Android 16）完成验证。发行版 `0.58.0`，共同契约 `46`，Android versionCode `60`。

- **实现提交**：`2f0a80ea712ab97f96d6158887eac696347ddfbe`（分支 `master`，双清单均记录 `source_dirty=false`）。
- **归档提案**：[time-contract.md](../proposals/implemented/time-contract.md)

---

## 1. 已实现范围

1. **租约与 O 窗口**：`start` 初始化、激活与首观察成功发布按 30 分钟补足；普通设备活动、`act` 认领、`wait_for` 准入与五种 `app` 变更认领按 20 分钟补足；`O` 输入截止改为本次采集最早读取起点 + 15 分钟并受发布时续租后的常规租期截断。
2. **只读续租**：带显式 `O`/`P` 的 `status`/`diagnose` 在引用定位到当前未过期活动会话时续租；`snap`/`watch`/`app list` 在工作位准入后续租；`inspect` 仅在树读取成功后按源观察归属续租。`status({})`/`diagnose({})`、`app find`、`notify` 不续租。
3. **显式续租与 shell 结算**：`keepalive.duration_minutes` 默认 30、范围 5–120，仍直接覆盖常规截止；`shell` 保留 `timeout_s + 90s` 工作位保护，越过分发标记后的首次结案按 `settle_at + 20min` 单调补足一次，迟到回执与时钟按同一工作截止结算。
4. **请求字段**：`shell.timeout_s`（可选 1–900，省略 60）与 `wait_for.timeout_s`（必填 1–40，`stable=true` 至少 2）取代旧 `timeout`；旧键按未知字段拒绝，HTTP、MCP、Go/Python 客户端与探针统一。
5. **手机时区校准**：控制同步新增可选 `utc_offset_minutes`；控制 App 仅在主界面可见、服务空闲且距上次接纳至少 5 分钟时送样，发送前复检可见性/停止代次；Go 服务在状态锁内复验并只存内存。公开结构化时间戳按缓存偏移渲染，MCP 紧凑行内时间戳取本地钟面 `HH:MM:SS`，`inspection` 头部与 `timeline` 保留完整 RFC 3339。
6. **版本与文档**：`release/versions.json` 推进至 `0.58.0` / 契约 `46` / versionCode `60`；同步协议、MCP schema/投影、引擎、Android 控制 App、README、`docs/` 与配套 Skill。

---

## 2. 已单测

| 命令或检查 | 实际结果 |
| :--- | :--- |
| `pwsh ./scripts/generate-version.ps1 -Check` | PASS（`release=0.58.0 contract=46 android_version_code=60`） |
| `pwsh ./scripts/test-nonengine.ps1` | PASS（17 个非引擎包全部 `ok`；含 `internal/mcp`、`internal/httpapi`、`internal/protocol`、`internal/client`、`scripts/mcp-probe`） |
| `pwsh ./scripts/test-engine.ps1` | PASS（879 个顶层用例，16 个互斥分组并行，全部 `ok`，wall `127.2s`） |
| `pwsh ./android-control/test.ps1 -SkipWeb` | PASS（全部 JVM 用例通过，含新增 `UtcOffsetCalibrationTest`） |
| `cd eval && uv run --frozen pytest tests -q` | PASS（`28 passed in 4.84s`） |

新增引擎用例覆盖：启动/自动/显式续租矩阵与反例、观察截止使用发布时续租上限、只读引用与 `app list` 续租、无引用查询不续租、等锁跨过截止后拒绝续租、shell 准入间隙到期、迟到回执按工作截止结算、结案取锁时刻、控制同步 5 分钟节拍、忙/停止/换 App 实例拒绝采样、公开时间戳偏移与 MCP 本地钟面。

---

## 3. 已实测

### 3.1 构建与双清单核验（干净提交 `2f0a80e`）

```powershell
pwsh ./scripts/build-release.ps1
pwsh ./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh ./scripts/build-host-tools.ps1
pwsh ./scripts/build-host-tools.ps1 -VerifyOnly
```

两项核验均输出 `PASS`（`release=0.58.0`、`contract=46`、`vc=60`、`source_commit=2f0a80ea712ab97f96d6158887eac696347ddfbe`、工具目录 `14/be322434dc04c77f317266c5d9e38075d5593084880f9d16bf8e4857aa61734c`、签名指纹 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`）：

| 制品（磁盘替换） | 字节数 | SHA-256 |
| :--- | ---: | :--- |
| `build/release/control.apk` | 23,153,893 | `ce0c2ef7db9238223d90d45e1c6a23f82b57edf5ca29b97b48904ce03117ac0f` |
| `build/mcp-probe.exe` | 10,043,392 | `09017b82b7ddc01bfc769a45d45be931581a15be52d6423bada49a0ab26d186e` |

构建环境注记：Windows PowerShell 5.1（.NET Framework）会将 native 库写成 Deflate，被既有 `Stored` 发布门禁拒绝；最终与 `0.57.0` 一致改用 PowerShell 7.6.6 构建并通过。

### 3.2 手机同签名覆盖安装与启动核验

```powershell
adb install -r build/release/control.apk
adb shell am start -n com.mobileuse.vnext/.MainActivity
Invoke-RestMethod http://127.0.0.1:18881/health
curl.exe -s -o NUL -w "%{http_code}" http://127.0.0.1:18883/mcp
```

- 覆盖安装前：`versionCode=59`、`versionName=0.57.0`、`firstInstallTime=2026-12-03 08:13:48`；
- 覆盖安装后：`Success`，`versionCode=60`、`versionName=0.58.0`、`firstInstallTime=2026-12-03 08:13:48`（不变，App 私有数据、密钥、账本与消息保留）；
- `/health` 返回 `{"status":"ok","contract_version":"46","service_instance_id":"460f9f67-85bc-4468-8f27-6104f1df693b","release_version":"0.58.0"}`；
- 匿名请求 `http://127.0.0.1:18883/mcp` 返回 `401`；
- `POST /api/status {}` 返回 `can_start=true`，既有会话为 `ended`、`reason=service_restarted`、`cleanup=complete`。

### 3.3 Windows 独立进程探针（双端口转发直连手机 HTTP MCP）

```powershell
./build/mcp-probe.exe -transport http-remote -config <本地私有探针配置> `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

`RESULT PASS`。关键明细：

- `service_remote contract=46 release=0.58.0 process_managed=false`；
- `catalog tools=14 names=set_equal description=identical schema=semantic_equal`；
- 两份清单 `count=14 release=0.58.0 contract=46 sha256=match`；
- `catalog_fingerprint sha256=be322434... tools=14`；
- `start`、`observe`、`wait_for`、`shell_projection`（`termination=exited`）、`inspect`、`act`（`outcome=executed`）、`end` 与取消路径全部 `PASS`。

### 3.4 时间契约最小实机闭环（HTTP + 手机 HTTP MCP）

| 步骤 | 实测结果 |
| :--- | :--- |
| 新 `start` | `started_at=2026-12-08T20:19:10.689+08:00`、`expires_at=20:49:12.873+08:00`（+1802.2s）；`captured_at=20:19:12.830+08:00`、`actionable_until=20:34:12.830+08:00`（+902.1s，约 15 分钟） |
| `keepalive(5)` | `expires_at=20:24:17.099+08:00` |
| 无引用 `status({})` | 仍为 `20:24:17.099+08:00`（不续租） |
| `status(P)` | `expires_at=20:39:20.667+08:00`（补至 20 分钟）；随后 `status({})` 不变 |
| `inspect(O)` | 树读取成功后 `expires_at=20:39:28.630+08:00`；`snap(O)` 后 `20:39:32.191+08:00` |
| 原 60 秒后复用 `O` | `O1360_6` 采集于 `20:19:12.830`，在 `20:20:16.419`（64 秒后）以同一 `O` 执行 `act key DPAD_DOWN`，HTTP 200、`outcome=executed`、发布新 `O1360_7` |
| `shell` 在位期限 | `keepalive(5)` 后常规期限 `20:25:49.678+08:00`；约 `20:24:44` 以 `timeout_s=20` 启动 `sleep 20`，`20:24:57` 无引用 `status({})` 读到 `expires_at=20:26:34.400+08:00`（工作位保护 `admitted+timeout_s+90s` 生效，高于常规期限） |
| `shell` 结案期限 | 命令以 `termination=timeout` 结案（预算含启动开销）；结案后 `status({})` 读到 `expires_at=20:45:04.649+08:00`（约 `settle_at+20min`，单调补足） |
| HTTP 字段 | 旧 `timeout` → `422 invalid_request`；`timeout_s=5` → 200 `outcome=executed`、`shell.termination=exited` |
| MCP 字段 | `timeout_s=5` → `result v4 ok` + `shell v2 termination=exited`；旧 `timeout` → `isError=true`、`invalid_request`，未转发到服务 |
| 时区（活跃缓存） | 设备 `Asia/Shanghai +0800`、`auto_time_zone=1`；活动会话中切到 `Asia/Tokyo +0900` 后，`status(P)` 仍返回 `+08:00` 的 `expires_at` |
| 时区（空闲可见更新） | 结束会话并保持主界面可见，空闲同步接纳新样本；新 `start` 为 `2026-12-08T21:25:41.374+09:00` |
| 时区（主界面关闭保持） | 主界面退到 Launcher、设备时区恢复 `Asia/Shanghai`，跨过 5 分钟门禁后新 `start` 仍为 `21:31:15.098+09:00`；MCP `status(P)` 文本为 `started=21:31:15 expires=22:01:17`（本地钟面） |
| 时区（重新打开更新） | 重新打开主界面并空闲后，新 `start` 为 `2026-12-08T20:31:33.384+08:00`；测试结束恢复 `Asia/Shanghai +0800` 与 `auto_time_zone=1` |
| 收尾 | 结束会话后 `can_start=true`；`status` 无活动会话 |

时区测试使用 `settings put global auto_time_zone 0`、`cmd alarm set-timezone Asia/Tokyo|Asia/Shanghai`，结束后已恢复自动时区与原时区。

### 3.5 三类交付状态

- **磁盘替换**：`build/release/control.apk` 与 `build/mcp-probe.exe` 已由本次干净提交构建产物替换，双清单 `PASS`。
- **独立进程验证**：Windows `mcp-probe.exe` 经 `adb forward` 双端口转发直连手机 HTTP MCP，`RESULT PASS`。
- **依赖方切换**：Agent 宿主配置、重连与 Skill 安装由用户处理，本次未改动。

---

## 4. 未执行项与原因

1. **Windows PowerShell 5.1 发布构建**：其 .NET Framework 的 `NoCompression` 实际写出 Deflate，无法通过既有的 native `Stored` 门禁。发布继续使用 PowerShell 7.6.6；未在本次范围内修改打包实现。
2. **Android JVM 测试对 `ControlService` 的编译覆盖**：`android-control/test.ps1` 只编译逻辑源列表，不编译 `ControlService`；实现提交首轮构建发现一处字段前向引用（`visibilityGeneration`），已在实现提交内修正。扩展 JVM 编译范围不在本提案范围内。
3. **完整 Agent E2E 基准**：本提案只要求评测客户端离线测试（`28 passed`）；未重跑 15 题大模型基准。
4. **依赖 Agent 宿主**：配置与重连未在本记录内验证，按既定边界由用户处理。
