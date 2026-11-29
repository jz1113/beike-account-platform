import { beforeEach, describe, expect, it, vi } from 'vitest';
import { coverBatchCopyInputs, newCoverTextOperationId } from '../model/coverBatch';
import { createNativeCommerceProject } from "../model/creativeWorkflowProjects";
import { compilerSettings } from "../model/studioConnections";
import { normalizeStudioNode, selectStudioModelFor } from "../application/studioHostRuntime";
import { syncStudioPreviews } from "../application/studioPreview";
import { studioSceneToCanvasGraph, syncCanvasGraphToStudioScene } from "../model/studioSceneAdapter";
import type { CanvasNode, CanvasProject, StudioScene } from '../model/types';
import { hasCoverLinks, readCoverRatio } from '../application/coverWorkflowHost';
import { buildCoverMediaPatch } from '../application/coverWorkflowMedia';
import { useCoverWorkflowHost } from './useCoverWorkflowHost';
import { useCommerceWorkflowHost } from './useCommerceWorkflowHost';
import { getCanvasWorkflowRun, getCanvasWorkflowStatus, startCanvasWorkflowSingle } from '@client/shared/workspace/canvasWorkspace';

const storage = new Map<string, string>();
vi.stubGlobal('localStorage', {
  getItem: (key: string) => storage.get(key) ?? null,
  setItem: (key: string, value: string) => { storage.set(key, value); },
  removeItem: (key: string) => { storage.delete(key); },
});

const harness = vi.hoisted(() => ({
  projects: [] as CanvasProject[],
  saveProjects: vi.fn(async () => {}),
  persistCanvasMedia: vi.fn(async (fileOrProject: unknown, item?: Record<string, unknown>) => {
    const fileName = fileOrProject instanceof File
      ? fileOrProject.name
      : String(item?.originalFileName || 'media');
    return {
      ...(item || {}),
      originalFileName: fileName,
      imageUrl: `/storage/persisted-${fileName}`,
      studioRaw: { id: 'persisted', type: 'input-image', assetId: 'asset-new' },
    };
  }),
  runSingleCoverPrompt: vi.fn(async ({ projectId, nodeId }: { projectId: string; nodeId: string; signal?: AbortSignal }) => {
    harness.projects = harness.projects.map((project) => project.id !== projectId ? project : {
      ...project,
      nodes: project.nodes.map((node) => node.id === nodeId ? { ...node, content: '生成的封面提示词', status: 'success' } : node),
    });
  }),
  effectCleanup: undefined as (() => void) | undefined,
  pendingEffects: [] as Array<{ create: () => void | (() => void) }>,
}));

vi.mock('react', () => ({
  useRef: <T,>(initial: T) => ({ current: initial }),
  useEffect: (create: () => void | (() => void)) => {
    harness.pendingEffects.push({ create });
  },
}));

vi.mock('../store/useCanvasStore', () => ({
  saveCanvasProjects: harness.saveProjects,
  useCanvasStore: {
    getState: () => ({
      projects: harness.projects,
      updateNode: (projectId: string, nodeId: string, updates: Partial<CanvasNode>) => {
        harness.projects = harness.projects.map((project) => project.id !== projectId ? project : {
          ...project,
          nodes: project.nodes.map((node) => node.id === nodeId ? { ...node, ...updates } : node),
        });
      },
      syncStudioScene: (projectId: string, scene: StudioScene) => {
        const graph = studioSceneToCanvasGraph(scene, 1);
        harness.projects = harness.projects.map((project) => project.id !== projectId ? project : {
          ...project,
          ...graph,
          studioScene: scene,
        });
      },
    }),
  },
}));

vi.mock("../application/canvasNodeFactory", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../application/canvasNodeFactory")>();
  return {
    ...actual,
    loadCanvasChatModels: () => [{ id: 'text-m', name: 'Text Model', modelId: 'text-m' }],
    loadCanvasGenerationModels: () => [{ id: 'img-m', name: 'Image Model', modelId: 'img-m' }],
    resolveCanvasChatModel: (_models: unknown, preferred?: string) => ({ id: preferred || 'text-m', name: 'Text Model', modelId: preferred || 'text-m' }),
    persistCanvasMedia: harness.persistCanvasMedia,
  };
});

