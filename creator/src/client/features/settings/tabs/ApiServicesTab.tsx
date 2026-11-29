import { loadStoredProviders } from '@client/features/settings/api/providerPreferences';
import { SERVICE_STATUS_COLORS, apiProviderDisplayName, resolveServiceStatus, type ConnectionTestRecord } from '@client/features/settings/model/apiProviders';
import { waitForCredentialSaves } from '@client/shared/api/persistCredentials';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import { useI18n,type SupportedLocale,type Translator } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import { Plus } from 'lucide-react';
import { useEffect,useRef,useState } from 'react';
import { PlatformRelayKeyCard } from '../components/models/PlatformRelayKeyCard';
import { AddProviderModal } from '../components/providers/AddProviderModal';
import { ProviderBrandAvatar } from '../components/providers/ProviderBrandControls';
import { SettingsActions,SettingsConnectionContext,SettingsField,SettingsSecretField,SettingsServiceHeader } from '../components/SettingsControls';
import { ApiServicesStoragePanel } from '../components/storage/ApiServicesStoragePanel';
import { useApiProviders } from '../hooks/useApiProviders';
import type { useCustomModels } from '../hooks/useCustomModels';
import type { useSettingsConfig } from '../hooks/useSettingsConfig';
import {
hasModalityGlobalConfigManualOverride,
loadStoredModalityGlobalConfig,
} from "../application/modalityModelStorage";
import type { ModelChannel } from "../application/modelManagement";
import {
canonicalProviderId,
loadSavedProviderCredentialSnapshots,
} from "../application/providerCredentialSync";
import { ApiProvidersNavList } from "./ApiProvidersNavList";
import { ApiProviderDetailPanel } from "./ApiProviderDetailPanel";

interface ApiServicesTabProps {
  config: ReturnType<typeof useSettingsConfig>;
  models: ReturnType<typeof useCustomModels>;
  group: 'all' | 'storage';
  selectedServiceId: string;
  setSelectedServiceId: (id: string) => void;
  serviceSearch: string;
  setServiceSearch: (value: string) => void;
  onAddModel: (channel: ModelChannel) => void;
  showToast: (message: string) => void;
}

interface ServiceStatusConfig {
  apiKey: string;
  baseUrl: string;
  isTesting: boolean;
  openAIApiKey: string;
  openAIBaseUrl: string;
  openAIEnabled: boolean;
  isTestingOpenAI: boolean;
  deepSeekApiKey: string;
  isTestingDeepSeek: boolean;
  wanbangKey: string;
  wanbangSecret: string;
  isTestingWanbang: boolean;
  storageEndpoint: string;
  storageProvider: string;
  storageAccountId: string;
  storageAccessKeyId: string;
  storageSecretAccessKey: string;
  storageBucketName: string;
  storagePublicDomain: string;
  storageEnabled: boolean;
  isTestingStorage: boolean;
  connectionResults: Record<string, ConnectionTestRecord | undefined>;
}

function serviceStatuses(config: ServiceStatusConfig, translate: Translator, locale: SupportedLocale) {
  const c = config;
  const storageConfigured = c.storageProvider === 'qiniu'
    ? Boolean(c.storageBucketName.trim() && c.storagePublicDomain.trim() && c.storageAccessKeyId.trim() && c.storageSecretAccessKey.trim())
    : Boolean(c.storageEndpoint.trim() && c.storageBucketName.trim() && c.storageAccessKeyId.trim() && c.storageSecretAccessKey.trim());
  return Object.fromEntries([
    ['comfly_gateway', Boolean(c.apiKey.trim() && c.baseUrl.trim()), true, c.isTesting],
    ['openai_official', Boolean(c.openAIApiKey.trim() && c.openAIBaseUrl.trim()), c.openAIEnabled, c.isTestingOpenAI],
    ['deepseek_official', Boolean(c.deepSeekApiKey.trim()), true, c.isTestingDeepSeek],
    ['wanbang_ecommerce', Boolean(c.wanbangKey.trim() && c.wanbangSecret.trim()), true, c.isTestingWanbang],
    ['cloud_storage', storageConfigured, c.storageEnabled, c.isTestingStorage],
  ].map(([id, configured, enabled, testing]) => [String(id), resolveServiceStatus(Boolean(configured), Boolean(enabled), Boolean(testing), c.connectionResults[String(id)], translate, locale)]));
}

