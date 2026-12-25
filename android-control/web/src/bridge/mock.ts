import type { MessageDetail, MessagesPayload, ScreenMode, SelfDeploy, Snapshot, ThemeMode, UpdatePage, UpdateView } from './types';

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
  appVersion: '0.64.0',
  contractVersion: '48',
  statusKind: 'standby',
  tone: 'neutral',
  pulse: false,
  primaryText: '虚拟屏 · 待命',
  heroSubline: null,
  overlayProgress: '虚拟屏 · 待命',
  connection: { connected: true, fresh: true, title: '已连接 · 共同契约 48', detail: '控制同步已确认（ready）', ageSec: 1, serviceInstanceId: 'd0e1f2a3-b4c5-4d6e-8f90-1a2b3c4d5e6f' },
  mode: { selected: 'virtual', selectedLabel: '虚拟屏', ready: true, display, primaryDisplay: { ...display, displayId: 0 }, displayError: null },
  control: { availability: { state: 'ready', reason: null, label: '就绪' }, session: null, work: null,
    lastWork: null, lastWorkFocus: null, cleanup: null,
    lastEndedSessionSummary: '虚拟屏 · 已结束 · local-agent · Agent 正常释放', lastObservedWorkSummary: '正在观察 · 阶段 提交观察' },
  local: { backgroundRunning: true, notificationPermissionGranted: true, controlNotificationsEnabled: true,
    messageNotificationsEnabled: true, overlayGranted: true, overlayReady: true, overlayVisible: false,
    overlayIssue: null, messageBannerEnabled: true, previewEnabled: true, stopReady: true, stopPending: false, stopSeq: 4, stopError: null, cleanupUnconfirmed: false },
  messages: { unread: 2, total: 3, revision: 5 },
  theme: { mode: 'system', resolvedDark: false },
  selfDeploy,
};

const active: NonNullable<Snapshot['control']['session']> = {
  origin: 'P14_3', agent: 'local-agent', mode: 'virtual', modeLabel: '虚拟屏', state: 'active', stateLabel: '会话有效',
  startedAt: '21:26:10 UTC', expiresAt: '2026-12-04T21:34:10Z', endedAt: null, reason: null, reasonLabel: null,
};
const acting: NonNullable<Snapshot['control']['work']> = {
  operationId: 'P14_5', kind: 'act', kindLabel: '正在操作', appKind: null, appKindLabel: null,
  phase: 'act.revalidate', phaseLabel: '正在确认目标', phaseStage: 'dispatch',
  action: 'tap', target: '发送', targetRole: 'button', targetRoleLabel: '按钮',
};
const lastWork: NonNullable<Snapshot['control']['lastWork']> = {
  operationId: 'P14_4', kind: 'act', kindLabel: '正在操作', appKind: null, appKindLabel: null,
  phase: 'finished', phaseLabel: '已结束', target: '首页',
  action: 'tap', targetRole: 'button', targetRoleLabel: '按钮',
  status: 'succeeded', statusLabel: '已完成', detail: null, detailLabel: null,
  summary: '点击「首页」 · 已完成', finishedAt: '21:29:14 UTC',
};
const staleControl: Snapshot['control'] = { availability: null, session: null, work: null, lastWork: null,
  lastWorkFocus: null, cleanup: null, lastEndedSessionSummary: null, lastObservedWorkSummary: null };
const offline = { ...base.connection, connected: false, fresh: false, ageSec: -1,
  title: '连接中断', detail: '等待本机服务响应', serviceInstanceId: null };
const stopError = '连接超时，将按停止序号 6 自动重试。';
const endedReason = 'Agent 正常释放';

