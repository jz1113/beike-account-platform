import { createElement, type ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';

const authState = vi.hoisted(() => ({
  ready: true,
  authenticated: false,
  user: null,
  quota: null,
  enterpriseMode: false,
  refresh: vi.fn(),
  signOut: vi.fn(),
  openAuthModal: vi.fn(),
}));

vi.mock('@client/shared/hooks/useAuthSession', () => ({
  useAuthSession: () => authState,
  refreshAuthSession: vi.fn(async () => authState),
  setAuthSessionState: vi.fn(),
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
  authState.enterpriseMode = false;
  vi.unstubAllGlobals();
});

describe('AuthFormCard', () => {
  it('allows an existing account to sign in with email and password', () => {
    const html = renderToStaticMarkup(createElement(AuthFormCard, {}));
    expect(html).toContain('欢迎使用贝壳AGI');
    expect(html).toContain('请输入邮箱地址');
    expect(html).toContain('请输入登录密码');
    expect(html).not.toMatch(/验证码|注册|忘记密码/);
    expect(html).toContain('《服务条款》');
    expect(html).toContain('《隐私政策》');
    expect(html).toContain('href="/terms"');
    expect(html).toContain('href="/privacy"');
    expect(html).toContain('target="_blank"');
  });

  it('accepts employee numbers, phone numbers and authorized email in enterprise mode', () => {
    authState.enterpriseMode = true;
    const html = renderToStaticMarkup(createElement(AuthFormCard, {}));
    expect(html).toContain('aria-label="内部工号、手机号或邮箱"');
    expect(html).toMatch(/autocomplete="username"/i);
    expect(html).not.toContain('role="checkbox"');
  });
});

describe('AuthDialog', () => {
  it('renders nothing when closed and renders two-column modal shell when open', () => {
    vi.stubGlobal('document', { body: {} });
    expect(
      renderToStaticMarkup(createElement(AuthDialog, { open: false, onClose: vi.fn() })),
    ).toBe('');

    const openHtml = renderToStaticMarkup(
      createElement(AuthDialog, { open: true, onClose: vi.fn() }),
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
    expect(termsHtml).toContain('登录');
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
    expect(privacyHtml).toContain('账号标识、加密密码凭证及创作者昵称');
  });
});