interface ApiServicesWanbangPanelProps {
  wanbangKey: string;
  setWanbangKey: (v: string) => void;
  wanbangSecret: string;
  setWanbangSecret: (v: string) => void;
  isWanbangEnabled: boolean;
  setIsWanbangEnabled: (v: boolean) => void;
  handleSaveWanbangConfig: () => void;
  handleTestWanbang: () => void;
  isTestingWanbang: boolean;
}

function ApiServicesWanbangPanel({
  wanbangKey,
  setWanbangKey,
  wanbangSecret,
  setWanbangSecret,
  handleSaveWanbangConfig,
  handleTestWanbang,
  isTestingWanbang,
}: ApiServicesWanbangPanelProps) {
  const { t } = useI18n();
  const name = t('serviceSettings.wanbang');
  return <div className="settings-service-form">
    <SettingsServiceHeader icon={<ProviderBrandAvatar provider={{ id: 'wanbang_ecommerce', name }} size="lg" />} title={name} description={t('serviceSettings.wanbangHint')} links={[{ label: t('serviceSettings.credentials'), href: 'https://open.onebound.cn' }]} actions={<SettingsActions onTest={handleTestWanbang} onSave={handleSaveWanbangConfig} testing={isTestingWanbang} testDisabled={!wanbangKey.trim() || !wanbangSecret.trim()} />} />
    <div className="settings-fields-grid">
      <SettingsField id="wanbangKey" label="API Key" value={wanbangKey} onChange={event => { setWanbangKey(event.target.value); }} placeholder={t('serviceSettings.apiKey')} />
      <SettingsSecretField id="wanbangSecret" label="API Secret" value={wanbangSecret} onChange={event => { setWanbangSecret(event.target.value); }} placeholder={t('serviceSettings.apiSecret')} />
    </div>
  </div>;
}

function initialProviderCredentialSnapshots(): Record<string, { baseUrl: string; apiKey: string }> {
  const remembered = loadSavedProviderCredentialSnapshots();
  return Object.fromEntries(loadStoredProviders().map(provider => [provider.id, remembered[provider.id] || {
    baseUrl: provider.baseUrl,
    apiKey: provider.apiKey,
  }]));
}

