import type { BrowserContext, Page } from '@playwright/test';
import { expect, test, openAssistantDrawer } from './browser-fixtures';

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

for (const scenario of ['normal', 'delayed-notification', 'fallback-marker', 'broadcast-only'] as const) {
  test(`sidebar discards a successful response after cross-tab deletion (${scenario})`, async ({ page, context }) => {
    const delayNotification = scenario === 'delayed-notification';
    const markerQuota = scenario === 'fallback-marker' || scenario === 'broadcast-only';
    const stale = await context.newPage();
    if (markerQuota) await stale.clock.install();
    const counts = countAssistantRequests(context, stale);
    const sessionId = 'sidebar-deleted-' + scenario, turnId = 'sidebar-deleted-turn-' + scenario;
    await context.addInitScript(({ sessionId, turnId }) => {
      if (localStorage.getItem('ai_assistant_sessions')) return;
      const now = Date.now();
      localStorage.setItem('ai_assistant_current_session_id', sessionId);
      localStorage.setItem('ai_assistant_sessions', JSON.stringify([{ id: sessionId, title: '待跨页删除', createdAt: now, updatedAt: now, messages: [
        { id: 'q', role: 'user', content: '等待原回复', timestamp: now },
        { id: 'r', role: 'assistant', content: '删除前缓存正文', timestamp: now + 1, turnId, turnRecoveryPending: true, streamingStatus: '正在恢复' },
      ] }]));
    }, { sessionId, turnId });
    if (delayNotification) await stale.addInitScript(() => {
      Object.defineProperty(window, 'BroadcastChannel', { value: undefined });
      window.addEventListener('storage', event => {
        if (event.key === 'ai_assistant_deleted_ids') event.stopImmediatePropagation();
      }, true);
    });
    if (markerQuota) await page.addInitScript(broadcastOnly => {
      const write = Storage.prototype.setItem;
      Storage.prototype.setItem = function (key, value) {
        if (this === localStorage && (key === 'ai_assistant_deleted_ids' || (broadcastOnly && key === 'ai_assistant_deleted_ids_fallback'))) {
          throw new DOMException('测试删除标记配额', 'QuotaExceededError');
        }
        return write.call(this, key, value);
      };
    }, scenario === 'broadcast-only');
    let held = false;
    let release!: () => void;
    const gate = new Promise<void>(resolve => { release = resolve; });
    let releaseSave!: () => void;
    const saveGate = new Promise<void>(resolve => { releaseSave = resolve; });
    const staleSaves: string[][] = [];
    const savedCounts: number[] = [];
    await context.route('**/api/assistant/sessions*', async request => {
      const method = request.request().method();
      if (method === 'PUT' && request.request().frame().page() === stale) {
        const sessions = request.request().postDataJSON().sessions.filter((session: { id: string }) => session.id === sessionId);
        if (!sessions.length) return request.continue();
        staleSaves.push(sessions.map((session: { id: string }) => session.id));
        if (markerQuota && staleSaves.length === 1) await saveGate;
        if (markerQuota) {
          const response = await request.fetch({ postData: { sessions } });
          savedCounts.push((await response.json()).count);
          return request.fulfill({ response });
        }
      }
      if (markerQuota && method === 'DELETE') return request.fulfill({ response: await request.fetch() });
      return request.fulfill({ json: { success: true, sessions: [] } });
    });
    await context.route('**/api/assistant/turns/*/snapshot', async request => {
      if (request.request().frame().page() !== stale) return request.fulfill({ status: 404, json: { success: false } });
      held = true;
      await gate;
      return request.fulfill({ json: { success: true, snapshot: { id: turnId, threadId: sessionId, status: 'completed', items: [
        { id: 'reply', kind: 'agentMessage', status: 'done', content: '侧栏迟到成功正文' },
      ] } } }).catch(() => undefined);
    });
    const drawer = await openSidebar(stale);
    await expect.poll(() => held).toBe(true);
    try {
      const removing = await openSidebar(page);
      if (markerQuota) {
        for (const [from, to] of [['待跨页删除', '第一份待保存'], ['第一份待保存', '第二份待保存']]) {
          await drawer.getByRole('button', { name: '历史对话', exact: true }).click();
          await drawer.getByRole('button', { name: '重命名对话 ' + from, exact: true }).click();
          await drawer.getByRole('textbox', { name: '对话名称' }).fill(to);
          await drawer.getByRole('button', { name: '保存对话名称' }).click();
          await stale.keyboard.press('Escape');
          await stale.clock.runFor(500);
          await expect.poll(() => staleSaves.length).toBe(1);
        }
      }
      await removing.getByRole('button', { name: '历史对话', exact: true }).click();
      await removing.getByRole('button', { name: '删除对话 待跨页删除', exact: true }).click();
      await removing.getByRole('button', { name: '删除', exact: true }).click();
      await expect(removing.getByText('删除前缓存正文', { exact: true })).toHaveCount(0);
      if (scenario !== 'broadcast-only') await expect.poll(() => page.evaluate(() => [
        ...JSON.parse(localStorage.getItem('ai_assistant_deleted_ids') || '[]'),
        ...JSON.parse(localStorage.getItem('ai_assistant_deleted_ids_fallback') || '[]'),
      ])).toContain(sessionId);
      if (delayNotification) await expect(drawer.getByText('删除前缓存正文', { exact: true })).toBeVisible();
      else await expect(drawer.getByText('删除前缓存正文', { exact: true })).toHaveCount(0);
    } finally {
      release();
      releaseSave();
    }
    await expect(drawer.getByText('删除前缓存正文', { exact: true })).toHaveCount(0);
    await expect(drawer.getByText('侧栏迟到成功正文', { exact: true })).toHaveCount(0);
    expect(await stale.evaluate(id => (localStorage.getItem('ai_assistant_sessions') || '').includes(id), sessionId)).toBe(false);
    if (markerQuota) {
      await expect.poll(() => savedCounts).toEqual([0]);
      await stale.clock.runFor(1000);
      const reopened = await context.newPage();
      const freshDrawer = await openSidebar(reopened);
      await expect(freshDrawer.getByText('侧栏迟到成功正文', { exact: true })).toHaveCount(0);
      expect(await reopened.evaluate(id => (localStorage.getItem('ai_assistant_sessions') || '').includes(id), sessionId)).toBe(false);
      expect(staleSaves).toEqual([[sessionId]]);
      await reopened.close();
    }
    expect(counts).toEqual({ upload: 0, submit: 0, query: 1, seal: 0 });
  });
}

