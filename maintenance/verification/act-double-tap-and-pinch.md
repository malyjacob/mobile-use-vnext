# act 双击与双指缩放 0.67.0 实机验证

验证日期：2026-12-11。验证人：主代理。实现提交：
`34320dacace67abb2bedfb7ee9e821849ca3c822`（`34320da`，分支 `master`）。
验证对象：`act.operation.type` 的 `double_tap` 与 `pinch`，共同契约 `51`、发行
`0.67.0`、Android versionCode `70`。

## 1. 结论

正式签名 APK 已同签名覆盖安装并保留 App 私有数据；手机 HTTP MCP 经双端口转发由
同源 `mcp-probe.exe` 独立验证为 `RESULT PASS`。在正式 APK 上，虚拟屏触摸计数页
逐项收到 `double_tap`（回调恰一次）与 `pinch` 的 small/normal × expand/contract
四组序列；pinch 每次均为 `moves=15`、结束事件 `events=19`，显示 ID 与观察屏一致。
主屏计数页在同一时段没有收到任何触摸事件。旧会话观察在新虚拟屏上被
`observation_not_found` 拒绝。

本记录只声明实际执行的路径。主屏阳性对照、Root 路径、MCP 层的单独手势调用、
图片/地图业务效果、固定 `P` 重放与 STOP 精确闸点未在本次正式 APK 上执行，
见 §9。

## 2. 实现提交与发行制品

| 项 | 结果 |
| --- | --- |
| 实现提交 | `34320dacace67abb2bedfb7ee9e821849ca3c822` |
| `build/release/manifest.json` | `release=0.67.0 contract=51 vc=70`，`source_commit=34320da…`，`source_dirty=false` |
| 签名证书 SHA-256 | `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7` |
| 工具目录 | `14` 项，指纹 `f5e342ab9b6a1ea4a24add797f30d71868f752e98e6269ccee27ac32ef016501` |
| `build/release/control.apk` | `23,399,653 B`，SHA-256 `10cba6271e2009f0412f4eedefe14df0f8203a484b4bee656f5188f969fe21a8` |
| `build/mcp-probe.exe` | `10,121,216 B`，SHA-256 `67546c892171471e00b69c839792cd8ac27fd455c744025ee8fadeef133f6830` |

## 3. 构建与清单核验

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
```

四条命令均返回 `PASS`。`verify-manifest.ps1` 与 `build-host-tools.ps1 -VerifyOnly`
均核对为 `release=0.67.0 contract=51 vc=70 source_commit=34320da…`、
工具目录 `14/f5e342ab…`；主机清单额外报告 `source_dirty=False` 与探针
SHA-256 `67546c89…`。

## 4. 测试

| 套件 | 结果 |
| --- | --- |
| `scripts/test-nonengine.ps1` | 唯一一次全量运行列出 `17` 包；唯一失败为 `TestMobileUseSkillSync`（`SKILL.md` `16614 > 16384 B`）。压缩到 `16140 B` 后仅定向重跑该用例通过 |
| `scripts/test-engine.ps1` | `954` 个顶层用例、`16` 个互斥分组全部 `ok`，墙钟 `93.9s` |
| `android-control/test.ps1` | JVM 用例（含 `ShizukuGestureRulesTest`、`ShizukuBridgeRulesTest`、`ControlCopyTest` 等）全部通过；web `90` 个用例通过 |

全量非引擎套件没有第二次重跑；失败项按 AGENTS.md 第 24 条以定向测试收口。

## 5. 设备与环境

- 设备：OnePlus `PKR110`（非 root，Android 16），USB 调试，屏幕 `1264×2780`。
- 安装前安装包：`com.mobileuse.vnext` `0.67.0` / versionCode `70`（实验构建）。
- 覆盖安装：`adb install -r build/release/control.apk` 成功；未卸载、未清数据。
  启动 `com.mobileuse.vnext/.MainActivity` 后 versionCode 仍为 `70`。
- `/health`（经 `18881→18880`）：
  `{"status":"ok","contract_version":"51","release_version":"0.67.0"}`。
- 双端口转发：`adb forward tcp:18881 tcp:18880`（设备服务）与
  `adb forward tcp:18883 tcp:18882`（手机 HTTP MCP）。
- 模式：虚拟屏；每次 `start` 新建显示，显示 ID 随会话递增（本轮为 `583` 至
  `591`）。触摸计数页由 `adb shell am start --display <id> -n
  com.mobileuse.probe/com.mobileuse.probe.TouchCounterActivity` 显式置于该虚拟屏；
  `app(open)` 默认打开的是测试包的 `ProbeActivity`。

## 6. 独立探针（手机 HTTP MCP）

使用替换后的 `build/mcp-probe.exe`、两份清单与仓库外一次性私有配置（含接入密钥，
验收后删除，不入库）：

```powershell
./build/mcp-probe.exe -transport http-remote -config <私有配置> `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

结果 `RESULT PASS`。关键明细：

- `service_remote transport=http-remote contract=51 release=0.67.0`；
- `auth_missing 401`、`origin_denied 403`、`origin_allowed 200`、
  `wrong_token_rejected 401`；
- `tools count=14 source_count=14`，两份清单与工具目录指纹一致；
- `status can_start=true`；`start`/`observe`/`snap`/`wait_for`/`shell`/`inspect`/
  `act`/`end`/取消路径全部 `PASS`；
- `act` 探针路径为 key `BACK`，手势不在探针固定检查内。

## 7. 最小实机闭环

每次会话经 `http://127.0.0.1:18881` 与 `X-Mobile-Use-Contract: 51` 执行；
`start` 后打开测试包、显式把触摸计数页置于该虚拟屏，`observe` 确认树中存在
`Touch counter` 后，清空 logcat 再调用一次 `act`，最后 `end`。屏幕坐标请求为
`(632,1700)`；计数页日志中的 `568,723`/`568,814` 是应用视图本地坐标，不是
请求坐标，显示 ID 才是投递屏的判据。

