import { configureAgentModel, configureModalityModels, expect, fixtureAuthSession, fixtureProvider, fixtureRelayAccount, test } from './browser-fixtures';

const posterTitle = '山野都会 · 春季艾草面包';

test('home composer accepts input without a focus outline', async ({ page }) => {
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  const editor = composer.getByRole('textbox', { name: '提示词' });
  const frame = composer.locator(':scope > div').filter({ has: page.getByRole('textbox', { name: '提示词' }) });

  await expect(frame).toHaveCSS('outline-style', 'none');
  await editor.click();
  await expect(editor).toBeFocused();
  await expect(frame).toHaveCSS('outline-style', 'none');
  await expect.poll(() => editor.evaluate(element => getComputedStyle(element, '::before').position)).toBe('absolute');
  await page.keyboard.insertText('测试插入位置');
  await expect(editor).toHaveText('测试插入位置');
  await editor.press('ControlOrMeta+a');
  await editor.press('Backspace');
  await expect(editor).toBeEmpty();
  await expect(editor).toBeFocused();

  await composer.getByRole('button', { name: /Agent模式/ }).focus();
  await expect(frame).toHaveCSS('outline-style', 'none');
});

test('the skill library keeps creation and personal skills together and reserves builtin optimization for canvas nodes', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const customTitle = '自定义审校';
  await page.route('**/api/catalog/skills', route => route.fulfill({
    json: { success: true, hiddenOfficialRecipes: [], skills: [{ kind: 'assistant', content: {
      id: 'custom-review', name: 'custom-review', displayName: customTitle, description: '逐条检查稿件中的人物和场景',
      prompt: '使用清单核对人物设定和场景。', category: '内容审校', meta: { kind: 'agent', genres: [], tags: [] },
      isBuiltin: false, libraryVersion: 'fixture-v1',
    } }] },
  }));
  await page.addInitScript(() => {
    localStorage.setItem('beike.skills.favorites', JSON.stringify(['assistant:kling-3-prompting']));
  });

  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('button', { name: '技能', exact: true }).click();
  const picker = page.getByRole('dialog', { name: '技能', exact: true });
  await picker.getByRole('button', { name: 'Agent 运行技能', exact: true }).click();
  await expect(picker.getByRole('button', { name: `${customTitle} 逐条检查稿件中的人物和场景`, exact: true })).toBeVisible();
  await expect(picker.getByRole('button', { name: /MiniMax H3 官方提示词|可灵 3.0 提示词/ })).toHaveCount(0);
  await picker.getByRole('button', { name: '关闭技能窗口' }).click();

  await page.getByRole('navigation').getByRole('button', { name: '技能', exact: true }).click();
  const library = page.getByRole('region', { name: '技能', exact: true });
  const scopes = page.getByRole('group', { name: '技能归属' });
  const title = '提示词提取';
  const creation = library.getByRole('button', { name: title, exact: true });
  const personal = library.getByRole('button', { name: customTitle, exact: true });
  await expect(creation).toBeVisible();
  await expect(personal).toBeVisible();
  await expect(page.getByRole('tab', { name: /提示词优化|创作技能|官方视频提示词|社区视频提示词/ })).toHaveCount(0);
  await expect(library.getByRole('button', { name: /MiniMax H3 官方提示词|可灵 3.0 提示词/ })).toHaveCount(0);
  const cover = library.getByRole('button', { name: `查看技能 ${title}`, exact: true });
  await expect(cover.locator('img')).toBeVisible();
  await expect.poll(() => cover.locator('img').evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth > 0)).toBe(true);
  const bounds = await cover.boundingBox();
  expect(bounds!.width / bounds!.height).toBeCloseTo(16 / 9, 1);

  const cardsPerRow = () => library.locator('article').evaluateAll(cards => {
    const rows = new Map<number, number>();
    for (const card of cards) {
      const top = Math.round(card.getBoundingClientRect().top);
      rows.set(top, (rows.get(top) ?? 0) + 1);
    }
    return [...rows.values()];
  });
  await expect.poll(cardsPerRow).toEqual([4, 1]);
  await page.setViewportSize({ width: 1024, height: 900 });
  await expect.poll(cardsPerRow).toEqual([3, 2]);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(cardsPerRow).toEqual([1, 1, 1, 1, 1]);
  await expect.poll(() => library.evaluate(panel => panel.scrollWidth)).toBeLessThanOrEqual(390);

  const search = page.getByRole('textbox', { name: '搜索技能', exact: true });
  await search.fill('人物和场景');
  await expect(personal).toBeVisible();
  await expect(creation).toHaveCount(0);
  await search.fill('MiniMax H3');
  await expect(library.locator('article')).toHaveCount(0);
  await search.clear();

  await library.getByRole('button', { name: `收藏技能 ${title}`, exact: true }).click();
  await scopes.getByRole('button', { name: '收藏', exact: true }).click();
  await expect(library.locator('article')).toHaveCount(1);
  await expect(creation).toBeVisible();
  const unfavorite = library.getByRole('button', { name: `取消收藏 ${title}`, exact: true });
  await expect(unfavorite).toHaveAttribute('aria-pressed', 'true');
  await unfavorite.click();
  await expect(library.locator('article')).toHaveCount(0);

  await scopes.getByRole('button', { name: '我的', exact: true }).click();
  await expect(creation).toHaveCount(0);
  await personal.click();
  const detail = page.getByRole('dialog', { name: `${customTitle} 技能`, exact: true });
  await expect(detail.locator('header').getByText('逐条检查稿件中的人物和场景', { exact: true })).toBeVisible();
  const selection = detail.getByRole('switch', { name: `本次指定 ${customTitle}`, exact: true });
  await selection.click();
  await expect(selection).toBeChecked();
  await detail.getByRole('button', { name: '关闭详情', exact: true }).click();
  await library.getByRole('button', { name: `使用技能 ${customTitle}`, exact: true }).click();
  const editor = page.getByRole('textbox', { name: '提示词', exact: true });
  await expect(editor.locator(`[data-skill-name="${customTitle}"]`)).toHaveCount(1);
});

test('a new home skill draft cannot satisfy its media requirement using another conversation', async ({ page }) => {
  await configureAgentModel(page);
  await page.addInitScript(() => {
    const createdAt = Date.now();
    const task = { id: 'agent-task-old-media', mediaType: 'agent', status: 'SUCCESS', sessionId: 'old-media',
      prompt: '上一轮有素材', createdAt, referenceImages: ['/storage/local/browser-test/reference.png'], agentTurn: { reply: '已分析' } };
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id: 'old-media', title: '已有素材的对话', createdAt, tasks: [task] }]));
    localStorage.setItem('drawing_current_session_id', 'old-media');
  });
  await page.goto('/');
  const oldConversation = page.getByRole('button', { name: '已有素材的对话', exact: true });
  await expect(oldConversation).toBeVisible();
  await oldConversation.click();
  await page.getByRole('button', { name: '创作', exact: true }).click();
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('button', { name: '技能', exact: true }).click();
  await page.getByRole('button', { name: '使用技能 提示词提取', exact: true }).click();
  await page.keyboard.insertText('只提取构图和光线');
  const send = composer.getByRole('button', { name: '发送给 Agent 助手' });
  const tooltip = composer.getByRole('tooltip');
  await expect(send).toBeDisabled();
  await expect(send).toHaveAccessibleDescription('请先上传要分析的图片或视频。');
  await send.hover();
  await expect(tooltip).toHaveText('请先上传要分析的图片或视频。');
  await send.focus();
  await page.mouse.move(0, 0);
  await expect(tooltip).toBeVisible();
  await composer.locator('input[type="file"]').first().setInputFiles('src/client/public/app_logo.png');
  await expect(send).toBeEnabled();
  await expect(tooltip).toHaveCount(0);
});

test('switching to a creation skill validates media already in the draft', async ({ page }) => {
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.locator('input[type="file"]').first().setInputFiles('src/client/assets/skill-examples/cinematic-storyboard.mp4');
  const video = composer.locator('video').first();
  await expect(video).toHaveAttribute('src', /\S+/);
  const uploadedSource = await video.evaluate(element => element.getAttribute('src') ?? '');
  await composer.getByRole('button', { name: '技能', exact: true }).click();
  await page.getByRole('button', { name: '使用技能 电影分镜', exact: true }).click();
  await page.keyboard.insertText('设计一个站台的三镜头分镜');
  await expect(composer.getByRole('button', { name: '发送给 Agent 助手' })).toBeDisabled();
  await expect(video).toHaveAttribute('src', uploadedSource);
  await composer.getByRole('textbox', { name: '提示词' }).press('Enter');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('把想法，交给 Agent');
});

test('the home model picker lays out four API providers per row', async ({ page }) => {
  const names = ['Comfly', 'Soon studio', '极力方舟', '极塔海螺 H3', '第五渠道'];
  await page.addInitScript(({ provider, names }) => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify(names.map((name, index) => ({
      ...provider, id: `provider-${index}`, name, baseUrl: `https://provider-${index}.example.com/v1`,
    }))));
    localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify([
      { id: 'fixture-chat', name: 'GPT-6.1 Sol', modelId: 'gpt-6.1-sol', channelId: 'provider-0', modality: 'chat' },
    ]));
  }, { provider: fixtureProvider, names });
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByTitle(/^当前模型：/).click();
  const picker = page.getByRole('dialog', { name: '选择模型', exact: true });
  await picker.getByRole('button', { name: 'API', exact: true }).click();
  const providers = picker.getByRole('group', { name: '服务商筛选' }).getByRole('button');
  await expect(providers).toHaveText(names);

  const rows = await providers.evaluateAll(buttons => buttons.map(button => Math.round(button.getBoundingClientRect().top)));
  expect(rows.slice(0, 4)).toEqual(Array(4).fill(rows[0]));
  expect(rows[4]).toBeGreaterThan(rows[0]);
  const fourthProvider = providers.getByText('极塔海螺 H3', { exact: true });
  await fourthProvider.click();
  await expect(fourthProvider).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(() => fourthProvider.evaluate(button => button.scrollWidth <= button.clientWidth)).toBe(true);
});

test('home blocks Agent sending without an available model and keeps the draft', async ({ page }) => {
  await page.addInitScript(dismissed => {
    localStorage.setItem('beike_modality_dismissed_defaults_v1_chat', JSON.stringify(dismissed));
    localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify([
      { id: 'off-route', modelId: 'gpt-6-luna', name: '停用线路', channelId: 'unavailable-provider', modality: 'chat' },
    ]));
  }, ['chat_openai_gpt', ...[
    'gpt-6.1-sol', 'gpt-6.1-terra', 'gpt-6-astra', 'gpt-5.6-sol', 'gemini-4-argon', 'gemini-3.8-flash',
    'claude-opus-5-5', 'claude-fable-5-1', 'claude-opus-5', 'claude-opus-4-8', 'grok-4.7', 'deepseek-v4.1-flash',
    'kimi-k3.1-pro', 'doubao-seed-2-0-pro-260215', 'glm-5.3', 'mimo-v2.6-pro',
  ].map(id => `chat_catalog_${id}`)]);
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await expect(composer.getByTitle('未配置模型', { exact: true })).toBeVisible();
  const input = composer.getByRole('textbox', { name: '提示词' });
  await input.fill('这份草稿要等配置后再发');
  await expect(composer.getByRole('button', { name: '发送给 Agent 助手' })).toBeDisabled();
  await input.press('Enter');
  await expect(input).toHaveText('这份草稿要等配置后再发');
  await expect(page.getByText('请先配置并选择可用的对话模型', { exact: true }).first()).toBeVisible();
});

