import { canonicalModelId } from '@shared/domain/model-registry/modelRegistry';

// Product labels for the 37 flagship models. Routing continues to use the caller's original ID.
const labels = new Map([
  // Video (12)
  ['gemini-omni-1.2-flash', 'Gemini Omni 1.2 Flash'],
  ['wan3.0-video', 'Wan 3.0'],
  ['wan3.0-video-prime', 'Wan 3.0 Prime'],
  ['magi-2', 'MAGI-2'],
  ['kling-4.0', 'Kling 4.0'],
  ['minimax-h3-max', 'MiniMax-H3-Max'],
  ['doubao-seedance-2.5-flash', 'Seedance 2.5 Flash'],
  ['doubao-seedance-2.5', 'Seedance 2.5'],
  ['doubao-seedance-2-0-260128', 'Seedance 2.0'],
  ['doubao-seedance-2-0-fast-260128', 'Seedance 2.0 Fast'],
  ['doubao-seedance-2.0-mini', 'Seedance 2.0 Mini'],
  ['viduq4-preview', 'Vidu Q4'],

  // Image (10)
  ['gpt-image-2.6-flare', 'GPT-Image-2.6 Flare'],
  ['gpt-image-2.6-sunburst', 'GPT-Image-2.6 Sunburst'],
  ['gpt-image-2.5-flare', 'GPT-Image-2.5 Flare'],
  ['gpt-image-2.5-sunburst', 'GPT-Image-2.5 Sunburst'],
  ['gpt-image-2', 'GPT-Image-2'],
  ['gemini-nano-banana-2.1', 'Nano Banana 2.1'],
  ['minimax-h3-image', 'MiniMax-H3-Image'],
  ['seedream-v5.5', 'Seedream 5.5'],
  ['doubao-seedream-5-0-flash-260915', 'Seedream 5.0 Flash'],
  ['qwen-image-3', 'Qwen Image 3'],

  // Multimodal (15)
  ['gpt-6.2-sol', 'GPT-6.2 Sol'],
  ['gpt-6.1-terra', 'GPT-6.1 Terra'],
  ['gpt-6.1-sol', 'GPT-6.1 Sol'],
  ['gemini-4-neon', 'Gemini 4 Neon'],
  ['gemini-4-hydrogen', 'Gemini 4 Hydrogen'],
  ['gemini-4-argon', 'Gemini 4 Argon'],
  ['claude-fable-5-2', 'Claude Fable 5.2'],
  ['claude-haiku-5-5', 'Claude Haiku 5.5'],
  ['grok-4.7', 'Grok 4.7'],
  ['muse-wonder-1.0', 'Muse Wonder 1.0'],
  ['deepseek-v4.1-flash-1017', 'DeepSeek V4.1 Flash'],
  ['kimi-k3.1-pro', 'Kimi K3.1 Pro'],
  ['qwen3.8-max', 'Qwen 3.8 Max'],
  ['glm-5.3-flash', 'GLM-5.3-Flash'],
  ['glm-5.3', 'GLM-5.3'],
]);

const displayAliases = new Map([
  ['nano-banana-2.1', 'gemini-nano-banana-2.1'],
  ['seedream-v5-flash', 'doubao-seedream-5-0-flash-260915'],
  ['dola-seedream-5.0-flash', 'doubao-seedream-5-0-flash-260915'],
  ['seedream-5.0-flash', 'doubao-seedream-5-0-flash-260915'],
  ['vidu-q4', 'viduq4-preview'],
  ['viduq4', 'viduq4-preview'],
  ['kling-video-4.0', 'kling-4.0'],
  ['magi2', 'magi-2'],
]);

export function modelDisplayIdentity(modelId: string): string {
  const canonical = canonicalModelId(modelId);
  const key = typeof canonical === 'string' ? canonical.toLowerCase() : '';
  const identity = displayAliases.get(key) ?? key;
  return labels.has(identity) ? identity : modelId.trim().toLowerCase();
}

export function getModelDisplayName(modelId: string | undefined): string | undefined {
  return modelId ? labels.get(modelDisplayIdentity(modelId)) : undefined;
}
