import { readWorkflowModelsFromStorage } from '@client/shared/models/modelPreferences';
import { getModalityStorageKey, readEffectiveModalityModels, type StoredApiProviderCredentials } from '@client/shared/models/modalityStorage';
import type { ModalityStorageKind, StoredModalityModelItem } from '@shared/domain/models/modalityDefaults';
import { isModelAvailableForModality } from '@shared/domain/models/modelAvailability';
import { isRetiredModel } from '@shared/domain/model-registry/modelRegistry';
import { repairWorkflowModelList, workflowModelRouteId } from '@shared/domain/models/workflowModels';
import { canonicalProviderId } from './providerCredentialSync';

export type ProviderModelBinding = Pick<StoredModalityModelItem, 'modelId' | 'name' | 'modality' | 'textProtocol'>;

function legacyModels(kind: ModalityStorageKind, providers: readonly Pick<StoredApiProviderCredentials, 'id'>[]): StoredModalityModelItem[] {
  if (kind === 'voice') return [];
  return repairWorkflowModelList(readWorkflowModelsFromStorage()).flatMap(model => {
    const hasCapability = kind === 'chat' ? model.isMultimodal || model.isAssistant || model.isVision
      : kind === 'image' ? model.isImage : model.isVideo;
    if (!hasCapability || model.enabled === false || !isModelAvailableForModality(kind, model.id)) return [];
    const channelId = canonicalProviderId(model.providerId || model.channel || 'comfly');
    const provider = providers.find(item => item.id === channelId);
    return [{
      id: workflowModelRouteId(model),
      modelId: model.id,
      name: model.name || model.id,
      modality: kind,
      isCustom: model.isCustom,
      ...(provider ? { channelId } : { useGlobalChannel: true }),
      ...(model.customBaseUrl ? { baseUrl: model.customBaseUrl } : {}),
      ...(model.customApiKey ? { apiKey: model.customApiKey } : {}),
      ...(model.textProtocol ? { textProtocol: model.textProtocol } : {}),
      ...(model.apiTemplate ? { apiTemplate: model.apiTemplate } : {}),
    }];
  });
}

function parseBindings(raw: string): StoredModalityModelItem[] {
  const saved: unknown = JSON.parse(raw);
  if (!Array.isArray(saved)) throw new Error('模型配置格式异常，请恢复后重试');
  return saved;
}

export function providerModelBindingKey({ modality, modelId }: Pick<ProviderModelBinding, 'modality' | 'modelId'>): string {
  return `${modality}:${modelId.toLowerCase()}`;
}

function boundModelIds(rows: readonly StoredModalityModelItem[], providerId: string): Set<string> {
  return new Set(rows.filter(item => item?.channelId === providerId && typeof item.modelId === 'string')
    .map(item => item.modelId.toLowerCase()));
}

export function readBoundProviderModels(
  providerId: string,
  kinds: readonly ModalityStorageKind[],
): Set<string> {
  return new Set(kinds.flatMap(modality =>
    [...boundModelIds(readEffectiveModalityModels(modality).models, providerId)]
      .map(modelId => providerModelBindingKey({ modelId, modality })),
  ));
}

export function readProviderProbeModel(providerId: string, includeGlobal = false) {
  const saved = readEffectiveModalityModels('chat');
  const models = saved.configured ? saved.models : legacyModels('chat', [{ id: providerId }]);
  const bound = models.filter(item => isModelAvailableForModality('chat', item.modelId) &&
    (canonicalProviderId(item.channelId || '') === providerId || (includeGlobal && item.useGlobalChannel)));
  return bound.find(item => item.isDefault) || bound[0];
}

/** Stage additions together with any existing config updates, preserving existing routes and defaults. */
export function stageProviderModelBindings(
  values: Record<string, string | null>,
  providerId: string,
  providers: readonly StoredApiProviderCredentials[],
  models: readonly ProviderModelBinding[],
): number {
  const grouped = new Map<ModalityStorageKind, Map<string, ProviderModelBinding>>();
  for (const model of models) {
    if (isRetiredModel(model.modelId)) continue;
    const group = grouped.get(model.modality) ?? new Map<string, ProviderModelBinding>();
    group.set(model.modelId.toLowerCase(), model);
    grouped.set(model.modality, group);
  }
  let added = 0;
  for (const [kind, group] of grouped) {
    const key = getModalityStorageKey(kind);
    const raw = values[key] ?? localStorage.getItem(key);
    const saved = raw === null ? legacyModels(kind, providers) : parseBindings(raw);
    const existing = boundModelIds(saved, providerId);
    const additions: StoredModalityModelItem[] = [];
    for (const [modelKey, entry] of group) {
      if (existing.has(modelKey)) continue;
      additions.push({ ...entry, id: `${kind}_${providerId}_${modelKey}`, channelId: providerId, isCustom: true });
    }
    if (raw === null || additions.length) values[key] = JSON.stringify([...saved, ...additions]);
    added += raw === null ? group.size : additions.length;
  }
  return added;
}
