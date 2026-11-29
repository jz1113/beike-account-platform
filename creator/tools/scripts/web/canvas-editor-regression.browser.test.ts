import type { Locator, Page } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import JSZip from 'jszip';
import type { CanvasNode, CanvasProject } from '../../../src/client/features/canvas/model/types';
import { configureModalityModels, expect, test } from './browser-fixtures';

function node(id: string, x: number, patch: Partial<CanvasNode> = {}): CanvasNode {
  return { id, type: 'note', title: id, x, y: 240, width: 200, height: 160, createdAt: 1, ...patch };
}

async function openProject(page: Page, nodes: CanvasNode[], edges: CanvasProject['edges'] = [], studioScene?: CanvasProject['studioScene']) {
  const id = 'canvas-editor-regression';
  await page.addInitScript(project => {
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [project] } }));
  }, { id, title: '画布复测', createdAt: 1, updatedAt: 2, viewport: { x: 0, y: 0, zoom: 1 }, nodes, edges, studioScene });
  await page.goto('/?view=canvas&project=' + id);
  return page.getByTestId('canvas-viewport');
}

function readSavedCanvasProject(page: Page) {
  return page.evaluate(() => new Promise<CanvasProject | undefined>((resolve, reject) => {
    const request = indexedDB.open('beike-canvas-projects');
    request.onerror = () => reject(request.error);
    request.onsuccess = () => {
      const db = request.result;
      const query = db.transaction('projects').objectStore('projects').get('canvas-editor-regression');
      query.onerror = () => { db.close(); reject(query.error); };
      query.onsuccess = () => { db.close(); resolve(query.result); };
    };
  }));
}

async function startBlank(page: Page) {
  await page.goto('/?mode=canvas');
  await page.getByRole('button', { name: '新建画布', exact: true }).click();
  return page.getByTestId('canvas-viewport');
}

function activeProjectId(page: Page) {
  return page.evaluate(() => new URLSearchParams(location.search || history.state?.beikeRoute || '').get('project'));
}

test('canvas text toolbar groups paragraph, headings and lists in one menu', async ({ page }) => {
  const viewport = await openProject(page, [node('format', 240, {
    type: 'prompt', content: '保留正文\n末段文字', textHtml: '<p>保留正文</p><p>末段文字</p>',
  })]);
  const card = viewport.locator('[data-canvas-node-id="format"]');
  const editor = card.getByRole('textbox', { name: '文本内容' });
  await card.getByTestId('drawing-preview').dblclick();
  await expect(editor).toHaveAttribute('contenteditable', 'true');
  const toolbar = card.getByRole('toolbar', { name: '文本格式', exact: true });
  const trigger = toolbar.getByRole('button', { name: /^段落样式 · / });
  const menu = page.getByRole('menu', { name: '段落样式', exact: true });
  const choose = async (label: string, open = true) => {
    if (open) await trigger.click();
    await menu.getByRole('menuitemradio', { name: label, exact: true }).click();
    await expect(menu).toHaveCount(0);
    await expect(trigger).toHaveText(label);
  };

  await expect(trigger).toHaveText('正文');
  await expect(toolbar.getByRole('button', { name: '粗体', exact: true })).toBeVisible();
  await trigger.click();
  await expect(menu.getByRole('menuitemradio')).toHaveText(['正文', '一级标题', '二级标题', '三级标题', '有序列表', '无序列表']);
  await expect(menu.getByRole('menuitemradio', { name: '正文' })).toHaveAttribute('aria-checked', 'true');
  await choose('一级标题', false);
  await expect(editor.locator('h1')).toHaveText('末段文字');
  await choose('二级标题');
  await expect(editor.locator('h2')).toHaveText('末段文字');
  await trigger.press('ArrowDown');
  const headingTwo = menu.getByRole('menuitemradio', { name: '二级标题' });
  await expect(headingTwo).toBeFocused();
  await headingTwo.press('ArrowDown');
  await menu.getByRole('menuitemradio', { name: '三级标题' }).press('Enter');
  await expect(editor.locator('h3')).toHaveText('末段文字');
  await choose('有序列表');
  await expect(editor.locator('ol li')).toHaveText('末段文字');
  await expect(editor.locator('h3')).toHaveCount(0);
  await choose('无序列表');
  await expect(editor.locator('ul li')).toHaveText('末段文字');
  await expect(editor.locator('ol')).toHaveCount(0);
  await choose('正文');
  await expect(editor.locator('ul')).toHaveCount(0);
  await expect(editor.locator('p')).toHaveText(['保留正文', '末段文字']);

  await toolbar.getByRole('button', { name: '全屏', exact: true }).click();
  const full = page.getByRole('dialog', { name: '全屏文本编辑', exact: true });
  const fullTrigger = full.getByRole('button', { name: /^段落样式 · / });
  await fullTrigger.click();
  await menu.getByRole('menuitemradio', { name: '正文' }).press('Escape');
  await expect(menu).toHaveCount(0);
  await expect(full).toBeVisible();
  await expect(fullTrigger).toBeFocused();
  await fullTrigger.click();
  await menu.getByRole('menuitemradio', { name: '三级标题' }).click();
  await expect(full.locator('.canvas-rich-text h3')).toHaveText('末段文字');
  await expect.poll(async () => (await readSavedCanvasProject(page))?.nodes[0]?.textHtml).toContain('<h3>');
  await page.reload();
  await expect(editor.locator('h3')).toHaveText('末段文字');
});

test('canvas retires script parsing while opening its saved text and creating a manual storyboard', async ({ page }) => {
  const viewport = await openProject(page, [
    node('source', 150, { type: 'prompt', content: '夜色渐深' }),
    node('legacy-script', 480, {
      type: 'prompt', studioSubType: 'script-parse', title: '脚本解析', content: '镜头 1 · 台灯亮起', referenceNodeIds: ['source'],
    } as unknown as Partial<CanvasNode>),
  ], [{ id: 'source-to-legacy', sourceNodeId: 'source', targetNodeId: 'legacy-script', targetHandle: 'input-script' }]);
  const legacy = viewport.locator('[data-canvas-node-id="legacy-script"]');
  await expect(legacy.getByRole('textbox', { name: '文本内容' })).toHaveText('镜头 1 · 台灯亮起');
  await expect(legacy).not.toHaveAttribute('data-studio-subtype', 'script-parse');
  await expect(viewport.locator('path[data-from="source"][data-to="legacy-script"]')).toBeAttached();

  const menu = page.getByTestId('canvas-context-command-menu');
  await viewport.locator('[data-port-node="source"].connector-right').click();
  await expect(menu.getByTestId('canvas-context-menu-item-table-editor-node')).toBeVisible();
  await expect(menu.getByTestId('canvas-context-menu-item-script-parse')).toHaveCount(0);
  await page.keyboard.press('Escape');

  await viewport.dblclick({ position: { x: 440, y: 115 } });
  await expect(menu.getByTestId('canvas-context-menu-item-storyboard-node')).toBeVisible();
  await expect(menu.getByTestId('canvas-context-menu-item-script-parse')).toHaveCount(0);
  await menu.getByTestId('canvas-context-menu-item-storyboard-node').click();
  const storyboard = viewport.locator('[data-studio-subtype="storyboard-node"]');
  await storyboard.getByRole('button', { name: '添加空白镜头' }).click();
  await expect(storyboard.getByText('S1', { exact: true })).toBeVisible();
});

test('canvas offers cover prompt writing and keeps video prompt optimization inside the video node', async ({ page }) => {
  await configureModalityModels(page, [{ modality: 'video', models: [
    { id: 'canvas-video', modality: 'video', modelId: 'doubao-seedance-2.5', name: 'Seedance 2.5', isCustom: true },
  ] }]);
  const viewport = await openProject(page, [
    node('source', 150, { type: 'prompt', content: '雨夜街道' }),
    node('video', 680, {
      y: 150, type: 'drawing', generationKind: 'video', width: 350, height: 200,
      drawing: { model: 'beike:video:canvas-video', refMode: 'omni', quality: '720P', aspect: '16:9', count: 1, references: [] },
    }),
  ]);
  const menu = page.getByTestId('canvas-context-command-menu');
  const skills = menu.getByRole('menu', { name: '提示词 Skill', exact: true });
  const openSkills = async () => {
    await menu.getByRole('menuitem', { name: '提示词 Skill', exact: true }).click();
    await expect(skills.getByRole('menuitem')).toHaveText(['封面提示词撰写']);
  };

  await viewport.dblclick({ position: { x: 440, y: 110 } });
  await openSkills();
  await expect(menu.getByTestId('canvas-context-menu-item-video-generation')).toBeVisible();
  await page.keyboard.press('Escape');

  await viewport.locator('[data-port-node="source"].connector-right').click();
  await openSkills();
  await skills.getByRole('menuitem', { name: '封面提示词撰写' }).click();
  await expect(menu).toBeHidden();
  await expect(viewport.locator('[data-studio-subtype="cover-prompt-writer"]')).toBeVisible();
  await expect(page.getByRole('button', { name: '撰写封面提示词', exact: true })).toBeVisible();

  await viewport.locator('[data-canvas-node-id="video"]').getByTestId('drawing-preview').click();
  await expect(page.getByRole('button', { name: '优化提示词', exact: true })).toBeVisible();
  const more = page.getByRole('button', { name: '展开生成参数' });
  await more.click();
  const parameters = page.getByRole('dialog', { name: '展开生成参数' });
  await expect(parameters).toBeVisible();
  await expect(parameters.getByRole('button', { name: /创建并连接提示词 Skill/ })).toHaveCount(0);
});

test('video node rematches prompt rules on a model switch and submits the edited draft', async ({ page }) => {
  await configureModalityModels(page, [
    { modality: 'chat', models: [{ id: 'optimizer-text', modality: 'chat', modelId: 'gpt-6.1-sol', name: '测试优化模型' }] },
    { modality: 'video', models: [
      { id: 'optimizer-h3', modality: 'video', modelId: 'minimax-h3', name: 'MiniMax H3', isCustom: true },
      { id: 'optimizer-veo', modality: 'video', modelId: 'veo3.1-fast', name: 'Veo 3.1 Fast', isCustom: true },
    ] },
  ]);
  await page.addInitScript(() => localStorage.setItem('beike_assistant_selected_model', 'optimizer-text'));
  const original = '一盏台灯照亮窗边，镜头缓慢推进。';
  const h3Draft = '台灯保持微光，镜头沿窗边平稳前进。';
  const veoDraft = '一次连续推镜，从窗外雨滴移向桌上的台灯。';
  const edited = '0–3 秒：窗边台灯亮起。\n3–5 秒：镜头继续推进，始终保持构图。';
  const optimizations: { instructions: string; input: Record<string, unknown> }[] = [];
  const submissions: Record<string, unknown>[] = [];
  await page.route('**/api/generate/canvas-text', route => {
    const body = route.request().postDataJSON();
    optimizations.push({ instructions: body.messages[0].content, input: JSON.parse(body.messages.at(-1).content) });
    const content = optimizations.length === 1 ? h3Draft : veoDraft;
    return route.fulfill({ json: { success: true, operationKey: body.clientTaskId, choices: [{ finish_reason: 'stop', message: { content } }] } });
  });
  await page.route('**/api/generate/video', route => {
    submissions.push(route.request().postDataJSON());
    return route.fulfill({ json: { success: true, status: 'SUCCESS', resultUrl: '/storage/local/browser-test/timeline.mp4' } });
  });

  const viewport = await openProject(page, [
    node('script', 170, { type: 'prompt', content: original }),
    node('video', 560, {
      y: 140, type: 'drawing', generationKind: 'video', width: 350, height: 210, referenceNodeIds: ['script'],
      drawing: { model: 'optimizer-h3', refMode: 'text', quality: '720P', aspect: '16:9', duration: 5, count: 1, references: [] },
    }),
  ], [{ id: 'script-video', sourceNodeId: 'script', targetNodeId: 'video' }]);
  await viewport.locator('[data-canvas-node-id="video"]').getByTestId('drawing-preview').click();
  const optimize = page.getByRole('button', { name: '优化提示词', exact: true });
  const generate = page.getByRole('button', { name: '开始生成视频', exact: true });
  const review = page.getByRole('dialog', { name: '确认视频提示词', exact: true });
  const draft = review.getByRole('textbox', { name: '优化后的提示词', exact: true });
  await expect(optimize).toHaveAttribute('title', /MiniMax H3/);
  await optimize.click();
  await expect(review.getByText(/本次 Skill：MiniMax H3.*h3-prompt-writing/)).toBeVisible();
  await expect(draft).toHaveValue(h3Draft);
  await review.getByRole('button', { name: '应用优化稿', exact: true }).click();
  await expect(review).toBeHidden();
  expect(submissions).toHaveLength(0);
  expect(optimizations[0].instructions).toContain('上游技能：h3-prompt-writing');
  expect(optimizations[0].input).toMatchObject({ model: 'minimax-h3', mode: 'text', originalPrompt: original });

  await page.getByRole('button', { name: '视频模型', exact: true }).click();
  const models = page.getByRole('dialog', { name: '选择视频模型', exact: true });
  await models.getByRole('button', { name: /Veo 3\.1 Fast/ }).click();
  await expect(optimize).toHaveAttribute('title', /Veo 3\.1/);
  await generate.click();
  await expect(review.getByText(/本次 Skill：.*Veo.*scenario-veo/)).toBeVisible();
  await expect(draft).toHaveValue(veoDraft);
  expect(optimizations).toHaveLength(2);
  expect(optimizations[1].instructions).toContain('## Prompt one continuous shot');
  expect(optimizations[1].instructions).not.toContain('上游技能：h3-prompt-writing');
  expect(optimizations[1].input).toMatchObject({ model: 'veo3.1-fast', mode: 'text', originalPrompt: original });
  expect(submissions).toHaveLength(0);

  await draft.fill(edited);
  await review.getByRole('button', { name: '确认生成视频', exact: true }).click();
  await expect.poll(() => submissions).toEqual([expect.objectContaining({
    model: 'veo3.1-fast', ref_mode: 'text', prompt: edited, preserve_prompt: true,
  })]);
  expect(optimizations).toHaveLength(2);
});

test('a failed drawing uses a centered notice inside the output card', async ({ page }) => {
  const viewport = await openProject(page, [
    node('failed-drawing', 160, {
      type: 'drawing',
      generationKind: 'image',
      status: 'error',
      width: 250,
      height: 250,
      errorMessage: 'No fal API key is available in the pool (HTTP 503)',
    }),
  ]);
  const card = viewport.locator('[data-canvas-node-id="failed-drawing"]');
  const notice = card.getByRole('alert');
  await expect(notice).toHaveAttribute('data-error-notice', 'generation');
  await expect(notice.getByText('生成失败', { exact: true })).toBeVisible();
  await expect(notice).toContainText('暂无可用密钥');
  await expect(notice).toContainText('切换渠道');
  await expect(notice.locator('[data-error-code]')).toHaveCount(0);
  const [cardBox, noticeBox] = await Promise.all([card.boundingBox(), notice.boundingBox()]);
  expect(noticeBox!.width).toBeCloseTo(cardBox!.width, 0);
  expect(noticeBox!.y).toBeCloseTo(cardBox!.y, 0);
});

test('a failed video keeps the previous clip and centers the same generation notice as a retained image', async ({ page }) => {
  const error = 'No fal API key is available in the pool (HTTP 503)';
  const viewport = await openProject(page, [
    node('retained-image', 185, {
      type: 'drawing', generationKind: 'image', status: 'error', imageUrl: '/app_logo.png', errorMessage: error,
    }),
    node('retained-video', 505, {
      type: 'drawing', generationKind: 'video', status: 'error',
      videoUrl: '/storage/local/browser-test/timeline.mp4', errorMessage: error,
    }),
  ]);
  for (const id of ['retained-image', 'retained-video']) {
    const card = viewport.locator(`[data-canvas-node-id="${id}"]`);
    const preview = card.getByTestId('drawing-preview');
    const notice = card.getByRole('alert');
    await expect(notice).toHaveAttribute('data-error-notice', 'generation');
    await expect(notice).toContainText('暂无可用密钥');
    const [previewBox, noticeBox] = await Promise.all([preview.boundingBox(), notice.boundingBox()]);
    expect(noticeBox!.y + noticeBox!.height / 2).toBeCloseTo(previewBox!.y + previewBox!.height / 2, 0);
    expect(noticeBox!.width).toBeLessThan(previewBox!.width);
  }
  await expect(viewport.locator('[data-canvas-node-id="retained-video"] video')).toHaveAttribute('controls', '');
});

const retiredImages = [
  'gpt-image-2.6-flare-2k', 'gpt-image-2.6-flare-4k', 'gemini-3.1-flash-image-preview',
  'gemini-3.1-flash-image', 'gemini-3.1-flash-lite-image', 'nano-banana-2.1', 'gemini-3-pro-image', 'gemini-3-pro-image-preview',
];
const retiredVideos = ['veo3.1-components', 'omni_flash-10s'];
const retainedImage = 'gpt-image-2.6-flare';
const retainedHistoryImage = 'gpt-image-2.6-sunburst';
const longVideoName = '自定义产品视频生成模型·支持多种参考素材的超长型号说明·ProductionReferenceVideoGeneration';

