import { expect, test } from './management-fixture';

test('工作台只加载当前看板，切换后停止主机轮询', async ({ page }) => {
  const requests: string[] = [];
  const metrics = new Map<string, unknown>([
    [
      '/api/admin/system-status',
      { hostname: '测试主机', history: [], services: [], tables: [] },
    ],
    ['/api/dashboard/stats', {}],
    ['/api/admin/suppliers-overview', { byBiz: [] }],
    ['/api/admin/operation-logs', { items: [] }],
    ['/api/quark/orgs', []],
    ['/api/quark/dashboard-analytics', { summary: { total: 42 } }],
    ['/api/quark/summary', { total: 6 }],
  ]);
  for (const [endpoint, data] of metrics) {
    await page.route(`**${endpoint}*`, (route) => {
      const url = new URL(route.request().url());
      requests.push(url.pathname + url.search);
      return route.fulfill({ json: { success: true, data } });
    });
  }

  await page.clock.install();
  await page.goto('/manage/');
  await expect(page.getByText(/主机 测试主机/)).toBeVisible();
  expect(requests).toEqual(['/api/admin/system-status']);
  await page.getByText('全平台业务汇总', { exact: true }).click();
  await expect
    .poll(() => requests)
    .toContain('/api/admin/suppliers-overview?view=summary');
  expect(requests).toContain('/api/dashboard/stats?view=summary');
  await page.getByText('阿里 · 夸克引入', { exact: true }).click();
  await expect.poll(() => requests).toContain('/api/quark/dashboard-analytics');
  expect(requests).not.toContain('/api/quark/summary');

  await page.clock.fastForward(6000);
  expect(
    requests.filter((url) => url === '/api/admin/system-status'),
  ).toHaveLength(1);
  await page.getByText('夸克授权看板', { exact: true }).click();
  await expect.poll(() => requests).toContain('/api/quark/summary');
  await page.getByRole('button', { name: /^刷\s*新$/ }).click();
  await expect
    .poll(() => requests.filter((url) => url === '/api/quark/summary').length)
    .toBe(2);
  expect(
    requests.filter((url) => url === '/api/quark/dashboard-analytics'),
  ).toHaveLength(1);
  await page.getByText('服务器与系统监控', { exact: true }).click();
  await expect
    .poll(
      () => requests.filter((url) => url === '/api/admin/system-status').length,
    )
    .toBeGreaterThan(1);
});

test('离开正在加载的看板会中止旧请求', async ({ page }) => {
  await page.route('**/api/admin/system-status', (route) =>
    route.fulfill({ json: { success: true, data: { hostname: '测试主机' } } }),
  );
  await page.route('**/api/dashboard/stats?**', (route) =>
    route.fulfill({ json: { success: true, data: {} } }),
  );
  await page.route('**/api/admin/suppliers-overview?**', (route) =>
    route.fulfill({ json: { success: true, data: { byBiz: [] } } }),
  );
  await page.route('**/api/admin/operation-logs?**', (route) =>
    route.fulfill({ json: { success: true, data: { items: [] } } }),
  );
  await page.route('**/api/quark/orgs', (route) =>
    route.fulfill({ json: { success: true, data: [] } }),
  );
  await page.route('**/api/quark/summary', (route) =>
    route.fulfill({ json: { success: true, data: { total: 6 } } }),
  );
  await page.route('**/api/quark/dashboard-analytics', () => {
    // 让当前看板的请求保持在途，切换时由页面取消。
  });
  await page.goto('/manage/');
  await page.getByText('全平台业务汇总', { exact: true }).click();
  const pending = page.waitForRequest('**/api/quark/dashboard-analytics');
  await page.getByText('阿里 · 夸克引入', { exact: true }).click();
  await pending;
  const cancelled = page.waitForEvent('requestfailed', (req) =>
    req.url().endsWith('/api/quark/dashboard-analytics'),
  );
  await page.getByText('夸克授权看板', { exact: true }).click();
  expect((await cancelled).failure()?.errorText).toContain('ABORTED');
  await expect(page.getByText('服务连接异常，请稍后重试')).toHaveCount(0);
});

test('工作台京东图文项目展示每日导入与采集成功失败记录', async ({ page }) => {
  await page.route('**/api/admin/system-status', (route) =>
    route.fulfill({ json: { success: true, data: { hostname: '测试主机' } } }),
  );
  await page.route('**/api/dashboard/stats?**', (route) =>
    route.fulfill({
      json: {
        success: true,
        data: {
          jdGraphicTotal: 12,
          jdGraphicOnline: 8,
          jdGraphicPendingAudit: 2,
          jdGraphicSkuImported: 554,
          jdGraphicSkuSucceeded: 217,
          jdGraphicSkuFailed: 3,
        },
      },
    }),
  );
  await page.route('**/api/admin/suppliers-overview?**', (route) =>
    route.fulfill({ json: { success: true, data: { byBiz: [] } } }),
  );
  await page.route('**/api/admin/operation-logs?**', (route) =>
    route.fulfill({ json: { success: true, data: { items: [] } } }),
  );
  await page.route('**/api/biz/jd_graphic/suppliers', (route) =>
    route.fulfill({ json: { success: true, data: [] } }),
  );
  await page.route('**/api/biz/jd_graphic/dashboard*', (route) =>
    route.fulfill({
      json: {
        success: true,
        data: {
          bizLine: 'jd_graphic',
          total: 12,
          pending: 2,
          approved: 10,
          rejected: 0,
          online: 8,
          extraCount: 12,
          passRate: 83.3,
          supplierCount: 1,
          skuPoolTotal: 554,
          skuPoolSucceeded: 217,
          skuPoolFailed: 3,
          skuPoolPending: 334,
          skuDailyStats: [
            {
              assignDate: '2026-11-30',
              sourceSheet: '运动户外.xlsx',
              imported: 554,
              succeeded: 217,
              failed: 3,
              pending: 334,
              successRate: 98.6,
            },
          ],
          buckets: [],
          suppliers: [],
          creators: [],
        },
      },
    }),
  );

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/manage/');
  await page.getByText('全平台业务汇总', { exact: true }).click();
  await expect(
    page.getByText(/商品导入 554 · 采成 217 · 失败 3/),
  ).toBeVisible();

  await page.getByText('京东 · 京东图文', { exact: true }).click();
  await expect(page.getByText('每日商品导入与商详采集记录')).toBeVisible();
  await expect(page.getByText('运动户外.xlsx')).toBeVisible();
  await expect(page.getByText('98.6%').first()).toBeVisible();

  const shotDir = process.env.JD_SCREENSHOT_DIR;
  if (shotDir) {
    await page.screenshot({
      path: `${shotDir}/jd_workplace_daily_stats.png`,
      fullPage: false,
    });
  }
});
