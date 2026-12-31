# start · 建立会话

[总案](README.md) · [公共记号和优先级](contract.md)

基线定位（相对 internal/engine/）　start.go:45–108、180–318、340–420；engine.go:919–1056；recovery.go:222。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| session_exists，自身活动会话且 s 有效、可观察 | O(s) Check whether the existing session is suitable for the current task. |
| 确定属于自身，但会话尚未激活或自身引用无法证实 | S |
| session_exists，其他 Agent 占用 | S Wait for the device to become available. |
| device_busy，即使已知 b；初始化、控制首次同步、设备暂未就绪 | W |
| 主屏准入无有效显示 | U Ask the user to check the selected display mode in the control app. |
| 读取屏幕尺寸失败、创建前账本写入失败 | S |
| display_unavailable，助手准备或主屏绑定失败，尚不能归因 | S |
| display_create_failed，已证明未跨 CREATE 边界 | S |
| 创建 uncertain，原会话已结束且 cleanup=pending、可查原 P | B(p) Check the previous session's cleanup state. |
| 创建 uncertain，收尾不再推进 | S |
| 已激活，首帧因控制界面入虚屏而撤销 | U Ask the user to move the control app off the virtual display. |
| 已激活，首帧显示丢失或 stale_screen 导致会话结束 | S |
| 活动会话首帧 tree_too_large | F(s) Inspect the current screen visually. Input requires a ready observation. |
| 活动会话首帧其他树失败，含 hierarchy_unavailable | O(s) |
| 成功，含合法但未稳定的 O | — |

用户停止按 T。锁屏、模式、控制通道、账本损坏等走公共表。区分同码的尺寸读取、账本、设备断开三个出口，保留 start 的 executed + observation.failed 及创建未确认的 uncertain。不得自动复用或关闭会话、重发 CREATE、等待准入或输出 retry。跨 Agent 用例断言响应中没有对方 P。
