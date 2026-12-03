# 验证记录：控制端用户向操作摘要与首卡/悬浮栏展示（0.51.0 / 契约 40）

**涉及实机**：是。实现提交
`ec88973852498a7bef44a1c1132119bdab4da1e5`（`ec88973`，主实现）、
`e8bd35e63bf26dc697402e1efdd88dcd658b39c9`（`e8bd35e`，shell runner 行尾修复）、
`921b9ab98e6f27a6a6737e806efdf0de083b17f5`（`921b9ab`，首卡去噪与参数摘要）。提案
[control-user-operation-display.md](../proposals/implemented/control-user-operation-display.md)。
发行 `0.51.0`、共同契约 `40`、Android `versionCode=53`，版本源见
[release/versions.json](../../release/versions.json)。
设备：Redmi `24117RK2CC`（`zorn`，ADB 序列号 `17efb04a`），Android 16 / API 36，Magisk
`su` 可用（UID 0）。安装前控制 App 为 `0.50.0 / 52`，最终安装后为 `0.51.0 / 53`。

## 1. 结论分层

| 层次 | 结论 |
| --- | --- |
| 已实现 | `control.work` 受控动作/目标/角色/方向/幅度/键位/长度/提交与等待字段；`control.last_work`（status/detail/exit_code/finished_at）；安全短标签提取与隐私短路；应用名内存缓存解析；act/shell 相态补全；四类终结/冻结路径的会话 `last_work` 写入与守卫；`controlComparable` 值语义；控制 App 纯 Java `ControlCopy`/`ControlWireRules`；首卡紧凑焦点、260dp 悬浮面板动作/上一步副文案、失鲜清空与运行详情参数行；运行摘要排除 target/submit_target/等待查询词；shell runner 行尾归一化 |
| 已核验 | `scripts/test-nonengine.ps1` 17 包全过；`scripts/test-engine.ps1` 6 组 809 项全过；`android-control/test.ps1` 18 JVM + 75 Vitest 全过；`scripts/generate-version.ps1 -Check`；独立只读文档审计两轮发现项修正后 `CLEAN` |
| 已构建与磁盘替换 | 干净提交 `921b9ab` 构建：`build/release/control.apk` `22,891,749 B`、SHA-256 `dbe304764b9ab875f12f86dbbf3a790a97929ae0739ba44ffe92e4536389b79d`；`build/mcp-probe.exe` `9,989,120 B`、SHA-256 `8697b6e2bd3843dff94b4b5f5caceaddec56c19cb3012b9519d2a2985b1836ff`；双清单 `-VerifyOnly` 均 `PASS` |
| 已安装（真机） | `adb install -r build/release/control.apk` 返回 `Success`；`versionCode=53`、`versionName=0.51.0`；`/health` 返回 `0.51.0`、契约 `40`；`config.json`/`mcp-config.json`/`connection.json` 修改时间仍为安装前的 `2026-12-03`，同一接入密钥继续有效，未卸载、未清库 |
| 已实测（独立进程与实机 UI） | Windows `build/mcp-probe.exe -transport http-remote` 经 `adb forward`（`18881->18880`、`18883->18882`）连接手机 HTTP MCP，最终 `RESULT PASS`（含 `shell_projection`）；实机首卡待命无握手回执/`来源 P`/已结束会话噪音；`act(text)` 缺口显示“输入 7 字 · 不提交”；`shell` 缺口显示“13 字符 · 正常结束”；长等待面板标题按 24 rune 目标省略、副文案“最多等待 20 秒”；悬浮球保持两字短态；运行详情保留 `P...`/相态/参数并可复制摘要 |
| 未执行/边界 | 依赖 Agent 宿主的配置与重连由用户处理；长按、`app(claim/handoff/close/kill)` 的实机 UI 文案未逐一构造（由 JVM/Vitest 覆盖）；悬浮面板 24 字标题的实机抓取使用 `wait_for` 长查询，未另造长文案按钮；`act(text)` 目标在 Settings 搜索框中无公开标签，按契约回退为“输入文字”，字符数与提交方式仍显示 |

## 2. 本地全量与反向证据

1. **协议**：`internal/protocol/control_wire_test.go` 覆盖 `ControlWork`/`ControlLastWork`
   显式 `0`/`false`、字段顺序、`last_work:null` 与 `ControlView` 成员顺序。
