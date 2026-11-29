import type { Locator } from '@playwright/test';
import { expect, fixtureAuthSession, fixtureProvider, test } from './browser-fixtures';

async function expectCardToFillPane(card: Locator) {
  const layout = await card.evaluate(element => {
    const pane = element.closest('.settings-page-scroll')!;
    const cardBounds = element.getBoundingClientRect();
    const paneBounds = pane.getBoundingClientRect();
    const paneStyle = getComputedStyle(pane);
    return {
      border: getComputedStyle(element).borderTopWidth,
      horizontalGap: pane.clientWidth - cardBounds.width,
      horizontalPadding: parseFloat(paneStyle.paddingLeft) + parseFloat(paneStyle.paddingRight),
      bottomGap: paneBounds.bottom - cardBounds.bottom,
      bottomPadding: parseFloat(paneStyle.paddingBottom),
    };
  });
  expect(layout.border).toBe('1px');
  expect(layout.horizontalGap).toBeCloseTo(layout.horizontalPadding, 0);
  expect(layout.bottomGap).toBeCloseTo(layout.bottomPadding, 0);
}

test('API access fills the details pane with a bordered card and a bottom action', async ({ page }) => {
  const provider = { ...fixtureProvider, baseUrl: `${fixtureProvider.baseUrl}/${'longendpoint'.repeat(12)}` };
  await page.addInitScript(provider => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify([provider]));
    localStorage.setItem('beike_api_removed_providers_v2', JSON.stringify(['qianwen_platform']));
    localStorage.setItem('beike_theme', 'dark');
  }, provider);

  await page.setViewportSize({ width: 1220, height: 790 });
  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: 'API 接入', exact: true }).click();
  const providerOption = settings.getByRole('button', { name: new RegExp(provider.name) });
  await providerOption.click();
  const overview = settings.getByRole('region', { name: provider.name, exact: true });
  const panel = settings.locator('.settings-page-scroll');
  await expect(overview.getByRole('heading', { name: provider.name, exact: true })).toBeVisible();
  const cardTitle = overview.getByRole('heading', { name: '接入模型，开始创作' });
  const primaryColor = await cardTitle.evaluate(element => getComputedStyle(element).color);
  await expect(settings.getByText('设置', { exact: true })).toHaveCSS('color', primaryColor);
  await expect(settings.getByRole('heading', { name: 'API 接入', exact: true })).toHaveCSS('color', primaryColor);
  await expect(settings.getByRole('button', { name: 'API 接入', exact: true })).toHaveCSS('color', primaryColor);
  await expect(providerOption).toHaveCSS('color', primaryColor);
  const steps = overview.locator('ol').getByRole('listitem');
  await expect(steps).toHaveCount(3);
  await expect(steps.nth(0)).toContainText('连接服务');
  await expect(steps.nth(1)).toContainText('配置密钥');
  await expect(steps.nth(2)).toContainText('使用模型');
  await expectCardToFillPane(overview);
  const editButton = overview.getByRole('button', { name: '编辑接入配置' });
  await expect(overview.locator('footer').getByRole('button')).toHaveText('编辑接入配置');
  await expect(editButton).toBeInViewport();
  const enabled = overview.getByRole('switch');
  await expect(enabled).toBeChecked();
  await enabled.press('Space');
  await expect(enabled).not.toBeChecked();
  await expect(overview.getByText('当前服务商已停用，启用后恢复调用')).toBeVisible();

  await page.setViewportSize({ width: 390, height: 650 });
  await expect(providerOption).toBeHidden();
  const picker = settings.getByRole('combobox', { name: '服务商与渠道列表' });
  await expect(picker).toHaveValue(provider.id);
  await expect(picker).toHaveCSS('color', primaryColor);
  const endpoint = overview.getByText(provider.baseUrl, { exact: true });
  await expect(endpoint).toBeVisible();
  expect(await endpoint.evaluate(element => element.getBoundingClientRect().height)).toBeGreaterThan(20);
  expect(await panel.evaluate(element => element.scrollWidth - element.clientWidth)).toBe(0);

  await editButton.scrollIntoViewIfNeeded();
  await expect(editButton).toBeInViewport();
  await editButton.click();
  const back = settings.getByRole('button', { name: '返回展示卡片' });
  await expect(back).toBeFocused();
  await expect(back).toBeInViewport();
  await expect(settings.getByPlaceholder('https://api.example.com')).toHaveValue(provider.baseUrl);
  await back.click();
  await expect(overview).toBeVisible();

  await picker.selectOption('comfly_gateway');
  await expect(settings.getByRole('region', { name: /Comfly/ }).locator('header')).toContainText('企业级大模型聚合网关');
  await expect(settings.getByRole('button', { name: '配置 API 密钥', exact: true })).toBeVisible();

  await picker.selectOption('openai_official');
  const openAI = settings.getByRole('region', { name: /OpenAI/i });
  await expect(openAI.getByText('音频', { exact: true })).toBeVisible();
  await expect(openAI.getByText('视频', { exact: true })).toHaveCount(0);

  await picker.selectOption('qianwen_platform');
  const qwen = settings.getByRole('region', { name: '千问创作', exact: true });
  await expect(qwen.getByText('https://maas.qianwenaiapi.com', { exact: true })).toBeVisible();
  await expect(qwen.getByRole('button', { name: '配置 API 密钥', exact: true })).toBeVisible();
  await expect(qwen.getByRole('img', { name: 'Qwen', exact: true })).toBeVisible();
  await page.setViewportSize({ width: 1220, height: 790 });
  await expect(settings.getByRole('button', { name: /千问创作/ }).getByRole('img', { name: 'Qwen', exact: true })).toBeVisible();
});

