import { CanvasTextReferenceTile } from '../prompt/CanvasTextReferenceTile';
import { useI18n } from '@client/shared/i18n';
import { type DragEvent, Fragment, type ReactNode, type RefObject, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { ArrowLeftRight, Eye, EyeOff, FileText, Image as ImageIcon, Loader2, Plus, Search, Upload, UserRound, Video, X } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { canReferenceVideo, isTextSource } from "../../model/canvasGraph";
import { formatCanvasNodeReadableTitle } from "../../application/canvasNodeTitle";
import type { CanvasNode } from '../../model/types';
import { CanvasPromptReferenceThumbnail } from '../prompt/CanvasPromptInput';

export interface CanvasDrawingReferenceBarProps {
  isVideo: boolean;
  videoMode: string;
  frameUrls?: { first?: string; last?: string };
  uploading: boolean;
  disabled?: boolean;
  linkedMediaOnly?: boolean;
  fileInputRef: RefObject<HTMLInputElement | null>;
  refs: string[];
  referenceNames: string[];
  linkedNodes: CanvasNode[];
  linkedTextNodes: CanvasNode[];
  availableCanvasMediaNodes: CanvasNode[];
  showUpstreamTextPreview?: boolean;
  onToggleUpstreamTextPreview?: () => void;
  onOpenCharacterLibrary?: () => void;
  onUploadFiles: (files: File[]) => void;
  onInsertMediaRef: (index: number) => void;
  onInsertTextRef: (token: string) => void;
  onRemoveMediaRef: (url: string) => void;
  onSwapFirstLast?: () => void;
  onMoveMediaRef?: (index: number, direction: -1 | 1) => void;
  onReorderMediaRef?: (fromIndex: number, toIndex: number) => void;
  onConnectCanvasNode: (nodeId: string) => void;
  onDisconnectTextNode: (nodeId: string) => void;
  leftSlot?: ReactNode;
  rightSlot?: ReactNode;
  compact?: boolean;
}

/** 生成节点的参考素材栏，统一承载上传、素材库选择和画布连线。 */
export function CanvasDrawingReferenceBar({
  isVideo,
  videoMode,
  frameUrls,
  uploading,
  disabled = false,
  linkedMediaOnly = false,
  fileInputRef,
  refs,
  referenceNames,
  linkedNodes,
  linkedTextNodes,
  availableCanvasMediaNodes,
  showUpstreamTextPreview,
  onToggleUpstreamTextPreview,
  onOpenCharacterLibrary,
  onUploadFiles,
  onInsertMediaRef,
  onInsertTextRef,
  onRemoveMediaRef,
  onSwapFirstLast,
  onMoveMediaRef,
  onReorderMediaRef,
  onConnectCanvasNode,
  onDisconnectTextNode,
  leftSlot,
  rightSlot,
  compact = false,
}: CanvasDrawingReferenceBarProps) {
  const { t } = useI18n();
  const [menuOpen, setMenuOpen] = useState(false);
  const [canvasPickerExpanded, setCanvasPickerExpanded] = useState(false);
  const [canvasSearch, setCanvasSearch] = useState('');
  const [dragIndex, setDragIndex] = useState<number | null>(null);
  const [dragOverIndex, setDragOverIndex] = useState<number | null>(null);
  const [hoveredRef, setHoveredRef] = useState<{
    url: string;
    isVideo: boolean;
    label: string;
    left: number;
    top: number;
  } | null>(null);
  const addWrapRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!menuOpen) {
      setCanvasPickerExpanded(false);
      setCanvasSearch('');
      return;
    }
    const handleOutside = (event: PointerEvent) => {
      if (!addWrapRef.current?.contains(event.target as Node)) setMenuOpen(false);
    };
    const handleKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.stopPropagation();
        setMenuOpen(false);
      }
    };
    document.addEventListener('pointerdown', handleOutside);
    document.addEventListener('keydown', handleKey, true);
    return () => {
      document.removeEventListener('pointerdown', handleOutside);
      document.removeEventListener('keydown', handleKey, true);
    };
  }, [menuOpen]);

  const filteredCandidates = useMemo(() => {
    const query = canvasSearch.trim().toLowerCase();
    if (!query) return availableCanvasMediaNodes;
    return availableCanvasMediaNodes.filter((item) =>
      (item.title || '').toLowerCase().includes(query) ||
      (item.content || '').toLowerCase().includes(query) ||
      item.id.toLowerCase().includes(query),
    );
  }, [availableCanvasMediaNodes, canvasSearch]);

  const firstLast = isVideo && videoMode === 'first_last_frame';
  const showSwapButton = firstLast && refs.length >= 2 && (onSwapFirstLast || frameUrls?.first || frameUrls?.last);

  const handleTileDropFiles = (event: DragEvent<HTMLElement>) => {
    if (linkedMediaOnly) return;
    const files = Array.from(event.dataTransfer.files || []);
    if (!files.length) return;
    event.preventDefault();
    event.stopPropagation();
    onUploadFiles(files);
  };

  const addReference = !linkedMediaOnly && (
    <div ref={addWrapRef} className={compact ? "canvas-generation-reference-actions" : "relative shrink-0"}>
      <button
        type="button"
        data-reference-add-trigger="true"
        disabled={uploading || disabled}
        aria-label={t('canvasNodes.drawing.upload')}
        aria-haspopup="menu"
        aria-expanded={menuOpen}
        title={t('canvasNodes.drawing.upload')}
        onClick={() => setMenuOpen(open => !open)}
        onDragOver={(event) => {
          if (!disabled && Array.from(event.dataTransfer.types || []).includes('Files')) {
            event.preventDefault();
            event.stopPropagation();
          }
        }}
        onDrop={(event) => {
          if (!disabled) handleTileDropFiles(event);
        }}
        className={compact ? 'canvas-generation-action' : `flex size-[38px] items-center justify-center rounded-[10px] border transition-colors cursor-pointer disabled:opacity-50 ${
          menuOpen
            ? 'border-zinc-400 bg-zinc-200 text-zinc-900 dark:border-white/25 dark:bg-white/[0.16] dark:text-white'
            : 'border-zinc-200 bg-zinc-100 text-zinc-500 hover:bg-zinc-200/80 hover:text-zinc-800 dark:border-white/[0.1] dark:bg-white/[0.08] dark:text-white/60 dark:hover:bg-white/[0.14] dark:hover:text-white/95'
        }`}
      >
        {uploading ? <Loader2 size={16} className="animate-spin" /> : <Plus size={18} strokeWidth={1.75} aria-hidden="true" />}
      </button>

      {menuOpen && (
        <div
          role="menu"
          data-reference-add-menu="true"
          onMouseDown={(event) => event.stopPropagation()}
          onClick={(event) => event.stopPropagation()}
          className="absolute bottom-full left-0 z-[170] mb-2 w-60 rounded-xl border border-zinc-200 bg-white p-1.5 text-xs text-zinc-700 shadow-xl dark:border-zinc-800 dark:bg-[#232326] dark:text-zinc-200"
        >
          <button
            type="button"
            role="menuitem"
            onClick={() => {
              setMenuOpen(false);
              fileInputRef.current?.click();
            }}
            className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left hover:bg-zinc-100 dark:hover:bg-white/[0.08] cursor-pointer"
          >
            <Upload size={14} className="shrink-0 opacity-75" />
            <span>{t('canvasNodes.drawing.pickFiles')}</span>
          </button>

          {onOpenCharacterLibrary && (
            <button
              type="button"
              role="menuitem"
              title={t('canvasNodes.drawing.openCharacterLib')}
              onClick={() => {
                setMenuOpen(false);
                onOpenCharacterLibrary();
              }}
              className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left hover:bg-zinc-100 dark:hover:bg-white/[0.08] cursor-pointer"
            >
              <UserRound size={14} className="shrink-0 opacity-75" />
              <span>{t('canvasNodes.drawing.characterLib')}</span>
            </button>
          )}

          <div className="my-1 h-px bg-zinc-100 dark:bg-white/[0.08]" />

          <button
            type="button"
            role="menuitem"
            disabled={availableCanvasMediaNodes.length === 0}
            onClick={() => setCanvasPickerExpanded((prev) => !prev)}
            className="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left hover:bg-zinc-100 disabled:opacity-45 disabled:pointer-events-none dark:hover:bg-white/[0.08] cursor-pointer"
          >
            <span className="flex items-center gap-2">
              <ImageIcon size={14} className="shrink-0 opacity-75" />
              <span>{t('canvasNodes.drawing.canvasRef')}</span>
            </span>
            <span className="text-[11px] tabular-nums text-zinc-400 dark:text-zinc-500">
              {availableCanvasMediaNodes.length}
            </span>
          </button>

          {canvasPickerExpanded && (
            <div className="mt-1 space-y-1 border-t border-zinc-100 pt-1.5 dark:border-white/[0.08]">
              {availableCanvasMediaNodes.length > 5 && (
                <label className="flex items-center gap-1.5 rounded-lg bg-zinc-100 px-2 py-1 dark:bg-black/30">
                  <Search size={12} className="shrink-0 text-zinc-400" />
                  <input
                    value={canvasSearch}
                    onChange={(event) => setCanvasSearch(event.target.value)}
                    placeholder={t('common.search')}
                    className="w-full bg-transparent text-[11px] outline-none placeholder:text-zinc-400"
                  />
                </label>
              )}
              <div className="max-h-44 space-y-0.5 overflow-y-auto">
                {filteredCandidates.length === 0 ? (
                  <p className="px-2 py-1.5 text-[11px] text-zinc-400">{t('canvasNodes.drawing.noCanvasRefs')}</p>
                ) : (
                  filteredCandidates.map((cand, idx) => {
                    const isTxt = isTextSource(cand);
                    const isVid = !isTxt && canReferenceVideo(cand) && Boolean(cand.videoUrl || isVideoMediaUrl(cand.imageUrl));
                    const url = cand.videoUrl || cand.imageUrl;
                    const label = formatCanvasNodeReadableTitle(cand.title, isTxt ? 'text' : isVid ? 'video' : 'image', idx + 1);
                    return (
                      <button
                        key={cand.id}
                        type="button"
                        onClick={() => {
                          onConnectCanvasNode(cand.id);
                          setMenuOpen(false);
                        }}
                        className="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left hover:bg-zinc-100 dark:hover:bg-white/[0.08] cursor-pointer"
                      >
                        <span className="flex size-6 shrink-0 items-center justify-center overflow-hidden rounded bg-zinc-100 dark:bg-white/[0.08]">
                          {url ? (
                            <CanvasPromptReferenceThumbnail url={url} isVideo={isVid} />
                          ) : isTxt ? (
                            <FileText size={12} />
                          ) : isVid ? (
                            <Video size={12} />
                          ) : (
                            <ImageIcon size={12} />
                          )}
                        </span>
                        <span className="min-w-0 flex-1 truncate text-[11px]">{label}</span>
                      </button>
                    );
                  })
                )}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
  const thumbnails = (
    <>
      {refs.map((url, idx) => {
        const refName = referenceNames[idx] || `${isVideoMediaUrl(url) ? '视频' : '图片'}${idx + 1}`;
        const slotTag = firstLast ? (idx === 0 ? '首' : idx === 1 ? '尾' : `${idx + 1}`) : `${idx + 1}`;
        const matchedNode = linkedNodes.find((item) => item.videoUrl === url || item.imageUrl === url);
        const isVid = Boolean(matchedNode?.videoUrl || isVideoMediaUrl(url));
        const poster = matchedNode?.imageUrl && !isVideoMediaUrl(matchedNode.imageUrl) ? matchedNode.imageUrl : undefined;
        const label = matchedNode
          ? formatCanvasNodeReadableTitle(matchedNode.title, isVid ? 'video' : 'image', idx + 1)
          : `@${refName}`;

        return (
          <Fragment key={url}>
            {idx === 1 && showSwapButton && (
              <button
                type="button"
                title={t('canvasNodes.drawing.swapFrames')}
                aria-label={t('canvasNodes.drawing.swap')}
                onClick={() => onSwapFirstLast?.()}
                className="flex size-6 shrink-0 items-center justify-center rounded-lg border border-zinc-200 bg-zinc-100 text-zinc-500 hover:bg-zinc-200 hover:text-zinc-900 dark:border-white/[0.08] dark:bg-white/[0.06] dark:text-zinc-400 dark:hover:bg-white/[0.12] dark:hover:text-white transition-colors cursor-pointer"
              >
                <ArrowLeftRight size={12} />
              </button>
            )}
            <div
              draggable={refs.length > 1}
              onDragStart={(event) => {
                setDragIndex(idx);
                event.dataTransfer.effectAllowed = 'move';
                event.dataTransfer.setData('text/plain', String(idx));
              }}
              onDragOver={(event) => {
                if (dragIndex !== null && dragIndex !== idx) {
                  event.preventDefault();
                  setDragOverIndex(idx);
                }
              }}
              onDragLeave={() => {
                if (dragOverIndex === idx) setDragOverIndex(null);
              }}
              onDrop={(event) => {
                event.preventDefault();
                if (dragIndex !== null && dragIndex !== idx) {
                  if (onReorderMediaRef) onReorderMediaRef(dragIndex, idx);
                  else if (onMoveMediaRef) onMoveMediaRef(dragIndex, dragIndex < idx ? 1 : -1);
                }
                setDragIndex(null);
                setDragOverIndex(null);
              }}
              onDragEnd={() => {
                setDragIndex(null);
                setDragOverIndex(null);
              }}
              onMouseEnter={(event) => {
                const rect = event.currentTarget.getBoundingClientRect();
                setHoveredRef({
                  url,
                  isVideo: isVid,
                  label: `@${refName}`,
                  left: Math.min(window.innerWidth - 116, Math.max(12, rect.left + rect.width / 2 - 50)),
                  top: Math.max(12, rect.top - 112),
                });
              }}
              onMouseLeave={() => setHoveredRef(null)}
              onKeyDown={(event) => {
                if (!event.altKey) return;
                if (event.key === 'ArrowLeft' && idx > 0) {
                  event.preventDefault();
                  onMoveMediaRef?.(idx, -1);
                } else if (event.key === 'ArrowRight' && idx < refs.length - 1) {
                  event.preventDefault();
                  onMoveMediaRef?.(idx, 1);
                }
              }}
              className={`group relative ${compact ? "size-11" : "size-[38px]"} shrink-0 rounded-[10px] border transition-all ${
                dragOverIndex === idx
                  ? 'border-neutral-500 ring-2 ring-neutral-500/30 dark:border-neutral-300 dark:ring-white/25'
                  : 'border-black/[0.1] bg-zinc-100 dark:border-white/[0.12] dark:bg-[#2a2a2e]'
              }`}
            >
              <button
                type="button"
                aria-label={t('canvasNodes.drawing.mentionReference', { name: refName })}
                title={t('canvasNodes.drawing.insertRef', { name: refName })}
                onClick={() => onInsertMediaRef(idx)}
                className="relative block h-full w-full overflow-hidden rounded-[9px] cursor-pointer"
              >
                <CanvasPromptReferenceThumbnail url={url} poster={poster} isVideo={isVid} />
                <span className="pointer-events-none absolute bottom-0.5 left-0.5 rounded-[4px] bg-black/70 px-1 text-[9px] font-semibold leading-[14px] text-white">
                  {slotTag}
                </span>
              </button>
              <button
                type="button"
                aria-label={t('canvasNodes.drawing.removeReference', { name: label })}
                title={t('canvasNodes.drawing.removeReference', { name: label })}
                onClick={(event) => {
                  event.stopPropagation();
                  setHoveredRef(null);
                  onRemoveMediaRef(url);
                }}
                className="absolute -right-1 -top-1 z-10 flex size-4 items-center justify-center rounded-full border border-white/25 bg-zinc-900/90 text-white opacity-0 shadow-sm transition-opacity group-hover:opacity-100 focus-visible:opacity-100 hover:bg-rose-600 cursor-pointer"
              >
                <X size={10} />
              </button>
            </div>
          </Fragment>
        );
      })}

      {linkedTextNodes.map((source, idx) => (
        <CanvasTextReferenceTile
          key={source.id} source={source} index={idx + 1} disabled={disabled}
          onInsert={onInsertTextRef} onDisconnect={onDisconnectTextNode}
        />
      ))}
      {linkedTextNodes.length > 0 && onToggleUpstreamTextPreview && (
        <button
          type="button"
          title={showUpstreamTextPreview ? t('canvasNodes.drawing.hideUpstream') : t('canvasNodes.drawing.viewUpstream')}
          aria-label={showUpstreamTextPreview ? t('canvasNodes.drawing.hideUpstream') : t('canvasNodes.drawing.viewUpstream')}
          onClick={onToggleUpstreamTextPreview}
          className="flex h-7 w-7 items-center justify-center rounded-[8px] border border-zinc-200/80 bg-zinc-100/80 text-zinc-500 hover:bg-zinc-200 hover:text-zinc-800 dark:border-white/[0.08] dark:bg-white/[0.06] dark:text-zinc-400 dark:hover:text-white transition-colors cursor-pointer"
        >
          {showUpstreamTextPreview ? <EyeOff size={12} /> : <Eye size={12} />}
        </button>
      )}
    </>
  );

  return (
    <div className={compact ? "canvas-generation-references" : "mb-1 flex min-h-[38px] flex-wrap items-center gap-2"}>
      {!linkedMediaOnly && <input
        ref={fileInputRef}
        type="file"
        multiple
        accept={isVideo ? 'image/*,video/*' : 'image/*'}
        onChange={(event) => {
          const files = Array.from(event.target.files || []);
          event.target.value = '';
          if (files.length) onUploadFiles(files);
        }}
        className="hidden"
      />}

      {compact ? (
        <>
          <div className="canvas-generation-actions">
            {addReference}
            {leftSlot}
            {rightSlot && <div className="canvas-generation-actions-end">{rightSlot}</div>}
          </div>
          {(refs.length > 0 || linkedTextNodes.length > 0) && <div className="canvas-generation-thumbnails">{thumbnails}</div>}
        </>
      ) : (
        <>
          {addReference}
          {leftSlot}
          {thumbnails}
          {rightSlot && <div className="ml-auto flex shrink-0 items-center gap-1">{rightSlot}</div>}
        </>
      )}

      {hoveredRef &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            style={{ position: 'fixed', left: hoveredRef.left, top: hoveredRef.top, width: 100, height: 100, zIndex: 9999 }}
            className="pointer-events-none overflow-hidden rounded-xl border border-white/15 bg-zinc-900 shadow-2xl"
          >
            {hoveredRef.isVideo ? (
              <video
                src={proxyMediaUrl(hoveredRef.url, { asVideo: true })}
                muted
                autoPlay
                loop
                playsInline
                className="h-full w-full object-cover"
              />
            ) : (
              <img src={proxyMediaUrl(hoveredRef.url, { thumb: true, width: 200 })} alt="" className="h-full w-full object-cover" />
            )}
            <span className="absolute bottom-1 left-1 rounded bg-black/75 px-1.5 py-0.5 text-[10px] font-medium text-white">
              {hoveredRef.label}
            </span>
          </div>,
          document.body,
        )}
    </div>
  );
}
