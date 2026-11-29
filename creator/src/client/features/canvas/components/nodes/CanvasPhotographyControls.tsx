import { useI18n } from '@client/shared/i18n';
import { Aperture } from 'lucide-react';
import { useState } from 'react';
import { hasActiveCinemaConfig, resolveCinemaSelection } from '../../model/canvasCinema';
import { resolvePhotographyPalette } from '../../model/canvasPhotography';
import { PHOTOGRAPHY_COMPOSITIONS, PHOTOGRAPHY_STYLES } from '../../model/canvasPhotographyCatalog';
import type { CanvasNode, CanvasPhotographyConfig } from '../../model/types';
import { CanvasCameraControl } from './CanvasCameraControl';
import { CanvasPhotographyCompositionPicker } from './CanvasPhotographyPicker';
import { CanvasPhotographyPalettePicker } from './CanvasPhotographyPalettePicker';
import { CanvasPhotographyStylePicker } from './CanvasPhotographyStylePicker';
import { PhotographyPreview, PhotographySwatches } from './CanvasPhotographyPreview';
import './canvasPhotography.css';

type Drawing = NonNullable<CanvasNode['drawing']>;

const controls = ['style', 'palette', 'composition', 'camera'] as const;
const sampleColors = ['#27394E', '#507A78', '#CAB075', '#CB866F'];

export function CanvasPhotographyControls({ id, config, disabled, onChange }: {
  id: string;
  config: Drawing;
  disabled: boolean;
  onChange: (patch: Partial<Drawing>) => void;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState<(typeof controls)[number]>();
  const close = () => setOpen(undefined);
  const guide = config.photography;
  const style = PHOTOGRAPHY_STYLES.find(item => item.id === guide?.styleId);
  const composition = PHOTOGRAPHY_COMPOSITIONS.find(item => item.id === guide?.compositionId);
  const palette = resolvePhotographyPalette(guide?.palette);
  const cinema = config.cinemaConfig;
  const { body, lens, focal, aperture } = resolveCinemaSelection(cinema);
  const equipment = body ?? lens;
  const optics = [focal?.name, aperture?.name].filter(Boolean).join(' / ');
  const values = {
    style: style && t(`canvasFields.photography.presets.${style.id}`),
    palette: palette && ('name' in palette ? palette.name : t(`canvasFields.photography.presets.${palette.id}`)),
    composition: composition && t(`canvasFields.photography.presets.${composition.id}`),
    camera: hasActiveCinemaConfig(cinema) ? ([equipment?.name, optics].filter(Boolean).join(' · ') || t('canvasFields.photography.configured')) : undefined,
  };

  const stylePreview = style ?? PHOTOGRAPHY_STYLES[8];
  const compositionPreview = composition ?? PHOTOGRAPHY_COMPOSITIONS[0];
  const previews = {
    style: <PhotographyPreview image={stylePreview.image} />,
    palette: <PhotographySwatches colors={palette?.colors.slice(0, 6) ?? sampleColors} />,
    composition: <PhotographyPreview tile={compositionPreview.tile} guide={compositionPreview.guide} />,
    camera: equipment ? <img src={equipment.image} alt="" /> : <Aperture size={19} strokeWidth={1.35} />,
  };

  const applyGuide = (patch: Partial<CanvasPhotographyConfig>) => {
    const next = { ...guide, ...patch };
    onChange({ photography: next.styleId || next.palette || next.compositionId ? next : undefined });
    close();
  };

  return (
    <div id={id} className="canvas-photography-controls" role="group" aria-label={t('canvasFields.photography.title')}>
      {controls.map(id => {
        const label = t(`canvasFields.photography.${id}`);
        const value = values[id];
        return (
          <button key={id} type="button" className="canvas-photography-trigger" data-photography-control={id}
            data-photography-applied={Boolean(value) || undefined} disabled={disabled}
            aria-label={value ? `${label} · ${value}` : label} title={value ? `${label} · ${value}` : label}
            aria-haspopup="dialog" aria-expanded={open === id} onClick={() => setOpen(id)}>
            <span className="canvas-photography-trigger-preview" aria-hidden="true">{previews[id]}</span>
            <span className="canvas-photography-trigger-text">
              <span>{label}</span>
              {value && <small>{value}</small>}
            </span>
          </button>
        );
      })}
      {open === 'style' && <CanvasPhotographyStylePicker value={style?.id} onClose={close}
        onApply={styleId => applyGuide({ styleId })} />}
      {open === 'palette' && <CanvasPhotographyPalettePicker value={palette ? guide?.palette : undefined} onClose={close}
        onApply={palette => applyGuide({ palette })} />}
      {open === 'composition' && <CanvasPhotographyCompositionPicker value={composition?.id} onClose={close}
        onApply={compositionId => applyGuide({ compositionId })} />}
      {open === 'camera' && <CanvasCameraControl value={config.cinemaConfig} aspect={config.aspect} onClose={close}
        onApply={cinemaConfig => { onChange({ cinemaConfig }); close(); }} />}
    </div>
  );
}
