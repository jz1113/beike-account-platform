import { apiFetch } from '@client/shared/api/apiClient';
import { storageConfigError, type StorageProvider, normalizeStorageProvider, normalizeStorageUrl, QINIU_ZONES, VOLC_TOS_REGIONS } from '../model/storageValidation';
import { useState, useEffect, useRef, useCallback } from 'react';
import { persistAiGatewayConfig, persistDeepSeekConfig, persistStorageConfig, persistWanbangConfig, waitForCredentialSaves } from '@client/shared/api/persistCredentials';
import { setClientGatewayApiKey, setClientGatewayBaseUrl } from '@client/shared/api/gatewayClient';
import { t, useI18n } from '@client/shared/i18n';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { useIndependentModelProviders } from './useIndependentModelProviders';
import { useConnectionChecks, useConfigSaveState } from './useApiProviders';
import { providerTextProbe, testModelConnection, testWanbangConnection } from '../api/providerConnection';
import { credentialGet } from '@client/shared/api/credentialClient';

async function readSettingsConfig() {
  await waitForCredentialSaves();
  const read = (key: string, fallback = '') => localStorage.getItem(key) || fallback;
  const rawProvider = read('storage_provider');
  const metadata = {
    baseUrl: read('ai_base_url', 'https://ai.comfly.org'),
    isWanbangEnabled: read('wanbang_enabled') !== 'false',
    appAccessToken: read('app_access_token', 'azhuo-local-dev'),
    storageEnabled: read('storage_enabled') === 'true',
    storageProvider: normalizeStorageProvider(rawProvider),
    storageAccountId: read('storage_account_id'),
    storageRegion: read('storage_region', 'cn-beijing'),
    storageEndpoint: read('storage_endpoint'),
    storageAccessKeyId: read('storage_access_key_id'),
    storageBucketName: read('storage_bucket_name'),
    storagePublicDomain: read('storage_public_domain'),
    storageApiPrefix: read('storage_api_prefix', 'seedance/'),
    storageMaterialsPrefix: read('storage_materials_prefix', 'canvas-materials/'),
    storageZone: read('storage_zone', 'z2'),
  };
  const [apiKey, deepSeekApiKey, wanbangKey, wanbangSecret, storageSecretAccessKey] = await Promise.all([
    credentialGet('ai_api_key', true), credentialGet('deepseek_api_key', true),
    credentialGet('wanbang_api_key', true), credentialGet('wanbang_api_secret', true),
    credentialGet('storage_secret_access_key', true),
  ]);
  return { ...metadata, apiKey, deepSeekApiKey, wanbangKey, wanbangSecret, storageSecretAccessKey };
}

type SettingsConfigSnapshot = Awaited<ReturnType<typeof readSettingsConfig>>;

function settingsConfigFingerprint(config: SettingsConfigSnapshot): string {
  return JSON.stringify(Object.entries(config).filter(([key]) => key !== 'appAccessToken')
    .sort(([first], [second]) => first.localeCompare(second))
    .map(([key, value]) => [key, typeof value === 'string' ? value.trim() : value]));
}

interface UseSettingsConfigOptions {
  isOpen: boolean;
  showToast: (msg: string) => void;
}

