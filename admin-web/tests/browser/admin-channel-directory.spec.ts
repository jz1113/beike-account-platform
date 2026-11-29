import type { Page } from '@playwright/test';
import { expect, test } from './management-fixture';

const channelTypes = ['模型网关', '官方网关', '商品采集'] as const;
type ChannelType = (typeof channelTypes)[number];

async function emptyChannelWorkspace(page: Page) {
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/currentUser') return route.fallback();
    if (path === '/api/admin/channels')
      return route.fulfill({ json: { channels: [] } });
    if (path === '/api/admin/logs')
      return route.fulfill({ json: { total: 0, logs: [] } });
    if (path === '/api/admin/keys')
      return route.fulfill({ json: { keys: [], total: 0 } });
    if (path === '/api/tech/ai/sites')
      return route.fulfill({ json: { success: true, data: [] } });
    return route.fulfill({ json: { success: true, data: {} } });
  });
}

test('四个渠道分栏共用一个工作区标签，刷新及前进后退恢复当前内容', async ({
  page,
}) => {
  await emptyChannelWorkspace(page);
  await page.goto('/manage/ai/channels');
  const panels = [
    {
      label: '渠道列表',
      view: null,
      content: page.getByRole('textbox', { name: '搜索渠道' }),
    },
    {
      label: '云端存储',
      view: 'storage',
      content: page.getByRole('region', { name: '云端存储', exact: true }),
    },
    {
      label: '算力账单',
      view: 'billing',
      content: page.getByRole('columnheader', { name: '模型', exact: true }),
    },
    {
      label: '算力卡密',
      view: 'keys',
      content: page.getByRole('button', { name: '签发专属 Key' }),
    },
  ];
  const group = page.getByRole('radiogroup', { name: '渠道与密钥功能' });
  const strip = page.getByRole('navigation', { name: '已打开页面标签' });
  const checkPanel = async (panel: (typeof panels)[number]) => {
    await expect(page).toHaveURL(
      (url) =>
        url.pathname === '/manage/ai/channels' &&
        url.searchParams.get('view') === panel.view,
    );
    await expect(
      group.getByRole('radio', { name: new RegExp(panel.label) }),
    ).toBeChecked();
    await expect(panel.content).toBeVisible();
    await expect(strip.locator('[data-workspace-tab-id]')).toHaveCount(1);
    await expect(
      strip.getByRole('button', { name: '渠道与密钥', exact: true }),
    ).toHaveAttribute('aria-current', 'page');
  };
  const controls = group.getByRole('radio');
  await expect(controls).toHaveCount(panels.length);
  for (const [index, panel] of panels.entries()) {
    await expect(controls.nth(index)).toHaveAccessibleName(
      new RegExp(panel.label),
    );
    if (index) await group.getByText(panel.label, { exact: true }).click();
    await checkPanel(panel);
  }
  await page.goBack();
  await checkPanel(panels[2]);
  await page.reload();
  await checkPanel(panels[2]);
  await page.goForward();
  await checkPanel(panels[3]);
});

test('旧账单和卡密书签定位到统一页对应分栏，并保留查询和锚点', async ({
  page,
}) => {
  await emptyChannelWorkspace(page);
  for (const prefix of ['/manage/ai/', '/manage/tech/ai/']) {
    for (const [path, view, label] of [
      ['billing-logs', 'billing', '算力账单'],
      ['keys', 'keys', '算力卡密'],
    ]) {
      await page.goto(`${prefix}${path}?source=bookmark#record`);
      await expect(page).toHaveURL(
        (url) =>
          url.pathname === '/manage/ai/channels' &&
          url.searchParams.get('view') === view &&
          url.searchParams.get('source') === 'bookmark' &&
          url.hash === '#record',
      );
      await expect(
        page.getByRole('radio', { name: new RegExp(label) }),
      ).toBeChecked();
    }
  }
});

async function filterByType(page: Page, name: ChannelType) {
  await page.getByRole('combobox', { name: '渠道类型' }).click();
  const options = page.locator(
    '.ant-select-dropdown:visible .ant-select-item-option-content',
  );
  await expect(options).toHaveText([...channelTypes]);
  await options.filter({ hasText: name }).click();
}

