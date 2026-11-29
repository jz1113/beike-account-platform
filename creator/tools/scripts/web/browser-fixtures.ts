import { join } from 'node:path';
import { expect, test as base } from '@playwright/test';
import type { Page } from '@playwright/test';

export function fixtureVideoPath(): string {
  const root = process.env.BEIKE_BROWSER_DATA_DIR;
  if (!root) throw new Error('请通过 pnpm test:browser 启动浏览器测试');
  return join(root, 'storage', 'local', 'browser-test', 'timeline.mp4');
}

export async function configureCustomReviewSkill(page: Page) {
  await page.route('**/api/catalog/skills', route => route.fulfill({ json: {
    success: true, hiddenOfficialRecipes: [], skills: [{ kind: 'assistant', content: {
      id: 'custom-media-review', name: 'custom-media-review', displayName: '我的素材审校', description: '核对图片、视频和文档',
      prompt: '根据作者的清单核对素材。', meta: { kind: 'creation', genres: ['文本'], tags: [] },
      isBuiltin: false, libraryVersion: 'fixture-v1',
    } }],
  } }));
}

const localReads = new Set([
  '/api/health', '/api/system/models/pricing',
  '/api/catalog/skills', '/api/catalog/category-skills',
  '/api/catalog/assets/deconstruct/jobs', '/api/assets/tasks',
  '/api/assistant/sessions',
]);

export const fixtureAuthSession = {
  success: true,
  authenticated: true,
  user: {
    id: 'usr-browser-fixture',
    email: 'creator@fixture.local',
    nickname: '创作者',
    status: 'active',
    workspaceId: 'local',
    activeKeyId: '',
    lastActiveAt: '2026-11-15T00:00:00.000Z',
    createdAt: '2026-11-15T00:00:00.000Z',
  },
  quota: {
    hasActiveKey: false,
    microsTotal: 0,
    microsUsed: 0,
    microsReserved: 0,
    microsAvailable: 0,
    pointsTotal: 0,
    pointsUsed: 0,
    pointsReserved: 0,
    pointsAvailable: 0,
  },
};

export const fixtureRelayAccount = {
  success: true,
  hasActiveKey: false,
  activeKey: null,
  canReplaceKey: true,
  recentLogs: [],
};

export const fixtureProvider = {
  id: 'fixture-provider',
  name: '测试渠道',
  baseUrl: 'https://api.example.com/v1',
  apiKey: 'fixture-key',
  providerType: 'openai',
  enabled: true,
};

export type ModalityFixtureEntry = {
  modality: 'chat' | 'image' | 'video' | 'voice';
  models: Array<Record<string, unknown>>;
};

export function configureModalityModels(page: Page, entries: ModalityFixtureEntry[]) {
  return page.addInitScript(({ provider, entries }) => {
    const rawProviders = localStorage.getItem('beike_api_providers_v2');
    const existing = rawProviders ? JSON.parse(rawProviders) : [];
    const list = Array.isArray(existing) ? existing : [];
    if (!list.some((item: { id?: string }) => item?.id === provider.id)) {
      localStorage.setItem('beike_api_providers_v2', JSON.stringify([...list, provider]));
    }
    for (const entry of entries) {
      localStorage.setItem(
        `beike_modality_models_v1_${entry.modality}`,
        JSON.stringify(entry.models.map((item) => (
          item.channelId ? item : { ...item, channelId: provider.id }
        ))),
      );
    }
  }, { provider: fixtureProvider, entries });
}

export function configureAgentModel(page: Page) {
  return configureModalityModels(page, [{
    modality: 'chat',
    models: [{ id: 'fixture-chat', name: '测试对话模型', modelId: 'gpt-6.1-sol', modality: 'chat' }],
  }]);
}

const settingsLanguageLabels = {
  'zh-CN': { dialog: '设置', language: '语言', close: '关闭' },
  'en-US': { dialog: 'Settings', language: 'Language', close: 'Close' },
  'ja-JP': { dialog: '設定', language: '言語', close: '閉じる' },
  'ko-KR': { dialog: '설정', language: '언어', close: '닫기' },
};

export const languageSwitchOrder = ['en-US', 'ja-JP', 'ko-KR', 'zh-CN'] as const;

