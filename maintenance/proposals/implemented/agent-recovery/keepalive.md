# keepalive · 显式租期

[总案](README.md) · [公共记号和优先级](contract.md)

基线定位（相对 internal/engine/）　keepalive.go:21–128。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| 设置成功、重复 P、status(P) 正常结果 | — |
| 启动中，能确认原启动 P 仍 running | B(s) |
| observation_not_found、operation_unknown/not_found、reference_has_no_session、session_ended/expired，无 STOP | S |
| 无效 duration_minutes | 接入规则 |

不自动选择另一会话、续租、刷新 O 或改 duration。显式覆盖可缩短租约；重复 P 不重设时间。对照 5、120、缺省 30、过期会话与已过期但仍可定位活动会话的 O。
