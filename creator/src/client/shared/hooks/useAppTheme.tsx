import {
  createContext,
  useState,
  useEffect,
  useCallback,
  useMemo,
  useContext,
  type ReactNode,
} from 'react';

export type AppTheme = 'light' | 'dark' | 'system';
export type AppBackgroundStyle = 'clean' | 'shards' | 'dots' | 'galaxy' | 'particles';

const STORAGE_KEY = 'beike_agi_theme';
const BG_STORAGE_KEY = 'beike_bg_style';

function getInitialTheme(): AppTheme {
  if (typeof window === 'undefined') return 'light';
  try {
    const saved = (localStorage.getItem(STORAGE_KEY) ?? localStorage.getItem('beike_theme')) as AppTheme | null;
    if (saved === 'light' || saved === 'dark' || saved === 'system') {
      return saved;
    }
  } catch {
    // 忽略浏览器存储读取异常
  }
  return 'light';
}

function resolveIsDark(theme: AppTheme): boolean {
  if (typeof window === 'undefined') return false;
  if (theme === 'dark') return true;
  if (theme === 'light') return false;
  return window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false;
}

function applyThemeToHtml(theme: AppTheme) {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  const isDark = resolveIsDark(theme);

  if (isDark) {
    root.classList.add('dark');
  } else {
    root.classList.remove('dark');
  }
  root.style.colorScheme = isDark ? 'dark' : 'light';
  const background = isDark ? '#121214' : '#f8fafc';
  root.style.backgroundColor = background;
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', background);
}

type AppThemeContextValue = {
  theme: AppTheme;
  setTheme: (newTheme: AppTheme) => void;
  toggleTheme: () => void;
  backgroundStyle: AppBackgroundStyle;
  setBackgroundStyle: (newStyle: AppBackgroundStyle) => void;
  isDark: boolean;
};

const AppThemeContext = createContext<AppThemeContextValue | null>(null);

function useAppThemeState(): AppThemeContextValue {
  const [theme, setThemeState] = useState<AppTheme>(getInitialTheme);
  const [isDark, setIsDark] = useState(() => resolveIsDark(getInitialTheme()));

  // 清理历史动态背景偏好，统一对齐简洁纯净工作台视觉
  useEffect(() => {
    try {
      if (localStorage.getItem(BG_STORAGE_KEY)) {
        localStorage.removeItem(BG_STORAGE_KEY);
      }
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    applyThemeToHtml(theme);
    setIsDark(resolveIsDark(theme));

    if (theme === 'system' && window.matchMedia) {
      const media = window.matchMedia('(prefers-color-scheme: dark)');
      const listener = () => {
        applyThemeToHtml('system');
        setIsDark(resolveIsDark('system'));
      };
      media.addEventListener('change', listener);
      return () => media.removeEventListener('change', listener);
    }
  }, [theme]);

  // 跨端主题实时同步：监听同源 localStorage、自定义事件及页面聚焦/BFCache 恢复
  useEffect(() => {
    const syncFromStorage = () => {
      const latest = getInitialTheme();
      applyThemeToHtml(latest);
      setThemeState(latest);
      setIsDark(resolveIsDark(latest));
    };
    const onStorage = (event: StorageEvent) => {
      if (!event.key || event.key === STORAGE_KEY) syncFromStorage();
    };
    const onCustomTheme = (event: Event) => {
      const detail = (event as CustomEvent<AppTheme>).detail;
      if (detail === 'light' || detail === 'dark' || detail === 'system') {
        applyThemeToHtml(detail);
        setThemeState(detail);
        setIsDark(resolveIsDark(detail));
      } else {
        syncFromStorage();
      }
    };
    window.addEventListener('storage', onStorage);
    window.addEventListener('pageshow', syncFromStorage);
    window.addEventListener('focus', syncFromStorage);
    window.addEventListener('beike:theme-change', onCustomTheme);
    return () => {
      window.removeEventListener('storage', onStorage);
      window.removeEventListener('pageshow', syncFromStorage);
      window.removeEventListener('focus', syncFromStorage);
      window.removeEventListener('beike:theme-change', onCustomTheme);
    };
  }, []);

  const setTheme = useCallback((newTheme: AppTheme) => {
    setThemeState(newTheme);
    try {
      localStorage.setItem(STORAGE_KEY, newTheme);
    } catch {
      // ignore
    }
    applyThemeToHtml(newTheme);
    setIsDark(resolveIsDark(newTheme));
    if (typeof window !== 'undefined') {
      window.dispatchEvent(new CustomEvent<AppTheme>('beike:theme-change', { detail: newTheme }));
    }
  }, []);

  const toggleTheme = useCallback(() => {
    setTheme(resolveIsDark(theme) ? 'light' : 'dark');
  }, [setTheme, theme]);

  const setBackgroundStyle = useCallback(() => {
    // 已固定简洁底色风格，不再切换动态粒子/星系背景
  }, []);

  return useMemo(
    () => ({
      theme,
      setTheme,
      toggleTheme,
      backgroundStyle: 'clean',
      setBackgroundStyle,
      isDark,
    }),
    [theme, setTheme, toggleTheme, setBackgroundStyle, isDark],
  );
}

export function AppThemeProvider({ children }: { children: ReactNode }) {
  const value = useAppThemeState();
  return <AppThemeContext.Provider value={value}>{children}</AppThemeContext.Provider>;
}

export function useAppTheme(): AppThemeContextValue {
  const ctx = useContext(AppThemeContext);
  if (!ctx) {
    throw new Error('useAppTheme must be used within AppThemeProvider');
  }
  return ctx;
}
