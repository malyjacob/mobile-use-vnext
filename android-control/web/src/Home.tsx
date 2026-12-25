import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { MessageSummary, SelfDeploy, SelfDeployRole, Snapshot, ThemeMode, Tone } from './bridge/types';
import { displaySummary, Icon, settingActions, shortTime } from './ui';

interface HomeProps {
  snapshot?: Snapshot;
  counts?: Snapshot['messages'];
  latest?: MessageSummary;
  themeMode: ThemeMode;
  accessToken?: string;
  tokenWaiting: boolean;
  requestAccessToken(): void;
  clearAccessToken(): void;
  copyAccessToken(): void;
  cycleTheme(): void;
  updateBadge: boolean;
  openAbout(): void;
  setAccessBusy(busy: boolean): void;
  openMessages(): void;
  openDrawer(): void;
}

const themeLabels = { system: '自动', light: '浅色', dark: '深色' };

// 四段只读进度轨：仅用于显示，不参与授权/停止判定。
const phaseStages = [
  ['admitted', '准入'],
  ['dispatch', '派发'],
  ['execute', '执行'],
  ['commit', '提交'],
] as const;
const tintedStatusKinds = ['working', 'starting', 'active_idle', 'recovering', 'blocked', 'stale', 'stop_pending'];

function RepairBanners({ snapshot, openDrawer }: Pick<HomeProps, 'snapshot' | 'openDrawer'>) {
  const actions = settingActions();
  const local = snapshot?.local;
  const repairs = [];
  if (local?.backgroundRunning && !local.controlNotificationsEnabled) {
    repairs.push({ tone: 'red', title: '控制通知权限或频道已关闭', description: '通知栏停止入口不可见，服务已安全暂停新会话准入。', label: '去授权通知', action: actions.control });
  }
  if (local?.backgroundRunning && !local.overlayGranted) {
    repairs.push({ tone: 'amber', title: '悬浮窗权限未授予', description: '离开本页后将缺少悬浮停止入口。', label: '开启悬浮窗', action: actions.overlay });
  }
  const displayError = snapshot?.mode.displayError;
  if (displayError != null) {
    repairs.push({ tone: 'red', title: '屏幕命令受阻', description: displayError, label: '查看详情', action: openDrawer });
  }
  if (!repairs.length) return null;
  return (
    <section aria-label="需要修复" className="grid gap-3">
      {repairs.map(({ tone, title, description, label, action }) => (
        <div key={title} className={`repair tone-${tone}`}>
          <div className="min-w-0">
            <h2 className="flex items-center gap-1.5 font-semibold"><Icon name="warning" />{title}</h2>
            <p className="secondary mt-1">{description}</p>
          </div>
          <button className="btn shrink-0" onClick={action}>{label}</button>
        </div>
      ))}
    </section>
  );
}

