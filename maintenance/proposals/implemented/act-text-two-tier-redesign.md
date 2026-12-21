# 提案：重构 `act.text` 为两档风险分层底座并简化写后取证链

状态：已实现（实现提交 `a31efac0b5935dada848039e04075cceed1013a8`，2026-12-22）。
实现与验证记录：[act-text-two-tier-redesign.md](../../verification/act-text-two-tier-redesign.md)
基线提交：`c628972fc88978b89c5783004611b84b2ef67aba`（分支 `master`，2026-12-22）。
适用范围：`POST /api/act` 中 `operation.type="text"`（含 `ref` 与坐标 `{x, y}` 两条入口、`auto_submit=false` 纯写入与 `auto_submit=true` 自动提交两条档位），以及经 `internal/client`、`internal/mcp`、`scripts/mcp-probe` 透传/投影和经 Android Shizuku `ShizukuTextSources` 执行的同一条文本输入路径。
影响范围：`android-control/app/src/main/java/com/mobileuse/vnext/shizuku/`（`ShizukuTextSources.java`、`ShizukuSourceRequest.java`、`ShizukuSourceReader.java`、`ShizukuHierarchyDumper.java`，删除 `ShizukuTextListener.java`、`ShizukuTextEvidence.java`）、`android-control/app/src/test/java/com/mobileuse/vnext/shizuku/` 与 `android-control/test.ps1`、`android-control/test-target/`（独立探针 App `com.mobileuse.probe` 新增 `TextRedesignActivity.java`、`TextRedesignTargetActivity.java`、`res/values/text_redesign_ids.xml`、`AndroidManifest.xml` 注册与驱动 `text_redesign_cases.py`）、`internal/device/types.go`、`internal/android/`（`source_text.go`、`text.go` 及测试）、`internal/protocol/`（`warnings.go`、`responses.go`、`decode_response.go`、`errors.go` 及测试）、`internal/engine/`（`act.go`、`text_stage.go`、`text_focus_binding.go`、`text_submit.go`、`text_partial.go`、`text_recovery.go`、`retirement.go`、`act_warnings.go`、`ui_execution.go`、删除 `text_source.go` 及对应测试）、`internal/client/`、`internal/mcp/`（`result_text.go`、`schema.go` 及测试）、`skills/mobile-use/SKILL.md`、`scripts/mcp-probe/`、`release/versions.json` 及生成常量、`docs/`。
契约（`/api/*` 字段与 `contract_version`）：改变。`contract_version` 由 `59` 递增为 `60`（同步 `release_version` `0.83.1` → `0.84.0`，`android_version_code` `88` → `89`）：
1. 扩展 `Result.warnings[]`（`WarningView`）新增受控可选字段 `stage`、`reason`、`expected_len`、`actual_len`，新增 3 个运行期 `text` warning `code`（`text_focus_conflict`、`text_readback_mismatch`、`text_readback_unavailable`），单次响应 warning 上限由 `2` 放宽至 `4`；
2. 移除 `Result.text_input.selection_restore`、只写请求因光标恢复异常暴露 `text_input` 的例外、`error.details.dispatch.move`/`restore` 与 `reason=selection_restore_unconfirmed`；
3. 纯写入（`auto_submit=false`）在 `issued=true && accepted=true` 但读回不符/不可用时，由 `409 text_result_uncertain`（无后观察）改为 `outcome=executed` + 后观察 + 运行期 warning；自动提交（`auto_submit=true`）在同一情形下由 `409 text_result_uncertain` 改为 `outcome=partial`（`409 text_submit_not_executed`、`stage=verify`、`reason=readback_mismatch|readback_unavailable`）+ 附带新 `ready O` + 运行期 warning；
4. `focus_unconfirmed`（`409 text_target_uncertain`、`stage=focus`、`dispatch.focus=dispatched`、`dispatch.write=not_attempted`、`outcome=uncertain`）在原会话有效且未超时时，经短暂判稳采集并在首次响应附带新 `ready O`（成功交付时省略 `recovery`；交付失败、重放或 `status(P)` 退回 `observe(P, retired)`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`ShizukuTextSources.java`、`internal/android/source_text.go`、`internal/engine/act.go`、`internal/engine/text_stage.go`、`internal/engine/text_submit.go`、`internal/engine/text_partial.go`、`internal/engine/text_recovery.go`、`internal/engine/retirement.go`、`internal/protocol/warnings.go`、`internal/mcp/result_text.go`、`skills/mobile-use/SKILL.md`）。

---

## 0. 摘要

跨 20 个真实 App 的实机取证（本地不入库取证路径 `.state/mobileuse-act-text-test-202612211446/mobile_test_report.md`）与 ColorOS 翻译换页专项复刻表明：现行 `act.text` 的 13 个典型失败案例中有 **9 例物理上已经成功执行**，却因过严的单一取证标准、写前写后共用严格节点刷新、未结合 `getHintText()` 判空、以及双焦点一票否决被判成 `uncertain` 并扣留后观察，迫使调用方额外发起 `observe`；与此同时，为兼容展示变形而引入的反射无障碍事件监听与主动挪光标探测带来了高复杂度与真实 UI/光标副作用。

本提案选定**两档风险分层底座重构**路线：坚守 `ACTION_SET_TEXT` 全文覆盖语义边界与 `ref`/坐标分工；拆分设备侧写前（严格）与写后（宽松）节点刷新并引入客观 `hintMatchesText` / `focused` 采样；写入阶段将双焦点由一票否决降级为 `text_focus_conflict` warning（仅 `enter_key` 自动提交前保留焦点冲突拦截）；按风险分级结算——纯写入在 `accepted=true` 但读回不符/不可用时放行 `executed + 后观察 + warning`，自动提交坚持内容吻合与上下文复核否则走 `partial + 新 ready O`；彻底移除反射事件监听、主动挪光标探测与 `selection_restore*` 分支；`focus_unconfirmed` 经 `Act` 档短暂判稳交付新 `ready O`。

明确不做：不静默降级为按键注入或剪贴板粘贴；不放宽密码框保护与 `ref` 假框静态拒绝；不跨页盲写；不新增 `act.text` 请求字段；不改动固定制品 `third_party/uiautomator/u2.jar`。

---

## 1. 问题

### 1.1 现象与代价

在 OnePlus PKR110（Android 16 / SDK 36，虚拟屏模式）跨 20 个真实 App 的 44 次 `act.text` 实机测试中，共捕获 14 次非 `target_changed` 拒绝（归为 13 个独立案例 `E01`–`E13`），其中 **9 例（69%）物理上已完成目标写入或清空**，却触发了误拒绝与额外往返：

1. **清空 `text=""` 假失败（7/13 例）**：
   - 5 例（设置 `E01`、哔哩哔哩 `E05`、小红书 `E06`、DeepSeek `E09`、百度贴吧 `E12`）物理已清空，因无障碍回读出占位符文本而报 `409 text_result_uncertain`（`stage=verify`、`reason=readback_mismatch`、`outcome=uncertain`），单次调用空耗 `344–495ms` 且扣留后观察，迫使 Agent 再调一次 `observe`；
   - 1 例（Markor `E11`）无 hint 清空后回读失败且 delta 期 `resource-id` 瞬态变化，报 `409 text_result_uncertain`（`reason=readback_unavailable`）；
   - 1 例（豆包 `E13`）清空后输入框自动失焦，报 `409 text_result_uncertain`（`reason=readback_unavailable`）。
2. **富文本合法归一化假失败（2/13 例）**：
   - ColorOS 便签标题区写入多行时 App 合法将 `\n` 归一化为空格（`E02`），清空后保留结构性 `\n`（`E03`）；纯写入场景下物理已生效，却因精确比对失败报 `409 text_result_uncertain` 并扣留后观察。
3. **混合页双焦点误杀（1/13 例，2 次拒绝）**：
   - 知乎发帖页（`E10`，含 `ref` 与坐标两次尝试）原生标题 `EditText` 与 WebView 正文同时报 `focused=true`，即便标题已持焦仍被全局焦点冲突检查拒写，报 `409 text_target_uncertain`（`stage=focus`、`reason=focus_unconfirmed`）。
4. **假框跨页换窗后不交付新页面（`E07` 专项复刻 5 组对照）**：
   - ColorOS 翻译首页视觉输入框实为跳转 `button`，`ref` 静态拒绝 `target_not_editable`；改用坐标点击后 `MainActivity → TextTranslationActivity` 在 `501ms` 内跨 Activity/Window 换页落定并自动聚焦真 `EditText`，但引擎报 `409 text_target_uncertain`（`reason=focus_unconfirmed`）却丢弃新页面、退回 `recovery: observe(P, retired)`，完成一次输入+清空共需 5 次调用、2 次中断。
5. **高风险、带副作用的复杂取证栈**：
   - 反射 hook `UiAutomation` 私有字段（`mLock`、`mOnAccessibilityEventListener`）及 64 序号事件状态机，在 Android 系统更新下存在维护风险；主动 `ACTION_SET_SELECTION` 挪光标探测与恢复会真实移动光标、触发滚动或输入法副作用，并衍生 `selection_restore=uncertain` 的特殊异常分支。

### 1.2 证据链

按独立代码通路逐条取证（基线 `c628972fc88978b89c5783004611b84b2ef67aba`）：

#### 通路 A：Android Shizuku 来源节点路径（主路径）

1. **写前与写后共用严格刷新，且硬性要求 `isFocused()`、`resource-id`、`content-description` 不变**：
   - `ShizukuTextSources.java:273`（写前）与 `ShizukuTextSources.java:313`（写后）以及 `getSourceText` 调用同一方法 `refresh(...)`（`ShizukuTextSources.java:340-370`）；
   - `ShizukuTextSources.java:343-348` 强校验 `!node.isFocused() || !node.isEditable() || !node.isEnabled() || !node.isVisibleToUser() || node.isPassword()` 以及 `!r.resource.equals(string(node.getViewIdResourceName())) || !r.description.equals(string(node.getContentDescription()))`。因此豆包清空后失焦（`E13`）或 Markor 瞬态 `resource-id` 变化（`E11`）在写后刷新即返回 `false`，直接 `invalidate(r.source, entry)` 并返回 `value=null`。
2. **空态采样仅认 `isShowingHintText()`，未处理 `getText() == null` 与 `getHintText()`**：
   - `ShizukuTextSources.java:397-399`：`result.put("value", node.isShowingHintText() ? "" : text == null ? null : text.toString())`。当无 hint 输入框清空后 `getText()` 返回 `null` 时，`value` 置 `null` 触发 `readback_unavailable`（`E11`）；当国产 App 清空后 `getText()` 返回占位符文本且不设 `isShowingHintText() == true` 时，`value` 返回占位符文本且未上报 `getHintText()` 比对事实（`E01`/`E05`/`E06`/`E09`/`E12`）。
3. **反射事件监听与主动选区探测耦合在 RPC 层**：
   - `ShizukuTextListener.java:31-52` 通过反射访问 `UiAutomation.mLock` 与 `mOnAccessibilityEventListener`；
   - `ShizukuTextEvidence.java:7-97` 维护 64 序号事件与选区状态机；
   - `ShizukuSourceRequest.java:14-66` 编码 4 个 RPC（`getSourceText`、`setSourceText`、`selectSourceText`、`closeSourceText`）与 18 字段响应（含 11 个事件/选区字段）；
   - `ShizukuHierarchyDumper.java:43-50` 路由 `closeSourceText` 与 `sources.execute(...)`；
   - `internal/android/source_text.go:11-160` 封装 `SelectSourceText`、`CloseSourceText` 与 18 字段 `decodeTextResult` / `decodeTextEvidence`；
   - `internal/device/types.go:265-295` 携带 `TextTarget.Watch`、`TextResult.Evidence` 与 `TextEvidence`。

#### 通路 B：Go 引擎聚焦、验证、结算、告警与恢复路径

4. **双焦点全局一票否决与误早停散布在 7 处**：
   - `internal/engine/text_focus_binding.go:64-72` 定义 `conflictingTextFocus(c, target)`（同屏任一其他 `Editable && Focused` 节点即返回 `true`）；
   - 重验阶段：`internal/engine/act.go:968`（`revalidateActTarget` 中已聚焦同源框若遇双焦点直接报 `409 target_changed(capability_changed)`，未进 `dispatchText`）；
   - 聚焦绑定与轮询阶段：`internal/engine/act.go:2451`（`focusTextPoint`）、`act.go:2516-2533`（`focusTextWithPointGuard` 坐标路径只要整屏任意位置存在已聚焦可编辑节点即直接 `break` 放弃轮询，导致混合页延迟获焦被残留焦点打断）、`act.go:2538` 与 `2544`（`focusTextWithPointGuard`）、`act.go:2773`（`bindFocusedText` 同源路径）、`act.go:2879` 与 `2885`（`bindFocusedTextAtPoint`）、`internal/engine/text_focus_binding.go:209-214`（`bindFocusedTextByParentAnchor`）。
5. **纯写入与自动提交共用严格读回门禁，失败一律 `uncertain` 且不给后观察**：
   - `internal/engine/act.go:2418-2429`：`verifyTextWriteReadback` 只要未精确相等（且未被事件/挪光标探测救回），无论 `autoSubmit` 真假、无论 `result.Accepted` 真假，一律返回 `OutcomeUncertain, nil, apiErr`；
   - `internal/engine/act.go:362-375`：进入 `OutcomeUncertain` 分支，直接调用 `e.markDispatchUnknown(work)` 并结束操作，不采集后观察；
   - `internal/engine/text_source.go:78-287` 实现 `verifySource`、`checkSourceSubmit` 与 `probeSource`（主动移动光标至 `0` 再恢复至 `k`，失败报 `selection_restore_unconfirmed`）。
6. **`focus_unconfirmed` 丢弃点击后新页面**：
   - `internal/engine/act.go:2471-2579`：`focusTextWithPointGuard` 在 `e.dev.Tap` 返回 `DispatchTerminated`（`dispatch.focus="dispatched"`）后，轮询最多 3 帧绑定失败返回 `409 text_target_uncertain`（`stage=focus`、`reason=focus_unconfirmed`、`outcome=uncertain`）；
   - 返回到 `act.go:362-375` 后不触发判稳交付，只经 `internal/engine/recovery.go:106-114` 生成 `recovery: observe(P, retired)`。
7. **协议与 MCP 层的 `WarningView` 与 `TextInputView` 现状**：
   - `internal/protocol/warnings.go:11-45`：`WarningView` 仅含 `Code` 与 `Refs`，上限 `2` 条，仅允许 `ambiguous_point`、`overlapped_point`、`overlapped_trajectory`；
   - `internal/engine/act_warnings.go:18-49`：`mergeWarnings` 硬编码上限 `2` 且仅拷贝 `Code`/`Refs`；
   - `internal/protocol/responses.go:1015-1067` 与 `decode_response.go:601-631`：`TextInputView` 包含 `SelectionRestore`；`internal/engine/text_stage.go:82-83,138-140,186-195,485-487` 维护 `dispatchMove`、`dispatchRestore`、`selectionPending`；
   - `internal/mcp/result_text.go:487-501,651-670` 与 `scripts/mcp-probe/result_v4.go:720-738,2162-2215` 按上述旧契约渲染与解析。

