# 被动横竖屏旋转支持与旋转态视觉快轨实现及 0.85.0 实机验证记录

**范围声明：本次包含实现代码与正式文档、Android JVM/tsc/Vitest 与 Go 全量测试、独立只读实现审查、独立只读文档审计、跨平台构建与双清单核验、OnePlus 同签名覆盖安装、Windows 独立 HTTP MCP 探针，以及 OnePlus `PKR110` 的虚拟屏（哔哩哔哩）与主屏共享（YouTube）实机闭环。**

## 对应提交与版本

- 实现提交：`656ec53da9d864a88156004cb39cf998805c066f`（分支 `master`；基线 `a9a0d5f30e381517bc631d8ad6d6d417714294f3`）
- 版本源：`release_version=0.85.0`、`contract_version=61`、`android_version_code=90`
- 提案归档：[proposal.md](../proposals/implemented/passive-display-rotation-support/proposal.md)

## 环境与设备

- 主机：Windows PowerShell；Go `1.27.1`（`GOEXPERIMENT=jsonv2`，交叉目标 `linux/arm64`、`CGO_ENABLED=0`）；OpenJDK `17.0.20.1`；Node `v24.10.0`；pnpm `11.21.0`
- 手机：OnePlus `PKR110`，Android 16 / API 36，非 root，序列号 `3B1F4SE75CY4B0NW`
- 已确认端口转发：`3B1F4SE75CY4B0NW tcp:18881 tcp:18880`、`3B1F4SE75CY4B0NW tcp:18883 tcp:18882`
- 测试认证密钥仅从 Windows 用户级 `MOBILE_USE_TEST_TOKEN_ONEPLUS` 读取，经进程环境变量传入；未回显或写入命令行参数、仓库、日志与本记录。

## 实现审查与文档审计

- 独立只读实现审查（`magpie/qoder-cn/qmodel_latest`，`xhigh`）：4 项发现均已处理，复检结论 **`CLEAN`**。审查后的收尾只有测试名称调整（`act_recovery` 子测试改名、`TestGestureDisplayConflictRejectedBeforeClaim` 改为 `TestGestureDisplayConflictRejectedAfterClaim`），未改变生产逻辑。
- 独立只读文档审计（`magpie/workbuddy/deepseek-v4.1-flash`，`max`）：**`AUDIT CLEAN`**。提案原列 9 份 `docs/`，全仓引用复核后实际同步 12 份：`architecture.md`、`benchmark.md`、`client.md`、`control-protocol.md`、`integration.md`、`interface.md`、`maintenance-evidence.md`、`mcp.md`、`phone-operations.md`、`quickstart.md`、`release.md`、`runbook.md`。

## 全量测试与构建（主代理执行，于代码与文档收敛后集中运行）

| 命令 | 真实结果 |
| --- | --- |
| `./scripts/generate-version.ps1 -Check` | `version source consistent: release=0.85.0 contract=61 android_version_code=90` |
| `./scripts/test-nonengine.ps1` | 19 个非引擎 Go 包全部 `ok`（含 `internal/protocol`、`internal/android`、`internal/client`、`internal/mcp`、`scripts/mcp-probe`、`cmd/*`） |
| `./scripts/test-engine.ps1` | `1143` 个顶层用例、`16` 个互斥分组全部 `ok`，墙钟 `132.8s` |
| `./android-control/test.ps1` | JVM 测试通过，`tsc` 通过，Vitest `2 files / 91 tests passed` |
| `GOEXPERIMENT=jsonv2 go vet ./...` | 通过 |
| `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | 通过 |

实现用例覆盖：`ProbeDisplay` 解析与 `DisplayEvidence` 帧几何接管（含 Android 16 真实样本与反向对照）、`captureValidated` 冲突/身份不符门禁、七类几何动作派发前旋转拒绝与 `text` 二次采集 `0↔2` 翻转、动作触发旋转后的 `full` 发布与回归竖屏后备份基线复用、`observe(image=true)` 双向竞态、`SyncApp` 防回卷与只读 FIFO/`snap`/`watch`/`act_watch` 中段旋转、`VisualRequest`/`ValidVisual` 放开 `renderer` `rotation∈{0..3}`，以及 Android `PreviewLogic`、`RootDisplayConnection`、`VirtualDisplayHost`、`VirtualDisplayRenderer`/`DisplayRotationMatrix`、`VisualSample`、`ShizukuBridgeRules` 单测。

## 双端发布产物与清单核验

从干净实现提交 `656ec53da9d864a88156004cb39cf998805c066f` 执行：

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

结果：

- `build/release/manifest.json`：`PASS`，`source_dirty=false`，`source_commit=656ec53da9d864a88156004cb39cf998805c066f`，`release_version=0.85.0`，`contract_version=61`，Android `versionName=0.85.0` / `versionCode=90`，签名证书 SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`，工具目录 `14 / 2140e7288f672014113109a682f103ee62e01042a70fd21b317d053d1dfe160b`。
- `build/host-tools-manifest.json`：`PASS`，`source_dirty=false`，与手机清单 `source_commit`、发行号、契约号和工具目录指纹一致；`build/mcp-probe.exe` 已替换，`source_commit=656ec53da9d864a88156004cb39cf998805c066f`。

