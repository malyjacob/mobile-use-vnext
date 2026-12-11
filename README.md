# mobile-use-vnext

> **把整套 Android AI 控制能力装进一个 APK —— 独立后台虚拟屏运行、只读实时预览、低 Token 树差分、物理级即时 STOP，原生开箱支持 Streamable HTTP MCP。**

![Release](https://img.shields.io/badge/release-v0.67.0-2563eb?style=flat-square)
![Contract](https://img.shields.io/badge/contract-v51-0ea5e9?style=flat-square)
![Android](https://img.shields.io/badge/Android-16%2B%20(API%2036)%20%7C%20ARM64-3ddc84?style=flat-square)
![Go](https://img.shields.io/badge/Go-1.27.1%20(jsonv2)-00add8?style=flat-square)
![MCP](https://img.shields.io/badge/MCP-Streamable%20HTTP-7c3aed?style=flat-square)
![License](https://img.shields.io/badge/license-MIT-22c55e?style=flat-square)

`mobile-use-vnext` 是一套专为 AI Agent 打造的 **Android 端上自托管设备控制服务**。只需在手机安装一个正式签名的控制 App（`com.mobileuse.vnext`），即可在手机本机自动拉起 **Go 控制引擎**、**Streamable HTTP MCP 适配器** 与固定 **uiautomator 制品**，通过 Shizuku（支持免 Root 的 Shell 模式与 Root 模式）安全地让大模型接管应用操作，同时把最终控制权牢牢留在你的手中。

> **🚀 新手 / 非编程用户？直接看这里！**
>
> 👉 **[【零基础安装与接入教程】docs/quickstart.md](docs/quickstart.md)**
>
> 无需编程基础与开发环境，5 分钟完成 **Shizuku 激活 + 控制 App 安装**。教程提供两条极简路径：
> 1. **手机端免电脑直连**（以 [RikkaHub](https://rikka-ai.com) 为例，复制地址与密钥即可对话控机）；
> 2. **电脑端 USB 调试 + 复制即用 AI 提示词**（把内置提示词发给 Cursor / Claude / Antigravity 等客户端，让 Agent 自己帮你配置好 ADB 与 MCP）。

---

## 为什么选择 mobile-use-vnext？

| 核心能力 | 带给你的实际价值 |
| --- | --- |
| **📱 独立虚拟屏 + 只读实时预览** | AI 在后台独立虚拟屏中运行任务，**不抢占、不打扰**你正在使用的主屏幕；开启「虚拟屏实时预览」后可随时全屏或悬浮小窗“监工”，也支持一键切换到「主屏共享」。 |
| **🎞️ Raw 抓帧 + 连续画面观察** | 底层截图改为无压缩 Raw RGBA/RGBX 直采与直接切片缩放，单帧读取更快；`watch` 在单次调用内按 `0.5`/`1`/`2 fps` 采 `2–12` 帧，返回带 `#1..#N` 帧号的单张分镜 JPEG（长边 ≤`2048px`），并在摘要中给出相对时间偏移，适合看视频、动画与加载过程。 |
| **📦 单 APK 端上自部署** | 正式签名 APK 内嵌 Go 设备服务、`device-mcp` 与固定 `u2.jar` / `applist.dex`。手机打开 App 即可一键启停双服务，无需在手机折腾 Python、Node 或手工后台脚本。 |
| **🪶 Compact 压缩树 + 多基线 Delta** | 自动裁剪装饰图、细条与匿名包装壳，合并无字可点击容器为 `button`，并用 5 槽位基线池 + `tree v5` 差分压缩传输，**大幅减少界面树 Token 消耗**；需要确认画面时按需附带 JPEG 截图或连续分镜。 |
| **🛑 三路物理级即时 STOP** | App 首页底部按钮、通知栏常驻控制、桌面悬浮窗统一绑定独立 `/v1/control/stop` 边界。按下立即撤权、终止新派发并释放/回收虚拟屏资源，不等待网络或后台清理。 |
| **🎯 零猜测 `O/P` 一次性授权** | 每次观察分配唯一 `O`、每次操作绑定唯一 `P`，动作派发前实时重验（支持 150ms 瞬态复检与无感换绑自愈），杜绝大模型“对着过期页面瞎点”。 |
| **🔌 原生 MCP + 严格 REST API** | 手机回环原生暴露 14 个正交 MCP 工具（Streamable HTTP）与严格 `encoding/json/v2` HTTP API，支持手机本地 AI 客户端与电脑端 Agent 经 ADB 转发接入。 |

---

## 系统架构一览

```mermaid
flowchart LR
    subgraph PhoneClient["手机端 AI 客户端（无需电脑）"]
        Rikka["RikkaHub 等手机 MCP 客户端"]
    end

    subgraph PCClient["电脑端 AI 客户端（USB 调试）"]
        Agent["Cursor / Claude / Antigravity / Cline"]
        ADB["ADB 端口转发<br/>18883 → 18882 (MCP)<br/>18881 → 18880 (HTTP)"]
        Agent --> ADB
    end

    subgraph Phone["Android 16+ (ARM64) 手机端"]
        MCP["device-mcp<br/>127.0.0.1:18882/mcp"]
        Engine["device-service (Go 引擎唯一权威)<br/>127.0.0.1:18880/api/* · 恢复账本 · 消息队列"]
        App["Mobile Use 控制 App<br/>虚拟屏宿主 · 只读预览 · 消息中心 · 独立 STOP"]
        Shizuku["Shizuku UserService / DisplayService<br/>Shell (UID 2000) 或 Root (UID 0)"]

        Rikka -->|Streamable HTTP + Bearer| MCP
        ADB -->|Streamable HTTP + Bearer| MCP
        ADB -.->|裸 HTTP + Contract 51| Engine
        MCP -->|Go Client| Engine
        App <-->|"/v1/control/sync · stop"| Engine
        Engine <-->|"Unix Socket + 固定 u2.jar / applist.dex"| Shizuku
        App -->|授权管理与虚拟屏创建| Shizuku
    end
```

---

## 快速分流：按你的角色开始

| 你是… | 推荐入口 | 你将获得什么 |
| --- | --- | --- |
| **普通用户 / 想快速体验手机 AI 控机** | **[零基础安装与接入教程](docs/quickstart.md)** | Shizuku 官方渠道与视频教程、APK 安装授权清单、RikkaHub 手机直连步骤、电脑端一键配置 Agent 提示词 |
| **AI 开发者 / MCP 宿主集成者** | **[Agent 接入指南](docs/integration.md)** · **[配套英文 Skill](skills/mobile-use/SKILL.md)** | Streamable HTTP 配置、三种结果模式（`text`/`both`/`structured`）、`O/P` 恢复、典型调用链路与面向支持 Skill 宿主的实战手册 |
| **脚本 / Go SDK 调用方** | **[接口契约](docs/interface.md)** · **[Go 客户端](docs/client.md)** | 14 个工具完整 JSON 协议、错误码、严格 JSON 约束与 `internal/client` 用法 |
| **运维 / 构建与源码贡献者** | **[运行手册](docs/runbook.md)** · **[发布与回退](docs/release.md)** · **[架构设计](docs/architecture.md)** · **[E2E 基准评测](docs/benchmark.md)** | 清单核验构建、Windows 独立探针验收、手机私有存储布局、并发与恢复屏障原理及主机侧 Agent 基准评测 |

---

## 快速接入速览（已配好 Shizuku 与控制 App）

1. 从 [GitHub Releases](https://github.com/malyjacob/mobile-use-vnext/releases) 获取正式签名 `control.apk` 并安装（或按 [发布与回退](docs/release.md) 本地构建与核验后执行 `adb install -r build/release/control.apk`）。
2. 先启动 Shizuku，再打开「Mobile Use 控制」授予 Shizuku 权限并开启停止通知（默认虚拟屏；需要操控主屏时可在首页切换到「主屏共享」）。
3. 在首页「接入信息」卡片复制地址与 **接入密钥**，按入口类型配置认证头：

| 接入入口 | 手机本机直连地址 | 电脑经 ADB 转发地址 | 请求认证与契约头 |
| --- | --- | --- | --- |
| **Streamable HTTP MCP（推荐）** | `http://127.0.0.1:18882/mcp` | `http://127.0.0.1:18883/mcp` | `Authorization: Bearer <接入密钥>` |
| **裸 HTTP REST API** | `http://127.0.0.1:18880/api/<tool>` | `http://127.0.0.1:18881/api/<tool>` | `Authorization: Bearer <接入密钥>` + `X-Mobile-Use-Contract: 51` |

电脑端端口转发命令：

```powershell
adb forward tcp:18881 tcp:18880
adb forward tcp:18883 tcp:18882
```

发起 `start` 前建议先调用 `status` 确认 `can_start=true`。更多细节请查阅 [Agent 接入指南](docs/integration.md) 与 [运行手册](docs/runbook.md)。

---

## 14 个核心工具能力全景

所有 Agent 能力通过同一套 14 个正交工具暴露（同时支持 MCP 与 `POST /api/<tool>`）：

| 类别 | 工具 | 作用简述 |
| --- | --- | --- |
| **会话控制** | `start` | 创建或绑定目标屏幕（虚拟屏 / 主屏共享），发布首帧 `full` 观察（初始 30 分钟租期） |
| | `status` | 只读查询服务准入（`can_start`）、原观察 `O` 输入状态或操作 `P` 执行事实 |
| | `keepalive` | 显式重设当前活动会话租期（5–120 分钟，默认 30 分钟，可延长或缩短） |
| | `end` | 撤销会话授权并触发异步物理收尾（释放虚拟屏、清理自有任务），不阻塞等待；仍有未交还借入任务时默认返回 `end_refused_borrowed`，可先 `handoff` 或传 `allow_borrowed=true`（后者允许异步收尾移除仍在私屏、通过清理校验的借入任务，需保留时先归还） |
| **观察与等待** | `observe` | 采集当前界面树，支持多基线增量 `delta`、强制 `full=true`、延迟 `wait_ms` 与附图 `image=true` |
| | `snap` | 立即对当前会话屏读取一张只读 JPEG 截图，不读树、不发布新 `O`、不消耗原 `O` |
| | `watch` | 在单次调用内按 `0.5`/`1`/`2 fps` 连续采集 `2–12` 帧（默认 `1 fps`、`6` 帧），拼成单张带 `#1..#N` 帧号的分镜 JPEG（长边 ≤`2048px`），由 `watch.frame_offsets_ms` 给出实际采集偏移；不读树、不发布或消费 `O`；引用通过准入后按 20 分钟续租 |
| | `wait_for` | 在服务端独占等待节点文字出现/消失（`query`/`absent_query`）或界面连续 3 帧稳定（`stable`） |
| | `inspect` | 对保留中的历史 `O` 查看完整未裁剪节点树（`detailed` 四元坐标）、指定 `node` 子树或关键字 `query` |
| **界面与系统操控** | `act` | 执行 `tap`、`long_press`、`text`（含自动聚焦与写入读回确认）、`scroll`（智能容器/轴向委托与 `effect` 位移检测）、`swipe`、`key`（59 键与 `CTRL`/`ALT`/`SHIFT`/`META` 组合）、`double_tap`（坐标双击）与 `pinch`（双指张开/收拢，`small`/`normal` 两档） |
| | `app` | 统一应用生命周期：`find` 搜索应用、`list` 枚举窗口、`open` 打开（保护主屏前台）、`claim`/`handoff` 虚实屏迁移窗口、`close` 关闭窗口、`kill` 强停应用；虚拟屏私屏上的非控制 live 窗口按实时双屏事实软归属，逃逸到主屏即自动脱管 |
| | `shell` | 按当前 Shizuku UID（或指定 `root=true`）执行受管命令（`timeout_s` 1–900 秒，省略 60），保留原 `O` 不消费 |
| **消息与诊断** | `notify` | 向「Mobile Use 控制」消息中心与通知栏投递一条 Agent 消息（队列有界，本机已读不回传） |
| | `diagnose` | 获取当前会话窗口的有界问题摘要、`error_counts` 统计与关键耗时时间线 |

> 完整字段定义、三态空值规则、错误码（`401/409/422/503/504`）及各动作细节请参阅 [接口契约](docs/interface.md) 与 [MCP 入口](docs/mcp.md)。

---

## 环境要求与设计边界

- **版本基线**（定义于 [release/versions.json](release/versions.json)）：发行版本 `0.67.0` · 共同契约 `51` · Android versionCode `70`。
- **手机环境**：ARM64（`arm64-v8a`）、**Android 16（API 36）或更高版本**、已启动并授权的 Shizuku（Shell UID 2000 与 Root UID 0 均支持虚拟屏与主屏模式）。
- **工具链要求**（源码构建）：Go `1.27.1`（启用 `GOEXPERIMENT=jsonv2`，构建目标 `linux/arm64`、`CGO_ENABLED=0`）、JDK 17、Android SDK 平台 `37.0` + build-tools `36.0.0`、Node 24 + pnpm 11。
- **清晰边界**：
  - 仅监听本机回环地址，不对外暴露未授权网络端口；正式 APK 的 MCP `allowed_origins` 为空（拒绝带 `Origin` 的浏览器跨域调用）。
  - 消息队列不提供 Agent 已读回执、历史补取或定时发送。
  - 不提供历史图片缓存/补取、图片差异比较或自定义压缩质量/尺寸参数。
  - 连续观察上限为 `2 fps`、`12` 帧；分镜图长边 ≤`2048px`、上限 `2 MiB`；单屏 Raw 帧超过 `24 MiB`（约 `629` 万像素）无法采集，DRM/`FLAG_SECURE` 受保护画面与音频不在采集范围。
  - 覆盖安装或轮换接入密钥后，MCP 宿主需重新连接并刷新工具目录。

---

## 仓库结构

```text
cmd/device-service/     设备服务进程组装、目录锁、启动与退出
cmd/device-mcp/         手机 Streamable HTTP MCP 适配进程
internal/protocol/      公共数据结构、严格 jsonv2 接入、错误码与文本排版
internal/device/        原始设备事实类型（纯类型定义，无 I/O）
internal/treetext/      引擎与 MCP 共用的 tree v5 文本编解码
internal/observation/   公开树裁剪、保守保号、full/delta 计算与还原（纯算法）
internal/imaging/       图片等比缩小与单次 JPEG 编码（纯算法）
internal/engine/        唯一业务权威：会话、O/P、工作位置、STOP、收尾与恢复屏障
internal/android/       Shizuku 通信、u2 JSON-RPC、固定制品校验与受管执行链
internal/httpapi/       认证 HTTP 接入、/api/<tool>、控制端同步与最小 STOP
internal/client/        强类型 Go HTTP 客户端（预分配 P、结构化结果、图片解码）
internal/mcp/           14 工具注册、Schema、result v4 投影、取消包装与 HTTP 门禁
internal/store/         原子恢复账本（v5）与有界 Agent 消息存储（单写者）
internal/eventlog/      有界字段白名单事件日志
android-control/        Java 控制 App（com.mobileuse.vnext）、Web 控制台与构建入口
third_party/uiautomator/ 固定 u2.jar 输入、补丁说明、哈希与许可证
release/                发行号、契约号、Android versionCode 与签名指纹源
scripts/                发布构建、清单核验、Windows 探针与分组测试脚本
eval/                   Inspect AI 主机侧 Agent E2E 基准套件、清单与轨迹分析
docs/                   正式用户手册、接入指南、架构与接口契约文档
maintenance/            工程流程、决策记录、提案与验证记录
```

---

## 源码构建与测试

在干净提交的 Git 工作树中构建手机 APK 与 Windows 独立探针：

```powershell
# 构建并核验手机单 APK 与发布清单
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json

# 构建并核验 Windows 独立探针（build/mcp-probe.exe）
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

核验通过后可执行 `adb install -r build/release/control.apk` 同签名覆盖安装（保留 App 私有配置、账本与消息）。打开控制 App 即可自动启动双 Go 进程，并可用 `mcp-probe.exe` 经双端口转发做完整线上目录与闭环验收，命令见 [运行手册 §6](docs/runbook.md#6-windows-独立探针)。

运行全量自动化测试：

```powershell
./scripts/test-nonengine.ps1
./scripts/test-engine.ps1
./android-control/test.ps1
```

---

## 完整文档导航

### 新手与集成者

- **[零基础安装与接入教程](docs/quickstart.md)**：面向非编程人员！涵盖 Shizuku 渠道与视频激活、APK 安装授权、RikkaHub 手机直连及电脑端 AI 自动配置提示词。
- **[Agent 接入指南](docs/integration.md)**：MCP / 裸 HTTP 接入配置、三种结果模式（`text`/`both`/`structured`）、`act` / `wait_for` / `app` / `shell` / `snap` 实战与错误恢复速查。
- **[MCP 入口](docs/mcp.md)**：Streamable HTTP 规范、14 工具 Schema 与预算、`result v4` / `tree v5` / `inspect v3` / `shell v2` 文本协议详解与取消语义。
- **[Go 客户端](docs/client.md)**：`internal/client` 的构造发现、预分配 `P`、结构化错误与图片解码边界。

### 运维与工程规范

- **[运行手册](docs/runbook.md)**：端口检查、启停切换、健康检查、消息中心、Windows 独立探针与常见故障处置表。
- **[E2E 基准评测](docs/benchmark.md)**：基于 Inspect AI 与 5 款固定版本开源 App 的全虚拟屏评测套件配置、运行命令、15 道任务与报告指标口径。
- **[手机侧运维](docs/phone-operations.md)**：控制界面与功能、App 私有目录与 UID 分域路径、密钥轮换、后台保活与备份边界。
- **[发布与回退](docs/release.md)**：单一版本源、产物清单指纹校验、受控升级顺序与回退规则。
- **[接口契约](docs/interface.md)**：全部 HTTP 端点的完整请求/响应字段、严格校验、错误码与数据对象规范。
- **[控制端协议](docs/control-protocol.md)**：App 与服务之间的 `/v1/control/sync` 心跳、显示命令、消息投递、独立 STOP 与受控文案映射。
- **[架构](docs/architecture.md)**：进程分层、唯一权威、会话与 `O/P` 生命周期、树连续性与压缩算法、多基线差分池、并发与恢复屏障。
- **[工程决策](maintenance/decisions.md)** 与 `maintenance/verification/`：内部演进决策与实机验证记录。

---

## 许可证

本项目以 [MIT License](LICENSE) 开源。`third_party/` 下的固定制品与依赖保留其各自许可证，详见对应目录中的许可证文件。
