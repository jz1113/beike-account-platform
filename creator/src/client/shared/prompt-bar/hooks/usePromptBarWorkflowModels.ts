import { useEffect, useState, useCallback } from 'react';
import { compareModelDisplayOrder } from '@shared/domain/models/modelCatalog';
import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import { API_PROVIDERS_STORAGE_KEY, API_REMOVED_PROVIDERS_KEY, DISMISSED_DEFAULTS_KEY_PREFIX, MODALITY_STORAGE_KEY_PREFIX, modalityPickerSelections, type ModalityStorageKind } from '@client/shared/models/modalityPreferences';
import { isPlatformEnterpriseMode } from '@client/shared/models/platformCatalog';
import { isPlatformCloudRoute } from '@shared/domain/models/platformRelayCatalog';
import { getEnabledAudioModelsFromSettings, getEnabledImageModelsFromSettings, getEnabledVideoModelsFromSettings, availableLegacyAssistantModels, readWorkflowModelsFromStorage, repairWorkflowModelsInStorage } from '@client/shared/models/modelPreferences';

function compareOptions(a: { id: string; upstreamId?: string }, b: { id: string; upstreamId?: string }) {
  return compareModelDisplayOrder(a.upstreamId || a.id, b.upstreamId || b.id);
}

export interface PreferenceModelItem {
  id: string;
  name: string;
  desc: string;
  isSmart?: boolean;
  isDiamond?: boolean;
  isNew?: boolean;
  tag?: string;
  badge?: string;
  provider?: string;
  isThinking?: boolean;
  supportedAspectRatios?: string[];
  supportedResolutions?: string[];
  supportedDurations?: number[];
  /** 分组和凭证还原用的上游模型 ID。与 id 不同时，id 是渠道条目。 */
  upstreamId?: string;
}

function modalityPreferenceModels(kind: ModalityStorageKind, fallbackDesc: string): PreferenceModelItem[] | null {
  const options = modalityPickerSelections(kind);
  if (!options) return null;
  return options.map((option) => ({
    id: option.entryId,
    name: option.name,
    desc: option.description || fallbackDesc,
    ...(option.badge ? { badge: option.badge } : {}),
    provider: option.provider,
    upstreamId: option.modelId,
  }));
}

export function matchesStoredModel(model: { id: string; upstreamId?: string; modelId?: string }, selected: string) {
  if (!isPlatformEnterpriseMode() && isPlatformCloudRoute(model.id) !== isPlatformCloudRoute(selected)) return false;
  return model.id === selected || model.upstreamId === selected || model.modelId === selected;
}

function toPreferenceModel(
  model: {
    id: string;
    name?: string;
    shortName?: string;
    description?: string;
    desc?: string;
    badge?: string;
    provider?: string;
    isThinking?: boolean;
    supportedDurations?: number[];
    supportedResolutions?: string[];
    supportedAspectRatios?: string[];
  },
  fallbackDesc: string,
): PreferenceModelItem {
  return {
    id: model.id,
    name: model.shortName || model.name || model.id,
    desc: model.description || model.desc || fallbackDesc,
    badge: model.badge,
    provider: model.provider,
    isThinking: Boolean(model.isThinking),
    supportedAspectRatios: model.supportedAspectRatios,
    supportedResolutions: model.supportedResolutions,
    supportedDurations: model.supportedDurations,
  };
}

const MODEL_SETTINGS_KEYS = new Set([
  'custom_models', 'ai_image_gen_model', 'ai_video_gen_model', 'ai_audio_gen_model', 'beike_assistant_selected_model',
  API_PROVIDERS_STORAGE_KEY, API_REMOVED_PROVIDERS_KEY,
]);

export function subscribeModelSettings(reload: () => void) {
  const handleStorage = (event: StorageEvent) => {
    const key = event.key;
    if (!key || MODEL_SETTINGS_KEYS.has(key) || key.startsWith(MODALITY_STORAGE_KEY_PREFIX) || key.startsWith(DISMISSED_DEFAULTS_KEY_PREFIX)) reload();
  };
  window.addEventListener('models_updated', reload);
  window.addEventListener('modality_models_updated', reload);
  window.addEventListener('storage', handleStorage);
  return () => {
    window.removeEventListener('models_updated', reload);
    window.removeEventListener('modality_models_updated', reload);
    window.removeEventListener('storage', handleStorage);
  };
}

export function usePreferenceModels() {
  const [ready, setReady] = useState(false);
  const [videoModels, setVideoModels] = useState<PreferenceModelItem[]>([]);
  const [imageModels, setImageModels] = useState<PreferenceModelItem[]>([]);
  const [audioModels, setAudioModels] = useState<PreferenceModelItem[]>([]);
  const [multimodalModels, setMultimodalModels] = useState<PreferenceModelItem[]>([]);

  const reload = useCallback(() => {
    repairWorkflowModelsInStorage();
    const all = readWorkflowModelsFromStorage();

    setVideoModels(modalityPreferenceModels('video', '已同步的视频模型')
      ?? getEnabledVideoModelsFromSettings(all).sort(compareOptions).map((model) => toPreferenceModel(model, '已同步的视频模型')));
    setImageModels(modalityPreferenceModels('image', '已同步的图片模型')
      ?? getEnabledImageModelsFromSettings(all).sort(compareOptions).map((model) => toPreferenceModel({
        ...model,
        supportedResolutions: ['1K', '2K', '4K'],
      }, '已同步的图片模型')));
    setAudioModels(modalityPreferenceModels('voice', '已同步的音频模型')
      ?? getEnabledAudioModelsFromSettings(all).map((model) => toPreferenceModel(model, '已同步的音频模型')));
    setMultimodalModels(modalityPreferenceModels('chat', '已同步的对话模型')
      ?? availableLegacyAssistantModels().sort(compareOptions).map((model) => toPreferenceModel(
        model,
        model.isThinking ? '深度思考模型' : '已同步的对话模型',
      )));
    setReady(true);
  }, []);

  useEffect(() => {
    reload();
    return subscribeModelSettings(reload);
  }, [reload]);

  return { ready, videoModels, imageModels, audioModels, multimodalModels, reload };
}