test('Gemini and Anthropic gateways take a manual address and clear the previous channel credential', async ({ page }) => {
  await page.setViewportSize({ width: 1220, height: 790 });
  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: 'API 接入', exact: true }).click();

  for (const [providerType, catalogPath] of [['gemini', '/v1beta/models'], ['anthropic', '/v1/models']]) {
    await settings.getByRole('button', { name: '添加服务商', exact: true }).click();
    const presets = settings.getByRole('combobox', { name: '从服务商预设填写' });
    await expect(presets.locator('option[value="Anthropic"], option[value="Google Gemini"]')).toHaveCount(0);
    await presets.selectOption('OpenAI');
    const form = settings.locator('form').filter({ has: page.getByRole('combobox', { name: '服务商类型' }) });
    const address = form.getByPlaceholder('https://...', { exact: true });
    const key = form.getByPlaceholder('可选，可在添加后配置');
    const save = form.getByRole('button', { name: '创建并保存' });
    const protocol = form.getByRole('combobox', { name: '服务商类型' });
    await expect(address).toHaveValue('https://api.openai.com');
    await key.fill('fixture-previous-channel');
    await protocol.selectOption('custom');
    await expect(address).toHaveValue('https://api.openai.com');
    await expect(key).toHaveValue('fixture-previous-channel');
    await protocol.selectOption(providerType);
    await expect(address).toHaveValue('');
    await expect(key).toHaveValue('');
    await expect(save).toBeDisabled();

    const name = `自定义网关 ${providerType}`;
    const baseUrl = `https://${providerType}.gateway.example`;
    await form.getByPlaceholder('例如：Comfly 网关 / OpenAI').fill(name);
    await address.fill(baseUrl);
    await save.click();
    await expect(settings.getByRole('region', { name, exact: true })).toBeVisible();
    const saved = await page.evaluate(name => {
      const rows: { name: string; apiKey: string; providerType: string; baseUrl: string; catalogPath: string }[]
        = JSON.parse(localStorage.getItem('beike_api_providers_v2') || '[]');
      return rows.find(row => row.name === name);
    }, name);
    expect(saved).toMatchObject({ name, providerType, baseUrl, catalogPath, apiKey: '' });
  }
});

