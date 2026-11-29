import { useI18n, type TranslationKey } from '@client/shared/i18n';
import { useEffect, useRef, useState } from 'react';
import { Camera } from 'lucide-react';
import type { CanvasNode } from '../../model/types';

export interface ThreeDViewerLights {
  ambient: number;
  key: number;
  fill: number;
  exposure: number;
  background: string;
}

const LIGHT_PRESETS: ReadonlyArray<{
  id: string;
  label: TranslationKey;
  lights: Omit<ThreeDViewerLights, 'background'>;
}> = [
  { id: 'soft', label: 'canvasNodes.threeD.soft', lights: { ambient: 1.8, key: 1.2, fill: 1.1, exposure: 1.15 } },
  { id: 'standard', label: 'canvasNodes.threeD.standard', lights: { ambient: 1.4, key: 2.2, fill: 0.9, exposure: 1.3 } },
  { id: 'bright', label: 'canvasNodes.threeD.bright', lights: { ambient: 1.7, key: 3.1, fill: 1.4, exposure: 1.55 } },
  { id: 'studio', label: 'canvasNodes.threeD.studio', lights: { ambient: 0.55, key: 3.4, fill: 0.35, exposure: 1.2 } },
];

const BACKGROUND_SWATCHES: ReadonlyArray<{ id: string; label: TranslationKey; value: string }> = [
  { id: 'black', label: 'canvasNodes.threeD.black', value: '#000000' },
  { id: 'dark', label: 'canvasNodes.threeD.darkGray', value: '#1a1a1a' },
  { id: 'studio', label: 'canvasNodes.threeD.studio', value: '#2b2b30' },
  { id: 'silver', label: 'canvasNodes.threeD.lightGray', value: '#d6d6d6' },
  { id: 'white', label: 'canvasNodes.threeD.white', value: '#ffffff' },
  { id: 'warm', label: 'canvasNodes.threeD.warmGray', value: '#e8e2d6' },
];

export type ViewfinderRatio = '16:9' | '3:2' | '1:1' | '9:16';
const VIEWFINDER_RATIOS: readonly ViewfinderRatio[] = ['16:9', '3:2', '1:1', '9:16'];

function ratioToAspect(ratio: ViewfinderRatio): number {
  switch (ratio) {
    case '16:9':
      return 16 / 9;
    case '3:2':
      return 1.5;
    case '9:16':
      return 9 / 16;
    case '1:1':
    default:
      return 1;
  }
}

function LightSliderRow({
  label,
  value,
  min,
  max,
  step,
  onChange,
}: {
  label: string;
  value: number;
  min: number;
  max: number;
  step: number;
  onChange: (next: number) => void;
}) {
  return (
    <label className="grid grid-cols-[36px_1fr_38px] items-center gap-2 text-[11px] text-white/75">
      <span>{label}</span>
      <input
        type="range"
        min={min}
        max={max}
        step={step}
        value={value}
        onChange={(e) => onChange(Number(e.target.value))}
        className="h-1.5 cursor-pointer accent-white"
      />
      <span className="text-right font-mono text-[10px] text-white/55">{value.toFixed(1)}</span>
    </label>
  );
}

