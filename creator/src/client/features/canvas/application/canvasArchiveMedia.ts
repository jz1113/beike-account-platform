import { dataUrlToBlob } from '@client/shared/media/downloadMedia';
import { compilerSettings, studioEdgeSources, studioNodeKind, studioNodeMedia } from '../model/studioConnections';
import type { CanvasProject, StudioScene } from '../model/types';

export interface CanvasArchiveAsset { id: string; blob: Blob }

const mediaKey = /^(?:content|thumbnail|.*url|referenceAudioUrls|.*images|.*videos|.*image|.*video|files|references)$/i;
const assetKey = /assetids?$/i;
const mediaAddress = /^(?:https?:\/\/|blob:|data:(?:image|video|audio)\/|local-asset:\/\/|\/storage\/|\/api\/assets\/storage\/)/i;

/** Rebuild display references from this project's retained files before mounting the renderer. */
export async function restoreStudioCachedMedia(value: unknown, hasAsset: (id: string) => boolean | Promise<boolean>, useLegacyEntryIds = false): Promise<unknown> {
  if (Array.isArray(value)) return Promise.all(value.map(item=>restoreStudioCachedMedia(item,hasAsset,useLegacyEntryIds)));
  if (!value || typeof value!=='object') return value;
  const object:Record<string,unknown>=Object.create(null);
  const children:Promise<void>[]=[];
  for(const [key,item] of Object.entries(value)){
    object[key]=item;
    if(item && typeof item==='object')children.push(restoreStudioCachedMedia(item,hasAsset,useLegacyEntryIds).then(result=>{object[key]=result;}));
  }
  if(children.length)await Promise.all(children);
  if (/^(text-node|prompt|note|text|label)$/.test(String(object.type || ''))) return object;
  const settings=object.settings as Record<string,unknown> | undefined;
  const needsRecovery=(field:string)=>typeof object[field]==='string' && (!object[field] || object[field].startsWith('blob:'));
  async function recover(fields:string[],ids:unknown[],missingContent=false) {
    if (!missingContent && !fields.some(needsRecovery)) return;
    for (const id of ids) {
      if (typeof id!=='string' || !id || !await hasAsset(id)) continue;
      const ref=`local-asset://${encodeURIComponent(id)}`;
      for (const field of fields) if (needsRecovery(field)) object[field]=ref;
      if (missingContent) object.content=ref;
      break;
    }
  }
  await recover(['content','url','originalUrl','fullUrl','imageUrl','videoUrl','audioUrl','_blobUrl'],
    [object.assetId,object._contentAssetId,object._localCacheAssetId,object._assetId,
      settings?._localCacheAssetId,settings?._contentAssetId,settings?._assetId, useLegacyEntryIds ? object.id : undefined],
    !object.content && /^(input-image|gen-image|gen-video|video-input|preview|gen-speech|gen-music)$/.test(String(object.type)));
  await recover(['selectedPreviewImage'],[object._selectedImageAssetId]);
  await recover(['selectedPreviewVideo'],[object._selectedVideoAssetId]);
  // A video's poster belongs to its own image cache, never to the video's cache ID.
  await recover(['thumbnailUrl','videoPosterUrl','_canvasDisplayPreviewUrl'],
    [object.previewAssetId,object._thumbnailAssetId,settings?._thumbnailAssetId]);
  return object;
}

/** Visit media fields, including every version/recipe, without treating prompts as downloads. */
export async function mapCanvasMedia(value: unknown, map: (url: string) => Promise<string>, key = ''): Promise<unknown> {
  if (typeof value === 'string') return mediaKey.test(key) && mediaAddress.test(value) ? map(value) : value;
  if (Array.isArray(value)) return Promise.all(value.map(item => mapCanvasMedia(item, map, key)));
  if (!value || typeof value !== 'object') return value;
  const result: Record<string, unknown> = Object.create(null);
  const textNode = /^(text-node|prompt|note|text|label)$/.test(String((value as {type?:unknown}).type || ''));
  for (const [field, item] of Object.entries(value)) {
    if (typeof item === 'string') result[field] = !(textNode && field === 'content') && mediaKey.test(field) && mediaAddress.test(item) ? await map(item) : item;
    else result[field] = item && typeof item === 'object' && !(textNode && field === 'content') ? await mapCanvasMedia(item, map, field) : item;
  }
  return result;
}

