# 提案：重构控制 App「接入信息」卡片排版、收折组件状态并补齐「运行详情」抽屉

状态：已实现（实现提交 `9e7a01f697aff505bee144beac614f8bf7aba23d`，2026-12-03）。
基线提交：`3972a8f3da39b8c95d85219366ad4572032bc166`（分支 `master`，`2026-12-03`）。
实现与验证：[验证记录](../../../verification/access-card-and-runtime-details-redesign.md)。
适用范围：控制 App（`android-control`，`com.mobileuse.vnext`）WebView SPA 首页「接入信息」卡片（`AccessCard`）及「运行详情」底部抽屉（`RuntimeSheet`）。
影响范围：`android-control/web/src/Home.tsx`、`android-control/web/src/RuntimeSheet.tsx`、`android-control/web/src/styles.css`、`android-control/web/src/tests/App.test.tsx`、`release/versions.json` 及由 `scripts/generate-version.ps1` 生成的版本常量文件（`internal/protocol/version_generated.go`、`android-control/app/src/main/java/com/mobileuse/vnext/GeneratedVersion.java`、`android-control/app/src/main/res/values/strings_version.xml`、`android-control/app/src/main/AndroidManifest.xml`）。
契约（`/api/*` 字段与 `contract_version`）：不改变。`/api/*`、`/v1/control/*`、`contract_version`（保持 `37`）、WebView 桥接版本 `BRIDGE_VERSION`（保持 `1`）、`UiSnapshotCodec` JSON 结构、`UiSnapshotCodec.runtimeSummary()` 六组摘要及 MCP 13 工具目录指纹均不变；随发布仅递增 `release_version`（`0.45.0` → `0.46.0`）与 `android_version_code`（`47` → `48`）。本次变更不涉及 `docs/` 修改。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`android-control/web/src/Home.tsx`、`android-control/web/src/RuntimeSheet.tsx`、`android-control/web/src/styles.css`、`android-control/web/src/tests/App.test.tsx`、`android-control/app/src/main/java/com/mobileuse/vnext/SelfDeployUi.java`、`android-control/app/src/main/java/com/mobileuse/vnext/SelfDeploySupervisor.java`、`android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotCodec.java`、`release/versions.json`）。

---

## 0. 摘要

控制 App 单 APK 自部署落地后，首页「接入信息」卡片承载了双回环入口地址、按需脱敏接入密钥、5 项底层组件状态与「关闭后台」入口，但当前在手机窄屏（约 352–390px）上存在 `HTTP-MCP` 地址被拆断换行、`••••••` 密钥掩码被挤压换行、底层状态文案重复（`Shizuku：Shizuku 已授权`）且自由换行占屏过大，以及「关闭后台」按钮与说明排版失衡等问题。本提案采用已通过离线静态交互预览确认的**路线 B（地址与密钥独立成行 + 正常态折叠组件状态/异常态自动展开 + 同步补齐「运行详情」抽屉第五分组）**（[静态交互预览原型](preview/access-card-preview.html)，仅作 `maintenance/` 设计参考，不打包进 `control.apk`）：

