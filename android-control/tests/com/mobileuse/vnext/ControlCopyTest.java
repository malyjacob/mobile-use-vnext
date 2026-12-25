package com.mobileuse.vnext;

import java.util.Objects;

/** 受控操作与会话文案的纯 JVM 对照。 */
public final class ControlCopyTest {
    public static void main(String[] args) {
        statusesRespectPriority();
        rolesAndKeysUseControlledLabels();
        actCopyDescribesTargetAndParameters();
        appCopyDescribesTheWindowAction();
        waitAndObservationCopy();
        watchCopyDescribesFrameCount();
        shellCopyDescribesPermissionAndProgress();
        phaseStagesMapWhitelistedWorkPhases();
        resultsUseControlledLabels();
        targetsAreSingleLineRedactedAndBounded();
        System.out.println("ControlCopyTest passed");
    }

    private static void statusesRespectPriority() {
        ControlCopy.WorkView tap = work("act", "tap", "首页");
        assertStatus(false, false, false, "recovering", "active", tap, "inactive",
                "后台服务未启动", "点击底部「启动后台服务」后即可连接使用");
        assertStatus(false, true, false, "blocked", "active", tap, "inactive",
                "正在停止 Agent 操作", "序号 6 · 后台未运行，重启后台后将继续同步停止");
        assertStatus(true, true, false, "blocked", "active", tap, "stop_pending",
                "正在停止 Agent 操作", "序号 6 · 正在通知服务停止并释放控制");
        assertStatus(true, false, false, "recovering", "active", tap, "stale",
                "服务连接中断", "正在等待本机服务恢复同步，状态暂不可确认");
        assertStatus(true, false, true, "recovering", "active", tap, "recovering",
                "正在恢复服务状态", "正在核验当前屏幕与控制能力");
        assertStatus(true, false, true, "blocked", "starting", tap, "blocked",
                "暂时无法控制设备", "原因：设备连接不可用");
        assertStatus(true, false, true, "ready", null, null, "standby", "虚拟屏 · 待命", null);
        assertStatus(true, false, true, "ready", "starting", tap, "starting",
                "正在准备虚拟屏", "正在创建独立虚拟屏并读取初始界面");
        assertStatus(true, false, true, "ready", "active", tap, "working", "正在点击「首页」", null);
        assertStatus(true, false, true, "ready", "active", null, "active_idle",
                "Agent 运行中 · 等待下一步", "会话已就绪，等待 Agent 发起操作");
        assertStatus(true, false, true, "ready", "ended", tap, "ended", "Agent 会话已结束", "用户停止");
        equal("standby", ControlCopy.statusKind(true, false, true, "ready", "unknown", true));
        equal("主屏共享 · 待命", ControlCopy.primaryText("standby", false, true, null));
        equal("共享当前主屏，Agent 启动后将直接操作", hero("standby", true, null, false));
        equal("正在准备主屏控制", ControlCopy.primaryText("starting", false, true, null));
        equal("正在连接主屏并读取初始界面", hero("starting", true, null, false));
        equal("请查看上方提示", hero("blocked", false, null, false));
        equal("其他原因", ControlCopy.heroSubline("ended", false, false, 6, null, null,
                "unknown_end_reason", null, false));
        equal(null, hero("active_idle", false, null, true));
        equal("序号 6 · 停止失败 请重试", ControlCopy.heroSubline("inactive", true, false, 6,
                "停止失败\n请重试\nroot_unavailable", null, null, tap, true));
    }

    private static void assertStatus(boolean running, boolean stopping, boolean fresh, String availability,
            String session, ControlCopy.WorkView work, String status, String title, String subline) {
        String kind = ControlCopy.statusKind(running, stopping, fresh, availability, session, work != null);
        equal(status, kind);
        String primary = ControlCopy.primaryText(kind, stopping, false, work);
        String hero = ControlCopy.heroSubline(kind, stopping, false, 6, null, "device_unavailable",
                "user_stop", work, false);
        equal(title, primary);
        equal(title, ControlCopy.overlayTitle(kind, stopping, false, work));
        equal(subline, hero);
        controlledLine(primary);
        controlledLine(hero);
    }

