import { describe, expect, it } from 'vitest';
import { clientContextSchema } from '../../contracts/assistant';
import { extractGenerationPrompts, isGenerationPrompt } from './generationPrompts';
import { explicitBatchGenerationRequest, prepareAgentMediaRequest } from './mediaAnalysis';
import { getToolDefinition } from './tools/defs';
import { toolDisplayName } from './tools/resultPresentation';

const block = (text: string, lang = 'text') => `\`\`\`${lang}\n${text}\n\`\`\``;
describe('generation prompt deliverables', () => {
  it('extracts Chinese covers, ratios and full long text without rewriting', () => {
    const prompt = `3:4 竖版 1080×1440 封面，背景色米白，字体粗黑。${'保留原始设计。'.repeat(3000)}`;
    const entries = extractGenerationPrompts(`## 一、01 封面（叠层式）\n提示词\n${block(prompt)}\n## 二、02 内页\n${block('构图居中，柔和光影，1080×1440')}`);
    expect(entries).toHaveLength(2);
    expect(entries[0]).toMatchObject({ title: '一、01 封面（叠层式）', aspect: '3:4', prompt });
    expect(entries[1].aspect).toBe('3:4');
  });
  it('supports mixed explicit image and video tags and timing', () => {
    const entries = extractGenerationPrompts(`${block('商品居中', 'image-prompt')}\n${block('总时长：8秒，9:16 竖版，镜头从正面推进', 'video-prompt')}`);
    expect(entries.map(entry => entry.mediaType)).toEqual(['image', 'video']);
    expect(entries[1]).toMatchObject({ duration: 8, aspect: '9:16' });
  });
  it('reads parameters from a natural Chinese video introduction without mistaking shot timings for duration', () => {
    const prompt = '制作一条8秒、9:16竖屏、自然生活化UGC商品展示视频。0–2秒展示，2–5秒佩戴，5–8秒取下。';
    expect(extractGenerationPrompts(block(prompt, 'video-prompt'))).toMatchObject([{ duration: 8, aspect: '9:16', prompt }]);
    expect(extractGenerationPrompts(block('0–2秒展示，2–5秒佩戴，镜头稳定。', 'video-prompt'))[0].duration).toBeUndefined();
  });
  it('keeps output settings after descriptions of camera work or reference style', () => {
    for (const prompt of [
      '参考图仅用于风格，时长8秒，比例9:16。',
      '采用单镜头，画幅9:16，时长8秒。',
      'The reference aspect is 4:3. Duration: 8 seconds, output aspect ratio 1080:1920.',
    ]) {
      expect(extractGenerationPrompts(block(prompt, 'video-prompt'))[0]).toMatchObject({ duration: 8, aspect: '9:16', prompt });
    }
  });
  it('does not execute ordinary code, negative appendices, examples or unclosed blocks', () => {
    const content = `${block('const 光影 = 1;', 'javascript')}\n## 示例\n${block('光影自然')}\n## 负面提示词\n${block('不要塑料质感')}\n## 01 封面\n\`\`\`text\n实拍构图`;
    expect(extractGenerationPrompts(content)).toEqual([]);
  });
  it('reads explicit Chinese duration qualifiers and orientation from live replies', () => {
    expect(extractGenerationPrompts(block('生成一段总时长严格为10秒、画幅16:9的写实电影视频。0–2秒发现，2–5秒拾起。', 'video-prompt'))[0])
      .toMatchObject({ duration: 10, aspect: '16:9' });
    expect(extractGenerationPrompts(block('横向画幅，宽高比3:2，白色背景，同一成年人物正面、左侧面、背面的全身三视图。', 'image-prompt'))[0])
      .toMatchObject({ aspect: '3:2' });
    expect(extractGenerationPrompts(block('一条约10秒、24fps、宽幅横构图的单镜头电影化视频。', 'video-prompt'))[0])
      .toMatchObject({ duration: 10 });
  });
  it('keeps equal prompts for different deliverables and stable identities', () => {
    const content = `## 01 封面\n${block('自然光影，产品质感')}\n## 02 封面\n${block('自然光影，产品质感')}`;
    const entries = extractGenerationPrompts(content);
    expect(entries).toHaveLength(2);
    expect(entries[0].id).not.toBe(entries[1].id);
    expect(extractGenerationPrompts(content)).toEqual(entries);
  });
  it('keeps a full video timeline as one deliverable', () => {
    expect(extractGenerationPrompts(block('0–3秒近景，3–6秒跟拍，视频时长6秒'))).toMatchObject([{ mediaType: 'video', duration: 6 }]);
  });
  it('marks dependencies instead of guessing generated reference URLs', () => {
    expect(extractGenerationPrompts(block('使用上面生成的图片作为首帧，镜头从正面推进', 'video-prompt'))[0].issue).toBeTruthy();
  });
  it('excludes nested example sections until the next peer heading', () => {
    const content = `# 示例\n## 01 图片\n图片提示词\n${block('光影自然')}\n# 正式交付\n## 02 封面\n${block('背景色米白，产品构图居中')}`;
    expect(extractGenerationPrompts(content)).toMatchObject([{ title: '02 封面' }]);
  });
  it('uses an explicit numbered video heading even without camera verbs', () => {
    expect(extractGenerationPrompts(`## 01 视频\n${block('人物站在自然光影中，背景保持简洁')}`)).toMatchObject([{ mediaType: 'video' }]);
  });
  it('does not infer media from arbitrary text or code language', () => {
    expect(isGenerationPrompt('一段普通回答')).toBeUndefined();
    expect(isGenerationPrompt('光影构图', 'python')).toBeUndefined();
  });
  it('strips inline image-prompt marker placed on the first line after an unlabeled fence', () => {
    const entries = extractGenerationPrompts('```\nimage-prompt\n固定横版 16:9 商业展板\n```');
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({ mediaType: 'image', aspect: '16:9', prompt: '固定横版 16:9 商业展板' });
  });
});

