import {
  getApprovedModel,
  getSelectableModel,
  IMAGE_GEN_MODELS,
  isApprovedModel,
  isFalOmniVideoModel,
  isFalVideoBase,
  isRetiredModel,
  VIDEO_GEN_MODELS,
} from '@shared/domain/model-registry/modelRegistry';
import { channelBadge,channelDisplayName,deepSeekModel,deepSeekRouteId,isDeepSeekRoute,deepSeekModelId } from './deepseek';
import { parseWorkflowModelList,type WorkflowCapability } from './workflowModelStorage';
import { upstreamModelId, normalizeWorkflowModel, isOpenAIModelRouteId, openAIModelRouteId, inferWorkflowCapabilitiesFromId, workflowModelRouteId } from "./workflowModelCapabilities";

export { openAIModelRouteId, isOpenAIModelRouteId, upstreamModelId, workflowModelRouteId } from "./workflowModelCapabilities";

export type { WorkflowCapability } from './workflowModelStorage';

/** 生图 model id 别名 → canonical id（localStorage 与上游提交共用） */
const IMAGE_MODEL_ID_ALIASES: Record<string, string> = {
  'image2-4k': 'gpt-image-2-4k',
};

/** 折叠重复 -4k / -2k 后缀 */
function collapseRepeatedResolutionSuffix(id: string): string {
  let next = id.trim();
  if (!next) return next;
  for (let i = 0; i < 2; i += 1) {
    const collapsed = next.replace(/(-4k)+$/i, '-4k').replace(/(-2k)+$/i, '-2k');
    if (collapsed === next) break;
    next = collapsed;
  }
  return next;
}

/** 修复 custom_models 条目中的畸形 / 别名 model id */
export function repairWorkflowModelId(id: string): string {
  const collapsed = collapseRepeatedResolutionSuffix(id);
  const aliased = IMAGE_MODEL_ID_ALIASES[collapsed.toLowerCase()] || collapsed;
  return aliased;
}

/** Normalize and deduplicate routes, preserving the first saved enabled state and stored order. */
export type ExplicitWorkflowCapability = 'multimodal' | 'image' | 'video';

function explicitWorkflowFlags(capability: ExplicitWorkflowCapability): Pick<WorkflowCapability, 'isImage' | 'isVideo' | 'isMultimodal' | 'isVision' | 'isAssistant'> {
  if (capability === 'image') return { isImage: true, isVideo: false, isMultimodal: false, isVision: false, isAssistant: false };
  if (capability === 'video') return { isImage: false, isVideo: true, isMultimodal: false, isVision: false, isAssistant: false };
  return { isImage: false, isVideo: false, isMultimodal: true, isVision: true, isAssistant: true };
}

/** 把模态线路里设为默认的模型补进工作流列表。已有条目只确保启用，不改能力标签。 */
export function upsertExplicitWorkflowModel(
  models: readonly WorkflowCapability[],
  entry: { id: string; name?: string; capability: ExplicitWorkflowCapability; providerId?: string },
): WorkflowCapability[] {
  const id = repairWorkflowModelId(entry.id.trim());
  if (!id || isRetiredModel(id)) return [...models];
  const providerId = entry.providerId?.trim() || undefined;
  const index = models.findIndex((model) => {
    const sameId = repairWorkflowModelId(upstreamModelId(model.id)).toLowerCase() === id.toLowerCase();
    const channel = model.channel || 'comfly';
    return sameId && channel !== 'deepseek' && channel !== 'openai';
  });
  if (index >= 0) {
    const current = models[index];
    const providerChanged = (current?.providerId || undefined) !== providerId;
    if (current?.enabled !== false && !providerChanged) return [...models];
    return models.map((model, itemIndex) => {
      if (itemIndex !== index) return model;
      const next = { ...model, enabled: true };
      if (providerId) next.providerId = providerId;
      else delete next.providerId;
      return next;
    });
  }
  const name = entry.name?.trim() || id;
  return [{
    id,
    name,
    shortName: name,
    channel: 'comfly',
    enabled: true,
    isCustom: !isApprovedModel(id),
    ...(providerId ? { providerId } : {}),
    ...explicitWorkflowFlags(entry.capability),
  }, ...models];
}

