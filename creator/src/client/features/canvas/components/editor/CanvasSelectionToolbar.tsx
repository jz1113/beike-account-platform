import { useI18n } from '@client/shared/i18n';
import { useId, useLayoutEffect, useRef, useState, type RefObject } from 'react';
import {
  AlignCenter, AlignEndVertical, AlignHorizontalSpaceBetween, AlignLeft, AlignRight,
  AlignStartVertical, Check, ChevronDown, Group, LayoutGrid, Ungroup, X,
} from 'lucide-react';
import { useCanvasStore } from '../../store/useCanvasStore';
import {
  alignSelectedNodes,
  autoArrangeCanvasNodes,
  canvasGroupPatches,
  canvasUngroupPatches,
  distributeSelectedNodes,
  expandCanvasGroups,
} from '../../application/canvasAlignment';
import { defaultCanvasGroupSwatch, type CanvasGroupFrame } from '../../model/canvasGroupAppearance';
import type { CanvasNode, CanvasProject } from '../../model/types';

const alignActions = [
  { type: 'left', label: 'canvasNodes.editor.alignLeft', Icon: AlignLeft },
  { type: 'center', label: 'canvasNodes.editor.alignHorizontal', Icon: AlignCenter },
  { type: 'right', label: 'canvasNodes.editor.alignRight', Icon: AlignRight },
  { type: 'top', label: 'canvasNodes.editor.alignTop', Icon: AlignStartVertical },
  { type: 'bottom', label: 'canvasNodes.editor.alignBottom', Icon: AlignEndVertical },
] as const;

const swatches = [
  { color: undefined, label: 'canvasNodes.editor.groupColorDefault' },
  { color: '#e96359', label: 'canvasMedia.toolbar.red' },
  { color: '#f09546', label: 'canvasMedia.toolbar.orange' },
  { color: '#edbe52', label: 'canvasMedia.toolbar.yellow' },
  { color: '#4bc77d', label: 'canvasMedia.toolbar.green' },
  { color: '#43b5ca', label: 'canvasMedia.toolbar.cyan' },
  { color: '#568cef', label: 'canvasMedia.toolbar.blue' },
  { color: '#936cf1', label: 'canvasMedia.toolbar.purple' },
  { color: '#e963a5', label: 'canvasNodes.editor.groupColorPink' },
  { color: '#e8e8eb', label: 'canvasMedia.toolbar.white' },
] as const;

type Panel = 'layout' | 'color';

interface Props {
  projectId: string;
  nodes: CanvasNode[];
  selectedIds: string[];
  selection: {
    bounds: { x: number; y: number; width: number; height: number };
    count: number;
    group?: CanvasGroupFrame;
  };
  onSelect: (ids: string[]) => void;
  pan: { x: number; y: number };
  zoom: number;
  viewportRef: RefObject<HTMLDivElement | null>;
}