export function LightControlPopover({
  lights,
  onChange,
  onReset,
  onClose,
}: {
  lights: ThreeDViewerLights;
  onChange: (next: ThreeDViewerLights) => void;
  onReset: () => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as HTMLElement | null;
      if (!target) return;
      if (ref.current?.contains(target)) return;
      if (target.closest('[data-three-d-light-toggle]')) return;
      onClose();
    };
    window.addEventListener('pointerdown', onPointerDown, true);
    return () => window.removeEventListener('pointerdown', onPointerDown, true);
  }, [onClose]);

  return (
    <div
      ref={ref}
      data-testid="three-d-light-popover"
      onMouseDown={(e) => e.stopPropagation()}
      onClick={(e) => e.stopPropagation()}
      className="pointer-events-auto absolute bottom-16 left-1/2 z-30 w-72 -translate-x-1/2 rounded-2xl border border-white/15 bg-[#121318]/92 p-3.5 text-xs text-white shadow-2xl backdrop-blur-xl"
    >
      <div className="mb-2.5 flex items-center justify-between">
        <span className="font-semibold text-white/90">{t('canvasNodes.threeD.lightControl')}</span>
        <button
          type="button"
          onClick={onClose}
          className="rounded-md px-2 py-0.5 text-[11px] text-white/55 transition hover:bg-white/10 hover:text-white cursor-pointer"
        >
          {t('canvasNodes.threeD.collapse')}
        </button>
      </div>

      <div className="mb-3 grid grid-cols-5 gap-1">
        {LIGHT_PRESETS.map((preset) => (
          <button
            key={preset.id}
            type="button"
            onClick={() => onChange({ ...lights, ...preset.lights })}
            className="rounded-lg border border-white/10 bg-white/[0.06] py-1 text-[11px] font-medium text-white/80 transition hover:border-white/25 hover:bg-white/14 hover:text-white cursor-pointer"
          >
            {t(preset.label)}
          </button>
        ))}
        <button
          type="button"
          onClick={onReset}
          className="rounded-lg border border-white/10 bg-white/[0.04] py-1 text-[11px] font-medium text-white/60 transition hover:bg-white/10 hover:text-white cursor-pointer"
        >
          {t('canvasNodes.threeD.reset')}
        </button>
      </div>

      <div className="space-y-2.5">
        <LightSliderRow
          label={t('canvasNodes.threeD.ambient')}
          value={lights.ambient}
          min={0}
          max={4}
          step={0.05}
          onChange={(ambient) => onChange({ ...lights, ambient })}
        />
        <LightSliderRow
          label={t('canvasNodes.threeD.keyLight')}
          value={lights.key}
          min={0}
          max={5}
          step={0.05}
          onChange={(key) => onChange({ ...lights, key })}
        />
        <LightSliderRow
          label={t('canvasNodes.threeD.fillLight')}
          value={lights.fill}
          min={0}
          max={3}
          step={0.05}
          onChange={(fill) => onChange({ ...lights, fill })}
        />
        <LightSliderRow
          label={t('canvasNodes.threeD.exposure')}
          value={lights.exposure}
          min={0.4}
          max={2.4}
          step={0.05}
          onChange={(exposure) => onChange({ ...lights, exposure })}
        />

        <div className="grid grid-cols-[36px_1fr] items-center gap-2 pt-0.5 text-[11px] text-white/75">
          <span>{t('canvasNodes.threeD.background')}</span>
          <div className="flex items-center justify-between gap-1.5">
            <div className="flex items-center gap-1.5">
              {BACKGROUND_SWATCHES.map((swatch) => {
                const active = lights.background.toLowerCase() === swatch.value.toLowerCase();
                return (
                  <button
                    key={swatch.id}
                    type="button"
                    title={t(swatch.label)}
                    aria-label={t('canvasNodes.threeD.backgroundSwatch', { color: t(swatch.label) })}
                    onClick={() => onChange({ ...lights, background: swatch.value })}
                    style={{ backgroundColor: swatch.value }}
                    className={`h-5 w-5 rounded-full border transition cursor-pointer ${
                      active
                        ? 'scale-110 border-white ring-2 ring-white/35'
                        : 'border-white/25 hover:border-white/60'
                    }`}
                  />
                );
              })}
            </div>
            <label
              title={t('canvasNodes.threeD.customBackground')}
              className="relative flex h-5 w-5 cursor-pointer items-center justify-center overflow-hidden rounded-full border border-white/30 bg-white/10"
            >
              <input
                type="color"
                aria-label={t('canvasNodes.threeD.customBackgroundColor')}
                value={lights.background}
                onChange={(e) => onChange({ ...lights, background: e.target.value })}
                className="absolute inset-0 h-8 w-8 -translate-x-1 -translate-y-1 cursor-pointer border-0 bg-transparent p-0 opacity-0"
              />
              <span
                className="h-3.5 w-3.5 rounded-full border border-white/25"
                style={{ backgroundColor: lights.background }}
              />
            </label>
          </div>
        </div>
      </div>
    </div>
  );
}

