# app · claim

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　app_transfer.go:178–374、433–453。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| 来源任务找不到、歧义或已变动 | LP(s) Check the source task on the primary display. |
| task_move_unconfirmed，已证明没有派发 | LP(s) Verify the source task before attempting a transfer. |
| task_move_unconfirmed，可能已迁移 | L(s) Check whether the task arrived before attempting another transfer. |

既有请求明确涉及主屏来源才可 LP。已迁移但归属未确认不重复迁移，不把 borrowed 改 owned。

各行配成功对照，另测公共准入、status(P) 与重复 P。变更分支测认领边界、撤权及迟到回执。