test('API access logos use white tiles across themes and views', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/settings');
  const brands = ['贝壳AGI', 'Comfly', 'Fal', 'SoonStudio', 'OpenAI', 'Qwen', 'Moark', 'MetaSo', 'Sand AI'];
  for (const theme of ['light', 'dark']) {
    await page.evaluate(value => localStorage.setItem('beike_theme', value), theme);
    await page.reload();
    const settings = page.getByRole('dialog', { name: '设置', exact: true });
    const html = page.locator('html');
    if (theme === 'dark') await expect(html).toHaveClass(/\bdark\b/);
    else await expect(html).not.toHaveClass(/\bdark\b/);
    await settings.getByRole('button', { name: 'API 接入', exact: true }).click();
    const nav = settings.getByRole('complementary', { name: '服务商与渠道列表' });
    const rem = await html.evaluate(element => parseFloat(getComputedStyle(element).fontSize));
    for (const brand of brands) {
      const logo = nav.getByRole('img', { name: brand, exact: true });
      await expect(logo).toBeVisible();
      const frame = logo.locator('..');
      await expect(frame).toHaveCSS('background-color', 'rgb(255, 255, 255)');
      const frameSize = await frame.evaluate(element => {
        const style = getComputedStyle(element);
        return { width: parseFloat(style.width), height: parseFloat(style.height) };
      });
      expect(frameSize.width).toBeCloseTo(2 * rem, 1);
      expect(frameSize.height).toBe(frameSize.width);
      await expect.poll(() => logo.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
      if (brand === '贝壳AGI') await expect(logo).toHaveAttribute('src', '/app_logo.png');
      await nav.getByRole('button').filter({ has: page.getByRole('img', { name: brand, exact: true }) }).click();
      const detail = settings.getByRole('region').getByRole('img', { name: brand, exact: true });
      await expect(detail).toHaveAttribute('src', (await logo.getAttribute('src'))!);
      await expect(detail.locator('..')).toHaveCSS('background-color', 'rgb(255, 255, 255)');
      expect(await detail.locator('..').evaluate(element => parseFloat(getComputedStyle(element).width))).toBeCloseTo(2.75 * rem, 1);
    }
    const extension = nav.getByRole('button', { name: '万邦电商采集' });
    const logo = extension.getByRole('img', { name: 'OneBound' });
    await expect.poll(() => logo.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
    await expect(logo.locator('..')).toHaveCSS('background-color', 'rgb(255, 255, 255)');
    await extension.click();
    await expect(settings.locator('.settings-service-identity').getByRole('img', { name: 'OneBound' }).locator('..')).toHaveCSS('background-color', 'rgb(255, 255, 255)');
  }
});

test('saving a Moark token configures all seven models on the same channel', async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify([
      { id: 'minimax_official', name: 'MiniMax 官方', baseUrl: 'https://api.minimax.cn', providerType: 'openai', apiKey: '' },
    ]));
  });
  await page.setViewportSize({ width: 1220, height: 790 });
  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: 'API 接入', exact: true }).click();
  await expect(settings.getByRole('button', { name: /MiniMax 官方/ })).toHaveCount(0);
  await expect(settings.getByRole('button', { name: /秘塔海螺 H3/ })).toBeVisible();
  const provider = settings.getByRole('button', { name: /模力方舟/ });
  await expect(provider.getByRole('img', { name: 'Moark', exact: true })).toBeVisible();
  await provider.click();
  const card = settings.getByRole('region', { name: '模力方舟', exact: true });
  const logo = card.getByRole('img', { name: 'Moark', exact: true });
  await expect(logo).toBeVisible();
  await expect(logo).toHaveJSProperty('naturalWidth', 128);
  await expect(card.getByText('https://api.moark.com', { exact: true })).toBeVisible();
  await card.getByRole('button', { name: '配置 API 密钥' }).click();
  await settings.getByPlaceholder('sk-...').fill('fixture-moark-key');
  await settings.getByRole('button', { name: '保存配置', exact: true }).click();
  await expect(card.getByRole('button', { name: '编辑接入配置' })).toBeVisible();
  const models = await page.evaluate(() => ['chat', 'image', 'video'].map(kind => {
    const stored = JSON.parse(localStorage.getItem('beike_modality_models_v1_' + kind) || '[]') as Array<{ channelId: string; modelId: string }>;
    return stored.filter(item => item.channelId === 'moark').map(item => item.modelId);
  }));
  expect(models).toEqual([
    ['DeepSeek-V4.1-Flash-1017', 'kimi-k3.1-pro', 'qwen3.8-max', 'GLM-5.3'],
    ['minimax-h3-image'],
    ['MiniMax-H3', 'wan3.0-video'],
  ]);
});

