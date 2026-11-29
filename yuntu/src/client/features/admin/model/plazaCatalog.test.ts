import type { ModelPricingMatrixItem } from '@shared/contracts/admin';
import { describe, expect, it } from 'vitest';
import { buildPlazaCatalogEntries, getPlazaModelProfile, groupPlazaEntriesByVendor } from './plazaCatalog';

function makeMatrixItem(overrides: Partial<ModelPricingMatrixItem> & { modelId: string }): ModelPricingMatrixItem {
  return {
    name: overrides.name ?? overrides.modelId,
    vendor: overrides.vendor ?? '',
    modality: overrides.modality ?? 'image',
    billing: overrides.billing ?? 'unit',
    unit: overrides.unit ?? 'image',
    officialCostCurrency: 'CNY',
    officialCostYuan: 0.2,
    officialCostOutYuan: 0,
    pricePoints: 3,
    priceInPoints: 0,
    priceOutPoints: 0,
    priceCnyYuan: 0.3,
    avgCostCnyYuan: 0.2,
    minCostCnyYuan: 0.2,
    maxCostCnyYuan: 0.2,
    avgMarginBp: 3333,
    avgMarginPercent: 33.3,
    worstMarginBp: 3333,
    worstMarginPercent: 33.3,
    suggestedPoints: 3,
    suggestedInPoints: 0,
    suggestedOutPoints: 0,
    avgWeightSource: 'official_ref',
    boundChannelCount: 0,
    healthyChannelCount: 0,
    lossChannelCount: 0,
    status: 'healthy',
    enabled: true,
    channelMargins: [],
    ...overrides,
  };
}

describe('plazaCatalog', () => {
  it('filters archived models by default and includes them with flag when requested', () => {
    const models = [
      makeMatrixItem({ modelId: 'seedream-v5.5', modality: 'image' }),
      makeMatrixItem({ modelId: 'legacy-unknown-deprecated-v1', modality: 'image' }),
    ];

    const mainstreamOnly = buildPlazaCatalogEntries(models);
    expect(mainstreamOnly.map((e) => e.item.modelId)).toEqual(['seedream-v5.5']);
    expect(mainstreamOnly[0]?.isArchived).toBe(false);

    const withArchived = buildPlazaCatalogEntries(models, true);
    expect(withArchived).toHaveLength(2);
    expect(withArchived[1]?.isArchived).toBe(true);
  });

  it('orders active vendor groups and ranks newer image models above archived variants', () => {
    const models = [
      makeMatrixItem({ modelId: 'doubao-seedream-4-0-250828', vendor: 'bytedance', archived: true }),
      makeMatrixItem({ modelId: 'gemini-nano-banana-2.1', vendor: 'google', boundChannelCount: 2, status: 'partial_risk' }),
      makeMatrixItem({ modelId: 'seedream-v5.5', vendor: 'bytedance' }),
      makeMatrixItem({ modelId: 'gpt-image-2.6-sunburst', vendor: 'openai' }),
    ];
    const active = groupPlazaEntriesByVendor(buildPlazaCatalogEntries(models));
    expect(active.map(group => group.vendorId)).toEqual(['google', 'openai', 'bytedance']);
    expect(active.find(group => group.vendorId === 'bytedance')?.items.map(entry => entry.item.modelId))
      .toEqual(['seedream-v5.5']);

    const expanded = groupPlazaEntriesByVendor(buildPlazaCatalogEntries(models, true));
    expect(expanded.find(group => group.vendorId === 'bytedance')?.items.map(entry => [entry.item.modelId, entry.isArchived]))
      .toEqual([['seedream-v5.5', false], ['doubao-seedream-4-0-250828', true]]);
  });

  it('keeps comfly, imported and custom models in active plaza unless explicitly archived, and honors custom badge/desc', () => {
    const models = [
      makeMatrixItem({
        modelId: 'ideogram-v3',
        vendor: 'ideogram',
        modality: 'image',
        source: 'comfly',
        badge: 'Comfly 热门',
        description: '文字排版设计旗舰',
      }),
      makeMatrixItem({
        modelId: 'acme-custom-v1',
        vendor: 'other',
        modality: 'multimodal',
        source: 'custom',
        archived: false,
      }),
      makeMatrixItem({
        modelId: 'comfly-hidden-v1',
        vendor: 'openai',
        modality: 'image',
        source: 'comfly',
        archived: true,
      }),
    ];

    const active = buildPlazaCatalogEntries(models);
    expect(active.map((e) => e.item.modelId)).toEqual(['ideogram-v3', 'acme-custom-v1']);
    const profile = getPlazaModelProfile(models[0]);
    expect(profile.badgeText).toBe('Comfly 热门');
    expect(profile.description).toBe('文字排版设计旗舰');

    const withArchived = buildPlazaCatalogEntries(models, true);
    expect(withArchived.map((e) => e.item.modelId)).toEqual(['ideogram-v3', 'acme-custom-v1', 'comfly-hidden-v1']);
    expect(withArchived[2]?.isArchived).toBe(true);
  });

  it('uses distinct friendly model name as prefix in fallback description when explicit description is absent', () => {
    const withFriendlyName = makeMatrixItem({
      modelId: 'custom-vision-alpha',
      name: '幻影视觉 Alpha',
      modality: 'image',
    });
    const sameName = makeMatrixItem({
      modelId: 'custom-image-beta',
      name: 'custom-image-beta',
      modality: 'image',
    });

    expect(getPlazaModelProfile(withFriendlyName).description).toMatch(/^幻影视觉 Alpha — /);
    expect(getPlazaModelProfile(sameName).description).not.toMatch(/^custom-image-beta — /);
  });
});
