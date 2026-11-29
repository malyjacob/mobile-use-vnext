package com.mobileuse.vnext;

/**
 * Pure JVM checks for the three-state overlay decision core: legacy preference normalization,
 * non-redundant panel subtitles, dock/pull-out thresholds and on-screen transition anchors.
 */
public final class OverlayLogicTest {
    public static void main(String[] args) {
        parseFormMigratesLegacyForms();
        subtitleHidesOnStandbyAndRecovering();
        subtitleReportsStopAndConnectionState();
        subtitleReportsAvailabilityAndSessionState();
        subtitleDescribesIdleSessionAndActiveWork();
        subtitleNeverEchoesTheTitle();
        dockAndPullOutThresholds();
        transitionAnchorsStayInsideBounds();
        ballAnchorsFollowTheDockedSide();
        pulledBallAnchorsKeepTheReleaseOffset();
        clampStaysInsideTheRange();
        sizeConstantsMatchTheProposal();
        System.out.println("OverlayLogicTest passed");
    }

    private static void parseFormMigratesLegacyForms() {
        check(OverlayLogic.FORM_BALL.equals(OverlayLogic.parseForm("ball")),
                "ball stays ball");
        check(OverlayLogic.FORM_EDGE_HANDLE.equals(OverlayLogic.parseForm("edge_handle")),
                "edge_handle stays edge_handle");
        check(OverlayLogic.FORM_PANEL.equals(OverlayLogic.parseForm("panel")),
                "panel stays panel");
        check(OverlayLogic.FORM_PANEL.equals(OverlayLogic.parseForm("bar")),
                "legacy bar migrates to panel");
        check(OverlayLogic.FORM_PANEL.equals(OverlayLogic.parseForm("window")),
                "legacy window migrates to panel");
        check(OverlayLogic.FORM_BALL.equals(OverlayLogic.parseForm(null)),
                "null falls back to ball");
        check(OverlayLogic.FORM_BALL.equals(OverlayLogic.parseForm("")),
                "an empty preference falls back to ball");
        check(OverlayLogic.FORM_BALL.equals(OverlayLogic.parseForm("BALL")),
                "a case variant falls back to ball");
        check(OverlayLogic.FORM_BALL.equals(OverlayLogic.parseForm("edge")),
                "an unknown value falls back to ball");
        check(OverlayLogic.FORM_BALL.equals(OverlayLogic.parseForm("panel ")),
                "a padded value is unknown and falls back to ball");

        // 反向对照：把旧 "bar"/"window" 当成回退值或直接丢弃时，下面两条断言失败。
        check(!OverlayLogic.FORM_BALL.equals(OverlayLogic.parseForm("bar"))
                        && OverlayLogic.FORM_PANEL.equals(OverlayLogic.parseForm("bar")),
                "bar must migrate to panel, not fall back to ball");
        check(!OverlayLogic.FORM_BALL.equals(OverlayLogic.parseForm("window"))
                        && OverlayLogic.FORM_PANEL.equals(OverlayLogic.parseForm("window")),
                "window must migrate to panel, not fall back to ball");
    }

    private static void subtitleHidesOnStandbyAndRecovering() {
        OverlayLogic.SubtitleInput standby = standby();
        String idleSubtitle = OverlayLogic.panelSubtitle(standby);
        check(idleSubtitle == null, "normal standby hides the subtitle");
        check(panelSubtitle(null) == null, "null input has no subtitle");

        // 反向对照：待命若原样回显主标题（或任何非 null），下面两条断言失败。
        check(idleSubtitle == null && !standby.title.equals(idleSubtitle),
                "standby must not echo the title text");

        OverlayLogic.SubtitleInput recovering = standby();
        recovering.availabilityState = "recovering";
        check(OverlayLogic.panelSubtitle(recovering) == null,
                "recovering is already covered by the title");
    }

