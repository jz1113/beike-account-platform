import { expect, test } from './management-fixture';

test('AI接口侧栏只显示两个入口，旧渠道与模型书签均打开统一列表', async ({
  page,
}) => {
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/currentUser') return route.fallback();
    if (path === '/api/admin/channels')
      return route.fulfill({ json: { channels: [] } });
    return route.fulfill({ json: { success: true, data: [] } });
  });
  await page.goto('/manage/ai/models');
  await expect(page).toHaveURL(/\/manage\/ai\/channels\?view=models$/);
  const sidebar = page.locator('aside:visible');
  const aiMenu = sidebar
    .getByRole('menuitem', { name: 'AI接口', exact: true })
    .locator('+ ul');
  await expect(aiMenu.getByRole('link')).toHaveText([
    '渠道与定价',
    '项目AI配置',
  ]);
  const directory = aiMenu.getByRole('link', {
    name: '渠道与定价',
    exact: true,
  });
  await expect(directory).toHaveCount(1);
  await expect(directory).toHaveAttribute('href', '/manage/ai/channels');
  await expect(sidebar.getByText('创作算力渠道', { exact: true })).toHaveCount(
    0,
  );
  await directory.click();
  const search = page.getByRole('textbox', { name: '搜索渠道' });
  await expect(page).toHaveURL(/\/manage\/ai\/channels$/);
  await expect(search).toBeVisible();

  for (const path of [
    '/manage/ai/relay-channels',
    '/manage/tech/ai/relay-channels',
  ]) {
    await page.goto(`${path}?from=bookmark#credentials`);
    await expect(page).toHaveURL(
      /\/manage\/ai\/channels\?from=bookmark#credentials$/,
    );
    await expect(search).toBeVisible();
    await expect(sidebar.locator('a[href$="/relay-channels"]')).toHaveCount(0);
  }
});

test('editing a channel clears credential drafts and requests new credentials for a changed origin', async ({
  page,
}) => {
  let channel = {
    id: 'channel-fixture',
    name: '测试渠道',
    protocol: 'openai',
    baseUrl: 'https://one.example.test/v1',
    keyCount: 1,
    maskedKeys: ['••••1234'],
    hasSystemToken: true,
    maskedSystemToken: '••••5678',
    status: 'enabled',
    billingCurrency: 'CNY',
    balanceQueryMode: 'user_self',
    balanceCnyCents: 0,
    successRate: 1,
  };
  let submitted: Record<string, unknown> | undefined;
  await page.route('**/api/tech/ai/sites', (route) =>
    route.fulfill({ json: { success: true, data: [] } }),
  );
  await page.route('**/api/system/config', (route) =>
    route.fulfill({ json: { success: true, data: {} } }),
  );
  await page.route('**/api/admin/channels', (route) =>
    route.fulfill({ json: { channels: [channel] } }),
  );
  await page.route('**/api/admin/channels/channel-fixture', (route) => {
    const body = route.request().postDataJSON();
    submitted = body;
    channel = {
      ...channel,
      baseUrl: body.baseUrl,
      hasSystemToken: !body.clearSystemToken,
    };
    return route.fulfill({ json: { channel } });
  });
  await page.route(
    '**/api/admin/channels/channel-fixture/models',
    (route) => route.fulfill({ json: { models: [] } }),
  );
  await page.route(
    '**/api/admin/channels/channel-fixture/sync-balance',
    (route) => route.fulfill({ json: { channel } }),
  );
  await page.goto('/manage/ai/channels');
  const row = page
    .getByRole('row')
    .filter({ has: page.getByText(channel.name, { exact: true }) });
  await expect(row).toContainText('••••1234');
  await expect(row).toContainText('含系统令牌');
  const edit = row.getByRole('button', { name: /^编\s*辑$/ });
  await edit.click();
  const dialog = page.getByRole('dialog');
  const keys = dialog.locator('#relay-keys');
  const token = dialog.getByLabel('余额查询系统令牌（可选）');
  const save = dialog.getByRole('button', { name: /^确\s*定$/ });
  const url = dialog.getByLabel('接口地址 (Base URL)');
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
  await dialog.getByLabel('保存时清除旧地址的系统令牌').check();
  await expect(save).toBeEnabled();
  await dialog.getByRole('button', { name: /^取\s*消$/ }).click();
  await edit.click();
  await expect(keys).toHaveValue('');
  await expect(token).toHaveValue('');

  await url.fill('https://two.example.test/v1');
  await keys.fill('new-channel-key');
  await token.fill('new-channel-token');
  await save.click();
  await expect(dialog).toBeHidden();
  expect(submitted).toMatchObject({
    apiKeys: ['new-channel-key'],
    systemToken: 'new-channel-token',
  });
  await edit.click();
  await expect(keys).toHaveValue('');
  await expect(token).toHaveValue('');
});