vi.mock("@client/features/canvas/application/studioGeneration", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@client/features/canvas/application/studioGeneration")>();
  return {
    ...actual,
    studioChannels: () => [
      { id: 'beike:chat:text-m', kind: 'chat', name: 'Text Model', route: 'text-m', modelId: 'text-m', preferred: true },
      { id: 'beike:image:img-m', kind: 'image', name: 'Image Model', route: 'img-m', modelId: 'img-m', preferred: true },
      { id: 'beike:video:vid-m', kind: 'video', name: 'Video Model', route: 'vid-m', modelId: 'vid-m', preferred: true },
      { id: 'beike:voice:tts-m', kind: 'voice', name: 'Voice Model', route: 'tts-m', modelId: 'tts-m', preferred: true },
    ],
  };
});

vi.mock("../application/singleCoverPrompt", () => ({
  runSingleCoverPrompt: harness.runSingleCoverPrompt,
}));

function coverRoleIds(project: CanvasProject) {
  const id = project.id;
  const source = project.nodes.find((node) => node.id === `${id}-product`)!;
  const style = project.nodes.find((node) => node.id !== source?.id && (node.type === 'file' || node.type === 'image'))!;
  const brief = project.nodes.find((node) => node.id === `${id}-brief`)!;
  const writer = project.nodes.find((node) => node.id === `${id}-design`)!;
  const render = project.nodes.find((node) => node.id === `${id}-image`)!;
  return { source, style, brief, writer, render };
}

function makePosterProject(id: string): CanvasProject {
  const raw = createNativeCommerceProject('poster', id, 1);
  const graph = studioSceneToCanvasGraph(raw.studioScene!, 1);
  return {
    ...raw,
    ...graph,
    nodes: graph.nodes.map((node) => {
      if (node.id === `${id}-design`) return { ...node, textModel: 'text-m' };
      if (node.id === `${id}-image`) {
        return {
          ...node,
          aspectRatio: '3:4',
          drawing: { ...(node.drawing || { quality: 'high', aspect: '3:4', count: 1, references: [] }), model: 'img-m' },
        };
      }
      return node;
    }),
  };
}

function makeCommerceProject(kind: 'workshop' | 'sales', id: string): CanvasProject {
  const raw = createNativeCommerceProject(kind, id, 1);
  const graph = studioSceneToCanvasGraph(raw.studioScene!, 1);
  return { ...raw, ...graph };
}

function flushMountEffects() {
  const cleanups: Array<() => void> = [];
  for (const item of harness.pendingEffects.splice(0)) {
    const cleanup = item.create();
    if (typeof cleanup === 'function') cleanups.push(cleanup);
  }
  return () => {
    for (const cleanup of cleanups) cleanup();
  };
}

function commitTestScene(projectId: string, scene: StudioScene) {
  const synced = syncStudioPreviews(scene);
  const graph = studioSceneToCanvasGraph(synced, 1);
  harness.projects = harness.projects.map((project) =>
    project.id !== projectId ? project : { ...project, ...graph, studioScene: synced },
  );
}

