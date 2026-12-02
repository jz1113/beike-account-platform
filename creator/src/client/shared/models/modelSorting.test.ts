import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { normalizeReasoningEffort, reasoningCapability } from '@client/shared/models/reasoning';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { configuredTextProtocol, resolveTextProtocol, textModelCapability } from '@shared/domain/models/deepseek';
import { compareModelDisplayOrder } from '@shared/domain/models/modelCatalog';
import { resolveModalityModelRoute } from '@client/shared/models/modalityPreferences';
import {
  GEMINI_EXTENDED_ASPECT_RATIOS,
  GEMINI_STANDARD_ASPECT_RATIOS,
  geminiSupportedAspectRatios,
  geminiSupportedResolutions,
} from '@shared/domain/model-registry/imageModelSpecs';
import { resolveGeminiAspectRatio, resolveGeminiImageSizeTier, resolveGeminiPixelSize } from '@shared/domain/models/model-adapters/image/geminiImageSizes';
import { inferVendorId, getVendorDisplayName } from '@shared/domain/models/modelSorting';
import { formatUserError, unwrapJsonErrorMessage } from '@shared/domain/models/upstreamErrors';
import { reconcileStoredWorkflowDefaults } from '@client/shared/models/modelPreferences';
import { resolveEnabledModelId } from '@shared/domain/models/workflowModelDefaults';
import { repairWorkflowModelsForSettings } from '@client/shared/models/modelPreferences';
import { type WorkflowCapability } from '@shared/domain/models/workflowModels';
import { selectedTextModel, selectedTextProtocol } from '@client/shared/models/modelSelection';

it.each([
  [
    'gemini-4-neon', 'gemini-4-hydrogen', 'gemini-4-argon', 'gpt-6.2-sol',
    'gpt-6.1-terra', 'openai-responses:gpt-6.1-sol', 'claude-fable-5-2', 'claude-haiku-5-5',
    'grok-4.7', 'qwen3.8-max', 'muse-wonder-1.0', 'deepseek-v4.1-flash-1017',
    'kimi-k3.1-pro', 'glm-5.3-flash', 'glm-5.3',
  ],
  [
    'gpt-image-2.6-sunburst', 'gpt-image-2.6-flare', 'gpt-image-2.5-sunburst', 'gpt-image-2.5-flare',
    'gpt-image-2', 'seedream-v5.5', 'doubao-seedream-5-0-flash-260915', 'gemini-nano-banana-2.1',
    'qwen-image-3', 'minimax-h3-image',
  ],
  [
    'doubao-seedance-2.5-flash', 'doubao-seedance-2.5', 'doubao-seedance-2-0-260128', 'doubao-seedance-2-0-fast-260128',
    'doubao-seedance-2.0-mini', 'wan3.0-video', 'wan3.0-video-prime', 'magi-2',
    'minimax-h3-max', 'kling-4.0', 'gemini-omni-1.2-flash', 'viduq4-preview',
  ],
].map(ids => ({ ids })))('keeps catalog family and version order for $ids.0', ({ ids }) => {
  expect(ids.toReversed().sort(compareModelDisplayOrder)).toEqual(ids);
});

describe('modelSorting', () => {
  describe('inferVendorId', () => {
    it('accurately identifies vendors for approved and raw model ids', () => {
      expect(inferVendorId('gpt-5.6-luna')).toBe('openai');
      expect(inferVendorId('claude-opus-5')).toBe('anthropic');
      expect(inferVendorId('gemini-3.8-flash')).toBe('google');
      expect(inferVendorId('grok-4.6')).toBe('xai');
      expect(inferVendorId('deepseek-v4-flash')).toBe('deepseek');
      expect(inferVendorId('doubao-seedance-2.0-mini')).toBe('bytedance');
      expect(inferVendorId('qwen3.8-max')).toBe('alibaba');
      expect(inferVendorId('kling-video-v3')).toBe('kuaishou');
      expect(inferVendorId('vidu-video-2.0')).toBe('vidu');
      expect(inferVendorId('speech-2.8-hd')).toBe('minimax');
      expect(inferVendorId('speech-02-turbo')).toBe('minimax');
      expect(inferVendorId('tts-1-hd')).toBe('openai');
      expect(inferVendorId('fish-speech-1.5')).not.toBe('minimax');
    });

    it('returns human-friendly vendor display names', () => {
      expect(getVendorDisplayName('openai')).toBe('OpenAI');
      expect(getVendorDisplayName('anthropic')).toBe('Anthropic');
      expect(getVendorDisplayName('google')).toBe('Google');
      expect(getVendorDisplayName('xai')).toBe('xAI');
      expect(getVendorDisplayName('deepseek')).toBe('DeepSeek');
    });
  });
});

