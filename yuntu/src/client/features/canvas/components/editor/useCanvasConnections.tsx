import { useI18n, type TranslationKey } from '@client/shared/i18n';
import { LocalizedServiceError } from '@client/shared/i18n/serviceError';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useCanvasStore } from '../../store/useCanvasStore';
import { canConnect, connectionError, nodeBounds, canvasFrameCandidateUrl, canvasFramePorts, canvasFrameRole, canvasStackLeaders, canvasVideoFrameImages, canvasVideoFrameNodes, editCanvasFrameConnection, hasCanvasFramePorts, isCanvasFrameSource, getNodeOutputPorts, getNodeInputPorts, isCanvasNodeVisible, type CanvasPortDefinition } from "../../model/canvasGraph";
import { portPoint, type Point } from "../../application/canvasConnectionGeometry";
import { buildQuickCanvasNode } from "../../application/canvasQuickNode";
import { changeStudioConnection, disconnectStudioReference, studioEdgeSources } from "../../model/studioConnections";
import { syncCanvasGraphToStudioScene } from "../../model/studioSceneAdapter";
import { type FramePickerTarget } from './CanvasVideoFrameSlot';
import type { CanvasEdge, CanvasNode, CanvasPortType, CanvasQuickNodeType, CanvasVideoFrameNodes } from '../../model/types';
import type { CanvasGroupFrame } from '../../model/canvasGroupAppearance';

export type EdgePair = { from: string; to: string; role?: keyof CanvasVideoFrameNodes };
type PortSide = 'input' | 'output';

interface TargetHit {
  node: CanvasNode;
  port: CanvasPortDefinition;
  point: Point;
  blocked?: boolean;
  group?: { frame: CanvasGroupFrame; ids: string[] };
}

function groupInputPorts(node: CanvasNode) {
  const ports = getNodeInputPorts(node);
  return hasCanvasFramePorts(node) ? ports.filter(port => !canvasFrameRole(port.id)) : ports;
}

function groupPoint(group: CanvasGroupFrame, side: PortSide): Point {
  const { x, y, width, height } = group.bounds;
  return { x: side === 'input' ? x : x + width, y: y + height / 2 };
}

export function findPortTarget(
  nodes: CanvasNode[],
  sourceId: string,
  sourceType: CanvasPortType,
  point: Point,
  zoom: number,
  handle?: { nodeId: string; portId: string },
): TargetHit | null {
  const tolerance = 32 / Math.max(zoom, 0.2);
  const explicitNode = handle && nodes.find(node => node.id === handle.nodeId);
  const candidates = explicitNode ? [explicitNode] : nodes;
  const sourceNode = nodes.find(node => node.id === sourceId);
  const imageInput = sourceNode ? isCanvasFrameSource(sourceNode) : sourceType === 'image';
  for (let index = candidates.length - 1; index >= 0; index--) {
    const node = candidates[index];
    if (node.id === sourceId || node.layerHidden || node.layerLocked) continue;
    const inPorts = getNodeInputPorts(node);
    if (inPorts.length === 0) continue;
    const b = nodeBounds(node);
    if (!explicitNode && (
      point.x < b.x - tolerance || point.x > b.x + b.width + tolerance ||
      point.y < b.y - tolerance || point.y > b.y + b.height + tolerance
    )) continue;
    const bestPort = explicitNode && inPorts.find(port => port.id === handle?.portId) || (hasCanvasFramePorts(node) && imageInput
      ? inPorts[point.y < b.y + b.height / 2 ? 0 : 1]
      : inPorts.find(p => p.type === sourceType || p.type === 'any') || inPorts[0]);
    if (bestPort) {
      const role = hasCanvasFramePorts(node) && canvasFrameRole(bestPort.id);
      return {
        node,
        port: bestPort,
        point: portPoint(node, bestPort, true),
        blocked: hasCanvasFramePorts(node) && (node.status === 'generating' || (role ? !imageInput : sourceType !== 'prompt'))
          || !role && Boolean(node.referenceNodeIds?.includes(sourceId)),
      };
    }
  }
  return null;
}

export type CanvasConnectionsProps = {
  nodes: CanvasNode[];
  projectId: string;
  coverWorkflow: boolean;
  zoom: number;
  selectedNodeIds: string[];
  groupFrames: CanvasGroupFrame[];
  visibleBounds: { left: number; top: number; right: number; bottom: number };
  onSelectCreatedNode?: (nodeId: string, isDrawing: boolean) => void;
  onPreviewFrame: (url: string) => void;
};

