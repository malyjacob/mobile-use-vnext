# 0.73.0 成就页与弹层实机评估

涉及实机。2026-12-17，测试代码提交 `a3a47ad`，基线 `52b2900`，手机正式实现 `64a5ea8`。用户要求沿用现有探针、跳过提案，只记录验证。未改引擎、正式 APK、正式文档、版本源或发布产物。未打开商业 App。

## 1. 现象与分诊

取舍验证。用户在小黑盒遇到弹层按钮被背景列表阻塞，后续另一观察上中心坐标可用。上次[强制等序对照](act-sibling-order-fallback.md)还出现过请求背景却点击前景。此次先测正常渲染，再独立统计人为降级。全部为受控测试对象，不能将样本比例外推到真实应用。

最有区分度的对照是 W2A / W2C。两者从“展示隐藏成就”正常点击进入，使用同一份 HTML 和 CSS，包括相同的 fixed 遮罩、z-index 和动画。只改变弹层插在 body 末尾还是开头。两次稳定后 snap 的 JPEG 载荷在内存中逐字节相同。inspect 公开树中，不展示按钮在滚动容器后时 ref 成功，在容器前时 ref 被 blocked。不能凭这组结果唯一归因于绘制值缺失、相等或某条引擎内部路径。

## 2. 夹具与取证

- [AchievementActivity](../../android-control/test-target/app/src/main/java/com/mobileuse/probe/AchievementActivity.java) 复用 com.mobileuse.probe。原生导航、系统 WebView 与原生对照，页面走本地 raw 资源，禁网络、文件和内容访问。独立 DUMP 权限广播只返回当前页数值事实，可触发预定义动态变化。没有常驻计数板。没有覆盖正常页面无障碍节点的绘制值、顺序或可见性报告。
- [本地成就页](../../android-control/test-target/app/src/main/res/raw/achievements.html) 包含 48 项样例、分类、成就墙、隐藏状态、双按钮、进度输入和筛选。文案和位置取自用户提供的数量及几何线索，图标、配色和其余内容为近似设计。B 组用滚动定位和控件类型形成竞争。W2G 通过页面自身的 inert 及 aria-hidden 隔离背景。
- [主机驱动](../../android-control/test-target/achievement_cases.py) 在虚拟会话内开页，检查就绪、前台和计数，observe(full) 后在同一 O 做 inspect，按实际目标的 ref 或中心发一次 act。用独立计数核对接收方、状态、滚动位移。Web 坐标来自 DOM pointerdown 映射，原生卡片来自 ACTION_DOWN。它们不是引擎内部派发参数。仅统计紧凑事实，不保存截图、原始树、输入正文或认证材料。
- 早期试跑发现 WebView 绘制后无障碍树可能暂时只有 4 个节点，且初始化宽度可能为零。最终夹具等到视口非零才布局，驱动有界等待节点。统计只用最终 APK。对 W1、W2A、W32 做了临时 snap 目视检查。
- OnePlus PKR110，Android 16，Google WebView 158.0.8127.92，虚拟屏 1264×2780。正式 0.73.0 / 52 / 76，安装包 SHA-256 `98a8e122ccc5d2dc19358407d2ac0420c07bbd3d74cb7a2f2c0b6cd2b5a387dc` 与[上次清单核验](act-sibling-order-fallback.md)一致。只覆盖测试 APK，设备端和主机 SHA-256 均为 `847fe6d8e3977cd0dba2dc26e4d1533c76ed678fccd831769f1770ff8c63099c`。

## 3. 实测步骤

Windows PowerShell、Android SDK 37、JDK 17、Python 3.14。先核对唯一 OnePlus 及其已有 18881→18880、18883→18882 转发，确认 /health 和 status 可开始。测试子进程通过环境变量 PROBE_SERIAL 取得已核对的设备，MU_LAYERS_TEMP 只在进程环境中承接 AGENTS.md 第 26 条对应密钥（用户级优先）。使用第一条转发访问 HTTP。无密钥参数和配置文件。

