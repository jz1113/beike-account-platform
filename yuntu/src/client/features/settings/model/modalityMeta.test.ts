import { describe, expect, it } from 'vitest';
import { inferVendorFromModelId, modalityVendorId, orderedModalityVendors, type ModalityKind } from './modalityMeta';
import { canonicalModelId, getSelectableModel, isSelectableVoiceModel } from '@shared/domain/models/modelCatalog';

function findVendorOption(kind: ModalityKind, vendorId: string) {
  return orderedModalityVendors(kind).find(vendor => vendor.id === vendorId);
}

describe('modalityMeta vendor inference', () => {
  it('identifies vendors accurately even when requested from image modality', () => {
    const cases = [
      { id: 'claude-fable-5', expectedVendor: 'anthropic', expectedName: 'Anthropic' },
      { id: 'claude-haiku-4-5-20250929', expectedVendor: 'anthropic', expectedName: 'Anthropic' },
      { id: 'claude-opus-4-7', expectedVendor: 'anthropic', expectedName: 'Anthropic' },
      { id: 'claude-opus-5', expectedVendor: 'anthropic', expectedName: 'Anthropic' },
      { id: 'claude-sonnet-5', expectedVendor: 'anthropic', expectedName: 'Anthropic' },
      { id: 'deepseek-v4-flash', expectedVendor: 'deepseek', expectedName: 'DeepSeek' },
      { id: 'deepseek-v4.1-flash', expectedVendor: 'deepseek', expectedName: 'DeepSeek' },
      { id: 'flux', expectedVendor: 'flux', expectedName: 'Flux' },
      { id: 'flux-pro-max', expectedVendor: 'flux', expectedName: 'Flux' },
      { id: 'kimi-k3', expectedVendor: 'moonshot', expectedName: 'Moonshot' },
      { id: 'MiniMax-H3', expectedVendor: 'minimax', expectedName: 'MiniMax' },
      { id: 'omni_flash-10s', expectedVendor: 'google', expectedName: 'Google' },
      { id: 'viduq3', expectedVendor: 'vidu', expectedName: 'Vidu' },
      { id: 'viduq3-mix', expectedVendor: 'vidu', expectedName: 'Vidu' },
      { id: 'viduq3-pro', expectedVendor: 'vidu', expectedName: 'Vidu' },
      { id: 'viduq3-turbo', expectedVendor: 'vidu', expectedName: 'Vidu' },
      { id: 'z-image-turbo', expectedVendor: 'qwen', expectedName: 'Qwen' },
      { id: 'sora-2', expectedVendor: 'openai', expectedName: 'OpenAI' },
      { id: 'sora-2-pro', expectedVendor: 'openai', expectedName: 'OpenAI' },
      { id: 'veo3.1', expectedVendor: 'google', expectedName: 'Google' },
      { id: 'veo3.1-fast', expectedVendor: 'google', expectedName: 'Google' },
      { id: 'topaz-video-upscale', expectedVendor: 'topaz', expectedName: 'Topaz 超分' },
    ];

    for (const item of cases) {
      const vendorId = inferVendorFromModelId(item.id, 'image');
      expect(vendorId).toBe(item.expectedVendor);
      const option = findVendorOption('video', vendorId) || findVendorOption('image', vendorId);
      expect(option?.name).toBe(item.expectedName);
    }
  });

  it('uses one model vendor even when an older route saved the relay as the vendor', () => {
    expect(modalityVendorId('chat', { modelId: 'openai/claude-opus-5', vendor: 'openai' })).toBe('anthropic');
    expect(modalityVendorId('video', { modelId: 'bytedance/seedance-2.5/flash', vendor: 'fal' })).toBe('bytedance');
    expect(modalityVendorId('voice', { modelId: 'vendor/private-id', vendor: 'custom' })).toBe('other');
    expect(findVendorOption('voice', 'elevenlabs')?.name).toBe('ElevenLabs');
  });

  it('correctly normalizes vendors by stripping platform wrappers like fal-ai', () => {
    expect(inferVendorFromModelId('fal-ai/hunyuan-video', 'video')).toBe('hunyuan');
    expect(inferVendorFromModelId('wan2.1-t2v-14b', 'video')).toBe('qwen');
    expect(inferVendorFromModelId('speech-01-hd', 'voice')).toBe('minimax');
  });
});

describe('multimodal registered catalog', () => {
  it.each([
    ['gpt-6.2-sol', 'gpt-5.6-sol'],
    ['net-gpt-6.1-sol', 'gpt-6-luna'],
    ['gpt-6.1-terra', 'llama-3.2-vision'],
    ['gemini-4-neon', 'gemini-3.8-flash'],
    ['gemini-4-hydrogen', 'gemini-3.7-flash-thinking-low'],
    ['gemini-4-argon', 'gemini-2.5-pro'],
    ['gemini-4-hydrogen-thinking-low', 'gemini-3.8-flash-thinking-medium'],
    ['claude-fable-5-2', 'claude-opus-4-8'],
    ['claude-haiku-5-5', 'claude-opus-5-5'],
    ['grok-4.7', 'grok-4.6'],
    ['muse-wonder-1.0', 'muse-image'],
    ['deepseek-v4.1-flash-1017', 'deepseek-v4.1-flash'],
    ['kimi-k3.1-pro', 'kimi-k3.1-pro-highspeed'],
    ['qwen3.8-max', 'qwen3.8-turbo'],
    ['glm-5.3-flash', 'mimo-v2.6-pro'],
    ['glm-5.3', 'glm-5.2'],
  ])('includes %s and excludes %s', (included, excluded) => {
    expect(Boolean(getSelectableModel(included, 'multimodal'))).toBe(true);
    expect(Boolean(getSelectableModel(excluded, 'multimodal'))).toBe(false);
  });
});

