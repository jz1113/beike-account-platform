import { describe, expect, it, test, vi } from 'vitest';
import {
  alignSelectedNodes,
  autoArrangeCanvasNodes,
  distributeSelectedNodes,
} from './canvasAlignment';
import { appendNodeRun, canvasStackLeaders, connectionError, editCanvasFrameConnection, getNodeInputPorts, getNodeOutputPorts, rollbackNodeRun, syncEdgesWithNodeReferences } from "../model/canvasGraph";
import { canvasConnectionGeometry } from './canvasConnectionGeometry';
import { loadCanvasGenerationModels } from './canvasNodeFactory';
import { editTimelineClip, snapTimelineTime, timelineRanges } from './canvasVideoFrame';
import { studioSceneToCanvasGraph, syncCanvasGraphToStudioScene } from "../model/studioSceneAdapter";
import type { CanvasNode, CanvasTimelineClip } from "../model/types";

vi.mock('@client/shared/api/gatewayClient', () => ({
  getGatewayClientBaseUrl: (selection: string) => selection === 'metaso-choice' ? 'https://metaso.cn/api' : 'https://api.minimax.cn',
}));
vi.mock('@client/shared/models/modalityPreferences', () => ({
  modalityPickerSelections: () => [
    { id: 'metaso-choice', modelId: 'MiniMax-H3', name: 'H3 · 秘塔' },
    { id: 'official-choice', modelId: 'MiniMax-H3', name: 'H3 · 官方' },
  ],
}));

