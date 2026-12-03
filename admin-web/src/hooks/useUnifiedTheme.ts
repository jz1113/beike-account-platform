import { useSyncExternalStore } from 'react';

export type UnifiedThemeMode = 'light' | 'dark';
export type UnifiedThemePreference = UnifiedThemeMode | 'system';

export const UNIFIED_THEME_STORAGE_KEY = 'beike_agi_theme';
export const UNIFIED_THEME_CHANGE_EVENT = 'beike:theme-change';
const DARK_MEDIA_QUERY = '(prefers-color-scheme: dark)';

// 浏览器拒绝写入存储时，本页仍可切换主题。
let sessionPreference: UnifiedThemePreference | undefined;

export function readUnifiedThemePreference(): UnifiedThemePreference {
  if (sessionPreference) return sessionPreference;
  try {
    const saved =
      window.localStorage.getItem(UNIFIED_THEME_STORAGE_KEY) ??
      window.localStorage.getItem('beike_theme');
    if (saved === 'dark' || saved === 'system') return saved;
  } catch {
    /* 服务端或无存储权限时使用默认主题 */
  }
  return 'light';
}

function getSystemMedia() {
  try {
    return window.matchMedia(DARK_MEDIA_QUERY);
  } catch {
    return undefined;
  }
}

export function resolveUnifiedTheme(
  preference: UnifiedThemePreference,
): UnifiedThemeMode {
  if (preference === 'system')
    return getSystemMedia()?.matches ? 'dark' : 'light';
  return preference;
}

export function readUnifiedTheme(): UnifiedThemeMode {
  return resolveUnifiedTheme(readUnifiedThemePreference());
}

export function getUnifiedIsDark(): boolean {
  return readUnifiedTheme() === 'dark';
}

let restoreShellMotionFrame = 0;

export function applyUnifiedThemeToDom(mode: UnifiedThemeMode): void {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  const isDark = mode === 'dark';
  const color = isDark ? '#121214' : '#f8fafc';
  if (root.classList.contains('dark') !== isDark) {
    // 让嵌套菜单和顶栏在同一帧换色，下一次绘制后恢复正常的悬停、折叠动效。
    root.dataset.switchingShellTheme = '';
    window.cancelAnimationFrame(restoreShellMotionFrame);
    restoreShellMotionFrame = window.requestAnimationFrame(() => {
      restoreShellMotionFrame = window.requestAnimationFrame(() => {
        delete root.dataset.switchingShellTheme;
        restoreShellMotionFrame = 0;
      });
    });
  }
  root.classList.toggle('dark', isDark);
  root.style.colorScheme = mode;
  root.style.backgroundColor = color;
  document
    .querySelector('meta[name="theme-color"]')
    ?.setAttribute('content', color);
}

export function setUnifiedTheme(preference: UnifiedThemePreference): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(UNIFIED_THEME_STORAGE_KEY, preference);
    sessionPreference = undefined;
  } catch {
    sessionPreference = preference;
  }
  applyUnifiedThemeToDom(resolveUnifiedTheme(preference));
  window.dispatchEvent(
    new CustomEvent(UNIFIED_THEME_CHANGE_EVENT, { detail: preference }),
  );
}

export function toggleUnifiedTheme(): UnifiedThemeMode {
  const next = getUnifiedIsDark() ? 'light' : 'dark';
  setUnifiedTheme(next);
  return next;
}

// 管理壳层、账号菜单与独立挂载的通知/弹窗共享同一组浏览器监听。
const listeners = new Set<() => void>();
let stopListening: (() => void) | undefined;

function listenForThemeChanges() {
  const sync = () => {
    applyUnifiedThemeToDom(readUnifiedTheme());
    for (const listener of listeners) listener();
  };
  const onStorage = (event: StorageEvent) => {
    if (event.key === null || event.key === UNIFIED_THEME_STORAGE_KEY) {
      sessionPreference = undefined;
      sync();
    }
  };
  const onSystemChange = () => {
    if (readUnifiedThemePreference() === 'system') sync();
  };
  const media = getSystemMedia();
  if (media?.addEventListener) media.addEventListener('change', onSystemChange);
  else media?.addListener(onSystemChange);

  window.addEventListener('storage', onStorage);
  window.addEventListener('pageshow', sync);
  window.addEventListener('focus', sync);
  window.addEventListener(UNIFIED_THEME_CHANGE_EVENT, sync);
  sync();

  return () => {
    if (media?.removeEventListener)
      media.removeEventListener('change', onSystemChange);
    else media?.removeListener(onSystemChange);
    window.removeEventListener('storage', onStorage);
    window.removeEventListener('pageshow', sync);
    window.removeEventListener('focus', sync);
    window.removeEventListener(UNIFIED_THEME_CHANGE_EVENT, sync);
  };
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  if (listeners.size === 1) stopListening = listenForThemeChanges();
  return () => {
    listeners.delete(listener);
    if (!listeners.size) {
      stopListening?.();
      stopListening = undefined;
    }
  };
}

const serverTheme = () => 'light' as const;

export function useUnifiedTheme() {
  const preference = useSyncExternalStore(
    subscribe,
    readUnifiedThemePreference,
    serverTheme,
  );
  const theme = useSyncExternalStore(subscribe, readUnifiedTheme, serverTheme);
  return {
    theme,
    preference,
    isDark: theme === 'dark',
    setTheme: setUnifiedTheme,
    toggleTheme: toggleUnifiedTheme,
  };
}
