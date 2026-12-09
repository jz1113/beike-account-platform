import { describe, expect, it } from 'vitest';
import {
  buildWorkflowPreset,
  compareModelsForStep,
  computeImageSpecUnits,
  convertRawCostToCnyYuan,
  estimateStepUsageCost,
  isModelSelfHostedByDefault,
  isSelfHostedChannel,
  type PricingModelItemDTO,
  type PricingSettingDTO,
  simulateSandboxPricing,
  suggestPricePointsByMargin,
  summarizeWorkflowCost,
} from './aiPriceCalculator';

const BASE_SETTING: PricingSettingDTO = {
  pointsPerYuan: 10,
  usdToCnyRate: 7.25,
  minMarginBp: 3000,
  strategy: 'cost_first',
  costAveragingMode: 'weighted',
  lowBalanceCents: 5000,
};

const SAMPLE_MODELS: PricingModelItemDTO[] = [
  {
    modelId: 'glm-5.3-flash',
    name: 'GLM-5.3 Flash',
    vendor: 'zhipu',
    modality: 'multimodal',
    billing: 'token',
    unit: '1M tokens',
    officialCostCurrency: 'CNY',
    officialCostYuan: 0.7,
    officialCostOutYuan: 2.8,
    pricePoints: 0,
    priceInPoints: 12,
    priceOutPoints: 45,
    priceCnyYuan: 2.025,
    avgCostCnyYuan: 1.225,
    avgMarginPercent: 39.5,
    boundChannelCount: 1,
    status: 'healthy',
    enabled: true,
    channelMargins: [
      {
        channelId: 'ch_comfly',
        channelName: '[平台共享] Comfly',
        marginPercent: 39.5,
        isLoss: false,
        suggestedPoints: 18,
        effectiveFxRate: 7.25,
        costFactor: 1,
        costInCnyYuan: 0.7,
        costOutCnyYuan: 2.8,
        effectiveCostYuan: 1.225,
      },
    ],
  },
  {
    modelId: 'gemini-4-argon',
    name: 'Gemini 4 Argon',
    vendor: 'google',
    modality: 'multimodal',
    billing: 'token',
    unit: '1M tokens',
    officialCostCurrency: 'CNY',
    officialCostYuan: 2.0,
    officialCostOutYuan: 12.0,
    pricePoints: 0,
    priceInPoints: 30,
    priceOutPoints: 180,
    priceCnyYuan: 6.75,
    avgCostCnyYuan: 4.5,
    avgMarginPercent: 33.3,
    boundChannelCount: 1,
    status: 'healthy',
    enabled: true,
    channelMargins: [
      {
        channelId: 'ch_comfly',
        channelName: '[平台共享] Comfly',
        marginPercent: 33.3,
        isLoss: false,
        suggestedPoints: 65,
        effectiveFxRate: 7.25,
        costFactor: 1,
        costInCnyYuan: 2.0,
        costOutCnyYuan: 12.0,
        effectiveCostYuan: 4.5,
      },
    ],
  },
  {
    modelId: 'gpt-image-2',
    name: 'GPT Image 2',
    vendor: 'openai',
    modality: 'image',
    billing: 'unit',
    unit: 'image',
    officialCostCurrency: 'CNY',
    officialCostYuan: 0.06,
    officialCostOutYuan: 0,
    pricePoints: 1,
    priceInPoints: 0,
    priceOutPoints: 0,
    priceCnyYuan: 0.1,
    avgCostCnyYuan: 0.06,
    avgMarginPercent: 40,
    boundChannelCount: 1,
    status: 'healthy',
    enabled: true,
    channelMargins: [
      {
        channelId: 'ch_comfly',
        channelName: '[平台共享] Comfly',
        marginPercent: 40,
        isLoss: false,
        suggestedPoints: 1,
        effectiveFxRate: 7.25,
        costFactor: 1,
        costInCnyYuan: 0.06,
        costOutCnyYuan: 0.06,
        effectiveCostYuan: 0.06,
      },
    ],
  },
  {
    modelId: 'minimax-h3-image',
    name: 'MiniMax H3 自建图像',
    vendor: 'minimax',
    modality: 'image',
    billing: 'unit',
    unit: 'image',
    officialCostCurrency: 'CNY',
    officialCostYuan: 0,
    officialCostOutYuan: 0,
    pricePoints: 1,
    priceInPoints: 0,
    priceOutPoints: 0,
    priceCnyYuan: 0.1,
    avgCostCnyYuan: 0,
    avgMarginPercent: 100,
    boundChannelCount: 1,
    status: 'healthy',
    enabled: true,
    channelMargins: [
      {
        channelId: 'ch_h3',
        channelName: '[平台共享] 英伟达自建',
        protocolOverride: 'minimax_h3',
        marginPercent: 100,
        isLoss: false,
        suggestedPoints: 0,
        effectiveFxRate: 7.25,
        costFactor: 0,
        costInCnyYuan: 0,
        costOutCnyYuan: 0,
        effectiveCostYuan: 0,
      },
    ],
  },
];