export function assetIds(value: unknown, result = new Set<string>(), key = ''): Set<string> {
  if (typeof value === 'string' && assetKey.test(key) && value) result.add(value);
  else if (Array.isArray(value)) value.forEach(item => assetIds(item, result, key));
  else if (value && typeof value === 'object') Object.entries(value).forEach(([field, item]) => assetIds(item, result, field));
  return result;
}

export function preserveStoryboardSources(original: CanvasProject, archived: CanvasProject) {
  for (const [before, after] of [[original.studioScene, archived.studioScene],
    [original.nativeCommerce?.legacyScene, archived.nativeCommerce?.legacyScene]]) {
    if (!before || !after) continue;
    const sourceNodes = new Map(before.nodes.map(node => [node.id, node]));
    const archivedNodes = new Map(after.nodes.map(node => [node.id, node]));
    for (const page of after.nodes) {
      const settings = compilerSettings(page);
      const { beikeStoryboardSourceId: sourceId, beikeStoryboardSourceKey: sourceKey } = settings;
      if (typeof sourceId !== 'string' || typeof sourceKey !== 'string' || !sourceKey) continue;
      const source = sourceNodes.get(sourceId);
      const cached = archivedNodes.get(sourceId);
      if (!source || !cached) continue;
      const media = studioNodeMedia(source);
      if (sourceKey !== (media.assetId ? `asset:${media.assetId}` : media.url)) continue;
      const local = studioNodeMedia(cached);
      if (!local.url.startsWith('local-asset://')) continue;
      const id = local.assetId ?? decodeURIComponent(local.url.slice(14));
      if (!local.assetId) cached._contentAssetId = id;
      page.settings = { ...settings, beikeStoryboardSourceKey: `asset:${id}` };
    }
  }
}

async function matchesArchivedVideo(video: Blob, original: ReadableStream<Uint8Array>): Promise<boolean> {
  const reader = original.getReader();
  let offset = 0;
  try {
    while (true) {
      const { value, done } = await reader.read();
      if (done) return offset === video.size;
      const end = offset + value.length;
      if (end > video.size) return false;
      const bytes = new Uint8Array(await video.slice(offset, end).arrayBuffer());
      if (!value.every((byte, index) => byte === bytes[index])) return false;
      offset = end;
    }
  } finally { void reader.cancel().catch(() => {}); }
}

