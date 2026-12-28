# 提案：虚屏切换时核对观察来源并限制近期关闭任务的复用

状态：已实现（实现提交 `9e89160532c4d55363c839d222a8aa7c29924e3d`，2026-12-28）。
实现与验证记录：[virtual-task-transition.md](../../verification/virtual-task-transition.md)。
基线提交：`3711163d4932b694fd985c15621d23d7cdd7a8c3`（分支 `master`，2026-12-28）。
适用范围：虚屏 app.open、app.close 的后观察与 open 派发前复用选择。
影响范围：internal/engine/{engine,app,app_close,openapp,settle,capture}.go、对应测试、正式文档及发布版本源和生成文件。
契约（`/api/*` 字段与 `contract_version`）：不改变字段与版本 77。调整判稳、后观察失败与既有拒绝码适用条件。

本文行号、函数和取值以基线为准，实施前若 HEAD 前进须复核上述文件及 recovery.go、settle_sparse.go。

## 0. 摘要

在既有预算内，阻止切换后的旧包树和有前台的过渡空树过早判稳。
对刚关闭又被列出的任务，先复读，仍有冲突则保留输入观察、拒绝派发。
不扩大动作授权，不自动补发，不修改严格截图。

## 1. 问题

### 1.1 现象与代价

OnePlus Android 16，0.106.0，2026-12-28 虚屏会话。报告与导出日志交叉核对，以下仅记汇总。
P200 在 348ms 判稳，报告看到新前台配旧树。P248、249 分别在 454、448ms 判稳，历史 inspect 仅有根。
P241 完成后约 2.94s，P242 再读仍选中同一任务，耗时 1991ms 报 task_focus_unavailable，输入已退休。

### 1.2 证据链

主代理在 Windows Go 1.27.1、GOEXPERIMENT=jsonv2 用 Go overlay 挂载 internal/engine/transition_test.go，
通过 Engine.App、默认策略和 fakeDevice 运行 TestAppTransitionEvidence，三个子例均先红。复现步骤如下，实施时纳入常规测试。

| 用例与设备输入 | 基线实测 | 归因 |
| --- | --- | --- |
| old，原 O 前台 A，复用 B 后前台 B，前两帧可见节点均属 A，随后两帧 B | 2 帧 stable，3 个根子项，未等到 B | openapp.go:355、915 只确认前台；app.go:372 未传切换前上下文；settle.go:409、647、721、798 比较帧间摘要，未检查同帧包冲突 |
| hidden，关闭前台 A，前台变 B，头两帧 B 节点均不可见，随后恢复 | 2 帧 stable，根子项 0 | android/hierarchy.go:481 可见性受属性及裁剪影响；observation/build.go:279–324 过滤；engine/settle_sparse.go:103–122 不含 close，settle.go:107、215 走普通档 |
| residual，关闭 A 成功且 recents 已无 A，TaskList 仍列出 A，前台 B | FocusTask 一次，零启动，uncertain / task_focus_unavailable | android/launch.go:160 回执与 engine/app_close.go:142、194–204 的 recents、关闭资格及撤登记均不判定后续 live；android/foreground.go:83、104 和 dumpsys.go:299 从 am stack list 取任务；openapp.go:62–77、302、335、355 在认领前选中、认领后置前 |

P200 两帧各 159 节点，后续正常切回旧应用末帧节点数和字节数相同，原 O 已淘汰，不能由长度证明同一内容。
P248、249 两帧分别各 134、133 节点，P250 无前台仅 1 节点，计数来自 android/device.go:838。
无法回推手机当时是可见性、裁剪、语义还是显示范围过滤，也无法区分系统残留、任务再出现与解析偏差。
已定位引擎接纳路径，模拟条件不作为手机原始属性的证明。

