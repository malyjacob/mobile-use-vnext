<p align="right"><a href="README.md">English</a> · 简体中文</p>

<div align="center">
  <h1><img src="assets/banner.svg" alt="mobile-use-vnext" width="100%"></h1>
  <strong>AI 在用你的手机，你也可以。</strong>
  <p>给 AI 一个独立的 Android 工作空间。</p>

[![Release](https://img.shields.io/github/v/release/malyjacob/mobile-use-vnext?style=flat-square&color=2563eb)](https://github.com/malyjacob/mobile-use-vnext/releases)
![Android](https://img.shields.io/badge/Android-16%2B%20%7C%20ARM64-16845b?style=flat-square)
![MCP](https://img.shields.io/badge/MCP-Streamable%20HTTP-7c3aed?style=flat-square)
[![License](https://img.shields.io/badge/license-MIT-2563eb?style=flat-square)](LICENSE)
[![Stance](https://img.shields.io/badge/Anthropic%20models-not%20welcome-b91c1c?style=flat-square)](NO-ANTHROPIC.md)

[下载 APK](https://github.com/malyjacob/mobile-use-vnext/releases) · [演示](#实机演示) · [快速开始](#快速开始) · [工具](#工具一览) · [文档](#文档导航)

</div>

**周末去哪儿？** 一个人，预算 700 元，单程最多两小时。你在 RikkaHub 里提问，Agent 在虚拟屏里翻阅四篇 Markor 笔记，写好对比报告，再把页面交回主屏。你可以切到别的应用，等通知到了再看结果。

<p align="center">
  <a href="assets/demos/weekend-wide-zh.mp4"><img src="assets/demos/weekend-zh.webp" width="800" alt="RikkaHub 发出旅行任务，虚拟屏打开 Markor 笔记，主屏收到报告和通知"></a>
</p>

<p align="center"><strong>41 秒实机剪辑</strong> · <a href="assets/demos/weekend-wide-zh.mp4">横版</a> · <a href="assets/demos/weekend-vertical-zh.mp4">竖版</a> · <a href="#复现旅行任务">笔记与提示词</a></p>

一个签名 APK 就能在手机上运行 Android 交互引擎和 MCP 服务。你可以自选 Agent 和模型。使用 [Shizuku](https://shizuku.rikka.app/) 的 Shell 模式无需 Root，搭配手机端应用也无需电脑常驻。

## 实机演示

脚本通过 HTTP 接口滚动系统设置，在计算器里输入 `2026 + 365`。你可以在主屏上移动悬浮球、调整预览小窗，或点「停止」结束会话。

<table>
  <tr>
    <th width="33%" align="center">悬浮控件</th>
    <th width="33%" align="center">实时预览</th>
    <th width="33%" align="center">停止操作</th>
  </tr>
  <tr>
    <td align="center">
      <a href="assets/demos/overlay-zh.mp4"><img src="assets/demos/overlay.webp" alt="拖动悬浮球并贴边收起" width="246"><br>▶ 18 秒</a>
    </td>
    <td align="center">
      <a href="assets/demos/preview-zh.mp4"><img src="assets/demos/preview.webp" alt="调整小窗大小，切到全屏看计算过程" width="246"><br>▶ 18 秒</a>
    </td>
    <td align="center">
      <a href="assets/demos/stop-zh.mp4"><img src="assets/demos/stop.webp" alt="从预览小窗停止当前会话" width="246"><br>▶ 11 秒</a>
    </td>
  </tr>
</table>

点击预览打开中文字幕版 MP4。全屏计算片段为 2 倍速，停止操作保留原速。

## 快速开始

[▶ 控制 App 导览（25 秒）](assets/demos/control-zh.mp4)带你找到屏幕模式、MCP 地址和组件运行状态。

准备一台 **Android 16 或更高版本的 ARM64 手机**（API 36+）、Shizuku 和支持自定义请求头的 Streamable HTTP MCP 客户端。[零基础安装与接入教程](docs/quickstart.md)

### 1. 设置手机

1. 通过无线调试或 Root 启动 Shizuku，确认首页显示「Shizuku 正在运行」。
2. 从 [GitHub Releases](https://github.com/malyjacob/mobile-use-vnext/releases) 下载并安装 `control.apk`。打开「Mobile Use 控制」，授予 Shizuku 权限并开启「控制通知」。
3. 选择「虚拟屏」模式。等「接入信息」卡片显示「服务就绪」，将接入密钥复制到客户端的私密配置中。

### 2. 连接 Agent

选择 **Streamable HTTP**。客户端需支持自定义请求头，且不发送 `Origin`，否则正式版会拒绝请求（403）。

- **手机端**（如 RikkaHub）直接连接 `http://127.0.0.1:18882/mcp`。
- **电脑端**通过 USB 连接手机，授权 ADB，运行下方命令后连接 `http://127.0.0.1:18883/mcp`。

```sh
adb forward tcp:18883 tcp:18882
```

两种方式都需要以下请求头。将 `<TOKEN>` 替换为手机上的接入密钥，避免在提示词或截图中泄露密钥。

```http
Authorization: Bearer <TOKEN>
```

<details>
<summary>电脑端 MCP 配置示例与 HTTP 直连方式</summary>

以下示例适用于使用 `mcpServers` 的客户端，具体字段名以客户端要求为准。

```json
{
  "mcpServers": {
    "mobile-use-vnext": {
      "url": "http://127.0.0.1:18883/mcp",
      "headers": { "Authorization": "Bearer <TOKEN>" }
    }
  }
}
```

使用 HTTP 时，向手机本机的 `http://127.0.0.1:18880` 发送 `POST /api/<tool>` 请求。电脑端先运行 `adb forward tcp:18881 tcp:18880`，再使用 `http://127.0.0.1:18881`。除上述 Bearer 认证头外，还需携带 `X-Mobile-Use-Contract: 67`。详见[接口契约](docs/interface.md)。

</details>

### 3. 试试查看系统设置

如果主屏正在显示系统设置，先回到桌面。然后把下面这段话发给 Agent。

> 先调用 `status({})`，只有在 `can_start=true` 时才调用 `start({})`。在虚拟屏打开系统设置，告诉我能看到哪些主要分类。如借用了已有任务，先交还。最后结束会话。不要修改任何设置。如果无法启动，请告诉我原因。

新建的虚拟屏在打开第一个应用前可能是空白的。开启「虚拟屏实时预览」就能看到操作过程。连接失败时可查阅[运行手册](docs/runbook.md)。

悬浮预览需要悬浮窗权限。要接收消息弹窗，请另外开启「消息通知」频道。

## 示例提示词

### 复现旅行任务

1. [下载四篇旅行笔记](assets/demos/WeekendLab.zip)，解压后把 `WeekendLab` 文件夹放进 Markor 的笔记目录。四城行程和价格均为虚构数据。如已有同名目录或报告，先备份并改名，避免覆盖。
2. 在控制 App 中选择虚拟屏，把 RikkaHub 连到手机本机 MCP。确认 Markor 能打开这四篇笔记后，回到 RikkaHub 新建对话。
3. 发送下方提示词。任务开始后可以切到其他应用，用悬浮小窗看进度。收到通知后查看 `WeekendLab/周末去哪儿.md`，必要时从最近任务切回 Markor。

<details>
<summary>展开录制时使用的完整提示词</summary>

我想周末出去玩两天，一人预算 700 元，单程最多 2 小时。

帮我比较 Markor 的 WeekendLab 文件夹中杭州、苏州、南京、上海四篇旅行笔记，选出同时满足两个条件、总价最低的方案。

请用 mobile-use 的虚拟屏实际操作手机，全程通过应用界面完成。

逐篇打开浏览笔记内容，核对开头的单程时间和往返车票、中间的一晚房费、末尾的门票与体验合计及核对词。

回到 Markor 的 WeekendLab，新建 Markdown 笔记「周末去哪儿」，只写入这个新文件，别重复添加扩展名。

开头写推荐城市、总价、剩余预算和理由，再列出四城费用算式、单程时间、核对词和筛选结论，最后给推荐城市写一段两日行程。

写完正文时，保存后将页面停在报告开头。

然后把报告所在的 Markor 任务交还主屏。

确认交还后，用 notify 发一条简短的中文消息，告诉我推荐结果和报告位置，然后 end 结束会话，并在对话里回复结果。

遇到无法完成的步骤，请说明实际进度，不要假报成功。

</details>

<details>
<summary>核对演示结果</summary>

苏州单程 90 分钟，往返车票 180 元、住宿 260 元、门票与体验 160 元，共 600 元，还剩 100 元。杭州也符合条件，费用正好 700 元。南京单程 180 分钟，上海总价 790 元，各超出一项限制。另检查四篇原稿是否保持不变。

</details>

### 更多协作场景

已经打开了想处理的页面？让 Agent 用 `app(kind="claim")` 把当前任务移到虚拟屏。需要你时，它可以用 `notify` 发来提醒，再用 `app(kind="handoff")` 交还任务。交还时默认保留主屏当前的前台应用，你可以从最近任务中切回原应用。

| 场景 | 可以这样对 Agent 说 |
| --- | --- |
| 商品比价 | 接手我打开的商品列表，比较前三款商品的单价，然后把列表交还给我。不要下单。 |
| 填写表单 | 根据我提供的信息填写当前表单，不确定的地方留空。填完交给我检查，不要提交。 |
| 中途接管 | 遇到登录页面就把应用交还给我，发消息提醒我。等我明确说继续后再接手。 |
| 后台整理 | 在虚拟屏打开备忘录，整理今天的待办事项，完成后提醒我并结束会话。 |

具体效果取决于 Agent、模型和目标应用。跨屏迁移时能否保留原页面和填写内容，也取决于应用与系统的支持程度。

## 核心技术

*更少的上下文，更少的交互往返，更可靠的 Android 操作。*

### 页面变了，只读必要的变化

Agent 读到的是一棵精简的控件树，可以用 `n11` 这样的短编号定位目标。卡片可以带有标题，同时保留一个独立的无字按钮。先在同一份观察上用 `inspect` 核对按钮，还能查看原始文字和精简时省去的资源名。

`snap` 可看全屏、节点、矩形或上中下分区。例如 `{"reference":"O1","node":"n2","strict":true}` 会先核对目标仍在原位，再截取原选区。

选择点击目标时，先确认控件和旁边的文字。每行节点都按完整定义读取，包括更新行。有 `tap` 且省略 `tap_confidence` 时为 `native`，表示系统报告可点击。`declared` 表示应用声明了点击动作，`inferred` 表示布局支持这一判断，例如两个同类按钮旁的图文计数项。三档均可直接指定，也可按常规规则冒泡。被动标签自己没有点击等级。重试前先看实际状态有没有变化。

<details>
<summary>如何读懂 full、delta 与 matched_base</summary>

每份差分都从 `base` 指定的原始完整树独立还原。请保留那份完整树，缺失时请求 `observe(full=true)`。

第一次观察列出七个歌单。第二次选中“晨跑”，把“阅读”移到“特别关注”下，并移除“旅行”。第三次回到原列表。

```text
obs O4821_72 fg=com.example.music#177 at=22:05:11

tree v8 full

n1 root 0,0,1080,2400
 n10 group "歌单"
  n11 button "晨跑"
  n12 button "阅读"
  n13 button "旅行"
  n14 button "睡前"
  n15 button "通勤"
  n16 button "午后"
  n17 button "运动"
end tree
```

```text
obs O4821_73 fg=com.example.music#177 at=22:05:12

tree v8 delta base=O4821_72

updates
 n11 button "晨跑" selected=true

children n10
 rest - n12 n13
 n20 group "特别关注"
  refs n12
  n21 button "学习"
end tree
```

```text
obs O4821_74 fg=com.example.music#177 at=22:05:14 tree_change=matched_base

tree v8 delta base=O4821_72

end tree
```

`updates` 中每一行都替换该节点的完整自身属性。`children` 块给出最终顺序。`rest - n12 n13` 按原序保留 `n10` 的其他孩子，`refs n12` 把“阅读”放在 `n20` 下。

`O4821_74` 的空差分仍然引用 `O4821_72`。“晨跑”恢复未选中，“旅行”回到原位。这里的 `matched_base` 表示动作后回到了历史基线对应的树。输入仍使用最新的 ready O。

除当前基线外，引擎还可保留最多四份采集龄小于 180 秒的完整树。差分正文小于对应完整树的 80% 时才使用差分。详见[树块格式](docs/mcp.md#33-树块)。

</details>

### 一次调用完成多步操作

| 目标 | 调用方式 |
| --- | --- |
| 填写输入框 | `act` 的 `text` 操作按需聚焦、写入并读回核对，默认只写不提交（`auto_submit=false`）。需要提交时显式传 `auto_submit=true`（默认按回车，或配合 `submit_ref` 点击按钮）。 |
| 滚动列表 | 给 `act` 指定容器、方向和幅度（如 `half`），它会报告是否观察到位移。 |
| 等待结果 | `wait_for` 和 `inspect` 按文字、角色、动作和状态查找同一类精简对象。可以等待出现、消失、目标唯一或界面稳定，也可定时等待。 |
| 点击后等待目标页面 | 给 `act` 添加 `wait_for`，动作确认后按页面条件等待，默认 5 秒。需要终页截图时再加 `image=true`。 |
| 捕捉短暂动画 | `act(watch=...)` 可在同一次响应中返回由 2–12 帧拼成的分镜图和最终观察。使用 `watch` 时省略 `wait_for` 与 `image=true`。 |

<details>
<summary>点击搜索并等待输入框的 MCP 调用示例</summary>

假设 `n6` 是搜索入口，输入框自身显示“搜索”。将以下参数传给 `act`，把观察编号和按钮编号换成当前观察中的实际值。

```json
{
  "reference": "O4821_72",
  "operation": {"type": "tap", "target": {"ref": "n6"}},
  "wait_for": {
    "target": {"text": "搜索", "role": "input", "action": "text"},
    "until": "unique"
  }
}
```

符合条件的对象可能在点击前就存在。若 `wait.trigger=timeout`，先核对返回页面。若仍在加载，可用新观察编号和显式 `timeout_s` 调用独立 `wait_for`，不要仅因超时再次点击。

</details>

<details>
<summary>只填写、不提交的 MCP 调用示例</summary>

将以下参数传给 `act`，把观察编号和输入框编号换成当前观察中的实际值。需要在写入后自动提交时再添加 `"auto_submit": true`。

```json
{
  "reference": "O4821_72",
  "operation": {
    "type": "text",
    "target": { "ref": "n2" },
    "text": "Bluetooth"
  }
}
```

</details>

### 操作前页面变了怎么办

发送触控指令前，引擎会再次核对目标。动作一旦认领观察（`O`），下一个动作就要使用新的观察。同一操作编号（`P`）不会触发第二次派发。

即使后续观察失败，已确认执行的动作仍然有效。遇到 `uncertain` 时，先用 `status` 或重新观察确认现状，避免重复操作。结果中有 `recovery` 时可按指引恢复。

<details>
<summary>文字已经写入，提交却失败了怎么办？</summary>

如果请求了提交，文字写入已确认，但提交指令没有发出，结果中会出现以下信息。

```text
result v4 err op=P7391_16 outcome=partial
text_input write=executed submit=not_executed
```

先查看新的观察，再决定是否提交。无需重复输入文字。

</details>

## 架构

```mermaid
flowchart TB
  Phone["手机端应用"] --> MCP
  Desktop["电脑端客户端"] -->|adb forward| MCP
  subgraph APK["Android · control.apk"]
    MCP["Streamable HTTP MCP"] --> API["HTTP API"]
    UI["控制 App · 预览 · STOP"] --> API
    API --> Engine["Go 引擎 · 会话与操作"]
    Engine --> Device["Shizuku + uiautomator"]
  end
  Device --> Virtual["虚拟屏"]
  Device --> Main["主屏"]
  Virtual <-->|claim / handoff| Main
```

## 工具一览

MCP 和 `POST /api/<tool>` 提供相同的 14 个工具。

| 用途 | 工具 |
| --- | --- |
| 读取界面、等待变化 | `observe`、`inspect`、`snap`、`watch`、`wait_for` |
| 操作界面、执行命令 | `act`、`shell` |
| 管理应用任务、发送提醒 | `app`、`notify` |
| 管理会话、排查问题 | `start`、`status`、`keepalive`、`end`、`diagnose` |

## 安全与限制

- **随时停止**。控制 App、常驻通知和可选悬浮窗都有停止入口。STOP 立即阻止新操作派发并启动清理，已经发给 Android 的命令仍可能执行完毕。
- 只连接可信客户端。两个服务都只监听 `127.0.0.1`，持有密钥的客户端可以调用包括 `shell` 在内的工具。轮换密钥或升级 APK 后，请重新连接并刷新工具列表。
- 默认打开首页时向 GitHub 检查正式版，每 24 小时最多一次。点击应用名进入[「关于」](docs/quickstart.md#如何更新控制-app)，可关闭自动检查或手动检查。只有选择「后台下载」才会下载 APK，控制 App 会在没有会话且空闲时提示安装。
- 结束会话前，先用 `handoff` 归还借入的任务。虚拟屏上仍有未归还任务时，`end` 默认拒绝结束会话。

## 常见问题

**自带 AI 模型吗？**

模型和 Agent 由你选择，APK 提供操作 Android 的工具。使用手机端 MCP 客户端即可直连，无需电脑。

**屏幕内容会传到云端吗？**

引擎在手机上运行，会把界面文字和按需获取的图片返回给客户端。客户端是否将它们发送给云端模型，取决于你的配置。

**能直接在预览窗口里点击吗？**

预览窗口只供查看。需要手动操作时，请让 Agent 把任务交回主屏。通知没有已读回执，操作完成后记得告诉 Agent 可以继续。

## 文档导航

[Agent 实战手册](skills/mobile-use/SKILL.md)为英文，下列指南为中文。

- [安装教程](docs/quickstart.md) · [Agent 接入](docs/integration.md) · [故障排查](docs/runbook.md)
- [MCP](docs/mcp.md) · [HTTP 契约](docs/interface.md) · [Go 客户端](docs/client.md)
- [架构设计](docs/architecture.md) · [控制协议](docs/control-protocol.md) · [手机侧运维](docs/phone-operations.md)
- [构建与发布](docs/release.md) · [版本源](release/versions.json) · [工程决策](maintenance/decisions.md)
- [端到端评测指南](docs/benchmark.md)介绍如何在虚拟屏上运行覆盖 5 款开源应用的 15 项自动评分任务。

## 许可证

本项目采用 [MIT 许可证](LICENSE)。第三方组件保留各自的许可证。
另见[态度声明](NO-ANTHROPIC.md)：允许 Claude Code 等 harness 工具，但不欢迎 Anthropic 模型使用（仅表达态度，不修改 MIT 授权）。