#### 通路 C：遗留非来源 `u2.jar` 回退路径（仅无 `TextSource` 时使用）

8. **`getTextOnDisplay` / `setTextOnDisplay` 位于固定制品 `u2.jar`**：
   - `internal/android/text.go:216-220,245-248` 仅在 `target.Source == ""` 时调用 `getTextOnDisplay` / `setTextOnDisplay`；`docs/architecture.md:65` 明确两条路径互斥且 `u2.jar` 按 SHA-256 固定。本提案不修改 `u2.jar`；在引擎层，该路径继续享受两档风险结算（`accepted=true` 读回不符/不可用时纯写入降级为 `executed + warning + 后观察`，自动提交走 `partial`）、双焦点写入放行与 `focus_unconfirmed` 交付新 `O`，只是不包含仅来源路径才提供的 `hintMatchesText` 与写后失焦宽松刷新。

### 1.3 为什么直觉会出错

1. **“继续在现有五阶段 + 三层取证上打补丁（给 `null`/失焦/双焦点逐个加特判）”**：现行三层取证（直接读回 + 反射事件监听 + 主动挪光标）本身是为“让纯写入和自动提交共享同一套 100% 原文审计”而存在的。继续打补丁会让 `ShizukuTextSources`、`ShizukuTextEvidence`、`text_source.go` 继续膨胀，且无法解决便签合法换行归一化（`E02`/`E03`）和未暴露 `getHintText()` 的国产 App 占位符问题。
2. **“把纯写入改成完全不读回（fire-and-forget）”**：会丢失对 `accepted=false` 静默拒绝的拦截，也会让 `auto_submit=true` 失去防误提交屏障，同时让 Agent 无法立刻获知截断、清空残留或格式改写（`warning` 信号）。保留轻量无副作用直接读回，既零光标副作用又保留全部诊断信息。
3. **“把 `ACTION_SET_TEXT` 失败或无 `Editable` 节点时静默降级为按键注入或剪贴板粘贴”**：按键注入不支持中文/Unicode/emoji、无法保证全文覆盖旧文本；剪贴板粘贴会污染用户剪贴板且依赖焦点与系统权限。这会直接破坏 `act.text` 的确定性契约（硬约束 8 事实分层）。
4. **“让坐标 `act.text` 点击假框换页后自动追写新页的输入框”**：跨 Activity/Window 换页后新页面已非原观察 `O` 所授权的目标（如翻译首页假框中心点甚至落在新框之外），自动跨页写入等同盲写陌生控件，违反目标归属底线。正确做法是不写入，把判稳后的新 `ready O` 交回 Agent 一步接续。
5. **“在设备侧（Java）直接把 `getText().equals(getHintText())` 改写为 `value=""`”**：Java 侧不知道调用方是否恰好想输入与占位符相同的非空文字（如在搜索框输入 `"搜索"`）。设备侧必须只上报客观布尔事实 `hintMatchesText`，策略判定权必须留在唯一权威 `internal/engine`（硬约束 1），且仅在 `expected == "" && accepted == true` 时采信。
6. **“把 `focus_unconfirmed` 也改成 `outcome=partial` 或给 `recovery=retry`”**：`partial` 严格表示“写入已确认执行、提交确定未执行”；`focus_unconfirmed` 仅派发了聚焦点击且未写入，不能污染 `partial` 语义。同时因聚焦点击已有物理副作用，绝不能给 `recovery=retry` 诱导调用方原样重发；交付新 `ready O` 后省略 `recovery`（与 `partial` 对齐）才诚实且零多余往返。

---

## 2. 目标与非目标

### 目标（均可判定）

1. **消除物理已成功却误拒的假失败**：
   - 清空回读 hint（且控件暴露 `getHintText()`）在 `accepted=true` 时直接按正常清空返回 `outcome=executed`（无多余 warning）+ 后观察；
   - 清空 `getText()==null`（Markor）与清空后自动失焦（豆包）在写后宽松刷新下直接读回 `""` 并返回 `outcome=executed`（无多余 warning）+ 后观察；
   - 混合页双焦点（知乎）在写入阶段不再一票否决，放行定向 `ACTION_SET_TEXT` 并附 `warning code=text_focus_conflict stage=focus reason=multiple_focused_editors`；
   - 富文本合法改写（便签 `E02`/`E03`）及未暴露 `getHintText()` 的清空残留，在纯写入（`auto_submit=false`）下返回 `outcome=executed` + 后观察 + `text_readback_mismatch`（带 `stage`/`reason`/`expected_len`/`actual_len`）。
2. **守住高风险自动提交与安全底线**：
   - 绝不向受保护字段（密码框）写入；`ref` 假框/非 `Editable` 保持静态零副作用拒绝（保留原 `O`）；
   - `auto_submit=true` 时，写后读回未吻合、读回不可用、或 `enter_key` 存在焦点冲突/失焦时，绝不派发提交，返回 `outcome=partial`（`409 text_submit_not_executed`）+ `text_input={write:executed,submit:not_executed}` + 新 `ready O`；
   - 写入与提交在同一次 `P` 内各自至多派发一次，永不静默重放；`accepted=false` 且读回未精确吻合时仍为 `outcome=uncertain`（无后观察）。
3. **移除反射监听与主动挪光标探测**：
   - 删除 `ShizukuTextListener.java`、`ShizukuTextEvidence.java`、`internal/engine/text_source.go`、`selectSourceText`/`closeSourceText` RPC 及协议/MCP/探针中的 `selection_restore*` 与 `dispatch.move`/`restore`。
4. **`focus_unconfirmed` 一步交回新页面**：
   - `dispatch.focus="dispatched"` 且 `dispatch.write="not_attempted"` 导致的 `409 text_target_uncertain`（`stage=focus`、`reason=focus_unconfirmed`、`outcome=uncertain`），在原会话有效且未超时时经 `Act` 档短暂判稳采集并发布新 `ready O`，首次响应附带 `observation` 且省略 `recovery`；失败、重放、`status(P)` 与 STOP 投影规则与 `partial` 完全对齐。
5. **扩展 `WarningView` 受控契约并全链路一致**：
   - HTTP API、`internal/client`、`internal/mcp`（文本/结构化/双输出三模式无损一致）与 `scripts/mcp-probe` 完整支持扩展 `WarningView`（上限 4 条，不含明文）。

### 非目标

- 不新增 `act.text` 请求参数（不引入模式开关或超时字段）。
- 不增加静默按键注入、剪贴板粘贴或 IME 注入降级。
- 不修改 `third_party/uiautomator/u2.jar` 及其固定补丁。
- 不改变 `tap`/`long_press`/`scroll`/`swipe`/`key`/`double_tap`/`pinch` 的既有语义与重验阶梯。
- 不把原始输入正文、读回正文、控件文本写入任何 warning、error details、日志或账本（硬约束 10）。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 什么都不做** | 保持现行五阶段 + 三层取证 | 0 开发成本；每次实机清空/双焦点/假框换页持续触发误拒与多余 `observe` | 跨 20 App 9/13 假失败持续存在；反射 hook 存在 Android 升级风险；主动挪光标仍有 UI 副作用 |
| **R2 局部打补丁** | 保留反射监听与挪光标探测，仅针对 `null`、失焦、双焦点、`getHintText()` 逐项加特判 | 需改 Java + Go，但仍维持 18 字段 RPC 与 64 序号事件状态机 | 无法解决富文本合法归一化（`E02`/`E03`）与无 `getHintText()` App；状态机更复杂，补丁间易互相冲突 |
| **R3 两档风险分层重构（选中）** | 拆分写前/写后刷新 + `hintMatchesText`/`focused` + 双焦点降级 warning + 纯写入/自动提交按风险分层结算 + 删除反射监听与挪光标探测 + `focus_unconfirmed` 交付新 `O` + 扩展 `WarningView` | 契约升级（`59→60`），需同步清理旧探测单测、升级探针与文档并做一轮完整发布 | 若某 App 对 `ACTION_SET_TEXT` 返回 `accepted=true` 却实际丢弃字符且不报错，纯写入会返回 `executed + text_readback_mismatch` warning + 后观察（依赖 Agent 查看后观察与 warning，而非直接判 `uncertain`；该行为符合第一性原理，因为 Agent 立刻可见后观察） |
| **R4 静默降级按键/剪贴板** | 无 `Editable` 节点或写入失败时自动改用 `input text` / 剪贴板粘贴 | 需跨通道编排与剪贴板恢复 | 不支持中文/emoji、破坏全文覆盖语义、污染用户剪贴板、产生多原语未知副作用，违反硬约束 8 |

**选择理由**：选 **R3**。它是唯一同时满足“消除 9/13 假失败 + 消除假框换页多余 `observe` + 大幅降低底座复杂度与光标副作用 + 严守四条工程底线”的路线。R4 违反核心语义与隐私边界，永久排除；R2 治标不治本且继续放大维护债务。

---

## 4. 判据

### 4.1 底层边界与 `ref` / 坐标分工

1. **`ref` 静态准入（零设备 I/O，保持现行规则不变）**：
   - 直接合法输入框：`role=input`、`actions` 含 `text`、未禁用、`protected=false`、正面积几何；`protected != false` 直接报 `422 text_target_uncertain(stage=target, reason=target_protected)`，无候选，原 `O` 保持有效。
   - 非 `RoleInput` 保持既有三步硬停定向绑定（包装壳向下 → 占位子向上 → 外部共位吸附）；未命中报 `422 text_target_uncertain(stage=target, reason=target_not_editable)`（有合法输入框候选时附 `candidates`），原 `O` 保持有效。
   - `auto_submit=true` 且 `submit_ref="n..."` 继续在认领前经 `planTextSubmitRef` 预规划（豁免写前 `enabled=false`）。
2. **坐标 `{x, y}` 路径**：
   - 静态阶段校验屏内边界与窗口门禁，认领重验通过后安全点击 1 次，仅在同页同任务同窗内唯一绑定合法聚焦 `EditText` 后合流进入写入。
   - 未绑定成功（换页、弹窗、或 Chrome WebView 无 `Editable` 节点）绝不跨页盲写，进入 §4.5 的 `focus_unconfirmed` 短暂判稳交付分支。

### 4.2 双焦点放宽、`text_focus_conflict` 与 `enter_key` 提交复核

1. **写入前放宽**：
   - 只要目标可编辑节点自身满足 `Visible && Editable && Enabled && !Password && Focused`（同显示、同任务、来源或锚点唯一），**不再因同屏其他区域另有 `Editable && Focused` 节点而拒绝重验或聚焦绑定**。
   - 移除 `revalidateActTarget`（`act.go:968`）、`focusTextPoint`（`act.go:2451`）、`focusTextWithPointGuard`（`act.go:2538,2544`）、`bindFocusedText`（`act.go:2773`）、`bindFocusedTextAtPoint`（`act.go:2879,2885`）与 `bindFocusedTextByParentAnchor`（`text_focus_binding.go:209-214`）中的双焦点阻断；
   - 收窄 `focusTextWithPointGuard` 坐标路径早停条件（`act.go:2516-2533`）：仅当**覆盖点击点 `(tapX, tapY)` 的可编辑节点已持焦**（`n.Bounds.Contains(tapX, tapY)`）却仍绑定失败（`!ok`）时才早停，避免屏幕他处残留的 `focused=true` 编辑器打断 `[60ms, 120ms]` 聚焦轮询。
2. **`text_focus_conflict` 判定与 `refs` 映射**：
   - 聚焦绑定成功后（含免点击快路径与点击后绑定路径），在当前绑定的 live 帧 `bound.capture` 上检查 `conflictingFocusedNodes(bound.capture, bound.raw)`（所有满足 `n != bound.raw && n.DisplayID == bound.raw.DisplayID && n.Editable && n.HasFocused && n.Focused` 的节点）。
   - 若数量 ≥ 1：标记 `bound.focusConflict = true`，并在运行中操作上记录运行期 warning：
     - `code = "text_focus_conflict"`、`stage = "focus"`、`reason = "multiple_focused_editors"`；
     - `refs`（可选，最多 3 个）：逐个将冲突 live 节点保守映射回**请求观察 `obs`** 的公开节点编号（优先按非空唯一 `TextSource` 匹配 `obs.Projection.Capture`，次选同 `rawIdentity` 且同 `Bounds` 唯一匹配，再查其公开 `Ref`）；无法唯一映射回原 `obs` 时省略 `refs`，绝不填入新帧编号。
3. **`enter_key` 提交前焦点复核（`auto_submit=true` 且非节点 `submit_ref`）**：
   - 进入 `enter_key` 提交前，除既有前台任务核对与写后文本吻合复核外，增加两项硬门禁并严格隔离来源路径与遗留路径：
     - **目标仍持焦且来源路径不滑入遗留重绑**：来源路径（`bound.raw.TextSource != ""`）要求最新 `getSourceText` 返回 `readErr == nil && CandidateCount == 1 && focused == true && readbackMatches(text, read.Value, read.HintMatchesText, writeAccepted)`；任一不满足（包括 `CandidateCount == 0`）一律直接走 `outcome=partial`（`409 text_submit_not_executed`、`stage=submit`、`reason=submit_target_unconfirmed`），**绝不滑入**遗留无来源路径的 `rebindPostWriteTextTarget`。仅遗留无来源路径（`bound.raw.TextSource == ""`，其 `getTextOnDisplay` 内部已要求 `isFocused()`）在 `CandidateCount == 0` 时保留原有一次写后重绑。
     - **无焦点冲突**：若 `bound.focusConflict == true`（聚焦帧已发现多焦点编辑器），派发 `ENTER` 前必须先采集一帧新树做复核：若新帧前台/显示不可信、目标不再唯一聚焦、或 `conflictingTextFocus(fresh, target)` 仍为 `true`，绝不发 `ENTER`，复用该新帧交付走 `outcome=partial`（`409 text_submit_not_executed`、`stage=submit`、`reason=submit_context_unconfirmed`）；仅当新帧证明冲突已消退且目标唯一聚焦并文本吻合时，才允许发唯一一次 `ENTER`。若聚焦帧原本 `!bound.focusConflict`，保持零额外整树采集开销（仅 `Foreground` + `GetTextOnDisplay`）。
   - `submit_ref="n..."` 提交点击定向按钮，不受输入焦点冲突影响，继续走既有的写后按钮启用与安全落点重验。

### 4.3 写前 / 写后节点校验拆分与空态采样语义

在 `ShizukuTextSources.java` 中将原本共用的 `refresh(...)` 明确拆分为两档，策略判定权留给 Go 引擎：

