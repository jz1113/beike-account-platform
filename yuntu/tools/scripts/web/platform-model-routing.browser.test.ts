import { configureAgentModel, expect, fixtureAuthSession, fixtureProvider, test } from './browser-fixtures';

for (const channel of ['云图', 'API'] as const) {
  test(`a nonempty platform catalog keeps ${channel} dispatch on the selected route`, async ({ page }) => {
    await configureAgentModel(page);
    await page.route('**/api/auth/me', route => route.fulfill({
      json: { ...fixtureAuthSession, quota: { ...fixtureAuthSession.quota, hasActiveKey: true, pointsAvailable: 100 } },
    }));
    await page.route('**/api/relay/catalog', route => route.fulfill({ json: {
      success: true, pointsPerYuan: 10, items: [{
        modelId: 'gpt-6.1-sol', name: 'GPT-6.1 Sol', vendor: 'openai', modality: 'multimodal',
        billing: 'token', unit: 'million_tokens', points: 0, priceInPoints: 100, priceOutPoints: 200, protocols: ['openai'],
      }],
    } }));
    await page.route('**/api/assistant/turn/start', route => route.fulfill({ status: 422, json: { error: '测试已捕获请求' } }));
    await page.goto('/home');
    const composer = page.locator('[data-prompt-composer]:visible');
    await composer.getByTitle(/^当前模型：/).click();
    const picker = page.getByRole('dialog', { name: '选择模型' });
    await picker.getByRole('button', { name: channel, exact: true }).click();
    if (channel === 'API') {
      await picker.getByRole('group', { name: '服务商筛选' }).getByRole('button', { name: fixtureProvider.name, exact: true }).click();
    }
    await picker.getByRole('button', { name: /Sol/i }).first().click();
    await expect(picker).toBeHidden();
    await composer.getByRole('textbox', { name: '提示词' }).fill('验证模型渠道选择');
    const pending = page.waitForRequest('**/api/assistant/turn/start');
    await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
    const request = await pending;
    const body = request.postDataJSON();
    expect(body.model).toBe('gpt-6.1-sol');
    expect(request.headers()['x-relay-mode']).toBe(channel === '云图' ? 'platform_only' : 'byok_only');
    if (channel === '云图') {
      expect(body.customBaseUrl || '').toBe('');
      expect(body.customApiKey || '').toBe('');
      expect(request.headers()['x-custom-api-key']).toBeUndefined();
      expect(request.headers()['x-custom-base-url']).toBeUndefined();
    } else {
      expect(body.customBaseUrl).toBe(fixtureProvider.baseUrl);
      expect(body.customApiKey).toBe(fixtureProvider.apiKey);
    }
  });
}
