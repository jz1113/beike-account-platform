import { compilerSettings, sortStudioMediaReferences, studioIncomingReferences, studioNodeMedia } from "./studioConnections";
import type { StudioScene } from '@client/features/canvas/model/types';

type StudioNode = StudioScene['nodes'][number];

export interface ReferenceItem {
  id?: string;
  nodeId?: string;
  sourceNodeId?: string;
  sourceNode?: { id?: string };
  url?: string;
  imgSrc?: string;
  mediaType?: string;
  type?: string;
  position1Based?: number | string;
}

export function remapStudioPromptReferences(
  prompt: string,
  before: ReadonlyArray<ReferenceItem | string>,
  after: ReadonlyArray<ReferenceItem | string>,
): string {
  const baseIdentity = (item: ReferenceItem | string) =>
    typeof item === 'string'
      ? item
      : item?.id || item?.nodeId || item?.sourceNodeId || item?.sourceNode?.id || item?.url || item?.imgSrc || '';

  const duplicated = new Set<string>();
  for (const items of [before, after]) {
    const seen = new Set<string>();
    for (const item of items) {
      const key = baseIdentity(item);
      if (seen.has(key)) duplicated.add(key);
      seen.add(key);
    }
  }
  const identity = (item: ReferenceItem | string) => {
    const key = baseIdentity(item);
    const url = typeof item === 'string' ? item : item?.url || item?.imgSrc;
    return duplicated.has(key) && url ? `${key}\u0000${url}` : key;
  };
  const kind = (item: ReferenceItem | string) => {
    if (typeof item === 'string') return 'image';
    const type = item?.mediaType || item?.type;
    return type === 'text-node' ? 'text' : type;
  };
  const position = (item: ReferenceItem | string, index: number) =>
    Number(String((typeof item === 'string' ? undefined : item?.position1Based) || index + 1).replace('text:', ''));
  const labels: Record<string, string> = {
    图片: 'image',
    视频: 'video',
    音频: 'audio',
    文本: 'text',
    img: 'image',
  };

  return String(prompt || '').replace(
    /@(图片|视频|音频|文本|img)?(\d+)/gi,
    (token, rawLabel: string | undefined, numStr: string) => {
      const label = rawLabel?.toLowerCase();
      const targetNum = Number(numStr);
      const oldIndex = before.findIndex(
        (item, index) =>
          position(item, index) === targetNum &&
          (label === '文本' ? kind(item) === 'text' : kind(item) !== 'text'),
      );
      if (oldIndex < 0) return token;
      const old = before[oldIndex];
      const key = identity(old);
      if (!key || (label && kind(old) && labels[label] !== kind(old))) return token;
      const nextIndex = after.findIndex((item) => identity(item) === key);
      if (nextIndex < 0) return '';
      return `@${label || ''}${position(after[nextIndex], nextIndex)}`;
    },
  );
}

export function reconcileStudioReferenceChanges(
  previous: StudioScene | undefined,
  scene: StudioScene,
): StudioScene {
  if (!previous) return scene;
  const oldNodes = new Map(previous.nodes.map(node => [node.id, node]));
  const newNodes = new Map(scene.nodes.map(node => [node.id, node]));
  const oldRefs = studioIncomingReferences(previous, true);
  const newRefs = studioIncomingReferences(scene, true);
  const collectRefs = (byId: Map<string, StudioNode>, ids: Set<string> | undefined, target: StudioNode): ReferenceItem[] => {
    const media: ReferenceItem[] = [];
    const texts: ReferenceItem[] = [];
    for (const id of ids ?? []) {
      const node = byId.get(id);
      if (!node) continue;
      if (node.type === 'text-node' || node.type === 'novel-input') {
        texts.push({ nodeId: id, mediaType: 'text' });
        continue;
      }
      const nSettings = (node.settings as Record<string, unknown>) || {};
      const type =
        node.type === 'gen-video' || node.type === 'video-input'
          ? 'video'
          : node.type === 'gen-speech' || node.type === 'gen-music'
            ? 'audio'
            : String(nSettings.mediaType || node.previewType || 'image');
      media.push({ nodeId: id, mediaType: type, url: studioNodeMedia(node).url });
    }
    const settings = (target.settings as Record<string, unknown>) || {};
    const refImages = Array.isArray(settings.referenceImages) ? (settings.referenceImages as string[]) : [];
    for (const url of refImages) {
      if (!media.some((item) => item.url === url)) media.push({ id: url, mediaType: 'image', url });
    }
    if (!settings.beikeExplicitVideoFrames) sortStudioMediaReferences(media, settings, item => item.url);
    return [
      ...media.map((item, index) => ({ ...item, position1Based: index + 1 })),
      ...texts.map((item, index) => ({ ...item, position1Based: `text:${index + 1}` })),
    ];
  };

  let changed = false;
  const nodes = scene.nodes.map((node) => {
    const old = oldNodes.get(node.id);
    if (!old || !['gen-image', 'gen-video', 'text-node'].includes(node.type)) return node;
    const before = collectRefs(oldNodes, oldRefs.get(old.id), old);
    const after = collectRefs(newNodes, newRefs.get(node.id), node);
    const curSettings = compilerSettings(node);
    const editedWardrobe=curSettings.beikeWardrobeStage==='analysis'&&['product','person'].some(role=>{
      const id=node.id.replace(/-analysis$/,`-${role}`);
      const previousNode=oldNodes.get(id),currentNode=newNodes.get(id);
      if(!previousNode||!currentNode)return false;
      const a=studioNodeMedia(previousNode),b=studioNodeMedia(currentNode);
      if(a.assetId&&b.assetId)return a.assetId!==b.assetId;
      return a.url!==b.url&&!/^(blob:|local-asset:)/.test(a.url)&&!/^(blob:|local-asset:)/.test(b.url);
    });
    if(editedWardrobe) {
      changed=true;
      node={...node,settings:{...curSettings,beikeWardrobeScriptUpdatedAt:Math.max(Date.now(),Number(curSettings._chatCompletedAt||0)+1)}};
    }
    const fingerprint = (items: ReferenceItem[]) =>
      JSON.stringify(items.map((item) => [item.id || item.nodeId || item.url, item.position1Based, item.mediaType]));
    if (fingerprint(before) === fingerprint(after)) return node;
    const isDraft = node.type === 'text-node';
    const oldSettings = (old.settings as Record<string, unknown>) || {};
    const nextSettings = compilerSettings(node);
    const oldPrompt = isDraft ? String(oldSettings.textNodeDraftPrompt || '') : String(old.prompt || '');
    const curPrompt = isDraft ? String(nextSettings.textNodeDraftPrompt || '') : String(node.prompt || '');
    if (curPrompt !== oldPrompt) return node;
    const next = remapStudioPromptReferences(curPrompt, before, after);
    if (next === curPrompt) return node;
    changed = true;
    return isDraft
      ? { ...node, settings: { ...nextSettings, textNodeDraftPrompt: next } }
      : { ...node, prompt: next };
  });
  return changed ? { ...scene, nodes } : scene;
}
