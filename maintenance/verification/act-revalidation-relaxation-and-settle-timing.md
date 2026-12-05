# 验证记录：act 文本重验放宽与按动作延后收敛首帧（0.52.0 / 契约 41）

**涉及实机**：是。

提案：[act-revalidation-relaxation-and-settle-timing.md](../proposals/implemented/act-revalidation-relaxation-and-settle-timing.md)。
发行 `0.52.0`、共同契约 `41`、Android `versionCode=54`，版本源 [release/versions.json](../../release/versions.json)。
实现提交：`eb4f9a9c9f6c18f7302f766381d6ca267cefa27b`（主实现）与 `a0d8a8ec281d5c11c7f0755609c161afe3140a24`（实现审查低严重度项修正）；最终构建源码提交 `a0d8a8ec281d5c11c7f0755609c161afe3140a24`。
设备：OnePlus PKR110（Android 16，Shizuku Shell，非 root）；虚拟屏会话。

## 1. 结论分层

| 层次 | 结论 |
| --- | --- |
| 已实现 | `text` 主重验双侧 `Editable` 时忽略自身 `Text` 与 `Clickable`/`LongClickable`；Attempt 1 纯内存重锚（`attempts=1`）；`SettlePolicy.InitialDelay` 与 `Act`/`ActGesture`/`ActTextWrite`/`ActKeyEdit`/`AppAction` 分流；`text` 部分结果回落显式 `ActTextWrite`；版本 `0.52.0`/`41`/`54` |
| 已单测 | `test-nonengine` 17 包全过；`test-engine` 6 组 829 项全过；`go vet ./...`、`linux/arm64` 交叉编译、`generate-version -Check` 通过 |
| 已构建与磁盘替换 | `build/release/control.apk` `22,891,749 B`、SHA-256 `1c59ac42e9817fff90dd04855c578b04b6057c285533dee6612bc55db126c5e3`；`build/mcp-probe.exe` `9,989,120 B`、SHA-256 `596d979e513b67807e83e9c38c471755ba59e0736a05c89593d81fa66722fd64`；双清单 `PASS` |
| 已安装（真机） | `adb install -r build/release/control.apk` 返回 `Success`；`versionCode=54`、`versionName=0.52.0`；`/health` 返回 `0.52.0`/`41`；原接入密钥、控制同步与账本继续可用（App 私有数据保留，未卸载、未清库） |
| 已实测 | 文本值外部变化后 `text` 首帧直通（无 `409`、无 `auto_recovery`）；设置搜索转场、`scroll` 惯性、`text(auto_submit=false)`、`act(image=true)` 与 `end` 清理闭环；关闭系统动画后复测转场/返回/纯写达到 2 帧；独立 Windows 探针 `RESULT PASS` |
| 未覆盖 | 实机安全构造“原位替换输入框”以触发 `attempts=1` 重锚；`long_press`/`bubble` 子标签未逐一实机构造（单测覆盖）；依赖 Agent 宿主配置与重连由用户处理 |

## 2. 实现与测试

### 2.1 单测与构建检查

```text
powershell -File scripts/test-nonengine.ps1
non-engine packages: 17 (internal/engine excluded) 全部 ok

scripts/test-engine.ps1
engine tests: 829 top-level names, 6 disjoint groups
G1 ok 311.3s tests=206
G2 ok 179.0s tests=123
G3 ok 134.4s tests=100
G4 ok 106.7s tests=120
G5 ok 482.2s tests=207
G6 ok 104.8s tests=73

GOEXPERIMENT=jsonv2 go vet ./...
GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...
scripts/generate-version.ps1 -Check
version source consistent: release=0.52.0 contract=41 android_version_code=54
```

新增测试集中在 `internal/engine/act_text_revalidation_relaxation_test.go` 与 `internal/engine/settle_tiers_test.go`：

- `text` 值变化、空→值、`Clickable`/`LongClickable` 翻转首帧通过（ref 与坐标路径）；严格 `tap` 策略反向对照必拒。
- `text` 值变化后失去 `Editable`/`Enabled`/`Password` 仍以 `target_changed` 拒绝且零派发；`Clickable` 放宽不得掩盖 `Resource` 变化的 `target_missing` 归因。
- `scope_blocked` 诊断保留 `blocking_refs`/`candidates`；`lineage_changed` 在值变化叠加时仍定位 `changed_ref`。
- Attempt 1 重锚守卫（显示代次变化）立即终止、不睡 `150ms`；`recovery_attempted` 按实际顺序去重。
- `InitialDelay` 延迟首帧且 STOP 可中断；动作分流选择；`450ms` 慢帧下 `scroll` 仍完成 2 帧并产出 `effect=not_observed`；`text_partial` 回落走 `ActTextWrite`。

