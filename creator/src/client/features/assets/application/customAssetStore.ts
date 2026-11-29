import { CUSTOM_ASSET_STORAGE_KEY,type CustomAssetItem } from '@client/shared/media/customAssetStorage';
import { uploadStudioFile } from '@client/shared/api/uploadStudioFile';
import { dataUrlToBlob } from '@client/shared/media/downloadMedia';
import { resolveRefMediaFile } from '@client/shared/media/refMediaRegistry';

const transientMedia = /^(?:data:|blob:)/i;
// Keep receipts for retries and repeated collections without retaining an unbounded media cache.
const persistedMedia = new Map<string, Promise<string>>();

function persistMediaUrl(url: string, kind: string, name: string): Promise<string> {
  if (!transientMedia.test(url)) return Promise.resolve(url);
  const previous = persistedMedia.get(url);
  if (previous) return previous;
  const pending = (async () => {
    const signal = AbortSignal.timeout(60_000);
    let blob: Blob | undefined = resolveRefMediaFile(url);
    if (!blob && url.startsWith('data:')) blob = dataUrlToBlob(url);
    if (!blob) {
      const response = await fetch(url, { signal });
      if (!response.ok) throw new Error('无法读取原素材，请重新选择文件');
      blob = await response.blob();
    }
    if (!blob.size) throw new Error('无法读取原素材，请重新选择文件');
    const type = blob.type || `${kind}/` + (kind === 'image' ? 'png' : kind === 'audio' ? 'mpeg' : 'mp4');
    const saved = await uploadStudioFile(new File([blob], name || 'library-media', { type }), 'canvas-library', signal);
    if (!saved || transientMedia.test(saved)) throw new Error('素材文件保存失败，请重试');
    return saved;
  })();
  persistedMedia.set(url, pending);
  while (persistedMedia.size > 8) persistedMedia.delete(persistedMedia.keys().next().value!);
  void pending.catch(() => {
    if (persistedMedia.get(url) === pending) persistedMedia.delete(url);
  });
  return pending;
}

function readCustomAssetRecords(): CustomAssetItem[] {
  const list: unknown = JSON.parse(localStorage.getItem(CUSTOM_ASSET_STORAGE_KEY) || '[]');
  if (!Array.isArray(list)) throw new Error('本机素材目录读取失败');
  return list;
}

/** Upload legacy inline media before replacing any references; failures leave the directory intact. */
async function prepareCustomAssetRecords(): Promise<Map<string, string>> {
  const replacements = new Map<string, string>();
  while (true) {
    const list = readCustomAssetRecords();
    const pending = list.flatMap(item => {
      const placement = item.placementKey?.split('|');
      const urls = [item.mediaUrl, item.coverUrl, placement?.slice(1).join('|')];
      return urls.filter((url): url is string => Boolean(url && transientMedia.test(url) && !replacements.has(url)))
        .map(url => ({ url, name: item.name, kind: item.mediaKind || placement?.[0] || 'image' }));
    });
    if (!pending.length) return replacements;
    for (const { url, kind, name } of pending) {
      if (!replacements.has(url)) replacements.set(url, await persistMediaUrl(url, kind, name));
    }
  }
}

export function deleteCustomAsset(id: string): boolean {
  try {
    const list:CustomAssetItem[] = JSON.parse(localStorage.getItem(CUSTOM_ASSET_STORAGE_KEY) || '[]');
    localStorage.setItem(CUSTOM_ASSET_STORAGE_KEY, JSON.stringify(list.filter(item => item.id !== id)));
    window.dispatchEvent(new Event('beike:custom_assets_updated'));
    return true;
  } catch {
    return false;
  }
}