function configurePickerModels(page: Page) {
  const rows = (modality: 'chat' | 'image' | 'video', ids: string[]) => ids.map((modelId, index) => ({
    id: `fixture-${modality}-${index}`, modality, modelId, name: modelId, isCustom: true,
  }));
  return configureModalityModels(page, [
    { modality: 'chat', models: rows('chat', ['gpt-5.6-luna', 'gpt-6-sol']) },
    { modality: 'image', models: rows('image', [retainedImage, retainedHistoryImage, ...retiredImages]) },
    { modality: 'video', models: [
      ...rows('video', ['veo3.1-fast', ...retiredVideos]),
      { id: 'long-video', modality: 'video', modelId: 'custom-product-video', name: longVideoName, isCustom: true },
    ] },
  ]);
}

function modelRow(menu: Locator, upstreamId: string) {
  return menu.locator('[role="button"][title]').and(
    menu.getByTitle(new RegExp(`\\n${upstreamId.replaceAll('.', '\\.')}(?: · |\\n|$)`)),
  );
}

async function expectRetiredModelsHidden(menu: Locator, retired: string[]) {
  for (const modelId of retired) await expect(modelRow(menu, modelId)).toHaveCount(0);
}

async function expectFullWrappedName(label: Locator) {
  await expect(label).toBeVisible();
  expect(await label.evaluate(element => (
    element.scrollWidth <= element.clientWidth
    && element.getBoundingClientRect().height > Number.parseFloat(getComputedStyle(element).lineHeight)
  ))).toBe(true);
}

test('creation pickers show the curated models and select GPT Image resolution separately', async ({ page }) => {
  await configurePickerModels(page);
  await page.addInitScript(() => localStorage.setItem('beike_assistant_selected_model', 'fixture-chat-0'));
  await page.goto('/');
  const currentModel = page.getByTitle(/^(?:当前模型：|未配置模型$)/);
  await expect(currentModel).toHaveAttribute('title', '未配置模型');
  await currentModel.click();
  const menu = page.getByRole('dialog', { name: '选择模型', exact: true });
  await expectRetiredModelsHidden(menu, ['gpt-5.6-luna']);
  await modelRow(menu, 'gpt-6-sol').click();
  await expect(currentModel).toHaveAttribute('title', /gpt-6-sol/);
  await page.getByRole('button', { name: 'Agent模式', exact: true }).click();
  await page.getByRole('button', { name: '图片生成', exact: true }).click();
  await currentModel.click();
  await expectRetiredModelsHidden(menu, retiredImages);
  await expect(modelRow(menu, retainedHistoryImage)).toBeVisible();
  await modelRow(menu, retainedImage).click();
  await page.getByRole('button', { name: /[124]K ·/ }).click();
  await expect(page.getByRole('button', { name: '2K', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '4K', exact: true }).click();
  await expect(page.getByRole('button', { name: '4K', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('Escape');

  await page.getByRole('button', { name: '图片生成', exact: true }).click();
  await page.getByRole('button', { name: '视频生成', exact: true }).click();
  await currentModel.click();
  await expectRetiredModelsHidden(menu, retiredVideos);
  const name = menu.getByText(longVideoName, { exact: true });
  await expectFullWrappedName(name);
  await name.click();
  await expectFullWrappedName(currentModel.getByText(longVideoName, { exact: true }));
});

test('canvas drawing and video nodes share the curated pickers and generation options', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('beike_theme', 'dark'));
  await configurePickerModels(page);
  const viewport = await openProject(page, [
    node('picker-image', 160, { type: 'drawing', generationKind: 'image' }),
    node('picker-video', 550, { type: 'drawing', generationKind: 'video' }),
  ]);
  await viewport.locator('[data-canvas-node-id="picker-image"]').click();
  const model = page.locator('[data-gen-dropdown-type="model"]:visible');
  await model.click();
  const menu = page.getByRole('dialog').filter({ has: page.locator('[role="button"][title]') });
  await expectRetiredModelsHidden(menu, retiredImages);
  await expect(modelRow(menu, retainedHistoryImage)).toBeVisible();
  await modelRow(menu, retainedImage).click();
  const parameters = page.locator('[data-gen-dropdown-type="ratio"]:visible');
  await expect(model).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await expect(parameters).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await parameters.click();
  await expect(page.getByRole('dialog', { name: '展开生成参数' }).getByRole('button', { name: '2K', exact: true })).toBeVisible();
  await page.getByRole('dialog', { name: '展开生成参数' }).getByRole('button', { name: '4K', exact: true }).click();
  await expect(parameters).toContainText('4K');
  await page.keyboard.press('Escape');
  await expect(parameters).toHaveAttribute('aria-expanded', 'false');
  await expect(parameters).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');

  await viewport.locator('[data-canvas-node-id="picker-video"]').click();
  await model.click();
  await expectRetiredModelsHidden(menu, retiredVideos);
  const name = menu.getByText(longVideoName, { exact: true });
  await expectFullWrappedName(name);
  await name.click();
  await expectFullWrappedName(model.getByText(longVideoName, { exact: true }));
});

test('canvas drawing lists a manually added global Seedream model under Comfly', async ({ page }) => {
  const modelId = 'seedream-v5.5';
  await page.addInitScript(() => {
    const provider = { id: 'comfly_gateway', name: 'Comfly', baseUrl: 'https://ai.comfly.org', apiKey: 'provider-key', providerType: 'openai', enabled: true };
    localStorage.setItem('beike_api_providers_v2', JSON.stringify([provider]));
    localStorage.setItem('beike_modality_global_config_v1', JSON.stringify({ baseUrl: provider.baseUrl, apiKey: 'global-key' }));
    localStorage.setItem('beike_modality_models_v1_image', JSON.stringify([
      { id: 'existing', modelId: 'gpt-image-2', name: 'GPT-Image-2', modality: 'image', channelId: provider.id, isCustom: true },
    ]));
  });
  const viewport = await openProject(page, [node('picker-image', 160, { type: 'drawing', generationKind: 'image' })]);
  await viewport.locator('[data-canvas-node-id="picker-image"]').click();
  const model = page.locator('[data-gen-dropdown-type="model"]:visible');
  await expect(model).toContainText('GPT Image 2');
  await page.keyboard.press('Control+,');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: /^绘画 / }).click();
  await settings.getByRole('button', { name: '手动添加', exact: true }).click();
  await settings.getByRole('textbox', { name: /模型 ID/ }).fill(modelId);
  await settings.getByRole('button', { name: '添加', exact: true }).click();
  await expect(settings.getByRole('article', { name: modelId, exact: true })).toBeVisible();
  await settings.getByRole('button', { name: '关闭', exact: true }).click();
  await model.click();
  const menu = page.getByRole('dialog').filter({ has: page.locator('[role="button"][title]') });
  await expect(menu.getByRole('button', { name: 'Comfly', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await modelRow(menu, modelId).click();
  await expect(model).toContainText('Seedream 5.5');
});

test('canvas blocks a retired saved route and offers supported Fal, Moark and Metaso image models', async ({ page }) => {
  const requests: Array<{ model: string }> = [];
  await page.route('**/api/generate/image', route => {
    requests.push(route.request().postDataJSON());
    return route.fulfill({ status: 400, json: { success: false, submissionRejected: true, error: '测试已接收生图请求' } });
  });
  await page.addInitScript(() => {
    localStorage.setItem('beike_api_providers_v2', JSON.stringify([
      { id: 'comfly_gateway', name: 'Comfly', baseUrl: 'https://ai.comfly.org', providerType: 'openai', apiKey: 'fixture-key' },
      { id: 'fal_official', name: 'Fal 直连', baseUrl: 'https://queue.fal.run', providerType: 'fal', apiKey: 'fixture-fal' },
      { id: 'minimax_official', name: 'MiniMax 官方', baseUrl: 'https://api.minimax.cn', providerType: 'openai', apiKey: 'fixture-h3' },
      { id: 'moark', name: '模力方舟', baseUrl: 'https://api.moark.com', providerType: 'openai', apiKey: 'fixture-moark' },
      { id: 'mita', name: '秘塔海螺 H3', baseUrl: 'https://metaso.cn', providerType: 'custom', apiKey: 'fixture-metaso' },
    ]));
    localStorage.setItem('beike_modality_models_v1_image', JSON.stringify([
      { id: 'comfly-qwen', modelId: 'qwen-image-3', name: 'Qwen Image 3', modality: 'image', channelId: 'comfly_gateway', isCustom: true },
      { id: 'comfly-gpt', modelId: 'gpt-image-2', name: 'GPT-Image-2', modality: 'image', channelId: 'comfly_gateway' },
      { id: 'fal-qwen', modelId: 'qwen-image-3', name: 'Qwen Image 3', modality: 'image', channelId: 'fal_official' },
      { id: 'fal-muse', modelId: 'muse-image', name: 'Muse Image', modality: 'image', channelId: 'fal_official' },
      { id: 'comfly-muse', modelId: 'muse-image', name: 'Muse Image', modality: 'image', channelId: 'comfly_gateway' },
      { id: 'official-h3', modelId: 'minimax-h3-image', name: 'MiniMax H3 Image', modality: 'image', channelId: 'minimax_official' },
      { id: 'moark-h3', modelId: 'minimax-h3-image', name: 'MiniMax H3 Image', modality: 'image', channelId: 'moark' },
      { id: 'metaso-h3-image', modelId: 'minimax-h3-image', name: 'MiniMax H3 Image', modality: 'image', channelId: 'mita' },
    ]));
  });
  const viewport = await openProject(page, [
    node('picker-image', 160, {
      type: 'drawing', generationKind: 'image', content: '一只猫',
      drawing: { model: 'comfly-qwen', quality: 'medium', aspect: '16:9', count: 1, references: [] },
    }),
  ]);
  await viewport.locator('[data-canvas-node-id="picker-image"]').click();
  const model = page.locator('[data-gen-dropdown-type="model"]:visible');
  await page.getByRole('button', { name: '开始绘图', exact: true }).click();
  const rejection = viewport.getByRole('alert');
  await expect(rejection).toBeVisible();
  expect(requests).toEqual([]);
  await expect(rejection).toContainText('此模型在所选线路不可用，请切换到支持它的渠道。');
  await expect(model).not.toContainText('GPT Image 2');
  await expect.poll(async () => (await readSavedCanvasProject(page))?.nodes[0]?.drawing?.model).toBe('comfly-qwen');
  await model.click();
  const menu = page.getByRole('dialog').filter({ has: page.locator('[role="button"][title]') });
  await menu.getByRole('button', { name: 'API', exact: true }).click();
  await expectRetiredModelsHidden(menu, ['qwen-image-3', 'muse-image']);
  await menu.getByRole('button', { name: 'Fal', exact: true }).click();
  await expectRetiredModelsHidden(menu, ['qwen-image-3']);
  await expect(modelRow(menu, 'muse-image')).toBeVisible();
  await expect(menu.getByRole('button', { name: 'MiniMax 官方', exact: true })).toHaveCount(0);
  await menu.getByRole('button', { name: 'API', exact: true }).click();
  await menu.getByRole('button', { name: '模力方舟', exact: true }).click();
  await modelRow(menu, 'minimax-h3-image').click();
  await expect(model).toContainText('MiniMax H3 Image');
  await model.click();
  await menu.getByRole('button', { name: '秘塔海螺 H3', exact: true }).click();
  await modelRow(menu, 'minimax-h3-image').click();
  const submission = page.waitForRequest(request => request.url().endsWith('/api/generate/image') && request.method() === 'POST', { timeout: 12_000 });
  await page.getByRole('button', { name: '开始绘图', exact: true }).click();
  const request = await submission;
  expect(request.postDataJSON()).toMatchObject({ model: 'minimax-h3-image' });
  expect(request.headers()).toMatchObject({ 'x-custom-base-url': 'https://metaso.cn', 'x-custom-api-key': 'fixture-metaso' });
});

test('restored canvas images show failures and let users delete unconfirmed nodes without reposting', async ({ page }) => {
  const requests: string[] = [];
  await page.route(url => url.pathname === '/api/generate/image', route => {
    requests.push(route.request().method());
    const key = new URL(route.request().url()).searchParams.get('taskKey');
    return route.fulfill({ json: key === 'rejected-fal' ? {
      status: 'FAILURE', success: true, recordId: 'rejected-receipt',
      failReason: 'No fal API key is available in the pool.',
    } : {
      status: 'QUERY_FAILED', success: false, recordId: `unknown-receipt-${key}`,
      submissionUnknown: true, retryable: false, error: '上游暂时未返回回执',
    } });
  });
  const viewport = await openProject(page, ['rejected-fal', 'unconfirmed-fal', 'unconfirmed-drawing'].map((key, index) => node(key, 160 + index * 300, {
    type: index === 1 ? 'image' : 'drawing', generationKind: 'image', status: 'generating', taskId: key,
    ...(key === 'unconfirmed-drawing' ? {
      width: 444, height: 250,
      drawing: { model: 'qwen-image-3', aspect: '16:9', quality: 'medium', count: 1, references: [] },
    } : {}),
    generationIntent: {
      id: key, mediaType: 'image', model: 'qwen-image-3', title: '生图回执', prompt: '一只猫',
      size: '1536x2048', quality: 'medium', status: 'IN_PROGRESS', progress: '15%', useReferenceImage: false,
    },
  })));
  const rejected = viewport.locator('[data-canvas-node-id="rejected-fal"]');
  const unconfirmed = viewport.locator('[data-canvas-node-id="unconfirmed-fal"]');
  const drawing = viewport.locator('[data-canvas-node-id="unconfirmed-drawing"]');
  await expect(rejected.getByRole('alert')).toContainText('Comfly 上游的 Fal 密钥池暂无可用密钥，任务未入队。');
  await expect(unconfirmed.getByRole('status')).toContainText('提交结果待确认');
  const drawingStatus = drawing.getByRole('status');
  await expect(drawingStatus).toContainText('提交结果待确认');
  expect(await drawingStatus.evaluate(status => {
    const preview = status.parentElement!;
    return { widthGap: preview.clientWidth - status.clientWidth, heightGap: preview.clientHeight - status.clientHeight };
  })).toEqual({ widthGap: 0, heightGap: 0 });
  await drawing.getByTestId('drawing-preview').click({ button: 'right' });
  const menu = page.getByRole('menu', { name: '节点右键菜单' });
  await expect(menu.getByRole('button', { name: '删除节点' })).toBeEnabled();
  await menu.getByRole('button', { name: '删除节点' }).click();
  await expect(drawing).toHaveCount(0);
  await unconfirmed.getByRole('status').click();
  await page.keyboard.press('Delete');
  await expect(unconfirmed).toHaveCount(0);
  await expect.poll(async () => (await readSavedCanvasProject(page))?.nodes.map(item => item.id)).toEqual(['rejected-fal']);
  const [receiptQuery] = await Promise.all([
    page.waitForRequest(request => {
      const url = new URL(request.url());
      return request.method() === 'GET' && url.pathname === '/api/generate/image'
        && url.searchParams.get('taskKey') === 'unconfirmed-drawing';
    }),
    page.reload(),
  ]);
  expect(receiptQuery.headers()['x-task-record-id']).toBe('unknown-receipt-unconfirmed-drawing');
  await expect(rejected.getByRole('alert')).toBeVisible();
  await expect(drawing).toHaveCount(0);
  await expect(unconfirmed).toHaveCount(0);
  expect(requests).toContain('GET');
  expect(requests).not.toContain('POST');
});

test('home project actions restore keyboard focus and all projects can import backups', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/?mode=canvas');
  const recent = page.getByRole('region', { name: '最近画布' });
  const openAll = recent.getByRole('button', { name: '全部画布', exact: true });
  expect((await openAll.boundingBox())!.height).toBeGreaterThanOrEqual(24);
  const menu = recent.getByRole('button', { name: '电商视频 · 新版的更多选项', exact: true });
  await menu.press('Enter');
  await expect(page.getByRole('menuitem', { name: '重命名' })).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(recent.getByRole('button', { name: '打开画布：电商视频 · 新版 副本' })).toBeVisible();
  await expect(menu).toBeFocused();
  await openAll.press('Enter');
  const assetCenter = page.getByRole('region', { name: '资产中心' });
  await expect(assetCenter.getByRole('region', { name: '全部画布项目' })).toBeVisible();
  await assetCenter.getByRole('button', { name: '导入与恢复项目', exact: true }).click();
  await expect(page.getByRole('dialog', { name: '导入与恢复画布项目' })).toBeVisible();
});

test('recovers an older ZIP from the project list and keeps its preview and the original project after refresh', async ({ page }) => {
  const original = { id: 'archive-original', title: '旧项目备份', createdAt: 1, updatedAt: 2,
    nodes: [node('原项目的笔记', 120, { content: '仍保留原稿' })] };
  await page.addInitScript(project => {
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [project] } }));
  }, original);
  const photo = await (await page.request.get('/app_logo.png')).body();
  const zip = new JSZip();
  zip.file('project.json', JSON.stringify({ ...original,
    nodes: [node('preview', 150, { type: 'preview', imageUrl: 'blob:obsolete-editor-cache' })],
    studioScene: { nodes: [{ id: 'preview', type: 'preview', nodeName: '备份里的预览', previewType: 'image',
      selectedPreviewImage: 'blob:old-preview', _selectedImageAssetId: 'preview-photo', x: 160, y: 210, width: 340, height: 240 }],
    connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 } },
  }));
  zip.file('manifest.json', JSON.stringify({ format: 'beike-canvas', version: 1, assets: {
    'preview-photo': { fileName: 'assets/0.bin', mimeType: 'image/png', size: photo.length },
  } }));
  zip.file('assets/0.bin', photo);
  const bytes = await zip.generateAsync({ type: 'nodebuffer' });

  await page.goto('/?mode=canvas');
  await page.getByRole('button', { name: '全部画布', exact: true }).click();
  await page.getByRole('button', { name: '导入与恢复项目', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '导入与恢复画布项目' });
  const picker = dialog.getByLabel('项目备份文件');
  await picker.setInputFiles({ name: '损坏.zip', mimeType: 'application/zip', buffer: Buffer.from('PK incomplete') });
  await dialog.getByRole('button', { name: '恢复为新项目' }).click();
  await expect(dialog.getByRole('alert')).toContainText('备份');
  await picker.setInputFiles({ name: '旧项目.zip', mimeType: 'application/zip', buffer: bytes });
  await dialog.getByRole('button', { name: '恢复为新项目' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('heading', { name: '旧项目备份 · 02' })).toBeVisible();
  const restoredId = await activeProjectId(page);
  expect(restoredId).toMatch(/^canvas-proj-/);
  expect(restoredId).not.toBe(original.id);
  const image = page.getByTestId('canvas-viewport').locator('[data-canvas-node-id="preview"] img').first();
  const expectImage = () => expect.poll(() => image.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBeGreaterThan(0);
  await expectImage();
  await page.reload();
  await expectImage();
  await page.getByRole('button', { name: '项目菜单', exact: true }).click();
  await page.getByRole('button', { name: '全部项目', exact: true }).click();
  await page.getByRole('button', { name: '打开画布：旧项目备份', exact: true }).click();
  await expect(page.getByTestId('canvas-viewport').locator('[data-canvas-node-id="原项目的笔记"]')).toBeVisible();
});

