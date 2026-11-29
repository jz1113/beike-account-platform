import type { ModalityStorageKind } from '@shared/domain/models/modalityDefaults';
import type { ApiProvider } from './apiProviders';
import { isRetiredModel } from '@shared/domain/model-registry/modelRegistry';

export interface DiscoveredProviderModel {
  modelId: string;
  name: string;
  modality: ModalityStorageKind;
}

export function supportsModelDiscovery(provider: ApiProvider): boolean {
  return provider.id === 'comfly_gateway' || provider.id === 'soonstudio' || provider.isRemovable;
}

export function parseDiscoveredProviderModels(rows: readonly unknown[]): DiscoveredProviderModel[] {
  const candidates = rows.flatMap((row): DiscoveredProviderModel[] => {
    if (!row || typeof row !== 'object' || !('id' in row) || typeof row.id !== 'string') return [];
    const modelId = row.id.trim();
    if (!modelId || isRetiredModel(modelId)) return [];
    const item = row as Record<string, unknown>;
    const name = typeof item.name === 'string' ? item.name.trim() || modelId : modelId;
    const modality = item.isImage === true || item.category === 'image' ? 'image'
      : item.isVideo === true || item.category === 'video' ? 'video'
      : item.isAudio === true || item.category === 'audio' || item.category === 'voice' ? 'voice'
      : item.category === 'image-understanding' || item.category === 'text' || item.isMultimodal === true || item.isVision === true ? 'chat'
      : undefined;
    return modality ? [{ modelId, name, modality }] : [];
  });
  return [...new Map(candidates.map(model => [`${model.modality}:${model.modelId.toLowerCase()}`, model])).values()];
}
