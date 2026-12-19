# 小黑盒点赞节点属性缺失排查记录

> 同日补证见[小黑盒点赞区的触摸绑定、无障碍动作与引擎回放](xiaoheihe-a11y-live-evidence.md)。
> 下文保留首次排查的结论和限制。补证已实测 §5、§6.5 所列的动作和服务标志，查明点赞区绑定，并限定了 §4 第 2 项断父所需的窗口缓存条件。

日期：2026-12-19。**涉及实机只读排查**；未修改源码、未构建或覆盖安装 APK、未起草提案、未改动 `docs/`。原始节点树、帖子文案、作者信息、截图、设备序列号与凭据均不入库。

## 1. 分诊、基线与范围

- **分诊结论**：本次小黑盒案例属于 **App 侧 `View` 标记未暴露 `clickable`**，不是 `Go` 解析、`build` 投影或 `compact` 精简丢属性；排查中另发现两处独立的实现缺陷与一处采集盲区，留待后续单独立项或讨论取舍。
- **仓库 HEAD**：`614c19977835b94f88b4db7f246d5b1a8d76e2d7`（`release/versions.json`：`0.81.0` / `contract_version=58` / `android_version_code=85`）。
- **手机实装控制 App**：`com.mobileuse.vnext` `0.81.0` / `versionCode=85`（`build/release/manifest.json` 指向 `310dcc3eb52a17defd3a2bb03ce7dbf9c22c88a9`，`maintenance_evidence=false`）。`git diff 310dcc3..614c199 --stat` 仅含 4 份文档/维护记录，无源码变更。
- **目标设备与 App**：OnePlus `PKR110`（序列号省略），`com.max.xiaoheihe` `1.3.375`（`versionCode=1038`），`com.max.xiaoheihe.module.bbs.post.ui.activitys.PicturePostPageActivity`（task `#2344`，借入虚拟屏 `873`，`1264x2780`）。
- **既有相关背景**：此前贴吧两例同帧 XML 取证见 [observation-evidence-export.md](observation-evidence-export.md)；本次不重测贴吧。
- **未构建维护版 APK 的原因**：现有 `build/release-maintenance/` 为旧版 `0.80.0`；当前 HEAD 即使以 `-MaintenanceEvidence` 构建，也仅原样导出 `hierarchy.xml`（不含 `getActionList()`、`isContextClickable()`、`isImportantForAccessibility()`、`getTouchDelegateInfo()` 与 `UiAutomation.getServiceInfo().flags`），且 `scripts/build-release.ps1` / `android-control/build.ps1` 均要求干净提交树，不会带来高于 `inspect` + `dumpsys activity top` 的新证据。

## 2. 实际执行命令与操作

| 步骤 | 执行方式 | 真实结果 |
| --- | --- | --- |
| 检查设备、转发与构建清单 | `adb devices -l`、`adb forward --list`、`Get-Content build/release/manifest.json`、`git diff 310dcc3..614c199 --stat` | `PKR110` 在线，`18883->18882` / `18881->18880` 转发存在；实装 `0.81.0` / `vc=85` |
| 检查 `status({})` | MCP `mobile-use-oneplus` `status` | `can_start=true`，前序会话已结束且 `cleanup complete` |
| 尝试 `adb shell uiautomator dump`（压缩/未压缩） | `adb shell uiautomator dump` / `--compressed`（随后删除临时目标路径） | 均退出码 `1`（无输出）；`dumpsys accessibility` 显示 `Ui Automation[eventTypes=TYPES_ALL_MASK, notificationTimeout=0]` 活跃、`Bound services:{}` 为空 |
| 导出主屏当前 `View` 层级 | `adb shell "dumpsys activity top"` 至仓库外临时文件（分析后已删除） | 捕获 `PicturePostPageActivity` 在 `displayId=0` 的完整 `View` 树与 flags；扫描可见非零尺寸节点得 `clickable=83, not_clickable=302` |
| 借入同页并复现拒绝 | `start`（`P3209_193`/`O6742_179`）→ `app list scope=primary`（`P3209_194`）→ `app claim task_id=2344`（`P3209_195`/`O6742_180`）→ `inspect(O6742_180)` → `act(tap ref=n39)`（`P3209_196`） | `inspect` 得 `view=detailed nodes=71 entries=71`；`act(tap n39)` 返回 `unsupported_node_action` / `no_interactive_ancestor`、`target_actions: []`、`target_center: [875,2741]` |
| 核查 `u2.jar` 压缩标记行为 | 解出 `third_party/uiautomator/u2.jar` 内 `classes2.dex` 到临时目录并用 `D:\Android\Sdk\build-tools\36.0.0\dexdump.exe -d` 检查（随后删除） | 证实 `wrapper.setCompressedLayoutHierarchy(true)` 被 `UiDevice.getUiAutomation()` 覆写回开启 `FLAG_INCLUDE_NOT_IMPORTANT_VIEWS`（`0x02`），详见 §4 |
| 归还并结束会话 | `app handoff task_id=2344 restore_foreground=true`（`P3209_197`/`O6742_181`）→ `end(O6742_181)`（`P3209_198`）→ `status(P3209_198)` | `fg_restore=confirmed`、`state_preserved=true`、`display=0`；最终 `cleanup complete`（`exec`/`tasks`/`display` 均为 `confirmed`，`recents=not_applicable`） |

