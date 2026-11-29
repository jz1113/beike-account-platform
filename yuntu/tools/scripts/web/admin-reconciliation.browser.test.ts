import { expect, test } from '@playwright/test';

for (const legacy of [false, true]) {
  test(`administrator reconciles a ${legacy ? 'historical' : 'current'} reservation with an upstream receipt`, async ({ page }) => {
    const id = 'reservation-fixture';
    let review: unknown;
    await page.route('**/api/admin/auth/me', (route) => route.fulfill({
      json: { authenticated: true, admin: { username: 'fixture-admin' }, passwordConfigured: true },
    }));
    await page.route('**/api/admin/channels', (route) => route.fulfill({ json: { channels: [] } }));
    await page.route('**/api/admin/logs?**', (route) => route.fulfill({
      json: { total: review ? 0 : 1, logs: review ? [] : [{
        id, reservationId: id, status: 'reserved', recordType: 'reservation',
        model: 'fixture-model', channelName: 'fixture-channel', reservedPoints: 1,
        createdAt: '2026-01-01T00:00:00Z', canReconcile: true, settlementIntent: 'awaiting', legacyUnverified: legacy,
      }] },
    }));
    await page.route('**/api/admin/logs/reservations/reservation-fixture/reconcile', (route) => {
      review = route.request().postDataJSON();
      return route.fulfill({ json: { success: true, message: '已登记核对结论' } });
    });
    await page.goto('/admin/logs');
    await page.getByRole('button', { name: '核对上游' }).click();
    const save = page.getByRole('button', { name: '确认并登记' });
    await expect(save).toBeDisabled();
    await page.getByLabel('证据来源').selectOption('provider_receipt');
    await page.getByLabel('账单或回执公开编号').fill('receipt-20261120');
    await page.getByLabel('核对结论').selectOption('success');
    if (legacy) {
      await expect(save).toBeDisabled();
      await page.getByLabel('输入 Token 数').fill('10');
      await page.getByLabel('输出 Token 数').fill('3');
    } else {
      await expect(page.getByLabel('输入 Token 数')).toHaveCount(0);
    }
    await save.click();
    await expect(page.getByText('已登记核对结论', { exact: true })).toBeVisible();
    expect(review).toEqual({ outcome: 'success', evidenceSource: 'provider_receipt', evidenceId: 'receipt-20261120', ...(legacy ? { promptTokens: 10, completionTokens: 3 } : {}) });
    await expect(page.getByRole('button', { name: '核对上游' })).toHaveCount(0);
  });
}
