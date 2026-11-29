import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { canvasNodeTitle } from "../../application/canvasNodeTitle";
import { useI18n } from '@client/shared/i18n';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { useState } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent } from 'react';
import { createPortal } from 'react-dom';
import { Link2, Scissors, Plus } from 'lucide-react';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { canConnect, nodeBounds, isTextSource, canvasFrameRole, canvasVideoFrameImages, canvasVideoFrameNodes, hasCanvasFramePorts, getNodeOutputPorts, getNodeInputPorts, isCanvasNodeVisible, type CanvasPortDefinition } from "../../model/canvasGraph";
import { canvasConnectionGeometry, connectionCurve, frameSlotScale, portPoint } from "../../application/canvasConnectionGeometry";
import { CanvasNodeMenu } from './CanvasNodeMenu';
import { CanvasVideoFramePicker, CanvasVideoFrameSlot, frameLabel } from './CanvasVideoFrameSlot';
import type { CanvasNode } from '../../model/types';
import type { CanvasGroupFrame } from '../../model/canvasGroupAppearance';
import { useCanvasConnections } from "./useCanvasConnections";
export { findPortTarget } from "./useCanvasConnections";
import type { EdgePair, CanvasConnectionsProps } from "./useCanvasConnections";

const sameEdge = (a: EdgePair | null, b: EdgePair) => a?.from === b.from && a.to === b.to && a.role === b.role;

function ReconnectDialog({ edge, nodes, onClose, onReconnect }: {
  edge: EdgePair;
  nodes: CanvasNode[];
  onClose: () => void;
  onReconnect: (next: EdgePair) => void;
}) {
  const { t } = useI18n();
  const dialog = useModalDialog(true, onClose);
  const [from, setFrom] = useState(edge.from);
  const [to, setTo] = useState(edge.to);
  const [error, setError] = useState<ServiceMessage>();
  const choices = nodes.filter(node => !node.layerLocked);
  return createPortal(
    <div className="fixed inset-0 z-[100] grid place-items-center bg-black/65 p-4" data-connection-edge="true" onMouseDown={event => event.stopPropagation()}>
      <div ref={dialog} role="dialog" aria-modal="true" aria-label={t('canvasNodes.ports.reconnect')} tabIndex={-1}
        className="max-h-full w-full max-w-sm overflow-auto rounded-xl border border-zinc-200 bg-white p-5 text-zinc-900 shadow-xl dark:border-white/15 dark:bg-[#202023] dark:text-zinc-100">
        <h2 className="mb-4 text-base font-semibold">{t('canvasNodes.ports.reconnect')}</h2>
        <form className="grid gap-3" onSubmit={event => {
          event.preventDefault();
          try { onReconnect({ from, to }); }
          catch (cause) { setError(describeServiceError(cause, 'canvasNodes.connectionValidation.updateFailed')); }
        }}>
          {([
            [t('canvasNodes.ports.from'), from, setFrom, choices.filter(node => node.id === edge.from || canConnect(node) && getNodeOutputPorts(node).length)],
            [t('canvasNodes.ports.to'), to, setTo, choices.filter(node => node.id === edge.to || getNodeInputPorts(node).length)],
          ] as const).map(([label, value, change, options]) => (
            <label key={label} className="grid gap-1.5 text-sm">{label}
              <select value={value} onChange={event => { change(event.target.value); setError(undefined); }}
                className="w-full rounded-lg border border-zinc-300 bg-white p-2 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:border-white/20 dark:bg-[#18181a] dark:focus-visible:outline-neutral-400">
                {options.map(node => <option key={node.id} value={node.id}>{canvasNodeTitle(node, t) || node.id}</option>)}
              </select>
            </label>
          ))}
          {error && <ErrorNotice issue={error} />}
          <div className="mt-2 flex justify-end gap-2">
            <button type="button" onClick={onClose} className="rounded-lg border border-zinc-300 px-3 py-2 text-sm dark:border-white/20">{t('common.cancel')}</button>
            <button type="submit" disabled={from === edge.from && to === edge.to}
              className="rounded-lg bg-zinc-900 px-3 py-2 text-sm text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900">{t('canvasNodes.editor.reconnect')}</button>
          </div>
        </form>
      </div>
    </div>, document.body,
  );
}

