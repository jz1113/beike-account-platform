import { getClientAccessToken,syncAppTokenCookie } from '@client/shared/api/apiToken';
import { httpConfig, requestSignal } from '@client/shared/config/http';
import { getWorkspaceSecret,syncWorkspaceCookie } from '@client/shared/api/workspaceClient';

export { getClientAccessToken,setClientAccessToken,syncAppTokenCookie } from '@client/shared/api/apiToken';

/** 开发或反代场景下的 API 基址；同源部署时为空。 */
const apiBase = httpConfig.apiBase;

function getApiBase(): string {
  return apiBase;
}

function resolveApiUrl(input: RequestInfo | URL): RequestInfo | URL {
  const base = getApiBase();
  if (!base) return input;

  if (typeof input === 'string') {
    if (input.startsWith('/api') || input.startsWith('/storage')) return `${base}${input}`;
    return input;
  }

  if (input instanceof URL && (input.pathname.startsWith('/api') || input.pathname.startsWith('/storage'))) {
    return new URL(`${base}${input.pathname}${input.search}`);
  }

  if (typeof Request !== 'undefined' && input instanceof Request) {
    try {
      const urlObj = new URL(input.url);
      if (urlObj.pathname.startsWith('/api') || urlObj.pathname.startsWith('/storage')) {
        return new Request(new URL(`${base}${urlObj.pathname}${urlObj.search}`), input);
      }
    } catch {
      /* ignore invalid URL */
    }
  }

  return input;
}

/**
 * 为无法自定义 Header 的媒体标签生成代理 URL。
 * 优先依赖已同步的 app_token Cookie；不再附加长期 access token query。
 */
export function proxyMediaUrl(
  rawUrl?: string | null,
  opts?: { asVideo?: boolean; asAudio?: boolean; thumb?: boolean; width?: number }
): string {
  if (!rawUrl) return '';
  if (rawUrl.startsWith('//')) rawUrl = `https:${rawUrl}`;
  if (rawUrl.startsWith('data:') || rawUrl.startsWith('blob:')) {
    return rawUrl;
  }
  if (rawUrl.startsWith('/storage')) {
    const base = getApiBase();
    return base ? `${base}${rawUrl}` : rawUrl;
  }
  if (rawUrl.startsWith('http://') || rawUrl.startsWith('https://')) {
    try {
      const parsed = new URL(rawUrl);
      const base = getApiBase();
      const origin = typeof window !== 'undefined' ? window.location.origin : undefined;
      const apiOrigin = base ? new URL(base, origin).origin : origin;
      const localMediaPath = parsed.pathname.startsWith('/storage/') ||
        ['/api/system/proxy-image', '/api/system/proxy-video'].includes(parsed.pathname);
      if ((parsed.origin === origin || parsed.origin === apiOrigin) && localMediaPath) {
        const path = `${parsed.pathname}${parsed.search}${parsed.hash}`;
        return base ? `${base}${path}` : path;
      }
    } catch {}
  }
  if (rawUrl.startsWith('/')) {
    return rawUrl;
  }
  syncAppTokenCookie();
  syncWorkspaceCookie();
  const mediaFlag = opts?.asVideo ? '&as=video' : opts?.asAudio ? '&as=audio' : '';
  const thumbFlag = opts?.thumb ? '&thumb=1' : '';
  const widthFlag = opts?.width ? `&w=${opts.width}` : '';
  const path = `/api/system/proxy-image?url=${encodeURIComponent(rawUrl)}${mediaFlag}${thumbFlag}${widthFlag}`;
  const base = resolveApiUrl(path);
  return typeof base === 'string' ? base : path;
}

/** Request a grid-sized image from either the media proxy or the local file handler. */
export function mediaThumbnailUrl(url: string, width: number): string {
  const source = proxyMediaUrl(url, { thumb: true, width });
  if (source.startsWith('/storage/') || /^https?:\/\/[^/]+\/storage\//i.test(source)) {
    const local = new URL(source, window.location.origin);
    local.searchParams.set('thumb', '1');
    local.searchParams.set('w', String(width));
    return local.href;
  }
  return source;
}

export function apiHeaders(extra?: HeadersInit): Headers {
  const headers = new Headers(extra || {});
  if (!import.meta.env.PROD && !headers.has('x-app-token')) {
    const token = getClientAccessToken();
    if (token) headers.set('x-app-token', token);
  }
  if (!headers.has('x-workspace-token')) {
    const workspace = getWorkspaceSecret();
    if (workspace) headers.set('x-workspace-token', workspace);
  }
  return headers;
}

/** 统一带鉴权的浏览器 fetch。 */
export async function apiFetch(input: RequestInfo | URL, init?: RequestInit, onDispatch?: () => void): Promise<Response> {
  const callerSignal = init?.signal ?? (typeof Request !== 'undefined' && input instanceof Request ? input.signal : undefined);
  callerSignal?.throwIfAborted();
  const target = resolveApiUrl(input);
  const origin = typeof window !== 'undefined' && window.location?.origin || 'http://localhost';
  const apiOrigin = new URL(getApiBase() || origin, origin).origin;
  const url = new URL(typeof target === 'string' ? target : target instanceof URL ? target.href : target.url, origin);
  if (url.protocol === 'blob:' || url.protocol === 'data:') {
    onDispatch?.();
    return fetch(target, init);
  }
  if (url.origin !== origin && url.origin !== apiOrigin) throw new Error('不能向外部地址发送应用凭证');
  syncAppTokenCookie();
  syncWorkspaceCookie();

  const headers = apiHeaders(init?.headers);
  if (init?.body instanceof FormData && headers.has('Content-Type')) {
    headers.delete('Content-Type');
  }
  const signal = requestSignal(url.pathname, callerSignal, init);
  signal.throwIfAborted();
  onDispatch?.();
  return fetch(target, { ...init, headers, signal });
}