## 3. 小黑盒实测事实与归因

在 `O6742_180`（`PicturePostPageActivity`）底部栏 `app:id/vg_right_buttons` 下三项可见按钮对比（仅记结构、类名、资源 ID 名与标记位，不记帖子正文与账户信息）：

| 按钮位置 | `O6742_180` 详细树（71 节点） | `O6742_180` compact（22 节点） | `dumpsys activity top` `View` 标记位 |
| --- | --- | --- | --- |
| 点赞项（`[802,2636,949,2762]`） | `n36`（无 action）→ `n37`（无 action）→ `n38 image` + `n39 text`（无 action） | `n36`/`n37` 被拍平，仅剩 `n39` 文本叶 | `RelativeLayout` `V.E......` → `LinearLayout app:id/vg_content` `V.E......` → `ShineButton app:id/shine_button` `V.ED.....` + `AppCompatTextView app:id/text` `V.ED.....`（另有 `GONE` 的 `iv_sp_after_like` / `lottie_view`）；四层均无 `C`/`F`/`L`/`P` |
| 收藏项（`[949,2636,1096,2762]`） | `n40 tap` → `n41 image` + `n42 text` | 提升为 `button` | `LinearLayout` `VFE...C..`（`focusable=true, clickable=true`） |
| 评论项（`[1096,2636,1243,2762]`） | `n43 tap` → `n44 image` + `n45 text` | 提升为 `button` | `LinearLayout` `VFE...C..`（`focusable=true, clickable=true`） |

- 同页其余主要可见可点节点（`n12`、`n16`、`n18`、`n22`、`n31`、`n33`、`n54`、`n57`、`n59`、`n62`、`n69`）与 `dumpsys activity top` 中的 `C` 标记一一对应。
- **排除 `compact` 折叠导致拒绝**：`n36`/`n37` 在完整内部树与详细树中均完整存在；`internal/observation/read.go:21-42`、`213-215` 的 `AnonymousPlain` 扁平化仅作用于无 action 且非 `context` 的节点；`read.go:255-278` 的细条裁剪仅作用于无子叶节点；`internal/engine/tap_scope.go:2518-2527`、`2791-2801` 的 `no_interactive_ancestor` 在完整内部树上判定。
- **排除 `Go` 侧丢失已采集布尔属性**：Java 实际输出的 `clickable` / `long-clickable` / `scrollable` / `checkable` / `checked` / `enabled` / `focused` / `selected` / `password` / `editable` 在 `internal/android/hierarchy.go:377-395` 与 `internal/observation/build.go:531-546` 完整透传（仅 `focusable` 与 `hint` 有意忽略）。
- **排除 `button` 缺 `tap` 展示误判**：`internal/treetext/encode.go:554-565` 对 `RoleButton` 省略默认动作 `tap`。
- 用户提供的既有事故记录（非本次实机操作）中，同位置点赞数区域为 `[835,2664,915,2706]`，坐标点击 `(875,2643)` 后数字递增 `1`；这仅证明坐标触摸分发可触发响应，不证明无障碍树暴露了可点击语义。

