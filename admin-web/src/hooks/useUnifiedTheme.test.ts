import { readFileSync } from 'node:fs';
import { runInNewContext } from 'node:vm';
import { afterEach, expect, it, vi } from 'vitest';
import {
  readUnifiedTheme,
  readUnifiedThemePreference,
  setUnifiedTheme,
  toggleUnifiedTheme,
} from './useUnifiedTheme';

const initScript = readFileSync(
  new URL('../../public/scripts/theme-init.js', import.meta.url),
  'utf8',
);

afterEach(() => vi.unstubAllGlobals());

it.each([
  [null, true, 'light'],
  ['未知值', true, 'light'],
  ['light', true, 'light'],
  ['dark', false, 'dark'],
  ['system', true, 'dark'],
  ['system', false, 'light'],
] as const)(
  '首屏脚本和应用解析同一偏好 %s（系统深色 %s）',
  (saved, systemDark, expected) => {
    const localStorage = { getItem: () => saved };
    const browser = {
      localStorage,
      matchMedia: () => ({ matches: systemDark }),
    };
    vi.stubGlobal('window', browser);
    const root = { classList: { toggle: vi.fn() }, style: { colorScheme: '' } };
    runInNewContext(initScript, {
      localStorage,
      window: browser,
      document: { documentElement: root, querySelector: () => null },
    });
    expect(root.style.colorScheme).toBe(expected);
    expect(root.classList.toggle).toHaveBeenCalledWith(
      'dark',
      expected === 'dark',
    );
    expect(readUnifiedTheme()).toBe(expected);
  },
);

it('存储写入受限时仍可连续切换，并在恢复写入后保留新偏好', () => {
  let saved = 'light';
  const setItem = vi.fn((_key: string, value: string) => {
    saved = value;
  });
  setItem.mockImplementationOnce(() => {
    throw new Error('存储只读');
  });
  vi.stubGlobal(
    'window',
    Object.assign(new EventTarget(), {
      localStorage: { getItem: () => saved, setItem },
    }),
  );
  expect(toggleUnifiedTheme()).toBe('dark');
  expect(readUnifiedTheme()).toBe('dark');
  expect(saved).toBe('light');
  expect(toggleUnifiedTheme()).toBe('light');
  setUnifiedTheme('system');
  expect(saved).toBe('system');
  expect(readUnifiedThemePreference()).toBe('system');
});
