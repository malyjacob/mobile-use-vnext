import { useLayoutEffect, useRef } from 'react';
import type { Snapshot, UpdateView } from './bridge/types';
import { Icon } from './ui';

export type PromptAction = 'download' | 'later' | 'skip' | 'install' | 'release';

// 只用于界面撤下迟到的提示。真正的展示时机由原生决定，安装前仍需引擎预留。
export function updateIdle(snapshot?: Snapshot) {
  return snapshot && snapshot.local.backgroundRunning && !snapshot.local.stopPending
    && !snapshot.selfDeploy.rotating && snapshot.connection.connected && snapshot.connection.fresh
    && (snapshot.statusKind === 'standby' || snapshot.statusKind === 'ended')
    && snapshot.control.availability?.state === 'ready' && !snapshot.control.work
    && (!snapshot.control.session || snapshot.control.session.state === 'ended');
}

export function fileSize(bytes?: number) {
  if (!bytes || bytes < 0) return '';
  return bytes < 1024 * 1024 ? `${Math.ceil(bytes / 1024)} KB` : `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

interface UpdateDialogProps {
  update: UpdateView;
  snapshot: Snapshot;
  respond(action: PromptAction): void;
}

export function UpdateDialog({ update, snapshot, respond }: UpdateDialogProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const ready = update.stage === 'ready';
  const needsPermission = ready && update.needsPermission === true;
  const size = fileSize(update.bytes);
  const contractChanged = update.contract && snapshot.contractVersion &&
    String(update.contract) !== snapshot.contractVersion;

  useLayoutEffect(() => {
    const element = dialog.current!;
    const trigger = document.activeElement;
    element.showModal();
    heading.current?.focus({ preventScroll: true });
    return () => {
      element.close();
      if (trigger instanceof HTMLElement && trigger.isConnected) trigger.focus({ preventScroll: true });
    };
  }, []);

  return (
    <dialog ref={dialog} className="update-dialog" aria-labelledby="update-heading"
      onCancel={event => { event.preventDefault(); respond('later'); }}
      onClick={event => { if (event.target === event.currentTarget) respond('later'); }}>
      <div className="update-panel">
        <div className="update-description" tabIndex={0} role="region" aria-label="版本详情">
          <div className="flex items-center gap-2.5">
            <span className="update-icon"><Icon name={ready ? 'verified' : 'download'} /></span>
            <div className="min-w-0">
              <h2 id="update-heading" ref={heading} tabIndex={-1} className="font-semibold text-base">
                {ready ? '新版本已下载' : '发现新版本'}
              </h2>
              <p className="update-meta">
                {[update.date, size].filter(Boolean).join(' · ')}
              </p>
            </div>
          </div>
          <div className="update-versions font-mono">
            <span>v{snapshot.appVersion}</span>
            <span aria-hidden="true">→</span>
            <strong className="blue-ink">v{update.version}</strong>
          </div>
          {contractChanged && (
            <p className="update-warning">
              <Icon name="warning" />
              <span>契约 {snapshot.contractVersion} → {update.contract}，请同步升级客户端。</span>
            </p>
          )}
          {needsPermission && <p className="update-hint mb-2">
            首次安装更新需要在系统设置中允许此来源安装应用。返回后请再次确认安装。
          </p>}
          {ready && <p className="update-hint">
            安装会暂时断开 Agent 连接，保留配对和本地数据。安装后请重新打开控制 App。
          </p>}
          {update.summary && <p className="update-summary">{update.summary}</p>}
          <button className="update-link" onClick={() => respond('release')}>
            查看完整更新说明 <Icon name="link" />
          </button>
          {!ready && <p className="update-hint">
            使用当前网络下载，可能消耗移动流量。下载完成后，会在控制 App 空闲时提醒安装。
          </p>}
        </div>
        <div className="update-actions">
          <button className="btn solid-primary block" onClick={() => respond(ready ? 'install' : 'download')}>
            {needsPermission ? '前往授权' : ready ? '立即安装' : size ? `后台下载 · ${size}` : '后台下载'}
          </button>
          <div className="update-options">
            {!ready && <button onClick={() => respond('skip')}>跳过此版本</button>}
            <button onClick={() => respond('later')}>{ready ? '稍后安装' : '稍后提醒'}</button>
          </div>
        </div>
      </div>
    </dialog>
  );
}
