import { useEffect, useRef, useState } from 'react';
import { apiFetch } from '@client/shared/api/apiClient';
import { t, useI18n, type Translator } from '@client/shared/i18n';
import { describeServiceError, formatServiceError, LocalizedServiceError } from '@client/shared/i18n/serviceError';
import { storageConfigError, type StorageDraft } from '../model/storageValidation';

interface MigrationProgress { total: number; migrated: number; failed: number; }
interface MigrationPage extends MigrationProgress { hasMore: boolean; nextCursor?: string; }

async function migrateStoragePages(
  request: (cursor?: string) => Promise<MigrationPage>,
  onProgress: (progress: MigrationProgress) => void,
  shouldStop: () => boolean,
): Promise<MigrationProgress & { stopped: boolean }> {
  const progress: MigrationProgress = { total: 0, migrated: 0, failed: 0 };
  const cursors = new Set<string>();
  let cursor: string | undefined;
  while (!shouldStop()) {
    const page = await request(cursor);
    for (const field of ['total', 'migrated', 'failed'] as const) {
      if (!Number.isSafeInteger(page[field]) || page[field] < 0) throw new LocalizedServiceError({ key: 'serviceSettings.migrationResponse' });
    }
    if (page.migrated + page.failed > page.total || typeof page.hasMore !== 'boolean') {
      throw new LocalizedServiceError({ key: 'serviceSettings.migrationResponse' });
    }
    progress.total += page.total;
    progress.migrated += page.migrated;
    progress.failed += page.failed;
    onProgress({ ...progress });
    if (!page.hasMore) return { ...progress, stopped: false };
    if (!page.nextCursor || cursors.has(page.nextCursor)) throw new LocalizedServiceError({ key: 'serviceSettings.migrationCursor' });
    cursor = page.nextCursor;
    cursors.add(cursor);
  }
  return { ...progress, stopped: true };
}

interface Props {
  config: StorageDraft;
  enabled: boolean;
  setIsMigratingStorage: (value: boolean) => void;
  showToast: (message: string) => void;
}

export function useStorageMigration({ config, enabled, setIsMigratingStorage, showToast }: Props) {
  const operation = useRef<AbortController | null>(null);
  const mounted = useRef(false);
  const stopRequested = useRef(false);
  const [progress, setProgress] = useState<MigrationProgress | null>(null);
  const { t: translate } = useI18n();
  const [status, setStatus] = useState<(t: Translator) => string>();
  const configSignature = JSON.stringify(config);
  useEffect(() => { setStatus(undefined); setProgress(null); }, [configSignature]);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      operation.current?.abort();
      setIsMigratingStorage(false);
    };
  }, [setIsMigratingStorage]);

  const start = () => {
    if (operation.current) return null;
    const controller = new AbortController();
    operation.current = controller;
    stopRequested.current = false;
    setStatus(undefined);
    return controller;
  };

  const post = async (path: string, controller: AbortController, cursor?: string) => {
    const response = await apiFetch(path, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, signal: controller.signal,
      body: JSON.stringify({ config: { ...config, enabled: true, persistResults: true }, limit: 100, cursor }),
    });
    const data = await response.json();
    if (!response.ok || data.success !== true) throw new LocalizedServiceError(describeServiceError({ ...data, status: response.status }));
    if (controller.signal.aborted) throw new DOMException('操作已取消', 'AbortError');
    return data;
  };

  const migrate = async () => {
    if (!enabled) { showToast(t('serviceSettings.migrationDisabled')); return; }
    if (operation.current) return;
    const error = storageConfigError(config);
    if (error) { setStatus(() => () => storageConfigError(config)); showToast(error); return; }
    if (!window.confirm(t('serviceSettings.migrationConfirm'))) return;
    const controller = start();
    if (!controller) return;
    setIsMigratingStorage(true);
    setProgress({ total: 0, migrated: 0, failed: 0 });
    let completed: MigrationProgress = { total: 0, migrated: 0, failed: 0 };
    try {
      const result = await migrateStoragePages(
        (cursor) => post('/api/assets/storage/migrate', controller, cursor),
        (value) => { completed = value; if (mounted.current) setProgress(value); },
        () => stopRequested.current || controller.signal.aborted,
      );
      if (mounted.current) {
        const render = (t: Translator) => [
          t(result.stopped ? 'serviceSettings.migrationStopped' : 'serviceSettings.migrationDone'),
          t('serviceSettings.migrationCounts', { total: result.total, migrated: result.migrated, failed: result.failed }),
          result.failed ? t('serviceSettings.migrationRetry') : '',
        ].filter(Boolean).join(' · ');
        setStatus(() => render);
        showToast(render(t));
      }
    } catch (error) {
      if (mounted.current) {
        const render = (t: Translator) => [
          t('serviceSettings.migrationFailed'), t('serviceSettings.migrationCounts', { ...completed }),
          formatServiceError(error, t),
        ].join(' · ');
        setStatus(() => render);
        showToast(render(t));
      }
    } finally {
      operation.current = null;
      if (mounted.current) setIsMigratingStorage(false);
    }
  };

  return { migrate, progress, status: status?.(translate) || '', stop: () => {
    stopRequested.current = true;
    setStatus(() => (t: Translator) => t('serviceSettings.migrationStopping'));
  } };
}