export function CanvasConnections(props: CanvasConnectionsProps) {
  const {
    startPort, sourceGroup, groupPorts, setCursor, setMenu,
    root, message, t, menu, source, sourcePort, direction,
    dismiss, handleSelectDownstreamNode, hoverTarget, highlightedRefNodeId, nodeById, stackLeaders, nodes,
    selected, hoveredEdge, selectedNodeIds, visibleBounds, coverWorkflow, projectId, setHoveredEdge,
    setSelected, disconnectEdge, reconnectButton, disconnectButton, cursor, batchIds, zoom,
    setFramePicker, setReconnecting, reconnecting, graphNodes, reconnectEdge, framePicker, pickerNode,
    pickFrame, sourceId, framePress, activateFrame,
  } = useCanvasConnections(props);
  const portScale = 1 / Math.max(0.65, zoom);

  const openPortMenu = (event: ReactKeyboardEvent<HTMLButtonElement>, node: CanvasNode, port: CanvasPortDefinition, side: 'input' | 'output', group?: CanvasGroupFrame) => {
    if (event.key !== 'Enter' && event.key !== ' ') return;
    event.preventDefault();
    event.stopPropagation();
    const rect = event.currentTarget.getBoundingClientRect();
    framePress.current = null;
    const anchor = startPort(node, port, side, group);
    const world = { x: anchor.x + (side === 'output' ? 110 : -110), y: anchor.y };
    setCursor(world);
    setMenu({ x: rect.left + (side === 'output' ? 72 : -252), y: Math.max(16, rect.top - 24), world });
  };

  return (
    <div ref={root} className="pointer-events-none absolute inset-0">
      {message && createPortal(
        <div role="status" className="pointer-events-none fixed left-1/2 top-20 z-[200] -translate-x-1/2 rounded-xl border border-amber-200 dark:border-amber-800/60 bg-white dark:bg-[#202024] px-4 py-3 text-xs font-medium text-slate-700 dark:text-slate-200 shadow-xl">
          {message.connected ? t('canvasNodes.connectionValidation.partial', {
            count: message.connected, reason: t(message.key),
          }) : t(message.key)}
        </div>,
        document.body,
      )}

      {menu && source && (
        <CanvasNodeMenu
          x={menu.x} y={menu.y}
          sourcePortType={sourcePort?.type || 'any'}
          sourceNodeTitle={source.title}
          sourceNode={source}
          direction={direction}
          onClose={dismiss}
          onSelect={handleSelectDownstreamNode}
        />
      )}

      {hoverTarget && (() => {
        const b = hoverTarget.group?.frame.bounds ?? nodeBounds(hoverTarget.node);
        return (
          <div
            className={`pointer-events-none absolute z-30 rounded-2xl transition-all duration-150 ${
              hoverTarget.blocked ? 'ring-2 ring-amber-400/90 bg-amber-400/5' : 'ring-2 ring-neutral-600/75 bg-black/5 dark:ring-neutral-300/80 dark:bg-white/5'
            }`}
            style={{ left: b.x - 3, top: b.y - 3, width: b.width + 6, height: b.height + 6 }}
          />
        );
      })()}

      {highlightedRefNodeId && (() => {
        const reference = nodeById.get(highlightedRefNodeId);
        const refNode = reference?.foldedInGroupId ? stackLeaders.get(reference.foldedInGroupId) : reference;
        if (!refNode || reference?.layerHidden) return null;
        const b = nodeBounds(refNode);
        return (
          <div
            data-reference-pick-role="highlighted"
            className="pointer-events-none absolute z-30 rounded-2xl ring-2 ring-neutral-600/75 bg-black/5 dark:ring-neutral-300/80 dark:bg-white/5 transition-all duration-150"
            style={{ left: b.x - 4, top: b.y - 4, width: b.width + 8, height: b.height + 8 }}
          />
        );
      })()}

      <svg className="absolute left-0 top-0 h-px w-px overflow-visible" aria-label={t('canvasNodes.editor.connections')}>
        <defs>
          <linearGradient id="flow-line-grad" x1="0%" y1="0%" x2="100%" y2="0%">
            <stop offset="0%" stopColor="var(--canvas-edge-idle)" />
            <stop offset="50%" stopColor="var(--canvas-edge-active)" />
            <stop offset="100%" stopColor="var(--canvas-edge-idle)" />
          </linearGradient>
          <linearGradient id="canvas-edge-pulse-grad" x1="0%" y1="0%" x2="100%" y2="0%">
            <stop offset="0%" stopColor="var(--canvas-edge-mid)" stopOpacity="0.65" />
            <stop offset="50%" stopColor="var(--canvas-edge-active)" stopOpacity="1" />
            <stop offset="100%" stopColor="var(--canvas-edge-mid)" stopOpacity="0.85" />
          </linearGradient>
          <filter id="canvas-edge-glow" x="-35%" y="-35%" width="170%" height="170%">
            <feGaussianBlur stdDeviation="2.8" result="blur" />
            <feMerge>
              <feMergeNode in="blur" />
              <feMergeNode in="SourceGraphic" />
            </feMerge>
          </filter>
        </defs>
        {nodes.flatMap((target) =>
          (target.referenceNodeIds || []).map((id) => {
            const from = nodeById.get(id);
            const geometry = from && canvasConnectionGeometry(from, target, nodeById, stackLeaders);
            if (!from || !geometry) return null;
            const { a, b, input, role, stack } = geometry;
            const edge = { from: id, to: target.id, role };
            const isSelected = sameEdge(selected, edge);
            const active = isSelected || sameEdge(hoveredEdge, edge) || highlightedRefNodeId === id;
            const isEndpointSelected = selectedNodeIds.includes(stack?.id ?? id) || selectedNodeIds.includes(target.id);
            const isTargetGenerating = target.status === 'generating';
            const showPulse = active || isEndpointSelected;
            const margin = Math.max(32, Math.abs(b.x - a.x) * 0.5);
            if (!active && (Math.max(a.x, b.x) + margin < visibleBounds.left ||
              Math.min(a.x, b.x) - margin > visibleBounds.right || Math.max(a.y, b.y) < visibleBounds.top ||
              Math.min(a.y, b.y) > visibleBounds.bottom)) return null;
            const path = connectionCurve(a, b);
            const coverPrompt = coverWorkflow && id === projectId + '-design' && target.id === projectId + '-image';
            const coverDelivery = coverWorkflow && id === projectId + '-image' &&
              (target.id === projectId + '-preview' || target.id === projectId + '-save');
            const coverReference = coverWorkflow && id === projectId + '-reference' && target.id === projectId + '-design';
            const color = active ? 'var(--canvas-edge-active)' : isTargetGenerating ? 'url(#flow-line-grad)'
              : coverPrompt || coverDelivery || isTextSource(from) ? 'var(--canvas-edge-mid)' : 'var(--canvas-edge-idle)';
            return (
              <g
                key={`${id}-${target.id}`}
                onMouseEnter={() => setHoveredEdge(edge)}
                onMouseLeave={() => setHoveredEdge(prev => sameEdge(prev, edge) ? null : prev)}
              >
                <path
                  d={path} fill="none" stroke={color}
                  strokeOpacity={active ? 0.92 : isTargetGenerating ? 0.95 : isEndpointSelected || coverPrompt || coverDelivery ? 0.72 : 0.48}
                  strokeWidth={active ? 2 : isTargetGenerating ? 2 : 1.5}
                  strokeDasharray={isTargetGenerating ? '6 4' : coverReference ? '4 5' : undefined}
                  className={isTargetGenerating ? 'animate-pulse' : undefined}
                  vectorEffect="non-scaling-stroke"
                />
                {showPulse && (
                  <>
                    <path
                      d={path}
                      fill="none"
                      stroke="var(--canvas-edge-mid)"
                      strokeOpacity={0.28}
                      strokeWidth={5.5}
                      strokeLinecap="round"
                      filter="url(#canvas-edge-glow)"
                      className="canvas-edge-flow-pulse pointer-events-none"
                      vectorEffect="non-scaling-stroke"
                    />
                    <path
                      data-connection-edge-pulse="true"
                      d={path}
                      fill="none"
                      stroke="url(#canvas-edge-pulse-grad)"
                      strokeWidth={2.4}
                      strokeLinecap="round"
                      className="canvas-edge-flow-pulse pointer-events-none"
                      vectorEffect="non-scaling-stroke"
                    />
                  </>
                )}
                <path
                  data-connection-edge="true" role="button" tabIndex={0}
                  data-from={id} data-to={target.id}
                  data-target-handle={input.id} data-source-stack={stack?.groupId}
                  aria-pressed={isSelected}
                  aria-description={role ? t(frameLabel[role]) : undefined}
                  aria-label={t('canvasNodes.editor.selectConnection', { from: canvasNodeTitle(from, t) || t('canvas.nodes'), to: canvasNodeTitle(target, t) || t('canvas.nodes') })}
                  className="pointer-events-auto cursor-pointer focus-visible:stroke-neutral-700/20 dark:focus-visible:stroke-white/20 focus:outline-none"
                  d={path} fill="none" stroke="transparent" strokeWidth={14} vectorEffect="non-scaling-stroke"
                  onMouseDown={(e) => e.stopPropagation()}
                  onClick={(e) => { e.stopPropagation(); setSelected(edge); }}
                  onDoubleClick={(e) => { e.stopPropagation(); e.preventDefault(); disconnectEdge(edge); }}
                  onKeyDown={(e) => {
                    if (e.key !== 'Enter' && e.key !== ' ') return;
                    e.preventDefault();
                    setSelected(edge);
                    requestAnimationFrame(() => (reconnectButton.current || disconnectButton.current)?.focus());
                  }}
                />
              </g>
            );
          }),
        )}
        {source && sourcePort && cursor && (!sourceGroup && direction === 'output' && batchIds.length ? batchIds : [source.id]).map(id => {
          const node = nodeById.get(id);
          if (!node) return null;
          const anchor = (sourceGroup && groupPorts.get(sourceGroup.id)?.[direction]?.point) ?? portPoint(node, sourcePort, direction === 'input');
          return <path key={id} d={direction === 'input' ? connectionCurve(cursor, anchor) : connectionCurve(anchor, cursor)} fill="none"
            stroke={hoverTarget?.blocked ? '#f59e0b' : 'var(--canvas-edge-active)'} strokeOpacity={hoverTarget?.blocked ? 0.95 : 0.82} strokeWidth={1.5} vectorEffect="non-scaling-stroke" />;
        })}
      </svg>

      {(() => {
        const activeEdge = selected || hoveredEdge;
        if (!activeEdge) return null;
        const from = nodeById.get(activeEdge.from);
        const to = nodeById.get(activeEdge.to);
        if (!from || !to || !to.referenceNodeIds?.includes(from.id)) return null;
        const geometry = canvasConnectionGeometry(from, to, nodeById, stackLeaders);
        if (!geometry || geometry.role !== activeEdge.role) return null;
        const { a, b, role, stack } = geometry;
        const reconnectLabel = t(role ? 'canvasNodes.ports.reconnectFrame' : 'canvasNodes.ports.reconnect', role ? { frame: t(frameLabel[role]) } : undefined);
        const disconnectLabel = t(role ? 'canvasNodes.ports.disconnectFrame' : 'canvasNodes.editor.disconnect', role ? { frame: t(frameLabel[role]) } : undefined);
        const canReconnect = selected && !from.layerLocked && !to.layerLocked && !(role && to.status === 'generating');
        const y = (a.y + b.y) / 2 + (stack && role ? (role === 'first' ? -1 : 1) * 19 / zoom : 0);
        return (
          <div
            data-connection-edge="true" data-edge-actions={role || 'connection'}
            onMouseEnter={() => setHoveredEdge(activeEdge)}
            onMouseLeave={() => setHoveredEdge(prev => sameEdge(prev, activeEdge) ? null : prev)}
            className="pointer-events-auto absolute z-40 flex items-center rounded-full border border-slate-300/80 bg-white/90 text-zinc-700 shadow-[0_4px_16px_rgba(0,0,0,0.45)] backdrop-blur-md dark:border-white/15 dark:bg-[#1e1e22]/80 dark:text-zinc-200"
            style={{ left: (a.x + b.x) / 2, top: y, transform: `translate(-50%,-50%) scale(${1 / zoom})` }}
            onMouseDown={(e) => e.stopPropagation()}
          >
            {canReconnect && (
              <button ref={reconnectButton} type="button" aria-label={reconnectLabel} title={reconnectLabel} className="grid size-9 place-items-center rounded-full hover:bg-zinc-100 focus-visible:outline focus-visible:outline-2 dark:hover:bg-white/10"
                onClick={e => {
                  e.stopPropagation();
                  if (role) setFramePicker({ nodeId: to.id, role, trigger: e.currentTarget, replacing: true, reconnectFrom: from.id });
                  else setReconnecting(activeEdge);
                }}>
                <Link2 size={17} />
              </button>
            )}
            <button ref={disconnectButton} type="button" aria-label={disconnectLabel} title={disconnectLabel} className="grid size-9 place-items-center rounded-full hover:bg-zinc-100 focus-visible:outline focus-visible:outline-2 dark:hover:bg-white/10"
              onClick={(e) => { e.stopPropagation(); disconnectEdge(activeEdge); }}>
              <Scissors size={16} strokeWidth={1.85} className="-rotate-[60deg]" />
            </button>
          </div>
        );
      })()}

      {reconnecting && <ReconnectDialog edge={reconnecting} nodes={graphNodes.filter(node => isCanvasNodeVisible(node) || node.id === reconnecting.from)} onClose={() => setReconnecting(null)}
        onReconnect={next => reconnectEdge(reconnecting, next)} />}
      {framePicker && pickerNode && hasCanvasFramePorts(pickerNode) && isCanvasNodeVisible(pickerNode) && <CanvasVideoFramePicker
        key={`${framePicker.nodeId}-${framePicker.role}`} target={framePicker} nodes={graphNodes}
        frames={canvasVideoFrameNodes(pickerNode, nodeById)} filled={Boolean(canvasVideoFrameImages(pickerNode, nodeById)[framePicker.role])}
        stackLeaders={stackLeaders}
        onClose={() => setFramePicker(null)} onPick={pickFrame} />}

      {[...groupPorts.values()].flatMap(({ group, input, output }) => {
        const b = group.bounds;
        if (b.x + b.width < visibleBounds.left || b.x > visibleBounds.right ||
          b.y + b.height < visibleBounds.top || b.y > visibleBounds.bottom) return [];
        const active = group.nodeIds.some(id => selectedNodeIds.includes(id));
        return ([['input', input], ['output', output]] as const).map(([side, handle]) => {
          if (!handle) return null;
          const isInput = side === 'input';
          const show = active || sourceGroup?.id === group.id || (sourceId !== null && side !== direction);
          const label = t(isInput ? 'canvasNodes.editor.groupInput' : 'canvasNodes.editor.groupOutput', { count: group.count });
          return (
            <button key={`${group.id}-${side}`} type="button" data-connection-port="true"
              data-port-group={group.id} data-port-direction={side} aria-label={label} title={label}
              className={`connector pointer-events-auto absolute z-30 grid place-items-center rounded-full border-0 bg-transparent p-0 transition-opacity duration-150 focus-visible:opacity-100 ${show ? 'opacity-100' : 'opacity-0 hover:opacity-100'}`}
              style={{ left: handle.point.x + (isInput ? -18 : 18) * portScale, top: handle.point.y,
                width: 36, height: 36, transform: `translate(-50%, -50%) scale(${portScale})` }}
              onKeyDown={event => openPortMenu(event, handle.node, handle.port, side, group)}
              onMouseDown={event => {
                if (event.button !== 0) return;
                event.preventDefault(); event.stopPropagation();
                framePress.current = null;
                setSelected(null);
                startPort(handle.node, handle.port, side, group);
              }}
            >
              <span className="flex size-8 items-center justify-center rounded-full border-2 border-[#8c8c8c] dark:border-[#a8a8ae] bg-white/95 dark:bg-[#141416]/90 text-[#7a7a7a] dark:text-[#d4d4d8] transition-all hover:scale-110 hover:border-zinc-900 dark:hover:border-white hover:text-zinc-900 dark:hover:text-white">
                <Plus size={18} strokeWidth={2} />
              </span>
            </button>
          );
        });
      })}

      {nodes.filter((node) => {
        if (node.layerLocked && !hasCanvasFramePorts(node)) return false;
        const bounds = nodeBounds(node);
        return bounds.x + bounds.width >= visibleBounds.left && bounds.x <= visibleBounds.right &&
          bounds.y + bounds.height >= visibleBounds.top && bounds.y <= visibleBounds.bottom;
      }).flatMap((node) => {
        const grouped = Boolean(node.groupId && groupPorts.has(node.groupId));
        const frameNode = hasCanvasFramePorts(node);
        if (grouped && !frameNode) return [];
        const primaryOut = getNodeOutputPorts(node)[0];
        const inputs = getNodeInputPorts(node);
        const isNodeSelected = selectedNodeIds.includes(node.id);
        const multiSelected = isNodeSelected && selectedNodeIds.length > 1;
        const compact = multiSelected && sourceId === null;
        const handleOffset = (multiSelected ? 20 : 28) * portScale;
        const handles: React.ReactNode[] = [];
        if (!grouped && !node.layerLocked && canConnect(node) && primaryOut) {
          const p = portPoint(node, primaryOut, false);
          const isDraggingOut = sourceId === node.id && direction === 'output';
          handles.push(
            <button
              key={`out-${node.id}`} type="button" data-connection-port="true" data-port-node={node.id}
              data-compact-port={compact ? '' : undefined}
              aria-label={t('canvasNodes.editor.fromPort', { name: canvasNodeTitle(node, t) || node.id, port: t(primaryOut.label) })}
              title={t('canvasNodes.editor.dragConnection')}
              className={`connector connector-right pointer-events-auto absolute z-30 flex items-center justify-center rounded-full border-0 bg-transparent p-0 transition-opacity duration-150 focus:outline-none focus-visible:opacity-100 ${isDraggingOut ? 'opacity-0 pointer-events-none' : isNodeSelected ? 'opacity-100' : 'opacity-0 hover:opacity-100'}`}
              style={{ left: p.x + handleOffset, top: p.y, width: 36, height: 36, transform: `translate(-50%, -50%) scale(${1 / Math.max(0.65, zoom)})` }}
              onKeyDown={event => openPortMenu(event, node, primaryOut, 'output')}
              onMouseDown={(e) => {
                if(e.button !== 0) return;
                framePress.current = null;
                e.preventDefault(); e.stopPropagation(); setSelected(null);
                startPort(node, primaryOut, 'output');
              }}
            >
              <span className="flex size-8 items-center justify-center rounded-full border-2 border-[#8c8c8c] dark:border-[#a8a8ae] bg-white/95 dark:bg-[#141416]/90 text-[#7a7a7a] dark:text-[#d4d4d8] transition-all hover:scale-110 hover:border-zinc-900 dark:hover:border-white hover:text-zinc-900 dark:hover:text-white">
                <Plus size={18} strokeWidth={2} />
              </span>
            </button>,
          );
        }
        const frameImages = frameNode ? canvasVideoFrameImages(node, nodeById) : undefined;
        for (const primaryIn of node.studioSubType === 'motion-control' || frameNode ? inputs : inputs.slice(0, 1)) {
          const p = portPoint(node, primaryIn, true);
          const role = frameNode && canvasFrameRole(primaryIn.id);
          const isTarget = hoverTarget?.node.id === node.id && hoverTarget.port.id === primaryIn.id;
          const isDraggingIn = sourceId === node.id && direction === 'input' && sourcePort?.id === primaryIn.id;
          const showPort = (sourceId !== null && sourceId !== node.id) || isNodeSelected;
          const startInputDrag = (event: React.MouseEvent<HTMLButtonElement>) => {
            event.preventDefault();
            event.stopPropagation();
            framePress.current = role ? { x: event.clientX, y: event.clientY } : null;
            setSelected(null);
            startPort(node, primaryIn, 'input');
          };
          const style = { left: p.x - handleOffset, top: p.y, transform: `translate(-50%, -50%) scale(${portScale})` };
          if (role) {
            const slotScale = frameSlotScale(node, portScale);
            handles.push(
              <CanvasVideoFrameSlot key={`in-${node.id}-${primaryIn.id}`} nodeId={node.id} role={role}
                imageUrl={frameImages?.[role]} editable={!node.layerLocked && node.status !== 'generating'}
                highlight={isTarget ? hoverTarget.blocked ? 'blocked' : 'available' : undefined}
                style={{
                  ...style, left: p.x - 28 * portScale,
                  transform: `translate(-50%, -50%) scale(${slotScale})`,
                }}
                onDragStart={event => {
                  event.currentTarget.focus({ preventScroll: true });
                  startInputDrag(event);
                }}
                onActivate={(trigger, event) => {
                  const frame = framePress.current;
                  framePress.current = null;
                  if (event.detail && frame && Math.hypot(event.clientX - frame.x, event.clientY - frame.y) >= 5) return;
                  activateFrame(node, role, trigger);
                }}
                onReplace={trigger => setFramePicker({ nodeId: node.id, role, trigger, replacing: true })}
              />,
            );
            continue;
          }
          if (grouped || node.layerLocked || frameNode && !showPort) continue;
          handles.push(
            <button
              key={`in-${node.id}-${primaryIn.id}`} type="button" data-connection-port="true" data-port-node={node.id}
              data-compact-port={compact ? '' : undefined}
              data-port-direction="input" data-port-id={primaryIn.id}
              aria-label={t('canvasNodes.editor.toPort', { name: canvasNodeTitle(node, t) || node.id, port: t(primaryIn.label) })}
              title={t('canvasNodes.editor.receivePort', { port: t(primaryIn.label) })}
              disabled={frameNode && node.status === 'generating'}
              className={`connector connector-left pointer-events-auto absolute z-30 flex items-center justify-center rounded-full border-0 bg-transparent p-0 transition-all duration-150 focus:outline-none focus-visible:opacity-100 ${isDraggingIn ? 'opacity-0 pointer-events-none' : showPort ? 'opacity-100' : 'opacity-0 hover:opacity-100'}`}
              style={{ ...style, width: 36, height: 36 }}
              onKeyDown={event => openPortMenu(event, node, primaryIn, 'input')}
              onMouseDown={(e) => {
                if (e.button === 0 && !(frameNode && node.status === 'generating')) startInputDrag(e);
              }}
            >
              <span className={`flex size-8 items-center justify-center rounded-full border-2 bg-white/95 dark:bg-[#141416]/90 transition-all hover:scale-110 ${isTarget ? 'border-white scale-125 ring-4 ring-white/25 text-white' : showPort && sourceId !== null && sourceId !== node.id ? 'border-zinc-300 dark:border-zinc-400 ring-2 ring-white/10 text-zinc-700 dark:text-zinc-200' : 'border-[#8c8c8c] dark:border-[#a8a8ae] text-[#7a7a7a] dark:text-[#d4d4d8] hover:border-zinc-900 dark:hover:border-white hover:text-zinc-900 dark:hover:text-white'}`}>
                <Plus size={18} strokeWidth={2} />
              </span>
            </button>,
          );
        }
        return handles;
      })}
    </div>
  );
}
