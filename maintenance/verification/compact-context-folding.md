# compact 纯 context 分组折叠（2026-12-28）

## 1. 现象与分诊

调用方反馈贴吧搜索结果中无边界、五态未知的包装占用输出。属于精简策略取舍。用户确认保留多子分组，直接实施并跳过提案。全部展开会丢失分组，仅缩短字段仍保留空行和单枝链。

## 2. 复现与验证

Windows amd64，Go 1.27.1。修改前 internal/observation/compact_context_test.go:32 的根孩子为 [n2 n7 n8]，预期 [n2 n8]，空包装 n7 未删除。

```powershell
$env:GOEXPERIMENT='jsonv2'; go test ./internal/observation -count=1 -run '^TestCompactContextFolding$'
$env:GOEXPERIMENT='jsonv2'; go test ./internal/observation -count=1
pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
$env:GOEXPERIMENT='jsonv2'; go test ./internal/engine -count=1 -run '^(TestBaselineSelectionUsesTextOrderWhenJSONOrderIsOpposite|TestI01EntryPathObservationContinuityAndInspect)$'
git diff --check
```

实现后观察包通过。加入 12 层模拟链与反例后，非引擎全量通过。引擎全量 16 组中 14 组通过，G2a、G2b 各一项失败。调整下述两项测试的样本后，仅定向复测这两项，均通过（2.713s）。差异检查通过，只有换行符提示。

## 3. 原因

基线 d33b20b 的 internal/observation/build.go:530 将必要的不可见祖先构造成无内容的 context 分组。internal/observation/read.go:172 的 compact 投影只拍平隐藏几何的匿名包装，未知几何的 context 不命中，保留到输出。

## 4. 实现范围

修复提交为本记录所在提交。internal/observation/read.go:385 在资源名省略的后序遍历中处理纯 context。按剩余直接孩子数删除空组、原位提升唯一孩子、保留多子分组。不重新执行文字提升或卡片合并。完整内部树、detailed、保号和动作规划不改。独立只读审计对 docs/interface.md:837 给出 clean，核对实现顺序和视图边界后采纳。

## 5. 同类核查

观察包覆盖连续折叠、裁剪后计数、兄弟顺序、已知状态和几何及标签的反例、文字 ref 保留、详细层级与双向差分编码还原。

- internal/engine/baseline_selection_integration_test.go:238 的 A 候选折叠后 JSON 559 字节、文本 364 字节，B 分别为 909 和 859。将 B 更新的被动标签长度从 740 调至 320，恢复两种排序相反的前提。
- internal/engine/observation_continuity_integration_test.go:872 的观察返回 full，无法走预期的 delta 路径。给四帧增加相同的三个稳定节点，保留原有交付、还原与历史检查断言。未修改生产选择规则。

## 6. 未覆盖项

样本调整后未重复运行全量脚本。按用户要求不实机测试、不部署、不发版。未取得贴吧原树，12 层链为合成样本，无法据此量化真实页面的 token 节省。
