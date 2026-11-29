import { fixtureVideoPath, configureCustomReviewSkill, failedAgentReply, configureAgentModel, configureModalityModels, expect, test, openAssistantDrawer } from './browser-fixtures';

const providers = [
  { id: 'provider-a', name: '渠道甲', baseUrl: 'https://route-a.example/v1', apiKey: 'test-route-a', providerType: 'openai', enabled: true },
  { id: 'provider-b', name: '渠道乙', baseUrl: 'https://route-b.example/v1', apiKey: 'test-route-b', providerType: 'openai', enabled: true },
];
const models = [
  { id: 'route-a', modelId: 'gpt-6.1-sol', name: '模型甲', channelId: 'provider-a', modality: 'chat' },
  { id: 'route-b', modelId: 'gpt-6.1-sol', name: '模型乙', channelId: 'provider-b', modality: 'chat' },
  { id: 'other-model', modelId: 'gemini-4-argon', name: '其他模型', channelId: 'provider-a', modality: 'chat' },
];
const intercepted = { status: 422, json: { error: '测试已捕获请求' } };

test('Agent conversation composer rests in one row and expands for editing or attachments', async ({ page }) => {
  await page.addInitScript(() => {
    const createdAt = Date.now();
    const sessionId = 'compact-agent-composer';
    const task = { id: 'compact-agent-image', sessionId, createdAt, mediaType: 'image', status: 'SUCCESS',
      prompt: '输入框收起测试', model: 'gpt-image-2', size: '1536x2048', quality: '4K', resultUrl: '/app_logo.png' };
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id: sessionId, title: '输入框收起测试', createdAt, tasks: [task] }]));
  });
  await page.goto('/');
  await expect(page.locator('[data-prompt-composer]:visible').getByRole('button', { name: 'Agent模式', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '输入框收起测试', exact: true }).click();
  const workspace = page.locator('[data-view-panel="generate"]');
  const composer = workspace.locator('[data-prompt-composer]');
  const editor = composer.getByRole('textbox', { name: '提示词' });
  const mode = composer.getByRole('button', { name: 'Agent模式', exact: true });
  const clickOutside = () => workspace.locator('[data-generate-scroll]').click({ position: { x: 400, y: 20 } });
  const expectCompact = async () => {
    await expect(editor).toBeVisible();
    await expect(mode).toHaveCount(0);
    await expect.poll(() => composer.evaluate(el => el.getBoundingClientRect().height)).toBeLessThan(64);
  };
  await expectCompact();

  await editor.click();
  await expect(mode).toBeVisible();
  await expect(editor).toBeFocused();
  await page.keyboard.insertText('保留正在编辑的草稿');
  await clickOutside();
  await expect(editor).toHaveText('保留正在编辑的草稿');
  await expect(mode).toBeVisible();

  await editor.click();
  await editor.press('ControlOrMeta+A');
  await editor.press('Backspace');
  await expect(mode).toBeVisible();
  await clickOutside();
  await expectCompact();

  const chooser = page.waitForEvent('filechooser');
  await composer.getByRole('button', { name: '上传参考素材', exact: true }).click();
  await (await chooser).setFiles('src/client/public/app_logo.png');
  await expect(composer.getByRole('img', { name: '参考素材-1' })).toBeVisible();
  await clickOutside();
  await expect(mode).toBeVisible();
  await composer.getByRole('img', { name: '参考素材-1' }).hover();
  await composer.getByRole('button', { name: '删除参考素材 1', exact: true }).click();
  await clickOutside();
  await expectCompact();
});

test('an image failure stays in the Agent conversation column and offers one set of actions', async ({ page }) => {
  const prompt = '一只棕色小马和一只红白花斑小牛';
  const reason = '当前模型分组没可用源站，请稍后再试';
  const raw = JSON.stringify({ error: { message: reason, type: 'invalid_request_error', retryable: false } });
  await page.addInitScript(({ prompt, raw }) => {
    const createdAt = Date.now();
    const sessionId = 'agent-image-failure';
    const tasks = [
      { id: 'agent-task-image-brief', sessionId, createdAt, mediaType: 'agent', status: 'SUCCESS',
        prompt: '请给我一份绘图提示词', agentTurn: { reply: '可以用暖色卡通风格绘制。' } },
      { id: 'manual-image-failure', sessionId, createdAt: createdAt + 1, mediaType: 'image', status: 'FAILURE',
        prompt, title: prompt, model: 'gpt-image-2', size: '9:16', quality: 'high',
        failReason: `${raw} (request id: fixture-123)` },
    ];
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id: sessionId, title: '生图失败记录', createdAt, tasks }]));
  }, { prompt, raw });
  await page.goto('/');
  await page.getByRole('button', { name: '生图失败记录', exact: true }).click();

  const workspace = page.locator('[data-view-panel="generate"]');
  const notice = workspace.locator('[data-error-notice="generation"]');
  await expect(notice.getByText('生成失败', { exact: true })).toBeVisible();
  const card = notice.locator('..');
  const composer = workspace.locator('[data-prompt-composer]');
  await expect(card.getByText(reason, { exact: true })).toBeVisible();
  await expect(card.getByText(/fixture-123|invalid_request_error/)).toHaveCount(0);
  await expect(card.getByRole('button')).toHaveCount(3);
  await expect(card.getByRole('button', { name: '重试', exact: true })).toBeVisible();
  await expect(workspace.getByRole('button', { name: '详细信息', exact: true })).toHaveCount(0);
  const [cardBox, composerBox] = await Promise.all([card.boundingBox(), composer.boundingBox()]);
  expect(cardBox!.x).toBeCloseTo(composerBox!.x, 0);
  expect(cardBox!.width).toBeLessThanOrEqual(composerBox!.width);
  expect(cardBox!.height).toBeLessThan(180);

  await card.getByRole('button', { name: '重新编辑提示词与参数', exact: true }).click();
  await expect(composer.getByRole('textbox', { name: '提示词' })).toHaveText(prompt);
  await card.getByRole('button', { name: '更多操作', exact: true }).click();
  await card.getByRole('menuitem', { name: '删除记录', exact: true }).click();
  await expect(workspace.getByText('生成失败', { exact: true })).toHaveCount(0);
  await expect(workspace.getByText('可以用暖色卡通风格绘制。', { exact: true })).toBeVisible();
});

test('Agent keeps the selected route as duplicate model entries change across tabs', async ({ page, context }) => {
  await page.addInitScript(({ providers, models }) => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
    localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models));
    localStorage.setItem('beike_assistant_selected_model', 'route-a');
  }, { providers, models });
  await page.route('**/api/assistant/turn/start', route => route.fulfill(intercepted));
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('textbox', { name: '提示词' }).fill('保留我选定的线路');
  const other = await context.newPage();
  await other.goto('/app_logo.png');
  await other.evaluate(models => localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify([
    { ...models[0], name: '保留线路的新名称' }, models[2],
  ])), models);
  await expect(composer.getByTitle(/^当前模型：GPT-6\.1 Sol · gpt-6\.1-sol.*保留线路的新名称/)).toBeVisible();
  const request = page.waitForRequest('**/api/assistant/turn/start');
  await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
  expect((await request).postDataJSON()).toMatchObject({ model: 'gpt-6.1-sol', customBaseUrl: providers[0].baseUrl });
  await other.close();
});

