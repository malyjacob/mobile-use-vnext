# 手势三帧位移判稳实现与实机验证

状态：实现、拆桩后复验与正式发布闭环完成。\
日期：2026-12-05。\
实现提交：`1bf63fe`（代码实现 `8cdbf38`，文档与版本同步在 `1bf63fe`）。\
实验提交：`b4aa5f2`（算法、无桩）、`bc672c0`（临时打桩与校准修正）。\
提案：[按三帧位移证据收敛 scroll 与 swipe 后置观察](../proposals/implemented/gesture-settle-three-frame-motion.md)。

## 1. 范围与结论

`act` 成功派发 `scroll`/`swipe` 后，后置收敛在保留两帧全等快速路径之外，新增连续三帧
位移证明。三帧须来自同一次采样、显示/前台语境一致，唯一对应同一滚动容器或同一已证明
起点视口；视口内可见子树只沿请求轴做同向刚性平移，锚点位移区间证明近期减速，且预测
漂移 `D` 严格小于 C 帧的连续命中、可见性与轨迹余量 `M`。证据不足、读取/时间/预算超限
或刷新帧推翻结论时回退严格比较。`text` 和其他动作的判据不变。

实机结果：

- `swipe`（设置列表中部大行起始，150ms/300ms 手势）：证明组 6 次中 5 次在第 3 帧判稳，
  严格组 6 次均在第 4 帧才稳；首次重验的 `scroll`、`ref tap`、固定坐标 `tap` 均直接执行。
- `scroll`（设置列表 `step` 下滑）：证明组 15 次中 3 次在第 3 帧判稳、另 4 次在第 4 帧
  以 `stable` 收尾；同时序严格组 15 次均未在第 3 帧判稳。
- 实测 H（C 读取起点到下一次动作首次重验读取起点）为 `114–223ms`；样本 `D=8–20px`，
  `M=38–41px`，全部满足 `D < M`。
- 顶端上滚 5/5 仍为 `stable/2` 且 `effect=not_observed`；`image=true` 刷新链路发布
  `complete`、图片存在，质量按含刷新的样本如实记录。

本记录区分：

- **已实现**：算法、配置校验、带图刷新复用、撤销/预算回退与正式文档。
- **已测试**：新增定向用例和既有 settle/quality/scroll/act/capture 回归（Go 测试）。
- **已实测**：上述 OnePlus PKR110 虚拟屏设置列表实验；正式版本与独立探针结果见 §7。

## 2. 环境与构建

| 项 | 值 |
| --- | --- |
| 设备 | OnePlus PKR110（非 root，Shizuku 模式） |
| 目标 | `com.android.settings`，虚拟显示 1264×2780 |
| 系统动画 | `window/transition/animator` 均为 `0.0` |
| 宿主 | Windows 10.0.19044 x64；PowerShell 7.6.6；Go 1.27.1（`GOEXPERIMENT=jsonv2`） |
| Android 构建 | JDK 17；SDK/build-tools 36.0.0 |
| 实验版本三元组 | `0.52.0 / 41 / 54`（与已安装版本一致，可同签名覆盖与回退） |
| 正式版本三元组 | `0.53.0 / 42 / 55` |

实验包构建：

```text
pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/build-release.ps1 -Output build/experiment-gesture
adb install -r build/experiment-gesture/control.apk
```

Windows PowerShell 5.1 的 `ZipArchive` 把 `NoCompression` 落成 Deflate，APK 校验会拒绝
`libdevice_service.so`；实验与正式包均使用 PowerShell 7 构建。实验包清单记录
`source_commit=bc672c0`（打桩）或 `8cdbf38`（拆桩后），签名指纹
`85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。

## 3. 单元测试

新增 `internal/engine/settle_gesture_test.go`，覆盖：

- 两帧全等快速路径与动作隔离：`text`/`tap`/`app.*` 不进入手势放宽。
- 同轴减速、唯一身份、余量充足的 scroll（纵/横）与 swipe 正例；第 3 帧稳定并发布真实 C。
- 证据不足：加速、换向、行增减/换位/重复、焦点变化、横轴漂移、尺寸变化、锚点不足、
  `D ≥ M`、前台/显示语境变化、静默窗口不足、固定路径被后续遮挡扫过。
- 时间与终止：实际 `CapturedAt`、非递增/误差过大、慢帧、预算与不可读回退、STOP。
- 带图刷新：第 3 帧判稳后刷新出现新遮挡、预算/帧数耗尽时发布刷新帧并报
  `unstable/4/max_samples`；第 5 帧只走全等路径。

执行结果：

```text
GOEXPERIMENT=jsonv2 go test ./internal/engine -run 'TestGesture' -count=1
ok  github.com/malyjacob/mobile-use-vnext/internal/engine  3.573s