既有夹具同步：`act_recovery_integration_test.go`、`act_revalidate_transient_test.go` 的 `attempts=2`/探针数改为 Attempt 1 直锚；`settle_test.go` 的策略选择与预算校验覆盖七档；`observation_continuity_integration_test.go`、`act_tap_scope_test.go`、`scroll_revalidate_test.go` 的 `Settle.*` 夹具随分流校准。

### 2.2 独立只读文档审计

对 `README.md` 与 `docs/{interface,architecture,integration,mcp,client,control-protocol,quickstart,release,runbook}.md` 执行独立只读审计。首轮发现契约头 `40` 残留与 Attempt 1 重锚范围表述过宽，修正后两轮复检均 `CLEAN`；最终 `release/versions.json` 与 `docs/release.md` 的 `source_commit` 同步为 `915dc06` 后再次复检 `CLEAN`。

## 3. 构建与清单

```text
pwsh -NoProfile -File scripts/build-release.ps1
Control APK: build/release/control.apk (22891749 bytes, release=0.52.0, vc=54)
PASS manifest=build/release/manifest.json release=0.52.0 contract=41 vc=54
  source_commit=a0d8a8ec281d5c11c7f0755609c161afe3140a24 tool_catalog=13/a3ee45141cc06b702f0b0cc3e2d16bd8c34da024f1d17e20c09e554a9d33fcf5 signer=85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7

pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
RESULT PASS host-tools release=0.52.0 contract=41 source_commit=a0d8a8ec281d5c11c7f0755609c161afe3140a24
```

| 产物 | 大小 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | `22,891,749 B` | `1c59ac42e9817fff90dd04855c578b04b6057c285533dee6612bc55db126c5e3` |
| `build/mcp-probe.exe` | `9,989,120 B` | `596d979e513b67807e83e9c38c471755ba59e0736a05c89593d81fa66722fd64` |

构建环境：Go `1.27.1`、`GOEXPERIMENT=jsonv2`、PowerShell `7.6.6`。Windows PowerShell 5.1 直接运行 `build-release.ps1` 时，APK 内两个 native `.so` 被以 `Deflate` 打包，清单核验报 `libdevice_service.so` 非 `STORED`；改用 `pwsh` 7.6.6 后构建与清单核验通过。这是构建宿主工具链行为，不影响产物内容与版本号。

## 4. 实机对照

同一 OnePlus PKR110、虚拟屏、ColorOS 设置；0.51.0/40 在覆盖安装前测量，0.52.0/41 在最终 `a0d8a8e` 构建上测量。时间为 `/api/act` 请求的端到端墙钟，含后置观察。

| 场景 | 0.51.0 | 0.52.0 |
| --- | --- | --- |
| `start` | 2605ms，stable/2 | 2811ms，stable/2 |
| `app.open` 设置 | 2402ms，stable/3 | 2277ms，stable/3 |
| 点开设置搜索 | 1457ms，stable/3 | 1199ms，stable/3 |
| `text(auto_submit=false)` 写入 `display` | 1259ms，stable/3 | 1023ms，stable/3 |
| 外部注入字符后再写（值 `displayX`） | 未在同一场景测量 | 888ms，stable/2，`auto_recovery` 省略 |
| `key BACK` | 1393ms，stable/3 | 1340ms，stable/3 |
| 设置列表 `scroll(down)` | 2571ms，unstable/5/max_samples，`observed` | 2148ms，unstable/4/max_samples，`observed` |
| 顶端边界 `scroll(up)` | 1805–1883ms，stable/3，`not_observed` | 1799–2094ms，stable/3，`not_observed`（首次仍 `observed`） |
| `tap + image=true` | 2607ms，unstable/5/max_samples，JPEG `466×1024` | 2332ms，unstable/5/max_samples，JPEG `466×1024` |
| `end` | 32ms，`cleanup pending→complete` | 4ms，`cleanup pending→complete` |

### 4.1 文本重验放宽

1. 打开设置搜索，`text(auto_submit=false)` 写入 `display` 成功。
2. 在同一 `O` 仍为当前观察时，经受管 `shell` 执行 `input -d <display_id> text X`，输入框值变为 `displayX`（在 `eb4f9a9` 构建上通过 `observe(full=true)` 读回确认）。
3. 对同一 `O` 再次执行 `text(auto_submit=false)` 写入 `displayX`：HTTP `200`、`outcome=executed`、`quality=stable/2/stable`、`auto_recovery` 省略，无 `409 target_changed`、无 `150ms` 重试。

该场景正是旧实现会因旧/新帧可编辑 `Text` 不同而拒绝的路径；最终 `a0d8a8e` 构建复跑同一路径仍为 `executed`/`stable/2`/无恢复标记。

### 4.2 转场与惯性手势

