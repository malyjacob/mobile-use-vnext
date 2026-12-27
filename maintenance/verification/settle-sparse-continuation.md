# 0.105.0 近空树条件续采与发布验证

涉及实机。2026-12-28，OnePlus PKR110，Windows amd64，PowerShell，Go 1.27.1，GOEXPERIMENT=jsonv2。实现提交 `0a5e260b419155c819393bdd9e13a4f3cfbcbc0c`，共同契约 `76`（未变），`android_version_code` `111`。[提案归档](../proposals/implemented/settle-sparse-continuation.md)。

## 1. 范围与审阅

按确认的纯服务端近空感知条件续采方案（R2）实施：将 `maxSettleBudget` 调至 `5s`，拉长 `OpenApp` 及全部 4 档 `Act*`（`Act`、`ActGesture`、`ActTextWrite`、`ActKeyEdit`，含 `text_partial` 回退与 `focus_unconfirmed` 交付）的 `MaxBudget` 并划分有界 `SparseMaxWait` 与破空后收敛余量；新增 `compact` 树 A+B 近空判据（`textRunes < 20 && interactive < 4`）、`phase` 封闭白名单与前景/退化守卫、单次近空期与到期静态收口、带图刷新 `ImageMaxSpan` 护栏，以及 `eventlog` 白名单诊断键 `sparse_samples`/`sparse_resolved`。不改 `/api/*` 契约、响应字段、枚举与 MCP 14 工具目录指纹。

- **提案独立只读审阅**：初审提出 13 项发现（2 Blocker、4 Major、4 Minor、3 Suggestion），全部采纳修订后二轮复检 `CLEAN`。
- **正式文档独立只读审计**（`Gemini Helium (High)`）：核验 6 份修改文档及全量 `docs/*.md`，指出 `docs/architecture.md:272-274` 3 处代码一致性细节（补齐 `IsChain()`、区分读图后首张刷新帧与后续 `settleUntilStable` 的 `(now - imageAt) + gap + lastTook <= ImageMaxSpan` 护栏、变量名统一为 `maxTotal`），全部修正后复检 `CLEAN`。

## 2. 主机验证

修改 `settle.go` 前运行 `TestSparseStatsOfCompactTree`（8 子测全绿）与先红复现用例 `TestSettleOpenAppSparseBreaksOutAndConverges`，确认旧实现于第 2 帧空根提前判稳失败（`quality={stable 2 stable}, want {stable 5 stable}`）。同步落地 `internal/eventlog` 与 `internal/engine` 后转绿。

代码与文档收敛后，由主代理集中执行全量检查：

```powershell
$env:GOEXPERIMENT='jsonv2'
./scripts/generate-version.ps1 -Check
$env:GOOS='linux'; $env:GOARCH='arm64'; $env:CGO_ENABLED='0'; go build ./...
Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED
go vet ./...
go run ./scripts/toolcatalog
./scripts/test-nonengine.ps1
./android-control/test.ps1
./scripts/test-engine.ps1
```

结果：
- `generate-version.ps1 -Check`：`version source consistent: release=0.105.0 contract=76 android_version_code=111`。
- `linux/arm64` 交叉编译与 `go vet ./...` 通过；14 工具目录指纹维持 `c188d9ab79cf7c2a58006f2f7402e109ae7dc103bbf72b943767dc325e886ce4`。
- `scripts/test-nonengine.ps1`：20 个非引擎包全部通过（含 `internal/eventlog` 的 `TestRepoWhitelistClean` 与新增白名单单测）。
- `android-control/test.ps1`：41 项 JVM 单测、`AndroidNodeAdapterTest` 与 Vitest 115 项（2 文件）全部通过。
- `scripts/test-engine.ps1`：1,250 个顶层用例、16 个互斥分组全部通过（墙钟 `157.8s`；较 `0.104.0` 新增 13 个顶层近空收敛用例）。

## 3. 产物与安装

