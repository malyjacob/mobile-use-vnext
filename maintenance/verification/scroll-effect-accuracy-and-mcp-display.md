# 验证记录：受控 scroll 效果判据与 MCP 显式 effect（0.50.0 / 契约 39）

**涉及实机**：是。实现提交 `15ffa7c3bd7aaf5cc0ac2ec2794af81a229bfa6b`（`15ffa7c`），提案
[scroll-effect-accuracy-and-mcp-display.md](../proposals/implemented/scroll-effect-accuracy-and-mcp-display.md)。
发行 `0.50.0`、共同契约 `39`、Android `versionCode=52`，版本源见 [release/versions.json](../../release/versions.json)。
设备：Redmi `24117RK2CC`（`zorn`，ADB 序列号 `17efb04a`），Android 16 / API 36，Magisk
`su` 可用（UID 0）。安装前控制 App 为 `0.49.0 / 51`，安装后为 `0.50.0 / 52`。

## 1. 结论分层

| 层次 | 结论 |
| --- | --- |
| 已实现 | `internal/engine/scroll.go` 的两级容器匹配、四步隔离配对、`RawBounds` 超界位移、4px 与请求方向双参照、双向换血、静止重复件、单主导内容单元、`stable|unstable` 负证据与预算采样；`internal/engine/act.go` 在明确 `effect` 且后帧无视觉分类时抑制树触发的 `snap`；MCP `result v4` 显式 `effect=observed|not_observed`、文本省略 `unknown`、发现面文案；探针解析与一致性检查；正式文档与版本源 |
| 已核验 | `android-control/test.ps1` 16 项 JVM 与 67 项 Vitest；`scripts/test-nonengine.ps1` 非引擎包全部通过（17 个有测试包 + `scripts/toolcatalog` 无测试）；`scripts/test-engine.ps1` 6 组 789 项全部通过；`scripts/generate-version.ps1 -Check`；“独立只读文档审计”两轮发现项修正后 `CLEAN` |
| 已构建与磁盘替换 | 干净提交 `15ffa7c` 上以 `pwsh` 7.6.6 构建并替换：`build/release/control.apk` `22,891,749 B`、SHA-256 `f6823817afb23d1554ba420b0d7b4b3296d6291cbb9f8f5c31de6cbd8f620cbf`；`build/mcp-probe.exe` `9,989,120 B`、SHA-256 `8327d8d59b74a51d39372c1e09cb99e7e8a7919fbc0caeaad84d0b49051f6048`；双清单 `-VerifyOnly` 均 `PASS` |
| 已安装（真机） | `adb install -r build/release/control.apk` 返回 `Success`；`versionCode=52`、`versionName=0.50.0`；`/health` 返回 `0.50.0`、契约 `39`；App 私有配置 `mcp-config.json`/`config.json` 修改时间仍为安装前的 `2026-12-03`，同一接入密钥继续有效，证明未卸载、未清库 |
| 已实测（独立进程与实机闭环） | Windows `build/mcp-probe.exe -transport http-remote` 经 `adb forward`（`18881->18880`、`18883->18882`）分别以 `text` 与 `both` 模式连接手机 HTTP MCP，均 `RESULT PASS`；临时 MCP 驱动在 Settings 与知乎实机执行受控 `scroll`，得到 `effect=observed`、`effect=not_observed` 与文本省略 `unknown`，并观察到 `change=unchanged` 时 `hint` 被抑制 |
| 未执行/边界 | 封闭 WebView/纯图页的“树无变化 → 省略 `effect=` 且保留 `hint=snap`”未在测试机复现，由单元测试覆盖；依赖 Agent 宿主的配置与重连由用户处理；本记录与仓库不留存接入密钥 |

## 2. 本地全量与反向证据

