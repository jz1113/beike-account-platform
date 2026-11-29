import { configureModalityModels, expect, fixtureAuthSession, fixtureProvider, test } from './browser-fixtures';
import { readFileSync } from 'node:fs';

const modelCatalog = JSON.parse(readFileSync(new URL('../../../src/shared/data/modelCatalog.json', import.meta.url), 'utf8')) as {
  retiredMultimodalModels: string[];
  retiredImageModels: string[];
  retiredVideoModels: string[];
};

test('model settings only offer configured vendor filters and manual model entry', async ({ page }) => {
  await configureModalityModels(page, [
    { modality: 'chat', models: [
      { id: 'existing-chat', name: 'Existing Claude', modelId: 'openai/claude-opus-5-5', modality: 'chat', vendor: 'openai', isCustom: true, isDefault: true },
    ] },
    { modality: 'image', models: [
      { id: 'existing-image', name: 'Existing Seedream', modelId: 'doubao-seedream-5-5-261028', modality: 'image', vendor: 'bytedance', isCustom: true },
    ] },
    { modality: 'video', models: [
      { id: 'existing-video', name: 'Existing Veo', modelId: 'veo3.1', modality: 'video', vendor: 'google', isCustom: true },
    ] },
    { modality: 'voice', models: [
      { id: 'existing-voice', name: 'Speech preset', modelId: 'speech-2.8-hd', modality: 'voice', vendor: 'minimax', isCustom: true },
    ] },
  ]);
  let catalogRequests = 0;
  await page.route('**/api/system/models/fetch', route => {
    catalogRequests += 1;
    return route.fulfill({ json: { success: true, models: [] } });
  });

  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  const vendorButtons = settings.locator('button[data-vendor-id]');
  for (const [section, vendor, name] of [
    ['多模态', 'anthropic', 'Claude Opus 5.5'],
    ['绘画', 'bytedance', 'Seedream 5.5'],
    ['视频', 'google', 'Veo 3.1'],
    ['语音', 'minimax', 'MiniMax Speech 2.8 HD'],
  ]) {
    await settings.getByRole('button', { name: new RegExp(`^${section} `) }).click();
    await expect(vendorButtons).toHaveCount(1);
    await expect(vendorButtons).toHaveAttribute('data-vendor-id', vendor);
    await expect(vendorButtons.locator('img:visible')).toBeVisible();
    await expect(settings.getByText(name, { exact: true })).toBeVisible();
    await expect(settings.getByRole('button', { name: '手动添加', exact: true })).toBeVisible();
    await expect(settings.getByRole('button', { name: '同步模型', exact: true })).toHaveCount(0);
  }
  expect(catalogRequests).toBe(0);
});

test('manual add keeps precise IDs and binds each channel independently', async ({ page }) => {
  await configureModalityModels(page, [{ modality: 'image', models: [] }]);
  const modelId = 'api/GPT-image-New';
  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: /^绘画 / }).click();
  await expect(settings.locator('button[data-vendor-id]')).toHaveCount(0);
  const topAdd = settings.getByRole('button', { name: '手动添加', exact: true }).first();
  const form = settings.locator('form').filter({ has: page.getByRole('combobox', { name: '渠道', exact: true }) });
  const submit = async (channel?: string) => {
    await topAdd.click();
    await form.getByRole('textbox', { name: /模型 ID/ }).fill(` ${modelId} `);
    if (channel) await form.getByRole('combobox', { name: '渠道', exact: true }).selectOption(channel);
    await form.getByRole('button', { name: '添加', exact: true }).click();
  };

  await submit();
  await expect(form).toBeHidden();
  await expect(settings.locator('button[data-vendor-id="openai"]')).toHaveAttribute('aria-pressed', 'true');
  await submit(fixtureProvider.id);
  await expect(form).toBeHidden();
  const card = settings.getByRole('article', { name: modelId, exact: true });
  await expect(card).toHaveCount(1);
  await expect(card.getByRole('button', { name: '测试渠道', exact: true })).toBeVisible();
  await expect(card.getByRole('button', { name: /全局默认/ })).toBeVisible();
  await expect(settings.getByRole('button', { name: '绘画 1', exact: true })).toBeVisible();
  await expect(card.getByRole('combobox', { name: '渠道', exact: true })).toHaveCount(0);
  await card.getByRole('button', { name: '展开参数配置', exact: true }).click();
  const channelPicker = card.getByRole('combobox', { name: '渠道', exact: true });
  await expect(channelPicker.locator('option')).toHaveText(['测试渠道', '全局默认']);
  await channelPicker.selectOption({ label: '测试渠道' });
  const routeUrl = card.getByRole('textbox', { name: '地址', exact: true });
  await routeUrl.fill('https://named-route.example/v1');
  await channelPicker.selectOption({ label: '全局默认' });
  await expect(routeUrl).toHaveValue('');
  await channelPicker.selectOption({ label: '测试渠道' });
  await expect(routeUrl).toHaveValue('https://named-route.example/v1');
  await submit(fixtureProvider.id);
  await expect(form).toBeVisible();
  await expect(page.getByText('该渠道已配置此模型 ID', { exact: true })).toBeVisible();

  const models = await page.evaluate(() => JSON.parse(localStorage.getItem('beike_modality_models_v1_image') || '[]'));
  expect(models).toHaveLength(2);
  expect(models).toEqual(expect.arrayContaining([
    expect.objectContaining({ modelId, vendor: 'openai', useGlobalChannel: true }),
    expect.objectContaining({ modelId, vendor: 'openai', channelId: fixtureProvider.id, baseUrl: 'https://named-route.example/v1' }),
  ]));
});

