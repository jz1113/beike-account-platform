import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  SUPPORTED_LOCALES,
  useI18nStore,
  translate,
  t,
  localizeImageEditTitle,
  loadLocale,
  LOCALE_STORAGE_KEY,
} from './index';
import { describeServiceError, formatServiceError } from './serviceError';

const storage = new Map<string, string>();
const dictionaries = new Map<string, object>();
beforeAll(async () => {
  for (const { id } of SUPPORTED_LOCALES) dictionaries.set(id, await loadLocale(id));
});

function messageEntries(messages: object, prefix = ''): Array<[string, string]> {
  return Object.entries(messages).flatMap(([name, value]) => {
    const key = `${prefix}${name}`;
    return typeof value === 'string' ? [[key, value]] : messageEntries(value, `${key}.`);
  });
}

const placeholders = (message: string) => [...new Set(message.match(/\{\w+\}/g))].sort();

beforeEach(() => {
  storage.clear();
  vi.stubGlobal('localStorage', {
    getItem: (key: string) => storage.get(key) ?? null,
    setItem: (key: string, value: string) => {
      storage.set(key, value);
    },
    removeItem: (key: string) => {
      storage.delete(key);
    },
  });
  vi.stubGlobal('document', { documentElement: { lang: 'zh-CN' } });
  useI18nStore.setState({ locale: 'zh-CN' });
});

describe('service errors', () => {
  it.each([
    [{ status: 403, error: '上游拒绝了这次请求' }, 'serviceErrors.forbidden'],
    [{ status: 502, gatewayStatus: 429 }, 'serviceErrors.rateLimit'],
    [{ status: 409, code: 'task_route_changed' }, 'serviceErrors.receiptRoute'],
    [{ status: 503, code: 'authentication_unavailable', error: 'Authentication service is temporarily unavailable. Please retry.' }, 'serviceErrors.authUnavailable'],
    ['{"error":"authentication_unavailable","message":"Authentication service is temporarily unavailable. Please retry."}', 'serviceErrors.authUnavailable'],
    ['{"error":{"message":"Invalid API key"}}', 'serviceErrors.unauthorized'],
    ['10k pool upstream unavailable', 'serviceErrors.busy'],
    ['05逐镜观察被上游拒绝（HTTP 429）', 'serviceErrors.storyboardChannelRateLimit'],
    ['分镜模型渠道额度不足（HTTP 429）', 'serviceErrors.storyboardChannelQuota'],
    [new TypeError('Failed to fetch'), 'serviceErrors.network'],
  ])('recognizes structured and legacy errors %#', (error, key) => {
    expect(describeServiceError(error).key).toBe(key);
  });

  it('renders one saved failure in each active locale without exposing the provider payload', async () => {
    const response = { status: 503, error: '上游返回的非标准诊断' };
    const resolved = describeServiceError(response);
    expect(resolved).toEqual({ key: 'serviceErrors.unavailable', params: { status: 503 }, status: 503 });
    for (const { id } of SUPPORTED_LOCALES) {
      await useI18nStore.getState().setLocale(id);
      expect(formatServiceError(response)).toBe(translate(id, resolved.key, resolved.params));
      expect(formatServiceError(response)).not.toContain(response.error);
    }
  });
});
afterEach(() => vi.unstubAllGlobals());

