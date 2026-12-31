# act · long_press

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　act.go:802、1454–2052；tap_scope.go:2110–2167。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| unsupported_node_action、invalid_target | R Choose a target that supports a long press. |
| no_safe_point | R Select an unobstructed long-press target. |
| ambiguous_point | R Identify the intended long-press node by ref. |

保持长按语义，不改成点击或延长时长。对照自带长按能力和仅有点击能力的祖先。

验收还须套用父页公共用例。若条件只能在协议层拒绝，测真实入口，不为覆盖表格新增引擎错误。