| 校验项 | `refreshBeforeWrite`（写前严格） | `refreshAfterWrite`（写后宽松，用于 `setSourceText` 写后采样与 `getSourceText`） | 理由 |
| --- | :---: | :---: | --- |
| `node.refresh()` 成功 | 必检 | 必检 | 节点仍存活可刷新 |
| `!node.isPassword()` | 必检 | 必检 | 绝不写/读密码框（安全底线） |
| `node.getWindowId() == r.window` | 必检 | 必检 | 禁止跨窗 |
| `r.pkg.equals(string(node.getPackageName()))` | 必检 | 必检 | 禁止跨应用 |
| `display` 代次一致 + `connectionId` 一致 + `entry` 有效且 `!ambiguous` + `entry.node.equals(node)` | 必检 | 必检 | 证明仍是同一 Android 来源对象 |
| `node.isFocused()` | 必检 | **不检**（改为客观字段 `focused` 上报） | 解决清空后自动失焦（`E13` 豆包）；`enter_key` 提交复核通过 `focused` 字段把关 |
| `node.isEditable()` / `node.isEnabled()` / `node.isVisibleToUser()` | 必检 | **不检** | 防止写后瞬态禁用/收起/重绘销毁有效读回 |
| `r.clazz.equals(string(node.getClassName()))` | 必检 | **不检** | 同源 `entry.node.equals(node)` 已定身份 |
| `window.getId()/getDisplayId()` 与屏幕交集 | 必检 | **不检** | 写后软键盘动画/布局收起不应阻断读回 |
| `r.resource` / `r.description` 精确相等 | **不检**（已由 `entry.node.equals(node)` 与包/类/窗/代次唯一锁定） | **不检** | 防止 Markor 式 `resource-id` / `description` 瞬态变化误杀同源写前/写后刷新 |

**设备侧采样规范（`ShizukuTextSources.sample`）**：
- `CharSequence rawText = node.getText();`
- `CharSequence rawHint = node.getHintText();`
- `value`：`node.isShowingHintText() || rawText == null ? "" : rawText.toString()`（将 `null` 归入空串，消除 `E11` `readback_unavailable`）；
- `hintMatchesText`：`rawHint != null && rawHint.length() > 0 && rawText != null && rawHint.toString().equals(rawText.toString())`（纯客观布尔事实，不依赖 `isShowingHintText()` 分支，亦不替引擎做清空策略判断）；
- `focused`：`node.isFocused()`（纯客观布尔事实）。

**Go 引擎侧读回吻合判据 `readbackMatches(expected string, value *string, hintMatches bool, writeAccepted bool) bool`**：
- `value == nil` → `false`；
- `*value == expected` → `true`（精确字符相等，保留空白、大小写、标点与非 BMP 字符）；
- `writeAccepted && expected == "" && hintMatches` → `true`（**仅在清空请求且写入 RPC 返回 `accepted=true` 时**采信 `hintMatchesText`；注意后续 `getSourceText` 轮询与提交前读回的响应本身固定 `accepted=false`，因此必须透传保存下来的写入态 `writeAccepted`，而非读取响应的 `read.Accepted`。非空请求永不采信，防止用户恰好输入与 hint 相同文本时误判；`writeAccepted == false` 不采信，防止清空被拒却因原框正显示 hint 误判成功）；
- 其余 → `false`。

### 4.4 写后读回分类与两档风险结算矩阵

写入 RPC 返回 `Receipt == DispatchTerminated`、`CandidateCount == 1`、`Issued == true` 后，先直接检查本次响应的读回；未立即吻合时进行有限只读短轮询（`textVerifyDelays = [40ms, 80ms, 150ms]`，总预算 `textVerifyMaxElapsed = 1000ms`；来源路径遇到 `CandidateCount == 0` 立即早停记 `node_stale`，遗留无来源路径保留 1 次纯只读 `verifyViaPostWriteRebind`）。每次读回返回 `readErr == nil` 时**先评估 `readbackMatches` 再判验证预算 `deadline`**，避免踩线成功的读回被误判超时。

#### 读回不符原因分类（`expected != actual`，均为 `utf8.RuneCountInString` 计码点长度）

按严格优先级分类（不含任何明文）：
1. `expected == ""`（请求清空但回读非空）→ `reason = "cleared_non_empty"`；
2. `strings.Join(strings.Fields(expected), " ") == strings.Join(strings.Fields(actual), " ")` → `reason = "whitespace_normalized"`；
3. `utf8.RuneCountInString(expected) != utf8.RuneCountInString(actual)` → `reason = "length_changed"`；
4. 其余（同码点长度但内容不同）→ `reason = "content_changed"`。

`expected_len = utf8.RuneCountInString(expected)`，`actual_len = utf8.RuneCountInString(actual)`。

#### 读回不可用原因分类（无可用非 `nil` `value`）

1. `CandidateCount == 0`（含来源节点写后失效）→ `reason = "node_stale"`；
2. 读回上下文超时或验证总预算耗尽（且原 `work.Ctx` 未被撤权）→ `reason = "readback_timeout"`；
3. 其他读回 RPC 错误、`CandidateCount > 1` 或 `CandidateCount == 1 && value == nil` → `reason = "readback_failed"`。

**先获非 `nil` 不符值、后续轮询遇到不可用时的确定性优先级**：若任意后续轮询遇到 `node_stale`（来源节点已失效销毁），以 `text_readback_unavailable(node_stale)` 为准；否则若本次写入或轮询中已观测到至少一次非 `nil` 读回值（`lastValue != nil`），以最近一次非 `nil` 读回值归类为 `text_readback_mismatch`（优先保留具体不符原因与码点长度，不因最后一次轮询超时丢失已观测到的不符事实）；否则归类为 `text_readback_unavailable(lastUnavailableReason)`。

#### 两档风险结算总表

| 写入回执与读回状态 | 纯写入（`auto_submit=false`） | 自动提交（`auto_submit=true`） |
| --- | --- | --- |
| 传输未知 / 回执畸形 / `CandidateCount==1 && !Issued` | `outcome=uncertain`，`409 text_result_uncertain`（`stage=write`、`reason=receipt_unknown\|rpc_result_invalid`），无后观察 | 同左，附 `text_input:{write:uncertain,submit:not_executed}` |
| `CandidateCount != 1 && !Issued` | `dispatch.write=not_dispatched`，`409 text_target_uncertain`（`stage=write`、`reason=no_unique_target`），`outcome=not_executed`（免点击）或 `uncertain`（点击过焦点），无后观察 | 同左，附 `text_input:{write:not_executed,submit:not_executed}` |
| `Issued=true && Accepted=true` 且 `readbackMatches == true` | **`outcome=executed`** + 后观察（无读回 warning） | 进入提交前复核 → 通过则至多派发 1 次提交 → **`outcome=executed`** + 后观察；复核失败/提交未派发 → **`outcome=partial`** + 新 `ready O` |
| `Issued=true && Accepted=true` 且读回有值但 `readbackMatches == false` | **`outcome=executed`** + 后观察 + `warning(text_readback_mismatch, stage=verify, reason=..., expected_len, actual_len)` | 绝不提交；**`outcome=partial`**（`409 text_submit_not_executed`、`stage=verify`、`reason=readback_mismatch`）+ `text_input:{write:executed,submit:not_executed}` + 新 `ready O` + `warning(text_readback_mismatch, ...)` |
| `Issued=true && Accepted=true` 且读回不可用 | **`outcome=executed`** + 后观察 + `warning(text_readback_unavailable, stage=verify, reason=node_stale\|readback_timeout\|readback_failed)` | 绝不提交；**`outcome=partial`**（`409 text_submit_not_executed`、`stage=verify`、`reason=readback_unavailable`）+ `text_input:{write:executed,submit:not_executed}` + 新 `ready O` + `warning(text_readback_unavailable, ...)` |
| `Issued=true && Accepted=false` 且轮询精确匹配 `*value == expected` | **`outcome=executed`** + 后观察（无读回 warning） | 进入提交前复核（同上） |
| `Issued=true && Accepted=false` 且轮询未匹配 | **`outcome=uncertain`**（`409 text_result_uncertain`、`stage=verify`、`reason=readback_mismatch\|readback_unavailable`），无后观察，不附读回 warning | 同左，附 `text_input:{write:uncertain,submit:not_executed}`，绝不提交 |

### 4.5 `focus_unconfirmed` 短暂判稳交付新 `ready O` 与 `recovery` 投影

触发条件（全部成立才进入本交付分支）：
1. `operation.type == "text"`（`ref` 或坐标路径均可）；
2. 聚焦点击已获得终止回执（`receipt == device.DispatchTerminated && tapErr == nil`，即 `dispatch.focus == "dispatched"`，无未知在途 UI 原语）；
3. 绑定失败导致写入从未尝试（`dispatch.write == "not_attempted"`、`dispatch.submit == "not_attempted"`），错误为 `409 text_target_uncertain`、`stage="focus"`、`reason="focus_unconfirmed"`、`outcome="uncertain"`；
4. 聚焦点击回执未知或报错导致的 `504 action_result_uncertain`（`dispatch.focus == "unknown"`）**不进入**本分支，保持原有 `uncertain` 无观察交付与 `observe(P, retired)`。

交付与投影规则（与 `partial` 完全对齐）：
1. **判稳采集**：入口先调用 `e.clearDispatchUnknown(work)`（不走 `Act` 通用 `OutcomeUncertain` 的 `markDispatchUnknown` 分支，因为聚焦点击已获 `DispatchTerminated` 且写入未尝试）；在原会话有效、未 STOP 且未超工作期限时，将 `work.SettleAnchor` 锚定在聚焦点击返回时刻 `focusTapEndedAt`，读取 `policy := e.actSettlePolicy(settleActionAct)`（生产默认即 `DefaultSettlePolicies().Act`：`InitialDelay=200ms`、`MinDwell=260ms`、`MaxBudget=2200ms`、`MinSamples=2`、`MaxSamples=4`，同时遵守配置与单测覆盖），执行一次标准 `captureAndPublishWithSettle(..., req.Image, "act", nil, &policy)`；若命中工作预算，在既有工作期限内自动截断。
2. **首次响应交付成功**：`public` 为有效未失败且仍为当前 `ready`、未过期的会话观察 → 附带 `observation`（`ready`）、标记 `op.Delivered = true`，且在无实时阻塞（Priority 1–6）时**省略 `recovery`**（绝不输出 `retry`）。
3. **交付失败（采帧失败 / 门禁拒绝 / 工作预算耗尽）**：显式执行 `if postErr != nil || !deliveredReadyObservation(public) { public = nil }` 丢弃 `captureAndPublishWithSettle` 在 `wantImage == true` 等场景下可能返回的 `failed` 占位观察，**不附带 `observation`**，保留 `409 text_target_uncertain`（`stage=focus`、`reason=focus_unconfirmed`、`outcome=uncertain`）与标准 `recovery: observe(P, retired)`（受实时阻塞覆盖）。
4. **重复 `P` 或 `status(P)` 复查**：不附带 `observation`，经 `applyLiveTextRecoveryLocked` 投影标准 `recovery: observe(P, retired)`（受实时阻塞覆盖）。
5. **期间发生 STOP / 撤权**：不附带 `observation`，提交闸门拒绝发布迟到帧，按终止错误优先返回 `409 control_revoked`（`stage=focus`、`reason=authorization_revoked`、`outcome=uncertain`）与 `recovery(end/status, P, revoked)`。
6. **不污染 `act_watch`**：`focus_unconfirmed` 属于 `outcome=uncertain`，不触发 `act_watch` 连拍。

### 4.6 `WarningView` 扩展校验与 `TextInputView` / `dispatch` 瘦身

1. **`WarningView` 封闭校验（`internal/protocol/warnings.go`）**：
   - 数组长度：`1 <= len(v) <= 4`（`MaxWarnings = 4`），`code` 不可重复；
   - JSON 严格接入：拒绝未知字段、重复键、大小写变体、显式 `null`、空字符串与空切片 `refs: []`；
   - 按 `code` 实施跨字段封闭约束：

| `code` | `stage` | `reason` | `expected_len` / `actual_len` | `refs` |
| --- | --- | --- | --- | --- |
| `ambiguous_point` / `overlapped_point` / `overlapped_trajectory` | 必须省略 | 必须省略 | 必须省略 | 可选，1–3 个去重 `^n[1-9][0-9]*$` |
| `text_focus_conflict` | 必填 `"focus"` | 必填 `"multiple_focused_editors"` | 必须省略 | 可选，1–3 个去重原 `O` 编号 |
| `text_readback_mismatch` | 必填 `"verify"` | 必填：`whitespace_normalized` / `cleared_non_empty` / `length_changed` / `content_changed` | 可选，**成对出现或同时省略**，均为非负整数（引擎侧始终成对输出） | 必须省略 |
| `text_readback_unavailable` | 必填 `"verify"` | 必填：`node_stale` / `readback_timeout` / `readback_failed` | 必须省略 | 必须省略 |

2. **MCP v4 无损文本行格式（`internal/mcp/result_text.go` 与 `scripts/mcp-probe/result_v4.go`）**：
   - 保持现有空格分隔 `key=value` 与无括号逗号分隔 `refs=n1,n2` 风格（与既有 `docs/mcp.md:107` 兼容）：
     ```text
     warning code=<code> [stage=<stage>] [reason=<reason>] [expected_len=<n> actual_len=<m>] [refs=n1,n2]
     ```
   - 固定键序：`code` → `stage` → `reason` → `expected_len` → `actual_len` → `refs`；任何非法或未知结构整字段退回 `json v1 path="/warnings" value=...`，不半渲染。
   - 示例：
     ```text
     warning code=text_focus_conflict stage=focus reason=multiple_focused_editors refs=n3708
     warning code=text_readback_mismatch stage=verify reason=whitespace_normalized expected_len=12 actual_len=12
     warning code=text_readback_mismatch stage=verify reason=cleared_non_empty expected_len=0 actual_len=1
     warning code=text_readback_mismatch stage=verify reason=length_changed expected_len=60 actual_len=50
     warning code=text_readback_unavailable stage=verify reason=node_stale
     ```
3. **`TextInputView` 与 `error.details.dispatch` 瘦身**：
   - `TextInputView` 仅保留 `write` 与 `submit` 两个必填字段，彻底删除 `selection_restore`；`auto_submit=false`（或省略）的纯写入请求永远省略 `text_input`；
   - `error.details.dispatch` 固定仅含 `focus`、`write`、`submit` 三键，删除 `move`、`restore`；
   - 移除 `reason=selection_restore_unconfirmed`。

---

## 5. 算法

### 5.1 全景伪代码