describe('i18n language packages', () => {
  it('supports four specific locales', () => {
    const localeIds = SUPPORTED_LOCALES.map((l) => l.id);
    expect(localeIds).toEqual(['zh-CN', 'en-US', 'ja-JP', 'ko-KR']);
  });

  it.each(SUPPORTED_LOCALES)('matches the Chinese dictionary and its placeholders in $id', ({ id }) => {
    const source = new Map(messageEntries(dictionaries.get('zh-CN')!));
    const entries = new Map(messageEntries(dictionaries.get(id)!));
    expect([...entries.keys()].sort()).toEqual([...source.keys()].sort());
    const invalid = [...entries].filter(([key, message]) =>
      !message.trim() || placeholders(message).join() !== placeholders(source.get(key) ?? '').join());
    expect(invalid).toEqual([]);
  });

  it('translates nested paths correctly for different locales', () => {
    expect(translate('zh-CN', 'settings.title')).toBe('语言');
    expect(translate('en-US', 'settings.title')).toBe('Language');
    expect(translate('ja-JP', 'settings.title')).toBe('言語');
    expect(translate('ko-KR', 'settings.title')).toBe('언어');

    expect(translate('zh-CN', 'sidebar.create')).toBe('创作');
    expect(translate('en-US', 'sidebar.create')).toBe('Create');
    expect(translate('ja-JP', 'sidebar.create')).toBe('作成');
    expect(translate('ko-KR', 'sidebar.create')).toBe('창작');
  });

  it('translates historical image edit titles while preserving user text', async () => {
    const imageEdit = { taskType: 'smart_edit', title: '图片编辑：暖色 $&' };
    const legacyOutpaint = { title: '图片扩图', sourceImageUrl: '/storage/local/image.png' };
    const customTitle = { title: '图片扩图' };
    expect(localizeImageEditTitle(imageEdit, t)).toBe('图片编辑：暖色 $&');
    await useI18nStore.getState().setLocale('en-US');
    expect(localizeImageEditTitle(imageEdit, t)).toBe('Image edit: 暖色 $&');
    expect(localizeImageEditTitle(legacyOutpaint, t)).toBe('Image expansion');
    expect(localizeImageEditTitle(customTitle, t)).toBe(customTitle.title);
  });

  it('updates store locale and persists to localStorage', async () => {
    const { setLocale } = useI18nStore.getState();
    await setLocale('ja-JP');

    expect(useI18nStore.getState().locale).toBe('ja-JP');
    expect(storage.get(LOCALE_STORAGE_KEY)).toBe('ja-JP');
    expect(document.documentElement.lang).toBe('ja-JP');
    expect(t('settings.title')).toBe('言語');

    await setLocale('ko-KR');
    expect(useI18nStore.getState().locale).toBe('ko-KR');
    expect(storage.get(LOCALE_STORAGE_KEY)).toBe('ko-KR');
    expect(t('settings.title')).toBe('언어');
  });

  it('returns the path for unknown messages', () => {
    expect(translate('en-US', 'nonexistent.key')).toBe('nonexistent.key');
  });

  it('inserts custom names literally without interpreting replacement patterns or nested placeholders', () => {
    expect(translate('en-US', 'sidebar.history.more', { title: '$& {count}', count: 3 }))
      .toBe('More actions for $& {count}');
  });
});


describe('language loading and selection', () => {
  afterEach(() => {
    vi.doUnmock('./locales/en-US');
    vi.doUnmock('./locales/ja-JP');
    vi.resetModules();
  });

  it('loads only the saved language before applying it to the document', async () => {
    vi.resetModules();
    const english = vi.fn(async () => ({ enUS: await loadLocale('en-US') }));
    const japanese = vi.fn(async () => ({ jaJP: await loadLocale('ja-JP') }));
    vi.doMock('./locales/en-US', english);
    vi.doMock('./locales/ja-JP', japanese);
    storage.set(LOCALE_STORAGE_KEY, 'en-US');
    const runtime = await import('./index');
    expect(english).not.toHaveBeenCalled();
    await runtime.initializeI18n();
    expect(english).toHaveBeenCalledTimes(1);
    expect(japanese).not.toHaveBeenCalled();
    expect(runtime.t('settings.title')).toBe('Language');
    expect(document.documentElement.lang).toBe('en-US');
  });

  it('keeps the latest selection when language downloads finish out of order', async () => {
    vi.resetModules();
    let finishEnglish!: (value: { enUS: Awaited<ReturnType<typeof loadLocale>> }) => void;
    vi.doMock('./locales/en-US', () => new Promise(resolve => { finishEnglish = resolve; }));
    const runtime = await import('./index');
    const earlier = runtime.useI18nStore.getState().setLocale('en-US');
    await vi.waitFor(() => expect(finishEnglish).toBeTypeOf('function'));
    await runtime.useI18nStore.getState().setLocale('ja-JP');
    finishEnglish({ enUS: await loadLocale('en-US') });
    await earlier;
    expect(runtime.useI18nStore.getState().locale).toBe('ja-JP');
    expect(storage.get(LOCALE_STORAGE_KEY)).toBe('ja-JP');
    expect(document.documentElement.lang).toBe('ja-JP');
    expect(runtime.t('settings.title')).toBe('言語');
  });

  it('preserves the saved preference and a usable fallback when a download fails', async () => {
    vi.resetModules();
    vi.doMock('./locales/en-US', () => { throw new Error('offline'); });
    storage.set(LOCALE_STORAGE_KEY, 'en-US');
    const runtime = await import('./index');
    await runtime.initializeI18n();
    expect(runtime.useI18nStore.getState()).toMatchObject({ locale: 'zh-CN', loadingLocale: null, localeLoadFailed: true });
    expect(storage.get(LOCALE_STORAGE_KEY)).toBe('en-US');
    expect(runtime.t('settings.title')).toBe('语言');
    await runtime.useI18nStore.getState().setLocale('zh-CN');
    expect(runtime.useI18nStore.getState().localeLoadFailed).toBe(false);
  });
});
