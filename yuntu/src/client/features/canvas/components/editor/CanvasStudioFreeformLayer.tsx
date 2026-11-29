import { useI18n } from '@client/shared/i18n';
import { useMemo, type CSSProperties } from 'react';
import { Group, Layers } from 'lucide-react';
import { useCanvasStore } from '../../store/useCanvasStore';
import type { CanvasGroupFrame } from '../../model/canvasGroupAppearance';
import type { CanvasDoodleStroke, CanvasNode, CanvasProject, CanvasStudioGroup } from '../../model/types';

function asStrokeList(raw: unknown[] | undefined): CanvasDoodleStroke[] {
  if (!Array.isArray(raw)) return [];
  return raw.filter(
    (item): item is CanvasDoodleStroke =>
      Boolean(item && typeof item === 'object' && Array.isArray((item as CanvasDoodleStroke).points)),
  );
}

function pointsToSvgPath(points: Array<{ x: number; y: number }>): string {
  if (!points.length) return '';
  if (points.length === 1) {
    const p = points[0];
    return `M ${p.x} ${p.y} L ${p.x + 0.5} ${p.y + 0.5}`;
  }
  return points.map((p, i) => `${i === 0 ? 'M' : 'L'} ${Math.round(p.x * 10) / 10} ${Math.round(p.y * 10) / 10}`).join(' ');
}

export interface CanvasStudioFreeformLayerProps {
  project: CanvasProject;
  nodes: CanvasNode[];
  groupFrames: CanvasGroupFrame[];
  activeGroupId?: string;
  onSelectGroup: (ids: string[]) => void;
}

export function CanvasStudioFreeformLayer({
  project, nodes, groupFrames, activeGroupId, onSelectGroup,
}: CanvasStudioFreeformLayerProps) {
  const { t } = useI18n();
  const strokes = useMemo(() => asStrokeList(project.studioScene?.strokes), [project.studioScene?.strokes]);

  const titles = useMemo(() => new Map((project.studioScene?.groups as CanvasStudioGroup[] | undefined)
    ?.filter(group => typeof group?.title === 'string')
    .map(group => [group.id, group.title])), [project.studioScene?.groups]);

  const toggleFold = (groupId: string, folded: boolean) => {
    const group = nodes.filter(node => node.groupId === groupId);
    if (folded) {
      useCanvasStore.getState().patchNodes(project.id, Object.fromEntries(group.map(node => [
        node.id, { isFoldLeader: undefined, foldedInGroupId: undefined, foldedCount: undefined },
      ])));
      return;
    }
    const members = group.filter(node => !node.layerHidden);
    if (members.length < 2) return;
    const sorted = [...members].sort((a, b) => a.x - b.x || a.y - b.y);
    const patches: Record<string, Partial<CanvasNode>> = {
      [sorted[0].id]: { isFoldLeader: true, foldedInGroupId: undefined, foldedCount: sorted.length },
    };
    sorted.slice(1).forEach((m) => {
      patches[m.id] = { isFoldLeader: false, foldedInGroupId: groupId, foldedCount: undefined };
    });
    useCanvasStore.getState().patchNodes(project.id, patches);
  };

  return (
    <div className="pointer-events-none absolute inset-0">
      {groupFrames.map((frame) => (
        <div
          key={frame.id}
          data-canvas-group-frame={frame.id}
          data-active={activeGroupId === frame.id}
          className="canvas-group-frame pointer-events-none absolute"
          style={{ left: frame.bounds.x, top: frame.bounds.y, width: frame.bounds.width, height: frame.bounds.height, '--canvas-group-accent': frame.color } as CSSProperties}
        >
          <div className="canvas-group-heading" onMouseDown={event => event.stopPropagation()}>
            <button type="button" data-group-label="true" aria-pressed={activeGroupId === frame.id} onClick={() => onSelectGroup(frame.nodeIds)}>
              <Group size={13} aria-hidden="true" />
              <span className="truncate">{titles.get(frame.id) || t('canvasNodes.editor.groupCount', { count: frame.count })}</span>
            </button>
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                toggleFold(frame.id, frame.folded);
              }}
              aria-expanded={!frame.folded}
              disabled={frame.count < 2 && !frame.folded}
            >
              <Layers size={12} aria-hidden="true" />
              <span>{frame.folded ? t('canvasNodes.editor.unstack') : t('canvasNodes.editor.stack')}</span>
            </button>
          </div>
        </div>
      ))}

      {strokes.length > 0 && (
        <svg className="pointer-events-none absolute left-0 top-0 h-px w-px overflow-visible z-35" aria-label={t('canvasNodes.editor.strokes')}>
          {strokes.map((stroke) => (
            <path key={stroke.id} d={pointsToSvgPath(stroke.points)} fill="none" stroke={stroke.color} strokeWidth={stroke.width} strokeLinecap="round" strokeLinejoin="round" />
          ))}
        </svg>
      )}
    </div>
  );
}
