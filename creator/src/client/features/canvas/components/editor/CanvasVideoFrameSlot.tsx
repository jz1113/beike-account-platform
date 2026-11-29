import { useEffect, useRef, useState, type CSSProperties, type MouseEvent as ReactMouseEvent } from 'react';
import { createPortal } from 'react-dom';
import { ArrowLeftRight, Plus, RefreshCw, X } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useI18n } from '@client/shared/i18n';
import { canvasNodeTitle } from "../../application/canvasNodeTitle";
import { canvasFrameCandidateUrl, canvasFramePorts } from "../../model/canvasGraph";
import type { CanvasNode, CanvasVideoFrameNodes } from '../../model/types';

type FrameRole = keyof CanvasVideoFrameNodes;
export const frameLabel = { first: 'canvasNodes.ports.startFrame', last: 'canvasNodes.ports.endFrame' } as const;

export type FramePickerTarget = {
  nodeId: string;
  role: FrameRole;
  trigger: Element;
  replacing: boolean;
  reconnectFrom?: string;
};

export function CanvasVideoFrameSlot({ nodeId, role, imageUrl, editable, highlight, style, onDragStart, onActivate, onReplace }: {
  nodeId: string;
  role: FrameRole;
  imageUrl?: string;
  editable: boolean;
  highlight?: 'available' | 'blocked';
  style: CSSProperties;
  onDragStart: (event: ReactMouseEvent<HTMLButtonElement>) => void;
  onActivate: (trigger: HTMLButtonElement, event: ReactMouseEvent<HTMLButtonElement>) => void;
  onReplace: (trigger: HTMLButtonElement) => void;
}) {
  const { t } = useI18n();
  const label = t(frameLabel[role]);
  const action = t(imageUrl ? 'canvasNodes.ports.previewFrame' : 'canvasNodes.ports.chooseFrame', { frame: label });
  const replace = t('canvasNodes.ports.replaceFrame', { frame: label });
  return (
    <div className="group/frame-slot absolute z-30 size-9" style={style} data-frame-slot={role} data-frame-filled={Boolean(imageUrl)}>
      <button
        type="button" data-connection-port="true" data-port-node={nodeId}
        data-port-direction="input" data-port-id={canvasFramePorts[role]}
        aria-label={action} title={action} aria-haspopup="dialog" disabled={!editable && !imageUrl}
        className={`pointer-events-auto grid size-full place-items-center overflow-hidden rounded-lg border bg-zinc-100 text-zinc-600 outline-offset-2 transition-colors hover:border-zinc-500 hover:text-zinc-900 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 disabled:opacity-45 dark:bg-[#252528] dark:text-zinc-300 dark:hover:border-white/60 dark:hover:text-white ${highlight === 'blocked' ? 'border-amber-400 ring-2 ring-amber-400/40' : highlight === 'available' ? 'border-neutral-500 ring-2 ring-neutral-500/35 dark:border-neutral-300 dark:ring-white/30' : 'border-zinc-300 dark:border-white/25'} ${imageUrl ? 'cursor-zoom-in' : 'cursor-pointer'}`}
        onMouseDown={event => {
          event.stopPropagation();
          if (editable && event.button === 0) onDragStart(event);
        }}
        onClick={event => {
          event.stopPropagation();
          onActivate(event.currentTarget, event);
        }}
      >
        {imageUrl
          ? <img src={proxyMediaUrl(imageUrl, { thumb: true, width: 120 })} alt="" draggable={false} className="size-full object-cover" />
          : <Plus size={16} aria-hidden="true" />}
      </button>
      <span aria-hidden="true" className="pointer-events-none absolute -left-1 -top-1 grid size-3.5 place-items-center rounded-full border border-zinc-300 bg-zinc-100 text-[9px] font-semibold leading-none text-zinc-700 dark:border-white/30 dark:bg-[#202023] dark:text-zinc-100">
        {role === 'first' ? '1' : '2'}
      </span>
      <span aria-hidden="true" className="pointer-events-none absolute left-1/2 top-full mt-1 -translate-x-1/2 whitespace-nowrap rounded bg-white/90 px-1 text-[10px] text-zinc-700 dark:bg-[#202023]/90 dark:text-zinc-200">
        {label}
      </span>
      {imageUrl && editable && (
        <button type="button" aria-label={replace} title={replace} aria-haspopup="dialog"
          className="pointer-events-auto absolute -right-1.5 -top-1.5 grid size-5 cursor-pointer place-items-center rounded-full border border-zinc-300 bg-white text-zinc-700 shadow-sm outline-offset-2 hover:border-neutral-500 hover:text-neutral-900 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 dark:border-white/25 dark:bg-[#202023] dark:text-zinc-100 dark:hover:border-neutral-300"
          onMouseDown={event => event.stopPropagation()}
          onClick={event => { event.stopPropagation(); onReplace(event.currentTarget); }}>
          <RefreshCw size={10} aria-hidden="true" />
        </button>
      )}
    </div>
  );
}

