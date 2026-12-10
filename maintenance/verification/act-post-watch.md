# act 动作后连拍（`act(watch)`）实现与实机验证记录

日期：`2026-12-11`。
提案：[`maintenance/proposals/implemented/act-post-watch.md`](../proposals/implemented/act-post-watch.md)。
基线提交：`5bacc477f4f3cbaae61477152aaad8da66d1b8a8`（`master`，`2026-12-10`）。
实现提交：`87a7706b0b48a346fbfc1f8a0d000004c30ca566`（`2026-12-11`）。
发行：`0.65.0` / 契约 `49` / Android versionCode `68`；工具目录 `14` 项，指纹
`f259637b58d5498a4f98da89ebcad79be030221297597042301196cc6a406738`。

## 1. 结论

- 实现已落地并通过独立实现审查（发现项全部修正）与两轮独立只读文档审计（发现项全部修正并复检）。
- 两份全量测试脚本在实现最终状态通过：`scripts/test-nonengine.ps1`（17 包）与
  `scripts/test-engine.ps1`（923 个顶层用例、16 组、全部 `ok`）。
- 发行构建、清单核验、同签名覆盖安装、探针替换与双端口独立验证均完成；手机端
  `device-service` 与手机 HTTP MCP 以 `0.65.0`/契约 `49` 运行，App 私有数据与配对保留。
- V01 首次播放组合路径 6/6 次用同一张分镜读全五幕；动作确认至首个计划拍
  `p50=10 ms`（旧版脚本紧接基线的最低 `act` 墙钟为 `p50≈559 ms`）；采样结束至最终树
  `p50≈397 ms`。

## 2. 构建与产出

工作树干净（实现提交 `87a7706`）。实际命令与结果：

| 命令 | 结果 |
| --- | --- |
| `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/build-release.ps1` | `PASS`；`build/release/manifest.json` `release=0.65.0 contract=49 vc=68 source_commit=87a7706… signer=85d99205…`；`control.apk` SHA-256 `d78dd57681a61aad7d549e003900383502e9202b99c60ac2c41ee452dd96e68e`，`23,252,197 B` |
| `pwsh … scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` | `PASS`（版本、提交、契约、工具指纹与签名一致） |
| `pwsh … scripts/build-host-tools.ps1` | `PASS`；`build/mcp-probe.exe` SHA-256 `9d252c21cc20d186136c270da44346b0d99191f940a8aab9e340f4abba517f5f`，`build/host-tools-manifest.json` 同源 `87a7706`、契约 `49`、指纹 `f259637…` |
| `pwsh … scripts/build-host-tools.ps1 -VerifyOnly` | `PASS`（源码提交、脏状态、两端清单与探针一致） |

构建注意：Windows PowerShell 5.1 的 `System.IO.Compression.ZipArchive` 会忽略
`CompressionLevel.NoCompression`，导致 APK 原生条目被 Deflate 压缩并在发布断言处失败；
本次改用 PowerShell 7（`pwsh`）后通过。正式构建统一使用 `pwsh`。

## 3. 设备与环境

- 设备：OnePlus PKR110（非 root，Android 16），USB 调试；`adb forward tcp:18881→18880`
  与 `tcp:18883→18882`。
- 安装前：控制 App `0.64.1` / versionCode `67` / 契约 `48`；`adb install -r` 覆盖安装
  `00.65.0`（同签名，保留 App 私有数据），启动 `com.mobileuse.vnext/.MainActivity` 后
  `/health` 返回 `release_version=0.65.0`、`contract_version=49`；未认证 `/mcp` 返回 `401`。
- 夹具：VLC `org.videolan.vlc` 与 `/sdcard/Download/MobileUseBench/bench_watch_10s.mp4`
  （`39,870 B`，10s，720×1280，15fps）；每次运行前 `am force-stop org.videolan.vlc`，
  从视频列表同一初始界面出发。样本截图与逐次 JSONL 保存在本机 `.state/act-watch-v01/`
  （不入库）。

## 4. V01 实机对照

顺序：先在覆盖安装前采集旧版 `0.64.1` 的脚本紧接基线（`act` 返回后立即 `watch`），再
覆盖安装、完成探针验证，最后以手机 HTTP MCP（`both` 模式）跑组合调用。两组均为
`1 fps × 12`，同一视频、同一设备、同一起点。时长为客户端墙钟。

旧版脚本紧接基线（`0.64.1`，裸 HTTP，`act → watch` 两次调用）：

| 次 | `act` ms | `watch` ms | 总墙钟 ms | 帧 | 掉拍 | 首幕 | 末幕 | 五幕完整 |
| ---: | ---: | ---: | ---: | --- | ---: | --- | --- | --- |
| 1 | 556.5 | 11396.2 | 11952.7 | 12/12 | 0 | 第 1 格 | 第 9 格 | 是 |
| 2 | 558.9 | 11330.3 | 11889.1 | 12/12 | 0 | 第 1 格 | 第 9 格 | 是 |
| 3 | 565.8 | 11386.3 | 11952.1 | 12/12 | 0 | 第 1 格 | 第 9 格 | 是 |
| 4 | 558.1 | 11359.1 | 11917.1 | 12/12 | 0 | 第 1 格 | 第 9 格 | 是 |
| 5 | 559.7 | 11348.6 | 11908.4 | 12/12 | 0 | 第 1 格 | 第 9 格 | 是 |
| 6 | 560.9 | 11379.8 | 11940.7 | 12/12 | 0 | 第 1 格 | 第 9 格 | 是 |
| p50 | 559.3 | 11369.5 | 11928.9 | — | — | — | — | 6/6 |
| max | 565.8 | 11396.2 | 11952.7 | — | — | — | — | — |