```text
Act(ctx, agent, P, req{type="text"}):
  [1. 静态准入 (纯内存，零设备 I/O)]
    ref  → 校验合法 EditText / 三步定向绑定 / protected=false / 安全点；拒绝保留原 O
    点   → 校验屏内与窗口门禁
    若 auto_submit && submit_ref=n... → planTextSubmitRef (允许写前 disabled)

  [2. 取得工作位 + O 单向 ready→claimed + 认领后重验]
    revalidateActTarget:
      sourceEditor 存在性核对（不再因 conflictingTextFocus 拒绝）
      通过则进入 dispatchText；失败走既有 409 target_changed 零派发交付

  [3. 聚焦与绑定 (dispatchText)]
    if UseRef && fresh 中目标已聚焦且安全 && bindFocusedText 成功:
      跳过点击 (dispatch.focus = not_attempted)
    else:
      tapEndedAt, bound, err := focusTextWithPointGuard(...)
      if err != nil:
        if err 为 409 text_target_uncertain(stage=focus, reason=focus_unconfirmed)
           && dispatch.focus == "dispatched" && dispatch.write == "not_attempted":
          return finishTextFocusUnconfirmed(work, op, session, tapEndedAt, err, req.Image)
        return err.Outcome, err  # 503 focus_not_sent / 504 action_result_uncertain / 409 control_revoked

    # 记录双焦点运行期告警（不阻断写入）
    if conflictRefs, hasConflict := detectTextFocusConflict(obs, bound.capture, bound.raw); hasConflict:
      bound.focusConflict = true
      recordOperationWarning(work, op, WarningView{
        Code: "text_focus_conflict", Stage: "focus",
        Reason: "multiple_focused_editors", Refs: conflictRefs,
      })

  [4. 单次全文覆盖写入 (至多派发一次，永不重放)]
    setTextStage(write) → beginUIDispatchStage("text", "write")
    res, err := dev.SetTextOnDisplay(work.Ctx, textTargetOf(bound.raw, session.Display), text)
    recordUIReceipt(work, res.Receipt)
    if res.Receipt == DispatchNotDispatched → return failureOutcome, 503 dispatch_not_sent
    if res.Receipt != DispatchTerminated || err != nil → return uncertain, 409 receipt_unknown|rpc_result_invalid
    if res.CandidateCount != 1:
      if res.Issued || res.Accepted || res.Value != nil → return uncertain, 409 rpc_result_invalid
      setTextWriteNotDispatched() → return failureOutcome, 409 no_unique_target
    if !res.Issued → return uncertain, 409 rpc_result_invalid
    noteTextWriteDispatched()  # currentStage = verify

  [5. 轻量直接读回 (无反射监听、无挪光标)]
    verifyRes := verifyTextWriteReadback(work, op, session, obs, &bound, text, res)
    # 立即检查 res.Accepted && readbackMatches(text, res.Value, res.HintMatchesText, true)
    # 否则按 [40ms, 80ms, 150ms] (上限 1000ms) 短轮询 GetTextOnDisplay
    # (来源路径 CandidateCount==0 早停记 node_stale；无来源路径保留 1 次只读 post-write rebind)
    if verifyRes.stopped → return uncertain, 409 control_revoked

  [6. 按风险分级结算]
    if verifyRes.matched:
      commitTextWrite(work, op, advanceToSubmit=autoSubmit)
      if !autoSubmit → return OutcomeExecuted  # 走常规 ActTextWrite 后观察
      return dispatchSubmit(...)               # enter_key(查焦+冲突复核) 或 submit_ref
    if res.Accepted:
      recordOperationWarning(work, op, verifyRes.warning) # text_readback_mismatch|unavailable
      commitTextWrite(work, op, advanceToSubmit=false)
      if !autoSubmit:
        return OutcomeExecuted  # 走常规 ActTextWrite 后观察 + 附带 warning
      else:
        return finishPartialText(work, op, session, nil,
          409 text_submit_not_executed(stage=verify, reason=verifyRes.errReason), req.Image)
    else: # !res.Accepted && !verifyRes.matched
      return OutcomeUncertain, 409 text_result_uncertain(stage=verify, reason=verifyRes.errReason)
```

### 5.2 关键时序示意

#### 场景 A：假框跨页换窗（坐标 `act.text` 命中 `focus_unconfirmed`）

```text
t=0ms      focus tap(x, y) 派发并返回 DispatchTerminated (focusTapEndedAt = t0)
t=0..180ms afterTap 轮询检测 WindowID/Activity 变化或无匹配焦点框 → 早停，判定 focus_unconfirmed
           (dispatch: focus=dispatched, write=not_attempted, submit=not_attempted)
t=180ms    finishTextFocusUnconfirmed:
             SettleAnchor = t0; 启动 Act 档判稳 (InitialDelay=200ms 从 t0 扣除, MinDwell=260ms, MaxBudget=2200ms)
t≈500ms    换页动画落定，采集并发布新 ready O' (含真实 EditText focused=true)
           同锁复核权限 & finishOperationLocked(OutcomeUncertain, "focus_unconfirmed", 409 text_target_uncertain)
           返回: outcome=uncertain, error=text_target_uncertain(focus_unconfirmed), observation=O'(ready), recovery=省略
```

#### 场景 B：纯写入遇富文本归一化（`E02`/`E03`）或清空后失焦（`E13`）

```text
豆包清空 (E13):
  setSourceText("") → refreshBeforeWrite(严格) → performAction(SET_TEXT,"")=true
  → refreshAfterWrite(宽松，不检 isFocused) → sample: value="", focused=false
  → Go 侧 readbackMatches("", "", false, true) == true → 立即确认 (0 次额外轮询)
  → OutcomeExecuted + ActTextWrite 后观察 (无 warning)

便签多行写入 (E02, auto_submit=false):
  setSourceText("a\nb") → accepted=true, value="a b"
  → 短轮询 [40ms,80ms,150ms] 仍为 "a b"
  → 分类: whitespace_normalized (expected_len=3, actual_len=3)
  → recordOperationWarning + commitTextWrite → OutcomeExecuted + ActTextWrite 后观察 + warning
```

### 5.3 异常与边界确定性行为（永远返回什么）

- **STOP / 撤权随时优先**：无论发生在聚焦轮询、写后短轮询、还是 `focus_unconfirmed`/`partial` 交付采帧期间，均立刻终止并拒绝发布迟到观察；最终必返回 `409 control_revoked`（`reason=authorization_revoked`）+ `recovery(end/status, P, revoked)`，且不覆写已冻结状态（硬约束 2、4）。
- **工作期限耗尽（原会话仍有效）**：
  - 发生在写后轮询（`verifyTextWriteReadback`）或 `commitTextWrite` 时：当 `!textSubmitWorkUsable(work)`，统一经 `textDeliveryAuthorityLocked` 区分 `revoked`（返回 `409 control_revoked`、`reason=authorization_revoked`）与活会话 `deadline`（返回 `409 text_result_uncertain`、`stage=verify`、`reason=deadline_exceeded`，绝不将普通工作超时误报为 `control_revoked`）。
  - 发生在 `focus_unconfirmed` 交付采集期间：`finishTextFocusUnconfirmedTerminal` 与后台超时冻结路径 `freezeTextLocked`（`internal/engine/retirement.go`）采用**同一口径**——当 `sessionValid && deadline && stage.currentStage == textStageFocus && stage.failureReason == textReasonFocusUnconfirmed` 时，均丢弃交付并定格为 `409 text_target_uncertain`（`stage=focus`、`reason=focus_unconfirmed`、`outcome=uncertain`）+ `recovery: observe(P, retired)`，消除与后台冻结时钟之间的结果竞态。
  - 发生在 `partial` 交付期间：`finishPartialTerminal` 与 `freezeTextLocked` 保持既有 `409 text_submit_not_executed`（`reason=deadline_exceeded`、无 `observation`、`recovery: observe(P, retired)`），且**保留 `stage.currentStage`**（仅当 `stage.currentStage == ""` 时回落 `submit`），确保读回失败直转 `partial`（`advanceToSubmit=false`，`stage=verify`）与提交期 `partial`（`stage=submit`）在正常、超时与撤权下阶段一致。
- **永远不做的事**：永远不在 `outcome=not_executed` 结果上输出 `warnings`；永远不在 `focus_unconfirmed` 或 `partial` 首次响应输出 `recovery=retry`；永远不在 `status(P)` 或重复 `P` 上附带 `observation`；永远不把输入/回读正文写入任何字段或日志。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuTextListener.java` | **删除**（移除反射 hook `UiAutomation` 监听）。 |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuTextEvidence.java` | **删除**（移除 64 序号事件与选区状态机）。 |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuSourceRequest.java` | 仅保留 `getSourceText`（10 参）与 `setSourceText`（11 参）；删除 `selectSourceText`、`closeSourceText`、`watch`、`position`、`move`；`defaults()` 精简为 8 字段（`source`、`window`、`candidateCount`、`issued`、`accepted`、`value`、`hintMatchesText`、`focused`）。 |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuSourceReader.java` | 请求参数数组上限由 `13` 调整为 `11`（移除 `selectSourceText` 布尔/位置参数）。 |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuTextSources.java` | 删除 `Watch`、`current`、`pending`、`WATCH_MS`、`receive`、`gap`、`close`、`collapsed`、`selectable`、`composing`；拆分 `refreshBeforeWrite`（不检 `resource`/`description`）与 `refreshAfterWrite`（仅检 `refresh`、`!password`、`windowId`、`package`、显示/连接代次（判 `display != null`）、`entry.node.equals`）；更新 `sample()` 规范 `null→""` 并上报 `hintMatchesText` 与 `focused`；并发失效分支同时检查 `entry.ambiguous` 并同步重置 `value=null`、`hintMatchesText=false`、`focused=false`。 |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java` | `sourceRequest()` 移除 `closeSourceText` 分支，直接执行 `sources.execute(...)`。 |
| `android-control/app/src/test/java/com/mobileuse/vnext/shizuku/` 与 `android-control/test.ps1` | 删除 `ShizukuTextEvidenceTest.java`；更新 `ShizukuSourceRequestTest.java` 与 `test.ps1` 编译/运行清单，新增 8 字段响应与参数严格校验用例。 |
| `android-control/test-target/app/src/main/` | 仅用于隔离实机验证的探针 App（`com.mobileuse.probe`，`./scripts/build-probe.ps1 -Isolated` 独立构建，不装入控制 APK、不写入两份发布清单）：新增 `java/com/mobileuse/probe/TextRedesignActivity.java`、`TextRedesignTargetActivity.java`、`res/values/text_redesign_ids.xml` 并在 `AndroidManifest.xml` 注册，内建 `android.permission.DUMP` 受限广播读数与 §8.2.2 全部 11 组可控场景夹具（不触碰手机内任何现有第三方或系统 App）。 |
| `android-control/test-target/text_redesign_cases.py` | 新增实机矩阵驱动脚本：封闭场景列表、虚拟屏会话启停、按 `observe`/`inspect` 动态定位目标（不硬编码 `n...`）、单次 `act(text)` 协议断言（含重放/`status(P)` 与 HTTP MCP 三模式子例）以及探针内存物理事实独立交叉断言；输出仅含脱敏数值、布尔与枚举事实。 |
| `internal/device/types.go` | 删除 `TextEvidence` 结构体、`TextTarget.Watch` 与 `TextResult.Evidence`；`TextResult` 新增 `HintMatchesText bool` 与 `Focused bool`。 |
| `internal/android/source_text.go`、`internal/android/text.go` | 删除 `selectSourceText`、`closeSourceText`、`watchPattern`、`SelectSourceText`、`CloseSourceText`、`decodeTextEvidence`；`textArguments` 去掉 `Watch`；`validateTextTarget`（`text.go:183-190`）移除 `target.Watch`/`watchPattern` 校验；`decodeTextResult` 严格校验 8 字段、解码 `hintMatchesText`/`focused` 并拒绝 `(value == nil \|\| candidateCount != 1) && (hintMatchesText \|\| focused)` 的矛盾响应；同步更新 `source_text_test.go`、`shizuku_test.go`、`text_rpc_contract_test.go`。 |
| `internal/protocol/warnings.go` | 扩展 `WarningView`（`Stage`、`Reason`、`ExpectedLen`、`ActualLen`）；`MaxWarnings = 4`；更新 `ValidWarnings`、`MarshalJSONTo`、`UnmarshalJSONFrom` 实现严格跨字段校验。 |
| `internal/protocol/responses.go`、`internal/protocol/decode_response.go`、`internal/protocol/errors.go` | `TextInputView` 删除 `SelectionRestore` 及相关校验/序列化分支；更新 `errors.go` 注释移除 `move`/`restore` 与 `selection_restore` 说明；同步更新 `warnings_test.go`、`action_contract_test.go`。 |
| `internal/engine/text_source.go` | **删除**（移除 `sourceProof`、`verifySource`、`checkSourceSubmit`、`probeSource`、`selectOnce`、`newTextWatch`、`closeTextWatch`）。 |
| `internal/engine/text_stage.go` | 删除 `dispatchMove`、`dispatchRestore`、`selectionPending` 及 `"move"`/`"restore"` 分支；`publishTextInputLocked` 简化为仅 `autoSubmit` 时发布 `TextInputView{Write, Submit}`；`commitTextWrite` 增加 `advanceToSubmit bool` 参数区分进入提交阶段与读回失败直接 `partial`。 |
| `internal/engine/act_warnings.go` | `mergeWarnings` 上限改为 `4` 并完整保留扩展字段；`cloneWarnings` 深拷贝 `*int` 指针；新增 `recordOperationWarning(work, op, w)` 在短锁内带权限校验写入 `op.Warnings`。 |
| `internal/engine/ui_execution.go` | `clearTextPrimitive` 删除 `"move"`/`"restore"` 分支。 |
| `internal/engine/text_focus_binding.go` | 保留 `conflictingTextFocus` 供 `enter_key` 复核；新增 `conflictingFocusedNodes` 与 `detectTextFocusConflict(obs, capture, target)`（映射原 `O` refs）；`bindFocusedTextByParentAnchor` 移除双焦点一票否决。 |
| `internal/engine/act.go` | ① 移除 6 处双焦点阻断并收窄坐标路径早停（`act.go:2516-2533` 仅覆盖点击点自身已持焦且 `!ok` 才早停）；② `dispatchText` 聚焦成功后调用 `detectTextFocusConflict` 并记 `text_focus_conflict` warning；③ 删除 `target.Watch` / `bound.proof` / `closeTextWatch`；④ 按两档风险结算矩阵处理 `verifyTextWriteReadback` 结果（纯写入降级 `executed + warning`，自动提交转 `partial + warning`）；⑤ `focusTextWithPointGuard` 返回 `focusTapEndedAt`，`Act` 在 `focus_unconfirmed`（`dispatch.focus=dispatched`）分支调用 `finishTextFocusUnconfirmed`（不走通用 `markDispatchUnknown`）。 |
| `internal/engine/text_submit.go` | 重写 `verifyTextWriteReadback` 为轻量直接读回 + 短轮询 + `readbackMatches(..., writeAccepted)` + `classifyReadbackMismatch` / `classifyReadbackUnavailable`（`readErr==nil` 先判匹配再判 `deadline`；`!textSubmitWorkUsable` 经 `textDeliveryAuthorityLocked` 区分 `revoked` 与 `deadline`）；`dispatchTextEnterSubmit` 删除 `bound.proof` 分支，来源路径（`bound.raw.TextSource != ""`）任何读回失败/失焦/`CandidateCount != 1` 均直接走 `OutcomePartial` 不滑入遗留 `rebindPostWriteTextTarget`，并增加 `bound.focusConflict` 时的单帧焦点冲突复核；`dispatchTextSubmitTap` 删除 `bound.proof` 分支，直接通过 `GetTextOnDisplay` + `readbackMatches(..., writeAccepted)` 复核。 |
| `internal/engine/text_partial.go` | 复用/提炼权限判定 `textDeliveryAuthorityLocked`；`finishPartialTerminal` 对 `partial` 保留 `stage.currentStage`（非空不覆写为 `submit`）；新增 `finishTextFocusUnconfirmed` 与 `finishTextFocusUnconfirmedTerminal`（先 `clearDispatchUnknown`，读 `e.actSettlePolicy(settleActionAct)` 判稳采集，交付失败显式 `public = nil` 丢弃任何 `failed` 占位观察，STOP 优先）。 |
| `internal/engine/retirement.go` | `freezeTextLocked`（`retirement.go:308-324`）删除 `stage.selectionPending` 分支；补入 `sessionValid && deadline && stage.currentStage == textStageFocus && stage.failureReason == textReasonFocusUnconfirmed` 按 `409 text_target_uncertain(stage=focus, reason=focus_unconfirmed)` 冻结以消除与 `finishTextFocusUnconfirmedTerminal` 的竞态；`partial` 冻结保留非空 `stage.currentStage`（不再强覆为 `textStageSubmit`）。 |
| `internal/engine/text_recovery.go` | 扩展 `applyLiveTextRecoveryLocked` 与 `partialDeliveryReadyLocked`（重命名为 `textDeliveryReadyLocked`），使 `focus_unconfirmed`（`OutcomeUncertain` 且带已交付 `ready O`）与 `OutcomePartial` 共享完全一致的首次省略 `recovery`、失权剥离 `observation`、重放/`status(P)` 退回 `observe(P, retired)` 与实时阻塞覆盖逻辑。 |
| `internal/mcp/result_text.go`、`internal/mcp/schema.go` | 更新 `warning` v4 渲染（按 `code`/`stage`/`reason`/`expected_len`/`actual_len`/`refs` 固定键序）及 `v4ResultFields`/`resultFields` 字段清单（`result_text.go:46,48,2554` 移除 `text_input.selection_restore`、登记 `warnings[*].stage/reason/expected_len/actual_len`）；`renderTextInputV4` 删除 `selection_restore`；更新 `callerGuide` 与 `act` 工具描述，移除 `selection_restore` 与挪光标说明，补充两档结算、`warning` 与 `focus_unconfirmed` 交付说明；同步更新 `result_manifest_test.go`（`128-129` 反射白名单）、`result_text_test.go`、`result_text_v4_test.go`、`warnings_test.go`、`schema_test.go`、`catalog_test.go`（`44`）、`result_parity_test.go`（`676` 工具目录指纹）、`skill_test.go`（`71,83`）。 |
| `skills/mobile-use/SKILL.md` | 更新第 5 节（`76,82-83`）：移除“验证可能移动并恢复光标”与 `text_input.selection_restore=uncertain` 行，补充纯写入 warning 降级、自动提交 `partial` 与 `focus_unconfirmed` 交付新 `O` 指引，并同步更新 `internal/mcp/skill_test.go` 中的内容断言与 SHA-256 摘要。 |
| `internal/client/` | 更新 `client_test.go`、`warnings_test.go`（移除 `selection_restore` 用例，覆盖扩展 `WarningView` HTTP 编解码）。 |
| `scripts/mcp-probe/` | `result.go` 移除 `SelectionRestore` 并改为**只要 JSON 出现 `selection_restore` 键即拒绝**（覆盖 `structured` 模式，`result.go:419`）；`result_v4.go` 更新 `decodeTextInput` 与 `decodeWarning`（新增非负十进制整数解析允许 `0` 并拒前导零/负号，存入整型以保持 `both` 模式 `semanticEqual`，支持 4 条上限）；同步更新 `probe_test.go`（含 `2036` 指导断言）、`result_modes_test.go`、`warnings_test.go`。 |
| `release/versions.json` 及生成常量 | `release_version: "0.84.0"`、`contract_version: 60`、`android_version_code: 89`，运行 `scripts/generate-version.ps1` 生成 Go/Java/XML 常量。 |
| `docs/` | 见 §6.5。 |

