# 提案：扩展 `act.key` 应用内按键白名单与修饰键组合

状态：已实现（实现提交 `96a4dcbbed8f05b9563b383d7776edad02d844a1`，`2026-12-09`）。
基线提交：`c509e3c3b800925cbde6c3e1b7dafeeb07300941`（分支 `master`，`2026-12-09`）。
适用范围：`POST /api/act`（`operation.type="key"`）、MCP `act` 工具、引擎静态准入/收敛档位/控制摘要、Android `input` 适配层与控制 App Shizuku 规则及展示文案。
影响范围：`internal/protocol`、`internal/engine`、`internal/android`、`internal/mcp`、`scripts/mcp-probe`、`android-control`、`release/versions.json`、`docs/`。
契约（`/api/*` 字段与 `contract_version`）：改变（`act` 的 `operation.key` 白名单由 9 键扩至 59 键；`operation` 新增 `key` 分支专属可选数组 `modifiers`；同步递增 `contract_version` `46 → 47`、`release_version` `0.59.0 → 0.60.0`、`android_version_code` `61 → 62`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，
须按当时的 `HEAD` 重新核对（重点：`internal/protocol/requests.go`、`internal/protocol/encode.go`、`internal/engine/act.go`、`internal/engine/settle.go`、`internal/engine/control_activity.go`、`internal/android/foreground.go`、`internal/mcp/schema.go`、`android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java`、`android-control/app/src/main/java/com/mobileuse/vnext/ControlCopy.java`）。

---

## 0. 摘要

当前 `act(operation.type="key")` 仅支持 9 个无修饰单键，无法完成应用内左右光标移动、行首行尾跳转、向前删除、全选/撤销/剪贴板快捷键、聊天框 `SHIFT+ENTER` 换行、`SHIFT+TAB` 反向切焦点以及终端/编辑器常用组合键。本提案选定 **R2**：将 `operation.key` 扩充至 59 个应用内编辑/导航/剪贴板/字母数字键，新增 `key` 分支专属可选数组 `operation.modifiers`（`CTRL`/`ALT`/`SHIFT`/`META`，其中 `META` 仅限主屏 `display_id==0`），统一通过 `/system/bin/input -d <displayID> keyevent/keycombination KEYCODE_*` 派发，并补齐收敛分档与控制 App 脱敏展示。明确不纳入音量/媒体/通知栏/电源等设备控制键、不纳入按键长按或连按（repeat）、不改动 `u2.jar` 与 `act.text`/`act.tap` 语义。

---

## 1. 问题

### 1.1 现象与代价

1. **应用内编辑与导航缺键直接静态拒绝**：调用 `act(key)` 发送 `DPAD_LEFT`、`DPAD_RIGHT`、`DPAD_CENTER`、`FORWARD_DEL`、`MOVE_HOME`、`MOVE_END`、`PAGE_UP`、`PAGE_DOWN`、`SPACE`、`MENU`、`SEARCH`、`COPY`、`CUT`、`PASTE` 或单字母/数字快捷键（如终端、网页/应用快捷键）时，接入层直接返回 `422 unsupported_key`（`CodeInvalidKey`），Agent 无法操作光标、选区或水平焦点。
2. **无修饰键组合通道**：`operation` 仅接受单字段 `key`，携带任何额外字段即返回 `422 invalid_request`。对于聊天框 `SHIFT+ENTER`（换行不发送）、表单 `SHIFT+TAB`（反向切焦点）、编辑器/WebView `CTRL+A`/`CTRL+C`/`CTRL+V`/`CTRL+X`/`CTRL+Z`/`CTRL+F`/`SHIFT+DPAD_*`、终端 `CTRL+C`/`CTRL+D`/`CTRL+L` 等场景，Agent 无法通过 `act` 完成，往往被迫退回多次点击或绕道 `shell`。
3. **仅靠 `act.text` 无法替代键盘原语**：`act.text` 面向整字段覆写（`setTextOnDisplay`）和可选提交，面向无独立可写节点或依赖快捷键/光标微调的场景（如多行编辑局部修改、终端、非标准编辑器、焦点导航）缺少受控原语。

### 1.2 证据链

#### 现有代码链路

1. **协议白名单与严格解码**：
   - `internal/protocol/requests.go:357-361` 将 `protocol.Keys` 固定为 9 键：`BACK`、`ENTER`、`DEL`、`TAB`、`ESCAPE`、`DPAD_UP`、`DPAD_DOWN`、`HOME`、`APP_SWITCH`。
   - `internal/protocol/requests.go:659-673` `rawOperation` 无 `modifiers` 字段；`internal/protocol/requests.go:842-858` `case "key"` 拒绝除 `key` 外的一切成员，且仅查 `Keys[key]`。
   - `internal/protocol/encode.go:416-428` 仅写出 `key` 字段。
2. **引擎静态准入、派发、收敛与控制摘要**：
   - `internal/engine/act.go:508-516` 仅对 `HOME`/`APP_SWITCH` 做 `screen.ID != 0` 门禁（返回 `422 unsupported_key`）。
   - `internal/engine/engine.go:287` 定义 `Device.Key(ctx context.Context, displayID int, key string) (device.DispatchReceipt, error)`；`internal/engine/act.go:1972-1973` 与 `internal/engine/text_submit.go:668` 调用该接口。
   - `internal/engine/settle.go:233-238` 仅将 `DEL`/`TAB`/`DPAD_UP`/`DPAD_DOWN` 归入 `settleActionKeyEdit`，其余全部走 `settleActionAct`。
   - `internal/engine/control_activity.go:269-270`、`304-306` 将 `operation.Key` 原样写入 `activity.Key`，经 `ControlWork.Key`（`internal/protocol/responses.go:1600,1673`）同步给控制 App。
3. **Android 适配层与 Shizuku 规则**：
   - `internal/android/foreground.go:140-156`、`241-245` 直接拼装 `input -d <displayID> keyevent <key>`（未加 `KEYCODE_` 前缀，也不支持 `keycombination`）。
   - `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java:68, 466-469` 仅放行 5 段 `input -d <id> keyevent <KEY>`（正则 `KEY_PATTERN = ^[A-Z0-9_]{1,64}$`），拒绝 `keycombination` 或更多参数。
4. **MCP 工具目录与探针**：
   - `internal/mcp/schema.go:213`、`329-332` 将 `operation.key` 枚举固定为 9 键，无 `modifiers` 定义。
   - `scripts/mcp-probe/checks.go:389-405` 校验 `act` 分支专属成员（如 `bubble`/`auto_submit`/`submit_ref`）不得发布 JSON Schema `default`。