for (const routeChange of ['disable provider', 'remove route'] as const) {
  test(`Agent blocks dispatch after another tab applies: ${routeChange}`, async ({ page, context }) => {
    await page.addInitScript(({ providers, models }) => {
      localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
      localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models));
      localStorage.setItem('beike_assistant_selected_model', 'route-a');
    }, { providers, models });
    let release!: () => void;
    const hold = new Promise<void>(resolve => { release = resolve; });
    await page.route('**/api/assistant/media', async route => {
      await hold;
      await route.fulfill({ json: { success: true, url: '/storage/local/assistant-attachments/saved.png' } });
    });
    let modelRequests = 0;
    await page.route('**/api/assistant/turn/start', route => {
      modelRequests++;
      return route.fulfill(intercepted);
    });
    await page.goto('/');
    const composer = page.locator('[data-prompt-composer]:visible');
    await composer.getByRole('textbox', { name: '提示词' }).fill('上传后分析参考图');
    await composer.locator('input[type="file"]').first().setInputFiles('src/client/public/app_logo.png');
    const upload = page.waitForRequest('**/api/assistant/media');
    await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
    try {
      await upload;
      const other = await context.newPage();
      await other.goto('/app_logo.png');
      await other.evaluate(({ providers, models, routeChange }) => {
        if (routeChange === 'disable provider') localStorage.setItem('beike_api_providers_v2', JSON.stringify([
          { ...providers[0], enabled: false }, providers[1],
        ]));
        else localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models.slice(1)));
      }, { providers, models, routeChange });
      await composer.getByRole('textbox', { name: '提示词' }).click();
      await expect(composer.getByTitle('未配置模型', { exact: true })).toBeVisible();
      release();
      await expect(page.getByText(/原对话模型线路已停用或不可用/).first()).toBeVisible();
      expect(modelRequests).toBe(0);
      await expect.poll(() => page.evaluate(() => localStorage.getItem('drawing_history_v2'))).toContain('/storage/local/assistant-attachments/saved.png');
      await other.evaluate(({ providers, models }) => {
        localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
        localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models));
      }, { providers, models });
      await composer.getByRole('textbox', { name: '提示词' }).click();
      await expect(composer.getByTitle(/^当前模型：GPT-6\.1 Sol · gpt-6\.1-sol.*模型甲.*渠道甲/)).toBeVisible();
      await other.close();
    } finally { release(); }
  });
}

test('Agent promotes the selected history media from the same conversation into the current request', async ({ page }) => {
  await configureAgentModel(page);
  await page.addInitScript(() => {
    const createdAt = Date.now() - 2000;
    const task = { mediaType: 'agent', sessionId: 'media-history', prompt: '查看参考素材' };
    const first = { ...task, id: 'agent-task-first', status: 'FAILURE', createdAt, referenceImages: [
      '/storage/local/assistant-attachments/old.jpg', '/storage/local/browser-test/source.mp4',
    ] };
    const second = { ...task, id: 'agent-task-second', status: 'SUCCESS', createdAt: createdAt + 500,
      referenceImages: ['/storage/local/browser-test/timeline.mp4'], agentTurn: { reply: '看过第二段视频' } };
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id: task.sessionId, title: '多轮素材', createdAt, tasks: [second, first] }]));
  });
  await page.route('**/api/assistant/turn/start', route => route.fulfill(intercepted));
  await page.goto('/');
  await page.getByRole('button', { name: '多轮素材', exact: true }).click();
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('textbox', { name: '提示词' }).fill('对比刚才那张图和第一条视频的开场，并保存到提示词资产库');
  const sent = page.waitForRequest('**/api/assistant/turn/start');
  await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
  const body = (await sent).postDataJSON();
  expect(body.enableAgentTools).toBe(true);
  expect(body.threadId).toBe('media-history');
  expect(body.messages.slice(0, -1).flatMap((message: { attachments?: unknown[] }) => message.attachments ?? [])).toEqual([]);
  expect(body.messages.at(-1).attachments).toEqual([
    expect.objectContaining({ type: 'video', url: '/storage/local/browser-test/source.mp4', mentionName: '附件1' }),
    expect.objectContaining({ type: 'image', url: '/storage/local/assistant-attachments/old.jpg', mentionName: '附件2' }),
  ]);
});

test('a new Agent conversation clears an unsent creation skill', async ({ page }) => {
  await configureAgentModel(page);
  await page.route('**/api/assistant/turn/start', route => route.fulfill(intercepted));
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('textbox', { name: '提示词' }).click();
  await composer.getByRole('button', { name: '技能', exact: true }).click();
  await page.getByRole('button', { name: '使用技能 人物三视图', exact: true }).click();
  await expect(composer.locator('[data-skill-name]')).toHaveText('人物三视图');
  await page.getByRole('button', { name: '新建对话', exact: true }).click();
  await composer.getByRole('textbox', { name: '提示词' }).fill('新的普通对话');
  const sent = page.waitForRequest('**/api/assistant/turn/start');
  await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
  expect((await sent).postDataJSON()).not.toHaveProperty('skillId');
});

test('home preserves an in-progress PDF read when switching to audio and back', async ({ page }) => {
  await configureAgentModel(page);
  let release!: () => void;
  const hold = new Promise<void>(resolve => { release = resolve; });
  await page.route('**/api/assistant/extract-document', async route => {
    await hold;
    await route.fulfill({ json: { success: true, text: '仍然属于当前草稿的正文。' } });
  });
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  const read = page.waitForRequest('**/api/assistant/extract-document');
  await composer.locator('input[type="file"]').first().setInputFiles({ name: '处理中.pdf', mimeType: 'application/pdf', buffer: Buffer.from('fixture') });
  await read;
  try {
    await composer.getByRole('button', { name: 'Agent模式', exact: true }).click();
    await page.getByRole('button', { name: '音频生成', exact: true }).click();
    await expect(composer.getByText('正在读取参考素材…')).toBeVisible();
    await composer.getByRole('button', { name: '音频生成', exact: true }).click();
    await page.getByRole('button', { name: 'Agent模式', exact: true }).click();
    release();
    await expect(composer.getByText('处理中.pdf', { exact: true })).toBeVisible();
  } finally { release(); }
});