describe('formatUserError', () => {
  it('turns an upstream deadline into a readable image timeout', () => {
    expect(formatUserError('context deadline exceeded')).toBe('上游生图超时');
    expect(formatUserError('提交响应未确认：context deadline exceeded。请先在上游任务记录核实是否已创建任务，避免重复生成'))
      .toBe('提交响应未确认：上游生图超时。请先在上游任务记录核实是否已创建任务，避免重复生成');
  });

  it('unwraps nested JSON error wrappers from video and image providers', () => {
    const raw = '{"code":"1501","message":"Input material may contain sensitive content: videoUrls[0]. Please replace the material and try again | 用户输入的素材可能包含敏感内容：videoUrls[0]，请更换素材后重试"}';
    expect(unwrapJsonErrorMessage(raw)).toContain('参考视频未通过安全检测');
    expect(unwrapJsonErrorMessage(raw)).not.toContain('"code"');
    expect(formatUserError(raw)).toContain('参考视频未通过安全检测');
  });

  it('unwraps provider JSON followed by a request ID', () => {
    const reason = '当前模型分组没可用源站，请稍后再试';
    const raw = JSON.stringify({ error: { message: reason, type: 'invalid_request_error', retryable: false } });
    expect(formatUserError(`${raw} (request id: fixture-123)`)).toBe(reason);
    expect(formatUserError(`Request failed: ${raw} (request id: fixture-123)`)).toBe(reason);
  });

  it('redacts signed OSS reference URLs and decodes filenames in error messages', () => {
    const truncatedSignedUrl =
      'https://jinzhuo11.oss-cn-beijing.aliyuncs.com/seedance/refs/202610/%E8%A7%86%E9%A2%91%E5%8F%82%E8%80%831.mp4?x-oss-credential=LTAI5t6uxgrYLFmsaBCUc1SX%2F20261031%2Fcn-beijing%2Foss';
    const formattedBare = formatUserError(truncatedSignedUrl);
    expect(formattedBare).toContain('【参考视频：视频参考1.mp4】处理失败');
    expect(formattedBare).not.toContain('x-oss-credential');

    const withReason = `${truncatedSignedUrl}: 视频素材时长超出限制`;
    const formattedWithReason = formatUserError(withReason);
    expect(formattedWithReason).toBe('【参考视频：视频参考1.mp4】: 视频素材时长超出限制');
  });
});

