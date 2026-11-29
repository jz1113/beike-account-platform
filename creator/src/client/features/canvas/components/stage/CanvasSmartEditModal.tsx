import { createPortal } from 'react-dom';
import { ArrowUp, ArrowUpRight, Check, ChevronDown, Circle, Pencil, Redo2, Sparkles, Type, Undo2, X } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useAppStore } from '@client/store';
import { useCanvasStore } from '../../store/useCanvasStore';
import { drawingGeometry } from "../../model/canvasNodeGeometry";
import { formatMarkerCoordinateTag, renderSmartEditComposite, type SmartEditElement } from "../../application/smartEditRenderer";
import type { CanvasNode } from '../../model/types';
import { useCanvasSmartEdit, MAX_SMART_EDIT_HISTORY, SMART_EDIT_COLORS } from "./useCanvasSmartEdit";
import type { SmartEditTool, CanvasSmartEditModalProps } from "./useCanvasSmartEdit";

const SMART_EDIT_TOOLS: Array<{ id: SmartEditTool; icon?: typeof Pencil }> = [
  { id: 'mark' },
  { id: 'brush', icon: Pencil },
  { id: 'arrow', icon: ArrowUpRight },
  { id: 'text', icon: Type },
  { id: 'circle', icon: Circle },
];

export function CanvasSmartEditModal(props: CanvasSmartEditModalProps) {
  const {
    textDraft, setTextDraft, setHistory, pushElements, elements, canSubmit, setSubmitting,
    stageSize, naturalSize, prompt, node, projectId, t, selectedModel,
    updateNode, setSelectedNodeId, setEditingDrawingId, handleClose, imageRef, syncStageMetrics, canvasRef,
    handleCanvasPointerDown, handleCanvasPointerMove, finishPointerInteraction, tool, textInputRef, commitTextDraft, setTool,
    canUndo, canRedo, color, setColor, promptInputRef, markers, setPrompt,
    modelMenuRef, setModelMenuOpen, modelMenuOpen, configuredModels, setSelectedModelId,
  } = useCanvasSmartEdit(props);

  const handleUndo = () => {
    if (textDraft) { setTextDraft(null); return; }
    setHistory((prev) => {
      if (prev.past.length === 0) return prev;
      return {
        past: prev.past.slice(0, -1),
        present: prev.past[prev.past.length - 1],
        future: [prev.present, ...prev.future],
      };
    });
  };

  const handleRedo = () => {
    setHistory((prev) => {
      if (prev.future.length === 0) return prev;
      const [next, ...rest] = prev.future;
      return { past: [...prev.past.slice(-(MAX_SMART_EDIT_HISTORY - 1)), prev.present], present: next, future: rest };
    });
  };

  const removeMarkerById = (markerId: string) => {
    pushElements(elements.filter((item) => item.id !== markerId));
  };

  const handleSubmit = async () => {
    if (!canSubmit) return;
    setSubmitting(true);
    try {
      let finalElements = elements;
      if (textDraft && textDraft.value.trim()) {
        finalElements = [
          ...elements,
          { id: textDraft.id, type: 'text', color: textDraft.color, fontSize: textDraft.fontSize, x: textDraft.x, y: textDraft.y, text: textDraft.value.trim() },
        ];
        setTextDraft(null);
      }

      const activeMarkers = finalElements.filter(
        (item): item is Extract<SmartEditElement, { type: 'marker' }> => item.type === 'marker'
      );
      const visualElements = finalElements.filter((item) => item.type !== 'marker');
      const w = Math.max(1, stageSize.width || naturalSize.width || 1000);
      const h = Math.max(1, stageSize.height || naturalSize.height || 1000);
      const markerTags = activeMarkers.map((m, idx) => `标记${idx + 1} ${formatMarkerCoordinateTag(m, w, h)}`);

      const combinedPrompt = [
        markerTags.join(' '),
        prompt.trim() || (visualElements.length > 0 ? '按照画面中的标注修改图片' : ''),
      ].filter(Boolean).join(' ').trim();

      const store = useCanvasStore.getState();
      const baseGap = 120;
      let upstreamSourceId = node.id;
      let downstreamX = node.x + node.width + baseGap;
      const downstreamY = node.y;

      if (visualElements.length > 0) {
        try {
          const annotated = await renderSmartEditComposite({
            imageUrl: node.imageUrl,
            allElements: finalElements,
            naturalSize,
            stageSize,
          });
          if (annotated) {
            const annotatedId = crypto.randomUUID();
            const annotatedW = node.width || 280;
            const annotatedH = node.height || 280;
            store.addNode(projectId, {
              id: annotatedId, type: 'image', title: t('canvasNodes.smartEdit.annotated'), imageUrl: annotated.dataUrl,
              resultWidth: annotated.width, resultHeight: annotated.height,
              x: downstreamX, y: downstreamY, width: annotatedW, height: annotatedH, referenceNodeIds: [node.id],
            });
            upstreamSourceId = annotatedId;
            downstreamX += annotatedW + baseGap;
          }
        } catch {
          // 跨域或导出失败时回退为直接连接原图节点
        }
      }

      const initial = useAppStore.getState();
      const aspect = initial.quickAspectId || '1:1';
      const geom = drawingGeometry({ type: 'drawing', generationKind: 'image', drawing: { aspect } } as CanvasNode);
      const createdId = crypto.randomUUID();
      store.addNode(projectId, {
        id: createdId, type: 'drawing', title: '图片生成', content: combinedPrompt, generationKind: 'image',
        x: downstreamX, y: downstreamY, width: geom.width, height: geom.height, referenceNodeIds: [upstreamSourceId],
        drawing: { model: selectedModel?.id || initial.quickModel, quality: initial.quickQuality || 'medium', aspect, count: 1, references: [] },
      });
      updateNode(projectId, node.id, { activeUploadTool: null });
      setSelectedNodeId(createdId);
      setEditingDrawingId(createdId);
    } finally {
      setSubmitting(false);
    }
  };

  if (typeof document === 'undefined' || !node.imageUrl) return null;

  return createPortal(
    <div
      data-smart-edit-editor="true"
      className="fixed inset-0 z-[10060] flex flex-col items-center justify-between bg-black px-8 pb-7 pt-8 text-white select-none"
      onMouseDown={(e) => e.stopPropagation()}
      onClick={(e) => e.stopPropagation()}
    >
      <button
        type="button"
        aria-label={t('canvasNodes.smartEdit.close')}
        onClick={handleClose}
        className="absolute right-5 top-5 z-20 flex h-9 w-9 items-center justify-center rounded-full bg-white/8 text-white/80 transition hover:bg-white/14 hover:text-white cursor-pointer"
      >
        <X size={18} />
      </button>

      <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-4">
        <div
          data-smart-edit-stage="true"
          className="relative max-h-[72vh] max-w-[min(86vw,920px)] overflow-hidden rounded-[28px] bg-zinc-900 shadow-[0_24px_80px_rgba(0,0,0,0.65)]"
        >
          <img
            ref={imageRef}
            src={proxyMediaUrl(node.imageUrl)}
            alt={node.title || t('canvasNodes.smartEdit.title')}
            crossOrigin="anonymous"
            draggable={false}
            onLoad={syncStageMetrics}
            className="block max-h-[72vh] max-w-[min(86vw,920px)] w-auto h-auto object-contain select-none"
          />

          <canvas
            ref={canvasRef}
            aria-label={t('canvasNodes.smartEdit.canvas')}
            onPointerDown={handleCanvasPointerDown}
            onPointerMove={handleCanvasPointerMove}
            onPointerUp={finishPointerInteraction}
            onPointerCancel={finishPointerInteraction}
            className={`absolute inset-0 h-full w-full touch-none ${tool === 'text' ? 'cursor-text' : 'cursor-crosshair'}`}
          />

          {textDraft && (
            <input
              ref={textInputRef}
              type="text"
              data-smart-edit-text-input="true"
              value={textDraft.value}
              placeholder={t('canvasNodes.smartEdit.input')}
              onChange={(e) => setTextDraft((prev) => (prev ? { ...prev, value: e.target.value } : null))}
              onKeyDown={(e) => {
                e.stopPropagation();
                if (e.key === 'Enter') { e.preventDefault(); commitTextDraft(textDraft); }
                else if (e.key === 'Escape') { e.preventDefault(); setTextDraft(null); }
              }}
              onBlur={() => commitTextDraft(textDraft)}
              style={{ left: `${textDraft.x}px`, top: `${textDraft.y}px`, color: textDraft.color }}
              className="absolute z-20 min-w-[140px] rounded-xl bg-black/55 px-3 py-2 text-lg font-bold outline-none ring-1 ring-white/30 placeholder:text-white/45"
            />
          )}
        </div>

        <div className="relative flex flex-col items-center">
          <div
            data-smart-edit-toolbar="true"
            className="flex items-center gap-1 rounded-full border border-white/8 bg-[#202022] px-2 py-1.5 text-white shadow-[0_14px_34px_rgba(0,0,0,0.45)]"
          >
            {SMART_EDIT_TOOLS.map((item) => {
              const Icon = item.icon;
              const active = tool === item.id;
              const label = t(`canvasNodes.smartEdit.${item.id}`);
              return (
                <button
                  key={item.id}
                  type="button"
                  aria-label={label}
                  onClick={() => {
                    if (textDraft) commitTextDraft(textDraft);
                    setTool(item.id);
                  }}
                  className={`flex h-9 items-center justify-center rounded-full text-[13px] font-medium transition cursor-pointer ${
                    Icon ? 'w-9' : 'min-w-[52px] px-3'
                  } ${active ? 'bg-white/14 text-white' : 'text-white/72 hover:bg-white/8 hover:text-white'}`}
                >
                  {Icon ? <Icon size={16} /> : label}
                </button>
              );
            })}

            <div className="mx-1 h-5 w-px bg-white/10" />

            <button
              type="button"
              aria-label={t('canvasNodes.smartEdit.undo')}
              disabled={!canUndo}
              onClick={handleUndo}
              className="flex h-9 w-9 items-center justify-center rounded-full text-white/72 transition hover:bg-white/8 hover:text-white disabled:cursor-not-allowed disabled:opacity-30 cursor-pointer"
            >
              <Undo2 size={16} />
            </button>

            <button
              type="button"
              aria-label={t('canvasNodes.smartEdit.redo')}
              disabled={!canRedo}
              onClick={handleRedo}
              className="flex h-9 w-9 items-center justify-center rounded-full text-white/72 transition hover:bg-white/8 hover:text-white disabled:cursor-not-allowed disabled:opacity-30 cursor-pointer"
            >
              <Redo2 size={16} />
            </button>
          </div>

          {tool !== 'mark' && (
            <div
              data-smart-edit-palette="true"
              className="absolute left-1/2 top-full z-10 mt-2 flex -translate-x-1/2 items-center gap-1.5 rounded-full border border-white/8 bg-[#202022] px-2.5 py-1.5 shadow-[0_14px_34px_rgba(0,0,0,0.45)]"
            >
              {SMART_EDIT_COLORS.map((swatch) => {
                const selected = color === swatch;
                return (
                  <button
                    key={swatch}
                    type="button"
                    aria-label={t('canvasNodes.smartEdit.color', { color: swatch })}
                    onClick={() => {
                      setColor(swatch);
                      setTextDraft((prev) => (prev ? { ...prev, color: swatch } : null));
                    }}
                    className={`h-6 w-6 rounded-full border transition cursor-pointer ${
                      selected ? 'border-white ring-2 ring-white/30' : 'border-white/20 hover:border-white/50'
                    }`}
                    style={{ backgroundColor: swatch }}
                  />
                );
              })}
            </div>
          )}
        </div>
      </div>

      <div data-smart-edit-composer="true" className="w-[min(760px,calc(100vw-48px))] pt-4">
        {tool === 'mark' && (
          <div className="mb-1.5 px-3 text-right text-[11px] leading-snug text-white/45">
            {t('canvasNodes.smartEdit.markerHelp')}
          </div>
        )}

        <div className="flex items-center gap-2 rounded-full border border-white/10 bg-[rgba(34,34,34,0.82)] px-3 py-1.5 backdrop-blur-xl shadow-[0_20px_50px_rgba(0,0,0,0.55)]">
          <div
            data-smart-edit-prompt="true"
            onClick={() => promptInputRef.current?.focus()}
            className="flex min-h-[36px] min-w-0 flex-1 flex-wrap items-center gap-1.5 px-2 py-0.5 cursor-text"
          >
            {markers.map((marker, idx) => (
              <button
                key={marker.id}
                type="button"
                title={t('canvasNodes.smartEdit.remove')}
                onClick={(e) => {
                  e.stopPropagation();
                  removeMarkerById(marker.id);
                }}
                className="inline-flex items-center gap-1.5 rounded-lg bg-neutral-200 px-2 py-1 text-xs font-medium text-neutral-800 transition hover:bg-neutral-300 dark:bg-neutral-700 dark:text-neutral-100 dark:hover:bg-neutral-600 cursor-pointer"
              >
                <span className="flex h-4 w-4 items-center justify-center rounded-full bg-white text-[10px] font-bold text-neutral-800 dark:bg-neutral-200">
                  {idx + 1}
                </span>
                <span>{t('canvasNodes.smartEdit.marker', { index: idx + 1 })}</span>
              </button>
            ))}

            <input
              ref={promptInputRef}
              type="text"
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              onKeyDown={(e) => {
                e.stopPropagation();
                if (e.key === 'Backspace' && prompt.length === 0 && markers.length > 0) {
                  removeMarkerById(markers[markers.length - 1].id);
                  return;
                }
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault();
                  void handleSubmit();
                }
              }}
              placeholder={markers.length === 0 ? t('canvasNodes.smartEdit.hint') : ''}
              className="min-w-[180px] flex-1 bg-transparent text-[13px] text-white outline-none placeholder:text-white/38"
            />
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            <div ref={modelMenuRef} className="relative">
              <button
                type="button"
                aria-label={t('canvasNodes.smartEdit.model')}
                onClick={() => setModelMenuOpen((prev) => !prev)}
                className="flex h-9 shrink-0 items-center gap-1.5 rounded-full px-3 text-xs text-white/78 transition hover:bg-white/8 hover:text-white cursor-pointer"
              >
                <Sparkles size={13} className="text-white/65" />
                <span className="max-w-[140px] truncate font-medium">
                  {selectedModel?.name || 'GPT Image 2'}
                </span>
                <ChevronDown size={13} className="text-white/55" />
              </button>

              {modelMenuOpen && (
                <div className="absolute bottom-full right-0 z-30 mb-2 min-w-[196px] overflow-hidden rounded-2xl border border-white/10 bg-[#1f1f22]/98 p-1.5 shadow-[0_18px_42px_rgba(0,0,0,0.65)] backdrop-blur-xl">
                  {configuredModels.map((item) => {
                    const isSelected = item.id === selectedModel?.id;
                    return (
                      <button
                        key={item.id}
                        type="button"
                        onClick={() => {
                          setSelectedModelId(item.id);
                          setModelMenuOpen(false);
                        }}
                        className={`flex w-full items-center justify-between gap-2 rounded-xl px-3 py-2 text-left text-xs transition cursor-pointer ${
                          isSelected ? 'bg-white/12 font-semibold text-white' : 'text-white/75 hover:bg-white/6 hover:text-white'
                        }`}
                      >
                        <span className="truncate">{item.name}</span>
                        {isSelected && <Check size={13} className="shrink-0 text-white" />}
                      </button>
                    );
                  })}
                </div>
              )}
            </div>

            <button
              type="button"
              aria-label={t('canvasNodes.smartEdit.submit')}
              disabled={!canSubmit}
              onClick={() => void handleSubmit()}
              className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-white text-zinc-900 transition hover:bg-white/90 disabled:cursor-not-allowed disabled:opacity-35 cursor-pointer"
            >
              <ArrowUp size={16} />
            </button>
          </div>
        </div>
      </div>
    </div>,
    document.body
  );
}
