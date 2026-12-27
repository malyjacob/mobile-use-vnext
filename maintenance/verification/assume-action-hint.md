# 保留 ref 的重试提示（2026-12-28）

## 1. 现象与分诊

取舍类小改动。调用方遇到 422 unsupported_node_action（no_interactive_ancestor）时，容易根据 target_center 直接改用坐标，忽略保留 ref 的选择。按用户要求直接实施，跳过讨论和提案。

## 2. 复现与验证

Windows amd64，Go 1.27.1，PowerShell 下修改前后分别运行：

```powershell
$env:GOEXPERIMENT='jsonv2'; go test ./internal/engine -run '^(TestActAssumeAction|TestActTextSubmitRefNoInteractiveAncestorAttachesTargetCenter|TestActTapNoInteractiveAncestorAttachesClippedTargetCenter)$' -count=1
```

internal/engine/assume_action_test.go 的 TestActAssumeAction 在改动前 tap 和 long_press 均因原消息只有“没有可提升的交互祖先”失败。改动后三项测试通过（3.788s），覆盖提示、原 O 新 P 重试、警告与单次派发、裁剪中心及提交按钮的排除条件。

## 3. 原因

基线 d33b20b 的 internal/engine/tap_scope.go:2887 在冒泡找不到交互祖先时构造错误，:2112 只说明失败原因。:2963 的普通 ref 入口原样返回共享规划器的错误。

## 4. 实现范围

修复提交：本记录所在提交。仅在普通点击与长按的上述分支追加 error.message，要求有明确依据判断目标自身支持动作。相比新增 details 字段，这样可直接提示调用方并保持结构化契约、默认值和派发策略不变。

## 5. 同类核查

沿 internal/engine/act.go:791 和 text_submit.go:467 核查调用链。text.submit_ref 直接调用共享规划器，虽可返回中心点，但不接受该参数，反例测试确认不提示。滚动不经过普通点击入口，摘要和其他拒绝原因不匹配该分支。

## 6. 未覆盖项

仅改引擎错误文案，按变更范围运行定向单测，未跑全量、客户端端到端测试。按用户要求未实机部署、实测或发版。