    private static void subtitleReportsStopAndConnectionState() {
        OverlayLogic.SubtitleInput stopping = standby();
        stopping.title = "虚拟屏 · 运行中";
        stopping.stopPending = true;
        stopping.stopSeq = 7L;
        check("序号 7 · 正在同步服务".equals(OverlayLogic.panelSubtitle(stopping)),
                "stop pending reports the sequence while syncing");
        stopping.stopError = true;
        check("序号 7 · 同步重试中".equals(OverlayLogic.panelSubtitle(stopping)),
                "stop retry keeps the sequence and switches the wording");
        stopping.stopSeq = 12L;
        String retried = OverlayLogic.panelSubtitle(stopping);
        check(retried != null && retried.contains("12"),
                "stop subtitle keeps the current sequence number");

        // stopPending 先于连接失鲜：本地停止已开始，不能退回泛化的断线提示。
        OverlayLogic.SubtitleInput stoppingStale = standby();
        stoppingStale.fresh = false;
        stoppingStale.backgroundRunning = false;
        stoppingStale.stopPending = true;
        stoppingStale.stopSeq = 4L;
        check("序号 4 · 正在同步服务".equals(OverlayLogic.panelSubtitle(stoppingStale)),
                "stop pending wins over the stale-connection branch");

        OverlayLogic.SubtitleInput staleRunning = standby();
        staleRunning.fresh = false;
        check("连接重试中 · 停止入口仍可用".equals(OverlayLogic.panelSubtitle(staleRunning)),
                "stale connection with a running background still advertises stop");
        staleRunning.backgroundRunning = false;
        check("后台未运行".equals(OverlayLogic.panelSubtitle(staleRunning)),
                "stale connection without a background explains why nothing is running");

        OverlayLogic.SubtitleInput staleWork = standby();
        staleWork.fresh = false;
        staleWork.hasSession = true;
        staleWork.sessionState = "active";
        staleWork.hasWork = true;
        staleWork.workText = "截图";
        staleWork.availabilityState = "blocked";
        staleWork.availabilityReasonLabel = "设备离线";
        check("连接重试中 · 停止入口仍可用".equals(OverlayLogic.panelSubtitle(staleWork)),
                "stale branch wins over session, availability and work context");
    }

    private static void subtitleReportsAvailabilityAndSessionState() {
        OverlayLogic.SubtitleInput blocked = standby();
        blocked.availabilityState = "blocked";
        blocked.availabilityReasonLabel = " 设备授权被占用 ";
        check("原因：设备授权被占用".equals(OverlayLogic.panelSubtitle(blocked)),
                "blocked reports the trimmed reason label");
        blocked.availabilityReasonLabel = null;
        check(OverlayLogic.panelSubtitle(blocked) == null,
                "blocked without a reason labels nothing");
        blocked.availabilityReasonLabel = "   ";
        check(OverlayLogic.panelSubtitle(blocked) == null,
                "blocked with a blank reason labels nothing");

        // blocked 先于会话分支：可用性阻断时不再描述正在进行的工作。
        OverlayLogic.SubtitleInput blockedActive = standby();
        blockedActive.availabilityState = "blocked";
        blockedActive.availabilityReasonLabel = "同步受限";
        blockedActive.hasSession = true;
        blockedActive.sessionState = "active";
        blockedActive.hasWork = true;
        blockedActive.workText = "截图";
        check("原因：同步受限".equals(OverlayLogic.panelSubtitle(blockedActive)),
                "blocked reason wins over active work");

        OverlayLogic.SubtitleInput starting = standby();
        starting.hasSession = true;
        starting.sessionState = "starting";
        starting.sessionModeLabel = "虚拟屏";
        check("虚拟屏 · 初始化会话".equals(OverlayLogic.panelSubtitle(starting)),
                "starting session names the mode and the initialization");
        starting.sessionModeLabel = "   ";
        check(OverlayLogic.panelSubtitle(starting) == null,
                "starting session without a mode label has nothing to add");

        OverlayLogic.SubtitleInput ended = standby();
        ended.hasSession = true;
        ended.sessionState = "ended";
        ended.sessionModeLabel = "主屏共享";
        check("上次模式：主屏共享".equals(OverlayLogic.panelSubtitle(ended)),
                "ended session remembers the previous mode");
        ended.sessionModeLabel = null;
        check(OverlayLogic.panelSubtitle(ended) == null,
                "ended session without a mode label has nothing to add");
    }

