import { useState, useEffect, useRef } from 'react';
import { useAppStore } from '@client/store';
import { enrichAssistantModelDisplay, type AssistantModelDisplay } from '@client/features/assistant/model/assistantPresentation';
import { hasWorkflowModelConfiguration, availableLegacyAssistantModels, repairWorkflowModelsInStorage } from '@client/shared/models/modelPreferences';
import { upstreamModelId } from '@shared/domain/models/workflowModels';
import { canonicalModelId, DEFAULT_MULTIMODAL_MODEL_ID } from '@shared/domain/models/modelCatalog';
import { API_PROVIDERS_STORAGE_KEY, API_REMOVED_PROVIDERS_KEY, MODALITY_STORAGE_KEY_PREFIX, modalityPickerSelections, upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { isMultimodalModelAvailable } from '@shared/domain/models/modelAvailability';
import { isPlatformEnterpriseMode } from '@client/shared/models/platformCatalog';
import { isPlatformCloudRoute } from '@shared/domain/models/platformRelayCatalog';

interface UseAssistantModelsOptions {
  assistantModel: string;
  setAssistantModel: (model: string) => void;
}

export function useAssistantModels({
  assistantModel,
  setAssistantModel,
}: UseAssistantModelsOptions) {
  const [availableAssistantModels, setAvailableAssistantModels] = useState<AssistantModelDisplay[]>([]);
  const [showModelMenu, setShowModelMenu] = useState(false);
  const modelMenuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const loadCustomAssistantModels = () => {
      repairWorkflowModelsInStorage();

      const syncedChat = modalityPickerSelections('chat');
      let modelsList: AssistantModelDisplay[] = [];
      const multimodalFromSettings = availableLegacyAssistantModels();
      if (syncedChat) {
        modelsList = syncedChat.filter((model) => !model.modelId.startsWith('fal-vision-')).map((model) => ({
          id: model.entryId,
          modelId: model.modelId,
          name: model.name,
          shortName: model.name,
          provider: model.provider,
        }));
      } else if (multimodalFromSettings.length > 0 || hasWorkflowModelConfiguration()) {
        modelsList = multimodalFromSettings.map((m) =>
          enrichAssistantModelDisplay({
            id: m.id,
            name: m.name || m.id,
            shortName: m.shortName || m.name || m.id,
            badge: m.badge,
            provider: m.provider,
          })
        );
      }

      setAvailableAssistantModels(modelsList);

      const savedAssistantModel = useAppStore.getState().assistantModel;
      const retired = savedAssistantModel && !isMultimodalModelAvailable(upstreamModalityModelId('chat', savedAssistantModel));
      let resolvedModel = '';
      if (savedAssistantModel) {
        const cleanSaved = upstreamModelId(savedAssistantModel).toLowerCase().trim();
        const canonicalSaved = canonicalModelId(cleanSaved).toLowerCase();
        const matched = modelsList.find(m => m.id === savedAssistantModel) || modelsList.find((m) => {
          if (!isPlatformEnterpriseMode() && isPlatformCloudRoute(m.id) !== isPlatformCloudRoute(savedAssistantModel)) {
            return false;
          }
          const identity = m.modelId || m.id;
          const raw = identity.toLowerCase().trim();
          const clean = upstreamModelId(identity).toLowerCase().trim();
          const canonical = canonicalModelId(clean).toLowerCase();
          return (
            m.id.toLowerCase().trim() === savedAssistantModel.toLowerCase().trim() ||
            raw === savedAssistantModel.toLowerCase().trim() ||
            clean === cleanSaved ||
            canonical === canonicalSaved
          );
        });
        if (matched) {
          resolvedModel = matched.id;
        }
      }
      if (!resolvedModel && (!savedAssistantModel || retired || savedAssistantModel === DEFAULT_MULTIMODAL_MODEL_ID)) {
        resolvedModel = modelsList[0]?.id || '';
      }
      if (resolvedModel !== useAppStore.getState().assistantModel && (resolvedModel || retired || savedAssistantModel === DEFAULT_MULTIMODAL_MODEL_ID)) {
        setAssistantModel(resolvedModel);
      }
    };

    loadCustomAssistantModels();
    const onStorage = (event: StorageEvent) => {
      if (
        !event.key ||
        event.key.startsWith(MODALITY_STORAGE_KEY_PREFIX) ||
        [
          'custom_models',
          'beike_assistant_selected_model',
          'ai_assistant_model',
          'ai_multimodal_model',
          'ai_vision_model',
          API_PROVIDERS_STORAGE_KEY,
          API_REMOVED_PROVIDERS_KEY,
        ].includes(event.key)
      ) {
        loadCustomAssistantModels();
      }
    };
    window.addEventListener('models_updated', loadCustomAssistantModels);
    window.addEventListener('modality_models_updated', loadCustomAssistantModels);
    window.addEventListener('storage', onStorage);
    return () => {
      window.removeEventListener('models_updated', loadCustomAssistantModels);
      window.removeEventListener('modality_models_updated', loadCustomAssistantModels);
      window.removeEventListener('storage', onStorage);
    };
  }, [setAssistantModel]);

  // 全局点击空白处关闭模型下拉菜单
  useEffect(() => {
    const handleGlobalClick = (e: MouseEvent) => {
      const target = e.target as Node;
      if (showModelMenu && modelMenuRef.current && !modelMenuRef.current.contains(target)) {
        setShowModelMenu(false);
      }
    };
    document.addEventListener('mousedown', handleGlobalClick);
    return () => document.removeEventListener('mousedown', handleGlobalClick);
  }, [showModelMenu]);

  // 当前选中的模型对象
  const currentModelObj =
    availableAssistantModels.find((m) => m.id === assistantModel) ||
    { name: assistantModel, shortName: assistantModel };

  return {
    availableAssistantModels,
    currentModelObj,
    showModelMenu,
    setShowModelMenu,
    modelMenuRef,
  };
}
