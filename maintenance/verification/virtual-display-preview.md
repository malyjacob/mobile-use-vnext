# 验证记录：虚拟屏实时只读预览

- 日期：2026-11-30
- 实现提交：`10e7132436e87268019ef3a8c7dbbf442c95372c`（分支 `master`，单提交，含代码、`docs/`、`release/versions.json` 与生成文件、提案）
- 基线提交：`5a877263972b737b75337dce84d3fdd8c1b4a022`
- 提案：[virtual-display-preview](../proposals/implemented/virtual-display-preview/README.md)
- 发行：`release_version=0.44.0`、`contract_version=37`（未变）、`android_version_code=46`；`source_commit=5a87726`
- 实机：Xiaomi `24117RK2CC`，Android 16 / SDK 36，MIUI V816，逻辑 `1080×2400` @ `450dpi`，`adb` 序列 `17efb04a`，Magisk root
- 依据：提案 §8 验证计划与 `AGENTS.md`；本记录区分「已实现 / 已单测 / 已实测」，未执行项如实列出。

## 1. 变更边界

- 仅控制 App（`android-control`，`com.mobileuse.vnext`）：虚拟屏消费底座、独立悬浮预览窗、主屏独立预览页、三态面板快捷入口、主页卡片/胶囊开关、`preview_ui` 偏好、WebView 桥接字段与前端卡片。
- `/api/*`、`/v1/control/sync`、`/v1/control/stop`、`contract_version=37` 与 13 个 MCP 工具目录不变。
- 服务端（`cmd/`、`internal/`）、手机 MCP 适配器与固定制品未改动。

## 2. 已实现

| 项 | 落点 |
| --- | --- |
| GPU 单路直绘 | `VirtualDisplayRenderer.java`：`SurfaceTexture(false)` + `EGL14/GLES20`（`GL_TEXTURE_EXTERNAL_OES`）、1×1 Pbuffer 排空、`activitySink`/`pipSink` 双槽、activity 60 FPS / pip 30 FPS、息屏仅排空、片元输出强制 `alpha=1.0`、TextureView `setOpaque(true)` |
| 异步 CREATE 消费面确认 | `VirtualDisplayHost.java`：GL 线程准备消费面并确认 attach，主线程重验 `current/closed/cancelled/STOP/命令 epoch` 后才 `requestCreate`；失败/300ms 超时回退 ImageReader；未交付候选由 GL 回收；已交付消费面按退休结算释放，Host close 5s 兜底 |
| 悬浮预览窗 | `VirtualDisplayPreviewOverlay.java`：主屏 `TYPE_APPLICATION_OVERLAY`、`FLAG_NOT_FOCUSABLE`、无 `FLAG_WATCH_OUTSIDE_TOUCH`、透明底细 L 拖柄、拖动/双击三档/自由缩放、`×` 按代次收起、面板展开时让出触摸 |
| 独立预览页 | `VirtualDisplayPreviewActivity.java`：主屏隔离、`onStart/onStop` 绑定/摘除 `SINK_ACTIVITY`、等比居中、`小窗`、全宽停止、会话关闭原地空态 |
| 服务集成 | `ControlService.java`：`dismissedGeneration`、`ACTION_SHOW_PREVIEW`、`fresh && !stopPending` 预览判据、息屏上报、面板/预览窗触摸协调；`ControlApplication.java` 双可见性与渲染器引用；`StatusOverlay.java` 面板快捷按钮与 `ControlState.compactStatus()` |
| 桥接/前端 | `ControlBridge`/`MainActivity`/`UiSnapshotMapper`/`UiSnapshotCodec` 的 `previewEnabled` 与两个入口；`Home.tsx` 卡片四态、胶囊开关、无“已记住”；`types.ts`/`mock.ts`/`styles.css`/`App.test.tsx` |

## 3. 已单测 / 构建

- `./android-control/test.ps1`：8 个纯 JVM 测试全绿（新增 `PreviewLogicTest`，补 `UiSnapshotCodecTest`）→ `tsc --noEmit` 零诊断 → `vitest run` 48 项全绿；含准入/代次/三档/几何边界/反向对照与 `previewEnabled` 两态摘要断言。
- `./android-control/build.ps1`：`aapt2 + javac --release 8 + d8 + zipalign + apksigner` 通过；`control.apk` **248,688 B**（严格 `< 524288`）。
- 干净提交 `10e7132` 上重新构建的 APK：`sha256=721a87c39c0d21a876af21e9cfa08dbdcd8587e34a9f2696673dd257d1eb0f01`，`versionName=0.44.0`、`versionCode=46`。
- 已实现与已部署产物来自同一干净提交；未使用提交前工作树产物作为最终交付。