1. **入口地址与接入密钥纵向分层排版**：将 `HTTP-MCP`（附轻量 `推荐` 标签）与 `裸 HTTP` 改为「标签 + 复制按钮」在上、完整等宽 URL 在下的两行结构；将 `接入密钥` 改为「标题 + 查看/复制/重新生成操作栏」在上、全宽密钥槽在下的两行结构，彻底消除 URL 与密钥掩码/64 位明文被按钮挤断的问题。
2. **组件状态按健康度自适应折展（路线 B）与顶角徽标对齐**：去除前端硬编码的重复 `Shizuku：` 前缀，将 5 项组件状态统一为圆点胶囊；当后台正常且 5 项全部健康时默认收起为单行摘要（`组件状态 · Shizuku 与双服务正常`），可点击展开/收起；当后台运行中任一项未就绪/异常/重置中时**自动展开**（且不渲染无效折叠箭头），并收紧 `accessBadge` 判据使顶角绿色 `服务就绪` 与底部健康状态严格一致，同时补齐顶层 `deploy.faultLabel` 受控异常提示。
3. **「关闭后台」行方向对齐与「运行详情」抽屉补齐**：将「关闭后台」改造成左说明 + 右描边危险按钮的清晰主次布局；同步在 [RuntimeSheet.tsx](../../../../android-control/web/src/RuntimeSheet.tsx#L58-L110) 末尾新增只读第五分组 `自部署与组件状态`，在不改动 `UiSnapshotCodec.runtimeSummary()` 六组剪贴板摘要契约与任何密钥脱敏边界的前提下，补全运行详情面板内的组件可观测性。

---

## 1. 问题

### 1.1 现象与代价

1. **`HTTP-MCP` 地址在窄屏下折行断裂**：在实机（PKR110）深色模式截屏中，`http://127.0.0.1:18882/mcp` 被强制拆成第一行 `http://127.0.0.1:18882/m` 与第二行 `cp`，既影响视觉整洁，也使用户不易一眼确认完整路径；同时 `HTTP-MCP` 与 `裸 HTTP` 两个标签宽度不同，导致两条地址左侧未能垂直对齐。
2. **`接入密钥` 掩码被压折成 `•••••` + `•`，点击「查看」后可读性更差**：`接入密钥` 标签、掩码占位与右侧三颗按钮（`查看`、`复制`、`重新生成`）挤在同一水平行内，中间的密钥区被压缩至不足 6 个圆点宽度；若点击「查看」展示实际 64 位十六进制密钥，明文将被迫在狭缝中折成十余行短碎片。
3. **底层 5 项组件状态文案重复且视觉冗长**：页面在绿色 `服务就绪` 徽标之下仍常驻渲染 `Shizuku：Shizuku 已授权`（“Shizuku”重复出现两次）、`UserService：已连接`、`桥接已连接`（无前缀、单独落行）、`本机服务：运行中`、`HTTP-MCP：运行中` 共 3 行灰字；在正常就绪态下卡片高度明显偏大，且「运行详情」抽屉内却缺少这一组对应明细。
4. **「关闭后台」行视觉平衡与边界感偏弱**：左侧无边框红色文字 `关闭后台` 与右侧长句说明并排对置，字号放大或窄屏下说明文本易折行拥挤，交互边界不如上方卡片统一。

### 1.2 证据链

- **地址行与密钥行横向挤压折行**：
  - [Home.tsx:281-309](../../../../android-control/web/src/Home.tsx#L281-L309) 将两个入口的标签、URL、`复制` 按钮以及 `接入密钥` 标签、`TOKEN_MASK`（`••••••`，[Home.tsx:190](../../../../android-control/web/src/Home.tsx#L190)）和三颗操作按钮分别置于同一 `.access-row` 容器内。
  - [styles.css:375-394](../../../../android-control/web/src/styles.css#L375-L394) 为 `.access-row` 设 `display: flex; flex-wrap: wrap;`，同时对 `.access-url` 与 `.access-token` 设 `flex: 1; min-width: 0; overflow-wrap: anywhere;`。由于按钮组与标签为刚性内容宽度，Flexbox 优先把中间 `flex: 1` 的 URL 与密钥栏压缩到 `min-width: 0` 后逐字符强制断行。
  - [SelfDeployUi.java:133-135](../../../../android-control/app/src/main/java/com/mobileuse/vnext/SelfDeployUi.java#L133-L135) 与 [App.test.tsx:475](../../../../android-control/web/src/tests/App.test.tsx#L475) 表明实际接入密钥为 64 位十六进制字符串。
- **状态文案重复、`accessBadge` 遗漏层、监督器启动时序及顶层故障未直出**：
  - [SelfDeployUi.java:148-158](../../../../android-control/app/src/main/java/com/mobileuse/vnext/SelfDeployUi.java#L148-L158) 返回的 `shizukuStateLabel` 全部已包含 `"Shizuku"`（如 `"Shizuku 已授权"`、`"需要 Shizuku 授权"`），而 [Home.tsx:331](../../../../android-control/web/src/Home.tsx#L331) 硬编码拼接了 `"Shizuku："` 前缀，形成 `"Shizuku：Shizuku 已授权"`；同段 [Home.tsx:333](../../../../android-control/web/src/Home.tsx#L333) 对 `bridgeLabel`（`"桥接已连接"`）则未加前缀。
  - [Home.tsx:200-202](../../../../android-control/web/src/Home.tsx#L200-L202) 中 `accessBadge` 仅检查 `service.state === 'running' && mcp.state === 'running' && shizuku.state === 'ready'` 即输出绿色 `服务就绪`，未把 `shizuku.userService` 与 `shizuku.bridge === 'connected'` 纳入判据；而 [SelfDeployShizuku.java:378-380](../../../../android-control/app/src/main/java/com/mobileuse/vnext/SelfDeployShizuku.java#L378-L380) 在 AF_UNIX 桥接连上前会输出 `ready + userService=true + bridge=idle`。
  - [SelfDeploySupervisor.java:321-334, 401-419](../../../../android-control/app/src/main/java/com/mobileuse/vnext/SelfDeploySupervisor.java#L321-L334) 在 `prepare()` 即置 `configReady = true`，随后 `tick()` 先启动 `service`、待 `service.state === 'running'` 后才启动 `mcp`；且 [SelfDeploySupervisor.java:241-245](../../../../android-control/app/src/main/java/com/mobileuse/vnext/SelfDeploySupervisor.java#L241-L245) 在密钥轮换时会将双角色重置为 `stopped` 并置 `rotating = true`。因此冷启动与轮换期出现 `configReady=true` 伴随 `mcp.state === 'stopped'` 属于正常过渡。
  - [Home.tsx:265-270, 313-321](../../../../android-control/web/src/Home.tsx#L265-L270) 只为 `service.state === 'failed'` 与 `mcp.state === 'failed'` 渲染红色 `.access-alert`，当出现不伴随角色 `failed` 的顶层 `deploy.faultLabel`（如配置或制品校验失败、`rotation_stop_timeout`）时页面无独立告警行。
- **「关闭后台」排版与「运行详情」抽屉缺失自部署组**：
  - [Home.tsx:340-344](../../../../android-control/web/src/Home.tsx#L340-L344) 与 [styles.css:408-423](../../../../android-control/web/src/styles.css#L408-L423) 将无边框红字 `.access-shutdown` 置于左、长句置于右。
  - [RuntimeSheet.tsx:58-109](../../../../android-control/web/src/RuntimeSheet.tsx#L58-L109) 当前仅含 `连接与版本`、`会话与当前工作`、`屏幕描述`、`资源清理与本机能力` 4 组，尚未展示 `snapshot.selfDeploy`。
- **现有安全、摘要与测试约束**：
  - [UiSnapshotMapper.java:27-30](../../../../android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotMapper.java#L27-L30) 在 `!state.backgroundRunning` 时输出 `SelfDeployView.unpublished()`（`published=false`、`shizuku.state="unknown"`、`shizuku.userService=false`）。
  - [UiSnapshotCodec.java:372-392](../../../../android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotCodec.java#L372-L392) 与 [UiSnapshotCodecTest.java:351-381](../../../../android-control/tests/com/mobileuse/vnext/UiSnapshotCodecTest.java#L351-L381) 强制约定 `runtimeSummary()` 固定为 6 组且绝不含 `selfDeploy` 与端点 URL。
  - [source-guard.test.ts:21, 36-39](../../../../android-control/web/src/tests/source-guard.test.ts#L21) 禁止 Web SPA 源码出现 `access_token`、`internal_token`、`agent_token`、`mcp_token`、`shizuku.token` 字段名；[App.test.tsx:474-632](../../../../android-control/web/src/tests/App.test.tsx#L474-L632) 锁定了按钮 `aria-label`/首段文本（含 `button('关闭后台')`）、`••••••` 掩码、单次查看清除与禁用状态断言。

### 1.3 为什么直觉会出错

1. **不能只靠缩小字体或给 URL/掩码加 `white-space: nowrap`**：强制 `nowrap` 在 352px 窄屏或系统开启无障碍大字号（`--font-scale > 1`）时会把右侧按钮顶出卡片边界，或在密钥点击「查看」后导致 64 位明文横向溢出裁切。必须把值区从「标签与按钮的夹缝」解放为**独占整宽的独立行**。
2. **折叠判据与 `accessBadge` 必须校验全层健康度**：[Home.tsx:200-202](../../../../android-control/web/src/Home.tsx#L200-L202) 只验了 `service.running && mcp.running && shizuku.ready`。若 `shizuku.userService === false` 或 `shizuku.bridge === 'lost'`，顶角徽标仍显示绿色 `服务就绪` 会与下方异常状态互相矛盾；健康判据与顶角绿色徽标必须共同校验**全部 5 项组件 + `configReady` + `!rotating` + `!faultCode`**。
3. **不能简单把 `configReady` 后的 `stopped` 一律判红**：`SelfDeploySupervisor` 先置 `configReady=true` 再串联拉起 `service → mcp`，且轮换时重置双角色为 `stopped`。若把所有 `configReady` 下的 `stopped` 标红，正常冷启动 1–8 秒与轮换期都会误亮红灯。必须区分依赖等待/轮换期与意外停止。
4. **不能因为补齐「运行详情」抽屉就修改 `UiSnapshotCodec.runtimeSummary()`**：[UiSnapshotCodecTest.java:351-381](../../../../android-control/tests/com/mobileuse/vnext/UiSnapshotCodecTest.java#L351-L381) 显式断言「复制摘要」始终只有 6 组且不含 `selfDeploy` / URL。抽屉展示层在 [RuntimeSheet.tsx](../../../../android-control/web/src/RuntimeSheet.tsx) 中直接消费 `snapshot.selfDeploy` 即可满足人眼排查，绝不修改 Java `runtimeSummary()`。
5. **不可去掉「组件状态」中异常态的展开锁定，也不可对无法折叠的异常头渲染箭头**：若异常态下允许用户误点折叠，可能遗漏故障原因；反之若点击后静默不响应却仍画着向下/向上箭头，则会造成假交互。因此异常态应直接渲染**无箭头不可折叠头 + 5 枚胶囊**，健康态与停止态才渲染可点击折叠头。

---

## 2. 目标与非目标

### 目标

1. **消除窄屏/大字号下的文本撕裂**：`HTTP-MCP`、`裸 HTTP`、`接入密钥`（含 `••••••` 与 64 位明文）各自独占完整行宽，在 352px 与 1.15× 字号下均整齐对齐、不挤压操作按钮。
2. **路线 B 自适应折展、去重与顶角一致**：去掉 `Shizuku：` 重复前缀；健康态默认折叠为 `组件状态 · Shizuku 与双服务正常` 单行开关，停止态默认折叠为 `组件状态 · 双服务已停止`，运行中任一项异常/等待/重置时自动展开 5 枚语义胶囊并确保顶层 `faultLabel` 不漏出；收紧 `accessBadge` 使顶角与组件健康严格对齐。
3. **「关闭后台」主次明确**：「关闭后台」行统一为左说明、右带描边危险按钮（`关闭后台`），保持与页面底部实心红色 `停止操作` 按钮的视觉区隔。
4. **「运行详情」抽屉补齐**：在 [RuntimeSheet.tsx](../../../../android-control/web/src/RuntimeSheet.tsx) 末尾新增 `自部署与组件状态` 只读分组（8 项受控状态标签，不含 URL 与任何令牌字段名）。
5. **守住全部安全守卫与现有行为**：通过 `tsc --noEmit`、Vitest（含 `source-guard.test.ts` 与新增反向对照用例）、`android-control/test.ps1` 纯 JVM 测试及全仓发布核验。

### 非目标

- **不改变** Go 服务端（`cmd/`、`internal/`）、`/api/*`、`/v1/control/*`、`contract_version`（`37`）或 13 个 MCP 工具。
- **不改变** `SelfDeployUi.java`、`UiSnapshotMapper.java`、`UiSnapshotCodec.java`（含 `runtimeSummary()` 六组契约与 `BRIDGE_VERSION = 1`）。
- **不改变**接入密钥单次按需下发、页面内存不持久化、隐藏/切后台/切路由即刻清除及二次确认弹窗机制。
- **不修改** `docs/` 文档（按用户确认与 [07 提案 §6.5](../shizuku-self-deploy/07-single-apk-deployment-and-release.md#L300-L312)，`docs/` 同步延后由集中文档提案处理）。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R0 什么都不做 | 保持现有单行混合 `.access-row` 与 3 行灰字状态 | 零改动 | `.../mcp` 与 `••••••` 持续断行、`Shizuku：Shizuku` 文案重复、卡片冗长且运行详情缺组件组 |
| R1 仅改换行 + 5 项状态胶囊常驻 | 地址与密钥改为两行，但 5 项状态始终平铺显示 | 改动最小 | 正常就绪时「接入信息」依然偏高，与顶角绿色 `服务就绪` 信息重叠 |
| **R2（路线 B：地址/密钥独立行 + 健康折叠/异常自动展开 + 抽屉补齐，选定）** | **地址与密钥纵向分层；组件状态正常/停服默认折叠、运行异常自动展开；抽屉补全第 5 只读分组** | **需调整 `Home.tsx`、`RuntimeSheet.tsx`、`styles.css` 与对应 Vitest 单测** | **正常态下查看 `UserService`/桥接细节需点 1 次展开或打开「运行详情」** |

**选择理由**：用户已结合交互原型明确选定路线 B，并确认将「运行详情」抽屉一并补齐、保持整体简洁优雅。该路线既能最大程度压缩正常待命时的卡片高度、突出高频复制操作，又绝不在异常或初始化阶段隐藏诊断信息。

---

## 4. 判据

以下条目全部满足方可视为实现达标：

1. **入口地址与密钥布局**：
   - `HTTP-MCP`（附 `推荐` 标记）与 `裸 HTTP` 均采用「标签 + 复制按钮」在上、`<code class="access-url">` 独占下行的结构；`aria-label="复制 HTTP-MCP 地址"` 与 `aria-label="复制裸 HTTP 地址"` 保持不变。
   - `接入密钥` 采用「标签 + `查看`/`复制`/`重新生成` 按钮组」在上、`<code class="access-token">` 独占全宽下行的结构；`TOKEN_MASK` 保持 `'••••••'`，原有查看/隐藏/切后台清空/旋转禁用及弹窗二次确认行为零回归。
2. **路线 B 折展、顶角徽标与无重复文案**：
   - 统一以 `published = running === true && deploy?.published === true` 门禁 5 项组件显示与色阶：当 `!published` 时，5 项统一输出 `neutral` 色调及 `'Shizuku 状态未知'`、`'UserService · 状态未知'`、`'桥接状态未知'`、`'本机服务 · 状态未知'`、`'HTTP-MCP · 状态未知'`。
   - 当 `published` 为真时，5 项文案无重复前缀：Shizuku 直接取 `deploy.shizuku.stateLabel ?? 'Shizuku 状态未知'`（不拼 `"Shizuku："`）；UserService 取 `deploy.shizuku.userService ? 'UserService · 已连接' : 'UserService · 未连接'`；桥接取 `deploy.shizuku.bridgeLabel ?? '桥接状态未知'`；本机服务与 HTTP-MCP 取 `'本机服务 · ...'` 与 `'HTTP-MCP · ...'`（保留非零重试数与受控故障标签）。
   - `allHealthy` 仅当 `published && deploy.configReady && !deploy.rotating && !deploy.faultCode && deploy.shizuku.state === 'ready' && deploy.shizuku.userService && deploy.shizuku.bridge === 'connected' && deploy.service.state === 'running' && !deploy.service.fault && deploy.mcp.state === 'running' && !deploy.mcp.fault` 时为真。
   - `accessBadge` 与 `allHealthy` 同步对齐：仅当 `allHealthy` 为真时返回 `{ tone: 'green', label: '服务就绪' }`；在 `permission_required`/`denied` 仍先返回 `{ tone: 'amber', label: '等待授权' }`，在 `faultCode`/角色 `failed` 返回 `{ tone: 'red', label: '服务异常' }`，在 `shizuku.state` 为 `unavailable`/`stopped` 或 `bridge === 'lost'` 返回 `red` 徽标（`组件异常` / `桥接断开`），其余启动/等待连接/未连接桥接态返回 `{ tone: 'amber', label: '服务启动中' }`。
   - 当 `abnormal = running && !allHealthy` 时，**自动展开** 5 枚胶囊并渲染无折叠箭头头行（不可意外收起）；当 `!running` 或 `allHealthy` 时，默认折叠（`aria-expanded="false"`、`aria-controls="access-component-layers"`），点击以 `组件状态` 起始文本的切换按钮可翻转展开/收起；组件层随 `[running, abnormal]` 变化自动将局部展开态复位为 `false`（确保由停服切启动或异常恢复后回归默认收起）。
   - 若存在顶层 `deploy?.faultLabel` 且与 `service.faultLabel`、`mcp.faultLabel` 不重名，额外渲染一条红色 `.access-alert` 展示 `监督异常：${deploy.faultLabel}`。
3. **「关闭后台」行与测试选择器兼容**：
   - 左侧渲染说明文案（非 `<button>`），右侧渲染 `<button className="small-action access-danger ...">关闭后台</button>`；保持 `!running` 禁用及二次确认弹窗语义不变。
4. **「运行详情」抽屉第五分组**：
   - [RuntimeSheet.tsx](../../../../android-control/web/src/RuntimeSheet.tsx) 末尾新增 `<Group title="自部署与组件状态">`（8 行：`后台监督`、`Shizuku`、`UserService`、`本地桥接`、`本机服务`、`HTTP-MCP`、`密钥状态`、`监督故障`），同样以 `published = running && deploy?.published === true` 门禁（`!snapshot` 回落 `'未知'`/`'无'`；`!published` 时 `Shizuku`/`本地桥接`/`本机服务`/`HTTP-MCP` 显式显示 `'Shizuku 状态未知'`/`'桥接状态未知'`/`'状态未知'`/`'状态未知'`、`UserService` 显示 `'未知'`、`密钥状态` 显示 `'未就绪'`、`监督故障` 显示 `'无'`）；**严禁**出现 `mcpUrl`、`httpUrl` 或任何令牌字段名。
5. **安全、构建与回归门禁**：
   - `android-control/web/src/tests/source-guard.test.ts` 与 `UiSnapshotCodecTest.selfDeployStaysOutOfRuntimeSummary` 全绿；
   - `./android-control/test.ps1`（纯 JVM 测试 + `tsc --noEmit` + Vitest）与 Go 全量测试通过；`scripts/build-release.ps1` 产出签名 APK 并通过 `scripts/verify-manifest.ps1`。

---

## 5. 算法

### 5.1 卡片组件状态与 `accessBadge` 推导规则（`Home.tsx` 纯函数）

```text
输入: deploy?: SelfDeploy, running: boolean

published = running && deploy?.published === true

allHealthy =
  published
  && deploy.configReady
  && !deploy.rotating
  && deploy.faultCode == null
  && deploy.shizuku.state === 'ready'
  && deploy.shizuku.userService === true
  && deploy.shizuku.bridge === 'connected'
  && deploy.service.state === 'running' && deploy.service.fault == null
  && deploy.mcp.state === 'running' && deploy.mcp.fault == null

abnormal = running && !allHealthy

firstAbnormalSummary(deploy):
  1. deploy.faultLabel
  2. if service.state === 'failed': service.faultLabel ?? '本机服务故障'
  3. if mcp.state === 'failed': mcp.faultLabel ?? 'HTTP-MCP 故障'
  4. if shizuku.state !== 'ready': shizuku.stateLabel ?? 'Shizuku 状态异常'
  5. if shizuku.bridge === 'lost': '桥接已断开'
  6. if !shizuku.userService: 'UserService 未连接'
  7. if service.state === 'stopped'（非等待）: '本机服务已停止'
  8. if mcp.state === 'stopped'（非等待）: 'HTTP-MCP 已停止'
  9. 回落: '组件启动中'

组件状态头文案与色调:
  if !running:                 summary = '双服务已停止', tone = 'neutral'
  else if allHealthy:          summary = 'Shizuku 与双服务正常', tone = 'green'
  else if !deploy?.published:  summary = '等待监督器同步', tone = 'amber'
  else if deploy.rotating:     summary = '接入密钥重置中', tone = 'amber'
  else if 存在任意 red 项或 deploy.faultCode != null:
                               summary = firstAbnormalSummary(deploy), tone = 'red'
  else if shizukuNeedsPermission:
                               summary = deploy.shizuku.stateLabel ?? '需要 Shizuku 授权', tone = 'amber'
  else if !deploy.configReady: summary = '配置准备中', tone = 'amber'
  else:                        summary = firstAbnormalSummary(deploy), tone = 'amber'

accessBadge(deploy, running):
  !running                     -> neutral / '后台未运行'
  !deploy?.published           -> neutral / '状态未知'
  deploy.rotating              -> amber   / '重置中…'
  faultCode || role === failed -> red     / '服务异常'
  !deploy.configReady          -> amber   / '配置准备中'
  shizuku permission_required | denied -> amber / '等待授权'
  shizuku unavailable | stopped        -> red   / '组件异常'
  shizuku.bridge === 'lost'            -> red   / '桥接断开'
  allHealthy                           -> green / '服务就绪'
  否则                                  -> amber / '服务启动中'

展示判定:
  useEffect 监听 [running, abnormal] -> setExpanded(false)
  if abnormal:
    渲染无折叠箭头头行 + 立即展示 5 枚胶囊
  else:
    渲染带 chevron 的切换按钮（aria-expanded = expanded, aria-controls = 'access-component-layers'）
```

### 5.2 各组件胶囊色阶映射

| 组件 | `!published` | `green` | `amber` | `red` | `neutral`（运行期依赖停用） |
| --- | --- | --- | --- | --- | --- |
| Shizuku | `neutral`（`Shizuku 状态未知`） | `state === 'ready'` | `connecting` / `permission_required` / `unknown` | `denied` / `unavailable` / `stopped` | — |
| UserService | `neutral`（`UserService · 状态未知`） | `userService === true` | `userService === false` | — | — |
| 桥接 | `neutral`（`桥接状态未知`） | `bridge === 'connected'` | `idle` / `unknown` | `lost` | — |
| 本机服务 | `neutral`（`本机服务 · 状态未知`） | `state === 'running'` | `starting` / `backoff` / `unknown`；或 `stopped && (!configReady \|\| rotating)` | `failed`；或 `stopped && configReady && !rotating` | — |
| HTTP-MCP | `neutral`（`HTTP-MCP · 状态未知`） | `state === 'running'` | `starting` / `backoff` / `unknown`；或 `stopped && (!configReady \|\| rotating \|\| (serviceState !== 'running' && serviceState !== 'failed'))` | `failed`；或 `stopped && configReady && !rotating && serviceState === 'running'` | `stopped && serviceState === 'failed'`（上游故障未拉起） |

### 5.3 「运行详情」第五分组映射（`RuntimeSheet.tsx`）

```text
published = Boolean(snapshot && snapshot.local.backgroundRunning && snapshot.selfDeploy?.published)

roleText(role, published):
  if !role || !published: return '状态未知'
  拼接: role.stateLabel ?? '状态未知'
    + (role.retries > 0 ? ` · 重试 ${role.retries}` : '')
    + (role.faultLabel ? ` · ${role.faultLabel}` : '')

第五组行值（当 snapshot == null 时前 7 行统一回落 '未知'，监督故障传 null 由 Group 显示 '无'）:
  后台监督    = !snapshot ? '未知'
              : !snapshot.local.backgroundRunning ? '后台未运行'
              : !published ? '未发布'
              : deploy.configReady ? '已发布 · 配置就绪' : '已发布 · 配置准备中'
  Shizuku     = !snapshot ? '未知' : !published ? 'Shizuku 状态未知' : (deploy.shizuku.stateLabel ?? '未知')
  UserService = !snapshot || !published ? '未知' : (deploy.shizuku.userService ? '已连接' : '未连接')
  本地桥接    = !snapshot ? '未知' : !published ? '桥接状态未知' : (deploy.shizuku.bridgeLabel ?? '未知')
  本机服务    = !snapshot ? '未知' : roleText(deploy.service, published)
  HTTP-MCP    = !snapshot ? '未知' : roleText(deploy.mcp, published)
  密钥状态    = !snapshot ? '未知'
              : !published ? '未就绪'
              : deploy.rotating ? '重置中'
              : deploy.configReady ? '已就绪' : '配置准备中'
  监督故障    = !snapshot || !published ? null : (deploy.faultLabel ?? null)
```

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动类型 | 说明 |
| --- | --- | --- |
| `android-control/web/src/Home.tsx` | 修改 | 重写 `AccessCard` 布局与样式类；新增 `classifyDeployLayers` / `formatRoleSummary` 辅助函数并收紧 `accessBadge`；入口地址与密钥改两行结构、`HTTP-MCP` 加 `推荐` 标记；组件状态实现路线 B 折展、`[running, abnormal]` 复位与去重；补齐不重复的顶层 `deploy.faultLabel` 告警；改写「关闭后台」为左文右描边按钮 |
| `android-control/web/src/RuntimeSheet.tsx` | 修改 | 在抽屉末尾新增第 5 组 `<Group title="自部署与组件状态">`（8 项只读受控状态，不渲染 URL 或令牌） |
| `android-control/web/src/styles.css` | 修改 | 更新 `.access-*` 样式：新增 `.access-endpoint-item`（细线分隔）、`.access-rec-badge`、`.access-token-box`/`.access-token-head`/`.access-token-slot`、`.access-layers-box`/`.access-layers-toggle`/`.access-layer-chip`（适配浅/深色容器内对比度）、`.access-shutdown-title`，调整 `.access-secondary` 左文右钮对齐 |
| `android-control/web/src/tests/App.test.tsx` | 修改 | 保留并跑通全部既有 `接入信息` 与 `运行详情` 用例；新增路线 B 默认折叠/点击展开/异常自动展开（含 `bridge: 'lost'`、`shizuku.state: 'denied'`、轮换与冷启动过渡不标红）、去重前缀断言（无 `Shizuku：Shizuku`）、`RuntimeSheet` 第五分组及**反向对照**测试 |
| `release/versions.json` 及生成文件 | 修改 | `release_version`: `0.45.0 → 0.46.0`，`android_version_code`: `47 → 48`，`contract_version` 维持 `37`；运行 `scripts/generate-version.ps1` 更新 4 个生成文件 |

### 6.2 配置与取值

- 不新增本地持久化配置或 `SharedPreferences` 键；「组件状态」展开态为 `AccessCard` 局部内存状态（`useState(false)`），页面重进或 `[running, abnormal]` 变化时自然归位为收起。
- 不改变任何端口（`18882/mcp`、`18880`）、令牌长度或超时参数。

### 6.3 日志与可观测性

- 不新增或修改任何日志事件与 `DiagnosticLog` 字段；「运行详情」的「复制摘要」按钮继续调用既有 `ControlNative.copyRuntimeSummary()`，保持六组受控摘要输出不变。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（`AGENTS.md` #1） | 不变：前端仅调整只读 `Snapshot` 投影与排版，不缓存或伪造状态 |
| STOP 不等待（`AGENTS.md` #2） | 不变且视觉主次更清晰：「关闭后台」降级为卡片内右侧描边次级按钮，与底部全宽实心红色 `停止操作` 明确区隔 |
| 严格接入与三态（`AGENTS.md` #6/#7） | 不变：不触碰 Go 协议与 JSON 解码 |
| 凭据脱敏与消息边界（`AGENTS.md` #10/#14） | 不变：`AccessCard` 仍默认遮罩 `••••••`、切走即清内存、复制走原生剪贴板；`RuntimeSheet` 新组不引用令牌字段名与 URL；`source-guard.test.ts` 继续守护 |
| 单一版本源（`AGENTS.md` #13） | 严格遵守：仅手改 `release/versions.json` 后运行 `scripts/generate-version.ps1` |

### 6.5 契约与文档影响

- `/api/*`、`/v1/control/*`、`contract_version=37`、`BRIDGE_VERSION=1`、`UiSnapshotCodec` JSON 与 `runtimeSummary()` 六组摘要、MCP 13 工具目录指纹**均不变**。
- 依据用户明确确认与 [07 提案 §6.5](../shizuku-self-deploy/07-single-apk-deployment-and-release.md#L300-L312) 的边界，**本次变更不修改任何 `docs/` 文件**（不触发 `AGENTS.md` #15 文档审计门禁）；后续 `docs/` 统一同步时可一并补记 `AccessCard` 路线 B 与 `RuntimeSheet` 五分组展示说明。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

- 彻底消除 352–390px 屏宽或大字号下 `http://127.0.0.1:18882/mcp` 断成 `/m` + `cp`、`••••••` 断成 `•••••` + `•` 以及点击「查看」后 64 位明文被夹在按钮缝隙折成十来行的问题；
- 消除 `Shizuku：Shizuku 已授权` 重复文案，将正常就绪态「接入信息」卡片的组件区从 3 行压成 1 行可展开摘要，同时确保任何局部层异常（含仅 `bridge: 'lost'` 或 `userService: false`）自动浮现且顶角徽标同步反映，冷启动/轮换依赖停止不误标红；
- 补齐「运行详情」抽屉内长期缺席的自部署组件只读状态。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 无法在「运行详情 -> 复制摘要」中看到 `selfDeploy` 的 5 项状态或 URL | `UiSnapshotCodec.runtimeSummary()` 固定受控六组白名单（`UiSnapshotCodecTest` 明确限制），本提案不修改剪贴板摘要契约 |
| 在极端超窄窗口（如分屏宽度 < 220px）下长 URL 仍会自然换行 | 为避免横向溢出裁切，`.access-url` 与 `.access-token-slot` 仍保留 `overflow-wrap: anywhere` 作为兜底 |
| 不会缩短双 Go 进程冷启动、Shizuku 授权或密钥轮换耗时 | 本次仅改造前端展示与抽屉分组，不改动 `ControlService` 与 `SelfDeploySupervisor` 状态机 |

### 7.3 成本

- 仅涉及 `android-control/web/` 约百余行 TSX/CSS 变更与对应 Vitest 用例，对构建耗时、运行时内存与 APK 体积影响可忽略不计（零新增外部依赖）。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `AccessCard` 布局与文案去重 | 验证 `http://127.0.0.1:18882/mcp`、`http://127.0.0.1:18880`、`推荐` 标签、`••••••` 及「关闭后台服务」说明+右侧 `关闭后台` 按钮结构正确；卡片内**绝不出现** `Shizuku：Shizuku` |
| `AccessCard` 路线 B 折展与冷启动安全（含反向对照） | 正常态（`presets.standby`）默认 `aria-expanded="false"` 且不渲染 `UserService · 已连接` 胶囊，点击 `组件状态` 后展开 5 枚胶囊，再次点击收起；冷启动过渡（`configReady=true, service=starting, mcp=stopped`）与轮换中（`rotating=true, service=stopped, mcp=stopped`）头行呈琥珀色（非红色）；**反向对照**：若将 `allHealthy` 恒置为 `false`、将冷启动 `mcp: stopped` 误判红灯、或仅判断 `shizuku.state === 'ready'`（忽略 `bridge: 'lost'` / `userService: false`），对应断言必须失败 |
| `AccessCard` 异常自动展开与顶层故障 | `presets.selfDeployFailed`、`presets.shizukuDenied`（头行显式包含 `Shizuku 授权被拒绝`）、`permission_required`、仅 `bridge: 'lost'`（顶角同步显示 `桥接断开`）及仅设顶层 `faultCode/faultLabel`（`config_write_failed`）时自动展开无箭头头行与 5 枚胶囊，恢复 `presets.standby` 后自动归位收起 |
| `RuntimeSheet` 第五分组（含反向对照） | 打开「运行详情」后验证存在 `自部署与组件状态` 分组及全部 8 项标签（`standby` / `selfDeployFailed` / `bgStopped` 门禁 / 无 `snapshot` 回落），且抽屉 DOM 内不含 `18882`、`18880` 或任何 64 位令牌；**反向对照**：移除第五分组或误将 `UserService` 在 `bgStopped` 显示为 `已连接` 时测试失败 |
| 既有全量回归 | 既有 `接入信息` 与 `运行详情` 用例全绿；`./android-control/test.ps1`（纯 JVM 测试含 `UiSnapshotCodecTest` + `tsc --noEmit` + Vitest 含 `source-guard.test.ts`）全绿；`GOEXPERIMENT=jsonv2 go test ./...`（15 分钟超时）由主代理亲自执行全绿 |

### 8.2 实机/系统级（`AGENTS.md` #19 默认三项交付）

由主代理亲自执行（用户可按需调整当次交付范围）：

1. **手机单 APK 核验构建与覆盖安装（保留 App 私有数据）**：
   - 在干净实现提交上运行 `./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`；
   - 核验 `build/release/control.apk` 版本为 `0.46.0`（`contract_version=37`、`versionCode=48`）及正式签名指纹后，以同正式签名 `adb install -r build/release/control.apk` 覆盖安装到实机（保留 `files/self-deploy/`、账本与消息）。
2. **覆盖变更行为的最小实机闭环**：
   - **「接入信息」卡片排版验证**：在实机默认与大字号下检查 `HTTP-MCP`（带 `推荐`）与 `裸 HTTP` 单行完整展示无 `/m` + `cp` 折断；`接入密钥` 默认 `••••••` 单行展示无折行，点击「查看」后 64 位明文整齐换行且不挤压按钮，点击「隐藏」/「复制」/「重新生成」二次确认全流程正常；
   - **路线 B 折展与异常联动**：服务就绪态确认 `组件状态` 默认收起、点击可展开/收起且无 `Shizuku：Shizuku` 重复文案；触发 Shizuku 撤权再授权（或关闭后台重开）验证异常/启动阶段自动展开胶囊与恢复后自动收起；验证「关闭后台」左侧说明 + 右侧描边按钮与底部 `停止操作` 互不混淆；
   - **「运行详情」抽屉与既有闭环**：打开「运行详情」核对第 5 组 `自部署与组件状态` 8 项与主卡片一致、点击「复制摘要」仍只输出 6 组受控文本；配合 Termux 或探针跑通 1 轮最小会话控制（`status -> start -> observe -> end`）。
3. **同源码提交构建替换 Windows `build/mcp-probe.exe` 与独立验证**：
   - 在同一干净实现提交上执行 `./scripts/build-host-tools.ps1` 与 `./scripts/build-host-tools.ps1 -VerifyOnly`，核验替换磁盘 `build/mcp-probe.exe`；
   - 经 `adb forward tcp:18881 tcp:18880` 与 `adb forward tcp:18883 tcp:18882` 运行新 `./build/mcp-probe.exe -transport http-remote -config <私有配置> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json` 独立验证手机 HTTP-MCP 链路通过（依赖 Agent 配置与重连由用户处理）。

### 8.3 记录

实现提交与验证结论写入 `maintenance/verification/access-card-and-runtime-details-redesign.md`，严格区分磁盘替换、独立进程验证、实机闭环与未改变契约。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 组件状态策略 | 选定路线 B：正常就绪与后台停服默认折叠、点击可展开；运行中任一组件或顶层监督非健康时自动展开且不显示误导折叠箭头；`accessBadge` 同步以 `allHealthy` 作为绿色就绪前提 |
| 排版与视觉调整 | 入口地址与接入密钥均改为上下两行（独占全宽）；`HTTP-MCP` 附轻量 `推荐` 标记；去掉 `Shizuku：` 重复前缀；「关闭后台」改为左说明 + 右描边危险按钮 |
| 「运行详情」抽屉 | 新增只读第 5 分组 `自部署与组件状态`（8 项），保持 `UiSnapshotCodec.runtimeSummary()` 六组摘要与不进 URL/令牌不变 |
| 协议、文档与版本 | `contract_version=37` 与后端/桥接契约不变；不修改 `docs/`；`release_version` `0.45.0 → 0.46.0`，`android_version_code` `47 → 48` |
| 发布交付范围 | 写入 `AGENTS.md` #19 默认三项交付（用户确认时可按需裁剪，如仅部署 `control.apk` 或跳过主机探针重建） |

### 9.2 未决

- **本提案待用户确认**：待独立只读审阅复检收敛后呈交用户确认实施与当次发布交付范围。

---

## 10. 实施顺序

1. **S0 版本准备**：更新 `release/versions.json`（`0.46.0` / `37` / `48`）并执行 `scripts/generate-version.ps1` 与 `-Check`。
2. **S1 前端重构与抽屉补齐**：修改 `android-control/web/src/Home.tsx`、`RuntimeSheet.tsx`、`styles.css`。
3. **S2 单测与反向对照**：更新 `android-control/web/src/tests/App.test.tsx`，运行 `./android-control/test.ps1` 全绿（含 `source-guard.test.ts` 与 `UiSnapshotCodecTest`）。
4. **S3 集中全量测试与实现提交**：主代理亲自执行 `GOEXPERIMENT=jsonv2 go test ./...`（15 分钟超时）与 `./android-control/test.ps1`，确认干净工作树后提交实现（不改 `docs/`，暂不改提案状态）。
5. **S4 发布构建、清单核验与实机闭环**：按用户确认后的交付范围构建签名 APK 与 `mcp-probe.exe`，核验清单并完成同签名覆盖安装与实机闭环验证。
6. **S5 提案归档**：将本目录移入 `maintenance/proposals/implemented/access-card-and-runtime-details-redesign/`，写明实现提交 hash 与 §11；**按目录深度加深 1 级重写相对链接**（所有 `../../../android-control/` → `../../../../android-control/`，`../implemented/shizuku-self-deploy/...` → `../shizuku-self-deploy/...`，§11 的 `../../verification/...` → `../../../verification/...`）；写入 `maintenance/verification/access-card-and-runtime-details-redesign.md` 并更新 `maintenance/status.md` 后单独提交归档。

---

## 11. 实现结果

实现提交：`9e7a01f697aff505bee144beac614f8bf7aba23d`。实现与验证记录：[access-card-and-runtime-details-redesign.md](../../../verification/access-card-and-runtime-details-redesign.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §6.1 版本与常量生成 | [release/versions.json](../../../../release/versions.json) 递增至 `0.46.0` / 契约 `37` / `android_version_code=48`（冻结提交 `3972a8f`），经 `scripts/generate-version.ps1` 更新 `version_generated.go`、`GeneratedVersion.java`、`strings_version.xml` 与 `AndroidManifest.xml`。 |
| §4.1/§6.1 入口与密钥两行排版 | [Home.tsx](../../../../android-control/web/src/Home.tsx) 与 [styles.css](../../../../android-control/web/src/styles.css) 将 `HTTP-MCP`（附 `推荐` 标记）、`裸 HTTP` 与 `接入密钥` 改为上下两行全宽展示；保留 `••••••` 遮罩、按需单次查看与原生敏感剪贴板边界。 |
| §4.2/§5.1/§5.2 路线 B 折展与徽标对齐 | [Home.tsx](../../../../android-control/web/src/Home.tsx) 新增 `shizukuChip`、`bridgeChip`、`roleChip`、`firstAbnormalSummary`、`classifyDeployLayers`，并收紧 `accessBadge` 同步以 `allHealthy` 作为绿色 `服务就绪` 前提；去掉 `Shizuku：` 重复前缀，健康态与停服态默认收起并在 `[running, abnormal]` 变化时自动复位；冷启动/轮换期依赖 `stopped` 按时序划入 `amber`/`neutral`，不误标红；补齐不与角色告警重复的顶层 `监督异常`。 |
| §4.3「关闭后台」排版对齐 | [Home.tsx](../../../../android-control/web/src/Home.tsx) 与 [styles.css](../../../../android-control/web/src/styles.css) 改为左侧「关闭后台服务」说明、右侧 `.small-action.access-danger` 描边按钮 `关闭后台`，保持 `button('关闭后台')` 与既有二次确认语义不变。 |
| §4.4/§5.3「运行详情」第五分组 | [RuntimeSheet.tsx](../../../../android-control/web/src/RuntimeSheet.tsx) 末尾新增 `<Group title="自部署与组件状态">` 8 项只读状态，统一以 `published = snapshot && running && deploy?.published` 门禁，不含 URL 或任何令牌字段名，且保持 `UiSnapshotCodec.runtimeSummary()` 六组摘要不变。 |
| §8.1 前端单测与反向对照 | [App.test.tsx](../../../../android-control/web/src/tests/App.test.tsx) 新增路线 B 折展/复位、冷启动/轮换非红灯、异常/桥接断开/未连接 `UserService`/顶层故障自动展开及第五分组用例（共 61 项 Vitest 含 `source-guard.test.ts` + 14 项纯 JVM 测试 + `tsc --noEmit` 全绿），并完成移除 `bridge === 'connected'` 的反向对照先红验证。 |
| §8.2 发布构建、实机交付与探针 | 以 `9e7a01f` 完成 `build-release.ps1`、`verify-manifest.ps1`、`build-host-tools.ps1`、`-VerifyOnly`；在 OnePlus PKR110 `adb install -r` 同正式签名覆盖安装 `0.46.0/vc=48`（保留私有消息与配置）；主代理完成深/浅色卡片、折叠/展开胶囊、复制提示、第五分组抽屉、「关闭后台」停服与重启恢复、`200/401` 端口验证及新 `build/mcp-probe.exe -transport http-remote` 32 项 `RESULT PASS`。 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 提案审阅 | 由独立只读 `research` 子代理（会话 `ca24fb0b-63bb-4b97-910f-96c7760c2226`）初审并提出 1 项严重、3 项一般、4 项建议；主代理全量采纳并同步更新离线预览后，复检结论为 `clean`。 |
| 全量 `internal/engine` 测试 | 两轮 `go test ./...` 中：首轮未带 `-timeout` 在 10 分钟处超时；第二轮带 `-timeout 15m` 时 `internal/engine` 出现 `TestRecoveryPendingCreateCannotExpireAwayReportedDisplay` 失败且整包于 `900.951s` 超时；其余全部 16 个非引擎 Go 包在终版代码上全绿，引擎仅补跑与版本号生成直接相关的定向 `TestContractVersionMatchesGenerated`（PASS），后续按用户明确要求不再重跑全量引擎测试。 |
| 实机异常与查看/重生成采样 | 因无 root 设备无法注入后台角色/桥接异常且避免截屏留存明文令牌，卡片的 Shizuku 被拒/撤权、冷启动、桥接断开、服务故障及超窄视口异常态由 Vitest（含 `mock.ts` 与合成快照）和离线静态预览覆盖；实机 `查看`/`隐藏` 与 `重新生成` 二次确认由用户手动点击确认效果正常，并以此新令牌供 `mcp-probe.exe` 远程鉴权验证（用完即删临时配置，令牌留由用户随后轮换）。 |
| `docs/` 同步 | 按提案 §6.5 与用户确认，本次未修改任何 `docs/` 文件。 |

---

## 附：本提案不改变的事项

- Go 服务端（`cmd/`、`internal/`）、`/api/*`、`/v1/control/sync`、`/v1/control/stop`、`contract_version=37` 及 13 个 MCP 工具目录指纹；
- `UiSnapshotCodec.BRIDGE_VERSION`（保持 `1`）、`UiSnapshot` JSON 线协议结构及 `UiSnapshotCodec.runtimeSummary()` 固定六组剪贴板摘要；
- `SelfDeployUi.java`、`SelfDeployStatus.java`、`UiSnapshotMapper.java`、`ControlService.java`、`MainActivity.java` 的后台监督、密钥轮换与敏感剪贴板实现；
- `StatusOverlay` 三态悬浮控件、`VirtualDisplayPreviewOverlay`/`VirtualDisplayPreviewActivity` 及既有 `Home.tsx` 其它卡片；
- `docs/` 正式文档目录（沿用集中文档同步边界）。
