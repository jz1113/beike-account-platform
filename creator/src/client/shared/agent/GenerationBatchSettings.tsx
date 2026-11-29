import { useState } from 'react';
import { t as translateCurrent, useI18n, type Translator } from '@client/shared/i18n';
import { ConfiguredModelPicker } from '@client/shared/prompt-bar/controls/ConfiguredModelPicker';
import { menuLabelForModel } from '@client/shared/prompt-bar/controls/PromptBarModelPickerModal';
import {
  loadPromptPreferences,
  savePromptPreferences,
  type ImageInferenceStrength,
  type ImageQualityTier,
  type ImageResolutionOption,
  type PromptComposerPreferences,
  type VideoAspectOption,
} from '@client/shared/prompt-bar/promptBarPreferencesTypes';
import {
  imageResolutionLabel,
  PromptBarImageTab,
  qualityForResolution,
} from '@client/shared/prompt-bar/controls/preferences/PromptBarImageTab';
import { PromptBarVideoTab } from '@client/shared/prompt-bar/controls/preferences/PromptBarVideoTab';
import {
  matchesStoredModel,
  usePreferenceModels,
  type PreferenceModelItem,
} from '@client/shared/prompt-bar/hooks/usePromptBarWorkflowModels';
import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import type { PromptDraftState } from '@client/shared/prompt-bar/promptDraftState';
import { DEFAULT_MODALITY_MODELS } from '@shared/domain/models/modalityDefaults';
import { readEffectiveModalityModels, upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { batchImageParameters, batchVideoParameters, type BatchGenerationSettings } from './buildGenerationPromptBatch';

export function resolvePreferredBatchModel(
  kind: 'image' | 'video',
  current: string,
  models: readonly PreferenceModelItem[],
): string {
  if (!models.length) return '';
  const storageKey = kind === 'image' ? 'ai_image_gen_model' : 'ai_video_gen_model';
  const initialFallback = kind === 'image' ? 'gpt-image-2' : 'doubao-seedance-2.0-mini';
  const currentMatch = current ? models.find((model) => matchesStoredModel(model, current)) : undefined;
  if (currentMatch && current !== initialFallback) return currentMatch.id;

  try {
    const saved = localStorage.getItem(storageKey);
    if (saved) {
      const savedMatch = models.find((model) => matchesStoredModel(model, saved));
      if (savedMatch) return savedMatch.id;
    }
  } catch { /* Storage is optional in headless tests. */ }

  const read = readEffectiveModalityModels(kind);
  if (read.configured) {
    const seedIds = new Set((DEFAULT_MODALITY_MODELS[kind] || []).map((item) => item.id));
    const isSyncedOrCustom = (item: (typeof read.models)[number]) => (
      Boolean(item.isCustom || item.channelId || !seedIds.has(item.id))
    );
    const preferred = read.models.find((item) => item.isDefault && isSyncedOrCustom(item))
      || read.models.find((item) => isSyncedOrCustom(item))
      || read.models.find((item) => item.isDefault)
      || read.models[0];
    if (preferred) {
      const match = models.find(
        (model) => matchesStoredModel(model, preferred.id) || matchesStoredModel(model, preferred.modelId),
      );
      if (match) return match.id;
    }
  }

  return currentMatch?.id || models[0].id;
}

export function resolveBatchModelSummary(
  kind: 'image' | 'video',
  current: string,
  models: readonly PreferenceModelItem[],
  t: Translator = translateCurrent,
): { id: string; upstreamId: string; label: string } {
  const selected = models.find((model) => matchesStoredModel(model, current));
  const upstreamId = selected?.upstreamId
    || upstreamModalityModelId(kind, current)
    || selected?.id
    || current;
  const label = upstreamId
    ? menuLabelForModel(upstreamId, selected?.name, kind)
    : t(kind === 'video' ? 'resultTools.promptBatch.noVideoModel' : 'resultTools.promptBatch.noImageModel');
  return { id: selected?.id || current, upstreamId, label };
}

export function applyBatchSettings(update: Partial<BatchGenerationSettings>, state: PromptDraftState) {
  if (update.imageModel !== undefined) {
    state.setQuickModel(update.imageModel);
    try { if (update.imageModel) localStorage.setItem('ai_image_gen_model', update.imageModel); } catch { /* ignore */ }
  }
  if (update.imageAspect !== undefined) state.setQuickAspectId(update.imageAspect);
  if (update.imageQuality !== undefined) state.setQuickQuality(update.imageQuality);
  if (update.videoModel !== undefined) {
    state.setQuickVideoModel(update.videoModel);
    try { if (update.videoModel) localStorage.setItem('ai_video_gen_model', update.videoModel); } catch { /* ignore */ }
  }
  if (update.videoAspect !== undefined) state.setQuickVideoAspectId(update.videoAspect);
  if (update.videoResolution !== undefined) state.setQuickVideoResolution(update.videoResolution);
  if (update.videoDuration !== undefined) state.setQuickVideoDuration(update.videoDuration);
  if (update.videoRefMode !== undefined) state.setQuickVideoRefMode(update.videoRefMode);
  if (update.videoContextIrEnabled !== undefined) state.setQuickVideoContextIrEnabled(update.videoContextIrEnabled);
}

export default function GenerationBatchSettings({
  value,
  onChange,
  image,
  video,
  firstLastFrames = false,
  lockedImageAspect,
  disabled = false,
}: {
  value: BatchGenerationSettings;
  onChange: (value: BatchGenerationSettings, changed?: Partial<BatchGenerationSettings>) => void;
  image: boolean;
  video: boolean;
  firstLastFrames?: boolean;
  lockedImageAspect?: string;
  disabled?: boolean;
}) {
  const { t } = useI18n();
  const { readState } = usePromptBarBindings();
  const { imageModels, videoModels } = usePreferenceModels();
  const [prefs, setPrefs] = useState<PromptComposerPreferences>(() => loadPromptPreferences());

  const persistPrefs = (next: PromptComposerPreferences) => {
    const current = { ...next, video: { ...next.video, contextIrEnabled: readState().quickVideoContextIrEnabled ?? true } };
    setPrefs(current);
    savePromptPreferences(current);
  };

  const patch = (update: Partial<BatchGenerationSettings>) => {
    const applied = { ...update };
    const next = { ...value, ...update };
    const fields = Object.keys(update);
    if (image && fields.some(key => key.startsWith('image'))) {
      const imageParams = batchImageParameters(next, lockedImageAspect || next.imageAspect);
      Object.assign(applied, { imageAspect: lockedImageAspect || imageParams.aspect, imageQuality: imageParams.tier });
    }
    if (video && fields.some(key => key.startsWith('video'))) {
      const params = batchVideoParameters(firstLastFrames ? { ...next, videoRefMode: 'first_last_frame' } : next);
      Object.assign(applied, { videoAspect: params.aspect, videoResolution: params.resolution, videoDuration: params.duration });
      if (!firstLastFrames) applied.videoRefMode = params.mode;
    }
    onChange({ ...value, ...applied }, update);
    applyBatchSettings(applied, readState());
  };

  const imageParams = batchImageParameters(value, lockedImageAspect || value.imageAspect);
  const videoParams = batchVideoParameters(firstLastFrames ? { ...value, videoRefMode: 'first_last_frame' } : value);

  return (
    <div className="space-y-3">
      {image && (
        <fieldset className="space-y-3 rounded-2xl border border-slate-200/80 bg-slate-50/70 p-3.5 dark:border-white/10 dark:bg-white/[0.03]">
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <legend className="text-xs font-semibold text-slate-800 dark:text-slate-100">{t('resultTools.promptBatch.imageSettings')}</legend>
            <div className="w-full sm:w-72">
              <ConfiguredModelPicker
                ariaLabel={t('resultTools.promptBatch.imageModel')}
                modalityKind="image"
                options={imageModels}
                value={value.imageModel}
                disabled={disabled}
                onChange={(imageModel) => patch({ imageModel })}
              />
            </div>
          </div>
          <PromptBarImageTab
            compact
            aspect={lockedImageAspect || imageParams.aspect}
            resolution={imageResolutionLabel(imageParams.tier)}
            strength={value.imageInferenceStrength || prefs.image.inferenceStrength}
            quality={imageParams.quality ?? 'high'}
            allowedResolutions={imageParams.caps.resolutions}
            allowedQualities={imageParams.caps.qualities}
            allowedAspectRatios={lockedImageAspect ? [lockedImageAspect] : imageParams.caps.aspectRatios}
            strengthMode={imageParams.caps.strength}
            rewrite={imageParams.caps.rewrite}
            onAspect={(aspect) => {
              patch({ imageAspect: aspect });
              persistPrefs({ ...prefs, image: { ...prefs.image, aspect: aspect as PromptComposerPreferences['image']['aspect'] } });
            }}
            onResolution={(resolution: ImageResolutionOption) => {
              patch({ imageQuality: qualityForResolution(resolution) });
              persistPrefs({ ...prefs, image: { ...prefs.image, resolution } });
            }}
            onStrength={(strength: ImageInferenceStrength) => {
              patch({ imageInferenceStrength: strength });
              persistPrefs({ ...prefs, image: { ...prefs.image, inferenceStrength: strength } });
            }}
            onQuality={(quality: ImageQualityTier) => {
              patch({ imageQualityTier: quality });
              persistPrefs({ ...prefs, image: { ...prefs.image, quality } });
            }}
          />
        </fieldset>
      )}

      {video && (
        <fieldset className="space-y-3 rounded-2xl border border-slate-200/80 bg-slate-50/70 p-3.5 dark:border-white/10 dark:bg-white/[0.03]">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <legend className="text-xs font-semibold text-slate-800 dark:text-slate-100">{t('resultTools.promptBatch.videoSettings')}</legend>
            <div className="flex w-full flex-wrap items-center justify-end gap-2 sm:w-auto">
              {videoParams.audioSupported && <label className="inline-flex h-10 cursor-pointer items-center gap-1.5 rounded-xl border border-slate-200/90 bg-white/95 px-3 text-xs font-medium text-slate-700 shadow-2xs dark:border-white/10 dark:bg-[#1B1C20]/95 dark:text-slate-200">
                <input
                  aria-label={t('resultTools.promptBatch.audioLabel')}
                  type="checkbox"
                  disabled={disabled}
                  checked={value.videoGenerateAudio ?? false}
                  onChange={(event) => {
                    const generateAudio = event.target.checked;
                    patch({ videoGenerateAudio: generateAudio });
                    persistPrefs({ ...prefs, video: { ...prefs.video, generateAudio } });
                  }}
                  className="h-3.5 w-3.5 accent-slate-900 dark:accent-white"
                />
                {t('resultTools.promptBatch.audio')}
              </label>}
              <div className="min-w-[200px] flex-1 sm:w-64 sm:flex-initial">
                <ConfiguredModelPicker
                  ariaLabel={t('resultTools.promptBatch.videoModel')}
                  modalityKind="video"
                  options={videoModels}
                  value={value.videoModel}
                  disabled={disabled}
                  onChange={(videoModel) => patch({ videoModel })}
                />
              </div>
            </div>
          </div>
          <PromptBarVideoTab
            compact
            modelId={videoParams.model}
            baseUrl={videoParams.baseUrl}
            mode={videoParams.mode}
            aspect={videoParams.aspect}
            resolution={videoParams.resolution}
            duration={videoParams.duration}
            contextIrEnabled={value.videoContextIrEnabled ?? true}
            onContextIrEnabled={(videoContextIrEnabled) => patch({ videoContextIrEnabled })}
            onMode={firstLastFrames ? undefined : (videoRefMode) => patch({ videoRefMode })}
            onAspect={(videoAspect) => {
              patch({ videoAspect });
              persistPrefs({ ...prefs, video: { ...prefs.video, aspect: (videoAspect === 'adaptive' ? 'smart' : videoAspect) as VideoAspectOption } });
            }}
            onResolution={(videoResolution) => {
              const nextResolution = videoResolution as BatchGenerationSettings['videoResolution'];
              patch({ videoResolution: nextResolution });
              persistPrefs({ ...prefs, video: { ...prefs.video, resolution: nextResolution } });
            }}
            onDuration={(videoDuration) => {
              patch({ videoDuration });
              persistPrefs({ ...prefs, video: { ...prefs.video, durationMode: 'custom', customDurationSec: videoDuration } });
            }}
          />
        </fieldset>
      )}
    </div>
  );
}
