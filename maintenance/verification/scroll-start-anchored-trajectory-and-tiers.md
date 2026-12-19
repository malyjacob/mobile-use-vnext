# 滚动起点锚定轨迹与四级分级验证记录

本记录对应实现提交 `4a98fa1` 和探针夹具修正提交 `2c6b9a3`。发布版本为 `0.83.0`，契约版本为 `59`，Android versionCode 为 `87`。所有物理行为均在隔离探针 App `com.mobileuse.probe` 中完成，没有启动或操作第三方业务 App。

## 环境与设备

- Windows PowerShell
- Go `1.27.1`，启用 `GOEXPERIMENT=jsonv2`
- JDK 17，Android API 36
- OnePlus `PKR110`，Android 16 / API 36，arm64，非 root
- 目标序列号 `3B1F4SE75CY4B0NW`
- 复核并保留既有转发 `18881 → 18880`、`18883 → 18882`
- 探针显示尺寸 `1264 × 2780`

测试密钥只从用户级 `MOBILE_USE_TEST_TOKEN_ONEPLUS` 读取，未写入命令行、仓库、日志或本记录。

## 分诊与先红

本次属于已确认提案的取舍实现，不是既有生产缺陷修复，因此没有把设计推演伪装成先红缺陷。实现后的探针矩阵首次执行发现了探针自身的初始化和夹具问题，分别为实例号未初始化、`am start` 命令重复带 `shell`、横向内容按文本宽度测量、窗口点位落在底层容器、MCP 请求缺少协议头和会话切换后 Activity 残留。问题均归因到 `android-control/test-target/`，未修改生产引擎语义。修正后再执行完整矩阵并通过。

## 构建、测试与发布产物

实际执行了以下仓库脚本，输出均通过。

```text
scripts/test-engine.ps1 -TimeoutMinutes 5
scripts/test-nonengine.ps1 -TimeoutMinutes 15
scripts/generate-version.ps1 -Check
scripts/build-release.ps1
scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
scripts/build-host-tools.ps1
scripts/build-host-tools.ps1 -VerifyOnly
scripts/build-probe.ps1 -Isolated
```

测试结果如下。

- 引擎测试共 1108 个顶层测试，16 个并行分组全部通过，约 122 秒
- 非引擎测试共 19 个包全部通过，约 37 秒
- release manifest 与 host-tools manifest 均为 `source_dirty=false`，源码提交为 `2c6b9a3`
- 两份清单的工具目录均为 14 项，指纹为 `5da88484175285a55abd28103cc144dd66b27bdd72e9607e7525166d23b58929`

| 文件 | 大小 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | 24,087,944 | `b364e41491e7650f51a40ce65d43c14126fbe22aab3baa9da3d938b00afa6b88` |
| `build/mcp-probe.exe` | 10,283,008 | `74e87229c11ecc8e942cd48d355d6f2316c1716787f032e6390f62924bce0a37` |
| `android-control/build-probe/test-target/probe.apk` | 94,682 | `7ce5a40bd5bd509f4551fc1a58a8f31b0a94123706d5944df78110b8fe14df30` |

## 手机部署与独立 MCP 验证

核对设备和 ADB 转发后，独立探针 APK 以覆盖方式安装到同一设备。正式控制 APK 在清单核验通过后以同签名覆盖安装，保留 App 私有数据，没有卸载或清库。启动控制 App 后得到以下结果。

