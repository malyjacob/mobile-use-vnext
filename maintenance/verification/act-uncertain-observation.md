# 八种 act 的 uncertain 交付与发布验证

涉及实机。2026-12-30，Windows、Go 1.27.1（GOEXPERIMENT=jsonv2）、Redmi 24117RK2CC 虚拟屏。
分诊为契约取舍，[确认提案](../proposals/implemented/act-uncertain-observation.md)基线 4a7b89d。
引擎实现 `d766eff144da060b54ccb13fc0ce67b087e17078`，最终构建 `2b0d3160863945a2368c636d004268e8ab2105a1`。

## 1. 回归与全量测试

- 基线反向对照 `go test ./internal/engine -run '^Test(TextFocusUnknownReceiptDelivers|RecoveryUncertainIsObserve|ScrollUncertainReceiptProjectsUnknown)$' -count=1`，三项先红，分别缺交付、误指 status、滚动无新 O。实现后通过。
- `TestActUncertainDelivery`、`TestScrollUncertainReceiptProjectsUnknown` 和 `TestTextFocusUnknownReceiptDelivers` 覆盖八入口。`TestActUncertainWindow`、`TestActUncertainSampling` 覆盖三帧、早帧时间、读失败后换页、持续变化、无帧、STOP 与冻结。HTTP 路由、客户端和 MCP 分层核验错误结果。
- `./scripts/generate-version.ps1 -Check` 通过。主代理执行 `./scripts/test-engine.ps1`，1267 个顶层用例，16 组全部通过，82.6s。此后引擎源码及测试未变。
- 主代理执行 `./scripts/test-nonengine.ps1`，首轮 20 包中 MCP 说明代码标记及内容指纹、探针说明断言失败。恢复标记并核对发现指纹后 `go test -count=1 -timeout 5m ./internal/mcp ./scripts/mcp-probe` 通过。
- 首次部署实测 REST 有图、MCP both 无图。`d766eff:internal/client/client.go:652–669` 在结构化错误处提前返回，MCP 清掉 base64 后无独立图片。加入载体断言的 `go test ./internal/client -run '^TestActUncertainErrorDelivery$' -count=1` 修前 409 失败，修后 409/504 通过。只有 uncertain act 带新 O 的错误交付进入图片解码，顶层图片互斥、其他工具及其他错误不改。
- 修改客户端后再执行 `./scripts/test-nonengine.ps1`，除 eventlog 轮转测试外均通过（两个包无测试）。`44ff28b` 修正测试同步后 `go test -count=1 ./internal/eventlog` 通过，见[记录](rotating-test-drain.md)。非引擎按全量与修正包复测合并判定，未反复跑整套碰结果。
- 审阅取舍见提案 第 11.2 节。11 份正式文档及附图补充两份均经独立只读复检 clean。

## 2. 双清单与部署

主代理先对 d766eff 执行以下步骤，发现缺图后在干净的 2b0d316 重新执行。两次均未卸载控制 App、未清库，原密钥仍可使用。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
adb devices -l
adb forward --list
adb -s $serial install -r build/release/control.apk
adb -s $serial shell monkey -p com.mobileuse.vnext -c android.intent.category.LAUNCHER 1
adb -s $serial shell sha256sum $path
adb -s $serial forward tcp:18881 tcp:18880
adb -s $serial forward tcp:18883 tcp:18882
./build/mcp-probe.exe -transport http-remote -config $tmpCfg -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

- 双清单 PASS，linux/arm64 CGO_ENABLED=0，release=0.109.0、contract=79、versionCode=115，source_dirty=false、maintenance_evidence=false。14 工具目录 SHA-256 `5b341774621ddf3e1b2b0305b140f50605c72711cb83f48b0c5bb8e21446c4a1`。
- Redmi 由 0.108.0/114 覆盖升级。最终 base.apk 与 control.apk 一致。健康检查 ok，认证 status 可 start。
- Windows 磁盘替换 build/mcp-probe.exe。核对设备和双转发后从对应环境变量读取密钥，仓外自动清理临时配置。独立进程 RESULT PASS，三协议版本、5543 字节说明、工具指纹、虚拟屏生命周期、取消与结束均通过。依赖 Agent 未切换，由用户配置和重连。

## 3. 实机行为与证明窗口

用 `python -B -` 在仓外内存驱动中导入 `android-control/test-target/text_redesign_cases.py`，每项独立 start/end 或复用同一组测试专属虚拟屏。以最终 APK 记录如下。

1. `scene_write_rejected_false()` 12 项通过（两个编辑框、空与非空、纯写与两种提交），验证废除字段静态拒绝保留 O、拒写新 O、重放和 status 及无提交计数。`scene_fake_box_jump()` 通过静态拒绝、聚焦跳页、继续写入和清空。另用 mcp_result 的 both 模式向 editor_reject 发送 image=true 和 enter_key，write_rejected 有图，stable/3，无迟到提示，一次写、零提交。
2. 临时独立测试 APK（无权限，Android SDK aapt2、javac、d8、zipalign、apksigner）在全屏按钮首次 ACTION_DOWN 时打开覆盖同一点的全屏 Dialog，新按钮标记 WINDOW_CHANGED，点击后改为 NEW_INPUT。通过 `adb -s $serial shell am start --display $display -n com.mobileuse.uncertainfixture/.Probe` 启动，确认前台和初始页。对屏幕中心 double_tap、image=true，令第二次窗口核验遇换窗。测试完成仅移除本次创建的临时包，未修改设备服务或注入伪回执。
3. HTTP 504、uncertain、action_result_uncertain、action_completion_unknown，1289ms、stable/6，有新 O、截图和新窗口标记，无 recovery。重复 P 与 status(P) 无观察，保留 warning，恢复 observe(P, retired)。以新 O 点击成功，画面出现 NEW_INPUT。
4. 手机 HTTP MCP both 首响 isError=true，1318ms、stable/6，结构化和文本均含风险提示，有图片内容块和新 O。status 保留恢复与警告，新 O 点击成功。以上时延各为单次样本，不能证明迟到命令已结束。未在设备逐项诱发八种错误，持续变化、预算与冻结以引擎测试为证。

## 4. 正式发布

`git push origin master` 后用 `gh release create v0.109.0 build/release/control.apk build/release/manifest.json --target $commit --title "v0.109.0 (Contract 79)" --draft --notes $notes` 上传，
核对附件后 `gh release edit v0.109.0 --draft=false --latest`。用 `gh release view` 和 `git ls-remote origin refs/tags/v0.109.0` 确认[正式版](https://github.com/malyjacob/mobile-use-vnext/releases/tag/v0.109.0)为最新、非预发布，标签指向最终构建提交。远端两份附件大小与 SHA-256 均匹配。

| 文件 | 字节 | SHA-256 |
| --- | ---: | --- |
| control.apk | 25218440 | `a08084fe39ef25493b92597c472a327782525775b3f85b2c5ddf939d9b168275` |
| manifest.json | 1201 | `c1ffb9700891cd387a1d4691c0fe93307da264c8cc9f937dcf651cf4f9cb3cdf` |
| mcp-probe.exe（仅本机） | 10838528 | `bc3fa06b47194a7875bdd1c340c764cd68e11783af8d5152f2a726957708380c` |
