import { useCallback, useEffect, useState } from 'react';

/** 解析后的实际明暗模式（用于 DOM / antd 算法） */
export type UnifiedThemeMode = 'light' | 'dark';
/** 用户存储的主题偏好：支持跟随系统 */
export type UnifiedThemePreference = UnifiedThemeMode | 'system';

export const UNIFIED_THEME_STORAGE_KEY = 'beike_agi_theme';
export const UNIFIED_THEME_CHANGE_EVENT = 'beike:theme-change';

const DARK_MEDIA_QUERY = '(prefers-color-scheme: dark)';

function systemPrefersDark(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    return false;
  }
  try {
    return window.matchMedia(DARK_MEDIA_QUERY).matches;
  } catch {
    return false;
  }
}

/** 读取 localStorage 中存储的偏好；空值/异常值按浅色处理（与 theme-init.js 保持一致） */
export function readUnifiedThemePreference(): UnifiedThemePreference {
  if (typeof window === 'undefined') return 'light';
  try {
    const saved = window.localStorage.getItem(UNIFIED_THEME_STORAGE_KEY);
    if (saved === 'dark' || saved === 'system') return saved;
  } catch {
    /* 忽略无存储权限 */
  }
  return 'light';
}

export function resolveUnifiedTheme(
  preference: UnifiedThemePreference,
): UnifiedThemeMode {
  if (preference === 'system') return systemPrefersDark() ? 'dark' : 'light';
  return preference;
}

export function readUnifiedTheme(): UnifiedThemeMode {
  return resolveUnifiedTheme(readUnifiedThemePreference());
}

export function getUnifiedIsDark(): boolean {
  return readUnifiedTheme() === 'dark';
}

export function applyUnifiedThemeToDom(mode: UnifiedThemeMode): void {
  if (typeof document === 'undefined') return;
  const isDark = mode === 'dark';
  document.documentElement.classList.toggle('dark', isDark);
  document.documentElement.style.colorScheme = isDark ? 'dark' : 'light';
  document.documentElement.style.backgroundColor = isDark
    ? '#121214'
    : '#f8fafc';
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) {
    meta.setAttribute('content', isDark ? '#121214' : '#f8fafc');
  }
}

/**
 * 写入主题偏好。传入 'system' 时存储 'system'（不会被解析后的 light/dark 覆写），
 * 并立即按系统当前明暗应用到 DOM。
 */
export function setUnifiedTheme(preference: UnifiedThemePreference): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(UNIFIED_THEME_STORAGE_KEY, preference);
  } catch {
    /* 忽略存储写入异常 */
  }
  applyUnifiedThemeToDom(resolveUnifiedTheme(preference));
  window.dispatchEvent(
    new CustomEvent<UnifiedThemePreference>(UNIFIED_THEME_CHANGE_EVENT, {
      detail: preference,
    }),
  );
}

/** 切换明暗：以当前实际明暗为基准翻转，并存储为显式 light/dark */
export function toggleUnifiedTheme(): UnifiedThemeMode {
  const next: UnifiedThemeMode = getUnifiedIsDark() ? 'light' : 'dark';
  setUnifiedTheme(next);
  return next;
}

export function useUnifiedTheme() {
  const [preference, setPreference] = useState<UnifiedThemePreference>(() =>
    readUnifiedThemePreference(),
  );
  const [themeMode, setThemeMode] = useState<UnifiedThemeMode>(() =>
    readUnifiedTheme(),
  );

  useEffect(() => {
    const sync = () => {
      const nextPreference = readUnifiedThemePreference();
      const resolved = resolveUnifiedTheme(nextPreference);
      applyUnifiedThemeToDom(resolved);
      setPreference(nextPreference);
      setThemeMode(resolved);
    };
    sync();

    const onStorage = (event: StorageEvent) => {
      if (!event.key || event.key === UNIFIED_THEME_STORAGE_KEY) {
        sync();
      }
    };
    const onThemeEvent = () => sync();

    // 跟随系统：仅当偏好为 system 时响应系统明暗变化，且不改写 localStorage
    let mql: MediaQueryList | null = null;
    const onSystemChange = () => {
      if (readUnifiedThemePreference() === 'system') sync();
    };
    if (typeof window.matchMedia === 'function') {
      try {
        mql = window.matchMedia(DARK_MEDIA_QUERY);
        if (typeof mql.addEventListener === 'function') {
          mql.addEventListener('change', onSystemChange);
        } else if (typeof mql.addListener === 'function') {
          mql.addListener(onSystemChange);
        }
      } catch {
        mql = null;
      }
    }

    window.addEventListener('storage', onStorage);
    window.addEventListener('pageshow', sync);
    window.addEventListener('focus', sync);
    window.addEventListener(UNIFIED_THEME_CHANGE_EVENT, onThemeEvent);
    return () => {
      window.removeEventListener('storage', onStorage);
      window.removeEventListener('pageshow', sync);
      window.removeEventListener('focus', sync);
      window.removeEventListener(UNIFIED_THEME_CHANGE_EVENT, onThemeEvent);
      if (mql) {
        if (typeof mql.removeEventListener === 'function') {
          mql.removeEventListener('change', onSystemChange);
        } else if (typeof mql.removeListener === 'function') {
          mql.removeListener(onSystemChange);
        }
      }
    };
  }, []);

  const setMode = useCallback((next: UnifiedThemePreference) => {
    setUnifiedTheme(next);
  }, []);

  const toggle = useCallback(() => toggleUnifiedTheme(), []);

  return {
    /** 解析后的实际明暗（向后兼容：仍为 'light' | 'dark'） */
    theme: themeMode,
    /** 存储的偏好：'light' | 'dark' | 'system' */
    preference,
    isDark: themeMode === 'dark',
    setTheme: setMode,
    toggleTheme: toggle,
  };
}
