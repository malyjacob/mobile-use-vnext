# app · open

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　openapp.go:37–155、335–444、735–774；app_transition.go:139。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| app_not_found | Find Select an installed application before opening it. |
| open_refused_primary_foreground | C Check the user's active task before attempting to move it. |
| foreground_unknown，主屏保护拒绝 | C Confirm which task is in use on the primary display. |
| app_launch_failed，确定未启动 | C Check whether the app can be launched before trying again. |
| application_moved、task_focus_unavailable、app_launch_unconfirmed | L(s) Verify where the application opened before launching it again. |

覆盖新启动、置前复用、借入与主屏保护。Find 不带原包名，列表不保证可启动。不能自动 claim。

各行配成功对照，另测公共准入、status(P) 与重复 P。变更分支测认领边界、撤权及迟到回执。