    private static void subtitleDescribesIdleSessionAndActiveWork() {
        OverlayLogic.SubtitleInput idleSession = standby();
        idleSession.hasSession = true;
        idleSession.sessionState = "active";
        idleSession.sessionModeLabel = "虚拟屏";
        check("虚拟屏".equals(OverlayLogic.panelSubtitle(idleSession)),
                "an idle session shows just its mode");
        idleSession.sessionOrigin = " notification ";
        check("虚拟屏 · 来源 notification".equals(OverlayLogic.panelSubtitle(idleSession)),
                "an idle session appends the trimmed origin");
        idleSession.sessionModeLabel = "   ";
        check("来源 notification".equals(OverlayLogic.panelSubtitle(idleSession)),
                "an origin-only idle session still explains where it came from");
        idleSession.sessionOrigin = null;
        check(OverlayLogic.panelSubtitle(idleSession) == null,
                "an idle session without mode or origin hides the subtitle");

        OverlayLogic.SubtitleInput work = standby();
        work.hasSession = true;
        work.sessionState = "active";
        work.hasWork = true;
        work.workText = "截图";
        check("阶段：截图".equals(OverlayLogic.panelSubtitle(work)),
                "active work shows the current stage");
        work.workText = " 截图 ";
        check("阶段：截图".equals(OverlayLogic.panelSubtitle(work)),
                "stage text is trimmed");
        work.workText = "   ";
        check("阶段：执行中".equals(OverlayLogic.panelSubtitle(work)),
                "blank stage text falls back to a neutral stage label");
        work.workText = null;
        check("阶段：执行中".equals(OverlayLogic.panelSubtitle(work)),
                "null stage text falls back to a neutral stage label");
        work.workText = "截图";
        work.phaseLabel = "采集";
        check("阶段：截图（采集）".equals(OverlayLogic.panelSubtitle(work)),
                "a known phase is appended in parentheses");
        work.phaseLabel = " 未知 ";
        check("阶段：截图".equals(OverlayLogic.panelSubtitle(work)),
                "the placeholder phase 未知 is omitted");
        work.phaseLabel = "   ";
        check("阶段：截图".equals(OverlayLogic.panelSubtitle(work)),
                "a blank phase is omitted");
        work.primaryMode = true;
        work.phaseLabel = "采集";
        check("主屏共享 · 阶段：截图（采集）".equals(OverlayLogic.panelSubtitle(work)),
                "primary-screen sharing prefixes the stage line");

        work.primaryMode = false;
        work.phaseLabel = null;
        work.workText = "   ";
        work.title = "虚拟屏 · 运行中";
        check("阶段：执行中".equals(OverlayLogic.panelSubtitle(work)),
                "virtual-screen work keeps the plain stage prefix");
    }