    private static String hero(String statusKind, boolean primary, ControlCopy.WorkView work,
            boolean hasLastWork) {
        return ControlCopy.heroSubline(statusKind, false, primary, 0, null, null, null, work, hasLastWork);
    }

    private static void rolesAndKeysUseControlledLabels() {
        String[][] roles = {{"button", "按钮"}, {"input", "输入框"}, {"checkbox", "复选框"},
                {"radio", "单选框"}, {"switch", "开关"}, {"toggle", "切换按钮"}, {"scroll", "滚动区域"},
                {"text", "文本"}, {"image", "图片"}, {"group", "分组"}, {"view", "控件"},
                {"root", "页面内容"}};
        for (String[] role : roles) {
            equal(role[1], ControlCopy.roleLabel(role[0], true));
            equal(role[1], ControlCopy.roleLabel(role[0], false));
        }
        equal("屏幕位置", ControlCopy.roleLabel("future_role", true));
        equal("控件", ControlCopy.roleLabel("", false));
        equal("屏幕位置", ControlCopy.roleLabel(null, true));

        String[][] keys = {{"BACK", "按返回键"}, {"HOME", "按桌面键"}, {"ENTER", "按回车键"},
                {"DEL", "按退格键"}, {"TAB", "按 Tab 键"}, {"ESCAPE", "按退出键"},
                {"DPAD_UP", "按方向上键"}, {"DPAD_DOWN", "按方向下键"}, {"APP_SWITCH", "切换最近任务"},
                {"DPAD_LEFT", "按方向左键"}, {"DPAD_RIGHT", "按方向右键"},
                {"DPAD_CENTER", "按确认键"}, {"FORWARD_DEL", "按向前删除键"},
                {"MOVE_HOME", "按移至行首键"}, {"MOVE_END", "按移至行尾键"},
                {"PAGE_UP", "按向上翻页键"}, {"PAGE_DOWN", "按向下翻页键"},
                {"SPACE", "按空格键"}, {"MENU", "按菜单键"}, {"SEARCH", "按搜索键"},
                {"COPY", "按复制键"}, {"CUT", "按剪切键"}, {"PASTE", "按粘贴键"},
                {"CHAR", "按字符键"}, {"DIGIT", "按数字键"},
                {"CTRL+A", "按 Ctrl+A"}, {"SHIFT+ENTER", "按 Shift+Enter"},
                {"CTRL+SHIFT+DPAD_LEFT", "按 Ctrl+Shift+方向左键"},
                {"CTRL+ALT+SHIFT+META+A", "按 Ctrl+Alt+Shift+Meta+A"},
                {"SHIFT+A", "按键"}, {"SHIFT+3", "按键"},
                {"SHIFT+CTRL+A", "按键"}, {"CTRL+CTRL+A", "按键"},
                {"CTRL+HOME", "按键"}, {"ALT+APP_SWITCH", "按键"},
                {"CTRL+", "按键"}, {"CTRL+CTRL", "按键"},
                {"RAW_FUTURE_KEY", "按键"}, {"CTRL+RAW_FUTURE_KEY", "按键"},
                {"A+B", "按键"}, {null, "按键"}};
        for (String[] key : keys) {
            ControlCopy.WorkView work = new ControlCopy.WorkView("P1", "act", null, "act.dispatch", "key",
                    null, null, null, null, key[0], null, null, null, null, null, null, null);
            equal("正在" + key[1], ControlCopy.workTitle(work));
        }
    }