test('home audio mode preserves an existing attachment and refuses new visual uploads', async ({ page }) => {
  await configureModalityModels(page, [{
    modality: 'voice',
    models: [{ id: 'test-voice', modelId: 'speech-2.8-hd', name: '首页测试语音模型', modality: 'voice' }],
  }]);
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  const input = composer.getByRole('textbox', { name: '提示词' });
  await input.fill('需要合成的文字');
  await composer.locator('input[type="file"]').first().setInputFiles('src/client/public/app_logo.png');
  await expect(composer.getByRole('img', { name: '参考素材-1' })).toBeVisible();
  await composer.getByRole('button', { name: 'Agent模式', exact: true }).click();
  await page.getByRole('button', { name: '音频生成', exact: true }).click();
  const send = composer.getByTitle('开始生成音频', { exact: true });
  await expect(composer.getByRole('button', { name: '上传素材', exact: true })).toHaveCount(0);
  await expect(send).toBeDisabled();
  await expect(composer.getByRole('img', { name: '参考素材-1' })).toBeVisible();
  await composer.getByRole('button', { name: '移除参考素材', exact: true }).click();
  await expect(input).toHaveText('需要合成的文字');
  await expect(send).toBeEnabled();
  const transfer = await page.evaluateHandle(() => {
    const data = new DataTransfer();
    data.items.add(new File(['fixture'], '音频模式不支持的图片.png', { type: 'image/png' }));
    return data;
  });
  await page.getByRole('heading', { level: 1 }).dispatchEvent('drop', { dataTransfer: transfer });
  await expect(page.getByText('音频生成仅使用文字，无法添加参考素材。', { exact: true })).toBeVisible();
  await expect(composer.getByRole('img', { name: '参考素材-1' })).toHaveCount(0);
});

test('home image generation stays in conversation history and resumes by the original key after reload', async ({ page }) => {
  const prompt = '测试直出图片会话';
  const resultUrl = '/app_logo.png?direct-image-result=1';
  await configureModalityModels(page, [{
    modality: 'image',
    models: [{ id: 'fixture-image', modelId: 'gpt-image-2', name: '测试图片模型', isDefault: true, modality: 'image' }],
  }]);
  let operationKey: string | undefined;
  let submissions = 0;
  let finishSubmission!: () => void;
  const pending = new Promise<void>(resolve => { finishSubmission = resolve; });
  await page.route(url => url.pathname === '/api/generate/image', async route => {
    if (route.request().method() === 'POST') {
      submissions++;
      operationKey = route.request().headers()['x-idempotency-key'];
      await pending;
      await route.fulfill({ json: { success: true, taskId: 'direct_fixture', resultUrl } }).catch(() => {});
      return;
    }
    expect(new URL(route.request().url()).searchParams.get('taskKey')).toBe(operationKey);
    await route.fulfill({ json: { success: true, status: 'SUCCESS', taskId: 'direct_fixture', resultUrl } });
  });
  try {
    await page.goto('/');
    const createNav = page.getByRole('navigation', { name: '主导航' }).getByRole('button', { name: '创作', exact: true });
    await expect(createNav).toHaveAttribute('aria-current', 'page');
    await page.getByRole('button', { name: 'Agent模式', exact: true }).click();
    await page.getByRole('button', { name: '图片生成', exact: true }).click();
    const composer = page.locator('[data-prompt-composer]:visible');
    await composer.getByRole('textbox', { name: '提示词' }).fill(prompt);
    await composer.getByTitle('立即生成图片', { exact: true }).click();
    const chat = page.getByRole('button', { name: prompt, exact: true });
    await expect(chat).toBeVisible();
    await expect(createNav).not.toHaveAttribute('aria-current');
    await expect.poll(() => operationKey).toMatch(/^hub-gen-/);
    await page.reload();
    await chat.click();
    await expect(page.locator('[data-view-panel="generate"] img[src*="direct-image-result=1"]')).toBeVisible();
    await page.reload();
    await chat.click();
    await expect(page.locator('[data-view-panel="generate"] img[src*="direct-image-result=1"]')).toBeVisible();
    expect(submissions).toBe(1);
    await createNav.click();
    await expect(createNav).toHaveAttribute('aria-current', 'page');
    await chat.click();
    await expect(createNav).not.toHaveAttribute('aria-current');
    await expect(chat).toHaveAttribute('aria-current', 'page');
  } finally {
    finishSubmission();
  }
});

test('home updates the model picker after a modality model changes in another tab', async ({ page, context }) => {
  const model = {
    id: 'home-live-model',
    modelId: 'gpt-image-2',
    name: '原线路名称',
    channelId: fixtureProvider.id,
    isDefault: true,
    modality: 'image',
  };
  await configureModalityModels(page, [{ modality: 'image', models: [model] }]);
  await page.goto('/');
  await page.getByRole('button', { name: 'Agent模式', exact: true }).click();
  await page.getByRole('button', { name: '图片生成', exact: true }).click();
  await expect(page.getByTitle(/^当前模型：GPT Image 2 · gpt-image-2 · Deprecated/)).toHaveText('GPT Image 2');
  const other = await context.newPage();
  await other.goto('/');
  await other.evaluate(value => localStorage.setItem('beike_modality_models_v1_image', JSON.stringify([{ ...value, modelId: 'gpt-image-2.6-sunburst', name: '更新后的线路名称' }])), model);
  await expect(page.getByTitle(/^当前模型：GPT Image 2.6 Sunburst · gpt-image-2.6-sunburst/)).toHaveText('GPT Image 2.6 Sunburst', { timeout: 3000 });
  await other.close();
});

// Exercise the rendered composer: pure state helpers do not catch mount effects overwriting it.
test('home video recreation preserves example parameters on the first click and after remount', async ({ page }) => {
  await configureModalityModels(page, [{
    modality: 'video',
    models: [{ id: 'home-example-video', name: '首页测试视频线路', modelId: 'doubao-seedance-2.0-mini', modality: 'video' }],
  }]);
  await page.addInitScript(() => {
    localStorage.setItem('beike_prompt_bar_preferences_v1', JSON.stringify({
      video: { aspect: '16:9', resolution: '480P', customDurationSec: 5 },
    }));
  });
  await page.goto('/');
  const applyVideo = async (replaceDraft = false) => {
    await page.getByRole('tab', { name: '视频', exact: true }).click();
    await page.getByRole('button', { name: '穿搭开箱 · 连衣裙瞬间换装', exact: true }).click();
    await page.getByRole('button', { name: '做同款', exact: true }).click();
    if (replaceDraft) await page.getByRole('button', { name: '替换草稿', exact: true }).click();
    await expect(page.getByRole('button', { name: '全能参考 · 9:16 · 720P · 10秒' })).toBeVisible();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('让想法，动起来');
  };
  await applyVideo();
  await page.getByRole('button', { name: '画布', exact: true }).click();
  await page.getByRole('button', { name: '创作', exact: true }).click();
  await applyVideo(true);
});