### 6.2 配置与取值

不新增任何用户或服务端配置项，全部复用既有受控常量：
- `textFocusPollDelays = [60ms, 120ms]`、`textFocusRecheckMaxElapsed = 1200ms`、`textFocusMaxAttempts = 3`（保持不变）；
- `textVerifyDelays = [40ms, 80ms, 150ms]`、`textVerifyMaxElapsed = 1000ms`（保持不变）；
- `focus_unconfirmed` 交付判稳通过 `e.actSettlePolicy(settleActionAct)` 读取策略（生产默认即 `DefaultSettlePolicies().Act`：`InitialDelay=200ms`、`MinDwell=260ms`、`MaxBudget=2200ms`、`MinSamples=2`、`MaxSamples=4`，以 `focusTapEndedAt` 扣减 `InitialDelay`）；
- `protocol.MaxWarnings = 4`（由 `2` 上调，匹配最多 2 个规划 warning + 2 个运行期 text warning）。

### 6.3 日志与可观测性

- 复用现有 `internal/eventlog/log.go` 白名单键（`operation_id`、`mode`、`attempt`、`outcome`、`reason`、`stage`、`count`、`ms`、`warning_count`、`code`、`format`、`delivery`），**不新增可能承载明文的字段键**（`expected_len` / `actual_len` 仅在受控 `WarningView` 响应中输出，日志继续遵守 `eventlog/log.go:114`“不记长度或正文”的既有约束）。
- `engine.text.verify` 事件的 `mode` 取值收口为 `"direct"` / `"poll"` / `"rebind"`（移除已废除的 `"passive"` / `"selection"`）；当 `accepted=true` 降级放行或转 `partial` 时，`outcome` 记录真实结果（`executed` / `partial`）并记录 `reason`（`readback_mismatch` / `readback_unavailable`）。
- `focus_unconfirmed` 交付复用现有 `e.logDelivery(work, "published_focus_unconfirmed", "", treeFormat(public))`（事件 `act.delivered`，`state="published_focus_unconfirmed"`）。
- 探针 App（`com.mobileuse.probe`）仅在当前场景内存中持有动作/焦点/文本长度计数，经 `android.permission.DUMP` 受限广播返回封闭数值、布尔与枚举；原始输入正文、控件文本、坐标、节点树、截图、命令正文与密钥均不写入日志、广播输出或验证记录。

### 6.4 与既有不变式的关系

| 不变式（`AGENTS.md` 硬约束） | 影响与保障 |
| --- | --- |
| 1. 唯一权威 | 增强：Java 侧不再持有事件监听/选区状态机或 `Watch` 策略；`hintMatchesText` 与 `focused` 仅作为客观事实回传，空态采信与提交决策完全由 `internal/engine` 独占。 |
| 2. STOP 不等待 | 保持：聚焦轮询、写后短轮询与 `focus_unconfirmed` 判稳采帧在每步前后与提交锁内重验授权，STOP 立即终止并优先返回 `control_revoked`。 |
| 3. 单向消费 | 保持：`O` 认领后不归还；静态拒绝不认领；`focus_unconfirmed` 交付的是新发布的 `ready O'`，绝不复活旧 `O`；同一 `P` 写入/提交各至多派发一次。 |
| 4. 提交条件化 | 保持：`focus_unconfirmed` 交付复刻 `publishTreeAttempt` + `textDeliveryReadyLocked` 同一提交闸门，STOP 后迟到帧绝不发布。 |
| 5. 状态锁短小 | 保持：`recordOperationWarning`、权限检查与终态提交均只在短锁内做有限内存操作，不等待 RPC/I/O。 |
| 6. 严格接入 | 保持：`WarningView` 扩展字段与 `TextInputView` 瘦身均执行 `RejectUnknownMembers(true)`、拒绝重复键/显式 `null`/非法组合。 |
| 8. 事实分层 | 增强：执行（`accepted`）、读回偏差（`warning`）、提交未执行（`partial`）、聚焦未确认（`uncertain` + 新 `O`）各自独立表达，不再用 `uncertain` 掩盖已成功的纯写入，也不把 `focus_unconfirmed` 伪装成 `executed` 或 `partial`。 |
| 10. 日志白名单 | 保持：零输入正文、零读回正文、零 hint 原文进入日志、错误、warning 或账本；`WarningView` 仅含受控枚举与非负码点长度。 |
| 13. 单一版本源 | 保持：所有版本与 `contract_version=60` 仅改 `release/versions.json` 并由 `scripts/generate-version.ps1` 生成。 |

### 6.5 契约与文档影响

契约版本由 `59` 升至 `60`（依据 `docs/release.md:40`：变更 `/api/*` 响应字段与严格解码规则必须递增 `contract_version`）。实现阶段须同步修订以下 `docs/` 文件并在提交前通过独立只读文档审计（`AGENTS.md` 第 15 条）：
- `docs/interface.md`：更新 `contract_version`（`60`）、`release_version`（`0.84.0`）、`Result.warnings` 新结构与 6 个封闭 code 表、`act.text` 两档结算表、`focus_unconfirmed` 交付与 `recovery` 投影规则、删除 `selection_restore` / `move` / `restore` / 被动事件与主动选区探测详述；
- `docs/architecture.md`：更新契约与版本引用、Shizuku 来源节点轻量写前/写后刷新与无监听说明、`act.text` 两档底座描述；
- `docs/client.md`：更新契约号、`WarningView` 解码说明、`text_result_uncertain` / `text_submit_not_executed` / `text_target_uncertain` 描述（移除 `selection_restore`）；
- `docs/mcp.md`：更新契约号、`warning` 行新语法与 4 条上限、`text_input` 固定两字段、`act.text` 结果分层与恢复指引；
- `docs/integration.md`：更新 Agent 处理 `act.text` warning、`partial` 与 `focus_unconfirmed` 返回新 `ready O` 的指引（删除 `selection_restore`）；
- `docs/control-protocol.md`、`docs/maintenance-evidence.md`、`docs/quickstart.md`、`docs/release.md`（含 `41` 行 14 工具目录 SHA-256 指纹更新）、`docs/runbook.md`、`docs/benchmark.md`：同步共同契约号 `60`、发行号 `0.84.0` 与 `android_version_code` `89`（仅更新文档中实际引用版本号/契约号与工具指纹的现行表述）；
- 同步更新 `skills/mobile-use/SKILL.md`（与 `internal/mcp/schema.go` 保持同源 Agent 指引）。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

基于实机 13 例取证与翻译专项复刻，新底座可直接解决：
1. **清空回读 hint（`E01`/`E05`/`E06`/`E09`/`E12`）**：暴露 `getHintText()` 的输入框直接静默返回 `executed + 后观察`；即使极少数自定义 View 未暴露 `getHintText()`，纯写入也放行 `executed + 后观察 + cleared_non_empty warning`，零多余 `observe`。
2. **清空 `null` 与属性瞬态波动（`E11` Markor）**：`null` 归为空串、写前/写后不再因 `resource-id` 波动销毁同源节点，直接返回 `executed + 后观察`。
3. **清空后自动失焦（`E13` 豆包）**：写后宽松刷新不再要求 `isFocused()`，直接返回 `executed + 后观察`。
4. **混合页双焦点（`E10` 知乎）**：写入阶段不再被残留 WebView 焦点阻断，放行写入并附 `text_focus_conflict` warning。
5. **富文本合法归一化（`E02`/`E03` 便签）**：纯写入放行 `executed + 后观察 + text_readback_mismatch`（带 `whitespace_normalized`/`cleared_non_empty` 与长度），Agent 立即看到真实结果；`auto_submit=true` 仍稳健拦截走 `partial + 新 O`。
6. **假框跨页换窗（`E07` 翻译首页）**：坐标点击换页后经短暂判稳直接交回新 `ready O`（省略 `recovery`），端到端由 5 次调用 / 2 次中断降至 3 次调用 / 0 次多余 `observe`。
7. **底座瘦身与稳定性**：删除 ~500 行高风险反射监听与主动挪光标代码，消除光标移动副作用与 Android 私有字段反射脆弱点。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| Chrome WebView DOM `<input>` 无 `Editable` 节点（`E04`） | `ACTION_SET_TEXT` 物理依赖无障碍可编辑节点；本提案不引入盲打/剪贴板降级。坐标点击后改为交回新 `ready O`，由 Agent 改用地址栏或 `act.key` 等显式策略。 |
| Termux `TerminalView` 非 `Editable`（`E08`） | 终端视图未实现 `EditText` / `ACTION_SET_TEXT`；`ref` 保持静态零副作用拒绝 `target_not_editable`，由 Agent 改用 `act.key` 或 `shell`。 |
| 假框（`button` 角色）经 `ref` 直接发起 `act.text`（`E07` `ref` 路径） | 为防误点普通按钮，`ref` 路径刻意保留静态零副作用门禁；调用方须先 `act.tap` 或改用坐标 `act.text` 触发换页并接收新 `ready O`。 |
| 应用自绘逻辑绕过 `ACTION_SET_TEXT` 监听（如 ColorOS 计算器不重算表达式） | Android 控件本身未在 `ACTION_SET_TEXT` 回调中触发业务重算，属于 App 自身实现差异；后观察可帮助 Agent 发现结果未变并改点计算器按键。 |
| 应用在 `ACTION_SET_TEXT` 返回 `accepted=true` 后彻底静默丢弃输入 | 纯写入会返回 `outcome=executed` + `text_readback_mismatch` warning + 后观察（而非 `uncertain`），依赖 Agent 结合 warning 与后观察识别；自动提交则会拦截走 `partial`。 |
| 应用未通过 `getHintText()` 暴露占位符且不设 `isShowingHintText()` | 清空时引擎无法客观区分占位符与残留正文：纯写入返回 `executed + text_readback_mismatch(cleared_non_empty)` + 后观察（可用但带一条 warning）；`auto_submit=true` 走 `partial`。 |
| 遗留非来源 `u2.jar` 回退路径 | `u2.jar` 固定不修改，仅来源路径具备 `hintMatchesText`、`focused` 与写后宽松刷新；遗留路径仅享有引擎层的两档结算、双焦点放行与 `focus_unconfirmed` 交付。 |
| 极慢页面转场（超过 `Act` 档 `2200ms` 判稳预算）或写后异步延迟改写 | 超出判稳预算或发生在验证确认之后的应用异步改写，须依赖后观察或调用方 `wait_for`/`observe` 确认。 |

