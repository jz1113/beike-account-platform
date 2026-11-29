import type { CanvasFeatureNodeRenderer } from '../stage/canvasFeatureNodeRenderer';
import { useI18n } from '@client/shared/i18n';
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type MutableRefObject, type RefObject, type MouseEvent } from 'react';
import { type CanvasQuickNodeType } from './CanvasNodeMenu';
import { useCanvasFileDrop } from '../../hooks/useCanvasGenerationSync';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { useViewVisibility } from '@client/shared/hooks/useSafeTimeout';
import { isCanvasNodeVisible, nodeBounds } from "../../model/canvasGraph";
import type { CanvasNode, CanvasProject } from '../../model/types';
import type { AlignmentGuide } from '../../hooks/useCanvasSnapping';

export interface CanvasEditorBoardProps {
  renderFeatureNode: CanvasFeatureNodeRenderer;
  minimapVisible: boolean;
  alignmentGuides?: AlignmentGuide[];
  centerAt: (x: number, y: number, zoomDelta?: number) => void;
  panForPrompt: (x: number, y: number) => void;
  selectedNodeIds: string[];
  setSelectedNodeIds: (ids: string[]) => void;
  dragPositions: Record<string, { x: number; y: number }>;
  selectionBox: { x: number; y: number; width: number; height: number } | null;
  handleNodeClick: (node: CanvasNode, event: MouseEvent) => boolean;
  onRegenerate: (node: CanvasNode) => void;
  canvasViewportRef: RefObject<HTMLDivElement | null>;
  canvasFileDrop: ReturnType<typeof useCanvasFileDrop>;
  handleMouseDownCanvas: (e: MouseEvent) => void;
  closeNodeMenu: () => void;
  duplicateNodes: (ids: string[]) => void;
  removeNodes: (ids: string[]) => void;
  handleWheel: (e: globalThis.WheelEvent) => void;
  openNodeMenuAt: (x: number, y: number, centerNode?: boolean) => void;
  isPanning: boolean;
  isHandMode: boolean;
  pan: { x: number; y: number };
  zoom: number;
  nodeMenu: { screenX: number; screenY: number; x: number; y: number } | null;
  handleCreateQuickNode: (kind: CanvasQuickNodeType) => void;
  nodes: CanvasNode[];
  currentProject: CanvasProject;
  draggingNodeId: string | null;
  draggingNodePos: { x: number; y: number } | null;
  handleCreateStarterNode: (kind: 'text-video' | 'image-background' | 'first-frame-video') => void;
  replacementNodeRef: MutableRefObject<string | null>;
  fileInputRef: RefObject<HTMLInputElement | null>;
  setSelectedNodeId: (id: string | null) => void;
  editingDrawingId: string | null;
  editingNodeTitleId: string | null;
  tempNodeTitle: string;
  drawingPress: MutableRefObject<{ x: number; y: number } | null>;
  setEditingDrawingId: (id: string | null) => void;
  setTempNodeTitle: (value: string) => void;
  setEditingNodeTitleId: (id: string | null) => void;
  handleNodeDragStart: (node: CanvasNode, e: MouseEvent) => void;
  handleStartEditNodeTitle: (node: CanvasNode, e?: MouseEvent) => void;
  handleSaveNodeTitle: (nodeId: string) => void;
  handleAddNodeToComposer: (node: CanvasNode, e?: MouseEvent) => void;
  setPreviewMedia: (media: { url: string; type: 'image' | 'video' } | null) => void;
  updateNode: (projectId: string, nodeId: string, patch: Partial<CanvasNode>) => void;
  deleteNode: (projectId: string, nodeId: string) => void;
}

