# observe · 当前观察

[总案](README.md) · [公共记号和优先级](contract.md)

基线定位（相对 internal/engine/）　observe.go:29–195；capture.go:225–447、751、1346–1395。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| observation_not_found、operation_unknown/not_found、reference_has_no_session、request_closed，当前自身活动 s 有效但无法证明是原现场 | O(s) This captures the current session, which may differ from the original one. |
| 上述引用丢失且没有安全入口 | S |
| 已保留的 expired、claimed、retired O 仍能解析且通过准入 | 沿用正常结果 |
| display_unavailable、显示身份/代次冲突、stale_screen 未能可靠细分 | S |
| 树失败但已有只读图，排除 STOP、控制界面入侵与显示冲突 | C Inspect the returned image. Obtain a ready observation before sending input. |
| 树和请求的图都失败 | S |
| 树 hierarchy_unavailable 或 tree_too_large，未请求图片 | F(s) Inspect the screen visually. Input requires a ready observation. |
| 完整树，包含 delta、空根、未收敛质量 | — |
| 树成功但图片失败 | 按下表 |

失败不自动退休旧 O，也不提示依据旧 O 盲目输入。重采以合法 P 强制 full，不沿用原 wait_ms 或 image=true。无证据的 stale_screen 不给 retry。准入冲突用公共表，observe 的 wait_ms 是采集前延迟，不能套用 status 的等待语义。

## 共用图片缺失表

适用于请求附图、确已发布新 O、没有更优先问题的 observe、wait_for、act 及支持附图的主操作。图片错误留在原层级。

| 已知事实 | 预期 |
| --- | --- |
| image_stale；或 image_capture_failed 仅本次辅助采集失败且已有证据显示单图路径仍可用 | F(o) |
| 明确输出 JPEG 预算超限，可通过局部选区缩小 | R Use snap with a smaller region if visual evidence is needed. |
| 原帧超限、编码失败、路径是否可用未知、同时存在不明显示冲突 | —，明确显示不可用则 S |

反向用例：树失败未发 O，不得把此次请求 P 当 O；已附只读图不再发 snap。
