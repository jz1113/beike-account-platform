import type { CanvasWorkflowRequest, CanvasWorkflowRun } from '@client/shared/workspace/canvasWorkspace';
import {
  appendCoverBatchNodes, coverBatchPreflightMatches, coverBatchPreflightStamp,
  coverLayoutId, getCoverBatch, summarizeCoverBatch, type CoverBatchRowInput,
} from '../model/coverBatch';
import type { StudioScene } from '../model/types';
import { saveCanvasProjects, useCanvasStore } from '../store/useCanvasStore';
import { persistCanvasMedia } from './canvasNodeFactory';
import { compilerSettings, studioNodeMedia } from "../model/studioConnections";
import { selectStudioModelFor } from './studioHostRuntime';
import { syncStudioPreviews } from './studioPreview';
import type { StudioTaskCommands } from './studioTaskState';

type BatchSummary = NonNullable<ReturnType<typeof summarizeCoverBatch>>;
type BatchStage = NonNullable<CanvasWorkflowRequest['stage']>;
type ReportProgress = (run: Partial<CanvasWorkflowRun>) => void;
type BatchRun = {
  sourceId: string;
  stage: BatchStage;
  liveCommands: StudioTaskCommands;
  imageModelKey: string;
  report: ReportProgress;
  signal: AbortSignal;
};

function batchCounters(summary: BatchSummary) {
  return {
    batchTotal: summary.batch.total,
    batchDone: summary.batch.completed,
    batchFailed: summary.batch.failed,
    previewUrls: summary.previewUrls,
    canDownloadZip: summary.completedItems.length > 0,
  };
}

export function coverBatchProgress(scene: StudioScene, sourceId: string) {
  const summary = summarizeCoverBatch(scene, sourceId, false);
  return summary ? batchCounters(summary) : {};
}

async function runPool<T>(
  items: readonly T[],
  concurrency: number,
  signal: AbortSignal,
  worker: (item: T, index: number) => Promise<void>,
) {
  let cursor = 0;
  const count = Math.min(Math.max(1, concurrency), items.length);
  await Promise.all(
    Array.from({ length: count }, async () => {
      while (!signal.aborted) {
        const index = cursor++;
        if (index >= items.length) return;
        await worker(items[index], index);
      }
    }),
  );
  signal.throwIfAborted();
}

async function importRows(
  staged: NonNullable<CanvasWorkflowRequest['stagedBatch']>,
  folderRatio: CanvasWorkflowRequest['folderRatio'],
  { report, signal }: BatchRun,
): Promise<CoverBatchRowInput[]> {
  if (staged.sourceKind === 'spreadsheet') {
    if (!staged.rows?.length) throw new Error('表格中没有有效的封面行');
    return staged.rows.map(({ title, url, ratio }) => ({ title, url, ratio }));
  }
  const files = staged.files ?? [];
  if (!files.length) throw new Error('文件夹中没有可导入的商品图片');
  const ratio = folderRatio ?? (staged.ratioMode === '4:3' ? '4:3' : '3:4');
  const uploaded: Array<CoverBatchRowInput | undefined> = new Array(files.length);
  let doneUpload = 0;
  report({
    stage: 'queued',
    stepLabel: `正在上传商品图片 (0/${files.length})`,
    batchTotal: files.length,
    batchDone: 0,
    batchFailed: 0,
  });
  await runPool(files, 4, signal, async (file, index) => {
    const stem = file.name.replace(/\.[^.]+$/, '').trim() || `商品 ${index + 1}`;
    const persisted = await persistCanvasMedia(file, 0, 0, signal);
    if (!persisted.imageUrl) throw new Error(`图片「${file.name}」上传后缺少有效地址`);
    uploaded[index] = {
      title: stem,
      fileName: stem,
      url: persisted.imageUrl,
      ratio,
      assetId: typeof persisted.studioRaw?.assetId === 'string' ? persisted.studioRaw.assetId : undefined,
    };
    doneUpload += 1;
    report({
      stage: 'queued',
      stepLabel: `正在上传商品图片 (${doneUpload}/${files.length})`,
      batchTotal: files.length,
      batchDone: 0,
      batchFailed: 0,
    });
  });
  return uploaded.filter((item): item is CoverBatchRowInput => Boolean(item));
}

