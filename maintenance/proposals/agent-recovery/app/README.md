# app · 查询与任务变更

[总案](../README.md) · [公共记号](../contract.md) · [重放](../status.md)

[find](find.md) · [list](list.md) · [open](open.md) · [claim](claim.md) · [handoff](handoff.md) · [close](close.md) · [kill](kill.md)

基线 internal/engine/app.go:22–166、266–282、341–479、646–778；recovery.go:268–365。只扩展结果建议，保留七种 kind 的参数隔离、任务归属、模式、软所有权、缓存与容量规则。

## 分派顺序

1. STOP、已确认的撤权、同归属校验。find/list 不消费 O，不补造 outcome、清单或任务。走各自子页及公共准入，查询失败禁止递归 app.list/find。
2. 五个写分支的公共准入先行，但特定任务枚举和业务拒绝看分支。window_action_not_supported_on_primary_display 给 R “Choose an operation supported in the current display mode.”。目标直接是控制 App 的 control_ui_on_virtual_display 给 R “Choose a target outside the control app.”，与采集时发现控制 UI 区分。task_lifecycle_busy 只有已知可查推进中的 b 才 B(b)，否则 C “Allow the task transition to settle before checking ownership.”。
3. 子页优先处理已派发未确认、保护拒绝与特定目标错误。未指定的 task_not_found、task_not_tracked、task_target_ambiguous 取 L(s) “Identify the intended task and check its ownership.”；task_root_shared 给 R “Choose a task with an independent root.”；归属容量 app_capacity_exceeded 给 C “Review current task ownership before adding another task.”。不诱导关闭或杀掉无关应用。
4. 未覆盖的 uncertain 或部分派发用 C “Verify the task state before repeating the operation.”；可用任务清单不能替代执行结论。已经认领但确定未派发且没有更精确建议时给 O(s)。未认领拒绝不消费 O。
5. 已执行但 post_observation_failed 且活动时给 O(s) “Check the screen without repeating the application operation.”，明确显示不可用 S，真实控制 UI 冲突 U。正常成功（包括新 O）省略。重放时不把 AppView 的历史任务事实当作当前归属。若未确认分支需 L/LP 但原归属已失去，保留核验文字 C，不能切到新会话。