test('home removes reference audio tokens before text-to-speech and keeps @ as plain text', async ({ page }) => {
  await configureModalityModels(page, [{
    modality: 'voice',
    models: [{ id: 'test-voice', modelId: 'speech-2.8-hd', name: '测试语音模型', modality: 'voice' }],
  }]);
  await page.addInitScript(() => {
    localStorage.setItem('beike.homePublished', JSON.stringify([{
      id: 'audio-mention-recreation', title: '带参考音频的作品', category: 'video', tag: '我的生成',
      prompt: '跟随 @音频1 朗读正文', image: '/storage/local/browser-test/source.mp4', video: '/storage/local/browser-test/source.mp4',
      publishedKind: 'media', referenceAudioUrls: ['/audio.wav'],
    }]));
  });
  await page.route('**/api/generate/audio', route => route.fulfill(intercepted));
  await page.goto('/');
  await page.getByRole('button', { name: '带参考音频的作品', exact: true }).press('Enter');
  await page.getByRole('dialog', { name: '带参考音频的作品' }).getByRole('button', { name: '做同款', exact: true }).click();
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('button', { name: '视频生成', exact: true }).click();
  await page.getByRole('button', { name: '音频生成', exact: true }).click();
  await composer.getByRole('button', { name: '移除参考素材', exact: true }).click();
  const editor = composer.getByRole('textbox', { name: '提示词' });
  await expect(editor).toHaveText('跟随 朗读正文');
  await editor.focus();
  await editor.evaluate(element => window.getSelection()?.collapse(element, element.childNodes.length));
  await page.keyboard.insertText(' @');
  await expect(editor).toHaveText('跟随 朗读正文 @');
  await expect(composer.getByRole('button', { name: /创建主体/ })).toHaveCount(0);
  const sent = page.waitForRequest('**/api/generate/audio');
  await composer.getByTitle('开始生成音频', { exact: true }).click();
  expect((await sent).postDataJSON().prompt).toBe('跟随 朗读正文 @');
});

test('retry after reload keeps original media and skill without resending uploads', async ({ page }) => {
  await configureCustomReviewSkill(page);
  await configureAgentModel(page);
  await page.addInitScript(() => {
    localStorage.setItem('beike_assistant_selected_model', 'fixture-chat');
    if (localStorage.getItem('drawing_history_v2')) return;
    const createdAt = Date.now() - 5000;
    const task = { id: 'agent-task-retry-prior', mediaType: 'agent', sessionId: 'retry-history', prompt: '已上传旧片',
      createdAt, status: 'SUCCESS', referenceImages: ['/storage/local/browser-test/source.mp4'], agentTurn: { reply: '已分析旧片' } };
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id: task.sessionId, title: '重试素材历史', createdAt, tasks: [task] }]));
  });
  const posts: Array<{ turnId: string; threadId: string; skillId: string; model: string; messages: unknown[] }> = [];
  let uploads = 0;
  await page.route('**/api/assistant/media', route => {
    uploads++;
    return route.fulfill({ json: { success: true, url: '/storage/local/assistant-attachments/current.mp4' } });
  });
  await page.route('**/api/assistant/turn/start', route => {
    posts.push(route.request().postDataJSON());
    return route.fulfill({ status: 422, json: { error: posts.length === 1 ? '测试首轮明确失败' : '测试重试已捕获' } });
  });
  await page.goto('/');
  const session = page.getByRole('complementary').getByRole('button', { name: '重试素材历史', exact: true });
  await session.click();
  const composer = page.locator('[data-prompt-composer]:visible');
  const select = async (name: string) => {
    await composer.getByRole('textbox', { name: '提示词' }).click();
    await composer.getByRole('button', { name: '技能', exact: true }).click();
    await page.getByRole('button', { name: '使用技能 ' + name, exact: true }).click();
  };
  await select('我的素材审校');
  await page.keyboard.insertText('对比这段新视频和上一轮的视频');
  await composer.locator('input[type="file"]').first().setInputFiles(fixtureVideoPath());
  await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
  await expect(page.getByText('助手请求失败，请重试。', { exact: true })).toBeVisible();
  await expect.poll(() => page.evaluate(() => localStorage.getItem('drawing_history_v2'))).toContain('agentInput');
  await page.reload();
  await session.click();
  await select('人物三视图');
  await page.keyboard.insertText('当前分镜草稿');
  await page.getByRole('alert').filter({ hasText: '助手请求失败，请重试。' }).locator('..')
    .getByRole('button', { name: '重新生成回答', exact: true }).click();
  await expect.poll(() => posts.length).toBe(2);
  expect(uploads).toBe(1);
  expect(posts).toHaveLength(2);
  expect(posts[0]).toMatchObject({ skillId: 'custom-media-review', model: 'gpt-6.1-sol' });
  expect(posts[0].messages.at(-1)).toMatchObject({ attachments: [
    { url: '/storage/local/assistant-attachments/current.mp4', mentionName: '附件1' },
    { url: '/storage/local/browser-test/source.mp4', mentionName: '附件2' },
  ] });
  expect(posts[1]).toMatchObject({ threadId: posts[0].threadId, skillId: posts[0].skillId, model: posts[0].model, messages: posts[0].messages });
  expect(posts[1].turnId).not.toBe(posts[0].turnId);
  await expect(composer.getByRole('textbox', { name: '提示词' })).toContainText('当前分镜草稿');
});

for (const change of ['disable provider', 'remove route'] as const) {
  test(`legacy Agent never guesses a replacement after ${change}`, async ({ page, context }) => {
    await page.addInitScript(({ providers, models }) => {
      localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
      localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models));
      localStorage.setItem('beike_assistant_selected_model', 'route-a');
      const createdAt = Date.now() - 2000;
      const task = { id: 'agent-task-legacy-channel', mediaType: 'agent', sessionId: 'legacy-channel', model: 'gpt-6.1-sol',
        prompt: '沿用旧模型', createdAt, status: 'FAILURE', failReason: '对话已中断，可重试' };
      localStorage.setItem('drawing_sessions', JSON.stringify([{ id: task.sessionId, title: '旧线路任务', createdAt, tasks: [task] }]));
    }, { providers, models });
    let posts = 0;
    await page.route('**/api/assistant/turn/start', route => {
      posts++;
      return route.fulfill(intercepted);
    });
    await page.goto('/');
    await page.getByRole('button', { name: '旧线路任务', exact: true }).click();
    const other = await context.newPage();
    await other.goto('/app_logo.png');
    await other.evaluate(({ providers, models, change }) => {
      if (change === 'disable provider') localStorage.setItem('beike_api_providers_v2', JSON.stringify([{ ...providers[0], enabled: false }, providers[1]]));
      else localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models.slice(1)));
    }, { providers, models, change });
    await failedAgentReply(page)
      .getByRole('button', { name: '重新生成回答', exact: true }).click();
    await expect(page.getByText(/原对话模型线路已停用或不可用/).first()).toBeVisible();
    expect(posts).toBe(0);
    await other.close();
  });
}