export function CanvasSelectionToolbar({ projectId, nodes, selectedIds, selection, onSelect, pan, zoom, viewportRef }: Props) {
  const { t } = useI18n();
  const toolbar = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const layoutTrigger = useRef<HTMLButtonElement>(null);
  const colorTrigger = useRef<HTMLButtonElement>(null);
  const panelId = useId();
  const [openPanel, setOpenPanel] = useState<{ type: Panel; selectionKey: string }>();
  const [size, setSize] = useState({ width: 0, height: 0, toolbarWidth: 0, toolbarHeight: 38 });
  const { bounds, count, group } = selection;
  const selectionKey = JSON.stringify([group?.id, selectedIds]);
  const panel = openPanel?.selectionKey === selectionKey ? openPanel.type : undefined;

  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    const element = toolbar.current;
    if (!viewport || !element) return;
    const measure = () => {
      const next = { width: viewport.clientWidth, height: viewport.clientHeight, toolbarWidth: element.offsetWidth, toolbarHeight: element.offsetHeight };
      setSize(previous => previous.width === next.width && previous.height === next.height &&
        previous.toolbarWidth === next.toolbarWidth && previous.toolbarHeight === next.toolbarHeight ? previous : next);
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(viewport);
    observer.observe(element);
    return () => observer.disconnect();
  }, [viewportRef]);

  useLayoutEffect(() => {
    if (panel) panelRef.current?.querySelector('button')?.focus({ preventScroll: true });
  }, [panel]);

  const gutter = 12;
  const maxY = size.height - size.toolbarHeight - gutter;
  const topLimit = Math.min(76, Math.max(gutter, maxY));
  const center = pan.x + (bounds.x + bounds.width / 2) * zoom;
  const top = pan.y + bounds.y * zoom;
  const bottom = top + bounds.height * zoom;
  const x = Math.max(gutter, Math.min(size.width - size.toolbarWidth - gutter, center - size.toolbarWidth / 2));
  const above = top - size.toolbarHeight - 10;
  const below = bottom + 10;
  const preferredY = !group && above < topLimit && below <= maxY ? below : above;
  const y = Math.max(topLimit, Math.min(maxY, preferredY));
  const visibility = group && bottom <= topLimit ? 'hidden' : undefined;
  const panelWidth = Math.min(panel === 'color' ? 196 : 224, Math.max(0, size.width - gutter * 2));
  const roomBelow = maxY - y - 6;
  const roomAbove = y - gutter - 6;
  const panelAbove = roomBelow < (panel === 'color' ? 88 : 248) && roomAbove > roomBelow;
  const panelStyle = {
    width: panelWidth,
    left: Math.min(0, size.width - gutter - x - panelWidth),
    maxHeight: Math.max(0, panelAbove ? roomAbove : roomBelow),
    ...(panelAbove ? { bottom: 'calc(100% + 6px)' } : { top: 'calc(100% + 6px)' }),
  };

  const togglePanel = (type: Panel) => setOpenPanel(panel === type ? undefined : { type, selectionKey });
  const closePanel = () => {
    setOpenPanel(undefined);
    (panel === 'color' ? colorTrigger : layoutTrigger).current?.focus();
  };

  const patchProject = (makePatches: (project: CanvasProject) => Record<string, Partial<CanvasNode>>) => {
    const project = currentProject();
    if (!project) return;
    const patches = makePatches(project);
    if (Object.keys(patches).length) useCanvasStore.getState().patchNodes(projectId, patches);
  };

  function currentProject() {
    return useCanvasStore.getState().projects.find(project => project.id === projectId);
  }

  const applyGrouping = () => {
    const project = currentProject();
    if (!project) return;
    const patches = group ? canvasUngroupPatches(project.nodes, selectedIds) : canvasGroupPatches(project.nodes, selectedIds, crypto.randomUUID());
    if (!Object.keys(patches).length) return;
    useCanvasStore.getState().patchNodes(projectId, patches);
    onSelect(group ? selectedIds : expandCanvasGroups(project.nodes, selectedIds));
  };

  const changeColor = (color: string | undefined) => {
    patchProject(project => Object.fromEntries(project.nodes
      .filter(node => node.groupId === group?.id && node.groupColor !== color)
      .map(node => [node.id, { groupColor: color }])));
    closePanel();
  };

  const canToggleGrouping = group
    ? Object.keys(canvasUngroupPatches(nodes, selectedIds)).length > 0
    : Object.keys(canvasGroupPatches(nodes, selectedIds, 'group-availability')).length > 0;

  return (
    <div
      ref={toolbar}
      role="toolbar"
      aria-label={t('canvasNodes.editor.selection')}
      className="canvas-selection-toolbar canvas-fixed-ui absolute z-50"
      style={{ left: x, top: y, visibility }}
      onMouseDown={event => event.stopPropagation()}
      onClick={event => event.stopPropagation()}
      onBlur={event => {
        if (!event.currentTarget.contains(event.relatedTarget)) setOpenPanel(undefined);
      }}
      onKeyDown={event => {
        if (event.key !== 'Escape' || !panel) return;
        event.stopPropagation();
        closePanel();
      }}
    >
      {group ? (
        <button ref={colorTrigger} type="button" aria-label={t('canvasNodes.editor.groupColor')}
          title={t('canvasNodes.editor.groupColor')} aria-expanded={panel === 'color'}
          aria-controls={panel === 'color' ? panelId : undefined} onClick={() => togglePanel('color')}>
          <span className="canvas-group-swatch" style={{ backgroundColor: group.color ?? defaultCanvasGroupSwatch }} />
        </button>
      ) : (
        <span className="canvas-selection-count">{t('canvasNodes.editor.selectionCount', { count })}</span>
      )}
      <span className="canvas-selection-divider" aria-hidden="true" />
      <button ref={layoutTrigger} type="button" aria-expanded={panel === 'layout'}
        aria-controls={panel === 'layout' ? panelId : undefined} onClick={() => togglePanel('layout')}>
        <LayoutGrid size={15} aria-hidden="true" />
        {t('canvasNodes.editor.arrangeSelection')}
        <ChevronDown size={12} aria-hidden="true" />
      </button>
      <span className="canvas-selection-divider" aria-hidden="true" />
      <button type="button" disabled={!canToggleGrouping}
        title={t(group ? 'canvasNodes.editor.ungroupShortcut' : 'canvasNodes.editor.groupShortcut')}
        onClick={applyGrouping}>
        {group ? <Ungroup size={15} aria-hidden="true" /> : <Group size={15} aria-hidden="true" />}
        {t(group ? 'canvasNodes.editor.ungroup' : 'canvasNodes.editor.group')}
      </button>
      <button type="button" aria-label={t('canvasNodes.editor.cancelSelection')}
        title={t('canvasNodes.editor.escapeSelection')} onClick={() => onSelect([])}>
        <X size={15} aria-hidden="true" />
      </button>

      {panel === 'layout' && (
        <div ref={panelRef} id={panelId} role="group" aria-label={t('canvasNodes.editor.arrangeSelection')}
          className="canvas-selection-panel" style={panelStyle}>
          <button type="button" title={t('canvasNodes.editor.autoLayoutHint')} onClick={() => {
            patchProject(project => autoArrangeCanvasNodes(project.nodes, project.edges));
            closePanel();
          }}>
            <LayoutGrid size={15} aria-hidden="true" />{t('canvasNodes.editor.autoLayout')}
          </button>
          <div className="canvas-selection-panel-divider" />
          {alignActions.map(({ type, label, Icon }) => (
            <button type="button" key={type} onClick={() => {
              patchProject(project => alignSelectedNodes(project.nodes, selectedIds, type));
              closePanel();
            }}>
              <Icon size={15} aria-hidden="true" />{t(label)}
            </button>
          ))}
          {count >= 3 && (
            <button type="button" onClick={() => {
              patchProject(project => distributeSelectedNodes(project.nodes, selectedIds, 'horizontal'));
              closePanel();
            }}>
              <AlignHorizontalSpaceBetween size={15} aria-hidden="true" />{t('canvasNodes.editor.distributeHorizontal')}
            </button>
          )}
        </div>
      )}
      {panel === 'color' && group && (
        <div ref={panelRef} id={panelId} role="group" aria-label={t('canvasNodes.editor.groupColor')}
          className="canvas-selection-panel canvas-group-palette" style={panelStyle}>
          {swatches.map(({ color, label }) => (
            <button key={label} type="button" aria-label={t(label)} title={t(label)}
              aria-pressed={group.color === color} onClick={() => changeColor(color)}>
              <span className="canvas-group-swatch" style={{ backgroundColor: color ?? defaultCanvasGroupSwatch }}>
                {group.color === color && <Check size={13} aria-hidden="true" />}
              </span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