5. **控制 App 文案**：
   - `android-control/app/src/main/java/com/mobileuse/vnext/ControlCopy.java:354-367` 仅映射 9 键中文名称，未知值回落 `"按键"`。

#### Android 16 实机探针取证（`2026-12-09`，Xiaomi `24117RK2CC`，Android 16 / API 36）

在主屏（`display_id=0`）与临时虚拟屏（`display_id=461`，经系统 `overlay_display_devices` 创建）分别启动受控 `KeyProbeActivity`（含两个 `EditText` 与 `dispatchKeyEvent` 埋点），通过 `/system/bin/input`（即 `cmd input`）实测：

1. **单键与 `KEYCODE_` 前缀**：`input -d <id> keyevent KEYCODE_0 / KEYCODE_3 / KEYCODE_A / KEYCODE_SPACE / KEYCODE_Z / KEYCODE_DPAD_LEFT / KEYCODE_FORWARD_DEL / KEYCODE_MOVE_HOME / KEYCODE_MOVE_END / KEYCODE_DEL / KEYCODE_TAB / KEYCODE_PAGE_UP / KEYCODE_PAGE_DOWN / KEYCODE_DPAD_CENTER / KEYCODE_MENU / KEYCODE_SEARCH / KEYCODE_COPY / KEYCODE_CUT / KEYCODE_PASTE` 在主屏与虚拟屏均返回 `rc=0`（耗时约 `74–143 ms`，仅主屏 `KEYCODE_SEARCH` 一次为 `361 ms`），`EditText` 字符、光标与焦点行为完全符合预期。
2. **组合键与 `metaState`**：`input -d <id> keycombination` 在主屏与虚拟屏均正确向目标屏 `KeyEvent` 注入累计 `metaState`（约 `96–128 ms`）：
   - `KEYCODE_SHIFT_LEFT KEYCODE_A` → `meta=0x41 (shift=true)`，输出大写 `'A'`；
   - `KEYCODE_SHIFT_LEFT KEYCODE_ENTER` → `meta=0x41`，多行框插入换行 `\n`；
   - `KEYCODE_SHIFT_LEFT KEYCODE_TAB` → `meta=0x41`，焦点由 `edit2` 切回 `edit1`；
   - `KEYCODE_SHIFT_LEFT KEYCODE_DPAD_LEFT` → 选区 `5..4`；
   - `KEYCODE_CTRL_LEFT KEYCODE_A / C / X / Z` → `meta=0x3000 (ctrl=true)`，完成全选 `0..5`、剪切至 `""`、撤销恢复 `"hello"`；
   - `KEYCODE_CTRL_LEFT KEYCODE_SHIFT_LEFT KEYCODE_DPAD_LEFT` → `meta=0x3041 (ctrl=true, shift=true)`，按词选区 `8..4`；
   - `KEYCODE_ALT_LEFT KEYCODE_DPAD_LEFT` → `meta=0x12 (alt=true)`，跳至行首 `0..0`。
3. **`META` 全局拦截实证**：`input -d 461 keycombination KEYCODE_META_LEFT KEYCODE_A` 即使指定虚拟屏 `-d 461`，仍被系统 `PhoneWindowManager` 拦截并触发焦点变化，证实 `META` 不能在虚拟屏放开。
4. **两条客观环境现象**：
   - `CTRL+C`/`KEYCODE_COPY`/`KEYCODE_CUT` 均触发了 `EditText` 与 `ClipboardService` 交互（`CUT` 成功删字），但本机 ROM 日志记录 `ClipboardService: Could not grant permission to primary clip. Clearing clipboard. pkg = com.android.shell`，导致同探针后续 `CTRL+V`/`KEYCODE_PASTE` 读到空剪贴板；这属系统剪贴板隐私策略，不影响 `KeyEvent` 投递正确性。
   - AOSP `InputShellCommand.runKeyCombination` 按 FIFO 顺序注入 `ACTION_UP`（先放修饰键、再放主键），且当窗口因系统拦截（如 `META+A`）失焦时，`InputDispatcher` 会向失焦窗口补发待取消的 `ACTION_UP` 事件；窗口保持焦点的所有常规编辑/导航组合均未观察到功能异常。

### 1.3 为什么直觉会出错

1. **直觉陷阱 1：“直接把短键名传给 `input keyevent`”**。Android `KeyEvent.keyCodeFromString` 会先将纯数字解析为整型 keycode：`"0"` 是 `KEYCODE_UNKNOWN`，`"3"` 是 `KEYCODE_HOME`，`"4"` 是 `KEYCODE_BACK`，`"5"` 是 `KEYCODE_CALL`。开放 `0`–`9` 后若不在适配层强制补全 `KEYCODE_` 前缀，按数字 `3` 会直接触发回桌面。
2. **直觉陷阱 2：“`META` 既然带 `-d <displayID>`，在虚拟屏放开也没事”**。实机探针已证明 `KEYCODE_META_LEFT KEYCODE_A` 即使带 `-d 461` 仍触发全局系统快捷键拦截，破坏虚拟屏隔离。
3. **直觉陷阱 3：“直接把 `operation.Key` 原样放入 `ControlWork.Key`”**。一旦允许单按 `A`–`Z`/`0`–`9`（以及 `SHIFT+A`–`Z` 输大写字母），调用方若逐键输入敏感内容，原样透传会把明文字符暴露到控制 App 界面与同步快照，违背控制摘要不暴露输入正文的红线。
4. **直觉陷阱 4：“一次开放全部 Android `KEYCODE_*` 或改成隐藏 API 反射注入”**。全量开放会把音量/电源/通话等高危设备键混入 `act.key` 并膨胀 MCP Schema；而自研反射 `IInputManager.injectInputEvent` 换取极小收益却引入跨版本/ROM 维护风险，且与项目既有决策一致（`input` 单次实测 ~100ms 已足够稳定）。

---

## 2. 目标与非目标

### 目标

1. 将 `act` 的 `operation.key` 封闭白名单由 9 键扩充为 **59 键**（覆盖既有 9 键 + 14 个应用内导航/光标/编辑/剪贴板键 + `A`–`Z` 26 键 + `0`–`9` 10 键，字母数字键支持单按与组合）。
2. 为 `operation.type="key"` 新增可选字符串数组 `operation.modifiers`（枚举 `CTRL`、`ALT`、`SHIFT`、`META`），严格校验非 `null`、非空、拒绝重复并在校验通过后按固定顺序排序，且禁止非 `key` 分支及 `HOME`/`APP_SWITCH` 携带。
3. 虚拟屏门禁保持与既有口径一致：`screen.ID != 0` 时静态拒绝 `HOME`、`APP_SWITCH` 以及包含 `META` 的组合键（`422 unsupported_key`，不认领 `O`）。
4. Android 适配层与 `ShizukuServiceRules.parseInput` 统一采用 `KEYCODE_` 前缀的 `keyevent` 与受控 `keycombination`，杜绝数字码误解析与任意参数注入。
5. 扩展 `ActKeyEdit` / `Act` 收敛分档，并在控制 App 展示完整功能键与组合键中文文案，同时对纯字符/数字单键（含纯 `SHIFT` + 字母/数字）在引擎侧脱敏。
6. 按发布默认范围完成版本递增、单 APK 覆盖安装、最小实机闭环与 Windows `build/mcp-probe.exe` 替换验收。