describe('canvasGraph model tests', () => {
  const baseNode: CanvasNode = {
    id: 'node-1',
    type: 'image',
    x: 0,
    y: 0,
    width: 200,
    height: 200,
    imageUrl: 'https://example.com/test.png',
    createdAt: Date.now(),
  };

  it('correctly provides output and input ports for nodes', () => {
    const promptNode: CanvasNode = {
      ...baseNode,
      id: 'p-1',
      type: 'prompt',
      content: 'a cinematic cat',
    };
    const outPorts = getNodeOutputPorts(promptNode);
    expect(outPorts.length).toBe(1);
    expect(outPorts[0].type).toBe('prompt');

    const drawingNode: CanvasNode = {
      ...baseNode,
      id: 'd-1',
      type: 'drawing',
      generationKind: 'video',
    };
    const inPorts = getNodeInputPorts(drawingNode);
    expect(inPorts.some(p => p.id === 'input-first-frame')).toBe(true);
    expect(inPorts.some(p => p.id === 'input-video-ref')).toBe(true);
  });

  it('syncs edges with node referenceNodeIds', () => {
    const sourceNode: CanvasNode = { ...baseNode, id: 'src-1' };
    const targetNode: CanvasNode = {
      ...baseNode,
      id: 'tgt-1',
      type: 'drawing',
      referenceNodeIds: ['src-1'],
    };

    const edges = syncEdgesWithNodeReferences([sourceNode, targetNode]);
    expect(edges.length).toBe(1);
    expect(edges[0].sourceNodeId).toBe('src-1');
    expect(edges[0].targetNodeId).toBe('tgt-1');
  });

  it('draws both frame connections from distinct points on the stack and restores their image anchors when expanded', () => {
    const leader = { ...baseNode, id: 'wide', x: 20, y: 50, groupId: 'shots', isFoldLeader: true };
    const member = { ...baseNode, id: 'close-up', x: 260, y: 80, groupId: 'shots', foldedInGroupId: 'shots' };
    const video: CanvasNode = {
      ...baseNode, id: 'video', x: 500, width: 444, type: 'drawing', generationKind: 'video', imageUrl: undefined,
      drawing: { model: '', aspect: '16:9', quality: '480P', count: 1, references: [], refMode: 'first_last_frame' },
      referenceNodeIds: [member.id, leader.id], videoFrameNodes: { first: member.id, last: leader.id },
    };
    const folded = [leader, member, video];
    const byId = new Map(folded.map(node => [node.id, node]));
    const stacks = canvasStackLeaders(folded);
    const first = canvasConnectionGeometry(member, video, byId, stacks);
    const last = canvasConnectionGeometry(leader, video, byId, stacks);
    expect(first).toMatchObject({ stack: leader, a: { x: 220, y: 114 }, input: { id: 'input-first-frame' } });
    expect(last).toMatchObject({ stack: leader, a: { x: 220, y: 186 }, input: { id: 'input-last-frame' } });
    expect(syncEdgesWithNodeReferences(folded).map(({ sourceNodeId, targetHandle }) => [sourceNodeId, targetHandle])).toEqual([
      ['close-up', 'input-first-frame'], ['wide', 'input-last-frame'],
    ]);

    const expanded = { ...member, foldedInGroupId: undefined };
    const expandedStacks = canvasStackLeaders([leader, expanded, video]);
    byId.set(expanded.id, expanded);
    expect(canvasConnectionGeometry(expanded, video, byId, expandedStacks)).toMatchObject({
      a: { x: 460, y: 180 }, b: first?.b, input: first?.input,
    });
    expect(canvasConnectionGeometry(leader, video, byId, expandedStacks)).toMatchObject({
      a: { x: 220, y: 150 }, b: last?.b, input: last?.input,
    });
    expect(expandedStacks.size).toBe(0);
  });

  it('keeps hidden or unrelated folded sources out of the frame connection rendering', () => {
    const leader = { ...baseNode, id: 'leader', groupId: 'shots', isFoldLeader: true };
    const folded = { ...baseNode, id: 'folded', groupId: 'shots', foldedInGroupId: 'shots' };
    const target: CanvasNode = { ...baseNode, id: 'target', referenceNodeIds: [folded.id] };
    const nodes = [leader, folded, target];
    const byId = new Map(nodes.map(node => [node.id, node]));
    const stacks = canvasStackLeaders(nodes);
    expect(canvasConnectionGeometry(folded, target, byId, stacks)).toBeUndefined();
    expect(canvasConnectionGeometry({ ...leader, layerHidden: true }, target, byId, stacks)).toBeUndefined();
    expect(canvasConnectionGeometry(leader, { ...target, foldedInGroupId: 'shots' }, byId, stacks)).toBeUndefined();
  });

  it('reconnects and disconnects one folded frame without changing its sibling or prompt', () => {
    const leader = { ...baseNode, id: 'wide', groupId: 'shots', isFoldLeader: true };
    const member = { ...baseNode, id: 'close-up', groupId: 'shots', foldedInGroupId: 'shots' };
    const spare = { ...baseNode, id: 'spare' };
    const prompt: CanvasNode = { ...baseNode, id: 'prompt', type: 'prompt', content: 'A smooth transition' };
    const video: CanvasNode = {
      ...baseNode, id: 'video', type: 'drawing', generationKind: 'video',
      drawing: { model: '', aspect: '16:9', quality: '480P', count: 1, references: [], refMode: 'first_last_frame' },
      referenceNodeIds: [member.id, leader.id, prompt.id], videoFrameNodes: { first: member.id, last: leader.id },
    };
    const nodes = [leader, member, spare, prompt, video];
    const edges = syncEdgesWithNodeReferences(nodes);
    const project = { id: 'stack', title: 'Stack', createdAt: 1, updatedAt: 1, nodes, edges };
    const scene = syncCanvasGraphToStudioScene(project);
    const first = { from: member.id, to: video.id, role: 'first' } as const;
    const last = { from: leader.id, to: video.id, role: 'last' } as const;

    expect(editCanvasFrameConnection(project, first, leader.id)).toEqual({ error: 'canvasNodes.connectionValidation.duplicate' });
    const replaced = editCanvasFrameConnection(project, first, spare.id);
    if ('error' in replaced) throw new Error(replaced.error);
    expect(replaced.edges?.[0]).toMatchObject({ id: edges[0].id, sourceNodeId: spare.id, targetHandle: 'input-first-frame' });
    expect(replaced.edges?.[1]).toBe(edges[1]);
    expect(replaced.edges?.[2]).toBe(edges[2]);
    expect(editCanvasFrameConnection(replaced, first)).toEqual({ error: 'canvasNodes.connectionValidation.missingEdge' });

    const reconnected = editCanvasFrameConnection(replaced, { ...first, from: spare.id }, member.id);
    if ('error' in reconnected) throw new Error(reconnected.error);
    expect(reconnected.edges).toEqual(edges);
    const saved = syncCanvasGraphToStudioScene({ ...project, ...reconnected, studioScene: scene });
    expect(saved.connections).toEqual(scene.connections);
    expect(studioSceneToCanvasGraph(saved).nodes.find(node => node.id === video.id)).toMatchObject({
      referenceNodeIds: [member.id, leader.id, prompt.id], videoFrameNodes: { first: member.id, last: leader.id },
    });

    const detached = editCanvasFrameConnection(reconnected, last);
    if ('error' in detached) throw new Error(detached.error);
    expect(detached.edges).toEqual([edges[0], edges[2]]);
    expect(detached.nodes.find(node => node.id === video.id)).toMatchObject({
      referenceNodeIds: [member.id, prompt.id], videoFrameNodes: { first: member.id, last: undefined },
    });
  });

  it('manages node execution runs history correctly', () => {
    const node: CanvasNode = { ...baseNode };
    const patch1 = appendNodeRun(node, {
      imageUrl: 'https://example.com/v1.png',
      prompt: 'v1 prompt',
      status: 'success',
    });

    const updatedNode: CanvasNode = { ...node, ...patch1 };
    expect(updatedNode.runs?.length).toBe(1);
    expect(updatedNode.activeRunIndex).toBe(0);
    expect(updatedNode.imageUrl).toBe('https://example.com/v1.png');

    const patch2 = appendNodeRun(updatedNode, {
      imageUrl: 'https://example.com/v2.png',
      prompt: 'v2 prompt',
      status: 'success',
    });

    const secondNode: CanvasNode = { ...updatedNode, ...patch2 };
    expect(secondNode.runs?.length).toBe(2);
    expect(secondNode.imageUrl).toBe('https://example.com/v2.png');

    // Rollback to previous version
    const rollbackPatch = rollbackNodeRun(secondNode, 1);
    expect(rollbackPatch).not.toBeNull();
    expect(rollbackPatch?.imageUrl).toBe('https://example.com/v1.png');
    expect(rollbackPatch?.activeRunIndex).toBe(1);
  });

  it('detects cyclic dependencies and self-connections', () => {
    const n1: CanvasNode = { ...baseNode, id: 'n1', type: 'drawing' };
    const n2: CanvasNode = { ...baseNode, id: 'n2', type: 'drawing', referenceNodeIds: ['n1'] };

    expect(connectionError([n1, n2], 'n1', 'n1')).toBe('canvasNodes.connectionValidation.self');
    expect(connectionError([n1, n2], 'n2', 'n1')).toBe('canvasNodes.connectionValidation.cycle');
  });

  it('detects a cycle that only exists in edges', () => {
    const source: CanvasNode = { ...baseNode, id: 'src', type: 'drawing' };
    const target: CanvasNode = { ...baseNode, id: 'cmp', type: 'compare' };
    expect(connectionError([source, target], 'src', 'cmp', [
      { sourceNodeId: 'cmp', targetNodeId: 'src' },
    ])).toBe('canvasNodes.connectionValidation.cycle');
  });

  it('checks a cycle through a chain of ten thousand nodes without overflowing the stack', () => {
    const nodes: CanvasNode[] = Array.from({ length: 10_000 }, (_, index) => ({
      ...baseNode, id: `chain-${index}`, type: 'note', referenceNodeIds: index ? [`chain-${index - 1}`] : [],
    }));
    expect(connectionError(nodes, 'chain-9999', 'chain-0')).toBe('canvasNodes.connectionValidation.cycle');
  });
});

