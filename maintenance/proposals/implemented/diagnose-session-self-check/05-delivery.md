# 05 实施、验收与交付

回到[主文](README.md)。本册是执行顺序和验收门槛。没有用户对整份提案的确认，停在评审阶段。任何测试结果均须实跑，不能把下表改写成已通过。

## 1. 逐步执行

| 步 | 先看与先测 | 再改 | 完成条件 |
| --- | --- | --- | --- |
| 1 基线 | git status、HEAD、AGENTS、maintenance/process.md、release/versions.json；搜索 DiagnoseRequest、DiagnosisView、diagnosis.、timeline v1、own_records 及 OperationFinished | 列出所有生产和测试消费者，检查是否已有其他版本变更 | 每个字段能对应 01、02、03 的来源，版本冲突先处理 |
| 2 协议 | 原严格接入、结果反解、schedule 校验、客户端测试 | 新增 detail、诊断分支及反向校验。先建最小和最大合法结构夹具 | 三种请求两种密度均能编解码，非法组合拒绝 |
| 3 纯函数 | 先测分位、样本优先级、时间线、引用集合、上限 | 实现不依赖设备或引擎的统计辅助类型 | 旧快照不变，溢出分位和重复事件都有反例 |
| 4 权威路径 | 标出所有直接终态，STOP 冻结与恢复路径，先测 02 表格 | 绑定统计归属、P/O 安全字段、阶段计时和一次封账 | 小容量下淘汰、重复、换代及迟到结果符合下表 |
| 5 查询 | 先用两个 Agent、两代会话固定窗口 | 重写 diagnose.go 的选窗和投影，锁外排序和预算裁剪 | 三入口保留原授权边界，不读取设备 |
| 6 MCP | 检查 internal/mcp/result_text.go、schema.go、result_text_test.go、scripts/mcp-probe/checks.go 和 probe_test.go、result_modes_test.go | schema、工具说明、文本块识别、逆解析、桩服务、独立探针与目录指纹校验同步 | 文本、结构化和混合模式语义一致，不能删除旧断言后只测 ok |
| 7 收敛 | 扫描 docs、scripts、eval、版本源与当前实际消费者 | 按真实影响更新正式文档、生成版本、加回归与验证计划 | 正式文档独立只读审计 clean、主代理全测完成 |
| 8 发布 | 先提交实现，提案状态不动 | 按 §4 部署验证，补记录后归档 | 两个不同提交、主机磁盘替换和独立进程验证分别有证据 |

优先复用引擎测试夹具、受控时钟和工作屏障。不得为更快出结果放宽超时、清库或关闭严格校验。新增引擎测试名称要落在现行分组中，用脚本自检确认互斥与并集。开发中只跑改动范围的定向测试，最终全测按 §3。

## 2. 验收矩阵