test('reuses the saved storyboard after importing a ZIP with the old source URL', async ({ page }) => {
  const originalUrl = '/storage/local/browser-test/source.mp4';
  const video = await readFile(join(process.env.BEIKE_BROWSER_DATA_DIR!, originalUrl));
  const picture = await (await page.request.get('/app_logo.png')).body();
  let comparisons = 0;
  await page.route('**' + originalUrl, route => {
    comparisons++;
    return route.fulfill({ body: video, contentType: 'video/mp4' });
  });

  const zip = new JSZip();
  const source = { id: 'clip-source', type: 'video-input', content: 'local-asset://packed-video', x: 120, y: 180, width: 240, height: 250 };
  const sheet = { id: 'saved-sheet', type: 'input-image', nodeName: '原有分镜', content: 'local-asset://saved-sheet-image', x: 440, y: 180, width: 220, height: 260,
    settings: { mediaType: 'image', beikeStoryboardSourceId: source.id, beikeStoryboardSourceKey: originalUrl,
      beikeStoryboardActive: true, beikeStoryboardFacesMasked: true, beikeStoryboardPageIndex: 0,
      beikeStoryboardFrameCount: 16, beikeStoryboardInterval: 0.5 } };
  const duplicate = { ...sheet, id: 'duplicate-sheet', nodeName: '重复分镜', y: 480,
    settings: { ...sheet.settings, beikeStoryboardSourceKey: 'asset:unavailable-video' } };
  zip.file('project.json', JSON.stringify({ id: 'legacy-storyboard', title: '旧版分镜备份', nodes: [], studioScene: {
    nodes: [source, sheet, duplicate, { id: 'clip-video', type: 'gen-video', x: 780, y: 180,
      settings: { beikeVideoWorkflow: 'depth-copy', beikeOriginalStoryboardScene: true, beikeStoryboardLabelsVersion: 1, beikeStoryboardPromptVersion: 1 } }],
    connections: [{ id: 'saved-connection', from: source.id, to: sheet.id }], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
  } }));
  zip.file('manifest.json', JSON.stringify({ format: 'beike-canvas', version: 1, assets: {
    'packed-video': { fileName: 'assets/0.bin', mimeType: 'video/mp4', size: video.length },
    'saved-sheet-image': { fileName: 'assets/1.bin', mimeType: 'image/png', size: picture.length },
  } }));
  zip.file('assets/0.bin', video);
  zip.file('assets/1.bin', picture);
  const bytes = await zip.generateAsync({ type: 'nodebuffer' });

  await page.goto('/?view=assets&tab=canvas');
  await page.getByRole('button', { name: '导入与恢复项目', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '导入与恢复画布项目' });
  await dialog.getByLabel('项目备份文件').setInputFiles({ name: '旧版分镜.zip', mimeType: 'application/zip', buffer: bytes });
  await dialog.getByRole('button', { name: '恢复为新项目' }).click();
  await expect(page.getByRole('heading', { name: '旧版分镜备份', exact: true })).toBeVisible();
  const storedSheet = async () => page.evaluate(async id => new Promise((resolve, reject) => {
    const request = indexedDB.open('beike-canvas-projects');
    request.onerror = () => reject(request.error);
    request.onsuccess = () => {
      const db = request.result;
      const query = db.transaction('projects').objectStore('projects').get(id!);
      query.onerror = () => { db.close(); reject(query.error); };
      query.onsuccess = () => {
        db.close();
        resolve(query.result?.studioScene?.nodes.filter((node: { settings?: { beikeStoryboardSourceId?: string } }) =>
          node.settings?.beikeStoryboardSourceId === 'clip-source'));
      };
    };
  }), await activeProjectId(page));
  const assertSheet = async () => {
    const viewport = page.getByTestId('canvas-viewport');
    await expect(viewport.locator('[data-canvas-node-id="clip-source"] video').first()).toHaveAttribute('src', /^blob:/);
    const image = viewport.locator('[data-canvas-node-id="saved-sheet"] img').first();
    await expect.poll(() => image.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBeGreaterThan(0);
    expect(await storedSheet()).toEqual([
      expect.objectContaining({ id: sheet.id, content: sheet.content, settings: expect.objectContaining({
        beikeStoryboardActive: true, beikeStoryboardSourceKey: 'asset:packed-video',
      }) }),
      expect.objectContaining({ id: duplicate.id, content: duplicate.content, settings: expect.objectContaining({
        beikeStoryboardActive: false, beikeStoryboardSourceKey: 'asset:unavailable-video',
      }) }),
    ]);
  };
  await assertSheet();
  await page.reload();
  await assertSheet();
  expect(comparisons).toBe(1);
});

test('round-trips an older native project from the editor and navigates back to the original', async ({ page }) => {
  const photo = await (await page.request.get('/app_logo.png')).body();
  const source = `data:image/png;base64,${photo.toString('base64')}`;
  const viewport = await openProject(page, [
    node('照片', 150, { type: 'image', imageUrl: source }),
    node('笔记', 465, { content: '旧项目的文字', referenceNodeIds: ['照片'] }),
  ], [{ id: 'saved-edge', sourceNodeId: '照片', targetNodeId: '笔记' }]);
  await expect(viewport.locator('[data-canvas-node-id]')).toHaveCount(2);
  const before = await activeProjectId(page);
  const tools = page.getByRole('button', { name: '更多工具', exact: true });
  await tools.click();
  await page.getByRole('button', { name: '导出项目', exact: true }).click();
  const exported = page.getByRole('dialog', { name: '导出画布项目' });
  const [backup] = await Promise.all([
    page.waitForEvent('download'),
    exported.getByRole('button', { name: '导出项目', exact: true }).click(),
  ]);
  await expect(exported.getByRole('status')).toContainText('已发起');
  await exported.getByRole('button', { name: '关闭' }).click();
  await tools.click();
  await page.getByRole('button', { name: '导入与恢复项目', exact: true }).click();
  const restore = page.getByRole('dialog', { name: '导入与恢复画布项目' });
  await restore.getByLabel('项目备份文件').setInputFiles((await backup.path())!);
  await restore.getByRole('button', { name: '恢复为新项目' }).click();
  await expect(page.getByRole('heading', { name: '画布复测 · 02' })).toBeVisible();
  await expect(viewport.getByRole('button', { name: '选择连线 照片 → 笔记', exact: true })).toHaveCount(1);
  const image = viewport.locator('[data-canvas-node-id="照片"] img').first();
  await expect.poll(() => image.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBeGreaterThan(0);
  const restored = await activeProjectId(page);
  expect(restored).toMatch(/^canvas-proj-/);
  expect(restored).not.toBe(before);
  await page.goBack();
  await expect(page.getByRole('heading', { name: '画布复测', exact: true })).toBeVisible();
  await expect.poll(() => activeProjectId(page)).toBe(before);
});

test('shows a restored blank backup in the project list after leaving the editor', async ({ page }) => {
  await page.goto('/?mode=canvas');
  await page.getByRole('button', { name: '全部画布', exact: true }).click();
  await page.getByRole('button', { name: '导入与恢复项目', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '导入与恢复画布项目' });
  const blank = { id: 'blank', title: '未命名项目', nodes: [], draft: true, createdAt: 1, updatedAt: 1 };
  await dialog.getByLabel('项目备份文件').setInputFiles({
    name: '空白项目.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(blank)),
  });
  await dialog.getByRole('button', { name: '恢复为新项目' }).click();
  await expect(page.getByRole('heading', { name: '未命名项目', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '项目菜单', exact: true }).click();
  await page.getByRole('button', { name: '全部项目', exact: true }).click();
  await page.reload();
  await expect(page.getByRole('button', { name: '打开画布：未命名项目', exact: true })).toBeVisible();
});

test('opening an old short film and its copy displays saved media without polling retired jobs', async ({ page }) => {
  const scene = { nodes: [], connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 } };
  const project: CanvasProject = {
    id: 'legacy-sales-copy', title: '旧版短片项目', createdAt: 1, updatedAt: Date.now(), nodes: [], studioScene: {
      ...scene, view: { ...scene.view, y: -1280 },
      nodes: [{ id: 'brief', type: 'text-node', x: 120, y: 1800, settings: { text: '旧版商品信息' } }],
    },
    nativeCommerce: { kind: 'sales', version: 1, legacyScene: {
      ...scene, nodes: [{ id: 'legacy-video', type: 'gen-video', isGenerating: true }],
    } },
    sales: { draftId: 'legacy-sales-copy', draft: { productionPlan: {
      generatedVideoUrl: '/storage/local/browser-test/source.mp4',
      pendingVoiceTask: { taskId: 'sales_media_voice' },
      pendingMixTask: { taskId: 'sales_media_mix' },
    } } },
  };
  await page.addInitScript(saved => {
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [saved] } }));
  }, project);
  await page.goto('/?mode=canvas');
  await page.getByRole('button', { name: '全部画布', exact: true }).click();
  const all = page.getByRole('region', { name: '全部画布项目' });
  await all.getByRole('button', { name: '旧版短片项目的更多选项', exact: true }).click();
  await all.getByRole('menuitem', { name: '复制' }).click();
  await all.getByRole('button', { name: '打开画布：旧版短片项目 副本', exact: true }).click();
  await expect(page.getByTestId('canvas-viewport').getByText('生成原片', { exact: true })).toBeVisible();
  await page.goto('/?view=canvas&project=legacy-sales-copy');
  await expect(page.getByTestId('canvas-viewport').getByText('生成原片', { exact: true })).toBeVisible();
  await expect(page.getByTestId('canvas-viewport').getByText('合成成片', { exact: true })).toHaveCount(0);
});

test('opening and closing an existing canvas preserves its stored revision and modification time', async ({ page }) => {
  const viewport = await openProject(page, [node('原有文本', 140)]);
  const read = () => page.evaluate(() => new Promise<{ revision: string; updatedAt: number }>((resolve, reject) => {
    const request = indexedDB.open('beike-canvas-projects');
    request.onerror = () => reject(request.error);
    request.onsuccess = () => {
      const db = request.result;
      const transaction = db.transaction(['meta', 'projects']);
      const manifest = transaction.objectStore('meta').get('beike_canvas_projects_store');
      const project = transaction.objectStore('projects').get('canvas-editor-regression');
      transaction.onerror = () => { db.close(); reject(transaction.error); };
      transaction.oncomplete = () => {
        db.close();
        resolve({ revision: manifest.result?.revisions?.['canvas-editor-regression'] || '', updatedAt: project.result?.updatedAt });
      };
    };
  }));
  await expect(viewport.locator('[data-canvas-node-id]')).toHaveCount(1);
  await expect.poll(async () => (await read()).revision).toBeTruthy();
  const original = await read();
  await page.reload();
  await expect(viewport.locator('[data-canvas-node-id]')).toHaveCount(1);
  await page.getByRole('button', { name: '项目菜单', exact: true }).click();
  await page.getByRole('button', { name: '返回主页' }).click();
  await expect(viewport).toBeHidden();
  expect(await read()).toEqual(original);
});

