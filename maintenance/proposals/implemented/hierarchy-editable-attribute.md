# 提案：在 ShizukuU2Main 层级采集输出真实 editable 属性并由解析层优先采信

状态：已实现（实现提交 `a297214af06360c602a2852a2d67cb452d82bac2`，2026-12-09）。
实现与验证记录：[hierarchy-editable-attribute.md](../../verification/hierarchy-editable-attribute.md)。
基线提交：`c11607334a741f450fdaad67db25dbed102c3d4d`（分支 `master`，`2026-12-09`）。
适用范围：`observe`/`start`/`act`/`wait_for` 等全部依赖层级采集的路径，尤其是 `act(text)` 目标识别、聚焦绑定与写入前的可编辑控件投影。
影响范围：`android-control/app/src/main/java/com/mobileuse/vnext/shizuku/`（新增 `ShizukuHierarchyXml.java`、`ShizukuHierarchyDumper.java`，修改 `ShizukuU2Main.java`）、`android-control/app/src/test/java/com/mobileuse/vnext/shizuku/`（新增 `ShizukuHierarchyXmlTest.java`）、`android-control/test.ps1`、`internal/android/hierarchy.go`、`internal/android/hierarchy_test.go`、`internal/device/types.go`、`docs/architecture.md`、`docs/benchmark.md`、`docs/control-protocol.md`、`docs/interface.md`、`docs/release.md`、`docs/runbook.md`、`release/versions.json` 及版本生成文件。
契约（`/api/*` 字段与 `contract_version`）：不改变（`contract_version` 保持 `46`；`/api/*`、MCP 14 工具 Schema/错误码与工具目录指纹不变；发行号推进至 `0.59.0` / `android_version_code=61`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，
须按当时的 `HEAD` 重新核对（重点：`android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java`、`internal/android/hierarchy.go`、`internal/device/types.go`、`docs/architecture.md`）。

---

## 0. 摘要

真实设备上存在大量标准或自定义输入控件，其 Android 无障碍节点真实具备 `AccessibilityNodeInfo.isEditable() == true`，但 `getClassName()` 不以 `"EditText"` 结尾（如小米应用商店搜索页的 `ClearableAutoCompleteTextView` / `android.widget.AutoCompleteTextView`、`SearchView$SearchAutoComplete` 及跨端框架输入框）。由于固定 `u2.jar` 的 `dumpWindowHierarchy` XML 不输出 `editable` 属性，Go 侧只能按类名后缀猜测，导致这类合法输入框被误投影为 `role=button` 并在 `act(text)` 静态阶段以 `422 target_not_editable` 拒收。本提案不改动固定 `u2.jar` 二进制、不改动公开契约，在同进程的 `ShizukuU2Main` 包装层拦截 `dumpWindowHierarchy` 输出包含真实 `editable="true|false"` 的层级 XML，由 `internal/android/hierarchy.go` 优先采信该属性（缺省时回退原后缀启发式），使采集侧与写入侧 `DisplayBoundTextService` 对 `isEditable()` 的判据完全一致。本提案明确不引入对非 `editable` 节点的降级写入模式，也不新增 IME/剪贴板注入通道。

---

## 1. 问题

### 1.1 现象与代价

在小米应用商店搜索页（`com.xiaomi.market/.ui.SearchActivityPhone`）中，顶部搜索输入框已处于聚焦态（`focused=true`、`[139,159,903,279]`），公开观察却将该节点投影为 `button`，只提供 `long_press` 动作。

- 公开角色为 `button` 而非 `input`，无 `text` 动作、无 `value` 属性，整棵树中不存在任何 `role=input` 节点。
- 调用方对该节点或周边元素调用 `act(text)` 时，均在静态目标检查阶段被拒收，返回 `422 text_target_uncertain`（`stage=target`、`reason=target_not_editable`、`candidates` 为空），无法通过正规 `act(text)` 链路输入搜索词。
- 同类控件在 Android 生态中高频出现：`android.widget.AutoCompleteTextView`、`MultiAutoCompleteTextView`、`SearchView$SearchAutoComplete`、`MaterialAutoCompleteTextView` 以及 Flutter/Compose/自定义 `EditText` 子类等。

### 1.2 证据链

1. **真机实测证据**（型号 `24117RK2CC`，`com.xiaomi.market/.ui.SearchActivityPhone`）：
   - `dumpsys activity com.xiaomi.market/.ui.SearchActivityPhone` 显示 `[139,159,903,279]` 对应真实控件为 `com.xiaomi.market.widget.ClearableAutoCompleteTextView`（`#1020009 android:id/input`，`aid=1073741824`，聚焦态 `.F......`）；其旁 `[169,191,225,247]`（`56×56px`）为 `android.widget.ImageView`（`app:id/input_icon`）。
   - `dumpsys input_method` 显示该节点正在活跃承载 IME 输入：`packageName=com.xiaomi.market`、`autofillId=1073741824`、`fieldId=0x1020009`（`android.R.id.input`）、`inputType=0x10001`（`TYPE_CLASS_TEXT | TYPE_TEXT_FLAG_AUTO_COMPLETE`）、`imeOptions=0x3`（`IME_ACTION_SEARCH`）。
   - `AutoCompleteTextView` 继承自 `android.widget.EditText`，其 `AccessibilityNodeInfo.isEditable()` 为 `true`，但 `getAccessibilityClassName()` 报 `"android.widget.AutoCompleteTextView"`（不以 `"EditText"` 结尾）。
