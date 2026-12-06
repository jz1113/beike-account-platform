import { describeServiceError, LocalizedServiceError } from '@client/shared/i18n/serviceError';
import { uniqueCanvasProjectTitle } from "../model/canvasProjectList";
import { openDB } from 'idb';
import { apiFetch } from '@client/shared/api/apiClient';
import { fetchMediaBlob } from '@client/shared/media/downloadMedia';
import { buildCanvasArchive, completeCanvasArchive } from '@client/features/canvas/application/canvasArchive';
import type { CanvasArchive, CanvasArchiveProgress } from '@client/features/canvas/application/canvasArchive';
import { mapCanvasMedia, restoreStudioCachedMedia } from '@client/features/canvas/application/canvasArchiveMedia';
import { studioNodeMedia } from "../model/studioConnections";
import type { CanvasProject, StudioScene } from '@client/features/canvas/model/types';
import { canvasAssetDatabase, canvasProjectStorage, hasCanvasReadFailure, hasCanvasSaveFailure, normalizeCanvasProjects, serializeCanvasProject } from '@client/features/canvas/store/canvasProjectDefaults';
import { saveCanvasProjects, useCanvasStore } from '@client/features/canvas/store/useCanvasStore';

export async function openCloudDraft(id: string, signal: AbortSignal): Promise<string> {
  if (!/^[0-9a-f-]{36}$/.test(id)) throw new Error('画布草稿链接无效');
  const response = await apiFetch(`/api/canvas/drafts/${id}`, { signal, cache: 'no-store' });
  if (!response.ok) throw new LocalizedServiceError(describeServiceError({ status: response.status }, 'app.draftError'));
  const { project } = (await response.json()) as { project: CanvasProject };
  if (!project?.id.startsWith(`cloud-canvas-${id}-r`) || !project.studioScene) throw new Error('线上草稿格式无效');
  signal.throwIfAborted();
  await saveCanvasProjects();
  signal.throwIfAborted();
  if (!useCanvasStore.getState().projects.some(item => item.id === project.id)) {
    useCanvasStore.setState(state => ({ projects: [project, ...state.projects] }));
    await saveCanvasProjects();
  }
  signal.throwIfAborted();
  return project.id;
}

async function openCanvasAssets(projectId: string) {
  if (typeof indexedDB === 'undefined') return undefined;
  const name = canvasAssetDatabase(projectId);
  try {
    if (typeof indexedDB.databases === 'function') {
      const databases = await indexedDB.databases();
      if (!databases.some(item => item.name === name)) return undefined;
    }
    return await openDB(name);
  } catch {
    return undefined;
  }
}

export async function readCanvasAsset(projectId: string, id: string): Promise<Blob | undefined> {
  const db = await openCanvasAssets(projectId);
  try { return db?.objectStoreNames.contains('assets') ? (await db.get('assets', id))?.blob as Blob | undefined : undefined; }
  finally { db?.close(); }
}

export async function exportCanvasProject(project: CanvasProject, progress: CanvasArchiveProgress): Promise<Blob> {
  let cache:ReturnType<typeof openCanvasAssets> | undefined;
  const durable = serializeCanvasProject(project);
  const archiveTarget = durable.studioScene ? { ...durable, nodes: [], edges: undefined } : durable;
  try {
    return await buildCanvasArchive(archiveTarget, async id => {
      const db=await (cache ??= openCanvasAssets(project.id));
      return db?.objectStoreNames.contains('assets') ? (await db.get('assets',id))?.blob : undefined;
    }, fetchMediaBlob, progress);
  } finally { (await cache)?.close(); }
}

/** Publish the restored project only after both its files and its project record have been saved. */
export async function restoreCanvasArchive(archive: CanvasArchive, progress: CanvasArchiveProgress): Promise<CanvasProject> {
  if (hasCanvasReadFailure() || !useCanvasStore.persist.hasHydrated()) {
    throw new LocalizedServiceError({ key: 'canvasNodes.archive.readProjectsFirst' });
  }
  progress({ key: 'canvasNodes.archive.restoring' });
  const completed = await completeCanvasArchive(archive,fetchMediaBlob);
  const [normalized] = normalizeCanvasProjects([completed.project]);
  if (!normalized) throw new LocalizedServiceError({ key: 'canvasNodes.archive.noProject' });
  archive.project = normalized;
  archive.assets = completed.assets;
  const { project, assets } = archive;
  progress({ key: 'canvasNodes.archive.savingAssets' });
  if (assets.length) {
    const db = await openDB(canvasAssetDatabase(project.id), 1, { upgrade(database) {
      const store = database.createObjectStore('assets', {keyPath:'id'});
      store.createIndex('remoteUrl','remoteUrl'); store.createIndex('cachedAt','cachedAt');
    } });
    try {
      const tx = db.transaction('assets','readwrite');
      try {
        for (const asset of assets) await tx.store.put({ id:asset.id, blob:asset.blob, mimeType:asset.blob.type,
          size:asset.blob.size, cachedAt:Date.now(), cacheSubdir:'local' });
        await tx.done;
      } catch (error) {
        try { tx.abort(); } catch { /* A failed request may already have aborted its transaction. */ }
        await tx.done.catch(()=>{}); throw error;
      }
    } finally { db.close(); }
  }
  progress({ key: 'canvasNodes.archive.savingProject' });
  // Store actions replace the projects array. If an update arrives while the shared
  // persistence queue is writing, save a fresh merge before publishing the import.
  // No await may separate the final comparison from setState.
  while (true) {
    const {projects:before,activeProjectId} = useCanvasStore.getState();
    project.title = uniqueCanvasProjectTitle(project.title, before, project.id);
    const projects = [project,...before.filter(item=>item.id!==project.id)];
    await canvasProjectStorage.setItem('beike_canvas_projects_store', {
      state:{projects,activeProjectId},version:0,
    });
    if (hasCanvasSaveFailure()) throw new LocalizedServiceError({ key: 'canvasNodes.archive.restoreSaveFailed' });
    const latest = useCanvasStore.getState();
    if (latest.projects !== before || latest.activeProjectId !== activeProjectId) continue;
    useCanvasStore.setState({projects});
    return project;
  }
}

