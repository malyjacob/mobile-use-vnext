# 0.64.1 工具调用延迟实机验证记录

## 1. 目的与基线

2026-12-10 对手机端 14 个公开工具做黑盒计时，测量主要参数、布尔开关、固定选项和典型拒绝分支的端到端耗时。另测裸 HTTP `/health` 和 MCP `server/discover`、`tools/list`、兼容 `initialize`。这是现行发行版的性能取证，生产实现、判稳规则和已部署制品均沿用现有基线。

- 设备为 OnePlus PKR110，Android 16，Shizuku Shell UID 2000，虚拟显示。场景使用系统设置 `com.android.settings` 和系统计算器 `com.coloros.calculator`。
- 使用手机已部署的正式版 `0.64.1`、共同契约 `48`、Android `versionCode=67`。发布清单记录制品源码 `c2a94f01b4b840659bfe84b55c0d2c0c21eec47c`，`source_dirty=false`。构建与覆盖安装见 [0.64.1 发布验证](preview-overlay-stop-close-gap.md)。采集时工作区基线为 `324a79785833a3727e0a77e1cd775c92ee32d214`。
- 实验脚本归档在 `codex/tool-call-latency-experiment` 的 `511e21f8bbfbe229dc0aab59f791538f66df421a`，入口为 `maintenance/experiments/tool-call-latency/workflow.py`。归档版整合了现场补测用的夹具和检查器。

## 2. 执行方式与统计口径

Windows 主机用 Python 3.14，经既有 `adb forward tcp:18881 tcp:18880` 和 `adb forward tcp:18883 tcp:18882`，串行调用手机裸 HTTP 和 Streamable HTTP MCP。大多数 MCP 分组使用 `structured` 响应，另以 `status`、`inspect`、`observe`、`snap` 对照 `text`、`structured` 和 `both`。首轮 MCP 核心组使用服务支持的兼容请求形态，其他 MCP 组使用 `2026-07-28` 的请求头和元数据。

采集时实际运行的命令如下。`workflow.py` 调用多组 `bench.py`，覆盖生命周期、两种入口、键码、分镜和消息。之后用独立阶段补齐受控动作及交替入口对照。

```powershell
python -u -X utf8 .state/tool-latency-20261210/bench.py mcp core 12
python -u -X utf8 .state/tool-latency-20261210/workflow.py
python -u -X utf8 .state/tool-latency-20261210/bench.py mcp actions 7 --suffix=-controlled
python -u -X utf8 .state/tool-latency-20261210/extras.py
python -X utf8 .state/tool-latency-20261210/report.py
```

墙钟从发送 HTTP 请求到读完响应，包含设备工作、服务处理和传输。客户端 JSON 解析、结果检查及独立的页面准备调用在计时区间之外。复用客户端连接。p50 为中位数，p95 采用 nearest rank。`n<20` 时 p95 为该组最大值。各返回分支单独统计，符合判据的样本可包含预期拒绝和超时。

汇总共 **2,360 次请求、344 个分组、345 行分支结果**，其中 **2,346 次符合对应判据**。完整分组、样本数、p50/p95 与响应大小见 [聚合数据 CSV](tool-call-latency-20261210.csv)；345 行中有 243 行另附结果事实，其余 102 行的判据由 `result` 与 `passed` 表达。逐次记录留在本地 `.state/tool-latency-20261210/`。

## 3. 14 个工具代表耗时

单位为 ms，单元格为 `p50 / p95（n）`。两种入口均覆盖全量工具。MCP 展开参数矩阵，裸 HTTP 以代表路径为主。两列同时包含各自测次的设备波动。

