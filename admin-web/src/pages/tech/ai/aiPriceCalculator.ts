/**
 * 模型价格、渠道成本折算与业务消耗测算纯函数模块。
 * 所有单位换算与舍入规则与后端 `creator/src/backend/internal/relay/domain` 保持微单位精度一致。
 */

export const MICROS_PER_POINT = 1_000_000;
export const MICROS_PER_YUAN = 1_000_000;
export const DEFAULT_POINTS_PER_YUAN = 10;
export const DEFAULT_USD_TO_CNY_RATE = 7.25;
export const DEFAULT_QUOTA_PER_USD = 500_000;
export const DEFAULT_MIN_MARGIN_BP = 3000;

export type BillingCurrency = 'CNY' | 'USD' | 'QUOTA';
export type ModalityKind = 'multimodal' | 'image' | 'video' | 'voice';
export type BillingKind = 'token' | 'unit';
export type ImageResolutionSpec = 'low' | '1K' | '2K' | '4K';
export type WorkflowBillingMode = 'enterprise_actual' | 'retail_points';
export type WorkflowPresetKey =
  | 'jd_graphic'
  | 'short_video'
  | 'agent_chat'
  | 'ecommerce_4k';

export interface PricingSettingDTO {
  pointsPerYuan: number;
  usdToCnyRate: number;
  minMarginBp: number;
  strategy: string;
  costAveragingMode: string;
  lowBalanceCents: number;
}

export interface ChannelMarginDTO {
  channelId: string;
  channelName: string;
  upstreamModelId?: string;
  protocolOverride?: string;
  endpointOverride?: string;
  costCnyMicros?: number;
  sellCnyMicros?: number;
  marginBp?: number;
  marginPercent: number;
  isLoss: boolean;
  isLowMargin?: boolean;
  suggestedPoints: number;
  suggestedInPoints?: number;
  suggestedOutPoints?: number;
  effectiveCurrency?: string;
  effectiveOutCurrency?: string;
  unitCostCurrency?: string;
  channelBillingCurrency?: string;
  unitCostOverrideMicros?: number;
  unitCostOutOverrideMicros?: number;
  effectiveFxRate: number;
  costFactor: number;
  priority?: number;
  weight?: number;
  verifiedStatus?: string;
  weightShare?: number;
  recentCalls?: number;
  rawUnitCost?: number;
  rawUnitCostOut?: number;
  costInCnyYuan: number;
  costOutCnyYuan: number;
  effectiveCostYuan: number;
  effectiveSellYuan?: number;
  isCustomOverride?: boolean;
}

export interface PricingModelItemDTO {
  modelId: string;
  name: string;
  vendor: string;
  modality: string;
  billing: string;
  unit: string;
  officialCostCurrency?: string;
  officialCostYuan?: number;
  officialCostOutYuan?: number;
  pricePoints: number;
  priceInPoints: number;
  priceOutPoints: number;
  priceCnyYuan: number;
  avgCostCnyYuan: number;
  minCostCnyYuan?: number;
  maxCostCnyYuan?: number;
  avgMarginPercent: number;
  worstMarginPercent?: number;
  suggestedPoints?: number;
  suggestedInPoints?: number;
  suggestedOutPoints?: number;
  avgWeightSource?: string;
  boundChannelCount: number;
  healthyChannelCount?: number;
  lossChannelCount?: number;
  status: string;
  enabled: boolean;
  description?: string;
  badge?: string;
  archived?: boolean;
  source?: string;
  channelMargins?: ChannelMarginDTO[];
}

export const IMAGE_RESOLUTION_SPECS: ReadonlyArray<{
  value: ImageResolutionSpec;
  label: string;
  multiplier: number;
  hint: string;
}> = [
  { value: 'low', label: '轻量/低清 (0.5x)', multiplier: 0.5, hint: '0.5x' },
  { value: '1K', label: '1K 标清 (1.0x)', multiplier: 1.0, hint: '1.0x' },
  { value: '2K', label: '2K 高清 (1.5x)', multiplier: 1.5, hint: '1.5x' },
  { value: '4K', label: '4K 超清 (2.0x)', multiplier: 2.0, hint: '2.0x' },
];

export const MODALITY_META: Record<
  ModalityKind,
  { label: string; color: string; defaultUnit: string }
> = {
  multimodal: { label: '多模态对话', color: 'blue', defaultUnit: '1M tokens' },
  image: { label: '图像生成', color: 'purple', defaultUnit: '张' },
  video: { label: '视频生成', color: 'magenta', defaultUnit: '秒' },
  voice: { label: '语音音频', color: 'cyan', defaultUnit: '次' },
};

/** 规范化计费币种为 CNY / USD / QUOTA */
export function normalizeBillingCurrency(raw?: string): BillingCurrency {
  const upper = (raw || '').trim().toUpperCase();
  if (upper === 'USD' || upper === '$') return 'USD';
  if (upper === 'QUOTA' || upper === 'POINT' || upper === 'POINTS') {
    return 'QUOTA';
  }
  return 'CNY';
}

/** 规范化模型模态标签 */
export function normalizeModality(raw?: string): ModalityKind {
  const low = (raw || '').trim().toLowerCase();
  if (low === 'image' || low === 'video' || low === 'voice') return low;
  return 'multimodal';
}