function updateExistingBatch({ sourceId, stage, liveCommands, imageModelKey }: BatchRun, runId: string, textModelKey: string, requestedNote?: string) {
  const existingScene = liveCommands.read();
  const existingBatch = getCoverBatch(existingScene.nodes.find((item) => item.id === sourceId));
  if (!existingBatch) throw new Error('当前画布没有已加载的封面批次，请先拖入文件夹或表格');
  const note = requestedNote?.trim();
  const keepExistingTextModel =
    stage === 'batch_generate' &&
    !note &&
    typeof existingBatch.textModel === 'string' &&
    selectStudioModelFor('text-node', existingBatch.textModel) === existingBatch.textModel;
  const batchTextModel = keepExistingTextModel ? existingBatch.textModel! : textModelKey;
  const updatedBatch = {
    ...existingBatch,
    runId,
    textModel: batchTextModel,
    imageModel: imageModelKey,
    ...(note ? { note } : {}),
  };
  const updatedNodes = existingScene.nodes.map((node) => {
    if (node.id === sourceId) {
      return { ...node, settings: { ...compilerSettings(node), beikeCoverBatch: updatedBatch } };
    }
    if (existingBatch.ids.includes(node.id)) {
      const settings = compilerSettings(node);
      const wNode = existingScene.nodes.find((item) => item.id === `${node.id}-writer`);
      const wSettings = wNode ? compilerSettings(wNode) : {};
      const hasErr = Boolean(node.errorMsg || settings.error || wNode?.errorMsg || wSettings.beikeTextRunError);
      const isCompletedRow = Boolean(studioNodeMedia(node).url && !hasErr);
      if (isCompletedRow) return node;
      const applyNote = Boolean(note && (stage !== 'batch_retry_failed' || hasErr));
      return {
        ...node,
        settings: {
          ...settings,
          model: imageModelKey,
          ...(applyNote ? { beikeCoverBatchNote: note } : {}),
        },
      };
    }
    return node;
  });
  return { scene: { ...existingScene, nodes: updatedNodes }, batchTextModel };
}

function requireCoverBatch(liveCommands: StudioTaskCommands, sourceId: string, active = true) {
  const summary = summarizeCoverBatch(liveCommands.read(), sourceId, active);
  if (!summary) throw new Error('封面批次初始化失败');
  return summary;
}

function resetFailedRows({ liveCommands }: BatchRun, initialSummary: BatchSummary, batchTextModel: string) {
  const scene = liveCommands.read();
  for (const renderId of initialSummary.rawBatch.ids) {
    const rNode = scene.nodes.find((item) => item.id === renderId);
    const wNode = scene.nodes.find((item) => item.id === `${renderId}-writer`);
    const refNode = scene.nodes.find((item) => item.id === renderId.replace(/-render$/, '-ref'));
    if (!rNode || !wNode) continue;
    const rSettings = compilerSettings(rNode);
    const wSettings = compilerSettings(wNode);
    const hasError = Boolean(rNode.errorMsg || rSettings.error || wNode.errorMsg || wSettings.beikeTextRunError || wSettings.error);
    if (!hasError) continue;
    const sourceUrl = refNode && studioNodeMedia(refNode).url;
    const design = typeof wSettings.textNodeDisplayText === 'string' ? wSettings.textNodeDisplayText.trim() : '';
    const preflightValid = Boolean(
      sourceUrl &&
      design &&
      coverBatchPreflightMatches(rSettings, wSettings, wNode.beikeTextOperationId, design, sourceUrl, batchTextModel),
    );
    liveCommands.update(renderId, undefined, { errorMsg: '', settings: { error: undefined } });
    if (!preflightValid) {
      liveCommands.update(wNode.id, undefined, {
        errorMsg: undefined,
        settings: { error: undefined, beikeTextRunError: undefined },
      });
    }
  }
}

