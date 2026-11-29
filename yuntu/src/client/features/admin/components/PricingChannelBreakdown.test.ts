import type { MarginHealth, ModelPricingMatrixItem } from '@shared/contracts/admin';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';

import { PricingChannelBreakdown } from './PricingChannelBreakdown';

const channel: MarginHealth = {
  channelId: 'channel', channelName: '测试渠道', costCnyMicros: 0, sellCnyMicros: 0,
  marginBp: 5000, marginPercent: 50, isLoss: false, isLowMargin: false,
  suggestedPoints: 0, suggestedMicros: 0, suggestedInPoints: 0, suggestedOutPoints: 0,
  effectiveCurrency: 'USD', effectiveOutCurrency: 'CNY', effectiveFxRate: 7.25,
  channelBillingCurrency: 'CNY', unitCostCurrency: 'CNY',
  unitCostOverrideMicros: 0, unitCostOutOverrideMicros: 10_000_000,
  costFactor: 1, priority: 100, weight: 100, verifiedStatus: 'passed', weightShare: 100,
  recentCalls: 0, rawUnitCost: 5, rawUnitCostOut: 10, costInCnyYuan: 36.25,
  costOutCnyYuan: 10, effectiveCostYuan: 29.6875, effectiveSellYuan: 50, isCustomOverride: true,
};

function render(ch: MarginHealth) {
  const item: ModelPricingMatrixItem = {
    modelId: 'vision', name: 'Vision', vendor: 'openai', modality: 'multimodal', billing: 'token',
    unit: 'million_tokens', officialCostCurrency: 'USD', officialCostYuan: 5, officialCostOutYuan: 20,
    pricePoints: 0, priceInPoints: 1000, priceOutPoints: 2000, priceCnyYuan: 0,
    avgCostCnyYuan: 29.6875, minCostCnyYuan: 29.6875, maxCostCnyYuan: 29.6875,
    avgMarginBp: 5000, avgMarginPercent: 50, worstMarginBp: 5000, worstMarginPercent: 50,
    suggestedPoints: 400, suggestedInPoints: 500, suggestedOutPoints: 150, avgWeightSource: 'configured_weight',
    boundChannelCount: 1, healthyChannelCount: 1, lossChannelCount: 0, status: 'healthy', enabled: true,
    channelMargins: [ch],
  };
  return renderToStaticMarkup(createElement(PricingChannelBreakdown, {
    item, averagingMode: 'weighted', minMarginPct: 30, pointsPerYuan: 10,
    onNotice: vi.fn(), onRefresh: vi.fn().mockResolvedValue(undefined),
  }));
}

function costInput(html: string, label: string) {
  return html.match(new RegExp(`<input[^>]*placeholder="${label}"[^>]*>`))?.[0];
}

describe('channel cost override editing', () => {
  it('keeps an official input fallback blank when editing an output-only override', () => {
    const html = render(channel);
    expect(costInput(html, '入成本')).toContain('value=""');
    expect(costInput(html, '出成本')).toContain('value="10"');
    expect(html).toContain('入 USD / 出 CNY');
  });

  it('keeps the legacy output fallback blank for an input-only override', () => {
    const html = render({ ...channel, unitCostOverrideMicros: 2_000_000, unitCostOutOverrideMicros: 0, rawUnitCost: 2, rawUnitCostOut: 2 });
    expect(costInput(html, '入成本')).toContain('value="2"');
    expect(costInput(html, '出成本')).toContain('value=""');
  });

  it('uses the channel currency for an override that inherits QUOTA', () => {
    const html = render({ ...channel, unitCostCurrency: '', channelBillingCurrency: 'QUOTA', unitCostOutOverrideMicros: 500_000 });
    expect(costInput(html, '入成本')).toContain('value=""');
    expect(costInput(html, '出成本')).toContain('value="500000"');
  });
});
