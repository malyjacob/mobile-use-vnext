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
  title: string;
  snippet: string;
}

export interface MessagesPayload extends MessageCounts {
  items: MessageSummary[];
}

export type MessageDetail = (MessageMetadata & { missing: false; title: string; message: string })
  | { missing: true; id: string };

export interface UiEnvironment {
  themeMode: ThemeMode;
  resolvedDark: boolean;
  fontScale: number;
  reducedMotion: boolean;
  insets: { top: number; right: number; bottom: number; left: number };
}

export type UpdatePage = 'home' | 'about' | 'blocked';
export type UpdateAction = 'check' | 'show' | 'autoOn' | 'autoOff' | 'download' | 'cancel'
  | 'delete' | 'install' | 'later' | 'skip' | 'cancelInstall' | 'recheck'
  | 'history' | 'github' | 'docs' | 'issues' | 'license' | 'release';

/** 本机更新状态。仅回传原生下发的操作代次，页面不能指定下载地址或安装包。 */
export interface UpdateView {
  revision: number;
  id: string;
  versionCode: number;
  system: string;
  auto: boolean;
  badge: boolean;
  stage: 'idle' | 'checking' | 'current' | 'available' | 'downloading' | 'ready' | 'installing' | 'pending' | 'error';
  prompt: boolean;
  needsPermission?: boolean;
  version?: string;
  contract?: number;
  date?: string;
  bytes?: number;
  received?: number;
  summary?: string;
  note?: string;
}

export type ShizukuState = 'unavailable' | 'permission_required' | 'connecting' | 'ready' | 'denied' | 'stopped' | 'unknown';
export type BridgeState = 'idle' | 'connected' | 'lost' | 'unknown';
export type RoleState = 'stopped' | 'starting' | 'running' | 'backoff' | 'failed' | 'unknown';

export interface SelfDeployRole {
  state: RoleState;
  stateLabel: Text;
  retries: number;
  fault: Text;
  faultLabel: Text;
  retryable: boolean;
}

/** 自部署监督器投影；不含令牌、路径或异常原文。 */
export interface SelfDeploy {
  published: boolean;
  backgroundWanted: boolean;
  configReady: boolean;
  rotating: boolean;
  faultCode: Text;
  faultLabel: Text;
  mcpUrl: string;
  httpUrl: string;
  shizuku: {
    state: ShizukuState;
    stateLabel: Text;
    mode: 'root' | 'shell' | 'unknown';
    modeLabel: Text;
    userService: boolean;
    bridge: BridgeState;
    bridgeLabel: Text;
  };
  service: SelfDeployRole;
  mcp: SelfDeployRole;
}

export interface Snapshot {
  bridgeVersion: 1;
  appVersion: Text;
  contractVersion: Text;
  statusKind: StatusKind;
  tone: Tone;
  pulse: boolean;
  primaryText: Text;
  heroSubline: Text;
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
    work: {
      operationId: Text;
      kind: Text;
      kindLabel: Text;
      appKind: Text;
      appKindLabel: Text;
      phase: Text;
      phaseLabel: Text;
      action?: Text;
      target?: Text;
      targetRole?: Text;
      targetRoleLabel?: Text;
      direction?: Text;
      amount?: Text;
      key?: Text;
      textLen?: number | null;
      autoSubmit?: boolean | null;
      submitTarget?: Text;
      commandLen?: number | null;
      timeoutSec?: number | null;
      count?: number | null;
      withImage?: boolean | null;
      /** 只读四段进度轨阶段；未知/缺失一律视为 unknown（四段全灭）。 */
      phaseStage?: 'admitted' | 'dispatch' | 'execute' | 'commit' | 'unknown' | null;
    } | null;
    lastWork: (NonNullable<Snapshot['control']['work']> & {
      status: Text;
      statusLabel: Text;
      detail: Text;
      detailLabel: Text;
      summary: Text;
      finishedAt: Text;
    }) | null;
    lastWorkFocus: Text;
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
    messageBannerEnabled: boolean;
    previewEnabled: boolean;
    stopReady: boolean;
    stopPending: boolean;
    stopSeq: number;
    stopError: Text;
    cleanupUnconfirmed: boolean;
  };
  messages: MessageCounts;
  theme: { mode: ThemeMode; resolvedDark: boolean };
  selfDeploy: SelfDeploy;
}

export interface ControlNative {
  pageReady(): void;
  updatePage(page: UpdatePage): void;
  updateAction(action: UpdateAction, id: string): void;
  requestSnapshot(): void;
  startBackground(): void;
  requestStop(): void;
  shutdownBackground(): void;
  retrySelfDeploy(): void;
  requestShizukuPermission(): void;
  requestAccessToken(): void;
  copyAccessToken(): void;
  /** 取消尚未完成的单次查看请求；迟到的原生明文不得再进入页面。 */
  cancelAccessTokenRequest(): void;
  rotateAccessToken(): void;
  copyMcpUrl(): void;
  copyHttpUrl(): void;
  selectMode(mode: ScreenMode): void;
  setMessageBannerEnabled(enabled: boolean): void;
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
  exportLogs(): void;
  setCanGoBack(enabled: boolean): void;
}

export interface ControlUI {
  snapshot(viewModel: Snapshot): void;
  update(viewModel: UpdateView): void;
  messages(payload: MessagesPayload): void;
  messageDetail(payload: MessageDetail): void;
  navigate(route: string): void;
  config(env: UiEnvironment): void;
  back(): boolean;
  toast(text: string): void;
  /** 单次按需下发的明文接入密钥；页面收到后只保存在内存，隐藏/切走即清空。 */
  accessToken(token: string): void;
}

declare global {
  interface Window {
    ControlNative?: ControlNative;
    ControlUI?: ControlUI;
  }
}
