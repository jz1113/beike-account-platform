import { deepSeekModel,isDeepSeekRoute,textModelCapability,resolveTextProtocol,type TextProtocol } from '../models/deepseek';
/** UI levels follow the verified model and selected protocol. See the text protocol and reasoning section of docs/README.md#models. */
const REASONING_EFFORTS = ['low', 'medium', 'high', 'xhigh', 'max'] as const;
/** auto is accepted only for legacy preferences and unsupported-model defaults. */
export type ReasoningEffort = typeof REASONING_EFFORTS[number] | 'auto';
const REASONING_EFFORT_LABELS: Record<ReasoningEffort, string> = {
  auto: '默认',
  low: '低',
  medium: '中',
  high: '高',
  xhigh: '极高',
  max: '最高',
};
interface ReasoningCapability {
  levels: readonly ReasoningEffort[];
  description: string;
  unavailableLabel?: string;
  maxEffort?: boolean;
  preserveReasoning?: boolean;
}
const gptMaxModels = new Set([
  'gpt-6.2-astra', 'gpt-6.2-sol', 'gpt-6-luna', 'gpt-6-sol', 'gpt-6.1-sol', 'gpt-6-astra', 'gpt-5.6',
  'gpt-5.6-luna', 'gpt-5.6-sol', 'gpt-5.6-terra',
]);
const fourTierModels = new Set(['gpt-5.4-mini', 'grok-4.6', 'grok-4.7']);
const deepseekModels = new Set(['deepseek-v4-flash', 'deepseek-v4.1-flash']);
const glmModels = new Set(['glm-5.3-flash', 'glm-5.3']);
const fullMax: ReasoningCapability = { levels: REASONING_EFFORTS, description: '支持低、中、高、极高、最高五档思考强度。' };
const fullFour: ReasoningCapability = { levels: ['low', 'medium', 'high', 'xhigh'], description: '支持低、中、高、极高四档思考强度。' };
const max: ReasoningCapability = { levels: ['low', 'high', 'xhigh', 'max'], description: '支持低、高、极高、最高；极高与最高使用模型的最大推理强度。', maxEffort: true, preserveReasoning: true };
export function reasoningCapability(model: string, protocol?: TextProtocol): ReasoningCapability {
  const id = model.replace(/^(?:cloud:|openai-responses:|deepseek-official:)/i, '').toLowerCase();
  const effectiveProtocol = resolveTextProtocol(id, protocol);
  const native = textModelCapability(id);
  if (native && native.protocol === effectiveProtocol) return {
    levels: native.levels.filter((level): level is typeof REASONING_EFFORTS[number] => (REASONING_EFFORTS as readonly string[]).includes(level)),
    description: `当前型号支持${native.levels.filter(level => (REASONING_EFFORTS as readonly string[]).includes(level)).map(level => REASONING_EFFORT_LABELS[level as ReasoningEffort]).join('、')}档${native.thinking === 'adaptive' ? '自适应思考投入' : '思考强度'}。`,
  };
  if (effectiveProtocol !== 'openai' || native) return { levels: [], unavailableLabel: '待确认', description: '尚未确认此模型在当前协议下的思考参数，使用模型默认设置。' };
  if (id === 'smart-reasoning' || id === 'smart') {
    return { levels: ['low', 'medium', 'high'], description: '支持低、中、高三档；智能匹配将自动选配合适的推理预算。' };
  }
  if (gptMaxModels.has(id)) return fullMax;
  if (fourTierModels.has(id)) return fullFour;
  if (glmModels.has(id)) {
    return { levels: ['low', 'medium', 'high'], description: '支持低、中、高三档思考强度；低档关闭冗余思考链以提速省费。', preserveReasoning: true };
  }
  if (id === 'qwen3.8-max') return { levels: ['low', 'medium', 'xhigh'], description: '支持低、中、极高三档；官方将高映射为极高。', preserveReasoning: true };
  if (id === 'kimi-k3' || deepseekModels.has(id) || (isDeepSeekRoute(model) && deepSeekModel(model))) return max;
  if (id.startsWith('claude-')) return { levels: [], unavailableLabel: '待确认', description: '此模型在当前协议下尚未确认支持强度调节，使用模型默认设置。' };
  return { levels: [], unavailableLabel: '默认', description: '暂未确认此模型的强度参数，使用模型默认设置。' };
}
export function normalizeReasoningEffort(model: string, value: unknown, protocol?: TextProtocol): ReasoningEffort {
  const id = model.replace(/^(?:cloud:|openai-responses:|deepseek-official:)/i, '').toLowerCase();
  const { levels } = reasoningCapability(model, protocol);
  if (!levels.length) return 'auto';
  if (!(REASONING_EFFORTS as readonly unknown[]).includes(value)) value = id === 'glm-5.3-flash' ? 'low' : 'medium';
  if (levels.includes(value as ReasoningEffort)) return value as ReasoningEffort;
  const nonMax = levels.filter((level): level is ReasoningEffort => level !== 'max');
  const pool = nonMax.length ? nonMax : levels;
  // Switching models retains the closest supported strength without silently escalating xhigh into max.
  return pool.find(level => (REASONING_EFFORTS as readonly ReasoningEffort[]).indexOf(level) >= (REASONING_EFFORTS as readonly ReasoningEffort[]).indexOf(value as ReasoningEffort)) || pool[pool.length - 1];
}