test('leaving for all projects unmounts the editor and releases local media before reopening', async ({ page }) => {
  const bytes = await (await page.request.get('/app_logo.png')).body();
  const viewport = await openProject(page, [], [], {
    nodes: [{ id: 'local-photo', type: 'input-image', content: `data:image/png;base64,${bytes.toString('base64')}`,
      x: 160, y: 220, width: 240, height: 240 }],
    connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
  });
  const image = viewport.locator('[data-canvas-node-id="local-photo"] img');
  await expect(image).toHaveAttribute('src', /^blob:/);
  const source = (await image.getAttribute('src'))!;

  await page.getByRole('button', { name: '项目菜单', exact: true }).click();
  await page.getByRole('button', { name: '全部项目', exact: true }).click();
  const card = page.getByRole('button', { name: '打开画布：画布复测', exact: true });
  await expect(card).toBeVisible();
  await expect(viewport).toHaveCount(0);
  expect(await page.evaluate(url => fetch(url).then(() => true, () => false), source)).toBe(false);

  await card.click({ position: { x: 24, y: 20 } });
  await expect(image).toHaveAttribute('src', /^blob:/);
  await expect.poll(() => image.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBeGreaterThan(0);
});

test('shares a bounded preview across canvas sessions and keeps the original JPEG available in the editor', async ({ page }) => {
  await page.goto('/app_logo.png');
  const original = await page.evaluate(async () => {
    const canvas = document.createElement('canvas');
    canvas.width = 2400;
    canvas.height = 1600;
    const context = canvas.getContext('2d')!;
    context.fillStyle = '#eb783d';
    context.fillRect(0, 0, canvas.width, canvas.height);
    return canvas.toDataURL('image/jpeg');
  });
  const viewport = await openProject(page, [], [], {
    nodes: ['input-image', 'gen-image'].map((type, index) => ({
      id: 'jpeg-' + index, type, content: original, x: 140 + index * 370, y: 220, width: 260, height: 180,
      ...(index ? { settings: { generationVersions: [0, 1, 2].map(version => ({
        id: 'version-' + version, mediaType: 'image', content: original,
      })), activeGenerationVersionIndex: 2 } } : {}),
    })),
    connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
  });
  const input = viewport.locator('[data-canvas-node-id="jpeg-0"]');
  const generated = viewport.locator('[data-canvas-node-id="jpeg-1"]');
  const image = input.locator('img').first();
  await expect.poll(() => image.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBe(1536);
  const preview = (await image.getAttribute('src'))!;
  await expect(generated.getByAltText('绘图结果')).toHaveAttribute('src', preview);
  const fan = generated.getByRole('group', { name: '生成结果', exact: true });
  await expect(fan).toHaveCount(0);
  await generated.getByAltText('绘图结果').click();
  await expect.poll(() => fan.locator('img').evaluateAll(images =>
    images.map(image => image.getAttribute('src')))).toEqual([preview, preview, preview]);
  await expect(input.getByText('2400 × 1600', { exact: true })).toBeVisible();
  const generatedPreview = generated.getByTestId('drawing-preview');
  await expect(generatedPreview.getByRole('button', { name: '预览绘图结果' })).toHaveCount(0);
  await generated.getByAltText('绘图结果').click();
  await generated.getByRole('button', { name: '预览素材', exact: true }).click();
  const originalImage = page.getByRole('dialog').locator('img').first();
  await expect.poll(() => originalImage.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBe(2400);
  const originalUrl = await originalImage.getAttribute('src');
  expect(originalUrl).toMatch(/^blob:/);
  await page.keyboard.press('Escape');

  await page.getByRole('button', { name: '生成历史', exact: true }).click();
  const history = page.getByRole('complementary', { name: '生成历史' });
  const historyImage = history.getByRole('button', { name: '放大预览图片', exact: true }).first().locator('img');
  await expect(historyImage).toHaveAttribute('src', preview);
  await history.getByRole('button', { name: '关闭生成历史' }).click();

  await page.getByRole('button', { name: '项目菜单', exact: true }).click();
  await page.getByRole('button', { name: '全部项目', exact: true }).click();
  await expect(viewport).toHaveCount(0);
  await expect.poll(() => page.evaluate(url => fetch(url).then(() => true, () => false), originalUrl!)).toBe(false);
  await page.getByRole('button', { name: '打开画布：画布复测', exact: true }).click();
  await expect(image).toHaveAttribute('src', preview);
});

test('closing both canvas video previews detaches their playback sources', async ({ page }) => {
  const source = '/storage/local/browser-test/source.mp4';
  const viewport = await openProject(page, [], [], {
    nodes: [{ id: 'video-result', type: 'gen-video', content: source, x: 140, y: 220, width: 350, height: 220,
      settings: { generationVersions: [{ id: 'version', mediaType: 'video', content: source }], activeGenerationVersionIndex: 0 } }],
    connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
  });
  const videoCard = viewport.locator('[data-canvas-node-id="video-result"] video');
  await videoCard.dispatchEvent('dblclick');
  const canvasPreview = page.getByRole('dialog', { name: '素材全屏预览' });
  const historyPreview = page.getByRole('dialog', { name: '生成结果预览' });
  const closeAndCheck = async (dialog: typeof canvasPreview) => {
    const video = await dialog.locator('video').elementHandle();
    if (!video) throw new Error('Missing preview video');
    await video.evaluate(async (element: HTMLVideoElement) => { element.muted = true; await element.play(); });
    await dialog.getByRole('button', { name: '关闭预览' }).click();
    await expect(dialog).toHaveCount(0);
    expect(await video.getAttribute('src')).toBeNull();
    expect(await video.evaluate((element: HTMLVideoElement) => element.paused)).toBe(true);
    await video.dispose();
  };
  await closeAndCheck(canvasPreview);
  await expect(videoCard).toHaveAttribute('src', source);
  await page.getByRole('button', { name: '生成历史', exact: true }).click();
  await page.getByRole('button', { name: '放大预览视频', exact: true }).click();
  await closeAndCheck(historyPreview);
});

test('switching generation history filters stops audio without restarting it when the result reappears', async ({ page }) => {
  const source = '/storage/local/browser-test/source.mp4';
  await openProject(page, [], [], {
    nodes: [{ id: 'audio-result', type: 'gen-speech', nodeName: '版本切换音频', content: source,
      x: 140, y: 220, width: 320, height: 160,
      settings: { generationVersions: [{ id: 'version', mediaType: 'audio', content: source }], activeGenerationVersionIndex: 0 } }],
    connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
  });
  await page.getByRole('button', { name: '生成历史', exact: true }).click();
  const history = page.getByRole('complementary', { name: '生成历史' });
  const play = history.getByRole('button', { name: '播放音频', exact: true });
  await play.click();
  const player = await history.locator('audio').elementHandle();
  expect(player).not.toBeNull();
  await history.getByRole('button', { name: '图片', exact: true }).click();
  await expect(history.locator('audio')).toHaveCount(0);
  expect(await player!.getAttribute('src')).toBeNull();
  await player!.dispose();
  await history.getByRole('button', { name: '全部', exact: true }).click();
  await expect(play).toBeVisible();
  await play.click();
  const search = history.getByRole('searchbox', { name: '搜索历史' });
  await search.fill('没有匹配的结果');
  await expect(history.locator('audio')).toHaveCount(0);
  await search.clear();
  await expect(play).toBeVisible();
});

test('generated videos switch from a static poster fan and keep a single player', async ({ page }) => {
  await configureModalityModels(page, [{ modality: 'video', models: [
    { id: 'current-video', modality: 'video', modelId: 'doubao-seedance-2.5', name: 'Seedance 2.5', isCustom: true },
    { id: 'old-video', modality: 'video', modelId: 'veo3.1-fast', name: 'Veo 3.1 Fast', isCustom: true },
  ] }]);
  const source = '/storage/local/browser-test/source.mp4';
  const viewport = await openProject(page, [], [], {
    nodes: [{ id: 'video-versions', type: 'gen-video', content: source + '?v=4', x: 840, y: 200, width: 350, height: 220,
      settings: { model: 'beike:video:current-video', beikeVideoModelOverride: 'beike:video:current-video', beikeCompilerSource: 'compiler',
        generationVersions: [0, 1, 2, 3, 4].map(index => ({ id: 'version-' + index, mediaType: 'video', content: source + '?v=' + index,
          recipe: { settings: { model: index === 1 ? 'beike:video:veo3.1-fast' : 'beike:video:current-video' } } })),
        activeGenerationVersionIndex: 4 } },
    { id: 'compiler', type: 'text-node', x: 220, y: 460, width: 150, height: 120,
      settings: { beikePromptCompiler: true, model: 'beike:video:current-video' } }],
    connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
  });
  const node = viewport.locator('[data-canvas-node-id="video-versions"]');
  const main = node.getByTestId('drawing-preview').locator('video');
  const fan = node.getByRole('group', { name: '生成结果', exact: true });
  await expect(fan).toHaveCount(0);
  await expect.poll(() => main.evaluate((video: HTMLVideoElement) => video.videoWidth)).toBe(768);
  await main.click({ position: { x: 60, y: 65 } });
  const model = page.getByRole('button', { name: '视频模型', exact: true });
  await expect(model).toContainText(/Seedance\s*2\.5/i);
  const cards = fan.getByRole('button');
  const scroller = fan.locator('.canvas-drawing-result-fan');
  await expect(cards).toHaveText(['01', '02', '03', '04']);
  for (const card of await cards.all()) {
    await card.scrollIntoViewIfNeeded();
    await expect.poll(() => card.locator('img').evaluate((image: HTMLImageElement) => image.naturalWidth)).toBeGreaterThan(0);
  }
  const preview = node.getByTestId('drawing-preview');
  const size = await preview.evaluate(element => [element.offsetWidth, element.offsetHeight]);
  const geometry = await cards.evaluateAll(elements => elements.map(card => {
    const { left, right, top, height } = card.getBoundingClientRect();
    return { left, right, centerY: top + height / 2, size: [card.offsetWidth, card.offsetHeight] };
  }));
  expect(geometry.map(card => card.size)).toEqual(Array.from({ length: 4 }, () => size));
  for (let index = 1; index < geometry.length; index++) {
    expect(geometry[index - 1].left - geometry[index].right).toBeGreaterThan(0);
    expect(geometry[index].centerY).toBeGreaterThan(geometry[index - 1].centerY);
  }
  const fanBounds = (await scroller.boundingBox())!;
  const viewportBounds = (await viewport.boundingBox())!;
  expect(fanBounds.x).toBeGreaterThanOrEqual(viewportBounds.x);
  expect(fanBounds.x + fanBounds.width).toBeLessThanOrEqual(viewportBounds.x + viewportBounds.width);
  const previewBounds = (await preview.boundingBox())!;
  expect(fanBounds.x + fanBounds.width).toBeLessThan(previewBounds.x);
  expect(Math.abs(geometry[0].centerY - (previewBounds.y + previewBounds.height / 2))).toBeLessThan(8);
  expect(geometry.at(-1)!.centerY - geometry[0].centerY).toBeGreaterThan(40);
  await expect.poll(() => scroller.evaluate(element => element.scrollLeft)).toBeLessThan(0);
  const world = viewport.locator('[data-native-canvas-world]');
  const transform = await world.evaluate((element: HTMLElement) => element.style.transform);
  await scroller.hover();
  await page.mouse.wheel(0, -3000);
  await expect.poll(() => scroller.evaluate(element => Math.abs(element.scrollLeft))).toBeLessThanOrEqual(1);
  await expect(cards.first()).toBeInViewport({ ratio: .95 });
  expect(await world.evaluate((element: HTMLElement) => element.style.transform)).toBe(transform);
  await expect(node.locator('video')).toHaveCount(1);
  await expect(node.getByRole('button', { name: '上一个版本' })).toHaveCount(0);
  const second = fan.getByRole('button', { name: '版本 2', exact: true });
  await second.click();
  await expect(cards).toHaveText(['01', '03', '04', '05']);
  await expect(main).toHaveAttribute('src', source + '?v=1');
  await expect(main).toHaveAttribute('controls', '');
  await expect(model).toContainText(/Veo\s*3\.1/i);
  await expect.poll(async () => (await readSavedCanvasProject(page))?.nodes[0]?.activeRunIndex).toBe(1);
  await expect.poll(async () => (await readSavedCanvasProject(page))?.studioScene?.nodes[0]?.settings?.beikeVideoModelOverride)
    .toBe('beike:video:veo3.1-fast');
  await viewport.click({ position: { x: 105, y: viewportBounds.height - 40 } });
  await expect(fan).toHaveCount(0);
  await expect(node.locator('video')).toHaveCount(1);
  await expect(main).toHaveAttribute('src', source + '?v=1');
  await page.reload();
  await expect(main).toHaveAttribute('src', source + '?v=1');
  await main.click({ position: { x: 60, y: 65 } });
  await expect(model).toContainText(/Veo\s*3\.1/i);
  await expect(cards).toHaveText(['01', '03', '04', '05']);
  await fan.getByRole('button', { name: '版本 5', exact: true }).press('Enter');
  await expect(main).toHaveAttribute('src', source + '?v=4');
  await expect(cards).toHaveText(['01', '02', '03', '04']);
  await expect(fan.getByRole('button', { name: '版本 4', exact: true })).toBeFocused();

  await page.setViewportSize({ width: 2200, height: 780 });
  const left = fan.locator('[data-fan-side="left"]');
  const right = fan.locator('[data-fan-side="right"]');
  await expect(left.getByRole('button')).toHaveText(['02', '01']);
  await expect(right.getByRole('button')).toHaveText(['03', '04']);
  const center = (await preview.boundingBox())!;
  for (const side of [left, right]) {
    const children = side.getByRole('button');
    const first = (await children.first().boundingBox())!;
    const second = (await children.last().boundingBox())!;
    const gap = side === left ? center.x - (first.x + first.width) : first.x - (center.x + center.width);
    expect(gap).toBeGreaterThan(0);
    expect(Math.abs(first.y + first.height / 2 - (center.y + center.height / 2))).toBeLessThan(8);
    expect(second.y + second.height / 2).toBeGreaterThan(first.y + first.height / 2);
    const between = side === left ? first.x - (second.x + second.width) : second.x - (first.x + first.width);
    expect(between).toBeGreaterThan(0);
  }
  await expect(node.locator('video')).toHaveCount(1);
  await right.getByRole('button', { name: '版本 3', exact: true }).click({ button: 'right' });
  await page.getByRole('button', { name: '从节点移除显示' }).click();
  await expect(left.getByRole('button')).toHaveText(['01']);
  await expect(right.getByRole('button')).toHaveText(['02', '03']);
  await expect(main).toHaveAttribute('src', source + '?v=4');
  await expect.poll(async () => (await readSavedCanvasProject(page))?.nodes[0]?.runs?.map(run => run.id))
    .toEqual(['version-0', 'version-1', 'version-3', 'version-4']);
});

test('drawing result model switches the next request and leaves missing historical routes unavailable', async ({ page }) => {
  await configureModalityModels(page, [{ modality: 'image', models: [
    { id: 'new-image', modelId: retainedImage, name: '当前绘图模型', modality: 'image', isCustom: true },
    { id: 'old-image', modelId: 'gemini-3.1-flash-image', name: '已下架绘图模型', modality: 'image', isCustom: true },
    { id: 'prior-image', modelId: retainedHistoryImage, name: '原绘图模型', modality: 'image', isCustom: true },
  ] }]);
  const image = (version: number) => '/app_logo.png?result=' + version;
  const draft = await openProject(page, [node('model-result', 250, {
    type: 'drawing', generationKind: 'image', status: 'success', imageUrl: image(3), content: '绘制一张风景照片',
    drawing: { model: 'new-image', quality: 'medium', aspect: '1:1', count: 1, references: [] },
    runs: [
      { id: 'missing', model: 'retired-drawing-model', modelRouteKey: 'retired-route', imageUrl: image(1), status: 'success', createdAt: 1 },
      { id: 'old', model: 'gemini-3.1-flash-image', modelRouteKey: 'old-image', imageUrl: image(2), status: 'success', createdAt: 2 },
      { id: 'prior', model: retainedHistoryImage, modelRouteKey: 'prior-image', imageUrl: image(4), status: 'success', createdAt: 3 },
      { id: 'new', model: retainedImage, modelRouteKey: 'new-image', imageUrl: image(3), status: 'success', createdAt: 4 },
    ],
    activeRunIndex: 3,
  })]);
  const card = draft.locator('[data-canvas-node-id="model-result"]');
  await card.getByTestId('drawing-preview').click();
  const model = page.getByRole('button', { name: '绘图模型', exact: true });
  const generate = page.getByRole('button', { name: '开始绘图', exact: true });
  const fan = card.getByRole('group', { name: '生成结果', exact: true });
  await fan.getByRole('button', { name: '版本 1', exact: true }).click();
  await expect(model).toContainText('Retired Drawing Model');
  let requests = 0;
  await page.route('**/api/generate/image', route => {
    requests++;
    return route.fulfill({ status: 400, json: { success: false, submissionRejected: true, error: '测试已接收生图请求' } });
  });
  await generate.click();
  await expect(card.getByRole('alert')).toContainText('请先配置并选择可用的模型');
  expect(requests).toBe(0);
  await fan.getByRole('button', { name: '版本 2', exact: true }).click();
  await expect(model).toContainText('Nano Banana 2');
  await expect(card.getByRole('img', { name: '绘图结果' })).toHaveAttribute('src', /result=2/);
  await generate.click();
  await expect(card.getByRole('alert')).toContainText('请先配置并选择可用的模型');
  expect(requests).toBe(0);

  await fan.getByRole('button', { name: '版本 3', exact: true }).click();
  await expect(model).toContainText('Sunburst');
  const [submission] = await Promise.all([
    page.waitForRequest(request => request.url().endsWith('/api/generate/image') && request.method() === 'POST', { timeout: 12_000 }),
    generate.click(),
  ]);
  expect(submission.postDataJSON()).toMatchObject({ model: retainedHistoryImage });
});

test('generated images switch the original run from the fan and preserve result actions', async ({ page }) => {
  const image = (index: number) => '/app_logo.png?v=' + index;
  const viewport = await openProject(page, [], [], {
    nodes: [{ id: 'image-versions', type: 'gen-image', content: image(4), x: 240, y: 150, width: 250, height: 250,
      beikeLastTaskId: 'version-4', settings: { generationVersions: [0, 1, 2, 3, 4].map(index => ({
        id: 'version-' + index, mediaType: 'image', content: index === 0 ? '' : image(index),
      })), activeGenerationVersionIndex: 4 } }],
    connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
  });
  const node = viewport.locator('[data-canvas-node-id="image-versions"]');
  const main = node.getByAltText('绘图结果');
  const fan = node.getByRole('group', { name: '生成结果', exact: true });
  await main.click();
  await expect(fan.getByRole('button')).toHaveCount(4);
  await expect(fan.locator('img')).toHaveCount(4);
  await expect(fan.getByRole('button')).toHaveText(['01', '02', '03', '04']);
  await expect(node.getByRole('button', { name: '下一个版本' })).toHaveCount(0);
  const first = fan.getByRole('button', { name: '版本 1', exact: true });
  await first.click();
  await expect(first).toHaveAttribute('aria-pressed', 'true');
  await expect(main).toHaveAttribute('src', image(1));
  await fan.getByRole('button', { name: '版本 3', exact: true }).click({ button: 'right' });
  await expect(page.getByRole('button', { name: '另存为画布节点' })).toBeVisible();
  await page.getByRole('button', { name: '从节点移除显示' }).click();
  await expect(fan.getByRole('button')).toHaveCount(3);
  await expect(main).toHaveAttribute('src', image(1));
  await expect.poll(async () => {
    const project = await readSavedCanvasProject(page);
    return (project?.studioScene?.nodes[0]?.settings?.generationVersions as { id: string }[] | undefined)?.map(run => run.id);
  }).toEqual(['version-0', 'version-1', 'version-2', 'version-4']);
  await fan.getByRole('button', { name: '版本 2', exact: true }).click({ button: 'right' });
  await page.getByRole('button', { name: '另存为画布节点' }).click();
  await expect(viewport.locator('[data-node-kind="image"] img')).toHaveAttribute('src', image(2));
});

test('a grouped drawing opens the fan only for the clicked group member', async ({ page }) => {
  const image = '/app_logo.png';
  const viewport = await openProject(page, [node('first', 180, { type: 'drawing', groupId: 'pair' }), node('second', 760, {
    type: 'drawing', groupId: 'pair',
  })].map(item => ({
    ...item, generationKind: 'image', status: 'success', imageUrl: image,
    runs: [0, 1].map(index => ({ id: `run-${index}`, imageUrl: image, status: 'success', createdAt: index })),
  })));
  const first = viewport.locator('[data-canvas-node-id="first"]');
  const second = viewport.locator('[data-canvas-node-id="second"]');
  const fan = (card: Locator) => card.getByRole('group', { name: '生成结果', exact: true });
  await first.getByTestId('drawing-preview').click();
  await expect(first).toHaveAttribute('data-node-multi-selected', '');
  await expect(second).toHaveAttribute('data-node-multi-selected', '');
  await expect(fan(first)).toBeVisible();
  await expect(fan(second)).toHaveCount(0);
  await second.getByTestId('drawing-preview').click();
  await expect(fan(first)).toHaveCount(0);
  await expect(fan(second)).toBeVisible();
});

test('a missing local file leaves other cached canvas media usable', async ({ page }) => {
  const id = 'mixed-cache';
  await page.route('**/canvas-cache-fixture', route => route.fulfill({ contentType: 'text/html', body: '<!doctype html>' }));
  await page.goto('/canvas-cache-fixture');
  await page.evaluate(async projectId => {
    const blob = await (await fetch('/app_logo.png')).blob();
    await new Promise<void>((resolve, reject) => {
      const request = indexedDB.open(`beike.studio.${projectId}.QiaodoumayiAssetCache`, 1);
      request.onupgradeneeded = () => { request.result.createObjectStore('assets'); };
      request.onerror = () => reject(request.error);
      request.onsuccess = () => {
        const db = request.result;
        const transaction = db.transaction('assets', 'readwrite');
        transaction.objectStore('assets').put({ blob }, 'kept');
        transaction.oncomplete = () => { db.close(); resolve(); };
        transaction.onerror = () => { db.close(); reject(transaction.error); };
      };
    });
    const nodes = ['kept', 'missing'].map((id, index) => ({
      id, type: 'input-image', nodeName: id === 'kept' ? '可用文件' : '缺失文件',
      content: 'local-asset://' + id, x: 160 + index * 360, y: 230, width: 250, height: 250,
    }));
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [{
      id: projectId, title: '素材恢复测试', createdAt: 1, updatedAt: 1, nodes: [],
      studioScene: { nodes, connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 } },
    }] } }));
  }, id);
  await page.goto('/?view=canvas&project=' + id);
  const viewport = page.getByTestId('canvas-viewport');
  const image = viewport.locator('[data-canvas-node-id="kept"] img');
  await expect(image).toHaveAttribute('src', /^blob:/);
  await expect.poll(() => image.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBeGreaterThan(0);
  await expect(viewport.locator('[data-canvas-node-id="missing"]').getByRole('button', { name: '重新选择文件' })).toBeVisible();
});

