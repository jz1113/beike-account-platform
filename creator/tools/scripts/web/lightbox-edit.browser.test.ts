import type { Page } from '@playwright/test';
import { configureAgentModel, expect, fixtureProvider, languageSwitchOrder, switchDisplayLanguage, test } from './browser-fixtures';

const source = '/storage/local/browser-test/editor.png';
const sessionTitle = '图片编辑回归';

async function seedImageResults(page: Page, includeBatch = false, prompt?: string) {
  await page.addInitScript(({ source, sessionTitle, includeBatch, prompt, provider }) => {
    if (sessionStorage.getItem('fixture-image-edit-results')) return;
    sessionStorage.setItem('fixture-image-edit-results', '1');
    const createdAt = Date.now();
    const sessionId = 'image-edit-session';
    localStorage.setItem('beike_theme', 'dark');
    localStorage.setItem('beike_api_providers_v2', JSON.stringify([provider]));
    localStorage.setItem('beike_modality_models_v1_image', JSON.stringify([
      { id: 'edit-fixture', modelId: 'gpt-image-2', name: '编辑线路', channelId: provider.id, modality: 'image' },
    ]));
    const image = {
      id: 'edit-source', sessionId, createdAt, mediaType: 'image', status: 'SUCCESS',
      title: prompt ?? '待编辑原图', prompt: prompt ?? '彩色原图', resultUrl: source, model: 'gpt-image-2', size: '1:1', quality: 'medium',
    };
    const batch = includeBatch ? [1, 2].map(index => ({
      ...image, id: 'edit-batch-' + index, batchId: 'edit-batch',
      title: '批量原图', prompt: '批量原图的提示词', createdAt: createdAt + index,
    })) : [];
    localStorage.setItem('drawing_sessions', JSON.stringify([{
      id: sessionId, title: sessionTitle, createdAt,
      tasks: [
        { id: 'agent-task-edit', sessionId, createdAt: createdAt - 1, mediaType: 'agent', status: 'SUCCESS', prompt: '准备编辑原图', agentTurn: { reply: '原图已准备' } },
        image, ...batch,
      ],
    }]));
  }, { source, sessionTitle, includeBatch, prompt, provider: fixtureProvider });
  await page.route('**' + source, route => route.fulfill({ path: 'src/client/public/app_logo.png' }));
}

async function openImageResult(page: Page) {
  await seedImageResults(page);
  await page.goto('/');
  await page.getByRole('complementary').getByRole('button', { name: sessionTitle, exact: true }).click({ timeout: 5000 });
  await page.getByRole('button', { name: '预览生成图片', exact: true }).click({ timeout: 5000 });
}

test('image edit tools share the configured image route', async ({ page }) => {
  await openImageResult(page);
  for (const name of ['多角度', '智能改图', '扩图']) {
    await page.getByRole('button', { name: new RegExp('^' + name) }).click();
    await expect(page.getByTitle('点击切换生图模型')).toHaveText('编辑线路', { timeout: 3000 });
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog', { name: '图片预览' })).toBeVisible();
  }
});

