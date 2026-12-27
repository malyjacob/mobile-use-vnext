# act 顶层 kind 与动作参数验证

涉及实机。2026-12-27，分诊为契约取舍，用户确认 [R3](../proposals/implemented/flatten-act-request.md)。实现 `1fe0cd27729e642474570f28421e3b43e959b08b`，基线 `1708260444f75efdff1c02194b78b45aebbb5d20`。以下为主代理执行记录。未保存设备原始响应、输入、节点树或凭据。

## 1. 已实现与对照

两条入口共用 DecodeAct，客户端从内部 Operation 写顶层 kind。基线执行 `GOEXPERIMENT=jsonv2` 下的 `go test ./internal/protocol -run '^TestFlatActContract$'`，新 tap 在旧实现被判 invalid_request，迁移后同用例通过。新增矩阵逐项去除八类动作必填字段，验证串参、空值与 `app` 枚举隔离。HTTP 在同一 O 上验证拒绝与后续准入，MCP 预检覆盖旧形、混用和显式 false。按送审意见隔离应用枚举并校正引用。独立只读正式文档审计覆盖 11 份 docs，结论 clean。

## 2. 主机测试

Windows amd64，Go 1.27.1，GOEXPERIMENT=jsonv2，PowerShell 7，eval 使用本仓库虚拟环境。相关定向检查后集中跑两份全量脚本，各一次。

```powershell
$env:GOEXPERIMENT='jsonv2'
go test ./internal/protocol ./internal/client ./internal/httpapi -run 'Act|Argument|Text|Encode'
go test ./internal/mcp -run 'Act|Discovery|Published|Skill|Argument|Catalog|Schema'
go test ./scripts/mcp-probe -run 'Act|Catalog|Schema'
go test ./internal/mcp -run 'WorkflowSchemaRejectsDrift|DiscoverySchemaStructureBaseline'
go test ./internal/protocol ./internal/httpapi ./internal/mcp -run 'FlatAct|ActWaitHTTPBeforeClaim|ActPrepareCallShares'
pwsh -File scripts/generate-version.ps1 -Check
pwsh -File scripts/test-nonengine.ps1
pwsh -File scripts/test-engine.ps1
```

定向首轮发现滑动冲突路径、目录与 Skill 摘要、旧 Schema 变异定位及指引断言仍引用旧形。修正后相关定向与全量通过。非引擎 20 包（含两个无测试包）。引擎 16 组互斥覆盖 1,230 个顶层用例，耗时 166.5 秒。

在 eval 目录执行以下离线检查。

```powershell
.\.venv\Scripts\python.exe -m pytest -q tests/test_discovery_projection.py tests/test_behavior.py tests/test_transfer.py tests/test_report.py tests/test_decisions.py tests/test_mcp_compat.py --tb=short
.\.venv\Scripts\python.exe -m pytest -q tests/test_discovery_projection.py tests/test_oracles.py tests/test_paired.py tests/test_mcp_compat.py --tb=short
```

第一组 39 通过，唯一失败是发现包旧摘要。按导出值更新并在第二组覆盖该用例，第二组 35 通过。两组有交集。未运行模型基准。

## 3. 构建与交付

```powershell
pwsh -File scripts/build-release.ps1
pwsh -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -File scripts/build-host-tools.ps1
pwsh -File scripts/build-host-tools.ps1 -VerifyOnly
```

手机 linux/arm64，CGO_ENABLED=0，Windows amd64。两份清单核验通过，source_dirty=false，源码均为上述实现提交。发行 0.102.0，契约 74，Android versionCode 108。14 个工具的 SHA-256 为 `6712522c13710d73e7cdb3053a47317568bf9818a34838e94c6700aafa58b5d9`。

- build/release/control.apk 共 25,152,904 字节，SHA-256 为 `2f4ca10e4a49aa1a85963e2d2f2d6005b8ee638506367929ec271e24ef6e1f90`。
- 磁盘 build/mcp-probe.exe 从 `17c40605…` 替换为 `5d84c633ce024b2c21a194e10603767fc24676f305abaaffe390a927db575498`，再次读取文件哈希与清单一致。

## 4. 实机与独立进程

OnePlus PKR110，Android 16。以下用 $serial 代指已核对设备，$config 代指仓外临时配置。调用前核对品牌和两条转发归属，按对应环境变量用户级优先取密钥。安装前使用契约 73 确认无活动会话且可准入。

```powershell
adb devices -l
adb -s $serial forward tcp:18881 tcp:18880
adb -s $serial forward tcp:18883 tcp:18882
adb forward --list
adb -s $serial install -r build/release/control.apk
adb -s $serial shell am start -n com.mobileuse.vnext/.MainActivity
.\build\mcp-probe.exe -transport http-remote -config $config -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

单 APK 从 0.101.0 / 107 同签名覆盖，未卸载或清库。dumpsys package 的 firstInstallTime 不变，pm path 后设备 sha256sum 与 APK 清单一致。原密钥可用。/health 返回 0.102.0 / 74，旧契约 status 为 409 contract_mismatch，新契约 200。独立探针核对三版本发现、14 工具与双清单，RESULT PASS，结束会话。私有配置在 finally 删除。

另用 Python urllib 在内存中经转发端口直接调用 HTTP 与 MCP（2025-11-25，both）。按提案 §7 的紧凑排序规则对实际 tools/list 各 inputSchema 单独计数，tiktoken 0.12.0。act 6,078 字节。o200k_base 为 1,560 / 总计 3,699，相较基线减少 387。cl100k_base 为 1,498 / 总计 3,544，减少 363。均与候选一致，不含外层工具说明和协议封装。

1. MCP start 进入虚拟屏，app.open 打开受控 com.mobileuse.probe，确认计数为 0 和单个目标按钮。
2. 同一 O 先通过 HTTP 发送旧形，422 invalid_request，主因 missing_field。MCP 再传 tap 带 auto_submit=false，isError=true，invalid_request / field_not_allowed，字段 auto_submit。两者均无 P。
3. 原 O 经 MCP 发顶层 kind=tap、target.ref 和 wait_for（unique、精确匹配计数、full=true、timeout_s=5）。executed，trigger=unique，condition=met，新 O 与 full 树计数为 1。
4. end 确认 ended，DELETE 关闭 MCP 会话返回 204，status 为 200 且 can_start=true。执行 `adb -s $serial forward --remove tcp:18881` 和 `adb -s $serial forward --remove tcp:18883`，复查转发已清空。

依赖 Agent 配置、重连和外部 Skill 切换按约定交用户处理，未验证依赖方切换。设备只覆盖本次点击和等待路径，其他动作由主机测试覆盖。
