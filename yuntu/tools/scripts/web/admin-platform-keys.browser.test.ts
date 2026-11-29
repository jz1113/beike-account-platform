import { expect, test } from '@playwright/test';

test('issued and rotated platform keys can only be copied in the issuance dialog', async ({ page }) => {
  const issued = { id: 'issued', keyPrefix: 'sk-bk-demo...1001', status: 'active',
    pointsTotal: 100, pointsUsed: 0, pointsReserved: 0, pointsAvailable: 100, paidCents: 100, realizedYuanPerPoint: 0.01 };
  const rotated = { ...issued, id: 'rotated', keyPrefix: 'sk-bk-demo...1002' };
  const firstSecret = 'fixture-issued-1001';
  const nextSecret = 'fixture-rotated-1002';
  let keys: (typeof issued)[] = [];
  await page.route('**/api/admin/auth/me', route => route.fulfill({
    json: { authenticated: true, admin: { username: 'fixture-admin' }, passwordConfigured: true },
  }));
  await page.route('**/api/admin/keys', route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { keys } });
    keys = [issued];
    return route.fulfill({ json: { key: issued, rawKey: firstSecret } });
  });
  await page.route('**/api/admin/keys/issued/replace', route => {
    keys = [{ ...issued, status: 'revoked' }, rotated];
    return route.fulfill({ json: { newKey: rotated, newRawKey: nextSecret, migratedPoints: 100 } });
  });
  await page.goto('/admin/keys');
  await page.getByRole('button', { name: '签发专属 Key' }).click();
  await page.getByRole('button', { name: '确认签发' }).click();
  const dialog = page.getByRole('dialog', { name: '保存新 API 密钥' });
  const field = dialog.getByRole('textbox', { name: '完整 API 密钥' });
  await expect(field).toHaveValue(firstSecret);
  await page.keyboard.press('Escape');
  await expect(dialog).toBeVisible();
  let copied = '';
  await page.exposeFunction('copyFixture', (value: string) => { copied = value; });
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', {
    configurable: true, value: { writeText: Reflect.get(window, 'copyFixture') },
  }));
  await dialog.getByRole('button', { name: '复制 API 密钥' }).click();
  await expect(dialog.getByRole('button', { name: '已复制' })).toBeVisible();
  expect(copied).toBe(firstSecret);
  await dialog.getByRole('button', { name: '我已保存，关闭' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole('table')).toContainText(issued.keyPrefix);
  await expect(page.getByRole('button', { name: /复制/ })).toHaveCount(0);
  expect(await page.content()).not.toContain(firstSecret);
  await page.reload();
  await expect(page.getByRole('table')).toContainText(issued.keyPrefix);
  await expect(dialog).toHaveCount(0);

  await page.getByRole('button', { name: '换发', exact: true }).click();
  await page.getByRole('button', { name: '确认换发' }).click();
  await expect(field).toHaveValue(nextSecret);
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }));
  await dialog.getByRole('button', { name: '复制 API 密钥' }).click();
  await expect(dialog.getByRole('status')).toContainText('请手动复制');
  expect(await field.evaluate((el: HTMLTextAreaElement) => el.selectionEnd - el.selectionStart)).toBe(nextSecret.length);
  await page.reload();
  await expect(page.getByRole('table')).toContainText(rotated.keyPrefix);
  await expect(dialog).toHaveCount(0);
  expect(await page.content()).not.toContain(nextSecret);
  const savedBrowserData = await page.evaluate(() => JSON.stringify([localStorage, sessionStorage]));
  expect(savedBrowserData).not.toContain(firstSecret);
  expect(savedBrowserData).not.toContain(nextSecret);
});