test('the canvas assistant retries an unsent turn after the original provider is restored', async ({ page, context }) => {
  await page.addInitScript(({ providers, models }) => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
    localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models));
    localStorage.setItem('beike_assistant_selected_model', 'route-a');
  }, { providers, models });
  let release!: () => void;
  const hold = new Promise<void>(resolve => { release = resolve; });
  let uploads = 0;
  await page.route('**/api/assistant/media', async route => {
    uploads++;
    await hold;
    await route.fulfill({ json: { success: true, url: '/storage/local/assistant-attachments/kept.png' } });
  });
  let posts = 0;
  await page.route('**/api/assistant/turn/start', route => {
    posts++;
    return route.fulfill(intercepted);
  });
  await page.goto('/?view=video_sales');
  await page.getByRole('region', { name: '最近画布' }).getByRole('button', { name: '新建画布', exact: true }).click();
  await openAssistantDrawer(page, true);
  const drawer = page.getByRole('dialog', { name: '贝壳 Agent 助手' });
  await drawer.getByRole('textbox').last().fill('上传后查看这张图');
  await drawer.locator('input[type="file"][accept^="image/"]').setInputFiles('src/client/public/app_logo.png');
  const upload = page.waitForRequest('**/api/assistant/media');
  await drawer.getByRole('button', { name: '发送消息', exact: true }).click();
  try {
    await upload;
    const other = await context.newPage();
    await other.goto('/app_logo.png');
    await other.evaluate(providers => localStorage.setItem('beike_api_providers_v2', JSON.stringify([
      { ...providers[0], enabled: false }, providers[1],
    ])), providers);
    release();
    await expect(drawer.getByText(/原对话模型线路已停用或不可用/).first()).toBeVisible();
    expect(posts).toBe(0);
    await other.evaluate(providers => localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers)), providers);
    const retried = page.waitForRequest('**/api/assistant/turn/start');
    await drawer.getByRole('button', { name: '继续重试', exact: true }).click();
    const request = await retried;
    const body = request.postDataJSON();
    expect(body.model).toBe('gpt-6.1-sol');
    expect(body.customBaseUrl || request.headers()['x-custom-base-url']).toBe(providers[0].baseUrl);
    expect(body.messages.at(-1)).toMatchObject({ attachments: [{ url: '/storage/local/assistant-attachments/kept.png' }] });
    await expect.poll(() => posts).toBe(1);
    expect(uploads).toBe(1);
    await other.close();
  } finally { release(); }
});

test('direct video never posts if its provider is disabled while the reference is uploading', async ({ page, context }) => {
  await page.addInitScript(providers => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
    localStorage.setItem('beike_modality_models_v1_video', JSON.stringify(providers.map((provider, index) => ({
      id: 'video-route-' + index, modelId: 'doubao-seedance-2.0-mini', name: '视频线路' + index, channelId: provider.id, modality: 'video',
    }))));
    localStorage.setItem('ai_video_gen_model', 'video-route-0');
  }, providers);
  let release!: () => void;
  const hold = new Promise<void>(resolve => { release = resolve; });
  const isUpload = (url: URL) => ['/api/generate/upload-ref', '/api/assets/storage/upload'].includes(url.pathname);
  await page.route(isUpload, async route => {
    await hold;
    return route.fulfill({ json: { success: true, url: 'https://asset-fixture.example/ref.mp4' } });
  });
  let posts = 0;
  await page.route('**/api/generate/video', route => {
    posts++;
    return route.fulfill(intercepted);
  });
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('button', { name: 'Agent模式', exact: true }).click();
  await page.getByRole('button', { name: '视频生成', exact: true }).click();
  await expect(composer.getByTitle(/当前模型：.*Seedance 2\.0 Mini.*渠道甲/)).toBeVisible();
  await composer.getByRole('textbox', { name: '提示词' }).fill('根据参考视频继续生成');
  await composer.locator('input[type="file"]').first().setInputFiles(fixtureVideoPath());
  const upload = page.waitForRequest(request => isUpload(new URL(request.url())));
  await composer.getByRole('button', { name: '开始生成视频' }).click();
  try {
    await upload;
    const other = await context.newPage();
    await other.goto('/app_logo.png');
    await other.evaluate(providers => localStorage.setItem('beike_api_providers_v2', JSON.stringify([
      { ...providers[0], enabled: false }, providers[1],
    ])), providers);
    release();
    await expect(page.getByText(/原生成线路已停用、移除或变更/).first()).toBeVisible();
    expect(posts).toBe(0);
    await other.close();
  } finally { release(); }
});

test('Agent sends only the named PDF beyond the history window', async ({ page }) => {
  await configureCustomReviewSkill(page);
  await configureAgentModel(page);
  await page.addInitScript(() => {
    const start = Date.now() - 5000;
    const tasks = Array.from({ length: 13 }, (_, index) => {
      const name = index === 0 ? 'original.pdf' : 'recent.pdf';
      const id = 'agent-file:doc-' + index;
      const docs = index === 0 || index === 12 ? [{ id, type: 'document', name, url: '', extractedText: name + ' 正文' }] : [];
      return {
        id: 'agent-task-long-' + index, sessionId: 'long-doc', mediaType: 'agent', status: 'SUCCESS',
        prompt: '会话内容 ' + index, createdAt: start + index, agentTurn: { reply: '已阅读 ' + index },
        referenceImages: docs.map(doc => doc.id), agentDocuments: docs,
      };
    });
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id: 'long-doc', title: '长会话文档', createdAt: start, tasks: tasks.reverse() }]));
  });
  await page.route('**/api/assistant/turn/start', route => route.fulfill(intercepted));
  await page.goto('/');
  await page.getByRole('button', { name: '长会话文档', exact: true }).click();
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('textbox', { name: '提示词' }).click();
  await composer.getByRole('button', { name: '技能', exact: true }).click();
  await page.getByRole('button', { name: '使用技能 我的素材审校', exact: true }).click();
  await page.keyboard.insertText('只用第一轮上传的 original.pdf 做分镜');
  const sent = page.waitForRequest('**/api/assistant/turn/start');
  await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
  const body = (await sent).postDataJSON();
  expect(body.skillId).toBe('custom-media-review');
  expect(body.messages[0].content).toBe('会话内容 3');
  expect(body.messages.flatMap((message: { attachments?: unknown[] }) => message.attachments ?? [])).toEqual([
    expect.objectContaining({ name: 'original.pdf', type: 'document', extractedText: 'original.pdf 正文' }),
  ]);
});