export const presets: Record<string, Snapshot> = {
  standby: base,
  shizukuRoot: { ...base, selfDeploy: { ...selfDeploy,
    shizuku: { ...selfDeploy.shizuku, mode: 'root', modeLabel: 'Root (UID 0)' } } },
  shizukuModeUnknown: { ...base, selfDeploy: { ...selfDeploy,
    shizuku: { ...selfDeploy.shizuku, mode: 'unknown', modeLabel: '未知' } } },
  acting: { ...base, statusKind: 'working', tone: 'blue', pulse: true, primaryText: '正在点击「发送」',
    heroSubline: '正在确认目标', overlayProgress: '阶段：正在操作（正在确认目标）',
    control: { ...base.control, session: active, work: acting } },
  appOpen: { ...base, statusKind: 'working', tone: 'blue', pulse: true, primaryText: '正在打开 微信',
    overlayProgress: '阶段：app · 打开应用（采集中）',
    control: { ...base.control, session: active, lastWork, lastWorkFocus: `上一步：${lastWork.summary}`,
      work: { operationId: 'P14_5', kind: 'app', kindLabel: 'app · 打开应用', appKind: 'open', appKindLabel: '打开应用',
        phase: 'app.open.capture', phaseLabel: '采集中', phaseStage: 'execute', target: '微信' } } },
  activeIdle: { ...base, statusKind: 'active_idle', tone: 'green', primaryText: 'Agent 运行中 · 等待下一步',
    overlayProgress: '阶段：空闲', control: { ...base.control, session: active, lastWork, lastWorkFocus: `刚刚：${lastWork.summary}` } },
  primaryShared: { ...base, statusKind: 'working', tone: 'blue', pulse: true, primaryText: '正在观察当前界面',
    overlayProgress: '阶段：正在观察（读取节点树）',
    mode: { ...base.mode, selected: 'primary', selectedLabel: '主屏共享', display: null },
    control: { ...base.control, session: { ...active, mode: 'primary', modeLabel: '主屏共享' },
      work: { operationId: 'P14_5', kind: 'observe', kindLabel: '正在观察', appKind: null, appKindLabel: null,
        phase: 'observe.tree', phaseLabel: '读取节点树', phaseStage: 'execute', action: 'capture' } } },
  stopPending: { ...base, statusKind: 'stop_pending', tone: 'red', pulse: true, primaryText: '正在停止 Agent 操作',
    heroSubline: `序号 6 · ${stopError}`, overlayProgress: '正在停止 Agent 操作',
    mode: { ...base.mode, ready: false, display: null },
    local: { ...base.local, stopPending: true, stopSeq: 6, cleanupUnconfirmed: true, stopError },
    control: { ...base.control, cleanup: { state: 'pending', stateLabel: '进行中', execution: '待确认', tasks: '已完成', recents: '已完成', display: '已完成' } } },
  disconnected: { ...base, statusKind: 'stale', tone: 'red', primaryText: '服务连接中断',
    heroSubline: '正在等待本机服务恢复同步，状态暂不可确认', overlayProgress: '服务连接中断',
    connection: offline, mode: { ...base.mode, display: null }, control: staleControl },
  permissionAlert: { ...base, statusKind: 'blocked', tone: 'red', primaryText: '暂时无法控制设备',
    heroSubline: '原因：停止入口不可用', overlayProgress: '暂时无法控制设备',
    local: { ...base.local, controlNotificationsEnabled: false, messageNotificationsEnabled: false, overlayGranted: false, overlayReady: false, stopReady: false },
    control: { ...base.control, availability: { state: 'blocked', reason: 'stop_unavailable', label: '不可用' } } },
  bgStopped: { ...base, statusKind: 'inactive', primaryText: '后台服务未启动',
    heroSubline: '点击底部「启动后台服务」后即可连接使用', overlayProgress: '后台服务未启动',
    connection: { ...offline, title: '未启动' }, mode: { ...base.mode, ready: false, display: null, primaryDisplay: null },
    local: { ...base.local, backgroundRunning: false, overlayReady: false, stopReady: false, stopSeq: 0 }, control: staleControl,
    selfDeploy: { ...selfDeploy, published: false, backgroundWanted: false, configReady: false,
      shizuku: { state: 'unknown', stateLabel: 'Shizuku 状态未知', mode: 'unknown', modeLabel: '未知',
        userService: false, bridge: 'unknown', bridgeLabel: '桥接状态未知' },
      service: { ...idleRole, state: 'unknown', stateLabel: '状态未知' },
      mcp: { ...idleRole, state: 'unknown', stateLabel: '状态未知' } } },
  selfDeployFailed: { ...base, statusKind: 'blocked', tone: 'red', primaryText: '暂时无法控制设备',
    heroSubline: '原因：服务端口监听失败', overlayProgress: '暂时无法控制设备',
    selfDeploy: { ...selfDeploy, faultCode: 'service_exit_6', faultLabel: '服务端口监听失败',
      service: { state: 'failed', stateLabel: '故障', retries: 2, fault: 'service_exit_6', faultLabel: '服务端口监听失败', retryable: false },
      mcp: { ...idleRole, state: 'stopped', stateLabel: '已停止' } } },
  shizukuDenied: { ...base, statusKind: 'standby', tone: 'amber',
    selfDeploy: { ...selfDeploy, configReady: false,
      shizuku: { state: 'denied', stateLabel: 'Shizuku 授权被拒绝', mode: 'unknown', modeLabel: '未知',
        userService: false, bridge: 'lost', bridgeLabel: '桥接已断开' },
      service: { ...idleRole, state: 'starting', stateLabel: '启动中' },
      mcp: { ...idleRole, state: 'stopped', stateLabel: '已停止' } } },
  recovering: { ...base, statusKind: 'recovering', tone: 'amber', primaryText: '正在恢复服务状态',
    heroSubline: '正在核验当前屏幕与控制能力', overlayProgress: '正在恢复服务状态',
    control: { ...base.control, availability: { state: 'recovering', reason: null, label: '核验中' } } },
  starting: { ...base, statusKind: 'starting', tone: 'blue', pulse: true, primaryText: '正在准备虚拟屏',
    heroSubline: '正在创建独立虚拟屏并读取初始界面', overlayProgress: '阶段：正在准备',
    control: { ...base.control, session: { ...active, state: 'starting', stateLabel: '正在准备' } } },
  ended: { ...base, statusKind: 'ended', primaryText: 'Agent 会话已结束', heroSubline: endedReason, overlayProgress: null,
    control: { ...base.control, lastWork, lastWorkFocus: `最后操作：${lastWork.summary}`,
      session: { ...active, state: 'ended', stateLabel: '已结束', endedAt: '21:31:00 UTC', reason: 'client_released', reasonLabel: endedReason } } },
  displayError: { ...base, statusKind: 'blocked', tone: 'red', primaryText: '暂时无法控制设备',
    heroSubline: '请查看上方提示', overlayProgress: '暂时无法控制设备',
    mode: { ...base.mode, ready: false, display: null, displayError: '虚拟屏暂时不可用' } },
};

