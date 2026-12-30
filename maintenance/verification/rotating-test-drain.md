# 日志轮转测试等待写入完成

分诊为测试缺陷。基线 `d766eff144da060b54ccb13fc0ce67b087e17078`，Windows、Go 1.27.1、GOEXPERIMENT=jsonv2。修复与本记录同提交。

## 1. 现象与触发条件

轮转测试偶发在异步文件尚未写入时读取当前日志。

## 2. 先红用例

`TestRotatingFileRotationAndLimits`。执行 `./scripts/test-nonengine.ps1`，`TestRotatingFileRotationAndLimits` 在 0.24s 报 `rotating_test.go:69: rotated file service.log is empty`。其余包通过。此前一次该项通过，不能据此判定时序可靠。

## 3. 归因

`internal/eventlog/rotating_test.go:58–69` 在 Close 返回后立即读盘，`log.go:38、331–332、505–530` 表明该入口只等 200ms，done 才证明 sink 已关闭。`rotating.go:134–144` 轮转创建文件与写入分开，未同步时可看到空文件。没有采集故障当时的线程轨迹。

## 4. 修复提交与边界

`44ff28b558db77cad0574203d05c197b12b6f6af`，仅调整轮转测试等待。执行 `go test -count=1 ./internal/eventlog`，通过（2.356s）。此项不构成设备持久性验证。

## 5. 同类核查

同文件第 150 行也在 Close 后立即核对最终计数。两个使用 RotatingFile 的异步测试都改为等待 done，5 秒防挂死，不改生产超时、写盘流程、文件及计数断言。直接同步写入和独立测试 Close 时限的用例不改。

## 6. 未覆盖项

未改变生产写入和退出逻辑，未扩展到真机日志轮转。