export function useSettingsConfig({ isOpen, showToast }: UseSettingsConfigOptions) {
  const { t: translate } = useI18n();
  const [mainConfigLoaded, setConfigLoaded] = useState(false);
  const [mainConfigLoadError, setConfigLoadError] = useState<ServiceMessage>();
  const [reloadVersion, setReloadVersion] = useState(0);
  const [savedConfig, setSavedConfig] = useState<SettingsConfigSnapshot | null>(null);
  const reloadConfig = useCallback(() => setReloadVersion(version => version + 1), []);
  // Comfly API Gateway
  const [apiKey, setApiKey] = useState('');
  const [baseUrl, setBaseUrl] = useState('https://ai.comfly.org');
  const [showKey, setShowKey] = useState(false);
  const [deepSeekApiKey, setDeepSeekApiKey] = useState('');
  const [showDeepSeekKey, setShowDeepSeekKey] = useState(false);
  const independentProviders = useIndependentModelProviders(isOpen, showToast, reloadVersion);

  // 万邦 (OneBound)
  const [wanbangKey, setWanbangKey] = useState('');
  const [wanbangSecret, setWanbangSecret] = useState('');
  const [isWanbangEnabled, setIsWanbangEnabled] = useState(true);

  const [appAccessToken, setAppAccessToken] = useState('');


  // 云端永久对象存储
  const [storageEnabled, setStorageEnabled] = useState(false);
  const [storageProvider, setStorageProvider] = useState<StorageProvider>('oss');
  const [storageAccountId, setStorageAccountId] = useState('');
  const [storageRegion, setStorageRegion] = useState('cn-beijing');
  const [storageEndpoint, setStorageEndpoint] = useState('');
  const [storageAccessKeyId, setStorageAccessKeyId] = useState('');
  const [storageSecretAccessKey, setStorageSecretAccessKey] = useState('');
  const [showStorageSecret, setShowStorageSecret] = useState(false);
  const [storageBucketName, setStorageBucketName] = useState('');
  const [storagePublicDomain, setStoragePublicDomain] = useState('');
  const [storageApiPrefix, setStorageApiPrefix] = useState('seedance/');
  const [storageMaterialsPrefix, setStorageMaterialsPrefix] = useState('canvas-materials/');
  const [storageZone, setStorageZone] = useState('z2');
  const [isMigratingStorage, setIsMigratingStorage] = useState(false);

  const storageDrafts = useRef<Record<string, {
    endpoint: string; region: string; accountId: string; key: string; secret: string;
    bucket: string; domain: string; apiPrefix: string; materialsPrefix: string;
    zone: string;
  }>>({});

  const changeStorageProvider = (next: StorageProvider) => {
    if (next === storageProvider) return;
    storageDrafts.current[storageProvider] = {
      endpoint: storageEndpoint, region: storageRegion, accountId: storageAccountId, key: storageAccessKeyId,
      secret: storageSecretAccessKey, bucket: storageBucketName, domain: storagePublicDomain,
      apiPrefix: storageApiPrefix, materialsPrefix: storageMaterialsPrefix,
      zone: storageZone,
    };
    const draft = storageDrafts.current[next];
    const defaultRegion = draft?.region || 'cn-beijing';
    const defaultEndpoint = next === 'tos'
      ? (draft?.endpoint || VOLC_TOS_REGIONS.find(r => r.id === defaultRegion)?.endpoint || VOLC_TOS_REGIONS[0].endpoint)
      : (draft?.endpoint || '');
    setStorageProvider(next);
    setStorageRegion(defaultRegion);
    setStorageEndpoint(defaultEndpoint);
    setStorageAccountId(draft?.accountId || '');
    setStorageAccessKeyId(draft?.key || '');
    setStorageSecretAccessKey(draft?.secret || '');
    setStorageBucketName(draft?.bucket || '');
    setStoragePublicDomain(draft?.domain || '');
    setStorageApiPrefix(draft?.apiPrefix ?? 'seedance/');
    setStorageMaterialsPrefix(draft?.materialsPrefix ?? 'canvas-materials/');
    setStorageZone(draft?.zone || 'z2');
    setShowStorageSecret(false);
  };

  const onSaved = useCallback((snapshot: Partial<SettingsConfigSnapshot>) => {
    setSavedConfig(previous => previous ? { ...previous, ...snapshot } : previous);
  }, []);
  const saves = useConfigSaveState<SettingsConfigSnapshot>(isOpen && mainConfigLoaded, showToast, onSaved);

  useEffect(() => {
    if (!isOpen || typeof window === 'undefined') return;
    let active = true;
    setConfigLoaded(false);
    setConfigLoadError(undefined);
    setSavedConfig(null);
    void readSettingsConfig().then(config => {
      if (!active) return;
      setBaseUrl(config.baseUrl); setApiKey(config.apiKey); setDeepSeekApiKey(config.deepSeekApiKey);
      setClientGatewayApiKey(config.apiKey); setClientGatewayBaseUrl(config.baseUrl);
      setWanbangKey(config.wanbangKey); setWanbangSecret(config.wanbangSecret); setIsWanbangEnabled(config.isWanbangEnabled);
      setAppAccessToken(config.appAccessToken);
      setStorageEnabled(config.storageEnabled); setStorageProvider(config.storageProvider);
      setStorageAccountId(config.storageAccountId); setStorageRegion(config.storageRegion || 'cn-beijing');
      setStorageEndpoint(config.storageEndpoint);
      setStorageAccessKeyId(config.storageAccessKeyId); setStorageSecretAccessKey(config.storageSecretAccessKey);
      setStorageBucketName(config.storageBucketName); setStoragePublicDomain(config.storagePublicDomain);
      setStorageApiPrefix(config.storageApiPrefix || 'seedance/');
      setStorageMaterialsPrefix(config.storageMaterialsPrefix || 'canvas-materials/');
      setStorageZone(config.storageZone || 'z2');
      storageDrafts.current = {};
      setSavedConfig(config); setConfigLoaded(true);
    }).catch(error => { if (active) setConfigLoadError(describeServiceError(error, 'serviceErrors.settingsLoad')); });
    return () => { active = false; };
  }, [isOpen, reloadVersion]);

  const currentStorageDraft = {
    provider: storageProvider,
    accountId: storageAccountId.trim(),
    region: storageRegion.trim() || 'cn-beijing',
    endpoint: normalizeStorageUrl(storageEndpoint),
    accessKeyId: storageAccessKeyId.trim(),
    secretAccessKey: storageSecretAccessKey.trim(),
    bucketName: storageBucketName.trim(),
    publicDomain: storagePublicDomain.trim(),
    apiPrefix: storageApiPrefix.trim(),
    materialsPrefix: storageMaterialsPrefix.trim(),
    zone: storageZone.trim(),
  };

  const connectionChecks = useConnectionChecks({
    cloud_storage: [
      storageEnabled, storageProvider, storageAccountId, storageRegion, storageEndpoint,
      storageAccessKeyId, storageSecretAccessKey, storageBucketName, storagePublicDomain,
      storageApiPrefix, storageMaterialsPrefix, storageZone,
    ],
    comfly_gateway: [baseUrl.trim(), apiKey.trim()],
    deepseek_official: [deepSeekApiKey.trim()],
    wanbang_ecommerce: [wanbangKey.trim(), wanbangSecret.trim(), isWanbangEnabled],
  }, showToast, isOpen && mainConfigLoaded);
  const isTestingStorage = Boolean(connectionChecks.testing.cloud_storage);
  const handleTestStorage = () => connectionChecks.run('cloud_storage', async () => {
    let endpoint = currentStorageDraft.endpoint;
    if (storageProvider === 'qiniu') {
      const matched = QINIU_ZONES.find(z => z.id === storageZone);
      endpoint = matched ? matched.endpoint : QINIU_ZONES[0].endpoint;
    }
    const configToTest = {
      ...currentStorageDraft,
      endpoint,
    };
    const error = storageConfigError(configToTest);
    if (error) return { ok: false, message: error };
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(new DOMException('Storage probe timeout', 'TimeoutError')), 30_000);
    try {
      const response = await apiFetch('/api/assets/storage/test', {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, signal: controller.signal,
        body: JSON.stringify({ config: { ...configToTest, enabled: true, persistResults: false } }),
      });
      const data = await response.json().catch(() => ({}));
      const ok = response.ok && data.success === true;
      return { ok, message: ok ? { key: 'serviceErrors.storagePassed' }
        : describeServiceError({ ...data, status: response.status }, 'serviceErrors.storageFailed') };
    } finally { clearTimeout(timeout); }
  });
  const isTesting = Boolean(connectionChecks.testing.comfly_gateway);
  const isTestingDeepSeek = Boolean(connectionChecks.testing.deepseek_official);
  const isTestingWanbang = Boolean(connectionChecks.testing.wanbang_ecommerce);
  const handleTestPing = () => connectionChecks.run('comfly_gateway', () => {
    const channel = { id: 'comfly_gateway', baseUrl: baseUrl.trim(), apiKey: apiKey.trim() };
    return testModelConnection('Comfly', { ...channel, ...providerTextProbe(channel) });
  });
  const handleTestDeepSeek = () => connectionChecks.run('deepseek_official', () => {
    const channel = { id: 'deepseek_official', baseUrl: 'https://api.deepseek.com', apiKey: deepSeekApiKey.trim() };
    return testModelConnection('DeepSeek', { ...channel, model: 'deepseek-flash', ...providerTextProbe(channel) });
  });

  const handleSaveDeepSeekConfig = async (notify = true, overrideApiKey?: string) => {
    const snapshot = { deepSeekApiKey: (overrideApiKey ?? deepSeekApiKey).trim() };
    const saved = await saves.save('deepseek_official', snapshot, () => persistDeepSeekConfig(snapshot.deepSeekApiKey), t('serviceErrors.settingsSaved', { name: 'DeepSeek' }), notify);
    if (saved) setDeepSeekApiKey(snapshot.deepSeekApiKey);
    return saved;
  };

  const handleTestWanbang = () => connectionChecks.run('wanbang_ecommerce', () => testWanbangConnection(wanbangKey, wanbangSecret));

  const handleSaveApiConfig = async (newUrl: string, newKey: string, notify = false) => {
    const snapshot = { baseUrl: newUrl.trim(), apiKey: newKey.trim() };
    const saved = await saves.save('comfly_gateway', snapshot, () => persistAiGatewayConfig(snapshot.baseUrl, snapshot.apiKey),
      snapshot.apiKey ? t('serviceErrors.settingsSaved', { name: 'Comfly' }) : t('serviceErrors.keyCleared'), notify);
    if (saved) {
      setBaseUrl(snapshot.baseUrl);
      setApiKey(snapshot.apiKey);
    }
    return saved;
  };

  const handleSaveWanbangConfig = async () => {
    const snapshot = { wanbangKey: wanbangKey.trim(), wanbangSecret: wanbangSecret.trim(), isWanbangEnabled };
    await saves.save('wanbang_ecommerce', snapshot, () => persistWanbangConfig(snapshot.wanbangKey, snapshot.wanbangSecret, snapshot.isWanbangEnabled), t('serviceErrors.settingsSaved', { name: 'OneBound' }));
  };

  const handleSaveStorageConfig = async () => {
    let endpoint = currentStorageDraft.endpoint;
    if (storageProvider === 'qiniu') {
      const matched = QINIU_ZONES.find(z => z.id === storageZone);
      endpoint = matched ? matched.endpoint : QINIU_ZONES[0].endpoint;
    }
    const config = {
      ...currentStorageDraft,
      enabled: storageEnabled,
      endpoint,
    };
    const error = config.enabled ? storageConfigError(config) : '';
    if (error) { showToast(error); return; }
    const snapshot = {
      storageEnabled: config.enabled,
      storageProvider: config.provider,
      storageAccountId: config.accountId,
      storageRegion: config.region,
      storageEndpoint: config.endpoint,
      storageAccessKeyId: config.accessKeyId,
      storageSecretAccessKey: config.secretAccessKey,
      storageBucketName: config.bucketName,
      storagePublicDomain: config.publicDomain,
      storageApiPrefix: config.apiPrefix,
      storageMaterialsPrefix: config.materialsPrefix,
      storageZone: config.zone,
    };
    await saves.save('cloud_storage', snapshot, () => persistStorageConfig(config), t('serviceErrors.storageSaved'));
  };

  const currentConfig: SettingsConfigSnapshot = {
    apiKey, baseUrl, deepSeekApiKey, wanbangKey, wanbangSecret, isWanbangEnabled,
    appAccessToken, storageEnabled,
    storageProvider, storageAccountId, storageRegion, storageEndpoint, storageAccessKeyId, storageSecretAccessKey, storageBucketName, storagePublicDomain,
    storageApiPrefix, storageMaterialsPrefix, storageZone,
  };
  const configLoaded = mainConfigLoaded && independentProviders.independentConfigLoaded;
  const mainHasUnsavedChanges = Boolean(
    configLoaded
    && savedConfig
    && settingsConfigFingerprint(currentConfig) !== settingsConfigFingerprint(savedConfig),
  );

  return {
    configLoaded,
    configLoadError: mainConfigLoadError ? translate(mainConfigLoadError.key, mainConfigLoadError.params) : independentProviders.independentConfigLoadError,
    reloadConfig,
    isSavingConfig: saves.isSaving || independentProviders.independentIsSavingConfig,
    hasUnsavedChanges: mainHasUnsavedChanges || independentProviders.independentHasUnsavedChanges,
    gatewaySaveState: saves.states.comfly_gateway || 'idle',
    gatewaySavedConfig: savedConfig ? { baseUrl: savedConfig.baseUrl, apiKey: savedConfig.apiKey } : null,
    isSavingGateway: saves.states.comfly_gateway === 'saving',
    isSavingDeepSeek: saves.states.deepseek_official === 'saving',
    isSavingWanbang: saves.states.wanbang_ecommerce === 'saving',
    isSavingStorage: saves.states.cloud_storage === 'saving',
    apiKey,
    setApiKey,
    baseUrl,
    setBaseUrl,
    showKey,
    setShowKey,
    isTesting,
    deepSeekApiKey,
    setDeepSeekApiKey,
    showDeepSeekKey,
    setShowDeepSeekKey,
    isTestingDeepSeek,
    handleTestDeepSeek,
    handleSaveDeepSeekConfig,
    ...independentProviders,
    connectionResults: { ...connectionChecks.results, ...independentProviders.connectionResults },
    appAccessToken,
    setAppAccessToken,
    handleSaveApiConfig,
    handleTestPing,
    wanbangKey,
    setWanbangKey,
    wanbangSecret,
    setWanbangSecret,
    isWanbangEnabled,
    setIsWanbangEnabled,
    isTestingWanbang,
    handleSaveWanbangConfig,
    handleTestWanbang,
    storageEnabled,
    setStorageEnabled,
    storageProvider,
    setStorageProvider:changeStorageProvider,
    storageAccountId,
    setStorageAccountId,
    storageRegion,
    setStorageRegion,
    storageEndpoint,
    setStorageEndpoint,
    storageAccessKeyId,
    setStorageAccessKeyId,
    storageSecretAccessKey,
    setStorageSecretAccessKey,
    showStorageSecret,
    setShowStorageSecret,
    storageBucketName,
    setStorageBucketName,
    storagePublicDomain,
    setStoragePublicDomain,
    storageApiPrefix,
    setStorageApiPrefix,
    storageMaterialsPrefix,
    setStorageMaterialsPrefix,
    storageZone,
    setStorageZone,
    isTestingStorage,
    handleTestStorage,
    isMigratingStorage,
    setIsMigratingStorage,
    handleSaveStorageConfig,
  };
}