    private static void subtitleNeverEchoesTheTitle() {
        OverlayLogic.SubtitleInput standby = standby();
        OverlayLogic.SubtitleInput recovering = standby();
        recovering.availabilityState = "recovering";

        OverlayLogic.SubtitleInput stopping = standby();
        stopping.title = "虚拟屏 · 运行中";
        stopping.stopPending = true;
        stopping.stopSeq = 3L;

        OverlayLogic.SubtitleInput staleRunning = standby();
        staleRunning.fresh = false;

        OverlayLogic.SubtitleInput staleStopped = standby();
        staleStopped.fresh = false;
        staleStopped.backgroundRunning = false;

        OverlayLogic.SubtitleInput blocked = standby();
        blocked.availabilityState = "blocked";
        blocked.availabilityReasonLabel = "设备授权被占用";

        OverlayLogic.SubtitleInput starting = standby();
        starting.hasSession = true;
        starting.sessionState = "starting";
        starting.sessionModeLabel = "虚拟屏";

        OverlayLogic.SubtitleInput ended = standby();
        ended.hasSession = true;
        ended.sessionState = "ended";
        ended.sessionModeLabel = "主屏共享";

        OverlayLogic.SubtitleInput idleSession = standby();
        idleSession.hasSession = true;
        idleSession.sessionState = "active";
        idleSession.sessionModeLabel = "虚拟屏";
        idleSession.sessionOrigin = "notification";

        OverlayLogic.SubtitleInput activeWork = standby();
        activeWork.title = "虚拟屏 · 运行中";
        activeWork.hasSession = true;
        activeWork.sessionState = "active";
        activeWork.hasWork = true;
        activeWork.workText = "截图";
        activeWork.phaseLabel = "采集";

        OverlayLogic.SubtitleInput duplicateWork = standby();
        duplicateWork.title = "阶段：截图";
        duplicateWork.hasSession = true;
        duplicateWork.sessionState = "active";
        duplicateWork.hasWork = true;
        duplicateWork.workText = "截图";

        OverlayLogic.SubtitleInput duplicateIdle = standby();
        duplicateIdle.title = "虚拟屏";
        duplicateIdle.hasSession = true;
        duplicateIdle.sessionState = "active";
        duplicateIdle.sessionModeLabel = "虚拟屏";

        OverlayLogic.SubtitleInput[] cases = {
                standby, recovering, stopping, staleRunning, staleStopped, blocked, starting,
                ended, idleSession, activeWork, duplicateWork, duplicateIdle};
        int informative = 0;
        for (int i = 0; i < cases.length; i++) {
            String subtitle = OverlayLogic.panelSubtitle(cases[i]);
            check(subtitle == null
                            || (!subtitle.trim().isEmpty() && !subtitle.equals(cases[i].title)),
                    "subtitle must be null or a non-empty line that differs from the title: case "
                            + i);
            if (subtitle != null) {
                informative++;
            }
        }
        check(informative >= 7, "the matrix must exercise informative branches, got " + informative);
        check(OverlayLogic.panelSubtitle(duplicateWork) == null,
                "a work subtitle identical to the title is dropped");
        check(OverlayLogic.panelSubtitle(duplicateIdle) == null,
                "an idle-session subtitle identical to the title is dropped");
        check(OverlayLogic.panelSubtitle(standby) == null && !standby.title.equals(
                OverlayLogic.panelSubtitle(standby)), "standby must not echo the title text");
    }

    private static void dockAndPullOutThresholds() {
        check(OverlayLogic.shouldDock(16, 144, 1080, 16),
                "a ball at x=16 touches the left dock threshold");
        check(!OverlayLogic.shouldDock(17, 144, 1080, 16),
                "a ball at x=17 is free of the left dock threshold");
        check(OverlayLogic.shouldDock(1080 - 144 - 16, 144, 1080, 16),
                "a ball whose right edge is 16 from the border docks right");
        check(!OverlayLogic.shouldDock(1080 - 144 - 17, 144, 1080, 16),
                "a ball whose right edge is 17 from the border stays free");
        check(!OverlayLogic.shouldRestoreBall(44, 44),
                "pulling out exactly 44dp does not restore the ball");
        check(OverlayLogic.shouldRestoreBall(45, 44),
                "pulling out 45dp restores the ball");
        check(!OverlayLogic.shouldRestoreBall(0, 44),
                "no pull-out does not restore the ball");
    }

