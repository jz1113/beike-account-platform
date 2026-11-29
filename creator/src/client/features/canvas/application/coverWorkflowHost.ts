import {
  registerCanvasWorkflowHost,
  type CanvasWorkflowRequest,
  type CanvasWorkflowRun,
  type CanvasWorkflowStatus,
} from '@client/shared/workspace/canvasWorkspace';
import { getCoverBatch, summarizeCoverBatch } from '../model/coverBatch';
import { supportsCoverStyleReference } from '../model/studioGeneration';
import type { CanvasNode, CanvasProject, StudioScene } from '../model/types';
import { saveCanvasProjects, useCanvasStore } from '../store/useCanvasStore';
import { loadCanvasChatModels, loadCanvasGenerationModels, resolveCanvasChatModel } from './canvasNodeFactory';
import { downloadCoverBatchZip } from './coverExport';
import { coverBatchProgress, executeCoverBatch } from './coverWorkflowBatch';
import { buildCoverMediaPatch, nodeMedia, persistAssistantMedia, stripWorkflowNoteSuffix } from './coverWorkflowMedia';
import { coverWorkflowWriter } from "../model/creativeWorkflowProjects";
import { runSingleCoverPrompt } from './singleCoverPrompt';
import { compilerSettings, studioNodeMedia } from "../model/studioConnections";
import { studioChannels } from './studioGeneration';
import { selectStudioModelFor } from './studioHostRuntime';
import { stopStudioTask, studioNodeTaskId, type StudioTaskCommands } from './studioTaskState';

type CoverRatio = '3:4' | '1:1';
type CoverHostOptions = { commands: StudioTaskCommands; onFocusNode?: (nodeId: string) => void };

export function readCoverRatio(render: CanvasNode | undefined): CoverRatio {
  const settings = render?.studioRaw ? compilerSettings(render.studioRaw) : undefined;
  const raw = render?.drawing?.aspect || render?.aspectRatio || settings?.aspectRatio || settings?.ratio;
  return raw === '1:1' ? '1:1' : '3:4';
}

export function hasCoverLinks(project: CanvasProject, source: CanvasNode, writer: CanvasNode, render: CanvasNode): boolean {
  const linked = (fromId: string, toNode: CanvasNode) => Boolean(
    toNode.referenceNodeIds?.includes(fromId)
    || project.edges?.some((edge) => edge.sourceNodeId === fromId && edge.targetNodeId === toNode.id)
    || project.studioScene?.connections.some((conn) => conn.from === fromId && conn.to === toNode.id),
  );
  return linked(source.id, writer) && linked(source.id, render) && linked(writer.id, render);
}

function findCoverNodes(project: CanvasProject) {
  const { nodes, studioScene: scene } = project;
  const render =
    nodes.find((node) => node.id === project.id + '-image' && node.type === 'drawing') ??
    nodes.find((node) => node.id.endsWith('-image') && node.type === 'drawing');
  const stem = render?.id.endsWith('-image') ? render.id.slice(0, -'-image'.length) : project.id;
  const source =
    nodes.find((node) => node.id === stem + '-product') ??
    nodes.find((node) => node.id.endsWith('-product') && (node.type === 'image' || node.type === 'file'));
  const reference =
    nodes.find((node) => node.id === stem + '-reference') ??
    nodes.find((node) => node.id.endsWith('-reference') && (node.type === 'image' || node.type === 'file'));
  const title =
    nodes.find((node) => node.id === stem + '-brief') ??
    nodes.find((node) => node.id.endsWith('-brief') && node.type === 'prompt');
  const studioRender = scene?.nodes.find((node) => node.id === render?.id);
  const studioWriter = scene && studioRender ? coverWorkflowWriter(scene, studioRender) : undefined;
  const writer =
    (studioWriter && nodes.find((node) => node.id === studioWriter.id)) ??
    nodes.find((node) => node.id === stem + '-design') ??
    nodes.find((node) => (node.studioRaw?.settings as Record<string, unknown> | undefined)?.beikeCoverPromptWriter === true);
  return { source, reference, title, writer, render };
}

