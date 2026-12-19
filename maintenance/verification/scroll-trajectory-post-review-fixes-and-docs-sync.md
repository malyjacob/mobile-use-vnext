# 滚动轨迹复核缺陷修复、单测补齐与正式文档同步验证记录

**范围声明：本次不涉及实机部署、APK 重构建或设备实测。** 本记录覆盖对已归档提案 [scroll-start-anchored-trajectory-and-tiers](../proposals/implemented/scroll-start-anchored-trajectory-and-tiers/proposal.md)（实现 `4a98fa1`、探针修正 `2c6b9a3`、归档 `0efbaa0`）实施复核后落地的 Go 引擎缺陷修复、单元测试补齐、正式文档同步与独立只读文档审计，并明确记录按用户决定暂缓未执行的探针/基准/重新发布项。

## 分诊结论

本轮改动全部属于**现行规范与已确认提案范围内的缺陷修复、单元覆盖补齐及正式文档漂移修正**，不改变 `/api/*` 契约、共同 `contract_version`（`59`）或设计取舍。按 [工程流程 §2](../process.md#2-哪些步骤可以跳过) 跳过讨论与提案（理由：判据与范围均已由原归档提案唯一锁定，且由用户明确指定直接执行文档同步审计与代码/单测修复、暂缓第 3 项探针与重发版）。

## 1. 现象与触发条件

对基线 `0efbaa0` 的复核发现三类问题：

1. **生产代码缺陷与边界疏漏**：
   - 三帧滚动判稳 `gesturePathAtC` 复用原派发段时只校验几何边界与行程，不检查新帧 C 中起点是否已被遮挡或超出静态梯队上限；当 C 帧在原起点出现无主异窗硬遮罩、外部遮挡或子滚动已覆盖原起点时，错误复用原段而不重选，或在不安全状态下放行早停。
   - `scrollScope.failure()` 在 `scrollUnionArea`（无主覆盖并集与有主扣除）及 `excessContributions` 中途取消后未统一返回 `invalid: true`，直接调用方可能拿到 `invalid=false` 且含未扣减/半截面积的错误归因。
   - `scrollOverlayContext.masksBlockScroll` 的独立 50% 遮罩门槛未先将 `masks` 裁到 `f.base`，当单矩形本窗可触区使 `f.base` 严格小于 `candidate.rect` 时会高估遮罩覆盖占比并误拒候选。
   - `revalidateScrollTarget` 在检测到容器换窗返回 `409 target_changed(point_changed)` 时未记录 `scroll.revalidate` 白名单日志；`resolveScrollPointPlan` 的不兼容拥有者截断分支未优先区分取消与证据损坏。
2. **正式文档严重漂移与事实写反**（原实现跳过文档审计遗留）：
   - `docs/interface.md` 几乎仅更新 `/health` 版本号，永久禁区、L3 排序/签名、旧 3 轴线/补 8 线/整段闭线段与坐标规则仍停留在旧版。
   - `docs/architecture.md` 将 `ACTION_DOWN` 与 `MOVE/UP` 跨窗语义写反（误写“`ACTION_DOWN` 起点可跨越窗口区域”），同时遗留 `GET /hierarchy` 的旧参数 `compressed=1` 及 L2/L3 瞬态复检归属表述偏差。
   - `docs/release.md` 版本表仍保留旧 `android_version_code=86` 与 `source_commit=b82b0a0`（与 `release/versions.json` 的 `87` / `5b13876` 不一致）。
   - `docs/integration.md` 未同步二维起点规划、坐标窗口门禁与遮罩反事实过滤；`docs/mcp.md` 遗漏 `bubble` 与共位仅用 L1/L2；`docs/client.md` 将 `tap`/`scroll` 直接执行说明误挂在 `5. Shell` 项下；归档提案 `proposal.md` 与 `README.md` 状态头仍残留“待归档提交”。
3. **单元测试覆盖缺口**（对照原提案 §8.1）：
   - 新增 4 份滚动测试仅覆盖 `down` 方向，缺少四方向（`up`/`down`/`left`/`right`）小屏穷举对照、镜像/旋转对称与档位行程单调性测试；
   - 缺少五入口（直接 ref / 子项提升 / 轴向回退 / 唯一内层委托 / 坐标）同容器一致性测试、`239/240` 有效跨度分界、中段障碍不缩短行程，以及 `masksBlockScroll` 的 `want != nil` 快路径 / `proofBefore && !proofAfter` / 无来源诊断专项测试。

## 2. 复现用例位置与先红证据

全部先红复现与新增回归测试位于 [internal/engine/scroll_trajectory_regression_test.go](../../internal/engine/scroll_trajectory_regression_test.go)。

修复前执行命令：

```powershell
$env:GOEXPERIMENT='jsonv2'
go test ./internal/engine -run '^TestScrollTrajectory(GesturePathAtC|FailureCancellation|OverlayHalfThreshold|WindowChangeLog)$' -v -count=1
```

修复前实际失败输出（先红证明）：

- `TestScrollTrajectoryGesturePathAtC`（4 个子例全红）：
  - `window_blocks_all`：`hard-blocked C start accepted: ... start:{X:540 Y:1776} end:{X:540 Y:624}`
  - `external_button_on_start_replans`：`want replanned start outside button, got ok=true ... start:{X:540 Y:1776}`
  - `tier_ceiling_l1_rejects_l2_start`：`L1 clue reused L2 start: ok=true ... start:{X:540 Y:1776}`
  - `moving_same_axis_child_on_start_replans`：`want replanned start above same-axis child, got ok=true ... start:{X:540 Y:1776}`
- `TestScrollTrajectoryFailureCancellation`（2 个关键子例红）：
  - `owned_deduct_cancel`：`cancelled owned deduction returned valid failure: calls=8 {invalid:false ... top:[{ref:n3 order:2 area:2540160} ...]}`
  - `excess_cancel`：`cancelled excess contributions returned valid failure: calls=7 {invalid:false ... top:[{ref:n4 order:3 area:540000} ...]}`
- `TestScrollTrajectoryOverlayHalfThreshold`：
  - `below_half_of_base`：`touchable=80: masksBlockScroll=true, want false`（对照组 `at_least_half_of_base` 通过）
- `TestScrollTrajectoryWindowChangeLog`：
  - `missing scroll.revalidate point_changed log`（仅输出 `act.target` 与 `act.delivered`，无 `scroll.revalidate` 事件）

## 3. 根因（`file:line`）

1. [internal/engine/settle_gesture.go](../../internal/engine/settle_gesture.go#L929-L940)（原 L935）：`gesturePathAtC` 仅判断 `s.validPrior(frame.start, frame.end)`，未调用 `s.acceptStart(frame.start, frame.relaxLevel, nil)` 也未检查 `s.covered`；同时 [settle_gesture.go](../../internal/engine/settle_gesture.go#L415) 的循环 `i < 2 && !gestureScrollAxisUsable(...)` 仅检查 A/B 帧，导致 C 帧的遮挡与梯队上限门禁悬空。
2. [internal/engine/scroll_failure.go](../../internal/engine/scroll_failure.go#L78-L155)：`scrollUnionArea(unowned, s.stopped)`、局部 `add()` 内的 `scrollUnionArea(covered, s.stopped)` 与 `excessContributions(prior, record)` 在 `s.stopped()` 触发后均未重检取消标记即返回 `failure`（且 `scrollUnionArea` 取消时返回 `0`，使扣除面积失真）。
3. [internal/engine/scroll_overlay.go](../../internal/engine/scroll_overlay.go#L422-L439)（原 L437）：`r` 已通过 `r.Intersect(f.base)` 收缩到有效窗口可触区，但 `scrollUnionArea(masks, ...)` 直接使用按 `candidate.rect` 收集的未裁剪 `masks` 与 `scrollOverlayHalfArea(r)` 比较。
4. [internal/engine/scroll.go](../../internal/engine/scroll.go#L1129-L1131)：容器换窗早退直接返回 `targetChangedError(targetChangedReasonPointChanged, ...)`，漏调 `e.logScrollRevalidate`。
5. [internal/engine/scroll_touch_layers.go](../../internal/engine/scroll_touch_layers.go#L238-L254)：不兼容拥有者检查 `scope == nil` 与 `scope.failure(nil)` 时未优先按 `v.planningCancelled()` 归类取消。

## 4. 修复提交与改动边界

- **修复提交**：本记录所在提交（基线 `0efbaa0`）。
- **生产代码改动**（仅 `internal/engine/` 5 处最小修复）：
  - [internal/engine/settle_gesture.go](../../internal/engine/settle_gesture.go)：`gesturePathAtC` 复用原段条件补齐 `!s.covered && s.validPrior(...) && s.acceptStart(frame.start, frame.relaxLevel, nil)`。
  - [internal/engine/scroll_failure.go](../../internal/engine/scroll_failure.go)：在无主并集、有主扣除、E 签名超额与 `excessContributions` 返回路径统一校验 `s.stopped()` 并返回 `scrollFailure{invalid: true}`。
  - [internal/engine/scroll_overlay.go](../../internal/engine/scroll_overlay.go)：将 `masks` 同步裁到 `r`（`baseClips`）后再计算 50% 独立遮挡门槛，并补齐 `scrollUnionArea` 与 `before/after` 空值处的取消短路。
  - [internal/engine/scroll.go](../../internal/engine/scroll.go)：容器换窗拒绝分支补记 `e.logScrollRevalidate(..., targetChangedReasonPointChanged)`。
  - [internal/engine/scroll_touch_layers.go](../../internal/engine/scroll_touch_layers.go)：不兼容拥有者分支的 `scope == nil` 与 `scope.failure(nil)` 显式区分取消与拓扑/证据损坏。
- **测试改动**：新增 [internal/engine/scroll_trajectory_regression_test.go](../../internal/engine/scroll_trajectory_regression_test.go)（8 组顶层测试：`TestScrollTrajectoryGesturePathAtC`、`TestScrollTrajectoryFailureCancellation`、`TestScrollTrajectoryOverlayHalfThreshold`、`TestScrollTrajectoryWindowChangeLog`、`TestScrollTrajectoryFourDirectionsProperty`、`TestScrollTrajectoryFiveEntriesConsistent`、`TestScrollTrajectoryExtent239And240AndMidPath`、`TestScrollTrajectoryOverlayCounterfactual`）。
- **文档与归档元信息改动**：同步 `docs/architecture.md`、`docs/interface.md`、`docs/integration.md`、`docs/mcp.md`、`docs/client.md`、`docs/release.md`，修正已归档提案 `proposal.md` 与 `README.md` 头部状态文字。
- **明确未改动**：`release/versions.json` 及版本生成文件、`android-control/app/`、`android-control/test-target/`、`build/release/` 与 `build/host-tools-manifest.json`。

## 5. 同类核查与验证结果

### 同类核查结论

- **`validPrior` 全仓核查**：仅两处调用——`scroll_ref_plan.go:223` 已同时校验 `s.acceptStart(prior.start, limit, prior)`，`settle_gesture.go:935` 为唯一漏检处，已修。
- **`scrollUnionArea` 全仓核查**：共 3 处生产调用——`ref_overlap_scroll.go:132` 后有 L170 取消门禁；`scroll_failure.go:78,107` 漏检取消，已修；`scroll_overlay.go:437` 漏裁 `f.base` 且漏检取消，已修。
- **`revalidateScrollTarget` 日志核查**：全函数其余 `targetChangedError` 出口均调用 `e.logScrollRevalidate`，仅 L1130 换窗分支遗漏，已补齐；`reason` 字段已在 `internal/eventlog/log.go:72` 白名单中。

### 环境与实测结果（仅主机构建、单测与文档审计，不含实机）

- 环境：Windows PowerShell、Go `1.27.1`、`GOEXPERIMENT=jsonv2`。
- **已实现并单测通过**：
  - 4 组先红回归 + 4 组原提案 §8.1 补齐单测（8/8 通过，`0.777s`）：
    ```powershell
    $env:GOEXPERIMENT='jsonv2'
    go test ./internal/engine -run '^TestScrollTrajectory(GesturePathAtC|FailureCancellation|OverlayHalfThreshold|WindowChangeLog|FourDirectionsProperty|FiveEntriesConsistent|Extent239And240AndMidPath|OverlayCounterfactual)$' -v -count=1
    ```
  - 版本源一致性与交叉编译、`go vet`（均退出码 `0`）：
    ```powershell
    ./scripts/generate-version.ps1 -Check
    # 输出: version source consistent: release=0.83.0 contract=59 android_version_code=87
    $env:GOEXPERIMENT='jsonv2'; $env:GOOS='linux'; $env:GOARCH='arm64'; $env:CGO_ENABLED='0'; go build ./...
    go vet ./...
    ```
  - 非引擎全量测试（`./scripts/test-nonengine.ps1`）：19 个包全部通过（17 个测试包 `ok`，2 个 `[no test files]`），耗时 `21s`。
  - 引擎全量测试（`./scripts/test-engine.ps1`）：`1116` 个顶层测试、`16` 个互斥并行分组全部 `ok`，墙钟耗时 `115.3s`（相比基线 `1108` 净增 `8` 组新顶层用例）。
- **独立只读文档审计**（按 `AGENTS.md` 第 15 条由独立只读 `research` subagent 执行）：
  - 首轮审出 4 项 major（`docs/interface.md:421` 整体硬覆盖且 `!directAxis` 返回 `axis_mismatch`、`docs/interface.md:423` 与 `docs/integration.md:247` 无已证前景单可行候选静默边界、`docs/architecture.md:159` L2/L3 瞬态复检适用范围、`docs/architecture.md:60` 残留 `compressed=1`）与 5 项 minor（`docs/client.md:104` 段落归属与措辞、`docs/architecture.md:163` 修饰歧义、`docs/interface.md:375` 限幅顺序、`docs/integration.md:246` 同句矛盾、`docs/interface.md:425` 与 `docs/integration.md:100,248` 各类内层委托范围）。
  - 全部 9 项经源码复核后采纳并修正，交同一只读审计者复检，取得 **`AUDIT CLEAN`**（6 份文档全部 96 处相对路径与页内/跨文件锚点链接核验通过，零过程性措辞，版本/清单/源码完全一致）。

## 6. 未覆盖项与暂缓事项

以下事项（对应本轮复核建议的第 3 项）**按用户明确指令暂缓未执行**，不在本记录中声称已验证：

1. **实机探针驱动断言补齐未执行**：[android-control/test-target/scroll_trajectory_cases.py](../../android-control/test-target/scroll_trajectory_cases.py) 尚未补全原提案 §8.2 的多项断言，包括：
   - `amount_960` / `amount_961` 仅执行了 `down/page`，尚未补跑 `step` / `half` / `full` 及 `edge` / `zero` 断言；
   - 成功例尚未校验 `observation.status=complete`、`drift ≤ 1`、`cancel=0`、`clicks=0`、`mask=0`、`onCard`、`barrier`、`start/end/onscreen` 及 `unknown` 警告的 `code`/`refs` 归属；
   - 拒绝例尚未校验 `wheel_edge` 拒绝、`422` 的 `code`/`reason`/`scope`/`scope_ref`、`409` 的 `phase`/`kind`/`original_ref`/`recovery_attempted`，以及 `window_point` 独立弹窗的 `dialogTrace` 零触摸；
   - MCP 子例尚未核对 `status(P)` 操作回放一致性。
2. **性能基准实测对照未执行**：未运行 `BenchmarkScrollTrajectory`、`BenchmarkScrollRiskReselect` 与基线的 `ns/op`、`B/op`、`allocs/op` 对照记录。
3. **重发版、实机部署与 Release 说明更新未执行**：本次 5 处 Go 引擎修复尚未提升版本号或重新构建/核验 `build/release/control.apk` 与 `build/mcp-probe.exe`，未覆盖安装到 OnePlus 实机、未重跑独立 HTTP MCP 探针与探针 App 物理矩阵，也未重写 GitHub `v0.83.0` Release 文案。因此当前线上手机已安装的 `0.83.0` APK 仍对应构建提交 `2c6b9a3`，不含本提交中的 5 处引擎修复。

> 注：上述第 1–3 项中的探针驱动断言加固、Go 滚动性能基准实测及 `0.83.1` 双端构建、OnePlus 同签名覆盖安装、独立 HTTP MCP 探针与 24 例物理矩阵已随后完成，详见 [scroll-trajectory-0831-release-and-probe.md](scroll-trajectory-0831-release-and-probe.md)（远端推送与 GitHub Release 仍待用户决定）。