```powershell
adb devices -l
adb forward --list
adb shell dumpsys webviewupdate
pwsh -NoProfile -File scripts/build-probe.ps1 -Isolated
adb -s $serial install --no-incremental -r android-control/build-probe/test-target/probe.apk
python android-control/test-target/achievement_cases.py W1 W2A W2B W2C W2D W2E W2F W2G
python android-control/test-target/achievement_cases.py B1 B2 B3 B4 B5 B6 B7 W31 W32 W33
python android-control/test-target/achievement_cases.py N1 N2 N3 N4 N5 D1 D2 D3 D4 D5 D6 D7 D8
python android-control/test-target/achievement_cases.py B6-rows D6
python android-control/test-target/achievement_cases.py placement
black --check android-control/test-target/achievement_cases.py
git diff --cached --check
```

各组会话 end 均 executed，最后 can_start=true。B6 首次取交界处有两个候选，补测分别指定上下行。D6 第一次立即观察、补测约 120ms 后观察均尚无面板滚动目标，另起一次在 400ms 后取稳定目标。最终驱动默认包含上下行和 D6 稳定对照，无须重复补测。placement 单独运行。只改探针与测试驱动，按验证边界未重跑无变动的 Go 全量、重建控制 APK 或替换主机探针。

## 4. 正常渲染结果

31 个场景编号（包含相同布局对照），主矩阵 88 次 act。73 次正向请求中 70 次达到预期、3 次拒绝。15 次反向或过期请求中 4 次拒绝且无触摸、7 次有触摸但没有记录到业务效果、4 次触发错误动作。不能把无效果计为正确拒绝。四次目标不唯一或未公开的观察未调用 act，另有 placement 4 次操作独立列出。

| 组别 | 正向结果 | 反向与限制 |
| --- | --- | --- |
| W1 | 两轮打开、点击不展示、关闭后滚动共 5 次均成功，列表移动 694px | 正常可点行，未固定绘制值 |
| W2A–G | 每组不展示 ref、中心坐标、展示 ref，18/21 成功。A 末尾追加、B 预渲染、D 列表内、E showModal、F ARIA dialog、G 隔离背景均三次正确。C 前置时两个 ref 报 no_safe_point / blocked，中心报 ambiguous_point | A、C、D 的背景滚动请求均触及遮罩，列表未动 |
| B1–7 | 静态文字、可滚动列表、整行按钮、独立详情、复选框、两行交界、输入框，21/21 成功。B2 复用 W2A 的列表布局，不能当成独立框架 | B2 遮罩吸收滑动。B3 请求背景行触发不展示。B4、B7 请求背景按钮或输入框均点击遮罩并关闭。B5 复选框被 blocked。B6 两行分别触及卡片空白，无按钮效果 |
| W31–33 | 前景面板滚动 308px，选稀有并确定、另选极稀有再重置确定，6/6 正确，确认结果条目数缩小或恢复 48 | 背景滚动触及遮罩，列表不动 |
| N1–5 | 原生 Dialog、同窗覆盖、PopupWindow、WebView 加原生 Dialog、WebView 加原生覆盖，15/15 正确 | N2 背景行 blocked。N3 未找到可选背景条目，不记为引擎拒绝 |
| D1–8 | 淡入后、背景加载、倒计时、面板稳定后、同文案重建 5/5 正确 | D4 关闭、D5 换弹窗后原 ref 均 target_changed / target_missing。D8 列表观察后插入弹窗，旧背景 ref 触发不展示。D6 未取得动画中派发证据 |

### 几何与实际命中

