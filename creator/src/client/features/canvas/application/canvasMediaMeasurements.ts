import { fitCanvasVideoSize } from '../model/canvasNodeGeometry';
import type { CanvasNode } from '../model/types';
import { useCanvasStore } from '../store/useCanvasStore';

type MediaMeasurement = {
  kind: 'image' | 'video';
  url: string;
  width: number;
  height: number;
};

const pendingMeasurements = new Map<string, Map<string, MediaMeasurement>>();
let measurementTimer: number | undefined;

function measurementPatch(node: CanvasNode, { kind, url, width, height }: MediaMeasurement): Partial<CanvasNode> | undefined {
  if (node.type !== kind || (kind === 'video' ? node.videoUrl : node.imageUrl) !== url) return;
  const size = kind === 'video'
    ? fitCanvasVideoSize(width, height, Math.max(node.width, node.height))
    : { width: node.width, height: node.width * height / width };
  const changedSize = Math.abs(node.width - size.width) > 0.5 || Math.abs(node.height - size.height) > 0.5;
  if (changedSize || node.resultWidth !== width || node.resultHeight !== height) {
    return { ...(changedSize && size), resultWidth: width, resultHeight: height };
  }
}

export function queueCanvasMediaMeasurement(projectId: string, node: CanvasNode, measurement: MediaMeasurement) {
  const { width, height } = measurement;
  if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) return;
  if (!measurementPatch(node, measurement)) return;
  const projectMeasurements = pendingMeasurements.get(projectId) || new Map<string, MediaMeasurement>();
  projectMeasurements.set(node.id, measurement);
  pendingMeasurements.set(projectId, projectMeasurements);
  if (measurementTimer === undefined) measurementTimer = window.setTimeout(flushMeasurements, 120);
}

function flushMeasurements() {
  measurementTimer = undefined;
  const state = useCanvasStore.getState();
  for (const project of state.projects) {
    const measurements = pendingMeasurements.get(project.id);
    if (!measurements) continue;
    const patches: Record<string, Partial<CanvasNode>> = {};
    for (const node of project.nodes) {
      const measured = measurements.get(node.id);
      const patch = measured && measurementPatch(node, measured);
      if (patch) patches[node.id] = patch;
    }
    if (Object.keys(patches).length) state.patchNodes(project.id, patches, true);
  }
  pendingMeasurements.clear();
}
