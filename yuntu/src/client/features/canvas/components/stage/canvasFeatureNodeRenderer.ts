import type { ReactNode } from 'react';
import type { Translator } from '@client/shared/i18n';
import type { CanvasStageNodeProps } from './CanvasStageNodeToolbar';

type FeatureNodeProps = Pick<CanvasStageNodeProps,
  'node' | 'nodes' | 'projectId' | 'isSelected' | 'isPrimarySelected' | 'multiSelected' | 'editingDrawingId' | 'updateNode' | 'setPreviewMedia'> & {
  isCurrentDragging: boolean;
  audioPanelDismissed: boolean;
  drawingPanelDismissed: boolean;
  t: Translator;
};

export type CanvasFeatureNodeRenderer = (phase: 'primary' | 'secondary', props: FeatureNodeProps) => ReactNode;

export type CanvasStageNodeWithRendererProps = CanvasStageNodeProps & { renderFeatureNode: CanvasFeatureNodeRenderer };