### 7.3 成本

- **常规成功路径（含清空 hit `hintMatchesText`、失焦清空）**：**负成本（更快）**——删除反射监听安装/拆卸与 `closeSourceText` RPC 往返，写后 `accepted=true` 且读回吻合时立即结束，减少 1 次 RPC（省 `closeSourceText`）并避免无效短轮询。
- **纯写入读回不符路径**：仍执行至多 3 次短轮询（`40ms+80ms+150ms = 270ms`）以防误告警，但直接附带后观察，为 Agent 省去一整个 `observe` 回合（约 `500–1500ms` + 1 次 LLM 推理）。
- **`focus_unconfirmed` 路径**：相比旧版立即返回失败，本次调用多花一次 `Act` 档短暂判稳（锚定点击时刻，典型 `460–900ms`，上限 `2200ms`），换取免除后续整轮 `observe` 调用与 LLM 往返；代价由本次失败 `act.text` 的工作预算承担，不延长总工作超时。
- **`enter_key` 自动提交遇双焦点路径**：仅在聚焦帧已检测到 `text_focus_conflict` 时增加 1 次整树采集做提交前冲突复核；正常单焦点路径零额外采集。
- **日志量**：略有下降（移除被动事件/选区探测状态），单次结果 JSON 仅在触发告警时增加数十字节受控枚举字段。

---

## 8. 验证计划

### 8.1 单元测试

| 层次与用例 | 期望 |
| --- | --- |
| **Java 侧 `ShizukuSourceRequestTest`** | 验证 `getSourceText`（10 参）、`setSourceText`（11 参）严格解码，拒绝已废除的 `selectSourceText` / `closeSourceText` 及 12/13 参旧请求；验证 `defaults()` 仅含 8 个封闭键。 |
| **`internal/android` 契约单测** | 验证 `decodeTextResult` 严格接受 8 字段来源响应并解码 `HintMatchesText`/`Focused`；拒绝旧 18 字段响应、未知键、缺失键或非布尔 `hintMatchesText`/`focused`；验证 `SelectSourceText`/`CloseSourceText` 已不存在。 |
| **`internal/protocol` 严格编解码单测** | 验证扩展 `WarningView`（6 种 code、跨字段约束、上限 4 条、非负 `expected_len`/`actual_len` 成对出现）往返一致；拒绝未知字段、显式 `null`、跨 code 非法字段、第 5 条 warning、`selection_restore` 字段。 |
| **`internal/engine` 空态与写后宽松读回单测** | 覆盖：① `expected=="" && accepted==true && hintMatchesText==true` → `executed` 无 warning；② `expected=="搜索" && hintMatchesText==true`（非空不采信）→ 触发 `text_readback_mismatch`；③ `expected=="" && accepted==false && hintMatchesText==true`（拒绝不采信）→ `uncertain`；④ `value==""` 且 `focused=false`（清空失焦）→ 纯写入 `executed` 无 warning；⑤ 来源 `CandidateCount==0` 早停记 `node_stale`。 |
| **`internal/engine` 两档风险结算单测** | 覆盖纯写入 vs 自动提交完整矩阵：`accepted=true` 遇 `whitespace_normalized` / `cleared_non_empty` / `length_changed` / `content_changed` / `node_stale` / `readback_timeout` / `readback_failed` 时，纯写入走 `executed + 后观察 + warning`，自动提交走 `partial`（`409 text_submit_not_executed`、`stage=verify`）+ 新 `ready O` + `warning` 且绝不派发提交；`accepted=false` 未匹配在两档均走 `uncertain` 且无后观察。 |
| **`internal/engine` 双焦点与 `enter_key` 复核单测** | 覆盖：① 聚焦与重验阶段存在另一 `focused=true` 框时放行写入并附 `text_focus_conflict`（可映射原 `O` 时带 `refs`，不可映射时省略 `refs`）；② 混合页已有他处 `focused=true` 框时，坐标点击目标框在第 1 帧未获焦、第 2 帧获焦时不误早停且成功写入；③ `auto_submit=true` + `enter_key` 遇持续双焦点或目标失焦（`focused=false`）或来源 `CandidateCount==0` 直接拦截走 `partial`（`submit_context_unconfirmed` / `submit_target_unconfirmed`，不滑入遗留重绑）且绝不发 `ENTER`；④ `submit_ref` 按钮提交不受焦点冲突阻断。 |
| **`internal/engine` `focus_unconfirmed` 交付、超时冻结与投影单测** | 覆盖：① `dispatch.focus=dispatched` 绑定失败（`ref` 与坐标两条路径）→ 经 `e.actSettlePolicy(settleActionAct)` 判稳交付新 `ready O`，首次响应附 `observation`、省略 `recovery`；② 重复 `P` 与 `status(P)` 不附 `observation`、返回 `observe(P, retired)`（受实时阻塞覆盖）；③ 交付采帧失败（含 `wantImage=true` 返回 `failed` 占位观察）或工作预算耗尽（含后台 `freezeTextLocked` 先抢锁）→ 不附 `observation`，统一返回 `409 text_target_uncertain(stage=focus, reason=focus_unconfirmed)` + `observe(P, retired)`；④ 交付期间 STOP → 不附 `observation`，`409 control_revoked` + `end/status(P, revoked)`；⑤ `dispatch.focus=unknown`（`504`）不触发交付；⑥ `partial(stage=verify)` 遇超时/撤权时 `freezeTextLocked` 与 `finishPartialTerminal` 保持 `stage=verify`。 |
| **`internal/mcp` & `internal/client` & `scripts/mcp-probe` 单测** | 验证三模式（`text`/`structured`/`both`）对新 `WarningView` 与两字段 `TextInputView` 的无损渲染/反解析一致；验证旧 `selection_restore` 与非法 warning 触发整字段回退或拒绝；验证 `schema` 文本测试同步通过。 |
| **反向对照用例（必含）** | ① 去掉 `hintMatchesText` 清空采信逻辑后，清空回读 hint 用例必红；② 去掉 `auto_submit=true` 读回不符拦截后，自动提交误派发用例必红；③ 去掉 `focus_unconfirmed` 首次响应省略 `recovery` 的逻辑后，投影用例必红；④ 去掉双焦点 `enter_key` 复核后，双焦点防误回车用例必红。 |

全量回归按 `AGENTS.md` 第 24 条由主代理亲自执行：`android-control/test.ps1`、`scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1`。

### 8.2 实机/系统级（严格限定在探针 App + 三项发布交付）

**范围与责任**：全部 `act.text` 实机行为闭环、正反向对照与 HTTP MCP 专项用例**严格限定在隔离探针 App `com.mobileuse.probe` 上运行**，禁止启动、依赖或操作手机内任何现有第三方 App 或系统 App（不涉及登录、联网内容或用户个人数据）；历史 20 App 取证报告仅作 §1 问题背景证据，不作验收载体。同时按 `AGENTS.md` 第 19 条完成三项发布交付（控制 APK 同签名覆盖安装、探针 App 最小实机闭环、Windows 主机 `build/mcp-probe.exe` 替换与双端口独立验证），全流程由主代理亲自执行与判定。以下为实施前验证计划，尚未执行。

#### 8.2.1 探针夹具、独立物理计数与驱动契约

1. **探针 Activity 构造（`android-control/test-target/app/src/main/`）**：
   - 新增 `TextRedesignActivity.java`（主验证页，按 Intent extra `scene` 动态构建单个隔离场景，覆写 `onNewIntent` 重建场景，`android:exported="true"`、`android:launchMode="singleTop"`）与 `TextRedesignTargetActivity.java`（跨 Activity / 跨 Window 假框跳转目标页，同 Task、`android:exported="true"`），以及包级共享内存态 `TextRedesignState`；在 `res/values/text_redesign_ids.xml` 定义稳定视图 ID，并在 `AndroidManifest.xml` 注册，两个 Activity 均声明 `android:windowSoftInputMode="stateAlwaysHidden|adjustNothing"` 防止软键盘遮挡控件或扰动布局。不引入额外 AndroidX 依赖，复刻 `ScrollTrajectoryActivity` / `AchievementActivity` 的原生 SDK 构建方式。
   - **禁止假造动作与污染无障碍树**：计数器与状态全部保存在进程内存中，**绝不**在页面上渲染调试悬浮文本或额外可访问控件（防止干扰焦点绑定、双焦点判定或几何遮挡）；自定义 `EditText` 覆写 `performAccessibilityAction`、`onInitializeAccessibilityNodeInfo`、`TextWatcher`、`OnFocusChangeListener` 与 `OnKeyListener`/`onEditorAction` 时，除被测场景明确要求的无障碍/过滤特性（如 `setShowingHintText(false)`、`InputFilter`、故意返回 `false`）外，一律调用父类原分发，严禁为通过测试主动程序改写文本或伪造提交计数。
2. **受限只读广播（独立物理证据通道）**：
   - 仅由 `TextRedesignActivity` 注册单一广播接收器监听 `com.mobileuse.probe.TEXT_REDESIGN`（仅接受持有 `android.permission.DUMP` 的调用方发来的定向广播：`registerReceiver(..., "android.permission.DUMP", null, Context.RECEIVER_EXPORTED)`，`onDestroy` 立即注销），读写包级共享内存态 `TextRedesignState`；
   - 每次场景启动生成唯一 `instance` 与递增 `generation`，并与当前 `display_id` 绑定；仅当 `(mainResumed || targetResumed)` 且匹配当前存活实例与代次时响应（确保 `fake_box_jump` 跳至 `TextRedesignTargetActivity` 后主 Activity 进入 `onPause` 仍可单点、无竞态读回目标页物理事实），若实例不匹配、初始化未就绪或缺少字段则直接判夹具失败；
   - 广播仅返回封闭数值、布尔与枚举 JSON（**绝不回传输入明文、控件正文或坐标**）：
     - `instance`、`generation`、`display_id`、`scene`、`ready`、`main_resumed`、`target_resumed`；
     - `primary_set_text_calls`（主框收到 `ACTION_SET_TEXT` 次数）、`ghost_set_text_calls`（副框收到 `ACTION_SET_TEXT` 次数）、`set_selection_calls`（全页及目标页收到 `ACTION_SET_SELECTION` 总次数，所有场景必须全程为 `0`）；
     - `primary_buffer_len`（主框 `Editable` 实际码点长度）、`primary_focused`（主框当前 `isFocused()`）、`primary_focus_taps`（主框收到触摸点击次数）、`id_churn_count`（`resource-id` 瞬态变更次数）；
     - `enter_key_calls`（收到 `KEYCODE_ENTER` 或 `onEditorAction` 次数）、`submit_btn_clicks`（提交按钮点击次数）；
     - `fake_btn_clicks`（假框按钮点击次数）、`non_editable_clicks`（非可编辑视图点击次数）、`target_activity_launched`（`TextRedesignTargetActivity` 是否已启动且 `target_resumed`）、`target_set_text_calls`（目标页真框收到 `ACTION_SET_TEXT` 次数）、`target_buffer_len`、`target_focused`。
3. **驱动脚本执行纪律（`python android-control/test-target/text_redesign_cases.py`）**：
   - 先查 `status.can_start == true` 与模式就绪，调用 `start` 核对 `session.mode == "virtual"` 并从首帧观察取 `display_id`；
   - 每条场景独立通过引擎 `shell` 以 `am start --display <display_id> --activity-clear-top -n com.mobileuse.probe/.TextRedesignActivity --es scene <scene> --ei generation <gen>` 洁净拉起（`--activity-clear-top` 确保清掉前次留在栈顶的 `TextRedesignTargetActivity` 并触发 `onNewIntent` 重建），轮询受限广播确认 `ready=true`、`main_resumed=true`、`display_id` 匹配且全部计数归零；
   - 执行 `observe(full=true)` 后，使用**同一 `O`** 的 `inspect` 按稳定 `resource-id` / `content-description` / 角色动态解析目标 `ref` 与边界中心点，**严禁硬编码 `n...` 节点编号**；
   - 每个子例只发起正式的 `act(text)`（每次新 `P`），禁用 `adb input` 补救或隐式重试；立即断言响应（HTTP 状态码、`outcome`、`error.code/stage/reason/dispatch`、`text_input`、`warnings`、`observation`、`recovery`），随后在需要的场景验证**重复同 `P` 重放**与 **`status(P)` 复查**投影一致性，再通过核对过的 ADB `DUMP` 定向广播拉取探针内存物理事实做交叉断言；
   - 正常或异常退出均按原 `start` 归属调用 `end` 收尾，不结束其他无关会话；控制台与摘要只输出脱敏计数、布尔与枚举。

#### 8.2.2 探针场景行为矩阵与验收标准

**公共通过条件**：
- 所有场景均须断言探针内存 `set_selection_calls == 0`（证明重构后已彻底消除主动挪光标副作用）；
- 所有未声明 `auto_submit=true` 的场景须断言 `text_input` 省略（为 `null`/不存在），且 `enter_key_calls == 0`、`submit_btn_clicks == 0`；
- 所有 `outcome=executed` 场景须断言返回有效 `observation`（`status=complete`）且 `warnings` 严格等于预期（无多余 warning；存在 `refs` 时均属于请求观察 `O`）；
- 所有 `outcome=partial` 场景须断言 HTTP `409`、`error.code=text_submit_not_executed`、`text_input={write:"executed", submit:"not_executed"}`、首次响应附带新 `ready observation` 且**省略 `recovery`**，同时重放同 `P` 与 `status(P)` 均不附带 `observation` 且返回 `recovery={entry:"observe", reference:"P", input_state:"retired"}`；
- 所有静态 `422` 拒绝场景须断言 `outcome=not_executed`、无 `warnings`、探针内存全部触摸/写入/提交计数均为 `0`，且原 `O` 保持 `ready` 可继续用于后续调用。

