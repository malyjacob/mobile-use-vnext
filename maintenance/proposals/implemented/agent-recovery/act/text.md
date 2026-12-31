# act · text

[总案](../README.md) · [公共记号和优先级](../contract.md) · [分支入口](README.md)

基线定位（相对 internal/engine/）　act.go:806、2578–2898；text_recovery.go:29–206；text_partial.go:213。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| text_target_uncertain，认领前不可编辑、受保护或禁用 | R Choose an enabled editable field that permits this input. |
| text_too_long，进入业务层 | R Shorten the input to fit the supported limit. |
| 静态提交目标非法或不支持提交动作 | R Choose a valid submit target from the same observation. |
| focus_unconfirmed，已点聚焦、未写入 | V Check which field has focus before entering text. |
| text_result_uncertain，write_rejected 或写入回执未知 | V Check the field before writing again. The input may still take effect. |
| 提交派发结果未知，含 text_result_uncertain 的 submit 阶段 | V Check whether submission took effect before submitting again. |
| text_submit_not_executed / partial，写入已证、提交未派发 | V Verify the existing text before deciding whether to submit. Do not rewrite it. |
| executed，text_enter_newline | C Check whether submission occurred. Do not repeat Enter blindly. |
| executed，text_readback_mismatch 或 text_readback_unavailable | C Verify the field and submission state before writing again. |
| executed，仅 text_focus_conflict | C Check the intended field before further input. |

V 见父页，提交阶段按 dispatch/text_input 优先于写入通用行。复合 text 保留 write/submit 两段，不回显正文、长度外原文或读回。纯写、enter_key、按钮提交、拒写有/无新 O、冻结、STOP、重放分别测。多 warning 顺序为换行、读回、焦点，缺观察走父页补观察优先。

验收还须套用父页公共用例。若条件只能在协议层拒绝，测真实入口，不为覆盖表格新增引擎错误。
