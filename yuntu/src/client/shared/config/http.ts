import { z } from 'zod';

const duration = z.coerce.number().int().positive().max(7_200_000);
const baseUrl = z.string().trim().default('').refine(value => {
  if (!value) return true;
  if (value.startsWith('/') && !value.startsWith('//')) return true;
  try {
    const url = new URL(value);
    return ['http:', 'https:'].includes(url.protocol) && !url.username && !url.password && !url.search && !url.hash;
  } catch { return false; }
}, 'VITE_API_BASE 必须是有效的 HTTP(S) 地址或站内路径');

export function parseHttpConfig(env: Record<string, unknown>) {
  const value = z.object({
    apiBase: baseUrl,
    requestTimeoutMs: duration.default(1_200_000),
    streamTimeoutMs: duration.default(7_200_000),
    streamIdleTimeoutMs: duration.default(300_000),
    uploadTimeoutMs: duration.optional(),
    pollTimeoutMs: duration.optional(),
    emailCodeTimeoutMs: duration.default(45_000),
    authTimeoutMs: duration.default(15_000),
  }).parse({
    apiBase: env.VITE_API_BASE || '',
    requestTimeoutMs: env.VITE_API_REQUEST_TIMEOUT_MS || undefined,
    streamTimeoutMs: env.VITE_API_STREAM_TIMEOUT_MS || undefined,
    streamIdleTimeoutMs: env.VITE_API_STREAM_IDLE_TIMEOUT_MS || undefined,
    uploadTimeoutMs: env.VITE_API_UPLOAD_TIMEOUT_MS || undefined,
    pollTimeoutMs: env.VITE_API_POLL_TIMEOUT_MS || undefined,
    emailCodeTimeoutMs: env.VITE_API_EMAIL_CODE_TIMEOUT_MS || undefined,
    authTimeoutMs: env.VITE_API_AUTH_TIMEOUT_MS || undefined,
  });
  return {
    ...value,
    uploadTimeoutMs: value.uploadTimeoutMs ?? value.requestTimeoutMs,
    pollTimeoutMs: value.pollTimeoutMs ?? value.requestTimeoutMs,
  };
}

export const httpConfig = Object.freeze(parseHttpConfig(import.meta.env));

const pollingPaths = new Set([
  '/api/generate/audio', '/api/generate/image', '/api/generate/video',
  '/api/generate/depth-image', '/api/generate/depth-video',
  '/api/generate/canvas-text', '/api/generate/canvas-specialized',
]);
const uploadPaths = new Set(['/api/assistant/media', '/api/assets/storage/upload']);

export function requestTimeout(path: string, init?: RequestInit): number {
  const method = init?.method?.toUpperCase() ?? 'GET';
  if (path.includes('/assistant/turn/') || path.includes('/stream')) {
    return httpConfig.streamTimeoutMs;
  }
  if (path === '/api/auth/email/send-code') return Math.min(httpConfig.requestTimeoutMs, httpConfig.emailCodeTimeoutMs);
  if (path.startsWith('/api/auth/') || path.startsWith('/api/admin/auth/')) {
    return Math.min(httpConfig.requestTimeoutMs, httpConfig.authTimeoutMs);
  }
  if (init?.body instanceof FormData || method === 'POST' && uploadPaths.has(path)) return httpConfig.uploadTimeoutMs;
  if (method === 'GET' && pollingPaths.has(path)) return httpConfig.pollTimeoutMs;
  return httpConfig.requestTimeoutMs;
}

/** Keep cancellation active while the response body or SSE stream is consumed. */
export function requestSignal(path: string, caller?: AbortSignal | null, init?: RequestInit): AbortSignal {
  const timeout = AbortSignal.timeout(requestTimeout(path, init));
  return caller ? AbortSignal.any([caller, timeout]) : timeout;
}