- 设置“点开搜索”后第一步由 0.51 的 3 帧降到 1.199s（0.51 为 1.457s），未再出现第 4 帧；本机仍取 3 帧，未达到提案理想 2 帧。
- `scroll(down)` 由 5 帧降为 4 帧、总耗时下降约 423ms，`effect=observed`；顶端边界仍稳定输出 `effect=not_observed`，未退化为 `unknown`。
- 未在实机把 `scroll` 压到 2 帧：ColorOS 惯性期超过当前 `InitialDelay=350ms + MinDwell=250ms` 的窗口；按提案 §9.2 本轮不改默认值，避免给短手势增加固定等待。

### 4.3 图片与收尾

`act(image=true)` 交付完整 JPEG（`466×1024`、`image/jpeg`、无 `image.error`），总耗时由 2.607s 降至 2.332s；带图刷新使 `samples=5`，符合默认 `Act` 上限 4 + 一次图片刷新。`end` 后首次响应 `cleanup=pending`，随后 `status {}` 为 `cleanup.state=complete`（`execution`/`tasks`/`recents`/`display` 均 `confirmed`），`can_start=true`。

### 4.4 关闭系统动画复测

在设备开发者选项中把 `window_animation_scale`、`transition_animation_scale`、`animator_duration_scale` 全部设为 `0.0` 后，用同一最终 `0.52.0/41/54` APK 复跑同一路径（新会话）：

| 场景 | 动画开启 | 动画关闭 |
| --- | --- | --- |
| `start` | 2811ms，stable/2 | 2264ms，stable/2 |
| `app.open` 设置 | 2277ms，stable/3 | 2233ms，stable/3 |
| 点开设置搜索 | 1199ms，stable/3 | 1014ms，stable/2 |
| `text(auto_submit=false)` 写入 | 1023ms，stable/3 | 736ms，stable/2 |
| `key BACK` | 1340ms，stable/3 | 929ms，stable/2 |
| 设置列表 `scroll(down)` | 2148ms，unstable/4/max_samples，`observed` | 2133ms，unstable/4/max_samples，`observed` |
| 顶端边界 `scroll(up)` | 1799–2094ms，stable/3，`not_observed` | 1889–1976ms，stable/3，`not_observed` |
| `tap + image=true` | 2332ms，unstable/5/max_samples | 2011ms，stable/3，JPEG `466×1024` |

结论：系统动画关闭后，转场（搜索）、返回和纯写均达到 2 帧，说明 `Act` 的 `InitialDelay=120ms` 在无动画时已能跳过起跳段；`scroll` 仍为 4 帧，因为列表惯性 fling 属于滚动物理而非系统动画，改变动画缩放不缩短其滑行时间，边界仍稳定产出 `not_observed`，未退化为 `unknown`。本轮未修改默认毫秒值：有动画设备仍需 3 帧收敛，但相对 0.51 已减少帧数与耗时。

## 5. 独立探针

`build/mcp-probe.exe` 替换后，经 `adb forward tcp:18881 tcp:18880`（设备 HTTP）与 `adb forward tcp:18883 tcp:18882`（手机 HTTP MCP）运行：

```text
./build/mcp-probe.exe -transport http-remote -config <私有探针配置> \
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

输出 `RESULT PASS`。关键明细：线上目录 13 工具与源码/清单一致、目录指纹 `a3ee45141cc06b702f0b0cc3e2d16bd8c34da024f1d17e20c09e554a9d33fcf5` 匹配、两份清单 `release=0.52.0`/`contract=41`/`sha256=match`、`server/discover` 与兼容 `initialize` 说明一致、`start`/`observe`/`snap`/`wait_for`/`shell`/`inspect`/`act`/`end`/取消闭环全部 `PASS`；其中 `act key=BACK` 后观察 `quality=stable samples=3`。探针结束后会话 `ended`、`cleanup=complete`，`can_start=true`。

## 6. 未覆盖项与说明

- **Attempt 1 实机重锚**：需要在设置页安全构造“输入框原位被同语义新控件替换且满足唯一锚点”的帧，设备上未构造；该路径由 `act_recovery_integration_test.go` 与新增的 Attempt 1 守卫/顺序测试覆盖。
- **普通 `tap`/`long_press` 数字计数与 `bubble` 子标签**：按提案明确暂缓，未放宽；对应严格拒绝由既有与新增单测覆盖，本轮未做实机专项。
- **2 帧收敛目标**：本机转场仍为 3 帧、惯性滚动 4 帧；相对 0.51 已减少帧数与耗时，但未达到提案理想上限。未调整默认毫秒值，原因是更长 `InitialDelay` 会给无动画同页动作增加固定等待；后续可按更多机型样本再校准。
- **依赖 Agent 宿主**：Windows 探针验证独立进程与手机 HTTP MCP；宿主 Agent 的配置与重连由用户处理，不计入本轮结论。
