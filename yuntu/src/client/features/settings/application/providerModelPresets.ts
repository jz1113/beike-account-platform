import { writeLocalConfig } from '@client/shared/api/credentialClient';
import { readStoredApiProviders, type StoredApiProviderCredentials } from '@client/shared/models/modalityStorage';
import { dashscopeRoot } from '../model/curlTemplate';
import { stageProviderModelBindings, type ProviderModelBinding } from './providerModelBindings';

type Preset = 'moark' | 'metaso' | 'qianwen';
type Kind = 'chat' | 'image' | 'video';

const presets: Record<Preset, Partial<Record<Kind, readonly string[]>>> = {
  moark: {
    chat: ['DeepSeek-V4.1-Flash-1017', 'kimi-k3.1-pro', 'qwen3.8-max', 'GLM-5.3'],
    image: ['minimax-h3-image'],
    video: ['MiniMax-H3', 'wan3.0-video'],
  },
  metaso: {
    image: ['minimax-h3-image'],
    video: ['MiniMax-H3'],
  },
  qianwen: {
    image: ['qwen-image-3.0-pro', 'qwen-image-3.0'],
  },
};

export function isQianwenImagePresetChannel(provider: StoredApiProviderCredentials): boolean {
  const protocol = provider.providerType || provider.provider;
  return (protocol === 'dashscope' || protocol === 'openai')
    && dashscopeRoot(provider.baseUrl || '').toLowerCase() === 'https://maas.qianwenaiapi.com';
}

/** Bind the requested routes once, in the same storage transaction as the token. */
export function bindProviderModelPresets(
  values: Record<string, string | null>,
  provider: StoredApiProviderCredentials,
  providers: readonly StoredApiProviderCredentials[],
  preset: Preset,
): void {
  const marker = `beike_${preset}_models_v1_${provider.id}`;
  if (provider.enabled === false || !provider.apiKey?.trim() || localStorage.getItem(marker)) return;
  const models = (Object.entries(presets[preset]) as [Kind, readonly string[]][]).flatMap(([kind, ids]) =>
    ids.map((modelId): ProviderModelBinding => ({
      modelId,
      name: modelId,
      modality: kind,
      ...(kind === 'chat' ? { textProtocol: 'openai' } : {}),
    })),
  );
  stageProviderModelBindings(values, provider.id, providers, models);
  values[marker] = '1';
}

/** Upgrade configured accounts before canvas reads its model choices. */
export function backfillQianwenImagePresets(): void {
  const providers = readStoredApiProviders();
  const changes: Record<string, string | null> = {};
  try {
    for (const provider of providers.filter(isQianwenImagePresetChannel)) {
      bindProviderModelPresets(changes, provider, providers, 'qianwen');
    }
    if (Object.keys(changes).length) writeLocalConfig(changes);
  } catch {
    console.warn('千问生图预设未能补齐，下次加载时会重试');
  }
}