async function writeRowPrompt(
  { liveCommands, imageModelKey, signal }: BatchRun,
  renderId: string,
  batchIds: string[],
  batchTextModel: string,
) {
  const writerId = `${renderId}-writer`;
  const snapshot = liveCommands.read();
  const usedLayouts = batchIds
    .filter((id) => `${id}-writer` !== writerId)
    .map((id) => snapshot.nodes.find((item) => item.id === `${id}-writer`))
    .flatMap((node) => {
      const s = node ? compilerSettings(node) : undefined;
      const layout = (typeof s?.beikeBatchCoverLayout === 'string' && s.beikeBatchCoverLayout)
        || coverLayoutId(String(s?.textNodeDisplayText || ''));
      return layout ? [layout] : [];
    });
  liveCommands.update(writerId, undefined, {
    errorMsg: undefined,
    settings: {
      textNodeChatModel: batchTextModel,
      beikeCoverUsedLayouts: [...new Set(usedLayouts)],
      error: undefined,
      beikeTextRunError: undefined,
    },
  });
  liveCommands.update(renderId, undefined, { errorMsg: '', settings: { error: undefined } });
  try {
    if (!liveCommands.runText) throw new Error('画布文本节点分析接口未就绪');
    await liveCommands.runText(writerId, signal);
    const afterTextScene = liveCommands.read();
    const updatedWriter = afterTextScene.nodes.find((item) => item.id === writerId);
    const wSettings = compilerSettings(updatedWriter || { id: writerId, type: 'text-node' });
    const design = String(wSettings.textNodeDisplayText || '').trim();
    const stamp = coverBatchPreflightStamp(updatedWriter?.beikeTextOperationId, design);
    if (!stamp) throw new Error('封面提示词回执校验未通过');
    liveCommands.update(renderId, undefined, {
      errorMsg: '',
      settings: { beikeCoverPreflight: stamp, model: imageModelKey, error: undefined },
    });
    const verifiedScene = liveCommands.read();
    const verifiedRender = verifiedScene.nodes.find((item) => item.id === renderId);
    const verifiedWriter = verifiedScene.nodes.find((item) => item.id === writerId);
    const verifiedRef = verifiedScene.nodes.find((item) => item.id === renderId.replace(/-render$/, '-ref'));
    const srcUrl = verifiedRef ? studioNodeMedia(verifiedRef).url : '';
    if (
      !verifiedRender ||
      !verifiedWriter ||
      !srcUrl ||
      !coverBatchPreflightMatches(
        compilerSettings(verifiedRender),
        compilerSettings(verifiedWriter),
        verifiedWriter.beikeTextOperationId,
        design,
        srcUrl,
        batchTextModel,
      )
    ) {
      throw new Error('封面提示词预检元数据不匹配，请重试该行');
    }
  } catch (err) {
    if (signal.aborted) throw err;
    const msg = err instanceof Error ? err.message : '封面提示词撰写失败';
    liveCommands.update(renderId, undefined, { errorMsg: msg, settings: { error: msg } });
  }
}

async function preflightCoverBatch(run: BatchRun, batchTextModel: string) {
  const { liveCommands, sourceId, stage, report, signal } = run;
  const summary = requireCoverBatch(liveCommands, sourceId);
  const targets = summary.batchRows
    .filter(row => stage === 'batch_generate' ? row.status === 'pending' : row.status === 'pending' || row.status === 'failed')
    .map(row => summary.rawBatch.ids[row.row - 1])
    .filter((id): id is string => Boolean(id));
  if (!targets.length) return;
  let done = 0;
  const publish = (progress: BatchSummary) => report({
    stage: 'prompting',
    stepLabel: `正在由技能节点撰写封面提示词 (${done}/${targets.length})`,
    ...batchCounters(progress),
  });
  publish(summary);
  // Work through rows in order so the next prompt sees the layouts already selected.
  await runPool(targets, 1, signal, async renderId => {
    await writeRowPrompt(run, renderId, summary.rawBatch.ids, batchTextModel);
    done += 1;
    const progress = summarizeCoverBatch(liveCommands.read(), sourceId, true);
    if (progress) publish(progress);
  });
  await saveCanvasProjects();
}

function reportPreflight({ liveCommands, sourceId, report }: BatchRun) {
  const summary = requireCoverBatch(liveCommands, sourceId, false);
  if (summary.batch.preflighted === 0 && summary.batch.completed === 0 && summary.batch.failed > 0) {
    report({
      stage: 'error',
      error: `提示词预检失败（共 ${summary.batch.failed} 条异常）`,
      batchTotal: summary.batch.total,
      batchDone: summary.batch.completed,
      batchFailed: summary.batch.failed,
    });
  } else {
    report({
      stage: 'done',
      stepLabel: `已完成提示词预检（就绪 ${summary.batch.preflighted}/${summary.batch.total}）`,
      ...batchCounters(summary),
    });
  }
}