export function usePromptBarWorkflowModels(
  setQuickModel?: (id: string) => void,
  setQuickVideoModel?: (id: string) => void,
  setQuickAudioModel?: (id: string) => void,
) {
  const promptBar = usePromptBarBindings();
  const [availableImageModels, setAvailableImageModels] = useState<Array<PreferenceModelItem | ReturnType<typeof getEnabledImageModelsFromSettings>[number]>>([]);
  const [availableVideoModels, setAvailableVideoModels] = useState<Array<PreferenceModelItem | ReturnType<typeof getEnabledVideoModelsFromSettings>[number]>>([]);
  const [availableAudioModels, setAvailableAudioModels] = useState<Array<PreferenceModelItem | ReturnType<typeof getEnabledAudioModelsFromSettings>[number]>>([]);
  const [availableMultimodalModels, setAvailableMultimodalModels] = useState<Array<PreferenceModelItem | ReturnType<typeof availableLegacyAssistantModels>[number]>>([]);

  useEffect(() => {
    const loadCustomModels = () => {
      const all = readWorkflowModelsFromStorage();
      const syncedImage = modalityPreferenceModels('image', '已同步的图片模型');
      const syncedVideo = modalityPreferenceModels('video', '已同步的视频模型');
      const syncedAudio = modalityPreferenceModels('voice', '已同步的音频模型');
      const syncedMultimodal = modalityPreferenceModels('chat', '已同步的对话模型');
      const customImage = syncedImage ?? getEnabledImageModelsFromSettings(all);
      const customVideo = syncedVideo ?? getEnabledVideoModelsFromSettings(all);
      const customAudio = syncedAudio ?? getEnabledAudioModelsFromSettings(all);
      const customMultimodal = syncedMultimodal ?? availableLegacyAssistantModels();

      setAvailableImageModels(customImage.toSorted(compareOptions));
      if (setQuickModel) {
        if (!customImage.length) setQuickModel('');
        if (customImage.length > 0) {
          const activeModel = promptBar.readState().quickModel;
          const activeMatched = activeModel ? customImage.find((m) => matchesStoredModel(m, activeModel)) : undefined;
          if (activeMatched) {
            if (isPlatformEnterpriseMode() && activeMatched.id !== activeModel) {
              setQuickModel(activeMatched.id as string);
            }
          } else {
            const savedImg = localStorage.getItem('ai_image_gen_model');
            const savedMatched = savedImg ? customImage.find((m) => matchesStoredModel(m, savedImg)) : undefined;
            if (savedMatched) {
              setQuickModel(savedMatched.id as string);
            } else {
              setQuickModel(customImage[0].id as string);
            }
          }
        }
      }

      setAvailableVideoModels(customVideo.toSorted(compareOptions));
      if (setQuickVideoModel) {
        if (!customVideo.length) setQuickVideoModel('');
        if (customVideo.length > 0) {
          const activeVid = promptBar.readState().quickVideoModel;
          const activeMatched = activeVid ? customVideo.find((m) => matchesStoredModel(m, activeVid)) : undefined;
          if (activeMatched) {
            if (isPlatformEnterpriseMode() && activeMatched.id !== activeVid) {
              setQuickVideoModel(activeMatched.id as string);
            }
          } else {
            const savedVid = localStorage.getItem('ai_video_gen_model');
            const savedMatched = savedVid ? customVideo.find((m) => matchesStoredModel(m, savedVid)) : undefined;
            if (savedMatched) {
              setQuickVideoModel(savedMatched.id as string);
            } else {
              setQuickVideoModel(customVideo[0].id as string);
            }
          }
        }
      }

      setAvailableAudioModels(customAudio);
      if (setQuickAudioModel) {
        if (!customAudio.length) setQuickAudioModel('');
        else {
          const activeAudio = promptBar.readState().quickAudioModel;
          const activeMatched = customAudio.find((model) => matchesStoredModel(model, activeAudio));
          if (!activeMatched) {
            const savedAudio = localStorage.getItem('ai_audio_gen_model');
            const savedMatched = savedAudio ? customAudio.find((model) => matchesStoredModel(model, savedAudio)) : undefined;
            setQuickAudioModel(savedMatched ? savedMatched.id : customAudio[0].id);
          } else if (isPlatformEnterpriseMode() && activeMatched.id !== activeAudio) {
            setQuickAudioModel(activeMatched.id);
          }
        }
      }

      setAvailableMultimodalModels(customMultimodal.toSorted(compareOptions));
    };

    loadCustomModels();
    return subscribeModelSettings(loadCustomModels);
  }, [setQuickModel, setQuickVideoModel, setQuickAudioModel, promptBar]);

  return { availableImageModels, availableVideoModels, availableAudioModels, availableMultimodalModels };
}
