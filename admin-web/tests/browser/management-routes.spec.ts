import { expect, test } from './management-fixture';

test('注册与邮件设置已从系统管理移除，旧地址显示 404', async ({ page }) => {
  const requests: string[] = [];
  page.on('request', (request) =>
    requests.push(new URL(request.url()).pathname),
  );
  await page.goto('/manage/admin/settings');
  await expect(page.getByText('404', { exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: '注册与邮件设置' })).toHaveCount(
    0,
  );
  expect(
    requests.some((path) =>
      /^\/api\/admin\/system\/(smtp|auth-policy)/.test(path),
    ),
  ).toBe(false);
});

test('业务机构旧链接筛选实际机构行，切换业务与前进后退保留筛选', async ({
  page,
}) => {
  const organizations = [
    { id: 10, name: '视频测试机构', allowedProjects: ['jd_video'] },
    { id: 11, name: '图文测试机构', allowedProjects: ['jd_graphic'] },
    { id: 12, name: '小说测试机构', allowedProjects: ['meituan_novel'] },
  ].map((org) => ({
    ...org,
    active: true,
    groupCount: 0,
    userCount: 0,
    totalSubmitted: 0,
    totalApproved: 0,
    totalOnline: 0,
  }));
  await page.route('**/api/admin/suppliers-overview?**', (route) =>
    route.fulfill({
      json: { success: true, data: { organizations, groups: [] } },
    }),
  );
  await page.goto('/manage/jd/video/manage/suppliers?keep=1#orgs');
  const video = page.getByText('视频测试机构', { exact: true });
  const graphic = page.getByText('图文测试机构', { exact: true });
  const novel = page.getByText('小说测试机构', { exact: true });
  await expect(page).toHaveURL(
    /\/manage\/suppliers\/orgs\?keep=1&biz=jd_video#orgs$/,
  );
  await expect(video).toBeVisible();
  await expect(graphic).toHaveCount(0);
  await expect(novel).toHaveCount(0);
  await page.getByRole('combobox', { name: '筛选机构业务线' }).click();
  await page.getByText('全部业务线', { exact: true }).click();
  await expect(graphic).toBeVisible();
  await expect(novel).toBeVisible();
  await expect(page).toHaveURL(/\/manage\/suppliers\/orgs\?keep=1#orgs$/);
  await page.goBack();
  await expect(video).toBeVisible();
  await expect(graphic).toHaveCount(0);
  await expect(novel).toHaveCount(0);
  await page.goForward();
  await expect(novel).toBeVisible();
});

test('旧工作台地址保留查询和锚点，刷新后仍是管理工作台', async ({ page }) => {
  await page.goto('/manage/dashboard/workplace?tab=overview#monitor');
  await expect(page).toHaveURL(/\/manage\/\?tab=overview#monitor$/);
  await expect(page).toHaveTitle(/工作台/);
  await page.reload();
  await expect(page).toHaveURL(/\/manage\/\?tab=overview#monitor$/);
});

test('项目书签不能将机构查询扩展到账号授权之外', async ({ page }) => {
  const requests: string[] = [];
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname;
    requests.push(path);
    const data =
      path === '/api/currentUser'
        ? {
            userid: '218',
            name: '夸克主管',
            role: 'biz_lead',
            bizLine: 'quark_supplier',
            orgId: 2,
            isSupplier: true,
            allowedProjects: ['quark_account'],
          }
        : path === '/api/quark/orgs'
          ? [
              {
                id: 2,
                name: '已授权夸克机构',
                kind: 'SUPPLIER',
                active: true,
                allowedProjects: ['quark_account'],
              },
            ]
          : [];
    return route.fulfill({ json: { success: true, data } });
  });
  await page.goto('/manage/jd/video/manage/suppliers');
  await expect(page.getByText('已授权夸克机构', { exact: true })).toBeVisible();
  expect(
    requests.some(
      (path) =>
        path.includes('/api/biz/') ||
        path.includes('/api/admin/suppliers-overview'),
    ),
  ).toBe(false);
});

test('供应商的旧管理书签跳转后仍执行目标页面的权限检查', async ({ page }) => {
  await page.route('**/api/currentUser', (route) =>
    route.fulfill({
      json: {
        success: true,
        data: {
          userid: '217',
          name: '夸克提报员',
          role: 'biz_uploader',
          bizLine: 'quark_supplier',
          orgId: 2,
          isSupplier: true,
          allowedProjects: ['quark_account'],
        },
      },
    }),
  );
  await page.goto('/manage/tech/ai/keys?tab=list#card');
  await expect(page).toHaveURL(
    (url) =>
      url.pathname === '/manage/ai/channels' &&
      url.searchParams.get('view') === 'keys' &&
      url.searchParams.get('tab') === 'list' &&
      url.hash === '#card',
  );
  await expect(page.getByText('抱歉，你无权访问该页面')).toBeVisible();
  await page.goto('/manage/ali/quark/accounts');
  await expect(page).toHaveURL(/\/manage\/quark\/accounts$/);
  await expect(
    page.getByText('全部账号', { exact: true }).first(),
  ).toBeVisible();
});
