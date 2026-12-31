# act · swipe

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　act.go:821–835；gesture.go:96–133。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| invalid_target、ambiguous_point、no_safe_point、no_safe_trajectory | R Choose a clear swipe path within the intended window. |

起终点任一越界走公共坐标行。跨窗或 trajectory_blocked 不改成 scroll，不替选方向和时长。

验收还须套用父页公共用例。若条件只能在协议层拒绝，测真实入口，不为覆盖表格新增引擎错误。