| 编号 | 输入与操作 | 必须核对 |
| --- | --- | --- |
| C01 | 空对象、detail=false/true、本人 O/P 分别走 HTTP 和 MCP | 默认等价，显式有效引用按原规则续租，无参不续租，零设备调用、零新增 P |
| C02 | null、1、字符串布尔、Detail、重复字段、尾随值、非法引用、未知字段 | 严格拒绝，不能先解入宽松 map 再丢重复键 |
| C03 | 他人和未知 O/P 以及已淘汰 ID，两种密度 | 完全相同 record_unavailable，无 ID、时间、收尾或序号泄露 |
| C04 | JSON 成员乱序、缺必填、超计数、未知枚举、重复键、互斥分支混合 | 合法乱序通过；非法反解失败。0、false、空 issues 保真 |
| A01 | start、一次普通 P、重复同 P、status、diagnose、无 P 请求 | 首个 start 计一次，重复与查询不增加计数。工具数合计等于 total |
| A01b | 活动期 notify、重复 notify、inspect、status、diagnose、keepalive | 仅新增两个 P，正文和标题不进入诊断 |
| A01c | A 活动、B 的 start 被拒，B 对自己的 P 详细查询 | 只见本人的拒绝，不见 A 的 origin、时间、收尾、边界事件；A 租约不变 |
| A01d | 小容量下淘汰后由同一 Agent 重用旧 ID，保留旧代表、慢样本及 O | 默认和详细 O 都必须显示 source.retained=false，旧样本 retained、claimed_by_retained 均 false，新 P 单查仍按新记录，不能交叉续租 |
| A02 | 在小容量夹具中让首个失败 P 被淘汰，再跑超过 256 个真实登记 P | 首错仍在累计表，事件 retained=false，指定查询不可用。删除累计逻辑必须使本项失败 |
| A03 | 同一 P 两个 warning、重复同码和未确认 PendingWarnings | 最终每码每 P 一次，未确认不计，errors 不增长 |
| A04 | app 查询超时、无错取消、取位前退出、shell 正常结束及恢复合成、end 占位删除 | 每个真实终态一次，无终态占位不计，恢复不重计，queue_timeout 与 queue_full 分开 |
| A05 | STOP 发生在候选完成与提交之间；旧工作冻结后换代再迟到 | 不发布旧 O，旧 P 最多一次，未完成阶段不补值；新会话数字不变，STOP 无新增等待，原交接上限不变 |
| A06 | 两个 Agent，先后两次会话，end 后再查询、旧 cleanup 迟到、服务进程恢复 | session → last_session → 新 session 正确。无关 Agent 不见数据。重启不伪造 full_session |
| A07 | 跨会话调度、缓存命中及未命中、无归属操作在会话前/内/后创建 | schedule 与 queue 各按定义。会话外不串入，历史提示不占主组 |
| P01 | 独立等待 timeout/unmet/8026ms 的合成终态、timeout/met、纯稳定、省略条件、显式 unknown | trigger、condition、耗时、匹配数与原事实相同。issues 不因等待超时增长；删除 Wait 投影后失败 |
| P02 | act 主动作成功附加等待超时、后观察失败、图片失败 partial、连拍失败、uncertain 后观察成功 | 各层互不覆盖。原 outcome 不变化，未发布不得报 O，图片失败保留已发布 O |
| P03 | 静态拒绝和真认领、文本换行、回读长度不符、scroll 效果、自动恢复、独立 watch | claimed 与当前有效性分开，method/效果/警告保持原证据，不宣称消息已发 |
| P04 | O 预算导致原 O 淘汰，保留产生它的 P | P 的冻结摘要与首响一致，retained=false，O 不可查，内存对象不再被 P 引用 |
| O01 | 前一帧与选中 base 不同，full、delta、matched_base、detail_only | previous 和 base 不混，未产生 visual 不补值，节点数使用逻辑树 |
| O02 | A={n1,n2}，B={n2,n3}，含无 ref 节点；首帧、跨代、相同内容引用更换 | retained=1、created=1、retired=1。无比较对象缺省而非全 0；节点总量与引用数可不同 |
| O03 | ready、claimed、retired、expired、未认领直接取代、源 P 已淘汰 | 来源和消费者分别可查，不能复活授权。正常 client_end 不添操作错误 |
| M01 | [0,1,2,3]、单值、重复、长尾、容量 2、8193 个不同值 | p50=1、p95=3，容量边界按 03，根快照与并发写隔离，缺失不作 0 |
| M01b | 满容量后更新已有键，旧 AVL 根并发读取，测同时保留快照的内存峰值 | 旧频次不变，新根正确增加；不触发新键溢出 |
| M01c | events_limited、stages_partial、metric_limited、arithmetic_limited 分别触发并跨模式往返 | 标志只在合法位置，分位界限成对，错误的单值并存、非完整 schedule 必须拒绝 |
| M02 | 两个 P 分别完成 2、3 次 capture，含嵌套 wait | count=2，calls=5，阶段不相加，失败与未开始分开，冻结无数据竞争 |
| M03 | 反序完成、相同时间、9 个普通成功、重复同码、超过 32 键、6 个慢操作 | 时间线按完成序号留末 8，正常成功不挤掉代表异常，events_limited 与组计数一致，slowest 保留前 5 |
| M04 | 并发查询、发布、STOP 和饱和频数树 | 记录分配、查询时延、锁持有和 STOP 对照。用屏障卡住锁外分位/编码，STOP 仍可完成原撤权；不能读可变树 |
| B01 | 生成最长合法字段组合、最大事件、完整 schedule 与多组统计 | JSON ≤16384 字节，按序裁剪，块计数正确，结构化和文本等价；滚动本身不截断 |
| B02 | 注入独特标签、selector、文本、命令、异常字符串、图片标记 | HTTP、MCP、探针报告、日志和账本均无测试标记，不增加原始事实持久化 |

