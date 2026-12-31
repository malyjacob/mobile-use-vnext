# snap · 单图和严格核验

[总案](README.md) · [公共记号和优先级](contract.md)

基线定位（相对 internal/engine/）　snap.go:47–165、195–257、294–306、405–445；snap_region.go:25–83；snap_strict.go:11–55、114–164；operations.go:330。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| 引用失效，节点或自由矩形依赖已丢失，存在预期自身会话 | O(s) Locate the target or region again on the current screen. |
| 全屏或预设区域引用失效，已知有自身活动会话 | R Use a valid reference from the intended active session. |
| 上述情况无自身活动入口 | S |
| 节点 content_unavailable | O(s) Locate the current target again before capturing it. |
| node_not_found | R Use a node ref from the referenced observation. |
| invalid_coordinates | R Choose a non-empty region within the screen bounds. |
| invalid_target，装饰摘要无法严格核验 | R Select an individual node that supports strict verification. |
| invalid_target，缺少有效矩形 | R Choose a visible node with valid bounds or specify a screen region. |
| strict 目标 target_changed | O(s) Locate the target again. Do not reuse the old ref. |
| strict foreground_changed 或 foreground_unknown | O(s) Check the foreground app and dialog before locating the target again. |
| strict hierarchy_unavailable，缺实时树、窗口资料或匹配证据 | C Strict verification failed. Do not treat the old coordinates as proof of target identity. |
| stale_screen，旧选区依赖的几何已变化，仍同一显示身份 | O(s) Check the current geometry before selecting a new region. |
| display_unavailable 或明确显示代次冲突 | S |
| 其余 stale_screen，含全屏采集中旋转 | C Allow the display to stabilize before capturing again. |
| 明确仅输出预算超限且可缩小 | R Capture a smaller region or a specific node. |
| image_capture_failed、image_encode_failed、来源超限或不明 image_too_large、image_stale，无另证 | — |
| 成功或成功历史摘要 | — |

覆写只读图结案和首响两处，复用公共 FIFO 表。因服务或设备确实阻塞才转公共准入。绝不把 strict=true 改为普通截图，不用旧编号配新 O。全屏源帧失败禁止回 observe 或 watch。全屏、自由矩形、预设、普通 node、strict node 各测；全屏仅有 P 的图像失败不可附带 O、outcome 或虚构 crop。