- 用户现场列表 [0,294,1264,2780]，不展示 [647,1498,1071,1641]。W2A 与 B2 的公开列表 [0,290,1264,2780]，不展示 [644,1494,1071,1641]，实际页面报告落点约 (857,1568)，目标与现场接近。原生对照按钮边界与现场相同。
- B3 与 D8 背景行 [0,1445,1264,1690]，页面报告接触约 (632,1568)，位于按钮公开矩形间隙，随后 hide 和 close 均加一。不能用公开矩形反推浏览器最终点击目标。B4 与 B7 背景控件 [840,1508,1211,1631]，实际接触约 (1141,1570)，落到遮罩，mask 和 close 各加一。没有误写入。
- placement 单独验证真实打开流程。两次打开均成功，A 的不展示命中，C 的不展示被拒。没有保留原始窗口与 DrawingOrder，未直接核验引擎认为的拥有者。W2C 中心在引擎侧被拒，未绕开引擎另做物理点击。拒绝依据为页面设计、画面和控件状态，不能声称已在 C 独立证明物理可达性。

## 5. 人为降级与压力组（单列）

同一测试包复用 [LayerActivity](../../android-control/test-target/app/src/main/java/com/mobileuse/probe/LayerActivity.java)，按[上版临时驱动口径](act-sibling-order-fallback.md)执行，均传 equal_order=true，人工设置绘制值 1。未将明确顺序夹具混入此组。

```powershell
python build/sibling_live.py 52 unordered:Fab unordered:point unordered:Row overlay:Accept overlay:Behind flip:point long:Front long:point scroll:Front scroll:point swipe:Front gesture:double gesture:pinch gesture_flip:double blocked:pinch text:Editor text:point wrong_focus:point after_write:Editor reverse_order:point
```

20 例中 16 例符合预期，3 例计划外误触，另 1 例为刻意提高背景 Z 的反例，也发生误触。overlay:Behind 触发 Accept 一次，flip 点击 Row 一次，gesture_flip 触发背景两次点击，reverse_order 点击 Row 一次。双击按一个请求计。与正常渲染组的操作分布不同，不比较百分比。

## 6. 结论与未覆盖项

正常渲染也会发生错误效果，尤其是遮罩未作为独立可交互阻塞物公开、或观察后才插入弹层的情形。现有证据不支持一律收紧同能力近似尺寸对象。更有针对性的研究方向是全屏遮罩与局部按钮的实际接收范围、旧背景 ref 的派发前重验，以及 DOM 顺序与视觉层级相反的场景。此次仅取证，没有改变准入判据。未测商业 App、其他 ROM 或其他 WebView 版本，未确认用户当时的 DOM 结构。

## 7. 使用取舍（2026-12-17）

经讨论，维持 0.73.0 的七类触摸动作判据，按原实测 APK 发布。暂不增加统一覆盖率门槛、模态区域识别或额外截图重验。优先保障人能清楚识别的前景目标可操作，保留对被覆盖背景目标及派发前新增遮挡的保护。人为抹去区别证据的翻层场景保留为压力对照，不据此收紧所有正常操作。

- **前景可操作性**。正常渲染的 73 次正向请求中，70 次达到预期，未记录到错误对象效果。3 次拒绝集中在 W2C。与原始报告几何接近的 W2A、B2 均能直接点按。全局收紧可能重新引入误拒，也不能直接解决遮罩吸收输入的问题。
- **背景误选**。用户反馈中，部分弹窗只暴露前景；侧栏与首页共存时，增量观察突出新增侧栏控件，调用方更容易聚焦当前意图。该经验不保证低误触率。完整观察仍可能保留背景，delta 也不授予或撤销执行资格。B3、B4、B7 是主动指定背景的反向实验，不能把它们与日常正向请求混算。
- **观察后界面变化**。D4、D5 的原目标失效时，重验已用 `target_changed` 拒绝。D8 中旧目标仍存在，新增弹窗截获了点击，调用方尚未看到新 delta。这是接受的残余风险，不能宣称重验已覆盖所有新遮挡。

若日常使用中反复出现明确前景被拒、选择前景却命中其他对象，或旧目标因新弹层而误触，优先按当时的界面与事件证据重新分诊。此次决定不改变零误触验收的历史结果。