### 非目标

- **不纳入设备控制键**：音量、媒体播放、亮度、通知栏/快捷设置、电源/锁屏、通话、截图键等暂不纳入（留待后续评估独立工具集）。
- **不纳入标点符号键与 `F1`–`F12`**。
- **不纳入按键长按（`--longpress`/`--duration`）与连按（`repeat`）**。
- **不处理或绕过系统剪贴板隐私策略**（`COPY`/`CUT`/`PASTE` 与 `CTRL+C/X/V` 严格表达 `KeyEvent` 注入原语，不额外读写剪贴板服务）。
- **不修改 `u2.jar`、不引入隐藏 API 反射**。
- **不改变 `act.tap`/`long_press`/`text`/`swipe`/`scroll` 语义、`O/P` 单向消费规则、`eventlog` 字段白名单或独立 STOP 路径**。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 什么都不做** | 维持现有 9 键，无 `modifiers` | 零改动 | 持续无法完成左右移动、前删、行首尾跳转、`SHIFT+ENTER`/`SHIFT+TAB`/`CTRL+A/Z` 等高频应用内操作 |
| **R2（选定）`key` 扩至 59 键 + 可选 `modifiers` + `input keyevent/keycombination`** | `operation` 在 `key` 分支新增可选 `modifiers`；适配层补 `KEYCODE_` 前缀并按固定顺序映射 `keycombination`；更新 `ShizukuServiceRules`、`settle`、`ControlCopy`、MCP Schema 与文档 | 需递增 `contract_version` 并发布单 APK + 主机探针；受 AOSP `keycombination` FIFO 释放顺序约束 | 若未来某 Android 版本/ROM 破坏 `cmd input keycombination` 行为，需切至底层事件注入；剪贴板键的实际粘贴仍受系统隐私策略约束 |
| **R3 `keys` 数组或 `"CTRL+C"` 字符串语法** | 用 `keys: ["CTRL_LEFT","C"]` 或在 `key` 字符串内解析 `"CTRL+C"` | 破坏 `key` 纯枚举 Schema 或暴露左右修饰键与无序任意双键（如 `["BACK","HOME"]`） | LLM 易传错修饰键名或非法双键组合，校验与文档成本更高 |
| **R4 改 `u2.jar` 或反射 `IInputManager.injectInputEvent`** | 在 Java 侧手写 `KeyEvent` 序列实现 LIFO 释放 | 需重打 `u2.jar` 补丁或维护 hidden API 反射与时间戳/设备 ID 构造 | 跨 ROM/SDK 兼容性风险远高于收益 |

**选择理由**：实机探针已验证 R2 在 Android 16 主屏与虚拟屏上 `metaState` 与编辑/导航效果完整可用、延迟 ~100ms 且改动聚焦可控。仅当未来目标系统出现 `input keycombination` 无法设置 `metaState` 或因 FIFO `ACTION_UP` 在主流应用触发可复现故障时，才触发重新评估 R4。

---

## 4. 判据

### 4.1 按键封闭白名单（59 键）

`protocol.Keys` 严格包含以下 59 个大写短名（精确匹配，大小写敏感，不接受 `KEYCODE_` 前缀或数字码别名）：

| 分组 | 键名 | 数量 |
| --- | --- | ---: |
| 既有导航/系统 | `BACK`、`HOME`、`APP_SWITCH`、`ESCAPE`、`ENTER` | 5 |
| 既有编辑/方向 | `DEL`、`TAB`、`DPAD_UP`、`DPAD_DOWN` | 4 |
| 新增导航/光标/功能 | `DPAD_LEFT`、`DPAD_RIGHT`、`DPAD_CENTER`、`FORWARD_DEL`、`MOVE_HOME`、`MOVE_END`、`PAGE_UP`、`PAGE_DOWN`、`SPACE`、`MENU`、`SEARCH` | 11 |
| 新增剪贴板单键 | `COPY`、`CUT`、`PASTE` | 3 |
| 新增字母键 | `A`、`B`、`C`、`D`、`E`、`F`、`G`、`H`、`I`、`J`、`K`、`L`、`M`、`N`、`O`、`P`、`Q`、`R`、`S`、`T`、`U`、`V`、`W`、`X`、`Y`、`Z` | 26 |
| 新增数字键 | `0`、`1`、`2`、`3`、`4`、`5`、`6`、`7`、`8`、`9` | 10 |

### 4.2 `modifiers` 准入与归一化规则

1. **分支归属**：`modifiers` 仅 `operation.type == "key"` 可出现；出现在 `tap`/`long_press`/`text`/`swipe`/`scroll` 上一律返回 `422 invalid_request`（解码、编码与 `ValidateEffectiveDefaults` 三处一致）。
2. **结构与元素约束**：
   - 省略 `modifiers` 表示无修饰单键（Go 结构体中为 `nil` 且 `HasModifiers=false`）；
   - 显式 `null`、非 JSON 数组、空数组 `[]`（含 Go 直调传入非 `nil` 空切片 `[]string{}` 或 `HasModifiers=true` 且空切片）、长度 `> 4`、元素非字符串或包含重复修饰键 → `422 invalid_request`；
   - 元素字符串不在封闭枚举 `{"CTRL", "ALT", "SHIFT", "META"}` 中（含小写如 `"ctrl"` 或别名如 `"CTRL_LEFT"`）→ `422 unsupported_key`；
   - `key` 为 `HOME` 或 `APP_SWITCH` 且 `modifiers` 非空 → `422 unsupported_key`（在 `parseOperation`、`ValidateEffectiveDefaults` 与 `encodeOperation` 统一拒绝）。
   - `ValidateEffectiveDefaults` 对 `type == "key"` 同样完整校验 `Keys[o.Key]` 与上述全部 `modifiers` 约束，确保 Go 直调 `Engine.Act` 与 `client.Act` 不会绕过 HTTP 解码门禁。
