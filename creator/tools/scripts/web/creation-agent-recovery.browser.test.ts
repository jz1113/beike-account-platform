import { readFileSync } from 'node:fs';
import type { BrowserContext, Page } from '@playwright/test';
import { fixtureVideoPath, failedAgentReply, expect, test, openAssistantDrawer } from './browser-fixtures';

const route = { id: 'recovery-route', modelId: 'gpt-6.1-sol', name: '恢复测试模型', channelId: 'recovery-provider', modality: 'chat' };
const provider = { id: 'recovery-provider', name: '恢复测试渠道', baseUrl: 'https://recovery.example/v1', apiKey: 'test-fixture', providerType: 'openai', enabled: true };
const originalImage = '/storage/local/assistant-attachments/original.png';
const firstVideo = '/storage/local/browser-test/source.mp4';
const latestVideo = '/storage/local/browser-test/timeline.mp4';

async function openSidebar(page: Page) {
  await page.goto('/?view=video_sales');
  await page.getByRole('region', { name: '最近画布' }).getByRole('button', { name: '新建画布', exact: true }).click();
  await openAssistantDrawer(page, true);
  return page.getByRole('dialog', { name: '贝壳 Agent 助手' });
}

function countAssistantRequests(context: BrowserContext, page?: Page) {
  const counts = { upload: 0, submit: 0, query: 0, seal: 0 };
  context.on('request', request => {
    if (page && request.frame().page() !== page) return;
    const path = new URL(request.url()).pathname;
    if (path === '/api/assistant/media') counts.upload++;
    if (path === '/api/assistant/turn/start') counts.submit++;
    if (path.startsWith('/api/assistant/turns/') && path.endsWith('/snapshot')) counts.query++;
    if (path === '/api/assistant/turn/seal-unclaimed') counts.seal++;
  });
  return counts;
}

test('sidebar excludes local media before uploading and reuses the selected inputs on retry', async ({ page }) => {
  const sessionId = 'sidebar-media-scope';
  await page.addInitScript(({ sessionId, originalImage }) => {
    const now = Date.now();
    if (localStorage.getItem('ai_assistant_current_session_id')) return;
    localStorage.setItem('ai_assistant_current_session_id', sessionId);
    localStorage.setItem('ai_assistant_sessions', JSON.stringify([{ id: sessionId, title: '侧栏素材范围', createdAt: now, updatedAt: now, messages: [
      { id: 'scope-old-input', role: 'user', timestamp: now, content: '第一轮', attachments: [{ type: 'image', url: originalImage }] },
      { id: 'scope-old-reply', role: 'assistant', timestamp: now + 1, content: '第一轮已完成' },
    ] }]));
  }, { sessionId, originalImage });
  const selectedImage = '/storage/local/assistant-attachments/selected-second.png';
  let uploads = 0;
  const posts: unknown[][] = [];
  const ids: string[] = [];
  await page.route('**/api/assistant/media', request => {
    uploads++;
    return request.fulfill({ json: { success: true, url: selectedImage } });
  });
  await page.route('**/api/assistant/turn/start', request => {
    const body = request.request().postDataJSON();
    ids.push(body.turnId);
    posts.push(body.messages.flatMap((message: { attachments?: unknown[] }) => message.attachments || []));
    return posts.length === 1
      ? request.fulfill({ status: 400, json: { success: false, error: '素材已核对，可重试', submissionNotDispatched: true } })
      : request.fulfill({ json: { success: true, reply: '素材重试成功' } });
  });
  const drawer = await openSidebar(page);
  await drawer.locator('input[type=file][accept^="image/"]').setInputFiles([
    'src/client/public/app_logo.png', 'src/client/public/generated/workbook/thumbs/workbook-01.jpg',
  ]);
  const input = drawer.locator('[contenteditable=true],textarea').last();
  await input.fill('比较第一轮的图片和本轮第2张图片，不使用本轮第1张图片');
  await expect(drawer.getByRole('button', { name: '移除附件 workbook-01.jpg' })).toBeVisible();
  await drawer.getByRole('button', { name: '发送消息', exact: true }).click();
  await expect(drawer.getByText('助手请求失败，请重试。', { exact: true })).toBeVisible();
  expect(posts[0]).toEqual([expect.objectContaining({ url: selectedImage, name: 'workbook-01.jpg' }), expect.objectContaining({ url: originalImage })]);
  const reopened = await openSidebar(page);
  await reopened.getByRole('button', { name: '继续重试', exact: true }).click();
  await expect(reopened.getByText('素材重试成功', { exact: true })).toBeVisible();
  expect(uploads).toBe(1);
  expect(new Set(ids).size).toBe(2);
  expect(posts).toHaveLength(2);
  expect(posts[1]).toEqual(posts[0]);
});

test.beforeEach(async ({ context }) => {
  await context.addInitScript(({ route, provider }) => {
    localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify([route]));
    localStorage.setItem('beike_api_providers_v2', JSON.stringify([provider]));
    localStorage.setItem('beike_assistant_selected_model', route.id);
  }, { route, provider });
});

for (const source of ['local', 'older-archive', 'local-completed', 'slow-archive', 'failed-archive'] as const) {
  test(`restoration preserves a committed receipt and terminal state (${source})`, async ({ page }) => {
    await page.goto('/app_logo.png');
    await page.evaluate(({ modelRouteKey, source, originalImage }) => {
      const createdAt = Date.now() - 5000;
      const task = { id: 'agent-task-archive-restore', mediaType: 'agent', sessionId: 'archive-restore', status: 'IN_PROGRESS',
        model: 'gpt-6.1-sol', modelRouteKey, prompt: '找回原轮次', createdAt, referenceImages: [originalImage] };
      const snapshot = (taskWithReceipt: typeof task, offset = 1000) => ({
        tasks: [taskWithReceipt], currentId: task.sessionId, updatedAt: createdAt + offset,
        sessions: [{ id: task.sessionId, title: '归档恢复测试', createdAt, tasks: [taskWithReceipt] }],
      });
      const withReceipt = { ...task, taskId: 'durable-turn', agentTurn: { turnId: 'durable-turn', threadId: task.sessionId } };
      const completed = { ...withReceipt, status: 'SUCCESS', agentTurn: { ...withReceipt.agentTurn, reply: '已恢复原回执' } };
      const localTask = source.endsWith('-archive') ? task : source === 'local-completed' ? completed : withReceipt;
      localStorage.setItem('drawing_history_v2', JSON.stringify(snapshot(localTask)));
      return new Promise<void>((resolve, reject) => {
        const open = indexedDB.open('beike-generation-history', 1);
        open.onupgradeneeded = () => open.result.createObjectStore('snapshots');
        open.onerror = () => reject(open.error);
        open.onsuccess = () => {
          const db = open.result;
          const tx = db.transaction('snapshots', 'readwrite');
          const archiveTask = source === 'local' ? task : withReceipt;
          tx.objectStore('snapshots').put({ snapshot: snapshot(archiveTask, source.endsWith('-archive') ? 1 : 1000), files: [] }, 'current');
          tx.oncomplete = () => { db.close(); resolve(); };
          tx.onerror = () => reject(tx.error);
        };
      });
    }, { modelRouteKey: route.id, source, originalImage });
    const queries: string[] = [];
    let submissions = 0;
    await page.route('**/api/assistant/turn/start', async request => { submissions++; await request.abort(); });
    await page.route('**/api/assistant/turns/*/snapshot', request => {
      queries.push(new URL(request.request().url()).pathname);
      return request.fulfill({ json: { success: true, snapshot: {
        id: 'durable-turn', threadId: 'archive-restore', status: 'completed',
        items: [{ id: 'reply', kind: 'agentMessage', status: 'done', content: '已恢复原回执' }],
      } } });
    });
    if (source === 'slow-archive' || source === 'failed-archive') {
      await page.addInitScript((failure) => {
        if (sessionStorage.getItem('allow-test-archive-read')) return;
        const open = IDBFactory.prototype.open;
        const targets = new WeakSet<IDBOpenDBRequest>();
        const pending: Array<() => void> = [];
        let released = false;
        Object.assign(window, { finishTestArchiveRead: () => {
          released = true;
          pending.splice(0).forEach(resume => resume());
        } });
        IDBFactory.prototype.open = function (name, version) {
          if (failure && name === 'beike-generation-history') throw new DOMException('test archive read error', 'UnknownError');
          const request = open.call(this, name, version);
          if (name === 'beike-generation-history') targets.add(request);
          return request;
        };
        const add = IDBOpenDBRequest.prototype.addEventListener;
        IDBOpenDBRequest.prototype.addEventListener = function (type, listener, options) {
          if (type !== 'success' || !targets.has(this) || typeof listener !== 'function') return add.call(this, type, listener, options);
          return add.call(this, type, event => {
            const resume = () => listener.call(this, event);
            if (released) resume();
            else pending.push(resume);
          }, options);
        };
      }, source === 'failed-archive');
    }
    await page.goto('/');
    const session = page.getByRole('complementary').getByRole('button', { name: '归档恢复测试', exact: true });
    await session.click();
    if (source === 'slow-archive' || source === 'failed-archive') {
      await failedAgentReply(page).getByRole('button', { name: '重新生成回答' }).click();
      await expect(page.getByText(source === 'slow-archive' ? '正在恢复对话归档，请等待恢复完成后再试'
        : '暂时无法核对原对话回执，请恢复浏览器存储并刷新后再试', { exact: true })).toBeVisible();
      expect(queries).toEqual([]);
      expect(submissions).toBe(0);
      if (source === 'slow-archive') {
        await page.evaluate(() => (window as Window & { finishTestArchiveRead: () => void }).finishTestArchiveRead());
      } else {
        await page.evaluate(() => sessionStorage.setItem('allow-test-archive-read', '1'));
        await page.reload();
        await session.click();
      }
    }
    await expect(page.getByText('已恢复原回执', { exact: true })).toBeVisible();
    expect(queries).toEqual(source === 'local-completed' ? [] : ['/api/assistant/turns/durable-turn/snapshot']);
    expect(submissions).toBe(0);
  });
}