const route = { id: 'recovery-route', modelId: 'gpt-6.1-sol', name: '恢复测试模型', channelId: 'recovery-provider', modality: 'chat' };
const provider = { id: 'recovery-provider', name: '恢复测试渠道', baseUrl: 'https://recovery.example/v1', apiKey: 'test-fixture', providerType: 'openai', enabled: true };

test.beforeEach(async ({ context }) => {
  await context.addInitScript(({ route, provider }) => {
    localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify([route]));
    localStorage.setItem('beike_api_providers_v2', JSON.stringify([provider]));
    localStorage.setItem('beike_assistant_selected_model', route.id);
  }, { route, provider });
});


async function limitDeletionSignals(removing: Page, stale: Page, breakArchive: boolean) {
  await removing.addInitScript(() => {
    const write = Storage.prototype.setItem;
    Storage.prototype.setItem = function (key, value) {
      if (this === localStorage && key.startsWith('ai_assistant_deleted_ids')) throw new DOMException('fixture quota', 'QuotaExceededError');
      write.call(this, key, value);
    };
  });
  await stale.addInitScript(breakArchive => {
    const Native = window.BroadcastChannel;
    window.BroadcastChannel = class extends Native {
      constructor(name: string) {
        super(name);
        if (name === 'ai_assistant_deleted_ids') this.addEventListener('message', event => event.stopImmediatePropagation());
      }
    };
    if (!breakArchive) return;
    const open = IDBFactory.prototype.open;
    IDBFactory.prototype.open = function (name, version) {
      if (name === 'beike-assistant-deletions') throw new DOMException('fixture archive failure', 'UnknownError');
      return open.call(this, name, version);
    };
  }, breakArchive);
}

for (const scenario of ['delayed-broadcast', 'unreadable-archive', 'delayed-delete-response', 'stale-status', 'independent-browser', 'live-tool'] as const) {
test(`late client action after Go commits deletion (${scenario})`,async ({page,context,browser})=>{
  const stale=await context.newPage();
  const counts=countAssistantRequests(context,stale);
  const sessionId='late-action-deletion-' + scenario;
  await context.addInitScript(sessionId=>{
    if(localStorage.getItem('ai_assistant_sessions'))return;
    const now=Date.now();
    localStorage.setItem('ai_assistant_current_session_id',sessionId);
    localStorage.setItem('ai_assistant_sessions',JSON.stringify([{id:sessionId,title:'删除流式对话',createdAt:now,updatedAt:now,messages:[]}]));
  },sessionId);
  await limitDeletionSignals(page, stale, scenario === 'unreadable-archive' || scenario === 'stale-status');
  let submitted = false, deleted = false;
  const staleSaves: string[] = [];
  let release!:()=>void;
  const gate=new Promise<void>(resolve=>release=resolve);
  let acknowledge!: () => void;
  const deleteResponse = new Promise<void>(resolve => acknowledge = resolve);
  let releaseStatus!: () => void;
  const statusResponse = new Promise<void>(resolve => releaseStatus = resolve);
  let validToolStatusHeld = false;
  if (scenario === 'stale-status') await stale.route('**/api/assistant/threads/*/status', async r => {
    const response = await r.fetch();
    if (submitted && !validToolStatusHeld) {
      expect((await response.json()).deleted).toBe(false);
      validToolStatusHeld = true;
      await statusResponse;
    }
    return r.fulfill({ response });
  });
  if (scenario === 'independent-browser') await stale.route('**/api/assistant/threads/*/operation', async r => {
    if (r.request().method() === 'POST') {
      validToolStatusHeld = true;
      await statusResponse;
    }
    return r.continue();
  });
  await context.route('**/api/assistant/sessions*', async r=>{
    // These fixtures seed one thread per browser context. Keep real writes and
    // deletes, and keep other scenarios' saved threads out of the drawer.
    if (r.request().method() === 'GET') return r.fulfill({ json: { success: true, sessions: [] } });
    if(r.request().method()==='DELETE') {
      const response = await r.fetch();
      expect(response.ok()).toBe(true);
      deleted=true;
      if (scenario === 'delayed-delete-response' || scenario === 'stale-status') await deleteResponse;
      return r.fulfill({ response });
    }
    if (deleted && r.request().method() === 'PUT' && r.request().frame().page() === stale) {
      staleSaves.push(...r.request().postDataJSON().sessions.map(session => session.id));
    }
    return r.continue();
  });
  await stale.route('**/api/assistant/turn/start',async r=>{
    submitted=true;
    await gate;
    return r.fulfill({headers:{'content-type':'text/event-stream'},body:[
      {type:'item/toolCall/completed',itemId:'late-action',name:'navigate',status:'done',action:{action:'trigger_generate',prompt:'迟到工具覆写首页草稿'}},
      {type:'item/agentMessage/completed',itemId:'reply',content:'迟到回复'},{type:'turn/completed'},
    ].map(event=>'data: '+JSON.stringify(event)+'\n\n').join('')});
  });
  await stale.goto('/');
  await stale.getByRole('textbox', { name: '提示词' }).fill('应保留的首页草稿');
  await stale.getByRole('button', { name: '画布', exact: true }).click();
  await stale.getByRole('region', { name: '最近画布' }).getByRole('button', { name: '新建画布', exact: true }).click();
  await openAssistantDrawer(stale, true);
  const drawer = stale.getByRole('dialog', { name: '贝壳 Agent 助手' });
  const removing=await openSidebar(page);
  await drawer.getByRole('textbox').last().fill('暂留在画布');
  await drawer.getByRole('button',{name:'发送消息',exact:true}).click();
  const composer=stale.locator('[data-prompt-composer]:visible').getByRole('textbox',{name:'提示词'});
  try {
    await expect.poll(()=>submitted).toBe(true);
    if (scenario === 'live-tool') {
      release();
      await expect(stale.getByRole('heading', { name: '让灵感，在画布上展开' })).toBeVisible();
      await stale.getByRole('button', { name: '创作', exact: true }).click();
      await expect(composer).toHaveText('迟到工具覆写首页草稿');
      expect(counts).toEqual({ upload: 0, submit: 1, query: 0, seal: 0 });
      return;
    }
    if (scenario === 'stale-status' || scenario === 'independent-browser') {
      release();
      await expect.poll(() => validToolStatusHeld).toBe(true);
    }
    if (scenario === 'independent-browser') {
      const isolated = await browser.newContext();
      try {
        const tab = await isolated.newPage();
        await tab.goto(new URL('/', stale.url()).href);
        const status = await tab.evaluate(async id => (await fetch('/api/assistant/sessions?id=' + id, { method: 'DELETE' })).status, sessionId);
        expect(status).toBe(200);
        deleted = true;
      } finally { await isolated.close(); }
    } else {
      await removing.getByRole('button',{name:'历史对话',exact:true}).click();
      await removing.getByRole('button',{name:'删除对话 删除流式对话',exact:true}).click();
      await removing.getByRole('button',{name:'删除',exact:true}).click();
    }
    await expect.poll(()=>deleted).toBe(true);
    if (scenario !== 'delayed-delete-response' && scenario !== 'stale-status' && scenario !== 'independent-browser') {
      await expect(removing.getByRole('button', { name: '历史对话', exact: true })).not.toHaveText('删除流式对话');
    }
    release();
    releaseStatus();
    await expect(drawer.getByRole('button', { name: '历史对话', exact: true })).not.toHaveText('删除流式对话');
    await expect(drawer.getByText('迟到回复', { exact: true })).toHaveCount(0);
    await stale.getByRole('button', { name: '项目菜单', exact: true }).click();
    await stale.getByRole('button', { name: '返回主页', exact: true }).click();
    await expect(composer).toHaveText('应保留的首页草稿');
    expect(staleSaves).not.toContain(sessionId);
  } finally { release(); releaseStatus(); acknowledge(); }
  expect(counts).toEqual({ upload: 0, submit: 1, query: 0, seal: 0 });
});
}

