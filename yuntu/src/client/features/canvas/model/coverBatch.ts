import type { CanvasWorkflowStatus } from '@client/shared/workspace/canvasWorkspace';
import { coverBatchFileName } from './coverBatchExport';
import { coverBatchPreflightMatches } from './coverDraftState';
import { coverLayoutId } from './coverLayoutRules';
import type { StudioScene } from './types';

export { coverBatchFileName } from './coverBatchExport';

export { batchCoverSkill, batchCoverLayouts, coverEarbudDockingRule, coverLayoutOptions, coverLayoutCandidates, coverLayoutInstructions, coverLayoutId, coverSquareSafeArea, coverLayoutImageInput } from "./coverLayoutRules";

export type { CoverLayoutSelection } from "./coverLayoutRules";

export { isBatchCover, coverReviewState, newCoverTextOperationId, isCurrentCoverTextOperation, matchesCoverDraft, coverBatchCopyInputs, coverBatchPreflightStamp, coverBatchPreflightMatches, coverWorkflowRole, coverLinkedNodes, coverLayoutPreview, coverComparisonInputs, coverSubmittedProductUrl, coverReviewSource, coverResultReferencePath } from "./coverDraftState";

export type { CoverDraftInputs } from "./coverDraftState";

export { normalizeBatchCoverPrompt, coverPromptFormat, coverBatchPromptFormat, coverBatchTitlePrompt, formatCoverSkillReply, validateCoverPromptFormat } from "./coverPromptFormatting";

export const coverSizes = { '3:4': [720, 960], '4:3': [960, 720] } as const;
type Ratio = keyof typeof coverSizes;

export function coverBatchGenerationRatio(ratio: Ratio) {
  return ratio === '4:3' ? '1:1' : '3:4';
}

export type CoverBatch = {
  name: string;
  ids: string[];
  runId?: string;
  textModel?: string;
  imageModel?: string;
  note?: string;
};

export type CoverBatchRowInput = {
  title: string;
  url: string;
  ratio: Ratio;
  fileName?: string;
  assetId?: string;
};

export type CoverBatchCompletedItem = {
  row: number;
  id: string;
  title: string;
  url: string;
  sourceUrl?: string;
  ratio: Ratio;
  layout?: string;
};

export function getCoverBatch(node?: StudioScene['nodes'][number]): CoverBatch | undefined {
  const batch = (node?.settings as Record<string, unknown> | undefined)?.beikeCoverBatch as CoverBatch | undefined;
  return Array.isArray(batch?.ids) && batch.ids.length ? batch : undefined;
}

const coverBatchRowId = /^cover-[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}-\d+-(?:ref|render)$/i;
const coverBatchSaveId = /^cover-[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}-save$/i;

/** 批量节点在后台执行，保持隐藏以免污染画布主视图。 */
export function hideCoverBatchNodes(scene: StudioScene): StudioScene {
  let changed = false;
  const nodes = scene.nodes.map(node => {
    const settings = (node.settings as Record<string, unknown> | undefined) ?? {};
    const batchWriter = node.type === 'text-node' && settings.beikeBatchCoverWriter === true && node.id.endsWith('-render-writer');
    const batchSave = node.type === 'local-save' && coverBatchSaveId.test(node.id);
    if (settings.beikeLayerHidden === true || (!batchWriter && !batchSave && !coverBatchRowId.test(node.id))) return node;
    changed = true;
    return { ...node, settings: { ...settings, beikeLayerHidden: true } };
  });
  return changed ? { ...scene, nodes } : scene;
}

/**
 * 将导入的封面批次构建为隐藏的 ref / writer / render 节点组，挂载到商品素材节点上。
 * 提示词始终经由每行的 cover-prompt-writer 技能节点（beikeBatchCoverWriter）生成，助手不直接写提示词。
 */
