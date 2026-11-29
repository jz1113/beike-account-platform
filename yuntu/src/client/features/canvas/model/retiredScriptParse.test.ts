import { expect, it } from 'vitest';
import { normalizeCanvasProjects } from '../store/canvasProjectDefaults';
import { studioSceneToCanvasGraph, syncCanvasGraphToStudioScene } from './studioSceneAdapter';
import type { CanvasNode, CanvasProject, StudioScene } from './types';

const result = '镜头 1 · 台灯亮起\n静帧：暖光台灯特写\n视频：镜头缓推';
const specialized = { scriptRows: [{ scene: '台灯亮起', imagePrompt: '暖光台灯特写', videoPrompt: '镜头缓推' }] };

it('opens a legacy Studio parser as text and retains its references, result and original operation metadata', () => {
  const scene: StudioScene = {
    nodes: [
      { id: 'source', type: 'text-node', content: '上游剧本' },
      { id: 'legacy', type: 'script-parse', prompt: '原始草稿', nodeName: '自定义节点名',
        isGenerating: true, beikeTextOperationId: 'prior-parse', beikeTextRecoveryRequired: true, settings: { beikeSpecialized: specialized } },
      { id: 'storyboard', type: 'storyboard-node', settings: { storyboardShots: [{ id: 's1', shotNumber: '1' }] } },
    ],
    connections: [{ id: 'from-source', from: 'source', to: 'legacy' }, { id: 'to-storyboard', from: 'legacy', to: 'storyboard' }],
    groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
  };
  const graph = studioSceneToCanvasGraph(scene);
  const legacy = graph.nodes[1];
  expect(legacy).toMatchObject({ type: 'prompt', title: '自定义节点名', content: result, textPrompt: '原始草稿', referenceNodeIds: ['source'] });
  expect(legacy.studioSubType).toBeUndefined();
  expect(legacy.textRecoveryRequired).toBeUndefined();
  expect(legacy.textOperationId).toBeUndefined();
  expect(graph.nodes[2]).toMatchObject({ studioSubType: 'storyboard-node', referenceNodeIds: ['legacy'] });

  const saved = syncCanvasGraphToStudioScene({ id: 'test', title: '场景', createdAt: 1, updatedAt: 1, studioScene: scene, ...graph });
  expect(saved.nodes[1]).toMatchObject({
    type: 'text-node',
    settings: { text: result, beikeSpecialized: specialized, beikeRetiredScriptOperation: { id: 'prior-parse' } },
  });
  expect(saved.connections).toEqual(scene.connections);
});

it('keeps the native draft and changes only the retired parser’s input port', () => {
  const source: CanvasNode = { id: 'source', type: 'prompt', x: 0, y: 0, width: 250, height: 250, createdAt: 1 };
  const legacy = { ...source, id: 'legacy', studioSubType: 'script-parse', title: '脚本解析', textPrompt: '未解析的手稿', referenceNodeIds: ['source'] } as unknown as CanvasNode;
  const audio: CanvasNode = { ...source, id: 'audio', type: 'audio', referenceNodeIds: ['source'] };
  const project: CanvasProject = { id: 'test', title: '旧画布', createdAt: 1, updatedAt: 1, nodes: [source, legacy, audio], edges: [
    { id: 'parser-in', sourceNodeId: 'source', targetNodeId: 'legacy', targetHandle: 'input-script' },
    { id: 'audio-in', sourceNodeId: 'source', targetNodeId: 'audio', targetHandle: 'input-script' },
  ] };
  const [normalized] = normalizeCanvasProjects([project]);
  expect(normalized.nodes[1]).toMatchObject({ title: '文本', defaultTitleKind: 'prompt', type: 'prompt', content: '未解析的手稿' });
  expect(normalized.nodes[1].studioSubType).toBeUndefined();
  expect(normalized.edges).toEqual([{ ...project.edges![0], targetHandle: 'input-context' }, project.edges![1]]);
});
