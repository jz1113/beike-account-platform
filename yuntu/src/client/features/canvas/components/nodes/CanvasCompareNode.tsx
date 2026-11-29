import { coverComparisonInputs, coverWorkflowRole } from '@client/features/canvas/model/coverBatch';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useI18n } from '@client/shared/i18n';
import { ArrowLeftRight, Eye, GitCompare, LayoutGrid, Maximize2, X } from 'lucide-react';
import React,{ useCallback,useRef,useState } from 'react';
import { createPortal } from 'react-dom';
import type { CanvasNode } from '../../model/types';
import { useCanvasStore } from '../../store/useCanvasStore';

export interface SimpleNodeProps {
  node: CanvasNode;
  nodes: CanvasNode[];
  projectId: string;
  selected?: boolean;
  onPreview?: (url: string, type: 'image' | 'video') => void;
}

type CompareMode = 'side-by-side' | 'tap';

const COMPARE_MODE_ITEMS: Array<{ mode: CompareMode; label: string; Icon: React.ComponentType<{ size?: number; className?: string }> }> = [
  { mode: 'side-by-side', label: '双栏', Icon: LayoutGrid },
  { mode: 'tap', label: '点按', Icon: Eye },
];

export const CanvasCompareNode: React.FC<SimpleNodeProps> = ({ node, nodes, projectId, selected }) => {
  const { t } = useI18n();
  const updateNode = useCanvasStore((s) => s.updateNode);
  const containerRef = useRef<HTMLDivElement>(null);
  const fullscreenRef = useRef<HTMLDivElement>(null);
  const [swapped, setSwapped] = useState(false);
  const [tapShowFirst, setTapShowFirst] = useState(true);
  const [fullscreenOpen, setFullscreenOpen] = useState(false);

  const linkedNodes = (node.referenceNodeIds || []).map((id) => nodes.find((n) => n.id === id)).filter(Boolean) as CanvasNode[];
  const orderedNodes = linkedNodes.length === 2 && linkedNodes[0].type === 'drawing' && linkedNodes[1].type === 'image'
    ? [linkedNodes[1], linkedNodes[0]]
    : linkedNodes;
  const linkedImages = orderedNodes.map((n) => n.imageUrl || n.referenceImageUrl).filter(Boolean) as string[];

  const cover = coverWorkflowRole(node) === 'compare' ? coverComparisonInputs(node, nodes) : undefined;
  const rawFirst = cover ? cover.productUrl || cover.resultUrl : linkedImages[0] || node.compareBeforeUrl || node.referenceImageUrl || node.imageUrl;
  const rawSecond = cover ? cover.productUrl && cover.resultUrl : linkedImages[1] || node.compareAfterUrl;
  const hasSecond = Boolean(rawSecond);
  const firstImage = swapped && hasSecond ? rawSecond : rawFirst;
  const secondImage = swapped && hasSecond ? rawFirst : rawSecond || rawFirst;

  const generatedFirst = (cover && !cover.productUrl) || (swapped && hasSecond);
  const firstLabel = generatedFirst ? '生成' : '原始';
  const secondLabel = generatedFirst ? '原始' : '生成';
  const onlyCoverResult = Boolean(cover?.resultUrl && !cover.productUrl);
  const waitingLabel = onlyCoverResult ? '本次成品无关联原图' : '等待第 2 张图片';

  const mode: CompareMode = node.compareMode === 'tap' ? 'tap' : 'side-by-side';

  const setMode = useCallback(
    (nextMode: CompareMode) => updateNode(projectId, node.id, { compareMode: nextMode }),
    [node.id, projectId, updateNode],
  );

  const toolbar = selected ? (
    <div
      data-image-compare-toolbar="true"
      className="canvas-node-toolbar absolute -top-14 left-1/2 -translate-x-1/2 flex items-center bg-[#1a1a1a]/95 backdrop-blur-md border border-zinc-800 rounded-full px-3 py-1.5 shadow-2xl gap-1 z-50 whitespace-nowrap"
      onMouseDown={(e) => e.stopPropagation()}
      onPointerDown={(e) => e.stopPropagation()}
      onClick={(e) => e.stopPropagation()}
    >
      {COMPARE_MODE_ITEMS.map(({ mode: itemMode, label, Icon }) => {
        const active = mode === itemMode;
        return (
          <div key={itemMode} className="relative group/tip">
            <button
              type="button"
              aria-label={label}
              aria-pressed={active}
              onClick={() => setMode(itemMode)}
              className={`p-1.5 rounded-full transition-colors cursor-pointer ${
                active ? 'bg-white/15 text-white' : 'text-zinc-400 hover:text-white hover:bg-zinc-800'
              }`}
            >
              <Icon size={15} />
            </button>
            <div className="pointer-events-none absolute -top-8 left-1/2 -translate-x-1/2 px-2 py-0.5 bg-zinc-900/95 text-zinc-200 text-[10px] rounded whitespace-nowrap opacity-0 group-hover/tip:opacity-100 transition-opacity border border-zinc-700/80">
              {label}
            </div>
          </div>
        );
      })}
      <div className="w-px h-3.5 bg-zinc-800 mx-0.5" />
      <div className="relative group/tip">
        <button
          type="button"
          aria-label={t('canvasNodes.tools.full')}
          disabled={!firstImage}
          onClick={() => setFullscreenOpen(true)}
          className="p-1.5 text-zinc-400 hover:text-white hover:bg-zinc-800 rounded-full transition-colors disabled:opacity-40 disabled:pointer-events-none cursor-pointer"
        >
          <Maximize2 size={15} />
        </button>
        <div className="pointer-events-none absolute -top-8 left-1/2 -translate-x-1/2 px-2 py-0.5 bg-zinc-900/95 text-zinc-200 text-[10px] rounded whitespace-nowrap opacity-0 group-hover/tip:opacity-100 transition-opacity border border-zinc-700/80">
          {t('canvasNodes.tools.full')}
        </div>
      </div>
    </div>
  ) : null;

  const renderViewport = (viewportRef: React.RefObject<HTMLDivElement | null>) => {
    if (!firstImage) {
      return (
        <div className="w-full h-full flex flex-col items-center justify-center text-zinc-500 bg-[#1f1f1f]/50 rounded-2xl border border-zinc-800 border-dashed">
          <GitCompare size={24} className="mb-2 opacity-50" />
          <span className="text-xs font-medium">{cover ? t('canvasNodes.tools.waitingCover') : t('canvasNodes.tools.connectImages')}</span>
          {!cover && linkedNodes.length > 0 && (
            <span className="mt-1 text-[10px] text-zinc-500">{t('canvasNodes.tools.connectedWaiting', { count: linkedNodes.length })}</span>
          )}
        </div>
      );
    }

    return (
      <div
        ref={viewportRef}
        className={`relative h-full w-full overflow-hidden rounded-2xl border border-zinc-800 bg-[#09090b] select-none group ${
          mode === 'tap' ? 'cursor-pointer' : 'cursor-default'
        }`}
        onClick={
          mode === 'tap' && !onlyCoverResult
            ? (e) => {
                e.stopPropagation();
                setTapShowFirst((v) => !v);
              }
            : undefined
        }
      >
        <div
          className="absolute inset-0 opacity-20 pointer-events-none"
          style={{
            backgroundImage:
              'conic-gradient(#333 90deg, transparent 90deg), conic-gradient(transparent 90deg, #333 90deg)',
            backgroundSize: '16px 16px',
            backgroundPosition: '0 0, 8px 8px',
          }}
        />
        {!hasSecond && (
          <div className="pointer-events-none absolute top-2 left-1/2 z-20 -translate-x-1/2 rounded bg-black/70 px-2 py-0.5 text-[10px] font-medium text-zinc-300 backdrop-blur-sm border border-white/10">
            {cover ? waitingLabel : t('canvasNodes.tools.connectSecond')}
          </div>
        )}
        {hasSecond && (
          <button
            type="button"
            aria-label={t('canvasNodes.tools.swap')}
            title={t('canvasNodes.tools.swap')}
            onMouseDown={(e) => e.stopPropagation()}
            onClick={(e) => {
              e.stopPropagation();
              setSwapped((v) => !v);
            }}
            className="nodrag absolute top-2 right-2 z-20 flex h-6 w-6 items-center justify-center rounded-md border border-white/15 bg-black/55 text-white/90 backdrop-blur-sm transition-colors hover:bg-black/75 cursor-pointer"
          >
            <ArrowLeftRight size={12} />
          </button>
        )}

        {mode === 'side-by-side' && !onlyCoverResult ? (
          <div className="relative z-10 grid h-full w-full grid-cols-2 gap-1 bg-black/70 p-1">
            <div className="relative flex h-full w-full items-center justify-center overflow-hidden rounded-xl bg-black/50">
              <img
                src={proxyMediaUrl(firstImage)}
                alt={firstLabel + t('assets.image')}
                className="h-full w-full object-contain pointer-events-none"
                draggable={false}
              />
              <span className="pointer-events-none absolute bottom-2 left-2 rounded border border-white/10 bg-black/70 px-2 py-0.5 text-[10px] font-medium text-white">
                {firstLabel}
              </span>
            </div>
            <div className="relative flex h-full w-full items-center justify-center overflow-hidden rounded-xl bg-black/50">
              {hasSecond && secondImage ? (
                <img
                  src={proxyMediaUrl(secondImage)}
                  alt={secondLabel + t('assets.image')}
                  className="h-full w-full object-contain pointer-events-none"
                  draggable={false}
                />
              ) : (
                <span className="text-[11px] text-zinc-500">{waitingLabel}</span>
              )}
              <span className="pointer-events-none absolute bottom-2 right-2 rounded border border-white/10 bg-neutral-800/85 px-2 py-0.5 text-[10px] font-medium text-white">
                {secondLabel}
              </span>
            </div>
          </div>
        ) : (
          <div className="relative z-10 h-full w-full">
            <img
              src={proxyMediaUrl((tapShowFirst || !hasSecond ? firstImage : secondImage) || firstImage)}
              alt={(tapShowFirst || !hasSecond ? firstLabel : secondLabel) + t('assets.image')}
              className="w-full h-full object-contain pointer-events-none"
              draggable={false}
            />
            <div className="pointer-events-none absolute bottom-2 left-2 rounded border border-white/10 bg-black/70 px-2 py-0.5 text-[10px] font-medium text-white">
              {tapShowFirst || !hasSecond ? firstLabel : secondLabel}{hasSecond ? ' · 点击切换' : ''}
            </div>
          </div>
        )}
      </div>
    );
  };

  return (
    <div
      className="relative w-full h-full select-none"
      style={{ height: `${node.height || 240}px` }}
    >
      {toolbar}
      {renderViewport(containerRef)}
      {fullscreenOpen &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            role="dialog"
            aria-modal="true"
            aria-label={t('canvasNodes.tools.comparison')}
            className="fixed inset-0 z-[9999] flex flex-col bg-black/90 p-6 backdrop-blur-md"
            onClick={() => setFullscreenOpen(false)}
          >
            <div
              className="mx-auto mb-4 flex items-center gap-2 rounded-full border border-zinc-800 bg-[#1a1a1a]/95 px-3 py-1.5 shadow-2xl"
              onClick={(e) => e.stopPropagation()}
            >
              {COMPARE_MODE_ITEMS.map(({ mode: itemMode, label }) => (
                <button
                  key={itemMode}
                  type="button"
                  onClick={() => setMode(itemMode)}
                  className={`rounded-full px-2.5 py-1 text-xs transition-colors cursor-pointer ${
                    mode === itemMode ? 'bg-white/15 text-white' : 'text-zinc-400 hover:text-white'
                  }`}
                >
                  {label}
                </button>
              ))}
              {hasSecond && (
                <button
                  type="button"
                  onClick={() => setSwapped((v) => !v)}
                  className="rounded-full px-2.5 py-1 text-xs text-zinc-300 hover:bg-zinc-800 hover:text-white cursor-pointer"
                >
                  {t('canvasNodes.tools.swap')}
                </button>
              )}
              <button
                type="button"
                aria-label={t('canvasNodes.tools.closeComparison')}
                onClick={() => setFullscreenOpen(false)}
                className="rounded-full p-1 text-zinc-400 hover:bg-zinc-800 hover:text-white cursor-pointer"
              >
                <X size={15} />
              </button>
            </div>
            <div
              className="mx-auto flex w-full max-w-6xl flex-1 items-center justify-center overflow-hidden"
              onClick={(e) => e.stopPropagation()}
            >
              {renderViewport(fullscreenRef)}
            </div>
          </div>,
          document.body,
        )}
    </div>
  );
};
