import {
  DEEPSEEK_BASE_URL,
  deepSeekModel,
  deepSeekModelId,
  deepSeekRouteId,
  isDeepSeekRoute,
} from '@shared/domain/model-registry/modelRegistry';
import capabilities from './textModelCapabilities.json';

export {
  DEEPSEEK_BASE_URL,
  deepSeekModel,
  deepSeekModelId,
  deepSeekRouteId,
  isDeepSeekRoute,
};

/**
 * Channel display registry. Add a line here when a new provider is wired in.
 * Official APIs show 「官方」. Gateways show `badge`, or the uppercased first
 * letter of the channel id when no badge is set. Give an explicit badge when
 * two gateways would otherwise share a letter.
 */
type ChannelKind = 'official' | 'gateway';

interface ModelChannelMeta {
  name: string;
  kind: ChannelKind;
  badge?: string;
}

const MODEL_CHANNEL_META: Record<string, ModelChannelMeta> = {
  comfly: { name: 'Comfly 网关', kind: 'gateway' },
  deepseek: { name: 'DeepSeek 官方', kind: 'official' },
  openai: { name: 'OpenAI / Responses', kind: 'official' },
};

export function channelDisplayName(channel?: string): string {
  const id = channel?.trim() || '';
  if (!id) return '';
  return MODEL_CHANNEL_META[id]?.name || id;
}

/** Short suffix for model triggers: 官方, an explicit badge, or one capital letter. */
export function channelBadge(channel?: string): string {
  const id = channel?.trim() || '';
  const meta = id ? MODEL_CHANNEL_META[id] : undefined;
  if (meta?.kind === 'official') return '官方';
  if (meta?.badge) return meta.badge;
  const letter = id.match(/[A-Za-z0-9]/)?.[0] ?? id.charAt(0);
  return letter ? letter.toUpperCase() : '';
}

export type TextProtocol = 'auto' | 'openai' | 'gemini' | 'anthropic';
type ResolvedTextProtocol = Exclude<TextProtocol, 'auto'>;
interface TextModelCapability {
  protocol: ResolvedTextProtocol;
  thinking: 'level' | 'budget' | 'adaptive' | 'enabled';
  levels: readonly string[];
  aliases?: readonly string[];
  budgets?: Record<string, number>;
}
const textModels = capabilities.models as Record<string, TextModelCapability>;
export function parseTextProtocol(value: unknown): TextProtocol | undefined {
  return value === 'auto' || value === 'openai' || value === 'gemini' || value === 'anthropic' ? value : undefined;
}
export function textModelCapability(modelId: string): TextModelCapability | undefined {
  const id = modelId.trim().toLowerCase();
  return textModels[id] || Object.values(textModels).find(model => model.aliases?.includes(id));
}
/** Legacy native templates override inference; Chat Completions was the old default, not explicit consent. */
export function configuredTextProtocol(model: { textProtocol?: unknown; apiTemplate?: string }): TextProtocol | undefined {
  return parseTextProtocol(model.textProtocol) || parseTextProtocol(model.apiTemplate);
}
export function resolveTextProtocol(modelId: string, preference?: TextProtocol): ResolvedTextProtocol {
  if (preference && preference !== 'auto') return preference;
  const id = modelId.trim().toLowerCase();
  const known = textModelCapability(id);
  if (known) return known.protocol;
  if (id.startsWith('gemini-')) return 'gemini';
  if (id.startsWith('claude-')) return 'anthropic';
  return 'openai';
}
