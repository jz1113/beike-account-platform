import type { Locator, Page } from '@playwright/test';
import type { CanvasProject } from '../../../src/client/features/canvas/model/types';
import { configureModalityModels, expect, test } from './browser-fixtures';

async function readColor(locator: Locator, property: string) {
  return locator.evaluate((element, name) => {
    const context = document.createElement('canvas').getContext('2d')!;
    context.fillStyle = getComputedStyle(element).getPropertyValue(name);
    context.fillRect(0, 0, 1, 1);
    return Array.from(context.getImageData(0, 0, 1, 1).data);
  }, property);
}

function expectNeutralColor([red, green, blue, alpha]: number[]) {
  expect(alpha).toBe(255);
  expect(Math.max(red, green, blue) - Math.min(red, green, blue)).toBeLessThanOrEqual(2);
  return red;
}

async function openDrawing(page: Page, kind: 'image' | 'video', extra: CanvasProject['nodes'] = []) {
  const title = '提示词预设测试';
  const model = kind === 'image' ? 'gpt-image-2' : 'doubao-seedance-2.5';
  const project: CanvasProject = {
    id: 'prompt-presets',
    title,
    createdAt: 1,
    updatedAt: 2,
    viewport: { x: 0, y: 0, zoom: 1 },
    nodes: [
      { id: 'reference', type: 'image', title: '产品参考', x: 120, y: 140, width: 200, height: 160, createdAt: 1, imageUrl: '/app_logo.png' },
      {
        id: 'drawing', type: 'drawing', generationKind: kind, title: '生成节点', x: 430, y: 140, width: 300, height: 180, createdAt: 1,
        content: kind === 'image' ? '傍晚的桌面，保留暖色逆光。' : '',
        referenceNodeIds: ['reference'],
        drawing: { model, aspect: '16:9', quality: kind === 'image' ? 'low' : '720P', count: 1, references: [] },
      },
    ],
    edges: [{ id: 'reference-edge', sourceNodeId: 'reference', targetNodeId: 'drawing' }],
  };
  project.nodes.push(...extra);
  await configureModalityModels(page, [{ modality: kind, models: [{ id: model, name: model, modelId: model, modality: kind }] }]);
  await page.addInitScript((seed) => {
    if (localStorage.getItem('fixture-prompt-presets')) return;
    localStorage.setItem('fixture-prompt-presets', '1');
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [seed] } }));
    localStorage.setItem('qiaodoumayi_prompt_library', JSON.stringify([
      { id: 'custom-legacy', name: '旧版收藏', prompt: '已有的自定义正文。', custom: true },
    ]));
  }, project);
  await page.goto('/?view=canvas&project=' + project.id);
  await expect(page.getByRole('heading', { name: title, exact: true })).toBeVisible();
  const drawing = page.locator('[data-canvas-node-id="drawing"]').getByTestId('drawing-preview');
  await drawing.click();
  const panel = page.locator('[data-gen-prompt-panel="true"]');
  const trigger = panel.getByRole('button', { name: '预设提示词', exact: true });
  const addReference = panel.getByRole('button', { name: '上传或添加参考素材', exact: true });
  await expect(trigger).toHaveAttribute('title', '预设提示词');
  await expect(trigger).toHaveText('');
  await expect.poll(async () => {
    const [preset, add] = await Promise.all([trigger.boundingBox(), addReference.boundingBox()]);
    return preset && add && add.x < preset.x && preset.y === add.y &&
      preset.width === preset.height && preset.width === add.width && preset.height === add.height;
  }).toBe(true);
  const library = page.getByRole('dialog', { name: '预设提示词', exact: true });
  const prompt = panel.getByRole('textbox', { name: '生成提示词', exact: true });
  return { drawing, panel, trigger, library, prompt };
}

