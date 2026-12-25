import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { ControlUI, MessageDetail, MessagesPayload, Snapshot, ThemeMode, UiEnvironment, UpdatePage, UpdateView } from './bridge/types';
import { About } from './About';
import { UpdateDialog, updateIdle, type PromptAction } from './UpdateDialog';
import { Home } from './Home';
import { MessagePage } from './Messages';
import { RuntimeSheet } from './RuntimeSheet';

const themeQuery = '(prefers-color-scheme: dark)';
const nextTheme = { system: 'light', light: 'dark', dark: 'system' } as const;
const detailPath = /^\/messages\/(M[1-9][0-9]{0,62})$/;

function validRoute(path: string) {
  return path === '/' || path === '/about' || path === '/messages' || detailPath.test(path);
}

function parentRoute(path: string) {
  return detailPath.test(path) ? '/messages' : '/';
}

function systemDark() {
  return window.matchMedia?.(themeQuery).matches ?? false;
}

export function App() {
  const [route, setRoute] = useState(() => validRoute(location.pathname) ? location.pathname : '/');
  const routeRef = useRef(route);
  const [drawer, setDrawer] = useState(false);
  const drawerRef = useRef(false);
  const traversing = useRef(false);
  const [snapshot, setSnapshot] = useState<Snapshot>();
  const [update, setUpdate] = useState<UpdateView>();
  const [foreground, setForeground] = useState(() => document.visibilityState === 'visible');
  const [accessBusy, setAccessBusy] = useState(false);
  const promptRef = useRef<UpdateView>(undefined);
  const [accessToken, setAccessToken] = useState<string>();
  const [tokenWaiting, setTokenWaiting] = useState(false);
  const tokenWaitingRef = useRef(false);
  const [messages, setMessages] = useState<MessagesPayload>();
  const [detail, setDetail] = useState<MessageDetail>();
  const [environment, setEnvironment] = useState<UiEnvironment>();
  const [themeOverride, setThemeOverride] = useState<{ mode: ThemeMode; resolvedDark: boolean }>();
  const [toast, setToast] = useState('');
  const toastTimer = useRef<number>(undefined);
  const pageReady = useRef(false);
  const requestedRevision = useRef<number>(undefined);

  // 只报告页面是否适合交互。限频、完成提醒与安装预留均由原生处理。
  const updatePage: UpdatePage = !foreground || drawer || accessBusy || tokenWaiting || accessToken
    ? 'blocked' : route === '/' ? 'home' : route === '/about' ? 'about' : 'blocked';
  const pageRef = useRef<UpdatePage>('blocked');
  const prompt = updatePage !== 'blocked' && updateIdle(snapshot) && update?.prompt
    && (update.stage === 'available' || update.stage === 'ready') ? update : undefined;

  const clearPrompt = useCallback(() => {
    promptRef.current = undefined;
    setUpdate(old => old?.prompt ? { ...old, prompt: false } : old);
  }, []);

  const respond = useCallback((action: PromptAction) => {
    const current = promptRef.current;
    if (!current) return false;
    clearPrompt();
    window.ControlNative?.updateAction(action, current.id);
    return true;
  }, [clearPrompt]);

  const showDrawer = useCallback((open: boolean) => {
    drawerRef.current = open;
    setDrawer(open);
  }, []);

  const clearAccessToken = useCallback(() => {
    tokenWaitingRef.current = false;
    setTokenWaiting(false);
    setAccessToken(undefined);
    // 同时取消原生未完成的单次请求，迟到结果不会再揭示明文。
    window.ControlNative?.cancelAccessTokenRequest();
  }, []);

  const requestAccessToken = useCallback(() => {
    tokenWaitingRef.current = true;
    setTokenWaiting(true);
    setAccessToken(undefined);
    window.ControlNative?.requestAccessToken();
  }, []);

  // 复制由原生直接写敏感剪贴板；若页面正在等待「查看」，一并结束等待态（原生会取消旧请求）。
  const copyAccessToken = useCallback(() => {
    tokenWaitingRef.current = false;
    setTokenWaiting(false);
    window.ControlNative?.copyAccessToken();
  }, []);

  const updateRoute = useCallback((path: string) => {
    if (path === routeRef.current) return;
    routeRef.current = path;
    // 明文密钥和未处理的弹窗都不跨路由；被动打断不替用户选择「稍后」。
    clearPrompt();
    clearAccessToken();
    showDrawer(false);
    setDetail(undefined);
    setRoute(path);
  }, [clearAccessToken, clearPrompt, showDrawer]);

  const goToParent = useCallback(() => {
    if (traversing.current) return;
    const parent = parentRoute(routeRef.current);
    if (history.state?.previous === parent) {
      traversing.current = true;
      history.back();
    } else {
      // An initial URL can be a deep link without an in-page history entry.
      history.replaceState(null, '', parent);
      updateRoute(parent);
    }
  }, [updateRoute]);

  const navigate = useCallback((path: string) => {
    if (!validRoute(path)) return;
    if (path === routeRef.current) {
      // 同一路由的通知回跳没有 React 路由变更，仍要确认本次页面可见性。
      window.ControlNative?.updatePage(pageRef.current);
      return;
    }
    const current = routeRef.current;
    if (current !== '/' && path === parentRoute(current)) {
      goToParent();
      return;
    }
    if (detailPath.test(current) && detailPath.test(path)) {
      history.replaceState(history.state, '', path);
    } else {
      let previous = current;
      if (current === '/' && detailPath.test(path)) {
        history.pushState({ previous: '/' }, '', '/messages');
        previous = '/messages';
      }
      history.pushState({ previous }, '', path);
    }
    updateRoute(path);
  }, [goToParent, updateRoute]);

  const back = useCallback(() => {
    if (respond('later')) return true;
    if (drawerRef.current) {
      showDrawer(false);
      return true;
    }
    if (routeRef.current === '/') return false;
    goToParent();
    return true;
  }, [goToParent, respond, showDrawer]);

  useLayoutEffect(() => {
    // 推送可能丢失一次；页面重新可见时主动补取，避免界面停在旧快照上。
    const requestVisibleSnapshot = () => {
      setForeground(document.visibilityState === 'visible');
      if (document.visibilityState === 'visible') {
        window.ControlNative?.requestSnapshot();
      } else {
        // 退后台/切走页面：立即丢弃已揭示的明文并取消未完成请求。
        clearAccessToken();
      }
    };
    const blur = () => setForeground(false);
    const focus = () => setForeground(document.visibilityState === 'visible');
    document.addEventListener('visibilitychange', requestVisibleSnapshot);
    window.addEventListener('blur', blur);
    window.addEventListener('focus', focus);
    return () => {
      document.removeEventListener('visibilitychange', requestVisibleSnapshot);
      window.removeEventListener('blur', blur);
      window.removeEventListener('focus', focus);
    };
  }, [clearAccessToken]);

  useLayoutEffect(() => {
    const ui: ControlUI = {
      snapshot: setSnapshot,
      update: value => setUpdate(old => old && old.revision >= value.revision ? old : value),
      accessToken: token => {
        // 只接受当前未取消的「查看」请求；迟到或未经请求的明文一律丢弃。
        if (!tokenWaitingRef.current) return;
        tokenWaitingRef.current = false;
        setTokenWaiting(false);
        setAccessToken(token);
      },
      messages: payload => setMessages(previous =>
        previous && previous.revision > payload.revision ? previous : payload),
      messageDetail: payload => {
        if (detailPath.exec(routeRef.current)?.[1] === payload.id) setDetail(payload);
      },
      navigate,
      config: config => {
        setThemeOverride(undefined);
        setEnvironment(config);
      },
      back,
      toast: text => {
        window.clearTimeout(toastTimer.current);
        setToast(text);
        toastTimer.current = window.setTimeout(() => setToast(''), 2400);
      },
    };
    function popRoute() {
      traversing.current = false;
      showDrawer(false);
      updateRoute(validRoute(location.pathname) ? location.pathname : '/');
    }
    window.ControlUI = ui;
    window.addEventListener('popstate', popRoute);
    if (!pageReady.current && window.ControlNative) {
      pageReady.current = true;
      // 主动补取一次快照，覆盖首帧推送丢失；pageReady() 仍只调用一次。
      window.ControlNative.requestSnapshot();
      window.ControlNative.pageReady();
      window.ControlNative.requestMessages();
    }
    return () => {
      if (window.ControlUI === ui) delete window.ControlUI;
      window.removeEventListener('popstate', popRoute);
      window.clearTimeout(toastTimer.current);
    };
  }, [back, navigate, showDrawer, updateRoute]);

  useLayoutEffect(() => {
    pageRef.current = updatePage;
    window.ControlNative?.updatePage(updatePage);
  }, [updatePage]);

  useLayoutEffect(() => {
    promptRef.current = prompt;
    // 会话开始、失鲜或失焦后，禁止沿用上一个展示请求。恢复后等待新的原生事件。
    if (update?.prompt && !prompt) clearPrompt();
  }, [clearPrompt, prompt, update]);

  useLayoutEffect(() => {
    window.ControlNative?.setCanGoBack(Boolean(prompt) || drawerRef.current || routeRef.current !== '/');
  }, [drawer, route, prompt]);

  const revision = snapshot?.messages.revision;
  useEffect(() => {
    if (revision === undefined || revision === requestedRevision.current) return;
    requestedRevision.current = revision;
    window.ControlNative?.requestMessages();
  }, [revision]);

  const messageId = detailPath.exec(route)?.[1];
  useEffect(() => {
    if (messageId) window.ControlNative?.requestMessageDetail(messageId);
  }, [messageId]);

  const themeMode = themeOverride?.mode ?? environment?.themeMode ?? snapshot?.theme.mode ?? 'system';
  const resolvedDark = themeOverride?.resolvedDark ?? environment?.resolvedDark
    ?? snapshot?.theme.resolvedDark ?? systemDark();
  useLayoutEffect(() => {
    const root = document.documentElement;
    root.classList.toggle('dark', resolvedDark);
    root.classList.toggle('reduce-motion', environment?.reducedMotion ?? false);
    root.style.setProperty('--font-scale', String(environment?.fontScale ?? 1));
    for (const side of ['top', 'right', 'bottom', 'left'] as const) {
      root.style.setProperty(`--inset-${side}`, `${environment?.insets[side] ?? 0}px`);
    }
  }, [environment, resolvedDark]);

  function cycleTheme() {
    const mode = nextTheme[themeMode];
    setThemeOverride({ mode, resolvedDark: mode === 'system' ? systemDark() : mode === 'dark' });
    window.ControlNative?.setTheme(mode);
  }

  const snapshotCounts = snapshot?.messages;
  const counts = messages && (!snapshotCounts || messages.revision >= snapshotCounts.revision)
    ? messages : snapshotCounts;
  // 轮换一开始即丢弃页面明文；轮换结束后只由卡片提示，不自动重新揭示。
  const rotating = snapshot?.selfDeploy?.rotating === true;
  useEffect(() => {
    if (rotating) clearAccessToken();
  }, [rotating, clearAccessToken]);

  // 页面侧等待上限与原生 8s 超时对齐；超时后取消原生 pending，迟到结果不得再现。
  useEffect(() => {
    if (!tokenWaiting) return;
    const timer = window.setTimeout(clearAccessToken, 8000);
    return () => window.clearTimeout(timer);
  }, [tokenWaiting, clearAccessToken]);

  return (
    <>
      <div className="app-frame">
        {route === '/' ? (
          <Home snapshot={snapshot} counts={counts} latest={messages?.revision === counts?.revision ? messages?.items[0] : undefined}
            themeMode={themeMode} accessToken={accessToken} tokenWaiting={tokenWaiting}
            requestAccessToken={requestAccessToken} clearAccessToken={clearAccessToken}
            copyAccessToken={copyAccessToken}
            updateBadge={update?.badge ?? false} openAbout={() => navigate('/about')} setAccessBusy={setAccessBusy}
            cycleTheme={cycleTheme} openMessages={() => navigate('/messages')}
            openDrawer={() => showDrawer(true)} />
        ) : route === '/about' ? (
          <About snapshot={snapshot} update={update} back={back} />
        ) : (
          <MessagePage messageId={messageId} detail={detail} payload={messages} counts={counts}
            local={snapshot?.local} back={back}
            openDetail={id => navigate(`/messages/${id}`)} />
        )}
      </div>
      {prompt && snapshot && <UpdateDialog key={prompt.id} update={prompt} snapshot={snapshot} respond={respond} />}
      {drawer ? <RuntimeSheet snapshot={snapshot} close={() => showDrawer(false)} toast={toast} />
        : <div role="status" className="toast" data-visible={Boolean(toast)}>{toast}</div>}
    </>
  );
}
