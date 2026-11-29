import { describe, it, expect, beforeEach, vi } from 'vitest';
import { readStoredModalityModels, readEffectiveModalityModels, modalityPickerSelections, resolveModalityModelRoute, upstreamModalityModelId, getModalityStorageKey, getDismissedDefaultsKey, MODALITY_STORAGE_KEY_PREFIX, API_PROVIDERS_STORAGE_KEY, noteRemovedDefaultModels } from '@client/shared/models/modalityPreferences';
import { resolveAssistantModelSelection } from './modelPreferences';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { SAVED_PROVIDER_CREDENTIALS_KEY } from '@shared/domain/models/workflowModelStorage';
import { removeRetiredMiniMaxProvider } from './retiredMiniMaxProvider';
import { removeRetiredModelBindings } from './retiredModelBindings';
import { migrateLegacyMetasoProvider } from './legacyMetasoProvider';

const memoryStore = new Map<string, string>();

describe('modalityStorage', () => {
  beforeEach(() => {
    memoryStore.clear();
    const mockStorage = {
      getItem: (key: string) => memoryStore.get(key) ?? null,
      setItem: (key: string, value: string) => {
        memoryStore.set(key, value);
      },
      removeItem: (key: string) => {
        memoryStore.delete(key);
      },
    };
    configureBrowserRuntime({ storage: mockStorage });
    vi.stubGlobal('localStorage', mockStorage);
  });

  it('generates consistent storage keys', () => {
    expect(getModalityStorageKey('image')).toBe(`${MODALITY_STORAGE_KEY_PREFIX}image`);
    expect(getModalityStorageKey('video')).toBe(`${MODALITY_STORAGE_KEY_PREFIX}video`);
    expect(getModalityStorageKey('chat')).toBe(`${MODALITY_STORAGE_KEY_PREFIX}chat`);
  });

  it('updates the old Qianwen channel label and saved model suffix in the video picker', () => {
    const provider = { id: 'qianwen_platform', name: '千问ai平台', baseUrl: 'https://maas.qianwenaiapi.com', apiKey: 'fixture-qwen', providerType: 'dashscope' };
    const video = { id: 'qwen-video', modelId: 'wan3.0-video', name: 'Wan 3.0 · 千问 AI 平台', modality: 'video', channelId: provider.id };
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([provider]));
    memoryStore.set(getModalityStorageKey('video'), JSON.stringify([video]));

    expect(modalityPickerSelections('video')).toMatchObject([
      { entryId: video.id, name: 'Wan 3.0 · 千问创作', provider: '千问创作' },
    ]);
    expect(readStoredModalityModels('video')).toMatchObject([{ id: video.id, channelId: provider.id }]);
    expect(resolveModalityModelRoute('video', video.id)).toMatchObject({
      modelId: video.modelId, baseUrl: provider.baseUrl, apiKey: provider.apiKey,
    });
  });

  it('deletes the former MiniMax provider, credential snapshot and its bindings by ID', () => {
    const expired = { id: 'minimax_official', name: 'MiniMax 官方', baseUrl: 'https://api.minimax.cn', apiKey: 'fixture-old' };
    const manual = { ...expired, id: 'manual_minimax', name: '自定义 MiniMax' };
    const moark = { id: 'moark', name: '模力方舟', baseUrl: 'https://api.moark.com', apiKey: 'fixture-moark' };
    const moarkImage = { id: 'moark-h3', modelId: 'minimax-h3-image', modality: 'image', channelId: moark.id, isCustom: true };
    const oldImage = { ...moarkImage, id: 'img_minimax_h3_image', channelId: expired.id };
    const moarkWorkflow = { id: 'minimax-h3-image', providerId: moark.id, isImage: true };
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([expired, moark, manual]));
    memoryStore.set(SAVED_PROVIDER_CREDENTIALS_KEY, JSON.stringify({ [expired.id]: expired, [moark.id]: moark }));
    memoryStore.set(getModalityStorageKey('image'), JSON.stringify([oldImage, moarkImage]));
    memoryStore.set('custom_models', JSON.stringify([{ ...moarkWorkflow, providerId: expired.id }, moarkWorkflow]));

    removeRetiredMiniMaxProvider();
    removeRetiredMiniMaxProvider();

    expect(JSON.parse(memoryStore.get(API_PROVIDERS_STORAGE_KEY)!)).toEqual([moark, manual]);
    expect(JSON.parse(memoryStore.get(SAVED_PROVIDER_CREDENTIALS_KEY)!)).toEqual({ [moark.id]: moark });
    expect(JSON.parse(memoryStore.get(getModalityStorageKey('image'))!)).toEqual([moarkImage]);
    expect(JSON.parse(memoryStore.get('custom_models')!)).toEqual([moarkWorkflow]);
    expect(modalityPickerSelections('image')).toMatchObject([{ modelId: 'minimax-h3-image', provider: moark.name }]);
  });

  it('returns empty array when storage is empty or invalid', () => {
    expect(readStoredModalityModels('image')).toEqual([]);

    memoryStore.set(getModalityStorageKey('image'), 'invalid json');
    expect(readStoredModalityModels('image')).toEqual([]);

    memoryStore.set(getModalityStorageKey('image'), JSON.stringify({ not: 'an array' }));
    expect(readStoredModalityModels('image')).toEqual([]);
  });

  it('repairs the saved Metaso slot and inherited model addresses before resolving generation routes', () => {
    const old = 'https://api.metaso.cn';
    const current = 'https://metaso.cn';
    const provider = { id: 'saved-mita', baseUrl: old, apiKey: 'fixture-metaso', catalogPath: '/v1/models' };
    const owned = { id: 'owned', baseUrl: 'https://relay.example', apiKey: 'fixture-relay' };
    const video = { id: 'metaso-video', modelId: 'MiniMax-H3', modality: 'video', channelId: provider.id, baseUrl: old, apiKey: provider.apiKey };
    const legacy = { id: 'legacy-h3', providerId: provider.id, customBaseUrl: old };
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([provider, owned]));
    memoryStore.set(getModalityStorageKey('video'), JSON.stringify([video, { ...video, id: owned.id, channelId: owned.id }]));
    memoryStore.set('custom_models', JSON.stringify([legacy]));
    memoryStore.set(SAVED_PROVIDER_CREDENTIALS_KEY, JSON.stringify({ [provider.id]: provider }));

    migrateLegacyMetasoProvider();
    const once = [...memoryStore.entries()];
    migrateLegacyMetasoProvider();
    expect([...memoryStore.entries()]).toEqual(once);
    expect(JSON.parse(memoryStore.get(API_PROVIDERS_STORAGE_KEY)!)).toEqual([
      { ...provider, baseUrl: current, catalogPath: '/api/openai/v1/models' }, owned,
    ]);
    expect(resolveModalityModelRoute('video', video.id)).toMatchObject({ baseUrl: current, apiKey: provider.apiKey });
    expect(resolveModalityModelRoute('video', owned.id).baseUrl).toBe(old);
    expect(JSON.parse(memoryStore.get('custom_models')!)).toEqual([{ ...legacy, customBaseUrl: current }]);
    expect(JSON.parse(memoryStore.get(SAVED_PROVIDER_CREDENTIALS_KEY)!)[provider.id].baseUrl).toBe(current);
  });

  it('correctly reads stored modality models', () => {
    const mockModels = [
      {
        id: 'img_flux_1',
        name: 'Flux Pro',
        modality: 'image',
        vendor: 'flux',
        modelId: 'flux-pro-1.1',
        isCustom: true,
      },
      {
        id: 'img_dalle_1',
        name: 'DALL-E 3',
        modality: 'image',
        vendor: 'openai',
        modelId: 'dall-e-3',
        isDefault: true,
      },
    ];

    memoryStore.set(getModalityStorageKey('image'), JSON.stringify(mockModels));
    const loaded = readStoredModalityModels('image');
    expect(loaded).toHaveLength(2);
    expect(loaded[0].modelId).toBe('flux-pro-1.1');
    expect(loaded[1].modelId).toBe('dall-e-3');
    expect(loaded[1].isDefault).toBe(true);
  });

  it('filters out legacy placeholder items such as un-synced doubao or chat_bytedance', () => {
    const mixedModels = [
      {
        id: 'chat_bytedance',
        name: '豆包',
        modality: 'chat',
        vendor: 'bytedance',
        modelId: 'doubao-pro-vision-32k',
      },
      {
        id: 'chat_real_1',
        name: 'doubao-seed-2-0-pro',
        modality: 'chat',
        vendor: 'bytedance',
        modelId: 'doubao-seed-2-0-pro',
        isCustom: true,
      },
    ];

    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify(mixedModels));
    const loaded = readStoredModalityModels('chat');
    expect(loaded).toHaveLength(1);
    expect(loaded[0].modelId).toBe('doubao-seed-2-0-pro');
    expect(loaded[0].isCustom).toBe(true);
  });

  it('keeps the front picker on custom models until a modality list is saved', () => {
    expect(readEffectiveModalityModels('chat').configured).toBe(false);
    expect(readEffectiveModalityModels('chat').models).toEqual([]);
    expect(modalityPickerSelections('chat')).toBeNull();
    expect(upstreamModalityModelId('chat', 'gpt-5.6-sol')).toBe('gpt-5.6-sol');
  });

  it('shows only the synced modality models bound to enabled channels, including duplicate ids on different channels', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'comfly_gateway', name: 'Comfly', baseUrl: 'https://channel.example', apiKey: 'sk-channel' },
      { id: 'backup_gateway', name: 'Backup', baseUrl: 'https://backup.example', apiKey: 'sk-backup' },
    ]));
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify([
      { id: 'chat_sync_a', name: 'Gateway Fable', modality: 'chat', vendor: 'anthropic', modelId: 'claude-fable-5-2', channelId: 'comfly_gateway' },
      { id: 'chat_sync_b', name: 'Backup Fable', modality: 'chat', vendor: 'anthropic', modelId: 'claude-fable-5-2', channelId: 'backup_gateway' },
      { id: 'chat_unattributed', name: 'Legacy GPT-5', modality: 'chat', vendor: 'openai', modelId: 'gpt-5' },
      { id: 'chat_bytedance', name: '豆包', modality: 'chat', vendor: 'bytedance', modelId: 'doubao-pro' },
    ]));

    const options = modalityPickerSelections('chat');
    const fable = options?.filter((item) => item.modelId === 'claude-fable-5-2');
    expect(fable?.map((item) => item.id)).toEqual(['chat_sync_a', 'chat_sync_b']);
    expect(fable?.map((item) => item.name)).toEqual(['Gateway Fable · Comfly', 'Backup Fable · Backup']);
    expect(options?.some((item) => item.id === 'chat_unattributed')).toBe(false);
    expect(options?.some((item) => item.id === 'chat_bytedance')).toBe(false);
    expect(options?.some((item) => item.entryId === 'chat_openai_gpt')).toBe(false);
    expect(upstreamModalityModelId('chat', 'chat_sync_a')).toBe('claude-fable-5-2');
    expect(upstreamModalityModelId('chat', 'claude-fable-5-2')).toBe('claude-fable-5-2');
  });

  it('keeps a custom route when its upstream model is added to the shipped catalog', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([{ id: 'my-channel' }]));
    memoryStore.set(getModalityStorageKey('video'), JSON.stringify([
      { id: 'saved-video', modelId: 'veo3.1-fast', channelId: 'my-channel', isCustom: true },
    ]));
    const selected = modalityPickerSelections('video')?.filter(item => item.modelId === 'veo3.1-fast');
    expect(selected).toHaveLength(1);
    expect(selected?.[0]).toMatchObject({id:'veo3.1-fast', entryId:'saved-video'});
  });

  it('offers manually configured global models and resolves them with global credentials', () => {
    const modelId = 'vendor/Claude-Configured';
    memoryStore.set('beike_modality_global_config_v1', JSON.stringify({ baseUrl: 'https://global.example', apiKey: 'global-fixture' }));
    memoryStore.set('custom_models', JSON.stringify([{ id: modelId, customBaseUrl: 'https://legacy.example', customApiKey: 'legacy-fixture' }]));
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify([
      { id: 'legacy', modelId: 'gpt-5', isCustom: true },
      { id: 'manual', modelId, useGlobalChannel: true, isCustom: true },
    ]));
    expect(modalityPickerSelections('chat')?.map(item => item.entryId)).toEqual(['manual']);
    expect(resolveModalityModelRoute('chat', modelId)).toMatchObject({ modelId, baseUrl: 'https://global.example', apiKey: 'global-fixture' });
  });

  it('removes retired bindings and defaults while preserving other hidden routes', () => {
    const retired = [
      'gpt-5.6', 'openai/net-gpt-5.6-terra-2026-07-01', 'openai-responses:gpt-5.6-sol',
      'gemini-3.7-flash', 'fal-vision-gemini-3.7-flash', 'anthropic/claude-opus-4-8',
      'claude-opus-5-2026-10-17', 'claude-5.0-sonnet', 'anthropic-claude-fable-5',
      'deepseek-v4.1-flash', 'deepseek-v4.1-flash-0917', 'deepseek-official:deepseek-flash', 'deepseek-r1',
      'mimo-v2.6-pro', 'provider/xiaomi/mimo-v2-pro',
    ];
    const available = ['gpt-6.1-sol', 'gemini-3.8-flash', 'claude-fable-5-1', 'claude-opus-5.10', 'claude-opus-5-5', 'deepseek-v4.1-flash-1017'];
    const models = [...retired, ...available].map((modelId, index) => ({
      id: `chat-entry-${index}`, modelId, name: modelId, modality: 'chat', channelId: 'comfly_gateway', isCustom: true,
    }));
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify(models));
    expect(modalityPickerSelections('chat')?.map(item => item.modelId).sort()).toEqual([...available].sort());
    const [old] = models;
    expect(resolveAssistantModelSelection(old.id)).toBeNull();
    expect(resolveAssistantModelSelection('deepseek-v4.1-flash-1017')).toBe(models.at(-1)?.id);
    expect(resolveModalityModelRoute('chat', old.id).modelId).toBe(old.modelId);
    const keep = models.filter(model => ![
      'openai-responses:gpt-5.6-sol', 'anthropic/claude-opus-4-8', 'deepseek-v4.1-flash',
      'mimo-v2.6-pro', 'provider/xiaomi/mimo-v2-pro',
    ].includes(model.modelId));
    expect(readEffectiveModalityModels('chat')).toMatchObject({ models: keep, persist: keep });
    memoryStore.set('ai_assistant_model', models[2]!.id);
    const retainedImage = { id: 'keep-image-route', modelId: 'gemini-nano-banana-2.1' };
    const retiredImages = [
      { id: 'old-banana-route', modelId: 'fal-ai/nano-banana-pro/edit' },
      { id: 'old-all-route', modelId: 'gpt-image-2-all' },
    ];
    memoryStore.set(getModalityStorageKey('image'), JSON.stringify([retainedImage, ...retiredImages]));
    memoryStore.set('ai_image_gen_model', 'old-banana-route');
    memoryStore.set('custom_models', JSON.stringify([
      { id: 'openai-responses:gpt-5.6-sol' },
      { id: 'deepseek-v4.1-flash-1017' },
    ]));
    removeRetiredModelBindings();
    removeRetiredModelBindings();
    expect(memoryStore.get('ai_assistant_model')).toBeUndefined();
    expect(memoryStore.get('ai_image_gen_model')).toBeUndefined();
    expect(memoryStore.get(getModalityStorageKey('image'))).toBe(JSON.stringify([retainedImage]));
    expect(memoryStore.get('custom_models')).toBe(JSON.stringify([{ id: 'deepseek-v4.1-flash-1017' }]));
    expect(memoryStore.get(getModalityStorageKey('chat'))).toBe(JSON.stringify(keep));
  });

  it('does not offer disabled or removed channels, and keeps the other selection ID stable', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([{id:'paused', enabled:false}, {id:'active'}]));
    memoryStore.set(getModalityStorageKey('image'), JSON.stringify(['paused','active','removed'].map(channelId => ({
      id: 'entry-'+channelId, modelId:'gpt-image-2.6-flare', channelId,
    }))));
    expect(modalityPickerSelections('image')?.filter(item => item.modelId === 'gpt-image-2.6-flare').map(item => item.id)).toEqual(['entry-active']);
  });

  it('does not inject shipped defaults when a saved modality list is empty', () => {
    noteRemovedDefaultModels('image', [{ id: 'img_openai' }], []);
    memoryStore.set(getModalityStorageKey('image'), '[]');
    const read = readEffectiveModalityModels('image');
    expect(read.configured).toBe(true);
    expect(read.models).toEqual([]);
    expect(read.persist).toBeNull();
    expect(modalityPickerSelections('image')).toEqual([]);
    expect(memoryStore.has(getDismissedDefaultsKey('image'))).toBe(true);
  });

  it('keeps only saved channel-bound items in a non-empty list without merging shipped seeds', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org', enabled: true },
    ]));
    const stored = [
      { id: 'chat_google_gemini', name: 'Gemini', modality: 'chat', vendor: 'google', modelId: 'gemini-3-flash-preview-thinking-128' },
      { id: 'chat_deepseek', name: 'DeepSeek', modality: 'chat', vendor: 'deepseek', modelId: 'deepseek-chat' },
      { id: 'chat_sync_a', name: 'Gateway Fable', modality: 'chat', vendor: 'anthropic', modelId: 'claude-fable-5-2', channelId: 'comfly_gateway' },
    ];
    const kept = stored.filter((item) => item.id === 'chat_sync_a');
    noteRemovedDefaultModels('chat', stored, kept);
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify(kept));

    const read = readEffectiveModalityModels('chat');
    expect(read.models.map((item) => item.id)).toEqual(['chat_sync_a']);
    expect(read.persist).toBeNull();

    const options = modalityPickerSelections('chat');
    expect(options?.map((item) => item.entryId)).toEqual(['chat_sync_a']);
  });

  it('keeps a real model named 豆包 when its id is not a placeholder', () => {
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify([
      { id: 'chat_doubao_live', name: '豆包', modality: 'chat', vendor: 'bytedance', modelId: 'doubao-seed-2-0-pro' },
    ]));
    const loaded = readStoredModalityModels('chat');
    expect(loaded.map((item) => item.id)).toContain('chat_doubao_live');
  });

  it('drops invalid placeholders without falling back to shipped defaults', () => {
    noteRemovedDefaultModels('image', [{ id: 'img_openai' }], []);
    memoryStore.set(getModalityStorageKey('image'), JSON.stringify([
      { id: 'img_meta', name: 'Meta', modality: 'image', vendor: 'meta', modelId: 'meta-image' },
    ]));
    const read = readEffectiveModalityModels('image');
    expect(read.configured).toBe(true);
    expect(read.persist).toEqual([]);
    expect(read.models).toEqual([]);
    expect(modalityPickerSelections('image')).toEqual([]);
  });

  it('keeps arbitrary custom BYOK models regardless of built-in catalog whitelist', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'custom_relay', name: '我的自建网关', baseUrl: 'https://relay.custom.example', enabled: true },
    ]));
    memoryStore.set(getModalityStorageKey('image'), JSON.stringify([
      {
        id: 'img_custom_flux',
        name: 'Ideogram V3 Custom',
        modality: 'image',
        vendor: 'ideogram',
        modelId: 'ideogram-v3',
        channelId: 'custom_relay',
        isCustom: true,
      },
      {
        id: 'img_private_lora',
        name: 'My LoRA Checkpoint',
        modality: 'image',
        vendor: 'custom',
        modelId: 'my-private-lora-v2',
        channelId: 'custom_relay',
        isCustom: true,
      },
    ]));

    const selections = modalityPickerSelections('image');
    expect(selections?.map((s) => s.modelId)).toEqual(['ideogram-v3', 'my-private-lora-v2']);
  });
});
