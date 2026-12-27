# 复合文本操作的历史查询核对

## 1. 现象与分诊

调用方报告首次 partial，后续 status 与 diagnose 却显示 executed。历史证据显示把两个不同的 P 作了比较。同一 P 的终态改写未复现。按用户要求直接排查并记录，不建提案。

## 2. 复现及历史证据

经用户授权只读查询已连接 OnePlus 的既有历史。用 adb devices -l 和 adb forward --list 核对设备与 18881 → 18880 转发，通过契约 75 的 POST /api/status、/api/diagnose 查询指定 P，并在内存筛选 POST /maintenance/logs/export 的白名单事件。未保存原始响应、日志或正文。

| P | 首次 act 的引擎、HTTP、MCP 记录 | status | diagnose（original_record） |
|---|---|---|---|
| P4034_106 | executed，提交 dispatched，200 | executed，写入与提交均 executed | executed，session_ended |
| P4034_116 | partial，提交 not_attempted，409 text_submit_not_executed | partial，写入 executed，提交 not_executed | partial，text_submit_not_executed 与 session_ended |

两次 act 后的历史 MCP status 事件对应 P4034_106。P4034_116 的 status 仍有 verify/readback_mismatch 和 text_readback_mismatch 警告，细分原因为 suspected_decorated_prefix。当前会话已结束，无法复原早先查询时的完整 issues 数组。不能据此判断编号混淆发生在调用还是转述环节。

## 3. 归因

internal/engine/text_partial.go:210 以 partial 结案，operations.go:296 拦截重复结案，status.go:94 按 P 读取操作视图。diagnose.go:129 取同一记录的 outcome 和错误码，同时可追加会话问题。internal/mcp/result_text.go:468 和 :1973 分别显示操作与诊断编号。未发现需要修改的生产路径。

## 4. 实现边界

基线 d33b20b，新增测试和本记录同批交付。没有先红的同 P 缺陷用例，未改生产代码、记录保留期、契约或诊断字段。幂等核对使用首次 act 的完整 operation_id，诊断需核对 diagnosis.operation_id 与 coverage。

## 5. 同类核查与测试

Windows amd64，Go 1.27.1。首次模拟读回不符及未确认写入均未复现改判。定位实际警告后，使用合成编号和前缀样本核对。引擎测试覆盖 partial、uncertain、重复请求、后续观察与会话结束，比较错误详情、警告、写入与提交、原诊断 issue 和派发次数。MCP 测试以模拟 HTTP 服务检查两种查询的引用和文本输出。

```powershell
$env:GOEXPERIMENT='jsonv2'; go test ./internal/engine -count=1 -run '^TestTextTerminalHistory$'
$env:GOEXPERIMENT='jsonv2'; go test ./internal/mcp -run '^TestTextTerminalQueries$' -count=1
$env:GOEXPERIMENT='jsonv2'; go test ./internal/engine ./internal/mcp -count=1 -run '^(TestTextTerminalHistory|TestTextTerminalQueries|TestTextDecoratedPrefixNoSubmit|TestActTextSubmitNotDispatchedKeepsWriteExecuted)$'
```

最终定向测试通过，engine 4.155s，mcp 0.094s。

## 6. 未覆盖项

未部署、发版或在手机上重放动作。没有测试跨实例持久化或已淘汰记录。仅新增测试，未运行仓库全量。
