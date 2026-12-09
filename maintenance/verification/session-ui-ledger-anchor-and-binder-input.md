# 会话级 UI 账本锚点与 `IBinder.shellCommand` 直调输入验证

实现提交：`61191b2615888effe722956686c21dffebe3ca00`（`2026-12-09`，分支 `master`）。
归档提案：[session-ui-ledger-anchor-and-binder-input.md](../proposals/implemented/session-ui-ledger-anchor-and-binder-input.md)。
发行：`0.62.0`，共同契约 `47`，Android versionCode `64`。

本记录区分：磁盘产物替换、独立进程验证、依赖方（Agent 宿主）切换。依赖方配置与重连由用户处理，
本记录不把磁盘替换或独立探针结果当作宿主切换。

## 1. 变更范围

- C2：活动会话首次 UI 派发前同步预写一次 `may_dispatch` 锚点；活跃期后续普通 UI 动作不写账本；
  `unknown` 回执、退休会话迟到回执同步落盘；活动会话快照把非 `unknown` 的 UI 终态投影为锚点。
- 退休时序：`STOP`/`end`/租约过期/App 实例变更/显示丢失/设备断开/启动中止在同一状态转换内撤权并退休，
  关闭撤权与退休记录之间的账本快照窗口；`STOP` 的 `cleanup.reason` 固定为 `user_stop`。
- D1：`BinderInputSpec` + `ShizukuBinderInputRunner` + `mu04-binder-input` 有界线程池，
  经 `IBinder.shellCommand("input")` 直调系统输入服务；仅本地反射拒绝、`/dev/null` 打开失败、
  线程池拒绝等确定未跨远程边界的失败回退 `/system/bin/input`；远端异常/超时/中断一律不回退。
- 契约：`/api/*` 字段、错误码、14 工具目录与账本 v5 均不变。

## 2. 构建与清单（`pwsh` 7.6.6）

| 命令 | 结果 |
| --- | --- |
| `pwsh ./scripts/build-release.ps1` | `PASS`；APK `23170277 B`，SHA-256 `2c71ef908845a34136be12a646a96513c181b5c3ffcf9a5ba66687d3420d4efc` |
| `pwsh ./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` | `PASS`；release `0.62.0`、契约 `47`、vc `64`、source `61191b2…`、工具目录 `14/6d5e8046…`、signer `85d99205…` |
| `pwsh ./scripts/build-host-tools.ps1` | `RESULT PASS`；`build/mcp-probe.exe` SHA-256 `99fd06d0dce630e7e0b61c811e81a02c7aadbff954a82d8511659daecf4f5cfd` |
| `pwsh ./scripts/build-host-tools.ps1 -VerifyOnly` | `PASS`；host-tools 与 release 清单同源同目录指纹 |
| `pwsh ./scripts/generate-version.ps1 -Check` | `version source consistent: release=0.62.0 contract=47 android_version_code=64` |

## 3. 单元与全量测试（主代理执行）

