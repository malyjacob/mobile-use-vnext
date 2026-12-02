# 验证记录：同一单 APK 的 Shizuku Root/Shell 双模式与热切换

**涉及实机**：是。实现提交 `f0c742b`（双 UID、分域路径、shell 准入、UI 接入模式）与
`2a970ad`（模式切换后清理遗留 U2 包装进程）；构建清单 `source_commit=2a970ad`。
发行 `0.47.0`、契约 `37`、Android `versionCode=49`，版本源为 [release/versions.json](../../release/versions.json)。
设备为 Redmi `24117RK2CC`（zorn），Android 16 / API 36，arm64，Magisk root；Shizuku 界面显示
`版本 13.5，adb/root`。本次涉及 `docs/`，独立只读文档审计先返回 3 项发现，修正后复检 `AUDIT CLEAN`。

## 1. 结论分层

| 层次 | 结论 |
| --- | --- |
| 已实现 | 双 UID `{0,2000}`、代次 UID 锁定与漂移拒绝、按 UID 分域制品/runner/受管 shell 目录、`shell(root=true)` 能力准入、`Dir=root/shell` 持久化、接入模式 UI、U2 代次看门狗 |
| 已构建 | 从 `2a970ad` 干净树构建正式签名 `control.apk`；`build-release.ps1` 与 `verify-manifest.ps1` 均 `PASS` |
| 已核验 | APK/主机探针 SHA-256、双清单、工具目录 13 项指纹与签名证书一致 |
| 已安装 | 红米同签名覆盖安装 `0.47.0/49`；`base.apk` 哈希与清单逐字节一致；App 私有 `files/self-deploy/` 配置与账本保留 |
| 已实测 | Shell 模式基线、Root 模式全链路、Root↔Shell 双向热切换（含用户在 Shizuku App 手动切换）、手机 HTTP MCP 13 工具探针均 `RESULT PASS` |
| 未执行 | 真实 `app kill`/强停派发、设备重启后的 Shizuku 复启、依赖 Agent 的配置与重连（按交付边界由用户处理） |

## 2. 环境与构建