test('a snapshot 404 before the original request arrives only delays recovery', async ({ page, context }) => {
  await page.addInitScript(({ providers, models }) => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
    localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models));
    localStorage.setItem('beike_assistant_selected_model', 'route-a');
  }, { providers, models });
  let release!: () => void;
  const hold = new Promise<void>(resolve => { release = resolve; });
  const posts: Array<{ turnId: string; threadId: string; customBaseUrl: string }> = [];
  const queries: string[] = [];
  await page.route('**/api/assistant/turn/start', async route => {
    posts.push(route.request().postDataJSON());
    await hold;
    await route.abort('connectionreset');
  });
  await page.route('**/api/assistant/turns/*/snapshot', route => {
    const id = new URL(route.request().url()).pathname.split('/').at(-2)!;
    queries.push(id);
    if (queries.length === 1) return route.fulfill({ status: 404, json: { success: false } });
    return route.fulfill({ json: { success: true, snapshot: {
      id, threadId: posts[0].threadId, status: 'completed',
      items: [{ id: 'answer', kind: 'agentMessage', status: 'done', content: '已恢复原线路的回答' }],
    } } });
  });
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('textbox', { name: '提示词' }).fill('断线后核对原请求');
  await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
  try {
    await expect.poll(() => posts.length).toBe(1);
    const other = await context.newPage();
    await other.goto('/app_logo.png');
    await other.evaluate(({ providers, models }) => {
      localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers.slice(1)));
      localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models.slice(1)));
    }, { providers, models });
    await composer.getByRole('textbox', { name: '提示词' }).click();
    await expect(composer.getByTitle('未配置模型', { exact: true })).toBeVisible();
    release();
    await expect(page.getByText('已恢复原线路的回答', { exact: true })).toBeVisible();
    expect(posts).toHaveLength(1);
    expect(posts[0].customBaseUrl).toBe(providers[0].baseUrl);
    expect(queries).toEqual([posts[0].turnId, posts[0].turnId]);
    await other.close();
  } finally { release(); }
});

test('a failed Agent card submits only one retry across repeat clicks and tabs', async ({ page, context, baseURL }) => {
  await page.addInitScript(({ providers, models }) => {
    if (localStorage.getItem('drawing_history_v2')) return;
    localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
    localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models));
    localStorage.setItem('beike_assistant_selected_model', 'route-a');
    const createdAt = Date.now() - 1000;
    const task = { id: 'agent-task-double-click', mediaType: 'agent', sessionId: 'double-click', model: 'gpt-6.1-sol',
      modelRouteKey: 'route-a', prompt: '重复重试测试', createdAt, status: 'FAILURE', failReason: '对话已中断，可重试' };
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id: task.sessionId, title: '重复重试测试', createdAt, tasks: [task] }]));
  }, { providers, models });
  let release!: () => void;
  const hold = new Promise<void>(resolve => { release = resolve; });
  const posts: Array<{ turnId: string; customBaseUrl: string }> = [];
  await context.route('**/api/assistant/turn/start', async route => {
    expect(new URL(route.request().url()).origin).toBe(baseURL);
    posts.push(route.request().postDataJSON());
    await hold;
    return route.fulfill({ contentType: 'text/event-stream', body:
      'data: {"type":"item/started","kind":"agentMessage","itemId":"reply"}\n\ndata: {"type":"item/agentMessage/completed","itemId":"reply","content":"重试完成"}\n\ndata: {"type":"turn/completed"}\n\n' });
  });
  await page.goto('/');
  await page.getByRole('button', { name: '重复重试测试', exact: true }).click();
  await expect.poll(() => page.evaluate(() => localStorage.getItem('drawing_history_v2'))).toContain('agent-task-double-click');
  const other = await context.newPage();
  await other.goto('/');
  await other.getByRole('button', { name: '重复重试测试', exact: true }).click();
  const retry = (tab: typeof page) => failedAgentReply(tab).getByRole('button', { name: '重新生成回答' });
  try {
    await retry(page).evaluate(button => {
      const element = button as HTMLButtonElement;
      element.click();
      element.click();
    });
    await expect.poll(() => posts.length).toBe(1);
    await retry(other).click();
    release();
    await expect(page.getByText('重试完成', { exact: true })).toBeVisible();
    await expect(other.getByText(/这条消息已经发起过重试|原任务仍在另一个页面处理/)).toBeVisible();
    expect(posts).toHaveLength(1);
    expect(posts[0]).toMatchObject({ turnId: expect.stringMatching(/^turn-agent-task-retry-/), customBaseUrl: providers[0].baseUrl });
  } finally { release(); await other.close(); }
});

test('canvas sidebar retries a 400 explicitly rejected before the model was claimed', async ({ page }) => {
  await page.addInitScript(({ providers, models }) => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
    localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models));
    localStorage.setItem('beike_assistant_selected_model', 'route-a');
  }, { providers, models });
  const requests: Array<{ id: string; url: string | undefined; text: string }> = [];
  await page.route('**/api/assistant/turn/start', route => {
    const body = route.request().postDataJSON();
    requests.push({ id: body.turnId, url: body.customBaseUrl || route.request().headers()['x-custom-base-url'], text: body.messages.at(-1).content });
    if (requests.length === 1) return route.fulfill({ status: 400, json: { success: false, error: '线路配置有误', submissionNotDispatched: true } });
    return route.fulfill({ json: { success: true, reply: '配置修复后正常发送' } });
  });
  await page.goto('/?view=video_sales');
  await page.getByRole('region', { name: '最近画布' }).getByRole('button', { name: '新建画布', exact: true }).click();
  await openAssistantDrawer(page, true);
  const drawer = page.getByRole('dialog', { name: '贝壳 Agent 助手' });
  await drawer.getByRole('textbox').last().fill('核对原始提示词');
  await drawer.getByRole('button', { name: '发送消息', exact: true }).click();
  await expect(drawer.getByText('助手请求失败，请重试。', { exact: true })).toBeVisible();
  await drawer.getByRole('button', { name: '继续重试', exact: true }).click();
  await expect(drawer.getByText('配置修复后正常发送', { exact: true })).toBeVisible();
  expect(requests).toHaveLength(2);
  expect(requests[1]).toMatchObject({ url: providers[0].baseUrl, text: '核对原始提示词' });
  expect(requests[1].id).not.toBe(requests[0].id);
});

