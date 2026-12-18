# 维护观察证据导出：实现与实机验证

日期：2026-12-18。**涉及实机**；原始 XML、节点树、工具响应和私有证据包均在仓库外保存。

## 1. 分诊与范围

本变更是用户确认的诊断能力取舍，不是贴吧点击缺陷修复。按已审阅提案实现请求内一次采证、
全服务一个 O、XML 8 MiB、成员总量16 MiB、30分钟保留及 STOP 后同 Agent 历史导出。
不修改 Android 采集参数、公开能力投影或 ref/坐标点击授权语义。

实现提交：

- `014e1b3a1621208d0ccc80bf048bcae5324b0c61`：完整采证、HTTP、构建、下载校验与文档。
- `8443e92a92d8cfc203fa1ea20c4386fae5d0b35e`：实机发现的未知时间省略修正。

最终发行0.80.0、contract57、Android versionCode84。普通 APK 与 Windows 探针由第二个提交构建；
两条贴吧采证使用第一个提交的维护 APK，后续差异只涉及空/未知时间的JSON省略。

## 2. 实现落点与审查处理

| 事项 | 落点 |
| --- | --- |
| 单次原 XML 旁证，普通 Capture 不持有 | `internal/android/device.go` CaptureWithEvidence；`rpc.go` fetchHierarchySource；`internal/device/types.go` CaptureEvidence |
| 复用 Observe，最终 O 同锁绑定 | `internal/engine/observe.go` observeRegistered；`capture.go` publishTreeAttempt |
| 唯一槽、代次、P 指纹、历史导出 | `internal/engine/evidence.go`；`operations.go` 跨入口重复 P |
| 受控维护 HTTP 与发送期限 | `internal/httpapi/evidence.go` |
| 签名构建开关及既有配置同步 | `android-control/build.ps1`、SelfDeployConfig/Manifest/Supervisor、服务配置及发布核验脚本 |
| 仓库外私有保存及 TAR 校验 | `scripts/export-observation-evidence.ps1` + `scripts/evidence-export` Go 辅助程序 |

Huygens 独立只读实现审查发现项均采纳；理由是直接补足已确认的取消、预算、生命周期和交付边界，
没有扩大诊断范围。以下缺陷先由定向用例失败证明，再修正：

| 原问题与根因 | 先红用例／修正位置／同类核查 |
| --- | --- |
| AfterFunc 异步传播取消，提交未直接检查原请求 ctx | TestEvidenceRequestCancellationBeforeCallback；`capture.go` 最终提交门禁直接检查；核查初始准入与槽取消，STOP 原 work 门禁保留 |
| ready 前没有保证 manifest 能放入保留预算 | TestEvidenceManifestPreflightBeforeReady；`evidence.go:311` 锁外预验动态字段上界，提交只作有限长度计算；核查正文与 manifest 合计边界 |
| 已关闭句柄的闭包仍引用旧槽正文 | TestEvidenceClosedHandleReleasesSlotReferences；`evidence.go:114`/`:370` 清除槽、句柄与闭包引用；核查 discard、到期、导出在途及 Shutdown |
| capture 响应未使用普通15秒交付期限 | TestEvidenceCaptureUsesDeliveryDeadline；`httpapi/evidence.go:129` writeJSONDelivery；核查维护状态与二进制导出的独立预算 |
| handler 退出时取消回调仍可访问 ResponseWriter | TestEvidenceWriteCancellationJoinsCallback；`httpapi/evidence.go:173` done 通道收束；不把网络等待加入 STOP |
| jsonv2 omitempty 未省略 time.Time 零值，empty status出现0001年 | TestEvidenceUnknownTimesAreOmitted；`evidence.go:28` 等三处改 omitzero；核查三个可选时间，manifest 必填时间保持原语义 |

另采纳元数据补全、完整同帧链与代次复用测试、capture请求前排他创建.partial建议。
实现审查最终clean；第二提交小修正复检clean。Galileo独立只读文档审计发现源码基线、来源号导出
例外、双向P语义三处漂移，均修正并复检clean；第二提交确认既有文档clean结论保持有效。
审阅者未改文件、未委派、未代跑测试或实机。

## 3. 主代理执行的测试

