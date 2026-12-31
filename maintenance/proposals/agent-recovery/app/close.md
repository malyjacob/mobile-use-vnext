# app · close

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　app_close.go:14–60、85–143、229–235、387–400。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| close_refused_borrowed | U Ask the user whether closing the borrowed task is authorized. |
| app_capacity_exceeded，匹配任务超过单次上限 | R Narrow the target to the intended task. |
| task_remove_unconfirmed、部分条目未确认、complete=false 且存在未决移除 | L(s) Check which tasks remain before attempting any further close. |

先看各任务及整体结果。保留 tasks、complete、recents_cleaned 和任务错误，不能整批重放。借入拒绝不自动附 allow_borrowed。

各行配成功对照，另测公共准入、status(P) 与重复 P。变更分支测认领边界、撤权及迟到回执。