test('Metaso upgrades the connection check and binds picture and video to the saved channel', async ({ page }) => {
  await page.addInitScript(() => {
    if (localStorage.getItem('beike_api_providers_v2')) return;
    localStorage.setItem('beike_api_providers_v2', JSON.stringify([{
      id: 'mita', name: '秘塔海螺 H3', providerType: 'custom', enabled: true,
      baseUrl: 'https://api.metaso.cn', apiKey: 'fixture-metaso-key', catalogPath: '/v1/models',
    }]));
  });
  await page.route('**/api/system/models/fetch', route => {
    expect(route.request().postDataJSON()).toMatchObject({
      baseUrl: 'https://metaso.cn', apiKey: 'fixture-metaso-key',
      catalogPath: '/api/openai/v1/models', isPing: true, strict: true,
    });
    expect(route.request().headers()['x-custom-api-key']).toBeUndefined();
    expect(route.request().headers()['x-custom-base-url']).toBeUndefined();
    return route.fulfill({ json: { success: true, models: [{ id: 'MiniMax-H3' }], count: 1 } });
  });
  await page.setViewportSize({ width: 1220, height: 790 });
  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: 'API 接入', exact: true }).click();
  await settings.getByRole('button', { name: /秘塔海螺 H3/ }).click();
  const card = settings.getByRole('region', { name: '秘塔海螺 H3', exact: true });
  await expect(card.getByText('图像', { exact: true })).toBeVisible();
  await expect(card.getByText('视频', { exact: true })).toBeVisible();
  await card.getByRole('button', { name: '编辑接入配置' }).click();
  const storedBase = await page.evaluate(() => JSON.parse(localStorage.getItem('beike_api_providers_v2') || '[]')
    .find((item: { id: string }) => item.id === 'mita')?.baseUrl as string | undefined);
  expect(storedBase).toBe('https://metaso.cn');
  const base = settings.getByPlaceholder('https://api.example.com');
  const probe = settings.getByRole('button', { name: '检测连接', exact: true });
  await base.fill('');
  await expect(probe).toBeDisabled();
  await base.fill('https://metaso.cn');
  await probe.click();
  await expect(settings.getByRole('button', { name: /秘塔海螺 H3.*模型目录测试通过.*连接正常/ })).toBeVisible();
  await settings.getByRole('button', { name: '保存配置', exact: true }).click();
  await expect(card.getByRole('button', { name: '编辑接入配置' })).toBeVisible();
  const models = await page.evaluate(() => ['image', 'video'].map(kind => {
    const stored = JSON.parse(localStorage.getItem('beike_modality_models_v1_' + kind) || '[]') as Array<{ channelId: string; modelId: string }>;
    return stored.filter(item => item.channelId === 'mita').map(item => item.modelId);
  }));
  expect(models).toEqual([['minimax-h3-image'], ['MiniMax-H3']]);
});

