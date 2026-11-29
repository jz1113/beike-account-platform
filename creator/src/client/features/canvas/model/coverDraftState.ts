import { usageDigest } from '@client/shared/utils/usageScope';
import type { CanvasNode } from './types';
import { batchCoverSkill, coverLayoutId, batchCoverLayouts } from "./coverLayoutRules";

export const coverWallpapers = [
  '晴日街角的玻璃店面与树影，照片质感',
  '窗边绿植与午后木桌，柔和自然色',
  '暖色室内里睡着的小动物，保留墙面留白',
  '有远山和低饱和云层的旅行照片',
  '纸质手绘小屋和植物，克制的暖色插画',
];

export function isBatchCover(settings: Record<string, unknown>) {
  return settings.beikeCoverExportRatio === '3:4' || settings.beikeCoverExportRatio === '4:3';
}

export function coverReviewState(settings: Record<string, unknown>, taskId: unknown, url: string) {
  if (isBatchCover(settings) || !taskId || !url || settings.beikeCoverReviewTaskId !== taskId) return;
  if (settings.beikeCoverReviewUrl !== url) return 'pending';
  const review = settings.beikeCoverReview as { taskId?: string; url?: string; decision?: string } | undefined;
  return review?.taskId === taskId && review.url === url &&
    (review.decision === 'approved' || review.decision === 'rejected') ? review.decision : 'pending';
}

const coverTextOperationPrefix = `cover-${batchCoverSkill?.version.replace(/\./g, '-')}-`;
export const newCoverTextOperationId = () => coverTextOperationPrefix + crypto.randomUUID();
export const isCurrentCoverTextOperation = (id: unknown) =>
  typeof id === 'string' && id.startsWith(coverTextOperationPrefix);

export type CoverDraftInputs = {
  model: string;
  sourceUrl: string;
  offset: number;
  title?: string;
  exactTitle?: string;
  ratio?: string;
  note?: string;
  used?: string[];
};

export function matchesCoverDraft(settings: Record<string, unknown>, inputs: CoverDraftInputs) {
  const draft = settings.beikeCoverDraftRequest as Partial<CoverDraftInputs> | undefined;
  // The studio adapter stores the same route without the beike:chat: prefix.
  const routeId = (value: unknown) => typeof value === 'string' ? value.replace(/^beike:chat:/, '') : '';
  return Boolean(inputs.sourceUrl && routeId(inputs.model) && draft &&
    routeId(draft.model) === routeId(inputs.model) &&
    draft.offset === inputs.offset && draft.title === inputs.title &&
    draft.exactTitle === inputs.exactTitle && draft.ratio === inputs.ratio &&
    draft.note === inputs.note &&
    JSON.stringify(draft.used ?? []) === JSON.stringify(inputs.used ?? []) &&
    draft.sourceUrl === inputs.sourceUrl && settings.beikeCoverSourceUrl === inputs.sourceUrl);
}

export function coverBatchCopyInputs(settings: Record<string, unknown>) {
  const note = typeof settings.beikeCoverBatchNote === 'string' ? settings.beikeCoverBatchNote.trim() : '';
  return {
    title: typeof settings.beikeCoverTitle === 'string' ? settings.beikeCoverTitle : undefined,
    exactTitle: typeof settings.beikeCoverTitleOverride === 'string' ? settings.beikeCoverTitleOverride : undefined,
    ratio: typeof settings.beikeCoverExportRatio === 'string' ? settings.beikeCoverExportRatio : undefined,
    ...(note ? { note } : {}),
  };
}

export function coverBatchPreflightStamp(operationId: unknown, design: string) {
  return typeof operationId === 'string' && isCurrentCoverTextOperation(operationId) && design
    ? usageDigest(JSON.stringify([operationId, design])) : undefined;
}

