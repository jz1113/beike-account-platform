import { describe, expect, it } from 'vitest';
import { buildQuickCanvasNode } from "./canvasQuickNode";
import { copyCanvasSpecialized } from "../model/canvasNodeDefaults";
import { persistCanvasMedia } from "./canvasNodeFactory";
import { canConnect, canReference, connectionError, getNodeInputPorts, getNodeOutputPorts, rollbackNodeRun } from "../model/canvasGraph";
import { studioSceneToCanvasGraph, syncCanvasGraphToStudioScene } from "../model/studioSceneAdapter";
import { retireCanvasPromptNode } from "../model/retiredVideoPrompt";
import { formatMentionDisplayLabel } from '@client/shared/prompt-bar/promptMentionDom';
import { resolveSubjectByMention } from '@client/shared/prompt-bar/promptMentions';
import type { CanvasNode, CanvasProject } from "../model/types";

function legacyOptimizerNode(id: string): CanvasNode {
  return {
    id,
    type: 'prompt',
    studioSubType: 'video-prompt-optimizer',
    title: '视频提示词优化',
    defaultTitleKind: 'video-prompt-optimizer',
    x: 480, y: 100, width: 300, height: 260, createdAt: 1,
    drawing: {
      model: 'wan3.0-video', quality: '720P', aspect: '16:9', count: 1,
      duration: 5, refMode: 'omni', audio: true, references: [],
    },
  };
}

it('rejects a video too large for the upload endpoint before reading media metadata', async () => {
  const video = new File([], 'reference.mp4', { type: 'video/mp4' });
  Object.defineProperty(video, 'size', { value: 63 * 1024 * 1024 + 1 });
  await expect(persistCanvasMedia(video, 0, 0)).rejects.toMatchObject({
    localized: { key: 'canvasMedia.uploadSizeLimit', params: { size: 63 } },
  });
});