test('opens the prompt library separately and submits its editable linked text with the drawing draft', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('beike_theme', 'light'));
  const { drawing, panel, trigger, library, prompt } = await openDrawing(page, 'image');
  await panel.getByRole('button', { name: '引用图片1', exact: true }).click();
  await expect(prompt.locator('[data-mention-media-id="canvas-node:reference"]')).toBeVisible();

  await trigger.click();
  const search = library.getByRole('searchbox', { name: '搜索提示词' });
  await expect(search).toBeFocused();
  const selectedTab = library.getByRole('button', { name: '官方提示词库', pressed: true });
  expect(expectNeutralColor(await readColor(selectedTab, 'border-bottom-color'))).toBeLessThan(150);
  await expect(library).toHaveAttribute('aria-modal', 'true');
  await expect(prompt).toContainText('傍晚的桌面');
  await expect(library.getByRole('region', { name: '提示词预览' })).toHaveCount(0);
  await expect(library.locator('footer')).toHaveCount(0);
  await library.getByRole('combobox', { name: '提示词分类' }).selectOption('quality');
  await search.fill('GPT噪点消除');
  await expect(library.getByRole('button', { name: '画面降噪去脏', exact: true })).toBeVisible();
  await search.fill('糊图');
  await library.getByRole('button', { name: '糊图变高清', exact: true }).click();
  const previewDialog = page.getByRole('dialog', { name: '糊图变高清', exact: true });
  await expect(previewDialog.getByRole('region', { name: '提示词预览' })).toContainText('轻度模糊');
  const previewAction = previewDialog.getByRole('button', { name: '添加到画布', exact: true });
  expect(expectNeutralColor(await readColor(previewAction, 'background-color'))).toBeLessThan(100);
  await expect(library).toBeHidden();
  await page.keyboard.press('Escape');
  await expect(previewDialog).toBeHidden();
  await expect(search).toHaveValue('糊图');
  await expect(library.getByRole('button', { name: '糊图变高清', exact: true })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(trigger).toBeFocused();

  await panel.getByRole('button', { name: '展开生成参数' }).click();
  const parameters = page.getByRole('dialog', { name: '展开生成参数' });
  await expect(parameters.getByRole('button', { name: '常用提示词库' })).toHaveCount(0);
  await parameters.press('Escape');
  await trigger.click();
  await search.fill('杂物消失');
  await expect(library.getByRole('button', { name: '杂物消失', exact: true })).toContainText('移除原图中明确指定的杂物');
  await library.getByRole('button', { name: '杂物消失', exact: true }).hover();
  await library.getByRole('button', { name: '添加并引用「杂物消失」', exact: true }).click();
  await expect(library).toBeHidden();
  await expect(trigger).toBeFocused();
  await expect(prompt).toContainText('傍晚的桌面');
  await expect(prompt).not.toContainText('移除原图中明确指定的杂物');
  await expect(prompt.locator('[data-mention-media-id="canvas-node:reference"]')).toBeVisible();

  const connection = page.getByRole('button', { name: '选择连线 杂物消失 → 生成节点', exact: true });
  await expect(connection).toHaveCount(1);
  await expect(panel.getByRole('button', { name: '断开 杂物消失', exact: true })).toBeAttached();
  await trigger.click();
  await search.fill('杂物消失');
  await library.getByRole('button', { name: '杂物消失', exact: true }).hover();
  await library.getByRole('button', { name: '添加并引用「杂物消失」', exact: true }).click();
  await expect(connection).toHaveCount(1);

  const textNode = page.locator('[data-canvas-node-id]').filter({ has: page.getByText('移除原图中明确指定的杂物', { exact: false }) });
  const textEditor = textNode.getByRole('textbox', { name: '文本内容', exact: true });
  const textPreview = textNode.getByTestId('drawing-preview');
  await textPreview.click();
  await expect(textNode).toHaveAttribute('data-node-selected', 'true');
  await textPreview.dblclick();
  await expect(textEditor).toBeEditable();
  await textEditor.fill('只清理桌面左侧的杂物。');
  await drawing.click();
  const submitted: string[] = [];
  await page.route('**/api/generate/image', route => {
    submitted.push(route.request().postDataJSON().prompt);
    return route.fulfill({ json: { success: true, status: 'SUCCESS', resultUrl: '/app_logo.png' } });
  });
  await panel.getByRole('button', { name: '开始绘图', exact: true }).click();
  await expect.poll(() => submitted[0] || '').toContain('只清理桌面左侧的杂物');
  expect(submitted[0]).toContain('傍晚的桌面');
});

