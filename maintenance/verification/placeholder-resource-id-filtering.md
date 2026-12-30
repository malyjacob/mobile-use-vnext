# 混淆占位资源名扩展过滤与全链路锚点排除验证

不涉及实机（仅离线实现、单测与构建，暂不发版上机）。2026-12-31，分诊为规范取值与作用层级扩展（取舍类；经用户讨论确认口径 B + 层级 2，并由用户指定跳过书面提案）。基线提交 `183e4d847f2b4f3b48d9a35d09f8a7d28c5d30b3`，环境 Windows amd64、PowerShell 7.6.6、Go 1.27.1、`GOEXPERIMENT=jsonv2`。修复提交：本记录所在提交。

## 1. 现象与触发条件

- 启用 Android AAPT2 `--collapse-resource-names` / R8 资源混淆的应用在无障碍节点上大量上报 `0_resource_name_obfuscated` 等含 `obfuscated` 的资源占位名。
- 公开树、compact 树与 `inspect` 详情仍输出无信息量的 `resource="0_resource_name_obfuscated"`；同源占位名同时阻断重复短文本/循环数字的装饰折叠，并在 `observation` 原始匹配键与 `engine` 各类资源锚点逻辑中被当作有效资源 ID 使用（引发无标签节点跨父复用 ref、换文案节点走 `sourceResource` 错配 ref、历史补号/列表行推断/动作复验与重锚误信占位 ID 等风险）。

## 2. 复现用例位置与先红结果

新增用例位于：
- [internal/observation/placeholder_resource_test.go](../../internal/observation/placeholder_resource_test.go)：`TestPlaceholderResourceWideCoverageAndRawKey`、`TestPlaceholderResourceDecorationFolding`、`TestPlaceholderResourceContinuityBlocksCrossPageReuse`、`TestPlaceholderResourceTapRowDoesNotInferFromObfuscatedID`。
- [internal/engine/placeholder_resource_test.go](../../internal/engine/placeholder_resource_test.go)：`TestPlaceholderResourceTextAnchorsAndPhysicalTarget`、`TestPlaceholderResourceRevalidationAndSnapStrict`、`TestPlaceholderResourceRebindAndDiagnostics`。

修改生产代码前执行：

```powershell
$env:GOEXPERIMENT='jsonv2'; go test -v ./internal/observation ./internal/engine -run '^TestPlaceholderResource' -count=1
```

修复前均先红失败（退出码 1）：
- `observation` 侧：`0_resource_name_obfuscated` 与 `app:id/obfuscated_title` 未被省略，`obfuscated` / `id/OBFUSCATED` 在原始 `signature()` 中仍保留 `hasRes=true`；带占位 ID 的 10 项重复文本折叠结果为 `0`；跨父无标签按钮、同父换文案按钮、跨父无描述输入框与历史补号均错复用了旧 ref `n3`；`TapRow` 误判为 `inferred_R`。
- `engine` 侧：`stableTextAnchor` 误选占位资源而非回退 `description`；`bindFocusedTextAtPoint` 跨 800px 强匹配异地编辑框；`nearestParentResourceAnchor` 选中混淆父节点；`tier4UniqueResource`、`sameNonEmptyResourceCoverage`、`independentTargetContent`、`verifySnapContent` 均放行唯一占位节点；`gestureContent` 误判显著内容；`container_rebind`（2a/2b/T1 纯图标）、`text_rebind` 父锚、`scroll_rebind` Stage 1 均误绑；`rectCandidateSemanticScore` 误得 `2` 分。
- 同期反例（包名含 `obfuscated` 的 `com.obfuscated.app:id/normal_btn`、非 ASCII `obfuſcated`、`app:id/btn_ok` 与 `textTargetOf` 保留底层原始 `ResourceID`）保持通过。

## 3. 根因

- `internal/observation/decoration.go:20-36` 原 `placeholderResource` 仅对最后一个 `/` 后短名做 ASCII 忽略大小写精确等于 `"obfuscated"`，遗漏 `0_resource_name_obfuscated` 及其他含 `obfuscated` 的短名变体。
- `internal/observation/match.go:99-102` 的原始 `signature()` 保留占位 `ResourceID` 并置 `hasRes=true`，连带影响 `hasIdentity`、`eligibleForGlobalExact`、`sourceResource`、`isInputAnchorEligible` 与 `history.go:48`。
- `internal/observation/tap_geometry.go:95-102` 与 `internal/engine` 多处资源锚点（`act.go:2981, 3167`、`text_submit.go:529, 549`、`text_focus_binding.go:226, 239`、`act_revalidation_policy.go:950-980, 1267, 1312, 1543`、`act_rebind.go:334, 425, 705, 852, 1023, 1053, 1137, 1374, 1408, 1471`、`scroll_rebind.go:235, 258, 353`、`act_rejection_diagnostics.go:441-448, 743-747`、`snap_content.go:240`、`settle_gesture.go:611`）均直接以 `ResourceSet && ResourceID != ""` 判定有效资源，未排除混淆占位 ID。

## 4. 修复提交与改动边界

