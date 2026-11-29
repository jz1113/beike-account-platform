import type { ReactNode } from 'react';
import { useMemo, useState, type KeyboardEvent, type PointerEvent } from 'react';
import { useI18n } from '@client/shared/i18n';
import { videoExtensionText, videoModeText } from '@client/shared/i18n/videoModeText';
import { videoModes, videoResolutionLabel, videoDurationOptions, videoDurationFollowsSource, videoRatioOptions, videoResolutionOptions } from '@shared/domain/media/videoCapabilities';
import { VIDEO_ASPECT_RATIOS, VIDEO_RESOLUTIONS } from '@shared/domain/media/video';
import { VideoGenerationCostNotice } from '@client/shared/ui/VideoGenerationCostNotice';
import { isMetasoH3 } from '@shared/domain/media/videoChannels';
import { AspectRatioCardGroup } from './AspectRatioCardGroup';

interface RulerProps {
  value: number;
  allowedDurations: number[];
  onChange: (seconds: number) => void;
}

function VideoDurationRulerSlider({ value, allowedDurations, onChange }: RulerProps) {
  const { t } = useI18n();
  const allowed = useMemo(() => [...new Set(allowedDurations)].sort((a, b) => a - b), [allowedDurations]);
  const [draft, setDraft] = useState<string | null>(null);
  const [hovered, setHovered] = useState<number | null>(null);
  const [dragging, setDragging] = useState(false);
  if (!allowed.length) return <p className="text-xs text-amber-600 dark:text-amber-300">{t('videoSettings.noDuration')}</p>;

  const min = allowed[0];
  const max = allowed[allowed.length - 1];
  const nearest = (seconds: number) => allowed.reduce((best, next) =>
    Math.abs(next - seconds) < Math.abs(best - seconds) ? next : best);
  const current = nearest(value);
  const preview = hovered === null ? current : nearest(hovered);
  const denseTicks = max > min && allowed.length === max - min + 1;
  const tickCount = 50;
  const ticks = denseTicks ? Array.from({ length: tickCount + 1 }, (_, index) => min + index * (max - min) / tickCount) : allowed;
  const selectedTick = denseTicks ? Math.round((current - min) * tickCount / (max - min)) : allowed.indexOf(current);
  const position = (seconds: number) => `${100 * (seconds - min) / (max - min)}%`;
  const select = (seconds: number) => { if (seconds !== value) onChange(seconds); };
  const commitDraft = () => {
    setDraft(null);
    if (draft && Number.isFinite(Number(draft))) select(nearest(Number(draft)));
  };
  const pointerSeconds = (event: PointerEvent<HTMLDivElement>) => {
    const { left, width } = event.currentTarget.getBoundingClientRect();
    const fraction = width ? Math.max(0, Math.min(1, (event.clientX - left) / width)) : 0;
    return min + fraction * (max - min);
  };
  const clearPointer = () => {
    setDragging(false);
    setHovered(null);
  };
  const handleKey = (event: KeyboardEvent<HTMLDivElement>) => {
    const index = allowed.indexOf(current);
    switch (event.key) {
      case 'ArrowRight': case 'ArrowUp': select(allowed[Math.min(index + 1, allowed.length - 1)]); break;
      case 'ArrowLeft': case 'ArrowDown': select(allowed[Math.max(index - 1, 0)]); break;
      case 'Home': select(min); break;
      case 'End': select(max); break;
      default: return;
    }
    event.preventDefault();
  };
  const pill = 'shrink-0 rounded-full bg-slate-100 text-xs tabular-nums text-slate-900 dark:bg-white/10 dark:text-white';

  return (
    <div className="flex min-h-[30px] w-full items-center gap-3 text-[11px] text-slate-500 dark:text-white/70 sm:gap-5">
      <div className="flex min-w-0 flex-1 items-center gap-2 select-none sm:gap-3">
        <span className="shrink-0 tabular-nums">{t('videoSettings.compactSeconds', { duration: min })}</span>
        <div
          role="slider" tabIndex={0} aria-label={t('canvasNodes.video.generateDuration')}
          aria-valuemin={min} aria-valuemax={max} aria-valuenow={current} aria-valuetext={t('canvasNodes.video.seconds', { duration: current })}
          onPointerDown={(event) => {
            if (!event.isPrimary || event.button !== 0) return;
            event.currentTarget.focus();
            event.currentTarget.setPointerCapture(event.pointerId);
            setHovered(null);
            setDragging(true);
            select(nearest(pointerSeconds(event)));
          }}
          onPointerEnter={(event) => {
            if (event.pointerType !== 'touch' && !dragging) setHovered(pointerSeconds(event));
          }}
          onPointerMove={(event) => {
            if (!event.isPrimary) return;
            const seconds = pointerSeconds(event);
            if (event.currentTarget.hasPointerCapture(event.pointerId)) select(nearest(seconds));
            else if (event.pointerType !== 'touch') setHovered(seconds);
          }}
          onPointerUp={(event) => {
            if (!event.currentTarget.hasPointerCapture(event.pointerId)) return;
            select(nearest(pointerSeconds(event)));
            clearPointer();
          }}
          onPointerLeave={() => setHovered(null)}
          onLostPointerCapture={() => setDragging(false)}
          onPointerCancel={(event) => { if (event.isPrimary) clearPointer(); }}
          onKeyDown={handleKey}
          className={`group relative h-7 min-w-0 flex-1 touch-none rounded-md outline-none focus-visible:ring-2 focus-visible:ring-slate-400 ${dragging ? 'cursor-grabbing' : 'cursor-ew-resize'}`}
        >
          {ticks.map((seconds, index) => {
            const selectedDistance = Math.abs(index - selectedTick);
            const hoverDistance = hovered === null ? Infinity : denseTicks
              ? Math.abs(index - Math.round((hovered - min) * tickCount / (max - min)))
              : Math.abs(seconds - preview);
            const selectedOpacity = selectedDistance <= 5 ? [0.6, 0.5, 0.42, 0.42, 0.36, 0.36][selectedDistance] : 0.2;
            const hoverOpacity = hoverDistance <= 2 ? [0.7, 0.55, 0.45][hoverDistance] : 0;
            const height = !denseTicks || index % 5 === 0 ? 6 : 3;
            const extraHeight = dragging
              ? selectedDistance === 1 ? 4 : selectedDistance === 2 ? 2 : 0
              : hoverDistance === 0 ? 3 : hoverDistance <= 2 ? 1 : 0;
            return <span key={seconds} aria-hidden style={{
              left: position(seconds),
              opacity: Math.max(selectedOpacity, hoverOpacity),
              width: hoverDistance === 0 ? 2 : 1,
              height: height + extraHeight,
            }} className="pointer-events-none absolute top-1/2 -translate-x-1/2 -translate-y-1/2 rounded-full bg-slate-700 motion-safe:transition-[opacity,height,width] motion-safe:duration-[160ms] motion-safe:ease-[cubic-bezier(0.2,0,0,1)] dark:bg-white" />;
          })}
          <span aria-hidden style={{ left: position(current) }} className={`pointer-events-none absolute top-1/2 -translate-x-1/2 -translate-y-1/2 rounded-full bg-slate-900 motion-safe:transition-[width,height] motion-safe:duration-[160ms] motion-safe:ease-[cubic-bezier(0.2,0,0,1)] dark:bg-white ${dragging ? 'h-3.5 w-[3px]' : 'h-3 w-0.5'}`} />
          <span aria-hidden style={{ left: position(hovered ?? current) }} className={`pointer-events-none absolute bottom-full z-10 -translate-x-1/2 whitespace-nowrap rounded-sm bg-slate-900 px-1.5 py-0.5 text-[10px] leading-[14px] text-white shadow-sm motion-safe:transition-[opacity,translate] motion-safe:duration-[180ms] motion-safe:ease-out dark:bg-zinc-100 dark:text-black ${hovered !== null ? 'opacity-100' : 'translate-y-1 opacity-0'} ${dragging ? '' : 'group-focus-visible:translate-y-0 group-focus-visible:opacity-100'}`}>{t('videoSettings.compactSeconds', { duration: preview })}</span>
        </div>
        <span className="shrink-0 tabular-nums">{t('videoSettings.compactSeconds', { duration: max })}</span>
      </div>
      <label className={`${pill} flex h-[30px] w-[60px] items-center justify-center gap-1 focus-within:ring-2 focus-within:ring-slate-400 sm:w-[76px] dark:bg-white/[0.12]`}>
        <input
          type="text" inputMode="numeric" pattern="[0-9]*" aria-label={t('canvasNodes.video.customSeconds')}
          value={draft ?? current}
          onChange={(event) => setDraft(event.target.value.replace(/\D/g, ''))}
          onBlur={commitDraft}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              event.preventDefault();
              event.currentTarget.blur();
            }
            if (event.key === 'Escape' && draft !== null) {
              event.stopPropagation();
              setDraft(null);
            }
          }}
          className="w-7 bg-transparent text-center outline-none"
        />
        <span aria-hidden className="text-slate-500 dark:text-slate-400">{t('videoSettings.unitSeconds')}</span>
      </label>
    </div>
  );
}

