# `notify` 必填 `title` + `message`、`state=queued` 与 Zinc 展示验证记录

- **是否涉及实机**：是（OnePlus PKR110，序列号 `3B1F4SE75CY4B0NW`，Android 16，非 root）。
- **实现提交**：`706d56eb8a51c639f5bc015b1078ed0a12721293`（`706d56e`）。
- **归档提案**：[notify-title-message-and-queued/README.md](../proposals/implemented/notify-title-message-and-queued/README.md) · [Zinc 静态预览](../proposals/implemented/notify-title-message-and-queued/preview/index.html)。
- **发行版本**：`0.97.0` / 共同契约 `71` / `android_version_code 103` / 工具目录指纹 `14 / 7d6648e655eabc5a7a972c9e5e8ef08ce39fa0314802c97b291880786bc6fcef`。

---

## 1. 分层结论（已实现 / 已单测 / 已实测）

| 层次 | 范围与结论 |
| --- | --- |
| **已实现** | `POST /api/notify` 必填非全空白 `title`（1–128 码点）+ `message`（1–4096 码点，废除 `text`，无默认值，`invalidDecode` 保持不动）；成功返回 `notification.state="queued"`；`/v1/control/sync` `messages[]` 升级为 `{id,seq,title,message,created_at}`；服务端与 App `messages.json` 写 `version: 2` 且兼容读 `version: 1`；Android 纯 Java `MessageStoreCodec` 与四处 Zinc 界面适配；12 份正式 `docs/`、MCP Schema/指引、`SKILL.md` 与 `eval/` 同步。独立只读提案审阅复检 `CLEAN`，独立只读文档审计 `CLEAN`（12/12）。 |
| **已单测** | `generate-version -Check`、`GOOS=linux GOARCH=arm64 go build ./...`、`scripts/test-nonengine.ps1`（20/20 包）、`scripts/test-engine.ps1`（1,213 顶层用例 / 16 组）、`android-control/test.ps1`（全部纯 JVM 含 `MessageStoreCodecTest` + 跨语言 `internal/android` + Vitest 115 项）、`eval` pytest（84 项）全量通过，覆盖 3 项反向对照（`state=queued`、v1 兼容加载、拒绝旧键 `text`）与隐私边界（日志不含 `title`/`message`）。 |
| **已实测** | OnePlus PKR110 同签名保数据覆盖安装 `0.97.0 / 103`；`/health` 返回 `0.97.0 / 71`；`POST /api/status {}` 认证通过且 `can_start=true`；HTTP `POST /api/notify` 验证契约 70 返 `409 contract_mismatch`、旧键 `text` 返 `422 invalid_request`、空白 `title` 返 `422 invalid_request`、合法 `title+message` 返 `200` `outcome=executed` `saved=true` `notification.state="queued"`（`M1796342999318`）；手机 HTTP MCP（`2026-07-28`）验证旧键 `text` 返 `isError=true` `error invalid_request`、合法 `title+message` 返 `isError=false` `notify id=M1796342999319 saved=true state=queued`；替换并核验 Windows `build/mcp-probe.exe` 后经双端口转发独立跑通 `-suite smoke -result-mode both`，返回 `RESULT PASS`。 |

---

## 2. 自动化回归与审计证据（主代理亲自执行）

环境：Windows 主机，`go1.27.1`（`GOEXPERIMENT=jsonv2`），JDK 17，Node/pnpm，Python `eval/.venv`。

```powershell
pwsh -NoProfile -File scripts/generate-version.ps1 -Check
$env:GOEXPERIMENT='jsonv2'; $env:GOOS='linux'; $env:GOARCH='arm64'; $env:CGO_ENABLED='0'; go build ./...
pwsh -NoProfile -File scripts/test-nonengine.ps1
pwsh -NoProfile -File scripts/test-engine.ps1
pwsh -NoProfile -File android-control/test.ps1
& eval\.venv\Scripts\pytest.exe eval/tests -q
```

| 检查项 | 实际结果 |
| --- | --- |
| `scripts/generate-version.ps1 -Check` | `version source consistent: release=0.97.0 contract=71 android_version_code=103` |
| `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | `exit 0` |
| `scripts/test-nonengine.ps1` | `20/20` 非引擎包全绿（耗时 `38s`，`scripts/mcp-probe` `23.679s`、`internal/mcp` `10.176s`） |
| `scripts/test-engine.ps1` | `1213` 顶层用例 / `16/16` 互斥分组全绿（总墙钟 `136.5s`） |
| `android-control/test.ps1` | 全量纯 JVM 测试通过（含 `MessageStoreCodecTest passed`、`MessageListTest passed`、`MessageBannerLogicTest passed`）、`AndroidNodeAdapterTest PASS`、`internal/android` `0.054s`、Vitest `2 passed (2) / 115 passed`（`source-guard` 7 + `App.test.tsx` 108） |
| `eval/.venv/Scripts/pytest.exe eval/tests -q` | `84 passed in 45.27s` |
| 独立只读 `docs/` 审计（Gemini Helium High） | 12/12 正式文档 `CLEAN`（无过程性措辞、无断链、版本号与工具目录指纹完全一致） |

---

## 3. 发布产物、磁盘替换与独立进程验证

均由主代理在干净实现提交 `706d56e` 上亲自执行：

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
```

