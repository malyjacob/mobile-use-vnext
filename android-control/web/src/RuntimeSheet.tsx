import { useLayoutEffect, useRef } from 'react';
import type { SelfDeployRole, Snapshot } from './bridge/types';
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

function roleSummary(role: SelfDeployRole | undefined, published: boolean) {
  if (!role || !published) return '状态未知';
  const parts = [role.stateLabel ?? '状态未知'];
  if (role.retries > 0) parts.push(`重试 ${role.retries}`);
  if (role.faultLabel) parts.push(role.faultLabel);
  return parts.join(' · ');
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
  const { session, work, lastWork, availability, cleanup } = control ?? {};
  const lastWorkDetail = lastWork?.detailLabel === lastWork?.statusLabel ? null : lastWork?.detailLabel;
  const lastWorkParams = lastWork ? [
    lastWork.textLen != null ? (lastWork.textLen === 0 ? '清空内容' : `输入 ${lastWork.textLen} 字`) : null,
    lastWork.autoSubmit === true ? '自动提交' : lastWork.autoSubmit === false ? '不提交' : null,
    lastWork.commandLen != null ? `命令 ${lastWork.commandLen} 字符` : null,
    lastWork.timeoutSec != null ? `最多 ${lastWork.timeoutSec} 秒` : null,
    lastWork.count != null ? `${lastWork.count} 个窗口` : null,
    lastWork.withImage === true ? '含截图' : null,
  ].filter(Boolean).join(' · ') || null : null;
  const primary = mode?.selected === 'primary';
  const display = primary ? mode.primaryDisplay : mode?.display;
  const running = local?.backgroundRunning === true;
  const deploy = snapshot?.selfDeploy;
  const published = Boolean(snapshot && running && deploy?.published);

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
              <button className="btn subtle" onClick={() => window.ControlNative?.copyRuntimeSummary()}>复制摘要</button>
              <button className="btn subtle" onClick={() => window.ControlNative?.exportLogs()}>导出日志</button>
              <button className="btn subtle" ref={closeButton} onClick={close}>关闭</button>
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
            ['操作阶段', work?.phase],
            ['动作', work?.action],
            ['目标', work?.target],
            ['最近操作', lastWork?.summary],
            ['最近操作状态', [lastWork?.statusLabel, lastWorkDetail].filter(Boolean).join(' · ') || null],
            ['最近操作参数', lastWorkParams],
            ['最近动作', [lastWork?.action, lastWork?.targetRoleLabel].filter(Boolean).join(' · ') || null],
            ['最近操作目标', lastWork?.target],
            ['最近操作 ID', lastWork?.operationId],
            ['最近操作结束时间', lastWork?.finishedAt],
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
          <Group title="自部署与组件状态" rows={[
            ['后台监督', !snapshot ? '未知' : !running ? '后台未运行' : !published ? '未发布' : deploy!.configReady ? '已发布 · 配置就绪' : '已发布 · 配置准备中'],
            ['Shizuku', !snapshot ? '未知' : !published ? 'Shizuku 状态未知' : (deploy!.shizuku.stateLabel ?? '未知')],
            ['接入模式', published ? (deploy!.shizuku.modeLabel ?? '未知') : '未知'],
            ['UserService', !snapshot || !published ? '未知' : (deploy!.shizuku.userService ? '已连接' : '未连接')],
            ['本地桥接', !snapshot ? '未知' : !published ? '桥接状态未知' : (deploy!.shizuku.bridgeLabel ?? '未知')],
            ['本机服务', !snapshot ? '未知' : roleSummary(deploy?.service, published)],
            ['HTTP-MCP', !snapshot ? '未知' : roleSummary(deploy?.mcp, published)],
            ['密钥状态', !snapshot ? '未知' : !published ? '未就绪' : deploy!.rotating ? '重置中' : deploy!.configReady ? '已就绪' : '配置准备中'],
            ['监督故障', !snapshot || !published ? null : (deploy!.faultLabel ?? null)],
          ]} />
        </div>
      </div>
      <div role="status" className="toast" data-visible={Boolean(toast)}>{toast}</div>
    </dialog>
  );
}
