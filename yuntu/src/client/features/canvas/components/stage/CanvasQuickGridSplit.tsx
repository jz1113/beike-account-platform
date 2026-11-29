import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { ChevronRight } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { useI18n } from '@client/shared/i18n';
import { useCanvasStore } from '../../store/useCanvasStore';
import type { CanvasNode } from '../../model/types';

const MAX_QUICK_SPLIT = 9;

function clampGridCount(value: number): number {
  return Math.max(1, Math.min(MAX_QUICK_SPLIT, value));
}

function QuickSplitDotsIcon({ className = '' }: { className?: string }) {
  const coords = [5, 12, 19];
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width={14}
      height={14}
      viewBox="0 0 24 24"
      fill="currentColor"
      aria-hidden="true"
      className={className}
    >
      {coords.flatMap((cy) =>
        coords.map((cx) => <circle key={`${cx}-${cy}`} cx={cx} cy={cy} r={2.15} />),
      )}
    </svg>
  );
}

/**
 * 执行图片快速切分：先在画布右侧生成 N×M 个带「切分中...」状态的占位图片节点，再逐格裁切填充
 */
export async function runCanvasQuickGridSplit({
  projectId,
  sourceNode,
  rows,
  columns,
}: {
  projectId: string;
  sourceNode: CanvasNode;
  rows: number;
  columns: number;
}): Promise<void> {
  const imageUrl = sourceNode.imageUrl;
  if (!imageUrl) return;
  const rCount = clampGridCount(rows);
  const cCount = clampGridCount(columns);

  const srcW = sourceNode.resultWidth || sourceNode.width || 320;
  const srcH = sourceNode.resultHeight || sourceNode.height || 320;
  const cellAspect = Math.max(0.25, Math.min(4, (srcW / cCount) / Math.max(1, srcH / rCount)));
  const tileW = Math.max(180, Math.min(280, Math.round(sourceNode.width || 260)));
  const tileH = Math.max(120, Math.round(tileW / cellAspect));
  const gapX = 24;
  const gapY = 36;
  const startX = sourceNode.x + sourceNode.width + 88;
  const startY = sourceNode.y;

  const store = useCanvasStore.getState();
  const tileTargets: Array<{ id: string; row: number; col: number }> = [];

  for (let r = 0; r < rCount; r++) {
    for (let c = 0; c < cCount; c++) {
      const id = crypto.randomUUID();
      tileTargets.push({ id, row: r, col: c });
      store.addNode(projectId, {
        id,
        type: 'image',
        title: sourceNode.title || '切分素材',
        status: 'generating',
        imageUrl: undefined,
        x: startX + c * (tileW + gapX),
        y: startY + r * (tileH + gapY),
        width: tileW,
        height: tileH,
        specialized: {
          operation: 'quick-split',
        },
      });
    }
  }

  try {
    const rawUrl = proxyMediaUrl(imageUrl) || imageUrl;
    const img = await new Promise<HTMLImageElement>((resolve, reject) => {
      const el = new Image();
      el.crossOrigin = 'anonymous';
      el.onload = () => resolve(el);
      el.onerror = () => {
        if (el.src !== imageUrl) {
          el.src = imageUrl;
          return;
        }
        reject(new Error('加载源图片失败'));
      };
      el.src = rawUrl;
    });

    const natW = img.naturalWidth || srcW;
    const natH = img.naturalHeight || srcH;

    for (const tile of tileTargets) {
      await new Promise((res) => window.setTimeout(res, 75));
      const sx = Math.round((tile.col * natW) / cCount);
      const ex = Math.round(((tile.col + 1) * natW) / cCount);
      const sy = Math.round((tile.row * natH) / rCount);
      const ey = Math.round(((tile.row + 1) * natH) / rCount);
      const sw = Math.max(1, ex - sx);
      const sh = Math.max(1, ey - sy);

      const canvas = document.createElement('canvas');
      canvas.width = sw;
      canvas.height = sh;
      const ctx = canvas.getContext('2d');
      if (!ctx) continue;
      ctx.drawImage(img, sx, sy, sw, sh, 0, 0, sw, sh);
      const dataUrl = canvas.toDataURL('image/png');

      useCanvasStore.getState().updateNode(projectId, tile.id, {
        imageUrl: dataUrl,
        status: 'idle',
        resultWidth: sw,
        resultHeight: sh,
        specialized: undefined,
      });
    }
  } catch {
    for (const tile of tileTargets) {
      useCanvasStore.getState().updateNode(projectId, tile.id, {
        status: 'error',
        content: '切分失败，请重试',
      });
    }
  }
}

/**
 * 桥豆麻衣酱同款 9×9 快速切分网格选择器子菜单
 */