export function ViewfinderOverlay({
  ratio,
  capturing,
  onRatioChange,
  onCapture,
}: {
  ratio: ViewfinderRatio;
  capturing: boolean;
  onRatioChange: (next: ViewfinderRatio) => void;
  onCapture: (rect: DOMRect) => void;
}) {
  const { t } = useI18n();
  const containerRef = useRef<HTMLDivElement>(null);
  const frameRef = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ width: 520, height: 292 });

  useEffect(() => {
    const container = containerRef.current;
    if (!container) return;
    const updateSize = () => {
      const bounds = container.getBoundingClientRect();
      const maxW = Math.max(220, bounds.width - 140);
      const maxH = Math.max(180, bounds.height - 210);
      const aspect = ratioToAspect(ratio);
      let width = maxW;
      let height = width / aspect;
      if (height > maxH) {
        height = maxH;
        width = height * aspect;
      }
      setSize({ width: Math.round(width), height: Math.round(height) });
    };
    updateSize();
    const observer = new ResizeObserver(updateSize);
    observer.observe(container);
    return () => observer.disconnect();
  }, [ratio]);

  return (
    <div ref={containerRef} className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center">
      <div
        ref={frameRef}
        data-testid="three-d-viewfinder-frame"
        style={{
          width: size.width,
          height: size.height,
          boxShadow: '0 0 0 9999px rgba(0, 0, 0, 0.58)',
        }}
        className="relative rounded-sm border border-white/85"
      >
        <span className="absolute -left-0.5 -top-0.5 h-6 w-6 border-l-[3px] border-t-[3px] border-white" />
        <span className="absolute -right-0.5 -top-0.5 h-6 w-6 border-r-[3px] border-t-[3px] border-white" />
        <span className="absolute -bottom-0.5 -left-0.5 h-6 w-6 border-b-[3px] border-l-[3px] border-white" />
        <span className="absolute -bottom-0.5 -right-0.5 h-6 w-6 border-b-[3px] border-r-[3px] border-white" />
      </div>

      <div className="pointer-events-auto absolute bottom-16 left-1/2 flex -translate-x-1/2 items-center gap-1 rounded-full border border-white/15 bg-black/75 p-1 text-xs text-white shadow-2xl backdrop-blur-md">
        {VIEWFINDER_RATIOS.map((item) => (
          <button
            key={item}
            type="button"
            onClick={() => onRatioChange(item)}
            className={`rounded-full px-3 py-1.5 font-medium transition cursor-pointer ${
              ratio === item
                ? 'bg-white/18 text-white'
                : 'text-white/65 hover:bg-white/10 hover:text-white'
            }`}
          >
            {item}
          </button>
        ))}
        <div className="mx-1 h-4 w-px bg-white/15" />
        <button
          type="button"
          disabled={capturing}
          aria-label={t('canvasNodes.threeD.capture')}
          title={t('canvasNodes.threeD.capture')}
          onClick={() => {
            const rect = frameRef.current?.getBoundingClientRect();
            if (rect) onCapture(rect);
          }}
          className="inline-flex h-8 w-8 items-center justify-center rounded-full text-white/85 transition hover:bg-white/14 hover:text-white disabled:opacity-45 cursor-pointer"
        >
          <Camera size={15} />
        </button>
      </div>
    </div>
  );
}

export interface CanvasThreeDViewerModalProps {
  node: CanvasNode;
  onClose: () => void;
  onCaptureToCanvas: (dataUrl: string, width: number, height: number, ratio: ViewfinderRatio) => void;
  onImportToDirector: () => void;
}
