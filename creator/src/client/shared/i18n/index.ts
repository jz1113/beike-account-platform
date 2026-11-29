import { useCallback } from 'react';
import { create } from 'zustand';
import { SUPPORTED_LOCALES, type SupportedLocale, type TranslationParams, type TranslationSchema, type Translator } from './types';
import { zhCN } from './locales/zh-CN';

export * from './types';

export const LOCALE_STORAGE_KEY = 'beike.locale';

const translations: Partial<Record<SupportedLocale, TranslationSchema>> = {
  'zh-CN': zhCN,
};
const localeLoaders = {
  'en-US': () => import('./locales/en-US').then(module => module.enUS),
  'ja-JP': () => import('./locales/ja-JP').then(module => module.jaJP),
  'ko-KR': () => import('./locales/ko-KR').then(module => module.koKR),
};
const pendingLoads = new Map<SupportedLocale, Promise<TranslationSchema>>();

/** Synchronous consumers use the active loaded dictionary, with Chinese as fallback. */
export function getTranslations(locale: SupportedLocale): TranslationSchema {
  return translations[locale] ?? zhCN;
}

export async function loadLocale(locale: SupportedLocale): Promise<TranslationSchema> {
  const loaded = translations[locale];
  if (loaded) return loaded;
  if (locale === 'zh-CN') return zhCN;
  let pending = pendingLoads.get(locale);
  if (!pending) {
    pending = localeLoaders[locale]().then(dictionary => {
      translations[locale] = dictionary;
      return dictionary;
    }).finally(() => pendingLoads.delete(locale));
    pendingLoads.set(locale, pending);
  }
  return pending;
}

function getStorage(): Storage | null {
  if (typeof window !== 'undefined' && window.localStorage) {
    return window.localStorage;
  }
  if (typeof localStorage !== 'undefined') {
    return localStorage;
  }
  return null;
}

function readStoredLocale(): SupportedLocale {
  try {
    const storage = getStorage();
    const stored = storage?.getItem(LOCALE_STORAGE_KEY);
    if (SUPPORTED_LOCALES.some(locale => locale.id === stored)) {
      return stored as SupportedLocale;
    }
  } catch {}
  return 'zh-CN';
}

function applyDocumentLang(locale: SupportedLocale) {
  if (typeof document !== 'undefined') {
    document.documentElement.lang = locale;
    document.title = translate(locale, 'app.brand');
  }
}

interface I18nState {
  locale: SupportedLocale;
  loadingLocale: SupportedLocale | null;
  localeLoadFailed: boolean;
  setLocale: (locale: SupportedLocale) => Promise<void>;
}

export const useI18nStore = create<I18nState>((set) => {
  let selection = 0;
  return {
    locale: 'zh-CN',
    loadingLocale: null,
    localeLoadFailed: false,
    setLocale: async (locale: SupportedLocale) => {
      const request = ++selection;
      set({ loadingLocale: locale, localeLoadFailed: false });
      try {
        await loadLocale(locale);
      } catch {
        if (request === selection) set({ loadingLocale: null, localeLoadFailed: true });
        return;
      }
      // A slower earlier download must never overwrite the user's latest selection.
      if (request !== selection) return;
      try {
        const storage = getStorage();
        storage?.setItem(LOCALE_STORAGE_KEY, locale);
      } catch {}
      applyDocumentLang(locale);
      set({ locale, loadingLocale: null, localeLoadFailed: false });
    },
  };
});

/** Load the saved language before first render; failure keeps a usable Chinese UI. */
export async function initializeI18n(): Promise<void> {
  applyDocumentLang('zh-CN');
  await useI18nStore.getState().setLocale(readStoredLocale());
}

function findMessage(dictionary: TranslationSchema | undefined, keys: string[]): string | undefined {
  let value: unknown = dictionary;
  for (const key of keys) {
    if (!value || typeof value !== 'object' || !Object.hasOwn(value, key)) return undefined;
    value = (value as Record<string, unknown>)[key];
  }
  return typeof value === 'string' ? value : undefined;
}

export function translate(locale: SupportedLocale, path: string, params?: TranslationParams): string {
  const keys = path.split('.');
  const message = findMessage(translations[locale], keys) ?? findMessage(zhCN, keys) ?? path;
  if (!params) return message;
  return message.replace(/\{(\w+)\}/g, (placeholder, key: string) =>
    Object.hasOwn(params, key) ? String(params[key]) : placeholder);
}

/** Resolve historical camera labels at display time. Saved prompts still use their original labels. */
export function localizeCameraAngle(value: string, translateMessage: Translator): string {
  const presets = zhCN.resultTools.angle.presets;
  const match = (Object.keys(presets) as Array<keyof typeof presets>).find(id => presets[id] === value);
  if (match) return translateMessage(`resultTools.angle.presets.${match}`);
  return value === zhCN.resultTools.angle.custom ? translateMessage('resultTools.angle.custom') : value;
}

/** Translate the app's generated result titles while preserving user-supplied text and stored history. */
export function localizeImageEditTitle(
  task: { title?: string; taskType?: string; sourceImageUrl?: string } | undefined,
  t: Translator,
): string | undefined {
  if (!task?.title) return task?.title;
  const { title } = task;
  if (task.taskType === 'smart_edit' && title.startsWith('图片编辑：')) {
    return t('resultTools.editTitle.smart', { description: title.slice('图片编辑：'.length) });
  }
  if (task.taskType === 'multi_angle' && title.startsWith('多角度：')) {
    return t('resultTools.editTitle.angle', { angle: localizeCameraAngle(title.slice('多角度：'.length), t) });
  }
  if (title === '图片扩图' && (task.taskType === 'outpaint' || (!task.taskType && task.sourceImageUrl))) {
    return t('resultTools.editTitle.outpaint');
  }
  return title;
}

export function useI18n() {
  const locale = useI18nStore((s) => s.locale);
  const setLocale = useI18nStore((s) => s.setLocale);
  const loadingLocale = useI18nStore((s) => s.loadingLocale);
  const localeLoadFailed = useI18nStore((s) => s.localeLoadFailed);

  const t = useCallback<Translator>(
    (path, params) => translate(locale, path, params),
    [locale]
  );

  return {
    locale,
    setLocale,
    loadingLocale,
    localeLoadFailed,
    t,
    locales: SUPPORTED_LOCALES,
  };
}

/**
 * 非 Hook 环境下获取当前 locale
 */
export function getCurrentLocale(): SupportedLocale {
  return useI18nStore.getState().locale;
}

/**
 * 非 Hook 环境下直接翻译
 */
export const t: Translator = (path, params) => translate(getCurrentLocale(), path, params);
