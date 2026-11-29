import { apiRequest } from '@client/shared/api/apiRequest';
import { salesStudioAssetsResponseSchema } from '@shared/contracts/salesProduction';
import type { SalesMaterialCatalog } from '@shared/domain/sales';
import { apiFetch } from '@client/shared/api/apiClient';
import { getWorkspaceSecret, signedInWorkspaceId } from './workspaceClient';
import { usageDigest } from '@client/shared/utils/usageScope';
import {
  builtinSubcategoryFolderId,
  categoryIds,
  isPromptGroupSubcategory,
  PROMPT_GROUP_SUBCATEGORY_LABELS,
  type AssetLibraryItem,
  type AssetLibrarySlim,
  type AssetProductCategory,
  type PromptAssetType as AssetSubTab,
} from '@shared/domain/assets/assetLibraryTypes';

export interface GlobalAssetStore {
  personas: AssetLibrarySlim[];
  outfits: AssetLibrarySlim[];
  scenes: AssetLibrarySlim[];
  actions: AssetLibrarySlim[];
  fullPrompts: AssetLibrarySlim[];
  productCategories: AssetProductCategory[];
  lastUpdated: number;
  isLoaded: boolean;
}

const store: GlobalAssetStore = {
  personas: [],
  outfits: [],
  scenes: [],
  actions: [],
  fullPrompts: [],
  productCategories: [],
  lastUpdated: 0,
  isLoaded: false,
};

let inFlightPromise: Promise<GlobalAssetStore> | null = null;
/** 每次 invalidate 递增；进行中的请求落库前须比对，防止过期响应覆盖新状态 */
let cacheGeneration = 0;
const invalidationListeners = new Set<() => void>();
const revisionPrefix = 'beike.asset-library.revision:';
let cachedRevision = '';

function revisionKey() {
  const workspace = signedInWorkspaceId || getWorkspaceSecret(false);
  return workspace ? revisionPrefix + usageDigest(workspace) : '';
}

function markCacheStale() {
  cacheGeneration++;
  store.isLoaded = false;
  store.lastUpdated = 0;
}

function observeStoredRevision() {
  if (typeof localStorage === 'undefined') return;
  try {
    const key = revisionKey();
    const revision = key && key + ':' + (localStorage.getItem(key) || '');
    if (revision !== cachedRevision) {
      cachedRevision = revision;
      markCacheStale();
    }
  } catch {
    // Storage may be disabled. Same-tab edits still invalidate the in-memory cache.
  }
}

function onStorage(event: StorageEvent) {
  if (!event.key?.startsWith(revisionPrefix) || event.key !== revisionKey()) return;
  observeStoredRevision();
  for (const listener of invalidationListeners) listener();
}

export function subscribeAssetInvalidation(listener: () => void): () => void {
  if (!invalidationListeners.size && typeof window !== 'undefined') window.addEventListener('storage', onStorage);
  invalidationListeners.add(listener);
  return () => {
    invalidationListeners.delete(listener);
    if (!invalidationListeners.size && typeof window !== 'undefined') window.removeEventListener('storage', onStorage);
  };
}

/**
 * 全局资产库秒级预加载与缓存获取
 * @param force 是否强制穿透重新请求网络
 */
export async function getGlobalAssetLibrary(force = false): Promise<GlobalAssetStore> {
  observeStoredRevision();
  const CACHE_TTL = 120_000; // 2 分钟有效缓存
  const isFresh = store.isLoaded && Date.now() - store.lastUpdated < CACHE_TTL;

  if (!force && isFresh) {
    return store;
  }

  if (inFlightPromise) {
    await inFlightPromise;
    return getGlobalAssetLibrary(force && !store.isLoaded);
  }

  const requestGeneration = cacheGeneration;

  inFlightPromise = (async () => {
    try {
      const lists: Pick<GlobalAssetStore, 'personas' | 'outfits' | 'scenes' | 'actions' | 'fullPrompts'> = {
        personas: [], outfits: [], scenes: [], actions: [], fullPrompts: [],
      };
      for (let page = 1; ; page++) {
        const res = await apiFetch(`/api/catalog/assets/library?type=all&slim=1&page=${page}`);
        const data = await res.json();
        if (!res.ok || !data.success) throw new Error(data.error || '资产加载失败');
        for (const key of Object.keys(lists) as (keyof typeof lists)[]) lists[key].push(...(data[key] || []));
        if (!data.hasMore) break;
      }
      // Load empty and archived folders too, so production sees the same tree as the library.
      const organizationResponse = await apiFetch('/api/catalog/assets/library?view=organization');
      const organization = await organizationResponse.json();
      if (!organizationResponse.ok || !organization.success || !Array.isArray(organization.categories)) {
        throw new Error(organization.error || '资产文件夹加载失败');
      }
      const productCategories: AssetProductCategory[] = organization.categories;
      const names = new Map(productCategories.filter(category => !category.isArchived).map(category => [category.id, category.name]));
      lists.fullPrompts = lists.fullPrompts.map(group => ({
        ...group,
        productCategoryRules: productCategories,
        productCategoryNames: categoryIds(group.productCategoryIds).map(id => names.get(id)).filter((name): name is string => !!name),
        productSubcategoryName: isPromptGroupSubcategory(group.productSubcategory)
          ? names.get(builtinSubcategoryFolderId(group.productSubcategory)) || PROMPT_GROUP_SUBCATEGORY_LABELS[group.productSubcategory]
          : names.get(String(group.productSubcategory || '')) || null,
      }));
      observeStoredRevision();
      if (requestGeneration === cacheGeneration) {
        Object.assign(store, lists, { productCategories, isLoaded: true, lastUpdated: Date.now() });
      }
    } catch (err) {
      console.warn('[assetLibraryCache] 获取全量资产失败:', err);
      throw err;
    } finally {
      inFlightPromise = null;
    }
    return store;
  })();

  const result = await inFlightPromise;
  return requestGeneration === cacheGeneration ? result : getGlobalAssetLibrary();
}

