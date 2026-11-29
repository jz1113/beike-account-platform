import { translate, useI18n } from '@client/shared/i18n';
import { Aperture, Camera, ChevronDown, ChevronUp, RotateCcw, Scan, Video, type LucideIcon } from 'lucide-react';
import { useId, useState, type CSSProperties } from 'react';
import sampleScene from '@client/assets/photography/camera-viewfinder.webp';
import type { CanvasCinemaConfig } from '../../model/types';
import { CAMERA_APERTURES, CAMERA_BODIES, CAMERA_FOCAL_LENGTHS, CAMERA_LENSES, resolveCinemaSelection, type CinemaDeviceOption } from '../../model/canvasCinema';
import { CanvasPhotographyDialog } from './CanvasPhotographyDialog';
import './canvasCameraControl.css';

const cameraParameters = [
  { key: 'cameraId', label: 'camera', options: CAMERA_BODIES, Icon: Camera },
  { key: 'lensId', label: 'lens', options: CAMERA_LENSES, Icon: Video },
  { key: 'focalLengthId', label: 'focalLength', options: CAMERA_FOCAL_LENGTHS, Icon: Scan },
  { key: 'apertureId', label: 'aperture', options: CAMERA_APERTURES, Icon: Aperture },
] as const;

function CameraDial({ label, hint, options, value, Icon, onChange }: {
  label: string;
  hint: string;
  options: CinemaDeviceOption[];
  value?: string | null;
  Icon: LucideIcon;
  onChange: (id: string | null) => void;
}) {
  const { locale, t } = useI18n();
  const hintId = useId();
  const current = options.find(item => item.id === value);
  const optionHintKey = current && `canvasFields.photography.cameraOptionHints.${current.id.replaceAll('.', '_')}`;
  const optionHint = optionHintKey && translate(locale, optionHintKey);
  const description = optionHint && optionHint !== optionHintKey ? optionHint : hint;
  const choices = [null, ...options.map(item => item.id)];
  const step = (offset: number) => {
    const index = choices.indexOf(current?.id ?? null);
    onChange(choices[(index + offset + choices.length) % choices.length]);
  };
  const previous = t('canvasFields.lighting.previous', { label });
  const next = t('canvasFields.lighting.next', { label });

  return (
    <div className="canvas-camera-dial">
      <button type="button" className="canvas-camera-step" aria-label={previous} title={previous} onClick={() => step(-1)}>
        <ChevronUp size={16} aria-hidden="true" />
      </button>
      <label className="canvas-camera-select" data-configured={current ? true : undefined} title={current?.name}>
        <span className="canvas-camera-device" aria-hidden="true">
          {current?.image ? <img src={current.image} alt="" /> : <Icon size={26} strokeWidth={1.5} />}
        </span>
        <span className="canvas-camera-value" aria-hidden="true">{current?.name ?? t('canvasFields.photography.auto')}</span>
        <select aria-label={label} aria-describedby={hintId} value={current?.id ?? ''} onChange={event => onChange(event.target.value || null)}>
          <option value="">{t('canvasFields.photography.auto')}</option>
          {options.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
        </select>
      </label>
      <button type="button" className="canvas-camera-step" aria-label={next} title={next} onClick={() => step(1)}>
        <ChevronDown size={16} aria-hidden="true" />
      </button>
      <div className="canvas-camera-dial-caption">
        <span className="canvas-camera-dial-label">{label}</span>
        <span id={hintId} className="canvas-camera-dial-hint" aria-live="polite">{description}</span>
      </div>
    </div>
  );
}

function CameraViewfinder({ selection, aspect }: { selection: ReturnType<typeof resolveCinemaSelection>; aspect: string }) {
  const { t } = useI18n();
  const { body, lens, focal, aperture } = selection;
  const auto = t('canvasFields.photography.auto');
  const [width, height] = /^\d+:\d+$/.test(aspect) ? aspect.split(':').map(Number) : [];
  const showRatio = Boolean(width && height);
  const ratio = showRatio ? Math.max(.4, Math.min(3, width / height)) : 16 / 9;
  const grade = body?.look;
  const optics = lens?.look;
  const blur = (aperture?.previewBlur ?? 1.7) + (optics?.edgeBlur ?? 0);
  const previewStyle = {
    '--camera-preview-ratio': ratio,
    '--camera-preview-scale': focal?.previewScale ?? 1.08,
    '--camera-preview-grade': [
      `brightness(${grade?.brightness ?? 1})`,
      `contrast(${(grade?.contrast ?? 1) * (optics?.contrast ?? 1)})`,
      `sepia(${Math.min(1, (grade?.warmth ?? 0) + (optics?.warmth ?? 0))})`,
      `saturate(${grade?.saturation ?? 1})`,
      `hue-rotate(${grade?.hue ?? 0}deg)`,
    ].join(' '),
    '--camera-preview-blur': blur + 'px',
    '--camera-preview-vignette': optics?.vignette ?? 0,
    '--camera-preview-flare': optics?.flare ?? 'transparent',
    '--camera-preview-grain': grade?.grain ?? 0,
  } as CSSProperties;

  return (
    <figure className="canvas-camera-viewfinder" aria-label={t('canvasFields.photography.cameraSample')} style={previewStyle}>
      <div className="canvas-camera-screen" aria-hidden="true">
        <img className="canvas-camera-scene" src={sampleScene} alt="" />
        {blur > 0 && <img className="canvas-camera-scene canvas-camera-scene-soft" src={sampleScene} alt="" />}
        <span className="canvas-camera-image-effects" />
      </div>
      <span className="canvas-camera-sample-label" aria-hidden="true">{t('canvasFields.photography.cameraSample')}</span>
      <figcaption className="canvas-camera-readout">
        <span>{showRatio ? aspect : auto}</span>
        <span title={t('canvasFields.lighting.focalLength')}>
          <span className="sr-only">{t('canvasFields.lighting.focalLength')} </span>{focal?.name ?? auto}
        </span>
        <span title={t('canvasFields.lighting.aperture')}>
          <span className="sr-only">{t('canvasFields.lighting.aperture')} </span>{aperture?.name ?? auto}
        </span>
      </figcaption>
    </figure>
  );
}

export function CanvasCameraControl({ value, aspect, onApply, onClose }: {
  value?: CanvasCinemaConfig | null;
  aspect: string;
  onApply: (next?: CanvasCinemaConfig) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const [draft, setDraft] = useState<CanvasCinemaConfig>(value ?? {});
  const selection = resolveCinemaSelection(draft);
  const hasSelection = Object.values(selection).some(Boolean);

  return (
    <CanvasPhotographyDialog
      title={t('canvasFields.photography.cameraSettings')}
      onClose={onClose}
      className="canvas-camera-dialog"
      headerActions={
        <button type="button" className="canvas-camera-reset" disabled={!hasSelection} onClick={() => setDraft({})}>
          <RotateCcw size={14} aria-hidden="true" />
          {t('canvasFields.photography.cameraReset')}
        </button>
      }
      footer={
        <button type="button" className="canvas-photography-button is-primary canvas-camera-confirm"
          onClick={() => onApply(hasSelection ? draft : undefined)}>
          {t('common.confirm')}
        </button>
      }
    >
      <div className="canvas-camera-workspace">
        <CameraViewfinder selection={selection} aspect={aspect} />
        <div className="canvas-camera-dials">
          {cameraParameters.map(({ key, label, options, Icon }) => (
            <CameraDial key={key} label={t(`canvasFields.lighting.${label}`)}
              hint={t(`canvasFields.photography.cameraHints.${label}`)} options={options} Icon={Icon} value={draft[key]}
              onChange={id => setDraft(current => ({ ...current, [key]: id }))} />
          ))}
        </div>
      </div>
    </CanvasPhotographyDialog>
  );
}