describe('geminiImageSizes', () => {
  it('supports all 14 official aspect ratios on gemini-nano-banana-2.1 and gemini-3.1-flash-image', () => {
    expect(geminiSupportedAspectRatios('gemini-nano-banana-2.1')).toEqual(GEMINI_EXTENDED_ASPECT_RATIOS);
    expect(geminiSupportedAspectRatios('gemini-3.1-flash-image')).toEqual(GEMINI_EXTENDED_ASPECT_RATIOS);
    expect(geminiSupportedAspectRatios('nano-banana-2')).toEqual(GEMINI_EXTENDED_ASPECT_RATIOS);
    for (const ratio of GEMINI_EXTENDED_ASPECT_RATIOS) {
      expect(resolveGeminiAspectRatio('gemini-nano-banana-2.1', ratio)).toBe(ratio);
    }
  });

  it('restricts Pro, Lite, and 2.5 Flash to the 10 standard aspect ratios and maps extreme ratios', () => {
    expect(geminiSupportedAspectRatios('gemini-3-pro-image')).toEqual(GEMINI_STANDARD_ASPECT_RATIOS);
    expect(geminiSupportedAspectRatios('nano-banana-pro')).toEqual(GEMINI_STANDARD_ASPECT_RATIOS);
    expect(geminiSupportedAspectRatios('gemini-3.1-flash-lite-image')).toEqual(GEMINI_STANDARD_ASPECT_RATIOS);
    expect(geminiSupportedAspectRatios('gemini-2.5-flash-image')).toEqual(GEMINI_STANDARD_ASPECT_RATIOS);
    expect(resolveGeminiAspectRatio('nano-banana-pro', '1:8')).toBe('9:16');
    expect(resolveGeminiAspectRatio('nano-banana-pro', '8:1')).toBe('21:9');
  });

  it('omits aspectRatio for auto/default/smart and resolves exact official pixel sizes', () => {
    expect(resolveGeminiAspectRatio('gemini-nano-banana-2.1', 'auto')).toBeUndefined();
    expect(resolveGeminiAspectRatio('gemini-nano-banana-2.1', 'smart')).toBeUndefined();
    expect(resolveGeminiAspectRatio('gemini-nano-banana-2.1', 'default')).toBeUndefined();

    expect(resolveGeminiPixelSize('3:4', 'gemini-nano-banana-2.1', 'low')).toBe('896x1200');
    expect(resolveGeminiPixelSize('3:4', 'gemini-nano-banana-2.1', 'medium')).toBe('1792x2400');
    expect(resolveGeminiPixelSize('3:4', 'gemini-nano-banana-2.1', 'high')).toBe('3584x4800');
    expect(resolveGeminiPixelSize('1:4', 'gemini-nano-banana-2.1', 'high')).toBe('2048x8192');
    expect(resolveGeminiPixelSize('8:1', 'gemini-nano-banana-2.1', 'medium')).toBe('6144x768');
    expect(resolveGeminiPixelSize('3:4', 'nano-banana', 'high')).toBe('864x1184');
  });

  it('enforces uppercase K for image_size and respects Lite / 2.5 Flash resolution limits', () => {
    expect(geminiSupportedResolutions('gemini-nano-banana-2.1')).toEqual(['1K', '2K', '4K']);
    expect(geminiSupportedResolutions('gemini-3.1-flash-lite-image')).toEqual(['1K']);
    expect(geminiSupportedResolutions('gemini-2.5-flash-image')).toEqual(['1K']);
    expect(resolveGeminiImageSizeTier('gemini-nano-banana-2.1', '1k')).toBe('1K');
    expect(resolveGeminiImageSizeTier('gemini-nano-banana-2.1', 'high')).toBe('4K');
    expect(resolveGeminiImageSizeTier('gemini-3.1-flash-lite-image', 'high')).toBe('1K');
    expect(resolveGeminiImageSizeTier('nano-banana', 'high')).toBeUndefined();
    expect(resolveGeminiImageSizeTier('nano-banana-pro', 'high')).toBe('4K');
  });
});

