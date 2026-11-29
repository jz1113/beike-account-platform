import { browserStorage } from '@client/shared/config/runtime';
import { getGatewayClientOverrides, getModelCredentials } from '@client/shared/api/gatewayClient';
import * as rules from '@shared/domain/models/workflowModels';
import { repairWorkflowModelList, openAIModelRouteId, isOpenAIModelRouteId, upstreamModelId, type WorkflowCapability } from '@shared/domain/models/workflowModels';
import { parseWorkflowModelList, isValidWorkflowModelList } from '@shared/domain/models/workflowModelStorage';
import { DEFAULT_MULTIMODAL_MODEL_ID, DEFAULT_ASSISTANT_MODEL_ID, isApprovedModel } from '@shared/domain/models/modelCatalog';
import { isRetiredModel } from '@shared/domain/model-registry/modelRegistry';
import { listPickerProvidersForModality, readStoredApiProviders, resolveConfiguredModalitySelection, upstreamModalityModelId } from './modalityPreferences';
import { imageModelSupportsChannel } from '@shared/domain/media/imageCapabilities';
import { isModelAvailableForModality, isMultimodalModelAvailable } from '@shared/domain/models/modelAvailability';
import { resolveEnabledModelId, type WorkflowDefaults } from '@shared/domain/models/workflowModelDefaults';
import type { BrowserStorage } from '@client/shared/config/runtime';


/** 启动时修复 localStorage 中误标的能力标签（无需用户重新添加模型） */
export function repairWorkflowModelsInStorage(): WorkflowCapability[] {
  const raw = readWorkflowModelsFromStorage();
  if (raw.length === 0) return raw;

  const storage = browserStorage();
  try {
    const saved = storage?.getItem('custom_models');
    if (saved && !isValidWorkflowModelList(JSON.parse(saved))) return repairWorkflowModelList(raw);
  } catch { return repairWorkflowModelList(raw); }
  const migrateLegacyOpenAI = storage?.getItem('openai_responses_enabled') === 'true'
    && storage.getItem('openai_channel_split_v1') !== 'true';
  const legacySelectedIds = new Set(
    ['ai_multimodal_model', 'ai_vision_model']
      .map(key => storage?.getItem(key))
      .filter((id): id is string => Boolean(id))
  );
  const legacyOpenAIModels = migrateLegacyOpenAI
    ? raw.filter(item => legacySelectedIds.has(item.id)
        && /^gpt-(?:5\.6|6)(?:-|$)/i.test(item.id)
        && isApprovedModel(item.id, 'multimodal'))
      .map(item => ({ ...item, channel: 'openai' as const, routeId: openAIModelRouteId(item.id) }))
    : [];
  const source = [...raw, ...legacyOpenAIModels];

  const repaired = repairWorkflowModelList(source);

  const changed = JSON.stringify(raw) !== JSON.stringify(repaired);
  let persisted = true;
  if (changed) {
    try {
      storage?.setItem('custom_models', JSON.stringify(repaired));
    } catch {
      persisted = false;
    }
  }
  if (migrateLegacyOpenAI && storage && persisted) {
    try {
      for (const key of ['ai_multimodal_model', 'ai_vision_model']) {
        const selected = storage.getItem(key);
        if (selected && legacyOpenAIModels.some(model => model.id === selected)) {
          storage.setItem(key, openAIModelRouteId(selected));
        }
      }
      storage.setItem('openai_channel_split_v1', 'true');
    } catch {
      /* Keep the migration retryable if storage rejects the marker. */
    }
  }
  return repaired;
}


/** An explicit empty list is a configured pool, not a request to restore built-ins. */
export function hasWorkflowModelConfiguration(): boolean {
  try {
    const raw = browserStorage()?.getItem('custom_models');
    return raw !== null && raw !== undefined;
  } catch { return false; }
}


export function readWorkflowModelsFromStorage(): WorkflowCapability[] {
  try {
    const raw = browserStorage()?.getItem('custom_models');
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return parseWorkflowModelList(parsed).filter(item => !isRetiredModel(item.id));
  } catch {
    return [];
  }
}


/** 读取全局默认多模态模型（设置 / 助手 / 提示词工作室共用） */
export function getStoredMultimodalModelId(fallback = DEFAULT_MULTIMODAL_MODEL_ID): string {
  const storage = browserStorage();
  if (!storage) return fallback;
  return storage.getItem('ai_multimodal_model') || storage.getItem('ai_vision_model') || storage.getItem('ai_assistant_model') || fallback;
}


/** 写入全局默认多模态模型，同步全部 legacy key */
export function setStoredMultimodalModelId(id: string): boolean {
  const storage = browserStorage();
  if (!storage) return false;
  try {
    const keys = ['ai_multimodal_model', 'ai_vision_model', ...(id && !isOpenAIModelRouteId(id) ? ['ai_assistant_model'] : [])];
    const previous = keys.map(key => [key, storage.getItem(key)] as const);
    try {
      for (const key of keys) { if (id) storage.setItem(key, id); else storage.removeItem(key); }
    } catch (error) {
      for (const [key, value] of previous) { try { if (value === null) storage.removeItem(key); else storage.setItem(key, value); } catch {} }
      throw error;
    }
    return true;
  } catch { return false; }
}


