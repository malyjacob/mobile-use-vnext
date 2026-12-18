# 同窗重叠四级梯队与 warning 验证记录

涉及实机发布；本记录随实际执行补充，未完成项不作为验证结论。

## 分诊、基线与归因

- 分诊：已确认的取舍提案；讨论、提案与独立提案审阅均在此前会话完成，本次未跳过归因、实施或验证。
- 开始时 HEAD：`2643940`，工作区干净；相对源码证据基线 `e158b5f0cf2466e4e3d03941b71773511c4c068c` 仅两份提案变化。
- 原拒绝落点：`internal/engine/point.go:154` 同窗竞争硬拒；`tap_scope.go` 与 `act_ref_evidence.go` 全量外部掩码扣除；`gesture_touch_layers.go` 中心拥有者矩形限制 pinch 范围。
- 同类核查：直接 ref、bubble、共位、同视口委托、绑定编辑器、submit_ref、scroll 双重遮挡扣除、普通坐标与坐标手势、首次终态/重复 P/status 投影。
- `act.go:342` 及 `operations.go:661` 的先构造结果再终态提交路径要求首次响应追加终态投影；只给 newResult 添加 Finished 门控不够。
- 聚焦绑定 `act.go:2742` 原函数未在无 TextSource 时检查其他显示与坐标外冲突焦点。先红用例 `TestTextPointOverlapBindingRejectsConflictingFocus`、`TestTextPointOverlapBindingRejectsOtherDisplay` 均实际失败。

## 定向测试证据

环境：Windows PowerShell，仓库 Go 工具链，`GOEXPERIMENT=jsonv2`。

- 协议先红：`go test ./internal/protocol -run TestWarningsRoundTrip -count=1`，旧 Result 往返得到 `{}`，丢失 warnings。
- 协议定向绿：`go test ./internal/protocol ./internal/mcp ./internal/client ./scripts/mcp-probe -run 'TestWarnings|TestResultFieldManifest|TestAutoRecovery' -count=1`，四包通过（协议代理执行）。
- 手势先红：`go test ./internal/engine -run '^TestGestureOverlapRelaxation' -count=1`，pinch 范围被偶然节点裁为 20×20（坐标代理执行）。
- 聚焦先红：`go test ./internal/engine -run '^TestTextPointOverlapBinding' -count=1`，上述两条用例失败（主代理执行）。

- 主代理定向绿：`go test ./internal/engine -run '^(TestTextFocus|TestTextPointOverlapBinding|TestActWarnings)' -count=1 -timeout 2m`，通过（30.147s）。包含聚焦先红转绿、running 查询不清累计、已聚焦免点、首次/重放/status 一致。
- 主代理 submit_ref 定向绿：`go test ./internal/engine -run '^TestActWarningsSubmitActualDispatchOnly$' -count=1 -timeout 2m`，通过（2.918s）；实际派发合并，确定未派发 partial 不合并提交警告。
- 主代理窗口四组合与跨窗对照：`go test ./internal/engine -run '^TestActCoordinateOverlapWindowEvidenceMatrix$' -count=1 -timeout 2m`，通过（5.597s）；已知→未知 503 零派发、其他组合及同窗切页能力边界均覆盖。
- 主代理日志定向绿：`go test ./internal/eventlog -run '^TestOverlapWarningWhitelist$' -count=1`，通过；级别/计数保留，refs/正文/坐标不入日志。
- 主代理 L3 实际入口：`go test ./internal/engine -run '^TestActRevalidateOverlapL3NewSignaturesZeroDispatch$' -count=1 -timeout 2m`（2.611s）与 `go test ./internal/engine -run '^TestActRevalidateScrollOverlapSignaturesZeroDispatch$' -count=1 -timeout 2m`（2.562s）通过；原点/原轨迹及强制重选均拒绝新增签名，零派发且不泄漏静态 warning。
- ref 代理首次旧实现复现受并行移除接口的编译错误阻断，未得到行为证据。主代理随后在本仓库 `2643940` 的临时 detached worktree 重放两条同夹具用例（仅移除旧类型不存在的等级/warning断言）：`go test ./internal/engine -run '^TestTapOverlap(Enclosing|Partial)Red$' -count=1 -timeout 90s`，完全包围 tap/long_press/text 与局部覆盖 tap 均得到 `no_safe_point`，实际失败（0.746s）。这是实施期间补取的旧基线反向对照，不伪称首次实施前已完成。临时 worktree 已删除。
- ref 代理定向回归（TapOverlap、ScrollOverlap、LayerRef、ScrollTouchLayers、ScrollOverlay、RefIntent 指定子集）通过，50.503s；保留 STOP、身份、抽屉、保护边界与旧有效覆盖。
- 集成先红：主代理 `go test ./internal/engine -run '^(TestLayerRefRebind|TestScrollTouchLayersRevalidate)$' -count=1 -timeout 90s` 复现 L1 重锚错误升为 L2、滚动拒绝遗漏 blocking_refs（11.106s）。固定重锚等级并让诊断复用原等级后，同命令通过（11.806s）。
- 坐标聚焦集成先红：`TestActPointLayersFocusTransfer` 在冲突焦点帧后错误继续轮询并写入（1.265s）。坐标绑定失败且已有真实焦点时立即退出，仅无焦点继续等待；`go test ./internal/engine -run '^(TestActPointLayersFocusTransfer|TestTextFocus)' -count=1 -timeout 90s` 通过（26.662s）。