/** 根据图像规格与生成张数计算折算规格单位 */
export function computeImageSpecUnits(
  resolution: ImageResolutionSpec,
  count: number,
): { multiplier: number; units: number } {
  const safeCount =
    Number.isFinite(count) && count >= 1 ? Math.round(count) : 1;
  const spec = IMAGE_RESOLUTION_SPECS.find((s) => s.value === resolution);
  const multiplier = spec?.multiplier ?? 1.0;
  return {
    multiplier,
    units: Number((safeCount * multiplier).toFixed(4)),
  };
}

const DEFAULT_SELFHOST_IMAGE_MODEL_IDS = new Set([
  'minimax-h3-image',
  'moss-image-sft',
  'qwen-image-2.1-turbo',
  'flux.2-klein-4b',
]);

/** 判断单个渠道是否属于自建免费 GPU 推理渠道 */
export function isSelfHostedChannel(
  channel?: Partial<ChannelMarginDTO> | null,
  modelId?: string,
): boolean {
  if (!channel) {
    const id = (modelId || '').trim().toLowerCase();
    return DEFAULT_SELFHOST_IMAGE_MODEL_IDS.has(id);
  }
  const proto = (channel.protocolOverride || '').trim().toLowerCase();
  if (
    proto === 'minimax_h3' ||
    proto === 'minimax-h3-selfhost' ||
    proto === 'nvidia_selfhost' ||
    proto === 'nvidia-selfhost'
  )
    return true;

  const endpoint = (channel.endpointOverride || '').trim().toLowerCase();
  if (endpoint.includes('seetacloud.com') || endpoint.includes('autodl')) {
    return true;
  }
  if (
    (endpoint.includes('127.0.0.1') ||
      endpoint.includes('localhost') ||
      endpoint.includes('::1')) &&
    (endpoint.includes('minimax') ||
      endpoint.includes(':6006') ||
      endpoint.includes(':16006') ||
      endpoint.includes(':6007') ||
      endpoint.includes(':16007'))
  ) {
    return true;
  }

  const name = (channel.channelName || '').trim().toLowerCase();
  if (
    name.includes('英伟达自建') ||
    name.includes('云卡') ||
    name.includes('自建推理') ||
    name.includes('本地推理') ||
    name.includes('minimax-h3 自建')
  ) {
    return true;
  }
  return false;
}

/** 判断模型在默认路由下是否为全自建免扣模型 */
export function isModelSelfHostedByDefault(
  model?: Partial<PricingModelItemDTO> | null,
): boolean {
  if (!model) return false;
  const margins = model.channelMargins || [];
  if (margins.length > 0) {
    return margins.every((ch) => isSelfHostedChannel(ch, model.modelId));
  }
  const id = (model.modelId || '').trim().toLowerCase();
  return DEFAULT_SELFHOST_IMAGE_MODEL_IDS.has(id);
}

/** 将原始货币或配额点按汇率与折扣系数折算为人民币元（微元四舍五入精度） */
export function convertRawCostToCnyYuan(params: {
  rawAmount: number;
  currency: BillingCurrency | string;
  usdToCnyRate?: number;
  quotaPerUsd?: number;
  costFactor?: number;
}): number {
  const { rawAmount, currency } = params;
  if (!Number.isFinite(rawAmount) || rawAmount <= 0) return 0;

  const rate =
    params.usdToCnyRate && params.usdToCnyRate > 0
      ? params.usdToCnyRate
      : DEFAULT_USD_TO_CNY_RATE;
  const quotaPerUsd =
    params.quotaPerUsd && params.quotaPerUsd > 0
      ? params.quotaPerUsd
      : DEFAULT_QUOTA_PER_USD;
  const factor =
    params.costFactor !== undefined && params.costFactor >= 0
      ? params.costFactor
      : 1.0;

  if (factor === 0) return 0;

  const normCur = normalizeBillingCurrency(currency);
  let baseYuan = rawAmount;
  if (normCur === 'USD') {
    baseYuan = rawAmount * rate;
  } else if (normCur === 'QUOTA') {
    baseYuan = (rawAmount / quotaPerUsd) * rate;
  }

  const micros = Math.round(baseYuan * factor * MICROS_PER_YUAN);
  return micros <= 0 ? 0 : micros / MICROS_PER_YUAN;
}

