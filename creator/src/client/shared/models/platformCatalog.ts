import { isPlatformCloudRoute, stripPlatformCloudPrefix, type PlatformRelayCatalogItem, type PlatformCatalogModality } from '@shared/domain/models/platformRelayCatalog';
import { isRetiredModel } from '@shared/domain/model-registry/modelRegistry';
let catalogItems: PlatformRelayCatalogItem[] = [];
let enterpriseMode = false;

export function setPlatformEnterpriseMode(enabled: boolean): boolean {
  const next = Boolean(enabled);
  const changed = enterpriseMode !== next;
  enterpriseMode = next;
  return changed;
}

export function isPlatformEnterpriseMode(): boolean {
  return enterpriseMode;
}


function normalizeCatalogModality(raw: string): PlatformCatalogModality {
  const lower = String(raw || '').trim().toLowerCase();
  if (lower === 'image' || lower === 'img') return 'image';
  if (lower === 'video' || lower === 'vid') return 'video';
  if (lower === 'voice' || lower === 'audio' || lower === 'tts') return 'voice';
  return 'multimodal';
}


export function setPlatformRelayCatalog(
  items: readonly PlatformRelayCatalogItem[],
): void {
  catalogItems = Array.isArray(items)
    ? items
      .filter((item) => Boolean(item && typeof item.modelId === 'string' && item.modelId.trim() &&
        !isRetiredModel(item.modelId)))
      .map((item) => ({
        modelId: item.modelId.trim(),
        name: (item.name || item.modelId).trim(),
        vendor: (item.vendor || '').trim(),
        modality: normalizeCatalogModality(item.modality),
        adapter: item.adapter?.trim() || undefined,
        isThinking: Boolean(item.isThinking),
        billing: item.billing === 'token' ? 'token' : 'unit',
        unit: (item.unit || 'image').trim(),
        points: Number(item.points) || 0,
        priceInPoints: Number(item.priceInPoints) || 0,
        priceOutPoints: Number(item.priceOutPoints) || 0,
        protocols: Array.isArray(item.protocols)
          ? item.protocols.map((p: string) => String(p).trim().toLowerCase()).filter(Boolean)
          : [],
        description: item.description?.trim() || undefined,
        badge: item.badge?.trim() || undefined,
      }))
    : [];
}


export function hasPlatformRelayCatalog(): boolean {
  return catalogItems.length > 0;
}


function toTargetModality(
  kind: 'chat' | 'multimodal' | 'image' | 'video' | 'voice' | 'audio',
): PlatformCatalogModality {
  if (kind === 'chat' || kind === 'multimodal') return 'multimodal';
  if (kind === 'voice' || kind === 'audio') return 'voice';
  return kind;
}


export function getPlatformCatalogItemsForModality(
  kind: 'chat' | 'multimodal' | 'image' | 'video' | 'voice' | 'audio',
): PlatformRelayCatalogItem[] {
  const target = toTargetModality(kind);
  return catalogItems.filter((item) => item.modality === target);
}


export function findPlatformCatalogItem(
  selection: string,
  kind?: 'chat' | 'multimodal' | 'image' | 'video' | 'voice' | 'audio',
): PlatformRelayCatalogItem | undefined {
  const clean = stripPlatformCloudPrefix(selection).toLowerCase();
  if (!clean) return undefined;
  const pool = kind ? getPlatformCatalogItemsForModality(kind) : catalogItems;
  return pool.find((item) => item.modelId.toLowerCase() === clean);
}


/**
 * 仅用于前端本地能力参数推演（例如判断 Fal 独占视频编辑模式或可灵动作控制），
 * 绝不作为 HTTP 上游请求头或暴露真实渠道地址使用。
 */
export function platformCatalogCapabilityBaseUrl(selection: string): string | undefined {
  if (!isPlatformCloudRoute(selection)) return undefined;
  const item = findPlatformCatalogItem(selection);
  if (!item || item.protocols.length === 0) return undefined;
  const idLower = item.modelId.toLowerCase();
  const falExclusive = [
    'gemini-omni-1.2-flash',
  ].includes(idLower);
  if (item.protocols.includes('fal') && (item.protocols.length === 1 || falExclusive || idLower === 'kling-4.0')) {
    return 'https://queue.fal.run';
  }
  if (item.protocols.includes('kling')) {
    return 'https://api.klingai.com';
  }
  return undefined;
}