export function CanvasVideoFramePicker({ target, nodes, frames, filled, stackLeaders, onClose, onPick }: {
  target: FramePickerTarget;
  nodes: CanvasNode[];
  frames?: CanvasVideoFrameNodes;
  filled: boolean;
  stackLeaders: ReadonlyMap<string, CanvasNode>;
  onClose: () => void;
  onPick: (nodeId: string) => string | void;
}) {
  const { t } = useI18n();
  const reconnecting = Boolean(target.reconnectFrom);
  const label = t(reconnecting ? 'canvasNodes.ports.reconnectFrame' : target.replacing ? 'canvasNodes.ports.replaceFrame' : 'canvasNodes.ports.chooseFrame', { frame: t(frameLabel[target.role]) });
  const dialog = useModalDialog(true, onClose, { trapFocus: false, initialFocusSelector: '[data-frame-choice]:not(:disabled)' });
  const [error, setError] = useState('');
  const currentId = frames?.[target.role];
  const otherId = frames?.[target.role === 'first' ? 'last' : 'first'];
  const choices = nodes.flatMap(node => {
    if (node.id === target.nodeId) return [];
    const url = canvasFrameCandidateUrl(node, frames, stackLeaders);
    if (node.layerLocked && node.id !== currentId && node.id !== otherId) return [];
    return url ? [{ node, url }] : [];
  });
  const blocked = (node: CanvasNode) => node.layerLocked || reconnecting && (node.id === otherId || node.id === currentId);
  const canSwap = !reconnecting && choices.some(({ node }) => node.id === otherId && !node.layerLocked);
  const select = (id: string) => setError(onPick(id) || '');
  const handlers = useRef({ choices, blocked, onClose, select });
  handlers.current = { choices, blocked, onClose, select };

  useEffect(() => {
    const imageAt = (event: MouseEvent) => {
      if (!(event.target instanceof Element) || dialog.current?.contains(event.target)) return;
      const id = event.target.closest<HTMLElement>('[data-canvas-node-id]')?.dataset.canvasNodeId;
      if (handlers.current.choices.some(({ node }) => node.id === id && !handlers.current.blocked(node))) return id;
    };
    const press = (event: MouseEvent) => {
      if (event.button !== 0 || !(event.target instanceof Element) || dialog.current?.contains(event.target)) return;
      if (imageAt(event)) {
        event.preventDefault();
        event.stopPropagation();
      } else if (!event.target.closest('[data-testid="canvas-viewport"]') || event.target.closest('button, .canvas-node-card')) {
        handlers.current.onClose();
      }
    };
    const click = (event: MouseEvent) => {
      const id = imageAt(event);
      if (!id) return;
      event.preventDefault();
      event.stopPropagation();
      handlers.current.select(id);
    };
    window.addEventListener('mousedown', press, true);
    window.addEventListener('click', click, true);
    return () => {
      window.removeEventListener('mousedown', press, true);
      window.removeEventListener('click', click, true);
    };
  }, [dialog]);

  const anchor = target.trigger.getBoundingClientRect();
  const width = Math.min(288, window.innerWidth - 16);
  const height = Math.min(320, window.innerHeight - 16);
  const left = anchor.right + 8 + width <= window.innerWidth - 8 ? anchor.right + 8 : Math.max(8, anchor.left - width - 8);
  const top = Math.max(8, Math.min(anchor.top, window.innerHeight - height - 8));
  return createPortal(
    <div ref={dialog} role="dialog" aria-label={label} tabIndex={-1} data-connection-edge={reconnecting || undefined}
      style={{ left, top, width, maxHeight: height }}
      className="canvas-fixed-ui fixed z-[100] flex flex-col overflow-hidden rounded-xl border border-zinc-200 bg-white p-2 text-zinc-900 shadow-xl dark:border-white/15 dark:bg-[#202023] dark:text-zinc-100"
      onMouseDown={event => event.stopPropagation()} onClick={event => event.stopPropagation()}>
      <div className="flex items-center justify-between gap-2 px-1 pb-1">
        <h2 className="text-sm font-semibold">{label}</h2>
        <button type="button" aria-label={t('common.close')} onClick={onClose}
          className="grid size-7 place-items-center rounded-md text-zinc-500 hover:bg-zinc-100 dark:text-zinc-400 dark:hover:bg-white/10">
          <X size={14} aria-hidden="true" />
        </button>
      </div>
      <p className="px-1 pb-2 text-xs text-zinc-500 dark:text-zinc-400">
        {t(choices.some(({ node }) => !blocked(node)) ? 'canvasNodes.ports.pickCanvasFrame' : 'canvasNodes.ports.noFrameImages')}
      </p>
      {reconnecting && otherId && (
        <p className="px-1 pb-2 text-xs text-zinc-500 dark:text-zinc-400">
          {t('canvasNodes.ports.reconnectFrameHint', { frame: t(frameLabel[target.role === 'first' ? 'last' : 'first']) })}
        </p>
      )}
      {canSwap && (
        <p className="mb-2 flex items-start gap-1.5 rounded-md bg-neutral-100 px-2 py-1.5 text-xs text-neutral-700 dark:bg-white/8 dark:text-neutral-200">
          <ArrowLeftRight size={12} aria-hidden="true" className="mt-0.5 shrink-0" />
          {t(filled ? 'canvasNodes.ports.swapFrameChoice' : 'canvasNodes.ports.moveFrameChoice', { frame: t(frameLabel[target.role]) })}
        </p>
      )}
      {choices.length > 0 && (
        <div className="grid min-h-0 grid-cols-2 gap-1.5 overflow-y-auto p-1">
          {choices.map(({ node, url }) => {
            const title = canvasNodeTitle(node, t) || t('assets.image');
            const role = node.id === frames?.first ? 'first' : node.id === frames?.last ? 'last' : undefined;
            return (
              <button key={node.id} type="button" title={title} aria-current={currentId === node.id || undefined} disabled={blocked(node)}
                data-frame-choice={node.id} onClick={() => select(node.id)}
                className="min-w-0 overflow-hidden rounded-lg border border-zinc-200 text-left hover:border-neutral-500 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 disabled:opacity-60 aria-[current=true]:border-neutral-500 dark:border-white/10 dark:hover:border-neutral-300 dark:aria-[current=true]:border-neutral-300">
                <span className="relative block">
                  <img src={proxyMediaUrl(url, { thumb: true, width: 240 })} alt="" loading="lazy" draggable={false}
                    className="aspect-video w-full bg-zinc-100 object-cover dark:bg-white/5" />
                  {role && (
                    <span className="absolute left-1 top-1 rounded bg-black/75 px-1 py-0.5 text-[10px] font-medium leading-none text-white">
                      {t('canvasNodes.ports.currentFrame', { frame: t(frameLabel[role]) })}
                    </span>
                  )}
                </span>
                <span className="block truncate px-1.5 py-1 text-xs">{title}</span>
              </button>
            );
          })}
        </div>
      )}
      {error && <p role="alert" className="px-1 pt-1 text-xs text-red-600 dark:text-red-300">{error}</p>}
    </div>, document.body,
  );
}
