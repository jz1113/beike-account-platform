import { useCallback, useEffect, useState } from 'react';

export type UnifiedThemeMode = 'light' | 'dark';

export const UNIFIED_THEME_STORAGE_KEY = 'beike_agi_theme';
export const UNIFIED_THEME_CHANGE_EVENT = 'beike:theme-change';

export function readUnifiedTheme(): UnifiedThemeMode {
  if (typeof window === 'undefined') return 'light';
  try {
    const saved = window.localStorage.getItem(UNIFIED_THEME_STORAGE_KEY);
    if (saved === 'dark') return 'dark';
    if (saved === 'system') {
      return window.matchMedia('(prefers-color-scheme: dark)').matches
        ? 'dark'
        : 'light';
    }
  } catch {
    /* 忽略无存储权限 */
  }
  return 'light';
}

export function getUnifiedIsDark(): boolean {
  return readUnifiedTheme() === 'dark';
}

export function applyUnifiedThemeToDom(mode: UnifiedThemeMode): void {
  if (typeof document === 'undefined') return;
  const isDark = mode === 'dark';
  document.documentElement.classList.toggle('dark', isDark);
  document.documentElement.style.colorScheme = isDark ? 'dark' : 'light';
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) {
    meta.setAttribute('content', isDark ? '#121214' : '#f8fafc');
  }
}

export function setUnifiedTheme(mode: UnifiedThemeMode): void {
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(UNIFIED_THEME_STORAGE_KEY, mode);
    } catch {
      /* 忽略存储写入异常 */
    }
    applyUnifiedThemeToDom(mode);
    window.dispatchEvent(
      new CustomEvent<UnifiedThemeMode>(UNIFIED_THEME_CHANGE_EVENT, {
        detail: mode,
      }),
    );
  }
}

export function toggleUnifiedTheme(): UnifiedThemeMode {
  const next: UnifiedThemeMode = getUnifiedIsDark() ? 'light' : 'dark';
  setUnifiedTheme(next);
  return next;
}

export function useUnifiedTheme() {
  const [themeMode, setThemeMode] = useState<UnifiedThemeMode>(() =>
    readUnifiedTheme(),
  );

  useEffect(() => {
    const sync = () => {
      const current = readUnifiedTheme();
      applyUnifiedThemeToDom(current);
      setThemeMode(current);
    };
    sync();

    const onStorage = (event: StorageEvent) => {
      if (!event.key || event.key === UNIFIED_THEME_STORAGE_KEY) {
        sync();
      }
    };
    const onThemeEvent = (event: Event) => {
      const detail = (event as CustomEvent<UnifiedThemeMode>).detail;
      const next =
        detail === 'dark' || detail === 'light' ? detail : readUnifiedTheme();
      applyUnifiedThemeToDom(next);
      setThemeMode(next);
    };

    window.addEventListener('storage', onStorage);
    window.addEventListener('pageshow', sync);
    window.addEventListener('focus', sync);
    window.addEventListener(UNIFIED_THEME_CHANGE_EVENT, onThemeEvent);
    return () => {
      window.removeEventListener('storage', onStorage);
      window.removeEventListener('pageshow', sync);
      window.removeEventListener('focus', sync);
      window.removeEventListener(UNIFIED_THEME_CHANGE_EVENT, onThemeEvent);
    };
  }, []);

  const setMode = useCallback((next: UnifiedThemeMode) => {
    setUnifiedTheme(next);
  }, []);

  const toggle = useCallback(() => toggleUnifiedTheme(), []);

  return {
    theme: themeMode,
    isDark: themeMode === 'dark',
    setTheme: setMode,
    toggleTheme: toggle,
  };
}