/** 将建议售价与保本积分从人民币成本与目标毛利率反推出来（与后端 SuggestPriceMicrosByBilling 同源） */
export function suggestPricePointsByMargin(params: {
  costCnyYuan: number;
  pointsPerYuan: number;
  targetMarginPercent: number;
  billing: BillingKind;
}): {
  breakEvenPoints: number;
  suggestedPoints: number;
  suggestedSellYuan: number;
  actualMarginPercent: number;
} {
  const pointsPerYuan =
    params.pointsPerYuan > 0 ? params.pointsPerYuan : DEFAULT_POINTS_PER_YUAN;
  const costCnyMicros = Math.max(
    0,
    Math.round((params.costCnyYuan || 0) * MICROS_PER_YUAN),
  );
  if (costCnyMicros <= 0) {
    return {
      breakEvenPoints: 0,
      suggestedPoints: 0,
      suggestedSellYuan: 0,
      actualMarginPercent: 0,
    };
  }

  let marginBp = Math.round((params.targetMarginPercent || 0) * 100);
  if (marginBp < 0) marginBp = 0;
  if (marginBp >= 9900) marginBp = 9900;

  const step = params.billing === 'token' ? 10_000 : MICROS_PER_POINT;

  // 保本底线（0% 毛利）
  const rawBreakEvenMicros = costCnyMicros * pointsPerYuan;
  const breakEvenUnits = Math.max(
    1,
    Math.ceil(rawBreakEvenMicros / step - 1e-9),
  );
  const breakEvenPoints = (breakEvenUnits * step) / MICROS_PER_POINT;

  // 目标毛利建议价：sellCny = costCny / (1 - minMargin)
  const rawSuggestedMicros =
    (costCnyMicros * 10_000 * pointsPerYuan) / (10_000 - marginBp);
  const suggestedUnits = Math.max(
    1,
    Math.ceil(rawSuggestedMicros / step - 1e-9),
  );
  const suggestedMicros = suggestedUnits * step;
  const suggestedPoints = suggestedMicros / MICROS_PER_POINT;
  const suggestedSellYuan = suggestedPoints / pointsPerYuan;
  const actualMarginPercent =
    suggestedSellYuan > 0
      ? Number(
          (
            ((suggestedSellYuan - params.costCnyYuan) / suggestedSellYuan) *
            100
          ).toFixed(1),
        )
      : 0;

  return {
    breakEvenPoints,
    suggestedPoints,
    suggestedSellYuan,
    actualMarginPercent,
  };
}

export interface SandboxPricingInput {
  modality: ModalityKind;
  billing: BillingKind;
  rawCurrency: BillingCurrency;
  rawCostIn: number;
  rawCostOut: number;
  costFactor: number;
  usdToCnyRate: number;
  quotaPerUsd?: number;
  pointsPerYuan: number;
  targetMarginPercent: number;
  proposedPoints: number;
  proposedInPoints: number;
  proposedOutPoints: number;
  boundChannels?: ChannelMarginDTO[];
}

export interface SandboxImageSpecRow {
  spec: ImageResolutionSpec;
  label: string;
  multiplier: number;
  costCnyYuan: number;
  enterprisePoints: number;
  retailPoints: number;
}

export interface SandboxChannelSimRow {
  channelId: string;
  channelName: string;
  isSelfHosted: boolean;
  costFactor: number;
  effectiveFxRate: number;
  costInCnyYuan: number;
  costOutCnyYuan: number;
  effectiveCostYuan: number;
  simulatedMarginPercent: number;
  status: 'healthy' | 'low_margin' | 'loss' | 'self_hosted_free';
  suggestedPoints: number;
  suggestedInPoints: number;
  suggestedOutPoints: number;
}

export interface SandboxPricingResult {
  isSelfHostedFree: boolean;
  costInCnyYuan: number;
  costOutCnyYuan: number;
  effectiveCostYuan: number;
  breakEvenPoints: number;
  breakEvenInPoints: number;
  breakEvenOutPoints: number;
  suggestedPoints: number;
  suggestedInPoints: number;
  suggestedOutPoints: number;
  proposedSellYuan: number;
  proposedInSellYuan: number;
  proposedOutSellYuan: number;
  marginPercent: number;
  inMarginPercent?: number;
  outMarginPercent?: number;
  status: 'healthy' | 'low_margin' | 'loss' | 'free_self_hosted';
  imageSpecs: SandboxImageSpecRow[];
  channelSimulations: SandboxChannelSimRow[];
}

