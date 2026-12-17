# 验证记录：0.78.0（重整 0.71.0 后 MCP 发现指引、Schema 风格、Skill 与 eval 数组查询修复）

- **日期**：2026-12-18
- **发行版本**：`0.78.0` / 共同契约 `57` / Android `versionCode 82`
- **实现提交**：`3f00142f7d5fc639baa8be3490d81bfcd6cf53db`（`3f00142`）
- **归档提案**：[guidance-realignment-post-071.md](../proposals/implemented/guidance-realignment-post-071.md)
- **构建与测试主机**：Windows amd64，Go `1.27.1`（`GOEXPERIMENT=jsonv2`），JDK 17，pnpm `11.21.0`，Python `eval/.venv`
- **实机设备**：OnePlus `PKR110`（Android 16 / SDK 36，非 root，序列号 `3B1F4SE75CY4B0NW`）

---

## 1. 先红复现与缺陷回归（已实现 / 已实测）

修改 `eval/mobile_use_eval/scenarios.py` 前，先在 `eval/tests/test_behavior.py` 新增 `test_app_find_array_and_scalar_matching` 并执行：

```powershell
eval/.venv/Scripts/pytest.exe eval/tests/test_behavior.py -k test_app_find_array_and_scalar_matching -q
```

- **修复前（红）**：
  1. 标量 `" "` 误命中人工拼接串 `"测试应用 " + APP` 中的空格（返回 `total=1` 而非 `0`）；
  2. 数组 `["其他", "测试应用"]` 在 `scenarios.py:466` 触发 `AttributeError: 'list' object has no attribute 'lower'`。
- **修复后（绿）**：同一回归用例及全套离线测试 `eval/.venv/Scripts/pytest.exe eval/tests -q` 共 `65 passed`；同时验证 `inspect_ai.util._json.JSONSchema.model_validate` 对全部 14 个工具 Schema 解析通过、零原始控制/空白字符，`app.properties.query` 投影为纯二分支 `anyOf`（`string | array`）。

---

## 2. 发现目录与 Skill 体积对照（已实测）

| 指标 | 基线（0.77.0 / `0b651c0`） | 变更后（0.78.0 / `3f00142`） | 变化 |
| --- | --- | --- | --- |
| `skills/mobile-use/SKILL.md`（LF） | `15,564 B` | `13,584 B` | `-1,980 B`（低于 `15,000 B` 目标与 0.71.0 基线 `13,794 B`） |
| `ServerInstructions()` | `17,843 B` | `18,297 B` | `+454 B` |
| `tools/list` JSON | `38,628 B` | `39,775 B` | `+1,147 B`（`descriptions=17,981 B`、`schemas=20,648 B`） |
| MCP 发现合计（`TestDiscoveryFootprint`） | `56,471 B` | `58,072 B` | `+1,601 B` |
| 14 工具目录指纹（`scripts/toolcatalog`） | `3459defc…` | `55dafed6b0eb89d7cd6973f7ebfd24d04a377f96449e9f1837ea7ec0669ffe8c` | 已同步 |

---

## 3. 审查与全量离线测试（已验证）

### 3.1 独立只读审查

- **提案审阅（独立只读 subagent）**：首轮提出 4 项必须修正、5 项建议与 2 项微调，逐项修订后复检**通过**（74 条相对链接 0 断链）。
- **正式文档审计（独立只读 subagent，AGENTS.md 第 15 条）**：审计全部 8 份变更 `docs/`（`mcp.md`、`integration.md`、`release.md`、`architecture.md`、`benchmark.md`、`control-protocol.md`、`interface.md`、`runbook.md`）；发现 `docs/interface.md:76` `error.details.dispatch` 仍写固定三键（滞后于同文档第 442 行与代码），附记第 251/867 行字段顺位表头；全部最小修正后复检结论 **`CLEAN`**（98 条相对链接与锚点全部有效，0 过程性措辞，版本源与指纹一致）。

### 3.2 主代理集中全量测试

