# 提案：重构 `act.text` 拒写交付、读回降级提交与 `submit` 单字段收口

状态：已实现（实现提交 `6894a4fe6ab4083b33699a0bda213cbf5cb6c933`，2026-12-30）。
实现与验证记录：[act-text-write-rejection-submit-unification.md](../../verification/act-text-write-rejection-submit-unification.md)。
基线提交：`55212787177d4c653e337b464954e3cd81a01273`（分支 `master`，`2026-12-30`）。
适用范围：`POST /api/act` 中 `kind="text"`（含 `ref` 与坐标 `{x, y}` 两条入口、只写与一次受控提交两条路径），经 `internal/httpapi`、`internal/client`、`internal/mcp`（含 `ServerInstructions`、`act` 工具描述与输入 Schema、`result v4` 文本投影与 JIT `note`）、`skills/mobile-use/SKILL.md`、`scripts/mcp-probe` 与 `eval/` 消费的整条文本输入链路，以及 `internal/engine` 对原生 Shizuku `setSourceText` 和遗留 `u2.jar` `setTextOnDisplay` 两条设备路径的统一结算。
影响范围：`internal/protocol/`（`requests.go`、`encode.go`、`warnings.go`、`argument_diagnostics.go`、`argument_relations.go`、`argument_rules.go` 及契约/诊断测试）、`internal/engine/`（`act.go`、`engine.go`、`text_submit.go`、`text_stage.go`、`text_partial.go`、`text_recovery.go`、`retirement.go`、`control_activity.go`、`preview_hud.go`、`settle.go`、`act_warnings.go` 及对应测试）、`internal/httpapi/`（测试）、`internal/client/`（测试）、`internal/mcp/`（`schema.go`、`result_text.go` 及 `catalog`/`schema`/`skill`/`warnings`/`result_parity`/`result_text`/`discovery` 等测试）、`skills/mobile-use/SKILL.md`、`scripts/mcp-probe/`（`catalog.go`、`checks.go`、`result_v4.go` 及对应测试）、`eval/`（`mobile_use_eval/paired.py`、`mobile_use_eval/scenarios.py` 及离线测试）、`android-control/test-target/`（`TextRedesignActivity.java`、`text_redesign_cases.py`）、`release/versions.json` 及生成常量、`docs/`、`README.md`、`README.zh-CN.md`。
契约（`/api/*` 字段与 `contract_version`）：改变（破坏性升级）。建议共同契约 `77 → 78`（同步 `release_version` `0.107.0 → 0.108.0`，`android_version_code` `113 → 114`）：
1. `/api/act` 与 MCP `act` 的 `text` 分支废除 `auto_submit` 与 `submit_ref`，合并为单一可选字符串字段 `submit`（省略为只写；允许 `"enter_key"` 或 `^n[1-9][0-9]*$`，≤64 字符；旧键 `auto_submit`/`submit_ref` 按未知字段返回 `422 invalid_request`）；
2. 控件拒绝写入（`CandidateCount==1 && Issued && !Accepted`）不再进入读回轮询、不再靠 `*value == expected` 判成功，统一返回 `409 text_result_uncertain`（`stage="write"`、`reason="write_rejected"`、`outcome="uncertain"`、`dispatch.write="dispatched"`、`candidate_count=1`），并在原会话有效且未超时时经 `ActTextWrite` 档判稳交付新 `ready O`（首次成功交付时省略 `recovery`）；
3. `accepted=true` 时的读回不符（`readback_mismatch`）与读回不可用（`readback_unavailable`）不再在 `stage=verify` 阻断提交，统一记入运行期 `warnings` 后继续进入提交阶段；废除 `stage=verify` 的 `409 text_submit_not_executed` 出口，按钮提交移除对输入框的二次读回校验，回车提交去掉内容全等门槛而保留前台/存活/持焦/焦点冲突安全门禁；
4. `Result.warnings[]` 上限由 `4` 放宽至 `5`，新增 `code="text_enter_newline"`（`stage="submit"`、`reason="newline_inserted"`，无长度、无 `refs`）及配套 MCP `result v4` JIT `note`，并同步更新 `text_prefix`/`text_readback` 的 `note` 措辞、`ServerInstructions`、`act` 工具描述、工具目录指纹与仓库 Skill。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：[requests.go](../../../internal/protocol/requests.go)、[encode.go](../../../internal/protocol/encode.go)、[warnings.go](../../../internal/protocol/warnings.go)、[argument_diagnostics.go](../../../internal/protocol/argument_diagnostics.go)、[argument_relations.go](../../../internal/protocol/argument_relations.go)、[argument_rules.go](../../../internal/protocol/argument_rules.go)、[act.go](../../../internal/engine/act.go)、[text_submit.go](../../../internal/engine/text_submit.go)、[text_stage.go](../../../internal/engine/text_stage.go)、[text_partial.go](../../../internal/engine/text_partial.go)、[text_recovery.go](../../../internal/engine/text_recovery.go)、[retirement.go](../../../internal/engine/retirement.go)、[schema.go](../../../internal/mcp/schema.go)、[result_text.go](../../../internal/mcp/result_text.go)、[SKILL.md](../../../skills/mobile-use/SKILL.md)、[catalog.go](../../../scripts/mcp-probe/catalog.go)、[checks.go](../../../scripts/mcp-probe/checks.go)、[result_v4.go](../../../scripts/mcp-probe/result_v4.go)、[TextRedesignActivity.java](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/TextRedesignActivity.java)、[versions.json](../../../release/versions.json)）。

---

## 0. 摘要

本次将 `act.text` 的三个同源痛点打包在一次契约升级内统一收口：
1. **堵住 `accepted=false` 空串假成功并即时交付现场**：取消 `accepted=false` 的 3 次无效读回轮询与 `*value == expected` 放行，统一报 `409 text_result_uncertain`（`stage=write`、`reason=write_rejected`），并参照 `focus_unconfirmed` 判稳交付新 `ready O`，免去调用方额外 `observe`；
2. **`accepted=true` 读回不符/不可用不再拒提交**：与纯写对齐，统一以运行期 warning 提示并继续进入提交阶段；按钮提交依赖自身新鲜帧安全重验，回车提交保留同前台与输入框存活/持焦/无双焦点冲突门禁；
3. **以单一可选 `submit` 替代 `auto_submit`+`submit_ref` 并补齐回车换行告警**：消除“省略 `submit_ref` 静默按回车”带来的多行框误用，并在 `enter_key` 后观察发现同源输入框插入换行时输出 `text_enter_newline` warning 与 JIT `note`。

明确不做：不静默降级为按键注入或剪贴板粘贴；不引入 `isMultiLine()` 硬阻断；不改动固定 `u2.jar` 与 Android Shizuku 读写 RPC；不改变控制端同步 `work.auto_submit`/`work.submit_target` 字段。

---

## 1. 问题

### 1.1 现象与代价

分诊结论：**三项问题均属现行规范的取舍（非单纯实现偏离）**，需经提案同步契约、引擎与调用方指引。

1. **控件拒绝 `ACTION_SET_TEXT`（`accepted=false`）时的空串假成功与非空误报**：
   - 2026-12-29 在 Xiaomi `24117RK2CC`（Android 16 / SDK 36，虚拟屏，控制 App `0.107.0`）上对 MT 管理器 `2.26.7`（`bin.mt.plus`）“跳转”路径输入框实测复现：该控件无障碍 `value` 恒为空串，且 `performAction(ACTION_SET_TEXT)` 返回 `false`（`issued=true, accepted=false`），但 `key=A`/`key=DEL` 正常生效。
   - **空串清空假成功（`P3030_629`）**：画面输入框内已有 `a`，执行 `act(kind="text", text="", auto_submit=false)` 后日志明确记录 `issued=true accepted=false`，引擎却直接返回 `result v4 ok`（`outcome=executed`），画面中 `a` 仍在；同类路径下若开了自动提交，还会进一步放行提交。
   - **非空写入误报与空转轮询（`P3030_634`）**：执行 `act(kind="text", text="abc", auto_submit=false)`，在 `accepted=false` 后引擎仍做 3 次只读轮询（约 `295ms`），最终返回 `409 text_result_uncertain`（`stage=verify`、`reason=readback_mismatch`、消息 `"目标输入框的完整内容与请求不一致"`），掩盖了底层控件明确拒写的事实，且未交付新 `ready O`，迫使调用方再多一次 `observe`。
2. **自动提交在 `accepted=true` 但读回不符/不可用时被频繁拦截成 `409 partial`**：
   - 现行两档结算仅对纯写放行 `executed + warning`，而对自动提交在写后验证和提交前复核两处均坚持精确读回相等，否则拦截为 `409 text_submit_not_executed`（`outcome=partial`）。
   - 面对应用自加工展示（例如小红书搜索框首写命中 `suspected_decorated_prefix`、二次覆盖写落入 `length_changed`、富文本空白归一化、以及写后瞬态读回不可用），引擎虽已确认写入获接受，仍频繁报错中断自动提交，迫使 Agent 额外再发起一轮 `act(tap)` 或 `observe` 并反复投诉。
3. **`auto_submit=true` 静默默认 `enter_key` 导致多行框误发回车且结果令人困惑**：
   - 现行接口将 `auto_submit=true` 省略 `submit_ref` 静默解释为 `"enter_key"`（派发 `KEYCODE_ENTER`）。LLM 看到布尔开关 `auto_submit=true` 往往误以为“自动完成提交”，在评论/发帖/聊天等多行编辑框中省略 `submit_ref`，导致注入回车键仅在正文插入一个 `\n`。
   - 由于 `input keyevent KEYCODE_ENTER` 正常退出返回终止回执，引擎报告 `result v4 ok`、`text_input write=executed submit=executed`，结果中既未指明发生了换行插入，也未区分“按了回车”与“应用已发送”，令调用方困惑为何 `executed` 后内容未发出反而多出换行符。

### 1.2 证据链

按四条独立代码通路逐一核对基线 `55212787177d4c653e337b464954e3cd81a01273`：

