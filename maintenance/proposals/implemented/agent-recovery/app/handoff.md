# app · handoff

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　app_transfer.go:524–708。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| 来源任务找不到、歧义或未跟踪 | L(s) Check the session task and its ownership. |
| task_move_unconfirmed，确认未派发 | L(s) Check the source task before attempting a handoff. |
| task_move_unconfirmed，已派发或无法证实 | LP(s) Check whether the task reached the primary display. |
| 仅 foreground_restore 的非成功事实，主动作已确认且无其他问题 | — |

不替用户更改 restore_foreground；来源列表缺席不能单独证明主屏已接手。

各行配成功对照，另测公共准入、status(P) 与重复 P。变更分支测认领边界、撤权及迟到回执。