    private static void transitionAnchorsStayInsideBounds() {
        OverlayLogic.Anchor right = OverlayLogic.anchorForTransition(
                true, 500, 780, 300, 1080, 1920, 36);
        check(right.x == 264 && right.y == 500,
                "right-docked panel keeps the 12dp margin and the current y");
        OverlayLogic.Anchor left = OverlayLogic.anchorForTransition(
                false, 500, 780, 300, 1080, 1920, 36);
        check(left.x == 36 && left.y == 500, "left-docked panel keeps the margin");

        // 窄视口（maxX < 2*margin）：两侧边距压到可移动宽度一半，左右对称且不越界。
        OverlayLogic.Anchor narrowRight = OverlayLogic.anchorForTransition(
                true, 500, 200, 300, 240, 1920, 60);
        check(narrowRight.x == 20, "narrow right dock uses half of the available travel");
        check(narrowRight.x + 200 <= 240, "narrow right dock keeps the panel inside the bounds");
        OverlayLogic.Anchor narrowLeft = OverlayLogic.anchorForTransition(
                false, 500, 200, 300, 240, 1920, 60);
        check(narrowLeft.x == 20, "narrow left dock uses half of the available travel");
        check(narrowLeft.x + 200 <= 240, "narrow left dock keeps the panel inside the bounds");
        check(narrowLeft.x == narrowRight.x,
                "narrow viewport anchors stay symmetrical instead of favouring one side");
        // 防御：调用方未先按 bounds 收窄面板宽度时，x 也不得为负。
        OverlayLogic.Anchor overWide = OverlayLogic.anchorForTransition(
                true, 500, 260, 300, 240, 1920, 12);
        check(overWide.x == 0, "a panel wider than the bounds still anchors at x=0");
        check(OverlayLogic.anchorForTransition(
                false, 500, 260, 300, 240, 1920, 12).x == 0,
                "a panel wider than the bounds keeps both sides at x=0");
        // 正向对照：可移动宽度刚好容纳两侧边距时仍使用完整 12dp 边距。
        OverlayLogic.Anchor balancedRight = OverlayLogic.anchorForTransition(
                true, 500, 168, 300, 240, 1920, 36);
        OverlayLogic.Anchor balancedLeft = OverlayLogic.anchorForTransition(
                false, 500, 168, 300, 240, 1920, 36);
        check(balancedLeft.x == 36 && balancedRight.x == 36,
                "equal room on both sides keeps the full 12dp margin");

        check(OverlayLogic.anchorForTransition(false, -50, 780, 300, 1080, 1920, 36).y == 0,
                "transition anchor clamps a negative y to 0");
        check(OverlayLogic.anchorForTransition(false, 1900, 780, 300, 1080, 1920, 36).y == 1620,
                "transition anchor clamps y to boundsHeight - panelHeight");
        check(OverlayLogic.anchorForTransition(false, 50, 780, 300, 1080, 200, 36).y == 0,
                "a panel taller than the bounds anchors at y=0");
    }

    private static void ballAnchorsFollowTheDockedSide() {
        OverlayLogic.Anchor right = OverlayLogic.ballAnchor(true, 500, 144, 1080, 1920, 36);
        check(right.x == 1080 - 144 - 36 && right.y == 500,
                "docked-right ball keeps the 12dp edge margin");
        OverlayLogic.Anchor left = OverlayLogic.ballAnchor(false, 500, 144, 1080, 1920, 36);
        check(left.x == 36 && left.y == 500, "docked-left ball keeps the edge margin");

        check(OverlayLogic.ballAnchor(false, -10, 144, 1080, 1920, 36).y == 0,
                "ball anchor clamps a negative y");
        check(OverlayLogic.ballAnchor(false, 1900, 144, 1080, 1920, 36).y == 1776,
                "ball anchor clamps y to boundsHeight - ballSize");
        check(OverlayLogic.ballAnchor(false, 50, 144, 1080, 100, 36).y == 0,
                "a ball taller than the bounds anchors at y=0");
        check(OverlayLogic.ballAnchor(true, 50, 200, 100, 1920, 36).x == 0,
                "a ball wider than the bounds anchors at x=0");
    }

