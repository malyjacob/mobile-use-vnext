# 固定 full 与连续编号的主机验证

不涉及实机。按用户要求未做手机测试、发版、安装、探针替换或依赖方切换。

实现提交 `a620b60dfb32b96496e5a2564f3e728ae5194ae7`，基线 `7a1706b187a2db2803da3e44f7e6df976ef5faee`。2026-12-27，Windows amd64、AMD Ryzen 7 5700X、Go 1.27.1，PowerShell，GOEXPERIMENT=jsonv2。[归档提案](../proposals/implemented/continuous-refs-fixed-full.md)。

## 复现和定向验证

- 基线加 TestBaselineContinuousBanner，执行 `go test ./internal/engine -run '^TestBaselineContinuousBanner$'`。同 base 连续及缺席一、二帧均 n14 → n15，三帧窗口外对照符合预期。定位在原 capture.go:529–546、639–643 选中按基线重投影的提交函数，build.go:104–110 和 match.go:1211–1215 从会话高水位给缺席于 full 的节点重新发号。
- `go test ./internal/engine -run '^Test(Baseline|ActWait|ObservationContinuity)' -count=1` 复现组转绿，另发现旧 JSON/正文排序夹具依赖重投影。互换长标签和上下文页顺序，使新投影仍产生相反排序。`go test ./internal/engine -run '^TestBaselineSelectionUsesTextOrder'` 通过。留存夹具按不同保护集合测试次选。
- `go test ./internal/engine -run '^TestBaselineHistoricalFullAndForcedAgreement$'` 通过。超出近期窗口后，保留 full 能恢复，强制 full 一致，移除历史 full 则换号。连续横幅独立 ReadApply 后比对规范 JSON。显示代次、过期、STOP、等待和提交失败由相应引擎用例覆盖。
- `go test ./internal/observation -run '^TestHistory'` 及下列 shared 命令通过。覆盖候选冲突、上一帧歧义、反查竞争、父证据、任务与包、受保护输入、预算差一、取消及高水位。证明范围为合成快照和主机引擎。未穷举真实 App 页面或所有历史组合。

## 合成基准

在仓库外临时目录用 Go overlay 只读映射基线 build.go 和 match.go（由 git show 读取），排除新增 history.go，测试辅助只保留 historyFrame，基准初始投影调用基线 Candidate，历史计数置零。实现侧用当前源码。两侧使用相同的 16 行合成夹具及 tree v8 编码。可直接在实现提交运行 BenchmarkFixedFull 的 perBase 和 shared 子项重放两种算法。

~~~powershell
$env:GOEXPERIMENT='jsonv2'
$dir=Join-Path $env:TEMP 'mu-ref-bench-7a1706b'
go test -overlay "$dir\overlay.json" ./internal/observation -run '^$' -bench '^BenchmarkFixedFull$/./perBase' -benchtime=100x -benchmem
go test ./internal/observation -run '^TestHistory' -bench '^BenchmarkFixedFull$/./shared' -benchtime=100x -benchmem
~~~

每项 100 次。箭头左侧为基线，右侧为实现。扫描计数包括当前遍历及反查。两侧均无 full 回退，正文长度相同。

| 场景 | ns/op | B/op | allocs/op | 投影次数 | 补号访问次数 | 目标叶保号 | 正文字节 |
| --- | ---: | ---: | ---: | ---: | ---: | --- | ---: |
| 静止 | 286926 → 176492 | 220454 → 130852 | 1502 → 834 | 2 → 1 | 0 | 16/16 → 16/16 | 37 |
| 新增后保持 | 317952 → 181377 | 234024 → 139966 | 1597 → 887 | 2 → 1 | 0 | 16/17 → 17/17 | 137 |
| 返回 | 297683 → 205071 | 248925 → 170895 | 1614 → 974 | 2 → 1 | 50 | 16/16 → 16/16 | 37 |
| 同名重复 | 278543 → 147730 | 137258 → 89020 | 1116 → 640 | 2 → 1 | 0 | 无唯一身份分母 | 37 |
| 五份 full | 1547999 → 420675 | 919945 → 338689 | 5552 → 1691 | 6 → 1 | 58 | 16/16 → 16/16 | 37 |

只测投影、差分与编码，不含设备、网络、完整留存计划或真实 Agent 的 token。删除和重现通过横幅用例验证，未单列删除耗时。单次基准不推断端到端提速。

## 回归与审计

- `pwsh -NoProfile -File scripts/test-nonengine.ps1` 退出 0。
- `pwsh -NoProfile -File scripts/test-engine.ps1` 首轮 1224 个顶层用例、16 组，15 组通过，G5e 的 TestSnapHistoricalBaselineUsesNewDetail 失败，脚本退出 1。原夹具要求消失的非叶卡片恢复旧号并返回空差分，与确认的叶限定冲突。保留原场景专测 full 换号和两份截图的独立坐标，再用持续存在的卡片和变化内容验证旧 full 空差分与新坐标。只改测试。
- `go test ./internal/engine -run '^TestSnap(HistoricalBaselineUsesNewDetail|ReturningContainerGetsFreshDetail)$'` 通过。`go test ./internal/engine -run '^Test(?:S(?:$|[^cht])|ScrollDynamic)' -count=1 -timeout=5m` 修正后完整 G5e 通过（74.492 秒）。未重复运行其余组或整份脚本。
- 正式文档独立只读审计 clean，采纳结论，核对两份正式文档与实现、契约和链接。提案审阅四项均采纳，理由见提案 §9.3。未修改发行与契约版本。
