import type { MessageDetail, MessagesPayload, ScreenMode, SelfDeploy, Snapshot, ThemeMode } from './types';

const display = { displayId: 12, width: 1080, height: 2400, densityDpi: 420, rotation: 0, generation: '8f0b2e2e-1a2b-4c3d-8e9f' };
const DEV_ACCESS_TOKEN = '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef';
const idleRole: SelfDeploy['service'] = {
  state: 'running', stateLabel: '运行中', retries: 0, fault: null, faultLabel: null, retryable: false,
};
const selfDeploy: SelfDeploy = {
  published: true,
  backgroundWanted: true,
  configReady: true,
  rotating: false,
  faultCode: null,
  faultLabel: null,
  mcpUrl: 'http://127.0.0.1:18882/mcp',
  httpUrl: 'http://127.0.0.1:18880',
  shizuku: { state: 'ready', stateLabel: 'Shizuku 已授权', mode: 'shell', modeLabel: 'Shell (UID 2000)',
    userService: true, bridge: 'connected', bridgeLabel: '桥接已连接' },
  service: idleRole,
  mcp: idleRole,
};
const base: Snapshot = {
  bridgeVersion: 1,
  appVersion: '0.44.0',
  contractVersion: '37',
  statusKind: 'standby',
  tone: 'neutral',
  pulse: false,
  primaryText: '虚拟屏 · 待命',
  // 原生 overlayProgress() 在无会话时直接返回 primaryText()。
  overlayProgress: '虚拟屏 · 待命',
  connection: { connected: true, fresh: true, title: '已连接 · 共同契约 37', detail: '控制同步已确认（ready）', ageSec: 1, serviceInstanceId: 'd0e1f2a3-b4c5-4d6e-8f90-1a2b3c4d5e6f' },
  mode: { selected: 'virtual', selectedLabel: '虚拟屏', ready: true, display, primaryDisplay: { ...display, displayId: 0 }, displayError: null },
  control: { availability: { state: 'ready', reason: null, label: '就绪' }, session: null, work: null, cleanup: null,
    lastEndedSessionSummary: '虚拟屏 · 已结束 · local-agent · Agent 正常释放', lastObservedWorkSummary: '正在观察 · 阶段 提交观察' },
  local: { backgroundRunning: true, notificationPermissionGranted: true, controlNotificationsEnabled: true,
    messageNotificationsEnabled: true, overlayGranted: true, overlayReady: true, overlayVisible: false,
    overlayIssue: null, previewEnabled: true, stopReady: true, stopPending: false, stopSeq: 4, stopError: null, cleanupUnconfirmed: false },
  messages: { unread: 2, total: 3, revision: 5 },
  theme: { mode: 'system', resolvedDark: false },
  selfDeploy,
};

const active: NonNullable<Snapshot['control']['session']> = {
  origin: 'P14_3', agent: 'local-agent', mode: 'virtual', modeLabel: '虚拟屏', state: 'active', stateLabel: '会话有效',
  startedAt: '21:26:10 UTC', expiresAt: '21:34:10 UTC', endedAt: null, reason: null, reasonLabel: null,
};
const acting: NonNullable<Snapshot['control']['work']> = {
  operationId: 'P14_4', kind: 'act', kindLabel: '正在操作', appKind: null, appKindLabel: null,
  phase: 'act.capture', phaseLabel: '采集中',
};
const staleControl = { availability: null, session: null, work: null, cleanup: null,
  lastEndedSessionSummary: null, lastObservedWorkSummary: null };
const offline = { ...base.connection, connected: false, fresh: false, ageSec: -1,
  title: '连接中断', detail: '等待本机服务响应', serviceInstanceId: null };

