import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from '../App';
import { presets } from '../bridge/mock';
import type { ControlNative, MessagesPayload, Snapshot, UiEnvironment } from '../bridge/types';

// jsdom does not implement the native dialog top layer.
Object.defineProperties(HTMLDialogElement.prototype, {
  showModal: { value(this: HTMLDialogElement) { this.open = true; } },
  close: { value(this: HTMLDialogElement) { this.open = false; } },
});

const native = {
  pageReady: vi.fn(), requestSnapshot: vi.fn(), startBackground: vi.fn(), requestStop: vi.fn(),
  selectMode: vi.fn(), setPreviewEnabled: vi.fn(), openVirtualDisplayPreview: vi.fn(), setTheme: vi.fn(),
  openControlNotificationSettings: vi.fn(),
  openMessageNotificationSettings: vi.fn(), openOverlaySettings: vi.fn(), requestMessages: vi.fn(),
  requestMessageDetail: vi.fn(), markAllRead: vi.fn(), copyMessage: vi.fn(), copyRuntimeSummary: vi.fn(),
  setCanGoBack: vi.fn(),
} satisfies ControlNative;

const payload: MessagesPayload = {
  revision: 5, unread: 1, total: 2, items: [
    { id: 'M18', seq: 18, createdAt: '2026-11-29T21:29:14Z', receivedAt: null, read: false, snippet: '最新未读摘要' },
    { id: 'M17', seq: 17, createdAt: null, receivedAt: null, read: true, snippet: '另一条已读摘要' },
  ],
};

const config: UiEnvironment = {
  themeMode: 'system', resolvedDark: true, reducedMotion: true, fontScale: 1.25,
  insets: { top: 23, right: 6, bottom: 18, left: 7 },
};

