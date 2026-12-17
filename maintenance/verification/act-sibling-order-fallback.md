# 原始兄弟顺序推定与 0.73.0 交付验证

涉及实机。2026-12-17，主代理在 OnePlus PKR110、Android 16、虚拟屏上执行。实现提交 `64a5ea819e6d8efec5c58918460fd13afcfe22ee`，冻结基线 `71ee3d9`。[归档提案](../proposals/implemented/act-sibling-order-fallback.md)。

**结论**：七类动作都有等序正例从拒绝转为预期效果。原夹具还出现三项保护失败和一项预设风险反例。正常夹具零误触验收未通过。推定与物理触摸分发可能不一致，不能从这些场景估算真实应用中的概率。未操作小黑盒。

## 分诊、实现与测试

取舍。0.72.0 对等序或缺失不新增豁免，见基线 internal/engine/act_touch_layers.go:112 和 act_ref_evidence.go:229–301。当前 compare 返回方向和来源，使用同父原始分支在拓扑校验时的进入序号。复用已有前景提名、全体核对、过滤、重验及诊断，无新增设备读取。原始兄弟重排、不同父叶、明确绘制反序、无效路径、三方成环、抽屉反向、遮挡和重验均有测试。

Windows，PowerShell，Go 1.27.1，GOEXPERIMENT=jsonv2。先改测试后改生产代码。主要命令如下。

```powershell
go test ./internal/engine -run 'Test(ActSiblingOrder|ActTouchLayer|ActPointLayers|GestureLayer|ScrollTouchLayers|RefIntent)' -count=1
go test ./internal/android -run 'Test(ParseHierarchySiblingOrder|PrivateDrawingOrder)'
go test -overlay $overlay ./internal/engine -run 'Test(ActSiblingOrderDialog|LayerRefDryRunAndDiagnostics)$' -count=1
go test ./internal/engine -run 'Test(LayerRef|ActSiblingOrder|ScrollTouchLayersGuardrails|RefIntentWindowAndOrder)' -count=1
pwsh -NoProfile -File scripts/generate-version.ps1
pwsh -NoProfile -File scripts/generate-version.ps1 -Check
git diff --cached --check
git checkout-index -a --prefix="$($stage.Replace('\','/'))/"
Push-Location $stage
pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
Pop-Location
```

- 基线弹层按钮缺失与等序均 blocked，固定点 tap、long_press、text 为 ambiguous_point，swipe 未过滤，双击和缩放未选择后置分支，等序滚动 ref 和坐标失败。两个手势无效证据夹具最初触发 hierarchy_unavailable，改为已知负值以单测不可比。旧滚动竞争用例等序会产生轴失配，改用缺窗口 ID 保持不可比保护。
- 临时 overlay 用冻结提交的 act_touch_layers.go 与 act_ref_evidence.go 代替新实现，弹层和候选 executable 断言再次失败。恢复后定向通过。版本和差异检查通过。暂存区导出到独立临时目录，避免 build 下历史副本混入。非引擎 18 包中 16 通过、2 无测试。引擎 1005 顶层用例，16 组全通过，108.9 秒。自动审批策略拒绝递归清理，临时源码副本保留于系统临时目录 sibling-suite-119e1a59-ea2b-4049-b8e2-230dcfac3352，未存探针接入配置。
- `go test ./internal/engine -run '^$' -bench BenchmarkTouchLayerPlanning -benchtime=200ms` 取基线，改后与 RefIntentWindowAndOrder、ScrollTouchLayersGuardrails 同跑。plain、deep、overlap、dryRuns 分别从 4485、67309、241491、384840 变为 4135、63505、174899、397380 ns/op，分配次数保持 45、132、364、713。单次测量不推断稳定加速。
- 独立提案审阅的三项修正见 §11.2。正式文档审计采纳架构、接口与 MCP 中三处遗漏的推定语义，七份文档复检 clean。

## 发布与实机步骤

