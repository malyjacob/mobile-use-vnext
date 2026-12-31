# wait_for · 等待和终帧

[总案](README.md) · [公共记号和优先级](contract.md)

基线定位（相对 internal/engine/）　wait_for.go:90–207、224–348、435–565、613–696；act_wait.go:80–96；../mcp/result_text.go:409。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| 真实控制界面入侵、显示不可用或身份冲突 | 优先按 observe 页 |
| 验证阶段请求图且树图都失败 | S |
| 正常交付无其他异常时，正常命中、elapsed、stable、timeout + unmet、timeout + met、仅等待稳定超时、80 样本保护退出 | — |
| unknown 且无独立异常，有可读对象，含属性未知、匹配列表截断 | — |
| 目标 unknown，已发布 O 且无非根非 context 精简对象，未请求图片 | F(o) |
| 上述空树已有图 | C Use the returned image to assess the current screen. |
| 树正常、图片失败或空树请求图片失败 | 按 observe 图片表 |
| 验证未发 O，仅有只读图 | C Inspect the returned image. Obtain a ready observation before sending input. |
| 终帧 hierarchy_unavailable，未请求图片且此前本次有有效采样、仅末次验证失败 | O(s) |
| 持续未取到树或无法区分，树过大，未请求图片 | F(s) Inspect the screen visually. Input requires a ready observation. |
| 其他采集失败、引用异常、终态与准入 | 沿用 observe（树图双失败优先 S） |

条件判断只用已发布帧。保留触发原因、elapsed_ms、quality、计数和原 HTTP 状态。无终帧时不补 condition、编号或计数。利用已有 matcher 结果区分无可读对象，不加锁内遍历。目标未命中、absent 未消失、unique 多命中都不建议修改条件。独立与 act.wait_for 共用，主动作风险和 STOP 优先；超时不重放动作、不重复等候。现有 note 另议。反向用例用同一 timeout 分别交付 met、unmet、unknown、缺树四种结果，断言没有 wait_for call。