type DevMessage = Extract<MessageDetail, { missing: false }> & { snippet: string };
const initialMessages: DevMessage[] = [
  { missing: false, id: 'M18', seq: 18, createdAt: '2026-11-29 21:29:14', receivedAt: '2026-11-29 21:29:15', read: false,
    title: '账单待确认',
    snippet: '已完成订单筛选，当前页面存在 2 笔待确认账单。', message: '已完成订单筛选，当前页面存在 2 笔待确认账单。\n\n请确认金额后告知下一步指令。' },
  { missing: false, id: 'M17', seq: 17, createdAt: '2026-11-29 21:14:02', receivedAt: '2026-11-29 21:14:03', read: false,
    title: '已进入目标应用首页',
    snippet: '目标应用已在虚拟屏 12 中进入首页。', message: '应用列表检查完毕：目标应用已在虚拟屏 12 中进入首页。' },
  { missing: false, id: 'M16', seq: 16, createdAt: '2026-11-29 20:41:50', receivedAt: '2026-11-29 20:41:51', read: true,
    title: '',
    snippet: '上一次会话已正常结束。', message: '上一次会话已正常结束，虚拟屏与受管任务已完成清理确认。' },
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
  let updatePage: UpdatePage = 'blocked';
  let update: UpdateView = {
    revision: 1, id: 'demo1', versionCode: 67, system: 'OnePlus PKR110 / Android 16 / SDK 36',
    auto: true, badge: true, stage: 'available', prompt: false, version: '0.65.0',
    contract: 49, date: '2026-12-04', bytes: 24857992,
    summary: '虚拟屏准备就绪后，预览会显示待命画面。打开应用即切换到实况，离开最后一个应用后自动恢复待命。',
  };
  let remind = false;
  let timer: number | undefined;
  function pushUpdate(change: Partial<UpdateView>) {
    const revision = update.revision + 1;
    update = { ...update, ...change, revision, id: change.stage ? 'demo' + revision : update.id };
    window.ControlUI?.update(update);
  }
  function canPrompt() {
    return updatePage !== 'blocked' && (state.statusKind === 'standby' || state.statusKind === 'ended');
  }
  function reviewPrompt() {
    window.clearTimeout(timer);
    if (update.prompt && !canPrompt()) pushUpdate({ prompt: false });
    if (remind && canPrompt()) timer = window.setTimeout(() => pushUpdate({ prompt: true }), 2000);
  }
  function downloadStep(id: string) {
    if (update.stage !== 'downloading' || update.id !== id) return;
    const received = Math.min(update.bytes!, (update.received ?? 0) + 2_000_000);
    if (received === update.bytes) {
      pushUpdate({ stage: 'ready', received });
      remind = true;
      reviewPrompt();
    } else {
      pushUpdate({ received });
      window.setTimeout(downloadStep, 300, id);
    }
  }
  function pushMessages() {
    const payload: MessagesPayload = {
      ...counts(), items: messages.map(({ id, seq, title, createdAt, receivedAt, read, snippet }) => ({ id, seq, title, createdAt, receivedAt, read, snippet })),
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
    reviewPrompt();
  }
  function setMode(mode: ScreenMode) {
    usePreset(mode === 'primary' ? presets.primaryShared : presets.standby);
  }
  function confirmPrimaryMode() {
    const dialog = document.createElement('dialog');
    dialog.style.cssText = 'position:fixed;inset:0;margin:auto;width:min(320px,90vw);border:1px solid var(--border-strong);border-radius:12px;padding:20px;background:var(--surface);color:var(--text)';
    const title = document.createElement('strong');
    title.textContent = '共享本机主屏给 Agent？';
    const description = document.createElement('p');
    description.textContent = 'Agent 将能够观察并操作正在使用的本机主屏。';
    const cancel = document.createElement('button');
    cancel.className = 'btn';
    cancel.textContent = '取消';
    cancel.onclick = () => dialog.close();
    const confirm = document.createElement('button');
    confirm.className = 'btn solid-primary';
    confirm.textContent = '使用主屏（共享）';
    confirm.onclick = () => { dialog.close(); setMode('primary'); };
    dialog.append(title, description, cancel, confirm);
    dialog.addEventListener('close', () => dialog.remove(), { once: true });
    document.body.append(dialog);
    dialog.showModal();
  }

  window.ControlNative = {
    pageReady: () => { sendTheme(); pushSnapshot(); pushUpdate({}); },
    updatePage: page => { updatePage = page; reviewPrompt(); },
    updateAction: (action, id) => {
      if (update.id !== id) return;
      switch (action) {
        case 'autoOn':
        case 'autoOff': return pushUpdate({ auto: action === 'autoOn' });
        case 'show': return pushUpdate({ prompt: canPrompt() });
        case 'check':
          if (update.stage !== 'available') return toast('已检查更新');
          pushUpdate({ stage: 'checking' });
          window.setTimeout(() => pushUpdate({ stage: 'available', prompt: canPrompt() }), 700);
          return;
        case 'download':
          pushUpdate({ stage: 'downloading', prompt: false, received: 0, badge: true });
          toast('已开始后台下载，可以离开此页');
          window.setTimeout(downloadStep, 300, update.id);
          return;
        case 'cancel':
        case 'delete':
          remind = false;
          window.clearTimeout(timer);
          return pushUpdate({ stage: 'available', prompt: false, received: 0 });
        case 'skip': return pushUpdate({ prompt: false, badge: false });
        case 'install':
        case 'later':
          window.clearTimeout(timer);
          remind = false;
          pushUpdate({ prompt: false });
          if (action === 'install') toast('已请求系统安装');
          return;
        default:
          pushUpdate({ prompt: false });
          toast('在系统浏览器中打开');
      }
    },
    requestSnapshot: pushSnapshot,
    selectMode: mode => {
      if (!state.local.backgroundRunning) return toast('请先启动后台服务');
      if (mode === state.mode.selected) return;
      if (mode === 'primary') confirmPrimaryMode();
      else setMode(mode);
    },
    setMessageBannerEnabled: enabled => {
      state.local.messageBannerEnabled = enabled;
      pushSnapshot();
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
      const { seq, createdAt, receivedAt, read, title, message: body } = message;
      window.ControlUI?.messageDetail({ missing: false, id, seq, createdAt, receivedAt, read, title, message: body });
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
      const hasTitle = message.title.trim() !== '';
      const content = hasTitle ? `${message.title}\n\n${message.message}` : message.message;
      const toastText = hasTitle ? '已复制标题与正文' : '已复制消息全文';
      void navigator.clipboard?.writeText(content).then(() => toast(toastText), () => toast('无法访问剪贴板'));
    },
    copyRuntimeSummary: () => {
      const summary = `${state.statusKind}\n${state.mode.selectedLabel}\n停止序号 ${state.local.stopSeq}`;
      void navigator.clipboard?.writeText(summary).then(() => toast('已复制运行摘要'), () => toast('无法访问剪贴板'));
    },
    exportLogs: () => toast('已导出日志压缩包'),
    setCanGoBack: () => {},
  };

  const panel = document.createElement('aside');
  panel.style.cssText = 'position:fixed;z-index:2;bottom:5rem;right:.65rem;text-align:right;max-width:min(340px,90vw)';
  const options = document.createElement('div');
  options.hidden = true;
  options.style.cssText = 'padding:6px;background:var(--surface);border:1px solid var(--border);border-radius:14px';
  for (const [key, preset] of Object.entries(presets)) {
    const choice = document.createElement('button');
    choice.textContent = key;
    choice.className = 'btn subtle';
    choice.onclick = () => { usePreset(preset); options.hidden = true; toggle.setAttribute('aria-expanded', 'false'); };
    options.append(choice);
  }
  const toggle = document.createElement('button');
  toggle.className = 'btn subtle';
  toggle.textContent = '开发预设调试';
  toggle.setAttribute('aria-expanded', 'false');
  toggle.onclick = () => { options.hidden = !options.hidden; toggle.setAttribute('aria-expanded', String(!options.hidden)); };
  panel.append(options, toggle);
  document.body.append(panel);
}