| 工具 | 场景 | 手机 HTTP MCP | 裸 HTTP |
| --- | --- | ---: | ---: |
| `start` | 创建虚拟屏并返回首观察 | 488.2 / 686.8（9） | 462.9 / 517.4（6） |
| `end` | 无借入任务，撤权回执 | 3.1 / 4.3（5） | 1.6 / 3.3（6） |
| `keepalive` | 按 `P` 续租 30 分钟 | 2.2 / 4.4（12） | 0.8 / 1.1（10） |
| `status` | 无参，交替入口 | 2.2 / 5.7（20） | 1.1 / 3.2（20） |
| `diagnose` | 无参 | 2.2 / 3.2（12） | 0.9 / 1.4（10） |
| `inspect` | 查询设置行，交替入口 | 2.1 / 5.2（12） | 0.9 / 3.2（12） |
| `observe` | 按 `O` 抓树，无图，交替入口 | 73.9 / 108.5（12） | 55.0 / 109.6（12） |
| `wait_for` | 设置页查询首帧命中 | 72.1 / 149.1（12） | 39.2 / 96.4（10） |
| `snap` | 设置页单帧 JPEG，交替入口 | 246.9 / 311.9（12） | 273.5 / 331.4（12） |
| `watch` | 计算器，2 fps、2 帧 | 864.8 / 909.3（6） | 866.5 / 924.1（10） |
| `act` | 按 ref 点击计算器数字，默认参数 | 909.7 / 988.3（9） | 733.2 / 757.1（10） |
| `app` | `open` 新建计算器任务 | 1,240.9 / 1,259.5（9） | 1,237.8 / 1,257.7（6） |
| `shell` | `id -u`，默认权限和预算 | 401.3 / 557.4（12） | 422.6 / 519.2（10） |
| `notify` | 保存短测试消息并入队 | 7.9 / 7.9（1） | 4.8 / 4.8（1） |

裸 HTTP `/health` 为 `0.7 / 1.0` ms（10 次）。MCP `server/discover`、`tools/list`、`initialize 2025-11-25` 分别为 `1.6 / 2.3`、`2.2 / 3.6`、`1.5 / 2.2` ms（各 20 次）。

## 4. 主要参数结果

| 参数 | 实测结果 |
| --- | --- |
| `watch.fps`、`watch.frames` | 三个帧率档位和 2–12 帧均有样本。默认 1 fps、6 帧为 `5,387.2 / 5,412.5` ms，2 fps、6 帧为 `2,883.1 / 2,935.9` ms，0.5 fps、12 帧为 `22,358.4 / 22,383.5` ms。 |
| `wait_for.stable`、`wait_for.image` | 已命中的查询在 `stable=true` 时为 `1,264.7 / 1,324.9` ms，在 `image=true` 时为 `350.6 / 408.4` ms。数字各来自单独开关组。 |
| `observe.full`、`observe.image`、`observe.wait_ms` | 省略 `full` 时，无图默认组为 `83.1 / 99.2` ms，附图为 `261.3 / 295.5` ms。`wait_ms=250` 和 `1000` 时 p50 分别为 `308.2` 和 `1,064.1` ms。强制 full 与 delta 的输出格式也分别核对。 |
| MCP `result-mode` | `status`、`inspect`、`observe`、`snap` 各按 `text`、`structured`、`both` 取 6 次，共 12 组 72 次，全部符合判据。`observe` 差异最大：p50 依次 `46.5`、`85.0`、`101.6` ms，中位响应依次 `1,294`、`3,147`、`4,251` B。`snap` 三模式的中位响应均约 `51.7 KB`，p50 依次 `255.6`、`267.6`、`294.8` ms。`status` 与 `inspect` 的三模式 p50 落在 `1.6` 至 `3.8` ms，p95 最大 `12.2` ms。 |
| `app.handoff.restore_foreground` | 省略、`false` 和 `true` 分别为 `521.1 / 1,116.1`、`554.0 / 977.3`、`2,578.4 / 2,605.6` ms，各 9 次。请求恢复前台的 9 次均有确认。 |
| `app.close.allow_borrowed` | 有借入任务时，`false` 为 `5.6 / 7.8` ms，27 次均拒绝。`true` 为 `1,112.5 / 1,341.9` ms，23 次均成功关闭。`end` 另测借入保护，撤权回执和异步收尾分别确认。 |
| `act.text.auto_submit`、`submit_ref` | 按 ref 纯写入为 `440.1 / 462.7` ms，显式 `enter_key` 提交为 `664.7 / 686.3` ms，点击等号提交为 `858.7 / 885.5` ms。另测坐标写入、空文本和禁用提交时的显式按钮 ref。 |
| `act.tap.bubble`、`act.image` | 计算器数字按 ref 点按，`bubble=false/true` 且 `image=false` 时 p50 为 `731.3/747.8` ms。省略 `bubble` 时 `image=false/true` 的 p50 为 `721.5/1,008.4` ms。 |
| `act.scroll.direction`、`amount` | 设置页纵向测过 `step`、`half`、`page`、`full` 与省略档。`step` 向上 p50 `1,515.7` ms，向下 p50 约 `1,686` ms。计算器长算式的横向 `left/right` 均有实测，端到端 p50 分别为 `1,341.6/1,351.3` ms。 |
| `act.swipe.duration_ms` | 补测在滑动前等待 600 ms 并抓取观察。成功分支在 `50`、`300`、`800`、`2000` ms 的 p50 分别为 `1,234.3`、`1,465.2`、`1,976.2`、`3,177.8` ms。 |
| `act.key`、`modifiers` | 59 个键名和以 `A` 为基准的 15 种非空修饰组合，各 5 次。320 次确认派发，50 次 `HOME`、`APP_SWITCH` 或含 `META` 的请求在虚拟显示上按预期以 `unsupported_key` 拒绝。 |

