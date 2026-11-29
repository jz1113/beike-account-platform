import { useEffect, useRef, useState } from 'react';
import { useCanvasStore } from '../store/useCanvasStore';
import { isCanvasRuntimeProjection } from '../store/canvasProjectDefaults';
import { stopStudioTask } from "../application/studioTaskState";
import type { CanvasNode, CanvasEdge, StudioScene } from '../model/types';

export interface CanvasHistorySnapshot {
  nodes: CanvasNode[];
  edges?: CanvasEdge[];
  connections?: StudioScene['connections'];
  editedNodes: CanvasNode[];
  editedEdges?: CanvasEdge[];
  editedConnections?: StudioScene['connections'];
  description?: string;
  typingNodeId?: string;
  at: number;
}

// Editable properties of a canvas node that represent user layout/design changes
const editable: (keyof CanvasNode)[] = [
  'x', 'y', 'width', 'height', 'title', 'content', 'drawing',
  'referenceNodeIds', 'videoFrameNodes', 'layerHidden', 'layerLocked',
  'groupId', 'groupColor', 'isFoldLeader', 'foldedInGroupId', 'foldedCount',
  'compareMode', 'compareSplit', 'compareBeforeUrl', 'compareAfterUrl',
  'previewFit', 'savePrefix', 'saveFormat', 'textHtml',
  'type', 'mediaUpload', 'missingMedia', 'originalFileName', 'imageUrl', 'videoUrl', 'audioUrl', 'resultWidth', 'resultHeight',
  'activeRunIndex',
];

export function useCanvasHistory(projectId: string) {
  const past = useRef<CanvasHistorySnapshot[]>([]);
  const future = useRef<CanvasHistorySnapshot[]>([]);
  const applying = useRef(false);
  const [, refresh] = useState(0);

  useEffect(() => {
    past.current = [];
    future.current = [];
    refresh(n => n + 1);

    return useCanvasStore.subscribe((state, previous) => {
      if (applying.current) return;
      const prevProject = previous.projects.find(p => p.id === projectId);
      const currProject = state.projects.find(p => p.id === projectId);
      if (!prevProject || !currProject || isCanvasRuntimeProjection(currProject) ||
          (prevProject.nodes === currProject.nodes && prevProject.edges === currProject.edges &&
            prevProject.studioScene?.connections === currProject.studioScene?.connections)) return;

      const before = prevProject.nodes;
      const after = currProject.nodes;

      // Check if actual design/layout changes occurred
      const previousConnections = prevProject.studioScene?.connections;
      const currentConnections = currProject.studioScene?.connections;
      const connectionsChanged = previousConnections !== currentConnections &&
        JSON.stringify(previousConnections || []) !== JSON.stringify(currentConnections || []);
      const edgesChanged = connectionsChanged || (prevProject.edges !== currProject.edges &&
        JSON.stringify(prevProject.edges || []) !== JSON.stringify(currProject.edges || []));
      let hasSignificantChange = edgesChanged || before.length !== after.length;
      let typingNodeId: string | undefined;
      if (!hasSignificantChange) {
        const byId = new Map(after.map(node => [node.id, node]));
        for (const a of before) {
          const b = byId.get(a.id);
          if (a === b) continue;
          if (!b) { hasSignificantChange = true; break; }
          if (a.status !== b.status || a.taskId !== b.taskId) continue;
          const diff = editable.filter(key => JSON.stringify(a[key]) !== JSON.stringify(b[key]));
          if (!diff.length) continue;
          typingNodeId = !hasSignificantChange && diff.every(key => key === 'content' || key === 'textHtml') ? a.id : undefined;
          hasSignificantChange = true;
        }
      }

      if (!hasSignificantChange) return;

      const now = Date.now();
      const last = past.current.at(-1);

      // Debounce continuous typing within 600ms
      const isQuickSuccession = last && typingNodeId && typingNodeId === last.typingNodeId &&
        now - last.at < 600 && before === last.editedNodes;
      if (isQuickSuccession) {
        // Keep the earlier "before" snapshot as base point
        last.at = now;
        last.editedNodes = after;
        last.editedEdges = currProject.edges;
      } else {
        past.current = [
          ...past.current.slice(-49),
          {
            nodes: before,
            editedNodes: after,
            editedEdges: currProject.edges,
            edges: prevProject.edges,
            ...(connectionsChanged ? { editedConnections: currentConnections, connections: previousConnections } : {}),
            typingNodeId,
            at: now,
          },
        ];
      }

      future.current = [];
      refresh(n => n + 1);
    });
  }, [projectId]);

  const apply = (undo: boolean) => {
    const from = undo ? past : future;
    const to = undo ? future : past;
    const targetSnapshot = from.current.pop();
    if (!targetSnapshot) return;

    applying.current = true;
    try {
      const currentProject = useCanvasStore.getState().projects.find(p => p.id === projectId);
      if (!currentProject) return;

      to.current.push({
        nodes: targetSnapshot.editedNodes,
        edges: targetSnapshot.editedEdges,
        connections: targetSnapshot.editedConnections,
        editedNodes: targetSnapshot.nodes,
        editedEdges: targetSnapshot.edges,
        editedConnections: targetSnapshot.connections,
        at: Date.now(),
      });

      const currentNodes = new Map(currentProject.nodes.map(node => [node.id, node]));
      const editedNodes = new Map(targetSnapshot.editedNodes.map(node => [node.id, node]));
      const validNodeIds = new Set(targetSnapshot.nodes.map(node => node.id));
      const restoredNodes = targetSnapshot.nodes.map(node => {
        const current = currentNodes.get(node.id);
        const edited = editedNodes.get(node.id);
        const restored = current && edited ? { ...current } : { ...node };
        if (current && edited) {
          for (const key of editable) {
            if (JSON.stringify(node[key]) !== JSON.stringify(edited[key]) &&
                JSON.stringify(current[key]) === JSON.stringify(edited[key])) {
              Object.assign(restored, { [key]: node[key] });
            }
          }
        }
        restored.referenceNodeIds = (restored.referenceNodeIds || []).filter(id => validNodeIds.has(id));
        return restored;
      });
      const edges = targetSnapshot.edges === targetSnapshot.editedEdges ? currentProject.edges : targetSnapshot.edges;
      const connections = targetSnapshot.connections === targetSnapshot.editedConnections ? undefined : targetSnapshot.connections;
      for (const taskId of collectRemovedGeneratingTaskIds(currentProject.nodes, validNodeIds)) {
        stopStudioTask(taskId);
      }
      useCanvasStore.getState().replaceGraph(projectId, restoredNodes, edges, connections);
    } finally {
      applying.current = false;
      refresh(n => n + 1);
    }
  };

  return {
    undo: () => apply(true),
    redo: () => apply(false),
    canUndo: !!past.current.length,
    canRedo: !!future.current.length,
  };
}

/** 收集将被历史回退移除的生成中节点任务标识，便于同步取消未落盘的排队任务。 */
export function collectRemovedGeneratingTaskIds(nodes: CanvasNode[], retainedIds: Set<string>): string[] {
  const ids: string[] = [];
  for (const node of nodes) {
    if (!retainedIds.has(node.id) && node.status === 'generating') {
      ids.push(node.taskId || node.id);
    }
  }
  return ids;
}
