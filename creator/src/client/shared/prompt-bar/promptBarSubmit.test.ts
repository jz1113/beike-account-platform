import { afterEach, describe, expect, it, vi } from 'vitest';
import { prepareGenerationAttempt } from '@client/shared/media/generationAttempt';
import { isTaskVideoReference } from '@client/shared/media/mediaHelper';
import { registerRefMediaKind, unregisterRefMedia } from '@client/shared/media/refMediaRegistry';
import { resolvePromptPlaceholder } from './promptBarDisplay';
import { buildPromptBarGenerationTasks, buildPromptBarSubjects, canSubmitPromptBar, type PromptBarSubmitInput } from './promptBarSubmit';
import { AUDIO_REFERENCE_ERROR, SKILL_REQUIRES_AGENT_MODE_ERROR } from './promptBarValidation';

afterEach(() => vi.unstubAllGlobals());

function input(currentView: string): PromptBarSubmitInput {
  return {
    quickGenMode: 'image',
    quickPrompt: '一只猫',
    quickRefImages: [],
    activeSubjects: [],
    allSubjects: [],
    quickVideoRefMode: 'omni',
    quickVideoFirstFrame: null,
    quickVideoLastFrame: null,
    quickVideoMultiFrames: [],
    quickCount: 1,
    quickVideoCount: 1,
    quickModel: 'gpt-image-2',
    quickVideoModel: 'seedance',
    quickAudioModel: 'speech-2.8-hd',
    sizeStr: '1024x1024',
    quickQuality: 'medium',
    quickVideoAspectId: '1:1',
    quickVideoResolution: '720P',
    quickVideoDuration: 5,
    currentView,
    hasImageModels: true,
    hasVideoModels: true,
    hasAudioModels: true,
    assistantModel: 'gpt-6-luna',
    quickDepthStyle: 'mocap',
    quickDepthQuality: 'standard',
  };
}

