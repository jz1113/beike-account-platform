import type JSZip from 'jszip';
import { LocalizedServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { cloneCanvasProject } from "../model/canvasProjectList";
import type { CanvasProject, StudioScene } from "../model/types";
import {
  assetIds,
  mapCanvasMedia,
  preserveStoryboardSources,
  restoreLegacyStoryboardSources,
  restoreStudioCachedMedia,
  type CanvasArchiveAsset,
} from './canvasArchiveMedia';

export const canvasArchiveLimit = 500 * 1024 * 1024;
export interface CanvasArchive { project: CanvasProject; assets: CanvasArchiveAsset[] }
export type CanvasArchiveProgress = (message: ServiceMessage) => void;

export async function buildCanvasArchive(project: CanvasProject, readAsset: (id: string) => Promise<Blob | undefined>,
  fetchMedia: (url: string) => Promise<Blob>, progress: CanvasArchiveProgress = () => {}): Promise<Blob> {
  validateProject(project);
  const { default: Zip } = await import('jszip');
  const zip = new Zip();
  const assets: Record<string, { fileName: string; mimeType: string; size: number }> = Object.create(null);
  const urls = new Map<string, Promise<string>>();
  let bytes = 0;
  async function add(id: string, blob: Blob) {
    if (assets[id]) return;
    if (!blob.size || !/^(image|video|audio)\//.test(blob.type)) throw new LocalizedServiceError({ key: 'canvasNodes.archive.invalidMedia' });
    bytes += blob.size;
    if (bytes > canvasArchiveLimit) throw new LocalizedServiceError({ key: 'canvasNodes.archive.mediaLimit' });
    const fileName = `assets/${Object.keys(assets).length}.bin`;
    assets[id] = { fileName, mimeType: blob.type, size: blob.size };
    zip.file(fileName, await blob.arrayBuffer());
    progress({ key: 'canvasNodes.archive.packed', params: { count: Object.keys(assets).length } });
  }
  for (const id of assetIds(project)) {
    const blob = await readAsset(id);
    if (blob) await add(id, blob);
  }
  const recovered = await restoreStudioCachedMedia(project, id => Object.hasOwn(assets, id), true);
  const packed = await mapCanvasMedia(recovered, url => {
    let pending = urls.get(url);
    if (!pending) {
      pending = (async () => {
        const local = url.startsWith('local-asset://');
        const id = local ? decodeURIComponent(url.slice(14)) : `archive-${crypto.randomUUID()}`;
        if (!assets[id]) {
          const blob = local ? await readAsset(id) : await fetchMedia(url);
          if (!blob) throw new LocalizedServiceError({ key: 'canvasNodes.archive.missingLocalMedia' });
          await add(id, blob);
        }
        return `local-asset://${encodeURIComponent(id)}`;
      })();
      urls.set(url, pending);
    }
    return pending;
  }) as CanvasProject;
  preserveStoryboardSources(project, packed);
  zip.file('project.json', JSON.stringify(packed));
  zip.file('manifest.json', JSON.stringify({ format: 'beike-canvas', version: 1, assets }));
  progress({ key: 'canvasNodes.archive.packing' });
  const blob = await zip.generateAsync({ type: 'blob', compression: 'STORE' });
  if (blob.size > canvasArchiveLimit) throw new LocalizedServiceError({ key: 'canvasNodes.archive.archiveLimit' });
  return blob;
}

function validateNativeProject(raw: Record<string,unknown>): CanvasProject {
  if(typeof raw.id!=='string' || !raw.id || typeof raw.title!=='string' || !Array.isArray(raw.nodes))
    throw new LocalizedServiceError({ key: 'canvasNodes.archive.legacyFormat' });
  const nodes=raw.nodes as CanvasProject['nodes'];
  const types=new Set(['image','video','audio','file','drawing','prompt','note','group','frame','compare','save','preview']);
  const ids=new Set<string>();
  for(const node of nodes){
    if(!node || typeof node.id!=='string' || !node.id || ids.has(node.id) || !types.has(node.type)
      || ![node.x,node.y,node.width,node.height].every(Number.isFinite) || node.width<=0 || node.height<=0)
      throw new LocalizedServiceError({ key: 'canvasNodes.archive.legacyNodes' });
    ids.add(node.id);
  }
  for(const node of nodes) if(node.referenceNodeIds!==undefined && (!Array.isArray(node.referenceNodeIds)
    || node.referenceNodeIds.some(id=>!ids.has(id)))) throw new LocalizedServiceError({ key: 'canvasNodes.archive.legacyReferences' });
  if(raw.edges!==undefined && !Array.isArray(raw.edges)) throw new LocalizedServiceError({ key: 'canvasNodes.archive.legacyEdges' });
  const edges=(raw.edges || []) as NonNullable<CanvasProject['edges']>, edgeIds=new Set<string>();
  for(const edge of edges){
    if(!edge || typeof edge.id!=='string' || !edge.id || edgeIds.has(edge.id) || !ids.has(edge.sourceNodeId) || !ids.has(edge.targetNodeId))
      throw new LocalizedServiceError({ key: 'canvasNodes.archive.legacyEdges' });
    edgeIds.add(edge.id);
  }
  const viewport=raw.viewport as CanvasProject['viewport'];
  if(viewport!==undefined && (!viewport || ![viewport.x,viewport.y,viewport.zoom].every(Number.isFinite) || viewport.zoom<0.1 || viewport.zoom>2.5))
    throw new LocalizedServiceError({ key: 'canvasNodes.archive.legacyViewport' });
  return {...raw,nodes,edges,viewport:viewport ?? (nodes.length ? undefined : {x:0,y:0,zoom:1})} as unknown as CanvasProject;
}

function validateProject(value: unknown): CanvasProject {
  if (!value || typeof value !== 'object') throw new LocalizedServiceError({ key: 'canvasNodes.archive.invalidFormat' });
  const raw = value as Record<string, unknown>;
  const legacy = !raw.studioScene && Array.isArray(raw.connections);
  if(!raw.studioScene && !legacy){
    const source=validateNativeProject(raw);
    const title=source.title.trim().slice(0,40) || '恢复的画布';
    const project=cloneCanvasProject(source,`canvas-proj-${crypto.randomUUID()}`);
    project.title=title;
    return project;
  }
  const scene = (legacy ? { nodes: raw.nodes, connections: raw.connections, groups: raw.groups || [],
    textBoxes: raw.canvasTextBoxes || [], strokes: raw.canvasDoodleStrokes || [], view: raw.view || {x:0,y:0,zoom:1} } : raw.studioScene) as StudioScene | undefined;
  if (!scene || !Array.isArray(scene.nodes) || !Array.isArray(scene.connections)
    || !Array.isArray(scene.groups) || !Array.isArray(scene.textBoxes) || !Array.isArray(scene.strokes)
    || !scene.view || ![scene.view.x, scene.view.y, scene.view.zoom].every(Number.isFinite) || scene.view.zoom <= 0) {
    throw new LocalizedServiceError({ key: 'canvasNodes.archive.incompleteProject' });
  }
  const ids = new Set<string>();
  for (const node of scene.nodes) {
    if (!node || typeof node.id !== 'string' || !node.id || typeof node.type !== 'string' || ids.has(node.id)) throw new LocalizedServiceError({ key: 'canvasNodes.archive.invalidNodes' });
    ids.add(node.id);
  }
  const edges = new Set<string>();
  for (const edge of scene.connections) {
    if (!edge || typeof edge.id !== 'string' || !edge.id || edges.has(edge.id) || !ids.has(edge.from) || !ids.has(edge.to)) throw new LocalizedServiceError({ key: 'canvasNodes.archive.invalidEdges' });
    edges.add(edge.id);
  }
  const title = String(raw.title || raw.projectName || '恢复的画布').trim().slice(0,40) || '恢复的画布';
  const source: CanvasProject = { id:String(raw.id || 'archive'), title, createdAt:0, updatedAt:0,
    // The editor rebuilds these projections from Studio's authoritative graph.
    nodes:[],
    thumbnail:typeof raw.thumbnail==='string'?raw.thumbnail:undefined,studioScene:scene,
    ...(raw.retiredCoverNodesMigrated === true && { retiredCoverNodesMigrated: true }),
    poster: raw.poster && typeof raw.poster === 'object' && [1, 2].includes(Number((raw.poster as Record<string, unknown>).version)) ? { version: Number((raw.poster as Record<string, unknown>).version) as 1 | 2,
      hiddenOutputIds: Array.isArray((raw.poster as Record<string, unknown>).hiddenOutputIds) ? (raw.poster as { hiddenOutputIds: unknown[] }).hiddenOutputIds.filter((id): id is string => typeof id === 'string') : undefined } : undefined,
    nativeCommerce: raw.nativeCommerce && typeof raw.nativeCommerce === 'object' && ['sales','workshop','poster'].includes(String((raw.nativeCommerce as Record<string, unknown>).kind)) ? { kind: (raw.nativeCommerce as { kind: 'sales' | 'workshop' | 'poster' }).kind, version: 1,
      ...((raw.nativeCommerce as Record<string, unknown>).coverFlowNodes === true ? { coverFlowNodes: true } : {}),
      legacyScene: (raw.nativeCommerce as Record<string, unknown>).legacyScene ? validateProject({ nodes: [], studioScene: (raw.nativeCommerce as Record<string, unknown>).legacyScene }).studioScene : undefined } : undefined,
    sales: raw.sales && typeof raw.sales === 'object' && !Array.isArray(raw.sales) ? { draft: (raw.sales as Record<string, unknown>).draft,
      hiddenOutputIds: Array.isArray((raw.sales as Record<string, unknown>).hiddenOutputIds) ? (raw.sales as { hiddenOutputIds: unknown[] }).hiddenOutputIds.filter((id): id is string => typeof id === 'string') : undefined } : undefined,
    workshop: raw.workshop && typeof raw.workshop === 'object' ? {
      batchId: typeof (raw.workshop as Record<string, unknown>).batchId === 'string' ? (raw.workshop as { batchId: string }).batchId : undefined,
      sourceBatchId: typeof (raw.workshop as Record<string, unknown>).sourceBatchId === 'string' ? (raw.workshop as { sourceBatchId: string }).sourceBatchId : undefined,
      hiddenOutputIds: Array.isArray((raw.workshop as Record<string, unknown>).hiddenOutputIds) ? ((raw.workshop as { hiddenOutputIds: unknown[] }).hiddenOutputIds).filter((id): id is string => typeof id === 'string') : undefined,
    } : undefined };
  const project = cloneCanvasProject(source, `canvas-proj-${crypto.randomUUID()}`);
  project.title = title;
  return project;
}

const crcTable = Uint32Array.from({ length: 256 }, (_, index) => {
  let crc = index;
  for (let bit = 0; bit < 8; bit++) crc = (crc >>> 1) ^ (crc & 1 ? 0xedb88320 : 0);
  return crc;
});

function readZipEntry(entry: JSZip.JSZipObject, limit: number, mimeType?: string): Promise<Blob> {
  // JSZip's browser stream is available in the runtime but omitted from its type declarations.
  interface ZipStream {
    on(event: 'data', callback: (chunk: Uint8Array) => void): ZipStream;
    on(event: 'error', callback: (error: Error) => void): ZipStream;
    on(event: 'end', callback: () => void): ZipStream;
    resume(): void;
    pause(): void;
  }
  const source = entry as JSZip.JSZipObject & {
    internalStream(type: 'uint8array'): ZipStream;
    _data: { uncompressedSize: number; crc32: number };
  };
  if (!source._data || !Number.isSafeInteger(source._data.uncompressedSize) || source._data.uncompressedSize < 0 ||
      source._data.uncompressedSize > limit) throw new LocalizedServiceError({ key: 'canvasNodes.archive.mediaLimit' });
  return new Promise((resolve, reject) => {
    const stream = source.internalStream('uint8array');
    const chunks: Uint8Array<ArrayBuffer>[] = [];
    let size = 0, crc = -1;
    stream.on('data', chunk => {
      size += chunk.byteLength;
      if (size > limit || size > source._data.uncompressedSize) {
        stream.pause();
        reject(new LocalizedServiceError({ key: 'canvasNodes.archive.invalidUncompressedSize' }));
        return;
      }
      for (const byte of chunk) crc = (crc >>> 8) ^ crcTable[(crc ^ byte) & 0xff];
      chunks.push(new Uint8Array(chunk));
    }).on('error', reject).on('end', () => {
      if ((crc ^ -1) !== source._data.crc32 || size !== source._data.uncompressedSize) {
        reject(new LocalizedServiceError({ key: 'canvasNodes.archive.crcInvalid' }));
        return;
      }
      resolve(new Blob(chunks, { type: mimeType }));
    }).resume();
  });
}

async function parseCanvasArchive(file: Blob, progress: CanvasArchiveProgress): Promise<CanvasArchive> {
  if (!file.size || file.size > canvasArchiveLimit) throw new LocalizedServiceError({ key: 'canvasNodes.archive.invalidFileSize' });
  const bytes = await file.arrayBuffer();
  const signature = new Uint8Array(bytes,0,Math.min(2,bytes.byteLength));
  let project: CanvasProject;
  const assets: CanvasArchiveAsset[] = [];
  if (signature[0] === 80 && signature[1] === 75) {
    progress({ key: 'canvasNodes.archive.validating' });
    const { default: Zip } = await import('jszip');
    const zip = await Zip.loadAsync(bytes);
    const json = zip.file('project.json');
    if (!json) throw new LocalizedServiceError({ key: 'canvasNodes.archive.missingManifest' });
    const projectFile = await readZipEntry(json, canvasArchiveLimit);
    let remaining = canvasArchiveLimit - projectFile.size;
    project = validateProject(JSON.parse(await projectFile.text()));
    const manifest = zip.file('manifest.json');
    const manifestFile = manifest ? await readZipEntry(manifest, remaining) : undefined;
    remaining -= manifestFile?.size ?? 0;
    const metadata = manifestFile ? JSON.parse(await manifestFile.text()) : {};
    if (metadata.format === 'beike-canvas' && metadata.version !== 1) throw new LocalizedServiceError({ key: 'canvasNodes.archive.version' });
    for (const [id, raw] of Object.entries(metadata.assets || {})) {
      const item = raw as {fileName?: string; mimeType?: string; size?: number};
      const entry = item && typeof item.fileName === 'string' && zip.file(item.fileName);
      if (!entry || !/^(image|video|audio)\//.test(item.mimeType || '')) throw new LocalizedServiceError({ key: 'canvasNodes.archive.invalidAsset' });
      const blob = await readZipEntry(entry, remaining, item.mimeType);
      remaining -= blob.size;
      if (!blob.size || (typeof item.size === 'number' && item.size !== blob.size)) throw new LocalizedServiceError({ key: 'canvasNodes.archive.incompleteAsset' });
      assets.push({ id, blob });
      progress({ key: 'canvasNodes.archive.validated', params: { count: assets.length } });
    }
  } else {
    project = validateProject(JSON.parse(new TextDecoder().decode(bytes)));
  }
  const ids = new Set(assets.map(asset => asset.id));
  const recovered = await restoreStudioCachedMedia(project, id => ids.has(id), true) as CanvasProject;
  preserveStoryboardSources(project, recovered);
  project = recovered;
  await mapCanvasMedia(project, async url => {
    if (url.startsWith('blob:')) throw new LocalizedServiceError({ key: 'canvasNodes.archive.expiredAsset' });
    if (url.startsWith('local-asset://') && !ids.has(decodeURIComponent(url.slice(14)))) throw new LocalizedServiceError({ key: 'canvasNodes.archive.missingBackupAssets' });
    return url;
  });
  await restoreLegacyStoryboardSources(project, assets);
  return { project, assets };
}

export async function readCanvasArchive(file: Blob, progress: CanvasArchiveProgress = () => {}): Promise<CanvasArchive> {
  try { return await parseCanvasArchive(file,progress); }
  catch (error) {
    if (error instanceof SyntaxError) throw new LocalizedServiceError({ key: 'canvasNodes.archive.parseFailed' });
    if (error instanceof Error && !(error instanceof LocalizedServiceError) && /corrupt|end of data|end of central|zip file|CRC32|unsupported compression/i.test(error.message)) {
      throw new LocalizedServiceError({ key: 'canvasNodes.archive.corrupt' });
    }
    throw error;
  }
}

async function nativeArchiveMedia(project: CanvasProject, assets: CanvasArchiveAsset[]): Promise<CanvasArchive> {
  // The native editor consumes URLs directly. Inline media survives refresh and works
  // in previews, downloads, copied nodes and references without temporary blob URLs.
  const blobs=new Map(assets.map(asset=>[asset.id,asset.blob]));
  const urls=new Map<string,Promise<string>>();
  const restored=await mapCanvasMedia(project,ref=>{
    if(!ref.startsWith('local-asset://')) return Promise.resolve(ref);
    let url=urls.get(ref);
    if(!url){
      url=(async()=>{
        const blob=blobs.get(decodeURIComponent(ref.slice(14)));
        if(!blob)throw new LocalizedServiceError({ key: 'canvasNodes.archive.missingBackupAssets' });
        const bytes=new Uint8Array(await blob.arrayBuffer()),parts:string[]=[];
        for(let offset=0;offset<bytes.length;offset+=24576)parts.push(btoa(String.fromCharCode(...bytes.subarray(offset,offset+24576))));
        return `data:${blob.type};base64,${parts.join('')}`;
      })();
      urls.set(ref,url);
    }
    return url;
  }) as CanvasProject;
  return {project:restored,assets:[]};
}

/** Older JSON exports may contain URLs. Cache them before reporting a successful recovery. */
export async function completeCanvasArchive(archive: CanvasArchive, fetchMedia: (url:string)=>Promise<Blob>): Promise<CanvasArchive> {
  const added: CanvasArchiveAsset[] = [];
  const pending = new Map<string,Promise<string>>();
  let bytes = archive.assets.reduce((sum,asset)=>sum+asset.blob.size,0);
  const project = await mapCanvasMedia(archive.project,url=>{
    if (url.startsWith('local-asset://')) return Promise.resolve(url);
    let task=pending.get(url);
    if (!task) {
      task=(async()=>{
        const blob=await fetchMedia(url);
        if (!blob.size || !/^(image|video|audio)\//.test(blob.type)) throw new LocalizedServiceError({ key: 'canvasNodes.archive.restoreMediaFailed' });
        bytes+=blob.size;
        if (bytes>canvasArchiveLimit) throw new LocalizedServiceError({ key: 'canvasNodes.archive.mediaLimit' });
        const id=`archive-${crypto.randomUUID()}`;
        added.push({id,blob});return `local-asset://${id}`;
      })();
      pending.set(url,task);
    }
    return task;
  }) as CanvasProject;
  preserveStoryboardSources(archive.project, project);
  const assets=[...archive.assets,...added];
  return project.studioScene ? {project,assets} : nativeArchiveMedia(project,assets);
}
