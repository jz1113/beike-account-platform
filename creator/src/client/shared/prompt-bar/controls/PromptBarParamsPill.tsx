import { upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { useEffect, useRef, useState } from 'react';
import { useI18n, type TranslationKey } from '@client/shared/i18n';
import { videoModeText } from '@client/shared/i18n/videoModeText';
import { ChevronDown } from 'lucide-react';
import { usePromptBarPopoverLayout } from '../hooks/usePromptBarPopoverLayout';
import { EXTENDED_IMAGE_RATIO_ITEMS } from '../promptBarConstants';
import {
  loadPromptPreferences, promptPreferencesChanged,
  savePromptPreferences,
  type AudioFormatOption,
  type ImageInferenceStrength,
  type ImageQualityTier,
  type ImageResolutionOption,
  type PromptComposerPreferences,
  type VideoAspectOption,
} from '../promptBarPreferencesTypes';
import { PromptBarVideoTab } from './preferences/PromptBarVideoTab';
import { PromptBarImageTab, imageQualityLabel, imageResolutionLabel, promptRewriteStrengthLabel, qualityForResolution } from './preferences/PromptBarImageTab';
import { isDepthGenMode, type QuickGenMode } from '@shared/domain/media/depthVideo';
import { getVideoModelById } from '@shared/domain/media/video';
import { videoDurationFollowsSource, videoDurationOptions, videoModes, videoRatioOptions, videoResolutionLabel, videoResolutionOptions } from '@shared/domain/media/videoCapabilities';
import { imageCapabilities, resolveImageAspect, resolveImageGenerationQuality, resolveImageOutputTier, type ImageOutputTier } from '@shared/domain/media/imageCapabilities';
import { getGatewayClientBaseUrl, getModelCredentials } from '@client/shared/api/gatewayClient';
import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import type { PreferenceModelItem } from '../hooks/usePromptBarWorkflowModels';

interface PromptBarParamsPillProps {
  isUp: boolean;
  quickGenMode: QuickGenMode;
  modelId: string;
  supportedAspectRatios?: string[];
  supportedResolutions?: string[];
  quickVideoRefMode: string;
  hasVideoReferences: boolean;
  quickVideoAspectId: string;
  quickVideoResolution: string;
  quickVideoDuration: number;
  quickVideoContextIrEnabled?: boolean;
  setQuickVideoContextIrEnabled?: (enabled: boolean) => void;
  setQuickVideoRefMode: (mode: string) => void;
  setQuickVideoAspectId: (aspect: string) => void;
  setQuickVideoResolution: (resolution: '360P' | '480P' | '540P' | '720P' | '768P' | '1080P' | '2K' | '4K') => void;
  setQuickVideoDuration: (seconds: number) => void;
  quickAspectId: string;
  quickQuality: ImageOutputTier;
  setQuickAspectId: (aspect: string) => void;
  setQuickQuality: (quality: ImageOutputTier) => void;
  onOpenChange?: (open: boolean) => void;
}

export function PromptBarParamsPill(props: PromptBarParamsPillProps) {
  const promptBar = usePromptBarBindings();
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [pendingReferenceMode, setPendingReferenceMode] = useState<string>();
  const [prefs, setPrefs] = useState<PromptComposerPreferences>(() => loadPromptPreferences());
  const buttonRef = useRef<HTMLButtonElement>(null);
  const isVideo = props.quickGenMode === 'video';
  const isAudio = props.quickGenMode === 'audio';
  useEffect(() => {
    if (!isVideo || props.hasVideoReferences) setPendingReferenceMode(undefined);
  }, [isVideo, props.hasVideoReferences, props.modelId]);
  const { panelRef, opensUp, panelStyle } = usePromptBarPopoverLayout(
    open, props.isUp, buttonRef, isVideo ? 360 : 480, 560, false, false, { align: 'center' },
  );

  useEffect(() => {
    if (!open) return;
    const handleOutside = (event: MouseEvent) => {
      const target = event.target as Node;
      if (panelRef.current?.contains(target) || buttonRef.current?.contains(target)) return;
      setOpen(false);
    };
    document.addEventListener('mousedown', handleOutside);
    return () => document.removeEventListener('mousedown', handleOutside);
  }, [open, panelRef]);

  useEffect(() => {
    const sync = () => setPrefs(loadPromptPreferences());
    window.addEventListener(promptPreferencesChanged, sync);
    return () => window.removeEventListener(promptPreferencesChanged, sync);
  }, []);

  const persist = (next: PromptComposerPreferences) => {
    const current = { ...next, video: { ...next.video, contextIrEnabled: promptBar.readState().quickVideoContextIrEnabled ?? true } };
    savePromptPreferences(current);
  };

  const credentials = getModelCredentials(props.modelId);
  const resolvedImageModelId = upstreamModalityModelId('image', props.modelId);
  const resolvedVideoModelId = upstreamModalityModelId('video', props.modelId);
  const videoBaseUrl = getGatewayClientBaseUrl(props.modelId);
  const videoProfile = getVideoModelById(resolvedVideoModelId, videoBaseUrl);
  const imageCaps = imageCapabilities(resolvedImageModelId, credentials.protocol, credentials.baseUrl);
  const allowedResolutions = imageCaps.resolutions;
  const allowedAspectRatios = imageCaps.aspectRatios;
  const videoMode = props.quickVideoRefMode;
  const videoRatios = videoProfile ? videoRatioOptions(resolvedVideoModelId, videoMode, videoBaseUrl) : props.supportedAspectRatios ?? [];
  const videoResolutions = videoResolutionOptions(resolvedVideoModelId, videoMode, videoBaseUrl) ?? props.supportedResolutions ?? [];
  const followsSource = videoDurationFollowsSource(resolvedVideoModelId, videoMode);
  const videoDurations = videoProfile && !followsSource ? videoDurationOptions(resolvedVideoModelId, props.quickVideoResolution, videoMode, videoBaseUrl) : [];
  const canAdjustAudio = videoProfile?.audioSupport === 'controllable';
  const modes = isVideo ? videoModes(resolvedVideoModelId, videoBaseUrl) : [];
  const hasVideoParams = modes.length > 1
    || (videoMode !== 'motion_control' && videoRatios.length > 1)
    || videoResolutions.length > 1 || videoDurations.length > 1 || canAdjustAudio;

  useEffect(() => {
    if (props.quickGenMode !== 'image') return;
    const aspect = !allowedAspectRatios && EXTENDED_IMAGE_RATIO_ITEMS.some((item) => item.id === props.quickAspectId)
      ? '3:4' : resolveImageAspect(props.quickAspectId, imageCaps);
    const tier = resolveImageOutputTier(props.quickQuality, imageCaps);
    if (aspect === props.quickAspectId && tier === props.quickQuality) return;
    if (aspect !== props.quickAspectId) props.setQuickAspectId(aspect);
    if (tier !== props.quickQuality) props.setQuickQuality(tier);
    persist({ ...prefs, image: { ...prefs.image, aspect: aspect as PromptComposerPreferences['image']['aspect'], resolution: imageResolutionLabel(tier) } });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.quickGenMode, props.modelId, (allowedAspectRatios || []).join(','), allowedResolutions.join(','), props.quickAspectId, props.quickQuality]);

  const onOpenChange = props.onOpenChange;
  const showParams = Boolean(props.modelId) && !isDepthGenMode(props.quickGenMode)
    && (!isVideo || Boolean(videoProfile || props.supportedResolutions?.length))
    && (isAudio || (isVideo ? hasVideoParams : allowedResolutions.length > 1 || imageCaps.strength !== 'none' || (allowedAspectRatios?.length ?? 2) > 1));
  useEffect(() => {
    if (!showParams) setOpen(false);
    onOpenChange?.(open && showParams);
    return () => onOpenChange?.(false);
  }, [open, onOpenChange, showParams]);
  if (!showParams) return null;
  const aspectLabel = props.quickVideoAspectId === 'adaptive' || props.quickVideoAspectId === 'smart' ? t('videoSettings.smart') : props.quickVideoAspectId;
  const imageAspectLabel = props.quickAspectId === 'smart' ? t('videoSettings.smart') : props.quickAspectId;
  const activeMode = modes.find(item => item.id === videoMode);
  const summary = isAudio
    ? `${(prefs.audio?.format || 'mp3').toUpperCase()} · ${(prefs.audio?.speed ?? 1).toFixed(1)}x`
    : isVideo
      ? [
        videoMode === 'text' ? '' : videoModeText(activeMode ?? { id: 'omni' }, t).label,
        videoMode !== 'motion_control' && videoRatios.length ? aspectLabel : '',
        videoResolutions.length
          ? videoResolutionLabel(resolvedVideoModelId, props.quickVideoResolution, videoBaseUrl) : '',
        followsSource ? t('canvasNodes.video.follow') : videoDurations.length ? t('videoSettings.compactSeconds', { duration: props.quickVideoDuration }) : '',
      ].filter(Boolean).join(' · ')
      : [
          imageAspectLabel,
          allowedResolutions.length ? imageResolutionLabel(props.quickQuality) : '',
          imageCaps.strength === 'prompt-extend' ? promptRewriteStrengthLabel(prefs.image.inferenceStrength, imageCaps.rewrite, t) : imageCaps.strength === 'quality' ? imageQualityLabel(resolveImageGenerationQuality(prefs.image.quality, imageCaps) ?? 'high') : '',
        ].filter(Boolean).join(' · ');

  return (
    <div className="relative min-w-0">
      <button
        ref={buttonRef}
        type="button"
        onClick={() => setOpen((current) => !current)}
        className={`flex h-8 min-w-0 max-w-[240px] cursor-pointer items-center gap-0.5 rounded-lg px-1 text-[13px] transition-colors ${
          open
            ? 'bg-slate-100 text-slate-500 dark:bg-white/10 dark:text-slate-300'
            : 'text-slate-400 hover:bg-slate-100 hover:text-slate-500 dark:text-slate-400 dark:hover:bg-white/10 dark:hover:text-slate-300'
        }`}
        title={summary}
      >
        <span className="truncate">{summary}</span>
        <ChevronDown className="h-3 w-3 shrink-0" />
      </button>
      {open && (
        <div
          ref={panelRef}
          style={panelStyle}
          className={`absolute z-50 overflow-y-auto border border-slate-200/90 text-left shadow-[0_20px_50px_rgba(0,0,0,0.15)] backdrop-blur-xl [scrollbar-width:thin] animate-fade-in dark:border-white/10 dark:shadow-[0_20px_50px_rgba(0,0,0,0.45)] ${
            isVideo ? 'rounded-2xl bg-white p-3.5 dark:bg-[#232427]' : 'rounded-3xl bg-white/95 p-4 dark:bg-[#18191c]/95'
          } ${
            opensUp ? 'bottom-full mb-2 origin-bottom' : 'top-full mt-2 origin-top'
          }`}
        >
          {isAudio ? (
            <PromptBarAudioTab
              prefs={prefs}
              models={[]}
              updateAudioPrefs={(patch) => persist({ ...prefs, audio: { ...prefs.audio, ...patch } })}
            />
          ) : isVideo ? (
            <PromptBarVideoTab
              hasVideoReferences={props.hasVideoReferences}
              pendingReferenceMode={pendingReferenceMode}
              audioControl={canAdjustAudio && (
                <label className="flex items-center gap-1.5 text-xs text-slate-600 dark:text-slate-300">
                  <input type="checkbox" checked={prefs.video.generateAudio ?? false} onChange={(event) => persist({
                    ...prefs, video: { ...prefs.video, generateAudio: event.target.checked },
                  })} />
                  {t('canvasNodes.audio.generate')}
                </label>
              )}
              modelId={resolvedVideoModelId}
              baseUrl={videoBaseUrl}
              supportedAspectRatios={videoRatios}
              supportedResolutions={videoResolutions}
              mode={videoMode}
              aspect={props.quickVideoAspectId}
              resolution={props.quickVideoResolution}
              duration={props.quickVideoDuration}
              contextIrEnabled={props.quickVideoContextIrEnabled ?? true}
              onContextIrEnabled={props.setQuickVideoContextIrEnabled}
              onMode={(mode) => {
                if (!props.hasVideoReferences) setPendingReferenceMode(mode);
                props.setQuickVideoRefMode(mode);
              }}
              onAspect={(aspect) => {
                props.setQuickVideoAspectId(aspect);
                persist({ ...prefs, video: { ...prefs.video, aspect: (aspect === 'adaptive' ? 'smart' : aspect) as VideoAspectOption } });
              }}
              onResolution={(resolution) => {
                props.setQuickVideoResolution(resolution);
                persist({ ...prefs, video: { ...prefs.video, resolution } });
              }}
              onDuration={(seconds) => {
                props.setQuickVideoDuration(seconds);
                persist({ ...prefs, video: { ...prefs.video, durationMode: 'custom', customDurationSec: seconds } });
              }}
            />
          ) : (
            <PromptBarImageTab
              aspect={props.quickAspectId}
              resolution={imageResolutionLabel(props.quickQuality)}
              strength={prefs.image.inferenceStrength}
              quality={prefs.image.quality || 'high'}
              allowedResolutions={allowedResolutions}
              allowedQualities={imageCaps.qualities}
              allowedAspectRatios={allowedAspectRatios}
              strengthMode={imageCaps.strength}
              rewrite={imageCaps.rewrite}
              onAspect={(aspect) => {
                props.setQuickAspectId(aspect);
                persist({ ...prefs, image: { ...prefs.image, aspect: aspect as PromptComposerPreferences['image']['aspect'] } });
              }}
              onResolution={(resolution: ImageResolutionOption) => {
                props.setQuickQuality(qualityForResolution(resolution));
                persist({ ...prefs, image: { ...prefs.image, resolution } });
              }}
              onStrength={(strength: ImageInferenceStrength) => persist({ ...prefs, image: { ...prefs.image, inferenceStrength: strength } })}
              onQuality={(quality: ImageQualityTier) => persist({ ...prefs, image: { ...prefs.image, quality } })}
            />
          )}
        </div>
      )}
    </div>
  );
}

const AUDIO_FORMATS: { id: AudioFormatOption; label: string; desc: TranslationKey }[] = [
  { id: 'mp3', label: 'MP3', desc: 'promptBar.audioSettings.mp3' },
  { id: 'wav', label: 'WAV', desc: 'promptBar.audioSettings.wav' },
  { id: 'aac', label: 'AAC', desc: 'promptBar.audioSettings.aac' },
  { id: 'flac', label: 'FLAC', desc: 'promptBar.audioSettings.flac' },
];

const SPEED_OPTIONS: { value: number; label: string }[] = [
  { value: 0.8, label: '0.8x' },
  { value: 1.0, label: '1.0x' },
  { value: 1.2, label: '1.2x' },
  { value: 1.5, label: '1.5x' },
];

interface PromptBarAudioTabProps {
  prefs: PromptComposerPreferences;
  models: PreferenceModelItem[];
  updateAudioPrefs: (patch: Partial<PromptComposerPreferences['audio']>) => void;
  onOpenSettings?: () => void;
}

function PromptBarAudioTab({
  prefs,
  updateAudioPrefs,
  onOpenSettings,
}: PromptBarAudioTabProps) {
  const { t } = useI18n();
  const currentFormat = prefs.audio?.format || 'mp3';
  const currentSpeed = prefs.audio?.speed ?? 1.0;

  return (
    <div className="space-y-3 pt-0.5 select-none">
      {/* 1. 音频输出格式 */}
      <div className="space-y-1.5">
        <div className="text-xs text-slate-500 dark:text-[#8E8E93] font-medium">{t('promptBar.audioSettings.format')}</div>
        <div className="grid grid-cols-2 gap-1.5">
          {AUDIO_FORMATS.map((f) => {
            const isSelected = currentFormat === f.id;
            return (
              <button
                key={f.id}
                type="button"
                onClick={() => updateAudioPrefs({ format: f.id })}
                className={`py-2 px-2.5 rounded-xl border text-left transition-all cursor-pointer flex flex-col justify-center ${
                  isSelected
                    ? 'border-indigo-500 bg-indigo-500/10 text-indigo-600 dark:text-indigo-400 font-semibold shadow-xs'
                    : 'border-slate-200/90 dark:border-white/10 hover:border-slate-300 dark:hover:border-white/20 text-slate-700 dark:text-[#E5E5EA] bg-transparent'
                }`}
              >
                <span className="text-[12px] font-bold tracking-wide">{f.label}</span>
                <span className="text-[10px] text-slate-400 dark:text-[#8E8E93] leading-tight mt-0.5 font-normal">
                  {t(f.desc)}
                </span>
              </button>
            );
          })}
        </div>
      </div>

      {/* 2. 播报语速 */}
      <div className="space-y-1.5">
        <div className="text-xs text-slate-500 dark:text-[#8E8E93] font-medium">{t('canvasNodes.audio.rate')}</div>
        <div className="grid grid-cols-4 gap-1.5">
          {SPEED_OPTIONS.map((opt) => {
            const isSelected = currentSpeed === opt.value;
            return (
              <button
                key={opt.value}
                type="button"
                onClick={() => updateAudioPrefs({ speed: opt.value })}
                className={`py-1.5 px-2 rounded-xl border text-center transition-all cursor-pointer text-xs ${
                  isSelected
                    ? 'border-indigo-500 bg-indigo-500/10 text-indigo-600 dark:text-indigo-400 font-semibold'
                    : 'border-slate-200/90 dark:border-white/10 hover:border-slate-300 dark:hover:border-white/20 text-slate-700 dark:text-[#E5E5EA] bg-transparent'
                }`}
              >
                {opt.label}
              </button>
            );
          })}
        </div>
      </div>

      {/* 3. 底部快捷跳转设置 */}
      {onOpenSettings && (
        <div className="pt-1 border-t border-slate-100 dark:border-white/5 flex items-center justify-between">
          <span className="text-[11px] text-slate-400 dark:text-slate-500">{t('promptBar.audioSettings.voices')}</span>
          <button
            type="button"
            onClick={onOpenSettings}
            className="text-[11px] text-indigo-600 dark:text-indigo-400 hover:underline cursor-pointer"
          >
            {t('promptBar.audioSettings.settings')} →
          </button>
        </div>
      )}
    </div>
  );
}