GOEXPERIMENT=jsonv2 go test ./internal/engine -run 'TestSettle|TestQuality|TestScroll|TestCapture|TestAct' -count=1
ok  github.com/malyjacob/mobile-use-vnext/internal/engine  393.405s
```

全量脚本（代码与文档收敛后各执行一次）：

```text
pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/test-nonengine.ps1
# 17 个非引擎包全部 ok；scripts/mcp-probe 16.823s

pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/test-engine.ps1
# 838 个顶层用例、16 个互斥分组、16 并发；全部 ok；引擎墙钟 93.5s
```

## 4. 实机校准

### 4.1 方法

实验驱动位于本地忽略目录 `.state/gesture-settle-experiment/`（不入库）。操作 ID
`Pgestexp-<variant>-…` 选择时序档并可在 `p`（证明）与 `s`（旁路严格）之间切换；logcat
标签 `MobileUseGestureExperiment` 只记录采样起点/耗时、判稳原因、锚点与位移/速度/漂移/
余量等有界数值，不含树、文本、坐标、响应或凭据。每轮测量前滚动到设置列表顶端；测量后
立即用返回的 `O` 发起下一次 `scroll`，记录首次重验结果与 H。`swipe` 的固定起点选在
可见大行内、避开子节点边界；`scroll` 使用 `step` 档。

### 4.2 时序对照

每档证明组按操作 ID 旁路切换为同时序严格对照，交错执行。`3帧` 指发布终帧为第 3 个有效帧；
`4帧` 只改善质量分类，不计少帧收益。

| 时序（InitialDelay/MinDwell） | 工具/场景 | 组 | n | 3 帧 stable | 4 帧 stable | unstable/4 |
| --- | --- | --- | ---: | ---: | ---: | ---: |
| 425/175 | scroll-step | 严格 | 5 | 0 | 0 | 5 |
| 425/175 | scroll-step | 证明 | 5 | 1 | 2 | 2 |
| 425/150 | scroll-step | 严格 | 5 | 0 | 0 | 5 |
| 425/150 | scroll-step | 证明 | 5 | 1 | 2 | 2 |
| 425/250 | scroll-step | 严格 | 5 | 0 | 2 | 3 |
| 425/250 | scroll-step | 证明 | 5 | 1 | 0 | 4 |
| 425/175 | swipe-middle | 严格 | 6 | 0 | 6 | 0 |
| 425/175 | swipe-middle | 证明 | 6 | 5 | 1 | 0 |

425/125、425/300、600/250 的补充单组实验没有取得比 425/175 更高的第 3 帧命中率；
425/300 的 3 次 `stable/4` 均来自第 4 帧，不计少帧。425/175 同时覆盖两种工具并获得
可重复正例，作为默认值。

### 4.3 提前发布与首次重验

证明组第 3 帧返回后立即用该 `O` 发起下一次动作，不使用严格路径更晚的终帧：

| 实测 | 下一次动作 | H | 首次重验/派发结果 |
| --- | --- | ---: | --- |
| swipe-middle（打桩包） | `scroll` | 177ms | `executed` |
| swipe-middle（打桩包） | `ref tap` | 114ms | `executed` |
| swipe-middle（打桩包） | 固定坐标 `tap` | 165ms | `executed` |
| swipe-middle（拆桩包） | `scroll` / `ref tap` / 固定坐标 `tap` | 未打桩 | 三次均 `executed` |
| scroll-step（拆桩包） | `scroll` / `ref tap` / 固定坐标 `tap` | 未打桩 | 三次均 `executed` |

代表样本：

| 工具 | 锚点 | A→B 位移 | B→C 位移 | 帧间距 | `D` | `M` | 结果 |
| --- | ---: | ---: | ---: | --- | ---: | ---: | --- |
| swipe-middle | 19 | 8–10px | 2–4px | 175/175ms | 8–9px | 41px | 第 3 帧 stable |
| scroll-step | 23 | 18–19px | 11–12px | 176/175ms | 20px | 38px | 第 3 帧 stable |

H 实测范围 `114–223ms`，因此 `gesturePredictionHorizon` 取 `250ms`，高于本轮实测上界。
`D` 使用 `vBC 上界 × H + 1px`，未按恒定加速度外推停车距离。

### 4.4 参数选择

- `ActGesture`：`InitialDelay=425ms`、`MinDwell=175ms`、`MinSamples=2`、`MaxSamples=4`、
  `MaxBudget=2500ms`；新增校验 `MaxBudget-(InitialDelay+2*MinDwell) >= 1000ms`。
- 几何误差 `1px`，锚点分散上限 `2px`（差值的误差），读取时间不确定度 `5ms`，
  有效间隔 `[gap-5ms, gap+5ms]`。
- 预测窗口 `H=250ms`；`D = vBC 上界 × 250ms + 1px`。
- 上述参数只影响手势放宽；`text`、`tap`、`app.*` 等的策略未改变。

### 4.5 反例与回退

实验中出现并正确回退的路径：

- 可见行进入/退出视口（直接子节点数变化）→ `align/children` 回退。
- 锚点位移分散超过 2px 或加速度不足 → `spread`/`decel` 回退。
- 交互对象换位、重复行、焦点变化、横轴漂移、尺寸变化 → `align` 回退。
- 固定起点命中集合改变、固定起点被新对象扫入 → `hits` 回退。
- 落点余量、轨迹余量或嵌套滚动容器遮挡 → `margin`/`blocker` 回退。
- 视口在前三帧内变化（如顶部 AppBar 折叠）→ `viewport:changed` 回退。
- 长惯性 `scroll(page)` 未观察到第 3 帧稳定的正例；保持 `unstable/4` 或第 4 帧稳定。
- 短 `swipe`/间隙起点场景通常两帧全等即稳，不需要放宽。

未观察到“证明组第 3 帧稳定但随后首次重验失败”的样本。

### 4.6 带图与顶端

- `image=true` + swipe-middle：发布 `complete`、质量 `stable/5`、图片存在；第 5 帧来自
  图片刷新，按现行“刷新后样本计入”口径记录。
- 顶端上滚连续 5 次：`stable/2`、`not_observed`，未进入位移证明。

## 5. 实现要点与设备事实

1. **部分可见行的源边界被父容器裁剪**：uiautomator 对靠近视口边缘的行返回的
   `RawBounds` 会随可见部分收缩。证明只使用未被裁剪的自由边计算位移；上/下边缘被裁剪时
   跳过对应尺寸比较，避免把“滑出视口”误判为尺寸变化。
2. **嵌套/覆盖式可点击容器**：设置行常有一个全宽可点击容器包住内容控件。落点证明跳过
   `interactiveBelow` 的祖先、几何包含者和目标祖先，只要求叶级交互对象在同一归属内。
3. **滑动起点随内容平移**：`swipe` 的固定起点仍须由同一节点覆盖；证明允许该节点沿轴平移，
   但要求身份、宽高、起点包含和结构不变，并忽略视口裁剪造成的可见高度收缩。
4. **滚动条/装饰节点**：类名或 resource 含 `scrollbar` 的节点不参与位移证明。
5. **视口固定**：A/B/C 的视口矩形与源矩形必须一致；派发前与首帧允许现行
   `sameScrollScope` 的轴向变化，但三帧证据内不允许视口移动。

## 6. 拆桩后复验

打桩提交 `bc672c0` 之后拆除：

- 删除 `internal/engine/gesture_settle_experiment.go` 与
  `cmd/device-service/gesture_experiment_sink.go`；
- 恢复 `eventlog` 白名单、`main.go` stderr 日志、`workState` 与采样循环；
- 移除实验日志键、时序选择入口和旁路开关；
- 保留校准后的算法与默认值。

拆桩实现提交 `8cdbf38` 构建的 `0.52.0/41/54` 包重新覆盖安装后：

- swipe-middle 第 3 帧 stable 后，`scroll`、`ref tap`、固定坐标 `tap` 三种后续动作均
  `executed`；
- scroll-step 同样在 3/3 种后续动作上 `executed`；
- 顶端 5/5 `not_observed`；
- 定向 Go 测试通过（§3）。

## 7. 正式发布与独立探针

正式版本 `0.53.0 / 42 / 55` 从干净实现提交 `1bf63fe` 构建，手机与主机清单均核验通过：

| 产物 | SHA-256 | 大小 |
| --- | --- | ---: |
| `build/release/control.apk` | `171c99285959f8b61fdb04a20deb77d3651ce4fc49e20bd9e5aab7a2a741f5cf` | 23022821 B |
| `build/mcp-probe.exe` | `906fdc1cef24b31c36e33a102c7b0dbd7e715d2852c200e475f0c6f53bd94d0a` | 9989120 B |

两份清单的 `source_commit` 为 `1bf63fe637fe33624400aa36a659c54dbfb0c304`，工具目录
`13 / a3ee45141cc06b702f0b0cc3e2d16bd8c34da024f1d17e20c09e554a9d33fcf5`，
签名证书指纹 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。

- **覆盖安装**：`adb install -r build/release/control.apk` 成功；`versionName=0.53.0`、
  `versionCode=55`；`firstInstallTime` 保持 `2026-12-03`，App 私有数据未清空。
- **健康检查**：`GET /health` 返回 `200`、`release_version=0.53.0`、`contract_version=42`。
- **最小实机闭环**：设置列表 `scroll(step)`、`swipe-middle`、`image=true`、顶端上滚与
  `end` 收尾均完成；`image=true` 发布 `complete` 且带图；顶端连续两次
  `not_observed`；`end` 后 `status.cleanup=complete`、`can_start=true`。
- **最终包三帧正例**：`swipe-middle` 的 `scroll`/`ref tap`/固定坐标 `tap` 三次后续动作
  均在第 3 帧 `stable` 后立即 `executed`；`scroll-step` 的第 3 帧正例与后续 `scroll`
  同样 `executed`。
- **独立探针**：先以 `allowed_origins=["http://127.0.0.1:3000"]` 运行，因手机 MCP 的
  Origin 白名单为空而 `origin_allowed` 返回 `403`；改用与手机一致的
  `allowed_origins=[]` 后，经 `adb forward tcp:18881 tcp:18880` 与
  `adb forward tcp:18883 tcp:18882` 运行：

  ```text
  ./build/mcp-probe.exe -transport http-remote -config <私有配置> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
  ```

  输出 `RESULT PASS`：`contract=42`、`release=0.53.0`、13 工具目录与两份清单指纹一致、
  `auth_missing`/`origin_denied`/`origin_allowed`/`wrong_token_rejected` 全部符合，
  `start`/`observe`/`snap`/`wait_for`/`shell`/`inspect`/`act(key BACK)`/`end` 闭环通过。
- **交付区分**：手机 APK 为磁盘覆盖安装并保留私有数据；Windows 探针为同一提交构建的
  `build/mcp-probe.exe` 磁盘替换并以独立进程验证；依赖 Agent 宿主的配置与重连由用户处理，
  本次未切换依赖方。

## 8. 限制

- 第 3 帧收益不是每次都有：本轮 scroll-step 为 3/15，swipe-middle 为 5/6；证据不足时
  仍按严格比较取满 4 帧。该限制是判据的一部分，不应通过放宽余量消除。
- 参数来自 OnePlus PKR110 + 设置列表；更换设备、字体/显示密度或应用布局后应重新校准
  `H`、几何误差与读取不确定度。
- 实验样本量有限；首次重验只证明本轮样本在 H 内可直接执行，不证明任意后续动作或任意
  坐标的持续可用性。
- 正式包不再输出实验数值；质量与滚动效果仍由现行 `observation.quality` 与
  `effect` 表达。

## 9. 命令与产物

```text
# 单元与回归
GOEXPERIMENT=jsonv2 go test ./internal/engine -run 'TestGesture' -count=1
GOEXPERIMENT=jsonv2 go test ./internal/engine -run 'TestSettle|TestQuality|TestScroll|TestCapture|TestAct' -count=1

# 实验/正式包
pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/build-release.ps1 -Output build/experiment-gesture
adb install -r build/experiment-gesture/control.apk

# 版本生成与清单
pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/generate-version.ps1
pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
```

实验原始 JSON 与驱动位于本地忽略目录 `.state/gesture-settle-experiment/`，不随仓库提交。