/** 按工作流节点上的当前选择解析提示词模型与绘图模型，并与 Studio 可执行通道严格对齐。 */
function resolveCoverModels(project: CanvasProject, writer?: CanvasNode, render?: CanvasNode) {
  const channels = studioChannels();
  const upstreamTextModel = writer?.referenceNodeIds
    ?.map((id) => project.nodes.find((node) => node.id === id))
    .find((node) => node?.textModel)?.textModel;
  const rawChatModels = loadCanvasChatModels();
  const chatChannels = channels.filter((ch) => ch.kind === 'chat');
  const matchedChats = chatChannels.length > 0
    ? rawChatModels.filter((m) => chatChannels.some((ch) => ch.route === m.id || ch.id === `beike:chat:${m.id}`))
    : rawChatModels;
  const chatPool = matchedChats.length > 0
    ? matchedChats
    : chatChannels.length > 0
      ? chatChannels.map((ch) => ({ id: ch.route, name: ch.name, modelId: ch.modelId }))
      : rawChatModels;
  const textModel = resolveCanvasChatModel(chatPool, writer?.textModel, upstreamTextModel);

  const hasStudioImageChannels = channels.some((ch) => ch.kind === 'image');
  const imageChannels = channels.filter((ch) => ch.kind === 'image' && supportsCoverStyleReference(ch.modelId));
  const rawImageModels = loadCanvasGenerationModels().filter((model) => supportsCoverStyleReference(model.modelId || model.id));
  const matchedImages = hasStudioImageChannels
    ? rawImageModels.filter((m) => imageChannels.some((ch) => ch.route === m.id || ch.id === `beike:image:${m.id}`))
    : rawImageModels;
  const imagePool = matchedImages.length > 0
    ? matchedImages
    : hasStudioImageChannels
      ? imageChannels.map((ch) => ({ id: ch.route, name: ch.name, modelId: ch.modelId }))
      : rawImageModels;
  const preferred = render?.drawing?.model;
  const imageModel = imagePool.find((model) => model.id === preferred || model.modelId === preferred) ?? imagePool[0];
  return { textModel, imageModel };
}

async function prepareSingleCover(
  projectId: string,
  request: CanvasWorkflowRequest,
  { source, reference, title: titleNode, writer, render }: ReturnType<typeof findCoverNodes> & {
    source: CanvasNode; writer: CanvasNode; render: CanvasNode;
  },
  { commands: liveCommands, onFocusNode: focusCallback }: CoverHostOptions,
  signal: AbortSignal,
  report: (run: Partial<CanvasWorkflowRun>) => void,
) {
  const product = request.product ? await persistAssistantMedia(request.product, signal) : nodeMedia(source, '商品素材');
  if (!product) throw new Error('请在对话中附上一张商品图');
  const style = request.style
    ? await persistAssistantMedia(request.style, signal)
    : request.clearStyle ? undefined : nodeMedia(reference, '风格参考');
  signal.throwIfAborted();
  const ratio: CoverRatio = request.ratio ?? readCoverRatio(render);
  focusCallback?.(render.id);
  report({ stage: 'prompting', stepLabel: '正在由技能节点撰写封面提示词…', focusNodeId: writer.id });

  const store = useCanvasStore.getState();
  const patchNode = (
    node: CanvasNode,
    updates: Partial<CanvasNode>,
    studioSettings?: Record<string, unknown>,
    studioUpdates?: Partial<StudioScene['nodes'][number]>,
  ) => {
    store.updateNode(projectId, node.id, updates);
    const studioNode = liveCommands.read().nodes.find((item) => item.id === node.id);
    if (!studioNode) return;
    liveCommands.update(node.id, studioNodeTaskId(studioNode), {
      ...(updates.imageUrl !== undefined ? { imageUrl: updates.imageUrl, content: updates.imageUrl } : {}),
      ...(updates.content !== undefined && updates.imageUrl === undefined ? { content: updates.content } : {}),
      ...studioUpdates,
      ...(studioSettings ? { settings: { ...compilerSettings(studioNode), ...studioSettings } } : {}),
    });
  };
  const productPatch = buildCoverMediaPatch(source, product);
  patchNode(source, productPatch.canvasUpdates, productPatch.studioSettings, productPatch.studioUpdates);
  if (reference) {
    const stylePatch = buildCoverMediaPatch(reference, style);
    patchNode(reference, stylePatch.canvasUpdates, stylePatch.studioSettings, stylePatch.studioUpdates);
  }
  const note = request.note?.trim();
  const baseTitle = stripWorkflowNoteSuffix(request.title.trim() || titleNode?.content || writer.textPrompt || '');
  const brief = [baseTitle, note && `本次补充要求：${note}`].filter(Boolean).join('\n\n');
  if (titleNode) {
    patchNode(titleNode, { content: brief }, { text: brief, textNodeDisplayText: brief });
  } else {
    patchNode(writer, { textPrompt: brief }, { prompt: brief, text: brief });
  }
  if (request.ratio) {
    patchNode(
      render,
      { aspectRatio: ratio, ...(render.drawing ? { drawing: { ...render.drawing, aspect: ratio } } : {}) },
      { aspectRatio: ratio, ratio },
    );
  }
  await saveCanvasProjects();
  signal.throwIfAborted();
  return ratio;
}

