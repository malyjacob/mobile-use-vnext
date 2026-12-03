# 验证记录：MCP 发现面面向调用方精简（0.48.0 / 契约 37）

**涉及实机**：是。实现提交 `e31dd424b2d631b0d3fcc8617c02992e23ede18f`（`e31dd42`），归档提案 [mcp-discovery-caller-guide-slimming.md](../proposals/implemented/mcp-discovery-caller-guide-slimming.md)（按用户明确要求跳过提案独立审阅）。
发行 `0.48.0`、共同契约 `37`、Android `versionCode=50`（冻结基线 `03add4f`），版本源见 [release/versions.json](../../release/versions.json)。
设备为 Redmi `24117RK2CC`（`zorn`，ADB 序列号 `17efb04a`），Android 16 / API 36，arm64；`shizuku_server` PID `20390` 运行中。本次变更涉及 7 份 `docs/` 与 [README.md](../../README.md)，独立只读文档审计初轮发现 5 项漂移与节号错误，逐项修正后复检 `AUDIT CLEAN`。

## 1. 结论分层

| 层次 | 结论 |
| --- | --- |
| 已实现 | 单一英文 `callerGuide`（`ServerInstructions`，`1,866 B`）+ 13 个面向调用方英文工具 `description`（`5,727 B`）+ 26 条入参属性 `description`（`6,788 B`），修正 `act.operation.container` 描述；发现总计 `15,317 B`（`< 17,500 B`）、`tools/list` 为 `13,451 B`（`<= 15,000 B`），目录指纹 `0d15c894a903745b49dc1b6f59ee2c38e94e86f9cffdca7ad390282fdd25da92` |
| 已核验 | 纯 Schema 结构摘要 `e0e0cdbb...` 不变；隐藏词反向对照注入 `"effective"` 按预期触发 `TestDiscoveryOmitsObservationInternals` 失败、还原通过；`scripts/test-nonengine.ps1`（17 个 Go 包）、`scripts/test-engine.ps1`（6 组 769 项）、`android-control/test.ps1`（15 项 JVM + `tsc` + 67 项 Vitest）、`scripts/generate-version.ps1 -Check` 与 `linux/arm64` 交叉编译全绿；双清单核验均 `PASS` |
| 已构建与磁盘替换 | 基于干净提交 `e31dd42`（在 `pwsh` 7.6.6 下）构建并替换 `build/release/control.apk`（`22,809,829 B`）、`build/release/manifest.json`、Windows 主机 `build/mcp-probe.exe`（`9,973,760 B`）与 `build/host-tools-manifest.json`；`-VerifyOnly` 联动核验 `PASS` |
| 已安装（真机） | 红米 `17efb04a` 同签名覆盖安装 `0.48.0 / 50`（保留 App 私有数据，未卸载、未清库）；设备 `base.apk` SHA-256 与清单一致；`/health` 返回 `0.48.0 / 37`，匿名 `/mcp` 返回 `401` |
| 已实测（独立进程） | Windows `build/mcp-probe.exe -transport http-remote` 经 `adb forward`（`18881->18880`、`18883->18882`）独立连接手机 HTTP MCP：线上 `server/discover`（1,866 B 逐字节匹配、无隐藏词）、兼容 `initialize`（`2025-11-25` 1,866 B）、`tools/list`（13 工具 `description` 逐字一致、`schema` 语义一致、双清单指纹匹配）与完整虚拟屏会话闭环全部 `RESULT PASS` |
| 依赖方切换与未执行项 | 依赖 Agent 宿主（IDE / CLI 客户端等）的重连与刷新由用户处理，临时共享密钥亦由用户在测试后自行轮换（本仓库与记录不留存密钥）；未单独以 `-suite app-lifecycle` 或 `-result-mode text|structured` 重跑 `mcp-probe.exe` 实机（本次未改动运行期执行与 `result v4` 编码，`app` 查询与分支门禁已在 `http-remote` 实测，变更类与双单向模式由 Go/probe 单测覆盖） |

## 2. 反向对照与本地全量检查

1. **反向对照（隐藏术语门禁）**：
   - 在 [internal/mcp/schema.go](../../internal/mcp/schema.go) 的 `callerGuide` 临时加入 `"effective "`（包含禁词子串 `"effect"`），执行 `go test ./internal/mcp -run TestDiscoveryOmitsObservationInternals -count=1`：按预期失败，输出 `schema_test.go:111: discovery surface contains "effect"`（exit 1）。
   - 立即还原后复跑定向测试与目录工具（`GOEXPERIMENT=jsonv2`）：
     - `TestCatalogFingerprintBaseline`、`TestDiscoverySchemaStructureBaseline`、`TestDiscoveryOmitsObservationInternals`、`TestDiscoveryByteBudget` 全部 `PASS`：
       `act discovery bytes: description=1961 schema=2669`；`app discovery bytes: description=808 schema=1322`；
       `discovery bytes: instructions=1866 tools_list=13451 descriptions=5727 schemas=6788 total=15317 baseline=17500`。
     - `go run ./scripts/toolcatalog`：`{"count":13,"sha256":"0d15c894a903745b49dc1b6f59ee2c38e94e86f9cffdca7ad390282fdd25da92"}`。