describe('buildPromptBarGenerationTasks session', () => {
  it.each(['image', 'video'] as const)('resolves canvas node pills against the submitted %s references', (mode) => {
    const portrait = '/storage/portrait.jpg';
    const other = '/storage/other.jpg';
    const draft = {
      ...input('canvas'), quickGenMode: mode, quickVideoModel: 'doubao-seedance-2.0-mini',
      quickVideoAspectId: '16:9', quickVideoResolution: '480P', sizeStr: '3840x2160',
      quickPrompt: '以 @["canvas-node:person","图片1"] 为唯一人物参考。',
      quickRefImages: [other, portrait],
      allSubjects: [{ id: 'canvas-node:person', name: '图片2', url: portrait }],
    };
    const result = buildPromptBarGenerationTasks(draft);
    expect(result.ok && result.tasks[0]).toMatchObject({
      prompt: '以 @图片2 为唯一人物参考。', referenceImages: [other, portrait],
    });
    const disconnected = buildPromptBarGenerationTasks({
      ...draft, quickRefImages: [other], allSubjects: [{ id: 'canvas-node:other', name: '图片1', url: other }],
    });
    expect(disconnected).toMatchObject({
      ok: false, error: expect.stringContaining('@图片1'),
      issue: { key: 'promptBar.referenceMedia.mentions.unavailable', params: { name: '图片1' } },
    });
  });

  it('assigns distinct task and batch identities to simultaneous submissions', () => {
    const clock = vi.spyOn(Date, 'now').mockReturnValue(42);
    try {
      for (const quickGenMode of ['agent', 'image', 'audio'] as const) {
        const first = buildPromptBarGenerationTasks({ ...input('home'), quickGenMode });
        const second = buildPromptBarGenerationTasks({ ...input('home'), quickGenMode });
        expect(first.ok && first.tasks[0].createdAt).toBe(42);
        expect(second.ok && second.tasks[0].createdAt).toBe(42);
        if (!first.ok || !second.ok) throw new Error('Expected two valid submissions');
        expect(first.tasks[0].id).not.toBe(second.tasks[0].id);
        expect(first.tasks[0].batchId).not.toBe(second.tasks[0].batchId);
      }
    } finally {
      clock.mockRestore();
    }
  });

  it('does not build an Agent task with a missing or disabled model', () => {
    const draft: PromptBarSubmitInput = { ...input('home'), quickGenMode: 'agent' };
    for (const invalid of [{ ...draft, assistantModel: '' }, { ...draft, hasAgentModel: false }]) {
      expect(canSubmitPromptBar(invalid)).toBe(false);
      expect(buildPromptBarGenerationTasks(invalid)).toEqual({ ok: false, error: '请先配置并选择可用的对话模型' });
    }
  });
  it('rejects a retained video reference when the draft is switched to image generation', () => {
    const clip = '/storage/library/opaque-clip';
    registerRefMediaKind(clip, 'video');
    try {
      const draft = { ...input('home'), quickRefImages: [clip] };
      expect(canSubmitPromptBar(draft)).toBe(false);
      expect(buildPromptBarGenerationTasks(draft)).toMatchObject({
        ok: false, error: '图片模式仅支持参考图，视频请切换到视频模式。',
      });
    } finally {
      unregisterRefMedia(clip);
    }
  });

  it('remembers which library reference is a video after its URL registry is gone', () => {
    const still = '/storage/blue-train.png';
    const clip = '/storage/library/opaque-clip';
    registerRefMediaKind(clip, 'video');
    try {
      const result = buildPromptBarGenerationTasks({ ...input('home'), quickGenMode: 'video',
        quickVideoModel: 'doubao-seedance-2.0-mini', quickRefImages: [still, clip] });
      expect(result.ok).toBe(true);
      if (!result.ok) return;
      const archived = JSON.parse(JSON.stringify(result.tasks[0]));
      unregisterRefMedia(clip);
      expect(isTaskVideoReference(archived, clip)).toBe(true);
      expect(isTaskVideoReference(archived, still)).toBe(false);
    } finally {
      unregisterRefMedia(clip);
    }
  });

  it('submits selected audio as a video reference and keeps it out of visual inputs', () => {
    const audio = '/storage/reference.mp3';
    const image = '/storage/reference.png';
    const videoInput: PromptBarSubmitInput = {
      ...input('home'),
      quickGenMode: 'video',
      quickVideoModel: 'doubao-seedance-2.0-mini',
      quickPrompt: '让画面跟随 @音频1 的节奏',
      quickRefImages: [image],
      quickVideoAudioRefs: [audio],
    };
    const result = buildPromptBarGenerationTasks(videoInput);
    expect(result.ok && result.tasks[0]).toMatchObject({
      referenceImages: [image],
      referenceAudioUrls: [audio],
    });
    expect(canSubmitPromptBar({ ...videoInput, quickGenMode: 'agent' })).toBe(false);
  });

  it('keeps later image and video generations in the current conversation or canvas', () => {
    const generate = buildPromptBarGenerationTasks(input('generate'));
    const canvas = buildPromptBarGenerationTasks({ ...input('canvas'), quickGenMode: 'video', quickPrompt: '镜头推进' });
    const home = buildPromptBarGenerationTasks(input('home'));
    expect(generate.ok && generate.shouldCreateNewSession).toBe(false);
    expect(canvas.ok && canvas.shouldCreateNewSession).toBe(false);
    expect(home.ok && home.shouldCreateNewSession).toBe(true);
  });

  it.each(['FAILURE', 'SUCCESS'] as const)('preserves the home prompt and references on a new attempt after %s', async (status) => {
    const prompt = '杯子向右旋转\n镜头向左平移';
    const refs = ['/storage/cup.png'];
    const result = buildPromptBarGenerationTasks({ ...input('home'), quickPrompt: prompt, quickRefImages: refs });
    expect(result.ok).toBe(true);
    if (!result.ok) return;
    const task = result.tasks[0];
    expect(task.prompt).toBe(prompt);
    const original = { ...task, status, usageScope: { workspaceId: 'previous-workspace', channelId: 'previous-channel', mediaType: 'image' } };
    const retry = await prepareGenerationAttempt(original, 'retry');
    expect(retry?.id).not.toBe(task.id);
    expect(retry?.prompt).toBe(prompt);
    expect(retry?.referenceImages).toEqual(refs);
    expect(retry?.usageScope).toBeUndefined();
    expect(original.usageScope.channelId).toBe('previous-channel');
  });

  it('correctly creates audio task when mode is audio', () => {
    const audioInput: PromptBarSubmitInput = {
      ...input('home'),
      quickGenMode: 'audio',
      quickPrompt: '欢迎使用贝壳AGI进行专业音频创作',
      quickAudioModel: 'cosyvoice-v2',
    };
    const res = buildPromptBarGenerationTasks(audioInput);
    expect(res.ok).toBe(true);
    if (res.ok) {
      expect(res.tasks).toHaveLength(1);
      expect(res.tasks[0].mediaType).toBe('audio');
      expect(res.tasks[0].model).toBe('cosyvoice-v2');
      expect(res.tasks[0].prompt).toBe('欢迎使用贝壳AGI进行专业音频创作');
    }
  });

  it.each([
    ['document', { quickRefImages: ['agent-file:doc-1'] }],
    ['video frame', { quickVideoFirstFrame: '/storage/frame.png' }],
    ['reference audio', { quickVideoAudioRefs: ['/storage/reference.mp3'] }],
  ])('blocks text-to-audio submission while the draft retains a %s', (_kind, references) => {
    const draft: PromptBarSubmitInput = { ...input('home'), quickGenMode: 'audio', ...references };
    expect(canSubmitPromptBar(draft)).toBe(false);
    expect(buildPromptBarGenerationTasks(draft)).toEqual({ ok: false, error: AUDIO_REFERENCE_ERROR });
  });

  it('recalculates a new retry for removed image presets and retains explicit pixel dimensions', async () => {
    const base = { id: 'old', title: '测试', useReferenceImage: false, progress: '0%', status: 'FAILURE', mediaType: 'image', model: 'gpt-image-2', prompt: '猫', quality: 'medium', size: '1024x2048' } as const;
    for (const preset of ['1:2', '2:1', '9:21']) {
      const original = { ...base, aspectRatio: preset };
      const retry = await prepareGenerationAttempt(original, 'new-batch');
      expect(retry).toMatchObject({ aspectRatio: '3:4', size: '1536x2048' });
      expect(retry?.id).not.toBe(original.id);
      expect(original).toMatchObject({ aspectRatio: preset, size: '1024x2048', id: 'old' });
      expect(await prepareGenerationAttempt({ ...original, submissionRecoveryRequired: true }, 'unknown')).toBeNull();
    }
    expect(await prepareGenerationAttempt({ ...base, size: '2:1', model: 'gpt-image-1.5' }, 'new-batch')).toMatchObject({ aspectRatio: 'auto', size: 'auto' });
    expect(await prepareGenerationAttempt(base, 'custom')).toMatchObject({ size: '1024x2048' });
  });

  it('snapshots audio preferences before queued work, storage and retries', async () => {
    let audio = { format: 'wav', voice: 'saved-voice', speed: 0.8 };
    vi.stubGlobal('window', {});
    vi.stubGlobal('localStorage', { getItem: () => JSON.stringify({ audio }) });
    const result = buildPromptBarGenerationTasks({ ...input('home'), quickGenMode: 'audio' });
    expect(result.ok).toBe(true);
    if (!result.ok) return;
    audio = { format: 'mp3', voice: 'changed-voice', speed: 1.5 };
    const task = JSON.parse(JSON.stringify(result.tasks[0]));
    expect(task).toMatchObject({ audioFormat: 'wav', audioVoice: 'saved-voice', audioSpeed: 0.8 });
    const retry = await prepareGenerationAttempt({ ...task, status: 'FAILURE' }, 'retry');
    expect(retry).toMatchObject({ audioFormat: 'wav', audioVoice: 'saved-voice', audioSpeed: 0.8 });
  });

  it('validates audio mode submission requirements', () => {
    const valid = canSubmitPromptBar({
      ...input('home'),
      quickGenMode: 'audio',
      quickPrompt: '朗读文本',
      hasAudioModels: true,
    });
    expect(valid).toBe(true);

    const noModel = canSubmitPromptBar({
      ...input('home'),
      quickGenMode: 'audio',
      quickPrompt: '朗读文本',
      hasAudioModels: false,
    });
    expect(noModel).toBe(false);

    const emptyText = canSubmitPromptBar({
      ...input('home'),
      quickGenMode: 'audio',
      quickPrompt: '   ',
      hasAudioModels: true,
    });
    expect(emptyText).toBe(false);
  });
});

