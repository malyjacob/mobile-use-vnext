# 小黑盒点赞区的触摸绑定、无障碍动作与引擎回放

2026-12-19，续[首次排查](xiaoheihe-a11y-attribute-investigation.md)。本次只做调查。保留手机原 APK，未修改产品代码，未开启维护端点，未向帖子派发输入。

## 1. 分诊

**小黑盒 1.3.375 的图文帖子页把点赞手势绑在外层 `RelativeLayout` 的触摸监听器上。实机上外层、内层、图标和数字都没有公开点击能力。**
收藏和评论使用点击监听器，外层同时具有 `clickable=true` 和 `ACTION_CLICK`。三项的数字本身都是普通文本。真正的差别在父容器。

本次逐层核对了 Android 无障碍节点、XML、Go 原始节点、完整公开树和 ref 静态判定，未发现已暴露的点击能力丢失。
数字没有可承接点击的祖先或合格的同位置节点，现行规则下应返回 `unsupported_node_action / no_interactive_ancestor`。
要让 ref 在缺少这些信号时仍能发起输入，涉及[输入契约](../../docs/interface.md)的取舍。补读动作表、按类名改角色或让压缩生效，均不能为本例提供缺失的点击证据。

另有三项独立发现。压缩开关在本机被覆盖，已实测。窗口元数据缺失会被错写为主屏，已用合成数据复现，触发条件比首次记录描述的窄。只通过动作表声明点击的节点存在采集盲区，本页样本中没有这类节点。三项均未改动。

## 2. 样本与基线

- 仓库 `b82b0a08e18a205d94f921770961d8d8da8b656b`。实装普通版 `com.mobileuse.vnext` 0.81.0，versionCode 85，契约 58，`maintenance_evidence=false`。`build/release/manifest.json` 指向 `310dcc3eb52a17defd3a2bb03ce7dbf9c22c88a9`，`git diff 310dcc3..b82b0a0 --stat` 仅含 5 份文档。
- OnePlus PKR110，Android 16 / API 36，1264 × 2780。目标 `com.max.xiaoheihe` 1.3.375，versionCode 1038，`PicturePostPageActivity`。本次 task 2344，主屏 0，借入后虚拟屏 874。
- 用 `adb devices -l`、`adb forward --list`、`adb -t 8 shell dumpsys package <包名>`、`pm path`、`sha256sum`、`Get-FileHash` 和清单交叉核对。8 是当时的 transport ID，复查时需重新定位设备。

| 输入 | SHA-256 |
| --- | --- |
| 手机控制 APK、清单 APK 摘要、本地发行 APK 及 `android-control/build/control.apk` 一致 | `099aa425a2b273cad2d18b99ae564211b637ce861d26d834e2153903023dae8c` |
| 手机与本地 `third_party/uiautomator/u2.jar` 一致 | `28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3` |
| 小黑盒安装包 `base.apk` | `2e781d70f0722faa16d2132ee7c156dd1b4e1af5396a008a57419c007e09e6b4` |

### 历史事故与本次页面

- 核对本地忽略目录中的会话和原工具记录。旧 task 2341 的 `O6742_98` 上，`P3209_104` 对 `n162` 的 ref 点击返回 `target_actions=[]`、`target_center=[875,2685]`。`status(P3209_104)` 仍可确认 `admission / not_executed`。旧 `O6742_98` 至 `O6742_100` 已无法通过 `inspect` 取回。
- 历史 `O6742_99` 的 `inspect` 给出数字矩形 `[835,2664,915,2706]`。`P3209_106` 实际发出的坐标为 **(875,2643)**，比数字中心高 42 px，在数字矩形之外。随后 `O6742_100` 记录该数字加一。历史记录不能证明点数字中心也会生效。
- 本次主屏外层中心恰为 (875,2643)，落在图标内，数字中心为 (875,2685)。本次借入后这组控件下移 56 px。历史、主屏探针和虚拟屏观察分属不同采集，不能拼为同帧或沿用旧坐标。

