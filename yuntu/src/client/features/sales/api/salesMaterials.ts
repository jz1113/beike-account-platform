import { apiFetch } from '@client/shared/api/apiClient';
export { fetchSalesStudioAssets } from '@client/shared/api/assetLibraryCache';
import { invalidateGlobalAssetCache } from '@client/shared/api/assetLibraryCache';
import type { SalesMaterialCatalog } from '@shared/domain/sales';
import type { PersonaCategory } from "../application/salesActionViews";

export type EditableSalesMaterial = 'persona' | 'scene' | 'action';
export type SalesStudioAssetCatalog = SalesMaterialCatalog;

export async function updateSalesMaterial(assetType: EditableSalesMaterial, id: string, data: Record<string, unknown>, signal?: AbortSignal, expected?: Record<string, string>): Promise<void> {
  const response = await apiFetch('/api/catalog/assets/library', {
    method: 'PUT', headers: { 'Content-Type': 'application/json' }, signal,
    body: JSON.stringify({ assetType, id, data, expected }),
  });
  const result = await response.json().catch(() => null);
  if (!response.ok || result?.success !== true) {
    throw Object.assign(new Error(result?.error || '更新素材资产失败'), { status: response.status, code: result?.code });
  }
  invalidateGlobalAssetCache();
}

export async function deleteSalesMaterial(assetType: EditableSalesMaterial | 'outfit', id: string, signal?: AbortSignal): Promise<void> {
  const response = await apiFetch(`/api/catalog/assets/library?type=${encodeURIComponent(assetType)}&id=${encodeURIComponent(id)}`, {
    method: 'DELETE', signal,
  });
  const result = await response.json().catch(() => null);
  if (!response.ok || result?.success !== true) {
    throw Object.assign(new Error(result?.error || '删除素材资产失败'), { status: response.status, code: result?.code });
  }
  invalidateGlobalAssetCache();
  if (!result.count) throw new Error('未删除资产：记录已移除或不属于当前工作区');
}

export interface StudioSoundInput {
  soundType: 'voice' | 'bgm';
  name?: string;
  title?: string;
  description?: string;
  promptText?: string;
  gender?: string;
  voiceGroup?: PersonaCategory;
  voiceId?: string;
  audioUrl?: string;
  tags?: string[];
  moodTags?: string[];
  bpm?: number;
  durationSec?: number;
}

export async function updateSalesSound(id: string, input: Partial<StudioSoundInput>, signal?: AbortSignal): Promise<void> {
  const response = await apiFetch(`/api/sales/studio-sounds/${encodeURIComponent(id)}`, {
    method: 'PATCH', headers: { 'Content-Type': 'application/json' }, signal,
    body: JSON.stringify(input),
  });
  const result = await response.json().catch(() => null);
  if (!response.ok || result?.success !== true) throw new Error(result?.error || '更新声音资产失败');
  invalidateGlobalAssetCache();
}

export async function deleteSalesSound(id: string, signal?: AbortSignal): Promise<void> {
  const response = await apiFetch(`/api/sales/studio-sounds/${encodeURIComponent(id)}`, {
    method: 'DELETE', signal,
  });
  const result = await response.json().catch(() => null);
  if (!response.ok || result?.success !== true) throw new Error(result?.error || '删除声音资产失败');
  invalidateGlobalAssetCache();
}
