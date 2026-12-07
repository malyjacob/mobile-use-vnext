# MCP 全局指引、14 工具描述重构与英文配套 Skill 验证记录

**是否涉及实机**：是（OnePlus PKR110，Android 16，非 root，同签名覆盖安装 `0.57.0/59` 并完成 Windows 独立进程 HTTP MCP 探针闭环）。

2026-12-07 在 Windows amd64、Go 1.27.1（`GOEXPERIMENT=jsonv2`）、PowerShell 与 OnePlus PKR110（Android 16）完成验证。发行版 `0.57.0`，共同契约 `45`（不变），Android versionCode `59`。

- **实现提交**：`3030b0254390cc14aaaa1e3ce73e175ce908bc61`（分支 `master`，双清单均记录 `source_dirty=false`）。
- **归档提案**：[mcp-guidance-and-skill.md](../proposals/implemented/mcp-guidance-and-skill.md)

---

## 1. 已实现范围

1. **Layer 1（MCP `serverInstructions`）**：按“会话与虚拟屏初始态 / 工具选型与最佳实践 / 引用、严格 JSON 与树语法 / 恢复规则”重构 `internal/mcp/schema.go` 中的英文 `callerGuide`（`4,513 B`），覆盖虚拟屏初始空白/黑屏（`fg=none`）正常、主动 `keepalive`、`app`/`act` 与 `shell` 禁区、按需图像、局部 `inspect`、默认 `delta` 与 `handoff`+`notify`+`claim` 人机协作脱困。
2. **Layer 2（14 工具与字段描述）**：按 4 组 14 工具唯一宗旨重写 `toolCatalog` 描述与关键字段描述（补全 `target.ref`/`container.ref`/`inspect.node` 的 `"n<ref>"`、`inspect.query`、`scroll.direction`、`text=""` 清空配 `auto_submit=false`、`observe`/`wait_for` `full`、修正 `app.restore_foreground` 与 `internal/engine/app_transfer.go` 实际行为对齐），保持全部入参 Schema 结构零改动。
3. **Layer 3（配套英文 Skill）**：新增 [skills/mobile-use/SKILL.md](../../skills/mobile-use/SKILL.md)（`13,394 B`）与同步防漂移单测 [internal/mcp/skill_test.go](../../internal/mcp/skill_test.go)。
4. **版本源与文档**：`release/versions.json` 升级至 `0.57.0` / 契约 `45` / `android_version_code=59` / `source_commit=00c522b`，由脚本生成 4 个版本文件；同步 `README.md` 与 8 个 `docs/` 正式文档。

---

## 2. 已单测（定向单元测试、反向对照与审计门禁）

| 命令或检查 | 实际结果 |
| :--- | :--- |
| `./scripts/generate-version.ps1 -Check` | PASS（`release=0.57.0 contract=45 android_version_code=59`） |
| `$env:GOEXPERIMENT='jsonv2'; go test ./internal/mcp ./scripts/mcp-probe ./scripts/toolcatalog` | PASS（`internal/mcp` `0.708s`，`scripts/mcp-probe` `15.946s`，`scripts/toolcatalog` 无测试文件） |
| `$env:GOEXPERIMENT='jsonv2'; $env:GOOS='linux'; $env:GOARCH='arm64'; $env:CGO_ENABLED='0'; go build ./...` | PASS（`ARM64_BUILD_OK`） |
| `TestDiscoverySchemaStructureBaseline` | PASS（既有结构摘要 `4cb4cc65faf77577814fc61701de570bc046de2d402058f37b4685ba5271befa` 一字节未变） |
| `TestDiscoveryByteBudget` | PASS（`instructions=4,513 B`、`tools_list=19,348 B <= 20,000 B`、`descriptions=9,351 B`、`schemas=8,933 B`、`total=23,861 B < 25,000 B`） |
| `TestCatalogFingerprintBaseline` | PASS（新 14 工具目录指纹 `9436cce9a6b3dd202271b237184d42b56fbb5c70ce784144e4bfbffbd9bdc42c`） |
| `TestMobileUseSkillSync` | PASS（校验 frontmatter、14 工具全覆盖、关键姿势覆盖、禁词隔离与 `<= 16,384 B`） |
| **反向对照 1**（向 `skills/mobile-use/SKILL.md` 注入废弃词 `observation_id` 后跑 `TestMobileUseSkillSync`） | 预期 FAIL（`exit=1`，报告 `SKILL.md contains retired or internal term "observation_id"`），还原后复绿 |
| **反向对照 2**（将 `internal/mcp/schema.go` 一处 `"default": false` 改为 `"default": true` 后跑 `TestDiscoverySchemaStructureBaseline`） | 预期 FAIL（`exit=1`，摘要变为 `561f3d3c...`），还原后复绿 |
| 提案独立只读审阅（`research` subagent） | 首轮 3 Major / 5 Minor 全部采纳修订后复检 `CLEAN` |
| 正式文档独立只读审计（`research` subagent，覆盖全部 8 份 `docs/`） | `CLEAN`（无过程性措辞、无版本或语义漂移、全部相对链接与锚点有效） |