describe('text protocol and thinking capabilities', () => {
  const data = new Map<string, string>();
  const storage = { getItem: (key: string) => data.get(key) ?? null, setItem: (key: string, value: string) => { data.set(key, value); }, removeItem: (key: string) => { data.delete(key); } };
  beforeEach(() => { data.clear(); configureBrowserRuntime({ storage }); vi.stubGlobal('window', { localStorage: storage }); });
  afterEach(() => { configureBrowserRuntime({ storage: null }); vi.unstubAllGlobals(); });

  it('infers native protocols from actual IDs, independently of the channel default', () => {
    expect(resolveTextProtocol('gemini-4-argon')).toBe('gemini');
    expect(resolveTextProtocol('claude-5.5-haiku')).toBe('anthropic');
    expect(resolveTextProtocol('gpt-6-sol')).toBe('openai');
    expect(resolveTextProtocol('claude-5.5-haiku', 'openai')).toBe('openai');
    expect(resolveTextProtocol('my-alias')).toBe('openai');
    expect(textModelCapability('claude-unknown')).toBeUndefined();
  });

  it('preserves explicit and legacy native choices, but does not turn the old Chat Completions default into an override', () => {
    expect(configuredTextProtocol({ apiTemplate: 'gemini' })).toBe('gemini');
    expect(configuredTextProtocol({ apiTemplate: 'anthropic' })).toBe('anthropic');
    expect(configuredTextProtocol({ apiTemplate: 'openai' })).toBe('openai');
    expect(configuredTextProtocol({ apiTemplate: 'chat_completions' })).toBeUndefined();
    expect(configuredTextProtocol({ textProtocol: 'auto', apiTemplate: 'openai' })).toBe('auto');
    const [saved] = repairWorkflowModelsForSettings([{ id: 'gemini-4-argon', channel: 'my-provider', providerId: 'my-provider', name: 'Claude', isCustom: true, apiTemplate: 'gemini', textProtocol: 'openai', customBaseUrl: 'https://example.test', customApiKey: 'test-key' }]);
    expect(saved).toMatchObject({ textProtocol: 'openai', apiTemplate: 'gemini', customBaseUrl: 'https://example.test', customApiKey: 'test-key' });
    data.set('custom_models', JSON.stringify([saved]));
    expect(selectedTextProtocol('gemini-4-argon')).toBe('openai');
  });

  it('resolves duplicate selections to the upstream model while preserving the chosen protocol and credentials', () => {
    data.set('beike_modality_models_v1_chat', JSON.stringify([
      { id: 'route-a', modelId: 'claude-5.5-haiku', name: 'Gemini', modality: 'chat', channelId: 'a' },
      { id: 'route-b', modelId: 'claude-5.5-haiku', name: 'Gemini', modality: 'chat', channelId: 'b', textProtocol: 'openai' },
    ]));
    data.set('beike_api_providers_v2', JSON.stringify([{ id: 'a', baseUrl: 'https://a.test', apiKey: 'a' }, { id: 'b', baseUrl: 'https://b.test', apiKey: 'b' }]));
    expect(selectedTextModel('route-b').modelId).toBe('claude-5.5-haiku');
    expect(selectedTextProtocol('route-a')).toBe('anthropic');
    expect(selectedTextProtocol('route-b')).toBe('openai');
    expect(resolveModalityModelRoute('chat', 'route-b')).toMatchObject({ textProtocol: 'openai', baseUrl: 'https://b.test', apiKey: 'b' });
    expect(resolveModalityModelRoute('image', 'gemini-image')).not.toHaveProperty('textProtocol');
  });

  it('selects the native model protocol when the model protocol is automatic', () => {
    data.set('beike_modality_models_v1_chat', JSON.stringify([
      { id: 'chat-auto', modelId: 'gemini-3-flash', name: 'Gemini via relay', modality: 'chat', channelId: 'auto-channel', textProtocol: 'auto' },
    ]));
    data.set('beike_api_providers_v2', JSON.stringify([
      { id: 'auto-channel', baseUrl: 'https://auto-channel.example', apiKey: 'key', providerType: 'openai' },
    ]));
    expect(resolveModalityModelRoute('chat', 'chat-auto').textProtocol).toBe('gemini');
  });

  it('shows Argon levels and Haiku adaptive effort only on the supported protocol', () => {
    expect(reasoningCapability('gemini-4-argon').levels).toEqual(['low', 'medium', 'high']);
    expect(normalizeReasoningEffort('claude-haiku-5-5', 'xhigh')).toBe('xhigh');
    expect(normalizeReasoningEffort('claude-haiku-5-5', 'max')).toBe('max');
    expect(normalizeReasoningEffort('claude-sonnet-4-6', 'max')).toBe('max');
    expect(normalizeReasoningEffort('claude-sonnet-4-6', 'xhigh')).toBe('high');
    expect(normalizeReasoningEffort('gemini-3-pro-preview', 'medium')).toBe('high');
    expect(normalizeReasoningEffort('gemini-4-argon', 'xhigh')).toBe('high');
    expect(reasoningCapability('claude-5.5-haiku').levels).toEqual([]);
    expect(reasoningCapability('openai-responses:gemini-4-argon').levels).toEqual([]);
    expect(reasoningCapability('claude-haiku-5-5', 'openai').levels).toEqual([]);
    expect(reasoningCapability('deepseek-official:deepseek-flash').levels).toEqual(['low', 'high', 'xhigh', 'max']);
    expect(reasoningCapability('gpt-6-astra').levels).toEqual(['low', 'medium', 'high', 'xhigh', 'max']);
    expect(reasoningCapability('glm-5.3-flash').levels).toEqual(['low', 'medium', 'high']);
    expect(normalizeReasoningEffort('glm-5.3-flash', undefined)).toBe('low');
    expect(normalizeReasoningEffort('glm-5.3-flash', 'high')).toBe('high');
    expect(normalizeReasoningEffort('glm-5.3', undefined)).toBe('medium');
    expect(reasoningCapability('claude-unknown').levels).toEqual([]);
  });

  it('uses the real selected model and does not infer capabilities from a display name', () => {
    data.set('custom_models', JSON.stringify([{ id: 'unknown-alias', name: 'Claude 5.5 Haiku', textProtocol: 'anthropic' }]));
    expect(reasoningCapability('unknown-alias').levels).toEqual([]);
    data.set('custom_models', JSON.stringify([{ id: 'claude-5.5-haiku', routeId: 'my-haiku-route', textProtocol: 'openai' }]));
    expect(reasoningCapability('my-haiku-route').levels).toEqual([]);
  });
});