/** 若当前存储的是生图/无效模型，自动回退到首个可用多模态模型 */
export function resolveStoredMultimodalModelId(enabledModels?: WorkflowCapability[], fallback = DEFAULT_MULTIMODAL_MODEL_ID): string {
  const list = enabledModels ?? getEnabledMultimodalModelsFromSettings();
  const stored = getStoredMultimodalModelId(fallback);
  if (list.some((m) => m.id === stored)) return stored;
  if (list.length > 0) { setStoredMultimodalModelId(list[0].id); return list[0].id; }
  setStoredMultimodalModelId('');
  return '';
}


export function availableLegacyAssistantModels(): WorkflowCapability[] {
  const providers = readStoredApiProviders();
  return getEnabledMultimodalModelsFromSettings(readWorkflowModelsFromStorage(), 'assistant').filter(model => {
    const provider = providers.find(item => item.id === (model.providerId || model.channel));
    return provider ? provider.enabled !== false : !model.providerId;
  });
}


/** Re-read storage so a pending upload cannot dispatch to a removed or disabled route. */
export function resolveAssistantModelSelection(selection: string, expectedModel?: string): string | null {
  if (!isMultimodalModelAvailable(upstreamModalityModelId('chat', selection))) return null;
  const configured = resolveConfiguredModalitySelection('chat', selection, expectedModel);
  if (configured !== undefined) return configured;
  if (expectedModel && upstreamModelId(selection) !== expectedModel) return null;
  return availableLegacyAssistantModels().find(model => model.id === selection)?.id ?? null;
}


export function isAssistantModelAvailable(selection: string): boolean {
  return resolveAssistantModelSelection(selection) !== null;
}
export function repairWorkflowModelsForSettings(value?: unknown) {
  return rules.repairWorkflowModelsForSettings(value === undefined ? repairWorkflowModelsInStorage() : value);
}
export function getEnabledImageModelsFromSettings(models?: WorkflowCapability[]) {
  const providers = listPickerProvidersForModality('image');
  const defaultBase = getGatewayClientOverrides().customBaseUrl;
  return rules.getEnabledImageModelsFromSettings(models ?? repairWorkflowModelsInStorage()).flatMap(model => {
    if (!isModelAvailableForModality('image', model.id)) return [];
    const route = getModelCredentials(model.id);
    if (!imageModelSupportsChannel(model.id, route.baseUrl || defaultBase, route.protocol)) return [];
    const provider = providers.find(item => item.id === route.channelId);
    return [provider ? { ...model, provider: provider.label } : model];
  });
}
export function getEnabledVideoModelsFromSettings(models?: WorkflowCapability[]) {
  return rules.getEnabledVideoModelsFromSettings(models ?? repairWorkflowModelsInStorage())
    .filter(model => isModelAvailableForModality('video', model.id));
}
export function getEnabledAudioModelsFromSettings(models?: WorkflowCapability[]) {
  return rules.getEnabledAudioModelsFromSettings(models ?? repairWorkflowModelsInStorage());
}
export function getEnabledMultimodalModelsFromSettings(models?: WorkflowCapability[], purpose: 'vision' | 'assistant' = 'vision') {
  return rules.getEnabledMultimodalModelsFromSettings(models ?? repairWorkflowModelsInStorage(), purpose)
    .filter(model => isMultimodalModelAvailable(model.id));
}


/** Keep defaults in enabled routes; supports all configured multimodal models. */
export function reconcileStoredWorkflowDefaults(
  models: WorkflowCapability[],
  storage: BrowserStorage | null | undefined = browserStorage(),
  requested: Partial<WorkflowDefaults> = {},
): WorkflowDefaults {
  if (!storage) throw new Error('浏览器存储不可用');
  const visionModels = getEnabledMultimodalModelsFromSettings(models);
  const assistantModels = getEnabledMultimodalModelsFromSettings(models, 'assistant');
  const vision = resolveEnabledModelId(requested.vision ?? storage.getItem('ai_multimodal_model') ?? storage.getItem('ai_vision_model') ?? DEFAULT_MULTIMODAL_MODEL_ID, visionModels);
  const syncAssistant = requested.vision !== undefined && assistantModels.some(model => model.id === vision);
  const assistant = resolveEnabledModelId(requested.assistant ?? (syncAssistant ? vision : storage.getItem('ai_assistant_model')) ?? DEFAULT_ASSISTANT_MODEL_ID, assistantModels);
  const image = resolveEnabledModelId(requested.image ?? storage.getItem('ai_image_gen_model'), getEnabledImageModelsFromSettings(models) as { id: string }[]);
  const video = resolveEnabledModelId(requested.video ?? storage.getItem('ai_video_gen_model'), getEnabledVideoModelsFromSettings(models) as { id: string }[]);
  const writes: Array<[string, string]> = [
    ['ai_multimodal_model', vision], ['ai_vision_model', vision], ['ai_assistant_model', assistant],
    ['ai_image_gen_model', image], ['ai_video_gen_model', video],
  ];
  const selectedAssistant = storage.getItem('beike_assistant_selected_model');
  if (selectedAssistant !== null) writes.push(['beike_assistant_selected_model', resolveEnabledModelId(selectedAssistant, assistantModels)]);
  const previous = writes.map(([key]) => [key, storage.getItem(key)] as const);
  try {
    for (const [key, value] of writes) {
      if (storage.getItem(key) === (value || null)) continue;
      if (value) storage.setItem(key, value); else storage.removeItem(key);
    }
  } catch (error) {
    for (const [key, value] of previous) {
      try { if (value === null) storage.removeItem(key); else storage.setItem(key, value); } catch { /* Preserve the original storage error. */ }
    }
    throw error;
  }
  return { vision, assistant, image, video };
}
