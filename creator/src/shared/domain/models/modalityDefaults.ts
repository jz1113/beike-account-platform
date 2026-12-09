import { APPROVED_VOICE_PRESETS, DEFAULT_MULTIMODAL_MODEL_ID, listSelectableModels } from './modelCatalog';
import type { TextProtocol } from './deepseek';

export type ModalityStorageKind = 'chat' | 'image' | 'video' | 'voice';

export interface StoredModalityModelItem {
  id: string;
  name: string;
  modality: ModalityStorageKind;
  vendor?: string;
  modelId: string;
  textProtocol?: TextProtocol;
  apiTemplate?: string;
  apiKey?: string;
  baseUrl?: string;
  isInfrequent?: boolean;
  isCustom?: boolean;
  isDefault?: boolean;
  namePinned?: boolean;
  /** 手动配置的模型明确选择了全局默认渠道。 */
  useGlobalChannel?: boolean;
  /** 非空时对应服务商配置里的 ApiProvider.id。 */
  channelId?: string;
}

type DefaultModalityModel = StoredModalityModelItem & { vendor: string };

function seed(
  id: string,
  name: string,
  modality: ModalityStorageKind,
  vendor: string,
  modelId: string,
  extra?: Partial<DefaultModalityModel>,
): DefaultModalityModel {
  return { id, name, modality, vendor, modelId, isInfrequent: false, ...extra };
}

/** 使用宿主模型目录的精确上游 ID 和展示名。每个预设只指向全局渠道。 */
function catalogSeeds(kind: 'chat' | 'image' | 'video', ids: readonly string[]): DefaultModalityModel[] {
  const catalog = listSelectableModels(kind === 'chat' ? 'multimodal' : kind);
  const vendors: Record<string, string> = { alibaba: 'qwen', kuaishou: 'kling', bfl: 'flux', zhipu: 'glm' };
  return ids.map(id => {
    const model = catalog.find(item => item.id === id);
    if (!model) throw new Error(`未收录的${kind}线路：${id}`);
    const seedId = id === 'gemini-3-pro-image' ? 'nano-banana-pro' : id;
    return seed(`${kind}_catalog_${seedId}`, model.name, kind, vendors[model.vendor] ?? model.vendor, id);
  });
}

/** 设置页与前台共用的模态默认模型。空列表和占位项会补回这些模型；用户解除过的种子不会再自动补回。 */
export const DEFAULT_MODALITY_MODELS: Record<ModalityStorageKind, DefaultModalityModel[]> = {
  chat: [
    seed('chat_openai_gpt', 'GPT-6.2 Sol', 'chat', 'openai', DEFAULT_MULTIMODAL_MODEL_ID, { isDefault: true }),
    ...catalogSeeds('chat', [
      'gpt-6.1-terra', 'gpt-6.1-sol', 'gemini-4-neon', 'gemini-4-hydrogen', 'gemini-4-argon',
      'claude-fable-5-2', 'claude-haiku-5-5', 'grok-4.7', 'muse-wonder-1.0',
      'deepseek-v4.1-flash-1017', 'kimi-k3.1-pro', 'qwen3.8-max', 'glm-5.3-flash', 'glm-5.3',
    ]),
  ],
  image: [
    seed('img_openai', 'GPT-Image-2.6 Flare', 'image', 'openai', 'gpt-image-2.6-flare', { isDefault: true }),
    seed('img_google', 'Nano Banana 2.1', 'image', 'google', 'gemini-nano-banana-2.1'),
    ...catalogSeeds('image', [
      'gpt-image-2.6-sunburst', 'gpt-image-2.5-flare', 'gpt-image-2.5-sunburst', 'gpt-image-2',
      'minimax-h3-image', 'moss-image-sft', 'seedream-v5.5', 'doubao-seedream-5-0-flash-260915',
      'qwen-image-3', 'qwen-image-2.1-turbo', 'flux.2-klein-4b',
    ]),
  ],
  video: [
    seed('vid_bytedance', 'Seedance 2.5', 'video', 'bytedance', 'doubao-seedance-2.5', { isDefault: true }),
    seed('vid_sandai_magi_2', 'MAGI-2', 'video', 'sandai', 'magi-2', { channelId: 'sandai' }),
    ...catalogSeeds('video', [
      'gemini-omni-1.2-flash', 'wan3.0-video', 'wan3.0-video-prime', 'kling-4.0',
      'minimax-h3-max', 'doubao-seedance-2.5-flash', 'doubao-seedance-2-0-260128',
      'doubao-seedance-2-0-fast-260128', 'doubao-seedance-2.0-mini', 'viduq4-preview',
    ]),
  ],
  voice: APPROVED_VOICE_PRESETS.map(item => ({ ...item })),
};