## 4. 代码与 `u2.jar` 核查发现（独立于本次 App 现象）

1. **`setCompressedLayoutHierarchy(true)` 实际失效（已证实，待讨论取舍）**
   - `internal/android/device.go:632` 与 `docs/architecture.md:60` 声明使用 `compressed=1`。
   - `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java:128-130` 仅调用 `wrapper.setCompressedLayoutHierarchy(true)`，未调用 `uiDevice.setCompressedLayoutHierarchy(true)`，随后调用 `waitForIdle` 与 `requireUiAutomation()`（即 `uiDevice.getUiAutomation()`）。
   - `third_party/uiautomator/u2.jar` `classes2.dex` 字节码核查：
     - `InstrumentShellWrapper.setCompressedLayoutHierarchy:(Z)V`（偏移 `021794`）：`true` 时清位 `0x02`（`FLAG_INCLUDE_NOT_IMPORTANT_VIEWS`），`false` 时置位 `0x02`；
     - `UiDevice.<init>`（偏移 `011bb2`–`011bb8`）：初始化 `mCachedServiceFlags = -1`、`mCompressed = false`；
     - `UiDevice.getUiAutomation:()Landroid/app/UiAutomation;`（偏移 `010834`–`0108ae`）：每当 `info.flags != mCachedServiceFlags`，因 `mCompressed == false`，执行 `or-int/lit8 2` 重新置回 `FLAG_INCLUDE_NOT_IMPORTANT_VIEWS` 并调 `setServiceInfo`、缓存新值（下一次采集 `wrapper` 再清位 `0x02` 又会触发不等并再次置回 `1`）。
   - 该行为与 `O6742_180` 详细树保留大量普通包装容器（`n2`–`n7`、`n36`、`n37`、`n47`–`n51`，总 71 节点）一致。因此 **本次点赞容器并未被 `compressed=true` 过滤掉**。同时注意：若后续把该逻辑修成真正生效的 `compressed=true`，显式标记 `importantForAccessibility="no"` 的可点击容器反而可能被 Android 裁掉，需先做取舍再动。

2. **虚拟屏 `meta == null` 时 `display-id` 被兜底为 `0`（已证实缺陷，未修复）**
   - `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java:582-583`：`attrs.displayId = meta == null ? 0 : meta.displayId;`。
   - 与 `internal/android/hierarchy.go:105`“缺失 `display-id` 不得映射为 `0`”的约束冲突；在非 `0` 虚拟屏上若父节点 `lookupWindow()` 偶发返回 `null` 而子节点有效，父节点会在 `hierarchy.go:324-334` 被过滤并导致子节点以 `parent = -1` 重挂至合成根。

3. **采集与角色映射能力盲区（未决/待议）**
   - `ShizukuHierarchyDumper.java:531-542` 未读取 `node.getActionList()`（如 `ACTION_CLICK`、`ACTION_LONG_CLICK`、`ACTION_SCROLL_*`、`ACTION_SET_TEXT`），也未读取 `isContextClickable()`、`getTouchDelegateInfo()`、`getStateDescription()`、`getTooltipText()`、`isHeading()`、`isTextSelectable()`、`isShowingHintText()`、`isImportantForAccessibility()` 及 `getExtras()` 中 `roleDescription`。对照同目录 `ShizukuTextSources.java:381-384` 已用 `getActionList().contains(ACTION_SET_SELECTION)`。
   - `internal/observation/build.go:354-390` 的 `classifyRole` 未参考类名中的 `Button`（禁用或无 `clickable=true` 的 `Button` 会落为 `RoleView`）。
   - 注意：补读 `getActionList()` 仅能覆盖“无 `C` 但暴露 `ACTION_CLICK`”的控件（如部分 Compose/WebView/自定义 delegate），对仅靠 `OnTouchListener` 且未暴露无障碍动作的控件无效。

## 5. 未执行与证明边界

