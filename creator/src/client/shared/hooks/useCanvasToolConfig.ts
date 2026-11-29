import { useEffect, useState } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import { getModelCredentials } from '@client/shared/api/gatewayClient';
import { modalityPickerSelections, upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { getEnabledImageModelsFromSettings } from '@client/shared/models/modelPreferences';
import { getApprovedModel } from '@shared/domain/models/modelCatalog';
import {
  imageCapabilities,
  imageOutputResolution,
  imageOutputTier,
  resolveImageAspect,
  resolveImageOutputTier,
  type ImageCapabilityResolution,
} from '@shared/domain/media/imageCapabilities';
import { ALL_IMAGE_RATIO_ITEMS, IMAGE_RATIO_ITEMS } from '../prompt-bar/promptBarConstants';
import { subscribeModelSettings } from '../prompt-bar/hooks/usePromptBarWorkflowModels';

function readLightboxImageModels() {
  const synced = modalityPickerSelections('image');
  if (synced) return synced
    .filter(model => getApprovedModel(model.modelId)?.supportEdits !== false)
    .map(model => ({ ...model, id: model.entryId }));
  return getEnabledImageModelsFromSettings()
    .filter(model => model.supportEdits)
    .map(model => ({ id: model.id, modelId: model.id, name: model.shortName || model.name }));
}

export function useLightboxImageModels() {
  const [models, setModels] = useState(readLightboxImageModels);
  useEffect(() => {
    const reload = () => setModels(readLightboxImageModels());
    reload();
    return subscribeModelSettings(reload);
  }, []);
  return models;
}

export function resolveLightboxImageParameters(selection: string, aspect: string, resolution: ImageCapabilityResolution) {
  const { protocol, baseUrl } = getModelCredentials(selection);
  const caps = imageCapabilities(upstreamModalityModelId('image', selection), protocol, baseUrl);
  const ratios = caps.aspectRatios
    ? ALL_IMAGE_RATIO_ITEMS.filter(item => caps.aspectRatios?.includes(item.id))
    : IMAGE_RATIO_ITEMS;
  const tier = resolveImageOutputTier(imageOutputTier(resolution), caps);
  const normalizedAspect = resolveImageAspect(aspect, { ...caps, aspectRatios: ratios.map(item => item.id) });
  return { ratios, resolutions: caps.resolutions, aspect: normalizedAspect, resolution: imageOutputResolution(tier), tier };
}

export function useCanvasToolConfig() {
  const promptBar = usePromptBarBindings();
  const { quickModel, quickQuality, quickAspectId, setQuickModel, setQuickQuality, setQuickAspectId } = promptBar.useSelection(useShallow(state => ({
    quickModel: state.quickModel, quickQuality: state.quickQuality, quickAspectId: state.quickAspectId,
    setQuickModel: state.setQuickModel, setQuickQuality: state.setQuickQuality, setQuickAspectId: state.setQuickAspectId,
  })));
  const availableImageModels = useLightboxImageModels();
  const selected = availableImageModels.find(model => model.id === quickModel)
    ?? availableImageModels.find(model => model.modelId === quickModel)
    ?? availableImageModels[0];
  const selectedModelId = selected?.id || '';
  const params = resolveLightboxImageParameters(selectedModelId, quickAspectId || 'smart', imageOutputResolution(quickQuality || 'medium'));
  return {
    availableImageModels, selectedModelId, selectedQuality: params.resolution, selectedAspectId: params.aspect,
    handleSelectModel(id: string) {
      setQuickModel(id);
      try { localStorage.setItem('ai_image_gen_model', id); } catch { /* optional preference */ }
    },
    handleSelectQuality(quality: ImageCapabilityResolution) { setQuickQuality(imageOutputTier(quality)); },
    handleSelectAspect: setQuickAspectId,
  };
}