describe('resolvePromptPlaceholder', () => {
  it('returns empty placeholder in agent mode', () => {
    expect(
      resolvePromptPlaceholder({
        isDepthMode: false,
        quickGenMode: 'agent',
        quickVideoRefMode: 'omni',
        isGenerateDock: false,
      }),
    ).toBe('');
  });
});

describe('buildPromptBarSubjects', () => {
  it('excludes agent-file attachments from @ mention subjects', () => {
    const subjects = buildPromptBarSubjects({
      customSubjects: [],
      quickRefImages: ['agent-file:doc-1', 'data:image/png;base64,AAA'],
      refImageNames: {},
    });
    expect(subjects).toEqual([
      { id: 'ref-1', url: 'data:image/png;base64,AAA', name: '1' },
    ]);
  });
});


it('builds a direct collection task without a configured model', () => {
  const request = { ...input('home'), quickGenMode: 'collect' as const, quickPrompt: '10231557417974', hasImageModels: false };
  expect(canSubmitPromptBar(request)).toBe(true);
  const result = buildPromptBarGenerationTasks(request);
  expect(result.ok && result.tasks[0]).toMatchObject({ model: 'direct-collection', mediaType: 'agent', prompt: '10231557417974' });
  for (const quickPrompt of [' ', '帮我看看这个商品', '12345', 'https://u.jd.com/test', 'https://item.taobao.com/item.htm']) {
    const invalid = { ...request, quickPrompt };
    expect(canSubmitPromptBar(invalid)).toBe(false);
    expect(buildPromptBarGenerationTasks(invalid)).toMatchObject({ ok: false, error: expect.any(String) });
  }
  for (const quickPrompt of ['重新采集 京东 12345678', '分享 https://item.jd.com/12345678.html。', 'detail.1688.com/offer/12345678.html', 'https://detail.tmall.com/item.htm?id=12345678', 'https://mobile.yangkeduo.com/goods.html?goods_id=12345678']) {
    expect(canSubmitPromptBar({ ...request, quickPrompt })).toBe(true);
  }
});

