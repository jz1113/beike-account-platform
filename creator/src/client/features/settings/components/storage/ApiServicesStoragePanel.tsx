import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { useI18n } from '@client/shared/i18n';
import { useContext } from 'react';
import { Check, Loader2, RotateCcw } from 'lucide-react';
import { storageConfigError, type StorageProvider } from '../../model/storageValidation';
import { useStorageMigration } from '../../hooks/useStorageMigration';
import { SettingsConnectionContext } from '../SettingsControls';
import { StorageProviderFieldsets } from './StorageProviderFieldsets';

export interface ApiServicesStoragePanelProps {
  storageEnabled: boolean;
  setStorageEnabled: (v: boolean) => void;
  storageProvider: StorageProvider;
  setStorageProvider: (v: StorageProvider) => void;
  storageAccountId: string;
  setStorageAccountId: (v: string) => void;
  storageRegion?: string;
  setStorageRegion?: (v: string) => void;
  storageEndpoint: string;
  setStorageEndpoint: (v: string) => void;
  storageAccessKeyId: string;
  setStorageAccessKeyId: (v: string) => void;
  storageSecretAccessKey: string;
  setStorageSecretAccessKey: (v: string) => void;
  showStorageSecret: boolean;
  setShowStorageSecret: (v: boolean) => void;
  storageBucketName: string;
  setStorageBucketName: (v: string) => void;
  storagePublicDomain: string;
  setStoragePublicDomain: (v: string) => void;
  storageApiPrefix?: string;
  setStorageApiPrefix?: (v: string) => void;
  storageMaterialsPrefix?: string;
  setStorageMaterialsPrefix?: (v: string) => void;
  storageZone?: string;
  setStorageZone?: (v: string) => void;
  isTestingStorage: boolean;
  handleTestStorage: () => Promise<void>;
  isMigratingStorage: boolean;
  setIsMigratingStorage: (v: boolean) => void;
  handleSaveStorageConfig: () => void;
  showToast: (msg: string) => void;
}

const STORAGE_PROVIDERS: ReadonlyArray<{ id: StorageProvider }> = [
  { id: 'tos' },
  { id: 'oss' },
  { id: 'qiniu' },
];