test('reconnects a grouped line by keyboard and restores its endpoints and group with undo', async ({ page }) => {
  const original = { id: 'saved-line', from: 'a', to: 'c', fromGroupId: 'group', fromGroupNodeIds: ['a', 'b'] };
  const viewport = await openProject(page, [], [], {
    nodes: ['a', 'b', 'c', 'd'].map((id, index) => ({ id, type: 'text-node', nodeName: id,
      x: 120 + (index > 1 ? 360 : 0), y: 150 + (index % 2) * 220, width: 210, height: 140 })),
    connections: [original], groups: [{ id: 'group', nodeIds: ['a', 'b'] }],
    textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
  });
  const line = (from: string, to: string) => viewport.getByRole('button', { name: `选择连线 ${from} → ${to}`, exact: true });
  const read = async () => (await readSavedCanvasProject(page))?.studioScene?.connections;

  await line('b', 'c').press('Enter');
  const reconnect = viewport.getByRole('button', { name: '重连连线', exact: true });
  await expect(reconnect).toBeFocused();
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: '重连连线' });
  await expect(dialog.getByLabel('起点')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(reconnect).toBeFocused();
  await page.keyboard.press('Enter');
  await dialog.getByLabel('终点').selectOption('b');
  await dialog.getByRole('button', { name: '确认重连' }).click();
  await expect(dialog.getByRole('alert')).toContainText('自身');
  await dialog.getByLabel('终点').selectOption('d');
  await dialog.getByRole('button', { name: '确认重连' }).click();
  await expect(dialog).toBeHidden();
  await expect(line('b', 'd')).toBeFocused();
  await expect(line('a', 'c')).toHaveCount(0);
  const changed = { id: original.id, from: 'b', to: 'd' };
  await expect.poll(read).toEqual([changed]);

  await page.keyboard.press('Control+z');
  await expect(line('a', 'c')).toHaveCount(1);
  await expect(line('b', 'c')).toHaveCount(1);
  await expect.poll(read).toEqual([original]);
  await page.keyboard.press('Control+Shift+z');
  await expect.poll(read).toEqual([changed]);
  await page.reload();
  await expect(line('b', 'd')).toHaveCount(1);
  await expect(line('b', 'c')).toHaveCount(0);
});

test('disconnects one member of a grouped reference without restoring it on reload', async ({ page }) => {
  const viewport = await openProject(page, [], [], {
    nodes: ['a', 'b', 'c'].map((id, index) => ({ id, type: 'text-node', nodeName: id,
      x: 120 + (index === 2 ? 410 : 0), y: 150 + index * 100, width: 180, height: 90 })),
    connections: [{ id: 'grouped', from: 'a', to: 'c', fromGroupId: 'group' }],
    groups: [{ id: 'group', nodeIds: ['a', 'b'] }], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
  });
  const first = viewport.getByRole('button', { name: '选择连线 a → c', exact: true });
  const second = viewport.getByRole('button', { name: '选择连线 b → c', exact: true });
  const readConnections = async () => (await readSavedCanvasProject(page))?.studioScene?.connections;
  await second.press('Enter');
  await page.keyboard.press('Delete');
  await expect(second).toHaveCount(0);
  await expect(first).toHaveCount(1);
  const remaining = [{ id: 'grouped', from: 'a', to: 'c' }];
  await expect.poll(readConnections).toEqual(remaining);
  await page.keyboard.press('Control+z');
  await expect(second).toHaveCount(1);
  await page.keyboard.press('Control+Shift+z');
  await expect(second).toHaveCount(0);
  await viewport.focus();
  await page.keyboard.press('Control+s');
  await expect.poll(readConnections).toEqual(remaining);
  await page.reload();
  await expect(first).toHaveCount(1);
  await expect(second).toHaveCount(0);
});

test('opening a canvas keeps keyboard access without an entry outline', async ({ page }) => {
  const viewport = await openProject(page, []);
  await expect(viewport).toBeFocused();
  await expect(viewport).toHaveCSS('outline-width', '0px');
  await page.keyboard.press('Enter');
  const palette = page.getByRole('dialog', { name: '添加节点' });
  await expect(palette).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(viewport).toBeFocused();
  await expect(viewport).toHaveCSS('outline-width', '2px');
});

test('blank editor opens the node palette from the keyboard and supports Space on controls', async ({ page }) => {
  const viewport = await startBlank(page);
  await expect(page.getByRole('status', { name: '画布加载中' })).toBeHidden();
  await expect(viewport).toBeFocused();
  await viewport.press('Enter');
  const palette = page.getByRole('dialog', { name: '添加节点' });
  await expect(palette).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(viewport.getByRole('textbox', { name: '文本内容' })).toBeVisible();
  const add = page.getByRole('button', { name: '添加节点', exact: true });
  await add.press('Space');
  await expect(palette).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(add).toBeFocused();
  await page.getByRole('button', { name: '缩放 100%' }).press('Space');
  await expect(page.getByRole('group', { name: '缩放调节' })).toBeVisible();
});

test('batch selection keeps distant mixed media unmounted while still copying every selected node', async ({ page }) => {
  await page.addInitScript(() => {
    let mountedOutsideViewport = false;
    const observer = new MutationObserver(records => {
      for (const record of records) {
        for (const added of record.addedNodes) {
          if (added instanceof Element && (added.matches('[data-canvas-node-id="mixed-95"]') ||
            added.querySelector('[data-canvas-node-id="mixed-95"]'))) mountedOutsideViewport = true;
        }
      }
    });
    observer.observe(document, { childList: true, subtree: true });
    Object.defineProperty(window, 'mountedOutsideCanvasViewport', { get: () => mountedOutsideViewport });
  });
  const nodes = Array.from({ length: 96 }, (_, index) => {
    const kind = (['image', 'video', 'audio'] as const)[index % 3];
    const generated = index % 6 >= 3;
    const url = kind === 'image' ? '/app_logo.png' : `/storage/local/browser-test/${kind === 'video' ? 'source.mp4' : 'clip.wav'}`;
    return { id: `mixed-${index}`, type: generated ? (kind === 'audio' ? 'gen-speech' : `gen-${kind}`) : 'input-image',
      x: 120 + (index % 8) * 320, y: 180 + Math.floor(index / 8) * 330, width: 220, height: 165,
      content: url, settings: { mediaType: kind } };
  });
  const viewport = await openProject(page, [], [], { nodes, connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 } });
  const remote = viewport.locator('[data-canvas-node-id="mixed-95"]');
  await expect(viewport.locator('[data-canvas-node-id="mixed-0"] img')).toBeVisible();
  expect(await page.evaluate(() => Reflect.get(window, 'mountedOutsideCanvasViewport'))).toBe(false);
  await viewport.focus();
  await page.keyboard.press('Control+a');
  const toolbar = viewport.getByRole('toolbar', { name: '多选操作' });
  await expect(toolbar).toContainText('96 个');
  await expect(remote).toHaveCount(0);
  await page.keyboard.press('Control+d');
  await expect(toolbar).toContainText('96 个');
  await expect(viewport.getByText('节点 · 副本', { exact: true }).first()).toBeVisible();
  const readCount = () => page.evaluate(() => new Promise<number>((resolve, reject) => {
    const request = indexedDB.open('beike-canvas-projects');
    request.onerror = () => reject(request.error);
    request.onsuccess = () => {
      const db = request.result;
      const query = db.transaction('projects').objectStore('projects').get('canvas-editor-regression');
      query.onerror = () => { db.close(); reject(query.error); };
      query.onsuccess = () => { db.close(); resolve(query.result?.studioScene?.nodes.length || 0); };
    };
  }));
  await expect.poll(readCount).toBe(192);
  await page.reload();
  await expect(viewport.locator('[data-canvas-node-id="mixed-0"] img')).toBeVisible();
  await expect.poll(readCount).toBe(192);
});

test('keeps a cached speech version selected and playable after refresh', async ({ page }) => {
  const id = 'speech-version-cache';
  await page.route('**/speech-fixture', route => route.fulfill({ contentType: 'text/html', body: '<!doctype html>' }));
  await page.goto('/speech-fixture');
  await page.evaluate(async projectId => {
    // PCM WAV with 800 silent samples at 8 kHz.
    const wav = new Uint8Array(1644);
    const view = new DataView(wav.buffer);
    for (const [offset, text] of [[0, 'RIFF'], [8, 'WAVEfmt '], [36, 'data']] as const) {
      wav.set(new TextEncoder().encode(text), offset);
    }
    view.setUint32(4, wav.length - 8, true);
    view.setUint32(16, 16, true);
    view.setUint16(20, 1, true);
    view.setUint16(22, 1, true);
    view.setUint32(24, 8000, true);
    view.setUint32(28, 16000, true);
    view.setUint16(32, 2, true);
    view.setUint16(34, 16, true);
    view.setUint32(40, wav.length - 44, true);
    const blob = new Blob([wav], { type: 'audio/wav' });
    await new Promise<void>((resolve, reject) => {
      const request = indexedDB.open(`beike.studio.${projectId}.QiaodoumayiAssetCache`, 1);
      request.onupgradeneeded = () => { request.result.createObjectStore('assets'); };
      request.onerror = () => reject(request.error);
      request.onsuccess = () => {
        const db = request.result;
        const transaction = db.transaction('assets', 'readwrite');
        for (const version of ['old', 'new']) transaction.objectStore('assets').put({ blob }, version);
        transaction.oncomplete = () => { db.close(); resolve(); };
        transaction.onerror = () => { db.close(); reject(transaction.error); };
      };
    });
    const versions = ['old', 'new'].map(id => ({ id, mediaType: 'audio', content: `local-asset://${id}` }));
    const studioScene = { nodes: [{ id: 'speech', type: 'gen-speech', nodeName: '历史配音', content: versions[1].content,
      x: 180, y: 230, width: 300, height: 180, settings: { generationVersions: versions, activeGenerationVersionIndex: 1 } }],
      connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 } };
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [{
      id: projectId, title: '配音历史复测', nodes: [], createdAt: 1, updatedAt: 1, studioScene,
    }] } }));
  }, id);
  await page.goto('/?view=canvas&project=' + id);
  const speech = page.getByTestId('canvas-viewport').locator('[data-canvas-node-id="speech"]');
  await speech.click();
  const audio = speech.locator('audio').first();
  await expect(audio).toHaveAttribute('src', /^blob:/);
  await expect(audio).toHaveAttribute('preload', 'none');
  const latest = await audio.getAttribute('src');
  await speech.getByRole('button', { name: '下一个版本' }).click();
  await expect(audio).toHaveAttribute('src', /^blob:/);
  await expect(audio).not.toHaveAttribute('src', latest!);
  const storedAudio = () => page.evaluate(projectId => new Promise<string>((resolve, reject) => {
    const request = indexedDB.open('beike-canvas-projects');
    request.onerror = () => reject(request.error);
    request.onsuccess = () => {
      const db = request.result;
      const query = db.transaction('projects').objectStore('projects').get(projectId);
      query.onerror = () => { db.close(); reject(query.error); };
      query.onsuccess = () => { db.close(); resolve(query.result?.studioScene?.nodes[0]?.content); };
    };
  }), id);
  await expect.poll(storedAudio).toBe('local-asset://old');
  const viewport = page.getByTestId('canvas-viewport');
  await viewport.focus();
  await page.keyboard.press('Control+z');
  await expect.poll(storedAudio).toBe('local-asset://new');
  await expect(speech.getByRole('button', { name: '上一个版本' })).toBeDisabled();
  await page.keyboard.press('Control+Shift+z');
  await expect.poll(storedAudio).toBe('local-asset://old');
  await page.reload();
  await speech.click();
  await expect(audio).toHaveAttribute('src', /^blob:/);
  await expect(speech.getByRole('button', { name: '下一个版本' })).toBeDisabled();
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => fetch(element.src).then(response => response.blob()).then(blob => blob.size))).toBe(1644);
  await speech.getByRole('button', { name: '播放音频' }).click();
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.duration)).toBeCloseTo(0.1);
});

test('releases media players on batch deletion and remounts playable sources on undo', async ({ page }) => {
  const nodes: NonNullable<CanvasProject['studioScene']>['nodes'] = [
    { id: 'clip', type: 'input-image', content: '/storage/local/browser-test/source.mp4', settings: { mediaType: 'video' } },
    { id: 'generated', type: 'gen-video', content: '/storage/local/browser-test/source.mp4' },
    { id: 'voice', type: 'gen-speech', content: '/storage/local/browser-test/source.mp4' },
  ].map((item, index) => ({ ...item, x: 120 + index * 340, y: 220, width: 240, height: 180 }));
  const viewport = await openProject(page, [], [], { nodes, connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 } });
  const media = viewport.locator('[data-canvas-node-id] video, [data-canvas-node-id] audio');
  await expect(media).toHaveCount(3);
  const handles = await media.elementHandles();
  await viewport.focus();
  await page.keyboard.press('Control+a');
  await page.keyboard.press('Delete');
  await expect(media).toHaveCount(0);
  expect(await Promise.all(handles.map(handle => handle.getAttribute('src')))).toEqual([null, null, null]);
  await Promise.all(handles.map(handle => handle.dispose()));
  await viewport.focus();
  await page.keyboard.press('Control+z');
  await expect(media).toHaveCount(3);
  await expect.poll(() => media.evaluateAll(elements => elements.every(element => Boolean(element.getAttribute('src'))))).toBe(true);
  await viewport.locator('[data-canvas-node-id="voice"]').getByRole('button', { name: '播放音频' }).click();
  await expect.poll(() => media.evaluateAll(elements => elements.every(element => (element as HTMLMediaElement).readyState >= 1))).toBe(true);
});

test('drawing controls stay within a short landscape viewport', async ({ page }) => {
  await page.setViewportSize({ width: 812, height: 375 });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  const viewport = await startBlank(page);
  await viewport.dblclick({ position: { x: 415, y: 155 } });
  await page.getByTestId('canvas-context-menu-item-image-generation').click();
  const panel = page.getByLabel('绘图编辑面板', { exact: true });
  await expect(panel.getByRole('button', { name: '开始绘图' })).toBeInViewport({ ratio: 1 });
  await expect(panel.getByRole('button', { name: '绘图模型' })).toBeInViewport({ ratio: 1 });
});

test('multi-selection uses one toolbar and group colors persist with undo support', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('beike_theme', 'dark'));
  const image = { type: 'image', imageUrl: '/app_logo.png', mediaUpload: true } as const;
  const viewport = await openProject(page, [node('左图', 190, image), node('右图', 460, { ...image, y: 280 })]);
  const cards = viewport.locator('[data-canvas-node-id]');
  const selection = viewport.locator('[data-canvas-selection-frame]');
  const toolbar = viewport.getByRole('toolbar', { name: '多选操作' });
  await cards.first().click();
  await expect(cards.first().getByRole('toolbar', { name: '素材操作' })).toBeVisible();
  await viewport.focus();
  await page.keyboard.press('Control+a');
  await expect(viewport.locator('[data-input-image-toolbar]')).toHaveCount(0);
  await expect(selection).toHaveCSS('border-top-style', 'dashed');
  await expect(toolbar.getByText('已选 2 个')).toBeVisible();
  const arrange = toolbar.getByRole('button', { name: '排列', exact: true });
  await arrange.click();
  await toolbar.getByRole('button', { name: '顶对齐' }).click();
  await expect.poll(async () => {
    const [first, last] = await Promise.all([cards.first().boundingBox(), cards.last().boundingBox()]);
    return first && last ? first.y - last.y : null;
  }).toBe(0);

  await toolbar.getByRole('button', { name: '成组', exact: true }).click();
  const frame = viewport.locator('[data-canvas-group-frame]');
  await expect(selection).toHaveCount(0);
  await expect(frame).toHaveAttribute('data-active', 'true');
  await expect(frame).toHaveCSS('border-top-style', 'solid');
  const setColor = toolbar.getByRole('button', { name: '编组颜色' });
  const palette = toolbar.getByRole('group', { name: '编组颜色' });
  await setColor.click();
  await expect(palette).toBeInViewport({ ratio: 1 });
  await expect(palette.getByRole('button', { name: '默认灰色' })).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('Escape');
  await expect(setColor).toBeFocused();
  await expect(frame).toHaveAttribute('data-active', 'true');
  await setColor.click();
  await palette.getByRole('button', { name: '蓝色' }).click();
  await expect(frame).toHaveCSS('--canvas-group-accent', '#568cef');
  await page.keyboard.press('Control+z');
  await expect(frame).toHaveCSS('--canvas-group-accent', '');
  await page.keyboard.press('Control+Shift+z');
  await expect(frame).toHaveCSS('--canvas-group-accent', '#568cef');

  await viewport.focus();
  await page.keyboard.press('Control+s');
  await expect.poll(async () => (await readSavedCanvasProject(page))?.nodes.find(node => node.id === '左图')?.groupColor).toBe('#568cef');
  await page.reload();
  await expect(frame).toHaveCSS('--canvas-group-accent', '#568cef');
  await frame.locator('[data-group-label]').click();
  await toolbar.getByRole('button', { name: '解除组', exact: true }).click();
  await expect(frame).toHaveCount(0);
  await expect(selection).toBeVisible();
});