describe('buildQuickCanvasNode & 桥豆麻衣酱 1:1 节点与连接规则', () => {
  it('创建图片与视频生成节点时使用桥豆麻衣酱 1:1 精确几何尺寸 (250x250 / 444x250)', () => {
    const imgNode = buildQuickCanvasNode('image-generation', { x: 400, y: 300 });
    expect(imgNode.type).toBe('drawing');
    expect(imgNode.generationKind).toBe('image');
    expect(imgNode.title).toBe('图片');
    expect(imgNode.width).toBe(250);
    expect(imgNode.height).toBe(250);
    expect(imgNode.x).toBe(275);
    expect(imgNode.y).toBe(175);

    const vidNode = buildQuickCanvasNode('video-generation', { x: 500, y: 300 });
    expect(vidNode.type).toBe('drawing');
    expect(vidNode.generationKind).toBe('video');
    expect(vidNode.title).toBe('视频');
    expect(vidNode.width).toBe(444);
    expect(vidNode.height).toBe(250);
    expect(vidNode.drawing?.refMode).toBe('omni');
    expect(vidNode.drawing?.quality).toBe('480P');
    expect(vidNode.drawing?.aspect).toBe('adaptive');
  });

  it('支持画布节点类型的创建与 studioSubType 映射', () => {
    const storyboard = buildQuickCanvasNode('storyboard-node', { x: 100, y: 100 });
    expect(storyboard.type).toBe('prompt');
    expect(storyboard.studioSubType).toBe('storyboard-node');
    expect(storyboard.storyboardShots).toEqual([]);
    expect([storyboard.width, storyboard.height]).toEqual([600, 500]);

    const timeline = buildQuickCanvasNode('video-timeline', { x: 100, y: 100 });
    expect(timeline.type).toBe('drawing');
    expect(timeline.studioSubType).toBe('video-timeline');

    const doodle = buildQuickCanvasNode('doodle-canvas', { x: 100, y: 100 });
    expect(doodle.type).toBe('drawing');
    expect(doodle.studioSubType).toBe('doodle-canvas');
  });

  it('保留智能搭建的导演台身份，以及拆解节点的待查回执', () => {
    const director = buildQuickCanvasNode('smart-build', { x: 500, y: 300 });
    const analysis = {
      ...buildQuickCanvasNode('video-analyze', { x: 900, y: 300 }),
      textOperationId: 'pending-analysis',
      textRecoveryRequired: true,
    };
    const project: CanvasProject = { id: 'priority-test', title: '专用节点', createdAt: 1, updatedAt: 1, nodes: [director, analysis] };
    const graph = studioSceneToCanvasGraph(syncCanvasGraphToStudioScene(project));
    expect(graph.nodes[0]).toMatchObject({studioSubType:'director-3d', specialized:{smartBuild:true},width:260,height:260});
    expect(graph.nodes[1]).toMatchObject({studioSubType:'video-analyze', textOperationId:'pending-analysis',textRecoveryRequired:true});
    expect(getNodeInputPorts(graph.nodes[1])[0].type).toBe('video');
    expect(getNodeOutputPorts(graph.nodes[1])[0].type).toBe('prompt');
  });

  it('复制 RH 节点时保留参数来源并隔离旧任务回执', () => {
    const settings = copyCanvasSpecialized({
      operation:'original',taskId:'paid-task',taskStatus:'pending',
      fields:[{nodeId:'12',fieldName:'image',fieldValue:'',sourceId:'a'}],
    },new Map([['a','a-copy']]));
    expect(settings).toMatchObject({operation:undefined,taskId:undefined,taskStatus:undefined,fields:[{sourceId:'a-copy'}]});
  });

  it('切换历史配音时恢复音频地址并在画布重开后保留所选版本', () => {
    const studioScene: NonNullable<CanvasProject['studioScene']> = {
      nodes: [{ id: 'speech', type: 'gen-speech', content: 'local-asset://new-audio',
        settings: { generationVersions: [
          { id: 'old', mediaType: 'audio', content: 'local-asset://old-audio' },
          { id: 'new', mediaType: 'audio', content: 'local-asset://new-audio' },
        ], activeGenerationVersionIndex: 1 } }],
      connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
    };
    const graph = studioSceneToCanvasGraph(studioScene);
    const speech = graph.nodes[0];
    const patch = rollbackNodeRun(speech, 0);
    expect(patch).toMatchObject({ audioUrl: 'local-asset://old-audio', imageUrl: undefined });
    const saved = syncCanvasGraphToStudioScene({ ...graph, nodes: [{ ...speech, ...patch }], studioScene,
      id: 'speech-test', title: '配音历史', createdAt: 1, updatedAt: 2 });
    expect(studioSceneToCanvasGraph(saved).nodes[0]).toMatchObject({ audioUrl: 'local-asset://old-audio', activeRunIndex: 0 });
  });

  it('将原生视频抽帧节点的输出作为图片传递，并保留参考视频', () => {
    const node = {
      ...buildQuickCanvasNode('video-input', { x: 500, y: 300 }),
      imageUrl: '/storage/local/frame.jpg',
      videoUrl: '/storage/local/video.mp4',
    };
    const project: CanvasProject = { id: 'tool-test', title: '节点测试', createdAt: 1, updatedAt: 1, nodes: [node] };
    const scene = syncCanvasGraphToStudioScene(project);
    const restored = studioSceneToCanvasGraph(scene).nodes[0];
    expect(restored).toMatchObject({ studioSubType: 'video-input', imageUrl: node.imageUrl, videoUrl: node.videoUrl });
    expect(canReference(restored)).toBe(true);
    expect(getNodeInputPorts(restored)[0].type).toBe('video');
    expect(getNodeOutputPorts(restored)[0].type).toBe('image');
  });

  it('允许文本/提示词节点与音频节点既作为上游输出、也作为下游输入连接目标', () => {
    const imgNode = buildQuickCanvasNode('image-generation', { x: 100, y: 100 }, { id: 'img-1' });
    imgNode.imageUrl = '/uploads/shot1.png';
    const optimizer = legacyOptimizerNode('opt-1');
    const vidNode = buildQuickCanvasNode('video-generation', { x: 900, y: 100 }, { id: 'vid-1' });
    const audioNode = buildQuickCanvasNode('audio', { x: 900, y: 380 }, { id: 'aud-1' });

    expect(canConnect(imgNode)).toBe(true);
    expect(canConnect(optimizer)).toBe(true);
    expect(canConnect(audioNode)).toBe(true);

    expect(getNodeInputPorts(optimizer).length).toBeGreaterThan(0);
    expect(getNodeOutputPorts(optimizer).length).toBeGreaterThan(0);
    expect(getNodeInputPorts(audioNode).length).toBeGreaterThan(0);

    const nodes = [imgNode, optimizer, vidNode, audioNode];
    expect(connectionError(nodes, 'img-1', 'opt-1')).toBe('');
    expect(connectionError(nodes, 'opt-1', 'vid-1')).toBe('');
    expect(connectionError(nodes, 'opt-1', 'aud-1')).toBe('');
  });

  it('文本节点可连接文本、表格编辑、绘画、视频、3D 和音频节点', () => {
    const sourceText = buildQuickCanvasNode('prompt', { x: 100, y: 200 }, { id: 'src-text' });
    sourceText.content = '第一场：雨夜街头，霓虹灯映照在水洼中。';
    const quickTargetKinds = [
      'prompt',
      'table-editor-node',
      'image-generation',
      'video-generation',
      'gen-3d',
      'audio',
    ] as const;

    for (const kind of quickTargetKinds) {
      const target = buildQuickCanvasNode(kind, { x: 520, y: 200 }, { id: `target-${kind}` });
      expect(getNodeInputPorts(target).length).toBeGreaterThan(0);
      expect(connectionError([sourceText, target], sourceText.id, target.id)).toBe('');
    }
  });

  it('绘画节点支持快速接入文本、绘画、视频、音频、对比节点', () => {
    const sourceImageGen = buildQuickCanvasNode('image-generation', { x: 100, y: 200 }, { id: 'src-drawing' });
    const quickTargetKinds = [
      'prompt',
      'image-generation',
      'video-generation',
      'audio',
      'compare',
    ] as const;

    for (const kind of quickTargetKinds) {
      const target = buildQuickCanvasNode(kind, { x: 520, y: 200 }, { id: `img-target-${kind}` });
      expect(getNodeInputPorts(target).length).toBeGreaterThan(0);
      expect(connectionError([sourceImageGen, target], sourceImageGen.id, target.id)).toBe('');
    }
  });

  it('将历史 Agent 节点转换为文本节点并保留内容和连线', () => {
    const source = { ...buildQuickCanvasNode('prompt', { x: 0, y: 0 }, { id: 'source' }), content: '分析结果', textPrompt: '分析要求' };
    const target = buildQuickCanvasNode('prompt', { x: 500, y: 0 }, { id: 'target' });
    const edges = [{ id: 'edge', sourceNodeId: source.id, targetNodeId: target.id }];
    const project: CanvasProject = { id: 'legacy-agent', title: '历史画布', createdAt: 1, updatedAt: 1, nodes: [source, target], edges };
    const scene = syncCanvasGraphToStudioScene(project);
    scene.nodes[0].type = 'custom-agent';

    const graph = studioSceneToCanvasGraph(scene);
    expect(graph.nodes[0]).toMatchObject({ id: source.id, type: 'prompt', content: source.content, textPrompt: source.textPrompt });
    expect(graph.nodes[0].studioSubType).toBeUndefined();
    expect(graph.edges).toHaveLength(1);

    const saved = syncCanvasGraphToStudioScene({ ...project, ...graph, studioScene: scene });
    expect(saved.nodes[0].type).toBe('text-node');
    expect(saved.connections).toEqual(scene.connections);
  });

  it('将历史裁剪重绘和无缝拼回节点转换为普通节点并保留连线', () => {
    const project: CanvasProject = {
      id: 'legacy-image-tools', title: '历史画布', createdAt: 1, updatedAt: 1, nodes: [],
    };
    const scene = syncCanvasGraphToStudioScene(project);
    scene.nodes = [
      { id: 'crop', type: 'inpaint-crop', prompt: '修改画面细节' },
      { id: 'stitch', type: 'inpaint-stitch', imageUrl: '/uploads/result.png', settings: { beikeNativeTool: true } },
    ];
    scene.connections = [{ id: 'edge', from: 'crop', to: 'stitch' }];

    const graph = studioSceneToCanvasGraph(scene);
    expect(graph.nodes[0]).toMatchObject({ type: 'prompt', content: '修改画面细节' });
    expect(graph.nodes[1]).toMatchObject({ type: 'image', imageUrl: '/uploads/result.png', referenceNodeIds: ['crop'] });
    expect(graph.nodes.every(node => node.studioSubType === undefined)).toBe(true);

    const saved = syncCanvasGraphToStudioScene({ ...project, ...graph, studioScene: scene });
    expect(saved.nodes.map(node => node.type)).toEqual(['text-node', 'input-image']);
    expect(saved.connections).toEqual(scene.connections);
  });

  it('在 studioSceneAdapter 中无损往返同步 studioSubType 与 storyboardShots', () => {
    const storyboard = buildQuickCanvasNode('storyboard-node', { x: 300, y: 200 }, { id: 'sb-1' });
    storyboard.storyboardShots = [{ id: 'shot-1', shotNumber: 'S1', cameraAngle: '中景', movement: '缓推', description: '进门' }];
    const chart = { ...buildQuickCanvasNode('storyboard-chart-node', { x: 1100, y: 200 }, { id: 'chart' }),
      storyboardChart: { columns: 4, rowHeight: 128 } };
    const project: CanvasProject = {
      id: 'proj-1',
      title: '测试画布',
      createdAt: Date.now(),
      updatedAt: Date.now(),
      nodes: [storyboard, chart],
      edges: [],
    };

    const scene = syncCanvasGraphToStudioScene(project);
    const restored = studioSceneToCanvasGraph(scene);
    const restoredSb = restored.nodes.find((n) => n.id === 'sb-1');

    expect(restoredSb?.studioSubType).toBe('storyboard-node');
    expect(restoredSb?.storyboardShots).toEqual(storyboard.storyboardShots);
    expect(restored.nodes.find(n=>n.id==='chart')).toMatchObject({studioSubType:'storyboard-chart-node',storyboardChart:chart.storyboardChart});
  });

  it('旧优化节点转为普通文本，保留已编辑的稿件、图片连线和下游视频引用', () => {
    const old = legacyOptimizerNode('old-node');
    old.promptOptimization = { original: '原提示词', optimized: '模型稿', draft: '用户编辑稿' };
    old.referenceNodeIds = ['source-image'];
    const text = retireCanvasPromptNode(old);
    const image = buildQuickCanvasNode('image-generation', { x: 0, y: 0 }, { id: 'source-image' });
    const video = buildQuickCanvasNode('video-generation', { x: 700, y: 0 }, { id: 'video' });
    video.referenceNodeIds = [text.id];
    const project: CanvasProject = { id: 'old-project', title: '历史画布', nodes: [image, text, video], createdAt: 1, updatedAt: 1 };
    const restored = studioSceneToCanvasGraph(syncCanvasGraphToStudioScene(project));
    expect(restored.nodes.find(node => node.id === text.id)).toMatchObject({ type: 'prompt', content: '用户编辑稿', referenceNodeIds: ['source-image'] });
    expect(restored.nodes.find(node => node.id === text.id)?.studioSubType).toBeUndefined();
    expect(restored.nodes.find(node => node.id === video.id)?.referenceNodeIds).toContain(text.id);
  });

  it('打开旧画布后视频直接继承参数和媒体连线，文本只保留用户稿件', () => {
    const project = {
      nodes: [
        { id: 'ref', type: 'input-image', content: '/reference.png' },
        { id: 'old', type: 'text-node', nodeName: '镜头要求', beikePromptOptimization: { draft: '缓慢推进' },
          settings: { beikePromptCompiler: true, model: 'beike:video:model-A', duration: '8s' } },
        { id: 'out', type: 'gen-video', settings: { beikeCompilerSource: 'old', beikeVideoModelOverride: 'beike:video:my-model' } },
      ],
      connections: [{ id: 'media', from: 'ref', to: 'old' }, { id: 'draft', from: 'old', to: 'out' }],
      groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
    };
    const graph = studioSceneToCanvasGraph(project);
    expect(graph.nodes.find(node => node.id === 'old')).toMatchObject({ type: 'prompt', title: '镜头要求', content: '缓慢推进' });
    expect(graph.nodes.find(node => node.id === 'out')).toMatchObject({
      drawing: { model: 'my-model', duration: 8 }, referenceNodeIds: ['old', 'ref'],
    });
    expect(graph.edges.filter(edge => edge.sourceNodeId === 'ref' && edge.targetNodeId === 'out')).toHaveLength(1);
  });

  it('画布 @主体 引用胶囊将原始文件名与 @图片1 统一解析并格式化为「图片 1」', () => {
    expect(formatMentionDisplayLabel('图片1')).toBe('图片 1');
    expect(formatMentionDisplayLabel('视频2')).toBe('视频 2');
    expect(formatMentionDisplayLabel('文本1')).toBe('文本 1');

    const refUrl = '/uploads/294bdd47ce11665d6b0113f7d8a978f3.png';
    const subjects = [
      { id: 'canvas-ref-0', name: '图片1', url: refUrl },
      { id: '294bdd47ce11665d6b0113f7d8a978f3', name: '图片1', url: refUrl },
      { id: 'text-ref-0', name: '文本1', url: 'text:node-txt-1' },
    ];

    const byIndex = resolveSubjectByMention('@图片1', subjects, [refUrl]);
    expect(byIndex?.name).toBe('图片1');
    expect(formatMentionDisplayLabel(byIndex?.name || '')).toBe('图片 1');

    const byRawHash = resolveSubjectByMention('@294bdd47ce11665d6b0113f7d8a978f3', subjects, [refUrl]);
    expect(byRawHash?.name).toBe('图片1');
    expect(byRawHash?.url).toBe(refUrl);

    const byTextRef = resolveSubjectByMention('@文本1', subjects, [refUrl]);
    expect(byTextRef?.name).toBe('文本1');
    expect(formatMentionDisplayLabel(byTextRef?.name || '')).toBe('文本 1');
  });
});