function createStudioCommands(
  projectId: string,
  options?: {
    failRenderOnce?: (nodeId: string) => boolean;
    failWriterOnce?: (nodeId: string) => boolean;
  },
) {
  const failedRenders = new Set<string>();
  const failedWriters = new Set<string>();
  const readScene = (): StudioScene => {
    const project = harness.projects.find((item) => item.id === projectId);
    if (!project) {
      return { nodes: [], connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 } };
    }
    if (project.nodes.length > 0) {
      return syncCanvasGraphToStudioScene(project);
    }
    return project.studioScene ?? { nodes: [], connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 } };
  };
  const update = vi.fn((nodeId: string, _expectedTaskId: string | undefined, updates: Record<string, unknown>) => {
    const current = readScene();
    let changed = false;
    const nodes = current.nodes.map((node) => {
      if (node.id !== nodeId) return node;
      changed = true;
      const mergedSettings = updates.settings
        ? { ...compilerSettings(node), ...(updates.settings as Record<string, unknown>) }
        : node.settings;
      return normalizeStudioNode({
        ...node,
        ...updates,
        ...(updates.settings ? { settings: mergedSettings } : {}),
      });
    });
    if (changed) commitTestScene(projectId, { ...current, nodes });
  });
  const runText = vi.fn(async (nodeId: string) => {
    const current = readScene();
    const writerNode = current.nodes.find((n) => n.id === nodeId);
    const writerSettings = writerNode ? compilerSettings(writerNode) : {};
    if (options?.failWriterOnce?.(nodeId) && !failedWriters.has(nodeId)) {
      failedWriters.add(nodeId);
      const errMsg = '提示词通道临时限流';
      update(nodeId, undefined, {
        errorMsg: errMsg,
        isGenerating: false,
        settings: { ...writerSettings, isGenerating: false, textNodeIsAnalyzing: false, beikeTextRunError: errMsg },
      });
      throw new Error(errMsg);
    }
    const isBatchWriter = nodeId.endsWith('-render-writer');
    const renderId = isBatchWriter ? nodeId.slice(0, -'-writer'.length) : undefined;
    const renderNode = renderId ? current.nodes.find((n) => n.id === renderId) : undefined;
    const refId = renderId ? renderId.replace(/-render$/, '-ref') : undefined;
    const refNode = refId ? current.nodes.find((n) => n.id === refId) : undefined;
    const sourceUrl = String(refNode?.imageUrl || refNode?.content || '');
    const opId = newCoverTextOperationId();
    const model = selectStudioModelFor('text-node', writerSettings.textNodeChatModel);
    const generatedText = isBatchWriter
      ? `画幅与构图：PHONE-01\n商品与标题：${String(compilerSettings(renderNode || { id: '', type: 'gen-image' }).beikeCoverTitle || '')}`
      : `节点文本产出:${nodeId}`;
    const draft = isBatchWriter && renderNode
      ? {
          model,
          sourceUrl,
          offset: Number(writerSettings.beikeCoverRotationOffset) || 0,
          used: Array.isArray(writerSettings.beikeCoverUsedLayouts) ? writerSettings.beikeCoverUsedLayouts : [],
          ...coverBatchCopyInputs(compilerSettings(renderNode)),
        }
      : undefined;
    update(nodeId, undefined, {
      content: generatedText,
      beikeTextOperationId: opId,
      beikeTextRecoveryRequired: false,
      isGenerating: false,
      errorMsg: undefined,
      settings: {
        ...writerSettings,
        text: generatedText,
        textNodeDisplayText: generatedText,
        error: undefined,
        beikeTextRunError: undefined,
        textNodeIsAnalyzing: false,
        isGenerating: false,
        ...(isBatchWriter
          ? {
              beikeCoverSourceUrl: sourceUrl,
              beikeBatchCoverLayout: 'PHONE-01',
              beikeCoverDraftRequest: draft,
            }
          : {}),
      },
    });
  });
  const run = vi.fn(async (nodeId: string) => {
    if (options?.failRenderOnce?.(nodeId) && !failedRenders.has(nodeId)) {
      failedRenders.add(nodeId);
      throw new Error('第 2 行绘图超时');
    }
    const current = readScene();
    const sNode = current.nodes.find((n) => n.id === nodeId);
    const isVideo = sNode?.type === 'gen-video';
    const isSpeech = sNode?.type === 'gen-speech';
    const mediaUrl = isVideo
      ? `/storage/${nodeId}.mp4`
      : isSpeech
        ? `/storage/${nodeId}.mp3`
        : `/storage/${nodeId}.png`;
    update(nodeId, undefined, {
      content: mediaUrl,
      isGenerating: false,
      errorMsg: undefined,
      ...(isVideo ? { videoUrl: mediaUrl, previewType: 'video' } : isSpeech ? {} : { imageUrl: mediaUrl, previewType: 'image' }),
      settings: {
        ...(sNode ? compilerSettings(sNode) : {}),
        isGenerating: false,
        error: undefined,
        ...(isVideo
          ? { videoUrl: mediaUrl, mediaType: 'video' }
          : isSpeech
            ? { audioUrl: mediaUrl }
            : { imageUrl: mediaUrl, mediaType: 'image' }),
      },
    });
    return true;
  });
  return { read: readScene, update, run, runText, stop: vi.fn(), focus: vi.fn() };
}