test('the group toolbar stays at the top near the canvas edge when expanded or stacked', async ({ page }) => {
  const group = { groupId: 'edge-group', y: 164 };
  const viewport = await openProject(page, [node('left', 280, group), node('right', 580, group)]);
  const frame = viewport.locator('[data-canvas-group-frame="edge-group"]');
  const toolbar = viewport.getByRole('toolbar', { name: '多选操作' });
  const expectToolbarAtTop = async () => {
    await expect(toolbar).toBeInViewport({ ratio: 1 });
    await expect.poll(async () => {
      const [toolbarBox, frameBox] = await Promise.all([toolbar.boundingBox(), frame.boundingBox()]);
      return toolbarBox && frameBox && toolbarBox.y < frameBox.y;
    }).toBe(true);
  };

  await frame.locator('[data-group-label]').click();
  await expectToolbarAtTop();
  await frame.getByRole('button', { name: '堆叠收起' }).click();
  await expect(frame.getByRole('button', { name: '展开堆叠' })).toBeVisible();
  await expectToolbarAtTop();

  const canvasBox = (await viewport.boundingBox())!;
  const panX = canvasBox.x + canvasBox.width * 0.8;
  await page.mouse.move(panX, canvasBox.y + 440);
  await page.mouse.down({ button: 'middle' });
  await page.mouse.move(panX, canvasBox.y + 60, { steps: 8 });
  await page.mouse.up({ button: 'middle' });
  await expect(toolbar).toBeHidden();
});

test('a canvas group shares one input and one output across its members', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  const image = { type: 'image', imageUrl: '/app_logo.png', mediaUpload: true } as const;
  const viewport = await openProject(page, [
    node('source', 100, image),
    node('member-a', 450, { ...image, groupId: 'shared', y: 185 }),
    node('member-b', 510, { ...image, groupId: 'shared', y: 365 }),
    node('target', 850),
  ]);
  const ports = viewport.locator('[data-port-group="shared"]');
  const input = ports.and(viewport.locator('[data-port-direction="input"]'));
  const output = ports.and(viewport.locator('[data-port-direction="output"]'));
  const frame = viewport.locator('[data-canvas-group-frame="shared"]');
  const memberPorts = viewport.locator('[data-port-node^="member-"]');
  await frame.locator('[data-group-label]').click();
  await expect(ports).toHaveCount(2);
  await expect(ports.first()).toHaveCSS('opacity', '1');
  await expect(ports.last()).toHaveCSS('opacity', '1');
  await expect(memberPorts).toHaveCount(0);
  const [frameBox, inputBox, outputBox] = await Promise.all([frame.boundingBox(), input.boundingBox(), output.boundingBox()]);
  expect(inputBox!.x + inputBox!.width / 2).toBeLessThan(frameBox!.x);
  expect(outputBox!.x + outputBox!.width / 2).toBeGreaterThan(frameBox!.x + frameBox!.width);
  expect(inputBox!.y + inputBox!.height / 2).toBeCloseTo(frameBox!.y + frameBox!.height / 2, 0);

  await output.click();
  await expect(page.locator('[data-connection-drop-menu]')).toBeVisible();
  await page.keyboard.press('Escape');
  await input.focus();
  await input.press('Enter');
  await expect(page.locator('[data-connection-drop-menu]')).toBeVisible();
  await page.keyboard.press('Escape');

  const drag = async (from: Locator, to: Locator) => {
    const [start, end] = await Promise.all([from.boundingBox(), to.boundingBox()]);
    await page.mouse.move(start!.x + start!.width / 2, start!.y + start!.height / 2);
    await page.mouse.down();
    await page.mouse.move(end!.x + end!.width / 2, end!.y + end!.height / 2, { steps: 8 });
    await page.mouse.up();
  };
  const sourceOutput = viewport.locator('[data-port-node="source"].connector-right');
  const targetInput = viewport.locator('[data-port-node="target"].connector-left');
  const edges = viewport.locator('path[data-connection-edge]');
  await drag(sourceOutput, input);
  await expect(edges.and(viewport.locator('[data-from="source"][data-to^="member-"]'))).toHaveCount(2);
  await drag(targetInput, output);
  await expect(edges.and(viewport.locator('[data-from^="member-"][data-to="target"]'))).toHaveCount(2);
  await viewport.focus();
  await page.keyboard.press('Control+z');
  await expect(edges).toHaveCount(2);
  await drag(output, targetInput);
  await expect(edges).toHaveCount(4);

  await viewport.getByRole('button', { name: '堆叠收起' }).click();
  await expect(ports).toHaveCount(2);
  await expect(memberPorts).toHaveCount(0);
  await viewport.getByRole('button', { name: '展开堆叠' }).click();
  await frame.locator('[data-group-label]').click();
  await viewport.getByRole('button', { name: '解除组', exact: true }).click();
  await expect(ports).toHaveCount(0);
  await expect(memberPorts).toHaveCount(4);
  await expect(edges).toHaveCount(4);
});

test('a grouped video keeps its first and last frame slots', async ({ page }) => {
  const viewport = await openProject(page, [
    node('image', 180, { type: 'image', imageUrl: '/app_logo.png', mediaUpload: true }),
    node('video', 490, {
      type: 'drawing', generationKind: 'video', groupId: 'mixed',
      drawing: { model: 'veo3.1-fast', aspect: '16:9', quality: '720P', count: 1,
        references: [], audio: true, optimizePrompt: false, refMode: 'first_last_frame' },
    }),
    node('note', 810, { groupId: 'mixed' }),
  ]);
  await viewport.locator('[data-group-label]').click();
  await expect(viewport.locator('[data-port-group="mixed"]')).toHaveCount(2);
  await expect(viewport.locator('[data-port-node="video"].connector')).toHaveCount(0);
  const first = viewport.locator('[data-frame-slot="first"]');
  await expect(first).toBeVisible();
  await expect(viewport.locator('[data-frame-slot="last"]')).toBeVisible();
  await first.getByRole('button', { name: '选择首帧图片', exact: true }).click();
  await expect(page.getByRole('dialog', { name: '选择首帧图片' })).toBeVisible();
});

test('stacking and deleting a group are independently reversible', async ({ page }) => {
  const nodes = [node('起点', 160, { groupId: 'group' }), node('终点', 475, { groupId: 'group', referenceNodeIds: ['起点'] })];
  const viewport = await openProject(page, nodes, [{ id: 'link', sourceNodeId: '起点', targetNodeId: '终点' }]);
  const cards = viewport.locator('[data-canvas-node-id]');
  const links = viewport.locator('path[data-connection-edge]');
  await expect(cards).toHaveCount(2);
  await viewport.getByRole('button', { name: '堆叠收起' }).click();
  await expect(cards).toHaveCount(1);
  await expect(links).toHaveCount(0);
  await page.keyboard.press('Control+z');
  await expect(cards).toHaveCount(2);
  await expect(links).toHaveCount(1);
  await viewport.getByRole('button', { name: '堆叠收起' }).click();
  await viewport.getByRole('button', { name: '展开堆叠' }).click();
  await expect(links).toHaveCount(1);
  await viewport.focus();
  await page.keyboard.press('Control+a');
  await page.keyboard.press('Delete');
  await expect(cards).toHaveCount(0);
  await page.keyboard.press('Control+z');
  await expect(cards).toHaveCount(2);
  await expect(links).toHaveCount(1);
});

test('saved and library videos use their intrinsic proportions in canvas cards', async ({ page }) => {
  const portrait = '/storage/local/browser-test/source.mp4';
  const landscape = '/storage/local/browser-test/timeline.mp4';
  const viewport = await openProject(page, [
    node('saved', 180, { type: 'video', videoUrl: portrait, width: 300, height: 250, resultWidth: 768, resultHeight: 1366 }),
    node('library', 550, { type: 'file' }),
    node('image', 860, { type: 'image', imageUrl: '/app_logo.png', width: 200, height: 160 }),
  ]);
  const saved = viewport.locator('[data-canvas-node-id="saved"]');
  const library = viewport.locator('[data-canvas-node-id="library"]');
  const image = viewport.locator('[data-canvas-node-id="image"] img');
  const videoSize = (card: Locator) => card.locator('video').evaluate(video => {
    const box = video.getBoundingClientRect();
    return { width: video.videoWidth, height: video.videoHeight, ratio: box.width / box.height };
  });
  await expect(image).toBeVisible();
  await expect.poll(() => image.evaluate(element => {
    const box = element.getBoundingClientRect();
    return Math.abs(box.width / box.height - element.naturalWidth / element.naturalHeight);
  })).toBeLessThan(0.005);
  await expect.poll(() => videoSize(saved)).toEqual({ width: 768, height: 1366, ratio: expect.closeTo(768 / 1366, 2) });
  const savedWidth = (await saved.locator('video').boundingBox())!.width;
  await saved.locator('video').click();
  await saved.getByRole('button', { name: '调整素材大小', exact: true }).press('ArrowRight');
  await expect.poll(async () => (await saved.locator('video').boundingBox())!.width).toBeGreaterThan(savedWidth);
  await expect.poll(() => videoSize(saved)).toEqual({ width: 768, height: 1366, ratio: expect.closeTo(768 / 1366, 2) });

  for (const [url, width, height] of [[landscape, 160, 90], [portrait, 768, 1366]] as const) {
    const dataTransfer = await page.evaluateHandle(url => {
      const transfer = new DataTransfer();
      transfer.setData('application/x-beike-library-media', JSON.stringify({ kind: 'video', url }));
      return transfer;
    }, url);
    await library.locator('[data-upload-node]').dispatchEvent('drop', { dataTransfer });
    await dataTransfer.dispose();
    await expect.poll(() => videoSize(library)).toEqual({ width, height, ratio: expect.closeTo(width / height, 2) });
  }
});

test('undo restores the original file after replacement', async ({ page }) => {
  const old = '/storage/local/browser-test/undo-old.png';
  const next = '/storage/local/browser-test/undo-new.png';
  await page.route('**/storage/local/browser-test/undo-*.png', route => route.fulfill({ path: 'src/client/public/app_logo.png' }));
  await page.route('**/api/assets/storage/upload', route => route.fulfill({ json: { success: true, url: next } }));
  const viewport = await openProject(page, [node('原图', 250, { type: 'image', mediaUpload: true, imageUrl: old, width: 200, height: 200 })]);
  const card = viewport.locator('[data-canvas-node-id]');
  const image = card.locator('.canvas-media-surface img');
  await expect(image).toHaveAttribute('src', old);
  await card.getByLabel('选择素材文件').setInputFiles('src/client/public/app_logo.png');
  await expect(image).toHaveAttribute('src', next);
  await viewport.focus();
  await page.keyboard.press('Control+z');
  await expect(image).toHaveAttribute('src', old);
  await expect(image).toHaveAttribute('alt', '原图');
});

test('a generated image resizes from its visible corner and keeps its size on reload', async ({ page }) => {
  const viewport = await openProject(page, [node('已出图', 200, {
    type: 'drawing', generationKind: 'image', status: 'success', imageUrl: '/app_logo.png',
    width: 444, height: 250, resultWidth: 512, resultHeight: 512,
  })]);
  const card = viewport.locator('[data-canvas-node-id="已出图"]');
  const preview = card.getByTestId('drawing-preview');
  await expect(preview.locator('img')).toBeVisible();
  await preview.click();
  const handle = card.getByRole('button', { name: '调整素材大小', exact: true });
  const panel = page.locator('[data-canvas-node-editor]');
  await expect(panel).toBeVisible();
  await expect(handle).toBeVisible();
  const before = (await preview.boundingBox())!;
  const corner = (await handle.boundingBox())!;
  const x = corner.x + corner.width / 2;
  const y = corner.y + corner.height / 2;
  expect(Math.abs(x - before.x - before.width)).toBeLessThan(2);
  expect(Math.abs(y - before.y - before.height)).toBeLessThan(2);
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + 150, y + 150 * before.height / before.width, { steps: 8 });
  await page.mouse.up();
  const after = (await preview.boundingBox())!;
  expect(after.width - before.width).toBeCloseTo(150, 0);
  expect(after.width / after.height).toBeCloseTo(before.width / before.height, 2);
  expect(after.x).toBeCloseTo(before.x, 0);
  expect(after.y).toBeCloseTo(before.y, 0);
  await expect(panel).toHaveCount(0);
  await handle.hover();
  const enlargedCorner = (await handle.boundingBox())!;
  const enlargedX = enlargedCorner.x + enlargedCorner.width / 2;
  const enlargedY = enlargedCorner.y + enlargedCorner.height / 2;
  await page.mouse.move(enlargedX, enlargedY);
  await page.mouse.down();
  await page.mouse.move(enlargedX - 40, enlargedY - 40, { steps: 4 });
  await page.mouse.up();
  const finalSize = (await preview.boundingBox())!;
  expect(finalSize.width).toBeCloseTo(after.width - 40, 0);
  expect(finalSize.height).toBeCloseTo(after.height - 40, 0);
  await expect.poll(() => page.evaluate(() => new Promise<number>((resolve, reject) => {
    const request = indexedDB.open('beike-canvas-projects');
    request.onerror = () => reject(request.error);
    request.onsuccess = () => {
      const db = request.result;
      const project = db.transaction('projects').objectStore('projects').get('canvas-editor-regression');
      project.onerror = () => { db.close(); reject(project.error); };
      project.onsuccess = () => { db.close(); resolve(Number(project.result?.nodes?.[0]?.width)); };
    };
  }))).toBeCloseTo(finalSize.width, 0);
  await preview.click();
  await expect(panel).toBeVisible();
  await page.reload();
  await expect(preview.locator('img')).toBeVisible();
  const reloaded = (await preview.boundingBox())!;
  expect(reloaded.width).toBeCloseTo(finalSize.width, 0);
  expect(reloaded.height).toBeCloseTo(finalSize.height, 0);
});

test('a generated video with multiple results resizes from its visible corner and keeps its size on reload', async ({ page }) => {
  const source = '/storage/local/browser-test/source.mp4';
  const viewport = await openProject(page, [], [], {
    nodes: [{ id: 'video-result', type: 'gen-video', content: source, x: 220, y: 160, width: 400, height: 250,
      settings: { generationVersions: [0, 1].map(index => ({ id: `version-${index}`, mediaType: 'video', content: `${source}?v=${index}` })),
        activeGenerationVersionIndex: 0 } }],
    connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 },
  });
  const card = viewport.locator('[data-canvas-node-id="video-result"]');
  const preview = card.getByTestId('drawing-preview');
  const player = preview.locator('video');
  await expect.poll(() => player.evaluate((video: HTMLVideoElement) => video.videoWidth)).toBe(768);
  await player.click({ position: { x: 40, y: 60 } });
  await expect(card).toHaveAttribute('data-node-selected', 'true');
  const handle = card.getByRole('button', { name: '调整素材大小', exact: true });
  const panel = page.locator('[data-canvas-node-editor]');
  await expect(panel).toBeVisible();
  await handle.hover();

  const before = (await preview.boundingBox())!;
  const corner = (await handle.boundingBox())!;
  const x = corner.x + corner.width / 2;
  const y = corner.y + corner.height / 2;
  expect(x).toBeCloseTo(before.x + before.width, 0);
  expect(y).toBeCloseTo(before.y + before.height, 0);
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + 64, y + 64 * before.height / before.width, { steps: 8 });
  await page.mouse.up();

  const after = (await preview.boundingBox())!;
  expect(after.width - before.width).toBeCloseTo(64, 0);
  expect(after.width / after.height).toBeCloseTo(before.width / before.height, 2);
  expect(after.x).toBeCloseTo(before.x, 0);
  expect(after.y).toBeCloseTo(before.y, 0);
  await expect(panel).toHaveCount(0);
  await expect(player).toHaveAttribute('controls', '');
  await expect.poll(async () => (await readSavedCanvasProject(page))?.nodes[0]?.width).toBeCloseTo(after.width, 0);
  await page.reload();
  await expect.poll(() => player.evaluate((video: HTMLVideoElement) => video.videoWidth)).toBe(768);
  const reloaded = (await preview.boundingBox())!;
  expect(reloaded.width).toBeCloseTo(after.width, 0);
  expect(reloaded.height).toBeCloseTo(after.height, 0);
});

test('a dragged square crop produces a square PNG', async ({ page }) => {
  const viewport = await openProject(page, [node('原图', 200, { type: 'image', imageUrl: '/app_logo.png', width: 320, height: 320 })]);
  const card = viewport.locator('[data-canvas-node-id]').first();
  await card.locator('.canvas-media-surface').click();
  await card.getByRole('button', { name: '框选裁剪区域' }).click();
  const tools = card.locator('[data-inline-crop-toolbar]');
  await tools.getByRole('button', { name: '原图比例' }).click();
  await tools.getByRole('button', { name: '1:1', exact: true }).click();
  const handle = card.locator('[data-inline-crop-overlay] .cursor-ew-resize').last();
  const { x, y, width, height } = (await handle.boundingBox())!;
  await page.mouse.move(x + width / 2, y + height / 2);
  await page.mouse.down();
  await page.mouse.move(x + width / 2 - 65, y + height / 2, { steps: 6 });
  await page.mouse.up();
  await tools.getByRole('button', { name: '确认', exact: true }).click();
  const image = viewport.getByRole('img', { name: '裁剪', exact: true });
  await expect.poll(() => image.evaluate((element: HTMLImageElement) => element.naturalWidth > 0 &&
    element.naturalWidth === element.naturalHeight && element.naturalWidth < 512)).toBe(true);
});