1. **引擎定向**：新增/调整的核心用例包括
   `TestScrollEffectOversizedRawBoundsObserved`、`TestScrollEffectSingleOversizedUnitObserved`、
   `TestScrollEffectSingleLongArticleObserved`、`TestScrollEffectTurnover`（零锚点全换血、等高卡片含重复图标、
   静态重复控件、角标原地改字、同键按钮平移 2px、五槽原地改字）、
   `TestScrollEffectResilientContainerMatch`、`TestScrollEffectLocalDeformationTolerated`、
   `TestScrollEffectEdgeJitterIsDeformation`、`TestScrollEffectDirectionAndThreshold`、
   `TestScrollEffectSingleDominantRejectsSameKeyLeftover`、`TestScrollEffectInsufficientEligibleUnknown`、
   `TestScrollEffectPairingBudgetAbortsRepeatedBucket`，以及 act 级
   `TestScrollEffectSuppressesSnapHintWhenDecided`、`TestScrollEffectKeepsSnapHintForSparseDelta`、
   `TestScrollEffectKeepsSnapHintWhenUnknown`。反向断言保留
   `TestScrollEffectAxisViewportShrinksWithInternalMovers`、`TestScrollEffectEqualSizeClipDriftUnknown`、
   `TestScrollEffectInternalDeformationUnknown` 与 `TestScrollEffectInsufficientAnchors`。
2. **引擎全量**：`scripts/test-engine.ps1` 列出 `789` 个顶层测试、6 个互斥分组，全部通过：
   `G1 ok 300.2s tests=196`、`G2 ok 166.6s tests=102`、`G3 ok 131.5s tests=99`、
   `G4 ok 104.4s tests=118`、`G5 ok 464.5s tests=202`、`G6 ok 107.5s tests=72`。
3. **非引擎全量**：`scripts/test-nonengine.ps1` 以 `GOEXPERIMENT=jsonv2` 运行全部非引擎包，
   `internal/android`、`internal/client`、`internal/httpapi`、`internal/mcp`、`internal/observation`、
   `internal/protocol`、`internal/store`、`scripts/mcp-probe` 等全部 `ok`；`scripts/toolcatalog`
   无测试文件。
4. **MCP 投影与探针**：`internal/mcp` 全包通过；`scripts/mcp-probe` 全包通过。覆盖
   `effect=observed`/`not_observed` 显式、`unknown` 文本省略、非法形状整对象
   `json v1 path="/effect"` 兜底、重复/乱序拒绝、`both` 双通道一致、`quality` 仍被文本与发现面门禁拦截，
   以及工具描述字节预算（`instructions=2056 B`、`tools_list=13780 B`）。
5. **Android 控制 App**：`android-control/test.ps1` 的 16 项 JVM 测试全部通过，Vitest
   `2` 个文件 `67` 项通过。
6. **独立代码审查**：并行只读审查提出四项修复，已全部落地并复测：
   重复键桶内预算采样与匹配失败优先 `cpu_budget`、零锚点换血要求真正全替换、
   单主导豁免排除同键剩余、末尾 `insufficient_anchors` 计入有效候选不足。整数坐标域校验
   未采纳：`RawBounds` 来自本机 Android 有符号坐标域，提案未要求额外几何准入，且无真实设备取证；
   该边界不再扩大本次范围。

## 3. 构建、清单与覆盖安装

- 首次以 Windows PowerShell 5.1 执行 `scripts/build-release.ps1`，在
  `release-apk.ps1` 的 `APK native entry ... not STORED` 门禁失败；改用 `pwsh` 7.6.6
  重建，与 `0.49.0` 的构建记录一致。