export function appendCoverBatchNodes(
  scene: StudioScene,
  sourceId: string,
  name: string,
  rows: readonly CoverBatchRowInput[],
  options: { runId: string; textModel: string; imageModel: string; note?: string },
): { scene: StudioScene; batch: CoverBatch } {
  if (!rows.length) throw new Error('封面批次不能为空');
  const sourceNode = scene.nodes.find(node => node.id === sourceId);
  if (!sourceNode) throw new Error('未找到商品素材节点');

  const prevBatch = getCoverBatch(sourceNode);
  const removableIds = new Set<string>();
  if (prevBatch) {
    const prevIds = prevBatch.ids.flatMap(id => [id, `${id}-writer`, id.replace(/-render$/, '-ref')]);
    const busy = prevIds.some(id => scene.nodes.find(item => item.id === id)?.isGenerating);
    if (!busy) prevIds.forEach(id => removableIds.add(id));
  }

  const batchKey = `cover-${crypto.randomUUID()}`;
  const note = options.note?.trim() || undefined;
  const addedNodes: StudioScene['nodes'] = [];
  const addedConnections: StudioScene['connections'] = [];
  const renderIds: string[] = [];

  rows.forEach((row, index) => {
    const rowNo = index + 1;
    const refId = `${batchKey}-${rowNo}-ref`;
    const renderId = `${batchKey}-${rowNo}-render`;
    const writerId = `${renderId}-writer`;
    const cleanTitle = row.title.trim() || `封面 ${rowNo}`;
    const fileStem = (row.fileName || coverBatchFileName(cleanTitle).replace(/\.png$/i, '')).trim() || `封面_${rowNo}`;
    renderIds.push(renderId);

    addedNodes.push(
      {
        id: refId,
        type: 'input-image',
        nodeName: `批次素材 ${rowNo}`,
        x: 80,
        y: 980 + index * 20,
        width: 260,
        height: 220,
        imageUrl: row.url,
        content: row.url,
        ...(row.assetId ? {
          assetId: row.assetId,
          _localCacheAssetId: row.assetId,
          _contentAssetId: row.assetId,
          _assetId: row.assetId,
        } : {}),
        settings: {
          mediaType: 'image',
          beikeOriginalFileName: fileStem,
          beikeLayerHidden: true,
          ...(row.assetId ? {
            _localCacheAssetId: row.assetId,
            _contentAssetId: row.assetId,
            _assetId: row.assetId,
          } : {}),
        },
      },
      {
        id: writerId,
        type: 'text-node',
        nodeName: `批次提示词 ${rowNo}`,
        x: 500,
        y: 980 + index * 20,
        width: 320,
        height: 240,
        prompt: '',
        settings: {
          beikeBatchCoverWriter: true,
          beikeTextResultRequired: true,
          textNodeChatModel: options.textModel,
          beikeCoverRotationOffset: index,
          beikeCoverUsedLayouts: [],
          beikeLayerHidden: true,
        },
      },
      {
        id: renderId,
        type: 'gen-image',
        nodeName: cleanTitle.slice(0, 80),
        x: 920,
        y: 980 + index * 20,
        width: 320,
        height: 280,
        prompt: '按上游设计生成一张完整封面，精确呈现已确认标题，保持商品外观。',
        settings: {
          model: options.imageModel,
          ratio: coverBatchGenerationRatio(row.ratio),
          batchCount: 1,
          beikeRequiredInputs: [refId, writerId],
          beikeCoverExportRatio: row.ratio,
          beikeCoverTitle: cleanTitle,
          ...(note ? { beikeCoverBatchNote: note } : {}),
          beikeOriginalFileName: fileStem,
          beikeLayerHidden: true,
        },
      },
    );

    addedConnections.push(
      { id: `${refId}:${writerId}`, from: refId, to: writerId },
      { id: `${refId}:${renderId}`, from: refId, to: renderId },
      { id: `${writerId}:${renderId}`, from: writerId, to: renderId },
    );
  });

  const batch: CoverBatch = {
    name: name.trim().slice(0, 200) || '封面批次',
    ids: renderIds,
    runId: options.runId,
    textModel: options.textModel,
    imageModel: options.imageModel,
    ...(note ? { note } : {}),
  };

  const keptNodes = scene.nodes
    .filter(node => !removableIds.has(node.id))
    .map(node => node.id === sourceId
      ? { ...node, settings: { ...((node.settings as Record<string, unknown>) || {}), beikeCoverBatch: batch } }
      : node);
  const keptConnections = scene.connections.filter(conn => !removableIds.has(conn.from) && !removableIds.has(conn.to));

  return {
    scene: hideCoverBatchNodes({
      ...scene,
      nodes: [...keptNodes, ...addedNodes],
      connections: [...keptConnections, ...addedConnections],
    }),
    batch,
  };
}