test('新增渠道弹窗点击拉取可用模型仅触发 _probe 探测，取消后不创建幽灵渠道', async ({
  page,
}) => {
  let createCalls = 0;
  let probeBody: Record<string, unknown> | undefined;
  await page.route('**/api/tech/ai/sites', (route) =>
    route.fulfill({ json: { success: true, data: [] } }),
  );
  await page.route('**/api/system/config', (route) =>
    route.fulfill({ json: { success: true, data: {} } }),
  );
  await page.route('**/api/admin/channels', (route) => {
    if (route.request().method() === 'POST') {
      createCalls++;
    }
    return route.fulfill({ json: { channels: [] } });
  });
  await page.route('**/api/admin/channels/_probe/models/discover', (route) => {
    probeBody = route.request().postDataJSON();
    return route.fulfill({
      json: {
        success: true,
        channelId: '_probe',
        channelName: '探测草稿渠道',
        protocol: 'openai',
        baseUrl: 'https://probe.example.test',
        models: [
          { modelId: 'probe-img-v1', name: 'Probe Image V1', modality: 'image' },
        ],
      },
    });
  });

  await page.goto('/manage/ai/channels');
  await page
    .getByRole('row')
    .filter({ hasText: '模力方舟' })
    .getByRole('button', { name: /接\s*入/ })
    .click();
  const dialog = page.getByRole('dialog');
  await dialog.locator('#relay-name').fill('探测草稿渠道');
  await dialog.locator('#relay-address').fill('https://probe.example.test');
  await dialog.locator('#relay-keys').fill('fixture-probe-key');
  await dialog.getByRole('button', { name: '拉取可用模型' }).click();
  await expect(dialog.getByText('已从上游拉取 1 个可用模型')).toBeVisible();
  expect(probeBody).toMatchObject({
    name: '探测草稿渠道',
    protocol: 'openai',
    baseUrl: 'https://probe.example.test',
    keys: ['fixture-probe-key'],
    dryRun: true,
  });
  await dialog.getByRole('button', { name: /^取\s*消$/ }).click();
  await expect(dialog).toBeHidden();
  expect(createCalls).toBe(0);
});

test('探测请求挂起时切换地址会丢弃过期响应，且不阻塞点击确定保存渠道', async ({
  page,
}) => {
  const pendingProbes: Array<() => void> = [];
  let createCalls = 0;
  await page.route('**/api/tech/ai/sites', (route) =>
    route.fulfill({ json: { success: true, data: [] } }),
  );
  await page.route('**/api/system/config', (route) =>
    route.fulfill({ json: { success: true, data: {} } }),
  );
  await page.route('**/api/admin/channels', (route) => {
    if (route.request().method() === 'POST') {
      createCalls++;
      const body = route.request().postDataJSON();
      return route.fulfill({
        json: {
          channel: {
            id: 'created-during-probe',
            name: body.name,
            baseUrl: body.baseUrl,
            protocol: body.protocol,
            keyCount: 1,
            status: 'enabled',
            bindings: [],
          },
        },
      });
    }
    return route.fulfill({ json: { channels: [] } });
  });
  await page.route(
    '**/api/admin/channels/created-during-probe/bindings',
    (route) => {
      const body = route.request().postDataJSON();
      return route.fulfill({
        json: {
          binding: {
            id: body.upstreamModelId,
            ...body,
            enabled: true,
            verifiedStatus: 'unverified',
          },
        },
      });
    },
  );
  await page.route(
    '**/api/admin/channels/created-during-probe/verify-all',
    (route) =>
      route.fulfill({
        json: { checked: 1, passed: 1, results: [] },
      }),
  );
  await page.route(
    '**/api/admin/channels/_probe/models/discover',
    async (route) => {
      await new Promise<void>((resolve) => {
        pendingProbes.push(resolve);
      });
      return route.fulfill({
        json: {
          success: true,
          channelId: '_probe',
          channelName: '慢探测渠道',
          protocol: 'openai',
          baseUrl: 'https://slow-one.example.test',
          models: [{ modelId: 'stale-model', modality: 'image' }],
        },
      });
    },
  );

  await page.goto('/manage/ai/channels');
  await page
    .getByRole('row')
    .filter({ hasText: '模力方舟' })
    .getByRole('button', { name: /接\s*入/ })
    .click();
  const dialog = page.getByRole('dialog');
  await dialog.locator('#relay-name').fill('慢探测渠道');
  await dialog.locator('#relay-address').fill('https://slow-one.example.test');
  await dialog.locator('#relay-keys').fill('fixture-slow-key');
  await dialog.getByRole('button', { name: '拉取可用模型' }).click();
  await expect.poll(() => pendingProbes.length).toBe(1);

  // 切换不同来源地址作废旧探测，随后放行旧响应，确认过期结果不回写
  await dialog.locator('#relay-address').fill('https://slow-two.example.test');
  await dialog.locator('#relay-keys').fill('fixture-two-key');
  pendingProbes[0]?.();
  await expect(dialog.getByText('已从上游拉取 1 个可用模型')).toHaveCount(0);

  // 再次发起挂起探测期间直接点击「确定」，确认不被阻塞可立即保存
  await dialog.getByRole('button', { name: '拉取可用模型' }).click();
  await expect.poll(() => pendingProbes.length).toBe(2);
  await dialog.getByRole('button', { name: /^确\s*定$/ }).click();
  await expect(dialog).toBeHidden();
  expect(createCalls).toBe(1);
  pendingProbes[1]?.();
});