基于干净实现提交 `0a5e260b419155c819393bdd9e13a4f3cfbcbc0c` 构建并核验双清单，设备序列号与临时路径省略，按 OnePlus 归属读取用户级环境变量密钥（未回显凭据）：

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
adb -s $serial install --no-incremental -r build/release/control.apk
adb -s $serial shell am start -W -n com.mobileuse.vnext/.MainActivity
adb -s $serial shell pm path com.mobileuse.vnext
adb -s $serial shell sha256sum $apk
adb -s $serial shell dumpsys package com.mobileuse.vnext
Invoke-RestMethod http://127.0.0.1:18881/health
```

结果：
- 手机清单与主机清单均 `PASS`（`source_dirty=false`，`source_commit=0a5e260b419155c819393bdd9e13a4f3cfbcbc0c`，14 工具指纹一致）。
- `control.apk` 大小 `25,152,904` 字节，SHA-256 为 `a50c6f2af7d9ee168a069e7d737bbfe61660cd8bfde80114440e87225444f801`；`manifest.json` SHA-256 为 `f9c277286b33bc74554e329d3b6c471d0c0382c707ad6cb9e48f4393c15e6c75`。
- OnePlus PKR110 从 `0.104.0/110` 同签名覆盖安装至 `0.105.0/111`，保留 App 私有数据，原接入密钥直接可用；设备已装 `base.apk` SHA-256 与构建产物完全一致；`/health` 返回 `release_version="0.105.0"`、`contract_version="76"`、`status="ok"`。

## 4. OnePlus 最小实机闭环与白名单日志核验

经 `127.0.0.1:18881` 对已安装的 `0.105.0` 服务执行虚拟屏实机闭环，随后用 `./scripts/export-logs.ps1 -Device OnePlus -Serial $serial -Port 18881 -Output $tmpZip` 导出白名单日志到仓库外临时路径并立即删除，未收录原始设备树或截图：

1. **冷启动 `app.open` 近空续采并破空（2 项真实样本）**：
   - 打开 `com.oppo.store`（`Pspv4987_7`）：首帧落入近空后经 3 次近空续采破空，最终首份观察直接交付 57 节点 / 172 字 / 47 交互（`quality=unstable/8/max_samples`）；导出白名单日志记录 `observation.settle`：`samples=8, stable=false, stop_reason="max_samples", ms=2654, sparse_samples=3, sparse_resolved=true`（同时验证破空后独立享有常规帧预算）。
   - 打开 `com.coloros.alarmclock`（`Pspv4987_11`）：首帧落入近空后经 1 次近空续采破空并 2 帧判稳，首份观察直接交付 44 节点 / 104 字 / 26 交互（`quality=stable/4/stable`）；白名单日志记录 `samples=4, stable=true, stop_reason="stable", ms=1111, sparse_samples=1, sparse_resolved=true`。
2. **快路径无回退与带图跳转**：
   - `app.open` `com.android.settings`（`21n/99r/17i`，`samples=5`）、`com.heytap.browser`（`53n/261r/41i`，`samples=3`）、`com.quark.browser`（`17n/29r/16i`，`samples=2, ms=990`）均未触发近空续采，白名单日志省略 `sparse_samples`/`sparse_resolved`。
   - 设置页内 `act(tap, image=true)`（`Pspv4987_3`）交付非空子页（`24n/78r/22i`）并附带 `26,284` 字节 JPEG，无 `image_stale`（`samples=4, stable=true, ms=953`）；`act(key=BACK)` 与前次快路径按键均正常 2–3 帧收敛，无近空键。
3. **排除路径与 `wait_for` 独立性**：
   - 虚拟屏空屏 `start`（`0n/0r/0i`）以 `samples=2, stable=true, ms=120` 快速返回，未进近空期。
   - `act(key=DPAD_DOWN, wait_for={stable:true, timeout_s:3})` 与独立 `wait_for({stable:true, timeout_s:3})` 均以 `wait.trigger=stable, samples=3` 正常返回，不走 `observation.settle`。
   - 会话 `end` 后 `status({})` 确认 `can_start=true`、`session.state=ended`、`cleanup.state=complete`；`export-logs.ps1` 校验 `state=validated, service_dropped=0`。

注：`act` 触发近空破空、`focus_unconfirmed`、`text_partial` 回退、近空到期静态提前收口、STOP 瞬时中断及慢刷新 `ImageMaxSpan` 护栏均由 `internal/engine/settle_sparse_test.go` 单元测试覆盖，未在真机人工注入故障。

## 5. Windows 独立探针替换与依赖方边界

- **磁盘替换**：同提交 `0a5e260` 构建并替换 `build/mcp-probe.exe`，SHA-256 为 `73de1e008a499eb3bef8a4427107cbef29ddfeb88b1c82bb30026f663101705a`，`build/host-tools-manifest.json` 校验 `PASS`。
- **独立进程验收**：沿用 OnePlus 双转发（`18881→18880`、`18883→18882`），仓库外创建临时配置并在 `finally` 删除，执行：

```powershell
./build/mcp-probe.exe -transport http-remote -config $tmpCfg -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

  独立探针退出 0、`RESULT PASS`：校验 `release=0.105.0` / `contract=76`、三协议版本（`2026-07-28`/`2025-11-25`/`2025-06-18`）、双清单指纹与 14 工具目录、虚拟屏 `start`/`app`/`observe`/`snap`/`wait_for`/`shell`/`diagnose`/`inspect`/`act(BACK, image=true)`（空屏 `fg=none` 耗时 `829ms` 未误触近空等待）/`end`/`cancel`，最终 `can_start=true`。
- **依赖方切换**：外部 Agent 宿主的 MCP 配置与重连按约定由用户自行处理。
