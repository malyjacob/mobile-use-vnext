# act · scroll

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　act.go:704、835；scroll.go:492、970–991；scroll_touch_layers.go:165。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| unsupported_node_action、invalid_target | R Choose a scrollable container that supports the intended direction. |
| ambiguous_point | R Identify the intended scroll container by ref. |
| no_safe_point、no_safe_trajectory | R Select a container with room for the intended scroll. |
| 已执行且 effect 无位移或未知，没有独立异常 | — |

ref 与坐标两条路径均测。effect 无位移不能证明未派发，不重复滚动。scope 变化与重锚后失败走共同重验分支，保留原 effect。

验收还须套用父页公共用例。若条件只能在协议层拒绝，测真实入口，不为覆盖表格新增引擎错误。