/** 模拟单个模型的采购成本折算、建议定价与各渠道毛利表现 */
export function simulateSandboxPricing(
  input: SandboxPricingInput,
): SandboxPricingResult {
  const pointsPerYuan =
    input.pointsPerYuan > 0 ? input.pointsPerYuan : DEFAULT_POINTS_PER_YUAN;
  const factor = input.costFactor >= 0 ? input.costFactor : 1.0;
  const isSelfHostedFree = factor === 0;

  const costInCnyYuan = convertRawCostToCnyYuan({
    rawAmount: input.rawCostIn,
    currency: input.rawCurrency,
    usdToCnyRate: input.usdToCnyRate,
    quotaPerUsd: input.quotaPerUsd,
    costFactor: factor,
  });

  const costOutCnyYuan =
    input.billing === 'token'
      ? convertRawCostToCnyYuan({
          rawAmount: input.rawCostOut > 0 ? input.rawCostOut : input.rawCostIn,
          currency: input.rawCurrency,
          usdToCnyRate: input.usdToCnyRate,
          quotaPerUsd: input.quotaPerUsd,
          costFactor: factor,
        })
      : costInCnyYuan;

  // 对话按 3:1 综合（0.75 * in + 0.25 * out）评估，与后端 EvaluateChannelMarginWithOut 一致
  const effectiveCostYuan =
    input.billing === 'token'
      ? Math.round(
          (0.75 * costInCnyYuan + 0.25 * costOutCnyYuan) * MICROS_PER_YUAN,
        ) / MICROS_PER_YUAN
      : costInCnyYuan;

  const inSuggest = suggestPricePointsByMargin({
    costCnyYuan: costInCnyYuan,
    pointsPerYuan,
    targetMarginPercent: input.targetMarginPercent,
    billing: input.billing,
  });
  const outSuggest = suggestPricePointsByMargin({
    costCnyYuan: costOutCnyYuan,
    pointsPerYuan,
    targetMarginPercent: input.targetMarginPercent,
    billing: input.billing,
  });
  const blendedSuggest = suggestPricePointsByMargin({
    costCnyYuan: effectiveCostYuan,
    pointsPerYuan,
    targetMarginPercent: input.targetMarginPercent,
    billing: input.billing,
  });

  const calcMarginPct = (sellYuan: number, costYuan: number): number => {
    if (sellYuan <= 0) return costYuan > 0 ? -100 : 0;
    return Number((((sellYuan - costYuan) / sellYuan) * 100).toFixed(1));
  };

  let proposedSellYuan = 0;
  let proposedInSellYuan = 0;
  let proposedOutSellYuan = 0;
  let inMarginPercent: number | undefined;
  let outMarginPercent: number | undefined;
  let marginPercent = 0;

  if (input.billing === 'token') {
    proposedInSellYuan = Math.max(0, input.proposedInPoints) / pointsPerYuan;
    proposedOutSellYuan = Math.max(0, input.proposedOutPoints) / pointsPerYuan;
    proposedSellYuan = 0.75 * proposedInSellYuan + 0.25 * proposedOutSellYuan;
    inMarginPercent = calcMarginPct(proposedInSellYuan, costInCnyYuan);
    outMarginPercent = calcMarginPct(proposedOutSellYuan, costOutCnyYuan);
    marginPercent = calcMarginPct(proposedSellYuan, effectiveCostYuan);
  } else {
    proposedSellYuan = Math.max(0, input.proposedPoints) / pointsPerYuan;
    marginPercent = calcMarginPct(proposedSellYuan, effectiveCostYuan);
  }

  let status: SandboxPricingResult['status'] = 'healthy';
  if (isSelfHostedFree) {
    status = 'free_self_hosted';
  } else if (
    effectiveCostYuan > 0 &&
    (proposedSellYuan <= 0 ||
      effectiveCostYuan >= proposedSellYuan ||
      (input.billing === 'token' &&
        ((costInCnyYuan > 0 && costInCnyYuan >= proposedInSellYuan) ||
          (costOutCnyYuan > 0 && costOutCnyYuan >= proposedOutSellYuan))))
  ) {
    status = 'loss';
  } else if (
    marginPercent < input.targetMarginPercent ||
    (input.billing === 'token' &&
      ((inMarginPercent !== undefined &&
        inMarginPercent < input.targetMarginPercent) ||
        (outMarginPercent !== undefined &&
          outMarginPercent < input.targetMarginPercent)))
  ) {
    status = 'low_margin';
  }

  const imageSpecs: SandboxImageSpecRow[] =
    input.modality === 'image' && input.billing === 'unit'
      ? IMAGE_RESOLUTION_SPECS.map((sp) => {
          const specCost = Number(
            (effectiveCostYuan * sp.multiplier).toFixed(4),
          );
          const enterprisePoints = isSelfHostedFree
            ? 0
            : Number((specCost * pointsPerYuan).toFixed(3));
          const retailPoints = Number(
            (Math.max(0, input.proposedPoints) * sp.multiplier).toFixed(2),
          );
          return {
            spec: sp.value,
            label: sp.label,
            multiplier: sp.multiplier,
            costCnyYuan: specCost,
            enterprisePoints,
            retailPoints,
          };
        })
      : [];

  const channelSimulations: SandboxChannelSimRow[] = (
    input.boundChannels || []
  ).map((ch) => {
    const selfFree = isSelfHostedChannel(ch);
    if (selfFree) {
      return {
        channelId: ch.channelId,
        channelName: ch.channelName,
        isSelfHosted: true,
        costFactor: ch.costFactor || 0,
        effectiveFxRate: ch.effectiveFxRate || input.usdToCnyRate,
        costInCnyYuan: 0,
        costOutCnyYuan: 0,
        effectiveCostYuan: 0,
        simulatedMarginPercent: 0,
        status: 'self_hosted_free',
        suggestedPoints: 0,
        suggestedInPoints: 0,
        suggestedOutPoints: 0,
      };
    }
    const cCost = ch.effectiveCostYuan || 0;
    const cMargin = calcMarginPct(proposedSellYuan, cCost);
    const cInMargin =
      input.billing === 'token'
        ? calcMarginPct(proposedInSellYuan, ch.costInCnyYuan || 0)
        : cMargin;
    const cOutMargin =
      input.billing === 'token'
        ? calcMarginPct(proposedOutSellYuan, ch.costOutCnyYuan || 0)
        : cMargin;

    let chStatus: SandboxChannelSimRow['status'] = 'healthy';
    if (
      cCost >= proposedSellYuan ||
      (input.billing === 'token' &&
        ((ch.costInCnyYuan > 0 && ch.costInCnyYuan >= proposedInSellYuan) ||
          (ch.costOutCnyYuan > 0 && ch.costOutCnyYuan >= proposedOutSellYuan)))
    ) {
      chStatus = 'loss';
    } else if (
      cMargin < input.targetMarginPercent ||
      cInMargin < input.targetMarginPercent ||
      cOutMargin < input.targetMarginPercent
    ) {
      chStatus = 'low_margin';
    }

    return {
      channelId: ch.channelId,
      channelName: ch.channelName,
      isSelfHosted: false,
      costFactor: ch.costFactor || 1,
      effectiveFxRate: ch.effectiveFxRate || input.usdToCnyRate,
      costInCnyYuan: ch.costInCnyYuan || 0,
      costOutCnyYuan: ch.costOutCnyYuan || 0,
      effectiveCostYuan: cCost,
      simulatedMarginPercent: cMargin,
      status: chStatus,
      suggestedPoints: ch.suggestedPoints || 0,
      suggestedInPoints: ch.suggestedInPoints || 0,
      suggestedOutPoints: ch.suggestedOutPoints || 0,
    };
  });

  return {
    isSelfHostedFree,
    costInCnyYuan,
    costOutCnyYuan,
    effectiveCostYuan,
    breakEvenPoints:
      input.billing === 'token'
        ? Number(
            (
              0.75 * inSuggest.breakEvenPoints +
              0.25 * outSuggest.breakEvenPoints
            ).toFixed(2),
          )
        : inSuggest.breakEvenPoints,
    breakEvenInPoints: inSuggest.breakEvenPoints,
    breakEvenOutPoints: outSuggest.breakEvenPoints,
    suggestedPoints: blendedSuggest.suggestedPoints,
    suggestedInPoints: inSuggest.suggestedPoints,
    suggestedOutPoints: outSuggest.suggestedPoints,
    proposedSellYuan,
    proposedInSellYuan,
    proposedOutSellYuan,
    marginPercent,
    inMarginPercent,
    outMarginPercent,
    status,
    imageSpecs,
    channelSimulations,
  };
}

