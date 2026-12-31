# act · double_tap

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　act.go:145、558；gesture.go:96–133。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| ambiguous_point、invalid_target、no_safe_point | R Choose an unambiguous point within the intended control. |
| no_safe_trajectory | R Choose a point inside the intended window. |

只收坐标。不能建议 ref、拆成两个 tap 或复用旧坐标。测试重验 point_changed 和已派发缺回执。

验收还须套用父页公共用例。若条件只能在协议层拒绝，测真实入口，不为覆盖表格新增引擎错误。
