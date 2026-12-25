import type { Snapshot, UpdateAction, UpdateView } from './bridge/types';
import { StopDock } from './Home';
import { Icon } from './ui';
import { fileSize, updateIdle } from './UpdateDialog';

interface AboutProps {
  snapshot?: Snapshot;
  update?: UpdateView;
  back(): void;
}

const links = [
  ['github', 'branches', 'GitHub', 'malyjacob/mobile-use-vnext'],
  ['docs', 'book', '使用文档'],
  ['issues', 'message', '问题反馈'],
  ['license', 'license', '开源许可', 'MIT License'],
] as const;

function UpdateRow({ update, idle, send }: {
  update?: UpdateView;
  idle: boolean;
  send(action: UpdateAction): void;
}) {
  const stage = update?.stage;
  const busy = stage === 'checking' || stage === 'installing';
  const available = stage === 'available' || stage === 'ready';
  const percent = update?.bytes ? Math.min(100, Math.floor(100 * (update.received ?? 0) / update.bytes)) : 0;
  const title = {
    idle: '检查更新',
    checking: '正在检查更新…',
    current: '检查更新',
    error: '重新检查更新',
    available: '查看新版',
    downloading: '正在下载',
    ready: '已下载，查看安装',
    installing: '正在准备安装…',
    pending: '安装待确认',
  };
  const version = update?.version ? `v${update.version}` : '';
  const detail = stage === 'current' ? '已是最新版本'
    : stage === 'downloading' ? `${version} · ${percent}%`
    : available ? version : '';
  const status = (
    <>
      <Icon name={busy ? 'spin' : stage === 'ready' ? 'verified' : stage === 'downloading' ? 'download' : 'refresh'}
        className={busy ? 'spinner blue-ink' : 'blue-ink'} />
      <span className="about-item-title" aria-live="polite">{stage ? title[stage] : '读取中…'}</span>
      {detail && <span className={stage === 'current' ? 'about-value' : 'about-value blue-ink'}>{detail}</span>}
    </>
  );

  return (
    <div className="update-row">
      {stage === 'downloading' || stage === 'pending' || (available && !idle) ? (
        <div className="about-item">{status}</div>
      ) : (
        <button className="about-item" disabled={!update || busy} onClick={() => send(available ? 'show' : 'check')}>
          {status}
          {!busy && <Icon name="right" className="muted" />}
        </button>
      )}
      {stage === 'downloading' && (
        <div className="download-progress">
          <progress max={100} value={percent} aria-label="下载进度" />
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="muted text-xs">{fileSize(update?.received) || '0 KB'} / {fileSize(update?.bytes)}</span>
            <button className="btn subtle" onClick={() => send('cancel')}>取消下载</button>
          </div>
        </div>
      )}
      {update?.note && <p role="status" className={`about-note ${stage === 'error' ? 'tone-red tone-ink' : 'secondary'}`}>{update.note}</p>}
      {available && !idle && (
        <div className="about-note secondary">
          {update?.summary && <p>{update.summary}</p>}
          {!update?.note && <p>请在控制服务就绪且没有会话时{stage === 'ready' ? '安装' : '下载'}。</p>}
          <button className="update-link" onClick={() => send('release')}>查看完整更新说明 <Icon name="link" /></button>
        </div>
      )}
      {stage === 'ready' && (
        <div className="about-options">
          <button className="btn subtle" onClick={() => send('delete')}>删除安装包</button>
        </div>
      )}
      {stage === 'pending' && (
        <div className="about-options">
          <button className="btn" onClick={() => send('recheck')}>重新检查安装状态</button>
          <button className="btn" onClick={() => send('cancelInstall')}>取消安装并恢复服务</button>
        </div>
      )}
    </div>
  );
}

export function About({ snapshot, update, back }: AboutProps) {
  const idle = Boolean(updateIdle(snapshot));
  const locked = !update || update.stage === 'installing' || update.stage === 'pending';
  function send(action: UpdateAction) {
    if (update) window.ControlNative?.updateAction(action, update.id);
  }

  return (
    <>
      <header className="message-header">
        <div className="flex items-center gap-1.5">
          <button className="btn icon-only" onClick={back} aria-label="返回"><Icon name="left" /></button>
          <h1 className="text-base font-semibold">关于</h1>
        </div>
        {(update?.stage === 'available' || update?.stage === 'ready' || update?.stage === 'downloading') &&
          <button className="btn subtle" onClick={() => send('check')}>重新检查</button>}
      </header>
      <main className="app-scroll about-content">
        <div className="about-heading">
          <svg className="about-logo" aria-hidden="true" viewBox="0 0 48 48">
            <path fill="currentColor" fillRule="evenodd"
              d="M15 6h18a3 3 0 0 1 3 3v30a3 3 0 0 1-3 3H15a3 3 0 0 1-3-3V9a3 3 0 0 1 3-3ZM16 11h16v24H16zM21 38h6v2h-6z" />
          </svg>
          <h2 className="font-semibold tracking-tight text-xl">Mobile Use 控制</h2>
          <p className="font-mono muted text-xs">v{snapshot?.appVersion ?? '—'} · 构建 {update?.versionCode ?? '—'}</p>
        </div>

        <section className="card about-group" aria-label="应用更新">
          <UpdateRow update={update} idle={idle} send={send} />
          <button className="about-item" role="switch" aria-label="自动检查更新"
            aria-checked={update?.auto ?? false} disabled={locked}
            onClick={() => send(update?.auto ? 'autoOff' : 'autoOn')}>
            <Icon name="auto" />
            <span className="about-item-title">自动检查更新
              <span className="about-detail">打开时检查，每 24 小时最多一次</span>
            </span>
            <span className="pill-switch shrink-0" aria-hidden="true" />
          </button>
          <button className="about-item" disabled={locked} onClick={() => send('history')}>
            <Icon name="history" /><span className="about-item-title">更新历史</span>
            <Icon name="link" className="muted" />
          </button>
        </section>
        <section className="card about-group" aria-label="版本与设备">
          <div className="about-item">
            <Icon name="code" /><span className="about-item-title">协议契约</span>
            <span className="about-value font-mono">Contract {snapshot?.contractVersion ?? '—'}</span>
          </div>
          <div className="about-item">
            <Icon name="phone" />
            <span className="about-item-title">系统信息<span className="about-detail">{update?.system ?? '—'}</span></span>
          </div>
        </section>
        <section className="card about-group" aria-label="项目链接">
          {links.map(([action, icon, label, description]) => (
            <button className="about-item" key={action} disabled={locked} onClick={() => send(action)}>
              <Icon name={icon} />
              <span className="about-item-title">
                {label}{description && <span className="about-detail">{description}</span>}
              </span>
              <Icon name="link" className="muted" />
            </button>
          ))}
        </section>
      </main>
      {!idle && snapshot?.local.backgroundRunning && <StopDock snapshot={snapshot} />}
    </>
  );
}