test('home image recreation restores the configured model route, ratio and resolution', async ({ page }) => {
  await configureModalityModels(page, [{
    modality: 'image',
    models: [{ id: 'home-image-route', name: '首页测试图片模型', modelId: 'gpt-image-2', modality: 'image' }],
  }]);
  await page.addInitScript(() => {
    localStorage.setItem('beike_prompt_bar_preferences_v1', JSON.stringify({
      image: { aspect: '9:16', resolution: '1K' },
    }));
  });
  await page.goto('/');
  await page.getByRole('button', { name: '山野都会 · 春季艾草面包', exact: true }).click();
  await page.getByRole('button', { name: '做同款', exact: true }).click();
  await expect(page.getByRole('button', { name: /2:3 · 4K/ })).toBeVisible();
  await expect(page.getByTitle(/^当前模型：GPT Image 2 · gpt-image-2 · Deprecated/)).toHaveText('GPT Image 2');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('把灵感，变成画面');
  await page.getByRole('button', { name: '画布', exact: true }).click();
  await page.getByRole('button', { name: '创作', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('把灵感，变成画面');
  await expect(page.getByRole('button', { name: /2:3 · 4K/ })).toBeVisible();
});

test('home initializes saved image and video preferences before switching creation modes', async ({ page }) => {
  await configureModalityModels(page, [
    {
      modality: 'image',
      models: [{ id: 'home-preferences-image', name: '首页测试图片线路', modelId: 'gpt-image-2', modality: 'image' }],
    },
    {
      modality: 'video',
      models: [{ id: 'home-preferences-video', name: '首页测试视频线路', modelId: 'doubao-seedance-2.0-mini', modality: 'video' }],
    },
  ]);
  await page.addInitScript(() => {
    localStorage.setItem('beike_prompt_bar_preferences_v1', JSON.stringify({
      image: { aspect: '3:2', resolution: '1K' },
      video: { aspect: '9:16', resolution: '720P', customDurationSec: 8 },
    }));
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Agent模式', exact: true }).click();
  await page.getByRole('button', { name: '图片生成', exact: true }).click();
  await expect(page.getByRole('button', { name: /3:2 · 1K/ })).toBeVisible();
  await page.getByRole('button', { name: '图片生成', exact: true }).click();
  await page.getByRole('button', { name: '视频生成', exact: true }).click();
  await expect(page.getByRole('button', { name: /^(?:全能参考 · )?9:16 · 720P · 8秒$/ })).toBeVisible();
});

test('home warns when an example model is unavailable without selecting an invalid model', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: '山野都会 · 春季艾草面包', exact: true }).click();
  await page.getByRole('button', { name: '做同款', exact: true }).click();
  await expect(page.getByRole('status').filter({ hasText: '案例模型 gpt-image-2 当前不可用' })).toBeVisible();
  await expect(page.getByRole('button', { name: '未配置模型', exact: true })).toBeVisible();
});

test('mobile conversations can reopen history, create a chat and close with focus restored', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.addInitScript(() => {
    const task = { id: 'agent-task-mobile', mediaType: 'agent', status: 'success', prompt: '手机历史消息', createdAt: Date.now() };
    localStorage.setItem('drawing_sessions', JSON.stringify([
      { id: 'mobile-chat', title: '手机已有对话', createdAt: Date.now(), tasks: [task] },
    ]));
  });
  await page.goto('/');
  const trigger = page.getByRole('button', { name: '对话', exact: true });
  await trigger.click();
  const dialog = page.getByRole('dialog', { name: '创作对话', exact: true });
  await expect(dialog.getByRole('button', { name: '手机已有对话', exact: true })).toBeVisible();
  const more = dialog.getByRole('button', { name: '手机已有对话更多操作', exact: true });
  await more.click();
  const actions = page.getByRole('dialog', { name: '对话操作', exact: true });
  await expect(actions.getByRole('button', { name: '置顶', exact: true })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(actions).toBeHidden();
  await expect(dialog).toBeVisible();
  await expect(more).toBeFocused();
  await more.click();
  await actions.getByRole('button', { name: '重命名', exact: true }).click();
  const titleInput = dialog.getByRole('textbox', { name: '对话名称' });
  await titleInput.fill('不会保存的名称');
  await titleInput.press('Escape');
  await expect(titleInput).toBeHidden();
  await expect(dialog.getByRole('button', { name: '手机已有对话', exact: true })).toBeVisible();
  await expect(more).toBeFocused();
  await more.click();
  await actions.getByRole('button', { name: '删除', exact: true }).click();
  const confirmation = page.getByRole('dialog', { name: '确认删除「手机已有对话」', exact: true });
  await expect(confirmation).toBeVisible();
  await page.keyboard.press('Tab');
  await expect(confirmation.getByRole('button', { name: '取消', exact: true }).last()).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(confirmation).toBeHidden();
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(trigger).toBeFocused();
  await page.getByRole('textbox', { name: '提示词' }).fill('首页未发送草稿');
  await trigger.click();
  await dialog.getByRole('button', { name: '手机已有对话', exact: true }).click();
  await expect(dialog).toBeHidden();
  const generatePanel = page.locator('[data-view-panel="generate"]');
  await expect(generatePanel).toBeVisible();
  await expect(generatePanel.getByRole('textbox', { name: '提示词' })).toHaveText('');
  await trigger.click();
  await dialog.getByRole('button', { name: '新建对话', exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText('手机历史消息', { exact: true })).toBeHidden();
  await page.getByRole('button', { name: '创作', exact: true }).click();
  await expect(page.locator('.focus-container')).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test('a document finishing after a new empty chat cannot enter the new draft', async ({ page }) => {
  let startExtraction!: () => void;
  let releaseExtraction!: () => void;
  const extraction = new Promise<void>(resolve => { startExtraction = resolve; });
  const release = new Promise<void>(resolve => { releaseExtraction = resolve; });
  await page.route('**/api/assistant/extract-document', async route => {
    startExtraction();
    await release;
    await route.fulfill({ json: { success: true, text: '旧草稿正文' } });
  });
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.locator('input[type="file"]').first().setInputFiles({
    name: '旧草稿.pdf', mimeType: 'application/pdf', buffer: Buffer.from('document fixture'),
  });
  await extraction;
  try {
    await expect(composer.getByRole('status')).toContainText('正在读取参考素材');
    await page.getByRole('button', { name: '新建对话', exact: true }).click({ timeout: 5000 });
    await expect(page.locator('[data-prompt-composer]:visible').getByText('正在读取参考素材…')).toHaveCount(0);
  } finally {
    releaseExtraction();
  }
  await expect(page.locator('[data-prompt-composer]:visible')).not.toContainText('旧草稿');
});

for (const destination of ['canvas home', 'canvas editor', 'profile', 'canvas home until the read finishes'] as const) {
  test(`home keeps reading the draft attachment across ${destination}`, async ({ page }) => {
    await configureAgentModel(page);
    let startExtraction!: () => void;
    let releaseExtraction!: () => void;
    const started = new Promise<void>(resolve => { startExtraction = resolve; });
    const release = new Promise<void>(resolve => { releaseExtraction = resolve; });
    await page.route('**/api/assistant/extract-document', async route => {
      startExtraction();
      await release;
      await route.fulfill({ json: { success: true, text: '从画布回来后仍应收到这段正文。' } });
    });
    await page.route('**/api/assistant/turn/start', route => route.fulfill({ status: 400, json: { error: '测试已捕获请求' } }));
    await page.goto('/');
    const composer = page.locator('[data-prompt-composer]:visible');
    const input = composer.getByRole('textbox', { name: '提示词' });
    await input.fill('请总结这份 PDF');
    await composer.locator('input[type="file"]').first().setInputFiles({
      name: '画布切换期间的附件.pdf', mimeType: 'application/pdf', buffer: Buffer.from('document fixture'),
    });
    await started;
    const send = composer.getByRole('button', { name: '发送给 Agent 助手' });
    try {
      await expect(composer.getByRole('status')).toContainText('正在读取参考素材');
      if (destination === 'profile') {
        await page.getByRole('button', { name: '创作者', exact: true }).click();
        await page.getByRole('dialog', { name: '账号菜单', exact: true }).getByRole('button', { name: '详情设置', exact: true }).click();
        await page.getByRole('dialog', { name: '设置', exact: true }).getByRole('button', { name: '关闭', exact: true }).click();
      } else {
        await page.getByRole('button', { name: '画布', exact: true }).click();
        await expect(page.getByRole('heading', { level: 1 })).toHaveText('让灵感，在画布上展开');
        if (destination === 'canvas editor') {
          await page.getByRole('button', { name: '新建画布', exact: true }).click();
          await expect(page.getByTestId('canvas-viewport')).toBeVisible();
          await page.getByRole('button', { name: '项目菜单', exact: true }).click();
          await page.getByRole('button', { name: '返回主页', exact: true }).click();
        } else {
          if (destination === 'canvas home until the read finishes') {
            const finished = page.waitForResponse('**/api/assistant/extract-document');
            releaseExtraction();
            await (await finished).finished();
          }
          await page.getByRole('button', { name: '创作', exact: true }).click();
        }
      }
      await expect(input).toHaveText('请总结这份 PDF');
      if (destination !== 'canvas home until the read finishes') await expect(send).toBeDisabled({ timeout: 2000 });
    } finally {
      releaseExtraction();
    }
    await expect(composer.getByText('画布切换期间的附件.pdf', { exact: true })).toBeVisible();
    const sent = page.waitForRequest('**/api/assistant/turn/start');
    await send.click();
    expect((await sent).postDataJSON().messages.at(-1)).toMatchObject({
      content: '请总结这份 PDF',
      attachments: [{ type: 'document', name: '画布切换期间的附件.pdf', extractedText: '从画布回来后仍应收到这段正文。' }],
    });
  });
}

test('a subject read completing after a canvas visit appends to the latest draft', async ({ page }) => {
  await page.addInitScript(() => {
    const read = FileReader.prototype.readAsDataURL;
    FileReader.prototype.readAsDataURL = function (file) {
      if (file instanceof File && file.name === '慢速主体.png') {
        window.addEventListener('complete-subject-read', () => read.call(this, file), { once: true });
      } else read.call(this, file);
    };
  });
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  const input = composer.getByRole('textbox', { name: '提示词' });
  await input.fill('旧版提示词');
  await composer.getByRole('button', { name: '引用角色与素材', exact: true }).click();
  const chooser = page.waitForEvent('filechooser');
  await page.getByRole('button', { name: '创建主体', exact: true }).click();
  await (await chooser).setFiles({
    name: '慢速主体.png', mimeType: 'image/png',
    buffer: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Wl6p5sAAAAASUVORK5CYII=', 'base64'),
  });
  await expect(composer.getByText('正在读取参考素材…', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: '画布', exact: true }).click();
  await page.getByRole('button', { name: '创作', exact: true }).click();
  await input.fill('新版提示词，应完整保留');
  await page.evaluate(() => window.dispatchEvent(new Event('complete-subject-read')));
  await expect(input).toContainText('慢速主体');
  await expect(input).toContainText('新版提示词，应完整保留');
  await expect(input).not.toContainText('旧版提示词');
});

test('partial document upload keeps both successful files and reports the failed one after returning from canvas', async ({ page }) => {
  await configureAgentModel(page);
  let releaseFailure!: () => void;
  const release = new Promise<void>(resolve => { releaseFailure = resolve; });
  await page.route('**/api/assistant/extract-document', async route => {
    const request = route.request().postDataBuffer()?.toString() ?? '';
    if (request.includes('bad.pdf')) {
      await release;
      await route.fulfill({ status: 422, json: { success: false, error: 'PDF 格式无效' } });
    } else {
      await route.fulfill({ json: { success: true, text: request.includes('first.pdf') ? '第一份正文' : '最后一份正文' } });
    }
  });
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('textbox', { name: '提示词' }).fill('用成功的附件继续');
  await composer.locator('input[type="file"]').first().setInputFiles(['first.pdf', 'bad.pdf', 'last.pdf'].map(name => ({
    name, mimeType: 'application/pdf', buffer: Buffer.from('document fixture'),
  })));
  try {
    await expect(composer.getByText('正在读取参考素材…', { exact: true })).toBeVisible();
    await page.getByRole('button', { name: '画布', exact: true }).click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('让灵感，在画布上展开');
    const failed = page.waitForResponse(response => response.url().endsWith('/api/assistant/extract-document') && response.status() === 422);
    releaseFailure();
    await (await failed).finished();
    await page.getByRole('button', { name: '创作', exact: true }).click();
  } finally { releaseFailure(); }
  await expect(composer.getByText('first.pdf', { exact: true })).toBeVisible({ timeout: 3000 });
  await expect(composer.getByText('last.pdf', { exact: true })).toBeVisible();
  await expect(composer.getByRole('alert')).toContainText('bad.pdf：PDF 格式无效');
  await expect(composer.getByRole('button', { name: '发送给 Agent 助手' })).toBeEnabled();
  await composer.getByRole('button', { name: '关闭素材读取提示' }).click();
  await expect(composer.getByRole('alert')).toHaveCount(0);
});

test('home creation skill offers its starter on Tab and sends a typed brief without the suggestion', async ({ page }) => {
  await configureAgentModel(page);
  await page.route('**/api/assistant/turn/start', route => route.fulfill({ status: 400, json: { error: '测试已捕获请求' } }));
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  const editor = composer.getByRole('textbox', { name: '提示词' });
  const suggestion = composer.locator('[data-prompt-suggestion]');
  const suggestionText = suggestion.locator('span');
  const send = composer.getByRole('button', { name: '发送给 Agent 助手' });
  const starter = '请把我的故事想法整理成电影分镜，先给镜头表，再给各镜头可独立使用的视频提示词。';
  const selectSkill = async () => {
    await composer.getByRole('button', { name: '技能', exact: true }).click();
    await page.getByRole('button', { name: '使用技能 电影分镜', exact: true }).click();
    await expect(editor).toBeFocused();
    await expect(editor).toHaveText('电影分镜');
    await expect(suggestionText).toHaveText(starter);
    await expect(suggestion.locator('kbd')).toHaveText('Tab');
    await expect(send).toBeDisabled();
    const caretIsClear = await editor.evaluate(element => {
      const tail = element.lastChild!;
      const caret = document.createRange();
      caret.setStart(tail, tail.textContent!.length);
      caret.collapse(true);
      const hint = element.parentElement!.querySelector('[data-prompt-suggestion] span')!;
      const firstCharacter = document.createRange();
      firstCharacter.setStart(hint.firstChild!, 0);
      firstCharacter.setEnd(hint.firstChild!, 1);
      const cursor = caret.getBoundingClientRect();
      const text = firstCharacter.getBoundingClientRect();
      return cursor.height > 0 && (
        text.left >= cursor.right + 2 || text.right <= cursor.left - 2 ||
        text.top >= cursor.bottom || text.bottom <= cursor.top
      );
    });
    expect(caretIsClear, 'the insertion caret must stay clear of the suggested text').toBe(true);
  };

  await selectSkill();
  const previewLines = await suggestionText.evaluate(element => {
    const style = getComputedStyle(element);
    return { clamp: style.webkitLineClamp, visible: element.clientHeight / parseFloat(style.lineHeight) };
  });
  expect(previewLines.clamp).toBe('2');
  expect(previewLines.visible).toBeLessThanOrEqual(2.05);
  await page.keyboard.press('Tab');
  await expect(editor).toBeFocused();
  await expect(editor).toHaveText(`电影分镜 ${starter}`);
  await page.keyboard.insertText(' 画幅为 16:9。');
  await expect(editor).toHaveText(`电影分镜 ${starter} 画幅为 16:9。`);
  await editor.evaluate(element => {
    const afterTag = element.querySelector('[data-skill-name]')!.nextSibling!;
    window.getSelection()!.collapse(afterTag, 1);
  });
  await page.keyboard.press('Backspace');
  await expect(editor).toHaveText(`${starter} 画幅为 16:9。`);
  await expect(editor.locator('[data-skill-name]')).toHaveCount(0);

  await page.setViewportSize({ width: 1280, height: 720 });
  await page.reload();
  await selectSkill();
  const brief = '把雨夜车站的故事拆成三个镜头。';
  await page.keyboard.insertText(brief);
  await expect(editor).toHaveText(`电影分镜 ${brief}`);
  await expect(suggestion).toHaveCount(0);
  await page.keyboard.press('Tab');
  await expect(editor).not.toBeFocused();
  await expect(send).toBeEnabled();
  const sent = page.waitForRequest('**/api/assistant/turn/start');
  await send.click();
  const content = (await sent).postDataJSON().messages.at(-1).content;
  expect(content).toContain(brief);
  expect(content).not.toContain(starter);
});

test('the home slash shortcut selects a skill without sending or discarding the draft', async ({ page }) => {
  await configureAgentModel(page);
  let submissions = 0;
  await page.route('**/api/assistant/turn/start', route => {
    submissions++;
    return route.fulfill({ status: 400, json: { error: '测试已捕获请求' } });
  });
  const imageUrl = '/storage/local/assistant-attachments/skill-shortcut.png';
  await page.route('**/api/assistant/media', route =>
    route.fulfill({ json: { success: true, url: imageUrl } }));
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  const editor = composer.getByRole('textbox', { name: '提示词' });
  const menu = page.getByRole('listbox', { name: '选择技能', exact: true });
  await composer.locator('input[type="file"]').first().setInputFiles('src/client/public/app_logo.png');
  const reference = composer.getByRole('button', { name: '预览参考素材 1', exact: true });
  await expect(reference).toBeVisible();
  await editor.fill('/');
  const initiallyHighlighted = menu.getByRole('option', { selected: true });
  await expect(initiallyHighlighted).toBeVisible();
  const initialId = await initiallyHighlighted.getAttribute('id');
  await editor.press('ArrowDown');
  await expect(initiallyHighlighted).not.toHaveAttribute('id', initialId!);
  await editor.press('Escape');
  await expect(menu).toHaveCount(0);

  await editor.fill('人物戴银色耳饰 ／人物三视图');
  await expect(menu.getByRole('option', { name: /^人物三视图/, selected: true })).toBeVisible();
  await editor.press('Enter');
  await expect(menu).toHaveCount(0);
  await expect(editor.locator('[data-skill-name="人物三视图"]')).toHaveCount(1);
  await expect(editor).toHaveText('人物三视图 人物戴银色耳饰');
  await expect(reference).toBeVisible();
  await expect(composer.getByRole('button', { name: '创作设置', exact: true })).toBeVisible();
  expect(submissions).toBe(0);
  const sent = page.waitForRequest('**/api/assistant/turn/start');
  await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
  const body = (await sent).postDataJSON();
  expect(body.skillId).toBe('beike-character-three-view');
  expect(body.messages.at(-1)).toMatchObject({
    content: '#[skill:人物三视图] 人物戴银色耳饰',
    attachments: [{ type: 'image' }],
  });
});

test('character three-view settings only expose visual style and submit the selected preset', async ({ page }) => {
  await configureAgentModel(page);
  await page.route('**/api/assistant/turn/start', route => route.fulfill({ status: 400, json: { error: '测试已捕获请求' } }));
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('button', { name: '技能', exact: true }).click();
  await page.getByRole('button', { name: '使用技能 人物三视图', exact: true }).click();

  const trigger = composer.getByRole('button', { name: '创作设置', exact: true });
  await trigger.click();
  const settings = page.getByRole('dialog', { name: '创作设置', exact: true });
  const styles = settings.getByRole('radiogroup', { name: '画风锁定', exact: true });
  await expect(settings.getByRole('region')).toHaveCount(1);
  await expect(styles.getByRole('radio')).toHaveCount(10);
  await expect(settings).not.toContainText(/人物三视图|16:9|参考方式|特写配饰/);
  const anime = styles.getByRole('radio', { name: '日系动漫二次元' });
  await anime.click();
  await expect(anime).toHaveAttribute('aria-checked', 'true');
  await trigger.click();

  const editor = composer.getByRole('textbox', { name: '提示词' });
  const brief = '红发少女，戴银色耳饰。';
  await editor.press('End');
  await page.keyboard.insertText(brief);
  await expect(editor).toHaveText(`人物三视图 ${brief}`);
  const sent = page.waitForRequest('**/api/assistant/turn/start');
  await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
  const content = (await sent).postDataJSON().messages.at(-1).content;
  expect(content).toContain('【强指令·画风锁定】严格采用「日系动漫二次元」');
  expect(content).toContain(brief);
  expect(content).not.toMatch(/【强指令·(?:参考职责|特写配饰)】/);
});

test.describe('touch composer', () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });

  test('shows the required media next to the prompt and lets users tap to fill the complete suggestion', async ({ page }) => {
    await page.goto('/');
    const composer = page.locator('[data-prompt-composer]:visible');
    await composer.getByRole('button', { name: '技能', exact: true }).tap();
    await page.getByRole('button', { name: '使用技能 提示词提取', exact: true }).tap();
    await expect(composer.getByText('请先上传要分析的图片或视频。', { exact: true }).filter({ visible: true })).toBeVisible();
    const suggestion = composer.locator('[data-prompt-suggestion]');
    await expect(suggestion.locator('kbd')).toBeHidden();
    const starter = await suggestion.locator('span').innerText();
    await suggestion.getByRole('button', { name: '填入建议提示词' }).tap();
    const editor = composer.getByRole('textbox', { name: '提示词' });
    await expect(editor).toHaveText(`提示词提取 ${starter}`);
    await expect(editor).toBeFocused();
    await expect(suggestion).toHaveCount(0);
  });
});

test('home Agent opens the picker from its empty card and expands references beside the prompt', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  const editor = composer.getByRole('textbox', { name: '提示词' });
  const emptyCard = composer.getByRole('button', { name: '上传参考素材', exact: true });
  const [chooser] = await Promise.all([page.waitForEvent('filechooser'), emptyCard.click()]);
  await chooser.setFiles(['src/client/public/app_logo.png', 'src/client/assets/skill-examples/cinematic-storyboard.mp4']);
  const first = composer.getByRole('button', { name: '预览参考素材 1', exact: true });
  const second = composer.getByRole('button', { name: '预览参考素材 2', exact: true });
  const add = composer.getByRole('button', { name: '添加参考素材', exact: true });
  const gallery = composer.getByRole('button', { name: '查看全部参考素材', exact: true });
  await expect(gallery).toHaveCount(0);
  const draft = '保留这份创作草稿。' + '1234567890'.repeat(55);
  await editor.fill(draft);
  const firstLineLeft = () => editor.evaluate(element => {
    const text = element.firstChild!;
    const range = document.createRange();
    range.setStart(text, 0);
    range.setEnd(text, 1);
    return range.getBoundingClientRect().left;
  });
  await page.mouse.move(0, 0);
  await expect(add).toHaveCSS('height', '23px');
  const restingFirstLine = await firstLineLeft();
  const wrappedLines = await editor.evaluate(element => {
    const range = document.createRange();
    range.selectNodeContents(element);
    return [...range.getClientRects()].map(rect => ({ left: rect.left, top: rect.top }));
  });
  const referenceStack = (await composer.getByRole('group', { name: '参考素材', exact: true }).boundingBox())!;
  expect(wrappedLines.some(line => line.top >= referenceStack.y + referenceStack.height && line.left < restingFirstLine - 20)).toBe(true);
  await first.hover();
  await expect(add).toHaveCSS('height', '66px');
  const addBox = (await add.boundingBox())!;
  const secondBox = (await second.boundingBox())!;
  expect(secondBox.x + secondBox.width).toBeLessThan(addBox.x);
  expect(addBox.x + addBox.width).toBeLessThan(await firstLineLeft());
  const [addChooser] = await Promise.all([page.waitForEvent('filechooser'), add.click()]);
  await addChooser.setFiles('src/client/public/generated/workbook/thumbs/workbook-01.jpg');
  await gallery.click();
  await expect(composer.getByRole('img', { name: '参考素材-3', exact: true })).toBeVisible();
  await composer.getByTitle('收起素材卡片', { exact: true }).click();
  await page.mouse.move(0, 0);
  await expect(add).toHaveCSS('height', '23px');
  expect(await firstLineLeft()).toBeCloseTo(restingFirstLine, 0);

  await editor.focus();
  await page.keyboard.press('Shift+Tab');
  await expect(add).toBeFocused();
  await expect(add).toHaveCSS('height', '66px');
  await editor.focus();
  await expect(add).toHaveCSS('height', '23px');
  await first.hover();
  await second.hover();
  await composer.getByRole('button', { name: '删除参考素材 2' }).click();
  await expect(editor).toHaveText(draft);
  await first.hover();
  await composer.getByRole('button', { name: '删除参考素材 1' }).click();
  await first.hover();
  await composer.getByRole('button', { name: '删除参考素材 1' }).click();
  await expect(emptyCard).toBeVisible();
});

