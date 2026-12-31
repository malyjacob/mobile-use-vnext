# watch · 未来分镜

[总案](README.md) · [公共记号和优先级](contract.md)

基线定位（相对 internal/engine/）　watch.go:39–118、128–179；snap.go:47–165、405；operations.go:330。

| 输入事实与验收场景 | 预期 recovery |
| --- | --- |
| 引用丢失，有自身活动会话 | R Use a valid reference from the intended active session. |
| 无可靠入口、显示不可用或明确信息指向显示身份冲突 | S |
| 采样期间几何变化 | C Allow the display to stabilize before capturing again. |
| 单帧超时、仅取得一帧且能由已有分支识别 | R Use a single snapshot if motion is not required. |
| 零有效帧、仅知不足两帧、源帧读取或解码失败、图龄超限 | — |
| 仅分镜输出超限且有减少帧数空间 | R Request fewer frames or use snap if one image is sufficient. |
| 其他分镜规划或编码内部失败 | — |
| 正常成功，含部分丢帧、历史查询只留摘要 | — |

不直接推荐 snap、observe 或重播 watch。单图不能恢复过去的运动。当前 captureWatch 的不足两帧出口合并多因，只有在局部已有 len(cells) 及结束原因可判时才细分，不能把工作撤销当成少帧。验证 dropped_frames、时间偏移、首次图片与历史无图完全不变。本页只管独立 watch，动作后连拍见 [act](act/README.md)。
