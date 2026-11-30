export type ScreenMode = 'virtual' | 'primary';
export type ThemeMode = 'system' | 'light' | 'dark';
export type Tone = 'blue' | 'green' | 'amber' | 'red' | 'neutral';
export type StatusKind = 'inactive' | 'stop_pending' | 'stale' | 'recovering' | 'blocked'
  | 'standby' | 'starting' | 'ended' | 'active_idle' | 'working';

type Text = string | null;

export interface Display {
  displayId: number;
  width: number;
  height: number;
  densityDpi: number;
  rotation: number;
  generation: Text;
}

interface MessageCounts {
  revision: number;
  unread: number;
  total: number;
}

interface MessageMetadata {
  id: string;
  seq: number;
  createdAt: Text;
  receivedAt: Text;
  read: boolean;
}

export interface MessageSummary extends MessageMetadata {
  snippet: string;
}

export interface MessagesPayload extends MessageCounts {
  items: MessageSummary[];
}

export type MessageDetail = (MessageMetadata & { missing: false; text: string })
  | { missing: true; id: string };

export interface UiEnvironment {
  themeMode: ThemeMode;
  resolvedDark: boolean;
  fontScale: number;
  reducedMotion: boolean;
  insets: { top: number; right: number; bottom: number; left: number };
}

export interface Snapshot {
  bridgeVersion: 1;
  appVersion: Text;
  contractVersion: Text;
  statusKind: StatusKind;
  tone: Tone;
  pulse: boolean;
  primaryText: Text;
  overlayProgress: Text;
  connection: {
    connected: boolean;
    fresh: boolean;
    title: Text;
    detail: Text;
    ageSec: number;
    serviceInstanceId: Text;
  };
  mode: {
    selected: ScreenMode;
    selectedLabel: Text;
    ready: boolean;
    display: Display | null;
    primaryDisplay: Display | null;
    displayError: Text;
  };
  control: {
    availability: { state: 'ready' | 'recovering' | 'blocked'; reason: Text; label: Text } | null;
    session: {
      origin: Text;
      agent: Text;
      mode: ScreenMode;
      modeLabel: Text;
      state: 'starting' | 'active' | 'ended';
      stateLabel: Text;
      startedAt: Text;
      expiresAt: Text;
      endedAt: Text;
      reason: Text;
      reasonLabel: Text;
    } | null;
    work: { operationId: Text; kind: Text; kindLabel: Text; appKind: Text; appKindLabel: Text; phase: Text; phaseLabel: Text } | null;
    cleanup: { state: Text; stateLabel: Text; execution: Text; tasks: Text; recents: Text; display: Text } | null;
    lastEndedSessionSummary: Text;
    lastObservedWorkSummary: Text;
  };
  local: {
    backgroundRunning: boolean;
    notificationPermissionGranted: boolean;
    controlNotificationsEnabled: boolean;
    messageNotificationsEnabled: boolean;
    overlayGranted: boolean;
    overlayReady: boolean;
    overlayVisible: boolean;
    overlayIssue: Text;
    previewEnabled: boolean;
    stopReady: boolean;
    stopPending: boolean;
    stopSeq: number;
    stopError: Text;
    cleanupUnconfirmed: boolean;
  };
  messages: MessageCounts;
  theme: { mode: ThemeMode; resolvedDark: boolean };
}

export interface ControlNative {
  pageReady(): void;
  requestSnapshot(): void;
  startBackground(): void;
  requestStop(): void;
  selectMode(mode: ScreenMode): void;
  setPreviewEnabled(enabled: boolean): void;
  openVirtualDisplayPreview(): void;
  setTheme(mode: ThemeMode): void;
  openControlNotificationSettings(): void;
  openMessageNotificationSettings(): void;
  openOverlaySettings(): void;
  requestMessages(): void;
  requestMessageDetail(id: string): void;
  markAllRead(): void;
  copyMessage(id: string): void;
  copyRuntimeSummary(): void;
  setCanGoBack(enabled: boolean): void;
}

export interface ControlUI {
  snapshot(viewModel: Snapshot): void;
  messages(payload: MessagesPayload): void;
  messageDetail(payload: MessageDetail): void;
  navigate(route: string): void;
  config(env: UiEnvironment): void;
  back(): boolean;
  toast(text: string): void;
}

declare global {
  interface Window {
    ControlNative?: ControlNative;
    ControlUI?: ControlUI;
  }
}