    private static void actCopyDescribesTargetAndParameters() {
        equal("正在点击「搜索」", ControlCopy.workTitle(work("act", "tap", "搜索")));
        equal("正在点击屏幕位置", ControlCopy.workTitle(work("act", "tap", null)));
        ControlCopy.WorkView press = new ControlCopy.WorkView("P1", "act", null, "act.revalidate",
                "long_press", null, "image", null, null, null, null, null, null, null, null, null, null);
        equal("正在长按图片", ControlCopy.workTitle(press));
        equal("正在确认目标", ControlCopy.workDetailLine(press));
        ControlCopy.WorkView scroll = new ControlCopy.WorkView("P1", "act", null, "act.capture", "scroll",
                null, null, "down", "page", null, null, null, null, null, null, null, null);
        equal("正在向下翻页", ControlCopy.workTitle(scroll));
        equal("正在等待操作后界面稳定", ControlCopy.workDetailLine(scroll));
        ControlCopy.WorkView polling = new ControlCopy.WorkView("P1", "act", null, "act.wait.poll", "scroll",
                null, null, "down", "page", null, null, null, null, null, null, null, null);
        equal("正在向下翻页", ControlCopy.workTitle(polling));
        equal("正在等待操作后的界面", hero("working", false, polling, true));
        ControlCopy.WorkView capture = new ControlCopy.WorkView("P1", "act", null, "act.wait.capture", "tap",
                "搜索", null, null, null, null, null, null, null, null, null, null, null);
        equal("正在点击「搜索」", ControlCopy.workTitle(capture));
        equal("正在读取操作后的界面", hero("working", false, capture, true));
        ControlCopy.WorkView submitting = new ControlCopy.WorkView("P1", "act", null, "act.wait.poll", "text",
                "搜索框", "input", null, null, null, 6, true, "搜索", null, null, null, null);
        equal("输入 6 字 · 将点击「搜索」提交", ControlCopy.workDetailLine(submitting));
        String[][] scrollCases = {{"up", "step", "向上微调"}, {"left", "half", "向左半屏滑动"},
                {"right", "full", "向右整屏滚动"}, {"future_direction", "future_amount", "滚动页面"}};
        for (String[] row : scrollCases) {
            ControlCopy.WorkView work = new ControlCopy.WorkView("P1", "act", null, "act.dispatch", "scroll",
                    null, null, row[0], row[1], null, null, null, null, null, null, null, null);
            equal("正在" + row[2], ControlCopy.workTitle(work));
        }
        ControlCopy.WorkView swipe = new ControlCopy.WorkView("P1", "act", null, "act.dispatch", "swipe",
                null, null, "right", null, null, null, null, null, null, null, null, null);
        equal("正在向右滑动屏幕", ControlCopy.workTitle(swipe));
        equal("正在滑动屏幕", ControlCopy.workTitle(work("act", "swipe", null)));
        equal("正在操作", ControlCopy.workTitle(work("act", "new_action", null)));
        equal("正在执行设备操作", ControlCopy.workTitle(work("new_kind", "new_action", null)));
        equal("正在执行设备操作", ControlCopy.workTitle(null));

        ControlCopy.WorkView text = text(null, null, null, null);
        equal("正在输入文字", ControlCopy.workTitle(text));
        equal(null, ControlCopy.workDetailLine(text));
        equal("正在向「搜索框」输入", ControlCopy.workTitle(text("搜索框", null, true, "搜索")));
        equal(null, ControlCopy.workDetailLine(text("搜索框", null, true, "搜索")));
        equal("正在清空输入框", ControlCopy.workTitle(text(null, 0, false, null)));
        equal("正在清空「搜索框」", ControlCopy.workTitle(text("搜索框", 0, false, null)));
        equal("清空内容 · 不提交", ControlCopy.workDetailLine(text("搜索框", 0, false, null)));
        equal("输入 6 字 · 将点击「搜索」提交", hero("working", false, text("搜索框", 6, true, "搜索"), true));
        equal("输入 6 字 · 并提交", ControlCopy.workDetailLine(text(null, 6, true, null)));
        equal("输入 6 字", ControlCopy.workDetailLine(text(null, 6, null, null)));
    }