| 命令 | 结果 |
| --- | --- |
| `pwsh -NoProfile -File scripts/generate-version.ps1 -Check` | PASS（`release=0.78.0 contract=57 android_version_code=82`） |
| 干净导出目录：`GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | PASS（规避仓库忽略目录 `build/ref-bench-old` 与 `build/_layer-test-42b6fa1`） |
| 干净导出目录：`pwsh -NoProfile -File scripts/test-nonengine.ps1` | PASS（18 个非引擎包：16 通过 + 2 无测试文件，含 `internal/mcp`、`scripts/mcp-probe` 全部新守卫与反向破坏用例） |
| `pwsh -NoProfile -File scripts/test-engine.ps1` | PASS（1,028 个顶层用例 / 16 互斥组全绿，wall time `117.1s`） |
| `pwsh -NoProfile -File android-control/test.ps1` | PASS（27 项 JVM 测试 + Vitest 2 文件 91 项通过） |
| `eval/.venv/Scripts/pytest.exe eval/tests -q` | PASS（`65 passed`） |

---

## 4. 同源构建、双清单核验与交付区分（已实测 / 已验证）

### 4.1 产物与双清单（在干净实现提交 `3f00142` 构建）

| 阶段 | 命令与结果 |
| --- | --- |
| 手机 APK 构建与清单核验 | `pwsh -NoProfile -File scripts/build-release.ps1` & `pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` → `PASS` |
| Windows 主机探针磁盘替换与清单核验 | `pwsh -NoProfile -File scripts/build-host-tools.ps1` & `pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly` → `RESULT PASS` & `PASS` |

- `source_commit`：`3f00142f7d5fc639baa8be3490d81bfcd6cf53db`（两端均 `source_dirty=false`）
- `control.apk`：`23,825,800 B`，SHA-256 `d94fb9ccac3c006daba044214475733853295be00da7a12ded96371ceade06d3`，签名证书 SHA-256 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`
- `build/mcp-probe.exe`（Windows 磁盘替换）：`10,241,024 B`，SHA-256 `5570c44a657e41a9631d352f4ed5e41621d8112c2f835bbf6ba17ded374dd998`
- `tool_catalog`：`14` / `55dafed6b0eb89d7cd6973f7ebfd24d04a377f96449e9f1837ea7ec0669ffe8c`

### 4.2 手机单 APK 同签名覆盖安装

- 安装前核对 `3B1F4SE75CY4B0NW`（`OnePlus PKR110`）既有转发 `tcp:18881->tcp:18880`、`tcp:18883->tcp:18882`，旧版本 `0.77.0 / versionCode 81`，`firstInstallTime=2026-12-03 08:13:48`，`can_start=true`（无残留活动会话）。
- 执行 `adb -s 3B1F4SE75CY4B0NW install --no-incremental -r build/release/control.apk` 成功：
  - `versionName=0.78.0`、`versionCode=82`；
  - `firstInstallTime=2026-12-03 08:13:48` 保持不变（保留 App 私有配置、配对、账本与本地数据）；
  - 机内 `base.apk` SHA-256 为 `d94fb9ccac3c006daba044214475733853295be00da7a12ded96371ceade06d3`（与清单一致）。
- 启动 `com.mobileuse.vnext/.MainActivity` 后核验：
  - `GET /health`：`{"status":"ok","contract_version":"57","service_instance_id":"eec88e68-1b6c-4fe0-9670-0f4a7dc0699c","release_version":"0.78.0"}`；
  - `POST /api/status`：`can_start=true`、`session.state=ended`。

### 4.3 Windows 新探针独立进程验证

- 使用环境变量 `MOBILE_USE_TEST_TOKEN_ONEPLUS` 在仓库外临时目录生成探针私有配置（运行完毕即删除，`temp_config_deleted=True`，未回显或写入仓库/日志）。
- 以磁盘替换后的 `build/mcp-probe.exe` 经双端口转发依次执行 `-result-mode text`、`both`、`structured`：

```powershell
.\build\mcp-probe.exe -transport http-remote -config <temp_config> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -result-mode <text|both|structured>
```

- **结果**：三种模式全部 **`RESULT PASS`**，均核验通过：
  - `2026-07-28` `server/discover`（`instructions bytes=18297 source_match=true`、`versions=2026-07-28,2025-11-25,2025-06-18 order=exact`）；
  - `2025-11-25` 与 `2025-06-18` 兼容有会话流程（`tools=14`、`session_id=present`、`delete=204`、`reuse=404`）；
  - 14 工具名称/描述/Schema 语义一致、全目录无数组型 `type` 与 `const`、`app.properties.query` 二分支 `anyOf` 与正反实例、`act.text` `if`/`then` + `enum: [true]`、双清单指纹一致；
  - 完整实机虚拟屏闭环（`start`、`app_find`/`app_find_empty`/`app_list`/`app_list_primary`/`app_admission`、`observe`、`snap`、`wait_for`、`shell_projection`、`timeline_projection`、`inspect`、`act`、`end`、`cancel`）。
- 探针结束后复核 `/api/status`：`can_start=true`、`session.state=ended`。

### 4.4 交付边界与未覆盖项

- **已区分**：① Windows 磁盘替换（`build/mcp-probe.exe` + `build/host-tools-manifest.json`）已完成；② 独立探针进程验证（3 模式）已完成；③ **依赖方 Agent 宿主重连、工具目录刷新与本地 Skill 副本更新由用户自行处理**，不在本次自动化修改范围内。
- **未覆盖项与原因**：本次未执行真模型 E2E/A/B 评测批次（提案 §2/§7.2 明确排除）；未在第二台测试机（Redmi）重复覆盖安装（本次变更仅涉及 MCP 发现目录、Schema 方言、Skill 与主机侧 eval，不涉及设备 ROM 差异路径）。