/** 汇总当前画布上挂载的封面批次状态与逐行详情（供工作流快照与 inspect_canvas_workflow 查询）。 */
export function summarizeCoverBatch(
  scene: StudioScene | undefined,
  sourceId: string | undefined,
  activeBatchRunning = false,
): {
  batch: NonNullable<CanvasWorkflowStatus['batch']>;
  batchRows: NonNullable<CanvasWorkflowStatus['batchRows']>;
  previewUrls: string[];
  completedItems: CoverBatchCompletedItem[];
  rawBatch: CoverBatch;
} | undefined {
  if (!scene || !sourceId) return undefined;
  const source = scene.nodes.find(node => node.id === sourceId);
  const rawBatch = getCoverBatch(source);
  if (!rawBatch) return undefined;

  const completedItems: CoverBatchCompletedItem[] = [];
  const batchRows: NonNullable<CanvasWorkflowStatus['batchRows']> = rawBatch.ids.slice(0, 500).map((renderId, index) => {
    const rowNo = index + 1;
    const render = scene.nodes.find(node => node.id === renderId);
    const writer = scene.nodes.find(node => node.id === `${renderId}-writer`);
    const ref = scene.nodes.find(node => node.id === renderId.replace(/-render$/, '-ref'));
    const renderSettings = (render?.settings as Record<string, unknown> | undefined) ?? {};
    const writerSettings = (writer?.settings as Record<string, unknown> | undefined) ?? {};
    const ratio: Ratio = renderSettings.beikeCoverExportRatio === '4:3' ? '4:3' : '3:4';
    const title = String(renderSettings.beikeCoverTitle || render?.nodeName || `封面 ${rowNo}`).trim().slice(0, 200) || `封面 ${rowNo}`;
    const rawImageUrl = typeof render?.imageUrl === 'string' && render.imageUrl.trim() ? render.imageUrl.trim() : undefined;
    const rawContent = typeof render?.content === 'string' && /^(?:https?:\/\/|\/storage\/|data:image\/|blob:)/i.test(render.content)
      ? render.content
      : undefined;
    const resultUrl = render && !render.isGenerating && !render.missingMedia ? (rawImageUrl || rawContent) : undefined;
    const refImageUrl = typeof ref?.imageUrl === 'string' && ref.imageUrl.trim() ? ref.imageUrl.trim() : undefined;
    const sourceUrl = refImageUrl || (typeof ref?.content === 'string' && ref.content.trim() ? ref.content.trim() : undefined);
    const design = typeof writerSettings.textNodeDisplayText === 'string' ? writerSettings.textNodeDisplayText.trim() : '';
    const preflightOk = Boolean(
      sourceUrl &&
      design &&
      coverBatchPreflightMatches(renderSettings, writerSettings, writer?.beikeTextOperationId, design, sourceUrl, rawBatch.textModel),
    );
    const analyzing = Boolean(writer?.isGenerating || writerSettings.textNodeIsAnalyzing || render?.isGenerating);
    const errorText = String(render?.errorMsg || renderSettings.error || writer?.errorMsg || writerSettings.beikeTextRunError || '').trim();
    const layout = (typeof writerSettings.beikeBatchCoverLayout === 'string' && writerSettings.beikeBatchCoverLayout) || coverLayoutId(design);

    let status: NonNullable<CanvasWorkflowStatus['batchRows']>[number]['status'] = 'pending';
    if (analyzing) {
      status = 'generating';
    } else if (resultUrl && !errorText) {
      status = 'completed';
      completedItems.push({ row: rowNo, id: renderId, title, url: resultUrl, sourceUrl, ratio, layout });
    } else if (errorText) {
      status = 'failed';
    } else if (preflightOk) {
      status = 'preflighted';
    }

    return {
      row: rowNo,
      title,
      ratio,
      status,
      ...(layout ? { layout: layout.slice(0, 32) } : {}),
      ...(errorText ? { error: errorText.slice(0, 300) } : {}),
    };
  });

  const total = batchRows.length;
  const completed = batchRows.filter(item => item.status === 'completed').length;
  const failed = batchRows.filter(item => item.status === 'failed').length;
  const preflighted = batchRows.filter(item => item.status === 'preflighted' || item.status === 'completed').length;
  const running = activeBatchRunning || batchRows.some(item => item.status === 'generating');

  return {
    batch: {
      name: rawBatch.name.slice(0, 200) || '封面批次',
      total,
      completed,
      failed,
      preflighted,
      running,
    },
    batchRows,
    previewUrls: completedItems.slice(0, 6).map(item => item.url),
    completedItems,
    rawBatch,
  };
}