#### 通路 A：设备侧写入回执与空态归一化（原生 Shizuku 与遗留 `u2.jar`）
1. 原生来源路径：[ShizukuTextSources.java:217-219](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuTextSources.java#L217-L219) 调用 `node.performAction(ACTION_SET_TEXT, args)` 后固定写入 `issued=true`、`accepted=accepted`；写后采样 [ShizukuSourceRequest.java:84-93](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuSourceRequest.java#L84-L93) 将 `showing || rawText == null` 归一化为 `""`（为解决正常无 hint 空框 Markor `E11` 返回 `null`）。
2. 遗留非来源路径：[third_party/uiautomator/README.md:85-95](../../../third_party/uiautomator/README.md#L85-L95) 中固定 `u2.jar` 的 `setTextOnDisplay` 同样对唯一候选记 `issued=true`、单独返回 `accepted`，并在 `isShowingHintText()` 时把 `value` 归为 `""`。两条路径在 Go 侧汇聚到同一验证与结算逻辑。
3. 原始树换行保真：[ShizukuHierarchyXml.java:590](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java#L590) 将 `'\n'` 编码为 `&#10;`，经 Go XML 解析还原为原样 `'\n'` 存入 `device.RawNode.Text`；[ShizukuHierarchyDumper.java:537](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L537) 的 `attrs.text` 直接取 `node.getText()`（不含 `isShowingHintText()` 归空处理）。

#### 通路 B：引擎写后验证、`accepted=false` 结算与同类提交门禁
4. 空串假成功根因与同类核查：
   - [text_submit.go:33-41](../../../internal/engine/text_submit.go#L33-L41) 的 `readbackMatches` 在第 37 行先判断 `if *value == expected { return true }`，未检查 `writeAccepted`；第 40 行的 `writeAccepted && expected == "" && hintMatches` 仅约束了未归空的 hint 分支，却被第 37 行的 `"" == ""` 绕过；
   - [act.go:2585-2609](../../../internal/engine/act.go#L2585-L2609) 在 `verify.matched == true` 时不仅把纯写判为 `OutcomeExecuted`，在 `autoSubmit == true` 时还会提交 `write=executed` 并进入 `dispatchTextSubmitTap` / `dispatchTextEnterSubmit`；两处提交前复核（[text_submit.go:757](../../../internal/engine/text_submit.go#L757)、[#L762](../../../internal/engine/text_submit.go#L762)、[#L819](../../../internal/engine/text_submit.go#L819)、[#L946](../../../internal/engine/text_submit.go#L946)）均再次调用 `readbackMatches`，导致 `accepted=false` 且读回 `""` 时连自动提交也会被误放行。
5. `accepted=false` 是 `textVerifyError` 的唯一实际出口：
   - [act.go:2610-2625](../../../internal/engine/act.go#L2610-L2625) 中，凡 `result.Accepted == true` 均在第 2610 行进入两档分支（纯写 `executed + warning`，自动提交 `OutcomePartial` + `textSubmitVerifyError`）；
   - 第 2625 行的 `e.textVerifyError`（全仓唯一调用点，定义见 [text_submit.go:347-353](../../../internal/engine/text_submit.go#L347-L353)）只会在 `!result.Accepted && !verify.matched` 时到达，却仍经历最多 3 次轮询（[text_submit.go:14,161-232](../../../internal/engine/text_submit.go#L161-L232)）并输出 `stage=verify`、`reason=readback_mismatch|readback_unavailable` 与误导性文案 `"目标输入框的完整内容与请求不一致"`。
6. 现行规范与既有测试背书：
   - [docs/interface.md:632,645,650](../../../docs/interface.md#L632-L650) 明确写明了现行 `readbackMatches` 公式与 `accepted=false` 走 `verify/readback_*` 的规则；
   - [text_two_tier_test.go:73-75,269-314](../../../internal/engine/text_two_tier_test.go#L269-L314)、[text_write_evidence_test.go:267-316](../../../internal/engine/text_write_evidence_test.go#L267-L316) 与 [text_redesign_cases.py:792-824](../../../android-control/test-target/text_redesign_cases.py#L792-L824) 均锁定了旧行为。
7. 既有 `focus_unconfirmed` 现场交付模式与竞态注意点：
   - [act.go:585-587](../../../internal/engine/act.go#L585-L587)、[text_partial.go:276-421](../../../internal/engine/text_partial.go#L276-L421)、[text_recovery.go:47-51,170-177](../../../internal/engine/text_recovery.go#L47-L51) 与 [retirement.go:315-342](../../../internal/engine/retirement.go#L315-L342) 已建立完整的“有终止回执的 `uncertain` 终态判稳交付新 `ready O` + 首次省略 `recovery` + 重放/`status(P)` 退回 `observe(P, retired)` + STOP/工作期限冻结”样板；
   - 注意两点差异：① `isFocusUnconfirmedError`（[text_partial.go:293](../../../internal/engine/text_partial.go#L293)）写死了 `dispatch["focus"]=="dispatched"`，而 `write_rejected` 必须同时允许 `"not_attempted"`（已聚焦免点击快轨）与 `"dispatched"`；② `freezeTextLocked`（[retirement.go:339-341](../../../internal/engine/retirement.go#L339-L341)）在 `stage.failureKnown` 为真时无条件附 `candidate_count`，若 `write_rejected` 写入了 `failureKnown=true` 而未对 `CodeStopped` 隔离，后台 STOP 冻结会与前台 `finishTextWriteRejectedTerminal`（不附 `candidate_count`）出现竞态分叉。

#### 通路 C：自动提交两道读回闸门与后观察可用性
8. 自动提交在写后验证与提交前复核均存在内容全等阻断：
   - 写后验证：[act.go:2620-2624](../../../internal/engine/act.go#L2620-L2624) 对 `autoSubmit == true` 且 `!verify.matched` 直接返回 `OutcomePartial` + `textSubmitVerifyError`（[text_submit.go:668-671](../../../internal/engine/text_submit.go#L668-L671)）；
   - 提交前复核：`dispatchTextSubmitTap`（[text_submit.go:941-948](../../../internal/engine/text_submit.go#L941-L948)）在按钮重验通过后仍额外调一次 `GetTextOnDisplay` 并强求 `readbackMatches`；`dispatchTextEnterSubmit`（[text_submit.go:711-713,740-828,865](../../../internal/engine/text_submit.go#L740-L828)）按值接收 `bound textBinding`（遗留重绑成功后未回写 `bound`），且将存活/持焦检查与 `readbackMatches` 耦合在同一分支，遗留重绑 [text_submit.go:616](../../../internal/engine/text_submit.go#L616) 硬性按 `node.Text == text` 过滤；原生解码层 [source_text.go:100-102](../../../internal/android/source_text.go#L100-L102) 保证原生来源 `CandidateCount==1 && Focused==true` 时 `Value` 必非 `nil`，而遗留 `getTextOnDisplay` 仍可能返回 `CandidateCount==1 && Value==nil`。
9. 后观察天然在终态提交前产出：
   - [act.go:643-694](../../../internal/engine/act.go#L643-L694) 在 `OutcomeExecuted` 后已采集 `postObs`（含 `wait_for` 终帧或常规 `captureAndPublish`），随后在 `commitActWatchTerminal` 冻结终态前可基于 `postObs` 计算纯内存事实（如 `scroll` 在第 682–692 行推断 `effect`），并经 `recordOperationWarning` 写入终态 `op.Warnings`（[act_warnings.go:97-141](../../../internal/engine/act_warnings.go#L97-L141)），不增加设备 RPC。

#### 通路 D：请求契约、422 诊断、MCP 指引、Skill、探针、控制同步与离线评测
10. 请求解码、422 参数诊断与编码：
    - [requests.go:407-495,1190-1290](../../../internal/protocol/requests.go#L407-L495) 与 [encode.go:324,371-386,394,428,511,613](../../../internal/protocol/encode.go#L324-L386) 定义、校验与编码 `auto_submit` / `submit_ref` 并在非 `text` 分支拒收；HTTP（[httpapi/server.go:529](../../../internal/httpapi/server.go#L529)）与 MCP（[mcp/server.go:815](../../../internal/mcp/server.go#L815)）共用 `protocol.DecodeAct`；
    - 422 结构化参数诊断三件套 [argument_diagnostics.go:52,64](../../../internal/protocol/argument_diagnostics.go#L52-L64)、[argument_relations.go:26-28](../../../internal/protocol/argument_relations.go#L26-L28) 与 [argument_rules.go:105-106,287-297](../../../internal/protocol/argument_rules.go#L287-L297) 维护 `act` 的成员表、联动规则与 `submit_ref` 格式提示，必须同步切换为 `submit`，否则非法 `submit` 会被误诊为 `unknown_field`、退役旧键会被误诊为已知字段错误。
11. MCP 公开面、锁定摘要与 Skill：
    - `ServerInstructions`（[schema.go:59](../../../internal/mcp/schema.go#L59)）、`act` 工具描述（[schema.go:366](../../../internal/mcp/schema.go#L366)）、`kind` 说明（[schema.go:576](../../../internal/mcp/schema.go#L576)）、`auto_submit`/`submit_ref` 属性与 `if/then` 联动块（[schema.go:612-623,846-862](../../../internal/mcp/schema.go#L612-L623)）；[schema_test.go:94-95](../../../internal/mcp/schema_test.go#L94-L95) 约束发现层不暴露原始 warning code 名且遵守英文文案检查；
    - `result v4` 警告渲染与 JIT `note`（[result_text.go:374-412,566-592](../../../internal/mcp/result_text.go#L374-L412)），其中 `text_prefix` 与 `text_readback` 现行 `note` 文案均假设尚未提交（`"before any authorized submit"` / `"before submitting"`），放行自动提交后必须同步更新；
    - 仓库 Skill（[SKILL.md:19,43](../../../skills/mobile-use/SKILL.md#L19-L43)）明确提及 `auto_submit=false`、`auto_submit=true (or submit_ref)` 及 `Field readback warning`，必须同步适配（保持全英文）；
    - 多处锁定摘要/投影测试覆盖上述表面：[result_parity_test.go:703-705](../../../internal/mcp/result_parity_test.go#L703-L705)、[discovery_test.go:19-28](../../../internal/mcp/discovery_test.go#L19-L28)、[skill_test.go:74,144,181](../../../internal/mcp/skill_test.go#L74) 与 [test_discovery_projection.py:90,136,143](../../../eval/tests/test_discovery_projection.py#L90-L143)。
12. 探针、控制端同步、隔离夹具与评测套件：
    - `scripts/mcp-probe`：[catalog.go:152,179-215,241](../../../scripts/mcp-probe/catalog.go#L152-L215)、[checks.go:523-541](../../../scripts/mcp-probe/checks.go#L523-L541) 强校验 `auto_submit`/`submit_ref` 与 `if/then`；[result_v4.go:2288-2481](../../../scripts/mcp-probe/result_v4.go#L2288-L2481) 独立校验 `warnings` 枚举、4 条上限与 JIT `note` 秩表；
    - 控制端同步：[control_activity.go:284-361](../../../internal/engine/control_activity.go#L284-L361)、[ServiceClient.java:323-324](../../../android-control/app/src/main/java/com/mobileuse/vnext/ServiceClient.java#L323-L324) 与 [docs/control-protocol.md:99,128](../../../docs/control-protocol.md#L99) 仅把 `auto_submit` 作为控制 App 展示布尔摘要（“是否带提交”），可继续由新 `operation.ShouldSubmit()` 派生，无需改动控制协议或 App UI 展示；
    - 隔离测试夹具：[TextRedesignActivity.java:236-270](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/TextRedesignActivity.java#L236-L270) 中 `write_rejected_false` 目前只有预填 `"keep"` 且无障碍读回非空的 `editor_reject`、无提交按钮，`richtext_normalize` 也无提交按钮，实施实机闭环时需同步扩充夹具控件；
    - 离线评测：[eval/mobile_use_eval/paired.py:131-138](../../../eval/mobile_use_eval/paired.py#L131-L138)、[scenarios.py:532-551](../../../eval/mobile_use_eval/scenarios.py#L532-L551) 及对应 Python 离线测试仍引用 `auto_submit`/`submit_ref`，须同步迁移（`paired.py` 新 trace 按 `submit` 分类，同时保留旧 `operation.type` 历史 trace 回放分支兼容）。

### 1.3 为什么直觉会出错

1. **“把 `getText()==null` 或 `""` 全局改成 `readback_unavailable` 来防止空串假成功”**：Android 正常无 hint 的 `EditText` 清空后常返回 `getText()==null`（Markor `E11`），且已清空输入框再次幂等清空时写前写后都为 `""`。推翻 `null -> ""` 会直接把正常清空打回退；真正问题在于 `accepted=false` 不应凭读回相等确认成功。
2. **“`accepted=false` 说明没写进去，应该改判 `outcome=not_executed`”**：`performAction(ACTION_SET_TEXT)` 已被调用（`issued=true`、`dispatch.write="dispatched"`），Android 跨进程无障碍调用超时或部分自定义实现返回 `false` 不严格保证零副作用。改为 `not_executed` 会违反硬约束 8（事实分层）并诱导盲目重发；正确做法是保持 `outcome=uncertain`，并用 `stage=write, reason=write_rejected` 诚实表达“已派发但控件拒绝”，同时当场交付新 `ready O`。
3. **“把 `auto_submit=true` 放行 `readback_unavailable` 写成只删 `act.go:2620` 的 `return OutcomePartial`”**：不联动清理 `dispatchTextSubmitTap:941-948` 与 `dispatchTextEnterSubmit:757` 中的二次 `readbackMatches` 校验，所有前缀/改写/不可用样本仍会在 `stage=submit` 被拦成 `partial`；而若反过来把 `enter_key` 的存活/持焦/焦点冲突门禁也一并删掉，则会在输入框已销毁或弹窗抢焦时盲发 `ENTER`。
4. **“用 Android `AccessibilityNodeInfo.isMultiLine()` 直接硬拒绝 `enter_key`”**：Android `EditText` 默认 `maxLines=Integer.MAX_VALUE`，不少单行搜索框未显式声明 `singleLine=true` 也会报 `isMultiLine()==true`，一刀切硬拒会误杀正常搜索框。先用单字段 `submit` 消灭“省略即回车”的接口陷阱，再在后观察捕获真实换行插入告警，既无误杀又直击痛点。
5. **“把 `enter_key` 检测到多出 `\n` 后改判成 `outcome=partial` 或 `uncertain`”**：`KEYCODE_ENTER` 确实已派发并完成（可能还伴随其他 UI 副作用），不能用后观察推翻已提交的主动作 `executed`（硬约束 8）；以运行期 warning + JIT `note` 明确告知“回车插入了换行而非提交”才诚实无矛盾。

---

## 2. 目标与非目标

### 目标（均可判定）

1. **根治 `accepted=false` 假成功、无效轮询与缺失现场观察**：
   - `CandidateCount==1 && Issued && !Accepted` 在原生来源与遗留 `u2.jar` 两条路径下均跳过读回轮询（`GetTextOnDisplay` 调用次数为 `0`），永不判 `matched`、永不进入提交；
   - 返回 `409 text_result_uncertain`、`outcome="uncertain"`、`details={stage:"write", reason:"write_rejected", dispatch:{focus:..., write:"dispatched", submit:"not_attempted"}, candidate_count:1}`，无读回 warning；
   - 原会话仍有效且未超时时，经 `ActTextWrite` 档判稳采集并交付新 `ready O`（首次交付成功省略 `recovery`；失败、重放、`status(P)` 退回 `observe(P, retired)`；STOP 优先返回 `409 control_revoked`）。
2. **`accepted=true` 读回不符/不可用统一降级为 warning 并放行提交**：
   - 废除 `stage=verify` 的 `409 text_submit_not_executed`（`textSubmitVerifyError`）；`readback_mismatch` 与 `readback_unavailable` 仅作为运行期 `warnings` 出现；
   - 按钮提交（`submit="n..."`）取消对输入框的二次读回校验，只要同显示、同前台且按钮新鲜重验通过即执行一次点击，携带验证阶段 warning（若有）；
   - 回车提交（`submit="enter_key"`）取消内容全等校验，保留同前台、输入框仍唯一存活且持焦、无未消退双焦点冲突的目标安全门禁（若写后节点销毁/失焦/冲突仍在，继续在 `stage=submit` 返回 `409 text_submit_not_executed` / `partial`）。
3. **单一可选 `submit` 契约与 `enter_key` 换行插入告警**：
   - `/api/act` 与 MCP `act` 的 `text` 分支以可选 `submit`（`"enter_key"` 或 `^n[1-9][0-9]*$`）替代 `auto_submit` + `submit_ref`；省略为只写，携带旧键返回 `422 invalid_request`；
   - `submit="enter_key"` 在 `outcome="executed"` 且后观察可用时，零额外设备 RPC 检测同源输入框是否新增单个换行符；命中时记录 `warning(code="text_enter_newline", stage="submit", reason="newline_inserted")` 并输出配套 MCP `result v4` JIT `note`；
   - 同步更新 `ServerInstructions`、`act` 工具描述与 Schema、`result v4` 既有 `text_prefix`/`text_readback` 的 `note` 文案、`skills/mobile-use/SKILL.md`、目录指纹、`scripts/mcp-probe`、`eval/` 与正式文档。

### 非目标

- 不静默降级为逐字按键注入、剪贴板粘贴或 IME 注入。
- 不引入 `isMultiLine()` 或 `ACTION_IME_ENTER` 硬拦截，不修改公开树 `Node` 字段或 `tree v8` 格式。
- 不修改 `third_party/uiautomator/u2.jar` 及其固定补丁，不修改 `android-control` 的 Shizuku 文本 RPC 或控制 App 同步协议（`work.auto_submit`/`work.submit_target` 保持原样）。
- 不修改 `accepted=true` 时的 `isShowingHintText() || getText()==null -> ""` 归一化、`hintMatchesText` 判空与 `suspected_decorated_prefix` 诊断逻辑。
- 不新增 `text_input` 字段（保持 `{write, submit}` 两键，只写省略）；不把任何用户输入或读回正文写入错误、警告、日志、账本或清单（硬约束 10）。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 什么都不做** | 维持现状 | 0 开发成本 | MT 管理器空串假成功与非空 `readback_mismatch` 持续存在；小红书覆盖写等自动提交持续被 `409 partial` 阻断；Agent 持续省略 `submit_ref` 往评论框插换行 |
| **R2 局部最小修补** | 仅对空串要求 `writeAccepted`；仅放行 `suspected_decorated_prefix`+`whitespace_normalized`；保留 `auto_submit`+`submit_ref` 但改 `submit_ref` 必填 | 改动面略小于 R3，但仍须改契约和探针 | 非空 `accepted=false` 仍白跑 3 次轮询且无新 `O`；小红书二次覆盖写（`length_changed`）与 `readback_unavailable` 仍拒提交；保留易误解的 `auto_submit` 布尔字段名；`enter_key` 插入换行仍无告警 |
| **R3 打包统一收口（选定）** | `accepted=false` 统一跳过轮询报 `write/write_rejected` 并判稳交付新 `ready O`（方向 A）+ `accepted=true` 验证不符/不可用一律 warning 放行提交（2C，按钮靠自身重验，回车留存活/持焦/无冲突门禁）+ 单字段 `submit` 替代 `auto_submit`+`submit_ref`（3B）+ 后观察 `enter_key` 换行告警与 JIT `note`（3C） | 一次性破坏性契约升级（`77 → 78`），需同步协议、引擎、MCP、探针、Skill、评测脚本与文档并做完整发布 | ① 极罕见控件返回 `accepted=false` 却实际写入非空文本时会保守判 `uncertain`（但已附新 `ready O`，Agent 可直接核对）；② 控件返回 `accepted=true` 却静默截断/拼错或写后不可读时，带 `submit` 的调用会继续执行提交并附 warning（高后果操作仍须先只写核对再提交）；③ `enter_key` 换行检测依赖后观察同源读回，无障碍文本恒为空或后观察失败时无法检测 |

**选择理由**：用户已确认方向 A + 2C + 3B + 3C，即 **R3**。三条改动共享同一套 `act.text` 请求、验证、提交、警告和交付链路，合并在一次契约升级内彻底理顺状态机（删除冗余 `auto_submit` 开关、删除 `if/then` Schema 联动、删除 `stage=verify` 的 `409 partial` 出口），长期维护成本反而更低。

---

## 4. 判据

### 4.1 统一提交参数 `submit`（3B）

1. **线协议与 JSON Schema**：
   - `kind == "text"` 仅接受 `target`、`text` 与可选 `submit`（另受顶层 `reference`/`image`/`wait_for`/`watch` 公共约束）。
   - `submit` 省略：只写请求（`ShouldSubmit() == false`），响应永不输出 `text_input`，收敛档位沿用 `ActTextWrite`。
   - `submit` 出现：必须为非空字符串，长度 `1..64`，精确匹配 `^(enter_key|n[1-9][0-9]*)$`（无默认值，拒绝大小写变体、前后空白、前导零、显式 `null` 与非字符串）；`ShouldSubmit() == true`，响应发布 `text_input`，收敛档位为 `Act`。
   - 携带已废除字段 `auto_submit`、`submit_ref`、`press_enter`，或在非 `text` 动作携带 `submit`，一律在静态接入阶段返回 `422 invalid_request`（保留原 `O`）。
   - `submit == "n..."` 时，认领前仍经 `planTextSubmitRef` 走完整 `tap` 静态规划器（等效 `bubble=true`，仅豁免写前 `enabled=false`）；失败保留原 `O`。
2. **控制端同步投影保持不变**：
   - [control_activity.go](../../../internal/engine/control_activity.go#L284-L326) 中 `activity.AutoSubmit` 由 `operation.ShouldSubmit()` 赋值，`activity.SubmitTarget` 在 `operation.IsSubmitTap()` 时取按钮短标签；Android 控制 App 与 [docs/control-protocol.md](../../../docs/control-protocol.md) 的 `work` 结构不变。

### 4.2 `accepted=false` 写入拒绝门禁与现场交付（方向 A）

1. **触发条件（全部成立）**：
   - `SetTextOnDisplay` 返回 `Receipt == device.DispatchTerminated && err == nil`；
   - `CandidateCount == 1 && Issued == true && !Accepted`（原生 `setSourceText` 与遗留 `setTextOnDisplay` 同口径）。
2. **统一禁止确认与零轮询**：
   - 直接终止，**不调用 `verifyTextWriteReadback`**（`GetTextOnDisplay` 调用次数固定为 `0`），不推进到 `stage=verify`，绝不进入任何提交路径。
   - 纵深防御：[readbackMatches](../../../internal/engine/text_submit.go#L33-L41) 改为要求 `writeAccepted && value != nil && (*value == expected || (expected == "" && hintMatches))`，确保任何调用方都无法在 `writeAccepted == false` 时将写入判为吻合。
3. **错误形状与事实分层**：
   - HTTP `409`，`outcome="uncertain"`，`error.code="text_result_uncertain"`；
   - `error.details` 固定为最小统一四键：`{"stage":"write","reason":"write_rejected","dispatch":{"focus":"...","write":"dispatched","submit":"not_attempted"},"candidate_count":1}`（不新增单分支专用的 `accepted` 布尔键）；
   - 受控静态中文 `message`：`"目标控件拒绝了文本写入，结果无法确认；若已返回新 ready O 请先核对现场，勿盲目重复写入，必要时改用按键等受控方式"`；
   - 仅在带 `submit` 时发布 `text_input: {"write":"uncertain","submit":"not_executed"}`，只写省略；不记录读回 warning（若聚焦阶段已有规划/双焦点 warning 则按既有 `uncertain` 终态规则保留）。
4. **判稳交付与 `recovery` 投影（与 `focus_unconfirmed` 同构）**：
   - 入口先在短锁内通过 `commitTextWriteRejected` 校验原工作授权并记录 `currentStage=write`、`failureReason=write_rejected`、`failureCount=1`、`failureKnown=true`；若授权已失立即走 `409 control_revoked`。
   - 调用 `clearDispatchUnknown(work)`（`SetTextOnDisplay` 已获终止回执，无未知在途原语）；若原会话有效、未 STOP 且未超工作期限，将 `work.SettleAnchor` 锚定在 `SetTextOnDisplay` 返回时刻 `writeEndedAt`，按 `e.actSettlePolicy(settleActionTextWrite)` 执行一次 `captureAndPublishWithOptions(..., req.Image, "act", nil, obs, &policy, false)`。
   - 首次响应交付成功（`deliveredReadyObservation(public)` 且 `textDeliveryReadyLocked` 通过）：附带新 `ready observation`、置 `op.Delivered = true`，且在无 Priority 1–6 实时阻塞时**省略 `recovery`**；交付失败（含 `image=true` 失败占位观察）显式丢弃 `public`，保持 `recovery: observe(P, retired)`。
   - 重复 `P`、`status(P)` 不附带 `observation`，稳定投影 `observe(P, retired)`（受实时阻塞覆盖）。
   - 交付期间若遇 STOP/撤权：拒绝发布迟到帧，统一返回 `409 control_revoked`（`stage=write`、`reason=authorization_revoked`、`outcome=uncertain`，**不附 `candidate_count`**——前台 `finishTextWriteRejectedTerminal` 与后台 `freezeTextLocked` 口径一致）；若原会话仍有效仅工作预算耗尽：不附带观察，保留 `409 text_result_uncertain`（`stage=write`、`reason=write_rejected`、`candidate_count=1`、`outcome=uncertain`）与 `observe(P, retired)`。
   - 属于 `outcome=uncertain`，不触发 `act.wait_for` 与 `act_watch`。

### 4.3 `accepted=true` 读回降级为 warning 并放行提交（2C）

1. **写后轻量读回保留**：
   - `CandidateCount==1 && Issued && Accepted` 时继续执行 `verifyTextWriteReadback`（即时检查 + 最多 3 次只读短轮询 `40/80/150ms`、总预算 `1000ms`），保留对异步收敛的零 warning 确认以及对所有不符/不可用原因的精确归类（`cleared_non_empty`/`suspected_decorated_prefix`/`whitespace_normalized`/`length_changed`/`content_changed` 与 `node_stale`/`readback_timeout`/`readback_failed`）。
   - 轮询期间若原工作撤权或工作期限耗尽（`verify.apiErr != nil`），立即按原规则终止为 `OutcomeUncertain`（`control_revoked` 或 `text_result_uncertain(stage=verify, reason=deadline_exceeded)`），绝不进入提交。
2. **两档统一结算（取消 `stage=verify` 拒提交出口）**：
   - 只要 `verify.apiErr == nil`：若 `!verify.matched`，记录 `verify.warning()`（`text_readback_mismatch` 或 `text_readback_unavailable`）；随后调用 `commitTextWrite(work, op, hasSubmit)` 将 `write` 提交为 `executed`（`hasSubmit==true` 时在同一短锁推进 `currentStage=submit`）。
   - `!hasSubmit`（只写）：返回 `OutcomeExecuted` + 后观察（+ 读回 warning 若有）。
   - `hasSubmit`（带 `submit`）：一律进入对应提交阶段，**不再**因读回不符或不可用提前在 `stage=verify` 返回 `OutcomePartial`。
3. **提交前安全门禁（按钮与回车各自守住目标归属，不复查全文相等）**：
   - **`submit="n..."`（`dispatchTextSubmitTap`）**：
     - 保留完整新鲜帧采集、显示代次与几何校验、前台任务一致校验与按钮重验（`revalidateSubmitTapFrame`，最多 2 帧 / `150ms` 复采以兼容写后按钮启用与键盘动画）。
     - **移除** [text_submit.go:941-948](../../../internal/engine/text_submit.go#L941-L948) 对输入框的二次 `GetTextOnDisplay` + `readbackMatches` 校验。按钮自身新鲜重验通过即派发唯一一次安全点击；按钮失效/禁用/被遮挡/前台变化仍返回 `OutcomePartial`（`409 text_submit_not_executed`、`stage=submit`、原 `submit_*` 原因 + 新 `ready O` + 已记录的读回 warning）。
   - **`submit="enter_key"`（`dispatchTextEnterSubmit`）**：
     - 保留前台任务核对（`sameTextTaskContext`）、一次只读 `GetTextOnDisplay` 目标存活与焦点核对，以及 `bound.focusConflict` 时的整树双焦点消退复核；函数改为接收指针 `*textBinding`（与 `verifyTextWriteReadback` 一致），以便遗留重绑回写 `bound` 给后续冲突复核与 §4.4 换行检测复用。
     - **移除** `readbackMatches` 内容全等阻断：
       - 原生来源路径（`bound.raw.TextSource != ""`）：要求 `readErr == nil && read.CandidateCount == 1 && read.Focused == true`（节点销毁 `CandidateCount==0`、读取出错或写后失焦仍在 `stage=submit` 返回 `OutcomePartial / submit_target_unconfirmed`，防止输入框消失或失焦时盲按回车）；顺带保存 `read.Value` 供 §4.4 换行检测使用。
       - 遗留无来源路径（`bound.raw.TextSource == ""`）：要求 `readErr == nil && read.CandidateCount == 1`（`u2.jar` 内部已校验 `isFocused()`）；遇到 `CandidateCount == 0` 时保留 1 次写后只读重绑并回写 `bound.raw, bound.capture = rebound, &afterWrite`，对具备唯一稳定锚点（`resource`/`description` 写前写后均唯一）的框允许忽略文本相等按锚点+安全焦点+兼容几何重绑，无锚点框仍保持原全文唯一约束以防同名框串绑；重绑成功后同样保存 `read2.Value` 供 §4.4 使用。
       - **晚发读回 warning 对称补记**：两条路径在最终读取通过且 **`verify.matched == true`**（保证同一响应绝不同时出现 `text_readback_mismatch` 与 `text_readback_unavailable`）时，用 `readbackMatches(text, finalRead.Value, finalRead.HintMatchesText, true)` 复核该次读回：若不吻合，当 `finalRead.Value != nil` 时复用 `classifyWriteMismatch(text, *finalRead.Value, before)` 补记 `text_readback_mismatch`（固定 `Stage=verify`）；当 `finalRead.Value == nil`（仅遗留路径可能发生）时补记 `text_readback_unavailable(reason=readback_failed, Stage=verify)`。若 `verify` 阶段已记录过读回 warning 则不覆盖也不叠记第二种。
       - 双焦点冲突复核（`bound.focusConflict == true`）：新帧中 `focusedSubmitTarget` 仅校验同源/重绑目标仍安全聚焦且 `conflictingTextFocus == false`（遗留有唯一稳定锚点框忽略文本相等，无锚点框仍保持全文相等以防串绑）；冲突未消退仍返回 `OutcomePartial / submit_context_unconfirmed`。

#### 更新后的结算总表（对比现行 [docs/interface.md:632](../../../docs/interface.md#L632)）

| 写入回执与读回状态 | 只写（省略 `submit`） | 带提交（`submit="n..."` / `"enter_key"`） |
| --- | --- | --- |
| 传输未知 / 回执畸形 / `CandidateCount==1 && !Issued` | `outcome=uncertain`，`409 text_result_uncertain`（`stage=write`、`reason=receipt_unknown\|rpc_result_invalid`），无后观察 | 同左，附 `text_input:{write:uncertain,submit:not_executed}` |
| `CandidateCount != 1 && !Issued` | `dispatch.write=not_dispatched`，`409 text_target_uncertain`（`stage=write`、`reason=no_unique_target`），无后观察 | 同左，附 `text_input:{write:not_executed,submit:not_executed}` |
| `CandidateCount==1 && Issued && !Accepted` | **`outcome=uncertain`**，`409 text_result_uncertain`（`stage=write`、`reason=write_rejected`、`candidate_count=1`），0 次轮询，**判稳交付新 `ready O`**（成功省略 `recovery`），无读回 warning | 同左，附 `text_input:{write:uncertain,submit:not_executed}`，绝不提交 |
| `Issued && Accepted` 且 `verify.matched == true` | `outcome=executed` + 后观察（无读回 warning） | 进入提交前安全复核 → 通过则至多派发 1 次提交 → `outcome=executed` + 后观察（`enter_key` 按 §4.4 检测换行）；复核失败/未派发 → `outcome=partial`（`stage=submit`）+ 新 `ready O` |
| `Issued && Accepted` 且读回不符或不可用 | `outcome=executed` + 后观察 + `warning(text_readback_mismatch\|unavailable)` | 记录 `warning(text_readback_mismatch\|unavailable)` 并**进入提交前安全复核** → 按钮重验通过或回车存活持焦无冲突通过则派发提交 → **`outcome=executed`** + 后观察 + 该 warning（及可能叠加的 `text_enter_newline`）；提交前安全复核失败 → **`outcome=partial`**（`stage=submit`）+ 新 `ready O` + 该 warning |

### 4.4 `enter_key` 后观察换行插入检测与告警（3C）

1. **触发条件（全部成立，零额外设备 RPC，纯内存判定）**：
   - `operation.Type == "text"` 且 `operation.IsSubmitEnter()`（`submit == "enter_key"`）；
   - `outcome == OutcomeExecuted`（写与回车均已确认执行）且后观察采集成功（`postErr == nil`、`postObs != nil`、`postObs.Projection != nil && postObs.Projection.Capture != nil`）；
   - 后观察与原观察同显示、同前台任务（`sameTextTaskContext(obs.Foreground, postCapture.Foreground)` 且 `postCapture.Display.ID == session.Display.ID`）；
   - 在 `postCapture` 中唯一命中本次写入的同一非密码输入框：
     - 原生来源路径：`uniqueTextSource(postCapture, bound.raw)` 返回唯一节点 `afterNode`，且 `afterNode.TextSet && afterNode.HasPassword && !afterNode.Password`；
     - 遗留无来源路径：仅在写前写后均存在唯一稳定锚点（`resource` 或 `description`）且同包/同类/同屏、几何满足 `textWriteGeometryCompatible(bound.raw.Bounds, n.Bounds) || expandedTextGeometry(bound.raw.Bounds, n.Bounds)`（覆盖多行框插入换行后竖向扩高且伴随软键盘位移）、唯一命中非密码可编辑节点且 `TextSet` 时判定，其余跳过不猜测；
     - 注：层级 XML 的 `RawNode.Text` 直接来自 `AccessibilityNodeInfo.getText()`，不做 `isShowingHintText()` 归空，因此空串/提示态框若 `getText()` 返回非空提示文案且未发生单换行增量，不会误报；若控件隐藏 `\n` 则不猜测。
   - **单一换行插入判据 `singleNewlineInserted(before, after string) bool`**：
     - 基线 `before` 优先取 `dispatchTextEnterSubmit` 派发回车前刚读到的 `*preEnterValue`（若有）；若 `preEnterValue == nil` 且 `verify.matched == true`，退回使用 `operation.Text`；若两者均不可用则跳过不猜测。
     - 记 `after = afterNode.Text`，`diff = len(after) - len(before)`：
       - `diff == 1`：计算 `before` 与 `after` 的最长公共字节前缀 `lcp`，当且仅当 `after[lcp] == '\n' && after[lcp+1:] == before[lcp:]` 为真；
       - `diff == 2`：计算 `lcp`，当且仅当 `(after[lcp:lcp+2] == "\r\n" && after[lcp+2:] == before[lcp:]) || (lcp >= 1 && after[lcp-1:lcp+1] == "\r\n" && after[lcp+1:] == before[lcp-1:])` 为真；
       - 其余情况一律返回 `false`。
2. **输出与不变式**：
   - 保持 `outcome="executed"` 与 `text_input={"write":"executed","submit":"executed"}` 不变（绝不用后观察改判已派发的回车，遵守硬约束 8）。
   - 在 `commitActWatchTerminal` 提交终态前通过 `recordOperationWarning` 追加一条受控 warning：
     - `code="text_enter_newline"`、`stage="submit"`、`reason="newline_inserted"`（省略 `expected_len`/`actual_len`/`refs`）。
   - 首次响应、重复 `P` 与终态 `status(P)` 共享同一份终态 `warnings` 快照；若后观察失败或期间撤权则不产生该 warning。
   - **受控 `WarningView` 扩展**：`MaxWarnings` 由 `4` 增至 `5`（容纳最多 2 条规划 warning + `text_focus_conflict` + `text_readback_*` + `text_enter_newline`），避免高价值提交告警被截断。

---

## 5. 算法

### 5.1 全景伪代码

```text
Act(ctx, agent, P, req{kind="text"}):
  [1. 严格接入与静态准入 (纯内存，零设备 I/O)]
    protocol.DecodeAct:
      拒绝 auto_submit / submit_ref / press_enter（422 invalid_request）
      校验可选 submit ∈ {"enter_key"} ∪ /^n[1-9][0-9]*$/（≤64 字符）
    staticActContentCheck:
      校验 target（ref 合法 EditText/定向绑定/protected=false 或坐标屏内/窗口门禁）
      若 submit 为 "n..." → planTextSubmitRef（允许写前 disabled）

  [2. 取得工作位 + O 单向 ready→claimed + 认领后重验 + 聚焦绑定]
    与现行逻辑一致（含 focus_unconfirmed 判稳交付新 O 与 text_focus_conflict 告警）

  [3. 单次全文覆盖写入]
    setTextStage(write) → beginUIDispatchStage("text", "write")
    res, err := dev.SetTextOnDisplay(work.Ctx, target, operation.Text)
    writeEndedAt := time.Now()
    recordUIReceipt(work, res.Receipt)
    if res.Receipt == DispatchNotDispatched → failureOutcome, 503 dispatch_not_sent
    if res.Receipt != DispatchTerminated || err != nil → uncertain, 409 receipt_unknown|rpc_result_invalid
    if res.CandidateCount != 1:
      if res.Issued || res.Accepted || res.Value != nil → uncertain, 409 rpc_result_invalid
      setTextWriteNotDispatched() → failureOutcome, 409 no_unique_target
    if !res.Issued → uncertain, 409 rpc_result_invalid

    if !res.Accepted:
      # 方向 A：0 次读回轮询，保持 stage=write
      if !commitTextWriteRejected(work, op, 1) → return uncertain, 409 control_revoked(stage=write)
      return OutcomeUncertain, writeEndedAt, writeRejectedErr
      # 外层 Act() 在 dispatchText 返回且写 HUD defer 结束后，识别 isWriteRejectedError，
      # 调用 finishTextWriteRejected(work, op, session, obs, writeEndedAt, writeRejectedErr, req.Image)
      # （clearDispatchUnknown → ActTextWrite 判稳交付新 ready O）

  [4. 写后轻量读回 (仅 Accepted==true 到达)]
    if !noteTextWriteDispatched(work, op) → uncertain, 409 control_revoked
    verify := verifyTextWriteReadback(work, op, session, obs, &bound, operation.Text, res)
    if verify.apiErr != nil → uncertain, verify.apiErr  # STOP 或工作期限到期
    if !verify.matched:
      recordOperationWarning(work, op, *verify.warning())
    if !commitTextWrite(work, op, operation.ShouldSubmit()) → uncertain, postWriteAuthorityError
    if !operation.ShouldSubmit():
      return OutcomeExecuted  # 走常规 ActTextWrite 后观察

  [5. 受控提交 (仅 Accepted==true && ShouldSubmit()==true 到达)]
    finishWorkHud(write, succeeded)
    if operation.IsSubmitTap():
      # 抓新帧 → 核显示/前台 → revalidateSubmitTapFrame（至多 2 帧/150ms）
      # 移除输入框二次 GetTextOnDisplay 校验
      # 通过 → 派发 1 次点击；失败 → OutcomePartial(stage=submit) + 新 ready O
    else: # submit == "enter_key"
      # 核前台 → GetTextOnDisplay 核存活与 Focused（不再要求 readbackMatches；遗留重绑回写 *bound）
      # 记 preEnterValue；若 verify.matched==true 而此时读回不吻合/缺值，按 §4.3 对称补记 warning
      # 若 bound.focusConflict → 抓新帧复核目标聚焦且冲突已消退
      # 通过 → 派发 1 次 ENTER；失败 → OutcomePartial(stage=submit) + 新 ready O

  [6. 后观察与 enter_key 换行插入检测 (仅 OutcomeExecuted 到达)]
    采集 postObs（captureActWait 或 captureAndPublish）
    若 postErr == nil && operation.IsSubmitEnter() &&
       detectTextEnterNewline(obs, bound, preEnterValue, verifyMatched, operation.Text, postObs):
      recordOperationWarning(work, op, WarningView{
        Code: "text_enter_newline", Stage: "submit", Reason: "newline_inserted",
      })
    commitActWatchTerminal(work, op, result, "finished", burst)
```

### 5.2 撤销、超时、预算耗尽与交付边界

| 边界场景 | 确定行为 |
| --- | --- |
| `accepted=false` 后进入 `finishTextWriteRejected`，期间发生 STOP/撤权 | 拒绝发布迟到帧，`outcome=uncertain`，`409 control_revoked`（`stage=write`、`reason=authorization_revoked`，**不附 `candidate_count`**），无观察、`recovery: end/status(P, revoked)` |
| `accepted=false` 交付期间原会话仍活但工作期限到期（含 `freezeTextLocked` 后台冻结） | 不发布观察，保留 `409 text_result_uncertain`（`stage=write`、`reason=write_rejected`、`candidate_count=1`、`outcome=uncertain`）与 `observe(P, retired)` |
| `accepted=false` 交付采帧失败或门禁拒绝（含 `image=true` 产出的 `failed` 占位观察） | 丢弃占位观察（`result.Observation = nil`），保留 `409 text_result_uncertain(write/write_rejected)` 与 `observe(P, retired)` |
| `accepted=false` 交付成功后的重复 `P` / `status(P)` | 省略 `observation`，按实时 live projection 返回 `observe(P, retired)`（受 Priority 1–6 阻塞覆盖） |
| `accepted=true` 轮询期间发生 STOP 或工作期限到期 | `verify.apiErr != nil`，不提交 `write=executed`，不进入提交；STOP 返回 `409 control_revoked`，期限到期返回 `409 text_result_uncertain(stage=verify, reason=deadline_exceeded)` |
| `accepted=true` 读回不符/不可用后进入提交，但提交前复核失败（按钮消失/禁用/遮挡、回车失焦/节点销毁/双焦点未消退、前台切换） | 保留已记录的读回 warning，`write=executed`、`submit=not_executed`，返回 `OutcomePartial`、`409 text_submit_not_executed`（`stage=submit`）+ 现场交付新 `ready O` |
| `enter_key` 已确认 `executed`，但后观察失败、被撤权或同源输入框不可读 | 保持 `OutcomeExecuted`，不输出 `text_enter_newline` warning（不猜测） |

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| [internal/protocol/requests.go](../../../internal/protocol/requests.go)、[encode.go](../../../internal/protocol/encode.go) | `Operation` 用 `Submit string` / `HasSubmit bool` 替代 `AutoSubmit` / `HasAutoSubmit` / `SubmitRef` / `HasSubmitRef`，常量更名为 `MaxSubmitLen = 64`、`SubmitEnterKey = "enter_key"`；`ValidateEffectiveDefaults`、`ShouldSubmit()`、`EffectiveSubmit()`、`IsSubmitTap()`、`IsSubmitEnter()` 与 `encodeOperation` 统一按 `o.HasSubmit || o.Submit != ""` 判定 presence，全部分支（`tap`/`long_press`/`text`/`swipe`/`scroll`/`key`/`double_tap`/`pinch` 含 `encode.go:324,371-386,394,428,511,613`）拒绝越界携带；解码拒绝 `auto_submit` 与 `submit_ref` 并严格校验 `submit`；同步单测 |
| [internal/protocol/argument_diagnostics.go](../../../internal/protocol/argument_diagnostics.go)、[argument_relations.go](../../../internal/protocol/argument_relations.go)、[argument_rules.go](../../../internal/protocol/argument_rules.go) | 更新 `argumentMembers["act"]` 与 `actionMembers["text"]` 为 `"submit": "string"` 并移除 `auto_submit`/`submit_ref`；删除 `argument_relations.go:26-28` 联动规则；将 `argument_rules.go:105-106,287-297` 切换为 `case "submit":` 并复用 `MaxSubmitLen`/`checkSubmit`；同步 `argument_diagnostics_test.go` |
| [internal/protocol/warnings.go](../../../internal/protocol/warnings.go) | `MaxWarnings` 从 `4` 升为 `5`；`ValidWarnings` 新增 `"text_enter_newline"`（`stage="submit"`、`reason="newline_inserted"`、无长度无 `refs`）；同步单测 |
| [internal/engine/text_stage.go](../../../internal/engine/text_stage.go)、[engine.go](../../../internal/engine/engine.go) | 新增常量 `textReasonWriteRejected = "write_rejected"`；新增 `commitTextWriteRejected` 在短锁内校验授权并记录 `currentStage=write`、`failureReason=write_rejected`、`failureCount=1`、`failureKnown=true`；移除不再作为公开错误原因的 `textReasonReadbackMismatch` / `textReasonReadbackUnavailable`（`engine.text.verify` 日志的通用原因字符串保留在 `text_submit.go` 内部）；核对 `engine.go:745-747` 的 `TextStageAutoSubmit` 仍准确表达 `ShouldSubmit()` |
| [internal/engine/act.go](../../../internal/engine/act.go) | 第 217、229 行（`TextStageAutoSubmit` 与视觉采样门禁）切至 `operation.ShouldSubmit()`；调整 `dispatchText` 返回内部结构携带 `actionEndedAt` 与 `enterCheck`；`!result.Accepted` 时走 `commitTextWriteRejected` 返回后，由外层 `Act()` 在写 HUD `defer` 完成后调用 `finishTextWriteRejected`；`result.Accepted` 时无论 `verify.matched` 与否均记录 warning（若未吻合）、提交 `write=executed` 并按 `ShouldSubmit()` 进入提交；`OutcomeExecuted` 后观察完成后调用 `detectTextEnterNewline` 并按需记录 `text_enter_newline` warning |
| [internal/engine/text_submit.go](../../../internal/engine/text_submit.go) | `readbackMatches` 顶部强制要求 `writeAccepted`；删除 `textVerifyError` 与 `textSubmitVerifyError`；`dispatchTextSubmitTap` 删除输入框二次 `GetTextOnDisplay` 校验；`dispatchTextEnterSubmit` 改接 `*textBinding`、去掉内容全等门槛、遗留重绑回写 `bound`、保留前台/存活/持焦/冲突复核、按 §4.3 对称补记晚发读回 warning 并返回 `preEnterValue`；补充 `singleNewlineInserted` 与 `detectTextEnterNewline`（遗留几何支持 `textWriteGeometryCompatible || expandedTextGeometry`）；`logTextVerify` 在 `outcome.writeAccepted` 分支统一记 `outcome=executed` 并继续输出日志级通用原因 `readback_mismatch`/`readback_unavailable`（不泄露细分/正文） |
| [internal/engine/text_partial.go](../../../internal/engine/text_partial.go)、[text_recovery.go](../../../internal/engine/text_recovery.go)、[retirement.go](../../../internal/engine/retirement.go) | 新增 `isWriteRejectedError`（同时允许 `dispatch.focus` 为 `"not_attempted"` 或 `"dispatched"`）、`writeRejectedOutcome`、`finishTextWriteRejected` 与 `finishTextWriteRejectedTerminal`（使用 `ActTextWrite` 档判稳，其余规则与 `focus_unconfirmed` 严格对齐）；`applyLiveTextRecoveryLocked` 将 `writeRejectedOutcome(op)` 纳入首响交付校验与 `recovery` 省略条件；`freezeTextLocked` 在活会话工作到期且 `stage=write && failureReason=write_rejected` 时保留 `write_rejected` 错误，且 `retirement.go:339` 仅在 `stage.failureKnown && code != protocol.CodeStopped` 时附 `candidate_count` |
| [internal/engine/control_activity.go](../../../internal/engine/control_activity.go)、[preview_hud.go](../../../internal/engine/preview_hud.go)、[settle.go](../../../internal/engine/settle.go) | 将 `EffectiveAutoSubmit()` / `EffectiveSubmitRef()` / `SubmitRefEnterKey` 切换为 `ShouldSubmit()` / `EffectiveSubmit()` / `SubmitEnterKey`；控制同步输出的 `work.auto_submit` 与 `work.submit_target` 线格式保持不变 |
| [internal/mcp/schema.go](../../../internal/mcp/schema.go) | 更新 `callerGuide`（`ServerInstructions`）、`act` 描述、`kind` 说明（全英文、不硬写原始 warning code 名）；将 `auto_submit` + `submit_ref` 替换为单一可选 `submit` 属性，移除 `if/then` 块 |
| [internal/mcp/result_text.go](../../../internal/mcp/result_text.go) | `resultV4NoteFacts` 新增 `textEnterNewline`；`encodeResultText` 解析 `text_enter_newline` warning；`deriveResultV4Notes` 新增 `text_enter_newline` note（置于 `contact_sheet` 之后 rank 3，原 `text_prefix`..`wait_timeout` 顺移至 rank 4..10），并更新 `text_prefix` / `text_readback` 的 `note` 文案适配“已提交也可出现”；同步 `result_text_test.go:206-228` |
| [skills/mobile-use/SKILL.md](../../../skills/mobile-use/SKILL.md) | 同步更新第 19 行与第 43 行（保持全英文）：将 `auto_submit`/`submit_ref` 替换为 `submit`，明确 `enter_key` 仅用于单行回车提交框、多行编辑框应传发送/发布按钮 ref 或省略 `submit`，并明确读回警告下仍需核对可见文本与提交状态；同步 `internal/mcp/skill_test.go:74,144,181` 的摘要与文案断言 |
| [scripts/mcp-probe/catalog.go](../../../scripts/mcp-probe/catalog.go)、[checks.go](../../../scripts/mcp-probe/checks.go)、[result_v4.go](../../../scripts/mcp-probe/result_v4.go) | 同步校验 `act` 的单字段 `submit`（并校验 `auto_submit`/`submit_ref`/`press_enter` 均已退役、移除 `if/then` 检查）；同步 `warnings` 5 条上限、`text_enter_newline` 解析与 `resultV4NoteRanks`（`text_enter_newline=3`，其余顺移 `4..10`）/`resultV4NoteTexts`；同步 `probe_test.go:2052,2395,3337-3385` 等测试 |
| [eval/mobile_use_eval/paired.py](../../../eval/mobile_use_eval/paired.py)、[scenarios.py](../../../eval/mobile_use_eval/scenarios.py) 及 `eval/tests/` | 将 `scenarios.py:532-551` 迁移为 `submit`；`paired.py:131-138` 新 trace 按 `submit` 分类（保留旧 `operation.type` 历史回放分支兼容）；同步 `test_behavior.py`、`test_paired.py` 及 `test_discovery_projection.py:90,136,143`（`expected_projection_losses` 移除 `act.if`/`act.then`，切 `act["submit"]` 并更新 `catalog.digest`） |
| [android-control/test-target/app/src/main/java/com/mobileuse/probe/TextRedesignActivity.java](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/TextRedesignActivity.java)、[text_redesign_ids.xml](../../../android-control/test-target/app/src/main/res/values/text_redesign_ids.xml)、[text_redesign_cases.py](../../../android-control/test-target/text_redesign_cases.py) | 在 `write_rejected_false` 补充提交按钮与无障碍读回恒为空的拒写框 `editor_reject_empty`（同步在 `text_redesign_ids.xml` 声明 ID），在 `richtext_normalize` 补充提交按钮；将 `text_operation` 迁移为 `submit`；更新 `scene_write_rejected_false`、`scene_decorated_prefix`（`prefix_decoration:enter` 同时验证前缀警告与 `text_enter_newline`，`prefix_buffer:enter` 因过滤器扩写不触发单换行增量）与 `richtext_normalize` 断言，补空串拒写与单/多行回车对照 |
| `internal/httpapi/*_test.go`、`internal/client/*_test.go`、`internal/mcp/*_test.go`、`internal/engine/*_test.go` | 同步既有测试（含 `discovery_test.go:19-28`、`schema_test.go:75,434-436,489-490`、`catalog_test.go:42`、`error_message_slim_test.go:25,527`）到新契约并补齐 §8.1 全部新用例与反向对照 |
| [release/versions.json](../../../release/versions.json)、生成物、`docs/`、`README.md`、`README.zh-CN.md` | 见 §6.5 |

### 6.2 配置与取值

- 不新增请求超时、轮询或模式开关配置。
- `finishTextWriteRejected` 复用既有 `e.actSettlePolicy(settleActionTextWrite)`（生产默认：`InitialDelay=80ms`、`MinDwell=200ms`、`MaxBudget=2600ms`、`MinSamples=2`、`MaxSamples=3`、`SparseMaxWait=1200ms`，见 [settle.go:91-98](../../../internal/engine/settle.go#L91-L98)），理由是写被拒停留在原编辑页且无页面跳转点击，使用文本写后档位比 `Act` 档（`InitialDelay=200ms`）更轻快，且与单测覆盖夹具一致。
- `MaxWarnings` 从 `4` 调整为 `5`（仅影响 `protocol.MaxWarnings` 与探针同步上限），校验规则仍严禁重复 `code`、未知键、显式 `null` 与非法字段组合。
- `submit` 字段正则沿用原 `submit_ref`：`^(enter_key|n[1-9][0-9]*)$`，最大长度 `64`（`MaxSubmitLen = 64`）。

### 6.3 日志与可观测性

- 复用现有白名单事件与字段（[eventlog/log.go:182-238](../../../internal/eventlog/log.go#L182-L238) 已全部包含 `issued`/`accepted`/`stage`/`reason`/`outcome`/`count`/`focus_dispatch`/`write_dispatch`/`submit_dispatch`/`warning_count`），不新增白名单键：
  - `android.text.set_done` 继续记录 `issued=true accepted=false`；
  - `accepted=false` 跳过轮询，因此不输出误导性的 `engine.text.verify` 事件；`engine.text.finished` 记录 `outcome=uncertain stage=write reason=write_rejected write_dispatch=dispatched`；
  - `accepted=true` 读回不符/不可用时，`engine.text.verify` 统一记录 `outcome=executed` 与日志级通用原因 `readback_mismatch`/`readback_unavailable`（保留不输出细分原因或正文的既有隐私约束）；
  - `finishTextWriteRejected` 交付成功时复用 `e.logDelivery(work, "published_write_rejected", "", treeFormat(public))`（与 `published_focus_unconfirmed` 对齐）；
  - `text_enter_newline` 仅通过终态 `op.finished` 的 `warning_count` 与响应 `warnings` 表达，**严禁**将输入框文本、写前文本、写后文本或换行位置写入任何日志或错误。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威与单向消费 | 策略全留在 `internal/engine`；静态 `422`（含旧键/非法 `submit`）保留 `O`；认领后不归还，同 `P` 最多一次聚焦、一次写入、一次提交，绝不因 `write_rejected` 或 `text_enter_newline` 自动重写/补交 |
| STOP 不等待与提交条件化 | `finishTextWriteRejected` 与后观察换行检测均在状态锁外执行，提交前重验原会话、显示代次、工作拥有者、STOP 与期限；STOP 立即阻断迟到观察与迟到 warning |
| 严格接入与三态 | `auto_submit`/`submit_ref` 退场后按未知字段硬拒；`submit` 拒绝 `null`/空串/大小写变体；不改变公开树 `Node` 与 `delta.set` |
| 事实分层 | `accepted=false` 保持 `outcome=uncertain` 与 `dispatch.write=dispatched`（不伪称未执行）；`enter_key` 插入换行保持 `outcome=executed` + warning（不用后观察改判主动作）；读回警告与提交事实分开表达 |
| 日志白名单与隐私 | 不记录任何正文、读回字符串或前缀内容；仅记受控枚举与码点长度 |

### 6.5 契约与文档影响

1. **版本源与工具目录指纹**：
   - 仅手改 [release/versions.json](../../../release/versions.json)：`0.107.0 → 0.108.0`、`contract_version` `77 → 78`、`android_version_code` `113 → 114`，运行 `./scripts/generate-version.ps1` 并用 `-Check` 核验。
   - 因 MCP `act` Schema、描述与 `ServerInstructions` 变化，实施时以 Go 1.27 + `GOEXPERIMENT=jsonv2` 运行 `go run ./scripts/toolcatalog` 取得真实新指纹，同步 [TestCatalogFingerprintBaseline](../../../internal/mcp/result_parity_test.go#L703-L705)、[TestDiscoveryContent](../../../internal/mcp/discovery_test.go#L19-L28)、[test_discovery_projection.py](../../../eval/tests/test_discovery_projection.py#L140-L144)、发行说明与两份构建清单。
2. **MCP 文案与 JIT `note` 适配**：
   - `ServerInstructions`（[schema.go:59](../../../internal/mcp/schema.go#L59)，全英文且不暴露原始 warning code 名）：
     - 改为说明默认只写（省略 `submit`）；仅对一次已授权提交传 `submit="n..."`（可见按钮 ref，无回车回退）或 `submit="enter_key"`（仅适用于单行回车提交框；多行编辑框按回车通常会插入换行），自动提交成功后绝不重复提交。
   - `act` 描述（[schema.go:366](../../../internal/mcp/schema.go#L366)）与 `submit` Schema 描述（全英文、不硬写原始 warning code 名，延续 `schema.go:371` 由 `warnings`/`note`/`error.message` 在运行期提示细则的风格）：同步上述 `submit` 调用语义与单/多行框区分。
   - `result v4` JIT `note`（[result_text.go:374-412](../../../internal/mcp/result_text.go#L374-L412)、[result_text_test.go:206-228](../../../internal/mcp/result_text_test.go#L206-L228) 与 [scripts/mcp-probe/result_v4.go:2415-2481](../../../scripts/mcp-probe/result_v4.go#L2415-L2481)）：
     - 新增 `text_enter_newline`（置于 `contact_sheet` 之后、rank 3，原 `text_prefix`..`wait_timeout` 的 rank 整体由 `3..9` 顺移至 `4..10`，确保在 3 条 `note` 上限下不被截断）：`"ENTER inserted a newline in the editor instead of submitting; check the latest O and tap the send/publish button rather than repeating ENTER"`；
     - 更新 `text_prefix`：`"readback equals pre-write hint plus requested text; prefix may be real; never strip or blindly rewrite; verify visible text and submission state on latest O or strict snap before acting again"`；
     - 更新 `text_readback`：`"write accepted without exact readback confirmation; verify the field and submission state on latest O or strict snap before acting again; never rewrite blindly"`。
   - 仓库 Skill（[skills/mobile-use/SKILL.md:19,43](../../../skills/mobile-use/SKILL.md#L19-L43)，保持全英文）：将第 43 行改为以省略 `submit` 保留草稿/多字段表单，仅对一次已授权提交传 `submit="n..."` 或单行框传 `submit="enter_key"`（说明多行框应传发送/发布按钮 ref）；第 19 行同步涵盖回车换行/读回警告先核对最新 `O` 再决定是否补点发送；同步更新 [skill_test.go:74,144,181](../../../internal/mcp/skill_test.go#L74)。
3. **正式文档（`docs/`）与顶层 README 同步及审计**：
   - 必须同步修订：[docs/interface.md](../../../docs/interface.md)（`act.text` 请求参数表、warnings 表 5 条上限与 `text_enter_newline`、复合 `text` 结果表与细节折叠块）、[docs/mcp.md](../../../docs/mcp.md)（`act` 字段示例、`warning` 文本行、`note` 顺移后的秩表与文案、`result v4` 示例）、[docs/architecture.md](../../../docs/architecture.md)（`text` 结算与交付边界）、[docs/client.md](../../../docs/client.md)（请求字段、错误码表、`warnings` 处理）、[docs/integration.md](../../../docs/integration.md)（`text` 工作流与错误处置表）、[docs/phone-operations.md](../../../docs/phone-operations.md#L19)（涉及 `auto_submit` 处）以及 [README.md](../../../README.md#L237) / [README.zh-CN.md](../../../README.zh-CN.md#L237) 中的 `auto_submit`/`submit_ref` 示例。
   - 核对 [docs/release.md](../../../docs/release.md)、[docs/quickstart.md](../../../docs/quickstart.md)、[docs/runbook.md](../../../docs/runbook.md)、[docs/benchmark.md](../../../docs/benchmark.md)、[docs/control-protocol.md](../../../docs/control-protocol.md) 中的契约版本、示例字段与指纹说明。
   - 所有 `docs/` 改动在实现提交前通过独立只读文档审计 subagent（AGENTS.md 第 15 条）复检至 clean。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. MT 管理器这类拒绝 `ACTION_SET_TEXT` 且无障碍文本恒为空的控件：空串清空不再假成功，也不再误触发自动提交；非空与空串写入均省去 3 次无效读回轮询（约 270–300ms），直接给出 `stage=write, reason=write_rejected` 并在首次响应带回新 `ready O`，Agent 可立即改用 `key` 或界面按钮。
2. 小红书搜索框（首写 `suspected_decorated_prefix` 与二次覆盖写 `length_changed`）、富文本空白归一化、以及按钮可独立验证时的瞬态读回不可用：带 `submit` 的写入可一次完成提交并附明确读回 warning，不再被 `409 partial` 频繁打断。
3. 评论/发帖/聊天等多行编辑框：取消 `auto_submit` 静默回车默认，从 Schema 层迫使调用方显式选择发送按钮 `submit="n..."` 或 `submit="enter_key"`；若仍显式传 `enter_key` 并导致输入框插入换行，结果直接附带 `text_enter_newline` warning 与 JIT `note`，不再让调用方困惑。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 目标控件本身拒绝 `ACTION_SET_TEXT` 时，仍不能通过 `act(kind="text")` 写入文字 | 本提案遵守不静默降级为按键/剪贴板的边界；调用方须据新 `O` 显式改用 `key` 或应用自身按钮 |
| 控件返回 `accepted=true` 且无障碍文本恒为空时的清空请求，无法证明画面是否已清空 | Android 无障碍接口无法区分“本就为空的正常框幂等清空”与“接受动作但从不暴露文本的自定义框” |
| 控件返回 `accepted=true` 却静默截断（如 120 字变 20 字）或未清空旧文拼接时，带 `submit` 仍会提交出去 | 2C 明确选择在 `accepted=true` 时将读回不符降级为 warning 而非阻断提交；高后果操作必须先省略 `submit` 核对正文后再单独点击发送 |
| `submit="enter_key"` 时写后输入框销毁（`node_stale`）、失焦或双焦点冲突未消退，仍会返回 `partial` | `enter_key` 无独立按钮目标，必须保留目标存活/持焦/无冲突安全门禁，不能对未知焦点盲发 `ENTER` |
| `enter_key` 在多行框里插入换行，但控件不把 `\n` 暴露到无障碍文本、或层级 XML 直接 `getText()` 返回提示态文案导致未命中单换行增量、或后观察采集失败、或 App 把换行改成其他字符 | 3C 为零额外 RPC 的精确单换行增量检测，缺少可靠前后无障碍文本时不猜测 |
| 旧版客户端仍发送 `auto_submit` / `submit_ref` | 属于破坏性契约升级（`77 → 78`），按严格接入直接返回 `422 invalid_request`，调用方与探针须同步升级 |

### 7.3 成本

- **`accepted=false` 路径**：减少 3 次 `GetTextOnDisplay` RPC（省约 270–300ms）；新增一次 `ActTextWrite` 档判稳采帧（`InitialDelay=80ms`、常规 2 帧约 250–400ms），换取调用方省掉整轮额外 `observe` 与 LLM 往返。
- **按钮提交（`submit="n..."`）路径**：删除 `dispatchTextSubmitTap` 中对输入框的二次 `GetTextOnDisplay` 调用，每次按钮提交减少 1 次 RPC；读回不符场景仍保留 3 次短轮询（最多 ~270ms），但省掉此前因 `partial` 造成的整轮补点往返。
- **`enter_key` 换行检测**：纯内存字节比较，复用既有 `postObs`，0 次额外设备 RPC、亚毫秒级 CPU 开销。
- **日志与响应体**：无新增日志事件或字段；单次响应 `warnings` 上限由 4 升至 5，仅在确实触发换行插入时多 1 条 warning 与 1 条 JIT `note`。

---

## 8. 验证计划

### 8.1 单元测试

先固定复现用例（缺陷/变更前先红），再实现并补齐反向对照（去掉实现必须失败）：

| 用例 | 期望 |
| --- | --- |
| **先红复现 + 反向对照：`accepted=false` 空串与非空写入** | 原生来源与遗留路径分别测试 `text=""`（读回 `""`）与 `text="abc"`（读回 `""` / `"abc"` / `nil`），覆盖只写与带 `submit="n..."` / `"enter_key"`：全部返回 `409 text_result_uncertain`（`stage=write`、`reason=write_rejected`、`candidate_count=1`、`outcome=uncertain`）、`get=0`、`key=0`、按钮 `tap=0`；无读回 warning；带 `submit` 时 `text_input={write:uncertain, submit:not_executed}`。反向对照：恢复旧 `readbackMatches` 时空串用例必须误判 `executed` 而失败 |
| **`write_rejected` 现场交付、失败丢弃、重放与冻结** | ① 活会话下首次响应附带新 `ready O` 且省略 `recovery`（同时覆盖已聚焦免点击 `focus=not_attempted` 与聚焦后写 `focus=dispatched`）；② 采帧失败或 `image=true` 失败占位被丢弃并回落 `observe(P, retired)`；③ 重复 `P` 与 `status(P)` 省略 `observation` 并返回 `observe(P, retired)`；④ 交付期间 STOP（前台终止与后台 `freezeTextLocked` 双路径）均返回 `409 control_revoked(stage=write, reason=authorization_revoked)`、无观察且**不含 `candidate_count`**；⑤ 交付期间活会话工作到期冻结保留 `409 text_result_uncertain(stage=write, reason=write_rejected, candidate_count=1)` |
| **2C 自动提交降级 warning 放行** | `accepted=true` 下分别构造 `suspected_decorated_prefix`、`whitespace_normalized`、`length_changed`、`content_changed`、`cleared_non_empty` 与 `readback_unavailable`（`node_stale`/`readback_timeout`/`readback_failed`）：① 按钮 `submit="n..."` 只要按钮重验通过全部返回 `OutcomeExecuted` + `text_input={executed,executed}` + 对应读回 warning（且按钮路径 `GetTextOnDisplay` 仅来自 verify 阶段，不再二次读取输入框）；② `submit="enter_key"` 在读回不符且节点仍存活持焦无冲突时返回 `OutcomeExecuted` + 读回 warning，遗留重绑回写 `bound` 后可继续通过冲突复核与换行检测，在 `node_stale`/失焦/双焦点未消退时仍在 `stage=submit` 返回 `OutcomePartial` + 新 `ready O` + 读回 warning；③ `verify.matched==true` 而提交前复核晚发不符/缺值时在原生与遗留路径对称补记 `Stage=verify` warning 且不产生双读回 warning；④ 轮询期间 STOP/工作到期绝不提交 |
| **3B 单字段 `submit` 严格接入、422 诊断与编码** | 验证省略、`submit="enter_key"`、`submit="n42"` 及结构体未设 `HasSubmit` 但 `Submit!=""` 的防御；验证 `auto_submit`、`submit_ref`、`press_enter` 均返回 `422 invalid_request` 且 422 诊断归类为 `unknown_field`；验证非法 `submit`（显式 `null` 归 `null_not_allowed`，非字符串归 `wrong_type`，`""` 归 `empty_value`，`"Enter_Key"`/`"n0"` 归 `invalid_format`，超 64 字符归 `invalid_length`，非 `text` 动作携带归 `field_not_allowed`）且保留 `O`；验证 HTTP、Go Client、MCP、控制同步投影（`work.auto_submit`/`submit_target`）一致 |
| **3C `enter_key` 换行插入检测与反向对照** | 覆盖末尾插入 `\n`、中间/开头插入 `\n`、带装饰前缀下插入 `\n`、原文本身含 `\n` 再插 `\n`、CRLF 插入 `\r\n` → 均保持 `OutcomeExecuted` 并输出 `text_enter_newline(stage=submit, reason=newline_inserted)`，首次/重复 `P`/`status(P)` 一致；覆盖正常提交跳转（节点消失）、文本未变、清空、改为其他文本、密码框、按钮 `submit="n..."`、后观察失败 → 均不误报；覆盖 5 条 warning 合并上限与隐私哨兵无正文泄漏 |
| **MCP 投影、JIT `note`、Skill、探针与离线评测** | 验证 `text_enter_newline` 与更新后的 `text_prefix`/`text_readback` `note` 在 `internal/mcp` 与 `scripts/mcp-probe` 双向无损一致；验证 `ServerInstructions`、`act` Schema/描述、目录指纹、`SKILL.md` 与 `eval/` 离线 pytest 全绿 |

代码与文档收敛后，由主代理亲自集中执行 `./android-control/test.ps1`、`./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1` 及 `eval/` 离线测试。

### 8.2 实机/系统级

按默认发布交付范围，由主代理在干净实现提交上亲自执行：

1. **双端构建与清单核验**：
   ```powershell
   ./scripts/build-release.ps1
   ./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
   ./scripts/build-host-tools.ps1
   ./scripts/build-host-tools.ps1 -VerifyOnly
   ```
   核对手机清单与主机清单来自同一完整源码提交，版本（`0.108.0 / 78 / 114`）、工具目录指纹与产物 SHA-256 一致。
2. **手机单 APK 覆盖安装与独立探针验证**：
   - 核对目标测试机与 ADB 转发归属（按 AGENTS.md 第 26 条读取对应设备测试密钥环境变量，不回显不入库）；
   - 以 `adb -s <serial> install -r build/release/control.apk` 同签名覆盖安装（保留私有数据与账本），打开控制 App 确认服务与手机 HTTP MCP 就绪；
   - 经双端口转发（设备服务与 HTTP MCP）用本次替换后的 Windows `build/mcp-probe.exe -transport http-remote` 独立验证 14 工具、新目录指纹、单字段 `submit` Schema、`result v4` 与会话闭环（`RESULT PASS`），用后删除临时私有配置。
3. **最小实机行为闭环**（独立隔离夹具 `com.mobileuse.probe` + 真实 App 抽样，不向外部发布真实内容）：
   - **隔离夹具（重编安装 `com.mobileuse.probe` 后运行 `text_redesign_cases.py`）**：
     - 先以 `./scripts/build-probe.ps1 -Isolated` 构建并安装包含新增控件的独立夹具，核对测试包与签名；
     - 拒写控件（`editor_reject` 与无障碍读回恒为空的 `editor_reject_empty`）分别测非空写入与空串清空（只写与带 `submit="n..."` / `"enter_key"`）：验证 `409 text_result_uncertain`、`stage=write`、`reason=write_rejected`、首响附新 `ready O` 且省略 `recovery`、按钮/回车零派发、`primary_set_text_calls=1`、无读回 warning；
     - 装饰前缀（`prefix_decoration`）/空白归一化与长度变化（`richtext_normalize`）带 `submit="n..."` 与 `submit="enter_key"`：验证 `200 executed` + `text_readback_mismatch` warning + 实际点击/回车恰好 1 次（其中 `prefix_decoration:enter` 同时验证 `text_readback_mismatch(suspected_decorated_prefix)` 与 `text_enter_newline`，`prefix_buffer:enter` 因过滤器扩写不误报单换行增量）；
     - 多行编辑框传 `submit="enter_key"`：验证 `200 executed` + `warning(code=text_enter_newline, stage=submit, reason=newline_inserted)` + 后观察值新增 `\n`；再改传按钮 `submit="n..."` 正常提交且无换行警告；
     - 旧键 `auto_submit` / `submit_ref` 请求返回 `422 invalid_request` 且保留原 `O`。
   - **真实 App 抽样**（若测试机已安装对应 App，如 MT 管理器跳转框或小红书搜索框，不发布任何真实内容）：复核 MT 管理器 `text=""` 与 `text="abc"` 均报 `write_rejected` 且返回新 `ready O`，或小红书搜索框带 `submit` 一次提交并附带读回 warning；若目标机未装某个第三方 App 则如实记录范围，不以隔离夹具替代真实 App 结论。
   - 验收结束归还借入任务、关闭会话、移除本次临时转发与临时配置。

### 8.3 记录

实施后写入 `maintenance/verification/act-text-write-rejection-submit-unification.md`，写清实现提交、构建与测试命令、真实结果、反向对照、实机闭环、手机安装、Windows 探针磁盘替换、独立进程验证、依赖方切换边界（依赖 Agent 配置与重连由用户处理）及未覆盖项。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 问题一（`accepted=false`） | 选定方向 A（R2 + 现场交付）：跳过 3 次读回轮询、永不确认成功、`stage=write`、`reason=write_rejected`（不额外加 `accepted` 键）、`outcome=uncertain`，并经 `ActTextWrite` 档判稳交付新 `ready O`（首响成功省略 `recovery`） |
| 问题二（`accepted=true` 读回不符/不可用） | 选定 2C：验证阶段一律降级为 warning 放行提交、删除 `stage=verify` 的 `409 partial` 出口；按钮提交去掉输入框二次读回，依赖按钮自身新鲜重验；回车提交去掉内容全等门槛，保留同前台与输入框存活/持焦/无双焦点冲突安全门禁 |
| 问题三（提交接口与换行告警） | 选定 3B + 3C：以单一可选 `submit`（`"enter_key"` 或 `"n..."`）替换 `auto_submit` + `submit_ref`；新增零额外 RPC 的后观察 `text_enter_newline` warning 与 JIT `note`；`MaxWarnings` 由 4 升为 5；暂不引入 `isMultiLine()` 硬阻断 |
| 指导面适配 | 同步更新 `ServerInstructions`、`act` 描述与 Schema、既有 `text_prefix`/`text_readback` 与新增 `text_enter_newline` 的 JIT `note`、`skills/mobile-use/SKILL.md`、`scripts/mcp-probe`、`eval/` 及 `docs/` |
| 控制同步与版本 | 保持控制端同步 `work.auto_submit`/`work.submit_target` 线格式不变；建议版本 `0.108.0 / 78 / 114`，按标准流程先审阅再确认，交付含默认三项 |

### 9.2 未决

- 无留待编码时再定的产品判据。以下一项在确认整份提案时由用户一并确认（已给默认建议）：
  - **`enter_key` 在 `node_stale`/失焦时的提交前门禁**：本稿 §4.3 建议对 `submit="enter_key"` 去掉内容相等校验，但保留“同前台 + 节点存活且持焦 + 无双焦点冲突”的目标安全门禁（因此按钮提交在 `readback_unavailable` 下全放行，回车提交仅在 `readback_timeout`/`readback_failed` 恢复且仍持焦时放行，输入框已销毁/失焦仍走 `stage=submit` 的 `partial`）。若你希望 `enter_key` 在 `node_stale` 时也只查前台直接发回车，请在确认时指出。

---

## 10. 实施顺序

1. 本草案先交独立只读 subagent 审阅，处理发现项并收敛后呈交用户确认；确认前不动代码、版本源与 `docs/`。
2. 用户确认后复核 `HEAD` 与行号：
   - 并行准备：① `internal/protocol`（`submit` 单字段、`MaxWarnings=5`、`text_enter_newline` 与先红契约单测）；② `internal/engine` 先红复现用例（`accepted=false` 空串/非空、2C 自动提交放行、3C 换行插入）。
3. 落地 `internal/engine` 主体改动（`write_rejected` 交付与冻结、2C 两道门禁联动调整、3C 换行检测、`submit` 适配），跑通定向与反向对照测试。
4. 同步 `internal/mcp`（Schema、描述、`ServerInstructions`、`result v4` 警告与 3 条 JIT `note`）、`skills/mobile-use/SKILL.md`、`scripts/mcp-probe`、`eval/` 与 `android-control/test-target/`（`TextRedesignActivity.java`、`text_redesign_cases.py`），计算并同步新工具目录指纹及发现摘要测试。
5. 更新 `release/versions.json`（`0.108.0 / 78 / 114`），运行 `./scripts/generate-version.ps1` 与 `-Check`，同步所有受影响的 `docs/` 及 `README.md`/`README.zh-CN.md`。
6. 发起独立只读 `docs/` 文档审计 subagent，等待结论、修正并复检至 clean。
7. 主代理集中执行 `./android-control/test.ps1`、`./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1` 与 `eval/` 离线测试；全部通过后提交实现提交（提案仍保持 `提案，未实现`）。
8. 在干净实现提交上构建并核验手机与主机清单，完成单 APK 覆盖安装、以 `./scripts/build-probe.ps1 -Isolated` 重编隔离夹具完成最小实机闭环、Windows `build/mcp-probe.exe` 替换与双转发独立验证；依赖 Agent 的配置与重连默认由用户处理，验证记录中与磁盘替换及独立探针验证分开记述。
9. 编写验证记录、移动提案至 `maintenance/proposals/implemented/`、重写并校验全部相对链接、补 §11、按需更新 `maintenance/status.md` 后单独提交归档。

---

## 11. 实现结果

实现提交：`6894a4fe6ab4083b33699a0bda213cbf5cb6c933`。用户已在实施前确认 R3（方向 A + 2C + 3B + 3C 与默认发布交付范围）。§0–10 保留提案时点与基线，实际测试与实机验收见[实现与验证记录](../../verification/act-text-write-rejection-submit-unification.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §4.1 统一 `submit` 单字段（3B） | `internal/protocol/{requests,encode,argument_diagnostics,argument_relations,argument_rules}.go`（删除 `AutoSubmit`/`SubmitRef`，新增 `Submit`/`HasSubmit`/`MaxSubmitLen=64`/`SubmitEnterKey`/`ShouldSubmit()`/`EffectiveSubmit()`/`IsSubmitTap()`/`IsSubmitEnter()`，422 未知字段拒绝旧键）、`internal/engine/{act,control_activity,preview_hud,settle,text_submit}.go`（控制同步 `work.auto_submit`/`work.submit_target` 保持不变）及全套协议/HTTP/客户端单测 |
| §4.2 `accepted=false` 拒写交付与冻结（方向 A） | `internal/engine/{act,text_stage,text_partial,text_recovery,retirement,text_submit}.go`（`readbackMatches` 前置 `writeAccepted`、`textReasonWriteRejected`/`commitTextWriteRejected` 跳过 3 次读回轮询、`isWriteRejectedError`/`finishTextWriteRejected` 以 `ActTextWrite` 档交付新 `ready O` 并在首次交付成功省略 `recovery`、STOP 在 `finishTextWriteRejectedTerminal` 与 `freezeTextLocked` 统一不附 `candidate_count`、活会话到期保留 `write_rejected`）与 `internal/engine/text_write_rejection_submit_test.go` |
| §4.3 `accepted=true` 读回降级提交（2C） | `internal/engine/{act,text_submit,text_stage}.go`（删除 `textVerifyError`/`textSubmitVerifyError` 与 `stage=verify` `409 text_submit_not_executed`，`readback_mismatch`/`readback_unavailable` 记 warning 后继续进入提交；`dispatchTextSubmitTap` 移除输入框二次读回；`dispatchTextEnterSubmit` 改收 `*textBinding`、去内容全等保留前台/存活/持焦/冲突复核、增 `getTextOnDisplayBounded` 防持续卡死、遗留重绑回写与延迟 `Stage=verify` warning 对称补记） |
| §4.4 `enter_key` 换行检测与警告上限（3C） | `internal/protocol/warnings.go`（`MaxWarnings` `4 → 5`、新增 `text_enter_newline`）、`internal/engine/{act,text_submit}.go`（零额外 RPC 的 `singleNewlineInserted`/`findPostEnterTextNode`/`detectTextEnterNewline`）、`internal/mcp/result_text.go` 与 `scripts/mcp-probe/result_v4.go`（10 级 JIT `note`：`text_enter_newline` 居第 3 级并更新 `text_prefix`/`text_readback` 文案） |
| §6 MCP 发现、Skill、探针、`eval`、版本与正式文档 | `internal/mcp/schema.go`（目录指纹 `5b341774621ddf3e1b2b0305b140f50605c72711cb83f48b0c5bb8e21446c4a1`）、`skills/mobile-use/SKILL.md`、`scripts/mcp-probe/{catalog,checks,result_v4}.go`、`eval/mobile_use_eval/{scenarios,paired}.py` 及离线测试、`android-control/test-target/{TextRedesignActivity.java,text_redesign_ids.xml,text_redesign_cases.py}`、`release/versions.json`（`0.108.0 / 78 / 114 / 5521278`）与 4 份生成文件、12 份 `docs/*.md` 及 `README.md`/`README.zh-CN.md` |
| §8 / §10 全量验证、文档审计与三项发布交付 | 独立只读实现审查与 12 份 `docs/` 独立只读审计（Gemini Helium High）均复检收敛；主代理全量通过 `test-nonengine`（20 包）、`android-control/test`（41 JVM + 115 Vitest）、`eval` pytest（85 项）、`test-engine`（1,264 用例/16 组）；双清单 `PASS`；Redmi `24117RK2CC` 保数据覆盖安装、Windows `build/mcp-probe.exe` 替换与独立 HTTP MCP 验证 `RESULT PASS`、`com.mobileuse.probe` 12 组实机矩阵与 MT 管理器（`bin.mt.plus`）跳转框复核全过 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 独立实现审查增强与注释取舍 | 采纳实现审查 Medium 发现：为 `dispatchTextEnterSubmit` 两次 `GetTextOnDisplay` 增加 `getTextOnDisplayBounded`（限 `textVerifyMaxElapsed` 且保留 STOP/工作期限优先），并补齐 `TestTextVerifyReadbackTimeoutBothTiers/auto_persistent_timeout` 回归，避免 2C 下读回持续卡死拖满 20s 工作预算；仅清理已改文件的旧注释，未修改文件的历史注释留待后续避免无关改动。 |
| 实机验证期隔离夹具驱动修补 | 本归档提交一并纳入 `android-control/test-target/{TextRedesignActivity.java,text_redesign_cases.py}` 的纯验证期修补（补齐契约 74+ 扁平 `act` 载荷、exact-token 匹配及 HyperOS 下 `clear_auto_blur` 根视图可聚焦失焦），不影响已构建签名的 `control.apk` 或 `mcp-probe.exe`。 |
| 正式发行包 `service.log` 直读与其他第三方 App | 发行包非 debuggable，不经 `run-as` 直读日志；零轮询、失败/STOP/到期冻结与遗留路径均由引擎单测覆盖。真实 App 已实机验证原报告 MT 管理器（`bin.mt.plus`），其余场景由隔离探针 12 组矩阵覆盖。 |
| 依赖 Agent 宿主切换 | 按约定由用户处理，未修改外部 Agent MCP 配置、重连或仓外 Skill 副本。 |

---

## 附：本提案不改变的事项

- 引擎唯一权威、短锁、单工作位、FIFO 队列（仅 `app.find`/`app.list`/`snap`/`watch`）与 `O` 单向消费模型。
- STOP 立即撤权、不等待设备/刷盘与迟到候选禁止发布规则。
- 固定制品 `third_party/uiautomator/u2.jar` 与 `android-control` Shizuku 读写 RPC、控制端同步 `work` 线格式及 App 展示逻辑。
- 公开树 `Node` 字段、`tree v8` / `delta`、`inspect` / `wait_for` 的 `state.value` 精确比较规则。
- 密码框静态与运行期保护、`ref` 假框静态拒绝与不静默降级为按键/剪贴板粘贴的边界。
- 除 `text` 外的其他 7 种 `act` 动作语义，以及日志字段白名单与零明文隐私边界。
