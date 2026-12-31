# act · 分派与共用判据

[总案](../README.md) · [记号](../contract.md) · [等待](../wait-for.md) · [状态](../status.md)

[tap](tap.md) · [long_press](long-press.md) · [double_tap](double-tap.md) · [pinch](pinch.md) · [swipe](swipe.md) · [scroll](scroll.md) · [key](key.md) · [text](text.md)

基线 internal/engine/act.go:40–183、288–573、704–855，delivery.go:16–94，act_uncertain.go:136，text_recovery.go:29–206，act_watch.go:329–478。分支文档按 kind 列出补充规则。每个分支由独立纯函数产生建议，统一入口负责提取事实，禁止在八处改派发路径。

## 决策顺序

1. STOP、撤权及公共准入。静态拒绝不认领。observation_not_found 可证明当前自身会话但未知原归属时按 observe 的跨现场提示，否则 S。无需再派发，不改 auto_recovery。先判断是否已发生焦点点击、写入等副作用，不能仅凭错误名识别静态拒绝。
2. **V 核验**。有已交付新有效 O，或重放可证当前已有对应或更新的有效 O，给 C 加指定文字。原会话仍活动、无可用 O 且能安全获取时给 O(s) 加同一句。若原会话不存在、身份无法证明、工作阻塞或观察不可获取，保留 C，不切换会话，不假设已经收到了 O。控制端或设备阻塞时沿用已有 blocking_code 等事实。文本有专属阶段规则优先。其他 uncertain 或 action_completion_unknown 用 V “Check whether the action took effect before repeating it. It may still complete later.”。禁止用重复 P 或 status(P) 把终态 uncertain 解释为未执行。
3. **认领后确定未派发**。target_changed（九种 reason 全测）、foreground_changed/unknown、动态 node_not_found、stale_screen 等若本次带新 O，给 R “Locate the intended target again in the new observation.”。无新 O 且活动则 O(s)；实际显示不可用 S，真实控制界面入侵 U。已认领即使失败也不归还 O。首次新 O 的候选和遮挡编号不能进入历史视图。重放只有当前有效新 O 时用 R “Locate the target in the latest available observation.”，没有则 O(s)。
4. **认领前静态拒绝**。在原 O 仍有效时，node_not_found 给 R “Choose a node from the referenced observation.”，node_disabled 给 R “Choose an enabled target.”，invalid_coordinates 给 R “Choose coordinates within the referenced screen.”。其余见子页。静态 text 专属证据优先。原 O 已失效时先恢复可操作现场。未分类的静态 invalid_target 给 R “Choose a valid target for this action.”。不得以自动选择某候选或放宽参数为建议。
5. **已执行**。executed_revoked 保留主事实，非用户撤销且可明确归为设备丢失时 S。已完成但缺树，act.wait_for 走等待页，其他有只读图给 C “Inspect the returned image. Obtain a ready observation before sending input.”，无图且会话有效给 O(s) “Check the current screen without repeating the action.”。无 O 且不可恢复现场则 C “Verify the previous effect before attempting it again.”。有树后依次考虑 text 警告、触摸风险、缺图。action_assumed、ambiguous_point、overlapped_point、overlapped_trajectory 警告统一 C “Check which control responded in the latest observation.”。warning.refs 属请求 O，保留原 warning。其余附图失败按 observe 表。正常执行或仅有 auto_recovery 省略。
6. **附加等待或连拍**。等待条件本身不覆盖 1–5 的执行事实。成功等待无额外建议，unknown 空树等按等待页。act_watch 只有连拍失败而有树时保留 act_watch.error，省略 recovery；树失败而有分镜按只读图处理。不得恢复成再次 act 或 watch。既有日志、触发原因、effect、分镜摘要、警告及重复 P 省略图片的约束不变。

## 最低验收

八种 kind 各测成功、认领前不派发（如存在真实业务拒绝）、认领后失败无 O、已派发 uncertain 有/无 O、status(P)、重复 P、STOP 后迟到结果。空间动作测可达的拒绝交付与未交付路径。spy 断言单 P 至多一次原动作派发、没有由 recovery 引发的设备访问。正常执行无 O 的重放按 status 页，不把重放省略误作首次采集失败。