test('multimodal settings list the retained versions with their existing channels', async ({ page }) => {
  const retained = [
    ['OpenAI', 'gpt-6-sol'], ['Google', 'gemini-3.8-flash'], ['Anthropic', 'claude-fable-5-1'],
    ['DeepSeek', 'deepseek-v4.1-flash-1017'],
  ];
  const hidden = ['gpt-5.6-luna-2026-07-01', 'gemini-3.7-flash', 'claude-fable-5', 'deepseek-v4.1-flash-0917'];
  const retired = modelCatalog.retiredMultimodalModels;
  const rows = [...retained.map(([, id]) => id), ...hidden, ...retired,
    'openai-responses:openai/gpt-5.6-sol', 'deepseek-v4.1-flash-1017'];
  await configureModalityModels(page, [{ modality: 'chat', models: rows.map((modelId, index) => ({
    id: `saved-chat-${index}`, modelId, name: modelId, modality: 'chat', isCustom: true,
    ...(index === rows.length - 1 ? { channelId: 'comfly_gateway' } : {}),
  })) }]);
  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: '多模态 4', exact: true }).click();
  await expect(settings.getByRole('button', { name: '小米', exact: true })).toHaveCount(0);
  for (const [vendor, id] of retained) {
    await settings.getByRole('button', { name: vendor, exact: true }).click();
    await expect(settings.getByRole('article')).toHaveCount(1);
    await expect(settings.getByRole('article', { name: id, exact: true })).toBeVisible();
  }
  const deepSeek = settings.getByRole('article', { name: 'deepseek-v4.1-flash-1017', exact: true });
  await expect(deepSeek.getByRole('button', { name: '测试渠道', exact: true })).toBeVisible();
  await expect(deepSeek.getByRole('button', { name: /Comfly/ })).toBeVisible();
  await settings.getByRole('button', { name: '手动添加', exact: true }).click();
  await settings.getByRole('textbox', { name: /模型 ID/ }).fill('kimi-k3.1-pro-highspeed');
  await settings.getByRole('button', { name: '添加', exact: true }).click();
  await expect(page.getByText('该模型已下架，请填写其他模型 ID', { exact: true })).toBeVisible();
  const saved = await page.evaluate(() => JSON.parse(localStorage.getItem('beike_modality_models_v1_chat') || '[]'));
  expect(saved.map((model: { modelId: string }) => model.modelId))
    .toEqual([...retained.map(([, id]) => id), ...hidden, 'deepseek-v4.1-flash-1017']);
});