- **未直接观测 `n36`–`n39` 的 live `AccessibilityNodeInfo.getActionList()`**（以及 `isImportantForAccessibility()`、`isContextClickable()`、`getTouchDelegateInfo()`、`UiAutomation.getServiceInfo().flags`）；即尚未 100% 排除“小黑盒点赞区虽 `C=0,F=0,L=0,P=0`，但通过自定义 `AccessibilityDelegate` 单独挂了 `ACTION_CLICK`”这一支线。用户确认暂不继续追查该项，仅作未决缺口留档。
- 未执行维护版 APK 构建/安装，未修改源码、未跑 Go/Java 测试，未验证 `meta == null ? 0` 或 `setCompressedLayoutHierarchy` 修复方案。
- 未在本次会话对点赞按钮执行坐标点击，避免改动真实账号点赞状态。
- 未保留原始 `dumpsys` 输出或解包的 `classes2.dex`（均已删除）；本会话纯对话正文另有本地忽略导出 `.state/xiaoheihe-a11y-investigation-20261219.md`（不入库）。

## 6. 可复刻验证指引（供后续 Agent 独立复核）

以下指引按只读优先设计，不改动账号点赞状态，也不改动控制 App 或仓库源码。复核时请替换占位符 `<SERIAL>`，不要把设备序列号、密钥、原始 `dumpsys` 输出、节点树或帖子正文写入仓库。

### 6.1 前置条件与版本核对

1. 核对目标设备、转发归属及两边版本（本次实测基线：`com.mobileuse.vnext` `0.81.0` / `vc=85`，`com.max.xiaoheihe` `1.3.375` / `vc=1038`）：

   ```powershell
   adb devices -l
   adb forward --list
   adb -s <SERIAL> shell dumpsys package com.mobileuse.vnext | Select-String -Pattern "versionName=|versionCode=" | Select-Object -First 4
   adb -s <SERIAL> shell dumpsys package com.max.xiaoheihe | Select-String -Pattern "versionName=|versionCode=" | Select-Object -First 4
   ```

2. 在手机主屏打开小黑盒任意图文帖子详情页（避免保留评论草稿），确认焦点落在该 Activity：

   ```powershell
   adb -s <SERIAL> shell dumpsys window | Select-String -Pattern "mCurrentFocus|mFocusedApp" | Select-Object -First 4
   ```

   预期含 `com.max.xiaoheihe/.module.bbs.post.ui.activitys.PicturePostPageActivity`。若需验证其他页面类型（如视频帖或纯文字帖），同样先记下实际 Activity 名与版本。

3. 如需确认 `UiAutomation` 占用情况（解释为何 `adb shell uiautomator dump` 在控制服务运行时会失败），可执行：

   ```powershell
   adb -s <SERIAL> shell dumpsys accessibility | Select-String -Pattern "Ui Automation|Bound services:" -Context 0,1
   ```

### 6.2 在 `claim` 前抓取真实 `View` 标记位

在目标任务仍位于主屏（`displayId=0`）时抓取 `dumpsys activity top` 至仓库外临时文件，并只抽取 `PicturePostPageActivity` 段内 `app:id/vg_right_buttons` 前后结构：

```powershell
$dump = Join-Path $env:TEMP 'mu_diag_top.txt'
adb -s <SERIAL> shell "dumpsys activity top" | Set-Content -LiteralPath $dump -Encoding utf8
$lines = Get-Content -LiteralPath $dump
$hit = ($lines | Select-String -Pattern 'app:id/vg_right_buttons' | Select-Object -First 1).LineNumber
if ($hit) {
    $start = [Math]::Max(1, $hit - 2)
    $end = [Math]::Min($lines.Count, $hit + 30)
    for ($i = $start; $i -le $end; $i++) { "{0}: {1}" -f $i, $lines[$i - 1] }
}
Remove-Item -Force $dump -ErrorAction SilentlyContinue
```

> 说明：如本页存在多份 `vg_right_buttons`，需先将 `$lines` 限定在 `DecorView{...[PicturePostPageActivity]}` 到紧随的 `ViewRoot:` 之间，且跳过 `G`（GONE）与 `0,0-0,0` 节点；上方命令是复核模板（本次排查实际采用同源临时文件分别检索行号范围）。

