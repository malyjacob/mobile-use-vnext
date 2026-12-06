# 验证记录：应用生命周期软所有权与主屏优先（0.54.0 / 契约 43）

**涉及实机**：是。

提案：[app-lifecycle-soft-ownership-and-primary-precedence.md](../proposals/implemented/app-lifecycle-soft-ownership-and-primary-precedence.md)。
发行 `0.54.0`、共同契约 `43`、Android `versionCode=56`，版本源 [release/versions.json](../../release/versions.json)。
实现提交：`1e7a6e69fcfde72adb9727b863d126ed3722a715`（主实现）与 `0314da7d5852f365effb75a9bf576593e4852eda`（实机发现的 Android 命令白名单缺陷修正）。
最终构建源码提交：`0314da7d5852f365effb75a9bf576593e4852eda`。
设备：OnePlus PKR110（Android 16，Shizuku Shell UID 2000，非 root）；虚拟屏会话；Windows 主机经 `adb forward` 双端口转发。

## 1. 结论分层

| 层次 | 结论 |
| --- | --- |
| 已实现 | 实时双屏软所有权与逃逸对账剪枝；`end` 收尾跳过已逃逸任务并继续清理；`app.open` 主屏前台保护与三路归属（`owned`/`borrowed`/`application_moved`）；`close`/`handoff`/`kill`/`claim` 放开虚屏未预登记 live 窗口；`end.allow_borrowed` 纯内存门禁；`task_transfers` 确定性回收；虚屏启动 `0x18800000` |
| 已单测 | `test-nonengine.ps1` 17 包全过；`test-engine.ps1` 16 组 854 项全过；Android JVM/Web 测试全过（含新增先红后绿的 `ShizukuRulesTest`）；`go vet ./...`、`generate-version.ps1 -Check`、`linux/arm64` 交叉构建通过 |
| 已构建与磁盘替换 | `build/release/control.apk` `23,022,821 B`、SHA-256 `9762a853a850b4a95581882fd04a0dc1b957250adc0fbf757c421d523c6fccb9`；`build/mcp-probe.exe` `10,013,696 B`、SHA-256 `229c887716b69ef3873347cf67cbc9ccc0e9ef7e2f46119a48dd86b22c2e72e5`；手机/主机双清单 `PASS`，`source_commit=0314da7…`、`tool_catalog=13/397961e0…` |
| 已安装（真机） | `adb install -r` 返回 `Success`；`versionCode=56`、`versionName=0.54.0`；`/health` 返回 `0.54.0`/`43`；App 私有数据、接入密钥与账本保留（未卸载、未清库） |
| 已实测 | 场景一（逃逸→list→end→新会话 claim→handoff）、场景二（`shell` 虚屏任务 list/close）、场景三（主屏前台保护、`end_refused_borrowed`、handoff 后结束、`allow_borrowed=true`）全部闭环；Windows 独立探针冒烟与应用生命周期套件均 `RESULT PASS` |
| 未覆盖 | 探针套件的 `app_claim`/`end_refused_borrowed`/`app_soft_ownership`/`open_primary_foreground` 分支因该次环境缺少主屏受控任务而 `SKIP`，同一语义已由主代理手工 HTTP 闭环实测；依赖 Agent 宿主的配置与重连由用户处理 |

## 2. 实现与测试

### 2.1 全量 Go 测试与构建检查

