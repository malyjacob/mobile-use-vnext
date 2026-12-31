# shell · 执行与输出分开

[总案](README.md) · [公共记号和优先级](contract.md)

基线定位（相对 internal/engine/）　shell.go:444–604、658–704、883–906、998、1144–1253。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| root_unavailable | U Ask the user to check whether the required root access is available. |
| shell_start_failed，已证实未启动 | C Check command availability and execution permissions. |
| shell_result_unconfirmed、uncertain 或 unknown，含首响、后台仍确认和终态重放 | C Verify the command's effects before issuing it again. |
| shell_output_unavailable，仅输出缺失 | C Verify the result independently. Do not rerun the command just to recover output. |
| 已确认退出（含非零、124）、已确认停止的 timeout、截断 | — |

保留原 termination、exit_code、output、truncated、output_error。timeout 不代表未执行。未知开始/结束不假定失败，已结束 P 没有可等待阶段时不能发 B。取消与 STOP 分开。保持默认 60 秒，测试超时用现行 timeout_s=1。不得在建议中回显命令、输出或拼接另一条 shell。

反例：shell.go:873–891、1225–1236 首响冻结后注入迟到确认，原 P 仍是原终态且不建议自查询。只有独立的会话 cleanup.pending 按 status 页处理。