2. **版本源核验**：`powershell -NoProfile -File scripts/generate-version.ps1 -Check` 输出 `version source consistent: release=0.48.0 contract=37 android_version_code=50`。
3. **非引擎 Go 全量、控制 App 与交叉构建**：
   - `scripts/test-nonengine.ps1`：`17` 个包全部 `ok`（`cmd/device-mcp`、`cmd/device-service`、`internal/android`、`internal/android/shizuku`、`internal/client`、`internal/device`、`internal/eventlog`、`internal/httpapi`、`internal/imaging`、`internal/mcp`、`internal/observation`、`internal/process`、`internal/protocol`、`internal/store`、`internal/treetext`、`scripts/mcp-probe`，以及无测包 `scripts/toolcatalog`）。
   - `android-control/test.ps1`：全部 `15` 个纯 JVM 测试（`DisplayAttemptGateTest` 至 `SelfDeployRecoveryTest`）通过；`vitest run` 通过 `2` 个文件共 `67` 项用例（`source-guard.test.ts` 7 项、`App.test.tsx` 60 项）与 TypeScript 编译校验。
   - `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`（`GOEXPERIMENT=jsonv2`）：返回 0。
4. **引擎 Go 6 组全量测试**：
   - `scripts/test-engine.ps1`：共 `769` 项顶层用例分 6 组互斥并行全部通过：`G1 ok 300.2s tests=196`、`G2 ok 106.8s tests=102`、`G3 ok 131.5s tests=99`、`G4 ok 104.4s tests=118`、`G5 ok 272.6s tests=182`、`G6 ok 107.5s tests=72`。
5. **独立只读文档审计**：
   - 审计范围：本次改动的 `docs/mcp.md`、`docs/integration.md`、`docs/architecture.md`、`docs/release.md`、`docs/control-protocol.md`、`docs/interface.md`、`docs/runbook.md`（及 `README.md` 核对）。
   - 初轮返回 5 项发现（`visual` 归属、`start` 的 `P` 归属、`keepalive` 规则归属、`docs/mcp.md` 的 `第 3、6 节` 误引用、`docs/architecture.md` 单主机工具与清单严格匹配口径），逐项修正后复检 `AUDIT CLEAN`。

## 3. 整组构建、磁盘替换与清单核验

在干净提交 `e31dd424b2d631b0d3fcc8617c02992e23ede18f` 上构建：

- **构建工具排查记录**：首次使用旧版 Windows PowerShell 5.1 运行 `scripts/build-release.ps1` 时，其 .NET Framework 运行时下 `CompressionLevel.NoCompression` 将 `lib/arm64-v8a/libdevice_service.so` 与 `libdevice_mcp.so` 写为 `Deflate 0%`，触发 `scripts/release-apk.ps1:151` 门禁失败；改用主机上的 `pwsh` 7.6.6（.NET 现代运行时，`Stored` 存储原生载荷）重新执行全部构建与核验命令后一次通过。
- 执行命令与结果（均在 `pwsh` 7.6.6）：
  - `pwsh -NoProfile -File scripts/build-release.ps1` & `pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`：`PASS`。
  - `pwsh -NoProfile -File scripts/build-host-tools.ps1` & `pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly`：`RESULT PASS` / `PASS`。
- 产物与指纹（来自 `build/release/manifest.json` 与 `build/host-tools-manifest.json`）：
  - `control.apk`：`22,809,829 B`，SHA-256 `3ebe52a7c67b12d9ab43515b87171cf7948cfaaa2ebfe99315ed1ab23a366059`，证书指纹 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`，嵌入 Go 载荷：`libdevice_service.so`（SHA-256 `d048d8c8a6ed4d1247b1e80015c606dfeb1b51bab9a08a3713bf89f2bef80a62`）、`libdevice_mcp.so`（SHA-256 `2f9e7a1f638ff28e1540c2bea57c9ef6e587e7f375b1d2de2266e1c25d50fc82`）。
  - `build/mcp-probe.exe`（Windows amd64 磁盘已替换）：`9,973,760 B`，SHA-256 `9110b66a170c398378296e7be8aa048a89179bf838f3fb8dd0acba73165b61ec`。
  - 双清单共有身份：`release_version="0.48.0"`、`contract_version=37`、`source_commit="e31dd424b2d631b0d3fcc8617c02992e23ede18f"`、`source_dirty=false`、`tool_catalog` `count=13` / `sha256="0d15c894a903745b49dc1b6f59ee2c38e94e86f9cffdca7ad390282fdd25da92"`。

## 4. 真机覆盖安装与独立进程探针验证

### 4.1 覆盖安装与基础端口检查

1. 升级前确认：`dumpsys package com.mobileuse.vnext` 原安装为 `versionCode=49` / `versionName=0.47.0`；转发 `18881->18880` 后 `/health` 未监听（控制 App 未驻留运行）。
2. 覆盖安装：`adb -s 17efb04a install -r build/release/control.apk` 返回 `Success`（保留 App 私有数据，未卸载/清库）。
3. 升级后核对：
   - `dumpsys package com.mobileuse.vnext`：`versionCode=50 minSdk=36 targetSdk=36`、`versionName=0.48.0`。
   - `pm path com.mobileuse.vnext` -> `sha256sum` 输出 `3ebe52a7c67b12d9ab43515b87171cf7948cfaaa2ebfe99315ed1ab23a366059`（与发布清单逐字节一致）。
   - 启动控制 App 并确认 Shizuku 授权、常驻停止通知与默认显示模式就绪后：
     - `http://127.0.0.1:18881/health` 返回 `{"status":"ok","contract_version":"37","service_instance_id":"1173eb34-c17b-4a33-b295-2a538a8e5f1b","release_version":"0.48.0"}`。
     - 匿名访问 `http://127.0.0.1:18883/mcp` 返回 HTTP `401`。