| 命令 | 结果 |
| --- | --- |
| `pwsh ./scripts/test-nonengine.ps1` | 17 包全部 `ok` |
| `pwsh ./scripts/test-engine.ps1` | 890 个顶层用例、16 组全部 `ok`，墙钟 `122.7s` |
| `pwsh ./android-control/test.ps1` | 21 项纯 JVM 测试通过；Web Vitest `75 passed` |
| `GOEXPERIMENT=jsonv2 go vet ./...` | 通过 |
| `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | 通过 |
| `git diff --check` | 通过 |

新增/更新用例覆盖：首派发单次锚点；三连 `tap` 与复合 `text` 热路径总 `Store.Save` 次数为 `1`；
中途非 UI 保存不覆盖锚点且内存仍为真实终态；`unknown` 与退休迟到回执同步落盘；
`ledgerUnsafe` 在认领后注入时强制重锚、写失败返回 `503` 且零设备调用；写失败保留真实终态；
STOP 同状态转换退休快照；D1 白名单剥离、双事实早/晚时序、截止后禁止迟到 `invoke`、
超时/中断不可回退、POSIX 退出码归一化。

## 4. 独立审核

- gpt 实现审核两轮（只读）：
  - 第一轮发现项已处理：STOP/租约/App 重启同锁退休；退休迟到回执的复核义务提前到首锁；
    `ledgerUnsafe` 用例改为认领后注入；D1 截止准入与严格完成时刻；`/dev/null` 所有权；
    热路径总写次断言；STOP 同锁快照用例。
  - 第二轮发现项已处理：远端 `InvocationTargetException`（含 `SecurityException`/
    `UnsupportedOperationException`）不再回退，统一按调用失败/`RESULT_UNKNOWN` 结算；
    `STOP` 请求自由文本不进入 `cleanup.reason`；`invoke` 返回时立即记录事实，PFD 清理不推迟完成时刻；
    测试安装计数 Store 前排空夹具初始化异步保存。
  - 保留项：恢复时退休 `pending` 记录不重发破坏性清理预算，是既有恢复策略；本次未改。
- deepseek-official 独立只读文档审计：首轮发现 `docs/architecture.md:303` 把 `unknown` 回执写成
  同时持久化复核义务；按最小修正拆分表述后复检 `CLEAN`。

## 5. 覆盖安装与数据保留（Redmi `24117RK2CC`）

设备：`24117RK2CC`（HyperOS 3.0 / Android 16 / SDK 36），Shizuku Root UID 0 与 Shell UID 2000 用户服务进程均存在，
本轮虚拟屏会话由就绪代次执行。

| 项 | 覆盖安装前 | 覆盖安装后 |
| --- | --- | --- |
| 安装命令 | — | `adb install -r build/release/control.apk` → `Success` |
| `versionName` / `versionCode` | `0.61.0` / `63` | `0.62.0` / `64` |
| `firstInstallTime` | `2026-12-03 07:59:15` | `2026-12-03 07:59:15`（不变） |
| App 私有文件 | `diagnostics.log`、`messages.json`、`self-deploy/`、`shared_prefs/*` | 同类文件仍在，大小/修改时间保持 |
| `/health` | — | `{"status":"ok","contract_version":"47","release_version":"0.62.0"}` |
| 未认证 `/mcp` | — | `401` |

安装后首次 `status({})`：`can_start=true`；旧会话 `state=ended`、`reason=service_restarted`，
`cleanup=complete`、`execution=confirmed`。覆盖安装保留原接入凭据（探针与直接 API 均使用设备私有配置中的现行凭据）。

## 6. 变更最小实机闭环（虚拟屏）

两个会话分段执行，所有动作均返回 `outcome=executed`；每段结束均 `cleanup=complete`、
`execution/tasks/recents/display=confirmed`、`can_start=true`。耗时为 HTTP 墙钟，含重验/收敛，
仅作真实数据记录，不设门槛。

会话 A（`P8309_1` 起，display `496`，`com.android.settings`）：

| 动作 | HTTP | 耗时 ms |
| --- | --- | --- |
| `start` | 200 | 2424.6 |
| `app.open` | 200 | 2455.8 |
| `observe(full)` | 200 | 338.9 |
| `act(tap)` | 200 | 1299.7 |
| `act(key DPAD_RIGHT)` | 200 | 760.7 |
| `act(key CTRL+A)` | 200 | 1074.6 |
| `act(swipe)` | 200 | 1753.3 |
| `end` | 200 | 10.1 |

会话 B（`P8309_24` 起）：

| 动作 | HTTP | 耗时 ms |
| --- | --- | --- |
| `start` | 200 | 2640.9 |
| `app.open(settings)` | 200 | 1808.6 |
| `observe(full)` | 200 | 340.4 |
| `act(scroll down half)` | 200 | 2199.9 |
| `observe(full)` | 200 | 465.3 |
| `act(long_press)` | 200 | 3251.0 |
| `app.open(com.mobileuse.probe)` | 200 | 1958.7 |
| `observe(full)` | 200 | 67.0 |
| `act(text)` | 200 | 674.2 |
| `end` | 200 | 5.0 |

说明：首轮把 `act(scroll)`/`act(long_press)` 指向连续动作前的旧引用，分别返回
`409 node_not_found`/`422 unsupported_node_action`（零派发）；改为每次动作前重新 `observe(full)`
并选择具备对应动作的新鲜引用后通过。`com.android.settings` 主页面无输入框，`act(text)` 在
`com.mobileuse.probe` 的输入框上执行。提案基线中 0.61.0 的 `act(tap)=752.4 ms`、
`act(key DPAD_RIGHT)=578.4 ms` 与本轮页面/收敛状态不同，不能直接相减；本记录只保留实测值。

## 7. D1 直调差分取证

使用设备内核 `sched_process_exec` 追踪，在动作前清空并启用 trace，动作后关闭并筛选
`/system/bin/input`、`/system/bin/cmd` 的 exec 行：

| 场景 | 追踪结果 |
| --- | --- |
| 阳性对照：`POST /api/shell` 执行 `input -d 496 tap 540 900` | 2 行：`filename=/system/bin/input`、`filename=/system/bin/cmd` |
| `POST /api/act` 的 `tap` | 0 行输入子进程 exec |

该差分证明本轮 `act` 的输入未走 `/system/bin/input` 子进程，与直调路径一致；追踪只读取
进程 exec 文件名，不含输入坐标或界面内容。

## 8. Windows 独立探针（手机 HTTP MCP）

使用同一源码提交构建并替换的 `build/mcp-probe.exe`，经 `adb forward tcp:18881 tcp:18880`
与 `adb forward tcp:18883 tcp:18882` 访问手机服务；探针配置写入工作区外临时目录，未入库。

`./build/mcp-probe.exe -transport http-remote -config <临时配置> -result-mode text -manifest build/release/manifest.json -manifest build/host-tools-manifest.json`

结果：`RESULT PASS`。覆盖：

- `401` 缺失/错误 bearer、`403` 非允许 Origin、无 Origin `200`；
- 14 工具目录、schema、instructions 与双清单指纹匹配（`6d5e8046…`）；
- `status can_start=true`；虚拟屏 `start → app_find/app_list → observe → snap → wait_for →
  shell → timeline → inspect → act(key=BACK) → end → cancel` 全部通过。

## 9. 未覆盖与边界

- 个别 ROM 拦截 `IBinder.shellCommand("input")` 的零副作用回退路径未在本机触发（本机直调成功）；
  该路径仅由 JVM 规则/状态机测试覆盖。
- 活跃期进程被 `SIGKILL` 后恢复按 `may_dispatch` 保守复核的物理行为未在本轮实机强杀验证；
  其逻辑由引擎测试覆盖。
- 依赖 Agent 宿主的配置、MCP 连接与重连由用户处理；本记录只证明磁盘 `build/mcp-probe.exe`
  替换与独立进程验证。