- **修复提交**：本记录所在提交（跳过书面提案：经用户讨论确认口径 B + 层级 2 并明确指定跳过提案）。
- **核心改动**：
  - `internal/observation/decoration.go` 导出统一判据 `IsPlaceholderResourceID`（最后 `/` 后完整短名，无 `/` 取全名，按 ASCII 忽略大小写包含 `obfuscated`）与 `EffectiveResourceID`，贯通 `build.go`、`match.go`（公开键与原始键，连带 `history.go`）、`decoration.go` 与 `tap_geometry.go`。
  - `internal/engine` 在 `act.go` 封装 `effectiveResourceID`/`isPlaceholderResourceID` 并接入上述全部 9 份引擎文件的资源锚点、重锚、排序与手势内容判定；同步更新 `decoration_test.go:91-101` 与 `act_rebind_dynamic_test.go:369-374`（后者改用真实非混淆模板 ID `pkg:id/card_icon`，混淆纯图标拒绝由新测试覆盖）。
  - 同步更新 `docs/interface.md`、`docs/architecture.md`、`docs/mcp.md`、`docs/integration.md`。
- **刻意保持不变的边界**：
  - `Capture.Nodes[].ResourceID` 原始采集字段不变；`textTargetOf` 仍向底层 Android RPC 透传原始 `ResourceID`；`identityOf`（L1 判稳哈希）、`structureKeyOf`/`sameTextSourcePresence`/`snapCandidate`/`ref_overlap`/`transparentWrapper` 等严格差异比对路径保留原值；`/api/*` 请求响应字段、错误码与 `release/versions.json`（`0.110.0` / 契约 `80` / `versionCode 116`）不变。
- **文档审计结论**：独立只读文档审计首检指出 4 处 `docs/interface.md` 与 `docs/architecture.md` 精度漂移（Tier 4/5 E2/E3 非占位口径、手势收敛内容判定与“文本聚焦与写后绑定”统一、`container_rebind` `Attempted=true` 判据、`text_rebind` 表格摘要），全部采纳修正后经原审计者复检返回 `CLEAN`（4 份文档一致、本地链接与锚点 0 断链）。
- **实际执行命令与真实结果（均已通过，离线单测/构建）**：
  - 定向回归：
    ```powershell
    $env:GOEXPERIMENT='jsonv2'; go test -v ./internal/observation -run '^Test(PlaceholderResource|Decoration|TapRows)' -count=1; go test -v ./internal/engine -run '^Test(PlaceholderResource|ActRebindIntraSubtree|ActRebindT1)' -count=1
    ```
    结果：`internal/observation` `ok`（1.674s），`internal/engine` `ok`（1.444s），全部先红用例转绿。
  - 代码与文档收敛后集中全量验证：
    ```powershell
    ./scripts/test-nonengine.ps1
    ./scripts/test-engine.ps1
    $env:GOEXPERIMENT='jsonv2'; $env:GOOS='linux'; $env:GOARCH='arm64'; $env:CGO_ENABLED='0'; go build ./...
    ```
    结果：非引擎 21 包全部通过（含 3 个无测试文件包）；`internal/engine` 1,282 个顶层用例、16 个互斥分组全部 `ok`（墙钟 82.6s）；`linux/arm64` 交叉编译退出码 `0`。

## 5. 同类核查结论

全量检索 `internal/observation/`、`internal/device/` 与 `internal/engine/` 全部非测试源码中的 `ResourceID` / `ResourceSet` 消费点：
- 全部公开投影、保号匹配、历史补号、装饰折叠、列表行点击推断、文本聚焦与写后重绑、父容器锚点、Tier 4/5 E2/E3、重锚（`text_rebind`/`container_rebind`/`scroll_rebind`）、严格截图 `tier4UniqueResource`、拒绝候选语义排序及手势收敛内容显著性判定均已统一经 `EffectiveResourceID` / `IsPlaceholderResourceID` 排除混淆占位 ID。
- 其余消费点经逐一核查均属原始数据定义（`internal/device/types.go`）、物理设备 RPC 目标构造（`act.go:3212` `textTargetOf`）、滚动条名称识别（`settle_gesture.go:702`）或原始结构/变更对比（`identity.go`、`settle.go`、`snap_strict.go`、`ref_overlap.go`、`scroll.go` 的 `contentKeyOf`/`structuralKeyOf`、`act_revalidation_policy.go` 的 `optionalStringOf`/`transparentWrapper`、`act.go` 的 `sameTextSourcePresence`），不会把占位 ID 升格为正向锚点，确认保持原状。

## 6. 未覆盖项与原因

- **未执行实机部署、发版清单核验与真机业务 App（如小红书）闭环验证**：按用户当次明确范围暂不发版上机，待后续发布窗口统一构建与实机验证。
- **未修改 `android-control/test-target`**：Android XML 资源名语法不允许以数字 `0_` 开头，既有 `R.id.obfuscated` 仍命中新判据；跨形态边界（含 `0_resource_name_obfuscated`、任意子串、包名负例与非 ASCII 负例）已由离线单测覆盖。