export function CanvasQuickSplitSubmenu({
  node,
  projectId,
  onRequestClose,
}: {
  node: CanvasNode;
  projectId: string;
  onRequestClose: () => void;
}) {
  const { t } = useI18n();
  const { isDark } = useAppTheme();
  const triggerRef = useRef<HTMLDivElement>(null);
  const popupRef = useRef<HTMLDivElement>(null);
  const gridRef = useRef<HTMLDivElement>(null);
  const timerRef = useRef<number | null>(null);
  const selectionRef = useRef({ rows: 2, columns: 2 });
  const [open, setOpen] = useState(false);
  const [selection, setSelection] = useState({ rows: 2, columns: 2 });

  const updateSelection = useCallback((next: { rows: number; columns: number }) => {
    const cur = selectionRef.current;
    if (cur.rows !== next.rows || cur.columns !== next.columns) {
      selectionRef.current = next;
      setSelection(next);
    }
  }, []);

  const clearTimer = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  const handleOpen = useCallback(() => {
    clearTimer();
    setOpen(true);
  }, [clearTimer]);

  const handleDelayedClose = useCallback(() => {
    clearTimer();
    timerRef.current = window.setTimeout(() => setOpen(false), 140);
  }, [clearTimer]);

  useEffect(() => clearTimer, [clearTimer]);

  useLayoutEffect(() => {
    if (!open) return;
    const syncPosition = () => {
      const triggerEl = triggerRef.current;
      const popupEl = popupRef.current;
      if (!triggerEl || !popupEl) return;
      const tr = triggerEl.getBoundingClientRect();
      const pr = popupEl.getBoundingClientRect();
      const pad = 8;
      const gap = 8;
      const left =
        tr.right + gap + pr.width <= window.innerWidth - pad
          ? tr.right + gap
          : Math.max(pad, tr.left - gap - pr.width);
      const top = Math.min(
        Math.max(pad, tr.top),
        Math.max(pad, window.innerHeight - pr.height - pad),
      );
      popupEl.style.left = `${left}px`;
      popupEl.style.top = `${top}px`;
    };
    syncPosition();
    let raf = requestAnimationFrame(function loop() {
      syncPosition();
      raf = requestAnimationFrame(loop);
    });
    return () => cancelAnimationFrame(raf);
  }, [open]);

  const handleGridPointer = useCallback(
    (clientX: number, clientY: number) => {
      const gridEl = gridRef.current;
      if (!gridEl) return;
      const rect = gridEl.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return;
      const relX = Math.min(Math.max(clientX - rect.left, 0), rect.width - 0.001);
      const relY = Math.min(Math.max(clientY - rect.top, 0), rect.height - 0.001);
      const columns = clampGridCount(Math.floor((relX / rect.width) * MAX_QUICK_SPLIT) + 1);
      const rows = clampGridCount(Math.floor((relY / rect.height) * MAX_QUICK_SPLIT) + 1);
      updateSelection({ rows, columns });
    },
    [updateSelection],
  );

  const handleConfirmSplit = useCallback(() => {
    const { rows, columns } = selectionRef.current;
    setOpen(false);
    onRequestClose();
    void runCanvasQuickGridSplit({
      projectId,
      sourceNode: node,
      rows,
      columns,
    });
  }, [node, onRequestClose, projectId]);

  const unselectedCellClass = isDark
    ? 'border-white/[0.06] bg-[#3a3a3a]'
    : 'border-zinc-200 bg-zinc-100';
  const selectedCellClass = isDark
    ? 'border-white/45 bg-white/[0.18]'
    : 'border-zinc-500 bg-zinc-300/70';

  const popup =
    open && typeof document !== 'undefined'
      ? createPortal(
          <div
            ref={popupRef}
            data-quick-grid-split-picker="true"
            onMouseEnter={clearTimer}
            onMouseLeave={handleDelayedClose}
            onClick={(e) => e.stopPropagation()}
            onPointerDown={(e) => e.stopPropagation()}
            onMouseDown={(e) => e.stopPropagation()}
            className={`fixed z-[10220] w-[224px] rounded-2xl border p-3 shadow-2xl ${
              isDark
                ? 'border-zinc-700 bg-[#262626] text-zinc-100'
                : 'border-zinc-200 bg-white text-zinc-900'
            }`}
          >
            <div
              ref={gridRef}
              role="grid"
              aria-label={t('canvasNodes.grids.selectSize')}
              aria-rowcount={MAX_QUICK_SPLIT}
              aria-colcount={MAX_QUICK_SPLIT}
              onPointerEnter={(e) => handleGridPointer(e.clientX, e.clientY)}
              onPointerMove={(e) => handleGridPointer(e.clientX, e.clientY)}
              onClick={handleConfirmSplit}
              className="grid cursor-pointer gap-[3px]"
              style={{ gridTemplateColumns: `repeat(${MAX_QUICK_SPLIT}, minmax(0, 1fr))` }}
            >
              {Array.from({ length: MAX_QUICK_SPLIT * MAX_QUICK_SPLIT }, (_, index) => {
                const r = Math.floor(index / MAX_QUICK_SPLIT) + 1;
                const c = (index % MAX_QUICK_SPLIT) + 1;
                const active = r <= selection.rows && c <= selection.columns;
                return (
                  <div
                    key={`${r}-${c}`}
                    role="gridcell"
                    aria-selected={active}
                    aria-label={t('canvasNodes.grids.size', { rows: r, columns: c })}
                    className={`pointer-events-none aspect-square rounded-[4px] border ${
                      active ? selectedCellClass : unselectedCellClass
                    }`}
                  />
                );
              })}
            </div>
            <div className="mt-3 text-center text-sm font-medium tabular-nums">
              {selection.rows}×{selection.columns}
            </div>
          </div>,
          document.body,
        )
      : null;

  return (
    <div
      ref={triggerRef}
      onMouseEnter={handleOpen}
      onMouseLeave={handleDelayedClose}
      className={`flex w-full items-center px-3.5 py-2 text-xs transition-colors ${
        open
          ? 'bg-zinc-100 text-zinc-900 dark:bg-[#362923] dark:text-[#f5b895]'
          : 'text-zinc-800 hover:bg-zinc-100 dark:text-zinc-100 dark:hover:bg-[#362923] dark:hover:text-[#f5b895]'
      }`}
    >
      <button
        type="button"
        data-tool-id="quickSplit"
        onClick={() => setOpen((v) => !v)}
        className="flex min-w-0 flex-1 items-center gap-2.5 text-left cursor-pointer"
      >
        <QuickSplitDotsIcon className="shrink-0 opacity-85" />
        <span className="whitespace-nowrap">{t('canvasNodes.grids.quickSplit')}</span>
      </button>
      <ChevronRight size={13} className="ml-2 shrink-0 opacity-60" />
      {popup}
    </div>
  );
}