Windows、Go1.27.1、GOEXPERIMENT=jsonv2、JDK17。

| 实际命令 | 真实结果 |
| --- | --- |
| `go test ./internal/engine -run '^TestEvidence' -count=1` | 初次缺少能力接口而编译失败；实现后通过；审查缺陷另有上述真实断言先红结果 |
| `go test ./internal/android ./scripts/evidence-export -run '^TestEvidence' -count=1` | 通过：真实 parser 输入、legacy回退、XML恰好8MiB/超1字节、TAR哈希/截断/尾部及归属校验 |
| `go test ./internal/httpapi ./cmd/device-service -run '^TestEvidence' -count=1` | 通过：默认关闭、认证/版本/实例、严格JSON及配置兼容 |
| `android-control/test.ps1 -SkipWeb` | JVM测试通过，包含维护开关渲染和原令牌/路径保持断言 |
| javac `--release 8 -encoding UTF-8` 编译四个变更的SelfDeploy类，classpath为Android37平台jar、既有类与固定依赖 | 通过；正式APK随后也完整编译通过 |
| `scripts/test-nonengine.ps1` | 首次失败：忽略目录build中3项既存临时Go源码被go list纳入；其余正式包通过。把3项原样移到build/_evidence-test-preserved后重跑受影响脚本，19包全部通过 |
| `scripts/test-engine.ps1 -TimingReportPath build/evidence-engine-test-timing.json` | 014e1b3：1047个顶层用例、16个互斥组全部通过，墙钟128.9秒；只执行一次完整引擎脚本 |
| `go test ./internal/engine ./internal/httpapi -run '^TestEvidence' -count=1` | 8443e92序列化小修正后通过，engine9.062秒、httpapi0.060秒；未重复与其无关的全量路径 |

计数写入器验证精确预算与超限；manifest预验、总成员计数、同帧标记、Source最终映射、取消、
P复用、旧discard、在途计费、到期门禁均有定向测试。未把“编译失败”视作贴吧根因先红证据。

## 4. 构建与交付

主代理依次执行：

1. `scripts/build-release.ps1 -MaintenanceEvidence -Output build/release-maintenance`，
   `scripts/verify-manifest.ps1 -Manifest build/release-maintenance/manifest.json`：通过。
2. 对已核对的OnePlus以 `adb -s <OnePlus序列号> install -r build/release-maintenance/control.apk`
   覆盖安装：Success，无卸载/清库。用户打开控制App恢复后台后，health为0.80.0、维护status为空槽，
   手机MCP可用，原接入凭据继续有效。
3. `scripts/build-host-tools.ps1` 替换Windows探针。初次VerifyOnly因默认build/release仍是旧版拒绝；
   构建同源普通APK后核验通过。8443e92又重新构建普通APK和主机探针，
   `scripts/build-host-tools.ps1 -VerifyOnly` 同时核验普通手机清单及主机清单通过。
4. 实机采证完成并显式discard两包后，核验8443e92普通清单并 `adb install -r build/release/control.apk`：
   Success。用户再次打开App，新实例建立；两个维护端点POST均返回404，手机MCP can_start=true，
   旧会话cleanup四项confirmed。

| 制品 | 源码提交 | SHA-256 |
| --- | --- | --- |
| 维护APK，maintenance_evidence=true | 014e1b3 | ff72c981a2575f3e257f6210930e6716bff7b82152e6822f59c70733900172a1 |
| 最终普通APK，maintenance_evidence=false | 8443e92 | 2c31ce04b192fb4ee56b47c9cda48ec3807a282680fed050377ddf8c2696d579 |
| Windows mcp-probe.exe | 8443e92 | ba608b68614a51b2711762873b7ae21f9f027ff1f3f13b139fe309205b40247a |

制品清单核验发生在对应实现提交的干净工作树，之后仅归档维护记录。不能用归档提交号冒充制品源码号。

**独立探针进程验证未执行。** ADB设备与两条转发已核对，OnePlus用户环境密钥可用；但创建仓库外
临时私有配置并运行 `mcp-probe -transport http-remote -suite smoke` 的整条命令被自动审批拒绝，
只给出“blocked by policy”，未执行该命令、未生成临时密钥文件。用户明确同意调整本次交付范围并记录
此缺口。磁盘替换与清单核验通过不等于独立进程验证通过。连接的手机MCP恢复并完成本记录所列闭环；
未宣称所有外部依赖方都完成配置/重连。

