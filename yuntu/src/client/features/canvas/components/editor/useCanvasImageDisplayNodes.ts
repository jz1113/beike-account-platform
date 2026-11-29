import { useEffect, useMemo, useState } from 'react';
import { useAppStore } from '@client/store';
import { upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { loadCanvasGenerationModels, selectCanvasDrawingModel } from '../../application/canvasNodeFactory';
import type { CanvasNode } from '../../model/types';
import { resolveCanvasImageConfig } from '../video/canvasImageSettings';

/** Keep canvas bounds and the drawing form on the same effective image settings without writing drafts. */
export function useCanvasImageDisplayNodes() {
  const quickModel = useAppStore(state => state.quickModel);
  const quickAspect = useAppStore(state => state.quickAspectId);
  const quickQuality = useAppStore(state => state.quickQuality);
  const [models, setModels] = useState(() => loadCanvasGenerationModels());
  useEffect(() => {
    const refresh = () => setModels(loadCanvasGenerationModels());
    window.addEventListener('models_updated', refresh);
    window.addEventListener('modality_models_updated', refresh);
    return () => {
      window.removeEventListener('models_updated', refresh);
      window.removeEventListener('modality_models_updated', refresh);
    };
  }, []);
  return useMemo(() => {
    const cache = new WeakMap<CanvasNode, CanvasNode>();
    const projectNode = (node: CanvasNode) => {
      if (node.type !== 'drawing' || node.generationKind === 'video' || node.studioSubType || node.imageUrl || node.videoUrl) return node;
      const previous = cache.get(node);
      if (previous) return previous;
      const drawing = node.drawing ?? {
        model: node.model || quickModel, aspect: quickAspect, quality: quickQuality, count: 1, references: [],
      };
      const selected = selectCanvasDrawingModel(node, drawing.model, models);
      const { aspect } = resolveCanvasImageConfig(drawing, upstreamModalityModelId('image', selected), selected);
      const display = aspect === node.drawing?.aspect ? node : { ...node, drawing: { ...drawing, aspect } };
      cache.set(node, display);
      return display;
    };
    return (nodes: CanvasNode[]) => nodes.map(projectNode);
  }, [models, quickModel, quickAspect, quickQuality]);
}