for (const scenario of ['normal', 'unreadable-archive', 'delayed-delete-response'] as const) {
  test(`sidebar deletion during sequential media upload (${scenario})`, async ({page,context}) => {
    const stale = await context.newPage();
    const staleCounts=countAssistantRequests(context,stale);
    const sessionId='delete-upload-' + scenario;
    await context.addInitScript(sessionId=>{
      if (localStorage.getItem('ai_assistant_sessions')) return;
      const now=Date.now();
      localStorage.setItem('ai_assistant_current_session_id',sessionId);
      localStorage.setItem('ai_assistant_sessions',JSON.stringify([{id:sessionId,title:'删除上传中的对话',createdAt:now,updatedAt:now,messages:[]}]));
    },sessionId);
    if (scenario !== 'normal') await limitDeletionSignals(page, stale, scenario === 'unreadable-archive');
    let release!:()=>void;
    const held=new Promise<void>(resolve=>release=resolve);
    const uploads: Array<{ sessionId: string | null; status: number }>=[];
    const submits:unknown[]=[];
    let deleted = false;
    let acknowledge!: () => void;
    const deleteResponse = new Promise<void>(resolve => acknowledge = resolve);
    await context.route('**/api/assistant/sessions*', async r => {
      if (r.request().method() === 'GET') return r.fulfill({ json: { success: true, sessions: [] } });
      if (r.request().method() !== 'DELETE') return r.continue();
      const response = await r.fetch();
      expect(response.ok()).toBe(true);
      deleted = true;
      if (scenario === 'delayed-delete-response') await deleteResponse;
      return r.fulfill({ response });
    });
    await context.route('**/api/assistant/media',async r=>{
      const response = await r.fetch();
      const index = uploads.push({ sessionId: r.request().headers()['x-assistant-thread-id'] || null, status: response.status() });
      if(index===1) await held;
      return r.fulfill({ response }).catch(() => undefined);
    });
    await context.route('**/api/assistant/turn/start',r=>{
      submits.push(r.request().postDataJSON());
      return r.fulfill({json:{success:true,reply:'本轮已完成'}});
    });
    const drawer=await openSidebar(stale);
    const removing=await openSidebar(page);
    await drawer.locator('input[type=file][accept^="image/"]').setInputFiles([
      'src/client/public/app_logo.png','src/client/public/generated/workbook/thumbs/workbook-01.jpg',
    ]);
    await drawer.getByRole('textbox').last().fill('上传中的两个附件');
    await drawer.getByRole('button',{name:'发送消息',exact:true}).click();
    try {
      await expect.poll(()=>uploads.length).toBe(1);
      await removing.getByRole('button',{name:'历史对话',exact:true}).click();
      await removing.getByRole('button',{name:'删除对话 删除上传中的对话',exact:true}).click();
      await removing.getByRole('button',{name:'删除',exact:true}).click();
      await expect.poll(() => deleted).toBe(true);
      if (scenario !== 'delayed-delete-response') {
        await expect(removing.getByRole('button',{name:'历史对话',exact:true})).not.toHaveText('删除上传中的对话');
      }
      release();
      await expect(drawer.getByRole('button',{name:'历史对话',exact:true})).not.toHaveText('删除上传中的对话');
    } finally { release(); acknowledge(); }
    await expect(drawer.getByRole('textbox').last()).toBeEditable();
    expect(staleCounts).toEqual({ upload: 1, submit: 0, query: 0, seal: 0 });
    expect(uploads).toEqual([{ sessionId, status: 200 }]);
    expect(submits).toEqual([]);
  });
}

