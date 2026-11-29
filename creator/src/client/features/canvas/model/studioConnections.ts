import { LocalizedServiceError } from '@client/shared/i18n/serviceError';
import type { StudioScene } from '@client/features/canvas/model/types';

type Node = StudioScene['nodes'][number];
type Edge = StudioScene['connections'][number];
export type StudioConnectionChange = { kind:'add'|'reconnect'; from:string; to:string; id?:string } | {kind:'remove';id:string};
const settingsOf = (node:Node) => node.settings as Record<string,unknown> || {};
const text = (value:unknown) => typeof value==='string'?value.trim():'';
export const compilerSettings = settingsOf;
export const studioNodeLabel = (node:Node) => text(node.nodeName) || node.type || node.id;

export function isWardrobeVideoReference(source:Node,video:Node) {
  const prefix=video.id.replace(/-video$/,'');
  const settings=compilerSettings(source);
  return studioNodeKind(source)==='image' && !settings.beikeStoryboardSourceId && !settings.beikeArchivedOpeningReference &&
    !['product','person','keyframe','background'].some(role=>source.id===prefix+'-'+role);
}

export function sortStudioMediaReferences<T>(refs: T[], settings: unknown, urlOf: (ref: T) => string | undefined): T[] {
  const options = settings as Record<string, unknown> | undefined;
  const order = options?.inputItemOrder || options?.inputImageOrder;
  if (!Array.isArray(order)) return refs;
  const positions = new Map(order.filter((url): url is string => typeof url === 'string').map((url, index) => [url, index]));
  return refs.sort((a, b) => (positions.get(urlOf(a) ?? '') ?? Infinity) - (positions.get(urlOf(b) ?? '') ?? Infinity));
}

type Reference = {nodeId:string;type:string};
type EditorReference = {nodeId:string;mediaType:string;position1Based:number|string};

/** Bind workflow roles to source nodes, then number them in the caller's actual order. */
export function studioStoryboardRoles(scene:StudioScene,targetId:string,refs:ReadonlyArray<EditorReference>) {
 const target=scene.nodes.find(n=>n.id===targetId);
 if(!target)return [];
 const settings=compilerSettings(target),sourceId=settings.beikeStoryboardSceneSourceId;
 if(typeof sourceId!=='string'||(target.type!=='text-node'||!settings.beikeTextResultRequired)&&(target.type!=='gen-image'||!settings.beikeOmniReferenceImage))return [];
 const prefix=sourceId.replace(/-source$/,'');
 const nodes=new Map(scene.nodes.map(n=>[n.id,n]));
 return refs.flatMap(({nodeId,mediaType,position1Based})=>{
  const source=nodes.get(nodeId);
  if(!source)return [];
  const s=compilerSettings(source);
  const label=mediaType==='image'?'图片':mediaType==='video'?'视频':mediaType==='text'?'文本':'音频';
  const token=`@${label}${String(position1Based).replace(/^text:/,'')}`;
  let role:string;
  if(nodeId===sourceId&&mediaType==='video')role='原片视频：观察动作、镜头、节奏、可见的表情视线与声音；不采用原人物身份或原服装';
  else if(mediaType==='image'&&nodeId===prefix+'-person')role='目标人物身份和脸，以及发型与体态；仅参考稳定外观，不沿用照片表情、视线、滤镜、布光、服装或背景';
  else if(mediaType==='image'&&nodeId===prefix+'-product')role='目标服装与商品外观，包括款式、颜色与材质；不采用模特身份或背景';
  else if(mediaType==='image'&&s.beikeStoryboardSourceId===sourceId&&s.beikeStoryboardFacesMasked===true&&s.beikeStoryboardActive!==false)
   role=`原片遮脸分镜第${Number(s.beikeStoryboardPageIndex||0)+1}页；${target.type==='gen-image'?'只用开场对应格的背景、道具与光线':'用于核对各镜的动作、机位、场景、道具与光线'}，不采用原脸或原服装`;
  else if(mediaType==='text'&&target.type==='gen-image'&&nodeId===prefix+'-analysis')role='05 分镜分析：读取全片一致性与参考图制作要求，定位开场对应格';
  else return [];
  return [{token,role,nodeId}];
 });
}