describe('video composer reference modes', () => {
  const draft = {
    ...input('home'), quickGenMode: 'video' as const, quickVideoModel: 'doubao-seedance-2.0-mini',
    quickVideoAspectId: '16:9', quickVideoResolution: '480P',
  };
  const image = 'data:image/png;base64,AAA';

  it.each(['omni', 'first_last_frame'])('submits a material-free %s draft as text video', (quickVideoRefMode) => {
    const request = { ...draft, quickVideoRefMode };
    expect(canSubmitPromptBar(request)).toBe(true);
    const result = buildPromptBarGenerationTasks(request);
    expect(result.ok && result.tasks[0]).toMatchObject({ videoRefMode: 'text', referenceImages: [] });
  });

  it('uses reference mode when adding an image to a legacy text draft', () => {
    const result = buildPromptBarGenerationTasks({ ...draft, quickVideoRefMode: 'text', quickRefImages: [image] });
    expect(result.ok && result.tasks[0]).toMatchObject({ videoRefMode: 'omni', referenceImages: [image] });
  });

  it('keeps explicit frame validation when frames or ordinary references exist', () => {
    const request = { ...draft, quickVideoRefMode: 'first_last_frame' };
    expect(canSubmitPromptBar({ ...request, quickVideoFirstFrame: image })).toBe(false);
    expect(canSubmitPromptBar({ ...request, quickRefImages: [image] })).toBe(false);
  });

  it('requires an image for a reference-only model', () => {
    expect(canSubmitPromptBar({ ...draft, quickVideoModel: 'viduq3' })).toBe(false);
  });
});

describe('creation skill directive guards outside agent mode', () => {
  it.each(['image', 'video'] as const)('blocks bare #[skill:...] submission in %s mode even with references', (mode) => {
    const request: PromptBarSubmitInput = {
      ...input('home'),
      quickGenMode: mode,
      quickVideoModel: 'doubao-seedance-2.0-mini',
      quickPrompt: '#[skill:物品多视图] ',
      quickRefImages: ['/storage/pants.jpg'],
    };
    expect(canSubmitPromptBar(request)).toBe(false);
    expect(buildPromptBarGenerationTasks(request)).toEqual({ ok: false, error: SKILL_REQUIRES_AGENT_MODE_ERROR });
  });

  it('strips leftover #[skill:...] directive in image mode when user prompt body exists', () => {
    const request: PromptBarSubmitInput = {
      ...input('home'),
      quickGenMode: 'image',
      quickPrompt: '#[skill:物品多视图] 深灰色直筒卫裤棚拍图',
      quickRefImages: ['/storage/pants.jpg'],
    };
    expect(canSubmitPromptBar(request)).toBe(true);
    const result = buildPromptBarGenerationTasks(request);
    expect(result.ok).toBe(true);
    if (!result.ok) return;
    expect(result.tasks[0].prompt).toBe('深灰色直筒卫裤棚拍图');
    expect(result.tasks[0].prompt).not.toContain('#[skill:');
  });

  it('still allows bare #[skill:...] submission in agent mode', () => {
    const request: PromptBarSubmitInput = {
      ...input('home'),
      quickGenMode: 'agent',
      quickPrompt: '#[skill:物品多视图] ',
      quickRefImages: ['/storage/pants.jpg'],
    };
    expect(canSubmitPromptBar(request)).toBe(true);
    const result = buildPromptBarGenerationTasks(request);
    expect(result.ok && result.tasks[0].mediaType).toBe('agent');
  });
});
