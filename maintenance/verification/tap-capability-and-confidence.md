# 点击能力与可信度验证

**涉及实机。** 2026-12-19，OnePlus PKR110，Android 16 / API 36，虚拟屏 1264 × 2780。基线为 `b82b0a0`，主体实现为 `03491b6a42411aa0628004e6b6a1300ba6385d17`，最终实现和发布构建为 `9383a5db7008be124559a4c5e39531c2fb4d0298`。参见[提案 §11](../proposals/implemented/tap-capability-and-confidence/proposal.md#11-实现结果)、[共识备忘录](../proposals/implemented/tap-capability-and-confidence/README.md)及[旧版同页取证](xiaoheihe-a11y-live-evidence.md)。

## 1. 结论与证据边界

- 小黑盒图文帖子底部的点赞项在普通版中成为独立的 `button`，带 `tap_confidence=inferred`。收藏和评论保留原生点击。只借入观察、归还并核对前台，没有向真实帖子发送 `act`，因而没有点赞成功或失败的业务结论。
- 受控页按事先列出的 30 个对象计数。自身点击的召回从 9/25 提升到 19/25，精确率从 9/10 变为 19/22。新增 10 个可消费目标，也新增 2 个不会消费触摸的目标。其中一个只声明标准点击，另一个与实际可点的图文容器暴露相同证据。它们都收到了屏幕输入，接收者计数均为零。
- 26 条正向路径各复位 3 次，78/78 次由预期控件接收。另有 5 条静态拒绝和 7 条认领后拒绝，均为零触摸。写入后持续变档返回 `partial`，只写一次，未点击提交。三档表达证据来源的强弱，不能预测应用是否响应。
- 本记录区分三组证据。旧版使用在手机上的 `0.81.0 / 58 / 85`。主体实现用普通版跑动作矩阵，并以同提交维护版取同帧旁证。最终实现只补严混合格式的窗口归属，另从干净提交重建普通版及 Windows 探针并复验。离线回放与实机测时分列，未将合成输入当作系统采集。

## 2. 分诊、先红与同类检查

窗口归属是缺陷。保留标准动作声明、增加局部推断和公开等级改变了可执行集合，按已确认的取舍实施。压缩政策从依赖固定制品的实际行为改成显式同步两个开关。下面行号以各行指定的提交为准。

| 对象 | 首次失败与归因 | 修正和反向对照 |
| --- | --- | --- |
| 未知窗口 | `b82b0a0` 的 `ShizukuHierarchyDumper.java:583` 把未知窗口写为 0。真实适配器 JVM 桩在 `AndroidNodeAdapterTest.java:45` 命中“未知窗口不得标成主屏”。旧 Go 还接受无可靠绑定的新标记 | 缓存命中时零读取。未命中且查空时省略显示号并标缺失，不生成窗口几何或文本来源。明确的 0、连续同窗、异窗、未知根、冲突字段、纯旧格式和真空屏分测 |
| 混合格式链 | `03491b6` 的 `internal/android/hierarchy.go:317–335,372` 允许沿祖先分别继承显示与窗口。`TestHierarchyMissingWindowRequiresContinuousProof` 先红三例，分别为中途换窗、窗口 ID 断档、仅有显示号而沿用祖先窗口 | `9383a5d` 在同一遍历里分开记录兼容值和连续同窗证明。再有明确的屏窗对可重新建立证明。三例的无标记对照保持可读。同构造的窗口元数据缺失没有在真实帖子上复现 |
| 关闭压缩 | `b82b0a0` 的 `internal/android/device.go:632,691` 传 true，GET 实见 `compressed=1`。`ShizukuHierarchyDumper.java:128–129` 只改 wrapper，随后等待会覆盖其设置 | GET、404 回退、维护旁证同为 false、深度 50，沿用单次期限。真实服务位另见 §3 |
| 动作证据 | `b82b0a0` 的 `ShizukuHierarchyDumper.java:533` 只取布尔，`internal/observation/build.go:314,354,531` 与 `match.go:118` 按原布尔构造动作和身份。跨语言用例在 Java 修好后仍报 `no declared tap: []`。`TestTapStrip` 先得 none | 标准 ID 16 精确比较，独立保存 C 与 A 的未知态。只有结构证据齐全时才推断。覆盖原生父级与声明子级、G/R/I 分离、歧义、同框、方向、临界几何、过滤前序位、异常图、取消及两万节点 |
| 协议与重验 | `TestTapConfidence` 初始拒绝未知字段。`TestActTapProofRebind` 初始在唯一重锚对象换档时仍返回 executed | 完整和阅读树分别做原子还原，校验完整定义省略、set 显式 native 和 null、候选历史深复制。四种绑定和唯一重锚核对旧证明。换档测试零派发，重锚不靠等级解歧 |

定向复现命令和集中回归命令如下。Go 使用 1.27.1 和 `GOEXPERIMENT=jsonv2`。

```powershell
./android-control/test-hierarchy-adapter.ps1
go test ./internal/android -run '^(TestAdapterXMLProjection|TestHierarchyRejectsUnboundWindowMetadata|TestCaptureUsesDisplayScopedHierarchyEndpoint)$' -count=1
go test ./internal/android -run '^TestHierarchyMissingWindowRequiresContinuousProof$' -count=1
go test ./internal/protocol -run '^TestTapConfidence' -count=1
go test ./internal/observation -run '^TestTapStrip$' -count=1
go test ./internal/engine -run '^TestActTapProofRebind$' -count=1
./scripts/generate-version.ps1 -Check
./android-control/test.ps1 -SkipWeb
./eval/.venv/Scripts/pytest.exe eval/tests -v
./scripts/test-nonengine.ps1
./scripts/test-engine.ps1
```

首轮全量暴露了 MCP 发现摘要、字段清单及旧差异夹具不一致，技能文件超出 15,000 B 限制 20 B，阅读树旧样例与动作约束冲突。观察和引擎另有合成树的父子索引断裂、不可达节点和祖先归因夹具问题，涉及引擎 G2a、G3b、G5e。修正这些夹具和预期后定向复验。连续窗口链补修后再集中跑最终全量，非引擎脚本覆盖 19 包（2 包没有测试文件），引擎 16 个互斥组共 1,086 个顶层用例，均通过，后者耗时 115.2 秒。Java 测试含生产适配器与 Go 投影对接通过，评测 65 项通过。Web 端未变化，按提案使用 `-SkipWeb`。经用户指示略过独立文档审核。提案阶段的两轮同上下文审阅与取舍见[备忘录 §7](../proposals/implemented/tap-capability-and-confidence/README.md)。

## 3. 采集与同页对照

旧版只改 wrapper，等待后 `FLAG_INCLUDE_NOT_IMPORTANT_VIEWS` 被固定 UiDevice 恢复。旧版调查中主动同步开启压缩会把同页应用节点从 80 减至 30，图标与内层消失，点击数仍为 13。这个差异解释了为什么正式请求关闭压缩。主体提交的维护版与普通版切换期间，用只读 Java 探针调用真实 `dumpWindowHierarchyForDisplay`，用不存在的屏避免采集页面，依次传 false、true、false。每次读回服务的保留标志，分别为真、假、真。常规服务不运行这段探针。

维护版使用 `./scripts/build-release.ps1 -Output build/tap-evidence -MaintenanceEvidence`，独立核验 `build/tap-evidence/manifest.json`，APK SHA-256 为 `0cc4d926ab0f3ee312c3ee8ea8cfbe4918eef3d84f6366da21b8bb105a98bbbc`。同签名覆盖后，用受控场景执行 `status → capture → export → discard`。校对服务实例、观察 ID、七个成员、长度与摘要，按 Source 对回 Capture 的索引及私有证明，再核对详细树和 compact 的公开等级。采集来源为 hierarchy，`compressed=false`，`max_depth=50`。维护版取证后已用普通版覆盖，最终发行包不含开启标志。样本只用于本地核验。

小黑盒 `1.3.375` 图文帖子使用正式 HTTP 的 `start → app(list, scope=primary) → claim → observe → inspect → handoff(restore_foreground=true) → app(list) → end → status`。每次按主屏唯一共享任务定位，借入后确认 `borrowed` 和状态保留，交还后核对同一任务恢复共享且位于主屏前台。没有用坐标兜底。旧版的 71 个详细节点和 22 个 compact 节点在新版仍为 71 和 22。变化在身份和承接位置。

| 层次 | 旧版 | 普通版 0.82.0 |
| --- | --- | --- |
| 点赞外层，147 × 126 | 无自身 tap，数字没有可冒泡的祖先 | 详细层外壳有 inferred。compact 按外层 ref 提升成一个无孩子的 button |
| 等框包装、图、数字 | 均无 tap | 均无 tap，包装没有另占一个按钮 |
| 同排两项，各 147 × 126 | 收藏与评论原生可点 | 仍为原生 button，两者没有被升级、降级或折叠到左侧 |
| 页面其他位置 | 13 个原生点击 | 详细树 13 个 native、1 个 inferred、57 个无 tap。未见额外 declared 或其他推断 |

旧版实测可确认外壳 C/A 都为假，重要性序列为外重要、包装与图不重要、文重要。图文尺寸、同排关系和参照见[同页补证](xiaoheihe-a11y-live-evidence.md)。正式响应只给出 inferred，不能由它单独读出 G 或 I、提示位和区域来源。下表的具体主规则来自带私有旁证的测试目标。

## 4. 可复核的触摸试验

用 `./scripts/build-probe.ps1 -Isolated` 构建 [TapCapabilityFixture](../../android-control/test-target/app/src/main/java/com/mobileuse/probe/TapCapabilityFixture.java)，同签名 `adb -s <设备> install -r android-control/build-probe/test-target/probe.apk`。正式引擎在虚拟屏打开 `com.mobileuse.probe`，通过入口按钮进入测试页。每次用测试目标已注册的 `com.mobileuse.probe.action.OBSERVATION_FIXTURE_UPDATE` 广播设置 `scene=tap` 和下表的 `tapCase`，等待页面重建并检查计数清零。输入只走引擎 `act`，不向 UI 注入广播动作。复验旧观察时仅重建夹具，保留动作前的原 O。

记 C 为 clickable，A 为动作 16。1/0 表示实测真/假。G 为有两个直接参照的同组图文，R 为滚动父容器内重复行，I 为独立重要图文。以下物理矩阵来自 `03491b6` 普通版。正向每一行独立观察 3 次，先检查 O ready，成功后旧 O retired、`outcome=executed`、后观察 complete。除提交外均恰有一次 DOWN、一个预期 hit、零其他 hit，无障碍动作调用为零。静态计划及内部绑定名称通过对应 Go 用例对照，设备没有单独公开内部规划轨迹。

| tapCase 与目标 | C/A 或主规则 | 实际接收者 | 命中 |
| --- | --- | --- | --- |
| main · Stable | 1/1 | Stable | 3/3 |
| main · Minus | 1/0 | Minus | 3/3 |
| main · Parent | 1/1，避开独立子项 | Parent | 3/3 |
| main · Child | 0/1，父原生 | Child | 3/3 |
| declared · Stable | 0/1 | Stable | 3/3 |
| main · Left 外层 | 0/0，G | Left | 3/3 |
| main · Left 文字 | 文字无 tap，默认冒泡到 G | Left | 3/3 |
| main · Middle | 1/1 | Middle | 3/3 |
| main · Right | 1/1 | Right | 3/3 |
| main · Alone | 0/0，I | Alone | 3/3 |
| group · Left | 0/0，重要性为假，仅 G | Left | 3/3 |
| list · Row0 | 1/1 | Row0 | 3/3 |
| list · Row1 | 0/0，R | Row1 | 3/3 |
| list · Row2 | 1/1 | Row2 | 3/3 |
| overlap · Delegate | 0/1 | Delegate | 3/3 |
| delegate · Around | 原生父委托同框 0/1 子项 | Delegate | 3/3 |
| overlap · Shared 本体 | 0/1 | Shared | 3/3 |
| overlap · Shared 文字 | 被动兄弟共位到 0/1 | Shared | 3/3 |
| overlap · Region | 1/1，避开小按钮 | Region | 3/3 |
| overlap · Tiny | 1/1 | Tiny | 3/3 |
| overlap · Covered | 0/0，I，无浮窗 | Covered | 3/3 |
| main → minus · Stable | C 保持真，A 从真变假 | Stable | 3/3 |
| main → swap · Left | G 保持，两个参照换资源 ID | Left | 3/3 |
| main → group · Left | G 保持，重要性关闭 | Left | 3/3 |
| submit · Submit | I，先聚焦再写入并提交 | Submit，2 DOWN、1 写、1 hit | 3/3 |
| submit_restore · Submit | 写后临时增加 A，恢复 I | Submit，2 DOWN、1 写、1 次临时变档、1 hit | 3/3 |

直接选择的操作单元均可在 compact 中按详细 ref 找回。Left 文字被并入按钮，详细 ref 仍可用于冒泡。Shared 被动兄弟和承接对象分别保留。受控脚本最初按编辑器资源查找，因该节点没有公开资源而在发请求前停止。随后只选唯一 input。写后恢复场景中夹具计到一次临时变档，具体两帧的先后和额度另由 `TestActTapProofSubmit` 断言。

| 反向条件，每项独立复位一次 | 原 O 与回执 | 实际变化 |
| --- | --- | --- |
| Disabled，1/0、enabled=false | ready，node_disabled | 零触摸 |
| 对 Left 文字显式关闭 bubble | ready，unsupported_node_action / target_missing_action | 零触摸 |
| main · Plain、overlap · Passive 各一次 | ready，unsupported_node_action / no_interactive_ancestor | 均零触摸 |
| cover · Covered，I 仍存在，异窗挡住 | ready，no_safe_point / blocked | 零触摸 |
| Child → child_lost，declared 消失 | retired，capability_changed | 零触摸，新节点无 tap |
| Left → solo，G → I | retired，capability_changed | 零触摸，公开值仍为 inferred |
| Alone → unimportant，I 消失 | retired，capability_changed | 零触摸，新节点无 tap |
| Stable → declared，native → declared | retired，capability_changed | 零触摸，新节点为 declared |
| Left 文字 → solo，承接者 G → I | retired，capability_changed | 零触摸，文字仍无 tap |
| group → group_lost，G 消失 | retired，capability_changed | 零触摸，新节点无 tap |
| list → unanchored，R 消失 | retired，capability_changed | 零触摸，新节点无 tap |
| Ghost、twin · Alone 各一次 | retired，executed，后观察完整 | 各 1 DOWN、0 hit、0 无障碍动作 |
| submit_lost，I 持续变为 declared | retired，partial，text_submit_not_executed / submit_target_unconfirmed | 仅聚焦 1 DOWN、1 写、0 提交，submit=not_executed |

静态拒绝均为 not_executed，未认领。7 次换证均为 `target_changed / capability_changed`、not_executed，原 O 退休并得到完整后观察。写后持续变化时 `dispatch.submit=not_attempted`。无补写、回车或补点。

## 5. 识别统计

按预先标注的“场景、布局变体、承接对象”去重，不累计重复次数。以对象自身是否有 tap 为预测，以夹具能否实际消费触摸为真值。Disabled 的原生点击证据有效但禁用，因而在这个物理口径中算 FP，执行门禁正确拒绝。主体和最终普通版结果一致，所有有自身点击的对象在 compact 均保持同一 ref 和等级。独立标注表覆盖固定的 30 个对象，没有把页面上其他临时控件加入分母。

| 预期证据组 | 对象数 | 实际 native | 实际 declared | 实际 inferred | 无 tap | 组内可消费对象召回 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 原生 | 10 | 10 | 0 | 0 | 0 | 9/9 |
| 标准声明 | 5 | 0 | 5 | 0 | 0 | 4/4 |
| 结构推断 | 7 | 0 | 0 | 7 | 0 | 6/6 |
| 有接收者但证据不足 | 6 | 0 | 0 | 0 | 6 | 0/6 |
| 普通静态展示 | 2 | 0 | 0 | 0 | 2 | 不适用 |

| 版本 | TP | FP | FN | TN | 精确率 | 召回率 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 0.81.0 | 9 | 1 | 16 | 4 | 9/10，90.0% | 9/25，36.0% |
| 0.82.0 | 19 | 3 | 6 | 2 | 19/22，86.4% | 19/25，76.0% |

按实际输出分档的精确率为 native 9/10、declared 4/5、inferred 6/7。新增 12 个目标，原生丢失 0，档位错配 0。除禁用项外的两项 FP 分别是 Ghost 和移除监听器的 Alone。双胞胎在不同虚拟会话里的屏、窗口 ID 和代次不同，核对同窗关联后，节点几何、结构、布尔、动作声明、提示位、可触区域和证明一致。监听器差异无法由这些属性辨别。真实页面不进入这张表，数字也不外推至其他应用。

6 个 FN 分别是 main · TouchOnly、unimportant · Alone、unanchored · Row1、still · Row1、group_lost · Left、child_lost · Child。它们依次缺少所需结构、重要性、重复资源、滚动父级、第二个参照、标准声明。逐个重新观察确认无自身 tap，另用受控测试页内的新 O 对自身框中心发坐标点击，各 3/3 次命中原接收者。这 18 次只证明真值，不计作 ref 成功，也没有让运行时自动改用坐标。

## 6. 成本

### 6.1 正式手机服务

比较旧普通版和最终 `9383a5d` 普通版。独立 Streamable HTTP MCP 客户端经同一设备 ADB 转发使用 both。每页先切场景并确认详细节点数和计数，再做 2 对预热、20 对有效样本。每对先取强制 full，再取允许差异的静止页面。按升序第 19 项取 p95。下表为中位数 / p95，单位 ms，差为新版减旧版。计时从发送 MCP 请求至收齐响应，合并采集、编解码和传输，不是单独的 Android 耗时。

| 页面 | 请求 | 0.81.0 | 0.82.0 | 差 |
| --- | --- | ---: | ---: | ---: |
| 小页 main | full | 62.916 / 87.697 | 65.309 / 96.625 | +2.393 / +8.928 |
| 小页 main | delta | 93.139 / 112.877 | 88.248 / 115.287 | −4.891 / +2.410 |
| 列表 list | full | 58.435 / 65.649 | 76.691 / 100.309 | +18.256 / +34.660 |
| 列表 list | delta | 89.893 / 101.477 | 87.315 / 105.375 | −2.578 / +3.898 |
| 大页 large | full | 76.689 / 144.158 | 82.335 / 96.852 | +5.646 / −47.306 |
| 大页 large | delta | 111.067 / 144.553 | 115.498 / 140.229 | +4.431 / −4.324 |

| 页面 | 详细节点 | compact 节点旧→新 | full 文本 B | compact 树 JSON B | delta 文本 B | delta 树 JSON B |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| main | 39 | 22→24 | 594→783 | 1510→1879 | 44→43 | 54→53 |
| list | 30 | 13→12 | 470→501 | 1144→1172 | 44→44 | 54→54 |
| large | 293 | 243→243 | 4322→4316 | 12163→12157 | 44→44 | 54→54 |

字节按 UTF-8 的 tree 块（含末尾换行）和紧凑序列化的树对象分别计，不含完整响应信封。各组字节数中位数等于 p95。ref 和 base 位数也占空间。两版这六组各 20 对均无失败、超时、超限或非强制 full 回退。列表 full 的时延增幅最大。顺序采样包含设备调度波动，不据此推断单个阶段的因果。正常路径沿用一次层级请求，没有新增补抓或放宽容量。

### 6.2 同源离线分段

用 `git archive` 解开 `b82b0a0` 和 `9383a5d` 的 Go 模块与 internal，在仓库外放入临时的 `TestTapCostReplay`，以 `GOMAXPROCS=2 go test ./internal/android -run '^TestTapCostReplay$' -v -count=1` 运行。每页使用同一份维护版 XML。旧版输入仅去掉新增 XML 属性，沿用旧解析和投影。新版逐项核对重算的 TapProofs 与维护帧相等。旧 XML 字节是同源还原值，并非旧手机导出的字节。每页 10 次预热后取 100 次，用 Windows 10 MHz 性能计数器计时。普通时钟在短阶段出现大量零值，未采用该轮读数。每格为中位数 / p95，单位 µs。

| 页与版本 | XML B | 快照 B | 解析与接根 | 准备证明 | 新建完整树 | 快照计量 | compact 与文本 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| main 旧 | 19318 | 41329 | 446.55 / 800.80 | 无 | 45.65 / 84.30 | 133.25 / 253.00 | 20.90 / 33.90 |
| main 新 | 20735 | 48694 | 532.35 / 999.90 | 12.30 / 25.50 | 48.65 / 144.50 | 158.20 / 307.30 | 24.75 / 44.80 |
| list 旧 | 15332 | 32449 | 344.10 / 660.50 | 无 | 32.85 / 50.00 | 102.95 / 145.20 | 13.85 / 19.90 |
| list 新 | 16424 | 37980 | 402.70 / 710.80 | 9.85 / 18.20 | 36.00 / 65.70 | 122.85 / 215.80 | 15.50 / 31.20 |
| large 旧 | 137996 | 299195 | 3520.45 / 3727.00 | 无 | 294.15 / 356.60 | 1516.60 / 1705.80 | 138.60 / 200.60 |
| large 新 | 148563 | 352009 | 4123.10 / 4876.10 | 73.75 / 311.90 | 555.65 / 801.40 | 1385.00 / 1903.60 | 143.95 / 531.20 |

快照取 `SnapshotCost` 的确定性 JSON 计量，不等于堆内存。完整树每轮用新 Builder，不含跨帧保号。最大样本的 XML 增加 10,567 B，计量快照增加 52,814 B。大页没有新增动作也会有原始属性和证明表开销。

## 7. 普通版交付与独立验证

最终构建的工作树干净。先核实 `adb devices -l` 和 `adb forward --list`，复用本机 OnePlus 的 `18881 → 18880`、`18883 → 18882`，无活动会话且前次收尾完成。使用同签名覆盖安装，不卸载、不清库。首轮自动审批拒绝了写入探针私有配置的组合命令，另一次拒绝了认证和安装合并执行。改为分开核验、安装及启动，探针通过仅当前用户可读的临时命名管道接收配置。凭据不落盘、不置于参数中。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
adb -s <已核实设备> install -r build/release/control.apk
adb -s <已核实设备> shell am start -W -n com.mobileuse.vnext/.MainActivity
./build/mcp-probe.exe -transport http-remote -config <当前用户私有管道路径> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

| 核对项 | 结果 |
| --- | --- |
| 源码与版本 | 手机、Windows 均为 `9383a5db7008be124559a4c5e39531c2fb4d0298`，source_dirty=false，0.82.0，契约 59，Android versionCode 86，正式 maintenance_evidence=false |
| 目录 | 14 个工具，SHA-256 `5da88484175285a55abd28103cc144dd66b27bdd72e9607e7525166d23b58929` |
| APK | 24,087,944 B，SHA-256 `2e27275bac7190b00cf6b47267cfaee0bfefc0fa6bcb5ebefa9885a0bc19b6a1`，已安装 base.apk 完全相同 |
| 签名证书 | SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7` |
| 磁盘上的 Windows 探针 | `build/mcp-probe.exe` 10,283,008 B，SHA-256 `5f7af9a083d23d781c73e1e1f81ccb7dfabbe20a3529d0f59752e107447cb6fb`，主机清单核验通过 |
| 恢复 | 启动控制 App 后服务实例变化，原私有接入配置仍可认证，can_start=true，普通版维护入口返回 404。没有读取或逐项比对 App 私有数据 |
| 独立进程 | `RESULT PASS`，发现说明 18,690 B，目录和两份清单一致。含协议协商、认证与 Origin 对照、虚拟屏会话、tree v6、inspect v4、BACK、结束与取消回收 |
| 依赖方 | 未改宿主配置、外部技能副本或强制重连。独立进程的结果不代表其他 Agent 已切换 |

**专项客户端。** 默认探针结束后，分别通过独立 Streamable HTTP MCP 客户端（both，协商 2025-11-25）和正式 HTTP 执行正向、反向共四个独立会话。先在新任务中选择原生或声明基线入口，取 full，再让夹具仅翻转同一 Stable 按钮的 C。MCP 在每个响应内对照正文及 structuredContent。短 base 展开为同会话完整 O，检查 full 中原等级与同一 ref，再应用差异，不跨会话或在 delta 上叠加。

| 方向 | 同一 ref 的变更 | 还原和动作 |
| --- | --- | --- |
| native → declared | 只有 `tap_confidence=declared`，JSON set 同值 | 24 个 compact 和 39 个详细节点逐一对照。Stable 命中一次，下一 O 点 Left 后累计 2 DOWN、2 hit、0 无障碍动作 |
| declared → native | 只有 `tap_confidence=native`，JSON set 显式 native | 独立的 declared full 作为基线，恢复后完整定义省略 native。两个接收者仍各命中一次 |

最终版首次专项脚本错误地要求 base 必为最近一次 full。收到引用其他 O 的单字段 delta 后，脚本在输入前终止并正常结束会话。改为保留同会话的所有 full，要求被选中的完整树、ref 与原等级完全一致。复验四个会话都通过，本次选中的是最近 full。首次中止的那份基线没有留存，不计为通过。最终版另重跑 30 个标注对象、三页成本和真实小黑盒只读闭环。最后一次归还结果为 executed，前台恢复 confirmed，任务归属和前台再次核对一致，end 后状态为 ended / cleanup complete / can_start=true。

## 8. 范围与清理

- 没有为了验证推断去点击真实帖子，也没有据此推断实际业务效果。真机没有强造缺失窗口或 STOP 竞态，相关证据来自适配器、可控输入和 Go 回归。
- 使用现行预算及已有边界用例，未在手机上构造每个字节限额的邻界值。采集次数由共享入口和请求测试核对，未把内部分段计数插桩放进正式 APK。
- 维护槽已释放，最终普通版关闭维护入口。原有的两条转发保留。临时脚本、受控样本、离线回放目录和进程私有管道均清理。仓库和发布附件不含原始业务树、日志、截图、令牌、测试目标或维护版 APK。
