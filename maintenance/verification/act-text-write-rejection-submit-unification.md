# 0.108.0 `act.text` 拒写交付、读回降级提交与 `submit` 单字段收口验证记录

涉及实机。2026-12-30，Xiaomi 24117RK2CC（Redmi，Android 16 / SDK 36，虚拟屏），Windows amd64，PowerShell，Go 1.27.1，`GOEXPERIMENT=jsonv2`，Python 3.13.15（`eval/.venv`）。实现提交 `6894a4fe6ab4083b33699a0bda213cbf5cb6c933`，共同契约 `78`（由 `77` 升级），`android_version_code` `114`。归档提案：[act-text-write-rejection-submit-unification.md](../proposals/implemented/act-text-write-rejection-submit-unification.md)。

## 1. 范围与审阅

按用户确认提案（R3：方向 A + 2C + 3B + 3C）在单次契约升级（`77 → 78`）内交付三项联动变更：
1. **控件拒写现场交付（方向 A）**：原生 Shizuku 与遗留 `u2.jar` 路径下 `CandidateCount==1 && Issued && !Accepted` 均跳过读回轮询（`GetTextOnDisplay` 调用次数为 `0`），禁止凭 `*value == expected` 将空串或非空写入判为成功、绝不进入提交；返回 `409 text_result_uncertain`（`outcome=uncertain`、`stage=write`、`reason=write_rejected`、`candidate_count=1`、无读回 warning），原会话有效且未超时时以写入返回时刻锚定 `ActTextWrite` 档判稳交付新 `ready O`（首次交付成功省略 `recovery`，失败/重放/`status(P)` 投影 `observe(P, retired)`；STOP 返回 `409 control_revoked` 且不附 `candidate_count`；活会话工作到期保留 `write_rejected` 与 `candidate_count=1`）。
2. **读回不符/不可用降级放行提交（2C）**：`accepted=true` 时废除 `stage=verify` 的 `409 text_submit_not_executed`（删除 `textVerifyError` / `textSubmitVerifyError`），`readback_mismatch` 与 `readback_unavailable` 均记入运行期 `warnings` 后继续进入提交阶段；`submit="n..."` 移除对输入框的二次读回校验，依赖按钮自身新鲜帧重验；`submit="enter_key"` 去掉内容全等门槛，保留前台、单次限时存活/持焦复核（`getTextOnDisplayBounded`）、遗留重绑回写、无双焦点冲突复核与晚发 `stage=verify` warning 对称补记。
3. **单一可选 `submit` 字段（3B）与回车换行提醒（3C）**：`/api/act` 与 MCP `act` 的 `text` 分支废除 `auto_submit`/`submit_ref`（按 `422 invalid_request` 未知字段拒绝），收口为单一可选 `submit`（省略只写；`"enter_key"` 或 `^n[1-9][0-9]*$`，≤64 字节）；控制同步 `work.auto_submit`/`work.submit_target` 线格式保持不变；`submit="enter_key"` 后观察零额外 RPC 检测单换行插入并记录 `text_enter_newline`（`stage=submit`、`reason=newline_inserted`），`MaxWarnings` 升至 `5`，同步 MCP `ServerInstructions`、`act` Schema/描述、`result v4` 10 级 JIT `note`、`skills/mobile-use/SKILL.md`、`scripts/mcp-probe`、`eval/`、`android-control/test-target/` 与全部正式文档。

独立审阅与审计记录：
- **提案独立只读审阅**：初审提出 4 项 High、4 项 Medium、4 项 Minor，全部采纳修订后二轮复检 `CLEAN`。
- **跨包只读实现审查**（`Gemini Helium (High)`）：提出 1 项 Medium（2C 下验证超时后进入 `dispatchTextEnterSubmit` 时两次 `GetTextOnDisplay` 传裸 `work.Ctx` 可能在持续卡死时等待 15–20s）与 1 项 Low（若干注释仍提旧字段名）。采纳 Medium 并增补 `getTextOnDisplayBounded`（限 `textVerifyMaxElapsed` 且保留 `textSubmitWorkUsable` 优先）及 `TestTextVerifyReadbackTimeoutBothTiers/auto_persistent_timeout` 回归；清理了已修改的 `text_submit.go`/`text_stage.go` 过期注释，未改动文件的注释留待后续避免无关扩散。
- **正式文档独立只读审计**（`Gemini Helium (High)`，遵循 `AGENTS.md` 第 15 条）：审计全部 12 份 `docs/*.md` 及 `README.md`/`README.zh-CN.md`，首轮指出 `docs/release.md:37` 的 `source_commit` 滞后与 `docs/interface.md:480` 既有坐标 `text` 冲突焦点表述矛盾，两处修正后复检 `CLEAN`。

## 2. 主机全量验证（主代理亲测）

代码与文档收敛后，由主代理亲自执行全部回归（注：`internal/engine/text_write_rejection_submit_test.go` 的 16 个首红子用例均已在改动引擎生产代码前确认先红，改后转绿）：