    private static void pulledBallAnchorsKeepTheReleaseOffset() {
        OverlayLogic.Anchor pulledBack = OverlayLogic.pulledBallAnchor(
                true, 1000, 500, 144, 1080, 1920, 60);
        check(pulledBack.x == 876 && pulledBack.y == 500,
                "a right-edge release is pulled back to the 20dp minimum gap");
        OverlayLogic.Anchor leftBack = OverlayLogic.pulledBallAnchor(
                false, 10, 500, 144, 1080, 1920, 60);
        check(leftBack.x == 60 && leftBack.y == 500,
                "a left-edge release is pulled back to the 20dp minimum gap");
        check(OverlayLogic.pulledBallAnchor(true, 500, 500, 144, 1080, 1920, 60).x == 500,
                "a normal right release keeps releaseX");
        check(OverlayLogic.pulledBallAnchor(false, 500, 500, 144, 1080, 1920, 60).x == 500,
                "a normal left release keeps releaseX");
        check(OverlayLogic.pulledBallAnchor(true, 2000, 500, 144, 1080, 1920, 60).x == 876,
                "a right release beyond the screen clamps to the minimum gap");
        check(OverlayLogic.pulledBallAnchor(false, -100, 500, 144, 1080, 1920, 60).x == 60,
                "a left release outside the screen clamps to the minimum gap");
        check(OverlayLogic.pulledBallAnchor(true, 150, -10, 144, 180, 1920, 60).x == 0,
                "a pulled ball in a narrow viewport clamps to x=0");
        check(OverlayLogic.pulledBallAnchor(false, 150, 1900, 144, 180, 1920, 60).x == 36,
                "a pulled ball in a narrow viewport clamps to boundsWidth - ballSize");
        check(OverlayLogic.pulledBallAnchor(true, 500, 1900, 144, 1080, 1920, 60).y == 1776,
                "pulled ball anchor clamps y like ballAnchor");
        check(OverlayLogic.pulledBallAnchor(true, 500, 50, 144, 1080, 100, 60).y == 0,
                "a pulled ball taller than the bounds anchors at y=0");
    }

    private static void clampStaysInsideTheRange() {
        check(OverlayLogic.clamp(5, 10) == 5, "clamp keeps an in-range value");
        check(OverlayLogic.clamp(-5, 10) == 0, "clamp lifts a negative value to 0");
        check(OverlayLogic.clamp(15, 10) == 10, "clamp caps a value above max");
        check(OverlayLogic.clamp(5, -3) == 0, "a negative max behaves as 0");
        check(OverlayLogic.clamp(-5, -3) == 0, "a negative value with a negative max is 0");
        check(OverlayLogic.clamp(0, 0) == 0, "a zero max keeps 0");
    }

    private static void sizeConstantsMatchTheProposal() {
        check(OverlayLogic.EDGE_WIDTH_DP == 14, "edge handle is 14dp wide");
        check(OverlayLogic.EDGE_HEIGHT_DP == 60, "edge handle is 60dp tall");
        check(OverlayLogic.BALL_SIZE_DP == 48, "ball is 48dp square");
        check(OverlayLogic.PANEL_WIDTH_DP == 260, "panel is 260dp wide");
        check(OverlayLogic.DOCK_THRESHOLD_DP == 16, "dock threshold is 16dp");
        check(OverlayLogic.PULL_OUT_THRESHOLD_DP == 44, "pull-out threshold is 44dp");
        check(OverlayLogic.PANEL_MARGIN_DP == 12, "panel margin is 12dp");
        check(OverlayLogic.BALL_EDGE_MARGIN_DP == 20, "restored ball keeps a 20dp edge gap");
        check(OverlayLogic.FORM_BALL.equals("ball"), "form ball token");
        check(OverlayLogic.FORM_EDGE_HANDLE.equals("edge_handle"), "form edge_handle token");
        check(OverlayLogic.FORM_PANEL.equals("panel"), "form panel token");
    }

    /** 正常待命的输入：新鲜、可用、无会话、无工作。 */
    private static OverlayLogic.SubtitleInput standby() {
        OverlayLogic.SubtitleInput in = new OverlayLogic.SubtitleInput();
        in.fresh = true;
        in.backgroundRunning = true;
        in.availabilityState = "ready";
        in.title = "虚拟屏 · 待命";
        return in;
    }

    private static String panelSubtitle(OverlayLogic.SubtitleInput in) {
        return OverlayLogic.panelSubtitle(in);
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}