for (const { mode, uploadLabel } of [
  { mode: '图片生成', uploadLabel: '上传参考图' },
  { mode: '视频生成', uploadLabel: '上传参考素材' },
]) {
  test(`home ${mode} uses the shared reference cards`, async ({ page }) => {
    await page.goto('/');
    const composer = page.locator('[data-prompt-composer]:visible');
    await composer.getByRole('button', { name: 'Agent模式', exact: true }).click();
    await page.getByRole('button', { name: mode, exact: true }).click();

    const empty = composer.getByRole('button', { name: uploadLabel, exact: true });
    const [chooser] = await Promise.all([page.waitForEvent('filechooser'), empty.click()]);
    await chooser.setFiles([
      'src/client/public/app_logo.png',
      'src/client/public/generated/workbook/thumbs/workbook-01.jpg',
    ]);

    const first = composer.getByRole('button', { name: '预览参考素材 1', exact: true });
    const second = composer.getByRole('button', { name: '预览参考素材 2', exact: true });
    const add = composer.getByRole('button', { name: '添加参考素材', exact: true });
    await expect(composer.getByRole('button', { name: '查看全部参考素材', exact: true })).toHaveCount(0);
    await expect(first).toBeVisible();
    await page.mouse.move(0, 0);
    await expect(add).toHaveCSS('height', '23px');
    await first.hover();
    await expect(add).toHaveCSS('height', '66px');
    expect((await second.boundingBox())!.x).toBeLessThan((await add.boundingBox())!.x);
    await page.mouse.move(0, 0);
    await expect(add).toHaveCSS('height', '23px');
  });
}

for (const { mode, groupLabel } of [
  { mode: 'first_last_frame', groupLabel: '视频首尾帧' },
  { mode: 'multi_frame', groupLabel: '视频多帧' },
]) {
  test(`home video frame cards preserve labels and upload controls for ${mode}`, async ({ page }) => {
    await page.addInitScript(videoRefMode => localStorage.setItem('beike.homePublished', JSON.stringify([{
      id: 'frame-cards', title: '帧位上传测试', category: 'video', tag: '我的生成',
      prompt: '测试首尾帧与多帧上传', image: '/storage/local/browser-test/source.mp4',
      video: '/storage/local/browser-test/source.mp4', publishedKind: 'media', mediaType: 'video',
      videoRefMode, referenceImages: [],
    }])), mode);
    await page.goto('/');
    await page.getByRole('button', { name: '帧位上传测试', exact: true }).click();
    await page.getByRole('button', { name: '做同款', exact: true }).click();
    const group = page.getByRole('group', { name: groupLabel, exact: true });
    const firstUpload = group.getByRole('button', { name: mode === 'first_last_frame' ? '上传首帧' : '添加第1帧', exact: true });
    await expect(firstUpload).toHaveCSS('height', '66px');
    const [chooser] = await Promise.all([page.waitForEvent('filechooser'), firstUpload.click()]);
    await chooser.setFiles('src/client/public/app_logo.png');

    let first;
    let second;
    if (mode === 'first_last_frame') {
      first = group.getByRole('button', { name: '预览首帧', exact: true });
      second = group.getByRole('button', { name: '预览尾帧', exact: true });
      await expect(first).toHaveText('首帧');
      await expect(group.getByRole('button', { name: '上传尾帧', exact: true })).toHaveText('尾帧');
      await group.getByRole('button', { name: '交换首尾帧顺序', exact: true }).click();
      await expect(second).toHaveText('尾帧');
      const [nextChooser] = await Promise.all([page.waitForEvent('filechooser'), firstUpload.click()]);
      await nextChooser.setFiles('src/client/public/generated/workbook/thumbs/workbook-01.jpg');
    } else {
      first = group.getByRole('button', { name: '预览第1帧', exact: true });
      second = group.getByRole('button', { name: '预览第2帧', exact: true });
      const add = group.getByRole('button', { name: '添加第2帧', exact: true });
      await expect(first).toHaveText('第1帧');
      await page.mouse.move(0, 0);
      await expect(add).toHaveCSS('height', '23px');
      await first.hover();
      await expect(add).toHaveCSS('height', '66px');
      const [nextChooser] = await Promise.all([page.waitForEvent('filechooser'), add.click()]);
      await nextChooser.setFiles('src/client/public/generated/workbook/thumbs/workbook-01.jpg');
      await expect(second).toHaveText('第2帧');
    }
    await expect(first).toBeVisible();
    await expect(second).toBeVisible();
    const spacing = async () => {
      const [front, back] = await Promise.all([first.boundingBox(), second.boundingBox()]);
      return back!.x - (front!.x + front!.width);
    };
    await page.mouse.move(0, 0);
    await expect.poll(spacing).toBeLessThan(-25);
    await first.hover();
    await expect.poll(spacing).toBeGreaterThan(0);
    await page.mouse.move(0, 0);
    await expect.poll(spacing).toBeLessThan(-25);
  });
}

