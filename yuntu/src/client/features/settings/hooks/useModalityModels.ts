import { t } from '@client/shared/i18n';
import { isModelAvailableForModality } from '@shared/domain/models/modelAvailability';
import { imageModelSupportsChannel } from '@shared/domain/media/imageCapabilities';
import { loadStoredProviders } from '../api/providerPreferences';
import { useCallback,useEffect,useRef,useState } from 'react';
import {
type ModalityGlobalConfig,
type ModalityKind,
type ModalityModelItem,
appendConfiguredModalityModel,
loadStoredModalityGlobalConfig,
loadStoredModalityModels,
markModalityGlobalConfigManualOverride,
modalityHasWorkflowPool,
notifyWorkflowModels,
registerWorkflowDefault,
saveStoredModalityGlobalConfig,
saveStoredModalityModels,
withLinkedCustomName,
writeModalityDefaultKey,
} from "../application/modalityModelStorage";
import { PROVIDER_CREDENTIALS_CHANGED_EVENT } from "../application/providerCredentialSync";

export function useModalityModels(kind: ModalityKind, showToast: (msg: string) => void) {
  // 1. 全局配置
  const [globalConfig, setGlobalConfig] = useState<ModalityGlobalConfig>(() => loadStoredModalityGlobalConfig());

  // 2. 当前模态模型列表
  const [models, setModels] = useState<ModalityModelItem[]>(() => loadStoredModalityModels(kind));

  const registerTimer = useRef<number | null>(null);

  const publishDefault = useCallback((model: Pick<ModalityModelItem, 'modelId' | 'name' | 'channelId'>, registerNow: boolean) => {
    const storedId = writeModalityDefaultKey(kind, model.modelId);
    if (!storedId || !modalityHasWorkflowPool(kind)) return;
    const run = () => {
      registerWorkflowDefault(kind, { modelId: storedId, name: model.name, channelId: model.channelId });
      notifyWorkflowModels(kind);
    };
    if (registerTimer.current !== null) window.clearTimeout(registerTimer.current);
    registerTimer.current = null;
    if (registerNow) {
      run();
      return;
    }
    registerTimer.current = window.setTimeout(() => {
      registerTimer.current = null;
      run();
    }, 400);
  }, [kind]);

  useEffect(() => () => {
    if (registerTimer.current !== null) window.clearTimeout(registerTimer.current);
  }, []);

  useEffect(() => setModels(loadStoredModalityModels(kind)), [kind]);

  useEffect(() => {
    const refresh = () => {
      setGlobalConfig(loadStoredModalityGlobalConfig());
      setModels(loadStoredModalityModels(kind));
    };
    window.addEventListener(PROVIDER_CREDENTIALS_CHANGED_EVENT, refresh);
    return () => window.removeEventListener(PROVIDER_CREDENTIALS_CHANGED_EVENT, refresh);
  }, [kind]);

  // 全局配置持久化
  const updateGlobalConfig = useCallback((updates: Partial<ModalityGlobalConfig>) => {
    if (updates.baseUrl !== undefined || updates.apiKey !== undefined) {
      markModalityGlobalConfigManualOverride();
    }
    setGlobalConfig(prev => {
      const next = { ...prev, ...updates };
      saveStoredModalityGlobalConfig(next);
      return next;
    });
  }, []);

  // 保存全局配置并写入历史记录
  const saveGlobalConfig = useCallback(() => {
    markModalityGlobalConfigManualOverride();
    const baseUrl = globalConfig.baseUrl.trim();
    const apiKey = globalConfig.apiKey.trim();
    const next: ModalityGlobalConfig = {
      baseUrl,
      apiKey,
      baseUrlHistory: baseUrl ? Array.from(new Set([baseUrl, ...globalConfig.baseUrlHistory])) : globalConfig.baseUrlHistory,
      apiKeyHistory: apiKey ? Array.from(new Set([apiKey, ...globalConfig.apiKeyHistory])) : globalConfig.apiKeyHistory,
    };
    saveStoredModalityGlobalConfig(next);
    setGlobalConfig(next);
    notifyWorkflowModels(kind);
    showToast(t('settings.modality.notices.savedGlobals'));
  }, [globalConfig, kind, showToast]);

  // 从下拉中选择 Base URL
  const selectBaseUrl = useCallback((url: string) => {
    markModalityGlobalConfigManualOverride();
    const next: ModalityGlobalConfig = {
      ...globalConfig,
      baseUrl: url,
      baseUrlHistory: Array.from(new Set([url, ...globalConfig.baseUrlHistory])),
    };
    saveStoredModalityGlobalConfig(next);
    setGlobalConfig(next);
    notifyWorkflowModels(kind);
    showToast(t('settings.modality.notices.changedUrl', { url }));
  }, [globalConfig, kind, showToast]);

  // 从历史记录中删除 Base URL
  const removeBaseUrlFromHistory = useCallback((urlToDelete: string) => {
    setGlobalConfig(prev => {
      const next: ModalityGlobalConfig = {
        ...prev,
        baseUrlHistory: prev.baseUrlHistory.filter(u => u !== urlToDelete),
      };
      saveStoredModalityGlobalConfig(next);
      return next;
    });
  }, []);

  // 从下拉中选择 API Key
  const selectApiKey = useCallback((key: string) => {
    markModalityGlobalConfigManualOverride();
    setGlobalConfig(prev => {
      const next: ModalityGlobalConfig = {
        ...prev,
        apiKey: key,
        apiKeyHistory: Array.from(new Set([key, ...prev.apiKeyHistory])),
      };
      saveStoredModalityGlobalConfig(next);
      return next;
    });
    showToast(t('settings.modality.notices.changedKey'));
  }, [showToast]);

  // 从历史记录中删除 API Key
  const removeApiKeyFromHistory = useCallback((keyToDelete: string) => {
    setGlobalConfig(prev => {
      const next: ModalityGlobalConfig = {
        ...prev,
        apiKeyHistory: prev.apiKeyHistory.filter(k => k !== keyToDelete),
      };
      saveStoredModalityGlobalConfig(next);
      return next;
    });
  }, []);

  // 模型更新与持久化
  const updateModel = useCallback((modelId: string, updates: Partial<ModalityModelItem>) => {
    if (updates.modelId && !isModelAvailableForModality(kind, updates.modelId)) {
      showToast(t('settings.modality.notices.modelRetired'));
      return false;
    }
    const changedDefaults: ModalityModelItem[] = [];
    setModels(prev => {
      const current = prev.find(m => m.id === modelId);
      if (!current) return prev;
      const linked = withLinkedCustomName(current, updates);
      const nextModel = { ...current, ...linked };
      if (nextModel.isDefault && linked.modelId !== undefined && linked.modelId !== current.modelId) {
        changedDefaults.push(nextModel);
      }
      const next = prev.map(m => m.id === modelId ? nextModel : m);
      saveStoredModalityModels(kind, next);
      notifyWorkflowModels(kind);
      return next;
    });
    const changedDefault = changedDefaults[0];
    if (changedDefault) publishDefault(changedDefault, false);
    return true;
  }, [kind, publishDefault, showToast]);

  // 设为当前默认
  const setModelAsDefault = useCallback((targetModel: ModalityModelItem) => {
    const modelId = targetModel.modelId.trim();
    if (!modelId) {
      showToast(t('settings.modality.notices.modelIdRequired'));
      return;
    }
    setModels(prev => {
      const next = prev.map(m => ({ ...m, isDefault: m.id === targetModel.id }));
      saveStoredModalityModels(kind, next);
      return next;
    });
    publishDefault(targetModel, true);
    showToast(t('settings.modality.notices.setDefaultNotice', { name: targetModel.name, id: modelId, kind: t(`settings.nav.${kind}`) }));
  }, [kind, publishDefault, showToast]);

  // 官方种子和自定义模型都可移除。
  const removeModel = useCallback((modelId: string) => {
    let fallbackDefault: ModalityModelItem | undefined;
    setModels(prev => {
      const target = prev.find(m => m.id === modelId);
      if (!target) return prev;
      let next = prev.filter(m => m.id !== modelId);
      // 如果删除的是默认模型，平滑指定下一个有效模型为默认
      if (target.isDefault && next.length > 0) {
        const available = next.filter(model => isModelAvailableForModality(kind, model.modelId));
        fallbackDefault = available.find(m => !m.isCustom) || available[0];
        next = next.map(m => ({ ...m, isDefault: m.id === fallbackDefault?.id }));
      }
      saveStoredModalityModels(kind, next);
      notifyWorkflowModels(kind);
      return next;
    });
    if (fallbackDefault) {
      publishDefault(fallbackDefault, true);
    }
    showToast(t('settings.modality.notices.removedModel'));
  }, [kind, publishDefault, showToast]);

  const addCustomModel = (modelId: string, name: string, channelId: string, channelName: string): boolean => {
    if (!isModelAvailableForModality(kind, modelId)) {
      showToast(t('settings.modality.notices.modelRetired'));
      return false;
    }
    if (kind === 'image') {
      const provider = channelId ? loadStoredProviders().find(item => item.id === channelId) : undefined;
      if (!imageModelSupportsChannel(modelId, provider?.baseUrl || globalConfig.baseUrl, provider?.providerType)) {
        showToast(t('serviceErrors.imageChannelMismatch'));
        return false;
      }
    }
    const next = appendConfiguredModalityModel(models, kind, { modelId, name, channelId, channelName });
    if (next === models) {
      showToast(t('settings.modality.notices.duplicateModel'));
      return false;
    }
    saveStoredModalityModels(kind, next);
    setModels(next);
    notifyWorkflowModels(kind);
    showToast(t('settings.modality.notices.addedModel', { name: name.trim() || modelId }));
    return true;
  };

  return {
    globalConfig,
    updateGlobalConfig,
    saveGlobalConfig,
    selectBaseUrl,
    removeBaseUrlFromHistory,
    selectApiKey,
    removeApiKeyFromHistory,
    models,
    updateModel,
    setModelAsDefault,
    removeModel,
    addCustomModel,
  };
}
