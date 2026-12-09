import { describe, expect, it } from 'vitest';
import { imageCapabilities, imageModelSupportsChannel, isDashScopeBase, isNativeDashscopeImageModel, resolveProviderImageSize } from './imageCapabilities';
import { isMiniMaxH3SelfHostBase } from './videoChannels';
import { getVideoModelById } from './video';
import { referenceAudioAllowed, videoInputIssue, videoResolutionOptions } from './videoCapabilities';

describe('video reference audio capabilities', () => {
  it('rejects unsupported official Grok routes without removing compatible relay modes', () => {
    const input = { model: 'grok-imagine-video-1.5', refMode: 'edit', videos: ['/clip.mp4'] };
    expect(videoInputIssue({ ...input, baseUrl: 'https://api.x.ai/v1' })).toMatchObject({ key: 'grokEdit' });
    expect(videoInputIssue({ ...input, refMode: 'extend', baseUrl: 'https://eu-west-1.api.x.ai/v1' })).toMatchObject({ key: 'grokEdit' });
    expect(videoInputIssue({ ...input, baseUrl: 'https://us.api.x.ai/v1' })).toMatchObject({ key: 'grokRegion' });
    expect(videoInputIssue({ ...input, refMode: 'text', videos: [], baseUrl: 'https://us.api.x.ai/v1' })).toMatchObject({ key: 'grokRegion' });
    expect(videoInputIssue({ ...input, baseUrl: 'https://api.x.ai.example.com/v1' })).toBeNull();
    expect(videoInputIssue({ ...input, baseUrl: 'https://relay.example.com/v1' })).toBeNull();
  });
  it('accepts Grok 1.5 presets separately from partner-only audio files', () => {
    const input = { model: 'grok-imagine-video-1.5', refMode: 'omni', images: ['/product.jpg'], voiceIds: ['eve'], resolution: '720P', audio: true };
    expect(videoInputIssue(input)).toBeNull();
    expect(referenceAudioAllowed(input.model)).toBe(false);
    expect(videoInputIssue({ ...input, voiceIds: [], audios: ['/sample.mp3'] })).toMatchObject({ key: 'grokCustomAudio' });
    expect(videoInputIssue({ ...input, audios: ['/sample.mp3'] })).toMatchObject({ key: 'grokVoiceMix' });
    expect(videoInputIssue({ ...input, audio: false })).toMatchObject({ key: 'grokVoiceAudio' });
    expect(videoInputIssue({ ...input, refMode: 'edit' })).toMatchObject({ key: 'grokVoiceEdit' });
    expect(videoInputIssue({ ...input, model: 'veo3.1' })).toMatchObject({ key: 'grokVoice' });
    expect(videoInputIssue({ ...input, voiceIds: ['eve', 'ara', 'leo', 'rex'] })).toMatchObject({ key: 'grokVoiceLimit' });
    expect(videoInputIssue({ ...input, resolution: '1080P' })).toMatchObject({ key: 'grokResolution' });
    expect(videoResolutionOptions(input.model, 'omni')).toEqual(['480P', '720P']);
    expect(videoResolutionOptions(input.model, 'first_last_frame')).toEqual(['480P', '720P']);
    expect(videoResolutionOptions(input.model, 'text')).toContain('1080P');
  });
  it.each(['viduq4-preview', 'vidu-q4-preview', 'viduq4'])('exposes an audio switch for %s', (model) => {
    expect(getVideoModelById(model)?.audioSupport).toBe('controllable');
  });

  it.each(['doubao-seedance-2.5', 'doubao-seedance-2-5-260628', 'doubao-seedance-2.0-mini', 'doubao-seedance-2-0-fast-260128', 'wan3.0-video', 'viduq4-preview', 'vidu-q4-preview', 'viduq4', 'MiniMax-H3', 'h3', 'provider/MiniMax-H3'])(
    'accepts %s only with an audible omni request', (model) => {
      expect(referenceAudioAllowed(model)).toBe(true);
      expect(videoInputIssue({ model, refMode: 'omni', images: ['/person.jpg'], audios: ['/voice.mp3'], audio: true })).toBeNull();
      expect(videoInputIssue({ model, refMode: 'first_frame', images: ['/person.jpg'], audios: ['/voice.mp3'], audio: true })).toMatchObject({ key: 'audioMode' });
      expect(videoInputIssue({ model, refMode: 'omni', images: ['/person.jpg'], audios: ['/voice.mp3'], audio: false })).toMatchObject({ key: 'audioRequired' });
    },
  );

  it.each(['doubao-seedance-1-0-pro-250528', 'veo3.1', 'kling-video-v3', 'wan3.1-video', 'wan3.5-video', 'unknown-video'])(
    'rejects unsupported %s before its reference audio could be dropped', (model) => {
      expect(referenceAudioAllowed(model)).toBe(false);
      expect(videoInputIssue({ model, refMode: 'omni', images: ['/person.jpg'], audios: ['/voice.mp3'] })).toMatchObject({ key: 'audioUnavailable' });
    },
  );

  it.each([
    ['doubao-seedance-2.5', 10], ['doubao-seedance-2.0-mini', 3], ['wan3.0-video', 5],
    ['viduq4-preview', 3], ['vidu-q4-preview', 3], ['viduq4', 3],
    ['MiniMax-H3', 3], ['h3', 3],
  ] as const)('checks %s audio count without truncation', (model, count) => {
    const audios = Array.from({ length: count }, (_, index) => `/voice-${index}.mp3`);
    expect(videoInputIssue({ model, images: ['/person.jpg'], audios })).toBeNull();
    expect(videoInputIssue({ model, images: ['/person.jpg'], audios: [...audios, '/extra.mp3'] })).toMatchObject({ key: 'audioLimit', params: { count } });
  });

  it('requires accompanying visual media for 2.0, while 2.5 and Wan accept audio-only reference', () => {
    expect(videoInputIssue({ model: 'doubao-seedance-2.0-mini', audios: ['/voice.mp3'] })).toMatchObject({ key: 'seedanceAudio' });
    expect(videoInputIssue({ model: 'doubao-seedance-2.5', audios: ['/voice.mp3'] })).toBeNull();
    expect(videoInputIssue({ model: 'wan3.0-video', audios: ['/voice.mp3'] })).toBeNull();
    expect(videoInputIssue({ model: 'MiniMax-H3', audios: ['/voice.mp3'] })).toBeNull();
  });

  it.each(['viduq4-preview', 'vidu-q4-preview', 'viduq4'])('requires reference images for %s even when audio is present', (model) => {
    expect(videoInputIssue({ model, audios: ['/voice.mp3'] })).toMatchObject({ key: 'imageRequired' });
    expect(videoInputIssue({ model, images: ['/person.jpg'], videos: ['/action.mp4'], audios: ['/voice.mp3'] })).toMatchObject({ key: 'videoUnavailable' });
    expect(videoInputIssue({ model, images: Array.from({ length: 15 }, () => '/image.jpg'), audios: ['/one.mp3', '/two.mp3', '/three.mp3'] })).toBeNull();
    expect(videoInputIssue({ model, images: Array.from({ length: 16 }, () => '/image.jpg'), audios: ['/voice.mp3'] })).toMatchObject({ key: 'imageLimit', params: { count: 15 } });
  });

  it.each([
    ['doubao-seedance-2.0-mini', 9, 2, 1, 12],
    ['doubao-seedance-2.5', 30, 10, 10, 50],
  ] as const)('counts audio in %s combined material limits', (model, imageCount, videoCount, audioCount, total) => {
    const input = { model, images: Array.from({ length: imageCount }, () => '/image.jpg'),
      videos: Array.from({ length: videoCount }, () => '/depth.mp4'), audios: Array.from({ length: audioCount }, () => '/voice.wav') };
    expect(videoInputIssue(input)).toBeNull();
    expect(videoInputIssue({ ...input, videos: [...input.videos, '/extra.mp4'] })).toMatchObject({ key: 'totalLimit', params: { count: total } });
  });

  it('retains existing sound-disabled calls when no audio reference is supplied', () => {
    expect(videoInputIssue({ model: 'veo3.1', refMode: 'first_frame', images: ['/person.jpg'], audio: false })).toBeNull();
  });

  it.each(['MiniMax-H3', 'h3', 'provider/MiniMax-H3'])('validates %s mixed video and voice references together', (model) => {
    const input = { model, images: ['/person.jpg'], videos: ['/action.mp4'], audios: ['/voice.wav'] };
    expect(videoInputIssue(input)).toBeNull();
    expect(videoInputIssue({ ...input, images: Array.from({ length: 10 }, () => '/extra.jpg') })).toMatchObject({ key: 'h3Limit' });
    expect(videoInputIssue({ ...input, videos: Array.from({ length: 4 }, () => '/extra.mp4') })).toMatchObject({ key: 'h3Limit' });
  });
});