export function studioStoryboardRoleBlock(scene:StudioScene,targetId:string,media:ReadonlyArray<Reference>,textIds:ReadonlyArray<string>=[]) {
 const rows=studioStoryboardRoles(scene,targetId,[
  ...media.map((ref,index)=>({nodeId:ref.nodeId,mediaType:ref.type,position1Based:index+1})),
  ...textIds.map((nodeId,index)=>({nodeId:nodeId,mediaType:'text',position1Based:`text:${index+1}`})),
 ]);
 return rows.length?`【素材职责】\n${rows.map(({token,role})=>`${token}：${role}`).join('\n')}\n【素材职责结束】`:'';
}

const imageNode=(scene:StudioScene,id:string)=>{const n=scene.nodes.find(n=>n.id===id);return n&&(n.type==='gen-image'||n.type==='input-image'&&!['video','audio'].includes(String(compilerSettings(n).mediaType)));};

/** 迁移旧画布时，把原提示词节点的图片顺序还原到关联的视频节点。 */
export function mirrorStudioCompilerConnections(scene: StudioScene) {
  let edges = [...scene.connections];
  for (const compiler of scene.nodes.filter(node => settingsOf(node).beikePromptCompiler)) {
    const videos = scene.nodes.filter(node => settingsOf(node).beikeCompilerSource === compiler.id);
    for (const video of videos) {
      const targets = new Set([compiler.id, video.id]);
      const current = edges.filter(edge => targets.has(edge.to) && imageNode(scene, edge.from));
      const sources = new Set(current.filter(edge => edge.to === compiler.id).map(edge => edge.from));
      edges = edges.filter(edge => !targets.has(edge.to) || !imageNode(scene, edge.from));
      for (const to of targets) for (const from of sources) {
        edges.push(current.find(edge => edge.from === from && edge.to === to) || { id: `${from}-shared-${to}`, from, to });
      }
    }
  }
  return edges;
}

export function restoreStudioReference(node:Node):Node {
  if(node.type!=='input-image')return node;
  const settings={...settingsOf(node)};
  if(!text(settings._canvasDisplayPreviewUrl).startsWith('blob:') && !text(settings._blobUrl).startsWith('blob:'))return node;
  for(const field of ['_canvasDisplayPreviewUrl','_blobUrl','_useCanvasPreviewDisplay','_dropPreviewPending'])delete settings[field];
  return {...node,settings};
}

export function studioNodeKind(node:Node): 'image'|'video'|'audio'|'text'|undefined {
  if (node.type==='text-node' || node.type==='video-analyze' || node.type==='script-parse') return 'text';
  if (node.type==='table-editor-node' && settingsOf(node).beikeNativeTool === true) return 'text';
  if (node.type==='rh-app' || node.type==='rh-comfy') {
    return node.videoUrl ? 'video' : settingsOf(node).audioUrl ? 'audio' : 'image';
  }
  if (node.type==='director-3d' || node.type==='global-perspective' || node.type==='jimeng-super-resolution') return 'image';
  if (node.type==='gen-image' || node.type==='image-tile' || (node.type==='video-input' && settingsOf(node).beikeNativeTool === true)) return 'image';
  if (node.type==='gen-video' || node.type==='video-input' || node.type==='motion-control') return 'video';
  if (node.type==='gen-speech' || node.type==='gen-music') return 'audio';
  if (node.type==='input-image' || node.type==='preview' || node.type==='canvas-node') {
    const kind=node.type==='preview' ? node.previewType || settingsOf(node).mediaType : settingsOf(node).mediaType || node.previewType;
    return kind==='video'||kind==='audio'?kind:'image';
  }
}

export function studioEdgeSources(edge:Edge, scene:StudioScene):string[] {
  if (Array.isArray(edge.fromGroupNodeIds) && edge.fromGroupNodeIds.length) return edge.fromGroupNodeIds as string[];
  if (typeof edge.fromGroupId !== 'string') return [edge.from];
  const group=scene.groups.find(item=>item && typeof item==='object' && (item as {id?:string}).id===edge.fromGroupId) as {nodeIds?:string[]} | undefined;
  return group?.nodeIds?.length?group.nodeIds:[edge.from];
}

export const studioVideoFrameRoles = { first: 'veo_start', last: 'veo_end' } as const;

export function studioVideoFrameRole(edge: Edge) {
  if (edge.inputType === studioVideoFrameRoles.first) return 'first';
  if (edge.inputType === studioVideoFrameRoles.last) return 'last';
}