## 审查取舍

- 接受协议代理的封闭 WarningView、严格解码与整字段 fallback 接口；要求追加字段顺序、三模式与探针 parity 覆盖。
- 接受坐标代理的窗口重验 helper；主代理接线并加固聚焦后的同任务、显示、已知窗口与冲突焦点检查。要求核查 warning refs 同窗过滤、确定序、取消检查与 pinch 背景让位。
- ref 共享 scope 重验须原地保持同级豁免，供外层 Tier 4/5 二次门禁复用；主代理负责入口接线，要求原点和重选均检查局部签名。
- 采纳 ref 代理提出的重锚/诊断遗漏，理由是现有失败回归分别证明违反禁止升级与诊断丢失；主代理修复共享路径，并向代理说明取舍。采纳协议代理的严格三模式与 parity 补测；不因审阅扩大核心判据。
- 采纳协议代理对测试解码器的只读复核意见：拒绝未知/重复/乱序 warning 字段、与 fallback 混用；增加八条反向用例，定向通过（1.166s），不改变生产契约。
- 坐标代理迁移五份旧语义用例，保留原 O refs、P 重放、跨窗与 raw swipe 对照。层序循环漏报由主代理先红复现（0.075s），普通坐标及同类手势在无可证明最高拥有者时保留原竞争集合，定向通过（0.780s）。
- 采纳滚动代理的实际缺陷修复：先取最内层再筛轴向，禁止多个不兼容分支借共同祖先逃逸；单分支保持祖先回退，但硬覆盖不得逃逸。原选择/日志回归先红（4.619s）、修复后绿（9.980s）；新增硬覆盖用例先红（0.754s）；最终选择路径定向绿（58.338s）。
- 第二轮全量发现新增被动透传对无豁免祖先的纯被动外部分支也返回真。主代理保留原直接入口 passiveAt 行为，新增 passiveThroughExempt 要求确实经过豁免层，用于新增透传；保留非直接 Tier 4/共位/委托边界。三类失败回归及 TapOverlap 定向绿（11.752s），已向 ref 代理说明原因。

## 全量测试与文档审计

本次用户明确要求跳过独立文档审核，按该授权跳过，主代理仍核对正式文档与最终实现的一致性；不将此检查称为独立审计 clean。变更 docs 相对文件链接检查通过，`scripts/generate-version.ps1 -Check` 通过（0.81.0 / 58 / 85）。

首次集中执行（主代理）：

- `scripts/test-nonengine.ps1`：19 包显式排除 engine；MCP 的旧字段分类清单、三个内容指纹失败，其余包通过。补充 warnings 分类、canonical fixture、双向文本测试解码并按实际描述/skill 内容同步指纹后，`go test ./internal/mcp -count=1 -timeout 3m` 全包通过（2.409s）。
- `scripts/test-engine.ps1`：1079 顶层用例、16 互斥且完备分组、默认同时运行，墙钟 134.4s。存在同窗节点竞争旧拒绝预期、旧日志模式、候选与窗口夹具相关失败，未将本次运行记为通过。逐项保留安全对照并修复后复验，结果继续补充。

收口结果（均主代理执行）：

- `scripts/test-nonengine.ps1` 第二次运行，19 包全部通过（MCP 1.647s，探针 18.738s）；之后非引擎源码未修改，不重复执行。
- `scripts/test-engine.ps1` 第二次运行，1080 用例、16 组，13 组通过，G1b/G1c/G1d 失败（墙钟 123.9s）。对应旧坐标断言迁移与上面的被动透传缺陷修复后，`go test ./internal/engine -run '^(TestActRecoveryCoordinateTransientRetry|TestActRecoveryRejectedDiagnostics|TestActRevalidateNestedPointRecovery|TestActRevalidationTapCarrier)$' -count=1 -timeout 90s` 通过（20.298s）。中间一次测试编译因 recordedTap 与数组比较类型错误失败，已改为坐标字段断言，没有修改实现规避用例。
- 因共享 ref 证明源码修复，再次执行 `scripts/test-engine.ps1`：1080 顶层用例、16 互斥且完备分组全部通过，默认每组 5 分钟、并发 16，墙钟 **115.4s**。G1a–G6b 所有脚本分组均为 ok。
- `git diff --check` 通过。最终主代理检查文档规则、版本与相关代码一致性；独立文档审核按用户要求跳过。

## 实现提交与发布交付

尚未提交或构建。设备预检仅发现 OnePlus（ADB 型号 PKR110）；服务转发为主机 18881→手机18880，HTTP MCP 为主机18883→手机18882，两条均属同一设备。按 User 优先、Process 回退读取对应 OnePlus 测试变量后，旧服务健康检查为 0.80.0 / contract 57，认证 status 成功、can_start=true、上一会话 ended、模式 virtual。未输出密钥，未安装或修改手机数据。

手机覆盖安装、最小实机闭环、Windows 探针磁盘替换及独立进程验证尚未执行。依赖 Agent 配置与重连由用户处理，不能以探针通过代替依赖方切换。

## 能力边界

L2 静默不代表触摸命中；同窗静态模态层、同窗口切页、同签名等量遮挡替换及有界候选搜索遗漏仍是明确边界。放行、派发 outcome 与业务效果须分别记录，单测不替代实机结论。
