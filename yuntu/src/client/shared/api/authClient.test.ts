import { beforeEach, describe, expect, it, vi } from 'vitest';

const apiRequestMock = vi.fn();

vi.mock('@client/shared/api/apiRequest', () => ({
  apiRequest: (...args: unknown[]) => apiRequestMock(...args),
}));

import {
  AuthApiError,
  bindRelayKey,
  fetchAuthMe,
  loginWithCode,
  registerUser,
  resetPassword,
  sendEmailCode,
} from './authClient';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

describe('authClient', () => {
  beforeEach(() => {
    apiRequestMock.mockReset();
  });

  it('fetches anonymous and authenticated /api/auth/me states', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        authenticated: false,
        user: null,
        authPolicy: { requireEmailCodeOnRegister: false, smtpConfigured: false },
      }),
    );
    const anon = await fetchAuthMe();
    expect(anon.authenticated).toBe(false);
    expect(anon.user).toBeNull();
    expect(anon.authPolicy).toEqual({
      requireEmailCodeOnRegister: false,
      smtpConfigured: false,
    });

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        authenticated: true,
        user: {
          id: 'usr_1',
          email: 'creator@example.com',
          nickname: '林夏',
          status: 'active',
          workspaceId: 'ws_1',
          activeKeyId: 'key_1',
          lastActiveAt: '2026-11-15T00:00:00Z',
          createdAt: '2026-11-15T00:00:00Z',
        },
        quota: {
          hasActiveKey: true,
          keyPrefix: 'sk-bk-12...abcd',
          pointsAvailable: 88.5,
        },
        authPolicy: { requireEmailCodeOnRegister: true, smtpConfigured: true },
      }),
    );
    const signedIn = await fetchAuthMe();
    expect(signedIn.authenticated).toBe(true);
    expect(signedIn.user?.email).toBe('creator@example.com');
    expect(signedIn.quota?.pointsAvailable).toBe(88.5);
    expect(signedIn.authPolicy).toEqual({
      requireEmailCodeOnRegister: true,
      smtpConfigured: true,
    });
  });

  it('sends email verification code and immediately logs user in upon registration', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({ success: true, cooldownSec: 60, expiresInSec: 600 }),
    );
    const codeRes = await sendEmailCode('new@example.com', 'register');
    expect(codeRes.cooldownSec).toBe(60);

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        authenticated: true,
        user: {
          id: 'usr_2',
          email: 'new@example.com',
          nickname: '新作者',
          status: 'active',
          workspaceId: 'ws_2',
          activeKeyId: '',
          lastActiveAt: '2026-11-15T00:00:00Z',
          createdAt: '2026-11-15T00:00:00Z',
        },
        quota: { hasActiveKey: false },
      }, 201),
    );
    const reg = await registerUser({
      email: 'new@example.com',
      code: '123456',
      password: 'password123',
      nickname: '新作者',
    });
    expect(reg.authenticated).toBe(true);
    expect(reg.user?.activeKeyId).toBe('');
  });

  it('surfaces KEY_HAS_BALANCE_OR_ACTIVE_RESERVATION conflict when replacing key with remaining points', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse(
        {
          success: false,
          code: 'KEY_HAS_BALANCE_OR_ACTIVE_RESERVATION',
          error: '当前绑定的专属 Key 仍有余额或进行中任务，暂不支持自助替换',
        },
        409,
      ),
    );

    try {
      await bindRelayKey('sk-bk-another-key');
      expect.unreachable('should throw AuthApiError');
    } catch (err) {
      expect(err).toBeInstanceOf(AuthApiError);
      const authErr = err as AuthApiError;
      expect(authErr.status).toBe(409);
      expect(authErr.code).toBe('KEY_HAS_BALANCE_OR_ACTIVE_RESERVATION');
    }
  });

  it('sends reset code and completes password reset login', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({ success: true, cooldownSec: 60, expiresInSec: 600 }),
    );
    const codeRes = await sendEmailCode('user@example.com', 'reset');
    expect(codeRes.cooldownSec).toBe(60);

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        authenticated: true,
        user: {
          id: 'usr_1',
          email: 'user@example.com',
          nickname: '林夏',
          status: 'active',
          workspaceId: 'ws_1',
          activeKeyId: '',
          lastActiveAt: '2026-11-15T01:00:00Z',
          createdAt: '2026-11-15T00:00:00Z',
        },
        quota: { hasActiveKey: false },
      }),
    );
    const resetRes = await resetPassword({
      email: 'user@example.com',
      code: '654321',
      password: 'NewPassword456',
    });
    expect(resetRes.authenticated).toBe(true);
    expect(resetRes.user?.email).toBe('user@example.com');
  });

  it('supports direct registration without verification code when email code policy is disabled', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        authenticated: true,
        user: {
          id: 'usr_direct',
          email: 'direct@example.com',
          nickname: '免验证码用户',
          status: 'active',
          workspaceId: 'ws_direct',
          activeKeyId: '',
          lastActiveAt: '2026-11-15T02:00:00Z',
          createdAt: '2026-11-15T02:00:00Z',
        },
        quota: { hasActiveKey: false },
      }, 201),
    );

    const directRes = await registerUser({
      email: 'direct@example.com',
      password: 'password123',
      nickname: '免验证码用户',
    });
    expect(directRes.authenticated).toBe(true);
    expect(directRes.user?.email).toBe('direct@example.com');
    expect(apiRequestMock).toHaveBeenCalledWith(
      'POST',
      '/api/auth/register',
      expect.objectContaining({
        credentials: 'include',
        json: {
          email: 'direct@example.com',
          password: 'password123',
          nickname: '免验证码用户',
        },
      }),
    );
  });

  it('captures EMAIL_CODE_REQUIRED and latest authPolicy on registration error', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse(
        {
          success: false,
          code: 'EMAIL_CODE_REQUIRED',
          error: '请输入 6 位邮箱验证码',
          authPolicy: { requireEmailCodeOnRegister: true, smtpConfigured: true },
        },
        400,
      ),
    );

    try {
      await registerUser({
        email: 'needcode@example.com',
        password: 'password123',
      });
      expect.unreachable('should throw AuthApiError');
    } catch (err) {
      expect(err).toBeInstanceOf(AuthApiError);
      const authErr = err as AuthApiError;
      expect(authErr.status).toBe(400);
      expect(authErr.code).toBe('EMAIL_CODE_REQUIRED');
      expect(authErr.authPolicy).toEqual({
        requireEmailCodeOnRegister: true,
        smtpConfigured: true,
      });
    }
  });

  it('sends login code and signs in via /api/auth/login/code', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({ success: true, cooldownSec: 60, expiresInSec: 600 }),
    );
    const codeRes = await sendEmailCode('creator@example.com', 'login');
    expect(codeRes.cooldownSec).toBe(60);

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        authenticated: true,
        user: {
          id: 'usr_1',
          email: 'creator@example.com',
          nickname: '林夏',
          status: 'active',
          workspaceId: 'ws_1',
          activeKeyId: 'key_1',
          lastActiveAt: '2026-11-16T00:00:00Z',
          createdAt: '2026-11-15T00:00:00Z',
        },
        quota: { hasActiveKey: true, pointsAvailable: 120 },
      }),
    );
    const loginRes = await loginWithCode('creator@example.com', '884812');
    expect(loginRes.authenticated).toBe(true);
    expect(loginRes.user?.email).toBe('creator@example.com');
    expect(apiRequestMock).toHaveBeenLastCalledWith(
      'POST',
      '/api/auth/login/code',
      expect.objectContaining({
        credentials: 'include',
        json: { email: 'creator@example.com', code: '884812' },
      }),
    );
  });

  it('rejects non-JSON 200 gateway pages and incomplete session payloads', async () => {
    apiRequestMock.mockResolvedValueOnce(
      new Response('<html>bad gateway</html>', {
        status: 200,
        headers: { 'Content-Type': 'text/html' },
      }),
    );
    await expect(
      registerUser({ email: 'a@example.com', password: 'password123' }),
    ).rejects.toMatchObject({
      status: 200,
      message: '服务端响应格式异常，请刷新页面后重试',
    });

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({ success: true, authenticated: true, user: null }, 201),
    );
    await expect(
      registerUser({ email: 'a@example.com', password: 'password123' }),
    ).rejects.toMatchObject({
      status: 201,
      message: '登录会话响应不完整，请刷新重试',
    });
  });

  it('preserves EMAIL_ALREADY_REGISTERED code on 409 conflict', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse(
        {
          success: false,
          code: 'EMAIL_ALREADY_REGISTERED',
          error: '该邮箱已注册，请直接登录',
        },
        409,
      ),
    );
    await expect(
      registerUser({ email: 'dup@example.com', password: 'password123' }),
    ).rejects.toMatchObject({
      status: 409,
      code: 'EMAIL_ALREADY_REGISTERED',
      message: '该邮箱已注册，请直接登录',
    });
  });
});
