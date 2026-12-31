# inspect · 历史材料

[总案](README.md) · [公共记号和优先级](contract.md)

基线定位（相对 internal/engine/）　inspect.go:31–108、148–177、198–278、326；../httpapi/server.go:577–595。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| observation_not_found | R Use a retained observation ID. A new observation cannot restore the original screen. |
| content_unavailable | C Check the original observation in your previous results. A new capture cannot recover historical content. |
| node_not_found | R Use a ref from this observation or locate the intended node with target. |
| inspection_too_large，整树 | R Inspect a specific ref or use a narrower target. |
| inspection_too_large，target | R Narrow the target or inspect a smaller descendant by ref. |
| inspection_too_large，ref | R Inspect a smaller descendant of this node or use a more specific target. |
| 无匹配、多匹配、unknown_total、truncated、context_truncated、内部不可恢复错误 | — |

永不生成 call。不新增 P，不读取设备，不因原会话已结束拒绝已有历史内容。原错误直接返回 APIError，改走可承载 recovery 的业务错误出口，保留 HTTP 409 和 details.limit。校验同一 O 的 ref 超限不会再建议原 ref。
