import { imageCapabilities } from '@shared/domain/media/imageCapabilities';
import { canonicalModelId,compareModelDisplayOrder } from '@shared/domain/models/modelCatalog';
import { inferVendorId } from '@shared/domain/models/modelSorting';
import type { CanvasNode } from './types';

function versionParts(modelId: string): number[] {
  const id = canonicalModelId(modelId).toLowerCase()
    .replace(/[-_](?:20\d{6}|\d{6})(?=[-_]|$)/g, '')
    .replace(/\d+(?:ms|s)(?=[-_]|$)/g, '');
  // Accept both Seedance 2-5 and 2.5; dates and durations are not generations.
  return id.match(/\d+(?:[._-]\d{1,2}(?!\d))*/)?.[0].split(/[._-]/).map(Number) ?? [];
}

export function sortStudioModels<T extends { modelId: string }>(
  models: readonly T[], kind?: 'voice',
): T[] {
  if (kind !== 'voice') return models.toSorted((a, b) => compareModelDisplayOrder(a.modelId, b.modelId));
  const vendors = new Map<string, Array<{ model: T; version: number[] }>>();
  for (const model of models) {
    const vendor = inferVendorId(model.modelId);
    const group = vendors.get(vendor) ?? [];
    group.push({ model, version: versionParts(model.modelId) });
    vendors.set(vendor, group);
  }
  return [...vendors.values()].flatMap(group => group.sort((a, b) => {
    for (let index = 0; index < Math.max(a.version.length, b.version.length); index++) {
      const difference = (b.version[index] ?? 0) - (a.version[index] ?? 0);
      if (difference) return difference;
    }
    return 0;
  }).map(item => item.model));
}

/** 画布引用标记按混合列表编号；生成接口按媒体类型分别编号。 */
const referenceTokens = /@(图片|视频|音频|img)?(\d+)/gi;
const explicitKind = (label:string|undefined) => label?.toLowerCase()==='img' || label==='图片' ? 'image'
  : label==='视频' ? 'video' : label==='音频' ? 'audio' : undefined;

export function assertStudioReferenceNumbers(prompt:string, refs:ReadonlyArray<{type:'image'|'video'|'audio'}>):void {
  for(const match of prompt.matchAll(referenceTokens)) {
    const ref=refs[Number(match[2])-1],kind=explicitKind(match[1]);
    if(!ref || kind && ref.type!==kind)
      throw new Error(`提示词引用 ${match[0]} 的素材已移除或类型不匹配，请重新引用后提交`);
  }
}

export function normalizeStudioReferenceNumbers(prompt:string, refs:ReadonlyArray<{type:'image'|'video'|'audio'}>):string {
  return prompt.replace(referenceTokens, (token, label:string|undefined, number:string) => {
    const position=Number(number)-1,ref=refs[position],kind=explicitKind(label);
    if (!ref || kind && ref.type!==kind) return token;
    const index=refs.slice(0,position+1).filter(item=>item.type===ref.type).length;
    return `@${ref.type==='image'?'图片':ref.type==='video'?'视频':'音频'}${index}`;
  });
}

/** Connected text is embedded with the same numbered source header as the editor. */
export function assertStudioTextReferences(prompt:string):void {
  const headers=[...prompt.matchAll(/【@文本(\d+)(?: · [^】]*)?】/g)];
  const available=new Set(headers.filter((match,index)=>
    prompt.slice(match.index!+match[0].length,headers[index+1]?.index).trim()).map(match=>Number(match[1])));
  for(const match of prompt.matchAll(/@文本(\d+)/g)) {
    if(!available.has(Number(match[1])))throw new Error(`提示词引用 ${match[0]} 的文本未连接或内容为空，请重新引用后提交`);
  }
}

export function supportsCoverStyleReference(modelId: string) {
  return (imageCapabilities(modelId).maxReferenceImages ?? 2) >= 2;
}

export function usesStudioDrawingRunner(settings: Record<string, unknown> | undefined): boolean {
  return Boolean(settings && (settings.beikeVideoWorkflow || settings.beikeStoryboardKeyframe ||
    settings.beikeOmniReferenceImage || settings.beikeReferencePreparationRole || settings.beikeCompilerSource ||
    settings.beikeOperation || settings.beikeRequiredInputs));
}

export interface StudioRequest {
  taskId: string;
  canvasInputKey?: string;
  operation?: string;
  model: string;
  prompt: string;
  photographyPrompt?: string;
  refs: Array<string | {type:'image' | 'video' | 'audio'; url:string}>;
  requiresCoverStyleReference?: boolean;
  imageQuality?: string;
  imageBackgroundMode?: NonNullable<CanvasNode['drawing']>['backgroundMode'];
  imageSize?: string;
  ratio?: string;
  duration?: number;
  resolution?: string;
  videoMode?: string;
  optimizePrompt?: boolean;
  scriptOnly?: boolean;
  videoWorkflow?: 'w3-copy';
  audio?: boolean;
}
