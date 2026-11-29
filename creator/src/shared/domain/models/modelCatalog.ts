/**
 * 贝壳云图批准模型目录门面与路由标签/回退链规则。
 * 底层静态模型注册表已下沉至 `@shared/domain/model-registry/modelRegistry`。
 */
import {
  APPROVED_MODELS,
  APPROVED_VOICE_PRESETS,
  canonicalModelId,
  compareModelDisplayOrder,
  DEFAULT_ASSISTANT_MODEL_ID,
  DEFAULT_MULTIMODAL_MODEL_ID,
  getApprovedModel,
  getSelectableModel,
  isApprovedModel,
  isSelectableVoiceModel,
  legacyGptImageProfile,
  listSelectableModels,
  modelDisplayRank,
  modelSelectionLeaf,
  vendorLabel,
  type ModelCapability,
} from '@shared/domain/model-registry/modelRegistry';

export type { ModelCapability };
export {
  APPROVED_MODELS,
  APPROVED_VOICE_PRESETS,
  canonicalModelId,
  compareModelDisplayOrder,
  DEFAULT_ASSISTANT_MODEL_ID,
  DEFAULT_MULTIMODAL_MODEL_ID,
  getApprovedModel,
  getSelectableModel,
  isApprovedModel,
  isSelectableVoiceModel,
  legacyGptImageProfile,
  listSelectableModels,
  modelDisplayRank,
  vendorLabel,
};

/** Labels describe the selected upstream ID. The route and request keep the original value. */
export function modelRouteLabel(id: string): string | undefined {
  const raw = id.trim().replace(/^(?:openai-responses:|deepseek(?:-official)?:)/i, '');
  const leaf = modelSelectionLeaf(raw).toLowerCase();
  if (leaf === 'gemini-3.1-flash-image-preview' || leaf === 'gemini-3-pro-image-preview') return 'Legacy Preview';
  if (leaf === 'gpt-image-2' || leaf === 'gpt-image-2-2026-04-21') return 'Deprecated';
  if (leaf === 'veo3.1-pro') return 'Gateway';
  if (/^net-/i.test(raw) || /^(?:nano-banana-(?:2(?:\.1(?:-preview)?)?|pro)|gemini-nano-banana-2\.1-preview|grok-4\.2-image(?:-edit)?|grok-4\.7-(?:thinking|reasoning|non-reasoning)|deepseek-v4\.1-flash(?:-\d{4,8})?|gemini-(?:4-argon|3\.8-flash)-preview|kimi-3\.1-pro(?:-highspeed)?|seedream-v5-pro|gpt-5\.6)$/i.test(leaf)) {
    return 'Gateway';
  }
  if (/^gpt-(?:6(?:\.1)?|5\.6)(?:-|$)/.test(leaf) && getSelectableModel(leaf, 'multimodal') &&
      !/^gpt-(?:6-(?:astra|sol|luna)|6\.1-(?:sol|terra)|5\.6-(?:sol|terra|luna))(?:-20\d{2}-\d{2}-\d{2})?$/.test(leaf)) {
    return 'Gateway';
  }
  if (/^claude-(?:[45][.-]|(?:haiku|sonnet|opus|fable)-\d.*-20\d{6}$)/.test(leaf) && getSelectableModel(leaf, 'multimodal')) return 'Gateway';
  if (/^glm-5\.3-(?:flash|turbo|air|plus|pro)$/.test(leaf)) return 'Channel ID';
  if (/^(?:xiaomi-mimo|mimo(?:-|$))/.test(leaf) && getSelectableModel(leaf, 'multimodal') &&
      !/^mimo-v2\.6-(?:flash|pro|pro-ultraspeed)$/.test(leaf)) return 'Channel ID';
  return undefined;
}

/** Builds a circular, de-duplicated fallback chain beginning with the requested model. */
export function normalizeMultimodalFallbackOrder(value: unknown): string[] | undefined {
  if (!Array.isArray(value) || value.length > 256) return undefined;
  if (value.some(id => typeof id !== 'string' || !getSelectableModel(id, 'multimodal') || id.includes(':'))) return undefined;
  return Array.from(new Set(value.map(id => canonicalModelId(id))));
}