export interface WorkflowStepInput {
  id: string;
  title: string;
  modality: ModalityKind;
  modelId: string;
  channelId: string; // 'auto' 或指定 channelId
  callsPerBatch: number;
  promptTokens: number;
  completionTokens: number;
  imageResolution: ImageResolutionSpec;
  imageCount: number;
  unitCount: number; // 视频秒数或语音次数
}

export interface StepCostBreakdown {
  stepId: string;
  modelId: string;
  modelName: string;
  channelLabel: string;
  isSelfHostedFree: boolean;
  costSource: 'self_hosted_free' | 'upstream_receipt' | 'calculated_by_usage';
  perCallPoints: number;
  perCallCatalogPoints: number;
  perCallCostYuan: number;
  batchPoints: number;
  batchCatalogPoints: number;
  batchCostYuan: number;
  batchSavedPoints: number;
  batchRevenueYuan: number;
  batchProfitYuan: number;
}

function pickAutoChannel(
  model: PricingModelItemDTO,
  strategy: string,
): ChannelMarginDTO | undefined {
  const margins = model.channelMargins || [];
  if (margins.length === 0) return undefined;
  const selfHosted = margins.find((c) => isSelfHostedChannel(c, model.modelId));
  if (strategy === 'cost_first') {
    if (selfHosted) return selfHosted;
    return [...margins].sort(
      (a, b) => (a.effectiveCostYuan || 0) - (b.effectiveCostYuan || 0),
    )[0];
  }
  return [...margins].sort((a, b) => (b.priority ?? 0) - (a.priority ?? 0))[0];
}

function resolveModelUnitCostsYuan(
  model: PricingModelItemDTO,
  channelId: string,
  setting: PricingSettingDTO,
): {
  channelLabel: string;
  isSelfHostedFree: boolean;
  costInYuan: number;
  costOutYuan: number;
  costUnitYuan: number;
} {
  const margins = model.channelMargins || [];
  const chosenChannel =
    channelId !== 'auto'
      ? margins.find((c) => c.channelId === channelId)
      : pickAutoChannel(model, setting.strategy || 'cost_first');

  if (chosenChannel && isSelfHostedChannel(chosenChannel, model.modelId)) {
    return {
      channelLabel: chosenChannel.channelName || '自建推理渠道',
      isSelfHostedFree: true,
      costInYuan: 0,
      costOutYuan: 0,
      costUnitYuan: 0,
    };
  }

  if (!chosenChannel && isModelSelfHostedByDefault(model)) {
    return {
      channelLabel: '自建推理默认',
      isSelfHostedFree: true,
      costInYuan: 0,
      costOutYuan: 0,
      costUnitYuan: 0,
    };
  }

  if (chosenChannel) {
    return {
      channelLabel: chosenChannel.channelName,
      isSelfHostedFree: false,
      costInYuan: chosenChannel.costInCnyYuan || model.avgCostCnyYuan || 0,
      costOutYuan:
        chosenChannel.costOutCnyYuan ||
        chosenChannel.costInCnyYuan ||
        model.avgCostCnyYuan ||
        0,
      costUnitYuan:
        chosenChannel.effectiveCostYuan ||
        chosenChannel.costInCnyYuan ||
        model.avgCostCnyYuan ||
        0,
    };
  }

  // 无绑定渠道时回退官方参考基准成本折算
  const officialCurrency = normalizeBillingCurrency(
    model.officialCostCurrency || 'CNY',
  );
  const officialInYuan = convertRawCostToCnyYuan({
    rawAmount: model.officialCostYuan || 0,
    currency: officialCurrency,
    usdToCnyRate: setting.usdToCnyRate,
  });
  const officialOutYuan = convertRawCostToCnyYuan({
    rawAmount:
      model.officialCostOutYuan && model.officialCostOutYuan > 0
        ? model.officialCostOutYuan
        : model.officialCostYuan || 0,
    currency: officialCurrency,
    usdToCnyRate: setting.usdToCnyRate,
  });
  const fallbackCost =
    officialInYuan > 0 ? officialInYuan : model.avgCostCnyYuan || 0;

  return {
    channelLabel: model.boundChannelCount > 0 ? '渠道均值' : '官方底价基准',
    isSelfHostedFree: false,
    costInYuan: fallbackCost,
    costOutYuan: officialOutYuan > 0 ? officialOutYuan : fallbackCost,
    costUnitYuan: fallbackCost,
  };
}

