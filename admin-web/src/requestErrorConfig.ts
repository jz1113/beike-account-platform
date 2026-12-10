import type { RequestOptions } from '@@/plugin-request/request';
import type { RequestConfig } from '@umijs/max';
import { Modal } from 'antd';
import { feedbackMessage, feedbackNotification } from '@/utils/antdFeedback';
import { clearUnifiedSessionSnapshot } from '@/utils/sessionSnapshot';
import { clearWorkspaceTabsStorage } from '@/utils/workspaceTabStorage';

export const TOKEN_STORAGE_KEY = 'meituan_novel_auth_token';

const SENSITIVE_LOCAL_STORAGE_KEYS = [
  'storage_secret_access_key',
  'wanbang_api_secret',
] as const;

export function clearSensitiveLocalStorage(): void {
  if (typeof window === 'undefined') return;
  for (const key of SENSITIVE_LOCAL_STORAGE_KEYS) {
    try {
      window.localStorage.removeItem(key);
    } catch {
      /* 忽略浏览器隐私模式或受限存储环境 */
    }
  }
}

export function getAuthToken(): string {
  for (const name of ['localStorage', 'sessionStorage'] as const) {
    try {
      const token = window[name].getItem(TOKEN_STORAGE_KEY);
      if (token) return token;
    } catch {
      /* 继续使用可用的存储或同源 Cookie。 */
    }
  }
  return '';
}

export function setAuthToken(token: string, persist = true): void {
  if (token) {
    sessionExpiring = false;
  }
  const target = persist ? 'localStorage' : 'sessionStorage';
  for (const name of ['localStorage', 'sessionStorage'] as const) {
    try {
      if (token && name === target)
        window[name].setItem(TOKEN_STORAGE_KEY, token);
      else window[name].removeItem(TOKEN_STORAGE_KEY);
    } catch {
      /* 浏览器禁止访问某个存储时仍处理另一份旧令牌。 */
    }
  }
}

let registeredAuthCleaner: (() => void) | null = null;
let sessionExpiring = false;

const LEGACY_MANAGE_PREFIXES = [
  '/dashboard',
  '/ali',
  '/meituan',
  '/jd',
  '/suppliers',
  '/rules',
  '/datacenter',
  '/tech',
  '/novel',
  '/quark',
  '/ai',
  '/admin',
  '/quark-account',
  '/meituan-novel',
  '/jd-graphic',
  '/jd-video',
  '/ai-center',
  '/account',
  '/user',
];

/** 解析统一同源根路径（开发态自动从子开发服 :5174 收敛回统一入口 :5173，兼容 aigc./yuntu. 子域） */
export function resolveUnifiedRootUrl(path: string): string {
  const normalizedPath = path.startsWith('/') ? path : `/${path}`;
  if (typeof window === 'undefined') return normalizedPath;
  const { protocol, hostname, port } = window.location;
  if (port === '5174') {
    return `${protocol}//${hostname}:5173${normalizedPath}`;
  }
  if (hostname.startsWith('aigc.') && !normalizedPath.startsWith('/manage')) {
    const portPart = port ? `:${port}` : '';
    return `${protocol}//yuntu.${hostname.slice(5)}${portPart}${normalizedPath}`;
  }
  return normalizedPath;
}

/** 开发态若直接访问 :5174，自动无感迁移至统一同源入口 :5173，防止跨模块跳转白屏 */
export function ensureUnifiedDevOrigin(): boolean {
  if (typeof window === 'undefined' || window.location.port !== '5174') {
    return false;
  }
  const { protocol, hostname, pathname, search, hash } = window.location;
  const isLegacyManage = LEGACY_MANAGE_PREFIXES.some(
    (prefix) => pathname === prefix || pathname.startsWith(`${prefix}/`),
  );
  let nextPath = pathname || '/';
  if (pathname === '/manage') {
    nextPath = '/manage/';
  } else if (pathname.startsWith('/manage/')) {
    nextPath = pathname;
  } else if (pathname === '/' && !search.includes('auth=')) {
    nextPath = '/manage/';
  } else if (isLegacyManage) {
    nextPath = `/manage${pathname}`;
  }
  window.location.replace(
    `${protocol}//${hostname}:5173${nextPath}${search}${hash}`,
  );
  return true;
}

