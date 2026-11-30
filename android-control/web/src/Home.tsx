import { useState } from 'react';
import type { MessageSummary, Snapshot, ThemeMode } from './bridge/types';
import { displaySummary, Icon, settingActions, shortTime } from './ui';

interface HomeProps {
  snapshot?: Snapshot;
  counts?: Snapshot['messages'];
  latest?: MessageSummary;
  themeMode: ThemeMode;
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

export function Home({ snapshot, counts, latest, themeMode, cycleTheme, openMessages, openDrawer }: HomeProps) {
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
