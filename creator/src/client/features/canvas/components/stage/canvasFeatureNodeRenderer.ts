import type { ReactNode } from 'react';
import type { CanvasStageNodeProps } from './CanvasStageNodeToolbar';

type FeatureNodeProps = Pick<CanvasStageNodeProps,
  'node' | 'nodes' | 'projectId' | 'isSelected' | 'isPrimarySelected' | 'multiSelected' | 'editingDrawingId' | 'updateNode' | 'setPreviewMedia'> & {
  isCurrentDragging: boolean;
  audioPanelDismissed: boolean;
  drawingPanelDismissed: boolean;
};

export type CanvasFeatureNodeRenderer = (phase: 'primary' | 'secondary', props: FeatureNodeProps) => ReactNode;

export type CanvasStageNodeWithRendererProps = CanvasStageNodeProps & { renderFeatureNode: CanvasFeatureNodeRenderer };
