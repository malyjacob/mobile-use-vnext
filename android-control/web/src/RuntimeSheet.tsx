import { useLayoutEffect, useRef } from 'react';
import type { Snapshot } from './bridge/types';
import { displaySummary } from './ui';

type Row = [label: string, value: string | number | null | undefined];

function Group({ title, rows, empty = '无' }: { title: string; rows: Row[]; empty?: string }) {
  return (
    <section className="sheet-group">
      <h3 className="muted font-semibold">{title}</h3>
      <dl>
        {rows.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value ?? empty}</dd></div>)}
      </dl>
    </section>
  );
}

function yesNo(value?: boolean) {
  return value === undefined ? '未知' : value ? '是' : '否';
}

export function RuntimeSheet({ snapshot, close, toast }: { snapshot?: Snapshot; close(): void; toast: string }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const closeButton = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    const trigger = document.activeElement;
    const element = dialog.current!;
    element.showModal();
    closeButton.current?.focus();
    return () => {
      element.close();
      if (trigger instanceof HTMLElement && trigger.isConnected) trigger.focus();
    };
  }, []);

  const { connection, local, mode } = snapshot ?? {};
  const control = connection?.fresh ? snapshot?.control : undefined;
  const { session, work, availability, cleanup } = control ?? {};
  const primary = mode?.selected === 'primary';
  const display = primary ? mode.primaryDisplay : mode?.display;

  return (
    <dialog ref={dialog} className="sheet-overlay" aria-labelledby="runtime-heading"
      onCancel={event => { event.preventDefault(); close(); }}>
      <button className="sheet-scrim" tabIndex={-1} onClick={close} aria-label="关闭运行详情" />
      <div className="sheet">
        <header className="sheet-header">
          <span className="sheet-handle" aria-hidden="true" />
          <div className="flex items-center justify-between gap-2">
            <h2 id="runtime-heading" className="text-sm font-semibold">运行详情</h2>
            <div className="flex gap-2">
              <button className="small-action" onClick={() => window.ControlNative?.copyRuntimeSummary()}>复制摘要</button>
              <button className="small-action close-action" ref={closeButton} onClick={close}>关闭</button>
            </div>
          </div>
        </header>
        <div className="app-scroll sheet-content">
          <Group title="连接与版本" rows={[
            ['连接状态', connection?.title ?? '未知'],
            ['连接说明', connection?.detail],
            ['上次同步', connection?.fresh ? `${connection.ageSec} 秒前` : '未知'],
            ['App 版本', snapshot?.appVersion ?? '未知'],
            ['共同契约', snapshot?.contractVersion ?? '未知'],
            ['服务实例 ID', connection?.serviceInstanceId?.slice(0, 12)],
            ['停止同步', local ? `${local.stopPending ? '待同步' : '已同步'} · seq ${local.stopSeq}` : '未知'],
            ['停止错误', local?.stopError],
          ]} />
          <Group title="会话与当前工作" empty={control ? '无' : '未知'} rows={[
            ['可用性', availability?.label ?? '未知'],
            ['可用性原因', availability?.reason],
            ['当前会话', session?.stateLabel ?? '未知'],
            ['会话来源', session?.origin],
            ['Agent', session?.agent],
            ['会话模式', session?.modeLabel],
            ['开始时间', session?.startedAt],
            ['有效期', session?.expiresAt],
            ['结束时间', session?.endedAt],
            ['结束原因', session?.reasonLabel ?? '未知'],
            ['设备操作', work?.kindLabel ?? '未知'],
            ['操作 ID', work?.operationId],
            ['应用操作', work?.appKindLabel ?? '未知'],
            ['当前阶段', work?.phaseLabel ?? '未知'],
            ['历史会话', control?.lastEndedSessionSummary],
            ['历史工作', control?.lastObservedWorkSummary],
          ]} />
          <Group title="屏幕描述" rows={[
            ['所选模式', mode?.selectedLabel ?? '未知'],
            ['显示参数', display && displaySummary(display, primary)],
            ['旋转', display && `${display.rotation * 90}°`],
            ['代次 (gen)', display?.generation],
            ['屏幕错误', mode?.displayError],
          ]} />
          <Group title="资源清理与本机能力" rows={[
            ['清理总态', cleanup?.stateLabel ?? (control ? '无' : '未知')],
            ['执行链', cleanup?.execution || '未知'],
            ['任务', cleanup?.tasks || '未知'],
            ['最近任务', cleanup?.recents || '未知'],
            ['显示', cleanup?.display || '未知'],
            ['清理未确认', yesNo(local?.cleanupUnconfirmed)],
            ['后台运行', yesNo(local?.backgroundRunning)],
            ['通知授权', yesNo(local?.notificationPermissionGranted)],
            ['控制通知', yesNo(local?.controlNotificationsEnabled)],
            ['消息通知', yesNo(local?.messageNotificationsEnabled)],
            ['停止入口就绪', yesNo(local?.stopReady)],
            ['悬浮窗授权', yesNo(local?.overlayGranted)],
            ['悬浮窗就绪', yesNo(local?.overlayReady)],
            ['悬浮窗可见', yesNo(local?.overlayVisible)],
            ['悬浮窗问题', local?.overlayIssue],
          ]} />
        </div>
      </div>
      <div role="status" className="toast" data-visible={Boolean(toast)}>{toast}</div>
    </dialog>
  );
}
