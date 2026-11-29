import {
  CanvasCompareNode,
  CanvasLocalToolNode,
  CanvasMonitorNode,
  CanvasSaveNode,
} from './components/nodes/CanvasLocalToolNodes';
import { CanvasPanoramaNode, CanvasProviderNode } from './components/nodes/CanvasProviderNode';
import { CanvasAnalysisNode } from './components/nodes/CanvasAnalysisNodes';
import { isCanvasPriorityTool, isCanvasLocalTool } from "./model/canvasNodeDefaults";
import { CanvasStoryboardChartNode } from './components/nodes/CanvasStudioProductionNodes';
import { CanvasPromptNode } from './components/prompt/CanvasPromptNode';
import { lazy, Suspense } from 'react';
import { CanvasDrawingNode } from './components/nodes/CanvasDrawingNode';
import { CanvasAudioNode } from './components/nodes/CanvasAudioNode';
import {
  CanvasDoodlePadNode,
  CanvasStoryboardTableNode,
  CanvasVideoTimelineNode,
} from './components/nodes/CanvasStudioSpecializedNodes';
import type { CanvasNode } from './model/types';

import type { CanvasFeatureNodeRenderer } from './components/stage/canvasFeatureNodeRenderer';

const CanvasPromptSkillNode = lazy(() => import('./components/nodes/CanvasPromptSkillNode'));

export const renderCanvasFeatureNode: CanvasFeatureNodeRenderer = (phase, {
  node, nodes, projectId, isSelected, isPrimarySelected, isCurrentDragging, multiSelected, editingDrawingId,
  audioPanelDismissed, drawingPanelDismissed, updateNode, setPreviewMedia, t,
}) => {
  if (phase === 'primary') {
    if (node.studioSubType && node.studioSubType !== 'motion-control' && isCanvasPriorityTool(node.studioSubType)) {
      const props = {
        node, projectId,
        selected: isSelected && !isCurrentDragging,
        sources: (node.referenceNodeIds ?? []).flatMap(id => {
          const source = nodes.find(candidate => candidate.id === id);
          return source ? [source] : [];
        }),
        onChange: (patch: Partial<CanvasNode>) => updateNode(projectId, node.id, patch),
      };
      if (node.studioSubType === 'global-perspective') return <CanvasPanoramaNode {...props} />;
      return node.studioSubType === 'director-3d' || node.studioSubType === 'video-analyze'
        ? <CanvasAnalysisNode {...props} />
        : <CanvasProviderNode {...props} />;
    }
    if (node.studioSubType && isCanvasLocalTool(node.studioSubType)) {
      return <CanvasLocalToolNode node={node} nodes={nodes} projectId={projectId} selected={isSelected && !isCurrentDragging} updateNode={updateNode} />;
    }
    if (node.studioSubType === 'storyboard-chart-node') {
      return <CanvasStoryboardChartNode node={node} nodes={nodes} projectId={projectId} updateNode={updateNode} />;
    }
    if (node.studioSubType === 'storyboard-node') {
      return <CanvasStoryboardTableNode node={node} projectId={projectId} updateNode={updateNode} />;
    }
    if (node.studioSubType === 'video-timeline') {
      return <CanvasVideoTimelineNode node={node} nodes={nodes} projectId={projectId} updateNode={updateNode} />;
    }
    if (node.studioSubType === 'doodle-canvas') {
      return <CanvasDoodlePadNode node={node} projectId={projectId} updateNode={updateNode} />;
    }

    if (node.studioSubType === 'video-prompt-optimizer') {
      return (
        <Suspense fallback={<div role="status" style={{ height: node.height }} className="rounded-2xl bg-zinc-100 p-4 text-xs text-zinc-500 dark:bg-zinc-900 dark:text-zinc-400">{t('canvasMedia.loadingOptimizer')}</div>}>
          <CanvasPromptSkillNode
            projectId={projectId}
            node={node}
            selected={isSelected && !isCurrentDragging}
            nodes={nodes}
            onChange={(patch) => updateNode(projectId, node.id, patch)}
          />
        </Suspense>
      );
    }

    if (node.type === 'prompt') {
      return (
        <CanvasPromptNode
          projectId={projectId}
          node={node}
          selected={isSelected && !isCurrentDragging}
          nodes={nodes}
          onChange={(patch) => updateNode(projectId, node.id, patch)}
        />
      );
    }
    if (node.type === 'drawing') {
      const showDrawingPanel =
        isSelected && !multiSelected && !isCurrentDragging && !drawingPanelDismissed
        && (editingDrawingId === node.id || editingDrawingId === null);
      return (
        <CanvasDrawingNode
          node={node}
          highlighted={isSelected}
          showResultFan={isPrimarySelected && (!multiSelected || Boolean(node.groupId)) && !isCurrentDragging}
          selected={showDrawingPanel}
          projectId={projectId}
          nodes={nodes}
          onPreview={(url) => setPreviewMedia({ url, type: node.generationKind === 'video' ? 'video' : 'image' })}
        />
      );
    }
    return null;
  }
  if (node.type === 'compare') {
    return <CanvasCompareNode node={node} nodes={nodes} projectId={projectId} selected={isSelected} />;
  }
  if (node.type === 'save') {
    return <CanvasSaveNode node={node} nodes={nodes} projectId={projectId} />;
  }
  if (node.type === 'preview') {
    return (
      <CanvasMonitorNode
        node={node}
        nodes={nodes}
        projectId={projectId}
        selected={isSelected}
        onPreview={(url, type) => setPreviewMedia({ url, type })}
      />
    );
  }
  if (node.type === 'audio' && !(node.mediaUpload && node.audioUrl)) {
    return <CanvasAudioNode node={node} nodes={nodes} projectId={projectId} selected={isSelected && !multiSelected && !isCurrentDragging && !audioPanelDismissed} />;
  }
  return null;
};
