import { expect, test } from '@playwright/test';

test('editing a channel clears credential drafts and requests new credentials for a changed origin', async ({ page }) => {
  let channel = {
    id: 'channel-fixture', name: '测试渠道', protocol: 'openai', baseUrl: 'https://one.example.test/v1',
    keyCount: 1, maskedKeys: ['••••1234'], hasSystemToken: true, maskedSystemToken: '••••5678',
    status: 'enabled', billingCurrency: 'CNY', balanceQueryMode: 'user_self', balanceCnyCents: 0, successRate: 1,
  };
  let submitted: Record<string, unknown> | undefined;
  await page.route('**/api/admin/auth/me', route => route.fulfill({
    json: { authenticated: true, admin: { username: 'fixture-admin' }, passwordConfigured: true },
  }));
  await page.route('**/api/admin/channels', route => route.fulfill({ json: { channels: [channel] } }));
  await page.route('**/api/admin/channels/channel-fixture', route => {
    const body = route.request().postDataJSON();
    submitted = body;
    channel = { ...channel, baseUrl: body.baseUrl, hasSystemToken: !body.clearSystemToken };
    return route.fulfill({ json: { channel } });
  });
  await page.route('**/api/admin/channels/channel-fixture/sync-balance', route => route.fulfill({ json: { channel } }));
  await page.goto('/admin/channels');
  const edit = page.getByRole('button', { name: '编辑', exact: true });
  await edit.click();
  const keys = page.getByRole('textbox', { name: /上游 API Key 池/ });
  const token = page.locator('input[type=password]');
  const save = page.getByRole('button', { name: '保存修改' });
  const url = page.getByPlaceholder('https://ai.comfly.org');
  await expect(keys).toHaveValue('');
  await expect(token).toHaveValue('');
  await keys.fill('first-draft');
  await token.fill('system-draft');
  await url.fill('https://one.example.test:443/v2');
  await expect(keys).toHaveValue('first-draft');
  await url.fill('https://two.example.test/v1');
  await expect(keys).toHaveValue('');
  await expect(token).toHaveValue('');
  await expect(save).toBeDisabled();
  await keys.fill('next-draft');
  await expect(save).toBeDisabled();
  await page.getByRole('tab', { name: /本地账本扣减/ }).click();
  await page.getByLabel('保存时清除旧地址的系统令牌').check();
  await expect(save).toBeEnabled();
  await page.getByRole('button', { name: '取消', exact: true }).click();
  await edit.click();
  await expect(keys).toHaveValue('');
  await expect(token).toHaveValue('');

  await url.fill('https://two.example.test/v1');
  await keys.fill('new-channel-key');
  await token.fill('new-channel-token');
  await save.click();
  await expect(keys).toHaveCount(0);
  expect(submitted).toMatchObject({ apiKeys: ['new-channel-key'], systemToken: 'new-channel-token' });
  await edit.click();
  await expect(keys).toHaveValue('');
  await expect(token).toHaveValue('');
});
