# 消除 Shizuku 子进程轮询、直读高频系统服务并对齐收敛首帧起算基准验证记录

2026-12-07 在 Windows amd64、Go 1.27.1（`GOEXPERIMENT=jsonv2`）、`pwsh` 7.6.6 和非 root OnePlus PKR110（Android 16，Shizuku Shell UID 2000，虚拟屏，系统动画 `1.0` 默认开启）验证。发行版 `0.56.0`，共同契约 `45`，Android `versionCode=58`。

- 实现提交：`7a06af31199bf876a36583fb4b11f273c7e20752`（手机与 Windows 双清单均记录该提交及 `source_dirty=false`）。
- 归档提案：[device-call-latency-reduction-and-settle-anchor.md](../proposals/implemented/device-call-latency-reduction-and-settle-anchor.md)。

## 1. 结论分层

| 层次 | 结论 |
| --- | --- |
| 已实现 | `ShizukuServiceRules.resolveBinderDumpSpec` 4 条高频只读 `dumpsys` 白名单；`ShizukuUserService` 有界 `SynchronousQueue` 线程池（`IO_POOL`/`BINDER_DUMP_POOL`）、阻塞 `waitFor()` + `CountDownLatch` 零轮询唤醒（含 `waitFailed` 与 `overflow` 优先）、`tryRunBinderDump` 单所有权内部管限流直读与 0 字节前剩余预算回退；`ShizukuPrimitive` `STREAM_POOL` 池化与 `RejectedExecutionException` 防护；`internal/android/rpc.go` 无代理 `*http.Transport` Keep-Alive 复用；`internal/android/device.go` `Capture()` `ctx==nil` 防护与并发 `Foreground` 取消短路；`internal/engine` `workState.SettleAnchor` 派发锚点对齐（`commitTextWrite`/`Act`）与 4 档 `act` 默认值逻辑校准；版本三元组 `0.56.0`/`45`/`58` 与正式文档同步 |
| 已单测 | `scripts/test-nonengine.ps1` 17 包全过；`scripts/test-engine.ps1` 16 组 866 项全过（墙钟 96.4s）；`android-control/test.ps1` 18 项 JVM 入口与 75 项 Web 测试全过；`go vet ./...`、`linux/arm64` 交叉编译、`scripts/generate-version.ps1 -Check`、`git diff --check` 全过（注：Windows 主机无 `gcc`，`-race` 未在本机运行） |
| 已独立审查与审计 | 独立只读代码实现审查（`internal/android`、`android-control`、`internal/engine`）`CLEAN`；独立只读正式文档审计（`README.md` 与 `docs/*.md`，按 `AGENTS.md` 第 15 条）`CLEAN` |
| 已构建与磁盘替换 | `build/release/control.apk`（`23,153,893 B`，SHA-256 `e35550a959c7457560d1b708344d48743781e11606e79f8ae02cf1346b6a10eb`）；`build/mcp-probe.exe`（`10,035,712 B`，SHA-256 `cadc780de9b13cee27f7f22c140c0d8bac07e3cd9898a8e3c80884c0bf2e40cd`）；手机与主机双清单 `PASS` |
| 已安装（真机） | `adb install -r build/release/control.apk` 返回 `Success`；`versionCode=57→58`、`versionName=0.55.0→0.56.0`；`firstInstallTime=2026-12-03 08:13:48` 保持不变（App 私有数据与原接入密钥完整保留）；`/health` 返回 `0.56.0`/`45` |
| 已实测 | OnePlus PKR110 虚拟屏走手机 HTTP MCP 完成 `status`/`start`/`app.open`/`observe`（无图/带图）/`snap`/`act`（点按/纯写/`DEL`/`BACK`/带图点按/计算器连续点按/`scroll`）/`end` 清理至 `can_start=true`；独立 Windows 探针经双 `adb forward` 验证 `RESULT PASS` |
| 未覆盖 / 留由用户 | 本机无 `gcc` 未运行 Go `-race`；极端 `IBinder.dump` 卡死/满载回退与 ROM 拒权未在真机人工注入（由单测与代码审查覆盖）；依赖 Agent 宿主的配置与重连由用户处理 |

## 2. 源码、单测与审计

主代理亲自执行全量测试与构建检查：