let container: HTMLDivElement;
let root: Root;

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  history.replaceState(null, '', '/');
  vi.clearAllMocks();
  window.ControlNative = native;
  container = document.createElement('div');
  document.body.append(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
  document.documentElement.removeAttribute('class');
  document.documentElement.removeAttribute('style');
  delete window.ControlNative;
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

function render(snapshot?: Snapshot) {
  act(() => root.render(<App />));
  if (snapshot) act(() => window.ControlUI!.snapshot(snapshot));
}

function button(label: string, within: ParentNode = container) {
  const result = [...within.querySelectorAll('button')].find(element =>
    element.getAttribute('aria-label') === label || element.textContent?.startsWith(label));
  if (!result) throw new Error(`找不到按钮 ${label}`);
  return result;
}

function click(label: string, within?: ParentNode) {
  act(() => button(label, within).click());
}

describe('控制状态', () => {
  // 期望值直接取自原生判据：UiSnapshotCodec.statusKind/tone/pulse 与 ControlState.primaryText()。
  const cases = [
    ['bgStopped', 'inactive', '连接中断 · 服务状态未知', 'neutral', false],
    ['stopPending', 'stop_pending', '已阻止本地旧命令 · 停止待同步', 'red', true],
    ['disconnected', 'stale', '连接中断 · 服务状态未知', 'red', false],
    ['recovering', 'recovering', '正在核验当前控制能力', 'amber', false],
    ['permissionAlert', 'blocked', '控制不可用 · 查看原因', 'red', false],
    ['standby', 'standby', '虚拟屏 · 待命', 'neutral', false],
    ['starting', 'starting', 'local-agent · 正在准备', 'blue', true],
    ['ended', 'ended', '上次会话已结束', 'neutral', false],
    ['activeIdle', 'active_idle', 'local-agent · 会话有效，当前无设备操作', 'green', false],
    ['acting', 'working', 'local-agent · 正在操作', 'blue', true],
    ['appOpen', 'working', 'local-agent · app · 打开应用', 'blue', true],
    ['primaryShared', 'working', 'local-agent · 正在观察', 'blue', true],
  ] as const;

  it.each(cases)('渲染场景 %s', (preset, kind, text, tone, pulse) => {
    render(presets[preset]);
    const hero = container.querySelector('.hero')!;
    expect(hero.getAttribute('data-status')).toBe(kind);
    expect(hero.querySelector('h2')?.textContent).toBe(text);
    expect(hero.classList.contains(`tone-${tone}`)).toBe(true);
    expect(Boolean(hero.querySelector('.pulse-ring'))).toBe(pulse);
  });

  it('动画完全由原生 pulse 决定，不按 statusKind 二次收窄', () => {
    // 非脉冲状态只要原生给出 pulse=true 就应动，正在操作给出 false 就不动。
    render({ ...presets.ended, pulse: true });
    expect(container.querySelector('.pulse-ring')).not.toBeNull();
    act(() => window.ControlUI!.snapshot({ ...presets.acting, pulse: false }));
    expect(container.querySelector('.pulse-ring')).toBeNull();
  });

  it.each(['standby', 'disconnected', 'stopPending'] as const)('副文案不重复主文案 %s', preset => {
    // 原生让 overlayProgress() 等于 primaryText() 时，标题下一行不再原样重复标题。
    render(presets[preset]);
    const hero = container.querySelector('.hero')!;
    const title = hero.querySelector('h2')!.textContent!;
    expect(title).toBe(presets[preset].primaryText);
    expect(hero.textContent!.split(title)).toHaveLength(2);
  });

  it('与主文案不同的进度行仍然展示', () => {
    render(presets.acting);
    expect(container.querySelector('.hero')!.textContent).toContain(presets.acting.overlayProgress!);
  });

  it('英雄卡播报区不含每秒变化的新鲜度文本', () => {
    render(presets.standby);
    const hero = container.querySelector('.hero')!;
    expect(hero.getAttribute('aria-live')).toBe('polite');
    expect(hero.querySelector('h2')?.closest('[aria-hidden="true"]')).toBeNull();
    const hidden = [...hero.querySelectorAll('[aria-hidden="true"]')].map(element => element.textContent ?? '');
    expect(hidden.some(text => text.includes('秒前同步'))).toBe(true);
  });

  it('失鲜时控制事实与历史摘要均显示未知', () => {
    render({ ...presets.disconnected, control: presets.acting.control });
    click('运行详情');
    const dialog = container.querySelector('dialog')!;
    expect(dialog.textContent).toContain('会话来源未知');
    expect(dialog.textContent).toContain('历史会话未知');
    expect(dialog.textContent).toContain('清理总态未知');
    expect(dialog.textContent).not.toContain('P14_3');
    expect(container.querySelector('.history-hint')).toBeNull();
  });

  it('只请求原生模式切换，收到新快照才更新选择', () => {
    render(presets.standby);
    click('主屏共享');
    expect(native.selectMode).toHaveBeenCalledExactlyOnceWith('primary');
    expect(container.querySelector('.mode-card.tone-blue')?.getAttribute('aria-pressed')).toBe('true');
    expect(button('主屏共享').getAttribute('aria-pressed')).toBe('false');
    act(() => window.ControlUI!.snapshot(presets.primaryShared));
    expect(button('主屏共享').getAttribute('aria-pressed')).toBe('true');
  });

  it('停止待同步时控件禁用，重试原因留在状态卡', () => {
    render(presets.stopPending);
    click('正在停止，等待服务同步…');
    expect(button('正在停止，等待服务同步…').disabled).toBe(true);
    expect(native.requestStop).not.toHaveBeenCalled();
    expect(container.querySelector('.hero')?.textContent).toContain(presets.stopPending.local.stopError);
    expect(container.querySelector('[aria-label="需要修复"]')).toBeNull();
  });

  it('后台已停但仍 stopPending 时仍可启动后台', () => {
    // 对应 ControlService.onDestroy：backgroundRunning=false 而 stopPending 保留。
    const stopped = {
      ...presets.stopPending,
      connection: { ...presets.stopPending.connection, connected: false, fresh: false, ageSec: -1, title: '后台已结束', detail: '重新启动后台后恢复同步，并默认使用虚拟屏。', serviceInstanceId: null },
      control: { availability: null, session: null, work: null, cleanup: null, lastEndedSessionSummary: null, lastObservedWorkSummary: null },
      local: { ...presets.stopPending.local, backgroundRunning: false, overlayReady: false, stopReady: false },
    };
    render(stopped);
    const dock = button('启动后台服务');
    expect(dock.disabled).toBe(false);
    click('启动后台服务');
    expect(native.startBackground).toHaveBeenCalledTimes(1);
    expect(native.requestStop).not.toHaveBeenCalled();
    const hero = container.querySelector('.hero')!;
    expect(hero.querySelector('h2')?.textContent).toContain('停止待同步');
    expect(hero.textContent).toContain('序号 6');
    click('运行详情');
    expect(container.querySelector('dialog')!.textContent).toContain('待同步 · seq 6');
  });

  it('运行和未运行时分别调用停止和启动', () => {
    render(presets.standby);
    click('停止操作');
    expect(native.requestStop).toHaveBeenCalledTimes(1);
    act(() => window.ControlUI!.snapshot(presets.bgStopped));
    click('启动后台服务');
    expect(native.startBackground).toHaveBeenCalledTimes(1);
  });
});

describe('虚拟屏实时预览', () => {
  function card() {
    return container.querySelector('[aria-label="虚拟屏实时预览"]') as HTMLElement;
  }
  function entry() {
    return card().querySelector('.preview-entry-main') as HTMLButtonElement;
  }
  function pill() {
    return card().querySelector('[role="switch"]') as HTMLButtonElement;
  }

  it('开关只提交预览开关，不触发进入预览页', () => {
    render(presets.standby);
    expect(card().getAttribute('aria-label')).toBe('虚拟屏实时预览');
    expect(pill().getAttribute('aria-label')).toBe('开启虚拟屏实时预览');
    expect(pill().getAttribute('aria-checked')).toBe('true');
    act(() => pill().click());
    expect(native.setPreviewEnabled).toHaveBeenCalledExactlyOnceWith(false);
    expect(native.openVirtualDisplayPreview).not.toHaveBeenCalled();
    act(() => window.ControlUI!.snapshot({ ...presets.standby, local: { ...presets.standby.local, previewEnabled: false } }));
    expect(pill().getAttribute('aria-checked')).toBe('false');
    act(() => pill().click());
    expect(native.setPreviewEnabled).toHaveBeenLastCalledWith(true);
    expect(native.openVirtualDisplayPreview).not.toHaveBeenCalled();
  });

  it('可进入时点击卡片主体打开原生预览页', () => {
    render(presets.standby);
    expect(card().textContent).toContain('点击进入全屏实时监控（只读）');
    expect(entry().disabled).toBe(false);
    act(() => entry().click());
    expect(native.openVirtualDisplayPreview).toHaveBeenCalledTimes(1);
    expect(native.setPreviewEnabled).not.toHaveBeenCalled();
  });

  it('开关关闭、主屏共享、虚拟屏未建时禁用并解释', () => {
    const cases = [
      [{ ...presets.standby, local: { ...presets.standby.local, previewEnabled: false } },
        '开关已关闭；开启后可在悬浮小窗或全屏页实时查看虚拟屏'],
      [presets.primaryShared, '主屏共享模式无需虚拟屏预览'],
      [{ ...presets.standby,
        mode: { ...presets.standby.mode, selected: 'primary', selectedLabel: '主屏共享' } },
        '主屏共享模式无需虚拟屏预览'],
      [{ ...presets.standby, mode: { ...presets.standby.mode, display: null } },
        '虚拟屏尚未创建；Agent 启动会话后即可预览'],
    ] as const;
    render(presets.standby);
    for (const [snapshot, copy] of cases) {
      act(() => window.ControlUI!.snapshot(snapshot));
      expect(card().textContent).toContain(copy);
      expect(entry().disabled).toBe(true);
      act(() => entry().click());
      expect(native.openVirtualDisplayPreview).not.toHaveBeenCalled();
    }
  });

  it('预览卡片与开关区域不出现“已记住”文案', () => {
    render(presets.standby);
    expect(card().textContent).not.toContain('已记住');
    expect(card().querySelector('.preview-switch-zone')?.textContent).not.toContain('已记住');
    act(() => window.ControlUI!.snapshot({ ...presets.standby, local: { ...presets.standby.local, previewEnabled: false } }));
    expect(card().textContent).not.toContain('已记住');
  });
});

describe('异常优先', () => {
  const base = presets.standby;
  const cases = [
    [{ ...base, local: { ...base.local, controlNotificationsEnabled: false } }, '去授权通知', native.openControlNotificationSettings],
    [{ ...base, local: { ...base.local, overlayGranted: false } }, '开启悬浮窗', native.openOverlaySettings],
    [presets.displayError, '查看详情', undefined],
  ] as const;

  it('正常时完全省略修复区域，默认折叠系统设置', () => {
    render(base);
    expect(container.querySelector('[aria-label="需要修复"]')).toBeNull();
    expect(container.querySelectorAll('.readiness-chip')).toHaveLength(4);
    expect(container.querySelector('#readiness-settings')).toBeNull();
    click('系统就绪');
    expect(container.querySelectorAll('#readiness-settings button')).toHaveLength(3);
  });

  it.each(cases)('单项异常只显示对应修复按钮 %#', (snapshot, label, action) => {
    render(snapshot);
    const banners = container.querySelector('[aria-label="需要修复"]')!;
    expect([...banners.querySelectorAll('button')].map(element => element.textContent)).toEqual([label]);
    click(label, banners);
    if (action) expect(action).toHaveBeenCalledTimes(1);
    else expect(container.querySelector('dialog[open]')).not.toBeNull();
  });
});

describe('桥接与路由', () => {
  it('首帧已注册回调，摘要按 revision 去重，并兼容先到的列表和配置', () => {
    native.pageReady.mockImplementationOnce(() => {
      expect(window.ControlUI).toBeDefined();
      expect(native.requestSnapshot).toHaveBeenCalledTimes(1);
      window.ControlUI!.messages(payload);
      window.ControlUI!.config(config);
    });
    render();
    expect(native.pageReady).toHaveBeenCalledTimes(1);
    expect(native.requestSnapshot).toHaveBeenCalledTimes(1);
    expect(native.requestMessages).toHaveBeenCalledTimes(1);
    expect(button('Agent 消息').textContent).toContain('未读 1');
    expect(button('Agent 消息').textContent).toContain('21:29 · 最新未读摘要');
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    act(() => window.ControlUI!.snapshot(presets.standby));
    expect(native.requestMessages).toHaveBeenCalledTimes(2);
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    act(() => window.ControlUI!.snapshot(presets.acting));
    expect(native.requestMessages).toHaveBeenCalledTimes(2);
    act(() => window.ControlUI!.snapshot({ ...presets.acting, messages: { ...payload, revision: 6 } }));
    expect(native.requestMessages).toHaveBeenCalledTimes(3);
  });

  it('页面重新可见时主动补取快照，隐藏时不请求', () => {
    render(presets.standby);
    expect(native.requestSnapshot).toHaveBeenCalledTimes(1);
    act(() => { document.dispatchEvent(new Event('visibilitychange')); });
    expect(native.requestSnapshot).toHaveBeenCalledTimes(2);
    const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    act(() => { document.dispatchEvent(new Event('visibilitychange')); });
    expect(native.requestSnapshot).toHaveBeenCalledTimes(2);
    visibility.mockReturnValue('visible');
    act(() => { document.dispatchEvent(new Event('visibilitychange')); });
    expect(native.requestSnapshot).toHaveBeenCalledTimes(3);
  });

  it('应用安全区和系统动效设置，主题先本地更新再以原生配置为准', () => {
    render(presets.standby);
    act(() => window.ControlUI!.config(config));
    const html = document.documentElement;
    expect(html.classList.contains('dark')).toBe(true);
    expect(html.classList.contains('reduce-motion')).toBe(true);
    expect(html.style.getPropertyValue('--inset-top')).toBe('23px');
    expect(html.style.getPropertyValue('--inset-bottom')).toBe('18px');
    expect(html.style.getPropertyValue('--font-scale')).toBe('1.25');
    click('切换界面主题，当前自动');
    expect(native.setTheme).toHaveBeenCalledExactlyOnceWith('light');
    expect(html.classList.contains('dark')).toBe(false);
    act(() => window.ControlUI!.config({ ...config, themeMode: 'light', resolvedDark: true }));
    expect(html.classList.contains('dark')).toBe(true);
  });

  it('抽屉透传原生清理标签，空标签显示未知', () => {
    const { cleanup } = presets.stopPending.control;
    render({ ...presets.stopPending, control: { ...presets.stopPending.control,
      cleanup: { ...cleanup!, tasks: '保留原生标签', display: '' } } });
    click('运行详情');
    const dialog = container.querySelector('dialog')!;
    expect(dialog.textContent).toContain('执行链待确认');
    expect(dialog.textContent).toContain('任务保留原生标签');
    expect(dialog.textContent).toContain('显示未知');
  });

  it('抽屉渲染受控中文操作标签，不泄露协议枚举', () => {
    const work = presets.acting.control.work!;
    render(presets.acting);
    click('运行详情');
    const dialog = container.querySelector('dialog')!;
    const row = [...dialog.querySelectorAll('dl > div')]
      .find(element => element.querySelector('dt')?.textContent === '设备操作')!;
    expect(row.querySelector('dd')?.textContent).toBe('正在操作');
    expect(row.textContent).not.toContain('act');
    expect(dialog.textContent).not.toContain(work.kind);
  });

  it('原生尚未提供操作标签时显示未知', () => {
    // 原生 kindLabel 接线前会推送缺字段的 work；前端不得回落到 kind 枚举。
    const work = { ...presets.acting.control.work, kindLabel: undefined } as unknown as NonNullable<Snapshot['control']['work']>;
    render({ ...presets.acting, control: { ...presets.acting.control, work } });
    click('运行详情');
    const dialog = container.querySelector('dialog')!;
    const row = [...dialog.querySelectorAll('dl > div')]
      .find(element => element.querySelector('dt')?.textContent === '设备操作')!;
    expect(row.querySelector('dd')?.textContent).toBe('未知');
    expect(row.textContent).not.toContain('act');
  });

  it('Android 返回优先关闭抽屉并恢复焦点与返回能力', () => {
    render(presets.standby);
    const trigger = button('运行详情');
    trigger.focus();
    click('运行详情');
    expect(container.querySelector('dialog[open]')).not.toBeNull();
    expect(native.setCanGoBack).toHaveBeenLastCalledWith(true);
    click('复制摘要');
    expect(native.copyRuntimeSummary).toHaveBeenCalledTimes(1);
    act(() => { expect(window.ControlUI!.back()).toBe(true); });
    expect(container.querySelector('dialog')).toBeNull();
    expect(native.setCanGoBack).toHaveBeenLastCalledWith(false);
    expect(document.activeElement).toBe(trigger);
    expect(window.ControlUI!.back()).toBe(false);
  });

  it('重复深链幂等，按顺序返回列表与首页', async () => {
    render(presets.standby);
    const push = vi.spyOn(history, 'pushState');
    act(() => {
      window.ControlUI!.navigate('/messages/M18');
      window.ControlUI!.navigate('/messages/M18');
      window.ControlUI!.navigate('/messages/invalid');
    });
    expect(location.pathname).toBe('/messages/M18');
    expect(push).toHaveBeenCalledTimes(2);
    expect(native.requestMessageDetail).toHaveBeenCalledExactlyOnceWith('M18');
    for (const path of ['/messages', '/']) {
      await act(async () => {
        const done = new Promise(resolve => window.addEventListener('popstate', resolve, { once: true }));
        expect(window.ControlUI!.back()).toBe(true);
        await done;
      });
      expect(location.pathname).toBe(path);
    }
    expect(native.setCanGoBack).toHaveBeenLastCalledWith(false);
  });
});

describe('消息中心', () => {
  it('首页角标、列表摘要和未读过滤共用列表数据', () => {
    render({ ...presets.standby, messages: payload });
    act(() => window.ControlUI!.messages(payload));
    expect(button('Agent 消息').textContent).toContain('未读 1');
    click('Agent 消息');
    expect(container.querySelectorAll('.message-row')).toHaveLength(2);
    expect(container.querySelector('.message-row.unread .message-snippet')?.textContent).toBe('最新未读摘要');
    expect(container.querySelector('.message-row.unread .message-dot')).not.toBeNull();
    expect(native.requestMessageDetail).not.toHaveBeenCalled();
    click('未读（1）');
    expect(container.querySelectorAll('.message-row')).toHaveLength(1);
    expect(container.textContent).not.toContain('另一条已读摘要');
    click('全部（2）');
    expect(container.textContent).toContain('另一条已读摘要');
    click('全部已读');
    expect(native.markAllRead).toHaveBeenCalledTimes(1);
    act(() => window.ControlUI!.messages({ ...payload, unread: 0, revision: 6, items: payload.items.map(item => ({ ...item, read: true })) }));
    expect(button('全部已读').disabled).toBe(true);
  });

  it('自动刷新列表摘要，忽略更旧的列表回调', () => {
    history.replaceState(null, '', '/messages');
    render({ ...presets.standby, messages: payload });
    expect(native.requestMessages).toHaveBeenCalledTimes(2);
    act(() => window.ControlUI!.snapshot({ ...presets.standby, messages: { ...payload, revision: 6 } }));
    expect(native.requestMessages).toHaveBeenCalledTimes(3);
    act(() => {
      window.ControlUI!.messages({ revision: 6, total: 0, unread: 0, items: [] });
      window.ControlUI!.messages(payload);
    });
    expect(container.textContent).toContain('暂时没有 Agent 消息');
    expect(container.querySelector('.message-row')).toBeNull();
  });

  it('详情正文保留原文为文本节点，复制交给原生，并支持已淘汰消息', () => {
    history.replaceState(null, '', '/messages/M18');
    render(presets.standby);
    expect(native.requestMessageDetail).toHaveBeenCalledExactlyOnceWith('M18');
    const text = '<script>bad()</script>\n<b>保留原文</b>';
    const { id, seq, createdAt, receivedAt } = payload.items[0];
    act(() => window.ControlUI!.messageDetail({ missing: false, id, seq, createdAt, receivedAt, read: true, text }));
    const body = container.querySelector('.detail-body')!;
    expect(container.querySelector('script')).toBeNull();
    expect(body.textContent).toBe(text);
    expect(body.firstChild?.nodeType).toBe(Node.TEXT_NODE);
    expect(body.innerHTML).toContain('&lt;script&gt;');
    expect(body.innerHTML).not.toContain('<b>');
    click('复制全文');
    expect(native.copyMessage).toHaveBeenCalledExactlyOnceWith('M18');
    act(() => window.ControlUI!.messageDetail({ missing: true, id: 'M17' }));
    expect(container.querySelector('.detail-body')).not.toBeNull();
    act(() => window.ControlUI!.messageDetail({ missing: true, id: 'M18' }));
    expect(container.textContent).toContain('消息已不存在');
    click('返回消息列表');
    expect(location.pathname).toBe('/messages');
  });
});
