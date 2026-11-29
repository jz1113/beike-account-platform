import { nodeBounds } from '../model/canvasGraph';
import type { CanvasNode, NodeRunHistory } from '../model/types';
import { useCanvasStore } from '../store/useCanvasStore';

export function saveDrawingResultAsNode(projectId: string, node: CanvasNode, run: NodeRunHistory, title: string) {
  const bounds = nodeBounds(node);
  const isVideo = node.generationKind === 'video';
  useCanvasStore.getState().addNode(projectId, {
    type: isVideo ? 'video' : 'image',
    title,
    imageUrl: isVideo ? undefined : run.imageUrl,
    videoUrl: isVideo ? run.videoUrl : undefined,
    content: run.prompt || node.content,
    referenceNodeIds: node.referenceNodeIds,
    x: bounds.x + bounds.width + 48,
    y: bounds.y,
    width: 280,
    height: Math.round(280 * bounds.height / bounds.width),
    status: 'success',
  });
}

export function canRemoveDrawingResult(node: CanvasNode, run: NodeRunHistory) {
  if (node.layerLocked || node.status === 'generating') return false;
  const activeUrl = node.generationKind === 'video' ? node.videoUrl : node.imageUrl;
  const activeRun = node.runs?.[node.activeRunIndex ?? 0];
  return activeRun?.id !== run.id && (!activeUrl || (run.videoUrl || run.imageUrl) !== activeUrl);
}

export function removeDrawingResult(projectId: string, node: CanvasNode, run: NodeRunHistory) {
  if (!canRemoveDrawingResult(node, run) || !node.runs) return;
  const index = node.runs.findIndex(item => item.id === run.id);
  if (index < 0) return;
  const active = node.activeRunIndex ?? 0;
  useCanvasStore.getState().updateNode(projectId, node.id, {
    runs: node.runs.filter((_, position) => position !== index),
    activeRunIndex: index < active ? active - 1 : active,
  });
}