| 产物 | 字节数 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | `24,087,944` | `c8dff11c99cf81c6bfc5c985fbd21f61c5c3f52bf4d935b310c839c553ef0912` |
| `build/mcp-probe.exe` | `10,294,272` | `45d5794ebbb60b7a3c147cbaf8def112ec94eb96bce59b5d31a1276c2e6ca4a7` |

## 覆盖安装、健康核验与独立 HTTP MCP 探针

```powershell
adb -s 3B1F4SE75CY4B0NW install -r build/release/control.apk
adb -s 3B1F4SE75CY4B0NW shell am start -n com.mobileuse.vnext/.MainActivity
```

- `com.mobileuse.vnext`：`versionName=0.85.0`、`versionCode=90`；`firstInstallTime=2026-12-03 08:13:48` 保持不变（App 私有数据保留），`lastUpdateTime=2026-12-23 01:25:56`。
- `GET /health` 返回 `{"status":"ok","contract_version":"61","service_instance_id":"61f53ed0-5aca-45ea-ae58-8b66144572d3","release_version":"0.85.0"}`；认证 `POST /api/status {}` 返回 `can_start=true`。
- **主机磁盘替换**：`build/mcp-probe.exe` 与 `build/host-tools-manifest.json` 已替换并通过 `-VerifyOnly`。
- **独立进程验证**：将含接入密钥的临时配置写入仓库外临时文件，运行：

