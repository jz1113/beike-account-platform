import { beforeEach, describe, expect, it, vi } from 'vitest';

const apiRequestMock = vi.fn();

vi.mock('@client/shared/api/apiRequest', () => ({
  apiRequest: (...args: unknown[]) => apiRequestMock(...args),
}));

import {
  AuthApiError,
  bindRelayKey,
  fetchAuthMe,
  loginWithPassword,
  updateUserProfile,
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
      }),
    );
    const anon = await fetchAuthMe();
    expect(anon.authenticated).toBe(false);
    expect(anon.user).toBeNull();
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
      }),
    );
    const signedIn = await fetchAuthMe();
    expect(signedIn.authenticated).toBe(true);
    expect(signedIn.user?.email).toBe('creator@example.com');
    expect(signedIn.quota?.pointsAvailable).toBe(88.5);
  });

  it.each(['creator@example.com', 'EMP123', '13800000000'])('submits the existing login account %s with its password', async account => {
    apiRequestMock.mockResolvedValueOnce(jsonResponse({
      success: true, authenticated: true, enterpriseMode: true, user: { id: 'existing' },
    }));
    const session = await loginWithPassword(account, 'example-pass');
    expect(apiRequestMock).toHaveBeenCalledWith('POST', '/api/auth/login/password', {
      credentials: 'include', json: { account, password: 'example-pass' },
    });
    expect(session.user?.id).toBe('existing');
    expect(session.enterpriseMode).toBe(true);
  });

  it('keeps the current account email editable in the profile', async () => {
    const email = 'creator@example.com';
    apiRequestMock.mockResolvedValueOnce(jsonResponse({ success: true, user: { id: 'existing', email } }));
    expect((await updateUserProfile({ email })).email).toBe(email);
    expect(apiRequestMock).toHaveBeenCalledWith('PUT', '/api/auth/user/profile', {
      credentials: 'include', json: { email },
    });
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

  it('rejects non-JSON 200 gateway pages and incomplete session payloads', async () => {
    apiRequestMock.mockResolvedValueOnce(
      new Response('<html>bad gateway</html>', {
        status: 200,
        headers: { 'Content-Type': 'text/html' },
      }),
    );
    await expect(
      loginWithPassword('a@example.com', 'password123'),
    ).rejects.toMatchObject({
      status: 200,
      message: '服务端响应格式异常，请刷新页面后重试',
    });

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({ success: true, authenticated: true, user: null }, 201),
    );
    await expect(
      loginWithPassword('a@example.com', 'password123'),
    ).rejects.toMatchObject({
      status: 201,
      message: '登录会话响应不完整，请刷新重试',
    });
  });
});
