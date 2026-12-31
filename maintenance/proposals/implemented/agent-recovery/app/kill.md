# app · kill

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　app_kill.go:23–127、237–278、419–430。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| kill_refused_playback | U Ask the user whether interrupting playback is authorized. |
| kill_refused_not_owned、kill_refused_task_elsewhere、kill_refused_process_shared | C Check ownership and shared resources. Do not force-stop unrelated tasks. |
| kill_refused_foreground | C Check the active task before considering any further action. |
| kill_unconfirmed | C Check the reported remaining tasks and processes. Do not repeat the stop blindly. |

进程证据与任务证据分开，app.list 不能证明 PID 消失。保留 null、空数组和三态，不引导跨用户强停或修改 allow_stop_playback。

各行配成功对照，另测公共准入、status(P) 与重复 P。变更分支测认领边界、撤权及迟到回执。