beforeEach(() => {
  storage.clear();
  vi.clearAllMocks();
  harness.projects = [];
  harness.pendingEffects = [];
  harness.effectCleanup?.();
  harness.effectCleanup = undefined;
});

describe('useCoverWorkflowHost helpers', () => {
  it('reads ratio from render drawing.aspect, aspectRatio, and studioRaw settings', () => {
    const project = makePosterProject('p-ratio');
    const base = coverRoleIds(project).render;
    expect(readCoverRatio(base)).toBe('3:4');
    expect(readCoverRatio({ ...base, drawing: { ...base.drawing!, aspect: '1:1' } })).toBe('1:1');
    expect(readCoverRatio({ ...base, drawing: undefined, aspectRatio: '1:1' })).toBe('1:1');
    expect(readCoverRatio({ ...base, drawing: undefined, aspectRatio: undefined, studioRaw: { id: base.id, type: 'gen-image', settings: { ratio: '1:1' } } })).toBe('1:1');
  });

  it('requires all three edges source->writer, source->render, writer->render', () => {
    const project = makePosterProject('p-links');
    const { source, writer, render } = coverRoleIds(project);
    expect(hasCoverLinks(project, source, writer, render)).toBe(true);

    const disconnected: CanvasProject = {
      ...project,
      edges: project.edges?.filter((edge) => !(edge.sourceNodeId === source.id && edge.targetNodeId === writer.id)),
      nodes: project.nodes.map((node) => node.id === writer.id ? { ...node, referenceNodeIds: [] } : node),
      studioScene: project.studioScene ? {
        ...project.studioScene,
        connections: project.studioScene.connections.filter((conn) => !(conn.from === source.id && conn.to === writer.id)),
      } : undefined,
    };
    const disconnectedRoles = coverRoleIds(disconnected);
    expect(hasCoverLinks(disconnected, disconnectedRoles.source, disconnectedRoles.writer, disconnectedRoles.render)).toBe(false);
  });

  it('builds media patches that clear stale cached fields when clearing style', () => {
    const refNode: CanvasNode = {
      id: 'style', type: 'file', createdAt: 1, x: 0, y: 0, width: 200, height: 200,
      imageUrl: '/old-style.png', originalFileName: 'old.png', missingMedia: true,
      studioRaw: {
        id: 'style', type: 'input-image', imageUrl: '/old-style.png', content: '/old-style.png',
        assetId: 'old-asset', _blobUrl: 'blob:old', _localCacheAssetId: 'old-local', _contentAssetId: 'old-content', _assetId: 'old-a',
        settings: { mediaType: 'image', imageUrl: '/old-style.png', _blobUrl: 'blob:old', _localCacheAssetId: 'old-local', _contentAssetId: 'old-content', _assetId: 'old-a', beikeOriginalFileName: 'old.png' },
      },
    };
    const cleared = buildCoverMediaPatch(refNode, undefined);
    expect(cleared.canvasUpdates).toMatchObject({ type: 'image', imageUrl: '', originalFileName: undefined, missingMedia: false });
    expect(cleared.canvasUpdates.studioRaw?.imageUrl).toBe('');
    expect(cleared.canvasUpdates.studioRaw?.content).toBe('');
    expect(cleared.canvasUpdates.studioRaw?._blobUrl).toBeUndefined();
    expect(cleared.canvasUpdates.studioRaw?._contentAssetId).toBeUndefined();
    expect((cleared.canvasUpdates.studioRaw?.settings as Record<string, unknown>).imageUrl).toBeUndefined();
    expect((cleared.canvasUpdates.studioRaw?.settings as Record<string, unknown>).beikeOriginalFileName).toBeUndefined();
  });
});