/** 测算单个业务环节在指定用量和计费口径下的积分扣费与人民币成本 */
export function estimateStepUsageCost(
  step: WorkflowStepInput,
  model: PricingModelItemDTO | undefined,
  setting: PricingSettingDTO,
  billingMode: WorkflowBillingMode,
): StepCostBreakdown {
  const pointsPerYuan =
    setting.pointsPerYuan > 0 ? setting.pointsPerYuan : DEFAULT_POINTS_PER_YUAN;
  const calls = Math.max(0, Number(step.callsPerBatch) || 0);

  if (!model || calls === 0) {
    return {
      stepId: step.id,
      modelId: step.modelId,
      modelName: model?.name || step.modelId || '未选择模型',
      channelLabel: '—',
      isSelfHostedFree: false,
      costSource: 'calculated_by_usage',
      perCallPoints: 0,
      perCallCatalogPoints: 0,
      perCallCostYuan: 0,
      batchPoints: 0,
      batchCatalogPoints: 0,
      batchCostYuan: 0,
      batchSavedPoints: 0,
      batchRevenueYuan: 0,
      batchProfitYuan: 0,
    };
  }

  const costMeta = resolveModelUnitCostsYuan(model, step.channelId, setting);
  const billing = model.billing === 'token' ? 'token' : 'unit';

  let perCallCatalogPoints = 0;
  let perCallCostYuan = 0;

  if (billing === 'token') {
    const inM = Math.max(0, Number(step.promptTokens) || 0) / 1_000_000;
    const outM = Math.max(0, Number(step.completionTokens) || 0) / 1_000_000;
    perCallCatalogPoints =
      inM * (model.priceInPoints || 0) + outM * (model.priceOutPoints || 0);
    perCallCostYuan = costMeta.isSelfHostedFree
      ? 0
      : inM * costMeta.costInYuan + outM * costMeta.costOutYuan;
  } else {
    const units =
      normalizeModality(model.modality) === 'image'
        ? computeImageSpecUnits(step.imageResolution, step.imageCount).units
        : Math.max(1, Number(step.unitCount) || 1);
    perCallCatalogPoints = units * (model.pricePoints || 0);
    perCallCostYuan = costMeta.isSelfHostedFree
      ? 0
      : units * costMeta.costUnitYuan;
  }

  let perCallPoints = perCallCatalogPoints;
  let costSource: StepCostBreakdown['costSource'] = 'calculated_by_usage';

  if (costMeta.isSelfHostedFree) {
    perCallPoints = 0;
    costSource = 'self_hosted_free';
  } else if (billingMode === 'enterprise_actual' && perCallCostYuan > 0) {
    perCallPoints = perCallCostYuan * pointsPerYuan;
    costSource = 'upstream_receipt';
  }

  const batchPoints = perCallPoints * calls;
  const batchCatalogPoints = perCallCatalogPoints * calls;
  const batchCostYuan = perCallCostYuan * calls;
  const batchSavedPoints = costMeta.isSelfHostedFree ? batchCatalogPoints : 0;
  const batchRevenueYuan = batchPoints / pointsPerYuan;
  const batchProfitYuan = batchRevenueYuan - batchCostYuan;

  return {
    stepId: step.id,
    modelId: model.modelId,
    modelName: model.name || model.modelId,
    channelLabel: costMeta.channelLabel,
    isSelfHostedFree: costMeta.isSelfHostedFree,
    costSource,
    perCallPoints,
    perCallCatalogPoints,
    perCallCostYuan,
    batchPoints,
    batchCatalogPoints,
    batchCostYuan,
    batchSavedPoints,
    batchRevenueYuan,
    batchProfitYuan,
  };
}

export interface WorkflowCostSummary {
  singleBatchPoints: number;
  singleBatchCostYuan: number;
  singleBatchSavedPoints: number;
  singleBatchProfitYuan: number;
  totalBatchPoints: number;
  totalBatchCostYuan: number;
  totalBatchSavedPoints: number;
  totalBatchProfitYuan: number;
  monthlyPoints: number;
  monthlyCostYuan: number;
  monthlyProfitYuan: number;
  breakdowns: StepCostBreakdown[];
}