test('distinguishes video presets and retains custom prompts across reloads', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('beike_theme', 'dark'));
  const { drawing, trigger, library, prompt } = await openDrawing(page, 'video');
  const pulse = page.locator('[data-connection-edge-pulse]');
  await expect(pulse).toHaveCount(1);
  const pulsePeak = page.locator('#canvas-edge-pulse-grad stop').nth(1);
  expect(expectNeutralColor(await readColor(pulsePeak, 'stop-color'))).toBeGreaterThan(175);
  await trigger.click();
  const selectedTab = library.getByRole('button', { name: '官方提示词库', pressed: true });
  expect(expectNeutralColor(await readColor(selectedTab, 'border-bottom-color'))).toBeGreaterThan(175);
  const desktopViewport = page.viewportSize()!;
  await page.setViewportSize({ width: 390, height: 680 });
  await expect(library).toBeInViewport({ ratio: 1 });
  await page.setViewportSize(desktopViewport);
  const search = library.getByRole('searchbox', { name: '搜索提示词' });
  await search.fill('杂物消失');
  await expect(library.getByRole('status')).toHaveText('没有找到匹配的提示词');
  await search.clear();
  await library.getByRole('combobox', { name: '提示词分类' }).selectOption('audio');
  const audioCard = library.getByRole('button', { name: '背景配乐 · 纯音乐', exact: true });
  await audioCard.hover();
  const cardAction = library.getByRole('button', { name: '添加并引用「背景配乐 · 纯音乐」' });
  await expect(cardAction).toHaveCSS('opacity', '1');
  expect(expectNeutralColor(await readColor(cardAction, 'background-color'))).toBeGreaterThan(220);
  await audioCard.click();
  const previewDialog = page.getByRole('dialog', { name: '背景配乐 · 纯音乐', exact: true });
  await expect(previewDialog.getByRole('region', { name: '提示词预览' })).toContainText('使用纯器乐');
  const previewAction = previewDialog.getByRole('button', { name: '添加到画布', exact: true });
  expect(expectNeutralColor(await readColor(previewAction, 'background-color'))).toBeGreaterThan(220);
  expect(expectNeutralColor(await readColor(previewAction, 'color'))).toBeLessThan(80);
  await previewAction.click();
  await expect(prompt).toHaveText('');
  const connection = page.getByRole('button', { name: '选择连线 背景配乐 · 纯音乐 → 生成节点', exact: true });
  await expect(connection).toHaveCount(1);
  await prompt.fill('配乐采用单簧管。');

  await trigger.click();
  await library.getByRole('button', { name: '我的提示词库', exact: true }).click();
  await library.getByRole('button', { name: '收藏当前提示词' }).click();
  const name = library.getByRole('textbox', { name: '输入词条名称' });
  await name.fill('我的配乐');
  await name.press('Enter');
  await expect(library.getByRole('button', { name: '我的配乐', exact: true })).toBeVisible();
  await page.reload();
  await drawing.click();
  await expect(connection).toHaveCount(1);
  await trigger.click();
  await library.getByRole('button', { name: '最近使用', exact: true }).click();
  await expect(library.getByRole('button', { name: '背景配乐 · 纯音乐', exact: true })).toBeVisible();
  await library.getByRole('button', { name: '我的提示词库', exact: true }).click();
  await expect(library.getByRole('button', { name: '旧版收藏', exact: true })).toBeVisible();
  await expect(library.getByRole('button', { name: '我的配乐', exact: true })).toBeVisible();
  await library.getByRole('button', { name: '关闭', exact: true }).click();
  await page.getByRole('button', { name: '断开 背景配乐 · 纯音乐', exact: true }).click();
  await expect(connection).toHaveCount(0);
  await Promise.all([
    page.evaluate(() => new Promise<void>(resolve => window.addEventListener('canvas-save-complete', () => resolve(), { once: true }))),
    page.getByTestId('canvas-viewport').press('Control+s'),
  ]);
  await page.reload();
  await expect(drawing).toBeVisible();
  await expect(connection).toHaveCount(0);
});

test('copies a preset and edits official and personal prompts in a separate dialog', async ({ page }) => {
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
  const { drawing, trigger, library } = await openDrawing(page, 'image');
  await trigger.click();
  const search = library.getByRole('searchbox', { name: '搜索提示词' });
  await search.fill('糊图');
  const more = library.getByRole('button', { name: '糊图变高清的更多操作', exact: true });
  const menu = library.getByRole('menu', { name: '更多操作' });
  await more.click();
  await expect(menu.getByRole('menuitem', { name: '复制', exact: true })).toBeFocused();
  await menu.getByRole('menuitem', { name: '复制', exact: true }).click();
  await expect(library.getByRole('status')).toContainText('已复制提示词');
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toContain('轻度模糊');

  await more.click();
  await menu.getByRole('menuitem', { name: '编辑', exact: true }).click();
  const edit = page.getByRole('dialog', { name: '编辑提示词', exact: true });
  await expect(library).toBeHidden();
  await edit.getByRole('textbox', { name: '输入词条名称' }).fill('我的清晰化');
  await edit.getByRole('textbox', { name: '提示词正文' }).fill('保持边角清晰。');
  await edit.getByRole('button', { name: '保存为我的' }).click();
  await expect(edit).toBeHidden();
  await expect(search).toHaveValue('糊图');
  await expect(library.getByRole('button', { name: '糊图变高清', exact: true })).toContainText('轻度模糊');

  await search.clear();
  await library.getByRole('button', { name: '我的提示词库', exact: true }).click();
  await library.getByRole('button', { name: '我的清晰化的更多操作', exact: true }).click();
  await menu.getByRole('menuitem', { name: '编辑', exact: true }).click();
  await edit.getByRole('textbox', { name: '提示词正文' }).fill('保持边角和主体纹理清晰。');
  await edit.getByRole('button', { name: '保存', exact: true }).click();
  await page.reload();
  await drawing.click();
  await trigger.click();
  await library.getByRole('button', { name: '我的提示词库', exact: true }).click();
  await library.getByRole('button', { name: '我的清晰化的更多操作', exact: true }).click();
  await menu.getByRole('menuitem', { name: '查看', exact: true }).click();
  const preview = page.getByRole('dialog', { name: '我的清晰化', exact: true });
  await expect(preview.getByRole('region', { name: '提示词预览' })).toHaveText('保持边角和主体纹理清晰。');
});