| 轮次 | 显示 | 请求 | 结果 | 计数页实际日志（摘要） |
| --- | ---: | --- | --- | --- |
| 1 | 585 | `double_tap(632,1700)` | `executed` | `event=double_tap display=585 count=9 last=double_tap 568,814 scale=1.00` |
| 2 | 586 | `pinch expand small` | `executed` | `expand center=568,814 start=252 min=252 max=378 end=378 moves=15 events=18`，随后 `pinch_release events=19` |
| 3 | 587 | `pinch contract small` | `executed` | `contract center=568,723 start=378 min=251 max=378 end=251 moves=15 events=18`，随后 `events=19` |
| 4 | 588 | `pinch expand normal` | `executed` | `expand center=568,723 start=252 min=252 max=510 end=510 moves=15 events=18`，随后 `events=19` |
| 5 | 589 | `pinch contract normal`（显式 `amount`） | `executed` | `contract center=568,723 start=504 min=252 max=504 end=252 moves=15 events=18`，随后 `events=19` |
| 6 | 590 | `pinch contract`（省略 `amount`） | `executed` | `contract center=568,723 start=504 min=247 max=504 end=247 moves=15 events=18`，随后 `events=19` |

补充判据：

- 第 1 轮双击回调计数从上一轮的 `8` 增至 `9`，即本次调用恰触发一次双击回调。
- 第 5/6 轮显式 `normal` 与省略 `amount` 的起止指距均为 `504→252`/`504→247`，
  省略默认 `normal` 行为一致；实测应用侧存在数像素的量化/舍入。
- 每次 pinch 均为 `moves=15`；`pinch_release` 行使完整事件计数为 `19`，与
  `DOWN + POINTER_DOWN + MOVE×15 + POINTER_UP + UP` 的计划一致。
- 六轮捕获到的 `TouchCounter` 日志均只含对应虚拟显示 ID；主屏测试包
  `com.mobileuse.primaryprobe` 在显示 `0` 的计数日志为 `0` 条。
- 旧观察重验：新会话（显示 `591`）以已结束会话的 `O9558_24` 调用 `act`，
  返回 `outcome=not_executed`、`error.code=observation_not_found`（“原观察不可用”）。
- `end` 后 `status` 为 `session_state=ended`、`reason=client_end`、
  `cleanup.state=complete`，`execution`/`tasks`/`recents`/`display` 均为
  `confirmed`。

一次合并会话的首次尝试曾在双击后遇到一次 `pinch` `outcome=uncertain`
（`action_result_uncertain`，无完整计数页日志）；随后改为每个变体独立会话重跑，
上表六轮全部 `executed`。该抖动与提案 §7 已知的 pinch 时序边界一致，本次未把
“多次重试后成功”表述为单次必成。

## 8. 审查与审计

- 独立实现审查（gpt）：三轮只读审查后对最终补丁给出 `CLEAN`，未发现
  blocker/high；审查者按原始只读约束未落盘，发现项由主代理按其方案修复并复检。
- 独立文档审计（deepseek-qoder）：发现 `8` 项（重验 `503 hierarchy_unavailable`、
  double_tap 两类 `422`、控制文案、Schema 与严格解码边界、benchmark 措辞等），
  经受权由审计者最小修正并自复检通过。
- 用户明确取消追加的独立只读文档复检；本提交按该决定不执行第二次复检。

## 9. 边界与未执行

| 项 | 说明 |
| --- | --- |
| 主屏阳性对照 | 未执行。切换主屏模式只能由用户在控制 App UI 明确选择，外部 Intent/Agent 命令不授予主屏访问；设备全程为虚拟屏。主屏零事件只证明未串屏，不能单独证明主屏坐标可命中 |
| Root 路径 | 未执行；验证机为非 root，仅验证 Shizuku Shell |
| MCP 层手势调用 | 未单独复跑。手机 HTTP MCP 的连接、目录、`act` 基线与清单由 `mcp-probe` 验证；六轮手势经裸 HTTP 执行，未再经 MCP `tools/call` 调用 |
| 图片/地图业务效果 | 未执行；本轮只验证触摸计数页收到完整序列与方向，未以照片缩放或地图比例尺作为验收 |
| 固定 `P` 重放 | 未执行；旧观察拒绝已执行 |
| STOP 精确闸点 | 未在设备上强制构造；由引擎/Java 单元用例与实现审查覆盖，未把设计推演写成实测结论 |
| 应用侧缩放的倍率 | 计数页按离散逻辑更新 `scale`，不作为指距/倍率验收值 |
| 计数初值 | 计数页 SharedPreferences 保留实验阶段计数；本轮以增量（双击 `8→9`）和逐次日志行判断，不清库 |

## 10. 交付边界

磁盘上的 `build/release/control.apk`、`build/release/manifest.json` 与
`build/mcp-probe.exe` 已替换；正式 APK 已同签名覆盖安装并保留私有数据；独立
探针进程经双端口转发验证手机 HTTP MCP 为 `PASS`；六轮手势与主屏零事件的实机
闭环完成。依赖 Agent 宿主的配置与重连由使用者处理，本次未执行宿主侧切换。
临时转发与私有探针配置在验收后移除。
