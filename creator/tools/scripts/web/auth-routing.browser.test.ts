import { expect, fixtureAuthSession, test } from './browser-fixtures';

let signedIn = false;

test.beforeEach(async ({ page }) => {
  signedIn = false;
  await page.route('**/api/auth/me', route => route.fulfill({
    json: signedIn ? fixtureAuthSession : { success: true, authenticated: false, user: null },
  }));
});

test('从管理端返回后，跟随系统的偏好仍实时响应系统切换', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('beike_agi_theme', 'system'));
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/');
  await expect(page.locator('header')).toBeVisible();
  const root = page.locator('html');
  await expect(root).toHaveCSS('color-scheme', 'dark');
  await page.emulateMedia({ colorScheme: 'light' });
  await expect(root).toHaveCSS('color-scheme', 'light');
  await expect(root).toHaveCSS('background-color', 'rgb(248, 250, 252)');
  await expect(page.locator('meta[name="theme-color"]')).toHaveAttribute('content', '#f8fafc');
  expect(await page.evaluate(() => localStorage.getItem('beike_agi_theme'))).toBe('system');
});

for (const pathname of ['/', '/portal']) {
  test(`guest ${pathname} opens the portal without auto-popping auth modal`, async ({ page }) => {
    await page.goto(pathname);
    await expect(page.getByRole('heading', { level: 1 })).toContainText('创意灵感');
    await expect(page.getByRole('dialog', { name: '贝壳AGI账号登录' })).toHaveCount(0);
    await page.reload();
    await expect(page.getByRole('heading', { level: 1 })).toContainText('无限画布');
    await expect(page).toHaveURL(new RegExp(`${pathname === '/' ? '/' : '/portal'}$`));
  });
}

test('门户弹窗只提供已有账号密码登录，关闭后支持浏览器前进后退', async ({ page }) => {
  await page.goto('/');
  const portalHeading = page.getByRole('heading', { level: 1 });
  await expect(portalHeading).toContainText('创意灵感');

  await page.locator('header').getByRole('button', { name: '登录', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '贝壳AGI账号登录' });
  await expect(dialog).toBeVisible();
  await expect(page).toHaveURL(/\/$/);
  await expect(dialog.getByRole('heading', { name: '欢迎使用贝壳AGI', exact: true })).toBeVisible();
  await expect(portalHeading).toContainText('创意灵感');

  await expect(dialog.getByLabel('邮箱地址')).toBeVisible();
  await expect(dialog.getByLabel('登录密码')).toBeVisible();
  await expect(dialog.getByRole('button', { name: /注册|验证码|找回密码/ })).toHaveCount(0);

  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(portalHeading).toContainText('创意灵感');
  await page.goBack();
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('heading', { name: '欢迎使用贝壳AGI', exact: true })).toBeVisible();
  await page.goForward();
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(/\/$/);
});

test('legacy /login and guest workspace deep links open the auth modal over the portal', async ({ page }) => {
  await page.goto('/login');
  const dialog = page.getByRole('dialog', { name: '贝壳AGI账号登录' });
  await expect(page).toHaveURL(/\/$/);
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('heading', { name: '欢迎使用贝壳AGI', exact: true })).toBeVisible();

  await page.goto('/canvas');
  await expect(page).toHaveURL(/\/$/);
  await expect(dialog).toBeVisible();

  await page.route('**/api/auth/login/password', route => {
    expect(route.request().postDataJSON()).toEqual({ account: 'creator@fixture.local', password: 'password123' });
    signedIn = true;
    return route.fulfill({
      json: { ...fixtureAuthSession },
    });
  });
  await dialog.getByLabel('邮箱地址').fill('creator@fixture.local');
  await dialog.getByLabel('登录密码').fill('password123');
  await dialog.getByRole('checkbox', { name: '同意服务条款与隐私政策' }).click();
  await dialog.getByRole('button', { name: '登录', exact: true }).click();

  await expect(page).toHaveURL(/\/canvas$/);
  await expect(dialog).toHaveCount(0);
});

test('旧注册与找回密码链接均无法打开自助表单', async ({ page }) => {
  for (const path of ['/register', '/reset-password']) {
    await page.goto(path);
    await expect(page.getByText('页面未找到', { exact: true })).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(0);
  }
  for (const mode of ['register', 'reset']) {
    await page.goto('/?auth=' + mode);
    await expect(page.getByRole('heading', { level: 1 })).toContainText('创意灵感');
    await expect(page.getByRole('dialog')).toHaveCount(0);
  }
});

test('standalone /terms and /privacy pages render full legal content, switch cleanly, and support click-to-copy', async ({ page }) => {
  await page.goto('/');
  await page.locator('header').getByRole('button', { name: '登录', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '贝壳AGI账号登录' });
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

for (const [legacy, target] of [
  ['/admin/channels', '/manage/ai/channels'],
  ['/ai/relay-channels', '/manage/ai/channels'],
  ['/tech/ai/relay-channels', '/manage/ai/channels'],
  ['/admin/users', '/manage/admin/users'],
  ['/ali/quark/accounts', '/manage/quark/accounts'],
]) {
  test(`旧入口 ${legacy} 保留查询与锚点跳转到对应管理页面`, async ({ page }) => {
    await page.route('**/manage/**', route => route.fulfill({ contentType: 'text/html', body: '<main></main>' }));
    await page.goto(legacy + '?from=bookmark#table');
    await expect(page).toHaveURL(url => url.pathname === target && url.search === '?from=bookmark' && url.hash === '#table');
  });
}

for (const [legacy, view] of [
  ['/admin/logs', 'billing'], ['/ai/billing-logs', 'billing'], ['/tech/ai/billing-logs', 'billing'],
  ['/admin/keys', 'keys'], ['/ai/keys', 'keys'], ['/tech/ai/keys', 'keys'], ['/tech/commercial', 'keys'],
]) {
  test(`旧入口 ${legacy} 进入对应渠道分栏并保留筛选和锚点`, async ({ page }) => {
    await page.route('**/manage/**', route => route.fulfill({ contentType: 'text/html', body: '<main></main>' }));
    await page.goto(legacy + '?view=storage&tab=keys&tab=list&filter=a&filter=b#results');
    await expect(page).toHaveURL(url => url.pathname === '/manage/ai/channels' &&
      url.search === `?view=${view}&tab=list&filter=a&filter=b` && url.hash === '#results');
  });
}