    private static void appCopyDescribesTheWindowAction() {
        String[][] apps = {{"open", "打开 微信"}, {"claim", "移入 微信 至虚拟屏"},
                {"handoff", "交还 微信 至主屏"}, {"close", "关闭 微信 窗口"}, {"kill", "强停 微信"},
                {"find", "查找应用「微信」"}, {"list", "读取当前窗口列表"}, {"future_kind", "操作应用"}};
        for (String[] app : apps) {
            equal("正在" + app[1], ControlCopy.workTitle(app(app[0], "微信", 1)));
        }
        equal("正在关闭 微信 的 3 个窗口", ControlCopy.workTitle(app("close", "微信", 3)));
        equal("正在关闭 3 个应用窗口", ControlCopy.workTitle(app("close", null, 3)));
        equal("正在关闭应用窗口", ControlCopy.workTitle(app("close", null, null)));
        equal("正在打开应用", ControlCopy.workTitle(app("open", null, null)));
    }

    private static void waitAndObservationCopy() {
        String[][] waits = {{"exists", "等待目标出现"}, {"absent", "等待目标消失"},
                {"unique", "等待唯一目标满足条件"}, {"stable", "等待界面稳定"}, {"elapsed", "定时等待"},
                {"future_condition", "等待界面"}};
        for (String[] row : waits) {
            equal("正在" + row[1], ControlCopy.workTitle(work("wait_for", row[0], "首页")));
        }
        ControlCopy.WorkView wait = new ControlCopy.WorkView("P1", "wait_for", null, "wait_for.poll", "exists",
                null, null, null, null, null, null, null, null, null, 10, null, true);
        equal("正在等待目标出现", ControlCopy.workTitle(wait));
        equal("最多等待 10 秒", ControlCopy.workDetailLine(wait));
        equal(null, ControlCopy.workDetailLine(work("wait_for", "stable", null)));
        ControlCopy.WorkView observe = new ControlCopy.WorkView("P1", "observe", null, "observe.capture",
                "wait", null, null, null, null, null, null, null, null, null, null, null, true);
        equal("正在等待后观察界面并截图", ControlCopy.workTitle(observe));
        equal("正在观察当前界面", ControlCopy.workTitle(work("observe", "capture", null)));
        equal("正在截取当前画面", ControlCopy.workTitle(work("snap", null, null)));
        equal("正在初始化会话画面", ControlCopy.workTitle(work("start", "virtual", null)));
        equal("正在初始化主屏画面", ControlCopy.workTitle(work("start", "primary", null)));
    }

    private static void watchCopyDescribesFrameCount() {
        ControlCopy.WorkView watch = new ControlCopy.WorkView("P1", "watch", null, "watch.capture",
                null, null, null, null, null, null, null, null, null, null, null, 6, null);
        equal("正在连续观察画面", ControlCopy.workTitle(watch));
        equal("采样 6 帧", ControlCopy.workDetailLine(watch));
        equal(null, ControlCopy.workDetailLine(work("watch", null, null)));
        equal("连续观察画面 · 已完成", ControlCopy.lastWorkSummary(
                new ControlCopy.LastWorkView(watch, "succeeded", null, null,
                        "2026-12-04T03:10:02Z")));
    }

    private static void shellCopyDescribesPermissionAndProgress() {
        String[][] phases = {{"admitted", "准备中"}, {"shell.preparing", "准备中"},
                {"shell.dispatch", "已派发"}, {"shell.running", "运行中"}, {"shell.terminating", "结束中"},
                {"future_phase", "进度待确认"}};
        for (String[] phase : phases) {
            ControlCopy.WorkView shell = new ControlCopy.WorkView("P1", "shell", null, phase[0], "shell",
                    null, null, null, null, null, null, null, null, 42, null, null, null);
            equal("正在执行受管命令", ControlCopy.workTitle(shell));
            equal("Shell 权限 · 42 字符 · " + phase[1], ControlCopy.workDetailLine(shell));
        }
        ControlCopy.WorkView root = new ControlCopy.WorkView("P1", "shell", null, "shell.running", "root",
                null, null, null, null, null, null, null, null, 0, null, null, null);
        equal("正在执行 Root 命令", ControlCopy.workTitle(root));
        equal("Root 权限 · 0 字符 · 运行中", ControlCopy.workDetailLine(root));
        equal("Shell 权限 · 进度待确认", ControlCopy.workDetailLine(work("shell", "future_permission", null)));
    }