2. **引擎**：`internal/engine/control_activity_test.go` 覆盖安全标签（Protected 短路、
   `RoleInput.Value` 空白规整去重、子节点回退、24/16 rune 截断）、坐标唯一/歧义目标、
   六种 act 动作、app(find) 缓存命中、失败 Start、`device_busy`、`SessionEnded` 迟到拒绝、
   shell 成功/等待、`control.revision` 同值指针不误增与变化必增、清理完成 `last_work=null`。
   新增用例均以“去掉实现即失败”的反向对照方式验证。
3. **引擎全量**：`scripts/test-engine.ps1` 列出 `809` 个顶层测试、6 个互斥分组，全部通过：
   `G1 ok 300.2s tests=196`、`G2 ok 174.6s tests=120`、`G3 ok 131.6s tests=99`、
   `G4 ok 105.5s tests=120`、`G5 ok 465.2s tests=202`、`G6 ok 107.5s tests=72`。
4. **非引擎全量**：`scripts/test-nonengine.ps1` 17 包全部 `ok`（`scripts/toolcatalog`
   无测试文件），包括 `internal/android` 的 shell runner 行尾回归
   `TestRunnerScriptIsCanonicalLF`。
5. **Android 控制 App**：`android-control/test.ps1` 的 18 项 JVM 测试全部通过，
   Vitest `2` 个文件 `75` 项通过；覆盖 `ControlCopy` 全部状态/角色/结果枚举、
   `ControlWireRules` 严格类型与身份比较、`OverlayLogic` 副文案优先级与去重、
   `UiSnapshotCodec` 失鲜清空与运行摘要排除 target/submit_target/等待查询词。
6. **版本**：`scripts/generate-version.ps1 -Check` 返回
   `release=0.51.0 contract=40 android_version_code=53`。
7. **文档审计**：独立只读 subagent 首轮 7 项必改 + 2 项可选发现，修正后复检再发现 3 项，
   再次修正后最终 `CLEAN`；审计者未修改任何文件。后续 `e8bd35e`/`921b9ab` 不改 `docs/`。

## 3. 构建、清单与覆盖安装

- `pwsh -NoProfile -File scripts/build-release.ps1`：从干净提交 `921b9ab` 构建，
  `PASS manifest=... release=0.51.0 contract=40 vc=53 source_commit=921b9ab...`
  `tool_catalog=13/a3ee45141cc06b702f0b0cc3e2d16bd8c34da024f1d17e20c09e554a9d33fcf5`。
- `pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`：`PASS`。
- `pwsh -NoProfile -File scripts/build-host-tools.ps1` 与 `-VerifyOnly`：`RESULT PASS` / `PASS`，
  `source_dirty=False`、`go1.27.1`、`jsonv2`；磁盘 `build/mcp-probe.exe` 已替换为本次构建。
- `adb install -r build/release/control.apk` 返回 `Success`；`dumpsys package` 为
  `versionCode=53`、`versionName=0.51.0`；App 私有配置时间戳保持安装前
  `2026-12-03`，未执行卸载或清库。
- **首次实机探针发现的缺陷**：`0.50.0` 升级后受管 shell 返回
  `shell_result_unconfirmed`。定位为 Windows 检出把
  `internal/android/shellrunner.sh` 写成 CRLF，`//go:embed` 原样嵌入后设备 `/system/bin/sh`
  报语法错误，runner 未写 `version`/`start`。先红用例
  `TestRunnerScriptIsCanonicalLF` 失败，`e8bd35e` 以 `normalizeRunnerScript` 去除 CR 后转绿；
  重建、重装后同一探针 `shell_projection` 通过。该修复仅影响设备脚本安装字节。

## 4. 独立探针与实机 UI 闭环

经 `adb forward` 转发两个端口，使用本次构建的 `build/mcp-probe.exe -transport http-remote`
（配置位于仓库外临时目录，验证后删除）最终 `RESULT PASS`，关键行：
`status can_start=true`、`start ... tree=full`、`app_find`/`app_list`/`observe`/`snap`/
`wait_for`、`shell_projection mode=both termination=exited exit_code=0 output=present`、
`timeline_projection`、`inspect`、`act key=BACK`、`end` 与 `cancel` 全部通过。