export const presets: Record<string, Snapshot> = {
  standby: base,
  shizukuRoot: { ...base, selfDeploy: { ...selfDeploy,
    shizuku: { ...selfDeploy.shizuku, mode: 'root', modeLabel: 'Root (UID 0)' } } },
  shizukuModeUnknown: { ...base, selfDeploy: { ...selfDeploy,
    shizuku: { ...selfDeploy.shizuku, mode: 'unknown', modeLabel: '未知' } } },
  acting: { ...base, statusKind: 'working', tone: 'blue', pulse: true, primaryText: 'local-agent · 正在操作',
    overlayProgress: '阶段：正在操作（采集中）', control: { ...base.control, session: active, work: acting } },
  appOpen: { ...base, statusKind: 'working', tone: 'blue', pulse: true, primaryText: 'local-agent · app · 打开应用',
    // 原生 workText(app)：`app · ` + appKindText(appKind)。
    overlayProgress: '阶段：app · 打开应用（采集中）',
    control: { ...base.control, session: active, work: { ...acting, kind: 'app', kindLabel: 'app · 打开应用',
      appKind: 'open', appKindLabel: '打开应用', phase: 'app.open.capture' } } },
  activeIdle: { ...base, statusKind: 'active_idle', tone: 'green', primaryText: 'local-agent · 会话有效，当前无设备操作',
    overlayProgress: '阶段：空闲', control: { ...base.control, session: active } },
  primaryShared: { ...base, statusKind: 'working', tone: 'blue', pulse: true, primaryText: 'local-agent · 正在观察',
    // 共享主屏只在 tone 为 neutral/green 时升琥珀；working 仍是蓝色。
    overlayProgress: '阶段：正在观察（读取节点树）',
    mode: { ...base.mode, selected: 'primary', selectedLabel: '主屏共享', display: null },
    control: { ...base.control, session: { ...active, mode: 'primary', modeLabel: '主屏共享' },
      work: { ...acting, kind: 'observe', kindLabel: '正在观察', phase: 'observe.tree', phaseLabel: '读取节点树' } } },
  stopPending: { ...base, statusKind: 'stop_pending', tone: 'red', pulse: true, primaryText: '已阻止本地旧命令 · 停止待同步',
    // 原生 stopPending 时 overlayProgress() 直接返回 primaryText()。
    overlayProgress: '已阻止本地旧命令 · 停止待同步', mode: { ...base.mode, ready: false, display: null },
    local: { ...base.local, stopPending: true, stopSeq: 6, cleanupUnconfirmed: true, stopError: '连接超时，将按停止序号 6 自动重试。' },
    control: { ...base.control, cleanup: { state: 'pending', stateLabel: '进行中', execution: '待确认', tasks: '已完成', recents: '已完成', display: '已完成' } } },
  disconnected: { ...base, statusKind: 'stale', tone: 'red', primaryText: '连接中断 · 服务状态未知',
    // 原生失鲜时 overlayProgress() 直接返回 primaryText()。
    overlayProgress: '连接中断 · 服务状态未知',
    connection: offline, mode: { ...base.mode, display: null }, control: staleControl },
  permissionAlert: { ...base, statusKind: 'blocked', tone: 'red', primaryText: '控制不可用 · 查看原因',
    overlayProgress: '控制不可用 · 查看原因',
    local: { ...base.local, controlNotificationsEnabled: false, messageNotificationsEnabled: false, overlayGranted: false, overlayReady: false, stopReady: false },
    control: { ...base.control, availability: { state: 'blocked', reason: 'stop_unavailable', label: '不可用' } } },
  bgStopped: { ...base, statusKind: 'inactive', primaryText: '连接中断 · 服务状态未知',
    // 后台未运行即 connected=false → 失鲜，原生主文案与进度行同为此句。
    overlayProgress: '连接中断 · 服务状态未知',
    connection: { ...offline, title: '未启动' }, mode: { ...base.mode, ready: false, display: null, primaryDisplay: null },
    local: { ...base.local, backgroundRunning: false, overlayReady: false, stopReady: false, stopSeq: 0 }, control: staleControl,
    selfDeploy: { ...selfDeploy, published: false, backgroundWanted: false, configReady: false,
      shizuku: { state: 'unknown', stateLabel: 'Shizuku 状态未知', mode: 'unknown', modeLabel: '未知',
        userService: false, bridge: 'unknown', bridgeLabel: '桥接状态未知' },
      service: { ...idleRole, state: 'unknown', stateLabel: '状态未知' },
      mcp: { ...idleRole, state: 'unknown', stateLabel: '状态未知' } } },
  selfDeployFailed: { ...base, statusKind: 'blocked', tone: 'red', primaryText: '控制不可用 · 查看原因',
    selfDeploy: { ...selfDeploy, faultCode: 'service_exit_6', faultLabel: '服务端口监听失败',
      service: { state: 'failed', stateLabel: '故障', retries: 2, fault: 'service_exit_6', faultLabel: '服务端口监听失败', retryable: false },
      mcp: { ...idleRole, state: 'stopped', stateLabel: '已停止' } } },
  shizukuDenied: { ...base, statusKind: 'standby', tone: 'amber',
    selfDeploy: { ...selfDeploy, configReady: false,
      shizuku: { state: 'denied', stateLabel: 'Shizuku 授权被拒绝', mode: 'unknown', modeLabel: '未知',
        userService: false, bridge: 'lost', bridgeLabel: '桥接已断开' },
      service: { ...idleRole, state: 'starting', stateLabel: '启动中' },
      mcp: { ...idleRole, state: 'stopped', stateLabel: '已停止' } } },
  recovering: { ...base, statusKind: 'recovering', tone: 'amber', primaryText: '正在核验当前控制能力',
    overlayProgress: '正在核验当前控制能力',
    control: { ...base.control, availability: { state: 'recovering', reason: null, label: '核验中' } } },
  starting: { ...base, statusKind: 'starting', tone: 'blue', pulse: true, primaryText: 'local-agent · 正在准备', overlayProgress: '阶段：正在准备',
    control: { ...base.control, session: { ...active, state: 'starting', stateLabel: '正在准备' } } },
  ended: { ...base, statusKind: 'ended', primaryText: '上次会话已结束', overlayProgress: null,
    control: { ...base.control, session: { ...active, state: 'ended', stateLabel: '已结束', endedAt: '21:31:00 UTC' } } },
  displayError: { ...base, statusKind: 'blocked', tone: 'red', primaryText: '控制不可用 · 查看原因',
    overlayProgress: '控制不可用 · 查看原因',
    mode: { ...base.mode, ready: false, display: null, displayError: '虚拟屏暂时不可用' } },
};