```powershell
$env:GOEXPERIMENT='jsonv2'
./scripts/generate-version.ps1 -Check
$env:GOOS='linux'; $env:GOARCH='arm64'; $env:CGO_ENABLED='0'; go build ./...
Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED
go vet ./...
./scripts/test-nonengine.ps1
./android-control/test.ps1
./scripts/test-engine.ps1
Push-Location eval; ./.venv/Scripts/pytest.exe tests; Pop-Location
```

真实结果：
- `./scripts/generate-version.ps1 -Check`：`version source consistent: release=0.108.0 contract=78 android_version_code=114`。
- `linux/arm64` 交叉编译与 `go vet ./...` 退出码 `0`；`go run ./scripts/toolcatalog` 返回 `count=14`、`sha256=5b341774621ddf3e1b2b0305b140f50605c72711cb83f48b0c5bb8e21446c4a1`。
- `./scripts/test-nonengine.ps1`：20 个非引擎 Go 包全部通过（含 `internal/protocol`、`internal/client`、`internal/httpapi`、`internal/mcp`、`internal/eventlog`、`scripts/mcp-probe`）。
- `./android-control/test.ps1`：41 项 JVM 测试、Go `AndroidNodeAdapterTest` 与 Web Vitest `115 passed (2 test files)` 全部通过。
- `eval` 离线套件：`85 passed in 33.90s`（全量运行补捉并修正了 `eval/tests/test_decisions.py:57` 与 `eval/tests/test_transfer.py:40` 残留的 `submit=True` 后 85/85 全绿）。
- `./scripts/test-engine.ps1`：1,264 个顶层用例、16 个互斥分组全部通过（墙钟 `156.8s`；首轮发现 `TestTextFinishedUncertainPlansObserveForFirstStatusAndDuplicate` 仍以 `Accepted:false` 模拟无交付 `uncertain`，更新为 `ErrTextResultInvalid` 后 16 组全绿）。

## 3. 产物构建、清单核验与手机安装

基于干净已提交实现 `6894a4fe6ab4083b33699a0bda213cbf5cb6c933` 构建并核验双清单（序列号与凭据不入库）：

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
adb -s $serial install -r build/release/control.apk
adb -s $serial shell monkey -p com.mobileuse.vnext -c android.intent.category.LAUNCHER 1
adb -s $serial shell sha256sum $installedApkPath
Invoke-RestMethod http://127.0.0.1:18881/health
```

真实结果：
- 手机清单与主机清单均 `PASS`（`source_dirty=False`、`source_commit=6894a4fe6ab4083b33699a0bda213cbf5cb6c933`、`release=0.108.0`、`contract=78`、`vc=114`、`tool_catalog=14/5b341774621ddf3e1b2b0305b140f50605c72711cb83f48b0c5bb8e21446c4a1`、签名证书 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`）。
- `build/release/control.apk` 大小 `25,218,440` 字节，SHA-256 为 `47ba170a7bd2e57409da55e7114af5a97757e4164e104f6a52b67b4b4d5b262a`。
- `build/release/manifest.json` SHA-256 为 `56ea89e1c91e889aee9e8ac0ce0ff6b4b8ff82444e71aa1e46dd5a2519279375`。
- Xiaomi `24117RK2CC`（Redmi，Android 16 / SDK 36）从 `0.107.0/113` 同签名覆盖安装至 `0.108.0/114`，保留 App 私有数据，原 `MOBILE_USE_TEST_TOKEN_REDMI` 直接有效；设备已装 `base.apk` SHA-256 与构建产物逐字节一致；`/health` 返回 `release_version="0.108.0"`、`contract_version="78"`、`status="ok"`，匿名 `/mcp` 返回 `401`，认证 `status` 返回 `can_start=true`。

## 4. Windows 探针磁盘替换与独立进程验证

- **磁盘替换**：同提交 `6894a4fe6ab4083b33699a0bda213cbf5cb6c933` 构建并替换 `build/mcp-probe.exe`（`10,838,016` 字节，SHA-256 `fa195b3b840c5c0edc81b6e8b5a388d656c65a266446a9ca022e126233c37559`），`build/host-tools-manifest.json` 核验 `PASS`。
- **独立进程验收**：建立 Redmi ADB 双端口转发（`18881→18880` 服务端口、`18883→18882` HTTP MCP 端口），按工程约束第 26 条读取 `MOBILE_USE_TEST_TOKEN_REDMI` 于仓外创建临时配置并在 `finally` 删除，执行：

