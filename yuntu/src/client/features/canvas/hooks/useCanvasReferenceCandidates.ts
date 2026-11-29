import { useMemo } from 'react';
import { canvasDownstreamIds } from '../model/canvasGraph';
import type { CanvasNode } from '../model/types';
import { useCanvasStore } from '../store/useCanvasStore';

export function useCanvasReferenceCandidates(projectId: string, node: CanvasNode, nodes: CanvasNode[]) {
  const edges = useCanvasStore(state => state.projects.find(item => item.id === projectId)?.edges);
  return useMemo(() => {
    const excluded = canvasDownstreamIds(nodes, node.id, edges);
    for (const source of node.referenceNodeIds ?? []) excluded.add(source);
    return nodes.filter(candidate => !candidate.layerLocked && !excluded.has(candidate.id));
  }, [nodes, edges, node.id, node.referenceNodeIds]);
}
