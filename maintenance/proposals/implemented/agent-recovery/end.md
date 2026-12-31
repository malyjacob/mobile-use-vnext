# end · 逻辑结束与物理收尾

[总案](README.md) · [公共记号和优先级](contract.md)

基线定位（相对 internal/engine/）　end.go:34–197、234–294；../mcp/end_cleanup.go:12–30。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| end_refused_borrowed，含原拒绝重放 | U Ask the user whether ending the session with borrowed tasks is authorized. |
| 正常结束，cleanup.pending，原 end P 可查 | B(p) |
| complete 或 unconfirmed，已无自行推进的收尾 | — |
| 未知原操作、无正面未接纳证据，含仅存封闭标记 | C Verify the original operation's effect before assuming it did not run. |
| 明确 closed_before_admission 且证明未派发 | — |
| 无可归属会话、错误引用、正常结束后再次请求 | S，已有确切结束事实且无待处理问题则 — |

end 操作本身成功不因它触发的撤权给 T。借入拒绝仍禁止 cleanup，不生成含 allow_borrowed 的调用。保留 MCP 首次显式 end 的既有最多 5 秒等待与最后可信投影，仅原 P、收尾仍 pending 时保留 B(p)，取消清理不得补等待；HTTP 直接返回。测刷新后 pending→complete 清除旧建议，未确认不无限查。