test('Fal connection distinguishes a verified relay key from unverified queue access', async ({ page }) => {
  const provider = { ...fixtureProvider, name: 'Fal 测试渠道', baseUrl: 'https://ai.comfly.org', providerType: 'fal' };
  await page.addInitScript(value => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify([value]));
  }, provider);
  let rejectKey = false;
  await page.route('**/api/system/models/fetch', route => {
    expect(route.request().postDataJSON()).toMatchObject({
      baseUrl: provider.baseUrl, apiKey: provider.apiKey, providerType: 'fal', isPing: true,
    });
    return rejectKey ? route.fulfill({
      status: 401, json: { success: false, provider: 'fal', gatewayStatus: 401, error: 'Invalid API key' },
    }) : route.fulfill({
      json: { success: true, provider: 'fal', models: [], count: 0, credentialVerified: true },
    });
  });

  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: 'API 接入', exact: true }).click();
  await settings.getByRole('button', { name: /Fal 测试渠道/ }).click();
  await settings.getByRole('button', { name: '编辑接入配置', exact: true }).click();
  const check = settings.getByRole('button', { name: '检测连接', exact: true });
  await check.click();
  await expect(settings.getByRole('status').filter({ hasText: '队列权限待验证' })).toBeVisible();
  await expect(settings.getByText('Comfly 密钥已通过只读验证，Fal 队列当前是否可用尚未验证。', { exact: true }).last()).toBeVisible();
  await expect(settings.getByText('连接正常', { exact: true })).toHaveCount(0);

  rejectKey = true;
  await check.click();
  await expect(settings.getByRole('alert').filter({ hasText: /API (?:密钥|Key)/ })).toBeVisible();
  await expect(settings.getByRole('status').filter({ hasText: '队列权限待验证' })).toHaveCount(0);
});

test('platform compute fills the details pane and keeps key binding usable on a phone', async ({ page }) => {
  let hasActiveKey = false;
  const fixtureKey = 'sk-bk-test-key';
  await page.route('**/api/auth/me', route => route.fulfill({
    json: { ...fixtureAuthSession, quota: { ...fixtureAuthSession.quota, hasActiveKey } },
  }));
  await page.route('**/api/relay/catalog', route => route.fulfill({
    json: {
      success: true, pointsPerYuan: 10,
      items: [
        { modelId: 'gpt-6-luna', name: '测试文本模型', modality: 'multimodal' },
        { modelId: 'gpt-image-2.6-sunburst', name: '测试图像模型', modality: 'image' },
        ...(hasActiveKey ? [{ modelId: 'kling-4.0', name: '测试视频模型', modality: 'video' }] : []),
      ],
    },
  }));
  await page.route('**/api/relay/keys/bind', route => {
    const { key } = route.request().postDataJSON();
    if (key !== fixtureKey) return route.fulfill({ status: 400, json: { error: '测试密钥无效' } });
    hasActiveKey = true;
    return route.fulfill({ json: { success: true, activeKey: { keyPrefix: 'sk-bk-test…' } } });
  });
  await page.addInitScript(() => localStorage.setItem('beike_theme', 'dark'));
  await page.setViewportSize({ width: 1290, height: 850 });
  await page.goto('/settings');

  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: 'API 接入', exact: true }).click();
  await settings.getByRole('button', { name: /贝壳后台算力 API/ }).click();
  const card = settings.getByRole('region', { name: '贝壳后台算力 API', exact: true });
  await expect(card.getByRole('status')).toHaveText('未绑定 Key');
  const capabilities = card.getByRole('list').filter({ hasText: '文本' });
  await expect(capabilities.getByRole('listitem')).toHaveText(['文本', '图像']);
  const steps = card.locator('ol').getByRole('listitem');
  await expect(steps).toHaveCount(3);
  await expect(steps.nth(0)).toContainText('向管理员领取');
  await expect(steps.nth(1)).toContainText('在下方验证并绑定');
  await expect(steps.nth(2)).toContainText('切到「平台算力」');
  await expectCardToFillPane(card);

  await page.setViewportSize({ width: 390, height: 650 });
  const input = card.getByLabel('绑定贝壳后台算力 Key', { exact: true });
  const submit = card.getByRole('button', { name: '验证并绑定激活' });
  await expect(input).toHaveAttribute('type', 'password');
  await expect(submit).toBeDisabled();
  await submit.scrollIntoViewIfNeeded();
  await expect(submit).toBeInViewport();
  const panel = settings.locator('.settings-page-scroll');
  expect(await panel.evaluate(element => element.scrollWidth - element.clientWidth)).toBe(0);

  await input.fill('invalid-fixture');
  await submit.click();
  await expect(card.getByRole('alert')).toHaveText('测试密钥无效');
  await expect(input).toHaveAttribute('aria-invalid', 'true');
  await expect(input).toHaveValue('');
  await input.fill(` ${fixtureKey} `);
  await submit.click();
  await expect(card.getByRole('status')).toHaveText('已连接');
  await expect(steps.nth(1)).toContainText('已绑定当前账号');
  await expect(capabilities.getByRole('listitem')).toHaveText(['文本', '图像', '视频']);
  await expect(card.getByLabel('更换 / 绑定新算力 Key')).toHaveValue('');
  await expect(submit).toBeDisabled();
  await page.setViewportSize({ width: 1290, height: 850 });
  await expectCardToFillPane(card);
});