export function studioReferenceEdges(scene: StudioScene, generationOnly: boolean) {
  const videos = new Set(scene.nodes.filter(node => node.type === 'gen-video').map(node => node.id));
  const first: Edge[] = [], last: Edge[] = [], other: Edge[] = [];
  for (const edge of scene.connections) {
    const role = videos.has(edge.to) ? studioVideoFrameRole(edge) : undefined;
    if (role === 'first') first.push(edge);
    else if (role === 'last') last.push(edge);
    else if (!generationOnly || !edge.inputType || edge.inputType === 'default') other.push(edge);
  }
  return [...first, ...last, ...other];
}

export function studioIncomingReferences(scene: StudioScene, defaultOnly = false): Map<string, Set<string>> {
  const byTarget = new Map<string, Set<string>>();
  for (const edge of studioReferenceEdges(scene, defaultOnly)) {
    const refs = byTarget.get(edge.to) ?? new Set<string>();
    for (const source of studioEdgeSources(edge, scene)) refs.add(source);
    byTarget.set(edge.to, refs);
  }
  return byTarget;
}

export function disconnectStudioReference(scene: StudioScene, from: string, to: string): StudioScene {
  let changed = false;
  const connections = scene.connections.flatMap(edge => {
    if (edge.to !== to) return [edge];
    const sources = studioEdgeSources(edge, scene);
    if (!sources.includes(from)) return [edge];
    changed = true;
    const remaining = sources.filter(id => id !== from);
    if (!remaining.length) return [];
    const next: Edge = { ...edge, from: remaining.includes(edge.from) ? edge.from : remaining[0] };
    delete next.fromGroupId;
    if (remaining.length > 1) next.fromGroupNodeIds = remaining;
    else delete next.fromGroupNodeIds;
    return [next];
  });
  return changed ? { ...scene, connections } : scene;
}

export function canConnectStudioNodes(from:Node, to:Node, edges:Edge[] = [], inputType?:string):boolean|undefined {
  if (from.id===to.id) return false;
  if (inputType === studioVideoFrameRoles.first || inputType === studioVideoFrameRoles.last) {
    if (to.type !== 'gen-video' || studioNodeKind(from) !== 'image' || edges.some(edge => edge.to === to.id && edge.inputType === inputType)) return false;
  }
  if (edges.some(edge=>edge.from===from.id&&edge.to===to.id&&(edge.inputType||'default')===(inputType||'default'))) return false;
  const downstream = new Map<string, Set<string>>();
  for (const edge of edges) {
    const sources = Array.isArray(edge.fromGroupNodeIds) ? [edge.from, ...edge.fromGroupNodeIds as string[]] : [edge.from];
    for (const source of sources) {
      const targets = downstream.get(source) ?? new Set<string>();
      targets.add(edge.to);
      downstream.set(source, targets);
    }
  }
  const seen = new Set<string>();
  const pending = [to.id];
  while (pending.length) {
    const id = pending.pop()!;
    if (id === from.id) return false;
    if (seen.has(id)) continue;
    seen.add(id);
    for (const target of downstream.get(id) ?? []) pending.push(target);
  }
  const kind=studioNodeKind(from);
  const targetSettings=settingsOf(to);
  if(targetSettings.beikeWardrobeStage==='video') {
    return !inputType || inputType==='default'
      ? kind==='text'||isWardrobeVideoReference(from,to) : false;
  }
  if(kind==='video'&&targetSettings.beikeTextResultRequired===true&&typeof targetSettings.beikeStoryboardSceneSourceId==='string')
    return from.id===targetSettings.beikeStoryboardSceneSourceId;
  if (!kind) return undefined;
  if (to.type==='gen-image') return kind==='image'||kind==='text';
  if (to.type==='gen-video' || to.type==='text-node' || to.type==='table-editor-node') return true;
  if (to.type==='script-parse') return kind==='text';
  if (to.type==='input-image') return kind==='image';
  if (to.type==='gen-3d') return kind==='image'||kind==='text';
  if (to.type==='gen-speech' || to.type==='gen-music') return kind==='text'||kind==='image'||kind==='audio';
  if (to.type==='local-save') return true;
  if (to.type==='preview' || to.type==='save') return kind!=='text';
}