- `pwsh -NoProfile -File scripts/build-release.ps1`：
  `PASS manifest=... release=0.50.0 contract=39 vc=52 source_commit=15ffa7c3bd7aaf5cc0ac2ec2794af81a229bfa6b tool_catalog=13/a3ee45141cc06b702f0b0cc3e2d16bd8c34da024f1d17e20c09e554a9d33fcf5 signer=85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。
- `pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`：
  `PASS`，发行、契约、versionCode、源码提交、工具目录与签名证书均与版本源一致。
- `pwsh -NoProfile -File scripts/build-host-tools.ps1` 与 `-VerifyOnly`：
  `RESULT PASS` / `PASS`，Windows amd64、`source_dirty=false`、`go1.27.1`、`jsonv2`；
  磁盘上的 `build/mcp-probe.exe` 已替换为本提交构建。
- `adb install -r build/release/control.apk` 返回 `Success`；`dumpsys package com.mobileuse.vnext`
  为 `versionCode=52`、`versionName=0.50.0`；App 私有 `files/self-deploy/` 与 `shared_prefs/`
  保持，`connection.json`/`mcp-config.json` 修改时间仍为安装前，未执行卸载或清库。

## 4. 实机 scroll 效果闭环

经 `adb forward` 转发手机服务与 HTTP MCP 端口，使用临时 MCP 驱动（位于被忽略的 `build/`，
验证后删除；配置位于仓库外临时目录，验证后删除）以 `text`/`both` 模式执行：

| 场景 | 实际结果 |
| --- | --- |
| Settings 列表 `scroll(down, page)` | `effect=observed`，`hint` 为空；文本根行 `result v4 ok` |
| Settings 连续滚动至底部 | 第一次 `effect=observed`，随后连续 `effect=not_observed`；第二次及以后文本不出现 `effect=` 的其他值，且 `change=unchanged` 时 `hint` 为空，覆盖明确 `effect` 抑制树触发 `snap` 的路径 |
| 「我的设备」页面（文本为主）`scroll(down, page)` | `effect=observed`；第二页 `effect=not_observed`，`change=unchanged` 且无 `hint` |
| 知乎首页信息流 `scroll(down, page)` 连续 4 次 | `effect=observed`、省略 `effect=`（`unknown`）、`effect=observed`、`effect=observed`；省略分支证明低置信状态未进入文本上下文 |
| Settings `both` 模式连续 2 次 | 文本 `effect=observed`/`effect=not_observed` 与 `structuredContent.effect.state` 一致；`quality` 仍只出现在结构化结果 |

每次会话均以 `end` 关闭；`/health` 返回 `0.50.0`、契约 `39`，最终 `status`
显示 `can_start=true`。以上结果对应“观察 → 动作 → 后观察 → 结果投影”的完整手机链路，
不包含依赖 Agent 宿主切换的部分。

## 5. 独立进程探针

- `./build/mcp-probe.exe -transport http-remote -result-mode text -config <仓库外临时配置>
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json`：
  `RESULT PASS`。关键通过项：`service_remote contract=39 release=0.50.0`、`connect
  result_mode=text`、`instructions bytes=2052 source_match=true hidden_result_terms=absent`、
  `tools count=13`、`catalog_manifest` 两份清单 `sha256=match`、
  `catalog_fingerprint a3ee45141cc06b702f0b0cc3e2d16bd8c34da024f1d17e20c09e554a9d33fcf5`、
  `start`、`observe`、`snap`、`wait_for`、`inspect`、`act key=BACK effect=absent`、`end`
  与取消检查。
- 同一探针以 `-result-mode both` 重跑：同样 `RESULT PASS`；结构化结果保留完整
  `observation.quality`，非 scroll 的 `key` 结果仍不带 `effect`。
- 探针结果是独立进程、独立连接与独立判读；依赖 Agent 宿主的重连与配置不在本记录范围。

## 6. 未覆盖项与边界

- 测试机未复现封闭 WebView/纯图页的“公开树无变化、源矩形不变”样本，因此
  `effect=unknown` 文本省略并保留 `hint=snap` 的实机对照未执行；该路径由
  `TestScrollEffectKeepsSnapHintWhenUnknown` 与 MCP/探针的 unknown 省略用例覆盖。
- 纯文本阅读页由 Settings「我的设备」文本列表与知乎信息流近似；`detail_only` 触发
  `snap` 再被明确 `effect` 抑制的精确路径由
  `TestScrollEffectSuppressesSnapHintWhenDecided` 覆盖，并在实机观察到
  `change=unchanged` 且 `hint` 为空。
- 独立审查建议的原始坐标 int32 域校验未实施，理由见 §2.6；如后续出现异常几何报告，
  另行取证与提案。
- 本记录不含接入密钥、设备 UI 文本、树、截图或原始响应；临时配置与驱动已删除。