test('home creation skill uses the ordinary attachment stack beside the prompt', async ({ page }) => {
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  const editor = composer.getByRole('textbox', { name: '提示词' });
  const skillsButton = composer.getByRole('button', { name: '技能', exact: true });
  await skillsButton.click();
  await page.getByRole('button', { name: '使用技能 提示词提取', exact: true }).click();
  await expect(skillsButton.locator('span[aria-hidden="true"]')).toHaveCount(0);

  const upload = composer.getByRole('button', { name: '上传图片或视频', exact: true });
  await expect(upload).toBeVisible();
  await expect(upload).toHaveText('');
  const emptyEditorBox = await editor.boundingBox();
  const fileInput = composer.locator('input[type="file"]').first();
  await fileInput.setInputFiles({
    name: '不支持.txt', mimeType: 'text/plain', buffer: Buffer.from('unsupported'),
  });
  await expect(composer.getByRole('alert')).toContainText('此技能支持图片、视频');
  const [chooser] = await Promise.all([page.waitForEvent('filechooser'), upload.click()]);
  await chooser.setFiles('src/client/public/app_logo.png');
  const preview = composer.getByRole('button', { name: '预览参考素材 1', exact: true });
  await expect(preview).toBeVisible();
  await expect(upload).toHaveCount(0);
  await expect(composer.getByRole('alert')).toHaveCount(0);
  await expect(composer.locator('[data-prompt-suggestion] kbd')).toHaveText('Tab');
  await page.mouse.move(0, 0);
  await expect(composer.getByRole('button', { name: '添加参考素材', exact: true })).toHaveCSS('height', '23px');
  const [cardBox, editorBox] = await Promise.all([preview.boundingBox(), editor.boundingBox()]);
  expect(cardBox!.x + cardBox!.width).toBeLessThan(editorBox!.x);
  expect(Math.abs(cardBox!.y - editorBox!.y)).toBeLessThan(12);
  expect(editorBox!.x).toBeCloseTo(emptyEditorBox!.x, 0);

  await preview.click();
  await expect(page.getByRole('img', { name: '参考素材-1', exact: true })).toHaveCount(2);
  await page.keyboard.press('Escape');
  const add = composer.getByRole('button', { name: '添加参考素材', exact: true });
  const [nextChooser] = await Promise.all([page.waitForEvent('filechooser'), add.click()]);
  await nextChooser.setFiles([]);

  const tag = editor.locator('[data-skill-name="提示词提取"]');
  await tag.click();
  await expect(page.getByRole('group', { name: '提示词提取选项', exact: true })).toHaveCount(0);
  await editor.press('End');
  await page.keyboard.insertText(' 保留我的构图要求。');
  await skillsButton.click();
  const skillDialog = page.getByRole('dialog', { name: '技能', exact: true });
  await skillDialog.getByRole('button', { name: '本次选择', exact: true }).click();
  await skillDialog.getByRole('button', { name: '查看技能 提示词提取', exact: true }).click();
  await expect(page.getByRole('heading', { name: '提示词提取', exact: true, level: 2 })).toBeVisible();
  await page.getByRole('button', { name: '关闭详情', exact: true }).click();
  await skillDialog.getByRole('button', { name: '取消使用', exact: true }).click();
  await expect(tag).toHaveCount(0);
  await expect(editor).toHaveText('保留我的构图要求。');
  await expect(preview).toBeVisible();

  await skillsButton.click();
  await page.getByRole('button', { name: '全部', exact: true }).click();
  await page.getByRole('button', { name: '使用技能 提示词提取', exact: true }).click();
  await editor.evaluate(element => {
    const afterTag = element.querySelector('[data-skill-name]')!.nextSibling!;
    window.getSelection()!.collapse(afterTag, 1);
  });
  await page.keyboard.press('Backspace');
  await expect(tag).toHaveCount(0);
  await expect(editor).toHaveText('保留我的构图要求。');
  await expect(preview).toBeVisible();
});

test('home image mode rejects videos dropped onto the page or chosen in the file picker', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: 'Agent模式', exact: true }).click();
  await page.getByRole('button', { name: '图片生成', exact: true }).click();
  const composer = page.locator('[data-prompt-composer]:visible');
  const prompt = composer.getByRole('textbox', { name: '提示词' });
  await prompt.fill('保留这段图片提示词');
  const transfer = await page.evaluateHandle(() => {
    const data = new DataTransfer();
    data.items.add(new File(['video fixture'], '视频参考.mp4', { type: 'video/mp4' }));
    return data;
  });
  const hint = page.getByText('图片模式仅支持参考图，视频请切换到视频模式。', { exact: true });
  await page.getByRole('heading', { level: 1 }).dispatchEvent('drop', { dataTransfer: transfer });
  await expect(hint).toBeVisible({ timeout: 3000 });
  await expect(composer.locator('video')).toHaveCount(0);
  await expect(prompt).toHaveText('保留这段图片提示词');
  await expect(hint).toBeHidden();

  const files = composer.locator('input[type="file"]').first();
  await expect(files).toHaveAttribute('accept', 'image/*');
  await files.setInputFiles({ name: '选择的视频.mp4', mimeType: 'video/mp4', buffer: Buffer.from('video fixture') });
  await expect(hint).toBeVisible();
  await expect(composer.locator('video')).toHaveCount(0);
  await expect(prompt).toHaveText('保留这段图片提示词');
  await expect(hint).toBeHidden();

  await prompt.evaluate(editor => {
    const clipboardData = new DataTransfer();
    clipboardData.items.add(new File(['video fixture'], '粘贴的视频.mp4', { type: 'video/mp4' }));
    editor.dispatchEvent(new ClipboardEvent('paste', { bubbles: true, cancelable: true, clipboardData }));
  });
  await expect(hint).toBeVisible();
  await expect(composer.locator('video')).toHaveCount(0);
  await expect(prompt).toHaveText('保留这段图片提示词');

  const mixed = await page.evaluateHandle(async () => {
    const image = await (await fetch('/app_logo.png')).blob();
    const data = new DataTransfer();
    data.items.add(new File([image], '有效参考图.png', { type: 'image/png' }));
    data.items.add(new File(['video fixture'], '混合视频.mp4', { type: 'video/mp4' }));
    return data;
  });
  await page.getByRole('heading', { level: 1 }).dispatchEvent('drop', { dataTransfer: mixed });
  await expect(composer.getByRole('img', { name: '参考素材-1' })).toBeVisible();
  await expect(composer.locator('video')).toHaveCount(0);
  await expect(prompt).toContainText('有效参考图');
});