test('media settings hide retired routes and display long model names in full', async ({ page }) => {
  const longName = 'doubao-seedance-2.5-flash-production-reference-to-video-with-a-long-configured-model-name';
  const imageIds = [
    'gpt-image-2.6-flare', 'gpt-image-2.6-flare-2k', 'gpt-image-2.6-flare-4k', 'gpt-image-2.5-sunburst-4k-2026-09-08',
    'gemini-nano-banana-2.1', 'nano-banana-2.1', 'qwen-image-3.0-pro',
  ];
  const retiredImageIds = [...modelCatalog.retiredImageModels, 'google/nano-banana-lite',
    'gemini-3.1-flash-image-preview-512px', 'fal-ai/nano-banana-pro/edit', 'alibaba/qwen-image-3/text-to-image'];
  const videoIds = ['veo3.1-fast', 'gemini-omni-1.1-flash', longName];
  const retiredVideoIds = [...modelCatalog.retiredVideoModels, 'google/gemini-omni-1.1-flash',
    'vendor/net-veo-3.1-components-4k', 'xai/grok-imagine-video-1-5'];
  const rows = (ids: string[], modality: 'image' | 'video') => ids.map((modelId, index) => ({
    id: `${modality}-${index}`, name: modelId, modelId, modality, isCustom: true,
  }));
  await configureModalityModels(page, [{ modality: 'image', models: rows([...imageIds, ...retiredImageIds], 'image') }, { modality: 'video', models: rows([...videoIds, ...retiredVideoIds], 'video') }]);
  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: '绘画 3', exact: true }).click();
  await settings.getByRole('button', { name: 'OpenAI', exact: true }).click();
  await expect(settings.getByRole('article')).toHaveCount(1);
  await expect(settings.getByRole('article', { name: 'gpt-image-2.6-flare', exact: true })).toBeVisible();
  await settings.getByRole('button', { name: 'Google', exact: true }).click();
  await expect(settings.getByRole('article')).toHaveCount(1);
  await expect(settings.getByRole('article', { name: 'gemini-nano-banana-2.1', exact: true })).toBeVisible();
  await settings.getByRole('button', { name: 'Qwen', exact: true }).click();
  await expect(settings.getByRole('article')).toHaveCount(1);
  await expect(settings.getByRole('article', { name: 'qwen-image-3.0-pro', exact: true })).toBeVisible();
  const saved = await page.evaluate(() => JSON.parse(localStorage.getItem('beike_modality_models_v1_image') || '[]'));
  expect(saved.map((model: { modelId: string }) => model.modelId)).toEqual(imageIds);
  await settings.getByRole('button', { name: '手动添加', exact: true }).first().click();
  await settings.getByRole('textbox', { name: /模型 ID/ }).fill('alibaba/qwen-image-3/edit');
  await settings.getByRole('button', { name: '添加', exact: true }).click();
  await expect(page.getByText('该模型已下架，请填写其他模型 ID', { exact: true })).toBeVisible();
  await settings.getByRole('button', { name: '取消', exact: true }).click();

  await settings.getByRole('button', { name: '视频 3', exact: true }).click();
  await settings.getByRole('button', { name: 'Google', exact: true }).click();
  await expect(settings.getByRole('article')).toHaveCount(2);
  await expect(settings.getByRole('article', { name: 'gemini-omni-1.1-flash', exact: true })).toBeVisible();
  const savedVideos = await page.evaluate(() => JSON.parse(localStorage.getItem('beike_modality_models_v1_video') || '[]'));
  expect(savedVideos.map((model: { modelId: string }) => model.modelId)).toEqual(videoIds);
  await settings.getByRole('button', { name: '手动添加', exact: true }).first().click();
  await settings.getByRole('textbox', { name: /模型 ID/ }).fill('google/gemini-omni-1.1-flash');
  await settings.getByRole('button', { name: '添加', exact: true }).click();
  await expect(page.getByText('该模型已下架，请填写其他模型 ID', { exact: true })).toBeVisible();
  await settings.getByRole('button', { name: '取消', exact: true }).click();
  await settings.getByRole('button', { name: '字节跳动', exact: true }).click();
  const card = settings.getByRole('article', { name: longName, exact: true });
  const name = card.getByText(longName, { exact: true });
  await expect(name).toBeVisible();
  await page.setViewportSize({ width: 430, height: 900 });
  expect(await name.evaluate(element => {
    const lineHeight = Number.parseFloat(getComputedStyle(element).lineHeight);
    return element.scrollWidth <= element.clientWidth && element.getBoundingClientRect().height > lineHeight;
  })).toBe(true);
});