export function redirectToUnifiedLogin(explicitRedirect?: string): void {
  if (typeof window === 'undefined') return;
  const raw =
    explicitRedirect ||
    `${window.location.pathname}${window.location.search}${window.location.hash}`;
  const safeTarget =
    raw.startsWith('/manage') && !raw.startsWith('/manage/user/login')
      ? raw
      : '/manage/';
  window.location.replace(
    resolveUnifiedRootUrl(
      `/?auth=login&redirect=${encodeURIComponent(safeTarget)}`,
    ),
  );
}

export function registerAuthExpiredCleaner(cleaner: () => void): () => void {
  registeredAuthCleaner = cleaner;
  return () => {
    if (registeredAuthCleaner === cleaner) {
      registeredAuthCleaner = null;
    }
  };
}

export function expireManageSession(): void {
  if (sessionExpiring) return;
  sessionExpiring = true;
  setAuthToken('');
  clearSensitiveLocalStorage();
  clearUnifiedSessionSnapshot();
  Modal.destroyAll();
  clearWorkspaceTabsStorage();
  registeredAuthCleaner?.();
  redirectToUnifiedLogin();
}

enum ErrorShowType {
  SILENT = 0,
  WARN_MESSAGE = 1,
  ERROR_MESSAGE = 2,
  NOTIFICATION = 3,
  REDIRECT = 9,
}

interface ResponseStructure {
  success?: boolean;
  data: unknown;
  errorCode?: number;
  errorMessage?: string;
  msg?: string;
  showType?: ErrorShowType;
}

interface BizError extends Error {
  info?: ResponseStructure;
}

interface RequestErrorLike {
  name?: string;
  code?: string;
  info?: ResponseStructure;
  response?: {
    status?: number;
    data?: {
      errorMessage?: string;
      msg?: string;
    };
  };
  request?: unknown;
}

export const errorConfig: RequestConfig = {
  errorConfig: {
    errorThrower: (res) => {
      const { success, data, errorCode, errorMessage, msg, showType } =
        res as unknown as ResponseStructure;
      if (success === false) {
        const finalMsg = errorMessage || msg || '请求失败';
        const error: BizError = new Error(finalMsg);
        error.name = 'BizError';
        error.info = { errorCode, errorMessage: finalMsg, showType, data };
        throw error;
      }
    },
    errorHandler: (rawError: unknown, opts: RequestOptions) => {
      const error = (rawError || {}) as RequestErrorLike;
      if (opts?.skipErrorHandler || error.code === 'ERR_CANCELED') {
        throw rawError;
      }
      if (error.name === 'BizError') {
        const errorInfo: ResponseStructure | undefined = error.info;
        if (errorInfo) {
          const { errorMessage, errorCode } = errorInfo;
          switch (errorInfo.showType) {
            case ErrorShowType.SILENT:
              break;
            case ErrorShowType.WARN_MESSAGE:
              feedbackMessage.warning(errorMessage);
              break;
            case ErrorShowType.ERROR_MESSAGE:
              feedbackMessage.error(errorMessage);
              break;
            case ErrorShowType.NOTIFICATION:
              feedbackNotification.open({
                title: errorCode,
                description: errorMessage,
              });
              break;
            case ErrorShowType.REDIRECT:
              redirectToUnifiedLogin();
              break;
            default:
              feedbackMessage.error(errorMessage);
          }
        }
      } else if (error.response) {
        if (error.response.status === 401) {
          expireManageSession();
          return;
        }
        const serverMsg =
          error.response.data?.errorMessage || error.response.data?.msg;
        feedbackMessage.error(
          serverMsg || `请求错误 (${error.response.status})`,
        );
      } else if (error.request) {
        feedbackMessage.error('服务连接异常，请稍后重试');
      } else {
        feedbackMessage.error('请求发送异常，请稍后重试');
      }
    },
  },
  requestInterceptors: [
    (config: RequestOptions) => {
      const token = config.cookieSessionOnly ? '' : getAuthToken();
      if (token) {
        config.headers = {
          ...config.headers,
          Authorization: `Bearer ${token}`,
        };
      }
      return config;
    },
  ],
  responseInterceptors: [],
};