```text
powershell -NoProfile -File scripts/test-nonengine.ps1
non-engine packages: 17 (internal/engine excluded) 全部 ok

powershell -NoProfile -File scripts/test-engine.ps1
engine tests: 854 top-level names, 16 disjoint groups, up to 16 concurrent, timeout 5m
G1a ok 78.9s tests=70
G1b ok 80.1s tests=51
G1c ok 84.0s tests=60
G1d ok 91.9s tests=36
G2a ok 53.3s tests=63
G2b ok 72.6s tests=72
G3a ok 74.0s tests=63
G3b ok 61.2s tests=37
G4a ok 80.3s tests=97
G4b ok 75.1s tests=65
G5a ok 58.7s tests=46
G5b ok 77.4s tests=36
G5d ok 78.3s tests=33
G5e ok 51.8s tests=50
G6a ok 58.7s tests=45
G6b ok 49.2s tests=30
engine wall time: 110.3s

GOEXPERIMENT=jsonv2 go vet ./...        （无输出）
scripts/generate-version.ps1 -Check
version source consistent: release=0.54.0 contract=43 android_version_code=56
GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...
（成功）
```

### 2.2 新增与迁移测试

- `internal/engine/app_soft_ownership_test.go`：逃逸→list→end→新会话 claim、停止退休记录不阻塞、`shell` 虚屏任务 list/close/handoff/kill、主屏前台两态拒绝、复用 `borrowed` 保持、B2 路 3b、`userId=999` 分身不误挡、`LaunchUnknown` 后置吸回、`end_refused_borrowed` 零设备 I/O 与重放、转移池回收/重启归一、仅活跃 `CleanupPending` 阻塞。
- `internal/engine/app_lifecycle_test.go`、`openapp_test.go`：迁移旧硬所有权断言；新增 shell 关闭建立关闭资格→整包 kill、主屏同包 twin 优先 `kill_refused_task_elsewhere`。
- `internal/engine/recovery_entry_test.go`：`open_refused_primary_foreground`、`foreground_unknown`、`end_refused_borrowed` 投影。
- `internal/protocol`：`allow_borrowed` 严格解码/条件编码与 409 状态映射。
- `internal/mcp`：`end` schema/描述、取消固定 `AllowBorrowed=true`、工具透传、目录指纹基线。
- `internal/android`：虚屏/主屏 launch flags。
- `internal/client`：`EndWithOptions` 编码。
- `scripts/mcp-probe`：无条件收尾显式放行、`end_refused_borrowed`、软所有权、主屏前台检查与金样本 `shared→owned`。

### 2.3 回归缺陷：Android 命令白名单（先红）

