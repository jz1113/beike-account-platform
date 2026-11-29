import { beforeEach, describe, expect, it, vi } from 'vitest';
import { buildGenerationPromptBatch, type BatchGenerationSettings } from './buildGenerationPromptBatch';
import { prepareAssistantImagePrompt, prepareBatchVideoPrompt } from './batchReferences';
import { extractGenerationPrompts, type GenerationPromptEntry } from '@shared/domain/assistant/generationPrompts';

vi.mock('@client/shared/models/modalityPreferences', async (importOriginal) => ({
  ...await importOriginal<typeof import('@client/shared/models/modalityPreferences')>(),
  upstreamModalityModelId: (_kind: string, id: string) => id === 'image-channel' ? 'gpt-image-2' : id,
  modalityPickerSelections: (kind: string) => kind === 'image'
    ? [
        { id: 'image-channel', name: '图片渠道', modelId: 'gpt-image-2' },
        { id: 'nano-banana-2', name: 'Nano Banana 2', modelId: 'nano-banana-2' },
      ]
    : [
        { id: 'doubao-seedance-2.0-mini', name: '视频渠道', modelId: 'doubao-seedance-2.0-mini' },
        { id: 'magi-2', name: 'MAGI-2', modelId: 'magi-2' },
      ],
}));

const settings: BatchGenerationSettings = {
  imageModel: 'image-channel', imageAspect: '3:4', imageQuality: 'high',
  videoModel: 'doubao-seedance-2.0-mini', videoAspect: '9:16', videoResolution: '480P', videoDuration: 5, videoRefMode: 'text',
};
const image: GenerationPromptEntry = { id: 'entry-1', title: '封面', prompt: '自然光影，产品居中', mediaType: 'image', aspect: '3:4' };

beforeEach(() => {
  const values = new Map<string, string>();
  vi.stubGlobal('localStorage', { getItem: (key: string) => values.get(key) || null, setItem: (key: string, value: string) => values.set(key, value), removeItem: (key: string) => values.delete(key) });
});