```powershell
./build/mcp-probe.exe -transport http-remote -config <仓库外临时配置> -result-mode text `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -timeout 240
```

输出 **`RESULT PASS`**（退出码 `0`）：`service_remote transport=http-remote contract=61 release=0.85.0 process_managed=false`；认证 401/403/200、Origin 拒绝/允许；`instructions` 正文与源一致（`19249` 字节）；`server/discover` 与 `2026-07-28`、`2025-11-25`、`2025-06-18` 三协议支持；两旧协议有会话、`DELETE 204`、复用 `404`；14 工具目录一致、双清单工具目录指纹均为 `2140e7288f672014113109a682f103ee62e01042a70fd21b317d053d1dfe160b`；`status can_start=true`；虚拟屏 `start → app_find/app_list → observe → snap → wait_for → shell → timeline → inspect → act(BACK) → end → cancel` 闭环通过。临时配置在 `finally` 中删除，未落库或回显密钥。
- **依赖方切换**：本次未修改外部 Agent 的 MCP 配置或触发重连，按仓库约定由用户处理。

## 虚拟屏被动横屏闭环（哔哩哔哩）

会话：`P4759_18`，`mode=virtual`，`screen=1264x2780@1071`（首观察 `O3655_6`）。

1. **建屏策略与隔离**：`dumpsys window displays` 显示显示 `1071` 为 `mFixedToUserRotation=false`、`mUserRotationMode=USER_ROTATION_LOCKED`、`mUserRotation=ROTATION_0`；`display 0` 同期保持 `mFixedToUserRotation=false`、`USER_ROTATION_LOCKED`、`ROTATION_0`。
2. **打开哔哩哔哩与全屏触发**：`app.open` 打开 `tv.danmaku.bili`（`task=2880`、`display=1071`、`ownership=owned`），进入视频详情页并播放。视频控制条会自动隐藏，直接经 MCP 点击「展开全屏」曾两次得到 `target_changed`（`not_executed`，未派发）；随后经仓库外临时 HTTP 客户端以连续动作完成：先点视频显示控制条（`outcome=executed`，`O3655_15`，仍竖屏），紧接着点击「展开全屏」（`outcome=executed`）。同一轮后观察 `O3655_16` 直接返回：
   - `status=complete`、`quality=stable`/`samples=5`；
   - `screen={width:2780,height:1264,rotation:1,display_id:1071}`；
   - `tree.format=full`，根节点 `bounds=[0,0,2780,1264]`；
   - `image` 成功，`media_type=image/jpeg`、`width=1024`、`height=466`，画面正向。
   - 旋转后 `dumpsys window displays`：显示 `1071` 为 `cur=2780x1264`，`winConfig` 中 `mDisplayRotation=ROTATION_90`；显示 `0` 仍为 `ROTATION_0`。
3. **横屏观察、截图与动作**：
   - `observe(image=true)`：`O3655_17`，`rot=1`，附 `1024×466` 图片，`tree v6 delta changes=0`。
   - `snap`：`P4759_28`，`image 1024x466 read_only screen=2780x1264@1071 rot=1`。
   - 右半屏 `tap`（坐标 `(2100,632)`）：`outcome=executed`，后观察 `O3655_18` 仍为 `2780×1264/rot=1`，`full` 树 31 节点。
   - 右半屏 `double_tap`（坐标 `(2100,632)`）：`outcome=executed`，后观察 `O3655_25` 仍为横屏，`visual_change=minor`（横屏同向视觉比较实际产出）；再次同类双击得到 `matched_base`，不重复给出视觉结论。
4. **预览表现**：
   - 悬浮小窗：主屏截屏确认控制 App 的 `MobileUseVirtualDisplayPreview` 在横屏态自动变为**横向小窗**，视频画面正向、无拉伸；小窗宽度由逻辑比例决定。
   - 独立全屏预览页：由用户在主屏打开并截图确认：顶栏显示 `VD ID 1071 · 2780×1264 · 560dpi`（实时逻辑尺寸），中间画布保持自然竖长比例，横屏视频画面以 90° 横向满幅显示，底栏保持「只读监控」与「停止操作」；页面本身未强制横屏。
5. **退出全屏回竖屏**：`act(key=BACK)` 得到 `O3655_19`（`full`，根 `1264×2780`），`observe(image=true)` 得到 `O3655_20`（`rot=0`，附 `466×1024` 图片）；`dumpsys` 显示 `1071` 恢复 `cur=1264x2780`、`mDisplayRotation=ROTATION_0`。主屏截屏确认悬浮小窗恢复为原竖长比例、内容正向；用户提供的退出后截图也确认小窗已恢复窄竖形态。持久化竖屏宽度偏好未被被动旋转覆盖由 `PreviewLogic`/预览单测覆盖，本机未直接读取该 SharedPreferences 数值。
6. **虚拟屏竖屏 `app.claim` / `app.handoff` 回归**：
   - `app.list(scope="primary")` 列出主屏任务；`app.claim(task_id=2708)` 将 `com.netease.cloudmusic` 从 `display 0` 搬入 `display 1071`：`ownership=borrowed`、`state_preserved=true`，后观察 `O3655_28` 为 46 节点完整树。
   - `app.handoff(task_id=2708)` 搬回：`display=0`、`ownership=shared`、`state_preserved=true`、`fg_restore=not_requested`，后观察 `O3655_29` 回到哔哩哔哩。
   - `end(P4759_36)` 后 `status` 为 `cleanup complete exec=confirmed tasks=confirmed recents=confirmed display=confirmed`。

## 主屏共享横屏闭环（YouTube）

按 AGENTS.md #19 由用户在控制 App 中把 `selected_mode` 切至 `primary` 并完成系统原生确认后开始：

1. `start` 返回 session `P4759_37`、`mode=primary`、`screen=1264x2780@0`（`O3655_30`）；`app.open(com.google.android.youtube)` 返回 `task=2881`、`display=0`、`ownership=shared`（`O3655_31`）。
2. 打开视频后进入全屏状态，`observe(image=true)` 返回 `O3655_35`：`rot=1`、`screen=2780x1264@0`、`image 1024×466`，根节点 `bounds=[0,0,2780,1264]`。
3. 横屏操作：
   - `snap`：返回 `image 1024x466 read_only screen=2780x1264@0 rot=1`。
   - 右半屏 `tap`（`(2100,632)`）：`outcome=executed`，后观察 `O3655_36` 仍为 `2780×1264/rot=1`。
   - 右半屏 `double_tap`（`(2100,632)`）：`outcome=executed`，后观察 `O3655_37` 仍为横屏，`visual_change=major`。
   - `act(key=BACK)`：`outcome=executed`，后观察 `O3655_38` 恢复 `1264×2780/rot=0`。
4. 以节点 `n497`「进入全屏模式」执行 `act(tap, image=true)`（`O3655_42` → 请求，`O3655_43` 为后观察）：`outcome=executed`，后观察 `screen=2780×1264/rot=1`、`full` 树、`image 1024×466`；`act(key=BACK)` 后 `O3655_44` 恢复 `1264×2780/rot=0`，再按 `BACK` 回到 YouTube 首页（`O3655_45`）。
5. `end(P4759_48)` 后 `status` 为 `cleanup complete exec=confirmed tasks=not_applicable recents=not_applicable display=not_applicable`；会话结束后 `dumpsys` 仅余 `display 0`，其策略保持 `mUserRotationMode=USER_ROTATION_LOCKED`、`mUserRotation=ROTATION_0`、`mFixedToUserRotation=false`。
6. 过程记录：在提前旋转或控制条自动隐藏的瞬间，脚本中有一次点击返回 `409 stale_screen`、另一次返回 `target_changed`（均 `outcome=not_executed`，未派发触摸）；随后改用新观察和稳定节点成功完成上述闭环。这符合派发前几何与目标重验门禁的预期。

## 未执行项、证据限制与边界

| 项 | 结论与理由 |
| --- | --- |
| `observation.visual_sample` 日志与 `renderer` 轨实机核对 | **未按提案原文取得日志证据**：安装版中 Go 服务的 stderr 由控制 App 自部署监督进程重定向到 `/dev/null`（`SelfDeploySupervisor`），本次未改构建以暴露私有日志。间接证据为：虚拟屏横屏 `double_tap` 得到 `visual_change=minor`；小窗与全屏预览页与采样共用 `DisplayRotationMatrix`，实机画面方向正确；JVM/Go 单测覆盖四向矩阵与 `renderer` 门禁。`VisualGlSampler` 未按提案改动功能（其既有入参已接受复合变换矩阵与旋转后逻辑尺寸，本次仅补充类注释）；GL 缩略图与同帧 `screencap` 的像素差对比未实机执行。 |
| `rotation=2/3` 与 `0↔2`/`1↔3` 真机样本 | 真机仅触发到 `rotation=1`；`rotation=2/3`、倒置切换及四向矩阵的符号由 `DisplayRotationMatrixTest`、`internal/android`/`internal/device`/`internal/imaging`/`internal/engine` 单测覆盖，未取得真机样本。横屏 `r=1` 的小窗与预览页方向已由实机截图确认，`r=3` 为逆变换并由单测锁定。 |
| `snap` 末次校验 | 提案 §5.2 写为捕获后单次 `verifyImageTargetWithGeometry`；实现为读图成功后先校验一次、编码后再校验一次（`snap`），以保留既有“编码前丢弃脏帧”契约并拦截编码期间旋转，较提案多一次轻量探测。 |
| 旧测试断言 | 既有 `act_recovery` 子测 `rotation uses page ranking even when old coordinates intersect` 按新硬门禁改为 `rotation rejects stale_screen before dispatch even when old coordinates intersect`，断言 `409 stale_screen`/`not_executed`/零派发。 |
| `watch` / `act(watch)` / `wait_for` 与 `text` 二次采集的旋转实机闭环 | 仅由引擎单测覆盖（含 `snap`/`watch`/`act_watch` 中段旋转与 `text` `0↔2`），本次实机最小闭环未逐项触发。 |
| 独立全屏预览页与悬浮小窗的竖屏恢复 | 由用户在主屏打开全屏预览页并截图确认，以及主屏截屏核对；未编写自动点击控制 App 自身界面的脚本。 |
| 外部 Agent 宿主配置与重连 | 未修改，按 AGENTS.md #19 由用户处理。 |

实机结论严格限定于 OnePlus `PKR110`（Android 16）本次部署设备与上述应用路径；不外推到其他 ROM、分辨率、纵横屏角度或未实测的 App 页面。
