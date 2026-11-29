import { expect, test } from './browser-fixtures';

test('unknown routes show a centered 404 notice without an action row', async ({ page }) => {
  await page.goto('/unknown-error-notice-test-route');
  const notice = page.getByRole('alert');
  await expect(notice).toHaveAttribute('data-error-notice', 'page');
  await expect(notice.locator('[data-error-code]')).toHaveText('404');
  await expect(notice.getByRole('heading', { level: 1 })).toHaveText('页面未找到');
  await expect(notice).toContainText('此页面可能已移动或删除。');
  await expect(notice.getByRole('button')).toHaveCount(0);
  await expect(notice.getByRole('link')).toHaveCount(0);
});

test('cloud draft failures show their service status with readable reasons', async ({ page }) => {
  const draftId = '03dfb393-d9ba-493e-b811-b61f1f073d2d';
  let status = 401;
  await page.route(`**/api/canvas/drafts/${draftId}`, route => route.fulfill({ status, json: { error: 'internal diagnostic' } }));
  for (const [code, title] of [
    [401, '认证失败'],
    [403, '访问被拒绝'],
    [500, '服务暂不可用'],
    [503, '服务暂不可用'],
  ] as const) {
    status = code;
    await page.goto('/canvas?cloudDraft=' + draftId);
    const notice = page.locator('[data-error-notice="page"]');
    await expect(notice.locator('[data-error-code]')).toHaveText(String(code));
    await expect(notice.getByRole('heading', { level: 1 })).toHaveText(title);
    await expect(notice.getByRole('button')).toHaveCount(0);
    await expect(notice).not.toContainText('internal diagnostic');
  }
});
