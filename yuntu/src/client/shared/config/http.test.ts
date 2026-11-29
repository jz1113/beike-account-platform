import { describe, expect, it } from 'vitest';
import { parseHttpConfig, requestSignal, requestTimeout } from './http';

describe('HTTP runtime configuration', () => {
  it('retains same-origin defaults and rejects invalid explicit settings', () => {
    expect(parseHttpConfig({}).apiBase).toBe('');
    expect(parseHttpConfig({}).authTimeoutMs).toBe(15_000);
    for (const value of ['file:///tmp/a', 'https://secret@example.com', '//example.com']) {
      expect(() => parseHttpConfig({ VITE_API_BASE: value })).toThrow();
    }
    for (const value of ['oops', '0', '-1', '7200001']) {
      expect(() => parseHttpConfig({ VITE_API_REQUEST_TIMEOUT_MS: value })).toThrow();
    }
  });

  it('uses short auth timeouts for login/register while keeping 45s for email delivery', () => {
    expect(requestTimeout('/api/auth/register', { method: 'POST' })).toBeLessThanOrEqual(15_000);
    expect(requestTimeout('/api/auth/login/password', { method: 'POST' })).toBeLessThanOrEqual(15_000);
    expect(requestTimeout('/api/admin/auth/login', { method: 'POST' })).toBeLessThanOrEqual(15_000);
    expect(requestTimeout('/api/auth/email/send-code', { method: 'POST' })).toBe(45_000);
  });

  it('preserves an already aborted caller and its reason', () => {
    const controller = new AbortController();
    const reason = new Error('caller stopped');
    controller.abort(reason);
    const signal = requestSignal('/api/generate/image', controller.signal);
    expect(signal.aborted).toBe(true);
    expect(signal.reason).toBe(reason);
  });
});
