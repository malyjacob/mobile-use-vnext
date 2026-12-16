package com.mobileuse.vnext;

import android.Manifest;
import android.content.Context;
import android.content.pm.PackageManager;
import android.provider.Settings;

/**
 * Adapts the current service projection and local UI facts to the bridge codec.
 * The bridge omits the credential field name, private config filename, and app-private paths.
 * Other error text stays intact so it can still explain what failed and how to recover.
 */
final class UiSnapshotMapper {
    private UiSnapshotMapper() {}

    static UiSnapshotCodec.Input map(Context context, ControlState state, MessageStore messages) {
        UiSnapshotCodec.Input input = ControlTone.minimalInput(state);
        input.appVersion = GeneratedVersion.RELEASE_VERSION;
        input.contractVersion = GeneratedVersion.CONTRACT_VERSION;
        input.connected = state.connected;
        input.connectionTitle = redactDiagnosticText(state.connectionTitle);
        input.connectionDetail = redactDiagnosticText(state.connectionDetail);
        input.lastSyncElapsedMs = state.lastSyncElapsedMs;
        input.serviceInstanceId = state.serviceInstanceId;
        input.primaryText = state.primaryText();
        input.heroSubline = state.heroSubline();
        input.overlayProgress = state.overlayProgress();
        // 自部署是 App 本机监督事实，不是引擎快照：连接失鲜时仍按本地实际状态展示，
        // 但后台未运行时一律标记为未发布，避免把旧监督器实例的终态当成当前事实。
        input.selfDeploy = state.backgroundRunning
                ? SelfDeployUi.view(state.selfDeploy) : UiSnapshotCodec.SelfDeployView.unpublished();
        if (input.fresh) {
            input.availabilityReason = redactDiagnosticText(state.availabilityReason());
            input.availabilityLabel = ControlState.availabilityLabel(input.availabilityState);
            if (input.session != null) {
                UiSnapshotCodec.SessionView session = input.session;
                input.session = new UiSnapshotCodec.SessionView(session.origin, session.agent, session.mode,
                        session.modeLabel, session.state, session.stateLabel, session.startedAt, session.expiresAt,
                        session.endedAt, redactDiagnosticText(session.reason), session.reasonLabel);
            }
            ServiceClient.Work work = state.work();
            if (work != null) {
                input.work = new UiSnapshotCodec.WorkView(ControlState.workView(work),
                        ControlState.workText(work), ControlState.appKindText(work.appKind),
                        ControlState.phaseLabel(work.phase));
            }
            ServiceClient.LastWork last = state.lastWork();
            if (last != null) {
                input.lastWork = new UiSnapshotCodec.LastWorkView(ControlState.lastWorkView(last),
                        ControlState.workText(last), ControlState.appKindText(last.appKind),
                        ControlState.phaseLabel(last.phase));
                input.lastWorkFocus = state.lastWorkFocus();
            }
            input.cleanup = mapCleanup(state.cleanup());
            input.lastEndedSessionSummary = state.lastEndedSessionSummary;
            input.lastObservedWorkSummary = state.lastObservedWorkSummary;
        }

        input.selectedModeLabel = ControlState.modeLabel(state.selectedMode);
        input.modeReady = state.modeReady;
        input.display = mapDisplay(state.display);
        input.primaryDisplay = mapDisplay(state.primaryDisplay);
        input.displayError = redactDiagnosticText(state.displayError);
        input.notificationPermissionGranted = context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)
                == PackageManager.PERMISSION_GRANTED;
        input.controlNotificationsEnabled = ControlService.notificationsEnabled(context, ControlService.CHANNEL_ID);
        input.messageNotificationsEnabled = ControlService.notificationsEnabled(context, ControlService.CHANNEL_ID_MESSAGES);
        input.overlayGranted = Settings.canDrawOverlays(context);
        input.overlayReady = state.overlayReady;
        input.overlayVisible = state.overlayVisible;
        input.overlayIssue = redactDiagnosticText(state.overlayIssue);
        input.messageBannerEnabled = MessageBannerPreference.isEnabled(context);
        input.previewEnabled = PreviewPreference.isEnabled(context);
        input.stopReady = state.stopReady;
        input.stopSeq = state.stopSeq;
        input.stopError = redactDiagnosticText(state.stopError);
        input.cleanupUnconfirmed = state.cleanupUnconfirmed;
        input.messageUnread = messages.unreadCount();
        input.messageTotal = messages.totalCount();
        input.messageRevision = messages.revision();
        input.themeMode = ThemePreference.read(context);
        input.resolvedDark = ThemePreference.isDark(context);
        return input;
    }

    private static String redactDiagnosticText(String text) {
        return DiagnosticTextRedactor.redact(text);
    }

    private static UiSnapshotCodec.CleanupView mapCleanup(ServiceClient.Cleanup cleanup) {
        return cleanup == null ? null : new UiSnapshotCodec.CleanupView(cleanup.state,
                ControlState.cleanupLabel(cleanup.state), ControlState.cleanupLabel(cleanup.execution),
                ControlState.cleanupLabel(cleanup.tasks), ControlState.cleanupLabel(cleanup.recents),
                ControlState.cleanupLabel(cleanup.display));
    }

    private static UiSnapshotCodec.DisplayView mapDisplay(VirtualDisplayHost.Descriptor display) {
        return display == null ? null : new UiSnapshotCodec.DisplayView(display.displayId,
                display.width, display.height, display.densityDpi, display.rotation, display.generation);
    }
}