## 3. App 如何接收触摸

主屏用 `adb -t 8 shell dumpsys activity top` 限定当前 Activity、可见且面积非零的 `vg_right_buttons` 分支。
点赞外层和 `vg_content` 的 View 标记均为 `V.E......`，`ShineButton` 和 `AppCompatTextView` 均为 `V.ED.....`。收藏、评论外层均为 `VFE...C..`。隐藏的动画占位未计入。

用 `adb pull <base.apk 路径> <临时目录>`、`aapt2 dump resources`、`aapt2 dump xmltree` 和 `dexdump -d` 核对安装包内对应的布局与监听器。下表为该版本的 DEX 文件字节偏移，仅用于定位。没有读取 App 私有数据。

| 位置 | 核对结果 |
| --- | --- |
| `item_bottom_editor_lottie_button`，资源 `0x7f0d0259`，`res/ust.xml`。`classes6.dex` 的 `hg.ve.d`、`hg.ve.b`（`0x752058`） | 42 × 36 dp 的 `RelativeLayout` 根包含 `vg_content`、`shine_button`、`text` 及两个动画占位。绑定类返回该根。 |
| `classes18.dex`，`PicturePostPageActivity.l1`（`0x190d74`、`0x190d88`），`BasePostPageActivity.a4`（`0x18b180`、`0x18b18a`、`0x18b1ba`），`PicturePostPageActivity.R5`（`0x19082e`） | 页面初始化底栏，将 `BasePostPageActivity$j` 传入 `setLikeTouchListener`。收藏、评论分别走 `setCollectOnClickListener`、`setCommentOnClickListener`。 |
| `classes14.dex`，`BottomEditorBarPostPageImpl.B0`（`0x253452`、`0x25345a`、`0x25348e`、`0x25349e`），`setLikeTouchListener`（`0x25501a`、`0x255026`、`0x25502c`） | `p1` 持有上述布局绑定。setter 对 `p1.b()` 返回的外层调用 `View.setOnTouchListener` 并保存监听器，初始化路径也会绑定它。收藏、评论在 `0x254432`、`0x2547da` 对各自的 `LinearLayout` 调用 `View.setOnClickListener`。 |
| `classes18.dex`，`BasePostPageActivity$j.onTouch`（`0x185f2e`、`0x186052`、`0x186188`、`0x186192`、`0x186252`） | 按 `MotionEvent` 的按下、抬起、取消分支处理，含计时和状态判断，可调用 `p2` 和 `setLikeBtnCheckState`，普通路径消费事件。 |

