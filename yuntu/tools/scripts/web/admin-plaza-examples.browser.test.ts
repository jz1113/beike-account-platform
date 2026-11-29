import { expect, test } from '@playwright/test';
import type { ModelPricingMatrixItem } from '../../../src/shared/contracts/admin';

test('model plaza shows the current assistant endpoint in cURL and JSON examples', async ({ page }) => {
  const model: ModelPricingMatrixItem = {
    modelId: 'gpt-6-luna', name: 'GPT-6 Luna', vendor: 'openai', modality: 'multimodal',
    billing: 'token', unit: 'request', officialCostCurrency: 'CNY', officialCostYuan: 1,
    officialCostOutYuan: 2, pricePoints: 0, priceInPoints: 100, priceOutPoints: 200,
    priceCnyYuan: 1, avgCostCnyYuan: 0, minCostCnyYuan: 0, maxCostCnyYuan: 0,
    avgMarginBp: 0, avgMarginPercent: 0, worstMarginBp: 0, worstMarginPercent: 0,
    suggestedPoints: 0, suggestedInPoints: 100, suggestedOutPoints: 200, avgWeightSource: 'official_ref',
    boundChannelCount: 0, healthyChannelCount: 0, lossChannelCount: 0,
    status: 'unconfigured', enabled: true, channelMargins: [],
  };
  await page.route('**/api/admin/auth/me', route => route.fulfill({
    json: { authenticated: true, admin: { username: 'fixture-admin' }, passwordConfigured: true },
  }));
  await page.route('**/api/admin/pricing', route => route.fulfill({
    json: { setting: { pointsPerYuan: 100, usdToCnyRate: 7, minMarginBp: 1000 }, models: [model] },
  }));

  await page.goto('/admin/plaza');
  await page.getByRole('button', { name: /gpt-6-luna/ }).click();
  await page.getByRole('button', { name: '能力规格与接口' }).click();
  await expect(page.getByText('/api/assistant/turn/start', { exact: true })).toBeVisible();
  const example = page.locator('pre code');
  await expect(example).toContainText('--no-buffer');
  await expect(example).toContainText('beike_user_session=${BEIKE_USER_SESSION}');
  await expect(example).toContainText('/api/assistant/turn/start');
  await page.getByRole('button', { name: 'JSON Body' }).click();
  const body = JSON.parse(await example.innerText());
  expect(body).toEqual({
    model: 'gpt-6-luna',
    textProtocol: 'auto',
    reasoningEffort: 'medium',
    messages: [{ role: 'user', content: '你好，请简述模型能力特点。' }],
  });
});
