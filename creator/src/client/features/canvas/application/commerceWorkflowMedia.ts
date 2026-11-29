import type { CanvasWorkflowMedia } from '@client/shared/workspace/canvasWorkspace';
import type { CanvasNode, StudioScene } from '../model/types';
import { persistCanvasMedia } from './canvasNodeFactory';
import { compilerSettings } from "../model/studioConnections";

export type CommerceMedia = { url: string; name: string; assetId?: string };

export const stripWorkflowNoteSuffix = (text: string): string =>
  text.replace(/(?:\r?\n){2}(?:本次)?补充要求：[\s\S]*$/, '').trim();

export function buildCommerceMediaPatch(node: CanvasNode, media?: CommerceMedia): {
  canvasUpdates: Partial<CanvasNode>;
  studioUpdates: Partial<StudioScene['nodes'][number]>;
  studioSettings: Record<string, unknown>;
} {
  const url = media?.url ?? '';
  const assetId = media?.assetId;
  const name = media?.name;
  const studioUpdates: Partial<StudioScene['nodes'][number]> = {
    imageUrl: url,
    content: url,
    assetId,
    _blobUrl: undefined,
    _localCacheAssetId: assetId,
    _contentAssetId: assetId,
    _assetId: assetId,
  };
  const studioSettings: Record<string, unknown> = {
    imageUrl: undefined,
    _blobUrl: undefined,
    _localCacheAssetId: assetId,
    _contentAssetId: assetId,
    _assetId: assetId,
    beikeOriginalFileName: name,
  };
  return {
    canvasUpdates: {
      type: 'image',
      imageUrl: url,
      originalFileName: name,
      missingMedia: false,
      ...(node.studioRaw ? {
        studioRaw: {
          ...node.studioRaw,
          ...studioUpdates,
          settings: { ...compilerSettings(node.studioRaw), ...studioSettings },
        },
      } : {}),
    },
    studioUpdates,
    studioSettings,
  };
}

/** 助手附件多为 data/blob 地址，写入画布节点前先转存为素材，避免工程体积膨胀。 */
export async function persistAssistantMedia(media: CanvasWorkflowMedia, signal: AbortSignal): Promise<CommerceMedia> {
  if (!/^(?:data|blob):/i.test(media.url)) return { url: media.url, name: media.name || '助手素材' };
  const blob = await (await fetch(media.url, { signal })).blob();
  const name = media.name || `assistant-${Date.now()}.${(blob.type.split('/')[1] || 'png').replace(/[^a-z0-9]/gi, '')}`;
  const uploaded = await persistCanvasMedia(new File([blob], name, { type: blob.type || 'image/png' }), 0, 0, signal);
  if (!uploaded.imageUrl) throw new Error('助手附件转存后缺少图片地址');
  return { url: uploaded.imageUrl, name, assetId: typeof uploaded.studioRaw?.assetId === 'string' ? uploaded.studioRaw.assetId : undefined };
}

/** 画布节点上已有的素材，可在助手未附图时沿用。 */
export function nodeMedia(node: CanvasNode | undefined, fallbackName: string): CommerceMedia | undefined {
  if (!node?.imageUrl || node.missingMedia) return undefined;
  return {
    url: node.imageUrl,
    name: node.originalFileName || fallbackName,
    assetId: typeof node.studioRaw?.assetId === 'string' ? node.studioRaw.assetId : undefined,
  };
}
