import type { Page } from '@playwright/test';
import JSZip from 'jszip';
import { expect, test } from './browser-fixtures';

async function openHistory(page: Page) {
  const createdAt = Date.UTC(2026, 10, 18, 8);
  let tasks = [
    { id: 'cat', prompt: '橘猫写真', resultUrl: '/inspirations/thumbnails/gen_royal_cat.jpg', createdAt },
    { id: 'village', prompt: '村落风景', resultUrl: '/inspirations/childhood-village/poster.jpg', createdAt: createdAt - 86_400_000 },
  ].map(task => ({ ...task, mediaType: 'image', status: 'SUCCESS' }));
  const deletions: string[][] = [];
  await page.addInitScript(() => localStorage.setItem('beike_theme', 'dark'));
  await page.route('**/api/assets/tasks?*', route => route.fulfill({ json: { success: true, tasks, total: tasks.length } }));
  await page.route('**/api/assets/tasks', route => {
    expect(route.request().method()).toBe('DELETE');
    const { ids, urls } = route.request().postDataJSON();
    expect(urls).toEqual([]);
    deletions.push(ids);
    tasks = tasks.filter(task => !ids.includes(task.id));
    return route.fulfill({ json: { success: true, count: ids.length } });
  });
  await page.goto('/history');
  await expect(page.getByRole('img', { name: '橘猫写真' })).toBeVisible();
  return {
    deletions,
    toolbar: page.getByRole('group', { name: '批量操作', exact: true }),
    dialog: page.getByRole('alertdialog', { name: '确认删除', exact: true }),
  };
}

test('downloads the selected history and deletes only the confirmed records once', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { deletions, toolbar, dialog } = await openHistory(page);
  const preview = page.getByRole('button', { name: '预览：橘猫写真', exact: true });
  await preview.click({ button: 'right' });
  await page.getByRole('menuitem', { name: '删除', exact: true }).click();
  await expect(dialog).toHaveAccessibleDescription('删除后无法恢复。');
  await dialog.getByRole('button', { name: '取消', exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(preview).toBeVisible();
  expect(deletions).toEqual([]);
  await page.getByRole('button', { name: '批量操作', exact: true }).click();
  await page.getByRole('button', { name: '勾选：橘猫写真', exact: true }).click();
  const selected = page.getByRole('button', { name: '取消勾选：橘猫写真', exact: true });
  const remove = toolbar.getByRole('button', { name: '删除', exact: true });
  await expect(selected).toHaveAttribute('aria-pressed', 'true');
  const downloadButton = toolbar.getByRole('button', { name: '下载', exact: true });
  await expect(downloadButton).toBeEnabled();
  let exports = 0;
  await page.route('**/api/generate/export-zip', async route => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().postDataJSON().images).toEqual([
      { url: '/inspirations/thumbnails/gen_royal_cat.jpg', filename: '001_橘猫写真.jpg' },
    ]);
    exports++;
    const zip = new JSZip();
    zip.file('001_橘猫写真.jpg', 'fixture');
    return route.fulfill({ contentType: 'application/zip', body: await zip.generateAsync({ type: 'nodebuffer' }) });
  });
  const download = page.waitForEvent('download');
  await downloadButton.click();
  expect((await download).suggestedFilename()).toMatch(/^beike_batch_.*\.zip$/);
  expect(exports).toBe(1);
  await expect(selected).toHaveAttribute('aria-pressed', 'true');
  const toolbarBox = await toolbar.boundingBox();
  const cardBox = await selected.boundingBox();
  expect(toolbarBox!.y + toolbarBox!.height).toBeLessThanOrEqual(cardBox!.y);
  for (const action of ['Escape', '关闭', '取消']) {
    await remove.click();
    await expect(dialog).toHaveAccessibleDescription('删除后无法恢复。');
    await expect(dialog.getByRole('button', { name: '取消', exact: true })).toBeFocused();
    if (action === 'Escape') {
      await page.screenshot({ path: test.info().outputPath('history-delete-desktop.png'), animations: 'disabled' });
      await page.keyboard.press('Escape');
    } else {
      await dialog.getByRole('button', { name: action, exact: true }).click();
    }
    await expect(dialog).toBeHidden();
    await expect(remove).toBeFocused();
    await expect(selected).toHaveAttribute('aria-pressed', 'true');
    expect(deletions).toEqual([]);
  }
  await remove.click();
  await dialog.getByRole('button', { name: '删除', exact: true }).click();
  await expect(dialog).toBeHidden();
  const preserved = page.getByRole('button', { name: '预览：村落风景' });
  await expect(preserved).toBeVisible();
  await expect(page.getByRole('img', { name: '橘猫写真' })).toHaveCount(0);
  await page.reload();
  await expect(preserved).toBeVisible();
  await expect(page.getByRole('img', { name: '橘猫写真' })).toHaveCount(0);
  expect(deletions).toEqual([['cat']]);
});