test('another tab restores a completed attachment slot and uploads only the unfinished file', async ({ page, context }) => {
  await page.addInitScript(({ providers, models }) => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
    localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models));
    localStorage.setItem('beike_assistant_selected_model', 'route-a');
  }, { providers, models });
  let releaseFirst!: () => void;
  const firstUpload = new Promise<void>(resolve => { releaseFirst = resolve; });
  let release!: () => void;
  const hold = new Promise<void>(resolve => { release = resolve; });
  const uploads: Array<Buffer | null> = [];
  const posts: Array<{ customBaseUrl: string; messages: Array<{ attachments?: unknown[] }> }> = [];
  await context.route('**/api/assistant/media', async route => {
    const count = uploads.push(route.request().postDataBuffer());
    if (count === 1) await firstUpload;
    if (count === 2) await hold;
    await route.fulfill({ json: { success: true, url: '/storage/local/assistant-attachments/checkpoint-' + count + '.png' } }).catch(() => undefined);
  });
  await context.route('**/api/assistant/turn/start', route => {
    posts.push(route.request().postDataJSON());
    return route.fulfill(intercepted);
  });
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('textbox', { name: '提示词' }).fill('核对跨标签素材');
  await composer.locator('input[type=file]').first().setInputFiles([
    'src/client/public/app_logo.png',
    'src/client/public/generated/workbook/thumbs/workbook-01.jpg',
  ]);
  await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
  const other = await context.newPage();
  try {
    await expect.poll(() => uploads.length).toBe(1);
    await expect.poll(() => page.evaluate(() => localStorage.getItem('drawing_history_v2'))).toContain('核对跨标签素材');
    await other.goto('/');
    await other.getByRole('button', { name: '核对跨标签素材', exact: true }).click();
    const retry = other.getByRole('button', { name: '重新生成回答', exact: true });
    await expect(retry).toBeVisible();
    releaseFirst();
    await expect.poll(() => uploads.length).toBe(2);
    await expect.poll(() => page.evaluate(() => localStorage.getItem('drawing_history_v2'))).toContain('checkpoint-1.png');
    await retry.click();
    await expect(other.getByText('原任务仍在另一个页面处理，请等待原任务结束', { exact: true })).toBeVisible();
    expect(uploads).toHaveLength(2);
    expect(posts).toHaveLength(0);
    await page.close();
    release();
    await retry.click();
    await expect.poll(() => posts.length).toBe(1);
    expect(uploads).toHaveLength(3);
    expect(uploads[2]).toEqual(uploads[1]);
    expect(posts).toHaveLength(1);
    expect(posts[0].customBaseUrl).toBe(providers[0].baseUrl);
    expect(posts[0].messages.at(-1)?.attachments).toMatchObject([
      { url: '/storage/local/assistant-attachments/checkpoint-1.png', mentionName: '附件1' },
      { url: '/storage/local/assistant-attachments/checkpoint-3.png', mentionName: '附件2' },
    ]);
  } finally { releaseFirst(); release(); await other.close(); }
});

test('switching sidebar conversations during upload saves the completed file in the original draft', async ({ page }) => {
  await page.addInitScript(({ providers, models }) => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
    localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models));
    localStorage.setItem('beike_assistant_selected_model', 'route-a');
    const now = Date.now();
    localStorage.setItem('ai_assistant_current_session_id', 'upload-draft-a');
    localStorage.setItem('ai_assistant_sessions', JSON.stringify(['原上传会话', '另一条会话'].map((title, index) => ({
      id: index ? 'upload-draft-b' : 'upload-draft-a', title, createdAt: now, updatedAt: now, messages: [],
    }))));
  }, { providers, models });
  let release!: () => void;
  const hold = new Promise<void>(resolve => { release = resolve; });
  const uploads: Array<Buffer | null> = [];
  const posts: Array<{ threadId: string; messages: Array<{ attachments?: unknown[] }> }> = [];
  await page.route('**/api/assistant/media', async route => {
    const count = uploads.push(route.request().postDataBuffer());
    if (count === 1) await hold;
    if (count === 2) return route.fulfill({ status: 422, json: { success: false, error: '第二份素材暂时失败' } });
    return route.fulfill({ json: { success: true, url: '/storage/local/assistant-attachments/sidebar-' + count + '.png' } });
  });
  await page.route('**/api/assistant/turn/start', route => {
    posts.push(route.request().postDataJSON());
    return route.fulfill(intercepted);
  });
  await page.goto('/?view=video_sales');
  await page.getByRole('region', { name: '最近画布' }).getByRole('button', { name: '新建画布', exact: true }).click();
  await openAssistantDrawer(page, true);
  const drawer = page.getByRole('dialog', { name: '贝壳 Agent 助手' });
  const switchTo = async (title: string) => {
    await drawer.getByRole('button', { name: '历史对话', exact: true }).click();
    await drawer.getByRole('dialog', { name: '历史对话' }).getByRole('button', { name: title, exact: true }).click();
  };
  await drawer.getByRole('textbox').last().fill('原草稿的两张图');
  await drawer.locator('input[type=file][accept^="image/"]').setInputFiles([
    'src/client/public/app_logo.png', 'src/client/public/generated/workbook/thumbs/workbook-01.jpg',
  ]);
  await drawer.getByRole('button', { name: '发送消息', exact: true }).click();
  try {
    await expect.poll(() => uploads.length).toBe(1);
    await switchTo('另一条会话');
    await drawer.getByRole('textbox').last().fill('另一个草稿');
    release();
    await expect(page.getByText('素材保存失败，请重试。', { exact: true })).toBeVisible();
    expect(posts).toHaveLength(0);
    await expect(drawer.getByRole('textbox').last()).toHaveText('另一个草稿');
    await switchTo('原上传会话');
    await expect(drawer.getByRole('textbox').last()).toHaveText('原草稿的两张图');
    await drawer.getByRole('button', { name: '发送消息', exact: true }).click();
    await expect.poll(() => posts.length).toBe(1);
    expect(uploads).toHaveLength(3);
    expect(uploads[2]).toEqual(uploads[1]);
    expect(posts[0]).toMatchObject({ threadId: 'upload-draft-a' });
    expect(posts[0].messages.at(-1)?.attachments).toMatchObject([
      { url: '/storage/local/assistant-attachments/sidebar-1.png' }, { url: '/storage/local/assistant-attachments/sidebar-3.png' },
    ]);
  } finally { release(); }
});

test('an old card explicitly reroutes the original prompt, skill and saved media', async ({ page }) => {
  await page.addInitScript(({ providers, models }) => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
    localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models.slice(1)));
    localStorage.setItem('beike_assistant_selected_model', 'route-a');
    const createdAt = Date.now() - 5000;
    const task = {
      id: 'agent-task-reroute-old', mediaType: 'agent', sessionId: 'reroute-old', model: 'gpt-6.1-sol',
      prompt: '提取原参考图的构图', createdAt, status: 'FAILURE', failReason: '对话已中断，可重试',
      referenceImages: ['/storage/local/assistant-attachments/original.png'],
      agentRequest: { skill: { skillId: 'custom-media-review', systemPrompt: '保留原技能指令', resources: [] }, reasoningEffort: 'low' },
    };
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id: task.sessionId, title: '旧任务重选线路', createdAt, tasks: [task] }]));
  }, { providers, models });
  const posts: Array<{ model: string; customBaseUrl: string; skillId: string; systemPrompt: string; messages: Array<{ content: string; attachments?: unknown[] }> }> = [];
  await page.route('**/api/assistant/turn/start', route => {
    posts.push(route.request().postDataJSON());
    return route.fulfill(intercepted);
  });
  await page.goto('/');
  await page.getByRole('button', { name: '旧任务重选线路', exact: true }).click();
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('textbox', { name: '提示词' }).click();
  await composer.getByTitle('未配置模型', { exact: true }).click();
  const picker = page.getByRole('dialog', { name: '选择模型' });
  await picker.getByRole('button', { name: '自配', exact: true }).click();
  await picker.getByRole('group', { name: '服务商筛选' }).getByRole('button', { name: '渠道乙', exact: true }).click();
  await picker.getByRole('button', { name: /Sol/i }).first().click();
  const original = failedAgentReply(page);
  await original.getByRole('button', { name: '重新生成回答', exact: true }).click();
  await expect(page.getByText(/旧记录缺少原线路标识/)).toBeVisible();
  expect(posts).toHaveLength(0);
  await original.getByRole('button', { name: '用当前线路重发', exact: true }).click();
  await expect.poll(() => posts.length).toBe(1);
  expect(posts).toHaveLength(1);
  expect(posts[0]).toMatchObject({ model: 'gpt-6.1-sol', customBaseUrl: providers[1].baseUrl, skillId: 'custom-media-review' });
  expect(posts[0].systemPrompt).toContain('保留原技能指令');
  expect(posts[0].messages.at(-1)).toMatchObject({
    content: '提取原参考图的构图', attachments: [{ url: '/storage/local/assistant-attachments/original.png', mentionName: '附件1' }],
  });
});