describe('image registered catalog', () => {
  it.each([
    ['gpt-image-2.6-flare', 'gpt-image-2.6'],
    ['gpt-image-2.6-sunburst', 'gpt-image-2.6-pro'],
    ['gpt-image-2.5-flare', 'gpt-image-2.5-flare-2k'],
    ['gpt-image-2.5-sunburst', 'gpt-image-2.5-sunburst-4k'],
    ['gpt-image-2', 'gpt-image-2-all'],
    ['gpt-image-2', 'gpt-image-2-4k'],
    ['gemini-nano-banana-2.1', 'gemini-3.1-flash-image-preview'],
    ['nano-banana-2.1', 'nano-banana-pro'],
    ['nano-banana-2.1-preview', 'nano-banana-lite'],
    ['minimax-h3-image', 'minimax-h3-max'],
    ['seedream-v5.5', 'doubao-seedream-4-5-251128'],
    ['doubao-seedream-5-0-flash-260915', 'doubao-seedream-5-0-260128'],
    ['dola-seedream-5.0-flash', 'seedream-4.0'],
    ['seedream-v5-flash', 'grok-4.2-image'],
    ['qwen-image-3', 'wan2.7-image'],
  ])('includes %s and excludes %s', (included, excluded) => {
    expect(Boolean(getSelectableModel(included, 'image'))).toBe(true);
    expect(Boolean(getSelectableModel(excluded, 'image'))).toBe(false);
  });
});

function canonicalVideoId(modelId: string): string {
  return canonicalModelId(modelId.replace(/^net-/i, '')).toLowerCase();
}

describe('video registered catalog', () => {
  it.each([
    ['kling-video-4.0', 'kling-4.0'],
    ['magi2', 'magi-2'],
    ['vidu-q4', 'viduq4-preview'],
    ['doubao-seedance-2-0-mini', 'doubao-seedance-2.0-mini'],
  ])('recognizes %s as a channel alias of %s', (alias, standard) => {
    expect(Boolean(getSelectableModel(alias, 'video'))).toBe(true);
    expect(canonicalVideoId(alias)).toBe(canonicalVideoId(standard));
  });

  it.each([
    ['wan3.0-video', 'wan3.0-video-prime'],
    ['doubao-seedance-2.5-flash', 'doubao-seedance-2.5'],
    ['doubao-seedance-2-0-260128', 'doubao-seedance-2-0-fast-260128', 'doubao-seedance-2.0-mini'],
    ['gemini-omni-1.2-flash', 'magi-2', 'kling-4.0', 'minimax-h3-max', 'viduq4-preview'],
  ].map((ids) => [ids]))('keeps distinct video specs %j', (ids) => {
    expect(ids.every((id) => Boolean(getSelectableModel(id, 'video')))).toBe(true);
    expect(new Set(ids.map(canonicalVideoId)).size).toBe(ids.length);
  });

  it('deduplicates gateway aliases while keeping different specs separate', () => {
    expect(canonicalVideoId('net-vidu-q4-preview')).toBe(canonicalVideoId('viduq4-preview'));
    expect(canonicalVideoId('kling-video-4.0')).toBe(canonicalVideoId('kling-4.0'));
    expect(canonicalVideoId('wan3.0-video')).not.toBe(canonicalVideoId('wan3.0-video-prime'));
  });

  it('keeps the active 1.2 Fal release selectable and excludes retired aliases', () => {
    expect(getSelectableModel('omni_flash-10s', 'video')).toBeUndefined();
    expect(getSelectableModel('cloud:google/gemini-omni-1.1-flash', 'video')).toBeUndefined();
    expect(getSelectableModel('gemini-omni-1.1-flash', 'video')).toBeUndefined();
    expect(getSelectableModel('gemini-omni-1.2-flash', 'video')?.id).toBe('gemini-omni-1.2-flash');
  });

  it.each([
    ['gemini-omni-1.2-flash', 'gemini-omni-1.1-flash'],
    ['wan3.0-video', 'wan2.7-video'],
    ['wan3.0-video-prime', 'veo3.1-fast'],
    ['magi-2', 'sora-2'],
    ['kling-4.0', 'kling-4.0-flash'],
    ['minimax-h3-max', 'minimax-h3-image'],
    ['doubao-seedance-2.5-flash', 'doubao-seedance-1.5'],
    ['doubao-seedance-2-0-260128', 'veo3.1-components'],
    ['viduq4-preview', 'viduq3-pro'],
    ['net-vidu-q4-preview', 'grok-imagine-video-1.5'],
  ])('includes %s and excludes %s', (included, excluded) => {
    expect(Boolean(getSelectableModel(included, 'video'))).toBe(true);
    expect(Boolean(getSelectableModel(excluded, 'video'))).toBe(false);
  });
});

describe('voice registered catalog', () => {
  it.each([
    'speech-2.8-hd',
    'minimax-speech-2.8-turbo',
    'cosyvoice-v3',
    'eleven_v3',
    'gpt-4o-mini-tts',
    'doubao-tts',
    'grok-voice',
  ])('keeps legacy voice model %s retired after convergence', (legacyId) => {
    expect(isSelectableVoiceModel(legacyId)).toBe(false);
  });

  it('retains OpenAI dated image snapshots in image registered catalog', () => {
    expect(Boolean(getSelectableModel('gpt-image-2.5-sunburst-2026-09-08', 'image'))).toBe(true);
    expect(Boolean(getSelectableModel('gpt-image-2.6-flare-2026-10-01', 'image'))).toBe(true);
  });
});