test('smart edit keeps the draft and supports undo and redo after selecting a region', async ({ page }) => {
  await openImageResult(page);
  await page.getByRole('button', { name: '智能改图', exact: true }).click();
  const editor = page.getByRole('dialog', { name: '智能改图' });
  const image = editor.getByRole('img', { name: '编辑原图' });
  await expect.poll(() => image.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBeGreaterThan(0);
  const bounds = (await image.boundingBox())!;
  await page.mouse.move(bounds.x + bounds.width * 0.2, bounds.y + bounds.height * 0.2);
  await page.mouse.down();
  await page.mouse.move(bounds.x + bounds.width * 0.55, bounds.y + bounds.height * 0.65, { steps: 6 });
  await page.mouse.up();
  const box = editor.getByTitle('删除此框选区域');
  await expect(box).toHaveCount(1);
  const prompt = editor.getByRole('textbox', { name: '修改描述' });
  await prompt.fill('把选区换成蓝色');
  await editor.getByTitle('点击切换尺寸与分辨率').click();
  await editor.getByRole('button', { name: '1:1', exact: true }).click();
  await expect(box).toHaveCount(1);
  await expect(prompt).toHaveValue('把选区换成蓝色');

  await editor.getByTitle('撤销', { exact: true }).click();
  await expect(box).toHaveCount(0);
  await editor.getByTitle('重做', { exact: true }).click();
  await expect(box).toHaveCount(1);
  await editor.getByTitle('放大', { exact: true }).click();
  await expect(editor.getByText('125%', { exact: true })).toBeVisible();

  await page.route('**/api/generate/image', route => route.fulfill({ json: { success: true, status: 'SUCCESS', resultUrl: source } }));
  const request = page.waitForRequest('**/api/generate/image');
  await editor.getByRole('button', { name: '生成', exact: true }).click();
  const body = (await request).postDataJSON();
  expect(body).toMatchObject({ model: 'gpt-image-2', aspectRatio: '1:1', referenceImageUrl: source });
  expect(body.prompt).toContain('距原图左边 20');
  expect(body.prompt).toContain('把选区换成蓝色');
});

test('outpaint applies the preview multiplier and preserves the source ratio on submit', async ({ page }) => {
  await openImageResult(page);
  await page.setViewportSize({ width: 390, height: 650 });
  await page.getByRole('button', { name: '扩图', exact: true }).click();
  const editor = page.getByRole('dialog', { name: '扩图' });
  const frame = editor.getByRole('group', { name: '扩图范围' });
  const image = editor.getByRole('img', { name: '扩图原图' });
  await expect(editor.getByRole('button', { name: '生成', exact: true })).toBeEnabled();
  await editor.getByRole('button', { name: '3×', exact: true }).click();
  expect((await frame.boundingBox())!.width / (await image.boundingBox())!.width).toBeCloseTo(3, 1);
  expect(await editor.evaluate(element => element.scrollWidth <= element.clientWidth)).toBe(true);

  await page.route('**/api/generate/image', route => route.fulfill({ json: { success: true, status: 'SUCCESS', resultUrl: source } }));
  const request = page.waitForRequest('**/api/generate/image');
  await editor.getByRole('button', { name: '生成', exact: true }).click();
  const body = (await request).postDataJSON();
  expect(body).toMatchObject({ model: 'gpt-image-2', aspectRatio: '1:1', referenceImageUrl: source });
  expect(body.prompt).toContain('画布宽度扩展至 3.000 倍，高度扩展至 3.000 倍');
  expect(body.prompt).toContain('只填充原图边缘外新增的区域');
});

test('multi-angle keeps the reference visible and submits the selected camera angle', async ({ page }) => {
  await openImageResult(page);
  await page.getByRole('button', { name: '多角度', exact: true }).click();
  const editor = page.getByRole('dialog', { name: '多角度编辑' });
  const image = editor.getByRole('img', { name: '彩色原图' });
  await expect.poll(() => image.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBe(512);
  await expect(editor.getByRole('button', { name: '正视', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await editor.getByRole('button', { name: '左上', exact: true }).click();
  await expect(editor.getByRole('slider', { name: '水平' })).toHaveValue('-45');
  await expect(editor.getByRole('slider', { name: '垂直' })).toHaveValue('30');

  await page.route('**/api/generate/image', route => route.fulfill({ json: { success: true, status: 'SUCCESS', resultUrl: source } }));
  const request = page.waitForRequest('**/api/generate/image');
  await editor.getByRole('button', { name: '生成', exact: true }).click();
  const body = (await request).postDataJSON();
  expect(body).toMatchObject({ model: 'gpt-image-2', angleName: '左上', referenceImageUrl: source });
  expect(body.prompt).toContain('315°');
  expect(body.prompt).toContain('垂直俯仰角：30°');
});

test('image editing blocks submission if no configured model supports it', async ({ page }) => {
  await openImageResult(page);
  await page.evaluate(({ dismissed, provider }) => {
    localStorage.setItem('beike_modality_dismissed_defaults_v1_image', JSON.stringify(dismissed));
    localStorage.setItem('beike_api_providers_v2', JSON.stringify([provider]));
    localStorage.setItem('beike_modality_models_v1_image', JSON.stringify([
      { id: 'text-to-image-only', modelId: 'z-image-turbo', name: '仅文生图', channelId: provider.id, modality: 'image' },
    ]));
    window.dispatchEvent(new Event('modality_models_updated'));
  }, {
    provider: fixtureProvider,
    dismissed: ['img_openai', 'img_google', ...[
      'gpt-image-2.6-sunburst', 'gpt-image-2.6-flare', 'gpt-image-2.5-sunburst', 'gpt-image-2.5-flare',
      'gemini-3.1-flash-image', 'nano-banana-pro', 'grok-4.2-image', 'doubao-seedream-5-0-pro-260628',
      'doubao-seedream-5-0-flash-260915', 'doubao-seedream-5-0-260128', 'doubao-seedream-4-5-251128',
    ].map(id => `image_catalog_${id}`)],
  });
  for (const [trigger, title] of [['多角度', '多角度编辑'], ['智能改图', '智能改图'], ['扩图', '扩图']]) {
    await page.getByRole('button', { name: trigger, exact: true }).click();
    const editor = page.getByRole('dialog', { name: title, exact: true });
    if (trigger === '智能改图') await editor.getByRole('textbox', { name: '修改描述' }).fill('改成蓝色');
    await expect(editor.getByRole('button', { name: '未启用改图模型' })).toBeDisabled();
    await expect(editor.getByRole('button', { name: '生成', exact: true })).toBeDisabled();
    await page.keyboard.press('Escape');
    await expect(editor).toBeHidden();
  }
});

test('localizes generated image previews, smart edit and outpaint after switching languages and reloading', async ({ page }) => {
  const labels = {
    'zh-CN': {
      preview: '预览生成图片', dialog: '图片预览', imagePrompt: '图片提示词', editPrompt: '编辑提示词', generate: '生成',
      smart: { name: '智能改图', prompt: '修改描述', placeholder: '描述要修改的内容' },
      outpaint: { name: '扩图', prompt: '扩图描述', placeholder: '描述要延伸的内容（选填）' },
    },
    'en-US': {
      preview: 'Preview generated image', dialog: 'Image preview', imagePrompt: 'Image prompt', editPrompt: 'Edit prompt', generate: 'Generate',
      smart: { name: 'Smart edit', prompt: 'Edit instructions', placeholder: 'Describe what to change' },
      outpaint: { name: 'Expand image', prompt: 'Expansion instructions', placeholder: 'Describe what to extend (optional)' },
    },
    'ja-JP': {
      preview: '生成画像をプレビュー', dialog: '画像プレビュー', imagePrompt: '画像プロンプト', editPrompt: 'プロンプトを編集', generate: '生成',
      smart: { name: 'スマート編集', prompt: '編集内容', placeholder: '変更したい内容を入力' },
      outpaint: { name: '画像を拡張', prompt: '拡張内容', placeholder: '拡張したい内容を入力（任意）' },
    },
    'ko-KR': {
      preview: '생성 이미지 미리 보기', dialog: '이미지 미리 보기', imagePrompt: '이미지 프롬프트', editPrompt: '프롬프트 편집', generate: '생성',
      smart: { name: '스마트 편집', prompt: '수정 내용', placeholder: '수정할 내용을 설명하세요' },
      outpaint: { name: '이미지 확장', prompt: '확장 내용', placeholder: '확장할 내용을 설명하세요 (선택 사항)' },
    },
  };
  await seedImageResults(page, true);
  await page.goto('/');
  const conversation = page.getByRole('complementary').getByRole('button', { name: sessionTitle, exact: true });
  await expect(conversation).toBeVisible();

  const checkResultTools = async (copy: typeof labels['zh-CN']) => {
    await conversation.click();
    const previews = page.getByRole('button', { name: copy.preview, exact: true });
    await expect(previews).toHaveCount(3);
    await expect(page.getByTitle('彩色原图', { exact: true })).toBeVisible();
    await expect(page.getByRole('button').filter({ has: page.getByText(copy.editPrompt, { exact: true }) }).first()).toBeVisible();
    await previews.filter({ has: page.getByRole('img', { name: '待编辑原图', exact: true }) }).click();
    const preview = page.getByRole('dialog', { name: copy.dialog, exact: true });
    await expect(preview.getByText(copy.imagePrompt, { exact: true })).toBeVisible();
    await expect(preview.getByText('彩色原图', { exact: true })).toBeVisible();
    for (const tool of [copy.smart, copy.outpaint]) {
      await preview.getByRole('button', { name: tool.name, exact: true }).click();
      const editor = page.getByRole('dialog', { name: tool.name, exact: true });
      const prompt = editor.getByRole('textbox', { name: tool.prompt, exact: true });
      await expect(prompt).toBeVisible();
      await expect(prompt).toHaveAttribute('placeholder', tool.placeholder);
      await expect(editor.getByRole('button', { name: copy.generate, exact: true })).toBeVisible();
      await page.keyboard.press('Escape');
      await expect(editor).toBeHidden();
    }
    await page.keyboard.press('Escape');
    await expect(preview).toBeHidden();
  };

  let previous: (typeof languageSwitchOrder)[number] = 'zh-CN';
  for (const locale of languageSwitchOrder) {
    await test.step(`Inspect result tools after switching to ${locale}`, async () => {
      await switchDisplayLanguage(page, previous, locale);
      await checkResultTools(labels[locale]);
    });
    await test.step(`Reopen result tools after reloading in ${locale}`, async () => {
      await page.reload();
      await expect(page.locator('html')).toHaveAttribute('lang', locale);
      await checkResultTools(labels[locale]);
    });
    previous = locale;
  }
});

test('switching languages preserves original prompts without calling a text model', async ({ page }) => {
  const prompt = '一只戴帽子的猫坐在窗边。';
  await seedImageResults(page, false, prompt);
  await configureAgentModel(page);
  await page.addInitScript(() => {
    localStorage.setItem('beike.autoTranslatePrompts', 'true');
  });

  await page.goto('/');
  await switchDisplayLanguage(page, 'zh-CN', 'en-US');
  await page.getByRole('complementary').getByRole('button', { name: sessionTitle, exact: true }).click();
  await expect(page.getByTitle(prompt, { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Details', exact: true }).click();
  const preview = page.getByRole('dialog', { name: 'Image preview', exact: true });
  await expect(preview.getByText(prompt, { exact: true })).toBeVisible();
  await expect(preview.getByRole('button', { name: 'Translate prompt', exact: true })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(preview).toBeHidden();

  await page.keyboard.press('Control+,');
  const settings = page.getByRole('dialog', { name: 'Settings', exact: true });
  await settings.getByRole('button', { name: 'Language', exact: true }).click();
  await expect(settings.getByRole('checkbox', { name: 'Translate prompts automatically', exact: true })).toHaveCount(0);
});