Android 16 的 [View.setOnTouchListener](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/core/java/android/view/View.java#8366) 保存监听器，[触摸分发](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/core/java/android/view/View.java#16632) 可在启用的 View 上调用它。
[setOnClickListener](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/core/java/android/view/View.java#7874) 会设置可点击标志。[默认无障碍初始化](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/core/java/android/view/View.java#11516) 在可点击且启用时加入 `ACTION_CLICK`。
[重要性判定](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/core/java/android/view/View.java#15733) 还考虑[触摸等监听器](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/core/java/android/view/View.java#15907)，所以外层可以重要且没有点击动作。

这条静态绑定链与实机布局和动作表吻合。未动态追踪监听器、验证历史事件的实际接收者或排除运行期替换逻辑。

## 4. 同一次 Java 遍历中直接读取无障碍动作

[维护采证](../../docs/maintenance-evidence.md)的最早可导出材料是经过过滤的 XML，不能还原节点的原始动作表。此次保留普通 APK，在仓库外编译一次性 Java 探针。

1. 复制 [ShizukuHierarchyDumper.java](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java)，在副本中记录服务标志、可见性和空子节点数，在 `AndroidNodeAdapter.attributes` 返回前读取**同一个** `AccessibilityNodeInfo`，按 XML 遍历序号和窗口 ID 对齐。沿用原序列化器。另用手机 APK 中原版 Dumper 取一份对照。
2. JDK 17，`javac --release 8 -encoding UTF-8`，编译依赖为 Android 37.0 的 `android.jar` 与本地 `android-control/build/work/classes.jar`。`jar --create` 后用 Build Tools 36.0.0 的 `d8 --min-api 36` 生成临时 DEX。通过 `adb push` 和 `app_process` 加载探针、实装 APK 与固定 u2。先在手机构造 `clickable=false` 但含动作 16 的节点，探针成功识别，文字遮蔽自检通过。
3. 确认无活动会话，核对空闲 u2 的父进程、UID 和入口类后，仅向对应子进程发送 TERM。首次在 `UiDevice.getInstance` 初始化失败，0 帧，受管进程重建。再次操作时按正式路径在主线程初始化，并确认旧进程退出及 `dumpsys accessibility` 中占用释放。成功在同一连接串行取得 5 份带旁证的样本和 1 份原版对照。两项前提都做了调整，无法单独归因首次失败。
4. 主屏调用 `dumpWindowHierarchyForDisplay(compressed, 50, 0)`。在手机端将 XML 中非空文字、描述、提示、文本来源和显示标识等替换为帧内等值占位符。动作仅记 ID 和有标签的数量，不取业务正文。独立采样与正式 HTTP 观察没有共用 O。

### 4.1 点击相关事实

[Android 动作列表](https://developer.android.com/reference/android/view/accessibility/AccessibilityNodeInfo#getActionList())中的 ID 按实测列出。下表取常规请求，矩形均为主屏像素。所有行均可见、启用。

| 控件 | 无障碍类名 / 位置 | clickable | important | 动作 ID |
| --- | --- | --- | --- | --- |
| 点赞外层 | `RelativeLayout [802,2580,949,2706]` | 否 | 是 | 4, 8, 64, 16908342 |
| 点赞内层 | `LinearLayout`，与外层同矩形 | 否 | 否 | 4, 8, 64, 16908342 |
| 点赞图标 | `ImageView [837,2580,914,2657]` | 否 | 否 | 4, 8, 64, 16908342 |
| 点赞数字 | `TextView [845,2664,905,2706]` | 否 | 是 | 4, 8, 64, 256, 512, 131072, 16908342 |
| 收藏外层 | `LinearLayout [949,2580,1096,2706]` | 是 | 是 | 1, 4, 8, **16**, 64, 16908342 |
| 评论外层 | `LinearLayout [1096,2580,1243,2706]` | 是 | 是 | 1, 4, 8, **16**, 64, 16908342 |
| 收藏、评论数字 | 各自的 `TextView` | 否 | 是 | 与点赞数字相同 |

- 点赞四节点的动作包括选择、清除选择、无障碍焦点、滚动到可见位置，数字还支持文本移动和选择。四者及数字的 19 个原始祖先中均未见点击 16、长按 32 或上下文点击 16908348。四者均无长按、上下文点击、可聚焦标志，也未见触摸委托区域、可点击文本 span 或名称含 `roleDescription` 的 extras 键。
- 常规样本的 80 个 App 节点中 30 个标记为重要，其中 17 个没有点击动作，含 10 个 `TextView`。重要性不足以单独判断可点击。App 节点中无触摸委托区域，动作标签数为 0。
- 常规遍历直接跳过 20 个 App 不可见子节点，其中 6 个与粗筛区域 `[802,2400,949,2780]` 相交，6 个均无点击标志和动作 16。未递归检查已剪掉的隐藏子树。未读到空子节点。显示前后证据有效，窗口清单有 3 项。
- 常规样本的 App 节点最大深度为 23（原始窗口根为 0），低于深度上限 50，未见截断。数字与其 19 个原始祖先同屏、同窗口，逐个读取时均有窗口元数据。19 个祖先的 `clickable`、`long-clickable`、`editable` 与 `scrollable` 均为 false，无法提供[交互祖先需要的动作](../../internal/engine/tap_scope.go#L538)。

### 4.2 压缩请求与实际生效值

[FLAG_INCLUDE_NOT_IMPORTANT_VIEWS](https://developer.android.com/reference/android/accessibilityservice/AccessibilityServiceInfo#FLAG_INCLUDE_NOT_IMPORTANT_VIEWS) 为 `0x02`，置位时包括不重要的 View。`0x40` 为读取交互窗口。表中 flags 为十六进制，依次取自设置前、wrapper 设置后、`waitForIdle` 后、`requireUiAutomation` 后、取根前、遍历结束时。同步组先额外调用 `UiDevice.setCompressedLayoutHierarchy`。第 3 至 5 组在取根前调用 `clearCache()`，均返回 true。

| 组别 | 请求 | flags 序列 | XML 全部 / App 节点 | App clickable / 动作 16 / 公开 tap |
| --- | --- | --- | --- | --- |
| 1 常规、2 重复 | wrapper true | `10052/10050/10052/10052/10052/10052` | 各 131 / 80 | 各 13 / 13 / 13 |
| 3 关闭 | wrapper false | `10052/10052/10052/10052/10052/10052` | 131 / 80 | 13 / 13 / 13 |
| 4 同步开启 | 两处 true | `10052/10050/10050/10050/10050/10050` | 50 / 30 | 13 / 13 / 13 |
| 5 同步关闭 | 两处 false | `10050/10052/10052/10052/10052/10052` | 131 / 80 | 13 / 13 / 13 |
| 6 原版 Dumper | wrapper true | 仅取结束值 `10052` | 131 / 80 | 13 / 未旁读 / 13 |

[device.go:632](../../internal/android/device.go#L632) 请求压缩，[Dumper:128–130](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L128) 只设置 wrapper。
固定制品的 `classes2.dex` 中，wrapper 的 setter（`0x021794`）清除 `0x02`，但 `UiDevice` 初始化（`0x011b8c`）令 `mCompressed=false`、缓存为 -1。`getUiAutomation`（`0x010834`）在标志与缓存不一致时按自身状态重写。`UiDevice` 自己的 setter（`0x0120e0`）才同时更新该状态并使缓存失效。实测常规组在 **`waitForIdle` 返回时**已重新置位。

除第 4 组外，另五组脱敏后的 XML 逐字节相同。真正压缩后少了 50 个 App 节点，点赞内层和图标消失，外层和数字仍在，数字的原始祖先减至 3 个，依然没有点击动作。此页面的结果不能推及其他 App。

## 5. 从 XML 到 ref 拒绝的离线复核

Windows Go 1.27.1，`GOEXPERIMENT=jsonv2`。用仓库外临时 overlay 让测试访问包内入口。前台包和显示尺寸由夹具指定，XML 里一个脱敏的 `text-source` 改为格式合法的虚构句柄，未执行输入或回读。实际命令如下，省略临时路径。测试名属于临时夹具，仓库没有新增这些测试。

```text
go test -overlay <overlay.json> ./internal/engine -run '^TestHb(Replay|MissingMetaControl)$' -count=1 -v
go test -overlay <overlay.json> ./internal/engine -run '^TestHbAdapterChain$' -count=1 -v
go test -overlay <overlay.json> ./internal/engine -run '^TestHbPointScope$' -count=1 -v
```

上述 Go 测试共 21 个子用例通过（8 + 3、8、2）。首次编译时临时桥接文件名带 `_android.go` 后缀，被 Windows 排除，改名后通过编译。Go 构建缓存访问受限时，经授权执行完成。未运行全量回归。

- **逐节点对账**。5 次带旁证的遍历共 350 条 App 节点样本（4 × 80 + 30，同一页面重复测量）。将探针读取的 clickable、longClickable、scrollable、checkable、checked、enabled、focused、selected、password、editable、focusable、visibleToUser 与 XML 对齐，12 项无差异。前 10 项与 [Go 原始节点](../../internal/android/hierarchy.go#L377)一致。所有样本的 `isClickable` 均与动作 16 的有无一致。每份样本的 13 个可点击原始节点都有公开 `tap`。
- **完整树与阅读树**。经 `parseHierarchyFrame → connectDisplayWindows → stampCapture → observation.NewBuilder().Build` 生成完整投影，再用 `ProjectCompactTree` 构造阅读树。常规完整树含外层、内层、图标和数字。[角色分类](../../internal/observation/build.go#L354)和[动作生成](../../internal/observation/build.go#L531)分别处理。`compact` [省略无动作包装和图标、提升按钮标签](../../internal/observation/read.go#L202)后，点赞项只显示数字，收藏和评论显示按钮。
- **静态判定**。调用 [staticActContentCheckWithTap](../../internal/engine/act.go#L625)，未认领 O 或派发命令。6 份样本中的点赞数字均找不到[交互祖先](../../internal/engine/tap_scope.go#L1213)和符合[同位置判据](../../internal/engine/act_target_shared.go#L588)的可点击目标，均在[拒绝分支](../../internal/engine/tap_scope.go#L2791)得到 `no_interactive_ancestor` 及中心 [875,2685]。外层、内层和图标在存在时也被拒绝。收藏、评论的外层可直接规划，数字可提升到各自的外层。
- **单变量对照**。在常规 XML 的副本里只将点赞外层类名改为 `android.widget.Button`，仍拒绝。只把外层 `clickable` 改为 true，公开 tap 从 13 增至 14，compact 显示按钮，完整树中的数字仍为 text，ref 已能提升到该外层。此改动仅为归因对照。
- **坐标对照**。在原版和真压缩两份副本上分别将 (875,2643)、(875,2685)、(875,2618) 作为独立坐标送入[静态坐标分支](../../internal/engine/point.go#L126)。6 次均通过，窗口已知且存在，警告数为 0。原版的静态来源提示依次指向图标、数字、图标，压缩后为外层、数字、外层。没有走实时重验、触摸分发或业务效果验证。[返回的中心](../../internal/engine/tap_scope.go#L2033)只说明几何位置。

## 6. 合成验证的两个独立问题

JDK 17 下用 `javac --release 8` 编译临时 Android 数据对象桩和 `LocalAdapter`，用 `java -cp "<桩目录>;<classes.jar>;<android.jar>" com.mobileuse.vnext.shizuku.LocalAdapter <临时目录>` 调用本地控制 App 编译产物中的 `ShizukuHierarchyDumper$AndroidNodeAdapter` 和 `ShizukuHierarchyXml.dumpHierarchy`。文本来源 frame 为空。将合成 XML 再交给 §5 的 Go 入口。这里不模拟 Android 窗口调度。

### 6.1 动作表与布尔值可以分离

保持 `clickable=false`，仅将父节点的动作表从空改为含 16，两份 XML 逐字节相同，子节点的 ref 均被拒绝。
[Dumper:531–542](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L531) 读取布尔值，[XML:466](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java#L466) 写出 `clickable`。同目录 [ShizukuTextSources:382](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuTextSources.java#L382) 查询的是文本选择动作。此对照证明链路区分不了仅动作表有点击的控件。另将父节点设为不可见，序列化后其子节点也消失。本页四节点都可见。

### 6.2 未知窗口被写成主屏

[目标屏采集](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L214)先把确认归属的活动窗口和目标屏列表中有效的窗口元数据放入缓存。[lookupWindow](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java#L78) 命中缓存即返回，未命中才读节点窗口。在 API 30 及以上，读取仍为空时 [Dumper:583](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L583) 把未知写为 0，而[序列化器](../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java#L489)本可省略空值。该适配器是此采集路径中发现的唯一这类赋值点。

构造屏 47、缓存窗口 8、可点击父节点与无动作文本子节点。根和文本属于窗口 8，故意改变父节点的窗口来源。

| 父节点条件 | 父节点窗口读取次数 | XML 与 Go 结果 |
| --- | --- | --- |
| 窗口 8，命中，桩即使被调用也只会返回空 | 0 | 屏 47，保留父节点，ref 提升成功 |
| 窗口 9，未命中，读取返回屏 47 | 1 | 屏 47，保留可点击父节点，ref 提升成功 |
| 窗口 9，未命中，读取返回空 | 1 | 显式写屏 0，父节点被过滤，文本重挂到合成根，`no_interactive_ancestor` |
| 窗口 8 的正常对照，仅在 XML 副本中省去父节点的屏属性 | 不涉及 | 继承屏 47，ref 提升成功 |

第三行使“未知窗口不得标记为屏 0”的 JVM 断言实际失败。Go 对当前输出的行为断言通过，窗口问题仍未修复。[Go 解析](../../internal/android/hierarchy.go#L324)区分显式覆盖和缺省继承，[连接根节点](../../internal/android/hierarchy.go#L458)时将断开的分支接到合成根。另造无可解析窗口的孤立根，按目标屏 0 解析时会被保留。

**更正首次记录的触发前提**。同一已缓存窗口下，不会因一次节点 `getWindow()` 读空而断父，实际不会调用它。跨窗口构造仅证明代码路径，未证明真机常见或小黑盒触发，也未验证省略字段对所有未知窗口都适用。

## 7. 普通版服务恢复与复查

探针返回 `RELEASE detached`，已断开独占连接。核对并清除手机上的两份临时 DEX，受管 u2 重建。保留控制 APK 和控制服务。MCP 插件调用 `start` 受宿主审批策略阻止，未送达引擎。经用户授权，用同一引擎的正式 HTTP API 完成以下闭环。

先核对 OnePlus 的 ADB 转发归属（本机 18881 到手机 18880，18883 到 18882）。通过 `Invoke-RestMethod` 访问 18881 的 `POST /api/<tool>`，鉴权只在进程内使用对应设备环境变量。未改动转发或配对。

| 步骤 | 实际结果 |
| --- | --- |
| `status`、`start` | `can_start=true`，`P6742_18 / O6742_182`，虚拟屏 874 |
| `app list scope=primary`、`app claim` | `P6742_19` 找到主屏 task 2344，`P6742_20 / O6742_183` 借入成功 |
| `inspect` | 详细 71 节点，compact 22 节点。点赞 `n36` 至 `n39` 均无公开动作，数字 `n39 [845,2720,905,2762]` 的 19 个祖先均无 tap。收藏 `n40`、评论 `n43` 有 tap，compact 为 button。 |
| `app handoff restore_foreground=true` | `P6742_21 / O6742_184`，屏 0，`state_preserved=true`，前台恢复 confirmed |
| `end` 及 MCP `status(P6742_22)` | 从 pending 到 complete，exec、tasks、display 均 confirmed，recents 为 not_applicable。MCP `status({})` 再次返回 `can_start=true`，ADB 复核主屏焦点为原任务。 |

MCP 还可读取首次复现 `O6742_180` 与本次 `O6742_183`。去除文字后 71 行详细结构相同，文字有变化。本次没有发出 `act`。本次 ref 拒绝来自离线回放，实机拒绝来自历史记录。MCP 插件的 `start` 仍未验证成功。

此前[贴吧两例](observation-evidence-export.md)的证据起于 XML，只能支持各自的 XML 到投影结论。此次没有重测贴吧，无法据此认定其监听器或上游原因相同。

调查结束后清除了仓库外的小黑盒安装包副本、提取物、探针、脱敏样本和临时夹具，复核专用临时目录已不存在。原始树、截图、账号内容和凭据均未入库。