Android `View.toString()` 首段 9 位标记含义：第 1 位 `V/I/G`（可见/不可见/隐藏）、第 2 位 `F`（focusable）、第 3 位 `E`（enabled）、第 4 位 `D`（willNotDraw）、第 5–6 位滚动条、第 7 位 **`C`（clickable）**、第 8 位 **`L`（longClickable）**、第 9 位 **`P`（contextClickable）**。

**复现判据**：
- 点赞项（`RelativeLayout` → `LinearLayout app:id/vg_content` → `ShineButton app:id/shine_button` + `AppCompatTextView app:id/text`，旁有 `GONE` 的 `iv_sp_after_like`/`lottie_view`）：四层可见 `View` 均应无 `C`/`F`/`L`/`P`（形如 `V.E......` / `V.ED.....`）；
- 相邻收藏项与评论项（`LinearLayout`）：应含 `F` 和 `C`（形如 `VFE...C..`）。

若上述标记在后续小黑盒版本中变成 `VFE...C..`，说明 App 自身已修复该无障碍属性暴露问题。

### 6.3 通过 `mobile-use` MCP 复现树结构与静态拒绝

1. `status({})`：确认 `can_start=true`（若已有活动会话先核对归属）。
2. `start({})`：记录 `mode`、`origin` `P` 与初始 `O`。
3. `app({"kind":"list","reference":"<O>","scope":"primary"})`：记录 `com.max.xiaoheihe` 的 `task_id`。
4. `app({"kind":"claim","reference":"<O>","target":{"task_id":<ID>}})`：记录返回的 `O_post`（`compact` 视图）。
5. `inspect({"reference":"<O_post>"})`：查看完整 `detailed` 树并对照 §6.2 确认以下三点：
   - 点赞项外层两层容器、`ShineButton`（`image`）与数字文本（`text`）全部存在且均无 action（排除被 `compressed` 或 `compact` 丢弃）；
   - 收藏项与评论项外层节点均带 `tap`（注意：`tree v5` 的 `compact` 视图会按默认规则在 `button` 行省略 `tap` 字样，不是缺能力）；
   - `DecorView` 至 `SmartSwipeWrapper` 等多层无语义包装容器保留在 `detailed` 树中（印证 `FLAG_INCLUDE_NOT_IMPORTANT_VIEWS` 实际为开启态）。
6. 首次排查对当时的观察执行了 `act({"reference":"<O_post>","operation":{"type":"tap","target":{"ref":"<点赞数字ref>"}}})`，得到静态拒绝。**只读复核应跳过此步**。新观察的节点能力或绑定可能变化，真实 `act` 可能触发点赞。历史返回如下。
   - `outcome=not_executed`、`error="unsupported_node_action"`；
   - `error.details.reason="no_interactive_ancestor"`、`target_actions=[]`、`target_center` 位于点赞数字文本矩形中心。
7. （可选，默认跳过）仅在明确允许改动账号点赞状态时，用外层容器中心坐标（而非仅文本行）发起坐标点击验证触摸响应，随后再点一次恢复原状态。
8. **必须收尾归还任务**：
   - `app({"kind":"handoff","reference":"<O_post>","target":{"task_id":<ID>},"restore_foreground":true})` → 确认 `fg_restore=confirmed`、`state_preserved=true`；
   - `end({"reference":"<O_handoff>"})` → 若返回 `cleanup pending`，调用 `status({"reference":"<P_end>"})` 确认 `cleanup complete`。

### 6.4 离线复核 `u2.jar` 中 `setCompressedLayoutHierarchy` 失效（无需手机）