```powershell
./build/mcp-probe.exe -transport http-remote -config $tmpCfg -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

  独立探针退出码 `0`、`RESULT PASS`：核验 `release=0.108.0` / `contract=78`、三协议版本（`2026-07-28`/`2025-11-25`/`2025-06-18`）、`ServerInstructions` 5,451 B 源码一致、双清单指纹与 14 工具目录逐字节一致、虚拟屏完整生命周期（`start`/`app`/`observe`/`snap`/`wait_for`/`shell`/`diagnose`/`timeline`/`inspect`/`act(BACK, image=true)`/`end`/`cancel`），最终 `can_start=true`。
- **依赖方切换**：外部 Agent 宿主的 MCP 配置刷新、重连与本地 Skill 副本同步按约定由用户自行处理，独立于本次磁盘替换与独立探针验证。

## 5. Redmi 实机行为闭环（隔离探针 + 真实 App 复核）

在 Xiaomi `24117RK2CC`（Redmi，Android 16）虚拟屏经 `127.0.0.1:18881`（契约 `78`）与 `127.0.0.1:18883/mcp` 完成两层实机闭环，未收录原始设备树、截图或个人数据：

1. **隔离探针 App 12 组实机矩阵（`com.mobileuse.probe`）**：
   - 使用 `./scripts/build-probe.ps1 -Isolated` 构建并覆盖安装 `android-control/build-probe/test-target/probe.apk`，运行 `python android-control/test-target/text_redesign_cases.py`（实机过程同步修复了该验证驱动残留的契约 73 嵌套 `operation` 载荷、exact-token 定位及 HyperOS 下 `clear_auto_blur` 根视图可聚焦失焦夹具，不涉及控制 APK 或探针二进制变更）。
   - 真实结果：`{"pass": true, "count": 12}`（耗时 `1m26s`）：
     - `write_rejected_false`：废除键 `auto_submit`/`submit_ref` 均返回 `422 invalid_request` 且保持原 `O` 有效；`editor_reject` 与无障碍恒空 `editor_reject_empty` × 非空 `"new"` / 空串 `""` × 只写 / `submit="enter_key"` / `submit="n..."` 共 **12 项全过**（均返回 `409 text_result_uncertain`、`stage=write`、`reason=write_rejected`、`candidate_count=1`、新 `ready O`、省略 `recovery`、无读回 warning、`replay`/`status(P)` 投影 `observe(P, retired)`、且物理计数 `enter_key_calls=0`、`submit_btn_clicks=0`）。
     - `richtext_normalize` & `clear_hint_unexposed` & `decorated_prefix`（7 项）：`accepted=true` 读回不符（空白归一化、截断、前缀装饰、不可用/hint 未暴露）均记录 warning 并放行 `submit="enter_key"` / `submit="n..."` 返回 `200 executed`；多行框 `submit="enter_key"` 插入换行时命中 `text_enter_newline`（`stage=submit`、`reason=newline_inserted`）。
     - `clear_auto_blur`、`dual_focus_ref_and_submit`、`dual_focus_coord_delayed`、`clear_hint_match`、`clear_null_id_churn`、`fake_box_jump`、`boundary_non_editable_and_password` 及 `mcp_modes_parity`（`text`/`structured`/`both` 三模式 12 项校验）全部通过。
2. **原报告真实 App 复核（MT 管理器 `bin.mt.plus` 跳转路径输入框）**：
   - 在虚拟屏打开 `bin.mt.plus` 并点击顶部路径栏调出“跳转”输入框（实测无障碍 `focused=true`、`value==""`）。
   - 非空写入 `act(kind="text", text="abc")`（`PmtNonEmpty_f11a6f`）：返回 `HTTP 409`、`outcome="uncertain"`、`code="text_result_uncertain"`、`stage="write"`、`reason="write_rejected"`、`candidate_count=1`、`dispatch={"focus":"not_attempted","write":"dispatched","submit":"not_attempted"}`、`warnings=[]`，并当场交付新 `ready O`、省略 `recovery`。
   - 空串写入 `act(kind="text", text="")`（`PmtEmpty_df3a2a`，原 `0.107.0` 误报 `200 ok`）：复用新 `ready O` 发起后同样返回 `HTTP 409`、`outcome="uncertain"`、`code="text_result_uncertain"`、`stage="write"`、`reason="write_rejected"`、`candidate_count=1`、`warnings=[]`，交付新 `ready O`、省略 `recovery`。
   - 按 `BACK` 退出弹窗后 `end` 结束会话，最终 `status` 返回 `can_start=true`，并移除全部本次创建的临时 ADB 转发与仓外探针配置。

## 6. 未在实机执行项与原因

- **正式发行包 `service.log` 逐行直读**：正式签名发行版控制 App 为非 debuggable，`adb shell run-as` 不可直读私有日志；`accepted=false` 零 `GetTextOnDisplay` 轮询、`write_rejected` 交付失败/STOP/活会话到期冻结、遗留 `u2.jar` 路径重绑回写及提交期持久读回超时退出（`getTextOnDisplayBounded`）均由 `internal/engine` 单元测试覆盖。
- **小红书等其他第三方 App 抽样**：本次真实 App 实机验证已覆盖原缺陷报告的 MT 管理器 `bin.mt.plus`，带装饰前缀/改写的提交放行由隔离探针 `decorated_prefix`（7 项）与 `richtext_normalize` 实机覆盖，未对第三方社交平台执行写入。