test('the home Agent shows file types in document cards and sends the remaining attachment', async ({ page }) => {
  await configureAgentModel(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.route('**/api/assistant/extract-document', route => route.fulfill({
    json: { success: true, text: '这是文档正文，不是文件名。' },
  }));
  await page.route('**/api/assistant/turn/start', route => route.fulfill({
    status: 400, json: { error: '测试已捕获请求' },
  }));
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  const documents = composer.getByRole('group', { name: '文档附件' });
  const dataTransfer = await page.evaluateHandle(() => {
    const transfer = new DataTransfer();
    transfer.items.add(new File(['document fixture'], '创作要求.docx', { type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document' }));
    return transfer;
  });
  await page.getByRole('heading', { level: 1 }).dispatchEvent('drop', { dataTransfer });
  await expect(documents.getByText('Word', { exact: true })).toBeVisible();
  await expect(composer.getByRole('button', { name: '上传参考素材', exact: true })).toHaveCount(0);

  const [chooser] = await Promise.all([
    page.waitForEvent('filechooser'),
    documents.getByRole('button', { name: '添加参考素材', exact: true }).click(),
  ]);
  const excelName = '用于检查在手机输入框中是否会正确截断的长文件名数据汇总.xlsx';
  await chooser.setFiles({
    name: excelName, mimeType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', buffer: Buffer.from('spreadsheet fixture'),
  });
  await expect(documents.getByText('Excel', { exact: true })).toBeVisible();
  await page.mouse.move(0, 0);
  const add = documents.getByRole('button', { name: '添加参考素材' });
  await expect(add).toHaveCSS('height', '23px');
  await documents.getByText('Word', { exact: true }).hover();
  await expect(add).toHaveCSS('height', '62px');
  const [word, excel] = await Promise.all([
    documents.getByText('Word', { exact: true }).boundingBox(),
    documents.getByText('Excel', { exact: true }).boundingBox(),
  ]);
  expect(word!.x + word!.width).toBeLessThan(excel!.x);
  await expect(documents.getByTitle(excelName, { exact: true })).toBeVisible();
  await expect(documents.getByRole('listitem')).toHaveCount(2);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);

  const [thirdChooser] = await Promise.all([page.waitForEvent('filechooser'), add.click()]);
  await thirdChooser.setFiles({ name: '补充说明.txt', mimeType: 'text/plain', buffer: Buffer.from('补充说明') });
  await documents.getByRole('button', { name: '查看全部文档', exact: true }).click();
  const allDocuments = page.getByRole('dialog', { name: '文档附件' });
  await expect(allDocuments.getByRole('listitem')).toHaveCount(3);
  await allDocuments.getByRole('button', { name: '移除附件 补充说明.txt', exact: true }).click();
  await expect(allDocuments.getByRole('listitem')).toHaveCount(2);
  await page.keyboard.press('Escape');
  await expect(allDocuments).toBeHidden();

  const input = composer.getByRole('textbox', { name: '提示词' });
  await input.fill('请总结');
  await documents.getByRole('button', { name: '移除附件 创作要求.docx', exact: true }).press('Enter');
  await expect(documents.getByRole('listitem')).toHaveCount(1);
  await expect(input).toBeFocused();
  await expect(input).toHaveText('请总结');
  const sent = page.waitForRequest('**/api/assistant/turn/start');
  await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
  const message = (await sent).postDataJSON().messages.at(-1);
  expect(message.content).toBe('请总结');
  expect(message.attachments).toMatchObject([{ type: 'document', name: excelName, extractedText: '这是文档正文，不是文件名。' }]);
});

test('a published text-only video clones without attaching its finished output', async ({ page }) => {
  await configureModalityModels(page, [{
    modality: 'video',
    models: [{ id: 'home-published-video', name: '首页测试发布线路', modelId: 'doubao-seedance-2.0-mini', modality: 'video' }],
  }]);
  await page.addInitScript(() => {
    localStorage.setItem('beike.homePublished', JSON.stringify([{ id: 'published-review', title: '发布参数回归', category: 'video', tag: '我的生成', prompt: '城市延时摄影', image: '/storage/local/browser-test/source.mp4', video: '/storage/local/browser-test/source.mp4', publishedKind: 'media', mediaType: 'video', model: 'doubao-seedance-2.0-mini', quality: '720P', aspectRatio: '9:16', videoDuration: 10, referenceImages: [], generateAudio: false }]));
  });
  await page.goto('/');
  await page.getByRole('tab', { name: '视频', exact: true }).click();
  await page.getByRole('button', { name: '发布参数回归', exact: true }).press('Enter');
  await page.getByRole('button', { name: '做同款', exact: true }).click();
  await expect(page.getByRole('button', { name: /^(?:全能参考 · )?9:16 · 720P · 10秒$/ })).toBeVisible();
  await expect(page.locator('[data-prompt-composer]:visible [contenteditable="true"]')).toContainText('城市延时摄影');
  await expect(page.locator('[data-prompt-composer]:visible video')).toHaveCount(0);
});

test('canvas home recreation carries reference audio into the new video draft', async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('beike.homePublished', JSON.stringify([{
      id: 'published-audio-reference',
      title: '含音频参考的作品',
      category: 'video',
      tag: '我的生成',
      prompt: '按音乐节奏剪辑',
      image: '/storage/local/browser-test/source.mp4',
      video: '/storage/local/browser-test/source.mp4',
      publishedKind: 'media',
      referenceAudioUrls: ['/audio.wav'],
    }]));
  });
  await page.goto('/');
  await page.getByRole('button', { name: '画布', exact: true }).click();
  await page.getByRole('button', { name: '含音频参考的作品', exact: true }).press('Enter');
  const preview = page.getByRole('dialog', { name: '含音频参考的作品' });
  await preview.getByRole('button', { name: '做同款', exact: true }).click();
  await expect(preview).toBeHidden();
  await expect(page.locator('[data-prompt-composer]:visible [contenteditable="true"]')).toBeFocused();
  await expect(page.locator('[aria-label="参考音频"]')).toBeVisible();
  await page.getByRole('button', { name: '创作', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('让想法，动起来');
  await expect(page.getByRole('textbox', { name: '提示词' })).toHaveText('按音乐节奏剪辑');
  await expect(page.locator('[aria-label="参考音频"]')).toBeVisible();
});

test('the home preview prevents generation shortcuts from submitting a background draft', async ({ page }) => {
  await page.goto('/');
  const composer = page.getByRole('textbox', { name: '提示词' });
  await composer.fill('弹窗背后的草稿');
  await page.getByRole('button', { name: '山野都会 · 春季艾草面包', exact: true }).click();
  const preview = page.getByRole('dialog');
  await expect(preview).toBeVisible();
  await page.keyboard.press('Control+Enter');
  await expect(preview).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(composer).toHaveText('弹窗背后的草稿');
});

test('home shows published edits in the open preview and dismisses an unpublished work', async ({ page, context }) => {
  const item = {
    id: 'published-across-tabs', title: '跨标签页作品', image: '/app_logo.png',
    category: 'photo', tag: '我的生成', prompt: '原始提示词', publishedKind: 'media',
  };
  await page.addInitScript(item => localStorage.setItem('beike.homePublished', JSON.stringify([item])), item);
  await page.goto('/');
  const input = page.getByRole('textbox', { name: '提示词' });
  await input.fill('作品撤下后仍应保留的草稿');
  await page.getByRole('button', { name: item.title, exact: true }).click();
  await expect(page.getByRole('dialog', { name: item.title, exact: true })).toBeVisible();

  const otherTab = await context.newPage();
  await otherTab.goto('/');
  await otherTab.evaluate(item => {
    localStorage.setItem('beike.homePublished', JSON.stringify([{ ...item, title: '跨标签页新标题', prompt: '修改后的提示词' }]));
  }, item);
  const updated = page.getByRole('dialog', { name: '跨标签页新标题', exact: true });
  await expect(updated).toContainText('修改后的提示词');
  await expect(updated.getByText('贝壳AGI', { exact: true })).toBeVisible();
  await updated.getByRole('button', { name: '做同款', exact: true }).click();
  const confirmation = page.getByRole('dialog', { name: '替换当前草稿？' });
  await expect(confirmation).toBeVisible();
  await otherTab.evaluate(() => localStorage.removeItem('beike.homePublished'));
  await expect(updated).toBeHidden();
  await expect(confirmation).toBeHidden({ timeout: 2500 });
  await expect(input).toHaveText('作品撤下后仍应保留的草稿');
  await expect(page.getByRole('button', { name: '跨标签页新标题', exact: true })).toHaveCount(0);
  await expect(page.getByRole('searchbox', { name: '搜索作品' })).toBeFocused();
  await otherTab.close();
});

test('home asks before replacing a draft from the preview', async ({ page }) => {
  await page.goto('/');
  const input = page.getByRole('textbox', { name: '提示词' });
  await input.fill('这段首页草稿还要继续编辑');
  const card = page.getByRole('button', { name: posterTitle, exact: true });
  await card.click();
  const preview = page.getByRole('dialog', { name: posterTitle, exact: true });
  const apply = preview.getByRole('button', { name: '做同款', exact: true });
  const confirm = page.getByRole('dialog', { name: '替换当前草稿？' });
  await apply.click();
  await expect(confirm.getByRole('button', { name: '保留草稿' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(confirm).toBeHidden();
  await expect(input).toHaveText('这段首页草稿还要继续编辑');
  await expect(apply).toBeFocused();
  await apply.click();
  await confirm.getByRole('button', { name: '替换草稿' }).click();
  await expect(preview).toBeHidden();
  await expect(input).toBeFocused();
  await expect(input).toContainText('春季艾草面包新品海报');
});

test('home requires a fresh confirmation when a published work changes during draft replacement', async ({ page, context }) => {
  const item = {
    id: 'published-confirm-version', title: '会更新的作品', image: '/app_logo.png',
    category: 'photo', tag: '我的生成', prompt: '旧版画面描述', publishedKind: 'media',
  };
  await page.addInitScript(value => localStorage.setItem('beike.homePublished', JSON.stringify([value])), item);
  await page.goto('/');
  const input = page.getByRole('textbox', { name: '提示词' });
  await input.fill('保留尚未发送的草稿');
  await page.getByRole('button', { name: item.title, exact: true }).click();
  const preview = page.getByRole('dialog', { name: item.title, exact: true });
  const apply = preview.getByRole('button', { name: '做同款', exact: true });
  const confirm = page.getByRole('dialog', { name: '替换当前草稿？', exact: true });
  await apply.click();
  await expect(confirm).toBeVisible();
  const otherTab = await context.newPage();
  await otherTab.goto('/');
  await otherTab.evaluate(value => {
    localStorage.setItem('beike.homePublished', JSON.stringify([{ ...value, prompt: '新版画面描述' }]));
  }, item);
  await expect(page.locator('[role="dialog"]').filter({ hasText: '新版画面描述' })).toBeAttached();
  await confirm.getByRole('button', { name: '替换草稿' }).click();
  await expect(input).toHaveText('保留尚未发送的草稿', { timeout: 3000 });
  await expect(preview.getByRole('status')).toHaveText('作品已更新，请查看新版后重新选择。');
  await apply.click();
  await confirm.getByRole('button', { name: '替换草稿' }).click();
  await expect(input).toHaveText('新版画面描述');
  await expect(preview).toBeHidden();
  await otherTab.close();
});

test('home checks storage before its notification arrives and ignores changes to other works', async ({ page }) => {
  const item = {
    id: 'published-delayed-notification', title: '延迟同步的作品', image: '/app_logo.png',
    category: 'photo', tag: '我的生成', prompt: '旧版描述', publishedKind: 'media',
  };
  const latest = { ...item, prompt: '新版本描述' };
  await page.addInitScript(value => localStorage.setItem('beike.homePublished', JSON.stringify([value])), item);
  await page.goto('/');
  const input = page.getByRole('textbox', { name: '提示词' });
  await input.fill('保留当前未发送草稿');
  await page.getByRole('button', { name: item.title, exact: true }).click();
  const preview = page.getByRole('dialog', { name: item.title, exact: true });
  const apply = preview.getByRole('button', { name: '做同款', exact: true });
  const confirm = page.getByRole('dialog', { name: '替换当前草稿？', exact: true });
  await apply.click();
  await expect(confirm).toBeVisible();
  await page.evaluate(value => localStorage.setItem('beike.homePublished', JSON.stringify([value])), latest);
  await confirm.getByRole('button', { name: '替换草稿' }).click();
  await expect(input).toHaveText('保留当前未发送草稿');
  await expect(preview.getByRole('status')).toHaveText('作品已更新，请查看新版后重新选择。');
  await page.evaluate(() => window.dispatchEvent(new StorageEvent('storage', { key: 'beike.homePublished' })));
  await expect(preview).toContainText('新版本描述');
  await apply.click();
  await expect(confirm).toBeVisible();
  await page.evaluate(value => {
    localStorage.setItem('beike.homePublished', JSON.stringify([value, { ...value, id: 'other-item', title: '另一件作品' }]));
    window.dispatchEvent(new StorageEvent('storage', { key: 'beike.homePublished' }));
  }, latest);
  await confirm.getByRole('button', { name: '替换草稿' }).click();
  await expect(input).toHaveText('新版本描述');
});

test('home can find a published work by its displayed author and only offers reference for an original without inputs', async ({ page }) => {
  const item = {
    id: 'published-reference-only', title: '无原始输入的展示图', image: '/app_logo.png',
    category: 'photo', tag: '我的生成', prompt: '', publishedKind: 'media',
  };
  await page.addInitScript(value => localStorage.setItem('beike.homePublished', JSON.stringify([value])), item);
  await page.goto('/');
  await page.getByRole('searchbox', { name: '搜索作品' }).fill('贝壳AGI');
  await page.getByRole('button', { name: item.title, exact: true }).click({ timeout: 4000 });
  const preview = page.getByRole('dialog', { name: item.title, exact: true });
  await expect(preview.getByText('贝壳AGI', { exact: true })).toBeVisible();
  await expect(preview.getByRole('button', { name: '做同款', exact: true })).toHaveCount(0);
  await preview.getByRole('button', { name: '用作参考图', exact: true }).click();
  await expect(preview).toBeHidden();
  await expect(page.getByRole('img', { name: '参考素材-1' })).toBeVisible();
});

test('home restores a published model entry ID even when the picker uses the upstream ID', async ({ page }) => {
  await configureModalityModels(page, [{
    modality: 'image',
    models: [
      { id: 'published-model-route', name: '原作品线路', modelId: 'gpt-image-2', modality: 'image' },
      { id: 'other-route', name: '备选线路', modelId: 'seedream-4.5', modality: 'image', isCustom: true },
    ],
  }]);
  await page.addInitScript(() => {
    localStorage.setItem('beike.homePublished', JSON.stringify([{
      id: 'published-saved-route', title: '带原始线路的作品', category: 'photo', tag: '我的生成',
      image: '/app_logo.png', prompt: '晨光下的白色花朵', publishedKind: 'media',
      model: 'gpt-image-2', modelRouteKey: 'published-model-route',
    }]));
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Agent模式', exact: true }).click();
  await page.getByRole('button', { name: '图片生成', exact: true }).click();
  await page.getByTitle(/^当前模型：.*原作品线路/).click();
  await page.getByRole('dialog', { name: '选择模型' }).getByRole('button', { name: /Seedream 4\.5/ }).click();
  await expect(page.getByTitle(/^当前模型：.*备选线路/)).toBeVisible();
  await page.getByRole('button', { name: '带原始线路的作品', exact: true }).click();
  await page.getByRole('button', { name: '做同款', exact: true }).click();
  await expect(page.getByTitle(/^当前模型：.*原作品线路/)).toBeVisible();
  await expect(page.getByText(/案例模型.*当前不可用/)).toHaveCount(0);
});

test('home preview keeps focus on the paging control and does not drop into the background draft', async ({ page }) => {
  await page.goto('/');
  const card = page.getByRole('button', { name: posterTitle, exact: true });
  await card.press('Enter');
  const preview = page.getByRole('dialog');
  const next = preview.getByTitle('下一个 (→)', { exact: true });
  await next.press('Enter');
  await expect(preview).not.toHaveAttribute('aria-label', posterTitle);
  const pagingFocused = await next.evaluate(button => button === document.activeElement);
  const dataTransfer = await page.evaluateHandle(async () => {
    const response = await fetch('/app_logo.png');
    const transfer = new DataTransfer();
    transfer.items.add(new File([await response.blob()], '预览拖放.png', { type: 'image/png' }));
    return transfer;
  });
  expect(await preview.evaluate((target, data) => target.dispatchEvent(new DragEvent('drop', {
    bubbles: true, cancelable: true, dataTransfer: data,
  })), dataTransfer)).toBe(false);
  await page.keyboard.press('Escape');
  await expect(card).toBeFocused();
  await expect(page.getByRole('img', { name: '参考素材-1' })).toHaveCount(0);
  await page.getByRole('heading', { level: 1 }).dispatchEvent('drop', { dataTransfer });
  await expect(page.getByRole('img', { name: /^参考素材-/ })).toHaveCount(1);
  expect(pagingFocused).toBe(true);
});

test('home profile dialog traps focus and returns it to the profile button', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/');
  const profile = page.getByRole('button', { name: '创作者', exact: true });
  await profile.focus({ timeout: 10_000 });
  await page.keyboard.press('Control+,');
  const dialog = page.getByRole('dialog', { name: '设置', exact: true });
  const close = dialog.getByRole('button', { name: '关闭', exact: true });
  await expect(close).toBeFocused();
  const section = dialog.getByRole('combobox', { name: '设置分类' });
  await section.selectOption('profile');
  await expect(section).toHaveValue('profile');
  await close.focus();
  await page.keyboard.press('Shift+Tab');
  await expect(dialog.locator(':focus')).toHaveCount(1);
  await page.keyboard.press('Tab');
  await expect(close).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(profile).toBeFocused();
});

test('creator profile shows usage totals without a recent calls list or its actions', async ({ page }) => {
  await page.addInitScript(() => {
    const receipt = {
      id: 'profile-usage-fixture', timestamp: Date.now(), type: 'image', success: true,
      modelId: 'gpt-image-2', modelName: '测试调用模型', provider: 'OpenAI',
      mediaCount: 7, promptTokens: 31, completionTokens: 11, totalTokens: 42,
      costUsd: 0, costRmb: 0,
    };
    localStorage.setItem('app_real_usage_logs', JSON.stringify([
      receipt,
      { ...receipt, id: 'profile-usage-earlier', timestamp: Date.now() - 45 * 86_400_000, totalTokens: 58 },
    ]));
  });
  await page.goto('/');
  await page.getByRole('button', { name: '创作者', exact: true }).click();
  const profile = page.getByRole('dialog', { name: '设置', exact: true });
  await page.getByRole('button', { name: '详情设置', exact: true }).click();

  const sidebar = profile.locator('[data-settings-sidebar]');
  await expect(sidebar.getByRole('button', { name: '创作档案', exact: true })).toBeVisible();
  await expect(sidebar.getByRole('button', { name: 'API 接入', exact: true })).toBeVisible();
  await expect(sidebar).not.toContainText(/偏好与账户|模型与服务/);
  const menuPositions = await sidebar.getByRole('button').evaluateAll(buttons =>
    buttons.map(button => button.getBoundingClientRect().top),
  );
  const rowSpacing = menuPositions[1] - menuPositions[0];
  for (let index = 2; index < menuPositions.length; index++) {
    expect(menuPositions[index] - menuPositions[index - 1]).toBeCloseTo(rowSpacing, 0);
  }

  const milestones = profile.getByRole('region', { name: '我的创作里程', exact: true });
  await expect(milestones).toBeVisible();
  await expect(milestones.getByText('42', { exact: true })).toBeVisible();
  await expect(profile.getByRole('region', { name: '灵感足迹', exact: true })).toBeVisible();
  await expect(profile.getByRole('heading', { name: '创作配方', exact: true })).toHaveCount(0);
  await expect(profile.getByRole('heading', { name: '灵感消耗', exact: true })).toHaveCount(0);
  await expect(profile.getByRole('link', { name: 'OpenAI 余额', exact: true })).toHaveCount(0);
  await expect(profile.getByText('最近调用', { exact: true })).toHaveCount(0);
  await expect(profile.getByText('测试调用模型', { exact: true })).toHaveCount(0);
  await expect(profile.getByRole('button', { name: /^(刷新统计数据|导出记录|清空数据)$/ })).toHaveCount(0);

  await milestones.getByRole('button', { name: '最近 30 天', exact: true }).click();
  await milestones.getByRole('option', { name: '全部时间', exact: true }).click();
  await expect(milestones.getByText('100', { exact: true })).toBeVisible();
  await page.evaluate(() => {
    localStorage.setItem('beike.usage-receipt.v1:initial:browser-test:profile-usage-added', JSON.stringify({
      id: 'profile-usage-added', timestamp: Date.now(), type: 'chat', success: true,
      modelId: 'gpt-6.1-sol', modelName: '新增调用模型', provider: 'OpenAI',
      promptTokens: 10, completionTokens: 5, totalTokens: 15, costUsd: 0, costRmb: 0,
    }));
    window.dispatchEvent(new Event('beike-usage-updated'));
  });
  await expect(milestones.getByText('115', { exact: true })).toBeVisible();
});

test('the account menu puts the profile before the theme and owns the sign-out action', async ({ page }) => {
  await page.route('**/api/auth/me', route => route.fulfill({ json: {
    ...fixtureAuthSession,
    quota: { ...fixtureAuthSession.quota, hasActiveKey: true, pointsAvailable: 196.7 },
  } }));
  await page.route('**/api/auth/logout', route => route.fulfill({ json: { success: true } }));
  await page.goto('/');
  const dock = page.getByRole('button', { name: '创作者', exact: true, expanded: false });
  await expect(dock).toBeVisible();
  await expect(dock).toHaveAttribute('title', /196\.7/);
  await expect(dock.getByText('196.7', { exact: true })).toHaveCount(0);
  const dockBounds = (await dock.boundingBox())!;
  await expect(dock.getByText('创作者', { exact: true })).toBeVisible();
  expect(dockBounds.height).toBeLessThan(48);
  const sidebarBounds = (await dock.locator('xpath=ancestor::aside').boundingBox())!;
  const createNavBounds = (await page.getByRole('button', { name: '创作', exact: true }).boundingBox())!;
  expect(dockBounds.x).toBeCloseTo(createNavBounds.x, 0);
  expect(dockBounds.width).toBeCloseTo(createNavBounds.width, 0);
  await dock.click();
  const menu = page.getByRole('dialog', { name: '账号菜单', exact: true });
  const menuBounds = (await menu.boundingBox())!;
  expect(menuBounds.x).toBeGreaterThan(sidebarBounds.x + sidebarBounds.width);
  expect(menuBounds.y + menuBounds.height).toBeCloseTo(dockBounds.y + dockBounds.height, 0);
  const buttons = menu.getByRole('button');
  await expect(buttons).toHaveCount(5);
  await expect(buttons.nth(0)).toHaveAccessibleName(/积分余额/);
  const balanceRow = buttons.nth(0);
  const balanceLabel = (await balanceRow.getByText('积分余额', { exact: true }).boundingBox())!;
  const balanceValue = (await balanceRow.getByText('196.7', { exact: true }).boundingBox())!;
  expect(balanceValue.x).toBeGreaterThan(balanceLabel.x + balanceLabel.width);
  expect(Math.abs(balanceValue.y - balanceLabel.y)).toBeLessThan(4);
  await expect(buttons.nth(1)).toHaveAccessibleName('详情设置');
  await expect(buttons.nth(2)).toHaveAccessibleName('浅色模式');
  await expect(buttons.nth(3)).toHaveAccessibleName('深色模式');
  await expect(buttons.nth(4)).toHaveAccessibleName('退出登录');

  const profileEntry = menu.getByRole('button', { name: '详情设置', exact: true });
  await expect(menu.getByText(fixtureAuthSession.user.email, { exact: true })).toHaveCount(0);
  const accountName = menu.getByText('创作者', { exact: true });
  await expect(accountName).toBeVisible();
  expect((await accountName.boundingBox())!.y).toBeLessThan(balanceLabel.y);
  const themeSwitch = menu.getByRole('group', { name: '模式切换', exact: true });
  const themeLabel = menu.getByText('模式切换', { exact: true });
  const dark = themeSwitch.getByRole('button', { name: '深色模式', exact: true });
  const light = themeSwitch.getByRole('button', { name: '浅色模式', exact: true });
  const themeLabelBounds = (await themeLabel.boundingBox())!;
  const profileLabelBounds = (await profileEntry.getByText('详情设置', { exact: true }).boundingBox())!;
  const themeSwitchBounds = (await themeSwitch.boundingBox())!;
  const lightBounds = (await light.boundingBox())!;
  const signOutBounds = (await menu.getByRole('button', { name: '退出登录', exact: true }).boundingBox())!;
  const darkBounds = (await dark.boundingBox())!;
  expect(themeLabelBounds.x).toBeCloseTo(profileLabelBounds.x, 0);
  expect(themeSwitchBounds.x).toBeGreaterThan(themeLabelBounds.x + themeLabelBounds.width);
  expect(themeSwitchBounds.y + themeSwitchBounds.height / 2).toBeCloseTo(themeLabelBounds.y + themeLabelBounds.height / 2, 0);
  expect(themeSwitchBounds.width).toBeLessThan(menuBounds.width / 3);
  expect(lightBounds.width).toBeCloseTo(lightBounds.height, 0);
  expect(lightBounds.width).toBeCloseTo(darkBounds.width, 0);
  expect(lightBounds.y).toBeCloseTo(darkBounds.y, 0);
  expect(signOutBounds.y).toBeGreaterThan(themeSwitchBounds.y + themeSwitchBounds.height);
  await expect(themeSwitch).toHaveText('');
  await light.focus();
  await page.keyboard.press('Tab');
  await expect(dark).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(dark).toHaveAttribute('aria-pressed', 'true');
  await expect(light).toHaveAttribute('aria-pressed', 'false');
  await expect(page.locator('html')).toHaveClass(/\bdark\b/);
  await page.reload();
  await expect(page.locator('html')).toHaveClass(/\bdark\b/);
  await dock.click();
  await expect(dark).toHaveAttribute('aria-pressed', 'true');
  await light.click();
  await expect(light).toHaveAttribute('aria-pressed', 'true');
  await expect(dark).toHaveAttribute('aria-pressed', 'false');
  await expect(page.locator('html')).not.toHaveClass(/\bdark\b/);
  await profileEntry.click();

  const profile = page.getByRole('dialog', { name: '设置', exact: true });
  await expect(profile.getByRole('button', { name: '编辑资料', exact: true })).toBeVisible();
  const footprint = profile.getByRole('region', { name: '灵感足迹', exact: true });
  await expect(footprint).toBeVisible();
  await expect(profile.getByRole('button', { name: '退出登录', exact: true })).toHaveCount(0);
  await profile.getByRole('button', { name: '关闭', exact: true }).click();
  await expect(profile).toBeHidden();
  await dock.click();
  await menu.getByRole('button', { name: '退出登录', exact: true }).click();
  await expect(page.getByRole('dialog', { name: '贝壳AGI账号登录与注册' })).toBeVisible();
});

test('creator profile saves edits without loading retired OpenAI balance data', async ({ page, baseURL }) => {
  const localOrigin = 'http://127.0.0.1:3000';
  await page.route(`${localOrigin}/**`, async route => {
    if (route.request().method() !== 'GET') return route.abort();
    const { pathname, search } = new URL(route.request().url());
    if (pathname === '/api/auth/me') {
      return route.fulfill({ json: { ...fixtureAuthSession, user: { ...fixtureAuthSession.user, nickname: '测试创作者' } } });
    }
    if (pathname === '/api/relay/account') return route.fulfill({ json: fixtureRelayAccount });
    const response = await route.fetch({ url: `${baseURL}${pathname}${search}` });
    await route.fulfill({ response });
  });
  await page.addInitScript(() => {
    localStorage.setItem('beike_creator_profile', JSON.stringify({
      name: '测试创作者',
      signature: '原有签名',
      openAIBalance: { cents: 12345, updatedAt: Date.now() },
    }));
    const calls: unknown[] = [];
    const runtime = {
      calls,
      sendMessage(...args: unknown[]) { calls.push(args); },
    };
    const { chrome } = window as Window & { chrome?: object };
    if (!chrome) Object.defineProperty(window, 'chrome', { value: { runtime } });
    else Object.defineProperty(chrome, 'runtime', { value: runtime });
  });
  await page.goto(localOrigin);
  const profile = page.getByRole('dialog', { name: '设置', exact: true });
  const openProfile = async () => {
    await page.getByRole('button', { name: '测试创作者', exact: true }).click();
    await page.getByRole('button', { name: '详情设置', exact: true }).click();
    await expect(profile.getByRole('heading', { name: '创作档案', exact: true })).toBeVisible();
    await expect(profile.getByRole('link', { name: /^OpenAI 余额/ })).toHaveCount(0);
    await expect(profile).not.toContainText('US$123.45');
  };

  await openProfile();
  await expect(profile.getByText('原有签名', { exact: true })).toBeVisible();
  await profile.getByRole('button', { name: '编辑资料' }).click();
  const editor = page.getByRole('dialog', { name: '编辑资料', exact: true });
  await expect(editor.getByRole('textbox', { name: '昵称' })).toHaveValue('测试创作者');
  await expect(editor.getByRole('textbox', { name: /OpenAI/ })).toHaveCount(0);
  await editor.getByRole('textbox', { name: '签名' }).fill('更新后的签名');
  await editor.getByRole('button', { name: '保存', exact: true }).click();
  await expect(profile.getByText('更新后的签名', { exact: true })).toBeVisible();

  await profile.getByRole('button', { name: '关闭', exact: true }).click();
  await expect(profile).toBeHidden();
  await openProfile();
  await expect(profile.getByText('更新后的签名', { exact: true })).toBeVisible();
  const messages = await page.evaluate(() => {
    const { chrome } = window as Window & { chrome: { runtime: { calls: unknown[] } } };
    return chrome.runtime.calls;
  });
  expect(messages).toEqual([]);
  await page.unrouteAll({ behavior: 'wait' });
});

test('home separates opening a broken work from retrying its media', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('beike.homePublished', JSON.stringify([{
    id: 'published-image-retry', title: '暂不可用的作品', image: '/browser-retry.png',
    category: 'photo', tag: '我的生成', prompt: '仍可读取的作品提示词', publishedKind: 'media',
  }])));
  let broken = true;
  await page.route('**/browser-retry.png', route => broken
    ? route.fulfill({ status: 404 })
    : route.fulfill({ path: 'src/client/public/app_logo.png' }));
  await page.goto('/');
  const retry = page.getByRole('button', { name: '重新加载', exact: true });
  await expect(retry).toBeVisible();
  const work = page.getByRole('button', { name: '暂不可用的作品', exact: true });
  await work.click();
  const preview = page.getByRole('dialog', { name: '暂不可用的作品' });
  await expect(preview).toContainText('仍可读取的作品提示词');
  await expect(preview.getByRole('button', { name: '关闭作品预览' })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(preview).toBeHidden();
  await expect(work).toBeFocused();
  await work.click();
  await preview.click({ position: { x: 4, y: 4 } });
  await expect(preview).toBeHidden();
  await expect(work).toBeFocused();
  broken = false;
  await retry.click();
  await expect(preview).toBeHidden();
  await expect(retry).toHaveCount(0);
  await expect.poll(() => page.locator('img[src="/browser-retry.png"]').evaluate(image => (image as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
});

test('home loads more works with the keyboard and focuses the first added card', async ({ page }) => {
  await page.goto('/');
  const cards = page.locator('[data-work-preview]');
  const more = page.getByRole('button', { name: '加载更多作品' });
  await expect(more).toBeAttached();
  const initialCount = await cards.count();
  expect(initialCount).toBeGreaterThan(0);
  await more.evaluate(button => button.focus({ preventScroll: true }));
  await page.keyboard.press('Enter');
  await expect(cards.nth(initialCount)).toBeFocused();
});

test('making a video like a multi-frame work retains its images and updates audio mentions', async ({ page }) => {
  const model = 'doubao-seedance-2.5';
  const images = ['https://assets.invalid/first.png', 'https://assets.invalid/last.png'];
  const audios = ['https://assets.invalid/A.mp3', 'https://assets.invalid/B.mp3'];
  await configureModalityModels(page, [{
    modality: 'video',
    models: [{ id: model, modelId: model, name: model, modality: 'video' }],
  }]);
  await page.addInitScript(({ model, images, audios }) => {
    localStorage.setItem('beike.homePublished', JSON.stringify([{
      id: 'recreate-frames', title: '原始帧与音频', publishedKind: 'media', mediaType: 'video',
      image: '/storage/local/browser-test/source.mp4', model, videoRefMode: 'multi_frame',
      referenceImages: images, referenceAudioUrls: audios, prompt: '跟随 @音频1 的节奏，保留 @音频2 的旋律',
    }]));
  }, { model, images, audios });
  await page.route('**/api/system/proxy-image?*', route => route.fulfill({ path: 'src/client/public/app_logo.png' }));
  await page.route('**/api/generate/video', route => route.fulfill({ status: 422, json: { success: false, error: 'fixture' } }));
  await page.goto('/');
  await page.getByRole('button', { name: '原始帧与音频', exact: true }).click();
  await page.getByRole('button', { name: '做同款', exact: true }).click();
  await page.getByRole('button', { name: '移除音频1', exact: true }).click();
  const request = page.waitForRequest('**/api/generate/video');
  await page.getByRole('button', { name: '开始生成视频' }).click();
  const input = (await request).postDataJSON();
  expect(input).toMatchObject({ ref_mode: 'omni', audios: [audios[1]], prompt: '跟随 的节奏，保留 @音频1 的旋律' });
  expect(input.images).toEqual(images);
});

test('late first-frame reads cannot replace a more recent selection', async ({ page }) => {
  await page.addInitScript(() => {
    const read = FileReader.prototype.readAsDataURL;
    FileReader.prototype.readAsDataURL = function (blob) {
      if (blob instanceof File && blob.name === 'old.png') {
        window.addEventListener('release-old-frame', () => read.call(this, blob), { once: true });
      } else {
        read.call(this, blob);
      }
    };
    localStorage.setItem('beike.homePublished', JSON.stringify([{
      id: 'race-frames', title: '首帧读取顺序', publishedKind: 'media', mediaType: 'video',
      image: '/storage/local/browser-test/source.mp4', prompt: '首帧测试', videoRefMode: 'first_last_frame',
    }]));
  });
  await page.goto('/');
  await page.getByRole('button', { name: '首帧读取顺序', exact: true }).click();
  await page.getByRole('button', { name: '做同款', exact: true }).click();
  const upload = page.getByRole('button', { name: '上传首帧', exact: true });
  const [first] = await Promise.all([page.waitForEvent('filechooser'), upload.click()]);
  await first.setFiles({ name: 'old.png', mimeType: 'image/png', buffer: Buffer.from('old frame') });
  const [second] = await Promise.all([page.waitForEvent('filechooser'), upload.click()]);
  await second.setFiles({ name: 'new.png', mimeType: 'image/png', buffer: Buffer.from('new frame') });
  const frame = page.getByRole('img', { name: '首帧', exact: true });
  await expect(frame).toHaveAttribute('src', /bmV3IGZyYW1l$/);
  await page.evaluate(() => window.dispatchEvent(new Event('release-old-frame')));
  await expect(page.getByText('正在读取参考素材…')).toHaveCount(0);
  await expect(frame).toHaveAttribute('src', /bmV3IGZyYW1l$/);
});

test('an open video preview loads a replacement URL published from another tab', async ({ page, context }) => {
  const item = { id: 'repair-video', title: '待修复视频', publishedKind: 'media', mediaType: 'video', image: '/missing-home-video.mp4' };
  await page.addInitScript(item => localStorage.setItem('beike.homePublished', JSON.stringify([item])), item);
  await page.goto('/');
  await page.getByRole('button', { name: item.title, exact: true }).click();
  const initial = page.getByRole('dialog', { name: item.title });
  await initial.locator('video').dispatchEvent('error');
  await expect(initial.getByText('视频文件缺失', { exact: true })).toBeVisible();
  const other = await context.newPage();
  try {
    await other.goto('/app_logo.png');
    await other.evaluate(item => localStorage.setItem('beike.homePublished', JSON.stringify([{
      ...item, video: '/storage/local/browser-test/source.mp4',
    }])), item);
    const dialog = page.getByRole('dialog', { name: item.title });
    await expect(dialog.locator('video')).toHaveAttribute('src', '/storage/local/browser-test/source.mp4');
    await expect(dialog.getByText('视频文件缺失')).toHaveCount(0);
  } finally { await other.close(); }
});

test('publishing a reference video uses the foreground media and stores a durable URL', async ({ page }) => {
  let uploads = 0;
  const saved = '/storage/local/browser-test/source.mp4';
  await page.route('**/api/assets/storage/upload', route => {
    uploads++;
    expect(route.request().headers()['content-type']).toContain('multipart/form-data');
    return route.fulfill({ json: { success: true, url: saved } });
  });
  await page.goto('/');
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.locator('input[type=file]').first().setInputFiles('src/client/assets/skill-examples/ugc-product-sales.mp4');
  await composer.getByRole('button', { name: '预览参考素材 1' }).click();
  await page.locator('[role=dialog] video:visible').click({ button: 'right', position: { x: 40, y: 40 } });
  const menu = page.getByRole('menu');
  await expect(menu.getByRole('menuitem', { name: '下载', exact: true })).toBeVisible();
  await menu.getByRole('menuitem', { name: '设置为首页展示', exact: true }).click();
  await expect.poll(() => page.evaluate(() => JSON.parse(localStorage.getItem('beike.homePublished') || '[]')[0]?.video)).toBe(saved);
  expect(uploads).toBe(1);
  await page.reload();
  await page.getByRole('button', { name: '生成视频', exact: true }).click();
  await expect(page.getByRole('dialog', { name: '生成视频' }).locator('video')).toHaveAttribute('src', saved);
});

test('a pinned conversation offers cancellation and restores the pin action afterwards', async ({ page }) => {
  await page.addInitScript(() => {
    const createdAt = Date.now();
    const task = { id: 'agent-task-pin', sessionId: 'pin-chat', mediaType: 'agent', createdAt, status: 'SUCCESS', prompt: '对话', agentTurn: { reply: '完成' } };
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id: task.sessionId, title: '固定的对话', createdAt, isPinned: true, tasks: [task] }]));
  });
  await page.goto('/');
  const actions = page.getByRole('button', { name: '固定的对话更多操作' });
  const menu = page.getByRole('dialog', { name: '对话操作' });
  await actions.click();
  await menu.getByRole('button', { name: '取消置顶', exact: true }).click();
  await actions.click();
  await expect(menu.getByRole('button', { name: '置顶', exact: true })).toBeVisible();
});

test('collection mode explains invalid input before creating a product request', async ({ page }) => {
  let requests = 0;
  await page.route('**/api/catalog/collect', route => {
    requests++;
    return route.fulfill({ json: { success: false, error: 'fixture' } });
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Agent模式', exact: true }).click();
  await page.getByRole('button', { name: '商品采集', exact: true }).click();
  const prompt = page.getByRole('textbox', { name: '提示词' });
  await prompt.fill('https://item.taobao.com/item.htm');
  await expect(page.getByText('链接中未找到商品编号，请复制完整商品详情链接', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: '开始采集商品' })).toBeDisabled();
  await prompt.press('Enter');
  expect(requests).toBe(0);
  await prompt.fill('重新采集 京东 12345678');
  await expect(page.getByRole('button', { name: '开始采集商品' })).toBeEnabled();
});

for (const { layout, mediaType, image } of [
  { layout: 'landscape', mediaType: 'image', image: '/generated/workbook/thumbs-640/workbook-01.jpg' },
  { layout: 'landscape', mediaType: 'video', image: '/generated/workbook/thumbs-640/workbook-01.jpg' },
  { layout: 'portrait', mediaType: 'image', image: '/generated/workbook/thumbs-640/workbook-02.jpg' },
]) {
  test(`home preview fits a ${layout} ${mediaType} with navigation outside the media`, async ({ page }) => {
    const title = '测试作品预览';
    const opening = '镜头慢慢推进，展示画面中的主体。';
    const prompt = [opening, ...Array<string>(80).fill('镜头从近景切换到远景，展示场景细节。')].join('\n');
    const video = '/test-landscape-preview.mp4';
    if (mediaType === 'video') {
      await page.route('**/test-landscape-preview.mp4', route => route.fulfill({
        path: 'src/client/assets/skill-examples/cinematic-storyboard.mp4',
        contentType: 'video/mp4',
      }));
    }
    await page.addInitScript(item => localStorage.setItem('beike.homePublished', JSON.stringify([item])), {
      id: 'landscape-preview', title, publishedKind: 'media', mediaType, prompt, image,
      ...(mediaType === 'video' ? { video } : {}),
    });
    await page.setViewportSize({ width: 1920, height: 1080 });
    await page.goto('/');
    await page.getByRole('button', { name: title, exact: true }).click();
    const dialog = page.getByRole('dialog', { name: title });
    const media = dialog.locator('[data-context-media-trigger]');
    const promptText = dialog.getByText(opening, { exact: true });
    const measureMedia = () => media.evaluate(element => {
      const { width, height } = element.getBoundingClientRect();
      const sourceRatio = element instanceof HTMLVideoElement
        ? element.videoWidth / element.videoHeight
        : (element as HTMLImageElement).naturalWidth / (element as HTMLImageElement).naturalHeight;
      return { width, ratioError: Math.abs(width / height - sourceRatio) };
    });
    await expect.poll(async () => (await measureMedia()).width).toBeGreaterThan(layout === 'landscape' ? 1100 : 550);
    await expect.poll(async () => (await measureMedia()).ratioError).toBeLessThan(0.015);
    const previous = dialog.locator('[data-preview-navigation="previous"]');
    const next = dialog.locator('[data-preview-navigation="next"]');
    const [previousBox, nextBox] = await Promise.all([previous.boundingBox(), next.boundingBox()]);
    const promptBox = await promptText.boundingBox();
    const mediaBox = await media.boundingBox();
    expect(promptBox!.width).toBeGreaterThan(500);
    const previousGap = mediaBox!.x - (previousBox!.x + previousBox!.width);
    const nextGap = nextBox!.x - (mediaBox!.x + mediaBox!.width);
    expect(previousGap).toBeGreaterThanOrEqual(8);
    expect(nextGap).toBeGreaterThanOrEqual(8);
    expect(previousGap).toBeLessThanOrEqual(16);
    expect(nextGap).toBeLessThanOrEqual(16);
    expect(promptBox!.x - (nextBox!.x + nextBox!.width)).toBeLessThanOrEqual(64);
    await expect(dialog.getByRole('button', { name: '做同款', exact: true })).toBeInViewport();

    await page.setViewportSize({ width: 390, height: 844 });
    await expect.poll(async () => (await measureMedia()).width).toBeGreaterThan(layout === 'landscape' ? 340 : 240);
    await expect.poll(async () => (await measureMedia()).ratioError).toBeLessThan(0.015);
    const mobileMedia = await media.boundingBox();
    const mobilePrompt = await promptText.boundingBox();
    const mobileNext = await next.boundingBox();
    expect(mobileNext!.y).toBeGreaterThan(mobileMedia!.y + mobileMedia!.height);
    expect(mobilePrompt!.y).toBeGreaterThan(mobileNext!.y + mobileNext!.height);
    expect(await dialog.evaluate(element => element.scrollWidth)).toBeLessThanOrEqual(390);
  });
}