3. **规范化顺序**：调用方输入顺序不限，**拒绝重复修饰键后**统一按固定顺序排序为：
   `CTRL` → `ALT` → `SHIFT` → `META`（不原地修改调用方传入切片；`Engine.Act` 入口在计算收敛档位与控制摘要前即对副本完成规范排序）。
4. **虚拟屏门禁（`internal/engine/act.go` 认领前静态检查）**：
   - 当 `obs.Screen.ID != 0` 且（`operation.Key ∈ {"HOME", "APP_SWITCH"}` 或 `operation.Modifiers` 包含 `"META"`）时，静态拒绝返回 `422 unsupported_key`，**不认领 `O`**。

### 4.3 Android 命令行映射与 Shizuku 规则

1. **单键（`len(modifiers) == 0`）**：
   `input -d <displayID> keyevent KEYCODE_<KEY>`
2. **组合键（`1 <= len(modifiers) <= 4`）**：
   `input -d <displayID> keycombination <MOD_1> [...<MOD_n>] KEYCODE_<KEY>`
   其中修饰键映射表固定为：
   - `CTRL` → `KEYCODE_CTRL_LEFT`
   - `ALT` → `KEYCODE_ALT_LEFT`
   - `SHIFT` → `KEYCODE_SHIFT_LEFT`
   - `META` → `KEYCODE_META_LEFT`
3. **`ShizukuServiceRules.parseInput` 校验**：
   - `keyevent`：`parts.length == 5`，`parts[4]` 必须匹配 `^KEYCODE_[A-Z0-9_]{1,56}$`（彻底拒绝裸数字如 `"3"`/`"4"`）；
   - `keycombination`：`6 <= parts.length <= 9`；`parts[4 .. parts.length-2]` 必须全部属于上述 4 个 `KEYCODE_*_LEFT` 且**严格按 `CTRL < ALT < SHIFT < META` 递增无重复**；`parts[parts.length-1]` 必须匹配 `^KEYCODE_[A-Z0-9_]{1,56}$` 且不得为这 4 个修饰键之一。拒绝 `-t` 或任何附加标志。
   - **安全边界核对**：该规则严格收窄于旧版 `KEY_PATTERN`（拒绝裸数字），且只放行最多 4 修饰 + 1 主键的 `keycombination`，不放开任意 shell 拼接。

### 4.4 收敛档位分类（`settleActionForOperation`）

对 `operation.Type == "key"`：

- 归入 **`ActKeyEdit`**（80ms / 2–3 帧 / 200ms / 1400ms）：
  1. 无修饰（`len(modifiers) == 0`）且 `key` 属于编辑/光标/方向/剪贴板/字符集：`DEL`、`FORWARD_DEL`、`TAB`、`DPAD_UP`、`DPAD_DOWN`、`DPAD_LEFT`、`DPAD_RIGHT`、`MOVE_HOME`、`MOVE_END`、`PAGE_UP`、`PAGE_DOWN`、`SPACE`、`COPY`、`CUT`、`PASTE`、`A`–`Z`、`0`–`9`；
  2. **仅含 `SHIFT` 修饰**（`modifiers == ["SHIFT"]`）且 `key` 属于上述编辑/光标/方向/字符集或 `ENTER`（如 `SHIFT+ENTER`、`SHIFT+TAB`、`SHIFT+DPAD_*`、`SHIFT+A`）。
- 归入 **`Act`**（200ms / 2–4 帧 / 260ms / 2200ms）：
  1. 无修饰的导航/确认/应用功能键：`BACK`、`HOME`、`APP_SWITCH`、`ESCAPE`、`ENTER`、`DPAD_CENTER`、`MENU`、`SEARCH`；
  2. 任何包含 `CTRL`、`ALT` 或 `META` 的组合键（可能触发查找栏、切页、关闭标签或系统面板）；以及 `SHIFT` + 非编辑导航键（如 `SHIFT+BACK`、`SHIFT+ESCAPE`、`SHIFT+MENU`、`SHIFT+SEARCH`、`SHIFT+DPAD_CENTER`）。

### 4.5 控制 App 摘要与隐私脱敏规则

1. **不新增 `ControlWork` 线字段**，继续复用 `ControlWork.Key`（`string`）：
   - **隐私脱敏**：若 `key` 属于 `A`–`Z` 且 `modifiers` 为空或仅为 `["SHIFT"]`，引擎填入 `"CHAR"`（控制 App 显示 `按字符键`）；若 `key` 属于 `0`–`9` 且 `modifiers` 为空或仅为 `["SHIFT"]`，引擎填入 `"DIGIT"`（控制 App 显示 `按数字键`）。绝不把逐键输入的字母或数字明文传给控制端。
   - **单功能键**：`modifiers` 为空且非字母/数字，原样填入键名（如 `"DPAD_LEFT"` → `按方向左键`，`"FORWARD_DEL"` → `按向前删除键`，`"COPY"` → `按复制键`）。
   - **组合键**：除上述纯 `SHIFT` + 字母/数字外，按规范化顺序拼装为 `<MOD1>+<MOD2>+...+<KEY>`（如 `"CTRL+C"` → `按 Ctrl+C`，`"SHIFT+ENTER"` → `按 Shift+Enter`，`"CTRL+SHIFT+DPAD_LEFT"` → `按 Ctrl+Shift+方向左键`）。
2. **`ControlCopy.keyAction` 渲染**：支持全量单功能键中文、`CHAR`/`DIGIT` 脱敏标签，以及任意合法 `<MOD>+...+<KEY>` 组合串的中文/可读格式化（未知串仍安全回落 `"按键"`，不回显未知原文）。

---

## 5. 算法

### 5.1 解码与静态准入流程

