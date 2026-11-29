import { browserStorage } from '@client/shared/config/runtime';

const PENDING_SETTINGS_SECTION_KEY = 'beike.settings.pendingSection';

let memoryPendingSection: string | null = null;

function queueStorageSection(section: string): void {
  memoryPendingSection = section;
  try {
    browserStorage()?.setItem(PENDING_SETTINGS_SECTION_KEY, section);
  } catch {
    /* 打开设置时仍回落到默认分区 */
  }
}

function peekStorageSection(): string | null {
  try {
    const stored = browserStorage()?.getItem(PENDING_SETTINGS_SECTION_KEY);
    if (stored) return stored;
  } catch {
    return memoryPendingSection;
  }
  return memoryPendingSection;
}

export function clearQueuedSettingsSection(): void {
  memoryPendingSection = null;
  try {
    browserStorage()?.removeItem(PENDING_SETTINGS_SECTION_KEY);
  } catch {
    /* 分区提示只影响下一次打开 */
  }
}

export type SettingsNavSection =
  | 'api'
  | 'chat'
  | 'image'
  | 'video'
  | 'voice'
  | 'storage'
  | 'language';

export const SETTINGS_NAV_ITEMS: readonly SettingsNavSection[] = [
  'api',
  'chat',
  'image',
  'video',
  'voice',
  'storage',
  'language',
];

export function queueSettingsSection(section: SettingsNavSection | string) {
  queueStorageSection(section);
}

export function peekQueuedSettingsSection(): SettingsNavSection | null {
  const value = peekStorageSection();
  if (value && SETTINGS_NAV_ITEMS.includes(value as SettingsNavSection)) return value as SettingsNavSection;
  return null;
}