同类核查：settle.go:538 近空耗尽也能直接判稳，:613 在进入近空前已尝试判稳，两处均须覆盖。
app.go:399、441 确认及不确定路径共用后观察。settle.go:213–216 的主屏 open、claim、handoff、kill 共享部分代码，
本次用模式与 kind 隔离。openapp.go:77 是唯一 selectReusableTask 调用点。app_close.go:390、app_kill.go:268、
app_transfer.go:356 的生命周期保护不参与复用选择。依据 docs/interface.md:65、1081 和 docs/architecture.md 收敛策略，
现行两帧判稳、预算末帧和同包优先复用本身允许这些结果，转为判据取舍。

### 1.3 为什么直觉会出错

丰富的旧页面不会触发近空续采，原始节点多也可能没有公开内容。撤销登记不能改变设备任务枚举。

## 2. 目标与非目标

覆盖上述三例。保留正常切换快路径、无任务空屏、主屏保护和独立的执行事实。
不修第三方应用，不改变保号、投影、关闭完成语义、kill 资格、严格截图或通用 observe。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| 保持现状 | 调用者再次观察 | 一次以上往返 | 成功旧树无提示，误派发已发生 |
| A1 | 普遍增加等待 | 所有切换变慢 | 延迟超过等待仍误判 |
| A2 选定 | 旧包冲突或空根才阻止判稳 | 特定请求续采 | 混合包可能漏检 |
| B1 | close 等待任务消失 | 所有关闭增加读取 | 系统残留可能持续 |
| B2 选定 | open 命中近期关闭才复读 | 冲突可能短暂拒绝 | 短时间真实重现也可能受限 |

## 4. 判据

A2 仅在虚屏 open、close 有后观察时生效。认领前从输入 O 复制前台包、任务号及显示代次到本工作，
仅两侧前台 present、包非空且不同、两侧任务号已知且不同、同屏同代时成立。逐帧比较，不沿用上帧判断。

- 强冲突：预览完整公开树除根外，取有原始来源的可见非上下文节点。至少一个，且所有此类节点包均非空并等于旧包。
  有未知来源的实质节点或混包时不作强冲突。仅根不算强冲突。按 device/types.go:217 同帧目标屏 Windows 判断，清单已知时仅允许恰好一个 Type=1 的应用窗口，无其他窗口；根包若已知须为旧包。清单畸形、溢出或已知为空均放弃强判。清单缺失且无畸形、溢出时只按节点证据判断。
- 空根：预览完整公开树根没有子项。仅作为弱信号。前台 none、未知、同包或没有切换证据均走原规则。
- B2 仅虚屏，同会话同显示代次，记录每项已 executed 且 recents_cleaned=true 的 close，键含 task、包、root 和已知 Android user，
  冻结和派发前复核必须同 root（正值）、同已知 user，否则不记。app_close.go:362–393 另返 root 一致性，不改变原 user 判据、关闭回执和 kill 资格。自该项移除成功回执起 10s 有效，最多 16 项，重复覆盖，超限淘汰最早项。只限制匹配键的复用，
  不证明任务已死。不借用包级 5 分钟 kill 资格。精确前台包与任务同时命中则按正常任务处理。

## 5. 算法

1. close 在 app_close.go:174 的原会话、授权与代次检查下写短期记录，含批量部分成功中的合格项。仅内存，换代、撤权即失效。
2. open 取位后，有该包有效标记时两轮任务读取均用 TaskSnapshot（android/foreground.go:78–110，TaskList 会过滤未知包并丢失 Complete），无标记仍走原路径。首轮读任务及前台，原选中项命中 B2 且无精确前台证明，或标记 ID 身份不全时，在认领前立即再读一次完整任务清单和前台，
   无固定睡眠。第二次完整快照替换全部基线，重新筛选，禁止拼接两轮。任一轮任务读取失败或 !Complete 按 device_unavailable 拒绝，不对账。末轮若标记 ID 仍在但包、用户或 root 未知，按 task_lifecycle_busy 拒绝，不以缺失证明启动。完整可判时才以最终选定快照一次性执行 openapp.go:68 的归属对账（app_soft.go:55–95 会撤登记及资格），保留未知叶 ID 供对账，具名项供候选和启动基线；
   前台未知不解除限制。第二轮仍命中的非前台候选暂不合格。优先精确前台，否则按原排序选其他合格同包任务。
   仍有受限项且无合格项时返回 409 task_lifecycle_busy、not_executed，沿用 recovery.go:288 的 status(P)，
   不认领、不置前、不启动。最新快照已无同包候选才重走完整启动预检，含主屏保护、容量和归属。不得以标记授权新建。