```text
DecodeAct(body)
  └─ parseOperation(raw)
       ├─ 非 "key" 分支若 raw.Modifiers 存在 -> 422 invalid_request
       └─ "key" 分支:
            1. 校验互斥字段（target/from/to/text/container/direction/amount/duration_ms/bubble/auto_submit/submit_ref 均须缺席）
            2. 解析 key 字符串；!protocol.Keys[key] -> 422 unsupported_key
            3. 若 raw.Modifiers 存在:
                 - null / 非数组 / len==0 / len>4 / 元素非字符串 / 重复 -> 422 invalid_request
                 - 元素不在 {CTRL, ALT, SHIFT, META} -> 422 unsupported_key
                 - 拒绝重复后按固定顺序排序为 [CTRL, ALT, SHIFT, META] 子序列
            4. 若 (key == HOME || key == APP_SWITCH) && len(modifiers) > 0 -> 422 unsupported_key
            5. op.ValidateEffectiveDefaults()

Engine.Act(ctx, agent, p, req)
  ├─ req.Operation.ValidateEffectiveDefaults()   // 防直调绕过 HTTP 解码（含非 nil 空切片、Keys[Key] 与 Modifiers 校验）
  ├─ 对副本规范排序 operation.Modifiers          // 保证 settle、control_activity 与 Device.Key 看到一致的规范顺序
  ├─ registerOperation(p) / settleActionForOperation(&op) / controlActBaseActivity(&op)
  ├─ staticActCheckLocked(...)                   // 会话与 ready O 检查
  ├─ staticActContentCheck(obs, op):
  │    └─ case "key":
  │         if screen.ID != 0 && (key in {HOME, APP_SWITCH} || hasModifier(op, "META"))
  │           -> 422 unsupported_key (O 未认领)
  ├─ acquireWork -> claimObservationLocked (O 单向 ready -> claimed)
  ├─ revalidateActTarget (ProbeDisplay + foregroundMatches，与既有 key 路径完全一致)
  ├─ dispatchAct:
  │    └─ e.dev.Key(work.Ctx, displayID, operation.Key, operation.Modifiers)
  │         └─ android.Device.Key -> inputArgv -> runShellV2 -> ShizukuServiceRules.parseInput
  └─ 后观察 settleCapture (按 ActKeyEdit 或 Act 策略) -> 提交并发布新 O
```

### 5.2 异常、撤销与超时行为

| 场景 | 行为与返回值 |
| --- | --- |
| 静态参数/白名单/修饰键/虚拟屏 `META` 拒绝 | 认领前返回 `422 invalid_request` 或 `422 unsupported_key`，`outcome=not_executed`，`O` 保持 `ready` |
| 认领后前台变化或显示不可用 | 重验失败返回 `409 foreground_changed` / `503 display_unavailable`，`O` 已消费，零派发 |
| 派发前收到 STOP / 撤权 | 取消 `work.Ctx`，不派发 `input`，返回 `409 control_revoked` |
| `input` 未离开传输层（`DispatchNotDispatched`） | 返回 `503 device_unavailable`，`outcome=not_executed` |
| `input` 已发出但超时、非零退出或传输中断 | 按既有契约返回 `outcome=uncertain`，**绝不重试** |
| 派发确认成功但后观察失败 | 保留 `outcome=executed`，不改判为未执行 |

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/protocol/requests.go` | 扩充 `Keys` 至 59 键；新增 `KeyModifiers` 常量与校验/规范排序辅助函数（`CanonicalizeKeyModifiers`、`HasKeyModifier`、`IsAlphanumericKey`）；`Operation` 新增 `Modifiers []string` 与 `HasModifiers bool`（`rawOperation` 新增 `Modifiers jsontext.Value`）；`parseOperation` 与 `ValidateEffectiveDefaults` 统一完成分支互斥、非 `nil` 空切片/重复拒绝、`Keys[Key]` 与 `Modifiers` 枚举校验及 `HOME`/`APP_SWITCH` 禁组合规则 |
| `internal/protocol/encode.go` | `encodeOperation` 对齐全分支互斥（非 `key` 分支拒绝 `Key != ""` 及 `Modifiers`/`HasModifiers`，`key` 分支拒绝非 `key` 成员），校验 `Keys[op.Key]` 并按固定顺序写出可选 `modifiers` 数组 |
| `internal/engine/engine.go` | `Device.Key` 签名更新为 `Key(ctx context.Context, displayID int, key string, modifiers []string) (device.DispatchReceipt, error)` |
| `internal/engine/act.go` | `Engine.Act` 入口在 `ValidateEffectiveDefaults` 后对 `operation.Modifiers` 副本做规范排序；`staticActContentCheck` 扩充 `screen.ID != 0` 拒绝 `META` 修饰键；`dispatchAct` 传入规范化后的 `Modifiers` |
| `internal/engine/text_submit.go` | `dispatchSubmitKey`（`668` 行）适配新签名，传入 `nil` 修饰键发送单键 `"ENTER"` |
| `internal/engine/settle.go` | 更新 `settleActionForOperation` 的 `case "key"` 分档逻辑（覆盖新增编辑/光标/剪贴板/字符键与纯 `SHIFT` 编辑组合） |
| `internal/engine/control_activity.go` | 新增 `controlKeySummary(key string, modifiers []string) string`，实现纯字符/数字（含纯 `SHIFT` + 字母/数字）脱敏为 `"CHAR"`/`"DIGIT"`、组合键规范拼接为 `"CTRL+C"` 等 |
| `internal/android/foreground.go` | 更新 `Device.Key` 与 `inputArgv`：严格以 `protocol.Keys[key]`（拒绝裸 `KEYCODE_` 前缀及修饰键 token）补齐单次 `KEYCODE_` 前缀；无修饰拼 `input -d <id> keyevent KEYCODE_<KEY>`，有修饰在拒绝非法/重复修饰键后按固定顺序排序并拼 `input -d <id> keycombination KEYCODE_<MOD>_LEFT ... KEYCODE_<KEY>`（传输前全部完成，零误派发） |
| `internal/mcp/schema.go` | 更新 `act` 工具说明（兼顾 `TestDiscoveryByteBudget` 与 `schema_test.go:360` 关键短语断言）与 `operation.key` 59 键枚举；新增 `operation.modifiers` schema（`type: array`、`items.enum: ["CTRL","ALT","SHIFT","META"]`、`minItems: 1`、`maxItems: 4`、`uniqueItems: true`，**不设 `default`**） |
| `scripts/mcp-probe/checks.go`、`scripts/mcp-probe/catalog.go` | 补充校验 `act` schema 中 `modifiers` 无 `default`、类型与枚举正确及 `key` 59 键枚举覆盖；保持 `actCheck` 与 `checkActScrollSchema` 回归 |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java` | `parseInput` 收紧 `keyevent` 为 `KEYCODE_` 前缀，并新增受控 `keycombination` 解析（1–4 个严格有序无重复 `KEYCODE_{CTRL,ALT,SHIFT,META}_LEFT` + 1 个非修饰 `KEYCODE_*` 主键） |
| `android-control/app/src/main/java/com/mobileuse/vnext/ControlCopy.java` | 扩充 `keyAction` 映射新增 14 个功能键、`CHAR`/`DIGIT` 脱敏文案，以及 `<MOD>+...+<KEY>` 组合键格式化 |
| `release/versions.json` 及生成脚本 | 递增 `release_version` (`0.59.0 → 0.60.0`)、`contract_version` (`46 → 47`)、`android_version_code` (`61 → 62`)，运行 `scripts/generate-version.ps1` 同步 Go/Java/XML 常量 |
| 单元测试与基线文件 | 补充/更新 `internal/protocol/*_test.go`、`internal/engine/*_test.go`（含 3 处 `Device.Key` 替身：`engine_test.go:261`、`action_contract_test.go:380,395`、`text_write_evidence_test.go:116,135`）、`internal/android/*_test.go`、`internal/mcp/*_test.go`（含 `schema_slimming_test.go:36` 结构指纹基线与 `schema_test.go:360,476-517`）、`scripts/mcp-probe/*_test.go`、`android-control/.../ShizukuRulesTest.java`、`android-control/tests/.../ControlCopyTest.java` |
| `docs/` | 同步更新 `docs/interface.md`、`docs/architecture.md`、`docs/control-protocol.md`、`docs/client.md`、`docs/mcp.md`、`docs/integration.md`、`docs/quickstart.md`、`docs/release.md`、`docs/runbook.md`、`docs/benchmark.md`（版本号、契约号与 `act.key` 规范） |