describe('batch generation task preparation', () => {
  it('applies each Sand deliverable’s format and keeps reference or shot specs out of inherited output settings', () => {
    const prompts = [
      '海浪退下 --rt=21:9 --dur 12',
      '第一镜头时长2秒，参考图比例4:3；总时长8秒，成片画幅9:16。',
      '源视频时长12秒，原片画幅16:9。镜头一，时长2秒，比例1:1。',
      '全景定格 --ar 4:3 --duration=10',
    ];
    const entries = extractGenerationPrompts(prompts.map(prompt => ['~~~text', prompt, '~~~'].join('\n')).join('\n'));
    const tasks = buildGenerationPromptBatch(entries, [],
      { ...settings, videoModel: 'magi-2', videoAspect: '3:4', videoDuration: 7 });
    expect(tasks.map(task => [task.size, task.videoDuration])).toEqual([['21:9', 12], ['9:16', 8], ['3:4', 7], ['4:3', 10]]);
    expect(tasks.map(task => task.prompt)).toEqual(prompts);
    expect(tasks.every(task => task.model === 'magi-2' && task.videoResolution === '1080P')).toBe(true);
    expect(buildGenerationPromptBatch([entries[2]], [], { ...settings, videoModel: 'magi-2', videoAspect: 'adaptive', videoDuration: -1 })[0])
      .toMatchObject({ size: '16:9', videoDuration: 5 });
  });
  it('creates unique IDs in the same millisecond and preserves model routes', () => {
    vi.spyOn(Date, 'now').mockReturnValue(1000);
    const a = buildGenerationPromptBatch([image, { ...image, id: 'entry-2' }], [], settings);
    const b = buildGenerationPromptBatch([image], [], settings);
    expect(new Set([...a, ...b].map(task => task.id)).size).toBe(3);
    expect(a[0].batchId).toBe(a[1].batchId);
    expect(a[0]).toMatchObject({ model: 'gpt-image-2', modelRouteKey: 'image-channel', mediaType: 'image', progress: '0%' });
    vi.restoreAllMocks();
  });
  it('supports different image and video prompts in the same batch', () => {
    const tasks = buildGenerationPromptBatch([image, { id: 'video', title: '视频', prompt: '镜头缓慢向前', mediaType: 'video', duration: 5 }], [], settings);
    expect(tasks.map(task => task.mediaType)).toEqual(['image', 'video']);
    expect(tasks[1]).toMatchObject({ videoDuration: 5, videoRefMode: 'text', videoResolution: '480P' });
  });
  it('changes GPT generation quality independently of pixel dimensions and preserves the Gemini 512px choice', () => {
    const [standard] = buildGenerationPromptBatch([image], [], { ...settings, imageQuality: 'medium', imageQualityTier: 'high' });
    const [draft] = buildGenerationPromptBatch([image], [], { ...settings, imageQuality: 'medium', imageQualityTier: 'low' });
    expect(draft).toMatchObject({ size: standard.size, quality: 'medium', imageQuality: 'low' });
    const [gemini] = buildGenerationPromptBatch([image], [], { ...settings, imageModel: 'nano-banana-2', imageQuality: '512px' });
    expect(gemini).toMatchObject({ quality: '512px', size: '448x600' });
    expect(gemini.imageQuality).toBeUndefined();
  });
  it('uses valid output parameters for older Seedance Mini drafts and preserves mute', () => {
    const [task] = buildGenerationPromptBatch([
      { ...image, id: 'video', mediaType: 'video', aspect: '9:16', duration: 30 },
    ], [], { ...settings, videoResolution: '1080P', videoGenerateAudio: false });
    expect(task).toMatchObject({ size: '9:16', videoDuration: 15, videoResolution: '480P', generateAudio: false });
  });
  it('validates every item and never returns a partial batch', () => {
    expect(() => buildGenerationPromptBatch([image, { ...image, id: 'missing', prompt: '参考 @图片3' }], [], settings)).toThrow('@图片3');
    expect(() => buildGenerationPromptBatch([image], [], { ...settings, imageModel: 'disabled-channel' })).toThrow('未启用');
  });
  it('checks first/last frame requirements instead of substituting media', () => {
    const video = { ...image, mediaType: 'video' as const };
    expect(() => buildGenerationPromptBatch([video], [{ type: 'image', url: 'https://example.com/a.jpg' }], { ...settings, videoRefMode: 'first_last_frame' })).toThrow('两张图片');
  });
  it('uses the assigned frame roles when the prompt mentions the tail first', () => {
    const first = 'https://example.com/first.png';
    const last = 'https://example.com/last.png';
    const media = [{ type: 'image' as const, url: last }, { type: 'image' as const, url: first }];
    const draft = { ...image, mediaType: 'video' as const, prompt: '停在 @图片1，由 @图片2 缓慢推进', frameIndexes: { first: 1, last: 0 } };
    const [task] = buildGenerationPromptBatch([draft], media, settings);
    expect(task).toMatchObject({ prompt: '停在 尾帧，由 首帧 缓慢推进', videoRefMode: 'first_last_frame',
      referenceImages: [first, last], firstFrameImage: first, lastFrameImage: last });
    expect(buildGenerationPromptBatch([draft], media, settings, false)[0].videoRefMode).toBe('first_last_frame');
    expect(() => buildGenerationPromptBatch([{ ...draft, frameIndexes: { first: 1, last: 1 } }], media, settings)).toThrow('两张不同');
    expect(() => buildGenerationPromptBatch([draft], media, { ...settings, videoModel: 'viduq4-preview' }, false)).toThrow('支持首尾帧');
  });
  it('rejects duplicates and dependent tasks', () => {
    expect(() => buildGenerationPromptBatch([image, image], [], settings)).toThrow('重复');
    expect(() => buildGenerationPromptBatch([{ ...image, prompt: '使用上面生成的图片', issue: '依赖未补齐' }], [], settings)).toThrow('依赖未补齐');
  });
});

describe('original reference numbering', () => {
  const media = [{ type: 'image' as const, url: 'https://example.com/one.jpg' }, { type: 'video' as const, url: 'https://example.com/ref.mp4' }, { type: 'image' as const, url: 'https://example.com/two.jpg' }];
  it('renumbers image references without replacing video posters', () => {
    expect(prepareAssistantImagePrompt('@图片3', media)).toEqual({ prompt: '@图片1', urls: [media[2].url] });
    expect(() => prepareAssistantImagePrompt('@图片2', media)).toThrow('@图片2');
  });
  it('numbers video and image references independently and preserves explicit selection', () => {
    expect(prepareBatchVideoPrompt('@图片2 与 @视频1', media, [1, 2])).toMatchObject({ prompt: '@图片1 与 @视频1', urls: [media[2].url, media[1].url] });
    expect(() => prepareBatchVideoPrompt('@图片1', media, [2])).toThrow('勾选');
  });
});
