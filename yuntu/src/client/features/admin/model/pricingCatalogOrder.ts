import type { ModelPricingMatrixItem } from '@shared/contracts/admin';
import {
  getApprovedModel,
  getSelectableModel,
  isSelectableVoiceModel,
} from '@shared/domain/models/modelCatalog';
import { DEFAULT_MODALITY_MODELS } from '@shared/domain/models/modalityDefaults';
import { isLegacyOrDiscontinuedModel } from '@shared/domain/models/modelParsing';


export type PricingModalityId = 'image' | 'video' | 'multimodal' | 'voice';

const DEFAULT_VOICE_IDS = new Set(DEFAULT_MODALITY_MODELS.voice.map((m) => m.modelId.toLowerCase()));

export function normalizePricingModality(raw: string): PricingModalityId {
  switch (String(raw || '').toLowerCase().trim()) {
    case 'image':
      return 'image';
    case 'video':
      return 'video';
    case 'voice':
    case 'audio':
      return 'voice';
    default:
      return 'multimodal';
  }
}

export function isMainstreamPricingModel(
  item: Pick<ModelPricingMatrixItem, 'modelId' | 'modality' | 'boundChannelCount' | 'archived' | 'source'>,
): boolean {
  if (item.archived) return false;
  if (item.source === 'comfly' || item.source === 'channel_import' || item.source === 'custom') {
    return true;
  }
  if (item.boundChannelCount > 0) return true;
  if (isLegacyOrDiscontinuedModel(item.modelId)) return false;
  const mod = normalizePricingModality(item.modality);
  if (mod === 'voice') {
    return DEFAULT_VOICE_IDS.has(item.modelId.toLowerCase()) || isSelectableVoiceModel(item.modelId);
  }
  const approved = getApprovedModel(item.modelId);
  if (approved?.badge === 'Deprecated') return false;
  return Boolean(getSelectableModel(item.modelId, mod));
}

export function formatAveragingModeLabel(mode?: string): string {
  switch (mode) {
    case 'simple_avg':
      return '全渠道权重算术均价';
    case 'lowest':
      return '最低成本渠道基准';
    case 'worst':
      return '最贵渠道红线保底';
    default:
      return '路由/流量加权均价';
  }
}

export function formatWeightSourceLabel(source?: string): string {
  switch (source) {
    case 'recent_traffic':
      return '近7天实调加权';
    case 'priority_weight':
      return '优先级主力加权';
    case 'cost_weight':
      return '最低成本主力加权';
    case 'equal_weight':
      return '全渠道等权均摊';
    case 'channel_weight':
      return '全渠道权重均摊';
    case 'lowest':
      return '最低成本渠道';
    case 'worst':
      return '最贵渠道红线';
    default:
      return '官方参考底价';
  }
}

export function computeDraftSellCny(
  item: ModelPricingMatrixItem,
  draft: { pricePoints: string; priceInPoints: string; priceOutPoints: string },
  pointsPerYuan: number,
): number {
  const rate = pointsPerYuan > 0 ? pointsPerYuan : 10;
  if (item.billing === 'token') {
    const pIn = Number(draft.priceInPoints);
    const pOut = Number(draft.priceOutPoints);
    const effIn = Number.isFinite(pIn) && pIn > 0 ? pIn : item.priceInPoints;
    const effOut = Number.isFinite(pOut) && pOut > 0 ? pOut : item.priceOutPoints;
    return (0.75 * effIn + 0.25 * effOut) / rate;
  }
  const p = Number(draft.pricePoints);
  const eff = Number.isFinite(p) && p > 0 ? p : item.pricePoints;
  return eff / rate;
}

export function computeLiveMarginPct(sellCny: number, costCny: number): number {
  if (sellCny <= 0) return costCny > 0 ? -100 : 0;
  return ((sellCny - costCny) / sellCny) * 100;
}
