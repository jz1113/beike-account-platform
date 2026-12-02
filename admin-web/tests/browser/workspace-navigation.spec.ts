import { expect, test } from './management-fixture';

test('账号菜单切换主题时提报筛选与侧栏同步换色，刷新保留偏好', async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: 'light' });
  await page.route('**/api/quark/**', (route) => {
    const path = new URL(route.request().url()).pathname;
    const data =
      path.endsWith('/orgs') || path.endsWith('/groups')
        ? []
        : { items: [], total: 0 };
    return route.fulfill({ json: { success: true, data } });
  });
  await page.goto('/manage/quark/accounts');
  const track = page
    .getByRole('tablist')
    .filter({ has: page.getByRole('tab', { name: /全部账号/ }) });
  const selected = track.getByRole('tab', { selected: true });
  const sidebar = page.locator('aside').first();
  const colors = async () =>
    Promise.all(
      [track, selected, sidebar].map((item) =>
        item.evaluate((element) => getComputedStyle(element).backgroundColor),
      ),
    );
  await expect(selected).toBeVisible();
  const light = await colors();
  await page.locator('.beike-nav-account-name').click();
  await page.getByRole('button', { name: /切换为深色模式/ }).click();
  await expect(page.locator('html')).toHaveClass(/dark/);
  await expect
    .poll(async () => (await colors()).every((color, i) => color !== light[i]))
    .toBe(true);
  await page.reload();
  await expect(page.locator('html')).toHaveClass(/dark/);
  await expect(selected).toBeVisible();
  await expect
    .poll(async () => (await colors()).every((color, i) => color !== light[i]))
    .toBe(true);
  await page.locator('.beike-nav-account-name').click();
  await page.getByRole('button', { name: /切换为浅色模式/ }).click();
  await expect.poll(colors).toEqual(light);
});

test('停留在业务菜单时只准备目标页面，点击后沿用管理外壳', async ({ page }) => {
  const requests: string[] = [];
  page.on('request', (request) =>
    requests.push(new URL(request.url()).pathname),
  );
  await page.route('**/api/admin/system-status', (route) =>
    route.fulfill({ json: { success: true, data: {} } }),
  );
  await page.goto('/manage/');
  await page.getByText('平台业务', { exact: true }).first().click();
  await page.getByText('阿里业务', { exact: true }).first().click();
  await page.getByText('夸克引入', { exact: true }).first().click();
  const accounts = page.getByRole('link', { name: '账号提报' });
  await expect(accounts).toBeVisible();
  const accountScript = () =>
    requests.filter((path) => /pages_quark_accounts.*\.js$/.test(path));
  expect(accountScript()).toHaveLength(0);
  await accounts.focus();
  await expect.poll(accountScript).toHaveLength(1);
  expect(requests.some((path) => path.includes('pages_quark_highvalue'))).toBe(
    false,
  );
  const documentCount = await page.evaluate(() => performance.timeOrigin);
  const historyLength = await page.evaluate(() => window.history.length);
  await accounts.press('Enter');
  await expect(page).toHaveURL(/\/manage\/quark\/accounts$/);
  expect(await page.evaluate(() => performance.timeOrigin)).toBe(documentCount);
  expect(await page.evaluate(() => window.history.length)).toBe(
    historyLength + 1,
  );
  await page.goBack();
  await expect(page).toHaveURL(/\/manage\/$/);
});