/** 收藏记录只保存引用，导入的本机素材保留自己的来源记录。 */
export async function collectCustomMedia(name:string, url:string, kind:NonNullable<CustomAssetItem['mediaKind']> | 'script', folder:string, collection = true, tags?:string[], description?:string) {
  if (collection && !readMediaFolders().includes(folder)) throw new Error('收藏文件夹已删除');
  readCustomAssetRecords();
  if (kind !== 'script') url = await persistMediaUrl(url, kind, name);
  const replacements = await prepareCustomAssetRecords();
  // No await between this read and the write: parallel imports must merge the latest directory.
  const list = readCustomAssetRecords().map(item => {
    const key = item.placementKey;
    const separator = key?.indexOf('|') ?? -1;
    const placed = key && replacements.get(key.slice(separator + 1));
    return { ...item,
      ...(item.mediaUrl && { mediaUrl: replacements.get(item.mediaUrl) || item.mediaUrl }),
      ...(item.coverUrl && { coverUrl: replacements.get(item.coverUrl) || item.coverUrl }),
      ...(placed && { placementKey: key!.slice(0, separator + 1) + placed }),
    };
  });
  if (collection && !readMediaFolders().includes(folder)) throw new Error('收藏文件夹已删除');
  const trimmedDesc = description?.trim() || undefined;
  const duplicate = list.some(item => (kind === 'script' ? item.scriptId : item.mediaUrl) === url && item.folder === folder);
  const now = Date.now();
  const item: CustomAssetItem = {id:crypto.randomUUID(), category:'file', name, folder, collection,
    ...(trimmedDesc ? {description:trimmedDesc} : {}),
    ...(tags?.length ? {tags} : {}),
    ...(kind === 'script' ? {scriptId:url} : {mediaKind:kind, mediaUrl:url, coverUrl:kind === 'image' ? url : undefined}),
    createdAt:now, updatedAt:now};
  const key = libraryMediaKey({kind, url});
  const updated = list.map(record => {
    if ((kind === 'script' ? record.scriptId : record.mediaUrl) === url && record.folder === folder && !collection) {
      return {
        ...record,
        name,
        ...(trimmedDesc ? {description:trimmedDesc} : {}),
        ...(tags?.length ? {tags} : {}),
        updatedAt:now,
      };
    }
    return record.placementKey === key
      ? {...record, placementFolders:[...new Set([...(record.placementFolders ?? []),folder])]} : record;
  });
  try {
    localStorage.setItem(CUSTOM_ASSET_STORAGE_KEY, JSON.stringify(duplicate ? updated : [item,...updated]));
  } catch (cause) {
    if (cause instanceof Error && cause.name === 'QuotaExceededError') {
      throw new Error('素材目录保存失败：浏览器存储空间不足，现有素材已保留', { cause });
    }
    throw cause;
  }
  window.dispatchEvent(new Event('beike:custom_assets_updated'));
}

function isCollection(item:CustomAssetItem) {
  return item.collection ?? item.folder?.startsWith('我的文件夹/');
}

const FOLDER_KEY = 'beike.media_folders.v1';

export function readMediaFolders(): string[] {
  const list:unknown = JSON.parse(localStorage.getItem(FOLDER_KEY) || '[]');
  if (!Array.isArray(list)) throw new Error('素材文件夹读取失败');
  return list.filter((name):name is string => typeof name === 'string');
}

export const mediaFolderKinds:Record<string, 'image' | 'video' | 'audio' | 'script' | undefined> = {
  场景:'image', 人物:'image', 道具:'image', 任务:'image', 生成参考:'image', 声音:'audio',
};

export function removeCollectedMedia(url:string,folder:string) {
  if (!readMediaFolders().includes(folder)) throw new Error('请选择收藏文件夹');
  const list:CustomAssetItem[]=JSON.parse(localStorage.getItem(CUSTOM_ASSET_STORAGE_KEY) || '[]');
  const keySuffix = '|'+url;
  const remaining = list.flatMap(item=>{
    if (item.placementKey?.endsWith(keySuffix) && item.placementFolders?.includes(folder)) {
      const paths = item.placementFolders.filter(path=>path !== folder);
      return paths.length ? [{...item,placementFolders:paths}] : [];
    }
    return isCollection(item) && (item.scriptId ?? item.mediaUrl) === url && item.folder === folder ? [] : [item];
  });
  localStorage.setItem(CUSTOM_ASSET_STORAGE_KEY,JSON.stringify(remaining));
  window.dispatchEvent(new Event('beike:custom_assets_updated'));
}


export interface LibraryMediaPlacement {
  kind:'image'|'video'|'audio'|'script'; url:string; name:string; folders:string[];
}

export const libraryMediaKey = (item:Pick<LibraryMediaPlacement,'kind'|'url'>) => item.kind+'|'+item.url;