| # | 探针场景 ID | 探针控件与夹具构造 | 执行动作（正式接口） | 协议响应与探针物理事实双侧验收 |
| --- | --- | --- | --- | --- |
| 1 | `clear_hint_match` | 同页两个定制 `EditText`：① `id/editor_hint_match`（初始正文 `"hello"`，已聚焦；buffer 为空时在 `onInitializeAccessibilityNodeInfo` 显式设 `setShowingHintText(false)`、`setText("搜索测试项")`、`setHintText("搜索测试项")`，复刻国产 App E01/E05/E06/E09/E12）；② `id/editor_hint_nonempty_guard`（初始空且未聚焦，带 `InputFilter` 拒收新文本使 buffer 保持空，从而写后继续上报 `isShowingHintText=false`、`text="搜索测试项"`、`hint="搜索测试项"`，实机真实构造 `accepted=true && hintMatchesText=true && expected!=""`） | ① `act.text(ref_1, "")`（`auto_submit=false`）；② 反向对照：`act.text(ref_2, "其他文本")`（4 码点非空写入，与 5 码点 hint 不同） | ① HTTP 200、`outcome=executed`、**无 `warnings`**、附后观察、0 次多余 `observe`；物理：`primary_set_text_calls=1`、`primary_buffer_len=0`。② 证明非空写入绝不采信 `hintMatchesText=true`：返回 `outcome=executed` + `warning(text_readback_mismatch, stage=verify, reason=length_changed, expected_len=4, actual_len=5)` |
| 2 | `clear_hint_unexposed` | 自定义 `EditText`（`id/editor_hint_unexposed`），初始正文 `"hello"`（已聚焦）；清空后 `setShowingHintText(false)`、`setText("占位提示")` 且 **`setHintText(null)`**（未暴露 hint） | ① `auto_submit=false` 清空 `""`；② 重建场景后 `auto_submit=true`（`enter_key`）清空 `""` | ① `outcome=executed` + 后观察 + `warning(text_readback_mismatch, stage=verify, reason=cleared_non_empty, expected_len=0, actual_len=4)`；物理：`primary_set_text_calls=1`、`primary_buffer_len=0`。② `409 text_submit_not_executed`（`outcome=partial`、`stage=verify`、`reason=readback_mismatch`）+ 同 warning + 新 `ready O` 省略 `recovery`；物理：`enter_key_calls=0` |
| 3 | `clear_null_id_churn` | 自定义 `EditText`（`id/editor_null_churn`），初始正文 `"line1\nline2"`（已聚焦）；清空后 `onInitializeAccessibilityNodeInfo` 设 `setText(null)` 并在写后将 `viewIdResourceName` 瞬态改为 `com.mobileuse.probe:id/editor_null_churn_alt`（复刻 Markor E11） | `act.text(ref, "")`（`auto_submit=false`） | HTTP 200、`outcome=executed`、**无 `warnings`**、附后观察；物理：`primary_set_text_calls=1`、`primary_buffer_len=0`、`id_churn_count>=1` |
| 4 | `clear_auto_blur` | `EditText`（`id/editor_auto_blur`），初始正文 `"draft"`（已聚焦）；`TextWatcher` 监听到长度变 `0` 时立即调用 `clearFocus()`（复刻豆包 E13） | ① `auto_submit=false` 清空 `""`；② 重建场景后 `auto_submit=true`（`enter_key`）清空 `""` | ① HTTP 200、`outcome=executed`、**无 `warnings`**、附后观察；物理：`primary_set_text_calls=1`、`primary_buffer_len=0`、`primary_focused=false`。② 写后读回通过但 `enter_key` 提交复核因 `focused=false` 拦截 → `409 text_submit_not_executed`（`outcome=partial`、`stage=submit`、`reason=submit_target_unconfirmed`）+ 新 `ready O`；物理：`enter_key_calls=0` |
| 5 | `dual_focus_ref_and_submit` | 同页主 `EditText`（`id/editor_primary`，已聚焦）+ 副可编辑框（`id/editor_ghost`，在 `onInitializeAccessibilityNodeInfo` 强制 `setFocused(true)` 模拟混合页 WebView 残留焦点，复刻知乎 E10）+ 按钮（`id/btn_submit`） | ① `ref` 纯写入主框 `"title"`；② `auto_submit=true` + `enter_key` 写 `"title2"`；③ `auto_submit=true` + `submit_ref=<btn_ref>` 写 `"title3"` | ① `outcome=executed` + 后观察 + `warning(text_focus_conflict, stage=focus, reason=multiple_focused_editors, refs=[<ghost_ref_in_O>])`；物理：`primary_set_text_calls=1`、`ghost_set_text_calls=0`。② 写入主框成功但提交前复核拦截 → `outcome=partial`（`stage=submit`、`reason=submit_context_unconfirmed`、附 `text_focus_conflict`、新 `ready O` 省略 `recovery`）；物理：`enter_key_calls=0`。③ `outcome=executed`、`text_input={write:executed,submit:executed}`、附 `text_focus_conflict`；物理：`submit_btn_clicks=1`、`enter_key_calls=0` |
| 6 | `dual_focus_coord_delayed` | 与场景 5 相同双框布局，但主框初始未聚焦且显式设 `setFocusableInTouchMode(false)`（防止原生 `EditText.onTouchEvent(ACTION_UP)` 同步获焦）；收到点击后经受控 `80ms` `postDelayed` 再调用 `setFocusableInTouchMode(true); requestFocus()`，使第 1 帧真实处于 `primary_focused=false` 且副框全程上报 `focused=true`（实机验证 I1 坐标路径不被他处残留焦点误早停） | 对主框中心发起坐标 `act.text({x, y}, "delayed")`（`auto_submit=false`） | 第 1 帧不被副框误早停，经聚焦短轮询绑定主框并成功写入 → `outcome=executed` + 后观察 + `warning(text_focus_conflict, stage=focus, reason=multiple_focused_editors, refs=[<ghost_ref_in_O>])`；物理：`primary_focus_taps=1`、`primary_set_text_calls=1`、`ghost_set_text_calls=0` |
| 7 | `richtext_normalize` | 同页常规单焦点布局的 3 个定制 `EditText`（仅 `editor_ws` 初始聚焦，其余两框初始未聚焦，由 `act.text(ref, ...)` 自然切焦写入，不触发多余 `text_focus_conflict`）：① `id/editor_ws`（`InputFilter` 将 `\n` 改为空格，复刻 E02）；② `id/editor_trunc`（`LengthFilter(5)` 截断）；③ `id/editor_keep_nl`（初始非空正文 `"abc"`，清空为 `""` 后留结构性 `"\n"`，复刻 E03） | ① 纯写入 `editor_ws` `"a\nb"`；② `auto_submit=true` 写 `editor_ws` `"c\nd"`；③ 纯写入 `editor_trunc` `"1234567"`；④ 纯写入 `editor_keep_nl` `""` | ① `outcome=executed` + 后观察 + `warning(text_readback_mismatch, stage=verify, reason=whitespace_normalized, expected_len=3, actual_len=3)`；② `outcome=partial`（`409 text_submit_not_executed`、`stage=verify`、`reason=readback_mismatch`）+ 同 warning + 新 `ready O`，`enter_key_calls=0`；③ `outcome=executed` + `warning(text_readback_mismatch, stage=verify, reason=length_changed, expected_len=7, actual_len=5)`；④ `outcome=executed` + `warning(text_readback_mismatch, stage=verify, reason=cleared_non_empty, expected_len=0, actual_len=1)`；4 例均无多余 `text_focus_conflict` |
| 8 | `write_rejected_false` | 自定义 `EditText`（`id/editor_reject`，初始 `"keep"`，已聚焦），覆写 `performAccessibilityAction(ACTION_SET_TEXT)` 固定返回 `false` 且不修改正文 | ① `auto_submit=false` 写 `"new"`；② `auto_submit=true` 写 `"new"` | 两档均返回 `409 text_result_uncertain`（`outcome=uncertain`、`stage=verify`、`reason=readback_mismatch`、**无 `observation`**、**无 `text_readback_*` warning**、`recovery=observe(P, retired)`）；② 附 `text_input={write:uncertain,submit:not_executed}`；物理：`primary_set_text_calls=1`、`primary_buffer_len=4`、`enter_key_calls=0` |
| 9 | `fake_box_jump` | 首页放置外观如输入框的大 `Button`（`id/fake_input_btn`，`y=[700,900)`）；点击后延迟 `180ms` 在同 Task 内 `startActivity(TextRedesignTargetActivity)`；目标页上部放置自动聚焦真 `EditText`（`id/target_real_editor`，`y=[260,440)`，故意不与旧按钮中心重合，且具备清空 hint 行为，复刻 E07） | ① `act.text(ref_fake_btn, "Hello world.")`；② 对 `fake_input_btn` 中心发坐标 `act.text({x,y}, "Hello world.")`（记为 `P1`）；③ 重放同 `P1` 并调 `status(P1)`；④ 用步骤②返回的新 `O'` 对 `target_real_editor` 发 `act.text(new_ref, "Hello world.")`；⑤ 清空 `act.text(O2, new_ref, "")` | ① 静态 `422 text_target_uncertain`（`stage=target`、`reason=target_not_editable`、`outcome=not_executed`、`dispatch` 全 `not_attempted`），原 `O` 保持可用，`fake_btn_clicks=0`、`target_activity_launched=false`；② 首次响应 `409 text_target_uncertain`（`stage=focus`、`reason=focus_unconfirmed`、`outcome=uncertain`、`dispatch={focus:dispatched,write:not_attempted,submit:not_attempted}`）、**附带新页 `ready O'`（含自动聚焦真框）且省略 `recovery`**；物理：`fake_btn_clicks=1`、`target_activity_launched=true`、`target_set_text_calls=0`（零跨页盲写）；③ 重放与 `status(P1)` 均无 `observation` 且 `recovery=observe(P, retired)`；④ `outcome=executed`（免点击写入，`target_set_text_calls=1`、`target_buffer_len=12`）；⑤ `outcome=executed`（无 warning，`target_buffer_len=0`）；步骤②→⑤共 3 次 `act`、0 次多余 `observe` |
| 10 | `boundary_non_editable_and_password` | 同页放置密码框 `EditText`（`id/password_editor`，`TYPE_CLASS_TEXT \| TYPE_TEXT_VARIATION_PASSWORD`）与可聚焦普通 `View`（`id/non_editable_pad`，`focusable=true`、`editable=false`） | ① 先对 `password_editor` 发 `act.text(O1, ref_pwd, "1234")`；② 直接复用**同一个 `O1`** 对 `non_editable_pad` 中心发坐标 `act.text(O1, {x,y}, "abc")` | ① 静态 `422 text_target_uncertain(stage=target, reason=target_protected, outcome=not_executed)`、无 `candidates`、原 `O1` 保持 `ready`，`primary_set_text_calls=0`；② 复用 `O1` 成功进入派发并自证步骤①零消费，绝不盲写，返回 `409 text_target_uncertain(stage=focus, reason=focus_unconfirmed, outcome=uncertain)` + 判稳新 `ready O2`（省略 `recovery`）；物理：`non_editable_clicks=1`、`primary_set_text_calls=0` |
| 11 | `mcp_modes_parity` | 复用场景 5（双焦点纯写 + `enter_key` `partial`）、场景 7（`richtext_normalize`）与场景 9（`fake_box_jump` 坐标换页），独立起停手机 HTTP MCP 会话（`18883 → 18882`，不与 REST 混用会话身份） | 分别设置 `X-Mobile-Use-Result-Mode: text`、`structured`、`both` 调用 `tools/call` (`act`、`status`) | 验证三模式完全一致：`text` 模式按固定键序渲染 `warning code=... stage=... reason=... [expected_len=... actual_len=...] [refs=...]` 与两字段 `text_input write=... submit=...`（不含 `selection_restore`、无整字段 JSON 退化）；`focus_unconfirmed` 首次响应带新 `ready O'` 且省略 `recovery`，`status(P)` 返回 `observe(P, retired)` |

#### 8.2.3 部署、双清单核验、独立探针与清理

1. **先构建并核验全部产物（干净工作树）**：
   - 从同一实现提交执行 `./scripts/build-release.ps1` 与 `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`，核验源码提交、发行号 `0.84.0`、共同 `contract_version=60`、`android_version_code=89`、14 工具目录指纹、MCP 协议元数据与 `control.apk` SHA-256；
   - 执行 `./scripts/build-host-tools.ps1` 替换 Windows 主机 `build/mcp-probe.exe` 与 `build/host-tools-manifest.json`，再运行 `./scripts/build-host-tools.ps1 -VerifyOnly` 核对双清单源码提交、发行号、契约号与工具目录指纹完全一致；
   - 执行 `./scripts/build-probe.ps1 -Isolated`，核验 `android-control/build-probe/test-target/probe.apk` 的包名 `com.mobileuse.probe`、签名连续性、大小与 SHA-256。测试 APK 严格独立于控制 APK，不写入任何正式发布清单。
2. **核实设备归属、转发与测试密钥（`AGENTS.md` 第 26 条）**：
   - 先运行 `adb devices -l` 与 `adb forward --list` 核对目标设备序列号与转发归属，按指定序列号建立或复用 `tcp:18881 → tcp:18880`（设备服务）与 `tcp:18883 → tcp:18882`（手机 HTTP MCP）；
   - 按目标设备读取对应密钥环境变量（OnePlus 读 `MOBILE_USE_TEST_TOKEN_ONEPLUS`，Redmi 读 `MOBILE_USE_TEST_TOKEN_REDMI`；Windows 优先用户级 `[Environment]::GetEnvironmentVariable($name, 'User')`，空再回退进程级），**绝不回显、不进命令行明文、不写仓库/日志/验证记录**；变量缺失或核对转发后仍 401 时停下请用户检查，不跨设备试钥、不自行轮换；
   - 安装前确认无本次受控未结束会话（有借入任务先归还再 `end`），不擅自结束无关会话。
3. **覆盖安装与服务就绪核验**：
   - 先安装测试夹具：`adb -s <serial> install --no-incremental -r android-control/build-probe/test-target/probe.apk`；
   - 再同签名覆盖安装正式控制 APK：`adb -s <serial> install -r build/release/control.apk`（**保留 App 私有数据与配对**；失败保留现场，严禁卸载或 `pm clear`）；
   - 打开控制 App 启动设备服务与手机 HTTP MCP，核验 `/health` 返回 `release_version="0.84.0"`、`contract_version="60"`，并核验认证 `POST /api/status` 返回 `can_start=true`。
4. **先独立探针验证手机 HTTP MCP，再运行探针 App 实机矩阵**：
   - 使用本次构建并核验的 Windows 独立进程验证手机 HTTP MCP（私有配置临时写入仓库外，用后立即删除）：
     ```powershell
     ./build/mcp-probe.exe -transport http-remote -config '<仓库外私有配置路径>' -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
     ```
   - 确认独立探针 `RESULT PASS` 且其会话已完全结束后，运行 `python android-control/test-target/text_redesign_cases.py` 执行 §8.2.2 全部 11 组 `com.mobileuse.probe` 场景矩阵；
   - 完成后清理仓库外临时配置与本次创建的会话/转发。
5. **责任边界**：
   - 依赖方 Agent 的配置修改与 MCP 重连默认由用户处理，独立于本次发布验收。

### 8.3 记录