export async function switchDisplayLanguage(page: Page, from: keyof typeof settingsLanguageLabels, to: keyof typeof settingsLanguageLabels) {
  const previous = settingsLanguageLabels[from];
  const selected = settingsLanguageLabels[to];
  const option = `button[lang="${to}"]`;
  await page.locator('main').first().waitFor();
  await page.keyboard.press('Control+,');
  const settings = page.getByRole('dialog', { name: previous.dialog, exact: true });
  await settings.getByRole('button', { name: previous.language, exact: true }).click();
  await settings.locator(option).click();
  const updated = page.getByRole('dialog', { name: selected.dialog, exact: true });
  await expect(updated.locator(option)).toHaveAttribute('aria-pressed', 'true');
  await updated.getByRole('button', { name: selected.close, exact: true }).click();
  await expect(updated).toBeHidden();
  await expect(page.locator('html')).toHaveAttribute('lang', to);
}

export type BrowserLocale = (typeof languageSwitchOrder)[number];

export async function checkAfterSwitchAndReload(page: Page, url: string, check: (locale: BrowserLocale) => Promise<void>) {
  let previous: BrowserLocale = 'zh-CN';
  for (const locale of languageSwitchOrder) {
    await page.goto(url);
    await test.step(`Check after switching to ${locale}`, async () => {
      await switchDisplayLanguage(page, previous, locale);
      await check(locale);
    });
    await test.step(`Check after reloading in ${locale}`, async () => {
      await page.reload();
      await expect(page.locator('html')).toHaveAttribute('lang', locale);
      await check(locale);
    });
    previous = locale;
  }
}

/** Tests seeded before project scoping explicitly reopen their legacy conversation. */
export async function openAssistantDrawer(page: Page, reopenLegacy = false) {
  const legacyId = reopenLegacy ? await page.evaluate(() => {
    const sessions = JSON.parse(localStorage.getItem('ai_assistant_sessions') || '[]') as Array<{ id: string; title: string; messages: unknown[] }>;
    const current = localStorage.getItem('ai_assistant_current_session_id');
    const legacy = sessions.filter(session => !session.id.startsWith('asst-canvas:') && (session.title !== '新对话' || session.messages.length));
    return legacy.find(session => session.id === current)?.id;
  }) : undefined;
  await page.getByRole('button', { name: '点击唤起AI创作助手' }).click();
  const drawer = page.getByRole('dialog', { name: '贝壳 Agent 助手' });
  if (legacyId) {
    await drawer.getByRole('button', { name: '历史对话', exact: true }).click();
    await drawer.getByRole('dialog', { name: '历史对话' }).locator(`[data-session-id=${JSON.stringify(legacyId)}]`).click();
  }
  return drawer;
}

/** Scope retry and resend actions to the failed reply, independently of its error layout. */
export function failedAgentReply(page: Page, message = '对话已中断，可重试') {
  return page.getByLabel('Agent 回复', { exact: true })
    .filter({ has: page.getByText(message, { exact: true }) });
}

export const test = base.extend<{ guarded: void }>({
  guarded: [async ({ context, baseURL }, use) => {
    const unexpected: string[] = [];
    await context.route('**/*', async route => {
      const url = new URL(route.request().url());
      const method = route.request().method();
      if (url.origin !== baseURL) return route.abort();
      if (!url.pathname.startsWith('/api/')) return route.continue();
      if (method === 'GET' && url.pathname === '/api/auth/me') {
        return route.fulfill({ json: fixtureAuthSession });
      }
      if (method === 'GET' && url.pathname === '/api/relay/account') {
        return route.fulfill({ json: fixtureRelayAccount });
      }
      if (method === 'GET' && url.pathname === '/api/relay/catalog') {
        return route.fulfill({ json: { success: true, pointsPerYuan: 10, items: [] } });
      }
      if (method === 'GET' && (localReads.has(url.pathname) || /^\/api\/assistant\/threads\/[^/]+\/status$/.test(url.pathname))
          || (method === 'POST' || method === 'DELETE') && /^\/api\/assistant\/threads\/[^/]+\/operation$/.test(url.pathname)
          || method === 'PUT' && url.pathname === '/api/assistant/sessions') {
        return route.continue();
      }
      unexpected.push(method + ' ' + url.pathname);
      await route.abort();
    });
    await use();
    expect(unexpected, 'unmocked local API requests (blocked before reaching Go)').toEqual([]);
  }, { auto: true }],
});

export { expect };
