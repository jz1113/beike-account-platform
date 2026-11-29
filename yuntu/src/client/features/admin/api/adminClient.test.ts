import { beforeEach, describe, expect, it, vi } from 'vitest';

const apiRequestMock = vi.fn();

vi.mock('@client/shared/api/apiRequest', () => ({
  apiRequest: (...args: unknown[]) => apiRequestMock(...args),
}));

import {
  AdminApiError,
  fetchAdminAuthPolicy,
  fetchAdminLogsPage,
  fetchAdminMe,
  formatAdminDateTime,
  loginAdmin,
  probeAdminChannelBalance,
  refundAdminReservation,
  replaceAdminKey,
  saveAdminAuthPolicy,
  saveAdminSMTP,
  syncAdminChannelBalance,
  syncAllAdminChannelBalances,
  updateAdminPassword,
} from './adminClient';
import {
  fetchAdminUsers,
  resetAdminUserPassword,
  unlockAdminUser,
  updateAdminUserStatus,
} from './adminUsersClient';
import { resolveAdminSettingsSectionFromPath, resolveAdminTabFromPath } from '../AdminWorkspaceView';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

describe('adminClient & AdminWorkspaceView routing', () => {
  beforeEach(() => {
    apiRequestMock.mockReset();
  });

  it('fetches current admin session with credentials include and passwordConfigured flag', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        authenticated: true,
        passwordConfigured: true,
        admin: { username: 'jinzhuo', expiresAt: '2026-11-16T00:00:00.000Z' },
      }),
    );

    const res = await fetchAdminMe();
    expect(res.authenticated).toBe(true);
    expect(res.passwordConfigured).toBe(true);
    expect(res.admin?.username).toBe('jinzhuo');
    expect(apiRequestMock).toHaveBeenCalledWith('GET', '/api/admin/auth/me', {
      credentials: 'include',
    });
  });

  it('throws AdminApiError with lockout retryAfterSec and remainingAttempts on failed login', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse(
        {
          success: false,
          error: '账号或密码错误',
          remainingAttempts: 3,
        },
        401,
      ),
    );

    await expect(loginAdmin('jinzhuo', 'wrong')).rejects.toMatchObject({
      name: 'Error',
      status: 401,
      remainingAttempts: 3,
    });

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse(
        {
          success: false,
          error: '尝试次数过多，请稍后再试',
          retryAfterSec: 900,
        },
        429,
      ),
    );

    try {
      await loginAdmin('jinzhuo', 'wrong');
      expect.unreachable('should throw AdminApiError');
    } catch (err) {
      expect(err).toBeInstanceOf(AdminApiError);
      const apiErr = err as AdminApiError;
      expect(apiErr.status).toBe(429);
      expect(apiErr.retryAfterSec).toBe(900);
    }
  });

  it('builds encoded query string for fetchAdminLogsPage', async () => {
    apiRequestMock.mockResolvedValueOnce(jsonResponse({ success: true, logs: [] }));

    const page = await fetchAdminLogsPage({
      model: 'gpt-4o',
      channelId: 'ch_1',
      status: 'failed',
      userId: 'usr_1',
      limit: 50,
    });
    expect(page).toEqual({ logs: [], total: 0 });
    expect(apiRequestMock).toHaveBeenCalledWith('GET', '/api/admin/logs', {
      credentials: 'include',
      search: '?model=gpt-4o&channelId=ch_1&status=failed&userId=usr_1&limit=50',
    });
  });

  it('passes pathParams for replaceAdminKey and preserves payload on saveAdminSMTP', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        newRawKey: 'sk-bk-new123',
        migratedPoints: 120.5,
        newKey: { id: 'key_2', keyPrefix: 'sk-bk-ne...' },
      }),
    );

    const replaced = await replaceAdminKey('key_1', '换发迁移');
    expect(replaced.newRawKey).toBe('sk-bk-new123');
    expect(replaced.migratedPoints).toBe(120.5);
    expect(apiRequestMock).toHaveBeenCalledWith(
      'POST',
      '/api/admin/keys/{id}/replace',
      expect.objectContaining({
        credentials: 'include',
        pathParams: { id: 'key_1' },
      }),
    );

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        smtp: {
          smtpHost: 'smtp.qq.com',
          smtpPort: 465,
          smtpSecure: 'ssl',
          smtpUser: 'noreply@qq.com',
          smtpFrom: 'noreply@qq.com',
          hasPassword: true,
          source: 'database',
        },
      }),
    );

    const smtp = await saveAdminSMTP({
      smtpHost: 'smtp.qq.com',
      smtpPort: 465,
      smtpSecure: 'ssl',
      smtpUser: 'noreply@qq.com',
      smtpFrom: 'noreply@qq.com',
    });
    expect(smtp.hasPassword).toBe(true);
    expect(smtp.smtpSecure).toBe('ssl');
  });

  it('resolves /admin subroutes accurately and falls back to overview', () => {
    expect(resolveAdminTabFromPath('/admin')).toBe('overview');
    expect(resolveAdminTabFromPath('/admin/')).toBe('overview');
    expect(resolveAdminTabFromPath('/admin/channels')).toBe('channels');
    expect(resolveAdminTabFromPath('/admin/plaza')).toBe('plaza');
    expect(resolveAdminTabFromPath('/admin/pricing')).toBe('plaza');
    expect(resolveAdminTabFromPath('/admin/pricing/detail')).toBe('plaza');
    expect(resolveAdminTabFromPath('/admin/keys')).toBe('keys');
    expect(resolveAdminTabFromPath('/admin/users')).toBe('users');
    expect(resolveAdminTabFromPath('/admin/logs')).toBe('logs');
    expect(resolveAdminTabFromPath('/admin/settings')).toBe('settings');
    expect(resolveAdminTabFromPath('/admin/smtp')).toBe('settings');
    expect(resolveAdminTabFromPath('/admin/account')).toBe('settings');
    expect(resolveAdminTabFromPath('/admin/policy')).toBe('settings');
    expect(resolveAdminSettingsSectionFromPath('/admin/settings')).toBe('account');
    expect(resolveAdminSettingsSectionFromPath('/admin/account')).toBe('account');
    expect(resolveAdminSettingsSectionFromPath('/admin/settings/account')).toBe('account');
    expect(resolveAdminSettingsSectionFromPath('/admin/smtp')).toBe('smtp');
    expect(resolveAdminSettingsSectionFromPath('/admin/settings/smtp')).toBe('smtp');
    expect(resolveAdminSettingsSectionFromPath('/admin/policy')).toBe('policy');
    expect(resolveAdminSettingsSectionFromPath('/admin/settings/policy')).toBe('policy');
    expect(resolveAdminSettingsSectionFromPath('/admin/settings/pricing')).toBe('pricing');
    expect(resolveAdminTabFromPath('/admin/unknown')).toBe('overview');
  });

  it('formats admin timestamps into local YYYY-MM-DD HH:mm:ss and calls manual reservation refund', async () => {
    const formatted = formatAdminDateTime('2026-11-15T12:30:45.000Z');
    expect(formatted).toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/);
    expect(formatAdminDateTime('')).toBe('—');

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({ success: true, message: '已人工核对并释放冻结预扣 12.50 点' }),
    );
    const refundRes = await refundAdminReservation('res_123');
    expect(refundRes.message).toBe('已人工核对并释放冻结预扣 12.50 点');
    expect(apiRequestMock).toHaveBeenCalledWith(
      'POST',
      '/api/admin/logs/reservations/{id}/refund',
      expect.objectContaining({
        credentials: 'include',
        pathParams: { id: 'res_123' },
      }),
    );
  });

  it('updates admin password and toggles registration auth policy', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({ success: true, message: '管理员密码已更新' }),
    );
    const pwdRes = await updateAdminPassword('12345678', 'NewStrongPass!99');
    expect(pwdRes.message).toBe('管理员密码已更新');
    expect(apiRequestMock).toHaveBeenCalledWith(
      'PUT',
      '/api/admin/auth/password',
      expect.objectContaining({
        credentials: 'include',
        json: {
          currentPassword: '12345678',
          newPassword: 'NewStrongPass!99',
        },
      }),
    );

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        authPolicy: { requireEmailCodeOnRegister: false, smtpConfigured: false },
      }),
    );
    const fetched = await fetchAdminAuthPolicy();
    expect(fetched).toEqual({
      requireEmailCodeOnRegister: false,
      smtpConfigured: false,
    });

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        authPolicy: { requireEmailCodeOnRegister: true, smtpConfigured: true },
      }),
    );
    const saved = await saveAdminAuthPolicy(true);
    expect(saved).toEqual({
      requireEmailCodeOnRegister: true,
      smtpConfigured: true,
    });
    expect(apiRequestMock).toHaveBeenLastCalledWith(
      'PUT',
      '/api/admin/system/auth-policy',
      expect.objectContaining({
        credentials: 'include',
        json: { requireEmailCodeOnRegister: true },
      }),
    );
  });

  it('resolves plaza route tab and queries paginated admin logs with time/token filters', async () => {
    expect(resolveAdminTabFromPath('/admin/plaza')).toBe('plaza');

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        total: 88,
        logs: [{ id: 'log_p1', model: 'gpt-5', status: 'success' }],
      }),
    );
    const page = await fetchAdminLogsPage({
      model: 'gpt-5',
      tokenName: 'VIP客户',
      startAt: '2026-11-01',
      endAt: '2026-11-17',
      limit: 20,
      offset: 40,
    });
    expect(page.total).toBe(88);
    expect(page.logs).toHaveLength(1);
    expect(apiRequestMock).toHaveBeenCalledWith(
      'GET',
      '/api/admin/logs',
      expect.objectContaining({
        credentials: 'include',
        search: expect.any(String),
      }),
    );
    const search = String((apiRequestMock.mock.calls[0][2] as { search?: string })?.search || '');
    expect(search).toContain('model=gpt-5');
    expect(search).toContain('tokenName=VIP%E5%AE%A2%E6%88%B7');
    expect(search).toContain('startAt=2026-11-01');
    expect(search).toContain('endAt=2026-11-17');
    expect(search).toContain('limit=20');
    expect(search).toContain('offset=40');

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        modeUsed: 'user_self',
        channel: { id: 'chn_1', balanceCnyCents: 1440 },
      }),
    );
    const singleSync = await syncAdminChannelBalance('chn_1');
    expect(singleSync.modeUsed).toBe('user_self');
    expect(singleSync.channel.balanceCnyCents).toBe(1440);
    expect(apiRequestMock).toHaveBeenLastCalledWith(
      'POST',
      '/api/admin/channels/{id}/sync-balance',
      { credentials: 'include', pathParams: { id: 'chn_1' } },
    );

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        synced: 2,
        failed: 0,
        skipped: 1,
        channels: [],
      }),
    );
    const allSync = await syncAllAdminChannelBalances();
    expect(allSync.synced).toBe(2);
    expect(allSync.skipped).toBe(1);
    expect(apiRequestMock).toHaveBeenLastCalledWith(
      'POST',
      '/api/admin/channels/sync-balances',
      { credentials: 'include' },
    );
  });

  it('probes channel balance in dryRun mode for both new (_probe) and existing channels', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        modeUsed: 'token_quota',
        endpointUsed: '/api/usage/token',
        unlimitedToken: true,
        usedCnyYuan: 12.5,
        message: '已识别为无限额度令牌（/api/usage/token）',
        channel: { id: '_probe' },
      }),
    );

    const newProbe = await probeAdminChannelBalance(null, {
      baseUrl: 'https://ai.comfly.org',
      billingCurrency: 'CNY',
      balanceQueryMode: 'token_quota',
      apiKeys: ['sk-test-123'],
    });
    expect(newProbe.unlimitedToken).toBe(true);
    expect(newProbe.endpointUsed).toBe('/api/usage/token');
    expect(apiRequestMock).toHaveBeenLastCalledWith(
      'POST',
      '/api/admin/channels/{id}/sync-balance',
      {
        credentials: 'include',
        pathParams: { id: '_probe' },
        json: {
          baseUrl: 'https://ai.comfly.org',
          billingCurrency: 'CNY',
          balanceQueryMode: 'token_quota',
          apiKeys: ['sk-test-123'],
          dryRun: true,
        },
      },
    );

    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        modeUsed: 'user_self',
        endpointUsed: '/api/user/self',
        balanceRaw: 10,
        balanceCnyCents: 7250,
        channel: { id: 'chn_99' },
      }),
    );

    const editProbe = await probeAdminChannelBalance('chn_99', {
      balanceQueryMode: 'user_self',
      upstreamUserId: '42',
      clearSystemToken: true,
    });
    expect(editProbe.balanceCnyCents).toBe(7250);
    expect(apiRequestMock).toHaveBeenLastCalledWith(
      'POST',
      '/api/admin/channels/{id}/sync-balance',
      {
        credentials: 'include',
        pathParams: { id: 'chn_99' },
        json: {
          balanceQueryMode: 'user_self',
          upstreamUserId: '42',
          clearSystemToken: true,
          dryRun: true,
        },
      },
    );
  });

  it('fetches users with lock metadata and calls unlock/reset-password/status endpoints', async () => {
    apiRequestMock.mockResolvedValueOnce(
      jsonResponse({
        success: true,
        stats: { totalUsers: 1, activeToday: 0, active7d: 0, boundKeys: 0 },
        users: [
          {
            id: 'usr_1',
            email: 'locked@qq.com',
            nickname: '测试用户',
            status: 'active',
            activeKeyId: '',
            keyPrefix: '',
            pointsAvailable: 0,
            pointsUsed: 0,
            activityTier: 'dormant',
            loginLockedUntil: '2026-11-27T17:00:00.000Z',
            loginFailures: 5,
            lastActiveAt: '',
            createdAt: '2026-11-20T00:00:00.000Z',
          },
        ],
      }),
    );

    const list = await fetchAdminUsers();
    expect(list.users[0]?.loginFailures).toBe(5);
    expect(list.users[0]?.loginLockedUntil).toBe('2026-11-27T17:00:00.000Z');

    apiRequestMock.mockResolvedValueOnce(jsonResponse({ success: true, message: '已解除该账号的登录限制' }));
    const unlocked = await unlockAdminUser('usr_1');
    expect(unlocked.message).toContain('解除');
    expect(apiRequestMock).toHaveBeenLastCalledWith('POST', '/api/admin/users/{id}/unlock', {
      credentials: 'include',
      pathParams: { id: 'usr_1' },
    });

    apiRequestMock.mockResolvedValueOnce(jsonResponse({ success: true, message: '已重置用户登录密码并解除登录限制' }));
    const reset = await resetAdminUserPassword('usr_1', 'NewPass#2026');
    expect(reset.message).toContain('重置');
    expect(apiRequestMock).toHaveBeenLastCalledWith('POST', '/api/admin/users/{id}/password', {
      credentials: 'include',
      pathParams: { id: 'usr_1' },
      json: { password: 'NewPass#2026' },
    });

    apiRequestMock.mockResolvedValueOnce(jsonResponse({ success: true }));
    await updateAdminUserStatus('usr_1', 'disabled');
    expect(apiRequestMock).toHaveBeenLastCalledWith('POST', '/api/admin/users/{id}/status', {
      credentials: 'include',
      pathParams: { id: 'usr_1' },
      json: { status: 'disabled' },
    });
  });
});