function Hero({ snapshot, openDrawer }: Pick<HomeProps, 'snapshot' | 'openDrawer'>) {
  const { connection, local, mode } = snapshot ?? {};
  const control = connection?.fresh ? snapshot?.control : undefined;
  const { session, lastWorkFocus, work } = control ?? {};
  const statusKind = snapshot?.statusKind ?? '';
  const title = snapshot?.primaryText ?? (snapshot ? '控制状态未知' : '正在连接…');
  const subline = snapshot?.heroSubline;
  // 首卡只保留需要用户处理的退休资源提示；已结束会话摘要留在运行详情。
  const historyHint = local?.cleanupUnconfirmed ? '仍有退休资源待核验' : null;
  const showHistory = historyHint && (!session || session.state === 'ended')
    && (!subline || !historyHint.includes(subline));
  const freshness = connection?.fresh ? `${connection.ageSec} 秒前同步`
    : local?.backgroundRunning ? '同步失鲜（>6s）' : '未连接服务';
  // 脉冲只由原生 pulse 决定：前端不复制 statusKind 判据。
  const pulse = snapshot?.pulse === true;
  // 待命/未启动/已结束保持冷静底；活动与异常态启用淡语义底。
  const isTinted = tintedStatusKinds.includes(statusKind);
  // 停止待同步与后台未启动不展示进度轨；只点亮当前段，绝不累计点亮。
  const showTrack = work != null && statusKind !== 'stop_pending' && statusKind !== 'inactive';
  const stage = work?.phaseStage ?? 'unknown';
  return (
    <section className={`card hero${isTinted ? ' tinted' : ''} tone-${snapshot?.tone ?? 'neutral'}`} aria-label="控制状态" aria-live="polite"
      data-status={snapshot?.statusKind}>
      <div className="flex items-center justify-between gap-2 wrap-row mb-3">
        <div className="flex items-center gap-2">
          <span className="status-dot" aria-hidden="true">
            {pulse && <span className="pulse-ring" />}
          </span>
          <span className={`pill mode-pill ${mode?.selected === 'primary' ? 'tone-amber' : ''}`}>
            {mode?.selectedLabel || '未知'}
          </span>
        </div>
        <span className="muted text-[0.6875rem] tabular-nums" aria-hidden="true">{freshness}</span>
      </div>
      <h2 className="hero-title">{title}</h2>
      {subline && subline !== title && <p className="secondary mt-1.5 text-xs leading-relaxed">{subline}</p>}
      {showTrack && (
        <>
          <div className="track" aria-hidden="true">
            {phaseStages.map(([key, label]) => (
              <div className={key === stage ? 'seg on' : 'seg'} key={key}><i /><span>{label}</span></div>
            ))}
          </div>
          {stage === 'unknown' && <p className="track-state">当前阶段：未知</p>}
        </>
      )}
      {lastWorkFocus && lastWorkFocus !== title && (
        <button type="button" className="hero-last-work" onClick={openDrawer}>
          <span className="truncate">{lastWorkFocus}</span><span className="blue-ink shrink-0">详情</span>
        </button>
      )}
      {showHistory && (
        <button className="history-hint" onClick={openDrawer}>
          <span className="truncate">{historyHint}</span><span className="blue-ink shrink-0">详情</span>
        </button>
      )}
    </section>
  );
}

function Modes({ mode, running }: { mode?: Snapshot['mode']; running?: boolean }) {
  return (
    <section className="card">
      <div className="flex items-center justify-between gap-2 mb-2.5 text-xs">
        <h2 className="secondary font-semibold">操作屏幕</h2>
        <span className="muted text-[0.6875rem]">{mode?.ready ? '可即时切换' : running ? '等待屏幕就绪' : '等待后台启动'}</span>
      </div>
      <div className="grid grid-cols-2 gap-2.5">
        <button className="mode-card tone-blue" aria-pressed={mode?.selected === 'virtual'}
          onClick={() => window.ControlNative?.selectMode('virtual')}>
          <span>虚拟屏</span><small>独立后台运行，不打扰主屏</small>
        </button>
        <button className="mode-card tone-amber" aria-pressed={mode?.selected === 'primary'}
          onClick={() => window.ControlNative?.selectMode('primary')}>
          <span>主屏共享</span><small>共享当前屏幕，需原生确认</small>
        </button>
      </div>
    </section>
  );
}

function PreviewCard({ snapshot }: Pick<HomeProps, 'snapshot'>) {
  const { local, mode } = snapshot ?? {};
  const enabled = local?.previewEnabled === true;
  const canEnter = enabled && mode?.selected === 'virtual' && mode?.display != null;
  const description = !enabled
    ? '开关已关闭；开启后可在悬浮小窗或全屏页实时查看虚拟屏'
    : mode?.selected !== 'virtual'
      ? '主屏共享模式无需虚拟屏预览'
      : mode?.display == null
        ? '虚拟屏尚未创建；Agent 启动会话后即可预览'
        : '点击进入全屏实时监控（只读）';
  return (
    <section className={`card preview-entry-card${canEnter ? ' can-enter' : ''}`} aria-label="虚拟屏实时预览">
      <button type="button" className="preview-entry-main" disabled={!canEnter}
        onClick={() => { if (canEnter) window.ControlNative?.openVirtualDisplayPreview(); }}>
        <span className="preview-icon-box"><Icon name="preview" /></span>
        <span className="preview-entry-copy">
          <span className="preview-title">虚拟屏实时预览</span>
          <span className="preview-entry-desc">{description}</span>
        </span>
        <Icon name="right" className="preview-arrow" />
      </button>
      <div className="preview-switch-zone">
        <button type="button" className="pill-switch" role="switch" aria-checked={enabled}
          aria-label="开启虚拟屏实时预览"
          onClick={event => {
            event.stopPropagation();
            window.ControlNative?.setPreviewEnabled(!enabled);
          }} />
      </div>
    </section>
  );
}