export function changeStudioConnection(scene:StudioScene, change:StudioConnectionChange):StudioScene {
  if(change.kind==='remove') return {...scene,connections:scene.connections.filter(edge=>edge.id!==change.id)};
  const from=scene.nodes.find(node=>node.id===change.from),to=scene.nodes.find(node=>node.id===change.to);
  if(!from||!to)throw new LocalizedServiceError({ key: 'canvasNodes.connectionValidation.missingNode' });
  const previous=change.kind==='reconnect'?scene.connections.find(edge=>edge.id===change.id):undefined;
  if(change.kind==='reconnect'&&!previous)throw new LocalizedServiceError({ key: 'canvasNodes.connectionValidation.missingEdge' });
  const remaining=scene.connections.filter(edge=>edge!==previous);
  if(remaining.some(edge=>edge.to===to.id && studioEdgeSources(edge,scene).includes(from.id))) throw new LocalizedServiceError({ key: 'canvasNodes.connectionValidation.duplicate' });
  if(from.id===to.id)throw new LocalizedServiceError({ key: 'canvasNodes.connectionValidation.self' });
  const expanded = remaining.flatMap(edge => studioEdgeSources(edge, scene).map(source => ({ ...edge, from: source })));
  const inputType = previous && studioVideoFrameRole(previous) && to.type !== 'gen-video' ? undefined : previous?.inputType as string | undefined;
  if(canConnectStudioNodes(from,to,expanded,inputType)===false) throw new LocalizedServiceError({ key: 'canvasNodes.connectionValidation.incompatible' });
  const edge:Edge={...previous,id:previous?.id || `conn-${crypto.randomUUID()}`,from:from.id,to:to.id};
  if (inputType === undefined) delete edge.inputType;
  for(const field of ['fromGroupId','fromGroupNodeIds','toGroupId','toGroupNodeIds']) delete edge[field];
  return {...scene,connections:previous?scene.connections.map(item=>item===previous?edge:item):[...scene.connections,edge]};
}

/** Pointer and keyboard wiring use the same rules; retain untouched legacy edges. */
export function filterStudioConnections(scene:StudioScene, proposed:Edge[]):Edge[] {
  const previous=new Map(scene.connections.map(edge=>[edge.id,edge]));
  const nodes=new Map(scene.nodes.map(node=>[node.id,node]));
  const accepted=proposed.filter(edge=>{
    const old=previous.get(edge.id);
    return old?.from===edge.from && old.to===edge.to;
  });
  const ids=new Set(accepted.map(edge=>edge.id));
  for(const edge of proposed) {
    if(ids.has(edge.id))continue;
    const from=nodes.get(edge.from),to=nodes.get(edge.to);
    if(from && to && canConnectStudioNodes(from,to,accepted,edge.inputType as string|undefined)!==false){accepted.push(edge);ids.add(edge.id);}
  }
  return proposed.filter(edge=>ids.has(edge.id));
}

export function studioNodeMedia(node:Node):{url:string;assetId?:string} {
  const settings=settingsOf(node);
  if (settings.beikeNativeTool === true || node.type==='director-3d' || node.type==='global-perspective' || node.type==='jimeng-super-resolution') return { url: text(node.imageUrl) };
  if (node.type==='rh-app' || node.type==='rh-comfy') {
    const generated = settings.generatedImages as Array<{fullUrl?:string}> | undefined;
    return { url: text(node.videoUrl) || text(settings.audioUrl) || text(node.imageUrl) || text(generated?.[0]?.fullUrl) || text(node.content) };
  }
  const images=settings.generatedImages as Array<{fullUrl?:string}> | undefined;
  const versions=settings.generationVersions as Array<{content?:string;originalUrl?:string}> | undefined;
  const version=versions?.[Number(settings.activeGenerationVersionIndex)||0];
  const videoPreview=node.type==='preview' && studioNodeKind(node)==='video';
  const previewItems=(videoPreview?node.previewMjVideos:node.previewMjImages) as unknown[]|undefined;
  const preview=node.type==='preview' ? text(videoPreview?node.selectedPreviewVideo:node.selectedPreviewImage)
    ||text(previewItems?.[0]) : '';
  const url=preview||text(node.content)||text((node.type==='gen-video'||node.type==='motion-control')?node.videoUrl:node.imageUrl)||text(settings._blobUrl)
    ||text(settings.audioUrl)||text(settings.imageUrl)||text(images?.[Number(settings.selectedImageIndex)||0]?.fullUrl)
    ||text(version?.originalUrl)||text(version?.content);
  const assetId=(preview?text(videoPreview?node._selectedVideoAssetId:node._selectedImageAssetId):'')||text(node._contentAssetId)||text(settings._localCacheAssetId)||text(settings._contentAssetId)||text(settings._assetId)||text(node.assetId);
  return {url:url || (assetId?`local-asset://${encodeURIComponent(assetId)}`:''),assetId:assetId||undefined};
}