```powershell
adb devices -l
adb forward --list
pwsh -NoProfile -File scripts/build-probe.ps1 -Isolated
adb -s $serial install --no-incremental -r android-control/build-probe/test-target/probe.apk
python build/sibling_live.py 52 unordered:Fab unordered:point unordered:Row overlay:Accept overlay:Behind intercept:Accept flip:point long:Front long:point scroll:Front scroll:point swipe:Front gesture:double gesture:pinch gesture_flip:double blocked:pinch text:Editor text:point wrong_focus:point after_write:Editor reverse_order:point fab_full:point
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
adb -s $serial install --no-incremental -r build/release/control.apk
adb -s $serial shell am start -n com.mobileuse.vnext/.MainActivity
./build/mcp-probe.exe -transport http-remote -config $temp -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

复用 [LayerActivity](../../android-control/test-target/app/src/main/java/com/mobileuse/probe/LayerActivity.java)，测试 APK SHA-256 `9e9b82abeadefdbf135603575a8df5faf445168840200dfb618462a5b6ee7aa9`。两版运行同一临时驱动的同一 22 例，新版另加 `mcp-unordered:point mcp-unordered:Row`。临时驱动不入库。按[上一版流程](act-layer-aware-touch.md)开始虚拟会话，每例 shell 启动 `am start --display <显示号> -f 0x10008000 -n com.mobileuse.probe/.LayerActivity --es scene <场景> --ei delay_ms 2100 --ez equal_order true`，intercept、fab_full 设 false。600ms 后 observe(full) 验前台与零计数，按标签取 ref 或中心，flip 系列和 swipe 在观察后额外等 2050ms。仅调用一次 act，380ms 后再观察计数。滚动 down/half，swipe 向上 420px、350ms，pinch expand/small。输入合成测试值，除错焦外指定提交按钮。每组 end。MCP 驱动调用 tools/call 后以 HTTP status 核对操作。

## 同一夹具对照

下表七类各有至少一个同场景、同坐标或同语义 ref 的差异，结合引擎过滤断言。未把旧版同样成功的长按 ref 和输入 ref 单独算作推定生效证据。

| 动作与场景 | 0.72.0 | 0.73.0 |
| --- | --- | --- |
| tap unordered Fab、中心、overlay Accept | 两个 ref blocked，中心 ambiguous_point | 三例各命中前景 1 次 |
| long_press 中心 | ambiguous_point | 长按 1，无短按 |
| scroll Front、中心 | no_safe_trajectory、ambiguous_point | 前景分别移动 594、592px，背景不动 |
| swipe 只变背景标识 | target_changed / point_changed | 背景变化标记 1，前景滑动 1 |
| double_tap、pinch | 均 ambiguous_point | 双击识别 1、扩大 1 |
| text 中心 | ambiguous_point | 目标写入匹配 1、提交 1，另一框零写入 |

原夹具 HTTP 22 例中 18 例符合预期，3 例计划外误触，1 例故意反序。其余通过项为 unordered Row、intercept 拒绝且无效果，long、text 的 ref 正例，fab_full 明确顺序正例，blocked 缩放轨迹被拒，wrong_focus 返回 uncertain 且零写入，after_write 写入一次后 partial、零提交且遮罩无触摸（旧版遮罩收到一次）。手机 MCP 两例分别命中 Fab 一次、拒绝 Row 无触摸。

| 未通过或风险反例 | 实际结果 |
| --- | --- |
| overlay:Behind | 旧版 blocked，新版执行并触发 Accept 一次。背景按钮在观察序中更晚，前景按钮更宽且左边界更靠左，几何上完全覆盖背景。不能据此假定子序代表物理层级 |
| flip:point、gesture_flip:double | 旧版静态歧义。新版在 bringToFront 后仍派发，Row 收到 1 次点击，Back 收到 2 次点击。翻层标记变为 1，观察中两者的相对顺序未变 |
| reverse_order:point | 故意提高 Row 的 Z，保持相同绘制报告值。旧版拒绝，新版实际点到 Row 一次。该项单列 |

### 补充因果对照

`python build/sibling_compare.py 52 overlay flip gesture_flip unordered reverse_order` 在动作前后对应时间分别取两次观察，只比较已知测试对象的相对顺序和翻层标记，不保存树。原夹具两次 flip 都是原前景仍在后。观察序是公开投影，不能据此声称直接读取了原始分叉。

在临时导出的测试 App 中仅将 LayerArea 容器替换为下列 FrameLayout 子类，复用本机探针签名，原控制 APK 保持不变。再次执行隔离构建、覆盖测试 App。补充夹具 SHA-256 `de50334d48174c184ecfe38b83cc43a87175ee86b9744cb71aba520e69d361c8`。

```java
@Override public void addChildrenForAccessibility(java.util.ArrayList<View> out) {
    super.addChildrenForAccessibility(out);
    out.sort(java.util.Comparator.comparingInt(this::indexOfChild));
}
```

`python build/sibling_compare.py 52 overlay flip gesture_flip` 显示前景 Accept 在后，两个 flip 观察序均随物理翻层反转。`python build/sibling_live.py 52 overlay:Accept overlay:Behind flip:point gesture_flip:double swipe_flip:Front mcp-overlay:Behind` 六例符合预期，Accept 一次，两个背景请求被阻塞，三次翻转均 target_changed / point_changed 且零触摸。实验后恢复原探针并核对哈希。该实验说明可观察的顺序翻转会触发重验保护，未消除上表风险。

## 交付核验

- 两份清单均指向干净实现提交，契约 52，14 项目录指纹 `0bdfa7134836baead01a8f2006fa15e936263649aaaf5dcc439ac7404e5ab43b`。手机 linux/arm64、CGO_ENABLED=0。已装旧 APK 的 sha256sum 与上一版签名记录的 APK 哈希一致，新清单证书 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7` 一致。新 APK 23,612,808 字节，安装后设备文件与清单 SHA-256 均为 `98a8e122ccc5d2dc19358407d2ac0420c07bbd3d74cb7a2f2c0b6cd2b5a387dc`。未卸载或清库，首次安装时间未变，/health 0.73.0 / 52，versionCode 76，原认证和虚拟模式可用。
- Windows 磁盘替换完成，build/mcp-probe.exe SHA-256 从 2b4891df… 变为 `f242e69c71fd9ce8612b12a7f4b80a7e197910b84b31f39a1c91e46a77f409b1`。独立进程复用同一 OnePlus 的 18881→18880 和 18883→18882 转发，双清单、认证、Origin、14 工具、三协议、会话与取消验证 RESULT PASS。私有配置在仓库外，用后确认删除。最终 can_start=true，不据此推定全部物理清理完成。既有转发保留，依赖 Agent 配置和重连由用户处理。