- `/health` 返回 `release_version=0.83.0`、`contract_version=59`、`status=ok`
- `status.can_start=true`
- 控制 APK 包名为 `com.mobileuse.vnext`
- 签名证书摘要为 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`

使用仓库外临时私有配置运行新构建的 Windows `http-remote` 探针。配置在进程结束后删除。探针输出 `RESULT PASS`，覆盖认证、Origin、14 项工具、双清单指纹、三版本 MCP 协议、旧协议会话删除和复用拒绝，以及手机虚拟会话 `start → observe → snap → wait_for → shell → timeline → inspect → act → end` 闭环。该独立进程验证只证明手机 HTTP MCP 通路，不替代滚动行为验证。

## 探针 App 全量物理矩阵

驱动为 `python -B android-control/test-target/scroll_trajectory_cases.py`。每个场景都在执行前结束探针进程，重新启动 Activity，等待几何就绪和稳定采样，再从当前观察取得 ref 或坐标。矩阵包含普通 HTTP 和 MCP 结构化调用。每个拒绝例都检查零 DOWN、零 MOVE、零 UP、零 CANCEL、零点击和零遮罩点击。

| 场景 | outcome | 行程 | 主容器位移 | 非目标位移 / 穿越 | warning | 结果 |
| --- | --- | ---: | ---: | --- | ---: | --- |
| `feed_a`、`feed_b`、`dense` | `executed` | 1098 | 1360 | 0 / 0 | 0 | `effect=observed` |
| `dense_point` | `executed` | 1098 | 1360 | 0 / 0 | 0 | 坐标容器通过 |
| `amount_960` | `executed` | 959 | 1279 | 0 / 0 | 0 | 1px 边界通过 |
| `amount_961` | `executed` | 960 | 1272 | 0 / 0 | 0 | 1px 边界通过 |
| `wheel` | `executed` | 48 | 19 | 0 / 0 | 0 | `effect=unknown`，符合短条限制 |
| `wheel_edge` | `not_executed` | 0 | 0 | 0 / 0 | 0 | `no_safe_trajectory / insufficient_travel` |
| `nested` | `executed` | 1098 | 1360 | 0 / 1 | 0 | 仅外层滚动，穿越孙级初始矩形 |
| `unknown` | `executed` | 1098 | 1360 | 0 / 0 | 1 | `effect=observed`，产生一条风险警告 |
| `risk_swap` | `not_executed` | 0 | 0 | 0 / 0 | 0 | `target_changed / trajectory_blocked`，revision=1 |
| `reselect` | `executed` | 1098 | 1360 | 0 / 0 | 0 | 同容器重选成功，revision=1 |
| `new_cover` | `not_executed` | 0 | 0 | 0 / 0 | 0 | `target_changed / trajectory_blocked`，revision=1 |
| `drawer` | `not_executed` | 0 | 0 | 0 / 0 | 0 | `no_safe_trajectory / trajectory_blocked` |
| `window_point` | `not_executed` | 0 | 0 | 0 / 0 | 0 | `no_safe_trajectory / trajectory_blocked` |
| `window_pass` | `executed` | 1098 | 1360 | 0 / 1 | 0 | 穿越窗口，窗口层 DOWN=0 |
| `mcp_dense_point` | `executed` | 1098 | 1360 | 0 / 0 | 0 | 结构化 MCP，`effect=observed` |
| `mcp_unknown` | `executed` | 1098 | 1360 | 0 / 0 | 1 | 结构化 MCP，`effect=observed` |

其中 `nested` 的非目标容器位移为 0，穿越读数为 1。`window_pass` 的高层独立窗口没有收到 DOWN，底层主列表完成 1098px 行程。`window_point` 将坐标放在独立窗口内部，拒绝前没有触摸派发。`wheel` 返回 `effect=unknown`，没有把短条位移当成可观察效果。

## 覆盖范围与限制

- 物理行为只覆盖探针 App 的合成页面和当前 OnePlus 虚拟显示
- 行为矩阵主要覆盖 `down/page`，`amount` 的 1px 对照覆盖了 `page/full` 相关边界，未把 `up`、`left`、`right` 或真实第三方 App 作为已验证结论
- 生产引擎的精确坐标、分级、风险签名、重验和 STOP 边界由 Go 全量测试覆盖，实机矩阵没有外推到其他 ROM 或自定义事件分发
- 没有操作依赖方 Agent 的配置或重连，按仓库约定由用户处理
- 用户明确要求跳过本次正式文档审查门禁，故没有启动独立文档审计。该决定已在实现提交和本记录中保留
