import { expect, fixtureAuthSession, test } from './browser-fixtures';

let signedIn = false;

test.beforeEach(async ({ page }) => {
  signedIn = false;
  await page.route('**/api/auth/me', route => route.fulfill({
    json: signedIn
      ? {
          success: true,
          ...fixtureAuthSession,
          authPolicy: { requireEmailCodeOnRegister: false, smtpConfigured: true },
        }
      : {
          success: true,
          authenticated: false,
          user: null,
          quota: null,
          authPolicy: { requireEmailCodeOnRegister: false, smtpConfigured: true },
        },
  }));
});

for (const pathname of ['/', '/portal']) {
  test(`guest ${pathname} opens the portal without auto-popping auth modal`, async ({ page }) => {
    await page.goto(pathname);
    await expect(page.getByRole('heading', { level: 1 })).toContainText('灵感输入');
    await expect(page.getByRole('dialog', { name: '贝壳AGI账号登录与注册' })).toHaveCount(0);
    await page.reload();
    await expect(page.getByRole('heading', { level: 1 })).toContainText('多模协同');
    await expect(page).toHaveURL(new RegExp(`${pathname === '/' ? '/' : '/portal'}$`));
  });
}

test('portal login opens modal overlay instead of a standalone page and supports mode switching', async ({ page }) => {
  await page.goto('/');
  const portalHeading = page.getByRole('heading', { level: 1 });
  await expect(portalHeading).toContainText('灵感输入');

  await page.locator('header').getByRole('button', { name: '登录', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '贝壳AGI账号登录与注册' });
  await expect(dialog).toBeVisible();
  await expect(page).toHaveURL(/\/$/);
  await expect(dialog.getByRole('heading', { name: '欢迎使用贝壳AGI', exact: true })).toBeVisible();
  await expect(portalHeading).toContainText('灵感输入');

  await dialog.getByRole('button', { name: '通过邮箱验证码登录' }).click();
  await expect(dialog.getByRole('button', { name: '发送验证码' })).toBeVisible();

  await dialog.getByRole('button', { name: '立即免费注册' }).click();
  await expect(dialog.getByRole('heading', { name: '欢迎注册贝壳AGI', exact: true })).toBeVisible();

  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(portalHeading).toContainText('灵感输入');
  await page.goBack();
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('heading', { name: '欢迎使用贝壳AGI', exact: true })).toBeVisible();
  await page.goForward();
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(/\/$/);
});

test('legacy /login and guest workspace deep links open the auth modal over the portal', async ({ page }) => {
  await page.goto('/login');
  const dialog = page.getByRole('dialog', { name: '贝壳AGI账号登录与注册' });
  await expect(page).toHaveURL(/\/$/);
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('heading', { name: '欢迎使用贝壳AGI', exact: true })).toBeVisible();

  await page.goto('/canvas');
  await expect(page).toHaveURL(/\/$/);
  await expect(dialog).toBeVisible();

  await page.route('**/api/auth/login/password', route => {
    signedIn = true;
    return route.fulfill({
      json: { success: true, ...fixtureAuthSession },
    });
  });
  await dialog.getByLabel('邮箱地址').fill('creator@fixture.local');
  await dialog.getByLabel('登录密码').fill('password123');
  await dialog.getByRole('checkbox', { name: '同意服务条款与隐私政策' }).click();
  await dialog.getByRole('button', { name: '登录', exact: true }).click();

  await expect(page).toHaveURL(/\/canvas$/);
  await expect(dialog).toHaveCount(0);
});

test('standalone /terms and /privacy pages render full legal content, switch cleanly, and support click-to-copy', async ({ page }) => {
  await page.goto('/');
  await page.locator('header').getByRole('button', { name: '登录', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '贝壳AGI账号登录与注册' });
  await expect(dialog.getByRole('link', { name: '《服务条款》' })).toHaveAttribute('href', '/terms');
  await expect(dialog.getByRole('link', { name: '《服务条款》' })).toHaveAttribute('target', '_blank');
  await expect(dialog.getByRole('link', { name: '《隐私政策》' })).toHaveAttribute('href', '/privacy');
  await expect(dialog.getByRole('link', { name: '《隐私政策》' })).toHaveAttribute('target', '_blank');

  await page.goto('/terms');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('贝壳AGI用户服务协议');
  await expect(page.getByRole('link', { name: '服务条款', exact: true })).toHaveAttribute('aria-current', 'page');

  await page.getByRole('button', { name: '2363950185@qq.com' }).first().click();
  await expect(page.getByRole('status')).toContainText('已添加到剪贴板');

  await page.getByRole('link', { name: '隐私政策', exact: true }).click();
  await expect(page).toHaveURL(/\/privacy$/);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('贝壳AGI隐私政策');
  await expect(page.getByRole('link', { name: '隐私政策', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('region', { name: /汇总表/ })).toBeVisible();
});