test('顶栏直接切换管理页签，窄屏可滚动访问旧标签', async ({ page }) => {
  await page.route('**/api/**', (route) =>
    route.fulfill({
      json:
        new URL(route.request().url()).pathname === '/api/currentUser'
          ? {
              success: true,
              data: {
                userid: '123',
                name: '导航验收',
                role: 'admin',
                access: 'admin',
                deptCode: 'platform',
                orgId: 1,
                yuntuEnabled: true,
              },
            }
          : { success: true, data: {}, items: [], list: [] },
    }),
  );
  await page.addInitScript(() => {
    const key = 'beike_unified_tabs_v1_123';
    if (sessionStorage.getItem(key)) return;
    const manage = (path: string, title: string) => ({
      id: `manage:${path}`,
      surface: 'manage',
      href: path,
      managePath: path,
      title,
    });
    sessionStorage.setItem(
      key,
      JSON.stringify([
        {
          id: 'creator:canvas',
          surface: 'creator',
          href: '/canvas',
          title: '画布',
        },
        manage('/ai/billing-logs', '创作算力账单'),
        manage('/ai/keys', '算力卡密'),
        manage('/admin/settings', '注册与邮件设置'),
        manage('/admin/logs', '操作日志'),
        manage('/admin/users', '部门与账号'),
        manage('/dashboard/workplace', '工作台'),
        manage('/', '工作台'),
      ]),
    );
  });

  await page.setViewportSize({ width: 1540, height: 900 });
  await page.goto('/manage/');
  await expect(
    page.getByText('创作空间', { exact: true }).first(),
  ).toBeVisible();
  const strip = page.getByRole('navigation', { name: '已打开页面标签' });
  await expect(strip.getByRole('combobox')).toHaveCount(0);
  await expect(strip.locator('.beike-chrome-tab')).toHaveCount(4);
  await expect(
    strip.getByRole('button', { name: '渠道与密钥', exact: true }),
  ).toHaveCount(1);
  await expect(
    strip.getByRole('button', { name: /^(创作算力账单|算力卡密)$/ }),
  ).toHaveCount(0);
  await expect(
    strip.getByRole('button', { name: '画布', exact: true }),
  ).toHaveCount(0);
  const workplace = strip.getByRole('button', { name: '工作台', exact: true });
  const logs = strip.getByRole('button', { name: '操作日志', exact: true });

  await page.setViewportSize({ width: 390, height: 800 });
  await expect(workplace).toHaveAttribute('aria-current', 'page');
  await expect(workplace).toBeInViewport({ ratio: 1 });
  const track = strip.locator('.beike-chrome-scroll');
  await expect
    .poll(() => track.evaluate((node) => node.scrollLeft))
    .toBeGreaterThan(0);
  await track.hover();
  await page.mouse.wheel(-600, 0);
  await expect.poll(() => track.evaluate((node) => node.scrollLeft)).toBe(0);
  await logs.click();
  await expect(page).toHaveURL(/\/manage\/admin\/logs$/);
  await expect(logs).toHaveAttribute('aria-current', 'page');
  await expect(logs).toBeInViewport({ ratio: 1 });
});

for (const mode of [
  '创作账号',
  '旧版账号',
  '仅管理账号',
  '强制改密',
] as const) {
  test(`个人中心按权限和改密要求选择首屏：${mode}`, async ({ page }) => {
    const canCreate = mode !== '仅管理账号';
    const currentUser = {
      userid: '31',
      name: '账号测试员',
      role: canCreate ? 'admin' : 'biz_lead',
      bizLine: canCreate ? 'platform' : 'quark_supplier',
      orgId: canCreate ? 1 : 2,
      allowedProjects: ['quark_account'],
      ...(mode === '旧版账号' ? {} : { yuntuEnabled: canCreate }),
      mustChangePwd: mode === '强制改密',
    };
    let usageRequests = 0;
    await page.route('**/api/currentUser', (route) =>
      route.fulfill({ json: { success: true, data: currentUser } }),
    );
    await page.route('**/api/auth/profile', (route) =>
      route.fulfill({
        json: {
          success: true,
          data: { username: 'profile-test', nickname: currentUser.name },
        },
      }),
    );
    await page.route('**/api/relay/account', (route) => {
      usageRequests++;
      return route.fulfill({ json: { hasActiveKey: false, recentLogs: [] } });
    });
    await page.goto('/manage/quark/accounts');
    if (!currentUser.mustChangePwd) {
      await page.locator('.beike-nav-account-name').click();
      await page.getByRole('button', { name: '个人中心' }).click();
    }
    const dialog = page.getByRole('dialog', { name: '个人中心' });
    if (canCreate && !currentUser.mustChangePwd) {
      await expect(
        dialog.getByRole('radio', { name: '创作算力' }),
      ).toBeChecked();
      await expect.poll(() => usageRequests).toBe(1);
      await dialog.getByText('账号与安全', { exact: true }).click();
    } else {
      await expect(
        dialog.getByRole('radio', { name: '账号与安全' }),
      ).toBeChecked();
      expect(usageRequests).toBe(0);
    }
    if (currentUser.mustChangePwd) {
      await expect(dialog.getByLabel('当前登录密码')).toBeVisible();
    } else {
      await dialog.getByRole('button', { name: '编辑资料' }).click();
      await expect(
        dialog.getByRole('textbox', { name: '姓名 / 昵称' }),
      ).toHaveValue(currentUser.name);
    }
  });
}

