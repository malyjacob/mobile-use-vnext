import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from '../App';
import { installMock, presets } from '../bridge/mock';
import type { ControlNative, MessagesPayload, Snapshot, UiEnvironment, UpdateView } from '../bridge/types';

// jsdom does not implement the native dialog top layer.
Object.defineProperties(HTMLDialogElement.prototype, {
  showModal: { value(this: HTMLDialogElement) { this.open = true; } },
  close: { value(this: HTMLDialogElement) { this.open = false; } },
});

const native = {
  pageReady: vi.fn(), requestSnapshot: vi.fn(), startBackground: vi.fn(), requestStop: vi.fn(),
  shutdownBackground: vi.fn(), retrySelfDeploy: vi.fn(), requestShizukuPermission: vi.fn(),
  requestAccessToken: vi.fn(), copyAccessToken: vi.fn(),
  cancelAccessTokenRequest: vi.fn(), rotateAccessToken: vi.fn(),
  copyMcpUrl: vi.fn(), copyHttpUrl: vi.fn(),
  selectMode: vi.fn(), setMessageBannerEnabled: vi.fn(), setPreviewEnabled: vi.fn(), openVirtualDisplayPreview: vi.fn(), setTheme: vi.fn(),
  openControlNotificationSettings: vi.fn(),
  openMessageNotificationSettings: vi.fn(), openOverlaySettings: vi.fn(), requestMessages: vi.fn(),
  requestMessageDetail: vi.fn(), markAllRead: vi.fn(), copyMessage: vi.fn(), copyRuntimeSummary: vi.fn(),
  exportLogs: vi.fn(), setCanGoBack: vi.fn(), updatePage: vi.fn(), updateAction: vi.fn(),
} satisfies ControlNative;