/** Blob URLs are valid only while the canvas is open. Persist cache references instead. */
export async function hydrateCanvasScene(projectId: string, scene?: StudioScene) {
  const urls = new Map<string, Promise<string>>();
  const created = new Set<string>();
  const reverse = new Map<string, string>();
  const assetIds = new Map<string,string>();
  const mediaKinds = new Map<string,string>();
  const missing = new Set<string>();
  const blobs = new Map<string,Promise<Blob | undefined>>();
  let cache:ReturnType<typeof openCanvasAssets> | undefined;
  const readAsset = (id:string) => {
    let pending=blobs.get(id);
    if (!pending) {
      pending=(async()=>{
        const db=await (cache ??= openCanvasAssets(projectId));
        return db?.objectStoreNames.contains('assets') ? (await db.get('assets',id))?.blob as Blob | undefined : undefined;
      })();
      blobs.set(id,pending);
    }
    return pending;
  };
  try {
    const recovered=await restoreStudioCachedMedia(scene,async id=>Boolean((await readAsset(id).catch(() => undefined))?.size));
    const hydrated = await mapCanvasMedia(recovered, async ref => {
      const local=ref.startsWith('local-asset://');
      if (!local && !/^data:(image|video|audio)\//i.test(ref)) return ref;
      let pending = urls.get(ref);
      if (!pending) {
        pending = (async () => {
          const id=local?decodeURIComponent(ref.slice(14)):`inline-${crypto.randomUUID()}`;
          const blob = local ? await readAsset(id) : await (await fetch(ref)).blob();
          if (!blob?.size) throw new Error('项目的本机素材无法读取，请重试打开或从备份恢复');
          const url = URL.createObjectURL(blob); created.add(url); reverse.set(url,ref);
          assetIds.set(url,id);
          const kind=/^(image|video|audio)\//i.exec(blob.type)?.[1]?.toLowerCase();
          if(kind)mediaKinds.set(url,kind);
          return url;
        })();
        urls.set(ref,pending);
      }
      return pending.catch(() => { missing.add(ref); return ref; });
    }) as StudioScene | undefined;
    // Legacy upload nodes can retain the default image kind after receiving a video.
    // Hydration has the actual file MIME; keep every renderer/preview on that kind.
    for(const node of hydrated?.nodes || []) {
      const { url: media, assetId: savedAssetId } = studioNodeMedia(node);
      if (missing.has(media) || media.startsWith('local-asset://')) node.missingMedia = true;
      else if (mediaKinds.has(media)) node.missingMedia = undefined;
      if(!['input-image','video-input','preview'].includes(node.type))continue;
      const kind=mediaKinds.get(String(node.content || ''));
      const settings=node.settings as Record<string,unknown>|undefined;
      const assetId=assetIds.get(String(node.content||''));
      if(kind==='video'&&assetId&&!savedAssetId&&node.type!=='preview')node._contentAssetId=assetId;
      if(!kind || kind==='image' && !settings?.mediaType && !node.previewType)continue;
      if(settings?.mediaType!==kind)node.settings={...settings,mediaType:kind};
      if(node.previewType && node.previewType!==kind)node.previewType=kind;
    }
    function serialize(value: unknown): unknown {
      if (typeof value === 'string') return reverse.get(value) || value;
      if (Array.isArray(value)) return value.map(serialize);
      if (!value || typeof value !== 'object') return value;
      return Object.fromEntries(Object.entries(value).map(([key,item])=>[key,serialize(item)]));
    }
    return { scene:hydrated, assetRefs:[...assetIds], serialize:<T>(value:T)=>serialize(value) as T,
      dispose:()=>{for (const url of created) URL.revokeObjectURL(url);} };
  } catch (error) { for (const url of created) URL.revokeObjectURL(url); throw error; }
  finally { (await cache?.catch(() => undefined))?.close(); }
}