export function repairWorkflowModelList(value: unknown): WorkflowCapability[] {
  const seen = new Set<string>();
  const repaired: WorkflowCapability[] = [];

  for (const item of parseWorkflowModelList(value)) {
    const canonicalId = repairWorkflowModelId(upstreamModelId(item.id));
    if (isRetiredModel(item.id) || isRetiredModel(canonicalId)) continue;
    if (item.channel === 'deepseek' || isDeepSeekRoute(item.id) || isDeepSeekRoute(item.routeId || '')) {
      const routeId = deepSeekRouteId(deepSeekModelId(canonicalId));
      if (!deepSeekModel(canonicalId) || seen.has(routeId)) continue;
      seen.add(routeId);
      repaired.push(normalizeWorkflowModel({ ...item, id: deepSeekModelId(canonicalId), routeId, channel: 'deepseek' }));
      continue;
    }
    if (!isApprovedModel(canonicalId)) {
      const hasCapability = item.isImage === true || item.isVideo === true || item.isMultimodal === true || item.isVision === true || item.isCustom === true;
      const customKey = canonicalId.toLowerCase();
      if (!hasCapability || seen.has(customKey)) continue;
      seen.add(customKey);
      repaired.push(normalizeWorkflowModel({ ...item, id: canonicalId, routeId: undefined, channel: item.channel || 'comfly', enabled: item.enabled !== false, isCustom: true, name: item.name || canonicalId, shortName: item.shortName || item.name || canonicalId }));
      continue;
    }
    const routeId = item.channel === 'openai' || isOpenAIModelRouteId(item.id) || isOpenAIModelRouteId(item.routeId || '')
      ? openAIModelRouteId(canonicalId) : canonicalId;
    if (seen.has(routeId.toLowerCase())) continue;
    seen.add(routeId.toLowerCase());

    const builtin = IMAGE_GEN_MODELS.find((m) => m.id === canonicalId);
    repaired.push(
      normalizeWorkflowModel({
        ...item,
        id: canonicalId,
        routeId: routeId === canonicalId ? undefined : routeId,
        channel: routeId === canonicalId ? (item.channel || 'comfly') : 'openai',
        isAssistant: routeId === canonicalId ? item.isAssistant : false,
        name: item.name && item.name !== item.id ? item.name : builtin?.name || item.name || canonicalId,
        shortName: item.shortName && item.shortName !== item.id ? item.shortName : builtin?.shortName || item.shortName || canonicalId,
        badge: item.badge || builtin?.badge,
        desc: item.desc || item.description || builtin?.description,
        description: item.description || item.desc || builtin?.description,
      })
    );
  }

  return repaired;
}

/** 设置页 WorkflowModel 列表（保证 name/shortName/isImage 等必填字段） */
export function repairWorkflowModelsForSettings(value: unknown) {
  return repairWorkflowModelList(value).map((m) => {
    const caps = inferWorkflowCapabilitiesFromId(m.id);
    return {
      id: m.id,
      routeId: m.routeId,
      channel: m.channel,
      customBaseUrl: m.customBaseUrl, customApiKey: m.customApiKey, apiTemplate: m.apiTemplate, textProtocol: m.textProtocol,
      enabled: m.enabled,
      name: m.name || m.id,
      shortName: m.shortName || m.id.split(/[-_]/)[0] || m.id,
      badge: m.badge,
      desc: m.desc || m.description,
      isMultimodal: m.isMultimodal ?? caps.isMultimodal,
      isImage: m.isImage ?? caps.isImage,
      isVideo: m.isVideo ?? caps.isVideo,
      isVision: m.isVision ?? caps.isVision,
      isAssistant: m.isAssistant ?? caps.isAssistant,
      isDistill: m.isDistill,
      isThinking: m.isThinking ?? caps.isThinking,
      isCustom: m.isCustom ?? true, ...(m.providerId ? { providerId: m.providerId } : {}),
    };
  });
}

