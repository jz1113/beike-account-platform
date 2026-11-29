import { expect, test } from './browser-fixtures';

const baseUrl = 'https://api.sand.ai';
const chinaBaseUrl = 'https://api.sandai.cn';
const fixtureKey = 'fixture-sand-video';
const prompt = '总时长8秒，成片画幅9:16。海岸边的浪缓缓退去。';
const videoEndpoint = '**/api/generate/video';

test('connection detection shows Sand AI key guidance for a rejected draft key', async ({ page }) => {
  await page.route('**/api/system/models/fetch', async route => {
    expect(route.request().postDataJSON()).toMatchObject({
      providerType: 'sandai', baseUrl: chinaBaseUrl, apiKey: fixtureKey, isPing: true,
    });
    await route.fulfill({ status: 401, json: { success: false, provider: 'sandai', models: [] } });
  });
  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: 'API 接入', exact: true }).click();
  await settings.getByRole('button', { name: /Sand AI/ }).click();
  await settings.getByRole('button', { name: '配置 API 密钥', exact: true }).click();
  await settings.locator('input[type=password]').fill(fixtureKey);
  await settings.getByRole('combobox', { name: 'API 地址' }).selectOption(chinaBaseUrl);
  await settings.getByRole('button', { name: '检测连接', exact: true }).click();
  await expect(settings.getByText(/请从所选站点的 Sand AI 开放平台复制完整的 API Key/).last()).toBeVisible();
});

test('saving a Sand AI key exposes MAGI-2 in the creation conversation and submits its fixed format', async ({ page }) => {
  await page.addInitScript(() => {
    if (localStorage.getItem('drawing_history_v2')) return;
    const createdAt = Date.now();
    const id = 'sand-conversation';
    const task = { id: 'agent-task-sand-intro', mediaType: 'agent', status: 'SUCCESS', sessionId: id, createdAt,
      prompt: '海岸短片', agentTurn: { reply: '可以从浪花的近景开场。' } };
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id, createdAt, title: '海岸短片', tasks: [task] }]));
    localStorage.setItem('beike_prompt_bar_preferences_v1', JSON.stringify({
      video: { aspect: '9:16', resolution: '1080P', customDurationSec: 8 },
    }));
  });
  await page.route(videoEndpoint, route => route.fulfill({ status: 422, json: { success: false, error: 'fixture' } }));
  await page.goto('/settings');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: 'API 接入', exact: true }).click();
  await settings.getByRole('button', { name: /Sand AI/ }).click();
  await settings.getByRole('button', { name: '配置 API 密钥', exact: true }).click();
  const region = settings.getByRole('combobox', { name: 'API 地址' });
  await expect(region).toHaveValue(baseUrl);
  await region.selectOption(chinaBaseUrl);
  await settings.locator('input[type=password]').fill(fixtureKey);
  await settings.getByRole('button', { name: '保存配置', exact: true }).click();
  await expect(settings.locator('input[type=password]')).toHaveCount(0);
  await settings.getByRole('button', { name: '关闭', exact: true }).click();

  await page.getByRole('button', { name: '海岸短片', exact: true }).click();
  const composer = page.locator('[data-view-panel="generate"] [data-prompt-composer]');
  const editor = composer.getByRole('textbox', { name: '提示词' });
  await editor.click();
  await composer.getByRole('button', { name: 'Agent模式', exact: true }).click();
  await page.getByRole('button', { name: '视频生成', exact: true }).click();
  await composer.getByTitle(/^当前模型：/).click();
  const picker = page.getByRole('dialog', { name: '选择模型' });
  await picker.getByRole('button', { name: '官渠', exact: true }).click();
  await picker.getByRole('group', { name: '服务商筛选' }).getByRole('button', { name: 'Sand AI', exact: true }).click();
  await picker.getByRole('button', { name: /MAGI-2/i }).click();
  await expect(composer.getByRole('button', { name: /9:16 · 1080P · 8秒/ })).toBeVisible();
  await editor.fill(prompt);
  const pending = page.waitForRequest(videoEndpoint);
  await composer.getByRole('button', { name: '开始生成视频' }).click();
  const request = await pending;
  expect(request.headers()['x-custom-base-url']).toBe(chinaBaseUrl);
  expect(request.headers()['x-custom-api-key']).toBe(fixtureKey);
  expect(request.postDataJSON()).toMatchObject({ model: 'magi-2', duration: 8, aspect_ratio: '9:16', resolution: '1080P', prompt });
});