for (const scenario of ['turn', 'turn-marker-quota', 'session-marker-quota', 'session-snapshot-quota'] as const) {
  test(`deletion prevents retries from a tab that is already open (${scenario})`, async ({ page, context }) => {
    await page.addInitScript(({ route, originalImage }) => {
      if (localStorage.getItem('drawing_history_v2')) return;
      const createdAt = Date.now() - 5000;
      const task = { id: 'agent-task-deleted-source', mediaType: 'agent', sessionId: 'deleted-source', status: 'FAILURE',
        model: route.modelId, modelRouteKey: route.id, prompt: '已删除的原提示词', failReason: '待删除原卡失败', createdAt, referenceImages: [originalImage] };
      localStorage.setItem('drawing_history_v2', JSON.stringify({
        tasks: [task], sessions: [{ id: task.sessionId, title: '删除前打开两页', createdAt, tasks: [task] }],
        currentId: task.sessionId, updatedAt: createdAt,
      }));
    }, { route, originalImage });
    const sent: string[] = [];
    await context.route('**/api/assistant/turn/start', async request => { sent.push('model'); await request.abort(); });
    await context.route('**/api/assistant/media', async request => { sent.push('upload'); await request.abort(); });
    await context.route('**/api/assistant/turns/*/snapshot', async request => { sent.push('query'); await request.abort(); });
    const other = await context.newPage();
    try {
      for (const tab of [page, other]) {
        await tab.goto('/');
        await tab.getByRole('complementary').getByRole('button', { name: '删除前打开两页', exact: true }).click();
        await expect(tab.getByText('已删除的原提示词', { exact: true })).toBeVisible();
      }
      if (scenario.endsWith('-quota')) {
        await page.evaluate(keyToBlock => {
          const set = Storage.prototype.setItem;
          Storage.prototype.setItem = function (key, value) {
            if (key === keyToBlock) throw new DOMException('test quota', 'QuotaExceededError');
            set.call(this, key, value);
          };
        }, scenario === 'session-snapshot-quota' ? 'drawing_history_v2' : 'drawing_deleted_keys');
      }
      const wholeSession = scenario.startsWith('session');
      if (wholeSession) {
        await page.getByRole('button', { name: '删除前打开两页更多操作', exact: true }).click();
        await page.getByRole('dialog', { name: '对话操作' }).getByRole('button', { name: '删除', exact: true }).click();
        await page.getByRole('button', { name: '删除', exact: true }).click();
      } else {
        await page.getByRole('button', { name: '删除本轮对话', exact: true }).click();
      }
      if (scenario === 'session-snapshot-quota') {
        await expect(page.getByText('删除对话失败，请检查浏览器存储空间后重试', { exact: true })).toBeVisible();
        await expect(page.getByText('已删除的原提示词', { exact: true })).toBeVisible();
        expect(sent).toEqual([]);
        return;
      }
      await expect.poll(() => page.evaluate(wholeSession => {
        const snapshot = JSON.parse(localStorage.getItem('drawing_history_v2') || '{}');
        const id = 'agent-task-deleted-source';
        return { visible: snapshot.tasks?.some((task: { id: string }) => task.id === id),
          deleted: wholeSession ? snapshot.deletedSessionIds?.includes('deleted-source') : snapshot.deletedTaskIds?.includes(id) };
      }, wholeSession)).toEqual({ visible: false, deleted: true });
      await expect(other.getByText('已删除的原提示词', { exact: true })).toHaveCount(0);
      await expect(other.getByRole('button', { name: '重新生成回答' })).toHaveCount(0);
      expect(sent).toEqual([]);
    } finally { await other.close(); }
  });
}

test('a failed retry card cannot resubmit media from its deleted original task', async ({ page }) => {
  await page.addInitScript(({ route, originalImage }) => {
    const createdAt = Date.now() - 5000;
    const original = { id: 'deleted-original', prompt: '原提示词', referenceImages: [originalImage] };
    const task = { ...original, id: 'agent-task-retry-descendant', mediaType: 'agent', sessionId: 'deleted-descendant', status: 'FAILURE',
      model: route.modelId, modelRouteKey: route.id, failReason: '原任务已删除，本次未提交', createdAt,
      agentRetryOf: 'earlier-retry', agentOrigin: original };
    localStorage.setItem('drawing_history_v2', JSON.stringify({
      tasks: [task], deletedTaskIds: [original.id], currentId: task.sessionId, updatedAt: createdAt,
      sessions: [{ id: task.sessionId, title: '已删除的原任务', createdAt, tasks: [task] }],
    }));
  }, { route, originalImage });
  const calls: string[] = [];
  await page.route(/\/api\/assistant\/(?:media|turn\/start|turns\/.*\/snapshot)$/, async request => {
    calls.push(new URL(request.request().url()).pathname);
    await request.abort();
  });
  await page.goto('/');
  await page.getByRole('button', { name: '已删除的原任务', exact: true }).click();
  await page.getByRole('button', { name: '重新生成回答' }).click();
  await expect(page.getByText('原任务已删除，无法重试', { exact: true })).toBeVisible();
  expect(calls).toEqual([]);
});