describe('workflowModelDefaults', () => {
  describe('resolveEnabledModelId bidirectional prefix compatibility', () => {
    it('matches bare model ID to openai-responses prefixed route model without falling back', () => {
      const models = [
        { id: 'openai-responses:gpt-5.4-mini' },
        { id: 'openai-responses:gpt-6.2-sol' },
      ];
      const resolved = resolveEnabledModelId('gpt-6.2-sol', models);
      expect(resolved).toBe('openai-responses:gpt-6.2-sol');
    });

    it('matches prefixed route model to bare model ID', () => {
      const models = [
        { id: 'gpt-5.4-mini' },
        { id: 'gpt-6.2-sol' },
      ];
      const resolved = resolveEnabledModelId('openai-responses:gpt-6.2-sol', models);
      expect(resolved).toBe('gpt-6.2-sol');
    });
  });

  it('initializes vision and assistant with default model even when another model is listed first', () => {
    const data = new Map<string, string>();
    const storage = {
      getItem: (key: string) => data.get(key) ?? null,
      setItem: (key: string, value: string) => { data.set(key, value); },
      removeItem: (key: string) => { data.delete(key); },
    };
    const models: WorkflowCapability[] = ['gpt-5.4-mini', 'gpt-6.2-sol'].map(id => ({
      id, channel: 'openai', enabled: true, isMultimodal: true, isAssistant: true,
    }));
    const defaults = reconcileStoredWorkflowDefaults(models, storage);
    expect(defaults.vision).toBe('openai-responses:gpt-6.2-sol');
    expect(defaults.assistant).toBe('openai-responses:gpt-6.2-sol');
    expect(storage.getItem('ai_multimodal_model')).toBe(defaults.vision);
    expect(storage.getItem('ai_assistant_model')).toBe(defaults.assistant);
  });

  it('preserves openai channel models in assistant defaults without falling back', () => {
    const memoryStore: Record<string, string> = {
      ai_assistant_model: 'gpt-6.2-sol',
      beike_assistant_selected_model: 'gpt-6.2-sol',
    };

    const mockStorage = {
      getItem: (key: string) => memoryStore[key] ?? null,
      setItem: (key: string, value: string) => { memoryStore[key] = value; },
      removeItem: (key: string) => { delete memoryStore[key]; },
      clear: () => { Object.keys(memoryStore).forEach((k) => delete memoryStore[k]); },
    };

    const models: WorkflowCapability[] = [
      {
        id: 'gpt-5.4-mini',
        channel: 'openai',
        enabled: true,
        isMultimodal: true,
        isAssistant: true,
      },
      {
        id: 'gpt-6.2-sol',
        channel: 'openai',
        enabled: true,
        isMultimodal: true,
        isAssistant: true,
      },
      {
        id: 'deepseek-v4.1-flash-1017',
        channel: 'deepseek',
        enabled: true,
        isMultimodal: true,
        isAssistant: true,
      },
    ];

    const result = reconcileStoredWorkflowDefaults(models, mockStorage);
    expect(result.assistant).toBe('openai-responses:gpt-6.2-sol');
    expect(mockStorage.getItem('beike_assistant_selected_model')).toBe('openai-responses:gpt-6.2-sol');
  });
});
