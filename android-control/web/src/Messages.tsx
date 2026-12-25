import { useState } from 'react';
import type { MessageDetail, MessagesPayload, Snapshot } from './bridge/types';
import { Icon, settingActions, shortTime } from './ui';

interface MessagePageProps {
  messageId?: string;
  detail?: MessageDetail;
  payload?: MessagesPayload;
  counts?: Snapshot['messages'];
  local?: Snapshot['local'];
  back(): boolean;
  openDetail(id: string): void;
}

export function MessagePage({ messageId, detail, payload, counts, local, back, openDetail }: MessagePageProps) {
  const [onlyUnread, setOnlyUnread] = useState(false);
  const unread = counts?.unread ?? 0;
  const total = counts?.total ?? 0;
  const items = total === 0 ? [] : (payload?.items ?? []).filter(message => !onlyUnread || !message.read);
  const currentDetail = detail?.id === messageId ? detail : undefined;
  const fetchingList = !payload || Boolean(counts && payload.revision < counts.revision);

  return (
    <>
      <header className="message-header">
        <div className="flex items-center gap-1.5">
          <button className="btn icon-only" onClick={back} aria-label="返回"><Icon name="left" /></button>
          <h1 className="text-base font-semibold">{messageId ? '消息详情' : 'Agent 消息'}</h1>
        </div>
        {messageId ? (
          <button className="btn subtle" disabled={!currentDetail || currentDetail.missing}
            onClick={() => window.ControlNative?.copyMessage(messageId)}>复制全文</button>
        ) : (
          <button className="btn subtle" disabled={unread === 0}
            onClick={() => window.ControlNative?.markAllRead()}>全部已读</button>
        )}
      </header>
      {messageId ? (
        <main className="app-scroll detail-content" aria-busy={!currentDetail}>
          {!currentDetail ? <p className="empty-state">正在读取消息…</p> : currentDetail.missing ? (
            <div className="empty-state">
              <p className="font-semibold">消息已不存在</p>
              <button className="btn subtle mt-3" onClick={back}>返回消息列表</button>
            </div>
          ) : (
            <>
              <dl className="detail-meta">
                <div><dt>消息 ID</dt><dd className="font-mono">{currentDetail.id} (seq {currentDetail.seq})</dd></div>
                <div><dt>创建时间</dt><dd>{currentDetail.createdAt ?? '未知'}</dd></div>
                <div><dt>本机收到</dt><dd>{currentDetail.receivedAt ?? '未知'}</dd></div>
              </dl>
              <article className="card detail-card" aria-label="消息内容">
                {currentDetail.title.trim() !== '' && (
                  <h2 className="detail-title">{currentDetail.title}</h2>
                )}
                <div className="detail-body whitespace-pre-wrap select-text">{currentDetail.message}</div>
              </article>
            </>
          )}
        </main>
      ) : (
        <>
          <div className="message-tools">
            <button className="card banner-setting" role="switch" aria-label="消息弹窗"
              aria-checked={local?.messageBannerEnabled ?? false} disabled={!local}
              onClick={() => window.ControlNative?.setMessageBannerEnabled(!local?.messageBannerEnabled)}>
              <span><strong>消息弹窗</strong>
                <span className="muted block text-xs mt-1">{!local ? '正在读取设置…'
                  : !local.messageBannerEnabled ? '已关闭，仍可在消息列表查看全文'
                  : !local.overlayGranted ? '需授予悬浮窗权限才能显示消息摘要'
                  : '在屏幕顶部显示摘要，8 秒后自动消失'}</span>
              </span>
              <span className="pill-switch shrink-0" aria-hidden="true" />
            </button>
            <div className="segments" role="group" aria-label="筛选消息">
              <button aria-pressed={!onlyUnread} onClick={() => setOnlyUnread(false)}>全部（{total}）</button>
              <button aria-pressed={onlyUnread} onClick={() => setOnlyUnread(true)}>未读（{unread}）</button>
            </div>
            {local?.messageNotificationsEnabled === false && (
              <div className="channel-notice tone-amber">
                <span>“Agent 消息”系统通知频道已关闭</span>
                <button className="shrink-0 font-semibold underline" onClick={settingActions().message}>去开启</button>
              </div>
            )}
          </div>
          <main className="app-scroll message-list" aria-busy={fetchingList}>
            {items.length > 0 ? items.map(message => (
              <button className={`card message-row ${message.read ? '' : 'unread'}`} key={message.id}
                onClick={() => openDetail(message.id)}>
                <span className="flex flex-wrap items-center gap-2 muted text-[0.6875rem]">
                  <i className="message-dot" aria-hidden="true" />
                  <span className="font-mono">{message.id}</span>
                  <span>{message.read ? '已读' : '未读'}</span>
                  <span className="ml-auto">{shortTime(message.createdAt)}</span>
                </span>
                <span className="message-title">{message.title.trim() || 'Agent 消息'}</span>
                <span className="message-snippet">{message.snippet}</span>
              </button>
            )) : (
              <div className="empty-state">
                <span className="empty-icon"><Icon name="message" /></span>
                <p className="font-semibold">{fetchingList && counts?.total !== 0 ? '正在读取消息…'
                  : onlyUnread ? '没有未读消息' : '暂时没有 Agent 消息'}</p>
              </div>
            )}
          </main>
          <footer className="message-footer">消息正文与已读状态仅保存在本机，不会同步给服务或日志</footer>
        </>
      )}
    </>
  );
}
