import { useI18n } from '@client/shared/i18n';
import { videoExtensionText } from '@client/shared/i18n/videoModeText';
import { Check, Clapperboard, Volume2, VolumeX } from 'lucide-react';
import { isSeedance, videoDurationFollowsSource, resolveVideoParameters } from '@shared/domain/media/videoCapabilities';
import { isPlatformCloudRoute } from '@shared/domain/models/platformRelayCatalog';
import { upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { getGatewayClientBaseUrl } from '@client/shared/api/gatewayClient';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { useSeedancePrecheck } from '@client/shared/api/generation/seedancePrecheck';
import { isMetasoH3 } from '@shared/domain/media/videoChannels';
import { VideoGenerationCostNotice } from '@client/shared/ui/VideoGenerationCostNotice';
import { CanvasGenerationChoice, CanvasGenerationCount, CanvasGenerationField, CanvasRatioIcon } from './CanvasGenerationChoices';
import { CanvasGenerationMenu } from './CanvasGenerationPopover';
import type { VideoConfig } from './canvasImageSettings';
import { resolveVideoModelCapabilities, formatVideoResolutionPill } from './canvasVideoSettings';

export { formatVideoResolutionPill, resolveVideoModelCapabilities } from './canvasVideoSettings';
export { CanvasVideoPlayer } from './CanvasVideoPlayback';
export { resolveImageModelCapabilities, resolveCanvasImageConfig } from './canvasImageSettings';

const ratioOrder = ['adaptive', '16:9', '4:3', '1:1', '3:4', '9:16', '21:9'];

export function CanvasUnifiedVideoControls({ config, model: selection, onChange, disabled, generation = false, singleOutput = false }: {
  config: VideoConfig;
  model: string;
  onChange: (patch: Partial<VideoConfig>) => void;
  disabled?: boolean;
  generation?: boolean;
  singleOutput?: boolean;
}) {
  const { t } = useI18n();
  const model = upstreamModalityModelId('video', selection);
  const baseUrl = getGatewayClientBaseUrl(selection);
  const images = config.references.filter(url => !isVideoMediaUrl(url));
  const videos = config.references.filter(isVideoMediaUrl);
  const referenceCounts = { images: images.length, videos: videos.length };
  const { mode, aspect, resolution, duration } = resolveVideoParameters(model, {
    mode: config.refMode, aspect: config.aspect, resolution: config.quality, duration: config.duration,
  }, baseUrl, referenceCounts);
  const caps = resolveVideoModelCapabilities(model, mode, resolution, baseUrl, t);
  const activeMode = caps.modes.find(item => item.id === mode);
  const modes = [...caps.modes.filter(item => item.id === 'text'), ...caps.modes.filter(item => item.id !== 'text')];
  const ratios = [...ratioOrder.filter(item => caps.ratios.includes(item)), ...caps.ratios.filter(item => !ratioOrder.includes(item))];
  const ratioLabel = (id: string) => id === 'adaptive' ? t('canvasNodes.video.autoFit') : id;
  const audio = config.audio ?? true;
  const count = singleOutput ? 1 : config.count || 1;
  const countLabel = (value: number) => t('canvasNodes.generationParameters.videoQuantity', { count: value });
  const followsSource = videoDurationFollowsSource(model, mode);
  const extensionHint = videoExtensionText(model, mode, baseUrl, t);
  const metaso = isMetasoH3(model, baseUrl);
  const precheckSupported = generation && isSeedance(model) && !isPlatformCloudRoute(selection);
  const precheckEnabled = precheckSupported && config.seedancePrecheck === true;
  const precheckReferences = !precheckEnabled || mode === 'text' ? []
    : mode === 'first_frame' ? images.slice(0, 1)
    : mode === 'first_last_frame' ? images.slice(0, 2)
    : config.references;
  const precheck = useSeedancePrecheck(precheckReferences.map(url => ({ url, mediaType: isVideoMediaUrl(url) ? 'video' : 'image' })), precheckEnabled, selection, model);
  const precheckResults = { passed: 0, pending: 0, rejected: 0, skipped: 0 };
  for (const entry of precheck.values()) precheckResults[entry.status === 'verifying' ? 'pending' : entry.status]++;

  const summary = [
    ratios.length ? ratioLabel(aspect) : '',
    caps.resolutions.length ? formatVideoResolutionPill(model, resolution, baseUrl) : '',
    followsSource ? t('videoSettings.sourceDuration') : caps.durations.length ? `${duration}s` : '',
    generation ? countLabel(count) : '',
  ].filter(Boolean).join(' · ');
  const changeVideoSettings = (patch: { mode?: string; resolution?: string }) => {
    const next = resolveVideoParameters(model, { mode, aspect, resolution, duration, ...patch }, baseUrl, referenceCounts);
    onChange({ refMode: next.mode, aspect: next.aspect, quality: next.resolution, duration: next.duration });
  };
  const AudioIcon = audio ? Volume2 : VolumeX;

  return <>
    {activeMode && (
      <CanvasGenerationMenu label={t('canvasNodes.generationParameters.mode')} type="video-mode" width={248} disabled={disabled}
        summary={<><Clapperboard size={13} aria-hidden="true" className="shrink-0" />{activeMode.label}</>}>
        {close => (
          <CanvasGenerationField label={t('canvasNodes.generationParameters.mode')}>
            {modes.map(item => (
              <button key={item.id} type="button" aria-pressed={item.id === mode} title={item.desc}
                onClick={() => { changeVideoSettings({ mode: item.id }); close(); }}
                className="flex min-h-8 w-full items-center justify-between gap-2 rounded-lg border border-transparent px-2.5 text-left text-xs font-medium text-zinc-700 hover:bg-zinc-100 focus-visible:outline-2 focus-visible:outline-zinc-500 aria-pressed:border-slate-300 aria-pressed:bg-white aria-pressed:font-semibold aria-pressed:text-slate-950 dark:text-zinc-200 dark:hover:bg-white/10 dark:aria-pressed:border-white/25 dark:aria-pressed:bg-white/20 dark:aria-pressed:text-white">
                {item.label}
                {item.id === mode && <Check size={13} aria-hidden="true" />}
              </button>
            ))}
          </CanvasGenerationField>
        )}
      </CanvasGenerationMenu>
    )}
    {(summary || caps.supportsAudio || metaso) && (
      <CanvasGenerationMenu label={t('canvasNodes.drawing.expandSettings')} type="video-settings" width={360} disabled={disabled}
        summary={<>
          {ratios.length > 0 && <CanvasRatioIcon ratio={aspect} />}
          <span className="truncate">{summary}</span>
          {caps.supportsAudio && <AudioIcon size={14} className="shrink-0" aria-label={audio ? t('canvasNodes.video.audioOn') : t('common.off')} />}
        </>}>
        {() => <>
          {ratios.length > 0 && (
            <CanvasGenerationField label={t('canvasNodes.video.aspect')}>
              <div className="grid grid-cols-5 gap-1.5">
                {ratios.map(id => (
                  <CanvasGenerationChoice key={id} selected={aspect === id} tile onClick={() => onChange({ aspect: id })}>
                    <CanvasRatioIcon ratio={id} />
                    {ratioLabel(id)}
                  </CanvasGenerationChoice>
                ))}
              </div>
            </CanvasGenerationField>
          )}
          {caps.resolutions.length > 0 && (
            <CanvasGenerationField label={t('canvasNodes.video.quality')}>
              <div className="grid grid-cols-3 gap-1.5">
                {caps.resolutions.map(id => (
                  <CanvasGenerationChoice key={id} selected={resolution === id} onClick={() => changeVideoSettings({ resolution: id })}>
                    {formatVideoResolutionPill(model, id, baseUrl)}
                  </CanvasGenerationChoice>
                ))}
              </div>
            </CanvasGenerationField>
          )}
          {followsSource || caps.durations.length > 0 ? (
            <CanvasGenerationField label={t('canvasNodes.video.generateDuration')}>
              <div className="flex items-center gap-2.5">
                {!followsSource && caps.durations.length > 1 && (
                  <input type="range" min={0} max={caps.durations.length - 1} value={caps.durations.indexOf(duration)}
                    aria-label={t('canvasNodes.video.generateDuration')} aria-valuetext={`${duration}s`}
                    onChange={event => onChange({ duration: caps.durations[Number(event.target.value)] })}
                    className="h-7 min-w-0 flex-1 accent-neutral-700 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 dark:accent-neutral-300" />
                )}
                <span className="text-xs font-medium tabular-nums text-zinc-600 dark:text-zinc-300">
                  {followsSource ? t('videoSettings.sourceDuration') : `${duration}s`}
                </span>
              </div>
            </CanvasGenerationField>
          ) : null}
          {caps.supportsAudio && (
            <CanvasGenerationField label={t('canvasNodes.audio.generate')}>
              <div className="grid grid-cols-2 gap-1.5">
                <CanvasGenerationChoice selected={audio} onClick={() => onChange({ audio: true })}>{t('canvasNodes.video.enabled')}</CanvasGenerationChoice>
                <CanvasGenerationChoice selected={!audio} onClick={() => onChange({ audio: false })}>{t('common.off')}</CanvasGenerationChoice>
              </div>
            </CanvasGenerationField>
          )}
          {generation && (
            <CanvasGenerationCount label={t('canvasNodes.generationParameters.count')} count={count} itemLabel={countLabel} fixed={singleOutput}
              onChange={value => onChange({ count: value })} />
          )}
          {precheckSupported && (
            <CanvasGenerationField label={t('resultTools.seedance.label')}>
              <label className="flex items-center justify-between gap-2 text-xs text-zinc-700 dark:text-zinc-200">
                {t('canvasNodes.generationParameters.seedancePrecheck')}
                <input type="checkbox" checked={precheckEnabled} onChange={event => onChange({ seedancePrecheck: event.target.checked })}
                  className="size-4 accent-neutral-700 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 dark:accent-neutral-300" />
              </label>
              <p className="text-xs text-zinc-600 dark:text-zinc-400">{t('canvasNodes.generationParameters.seedancePrecheckHint')}</p>
              {precheck.size > 0 && <p role="status" className="text-xs text-zinc-700 dark:text-zinc-300">{t('canvasNodes.generationParameters.seedanceStatus', precheckResults)}</p>}
            </CanvasGenerationField>
          )}
          {extensionHint && <p className="text-xs text-zinc-600 dark:text-zinc-400">{extensionHint}</p>}
          {metaso && <>
            <label className="flex items-start gap-2 text-xs text-zinc-600 dark:text-zinc-400">
              <input type="checkbox" className="accent-neutral-700 dark:accent-neutral-300" checked={config.contextIrEnabled ?? true} onChange={event => onChange({ contextIrEnabled: event.target.checked })} />
              {t('canvasNodes.video.irContext')}
            </label>
            <VideoGenerationCostNotice model={model} baseUrl={baseUrl} duration={duration} contextIrEnabled={config.contextIrEnabled ?? true} />
          </>}
        </>}
      </CanvasGenerationMenu>
    )}
  </>;
}