---

## 3. 已实测（产物构建、磁盘替换、实机覆盖安装与独立进程探针）

### 3.1 构建与双清单核验（干净工作树 `3030b02`）

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

两项核验均输出 `PASS`（`source_commit=3030b0254390cc14aaaa1e3ce73e175ce908bc61`、`source_dirty=False`、`release=0.57.0`、`contract=45`、`vc=59`、工具目录 `14/9436cce9a6b3dd202271b237184d42b56fbb5c70ce784144e4bfbffbd9bdc42c`、签名指纹 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`）：

| 制品（磁盘替换） | 字节数 | SHA-256 |
| :--- | ---: | :--- |
| `build/release/control.apk` | 23,153,893 | `7f894f939a7e4abb4ddedf10fa90862864551e8652914fe806f64390f9eeab2c` |
| `build/mcp-probe.exe` | 10,042,880 | `8f26c864548a16681099af44ded47d8c1c3b062d6a559a857b0088e2e7e894c0` |

### 3.2 手机同签名覆盖安装与启动核验

```powershell
adb install -r build/release/control.apk
adb shell dumpsys package com.mobileuse.vnext | Select-String "firstInstallTime|versionCode|versionName"
adb shell am start -n com.mobileuse.vnext/.MainActivity
adb forward tcp:18881 tcp:18880
adb forward tcp:18883 tcp:18882
Invoke-RestMethod http://127.0.0.1:18881/health
curl.exe -s -o NUL -w "%{http_code}" http://127.0.0.1:18883/mcp
```

- 覆盖安装前：`versionCode=58`、`versionName=0.56.0`、`firstInstallTime=2026-12-03 08:13:48`；
- 覆盖安装后：`Success`，`versionCode=59`、`versionName=0.57.0`、`firstInstallTime=2026-12-03 08:13:48`（不变，App 私有配置、密钥、账本与消息完整保留）；
- `/health` 返回 `{"status":"ok","contract_version":"45","service_instance_id":"30ca8f54-ef7d-44a1-bded-d42bf45789d4","release_version":"0.57.0"}`；
- 匿名请求 `http://127.0.0.1:18883/mcp` 返回 `401`。

### 3.3 Windows 独立进程探针验证（经双端口转发直连手机 HTTP MCP）

```powershell
./build/mcp-probe.exe -transport http-remote -config <本地私有探针配置> `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

最终结果：**`RESULT PASS`**，关键检查项：
- `PASS service_remote transport=http-remote contract=45 release=0.57.0`
- `PASS auth_missing status=401` / `PASS origin_denied status=403` / `PASS origin_allowed status=200` / `PASS wrong_token_rejected status=401`
- `PASS instructions bytes=4513 source_bytes=4513 source_match=true hidden_result_terms=absent protocol=2026-07-28`
- `PASS instructions_compat protocol=2025-11-25 bytes=4513 source_match=true hidden_result_terms=absent`
- `PASS tools count=14 source_count=14 legacy_absent=true hidden_result_terms=absent`
- `PASS catalog tools=14 names=set_equal description=identical schema=semantic_equal`
- `PASS catalog_manifest`（`build/release/manifest.json` 与 `build/host-tools-manifest.json` 均 `sha256=match`）
- `PASS catalog_fingerprint sha256=9436cce9a6b3dd202271b237184d42b56fbb5c70ce784144e4bfbffbd9bdc42c tools=14`
- 虚拟屏实机冒烟闭环全过：`status(can_start=true)` → `start(mode=virtual)` → `app(find/list session+primary/admission)` → `observe` → `snap` → `wait_for` → `shell` → `inspect` → `act(key=BACK)` → `end` → `cancel(can_start=true)`。

### 3.4 依赖方切换边界

- 本记录已明确区分：**磁盘替换**（`build/release/control.apk` 与 `build/mcp-probe.exe` 核验落盘）、**独立进程验证**（新探针直连手机 HTTP MCP `RESULT PASS`）与**依赖方切换**；
- 依赖方 Agent 宿主的 MCP 重连刷新与 `skills/mobile-use/SKILL.md` 安装由用户自行处理，不作为独立探针验收的一部分。

---

## 4. 未执行项与原因

- **全量测试脚本（`scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1`）**：未执行。本次变更仅涉及 MCP 发现文案、英文配套 Skill、版本常量与正式文档，零改动引擎/协议/设备/App 业务逻辑；按用户当次明确指示仅执行必要的定向单测与定向实机闭环验证。
- **端到端真实大模型行为评测（7 类场景在外部 LLM 上的误用率前后对比）**：未执行。属于后续实际使用中的持续观察项，不在本次发布闭环范围内。