3. 后观察在 captureSample 的 Preview 尚在时分类。每个有效样本照常计费。强冲突和空根均禁止参与稳定对，
   同时覆盖普通和近空耗尽出口。恢复帧从第一帧重新累计可比对，连续两帧正常且摘要一致才判稳。
   不重置总样本、普通档计数上限、近空窗口或起点。close 用原普通档，open 保留原近空机制。
4. 到帧数、预算或后续不可读，检查最终候选。强冲突走原 post_observation_failed，观察失败 hierarchy_unavailable，
   不发布新 O，不回退旧帧。空根或恢复后尚未重新判稳时按原末帧发布，依 settle.go:673–701 全程仅一个有效样本为 unknown，至少两个才为 unstable，保留实际停止原因。首帧不可读沿原失败路径。
   两者均保留主操作 executed 或 uncertain。撤权、取消和失效优先，沿原工作上下文与最终提交门禁，禁止绕过 STOP。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| engine.go、app_close.go、openapp.go | 会话内短期记录和认领前选择 |
| app.go、capture.go、settle.go | 工作内切换上下文、采样分类及最终候选检查 |
| transition_test.go 及现有 app/settle 测试 | 三条复现和边界对照 |

### 6.2 配置与取值

不增加用户配置。settle.go:107–123 的 close 为 5 帧/2s，open 为普通 5 帧加近空至多 7 帧/4.5s，沿用已有预算预检。
10s 覆盖实测约 3.47s 后仍命中的样本，限制误拒期，不声称系统必在此时消失。16 项取单批关闭上限。

### 6.3 日志与可观测性

复用 observation.settle、observation.quality、app.action 和 op.finished。无新日志键、无树与正文。
用受控夹具确认具体判据，线上汇总不能还原节点属性。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威、短锁 | 提示记录只在引擎会话内，锁内有限复制，树遍历和设备读取在锁外 |
| STOP、O/P | 复读沿 work.Ctx，重验原工作、会话、代次、期限，静态拒绝保留 O，派发后不补发 |
| 事实分层 | 不从后观察推翻执行，不从 recents 推断物理退出 |

### 6.5 契约与文档影响

同步 docs/architecture.md、interface.md、integration.md、mcp.md、release.md 与相关示例。既有错误码扩展触发条件，
无字段、严格接入及控制同步变更，按 docs/release.md:40 保持 77，发行号和 versionCode 由 release/versions.json 统一递增并生成。

## 7. 预期效果与能力边界

### 7.1 能治什么

两个过渡帧后恢复时交付正确页面，持续强冲突不交付可操作旧树，近期残留无法独自触发置前。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 同包不同页面、混合窗口、缺失身份 | 证据不足，保留原规则 |
| 合法跨包页面或真正空白页 | 可能后观察失败或延迟并显示 unstable |
| 超时、淘汰、身份不全及读取后竞态 | 限制有界，不保证物理存活或完全消灭 uncertain |

### 7.3 成本