/**
 * 资产增删改后使全局缓存失效
 */
export function invalidateGlobalAssetCache() {
  markCacheStale();
  try {
    const key = revisionKey();
    if (key && typeof localStorage !== 'undefined') {
      const revision = crypto.getRandomValues(new Uint32Array(2)).join('-');
      localStorage.setItem(key, revision);
      cachedRevision = key + ':' + revision;
    }
  } catch {
    // Cross-tab notification is optional when browser storage is unavailable.
  }
  for (const listener of invalidationListeners) listener();
}

/** 按 id 拉取单条资产完整详情（含 reversePromptZh 等长文本） */
export async function fetchAssetDetail(
  activeSubTab: AssetSubTab,
  id: string,
): Promise<AssetLibraryItem | null> {
  const assetType = activeSubTab;
  try {
    const res = await apiFetch(`/api/catalog/assets/library?type=${encodeURIComponent(assetType)}&id=${encodeURIComponent(id)}`);
    if (!res.ok) return null;
    const data = await res.json();
    if (!data.success || !data.item) return null;
    return typeof data.item.id === 'string' ? data.item as AssetLibraryItem : null;
  } catch (err) {
    console.warn('[assetLibraryCache] 获取资产详情失败:', err);
    return null;
  }
}

type Json = Record<string, unknown>;
const record = (v: unknown): Json => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Json) : {});
const text = (v: unknown): string => (typeof v === 'string' ? v : '');

async function readJSON(response: Response, fallback: string): Promise<Json> {
  const data = record(await response.json().catch(() => null));
  if (response.status === 404 && !data.error) throw new Error('当前服务尚未加载素材库接口，请重启贝壳服务后重试。');
  if (!response.ok || data.success !== true) throw new Error(text(data.error) || `${fallback}（HTTP ${response.status}）`);
  return data;
}

const placeholderText = /无法确认|无法辨认|无法判断|信息不足|未入(?:画|镜)|不可见|未见|不露脸|无人物|无人像|仅.*(?:手部|手指|手臂)/;

function isPlaceholderIdentity(asset: object): boolean {
  const record = asset as Record<string, unknown>;
  const title = String(record.title || record.name || '').trim();
  if (/无人物|无人像|仅.*(?:手部|手指|手臂)|不露脸/.test(title)) return true;

  const hasCore = [record.face, record.hair].some((v) => typeof v === 'string' && v.trim() && !placeholderText.test(v));
  if (!hasCore && [record.face, record.hair, record.description].some((v) => placeholderText.test(String(v || '')))) return true;
  return placeholderText.test(String(record.name || ''));
}

export async function fetchSalesStudioAssets(signal?: AbortSignal): Promise<SalesMaterialCatalog> {
  const response = await apiRequest('GET', '/api/sales/studio-assets', { signal });
  const parsed = salesStudioAssetsResponseSchema.safeParse(await readJSON(response, '读取资产库失败'));
  if (!parsed.success) throw new Error('资产库数据格式不完整');
  return { ...parsed.data, personas: parsed.data.personas.filter((item) => !isPlaceholderIdentity(item)) };
}


export async function fetchSalesScriptRecords(signal?: AbortSignal): Promise<unknown[]> {
  const response = await apiRequest('GET', '/api/sales/scripts', { signal });
  const data = await readJSON(response, '读取参考脚本库失败');
  return Array.isArray(data.items) ? data.items : [];
}