const payload: MessagesPayload = {
  revision: 5, unread: 1, total: 2, items: [
    { id: 'M18', seq: 18, title: '最新未读标题', createdAt: '2026-11-29T21:29:14Z', receivedAt: null, read: false, snippet: '最新未读摘要' },
    { id: 'M17', seq: 17, title: '', createdAt: null, receivedAt: null, read: true, snippet: '另一条已读摘要' },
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
  const cases = [
    ['bgStopped', 'inactive', '后台服务未启动', 'neutral', false],
    ['stopPending', 'stop_pending', '正在停止 Agent 操作', 'red', true],
    ['disconnected', 'stale', '服务连接中断', 'red', false],
    ['recovering', 'recovering', '正在恢复服务状态', 'amber', false],
    ['permissionAlert', 'blocked', '暂时无法控制设备', 'red', false],
    ['standby', 'standby', '虚拟屏 · 待命', 'neutral', false],
    ['starting', 'starting', '正在准备虚拟屏', 'blue', true],
    ['ended', 'ended', 'Agent 会话已结束', 'neutral', false],
    ['activeIdle', 'active_idle', 'Agent 运行中 · 等待下一步', 'green', false],
    ['acting', 'working', '正在点击「发送」', 'blue', true],
    ['appOpen', 'working', '正在打开 微信', 'blue', true],
    ['primaryShared', 'working', '正在观察当前界面', 'blue', true],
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
    render(presets[preset]);
    const hero = container.querySelector('.hero')!;
    const title = hero.querySelector('h2')!.textContent!;
    expect(title).toBe(presets[preset].primaryText);
    expect(hero.textContent!.split(title)).toHaveLength(2);
  });

  it('待命状态省略同步回执与副文案', () => {
    render(presets.standby);
    const hero = container.querySelector('.hero')!;
    expect(hero.querySelector('p')).toBeNull();
    expect(hero.textContent).not.toContain('控制同步已确认');
    expect(hero.textContent).not.toContain('来源 P');
  });

  it('执行中展示具体动作和原生副文案', () => {
    render(presets.acting);
    const hero = container.querySelector('.hero')!;
    expect(hero.querySelector('h2')?.textContent).toBe('正在点击「发送」');
    expect(hero.querySelector('p')?.textContent).toBe('正在确认目标');
    expect(hero.textContent).not.toContain(presets.acting.overlayProgress!);
    expect(hero.textContent).not.toContain(presets.acting.connection.detail!);
    expect(hero.querySelector('.hero-last-work')).toBeNull();
  });

  it.each(['acting', 'activeIdle', 'ended'] as const)('状态卡省略原始会话来源和 UTC 截止时间 %s', preset => {
    const snapshot = presets[preset];
    render(snapshot);
    const { origin, expiresAt } = snapshot.control.session!;
    const hero = container.querySelector('.hero')!;
    expect(hero.textContent).not.toContain(origin!);
    expect(hero.textContent).not.toContain(expiresAt!);
  });

  it('等待下一步时展示刚刚完成的操作，点击打开详情', () => {
    render(presets.activeIdle);
    const hero = container.querySelector('.hero')!;
    expect(hero.querySelector('p')).toBeNull();
    expect(hero.querySelector('.hero-last-work .truncate')?.textContent).toBe('刚刚：点击「首页」 · 已完成');
    click('刚刚：点击「首页」 · 已完成', hero);
    expect(container.querySelector('dialog[open]')?.textContent).toContain('最近操作点击「首页」 · 已完成');
  });

  it('执行中按原生文案展示上一步', () => {
    render(presets.appOpen);
    const hero = container.querySelector('.hero')!;
    expect(hero.querySelector('.hero-last-work .truncate')?.textContent).toBe('上一步：点击「首页」 · 已完成');
    expect(hero.textContent!.split('正在打开 微信')).toHaveLength(2);
  });

  it('会话结束时显示最后操作，省略重复的历史提示', () => {
    render(presets.ended);
    const hero = container.querySelector('.hero')!;
    expect(hero.querySelector('p')?.textContent).toBe('Agent 正常释放');
    expect(hero.querySelector('.hero-last-work .truncate')?.textContent).toBe('最后操作：点击「首页」 · 已完成');
    expect(hero.querySelector('.history-hint')).toBeNull();
    act(() => window.ControlUI!.snapshot({
      ...presets.ended, local: { ...presets.ended.local, cleanupUnconfirmed: true },
    }));
    expect(hero.querySelector('.history-hint')?.textContent).toContain('仍有退休资源待核验');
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
    render({ ...presets.disconnected, control: presets.appOpen.control });
    click('运行详情');
    const dialog = container.querySelector('dialog')!;
    expect(dialog.textContent).toContain('会话来源未知');
    expect(dialog.textContent).toContain('历史会话未知');
    expect(dialog.textContent).toContain('最近操作未知');
    expect(dialog.textContent).toContain('清理总态未知');
    expect(dialog.textContent).not.toContain('P14_3');
    expect(dialog.textContent).not.toContain('点击「首页」');
    expect(container.querySelector('.hero-last-work')).toBeNull();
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
    const hero = container.querySelector('.hero')!;
    expect(hero.querySelector('h2')?.textContent).toBe('正在停止 Agent 操作');
    expect(hero.querySelector('p')?.textContent).toBe('序号 6 · 连接超时，将按停止序号 6 自动重试。');
    expect(hero.textContent).not.toContain('来源 P');
    expect(container.querySelector('[aria-label="需要修复"]')).toBeNull();
  });

  it('后台已停但仍 stopPending 时仍可启动后台', () => {
    // 对应 ControlService.onDestroy：backgroundRunning=false 而 stopPending 保留。
    const stopped: Snapshot = {
      ...presets.bgStopped,
      primaryText: presets.stopPending.primaryText,
      heroSubline: '序号 6 · 后台未运行，重启后台后将继续同步停止',
      local: { ...presets.bgStopped.local, stopPending: true, stopSeq: 6 },
    };
    render(stopped);
    const dock = button('启动后台服务');
    expect(dock.disabled).toBe(false);
    click('启动后台服务');
    expect(native.startBackground).toHaveBeenCalledTimes(1);
    expect(native.requestStop).not.toHaveBeenCalled();
    const hero = container.querySelector('.hero')!;
    expect(hero.getAttribute('data-status')).toBe('inactive');
    expect(hero.querySelector('h2')?.textContent).toBe('正在停止 Agent 操作');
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
    expect(button('Agent 消息').querySelector('.entry-two-title strong')?.textContent).toBe('最新未读标题');
    expect(button('Agent 消息').querySelector('.entry-two-title span')?.textContent).toBe('21:29');
    expect(button('Agent 消息').querySelector('.entry-two-snippet')?.textContent).toBe('最新未读摘要');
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

  it('抽屉同时展示中文操作标签和当前工作的技术字段', () => {
    render(presets.acting);
    click('运行详情');
    const dialog = container.querySelector('dialog')!;
    expect(dialog.textContent).toContain('设备操作正在操作');
    expect(dialog.textContent).toContain('当前阶段正在确认目标');
    expect(dialog.textContent).toContain('操作阶段act.revalidate');
    expect(dialog.textContent).toContain('操作 IDP14_5');
    expect(dialog.textContent).toContain('会话来源P14_3');
    expect(dialog.textContent).toContain('动作tap');
    expect(dialog.textContent).toContain('目标发送');
    expect(dialog.textContent).not.toContain('设备操作act');
  });

  it('抽屉补充最近操作的摘要、动作、目标和结果', () => {
    const control = presets.activeIdle.control;
    render({ ...presets.activeIdle, control: { ...control,
      lastWork: { ...control.lastWork!, detailLabel: '页面已变化', submitTarget: '隐藏的提交目标',
        textLen: 7, autoSubmit: false },
    } });
    click('运行详情');
    const dialog = container.querySelector('dialog')!;
    expect(dialog.textContent).toContain('最近操作点击「首页」 · 已完成');
    expect(dialog.textContent).toContain('最近操作状态已完成 · 页面已变化');
    expect(dialog.textContent).toContain('最近操作参数输入 7 字 · 不提交');
    expect(dialog.textContent).toContain('最近动作tap · 按钮');
    expect(dialog.textContent).toContain('最近操作目标首页');
    expect(dialog.textContent).toContain('最近操作 IDP14_4');
    expect(dialog.textContent).not.toContain('隐藏的提交目标');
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
    click('导出日志');
    expect(native.exportLogs).toHaveBeenCalledTimes(1);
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

describe('关于与更新', () => {
  const version: UpdateView = {
    revision: 1, id: 'rev-one', versionCode: 67, system: '测试手机 / Android 16 / SDK 36',
    auto: true, badge: true, stage: 'available', prompt: false,
    version: '0.65.0', date: '2026-12-04', bytes: 24857992, contract: 49, summary: '新增虚拟屏预览。',
  };
  function push(change: Partial<UpdateView> = {}) {
    act(() => window.ControlUI!.update({ ...version, ...change }));
  }
  const modal = () => container.querySelector('dialog.update-dialog[open]');

  it('左上入口带标记，按系统返回从关于页回到首页，切页后原密钥不能再出现', async () => {
    render(presets.standby);
    push();
    expect(button('关于').querySelector('.update-dot')).not.toBeNull();
    expect(container.textContent).not.toContain('检查更新');
    click('查看接入密钥');
    act(() => window.ControlUI!.accessToken('test-secret'));
    expect(native.updatePage).toHaveBeenLastCalledWith('blocked');
    click('关于');
    expect(native.updatePage).toHaveBeenLastCalledWith('about');
    expect(native.cancelAccessTokenRequest).toHaveBeenCalled();
    expect(location.pathname).toBe('/about');
    expect(container.textContent).toContain('v0.64.0 · 构建 67');
    expect(container.textContent).toContain('Contract 48');
    expect(container.textContent).toContain(version.system);
    expect(container.textContent).not.toContain('test-secret');
    expect(container.querySelectorAll('.about-group')).toHaveLength(3);
    expect(container.querySelector('.stop-dock')).toBeNull();
    act(() => window.ControlUI!.navigate('/about/invalid'));
    expect(location.pathname).toBe('/about');
    native.updatePage.mockClear();
    act(() => window.ControlUI!.navigate('/about'));
    expect(native.updatePage).toHaveBeenCalledExactlyOnceWith('about');
    await act(async () => {
      const done = new Promise(resolve => window.addEventListener('popstate', resolve, { once: true }));
      expect(window.ControlUI!.back()).toBe(true);
      await done;
    });
    expect(location.pathname).toBe('/');
    expect(container.textContent).not.toContain('test-secret');
    expect(native.updatePage).toHaveBeenLastCalledWith('home');
    expect(native.setCanGoBack).toHaveBeenLastCalledWith(false);
  });

  it('独立切换自动检查，只把枚举和原生操作代次传给原生打开链接', () => {
    history.replaceState(null, '', '/about');
    render(presets.standby);
    push();
    act(() => window.ControlUI!.config(config));
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    expect(document.documentElement.classList.contains('reduce-motion')).toBe(true);
    expect(button('自动检查更新').getAttribute('aria-checked')).toBe('true');
    click('自动检查更新');
    expect(native.updateAction).toHaveBeenCalledWith('autoOff', 'rev-one');
    push({ revision: 2, auto: false });
    click('自动检查更新');
    expect(native.updateAction).toHaveBeenCalledWith('autoOn', 'rev-one');
    for (const [label, action] of [['更新历史', 'history'], ['GitHub', 'github'], ['使用文档', 'docs'],
      ['问题反馈', 'issues'], ['开源许可', 'license']]) {
      click(label);
      expect(native.updateAction).toHaveBeenLastCalledWith(action, 'rev-one');
    }
    expect(container.querySelector('a')).toBeNull();
    click('返回');
    expect(location.pathname).toBe('/');
  });

  it('手动检查不依赖自动开关，检查中不可重复提交，失败不得显示为最新', () => {
    render(presets.standby);
    click('关于');
    push({ auto: false, stage: 'idle' });
    click('检查更新');
    expect(native.updateAction).toHaveBeenCalledExactlyOnceWith('check', 'rev-one');
    push({ revision: 2, stage: 'checking' });
    expect(button('正在检查更新').disabled).toBe(true);
    push({ revision: 3, stage: 'error', note: '网络不可达' });
    expect(container.textContent).not.toContain('已是最新版本');
    expect(container.textContent).toContain('网络不可达');
    click('重新检查更新');
    expect(native.updateAction).toHaveBeenCalledTimes(2);
    push({ revision: 4, stage: 'current' });
    expect(container.textContent).toContain('已是最新版本');
  });

  it('下载只在确认弹窗，错序回调不覆盖目标，摘要按纯文本显示', () => {
    render(presets.standby);
    click('关于');
    push({ note: '下载中断' });
    expect(container.textContent).not.toContain('后台下载');
    click('查看新版');
    expect(native.updateAction).toHaveBeenCalledExactlyOnceWith('show', 'rev-one');
    expect(modal()).toBeNull();
    const summary = '<img src=x onerror=alert(0)> [跳转](https://example.test)';
    push({ revision: 3, id: 'rev-three', prompt: true, summary });
    push({ revision: 2, id: 'rev-two', stage: 'ready', prompt: true });
    const dialog = modal()!;
    expect(dialog.textContent).toContain(summary);
    expect(dialog.querySelector('a,img,script')).toBeNull();
    expect(dialog.textContent).toContain('契约 48 → 49，请同步升级客户端');
    expect(dialog.textContent).toContain('2026-12-04');
    expect(dialog.textContent).toContain('后台下载 · 23.7 MB');
    const download = button('后台下载', dialog);
    act(() => { download.click(); download.click(); });
    expect(native.updateAction.mock.calls).toEqual([['show', 'rev-one'], ['download', 'rev-three']]);
    push({ revision: 3, prompt: true });
    expect(modal()).toBeNull();
  });

  it('进度可访问，可取消和重新检查。完成后仅有安装动作和删除入口', () => {
    render(presets.standby);
    act(() => window.ControlUI!.navigate('/about'));
    push({ stage: 'downloading', received: version.bytes! / 2 });
    expect(container.querySelector('progress')?.value).toBe(50);
    click('取消下载');
    expect(native.updateAction).toHaveBeenLastCalledWith('cancel', 'rev-one');
    push({ revision: 2, stage: 'ready', prompt: true, summary: '', contract: 48 });
    expect(modal()!.textContent).toContain('新版本已下载');
    expect(modal()!.querySelector('.update-warning, .update-summary')).toBeNull();
    expect(modal()!.textContent).not.toContain('下载 ·');
    click('稍后安装');
    expect(native.updateAction).toHaveBeenLastCalledWith('later', 'rev-one');
    expect(modal()).toBeNull();
    click('重新检查');
    expect(native.updateAction).toHaveBeenLastCalledWith('check', 'rev-one');
    click('删除安装包');
    expect(native.updateAction).toHaveBeenLastCalledWith('delete', 'rev-one');
    click('已下载，查看安装');
    expect(native.updateAction).toHaveBeenLastCalledWith('show', 'rev-one');
    push({ revision: 3, stage: 'ready', prompt: true, note: '需要安装授权' });
    click('立即安装');
    expect(native.updateAction).toHaveBeenLastCalledWith('install', 'rev-one');
    expect(modal()).toBeNull();
  });

  it('只在已下载且需要来源授权时说明权限，授权回来仍需再次确认安装', () => {
    render(presets.standby);
    push({ prompt: true, needsPermission: true });
    expect(modal()!.textContent).toContain('后台下载');
    expect(modal()!.textContent).not.toContain('前往授权');
    push({ revision: 2, stage: 'ready', prompt: true, needsPermission: true });
    expect(modal()!.textContent).toContain('首次安装更新需要在系统设置中允许此来源安装应用。返回后请再次确认安装。');
    expect(modal()!.textContent).toContain('稍后安装');
    expect(modal()!.textContent).not.toContain('立即安装');
    click('前往授权');
    expect(native.updateAction).toHaveBeenCalledExactlyOnceWith('install', 'rev-one');
    expect(modal()).toBeNull();
    push({ revision: 3, id: 'rev-three', stage: 'ready', prompt: true, needsPermission: false });
    expect(modal()!.textContent).not.toContain('前往授权');
    expect(native.updateAction).toHaveBeenCalledOnce();
    click('立即安装');
    expect(native.updateAction).toHaveBeenLastCalledWith('install', 'rev-three');
  });

  it('会话开始立即撤下来源授权提示，不触发授权或阻挡停止', () => {
    render(presets.standby);
    push({ stage: 'ready', prompt: true, needsPermission: true });
    expect(modal()!.textContent).toContain('前往授权');
    act(() => window.ControlUI!.snapshot(presets.activeIdle));
    expect(modal()).toBeNull();
    expect(native.updateAction).not.toHaveBeenCalled();
    click('停止操作');
    expect(native.requestStop).toHaveBeenCalledOnce();
  });

  it('安装结果未知时可以重查、取消并恢复服务，安装准备中不可再次提交', () => {
    render(presets.bgStopped);
    click('关于');
    push({ stage: 'installing' });
    expect(button('正在准备安装').disabled).toBe(true);
    push({ revision: 2, stage: 'pending' });
    click('重新检查安装状态');
    click('取消安装并恢复服务');
    expect(native.updateAction.mock.calls).toEqual([['recheck', 'rev-one'], ['cancelInstall', 'rev-one']]);
  });

  it('系统返回、遮罩和取消只关闭弹窗，跳过与外链分别提交固定动作', () => {
    render(presets.standby);
    const trigger = button('关于');
    trigger.focus();
    push({ prompt: true });
    expect(native.setCanGoBack).toHaveBeenLastCalledWith(true);
    act(() => { expect(window.ControlUI!.back()).toBe(true); });
    expect(modal()).toBeNull();
    expect(document.activeElement).toBe(trigger);
    expect(native.setCanGoBack).toHaveBeenLastCalledWith(false);
    push({ revision: 2, prompt: true });
    act(() => (modal() as HTMLDialogElement).click());
    push({ revision: 3, prompt: true });
    act(() => { modal()!.dispatchEvent(new Event('cancel', { cancelable: true })); });
    push({ revision: 4, prompt: true });
    click('跳过此版本');
    push({ revision: 5, prompt: true });
    click('查看完整更新说明');
    expect(native.updateAction.mock.calls.map(call => call[0])).toEqual(['later', 'later', 'later', 'skip', 'release']);
  });

  it.each(['acting', 'starting', 'activeIdle', 'stopPending', 'recovering', 'disconnected', 'permissionAlert'])(
    '状态变为 %s 时立即撤下安装弹窗，状态恢复不会重放旧提示', preset => {
      render(presets.ended);
      click('关于');
      push({ stage: 'ready', prompt: true });
      expect(modal()).not.toBeNull();
      act(() => window.ControlUI!.snapshot(presets[preset]));
      expect(modal()).toBeNull();
      expect(native.updateAction).not.toHaveBeenCalled();
      expect(container.querySelector('.stop-dock')).not.toBeNull();
      if (preset === 'activeIdle') {
        click('停止操作');
        expect(native.requestStop).toHaveBeenCalledOnce();
      }
      act(() => window.ControlUI!.snapshot(presets.standby));
      expect(modal()).toBeNull();
      push({ revision: 2, stage: 'ready', prompt: true });
      expect(modal()).not.toBeNull();
    });

  it.each(['运行详情', '重新生成接入密钥', '关闭后台', '查看接入密钥', 'Agent 消息'])(
    '交互「%s」期间不接受更新弹窗，不替用户选择稍后提醒', action => {
      render(presets.standby);
      click(action);
      expect(native.updatePage).toHaveBeenLastCalledWith('blocked');
      push({ prompt: true });
      expect(modal()).toBeNull();
      expect(native.updateAction).not.toHaveBeenCalled();
    });

  it('失焦或退至后台丢弃未处理弹窗，恢复后等待原生重发', () => {
    render(presets.standby);
    push({ prompt: true });
    act(() => { window.dispatchEvent(new Event('blur')); });
    expect(modal()).toBeNull();
    expect(native.updatePage).toHaveBeenLastCalledWith('blocked');
    act(() => { window.dispatchEvent(new Event('focus')); });
    expect(native.updatePage).toHaveBeenLastCalledWith('home');
    expect(modal()).toBeNull();
    push({ revision: 2, prompt: true });
    expect(modal()).not.toBeNull();
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    act(() => { document.dispatchEvent(new Event('visibilitychange')); });
    expect(modal()).toBeNull();
    expect(native.updateAction).not.toHaveBeenCalled();
  });
});

describe('消息中心', () => {
  it('消息弹窗开关独立于系统消息频道', () => {
    history.replaceState(null, '', '/messages');
    const local = { ...presets.standby.local, messageNotificationsEnabled: false };
    render({ ...presets.standby, local });
    expect(button('消息弹窗').getAttribute('aria-checked')).toBe('true');
    click('消息弹窗');
    expect(native.setMessageBannerEnabled).toHaveBeenCalledWith(false);
    act(() => window.ControlUI!.snapshot({ ...presets.standby, local: { ...local, messageBannerEnabled: false } }));
    expect(button('消息弹窗').getAttribute('aria-checked')).toBe('false');
    expect(container.textContent).toContain('系统通知频道已关闭');
  });

  it('首页角标、列表摘要和未读过滤共用列表数据', () => {
    render({ ...presets.standby, messages: payload });
    act(() => window.ControlUI!.messages(payload));
    expect(button('Agent 消息').textContent).toContain('未读 1');
    click('Agent 消息');
    expect(container.querySelectorAll('.message-row')).toHaveLength(2);
    expect(container.querySelector('.message-row.unread .message-title')?.textContent).toBe('最新未读标题');
    expect(container.querySelector('.message-row.unread .message-snippet')?.textContent).toBe('最新未读摘要');
    expect(container.querySelector('.message-row.unread .message-dot')).not.toBeNull();
    expect(container.querySelector('.message-row:not(.unread) .message-title')?.textContent).toBe('Agent 消息');
    expect(container.querySelector('.message-row:not(.unread) .message-snippet')?.textContent).toBe('另一条已读摘要');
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

  it('首页消息入口支持有标题两行分层、v1 无标题单行、空态与加载态', () => {
    render({ ...presets.standby, messages: { revision: 5, unread: 0, total: 2 } });
    expect(button('Agent 消息').textContent).toContain('正在读取消息摘要…');

    act(() => window.ControlUI!.messages({ revision: 5, unread: 0, total: 0, items: [] }));
    act(() => window.ControlUI!.snapshot({ ...presets.standby, messages: { revision: 5, unread: 0, total: 0 } }));
    expect(button('Agent 消息').textContent).toContain('暂时没有 Agent 消息');

    const titledPayload: MessagesPayload = {
      revision: 6, unread: 1, total: 1, items: [
        { id: 'M20', seq: 20, title: '账单待确认', createdAt: '2026-11-29T10:24:00Z', receivedAt: null, read: false, snippet: '存在 2 笔待确认账单' },
      ],
    };
    act(() => {
      window.ControlUI!.snapshot({ ...presets.standby, messages: titledPayload });
      window.ControlUI!.messages(titledPayload);
    });
    const entry = button('Agent 消息');
    expect(entry.querySelector('.entry-two-title strong')?.textContent).toBe('账单待确认');
    expect(entry.querySelector('.entry-two-title span')?.textContent).toBe('10:24');
    expect(entry.querySelector('.entry-two-snippet')?.textContent).toBe('存在 2 笔待确认账单');

    const legacyPayload: MessagesPayload = {
      revision: 7, unread: 0, total: 1, items: [
        { id: 'M19', seq: 19, title: '   ', createdAt: '2026-11-29T09:15:00Z', receivedAt: null, read: true, snippet: 'v1 历史消息摘要' },
      ],
    };
    act(() => {
      window.ControlUI!.snapshot({ ...presets.standby, messages: legacyPayload });
      window.ControlUI!.messages(legacyPayload);
    });
    expect(entry.querySelector('.entry-two-title strong')?.textContent).toBe('v1 历史消息摘要');
    expect(entry.querySelector('.entry-two-title span')?.textContent).toBe('09:15');
    expect(entry.querySelector('.entry-two-snippet')).toBeNull();
    expect(entry.textContent!.split('Agent 消息')).toHaveLength(2);
  });

  it('详情正文保留原文为文本节点，有标题展示标题、v1 无标题隐藏标题栏，复制交给原生，并支持已淘汰消息', () => {
    history.replaceState(null, '', '/messages/M18');
    render(presets.standby);
    expect(native.requestMessageDetail).toHaveBeenCalledExactlyOnceWith('M18');
    const title = '安全验证 <script>t()</script>';
    const message = '<script>bad()</script>\n<b>保留原文</b>';
    const { id, seq, createdAt, receivedAt } = payload.items[0];
    act(() => window.ControlUI!.messageDetail({ missing: false, id, seq, createdAt, receivedAt, read: true, title, message }));
    const heading = container.querySelector('.detail-title')!;
    const body = container.querySelector('.detail-body')!;
    expect(container.querySelector('script')).toBeNull();
    expect(heading.textContent).toBe(title);
    expect(heading.firstChild?.nodeType).toBe(Node.TEXT_NODE);
    expect(body.textContent).toBe(message);
    expect(body.firstChild?.nodeType).toBe(Node.TEXT_NODE);
    expect(body.innerHTML).toContain('&lt;script&gt;');
    expect(body.innerHTML).not.toContain('<b>');
    click('复制全文');
    expect(native.copyMessage).toHaveBeenCalledExactlyOnceWith('M18');

    // v1 历史无标题记录隐藏标题栏，不生造假标题
    act(() => window.ControlUI!.messageDetail({ missing: false, id, seq, createdAt, receivedAt, read: true, title: '', message }));
    expect(container.querySelector('.detail-title')).toBeNull();
    expect(container.querySelector('.detail-body')?.textContent).toBe(message);

    act(() => window.ControlUI!.messageDetail({ missing: true, id: 'M17' }));
    expect(container.querySelector('.detail-body')).not.toBeNull();
    act(() => window.ControlUI!.messageDetail({ missing: true, id: 'M18' }));
    expect(container.textContent).toContain('消息已不存在');
    click('返回消息列表');
    expect(location.pathname).toBe('/messages');
  });

  it('mock copyMessage 对有标题与 v1 无标题消息使用不同剪贴板内容和提示', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    const toast = vi.fn();
    vi.stubGlobal('matchMedia', vi.fn().mockReturnValue({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }));
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    window.ControlUI = {
      snapshot: vi.fn(), update: vi.fn(), messages: vi.fn(), messageDetail: vi.fn(),
      navigate: vi.fn(), config: vi.fn(), back: vi.fn(() => false), toast, accessToken: vi.fn(),
    };
    installMock();
    window.ControlNative!.copyMessage('M18');
    await Promise.resolve();
    expect(writeText).toHaveBeenLastCalledWith('账单待确认\n\n已完成订单筛选，当前页面存在 2 笔待确认账单。\n\n请确认金额后告知下一步指令。');
    expect(toast).toHaveBeenLastCalledWith('已复制标题与正文');

    window.ControlNative!.copyMessage('M16');
    await Promise.resolve();
    expect(writeText).toHaveBeenLastCalledWith('上一次会话已正常结束，虚拟屏与受管任务已完成清理确认。');
    expect(toast).toHaveBeenLastCalledWith('已复制消息全文');
    document.querySelectorAll('aside').forEach(el => el.remove());
  });
});

describe('接入信息', () => {
  const TOKEN = '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef';

  function card() {
    const element = container.querySelector('[aria-label="接入信息"]') as HTMLElement | null;
    if (!element) throw new Error('找不到接入信息卡片');
    return element;
  }

  function openDialog() {
    const dialog = container.querySelector('dialog[open]') as HTMLDialogElement | null;
    if (!dialog) throw new Error('找不到打开的确认框');
    return dialog;
  }

  it('默认遮罩接入密钥并展示两条回环入口与就绪徽标', () => {
    render(presets.standby);
    expect(card().textContent).toContain('服务就绪');
    expect(card().textContent).toContain('http://127.0.0.1:18882/mcp');
    expect(card().textContent).toContain('http://127.0.0.1:18880');
    expect(card().textContent).toContain('••••••');
    expect(card().textContent).not.toContain(TOKEN);
  });

  it('查看只请求一次，明文只进入页面内存；隐藏、切后台与换路由立即清除', () => {
    render(presets.standby);
    click('查看');
    expect(native.requestAccessToken).toHaveBeenCalledTimes(1);
    expect(button('读取中…').disabled).toBe(true);
    act(() => window.ControlUI!.accessToken(TOKEN));
    expect(card().textContent).toContain(TOKEN);
    click('隐藏');
    expect(card().textContent).not.toContain(TOKEN);
    expect(native.cancelAccessTokenRequest).toHaveBeenCalledTimes(1);

    // 未完成的「查看」在切后台时取消；随后到达的迟到明文不得重新揭示。
    click('查看');
    expect(native.requestAccessToken).toHaveBeenCalledTimes(2);
    const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    act(() => { document.dispatchEvent(new Event('visibilitychange')); });
    act(() => window.ControlUI!.accessToken(TOKEN));
    expect(card().textContent).not.toContain(TOKEN);
    visibility.mockReturnValue('visible');

    click('查看');
    act(() => window.ControlUI!.accessToken(TOKEN));
    expect(card().textContent).toContain(TOKEN);
    act(() => window.ControlUI!.navigate('/messages'));
    expect(container.textContent).not.toContain(TOKEN);
  });

  it('复制只调用原生，不把明文带进 DOM', () => {
    render(presets.standby);
    click('复制接入密钥');
    expect(native.copyAccessToken).toHaveBeenCalledTimes(1);
    click('复制 HTTP-MCP 地址');
    click('复制裸 HTTP 地址');
    expect(native.copyMcpUrl).toHaveBeenCalledTimes(1);
    expect(native.copyHttpUrl).toHaveBeenCalledTimes(1);
    expect(container.textContent).not.toContain(TOKEN);
  });

  it('重新生成必须二次确认，旋转中禁用并在完成后提示且不复遮罩', () => {
    render(presets.standby);
    click('查看');
    act(() => window.ControlUI!.accessToken(TOKEN));
    click('重新生成');
    const first = openDialog();
    expect(first.textContent).toContain('当前活动会话将被中止');
    click('取消', first);
    expect(native.rotateAccessToken).not.toHaveBeenCalled();

    click('重新生成');
    const second = openDialog();
    click('确认重新生成', second);
    expect(native.rotateAccessToken).toHaveBeenCalledTimes(1);
    expect(card().textContent).not.toContain(TOKEN);
    // 请求一发出就进入“重置中…”并禁用，防止连点再次派发。
    expect(button('重置中…').disabled).toBe(true);

    act(() => window.ControlUI!.snapshot({
      ...presets.standby, selfDeploy: { ...presets.standby.selfDeploy, rotating: true },
    }));
    expect(card().textContent).toContain('重置中');
    expect(button('重置中…').disabled).toBe(true);
    click('重置中…', card());
    expect(native.rotateAccessToken).toHaveBeenCalledTimes(1);

    act(() => window.ControlUI!.snapshot({
      ...presets.standby, selfDeploy: { ...presets.standby.selfDeploy, rotating: false },
    }));
    expect(card().textContent).toContain('已生成新接入密钥');
    expect(card().textContent).not.toContain(TOKEN);
  });

  it('服务故障显示受控标签，只有可重试时才提供重试', () => {
    const deploy = presets.standby.selfDeploy;
    const failed = {
      ...presets.standby,
      selfDeploy: {
        ...deploy,
        faultCode: TOKEN,
        service: { ...deploy.service, state: 'failed' as const, fault: TOKEN, faultLabel: null, retryable: true },
      },
    };
    render(failed);
    expect(card().textContent).toContain('服务异常');
    expect(card().textContent).toContain('受控故障');
    expect(card().textContent).not.toContain(TOKEN);
    click('重试本机服务');
    expect(native.retrySelfDeploy).toHaveBeenCalledTimes(1);

    act(() => window.ControlUI!.snapshot({
      ...failed, selfDeploy: { ...failed.selfDeploy, service: { ...failed.selfDeploy.service, retryable: false } },
    }));
    expect([...card().querySelectorAll('button')]
      .some(element => element.getAttribute('aria-label') === '重试本机服务')).toBe(false);
  });

  it('Shizuku 未授权时提供去授权入口', () => {
    const deploy = presets.standby.selfDeploy;
    render({
      ...presets.standby,
      selfDeploy: {
        ...deploy,
        shizuku: { state: 'permission_required', stateLabel: '需要 Shizuku 授权', mode: 'unknown', modeLabel: '未知',
          userService: false, bridge: 'idle', bridgeLabel: '桥接未连接' },
      },
    });
    expect(card().textContent).toContain('等待授权');
    click('去授权');
    expect(native.requestShizukuPermission).toHaveBeenCalledTimes(1);
  });

  it('关闭后台位于独立次要入口，二次确认且不触发停止操作', () => {
    render(presets.standby);
    expect(button('停止操作')).toBeDefined();
    click('关闭后台');
    const dialog = openDialog();
    expect(dialog.textContent).toContain('只结束当前会话请使用「停止操作」');
    click('取消', dialog);
    expect(native.shutdownBackground).not.toHaveBeenCalled();

    click('关闭后台');
    click('确认关闭后台', openDialog());
    expect(native.shutdownBackground).toHaveBeenCalledTimes(1);
    expect(native.requestStop).not.toHaveBeenCalled();
  });

  it('后台未运行时禁用密钥与关闭后台入口', () => {
    render(presets.bgStopped);
    expect(button('查看接入密钥').disabled).toBe(true);
    expect(button('复制接入密钥').disabled).toBe(true);
    expect(button('重新生成接入密钥').disabled).toBe(true);
    expect(button('关闭后台').disabled).toBe(true);
    click('复制接入密钥');
    expect(native.copyAccessToken).not.toHaveBeenCalled();
  });

  it('路线 B 健康态默认折叠且去重文案，点击可展开并随状态变化复位', () => {
    render(presets.standby);
    expect(card().textContent).toContain('推荐');
    expect(card().textContent).toContain('关闭后台服务');
    expect(card().textContent).not.toContain('Shizuku：Shizuku');
    const toggle = button('组件状态');
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(toggle.getAttribute('aria-controls')).toBe('access-component-layers');
    expect(card().querySelector('#access-component-layers')).toBeNull();
    expect(card().textContent).toContain('Shizuku 与双服务正常');

    click('组件状态');
    expect(button('组件状态').getAttribute('aria-expanded')).toBe('true');
    const layers = card().querySelector('#access-component-layers')!;
    expect(layers.textContent).toContain('Shizuku 已授权');
    expect(layers.textContent).toContain('UserService · 已连接');
    expect(layers.textContent).toContain('桥接已连接');
    expect(layers.textContent).toContain('本机服务 · 运行中');
    expect(layers.textContent).toContain('HTTP-MCP · 运行中');
    expect(layers.textContent).not.toContain('Shizuku：Shizuku');

    click('组件状态');
    expect(card().querySelector('#access-component-layers')).toBeNull();

    // 停服态下手动展开后，切回运行健康态应自动复位为收起。
    act(() => window.ControlUI!.snapshot(presets.bgStopped));
    expect(button('组件状态').getAttribute('aria-expanded')).toBe('false');
    expect(card().textContent).toContain('双服务已停止');
    click('组件状态');
    const stoppedLayers = card().querySelector('#access-component-layers')!;
    expect(stoppedLayers.textContent).toContain('Shizuku 状态未知');
    expect(stoppedLayers.textContent).toContain('UserService · 状态未知');
    expect(stoppedLayers.textContent).toContain('桥接状态未知');
    expect(stoppedLayers.textContent).toContain('本机服务 · 状态未知');
    expect(stoppedLayers.textContent).toContain('HTTP-MCP · 状态未知');

    act(() => window.ControlUI!.snapshot(presets.standby));
    expect(button('组件状态').getAttribute('aria-expanded')).toBe('false');
    expect(card().querySelector('#access-component-layers')).toBeNull();
  });

  it.each([
    ['Root (UID 0)', presets.shizukuRoot],
    ['Shell (UID 2000)', presets.standby],
  ] as const)('就绪的 Shizuku 以绿色显示 %s', (label, snapshot) => {
    render(snapshot);
    expect(card().getAttribute('data-status')).toBe('green');
    click('组件状态');
    const chips = card().querySelectorAll('#access-component-layers .access-layer-chip');
    expect(chips).toHaveLength(6);
    expect(chips[5].textContent).toBe(`接入模式 · ${label}`);
    expect(chips[5].classList.contains('tone-green')).toBe(true);
  });

  it('已发布且 Shizuku 就绪但模式未知时，自动展开并显示琥珀色摘要与芯片', () => {
    render(presets.shizukuModeUnknown);
    expect(card().getAttribute('data-status')).toBe('amber');
    expect(card().textContent).not.toContain('Shizuku 与双服务正常');
    expect(card().textContent).not.toContain('组件启动中');
    const summary = card().querySelector('.access-layers-head .tone-amber');
    expect(summary?.textContent).toBe('Shizuku 接入模式未知');
    const chip = card().querySelector('#access-component-layers .access-layer-chip:last-child');
    expect(chip?.textContent).toBe('接入模式 · 未知');
    expect(chip?.classList.contains('tone-amber')).toBe(true);
  });

  it.each([
    ['后台停服且未发布', false, false, presets.shizukuRoot.selfDeploy.shizuku],
    ['后台停服但旧快照仍标记已发布', false, true, presets.standby.selfDeploy.shizuku],
    ['后台运行但未同步', true, false, presets.standby.selfDeploy.shizuku],
  ] as const)('%s时以灰色显示接入模式未知', (_, running, published, shizuku) => {
    const snapshot = running ? presets.standby : presets.bgStopped;
    render({ ...snapshot, selfDeploy: { ...snapshot.selfDeploy, published, shizuku } });
    if (!running) click('组件状态');
    const chip = card().querySelector('#access-component-layers .access-layer-chip:last-child');
    expect(chip?.textContent).toBe('接入模式 · 未知');
    expect(chip?.classList.contains('tone-neutral')).toBe(true);
    expect(card().textContent).not.toContain(shizuku.modeLabel);
  });

  it('冷启动与轮换期间依赖 stopped 不误判红灯', () => {
    const deploy = presets.standby.selfDeploy;
    render({
      ...presets.standby,
      selfDeploy: {
        ...deploy,
        configReady: true,
        service: { ...deploy.service, state: 'starting', stateLabel: '启动中' },
        mcp: { ...deploy.mcp, state: 'stopped', stateLabel: '已停止' },
      },
    });
    expect(card().getAttribute('data-status')).toBe('amber');
    expect(card().textContent).toContain('服务启动中');
    expect([...card().querySelectorAll('button')].some(el => el.textContent?.startsWith('组件状态'))).toBe(false);
    const layers = card().querySelector('#access-component-layers')!;
    const chips = [...layers.querySelectorAll('.access-layer-chip')];
    const mcpChip = chips.find(el => el.textContent?.includes('HTTP-MCP'))!;
    expect(mcpChip.classList.contains('tone-amber')).toBe(true);
    expect(mcpChip.classList.contains('tone-red')).toBe(false);

    act(() => window.ControlUI!.snapshot({
      ...presets.standby,
      selfDeploy: {
        ...deploy,
        rotating: true,
        service: { ...deploy.service, state: 'stopped', stateLabel: '已停止' },
        mcp: { ...deploy.mcp, state: 'stopped', stateLabel: '已停止' },
      },
    }));
    expect(card().getAttribute('data-status')).toBe('amber');
    expect(card().textContent).toContain('接入密钥重置中');
    const rotateChips = [...card().querySelectorAll('#access-component-layers .access-layer-chip')];
    expect(rotateChips.every(el => !el.classList.contains('tone-red'))).toBe(true);
  });

  it('组件异常、桥接断开、未连接 UserService 与顶层故障自动展开并对齐顶角徽标', () => {
    render(presets.selfDeployFailed);
    expect(card().getAttribute('data-status')).toBe('red');
    expect(card().textContent).toContain('服务端口监听失败');
    const failedChips = [...card().querySelectorAll('#access-component-layers .access-layer-chip')];
    expect(failedChips.find(el => el.textContent?.includes('本机服务'))?.classList.contains('tone-red')).toBe(true);
    expect(failedChips.find(el => el.textContent?.includes('HTTP-MCP'))?.classList.contains('tone-neutral')).toBe(true);

    // Shizuku 被拒时头行保留明确拒绝文案；configReady=true 时顶角显示等待授权。
    act(() => window.ControlUI!.snapshot(presets.shizukuDenied));
    expect(card().textContent).toContain('Shizuku 授权被拒绝');
    expect(card().textContent).toContain('配置准备中');
    expect(card().textContent).toContain('去授权');
    const deniedModeChip = card().querySelector('#access-component-layers .access-layer-chip:last-child');
    expect(deniedModeChip?.textContent).toBe('接入模式 · 未知');
    expect(deniedModeChip?.classList.contains('tone-neutral')).toBe(true);

    const deploy = presets.standby.selfDeploy;
    act(() => window.ControlUI!.snapshot({
      ...presets.standby,
      selfDeploy: {
        ...deploy,
        shizuku: { ...presets.shizukuDenied.selfDeploy.shizuku, bridge: 'idle', bridgeLabel: '桥接未连接' },
      },
    }));
    expect(card().textContent).toContain('Shizuku 授权被拒绝');
    expect(card().textContent).toContain('等待授权');

    // 仅 bridge 断开时，顶角不再误报服务就绪。
    act(() => window.ControlUI!.snapshot({
      ...presets.standby,
      selfDeploy: {
        ...deploy,
        shizuku: { ...deploy.shizuku, bridge: 'lost', bridgeLabel: '桥接已断开' },
      },
    }));
    expect(card().getAttribute('data-status')).toBe('red');
    expect(card().textContent).toContain('桥接断开');
    expect(card().textContent).not.toContain('服务就绪');
    expect(card().querySelector('#access-component-layers')?.textContent).toContain('桥接已断开');

    // 仅 userService 未连接时，顶角降级等待启动并自动展开。
    act(() => window.ControlUI!.snapshot({
      ...presets.standby,
      selfDeploy: {
        ...deploy,
        shizuku: { ...deploy.shizuku, userService: false },
      },
    }));
    expect(card().getAttribute('data-status')).toBe('amber');
    expect(card().textContent).toContain('服务启动中');
    expect(card().textContent).not.toContain('服务就绪');
    expect(card().querySelector('#access-component-layers')?.textContent).toContain('UserService · 未连接');

    // 仅顶层配置/制品故障（无角色故障）时额外渲染受控监督告警。
    act(() => window.ControlUI!.snapshot({
      ...presets.standby,
      selfDeploy: {
        ...deploy,
        configReady: false,
        faultCode: 'config_write_failed',
        faultLabel: '配置准备失败',
      },
    }));
    expect(card().textContent).toContain('监督异常：配置准备失败');

    // 恢复健康态后自动回归默认收起。
    act(() => window.ControlUI!.snapshot(presets.standby));
    expect(card().getAttribute('data-status')).toBe('green');
    expect(button('组件状态').getAttribute('aria-expanded')).toBe('false');
    expect(card().querySelector('#access-component-layers')).toBeNull();
  });

  it('运行详情抽屉补齐自部署与组件状态第五分组且不泄露入口与令牌', () => {
    function sheetRows(dialog: Element) {
      const group = [...dialog.querySelectorAll('.sheet-group')]
        .find(el => el.querySelector('h3')?.textContent === '自部署与组件状态');
      if (!group) throw new Error('找不到自部署与组件状态分组');
      return Object.fromEntries(
        [...group.querySelectorAll('dl > div')].map(row => [
          row.querySelector('dt')?.textContent ?? '',
          row.querySelector('dd')?.textContent ?? '',
        ]),
      );
    }

    render();
    click('运行详情');
    let rows = sheetRows(container.querySelector('dialog')!);
    expect(rows['后台监督']).toBe('未知');
    expect(rows['接入模式']).toBe('未知');
    expect(rows['UserService']).toBe('未知');
    expect(rows['监督故障']).toBe('无');

    act(() => window.ControlUI!.snapshot(presets.standby));
    const dialog = container.querySelector('dialog')!;
    expect(dialog.textContent).toContain('自部署与组件状态');
    rows = sheetRows(dialog);
    expect(rows['后台监督']).toBe('已发布 · 配置就绪');
    expect(rows['Shizuku']).toBe('Shizuku 已授权');
    expect(rows['接入模式']).toBe('Shell (UID 2000)');
    expect(rows['UserService']).toBe('已连接');
    expect(rows['本地桥接']).toBe('桥接已连接');
    expect(rows['本机服务']).toBe('运行中');
    expect(rows['HTTP-MCP']).toBe('运行中');
    expect(rows['密钥状态']).toBe('已就绪');
    expect(rows['监督故障']).toBe('无');
    expect(dialog.textContent).not.toContain('18882');
    expect(dialog.textContent).not.toContain('18880');
    expect(dialog.textContent).not.toContain(TOKEN);

    act(() => window.ControlUI!.snapshot(presets.shizukuRoot));
    expect(sheetRows(dialog)['接入模式']).toBe('Root (UID 0)');

    act(() => window.ControlUI!.snapshot(presets.shizukuModeUnknown));
    expect(sheetRows(dialog)['接入模式']).toBe('未知');

    act(() => window.ControlUI!.snapshot(presets.selfDeployFailed));
    rows = sheetRows(container.querySelector('dialog')!);
    expect(rows['本机服务']).toBe('故障 · 重试 2 · 服务端口监听失败');
    expect(rows['HTTP-MCP']).toBe('已停止');
    expect(rows['监督故障']).toBe('服务端口监听失败');

    // 停服后屏蔽旧快照中的 Shizuku 模式与连接状态。
    act(() => window.ControlUI!.snapshot({
      ...presets.bgStopped,
      selfDeploy: {
        ...presets.bgStopped.selfDeploy,
        shizuku: presets.shizukuRoot.selfDeploy.shizuku,
      },
    }));
    rows = sheetRows(container.querySelector('dialog')!);
    expect(rows['后台监督']).toBe('后台未运行');
    expect(rows['Shizuku']).toBe('Shizuku 状态未知');
    expect(rows['接入模式']).toBe('未知');
    expect(rows['UserService']).toBe('未知');
    expect(rows['本地桥接']).toBe('桥接状态未知');
    expect(rows['本机服务']).toBe('状态未知');
    expect(rows['HTTP-MCP']).toBe('状态未知');
    expect(rows['密钥状态']).toBe('未就绪');
    expect(rows['监督故障']).toBe('无');
  });
});

describe('首卡分级与四段进度轨', () => {
  function hero() {
    return container.querySelector('.hero')!;
  }
  function segments() {
    return [...hero().querySelectorAll('.track .seg')];
  }
  function lit() {
    return segments().map(segment => segment.classList.contains('on'));
  }

  it.each(['acting', 'disconnected', 'permissionAlert', 'stopPending', 'starting', 'activeIdle', 'recovering'] as const)(
    '活动与异常态 %s 首卡启用 tinted 淡语义底', preset => {
      render(presets[preset]);
      expect(hero().classList.contains('tinted')).toBe(true);
    });

  it.each(['standby', 'bgStopped', 'ended'] as const)('冷静态 %s 首卡不加 tinted', preset => {
    render(presets[preset]);
    expect(hero().classList.contains('tinted')).toBe(false);
  });

  it('act.revalidate 只点亮「派发」段，不做累计点亮', () => {
    render(presets.acting);
    expect(segments()).toHaveLength(4);
    expect(segments().map(segment => segment.textContent)).toEqual(['准入', '派发', '执行', '提交']);
    expect(lit()).toEqual([false, true, false, false]);
    expect(hero().querySelector('.track-state')).toBeNull();
  });

  it('app.open.capture 只点亮「执行」段，「派发」段保持全灭', () => {
    render(presets.appOpen);
    expect(lit()).toEqual([false, false, true, false]);
  });

  it('没有当前工作（活动空闲）时不渲染进度轨', () => {
    render(presets.activeIdle);
    expect(presets.activeIdle.control.work).toBeNull();
    expect(hero().querySelector('.track')).toBeNull();
  });

  it('停止待同步与后台未启动即使带 work 也不渲染进度轨', () => {
    render({ ...presets.stopPending, control: { ...presets.stopPending.control, work: presets.acting.control.work } });
    expect(hero().querySelector('.track')).toBeNull();
    act(() => window.ControlUI!.snapshot({
      ...presets.bgStopped, control: { ...presets.bgStopped.control, work: presets.acting.control.work },
    }));
    expect(hero().querySelector('.track')).toBeNull();
  });

  it('反向对照：phaseStage 为 unknown 或缺失时四段全灭并提示未知', () => {
    // 未传字段或 unknown 时不得点亮任意段；只有 commit 才允许第 4 段亮。
    render({
      ...presets.acting,
      control: { ...presets.acting.control, work: { ...presets.acting.control.work!, phaseStage: 'unknown' } },
    });
    expect(lit()).toEqual([false, false, false, false]);
    expect(hero().querySelector('.track-state')?.textContent).toBe('当前阶段：未知');

    const { phaseStage: _stage, ...workWithoutStage } = presets.acting.control.work!;
    act(() => window.ControlUI!.snapshot({
      ...presets.acting, control: { ...presets.acting.control, work: workWithoutStage },
    }));
    expect(lit()).toEqual([false, false, false, false]);
    expect(hero().querySelector('.track-state')?.textContent).toBe('当前阶段：未知');

    act(() => window.ControlUI!.snapshot({
      ...presets.acting,
      control: { ...presets.acting.control, work: { ...presets.acting.control.work!, phaseStage: 'commit' } },
    }));
    expect(lit()).toEqual([false, false, false, true]);
    expect(hero().querySelector('.track-state')).toBeNull();
  });
});