test('motion control input ports are independently reachable by pointer', async ({ page }) => {
  const viewport = await openProject(page, [node('动作迁移', 580, {
    type: 'drawing', generationKind: 'video', studioSubType: 'motion-control', width: 330, height: 260,
  })]);
  const ports = viewport.getByRole('button', { name: /连接至 动作迁移 的/ });
  await expect(ports).toHaveCount(3);
  await expect(page.getByRole('status', { name: '画布加载中' })).toBeHidden();
  const boxes = await ports.evaluateAll(elements => elements.map(element => {
    const rect = element.getBoundingClientRect();
    const hit = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
    return { y: rect.y, reachable: Boolean(hit && element.contains(hit)) };
  }));
  expect(new Set(boxes.map(box => box.y)).size).toBe(3);
  expect(boxes.every(box => box.reachable)).toBe(true);
});

const approvedDisplayChoices = [
  { modality: 'chat', modelId: 'openai/gpt-6.1-sol', label: 'GPT-6.1 Sol',
    nodeFields: { studioSubType: 'table-editor-node', width: 460, height: 250 } },
  { modality: 'image', modelId: 'doubao-seedream-5-0-pro-260628', label: 'Seedream 5.0 Pro',
    nodeFields: { type: 'drawing', generationKind: 'image' } },
  { modality: 'video', modelId: 'veo-3.1-fast', label: 'Veo 3.1 Fast',
    nodeFields: { type: 'drawing', generationKind: 'video' } },
  { modality: 'voice', modelId: 'speech-2.8-hd', label: 'MiniMax Speech 2.8 HD',
    nodeFields: { type: 'audio' } },
] as const;

for (const { modality, modelId, label, nodeFields } of approvedDisplayChoices) {
  test(`canvas shows the approved ${modality} model display name`, async ({ page }) => {
    const stored = { id: `old-${modality}`, name: '历史配置名', modelId, modality, isCustom: true, isDefault: true };
    await configureModalityModels(page, [{ modality, models: [stored] }]);
    const viewport = await openProject(page, [node('display-model', 240, nodeFields)]);
    const card = viewport.locator('[data-canvas-node-id="display-model"]');
    await card.click({ position: { x: 12, y: 12 }, timeout: 6000 });
    const selector = modality === 'voice' ? '[data-audio-model-trigger="true"]' : '[data-gen-dropdown-type="model"]';
    const trigger = page.locator(`${selector}:visible`).filter({ hasText: label });
    await expect(trigger).toBeVisible();
    await trigger.click();
    const modelMenu = modality === 'voice'
      ? page.getByRole('menu').filter({ hasText: label })
      : page.getByRole('dialog').filter({ has: page.getByText(label, { exact: true }) });
    const labelOption = modelMenu.getByText(label, { exact: true }).first();
    await expect(labelOption).toBeVisible();
    await labelOption.click();
    await expect(trigger).toBeVisible();

    const configured = await page.evaluate(kind => JSON.parse(localStorage.getItem(`beike_modality_models_v1_${kind}`) || '[]')[0], modality);
    expect(configured).toEqual(expect.objectContaining({ ...stored, channelId: 'fixture-provider' }));
  });
}

