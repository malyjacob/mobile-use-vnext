# act · tap

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　act.go:798、1454–2052；tap_scope.go:209、2110–2167。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| unsupported_node_action、invalid_target | R Choose a tappable target or an appropriate ancestor. |
| no_safe_point | R Choose an unobstructed target or a different point. |
| ambiguous_point | R Identify the intended tappable node by ref. |

ref 与坐标分别测。ancestor_ref、candidates、blocking_refs 属证据，不能代选、开启 bubble 或 assume_action。

验收还须套用父页公共用例。若条件只能在协议层拒绝，测真实入口，不为覆盖表格新增引擎错误。