/** Preserve URL-based category moves when a source record receives a new file. */
export function preserveReplacedMediaPlacement(sourceKey:string, oldKey:string) {
  const list:CustomAssetItem[] = JSON.parse(localStorage.getItem(CUSTOM_ASSET_STORAGE_KEY) || '[]');
  if (!Array.isArray(list)) throw new Error('本机素材目录读取失败');
  const changed = list.map(item => item.placementKey === oldKey
    ? {...item, placementSources:[...new Set([...(item.placementSources ?? []),sourceKey])]} : item);
  localStorage.setItem(CUSTOM_ASSET_STORAGE_KEY, JSON.stringify(changed));
  window.dispatchEvent(new Event('beike:custom_assets_updated'));
}

export function replaceCustomMediaFile(id:string, oldUrl:string, newUrl:string, kind:NonNullable<CustomAssetItem['mediaKind']>) {
  const list:CustomAssetItem[] = JSON.parse(localStorage.getItem(CUSTOM_ASSET_STORAGE_KEY) || '[]');
  if (!Array.isArray(list)) throw new Error('本机素材目录读取失败');
  const item = list.find(item=>item.id === id && !item.placementKey && !item.scriptId);
  if (!item || (item.mediaUrl || item.coverUrl) !== oldUrl) throw new Error('素材已变化，请刷新后重试');
  const key=libraryMediaKey({kind,url:oldUrl});
  const changed=list.map(record=>record.id === id
    ? {...record,mediaUrl:newUrl,coverUrl:kind === 'image' ? newUrl : undefined,mediaKind:kind,fileSize:undefined,duration:undefined,updatedAt:Date.now()}
    : record.placementKey === key ? {...record,placementSources:[...new Set([...(record.placementSources ?? []),'local:'+id])]} : record);
  localStorage.setItem(CUSTOM_ASSET_STORAGE_KEY,JSON.stringify(changed));
  window.dispatchEvent(new Event('beike:custom_assets_updated'));
}

/** 整批分类调整一次写入；原始媒体和工作区资产仍由各来源管理。 */
export function moveLibraryMedia(items:readonly LibraryMediaPlacement[], source:string, target:string, existing:readonly string[]) {
  if (!items.length) throw new Error('请先选择素材');
  if (!new Set([...existing,...readMediaFolders()]).has(target)) throw new Error('目标分类已不存在');
  const required = mediaFolderKinds[target.split('/')[0]];
  if (required && items.some(item=>item.kind !== required)) throw new Error('所选素材的类型与目标分类不符');
  const list:CustomAssetItem[] = JSON.parse(localStorage.getItem(CUSTOM_ASSET_STORAGE_KEY) || '[]');
  if (!Array.isArray(list)) throw new Error('本机素材目录读取失败');
  const placements = new Map(list.filter(item=>item.placementKey).map(item=>[item.placementKey!,item]));
  const changes = new Map<string,CustomAssetItem>();
  const now = Date.now();
  for (const item of items) {
    const key = libraryMediaKey(item);
    const previous = placements.get(key);
    const paths = previous?.placementFolders ?? item.folders;
    const matches = (path:string) => !source || path === source || path.startsWith(source+'/');
    if (!paths.some(matches)) throw new Error('素材分类已变化，请刷新后重试');
    const folders = [...new Set([...paths.filter(path=>!matches(path)),target])];
    changes.set(key,{id:previous?.id ?? crypto.randomUUID(),category:'file',name:item.name,
      placementKey:key,placementFolders:folders,createdAt:previous?.createdAt ?? now,updatedAt:now});
  }
  const collectedAtTarget = new Set<string>();
  const remaining = list.flatMap(record=>{
    if (record.placementKey) return changes.has(record.placementKey) ? [] : [record];
    if (!isCollection(record)) return [record];
    const media = items.find(item=>item.kind === 'script'
      ? record.scriptId === item.url : !record.scriptId && (record.mediaUrl || record.coverUrl) === item.url && (!record.mediaKind || record.mediaKind === item.kind));
    if (!media) return [record];
    const inSource = !source || record.folder === source || record.folder?.startsWith(source+'/');
    if (!inSource && record.folder !== target) return [record];
    const key = libraryMediaKey(media);
    if (collectedAtTarget.has(key)) return [];
    collectedAtTarget.add(key);
    return [{...record,folder:target,collection:true,updatedAt:now}];
  });
  localStorage.setItem(CUSTOM_ASSET_STORAGE_KEY,JSON.stringify([...remaining,...changes.values()]));
  window.dispatchEvent(new Event('beike:custom_assets_updated'));
}
