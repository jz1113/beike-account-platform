import type { RequestOptions } from '@@/plugin-request/request';
import type { RequestConfig } from '@umijs/max';
import { history } from '@umijs/max';
import { Modal, message, notification } from 'antd';
import { clearWorkspaceTabsStorage } from '@/components/WorkspaceTabs';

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
              history.push('/user/login');
              break;
            default:
              message.error(errorMessage);
          }
        }
      } else if (error.response) {
        if (error.response.status === 401) {
          setAuthToken('');
          Modal.destroyAll();
          clearWorkspaceTabsStorage();
          registeredAuthCleaner?.();
          if (window.location.pathname !== '/user/login') {
            history.replace('/user/login');
          }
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
