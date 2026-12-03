import { expect, test } from './management-fixture';

test('日报入口默认打开夸克，明确的业务链接保留选择，测试发送不显示正式已推送', async ({
  page,
}) => {
  await page.clock.setFixedTime(new Date('2026-11-30T10:30:00Z'));
  const reportDate = '2026-11-30';
  const config = {
    enabled: true,
    channelType: 'wecom',
    webhookUrl: '',
    hasWebhook: false,
    deadline: '18:00',
    skipWeekend: false,
    lastSentDate: reportDate,
    lastSentAt: Date.parse('2026-11-30T10:10:00Z'),
    lastStatus: 'ok',
    lastError: '',
    updatedAt: 0,
  };

  await page.route('**/api/**', (route) => {
    if (new URL(route.request().url()).pathname === '/api/currentUser') {
      return route.fallback();
    }
    return route.fulfill({ json: { success: true, data: [] } });
  });
  await page.route('**/api/tech/daily-reports', (route) =>
    route.fulfill({
      json: {
        success: true,
        data: {
          configs: [
            {
              ...config,
              bizLine: 'quark_account',
              lastOfficialSentDate: reportDate,
            },
            {
              ...config,
              bizLine: 'meituan_novel',
              enabled: false,
              lastOfficialSentDate: '',
            },
          ],
          sends: [],
        },
      },
    }),
  );
  await page.route('**/api/tech/daily-reports/*/preview?*', (route) => {
    const { pathname } = new URL(route.request().url());
    const bizLine = pathname.split('/').at(-2);
    const content =
      bizLine === 'quark_account' ? '【夸克日报】' : '【美团小说供稿日报】';
    return route.fulfill({
      json: {
        success: true,
        data: {
          bizLine,
          reportDate,
          windowLabel: '截至 18:00',
          content,
          chunks: [content],
        },
      },
    });
  });

  await page.goto('/manage/tech/platform');
  await expect(page.getByRole('tab', { name: '对外拉取网关' })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  await page.getByRole('tab', { name: /每日日报推送.*已启用/ }).click();
  await expect(
    page.getByRole('button', { name: /保存.*夸克引入.*日报配置/ }),
  ).toBeVisible();
  await expect(page.getByText('【夸克日报】')).toBeVisible();
  await expect(
    page.getByText(`今日 (${reportDate}) 正式日报已推送`),
  ).toBeVisible();
  expect(new URL(page.url()).searchParams.get('biz')).toBeNull();

  await page.getByRole('tab', { name: '扩展凭证台账' }).click();
  await expect(
    page.getByRole('button', { name: '前往夸克达人台账' }),
  ).toBeVisible();
  expect(new URL(page.url()).searchParams.get('biz')).toBe('quark_account');

  await page.goto('/manage/tech/platform?tab=daily&biz=meituan_novel');
  await expect(
    page.getByRole('button', { name: /保存.*美团小说.*日报配置/ }),
  ).toBeVisible();
  await expect(page.getByText('【美团小说供稿日报】')).toBeVisible();
  await expect(page.getByText(/正式日报已推送/)).toHaveCount(0);
});
