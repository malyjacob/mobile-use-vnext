# 中英文 README 编辑核验

## 周末旅行任务宣传片

基于 `1e9758c` 的未提交工作区。用户提供实机录屏与原提示词，确认制作中英文横竖版、预览和复现示例。原首页第 17 行泛述虚拟屏，下方分项演示采用脚本。首屏现单独展示 RikkaHub 与 Markor 的旅行任务，分项演示仍标明脚本来源。仅调整展示材料，沿用原契约，无需单独提案。

Windows 本地用 FFmpeg 从约 94 秒原片选段，按实际先后顺序剪辑。报告在主屏切换到其他应用前已出现在预览中。省略等待过程，部分镜头定格，裁掉状态栏，避开剪贴板与历史消息，遮盖消息标识并模糊信息流，移除声音。41 秒为成片时长，不能用于推断任务实际耗时。原片在仓库外，处理前后 `Get-FileHash` 一致。

- 四个 MP4 均用 `ffmpeg -v error -xerror -nostdin -i $file.Name -f null -` 完整解码，通过。以 `ffprobe -v error -show_entries stream=codec_name,width,height,nb_frames,duration -of csv=p=0` 确认每版仅有 H.264 视频，1230 帧、41 秒，横版 1920×1080，竖版 1080×1920。抽查中英文分镜、转场边界和片尾。Sharp 读取两份 WebP 均为 800×450、78 帧、约 13 秒循环。
- 四份中文虚构行程原稿与设备文件 SHA-256 一致，`tar -tf WeekendLab.zip` 列出四篇笔记，逐项解压流哈希与原稿相同。核对设备报告为苏州、600 元、90 分钟、余 100 元。英文提示词为翻译，未另跑英文任务。
- 临时目录 `node "$t/weekend.mjs"` 用 Chrome 模拟 GitHub Markdown。检查器先将中文锚点 URL 解码再比对标题。两版各 6 个视频目标、语言、本地链接、图片和锚点通过，360、390、1200px 深浅主题 12 组无页面或表格横向溢出。未核验 GitHub 线上视频播放。未修改正式文档或运行产品代码测试。

## 实机演示接入

基于 `1e9758c` 工作区。按用户要求补充首页展示，不改契约、产品代码或正式文档，不另立提案、不委派审阅。原双语首页第 17–27 行只介绍协作示例，缺少视频入口。将任务交接说明移至示例提示词，首页展示三段操作，快速开始链接控制 App 导览。素材仅取带字幕的剪辑成片及其预览，设备操作由脚本通过 HTTP 发起。未使用原始录屏入库。

在 Windows 上用 FFmpeg 转码三张循环预览，滤镜为 `crop=760:1546:160:130,scale=246:500:flags=lanczos,fps=8`。以 `ffprobe -v error -show_entries stream=width,height,duration:format=filename -of csv=p=0` 逐一核对 8 个 MP4，均为 1080×1920，中英文时长对应一致。用 Sharp 检查 WebP 帧时长合计，三段分别为 18、18 和 11 秒。

临时目录中以 `node "$t/demos.mjs"` 检查本地 Chrome 渲染。英文 360px 下三列初次宽度为 90、86、70px，等宽修正后两版在 360、390、1200px 下分别为 82、92、246px。12 组浅深主题均无横向溢出或图片缺失。Node 内联断言确认每版 4 个视频链接与语言匹配，锚点、本地路径、工具列表和 JSON 示例通过。`git diff --check` 无空白错误。未上传或核验 GitHub 线上播放。

## 品牌素材与渲染复检

基于 `1e9758c` 的未提交工作区，按用户确认的双屏方向扩展 SVG 图标、横幅和分享图。限于文档和素材，不变更产品行为，不另立提案。未构建、部署或推送。

- 只读审阅的五项建议均采纳。依据 MCP 入口与任务迁移规则，补充 Origin、主屏前台、借入任务归还与交还前台行为。按控制端权限区分预览与消息通知。教程密钥与 README 指引冲突，修改前 `if (Select-String -Path docs/quickstart.md -Pattern '我的接入密钥是') { throw 'Token in prompt' }` 报错，改为用户私下填写后通过，同段配置模板也移除对已提供密钥的依赖。
- 独立正式文档审计覆盖 `docs/quickstart.md`。采纳主屏影响范围、显示模式选择、配置密钥步骤及预览创建条件四项意见，避免误导首次接入。复检 clean。
- Windows 本机临时目录 vnext-readme-render 中以 Node、Marked、github-markdown-css、Mermaid 和 Playwright 驱动 Chrome。初次 `node "$t/render.mjs"` 发现 390px 接入表横向溢出英文 74px、中文 101px。改用分行说明后，`node "$t/final.mjs"` 检查两版 × 360/390/1200px × 浅深主题，页面及表格均无横向溢出，图片均载入，架构图各 9 个节点。缩短中文副标题后 `node "$t/zh.mjs"` 六组通过。检查为本地模拟，不代表 GitHub 线上渲染。
- `curl.exe` 访问 Releases、Shizuku 和四枚徽章均返回 200。Node 内联断言复查两版链接、JSON 及工具一致性通过。`git diff --check` 无空白错误。PNG 导出为 512×512 与 1280×640，未更改远端分享配置。

## 初稿核验

基于 `1e9758c` 工作区中的两份 README。分诊为同一文件族的展示优化，用户已选定以虚拟屏协作为主线，暂不展示视频与实测数据。沿用现行契约，无需另起提案。原中文稿第 187、237 行才进入协作与接入，英文稿第 144、179 行对 P 和恢复指引的描述过宽。两版同步调整，依据为 `docs/integration.md`、`docs/mcp.md` 和 `release/versions.json`。

Windows PowerShell，未构建或部署。使用 `git diff --check` 检查跟踪文件，无空白错误，Git 提示 LF 将转换为 CRLF。以 `[xml](Get-Content -Raw assets/mobile-use.svg)` 解析图标，以 `node` 从标准输入运行内联断言，核对两版的 9 个二级章节、各 33 处链接及资源引用中的本地路径与锚点、14 个工具、两段 JSON 示例、折叠区闭合和契约头，均通过。未验证远端资源可用性、GitHub 实际渲染或设备行为。