describe('useCoverWorkflowHost runtime', () => {
  it('syncs render ratio, clears stale style caches, and falls back to writer.textPrompt when titleNode is deleted', async () => {
    const project = makePosterProject('p-run');
    const { source, style, brief, writer, render } = coverRoleIds(project);
    expect(style).toBeDefined();
    const modified: CanvasProject = {
      ...project,
      nodes: project.nodes
        .filter((node) => node.id !== brief.id)
        .map((node) => {
          if (node.id === render.id) return { ...node, aspectRatio: '1:1', drawing: { ...node.drawing!, aspect: '1:1' } };
          if (node.id === style.id) {
            return {
              ...node,
              imageUrl: '/stale-style.png',
              originalFileName: 'stale.png',
              studioRaw: {
                id: style.id, type: 'input-image', imageUrl: '/stale-style.png', content: '/stale-style.png',
                _blobUrl: 'blob:stale', _contentAssetId: 'asset-stale',
                settings: { imageUrl: '/stale-style.png', beikeOriginalFileName: 'stale.png' },
              },
            };
          }
          if (node.id === source.id) return { ...node, imageUrl: '/existing-product.png', originalFileName: 'product.png' };
          return node;
        }),
    };
    harness.projects = [modified];
    const commands = createStudioCommands('p-run');
    useCoverWorkflowHost(modified, commands);
    harness.effectCleanup = flushMountEffects();

    expect(getCanvasWorkflowStatus('p-run')).toMatchObject({ ready: true, ratio: '1:1', hasProduct: true, hasStyle: true });

    expect(startCanvasWorkflowSingle('p-run', {
      operationId: 'op-run-1',
      title: '秋季新品',
      note: '黑金高级感',
      clearStyle: true,
    })).toBe(true);

    await new Promise((resolve) => setTimeout(resolve, 10));

    expect(getCanvasWorkflowRun('op-run-1')?.error).toBeUndefined();
    expect(commands.run).toHaveBeenCalledWith(render.id, expect.any(AbortSignal), {
      cover: { model: 'beike:image:img-m', ratio: '1:1' },
    });
    const updatedProject = harness.projects[0];
    const updatedStyle = updatedProject.nodes.find((n) => n.id === style.id)!;
    expect(updatedStyle.type).toBe('file');
    expect(updatedStyle.imageUrl).toBeUndefined();
    expect(updatedStyle.originalFileName).toBeUndefined();
    const studioStyle = updatedProject.studioScene?.nodes.find((n) => n.id === style.id);
    expect(studioStyle).toBeDefined();
    expect(studioStyle?.imageUrl).toBe('');
    expect(studioStyle?._blobUrl).toBeUndefined();
    expect(studioStyle?._contentAssetId).toBeUndefined();
    expect((studioStyle?.settings as Record<string, unknown> | undefined)?.imageUrl).toBeUndefined();

    const updatedWriter = updatedProject.nodes.find((n) => n.id === writer.id)!;
    expect(updatedWriter.textPrompt).toBe('秋季新品\n\n本次补充要求：黑金高级感');
  });

  it('reports ready:false when required links are removed and syncs explicit request.ratio onto render node', async () => {
    const project = makePosterProject('p-edge');
    const { source, writer, render } = coverRoleIds(project);
    const disconnected: CanvasProject = {
      ...project,
      edges: project.edges?.filter((edge) => !(edge.sourceNodeId === source.id && edge.targetNodeId === writer.id)),
      nodes: project.nodes.map((node) => node.id === writer.id ? { ...node, referenceNodeIds: [] } : node),
      studioScene: project.studioScene ? {
        ...project.studioScene,
        connections: project.studioScene.connections.filter((conn) => !(conn.from === source.id && conn.to === writer.id)),
      } : undefined,
    };
    harness.projects = [disconnected];
    useCoverWorkflowHost(disconnected, createStudioCommands('p-edge'));
    harness.effectCleanup = flushMountEffects();
    expect(getCanvasWorkflowStatus('p-edge')?.ready).toBe(false);
    harness.effectCleanup();

    harness.projects = [{
      ...project,
      nodes: project.nodes.map((node) => node.id === source.id ? { ...node, imageUrl: '/p.png', originalFileName: 'p.png' } : node),
    }];
    const commands = createStudioCommands('p-edge');
    useCoverWorkflowHost(harness.projects[0], commands);
    harness.effectCleanup = flushMountEffects();
    expect(startCanvasWorkflowSingle('p-edge', { operationId: 'op-edge-ratio', title: '方图封面', ratio: '1:1' })).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 10));
    const updatedRender = harness.projects[0].nodes.find((n) => n.id === render.id)!;
    expect(updatedRender.aspectRatio).toBe('1:1');
    expect(updatedRender.drawing?.aspect).toBe('1:1');
  });

  it('isolates running state when switching projects mid-run', async () => {
    const projectA = makePosterProject('p-a');
    const projectB = makePosterProject('p-b');
    const withMedia = (p: CanvasProject) => {
      const { source } = coverRoleIds(p);
      return {
        ...p,
        nodes: p.nodes.map((n) => n.id === source.id ? { ...n, imageUrl: '/p.png', originalFileName: 'p.png' } : n),
      };
    };
    harness.projects = [withMedia(projectA), withMedia(projectB)];

    let rejectPrompt!: (reason?: unknown) => void;
    harness.runSingleCoverPrompt.mockImplementationOnce(({ signal }: { signal?: AbortSignal }) => new Promise((_resolve, reject) => {
      rejectPrompt = reject;
      signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')));
    }));

    useCoverWorkflowHost(harness.projects[0], createStudioCommands('p-a'));
    const cleanupA = flushMountEffects();
    expect(startCanvasWorkflowSingle('p-a', { operationId: 'op-switch-1', title: 'A 封面' })).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(getCanvasWorkflowRun('op-switch-1')?.error).toBeUndefined();
    expect(getCanvasWorkflowStatus('p-a')?.running).toBe(true);

    cleanupA();
    useCoverWorkflowHost(harness.projects[1], createStudioCommands('p-b'));
    harness.effectCleanup = flushMountEffects();

    expect(getCanvasWorkflowStatus('p-b')?.running).toBe(false);
    await new Promise((resolve) => setTimeout(resolve, 10));
    rejectPrompt?.();
    expect(getCanvasWorkflowRun('op-switch-1')?.stage).toBe('stopped');
    expect(getCanvasWorkflowStatus('p-b')?.running).toBe(false);
  });

  it('imports spreadsheet batch following per-row ratios, runs skill-node preflight, and retries failed image without re-running preflight', async () => {
    const project = makePosterProject('p-batch');
    harness.projects = [project];
    const commands = createStudioCommands('p-batch', {
      failRenderOnce: (nodeId) => nodeId.endsWith('-2-render'),
    });

    useCoverWorkflowHost(project, commands);
    harness.effectCleanup = flushMountEffects();

    expect(startCanvasWorkflowSingle('p-batch', {
      operationId: 'op-batch-1',
      kind: 'poster',
      stage: 'batch_import_and_run',
      title: '',
      note: '科技黑金风',
      stagedBatch: {
        id: 'staged-sheet-1',
        projectId: 'p-batch',
        sessionId: 'sess-b',
        name: '双十一清单.xlsx',
        sourceKind: 'spreadsheet',
        ratioMode: 'follow_sheet',
        rows: [
          { row: 2, title: '竖版降噪耳机', url: 'https://cdn.example.com/1.png', ratio: '3:4' },
          { row: 3, title: '横版旗舰键盘', url: 'https://cdn.example.com/2.png', ratio: '4:3' },
        ],
      },
    })).toBe(true);

    await new Promise((resolve) => setTimeout(resolve, 25));

    const statusAfterFirst = getCanvasWorkflowStatus('p-batch');
    expect(statusAfterFirst?.batch).toMatchObject({ total: 2, completed: 1, failed: 1 });
    expect(statusAfterFirst?.batchRows).toEqual([
      expect.objectContaining({ row: 1, title: '竖版降噪耳机', ratio: '3:4', status: 'completed' }),
      expect.objectContaining({ row: 2, title: '横版旗舰键盘', ratio: '4:3', status: 'failed', error: '第 2 行绘图超时' }),
    ]);
    // 校验横版行使用 1:1 生图比例 + 4:3 导出标记
    const row2Render = harness.projects[0].studioScene?.nodes.find((n) => n.id.endsWith('-2-render'));
    expect(compilerSettings(row2Render!)).toMatchObject({
      ratio: '1:1',
      beikeCoverExportRatio: '4:3',
    });
    expect(commands.runText).toHaveBeenCalledTimes(2);

    // 重试失败行：由于第 2 行提示词预检印章有效，不应重复扣费执行 runText，仅重跑第 2 行绘图节点
    expect(startCanvasWorkflowSingle('p-batch', {
      operationId: 'op-batch-retry-1',
      kind: 'poster',
      stage: 'batch_retry_failed',
      title: '',
    })).toBe(true);

    await new Promise((resolve) => setTimeout(resolve, 25));

    expect(commands.runText).toHaveBeenCalledTimes(2);
    const statusAfterRetry = getCanvasWorkflowStatus('p-batch');
    expect(statusAfterRetry?.batch).toMatchObject({ total: 2, completed: 2, failed: 0 });
    expect(getCanvasWorkflowRun('op-batch-retry-1')).toMatchObject({
      stage: 'done',
      batchTotal: 2,
      batchDone: 2,
      batchFailed: 0,
      canDownloadZip: true,
    });
  });

  it('supports idempotent batch_preflight -> batch_generate and clears sticky writer errors across real Studio adapter round-trips', async () => {
    const project = makePosterProject('p-preflight');
    harness.projects = [project];
    const commands = createStudioCommands('p-preflight', {
      failWriterOnce: (nodeId) => nodeId.endsWith('-2-render-writer'),
    });
    useCoverWorkflowHost(project, commands);
    harness.effectCleanup = flushMountEffects();

    // 1. 导入并仅执行提示词预检：第 1 行就绪，第 2 行 writer 失败（经过 Studio adapter 往返后写入 settings.error）
    expect(startCanvasWorkflowSingle('p-preflight', {
      operationId: 'op-pf-1',
      kind: 'poster',
      stage: 'batch_preflight',
      title: '',
      note: '极简白底',
      stagedBatch: {
        id: 'staged-pf-1',
        projectId: 'p-preflight',
        sessionId: 'sess-pf',
        name: '春季图包',
        sourceKind: 'folder',
        ratioMode: '3:4',
        files: [
          new File(['a'], '01-水杯.png', { type: 'image/png' }),
          new File(['b'], '02-台灯.png', { type: 'image/png' }),
        ],
      },
    })).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 25));

    expect(commands.runText).toHaveBeenCalledTimes(2);
    expect(commands.run).not.toHaveBeenCalled();
    expect(getCanvasWorkflowStatus('p-preflight')?.batch).toMatchObject({
      total: 2,
      preflighted: 1,
      completed: 0,
      failed: 1,
    });

    // 2. 再次触发 batch_preflight：第 1 行已是 preflighted 不得重复计费调用 runText，仅重跑失败的第 2 行并清除残留错误
    expect(startCanvasWorkflowSingle('p-preflight', {
      operationId: 'op-pf-2',
      kind: 'poster',
      stage: 'batch_preflight',
      title: '',
    })).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 25));

    expect(commands.runText).toHaveBeenCalledTimes(3);
    expect(commands.run).not.toHaveBeenCalled();
    expect(getCanvasWorkflowStatus('p-preflight')?.batch).toMatchObject({
      total: 2,
      preflighted: 2,
      completed: 0,
      failed: 0,
    });
    const writer2 = commands.read().nodes.find((n) => n.id.endsWith('-2-render-writer'))!;
    expect(writer2.errorMsg).toBeUndefined();
    expect(compilerSettings(writer2).error).toBeUndefined();
    expect(compilerSettings(writer2).beikeTextRunError).toBeUndefined();

    // 3. 触发 batch_generate：直接消费已通过预检的 2 行出图，不再调用 runText
    expect(startCanvasWorkflowSingle('p-preflight', {
      operationId: 'op-pf-gen',
      kind: 'poster',
      stage: 'batch_generate',
      title: '',
    })).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 25));

    expect(commands.runText).toHaveBeenCalledTimes(3);
    expect(commands.run).toHaveBeenCalledTimes(2);
    expect(getCanvasWorkflowStatus('p-preflight')?.batch).toMatchObject({
      total: 2,
      preflighted: 2,
      completed: 2,
      failed: 0,
      running: false,
    });
    expect(getCanvasWorkflowRun('op-pf-gen')).toMatchObject({
      stage: 'done',
      batchTotal: 2,
      batchDone: 2,
      batchFailed: 0,
      canDownloadZip: true,
    });
  });
});