function Readiness({ snapshot }: Pick<HomeProps, 'snapshot'>) {
  const [expanded, setExpanded] = useState(false);
  const { local, mode } = snapshot ?? {};
  const display = mode?.selected === 'primary' ? mode.primaryDisplay : mode?.display;
  const chips = [
    { label: '后台', ok: local?.backgroundRunning, value: local?.backgroundRunning ? '运行' : '未启' },
    { label: '通知', ok: local?.controlNotificationsEnabled, value: local?.controlNotificationsEnabled ? '就绪' : '关闭' },
    { label: '悬浮', ok: local && local.overlayGranted && local.overlayReady, value: local?.overlayGranted ? (local.overlayReady ? '就绪' : '待命') : '未授' },
    { label: '屏幕', ok: mode && mode.displayError == null && (mode.selected === 'virtual' || Boolean(display)), value: display ? `ID ${display.displayId}` : mode?.selected === 'virtual' ? '待建' : '不可用' },
  ];
  const ready = chips.every(chip => chip.ok);
  const actions = settingActions();
  return (
    <section className="card">
      <button className="readiness-toggle" aria-expanded={expanded} aria-controls="readiness-settings"
        onClick={() => setExpanded(value => !value)}>
        <span className="secondary font-semibold">系统就绪</span>
        <span className={`tone-${ready ? 'green' : 'amber'} tone-ink text-[0.6875rem]`}>
          {snapshot ? (ready ? '全部就绪' : '存在异常项') : '未知'}
        </span>
        <Icon name={expanded ? 'up' : 'down'} className="muted ml-auto" />
      </button>
      <div className="flex flex-wrap gap-1.5 mt-2">
        {chips.map(({ label, ok, value }) => (
          <span className={`pill readiness-chip tone-${ok ? 'green' : snapshot ? 'amber' : 'neutral'}`} key={label}>
            <i aria-hidden="true" />{label}·{snapshot ? value : '未知'}
          </span>
        ))}
      </div>
      {expanded && (
        <div className="settings-grid" id="readiness-settings">
          <div><strong>控制通知频道</strong><p>{local?.controlNotificationsEnabled ? '已开启 · 通知栏停止可达' : '控制通知状态待确认'}</p>
            <button className="btn subtle" onClick={actions.control}>通知设置</button></div>
          <div><strong>主屏悬浮入口</strong><p>{local?.overlayGranted ? '已授权 · 打开本页时自动隐身' : '悬浮窗权限待确认'}</p>
            <button className="btn subtle" onClick={actions.overlay}>悬浮窗设置</button></div>
          <div><strong>消息通知频道</strong><p>{local?.messageNotificationsEnabled ? '已开启 · 接收系统通知' : '消息仍可在本机查看'}</p>
            <button className="btn subtle" onClick={actions.message}>频道设置</button></div>
        </div>
      )}
    </section>
  );
}

const TOKEN_MASK = '••••••';

interface LayerChip {
  key: string;
  label: string;
  tone: Tone;
}

function shizukuChip(deploy: SelfDeploy | undefined, published: boolean): LayerChip {
  if (!published || !deploy) return { key: 'shizuku', label: 'Shizuku 状态未知', tone: 'neutral' };
  const { state, stateLabel } = deploy.shizuku;
  const tone: Tone = state === 'ready' ? 'green'
    : state === 'denied' || state === 'unavailable' || state === 'stopped' ? 'red'
    : 'amber';
  return { key: 'shizuku', label: stateLabel ?? 'Shizuku 状态未知', tone };
}

function shizukuModeChip(deploy: SelfDeploy | undefined, published: boolean): LayerChip {
  const key = 'shizukuMode';
  if (!published || !deploy) return { key, label: '接入模式 · 未知', tone: 'neutral' };
  const { mode, state } = deploy.shizuku;
  if (mode === 'root') return { key, label: '接入模式 · Root (UID 0)', tone: 'green' };
  if (mode === 'shell') return { key, label: '接入模式 · Shell (UID 2000)', tone: 'green' };
  return { key, label: '接入模式 · 未知', tone: state === 'ready' ? 'amber' : 'neutral' };
}