const video = { role: 'user', content: '分析视频并生成分镜提示词', attachments: [{ type: 'video', url: '/storage/local/video.mp4' }] };

describe('direct multimodal video analysis', () => {
  it('analyzes an uploaded video and prompt-writing requests without skills', () => {
    expect(prepareAgentMediaRequest([video]).enableAgentTools).toBe(false);
  });
  it('keeps follow-up questions in the same direct analysis flow', () => {
    expect(prepareAgentMediaRequest([video, { role: 'assistant', content: '分析结果' }, { role: 'user', content: '继续细化最后一个镜头' }]).enableAgentTools).toBe(false);
  });
  it('preserves explicitly selected skills and requests to generate actual media', () => {
    expect(prepareAgentMediaRequest([video], 'video-teardown').enableAgentTools).toBe(true);
    expect(prepareAgentMediaRequest([video, { role: 'user', content: '把上面的这些视频全部生成' }]).enableAgentTools).toBe(true);
  });
  it('keeps normal text and image-only conversations on the agent route', () => {
    expect(prepareAgentMediaRequest([{ role: 'user', content: '你好', attachments: [null, { type: 'image' }] }]).enableAgentTools).toBe(true);
  });
  it('does not send unrelated historical video to the provider or disable tools', () => {
    const latest = { role: 'user', content: '请在提示词资产库里搜索蓝牙耳机' };
    const messages = [video, { role: 'assistant', content: '视频分析已完成' }, latest];
    expect(prepareAgentMediaRequest(messages)).toMatchObject({ enableAgentTools: true, messages: [{ ...video, attachments: [] }, messages[1], latest] });
    expect(prepareAgentMediaRequest([{ ...latest, attachments: video.attachments }]).enableAgentTools).toBe(true);
  });
  it('reuses prior video with a new image and keeps tools enabled for a combined workspace request', () => {
    const image = { type: 'image', url: '/storage/local/new.png' };
    const compare = { role: 'user', content: '对比这张图和上一轮的视频', attachments: [image] };
    const save = { role: 'user', content: '分析上一轮的视频并保存到提示词资产库' };
    expect(prepareAgentMediaRequest([video, compare])).toMatchObject({
      enableAgentTools: false, messages: [{ ...video, attachments: [] }, { ...compare, attachments: [image, { ...video.attachments[0], mentionName: '附件2' }] }],
    });
    expect(prepareAgentMediaRequest([video, save])).toMatchObject({
      enableAgentTools: true, messages: [{ ...video, attachments: [] }, { ...save, attachments: [{ ...video.attachments[0], mentionName: '附件1' }] }],
    });
  });
  it('selects the explicit earlier clip and drops unneeded videos for unrelated generation', () => {
    const later = { ...video, attachments: [{ type: 'video', url: '/storage/local/later.mp4' }] };
    const first = { role: 'user', content: '重新分析第一条视频的开场' };
    const unknown = { role: 'user', content: '重新分析第三条视频' };
    const unrelated = { role: 'user', content: '生成一张海边的图片' };
    const promoted = [{ ...video.attachments[0], mentionName: '附件1' }];
    expect(prepareAgentMediaRequest([video, later, first]).messages.at(-1)).toHaveProperty('attachments', promoted);
    expect(prepareAgentMediaRequest([video, later, unknown]).missingVideo).toBe(true);
    expect(prepareAgentMediaRequest([video, later, unrelated])).toMatchObject({
      enableAgentTools: true, messages: [{ ...video, attachments: [] }, { ...later, attachments: [] }, unrelated],
    });
    expect(prepareAgentMediaRequest([video, later, { ...unrelated, content: '用刚才的提示词生成一个视频' }]).messages.at(-1)).not.toHaveProperty('attachments');
    const longHistory = [video, ...Array.from({ length: 11 }, (_, i) => ({ ...later, content: `第 ${i + 2} 轮` })), first];
    const window = prepareAgentMediaRequest(longHistory, undefined, false, 10).messages;
    expect(window).toHaveLength(11);
    expect(window.at(-1)).toHaveProperty('attachments', promoted);
  });
  it('promotes historical images only when requested or required by the current workflow', () => {
    const image = { role: 'user', content: '看一下这张图', attachments: [{ type: 'image', url: '/storage/local/ref.png' }] };
    const latest = { role: 'user', content: '只提取构图与光线' };
    const promoted = [{ ...image.attachments[0], mentionName: '附件1' }];
    expect(prepareAgentMediaRequest([image, latest], 'user-media-analysis', true).messages.at(-1)).toHaveProperty('attachments', promoted);
    expect(prepareAgentMediaRequest([image, { ...latest, content: '重看刚才那张图' }]).messages.at(-1)).toHaveProperty('attachments', promoted);
    expect(prepareAgentMediaRequest([image, latest]).messages.at(-1)).not.toHaveProperty('attachments');
  });

  it('resolves reverse and range references in occurrence order, even when the same video appears twice', () => {
    const later = { ...video, attachments: [{ type: 'video', url: '/storage/local/later.mp4' }] };
    const history = [video, { ...video }, later];
    const resolve = (content: string) => prepareAgentMediaRequest([...history, { role: 'user', content }]);
    expect(resolve('重看倒数第一条视频').input?.attachments).toEqual([{ ...later.attachments[0], mentionName: '附件1' }]);
    expect(resolve('重看第三条视频').input?.attachments).toEqual([{ ...later.attachments[0], mentionName: '附件1' }]);
    expect(resolve('重新分析第一到第三条视频').input?.attachments).toEqual([
      { ...video.attachments[0], mentionName: '附件1' }, { ...later.attachments[0], mentionName: '附件2' },
    ]);
    expect(resolve('从零生成第一条视频，画面是海边日出，不参考此前素材').input?.attachments).toEqual([]);
  });

  it('uses the first historical image with a new image and assigns a distinct model reference', () => {
    const old = { type: 'image', url: '/storage/local/first.png', mentionName: '附件1' };
    const recent = { ...old, url: '/storage/local/recent.png' };
    const fresh = { ...old, url: '/storage/local/fresh.png' };
    const history = [{ role: 'user', content: '第一轮', attachments: [old] }, { role: 'user', content: '近期', attachments: [recent] }];
    const compare = { role: 'user', content: '对比本轮新图和最早的第一张图', attachments: [fresh] };
    expect(prepareAgentMediaRequest([...history, compare], undefined, false, 1).input?.attachments).toEqual([
      fresh, { ...old, mentionName: '附件2' },
    ]);
    const four = Array.from({ length: 4 }, (_, i) => ({ ...fresh, url: fresh.url + i, mentionName: '附件' + (i + 1) }));
    expect(prepareAgentMediaRequest([...history, { ...compare, attachments: four }]).issue).toContain('最多使用 4 张');
    const six = Array.from({ length: 6 }, (_, i) => ({ ...fresh, url: fresh.url + '-mv-' + i, mentionName: '图片' + (i + 1) }));
    expect(prepareAgentMediaRequest([{ role: 'user', content: '整理物品多视图', attachments: six }], 'beike-item-multiview').issue).toBeUndefined();
    const eleven = Array.from({ length: 11 }, (_, i) => ({ ...fresh, url: fresh.url + '-mv-' + i, mentionName: '图片' + (i + 1) }));
    expect(prepareAgentMediaRequest([{ role: 'user', content: '整理物品多视图', attachments: eleven }], 'beike-item-multiview').issue).toContain('最多使用 10 张');
  });

  it('includes only the explicitly named document when it predates the text window', () => {
    const doc = { type: 'document', name: 'original.pdf', extractedText: '原文' };
    const messages = [
      { role: 'user', content: '第一轮文档', attachments: [doc] },
      { role: 'user', content: '近期文档', attachments: [{ ...doc, name: 'recent.pdf', extractedText: '近期原文' }] },
      { role: 'user', content: '只用第一轮上传的 original.pdf 做分镜' },
    ];
    const wire = prepareAgentMediaRequest(messages, undefined, false, 1).messages;
    expect(wire[0].attachments).toEqual([]);
    expect(wire.at(-1)).toHaveProperty('attachments', [{ ...doc, mentionName: '附件1' }]);
  });

  it('distinguishes exact filenames, prefers a new same-name file and asks which historical copy to use', () => {
    const doc = { type: 'document', name: 'original.pdf', extractedText: '第一版' };
    const current = { ...doc, extractedText: '新版' };
    const history = [doc, { ...doc, name: 'not-original.pdf' }, { ...doc, extractedText: '第二版' }]
      .map(attachment => ({ role: 'user', content: '上传文档', attachments: [attachment] }));
    const read = { role: 'user', content: '读取 original.pdf.' };
    expect(prepareAgentMediaRequest([...history, read]).issue).toContain('多份同名文档');
    expect(prepareAgentMediaRequest([...history, { ...read, attachments: [current] }]).input?.attachments).toEqual([current]);
    expect(prepareAgentMediaRequest([...history, { ...read, content: '读取第二轮的 not-original.pdf' }]).input?.attachments)
      .toEqual([{ ...history[1].attachments[0], mentionName: '附件1' }]);
    expect(prepareAgentMediaRequest([...history, { ...read, content: '读取第二轮的 original.pdf', attachments: [current] }]).issue)
      .toContain('找不到指定的历史文档');
  });

  it('distinguishes a numbered historical source from a numbered generation output', () => {
    const image = { type: 'image', url: '/storage/local/first.png' };
    const prior = { role: 'user', content: '参考图片', attachments: [image] };
    const request = (content: string) => prepareAgentMediaRequest([prior, { role: 'user', content }]);
    expect(request('参考第1张图生成一张新海报').input?.attachments).toEqual([{ ...image, mentionName: '附件1' }]);
    expect(request('生成第1张图片，内容是海报').input?.attachments).toEqual([]);
  });

  it('selects the video from the named round and both explicitly requested documents before truncating text', () => {
    const first = { type: 'video', url: '/storage/local/first.webm' };
    const last = { ...first, url: '/storage/local/last.webm' };
    const firstDoc = { type: 'document', name: 'first.pdf', extractedText: '第一份正文' };
    const lastDoc = { ...firstDoc, name: 'last.pdf', extractedText: '最后一份正文' };
    const history = Array.from({ length: 13 }, (_, index) => ({
      role: 'user', content: `第${index + 1}轮`, attachments: index === 0 ? [first, firstDoc] : index === 12 ? [last, lastDoc] : [],
    }));
    const select = (content: string) => prepareAgentMediaRequest([...history, { role: 'user', content, attachments: [] }], undefined, false, 10);
    const videoOnly = select('请分析第一轮上传的视频的开头');
    expect(videoOnly.messages.flatMap(message => message.attachments || [])).toEqual([{ ...first, mentionName: '附件1' }]);
    const compare = select('请读取第一轮的 first.pdf 与第十三轮的 last.pdf');
    expect(compare.messages.flatMap(message => message.attachments || [])).toEqual([
      { ...firstDoc, mentionName: '附件1' }, { ...lastDoc, mentionName: '附件2' },
    ]);
    expect(select('用第二轮上传的视频').issue).toContain('找不到');
  });

  it('keeps numbered, relative, current and named document references scoped to their own phrases', () => {
    const image = { type: 'image', url: '/storage/local/first.png' };
    const video = (name: string) => ({ type: 'video', url: '/storage/local/' + name + '.webm' });
    const first = video('first'), last = video('last'), current = video('current');
    const document = { type: 'document', name: '视频分析.pdf', extractedText: '只读取这份文档' };
    const history = Array.from({ length: 13 }, (_, index) => ({
      role: 'user', content: '历史', attachments: index === 0 ? [image, first, document] : index === 12 ? [last] : [],
    }));
    const select = (content: string, attachments: Array<typeof current> = []) =>
      prepareAgentMediaRequest([...history, { role: 'user', content, attachments }], undefined, false, 10);
    const refs = (result: ReturnType<typeof select>) => result.input?.attachments;
    expect(refs(select('比较第一轮的图片和上一轮的视频'))).toMatchObject([image, last]);
    expect(refs(select('比较第一轮的视频和上一轮的视频'))).toMatchObject([first, last]);
    expect(refs(select('比较第一轮的图片和本轮刚上传的视频', [current]))).toMatchObject([current, image]);
    expect(refs(select('比较第一轮的图片和这次上传的视频', [current]))).toMatchObject([current, image]);
    expect(refs(select('请分析倒数第一轮上传的视频的开头'))).toMatchObject([last]);
    expect(refs(select('请使用第一到第十三轮上传的视频'))).toMatchObject([first, last]);
    expect(refs(select('读取第一轮上传的 视频分析.pdf'))).toMatchObject([document]);
    const relative = prepareAgentMediaRequest([
      { role: 'user', content: '上轮素材', attachments: [last, document] },
      { role: 'user', content: '读取上一轮的 视频分析.pdf', attachments: [] },
    ]);
    expect(relative.input?.attachments).toMatchObject([document]);
  });

  it('honors a negative numbered reference without dropping other requested sources', () => {
    const first = { type: 'video', url: '/storage/local/first.mp4' };
    const second = { type: 'video', url: '/storage/local/second.mp4' };
    const current = { type: 'image', url: '/storage/local/current.png' };
    const history = [
      { role: 'user', content: '第一轮', attachments: [first] },
      { role: 'user', content: '第二轮', attachments: [second] },
    ];
    const latest = { role: 'user', content: '比较这次上传的图片和第一到第二轮的视频，不使用第一轮的素材', attachments: [current] };
    const result = prepareAgentMediaRequest([...history, latest]);
    expect(result.issue).toBeUndefined();
    expect(result.messages.flatMap(message => message.attachments || [])).toMatchObject([current, second]);
  });

  it('removes negated materials from saved retry input and from the history sent to the model', () => {
    const oldVideo = { type: 'video', url: '/storage/local/old.mp4' };
    const oldImage = { type: 'image', url: '/storage/local/old.png' };
    const doc = { type: 'document', name: '不使用历史图片.pdf', extractedText: '旧版正文' };
    const current = { type: 'image', url: '/storage/local/current.png' };
    const messages = [
      { role: 'user', content: '第一轮', attachments: [oldImage, oldVideo, doc] },
      { role: 'user', content: '用第一轮的图片和这次上传的图片，不使用历史视频，不要读取 不使用历史图片.pdf', attachments: [current] },
    ];
    const result = prepareAgentMediaRequest(messages, undefined, false, 10, {
      attachments: [current, oldImage, oldVideo, doc], enableAgentTools: false, onlySelectedDocuments: false,
    });
    expect(result.messages.flatMap(message => message.attachments || [])).toEqual([current, oldImage]);
    expect(result.enableAgentTools).toBe(true);
  });
});