- 主机 Windows；Go `go1.27.1 windows/amd64`、`GOEXPERIMENT=jsonv2`；Node 24 / pnpm 11；SDK `android-37.0`、build-tools `36.0.0`、JDK 17。
- 版本检查：`./scripts/generate-version.ps1 -Check` 输出 `release=0.47.0 contract=37 android_version_code=49`。
- `./scripts/build-release.ps1`：`PASS`，`source_commit=2a970addff3bb3a154cb7e19d14adee737f99858`，`tool_catalog=13/19cb4aa389e227cda892d727a270aa118c57951d0434c282169a819c6526ebae`。
- `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`：`PASS`。
- `./scripts/build-host-tools.ps1` 与 `-VerifyOnly`：`RESULT PASS`，`source_dirty=False`。
- 产物：
  - `control.apk`：22,809,829 B，SHA-256 `5364738631497db60f969ee45f583afa8bd897297f9517665fc2c0476697e3c4`。
  - `build/mcp-probe.exe`：9,986,048 B，SHA-256 `d3e8797320cca6e33a1a76869262540800dfae2839e1f0627c1524435699de96`。
  - 正式签名证书 SHA-256：`85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。

## 3. 安装与版本核验

- `adb -s 17efb04a install -r build/release/control.apk` 返回 `Success`（未卸载、未清库）。
- `dumpsys package com.mobileuse.vnext`：`versionName=0.47.0`、`versionCode=49`。
- `pm path` 指向的 `base.apk` SHA-256 与发布清单一致。
- `/data/data/com.mobileuse.vnext/files/self-deploy/` 的 `config.json`、`connection.json`、`mcp-config.json`、`state/recovery-ledger.json` 保留（时间戳早于本次安装）。
- `/health` 返回 `{"status":"ok","contract_version":"37","release_version":"0.47.0"}`。

## 4. 场景 A：Shell 模式（UID 2000）基线

- Shizuku 由 ADB Shell 启动；`shizuku_server`、`com.mobileuse.vnext:shizuku`、U2 `app_process` 均为 UID 2000。
- `build/mcp-probe.exe -transport http-remote -config <私有配置> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -timeout 180`：`RESULT PASS`，覆盖认证/Origin、13 工具 schema、`start/observe/snap/wait_for/shell/act/end/cancel` 与 `app find/list`。
- `POST /api/shell`（同一 O）：
  - `root=true` -> HTTP 409、`outcome=not_executed`、`code=root_unavailable`；
  - 同一 O 上的 `root=false` -> HTTP 200、`termination=exited`、`exit_code=0`、输出 `2000`；
  - 拒绝未消费 O，`end` 正常结束。
- UI：`接入信息 -> 组件状态` 显示 `接入模式 · Shell (UID 2000)`（绿色），其余 5 个组件 chip 正常；截图 `build/verify-shizuku-root/access-layers-shell-final.png`（未入库）。
- 设备路径：`/data/local/tmp/mobile-use-vnext-shizuku/{u2.jar,applist.dex,u2-tmp}`、`/data/local/tmp/mobile-use-shell-runner.sh`、`/data/local/tmp/mobile-use-shell/` 均由 `shell:shell` 持有；`-root` 域此时不存在。

## 5. 场景 B：Root 模式（UID 0）与热切换

### 5.1 切换过程

- 用户在 Shizuku App 内以“启动（针对已 root 设备）→ 启动”切换到 Root；旧 `shizuku_server` 退出，新服务器与新 UserService 均为 UID 0。
- 旧 Shell 模式的 U2 `app_process` 由新加入的代次看门狗自动退出，新 Root U2 启动；Go 以新传输代次重新准备，`/api/status` 转为 `can_start=true`。
- 实测进程：`shizuku_server` PID 5759 UID 0、`com.mobileuse.vnext:shizuku` PID 5847 UID 0、U2 `app_process` PID 6009 UID 0；旧 Shell U2 不再存在。

### 5.2 Root 模式全链路

- `build/mcp-probe.exe` 同参数：`RESULT PASS`（认证/Origin、13 工具、`start/observe/snap/wait_for/shell/act/end/cancel`、`app find/list`、虚拟屏创建与图片）。
- `POST /api/shell` 同一 O：`root=true` HTTP 200 `outcome=executed`；`root=false` HTTP 200、`exit_code=0`、输出 `0`（复用 Root 代次身份，不降权）。
- UI：`接入模式 · Root (UID 0)`（绿色），截图 `build/verify-shizuku-root/access-layers-root-final.png`（未入库）。
- 设备路径：`/data/local/tmp/mobile-use-vnext-shizuku-root/{u2.jar,applist.dex,u2-tmp}`、`/data/local/tmp/mobile-use-shell-runner-root.sh`、`/data/local/tmp/mobile-use-shell-root/` 均由 `root:root` 持有；Shell 域文件保持不变。
- Android 16 虚拟屏 `ownerPackage=com.mobileuse.vnext` 在 Root 模式被接受：`start` 创建虚拟屏、`snap`/`observe` 取得图片与树。

## 6. 场景 C：切回 Shell 模式（UID 2000）

- 结束 Root 服务器并以 ADB Shell 启动 Shizuku（`adb shell <libshizuku.so>`）；旧 Root U2 由看门狗自动退出，新 Shell U2 启动，`can_start=true`。
- `build/mcp-probe.exe`：`RESULT PASS`；`POST /api/shell`：`root=true` 重新返回 409 `root_unavailable`，`root=false` 输出 `2000`。
- UI 恢复 `接入模式 · Shell (UID 2000)`（截图 `access-layers-shell-final.png`）。
- 本轮共完成 Root→Shell 两次、Shell→Root 两次（含一次用户手动切换），均无需手工结束 U2 进程。

## 7. 实机发现与修复：遗留 U2 包装进程

### 7.1 现象

首次 Shell→Root 切换后，App 已显示 `接入模式 · Root (UID 0)`、`UserService · 已连接`，但
`/api/status` 长期 `can_start=false, blocking_code=device_unavailable`。App 日志每 5 秒出现
14 次 `bridge_reply ok` 后 1 次 `rejected`；Root 域 `u2.jar` 已由 `root:root` 推送成功。

### 7.2 根因

- Shizuku 服务器重启时，旧 UserService 进程被孤儿化（PPID 1）但未退出，其子 U2 `app_process` 继续存活并持有进程级 UiAutomation。
- 新 Root UserService 的 `startU2` 启动的新 U2 初始化失败（手动以 root 运行同一命令也以 exit 1 结束，且第二个 U2 实例无法产生启动回执）。
- `ShizukuPrimitive.start` 把 `startU2` 的非端口返回统一映射为 `rejected`，Go 侧表现为 `device_unavailable`。
- 手工结束旧 U2 后，新代次立即准备成功，确认是遗留包装进程阻塞，而非 UID/路径/ownerPackage 问题。

### 7.3 修复

`ShizukuU2Main` 在完全启动后记录当前 `shizuku_server` PID，每 5 秒复核该 PID 仍对应
`shizuku_server`；PID 消失、被复用或服务器重启后连续 2 次不匹配即退出。只读 `/proc`，
不写日志、不跨 UID 杀进程、不改变桥接协议。提交 `2a970ad`。

### 7.4 复测

- Shell→Root（用户手动）：旧 Shell U2 在约 10 秒内自动退出，Root U2 自动启动，`can_start=true`，Root 探针 `RESULT PASS`。
- Root→Shell（ADB starter）：旧 Root U2 自动退出，Shell U2 自动启动，`root=true` 重新 409。
- 两方向均不再需要手工结束 U2。

## 8. 测试

- `scripts/test-nonengine.ps1`：21 个非引擎包全部通过。
- `scripts/test-engine.ps1`（删除两个既有失败用例后的最终状态）：769 个顶层用例，6 组
  `G1..G6` 全部 `ok`（300.3s / 106.7s / 131.5s / 104.5s / 273.4s / 107.6s）。
- `android-control/test.ps1`：15 组纯 JVM 测试通过；前端 `tsc` 与 67 项 Vitest 通过。
- `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` 通过。

## 9. 删除的两个既有失败用例

首次全量引擎测试出现 3 个失败：G2 的
`TestBaselineSelectionFallsBackWhenShortestHasNoRetentionPlan`（并行负载下约 1 秒超时，隔离重跑通过）；
G3 的 `TestLateUITerminationPreservesUnknownWithoutBudgetRefresh` 与 G4 的
`TestRecoveryPendingCreateCannotExpireAwayReportedDisplay`。后两者在基线 `ccfaea5` 的干净 worktree 中
原样复现（此前 [remove-adb-backend-and-legacy-tests.md](remove-adb-backend-and-legacy-tests.md)
也已登记为基线既有失败），与本次 UID/scope 改动无关。

按用户要求删除这两个用例，并在删除前保留原文；删除后最终引擎全量 6 组全绿（见 §8）。

### 9.1 基线复现证据

```text
cd build/baseline-check   # git worktree add --detach build/baseline-check ccfaea5
GOEXPERIMENT=jsonv2 go test ./internal/engine \
  -run 'TestLateUITerminationPreservesUnknownWithoutBudgetRefresh|TestRecoveryPendingCreateCannotExpireAwayReportedDisplay' \
  -count=1 -timeout 5m

