# diagnose 会话自检交付记录

实现 `6bf2dc17dd55f0c334de21a02df3ff79af36e9a6`，基于 af8c7bf。[提案及偏差](../proposals/implemented/diagnose-session-self-check/README.md)。按已确认的契约取舍实施。原保留记录窗口无法表达淘汰前累计，采用引擎登记、一次封账和不可变分布快照，查询在锁外投影。

## 主机验证

Windows amd64，Go 1.27.1，GOEXPERIMENT=jsonv2。执行 scripts/generate-version.ps1 及 -Check、go run ./scripts/toolcatalog。旧请求、窗口、预算夹具先暴露差异。旧引用边界可产生 16437 字节，按用户确认只限诊断节点引用 64 字节，65 字节拒绝。最坏组合夹具由 16911 裁到 16310 字节。TestDiagnoseCumulativeEviction 使用容量 4，start 后登记 260 次，淘汰 257 条仍保留首错。覆盖换代、同名引用、重复封账、STOP 与迟到候选。

- `pwsh -NoProfile -File ./scripts/test-nonengine.ps1` 首次失败于五项旧目录、说明和文本夹具。确认移除 detail 可还原旧结构指纹，更新基线后 `go test ./internal/mcp ./internal/protocol -run 'Test(DiscoveryContent|DiscoverySchemaStructureBaseline|ToolDescriptionsAreCallerOriented|TextTerminalQueries|ResultToolSectionOrder|CatalogFingerprintBaseline)$'` 通过。未重跑整套。
- `pwsh -NoProfile -File ./scripts/test-engine.ps1` 1279 个顶层用例，16 组全过，83.2 秒。linux/arm64、CGO_ENABLED=0 下 `go build ./...` 通过。定向 go test -race ./internal/engine -run TestDiagnoseDistributions 需要 cgo，开启后缺 gcc，未取得结果。
- Ryzen 7 5700X，`go test ./internal/engine -run 'TestDiagnose(Distributions|NodeIdentity)' -bench BenchmarkDiagnoseStream -benchtime=100ms`，0/256/512/8193 档 ns/op 为 9.952/1857/3750/110723，B/op 为 0/32/32/32，分配 0/4/4/4。
- `go test ./internal/engine -run 'TestDiagnose(StageTotalsAndTimeouts|StopComparison)' -bench BenchmarkDiagnoseSnapshot -benchtime=200ms -v`，同序 ns/op 为 6597/76964/98633/439571，ns/lock 为 1063/45861/48932/31436，B/op 为 4675/46893/46917/47449，分配 28/107/107/107。撤权中位数两档均落在计时分辨率内，不能推断零成本。TestDiagnoseConcurrentRootMemory 九个饱和阶段根、32 快照一次堆差 5253744 字节，不能推断手机峰值。

## 发布与实机

干净实现提交上依次以 pwsh -NoProfile -File 执行 scripts/build-release.ps1、scripts/verify-manifest.ps1 -Manifest build/release/manifest.json、scripts/build-host-tools.ps1 和后者 -VerifyOnly。双清单同实现提交，0.110.0 / 80 / 116，MCP 2026-07-28，14 工具 bdaddaba599df51adaf95507422a8571d841ff2cbbdd50d2de06c7493cb026a2。APK 25415048 字节，SHA-256 bc9d9ac1274c1d2f75e0d0c228f947d952dc515df7fcedc5705508e80d89a515，签名 85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7。build/mcp-probe.exe 磁盘 SHA-256 从 bc3fa06b47194a7875bdd1c340c764cd68e11783af8d5152f2a726957708380c 变为 4bed0039728268872378d3d931da042f1aa0b0cca10437bac3a569fc7cfbfef7。

adb devices -l、adb forward --list 确认 OnePlus PKR110 和既有 18881→18880、18883→18882。执行 adb -s <serial> install -r build/release/control.apk 成功，保留私有数据，am start -n com.mobileuse.vnext/.MainActivity。/health ok，status 可启动。独立执行 `build/mcp-probe.exe -transport http-remote -config <外部临时文件> -result-mode <模式> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json`，both、text、structured 均 PASS。另在 both 前后比较服务实例 ID 相同，目录名称、说明与 schema 一致。临时配置已删除，原有转发保留。未切换依赖 Agent。

HTTP 虚屏空白页先得 timeout/unknown 1020 ms，诊断一致。受控场景 start P4439_5 / O4439_19，默认与详细查两引用均 original_record，会话仍仅登记 1。app.open com.mobileuse.probe 后 wait_for 精确不匹配、unique、timeout_s=1，回执与 P 诊断同为 timeout/unmet 1022 ms，错误 0→0。act key BACK executed，O4439_21 的 claimed_by=P4439_8，P 的 input.claimed=true，输出 O4439_22 来源同 P，quality stable，5 阶段。窗口共 4 项操作，7 阶段，performance 存在，1 事件、4 时间线项。end executed，间隔 500 ms 查询 last_session 均为 3279 ms。

## 审阅与范围

采纳草案审阅的真实登记口径、归属复核、完整调度项、实例号、受限字段和别名，防止误计、跨租约关联及反解漂移。按仍可定位记录选窗，压测 AVL 快照并标出失效来源。正式文档独立只读审计采纳 integration.md:243 旧窗口修正及 runbook.md:12 排队查询 detail 说明，以匹配引擎选窗和查询条件，复检 clean。未逐项执行 05 全矩阵的破坏性变异、所有阶段和模式交叉验证，独立探针抽查关键语义。未取得 Android 耐久、峰值或竞态检测证明。