function retireDuplicateStoryboardPages(scene: StudioScene, assets: ReadonlyMap<string, Blob>) {
  const nodes = new Map(scene.nodes.map(node => [node.id, node]));
  const destinations = new Map<string, Set<string>>();
  for (const edge of scene.connections) {
    const destination = JSON.stringify([edge.to, edge.inputType || 'default']);
    for (const id of studioEdgeSources(edge, scene)) {
      const targets = destinations.get(id) ?? new Set<string>();
      targets.add(destination);
      destinations.set(id, targets);
    }
  }
  const confirmed = new Map<string, Set<string>>();
  const duplicates: { page: StudioScene['nodes'][number]; signature: string }[] = [];
  for (const page of scene.nodes) {
    const settings = compilerSettings(page);
    const { beikeStoryboardSourceId: sourceId, beikeStoryboardSourceKey: key, beikeStoryboardPageIndex: index,
      beikeStoryboardFrameCount: count, beikeStoryboardInterval: interval } = settings;
    if (settings.beikeStoryboardActive === false || settings.beikeStoryboardFacesMasked !== true || page.missingMedia ||
        typeof sourceId !== 'string' || typeof key !== 'string' || !key ||
        typeof index !== 'number' || !Number.isInteger(index) || index < 0 ||
        typeof count !== 'number' || !Number.isInteger(count) || count <= 0 ||
        typeof interval !== 'number' || !Number.isFinite(interval) || interval <= 0) continue;
    const source = nodes.get(sourceId);
    if (!source || studioNodeKind(source) !== 'video' || source.missingMedia) continue;
    const { url, assetId } = studioNodeMedia(source);
    if (!url.startsWith('local-asset://') || !/^video\//i.test(assets.get(decodeURIComponent(url.slice(14)))?.type ?? '')) continue;
    const image = studioNodeMedia(page).url;
    if (!image.startsWith('local-asset://') || !/^image\//i.test(assets.get(decodeURIComponent(image.slice(14)))?.type ?? '')) continue;
    const signature = JSON.stringify([sourceId, index, count, interval, image]);
    if (key === (assetId ? `asset:${assetId}` : url)) {
      const targets = confirmed.get(signature) ?? new Set<string>();
      for (const destination of destinations.get(page.id) ?? []) targets.add(destination);
      confirmed.set(signature, targets);
    } else {
      duplicates.push({ page, signature });
    }
  }
  // Keep unique pages and connections. Only retire copies of the same archived image and frame range.
  for (const { page, signature } of duplicates) {
    const targets = confirmed.get(signature);
    if (targets && [...(destinations.get(page.id) ?? [])].every(destination => targets.has(destination))) {
      page.settings = { ...compilerSettings(page), beikeStoryboardActive: false };
    }
  }
}

/** Old ZIPs converted media URLs into new cache IDs but left the storyboard's original key. */
export async function restoreLegacyStoryboardSources(project: CanvasProject, assets: CanvasArchiveAsset[]) {
  if (!assets.length) return;
  const files = new Map(assets.map(({ id, blob }) => [id, blob]));
  const videos = new Map([...files].filter(([, blob]) => /^video\//i.test(blob.type)));
  if (!videos.size) return;
  let timeout: AbortSignal | undefined;
  const compare = async (video: Blob, key: string): Promise<boolean> => {
    try {
      const cachedId = key.startsWith('asset:') ? key.slice(6)
        : key.startsWith('local-asset://') ? decodeURIComponent(key.slice(14)) : '';
      let original = videos.get(cachedId);
      if (key.startsWith('data:video/') && key.length <= Math.ceil(video.size / 3) * 4 + 128 && /^data:video\/[^,]+;base64,/i.test(key)) {
        original = dataUrlToBlob(key);
      }
      if (original) return original === video || (original.size === video.size && await matchesArchivedVideo(video, original.stream()));
      if (typeof location === 'undefined' || !/^(?:\/storage\/|https?:\/\/)/.test(key)) return false;
      const url = new URL(key, location.origin);
      const path = decodeURIComponent(url.pathname);
      if (url.origin !== location.origin || url.username || url.password || !path.startsWith('/storage/') ||
          path.includes('\\') || path.split('/').some(part => part === '.' || part === '..')) return false;
      timeout ??= AbortSignal.timeout(8000);
      if (timeout.aborted) return false;
      const response = await fetch(url.href, { cache: 'no-store', redirect: 'error', signal: timeout });
      const length = response.headers.get('content-length');
      if (response.ok && response.body && /^(video\/|application\/octet-stream\b)/i.test(response.headers.get('content-type') || '') &&
          (length === null || Number(length) === video.size)) return await matchesArchivedVideo(video, response.body);
      void response.body?.cancel().catch(() => {});
    } catch { /* Verification is optional when the earlier file is no longer available. */ }
    return false;
  };
  const checks = new Map<string, Map<string, boolean>>();
  for (const scene of [project.studioScene, project.nativeCommerce?.legacyScene]) {
    if (!scene) continue;
    const nodes = new Map(scene.nodes.map(node => [node.id, node]));
    for (const page of scene.nodes) {
      const settings = compilerSettings(page);
      const { beikeStoryboardSourceId: sourceId, beikeStoryboardSourceKey: key } = settings;
      if (settings.beikeStoryboardActive === false || settings.beikeStoryboardFacesMasked !== true ||
          typeof sourceId !== 'string' || typeof key !== 'string' || !key) continue;
      const source = nodes.get(sourceId);
      if (!source || studioNodeKind(source) !== 'video') continue;
      const media = studioNodeMedia(source);
      if (!media.url.startsWith('local-asset://') || key === (media.assetId ? `asset:${media.assetId}` : media.url)) continue;
      const id = decodeURIComponent(media.url.slice(14));
      const video = videos.get(id);
      if (!video) continue;
      let compared = checks.get(id);
      if (!compared) checks.set(id, compared = new Map());
      const match = compared.get(key) ?? await compare(video, key);
      compared.set(key, match);
      if (!match) continue;
      // An old video-input can be the original clip. Keep it editable as source media.
      if (source.type === 'video-input') {
        source.type = 'input-image';
        source.settings = { ...compilerSettings(source), mediaType: 'video' };
      }
      source._contentAssetId = id;
      if (source.type === 'preview') source._selectedVideoAssetId = id;
      page.settings = { ...settings, beikeStoryboardSourceKey: `asset:${id}` };
    }
    retireDuplicateStoryboardPages(scene, files);
  }
}
