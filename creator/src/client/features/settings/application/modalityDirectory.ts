import { getModelDisplayName, modelDisplayIdentity } from '@client/shared/models/modelDisplayNames';
import { compareModelDisplayOrder } from '@shared/domain/models/modelCatalog';
import { isModelAvailableForModality } from '@shared/domain/models/modelAvailability';
import type { PlatformRelayCatalogItem } from '@shared/domain/models/platformRelayCatalog';
import { groupModalityModels, modalityVendorId, type ModalityKind, type ModalityModelItem } from '../model/modalityMeta';

export interface ModalityDirectoryModel {
  key: string;
  modelId: string;
  name: string;
  vendorId: string;
  routes: ModalityModelItem[];
  cloud?: PlatformRelayCatalogItem;
}

export function buildModalityDirectory(
  kind: ModalityKind,
  models: readonly ModalityModelItem[],
  cloudModels: readonly PlatformRelayCatalogItem[],
): ModalityDirectoryModel[] {
  const directory = new Map<string, ModalityDirectoryModel>();
  for (const [modelId, routes] of groupModalityModels(kind, models)) {
    const key = modelDisplayIdentity(modelId);
    const existing = directory.get(key);
    if (existing) {
      existing.routes.push(...routes);
      continue;
    }
    const primary = routes.find(route => route.isDefault) ?? routes[0];
    directory.set(key, {
      key, modelId, routes,
      name: getModelDisplayName(modelId) ?? (primary.name.trim() || modelId),
      vendorId: modalityVendorId(kind, primary),
    });
  }
  for (const cloud of cloudModels) {
    if (!isModelAvailableForModality(kind, cloud.modelId)) continue;
    const key = modelDisplayIdentity(cloud.modelId);
    const existing = directory.get(key);
    if (existing) {
      existing.cloud ??= cloud;
      if (existing.name === existing.modelId) existing.name = cloud.name || existing.name;
      continue;
    }
    directory.set(key, {
      key, modelId: cloud.modelId, cloud, routes: [],
      name: getModelDisplayName(cloud.modelId) ?? cloud.name,
      vendorId: modalityVendorId(kind, { modelId: cloud.modelId, vendor: cloud.vendor }),
    });
  }
  return [...directory.values()].sort((a, b) => compareModelDisplayOrder(a.modelId, b.modelId));
}