function bridgeChip(deploy: SelfDeploy | undefined, published: boolean): LayerChip {
  if (!published || !deploy) return { key: 'bridge', label: '桥接状态未知', tone: 'neutral' };
  const { bridge, bridgeLabel } = deploy.shizuku;
  const tone: Tone = bridge === 'connected' ? 'green' : bridge === 'lost' ? 'red' : 'amber';
  return { key: 'bridge', label: bridgeLabel ?? '桥接状态未知', tone };
}

function roleChip(
  key: string,
  title: string,
  role: SelfDeployRole | undefined,
  published: boolean,
  isService: boolean,
  serviceState: SelfDeployRole['state'] | undefined,
  configReady: boolean,
  rotating: boolean,
): LayerChip {
  if (!published || !role) return { key, label: `${title} · 状态未知`, tone: 'neutral' };
  const parts = [title, role.stateLabel ?? '状态未知'];
  if (role.retries > 0) parts.push(`重试 ${role.retries}`);
  if (role.faultLabel) parts.push(role.faultLabel);
  let tone: Tone = 'amber';
  if (role.state === 'running') tone = 'green';
  else if (role.state === 'failed') tone = 'red';
  else if (role.state === 'stopped') {
    if (!isService && serviceState === 'failed') tone = 'neutral';
    else if (!configReady || rotating || (!isService && serviceState !== 'running')) tone = 'amber';
    else tone = 'red';
  }
  return { key, label: parts.join(' · '), tone };
}

function firstAbnormalSummary(deploy: SelfDeploy, serviceTone: Tone, mcpTone: Tone): string {
  if (deploy.faultLabel) return deploy.faultLabel;
  if (deploy.service.state === 'failed') return deploy.service.faultLabel ?? '本机服务故障';
  if (deploy.mcp.state === 'failed') return deploy.mcp.faultLabel ?? 'HTTP-MCP 故障';
  if (deploy.shizuku.state !== 'ready') return deploy.shizuku.stateLabel ?? 'Shizuku 状态异常';
  if ((deploy.shizuku.mode ?? 'unknown') === 'unknown') return 'Shizuku 接入模式未知';
  if (deploy.shizuku.bridge === 'lost') return '桥接已断开';
  if (!deploy.shizuku.userService) return 'UserService 未连接';
  if (serviceTone === 'red' && deploy.service.state === 'stopped') return '本机服务已停止';
  if (mcpTone === 'red' && deploy.mcp.state === 'stopped') return 'HTTP-MCP 已停止';
  return '组件启动中';
}

function classifyDeployLayers(deploy?: SelfDeploy, running?: boolean) {
  const isRunning = running === true;
  const published = isRunning && deploy?.published === true;
  const configReady = deploy?.configReady === true;
  const rotating = deploy?.rotating === true;

  const service = roleChip('service', '本机服务', deploy?.service, published, true, deploy?.service.state, configReady, rotating);
  const mcp = roleChip('mcp', 'HTTP-MCP', deploy?.mcp, published, false, deploy?.service.state, configReady, rotating);
  const chips: LayerChip[] = [
    shizukuChip(deploy, published),
    {
      key: 'userService',
      label: published ? (deploy!.shizuku.userService ? 'UserService · 已连接' : 'UserService · 未连接') : 'UserService · 状态未知',
      tone: !published ? 'neutral' : deploy!.shizuku.userService ? 'green' : 'amber',
    },
    bridgeChip(deploy, published),
    service,
    mcp,
    shizukuModeChip(deploy, published),
  ];

  const allHealthy = published
    && configReady
    && !rotating
    && deploy!.faultCode == null
    && deploy!.shizuku.state === 'ready'
    && (deploy!.shizuku.mode === 'root' || deploy!.shizuku.mode === 'shell')
    && deploy!.shizuku.userService
    && deploy!.shizuku.bridge === 'connected'
    && deploy!.service.state === 'running' && deploy!.service.fault == null
    && deploy!.mcp.state === 'running' && deploy!.mcp.fault == null;
  const abnormal = isRunning && !allHealthy;

  let summary = '双服务已停止';
  let summaryTone: Tone = 'neutral';
  if (allHealthy) {
    summary = 'Shizuku 与双服务正常';
    summaryTone = 'green';
  } else if (isRunning) {
    if (!published || !deploy) {
      summary = '等待监督器同步';
      summaryTone = 'amber';
    } else if (rotating) {
      summary = '接入密钥重置中';
      summaryTone = 'amber';
    } else if (chips.some(chip => chip.tone === 'red') || deploy.faultCode != null) {
      summary = firstAbnormalSummary(deploy, service.tone, mcp.tone);
      summaryTone = 'red';
    } else if (deploy.shizuku.state === 'permission_required' || deploy.shizuku.state === 'denied') {
      summary = deploy.shizuku.stateLabel ?? '需要 Shizuku 授权';
      summaryTone = 'amber';
    } else if (!configReady) {
      summary = '配置准备中';
      summaryTone = 'amber';
    } else {
      summary = firstAbnormalSummary(deploy, service.tone, mcp.tone);
      summaryTone = 'amber';
    }
  }

  return { published, chips, allHealthy, abnormal, summary, summaryTone };
}