实现并验收完成后，在归档阶段写入 `maintenance/verification/act-text-two-tier-redesign.md`，严格区分“已实现 / 已单测 / 已实测”，注明实现提交 hash、脱敏构建与复现命令、先红与反向对照测试、`android-control/test.ps1` 与两份 Go 全量测试结果、控制 APK 清单与同签名覆盖结果、探针 APK 哈希与全部 11 组 `com.mobileuse.probe` 场景逐项观测（前置、请求、协议响应/警告/错误/交付、`status(P)` 重放与探针内存独立物理计数），并明确分列**主机磁盘替换**、**独立进程 `RESULT PASS`**、**探针 App 实机闭环**与**依赖方切换**四项状态；绝不将探针 App 结果外推为未实测第三方 App 已通过。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 底座架构方向 | 选 R3 两档风险分层底座；坚守 `ACTION_SET_TEXT`，不做按键/剪贴板静默降级 |
| `contract_version` 与版本号 | `contract_version` `59 → 60`，`release_version` `0.83.1 → 0.84.0`，`android_version_code` `88 → 89`（仅改 `release/versions.json`） |
| 写前/写后节点校验拆分 | 写前严格（但去掉 `resource-id`/`description` 精确相等以防同源瞬态误杀）；写后宽松（不要求 `isFocused()`/`enabled`/`visible`/`resource`/`description`，仅核同源有效非密码同窗同包同代次） |
| 空态与 `hintMatchesText` 归属 | 设备侧将 `isShowingHintText() \|\| getText()==null` 归为 `""` 并上报客观 `hintMatchesText`、`focused`；Go 引擎仅在 `expected=="" && accepted==true` 时采信 `hintMatchesText` |
| 双焦点处理 | 写入放行 + `text_focus_conflict` warning（可选附原 `O` 冲突 `refs`）；仅 `auto_submit=true` 且 `enter_key` 派发前严格复核目标持焦与焦点冲突，冲突则走 `partial` |
| 反射监听与挪光标探测 | 彻底移除 `ShizukuTextListener`、`ShizukuTextEvidence`、`selectSourceText`、`closeSourceText`、`text_source.go` 与 `selection_restore*` / `dispatch.move` / `dispatch.restore` |
| `focus_unconfirmed` 交付 | 仅 `dispatch.focus=dispatched && dispatch.write=not_attempted` 走 `Act` 档短暂判稳交付新 `ready O`（首次省略 `recovery`；失败不造占位观察，与重放/`status(P)` 统一退回 `observe(P, retired)`） |
| `WarningView` 扩展与 v4 渲染 | 新增 `stage`、`reason`、`expected_len`、`actual_len`（码点长度 `utf8.RuneCountInString`），3 个新 code，上限 `4`；MCP v4 保持无括号 `refs=n1,n2` 风格与固定键序 |
| `u2.jar` 遗留路径 | 保持固定制品不变，不重新打补丁 |
| 发布交付范围 | 按 `AGENTS.md` 第 19 条执行三项默认交付（APK 覆盖安装、实机最小闭环、主机 `mcp-probe.exe` 替换与独立验证）；其中实机最小闭环**严格限定在受控探针 App（`com.mobileuse.probe`）上进行**，不使用手机内现有第三方或系统 App |

### 9.2 未决

当前所有设计取舍与验证范围均已收敛，**无悬空未决项**。若用户在确认前希望调整 `release_version`（例如改为 `0.83.2`），将在提案确认阶段由用户拍板并同步更新本节。

---

## 10. 实施顺序

1. **版本源与契约层**（顺序起点）：
   - 更新 `release/versions.json`（`0.84.0` / 契约 `60` / `versionCode 89`）并运行 `./scripts/generate-version.ps1`；
   - 修改 `internal/protocol/`（扩展 `WarningView`、删除 `TextInputView.SelectionRestore`、更新 `errors.go` 与单测）并先跑 `go test ./internal/protocol/...`。
2. **Android 侧与 Go 设备适配层**（步骤 2a 与 2b 在契约确定后可并行修改，联调测试串联）：
   - **2a（Java）**：删除 `ShizukuTextListener.java`、`ShizukuTextEvidence.java`、`ShizukuTextEvidenceTest.java`，重构 `ShizukuTextSources.java`、`ShizukuSourceRequest.java`、`ShizukuSourceReader.java`、`ShizukuHierarchyDumper.java`、`ShizukuSourceRequestTest.java` 与 `android-control/test.ps1`，运行 `./android-control/test.ps1` 验证通过；
   - **2b（Go device/android）**：精简 `internal/device/types.go`、`internal/android/source_text.go`、`internal/android/text.go` 及测试，运行 `go test ./internal/device/... ./internal/android/...`。
3. **Go 引擎底座重构**（依赖步骤 1、2b）：
   - 删除 `internal/engine/text_source.go` 及废弃的选区探测/被动事件单测；
   - 改造 `text_stage.go`、`act_warnings.go`、`ui_execution.go`、`text_focus_binding.go`、`text_submit.go`、`text_partial.go`、`retirement.go`、`text_recovery.go`、`act.go`；
   - 编写并验证 §8.1 全部新增引擎单测与反向对照测试。
4. **客户端、MCP 投影、Skill、主机探针与探针 App 夹具**（依赖步骤 1，可与步骤 3 后半并行）：
   - 更新 `internal/client/`、`internal/mcp/`（`result_text.go`、`schema.go` 及 `catalog_test.go`/`result_parity_test.go`/`skill_test.go` 等测试）、`skills/mobile-use/SKILL.md`、`scripts/mcp-probe/`（`result.go`、`result_v4.go` 及测试）；
   - 在 `android-control/test-target/` 新增探针 App 验证页 `TextRedesignActivity.java`、`TextRedesignTargetActivity.java`、`res/values/text_redesign_ids.xml`、`AndroidManifest.xml` 注册与驱动 `text_redesign_cases.py`，运行 `./scripts/build-probe.ps1 -Isolated` 验证探针 APK 可正常构建；
   - 运行对应 Go 包单测验证三模式无损一致性与目录/摘要门禁。
5. **同步正式文档与独立文档审计**：
   - 同步更新 §6.5 列出的 `docs/` 正式文档；
   - 发起独立、只读文档审计 subagent 审核所有变更 `docs/`，修正全部发现项至 clean。
6. **主代理集中全量测试与跨平台构建**：
   - 运行 `./android-control/test.ps1`、`./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1` 与 `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`；
   - 形成实现提交（含实现代码 + 探针 App 夹具/驱动 + 同步 `docs/`，提交说明注明文档审计结论）。
7. **发布构建、独立探针与 `com.mobileuse.probe` 实机闭环验收**（依赖步骤 6 干净工作树）：
   - 按 §8.2.3 执行手机单 APK 构建与清单核验、Windows `build/mcp-probe.exe` 构建替换与 `-VerifyOnly` 核验、`./scripts/build-probe.ps1 -Isolated` 探针 APK 构建核验 → 核对设备与转发后覆盖安装 `probe.apk` 与 `control.apk`（保留私有数据）→ 先跑 `build/mcp-probe.exe` 独立验证手机 HTTP MCP → 再运行 `python android-control/test-target/text_redesign_cases.py` 在 `com.mobileuse.probe` 上完成全部 11 组实机闭环（不操作任何现有手机 App）。
8. **提案归档与验证记录提交**：
   - 将本提案移至 `maintenance/proposals/implemented/act-text-two-tier-redesign.md`，重写相对链接并检查无断链，补写头部实现提交 hash 与 §11；写入 `maintenance/verification/act-text-two-tier-redesign.md` 并按需更新 `maintenance/status.md` 后单独提交。

---

## 11. 实现结果

实现提交：`a31efac0b5935dada848039e04075cceed1013a8`（`420f9e9cf6dcf8789244d5ce17ed797a19e59320` 为引擎/Java/协议/客户端/MCP/探针夹具与正式文档实现主体，`a31efac0b5935dada848039e04075cceed1013a8` 为探针 App 与实机驱动加固）。实现与验证记录：[act-text-two-tier-redesign.md](../../verification/act-text-two-tier-redesign.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §10.1 版本源与契约版本 | [release/versions.json](../../../release/versions.json)（`0.84.0` / `60` / `89`）、`internal/protocol/version_generated.go`、`android-control/app/src/main/java/com/mobileuse/vnext/GeneratedVersion.java`、`android-control/app/src/main/res/values/strings_version.xml`、`android-control/app/src/main/AndroidManifest.xml` |
| §4.6 / §6.1 `WarningView` 扩展与 `TextInputView` 瘦身 | [internal/protocol/warnings.go](../../../internal/protocol/warnings.go)、[internal/protocol/responses.go](../../../internal/protocol/responses.go)、[internal/protocol/decode_response.go](../../../internal/protocol/decode_response.go)、[internal/protocol/errors.go](../../../internal/protocol/errors.go)、[internal/protocol/requests.go](../../../internal/protocol/requests.go) 及协议测试 |
| §4.3 / §6.1 Android 来源节点写前/写后两档刷新与移除监听/选区探测 | [ShizukuTextSources.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuTextSources.java)、[ShizukuSourceRequest.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuSourceRequest.java)、[ShizukuSourceReader.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuSourceReader.java)、[ShizukuHierarchyDumper.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java)、`ShizukuSourceRequestTest.java`、`android-control/test.ps1`；删除 `ShizukuTextListener.java`、`ShizukuTextEvidence.java`、`ShizukuTextEvidenceTest.java` |
| §4.3 / §6.1 Go 设备适配 8 字段协议 | [internal/device/types.go](../../../internal/device/types.go)、[internal/android/source_text.go](../../../internal/android/source_text.go)、[internal/android/text.go](../../../internal/android/text.go) 及测试 |
| §4.2 / §4.4 / §4.5 / §5 / §6.1 引擎两档结算、双焦点 warning、enter_key 复核、`focus_unconfirmed` 交付、恢复投影与冻结 | [internal/engine/act.go](../../../internal/engine/act.go)、[internal/engine/text_stage.go](../../../internal/engine/text_stage.go)、[internal/engine/text_submit.go](../../../internal/engine/text_submit.go)、[internal/engine/text_partial.go](../../../internal/engine/text_partial.go)、[internal/engine/text_focus_binding.go](../../../internal/engine/text_focus_binding.go)、[internal/engine/text_recovery.go](../../../internal/engine/text_recovery.go)、[internal/engine/retirement.go](../../../internal/engine/retirement.go)、[internal/engine/act_warnings.go](../../../internal/engine/act_warnings.go)、[internal/engine/ui_execution.go](../../../internal/engine/ui_execution.go)；删除 `internal/engine/text_source.go` 及其旧测试；新增/更新 [text_two_tier_test.go](../../../internal/engine/text_two_tier_test.go) 等引擎测试 |
| §4.6 / §6.1 客户端、MCP 投影、Skill 与主机探针 | [internal/client/](../../../internal/client/)、[internal/mcp/result_text.go](../../../internal/mcp/result_text.go)、[internal/mcp/schema.go](../../../internal/mcp/schema.go) 及测试、[skills/mobile-use/SKILL.md](../../../skills/mobile-use/SKILL.md)、[scripts/mcp-probe/](../../../scripts/mcp-probe/) |
| §8.2 隔离探针 App 与实机驱动 | [TextRedesignActivity.java](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/TextRedesignActivity.java)、[TextRedesignTargetActivity.java](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/TextRedesignTargetActivity.java)、[text_redesign_ids.xml](../../../android-control/test-target/app/src/main/res/values/text_redesign_ids.xml)、`android-control/test-target/app/src/main/AndroidManifest.xml`、[text_redesign_cases.py](../../../android-control/test-target/text_redesign_cases.py) |
| §6.5 正式文档与独立审计 | 11 份变更 `docs/*.md` 已同步；独立只读文档审计结论 `AUDIT CLEAN` |
| §8.1 / §8.2 验证 | 主代理执行 Android JVM/Vitest、非引擎 19 Go 包、引擎 1130 用例/16 组、`linux/arm64` 交叉构建、双清单核验、OnePlus `PKR110` 同签名覆盖安装、Windows 独立探针 `RESULT PASS` 与 11 组 `com.mobileuse.probe` 实机矩阵全部通过；记录见验证记录 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 探针目标页启动时序加固 | `TextRedesignTargetActivity.onCreate` 同步创建并强制布局目标 `EditText`、立即请求焦点；假框按钮仍延迟 `180ms` 在同 Task 内启动目标页，但附加 `FLAG_ACTIVITY_NO_ANIMATION`，避免焦点判稳在转场空根帧上提前收敛导致新 `O` 缺少目标输入框。不改变协议行为与场景语义。 |
| 探针非可编辑垫片点击计数 | 使用匿名 `View.onTouchEvent(ACTION_UP)` 累计 `non_editable_clicks`，替代未在该虚拟屏夹具中触发的 `OnClickListener`；仍是只读物理触摸计数，不伪造动作。 |
| 实机驱动解析增强 | 新 `O` 目标解析统一经 `inspect` 完整详细树（支持 delta 新观察），ADB 广播 JSON 引号容错，`status(P)` 保留已存储错误字段不抛异常，MCP 文本模式支持 `isError` 结果且成功结果不要求 `error.details`，partial 复核按本次启动的 ghost `ref` 断言。 |
| §8.1 `focus_unconfirmed` 交付期间异步 STOP 采帧竞态用例 | 未新增独立异步 STOP 采帧瞬间用例；交付终止复用同一终态权限判定与短锁提交闸门，已由现有终态/冻结与 STOP 测试及审查复核覆盖，审查侧确认无异议。 |
| 其他长期验证边界 | 实机结论严格限定在 `com.mobileuse.probe`，不外推到未实测第三方 App；依赖方 Agent 配置与 MCP 重连由用户处理。 |

---

## 附：本提案不改变的事项

- `POST /api/act` 中 `operation.type="text"` 的请求字段结构（`target`、`text`、`auto_submit`、`submit_ref`）与严格 JSON 校验规则不变，不新增请求参数。
- 静态准入阶段的密码框保护（`target_protected`）、`ref` 假框/非 `Editable` 零副作用拒绝（`target_not_editable`，保留原 `O`）、三步硬停定向绑定（包装壳/占位子/共位）与 `submit_ref` 写前预规划规则不变。
- `act` 认领后 `target_changed` 统一重验阶梯（Tier 1–5）与 `tap`/`long_press`/`scroll`/`swipe`/`key`/`double_tap`/`pinch` 的既有语义、重验与规划 warning 行为不变。
- 固定制品 `third_party/uiautomator/u2.jar` 及其 SHA-256 校验与遗留 `getTextOnDisplay`/`setTextOnDisplay` RPC 签名不变。
- 独立 `POST /v1/control/stop` 不校验普通 `contract_version` 的协议边界与 STOP 优先撤权机制不变。
- 日志白名单原则不变：不将用户输入正文、控件回读正文、占位符正文或树内容写入任何日志、错误或恢复账本。
- 依赖方 Agent 的客户端配置修改与 MCP 重连仍由用户自行处理。