ADB启动控制App也曾被同一审批拒绝，由用户手动打开；没有换命令绕过。

## 5. 贴吧同帧取证事实

OnePlus PKR110；贴吧22.15.5.0/versionCode370083072；virtual1264×2780。
两条路径均沿连接的 `mcp__mobile_use_oneplus__` 工具操作；只有新增维护HTTP负责请求内采证与历史导出。

| 路径 | 输入O／ref／拒绝P | 立即后观察／坐标P | 结果 |
| --- | --- | --- | --- |
| 我的收藏 | O3226_5 / n206 / P7253_5 | O3226_6 / P7253_7 | ref unsupported_node_action/no_interactive_ancestor、not_executed/admission；坐标executed，进入收藏列表 |
| 我关注的吧→全部 | O3226_10 / n438 / P7253_10 | O3226_11 / P7253_12 | 同类ref拒绝；坐标executed，进入我的吧及关注列表 |

两次均省略bubble。操作前full、详细目标/完整祖先树、工具完整请求/错误/details/recovery/status和
立即后观察均保留在仓库外；坐标使用错误返回的中心且核对当前目标后独立执行。
目标及相关祖先的几何与动作前后相同；第一页面上层匿名 ref 有变化，第二页面无关推荐内容轮换，未声称整条路径或全页面不变。

| 原始包事实 | 收藏 | 全部 |
| --- | --- | --- |
| XML字节 | 114647 | 317722 |
| 完整成员字节 | 364716 | 975430 |
| XML/RawNode数 | 243/243 | 680/680 |
| 完整公开树/compact数 | 167/80 | 193/66 |
| Source/ContextSource条数 | 167/0 | 193/0 |

离线逐节点核对XML遍历顺序与RawNode的文本、class、父索引、能力存在性/布尔值，两个包0 mismatch。
两个目标及全部原始祖先clickable/long-clickable/editable均为false，滚动祖先仅scrollable=true，
公开动作与之对应。所有touch-interactive原始节点也有公开tap，均在顶部/底栏，未与目标共位。
包内窗口清单已知、未溢出、未畸形，目标/祖先归属一致；每次采集前后显示事实一致，无冲突。

第一包在后观察后导出；第二包在end(P7253_1)之后导出，均通过成员、大小、哈希和结束标志校验。
最终会话已结束且物理收尾确认，导出没有恢复输入权。两个包验收后分别discard。

**分诊：本次两帧未见XML解析或公开能力投影缺陷；现行bubble与共位判据下，ref拒绝有依据。**
compact折叠不是执行树祖先丢失。坐标入口有独立命中及重验证规则，其成功不能证明ref应获准。
XML起点之前的Android压缩/Java过滤及App暴露能力仍未区分，不能据此归罪App或断言采集器完全无问题。
若继续调查上游，须另讨论同次Java遍历原始属性旁证的最小方案，不暗改当前语义。

## 6. 未执行与证明边界

- 独立Windows探针进程验证：自动审批拒绝且用户同意本次不执行，见§4。
- 最后一次省略字段修正只做影响路径测试；未在最终普通构建上重新开启维护模式重跑两条贴吧路径。
  两包manifest真实指向014e1b3，不能改写成8443e92的实机证据。
- 未实机等待30分钟或注入慢网络、崩溃及配置恢复中断；相关生命周期分支主要以合成/定向测试为依据。
  Android文件事务恢复中断未新增完整故障注入夹具，不声称已验证。
- 未测进程RSS及诊断的对照额外延迟；两次采集起点到提交约150/152ms，不是诊断增量开销。
- 没有同O的Java过滤前AccessibilityNodeInfo、DOM或内部触摸处理证据；没有逐规划分支动态trace。
- 未保存截图；目标和页面变化已由完整树/详细路径/独立操作结果确认，没有额外视觉歧义。

原始材料只在主机私有目录保存，公开记录不复制原始节点树、截图、账户文案、日志或凭据。
