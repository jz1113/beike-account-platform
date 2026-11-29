// 生产 API 使用 Go 签发的 HttpOnly Cookie。托管入口由 HTTPS、Nginx 认证和 Go 端口隔离保护。
// localStorage 只保存过期时间元数据，访问令牌工具会清理旧明文令牌。

import { readCookie, writeCookie } from '@client/shared/api/cookies';

const TOKEN_COOKIE_NAME = 'app_token';
const TOKEN_META_PREFIX = 'app_token_meta_';
const DEFAULT_DEV_TOKEN = 'azhuo-local-dev';
const TOKEN_TTL_SECONDS = 60 * 60 * 24 * 30; // 30 天

interface TokenMeta {
  expiresAt: number;
}

function readMeta(): TokenMeta | null {
  if (typeof window === 'undefined') return null;
  try {
    const raw = localStorage.getItem(`${TOKEN_META_PREFIX}expires_at`);
    if (!raw) return null;
    const expiresAt = Number(raw);
    if (!Number.isFinite(expiresAt)) return null;
    return { expiresAt };
  } catch {
    return null;
  }
}

function writeMeta(): void {
  if (typeof window === 'undefined') return;
  try {
    const expiresAt = Date.now() + TOKEN_TTL_SECONDS * 1000;
    localStorage.setItem(`${TOKEN_META_PREFIX}expires_at`, String(expiresAt));
  } catch {
    /* storage disabled */
  }
}

let clearedLegacyStorage: unknown = null;

// 每个 Storage 实例最多尝试清理一次旧明文令牌。
function clearLegacyToken(): void {
  if (typeof window === 'undefined' || typeof localStorage === 'undefined') return;
  if (clearedLegacyStorage === localStorage) return;
  try {
    clearedLegacyStorage = localStorage;
    localStorage.removeItem('app_access_token');
  } catch {
    /* ignore */
  }
}

/** 已过期时返回空串。开发注入优先，其余依次读取客户端 Cookie、注入令牌和本机兜底。 */
export function getClientAccessToken(): string {
  if (typeof window === 'undefined') return DEFAULT_DEV_TOKEN;
  clearLegacyToken();

  const meta = readMeta();
  if (meta && meta.expiresAt > 0 && Date.now() > meta.expiresAt) {
    try { localStorage.removeItem(`${TOKEN_META_PREFIX}expires_at`); } catch { /* ignore */ }
    writeCookie(TOKEN_COOKIE_NAME, '', 0);
    return '';
  }

  const envToken = import.meta.env.VITE_APP_ACCESS_TOKEN?.trim();
  // 用本次开发服务注入的令牌覆盖旧 Cookie，避免重启后收到 401。
  if (import.meta.env.DEV && envToken) {
    const cookieToken = readCookie(TOKEN_COOKIE_NAME)?.trim();
    if (cookieToken !== envToken) writeCookie(TOKEN_COOKIE_NAME, envToken, TOKEN_TTL_SECONDS);
    return envToken;
  }

  const cookieToken = readCookie(TOKEN_COOKIE_NAME);
  if (cookieToken && cookieToken.trim()) return cookieToken.trim();

  if (envToken) return envToken;

  return DEFAULT_DEV_TOKEN;
}

/**
 * 同步开发或旧部署的客户端可读 Cookie 与过期元数据。
 * 生产 HttpOnly Cookie 由 Go 签发，不能由此函数读取或替换。
 */
export function setClientAccessToken(_token: string): void {
  if (typeof window === 'undefined') return;
  writeMeta();
  // 仅兼容客户端可读 Cookie；生产请求依赖服务端签发的 HttpOnly Cookie。
  writeCookie(TOKEN_COOKIE_NAME, _token.trim(), TOKEN_TTL_SECONDS);
}

export function syncAppTokenCookie(): void {
  if (typeof window === 'undefined' || import.meta.env.PROD) return;
  const token = getClientAccessToken();
  if (!token) {
    writeCookie(TOKEN_COOKIE_NAME, '', 0);
    return;
  }
  if (!readMeta()) {
    writeMeta();
  }
  if (token !== DEFAULT_DEV_TOKEN && readCookie(TOKEN_COOKIE_NAME)?.trim() !== token) {
    writeCookie(TOKEN_COOKIE_NAME, token, TOKEN_TTL_SECONDS);
  }
}