export type VideoResolutionValue = '360P' | '480P' | '540P' | '720P' | '768P' | '1080P' | '2K' | '4K';

interface Props {
  modelId: string;
  baseUrl?: string;
  contextIrEnabled?: boolean;
  onContextIrEnabled?: (value: boolean) => void;
  supportedAspectRatios?: string[];
  supportedResolutions?: string[];
  supportedDurations?: number[];
  mode: string;
  hasVideoReferences?: boolean;
  pendingReferenceMode?: string;
  audioControl?: ReactNode;
  aspect: string;
  resolution: string;
  duration: number;
  compact?: boolean;
  onMode?: (mode: string) => void;
  onAspect: (aspect: string) => void;
  onResolution: (resolution: VideoResolutionValue) => void;
  onDuration: (seconds: number) => void;
}

function choiceClass(selected: boolean) {
  return `px-3 py-1.5 rounded-xl text-xs font-semibold transition-all cursor-pointer whitespace-nowrap ${
    selected
      ? 'bg-white dark:bg-white/15 text-slate-950 dark:text-white shadow-xs'
      : 'text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white'
  }`;
}

function modeChoiceClass(selected: boolean, dense: boolean) {
  const size = dense ? 'px-1 py-1.5' : 'px-3 py-1.5';
  return `min-w-0 rounded-xl text-center transition-all cursor-pointer ${size} ${
    selected
      ? 'bg-white dark:bg-white/15 text-slate-950 dark:text-white shadow-xs'
      : 'text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white'
  }`;
}