for (const storageCondition of ['autosave disabled', 'receipt quota exceeded'] as const) {
  test(`Agent receipt is required before dispatch when ${storageCondition}`, async ({ page, context }) => {
    await page.addInitScript(({ providers, models, storageCondition }) => {
      if (storageCondition === 'autosave disabled') localStorage.setItem('project_autosave_enabled', 'false');
      else {
        const original = Storage.prototype.setItem;
        Storage.prototype.setItem = function (key, value) {
          if (key === 'drawing_history_v2' && /"taskId":"turn-agent-task-retry-/.test(value)) {
            throw new DOMException('Test full storage', 'QuotaExceededError');
          }
          return original.call(this, key, value);
        };
      }
      localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
      localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models));
      localStorage.setItem('beike_assistant_selected_model', 'route-a');
      const createdAt = Date.now() - 1000;
      const task = { id: 'agent-task-storage-test', mediaType: 'agent', sessionId: 'storage-test', model: 'gpt-6.1-sol', modelRouteKey: 'route-a',
        prompt: '验证回执', createdAt, status: 'FAILURE', failReason: '对话已中断，可重试', referenceImages: ['/storage/local/assistant-attachments/storage.png'] };
      localStorage.setItem('drawing_sessions', JSON.stringify([{ id: task.sessionId, title: '回执存储测试', createdAt, tasks: [task] }]));
    }, { providers, models, storageCondition });
    const posts: Array<{ turnId: string; threadId: string; customBaseUrl: string }> = [];
    const gets: string[] = [];
    let release!: () => void;
    const hold = new Promise<void>(resolve => { release = resolve; });
    await context.route('**/api/assistant/turn/start', async route => {
      posts.push(route.request().postDataJSON());
      await hold;
      await route.abort('connectionreset').catch(() => undefined);
    });
    await context.route('**/api/assistant/turns/*/snapshot', route => {
      const id = new URL(route.request().url()).pathname.split('/').at(-2)!;
      gets.push(id);
      if (gets.length === 1) return route.fulfill({ status: 404, json: { success: false } });
      return route.fulfill({ json: { success: true, snapshot: { id, threadId: posts[0].threadId, status: 'completed',
        items: [{ id: 'reply', kind: 'agentMessage', status: 'done', content: '找回原回答' }] } } });
    });
    try {
      await page.goto('/');
      await page.getByRole('button', { name: '回执存储测试', exact: true }).click();
      await failedAgentReply(page).getByRole('button', { name: '重新生成回答' }).click();
      if (storageCondition === 'receipt quota exceeded') {
        await expect(page.getByText(/无法保存生成任务与回执，已阻止提交/)).toBeVisible();
        expect(posts).toHaveLength(0);
        expect(gets).toHaveLength(0);
        return;
      }
      await expect.poll(() => posts.length).toBe(1);
      expect(await page.evaluate(() => localStorage.getItem('drawing_history_v2'))).toContain(posts[0].turnId);
      await page.close();
      release();
      const other = await context.newPage();
      await other.goto('/');
      await other.getByRole('button', { name: '回执存储测试', exact: true }).click();
      await expect(other.getByText('找回原回答', { exact: true })).toBeVisible();
      expect(posts).toHaveLength(1);
      expect(posts[0].customBaseUrl).toBe(providers[0].baseUrl);
      expect(gets).toEqual([posts[0].turnId, posts[0].turnId]);
    } finally { release(); }
  });
}

for (const originState of ['explicit 400', 'terminal failure'] as const) {
  test(`sidebar deduplicates two stale tabs after ${originState}`, async ({ page, context }) => {
    const sessionId = 'sidebar-stale-' + crypto.randomUUID();
    const oldTurn = sessionId + '-original';
    await context.addInitScript(({ providers, models, sessionId, oldTurn, originState }) => {
      if (localStorage.getItem('sidebar-stale-seeded')) return;
      localStorage.setItem('sidebar-stale-seeded', 'yes');
      localStorage.setItem('beike_api_providers_v2', JSON.stringify(providers));
      localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify(models));
      localStorage.setItem('beike_assistant_selected_model', 'route-a');
      const now = Date.now();
      localStorage.setItem('ai_assistant_current_session_id', sessionId);
      localStorage.setItem('ai_assistant_sessions', JSON.stringify([{
        id: sessionId, title: '侧栏并发重试', createdAt: now, updatedAt: now, messages: [
          { id: 'stale-user', role: 'user', timestamp: now, content: '沿用原侧栏素材',
            attachments: [{ type: 'image', url: '/storage/local/assistant-attachments/sidebar-original.png' }] },
          { id: 'stale-assistant', role: 'assistant', timestamp: now + 1, content: '', error: true, turnId: oldTurn,
            submissionNotDispatched: originState === 'explicit 400', interruptionReason: '原侧栏任务失败' },
        ],
      }]));
      localStorage.setItem('ai_assistant_turn_receipt:' + sessionId + ':stale-assistant',
        JSON.stringify({ sessionId, messageId: 'stale-assistant', turnId: oldTurn }));
    }, { providers, models, sessionId, oldTurn, originState });
    const posts: Array<{ turnId: string; messages: Array<{ content: string; attachments?: unknown[] }> }> = [];
    const gets: string[] = [];
    let release!: () => void;
    const hold = new Promise<void>(resolve => { release = resolve; });
    await context.route('**/api/assistant/turn/start', async route => {
      posts.push(route.request().postDataJSON());
      await hold;
      return route.fulfill({ json: { success: true, reply: '本次侧栏重试已完成' } });
    });
    await context.route('**/api/assistant/turns/*/snapshot', route => {
      const id = new URL(route.request().url()).pathname.split('/').at(-2)!;
      gets.push(id);
      return route.fulfill({ json: { success: true, snapshot: { id, threadId: sessionId, status: id === oldTurn ? 'failed' : 'completed',
        items: id === oldTurn ? [] : [{ id: 'reply', kind: 'agentMessage', status: 'done', content: '找回另一页的回答' }] } } });
    });
    const open = async (tab: typeof page) => {
      await tab.goto('/?view=video_sales');
      await tab.getByRole('region', { name: '最近画布' }).getByRole('button', { name: '新建画布', exact: true }).click();
      await openAssistantDrawer(tab, true);
      return tab.getByRole('dialog', { name: '贝壳 Agent 助手' });
    };
    const other = await context.newPage();
    try {
      const drawer = await open(page);
      const stale = await open(other);
      const retry = (target: typeof drawer) => target.getByRole('button', { name: '继续重试', exact: true });
      await retry(drawer).click();
      await expect.poll(() => posts.length).toBe(1);
      await retry(stale).click();
      await expect(other.getByText('这条消息正在另一个页面重试。', { exact: true })).toBeVisible();
      release();
      await expect(drawer.getByText('本次侧栏重试已完成', { exact: true })).toBeVisible();
      // 回答先显示，归档完成后输入框才结束发送状态并释放跨页重试锁。
      await expect(drawer.getByRole('button', { name: '发送消息', exact: true })).toBeVisible();
      await retry(stale).click();
      await expect(stale.getByText('找回另一页的回答', { exact: true })).toBeVisible();
      expect(posts).toHaveLength(1);
      expect(posts[0].messages.at(-1)).toMatchObject({
        content: '沿用原侧栏素材', attachments: [{ url: '/storage/local/assistant-attachments/sidebar-original.png' }],
      });
      expect(gets).toEqual(originState === 'explicit 400' ? [posts[0].turnId] : [oldTurn, posts[0].turnId]);
    } finally { release(); await other.close(); }
  });
}

