import { createElement, type ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';

const authState = vi.hoisted(() => ({
  ready: true,
  authenticated: true,
  user: {
    id: 'user_1',
    email: '2363950185@qq.com',
    nickname: '金金金',
    role: 'user',
    status: 'active',
  },
  quota: {
    hasActiveKey: true,
    keyId: 'key_1',
    keyPrefix: 'sk-bk-82b0...a95a',
    keyName: '默认算力 Key',
    pointsAvailable: 199.71,
    pointsReserved: 0,
    pointsUsed: 0.29,
    pointsTotal: 200,
    expiresAt: '2026-12-31T23:59:59Z',
    billingPreference: 'relay_first' as const,
  },
  authPolicy: {
    requireEmailCodeOnRegister: false,
    smtpConfigured: false,
  },
  refresh: vi.fn(async () => {}),
  signOut: vi.fn(async () => {}),
  openAuthModal: vi.fn(),
}));

vi.mock('@client/shared/hooks/useAuthSession', () => ({
  useAuthSession: () => authState,
  refreshAuthSession: vi.fn(async () => authState),
}));

vi.mock('@client/shared/api/authClient', async (original) => ({
  ...(await original<typeof import('@client/shared/api/authClient')>()),
  fetchRelayAccount: vi.fn(async () => ({
    user: authState.user,
    quota: authState.quota,
    keys: [],
    recentLogs: [],
  })),
}));

vi.mock('react-dom', async (original) => ({
  ...(await original<typeof import('react-dom')>()),
  createPortal: (child: ReactNode) => child,
}));

import { PlatformRelayKeyCard } from './PlatformRelayKeyCard';
import { PlatformQuotaModal } from './PlatformQuotaModal';

afterEach(() => {
  authState.authenticated = true;
  authState.quota.hasActiveKey = true;
  authState.quota.pointsAvailable = 199.71;
  vi.unstubAllGlobals();
});

describe('PlatformRelayKeyCard', () => {
  it('only shows streamlined status and key binding form without removed controls', () => {
    const html = renderToStaticMarkup(createElement(PlatformRelayKeyCard));
    expect(html).toContain('贝壳后台算力 API');
    expect(html).toContain('已连接');
    expect(html).toContain('验证并绑定激活');
    expect(html).not.toContain('刷新状态');
    expect(html).not.toContain('积分与流水');
    expect(html).not.toContain('sk-bk-82b0...a95a');
    expect(html).not.toContain('后台任务默认调用策略');
    expect(html).not.toContain('防误换保护');
    expect(html).not.toContain('2363950185@qq.com');
    expect(html).not.toContain('退出登录');
    expect(html).not.toContain('近期算力扣费明细');
    expect(html).not.toContain('当前可用积分');
  });

  it('prompts login cleanly when unauthenticated', () => {
    authState.authenticated = false;
    const html = renderToStaticMarkup(createElement(PlatformRelayKeyCard));
    expect(html).toContain('登录后绑定后台算力 Key');
    expect(html).not.toContain('sk-bk-82b0...a95a');
  });
});

describe('PlatformQuotaModal', () => {
  it('renders nothing when closed', () => {
    const html = renderToStaticMarkup(
      createElement(PlatformQuotaModal, { open: false, onClose: vi.fn() }),
    );
    expect(html).toBe('');
  });

  it('renders platform points summary, conversion rule, custom filter, and 3-column call history table when open', () => {
    vi.stubGlobal('document', { body: {} });
    const html = renderToStaticMarkup(
      createElement(PlatformQuotaModal, {
        open: true,
        onClose: vi.fn(),
      }),
    );
    expect(html).toContain('平台积分与调用');
    expect(html).toContain('199.71');
    expect(html).toContain('¥1 = 10 积分 · 失败自动退回');
    expect(html).toContain('全部');
    expect(html).not.toContain('<select');
    expect(html).toContain('调用项目');
    expect(html).toContain('创建时间');
    expect(html).toContain('积分变化');
    expect(html).not.toContain('<span>状态</span>');
    expect(html).not.toContain('Key: sk-bk-82b0...a95a');
  });
});
