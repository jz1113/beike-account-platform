import { COMFY_MODEL_PRICING } from '@client/shared/utils/modelPricing.data';
import { type TextProtocol } from '@shared/domain/models/deepseek';
import { reconcileStoredWorkflowDefaults } from '@client/shared/models/modelPreferences';
import { isValidWorkflowModelList } from '@shared/domain/models/workflowModelStorage';
import { isMultimodalWorkflowModel, type WorkflowCapability } from '@shared/domain/models/workflowModels';
import { repairWorkflowModelsForSettings } from '@client/shared/models/modelPreferences';

export interface WorkflowModel {
  id: string;
  routeId?: string;
  /** Whether this route is offered in business model selectors; capabilities remain unchanged. */
  enabled?: boolean;
  channel?: 'comfly' | 'openai' | 'deepseek' | (string & {});
  providerId?: string;
  customBaseUrl?: string;
  customApiKey?: string;
  apiTemplate?: string;
  textProtocol?: TextProtocol;
  name: string;
  shortName: string;
  badge?: string;
  desc?: string;
  isMultimodal?: boolean;
  isImage: boolean;
  isVideo: boolean;
  isVision?: boolean;
  isAssistant?: boolean;
  isDistill?: boolean;
  isThinking?: boolean;
  isCustom?: boolean;
}

type SortPriceMap = Record<string, { promptPer1k?: number; completionPer1k?: number }>;

/** 各输入、输出 1K token 的默认分组报价之和；只用于比较同类型对话模型。 */
function multimodalPriceScore(modelId: string, prices: SortPriceMap = COMFY_MODEL_PRICING): number | null {
  const rule = prices[modelId.toLowerCase()];
  if (rule?.promptPer1k === undefined || rule.completionPer1k === undefined) return null;
  return rule.promptPer1k + rule.completionPer1k;
}

/** Reorder only multimodal slots. Keep image/video placement and unknown-price ties stable. */
export function sortMultimodalModelsByPrice<T extends WorkflowCapability>(models: readonly T[], prices?: SortPriceMap): T[] {
  const priced = models.filter(isMultimodalWorkflowModel).sort((a, b) => {
    const aPrice = a.channel === 'openai' ? null : multimodalPriceScore(a.id, prices);
    const bPrice = b.channel === 'openai' ? null : multimodalPriceScore(b.id, prices);
    if (aPrice === null) return bPrice === null ? 0 : 1;
    if (bPrice === null) return -1;
    return aPrice - bPrice;
  });
  let index = 0;
  return models.map((model) => isMultimodalWorkflowModel(model) ? priced[index++] : model);
}

export const CUSTOM_MODELS_KEY = 'custom_models';
export const CUSTOM_MODELS_BACKUP_KEY = 'custom_models.bak';

/** Model collection and its business defaults must either both save or retain the previous values. */
export function persistCustomModels(models: WorkflowModel[]): boolean {
  if (typeof localStorage === 'undefined') return false;
  let previous: string | null = null;
  let hasWritten = false;
  try {
    previous = localStorage.getItem(CUSTOM_MODELS_KEY);
    const repaired = repairWorkflowModelsForSettings(models);
    localStorage.setItem(CUSTOM_MODELS_KEY, JSON.stringify(repaired));
    hasWritten = true;
    reconcileStoredWorkflowDefaults(repaired, localStorage);
    return true;
  } catch {
    if (hasWritten) {
      try { if (previous === null) localStorage.removeItem(CUSTOM_MODELS_KEY); else localStorage.setItem(CUSTOM_MODELS_KEY, previous); } catch { /* Storage may be unavailable. */ }
    }
    return false;
  }
}

function backupCorruptValue(raw: string) {
  try { localStorage.setItem(CUSTOM_MODELS_BACKUP_KEY, raw); } catch { /* Keep original source on quota failure. */ }
}

export function loadCustomModels(previous: WorkflowModel[] = []): {
  models: WorkflowModel[]; recoveredFromBackup: boolean; invalid: boolean;
} {
  if (typeof localStorage === 'undefined') return { models: previous, recoveredFromBackup: false, invalid: false };
  try {
    const saved = localStorage.getItem(CUSTOM_MODELS_KEY);
    if (saved === null) return { models: previous, recoveredFromBackup: false, invalid: false };
    try {
      const parsed: unknown = JSON.parse(saved);
      if (isValidWorkflowModelList(parsed)) return { models: repairWorkflowModelsForSettings(parsed), recoveredFromBackup: false, invalid: false };
      if (Array.isArray(parsed)) {
        const models = repairWorkflowModelsForSettings(parsed);
        backupCorruptValue(saved);
        return { models: models.length ? models : previous, recoveredFromBackup: false, invalid: true };
      }
    } catch { /* Try a previously saved backup before backing up the corrupt source. */ }
    const backup = localStorage.getItem(CUSTOM_MODELS_BACKUP_KEY);
    if (backup && backup !== saved) {
      try {
        const parsedBackup: unknown = JSON.parse(backup);
        if (isValidWorkflowModelList(parsedBackup)) return { models: repairWorkflowModelsForSettings(parsedBackup), recoveredFromBackup: true, invalid: true };
      } catch { /* Preserve current in-memory list. */ }
    }
    backupCorruptValue(saved);
    return { models: previous, recoveredFromBackup: false, invalid: true };
  } catch {
    return { models: previous, recoveredFromBackup: false, invalid: true };
  }
}

export type ModelChannel = NonNullable<WorkflowModel['channel']>;
