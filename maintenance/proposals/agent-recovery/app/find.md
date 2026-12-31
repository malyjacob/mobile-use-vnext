# app · find

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　app_query.go:27–75；app.go:459–491。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| 命中缓存、空清单、无命中、truncated | — |
| app_list_unavailable，未证明设备阻塞 | C Check the application name against any available app list before continuing. |
| 缓存未命中时排队失败 | 公共 FIFO 行 |

不要求活动会话，不产生输入授权；不得把查询 P 当观察入口。不回显 query 字符串或数组，不用 Find 指回自身。

各行配成功对照，另测公共准入、status(P) 与重复 P。变更分支测认领边界、撤权及迟到回执。