describe('useCommerceWorkflowHost runtime', () => {
  it('drives workshop (all) by writing brief + product media and running design -> image -> copy nodes', async () => {
    const project = makeCommerceProject('workshop', 'p-ws');
    harness.projects = [project];
    const commands = createStudioCommands('p-ws');
    useCommerceWorkflowHost(project, commands);
    harness.effectCleanup = flushMountEffects();

    expect(getCanvasWorkflowStatus('p-ws')).toMatchObject({
      kind: 'workshop',
      ready: true,
      copyReady: true,
      hasProduct: false,
      hasBrief: false,
    });

    expect(startCanvasWorkflowSingle('p-ws', {
      operationId: 'op-ws-1',
      kind: 'workshop',
      stage: 'all',
      title: '',
      brief: '云感真无线耳机，48dB 深度降噪，36 小时续航',
      note: '暖调木桌生活感',
      product: { url: '/storage/assistant-earbuds.png', name: 'earbuds.png' },
      ratio: '1:1',
    })).toBe(true);

    await new Promise((resolve) => setTimeout(resolve, 25));

    const run = getCanvasWorkflowRun('op-ws-1');
    expect(run).toMatchObject({
      stage: 'done',
      resultUrl: '/storage/p-ws-image.png',
      textExcerpt: '节点文本产出:p-ws-copy',
    });
    expect(commands.runText).toHaveBeenCalledWith('p-ws-design', expect.any(AbortSignal));
    expect(commands.run).toHaveBeenCalledWith('p-ws-image', expect.any(AbortSignal));
    expect(commands.runText).toHaveBeenCalledWith('p-ws-copy', expect.any(AbortSignal));
    expect(harness.saveProjects).toHaveBeenCalledTimes(2);

    // 二次微调仅传 note 时，替换旧「补充要求：…」而不重复堆叠
    expect(startCanvasWorkflowSingle('p-ws', {
      operationId: 'op-ws-2',
      kind: 'workshop',
      stage: 'copy',
      title: '',
      note: '冷调极简科技感',
    })).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 25));
    const briefNode = harness.projects[0].nodes.find((n) => n.id === 'p-ws-brief')!;
    expect(briefNode.content).toBe('云感真无线耳机，48dB 深度降噪，36 小时续航\n\n补充要求：冷调极简科技感');
  });

  it('drives sales (spoken) branch independently without requiring product image', async () => {
    const project = makeCommerceProject('sales', 'p-sales');
    harness.projects = [project];
    const commands = createStudioCommands('p-sales');
    useCommerceWorkflowHost(project, commands);
    harness.effectCleanup = flushMountEffects();

    expect(getCanvasWorkflowStatus('p-sales')).toMatchObject({
      kind: 'sales',
      ready: true,
      spokenReady: true,
      ratio: '9:16',
    });

    expect(startCanvasWorkflowSingle('p-sales', {
      operationId: 'op-sales-spoken',
      kind: 'sales',
      stage: 'spoken',
      title: '',
      brief: '便携即热饮水机，3 秒速热，差旅宿舍通用',
    })).toBe(true);

    await new Promise((resolve) => setTimeout(resolve, 25));

    const run = getCanvasWorkflowRun('op-sales-spoken');
    expect(run).toMatchObject({
      stage: 'done',
      audioUrl: '/storage/p-sales-voice.mp3',
      textExcerpt: '节点文本产出:p-sales-spoken',
    });
    expect(commands.runText).toHaveBeenCalledWith('p-sales-spoken', expect.any(AbortSignal));
    expect(commands.run).toHaveBeenCalledWith('p-sales-voice', expect.any(AbortSignal));
  });
});