test('deleting non-canvas history preserves old canvas media and saved library references', async ({ page }) => {
  const id = 'old-canvas-with-history';
  const imageUrl = '/app_logo.png?kept-canvas-source';
  const sharedUrl = '/storage/local/shared-result.png';
  const favoriteUrl = '/storage/local/collected-source.png';
  await page.addInitScript(({ id, imageUrl, sharedUrl, favoriteUrl }) => {
    if (localStorage.getItem('beike_canvas_projects_store')) return;
    const project = {
      id, title: '保留的旧画布', createdAt: 1, updatedAt: 2, edges: [],
      nodes: [{ id: 'source', type: 'image', title: '旧节点', x: 80, y: 80, width: 240, height: 180,
        imageUrl, referenceImageUrl: sharedUrl }],
    };
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [project] } }));
    localStorage.setItem('beike.custom_assets', JSON.stringify([{
      id: 'collected', name: '已收藏素材', category: 'file', mediaKind: 'image', mediaUrl: favoriteUrl, createdAt: 1, updatedAt: 1,
    }]));
  }, { id, imageUrl, sharedUrl, favoriteUrl });
  const createdAt = Date.now();
  const canvasTask = { id: 'canvas-archive', canvasProjectId: id, prompt: '旧画布归档', resultUrl: imageUrl, mediaType: 'image', status: 'SUCCESS', createdAt };
  const historyTask = { id: 'history-archive', prompt: '独立历史作品', resultUrl: sharedUrl, mediaType: 'image', status: 'SUCCESS', createdAt };
  let deleted = false;
  await page.route('**/api/assets/tasks?*', route => {
    const tasks = deleted ? [canvasTask] : [historyTask, canvasTask];
    return route.fulfill({ json: { success: true, tasks, total: tasks.length } });
  });
  await page.route('**/storage/local/shared-result.png*', route => route.fulfill({
    path: 'src/client/public/app_logo.png',
  }));
  await page.route('**/api/assets/tasks', route => {
    expect(route.request().method()).toBe('DELETE');
    expect(route.request().postDataJSON()).toMatchObject({
      ids: [historyTask.id], urls: [], protectUrls: expect.arrayContaining([sharedUrl, favoriteUrl]),
    });
    deleted = true;
    return route.fulfill({ json: { success: true, count: 1 } });
  });

  await page.goto('/history');
  await expect(page.getByRole('button', { name: '预览：独立历史作品' })).toBeVisible();
  await expect(page.getByRole('button', { name: '预览：旧画布归档' })).toHaveCount(0);
  await page.getByRole('button', { name: '批量操作', exact: true }).click();
  await page.getByRole('button', { name: '勾选：独立历史作品', exact: true }).click();
  await page.getByRole('group', { name: '批量操作' }).getByRole('button', { name: '删除', exact: true }).click();
  await page.getByRole('alertdialog', { name: '确认删除' }).getByRole('button', { name: '删除', exact: true }).click();
  await expect(page.getByRole('img', { name: '独立历史作品' })).toHaveCount(0);
  expect(deleted).toBe(true);

  await page.goto('/?view=canvas&project=' + id);
  await expect(page.locator('[data-canvas-node-id="source"] img[src*="kept-canvas-source"]')).toBeVisible();
});

