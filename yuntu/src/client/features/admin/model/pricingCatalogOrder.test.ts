import type { ModelPricingMatrixItem } from '@shared/contracts/admin';
import { describe, expect, it } from 'vitest';

import {
  computeDraftSellCny,
  computeLiveMarginPct,
  formatAveragingModeLabel,
  formatWeightSourceLabel,
} from './pricingCatalogOrder';

function makeItem(overrides: Partial<ModelPricingMatrixItem> & { modelId: string; modality: string }): ModelPricingMatrixItem {
  const isToken = overrides.modality === 'multimodal';
  return {
    name: overrides.name ?? overrides.modelId,
    vendor: overrides.vendor ?? '',
    billing: overrides.billing ?? (isToken ? 'token' : 'unit'),
    unit: overrides.unit ?? (overrides.modality === 'image' ? 'image' : overrides.modality === 'video' ? 'second' : overrides.modality === 'voice' ? 'request' : 'million_tokens'),
    officialCostCurrency: 'CNY',
    officialCostYuan: 0.2,
    officialCostOutYuan: isToken ? 0.6 : 0,
    pricePoints: isToken ? 0 : 4,
    priceInPoints: isToken ? 80 : 0,
    priceOutPoints: isToken ? 240 : 0,
    priceCnyYuan: isToken ? 12 : 0.4,
    avgCostCnyYuan: 0.2,
    minCostCnyYuan: 0.2,
    maxCostCnyYuan: 0.2,
    avgMarginBp: 5000,
    avgMarginPercent: 50,
    worstMarginBp: 5000,
    worstMarginPercent: 50,
    suggestedPoints: isToken ? 17.15 : 3,
    suggestedInPoints: isToken ? 11.43 : 0,
    suggestedOutPoints: isToken ? 34.29 : 0,
    avgWeightSource: 'official_ref',
    boundChannelCount: 0,
    healthyChannelCount: 0,
    lossChannelCount: 0,
    status: 'unconfigured',
    enabled: true,
    channelMargins: [],
    ...overrides,
  };
}

describe('pricingCatalogOrder', () => {
  const sampleModels: ModelPricingMatrixItem[] = [
    makeItem({ modelId: 'gpt-image-2.6-sunburst', name: 'GPT-Image-2.6 Sunburst', modality: 'image', vendor: 'openai' }),
    makeItem({ modelId: 'gpt-6-luna', name: 'GPT-6 Luna', modality: 'multimodal', vendor: 'openai', boundChannelCount: 1, status: 'loss' }),
  ];

  it('computes active plaza draft unit and token prices and formats pricing rules', () => {
    const unitItem = sampleModels[0];
    const unitSell = computeDraftSellCny(unitItem, { pricePoints: '5', priceInPoints: '', priceOutPoints: '' }, 10);
    expect(unitSell).toBeCloseTo(0.5);
    expect(computeLiveMarginPct(unitSell, 0.2)).toBeCloseTo(60);

    const tokenItem = sampleModels[1];
    const tokenSell = computeDraftSellCny(tokenItem, { pricePoints: '', priceInPoints: '100', priceOutPoints: '300' }, 10);
    // (0.75 * 100 + 0.25 * 300) / 10 = 15.0 CNY
    expect(tokenSell).toBeCloseTo(15);
    expect(formatAveragingModeLabel('weighted')).toBe('路由/流量加权均价');
    expect(formatWeightSourceLabel('recent_traffic')).toBe('近7天实调加权');
  });
});
