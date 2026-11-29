package com.mobileuse.vnext;

/**
 * 由不可变 {@link ControlState} 派生受控状态枚举与语义色调。
 * 判据只有一份：这里只把派生所需的少量事实装进 {@link UiSnapshotCodec.Input}，再委托给
 * 纯 Java {@link UiSnapshotCodec#statusKind} / {@link UiSnapshotCodec#tone} /
 * {@link UiSnapshotCodec#pulse}，因此原生悬浮窗状态环与 Web 主界面不会出现两套判据导致的色调漂移。
 * 本类不持有状态、不执行 I/O，也不参与会话授权。
 */
final class ControlTone {
    private ControlTone() {
    }

    /** 只装入派生色调所必需的事实；其余字段保持默认，不参与判定。 */
    static UiSnapshotCodec.Input minimalInput(ControlState state) {
        UiSnapshotCodec.Input input = new UiSnapshotCodec.Input();
        input.backgroundRunning = state.backgroundRunning;
        input.stopPending = state.stopPending;
        input.fresh = state.fresh();
        input.availabilityState = state.availability();
        input.selectedMode = state.selectedMode;
        ServiceClient.Session session = state.session();
        if (session != null) {
            input.session = new UiSnapshotCodec.SessionView(session.origin, session.agent, session.mode,
                    ControlState.modeLabel(session.mode), session.state,
                    ControlState.sessionStateLabel(session.state), session.startedAt, session.expiresAt,
                    session.endedAt, session.reason, ControlState.reasonLabel(session.reason));
        }
        ServiceClient.Work work = state.work();
        if (work != null) {
            input.work = new UiSnapshotCodec.WorkView(work.operationId, work.kind,
                    ControlState.workText(work), work.appKind,
                    ControlState.appKindText(work.appKind), work.phase,
                    ControlState.phaseLabel(work.phase));
        }
        return input;
    }

    /** 10 个受控状态枚举之一，取值与 {@link UiSnapshotCodec} 完全相同。 */
    static String statusKind(ControlState state) {
        return UiSnapshotCodec.statusKind(minimalInput(state));
    }

    /** 5 种语义色调之一：blue / green / amber / red / neutral。 */
    static String tone(ControlState state) {
        return UiSnapshotCodec.tone(minimalInput(state));
    }

    /** 是否进入脉冲动画（仅正在执行设备操作、正在准备、停止待同步）。 */
    static boolean pulse(ControlState state) {
        return UiSnapshotCodec.pulse(minimalInput(state));
    }
}