for (const alreadyConfigured of [true, false]) {
  test(`Qianwen image presets are selectable on canvas ${alreadyConfigured ? 'after upgrading a saved channel' : 'after saving a new key'}`, async ({ page }) => {
    await page.setViewportSize({ width: 1220, height: 790 });
    await page.addInitScript(saved => {
      if (saved && !localStorage.getItem('beike_api_providers_v2')) {
        localStorage.setItem('beike_api_providers_v2', JSON.stringify([{
          id: 'qianwen_platform', name: '千问 AI 平台', providerType: 'dashscope', enabled: true,
          baseUrl: 'https://maas.qianwenaiapi.com', apiKey: 'fixture-qwen-key',
        }]));
      }
      if (localStorage.getItem('beike_canvas_projects_store')) return;
      const project = {
        id: 'qwen-presets', title: '千问预设', createdAt: 1, updatedAt: 2, viewport: { x: 0, y: 0, zoom: 1 },
        edges: [], nodes: [{
          id: 'qwen-drawing', type: 'drawing', generationKind: 'image', title: '绘画',
          x: 160, y: 240, width: 250, height: 250, createdAt: 1,
        }],
      };
      localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [project] } }));
    }, alreadyConfigured);
    await page.goto('/?view=canvas&project=qwen-presets');
    if (!alreadyConfigured) {
      await expect(page.getByRole('heading', { name: '千问预设' })).toBeVisible();
      await page.keyboard.press('ControlOrMeta+Comma');
      const settings = page.getByRole('dialog', { name: '设置', exact: true });
      await settings.getByRole('button', { name: 'API 接入', exact: true }).click();
      await settings.getByRole('button', { name: /千问创作/ }).click();
      await settings.getByRole('button', { name: '配置 API 密钥' }).click();
      await settings.getByPlaceholder('sk-...').fill('fixture-qwen-key');
      await settings.getByRole('button', { name: '保存配置', exact: true }).click();
      await expect(settings.getByRole('button', { name: '编辑接入配置' })).toBeVisible();
      await settings.getByRole('button', { name: '关闭', exact: true }).click();
    }

    await page.locator('[data-canvas-node-id="qwen-drawing"]').click();
    const trigger = page.locator('[data-gen-dropdown-type="model"]:visible');
    await trigger.click();
    const menu = page.getByRole('dialog', { name: '选择绘图模型', exact: true });
    await menu.getByRole('button', { name: '自配', exact: true }).click();
    if (alreadyConfigured) {
      await expect(menu.getByRole('group', { name: '服务商筛选' })).toHaveCount(0);
    } else {
      await menu.getByRole('button', { name: '千问创作', exact: true }).click();
    }
    const model = menu.locator('[role="button"][title]').and(menu.getByTitle(/\nqwen-image-3\.0-pro(?: · |\n|$)/));
    await expect(model).toBeVisible();
    await model.click();
    await expect(trigger).toContainText(/qwen-image-3\.0-pro|Qwen.*3.*Pro/i);
  });
}