test('fits the history selection tools and confirmation within a narrow viewport', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const { deletions, toolbar, dialog } = await openHistory(page);
  await page.getByRole('button', { name: '批量操作', exact: true }).click();
  await toolbar.getByRole('button', { name: '全选', exact: true }).click();
  await expect(page.getByRole('button', { name: /^取消勾选：/, pressed: true })).toHaveCount(2);
  for (const name of ['取消全选', '删除', '下载', '取消选择']) {
    await expect(toolbar.getByRole('button', { name, exact: true })).toBeInViewport({ ratio: 1 });
  }
  await toolbar.getByRole('button', { name: '删除', exact: true }).click();
  await expect(dialog).toBeInViewport({ ratio: 1 });
  await expect(dialog.getByRole('button', { name: '删除', exact: true })).toBeInViewport({ ratio: 1 });
  await page.screenshot({ path: test.info().outputPath('history-delete-mobile.png'), animations: 'disabled' });
  await dialog.getByRole('button', { name: '取消', exact: true }).click();
  await toolbar.getByRole('button', { name: '取消选择', exact: true }).click();
  await expect(toolbar).toBeHidden();
  await expect(page.getByRole('button', { name: '批量操作', exact: true })).toBeFocused();
  await expect(page.getByRole('button', { name: /^预览：/ })).toHaveCount(2);
  expect(deletions).toEqual([]);
});

test('right-click deletion targets the selected archive and its legacy draft when another card uses the same URL', async ({ page }) => {
  const createdAt = Date.now();
  const resultUrl = '/inspirations/thumbnails/gen_royal_cat.jpg';
  let tasks = ['A', 'B'].map(letter => ({
    id: 'archive-' + letter, taskId: 'provider-' + letter, prompt: '共享图片 ' + letter,
    resultUrl, mediaType: 'image', status: 'SUCCESS', createdAt,
  }));
  await page.addInitScript(args => {
    if (localStorage.getItem('drawing_history_v2')) return;
    const drafts = args.map((task, i) => ({ ...task, id: 'draft-' + i, dbId: i === 1 ? task.id : undefined, sessionId: 'test-session' }));
    localStorage.setItem('drawing_history_v2', JSON.stringify({ tasks: drafts, sessions: [{
      id: 'test-session', title: '图片', tasks: drafts, createdAt: args[0].createdAt,
    }], currentId: 'test-session', updatedAt: args[0].createdAt }));
  }, tasks);
  await page.route('**/api/assets/tasks?*', route => route.fulfill({ json: { success: true, tasks, total: tasks.length } }));
  const deletes: unknown[] = [];
  await page.route('**/api/assets/tasks', route => {
    const body = route.request().postDataJSON();
    deletes.push({ ids: body.ids, recordIds: body.recordIds, urls: body.urls });
    tasks = tasks.filter(task => !body.ids.includes(task.id));
    return route.fulfill({ json: { success: true, count: body.ids.length } });
  });
  await page.goto('/history');
  const selected = page.getByRole('button', { name: '预览：共享图片 A', exact: true });
  const sibling = page.getByRole('button', { name: '预览：共享图片 B', exact: true });
  await expect(sibling).toBeVisible();
  await expect(selected).toHaveAttribute('data-context-media-local-record-id', 'draft-0');
  await selected.click({ button: 'right' });
  await page.getByRole('menuitem', { name: '删除', exact: true }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: '删除', exact: true }).click();
  await expect(selected).toHaveCount(0);
  expect(deletes).toEqual([{ ids: ['archive-A'], recordIds: ['archive-A'], urls: [] }]);
  await expect(sibling).toBeVisible();
  await expect.poll(() => page.evaluate(() => JSON.parse(localStorage.getItem('drawing_deleted_keys') || '[]'))).toContain('record:draft-0');
  await page.reload();
  await expect(sibling).toBeVisible();
  await expect(selected).toHaveCount(0);
});
