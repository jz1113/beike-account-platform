import { type studioChannels } from '@client/features/canvas/application/studioGeneration';
import { describe,expect,it } from 'vitest';
import { applyStudioTaskResult, normalizeStudioNode, recoverLoadedStudioScene, resolveStableStudioReference, selectStudioModelFor, selectStudioResultModel } from "./studioHostRuntime";
import { reconcileStudioReferenceChanges, remapStudioPromptReferences } from "../model/studioReferenceReconciliation";
import type { StudioScene } from "../model/types";

type StudioNode = StudioScene['nodes'][number];

const mockChannels: ReturnType<typeof studioChannels> = [
  {
    id: 'img-1',
    name: 'NanoBanana Pro',
    kind: 'image',
    route: 'img-route',
    modelId: 'nanobanana-pro',
    metasoH3: false,
    preferred: true,
  },
  {
    id: 'vid-1',
    name: 'Sora 2',
    kind: 'video',
    route: 'vid-route',
    modelId: 'sora-2',
    metasoH3: false,
    preferred: true,
  },
  {
    id: 'chat-1',
    name: 'Gemini Pro',
    kind: 'chat',
    route: 'chat-route',
    modelId: 'gemini-2.5-pro',
    preferred: true,
  },
];

describe('studioHostRuntime', () => {
  it('selects matching model or falls back by kind', () => {
    expect(selectStudioModelFor('gen-image', 'NanoBanana Pro', mockChannels)).toBe('img-1');
    expect(selectStudioModelFor('gen-video', 'unknown-model', mockChannels)).toBe('vid-1');
  });

  it('resolves the model of a restored result without substituting another channel', () => {
    const node = { id: 'clip', type: 'gen-video', settings: {
      model: 'beike:video:vid-route', beikeResultModelRunId: 'run-1',
      generationVersions: [{ id: 'run-1', model: 'sora-2', modelRouteKey: 'vid-route' }],
    } };
    expect(selectStudioResultModel(node, mockChannels)).toBe('vid-1');
    expect(selectStudioResultModel(node, mockChannels.map(channel => ({ ...channel, route: channel.modelId, entryId: channel.route })))).toBe('vid-1');
    expect(selectStudioResultModel(node, mockChannels.map(channel => ({ ...channel, modelId: 'different-model' })))).toBe('');
    expect(selectStudioResultModel({ ...node, settings: { ...node.settings, model: 'sora-2', generationVersions: [{ id: 'run-1' }] } }, mockChannels)).toBe('vid-1');
    expect(normalizeStudioNode(node, []).settings).toMatchObject({ model: 'beike:video:vid-route' });
  });

  it('normalizes studio nodes with channel model and recovers depth-video', () => {
    const raw: StudioNode = {
      id: 'n-1',
      type: 'gen-image',
      x: 100,
      y: 200,
      width: 360,
      height: 460,
      errorMsg: '请先配置 API Key',
      settings: { model: 'old-model' },
    };
    const normalized = normalizeStudioNode(raw, mockChannels);
    expect((normalized.settings as Record<string, unknown>)?.model).toBe('img-1');
    expect(normalized.errorMsg).toBeUndefined();

    const depthNode = normalizeStudioNode(
      {
        id: 'n-2',
        type: 'gen-video',
        x: 0,
        y: 0,
        settings: { beikeOperation: 'depth-video' },
      },
      mockChannels,
    );
    expect((depthNode.settings as Record<string, unknown>)?.model).toBe('beike:depth:video');
  });

  it('remaps prompt @图片N references and reconciles reference order changes', () => {
    const before = [
      { nodeId: 'img-a', mediaType: 'image', position1Based: 1 },
      { nodeId: 'img-b', mediaType: 'image', position1Based: 2 },
    ];
    const after = [
      { nodeId: 'img-b', mediaType: 'image', position1Based: 1 },
      { nodeId: 'img-a', mediaType: 'image', position1Based: 2 },
    ];
    const remapped = remapStudioPromptReferences('Use @图片1 with style of @图片2', before, after);
    expect(remapped).toBe('Use @图片2 with style of @图片1');

    const prevScene: StudioScene = {
      nodes: [
        { id: 'img-a', type: 'input-image', x: 0, y: 0, content: 'https://example.com/a.png' },
        { id: 'img-b', type: 'input-image', x: 0, y: 300, content: 'https://example.com/b.png' },
        {
          id: 'gen-1',
          type: 'gen-image',
          x: 400,
          y: 0,
          prompt: 'Combine @图片1 and @图片2',
        },
      ],
      connections: [
        { id: 'c1', from: 'img-a', to: 'gen-1' },
        { id: 'c2', from: 'img-b', to: 'gen-1' },
      ],
      groups: [],
      strokes: [],
      textBoxes: [],
      view: { x: 0, y: 0, zoom: 1 },
    };

    const nextScene: StudioScene = {
      ...prevScene,
      connections: [
        { id: 'c2', from: 'img-b', to: 'gen-1' },
        { id: 'c1', from: 'img-a', to: 'gen-1' },
      ],
    };

    const reconciled = reconcileStudioReferenceChanges(prevScene, nextScene);
    const genNode = reconciled.nodes.find((n) => n.id === 'gen-1');
    expect(genNode?.prompt).toBe('Combine @图片2 and @图片1');
  });

  it('recovers interrupted generating nodes and applies task completion results', async () => {
    const scene: StudioScene = {
      nodes: [
        {
          id: 'gen-1',
          type: 'gen-image',
          x: 0,
          y: 0,
          isGenerating: true,
          beikePromptReviewPending: true,
          prompt: 'Test prompt',
        },
        {
          id: 'preview-1',
          type: 'preview',
          x: 500,
          y: 0,
        },
      ],
      connections: [{ id: 'c1', from: 'gen-1', to: 'preview-1' }],
      groups: [],
      strokes: [],
      textBoxes: [],
      view: { x: 0, y: 0, zoom: 1 },
    };

    const recovered = recoverLoadedStudioScene('proj-1', scene, mockChannels);
    expect(recovered.nodes[0].isGenerating).toBeFalsy();

    const completedNode = applyStudioTaskResult(
      { ...scene.nodes[0], beikeTaskId: 'task-1' },
      'task-1',
      'https://example.com/out.png',
    );
    expect(completedNode.isGenerating).toBe(false);
    expect(completedNode.imageUrl).toBe('https://example.com/out.png');
    const settings = completedNode.settings as Record<string, unknown>;
    expect(Array.isArray(settings.generationVersions)).toBe(true);

    const stableRef = await resolveStableStudioReference(
      { url: 'https://example.com/out.png', type: 'image' },
      undefined,
      'https://example.com',
    );
    expect(stableRef).toEqual({ type: 'image', url: 'https://example.com/out.png' });
  });

  it('clears saved media failures when reopening nodes with a previous result', () => {
    const failure = '当前节点与已连接的参考素材类型或来源冲突';
    const image = { id: 'keyframe', type: 'gen-image', imageUrl: '/storage/frame.png', errorMsg: failure };
    const versions = [{ id: 'successful-run', originalUrl: '/storage/result.mp4' }];
    const video = {
      id: 'video', type: 'gen-video', beikeLastTaskId: 'failed-run',
      settings: { error: failure, generationVersions: versions, activeGenerationVersionIndex: 0 },
    };
    const noResult = { id: 'empty', type: 'gen-image', errorMsg: failure };
    const pending = { ...image, id: 'pending', isGenerating: true, beikeTaskId: 'active-run' };
    const checkingReceipt = { ...image, id: 'receipt', beikeTaskRecord: { id: 'unconfirmed-run' } };
    const scene: StudioScene = {
      nodes: [image, video, noResult, pending, checkingReceipt], connections: [], groups: [], strokes: [], textBoxes: [],
      view: { x: 0, y: 0, zoom: 1 },
    };

    const [savedImage, savedVideo, empty, running, unconfirmed] = recoverLoadedStudioScene('project', scene, mockChannels).nodes;
    expect(savedImage.imageUrl).toBe(image.imageUrl);
    expect(savedImage.errorMsg).toBeUndefined();
    expect(savedVideo.beikeLastTaskId).toBe('failed-run');
    expect(savedVideo.settings).toMatchObject({ generationVersions: versions, activeGenerationVersionIndex: 0 });
    expect((savedVideo.settings as Record<string, unknown>).error).toBeUndefined();
    expect(empty.errorMsg).toBe(failure);
    expect(running.errorMsg).toBe(failure);
    expect(unconfirmed.errorMsg).toBe(failure);
  });
});
