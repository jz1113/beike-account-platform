import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { expect, test } from './browser-fixtures';

const png = readFileSync('src/client/public/app_logo.png');
const inline = 'data:image/png;base64,' + Buffer.concat([png, Buffer.alloc(100_000)]).toString('base64');

async function configureLibrary(page: Page) {
  await page.route('**/api/catalog/assets/library?*', route => route.fulfill({ json: { success: true, assets: [], total: 0 } }));
  await page.route('**/api/sales/studio-assets', route => route.fulfill({ json: { success: true } }));
  await page.route('**/api/sales/scripts', route => route.fulfill({ json: { success: true, items: [] } }));
  await page.route('**/api/assets/tasks?*', route => route.fulfill({ json: { success: true, tasks: [{
    id: 'inline-history', title: '影卫参考图', prompt: '影卫参考图', resultUrl: inline,
    mediaType: 'image', status: 'SUCCESS', createdAt: Date.now(),
  }], total: 1, page: 1, limit: 40 } }));
  await page.addInitScript(() => {
    // Exercise the same quota error as a full browser without filling unrelated app storage.
    const original = Storage.prototype.setItem;
    Storage.prototype.setItem = function(key, value) {
      if (key === 'beike.custom_assets' && value.length > 64_000) {
        throw new DOMException('Storage quota exceeded', 'QuotaExceededError');
      }
      return original.call(this, key, value);
    };
  });
}

async function pickHistoryCharacter(page: Page) {
  await page.getByRole('button', { name: '新增角色', exact: true }).click();
  const editor = page.getByRole('dialog', { name: '设置角色', exact: true });
  await editor.getByRole('button', { name: '从生成历史添加', exact: true }).click();
  const picker = page.getByRole('dialog', { name: '从生成历史添加', exact: true });
  await picker.getByRole('checkbox', { name: '影卫参考图', exact: true }).click();
  await picker.getByRole('button', { name: '确认', exact: true }).click();
  await editor.getByRole('textbox', { name: /^名称/ }).fill('主角：影卫沈墨');
  await editor.getByRole('textbox', { name: '描述', exact: true }).fill('第1–4集贯穿，持剑');
  return editor;
}

test('saves inline history and legacy characters within quota and retains them after reload', async ({ page }) => {
  await configureLibrary(page);
  await page.addInitScript(() => {
    if (localStorage.getItem('beike_canvas_projects_store')) return;
    const nodes = [{ id: 'legacy-clip', type: 'gen-video', nodeName: '旧画布视频',
      content: '/app_logo.png?canvas-current', settings: {
        generationVersions: [{ originalUrl: '/app_logo.png?canvas-older', mediaType: 'video' }],
      } }];
    const project = { id: 'library-separate-canvas', title: '素材库之外的旧画布', createdAt: 1, updatedAt: 2, nodes: [], edges: [],
      studioScene: { nodes, connections: [], groups: [], strokes: [], textBoxes: [], view: { x: 0, y: 0, zoom: 1 } } };
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [project] } }));
  });
  await page.addInitScript(legacy => {
    if (localStorage.getItem('beike.custom_assets')) return;
    localStorage.setItem('beike.custom_assets', JSON.stringify([{
      id: 'old-character', category: 'file', name: '旧角色', folder: '人物/男/青年', mediaKind: 'image',
      mediaUrl: legacy, coverUrl: legacy, createdAt: 1, updatedAt: 1,
    }]));
  }, 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jZ5kAAAAASUVORK5CYII=');
  let uploads = 0;
  await page.route('**/api/assets/storage/upload', async route => {
    uploads++;
    expect(route.request().headers()['content-type']).toContain('multipart/form-data');
    await route.continue();
  });
  await page.goto('/library');
  await expect(page.getByText('旧角色', { exact: true })).toBeVisible();
  await expect(page.getByText('影卫参考图', { exact: true })).toHaveCount(0);
  await expect(page.getByText('素材库之外的旧画布', { exact: true })).toHaveCount(0);
  await expect(page.locator('img[src*="canvas-current"], img[src*="canvas-older"], video[src*="canvas-current"], video[src*="canvas-older"]')).toHaveCount(0);
  const editor = await pickHistoryCharacter(page);
  await editor.getByRole('button', { name: '保存', exact: true }).click();
  await expect(editor).toBeHidden();
  await expect(page.getByText('主角：影卫沈墨', { exact: true })).toBeVisible();
  expect(uploads).toBe(2);
  const saved = await page.evaluate(() => JSON.parse(localStorage.getItem('beike.custom_assets')!));
  expect(saved).toHaveLength(2);
  expect(JSON.stringify(saved)).not.toContain('data:');
  expect(saved.find((item: { id: string }) => item.id === 'old-character')).toMatchObject({ name: '旧角色', folder: '人物/男/青年', createdAt: 1 });
  for (const item of saved) {
    expect(item.mediaUrl).toMatch(/^\/storage\//);
    const response = await page.request.get(item.mediaUrl);
    expect(response.ok()).toBe(true);
    expect(response.headers()['content-type']).toContain('image/');
  }
  await page.reload();
  await expect(page.getByText('主角：影卫沈墨', { exact: true })).toBeVisible();
  await expect(page.getByText('旧角色', { exact: true })).toBeVisible();
});