describe('explicit paid batch generation authorization', () => {
  it.each(['把上面全部生成', '这些图片直接生成', '这组视频开始生成', '生成第 2 张', '把上述画出来',
    '所有视频渲染', '出图', 'Generate all images', 'render the above videos'])('accepts explicit final-media instructions: %s', text => {
    expect(explicitBatchGenerationRequest(text)).toBe(true);
  });

  it.each(['', '继续', '保存清单', '解释这些图片', '调整第2张的光影', '先写方案', '生成',
    '只要提示词', '只写提示词，所有图片先不要生成', '只给 prompt', '生成提示词', '写图片提示词',
    '不要生成全部图片', '不用生成这些视频', '先别生成图片', '暂不渲染这些视频', '不能生成图片', '不需要出图',
  ])('rejects planning, ambiguous instructions and explicit refusal: %s', text => {
    expect(explicitBatchGenerationRequest(text)).toBe(false);
  });

  it.each(['不生成图片', '请勿生成所有图片', 'Do not generate images', "Don't render videos", 'Generate image prompts only',
    '生成所有图片的提示词'])('keeps refusals and prompt-only instructions outside paid authorization: %s', text => {
    expect(explicitBatchGenerationRequest(text)).toBe(false);
  });
});

const generationBatches = [{
  sourceId: 'draft:a',
  entries: [{ id: 'image:1', title: '首图', mediaType: 'image' as const }],
}];