test('三类渠道筛选与行标签一致，商品采集只显示万邦', async ({ page }) => {
  await page.route('**/api/tech/ai/sites', (route) =>
    route.fulfill({ json: { success: true, data: [] } }),
  );
  await page.route('**/api/admin/channels', (route) =>
    route.fulfill({ json: { channels: [] } }),
  );
  await page.route('**/api/system/config', (route) =>
    route.fulfill({ json: { success: true, data: {} } }),
  );
  await page.goto('/manage/ai/channels');
  const table = page.getByRole('table');
  const providerRow = (name: string | RegExp) =>
    table.getByRole('row').filter({
      has: page.getByText(name, { exact: true }),
    });
  const members: Record<ChannelType, (string | RegExp)[]> = {
    模型网关: [
      'Comfly',
      /^Soon\s*Studio$/i,
      'fal.ai',
      '模力方舟',
      '秘塔海螺 H3',
    ],
    官方网关: [
      'Sand AI',
      'OpenAI',
      '千问创作',
      '阿里云百炼',
      '火山方舟 Ark',
      'DeepSeek',
      'MiniMax',
    ],
    商品采集: ['万邦电商（OneBound）'],
  };

  for (const type of channelTypes) {
    await filterByType(page, type);
    for (const name of members[type]) {
      await expect(
        providerRow(name).getByText(type, { exact: true }),
      ).toBeVisible();
    }
    const rows = table.getByRole('row').filter({ has: page.getByRole('cell') });
    await expect(rows).toHaveCount(members[type].length);
  }
});

test('新增渠道移除两个官方预设，模型网关仍能按 Claude 和 Gemini 模型检索', async ({
  page,
}) => {
  const models = ['claude-fable-5-2', 'gemini-4-hydrogen'];
  const site = {
    id: 1,
    name: 'Comfly 代理',
    baseUrl: 'https://ai.comfly.org',
    protocolMode: 'openai_relay',
    enabled: true,
    hasApiKey: true,
    allowAnyModel: false,
    supportedModels: models,
    priority: 100,
  };
  await emptyChannelWorkspace(page);
  await page.route('**/api/tech/ai/sites', (route) =>
    route.fulfill({ json: { success: true, data: [site] } }),
  );
  await page.goto('/manage/ai/channels');
  await filterByType(page, '模型网关');
  const search = page.getByRole('textbox', { name: '搜索渠道' });
  const row = page.getByRole('row', { name: /Comfly 代理/ });
  for (const model of models) {
    await search.fill(model);
    await expect(row.getByText('模型网关', { exact: true })).toBeVisible();
  }
  await row.getByText(/2 个指定模型/).hover();
  const tooltip = page.getByRole('tooltip');
  for (const model of models) await expect(tooltip).toContainText(model);

  await page.getByRole('button', { name: '新增 AI 渠道' }).click();
  const dialog = page.getByRole('dialog', { name: '新增 AI 渠道' });
  await expect(
    dialog.getByText('选择供应商可填入接口地址和协议。'),
  ).toBeVisible();
  for (const name of ['Anthropic', 'Google Gemini']) {
    await expect(dialog.getByRole('button', { name, exact: true })).toHaveCount(
      0,
    );
  }
  await dialog.getByRole('button', { name: 'OpenAI', exact: true }).click();
  await expect(dialog.getByLabel('接口地址 (Base URL)')).toHaveValue(
    'https://api.openai.com',
  );
});