### 6.2 配置与取值

- 不新增运行期配置项；按键白名单（59 键）与修饰键白名单（4 键）均为编译期封闭集合，与 `contract_version=47` 绑定，调用方不可动态覆写。
- 收敛档位复用既有 `Act` 与 `ActKeyEdit` 默认预算，不改任何毫秒常数。

### 6.3 日志与可观测性

- **`internal/eventlog/log.go` 不新增任何字段**，键名与修饰键均不进入 `eventlog`，天然满足硬约束 #10（日志白名单不记录可能承载输入字符的内容）。
- `android.input.done` / `android.input.failed` 继续仅记录 `kind="key"`、`display_id`、`code`、`ms`。
- 控制同步 `ControlWork.Key` 不进入恢复账本；在控制 App 界面与「运行详情 · 复制摘要」（`UiSnapshotCodec.runtimeSummary`）中仅经 `ControlCopy.keyAction` 输出脱敏后的受控中文标签（`CHAR`/`DIGIT` 屏蔽明文字母/数字，未知串回落 `按键`）。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| #1 唯一权威 | 不变；所有准入、虚拟屏 `META` 门禁、派发归属仍在 `internal/engine` |
| #2 STOP 不等待 | 不变；`keycombination` 为单次受控 `/system/bin/input` 调用，受 `work.Ctx` 取消控制，不增加多步等待 |
| #3 单向消费 | 不变；所有参数/白名单/虚拟屏 `META` 拒绝均在认领前完成，不消耗 `O` |
| #5 状态锁短小 | 不变；静态检查纯内存完成，`input` 调用与重验均在锁外 |
| #6 严格接入 | 增强；`modifiers` 严格拒绝 `null`/空数组/重复/未知值/跨分支携带 |
| #8 事实分层 | 不变；单次 `input` 原语失败按 `not_executed`/`uncertain` 诚实表达，不重试 |
| #10 日志白名单 & 隐私 | 保持；`eventlog` 不记键名，控制 App 对单按及纯 `SHIFT` 字母/数字脱敏为 `CHAR`/`DIGIT` |
| #13 单一版本源 | 遵循；只手改 `release/versions.json` 并由脚本生成常量与清单一并核验 |
| #15 文档审计门禁 | 遵循；实现提交前由独立只读 subagent 审计所有修改过的 `docs/` |

### 6.5 契约与文档影响

- **契约变化**：是（`contract_version` `46 → 47`，`release_version` `0.59.0 → 0.60.0`，`android_version_code` `61 → 62`）。
- **需同步修订的正式文档**：
  - `docs/interface.md`：更新契约号 `47`、发行号 `0.60.0`，以及 §6 `operation` 表中 `key` 分支的 59 键白名单、可选 `modifiers` 规则与主屏门禁（`HOME`/`APP_SWITCH`/`META`）；
  - `docs/architecture.md`：更新 §4 `Act` / `ActKeyEdit` 收敛分档表与版本号说明；
  - `docs/control-protocol.md`：更新契约号 `47`、发行号 `0.60.0` 及 §5 `act(key)` 文案与字符/数字键脱敏规则；
  - `docs/client.md`：同步共同契约号 `47` 及 §3 `Act` 分支中 `key`/`modifiers` 编码与校验规则；
  - `docs/mcp.md`、`docs/integration.md`、`docs/quickstart.md`、`docs/release.md`、`docs/runbook.md`、`docs/benchmark.md`：同步版本号 `0.60.0` / 契约号 `47`（及 `mcp.md` 中如有 `act.key` 描述处）。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

- 补齐应用内光标移动、选区、向前删除、行首行尾跳转、翻页、菜单、搜索、空格与剪贴板单键操作。
- 支持 `CTRL`/`ALT`/`SHIFT` 单/多修饰键组合（主屏另支持 `META`），覆盖 `CTRL+A/C/V/X/Z/F`、`SHIFT+ENTER`、`SHIFT+TAB`、`SHIFT+DPAD_*`、`CTRL+SHIFT+DPAD_*`、终端 `CTRL+C/D/L` 等高频场景。
- `KEYCODE_` 规范前缀与 `ShizukuServiceRules` 严格白名单彻底消除数字键误触发系统键的风险。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 部分 ROM/应用下 `CTRL+V` 或 `KEYCODE_PASTE` 读不到剪贴板内容 | Android / 厂商 ROM 的剪贴板隐私与焦点权限策略决定，本原语仅保证 `KeyEvent` 与 `metaState` 准确注入 |
| 某些自定义控件/游戏/WebView 忽略硬件键盘事件或特定组合键 | 应用自身未监听对应 `KeyEvent` 或只响应软键盘 IME `InputConnection`，键盘注入无法强行改变应用逻辑 |
| 窗口失焦时 `InputDispatcher` 可能向旧窗口补发一次 `keycombination` 的取消态 `ACTION_UP` | AOSP `InputShellCommand.runKeyCombination` 按 FIFO 顺序释放键的底层行为，本方案直接复用 `/system/bin/input` 而非自研隐藏 API 注入 |
| 无法替代 `act.text` 输入中文/Emoji 或整段文本 | `act.key` 仅覆盖受控键码（含 `A`–`Z`/`0`–`9`），不包含中文输入法或任意 Unicode 文本 |
| 无法控制音量、媒体播放、通知栏、电源或执行长按/连按按键 | 显式划出本次范围，不在白名单中 |

### 7.3 成本

- **单次调用耗时**：零额外设备往返（单键与组合键均为单条 `input` 调用，实机 ~100ms，与既有 `act.key` 持平）。
- **MCP Schema 体积**：`operation.key` 枚举增至 59 项 + `operation.modifiers` 定义，整体增加约 ~550 字节（~130 tokens），在可接受范围内。
- **发布成本**：因修改公开契约与 `ShizukuServiceRules.java`，需按默认发布流程重签单 APK 与主机 `mcp-probe.exe`。