function providerGuess(id: string, fallback?: string): string {
  if (fallback) return fallback;
  const m = id.toLowerCase();
  if (m.includes('gpt') || m.includes('sora') || m.includes('dall') || m.includes('o1') || m.includes('o3') || m.includes('o4') || m.includes('image2')) return 'OpenAI';
  if (m.includes('gemini') || m.includes('veo') || m.includes('omni_flash') || m.includes('omni-flash') || m.includes('imagen') || m.includes('nano-banana') || m.includes('nanobanana') || m.includes('banana') || m.includes('gemma')) return 'Google';
  if (m.includes('claude')) return 'Anthropic';
  if (m.includes('seedream') || m.includes('seedance') || m.includes('seededit') || m.includes('doubao') || m.includes('jimeng') || m.includes('bytedance')) return 'Bytedance';
  if (m.includes('flux')) return 'Black Forest Labs';
  if (m.includes('midjourney') || m.includes('mj')) return 'Midjourney';
  if (m.includes('kling') || m.includes('kolors') || m.includes('t2v')) return 'Kuaishou';
  if (m.includes('qwen') || m.includes('wanx') || m.includes('wan')) return 'Alibaba';
  if (m.includes('minimax') || m.includes('hailuo')) return 'MiniMax';
  if (m.includes('grok')) return 'xAI';
  if (m.includes('deepseek')) return 'DeepSeek';
  if (m.includes('runway')) return 'Runway';
  if (m.includes('luma')) return 'Luma';
  if (m.includes('vidu')) return 'Shengshu';
  if (m.includes('recraft')) return 'Recraft';
  if (m.includes('glm') || m.includes('cogview') || m.includes('zhipu')) return 'Zhipu AI';
  if (m.includes('kimi') || m.includes('moonshot')) return 'Moonshot';
  return 'Gateway';
}

/** 判断 custom_models 条目是否属于多模态工作流 */
export function isMultimodalWorkflowModel(m: WorkflowCapability): boolean {
  const normalized = normalizeWorkflowModel(m);
  return !!(normalized.isMultimodal || normalized.isVision || normalized.isAssistant);
}

/** 网关模型条目 → 工作区 WorkflowModel */
export function gatewayModelToWorkflowModel(
  model: { id: string; name?: string; shortName?: string; isVision?: boolean; isImage?: boolean; isVideo?: boolean; isMultimodal?: boolean; isThinking?: boolean; category?: string },
  channel: WorkflowCapability['channel'] = 'comfly',
): WorkflowCapability {
  const caps = getApprovedModel(model.id) ? inferWorkflowCapabilitiesFromId(model.id) : undefined;
  return normalizeWorkflowModel({
    id: model.id,
    routeId: channel === 'deepseek' ? deepSeekRouteId(model.id) : channel === 'openai' ? openAIModelRouteId(model.id) : undefined,
    channel,
    name: model.name || model.id,
    shortName: model.shortName || model.id.split(/[-_]/)[0] || model.name || model.id,
    isVision: caps?.isVision ?? model.isVision,
    isImage: caps?.isImage ?? model.isImage,
    isVideo: caps?.isVideo ?? model.isVideo ?? (model.category === 'video' ? true : undefined),
    isMultimodal: caps?.isMultimodal ?? model.isMultimodal,
    isAssistant: channel === 'openai' ? false : undefined,
    isThinking: caps?.isThinking ?? model.isThinking,
    isCustom: false,
  });
}

/** 设置中勾选「生图」的模型 → Hub / 生图工作室列表 */
export function getEnabledImageModelsFromSettings(
  models: WorkflowCapability[]
) {
  const seen = new Set<string>();
  const list = repairWorkflowModelList(models);
  return list
    .filter((m) => m.enabled !== false && m.isImage && (m.isCustom || getSelectableModel(m.id, 'image')))
    .filter((m) => {
      const key = m.id.toLowerCase();
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    })
    .map((m) => {
      const builtin = IMAGE_GEN_MODELS.find((x) => x.id === getApprovedModel(m.id)?.id);
      return {
        id: m.id,
        name: builtin?.shortName || builtin?.name || m.name || m.id,
        shortName: builtin?.shortName || m.shortName || builtin?.name || m.name || m.id,
        provider: providerGuess(m.id, builtin?.provider),
        badge: m.badge || builtin?.badge,
        description: m.desc || m.description || builtin?.description,
        modelId: m.id,
        isPrimary: builtin?.isPrimary || false,
        supportedQualities: builtin?.supportedQualities || ['high', 'medium', 'low'],
        defaultSize: builtin?.defaultSize || '2448x3264',
        supportEdits: builtin?.supportEdits ?? true,
      };
    });
}