test('渠道列表去重并区分已配置和可接入，千问通过原生接口接入并绑定模型', async ({
  page,
}) => {
  const site = {
    id: 1,
    name: '主 Comfly',
    baseUrl: 'https://ai.comfly.org',
    enabled: true,
    hasApiKey: false,
    protocolMode: 'openai_relay',
    supportedModels: [],
  };
  type Channel = {
    id: string;
    name: string;
    baseUrl: string;
    keyCount: number;
    status: string;
    protocol: string;
    bindings: {
      id: string;
      canonicalModelId: string;
      upstreamModelId: string;
      enabled: boolean;
      verifiedStatus: string;
    }[];
  };
  const channels: Channel[] = [
    {
      id: 'ent_site_1',
      name: '共享镜像',
      baseUrl: site.baseUrl,
      keyCount: 1,
      status: 'enabled',
      protocol: 'openai',
      bindings: [],
    },
  ];
  let created = 0;
  await page.route('**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/currentUser') return route.fallback();
    if (path === '/api/tech/ai/sites')
      return route.fulfill({ json: { success: true, data: [site] } });
    if (path === '/api/admin/channels') {
      if (route.request().method() === 'GET')
        return route.fulfill({ json: { channels } });
      const body = route.request().postDataJSON();
      expect(body).toMatchObject({
        protocol: 'dashscope',
        baseUrl: 'https://maas.qianwenaiapi.com',
        apiKeys: ['fixture'],
      });
      const ch: Channel = {
        id: 'qwen',
        name: body.name,
        baseUrl: body.baseUrl,
        protocol: body.protocol,
        keyCount: 1,
        bindings: [],
        status: 'enabled',
      };
      channels.push(ch);
      created++;
      return route.fulfill({ json: { channel: ch } });
    }
    if (path === '/api/admin/channels/qwen/bindings') {
      const body = route.request().postDataJSON();
      const binding = {
        id: body.upstreamModelId,
        ...body,
        enabled: true,
        verifiedStatus: 'unverified',
      };
      channels[1].bindings.push(binding);
      return route.fulfill({ json: { binding } });
    }
    if (path === '/api/admin/channels/qwen/verify-all') {
      channels[1].bindings.forEach((binding) => {
        binding.verifiedStatus = 'passed';
      });
      return route.fulfill({ json: { checked: 2, passed: 2 } });
    }
    return route.fulfill({ json: { success: true, data: [] } });
  });
  await page.goto('/manage/ai/channels');
  const row = (name: string) => page.getByRole('row').filter({ hasText: name });
  await expect(page.getByText('服务商视图')).toHaveCount(0);
  await expect(row('共享镜像')).toHaveCount(0);
  await expect(row('主 Comfly')).toContainText('待配密钥');
  await expect(
    row('主 Comfly').getByText('模型网关', { exact: true }),
  ).toBeVisible();
  await expect(
    row('主 Comfly').getByRole('button', { name: /探\s*测/ }),
  ).toBeDisabled();
  const search = page.getByRole('textbox', { name: '搜索渠道' });
  await filterByType(page, '官方网关');
  await search.fill('百炼');
  await expect(row('阿里云百炼')).toContainText('dashscope.aliyuncs.com');
  await row('阿里云百炼')
    .getByRole('button', { name: /接\s*入/ })
    .click();
  await expect(
    page
      .getByRole('dialog')
      .locator('input[value="https://dashscope.aliyuncs.com"]'),
  ).toBeVisible();
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /取\s*消/ })
    .click();
  await search.fill('千问创作');
  await row('千问创作')
    .getByRole('button', { name: /接\s*入/ })
    .click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('API 密钥').fill('fixture');
  await dialog.getByRole('button', { name: '保存绑定' }).click();
  await expect(dialog.getByText('已绑定模型', { exact: true })).toBeVisible();
  await dialog.getByRole('button', { name: '校验已绑定模型' }).click();
  await expect(dialog).toBeHidden();
  await expect(row('千问创作')).toContainText('已启用');
  await expect(
    row('千问创作').getByText('官方网关', { exact: true }),
  ).toBeVisible();
  expect(created).toBe(1);
  expect(channels[1].bindings).toHaveLength(2);
});

test('Fal 直连保存后保留待验状态，只有明确确认的绑定才启用', async ({
  page,
}) => {
  const binding = {
    id: 'h3',
    upstreamModelId: 'minimax-h3-image',
    canonicalModelId: 'minimax-h3-image',
    enabled: true,
    modality: 'image',
    verifiedStatus: 'unverified',
  };
  let writes = 0;
  const channel = {
    id: 'fal-real',
    name: 'Fal 直连',
    baseUrl: 'https://queue.fal.run',
    protocol: 'fal',
    status: 'enabled',
    keyCount: 1,
    bindings: [binding],
  };
  await page.route('**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/currentUser') return route.fallback();
    if (path === '/api/admin/channels')
      return route.fulfill({ json: { channels: [channel] } });
    if (path === '/api/admin/channels/fal-real/bindings') {
      const body = route.request().postDataJSON();
      expect(body).toMatchObject({
        verifiedStatus: 'bypassed',
        canonicalModelId: binding.canonicalModelId,
        modality: 'image',
      });
      writes++;
      binding.verifiedStatus = 'bypassed';
      return route.fulfill({ json: { binding } });
    }
    if (path.includes('verify-all'))
      throw new Error('Fal 公开目录不能校验队列凭据');
    return route.fulfill({ json: { success: true, data: [] } });
  });
  await page.goto('/manage/ai/channels');
  const row = page.getByRole('row').filter({ hasText: 'Fal 直连' });
  await filterByType(page, '模型网关');
  await expect(row.getByText('模型网关', { exact: true })).toBeVisible();
  await expect(row).toContainText('待验模型');
  await row.getByRole('button', { name: '模型绑定' }).click();
  const dialog = page.getByRole('dialog');
  await expect(
    dialog.getByRole('button', { name: '校验已绑定模型' }),
  ).toHaveCount(0);
  await dialog.getByRole('button', { name: '手动启用' }).click();
  expect(writes).toBe(0);
  await page.getByRole('button', { name: '确认启用' }).click();
  await expect(dialog.getByText(/minimax-h3-image · 免校验/)).toBeVisible();
  await dialog
    .getByRole('button', { name: /关\s*闭/ })
    .last()
    .click();
  await expect(row).toContainText('已启用');
  expect(writes).toBe(1);
});
