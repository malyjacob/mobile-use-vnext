import type { Display } from './bridge/types';

const paths = {
  phone: 'M8 2h8a2 2 0 0 1 2 2v16a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2Zm2 16h4',
  preview: 'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Zm5 16h8m-4-4v4M7.5 10.5q4.5-3.5 9 0-4.5 3.5-9 0ZM12 10.5h.01',
  sun: 'M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8Zm0-6v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19m0-14-1.5 1.5m-11 11L5 19',
  moon: 'M20.8 14A9 9 0 0 1 10 3.2 9 9 0 1 0 20.8 14Z',
  message: 'M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z',
  warning: 'M10.3 4a2 2 0 0 1 3.4 0l8.2 14a2 2 0 0 1-1.7 3H3.8a2 2 0 0 1-1.7-3zM12 9v4m0 4h.01',
  up: 'm6 15 6-6 6 6',
  down: 'm6 9 6 6 6-6',
  right: 'm9 6 6 6-6 6',
  left: 'm15 6-6 6 6 6',
  stop: 'M7 5h10a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2Z',
  play: 'M6 4 20 12 6 20Z',
  spin: 'M21 12a9 9 0 1 1-6.2-8.6',
};

export function Icon({ name, className = '' }: { name: keyof typeof paths; className?: string }) {
  return (
    <svg aria-hidden="true" className={`icon ${className}`} viewBox="0 0 24 24"
      fill={name === 'stop' || name === 'play' ? 'currentColor' : 'none'} stroke="currentColor"
      strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
      <path d={paths[name]} />
    </svg>
  );
}

export function displaySummary(display: Display, primary: boolean) {
  const screen = primary ? '主屏' : 'VD';
  return `${screen} ID ${display.displayId} · ${display.width}×${display.height} · ${display.densityDpi}dpi`;
}

export function settingActions() {
  return {
    control: () => window.ControlNative?.openControlNotificationSettings(),
    message: () => window.ControlNative?.openMessageNotificationSettings(),
    overlay: () => window.ControlNative?.openOverlaySettings(),
  };
}

export function shortTime(timestamp: string | null) {
  return /[ T](\d{2}:\d{2})/.exec(timestamp ?? '')?.[1] ?? timestamp ?? '未知';
}