test('global API address and key stay in separate autocomplete scopes', async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('beike_modality_global_config_v1', JSON.stringify({
      baseUrl: 'https://api.example.com', apiKey: 'fixture-key',
      baseUrlHistory: ['https://history.example.com'], apiKeyHistory: ['fixture-key'],
    }));
  });
  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  for (const modality of ['多模态', '绘画', '视频', '语音']) {
    await settings.getByRole('button', { name: new RegExp(`^${modality} `) }).click();
    const address = settings.getByLabel('全局地址', { exact: true });
    const key = settings.getByLabel('全局默认Key', { exact: true });
    await expect(address).toBeHidden();
    await settings.getByRole('button', { name: '全局默认配置', exact: true }).click();
    await expect(address).toHaveAttribute('type', 'url');
    await expect(address).toHaveAttribute('autocomplete', 'off');
    await expect(key).toHaveAttribute('type', 'password');
    await expect(key).toHaveAttribute('autocomplete', 'new-password');
    const forms = await settings.locator('input[type=url], input[autocomplete=new-password]').evaluateAll(inputs =>
      inputs.map(el => Array.from((el as HTMLInputElement).form?.elements ?? [], field => (field as HTMLInputElement).type)
        .filter(type => type !== 'button')));
    expect(forms).toEqual([['url'], ['password']]);
    await address.click();
    await expect(settings.getByText('常用服务商与历史地址', { exact: true })).toBeVisible();
    await expect(settings.getByText('https://history.example.com', { exact: true })).toBeVisible();
  }
});