test('photography guidance persists on a drawing node and reaches the image request', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('beike_theme', 'dark'));
  await configureModalityModels(page, [{ modality: 'image', models: [
    { id: 'photo-image', modelId: 'gpt-image-2.6-flare', name: '绘图测试线路', modality: 'image', isCustom: true },
  ] }]);
  await page.route('**/api/generate/image', route => route.fulfill({
    status: 400, json: { success: false, submissionRejected: true, error: '绘图请求测试完成' },
  }));
  const prompt = '沿着玻璃窗拍摄一台白色相机。';
  const viewport = await openProject(page, [node('photo-image', 350, {
    type: 'drawing', generationKind: 'image', content: prompt, y: 96, width: 430, height: 250,
    drawing: { model: 'photo-image', quality: 'medium', aspect: '16:9', count: 1, references: [], cinemaConfig: { cameraId: 'arri-alexa-35' } },
  })]);
  const selectNode = () => viewport.locator('[data-canvas-node-id="photo-image"]').getByTestId('drawing-preview').click();
  await selectNode();
  const toolbar = page.getByRole('group', { name: '摄影指导', exact: true });
  const toggle = page.getByRole('button', { name: '影视指导', exact: true });
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(toolbar).toHaveCount(0);
  const panel = page.getByLabel('绘图编辑面板', { exact: true });
  const composer = panel.locator('.canvas-generation-composer');
  const panelBackground = await panel.evaluate(element => getComputedStyle(element).backgroundColor);
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await page.mouse.move(4, 4);
  await expect(toggle).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await expect(panel).toHaveCSS('background-color', panelBackground);
  await expect(composer).toHaveCSS('border-top-color', 'rgba(0, 0, 0, 0)');
  const control = (id: string) => toolbar.locator(`[data-photography-control="${id}"]`);
  const dialog = () => page.locator('dialog.canvas-photography-dialog');
  const apply = () => dialog().getByRole('button', { name: '应用到节点', exact: true }).click();
  const choose = (name: string) => dialog().getByRole('button', { name, exact: true }).click();

  await expect(control('style').locator('img')).toBeVisible();
  await expect(control('palette').locator('.canvas-photography-swatches span')).toHaveCount(4);
  await expect(control('composition').locator('.canvas-photography-guide path')).toBeVisible();
  await expect(control('style')).toHaveCSS('border-top-width', '0px');
  await expect(control('style')).toHaveCSS('color', 'rgb(180, 180, 185)');
  const stylePreview = control('style').locator('.canvas-photography-trigger-preview');
  await expect(stylePreview).toHaveCSS('filter', 'grayscale(1)');
  const controlBackground = await control('style').evaluate(element => getComputedStyle(element).backgroundColor);

  await control('style').click();
  await expect(dialog()).toHaveAccessibleName('风格库');
  const category = dialog().getByRole('combobox', { name: '风格类别' });
  await category.selectOption('animation');
  await expect(dialog().locator('[data-photography-preset]')).toHaveCount(5);
  await expect(dialog().getByRole('button', { name: '纸雕定格', exact: true })).toBeVisible();
  await category.selectOption('artDesign');
  await expect(dialog().locator('[data-photography-preset]')).toHaveCount(6);
  await expect(dialog().getByRole('button', { name: '浮世绘木刻', exact: true })).toBeVisible();
  await category.selectOption('liveAction');
  await expect(dialog().locator('[data-photography-preset]')).toHaveCount(11);
  await expect(dialog().getByRole('button', { name: '黑色电影', exact: true })).toBeVisible();
  await category.selectOption('all');
  const covers = dialog().locator('[data-photography-preset] img');
  await expect(covers).toHaveCount(22);
  await expect.poll(() => covers.evaluateAll(images => images.every((image) =>
    image instanceof HTMLImageElement && image.naturalWidth === 1280 && image.naturalHeight === 720 &&
    getComputedStyle(image).objectFit === 'contain'
  ))).toBe(true);
  const styleSearch = dialog().getByRole('searchbox', { name: '搜索风格' });
  await styleSearch.fill('港风');
  await expect(dialog().locator('[data-photography-preset]')).toHaveCount(1);
  const styleCard = dialog().getByRole('button', { name: '港风复古风', exact: true });
  const cardCorner = { x: 12, y: 12 };
  await styleCard.hover({ position: cardCorner });
  const viewStyle = dialog().getByRole('button', { name: '查看风格：港风复古风' });
  await expect(viewStyle).toHaveCSS('opacity', '1');
  await expect.poll(async () => {
    const [preview, view] = await Promise.all([styleCard.boundingBox(), viewStyle.boundingBox()]);
    return preview && view && {
      x: Math.round(Math.abs(preview.x + preview.width / 2 - view.x - view.width / 2)),
      y: Math.round(Math.abs(preview.y + preview.height / 2 - view.y - view.height / 2)),
    };
  }).toEqual({ x: 0, y: 0 });
  await viewStyle.click();
  await expect(dialog()).toHaveAccessibleName('港风复古风');
  await expect(dialog().getByText('风格说明', { exact: true })).toBeVisible();
  await expect(dialog().getByText(/钨丝与霓虹混合光/)).toBeVisible();
  const fullFrameFits = () => dialog().locator('.canvas-style-cover img').evaluate(element => {
    const frame = element.getBoundingClientRect();
    const stage = element.parentElement!.getBoundingClientRect();
    return frame.left >= stage.left - 1 && frame.right <= stage.right + 1 &&
      frame.top >= stage.top - 1 && frame.bottom <= stage.bottom + 1;
  });
  await expect.poll(fullFrameFits).toBe(true);
  const desktop = page.viewportSize()!;
  await page.setViewportSize({ width: 390, height: 650 });
  await expect(dialog().getByRole('button', { name: '应用到节点' })).toBeInViewport({ ratio: 1 });
  await expect.poll(fullFrameFits).toBe(true);
  await page.setViewportSize(desktop);
  await choose('收藏 港风复古风');
  await page.keyboard.press('Escape');
  await expect(viewStyle).toBeFocused();
  await expect(styleSearch).toHaveValue('港风');
  await choose('我的收藏');
  await styleCard.click({ position: cardCorner });
  await page.keyboard.press('Escape');
  await expect(control('style')).toBeFocused();
  await expect(control('style')).not.toHaveAttribute('data-photography-applied');
  await control('style').click();
  await styleCard.click({ position: cardCorner });
  await apply();

  await control('palette').click();
  await expect(dialog()).toHaveAccessibleName('配色库');
  const paletteSearch = dialog().getByRole('searchbox', { name: '搜索配色' });
  await paletteSearch.fill('黑白');
  await expect(dialog().locator('[data-photography-preset]')).toHaveCount(1);
  const paletteActions = '配色操作：黑白光影色调';
  await choose(paletteActions);
  const paletteMenu = dialog().getByRole('menu', { name: '配色操作', exact: true });
  await expect(paletteMenu).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog().getByRole('button', { name: paletteActions, exact: true })).toBeFocused();
  await choose(paletteActions);
  await paletteMenu.getByRole('menuitemcheckbox', { name: '收藏', exact: true }).click();
  await paletteSearch.clear();
  await choose('我的配色');
  await expect(dialog().getByRole('button', { name: '黑白光影色调', exact: true })).toBeVisible();
  await choose(paletteActions);
  await paletteMenu.getByRole('menuitem', { name: '编辑配色', exact: true }).click();
  await expect(dialog().getByLabel('配色名称')).toBeFocused();
  const wheel = dialog().getByRole('slider', { name: '色相和饱和度' });
  await expect(wheel).toBeVisible();
  await wheel.press('ArrowUp');
  await expect(wheel).toHaveAttribute('aria-valuetext', /饱和度 4%/);
  await page.setViewportSize({ width: 390, height: 650 });
  await expect(dialog().getByRole('button', { name: '保存色板', exact: true })).toBeInViewport({ ratio: 1 });
  await page.setViewportSize(desktop);
  await dialog().getByLabel('配色名称').fill('实拍色板');
  await choose('从图片创建');
  const source = Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" width="80" height="40"><path fill="#225588" d="M0 0h60v40H0z"/><path fill="#eab46a" d="M60 0h20v40H60z"/></svg>');
  await dialog().locator('input[type="file"]').setInputFiles({ name: 'palette.svg', mimeType: 'image/svg+xml', buffer: source });
  await expect(dialog().getByRole('img', { name: '提色参考图' })).toBeVisible();
  await expect(dialog().getByLabel('第 1 个十六进制色值')).toHaveValue('#225588');
  await expect(dialog().getByLabel('第 2 个十六进制色值')).toHaveValue('#EAB46A');
  await choose('将第 2 个颜色设为主色');
  await choose('添加颜色');
  await dialog().getByLabel('第 3 个十六进制色值').fill('#123456');
  await choose('保存色板');
  await apply();

  await control('composition').click();
  await choose('三分法构图');
  await apply();
  await control('camera').click();
  await expect(dialog()).toHaveAccessibleName('相机设置');
  const camera = dialog().getByRole('combobox', { name: '相机', exact: true });
  const cameraReset = dialog().locator('header').getByRole('button', { name: '全部重置' });
  const cameraConfirm = dialog().locator('footer').getByRole('button', { name: '确认', exact: true });
  const viewfinder = dialog().getByRole('figure', { name: '模拟取景' });
  const scene = viewfinder.locator('.canvas-camera-scene').first();
  await expect(camera).toHaveValue('arri-alexa-35');
  await expect(camera).toHaveAccessibleDescription('暖中间调，柔和高光');
  const originalGrade = await scene.evaluate(element => getComputedStyle(element).filter);
  await choose('下一相机');
  await expect(camera).toHaveValue('arricam-lt');
  await expect(scene).not.toHaveCSS('filter', originalGrade);
  await dialog().getByRole('combobox', { name: '镜头' }).selectOption('hawk-v-lite');
  const focalLength = dialog().getByRole('combobox', { name: '焦距' });
  const aperture = dialog().getByRole('combobox', { name: '光圈' });
  await focalLength.selectOption('135');
  await expect(focalLength).toHaveAccessibleDescription('远摄特写，背景更紧凑');
  await aperture.selectOption('f1.4');
  await expect(aperture).toHaveAccessibleDescription('浅景深，适合虚化背景');
  await cameraReset.click();
  for (const [label, hint] of [
    ['相机', '整体色调与颗粒感'], ['镜头', '散景、眩光与边缘质感'],
    ['焦距', '焦距越长，取景越窄'], ['光圈', '光圈越大，背景越虚'],
  ]) {
    const dial = dialog().getByRole('combobox', { name: label, exact: true });
    await expect(dial).toHaveValue('');
    await expect(dial).toHaveAccessibleDescription(hint);
  }
  await expect(viewfinder).toHaveCSS('--camera-preview-scale', '1.08');
  await expect(cameraReset).toBeDisabled();
  await page.keyboard.press('Escape');
  await expect(control('camera')).toBeFocused();
  await control('camera').click();
  await expect(camera).toHaveValue('arri-alexa-35');

  await choose('下一相机');
  await dialog().getByRole('combobox', { name: '镜头' }).selectOption('hawk-v-lite');
  await expect(viewfinder).toHaveCSS('--camera-preview-flare', '#8bb7ff');
  await dialog().getByRole('combobox', { name: '焦距' }).selectOption('50');
  await expect(viewfinder).toHaveCSS('--camera-preview-scale', '1.31');
  await dialog().getByRole('combobox', { name: '光圈' }).selectOption('f4');
  await expect(viewfinder).toHaveCSS('--camera-preview-blur', '3.7px');
  await expect(viewfinder.locator('figcaption')).toContainText('50mm');
  await expect(viewfinder.locator('figcaption')).toContainText('f/4');
  await page.setViewportSize({ width: 390, height: 600 });
  await expect(dialog().locator('.canvas-camera-dials')).toBeInViewport({ ratio: 1 });
  await expect(camera).toHaveAccessibleDescription('暖色低饱和，35mm 胶片感');
  await expect(dialog().getByRole('combobox', { name: '镜头' })).toHaveAccessibleDescription('蓝色横向眩光，椭圆散景');
  await expect(focalLength).toHaveAccessibleDescription('取景自然，适合半身人像');
  await expect(aperture).toHaveAccessibleDescription('适度虚化，保留环境层次');
  await expect(cameraConfirm).toBeInViewport({ ratio: 1 });
  await page.setViewportSize(desktop);
  await cameraConfirm.click();

  await expect.poll(async () => (await readSavedCanvasProject(page))?.nodes[0]?.drawing).toMatchObject({
    photography: { styleId: 'hongKong', compositionId: 'thirds', palette: { custom: { name: '实拍色板', colors: ['#EAB46A', '#225588', '#123456'] } } },
    cinemaConfig: { cameraId: 'arricam-lt', lensId: 'hawk-v-lite', focalLengthId: '50', apertureId: 'f4' },
  });
  await page.reload();
  await selectNode();
  await expect(toolbar).toHaveCount(0);
  await expect(toggle).toHaveAttribute('data-photography-configured', 'true');
  await toggle.click();
  await expect(control('style')).toContainText('港风复古风');
  await expect(control('style')).toHaveCSS('background-color', controlBackground);
  await expect(stylePreview).toHaveCSS('filter', 'none');
  await expect(control('palette')).toContainText('实拍色板');
  const swatches = control('palette').locator('.canvas-photography-swatches span');
  await expect(swatches).toHaveCount(3);
  await expect(swatches.first()).toHaveCSS('background-color', 'rgb(234, 180, 106)');
  await expect(control('composition')).toContainText('三分法构图');
  await expect(control('camera')).toContainText('50mm / f/4');
  await control('style').click();
  await choose('最近使用');
  await expect(dialog().getByRole('button', { name: '港风复古风', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await choose('我的收藏');
  await expect(dialog().getByRole('button', { name: '收藏 港风复古风' })).toHaveAttribute('aria-pressed', 'true');
  await choose('全部风格');
  await category.selectOption('artDesign');
  await dialog().getByRole('button', { name: '浮世绘木刻', exact: true }).click({ position: cardCorner });
  await apply();
  await expect(control('style')).toContainText('浮世绘木刻');
  await toggle.click();
  await expect(toolbar).toHaveCount(0);
  const [request] = await Promise.all([
    page.waitForRequest(req => req.url().endsWith('/api/generate/image') && req.method() === 'POST'),
    page.getByRole('button', { name: '开始绘图', exact: true }).click(),
  ]);
  const submitted = String(request.postDataJSON().prompt);
  expect(submitted).toContain(prompt);
  expect(submitted).toContain('风格：浮世绘木刻，清晰的雕版轮廓');
  expect(submitted).not.toContain('火车');
  expect(submitted).toContain('以 #EAB46A 为主色，辅以 #225588、#123456');
  expect(submitted).toContain('构图：三分法构图');
  expect(submitted).toContain('shot on Arricam LT');
  expect(submitted).toContain('Hawk V-Lite anamorphic lens');
  expect(submitted).toContain('50mm focal length');
  expect(submitted).toContain('f/4 aperture');
  expect(submitted.match(/【摄影指导】/g)).toHaveLength(1);
});

test('photography guidance survives video prompt review and respects cleared selections', async ({ page }) => {
  await configureModalityModels(page, [
    { modality: 'chat', models: [{ id: 'photography-text', modality: 'chat', modelId: 'gpt-6.1-sol', name: '测试优化模型' }] },
    { modality: 'video', models: [{ id: 'photography-veo', modality: 'video', modelId: 'veo3.1-fast', name: 'Veo 3.1 Fast', isCustom: true }] },
  ]);
  await page.addInitScript(() => localStorage.setItem('beike_assistant_selected_model', 'photography-text'));
  let optimizationInput = '';
  await page.route('**/api/generate/canvas-text', route => {
    const body = route.request().postDataJSON();
    optimizationInput = JSON.parse(body.messages.at(-1).content).originalPrompt;
    return route.fulfill({
      json: { success: true, operationKey: body.clientTaskId, choices: [{ finish_reason: 'stop', message: { content: '镜头慢慢沿窗移动，台灯渐亮。' } }] },
    });
  });
  await page.route('**/api/generate/video', route => route.fulfill({
    json: { success: true, status: 'SUCCESS', resultUrl: '/storage/local/browser-test/timeline.mp4' },
  }));
  const viewport = await openProject(page, [node('photography-video', 350, {
    type: 'drawing', generationKind: 'video', content: '雨后窗边的台灯逐渐变亮。', y: 96, width: 430, height: 250,
    drawing: { model: 'photography-veo', refMode: 'text', quality: '720P', aspect: '9:16', duration: 5, count: 1, references: [] },
  })]);
  await viewport.locator('[data-canvas-node-id="photography-video"]').getByTestId('drawing-preview').click();
  const toolbar = page.getByRole('group', { name: '摄影指导', exact: true });
  const toggle = page.getByRole('button', { name: '影视指导', exact: true });
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(toolbar).toHaveCount(0);
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  const dialog = page.locator('dialog.canvas-photography-dialog');
  const apply = () => dialog.getByRole('button', { name: '应用到节点', exact: true }).click();
  await toolbar.getByRole('button', { name: '风格', exact: true }).click();
  await dialog.getByRole('combobox', { name: '风格类别' }).selectOption('animation');
  await dialog.getByRole('button', { name: '纸雕定格', exact: true }).hover({ position: { x: 12, y: 12 } });
  await dialog.getByRole('button', { name: '查看风格：纸雕定格' }).click();
  await expect(dialog).toHaveAccessibleName('纸雕定格');
  await apply();
  await toolbar.getByRole('button', { name: '配色', exact: true }).click();
  await dialog.getByRole('button', { name: '配色操作：月光蓝色调', exact: true }).click();
  await dialog.getByRole('menuitem', { name: '应用到节点', exact: true }).click();
  await toolbar.getByRole('button', { name: /配色 · 月光蓝/ }).click();
  await dialog.getByRole('button', { name: '清除', exact: true }).click();
  await apply();
  await expect(toolbar.getByRole('button', { name: '配色', exact: true })).not.toHaveAttribute('data-photography-applied');
  await toolbar.getByRole('button', { name: '构图', exact: true }).click();
  await dialog.getByRole('button', { name: '框中框构图', exact: true }).click();
  await apply();
  await toolbar.getByRole('button', { name: '相机', exact: true }).click();
  const videoViewfinder = dialog.getByRole('figure', { name: '模拟取景' });
  await expect(videoViewfinder).toHaveCSS('--camera-preview-ratio', '0.5625');
  const videoCamera = dialog.getByRole('combobox', { name: '相机', exact: true });
  await videoCamera.selectOption('sony-venice');
  await expect(videoCamera).toHaveAccessibleDescription('反差柔和，保留暗部细节');
  await dialog.getByRole('combobox', { name: '焦距' }).selectOption('35');
  await dialog.getByRole('combobox', { name: '光圈' }).selectOption('f11');
  await expect(dialog.getByRole('combobox', { name: '光圈' })).toHaveAccessibleDescription('深景深，适合风景和建筑');
  await expect(videoViewfinder).toHaveCSS('--camera-preview-blur', '0px');
  await dialog.locator('footer').getByRole('button', { name: '确认', exact: true }).click();
  await expect(toolbar.getByRole('button', { name: '相机 · 索尼 威尼斯 · 35mm / f/11', exact: true })).toBeVisible();

  await toggle.click();
  await expect(toolbar).toHaveCount(0);
  await page.getByRole('button', { name: '开始生成视频', exact: true }).click();
  const review = page.getByRole('dialog', { name: '确认视频提示词', exact: true });
  const draft = review.getByRole('textbox', { name: '优化后的提示词', exact: true });
  await expect(draft).toHaveValue('镜头慢慢沿窗移动，台灯渐亮。');
  await expect(review.locator('details[open]').getByText(/35mm focal length/)).toBeVisible();
  expect(optimizationInput).toContain('风格：纸雕定格，分层剪裁的纸片轮廓');
  expect(optimizationInput).not.toContain('#123E82');
  await draft.fill('灯光缓慢亮起，保留窗外的雨滴。');
  const [request] = await Promise.all([
    page.waitForRequest(req => req.url().endsWith('/api/generate/video') && req.method() === 'POST'),
    review.getByRole('button', { name: '确认生成视频', exact: true }).click(),
  ]);
  const submitted = String(request.postDataJSON().prompt);
  expect(submitted).toContain('灯光缓慢亮起，保留窗外的雨滴。');
  expect(submitted).toContain('风格：纸雕定格，分层剪裁的纸片轮廓');
  expect(submitted).toContain('构图：框中框构图');
  expect(submitted).toContain('shot on Sony Venice');
  expect(submitted).toContain('35mm focal length');
  expect(submitted).toContain('f/11 aperture');
  expect(submitted).not.toContain('配色：');
  expect(submitted.match(/【摄影指导】/g)).toHaveLength(1);
});

test('generation dock keeps a roomy editor and places reference thumbnails below the actions', async ({ page }) => {
  await page.setViewportSize({ width: 1220, height: 820 });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  const viewport = await openProject(page, [
    node('wide-photo-dock', 350, {
      type: 'drawing', generationKind: 'image', x: 350, y: 80, width: 620, height: 349, drawingManuallySized: true,
      drawing: { model: '', quality: 'medium', aspect: '16:9', count: 1, references: [] },
    }),
    node('photo-source', 70, { type: 'image', title: '构图参考素材', y: 180, imageUrl: '/app_logo.png', mediaUpload: true }),
  ]);
  const preview = viewport.locator('[data-canvas-node-id="wide-photo-dock"]').getByTestId('drawing-preview');
  await preview.click();
  const panel = page.getByLabel('绘图编辑面板', { exact: true });
  const tray = panel.getByRole('group', { name: '摄影指导', exact: true });
  await expect(tray).toHaveCount(0);
  const collapsed = await panel.boundingBox();
  const prompt = panel.getByRole('textbox', { name: '生成提示词', exact: true });
  await expect.poll(async () => (await prompt.boundingBox())?.height).toBeGreaterThanOrEqual(100);
  await expect(panel.locator('[data-qiaodoumayi-gen-toolbar]')).toHaveCSS('border-top-width', '0px');
  await panel.getByRole('button', { name: '影视指导' }).press('Space');
  await expect(tray.getByRole('button')).toHaveCount(4);
  await expect.poll(async () => (await panel.boundingBox())!.height - collapsed!.height).toBeGreaterThan(30);
  await expect.poll(async () => {
    const card = await preview.boundingBox();
    const dock = await panel.boundingBox();
    return card && dock && { width: Math.round(dock.width), centerDelta: Math.abs(dock.x + dock.width / 2 - card.x - card.width / 2) };
  }).toEqual({ width: 760, centerDelta: 0 });
  await expect(panel.getByRole('button', { name: '画布参考', exact: true })).toHaveCount(0);
  await panel.getByRole('button', { name: '上传或添加参考素材' }).click();
  await panel.getByRole('menuitem', { name: /^画布参考/ }).click();
  await page.locator('[data-reference-add-menu]').getByRole('button', { name: '构图参考素材', exact: true }).click();
  const thumbnail = panel.locator('.canvas-generation-thumbnails').getByRole('button', { name: /^引用/ });
  await expect(thumbnail).toBeVisible();
  await expect.poll(async () => {
    const visual = await thumbnail.boundingBox();
    const actions = await panel.locator('.canvas-generation-actions').boundingBox();
    return Boolean(visual && actions && visual.y >= actions.y + actions.height);
  }).toBe(true);
  await panel.getByRole('button', { name: '展开输入框' }).click();
  await expect(panel.getByRole('textbox', { name: '提示词' })).toBeVisible();
  await expect(panel.getByRole('button', { name: '开始绘图' })).toBeInViewport({ ratio: 1 });
});

for (const kind of ['image', 'video'] as const) {
  test(`@ in the ${kind} generation node only offers that node's references`, async ({ page }) => {
    const modelId = kind === 'video' ? 'doubao-seedance-2.5' : 'gpt-image-2.6-flare';
    await configureModalityModels(page, [{ modality: kind, models: [
      { id: modelId, modality: kind, modelId, name: '测试生成线路', isCustom: true },
    ] }]);
    const endpoint = `/api/generate/${kind}`;
    await page.route(`**${endpoint}`, route => route.fulfill({
      status: 400, json: { success: false, submissionRejected: true, error: '参考素材测试完成' },
    }));
    const image = '/app_logo.png';
    const otherImage = '/cinema/Alexa 65.webp';
    const viewport = await openProject(page, [
      node('duplicate', 60, { type: 'image', title: '同一张角色图', imageUrl: image, mediaUpload: true }),
      node('other', 60, { type: 'image', title: '未添加的角色图', imageUrl: otherImage, y: 60, mediaUpload: true }),
      node('unrelated', 60, { type: 'image', title: '无关道具图', imageUrl: '/cinema/Arriflex 16SR.webp', y: 420, mediaUpload: true }),
      node('target', 420, {
        type: 'drawing', generationKind: kind, y: 90, content: '请参考 ',
        drawing: { model: modelId, quality: kind === 'video' ? '720P' : 'medium', aspect: '16:9',
          count: 1, references: [image], ...(kind === 'video' ? { refMode: 'omni', duration: 5, optimizePrompt: false } : {}) },
      }),
    ]);
    await viewport.locator('[data-canvas-node-id="target"]').getByTestId('drawing-preview').click();
    const panel = page.locator('[data-gen-prompt-panel="true"]');
    const prompt = panel.getByRole('textbox', { name: '生成提示词', exact: true });
    const mentionList = panel.getByRole('listbox', { name: '引用参考图片', exact: true });
    await prompt.press('End');
    await page.keyboard.insertText('@');
    await expect(mentionList.getByRole('option')).toHaveCount(1);
    await expect(mentionList.getByText('画布参考', { exact: true })).toHaveCount(0);
    await expect(mentionList.getByText('未添加的角色图', { exact: true })).toHaveCount(0);
    await mentionList.getByRole('option', { name: /图片\s*1/ }).click();
    await expect(prompt).toContainText('图片 1');
    expect((await readSavedCanvasProject(page))?.nodes.find(item => item.id === 'target')?.referenceNodeIds ?? []).toEqual([]);

    await panel.getByRole('button', { name: '上传或添加参考素材' }).click();
    await panel.getByRole('menuitem', { name: /^画布参考/ }).click();
    const picker = panel.locator('[data-reference-add-menu]');
    await expect(picker.getByRole('button', { name: '同一张角色图', exact: true })).toHaveCount(0);
    await picker.getByRole('button', { name: '未添加的角色图', exact: true }).click();
    await expect.poll(async () => (await readSavedCanvasProject(page))?.nodes.find(item => item.id === 'target')?.referenceNodeIds).toEqual(['other']);
    await prompt.press('End');
    await page.keyboard.insertText(' @');
    await expect(mentionList.getByRole('option')).toHaveCount(2);
    await mentionList.getByRole('option', { name: /图片\s*2.*未添加的角色图/ }).click();
    const [request] = await Promise.all([
      page.waitForRequest(candidate => candidate.url().endsWith(endpoint) && candidate.method() === 'POST'),
      panel.getByRole('button', { name: kind === 'video' ? '开始生成视频' : '开始绘图', exact: true }).click(),
    ]);
    expect(request.postDataJSON().images).toEqual([image, otherImage]);
  });
}

test('video mode and parameters are separate and Seedance references are prechecked only after enabling it', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('beike_theme', 'dark'));
  const videoModel = 'doubao-seedance-2.5';
  await configureModalityModels(page, [{
    modality: 'video', models: [{ id: videoModel, modality: 'video', modelId: videoModel, name: 'Seedance 2.5', isCustom: true }],
  }]);
  const prechecks: Record<string, unknown>[] = [];
  await page.route('**/api/generate/seedance/precheck', route => {
    const request = route.request().postDataJSON();
    prechecks.push(request);
    return route.fulfill({ json: {
      success: true,
      results: request.items.map((item: { url: string; mediaType: string }) => ({ ...item, status: 'passed' })),
    } });
  });

  const viewport = await openProject(page, [
    node('reference', 120, { type: 'image', imageUrl: '/app_logo.png' }),
    node('video', 480, {
      type: 'drawing', generationKind: 'video', content: '平稳推进。', referenceNodeIds: ['reference'],
      drawing: { model: videoModel, quality: '720P', aspect: '16:9', count: 1, refMode: 'omni', duration: 5, references: [] },
    }),
  ]);
  await viewport.locator('[data-canvas-node-id="video"]').getByTestId('drawing-preview').click();
  const panel = page.locator('[data-gen-prompt-panel="true"]');
  const mode = panel.getByRole('button', { name: '视频生成模式', exact: true });
  const settings = panel.getByRole('button', { name: '展开生成参数', exact: true });
  const modeDialog = page.getByRole('dialog', { name: '视频生成模式' });
  const settingsDialog = page.getByRole('dialog', { name: '展开生成参数' });

  await expect(mode).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await expect(settings).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await mode.click();
  await modeDialog.getByRole('button', { name: '文生视频', exact: true }).click();
  await expect(mode).toContainText('文生视频');
  await expect(mode).toBeFocused();
  await expect(mode).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await settings.click();
  await expect(settingsDialog.getByRole('button', { name: '文生视频', exact: true })).toHaveCount(0);
  await settingsDialog.getByRole('button', { name: '9:16', exact: true }).click();
  await settingsDialog.getByRole('button', { name: '480p', exact: true }).click();
  const duration = settingsDialog.getByRole('slider');
  await duration.press('ArrowRight');
  await expect(duration).toHaveAttribute('aria-valuetext', '6s');
  await settingsDialog.getByRole('button', { name: '关闭', exact: true }).click();
  await settingsDialog.getByRole('button', { name: '2个', exact: true }).click();
  await expect(settings).toContainText('9:16 · 480p · 6s · 2个');
  expect(prechecks).toHaveLength(0);
  await page.keyboard.press('Escape');
  await expect(settings).toBeFocused();
  await expect(settings).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');

  await mode.click();
  await modeDialog.getByRole('button', { name: '全能参考', exact: true }).click();
  await settings.click();
  await settingsDialog.getByRole('checkbox', { name: '生成前预检参考素材' }).check();
  await expect(settingsDialog.getByRole('status')).toContainText('已通过 1');
  expect(prechecks).toEqual([expect.objectContaining({
    model: videoModel, items: [{ url: '/app_logo.png', mediaType: 'image' }],
  })]);
  await page.keyboard.press('Escape');
  await expect(panel.getByRole('button', { name: '优化提示词', exact: true })).toHaveAttribute('title', '提示词优化 · Seedance 2.5 官方提示词');
});

test('old restricted image ratios and custom pixels match the canvas preview', async ({ page }) => {
  await configureModalityModels(page, [{ modality: 'image', models: [
    { id: 'restricted-route', modelId: 'grok-imagine-image', name: 'Grok', modality: 'image', isCustom: true },
    { id: 'custom-route', modelId: 'gpt-image-2', name: 'GPT Image', modality: 'image', isCustom: true },
  ] }]);
  const viewport = await openProject(page, [
    node('restricted-draft', 80, { type: 'drawing', drawing: { model: 'restricted-route', aspect: '1:2', quality: 'medium', count: 1, references: [] } }),
    node('pixel-draft', 430, { type: 'drawing', drawing: { model: 'custom-route', aspect: 'custom', quality: 'custom', customWidth: 1024, customHeight: 2048, count: 1, references: [] } }),
  ]);
  const restricted = viewport.locator('[data-canvas-node-id="restricted-draft"]').getByTestId('drawing-preview');
  await expect(restricted).toHaveCSS('width', '250px');
  await expect(restricted).toHaveCSS('height', '250px');
  await restricted.click();
  await expect(page.getByRole('button', { name: '展开生成参数' })).toContainText('1:1');
  const pixels = viewport.locator('[data-canvas-node-id="pixel-draft"]').getByTestId('drawing-preview');
  await expect(pixels).toHaveCSS('width', '125px');
  await expect(pixels).toHaveCSS('height', '250px');
  await pixels.click();
  await expect(page.getByRole('button', { name: '展开生成参数' })).toContainText('1024×2048');
});