---

## 8. 验证计划

### 8.1 单元测试

| 模块 | 用例 | 期望 |
| --- | --- | --- |
| `internal/protocol` | 解码/编码全部 59 键、单/多 `modifiers` 乱序输入归一化（`["SHIFT","CTRL"] → ["CTRL","SHIFT"]`） | 通过且线形规范一致 |
| `internal/protocol` | 拒绝：`modifiers` 为 `null`/`[]`（含 Go 非 `nil` 空切片）/超 4 项/非字符串/重复/未知值/出现在 `tap`/`text`/`scroll`/`swipe`；`HOME`/`APP_SWITCH` 带 `modifiers`；未知 `key` 或带 `KEYCODE_` 前缀的 `key` | 严格返回 `422 invalid_request` 或 `422 unsupported_key` |
| `internal/engine` | 虚拟屏（`display_id != 0`）拒绝 `META` 组合键与 `HOME`/`APP_SWITCH`；主屏（`display_id == 0`）放行 `META` 组合键；静态拒绝不消耗 `O` | 精确命中 `422 unsupported_key`，`O` 仍 `ready` |
| `internal/engine` | 收敛档位矩阵：新增编辑/光标/剪贴板/字符单键 + 纯 `SHIFT` 编辑/`ENTER` 组合走 `ActKeyEdit`；`DPAD_CENTER`/`MENU`/`SEARCH` + `CTRL`/`ALT`/`META` 组合走 `Act` | 与 §4.4 完全一致 |
| `internal/engine` | 控制摘要脱敏：单按 `A`/`0` 与 `SHIFT+A`/`SHIFT+0` 产出 `CHAR`/`DIGIT`；`CTRL+A` 产出 `CTRL+A`；`SHIFT+ENTER` 产出 `SHIFT+ENTER`；`DPAD_LEFT` 产出 `DPAD_LEFT` | 绝不泄露单字符明文 |
| `internal/android` | `inputArgv` 与 `Device.Key`：数字 `"0"`/`"3"` 输出 `keyevent KEYCODE_0`/`KEYCODE_3`；组合键输出 `keycombination KEYCODE_CTRL_LEFT KEYCODE_SHIFT_LEFT KEYCODE_A`；非法键或重复/未知修饰键在传输前拒绝（`DispatchNotDispatched` 且零执行） | **反向对照**：若去掉 `KEYCODE_` 前缀或重复拒绝校验，用例必红 |
| `internal/mcp` & `scripts/mcp-probe` | 工具目录 schema 校验 59 键枚举、`modifiers` 结构且无 `default`；`act` MCP 参数透传 `modifiers` | 全部通过 |
| `android-control` JVM 测试 | `ShizukuRulesTest`：放行合法 `keyevent KEYCODE_*` 与 1–4 修饰 `keycombination`；拒绝裸数字 `keyevent 3`、乱序/重复修饰键、超 4 修饰、带 `-t` 参数、修饰键作主键、超长/注入字符。`ControlCopyTest`：覆盖全部新增单键、`CHAR`/`DIGIT` 脱敏及多修饰组合中文文案 | **反向对照**：去掉 `ShizukuServiceRules` 严格校验或 `ControlCopy` 脱敏映射则测试必红 |

全量回归由主代理在代码与文档收敛后集中执行 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1` 及 `go test ./scripts/mcp-probe/...`。

### 8.2 实机/系统级（含发布交付默认范围）

按 `AGENTS.md` 第 19 条默认范围执行三项交付：

1. **构建与清单核验**：
   - 更新 `release/versions.json`（`0.60.0` / `contract_version=47` / `android_version_code=62`）并生成版本常量；
   - 运行 `scripts/build-release.ps1` 与 `scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`；
   - 同一源码提交运行 `scripts/build-host-tools.ps1` 与 `scripts/build-host-tools.ps1 -VerifyOnly`，替换 Windows 主机 `build/mcp-probe.exe`。
2. **手机单 APK 同签名覆盖安装**：
   - 结束旧活动会话后执行 `adb install -r build/release/control.apk`（保留 App 私有数据与密钥），核验 `/health` 返回 `release_version=0.60.0`、`contract_version="47"`。
3. **最小实机闭环 + 独立探针验收**：
   - **独立探针**：经 `adb forward tcp:18881 tcp:18880` 与 `adb forward tcp:18883 tcp:18882`，用新 `build/mcp-probe.exe -transport http-remote` 核验两份清单指纹、线上工具目录（含新 `act.key` schema）并跑通完整会话闭环（`RESULT PASS`）；
   - **变更行为最小实机闭环**（虚拟屏模式，使用受控输入页面/应用）：实测通过新服务执行新增单键（如 `0`/`3`/`A`/`DPAD_LEFT`/`FORWARD_DEL`/`MOVE_HOME`/`SPACE`/`COPY`）、组合键（`CTRL+A`、`SHIFT+ENTER`、`SHIFT+DPAD_LEFT`、`CTRL+SHIFT+DPAD_LEFT`）及虚拟屏拒绝 `META` 组合键（返回 `422 unsupported_key` 且不消耗 `O`），确认 `outcome=executed`、新 `O` 正常发布且界面结果符合预期。
   - **责任边界**：外部依赖方 Agent 宿主的配置更新与重连由用户自行处理，验证记录明确区分磁盘替换、独立进程验收与依赖方切换。

### 8.3 记录

实现完成后将验证结果写入 `maintenance/verification/act-key-expansion-and-modifiers.md`，注明实现提交 hash、设备与环境、实际执行命令、单测与实机真实输出、磁盘替换/独立探针/依赖方切换分层记录。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 按键白名单范围 | 59 键：既有 9 键 + 14 个导航/光标/编辑/剪贴板键 + `A`–`Z` + `0`–`9`（不含标点、`F1`–`F12`、设备控制键） |
| 字母/数字键单按限制 | 不限制，允许单按也允许配合 `modifiers` |
| 组合键契约形态 | `operation.key` + 可选 `operation.modifiers` 数组；固定归一化顺序 `CTRL → ALT → SHIFT → META` |
| `META` 与系统键门禁 | `META` 纳入修饰键枚举但仅限主屏（`display_id==0`）；`HOME`/`APP_SWITCH` 维持仅主屏且禁止携带 `modifiers` |
| 长按 / 连按（repeat） | 暂不纳入本次变更 |
| 底层执行机制 | 继续走 `/system/bin/input -d <id> keyevent/keycombination KEYCODE_*`，不改 `u2.jar` |
| 收敛档位划分 | 编辑/光标/方向/剪贴板/字符单键 + 纯 `SHIFT` 编辑/`ENTER` 组合走 `ActKeyEdit`；其余单键及 `CTRL`/`ALT`/`META` 组合走 `Act` |
| 控制 App 展示与脱敏 | 单按及纯 `SHIFT` + 字母/数字脱敏为 `CHAR`/`DIGIT`（`按字符键`/`按数字键`）；功能键与快捷键组合直接显示可读中文标签 |

### 9.2 未决

无。所有设计范围、契约形态、门禁、档位与脱敏规则均已在提案前讨论中与用户取得明确共识，且底层 Android 16 实机行为已完成探针取证。

---

## 10. 实施顺序

1. **版本与协议层**：更新 `internal/protocol/requests.go`、`encode.go` 及对应单测，验证 59 键与 `modifiers` 严格接入/归一化。（可与步骤 3 Java 侧并行）
2. **引擎与 Android 适配层**：更新 `internal/engine/engine.go`、`act.go`、`settle.go`、`control_activity.go`、`text_submit.go` 与 `internal/android/foreground.go`，补齐单元与反向对照测试。
3. **Android 控制 App**：更新 `ShizukuServiceRules.java`、`ControlCopy.java` 及 `ShizukuRulesTest.java`、`ControlCopyTest.java`，运行 `android-control/test.ps1`。（可与步骤 1–2 并行）
4. **MCP Schema 与探针**：更新 `internal/mcp/schema.go`、`scripts/mcp-probe/checks.go` 及单测。
5. **版本源与正式文档**：更新 `release/versions.json` 并运行 `scripts/generate-version.ps1`；同步修订 `docs/` 受影响文档。
6. **全量回归与独立文档审计**：主代理集中执行 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1` 与 `go test ./scripts/mcp-probe/...`；提交独立只读文档审计 subagent 审核全部变更的 `docs/` 直至 clean。
7. **实现提交 → 发布构建与实机闭环验收**：按 §8.2 完成单 APK 构建/核验/覆盖安装、主机 `mcp-probe.exe` 构建/核验/替换、最小实机闭环与独立探针验收。
8. **归档提案与验证记录**：按 `maintenance/process.md` §7.1 写验证记录、补 §11 并将本提案移入 `maintenance/proposals/implemented/` 且重写相对链接后提交归档。