export function mountCoverWorkflowHost(projectId: string, getHostOptions: () => CoverHostOptions) {
  let disposed = false;
  let activeRun: AbortController | null = null;
  let activeBatch = false;
  const readProject = () => useCanvasStore.getState().projects.find((item) => item.id === projectId);

  const status = (): CanvasWorkflowStatus => {
    const current = readProject();
    const active = !disposed && activeRun !== null;
    if (!current) return { kind: 'poster', ready: false, running: active, ratio: '3:4', hasProduct: false, hasStyle: false };
    const { source, reference, title, writer, render } = findCoverNodes(current);
    const { textModel, imageModel } = resolveCoverModels(current, writer, render);
    const connected = Boolean(source && writer && render && hasCoverLinks(current, source, writer, render));
    const batchSummary = summarizeCoverBatch(getHostOptions().commands.read(), source?.id, active && activeBatch);
    return {
      kind: 'poster',
      ready: Boolean(connected && textModel && imageModel),
      running: active,
      ratio: readCoverRatio(render),
      hasProduct: Boolean(nodeMedia(source, '商品素材')),
      hasStyle: Boolean(nodeMedia(reference, '风格参考')),
      ...(title?.content?.trim() ? { title: title.content.trim().slice(0, 200) } : {}),
      ...(textModel ? { textModel: textModel.name.slice(0, 200) } : {}),
      ...(imageModel ? { imageModel: imageModel.name.slice(0, 200) } : {}),
      ...(batchSummary ? { batch: batchSummary.batch, batchRows: batchSummary.batchRows } : {}),
    };
  };

  const stopActiveNodes = () => {
    const current = readProject();
    if (!current) return;
    const { source, writer, render } = findCoverNodes(current);
    const scene = getHostOptions().commands.read();
    const batch = getCoverBatch(scene.nodes.find((item) => item.id === source?.id));
    const targetIds = new Set<string>([
      ...(writer ? [writer.id] : []),
      ...(render ? [render.id] : []),
      ...(batch ? batch.ids.flatMap((id) => [id, `${id}-writer`]) : []),
    ]);
    for (const node of scene.nodes) {
      if (!targetIds.has(node.id)) continue;
      const settings = (node.settings as Record<string, unknown> | undefined) ?? {};
      if (!node.isGenerating && !settings.textNodeIsAnalyzing) continue;
      const taskId = studioNodeTaskId(node);
      if (taskId) {
        stopStudioTask(taskId);
        getHostOptions().commands.stop(node.id, taskId);
      } else {
        getHostOptions().commands.update(node.id, undefined, {
          isGenerating: false,
          settings: { textNodeIsAnalyzing: false, isGenerating: false },
        });
      }
    }
  };

  const stop = () => {
    activeRun?.abort();
    stopActiveNodes();
  };

  const focus = (nodeId?: string) => {
    const current = readProject();
    if (!current) return;
    const { render, writer, source } = findCoverNodes(current);
    const target = nodeId || render?.id || writer?.id || source?.id;
    if (!target) return;
    getHostOptions().commands.focus?.(target);
    getHostOptions().onFocusNode?.(target);
  };

  const runBatch = async (
    request: CanvasWorkflowRequest,
    report: (run: Partial<CanvasWorkflowRun>) => void,
  ) => {
    const current = readProject();
    if (!current) {
      report({ stage: 'error', error: '封面工作流项目不存在' });
      return;
    }
    const { source, writer, render } = findCoverNodes(current);
    if (!source || !writer || !render || !hasCoverLinks(current, source, writer, render)) {
      report({ stage: 'error', error: '封面工作流节点或连线不完整，请先检查画布节点' });
      return;
    }
    const { textModel, imageModel } = resolveCoverModels(current, writer, render);
    if (!textModel || !imageModel) {
      report({ stage: 'error', error: '请先在封面工作流节点上选择可用的提示词模型和绘图模型' });
      return;
    }

    const stage = request.stage ?? 'batch_import_and_run';
    const run = new AbortController();
    activeRun = run;
    activeBatch = true;
    const { signal } = run;
    const { commands: liveCommands } = getHostOptions();
    const textModelKey = selectStudioModelFor('text-node', `beike:chat:${textModel.id}`) || `beike:chat:${textModel.id}`;
    const imageModelKey = `beike:image:${imageModel.id}`;

    try {
      await executeCoverBatch(projectId, request, { sourceId: source.id, stage, liveCommands, imageModelKey, report, signal }, textModelKey);
    } catch (error) {
      const counters = coverBatchProgress(liveCommands.read(), source.id);
      if (signal.aborted) {
        stopActiveNodes();
        report({ stage: 'stopped', error: '已停止批量封面生成', ...counters });
      } else {
        report({ stage: 'error', error: error instanceof Error ? error.message : '批量封面生成失败', ...counters });
      }
    } finally {
      if (activeRun === run) {
        activeRun = null;
        activeBatch = false;
      }
    }
  };

  const runSingle = async (request: CanvasWorkflowRequest, report: (run: Partial<CanvasWorkflowRun>) => void) => {
    if (disposed) {
      report({ stage: 'stopped', error: '画布已切换，已取消本轮生成' });
      return;
    }
    if (activeRun) {
      report({ stage: 'error', error: '封面工作流正忙，请稍后再试' });
      return;
    }
    if (request.stage && request.stage !== 'single') {
      await runBatch(request, report);
      return;
    }

    const current = readProject();
    if (!current) {
      report({ stage: 'error', error: '封面工作流项目不存在' });
      return;
    }
    const { source, reference, title: titleNode, writer, render } = findCoverNodes(current);
    if (!source || !writer || !render) {
      report({ stage: 'error', error: '封面工作流节点不完整，请检查商品图、技能和绘图节点' });
      return;
    }
    if (!hasCoverLinks(current, source, writer, render)) {
      report({ stage: 'error', error: '封面工作流节点连线不完整，请检查商品图、技能与绘图节点的连线' });
      return;
    }
    const { textModel, imageModel } = resolveCoverModels(current, writer, render);
    if (!textModel || !imageModel) {
      report({ stage: 'error', error: '请先在封面工作流节点上选择可用的提示词模型和绘图模型' });
      return;
    }

    const run = new AbortController();
    activeRun = run;
    activeBatch = false;
    const { signal } = run;
    const hostOptions = getHostOptions();
    const { commands: liveCommands } = hostOptions;
    try {
      const ratio = await prepareSingleCover(
        projectId, request, { source, reference, title: titleNode, writer, render }, hostOptions, signal, report,
      );

      await runSingleCoverPrompt({
        projectId, nodeId: writer.id, model: textModel.id, upstreamModel: textModel.modelId || textModel.id, ratio, signal,
      });
      signal.throwIfAborted();
      const updatedWriter = readProject()?.nodes.find((item) => item.id === writer.id);
      const promptText = updatedWriter?.content?.trim() || '';
      if (!promptText || updatedWriter?.status === 'error') throw new Error(promptText || '提示词撰写未返回有效内容');

      report({ stage: 'rendering', stepLabel: '正在生成封面成品图…', focusNodeId: render.id });
      const ok = await liveCommands.run(render.id, signal, { cover: { model: 'beike:image:' + imageModel.id, ratio } });
      signal.throwIfAborted();
      const studioRender = liveCommands.read().nodes.find((item) => item.id === render.id);
      const resultUrl = (studioRender && studioNodeMedia(studioRender).url) || readProject()?.nodes.find((item) => item.id === render.id)?.imageUrl;
      if (!ok || !resultUrl) throw new Error(String(studioRender?.errorMsg || '图片生成未完成，请重试'));
      await saveCanvasProjects();
      report({ stage: 'done', stepLabel: '封面已生成', resultUrl, focusNodeId: render.id });
    } catch (error) {
      if (signal.aborted) {
        stopActiveNodes();
        report({ stage: 'stopped', error: '已停止本轮生成' });
      } else {
        report({ stage: 'error', error: error instanceof Error ? error.message : '封面生成失败' });
      }
    } finally {
      if (activeRun === run) activeRun = null;
    }
  };

  const downloadBatchZip = async () => {
    const current = readProject();
    const sourceId = current ? findCoverNodes(current).source?.id : undefined;
    const summary = summarizeCoverBatch(getHostOptions().commands.read(), sourceId, false);
    if (!summary?.completedItems.length) throw new Error('当前批次暂无已完成的封面可导出');
    await downloadCoverBatchZip(summary.batch.name, summary.completedItems);
  };

  const retryBatchFailed = async (report: (run: Partial<CanvasWorkflowRun>) => void) => {
    if (activeRun) throw new Error('封面工作流正在运行中，请稍后再试');
    const current = readProject();
    const sourceId = current ? findCoverNodes(current).source?.id : undefined;
    const summary = summarizeCoverBatch(getHostOptions().commands.read(), sourceId, false);
    if (!summary) throw new Error('当前画布没有可重试的封面批次');
    await runBatch({ operationId: `retry-${crypto.randomUUID()}`, kind: 'poster', stage: 'batch_retry_failed', title: summary.batch.name }, report);
  };

  const unregister = registerCanvasWorkflowHost({ projectId, status, runSingle, stop, focus, downloadBatchZip, retryBatchFailed });
  return () => {
    stop();
    disposed = true;
    activeRun = null;
    activeBatch = false;
    unregister();
  };
}