test('merges edits from two prompt libraries and keeps a conflicting draft', async ({ page, context }) => {
  const second = await context.newPage();
  const firstView = await openDrawing(page, 'image');
  const secondView = await openDrawing(second, 'image');
  const views = [firstView, secondView];
  await Promise.all(views.map(async ({ trigger, library }) => {
    await trigger.click();
    await library.getByRole('button', { name: '我的提示词库', exact: true }).click();
  }));

  // Starting from the same legacy collection, both tabs add a different item.
  await Promise.all(views.map(async ({ library }, index) => {
    await library.getByRole('button', { name: '收藏当前提示词' }).click();
    const input = library.getByRole('textbox', { name: '输入词条名称' });
    await input.fill('分页面收藏' + index);
    await input.press('Enter');
  }));
  for (const { library } of views) {
    for (const name of ['分页面收藏0', '分页面收藏1', '旧版收藏']) {
      await expect(library.getByRole('button', { name, exact: true })).toBeVisible();
    }
  }

  const dialogs = await Promise.all(views.map(async ({ library }, index) => {
    await library.getByRole('button', { name: '旧版收藏的更多操作', exact: true }).click();
    await library.getByRole('menuitem', { name: '编辑', exact: true }).click();
    const edit = [page, second][index].getByRole('dialog', { name: '编辑提示词', exact: true });
    await edit.getByRole('textbox', { name: '提示词正文' }).fill('同一词条修改' + index);
    return edit;
  }));
  await dialogs[0].getByRole('button', { name: '保存', exact: true }).click();
  await expect(dialogs[0]).toBeHidden();
  await dialogs[1].getByRole('button', { name: '保存', exact: true }).click();
  await expect(dialogs[1].getByRole('alert')).toBeVisible();
  await expect(dialogs[1].getByRole('textbox', { name: '提示词正文' })).toHaveValue('同一词条修改1');
  await dialogs[1].getByRole('button', { name: '取消', exact: true }).click();
  await secondView.library.getByRole('button', { name: '旧版收藏', exact: true }).click();
  const preview = second.getByRole('dialog', { name: '旧版收藏', exact: true });
  await expect(preview.getByRole('region', { name: '提示词预览' })).toHaveText('同一词条修改0');

  await firstView.library.getByRole('button', { name: '旧版收藏的更多操作', exact: true }).click();
  await firstView.library.getByRole('menuitem', { name: '编辑', exact: true }).click();
  await dialogs[0].getByRole('textbox', { name: '提示词正文' }).fill('删除后的旧草稿');
  await preview.getByRole('button', { name: /删除.*旧版收藏/ }).click();
  await expect(preview).toBeHidden();
  await dialogs[0].getByRole('button', { name: '保存', exact: true }).click();
  await expect(dialogs[0].getByRole('alert')).toContainText('修改或删除');
  await dialogs[0].getByRole('button', { name: '取消', exact: true }).click();
  await expect(firstView.library.getByRole('button', { name: '旧版收藏', exact: true })).toHaveCount(0);
});

test('only offers connectable upstream sources when selecting canvas references', async ({ page }) => {
  const textNode = (id: string, title: string, referenceNodeIds: string[]) => ({
    id, title, referenceNodeIds, type: 'prompt' as const, content: title, createdAt: 1,
    x: 980, y: 0, width: 150, height: 180,
  });
  const { panel } = await openDrawing(page, 'image', [
    textNode('direct', '直接下游', ['drawing']), textNode('child', '间接下游', ['direct']),
    { ...textNode('locked', '锁定词条', []), layerLocked: true }, textNode('allowed', '独立词条', []),
  ]);
  await panel.getByRole('button', { name: '上传或添加参考素材' }).click();
  await page.getByRole('menuitem', { name: /画布参考/ }).click();
  const menu = page.getByRole('menu');
  await expect(menu.getByRole('button', { name: /下游|锁定词条/ })).toHaveCount(0);
  await menu.getByRole('button', { name: /独立词条/ }).click();
  await expect(page.getByRole('button', { name: '选择连线 独立词条 → 生成节点', exact: true })).toHaveCount(1);
});
