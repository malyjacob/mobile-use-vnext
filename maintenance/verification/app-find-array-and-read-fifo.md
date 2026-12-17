# app.find 数组 OR 与只读 FIFO 验证

2026-12-17，Windows / PowerShell 7.7、Go 1.27.1、GOEXPERIMENT=jsonv2。手机为 OnePlus PKR110，虚拟模式。见[归档提案](../proposals/implemented/app-find-array-and-read-fifo.md)。

## 实现和回归

- `70ab653930882a2f26a26844e45495c58e9252de` 实现数组、工作位和交付调度、STOP、诊断及版本。独立只读文档审计覆盖十份正式文档。采纳诊断文本清单、截图预算与 O 有效性三项纠正后复检 clean。
- `2f4b350392fc065372df2524836d8ac8a297b9fe` 修复 Windows 探针对调度文本行的独立解析。最后手机和探针清单均对应此干净提交。未修改宿主配置。
- 反向对照：`go test ./internal/engine -run '^TestAppFindReadFIFO$' -count=1` 在接入 FIFO 前首个等待 P 即被拒绝，改动后通过。协议与 HTTP 的先红用例也分别揭示数组类型拒绝和占槽过早。聚焦执行 `go test ./internal/engine -run '^Test(AppRead|AppList|AppQuery|AppFindReadFIFO)' -count=1 -timeout 30s` 通过。受控时钟和闸门验证队首、中间、队尾取消、重复 P、满队、截止、显式关闭、STOP 先于额度释放或与预留成功交错、无会话 STOP、重复 STOP、缓存命中撤权、迟到清单不写回。HTTP 内存设备与慢写测试覆盖等待不占交付槽、额度释放与取消。
- 主代理运行 `pwsh -NoProfile -File scripts/test-engine.ps1`，16 个互斥分组、1,018 个顶层用例通过，墙钟 109.1 秒。`pwsh -NoProfile -File scripts/test-nonengine.ps1` 初次枚举 23 包，误纳入被忽略的 build/ref-*.go 与 build/ref-bench-old，3 个临时包编译失败。保持原文件不动，用 `git checkout-index --all --prefix=<干净导出目录>/` 导出暂存树，在该目录运行同一非引擎脚本，18 包通过（含两包无测试）。未重跑引擎。
- 首次独立探针在 timeline_projection 报 text_result_item_invalid。定位 `scripts/mcp-probe/result_v4.go:588` 只识别已有诊断子行。同类检查覆盖 issues、error_counts、timing_ms 及生产 MCP 文本投影，遗漏限于独立探针。新增 `go test ./scripts/mcp-probe -run '^TestDecodeResultTextDiagnosisSchedule$' -count=1` 复现相同失败。修复后 `go test ./scripts/mcp-probe -count=1` 通过，覆盖保留 false 和拒绝重复行。第二次提交仅改探针及测试，按变更范围复验该包并重建两端。

## 构建与部署

两次均先检查目标与转发归属，密钥按用户级优先从对应环境变量读取，探针配置在仓库外临时创建、用后删除。主代理执行以下命令，安装前核对无活动会话。

```powershell
adb devices -l
adb forward --list
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
adb -s $serial install --no-incremental -r build/release/control.apk
adb -s $serial shell am start -n com.mobileuse.vnext/.MainActivity
./build/mcp-probe.exe -transport http-remote -config $temp -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

- 手机：0.73.0 / 52 / 76 同签名覆盖至 0.74.0 / 53 / 77，修复探针后从相同提交再次保数据覆盖。两次 Success，首次安装时间保持 2026-12-03 08:13:48，原认证有效。最终 APK 23,678,344 字节，SHA-256 `34f2983e4e88d113547e2f3c6f333abf2fa911ff6267b848794103436726d873`。
- 磁盘替换：Windows build/mcp-probe.exe 最终 SHA-256 `0dba5ac4459174102fd5dd89659b9eba5f37b5a658c54883c558f8eb5d936656`。两份 manifest 通过，14 工具目录指纹 `e8b2acdb47cd88eb88b2c83d897f67531dcd2c5d4c9ca2ea11aa279e846bfc8e`。
- 独立进程：沿用并核实 adb forward 18881→18880、18883→18882。新探针 http-remote 对手机 HTTP MCP 返回 RESULT PASS，含鉴权、发现、清单比对、诊断文本、会话动作与取消。依赖方切换和重连由用户处理，未运行真实 Agent Harness。

## 真实请求重叠

主代理从 Windows 运行本地独立 Python 驱动 `python -u -X utf8 .state/readverify.py <场景> <入口>`（现场脚本不入库）。入口 api 直连 /api/*，mcp 为 2026-07-28 无会话 POST，legacy 为 2025-11-25 同一协议会话。每个请求独立 HTTPConnection，线程池 18，客户端期限 89 秒，无自动重试。屏障批次同时发出，定序用例先确认前项已入队。仅以同实例认证 diagnose 的 P 转换序号判断，指定 P 补查。对比前项取位 < 后项入队 < 前项释放，后项按入队顺序依次取位。未用宿主 UI、相同 captured_at 或请求总数代替重叠证据。

| 场景及入口 | 观测与判定 |
| --- | --- |
| burst api / mcp | 无其他工作时三路冷 find，均未命中。HTTP 首项 256→261，其间入队 258、260，随后取位 262、264。MCP 首项 269→274，其间入队 271、273，随后取位 275、277。各三项均成功。两次串行热查询各入口都未入队 |
| cold api / mcp | 先用 watch 占位，HTTP 30→37 间三个冷 find 入队 32、34、36，MCP 60→67 间入队 62、64、66。均顺序完成。数组重复词与多词命中合计 3 条，按包去重为 2，与逐词并集一致。热命中、空结果和空字符串数组项拒绝通过 |
| write api / mcp | 虚拟屏 act key BACK 附带 0.5 fps、5 帧 watch，占位序号 90→96、208→214。两次各四类读取全部入队，后续 observe 忙拒绝。四项取位次序分别为 snap/list/find/watch、watch/snap/find/list，均与各自入队次序相同 |
| capacity api / mcp / legacy | 长 watch 下六项 list 等待，第七项 snap 在释放前 queue_full。分别通过 HTTP 断开、MCP SSE 断开、旧会话 notifications/cancelled 取消第三项，均无取位，补一项至六项，余项按序完成，会话有效 |
| deadline api / mcp | 三个 0.5 fps、12 帧 watch，首项开始约 8 秒后提交第三项及目标 list。两次目标均 queue_timeout，等待 45,000 ms，客户端墙钟 45.007 / 45.013 秒。第三项取位等待 36,614 / 36,570 ms，目标事后仍无取位 |
| mixed | HTTP watch 241→246，MCP snap、HTTP list、MCP watch、HTTP snap 依次入队 242–245，取位 247、249、251、253 |
| stop api / mcp | 主屏控制 App 可见且确认停止按钮位置，长 watch 占位、冷 find/list/snap/watch 四项等候。经 adb shell input tap 触发 App 的「停止操作」，从发起点击到五项均返回约 138 / 145 ms，均 control_revoked，会话 ended。四个等候项均无取位，队列为空。此数值含 ADB 与传输耗时，不作为实时上限 |
| endtest api / mcp | 长 watch 与排队 list、snap 经普通 end 均返回 control_revoked，两个队列项无取位。最终三种入口 status 均为 ended、can_start=true |

上述为单台手机的受控样本。交付额度检查与 STOP 同瞬间竞争、迟到缓存提交等通过单元闸门验证，未在实机人为注入内部竞态。已派发 Android 命令是否物理撤回不由这些结果证明。
