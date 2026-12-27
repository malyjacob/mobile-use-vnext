# 裸 swipe 起点窗口重验离线验证

不涉及实机。用户明确不做实机验证、不发版。未构建发布制品、安装 APK、替换探针或切换依赖方。

实现提交 `ab844add7449c81a303bb0feaa49b1f5bdfae071`，见[归档提案](../proposals/implemented/swipe-window-revalidation.md)。2026-12-27，Windows amd64，PowerShell，Go 1.27.1。使用 Go 测试构建和假设备，未连接手机。

## 命令与结果

在仓库根目录执行。定向命令按执行顺序列出，各阶段代码和用例有变化。

~~~powershell
$env:GOEXPERIMENT='jsonv2'
go test ./internal/engine -count=1 -run '^TestActSwipeWindow$' 2>&1 | Select-Object -First 24
go test ./internal/engine -count=1 -run '^Test(ActSwipeWindow|ActPointLayers|BareSwipe|RawSwipe)'
go test ./internal/engine -count=1 -run '^TestActSwipeWindow'
go test ./internal/engine -count=1 -run '^Test(ActSwipeWindow|ActSiblingOrder|ActPointLayers|BareSwipe|RawSwipe|GestureThreeFrameSwipe)'
go test ./internal/engine -count=1 -run '^TestActSwipeWindow$/(topology|label|switch|competition)$'
& ./scripts/test-nonengine.ps1
& ./scripts/test-engine.ps1
~~~

1. 反向对照在基线 `2e6143b20158e7007213e623d8251de0abbccd53` 加入初版矩阵后失败。同窗空白变单节点和反向变化均未派发，静态最高窗竞争却派发。根因见基线 point.go:146、201 和 act.go:1125、2249–2297。属于现行契约取舍。
2. 初次实现后定向检查的 lost、duplicate 两项失败。证据不可用时 current 指针仍可指向已退休观察，改用 observationStatus 直接断言原 O 退休，未改生产消费逻辑。
3. 窗口与判稳测试通过（19.721s）。加入可控时钟中断用例及显示、前台等反例，扩大定向回归通过（47.432s）。补充拓扑、可交互节点文案与重复采集断言后，定向检查通过（8.329s）。
4. 主代理集中运行两份全量脚本各一次。非引擎 20 个包，18 个通过，eval/fixture 和 scripts/toolcatalog 无测试文件。引擎 1228 个顶层用例，16 个互斥组全部通过，耗时 157.7s。

## 证据边界

- TestActSwipeWindow 从 Act 入口核对原起终点、317ms、派发次数、窗口清单已知与未知、Touchable 与 Bounds、无覆盖窗、竞争、损坏及换窗。0/1/64/65 命中均拦截持续换窗。静态竞争保留 O，认领后拒绝消费 O。瞬态恢复第二帧只派发一次，不发布 auto_recovery。
- TestActSwipeWindowInterruptedRetry 通过 synctest 在 150ms 复检等待内第 10ms 触发 STOP 或令当前工作到期并执行 housekeeping，均只采集一次且零派发。验证中断路径，不验证默认工作时限。
- TestActSwipeWindowSettle 通过真实静态计划和 Act，后观察采集时检查 GestureSettle。合格轴向单命中和集合命中有线索，静态空白、超限及斜向无线索。既有三帧用例覆盖判稳算法。
- 提案审阅指出提前返回会丢失判稳线索，核实 settle_gesture.go:107 后采纳。正式文档审计指出控制摘要只保留滑动方向，核实 control_activity.go:342–344 后采纳并修正，四份文档复检 clean。
- 已实现并通过离线测试，未实测实际拒绝率、手势接收对象和设备耗时。同窗切页与自绘浮层仍可能改变手势效果。
