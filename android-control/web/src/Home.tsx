import { useEffect, useRef, useState } from 'react';
import type { MessageSummary, SelfDeploy, Snapshot, ThemeMode } from './bridge/types';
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
  openMessages(): void;
  openDrawer(): void;
}

const themeLabels = { system: '自动', light: '浅色', dark: '深色' };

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
          <button className="small-action shrink-0" onClick={action}>{label}</button>
        </div>
      ))}
    </section>
  );
}

function Hero({ snapshot, openDrawer }: Pick<HomeProps, 'snapshot' | 'openDrawer'>) {
  const { connection, local, mode } = snapshot ?? {};
  const control = connection?.fresh ? snapshot?.control : undefined;
  const session = control?.session;
  const historyHint = local?.cleanupUnconfirmed ? '仍有退休资源待核验' : control?.lastEndedSessionSummary;
  const freshness = connection?.fresh ? `${connection.ageSec} 秒前同步`
    : local?.backgroundRunning ? '同步失鲜（>6s）' : '未连接服务';
  // 原生 overlayProgress() 在 stopPending / 失鲜 / 无会话时直接返回 primaryText()，相等时不再重复渲染。
  const progress = snapshot && snapshot.overlayProgress !== snapshot.primaryText ? snapshot.overlayProgress : undefined;
  const sessionSummary = [progress,
    session?.origin && `来源 ${session.origin}`, session?.expiresAt && `有效至 ${session.expiresAt}`]
    .filter(Boolean).join(' · ');
  const subline = (local?.stopPending && local.stopError) || sessionSummary || connection?.detail;
  // 脉冲只由原生 pulse 决定：前端不复制 statusKind 判据。
  const pulse = snapshot?.pulse === true;
  return (
    <section className={`card hero tone-${snapshot?.tone ?? 'neutral'}`} aria-label="控制状态" aria-live="polite"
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
      <h2 className="hero-title">{snapshot?.primaryText ?? (snapshot ? '控制状态未知' : '正在连接…')}</h2>
      {subline && <p className="secondary mt-1.5 text-xs leading-relaxed">{subline}</p>}
      {historyHint && (!session || session.state === 'ended') && (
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
            <button onClick={actions.control}>通知设置</button></div>
          <div><strong>主屏悬浮入口</strong><p>{local?.overlayGranted ? '已授权 · 打开本页时自动隐身' : '悬浮窗权限待确认'}</p>
            <button onClick={actions.overlay}>悬浮窗设置</button></div>
          <div><strong>消息通知频道</strong><p>{local?.messageNotificationsEnabled ? '已开启 · 新消息会弹出提醒' : '消息仍可在本机查看'}</p>
            <button onClick={actions.message}>频道设置</button></div>
        </div>
      )}
    </section>
  );
}

const TOKEN_MASK = '••••••';

function accessBadge(deploy?: SelfDeploy, running?: boolean) {
  if (!running) return { tone: 'neutral', label: '后台未运行' };
  if (!deploy?.published) return { tone: 'neutral', label: '状态未知' };
  if (deploy.rotating) return { tone: 'amber', label: '重置中…' };
  if (deploy.faultCode || deploy.service.state === 'failed' || deploy.mcp.state === 'failed') {
    return { tone: 'red', label: '服务异常' };
  }
  if (!deploy.configReady) return { tone: 'amber', label: '配置准备中' };
  if (deploy.service.state === 'running' && deploy.mcp.state === 'running'
    && deploy.shizuku.state === 'ready') {
    return { tone: 'green', label: '服务就绪' };
  }
  if (deploy.shizuku.state === 'permission_required' || deploy.shizuku.state === 'denied') {
    return { tone: 'amber', label: '等待授权' };
  }
  return { tone: 'amber', label: '服务启动中' };
}