test('an old failure card does not query or seal a deleted session', async ({ page, context }) => {
  const stale = await context.newPage();
  const counts = countAssistantRequests(context, stale);
  const sessionId = 'deleted-sidebar-failure';
  await context.addInitScript(sessionId => {
    if (localStorage.getItem('ai_assistant_sessions')) return;
    const now = Date.now();
    localStorage.setItem('ai_assistant_current_session_id', sessionId);
    localStorage.setItem('ai_assistant_sessions', JSON.stringify([{ id: sessionId, title: '待删除失败卡', createdAt: now, updatedAt: now,
      messages: [
        { id: 'user', role: 'user', content: '失败卡原正文', timestamp: now },
        { id: 'assistant', role: 'assistant', content: '失败卡已中断', timestamp: now, error: true, turnId: 'deleted-failure-turn', turnRecoveryPending: true },
      ],
    }]));
  }, sessionId);
  await limitDeletionSignals(page, stale, true);
  let committed = false;
  let acknowledge!: () => void;
  const deleteResponse = new Promise<void>(resolve => acknowledge = resolve);
  await context.route('**/api/assistant/sessions*', async route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { success: true, sessions: [] } });
    if (route.request().method() !== 'DELETE') return route.continue();
    const response = await route.fetch();
    expect(response.ok()).toBe(true);
    committed = true;
    await deleteResponse;
    return route.fulfill({ response });
  });
  await stale.route('**/api/assistant/turns/*/snapshot', route => route.continue());
  await stale.route('**/api/assistant/turn/seal-unclaimed', route => route.continue());
  const drawer = await openSidebar(stale);
  const removing = await openSidebar(page);
  try {
    await removing.getByRole('button', { name: '历史对话', exact: true }).click();
    await removing.getByRole('button', { name: '删除对话 待删除失败卡', exact: true }).click();
    await removing.getByRole('button', { name: '删除', exact: true }).click();
    await expect.poll(() => committed).toBe(true);
    await drawer.getByRole('button', { name: '继续重试', exact: true }).click();
    await expect(drawer.getByText('失败卡已中断', { exact: true })).toHaveCount(0);
    expect(counts).toEqual({ upload: 0, submit: 0, query: 0, seal: 0 });
  } finally {
    acknowledge();
  }
});

test('a deleted-session response clears the in-flight failure without a snapshot query', async ({ page, context }) => {
  const stale = await context.newPage();
  const counts = countAssistantRequests(context, stale);
  const sessionId = 'deleted-during-sidebar-preflight';
  await context.addInitScript(sessionId => {
    if (localStorage.getItem('ai_assistant_sessions')) return;
    const now = Date.now();
    localStorage.setItem('ai_assistant_current_session_id', sessionId);
    localStorage.setItem('ai_assistant_sessions', JSON.stringify([{ id: sessionId, title: '待删除的发送会话', createdAt: now, updatedAt: now, messages: [] }]));
  }, sessionId);
  await limitDeletionSignals(page, stale, true);
  let releaseCheck!: () => void;
  const heldCheck = new Promise<void>(resolve => releaseCheck = resolve);
  let acknowledge!: () => void;
  const heldDelete = new Promise<void>(resolve => acknowledge = resolve);
  let checks = 0, committed = false;
  await stale.route('**/api/assistant/threads/*/status', async route => {
    const response = await route.fetch();
    if (++checks === 2) {
      expect((await response.json()).deleted).toBe(false);
      await heldCheck;
    }
    return route.fulfill({ response });
  });
  await context.route('**/api/assistant/sessions*', async route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { success: true, sessions: [] } });
    if (route.request().method() !== 'DELETE') return route.continue();
    const response = await route.fetch();
    expect(response.ok()).toBe(true);
    committed = true;
    await heldDelete;
    return route.fulfill({ response });
  });
  const submissions: { body: string; status: number; dispatched: boolean }[] = [];
  await stale.route('**/api/assistant/turn/start', async route => {
    const response = await route.fetch({ headers: { ...route.request().headers(), 'x-custom-base-url': 'http://127.0.0.1:1' } });
    submissions.push({ body: route.request().postDataJSON().messages.at(-1).content, status: response.status(),
      dispatched: (await response.json()).submissionNotDispatched !== true });
    return route.fulfill({ response });
  });
  const drawer = await openSidebar(stale);
  const removing = await openSidebar(page);
  try {
    await drawer.getByRole('textbox').last().fill('删除前排队的正文');
    await drawer.getByRole('button', { name: '发送消息', exact: true }).click();
    await expect.poll(() => checks).toBe(2);
    await removing.getByRole('button', { name: '历史对话', exact: true }).click();
    await removing.getByRole('button', { name: '删除对话 待删除的发送会话', exact: true }).click();
    await removing.getByRole('button', { name: '删除', exact: true }).click();
    await expect.poll(() => committed).toBe(true);
    releaseCheck();
    await expect(drawer.getByRole('button', { name: '历史对话', exact: true })).not.toHaveText('待删除的发送会话');
    await expect(drawer.getByRole('button', { name: '继续重试', exact: true })).toHaveCount(0);
    expect(submissions).toEqual([{ body: '删除前排队的正文', status: 410, dispatched: false }]);
    expect(counts).toEqual({ upload: 0, submit: 1, query: 0, seal: 0 });
  } finally {
    releaseCheck();
    acknowledge();
  }
});

