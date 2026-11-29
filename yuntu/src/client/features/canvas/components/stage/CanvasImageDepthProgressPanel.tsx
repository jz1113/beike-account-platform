import { useI18n } from '@client/shared/i18n';
import { useEffect, useState } from 'react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useCanvasStore } from '../../store/useCanvasStore';
import type { CanvasNode } from '../../model/types';

export function CanvasImageDepthProgressPanel({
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
  const [percent, setPercent] = useState(12);
  const [step, setStep] = useState<'depthPrepare' | 'depthRead' | 'depthInfer' | 'depthExport'>('depthPrepare');

  useEffect(() => {
    let cancelled = false;
    const run = async () => {
      try {
        setPercent(28);
        setStep('depthRead');
        const rawUrl = proxyMediaUrl(node.imageUrl) || node.imageUrl || '';
        const img = await new Promise<HTMLImageElement>((resolve, reject) => {
          const el = new Image();
          el.crossOrigin = 'anonymous';
          el.onload = () => resolve(el);
          el.onerror = () => {
            if (node.imageUrl && el.src !== node.imageUrl) {
              el.src = node.imageUrl;
              return;
            }
            reject(new Error('无法读取源图片'));
          };
          el.src = rawUrl;
        });
        if (cancelled) return;
        setPercent(64);
        setStep('depthInfer');
        await new Promise((r) => window.setTimeout(r, 120));
        if (cancelled) return;

        const natW = img.naturalWidth || node.resultWidth || node.width || 512;
        const natH = img.naturalHeight || node.resultHeight || node.height || 512;
        const canvas = document.createElement('canvas');
        canvas.width = natW;
        canvas.height = natH;
        const ctx = canvas.getContext('2d');
        if (!ctx) throw new Error('无法创建深度画布');
        ctx.drawImage(img, 0, 0, natW, natH);
        const imgData = ctx.getImageData(0, 0, natW, natH);
        const data = imgData.data;
        const lum = new Float32Array(natW * natH);
        for (let i = 0; i < natW * natH; i++) {
          const idx = i * 4;
          lum[i] = 0.299 * data[idx] + 0.587 * data[idx + 1] + 0.114 * data[idx + 2];
        }
        for (let y = 0; y < natH; y++) {
          const ny = y / Math.max(1, natH - 1);
          for (let x = 0; x < natW; x++) {
            const nx = (x / Math.max(1, natW - 1)) - 0.5;
            const i = y * natW + x;
            const idx = i * 4;
            const l = lum[i];
            const gx = x > 0 && x < natW - 1 ? Math.abs(lum[i + 1] - lum[i - 1]) : 0;
            const gy = y > 0 && y < natH - 1 ? Math.abs(lum[i + natW] - lum[i - natW]) : 0;
            const grad = Math.min(255, Math.hypot(gx, gy) * 0.65);
            const radial = Math.max(0, 1 - Math.hypot(nx * 1.15, (ny - 0.52) * 1.15));
            const depthVal = Math.max(
              0,
              Math.min(255, Math.round((255 - l * 0.45) * 0.42 + ny * 95 + radial * 72 + grad * 0.25)),
            );
            data[idx] = depthVal;
            data[idx + 1] = depthVal;
            data[idx + 2] = depthVal;
            data[idx + 3] = 255;
          }
        }
        ctx.putImageData(imgData, 0, 0);
        setPercent(90);
        setStep('depthExport');
        const depthUrl = canvas.toDataURL('image/png');
        if (cancelled) return;

        const nextId = crypto.randomUUID();
        updateNode(projectId, node.id, { activeUploadTool: null });
        useCanvasStore.getState().addNode(projectId, {
          id: nextId,
          type: 'image',
          title: '深度图',
          defaultTitleKind: 'image-depth-result',
          imageUrl: depthUrl,
          x: node.x + node.width + 88,
          y: node.y,
          width: node.width || 300,
          height: node.height || 220,
          resultWidth: natW,
          resultHeight: natH,
          referenceNodeIds: [node.id],
        });
        setSelectedNodeId(nextId);
      } catch {
        if (!cancelled) updateNode(projectId, node.id, { activeUploadTool: null });
      }
    };
    void run();
    return () => {
      cancelled = true;
    };
  }, [node.id, node.imageUrl, node.width, node.height, node.x, node.y, node.resultWidth, node.resultHeight, projectId, setSelectedNodeId, updateNode]);

  return (
    <div
      data-image-depth-panel="true"
      onMouseDown={(e) => e.stopPropagation()}
      onPointerDown={(e) => e.stopPropagation()}
      onClick={(e) => e.stopPropagation()}
      className="absolute left-1/2 top-full z-[140] mt-3 w-[340px] -translate-x-1/2 rounded-2xl border border-white/10 bg-[#1c1c1f] p-3.5 text-xs text-white shadow-[0_16px_40px_rgba(0,0,0,0.65)] pointer-events-auto"
    >
      <div className="mb-1.5 flex items-center justify-between">
        <span className="font-semibold text-white">{t('canvasMedia.toolbar.depth')}</span>
        <button
          type="button"
          onClick={() => updateNode(projectId, node.id, { activeUploadTool: null })}
          className="rounded-lg px-2 py-0.5 text-[11px] text-white/60 hover:bg-white/10 hover:text-white cursor-pointer"
        >
          {t('canvasNodes.imageTools.depthStop')}
        </button>
      </div>
      <div className="mb-2 text-[11px] text-white/45">{t('canvasNodes.imageTools.depthProgress')}</div>
      <div className="flex items-center gap-2">
        <div className="min-w-0 flex-1">
          <div className="truncate text-[11px] text-white/55">{t(`canvasNodes.imageTools.${step}`)}</div>
          <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-white/10">
            <div
              className="h-full rounded-full bg-white/85 transition-[width] duration-200"
              style={{ width: `${percent}%` }}
            />
          </div>
        </div>
        <span className="tabular-nums text-[11px] text-white/65">{percent}%</span>
      </div>
    </div>
  );
}