export function useCanvasEditorBoard(p: CanvasEditorBoardProps) {
  const { t } = useI18n();
  const { isDark } = useAppTheme();
  const [contextMenu, setContextMenu] = useState<{ projectId: string; nodeId: string; runId?: string; x: number; y: number } | null>(null);
  const [highlightedRefNodeId, setHighlightedRefNodeId] = useState<string | null>(null);
  const contextMenuRef = useRef<HTMLDivElement>(null);
  const contextTargetRef = useRef<HTMLElement | null>(null);

  useEffect(() => {
    const onHighlight = (event: Event) => {
      const detail = (event as CustomEvent<{ nodeId?: string | null }>).detail;
      setHighlightedRefNodeId(detail?.nodeId || null);
    };
    window.addEventListener('canvas:highlight-ref-node', onHighlight);
    return () => window.removeEventListener('canvas:highlight-ref-node', onHighlight);
  }, []);

  const {
    alignmentGuides,
    canvasViewportRef, canvasFileDrop, handleMouseDownCanvas, handleWheel, openNodeMenuAt,
    isPanning, isHandMode, pan, zoom, nodeMenu, handleCreateQuickNode, nodes, currentProject,
    draggingNodeId, draggingNodePos, fileInputRef, replacementNodeRef,
    setSelectedNodeId, editingDrawingId, editingNodeTitleId, tempNodeTitle, drawingPress,
    setEditingDrawingId, setTempNodeTitle, setEditingNodeTitleId, handleNodeDragStart, handleStartEditNodeTitle,
    handleSaveNodeTitle, handleAddNodeToComposer, setPreviewMedia,
    updateNode, deleteNode,
  } = p;
  const coverWorkflow = currentProject.nativeCommerce?.kind === 'poster';

  const contextNode = contextMenu?.projectId === currentProject.id
    ? nodes.find(node => node.id === contextMenu.nodeId && !node.layerHidden)
    : undefined;
  const contextRun = contextMenu?.runId === undefined ? undefined : contextNode?.runs?.find(run => run.id === contextMenu.runId);
  const contextMenuOpen = Boolean(contextNode && (contextMenu?.runId === undefined || contextRun));
  useEffect(() => {
    if (!contextMenuOpen) {
      setContextMenu(null);
      return;
    }
    const close = () => setContextMenu(null);
    const outside = (event: globalThis.PointerEvent) => {
      if (event.target instanceof Node && !contextMenuRef.current?.contains(event.target)) close();
    };
    const escape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      close();
      contextTargetRef.current?.focus({ preventScroll: true });
    };
    window.addEventListener('pointerdown', outside, true);
    window.addEventListener('keydown', escape, true);
    window.addEventListener('blur', close);
    window.addEventListener('resize', close);
    return () => {
      window.removeEventListener('pointerdown', outside, true);
      window.removeEventListener('keydown', escape, true);
      window.removeEventListener('blur', close);
      window.removeEventListener('resize', close);
    };
  }, [contextMenuOpen]);
  useLayoutEffect(() => {
    const menu = contextMenuRef.current;
    if (!contextMenu || !menu) return;
    const { width, height } = menu.getBoundingClientRect();
    menu.style.left = `${Math.max(8, Math.min(contextMenu.x, document.documentElement.clientWidth - width - 8))}px`;
    menu.style.top = `${Math.max(8, Math.min(contextMenu.y, document.documentElement.clientHeight - height - 8))}px`;
    menu.querySelector('button')?.focus({ preventScroll: true });
  }, [contextMenu]);

  const [viewportSize, setViewportSize] = useState({ width: 0, height: 0 });
  const viewVisible = useViewVisibility();
  useLayoutEffect(() => {
    const viewport = canvasViewportRef.current;
    if (!viewVisible || !viewport?.getClientRects().length) return;
    viewport.dataset.canvasEntryFocus = '';
    viewport.focus({ preventScroll: true });
  }, [canvasViewportRef, viewVisible]);
  useLayoutEffect(() => {
    const viewport = canvasViewportRef.current;
    if (!viewport) return;
    const measure = () => setViewportSize({ width: viewport.clientWidth, height: viewport.clientHeight });
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(viewport);
    return () => observer.disconnect();
  }, [canvasViewportRef]);
  const visibleBounds = useMemo(() => {
    const padding = 420;
    return {
      left: (-pan.x - padding) / zoom, top: (-pan.y - padding) / zoom,
      right: (viewportSize.width - pan.x + padding) / zoom, bottom: (viewportSize.height - pan.y + padding) / zoom,
    };
  }, [pan, zoom, viewportSize]);
  const selectedIds = useMemo(() => new Set(p.selectedNodeIds), [p.selectedNodeIds]);
  const pinnedNodeId = editingDrawingId || editingNodeTitleId || (p.selectedNodeIds.length === 1 ? p.selectedNodeIds[0] : undefined);
  const effectiveNodes = useMemo(() => {
    if (!Object.keys(p.dragPositions).length) return nodes;
    return nodes.map((node) => (p.dragPositions[node.id] ? { ...node, ...p.dragPositions[node.id] } : node));
  }, [nodes, p.dragPositions]);

  // 通过 ref + 稳定回调转发，避免父组件重渲染时整画布所有 CanvasStageNode 因回调引用变化而全量刷新
  const nodeHandlersRef = useRef({
    handleNodeClick: p.handleNodeClick,
    handleNodeDragStart,
    handleStartEditNodeTitle,
    handleSaveNodeTitle,
    handleAddNodeToComposer,
    onRegenerate: p.onRegenerate,
    closeNodeMenu: p.closeNodeMenu,
    projectId: currentProject.id,
  });
  nodeHandlersRef.current = {
    handleNodeClick: p.handleNodeClick,
    handleNodeDragStart,
    handleStartEditNodeTitle,
    handleSaveNodeTitle,
    handleAddNodeToComposer,
    onRegenerate: p.onRegenerate,
    closeNodeMenu: p.closeNodeMenu,
    projectId: currentProject.id,
  };
  const stableNodeHandlers = useMemo(() => ({
    handleNodeClick: (targetNode: CanvasNode, event: MouseEvent) =>
      nodeHandlersRef.current.handleNodeClick(targetNode, event),
    handleNodeDragStart: (targetNode: CanvasNode, event: MouseEvent) =>
      nodeHandlersRef.current.handleNodeDragStart(targetNode, event),
    handleStartEditNodeTitle: (targetNode: CanvasNode, event?: MouseEvent) =>
      nodeHandlersRef.current.handleStartEditNodeTitle(targetNode, event),
    handleSaveNodeTitle: (nodeId: string) =>
      nodeHandlersRef.current.handleSaveNodeTitle(nodeId),
    handleAddNodeToComposer: (targetNode: CanvasNode, event?: MouseEvent) =>
      nodeHandlersRef.current.handleAddNodeToComposer(targetNode, event),
    onRegenerate: (targetNode: CanvasNode) =>
      nodeHandlersRef.current.onRegenerate(targetNode),
    onNodeContextMenu: (targetNode: CanvasNode, event: MouseEvent) => {
      nodeHandlersRef.current.closeNodeMenu();
      const resultCard = (event.target as HTMLElement).closest<HTMLElement>('[data-canvas-result-run]');
      const run = resultCard ? targetNode.runs?.[Number(resultCard.dataset.canvasResultRun)] : undefined;
      contextTargetRef.current = resultCard || event.currentTarget as HTMLElement;
      setContextMenu({
        projectId: nodeHandlersRef.current.projectId,
        nodeId: targetNode.id,
        runId: run?.id,
        x: event.clientX,
        y: event.clientY,
      });
    },
  }), []);

  const handlePreviewFrame = useCallback((url: string) => {
    setPreviewMedia({ url, type: 'image' });
  }, [setPreviewMedia]);
  const handleSelectCreatedNode = useCallback((nodeId: string, isDrawing: boolean) => {
    setSelectedNodeId(nodeId);
    setEditingDrawingId(isDrawing ? nodeId : null);
  }, [setSelectedNodeId, setEditingDrawingId]);

  const visibleNodes = useMemo(() => {
    if (!viewVisible || !viewportSize.width || !viewportSize.height) return [];
    return effectiveNodes.filter(node => {
      if (!isCanvasNodeVisible(node)) return false;
      if (node.id === pinnedNodeId) return true;
      const bounds = nodeBounds(node);
      return bounds.x + bounds.width >= visibleBounds.left && bounds.x <= visibleBounds.right &&
        bounds.y + bounds.height >= visibleBounds.top && bounds.y <= visibleBounds.bottom;
    });
  }, [effectiveNodes, pinnedNodeId, viewportSize, viewVisible, visibleBounds]);

  const wheelHandler = useRef(handleWheel);
  wheelHandler.current = (event) => {
    handleWheel(event);
    if (contextMenu) setContextMenu(null);
    if (!event.defaultPrevented) return;
    if (nodeMenu) p.closeNodeMenu();
  };
  useEffect(() => {
    const viewport = canvasViewportRef.current;
    const wheel = (event: globalThis.WheelEvent) => wheelHandler.current(event);
    viewport?.addEventListener('wheel', wheel, { passive: false });
    return () => viewport?.removeEventListener('wheel', wheel);
  }, [canvasViewportRef]);

  return {
    p, canvasViewportRef, canvasFileDrop, t, openNodeMenuAt, setContextMenu, handleMouseDownCanvas,
    isPanning, isHandMode, pan, zoom, isDark, nodeMenu, handleCreateQuickNode,
    contextNode, contextRun, contextMenuRef, handleAddNodeToComposer, handleStartEditNodeTitle, updateNode, currentProject, alignmentGuides,
    nodes, coverWorkflow, visibleBounds, effectiveNodes, handlePreviewFrame, handleSelectCreatedNode, visibleNodes,
    selectedIds, highlightedRefNodeId, stableNodeHandlers, draggingNodeId, draggingNodePos, editingDrawingId, editingNodeTitleId,
    tempNodeTitle, drawingPress, fileInputRef, replacementNodeRef, setSelectedNodeId, setEditingDrawingId, setTempNodeTitle,
    setEditingNodeTitleId, setPreviewMedia, deleteNode, viewportSize,
  };
}