/** 设置中勾选「视频」的模型 → Hub 视频列表 */
export function getEnabledVideoModelsFromSettings(
  models: WorkflowCapability[]
) {
  const list = repairWorkflowModelList(models);
  return list
    .filter((m) => m.enabled !== false && m.isVideo && (m.isCustom || getSelectableModel(m.id, 'video'))
      && (!isFalOmniVideoModel(m.id) || isFalVideoBase(m.customBaseUrl)))
    .map((m) => {
      const builtin = VIDEO_GEN_MODELS.find((x) => x.id === getApprovedModel(m.id)?.id);
      return {
        id: m.id,
        name: builtin?.shortName || builtin?.name || m.name || m.id,
        shortName: builtin?.shortName || m.shortName || builtin?.name || m.name || m.id,
        provider: providerGuess(m.id, builtin?.provider),
        badge: m.badge || builtin?.badge,
        description: m.desc || m.description || builtin?.description || '',
        isPrimary: builtin?.isPrimary || false,
        supportedDurations: builtin?.supportedDurations || [4, 5, 8, 10],
        supportedResolutions: builtin?.supportedResolutions || ['720P', '1080P'],
        supportedAspectRatios: builtin?.supportedAspectRatios || ['16:9', '9:16', '1:1'],
      };
    });
}

/** 设置中属于「音频」的模型 → Hub 音频列表 */
export function getEnabledAudioModelsFromSettings(models: WorkflowCapability[]) {
  const seen = new Set<string>();
  const list = repairWorkflowModelList(models);
  return list
    .filter((m) => m.enabled !== false && (m.isAudio || inferWorkflowCapabilitiesFromId(m.id).isAudio))
    .filter((m) => {
      const key = m.id.toLowerCase();
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    })
    .map((m) => ({
      id: m.id,
      name: m.name || m.id,
      shortName: m.shortName || m.name || m.id,
      provider: providerGuess(m.id),
      badge: m.badge,
      description: m.desc || m.description || '',
      modelId: m.id,
    }));
}

/** 设置中勾选「多模态」的模型 → 助手 / 提示词工作室 */
export function getEnabledMultimodalModelsFromSettings(
  models: WorkflowCapability[],
  purpose: 'vision' | 'assistant' = 'vision',
): WorkflowCapability[] {
  const list = repairWorkflowModelList(models);
  return sortModelsByMultimodalPriority(
    list.filter((m) => m.enabled !== false && (m.isCustom || getSelectableModel(m.id, 'multimodal')) && (m.channel === 'deepseek'
      ? !!deepSeekModel(m.id) && (purpose === 'assistant' ? !!m.isAssistant : !!m.isVision)
      : isMultimodalWorkflowModel(m)))
      .map((m) => ({ ...m, id: workflowModelRouteId(m),
        name: `${m.name || m.id} · ${channelDisplayName(m.channel || 'comfly')}`,
        shortName: `${m.shortName || m.id} · ${channelBadge(m.channel || 'comfly')}`,
        badge: m.channel === 'deepseek' && !deepSeekModel(m.id)?.vision ? '仅文本' : m.badge,
        provider: channelDisplayName(m.channel || 'comfly'),
      })),
  );
}

/** Preserve stored order; display sorting must never change call configuration. */
function sortModelsByMultimodalPriority<T extends { id: string }>(models: readonly T[]): T[] { return [...models]; }

/** 返回设置页顺序中的备用模型，主模型本身不会重复传入。 */
export function pickOrderedMultimodalFallbacks(
  selectedId: string,
  orderedIds: string[],
  max = Number.MAX_SAFE_INTEGER,
): string[] {
  const primary = String(selectedId || '').trim().toLowerCase();
  const seen = new Set<string>();
  return orderedIds
    .map((id) => String(id || '').trim())
    .filter((id) => {
      const key = id.toLowerCase();
      if (!key || key === primary || seen.has(key)) return false;
      seen.add(key);
      return true;
    })
    .slice(0, Math.max(0, max));
}