---

## 11. 实现结果（归档时补写）

实现提交：`96a4dcbbed8f05b9563b383d7776edad02d844a1`。
实现与验证记录：[act-key-expansion-and-modifiers.md](../../verification/act-key-expansion-and-modifiers.md)

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 59 键封闭白名单 | `internal/protocol/requests.go` 的 `Keys`；`internal/mcp/schema.go` 的 `operation.key` 枚举；`scripts/mcp-probe/catalog.go` 的 `checkActKeySchema` |
| `modifiers` 准入、归一化与编码 | `internal/protocol/requests.go` 的 `KeyModifierOrder`/`CanonicalizeKeyModifiers`/`validateKeyModifiers`/`parseKeyModifiers`/`Operation.Modifiers`/`ValidateEffectiveDefaults`；`internal/protocol/encode.go` 的 `encodeOperation`/`rejectKeyMembers` |
| 虚拟屏 `HOME`/`APP_SWITCH`/`META` 门禁 | `internal/engine/act.go` 的 `staticActContentCheck`；认领顺序保持静态拒绝不消费 `O` |
| `Device.Key` 签名与派发 | `internal/engine/engine.go` 接口；`internal/engine/act.go` 的 `dispatchAct`；`internal/engine/text_submit.go` 的无修饰 `ENTER` |
| Android `KEYCODE_`/`keycombination` 适配 | `internal/android/foreground.go` 的 `Device.Key`/`validateKeyDispatch`/`inputArgv` |
| Shizuku 受控输入规则 | `android-control/.../shizuku/ShizukuServiceRules.java` 的 `parseInput`/`keyModifierRank` |
| `Act`/`ActKeyEdit` 收敛分档 | `internal/engine/settle.go` 的 `settleActionForOperation`/`settleKeyIsEdit`/`keyIsEditKey` |
| 控制摘要脱敏与展示 | `internal/engine/control_activity.go` 的 `controlKeySummary`；`android-control/.../ControlCopy.java` 的 `keyAction`/`keyCombinationAction`/`keyLabel` |
| MCP 描述、探针校验 | `internal/mcp/schema.go`；`scripts/mcp-probe/checks.go` 的 `act_key_schema` 通过项；`scripts/mcp-probe/catalog.go` |
| 版本源与生成常量 | `release/versions.json`（`0.60.0`/`47`/`62`）；`scripts/generate-version.ps1` 生成 Go/Java/XML/Manifest |
| 测试与正式文档 | `internal/protocol/act_key_test.go`、`internal/engine/act_key_test.go`、`internal/android/key_input_test.go`、MCP/探针/Java 测试；`docs/` 与 README |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| HTTP 解码拒绝的 `outcome` | 提案 §5.2 将参数/白名单/修饰键拒绝统一写作 `outcome=not_executed`。实际沿既有接入层契约：解码失败返回 `422` 与 `error` 封包、不带 `outcome`；仅引擎认领前的静态拒绝（虚拟屏 `HOME`/`APP_SWITCH`/`META` 等）返回 `outcome=not_executed` 并保持 `O` ready。为避免改动全局 HTTP 错误契约，本次不改变既有解码拒绝形状，已在验证记录与提交信息中注明。 |
| 未执行项 | 无。提案范围内的按键、修饰键、门禁、分档、脱敏、MCP/探针、版本与文档均已落地。 |

---

## 附：本提案不改变的事项

- `act` 的 `tap`、`long_press`、`text`、`swipe`、`scroll` 五个分支的请求字段、目标规划、重验、自动恢复与提交逻辑不变；
- `act(text)` 内部触发的 `ENTER` 提交路径仍调用单键 `"ENTER"`（无修饰键），不改其语义；
- `O/P` 单向消费规则、唯一工作位置、`409 device_busy` 与 5 秒逻辑交接边界不变；
- `internal/eventlog` 字段白名单不变，不记录键名或修饰键；
- `third_party/uiautomator/u2.jar` 与 `third_party/android-applist` 固定制品不变；
- 独立 `POST /v1/control/stop` 路径与无契约版本校验语义不变；
- `ControlWork` 线字段集合不变（复用既有 `key` 字段，不新增控制同步字段）；
- 音量、媒体、亮度、通知栏、电源、通话等设备级按键及长按/连按均不在本次范围内。
