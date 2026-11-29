import { studioEdgeSources, studioIncomingReferences, studioVideoFrameRole, studioVideoFrameRoles } from "./studioConnections";
import { canvasVideoFrameNodes, syncEdgesWithNodeReferences, withCanvasVideoFrameNodes } from "./canvasGraph";
import type { CanvasEdge, CanvasNode, CanvasProject, CanvasStudioGroup, CanvasVideoFrameNodes, StudioScene } from '@client/features/canvas/model/types';
import { asRecord } from './studioNodeValues';
import { retireStudioVideoScene } from './retiredVideoPrompt';
import { projectStudioNode } from './studioNodeImport';
import { canvasNodeToStudioNode } from './studioNodeExport';

export function studioSceneToCanvasGraph(savedScene: StudioScene, now = Date.now()): {
  nodes: CanvasNode[];
  edges: CanvasEdge[];
  viewport: { x: number; y: number; zoom: number };
} {
  const scene = retireStudioVideoScene(savedScene);
  const refs = studioIncomingReferences(scene);
  const frameNodes = new Map<string, CanvasVideoFrameNodes>();
  for (const edge of scene.connections) {
    const role = studioVideoFrameRole(edge);
    if (!role) continue;
    const frames = frameNodes.get(edge.to) ?? {};
    frames[role] ??= edge.from;
    frameNodes.set(edge.to, frames);
  }
  const groups = new Map<string, CanvasStudioGroup>();
  for (const group of scene.groups as CanvasStudioGroup[]) {
    if (!Array.isArray(group?.nodeIds)) continue;
    for (const id of group.nodeIds) if (!groups.has(id)) groups.set(id, group);
  }
  const nodes = scene.nodes.map(raw => {
    const node = projectStudioNode(raw, refs.get(raw.id), groups.get(raw.id), now);
    if (raw.type !== 'gen-video' || !node.drawing) return node;
    const frames = frameNodes.get(node.id);
    if (!frames && asRecord(raw.settings).beikeExplicitVideoFrames !== true) return node;
    const slots = frames?.first && frames.first === frames.last ? { first: frames.first } : frames ?? {};
    return { ...node, drawing: { ...node.drawing, refMode: node.drawing.refMode ?? 'first_last_frame' }, ...withCanvasVideoFrameNodes(node, slots, slots) };
  });
  const rawEdges: CanvasEdge[] = scene.connections.map((conn) => ({
    id: conn.id,
    sourceNodeId: conn.from,
    targetNodeId: conn.to,
  }));
  const edges = syncEdgesWithNodeReferences(nodes, rawEdges);
  const view = scene.view || { x: 0, y: 0, zoom: 1 };
  const zoom = Number.isFinite(view.zoom) ? Math.max(0.1, Math.min(2.5, view.zoom)) : 1;
  return {
    nodes,
    edges,
    viewport: { x: Number.isFinite(view.x) ? view.x : 0, y: Number.isFinite(view.y) ? view.y : 0, zoom },
  };
}

export function syncCanvasGraphToStudioScene(project: CanvasProject): StudioScene {
  const baseScene: StudioScene = project.studioScene || {
    nodes: [],
    connections: [],
    groups: [],
    textBoxes: [],
    strokes: [],
    view: project.viewport || { x: 0, y: 0, zoom: 1 },
  };
  const previousMap = new Map(baseScene.nodes.map((n) => [n.id, n]));
  const byId = new Map(project.nodes.map(node => [node.id, node]));
  const framesByTarget = new Map(project.nodes.map(node => [node.id, canvasVideoFrameNodes(node, byId)]));
  const nodes = project.nodes.map((node) => canvasNodeToStudioNode(
    framesByTarget.get(node.id) ? { ...node, videoFrameNodes: framesByTarget.get(node.id) } : node, previousMap.get(node.id),
  ));
  const prevConnMap = new Map(baseScene.connections.map((c) => [`${c.from}->${c.to}`, c]));
  const prevGroupConnMap = new Map<string, StudioScene['connections'][number]>();
  for (const conn of baseScene.connections) {
    const sources = studioEdgeSources(conn, baseScene);
    if (sources.length <= 1) continue;
    for (const source of sources) {
      const pairKey = `${source}->${conn.to}`;
      if (!prevGroupConnMap.has(pairKey)) prevGroupConnMap.set(pairKey, conn);
    }
  }
  const edgeIds = new Map(project.edges?.map(edge => [`${edge.sourceNodeId}->${edge.targetNodeId}`, edge.id]));
  const connections: StudioScene['connections'] = [];
  const seenPairs = new Set<string>();
  const append = (from: string, to: string, id: string, frames?: CanvasVideoFrameNodes) => {
    const key = `${from}->${to}`;
    if (seenPairs.has(key)) return;
    seenPairs.add(key);
    const previous = prevConnMap.get(key);
    const role = from === frames?.first ? 'first' : from === frames?.last ? 'last' : undefined;
    if (!role) {
      const groupConn = previous ?? prevGroupConnMap.get(key);
      const sources = groupConn ? studioEdgeSources(groupConn, baseScene) : [];
      const targetRefs = byId.get(to)?.referenceNodeIds || [];
      const keepGroup = Boolean(
        groupConn &&
        sources.length > 1 &&
        sources.every((source) =>
          targetRefs.includes(source) && source !== frames?.first && source !== frames?.last,
        ),
      );
      if (keepGroup && groupConn) {
        for (const source of sources) seenPairs.add(`${source}->${to}`);
        connections.push({ ...groupConn });
        return;
      }
    }
    const next: StudioScene['connections'][number] = { ...previous, id, from, to };
    if (role) {
      next.inputType = studioVideoFrameRoles[role];
      delete next.fromGroupId;
      delete next.fromGroupNodeIds;
    } else {
      if (studioVideoFrameRole(next)) delete next.inputType;
      delete next.fromGroupId;
      delete next.fromGroupNodeIds;
    }
    connections.push(next);
  };

  for (const node of project.nodes) {
    const frames = framesByTarget.get(node.id);
    for (const refId of node.referenceNodeIds || []) {
      const key = `${refId}->${node.id}`;
      append(refId, node.id, prevConnMap.get(key)?.id || edgeIds.get(key) || `${project.id}-${refId}-${node.id}`, frames);
    }
  }
  for (const edge of project.edges || []) {
    const target = byId.get(edge.targetNodeId);
    if (framesByTarget.get(edge.targetNodeId) && !target?.referenceNodeIds?.includes(edge.sourceNodeId)) continue;
    const key = `${edge.sourceNodeId}->${edge.targetNodeId}`;
    append(edge.sourceNodeId, edge.targetNodeId, prevConnMap.get(key)?.id || edge.id);
  }

  const groupMembers = new Map<string, CanvasStudioGroup>();
  for (const node of project.nodes) {
    if (!node.groupId) continue;
    const group = groupMembers.get(node.groupId) ?? { id: node.groupId, nodeIds: [] };
    group.nodeIds.push(node.id);
    group.color ??= node.groupColor;
    groupMembers.set(node.groupId, group);
  }
  const oldGroups = new Map((baseScene.groups as CanvasStudioGroup[]).filter(group => group?.id).map(group => [group.id, group]));
  const groups = [...groupMembers.values()].map(group => ({ ...oldGroups.get(group.id), ...group }));
  return { ...baseScene, nodes, connections, groups, view: project.viewport || baseScene.view };
}