| 命令 | 结果 |
| --- | --- |
| `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/test-nonengine.ps1` | 17 个非引擎包全部 `ok`（含 `scripts/mcp-probe` `19.130s`、`internal/android` `4.142s`） |
| `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/test-engine.ps1` | 16 互斥分组覆盖 866 个顶层用例全部 `ok`，墙钟 `96.4s` |
| `pwsh -NoProfile -ExecutionPolicy Bypass -File android-control/test.ps1` | 18 项 JVM 入口（含 `ShizukuRulesTest`、`ShizukuBridgeRulesTest`、`ManagedFdStreamTest`）与 75 项 Vitest 全通过 |
| `GOEXPERIMENT=jsonv2 go vet ./...` | 通过，无诊断 |
| `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | 通过 |
| `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/generate-version.ps1 -Check` | `version source consistent: release=0.56.0 contract=45 android_version_code=58` |
| `git diff --check` | 通过 |

独立只读审查与审计记录：
- **提案审阅**：轻量级独立只读审阅子代理首轮提出 7 项发现（`pipe[1]` 单所有权与 `finally` 立即关闭、收尾窗口 `overflow` 优先与 0 字节回退剩余预算扣减、三组线程池 `SynchronousQueue` + `RejectedExecutionException` 防护、`waitFailed` 防忙等、`Capture` `ctx==nil` 防护、`SettleAnchor` 落点与 `continuationHarness` 清零、`transport_test.go` 路径与 `docs/architecture.md:38` 同步点），全部采纳后复检 `CLEAN`。
- **代码实现审查**：独立只读审查者逐行核对 `internal/android`、`android-control`、`internal/engine` 全部 diff，结论 `CLEAN`。
- **正式文档审计**：独立只读文档审计者按 `AGENTS.md` 第 15 条全检 `README.md`、`docs/*.md`、`release/versions.json` 及生成文件，结论 `CLEAN`。

## 3. 构建、清单核验与覆盖安装

```powershell
pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/build-release.ps1
pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/build-host-tools.ps1
pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/build-host-tools.ps1 -VerifyOnly
adb install -r build/release/control.apk
adb shell am start -n com.mobileuse.vnext/.MainActivity
```

| 产物 | 字节数 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | `23,153,893` | `e35550a959c7457560d1b708344d48743781e11606e79f8ae02cf1346b6a10eb` |
| `build/mcp-probe.exe` | `10,035,712` | `cadc780de9b13cee27f7f22c140c0d8bac07e3cd9898a8e3c80884c0bf2e40cd` |

双清单记录同一干净提交 `7a06af31199bf876a36583fb4b11f273c7e20752`（`source_dirty=false`）、签名指纹 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`、工具目录 `14 / 03a77e95ffe7a8c95e4f85fae278a7aeae1bd9ce16d21cb67bc3540db0ed9168`。覆盖安装前后 `firstInstallTime` 保持 `2026-12-03 08:13:48`，`versionCode=58`、`versionName=0.56.0`，原有接入密钥继续可用，`/health` 返回 `status=ok`、`release_version=0.56.0`、`contract_version=45`。

## 4. 最小实机闭环（OnePlus PKR110，系统动画 1.0）

经 `adb forward tcp:18881 tcp:18880` 与 `adb forward tcp:18883 tcp:18882`，从主机以本地脚本（`.state/latency-exp/measure.py --label release-056` 及 `scroll` 补测，脚本与原始 JSON 不入库）在虚拟屏上走完手机 HTTP MCP 全流程。以下为 0.56.0 正式版真实墙钟中位数（对照同机实验分支采集的 0.55.0 基线，仅供参考，不作硬门槛）：

| 场景（手机 HTTP MCP） | 0.55.0 基线（ms） | 0.56.0 正式版（ms） | 变化 |
| --- | ---: | ---: | ---: |
| `status` | 3.4 | 5.1 | — |
| `end` | 4.0 | 5.9 | — |
| `observe`（`full=true`，无图） | 236.2 | **56.9** | -76% |
| `observe`（`image=true`） | 610.1 | **278.6** | -54% |
| `snap` | 433.1 | **189.9** | -56% |
| `act` 同页点击（计算器数字） | 970.7 | **637.4** | -34% |
| `act` 纯写文本（`auto_submit=false`） | 880.3 | **608.2** | -31% |
| `act` 轻量编辑键（`key DEL`） | 928.9 | **652.5** | -30% |
| `act` 转场点击（设置搜索） | 1224.3 | **944.4** | -23% |
| `act` 导航返回（`key BACK`） | 1217.2 | **879.0** | -28% |
| `act` 带图点击（WLAN + `image=true`） | 2071.4 | **1430.1** | -31% |
| `app.open`（计算器） | 1984.9 | **1532.1** | -23% |
| `app.open`（设置） | 2174.5 | 2218.8 | +2% |
| `start`（虚拟屏） | 2842.5 | **2024.7** | -29% |

补充 `/api/act` `scroll` 实机闭环（设置页 `n6` 容器 `step` 上下滑及边界 3 次）：均 `HTTP 200`、`outcome=executed`、`quality=stable/2/stable`、`effect=not_observed`，耗时 `1335.1–1360.7 ms`；`end` 后收尾至 `cleanup=complete`、`can_start=true`。

## 5. Windows 探针替换与独立进程验证

```powershell
./build/mcp-probe.exe -transport http-remote -config <本地私有配置> \
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

输出 **`RESULT PASS`**：
- `service_remote` 确认 `contract=45`、`release=0.56.0`；`auth_missing`/`origin_denied`/`origin_allowed`/`wrong_token_rejected` 全过；
- `server/discover` 与兼容 `initialize` 的 instructions（`2066 B`）、14 工具目录及两份清单指纹（`03a77e95ffe7a8c95e4f85fae278a7aeae1bd9ce16d21cb67bc3540db0ed9168`）完全匹配；
- `start`/`app(find,list)`/`observe(image=true)`/`snap`/`wait_for`/`shell`/`inspect`/`act(key=BACK, image=true, quality=stable samples=3)`/`end`/`cancel` 全流程通过，结束后 `can_start=true`。

**交付分层说明**：
- **磁盘替换**：`build/release/control.apk` 覆盖安装至 OnePlus PKR110（保留 App 私有数据）；`build/mcp-probe.exe` 同源构建并替换 Windows 主机磁盘产物；
- **独立进程验证**：以替换后的独立 `build/mcp-probe.exe` 进程经双端口转发验证手机 HTTP MCP，全部 `PASS`；
- **依赖方切换**：依赖 Agent 宿主的配置与重连由用户处理，未在本轮代为切换。