describe('canvas video model routes', () => {
  it('keeps two channels of the same model selectable with their own capabilities', () => {
    const options = loadCanvasGenerationModels(true);
    expect(options.map((item) => item.id)).toEqual(['metaso-choice', 'official-choice']);
    expect(options[0].supportedResolutions).toEqual(['480P', '768P', '1080P', '2K']);
    expect(options[0].supportedDurations?.at(-1)).toBe(15);
    expect(options[1].supportedResolutions).toEqual(['720P', '1080P']);
    expect(options[1].supportedDurations?.at(-1)).toBe(15);
  });
});

test('splits and trims a shared 12-second source without changing the media or timeline minimum', () => {
  const clips: CanvasTimelineClip[] = [{ id:'first', url:'/storage/fixture.mp4', duration:12 }];
  expect(editTimelineClip(clips, 0.8, 'split', 'second')).toBe(clips);
  const split = editTimelineClip(clips, 5, 'split', 'second');
  const incoming = editTimelineClip(split, 7, 'in');
  const outgoing = editTimelineClip(incoming, 7, 'out');
  expect(timelineRanges(outgoing).map(({start,end,offset,finish})=>[start,end,offset,finish]))
    .toEqual([[0,5,0,5],[7,9,5,7]]);
  expect(outgoing.map(clip=>clip.url)).toEqual([clips[0].url,clips[0].url]);
});

