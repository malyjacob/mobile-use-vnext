# app · list

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　app_query.go:158–222；app.go:459–491。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| 查询返回空列表、截断、前台未知 | — |
| 引用无会话或已失效，包括当前需要 ready 的 O 失效 | S |
| 任务枚举失败且已有明确设备屏障 | W |
| 任务清单读取失败但无设备阻塞证据 | C Verify task ownership before changing any task. |

保留 session/primary 原范围。不要以全范围查询绕过授权；空集不证明进程已经退出。

各行配成功对照，另测公共准入、status(P) 与重复 P。变更分支测认领边界、撤权及迟到回执。