## 5. 样本与归档核验

- 14 次偏离用例判据。4 次 `swipe` 返回 `target_changed`，其中初始夹具 2 次，调整后 50 ms 档 2 次。横向 `scroll` 10 次均确认派发，但 `effect=unknown`，位移判据未通过。这些耗时单独列出。
- 初始动作阶段的设置页夹具曾丢失纵向容器。补测改为每轮新建会话，并将额外准备后的 `swipe` 单列。初始 `status(P)` 校验字段选错，该组由独立复测替换。键盘的初始门禁拼写按原始 `unsupported_key` 和未执行回执校正。试跑组和被替换的校验组不计入 2,360 次。
- 实机采集结束后确认 `can_start=true`、`session.state=ended`、`cleanup.state=complete`。`notify` 校验保存及待投递，并在手机上产生合成测试消息。
- 归档时检查了 5 个 Python 脚本可编译，两入口的只读预检通过，运行时 MCP 目录返回 14 个工具。以保存样本离线重算，生成的 CSV 与采集结束时的汇总字节一致。归档过程使用当时的实测样本。
- 归档版 `report.py` 相对实跑版本只调整了说明文字与空结果守卫，分组、判据分支拆分与分位数计算逻辑一致。离线重算依赖本机 `.state/tool-latency-20261210/` 的逐次样本和夹具分支 `codex/tool-call-latency-experiment`；两者不在本仓库 `master` 内，删除后只能凭 CSV 的分组值复核，无法重算跨分组聚合。

## 6. 覆盖边界

- 取样覆盖当前设备、两款应用和虚拟显示场景。键码的执行判据为确认派发及取得后观察，应用处理每个键码的业务效果属于另一层证据。
- `shell(root=true)` 测的是当前代次的 `root_unavailable` 拒绝。`app.kill.allow_stop_playback` 三态均在无播放的计算器中实测，有活跃播放或前台服务时的放行差别未覆盖。
- 开放文本、坐标和时限采用代表值及部分边界值。`wait_for(timeout_s=40)` 测的是长预算下的立即命中，实际等至超时的分组采用 1、2、5 秒。布尔、枚举和数值参数的联合取值以矩阵列出的用例为准。