export function useCanvasConnections({
  nodes: graphNodes, projectId, coverWorkflow, zoom, selectedNodeIds, groupFrames, visibleBounds, onSelectCreatedNode, onPreviewFrame,
}: CanvasConnectionsProps) {
  const { t } = useI18n();
  const root = useRef<HTMLDivElement>(null);
  const reconnectButton = useRef<HTMLButtonElement>(null);
  const disconnectButton = useRef<HTMLButtonElement>(null);
  const framePress = useRef<Point | null>(null);
  const [direction, setDirection] = useState<PortSide>('output');
  const [batchIds, setBatchIds] = useState<string[]>([]);
  const [sourceGroup, setSourceGroup] = useState<CanvasGroupFrame | null>(null);
  const [sourceId, setSourceId] = useState<string | null>(null);
  const [sourcePort, setSourcePort] = useState<CanvasPortDefinition | null>(null);
  const [cursor, setCursor] = useState<Point | null>(null);
  const [hoverTarget, setHoverTarget] = useState<TargetHit | null>(null);
  const [selected, setSelected] = useState<EdgePair | null>(null);
  const [hoveredEdge, setHoveredEdge] = useState<EdgePair | null>(null);
  const [reconnecting, setReconnecting] = useState<EdgePair | null>(null);
  const [menu, setMenu] = useState<(Point & { world: Point }) | null>(null);
  const [message, setMessage] = useState<{ key: TranslationKey; connected?: number }>();
  const [highlightedRefNodeId, setHighlightedRefNodeId] = useState<string | null>(null);
  const [framePicker, setFramePicker] = useState<FramePickerTarget | null>(null);

  const nodes = useMemo(() => graphNodes.filter(isCanvasNodeVisible), [graphNodes]);
  const nodeById = useMemo(() => new Map(graphNodes.map(node => [node.id, node])), [graphNodes]);
  const stackLeaders = useMemo(() => canvasStackLeaders(graphNodes), [graphNodes]);
  const source = sourceId ? nodeById.get(sourceId) : undefined;
  const pickerNode = framePicker ? nodeById.get(framePicker.nodeId) : undefined;
  const focusEdge = (edge: EdgePair) => requestAnimationFrame(() => {
    const paths = root.current?.querySelectorAll<SVGPathElement>('path[data-connection-edge]');
    Array.from(paths ?? []).find(path => path.dataset.from === edge.from && path.dataset.to === edge.to
      && (!edge.role || path.dataset.targetHandle === canvasFramePorts[edge.role]))?.focus();
  });
  const batch = useMemo(() => selectedNodeIds.flatMap(id => {
    const node = nodeById.get(id);
    return node && !node.layerLocked && canConnect(node) ? [node] : [];
  }), [nodeById, selectedNodeIds]);

  const groupPorts = useMemo(() => new Map(groupFrames.map(group => {
    const input: TargetHit[] = [];
    const output: TargetHit[] = [];
    for (const id of group.nodeIds) {
      const node = nodeById.get(id);
      if (!node || node.layerLocked) continue;
      const inPort = groupInputPorts(node)[0];
      const outPort = canConnect(node) && getNodeOutputPorts(node)[0];
      if (inPort && !(hasCanvasFramePorts(node) && node.status === 'generating')) {
        input.push({ node, port: inPort, point: groupPoint(group, 'input') });
      }
      if (outPort) output.push({ node, port: outPort, point: groupPoint(group, 'output') });
    }
    const sharedPort = (members: TargetHit[]) => members[0] && {
      ...members[0], group: { frame: group, ids: members.map(hit => hit.node.id) },
    };
    return [group.id, { group, input: sharedPort(input), output: sharedPort(output) }] as const;
  })), [groupFrames, nodeById]);

  const startPort = (node: CanvasNode, port: CanvasPortDefinition, side: PortSide, group?: CanvasGroupFrame) => {
    setDirection(side);
    setSourceGroup(group ?? null);
    setBatchIds(group ? groupPorts.get(group.id)?.[side]?.group.ids ?? [] :
      side === 'output' && batch.length > 1 && batch.some(item => item.id === node.id) ? batch.map(item => item.id) : []);
    setSourceId(node.id);
    setSourcePort(port);
    const point = group ? groupPoint(group, side) : portPoint(node, port, side === 'input');
    setCursor(point);
    return point;
  };

  useEffect(() => {
    const onHighlight = (event: Event) => {
      const detail = (event as CustomEvent<{ nodeId?: string | null }>).detail;
      setHighlightedRefNodeId(detail?.nodeId || null);
    };
    window.addEventListener('canvas:highlight-ref-node', onHighlight);
    return () => window.removeEventListener('canvas:highlight-ref-node', onHighlight);
  }, []);

  const dismiss = useCallback(() => {
    setSourceId(null); setBatchIds([]); setSourceGroup(null); setSourcePort(null); setCursor(null); setMenu(null); setHoverTarget(null);
  }, []);

  const activateFrame = useCallback((node: CanvasNode, role: FramePickerTarget['role'], trigger: HTMLButtonElement) => {
    const url = canvasVideoFrameImages(node, nodeById)[role];
    if (url) onPreviewFrame(url);
    else if (!node.layerLocked && node.status !== 'generating') setFramePicker({ nodeId: node.id, role, trigger, replacing: false });
  }, [nodeById, onPreviewFrame]);

  const pickFrame = (nodeId: string) => {
    if (!framePicker) return;
    const store = useCanvasStore.getState();
    const project = store.projects.find(item => item.id === projectId);
    const source = project?.nodes.find(node => node.id === nodeId);
    const target = project?.nodes.find(node => node.id === framePicker.nodeId);
    if (!project || !source || !target || !isCanvasNodeVisible(target) || !hasCanvasFramePorts(target) ||
      source.layerLocked || target.layerLocked || target.status === 'generating') {
      return t('canvasNodes.ports.frameUnavailable');
    }
    if (framePicker.reconnectFrom) {
      const next = editCanvasFrameConnection(project, { from: framePicker.reconnectFrom, to: target.id, role: framePicker.role }, source.id);
      if ('error' in next) return t(next.error);
      store.replaceGraph(projectId, next.nodes, next.edges);
      const updated = { from: source.id, to: target.id, role: framePicker.role };
      setFramePicker(null);
      setHoveredEdge(null);
      setSelected(updated);
      focusEdge(updated);
      return;
    }
    const byId = new Map(project.nodes.map(node => [node.id, node]));
    if (!canvasFrameCandidateUrl(source, canvasVideoFrameNodes(target, byId), canvasStackLeaders(project.nodes))) return t('canvasNodes.ports.frameUnavailable');
    if (!target.referenceNodeIds?.includes(nodeId)) {
      const error = connectionError(project.nodes, nodeId, target.id, project.edges);
      if (error) return t(error);
    }
    store.addEdge(projectId, {
      sourceNodeId: nodeId, sourceHandle: getNodeOutputPorts(source)[0]?.id || 'output',
      targetNodeId: target.id, targetHandle: canvasFramePorts[framePicker.role],
    });
    setFramePicker(null);
  };

  const connect = useCallback((target: CanvasNode, targetPort?: CanvasPortDefinition, targetGroupIds?: string[]) => {
    if (!sourceId) return;
    const store = useCanvasStore.getState();
    const project = store.projects.find(item => item.id === projectId);
    if (!project) { dismiss(); return; }
    const startIds = batchIds.length ? batchIds : [sourceId];
    const endIds = targetGroupIds ?? [target.id];
    const [fromIds, toIds] = direction === 'input' ? [endIds, startIds] : [startIds, endIds];
    const groupedInput = direction === 'input' ? sourceGroup !== null : Boolean(targetGroupIds);
    let firstError: TranslationKey | '' = '';
    const additions: Array<Omit<CanvasEdge, 'id'>> = [];
    for (const to of toIds) for (const from of fromIds) {
      const origin = project.nodes.find(node => node.id === from);
      const destination = project.nodes.find(node => node.id === to) ?? target;
      const output = origin && getNodeOutputPorts(origin)[0];
      const ports = groupedInput ? groupInputPorts(destination) : [];
      const input = groupedInput ? ports.find(port => port.type === output?.type || port.type === 'any' || output?.type === 'any')
        : direction === 'input' ? sourcePort : destination.studioSubType === 'motion-control'
        ? getNodeInputPorts(destination).find(port => port.type === output?.type) : targetPort;
      const frameNode = hasCanvasFramePorts(destination);
      const role = frameNode && canvasFrameRole(input?.id);
      if (frameNode && (destination.status === 'generating' || (role ? !origin || !isCanvasFrameSource(origin) : output?.type !== 'prompt'))) {
        firstError ||= 'canvasNodes.connectionValidation.frameInput';
        continue;
      }
      if (role && additions.some(edge => edge.targetNodeId === to)) {
        firstError ||= 'canvasNodes.connectionValidation.oneFrame';
        continue;
      }
      const error = connectionError(project.nodes, from, to, [...(project.edges ?? []), ...additions]);
      if (error && !(role && destination.referenceNodeIds?.includes(from) && !origin?.layerLocked && !destination.layerLocked)) {
        firstError ||= error;
        continue;
      }
      if (destination.studioSubType === 'motion-control' && input?.type !== output?.type) {
        firstError ||= 'canvasNodes.connectionValidation.motionInput';
        continue;
      }
      if (groupedInput && !input) {
        firstError ||= 'canvasNodes.connectionValidation.invalidTarget';
        continue;
      }
      additions.push({ sourceNodeId: from, sourceHandle: output?.id || 'output', targetNodeId: to, targetHandle: input?.id || 'input' });
    }
    if (additions.length) store.addEdges(projectId, additions);
    if (firstError) setMessage({ key: firstError, connected: additions.length });
    dismiss();
  }, [sourceId, sourcePort, sourceGroup, direction, batchIds, projectId, dismiss]);

  const disconnectEdge = useCallback((edgePair: EdgePair | null) => {
    if (!edgePair) return;
    const store = useCanvasStore.getState();
    const project = store.projects.find((p) => p.id === projectId);
    if (!project) return;
    if (edgePair.role) {
      const next = editCanvasFrameConnection(project, { ...edgePair, role: edgePair.role });
      if ('error' in next) { setMessage({ key: next.error }); return; }
      store.replaceGraph(projectId, next.nodes, next.edges);
    } else {
      const node = project.nodes.find(n => n.id === edgePair.to);
      if (node?.layerLocked || node && hasCanvasFramePorts(node) && node.status === 'generating') {
        setMessage({ key: node.layerLocked ? 'canvasNodes.connectionValidation.locked' : 'canvasNodes.connectionValidation.generating' });
        return;
      }
      const edges = (project.edges || []).filter(e => e.sourceNodeId === edgePair.from && e.targetNodeId === edgePair.to);
      const scene = project.studioScene && disconnectStudioReference(project.studioScene, edgePair.from, edgePair.to);
      if (scene && scene !== project.studioScene) store.syncStudioScene(projectId, scene);
      else if (edges.length) edges.forEach(edge => store.deleteEdge(projectId, edge.id));
      else if (!scene && node) store.updateNode(projectId, node.id, {
        referenceNodeIds: node.referenceNodeIds?.filter(id => id !== edgePair.from),
      });
    }
    setSelected(null);
    setHoveredEdge(null);
  }, [projectId]);

  const disconnect = useCallback(() => {
    disconnectEdge(selected || hoveredEdge);
  }, [disconnectEdge, selected, hoveredEdge]);

  const reconnectEdge = (previous: EdgePair, next: EdgePair) => {
    const store = useCanvasStore.getState();
    const project = store.projects.find(item => item.id === projectId);
    if (!project) throw new LocalizedServiceError({ key: 'canvasNodes.connectionValidation.missingProject' });
    const scene = project.studioScene ?? syncCanvasGraphToStudioScene(project);
    const edge = scene.connections.find(item => item.from === previous.from && item.to === previous.to)
      ?? scene.connections.find(item => item.to === previous.to && studioEdgeSources(item, scene).includes(previous.from));
    if (!edge) throw new LocalizedServiceError({ key: 'canvasNodes.connectionValidation.missingEdge' });
    const from = project.nodes.find(node => node.id === next.from);
    const to = project.nodes.find(node => node.id === next.to);
    if (!from || !to || !isCanvasNodeVisible(from) || !isCanvasNodeVisible(to)) throw new LocalizedServiceError({ key: 'canvasNodes.connectionValidation.visible' });
    if (project.nodes.some(node => node.layerLocked && [edge.from, edge.to, from.id, to.id].includes(node.id))) throw new LocalizedServiceError({ key: 'canvasNodes.connectionValidation.locked' });
    const output = getNodeOutputPorts(from)[0];
    const oldTarget = project.nodes.find(node => node.id === previous.to);
    if ((hasCanvasFramePorts(to) && to.status === 'generating') || (oldTarget && hasCanvasFramePorts(oldTarget) && oldTarget.status === 'generating')) {
      throw new LocalizedServiceError({ key: 'canvasNodes.connectionValidation.generating' });
    }
    if (to.studioSubType === 'motion-control' && !getNodeInputPorts(to).some(port => port.type === output?.type)) {
      throw new LocalizedServiceError({ key: 'canvasNodes.connectionValidation.motionInput' });
    }
    store.syncStudioScene(projectId, changeStudioConnection(scene, { kind: 'reconnect', id: edge.id, ...next }));
    setReconnecting(null);
    setSelected(next);
    setHoveredEdge(null);
    focusEdge(next);
  };

  useEffect(() => { dismiss(); setSelected(null); setHoveredEdge(null); setReconnecting(null); setMessage(undefined); setFramePicker(null); }, [projectId, dismiss]);
  useEffect(() => {
    if (!message) return;
    const timer = setTimeout(() => setMessage(undefined), 3500);
    return () => clearTimeout(timer);
  }, [message]);

  useEffect(() => {
    if (!selected) return;
    const key = (e: KeyboardEvent) => {
      if (!root.current?.getClientRects().length) return;
      if ((e.target as HTMLElement)?.closest?.('input,textarea,[contenteditable="true"],[role="dialog"],[role="menu"]')) return;
      if (['Delete', 'Backspace'].includes(e.key)) { e.preventDefault(); e.stopImmediatePropagation(); disconnect(); }
      if (e.key === 'Escape') setSelected(null);
    };
    const outside = (e: PointerEvent) => {
      if (!(e.target as Element)?.closest?.('[data-connection-edge]')) setSelected(null);
    };
    window.addEventListener('keydown', key, true);
    window.addEventListener('pointerdown', outside);
    return () => { window.removeEventListener('keydown', key, true); window.removeEventListener('pointerdown', outside); };
  }, [selected, disconnect]);

  useEffect(() => {
    if (!sourceId || !sourcePort) return;
    const candidates = sourceGroup ? nodes.filter(node => node.groupId !== sourceGroup.id) : nodes;
    const getPoint = (e: MouseEvent) => {
      const element = root.current;
      const rect = element?.getBoundingClientRect();
      const liveZoom = rect && element?.offsetWidth ? rect.width / element.offsetWidth : zoom;
      return rect ? { x: (e.clientX - rect.left) / liveZoom, y: (e.clientY - rect.top) / liveZoom } : null;
    };
    const findTarget = (point: Point, element: Element) => {
      const handle = element.closest<HTMLElement>('[data-connection-port]');
      const groupId = handle?.dataset.portGroup;
      if (groupId) {
        const side = direction === 'output' ? 'input' : 'output';
        return groupId !== sourceGroup?.id && handle?.dataset.portDirection === side ? groupPorts.get(groupId)?.[side] ?? null : null;
      }
      if (direction === 'output') {
        const target = handle?.dataset.portDirection === 'input' && handle.dataset.portNode && handle.dataset.portId
          ? { nodeId: handle.dataset.portNode, portId: handle.dataset.portId } : undefined;
        return findPortTarget(candidates, sourceId, sourcePort.type, point, zoom, target);
      }
      const tolerance = 32 / zoom;
      for (let i = candidates.length - 1; i >= 0; i--) {
        const node = candidates[i];
        if (node.id === sourceId || node.layerLocked || !canConnect(node)) continue;
        const bounds = nodeBounds(node);
        if (point.x < bounds.x - tolerance || point.x > bounds.x + bounds.width + tolerance ||
          point.y < bounds.y - tolerance || point.y > bounds.y + bounds.height + tolerance) continue;
        const port = getNodeOutputPorts(node)[0];
        if (port) return { node, port, point: portPoint(node, port, false),
          blocked: Boolean(source && hasCanvasFramePorts(source) && (canvasFrameRole(sourcePort.id) ? !isCanvasFrameSource(node) : port.type !== 'prompt')) };
      }
      return null;
    };
    const move = (e: MouseEvent) => {
      if (menu) return;
      const frame = framePress.current;
      if (frame && Math.hypot(e.clientX - frame.x, e.clientY - frame.y) < 5) return;
      const p = getPoint(e);
      if (!p) return;
      const hit = findTarget(p, e.target as Element);
      setHoverTarget(hit);
      setCursor(hit ? hit.point : p);
    };
    const up = (e: MouseEvent) => {
      if (menu) return;
      const element = e.target as Element;
      const p = getPoint(e);
      const frame = framePress.current;
      const role = direction === 'input' && canvasFrameRole(sourcePort.id);
      // Leave a stationary press to the slot's native click.
      if (frame && role && e.button === 0 && Math.hypot(e.clientX - frame.x, e.clientY - frame.y) < 5) {
        dismiss();
        return;
      }
      const handle = element.closest<HTMLElement>('[data-connection-port]');
      const onOriginPort = sourceGroup
        ? handle?.dataset.portGroup === sourceGroup.id && handle.dataset.portDirection === direction
        : handle?.dataset.portNode === sourceId;
      if (onOriginPort) {
        if (frame) { dismiss(); return; }
        if (source && e.button === 0) {
          const anchor = sourceGroup ? groupPoint(sourceGroup, direction) : portPoint(source, sourcePort, direction === 'input');
          const world = { x: anchor.x + (direction === 'output' ? 110 : -110), y: anchor.y };
          setCursor(world);
          setMenu({
            x: e.clientX + (direction === 'output' ? 72 : -252),
            y: Math.max(16, e.clientY - 24),
            world,
          });
        } else {
          dismiss();
        }
        return;
      }
      if (!p || e.button !== 0) return;
      const hit = findTarget(p, element);
      if (hit) { connect(hit.node, hit.port, hit.group?.ids); return; }
      if (element.closest?.('[data-testid="canvas-viewport"]') && !element.closest('.canvas-node-card,.canvas-fixed-ui,button,input,textarea')) {
        setMenu({ x: e.clientX, y: e.clientY, world: p });
      } else { dismiss(); }
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        framePress.current = null;
        dismiss();
      }
    };
    window.addEventListener('mousemove', move);
    window.addEventListener('mouseup', up, true);
    window.addEventListener('keydown', key);
    return () => {
      window.removeEventListener('mousemove', move);
      window.removeEventListener('mouseup', up, true);
      window.removeEventListener('keydown', key);
    };
  }, [sourceId, source, sourcePort, sourceGroup, groupPorts, zoom, nodes, menu, direction, connect, dismiss]);

  const handleSelectDownstreamNode = useCallback((kind: CanvasQuickNodeType) => {
    if (!source || !menu) return;
    const baseNode = buildQuickCanvasNode(kind, menu.world, direction === 'output'
      ? { sourceImageUrl: source.imageUrl, sourceVideoUrl: source.videoUrl } : undefined);
    const left = sourceGroup?.bounds.x ?? source.x;
    const right = sourceGroup ? left + sourceGroup.bounds.width : source.x + source.width;
    const alignedX = direction === 'output'
      ? Math.max(right + 64, Math.round(menu.world.x))
      : Math.min(left - baseNode.width - 64, Math.round(menu.world.x - baseNode.width));
    const inheritTextConfig =
      source.textModel && ['prompt', 'table-editor-node', 'video-analyze', 'director-3d'].includes(kind)
        ? { textModel: source.textModel, ...(source.textReasoningEffort ? { textReasoningEffort: source.textReasoningEffort } : {}) }
        : {};
    const newNode = { ...baseNode, ...inheritTextConfig, x: alignedX };
    const store = useCanvasStore.getState();
    const project = store.projects.find(item => item.id === projectId);
    if (!project) { dismiss(); return; }
    const candidates = [...project.nodes, newNode];
    const first = direction === 'input' ? newNode.id : source.id;
    const second = direction === 'input' ? source.id : newNode.id;
    const error = connectionError(candidates, first, second, project.edges);
    if (error && batchIds.length === 0) { setMessage({ key: error }); dismiss(); return; }
    store.addNode(projectId, newNode);
    connect(newNode, getNodeInputPorts(newNode)[0]);
    onSelectCreatedNode?.(newNode.id, newNode.type === 'drawing');
    dismiss();
  }, [source, sourceGroup, menu, projectId, direction, batchIds, connect, onSelectCreatedNode, dismiss]);

  return {
    startPort, sourceGroup, groupPorts, setCursor, setMenu,
    root, message, t, menu, source, sourcePort, direction,
    dismiss, handleSelectDownstreamNode, hoverTarget, highlightedRefNodeId, nodeById, stackLeaders, nodes,
    selected, hoveredEdge, selectedNodeIds, visibleBounds, coverWorkflow, projectId, setHoveredEdge,
    setSelected, disconnectEdge, reconnectButton, disconnectButton, cursor, batchIds, zoom,
    setFramePicker, setReconnecting, reconnecting, graphNodes, reconnectEdge, framePicker, pickerNode,
    pickFrame, sourceId, framePress, activateFrame,
  };
}