for (const scenario of ['no-lock', 'held-lock', 'failed-delete', 'compacted'] as const) {
  test(`deferred tool result can be applied without another model request (${scenario})`, async ({page,context}) => {
    const other = await context.newPage();
    const counts = countAssistantRequests(context, page);
    const id = 'deferred-tool-' + scenario;
    await context.addInitScript(id => {
      if (localStorage.getItem('ai_assistant_sessions')) return;
      const now = Date.now();
      localStorage.setItem('ai_assistant_current_session_id', id);
      localStorage.setItem('ai_assistant_sessions',JSON.stringify([{id,title:'锁和删除失败测试',createdAt:now,updatedAt:now,messages:[]}]));
    }, id);
    if (scenario === 'no-lock' || scenario === 'compacted') await page.addInitScript(() => Object.defineProperty(navigator, 'locks', { value: undefined }));
    let releaseTool!: () => void, releaseDelete!: () => void;
    const toolGate = new Promise<void>(resolve => releaseTool = resolve);
    const deleteGate = new Promise<void>(resolve => releaseDelete = resolve);
    const prompts: string[] = [];
    let requestedDelete = false;
    if (scenario === 'compacted') await page.addInitScript(() => {
      const write = Storage.prototype.setItem;
      Storage.prototype.setItem = function(key,value) {
        if (this === localStorage && key === 'ai_assistant_sessions' && value.includes('工具准备的生图正文')) {
          throw new DOMException('测试缓存配额', 'QuotaExceededError');
        }
        return write.call(this,key,value);
      };
    });
    await context.route('**/api/assistant/sessions*', async route => {
      if (route.request().method() === 'GET') return route.fulfill({json:{success:true,sessions:[]}});
      if (route.request().method() !== 'DELETE') return scenario === 'compacted'
        ? route.fulfill({status:503,json:{success:false}}) : route.continue();
      requestedDelete = true;
      await deleteGate;
      return route.fulfill({status:503,json:{success:false,error:'测试删除失败'}});
    });
    await other.route('**/api/assistant/turns/*/snapshot', route => route.fulfill({json:{success:true,snapshot:{id:route.request().url().split('/').at(-2),threadId:id,status:'completed',items:[]}}}));
    await page.route('**/api/assistant/turns/*/snapshot', route => route.fulfill({json:{success:true,snapshot:{
      id:route.request().url().split('/').at(-2),threadId:id,status:'completed',items:[
        {id:'reply',kind:'agentMessage',content:'模型最终正文'},
        {id:'locked-tool',kind:'toolCall',name:'trigger_generate',displayName:'准备生图草稿',status:'done',
          action:{action:'trigger_generate',prompt:'工具准备的生图正文'}},
      ],
    }}}));
    await page.route('**/api/assistant/turn/start', async route => {
      prompts.push(route.request().postDataJSON().messages.at(-1).content);
      await toolGate;
      return route.fulfill({headers:{'content-type':'text/event-stream'},body:[
        {type:'item/started',itemId:'locked-tool',kind:'toolCall'},
        {type:'item/toolCall/started',itemId:'locked-tool',name:'trigger_generate',displayName:'准备生图草稿'},
        {type:'item/toolCall/completed',itemId:'locked-tool',name:'trigger_generate',displayName:'准备生图草稿',status:'done',summary:'工具返回的摘要',action:{action:'trigger_generate',prompt:'工具准备的生图正文'}},
        {type:'item/started',itemId:'reply',kind:'agentMessage'},
        {type:'item/agentMessage/completed',itemId:'reply',content:'模型最终正文'},
        {type:'turn/completed'},
      ].map(event=>'data: '+JSON.stringify(event)+'\n\n').join('')});
    });
    await page.goto('/');
    await page.getByRole('textbox',{name:'提示词'}).fill('原有首页草稿');
    await page.getByRole('button',{name:'画布',exact:true}).click();
    await page.getByRole('region',{name:'最近画布'}).getByRole('button',{name:'新建画布',exact:true}).click();
    await openAssistantDrawer(page, true);
    const drawer = page.getByRole('dialog',{name:'贝壳 Agent 助手'});
    try {
      if (scenario === 'held-lock') {
        await other.goto('/');
        await other.evaluate(async id => {
          let acquired!: () => void;
          const ready = new Promise<void>(resolve => acquired = resolve);
          const gate = new Promise<void>(resolve => {
            Object.assign(window,{releaseFixtureSessionLock:resolve});
          });
          void navigator.locks.request('beike:assistant-session:' + id, async () => { acquired(); await gate; });
          await ready;
        }, id);
      }
      await drawer.getByRole('textbox').last().fill('工具调用请求正文');
      await drawer.getByRole('button',{name:'发送消息',exact:true}).click();
      await expect.poll(() => prompts.length).toBe(1);
      if (scenario === 'failed-delete') {
        const removing = await openSidebar(other);
        await removing.getByRole('button',{name:'历史对话',exact:true}).click();
        await removing.getByRole('button',{name:'删除对话 锁和删除失败测试',exact:true}).click();
        await removing.getByRole('button',{name:'删除',exact:true}).click();
        await expect.poll(() => requestedDelete).toBe(true);
      }
      releaseTool();
      await expect(drawer.getByText('模型最终正文',{exact:true})).toBeVisible();
      if (scenario === 'failed-delete') {
        releaseDelete();
        await expect(other.getByText('删除失败，请重试',{exact:true})).toBeVisible();
      }
      if (scenario === 'held-lock') await other.evaluate(() => (window as Window & { releaseFixtureSessionLock: () => void }).releaseFixtureSessionLock());
      const apply = drawer.getByRole('button',{name:'应用工具结果 · 准备生图草稿',exact:true});
      await expect(apply).toBeVisible();
      if (scenario === 'compacted') {
        await expect.poll(() => page.evaluate(() => {
          const raw = localStorage.getItem('ai_assistant_sessions') || '';
          return raw.includes('"toolResultsRecoveryPending":true') && !raw.includes('工具准备的生图正文');
        })).toBe(true);
        await page.reload();
        await openAssistantDrawer(page, true);
        await expect(apply).toBeVisible();
      } else {
        await expect.poll(() => page.evaluate(() => localStorage.getItem('ai_assistant_sessions') || '')).toContain('工具准备的生图正文');
      }
      await apply.click();
      await expect(page.getByRole('heading',{name:'让灵感，在画布上展开'})).toBeVisible();
      await page.getByRole('button',{name:'创作',exact:true}).click();
      await expect(page.locator('[data-prompt-composer]:visible').getByRole('textbox',{name:'提示词'})).toHaveText('工具准备的生图正文');
      expect(prompts).toEqual(['工具调用请求正文']);
      expect(counts).toEqual({upload:0,submit:1,query:scenario === 'compacted' ? 1 : 0,seal:0});
    } finally { releaseTool(); releaseDelete(); }
  });
}