## 4. 已实测（覆盖部署，保留 App 私有数据）

- 覆盖安装：`0.43.0/45` → `0.44.0/46`，`connection.json`、`messages.json`、`control-lifecycle`、`overlay_ui`、`control_ui` 保留；`preview_ui` 为新增偏好。
- 主页：「虚拟屏实时预览」卡片四态文案、胶囊开关持久化到 `preview_ui.enabled`、开关下无“已记住”；开关关/主屏共享/未建屏不可进入。
- 悬浮窗：虚拟屏创建后自动出现；实时显示虚拟屏的「设置」「笔记」「计算器」及 B 站视频页；B 站间隔 2 秒两帧画面与弹幕均推进；主屏保持桌面。
- 截图共存：预览运行期间 `snap` 返回 `461×1024` JPEG，正常无黑屏。
- 交互：拖动持久化 `x/y`；双击在 `116/168/224dp` 三档轮换并写入 `width_dp`；右下角拖柄自由缩放（实测 `198/225dp`）并持久化；点击画布前后虚拟屏 `screencap` 哈希一致（未注入输入）；点击窗外不收起。
- `×` 收起：预览窗消失，`preview_ui.enabled` 仍为 `true`；独立页「小窗」与三态面板入口可重新拉回。
- 独立预览页：卡片主体进入，双悬浮窗同时隐藏，页面显示实时画面、状态与全宽「停止操作」；返回后恢复。
- STOP 与关闭：独立页停止后原地显示「虚拟屏已关闭」空态；`end` 后服务 `cleanup` 全 `confirmed`、`can_start=true`；重新 `start` 后新代次自动恢复悬浮窗。
- 面板协调：三态面板展开时预览窗设为 `FLAG_NOT_TOUCHABLE`，重叠区域触摸交给面板；面板收起后恢复预览窗交互（该修复已编译/安装，未再做逐项手势复验）。

## 5. 审查与文档门禁

- 独立实现审查（codex GPT，只读 + 用户授权就地修正）共多轮：首轮 10 项（1 blocker/3 major/6 minor），复检新增 3 项；最终由审查者就地修正异步 CREATE/attach、驱逐与失败槽交接等；主代理复核最终 diff 并重跑编译与全量单测。经取舍保留：几何按提案 §5.3 的 64dp 下限（与 §4.3 不可同时满足，已在提案 §11.2 记录）；STOP 剩余的等待仅限提案 §4.2 明示的 TextureView 200ms 销毁锁存，STOP 已在窗口清理前派发。
- 独立文档审计（只读，用户授权就地最小修正）：最终 **`AUDIT CLEAN`**；`0.44.0/46/37`、8 个 JVM 测试清单、`preview_ui`、`previewEnabled`、只读边界、体积口径与链接一致；无过程性措辞。
- 提交说明注明上述审查与审计结论。

## 6. 未执行 / 已知缺口

- 按用户当次范围，未执行：Go `go test ./...`、`build-release.ps1` 整组发布、`verify-manifest.ps1`/`deploy.ps1`、Windows 主机工具替换、主机 stdio/手机 HTTP MCP 探针；服务端与 MCP 适配器无改动。
- 未实机执行：真实旋转、息屏再亮屏恢复、悬浮窗权限撤销、深浅色切换、`FLAG_SECURE` 窗口、EGL 初始化失败强制回退、Activity/服务重建竞态、`stopPending` 空态显示「用户停止」（当前在会话投影已清空时显示通用原因）。
- 透明混合：在一次 Settings/B 站画面切换后观察到预览与主屏混合；已加入强制不透明片元输出与 `TextureView.setOpaque(true)`，随后用户复测画面正常；根因未逐帧确认，列为需继续观察的已知风险。
- 面板/预览窗重叠时的触摸协调已编译安装，未再逐项手势复验；预览窗在该状态下不可拖动，面板收起后恢复。
- 实机样本均为虚拟屏模式；主屏共享模式不进入预览。
