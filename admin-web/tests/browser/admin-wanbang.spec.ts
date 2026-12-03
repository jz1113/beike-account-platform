import { expect, test } from './management-fixture';

test('列表中的万邦使用商品采集凭据，并可验证已保存的一组凭据', async ({
  page,
}) => {
  const tested: unknown[] = [];
  await page.route('**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/currentUser') return route.fallback();
    if (path === '/api/system/config') {
      tested.push(route.request().postDataJSON());
      return route.fulfill({ json: { success: true } });
    }
    if (path === '/api/admin/channels')
      return route.fulfill({ json: { channels: [] } });
    return route.fulfill({ json: { success: true, data: [] } });
  });

  await page.goto('/manage/ai/channels');
  const row = page.getByRole('row').filter({ hasText: '万邦电商' });
  await row.getByRole('button', { name: /配\s*置/ }).click();
  const dialog = page.getByRole('dialog', { name: '万邦电商凭据' });
  const key = dialog.getByLabel('API Key', { exact: true });
  const secret = dialog.getByLabel('API Secret', { exact: true });
  const save = dialog.getByRole('button', { name: '保存凭据' });
  const probe = dialog.getByRole('button', { name: '测试连接' });
  await key.fill('fixture-key');
  await expect(save).toBeDisabled();
  await expect(probe).toBeDisabled();
  await secret.fill('fixture-secret');
  await save.click();
  await expect(dialog).toBeHidden();
  expect(tested).toHaveLength(0);
  await page.reload();
  await row.getByRole('button', { name: /配\s*置/ }).click();
  await expect(key).toHaveValue('');
  await expect(secret).toHaveValue('');
  await probe.click();
  await expect(page.getByText('万邦商品采集接口连通正常')).toBeVisible();
  expect(tested).toEqual([
    {
      type: 'wanbang',
      wanbangKey: 'fixture-key',
      wanbangSecret: 'fixture-secret',
    },
  ]);
});
