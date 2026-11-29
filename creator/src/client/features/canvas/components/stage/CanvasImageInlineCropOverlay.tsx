import { useI18n } from '@client/shared/i18n';
import { useRef, useState } from 'react';
import { Check, ChevronDown, Image as ImageIcon, X } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useCanvasStore } from '../../store/useCanvasStore';
import type { CanvasNode } from '../../model/types';

const CROP_RATIOS = [
  { id: 'original' },
  { id: 'free' },
  { id: '1:1', ratio: 1 },
  { id: '16:9', ratio: 16 / 9 },
  { id: '9:16', ratio: 9 / 16 },
  { id: '4:3', ratio: 4 / 3 },
  { id: '3:4', ratio: 3 / 4 },
  { id: '3:2', ratio: 3 / 2 },
  { id: '2:3', ratio: 2 / 3 },
  { id: '21:9', ratio: 21 / 9 },
] as const;

type CropRatioId = (typeof CROP_RATIOS)[number]['id'];

export function CanvasImageInlineCropOverlay({
  node,
  projectId,
  updateNode,
  setSelectedNodeId,
}: {
  node: CanvasNode;
  projectId: string;
  updateNode: (projectId: string, nodeId: string, patch: Partial<CanvasNode>) => void;
  setSelectedNodeId: (id: string | null) => void;
}) {
  const { t } = useI18n();
  const surfaceRef = useRef<HTMLDivElement>(null);
  const [ratioId, setRatioId] = useState<CropRatioId>('original');
  const [ratioMenuOpen, setRatioMenuOpen] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [rect, setRect] = useState({ x: 0, y: 0, w: 1, h: 1 });

  const imgW = node.resultWidth || node.width || 1000;
  const imgH = node.resultHeight || node.height || 1000;
  const currentRatio = CROP_RATIOS.find(item => item.id === ratioId);
  const ratioLabel = (id: CropRatioId) => {
    if (id === 'original') return t('canvasNodes.imageTools.cropOriginal');
    if (id === 'free') return t('canvasNodes.imageTools.cropFree');
    return id;
  };
  const lockedRatio = ratioId === 'free' ? undefined : currentRatio && 'ratio' in currentRatio
    ? currentRatio.ratio / (imgW / imgH) : 1;

  const applyAspectRatio = (nextId: CropRatioId) => {
    setRatioId(nextId);
    setRatioMenuOpen(false);
    if (nextId === 'free' || nextId === 'original') {
      setRect({ x: 0, y: 0, w: 1, h: 1 });
      return;
    }
    const preset = CROP_RATIOS.find((item) => item.id === nextId);
    const targetAspect = preset && 'ratio' in preset ? preset.ratio : imgW / imgH;
    const normRatio = targetAspect / (imgW / imgH);
    let w = 1;
    let h = w / normRatio;
    if (h > 1) {
      h = 1;
      w = h * normRatio;
    }
    setRect({ x: Math.max(0, (1 - w) / 2), y: Math.max(0, (1 - h) / 2), w, h });
  };

  const startDrag = (mode: 'move' | 'nw' | 'ne' | 'sw' | 'se' | 'n' | 's' | 'w' | 'e', e: React.PointerEvent) => {
    e.preventDefault();
    e.stopPropagation();
    const box = surfaceRef.current?.getBoundingClientRect();
    if (!box || box.width <= 0 || box.height <= 0) return;
    const startX = e.clientX;
    const startY = e.clientY;
    const startRect = { ...rect };
    const clamp = (v: number, min: number, max: number) => Math.min(max, Math.max(min, v));

    const onMove = (ev: PointerEvent) => {
      const dx = (ev.clientX - startX) / box.width;
      const dy = (ev.clientY - startY) / box.height;
      if (mode === 'move') {
        setRect({
          x: clamp(startRect.x + dx, 0, 1 - startRect.w),
          y: clamp(startRect.y + dy, 0, 1 - startRect.h),
          w: startRect.w,
          h: startRect.h,
        });
        return;
      }
      if (lockedRatio) {
        const horizontal = mode.includes('e') ? 1 : mode.includes('w') ? -1 : 0;
        const vertical = mode.includes('s') ? 1 : mode.includes('n') ? -1 : 0;
        const anchorX = startRect.x + (1 - horizontal) * startRect.w / 2;
        const anchorY = startRect.y + (1 - vertical) * startRect.h / 2;
        const roomX = horizontal === 1 ? 1 - anchorX : horizontal === -1 ? anchorX : 2 * Math.min(anchorX, 1 - anchorX);
        const roomY = vertical === 1 ? 1 - anchorY : vertical === -1 ? anchorY : 2 * Math.min(anchorY, 1 - anchorY);
        const byWidth = horizontal && (!vertical || Math.abs(dx) >= Math.abs(dy) * lockedRatio);
        const desired = byWidth ? startRect.w + dx * horizontal : (startRect.h + dy * vertical) * lockedRatio;
        const maxWidth = Math.min(roomX, roomY * lockedRatio);
        const w = clamp(desired, Math.min(maxWidth, 0.12), maxWidth);
        const h = w / lockedRatio;
        setRect({ x: anchorX - (1 - horizontal) * w / 2, y: anchorY - (1 - vertical) * h / 2, w, h });
        return;
      }
      let { x, y, w, h } = startRect;
      if (mode.includes('e')) w = clamp(startRect.w + dx, 0.12, 1 - startRect.x);
      if (mode.includes('s')) h = clamp(startRect.h + dy, 0.12, 1 - startRect.y);
      if (mode.includes('w')) {
        const nx = clamp(startRect.x + dx, 0, startRect.x + startRect.w - 0.12);
        w = startRect.w + (startRect.x - nx);
        x = nx;
      }
      if (mode.includes('n')) {
        const ny = clamp(startRect.y + dy, 0, startRect.y + startRect.h - 0.12);
        h = startRect.h + (startRect.y - ny);
        y = ny;
      }
      setRect({ x, y, w, h });
    };
    const onUp = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
  };

  const handleConfirmCrop = async () => {
    if (!node.imageUrl || confirming) return;
    setConfirming(true);
    try {
      const rawUrl = proxyMediaUrl(node.imageUrl) || node.imageUrl;
      const img = await new Promise<HTMLImageElement>((resolve, reject) => {
        const el = new Image();
        el.crossOrigin = 'anonymous';
        el.onload = () => resolve(el);
        el.onerror = () => {
          if (node.imageUrl && el.src !== node.imageUrl) {
            el.src = node.imageUrl;
            return;
          }
          reject(new Error('加载原图失败'));
        };
        el.src = rawUrl;
      });
      const natW = img.naturalWidth || imgW;
      const natH = img.naturalHeight || imgH;
      let cropW = Math.max(1, Math.round(rect.w * natW));
      let cropH = Math.max(1, Math.round(rect.h * natH));
      if (currentRatio && 'ratio' in currentRatio) {
        const [width, height] = currentRatio.id.split(':').map(Number);
        let divisor = width;
        for (let remainder = height; remainder;) {
          [divisor, remainder] = [remainder, divisor % remainder];
        }
        const unitW = width / divisor, unitH = height / divisor;
        const units = Math.min(Math.floor(cropW / unitW), Math.floor(cropH / unitH));
        if (units > 0) {
          cropW = unitW * units;
          cropH = unitH * units;
        }
      }
      const sx = Math.max(0, Math.min(natW - cropW, Math.round((rect.x + rect.w / 2) * natW - cropW / 2)));
      const sy = Math.max(0, Math.min(natH - cropH, Math.round((rect.y + rect.h / 2) * natH - cropH / 2)));
      const canvas = document.createElement('canvas');
      canvas.width = cropW;
      canvas.height = cropH;
      const ctx = canvas.getContext('2d');
      if (!ctx) throw new Error('无法创建裁剪画布');
      ctx.drawImage(img, sx, sy, cropW, cropH, 0, 0, cropW, cropH);
      const croppedUrl = canvas.toDataURL('image/png');
      const nextId = crypto.randomUUID();
      const displayW = node.width || 320;
      const displayH = Math.max(100, Math.round(displayW * (cropH / cropW)));
      updateNode(projectId, node.id, { activeUploadTool: null });
      useCanvasStore.getState().addNode(projectId, {
        id: nextId,
        type: 'image',
        title: '裁剪',
        defaultTitleKind: 'image-crop-result',
        imageUrl: croppedUrl,
        x: node.x + node.width + 88,
        y: node.y,
        width: displayW,
        height: displayH,
        resultWidth: cropW,
        resultHeight: cropH,
        referenceNodeIds: [node.id],
      });
      setSelectedNodeId(nextId);
    } catch {
      updateNode(projectId, node.id, { activeUploadTool: null });
    } finally {
      setConfirming(false);
    }
  };

  return (
    <>
      <div
        data-inline-crop-toolbar="true"
        onMouseDown={(e) => e.stopPropagation()}
        onPointerDown={(e) => e.stopPropagation()}
        onClick={(e) => e.stopPropagation()}
        className="absolute left-1/2 bottom-full mb-8 -translate-x-1/2 z-[140] inline-flex h-11 items-center gap-2.5 rounded-2xl border border-white/10 bg-[#1c1c1f] px-3 text-xs text-white shadow-[0_14px_36px_rgba(0,0,0,0.65)] select-none whitespace-nowrap pointer-events-auto"
      >
        <button
          type="button"
          title={t('canvasNodes.imageTools.cropCancel')}
          aria-label={t('canvasNodes.imageTools.cropCancel')}
          onClick={() => updateNode(projectId, node.id, { activeUploadTool: null })}
          className="flex h-7 w-7 items-center justify-center rounded-lg text-zinc-300 transition-colors hover:bg-white/10 hover:text-white cursor-pointer"
        >
          <X size={16} />
        </button>
        <div className="h-4 w-px bg-white/12" />
        <div className="relative">
          <button
            type="button"
            onClick={() => setRatioMenuOpen((v) => !v)}
            className="inline-flex h-8 items-center gap-1.5 rounded-lg px-2 text-xs font-medium text-zinc-100 transition-colors hover:bg-white/10 cursor-pointer"
          >
            <ImageIcon size={14} className="text-zinc-300" />
            <span>{ratioLabel(ratioId)}</span>
            <ChevronDown size={13} className="text-zinc-400" />
          </button>
          {ratioMenuOpen && (
            <div className="absolute left-1/2 top-full z-[150] mt-2 flex min-w-[128px] -translate-x-1/2 flex-col overflow-hidden rounded-xl border border-white/12 bg-[#1a1a1e] py-1 shadow-2xl">
              {CROP_RATIOS.map((item) => {
                const active = item.id === ratioId;
                return (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => applyAspectRatio(item.id)}
                    className={`flex w-full items-center justify-between px-3 py-1.5 text-left text-xs transition-colors cursor-pointer ${
                      active ? 'bg-[#362923] text-[#f5b895]' : 'text-zinc-200 hover:bg-[#362923]/70 hover:text-[#f5b895]'
                    }`}
                  >
                    <span>{ratioLabel(item.id)}</span>
                    {active && <Check size={12} />}
                  </button>
                );
              })}
            </div>
          )}
        </div>
        <button
          type="button"
          disabled={confirming}
          onClick={() => void handleConfirmCrop()}
          className="rounded-xl bg-white px-3.5 py-1.5 text-xs font-semibold text-zinc-900 transition-colors hover:bg-zinc-100 disabled:opacity-50 cursor-pointer"
        >
          {t(confirming ? 'canvasNodes.imageTools.cropWorking' : 'common.confirm')}
        </button>
      </div>

      <div
        ref={surfaceRef}
        data-inline-crop-overlay="true"
        onMouseDown={(e) => e.stopPropagation()}
        onClick={(e) => e.stopPropagation()}
        className="absolute inset-0 z-30 overflow-visible select-none pointer-events-auto"
      >
        {/* 外部暗化遮罩层：限制在图片圆角内，避免溢出 */}
        <div className="pointer-events-none absolute inset-0 overflow-hidden rounded-2xl">
          <div
            style={{
              left: `${rect.x * 100}%`,
              top: `${rect.y * 100}%`,
              width: `${rect.w * 100}%`,
              height: `${rect.h * 100}%`,
              boxShadow: '0 0 0 9999px rgba(0, 0, 0, 0.56)',
            }}
            className="absolute"
          />
        </div>

        {/* 裁剪框与控制手柄层：overflow-visible 保证全屏时四角与四边手柄不被圆角裁切，双层对比阴影保证浅色底图同样清晰 */}
        <div
          onPointerDown={(e) => startDrag('move', e)}
          style={{
            left: `${rect.x * 100}%`,
            top: `${rect.y * 100}%`,
            width: `${rect.w * 100}%`,
            height: `${rect.h * 100}%`,
          }}
          className="absolute border-2 border-white shadow-[0_0_0_1px_rgba(0,0,0,0.65),inset_0_0_0_1px_rgba(0,0,0,0.45)] cursor-move"
        >
          <div className="pointer-events-none absolute inset-0">
            <div className="absolute inset-y-0 left-1/3 w-px bg-white/85 shadow-[0_0_1.5px_rgba(0,0,0,0.75)]" />
            <div className="absolute inset-y-0 left-2/3 w-px bg-white/85 shadow-[0_0_1.5px_rgba(0,0,0,0.75)]" />
            <div className="absolute inset-x-0 top-1/3 h-px bg-white/85 shadow-[0_0_1.5px_rgba(0,0,0,0.75)]" />
            <div className="absolute inset-x-0 top-2/3 h-px bg-white/85 shadow-[0_0_1.5px_rgba(0,0,0,0.75)]" />
          </div>
          <div onPointerDown={(e) => startDrag('nw', e)} className="absolute -left-1 -top-1 h-5 w-5 border-l-4 border-t-4 border-white drop-shadow-[0_1px_2.5px_rgba(0,0,0,0.85)] cursor-nwse-resize" />
          <div onPointerDown={(e) => startDrag('ne', e)} className="absolute -right-1 -top-1 h-5 w-5 border-r-4 border-t-4 border-white drop-shadow-[0_1px_2.5px_rgba(0,0,0,0.85)] cursor-nesw-resize" />
          <div onPointerDown={(e) => startDrag('sw', e)} className="absolute -bottom-1 -left-1 h-5 w-5 border-b-4 border-l-4 border-white drop-shadow-[0_1px_2.5px_rgba(0,0,0,0.85)] cursor-nesw-resize" />
          <div onPointerDown={(e) => startDrag('se', e)} className="absolute -bottom-1 -right-1 h-5 w-5 border-b-4 border-r-4 border-white drop-shadow-[0_1px_2.5px_rgba(0,0,0,0.85)] cursor-nwse-resize" />
          <div onPointerDown={(e) => startDrag('n', e)} className="absolute -top-1 left-1/2 h-1.5 w-8 -translate-x-1/2 rounded-full bg-white shadow-[0_1px_2.5px_rgba(0,0,0,0.85)] cursor-ns-resize" />
          <div onPointerDown={(e) => startDrag('s', e)} className="absolute -bottom-1 left-1/2 h-1.5 w-8 -translate-x-1/2 rounded-full bg-white shadow-[0_1px_2.5px_rgba(0,0,0,0.85)] cursor-ns-resize" />
          <div onPointerDown={(e) => startDrag('w', e)} className="absolute -left-1 top-1/2 h-8 w-1.5 -translate-y-1/2 rounded-full bg-white shadow-[0_1px_2.5px_rgba(0,0,0,0.85)] cursor-ew-resize" />
          <div onPointerDown={(e) => startDrag('e', e)} className="absolute -right-1 top-1/2 h-8 w-1.5 -translate-y-1/2 rounded-full bg-white shadow-[0_1px_2.5px_rgba(0,0,0,0.85)] cursor-ew-resize" />
        </div>
      </div>
    </>
  );
}