test('the canvas video node uses the saved Sand AI route and explicit seconds for a wide video', async ({ page }) => {
  const project = 'sand-canvas';
  const canvasPrompt = '总时长12秒，成片画幅21:9。镜头从沙丘移向海岸。';
  await page.addInitScript(({ project, canvasPrompt, baseUrl, fixtureKey }) => {
    const provider = { id: 'sandai', name: 'Sand AI', baseUrl, apiKey: fixtureKey, providerType: 'sandai', enabled: true };
    localStorage.setItem('beike_api_providers_v2', JSON.stringify([provider]));
    localStorage.setItem('beike_modality_models_v1_video', JSON.stringify([
      { id: 'vid_sandai_magi_2', modelId: 'magi-2', name: 'MAGI-2', modality: 'video', channelId: provider.id },
    ]));
    const node = { id: 'sand-video', type: 'gen-video', nodeName: '海岸', x: 100, y: 100, width: 260, height: 240, prompt: canvasPrompt,
      settings: { model: 'magi-2', beikeVideoMode: 'text', beikeOptimizePrompt: false, duration: '12s', ratio: '21:9', resolution: '1080P' } };
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [{
      id: project, title: '海岸', createdAt: 1, updatedAt: 1, nodes: [],
      studioScene: { nodes: [node], connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 } },
    }] } }));
  }, { project, canvasPrompt, baseUrl, fixtureKey });
  await page.route(videoEndpoint, route => route.fulfill({ status: 422, json: { success: false, error: 'fixture' } }));
  await page.goto('/?view=canvas&project=' + project);
  await page.locator('[data-canvas-node-id="sand-video"]').getByTestId('drawing-preview').click();
  const pending = page.waitForRequest(videoEndpoint);
  await page.getByRole('button', { name: '开始生成视频' }).click();
  const request = await pending;
  expect(request.headers()['x-custom-api-key']).toBe(fixtureKey);
  expect(request.postDataJSON()).toMatchObject({ model: 'magi-2', duration: 12, aspect_ratio: '21:9', resolution: '1080P', ref_mode: 'text', prompt: canvasPrompt });
});

test('submits each MAGI-2 clip from an Agent reply with its own output duration and aspect', async ({ page }) => {
  const prompts = [
    '海浪退下，露出金色沙滩 --rt 21:9 --dur 12',
    '第一镜头时长2秒，慢慢展现海岸；总时长8秒，成片画幅9:16。',
  ];
  await page.addInitScript(({ baseUrl, fixtureKey, prompts }) => {
    const createdAt = Date.now();
    const sessionId = 'sand-agent-clips';
    const provider = { id: 'sandai', name: 'Sand AI', baseUrl, apiKey: fixtureKey, providerType: 'sandai', enabled: true };
    localStorage.setItem('beike_api_providers_v2', JSON.stringify([provider]));
    localStorage.setItem('beike_modality_models_v1_video', JSON.stringify([
      { id: 'vid_sandai_magi_2', modelId: 'magi-2', name: 'MAGI-2', modality: 'video', channelId: provider.id, isDefault: true },
    ]));
    localStorage.setItem('ai_video_gen_model', 'magi-2');
    const reply = prompts.map((content, index) =>
      ['## 短片 ' + (index + 1), '```video-prompt', content, '```'].join('\n')).join('\n\n');
    const task = { id: 'agent-task-sand-clips', mediaType: 'agent', status: 'SUCCESS', sessionId, createdAt,
      prompt: '给我两段独立的海岸视频提示词。', agentTurn: { reply } };
    localStorage.setItem('drawing_sessions', JSON.stringify([{ id: sessionId, title: '海岸双片', createdAt, tasks: [task] }]));
  }, { baseUrl, fixtureKey, prompts });
  const submissions: { model: string; duration: number; aspect_ratio: string; prompt: string }[] = [];
  await page.route(videoEndpoint, route => {
    submissions.push(route.request().postDataJSON());
    return route.fulfill({ status: 422, json: { success: false, error: 'fixture' } });
  });
  await page.goto('/');
  await page.getByRole('button', { name: '海岸双片', exact: true }).click();
  const batch = page.getByRole('region', { name: '提示词批量生成' });
  await batch.getByRole('button', { name: '展开清单' }).click();
  await batch.getByRole('button', { name: '并行生成选中的 2 项' }).click();
  await expect.poll(() => submissions).toHaveLength(2);
  expect(submissions).toEqual(expect.arrayContaining([
    expect.objectContaining({ model: 'magi-2', duration: 12, aspect_ratio: '21:9', prompt: prompts[0] }),
    expect.objectContaining({ model: 'magi-2', duration: 8, aspect_ratio: '9:16', prompt: prompts[1] }),
  ]));
});
