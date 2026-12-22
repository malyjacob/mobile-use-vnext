# `0.84.0` 跨应用 `act.text` 实机复检记录

**范围声明：本记录仅记载在已部署 `0.84.0`（`contract_version=60`）OnePlus 实机上，经 `mobile-use-oneplus` MCP 对前次跨应用取证案例 `E01`–`E13`（含 `E07` 专项复测清空）所做的实机复检结果、二次新会话准入核验及版本文档检查。未重新运行构建/安装/全量测试，未操作第三方 App 的提交/发送/支付动作，不包含原始节点树、截图、日志正文或个人信息。**

## 对应提交、版本与关联材料

- 仓库 `HEAD`：`24ead08`（提案归档提交；实现与发布清单提交见前次记录 [act-text-two-tier-redesign.md](act-text-two-tier-redesign.md) 中的 `a31efac0b5935dada848039e04075cceed1013a8`）
- 单一版本源：`release_version=0.84.0`、`contract_version=60`、`android_version_code=89`
- 服务端健康检查（`GET http://127.0.0.1:18881/health`）：`{"status":"ok","contract_version":"60","release_version":"0.84.0"}`
- 关联提案：[act-text-two-tier-redesign.md](../proposals/implemented/act-text-two-tier-redesign.md)
- 本地不入库复检详报：`.state/mobileuse-act-text-retest-202612221638/mobile_test_report.md`（对照基线 `.state/mobileuse-act-text-test-202612211446/mobile_test_report.md`）

## 环境与设备

- 手机：OnePlus `PKR110`，Android 16 / API 36，序列号 `3B1F4SE75CY4B0NW`
- 转发：`tcp:18881 -> tcp:18880`、`tcp:18883 -> tcp:18882`
- 模式与分辨率：`mode=virtual`、`1264x2780`（复检会话 `P4719_1` 使用 `display=1054`；二次准入会话 `P4719_63` 使用 `display=1056`）
- 调用入口：已连接的 `mobile-use-oneplus` MCP 工具（不经 `shell` 绕过业务入口）
- 认证密钥：由宿主 MCP 服务连接配置管理，本次未读取、未回显、未写入仓库

## 实际执行与核心结果

1. **跨应用复检会话 `P4719_1`（`2026-12-22T16:38:14+08:00` ～ `16:43:28+08:00`）**
   - 调用规模：66 次 MCP 调用（`op` 62 + `status` 3 + `diagnose` 1），其中 `act.text` 25 次，覆盖全部 11 个原案例 App。
   - `diagnose({})` 错误统计：`{"target_changed":3,"text_target_uncertain":4,"unsupported_node_action":1}`；**`text_result_uncertain` 为 `0`**（前次为 `9`）。
   - 全部 `error.details.dispatch` 仅含 `focus`/`write`/`submit` 三键，未出现旧版 `move`/`restore` 或 `selection_restore`。

| 案例类别 | 案例 | 实机复检结果（`0.84.0`） | 判定 |
| --- | --- | --- | --- |
| A 类：清空回读 hint | `E01` 设置、`E05` 哔哩哔哩、`E06` 小红书、`E09` DeepSeek、`E12` 百度贴吧、`E07` 翻译内页清空 | 6/6 直接返回 `result v4 ok`、无 warning、附后观察（其中 4 例 `tree_change=matched_base`；`E09` 空态节点更换 `n587→n594` 仍正常通过） | 已验证修复 |
| C 类：清空 `null` / 自动失焦 | `E11` Markor、`E13` 豆包 | 2/2 直接返回 `result v4 ok`、无 warning、附后观察；`E11` 写入 delta 期再次复现 `resource=null`，清空仍正常通过 | 已验证修复 |
| B 类：富文本归一化/残余换行 | `E02`、`E03` ColorOS 便签 | 2/2 由 `409 text_result_uncertain` 改为 `result v4 ok` + 后观察 + `warning code=text_readback_mismatch`（`E02`: `whitespace_normalized 38→38`；`E03`: `cleared_non_empty 0→1`） | 已验证按新契约修复 |
| D 类：WebView 聚焦未确认 | `E04` Chrome | 返回 `err text_target_uncertain`（`stage=focus`、`reason=focus_unconfirmed`），首响直接交付新 `ready O5780_41` 并省略 `recovery`；`status(P4719_42)` 返回 `phase=focus_unconfirmed`、无观察、`recovery=observe(P4719_1, retired)` | 已验证按新契约修复 |
| D 类：混合页双焦点 | `E10` 知乎发帖标题栏 | 原生标题栏写入与清空均直接返回 `result v4 ok`（`6/50`）；本次点击后 WebView 正文已自动失焦，未触发 `text_focus_conflict` 告警（双焦点告警路径由 `com.mobileuse.probe` 场景 5/6 覆盖） | 已验证写入恢复 |
| E 类：假框 / 非可编辑目标 | `E07` 翻译（ref + coords）、`E08` Termux | `E07` ref 与 `E08` 均保持静态拒发 `target_not_editable`（原 `O` 保持 `effective`）；`E07` 坐标点击返回 `focus_unconfirmed` 并直接交付含真实 `EditText` 的新 `ready O5780_55`（省略 `recovery`），零额外 `observe` 接续写入与清空均 `ok` | 已验证预期与换页交付 |

2. **收尾与新会话准入验证**
   - 复检会话 `end(O5780_58)`（`P4719_62`）返回 `cleanup pending`；随后两次 `status(P4719_62)` 与 `status({})` 均显示 `can_start=true`、`cleanup unconfirmed exec=confirmed tasks=unconfirmed recents=unconfirmed display=confirmed`、`cleanup.error recents_cleanup_unconfirmed`。
   - 为核验是否影响后续使用，发起新会话 `start({})`（`P4719_63`）：成功创建 `display=1056` 并交付 `O5780_59`；随后 `end(O5780_59)`（`P4719_64`）并复查 `status(P4719_64)` 返回 `cleanup complete exec=confirmed tasks=confirmed recents=confirmed display=confirmed`。

## 文档与版本一致性检查

- 执行 `./scripts/generate-version.ps1 -Check`：`version source consistent: release=0.84.0 contract=60 android_version_code=89`。
- 检索 `docs/*.md`、`skills/mobile-use/SKILL.md` 与根目录 `README*.md` 中的版本与契约号引用：
  - `docs/*.md` 内已全部与 `release/versions.json` 对齐（`0.84.0` / 契约 `60` / `android_version_code=89`）。
  - 发现根目录两份 README 存在过时契约号：
    - `README.md:98`：`X-Mobile-Use-Contract: 57`（已同步修正为 `60`）
    - `README.zh-CN.md:98`：`X-Mobile-Use-Contract: 57`（已同步修正为 `60`）

## 边界与未覆盖项

- 本次未在第三方 App 上执行破坏性提交（发帖、评论、发送消息）；`auto_submit=true` 遇读回不符/焦点冲突时的 `partial` 分支以及强制双焦点 `text_focus_conflict` 告警仅以 [act-text-two-tier-redesign.md](act-text-two-tier-redesign.md) 中的 `com.mobileuse.probe` 11 组实机矩阵为准。
- 宿主机当前连接的 `mobile-use-oneplus` MCP 工具定义描述缓存（`act.json`）仍含旧版 `selection_restore` 措辞，重连/刷新 MCP 客户端由用户处理。
- 多 App 切换会话结束时的 `recents_cleanup_unconfirmed` 现象仍偶现（不阻塞新会话准入），属于独立于 `act.text` 的收尾问题，不在本次修复范围内。