test('retains the editor after a failed history upload and allows a successful retry', async ({ page }) => {
  await configureLibrary(page);
  let uploads = 0;
  await page.route('**/api/assets/storage/upload', async route => {
    uploads++;
    if (uploads === 1) return route.fulfill({ status: 503, json: { success: false, error: '素材文件暂时无法保存' } });
    await route.continue();
  });
  await page.goto('/library');
  const editor = await pickHistoryCharacter(page);
  await editor.getByRole('button', { name: '保存', exact: true }).click();
  await expect(editor.getByRole('alert')).toHaveText('素材文件暂时无法保存');
  await expect(editor.getByRole('textbox', { name: /^名称/ })).toHaveValue('主角：影卫沈墨');
  expect(await page.evaluate(() => localStorage.getItem('beike.custom_assets'))).toBeNull();
  await editor.getByRole('button', { name: '保存', exact: true }).click();
  await expect(editor).toBeHidden();
  await expect(page.getByText('主角：影卫沈墨', { exact: true })).toBeVisible();
  expect(uploads).toBe(2);
});

test('keeps failed history previews visible and retries only the requested image', async ({ page }) => {
  const remote = 'https://history-fixture.invalid/result.png';
  const createdAt = Date.now();
  let checks = 0;
  await page.route('**/api/assets/tasks', route => {
    expect(route.request().method()).toBe('DELETE');
    expect(route.request().postDataJSON()).toEqual({ expiredImage: { id: 'remote', resultUrl: remote } });
    checks++;
    return route.fulfill({ json: { success: true, count: 0 } });
  });
  await page.route('**/api/assets/tasks?*', route => route.fulfill({ json: {
    success: true, total: 3, tasks: [
      { id: 'remote', prompt: '远程作品', resultUrl: remote, mediaType: 'image', status: 'SUCCESS', createdAt },
      { id: 'local', prompt: '本地作品', resultUrl: '/storage/local/fixture.png?version=2', mediaType: 'image', status: 'SUCCESS', createdAt },
      { id: 'missing', prompt: '早期作品', mediaType: 'image', status: 'SUCCESS', createdAt },
    ],
  } }));
  let localRequests = 0;
  await page.route('**/storage/local/fixture.png?*', route => {
    const params = new URL(route.request().url()).searchParams;
    expect(params.get('version')).toBe('2');
    expect(params.get('thumb')).toBe('1');
    localRequests++;
    return route.fulfill({ contentType: 'image/png', body: png });
  });

  const attempts: string[] = [];
  let releaseThumbnail!: () => void;
  const firstThumbnail = new Promise<void>(resolve => { releaseThumbnail = resolve; });
  let recovered = false;
  await page.route('**/api/system/proxy-image?*', async route => {
    const params = new URL(route.request().url()).searchParams;
    expect(params.get('url')).toBe(remote);
    if (params.has('thumb')) {
      attempts.push('thumbnail');
      if (!recovered) await firstThumbnail;
    } else {
      attempts.push('original');
    }
    return recovered
      ? route.fulfill({ contentType: 'image/png', body: png })
      : route.fulfill({ status: 502, headers: { 'cache-control': 'no-store' } });
  });
  await page.route(remote, route => {
    attempts.push('direct');
    return route.fulfill({ status: 404 });
  });

  await page.goto('/history');
  const preview = page.getByRole('button', { name: '预览：远程作品' });
  const card = preview.locator('..');
  await expect(card.getByText('正在加载图片…', { exact: true })).toBeVisible();
  releaseThumbnail();
  await expect(card.getByText('图片暂时无法加载', { exact: true })).toBeVisible();
  await expect(preview).toBeVisible();
  await expect(page.getByText('图片文件缺失', { exact: true })).toBeVisible();
  expect(attempts).toEqual(['thumbnail', 'original', 'direct']);
  await expect.poll(() => checks).toBe(1);

  recovered = true;
  await page.getByRole('button', { name: '重试：远程作品' }).click();
  await expect.poll(() => page.getByRole('img', { name: '远程作品' }).evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
  await expect(page.getByText('图片暂时无法加载', { exact: true })).toBeHidden();
  expect(attempts).toEqual(['thumbnail', 'original', 'direct', 'thumbnail']);
  expect(localRequests).toBe(1);
});

test('removes confirmed expired images and their cached drafts while preserving sibling outputs after reload', async ({ page }) => {
  const resultUrl = 'https://history-fixture.invalid/expired.png';
  const createdAt = Date.now();
  const expired = { id: 'expired-output', taskId: 'shared-job', prompt: '过期作品', resultUrl, mediaType: 'image', status: 'SUCCESS', createdAt };
  const sibling = { ...expired, id: 'healthy-output', prompt: '同批有效作品', resultUrl: inline };
  await page.addInitScript(task => {
    if (localStorage.getItem('drawing_history_v2')) return;
    const local = { ...task, id: 'browser-draft', sessionId: 'cached-session' };
    localStorage.setItem('drawing_history_v2', JSON.stringify({
      tasks: [local], sessions: [{ id: local.sessionId, title: '参考图', tasks: [local], createdAt: task.createdAt }],
      currentId: local.sessionId, updatedAt: task.createdAt,
    }));
  }, expired);
  let removed = false;
  let verifications = 0;
  let listRequests = 0;
  await page.route('**/api/assets/tasks?*', route => {
    listRequests++;
    const tasks = removed ? [sibling] : [expired, sibling];
    return route.fulfill({ json: { success: true, tasks, total: tasks.length } });
  });
  await page.route('**/api/system/proxy-image?*', route => route.fulfill({ status: 404 }));
  await page.route(resultUrl, route => route.fulfill({ status: 404 }));
  await page.route('**/api/assets/tasks', route => {
    expect(route.request().method()).toBe('DELETE');
    expect(route.request().postDataJSON()).toEqual({ expiredImage: { id: expired.id, resultUrl } });
    verifications++;
    removed = true;
    return route.fulfill({ json: { success: true, count: 1 } });
  });
  await page.goto('/history');
  const healthy = page.getByRole('img', { name: sibling.prompt });
  await expect.poll(() => verifications).toBe(1);
  await expect(page.getByRole('button', { name: '预览：过期作品' })).toHaveCount(0);
  await expect(healthy).toBeVisible();
  const tombstones = await page.evaluate(() => JSON.parse(localStorage.getItem('drawing_deleted_keys') || '[]'));
  expect(tombstones).toEqual(expect.arrayContaining([
    'history-image:' + JSON.stringify([expired.id, resultUrl]),
    'history-image:' + JSON.stringify(['browser-draft', resultUrl]),
  ]));
  expect(tombstones).not.toContain('shared-job');
  expect(tombstones).not.toContain(resultUrl);
  const previousLists = listRequests;
  await page.reload();
  await expect.poll(() => listRequests).toBeGreaterThan(previousLists);
  await expect(healthy).toBeVisible();
  await expect(page.getByRole('button', { name: '预览：过期作品' })).toHaveCount(0);
  expect(verifications).toBe(1);
});

test('keeps a replacement archived while an earlier expiry check is returning', async ({ page }) => {
  const remote = 'https://history-fixture.invalid/rotated.png';
  const original = { id: 'rotating', resultUrl: remote, prompt: '旧地址', mediaType: 'image', status: 'SUCCESS', createdAt: Date.now() };
  const replacement = { ...original, resultUrl: inline, prompt: '已归档作品' };
  let current = original;
  let confirmed = false;
  let finishCheck!: () => void;
  let finishRefetch!: () => void;
  const checking = new Promise<void>(resolve => { finishCheck = resolve; });
  const refetching = new Promise<void>(resolve => { finishRefetch = resolve; });
  await page.route('**/api/assets/tasks?*', async route => {
    if (confirmed) await refetching;
    return route.fulfill({ json: { success: true, tasks: [current], total: 1 } });
  });
  await page.route('**/api/system/proxy-image?*', route => route.fulfill({ status: 410 }));
  await page.route(remote, route => route.fulfill({ status: 410 }));
  await page.route('**/api/assets/tasks', async route => {
    expect(route.request().postDataJSON()).toEqual({ expiredImage: { id: original.id, resultUrl: remote } });
    await checking;
    confirmed = true;
    return route.fulfill({ json: { success: true, count: 1 } });
  });

  const verification = page.waitForRequest(request => request.method() === 'DELETE' && request.url().endsWith('/api/assets/tasks'));
  await page.goto('/history');
  await verification;
  current = replacement;
  await page.evaluate(() => window.dispatchEvent(new Event('azhuo:generation-completed')));
  const restored = page.getByRole('img', { name: replacement.prompt });
  await expect(restored).toBeVisible();
  const reconciliation = page.waitForRequest('**/api/assets/tasks?*');
  finishCheck();
  try {
    await reconciliation;
    await expect(restored).toBeVisible();
  } finally {
    finishRefetch();
  }
  await page.reload();
  await expect(restored).toBeVisible();
});

test('素材库只下载两个可视预览，离开后取消排队，返回可重试且保留错误占位', async ({ page }) => {
  await configureLibrary(page);
  await page.addInitScript(() => {
    localStorage.setItem('beike.custom_assets', JSON.stringify(Array.from({ length: 40 }, (_, index) => ({
      id: 'limit-' + index, name: '限流角色' + index, category: 'file', folder: '人物/男/青年',
      mediaKind: 'image', mediaUrl: '/storage/sample/library-limit-' + index + '.png', createdAt: index + 1,
    }))));
  });
  const requests: import('@playwright/test').Route[] = [];
  await page.route('**/storage/sample/library-limit-*.png?*', route => { requests.push(route); });
  await page.goto('/library', { waitUntil: 'domcontentloaded' });
  const images = page.locator('.bml-preview img[src*="library-limit-"]');
  await expect(images).toHaveCount(2);
  await expect.poll(() => requests.length).toBe(2);
  const pendingNodes = await images.elementHandles();
  await page.locator('a[href="/history"]').first().click();
  await expect(page).toHaveURL(/\/history$/);
  for (const node of pendingNodes) await expect.poll(() => node.getAttribute('src')).toBeNull();
  await page.locator('a[href="/library"]').first().click();
  await expect(images).toHaveCount(2);
  await expect.poll(() => requests.length).toBe(4);

  const failed = requests[2];
  const broken = new URL(failed.request().url()).pathname;
  const card = page.locator('article').filter({ has: page.locator('img[src*="' + broken + '"]') });
  const name = await card.locator('.bml-caption strong').innerText();
  await failed.fulfill({ status: 404 });
  await expect(page.locator('article').filter({ hasText: name }).locator('.bml-fallback-cover').first()).toBeVisible();
  await expect.poll(() => requests.length).toBe(5);
  await requests[3].fulfill({ contentType: 'image/png', body: png, headers: { 'cache-control': 'public, max-age=3600' } });
  await expect.poll(() => images.evaluateAll(nodes => nodes.some(n => (n as HTMLImageElement).naturalWidth > 0))).toBe(true);
});
