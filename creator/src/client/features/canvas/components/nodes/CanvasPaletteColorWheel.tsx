import { useI18n } from '@client/shared/i18n';
import { useState, type CSSProperties, type PointerEvent } from 'react';
import { hexToPaletteHsv, paletteHsvFromWheel, paletteHsvToHex, type PaletteHsv } from '../../model/canvasPaletteColor';

function markerPosition(color: PaletteHsv): CSSProperties {
  const rad = color.hue * Math.PI / 180;
  return {
    left: (50 + 50 * color.saturation * Math.cos(rad)) + '%',
    top: (50 + 50 * color.saturation * Math.sin(rad)) + '%',
    backgroundColor: paletteHsvToHex(color),
  };
}

export function CanvasPaletteColorWheel({ colors, activeIndex, onChange }: {
  colors: (string | undefined)[];
  activeIndex: number;
  onChange: (hex: string) => void;
}) {
  const { t } = useI18n();
  const color = colors[activeIndex] ?? '#808080';
  const [last, setLast] = useState<{ hex: string; hsv: PaletteHsv }>();
  const hsv = last?.hex === color ? last.hsv : hexToPaletteHsv(color);
  const select = (next: PaletteHsv) => {
    const hex = paletteHsvToHex(next);
    setLast({ hex, hsv: next });
    onChange(hex);
  };
  const pick = (event: PointerEvent<HTMLDivElement>) => {
    const { left, top, width, height } = event.currentTarget.getBoundingClientRect();
    select(paletteHsvFromWheel(hsv.value,
      2 * (event.clientX - left) / width - 1,
      2 * (event.clientY - top) / height - 1,
    ));
  };

  return (
    <div className="canvas-palette-wheel-panel">
      <div className="canvas-palette-wheel" role="slider" tabIndex={0}
        aria-label={t('canvasFields.photography.paletteUi.wheel')}
        aria-valuemin={0} aria-valuemax={359} aria-valuenow={Math.floor(hsv.hue)}
        aria-valuetext={t('canvasFields.photography.paletteUi.hueSaturation', {
          hue: Math.floor(hsv.hue), saturation: Math.round(hsv.saturation * 100),
        })}
        onPointerDown={event => {
          if (event.button !== 0) return;
          event.currentTarget.setPointerCapture(event.pointerId);
          pick(event);
        }}
        onPointerMove={event => {
          if (event.currentTarget.hasPointerCapture(event.pointerId)) pick(event);
        }}
        onKeyDown={event => {
          const hueChange = event.key === 'ArrowRight' ? 4 : event.key === 'ArrowLeft' ? -4 : 0;
          const saturationChange = event.key === 'ArrowUp' ? .04 : event.key === 'ArrowDown' ? -.04 : 0;
          if (!hueChange && !saturationChange) return;
          event.preventDefault();
          select({
            ...hsv,
            hue: (hsv.hue + hueChange + 360) % 360,
            saturation: Math.max(0, Math.min(1, hsv.saturation + saturationChange)),
          });
        }}>
        {colors.map((hex, index) => index !== activeIndex && hex && (
          <span key={index} className="canvas-palette-wheel-marker" style={markerPosition(hexToPaletteHsv(hex))} aria-hidden="true" />
        ))}
        <span className="canvas-palette-wheel-marker is-active" style={markerPosition(hsv)} aria-hidden="true" />
      </div>
      <label className="canvas-palette-brightness">
        <span>{t('canvasFields.photography.paletteUi.brightness')}</span>
        <input type="range" min={0} max={100} value={Math.round(hsv.value * 100)}
          style={{ '--palette-bright-color': paletteHsvToHex({ ...hsv, value: 1 }) } as CSSProperties}
          onChange={event => select({ ...hsv, value: Number(event.target.value) / 100 })} />
      </label>
    </div>
  );
}