function accessBadge(deploy: SelfDeploy | undefined, running: boolean | undefined, allHealthy: boolean): { tone: Tone; label: string } {
  if (!running) return { tone: 'neutral', label: '后台未运行' };
  if (!deploy?.published) return { tone: 'neutral', label: '状态未知' };
  if (deploy.rotating) return { tone: 'amber', label: '重置中…' };
  if (deploy.faultCode || deploy.service.state === 'failed' || deploy.mcp.state === 'failed') {
    return { tone: 'red', label: '服务异常' };
  }
  if (!deploy.configReady) return { tone: 'amber', label: '配置准备中' };
  if (deploy.shizuku.state === 'permission_required' || deploy.shizuku.state === 'denied') {
    return { tone: 'amber', label: '等待授权' };
  }
  if (deploy.shizuku.state === 'unavailable' || deploy.shizuku.state === 'stopped') {
    return { tone: 'red', label: '组件异常' };
  }
  if (deploy.shizuku.bridge === 'lost') return { tone: 'red', label: '桥接断开' };
  if (allHealthy) return { tone: 'green', label: '服务就绪' };
  return { tone: 'amber', label: '服务启动中' };
}

function AccessCard({ snapshot, accessToken, tokenWaiting, requestAccessToken, clearAccessToken, copyAccessToken, setAccessBusy }: Pick<HomeProps, 'snapshot' | 'accessToken' | 'tokenWaiting' | 'requestAccessToken' | 'clearAccessToken' | 'copyAccessToken' | 'setAccessBusy'>) {
  const deploy = snapshot?.selfDeploy;
  const running = snapshot?.local.backgroundRunning === true;
  const rotating = deploy?.rotating === true;
  const layers = classifyDeployLayers(deploy, running);
  const badge = accessBadge(deploy, running, layers.allHealthy);
  const [layersExpanded, setLayersExpanded] = useState(false);
  const [rotatedHint, setRotatedHint] = useState(false);
  const [rotationPending, setRotationPending] = useState(false);
  const [rotateOpen, setRotateOpen] = useState(false);
  const [shutdownOpen, setShutdownOpen] = useState(false);
  const wasRotating = useRef(false);
  const rotateDialog = useRef<HTMLDialogElement>(null);
  const shutdownDialog = useRef<HTMLDialogElement>(null);
  const busy = rotating || rotationPending;
  const tokenReady = running && deploy?.published === true && deploy.configReady === true && !busy;

  useLayoutEffect(() => {
    if (!rotateOpen && !shutdownOpen && !rotationPending) return;
    setAccessBusy(true);
    return () => setAccessBusy(false);
  }, [rotateOpen, shutdownOpen, rotationPending, setAccessBusy]);

  useEffect(() => {
    setLayersExpanded(false);
  }, [running, layers.abnormal]);

  // 已发出轮换请求但监督器尚未回帧时，按钮立即进入“重置中…”；5s 无回帧则复位可重试。
  useEffect(() => {
    if (!rotationPending) return;
    const timer = window.setTimeout(() => setRotationPending(false), 5000);
    return () => window.clearTimeout(timer);
  }, [rotationPending]);

  // 页面卸载（切走路由/详情）也要取消原生未完成请求；页面状态由 App 路由统一清理。
  useEffect(() => () => window.ControlNative?.cancelAccessTokenRequest(), []);

  // 轮换一开始立即清空页面明文；轮换结束只提示一次，不自动再次揭示。
  useEffect(() => {
    if (rotating) {
      wasRotating.current = true;
      setRotatedHint(false);
      clearAccessToken();
    } else if (wasRotating.current) {
      wasRotating.current = false;
      setRotationPending(false);
      // 只有双进程均就绪才提示成功；故障/重试中保持安静，由下方故障行解释。
      setRotatedHint(deploy?.service.state === 'running' && deploy?.mcp.state === 'running');
    }
  }, [rotating, clearAccessToken]);

  useEffect(() => {
    if (rotateOpen) rotateDialog.current?.showModal();
  }, [rotateOpen]);

  useEffect(() => {
    if (shutdownOpen) shutdownDialog.current?.showModal();
  }, [shutdownOpen]);

  function requestReveal() {
    if (accessToken) {
      clearAccessToken();
      return;
    }
    requestAccessToken();
  }

  const failures = [
    deploy?.service.state === 'failed'
      ? { name: '本机服务', role: deploy.service } : null,
    deploy?.mcp.state === 'failed'
      ? { name: 'HTTP-MCP', role: deploy.mcp } : null,
  ].filter((item): item is { name: string; role: NonNullable<SelfDeploy['service']> } => item != null);
  const topFault = layers.published && deploy?.faultLabel
    && deploy.faultLabel !== deploy.service.faultLabel
    && deploy.faultLabel !== deploy.mcp.faultLabel
    ? deploy.faultLabel : null;
  const shizukuNeedsPermission = deploy?.shizuku.state === 'permission_required'
    || deploy?.shizuku.state === 'denied';
  const showLayers = layers.abnormal || layersExpanded;

  return (
    <section className="card access-card" aria-label="接入信息" data-status={badge.tone}>
      <div className="access-head">
        <h2 className="font-semibold text-sm">接入信息</h2>
        <span className={`pill tone-${badge.tone}`}><i aria-hidden="true" />{badge.label}</span>
      </div>

      <div className="access-endpoints">
        <div className="access-endpoint-item">
          <div className="access-endpoint-head">
            <span className="access-label">HTTP-MCP<span className="access-rec-badge">推荐</span></span>
            <button className="btn subtle" onClick={() => window.ControlNative?.copyMcpUrl()}
              aria-label="复制 HTTP-MCP 地址">复制</button>
          </div>
          <code className="access-url">{deploy?.mcpUrl ?? 'http://127.0.0.1:18882/mcp'}</code>
        </div>
        <div className="access-endpoint-item">
          <div className="access-endpoint-head">
            <span className="access-label">裸 HTTP</span>
            <button className="btn subtle" onClick={() => window.ControlNative?.copyHttpUrl()}
              aria-label="复制裸 HTTP 地址">复制</button>
          </div>
          <code className="access-url">{deploy?.httpUrl ?? 'http://127.0.0.1:18880'}</code>
        </div>
      </div>

      <div className="access-token-box">
        <div className="access-token-head">
          <span className="access-label">接入密钥</span>
          <span className="access-actions">
            <button className="btn subtle" aria-label={accessToken ? '隐藏接入密钥' : '查看接入密钥'}
              disabled={tokenWaiting || (!accessToken && !tokenReady)} onClick={requestReveal}>
              {accessToken ? '隐藏' : tokenWaiting ? '读取中…' : '查看'}
            </button>
            <button className="btn subtle" aria-label="复制接入密钥" disabled={!tokenReady}
              onClick={copyAccessToken}>复制</button>
            <button className="btn subtle" aria-label="重新生成接入密钥" disabled={!tokenReady}
              onClick={() => setRotateOpen(true)}>{busy ? '重置中…' : '重新生成'}</button>
          </span>
        </div>
        <code className={`access-token${accessToken ? '' : ' is-masked'}`}>{accessToken || TOKEN_MASK}</code>
        {rotatedHint && <p className="access-hint tone-green tone-ink" role="status">已生成新接入密钥</p>}
      </div>

      {topFault && (
        <div className="access-alert tone-red">
          <span>监督异常：{topFault}</span>
        </div>
      )}

      {failures.map(({ name, role }) => (
        <div className="access-alert tone-red" key={name}>
          <span>{name}：{role.faultLabel ?? '受控故障'}</span>
          {role.retryable && (
            <button className="btn" aria-label={`重试${name}`}
              onClick={() => window.ControlNative?.retrySelfDeploy()}>重试</button>
          )}
        </div>
      ))}

      {shizukuNeedsPermission && (
        <div className="access-alert tone-amber">
          <span>{deploy?.shizuku.stateLabel ?? 'Shizuku 未授权'}</span>
          <button className="btn" onClick={() => window.ControlNative?.requestShizukuPermission()}>去授权</button>
        </div>
      )}

      <div className="access-layers-box">
        {layers.abnormal ? (
          <div className="access-layers-head">
            <span className="secondary font-semibold">组件状态</span>
            <span className={`tone-${layers.summaryTone} tone-ink text-[0.6875rem] truncate`}>{layers.summary}</span>
          </div>
        ) : (
          <button type="button" className="access-layers-toggle" aria-expanded={layersExpanded}
            aria-controls="access-component-layers" onClick={() => setLayersExpanded(value => !value)}>
            <span className="secondary font-semibold shrink-0">组件状态</span>
            <span className={`tone-${layers.summaryTone} tone-ink text-[0.6875rem] truncate`}>{layers.summary}</span>
            <Icon name={layersExpanded ? 'up' : 'down'} className="muted ml-auto" />
          </button>
        )}
        {showLayers && (
          <div id="access-component-layers" className="access-layers-chips">
            {layers.chips.map(({ key, label, tone }) => (
              <span className={`pill access-layer-chip tone-${tone}`} key={key}>
                <i aria-hidden="true" />{label}
              </span>
            ))}
          </div>
        )}
      </div>

      <div className="access-secondary">
        <div className="min-w-0">
          <div className="access-shutdown-title">关闭后台服务</div>
          <div className="muted text-[0.6875rem] leading-snug mt-0.5">停止双服务与前台服务；重新打开 App 可恢复</div>
        </div>
        <button className="btn danger shrink-0" disabled={!running}
          onClick={() => setShutdownOpen(true)}>关闭后台</button>
      </div>

      {rotateOpen && (
        <dialog ref={rotateDialog} className="access-dialog" aria-labelledby="rotate-token-title"
          onCancel={event => { event.preventDefault(); setRotateOpen(false); }}>
          <h2 id="rotate-token-title">重新生成接入密钥？</h2>
          <p>当前活动会话将被中止，原有密钥立即失效，所有已连接 Agent 需更换新密钥。内部通道、账本与消息保留。</p>
          <div className="access-dialog-actions">
            <button className="btn" onClick={() => setRotateOpen(false)}>取消</button>
            <button className="btn danger" onClick={() => {
              setRotateOpen(false);
              setRotatedHint(false);
              setRotationPending(true);
              clearAccessToken();
              window.ControlNative?.rotateAccessToken();
            }}>确认重新生成</button>
          </div>
        </dialog>
      )}

      {shutdownOpen && (
        <dialog ref={shutdownDialog} className="access-dialog" aria-labelledby="shutdown-title"
          onCancel={event => { event.preventDefault(); setShutdownOpen(false); }}>
          <h2 id="shutdown-title">关闭后台？</h2>
          <p>将停止两个本机服务与前台服务，所有 Agent 连接会断开；接入密钥、账本与消息保留，重新打开本 App 即可恢复。只结束当前会话请使用「停止操作」。</p>
          <div className="access-dialog-actions">
            <button className="btn" onClick={() => setShutdownOpen(false)}>取消</button>
            <button className="btn danger" onClick={() => {
              setShutdownOpen(false);
              clearAccessToken();
              window.ControlNative?.shutdownBackground();
            }}>确认关闭后台</button>
          </div>
        </dialog>
      )}
    </section>
  );
}