常规路径无新增设备读取。命中 B2 多一轮任务和前台读取。A2 复用预览，额外线性检查及原预算内的有限采样。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| §1.2 三例 | 两个过渡用例第 4 帧得到新包内容；残留零派发、原 O 可用，去掉保护重新变红 |
| 持续冲突、空根、恢复一帧、近空耗尽、首帧空根后第二帧不可读（unknown/1/unreadable） | 按 §5 核对 O、质量和执行分层 |
| 混包、浮层、同包、无前台、主屏、其他 kind | 原路径不增加等待 |
| 二读不完整、同 ID 未知包、两轮归属变化、root 变化、二读消失、仍在、其他候选、精确前台、跨用户/代次、过期、容量、部分关闭 | 核对归属、主屏保护、派发次数，限制不会永久生效 |
| 复读及续采遇 STOP、超时和重放 | 不迟交、不二次派发 |

### 8.2 实机/系统级

主代理在代码文档收敛后集中运行 scripts/test-nonengine.ps1 与 scripts/test-engine.ps1。
同一实现提交构建，核验手机清单后 OnePlus 单 APK 同签覆盖，含手机 HTTP MCP，保留私有数据。
核对设备与转发归属、主机清单后替换 Windows build/mcp-probe.exe，以新探针独立经 adb forward 的服务及 HTTP MCP 端口验证。
在授权的非敏感应用间复用、关闭回退、立即重开、最后关空和 end，核对前台、公开内容、quality、任务号、错误及恢复。
验收要求无已识别旧包冲突获 ready O，无有据过渡空根判稳，无仍受限项被置前。未触发竞态单列，不能当实机命中。
依赖 Agent 配置与重连由用户处理。

### 8.3 记录

写入 maintenance/verification/virtual-task-transition.md，含提交、环境、实际命令、结果、未覆盖项，分列磁盘替换、独立进程与依赖方切换。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 方向 | 用户同意 A2、B2，排除严格截图 |
| 边界 | 不修改投影、关闭事实、动作授权或执行回执 |

审阅取舍：采纳完整快照和末轮对账以避免误认消失或提前撤权，保留单帧 unknown 以符合现行质量语义，明确窗口与关闭身份边界以减少误判。

### 9.2 未决

用户已在实施前确认整份提案，包括持续强冲突失败、空根按有效样本量报告质量、10s 内冲突拒绝及发布范围。

## 10. 实施顺序

1. 确认后固化先红用例，分别实现 A2 与 B2，补对照与 STOP 测试。
2. 同步正式文档、版本生成，独立只读文档审计并复检，主代理集中执行两份测试，先提交实现。
3. 同提交构建并核验清单，OnePlus 单 APK 保数据覆盖，主代理最小实机闭环；核验主机清单、替换 Windows 探针、双端口转发独立验证手机 HTTP MCP。依赖方切换由用户处理。
4. 记录实际验证、审阅取舍及缺口，按流程另提交归档。

## 11. 实现结果

实现提交：`9e89160532c4d55363c839d222a8aa7c29924e3d`。见[实施与验证记录](../../verification/virtual-task-transition.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| A2 切换判据 | internal/engine/app_transition.go 的 transitionFrom、classify、stablePair，settle.go 的 captureSample、settleUntilStable、acceptSettleFrame 与 settleCaptureWithGuard |
| B2 短期限制 | app_close.go 的 appClose、revalidateCloseTarget，app_transition.go 的 rememberClosure、closuresFor、restricted、openBaseline，openapp.go 的 appOpen，engine.go 的会话及工作上下文 |
| 测试与交付 | transition_test.go、settle_sparse_test.go、app_lifecycle_test.go。双清单、手机覆盖安装、实机闭环、Windows 探针替换与独立验证通过 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 文件组织 | 复用 app.go 和 capture.go 的失败出口，新增 app_transition.go 集中判据，避免重复控制流。判据、契约与时序不变 |
| 评审 | 采纳完整快照和最终对账、单样本 unknown、窗口与 root/user 边界以保留证据层次。文档审计两项范围修正均采纳，复检 clean |
| 实机覆盖 | 命中关闭残留，未稳定触发连续旧树及连续空根，保留可控回归证据。外部 Agent 配置与重连由用户处理 |

## 附：本提案不改变的事项

- 不新增公开字段、额外执行权威、后台重试或跨会话记录。
