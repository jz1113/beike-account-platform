import { useI18n } from '@client/shared/i18n';
import React, { useRef, type Dispatch, type SetStateAction } from 'react';
import type { CanvasNode } from '../../store/useCanvasStore';
import { LIGHT_DIRECTION_COORDS_BY_VIEW, type LightingParams } from "../../application/canvasNodeFactory";

export function CanvasLightingPreview({ node, params, setParams }: {
  node: CanvasNode;
  params: LightingParams;
  setParams: Dispatch<SetStateAction<LightingParams>>;
}) {
  const { t } = useI18n();
  const sphereRef = useRef<HTMLDivElement>(null);
  const isDraggingLightRef = useRef(false);
  const handleSpherePointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    isDraggingLightRef.current = true;
    (e.target as HTMLElement).setPointerCapture(e.pointerId);
    updateLightFromPointer(e);
  };

  const handleSpherePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!isDraggingLightRef.current) return;
    updateLightFromPointer(e);
  };

  const handleSpherePointerUp = (e: React.PointerEvent<HTMLDivElement>) => {
    isDraggingLightRef.current = false;
    try {
      (e.target as HTMLElement).releasePointerCapture(e.pointerId);
    } catch {
      // ignore
    }
  };

  const updateLightFromPointer = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!sphereRef.current) return;
    const rect = sphereRef.current.getBoundingClientRect();
    const cx = rect.width / 2;
    const cy = rect.height / 2;
    const px = e.clientX - rect.left - cx;
    const py = e.clientY - rect.top - cy;
    const radius = Math.min(cx, cy) * 0.88;
    const dist = Math.sqrt(px * px + py * py);
    let clampedX = px;
    let clampedY = py;
    if (dist > radius) {
      clampedX = (px / dist) * radius;
      clampedY = (py / dist) * radius;
    }
    const normX = Math.round(((clampedX + cx) / rect.width) * 100);
    const normY = Math.round(((clampedY + cy) / rect.height) * 100);
    setParams((prev) => ({
      ...prev,
      lightCoords: { x: normX, y: normY },
    }));
  };

  const handleSwitchViewMode = (mode: 'perspective' | 'front') => {
    setParams((prev) => ({
      ...prev,
      viewMode: mode,
      lightCoords: LIGHT_DIRECTION_COORDS_BY_VIEW[mode][prev.mainLight] || prev.lightCoords,
    }));
  };

  const sourceX = params.lightCoords.x;
  const sourceY = params.lightCoords.y;
  const targetX = 50;
  const targetY = 50;
  const angle = Math.atan2(targetY - sourceY, targetX - sourceX);
  const perpAngle = angle + Math.PI / 2;
  const coneWidth = 22;
  const p1X = targetX + Math.cos(perpAngle) * coneWidth;
  const p1Y = targetY + Math.sin(perpAngle) * coneWidth;
  const p2X = targetX - Math.cos(perpAngle) * coneWidth;
  const p2Y = targetY - Math.sin(perpAngle) * coneWidth;
  const currentLightColorHex = params.color === 'original' ? '#ffffff' : params.color;
  const isFrontDirectLight = params.viewMode === 'front' && params.mainLight === 'front';

  return (
    <div className="w-[214px] shrink-0 flex flex-col items-center rounded-xl border border-slate-200 bg-slate-100 dark:bg-[#18181b] dark:border-white/[0.06] p-3 relative overflow-hidden">
      <div className="flex items-center p-1 border border-slate-200 bg-slate-200 dark:bg-[#222226] dark:border-white/[0.07] rounded-lg text-xs font-medium w-full mb-2.5 z-10">
        <button
          type="button"
          onClick={() => handleSwitchViewMode('perspective')}
          className={`flex-1 py-1 rounded-md transition-all cursor-pointer ${
            params.viewMode === 'perspective'
              ? 'bg-white text-zinc-900 shadow-xs font-medium dark:bg-[#38383d] dark:text-white'
              : 'text-zinc-600 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-200'
          }`}
        >
          {t('canvasFields.lighting.perspective')}
        </button>
        <button
          type="button"
          onClick={() => handleSwitchViewMode('front')}
          className={`flex-1 py-1 rounded-md transition-all cursor-pointer ${
            params.viewMode === 'front'
              ? 'bg-white text-zinc-900 shadow-xs font-medium dark:bg-[#38383d] dark:text-white'
              : 'text-zinc-600 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-200'
          }`}
        >
          {t('canvasFields.lighting.frontView')}
        </button>
      </div>

      <div
        ref={sphereRef}
        onPointerDown={handleSpherePointerDown}
        onPointerMove={handleSpherePointerMove}
        onPointerUp={handleSpherePointerUp}
        className="relative w-[184px] h-[184px] my-auto flex items-center justify-center cursor-grab active:cursor-grabbing touch-none select-none"
        title={t('canvasFields.lighting.dragLight')}
      >
        <div
          className="absolute inset-0 rounded-full border border-white/15 pointer-events-none"
          style={{
            background:
              'radial-gradient(circle at 38% 35%, rgba(255,255,255,0.22) 0%, rgba(120,120,130,0.18) 45%, rgba(24,24,28,0.92) 100%)',
            boxShadow:
              'inset 0 -12px 24px rgba(0,0,0,0.65), inset 0 4px 12px rgba(255,255,255,0.12)',
          }}
        />
        <svg viewBox="0 0 100 100" className="absolute inset-0 w-full h-full pointer-events-none opacity-45">
          <circle cx="50" cy="50" r="46" fill="none" stroke="rgba(255,255,255,0.22)" strokeWidth="0.6" strokeDasharray="2 2" />
          <ellipse cx="50" cy="50" rx="46" ry="24" fill="none" stroke="rgba(255,255,255,0.18)" strokeWidth="0.5" strokeDasharray="1.5 2" />
          <ellipse cx="50" cy="50" rx="24" ry="46" fill="none" stroke="rgba(255,255,255,0.18)" strokeWidth="0.5" strokeDasharray="1.5 2" />
          <line x1="50" y1="4" x2="50" y2="96" stroke="rgba(255,255,255,0.14)" strokeWidth="0.5" strokeDasharray="2 2" />
          <line x1="4" y1="50" x2="96" y2="50" stroke="rgba(255,255,255,0.14)" strokeWidth="0.5" strokeDasharray="2 2" />
          {!isFrontDirectLight && (
            <polygon
              points={`${sourceX},${sourceY} ${p1X},${p1Y} ${p2X},${p2Y}`}
              fill={currentLightColorHex}
              fillOpacity={0.26 + (params.brightness / 100) * 0.36}
              className="transition-all duration-150"
            />
          )}
        </svg>

        {isFrontDirectLight && (
          <div
            className="absolute rounded-full pointer-events-none transition-all duration-200 -translate-x-1/2 -translate-y-1/2 z-15"
            style={{
              left: `${params.lightCoords.x}%`,
              top: `${params.lightCoords.y}%`,
              width: '124px',
              height: '124px',
              background: `radial-gradient(circle, ${currentLightColorHex}66 0%, ${currentLightColorHex}25 40%, transparent 70%)`,
              mixBlendMode: 'screen',
            }}
          />
        )}

        <div
          className="relative z-10 w-[64px] h-[80px] rounded-xs overflow-hidden shadow-xl border border-white/25 bg-[#18191c] transition-transform duration-300 pointer-events-none"
          style={{
            transform:
              params.viewMode === 'perspective'
                ? 'perspective(400px) rotateY(-22deg) rotateX(8deg)'
                : 'perspective(400px) rotateY(0deg) rotateX(0deg)',
            boxShadow: params.rimLight
              ? `0 0 14px 2px ${currentLightColorHex}80, 0 8px 16px rgba(0,0,0,0.45)`
              : '0 8px 16px rgba(0,0,0,0.4)',
          }}
        >
          {node.imageUrl ? (
            <img src={node.imageUrl} alt={node.title || t('canvasFields.lighting.source')} className="w-full h-full object-cover" />
          ) : (
            <div className="w-full h-full flex items-center justify-center bg-zinc-800 text-[10px] text-zinc-400">{t('canvasFields.lighting.media')}</div>
          )}

          <div
            className="absolute inset-0 pointer-events-none mix-blend-overlay transition-opacity duration-150"
            style={{
              backgroundColor: currentLightColorHex,
              opacity: 0.15 + (params.brightness / 100) * 0.5,
            }}
          />

          <div
            className="absolute inset-0 pointer-events-none transition-all duration-150"
            style={{
              background: isFrontDirectLight
                ? `radial-gradient(circle at 50% 70%, rgba(255,255,255,${(params.brightness / 100) * 0.45}) 0%, rgba(0,0,0,${0.4 - (params.brightness / 100) * 0.25}) 100%)`
                : `linear-gradient(${
                    Math.round(angle * (180 / Math.PI)) + 90
                  }deg, rgba(255,255,255,${(params.brightness / 100) * 0.45}) 0%, rgba(0,0,0,${
                    0.55 - (params.brightness / 100) * 0.3
                  }) 100%)`,
              mixBlendMode: 'soft-light',
            }}
          />
        </div>

        <div
          className="absolute z-20 -translate-x-1/2 -translate-y-1/2 transition-all duration-150 pointer-events-none"
          style={{
            left: `${params.lightCoords.x}%`,
            top: `${params.lightCoords.y}%`,
          }}
        >
          <div
            className="w-4 h-4 rounded-full bg-[#111113] border-[1.5px] border-white/85 flex items-center justify-center"
            style={{
              boxShadow: `0 0 12px 2px ${currentLightColorHex}99, 0 2px 6px rgba(0,0,0,0.6)`,
            }}
          />
        </div>
      </div>
    </div>
  );
}

export interface CanvasLightingModalProps {
  isOpen: boolean;
  inline?: boolean;
  onClose: () => void;
  node: CanvasNode | null;
  onSubmit: (
    params: LightingParams,
    options?: { model?: string; quality?: string; aspectRatio?: string }
  ) => void | Promise<void>;
}