首次 0.54.0 覆盖安装后，实机 `app.open` 返回 `503 app_launch_failed`（“未派发”），而同一命令经 `shell` 正常执行、`claim`/`handoff` 的 receipted 命令正常。归因为控制 App 的 Shizuku 命令白名单
[`ShizukuServiceRules.java:426`](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java#L426) 仅接受 `-f 0x18000000`，新虚屏 `0x18800000` 被 `RESULT_REJECTED` 拒绝。

先红用例：[`ShizukuRulesTest.java:56`](../../android-control/app/src/test/java/com/mobileuse/vnext/shizuku/ShizukuRulesTest.java#L56) 新增 `0x18800000` 期望，运行 `powershell -NoProfile -File android-control/test.ps1` 报：

```text
Exception in thread "main" java.lang.AssertionError:
unexpected argv for am start -W --display 12 -n com.mobileuse.probe/.ProbeActivity -f 0x18800000
ShizukuRulesTest failed with exit code 1
```

修正后白名单接受且原样传递 `0x18000000`/`0x18800000`，其他值仍拒绝；复跑 `ShizukuRulesTest passed`，全部 Android JVM/Web 测试通过。随后从 `0314da7` 重新构建、核验并覆盖安装，场景一/二/三全部通过。

### 2.4 独立只读文档审计

对本次 `docs/` 与 `README.md` 变更由独立只读 subagent 审核并按 `file:line` 修正：首轮 16 项、复检 5 项，全部处理；末轮补正 `wait_for` 撤销段与 ROM `recents` 能力边界句后返回 `CLEAN`。审计期间未改实现语义。

## 3. 构建与清单

```text
pwsh -NoProfile -File scripts/build-release.ps1
Control APK: build/release/control.apk (23022821 bytes, release=0.54.0, vc=56)
PASS manifest=build/release/manifest.json release=0.54.0 contract=43 vc=56
  source_commit=0314da7d5852f365effb75a9bf576593e4852eda
  tool_catalog=13/397961e077f7a566539cde04b51bd8eaa7baa98c735dca0dde9b6dfb5e39f057
  signer=85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7

pwsh -NoProfile -File scripts/build-host-tools.ps1
RESULT PASS host-tools release=0.54.0 contract=43 source_commit=0314da7… probe_sha256=229c8877…

pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
PASS manifest=… release=0.54.0 contract=43 vc=56 source_commit=0314da7…
```

## 4. APK 覆盖安装

```text
adb install -r build/release/control.apk
Performing Streamed Install
Success
adb shell dumpsys package com.mobileuse.vnext
versionCode=56 minSdk=36 targetSdk=36
versionName=0.54.0
启动控制 App 后：
GET http://127.0.0.1:18881/health
{"status":"ok","contract_version":"43","service_instance_id":"5e153d11-…","release_version":"0.54.0"}
```

## 5. 实机最小闭环

以下均通过设备 HTTP `/api/*` 调用（主代理执行）；任务迁移/逃逸使用外部 `adb shell am display move-stack` 模拟 Android 将虚屏任务迁到主屏，不经过引擎。

### 5.1 场景一：虚屏任务逃逸 → list → end → 新会话 claim

```text
START o=O4337_9 p=P4337_18
OPEN outcome=executed task=841 display=242 ownership=owned
ESCAPE move-stack root=841 to display 0 (adb rc=0)
SESSION_LIST status=200 contains=False
PRIMARY_LIST status=200 task=841 ownership=shared
END outcome=executed
CLEANUP state=complete tasks=confirmed recents=not_applicable can_start=True
PRIMARY_ALIVE task=841 alive=True
START o=O4337_12 p=P4337_25
CLAIM outcome=executed task=841 display=243 ownership=borrowed
HANDOFF outcome=executed display=0
END2 outcome=executed
CLEANUP2 state=complete can_start=True
```

结论：逃逸任务被 `list` 剪枝并显示为 `shared`；`end` 跳过它、未连带失败且收尾 `complete`（仅剩逃逸任务时 `recents=not_applicable`）；任务仍在主屏；新会话可直接 `claim`，归还后正常结束。

### 5.2 场景二：`shell` 在虚屏启动的任务

```text
START o=O4337_1 p=P4337_1 display=239
SHELL am start --display 239 -n com.android.settings/.Settings exit=0
LIST task=839 ownership=owned display=239
CLOSE outcome=executed complete=True
END outcome=executed
CLEANUP state=complete can_start=True
```

结论：未经过 `app.open` 的虚屏 live 任务在 `list` 为 `owned`，可直接 `close`，收尾完成。

### 5.3 场景三：主屏前台保护与借入保护

```text
START o=O4337_17 p=P4337_32
PRIMARY_LIST items=1 fg_state=present fg_task=841 fg_pkg=com.android.settings
OPEN status=409 outcome=not_executed code=open_refused_primary_foreground task_ids=[841]
O_REUSABLE status=200 kind=list
CLAIM outcome=executed task=841 ownership=borrowed
END status=409 outcome=not_executed phase=admission code=end_refused_borrowed
    session=active cleanup=None task_ids=[841] retry_parameter=allow_borrowed
HANDOFF outcome=executed
END_AFTER_HANDOFF outcome=executed
CLEANUP state=complete can_start=True
START o=O4337_21 p=P4337_41
CLAIM2 outcome=executed ownership=borrowed
END_ALLOWED outcome=executed
CLEANUP2 state=complete can_start=True
```

结论：主屏前台命中在消费 `O` 前拒绝且 `O` 仍可用于后续 `list`/`claim`；默认 `end` 纯内存拒绝并保持会话 `active`、`cleanup` 省略；`handoff` 后默认 `end` 成功；显式 `allow_borrowed=true` 直接结束。

### 5.4 虚屏 `EXCLUDE_FROM_RECENTS` 实机表现

```text
START P4337_45 / OPEN task=849 display=253 ownership=owned
adb shell am stack list: flg=0x18800000（命令已按新 flag 启动）
adb shell dumpsys activity recents:
* Recent #0: Task{6f96f46 #849 type=standard A=10492:com.mobileuse.vnext.probe}
```

结论：本机 OnePlus/Android 16 在 `dumpsys activity recents` 中仍列出该虚屏任务，说明该 ROM 未按 flag 排除；flag 已实际下发。引擎以实时双屏软所有权与收尾候选对账兜底，未依赖该 flag 生效。

## 6. 独立 Windows 探针

`build/mcp-probe.exe` 替换后，经 `adb forward tcp:18881 tcp:18880` 与 `adb forward tcp:18883 tcp:18882`，使用私有 HTTP 远程配置（`allowed_origins=[]`，与正式 APK 的空 Origin 白名单一致）运行：

```text
./build/mcp-probe.exe -transport http-remote -config <私有配置> \
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
RESULT PASS
```

关键明细：契约 `43`/发行 `0.54.0`/13 工具/目录指纹 `397961e0…`/双清单 `sha256=match`；`start`、`observe`、`snap`、`wait_for`、`shell`、`inspect`、`act`、`end`、取消闭环全部 `PASS`。

应用生命周期套件（`-suite app-lifecycle -app-target com.mobileuse.vnext.probe`，先安装验证目标 APK）：

```text
PASS app_open package=com.mobileuse.vnext.probe task_id=844 display_id=250 ownership=owned reused=false
PASS app_list_controlled task_id=844 display_id=250 ownership=owned
PASS app_kill pkg=com.mobileuse.vnext.probe user=0 target_tasks=844 ...
PASS app_close task_id=846 outcome=executed tasks=1
PASS app_close task_id=847 outcome=executed tasks=1
PASS app_kill_package pkg=com.mobileuse.vnext.probe ...
SKIP app_kill_primary_refused reason=controlled_primary_task_absent
SKIP open_primary_foreground reason=no_primary_same_package_task
SKIP app_soft_ownership reason=no_unregistered_owned_task display_id=250
SKIP app_claim reason=controlled_primary_task_absent
SKIP end_refused_borrowed reason=controlled_primary_task_absent
PASS end outcome=executed session=ended
PASS cancel ... can_start=true operation_state=finished
RESULT PASS
```

`SKIP` 均因该次探针运行缺少主屏受控任务（套件先做整包强停，主屏任务不复存在），不是实现拒绝；对应 `open_refused_primary_foreground`、软所有权 `owned`/`close`、`claim`、`end_refused_borrowed` 已由 §5 的手工 HTTP 闭环覆盖。

首次探针运行曾因配置保留非空 `allowed_origins` 而 `FAIL origin_allowed status=403`；正式 APK 的 Origin 白名单为空是既有设计（原生客户端不带 `Origin`），清空该私有配置后复查 `PASS`。

## 7. 未覆盖项与说明

- 探针套件的四项 SKIP 条件如 §6 所述，由手工 HTTP 覆盖同一语义；未在同一进程内用探针复跑。
- `shell am start -d <D>` 若把主屏后台单实例任务吸进虚屏，引擎无启动前基线，按虚屏实时在场视为 `owned`；保留为提案 §7.2 的能力边界。
- 部分 ROM/App 忽略 `EXCLUDE_FROM_RECENTS`；本机实测已复现，软所有权与收尾对账是实际护栏。
- 依赖 Agent 宿主的 MCP 配置、密钥轮换与重连由用户处理；本记录区分磁盘替换、独立进程探针与依赖方切换，未声称宿主已切换。