/** 汇总整个业务流在单批、整批与月度维度下的算力积分与采购成本 */
export function summarizeWorkflowCost(
  steps: WorkflowStepInput[],
  modelsById: Map<string, PricingModelItemDTO>,
  setting: PricingSettingDTO,
  billingMode: WorkflowBillingMode,
  batchCount: number,
  activeDaysPerMonth: number,
): WorkflowCostSummary {
  const safeBatch = Math.max(1, Math.round(Number(batchCount) || 1));
  const safeDays = Math.max(1, Math.round(Number(activeDaysPerMonth) || 30));

  const breakdowns = steps.map((s) =>
    estimateStepUsageCost(s, modelsById.get(s.modelId), setting, billingMode),
  );

  const singleBatchPoints = breakdowns.reduce(
    (acc, b) => acc + b.batchPoints,
    0,
  );
  const singleBatchCostYuan = breakdowns.reduce(
    (acc, b) => acc + b.batchCostYuan,
    0,
  );
  const singleBatchSavedPoints = breakdowns.reduce(
    (acc, b) => acc + b.batchSavedPoints,
    0,
  );
  const singleBatchProfitYuan = breakdowns.reduce(
    (acc, b) => acc + b.batchProfitYuan,
    0,
  );

  return {
    singleBatchPoints,
    singleBatchCostYuan,
    singleBatchSavedPoints,
    singleBatchProfitYuan,
    totalBatchPoints: singleBatchPoints * safeBatch,
    totalBatchCostYuan: singleBatchCostYuan * safeBatch,
    totalBatchSavedPoints: singleBatchSavedPoints * safeBatch,
    totalBatchProfitYuan: singleBatchProfitYuan * safeBatch,
    monthlyPoints: singleBatchPoints * safeBatch * safeDays,
    monthlyCostYuan: singleBatchCostYuan * safeBatch * safeDays,
    monthlyProfitYuan: singleBatchProfitYuan * safeBatch * safeDays,
    breakdowns,
  };
}

export interface ModelComparisonRow {
  modelId: string;
  name: string;
  vendor: string;
  billing: string;
  isSelfHostedFree: boolean;
  costSource: StepCostBreakdown['costSource'];
  perCallPoints: number;
  batchPoints: number;
  batchCostYuan: number;
  totalBatchPoints: number;
  totalBatchCostYuan: number;
  costDeltaYuan: number;
  pointsDelta: number;
  isCurrent: boolean;
  boundChannelCount: number;
  avgMarginPercent: number;
}

/** 针对某一步骤的相同用量参数，对同模态可用模型做横向比价排行 */
export function compareModelsForStep(
  step: WorkflowStepInput,
  allModels: PricingModelItemDTO[],
  setting: PricingSettingDTO,
  billingMode: WorkflowBillingMode,
  batchCount: number,
): ModelComparisonRow[] {
  const safeBatch = Math.max(1, Math.round(Number(batchCount) || 1));
  const candidates = allModels.filter(
    (m) => !m.archived && normalizeModality(m.modality) === step.modality,
  );

  const rawRows = candidates.map((m) => {
    const evalStep: WorkflowStepInput = {
      ...step,
      modelId: m.modelId,
      channelId: 'auto',
    };
    const res = estimateStepUsageCost(evalStep, m, setting, billingMode);
    return {
      modelId: m.modelId,
      name: m.name || m.modelId,
      vendor: m.vendor || 'other',
      billing: m.billing,
      isSelfHostedFree: res.isSelfHostedFree,
      costSource: res.costSource,
      perCallPoints: res.perCallPoints,
      batchPoints: res.batchPoints,
      batchCostYuan: res.batchCostYuan,
      totalBatchPoints: res.batchPoints * safeBatch,
      totalBatchCostYuan: res.batchCostYuan * safeBatch,
      isCurrent: m.modelId === step.modelId,
      boundChannelCount: m.boundChannelCount || 0,
      avgMarginPercent: m.avgMarginPercent || 0,
    };
  });

  const current = rawRows.find((r) => r.isCurrent);
  const baselineCost = current?.totalBatchCostYuan ?? 0;
  const baselinePoints = current?.totalBatchPoints ?? 0;

  return rawRows
    .map((r) => ({
      ...r,
      costDeltaYuan: current ? r.totalBatchCostYuan - baselineCost : 0,
      pointsDelta: current ? r.totalBatchPoints - baselinePoints : 0,
    }))
    .sort((a, b) => {
      if (Math.abs(a.totalBatchCostYuan - b.totalBatchCostYuan) > 1e-6) {
        return a.totalBatchCostYuan - b.totalBatchCostYuan;
      }
      return a.totalBatchPoints - b.totalBatchPoints;
    });
}

function pickPresetModelId(
  models: PricingModelItemDTO[],
  modality: ModalityKind,
  preferredIds: string[],
): string {
  const pool = models.filter(
    (m) => !m.archived && normalizeModality(m.modality) === modality,
  );
  for (const id of preferredIds) {
    const hit = pool.find((m) => m.modelId.toLowerCase() === id.toLowerCase());
    if (hit) return hit.modelId;
  }
  const enabledFirst = pool.find((m) => m.enabled);
  return enabledFirst?.modelId || pool[0]?.modelId || preferredIds[0] || '';
}

