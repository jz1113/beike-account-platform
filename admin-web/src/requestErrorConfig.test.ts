import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const antdMocks = vi.hoisted(() => ({
  destroyAll: vi.fn(),
}));

vi.mock('antd', () => ({
  Modal: { destroyAll: antdMocks.destroyAll },
}));

vi.mock('@/utils/antdFeedback', () => ({
  feedbackMessage: { warning: vi.fn(), error: vi.fn() },
  feedbackNotification: { open: vi.fn() },
}));

import {
  clearSensitiveLocalStorage,
  expireManageSession,
  registerAuthExpiredCleaner,
  setAuthToken,
} from './requestErrorConfig';

describe('requestErrorConfig 会话清理与并发 401 防重入', () => {
  const localMap = new Map<string, string>();
  const sessionMap = new Map<string, string>();
  const replace = vi.fn();

  beforeEach(() => {
    localMap.clear();
    sessionMap.clear();
    vi.clearAllMocks();
    vi.stubGlobal('window', {
      localStorage: {
        getItem: (k: string) => localMap.get(k) ?? null,
        setItem: (k: string, v: string) => localMap.set(k, v),
        removeItem: (k: string) => localMap.delete(k),
      },
      sessionStorage: {
        getItem: (k: string) => sessionMap.get(k) ?? null,
        setItem: (k: string, v: string) => sessionMap.set(k, v),
        removeItem: (k: string) => sessionMap.delete(k),
      },
      dispatchEvent: vi.fn(),
      location: {
        protocol: 'https:',
        hostname: 'example.test',
        port: '',
        pathname: '/manage/ai/channels',
        search: '',
        hash: '',
        replace,
      },
    });
    // 重置 sessionExpiring 锁
    setAuthToken('active-token');
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('clearSensitiveLocalStorage 清理云存储与万邦敏感本地键', () => {
    localMap.set('storage_secret_access_key', 'secret-sk');
    localMap.set('wanbang_api_secret', 'wb-secret');
    localMap.set('storage_bucket_name', 'media-bucket');

    clearSensitiveLocalStorage();

    expect(localMap.has('storage_secret_access_key')).toBe(false);
    expect(localMap.has('wanbang_api_secret')).toBe(false);
    expect(localMap.get('storage_bucket_name')).toBe('media-bucket');
  });

  it('并发调用 expireManageSession 时仅触发一次清理与登录跳转', () => {
    localMap.set('storage_secret_access_key', 'secret-sk');
    localMap.set('wanbang_api_secret', 'wb-secret');
    const cleaner = vi.fn();
    const unregister = registerAuthExpiredCleaner(cleaner);

    expireManageSession();
    expireManageSession();
    expireManageSession();

    unregister();
    expect(cleaner).toHaveBeenCalledTimes(1);
    expect(antdMocks.destroyAll).toHaveBeenCalledTimes(1);
    expect(replace).toHaveBeenCalledTimes(1);
    expect(localMap.has('storage_secret_access_key')).toBe(false);
    expect(localMap.has('wanbang_api_secret')).toBe(false);
  });
});