function modeLabelClass(dense: boolean) {
  return dense
    ? 'block truncate text-[11px] font-medium leading-none tracking-tight'
    : 'block truncate text-xs font-medium leading-none';
}

function aspectAllowed(id: string, supported?: string[]) {
  return supported?.includes(id) || (id === 'adaptive' && supported?.includes('smart'));
}

export function PromptBarVideoTab({
  modelId,
  baseUrl,
  contextIrEnabled = true,
  onContextIrEnabled,
  supportedAspectRatios,
  supportedResolutions,
  supportedDurations,
  mode,
  hasVideoReferences,
  pendingReferenceMode,
  audioControl,
  aspect,
  resolution,
  duration,
  compact = false,
  onMode,
  onAspect,
  onResolution,
  onDuration,
}: Props) {
  const { t } = useI18n();
  const composer = hasVideoReferences !== undefined;
  const modes = videoModes(modelId || '', baseUrl)
    .filter(item => !composer || item.id !== 'text')
    .map(item => videoModeText(item, t));
  const selectedMode = hasVideoReferences === false ? undefined : mode;
  const pendingMode = hasVideoReferences === false ? modes.find(item => item.id === pendingReferenceMode) : undefined;
  const modeColumns = composer ? Math.min(3, modes.length) : modes.length;
  const denseModes = !composer && modes.length >= 5;
  const ratios = videoRatioOptions(modelId, mode, baseUrl);
  const aspects = VIDEO_ASPECT_RATIOS
    .filter(item => aspectAllowed(item.id, ratios.length ? ratios : supportedAspectRatios))
    .map(item => ({ id: item.id, label: item.id === 'adaptive' ? t('videoSettings.smart') : item.label }));
  const currentAspect = aspect === 'smart' ? 'adaptive' : aspect;
  const modeResolutions = videoResolutionOptions(modelId, mode, baseUrl);
  const resolutions = VIDEO_RESOLUTIONS
    .filter(item => (modeResolutions ?? supportedResolutions)?.includes(item)
      && (supportedResolutions === undefined || supportedResolutions.includes(item)))
    .map((item) => ({
      id: item,
      label: videoResolutionLabel(modelId, item, baseUrl),
    }));
  const resolutionBlock = resolutions.length > 1 || audioControl ? (
    <div className="space-y-1.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        {resolutions.length > 1 && <div className="text-xs font-medium text-slate-500 dark:text-slate-400">{t('videoSettings.resolution')}</div>}
        {audioControl}
      </div>
      {resolutions.length > 1 && <div className="flex flex-wrap gap-1 p-1 bg-slate-100/80 dark:bg-white/5 rounded-xl">
        {resolutions.map((item) => (
          <button
            key={item.id}
            type="button"
            title={item.label}
            aria-pressed={resolution === item.id}
            onClick={() => onResolution(item.id)}
            className={`flex-1 ${choiceClass(resolution === item.id)}`}
          >
            {item.label}
          </button>
        ))}
      </div>}
    </div>
  ) : null;

  const followsSource = videoDurationFollowsSource(modelId, mode);
  const durationOptions = videoDurationOptions(modelId, resolution, mode, baseUrl)
    .filter(seconds => supportedDurations === undefined || supportedDurations.includes(seconds));
  const showDuration = !followsSource && (durationOptions.length > 1 || supportedDurations !== undefined && !durationOptions.length);
  const extensionHint = videoExtensionText(modelId, mode, baseUrl, t);
  const metaso = isMetasoH3(modelId, baseUrl);
  const durationBlock = (showDuration || extensionHint || metaso) ? (
    <div className="space-y-1.5">
      {showDuration && <>
        <div className="text-xs font-medium text-slate-500 dark:text-slate-400">{t('canvasNodes.video.duration')}</div>
        {durationOptions.length
          ? <VideoDurationRulerSlider value={duration} allowedDurations={durationOptions} onChange={onDuration} />
          : <p className="text-xs text-amber-600 dark:text-amber-300">{t('videoSettings.scriptDuration')}</p>}
      </>}
      {extensionHint && <p className="text-xs leading-relaxed text-slate-500">{extensionHint}</p>}
      {metaso && onContextIrEnabled && <label className="flex items-start gap-2 text-xs leading-relaxed text-slate-600 dark:text-slate-300">
        <input type="checkbox" checked={contextIrEnabled} onChange={(event) => onContextIrEnabled(event.target.checked)} />
        <span>{t('canvasNodes.video.irContext')}</span>
      </label>}
      <VideoGenerationCostNotice model={modelId} baseUrl={baseUrl} duration={duration} contextIrEnabled={contextIrEnabled} />
    </div>
  ) : null;

  return (
    <div className={(compact || composer) ? 'space-y-3' : 'space-y-4'}>
      {onMode && modes.length > 1 && <div className="space-y-1.5">
        <div className="text-xs font-medium text-slate-500 dark:text-slate-400">{t(composer ? 'videoSettings.referenceMode' : 'canvasNodes.video.method')}</div>
        <div
          className="grid w-full gap-1 p-1 bg-slate-100/80 dark:bg-white/5 rounded-2xl"
          style={{ gridTemplateColumns: `repeat(${modeColumns}, minmax(0, 1fr))` }}
        >
          {modes.map((item) => {
            const { label } = item;
            return (
              <button
                key={item.id}
                type="button"
                title={label}
                aria-pressed={selectedMode === item.id || pendingMode?.id === item.id}
                onClick={() => onMode(item.id)}
                className={`${modeChoiceClass(selectedMode === item.id, denseModes)} ${pendingMode?.id === item.id ? 'ring-1 ring-inset ring-slate-500 dark:ring-slate-400' : ''}`}
              >
                <span className={composer ? 'block break-words text-xs font-medium leading-tight' : modeLabelClass(denseModes)}>{label}</span>
              </button>
            );
          })}
        </div>
        {pendingMode && <p role="status" className="text-xs text-slate-500 dark:text-slate-400">{t('videoSettings.modePending', { mode: pendingMode.label })}</p>}
      </div>}

      {mode !== 'motion_control' && aspects.length > 1 && <div className="space-y-1.5">
        <div className="text-xs font-medium text-slate-500 dark:text-slate-400">{t('videoSettings.aspect')}</div>
        <AspectRatioCardGroup value={currentAspect} onChange={onAspect} options={aspects} />
      </div>}

      {compact && resolutionBlock && durationBlock ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          {resolutionBlock}
          {durationBlock}
        </div>
      ) : (
        <>
          {resolutionBlock}
          {durationBlock}
        </>
      )}
    </div>
  );
}