describe('batch generation tool contract', () => {
  it('requires only manifest source and entry IDs with bounded entries', () => {
    const tool = getToolDefinition('trigger_generate_batch');
    expect(tool).toMatchObject({ scope: 'client', approval: 'per_turn' });
    expect(tool?.openaiTool.function.parameters).toEqual({
      type: 'object',
      properties: {
        sourceId: expect.objectContaining({ type: 'string', minLength: 1, maxLength: 255 }),
        entryIds: expect.objectContaining({ type: 'array', minItems: 1, maxItems: 30, items: { type: 'string', minLength: 1, maxLength: 255 } }),
      },
      required: ['sourceId', 'entryIds'],
      additionalProperties: false,
    });
    expect(tool?.openaiTool.function.description).toContain('写提示词、整理方案不代表生成授权');
  });

  it('validates manifest limits, required fields and duplicate identities', () => {
    expect(clientContextSchema.safeParse({ generationBatches }).success).toBe(true);
    expect(clientContextSchema.safeParse({}).success).toBe(true);
    expect(clientContextSchema.safeParse({ generationBatches: [] }).success).toBe(true);
    const groups = Array.from({ length: 8 }, (_, index) => ({ ...generationBatches[0], sourceId: String(index) }));
    const entries = Array.from({ length: 30 }, (_, index) => ({ ...generationBatches[0].entries[0], id: String(index) }));
    expect(clientContextSchema.safeParse({ generationBatches: groups }).success).toBe(true);
    expect(clientContextSchema.safeParse({ generationBatches: [{ sourceId: 'a', entries }] }).success).toBe(true);
    for (const invalid of [
      null,
      [...groups, { ...groups[0], sourceId: 'extra' }],
      [{ sourceId: 'a', entries: [...entries, { ...entries[0], id: 'extra' }] }],
      [generationBatches[0], generationBatches[0]],
      [{ sourceId: 'a', entries: [entries[0], entries[0]] }],
      [{ entries }],
      [{ sourceId: 'a', entries: [{ id: 'x', mediaType: 'image' }] }],
      [{ sourceId: 'a', entries: [{ id: 'x', title: '', mediaType: 'document' }] }],
    ]) {
      expect(clientContextSchema.safeParse({ generationBatches: invalid }).success).toBe(false);
    }
  });

  it('labels the batch generation tool as a request', () => {
    expect(toolDisplayName('trigger_generate_batch')).toBe('请求批量生成');
  });
});