/** 生成与真实业务流水相匹配的预设工作流测算方案 */
export function buildWorkflowPreset(
  presetKey: WorkflowPresetKey,
  models: PricingModelItemDTO[],
): {
  batchCount: number;
  activeDaysPerMonth: number;
  steps: WorkflowStepInput[];
} {
  if (presetKey === 'jd_graphic') {
    return {
      batchCount: 50,
      activeDaysPerMonth: 22,
      steps: [
        {
          id: 'jd-screen',
          title: '实拍素材自动筛图与质感质检',
          modality: 'multimodal',
          modelId: pickPresetModelId(models, 'multimodal', [
            'glm-5.3-flash',
            'gemini-4-neon',
          ]),
          channelId: 'auto',
          callsPerBatch: 6,
          promptTokens: 1800,
          completionTokens: 350,
          imageResolution: '1K',
          imageCount: 1,
          unitCount: 1,
        },
        {
          id: 'jd-multiview',
          title: '16:9 商品多视图锚定sheet生成',
          modality: 'image',
          modelId: pickPresetModelId(models, 'image', ['gpt-image-2']),
          channelId: 'auto',
          callsPerBatch: 1,
          promptTokens: 0,
          completionTokens: 0,
          imageResolution: '4K',
          imageCount: 1,
          unitCount: 1,
        },
        {
          id: 'jd-scene',
          title: '3:4 种草氛围配图生成（自建优先）',
          modality: 'image',
          modelId: pickPresetModelId(models, 'image', [
            'minimax-h3-image',
            'gpt-image-2',
          ]),
          channelId: 'auto',
          callsPerBatch: 1,
          promptTokens: 0,
          completionTokens: 0,
          imageResolution: '2K',
          imageCount: 4,
          unitCount: 1,
        },
        {
          id: 'jd-copy',
          title: '种草标题/正文创作与合规审校',
          modality: 'multimodal',
          modelId: pickPresetModelId(models, 'multimodal', [
            'gemini-4-argon',
            'glm-5.3-flash',
          ]),
          channelId: 'auto',
          callsPerBatch: 1,
          promptTokens: 2500,
          completionTokens: 900,
          imageResolution: '1K',
          imageCount: 1,
          unitCount: 1,
        },
      ],
    };
  }

  if (presetKey === 'short_video') {
    return {
      batchCount: 20,
      activeDaysPerMonth: 22,
      steps: [
        {
          id: 'sv-script',
          title: '短视频口播与分镜脚本策划',
          modality: 'multimodal',
          modelId: pickPresetModelId(models, 'multimodal', [
            'gemini-4-argon',
            'glm-5.3-flash',
          ]),
          channelId: 'auto',
          callsPerBatch: 1,
          promptTokens: 2000,
          completionTokens: 1200,
          imageResolution: '1K',
          imageCount: 1,
          unitCount: 1,
        },
        {
          id: 'sv-keyframes',
          title: '首尾关键帧参考图生成',
          modality: 'image',
          modelId: pickPresetModelId(models, 'image', [
            'gpt-image-2',
            'minimax-h3-image',
          ]),
          channelId: 'auto',
          callsPerBatch: 1,
          promptTokens: 0,
          completionTokens: 0,
          imageResolution: '2K',
          imageCount: 2,
          unitCount: 1,
        },
        {
          id: 'sv-render',
          title: '1080P 音画同步视频合成',
          modality: 'video',
          modelId: pickPresetModelId(models, 'video', [
            'magi-2',
            'seedance-2.0',
          ]),
          channelId: 'auto',
          callsPerBatch: 1,
          promptTokens: 0,
          completionTokens: 0,
          imageResolution: '1K',
          imageCount: 1,
          unitCount: 15,
        },
      ],
    };
  }

  if (presetKey === 'ecommerce_4k') {
    return {
      batchCount: 100,
      activeDaysPerMonth: 22,
      steps: [
        {
          id: 'ec-4k',
          title: '4K 商业主图/细节精修生成',
          modality: 'image',
          modelId: pickPresetModelId(models, 'image', [
            'gpt-image-2',
            'gpt-image-2.6-sunburst',
          ]),
          channelId: 'auto',
          callsPerBatch: 1,
          promptTokens: 0,
          completionTokens: 0,
          imageResolution: '4K',
          imageCount: 1,
          unitCount: 1,
        },
      ],
    };
  }

  return {
    batchCount: 1000,
    activeDaysPerMonth: 30,
    steps: [
      {
        id: 'chat-main',
        title: '日常多模态问答 / Agent 工具调用（单轮）',
        modality: 'multimodal',
        modelId: pickPresetModelId(models, 'multimodal', [
          'glm-5.3-flash',
          'gemini-4-argon',
        ]),
        channelId: 'auto',
        callsPerBatch: 1,
        promptTokens: 3000,
        completionTokens: 1000,
        imageResolution: '1K',
        imageCount: 1,
        unitCount: 1,
      },
    ],
  };
}