function AccessCard({ snapshot, accessToken, tokenWaiting, requestAccessToken, clearAccessToken, copyAccessToken }: Pick<HomeProps, 'snapshot' | 'accessToken' | 'tokenWaiting' | 'requestAccessToken' | 'clearAccessToken' | 'copyAccessToken'>) {
  const deploy = snapshot?.selfDeploy;
  const running = snapshot?.local.backgroundRunning === true;
  const rotating = deploy?.rotating === true;
  const badge = accessBadge(deploy, running);
  const [rotatedHint, setRotatedHint] = useState(false);
  const [rotationPending, setRotationPending] = useState(false);
  const [rotateOpen, setRotateOpen] = useState(false);
  const [shutdownOpen, setShutdownOpen] = useState(false);
  const wasRotating = useRef(false);
  const rotateDialog = useRef<HTMLDialogElement>(null);
  const shutdownDialog = useRef<HTMLDialogElement>(null);
  const busy = rotating || rotationPending;
  const tokenReady = running && deploy?.published === true && deploy.configReady === true && !busy;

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
  const shizukuNeedsPermission = deploy?.shizuku.state === 'permission_required'
    || deploy?.shizuku.state === 'denied';

  return (
    <section className="card access-card" aria-label="接入信息" data-status={badge.tone}>
      <div className="access-head">
        <h2 className="font-semibold text-sm">接入信息</h2>
        <span className={`pill tone-${badge.tone}`}><i aria-hidden="true" />{badge.label}</span>
      </div>

      <div className="access-endpoints">
        <div className="access-row">
          <span className="access-label">HTTP-MCP</span>
          <code className="access-url">{deploy?.mcpUrl ?? 'http://127.0.0.1:18882/mcp'}</code>
          <button className="small-action" onClick={() => window.ControlNative?.copyMcpUrl()}
            aria-label="复制 HTTP-MCP 地址">复制</button>
        </div>
        <div className="access-row">
          <span className="access-label">裸 HTTP</span>
          <code className="access-url">{deploy?.httpUrl ?? 'http://127.0.0.1:18880'}</code>
          <button className="small-action" onClick={() => window.ControlNative?.copyHttpUrl()}
            aria-label="复制裸 HTTP 地址">复制</button>
        </div>
      </div>

      <div className="access-row access-token-row">
        <span className="access-label">接入密钥</span>
        <code className={`access-token${accessToken ? '' : ' is-masked'}`}>{accessToken || TOKEN_MASK}</code>
        <span className="access-actions">
          <button className="small-action" aria-label={accessToken ? '隐藏接入密钥' : '查看接入密钥'}
            disabled={tokenWaiting || (!accessToken && !tokenReady)} onClick={requestReveal}>
            {accessToken ? '隐藏' : tokenWaiting ? '读取中…' : '查看'}
          </button>
          <button className="small-action" aria-label="复制接入密钥" disabled={!tokenReady}
            onClick={copyAccessToken}>复制</button>
          <button className="small-action" aria-label="重新生成接入密钥" disabled={!tokenReady}
            onClick={() => setRotateOpen(true)}>{busy ? '重置中…' : '重新生成'}</button>
        </span>
      </div>

      {rotatedHint && <p className="access-hint tone-green tone-ink" role="status">已生成新接入密钥</p>}

      {failures.map(({ name, role }) => (
        <div className="access-alert tone-red" key={name}>
          <span>{name}：{role.faultLabel ?? '受控故障'}</span>
          {role.retryable && (
            <button className="small-action" aria-label={`重试${name}`}
              onClick={() => window.ControlNative?.retrySelfDeploy()}>重试</button>
          )}
        </div>
      ))}

      {shizukuNeedsPermission && (
        <div className="access-alert tone-amber">
          <span>{deploy?.shizuku.stateLabel ?? 'Shizuku 未授权'}</span>
          <button className="small-action" onClick={() => window.ControlNative?.requestShizukuPermission()}>去授权</button>
        </div>
      )}

      <div className="access-layers secondary">
        <span>Shizuku：{deploy?.shizuku.stateLabel ?? '状态未知'}</span>
        <span>UserService：{deploy?.shizuku.userService ? '已连接' : '未连接'}</span>
        <span>{deploy?.shizuku.bridgeLabel ?? '桥接状态未知'}</span>
      </div>
      <div className="access-layers secondary">
        <span>本机服务：{deploy?.service.stateLabel ?? '状态未知'}{deploy && deploy.service.retries > 0 ? ` · 重试 ${deploy.service.retries}` : ''}{deploy?.service.faultLabel ? ` · ${deploy.service.faultLabel}` : ''}</span>
        <span>HTTP-MCP：{deploy?.mcp.stateLabel ?? '状态未知'}{deploy && deploy.mcp.retries > 0 ? ` · 重试 ${deploy.mcp.retries}` : ''}{deploy?.mcp.faultLabel ? ` · ${deploy.mcp.faultLabel}` : ''}</span>
      </div>

      <div className="access-secondary">
        <button className="access-shutdown" disabled={!running}
          onClick={() => setShutdownOpen(true)}>关闭后台</button>
        <span className="muted text-[0.6875rem]">停止双服务与前台服务；重新打开 App 可恢复</span>
      </div>

      {rotateOpen && (
        <dialog ref={rotateDialog} className="access-dialog" aria-labelledby="rotate-token-title"
          onCancel={event => { event.preventDefault(); setRotateOpen(false); }}>
          <h2 id="rotate-token-title">重新生成接入密钥？</h2>
          <p>当前活动会话将被中止，原有密钥立即失效，所有已连接 Agent 需更换新密钥。内部通道、账本与消息保留。</p>
          <div className="access-dialog-actions">
            <button className="small-action" onClick={() => setRotateOpen(false)}>取消</button>
            <button className="small-action access-danger" onClick={() => {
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
            <button className="small-action" onClick={() => setShutdownOpen(false)}>取消</button>
            <button className="small-action access-danger" onClick={() => {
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

export function Home({ snapshot, counts, latest, themeMode, accessToken, tokenWaiting, requestAccessToken, clearAccessToken, copyAccessToken, cycleTheme, openMessages, openDrawer }: HomeProps) {
  const { local, mode, connection } = snapshot ?? {};
  const running = local?.backgroundRunning;
  // 服务 onDestroy 会以 backgroundRunning=false 保留 stopPending；此时必须仍能启动后台，否则没有入口。
  const pending = Boolean(running && local?.stopPending);
  const primary = mode?.selected === 'primary';
  const display = primary ? mode.primaryDisplay : mode?.display;
  const unread = counts?.unread ?? 0;
  const total = counts?.total ?? 0;
  const connectionLabel = running ? (connection?.fresh && connection.connected ? '已连接' : '连接中断')
    : (snapshot ? '未启动' : '连接中');
  return (
    <>
      <header className="home-header">
        <div className="flex items-center gap-2.5 min-w-0">
          <span className="app-mark tone-blue"><Icon name="phone" /></span>
          <div className="min-w-0">
            <h1 className="font-semibold text-sm tracking-tight">Mobile Use 控制</h1>
            <p className="muted font-mono text-[0.6875rem]">v{snapshot?.appVersion ?? '—'} · 契约 {snapshot?.contractVersion ?? '—'}</p>
          </div>
        </div>
        <div className="flex items-center gap-1.5">
          <span aria-live="polite" className={`pill connection-pill tone-${snapshot?.tone ?? 'neutral'}`}>
            <i aria-hidden="true" />{connectionLabel}
          </span>
          <button className="theme-button" onClick={cycleTheme} aria-label={`切换界面主题，当前${themeLabels[themeMode]}`}>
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
          <span className="secondary mt-2 block truncate text-xs">
            {total === 0 ? '暂时没有 Agent 消息' : latest ? `${shortTime(latest.createdAt)} · ${latest.snippet}` : '正在读取消息摘要…'}
          </span>
          {local?.messageNotificationsEnabled === false && (
            <span className="tone-amber tone-ink mt-2 block text-[0.6875rem]">消息通知频道已关闭，仍可在本机查看</span>
          )}
        </button>
        <AccessCard snapshot={snapshot} accessToken={accessToken} tokenWaiting={tokenWaiting}
          requestAccessToken={requestAccessToken} clearAccessToken={clearAccessToken}
          copyAccessToken={copyAccessToken} />
        <button className="card runtime-trigger" onClick={openDrawer}>
          <span><strong>运行详情</strong><small className="muted font-mono">{display ? displaySummary(display, primary)
            : primary ? '主屏不可用' : mode?.selected === 'virtual' ? '虚拟屏未创建 · 查看连接与清理明细' : '屏幕状态未知'}</small></span>
          <Icon name="up" className="muted" />
        </button>
      </main>
      <footer className="stop-dock">
        <button className={`dock-action ${pending ? 'stop-pending' : running ? 'stop-action' : 'start-action'}`}
          disabled={pending || !snapshot}
          onClick={() => running ? window.ControlNative?.requestStop() : window.ControlNative?.startBackground()}>
          <Icon name={pending ? 'spin' : running ? 'stop' : 'play'} className={pending ? 'spinner' : ''} />
          {pending ? '正在停止，等待服务同步…' : running ? '停止操作' : '启动后台服务'}
        </button>
      </footer>
    </>
  );
}
