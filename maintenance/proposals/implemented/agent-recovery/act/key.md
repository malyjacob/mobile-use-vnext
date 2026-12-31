# act · key

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　act.go:838–847、1017、2336–2351。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| unsupported_key 或不支持的修饰组合（进入引擎时） | R Choose a supported key and modifier combination. |
| 认领前无法确认前台且需要新现场 | O(s) Check the foreground before choosing a key. |

协议层拒绝走 transport。按键无节点候选，不建议重复 ENTER/BACK 或改换具有其他作用的按键。测 key 无效与派发后缺回执。

验收还须套用父页公共用例。若条件只能在协议层拒绝，测真实入口，不为覆盖表格新增引擎错误。