2. **设备端 `u2.jar` 采集与写入判据割裂**：
   - 固定 `u2.jar`（SHA-256 `28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3`）的 `com.wetest.uia2.stub.AccessibilityNodeInfoDumper.dumpNodeRec` 仅输出 `NAF`、`index`、`text`、`resource-id`、`class`、`package`、`content-desc`、`checkable`、`checked`、`clickable`、`enabled`、`focusable`、`focused`、`scrollable`、`long-clickable`、`password`、`selected`、`visible-to-user`、`bounds`、`drawing-order`、`hint`、`display-id`，**从未输出 `editable`**。
   - 同一 `u2.jar` 内的 `DisplayBoundTextService.collectMatches`（[third_party/uiautomator/README.md](../../../third_party/uiautomator/README.md#L80-L83)）在实时写入与读回时直接调用 `node.isEditable()`（与 `isFocused && isVisibleToUser && isEnabled && !isPassword`），**并不检查类名后缀**。
3. **Go 解析、投影与引擎拒收链路**：
   - [internal/android/device.go](../../../internal/android/device.go#L619-L628)：`Device.Capture` 调用 `d.rpc(ctx, "dumpWindowHierarchy", []any{true, maxHierarchyDepth}, d.captureTimeout())` 并交由 `parseHierarchy` 解析。
   - [internal/android/hierarchy.go](../../../internal/android/hierarchy.go#L218)：`node.Editable = strings.HasSuffix(node.ClassName, "EditText")`——仅靠类名后缀推断。
   - [internal/device/types.go](../../../internal/device/types.go#L116-L118)：注释已注明 `Editable` 当时只是类名启发式。
   - [internal/observation/build.go](../../../internal/observation/build.go#L354-L390) 与 [internal/observation/build.go](../../../internal/observation/build.go#L531-L546)：仅当 `raw.Editable == true` 时分类为 `RoleInput` 并赋予 `ActionText`；否则带文案的可点击节点落入 `RoleButton`。
   - [internal/engine/tap_scope.go](../../../internal/engine/tap_scope.go#L2962-L2970)：`staticTextRefCheck` 对非 `RoleInput` 或缺 `ActionText` 节点走三步定向绑定；整树无 `RoleInput` 时返回 `422 text_target_uncertain`（`stage=target`、`reason=target_not_editable`）。
4. **同类核查**：
   - 全仓库排查非测试 Go 文件中全部 `ClassName` 用法，[internal/android/hierarchy.go](../../../internal/android/hierarchy.go#L218) 是**唯一**把 `ClassName` 映射为 `Editable` 的位置。
   - `internal/engine/act.go:2573`（`textTargetOf`）按原始 `node.ClassName` 透传给 `SetTextOnDisplay`/`GetTextOnDisplay`，只要采集阶段正确置位 `raw.Editable`，后续聚焦绑定、写后读回与提交链路无需改动即可完整复用。
5. **宿主进程入口证据**：
   - [android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java#L143-L171) 运行在加载 `u2.jar` 的同一 `app_process` 中，自行构造 `AutomatorServiceImpl` 与 `JsonRpcServer(mapper, implementation, serviceInterface)`，并已通过 `InstrumentShellWrapper` 与 `UiDevice` 共享同一 `UiAutomation` 连接。

### 1.3 为什么直觉会出错

1. **为什么不引入调用方建议的“对非 editable 节点降级调用 `ACTION_SET_TEXT`”？**
   - 首先，本次事发控件本身就是 `isEditable() == true` 的标准 `AutoCompleteTextView`，根本不是“无 editable 语义的黑盒输入框”。
   - 其次，固定 `u2.jar` 的 `DisplayBoundTextService` 硬性要求 `node.isEditable() == true`，且 AOSP 原生 `TextView.performAccessibilityActionInternal` 对非 editable 节点直接返回 `false`；强行对 `role=button` 开放降级写入既必须改动公开契约与写入 RPC，又破坏 `act(text)` 的先验能力证明与防误写边界，对真正不处理 `ACTION_SET_TEXT` 的自绘黑盒也依然无效。
2. **为什么不只在 Go 侧扩充类名后缀白名单（如加上 `AutoCompleteTextView`）？**
   - `SearchView$SearchAutoComplete`、Flutter（`android.view.View` + `isEditable()=true`）、Compose 自定义输入框及覆写 `getAccessibilityClassName()` 的控件仍会漏判；而只读 `EditText`（`keyListener=null` / `isEditable()=false`）又会被误放行到静态期，最终在写入阶段报 `409 no_unique_target`。类名猜测治标不治本。
3. **为什么不直接修改 `third_party/uiautomator/u2.jar`？**
   - `u2.jar` 是锁定 SHA-256 的第三方固定二进制制品，涉及 smali 补丁、构建脚本与多处哈希锚点；而 `ShizukuU2Main.java` 本身就是 APK 内自有源码，与 `u2.jar` 同进程共享 `UiAutomation`，拦截 `dumpWindowHierarchy` 即可在不改动 `u2.jar` 的前提下直接读取 `AccessibilityNodeInfo.isEditable()`。

---

## 2. 目标与非目标

**目标**：
1. 不改动 `third_party/uiautomator/u2.jar`（其 SHA-256 与所有制品校验保持不变）。
2. `ShizukuU2Main` 拦截 `AutomatorService.dumpWindowHierarchy`（1 参及 2 参重载），通过同进程 `UiAutomation` 输出与既有 `u2.jar` 语义等价且附带 `editable="true|false"`（源自 `AccessibilityNodeInfo.isEditable()`）的层级 XML，同时完整保留非 BMP Unicode 码点净化与既有 XML 属性/边界语义。
3. `internal/android/hierarchy.go` 在节点存在 `editable` 属性时严格以该属性作为 `RawNode.Editable` 权威值；仅在属性缺席（如历史/合成 XML 测试夹具）时回退 `strings.HasSuffix(node.ClassName, "EditText")`。
4. 实机验证小米应用商店 `SearchActivityPhone`（`ClearableAutoCompleteTextView`）被投影为 `role=input` 且具备 `text` 动作，并通过 `act(text)` 完成真实写入与精确读回确认。
5. 保持 `/api/*`、MCP 14 工具、错误码与 `contract_version=46` 零变化。

**非目标**：
- 不在 `act(text)` 中新增降级写入开关、不放宽对 `isEditable() == false` 节点的写入门禁。
- 不新增 IME、剪贴板粘贴或 `input text` 等非无障碍文本注入通道。
- 不修改 `DisplayBoundTextService`（`setTextOnDisplay`/`getTextOnDisplay`）、不修改 `internal/observation` 与 `internal/engine` 的角色/目标/聚焦/读回算法。
- 不改变 `NAF` 属性（Go 侧从未读取 `NAF`，新 dumper 不执行冗余的 `nafCheck` 子树遍历）。
- 不新增或暴露公开 `hint` 字段（维持 `internal/observation/build.go:498-502` 现状）。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 什么都不做 | 维持 `hierarchy.go` 类名后缀猜测 | 零改动 | 所有非 `*EditText` 命名输入框（`AutoCompleteTextView`、`SearchAutoComplete`、Flutter/Compose 自定义框）继续被投影为 `button` 并在 `act(text)` 报 `422 target_not_editable` |
| R2 扩充 Go 类名后缀白名单 | 在 `hierarchy.go:218` 增加 `AutoCompleteTextView` 等后缀 | 改动极小（仅 Go + 单测） | 仍无法覆盖 Flutter/Compose/自定义类名的真实输入框；对 `isEditable()==false` 的只读 `EditText` 仍假阳性 |
| R3 重打 `third_party/uiautomator/u2.jar` | 修改 smali 补丁在 `AccessibilityNodeInfoDumper` 输出 `editable` 并更新 `U2JarSHA256` | 需维护二进制 smali 补丁、重建固定制品与更新多处哈希断言 | 增加第三方固定二进制维护面，且违背用户“不改动 `u2.jar`”的约束 |
| R4（选定）在 `ShizukuU2Main` 同进程拦截 `dumpWindowHierarchy` 输出真实 `editable` + Go 优先采信 | APK 自有源码新增 `ShizukuHierarchyXml`（纯 JVM）与 `ShizukuHierarchyDumper`（Android），由 `ShizukuU2Main` 动态代理拦截 `dumpWindowHierarchy`；Go 优先读 `editable` 属性 | 需在 Java 侧完整对齐 `u2.jar` 的窗口根采集、bounds 裁剪、非 BMP 净化与节点回收，并发布新 APK（`0.59.0/61`） | 若代理反射或 XML 序列化细节（如换行转义、窗口 bounds 裁剪、非 BMP 码点、异常解包）偏离原 `u2.jar`，会引发树差异或错误码回归；须由纯 JVM 单测与实机对照兜底 |
| R5 在 `act(text)` 引入非 editable 降级写入 | 新增契约参数并新增绕过 `isEditable()` 的写入 RPC | 改公开契约、改设备端写入路径、增加误操作与 `readback_mismatch` 风险 | 对不实现 `ACTION_SET_TEXT` 的真黑盒输入框依然无效；与本次根因不匹配 |

**选择理由**：选定 **R4**。它不动 `u2.jar` 二进制、不改公开契约，从数据源头对齐采集与写入两侧对 `AccessibilityNodeInfo.isEditable()` 的唯一权威判据，一次覆盖全部标准及跨端可编辑控件。R5 仅在未来出现大量“真黑盒但实际响应 `ACTION_SET_TEXT`”的实机样本时才重新评估。

---

## 4. 判据

### 4.1 采集侧 `editable` 属性语义

对每个被序列化的可见 `AccessibilityNodeInfo` 节点，输出 `editable` 属性：
- 取值为 `Boolean.toString(node.isEditable())`，封闭二值 `"true"` 或 `"false"`。
- 进判据：仅 `AccessibilityNodeInfo.isEditable()`（与 `DisplayBoundTextService.collectMatches` 保持 1:1 一致）。
- 不进判据：`isFocusable()`、`getActionList()`、`getClassName()`、`inputType`。原因：
  - `isFocusable()` 对普通按钮/列表项常为 `true`，不能表示可编辑；
  - `DisplayBoundTextService` 只认 `isEditable()`，若采集侧把 `isEditable()==false && hasAction(ACTION_SET_TEXT)` 放行为 `RoleInput`，写入阶段仍会返回 `candidateCount=0`（`409 no_unique_target`），造成前后割裂；
  - 保持采集与写入同源判据最安全，不放松既有写入门槛。

### 4.2 Go 解析侧 `RawNode.Editable` 判据

在 [internal/android/hierarchy.go](../../../internal/android/hierarchy.go#L218) 的 `hierarchyBuilder.convert` 中：

| XML `editable` 属性状态 | `boolAttr(attrs, "editable")` | 最终 `node.Editable` | 说明 |
| --- | --- | --- | --- |
| `editable="true"` | `present=true, value=true` | `true` | 覆盖非 `*EditText` 类名（修复假阴性） |
| `editable="false"` | `present=true, value=false` | `false` | 覆盖只读 `*EditText` 类名（收紧假阳性，与 `DisplayBoundTextService` 对齐） |
| 存在但非法值（如 `""`/`"1"`/`"yes"`） | `present=true, value=false` | `false` | 失败关闭（fail-closed），与 `boolAttr` 其他标志一致 |
| 属性缺席 | `present=false` | `strings.HasSuffix(node.ClassName, "EditText")` | 向后兼容既有无 `editable` 属性的测试夹具与历史 XML |

### 4.3 与既有重验及契约的关系

- **更准而非更松**：静态阶段与聚焦绑定阶段仍然严格要求 `RoleInput`、`ActionText`、`Enabled`、`!Protected`（`password == false`）与安全落点；唯一变化是 `RawNode.Editable` 由“类名后缀猜测”升级为“Android 无障碍真实 `isEditable()`”。
- 对非 `*EditText` 真实输入框，消除了假阴性；对 `isEditable()==false` 的只读 `EditText`，提前在静态阶段拒绝而非等到写入期才失败（更严格、更安全）。

---

## 5. 算法

### 5.1 `ShizukuU2Main` 代理拦截与分发

```text
initializeAutomator(uid):
  1. 既有初始化：若 Looper.myLooper()==null，调 InstrumentShellWrapper.getInstance().getContext()
  2. wrapper = InstrumentShellWrapper.getInstance()
  3. 构造 AutomatorServiceImpl implementation
  4. 解析反射句柄（启动期 fail-fast）：
     - wrapper.setCompressedLayoutHierarchy(boolean)
     - UiDevice uiDevice = UiDevice.getInstance((Instrumentation) wrapper)
     - uiDevice.getUiAutomation() / waitForIdle() / getDisplayRotation() / getDisplayWidth() / getDisplayHeight()
     注：不在启动期静态缓存 UiAutomation 引用，每次 dumpWindowHierarchy 动态调用
         uiDevice.getUiAutomation()（与 u2.jar AccessibilityNodeInfoDumper.getWindowRoots 一致）。
  5. dumper = new ShizukuHierarchyDumper(wrapper, setCompressedMethod, uiDevice, ...)
  6. proxy = Proxy.newProxyInstance(
         serviceInterface.getClassLoader(),
         new Class<?>[] { serviceInterface },
         handler):
     - 若 method 为 dumpWindowHierarchy(boolean):
         返回 dumper.dumpWindowHierarchy((Boolean) args[0], 50)
     - 若 method 为 dumpWindowHierarchy(boolean, int):
         返回 dumper.dumpWindowHierarchy((Boolean) args[0], (Integer) args[1])
     - 若 method 为 Object.toString / hashCode / equals:
         按代理对象自身返回
     - 其余方法（setTextOnDisplay、getTextOnDisplay 等）:
         try { return method.invoke(implementation, args) }
         catch (InvocationTargetException e) {
           Throwable target = e.getTargetException();
           throw target != null ? target : e;
         }
  7. 用 proxy 替代 implementation 传入 JsonRpcServer(mapper, proxy, serviceInterface)
```

> 关键约束：委托调用必须防空解包 `InvocationTargetException`（`target != null ? target : e`），确保 `controlledErrorResolver`（[ShizukuU2Main.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java#L173-L222)）继续精确识别 `UiObjectNotFoundException`、`DeadObjectException`、`DeadSystemRuntimeException`、`StackOverflowError`、`NoSuchMethodException` 与 `"UiAutomation not connected"`。

### 5.2 `ShizukuHierarchyDumper.dumpWindowHierarchy(compressed, maxDepth)`

```text
dumpWindowHierarchy(compressed, maxDepth):
  1. effectiveMaxDepth = max(0, maxDepth)
  2. wrapper.setCompressedLayoutHierarchy(compressed)
  3. uiDevice.waitForIdle()
  4. uiAutomation = uiDevice.getUiAutomation()
     若 uiAutomation == null:
       throw new IllegalStateException("UiAutomation not connected")
  5. rotation = uiDevice.getDisplayRotation()
     displayWidth = uiDevice.getDisplayWidth()
     displayHeight = uiDevice.getDisplayHeight()
  6. roots = new LinkedHashSet<AccessibilityNodeInfo>()（去重且保序）
     try:
       a. activeRoot = uiAutomation.getRootInActiveWindow()
          若 activeRoot != null，加入 roots
       b. 若 Build.VERSION.SDK_INT >= 30:
            allWindows = uiAutomation.getWindowsOnAllDisplays()
            若 allWindows != null:
              遍历 index = 0 .. allWindows.size()-1:
                windows = allWindows.valueAt(index)
                若 windows == null: continue
                遍历 window in windows:
                  若 window == null: continue
                  try:
                    root = window.getRoot()
                    若 root != null 且 !roots.add(root)，立即 root.recycle()
                  finally:
                    window.recycle()
          否则若 Build.VERSION.SDK_INT >= 21:
            windows = uiAutomation.getWindows()
            若 windows != null:
              遍历 window in windows（同上判空、提取 root 去重并在 finally 调 window.recycle()）
       c. 调用 ShizukuHierarchyXml.dumpHierarchy(
              rotation, displayWidth, displayHeight, effectiveMaxDepth, roots, androidAdapter)
          （顶层各 root 传入的 index 统一为 0，与 u2.jar 一致；dumpHierarchy 跳过 roots 中可能的 null 项）
       d. 返回 UTF-8 XML 字符串
     finally:
       逐个 recycle roots 中已收集的全部非空 AccessibilityNodeInfo（含步骤 6a/6b 途中异常路径）
```

### 5.3 节点序列化（`ShizukuHierarchyXml.writeNodeRec`）

```text
writeNodeRec(node, index, displayWidth, displayHeight, depthRemaining, out):
  1. 文本与固定字符串属性取值（与 u2.jar AccessibilityNodeInfoDumper.safeCharSeqToString 一致）：
     - safeString(cs)：cs == null 时返回 ""，否则执行 stripInvalidXmlChars(cs)。
     - 若 node 存在 RangeInfo，text = Float.toString(rangeInfo.getCurrent())；
       否则 text = safeString(node.getText())。
     - 所有固定字符串属性（text、resource-id、class、package、content-desc、以及 SDK>=26 的 hint）
       始终写出，绝不因空串省略（保障 Go hierarchy.go:203-205 正确置位 TextSet/DescSet/ResourceSet，
       使 observation/build.go:484 精确区分 RoleInput 的空串 value:"" 与缺失 value:null）。
  2. 窗口信息单次读取（SDK >= 21）：
     取一次 window = node.getWindow()（finally recycle）：
     - 若 SDK >= 30：displayId = (window == null ? 0 : window.getDisplayId())
     - bounds = [l, t, r, b] 源自 node.getBoundsInScreen()：
       a. intersectOrKeep(bounds, 0, 0, displayWidth, displayHeight)
       b. 若 window != null：intersectOrKeep(bounds, windowRect.l, t, r, b)
     - intersectOrKeep(target, l, t, r, b) 语义：
       仅当两矩形均为正面积且严格正面积相交
       （l < r && t < b && target[0] < r && l < target[2] && target[1] < b && t < target[3]）时，
       将 target 原地收缩为 [max(target[0], l), max(target[1], t), min(target[2], r), min(target[3], b)]；
       否则（不相交、仅边界相切或空矩形如 [0,0][0,0]）保持 target 原值不变（与 u2 AccessibilityNodeInfoHelper.intersectOrWarn 对齐且防空窗清零）。
  3. 净化与属性转义：
     - stripInvalidXmlChars(CharSequence)：按 Unicode code point 遍历（完整复刻
       0001-preserve-non-bmp-xml.patch：仅替换 0x0–0x8、0xB–0xC、0xE–0x1F、
       0x7F–0x84、0x86–0x9F、0xD800–0xDFFF、0xFDD0–0xFDDF、0xFFFE、0xFFFF 为 '.'，
       保留 >0xFFFF 的合法非 BMP 码点如 🌸/🚀）。
     - XML 属性值转义：& -> &amp;、< -> &lt;、> -> &gt;、" -> &quot;、
       \t -> &#9;、\n -> &#10;、\r -> &#13;（保留多行文本换行，防止 XML 属性规整吞换行）。
  4. 写出 <node ...> 全部属性：
     index, text, resource-id, class, package, content-desc,
     checkable, checked, clickable, enabled, focusable, focused,
     scrollable, long-clickable, password, selected, visible-to-user,
     editable, bounds
     + SDK>=24: drawing-order
     + SDK>=26: hint
     + SDK>=30: display-id
  5. 若 depthRemaining > 0：
     count = node.getChildCount()
     for i = 0 .. count-1:
       child = node.getChild(i)
       if child == null: continue
       try:
         if child.isVisibleToUser():
           writeNodeRec(child, i, displayWidth, displayHeight, depthRemaining - 1, out)
       finally:
         child.recycle()
  6. 写出 </node>（无可见子元素时自闭合 />）
```

### 5.4 异常、撤销、超时与上限行为

- **UiAutomation 断连 / Binder 异常**：`getWindowsOnAllDisplays()` / `waitForIdle()` 抛出 `IllegalStateException("UiAutomation not connected")` 或 `DeadObjectException` 时直接向上冒泡，由 `ShizukuU2Main.controlledErrorResolver` 映射为原固定分类（不泄露原始异常正文与节点内容）；Go 侧按既有 RPC 错误分类处理，无行为变化。
- **STOP / 超时取消**：`Device.Capture` 的 `ctx` 取消或 `SOCKET_TIMEOUT_MS`（15s）到期时断开回环连接；`ShizukuU2Main` 工作线程按现有 `DeadlineInputStream` 与 `BoundedOutputStream(64 MiB)` 边界终止，所有已取到的 `AccessibilityNodeInfo` / `AccessibilityWindowInfo` 在 `finally` 中回收。
- **超大树上限**：`ShizukuHierarchyXml` 不做静默截断，仍按 `maxDepth`（默认 `50`）与 `MAX_RESPONSE_BYTES`（`64 MiB`）有界输出；Go 侧 `parseHierarchyXML` 保持 `maxHierarchyNodes = 20000` 上限，超限时返回既有 `CodeHierarchy` 错误。
- **永远返回什么**：成功时返回合法 UTF-8 XML 文档（以 `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy rotation="...">` 开头，即使无窗口也返回空 `<hierarchy rotation="..."></hierarchy>`，Go 侧与既往一致产出空屏合成根）；失败时只返回受控 JSON-RPC 错误分类。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java` | 新增纯 JVM 类（零 `android.*`/`androidx.*` 导入，严格遵循 `android-control/test.ps1` 的 `--release 8` 编译约束）：Unicode 码点 XML 净化、XML 属性转义、`intersectOrKeep` 几何相交、`NodeAdapter` 接口、`dumpHierarchy` 序列化（含 `editable` 属性、空串不省略、`null` 根跳过、顶层 `index=0`）及可测的代理分发辅助方法 |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java` | 新增 Android 运行时适配类：封装 `InstrumentShellWrapper`/`UiDevice`/`UiAutomation` 反射调用、多屏窗口根收集、`AccessibilityNodeInfo` 读取与 `recycle()` 清理 |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java` | 在 `initializeAutomator` 中构建 `ShizukuHierarchyDumper` 并以 `AutomatorService` 动态代理包装 `implementation` 传给 `JsonRpcServer` |
| `android-control/app/src/test/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXmlTest.java` | 新增纯 JVM 单测：覆盖 `editable` 真/假输出、非 BMP 码点净化、XML 多行与特殊字符转义、`intersectOrKeep`、`maxDepth`、不可见/空子节点过滤及代理分发与异常解包 |
| `android-control/test.ps1` | 将 `ShizukuHierarchyXml.java` 与 `ShizukuHierarchyXmlTest.java` 接入纯 JVM 测试入口 |
| `internal/android/hierarchy.go` | `convert` 改为优先采信 `boolAttr(element.attrs, "editable")`，仅当 `editable` 属性缺席时回退 `strings.HasSuffix(node.ClassName, "EditText")` |
| `internal/android/hierarchy_test.go` | 新增单测覆盖 `editable="true"` 非 `EditText`（含 `AutoCompleteTextView`）、`editable="false"` 覆写 `EditText`、非法 `editable` 失败关闭及属性缺席回退 |
| `internal/device/types.go` | 更新 `RawNode.Editable` 注释，说明其源自层级 `editable` 属性（缺席时回退 `EditText` 后缀） |
| `docs/architecture.md` | 同步 `ShizukuU2Main` 层级采集输出 `editable`、解析层优先采信与固定 `u2.jar` 不变说明，以及发行版本号 `0.59.0` / `46` / `61` |
| `docs/benchmark.md`、`docs/control-protocol.md`、`docs/interface.md`、`docs/release.md`、`docs/runbook.md` | 同步其中引用的发行版本号示例由 `0.58.0` 至 `0.59.0`（与 `release/versions.json` 保持一致；契约字段与 `contract_version=46` 不变） |
| `release/versions.json` 及生成文件 | 推进发行版本至 `0.59.0`、`contract_version` 保持 `46`、`android_version_code` 推进至 `61`（按既有发版惯例与 `scripts/generate-version.ps1` 同步生成常量） |

### 6.2 配置与取值

- 不新增外部配置项或运行时开关。
- `DEFAULT_MAX_DEPTH = 50`：与 `AutomatorServiceImpl.dumpWindowHierarchy(boolean)` 及 Go 侧 `maxHierarchyDepth = 50`（[internal/android/hierarchy.go](../../../internal/android/hierarchy.go#L15)）完全一致。
- `MAX_RESPONSE_BYTES = 64 << 20`、`SOCKET_TIMEOUT_MS = 15000`、`maxHierarchyNodes = 20000` 保持不变。

### 6.3 日志与可观测性

- 不新增事件或日志字段，不写入任何节点文本、属性正文、XML 片段或异常消息，严格遵守 `AGENTS.md` 第 10 条日志白名单。
- 既有 `android.capture.done`（`display_id`/`count`/`ms`）与 `android.capture.failed` 保持不变，可用于实机对照抓帧耗时与节点数。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（`internal/engine`） | 不变；`ShizukuU2Main` 与 `internal/android` 仅提供只读采集事实，不持有会话或动作权威 |
| 固定 `u2.jar` 制品完整性 | 不变；`third_party/uiautomator/u2.jar` 字节与 `U2JarSHA256` 零改动 |
| 严格接入与公开契约 | 不变；`/api/*` 与 MCP 14 工具输入输出、错误码与 `contract_version=46` 零变化 |
| 事实分层与防误写保护 | 加强；采集侧与写入侧同用 `AccessibilityNodeInfo.isEditable()`，且 `password=true` 保护与写后精确读回确认保持不变 |
| 日志白名单与非 BMP 字符保留 | 不变；不记录原始树/异常正文，纯 JVM 净化器逐码点复刻 `0001-preserve-non-bmp-xml.patch` |
| 虚拟屏控制 UI 隔离 | 不变；`display-id` 按同一 `Api30Impl` 语义输出，Go 侧 `containsPackage(nodes, d.controlPackage)` 隔离校验保持生效 |

### 6.5 契约与文档影响

- 公开契约语义与结构（`/api/*`、`/v1/control/*`、MCP 14 工具、`contract_version=46`）：**无变化**。
- 需同步正式文档：
  - `docs/architecture.md`：更新采集链路说明与版本号 `0.59.0` / `46` / `61`；
  - `docs/benchmark.md`、`docs/control-protocol.md`、`docs/interface.md`、`docs/release.md`、`docs/runbook.md`：仅同步发行号示例 `0.58.0 → 0.59.0`（消除 `docs/` 与 `release/versions.json` 的版本漂移）。
- 实现后按 `AGENTS.md` 第 15 条交独立只读文档审计 subagent 审核全部变更的 `docs/` 文件。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

- 所有 `AccessibilityNodeInfo.isEditable() == true` 但 `class` 不以 `"EditText"` 结尾的输入控件，采集后均正确投影为 `role=input`、`actions` 含 `text`、`value` 携带字段文本：
  - Android 标准子类：`AutoCompleteTextView`、`MultiAutoCompleteTextView`、`SearchView$SearchAutoComplete`、`MaterialAutoCompleteTextView` 及厂商封装（如小米应用商店 `ClearableAutoCompleteTextView`）；
  - 跨端框架（Flutter / Compose / Lynx / React Native 等）中 `class` 为 `android.view.View` 或自定义类名但正确设置 `setEditable(true)` 的输入框。
- 同时消除只读 `EditText`（`isEditable() == false`）的静态假阳性，使静态拒绝与写入执行行为一致。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 控件在 Android 无障碍层报 `isEditable() == false`（如纯 Canvas 自绘框、游戏输入框、未声明可编辑语义的 WebView/自定义 View） | 本提案不改变可编辑权威定义，写入侧固定 `u2.jar` 的 `DisplayBoundTextService` 也硬性要求 `node.isEditable() == true`；此类真黑盒需独立讨论底层输入通道 |
| 控件的 `isEditable() == true`，但 `performAction(ACTION_SET_TEXT)` 后不更新 `getText()` 或 `isShowingHintText()` 失真 | 本提案不改动写后读回确认语义，按事实分层仍会落入 `409 text_result_uncertain` |
| 搜索栏未点击前本身只是一个跳转用 `Button`/`TextView`（点击后才打开带输入框的新页面） | 跳转前的假搜索栏本来就不是输入框，调用方仍须先 `tap` 打开输入页 |

### 7.3 成本

- **额外耗时**：几乎为零甚至略降。拦截替代了 `u2.jar` 的 `dumpWindowHierarchy`（单次遍历，不发二次 RPC），省去了无用的 `nafCheck` 递归检查，并将每个节点的 `getWindow()` 由两次合并为一次；仅多一次内存内 `node.isEditable()` 调用和每节点约 `16 B` XML 文本（` editable="false"`）。
- **额外日志量**：0 字节。
- **维护成本**：新增 2 个小型、边界清晰的 Java 文件与 1 个纯 JVM 单测文件，归属 APK 自有源码，随既有 `./android-control/build.ps1` 与 `./android-control/test.ps1` 构建验证。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| Go `internal/android/hierarchy_test.go`：`TestParseHierarchyEditableAttributeOverridesClassHeuristic`（**先红用例**） | `class="android.widget.AutoCompleteTextView"` + `editable="true"` 解析得 `Editable=true`；`class="android.view.View"` + `editable="true"` 得 `Editable=true`；`class="android.widget.EditText"` + `editable="false"` 得 `Editable=false`；`editable="yes"` / `editable=""` 失败关闭得 `Editable=false`；缺省 `editable` 时 `EditText` 回退 `true`、`Button` 回退 `false` |
| Go `internal/observation` 端到端投影回归测试（经 `parseHierarchy` → `observation.Builder.Build`） | `AutoCompleteTextView` + `editable="true"` 投影为 `RoleInput`、`Actions` 含 `ActionText`、`Value` 正确填充 |
| Java `ShizukuHierarchyXmlTest`：树序列化与 `editable` 属性 | 节点按真/假精确输出 `editable="true"` / `editable="false"`；`RangeInfo` 节点输出数值文本；`null` 文本/资源/类名/包名/描述/提示仍写出空串属性（如 `text=""`）而不省略；顶层各根 `index="0"` 且跳过 `null` 根；无可见子元素自闭合 |
| Java `ShizukuHierarchyXmlTest`：非 BMP Unicode 码点净化与 XML 特殊字符转义 | `🌸小爱✨测试🚀` 完整保留；U+0000..0008、U+FFFE、U+FFFF、孤立代理项变为 `.`；`& < > " \t \n \r` 正确转义并可被 XML 还原 |
| Java `ShizukuHierarchyXmlTest`：几何相交、深度截断与节点回收 | `intersectOrKeep` 相交收缩，无交、仅边界相切（如 `[0,0][10,10]` 与 `[10,0][20,10]`）及空矩形 `[0,0][0,0]` 均保持原 bounds；`maxDepth=0` 不递归子层；不可见子项与空子项跳过且全部非空子项均触发回收回调 |
| Java `ShizukuHierarchyXmlTest`：代理拦截与异常解包（反向对照） | `dumpWindowHierarchy(boolean)` 与 `(boolean, int)` 路由至 dumper（1 参默认 `maxDepth=50`）；`Object.toString`/`hashCode`/`equals` 按代理自身处理；其余方法转发底层实现；底层抛出异常时解包抛出目标异常，`InvocationTargetException.getTargetException()==null` 时安全回抛原异常 |
| 反向对照 | 去掉 `hierarchy.go` 的 `editable` 优先逻辑后，新增 `AutoCompleteTextView` 单测必须失败 |

全量测试按 `AGENTS.md` 第 24 条在代码与文档收敛后由主代理集中执行：`./android-control/test.ps1`、`./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1`、`go vet ./...`、`GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`、`./scripts/generate-version.ps1 -Check`。

### 8.2 实机/系统级

遵循 `AGENTS.md` 第 19 条发布交付默认范围：
1. 从干净源码提交构建正式签名 `control.apk`（`0.59.0` / 契约 `46` / `versionCode=61`）与 Windows 主机 `build/mcp-probe.exe`，双清单经 `./scripts/verify-manifest.ps1` 核验 `PASS`。
2. 同签名覆盖安装 `control.apk` 至真机（保留 App 私有数据与接入密钥），确认 `/health` 返回 `0.59.0` / `46`、`status` 返回 `can_start=true`。
3. 经 `adb forward` 转发双端口，使用新构建 `build/mcp-probe.exe` 独立验证手机 HTTP MCP。
4. 最小实机闭环（覆盖本次变更行为）：
   - 打开小米应用商店搜索页（`com.xiaomi.market/.ui.SearchActivityPhone`，虚拟屏或主屏）：确认原 `ClearableAutoCompleteTextView` 节点现被投影为 `role=input`、含 `text` 动作与 `value`；对其执行 `act(text, auto_submit=false)` 取得 `outcome=executed` 且后观察值与写入文本一致（涵盖中文文本及非 BMP 表情字符校验）；
   - 对照验证：普通 `EditText` 正常可写、普通 `role=button` 仍被静态拒绝 `422 target_not_editable`、虚拟屏控制 UI 隔离与基础 `observe`/`act`/`end` 收尾正常。
5. 依赖 Agent 宿主配置与重连默认由用户处理，验证记录中明确区分磁盘替换、独立进程验证与依赖方切换。

### 8.3 记录

实现并验证完成后，写入 `maintenance/verification/hierarchy-editable-attribute.md`，注明实现提交 hash、构建与清单结果、真机型号/系统、实际命令与真实结果。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 总体路线 | 路线 R4：在 `ShizukuU2Main` 输出真实 `AccessibilityNodeInfo.isEditable()`，Go 解析层优先采信 |
| 公开契约 | 不改变（`contract_version=46` 不变，不引入降级写入模式或新工具参数） |
| 固定 `u2.jar` | 不改动（SHA-256 保持不变） |
| 发行版本与交付范围 | `0.59.0` / `contract_version=46` / `android_version_code=61`；按 AGENTS.md 第 19 条执行单 APK 覆盖安装、最小实机闭环与同源 `build/mcp-probe.exe` 替换验证 |
| Go 解析回退规则 | XML 含 `editable` 时严格以该属性为准（含 `editable="false"` 覆写 `EditText`）；仅属性缺席时回退 `HasSuffix(ClassName, "EditText")` |
| `NAF` 属性 | 新 dumper 不输出 `NAF`，避免多余无障碍子树遍历（Go 侧从未读取 `NAF`） |

### 9.2 未决

无阻断实施的未决项（若用户希望在实机覆盖安装时调整目标设备或交付范围，可在确认本提案时一并说明）。

---

## 10. 实施顺序

1. **步骤 1（Go 解析层，先红后绿）**：先在 `internal/android/hierarchy_test.go` 新增失败用例证明现行 `AutoCompleteTextView` + `editable="true"` 假阴性，再修改 `internal/android/hierarchy.go` 与 `internal/device/types.go` 使测试转绿。
2. **步骤 2（Java 纯 JVM XML 序列化与代理分发，可与步骤 1 并行）**：新增 `ShizukuHierarchyXml.java`（零 `android.*`/`androidx.*` 导入，遵循 `--release 8`）与 `ShizukuHierarchyXmlTest.java`，接入 `android-control/test.ps1` 并通过全部纯 JVM 测试。
3. **步骤 3（Android 运行时适配与 `ShizukuU2Main` 接入）**：新增 `ShizukuHierarchyDumper.java` 并在 `ShizukuU2Main.java` 安装 `AutomatorService` 代理拦截 `dumpWindowHierarchy`。
4. **步骤 4（版本与正式文档同步）**：更新 `release/versions.json`（`0.59.0` / `46` / `61`）并运行 `scripts/generate-version.ps1`，同步 `docs/architecture.md` 以及 `docs/benchmark.md`、`docs/control-protocol.md`、`docs/interface.md`、`docs/release.md`、`docs/runbook.md` 中的发行号示例至 `0.59.0`。
5. **步骤 5（全量测试与独立文档审计）**：主代理执行全量 Go/Android 测试、交叉编译与 `generate-version.ps1 -Check`；同步发起独立只读 `docs/` 审计并修正至 `CLEAN`。
6. **步骤 6（提交实现 → 构建发布 → 实机验证 → 归档）**：先提交实现代码，再以干净工作树构建签名 APK 与 `build/mcp-probe.exe`、核验双清单、实机覆盖安装与闭环验证；最后补齐验证记录与本提案 §11 并归档至 `maintenance/proposals/implemented/`。

---

## 11. 实现结果

实现提交 `a297214af06360c602a2852a2d67cb452d82bac2`。独立文档审计复检 `CLEAN`，完整命令和实机证据见[验证记录](../../verification/hierarchy-editable-attribute.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 两个 RPC 重载走新采集链，其他调用委托给固定 JAR | `ShizukuU2Main.initializeAutomator`、`ShizukuHierarchyXml.wrapService` |
| 单次读取活跃窗口与全屏窗口列表，保序去重，回收节点和窗口 | `ShizukuHierarchyDumper.dumpWindowHierarchy`、`collectRoots`、`AndroidNodeAdapter.attributes` |
| 保持 XML 属性、Unicode、正面积裁剪和深度边界，输出真实 `editable` | `ShizukuHierarchyXml.dumpHierarchy`、`writeNodeRec`、`intersectOrKeep`、`appendAttributeValue` |
| 属性优先及旧 XML 回退 | `internal/android/hierarchy.go` 的 `hierarchyBuilder.convert`，`internal/device/types.go` 的 `RawNode.Editable` |
| 先红后绿、公开树投影及 JVM 对照 | `TestParseHierarchyEditableAttributeOverridesClassHeuristic`、`ShizukuHierarchyXmlTest` 和 `android-control/test.ps1` |
| 版本与发布 | `release/versions.json`、生成常量、六份正式文档。双清单核验后覆盖安装 `0.59.0/46/61`、替换 Windows 探针并完成实机闭环 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 投影用例的文件位置 | 与解析用例放在 `internal/android/hierarchy_test.go`，经真实 `parseHierarchy` 调用 `observation.Builder.Build`，避免为访问非导出解析入口新增生产接口。 |
| 动态代理的受控错误 | 除反射解包外，`controlledErrorResolver` 还通过 `serviceFailure` 解开 Java 代理为未声明的受检异常添加的外层包装，原有错误分类得以保留。 |
| 取消与响应上限 | 保留现有 Go 请求取消、socket 读期限和 64 MiB RPC 输出上限。请求取消可以停止等待，Java 的输入流期限和输出上限无法抢占已经进入的 Android Binder 调用。节点与窗口在取得控制返回后按 `finally` 回收。 |
| 拒绝码记录 | §8.2 简写的 `target_not_editable` 是 `error.details.reason`。实机为 HTTP 422、`error.code=text_target_uncertain`，与 §1.2 和现行契约一致。 |
| 正式文档审计意见 | 采纳六份触及文档内的局部修正，依据现行代码核准读回预算、主屏同步校验、分镜尺寸和 shell 结案续租，依据脚本核准双清单和评测预检。两轮复检收敛至 `CLEAN`，行为变更范围维持原方案。 |
| 依赖方切换 | 未执行。依赖方 Agent 的配置与重连由使用者处理。独立 HTTP MCP 探针已单独通过。 |

---

## 附：本提案不改变的事项

- `third_party/uiautomator/u2.jar` 二进制文件及其 SHA-256 校验逻辑。
- `/api/*`、`/v1/control/*` 与 MCP 14 工具的请求/响应 Schema、错误码、工具目录指纹及 `contract_version=46`。
- `act(text)` 的静态门禁、三步定向绑定、聚焦复查、写后精确读回、提交原语与 `partial`/`uncertain` 事实分层规则。
- `DisplayBoundTextService`（`setTextOnDisplay`/`getTextOnDisplay`）的实时匹配与写入行为。
- 仅支持 `isEditable()==true` 的可编辑判定边界（不放宽至普通非可编辑按钮或黑盒自绘输入）。
- `internal/observation` 的 `RoleInput` 投影、`value`/`label` 规则、保号连续性与树预算。
- 日志字段白名单、虚拟屏隔离与恢复屏障语义。