export function coverBatchPreflightMatches(
  settings: Record<string, unknown>, writer: Record<string, unknown>, operationId: unknown, design: string,
  sourceUrl: string, model?: string,
) {
  const stamp = settings.beikeCoverPreflight;
  const draft = writer.beikeCoverDraftRequest as Partial<CoverDraftInputs> | undefined;
  return typeof stamp === 'string' && stamp === coverBatchPreflightStamp(operationId, design) &&
    typeof draft?.offset === 'number' && typeof draft.model === 'string' &&
    matchesCoverDraft(writer, { offset: draft.offset, used: draft.used, sourceUrl, model: model ?? draft.model, ...coverBatchCopyInputs(settings) });
}

export function coverWorkflowRole(node: CanvasNode) {
  return (node.studioRaw?.settings as Record<string, unknown> | undefined)?.beikeCoverStage;
}

export function coverLinkedNodes(node: CanvasNode, nodes: readonly CanvasNode[]) {
  return (node.referenceNodeIds || []).flatMap(id => {
    const source = nodes.find(item => item.id === id);
    return source ? [source] : [];
  });
}

function coverRenderSource(nodes: readonly CanvasNode[]) {
  return nodes.find(source => source.type === 'drawing' && source.generationKind === 'image');
}

export function coverLayoutPreview(node: CanvasNode, nodes: readonly CanvasNode[]) {
  const linked = coverLinkedNodes(node, nodes);
  const render = coverRenderSource(linked);
  const renderSettings = (render?.studioRaw?.settings as Record<string, unknown> | undefined) ?? {};
  const submitted = typeof renderSettings.beikeCoverSubmittedPrompt === 'string' ? renderSettings.beikeCoverSubmittedPrompt : '';
  const writer = linked.find(source => source.studioSubType === 'cover-prompt-writer');
  const submittedLayout = coverLayoutId(submitted);
  if (render?.imageUrl || renderSettings.beikeCoverReviewUrl) {
    return { url: render?.missingMedia ? undefined : render?.imageUrl, generated: true,
      layout: render?.status === 'success' ? submittedLayout : undefined };
  }
  const layout = (render?.status === 'generating' ? submittedLayout : undefined) ?? coverLayoutId(writer?.content || '');
  const style = linked.find(source => source.type === 'image' && source.imageUrl && !source.missingMedia);
  return { url: batchCoverLayouts.find(item => item.id === layout)?.referencePath ?? style?.imageUrl, generated: false, layout };
}

export function coverComparisonInputs(node: CanvasNode, nodes: readonly CanvasNode[]) {
  const render = coverRenderSource(coverLinkedNodes(node, nodes));
  const resultUrl = render && render.status !== 'generating' && !render.missingMedia ? render.imageUrl : undefined;
  return { render, resultUrl, productUrl: resultUrl && render ? coverSubmittedProductUrl(render) : undefined };
}

export function coverSubmittedProductUrl(node: CanvasNode) {
  const settings = node.studioRaw?.settings as Record<string, unknown> | undefined;
  const submitted = settings?.beikeCoverSubmittedSourceUrl;
  if (!node.taskId || !node.imageUrl || settings?.beikeCoverReviewTaskId !== node.taskId ||
      settings.beikeCoverReviewUrl !== node.imageUrl || typeof submitted !== 'string') return;
  return submitted || undefined;
}

export function coverReviewSource(node: CanvasNode, nodes: readonly CanvasNode[]) {
  const linked = coverLinkedNodes(node, nodes);
  const comparison = linked.find(source => coverWorkflowRole(source) === 'compare');
  return comparison ? coverComparisonInputs(comparison, nodes).render : coverRenderSource(linked);
}

export function coverResultReferencePath(settings: Record<string, unknown>, prompt: string) {
  if (typeof settings.beikeCoverSubmittedReferencePath === 'string') return settings.beikeCoverSubmittedReferencePath;
  // Before the 38-image catalog, result records did not store the sample path.
  const id = coverLayoutId(prompt)?.slice(-2);
  if (!id || Number(id) < 1 || Number(id) > 30) return;
  const ext = ['19', '21', '23', '28', '29', '30'].includes(id) ? 'jpg'
    : Number(id) >= 20 ? 'png' : 'webp';
  return `/cover-layouts/v0.1.0/phone-${id}.${ext}`;
}