```powershell
Add-Type -AssemblyName System.IO.Compression.FileSystem
$dex = Join-Path $env:TEMP 'mu_u2_classes2.dex'
$zip = [IO.Compression.ZipFile]::OpenRead('third_party/uiautomator/u2.jar')
try {
    [IO.Compression.ZipFileExtensions]::ExtractToFile($zip.GetEntry('classes2.dex'), $dex, $true)
} finally {
    $zip.Dispose()
}
$dexdump = 'D:\Android\Sdk\build-tools\36.0.0\dexdump.exe'
$asm = & $dexdump -d $dex
$asm | Select-String -Pattern '\[021794\] uiautomator\.InstrumentShellWrapper\.setCompressedLayoutHierarchy' -Context 0,18
$asm | Select-String -Pattern 'mCompressed|mCachedServiceFlags' -Context 1,2
$asm | Select-String -Pattern '010834:' -Context 0,30
Remove-Item -Force $dex -ErrorAction SilentlyContinue
```

> 说明：若 `u2.jar` 版本变化或 `build-tools` 路径不同，请改为按方法名匹配 `UiDevice.getUiAutomation` 与 `InstrumentShellWrapper.setCompressedLayoutHierarchy`。

**复现判据**：
- `InstrumentShellWrapper.setCompressedLayoutHierarchy(true)` 对 `AccessibilityServiceInfo.flags` 执行 `and-int/lit8 -3`（清除 `0x02`）；
- `UiDevice.<init>` 将 `mCachedServiceFlags` 初始化为 `-1`、`mCompressed` 初始化为 `false`；
- `UiDevice.getUiAutomation()` 在 `flags != mCachedServiceFlags` 且 `mCompressed == false` 时执行 `or-int/lit8 2` 重新置位 `FLAG_INCLUDE_NOT_IMPORTANT_VIEWS` 并调用 `setServiceInfo`；
- 对照 `ShizukuHierarchyDumper.java:128-130`，代码中未调用 `uiDevice.setCompressedLayoutHierarchy(...)`。

### 6.5 补齐“最后 1%”时的验证要点（本次未执行）

若后续需彻底排除“点赞项虽 `C=0,F=0,L=0,P=0`，但经由自定义 `AccessibilityDelegate` 单独暴露了 `ACTION_CLICK`”，须通过持有 `UiAutomation` 的 Java 代码（扩展后的维护采证构建，或临时停掉 `u2` 后独立运行的只读诊断 probe）在点赞四层节点与收藏/评论两项上对照读取：

- `AccessibilityNodeInfo.getActionList()`（重点：`ACTION_CLICK`、`ACTION_LONG_CLICK`、`ACTION_CONTEXT_CLICK`）；
- `isClickable()`、`isLongClickable()`、`isContextClickable()`、`isImportantForAccessibility()`；
- `getTouchDelegateInfo()`（API 29+）及 `getExtras()` 中的 `roleDescription`；
- `UiAutomation.getServiceInfo().flags`（确认 `0x02` 与 `0x40` 实际位）。

注意：不要使用仓库 `build/release-maintenance/` 内既有的旧版 `0.80.0` APK 直接覆盖安装 `0.81.0`；任何安装验证均须按 `AGENTS.md` 核验清单并同签名覆盖安装、保留私有数据。

### 6.6 常见误判提示

- `adb shell uiautomator dump` 退出码 `1` 且无输出：通常是 `ShizukuU2Main` 已占用唯一的 `UiAutomation`，并非小黑盒屏蔽 dump。
- `compact` 树中 `button` 行不打印 `tap`：属于 `treetext` 省略规则，须以 `inspect` 的 `detailed` 视图核对真实 `actions`。
- 同一页面的 `dumpsys activity top` 可能同时包含多个 Fragment/Header 副本及 `GONE` / `0,0-0,0` 占位节点；核对标记位时须结合 `bounds` 与可见性。
- 验证结束确认 `$env:TEMP` 下临时 `dumpsys` 与 `classes2.dex` 文件已删除。

## 7. 后续建议优先级（供后续另行立项）

1. 修复 `ShizukuHierarchyDumper.java:582-583` 的 `meta == null ? 0`（明确违反既有不变量）。
2. 讨论并明确 `compressed` 语义取舍：正式按现状改为 `compressed=0`（保住全部容器、避免误裁），或修成真正生效的 `compressed=1` 并评估回归风险。
3. 后续若遇明确“无 `C` 但带 `ACTION_CLICK`”案例或扩展维护采证时，再评估采集 `getActionList()` 及相关无障碍属性。