test('an archived session deletion removes the stale card before recovery queries', async ({ page }) => {
  await page.goto('/app_logo.png');
  await page.evaluate(({ originalImage, route }) => {
    const createdAt = Date.now() - 5000;
    const sessionId = 'archive-deleted-session';
    const task = { id: 'agent-task-archived-deletion', sessionId, mediaType: 'agent', status: 'IN_PROGRESS',
      createdAt, prompt: '已删除对话的请求', modelRouteKey: route.id, model: route.modelId, referenceImages: [originalImage],
      taskId: 'deleted-turn', agentTurn: { turnId: 'deleted-turn', threadId: sessionId } };
    const retained = { id: 'agent-task-retained', sessionId: 'retained', mediaType: 'agent', status: 'SUCCESS',
      createdAt, prompt: '正常对话', agentTurn: { reply: '保留正常对话' } };
    const sessions = [
      { id: sessionId, title: '归档已删除对话', createdAt, tasks: [task] },
      { id: retained.sessionId, title: '归档保留对话', createdAt, tasks: [retained] },
    ];
    localStorage.setItem('drawing_history_v2', JSON.stringify({
      sessions, tasks: [task, retained], currentId: sessionId, updatedAt: createdAt + 1000,
    }));
    return new Promise<void>((resolve, reject) => {
      const open = indexedDB.open('beike-generation-history', 1);
      open.onupgradeneeded = () => open.result.createObjectStore('snapshots');
      open.onerror = () => reject(open.error);
      open.onsuccess = () => {
        const db = open.result;
        const tx = db.transaction('snapshots', 'readwrite');
        tx.objectStore('snapshots').put({ snapshot: {
          sessions: sessions.slice(1), tasks: [retained], currentId: retained.sessionId,
          deletedSessionIds: [sessionId], updatedAt: createdAt + 500,
        }, files: [] }, 'current');
        tx.oncomplete = () => { db.close(); resolve(); };
        tx.onerror = () => reject(tx.error);
      };
    });
  }, { originalImage, route });
  const calls: string[] = [];
  await page.route(/\/api\/assistant\/(?:media|turn\/(?:start|seal-unclaimed)|turns\/.*\/snapshot)$/, async request => {
    calls.push(new URL(request.request().url()).pathname);
    await request.fulfill({ status: 404, json: { success: false } });
  });
  await page.goto('/');
  await expect(page.getByRole('button', { name: '归档保留对话', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: '归档已删除对话', exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: '归档保留对话', exact: true }).click();
  await expect(page.getByText('保留正常对话', { exact: true })).toBeVisible();
  expect(calls).toEqual([]);
});

for (const scenario of ['missing', 'late-claim', 'failed', 'stale-failed'] as const) {
  test(`legacy sidebar verifies the original turn before retrying (${scenario})`, async ({ page, context }) => {
    const sessionId = 'legacy-sidebar-' + scenario;
    await page.addInitScript(({ sessionId, originalImage }) => {
      if (localStorage.getItem('ai_assistant_current_session_id')) return;
      const now = Date.now();
      localStorage.setItem('ai_assistant_current_session_id', sessionId);
      localStorage.setItem('ai_assistant_sessions', JSON.stringify([{ id: sessionId, title: '旧侧栏任务', createdAt: now, updatedAt: now, messages: [
        { id: 'legacy-input', role: 'user', timestamp: now, content: '使用原参考图', attachments: [{ type: 'image', url: originalImage }] },
        { id: 'legacy-reply', role: 'assistant', timestamp: now + 1, content: '', error: true,
          submissionNotDispatched: true, interruptionReason: '旧任务未提交' },
      ] }]));
      localStorage.setItem('ai_assistant_turn_receipt:' + sessionId + ':legacy-reply',
        JSON.stringify({ sessionId, messageId: 'legacy-reply', turnId: 'legacy-original' }));
    }, { sessionId, originalImage });
    const calls: string[] = [];
    let replacement = '';
    await context.route('**/api/assistant/turns/*/snapshot', request => {
      const id = new URL(request.request().url()).pathname.split('/').at(-2);
      expect(id).toBe(scenario === 'stale-failed' && calls.length ? replacement : 'legacy-original');
      calls.push('query');
      if (scenario === 'failed' || scenario === 'stale-failed') return request.fulfill({ json: { success: true, snapshot: {
        id, threadId: sessionId, status: 'failed', error: id === replacement ? '替代轮次明确失败' : '供应商明确返回失败', items: [],
      } } });
      if (calls.length === 1) return request.fulfill({ status: 404, json: { success: false } });
      return request.fulfill({ json: { success: true, snapshot: {
        id: 'legacy-original', threadId: sessionId, status: 'completed',
        items: [{ id: 'reply', kind: 'agentMessage', status: 'done', content: '找回迟到的原回答' }],
      } } });
    });
    await context.route('**/api/assistant/turn/seal-unclaimed', request => {
      calls.push('seal');
      expect(request.request().postDataJSON()).toEqual({ turnId: 'legacy-original', threadId: sessionId });
      return scenario === 'late-claim' ? request.fulfill({ status: 409, json: { success: false, error: '原任务已经领取' } })
        : request.fulfill({ json: { success: true, sealed: true } });
    });
    await context.route('**/api/assistant/turn/start', request => {
      calls.push('model');
      const body = request.request().postDataJSON();
      expect(body.turnId).not.toBe('legacy-original');
      expect(body.customBaseUrl || request.request().headers()['x-custom-base-url']).toBe(provider.baseUrl);
      expect(body.messages.at(-1)).toMatchObject({ content: '使用原参考图', attachments: [{ url: originalImage }] });
      replacement = body.turnId;
      if (scenario === 'stale-failed') return request.fulfill({ status: 502, json: { success: false, error: '替代轮次连接返回失败' } });
      return request.fulfill({ json: { success: true, reply: '旧任务重试完成' } });
    });
    const drawer = await openSidebar(page);
    const other = scenario === 'stale-failed' ? await context.newPage() : undefined;
    const staleDrawer = other ? await openSidebar(other) : undefined;
    if (staleDrawer) await expect(staleDrawer.getByRole('button', { name: '继续重试', exact: true })).toBeVisible();
    const retry = drawer.getByRole('button', { name: '继续重试', exact: true });
    if (staleDrawer) {
      const [submission] = await Promise.all([
        page.waitForResponse(response => new URL(response.url()).pathname === '/api/assistant/turn/start'
          && response.request().method() === 'POST'),
        retry.click(),
      ]);
      expect(submission.status()).toBe(502);
      await page.waitForFunction(async () => !(await navigator.locks.query()).held.some(lock => lock.name.startsWith('beike:assistant-retry:')));
      await staleDrawer.getByRole('button', { name: '继续重试', exact: true }).click();
      await expect.poll(() => calls).toEqual(['query', 'model', 'query']);
      return;
    }
    await retry.click();
    if (scenario === 'late-claim') {
      await expect(page.getByText('原任务已经领取', { exact: true })).toBeVisible();
      await drawer.getByRole('button', { name: '继续重试', exact: true }).click();
      await expect(drawer.getByText('找回迟到的原回答', { exact: true })).toBeVisible();
      expect(calls).toEqual(['query', 'seal', 'query']);
    } else {
      await expect(drawer.getByText('旧任务重试完成', { exact: true })).toBeVisible();
      expect(calls).toEqual(scenario === 'failed' ? ['query', 'model'] : ['query', 'seal', 'model']);
    }
  });
}

for (const scenario of ['retry-after-disconnect', 'recover-after-disconnect'] as const) {
  test(`sidebar resolves an uncertain submission after losing the connection (${scenario})`, async ({ page }) => {
    const sessionId = 'live-disconnect-' + scenario;
    await page.addInitScript(({ sessionId, originalImage }) => {
      const now = Date.now();
      localStorage.setItem('ai_assistant_current_session_id', sessionId);
      localStorage.setItem('ai_assistant_sessions', JSON.stringify([{ id: sessionId, title: '断网重试', createdAt: now, updatedAt: now, messages: [
        { id: 'offline-input', role: 'user', timestamp: now, content: '继续用原参考图', attachments: [{ type: 'image', url: originalImage }] },
        { id: 'offline-reply', role: 'assistant', timestamp: now + 1, content: '', error: true,
          submissionNotDispatched: true, interruptionReason: '请求尚未提交' },
      ] }]));
    }, { sessionId, originalImage });
    const calls: string[] = [];
    const turns: string[] = [];
    await page.route('**/api/assistant/turn/start', async request => {
      const body = request.request().postDataJSON();
      expect(turns).not.toContain(body.turnId);
      turns.push(body.turnId);
      calls.push('submit');
      expect(body.messages.flatMap((message: { attachments?: unknown[] }) => message.attachments || []))
        .toEqual([expect.objectContaining({ type: 'image', url: originalImage })]);
      if (turns.length === 1) return request.abort();
      return request.fulfill({ json: { success: true, reply: '封存后重试成功' } });
    });
    await page.route('**/api/assistant/turns/*/snapshot', request => {
      expect(new URL(request.request().url()).pathname).toContain('/' + turns[0] + '/snapshot');
      calls.push('query');
      return scenario === 'retry-after-disconnect' ? request.fulfill({ status: 404, json: { success: false } })
        : request.fulfill({ json: { success: true, snapshot: { id: turns[0], threadId: sessionId, status: 'completed',
          items: [{ id: 'offline-result', kind: 'agentMessage', status: 'done', content: '原请求已完成' }] } } });
    });
    await page.route('**/api/assistant/turn/seal-unclaimed', request => {
      calls.push('seal');
      expect(request.request().postDataJSON()).toEqual({ turnId: turns[0], threadId: sessionId });
      return request.fulfill({ json: { success: true, sealed: true } });
    });
    const drawer = await openSidebar(page);
    await drawer.getByRole('button', { name: '继续重试', exact: true }).click();
    await expect.poll(() => page.evaluate(() => {
      const sessions = JSON.parse(localStorage.getItem('ai_assistant_sessions') || '[]');
      return sessions.flatMap((session: { messages: Array<{ id: string }> }) => session.messages)
        .find((message: { id: string }) => message.id === 'offline-reply');
    })).toMatchObject({ error: true, turnRecoveryPending: true });
    expect(calls).toEqual(['submit']);
    await drawer.getByRole('button', { name: '继续重试', exact: true }).click();
    await expect(drawer.getByText(scenario === 'retry-after-disconnect' ? '封存后重试成功' : '原请求已完成', { exact: true })).toBeVisible();
    expect(calls).toEqual(scenario === 'retry-after-disconnect' ? ['submit', 'query', 'seal', 'submit'] : ['submit', 'query']);
  });
}

for (const scenario of ['immediate', 'first-404', 'persistent-404', 'late-claim', 'product-card'] as const) {
  test(`sidebar recovers the submitted replacement after closing the page (${scenario})`, async ({ page, context }) => {
    const sessionId = 'legacy-sidebar-reopen-' + scenario;
    await page.addInitScript(({ sessionId, originalImage }) => {
      const now = Date.now();
      localStorage.setItem('ai_assistant_current_session_id', sessionId);
      localStorage.setItem('ai_assistant_sessions', JSON.stringify([{ id: sessionId, title: '关页找回测试', createdAt: now, updatedAt: now, messages: [
        { id: 'reopen-input', role: 'user', timestamp: now, content: '使用原参考图', attachments: [{ type: 'image', url: originalImage }] },
        { id: 'reopen-reply', role: 'assistant', timestamp: now + 1, content: '', error: true,
          submissionNotDispatched: true, interruptionReason: '旧任务未提交' },
      ] }]));
      localStorage.setItem('ai_assistant_turn_receipt:' + sessionId + ':reopen-reply',
        JSON.stringify({ sessionId, messageId: 'reopen-reply', turnId: 'original-unclaimed' }));
    }, { sessionId, originalImage });
    const calls: string[] = [];
    const modelTurns: string[] = [];
    let replacementQueries = 0;
    let releaseResponse!: () => void;
    const held = new Promise<void>(resolve => { releaseResponse = resolve; });
    await context.route('**/api/assistant/turns/*/snapshot', request => {
      const id = new URL(request.request().url()).pathname.split('/').at(-2);
      calls.push('query:' + id);
      const missing = () => request.fulfill({ status: 404, json: { success: false } });
      if (id === 'original-unclaimed') return missing();
      expect(id).toBe(modelTurns[0]);
      replacementQueries++;
      if (scenario === 'persistent-404' || (scenario === 'first-404' && replacementQueries === 1)
        || (scenario === 'late-claim' && replacementQueries <= 4)) return missing();
      return request.fulfill({ json: { success: true, snapshot: {
        id, threadId: sessionId, status: 'completed',
        items: [{ id: 'reply', kind: 'agentMessage', status: 'done', content: '关页后找回的替代轮次回答' }],
        ...(scenario === 'product-card' ? { modelUsed: 'direct-collection', productWidget: {
          itemId: '100000000000', platform: 'jd', title: '恢复测试商品', mainImages: [],
          detailImages: [], skuImages: [], allImages: [],
        } } : {}),
      } } });
    });
    await context.route('**/api/assistant/turn/seal-unclaimed', request => {
      const body = request.request().postDataJSON();
      expect(body.threadId).toBe(sessionId);
      calls.push('seal:' + body.turnId);
      if (body.turnId !== 'original-unclaimed') {
        expect(body.turnId).toBe(modelTurns[0]);
        if (scenario === 'late-claim') return request.fulfill({ status: 409, json: { success: false, error: '替代轮次已经领取' } });
      }
      return request.fulfill({ json: { success: true, sealed: true } });
    });
    await context.route('**/api/assistant/turn/start', async request => {
      const body = request.request().postDataJSON();
      calls.push('model');
      expect(body.turnId).not.toBe('original-unclaimed');
      expect(modelTurns).not.toContain(body.turnId);
      modelTurns.push(body.turnId);
      expect(body.messages.flatMap((message: { attachments?: unknown[] }) => message.attachments || []))
        .toEqual([expect.objectContaining({ type: 'image', url: originalImage })]);
      if (modelTurns.length > 1) return request.fulfill({ json: { success: true, reply: '安全重试已完成' } });
      await held;
      await request.abort().catch(() => undefined);
    });
    const drawer = await openSidebar(page);
    await drawer.getByRole('button', { name: '继续重试', exact: true }).click();
    try {
      await expect.poll(() => modelTurns.length).toBe(1);
      await expect.poll(() => page.evaluate(() => {
        const sessions = JSON.parse(localStorage.getItem('ai_assistant_sessions') || '[]');
        return sessions.flatMap((session: { messages: Array<{ id: string }> }) => session.messages)
          .find((message: { id: string }) => message.id === 'reopen-reply');
      })).toMatchObject({ turnId: modelTurns[0], turnRecoveryPending: true });
      await page.close();
      const reopened = await context.newPage();
      const reopenedDrawer = await openSidebar(reopened);
      const query = 'query:' + modelTurns[0];
      const initial = ['query:original-unclaimed', 'seal:original-unclaimed', 'model'];
      if (scenario === 'persistent-404' || scenario === 'late-claim') {
        await expect(reopenedDrawer.getByText('暂未查到原任务。重试会先核对原结果。')).toBeVisible();
        expect(calls).toEqual([...initial, query, query, query]);
        await reopenedDrawer.getByRole('button', { name: '继续重试', exact: true }).click();
        const afterClick = [...initial, query, query, query, query, 'seal:' + modelTurns[0]];
        if (scenario === 'persistent-404') {
          await expect(reopenedDrawer.getByText('安全重试已完成', { exact: true })).toBeVisible();
          expect(calls).toEqual([...afterClick, 'model']);
        } else {
          await expect(reopened.getByText('替代轮次已经领取', { exact: true })).toBeVisible();
          expect(calls).toEqual(afterClick);
          await reopenedDrawer.getByRole('button', { name: '继续重试', exact: true }).click();
          await expect(reopenedDrawer.getByText('关页后找回的替代轮次回答', { exact: true })).toBeVisible();
          expect(calls).toEqual([...afterClick, query]);
        }
      } else {
        await expect(reopenedDrawer.getByText('关页后找回的替代轮次回答', { exact: true })).toBeVisible();
        expect(calls).toEqual([...initial, query, ...(scenario === 'first-404' ? [query] : [])]);
        if (scenario === 'product-card') {
          await expect(reopenedDrawer.getByText('恢复测试商品', { exact: true })).toBeVisible();
          await expect.poll(() => reopened.evaluate(() => localStorage.getItem('ai_assistant_sessions'))).toContain('恢复测试商品');
          await expect((await openSidebar(reopened)).getByText('恢复测试商品', { exact: true })).toBeVisible();
          expect(calls).toEqual([...initial, query]);
        }
      }
    } finally { releaseResponse(); }
  });
}

for (const scenario of ['document', 'current-video', 'exclude-old-video', 'keep-current-video',
  'no-punctuation', 'exclude-two-scopes', 'exclude-first-current-video', 'exclude-numbered-list', 'excluded-upload-fails'] as const) {
  test(`media reference stays in its stated scope (${scenario})`, async ({ page }) => {
    const currentVideo = scenario === 'current-video' || scenario === 'keep-current-video';
    const videoCount = scenario === 'exclude-first-current-video' || scenario === 'exclude-numbered-list' ? 2
      : currentVideo || scenario === 'exclude-two-scopes' || scenario === 'excluded-upload-fails' ? 1 : 0;
    await page.addInitScript(({ originalImage, firstVideo, latestVideo }) => {
      const createdAt = Date.now() - 5000;
      const doc = { id: 'agent-file:named-video-doc', type: 'document', url: '', name: '视频分析.pdf', extractedText: '这份文档的正文' };
      const sessionId = 'source-scope';
      const tasks = [
        { id: 'agent-task-scope-first', mediaType: 'agent', sessionId, status: 'SUCCESS', createdAt,
          prompt: '第一轮', agentTurn: { reply: '已经处理第一轮' }, referenceImages: [originalImage, firstVideo] },
        { id: 'agent-task-scope-last', mediaType: 'agent', sessionId, status: 'SUCCESS', createdAt: createdAt + 1,
          prompt: '上一轮', agentTurn: { reply: '已经处理上一轮' }, referenceImages: [latestVideo, doc.id], agentDocuments: [doc] },
      ];
      localStorage.setItem('drawing_sessions', JSON.stringify([{ id: sessionId, title: '素材来源回归', createdAt, tasks: tasks.reverse() }]));
    }, { originalImage, firstVideo, latestVideo });
    const posts: Array<{ messages: Array<{ attachments?: unknown[] }> }> = [];
    const uploads: number[] = [];
    const video = readFileSync(fixtureVideoPath());
    const files = Array.from({ length: videoCount }, (_, index) => Buffer.concat([video, Buffer.alloc(index + 1)]));
    await page.route('**/api/assistant/media', request => {
      const slot = files.findIndex(file => file.equals(request.request().postDataBuffer() || Buffer.alloc(0))) + 1;
      uploads.push(slot);
      if (!slot || scenario === 'excluded-upload-fails' || (scenario === 'exclude-first-current-video' && slot === 1)) {
        return request.fulfill({ status: 500, json: { success: false, error: '排除素材的上传失败' } });
      }
      return request.fulfill({ json: { success: true, url: `/storage/local/assistant-attachments/current-${slot}.webm` } });
    });
    await page.route('**/api/assistant/turn/start', request => {
      posts.push(request.request().postDataJSON());
      return request.fulfill({ status: 422, json: { error: '已记录素材请求' } });
    });
    await page.goto('/');
    await page.getByRole('complementary').getByRole('button', { name: '素材来源回归', exact: true }).click();
    const composer = page.locator('[data-prompt-composer]:visible');
    const prompt = {
      document: '读取上一轮的 视频分析.pdf',
      'current-video': '比较第一轮的图片和这次上传的视频',
      'exclude-old-video': '只用第一轮的图片，不参考之前的视频',
      'keep-current-video': '比较第一轮的图片和这次上传的视频，不使用历史视频',
      'no-punctuation': '不用历史视频只用第一轮的图片',
      'exclude-two-scopes': '只用第一轮的图片，不用历史视频以及本轮视频',
      'exclude-first-current-video': '比较第一轮的图片和本轮第2个视频，不要使用本轮第1个视频',
      'exclude-numbered-list': '请用第一轮的图片，不要使用本轮第1个视频和第2个视频',
      'excluded-upload-fails': '只用第一轮的图片，不要使用本轮视频',
    }[scenario];
    await composer.getByRole('textbox', { name: '提示词' }).fill(prompt);
    if (videoCount) {
      await composer.locator('input[type=file]').first().setInputFiles(files.map((buffer, index) => ({
        name: `current-${index + 1}.mp4`, mimeType: 'video/mp4', buffer,
      })));
    }
    await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
    await expect(page.getByText('助手请求失败，请重试。', { exact: true })).toBeVisible();
    expect(posts).toHaveLength(1);
    expect(uploads).toEqual(scenario === 'exclude-first-current-video' ? [2] : currentVideo ? [1] : []);
    expect(posts[0].messages.flatMap(message => message.attachments || [])).toEqual(currentVideo || scenario === 'exclude-first-current-video'
      ? [expect.objectContaining({ url: `/storage/local/assistant-attachments/current-${videoCount}.webm` }), expect.objectContaining({ url: originalImage })]
      : scenario === 'document' ? [expect.objectContaining({ name: '视频分析.pdf', extractedText: '这份文档的正文' })]
        : [expect.objectContaining({ url: originalImage })]);
    if (scenario === 'exclude-first-current-video') {
      await page.reload();
      await page.getByRole('complementary').getByRole('button', { name: '素材来源回归', exact: true }).click();
      await failedAgentReply(page, '助手请求失败，请重试。').getByRole('button', { name: '重新生成回答' }).click();
      await expect.poll(() => posts.length).toBe(2);
      expect(uploads).toEqual([2]);
      expect(posts[1].messages.flatMap(message => message.attachments || [])).toEqual(
        posts[0].messages.flatMap(message => message.attachments || []),
      );
    }
  });
}

test('retry preserves the original historical document exclusions after deleting another turn', async ({ page }) => {
  await page.addInitScript(() => {
    if (localStorage.getItem('drawing_history_v2') || localStorage.getItem('drawing_sessions')) return;
    const createdAt=Date.now()-10000, sessionId='doc-scope-review';
    const tasks=['one','two','three'].map((name,index)=>{
      const doc={id:'agent-file:'+name,type:'document',url:'',name:name+'.pdf',extractedText:'正文 '+name};
      return {id:'agent-task-doc-review-'+name,mediaType:'agent',sessionId,status:'SUCCESS',createdAt:createdAt+index,
        prompt:'历史文档 '+name,agentTurn:{reply:'历史回复 '+name},referenceImages:[doc.id],agentDocuments:[doc]};
    });
    localStorage.setItem('drawing_sessions',JSON.stringify([{id:sessionId,title:'文档范围检查',createdAt,tasks:tasks.reverse()}]));
  });
  const posts: Array<Array<{ name?: string; extractedText?: string }>> = [];
  await page.route('**/api/assistant/turn/start',r=>{
    const body = r.request().postDataJSON();
    posts.push(body.messages.flatMap((message: { attachments?: unknown[] }) => message.attachments || []));
    return r.fulfill({status:422,json:{error:'已捕获文档请求'}});
  });
  await page.goto('/');
  await page.getByRole('complementary').getByRole('button',{name:'文档范围检查',exact:true}).click();
  const composer = page.locator('[data-prompt-composer]:visible');
  await composer.getByRole('textbox',{name:'提示词'}).fill('概括当前任务，不使用第二轮的文档');
  await composer.getByRole('button',{name:'发送给 Agent 助手'}).click();
  await expect(page.getByText('助手请求失败，请重试。',{exact:true})).toBeVisible();
  const oldReply = page.getByText('历史回复 one',{exact:true});
  await oldReply.locator('xpath=ancestor::*[.//button[@aria-label="删除本轮对话"]][1]').getByRole('button',{name:'删除本轮对话',exact:true}).click();
  await expect(oldReply).toHaveCount(0);
  await page.reload();
  await page.getByRole('complementary').getByRole('button',{name:'文档范围检查',exact:true}).click();
  await failedAgentReply(page, '助手请求失败，请重试。').getByRole('button',{name:'重新生成回答'}).click();
  await expect.poll(()=>posts.length).toBe(2);
  expect(posts).toEqual([
    [expect.objectContaining({ name: 'one.pdf', extractedText: '正文 one' }), expect.objectContaining({ name: 'three.pdf', extractedText: '正文 three' })],
    [expect.objectContaining({ name: 'three.pdf', extractedText: '正文 three' })],
  ]);
});

test('sidebar recovers a compacted product card when session sync fails', async ({ page, context }) => {
  const sessionId = 'widget-quota', turnId = 'widget-quota-turn';
  await context.addInitScript(({ sessionId, turnId }) => {
    if (!localStorage.getItem('ai_assistant_sessions')) {
      const now=Date.now();
      localStorage.setItem('ai_assistant_current_session_id',sessionId);
      localStorage.setItem('ai_assistant_sessions',JSON.stringify([{id:sessionId,title:'商品卡存储',createdAt:now,updatedAt:now,messages:[
        {id:'q',role:'user',content:'读取商品',timestamp:now},
        {id:'r',role:'assistant',content:'',timestamp:now+1,turnRecoveryPending:true,turnId},
      ]}]));
    }
    const set = Storage.prototype.setItem;
    Storage.prototype.setItem = function (key, value) {
      if (key === 'ai_assistant_sessions' && value.includes('验证商品卡')) throw new DOMException('quota fixture', 'QuotaExceededError');
      return set.call(this, key, value);
    };
  }, { sessionId, turnId });
  const calls: string[] = [];
  await context.route('**/api/assistant/sessions',r=>r.request().method()==='GET'
    ?r.fulfill({json:{success:true,sessions:[]}})
    :r.fulfill({status:503,json:{success:false,error:'同步暂不可用'}}));
  await context.route('**/api/assistant/turns/*/snapshot',r=>{
    calls.push(new URL(r.request().url()).pathname);
    return r.fulfill({json:{success:true,snapshot:{id:turnId,threadId:sessionId,status:'completed',modelUsed:'direct-collection',
      items:[{id:'result',kind:'agentMessage',status:'done',content:'商品正文已恢复'}],
      productWidget:{itemId:'100000000000',platform:'jd',title:'验证商品卡',mainImages:[],detailImages:[],skuImages:[],allImages:[]}
    }}});
  });
  const drawer = await openSidebar(page);
  await expect(drawer.getByText('验证商品卡',{exact:true})).toBeVisible();
  await expect(drawer.getByText('采集服务未返回详情图。', { exact: true })).toBeVisible();
  await expect.poll(()=>page.evaluate(()=>localStorage.getItem('ai_assistant_sessions'))).toContain('商品正文已恢复');
  await expect.poll(() => page.evaluate(() => localStorage.getItem('ai_assistant_sessions'))).toContain('"productWidgetRecoveryPending":true');
  await page.close();
  const reopened = await openSidebar(await context.newPage());
  await expect(reopened.getByText('商品正文已恢复',{exact:true})).toBeVisible();
  await expect(reopened.getByText('验证商品卡', { exact: true })).toBeVisible();
  expect(calls).toEqual(Array(2).fill('/api/assistant/turns/' + turnId + '/snapshot'));
});

test('archive read failure honors a deletion committed by another tab', async ({ page, context }) => {
  await context.addInitScript(() => {
    if (localStorage.getItem('drawing_history_v2')) return;
    const createdAt=Date.now()-5000, sessionId='archive-fail-delete';
    const task={id:'agent-task-deletion-read-failure',sessionId,mediaType:'agent',status:'IN_PROGRESS',createdAt,prompt:'原本运行中',
      taskId:'delete-during-read',agentTurn:{turnId:'delete-during-read',threadId:sessionId}};
    localStorage.setItem('drawing_history_v2',JSON.stringify({tasks:[task],sessions:[{id:sessionId,title:'读取途中删除',createdAt,tasks:[task]}],currentId:sessionId,updatedAt:createdAt}));
  });
  const other = await context.newPage();
  await other.addInitScript(() => {
    const open = IDBFactory.prototype.open;
    const add = IDBOpenDBRequest.prototype.addEventListener;
    const targets = new WeakSet<IDBOpenDBRequest>();
    let release: (() => void) | undefined;
    Object.assign(window, { failDrawingRead: () => release?.() });
    IDBFactory.prototype.open = function (name, version) {
      const request = open.call(this, name, version);
      if (name === 'beike-generation-history') targets.add(request);
      return request;
    };
    IDBOpenDBRequest.prototype.addEventListener = function (type, listener, options) {
      if (targets.has(this) && type === 'error' && typeof listener === 'function') {
        release = () => listener.call(this, new Event('error'));
        return;
      }
      if (targets.has(this) && type === 'success') return;
      return add.call(this, type, listener, options);
    };
  });
  const calls: string[] = [];
  await context.route('**/api/assistant/turns/*/snapshot',async r=>{
    calls.push(r.request().frame().page()===other?'stale-query':'original-query');
    return r.fulfill({json:{success:true,snapshot:{id:'delete-during-read',threadId:'archive-fail-delete',status:'running',items:[]}}});
  });
  await other.goto('/');
  await expect(other.getByRole('button',{name:'读取途中删除',exact:true})).toBeVisible();
  await page.goto('/');
  await page.evaluate(() => {
    const write = Storage.prototype.setItem;
    Storage.prototype.setItem = function (key, value) {
      if (key === 'drawing_deleted_keys') throw new DOMException('test marker quota', 'QuotaExceededError');
      return write.call(this, key, value);
    };
  });
  await page.getByRole('button',{name:'读取途中删除更多操作',exact:true}).click();
  await page.getByRole('dialog',{name:'对话操作'}).getByRole('button',{name:'删除',exact:true}).click();
  await page.getByRole('button',{name:'删除',exact:true}).click();
  await expect.poll(()=>page.evaluate(()=>JSON.parse(localStorage.getItem('drawing_history_v2')||'{}').deletedSessionIds)).toContain('archive-fail-delete');
  await other.evaluate(()=> (window as Window & { failDrawingRead:()=>void }).failDrawingRead());
  await expect(other.getByRole('button', { name: '读取途中删除', exact: true })).toHaveCount(0);
  expect(calls.filter(call => call === 'stale-query')).toEqual([]);
});

for (const scenario of [
  'keep-exclusion', 'deleted-source', 'legacy-no-snapshot', 'legacy-id-only', 'legacy-same-body', 'legacy-unrelated-delete',
  'exclude-same-body', 'legacy-tied-round', 'legacy-range', 'legacy-positional-exclusion', 'saved-positional-exclusion',
  'legacy-named-deleted-exclusion', 'legacy-named-new-window', 'legacy-named-no-media-turn', 'legacy-named-unknown-window',
  'legacy-named-no-deletion-records', 'legacy-named-saved-documents', 'legacy-numbered-no-deletion-records',
  'legacy-numbered-saved-source', 'legacy-numbered-shifted-source',
] as const) {
  test(`long conversation PDF selection and retry (${scenario})`, async ({ page, context }) => {
    const counts = countAssistantRequests(context);
    const sameBody = scenario === 'legacy-same-body' || scenario === 'exclude-same-body';
    const numbered = scenario.startsWith('legacy-numbered-');
    const noDeletionRecords = scenario === 'legacy-named-no-deletion-records' || scenario === 'legacy-named-saved-documents' || numbered;
    const emptyFailure = scenario === 'legacy-named-no-media-turn' || scenario === 'legacy-named-unknown-window' || (noDeletionRecords && !numbered);
    await page.addInitScript(({ sameBody, tied, named, emptyFailure }) => {
      if (localStorage.getItem('drawing_history_v2')||localStorage.getItem('drawing_sessions')) return;
      const createdAt = Date.now() - 5000, sessionId = 'long-docs';
      const tasks=Array.from({length:15},(_,i)=>{
        const n=i+1;
        if (emptyFailure && n === 8) return {id:'agent-task-long-'+n,sessionId,mediaType:'agent',status:'FAILURE',createdAt:createdAt+i,
          prompt:'历史 '+n,failReason:'没有附件的失败轮次'};
        const doc = {id:'agent-file:long-'+n,type:'document',url:'',name:named && n === 7 ? '排除.pdf' : '同名.pdf',extractedText:'文件正文-'+(sameBody && n === 3 ? 2 : n)};
        return {id:'agent-task-long-'+n,sessionId,mediaType:'agent',status:'SUCCESS',createdAt:createdAt+(tied && n === 3 ? 1 : i),
          prompt:'历史 '+n,agentTurn:{reply:'历史回复 '+n},referenceImages:[doc.id],agentDocuments:[doc]};
      });
      localStorage.setItem('drawing_sessions',JSON.stringify([{id:sessionId,title:'长对话同名文档',createdAt,tasks:tasks.reverse()}]));
    }, { sameBody, tied: scenario === 'legacy-tied-round', named: scenario.startsWith('legacy-named-'), emptyFailure });
    const posts: string[][] = [];
    await page.route('**/api/assistant/turn/start',request=>{
      const payload = request.request().postDataJSON();
      posts.push(payload.messages.flatMap(message=>(message.attachments||[]).map(file=>file.extractedText)));
      return request.fulfill({status:422,json:{error:'已捕获 PDF 请求'}});
    });
    await page.goto('/');
    const session=page.getByRole('complementary').getByRole('button',{name:'长对话同名文档',exact:true});
    await session.click();
    const composer=page.locator('[data-prompt-composer]:visible');
    const namedExclusion = scenario.startsWith('legacy-named-');
    const positionalExclusion = scenario.endsWith('positional-exclusion');
    const prompt = numbered ? '只读取第二轮的同名.pdf'
      : namedExclusion ? '总结本轮任务，不使用排除.pdf' : scenario === 'keep-exclusion' ? '总结当前任务，不使用第七轮的文档'
      : positionalExclusion ? '总结本轮任务，不使用历史第七份文档'
        : scenario === 'legacy-range' ? '只读取第二轮到第四轮的同名.pdf'
          : scenario === 'legacy-tied-round' ? '只读取第二轮的同名.pdf'
            : `只读取第二轮的同名.pdf，不使用第${scenario === 'legacy-same-body' ? '四' : '三'}轮的文档`;
    await composer.getByRole('textbox', { name: '提示词' }).fill(prompt);
    await composer.getByRole('button', { name: '发送给 Agent 助手' }).click();
    const currentReply = page.getByText(prompt, { exact: true }).locator('xpath=ancestor::*[.//div[@aria-label="Agent 回复"]][1]').getByLabel('Agent 回复');
    await expect(currentReply.getByText('助手请求失败，请重试。', { exact: true })).toBeVisible();
    const initial = (emptyFailure ? [5, 6, 9, 10, 11, 12, 13, 14, 15]
      : scenario === 'keep-exclusion' || positionalExclusion || namedExclusion ? [6, 8, 9, 10, 11, 12, 13, 14, 15]
      : scenario === 'legacy-range' ? [2, 3, 4] : scenario === 'legacy-tied-round' ? [3] : [2]).map(number => '文件正文-' + number);
    expect(posts).toEqual([initial]);
    if (scenario === 'exclude-same-body') {
      expect(counts).toEqual({ upload: 0, submit: 1, query: 0, seal: 0 });
      return;
    }

    const removed = scenario === 'legacy-numbered-shifted-source' ? [1]
      : scenario === 'legacy-named-deleted-exclusion' ? [7, 8] : scenario === 'legacy-named-new-window' || emptyFailure ? [8, 9] : scenario === 'keep-exclusion' ? [8] : scenario === 'legacy-unrelated-delete' ? [3]
      : scenario === 'legacy-tied-round' ? [3, 5] : scenario === 'legacy-range' || positionalExclusion ? [2, 3] : [2];
    for (const number of removed) {
      const reply = page.getByText(emptyFailure && number === 8 ? '历史 8' : '历史回复 ' + number, { exact: true });
      await reply.locator('xpath=ancestor::*[.//button[@aria-label="删除本轮对话"]][1]').getByRole('button', { name: '删除本轮对话', exact: true }).click();
      await expect(reply).toHaveCount(0);
    }
    if (scenario.startsWith('legacy-')) {
      await page.evaluate(({ prompt, scenario, noDeletionRecords }) => {
        const snapshot = JSON.parse(localStorage.getItem('drawing_history_v2')!);
        const matching = [...snapshot.tasks, ...snapshot.sessions.flatMap(session => session.tasks)]
          .filter(task => task.prompt === prompt && task.agentInput);
        if (!matching.length) throw new Error('缺少已保存的素材快照');
        for (const task of matching) {
          if (scenario === 'legacy-named-saved-documents' || scenario === 'legacy-numbered-saved-source' || scenario === 'legacy-numbered-shifted-source') continue;
          if (scenario.startsWith('legacy-named-') || scenario === 'legacy-numbered-no-deletion-records'
              || ['legacy-no-snapshot', 'legacy-id-only', 'legacy-tied-round', 'legacy-range', 'legacy-positional-exclusion'].includes(scenario)) delete task.agentInput;
          else delete task.agentInput.selectedDocumentSources;
        }
        if (scenario === 'legacy-id-only') delete snapshot.deletedAgentTurns;
        if (noDeletionRecords) {
          delete snapshot.deletedAgentTurns;
          delete snapshot.deletedTaskIds;
          localStorage.removeItem('drawing_deleted_keys');
          sessionStorage.removeItem('drawing_deleted_keys');
        }
        if (scenario === 'legacy-named-unknown-window') {
          for (const turn of snapshot.deletedAgentTurns) delete turn.historyWindow;
        }
        snapshot.updatedAt += 60000;
        localStorage.setItem('drawing_history_v2', JSON.stringify(snapshot));
      }, { prompt, scenario, noDeletionRecords });
    }
    if (scenario === 'legacy-id-only' || scenario === 'legacy-named-unknown-window' || noDeletionRecords) await page.addInitScript(() => {
      const open = IDBFactory.prototype.open;
      IDBFactory.prototype.open = function (name, version) {
        if (name === 'beike-generation-history') throw new DOMException('fixture old snapshot only', 'UnknownError');
        return open.call(this, name, version);
      };
    });
    await page.reload();
    await session.click();
    await currentReply.getByRole('button', { name: '重新生成回答' }).click();
    const retryAllowed = scenario === 'keep-exclusion' || scenario === 'legacy-unrelated-delete' || scenario === 'saved-positional-exclusion' || scenario === 'legacy-numbered-shifted-source'
      || (namedExclusion && scenario !== 'legacy-named-unknown-window' && scenario !== 'legacy-named-no-deletion-records');
    if (retryAllowed) {
      await expect.poll(() => posts.length).toBe(2);
      expect(posts).toEqual([initial, initial.filter(text => !removed.some(number => text === '文件正文-' + number))]);
    } else {
      await expect(page.getByText('原参考文档已删除或无法恢复，请重新选择文档后发送', { exact: true })).toBeVisible();
      expect(posts).toEqual([initial]);
    }
    expect(counts).toEqual({ upload: 0, submit: retryAllowed ? 2 : 1, query: 0, seal: 0 });
  });
}

test('deletion stops the old tab recovery after its archive has already failed', async ({ page, context }) => {
  await context.addInitScript(() => {
    if (localStorage.getItem('drawing_history_v2')) return;
    const createdAt = Date.now() - 5000, sessionId = 'late-delete-after-failure';
    const task = {id:'agent-task-late-deletion',sessionId,mediaType:'agent',status:'IN_PROGRESS',createdAt,prompt:'删除前待恢复',
      taskId:'late-deletion-turn',agentTurn:{turnId:'late-deletion-turn',threadId:sessionId}};
    localStorage.setItem('drawing_history_v2',JSON.stringify({tasks:[task],sessions:[{id:sessionId,title:'归档报错后删除',createdAt,tasks:[task]}],currentId:sessionId,updatedAt:createdAt}));
  });
  const stale = await context.newPage();
  await stale.clock.install();
  await stale.addInitScript(() => {
    const open = IDBFactory.prototype.open;
    IDBFactory.prototype.open = function (name, version) {
      if (name === 'beike-generation-history') throw new DOMException('fixture archive failure','UnknownError');
      return open.call(this, name, version);
    };
  });
  let deleted = false;
  let release!: () => void;
  const held=new Promise<void>(resolve => { release = resolve; });
  const calls: string[] = [];
  await context.route('**/api/assistant/turns/*/snapshot',async r => {
    const isStale = r.request().frame().page() === stale;
    calls.push(isStale?(deleted?'stale-after-delete':'stale-before-delete'):'deleting-tab');
    if (isStale && !deleted) await held;
    return r.fulfill({status:404,json:{success:false}});
  });
  await stale.goto('/');
  await expect.poll(()=>calls).toContain('stale-before-delete');
  await stale.getByRole('complementary').getByRole('button',{name:'归档报错后删除',exact:true}).click();
  const openTab = stale.locator('[data-workspace-tab-id="chat:late-delete-after-failure"]');
  await expect(openTab).toBeVisible();
  await page.goto('/');
  await page.getByRole('button',{name:'归档报错后删除更多操作',exact:true}).click();
  await page.getByRole('dialog',{name:'对话操作'}).getByRole('button',{name:'删除',exact:true}).click();
  await page.getByRole('button',{name:'删除',exact:true}).click();
  await expect.poll(()=>page.evaluate(()=>JSON.parse(localStorage.getItem('drawing_history_v2')||'{}').deletedSessionIds)).toContain('late-delete-after-failure');
  deleted = true;
  release();
  await expect(stale.getByRole('complementary').getByRole('button', { name: '归档报错后删除', exact: true })).toHaveCount(0);
  await expect(openTab).toHaveCount(0);
  await stale.clock.runFor(20_000);
  expect(calls.filter(call => call.startsWith('stale-'))).toEqual(['stale-before-delete']);
});

for (const firstStatus of [404, 503]) {
  test(`product card recovers on the current page after three consecutive ${firstStatus} responses`, async ({ page, context }) => {
    const counts = countAssistantRequests(context);
    const sessionId='product-repeat',turnId='product-repeat-turn';
    await context.addInitScript(({ sessionId, turnId }) => {
      if (!localStorage.getItem('ai_assistant_sessions')){
        const now = Date.now();
        localStorage.setItem('ai_assistant_current_session_id',sessionId);
        localStorage.setItem('ai_assistant_sessions',JSON.stringify([{id:sessionId,title:'商品复查',createdAt:now,updatedAt:now,messages:[
          {id:'pq',role:'user',content:'读取商品',timestamp:now},
          {id:'pr',role:'assistant',content:'已缓存的商品正文',timestamp:now+1,turnId,productWidgetRecoveryPending:true},
        ]}]));
      }
      const write = Storage.prototype.setItem;
      Storage.prototype.setItem = function (key, value) {
        if(key==='ai_assistant_sessions'&&value.includes('复查商品名称')) throw new DOMException('test quota','QuotaExceededError');
        write.call(this, key, value);
      };
    },{sessionId,turnId});
    await context.route('**/api/assistant/sessions',r => r.request().method()==='GET'
      ?r.fulfill({json:{success:true,sessions:[]}})
      :r.fulfill({status:503,json:{success:false}}));
    const calls: number[] = [];
    await context.route('**/api/assistant/turns/*/snapshot',r=>{
      expect(new URL(r.request().url()).pathname).toContain(turnId);
      if (calls.length < 3) {
        calls.push(firstStatus);
        return r.fulfill({status:firstStatus,json:{success:false,error:'模拟短暂查询失败'}});
      }
      calls.push(200);
      return r.fulfill({json:{success:true,snapshot:{id:turnId,threadId:sessionId,status:'completed',
        items:[{id:'text',kind:'agentMessage',status:'done',content:'快照正文'}],
        productWidget:{itemId:'100000000000',platform:'jd',title:'复查商品名称',mainImages:[],detailImages:[],skuImages:[],allImages:[]}}}});
    });
    await page.clock.install();
    const drawer = await openSidebar(page);
    await expect(drawer.getByText('已缓存的商品正文',{exact:true})).toBeVisible();
    await expect.poll(() => calls.length).toBe(1);
    for (const [index, delay] of [3100, 3100, 6100].entries()) {
      await page.clock.runFor(delay);
      await expect.poll(() => calls.length).toBe(index + 2);
    }
    await expect(drawer.getByText('复查商品名称', { exact: true })).toBeVisible();
    await expect(drawer.getByText('已缓存的商品正文', { exact: true })).toBeVisible();
    expect(calls).toEqual([firstStatus, firstStatus, firstStatus, 200]);
    await page.close();
    for (let i = 0; i < 2; i++){
      const reopened = await context.newPage();
      const newDrawer = await openSidebar(reopened);
      await expect(newDrawer.getByText('复查商品名称',{exact:true})).toBeVisible();
      await expect(newDrawer.getByText('已缓存的商品正文',{exact:true})).toBeVisible();
      await reopened.close();
    }
    expect(calls).toEqual([firstStatus, firstStatus, firstStatus, 200, 200, 200]);
    expect(counts).toEqual({ upload: 0, submit: 0, query: 6, seal: 0 });
  });
}

for (const scenario of ['success', '503', 'switch', 'send', 'hidden-delete'] as const) {
test(`two pending product cards keep independent recovery requests (${scenario})`,async ({page,context})=>{
  await page.clock.install();
  const counts=countAssistantRequests(context);
  const sessionId='parallel-products-' + scenario;
  await page.route('**/api/assistant/sessions', request => request.request().method() === 'GET'
    ? request.fulfill({ json: { success: true, sessions: [] } }) : request.continue());
  await page.addInitScript(sessionId=>{
    if (localStorage.getItem('ai_assistant_sessions')) return;
    const now=Date.now();
    localStorage.setItem('ai_assistant_current_session_id',sessionId);
    localStorage.setItem('ai_assistant_sessions',JSON.stringify([{id:sessionId,title:'两个待恢复商品',createdAt:now,updatedAt:now,
      messages:[1,2].flatMap(n=>[
        {id:'q'+n,role:'user',content:'读取商品'+n,timestamp:now},
        {id:'r'+n,role:'assistant',content:'已缓存正文'+n,timestamp:now+n,turnId:'product-turn-'+n,productWidgetRecoveryPending:true},
      ])}, { id: 'other-product-session', title: '另一段对话', createdAt: now - 1, updatedAt: now - 1, messages: [
        { id: 'other-reply', role: 'assistant', content: '另一段对话正文', timestamp: now - 1 },
      ] }]));
  },sessionId);
  const calls:string[]=[];
  const sends: string[] = [];
  await page.route('**/api/assistant/turn/start', request => {
    sends.push(request.request().postDataJSON().messages.at(-1).content);
    return request.fulfill({ json: { success: true, reply: '新问题已回答' } });
  });
  await page.route('**/api/assistant/sessions?id=*', request => request.continue());
  let release!:()=>void;
  const gate=new Promise<void>(resolve=>release=resolve);
  await page.route('**/api/assistant/turns/*/snapshot',async r=>{
    const turnId = new URL(r.request().url()).pathname.split('/').at(-2)!;
    calls.push(turnId);
    if (scenario === '503' && turnId.endsWith('1') && calls.filter(id => id === turnId).length === 1) {
      return r.fulfill({status:503,json:{success:false}});
    }
    if(turnId.endsWith('2')) await gate;
    return r.fulfill({json:{success:true,snapshot:{id:turnId,threadId:sessionId,status:'completed',items:[],
      productWidget:{itemId:'10000000000'+turnId.at(-1),platform:'jd',title:'并行商品'+turnId.at(-1),mainImages:[],detailImages:[],skuImages:[],allImages:[]}}}}).catch(()=>undefined);
  });
  const drawer=await openSidebar(page);
  try {
    await expect.poll(() => calls.length).toBe(2);
    if (scenario === '503') await page.clock.runFor(6_500);
    await expect(drawer.getByText('并行商品1',{exact:true})).toBeVisible();
    await expect(drawer.getByText('已缓存正文2', { exact: true })).toBeVisible();
    if (scenario === 'send') {
      await drawer.getByRole('textbox').last().fill('商品恢复中的新问题');
      await drawer.getByRole('button', { name: '发送消息', exact: true }).click();
      await expect(drawer.getByText('新问题已回答', { exact: true })).toBeVisible();
    }
    if (scenario === 'switch' || scenario === 'hidden-delete') {
      await drawer.getByRole('button', { name: '历史对话', exact: true }).click();
      await drawer.getByRole('button', { name: '另一段对话', exact: true }).click();
      await expect(drawer.getByText('另一段对话正文', { exact: true })).toBeVisible();
      if (scenario === 'hidden-delete') {
        expect(await page.evaluate(async id => (await fetch('/api/assistant/sessions?id=' + id, { method: 'DELETE' })).status, sessionId)).toBe(200);
        release();
        await drawer.getByRole('button', { name: '历史对话', exact: true }).click();
        await expect(drawer.getByRole('button', { name: '两个待恢复商品', exact: true })).toHaveCount(0);
        await expect(drawer.getByText('并行商品2', { exact: true })).toHaveCount(0);
        expect(counts).toEqual({ upload: 0, submit: 0, query: 2, seal: 0 });
        return;
      }
      await drawer.getByRole('button', { name: '历史对话', exact: true }).click();
      await drawer.getByRole('button', { name: '两个待恢复商品', exact: true }).click();
      await expect(drawer.getByText('已缓存正文2', { exact: true })).toBeVisible();
    }
  } finally {release();}
  await expect(drawer.getByText('并行商品2',{exact:true})).toBeVisible();
  expect(calls.sort()).toEqual(scenario === '503' ? ['product-turn-1', 'product-turn-1', 'product-turn-2'] : ['product-turn-1', 'product-turn-2']);
  expect(sends).toEqual(scenario === 'send' ? ['商品恢复中的新问题'] : []);
  expect(counts).toEqual({ upload: 0, submit: scenario === 'send' ? 1 : 0, query: scenario === '503' ? 3 : 2, seal: 0 });
});
}
