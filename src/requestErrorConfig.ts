import type { RequestOptions } from '@@/plugin-request/request';
import type { RequestConfig } from '@umijs/max';
import { Modal, message, notification } from 'antd';
import { clearWorkspaceTabsStorage } from '@/components/WorkspaceTabs';
import { clearUnifiedSessionSnapshot } from '@/utils/sessionSnapshot';

export const TOKEN_STORAGE_KEY = 'meituan_novel_auth_token';

export function getAuthToken(): string {
  return (
    localStorage.getItem(TOKEN_STORAGE_KEY) ||
    sessionStorage.getItem(TOKEN_STORAGE_KEY) ||
    ''
  );
}

export function setAuthToken(token: string, persist = true): void {
  if (token) {
    if (persist) {
      localStorage.setItem(TOKEN_STORAGE_KEY, token);
      sessionStorage.removeItem(TOKEN_STORAGE_KEY);
    } else {
      sessionStorage.setItem(TOKEN_STORAGE_KEY, token);
      localStorage.removeItem(TOKEN_STORAGE_KEY);
    }
  } else {
    localStorage.removeItem(TOKEN_STORAGE_KEY);
    sessionStorage.removeItem(TOKEN_STORAGE_KEY);
  }
}

let registeredAuthCleaner: (() => void) | null = null;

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
  '/quark-account',
  '/meituan-novel',
  '/jd-graphic',
  '/jd-video',
  '/ai-center',
  '/account',
  '/user',
  '/admin',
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
    nextPath = '/manage/dashboard/workplace';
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
      : '/manage/dashboard/workplace';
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

export const errorConfig: RequestConfig = {
  errorConfig: {
    errorThrower: (res) => {
      const { success, data, errorCode, errorMessage, msg, showType } =
        res as unknown as ResponseStructure;
      if (success === false) {
        const finalMsg = errorMessage || msg || '请求失败';
        const error: any = new Error(finalMsg);
        error.name = 'BizError';
        error.info = { errorCode, errorMessage: finalMsg, showType, data };
        throw error;
      }
    },
    errorHandler: (error: any, opts: any) => {
      if (opts?.skipErrorHandler) throw error;
      if (error.name === 'BizError') {
        const errorInfo: ResponseStructure | undefined = error.info;
        if (errorInfo) {
          const { errorMessage, errorCode } = errorInfo;
          switch (errorInfo.showType) {
            case ErrorShowType.SILENT:
              break;
            case ErrorShowType.WARN_MESSAGE:
              message.warning(errorMessage);
              break;
            case ErrorShowType.ERROR_MESSAGE:
              message.error(errorMessage);
              break;
            case ErrorShowType.NOTIFICATION:
              notification.open({
                title: errorCode,
                description: errorMessage,
              });
              break;
            case ErrorShowType.REDIRECT:
              redirectToUnifiedLogin();
              break;
            default:
              message.error(errorMessage);
          }
        }
      } else if (error.response) {
        if (error.response.status === 401) {
          setAuthToken('');
          clearUnifiedSessionSnapshot();
          Modal.destroyAll();
          clearWorkspaceTabsStorage();
          registeredAuthCleaner?.();
          redirectToUnifiedLogin();
          return;
        }
        const serverMsg =
          error.response.data?.errorMessage || error.response.data?.msg;
        message.error(serverMsg || `请求错误 (${error.response.status})`);
      } else if (error.request) {
        message.error('服务连接异常，请稍后重试');
      } else {
        message.error('请求发送异常，请稍后重试');
      }
    },
  },
  requestInterceptors: [
    (config: RequestOptions) => {
      const token = getAuthToken();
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