export function ApiServicesStoragePanel(p: ApiServicesStoragePanelProps) {
  const { t } = useI18n();
  const statusBadge = useContext(SettingsConnectionContext);

  const config = {
    provider: p.storageProvider,
    accountId: p.storageAccountId,
    region: p.storageRegion || 'cn-beijing',
    endpoint: p.storageEndpoint,
    accessKeyId: p.storageAccessKeyId,
    secretAccessKey: p.storageSecretAccessKey,
    bucketName: p.storageBucketName,
    publicDomain: p.storagePublicDomain,
    apiPrefix: p.storageApiPrefix || 'seedance/',
    materialsPrefix: p.storageMaterialsPrefix || 'canvas-materials/',
    zone: p.storageZone || 'z2',
  };

  const migration = useStorageMigration({
    config,
    enabled: p.storageEnabled,
    setIsMigratingStorage: p.setIsMigratingStorage,
    showToast: p.showToast,
  });
  const error = storageConfigError(config);
  const hasDraftInput = Boolean(
    p.storageAccessKeyId.trim()
    || p.storageSecretAccessKey.trim()
    || p.storageBucketName.trim()
    || p.storagePublicDomain.trim()
    || ((p.storageProvider === 'oss' || p.storageProvider === 'tos') && p.storageEndpoint.trim()),
  );

  return (
    <div className="space-y-6 w-full max-w-3xl pb-4">
      {/* 全局素材上传说明与 Switch 开关 */}
      <div className="flex items-start justify-between gap-4 pb-5 border-b border-slate-200/75 dark:border-white/[0.08]">
        <div className="space-y-1.5 pr-4">
          <div className="flex flex-wrap items-center gap-2.5">
            <div className="text-[14px] font-semibold text-slate-900 dark:text-slate-100">{t('settings.storage.uploads')}</div>
            {statusBadge}
          </div>
          <p className="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
            {t('settings.storage.uploadHint')}
          </p>
        </div>
        <button
          type="button"
          role="switch"
          aria-checked={p.storageEnabled}
          aria-label={t('settings.storage.uploadSwitch')}
          disabled={p.isMigratingStorage}
          onClick={() => p.setStorageEnabled(!p.storageEnabled)}
          className={`relative mt-0.5 inline-flex h-6 w-11 shrink-0 cursor-pointer items-center rounded-full border transition-colors duration-200 focus:outline-none ${
            p.storageEnabled
              ? 'border-slate-900 bg-slate-900 dark:border-white dark:bg-white'
              : 'border-slate-300 bg-slate-200 dark:border-white/15 dark:bg-white/[0.12]'
          }`}
        >
          <span
            className={`pointer-events-none inline-block h-4 w-4 transform rounded-full shadow-sm transition duration-200 ${
              p.storageEnabled
                ? 'translate-x-5.5 bg-white dark:bg-slate-900'
                : 'translate-x-1 bg-white dark:bg-slate-300'
            }`}
          />
        </button>
      </div>

      {/* 提供商切换组 */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pt-1 pb-2">
        <div className="space-y-1">
          <div className="text-sm font-bold text-slate-900 dark:text-slate-100">{t('settings.storage.provider')}</div>
          <p className="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
            {t('settings.storage.chooseProvider')}
          </p>
        </div>
        <div className="flex items-center gap-2 shrink-0">
          {STORAGE_PROVIDERS.map((provider) => {
            const active = p.storageProvider === provider.id;
            return (
              <button
                key={provider.id}
                type="button"
                aria-pressed={active}
                onClick={() => p.setStorageProvider(provider.id)}
                className={`flex items-center gap-1.5 px-4 py-2 rounded-full text-xs sm:text-sm font-medium transition-all cursor-pointer ${
                  active
                    ? 'bg-[#18181b] text-white shadow-xs dark:bg-white dark:text-slate-900'
                    : 'bg-[#f4f4f5] text-slate-700 hover:bg-[#e4e4e7] hover:text-slate-900 dark:bg-white/[0.06] dark:text-slate-300 dark:hover:bg-white/10 dark:hover:text-white'
                }`}
              >
                {active && <Check className="h-3.5 w-3.5 stroke-[2.5]" />}
                <span>{t(`settings.storage.${provider.id}`)}</span>
              </button>
            );
          })}
        </div>
      </div>

      {/* 服务商专属底线字段表单 */}
      <fieldset disabled={p.isMigratingStorage} className="min-w-0 border-0 p-0">
        <StorageProviderFieldsets
          storageProvider={p.storageProvider}
          storageRegion={p.storageRegion}
          setStorageRegion={p.setStorageRegion}
          storageBucketName={p.storageBucketName}
          setStorageBucketName={p.setStorageBucketName}
          storageEndpoint={p.storageEndpoint}
          setStorageEndpoint={p.setStorageEndpoint}
          storageAccessKeyId={p.storageAccessKeyId}
          setStorageAccessKeyId={p.setStorageAccessKeyId}
          storageSecretAccessKey={p.storageSecretAccessKey}
          setStorageSecretAccessKey={p.setStorageSecretAccessKey}
          showStorageSecret={p.showStorageSecret}
          setShowStorageSecret={p.setShowStorageSecret}
          storagePublicDomain={p.storagePublicDomain}
          setStoragePublicDomain={p.setStoragePublicDomain}
          storageApiPrefix={p.storageApiPrefix}
          setStorageApiPrefix={p.setStorageApiPrefix}
          storageMaterialsPrefix={p.storageMaterialsPrefix}
          setStorageMaterialsPrefix={p.setStorageMaterialsPrefix}
          storageZone={p.storageZone}
          setStorageZone={p.setStorageZone}
        />
      </fieldset>

      {/* 校验错误提示 */}
      {error && hasDraftInput && (
        <ErrorNotice reason={error} />
      )}

      {/* 底部操作行：左侧测试上传，右侧保存配置 */}
      <div className="pt-4 pb-2 flex items-center justify-between border-t border-slate-100 dark:border-white/[0.08]">
        <button
          type="button"
          onClick={() => void p.handleTestStorage()}
          disabled={p.isTestingStorage || p.isMigratingStorage}
          className="inline-flex items-center gap-1.5 text-xs text-slate-500 hover:text-slate-900 dark:text-slate-400 dark:hover:text-white transition-colors cursor-pointer disabled:opacity-50"
        >
          {p.isTestingStorage ? (
            <>
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
              <span>{t('settings.storage.testing')}</span>
            </>
          ) : (
            <span>{t('settings.storage.testUpload')}</span>
          )}
        </button>

        <button
          type="button"
          onClick={p.handleSaveStorageConfig}
          disabled={p.isMigratingStorage}
          className="px-4 py-1.5 rounded-lg bg-slate-900 text-white hover:bg-slate-800 dark:bg-white dark:text-slate-900 dark:hover:bg-slate-200 text-xs font-medium transition-all shadow-xs cursor-pointer"
        >
          {t('settings.storage.saveConfig')}
        </button>
      </div>

      {/* 历史文件迁移（折叠） */}
      <details className="settings-details text-xs text-slate-500 dark:text-slate-400">
        <summary className="cursor-pointer hover:text-slate-700 dark:hover:text-slate-200 select-none">{t('settings.storage.migrateHistory')}</summary>
        <div className="settings-detail-content pt-3 space-y-2">
          <p>{t('settings.storage.migrationHint')}</p>
          {migration.progress && (
            <p role="status">
              {t('settings.storage.migrationProgress', {
                total: migration.progress.total, migrated: migration.progress.migrated, failed: migration.progress.failed,
              })}
            </p>
          )}
          {migration.status && <p role="status" className="break-words">{migration.status}</p>}
          <div className="flex flex-wrap gap-2 pt-1">
            <button
              type="button"
              disabled={p.isMigratingStorage || p.isTestingStorage || !p.storageEnabled}
              onClick={() => void migration.migrate()}
              className="settings-button-secondary w-fit text-xs px-3 py-1.5"
            >
              {p.isMigratingStorage ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <RotateCcw className="h-3.5 w-3.5" />}
              {t(p.isMigratingStorage ? 'settings.storage.migrating' : 'settings.storage.migrateFiles')}
            </button>
            {p.isMigratingStorage && (
              <button type="button" onClick={migration.stop} className="settings-button-secondary text-xs px-3 py-1.5">
                {t('settings.storage.stopMigration')}
              </button>
            )}
          </div>
        </div>
      </details>
    </div>
  );
}
