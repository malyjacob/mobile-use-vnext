# notify · 仅保存与排队

[总案](README.md) · [公共记号和优先级](contract.md)

基线定位（相对 internal/engine/）　notify.go:17–70；recovery.go:366。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| 保存并 queued、原 P 重放或查询 | — |
| 请求参数非法 | 接入规则 |
| notification_unavailable 若已有实际失败出口，未确认已保存且没有可查询进展 | C Check whether the notification was saved before sending it again. |
| 无可信响应且可能已发送、有 P | 按传输规则 P(p) |

不新增存储失败条件。当前正常路径返回 saved、message_id、notification.state，不代表用户已读。无会话要求，不指向 observe。测试带唯一哨兵正文，结果建议、日志、账本和探针均不得出现它；重复 P 不再次入队。