export function StopDock({ snapshot }: Pick<HomeProps, 'snapshot'>) {
  const running = snapshot?.local.backgroundRunning;
  // 服务 onDestroy 会以 backgroundRunning=false 保留 stopPending；此时必须仍能启动后台，否则没有入口。
  const pending = Boolean(running && snapshot?.local.stopPending);
  return (
    <footer className="stop-dock">
      <button className={`dock-action ${pending ? 'stop-pending' : running ? 'stop-action' : 'start-action'}`}
        disabled={pending || !snapshot}
        onClick={() => running ? window.ControlNative?.requestStop() : window.ControlNative?.startBackground()}>
        <Icon name={pending ? 'spin' : running ? 'stop' : 'play'} className={pending ? 'spinner' : ''} />
        {pending ? '正在停止，等待服务同步…' : running ? '停止操作' : '启动后台服务'}
      </button>
    </footer>
  );
}

export function Home({ snapshot, counts, latest, themeMode, accessToken, tokenWaiting, requestAccessToken, clearAccessToken, copyAccessToken, cycleTheme, updateBadge, openAbout, setAccessBusy, openMessages, openDrawer }: HomeProps) {
  const { local, mode, connection } = snapshot ?? {};
  const running = local?.backgroundRunning;
  const primary = mode?.selected === 'primary';
  const display = primary ? mode.primaryDisplay : mode?.display;
  const unread = counts?.unread ?? 0;
  const total = counts?.total ?? 0;
  const connectionLabel = running ? (connection?.fresh && connection.connected ? '已连接' : '连接中断')
    : (snapshot ? '未启动' : '连接中');
  return (
    <>
      <header className="home-header">
        <h1 className="min-w-0">
          <button className="about-entry" onClick={openAbout} aria-label="关于" aria-describedby="home-version">
            <span className="app-mark tone-blue"><Icon name="phone" />
              {updateBadge && <i className="update-dot" aria-hidden="true" />}
            </span>
            <span className="min-w-0">
              <span className="flex items-center gap-0.5 font-semibold text-sm tracking-tight">
                Mobile Use 控制<Icon name="right" className="muted" />
              </span>
              <span id="home-version" className="block muted font-mono text-[0.6875rem]">
                v{snapshot?.appVersion ?? '—'} · 契约 {snapshot?.contractVersion ?? '—'}
                {updateBadge && <span className="sr-only">，有更新</span>}
              </span>
            </span>
          </button>
        </h1>
        <div className="flex items-center gap-1.5">
          <span aria-live="polite" className={`pill connection-pill tone-${snapshot?.tone ?? 'neutral'}`}>
            <i aria-hidden="true" />{connectionLabel}
          </span>
          <button className="btn subtle" onClick={cycleTheme} aria-label={`切换界面主题，当前${themeLabels[themeMode]}`}>
            <Icon name={themeMode === 'dark' ? 'moon' : 'sun'} />{themeLabels[themeMode]}
          </button>
        </div>
      </header>
      <main className="app-scroll home-content">
        <RepairBanners snapshot={snapshot} openDrawer={openDrawer} />
        <Hero snapshot={snapshot} openDrawer={openDrawer} />
        <Modes mode={mode} running={running} />
        <PreviewCard snapshot={snapshot} />
        <Readiness snapshot={snapshot} />
        <button className="card message-entry text-left" onClick={openMessages} aria-label="Agent 消息">
          <span className="flex items-center gap-2 font-semibold text-sm">
            <Icon name="message" className="blue-ink" />Agent 消息
            {unread > 0 && total > 0 ? <span className="pill unread-badge">未读 {unread}</span>
              : <span className="muted font-normal text-[0.6875rem]">共 {total} 条</span>}
            <Icon name="right" className="muted ml-auto" />
          </span>
          {total === 0 ? (
            <span className="secondary mt-2 block truncate text-xs">暂时没有 Agent 消息</span>
          ) : !latest ? (
            <span className="secondary mt-2 block truncate text-xs">正在读取消息摘要…</span>
          ) : latest.title.trim() !== '' ? (
            <>
              <span className="entry-two-title">
                <strong>{latest.title}</strong>
                <span>{shortTime(latest.createdAt)}</span>
              </span>
              <span className="entry-two-snippet">{latest.snippet}</span>
            </>
          ) : (
            <span className="entry-two-title">
              <strong>{latest.snippet}</strong>
              <span>{shortTime(latest.createdAt)}</span>
            </span>
          )}
          {local?.messageNotificationsEnabled === false && (
            <span className="tone-amber tone-ink mt-2 block text-[0.6875rem]">消息通知频道已关闭，仍可在本机查看</span>
          )}
        </button>
        <AccessCard snapshot={snapshot} accessToken={accessToken} tokenWaiting={tokenWaiting}
          requestAccessToken={requestAccessToken} clearAccessToken={clearAccessToken}
          copyAccessToken={copyAccessToken} setAccessBusy={setAccessBusy} />
        <button className="card runtime-trigger" onClick={openDrawer}>
          <span><strong>运行详情</strong><small className="muted font-mono">{display ? displaySummary(display, primary)
            : primary ? '主屏不可用' : mode?.selected === 'virtual' ? '虚拟屏未创建 · 查看连接与清理明细' : '屏幕状态未知'}</small></span>
          <Icon name="up" className="muted" />
        </button>
      </main>
      <StopDock snapshot={snapshot} />
    </>
  );
}