for (const phase of ['before-snapshot','before-seal'] as const) {
test('deleted failure card stops before '+phase, async ({ page, context }) => {
  const stale = await context.newPage();
  const counts = countAssistantRequests(context, stale);
  const sessionId = 'failure-audit-' + phase;
  await context.addInitScript(sessionId => {
    if (localStorage.getItem('ai_assistant_sessions')) return;
    const now = Date.now();
    localStorage.setItem('ai_assistant_current_session_id', sessionId);
    localStorage.setItem('ai_assistant_sessions', JSON.stringify([{ id: sessionId, title: '待删除失败卡', createdAt: now, updatedAt: now,
      messages: [
        { id: 'user', role: 'user', content: '失败卡原正文', timestamp: now },
        { id: 'assistant', role: 'assistant', content: '失败卡已中断', timestamp: now, error: true, turnId: 'failure-turn-' + sessionId, turnRecoveryPending: true },
      ],
    }]));
  }, sessionId);
  await limitDeletionSignals(page, stale, true);
  let committed = false;
  const status: boolean[] = [];
  const snapshots: number[] = [], seals: number[] = [];
  const heldCheckNumber = phase === 'before-snapshot' ? 1 : 2;
  let unblockCheck!:()=>void;
  const checkGate = new Promise<void>(resolve=>unblockCheck=resolve);
  await stale.route('**/api/assistant/threads/*/status', async route => {
    const response=await route.fetch();
    status.push((await response.json()).deleted);
    if (status.length === heldCheckNumber) await checkGate;
    return route.fulfill({response});
  });
  let acknowledge!: () => void;
  const deleteResponse = new Promise<void>(resolve => acknowledge = resolve);
  await context.route('**/api/assistant/sessions*', async route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { success: true, sessions: [] } });
    if (route.request().method() !== 'DELETE') return route.continue();
    const response = await route.fetch();
    expect(response.ok()).toBe(true);
    committed = true;
    await deleteResponse;
    return route.fulfill({ response });
  });
  await stale.route('**/api/assistant/turns/*/snapshot', async route => {
    const response = await route.fetch();
    snapshots.push(response.status());
    return route.fulfill({response});
  });
  await stale.route('**/api/assistant/turn/seal-unclaimed', async route => {
    const response = await route.fetch();
    seals.push(response.status());
    return route.fulfill({response});
  });
  const drawer = await openSidebar(stale);
  const removing = await openSidebar(page);
  try {
    await drawer.getByRole('button', { name: '继续重试', exact: true }).click();
    await expect.poll(()=>status.length).toBe(heldCheckNumber);
    await removing.getByRole('button', { name: '历史对话', exact: true }).click();
    await removing.getByRole('button', { name: '删除对话 待删除失败卡', exact: true }).click();
    await removing.getByRole('button', { name: '删除', exact: true }).click();
    await expect.poll(() => committed).toBe(true);
    unblockCheck();
    await expect(drawer.getByText('失败卡已中断', { exact: true })).toHaveCount(0);
    expect(counts).toEqual({upload:0,submit:0,query:phase === 'before-seal' ? 1 : 0,seal:0});
    expect(seals).toEqual([]);
    expect(snapshots).toEqual(phase === 'before-seal' ? [404] : []);
  } finally {
    unblockCheck();
    acknowledge();
  }
});
}