test('each gateway discovers and imports checked models into its own channel', async ({ page }) => {
  const providers = [
    { id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org', catalogPath: '/v1/models', providerType: 'openai', apiKey: 'fixture-comfly' },
    { id: 'soonstudio', name: 'SoonStudio', baseUrl: 'https://api.soonstudio.ai', catalogPath: '/v1/model-catalog', providerType: 'openai', apiKey: 'fixture-soon' },
    { id: 'provider_discovery', name: '自定义测试网关', baseUrl: 'https://gateway.example', catalogPath: '/api/catalog', providerType: 'custom', apiKey: 'fixture-custom' },
  ];
  const discovered = [
    { id: 'vendor/catalog-image-v1', name: 'Catalog Image', isImage: true },
    { id: 'vendor/catalog-video-v1', name: 'Catalog Video', isVideo: true },
    { id: 'vendor/catalog-chat-v1', name: 'Catalog Chat', category: 'text' },
  ];
  await page.addInitScript(providers => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers.map((provider, index) => ({
      ...provider, enabled: true, isRemovable: index === 2, isCustom: index === 2,
    }))));
  }, providers);
  const requests: unknown[] = [];
  await page.route('**/api/system/models/fetch', async route => {
    requests.push(route.request().postDataJSON());
    expect(route.request().headers()['x-custom-api-key']).toBeUndefined();
    await route.fulfill({ json: { success: true, models: discovered } });
  });

  await page.setViewportSize({ width: 1220, height: 790 });
  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: 'API 接入', exact: true }).click();
  for (const [index, provider] of providers.entries()) {
    await settings.getByRole('button', { name: new RegExp(provider.name === 'Comfly 网关' ? 'Comfly' : provider.name) }).click();
    await settings.getByRole('button', { name: '编辑接入配置' }).click();
    await settings.getByRole('button', { name: '发现模型' }).click();
    const image = settings.getByRole('checkbox', { name: /Catalog Image/ });
    await expect(image).toBeEnabled();
    expect(requests[index]).toMatchObject({
      baseUrl: provider.baseUrl, apiKey: provider.apiKey, providerType: provider.providerType,
      catalogPath: provider.catalogPath, catalogProtocol: 'openai', isPing: true, strict: true,
    });
    await image.check();
    await settings.getByRole('button', { name: '导入所选模型（1）' }).click();
    await expect(settings.getByText('已为当前渠道导入 1 个模型。')).toBeVisible();
    await expect(image).toBeDisabled();
    await expect(settings.getByRole('checkbox', { name: /Catalog Video/ })).not.toBeChecked();
    await expect(settings.getByRole('checkbox', { name: /Catalog Chat/ })).not.toBeChecked();
    await settings.getByRole('button', { name: '返回展示卡片' }).click();
  }

  const persisted = await page.evaluate(() => {
    const read = (kind: string) => JSON.parse(localStorage.getItem('beike_modality_models_v1_' + kind) || '[]')
      .filter((entry: { modelId: string }) => entry.modelId.startsWith('vendor/catalog-'))
      .map(({ modelId, channelId }: { modelId: string; channelId: string }) => ({ modelId, channelId }));
    return { image: read('image'), video: read('video'), chat: read('chat') };
  });
  expect(persisted).toEqual({
    image: providers.map(({ id }) => ({ modelId: discovered[0].id, channelId: id })),
    video: [],
    chat: [],
  });
});
