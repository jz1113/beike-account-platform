import { expect, test } from './management-fixture';

test('卡密批次删除支持取消和失败后重试，成功后刷新仍只移除选定批次', async ({
  page,
}) => {
  const target = {
    id: 'batch-active',
    name: '部分已兑换的活动卡密',
    batchCode: 'EVENT',
    points: 100,
    count: 5,
    redeemedCount: 2,
    paidCents: 100,
    status: 'active',
    expiresAt: '',
    note: '',
  };
  const keep = {
    ...target,
    id: 'batch-disabled',
    name: '保留的停用批次',
    batchCode: 'KEEP',
    status: 'disabled',
  };
  let batches = [target, keep];
  const mutations: { method: string; path: string }[] = [];
  const failureMessage = '卡密服务暂不可用，请稍后再试';
  const batchPath = '/api/admin/redeem-batches';
  await page.route('**/api/admin/keys', (route) =>
    route.fulfill({ json: { keys: [] } }),
  );
  await page.route(/\/api\/admin\/redeem-batches(?:[/?]|$)/, (route) => {
    const { pathname: path } = new URL(route.request().url());
    const method = route.request().method();
    if (method === 'GET' && path === batchPath)
      return route.fulfill({ json: { success: true, batches } });
    mutations.push({ method, path });
    if (method !== 'DELETE' || path !== `${batchPath}/${target.id}`) {
      return route.fulfill({
        status: 405,
        json: { success: false, error: '请求的方法或批次有误' },
      });
    }
    if (mutations.length === 1) {
      return route.fulfill({
        status: 500,
        json: { success: false, error: failureMessage },
      });
    }
    batches = batches.filter((batch) => batch.id !== target.id);
    return route.fulfill({ json: { success: true } });
  });

  await page.goto('/manage/ai/channels?view=keys');
  const table = page
    .getByRole('table')
    .filter({ has: page.getByRole('columnheader', { name: '批次名称' }) });
  const targetRow = table.getByRole('row').filter({ hasText: target.name });
  const keepRow = table.getByRole('row').filter({ hasText: keep.name });
  const remove = targetRow.getByRole('button', { name: /^删\s*除$/ });
  const confirm = page.getByRole('button', { name: '确认删除', exact: true });
  await expect(targetRow).toContainText('2 / 5');
  await expect(
    keepRow.getByRole('button', { name: /^删\s*除$/ }),
  ).toBeEnabled();
  await remove.click();
  await expect(
    page.getByText(`删除批次「${target.name}」？`, { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText(/未兑换的卡密将永久失效.*已兑换的积分和流水会保留/),
  ).toBeVisible();
  await expect(confirm).toBeVisible();
  await page.getByRole('button', { name: /^取\s*消$/ }).click();
  await expect(confirm).toBeHidden();
  expect(mutations).toHaveLength(0);
  await expect(targetRow).toBeVisible();

  const expected = { method: 'DELETE', path: `${batchPath}/${target.id}` };
  await remove.click();
  await confirm.click();
  await expect(page.getByText(failureMessage, { exact: true })).toBeVisible();
  expect(mutations).toEqual([expected]);
  await expect(targetRow).toContainText('2 / 5');
  await expect(keepRow).toBeVisible();
  await page.getByText('一次性卡密批次', { exact: true }).click();
  await remove.click();
  await confirm.click();
  await expect(page.getByText('卡密批次已删除', { exact: true })).toBeVisible();
  await expect(targetRow).toHaveCount(0);
  expect(mutations).toEqual([expected, expected]);
  await expect(keepRow).toContainText('已停用');
  await page.reload();
  await expect(keepRow).toBeVisible();
  await expect(targetRow).toHaveCount(0);
});

test('issued and rotated platform keys can only be copied in the issuance dialog', async ({
  page,
}) => {
  const issued = {
    id: 'issued',
    keyPrefix: 'sk-bk-demo...1001',
    status: 'active',
    pointsTotal: 100,
    pointsUsed: 0,
    pointsReserved: 0,
    pointsAvailable: 100,
    paidCents: 100,
    realizedYuanPerPoint: 0.01,
  };
  const rotated = { ...issued, id: 'rotated', keyPrefix: 'sk-bk-demo...1002' };
  const firstSecret = 'fixture-issued-1001';
  const nextSecret = 'fixture-rotated-1002';
  let keys: (typeof issued)[] = [];
  await page.route('**/api/admin/auth/me', (route) =>
    route.fulfill({
      json: {
        authenticated: true,
        admin: { username: 'fixture-admin' },
        passwordConfigured: true,
      },
    }),
  );
  await page.route('**/api/admin/keys', (route) => {
    if (route.request().method() === 'GET')
      return route.fulfill({ json: { keys } });
    keys = [issued];
    return route.fulfill({ json: { key: issued, rawKey: firstSecret } });
  });
  await page.route('**/api/admin/keys/issued/replace', (route) => {
    keys = [{ ...issued, status: 'revoked' }, rotated];
    return route.fulfill({
      json: { newKey: rotated, newRawKey: nextSecret, migratedPoints: 100 },
    });
  });
  await page.goto('/manage/ai/channels?view=keys');
  await expect(page.getByRole('radio', { name: /算力卡密/ })).toBeChecked();
  await page.getByRole('button', { name: '签发专属 Key' }).click();
  await page.getByRole('button', { name: '确认签发' }).click();
  const dialog = page.getByRole('dialog', { name: '保存新 API 密钥' });
  const field = dialog.getByRole('textbox', { name: '完整 API 密钥' });
  await expect(field).toHaveValue(firstSecret);
  await page.keyboard.press('Escape');
  await expect(dialog).toBeVisible();
  let copied = '';
  await page.exposeFunction('copyFixture', (value: string) => {
    copied = value;
  });
  await page.evaluate(() =>
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: Reflect.get(window, 'copyFixture') },
    }),
  );
  await dialog.getByRole('button', { name: '复制 API 密钥' }).click();
  await expect(dialog.getByRole('button', { name: '已复制' })).toBeVisible();
  expect(copied).toBe(firstSecret);
  await dialog.getByRole('button', { name: '我已保存，关闭' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(
    page.getByRole('table').filter({
      has: page.getByRole('columnheader', { name: '卡密前缀 / 备注' }),
    }),
  ).toContainText(issued.keyPrefix);
  await expect(page.getByRole('button', { name: /复制/ })).toHaveCount(0);
  expect(await page.content()).not.toContain(firstSecret);
  await page.reload();
  await expect(
    page.getByRole('table').filter({
      has: page.getByRole('columnheader', { name: '卡密前缀 / 备注' }),
    }),
  ).toContainText(issued.keyPrefix);
  await expect(dialog).toHaveCount(0);

  await page.getByRole('button', { name: '换发', exact: true }).click();
  await page.getByRole('button', { name: '确认换发' }).click();
  await expect(field).toHaveValue(nextSecret);
  await page.evaluate(() =>
    Object.defineProperty(navigator, 'clipboard', { value: undefined }),
  );
  await dialog.getByRole('button', { name: '复制 API 密钥' }).click();
  await expect(dialog.getByRole('status')).toContainText('请手动复制');
  expect(
    await field.evaluate(
      (el: HTMLTextAreaElement) => el.selectionEnd - el.selectionStart,
    ),
  ).toBe(nextSecret.length);
  await page.reload();
  await expect(
    page.getByRole('table').filter({
      has: page.getByRole('columnheader', { name: '卡密前缀 / 备注' }),
    }),
  ).toContainText(rotated.keyPrefix);
  await expect(dialog).toHaveCount(0);
  expect(await page.content()).not.toContain(nextSecret);
  const savedBrowserData = await page.evaluate(() =>
    JSON.stringify([localStorage, sessionStorage]),
  );
  expect(savedBrowserData).not.toContain(firstSecret);
  expect(savedBrowserData).not.toContain(nextSecret);
});