export default function ApiServicesTab({
  config: c,
  models: m,
  group,
  selectedServiceId,
  setSelectedServiceId,
  serviceSearch,
  setServiceSearch,
  showToast,
  onAddModel,
}: ApiServicesTabProps) {
  const { t, locale } = useI18n();
  const [isAddModalOpen, setIsAddModalOpen] = useState(false);
  const [isSavingProvider, setIsSavingProvider] = useState(false);
  const savedProviderCredentialsRef = useRef<Record<string, { baseUrl: string; apiKey: string }>>(initialProviderCredentialSnapshots());

  const {
    providers,
    selectedProviderId,
    setSelectedProviderId,
    currentProvider,
    updateCurrentProvider,
    addProvider,
    removeProvider,
    testProvider,
    isTesting,
    testResults,
    saveProvider,
  } = useApiProviders({
    isOpen: true,
    showToast,
    onProviderRemoved: () => m.reloadStoredModels(),
  });

  const { authenticated, user, quota, enterpriseMode } = useAuthSession();
  // 独立创作使用当前浏览器的个人扩展凭据，企业托管扩展由管理员维护。
  const canConfigureExtensions = authenticated && (!enterpriseMode || user?.role === 'admin');

  // 如果 selectedServiceId 是统一算力/集成服务（platform_relay、wanbang），或独立存储页的 cloud_storage
  const isPlatformRelay = selectedServiceId === 'platform_relay' && group !== 'storage';
  const isIntegrationService = isPlatformRelay || selectedServiceId === 'wanbang_ecommerce' || (group === 'storage' && selectedServiceId === 'cloud_storage');

  useEffect(() => {
    if (group !== 'storage' && selectedServiceId === 'cloud_storage') {
      const fallbackId = 'platform_relay';
      setSelectedServiceId(fallbackId);
    }
  }, [group, selectedServiceId, setSelectedServiceId]);

  const handleSelectNav = (id: string) => {
    setIsAddModalOpen(false);
    if (id === 'platform_relay' || id === 'wanbang_ecommerce') {
      setSelectedServiceId(id);
    } else {
      setSelectedServiceId(id);
      setSelectedProviderId(id);
    }
  };

  const handleSaveCurrentProviderConfig = async (): Promise<boolean> => {
    if (!currentProvider || !c.configLoaded) return false;
    setIsSavingProvider(true);
    try {
      await waitForCredentialSaves();
      const currentCredentials = {
        baseUrl: currentProvider.baseUrl.trim(),
        apiKey: currentProvider.apiKey.trim(),
      };
      const canonicalId = canonicalProviderId(currentProvider.id);
      const previousCredentials = canonicalId === 'comfly_gateway'
        ? { baseUrl: c.gatewaySavedConfig?.baseUrl ?? c.baseUrl, apiKey: c.gatewaySavedConfig?.apiKey ?? c.apiKey }
        : canonicalId === 'openai_official'
          ? { baseUrl: c.openAIBaseUrl, apiKey: c.openAIApiKey }
          : canonicalId === 'deepseek_official'
            ? { baseUrl: 'https://api.deepseek.com', apiKey: c.deepSeekApiKey }
            : savedProviderCredentialsRef.current[currentProvider.id] || { baseUrl: '', apiKey: '' };
      const legacyGlobalConfig = loadStoredModalityGlobalConfig();
      const migrationPreviousCredentials = canonicalId === 'comfly_gateway'
        && !hasModalityGlobalConfigManualOverride()
        && (legacyGlobalConfig.apiKey.trim() !== currentCredentials.apiKey
          || legacyGlobalConfig.baseUrl.trim().replace(/\/+$/, '').toLowerCase()
            !== currentCredentials.baseUrl.replace(/\/+$/, '').toLowerCase())
        ? { baseUrl: legacyGlobalConfig.baseUrl, apiKey: legacyGlobalConfig.apiKey }
        : previousCredentials;
      const result = saveProvider(currentProvider, migrationPreviousCredentials, {
        openAI: { enabled: c.openAIEnabled, allowInsecureHttp: c.openAIAllowInsecureHttp },
      });
      savedProviderCredentialsRef.current[currentProvider.id] = currentCredentials;
      m.reloadStoredModels();
      c.reloadConfig();
      showToast(result.updated > 0
        ? t('serviceSettings.providerSynced', { name: apiProviderDisplayName(currentProvider, t), count: result.updated })
        : t('serviceSettings.providerSaved', { name: apiProviderDisplayName(currentProvider, t) }));
      return true;
    } catch (error) {
      showToast(formatServiceError(error, undefined, 'serviceErrors.saveConfig'));
      return false;
    } finally {
      setIsSavingProvider(false);
    }
  };

  // 针对集成服务（万邦、存储）的状态
  const statuses = serviceStatuses(c, t, locale);
  const status = statuses[selectedServiceId] || resolveServiceStatus(false, true, false, undefined, t, locale);
  const fillDetailsPane = !isAddModalOpen && (isPlatformRelay || (Boolean(currentProvider) && !isIntegrationService));

  return (
    <>
      {group !== 'storage' && (
        <ApiProvidersNavList
          providers={providers}
          selectedId={isIntegrationService ? selectedServiceId : (currentProvider?.id || selectedProviderId)}
          isAdding={isAddModalOpen}
          showExtensions={canConfigureExtensions}
          onSelect={handleSelectNav}
          onOpenAddModal={() => setIsAddModalOpen(true)}
          searchQuery={serviceSearch}
          onSearchChange={setServiceSearch}
          testResults={testResults}
          platformStatus={{
            authenticated,
            hasKey: Boolean(quota?.hasActiveKey),
            pointsAvailable: quota?.pointsAvailable ?? 0,
          }}
        />
      )}

      <div className={`settings-page-scroll flex-1 min-w-0 overflow-y-auto${fillDetailsPane ? ' settings-provider-scroll' : ''}`}>
        <div className={`settings-page-content w-full ${fillDetailsPane ? 'flex min-h-full flex-col gap-3' : 'space-y-4 p-4 lg:p-6'}`}>
          {group !== 'storage' && (
            <div className="flex items-center gap-2 @[840px]/settings-modal:hidden">
              <select
                aria-label={t('settings.api.providersList')}
                value={isIntegrationService ? selectedServiceId : (currentProvider?.id || selectedProviderId)}
                onChange={e => handleSelectNav(e.target.value)}
                className="flex-1 min-w-0 h-9 rounded-xl border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1a1d22] px-3 text-xs text-slate-800 dark:text-[var(--settings-text)] outline-none focus:border-indigo-500"
              >
                <option value="platform_relay" className="dark:bg-[#1a1c20]">
                  贝壳后台算力 API（统一中转）
                </option>
                {providers.map(p => (
                  <option key={p.id} value={p.id} className="dark:bg-[#1a1c20]">
                    {apiProviderDisplayName(p, t)}
                  </option>
                ))}
                {canConfigureExtensions && (
                  <option value="wanbang_ecommerce" className="dark:bg-[#1a1c20]">
                    {t('serviceSettings.wanbang')}
                  </option>
                )}
              </select>
              <button
                type="button"
                onClick={() => setIsAddModalOpen(true)}
                aria-label={t('settings.api.addProvider')}
                className="h-9 px-3 rounded-xl border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1a1d22] text-xs font-medium text-slate-700 dark:text-slate-200 inline-flex items-center gap-1.5 shrink-0"
              >
                <Plus className="w-3.5 h-3.5" />
                {t('settings.api.addProvider')}
              </button>
            </div>
          )}

          {/* 新建自定义服务商（右侧内联展开，替代模态遮罩） */}
          {isAddModalOpen && group !== 'storage' ? (
            <AddProviderModal
              isOpen={isAddModalOpen}
              onClose={() => setIsAddModalOpen(false)}
              onAdd={next => {
                const added = addProvider(next);
                if (added) {
                  setSelectedServiceId(added);
                  setIsAddModalOpen(false);
                }
                return added;
              }}
            />
          ) : isPlatformRelay ? (
            <PlatformRelayKeyCard showToast={showToast} />
          ) : isIntegrationService ? (
            /* 集成服务视图（万邦、云端存储） */
            <form
              className={selectedServiceId === 'cloud_storage' ? 'w-full' : 'settings-config-card'}
              autoComplete="off"
              onSubmit={e => e.preventDefault()}
            >
              <SettingsConnectionContext.Provider
                value={
                  <span
                    role="status"
                    title={status.detail}
                    className={`settings-connection-status inline-flex items-center gap-1.5 text-xs font-medium ${SERVICE_STATUS_COLORS[status.state]}`}
                  >
                    <span className="h-1.5 w-1.5 rounded-full bg-current" />
                    {t(status.state === 'disabled' ? 'common.disabled' : `settings.status.${status.state}`)}
                  </span>
                }
              >
                {selectedServiceId === 'wanbang_ecommerce' && <ApiServicesWanbangPanel {...c} />}
                {selectedServiceId === 'cloud_storage' && <ApiServicesStoragePanel {...c} showToast={showToast} />}
              </SettingsConnectionContext.Provider>
            </form>
          ) : currentProvider ? (
            /* 现代服务商配置主视图 */
            <ApiProviderDetailPanel
              provider={currentProvider}
              onUpdateProvider={updateCurrentProvider}
              onSaveProvider={handleSaveCurrentProviderConfig}
              onRemoveProvider={removeProvider}
              onTestProvider={() => void testProvider(currentProvider.id)}
              isTesting={isTesting}
              isSaving={isSavingProvider || !c.configLoaded}
              testOutcome={testResults[currentProvider.id]}
              onAddModel={() => onAddModel(currentProvider.id)}
            />
          ) : (
            <div className="p-8 text-center text-xs text-slate-400">
              {t('settings.api.selectProvider')}
            </div>
          )}
        </div>
      </div>
    </>
  );
}