test('Agent sends the numbered image, previous video and named PDF without the old video', async ({ page }) => {
  await configureAgentModel(page);
  await page.addInitScript(() => {
    const now = Date.now() - 5000;
    const file = { id: 'agent-file:video-doc', type: 'document', name: '视频分析.pdf', url: '', extractedText: '这是指定的文档正文' };
    const tasks = Array.from({ length: 13 }, (_, index) => ({
      id: 'agent-task-mixed-' + index, sessionId: 'mixed-numbered', mediaType: 'agent', status: 'SUCCESS',
      prompt: '历史 ' + (index + 1), createdAt: now + index, agentTurn: { reply: '已读取' },
      referenceImages: index === 0 ? ['/storage/local/assistant-attachments/first.png', '/storage/local/browser-test/source.mp4', file.id]
        : index === 12 ? ['/storage/local/browser-test/timeline.mp4'] : [],
      agentDocuments: index === 0 ? [file] : [],
    }));
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id: 'mixed-numbered', title: '混合素材回归', createdAt: now, tasks: tasks.reverse() }]));
  });
  const posts: Array<{ messages: Array<{ attachments?: unknown[] }> }> = [];
  await page.route('**/api/assistant/turn/start', route => {
    posts.push(route.request().postDataJSON());
    return route.fulfill(intercepted);
  });
  await page.goto('/');
  await page.getByRole('button', { name: '混合素材回归', exact: true }).click();
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('textbox', { name: '提示词' }).fill('比较第一轮的图片和上一轮的视频，并读取第一轮上传的 视频分析.pdf');
  await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
  await expect.poll(() => posts.length).toBe(1);
  expect(posts).toHaveLength(1);
  expect(posts[0].messages.flatMap(message => message.attachments ?? [])).toEqual([
    expect.objectContaining({ url: '/storage/local/assistant-attachments/first.png', mentionName: '附件1' }),
    expect.objectContaining({ name: '视频分析.pdf', extractedText: '这是指定的文档正文', mentionName: '附件2' }),
    expect.objectContaining({ url: '/storage/local/browser-test/timeline.mp4', mentionName: '附件3' }),
  ]);
});

test('Agent stops on a failed terminal snapshot even if the next event never arrives', async ({ page }) => {
  await configureAgentModel(page);
  let queries = 0;
  await page.route('**/api/assistant/turns/*/snapshot', route => { queries++; return route.abort(); });
  await page.route('**/api/assistant/turn/start', route => {
    const { turnId, threadId } = route.request().postDataJSON();
    return route.fulfill({ contentType: 'text/event-stream', body: [
      { type: 'turn/started', turnId, threadId },
      { type: 'turn/snapshot', snapshot: { id: turnId, threadId, status: 'failed', items: [], error: '原对话模型线路已停用或不可用' } },
    ].map(event => 'data: ' + JSON.stringify(event) + '\n\n').join('') });
  });
  await page.goto('/');
  await page.getByRole('textbox', { name: '提示词' }).fill('检查失败终态');
  await page.getByRole('button', { name: '发送给 Agent 助手' }).click();
  await expect(page.getByRole('button', { name: '重新生成回答' })).toBeVisible();
  await expect(page.getByText(/原对话模型线路已停用或不可用/)).toBeVisible();
  expect(queries).toBe(0);
});

test('Agent retry never sends a video from a deleted source turn', async ({ page }) => {
  await configureAgentModel(page);
  await page.addInitScript(() => {
    if (localStorage.getItem('drawing_history_v2')) return;
    const createdAt = Date.now() - 1000;
    const task = { id: 'agent-task-reference-to-delete', mediaType: 'agent', sessionId: 'source-to-delete', status: 'SUCCESS',
      prompt: '上一轮的视频', createdAt, referenceImages: ['/storage/local/browser-test/source.mp4'], agentTurn: { reply: '第一轮的视频解读' } };
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id: task.sessionId, title: '历史视频删除验证', createdAt, tasks: [task] }]));
  });
  const bodies: unknown[] = [];
  await page.route('**/api/assistant/turn/start', route => {
    bodies.push(route.request().postDataJSON());
    return route.fulfill({ status: 422, json: { error: 'fixture' } });
  });
  await page.goto('/');
  await page.getByRole('button', { name: '历史视频删除验证', exact: true }).click();
  await page.getByRole('textbox', { name: '提示词' }).fill('对比第一条视频的开场，并保存到提示词资产库');
  await page.getByRole('button', { name: '发送给 Agent 助手' }).click();
  await expect(page.getByText('助手请求失败，请重试。', { exact: true })).toBeVisible();
  expect(bodies).toHaveLength(1);
  expect(JSON.stringify(bodies[0])).toContain('/storage/local/browser-test/source.mp4');
  const firstTurn = page.getByText('第一轮的视频解读', { exact: true });
  await firstTurn.locator('xpath=ancestor::*[@aria-label="Agent 回复"]').getByRole('button', { name: '删除本轮对话' }).click();
  await expect(firstTurn).toHaveCount(0);
  await page.getByRole('button', { name: '重新生成回答', exact: true }).click();
  await expect(page.getByText(/原参考图片或视频已删除或无法恢复/)).toBeVisible();
  expect(bodies).toHaveLength(1);
});