describe('aiPriceCalculator 核心计价测算引擎', () => {
  it('能准确折算 CNY / USD / QUOTA 与渠道折扣系数', () => {
    expect(
      convertRawCostToCnyYuan({
        rawAmount: 0.06,
        currency: 'CNY',
        usdToCnyRate: 7.25,
        costFactor: 1,
      }),
    ).toBeCloseTo(0.06, 6);

    // 1 USD * 7.25 * 0.6 折 = 4.35 元
    expect(
      convertRawCostToCnyYuan({
        rawAmount: 1,
        currency: 'USD',
        usdToCnyRate: 7.25,
        costFactor: 0.6,
      }),
    ).toBeCloseTo(4.35, 6);

    // 500,000 QUOTA = $1 = ¥7.25，半价卡 = ¥3.625
    expect(
      convertRawCostToCnyYuan({
        rawAmount: 500_000,
        currency: 'QUOTA',
        usdToCnyRate: 7.25,
        costFactor: 0.5,
      }),
    ).toBeCloseTo(3.625, 6);
  });

  it('生图规格倍率与 Go ImageSpecUnits 严格对齐', () => {
    expect(computeImageSpecUnits('low', 2)).toEqual({
      multiplier: 0.5,
      units: 1,
    });
    expect(computeImageSpecUnits('1K', 3)).toEqual({ multiplier: 1, units: 3 });
    expect(computeImageSpecUnits('2K', 4)).toEqual({
      multiplier: 1.5,
      units: 6,
    });
    expect(computeImageSpecUnits('4K', 1)).toEqual({ multiplier: 2, units: 2 });
  });

  it('反推保本价与目标毛利率建议售价精确对齐后端步长', () => {
    // 生图 ¥0.06 成本、30% 毛利：0.06 / 0.7 * 10 = 0.857 积分 -> unit 向上取整至 1 积分
    const unitRes = suggestPricePointsByMargin({
      costCnyYuan: 0.06,
      pointsPerYuan: 10,
      targetMarginPercent: 30,
      billing: 'unit',
    });
    expect(unitRes.breakEvenPoints).toBe(1);
    expect(unitRes.suggestedPoints).toBe(1);

    // 对话 ¥1.00 成本、30% 毛利：1 / 0.7 * 10 = 14.2857 -> token 向上取整至 14.29 积分
    const tokenRes = suggestPricePointsByMargin({
      costCnyYuan: 1.0,
      pointsPerYuan: 10,
      targetMarginPercent: 30,
      billing: 'token',
    });
    expect(tokenRes.breakEvenPoints).toBe(10);
    expect(tokenRes.suggestedPoints).toBe(14.29);
  });

  it('自建推理渠道在业务流测算中免扣积分并记录节省积分', () => {
    const res = estimateStepUsageCost(
      {
        id: 'step-h3',
        title: '种草图生图',
        modality: 'image',
        modelId: 'minimax-h3-image',
        channelId: 'auto',
        callsPerBatch: 1,
        promptTokens: 0,
        completionTokens: 0,
        imageResolution: '2K',
        imageCount: 4,
        unitCount: 1,
      },
      SAMPLE_MODELS[3],
      BASE_SETTING,
      'enterprise_actual',
    );
    expect(res.isSelfHostedFree).toBe(true);
    expect(res.costSource).toBe('self_hosted_free');
    expect(res.batchPoints).toBe(0);
    expect(res.batchCostYuan).toBe(0);
    // 2K × 4 张 = 6 单位，按定价表本应扣 6 积分
    expect(res.batchSavedPoints).toBe(6);

    const qwenNoChannelModel: PricingModelItemDTO = {
      ...SAMPLE_MODELS[3],
      modelId: 'qwen-image-2.1-turbo',
      name: 'Qwen Image 2.1 Turbo',
      vendor: 'qwen',
      channelMargins: [],
    };
    expect(isModelSelfHostedByDefault(qwenNoChannelModel)).toBe(true);
    const qwenRes = estimateStepUsageCost(
      {
        id: 'step-qwen-turbo',
        title: 'Qwen 极速自建生图',
        modality: 'image',
        modelId: 'qwen-image-2.1-turbo',
        channelId: 'auto',
        callsPerBatch: 1,
        promptTokens: 0,
        completionTokens: 0,
        imageResolution: '2K',
        imageCount: 2,
        unitCount: 1,
      },
      qwenNoChannelModel,
      BASE_SETTING,
      'enterprise_actual',
    );
    expect(qwenRes.isSelfHostedFree).toBe(true);
    expect(qwenRes.costSource).toBe('self_hosted_free');
    expect(qwenRes.batchPoints).toBe(0);
    expect(qwenRes.batchSavedPoints).toBe(3);

    for (const modelId of [
      'minimax-h3-image',
      'moss-image-sft',
      'qwen-image-2.1-turbo',
      'flux.2-klein-4b',
    ]) {
      expect(isSelfHostedChannel(undefined, modelId)).toBe(true);
      expect(
        isModelSelfHostedByDefault({
          ...SAMPLE_MODELS[3],
          modelId,
          channelMargins: [],
        }),
      ).toBe(true);
    }
  });

  it('区分企业实扣优先与零售积分扣费两种模式', () => {
    const step = {
      id: 'step-gpt-img',
      title: '4K 多视图',
      modality: 'image' as const,
      modelId: 'gpt-image-2',
      channelId: 'auto',
      callsPerBatch: 1,
      promptTokens: 0,
      completionTokens: 0,
      imageResolution: '4K' as const,
      imageCount: 1,
      unitCount: 1,
    };

    // 企业实扣：4K (2.0x) × ¥0.06 = ¥0.12 -> 1.2 积分
    const ent = estimateStepUsageCost(
      step,
      SAMPLE_MODELS[2],
      BASE_SETTING,
      'enterprise_actual',
    );
    expect(ent.costSource).toBe('upstream_receipt');
    expect(ent.batchCostYuan).toBeCloseTo(0.12, 4);
    expect(ent.batchPoints).toBeCloseTo(1.2, 4);

    // 零售积分：4K (2.0x) × 1 积分 = 2 积分（¥0.20 营收，毛利 ¥0.08）
    const retail = estimateStepUsageCost(
      step,
      SAMPLE_MODELS[2],
      BASE_SETTING,
      'retail_points',
    );
    expect(retail.batchPoints).toBeCloseTo(2, 4);
    expect(retail.batchCostYuan).toBeCloseTo(0.12, 4);
    expect(retail.batchProfitYuan).toBeCloseTo(0.08, 4);
  });

  it('支持多模型同模态横向比价排序与京东图文预设构建', () => {
    const preset = buildWorkflowPreset('jd_graphic', SAMPLE_MODELS);
    expect(preset.steps.length).toBe(4);

    const summary = summarizeWorkflowCost(
      preset.steps,
      new Map(SAMPLE_MODELS.map((m) => [m.modelId, m])),
      BASE_SETTING,
      'enterprise_actual',
      10,
      20,
    );
    expect(summary.singleBatchSavedPoints).toBe(6);
    expect(summary.totalBatchCostYuan).toBeGreaterThan(0);

    // 对筛选对话环节做横向比价：glm-5.3-flash 应排在 gemini-4-argon 前面（成本更低）
    const cmp = compareModelsForStep(
      preset.steps[0],
      SAMPLE_MODELS,
      BASE_SETTING,
      'enterprise_actual',
      10,
    );
    expect(cmp.map((c) => c.modelId)).toEqual([
      'glm-5.3-flash',
      'gemini-4-argon',
    ]);
    expect(cmp[0].isCurrent).toBe(true);
    expect(cmp[1].costDeltaYuan).toBeGreaterThan(0);
  });

  it('单模型沙盘可模拟四档生图成本与多渠道倒挂告警', () => {
    const sim = simulateSandboxPricing({
      modality: 'image',
      billing: 'unit',
      rawCurrency: 'CNY',
      rawCostIn: 0.06,
      rawCostOut: 0,
      costFactor: 1,
      usdToCnyRate: 7.25,
      pointsPerYuan: 10,
      targetMarginPercent: 30,
      proposedPoints: 1,
      proposedInPoints: 0,
      proposedOutPoints: 0,
      boundChannels: SAMPLE_MODELS[2].channelMargins,
    });
    expect(sim.status).toBe('healthy');
    expect(sim.marginPercent).toBe(40);
    expect(sim.imageSpecs).toHaveLength(4);
    expect(
      sim.imageSpecs.find((s) => s.spec === '4K')?.costCnyYuan,
    ).toBeCloseTo(0.12, 4);
    expect(sim.channelSimulations[0].simulatedMarginPercent).toBe(40);
  });
});
