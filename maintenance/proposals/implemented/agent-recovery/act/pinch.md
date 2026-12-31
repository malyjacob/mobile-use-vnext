# act · pinch

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　act.go:145、558；gesture.go:96–133。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| invalid_target、ambiguous_point、no_safe_point | R Choose a clear center point inside the intended window. |
| no_safe_trajectory | R Choose a center with room for both touch paths. |

只收坐标。保持 expand/contract 与 amount，不替换方向，不生成双指轨迹。测试两条轨迹任一受阻。

验收还须套用父页公共用例。若条件只能在协议层拒绝，测真实入口，不为覆盖表格新增引擎错误。