test('retry discards a recovered result when a separate browser deletes the session', async ({ page, browser, context }) => {
  const sessionId = 'review-completed-failure-recovery', turnId = 'review-completed-failure-turn';
  const counts = countAssistantRequests(context, page);
  await page.addInitScript(({ sessionId, turnId }) => {
    if (localStorage.getItem('ai_assistant_sessions')) return;
    const now = Date.now();
    localStorage.setItem('ai_assistant_current_session_id', sessionId);
    localStorage.setItem('ai_assistant_sessions', JSON.stringify([{ id: sessionId, title: '独立浏览器待删除', createdAt: now, updatedAt: now, messages: [
      { id: 'question', role: 'user', content: '原任务正文', timestamp: now },
      { id: 'failed', role: 'assistant', content: '原任务失败卡', timestamp: now + 1, error: true, turnId, turnRecoveryPending: true },
    ] }]));
  }, { sessionId, turnId });
  await context.route('**/api/assistant/sessions*', route => route.request().method() === 'GET' ? route.fulfill({ json: { success: true, sessions: [] } }) : route.continue());
  await page.route('**/api/assistant/turns/*/snapshot', route => route.fulfill({ json: { success: true, snapshot: {
    id: turnId, threadId: sessionId, status: 'completed', items: [{ id: 'result', kind: 'agentMessage', content: '删除后回显的原任务结果' }],
    productWidget: { itemId: '100000000002', platform: 'jd', title: '删除后回显的商品', mainImages: [], detailImages: [], skuImages: [], allImages: [] },
  } } }));
  let release!: () => void;
  const gate = new Promise<void>(resolve => { release = resolve; });
  let checked = false;
  let statusCalls = 0;
  await page.route('**/api/assistant/threads/*/status', async route => {
    const result = await route.fetch();
    if (++statusCalls === 2) {
      expect((await result.json()).deleted).toBe(false);
      checked = true;
      await gate;
    }
    return route.fulfill({ response: result });
  });
  const drawer = await openSidebar(page);
  const independent = await browser.newContext();
  try {
    const remote = await independent.newPage();
    await remote.goto(new URL('/', page.url()).href);
    await drawer.getByRole('button', { name: '继续重试', exact: true }).click();
    await expect.poll(() => checked).toBe(true);
    const deleted = await remote.evaluate(async id => (await fetch('/api/assistant/sessions?id=' + id, { method: 'DELETE' })).status, sessionId);
    expect(deleted).toBe(200);
    release();
    await expect(drawer.getByText('原任务失败卡', { exact: true })).toHaveCount(0);
    await expect(drawer.getByText('删除后回显的原任务结果', { exact: true })).toHaveCount(0);
    await expect(drawer.getByText('删除后回显的商品', { exact: true })).toHaveCount(0);
    const cached = await page.evaluate(() => localStorage.getItem('ai_assistant_sessions') || '');
    expect(cached).not.toContain(sessionId);
    expect(counts).toEqual({ upload: 0, submit: 0, query: 1, seal: 0 });
  } finally { release(); await independent.close(); }
});

test('late stream cannot publish a reply or product after cross-browser deletion', async ({ page, browser, context }) => {
  const id = 'review-live-response-after-delete';
  const counts = countAssistantRequests(context, page);
  await page.addInitScript(id => {
    if (localStorage.getItem('ai_assistant_sessions')) return;
    const now = Date.now();
    localStorage.setItem('ai_assistant_current_session_id', id);
    localStorage.setItem('ai_assistant_sessions', JSON.stringify([{ id, title: '迟到流式会话', createdAt: now, updatedAt: now, messages: [] }]));
  }, id);
  const staleSaves: string[] = [];
  let deleted = false;
  await context.route('**/api/assistant/sessions*', async route => {
    const method = route.request().method();
    if (method === 'GET') return route.fulfill({ json: { success: true, sessions: [] } });
    if (method === 'PUT' && deleted) {
      staleSaves.push(...route.request().postDataJSON().sessions.map(session => session.id));
    }
    return route.continue();
  });
  let release!: () => void;
  const gate = new Promise<void>(resolve => { release = resolve; });
  let prepared = false;
  await page.route('**/api/assistant/turn/start', async route => {
    const request = route.request().postDataJSON();
    expect(request.threadId).toBe(id);
    expect(request.messages.at(-1).content).toBe('本轮采集请求正文');
    const widget = { itemId: '100000000007', platform: 'jd', title: '实时流迟到商品', mainImages: [], detailImages: [], skuImages: [], allImages: [] };
    const items = [{ id: 'live-response', kind: 'agentMessage', content: '实时流迟到正文' }];
    const snapshot = { id: request.turnId, threadId: id, status: 'completed', items, productWidget: widget };
    const body = [
      { type: 'turn/started', turnId: request.turnId, threadId: id },
      { type: 'meta', modelUsed: 'gpt-6.1-sol', productWidget: widget },
      { type: 'turn/snapshot', turnId: request.turnId, threadId: id, snapshot },
      { type: 'turn/completed', turnId: request.turnId },
    ].map(event => 'data: ' + JSON.stringify(event) + '\n\n').join('');
    prepared = true;
    await gate;
    return route.fulfill({ headers: { 'content-type': 'text/event-stream' }, body });
  });
  await page.goto('/?view=video_sales');
  await page.getByRole('region', { name: '最近画布' }).getByRole('button', { name: '新建画布', exact: true }).click();
  await openAssistantDrawer(page, true);
  const drawer = page.getByRole('dialog', { name: '贝壳 Agent 助手' });
  const isolated = await browser.newContext();
  try {
    const remote = await isolated.newPage();
    await remote.goto(new URL('/', page.url()).href);
    await drawer.getByRole('textbox', { name: '消息内容' }).fill('本轮采集请求正文');
    await drawer.getByRole('button', { name: '发送消息', exact: true }).click();
    await expect.poll(() => prepared).toBe(true);
    expect(await remote.evaluate(async id => (await fetch('/api/assistant/sessions?id=' + id, { method: 'DELETE' })).status, id)).toBe(200);
    deleted = true;
    release();
    await expect(drawer.getByText('本轮采集请求正文', { exact: true })).toHaveCount(0);
    await expect(drawer.getByText('实时流迟到正文', { exact: true })).toHaveCount(0);
    await expect(drawer.getByText('实时流迟到商品', { exact: true })).toHaveCount(0);
    const staleCache = await page.evaluate(() => localStorage.getItem('ai_assistant_sessions') || '');
    expect(staleCache).not.toContain(id);
    expect(counts).toEqual({ upload: 0, submit: 1, query: 0, seal: 0 });
    expect(staleSaves).toEqual([]);
    expect(await remote.evaluate(async id => (await (await fetch('/api/assistant/threads/' + id + '/status')).json()).deleted, id)).toBe(true);
  } finally { release(); await isolated.close(); }
});