### 4.2 Windows 独立探针（手机 HTTP MCP）

使用仓库外临时探针配置文件执行：

```powershell
adb -s 17efb04a forward tcp:18881 tcp:18880
adb -s 17efb04a forward tcp:18883 tcp:18882
.\build\mcp-probe.exe -transport http-remote -config '<out-of-repo-temp-config>' `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -timeout 180
```

全部检查项通过（`probe_exit=0`、`RESULT PASS`），关键输出如下：

- **认证、Origin 与发现面核验**：
  - `PASS service_remote transport=http-remote contract=37 release=0.48.0 process_managed=false`
  - `PASS auth_missing status=401` / `PASS origin_denied status=403` / `PASS origin_allowed status=200` / `PASS wrong_token_rejected status=401`
  - `PASS instructions bytes=1866 source_bytes=1866 source_match=true hidden_result_terms=absent protocol=2026-07-28`
  - `PASS instructions_compat protocol=2025-11-25 bytes=1866 source_match=true hidden_result_terms=absent`
  - `PASS tools count=13 source_count=13 legacy_absent=true hidden_result_terms=absent`
  - `PASS catalog tools=13 names=set_equal description=identical schema=semantic_equal`
  - `PASS catalog_manifest file=build/release/manifest.json count=13 release=0.48.0 contract=37 sha256=match`
  - `PASS catalog_manifest file=build/host-tools-manifest.json count=13 release=0.48.0 contract=37 sha256=match`
  - `PASS catalog_fingerprint sha256=0d15c894a903745b49dc1b6f59ee2c38e94e86f9cffdca7ad390282fdd25da92 tools=13`
  - `PASS act_scroll_schema type=scroll container=declared direction=up/down/left/right duration=50-2000`
  - `PASS schema objects=13 additional_properties_false=13 required_start=0 required_observe=1 required_act=2 required_status=0 required_app=1`
- **真机最小闭环**：
  - `PASS status can_start=true` / `PASS result_error mode=both code=observation_not_found is_error=true`
  - `PASS start P=P6591_1 O1=O2208_1 session=active session_mode=virtual tree=full tree_block=v5`
  - `PASS app_find`（77 项）、`PASS app_find_empty`、`PASS app_list`（`display_id=399`）、`PASS app_list_primary`（`display_id=0`）、`PASS app_admission kind=find cross_member=reference is_error=false outcome=none`
  - `PASS observe reference=O2208_1 id=O2208_2`（`461×1024`、`tree_block=v5`）
  - `PASS snap reference=O2208_2 operation_id=P6591_9 read_only=true`
  - `PASS wait_for trigger=timeout matched=1 ms=1268 id=O2208_3`
  - `PASS shell_projection`（`exit_code=0`）、`PASS timeline_projection`（`events=2`）、`PASS inspect scope=tree observation=O2208_3 tree_block=v3`
  - `PASS act outcome=executed key=BACK id=O2208_4 quality=stable samples=3`
  - `PASS end outcome=executed session=ended cleanup.state=pending`、`PASS cancel P=P6591_14 returned=context_error session=ended can_start=true`
  - `RESULT PASS`

验证完成后已删除仓库外临时探针配置文件并移除 `adb forward`（`adb -s 17efb04a forward --remove-all`）。

### 4.3 依赖方切换边界

- 上述 `RESULT PASS` 仅代表磁盘已替换为 `build/mcp-probe.exe` 且独立探针进程已验证手机 HTTP MCP。
- 依赖 Agent 宿主（IDE / CLI MCP 客户端）的重连、工具目录重新发现以及本次验证所用接入密钥的轮换，均由用户按运维惯例自行完成。