实机控制 App（虚拟屏，物理屏保持控制 App/桌面）按最小闭环核对：

| 场景 | 实机结果 |
| --- | --- |
| 待命首卡 | 主标题 `虚拟屏 · 待命`，无副文案、无 `控制同步已确认`、无 `来源 P`/已结束会话 `agent` 时间戳，首卡干净 |
| `act(text)` 缺口 | 首卡 `Agent 运行中 · 等待下一步`，紧凑焦点 `刚刚：输入文字 · 输入 7 字 · 不提交 · 已完成`；输入正文标记未出现在首卡/面板/运行详情 |
| `act(scroll)` | 焦点 `刚刚：向下翻页 · 页面已滚动`（服务 `effect=observed` 同源） |
| `act(key)` | 焦点 `刚刚：按返回键 · 已完成` |
| `shell` 缺口 | 首卡与面板显示 `执行受管命令 · 13 字符 · 正常结束`，无命令正文 |
| `wait_for` 长目标 | 260dp 面板单行标题 `正在等待「ABC…」出现`（24 rune 目标省略），副文案 `最多等待 20 秒`，右侧 3 个 30dp 按钮不溢出；完成后焦点 `等待「…」出现 · 等待超时` |
| 悬浮球 | 48dp 圆形两字短态 `虚/空闲` 与语义色环保持；面板展开/收起几何未变 |
| 运行详情 | 保留 `会话来源 P6380_4`、`Agent`、`版本/契约 40`、`操作 ID`、相态与最近操作；`复制摘要` 提示“已复制运行摘要”，摘要不复制 target/submit_target/等待查询词；新增的“最近操作参数”行由 `App.test`/`UiSnapshotCodecTest` 覆盖，未单独截屏 |
| 停止动作 | 用户手动点击「停止操作」后，服务会话 `ended`、`reason=user_stop`、`cleanup=complete`、`can_start=true`；停止待同步的首卡/面板瞬时文案由 `ControlCopyTest`/`App.test` 覆盖，未单独截屏 |

## 5. 未覆盖项与原因

- 依赖 Agent 宿主的配置、工具目录刷新与重连由用户处理，不在本记录验收范围。
- 长按、`app(claim/handoff/close/kill)` 与多窗口 `close` 的实机首卡/面板文案未逐项构造；
  这些分支由 `ControlCopyTest`/`App.test` 的闭合映射覆盖，服务投影由引擎单测覆盖。
- 面板 24 字长目标使用 `wait_for` 长查询抓取；未额外构造长文案按钮页面。
- 原始截图仅保存在被忽略的 `build/ui-verify/`，未入库；本记录不保存节点树、截图、坐标、
  输入/命令正文或凭据。

## 6. master 合并后的重建与再安装

`codex/control-operation-display` 已快进合入 `master`（`e7a0acf`，工作树干净、代码与
`921b9ab` 相同，差异仅为归档文档）。按用户要求从 `master` 重建并再次覆盖安装：

- `pwsh -NoProfile -File scripts/build-release.ps1`：
  `source_commit=e7a0acf6a880a399247a4cda7074cb0c93743a4b`、`release=0.51.0`、
  `contract=40`、`vc=53`；`control.apk` `22,891,749 B`、SHA-256
  `2d652e32854f89c89181c0973fe0dda8d4a3e2825748c4df7da9417171e42d41`。
- `verify-manifest`、`build-host-tools` 与 `-VerifyOnly` 均 `PASS`；本次主树构建的
  `mcp-probe.exe` `9,989,120 B`、SHA-256
  `b1f44425514095a5d62b814128bcd27009d22a3ebda705dc51a5e7a173449b5b`。
- `adb install -r build/release/control.apk` 返回 `Success`；`versionCode=53`、
  `versionName=0.51.0`；`/health` 返回 `0.51.0`/契约 `40`；三份私有配置修改时间仍为
  `2026-12-03`，未卸载/未清库。
- 主树 `build/mcp-probe.exe -transport http-remote` 再次 `RESULT PASS`，含
  `shell_projection termination=exited exit_code=0 output=present`。

本次重建与安装不改变任何源码或 `docs/`，仅记录最终安装制品的来源与哈希差异（Go/宿主
构建在不同路径下不保证逐字节可复现，清单以本主树构建为准）。