    /**
     * 四段进度轨的纯 Java 映射：白名单封闭、工具时间轴严格单调向前、未知相态收敛为
     * {@code unknown} 且绝不回显原文。映射只用于显示，不参与授权或停止判定。
     */
    private static void phaseStagesMapWhitelistedWorkPhases() {
        // 裸短码。
        equal("admitted", ControlCopy.phaseStage("admitted"));
        equal("dispatch", ControlCopy.phaseStage("dispatch"));
        equal("execute", ControlCopy.phaseStage("read"));
        equal("execute", ControlCopy.phaseStage("capture"));
        equal("execute", ControlCopy.phaseStage("observe"));
        equal("execute", ControlCopy.phaseStage("running"));
        equal("commit", ControlCopy.phaseStage("finished"));

        // 每个工具的时间轴：段位序号只增不减（绝不出现 1 → 3 → 2 回跳）。
        assertStageTimeline(
                new String[]{"admitted", "act.revalidate", "act.dispatch", "act.settle.tree",
                        "act.capture", "act.tree", "act.project", "act.image", "act.baseline",
                        "act.post_observation", "act.commit", "finished"},
                new String[]{"admitted", "dispatch", "dispatch", "execute", "execute", "execute",
                        "execute", "execute", "execute", "execute", "commit", "commit"});
        assertStageTimeline(
                new String[]{"admitted", "act.dispatch", "act.wait.poll", "act.wait.capture", "act.wait.tree",
                        "act.wait.image", "act.wait.project", "act.wait.baseline", "act.wait.commit", "finished"},
                new String[]{"admitted", "dispatch", "execute", "execute", "execute", "execute", "execute",
                        "execute", "commit", "commit"});
        assertStageTimeline(
                new String[]{"admitted", "shell.preparing", "shell.dispatch", "shell.running",
                        "shell.terminating", "finished"},
                new String[]{"admitted", "admitted", "dispatch", "execute", "execute", "commit"});
        assertStageTimeline(
                new String[]{"admitted", "observe.capture", "observe.settle.tree", "observe.commit"},
                new String[]{"admitted", "execute", "execute", "commit"});
        assertStageTimeline(
                new String[]{"admitted", "app.open.capture", "app.open.project", "app.open.commit"},
                new String[]{"admitted", "execute", "execute", "commit"});
        assertStageTimeline(
                new String[]{"admitted", "snap.capture", "snap.image", "snap.commit"},
                new String[]{"admitted", "execute", "execute", "commit"});
        assertStageTimeline(
                new String[]{"admitted", "watch.capture", "watch.image", "watch.commit"},
                new String[]{"admitted", "execute", "execute", "commit"});
        assertStageTimeline(
                new String[]{"admitted", "wait_for.poll", "wait_for.capture", "wait_for.tree",
                        "wait_for.image", "wait_for.project", "wait_for.baseline", "wait_for.commit"},
                new String[]{"admitted", "execute", "execute", "execute", "execute", "execute",
                        "execute", "commit"});
        assertStageTimeline(
                new String[]{"admitted", "act.partial.commit"},
                new String[]{"admitted", "commit"});
        assertStageTimeline(
                new String[]{"admitted", "act.delivery.commit"},
                new String[]{"admitted", "commit"});
        // app(find|list) 只发裸 read：准入后直接进入执行，不经过派发段。
        assertStageTimeline(
                new String[]{"admitted", "read"},
                new String[]{"admitted", "execute"});
        equal("admitted", ControlCopy.phaseStage("open_app.preparing"));
        equal("dispatch", ControlCopy.phaseStage("open_app.dispatch"));
        equal("execute", ControlCopy.phaseStage("start.capture"));

        // 未知收敛：null、空白、畸形点、未知工具/步骤与超长原文一律 unknown。
        equal("unknown", ControlCopy.phaseStage(null));
        equal("unknown", ControlCopy.phaseStage(""));
        equal("unknown", ControlCopy.phaseStage(" \t　"));
        equal("unknown", ControlCopy.phaseStage(".leading"));
        equal("unknown", ControlCopy.phaseStage("trailing."));
        equal("unknown", ControlCopy.phaseStage("future"));
        equal("unknown", ControlCopy.phaseStage("future.step"));
        equal("unknown", ControlCopy.phaseStage("act.future_step"));
        equal("unknown", ControlCopy.phaseStage("act.wait.dispatch"));
        equal("unknown", ControlCopy.phaseStage("snap.read"));
        equal("unknown", ControlCopy.phaseStage("wait_for.dispatch"));
        StringBuilder longPhase = new StringBuilder("act.");
        for (int i = 0; i < 400; i++) {
            longPhase.append('x');
        }
        equal("unknown", ControlCopy.phaseStage(longPhase.toString()));

        // 五值封闭：任意输入只可能得到这五个受控枚举。
        String[] whitelist = {"admitted", "dispatch", "execute", "commit", "unknown"};
        String[] samples = {null, "", "admitted", "dispatch", "read", "finished", "act.revalidate",
                "act.settle.tree", "shell.preparing", "wait_for.commit", "app.open.capture",
                "future.step", longPhase.toString()};
        for (String sample : samples) {
            boolean known = false;
            String stage = ControlCopy.phaseStage(sample);
            for (String allowed : whitelist) {
                if (allowed.equals(stage)) {
                    known = true;
                    break;
                }
            }
            if (!known) throw new AssertionError("stage outside the whitelist: " + stage);
        }

        // 反向对照：把 act.revalidate 归入执行、或把 shell.preparing 归入派发，
        // 下面两条单调断言会失败；它们锁定「确认/准备 → 派发 → 执行」的先后关系。
        check(stageOrdinal(ControlCopy.phaseStage("shell.preparing"))
                        < stageOrdinal(ControlCopy.phaseStage("shell.dispatch")),
                "shell.preparing must stay before shell.dispatch");
        check(stageOrdinal(ControlCopy.phaseStage("act.revalidate"))
                        <= stageOrdinal(ControlCopy.phaseStage("act.dispatch")),
                "act.revalidate must never outrank act.dispatch");
        check(stageOrdinal(ControlCopy.phaseStage("act.dispatch"))
                        < stageOrdinal(ControlCopy.phaseStage("act.capture")),
                "act.dispatch must stay before act.capture");
    }

