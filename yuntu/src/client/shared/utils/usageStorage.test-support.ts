import { USAGE_EPOCH_KEY } from './usageScope';

/** Reproduce the persisted marker an older client writes before removing old receipts. */
export function setLegacyUsageClearMarker(): void {
  localStorage.setItem(USAGE_EPOCH_KEY, crypto.randomUUID().replaceAll('-', ''));
}