test('snaps to the nearest boundary within eight screen pixels only while enabled', () => {
  expect(snapTimelineTime(5.15,[0,5,12],40,true)).toBe(5);
  expect(snapTimelineTime(5.15,[0,5,12],40,false)).toBe(5.15);
  expect(snapTimelineTime(5.25,[0,5,12],40,true)).toBe(5.25);
});

describe('canvasAlignment tests', () => {
  const nodeA: CanvasNode = {
    id: 'a',
    type: 'image',
    x: 100,
    y: 50,
    width: 200,
    height: 150,
    createdAt: Date.now(),
  };

  const nodeB: CanvasNode = {
    id: 'b',
    type: 'image',
    x: 400,
    y: 120,
    width: 200,
    height: 150,
    createdAt: Date.now(),
  };

  const nodeC: CanvasNode = {
    id: 'c',
    type: 'image',
    x: 800,
    y: 200,
    width: 200,
    height: 150,
    createdAt: Date.now(),
  };

  it('aligns nodes to left correctly', () => {
    const patches = alignSelectedNodes([nodeA, nodeB, nodeC], ['a', 'b', 'c'], 'left');
    expect(patches['b']?.x).toBe(100);
    expect(patches['c']?.x).toBe(100);
    expect(patches['a']).toBeUndefined(); // already at minX 100
  });

  it('aligns nodes to top correctly', () => {
    const patches = alignSelectedNodes([nodeA, nodeB], ['a', 'b'], 'top');
    expect(patches['b']?.y).toBe(50);
  });

  it('distributes nodes horizontally with equal spacing', () => {
    const patches = distributeSelectedNodes([nodeA, nodeB, nodeC], ['a', 'b', 'c'], 'horizontal');
    expect(patches['b']?.x).toBe(450);
  });

  it('auto arranges nodes hierarchically based on referenceNodeIds', () => {
    const inputPrompt: CanvasNode = { ...nodeA, id: 'prompt-1', type: 'prompt' };
    const middleImage: CanvasNode = { ...nodeB, id: 'gen-img-1', type: 'drawing', referenceNodeIds: ['prompt-1'] };
    const finalVideo: CanvasNode = { ...nodeC, id: 'gen-vid-1', type: 'drawing', referenceNodeIds: ['gen-img-1'] };

    const patches = autoArrangeCanvasNodes([inputPrompt, middleImage, finalVideo]);
    const x0 = patches['prompt-1']?.x ?? inputPrompt.x;
    const x1 = patches['gen-img-1']?.x ?? middleImage.x;
    const x2 = patches['gen-vid-1']?.x ?? finalVideo.x;

    expect(x1).toBeGreaterThan(x0);
    expect(x2).toBeGreaterThan(x1);
  });

  it('returns when edges contain a cycle', () => {
    const patches = autoArrangeCanvasNodes([nodeA, nodeB], [
      { id: 'e1', sourceNodeId: 'a', targetNodeId: 'b', createdAt: 1 },
      { id: 'e2', sourceNodeId: 'b', targetNodeId: 'a', createdAt: 1 },
    ]);
    expect(patches.a?.x).toBeTypeOf('number');
    expect(patches.b?.x).toBeTypeOf('number');
  });
});