对实际超时入口确认真实生效预算。只在确定性夹具复现 8026，不要求实机恰好该值。涉及 shell 仅在测试目标是其超时分支时用允许的请求短时限。Go race 在支持的环境按改动路径运行，未运行如实记录。基准比较相同输入下 0、256、超过 256 个操作，满流与典型流分别报告 B/op、allocs/op 和延迟，不用单次跑分声称性能保证。

## 3. 代码和文档收敛

- 只在 release/versions.json 手改版本，沿 docs/release.md 执行 ./scripts/generate-version.ps1 与 -Check，核查 Go、Java、XML、目录指纹与契约。正式文档只写已具备的行为。尤其替换旧 own_records、since_start、timeline v1 和旧默认调度说法。
- 实现阶段对所有涉及 docs/ 的文件按 AGENTS 第 15 条发起独立只读文档审计。等待结论期间不动审计文件，修正后复检。与提案审阅分开。提交说明注明审计及意见取舍。
- 主代理在收敛后集中执行下列命令，等待完成，不轮询、不反复碰结果。记录真实命令和失败。若失败，先定位，再针对实际修复回归。不得把 Windows 当作设备耐久证据。

```powershell
$env:GOEXPERIMENT = 'jsonv2'
./scripts/test-nonengine.ps1
./scripts/test-engine.ps1
```

然后按项目约束确认 linux/arm64、CGO_ENABLED=0 构建。先提交实现，保持提案状态。主代理亲自完成后续全量测试、实机部署与判定。

## 4. 发布和最小实机闭环

按[发布](../../../../docs/release.md)和[运行手册](../../../../docs/runbook.md)核对当时脚本。以下为顺序示意，均由主代理执行。

```powershell
git status --short
git rev-parse HEAD
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
adb devices -l
adb forward --list
```

1. 工作树干净，两个清单同一实现提交，版本、contract、APK 大小与 SHA-256、签名、MCP 协议、工具目录、Windows 探针哈希均核验。任一不符停止发布，不跳清单。记录 build/mcp-probe.exe 已实际替换。
2. 默认复用 OnePlus 场景。确认目标序列号及已有转发，使用 adb -s <serial> install -r build/release/control.apk，保留私有数据。签名或配对失败不得卸载、清库、删账本。打开控制 App，确认服务和手机 HTTP MCP。
3. 按运行手册转发服务端口及 HTTP MCP 端口，复核两条均归目标序列号。再按 AGENTS 第 26 条读取 MOBILE_USE_TEST_TOKEN_ONEPLUS（若用户指定 Redmi 换对应变量），先 User 后 Process。不跨设备试密钥，不回显、不入命令行、日志和记录。缺失或核对后 401 请用户检查变量。私有配置放仓库外，用后删除。
4. 用核验后的新探针独立进程跑 /health、status、工具目录、手机 HTTP MCP。文本与结构化模式均检查，先核对同一服务实例。受控测试界面建会话，记录首 O/P；各查默认和详细，确认全程计数和无额外设备工作。用明确不匹配的无敏感目标短等待触发 timeout，对照原回执与 diagnose(P) 的 trigger、condition 和 elapsed_ms，错误计数不因 timeout 增长。
5. 对受控无副作用目标做一次会发布 O 的 act，检查输入 O 的 claimed_by、输出 O 的来源、P 摘要和 quality。检查详细阶段、性能、事件、时间线区分。end 后无参应为 last_session 且 elapsed_ms 停止增长。若原 O 已自然淘汰按记录不可用处理，使用夹具证明强制淘汰边界。只验证真实改变的路径，不在生产应用重复发送或提交。
6. 记录磁盘替换、独立进程看到的新契约及两端口、实机观察、未覆盖项各自结果。依赖 Agent 的配置与重连默认用户负责，不能把独立验证写成全部依赖方已切换。恢复仅本次新建的临时转发与配置。

## 5. 归档

在 maintenance/verification/diagnose-session-self-check.md 写实现 hash、测试与设备环境、脱敏命令、结果和取舍。再补主文 §11.1/§11.2，说明任何缺口和审查采纳情况。完整目录移入 implemented/，重写跨目录链接并检查每个分册。单独归档提交。未取得用户实施确认前，以上各步均为计划。