| 产物 / 清单 | 核验结果 |
| --- | --- |
| 工具目录指纹（`scripts/toolcatalog`） | `14` 项，`7d6648e655eabc5a7a972c9e5e8ef08ce39fa0314802c97b291880786bc6fcef` |
| `build/release/control.apk` | `24,825,224` 字节，SHA-256 `279baeb77defa9604b40f1330bfade1632cfb266dc761a016c5e1646b2c842d8`，`versionCode=103` / `versionName=0.97.0`，签名证书 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7` |
| `build/release/manifest.json` | `PASS`（`source_commit=706d56eb8a51c639f5bc015b1078ed0a12721293`，`source_dirty=false`，`maintenance_evidence=false`，文件 SHA-256 `f04885566090f2f58a1b7d8865f2a070631e34cde275b258d713650970f319e9`） |
| Windows `build/mcp-probe.exe`（磁盘替换） | 已从同提交 `706d56e` 构建并替换磁盘文件，`10,700,800` 字节，SHA-256 `0cee512f8cd883571a3dfd48e2151a059fc9003886c60c22dcb6de9e27fe545b`；`build-host-tools.ps1 -VerifyOnly` 返回 `PASS` |

---

## 4. OnePlus PKR110 实机闭环与独立探针验证

- **目标核对与转发归属**：`adb devices -l` 确认唯一在线设备为 `3B1F4SE75CY4B0NW`（`brand=OnePlus`，`model:PKR110`）；读取用户级 `MOBILE_USE_TEST_TOKEN_ONEPLUS`（不回显、不入参数/日志）。保留原有 `18883 -> 18882`（MCP）与 `18881 -> 1888`（未触碰），为设备服务临时分配 `tcp:0 -> tcp:18880` 并在结束时移除。
- **同签名保数据覆盖安装**：
  - `adb -s 3B1F4SE75CY4B0NW install -r build/release/control.apk` → `Success`（安装前为 `102 / 0.96.0`，安装后 `dumpsys package` 为 `versionCode=103 / versionName=0.97.0`，在用 `base.apk` SHA-256 `279baeb7...` 与清单逐字节一致；未卸载、未清库）。
  - `adb -s 3B1F4SE75CY4B0NW shell am start -W -n com.mobileuse.vnext/.MainActivity` → `Status: ok`、`LaunchState: COLD`。
- **HTTP 服务与 `notify` 最小闭环**：
  - `GET /health` → `{"status":"ok","contract_version":"71","service_instance_id":"537983f2-c58b-4ea5-8806-238ebb75ea40","release_version":"0.97.0"}`。
  - `POST /api/status {}`（契约 `71`，原密钥 Bearer）→ `200`，`can_start=true`，`cleanup.state=complete`（原密钥配对跨覆盖安装保留有效）。
  - `POST /api/notify`（契约 `70`）→ `409 contract_mismatch`。
  - `POST /api/notify`（契约 `71`，`{"text":"legacy"}`）→ `422 invalid_request`（`"请求参数不符合工具契约"`）。
  - `POST /api/notify`（契约 `71`，`{"title":"   ","message":"blank"}`）→ `422 invalid_request`（`"notify 的 title 不能为空或全空白"`）。
  - `POST /api/notify`（契约 `71`，合法 `title+message`）→ `200`，`{"operation_id":"P4476_1","outcome":"executed","message_id":"M1796342999318","saved":true,"notification":{"state":"queued"}}`。
- **手机 HTTP MCP（`2026-07-28`）`notify` 闭环**：
  - `tools/call notify {"text":"legacy"}` → `isError=true`，`result v4 err / error invalid_request "请求参数不符合工具契约"`。
  - `tools/call notify {"title":"0.97.0 MCP 实机验证","message":"..."}` → `isError=false`，`result v4 ok op=P7973_1 / notify id=M1796342999319 saved=true state=queued`。
- **独立进程 Windows 探针验收**：
  - 在仓库外 `$env:TEMP` 生成临时配置，运行 `./build/mcp-probe.exe -transport http-remote -config $cfg -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both`：
  - 返回 `RESULT PASS`（覆盖 `service_remote contract=71 release=0.97.0`、鉴权与 Origin、`instructions 16269B` 三版本一致、`2026-07-28`/`2025-11-25`/`2025-06-18` 会话与 `DELETE 204 / reuse 404`、14 工具目录与双清单 SHA-256 一致、以及虚拟屏 `start`/`app_find`/`app_list`/`observe`/`snap`/`wait_for`/`shell`/`inspect`/`act`/`end`/`cancel` 完整闭环）。
  - `finally` 中已删除仓库外临时配置（`temp_exists=False`）并移除本次临时 `18880` 端口转发，原有 `18883` 与 `18881` 保持不变。

---

## 5. 未覆盖项与责任边界

1. **手机物理屏幕视觉核验与非 root 私有文件直读**：未对手机屏幕上的顶部横幅、系统通知、消息中心与首页卡片做人工截屏对比，亦未在非 root OnePlus 上直接读取 App 私有目录 `files/messages.json`；上述渲染与 v1/v2 存储迁移逻辑由 `MessageStoreCodecTest`、`MessageListTest`、Vitest 115 项与 Go `store`/`engine` 单测覆盖。
2. **外部依赖 Agent 宿主切换**：IDE / 第三方 MCP 客户端的重连、工具目录刷新与本地 Skill 副本更新由用户自行处理，独立于本次磁盘替换与独立探针验收。
