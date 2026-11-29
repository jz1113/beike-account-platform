import type { AppView } from '@client/shared/workspace/appView';
export type { AppView } from '@client/shared/workspace/appView';

const MOUNTED_VIEWS = ['home', 'generate', 'assets', 'asset_library', 'canvas', 'settings', 'skills'] as const;

const LEGACY_VIEW: Readonly<Partial<Record<string, AppView>>> = {
  hub: 'home',
  buyer_show: 'home',
  workshop: 'home',
  headline_poster: 'home',
  keyword_review: 'home',
  ppt_generator: 'home',
  avatar: 'home',
  digital_human: 'home',
  video_sales: 'home',
  daihuo: 'home',
};

export function normalizeAppView(raw: string | null | undefined): AppView | null {
  if (!raw) return null;
  if (isAppView(raw)) return raw;
  return Object.hasOwn(LEGACY_VIEW, raw) ? LEGACY_VIEW[raw] ?? null : null;
}

export function isAppView(value: string): value is AppView {
  return (MOUNTED_VIEWS as readonly string[]).includes(value);
}

/** App listens and opens or creates the ecommerce canvas project. */
export const OPEN_ECOMMERCE_CANVAS_EVENT = 'beike:open-ecommerce-canvas';

export function requestEcommerceCanvas() {
  if (typeof window === 'undefined') return;
  window.dispatchEvent(new Event(OPEN_ECOMMERCE_CANVAS_EVENT));
}