新版组合调用（`0.65.0`，手机 HTTP MCP，单次 `act(..., watch={"fps":1,"frames":12})`）：

| 次 | 调用墙钟 ms | `act_watch` | 动作确认→首拍 ms | 采样结束→末树 ms | 帧 | 掉拍 | `quality` | 首幕 | 末幕 | 五幕完整 |
| ---: | ---: | --- | ---: | ---: | --- | ---: | --- | --- | --- | --- |
| 1 | 11790.8 | complete | 9 | 395 | 12/12 | 0 | stable/2/stable | 第 2 格 | 第 10 格 | 是 |
| 2 | 11805.1 | complete | 10 | 382 | 12/12 | 0 | stable/2/stable | 第 2 格 | 第 10 格 | 是 |
| 3 | 11758.4 | complete | 10 | 414 | 12/12 | 0 | stable/2/stable | 第 2 格 | 第 10 格 | 是 |
| 4 | 11797.0 | complete | 10 | 394 | 12/12 | 0 | stable/2/stable | 第 2 格 | 第 10 格 | 是 |
| 5 | 11818.7 | complete | 10 | 453 | 12/12 | 0 | stable/2/stable | 第 2 格 | 第 10 格 | 是 |
| 6 | 11755.6 | complete | 9 | 399 | 12/12 | 0 | stable/2/stable | 第 2 格 | 第 10 格 | 是 |
| p50 | 11793.9 | 6/6 | 10 | 397 | — | 0 | — | — | — | 6/6 |
| max | 11818.7 | — | 10 | 453 | — | — | — | — | — | — |

- **五幕 oracle**：两组的六张分镜均按播放顺序出现 `RED 42`、`BLUE 79`、`GREEN 15`、
  `AMBER 88`、`PURPLE 63`（逐格像素颜色分类 + 目检编号确认）。旧版首幕在第 1 格；
  新版第 1 格仍是点击前的视频列表（文档已声明的“首张图可能是操作前画面”边界），
  第 2 格起为 `RED 42`，第 10 格仍为 `PURPLE 63`，第 11/12 格为播放结束后的列表。
- **首拍提前量**：新版从动作确认到首个计划拍 `9–10 ms`；旧版必须等 `act` 响应
  （`p50≈559 ms`）后再发 `watch`，因此旧版首个保留帧不早于该墙钟。两者都是脚本紧接，
  模型回合的额外等待未计入本基线。
- **树尾延迟**：新版采样循环退出到最终树回执 `382–453 ms`（`p50≈397 ms`），判稳样本
  `2`、`stop_reason=stable`，即后观察树在分镜结束后约 `0.4 s` 内完成；`act` 总墙钟
  `≈11.8 s` 中约 `11.35 s` 为计划采样跨度。
- **批次有效性与重播**：首次旧版批次第 1 次受 VLC 遗留续播位置影响（首格已是
  `SCENE 3`），整批作废；其后 `6` 次均从 `SCENE 1` 起。所有 `12` 次有效样本均无掉拍，
  无采样或交付失败。

## 5. 探针与契约验证

新探针经 `adb forward` 以 `http-remote` 对手机 HTTP MCP 运行，携带手机清单与主机清单：

```text
PASS catalog tools=14 names=set_equal description=identical schema=semantic_equal
PASS catalog_manifest file=build/release/manifest.json count=14 release=0.65.0 contract=49 sha256=match
PASS catalog_manifest file=build/host-tools-manifest.json count=14 release=0.65.0 contract=49 sha256=match
PASS catalog_fingerprint sha256=f259637b… tools=14
PASS act_scroll_schema / act_key_schema / schema（14 个对象 additionalProperties=false）
PASS status can_start=true
PASS observe / snap / wait_for / shell / inspect / act(key) / end / cancel
RESULT PASS
```

手机 HTTP MCP 入口未认证返回 `401`，`/health` 返回 `0.65.0`/`49`。探针与两份清单来自同一
实现提交 `87a7706`；探针为磁盘替换后的独立进程验证。

## 6. 未执行与边界

- 依赖 Agent 宿主的连接器配置与重连未执行（由用户处理）；本次未操作外部宿主进程，
  也未宣称其已重新发现工具目录。
- V01 只覆盖本机受控视频与 VLC `3.7.1`；`FLAG_SECURE`/DRM 画面与比 `0.5 fps` 更密的
  瞬态不在本记录范围。
- 未用同一批样本重复验证 `scroll.effect` 的长窗口端点到端点变化；该路径由引擎定向
  用例覆盖，实机长窗对照未执行。
- 全量测试为收敛后的集中执行；实现提交后未再修改代码（归档只改 `maintenance/`）。