    private static void assertStageTimeline(String[] phases, String[] expectedStages) {
        if (phases.length != expectedStages.length) {
            throw new AssertionError("timeline tables differ in length");
        }
        int previous = 0;
        for (int i = 0; i < phases.length; i++) {
            String stage = ControlCopy.phaseStage(phases[i]);
            equal(expectedStages[i], stage);
            int ordinal = stageOrdinal(stage);
            if (ordinal < previous) {
                throw new AssertionError("stage went backwards at " + phases[i] + ": " + stage);
            }
            previous = ordinal;
        }
    }

    private static int stageOrdinal(String stage) {
        switch (stage) {
            case "admitted": return 1;
            case "dispatch": return 2;
            case "execute": return 3;
            case "commit": return 4;
            default: return -1;
        }
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }

    private static void resultsUseControlledLabels() {
        String[][] statuses = {{"succeeded", "已完成"}, {"partial", "部分完成"},
                {"uncertain", "结果待确认"}, {"cancelled", "已取消"}, {"failed", "未完成"},
                {"future_status", "状态未知"}};
        for (String[] status : statuses) {
            equal(status[1], ControlCopy.lastWorkStatusLabel(status[0]));
        }
        String[][] details = {{"effect_observed", "页面已变化"}, {"effect_not_observed", "未见变化"},
                {"effect_unknown", "变化未确认"}, {"wait_matched", "已匹配"}, {"wait_stable", "界面已稳定"},
                {"wait_elapsed", "定时等待结束"}, {"wait_timeout", "等待超时"}, {"shell_exited", "已退出"}, {"shell_timeout", "执行超时"},
                {"shell_cancelled", "已取消"}, {"shell_not_started", "未启动"}, {"shell_unknown", "状态未知"},
                {"device_busy", "设备忙，未执行"}, {"session_ended", "会话已结束"}, {"stopped", "已被停止"},
                {"control_revoked", "已被停止"}, {"permission_denied", "权限受限"},
                {"shizuku_unavailable", "权限受限"}, {"app_not_found", "未找到目标应用"},
                {"root_unavailable", "操作失败"}, {null, null}, {"", null}};
        for (String[] detail : details) {
            equal(detail[1], ControlCopy.lastWorkDetailLabel(last("tap", detail[0], null)));
        }
        equal("页面已滚动", ControlCopy.lastWorkDetailLabel(last("scroll", "effect_observed", null)));
        equal("未见页面滚动", ControlCopy.lastWorkDetailLabel(last("scroll", "effect_not_observed", null)));
        equal("正常结束", ControlCopy.lastWorkDetailLabel(last("shell", "shell_exited", 0)));
        equal("退出码 -1", ControlCopy.lastWorkDetailLabel(last("shell", "shell_exited", -1)));
        ControlCopy.LastWorkView last = last("tap", "effect_observed", null);
        equal("点击「首页」 · 页面已变化", ControlCopy.lastWorkSummary(last));
        equal("点击「首页」 · 已完成", ControlCopy.lastWorkSummary(last("tap", null, null)));
        ControlCopy.WorkView textWork = new ControlCopy.WorkView("P1", "act", null, "finished",
                "text", "搜索框", "input", null, null, null, 7, false, null, null, null, null, null);
        equal("向「搜索框」输入 · 输入 7 字 · 不提交 · 已完成",
                ControlCopy.lastWorkSummary(new ControlCopy.LastWorkView(textWork, "succeeded",
                        null, null, "2026-12-04T03:10:02Z")));
        ControlCopy.WorkView clearWork = new ControlCopy.WorkView("P1", "act", null, "finished",
                "text", "搜索框", "input", null, null, null, 0, false, null, null, null, null, null);
        equal("清空「搜索框」 · 不提交 · 已完成",
                ControlCopy.lastWorkSummary(new ControlCopy.LastWorkView(clearWork, "succeeded",
                        null, null, "2026-12-04T03:10:02Z")));
        ControlCopy.WorkView shellWork = new ControlCopy.WorkView("P1", "shell", null, "finished",
                "shell", null, null, null, null, null, null, null, null, 6, null, null, null);
        equal("执行受管命令 · 6 字符 · 正常结束",
                ControlCopy.lastWorkSummary(new ControlCopy.LastWorkView(shellWork, "succeeded",
                        "shell_exited", 0, "2026-12-04T03:10:02Z")));
        equal("上一步：点击「首页」 · 页面已变化", ControlCopy.lastWorkFocus(last, "working"));
        equal("刚刚：点击「首页」 · 页面已变化", ControlCopy.lastWorkFocus(last, "active_idle"));
        equal("最后操作：点击「首页」 · 页面已变化", ControlCopy.lastWorkFocus(last, "ended"));
        for (String kind : new String[] {"inactive", "stop_pending", "stale", "recovering", "blocked",
                "standby", "starting"}) {
            equal(null, ControlCopy.lastWorkFocus(last, kind));
        }
        equal(null, ControlCopy.lastWorkFocus(null, "active_idle"));
    }

