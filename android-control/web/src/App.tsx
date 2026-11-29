import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { ControlUI, MessageDetail, MessagesPayload, Snapshot, ThemeMode, UiEnvironment } from './bridge/types';
import { Home } from './Home';
import { MessagePage } from './Messages';
import { RuntimeSheet } from './RuntimeSheet';

const themeQuery = '(prefers-color-scheme: dark)';
const nextTheme = { system: 'light', light: 'dark', dark: 'system' } as const;
const detailPath = /^\/messages\/(M[1-9][0-9]{0,62})$/;

function validRoute(path: string) {
  return path === '/' || path === '/messages' || detailPath.test(path);
}

function parentRoute(path: string) {
  return path === '/messages' ? '/' : '/messages';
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
  const [messages, setMessages] = useState<MessagesPayload>();
  const [detail, setDetail] = useState<MessageDetail>();
  const [environment, setEnvironment] = useState<UiEnvironment>();
  const [themeOverride, setThemeOverride] = useState<{ mode: ThemeMode; resolvedDark: boolean }>();
  const [toast, setToast] = useState('');
  const toastTimer = useRef<number>(undefined);
  const pageReady = useRef(false);
  const requestedRevision = useRef<number>(undefined);

  const showDrawer = useCallback((open: boolean) => {
    drawerRef.current = open;
    setDrawer(open);
  }, []);

  const updateRoute = useCallback((path: string) => {
    if (path === routeRef.current) return;
    routeRef.current = path;
    showDrawer(false);
    setDetail(undefined);
    setRoute(path);
  }, [showDrawer]);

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
    if (!validRoute(path) || path === routeRef.current) return;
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
    if (drawerRef.current) {
      showDrawer(false);
      return true;
    }
    if (routeRef.current === '/') return false;
    goToParent();
    return true;
  }, [goToParent, showDrawer]);

  useLayoutEffect(() => {
    // 推送可能丢失一次；页面重新可见时主动补取，避免界面停在旧快照上。
    const requestVisibleSnapshot = () => {
      if (document.visibilityState === 'visible') window.ControlNative?.requestSnapshot();
    };
    document.addEventListener('visibilitychange', requestVisibleSnapshot);
    return () => document.removeEventListener('visibilitychange', requestVisibleSnapshot);
  }, []);

  useLayoutEffect(() => {
    const ui: ControlUI = {
      snapshot: setSnapshot,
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
    window.ControlNative?.setCanGoBack(drawerRef.current || routeRef.current !== '/');
  }, [drawer, route]);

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

  return (
    <>
      <div className="app-frame">
        {route === '/' ? (
          <Home snapshot={snapshot} counts={counts} latest={messages?.revision === counts?.revision ? messages?.items[0] : undefined}
            themeMode={themeMode} cycleTheme={cycleTheme} openMessages={() => navigate('/messages')}
            openDrawer={() => showDrawer(true)} />
        ) : (
          <MessagePage messageId={messageId} detail={detail} payload={messages} counts={counts}
            notificationsEnabled={snapshot?.local.messageNotificationsEnabled} back={back}
            openDetail={id => navigate(`/messages/${id}`)} />
        )}
      </div>
      {drawer ? <RuntimeSheet snapshot={snapshot} close={() => showDrawer(false)} toast={toast} />
        : <div role="status" className="toast" data-visible={Boolean(toast)}>{toast}</div>}
    </>
  );
}