describe('imageCapabilities', () => {
  it('limits qwen image models on DashScope to 2K and prompt rewriting', () => {
    const caps = imageCapabilities('qwen-image-3.0-pro', 'dashscope');
    expect(caps.resolutions).toEqual(['1K', '2K']);
    expect(caps.strength).toBe('prompt-extend');
    expect(caps.sendsQuality).toBe(false);
  });

  it('keeps gateway qwen models free of a quality tier', () => {
    const caps = imageCapabilities('qwen-image-max', 'openai', 'https://ai.comfly.org');
    expect(caps.resolutions).toEqual(['1K', '2K', '4K']);
    expect(caps.strength).toBe('none');
    expect(caps.sendsQuality).toBe(false);
    expect(imageCapabilities('qwen-image', 'openai').strength).toBe('none');
    expect(imageCapabilities('flux-pro-max', 'openai').strength).toBe('none');
    expect(imageCapabilities('nano-banana-pro', 'openai').strength).toBe('none');
  });

  it('infers DashScope from the provider host', () => {
    expect(isDashScopeBase('https://maas.qianwenaiapi.com')).toBe(true);
    expect(isDashScopeBase('https://dashscope-intl.aliyuncs.com/api/v1')).toBe(true);
    expect(isDashScopeBase('https://evil-dashscope.example.com')).toBe(false);
    expect(imageCapabilities('qwen-image-3.0', 'openai', 'https://maas.qianwenaiapi.com').resolutions).toEqual(['1K', '2K']);
  });

  it('treats versioned qwen and wan image models as native', () => {
    expect(isNativeDashscopeImageModel('qwen-image-3.0-pro')).toBe(true);
    expect(isNativeDashscopeImageModel('qwen-image-2.0-pro')).toBe(true);
    expect(isNativeDashscopeImageModel('qwen-image-2.1-turbo')).toBe(true);
    expect(isNativeDashscopeImageModel('wan2.6-t2i')).toBe(true);
    expect(isNativeDashscopeImageModel('wan2.7-image-pro')).toBe(true);
    expect(isNativeDashscopeImageModel('qwen-image')).toBe(false);
    expect(isNativeDashscopeImageModel('qwen-image-edit')).toBe(false);
    expect(isNativeDashscopeImageModel('qwen-image-max')).toBe(false);
    expect(isNativeDashscopeImageModel('gpt-image-2')).toBe(false);
  });

  it('gives a quality tier only to gpt-image, exposes xhigh/max on 2.5, and locks suffix models', () => {
    expect(imageCapabilities('gpt-image-2', 'openai')).toMatchObject({
      resolutions: ['1K', '2K', '4K'], strength: 'quality', sendsQuality: true,
      qualities: ['low', 'medium', 'high'], maxReferenceImages: 16,
    });
    expect(imageCapabilities('gpt-image-2.5-flare', 'openai')).toMatchObject({
      resolutions: ['1K', '2K', '4K'], strength: 'quality', sendsQuality: true,
      qualities: ['low', 'medium', 'high', 'xhigh', 'max'], maxReferenceImages: 16,
    });
    expect(imageCapabilities('gemini-3.1-flash-lite-image', 'openai')).toMatchObject({
      resolutions: ['1K'], strength: 'none', sendsQuality: false, maxReferenceImages: 14,
    });
    expect(imageCapabilities('gemini-2.5-flash-image', 'openai')).toMatchObject({
      resolutions: ['1K'], strength: 'none', sendsQuality: false, maxReferenceImages: 3,
    });
    expect(imageCapabilities('openai/gpt-image-2', 'openai').strength).toBe('quality');
    expect(imageCapabilities('gpt-image-2-2k', 'openai')).toMatchObject({ resolutions: ['2K'], strength: 'none', sendsQuality: false });
    expect(imageCapabilities('gpt-image-2-4k', 'openai')).toMatchObject({ resolutions: ['4K'], strength: 'none', sendsQuality: false });
    expect(imageCapabilities('seedream-v5-pro', 'openai')).toMatchObject({ resolutions: ['1K', '2K'], strength: 'none', sendsQuality: false });
    expect(imageCapabilities('doubao-seedream-4-5-251128', 'openai').strength).toBe('none');
  });

  it('hides resolution for grok and allows 4K only on wan2.7 pro', () => {
    expect(imageCapabilities('grok-4.1-image', 'openai').resolutions).toEqual([]);
    expect(imageCapabilities('grok-4.1-image', 'openai').strength).toBe('none');
    expect(imageCapabilities('wan2.7-image-pro', 'dashscope').resolutions).toEqual(['1K', '2K', '4K']);
    expect(imageCapabilities('wan2.7-image', 'dashscope').resolutions).toEqual(['1K', '2K']);
    expect(imageCapabilities('wan2.6-t2i', 'dashscope').resolutions).toEqual(['1K']);
  });

  it('configures Gemini Nano Banana resolutions, aspect ratios, and 14-image reference limit', () => {
    const nb21 = imageCapabilities('gemini-nano-banana-2.1', 'openai');
    expect(nb21.resolutions).toEqual(['1K', '2K', '4K']);
    expect(nb21.aspectRatios).toContain('1:4');
    expect(nb21.aspectRatios).toContain('8:1');
    expect(nb21.maxReferenceImages).toBe(14);

    const pro = imageCapabilities('nano-banana-pro', 'openai');
    expect(pro.resolutions).toEqual(['1K', '2K', '4K']);
    expect(pro.aspectRatios).not.toContain('1:4');
    expect(pro.maxReferenceImages).toBe(14);

    expect(imageCapabilities('gemini-3.1-flash-lite-image', 'openai').resolutions).toEqual(['1K']);
    expect(imageCapabilities('gemini-2.5-flash-image', 'openai').resolutions).toEqual(['1K']);
    expect(imageCapabilities('nano-banana', 'openai').resolutions).toEqual(['1K']);
  });

  it('aligns minimax-h3-image and selfhost qwen-image-2.1-turbo ports and capabilities', () => {
    expect(isMiniMaxH3SelfHostBase('http://127.0.0.1:6006')).toBe(true);
    expect(isMiniMaxH3SelfHostBase('http://localhost:16007/v1')).toBe(true);
    expect(isMiniMaxH3SelfHostBase('http://[::1]:16006')).toBe(true);
    expect(isMiniMaxH3SelfHostBase('https://u1.autodl.com:6007')).toBe(true);
    expect(isMiniMaxH3SelfHostBase('https://u1.seetacloud.com:8443')).toBe(true);
    expect(isMiniMaxH3SelfHostBase('https://api.openai.com/v1')).toBe(false);

    expect(imageModelSupportsChannel('qwen-image-2.1-turbo', 'https://u1.autodl.com:6007', 'minimax_h3')).toBe(true);
    expect(imageModelSupportsChannel('moss-image-sft', 'https://u1.seetacloud.com:8443', 'minimax_h3')).toBe(true);
    expect(imageModelSupportsChannel('flux.2-klein-4b', 'http://127.0.0.1:6006', 'minimax_h3')).toBe(true);
    expect(imageModelSupportsChannel('qwen-image-2.1-turbo', 'https://api.example.com/v1', 'nvidia_selfhost')).toBe(true);
    expect(imageModelSupportsChannel('qwen-image-2.1-turbo', 'https://api.openai.com/v1', 'openai')).toBe(false);

    expect(imageCapabilities('qwen-image-2.1-turbo', 'nvidia_selfhost', 'https://u1.seetacloud.com:8443')).toMatchObject({
      resolutions: ['1K', '2K', '4K'],
      strength: 'none',
      sendsQuality: false,
      supportsLora: true,
      supportsCustomSize: true,
      maxReferenceImages: 4,
    });
    expect(imageCapabilities('moss-image-sft', 'minimax_h3')).toMatchObject({
      resolutions: ['1K', '2K', '4K'],
      strength: 'none',
      sendsQuality: false,
      supportsLora: true,
      supportsCustomSize: true,
      maxReferenceImages: 4,
    });
    expect(imageCapabilities('flux.2-klein-4b', 'minimax_h3')).toMatchObject({
      resolutions: ['1K', '2K', '4K'],
      strength: 'none',
      sendsQuality: false,
      supportsLora: true,
      supportsCustomSize: true,
      maxReferenceImages: 4,
    });
    expect(imageCapabilities('minimax-h3-image', 'minimax_h3')).toMatchObject({
      resolutions: ['1K', '2K', '4K'],
      strength: 'none',
      sendsQuality: false,
      supportsLora: true,
      supportsCustomSize: true,
      maxReferenceImages: 16,
    });
    expect(imageCapabilities('qwen-image-2.1-turbo')).toMatchObject({
      resolutions: ['1K', '2K'],
      strength: 'prompt-extend',
      rewrite: 'toggle',
    });

    for (const m of ['minimax-h3-image', 'moss-image-sft', 'qwen-image-2.1-turbo', 'flux.2-klein-4b']) {
      expect(resolveProviderImageSize(m, '3:4', 'high')).toBe('2400x3200');
      expect(resolveProviderImageSize(m, '1:1', 'high')).toBe('2880x2880');
      expect(resolveProviderImageSize(m, '3:4', 'medium')).toBe('1536x2048');
      expect(resolveProviderImageSize(m, '3:4', 'low')).toBe('960x1280');
    }
  });
});