    private static void targetsAreSingleLineRedactedAndBounded() {
        equal(null, ControlCopy.sanitizeTarget(" \t\r\n\u2028\u0085　", 24));
        equal("搜索 框 确认", ControlCopy.sanitizeTarget("  搜索\r\n　框\u2028确认　", 24));
        equal("令牌 本机私有配置", ControlCopy.sanitizeTarget("control_token files/connection.json", 24));
        StringBuilder longTarget = new StringBuilder();
        for (int i = 0; i < 25; i++) {
            longTarget.appendCodePoint(0x1F50D);
        }
        String truncated = ControlCopy.sanitizeTarget(longTarget.toString(), ControlWireRules.MAX_TARGET_RUNES);
        equal(24, truncated.codePointCount(0, truncated.length()));
        equal(longTarget.substring(0, 46) + "…", truncated);
        ControlCopy.WorkView submit = text("files/connection.json", 6, true, "mcp_token " + longTarget);
        equal("正在向「本机私有配置」输入", ControlCopy.workTitle(submit));
        equal(16, submit.submitTarget.codePointCount(0, submit.submitTarget.length()));
        equal("输入 6 字 · 将点击「" + submit.submitTarget + "」提交", ControlCopy.workDetailLine(submit));
        controlledLine(ControlCopy.workDetailLine(text(null, 6, true, "提交\n确认")));

        OverlayLogic.SubtitleInput overlay = new OverlayLogic.SubtitleInput();
        overlay.fresh = true;
        overlay.backgroundRunning = true;
        overlay.availabilityState = "ready";
        overlay.hasSession = true;
        overlay.sessionState = "active";
        overlay.hasWork = true;
        ControlCopy.WorkView projecting = new ControlCopy.WorkView("P1", "act", null, "act.project", "tap",
                null, null, null, null, null, null, null, null, null, null, null, null);
        overlay.workDetailLine = ControlCopy.workDetailLine(projecting);
        overlay.hasLastWork = true;
        overlay.lastWorkSummary = ControlCopy.lastWorkSummary(last("tap", null, null));
        overlay.title = ControlCopy.workTitle(projecting);
        equal("上一步：点击「首页」 · 已完成", OverlayLogic.panelSubtitle(overlay));
        controlledLine(OverlayLogic.panelSubtitle(overlay));
    }

