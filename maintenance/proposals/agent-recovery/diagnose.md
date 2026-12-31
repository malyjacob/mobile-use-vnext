# diagnose · 仅返回诊断

[总案](README.md) · [公共记号和优先级](contract.md)

基线定位（相对 internal/engine/）　diagnose_window.go:23–40、144–196；recovery.go:57。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| 正常查询、摘要、详细结果、历史记录缺失或截断 | — |
| 诊断内容自身包含 error、issue 或 cleanup | — |
| 诊断业务拒绝及参数校验失败 | — |

保持业务响应永不生成 recovery。诊断中内嵌的旧错误不驱动当前调用。不得为了诊断而自动采集、续租、查询其他 Agent 或递归调用。契约头错误属于进入工具之前的 HTTP 信封，按 transport 单独测。