type DevMessage = Extract<MessageDetail, { missing: false }> & { snippet: string };
const initialMessages: DevMessage[] = [
  { missing: false, id: 'M18', seq: 18, createdAt: '2026-11-29 21:29:14', receivedAt: '2026-11-29 21:29:15', read: false,
    snippet: '已完成订单筛选，当前页面存在 2 笔待确认账单。', text: '已完成订单筛选，当前页面存在 2 笔待确认账单。\n\n请确认金额后告知下一步指令。' },
  { missing: false, id: 'M17', seq: 17, createdAt: '2026-11-29 21:14:02', receivedAt: '2026-11-29 21:14:03', read: false,
    snippet: '目标应用已在虚拟屏 12 中进入首页。', text: '应用列表检查完毕：目标应用已在虚拟屏 12 中进入首页。' },
  { missing: false, id: 'M16', seq: 16, createdAt: '2026-11-29 20:41:50', receivedAt: '2026-11-29 20:41:51', read: true,
    snippet: '上一次会话已正常结束。', text: '上一次会话已正常结束，虚拟屏与受管任务已完成清理确认。' },
];

export function installMock() {
  let state = structuredClone(base);
  let theme: ThemeMode = 'system';
  let revision = base.messages.revision;
  const messages = structuredClone(initialMessages);
  const color = matchMedia('(prefers-color-scheme: dark)');
  const motion = matchMedia('(prefers-reduced-motion: reduce)');
  const counts = () => ({ revision, unread: messages.filter(message => !message.read).length, total: messages.length });
  const toast = (text: string) => window.ControlUI?.toast(text);
  const pushSnapshot = () => window.ControlUI?.snapshot({ ...state, messages: counts() });
  function pushMessages() {
    const payload: MessagesPayload = {
      ...counts(), items: messages.map(({ id, seq, createdAt, receivedAt, read, snippet }) => ({ id, seq, createdAt, receivedAt, read, snippet })),
    };
    window.ControlUI?.messages(payload);
  }
  function sendTheme() {
    window.ControlUI?.config({ themeMode: theme, resolvedDark: theme === 'system' ? color.matches : theme === 'dark',
      fontScale: 1, reducedMotion: motion.matches, insets: { top: 0, bottom: 0, left: 0, right: 0 } });
  }
  color.addEventListener('change', sendTheme);
  motion.addEventListener('change', sendTheme);

  function usePreset(preset: Snapshot) {
    state = structuredClone(preset);
    pushSnapshot();
  }
  function setMode(mode: ScreenMode) {
    usePreset(mode === 'primary' ? presets.primaryShared : presets.standby);
  }
  function confirmPrimaryMode() {
    const dialog = document.createElement('dialog');
    dialog.style.cssText = 'position:fixed;inset:0;margin:auto;width:min(320px,90vw);border-radius:24px;padding:20px;background:var(--app-surface);color:var(--app-text)';
    const title = document.createElement('strong');
    title.textContent = '共享本机主屏给 Agent？';
    const description = document.createElement('p');
    description.textContent = 'Agent 将能够观察并操作正在使用的本机主屏。';
    const cancel = document.createElement('button');
    cancel.className = 'small-action';
    cancel.textContent = '取消';
    cancel.onclick = () => dialog.close();
    const confirm = document.createElement('button');
    confirm.className = 'small-action';
    confirm.textContent = '使用主屏（共享）';
    confirm.onclick = () => { dialog.close(); setMode('primary'); };
    dialog.append(title, description, cancel, confirm);
    dialog.addEventListener('close', () => dialog.remove(), { once: true });
    document.body.append(dialog);
    dialog.showModal();
  }

  window.ControlNative = {
    pageReady: () => { sendTheme(); pushSnapshot(); },
    requestSnapshot: pushSnapshot,
    selectMode: mode => {
      if (!state.local.backgroundRunning) return toast('请先启动后台服务');
      if (mode === state.mode.selected) return;
      if (mode === 'primary') confirmPrimaryMode();
      else setMode(mode);
    },
    setPreviewEnabled: enabled => {
      state.local.previewEnabled = enabled;
      pushSnapshot();
    },
    openVirtualDisplayPreview: () => toast('已打开预览'),
    startBackground: () => usePreset(presets.standby),
    requestStop: () => usePreset(presets.stopPending),
    shutdownBackground: () => { usePreset(presets.bgStopped); toast('后台已关闭'); },
    retrySelfDeploy: () => { usePreset(presets.standby); toast('已重新启动自部署服务'); },
    requestShizukuPermission: () => {
      state.selfDeploy = { ...state.selfDeploy, configReady: true, shizuku: { ...selfDeploy.shizuku } };
      pushSnapshot();
      toast('Shizuku 已授权');
    },
    requestAccessToken: () => {
      if (!state.local.backgroundRunning || !state.selfDeploy.configReady) return toast('接入密钥尚未就绪');
      window.ControlUI?.accessToken(DEV_ACCESS_TOKEN);
    },
    copyAccessToken: () => toast('已复制接入密钥'),
    cancelAccessTokenRequest: () => {},
    rotateAccessToken: () => {
      if (state.selfDeploy.rotating) return;
      state.selfDeploy = { ...state.selfDeploy, rotating: true };
      pushSnapshot();
      window.setTimeout(() => {
        state.selfDeploy = { ...state.selfDeploy, rotating: false };
        pushSnapshot();
        toast('已生成新接入密钥');
      }, 800);
    },
    copyMcpUrl: () => {
      void navigator.clipboard?.writeText(state.selfDeploy.mcpUrl)
        .then(() => toast('已复制 HTTP-MCP 地址'), () => toast('无法访问剪贴板'));
    },
    copyHttpUrl: () => {
      void navigator.clipboard?.writeText(state.selfDeploy.httpUrl)
        .then(() => toast('已复制裸 HTTP 地址'), () => toast('无法访问剪贴板'));
    },
    setTheme: mode => { theme = mode; sendTheme(); },
    openControlNotificationSettings: () => {
      state.local.controlNotificationsEnabled = true;
      pushSnapshot();
    },
    openMessageNotificationSettings: () => {
      state.local.messageNotificationsEnabled = true;
      pushSnapshot();
    },
    openOverlaySettings: () => {
      state.local.overlayGranted = true;
      state.local.overlayReady = true;
      pushSnapshot();
    },
    requestMessages: pushMessages,
    requestMessageDetail: id => {
      const message = messages.find(item => item.id === id);
      if (!message) return window.ControlUI?.messageDetail({ missing: true, id });
      if (!message.read) {
        message.read = true;
        revision++;
        pushSnapshot();
      }
      const { seq, createdAt, receivedAt, read, text } = message;
      window.ControlUI?.messageDetail({ missing: false, id, seq, createdAt, receivedAt, read, text });
    },
    markAllRead: () => {
      messages.forEach(message => { message.read = true; });
      revision++;
      pushSnapshot();
      pushMessages();
    },
    copyMessage: id => {
      const message = messages.find(item => item.id === id);
      if (!message) return toast('消息已不存在');
      void navigator.clipboard?.writeText(message.text).then(() => toast('已复制消息全文'), () => toast('无法访问剪贴板'));
    },
    copyRuntimeSummary: () => {
      const summary = `${state.primaryText}\n${state.mode.selectedLabel}\n停止序号 ${state.local.stopSeq}`;
      void navigator.clipboard?.writeText(summary).then(() => toast('已复制运行摘要'), () => toast('无法访问剪贴板'));
    },
    setCanGoBack: () => {},
  };

  const panel = document.createElement('aside');
  panel.style.cssText = 'position:fixed;z-index:2;bottom:5rem;right:.65rem;text-align:right;max-width:min(340px,90vw)';
  const options = document.createElement('div');
  options.hidden = true;
  options.style.cssText = 'padding:6px;background:var(--app-surface);border:1px solid var(--app-border);border-radius:14px;box-shadow:var(--sheet-shadow)';
  for (const [key, preset] of Object.entries(presets)) {
    const choice = document.createElement('button');
    choice.textContent = key;
    choice.className = 'small-action';
    choice.onclick = () => { usePreset(preset); options.hidden = true; toggle.setAttribute('aria-expanded', 'false'); };
    options.append(choice);
  }
  const toggle = document.createElement('button');
  toggle.className = 'small-action';
  toggle.textContent = '开发预设调试';
  toggle.setAttribute('aria-expanded', 'false');
  toggle.onclick = () => { options.hidden = !options.hidden; toggle.setAttribute('aria-expanded', String(!options.hidden)); };
  panel.append(options, toggle);
  document.body.append(panel);
}