for (const pending of [false, true]) {
test(`reopening another browser omits a deleted session (pending=${pending})`, async ({ page, browser, context }) => {
  const id = `reopened-deleted-session-${pending}`;
  const counts = countAssistantRequests(context, page);
  await page.addInitScript(({ id, pending }) => {
    if (localStorage.getItem('ai_assistant_sessions')) return;
    const now = Date.now();
    localStorage.setItem('ai_assistant_current_session_id', id);
    localStorage.setItem('ai_assistant_sessions', JSON.stringify([{ id, title: '另一浏览器已删除的对话', createdAt: now, updatedAt: now, messages: [
      { id: 'user', role: 'user', content: '旧问题', timestamp: now },
      { id: 'assistant', role: 'assistant', content: '旧浏览器缓存的已完成正文', timestamp: now + 1, ...(pending ? { turnId: 'deleted-pending-turn', turnRecoveryPending: true } : {}) },
    ] }]));
  }, { id, pending });
  await page.route('**/api/assistant/turns/*/snapshot', route => route.fulfill({ status: 404, json: { success: false } }));
  await page.goto('/?view=video_sales');
  await page.getByRole('region', { name: '最近画布' }).getByRole('button', { name: '新建画布', exact: true }).click();
  const isolated = await browser.newContext();
  try {
    const remote = await isolated.newPage();
    await remote.goto(new URL('/', page.url()).href);
    const deleted = await remote.evaluate(async id => (await fetch('/api/assistant/sessions?id=' + id, { method: 'DELETE' })).status, id);
    expect(deleted).toBe(200);
    const list = page.waitForResponse(response => response.request().method() === 'GET' && new URL(response.url()).pathname === '/api/assistant/sessions');
    await page.reload();
    const response = await list;
    expect(response.ok()).toBe(true);
    expect((await response.json()).deletedIds).toContain(id);
    await expect.poll(() => page.evaluate(id => (localStorage.getItem('ai_assistant_sessions') || '').includes(id), id)).toBe(false);
    await openAssistantDrawer(page, true);
    const drawer = page.getByRole('dialog', { name: '贝壳 Agent 助手' });
    await expect(drawer.getByText('旧浏览器缓存的已完成正文', { exact: true })).toHaveCount(0);
    expect(counts).toEqual({ upload: 0, submit: 0, query: 0, seal: 0 });
  } finally { await isolated.close(); }
});
}

for (const applied of [false, true]) {
test(`snapshot recovery preserves the tool action state (applied=${applied})`, async ({ page, context }) => {
  const sessionId = `recovered-tool-${applied}`, turnId = `recovered-tool-turn-${applied}`;
  const counts = countAssistantRequests(context, page);
  await page.addInitScript(({ sessionId, turnId, applied }) => {
    if (localStorage.getItem('ai_assistant_sessions')) return;
    const now = Date.now();
    localStorage.setItem('ai_assistant_current_session_id', sessionId);
    localStorage.setItem('ai_assistant_sessions', JSON.stringify([{ id: sessionId, title: '工具尚未应用的对话', createdAt: now, updatedAt: now, messages: [
      { id: 'user', role: 'user', content: '准备一个草稿', timestamp: now },
      { id: 'assistant', role: 'assistant', content: '', timestamp: now + 1, turnId, turnRecoveryPending: true, ...(applied ? { appliedToolActions: ['snapshot-tool'] } : {}) },
    ] }]));
  }, { sessionId, turnId, applied });
  await page.route('**/api/assistant/sessions', r => r.request().method() === 'GET' ? r.fulfill({ json: { success: true, sessions: [] } }) : r.continue());
  await page.route('**/api/assistant/turns/*/snapshot', r => {
    return r.fulfill({ json: { success: true, snapshot: { id: turnId, threadId: sessionId, status: 'completed', items: [
      { id: 'snapshot-tool', kind: 'toolCall', name: 'trigger_generate', displayName: '准备生图草稿', status: 'done', action: { action: 'trigger_generate', prompt: '快照保存的工具草稿' } },
      { id: 'snapshot-reply', kind: 'agentMessage', content: '恢复后的最终正文' },
    ] } } });
  });
  await page.goto('/?view=video_sales');
  await page.getByRole('region', { name: '最近画布' }).getByRole('button', { name: '新建画布', exact: true }).click();
  await openAssistantDrawer(page, true);
  const drawer = page.getByRole('dialog', { name: '贝壳 Agent 助手' });
  await expect(drawer.getByText('恢复后的最终正文', { exact: true })).toBeVisible();
  const apply = drawer.getByRole('button', { name: '应用工具结果 · 准备生图草稿', exact: true });
  if (applied) await expect(apply).toHaveCount(0);
  else {
    await apply.click();
    await page.getByRole('button', { name: '创作', exact: true }).click();
    await expect(page.locator('[data-prompt-composer]:visible').getByRole('textbox', { name: '提示词' })).toHaveText('快照保存的工具草稿');
    await expect.poll(() => page.evaluate(() => localStorage.getItem('ai_assistant_sessions'))).toContain('"appliedToolActions":["snapshot-tool"]');
  }
  expect(counts).toEqual({ upload: 0, submit: 0, query: 1, seal: 0 });
});
}
