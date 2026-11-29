import { t } from '@client/shared/i18n';
import { deepSeekRouteId } from '@shared/domain/models/deepseek';
import { useState, useEffect, useRef } from 'react';
import { gatewayModelToWorkflowModel, workflowModelRouteId } from '@shared/domain/models/workflowModels';
import { repairWorkflowModelsInStorage, repairWorkflowModelsForSettings } from '@client/shared/models/modelPreferences';
import {
  loadCustomModels,
  persistCustomModels,
  sortMultimodalModelsByPrice,
  type WorkflowModel,
} from "../application/modelManagement";
import { listSelectableModels } from '@shared/domain/models/modelCatalog';

const DEFAULT_PRESET_MODELS: WorkflowModel[] = sortMultimodalModelsByPrice(listSelectableModels().filter(model => model.adapter !== 'fal-omni').map((m) => ({
  id: m.id,
  channel: 'comfly',
  name: m.name,
  shortName: m.shortName,
  badge: m.badge,
  desc: m.description,
  isMultimodal: m.capability === 'multimodal',
  isVision: m.capability === 'multimodal',
  isImage: m.capability === 'image',
  isVideo: m.capability === 'video',
  isAssistant: m.capability === 'multimodal',
  isDistill: m.capability === 'multimodal',
  isThinking: Boolean(m.isThinking),
  isCustom: false,
})));

interface UseCustomModelsOptions {
  isOpen: boolean;
  showToast: (msg: string) => void;
}

export function useCustomModels({
  isOpen,
  showToast,
}: UseCustomModelsOptions) {
  const [customModels, setModelsState] = useState<WorkflowModel[]>([]);
  const modelsRef = useRef(customModels);

  // 安全触发模型更新事件通知
  const notifyModelsUpdated = () => {
    if (typeof window !== 'undefined') {
      setTimeout(() => {
        window.dispatchEvent(new Event('models_updated'));
      }, 0);
    }
  };

  // 初始化加载模型：损坏数据备份后保留内存中的旧值，绝不覆盖写成 []
  useEffect(() => {
    if (typeof window !== 'undefined' && isOpen) {
      repairWorkflowModelsInStorage();
      const loaded = loadCustomModels(modelsRef.current);
      const models = loaded.models;
      const needsGpt6Migration = !loaded.invalid && !localStorage.getItem('gpt6_multimodal_models_added_v1');
      const gpt6Models = needsGpt6Migration
        ? DEFAULT_PRESET_MODELS.filter(model => ['gpt-6-luna', 'gpt-6-sol'].includes(model.id) && !models.some(existing => workflowModelRouteId(existing) === model.id))
        : [];
      const needsGrok47Migration = !loaded.invalid && !localStorage.getItem('grok47_multimodal_model_added_v1');
      const grok47Model = needsGrok47Migration
        ? DEFAULT_PRESET_MODELS.find(model => model.id === 'grok-4.7' && ![...models, ...gpt6Models].some(existing => workflowModelRouteId(existing) === model.id))
        : undefined;
      const renamed = [...models, ...gpt6Models, ...(grok47Model ? [grok47Model] : [])];
      const migrateDeepSeek = !loaded.invalid && !!localStorage.getItem('deepseek_api_key') && !localStorage.getItem('deepseek_shared_models_v1');
      if (migrateDeepSeek && !renamed.some(model => workflowModelRouteId(model) === deepSeekRouteId('deepseek-flash'))) renamed.push(gatewayModelToWorkflowModel({ id: 'deepseek-flash', name: 'DeepSeek Flash', shortName: 'DeepSeek Flash' }, 'deepseek') as WorkflowModel);
      const normalized = repairWorkflowModelsForSettings(renamed);
      modelsRef.current = normalized;
      setModelsState(normalized);
      if (!loaded.invalid && persistCustomModels(normalized)) {
        if (migrateDeepSeek) { localStorage.setItem('deepseek_shared_models_v1', 'true'); notifyModelsUpdated(); }
        if (needsGpt6Migration) localStorage.setItem('gpt6_multimodal_models_added_v1', 'true');
        if (needsGrok47Migration) localStorage.setItem('grok47_multimodal_model_added_v1', 'true');
      }
      if (loaded.invalid) {
        showToast(loaded.recoveredFromBackup ? '自定义模型配置已损坏，已从备份恢复' : '自定义模型配置已损坏，已保留当前列表并备份原数据');
      }
    }
  }, [isOpen, showToast]);

  const commitModels = (updated: WorkflowModel[]): boolean => {
    const normalized = repairWorkflowModelsForSettings(updated);
    if (JSON.stringify(normalized) === JSON.stringify(modelsRef.current)) return true;
    if (!persistCustomModels(normalized)) {
      showToast(t('settings.manualModel.storageFailed'));
      return false;
    }
    modelsRef.current = normalized;
    setModelsState(normalized);
    notifyModelsUpdated();
    return true;
  };

  const handleAddCustomModel = (modelObj: WorkflowModel): boolean => {
    const model = repairWorkflowModelsForSettings([modelObj])[0];
    if (!model || modelsRef.current.some(item => workflowModelRouteId(item).toLowerCase() === workflowModelRouteId(model).toLowerCase())) return false;
    if (!commitModels([model, ...modelsRef.current])) return false;
    showToast(t('settings.manualModel.added', { name: modelObj.name }));
    return true;
  };

  const reloadStoredModels = () => {
    const loaded = loadCustomModels(modelsRef.current);
    modelsRef.current = loaded.models;
    setModelsState(loaded.models);
  };

  return { customModels, reloadStoredModels, handleAddCustomModel };
}