async function renderCoverBatch({ liveCommands, sourceId, report, signal }: BatchRun, runId: string) {
  const summary = requireCoverBatch(liveCommands, sourceId);
  const targets = summary.batchRows
    .filter(row => row.status === 'preflighted')
    .map(row => summary.rawBatch.ids[row.row - 1])
    .filter((id): id is string => Boolean(id));
  if (!targets.length) return;
  const publish = (progress: BatchSummary, withResult: boolean) => report({
    stage: 'rendering',
    stepLabel: `正在批量生成封面 (${progress.batch.completed}/${progress.batch.total})`,
    ...batchCounters(progress),
    ...(withResult ? { resultUrl: progress.previewUrls[0] } : {}),
  });
  publish(summary, false);
  await runPool(targets, 4, signal, async renderId => {
    try {
      const ok = await liveCommands.run(renderId, signal, { coverBatchRunId: runId });
      const renderedNode = liveCommands.read().nodes.find((item) => item.id === renderId);
      if (!ok || !renderedNode || !studioNodeMedia(renderedNode).url) {
        const msg = String(renderedNode?.errorMsg || '封面生成未返回有效图片');
        liveCommands.update(renderId, undefined, {
          isGenerating: false,
          errorMsg: msg,
          settings: { isGenerating: false, error: msg },
        });
      }
    } catch (err) {
      if (signal.aborted) throw err;
      const msg = err instanceof Error ? err.message : '封面生成失败';
      liveCommands.update(renderId, undefined, { isGenerating: false, errorMsg: msg, settings: { isGenerating: false, error: msg } });
    }
    const progress = summarizeCoverBatch(liveCommands.read(), sourceId, true);
    if (progress) publish(progress, true);
  });
  await saveCanvasProjects();
}

function reportBatchResult({ liveCommands, sourceId, report }: BatchRun) {
  const finalSummary = requireCoverBatch(liveCommands, sourceId, false);
  if (finalSummary.batch.total > 0 && finalSummary.batch.completed === 0) {
    report({
      stage: 'error',
      error: finalSummary.batch.failed > 0
        ? `批量封面未成功出图（失败 ${finalSummary.batch.failed}/${finalSummary.batch.total} 条）`
        : `当前批次没有可生成的就绪条目（共 ${finalSummary.batch.total} 条）`,
      batchTotal: finalSummary.batch.total,
      batchDone: 0,
      batchFailed: finalSummary.batch.failed,
      canDownloadZip: false,
    });
  } else {
    const unsettled = finalSummary.batch.total - finalSummary.batch.completed - finalSummary.batch.failed;
    const stepLabel = finalSummary.batch.failed > 0
      ? `已完成 ${finalSummary.batch.completed} 张 · 失败 ${finalSummary.batch.failed} 张`
      : unsettled > 0
        ? `已完成 ${finalSummary.batch.completed}/${finalSummary.batch.total} 张封面`
        : `已完成全部 ${finalSummary.batch.completed} 张封面`;
    report({
      stage: 'done',
      stepLabel,
      batchTotal: finalSummary.batch.total,
      batchDone: finalSummary.batch.completed,
      batchFailed: finalSummary.batch.failed,
      previewUrls: finalSummary.previewUrls,
      resultUrl: finalSummary.previewUrls[0],
      canDownloadZip: finalSummary.completedItems.length > 0,
    });
  }
}

export async function executeCoverBatch(
  projectId: string,
  request: CanvasWorkflowRequest,
  run: BatchRun,
  textModelKey: string,
) {
  const { sourceId, liveCommands, stage, imageModelKey } = run;
  let runId: string = crypto.randomUUID();
  let batchTextModel = textModelKey;
  let scene: StudioScene;
  if (stage === 'batch_import_and_run' || request.stagedBatch) {
    const staged = request.stagedBatch;
    if (!staged) throw new Error('未找到待导入的封面批次，请重新拖入图片文件夹或表格');
    const rows = await importRows(staged, request.folderRatio, run);
    run.signal.throwIfAborted();
    scene = appendCoverBatchNodes(liveCommands.read(), sourceId, staged.name, rows, {
      runId, textModel: batchTextModel, imageModel: imageModelKey, note: request.note,
    }).scene;
  } else {
    ({ scene, batchTextModel } = updateExistingBatch(run, runId, textModelKey, request.note));
  }
  useCanvasStore.getState().syncStudioScene(projectId, syncStudioPreviews(scene));
  await saveCanvasProjects();
  run.signal.throwIfAborted();

  const initialSummary = requireCoverBatch(liveCommands, sourceId);
  runId = initialSummary.rawBatch.runId || runId;
  if (stage === 'batch_retry_failed') resetFailedRows(run, initialSummary, batchTextModel);
  await preflightCoverBatch(run, batchTextModel);
  run.signal.throwIfAborted();
  if (stage === 'batch_preflight') return reportPreflight(run);
  await renderCoverBatch(run, runId);
  run.signal.throwIfAborted();
  reportBatchResult(run);
}