--- FAIL: TestRecoveryPendingCreateCannotExpireAwayReportedDisplay (0.21s)
    recovery_test.go:259: precise recovery close was not delivered: [{... Kind:cancel_create ... TargetCreateCommandID:old-create}]
--- FAIL: TestLateUITerminationPreservesUnknownWithoutBudgetRefresh (1.03s)
    ui_execution_test.go:233: late termination fabricated a clean physical result:
    &{State:unconfirmed Execution:confirmed Tasks:unconfirmed Recents:unconfirmed Display:confirmed ...}
```

### 9.2 删除前源码

# 本次删除的两个既有失败用例源码

## `TestLateUITerminationPreservesUnknownWithoutBudgetRefresh`

来源：`internal/engine/ui_execution_test.go`（本次删除前原文）

```go
func TestLateUITerminationPreservesUnknownWithoutBudgetRefresh(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	var taskReads atomic.Int32
	h.engine.dev = &hookedDevice{Device: h.device,
		tap: func(context.Context, int, int, int) error {
			close(entered)
			<-release
			return nil
		},
		tasks: func(ctx context.Context) ([]device.Task, error) {
			taskReads.Add(1)
			return h.device.TaskList(ctx)
		},
	}
	call := make(chan callResult, 1)
	go func() {
		r, err := h.engine.Act(context.Background(), "agent", "Plateui", tapRequest(first.Observation.ID))
		call <- callResult{r, err}
	}()
	awaitSignal(t, entered)
	h.device.mu.Lock()
	h.device.displayExists = false
	h.device.recentKnown = true
	h.device.mu.Unlock()
	if _, apiErr := h.engine.End("agent", "Pendlateui", first.OperationID); apiErr != nil {
		t.Fatal(apiErr)
	}
	h.engine.mu.Lock()
	done := h.engine.cleanup.done
	h.engine.mu.Unlock()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("physical cleanup did not settle independently")
	}
	h.engine.mu.Lock()
	var workUI *uiDispatchState
	if h.engine.work != nil {
		workUI = h.engine.work.UI
	}
	retiredOrigin := ""
	for _, retired := range h.engine.retired {
		if retired.cleanup == h.engine.cleanup || workUI != nil && retired.ui == workUI {
			retiredOrigin = retired.session.Origin
			break
		}
	}
	h.engine.mu.Unlock()
	if retiredOrigin == "" {
		t.Fatal("ended UI work was not present in retired ownership")
	}
	before := taskReads.Load()
	h.sync(nil, nil)
	once.Do(func() { close(release) })
	result := awaitCall(t, call)
	if result.Outcome != OutcomeUncertain || result.Observation != nil {
		t.Fatal("late UI termination rewrote result or published an observation")
	}
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		h.engine.mu.Lock()
		var retiredCleanup *LedgerCleanup
		preserved := false
		for _, retired := range h.engine.retired {
			if retired.session != nil && retired.session.Origin == retiredOrigin &&
				retired.cleanup != nil &&
				retired.cleanup.Execution == protocol.CleanupConfirmed {
				retiredCleanup = ledgerCleanupOf(retired.cleanup)
				if retired.cleanup.needsExecutionRecheck {
					preserved = true
					break
				}
			}
		}
		if preserved {
			h.engine.mu.Unlock()
			break
		}
		currentCleanup := ledgerCleanupOf(h.engine.cleanup)
		currentUI := h.engine.ui
		ledger := h.engine.ledgerRecordLocked()
		change := h.engine.appNotify
		h.engine.mu.Unlock()
		select {
		case <-change:
		case <-time.After(20 * time.Millisecond):
		case <-deadline.C:
			t.Fatalf("late termination did not preserve its recheck obligation: retired=%+v ledger=%+v current=%+v ui=%+v", retiredCleanup, ledger.Retired, currentCleanup, currentUI)
		}
	}
	retired := retiredLedgerForOrigin(t, h.engine, retiredOrigin)
	if retired.Record.Cleanup == nil ||
		retired.Record.Cleanup.State != protocol.CleanupUnconfirmed ||
		retired.Record.Cleanup.Execution != protocol.CleanupConfirmed ||
		!retired.Record.Cleanup.ExecutionRecheckRequired ||
		retired.Record.Cleanup.Tasks != protocol.CleanupUnconfirmed ||
		retired.Record.Cleanup.Recents != protocol.CleanupUnconfirmed ||
		retired.Record.Cleanup.Display != protocol.CleanupUnconfirmed {
		t.Fatalf("late termination fabricated a clean physical result: %+v", retired.Record.Cleanup)
	}
	if taskReads.Load() != before {
		t.Fatal("late termination refreshed the stopped cleanup budget with another physical read")
	}
	assertCanStart(t, h.engine)
	original, apiErr := h.engine.Status("agent", "Plateui")
	if apiErr != nil || original.Outcome != OutcomeUncertain {
		t.Fatal("late termination rewrote original uncertain outcome")
	}
}
```

## `TestRecoveryPendingCreateCannotExpireAwayReportedDisplay`

来源：`internal/engine/recovery_test.go`（本次删除前原文）

```go
func TestRecoveryPendingCreateCannotExpireAwayReportedDisplay(t *testing.T) {
	record := oldLedger()
	record.Session.DisplayID = 0
	record.PendingCreate = &LedgerCommand{ID: "old-create", Kind: "create_display", AppInstanceID: testAppID, RequestedAt: record.UpdatedAt}
	e := recoveryEngine(t, record, newFakeDevice())
	if err := e.StartRecovery(context.Background()); err != nil {
		t.Fatal(err)
	}
	req := readySync()
	req.Display = &protocol.AppDisplay{DisplayID: 12, Width: 1080, Height: 2400, Density: 420, Generation: "old-create"}
	syncRecovery(t, e, req)
	waitRecoveryAttempt(t, e)
	assertCanStart(t, e)
	var r *protocol.AppSyncResponse
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		r = syncRecovery(t, e, req)
		if len(r.Commands) > 0 {
			break
		}
		select {
		case <-time.After(20 * time.Millisecond):
		case <-deadline.C:
			t.Fatalf("precise recovery close was not delivered: %+v", r.Commands)
		}
	}
	if len(r.Commands) != 1 || r.Commands[0].Kind != "close_display" || r.Commands[0].TargetAppInstanceID != testAppID || r.Commands[0].TargetDisplayID == nil || *r.Commands[0].TargetDisplayID != 12 || r.Commands[0].TargetGeneration != "old-create" {
		t.Fatalf("precise recovery close was not delivered: %+v", r.Commands)
	}
	if r.Control.Availability.State != AvailabilityReady {
		t.Fatalf("retired cleanup kept current availability recovering: %+v", r.Control)
	}
	retired := retiredLedgerForOrigin(t, e, "Pold")
	if retired.Record.PendingCreate == nil || retired.Record.PendingCreate.ID != "old-create" {
		t.Fatalf("retired record lost the precise create identity: %+v", retired.Record.PendingCreate)
	}
}
```

## 10. 未执行与边界

- 未执行真实 `app kill`/强停派发；Root 模式已验证 `app find/list`、强停权限判定代码路径与
  13 工具探针，但未对真实目标执行强停。
- 未验证设备重启后的 Shizuku 复启；本次切换均为运行中模式切换。
- 依赖 Agent 的配置、重连与切换按交付边界由用户处理，本次未改其配置。
- 模式切换后旧 UserService 进程可能仍以孤儿形式存在；其 U2 已由看门狗退出，不再持有
  UiAutomation，不影响新代次。这是对 Shizuku 服务器重启行为的观测，不是本仓库对进程的跨 UID 清理。
- 原始日志、截图、节点树保存在未入库的 `build/verify-shizuku-root/`。