test('model channels can be checked and bound independently without rewriting existing routes', async ({ page }) => {
  const modelId = 'kling-4.0-flash';
  const second = { ...fixtureProvider, id: 'fixture-second', name: '第二渠道', baseUrl: 'https://second.example.com/v1', apiKey: 'fixture-second-key' };
  const absent = { ...fixtureProvider, id: 'fixture-absent', name: '目录缺少型号', baseUrl: 'https://absent.example.com/v1' };
  const unconfigured = { ...fixtureProvider, id: 'fixture-unconfigured', name: '未配置渠道', baseUrl: 'https://unconfigured.example.com/v1', apiKey: '' };
  const providers = [fixtureProvider, second, absent, unconfigured];
  const oldRoutes = [
    { id: 'legacy-flash', modelId, name: '可灵 4.0 Flash', vendor: 'kling', modality: 'video' },
    { id: 'standard-kling', modelId: 'kling-4.0', name: 'Kling 4.0', vendor: 'kling', modality: 'video', channelId: fixtureProvider.id, isDefault: true },
  ];
  await page.addInitScript(({ providers, routes }) => {
    if (!localStorage.getItem('beike_modality_models_v1_video')) {
      localStorage.setItem('beike_modality_models_v1_video', JSON.stringify(routes));
      localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
    }
  }, { providers, routes: oldRoutes });
  await page.route('**/api/auth/me', route => route.fulfill({
    json: { ...fixtureAuthSession, quota: { ...fixtureAuthSession.quota, hasActiveKey: true } },
  }));
  await page.route('**/api/relay/catalog', route => route.fulfill({ json: {
    success: true, pointsPerYuan: 10, items: [{ modelId: 'kling-4.0', name: 'Kling 4.0', modality: 'video' }],
  } }));
  let firstProviderHasExactModel = false;
  const checkedChannels: string[] = [];
  await page.route('**/api/system/models/fetch', route => {
    const body = route.request().postDataJSON();
    const provider = providers.find(item => item.baseUrl === body.baseUrl);
    expect(provider?.apiKey).toBeTruthy();
    expect(body).toMatchObject({ apiKey: provider?.apiKey, strict: true, isPing: true });
    checkedChannels.push(body.baseUrl);
    const matched = provider?.id === second.id || (provider?.id === fixtureProvider.id && firstProviderHasExactModel);
    return route.fulfill({ json: { success: true, models: [
      { id: 'kling-4.0', category: 'video' },
      ...(matched ? [{ id: modelId, category: 'video' }] : []),
      { id: modelId.toUpperCase(), category: 'video' },
    ] } });
  });
  const savedRoutes = () => page.evaluate(() => JSON.parse(localStorage.getItem('beike_modality_models_v1_video') || '[]'));
  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: '视频 2', exact: true }).click();
  await expect(settings.getByRole('button', { name: '全部厂商', exact: true })).toHaveCount(0);
  await expect(settings.getByRole('button', { name: 'Kling', exact: true })).toHaveAttribute('aria-pressed', 'true');
  const flash = settings.getByRole('article', { name: modelId, exact: true });
  const standard = settings.getByRole('article', { name: 'kling-4.0', exact: true });
  await expect(standard).toHaveCount(1);
  await expect(standard.getByRole('button', { name: '云图', exact: true })).toBeVisible();
  await expect(standard.getByRole('button', { name: '测试渠道', exact: true })).toBeVisible();
  await standard.getByRole('button', { name: '管理渠道', exact: true }).click();
  const standardSetup = page.getByRole('dialog', { name: '配置渠道 · Kling 4.0', exact: true });
  await expect(standardSetup.getByRole('listitem', { name: '云图', exact: true })).toContainText('目录支持');
  await expect(standardSetup.getByRole('listitem', { name: fixtureProvider.name, exact: true })).toContainText('已绑定');
  await standardSetup.getByRole('button', { name: '关闭', exact: true }).click();

  await expect(flash.getByText('待配置', { exact: true })).toBeVisible();
  await flash.getByRole('button', { name: '配置渠道', exact: true }).click();
  const setup = page.getByRole('dialog', { name: '配置渠道 · 可灵 4.0 Flash', exact: true });
  await expect(setup.getByRole('textbox', { name: '模型 ID', exact: true })).toHaveValue(modelId);
  await expect(setup.getByRole('textbox', { name: '模型 ID', exact: true })).toHaveAttribute('readonly', '');
  await expect(setup.getByRole('listitem', { name: '云图', exact: true })).toContainText('目录未收录');
  const firstChannel = setup.getByRole('listitem', { name: fixtureProvider.name, exact: true });
  const firstBind = firstChannel.getByRole('button', { name: '绑定渠道', exact: true });
  const firstVerify = firstChannel.getByRole('button', { name: '核对渠道目录', exact: true });
  await expect(firstChannel).toContainText('待核对');
  await expect(firstBind).toHaveCount(0);
  await firstVerify.click();
  await expect(firstChannel).toContainText('目录未收录');
  await expect(firstBind).toHaveCount(0);
  expect(await savedRoutes()).toEqual(oldRoutes);

  firstProviderHasExactModel = true;
  await firstVerify.click();
  await expect(firstBind).toBeVisible();
  expect(await savedRoutes()).toEqual(oldRoutes);
  await page.evaluate(() => {
    const key = 'beike_api_providers_v2';
    const rows = JSON.parse(localStorage.getItem(key) || '[]');
    rows[0].apiKey = 'changed-fixture-key';
    localStorage.setItem(key, JSON.stringify(rows));
  });
  await firstBind.click();
  await expect(firstChannel.getByRole('alert')).toContainText('渠道配置已变化');
  await expect(firstBind).toHaveCount(0);
  expect(await savedRoutes()).toEqual(oldRoutes);
  await page.evaluate(providers => localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers)), providers);
  await firstVerify.click();
  await firstBind.click();
  await expect(setup).toBeVisible();
  await expect(firstChannel).toContainText('已绑定');
  await expect(firstBind).toHaveCount(0);
  await expect(firstVerify).toHaveCount(0);

  const secondChannel = setup.getByRole('listitem', { name: second.name, exact: true });
  const unconfiguredChannel = setup.getByRole('listitem', { name: unconfigured.name, exact: true });
  await expect(unconfiguredChannel).toContainText('渠道未配置或未启用');
  await expect(unconfiguredChannel.getByRole('button')).toHaveCount(0);
  await setup.getByRole('button', { name: '核对未绑定渠道', exact: true }).click();
  await expect(setup.getByRole('listitem', { name: absent.name, exact: true })).toContainText('目录未收录');
  await expect(secondChannel).toContainText('目录支持');
  await secondChannel.getByRole('button', { name: '绑定渠道', exact: true }).click();
  await expect(secondChannel).toContainText('已绑定');
  await setup.getByRole('button', { name: '关闭', exact: true }).click();
  await expect(flash.getByText('可灵 4.0 Flash', { exact: true })).toBeVisible();
  await expect(flash.getByText('待配置', { exact: true })).toHaveCount(0);
  await expect(flash.getByRole('button', { name: fixtureProvider.name, exact: true })).toBeVisible();
  await expect(flash.getByRole('button', { name: second.name, exact: true })).toBeVisible();
  await expect(flash.getByRole('button', { name: '管理渠道', exact: true })).toBeVisible();
  expect(checkedChannels.filter(base => base === fixtureProvider.baseUrl)).toHaveLength(3);
  expect(checkedChannels.slice(3).sort()).toEqual([second.baseUrl, absent.baseUrl].sort());
  expect(await savedRoutes()).toEqual([
    ...oldRoutes,
    expect.objectContaining({ modelId, channelId: fixtureProvider.id, modality: 'video' }),
    expect.objectContaining({ modelId, channelId: second.id, modality: 'video' }),
  ]);
  await page.reload();
  await settings.getByRole('button', { name: '视频 2', exact: true }).click();
  await expect(flash.getByRole('button', { name: fixtureProvider.name, exact: true })).toBeVisible();
  await expect(flash.getByRole('button', { name: second.name, exact: true })).toBeVisible();
});
