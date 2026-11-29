import { VISION_MODELS } from '@shared/domain/prompts/vision';
import { listSelectableModels, vendorLabel } from '@shared/domain/models/modelCatalog';
import type { Translator } from '@client/shared/i18n';
import type { AssistantSession } from '@client/store/appStoreTypes';
export function assistantSessionTitle(session: AssistantSession, t: Translator) {
  if (!session.title || (session.title === '新对话' && !session.messages.length)) return t('assistant.newTitle');
  if (session.title === '未命名对话' && !session.messages.length) return t('assistant.untitled');
  return session.title;
}

/** 网关 / 存储里常见的无意义占位厂商或微标（大小写不敏感） */
const PLACEHOLDER_MODEL_META = new Set([
  'official',
  'gateway',
  'system',
  '官方直连',
]);

function isPlaceholderModelMeta(value?: string | null): boolean {
  const trimmed = (value || '').trim();
  if (!trimmed) return true;
  return PLACEHOLDER_MODEL_META.has(trimmed.toLowerCase());
}

// 智能提取厂商真实品牌名称
function getModelProviderName(modelId: string = '', modelName: string = '', rawProvider?: string): string {
  if (rawProvider && !isPlaceholderModelMeta(rawProvider)) {
    return rawProvider.trim();
  }
  const low = `${modelId} ${modelName}`.toLowerCase();
  if (low.includes('gpt') || low.includes('dall-e') || low.includes('openai') || low.includes('sora')) return 'OpenAI';
  if (low.includes('grok') || low.includes('xai')) return 'xAI';
  if (low.includes('seedream') || low.includes('seedance') || low.includes('doubao') || low.includes('bytedance') || low.includes('即梦') || low.includes('火山')) return '字节即梦';
  if (low.includes('midjourney') || low.includes('mj')) return 'Midjourney';
  if (low.includes('gemini') || low.includes('imagen') || low.includes('google') || low.includes('veo') || low.includes('omni_flash') || low.includes('omni-flash')) return 'Google';
  if (low.includes('flux') || low.includes('black forest')) return 'BFL FLUX';
  if (low.includes('claude') || low.includes('anthropic')) return 'Anthropic';
  if (low.includes('kling') || low.includes('可灵') || low.includes('kuaishou')) return '快手可灵';
  if (low.includes('minimax') || low.includes('hailuo') || low.includes('海螺')) return 'MiniMax';
  if (low.includes('wanx') || low.includes('qwen') || low.includes('z-image') || low.includes('tongyi') || low.includes('通义')) return '阿里通义';
  if (low.includes('deepseek')) return 'DeepSeek';
  if (low.includes('zhipu') || low.includes('cogview') || low.includes('glm')) return '智谱AI';
  if (low.includes('sd') || low.includes('stable diffusion') || low.includes('stability')) return 'Stability AI';
  if (low.includes('recraft')) return 'Recraft AI';
  if (low.includes('vidu')) return '生数科技';
  if (low.includes('runway') || low.includes('gen-3') || low.includes('gen3')) return 'Runway';
  if (low.includes('kimi') || low.includes('moonshot')) return '月之暗面';
  return '官方直连';
}

export function getAssistantProductIdeaPrompt(title: string): string {
  return `根据商品「${title}」已提供的信息与参考素材，构思6条图片提示词，用标题和代码块分别给出。外观、材质或卖点无法确认时先标明，缺少关键素材时先提问。`;
}

const DEFAULT_ASSISTANT_MODELS = listSelectableModels('multimodal').map((m) => ({
  id: m.id,
  name: m.name,
  shortName: m.shortName,
  badge: m.badge,
  provider: vendorLabel(m.vendor),
}));

export type AssistantModelDisplay = {
  id: string;
  /** 上游模型 ID。渠道重复时 id 是条目 id，分组和图标仍用这个字段。 */
  modelId?: string;
  name: string;
  shortName: string;
  badge?: string;
  provider?: string;
};

/** API slug / 无空格技术 ID → 可读短名（去掉日期后缀，轻量 Title Case） */
export function humanizeModelSlug(id: string): string {
  const cleaned = String(id || '')
    .trim()
    .replace(/-\d{8}$/, '')
    .replace(/_/g, '-');
  const withVersions = cleaned.replace(/(\d+)-(\d+)(?=-|$)/g, '$1.$2');
  return withVersions
    .split('-')
    .filter(Boolean)
    .map((seg) => {
      if (/^\d+(\.\d+)*$/.test(seg)) return seg;
      if (/^gpt$/i.test(seg)) return 'GPT';
      if (/^(pro|flash|sonnet|haiku|opus|preview|thinking|high|luna|terra)$/i.test(seg)) {
        return seg.charAt(0).toUpperCase() + seg.slice(1).toLowerCase();
      }
      return seg.charAt(0).toUpperCase() + seg.slice(1);
    })
    .join(' ');
}

function looksLikeApiSlug(label?: string, id?: string): boolean {
  if (!label || !label.trim()) return true;
  if (id && label === id) return true;
  return !/\s/.test(label) && /^[a-z0-9][a-z0-9._-]*$/i.test(label);
}

function stripParenSuffix(label: string): string {
  return label.replace(/\s*\([^)]*\)\s*$/, '').trim() || label;
}

/** 列表与胶囊统一用的展示短名 */
export function resolveAssistantModelLabel(m: {
  id: string;
  name?: string;
  shortName?: string;
}): string {
  if (m.shortName && !looksLikeApiSlug(m.shortName, m.id)) return m.shortName;
  if (m.name && !looksLikeApiSlug(m.name, m.id)) {
    const stripped = stripParenSuffix(m.name);
    if (!looksLikeApiSlug(stripped, m.id)) return stripped;
  }
  return humanizeModelSlug(m.id);
}

/** 合并内置展示字段；纯 slug 时可读化 name/shortName */
export function enrichAssistantModelDisplay(m: {
  id: string;
  name?: string;
  shortName?: string;
  badge?: string;
  provider?: string;
}): AssistantModelDisplay {
  const builtin =
    DEFAULT_ASSISTANT_MODELS.find((x) => x.id === m.id)
    || VISION_MODELS.find((x) => x.id === m.id);
  const rawName = m.name || m.id;
  const nameLooksSlug = looksLikeApiSlug(rawName, m.id);
  const name = !nameLooksSlug
    ? rawName
    : builtin?.name || humanizeModelSlug(m.id);

  const rawShort = m.shortName || '';
  const shortLooksSlug = looksLikeApiSlug(rawShort, m.id);
  const builtinShort = builtin?.shortName;
  const shortName = !shortLooksSlug
    ? rawShort
    : (builtinShort && !looksLikeApiSlug(builtinShort, m.id)
        ? builtinShort
        : resolveAssistantModelLabel({ id: m.id, name, shortName: rawShort }));

  const providerCandidate = [m.provider, builtin?.provider].find(
    (v) => v && !isPlaceholderModelMeta(v)
  );
  const provider =
    providerCandidate?.trim()
    || getModelProviderName(m.id, name, undefined);

  const badgeCandidate = [m.badge, builtin?.badge].find(
    (v) => v && !isPlaceholderModelMeta(v)
  );

  return {
    id: m.id,
    name,
    shortName,
    badge: badgeCandidate?.trim(),
    provider,
  };
}
