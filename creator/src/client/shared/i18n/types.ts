import type { zhCN } from './locales/zh-CN';

export type SupportedLocale = 'zh-CN' | 'en-US' | 'ja-JP' | 'ko-KR';

export interface LocaleMeta {
  id: SupportedLocale;
  label: string;
  nativeLabel: string;
}

export const SUPPORTED_LOCALES: LocaleMeta[] = [
  { id: 'zh-CN', label: '中文', nativeLabel: '中文' },
  { id: 'en-US', label: 'English', nativeLabel: 'English' },
  { id: 'ja-JP', label: '日本語', nativeLabel: '日本語' },
  { id: 'ko-KR', label: '한국어', nativeLabel: '한국어' },
];

type Localized<T> = { [K in keyof T]: T[K] extends string ? string : Localized<T[K]> };
export type TranslationSchema = Localized<typeof zhCN>;

type MessagePaths<T> = {
  [K in keyof T & string]: T[K] extends string ? K : `${K}.${MessagePaths<T[K]>}`;
}[keyof T & string];

export type TranslationKey = MessagePaths<TranslationSchema>;
export type TranslationParams = Readonly<Record<string, string | number>>;
export type Translator = (key: TranslationKey, params?: TranslationParams) => string;