test('侧边栏收起与展开时顶部品牌槽位、标签栏与侧栏宽度同步对齐', async ({
  page,
}) => {
  await page.route('**/api/quark/**', (route) => {
    const path = new URL(route.request().url()).pathname;
    const data =
      path.endsWith('/orgs') || path.endsWith('/groups')
        ? []
        : { items: [], total: 0 };
    return route.fulfill({ json: { success: true, data } });
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/manage/quark/accounts');

  const headerLogo = page.locator(
    '.ant-pro-global-header-logo:not(.ant-pro-global-header-logo-mobile)',
  );
  const sider = page.getByTestId('pro-layout-sider');
  const tabStrip = page.getByRole('navigation', { name: '已打开页面标签' });

  await expect(headerLogo.getByText('贝壳AGI', { exact: true })).toBeVisible();
  await expect
    .poll(async () => Math.round((await headerLogo.boundingBox())?.width ?? 0))
    .toBe(240);
  await expect
    .poll(async () => Math.round((await sider.boundingBox())?.width ?? 0))
    .toBe(240);
  await expect
    .poll(async () => Math.round((await tabStrip.boundingBox())?.x ?? 0))
    .toBeGreaterThanOrEqual(240);

  await page.getByRole('button', { name: '收起侧边栏' }).click();
  await expect(page).toHaveURL(/\/manage\/quark\/accounts$/);
  await expect
    .poll(() =>
      page.evaluate(() =>
        window.localStorage.getItem('beike.sidebar.collapsed'),
      ),
    )
    .toBe('true');
  await expect(headerLogo.getByText('贝壳AGI', { exact: true })).toHaveCount(0);
  await expect
    .poll(async () => Math.round((await headerLogo.boundingBox())?.width ?? 0))
    .toBe(64);
  await expect
    .poll(async () => Math.round((await sider.boundingBox())?.width ?? 0))
    .toBe(64);
  await expect
    .poll(async () => {
      const x = Math.round((await tabStrip.boundingBox())?.x ?? 0);
      return x >= 64 && x <= 76;
    })
    .toBe(true);

  await page.reload();
  await expect(headerLogo.getByText('贝壳AGI', { exact: true })).toHaveCount(0);
  await expect
    .poll(async () => Math.round((await headerLogo.boundingBox())?.width ?? 0))
    .toBe(64);
  await expect
    .poll(async () => Math.round((await sider.boundingBox())?.width ?? 0))
    .toBe(64);

  await page.getByRole('button', { name: '展开侧边栏' }).click();
  await expect(page).toHaveURL(/\/manage\/quark\/accounts$/);
  await expect
    .poll(() =>
      page.evaluate(() =>
        window.localStorage.getItem('beike.sidebar.collapsed'),
      ),
    )
    .toBe('false');
  await expect(headerLogo.getByText('贝壳AGI', { exact: true })).toBeVisible();
  await expect
    .poll(async () => Math.round((await headerLogo.boundingBox())?.width ?? 0))
    .toBe(240);
  await expect
    .poll(async () => Math.round((await sider.boundingBox())?.width ?? 0))
    .toBe(240);
});