    private static ControlCopy.WorkView work(String kind, String action, String target) {
        return new ControlCopy.WorkView("P1", kind, null, "act.dispatch", action, target, null, null,
                null, null, null, null, null, null, null, null, null);
    }

    private static ControlCopy.WorkView text(String target, Integer length, Boolean submits, String submit) {
        return new ControlCopy.WorkView("P1", "act", null, "act.dispatch", "text", target, "input",
                null, null, null, length, submits, submit, null, null, null, null);
    }

    private static ControlCopy.WorkView app(String appKind, String target, Integer count) {
        return new ControlCopy.WorkView("P1", "app", appKind, "admitted", null, target, null, null,
                null, null, null, null, null, null, null, count, null);
    }

    private static ControlCopy.LastWorkView last(String action, String detail, Integer exitCode) {
        ControlCopy.WorkView work = work("shell".equals(action) ? "shell" : "act", action, "首页");
        return new ControlCopy.LastWorkView(work, "succeeded", detail, exitCode, "2026-12-04T03:10:02Z");
    }

    private static void controlledLine(String text) {
        if (text == null) return;
        for (String fragment : new String[] {"控制同步已确认", "来源 P", "构造公开树", "读取节点树",
                "采集中", "提交观察", "已接纳", "agent · ", "\n", "\r", "\u2028", "\u0085"}) {
            if (text.contains(fragment)) throw new AssertionError("Unexpected fragment in user copy: " + fragment);
        }
    }

    private static void equal(Object expected, Object actual) {
        if (!Objects.equals(expected, actual)) {
            throw new AssertionError("Expected " + expected + " but got " + actual);
        }
    }
}
