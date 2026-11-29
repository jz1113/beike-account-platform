import { createElement, type ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';

const authState = vi.hoisted(() => ({
  ready: true,
  authenticated: false,
  user: null,
  quota: null,
  authPolicy: {
    requireEmailCodeOnRegister: false,
    smtpConfigured: false,
  },
  refresh: vi.fn(),
  signOut: vi.fn(),
  openAuthModal: vi.fn(),
}));

vi.mock('@client/shared/hooks/useAuthSession', () => ({
  useAuthSession: () => authState,
  refreshAuthSession: vi.fn(async () => authState),
  setAuthSessionState: vi.fn(),
  updateAuthPolicyState: vi.fn(),
}));

vi.mock('react-dom', async (original) => ({
  ...(await original<typeof import('react-dom')>()),
  createPortal: (child: ReactNode) => child,
}));

import { AuthApiError } from '@client/shared/api/authClient';
import { legalDocFromPathname } from '@client/app/routes';
import { LEGAL_PRIVACY_DOC } from '../model/legalPrivacyData';
import { LEGAL_TERMS_DOC } from '../model/legalTermsData';
import AuthDialog from './AuthDialog';
import AuthFormCard from './AuthFormCard';
import LegalDocumentView from './LegalDocumentView';
import { resolveAuthError } from './useAuthForm';

afterEach(() => {
  authState.authPolicy = {
    requireEmailCodeOnRegister: false,
    smtpConfigured: false,
  };
  vi.unstubAllGlobals();
});

describe('AuthFormCard', () => {
  it('renders password login with register fallback when SMTP is not configured', () => {
    const html = renderToStaticMarkup(
      createElement(AuthFormCard, { mode: 'login', onModeChange: vi.fn() }),
    );
    expect(html).toContain('欢迎使用贝壳AGI');
    expect(html).toContain('请输入邮箱地址');
    expect(html).toContain('请输入登录密码');
    expect(html).toContain('忘记密码');
    expect(html).toContain('免费注册贝壳AGI账号');
    expect(html).toContain('《服务条款》');
    expect(html).toContain('《隐私政策》');
    expect(html).toContain('href="/terms"');
    expect(html).toContain('href="/privacy"');
    expect(html).toContain('target="_blank"');
  });

  it('offers one-click email code login switch when SMTP is configured', () => {
    authState.authPolicy = {
      requireEmailCodeOnRegister: true,
      smtpConfigured: true,
    };
    const html = renderToStaticMarkup(
      createElement(AuthFormCard, { mode: 'login', onModeChange: vi.fn() }),
    );
    expect(html).toContain('通过邮箱验证码登录');
    expect(html).toContain('立即免费注册');
  });

  it('renders inline email code input in register mode when required by policy', () => {
    authState.authPolicy = {
      requireEmailCodeOnRegister: true,
      smtpConfigured: true,
    };
    const html = renderToStaticMarkup(
      createElement(AuthFormCard, { mode: 'register', onModeChange: vi.fn() }),
    );
    expect(html).toContain('欢迎注册贝壳AGI');
    expect(html).toContain('发送验证码');
    expect(html).toContain('注册并进入工作台');
  });

  it('renders reset password flow without redundant agreement checkbox', () => {
    authState.authPolicy = {
      requireEmailCodeOnRegister: false,
      smtpConfigured: true,
    };
    const html = renderToStaticMarkup(
      createElement(AuthFormCard, { mode: 'reset', onModeChange: vi.fn() }),
    );
    expect(html).toContain('重置登录密码');
    expect(html).toContain('确认重置并登录');
    expect(html).not.toContain('同意服务条款与隐私政策');
  });
});

describe('AuthDialog', () => {
  it('renders nothing when closed and renders two-column modal shell when open', () => {
    vi.stubGlobal('document', { body: {} });
    expect(
      renderToStaticMarkup(createElement(AuthDialog, { open: false, onClose: vi.fn() })),
    ).toBe('');

    const openHtml = renderToStaticMarkup(
      createElement(AuthDialog, { open: true, initialMode: 'login', onClose: vi.fn() }),
    );
    expect(openHtml).toContain('role="dialog"');
    expect(openHtml).not.toContain('单画布串联 16+');
    expect(openHtml).toContain('欢迎使用贝壳AGI');
    expect(openHtml).toContain('关闭登录弹窗');
  });
});

describe('resolveAuthError', () => {
  it('maps Safari network failures and timeouts to actionable Chinese diagnostics', () => {
    const safariNetwork = resolveAuthError(new TypeError('Load failed'));
    expect(safariNetwork.message).toBe('无法连接服务器，请检查网络连接或代理设置后重试');
    expect(safariNetwork.issue?.key).toBe('serviceErrors.network');

    const timeoutErr = resolveAuthError(new DOMException('The operation timed out.', 'TimeoutError'));
    expect(timeoutErr.message).toBe('认证请求超时，请检查网络或代理连接后重试');
    expect(timeoutErr.issue?.key).toBe('serviceErrors.timeout');

    const conflictErr = resolveAuthError(
      new AuthApiError('该邮箱已注册，请直接登录', 409, { code: 'EMAIL_ALREADY_REGISTERED' }),
    );
    expect(conflictErr.message).toBe('该邮箱已注册，请直接登录');
    expect(conflictErr.issue).toBeUndefined();

    const rateLimitErr = resolveAuthError(
      new AuthApiError('连续登录失败次数过多，请在 1 分钟后再试', 429, { retryAfterSec: 60 }),
    );
    expect(rateLimitErr.message).toBe('连续登录失败次数过多，请在 1 分钟后再试');
    expect(rateLimitErr.issue?.key).toBe('serviceErrors.rateLimit');
    expect(rateLimitErr.issue?.status).toBe(429);

    const warnErr = new AuthApiError('邮箱或密码错误，再错 1 次将触发短暂登录保护', 401, {
      remainingAttempts: 1,
    });
    expect(warnErr.remainingAttempts).toBe(1);
  });
});

describe('LegalDocumentView & legal docs', () => {
  it('resolves /terms and /privacy routes cleanly and removes legacy placeholders', () => {
    expect(legalDocFromPathname('/terms')).toBe('terms');
    expect(legalDocFromPathname('/privacy/')).toBe('privacy');
    expect(legalDocFromPathname('/login')).toBeNull();

    const serialized = JSON.stringify({ terms: LEGAL_TERMS_DOC, privacy: LEGAL_PRIVACY_DOC });
    expect(serialized).not.toContain('每象');
    expect(serialized).not.toContain('【请填写');
    expect(serialized).toContain('2363950185@qq.com');
    expect(serialized).toContain('18354116822');
    expect(serialized).toContain('2026年11月27日');
  });

  it('renders standalone terms and privacy views with accessible table and nav semantics', () => {
    const termsHtml = renderToStaticMarkup(
      createElement(LegalDocumentView, {
        docKey: 'terms',
        authenticated: false,
        user: null,
        onSwitchDoc: vi.fn(),
        onGoHome: vi.fn(),
        onOpenAuth: vi.fn(),
        onEnterWorkspace: vi.fn(),
      }),
    );
    expect(termsHtml).toContain('贝壳AGI用户服务协议');
    expect(termsHtml).toContain('登录 / 注册');
    expect(termsHtml).toContain('href="/terms" aria-current="page"');
    expect(termsHtml).toContain('2363950185@qq.com');
    expect(termsHtml).toContain('18354116822');

    const privacyHtml = renderToStaticMarkup(
      createElement(LegalDocumentView, {
        docKey: 'privacy',
        authenticated: false,
        user: null,
        onSwitchDoc: vi.fn(),
        onGoHome: vi.fn(),
        onOpenAuth: vi.fn(),
        onEnterWorkspace: vi.fn(),
      }),
    );
    expect(privacyHtml).toContain('贝壳AGI隐私政策');
    expect(privacyHtml).toContain('href="/privacy" aria-current="page"');
    expect(privacyHtml).toContain('role="region"');
    expect(privacyHtml).toContain('tabindex="0"');
    expect(privacyHtml).toContain('电子邮箱、加密密码凭证及创作者昵称');
  });
});
