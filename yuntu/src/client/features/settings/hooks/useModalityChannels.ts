import { loadStoredProviders } from '../api/providerPreferences';
import { useI18n } from '@client/shared/i18n';
import { useCallback, useEffect, useMemo, useState } from 'react';
import type { ModalityGlobalConfig } from '../application/modalityModelStorage';
import { PROVIDER_CREDENTIALS_CHANGED_EVENT } from '../application/providerCredentialSync';

export interface ModalityChannelLookup {
  name: string;
  missing: boolean;
  baseUrl: string;
  apiKey: string;
}

export function useModalityChannels(globalConfig: ModalityGlobalConfig) {
  const [providers, setProviders] = useState(loadStoredProviders);
  const { t } = useI18n();
  const channels = useMemo(() => [
    { id: '', name: t('settings.modality.globalDefaultChannel') },
    ...providers.filter(provider => provider.enabled !== false && provider.baseUrl.trim())
      .map(provider => ({ id: provider.id, name: provider.name })),
  ], [providers, t]);

  useEffect(() => {
    const refresh = () => setProviders(loadStoredProviders());
    window.addEventListener(PROVIDER_CREDENTIALS_CHANGED_EVENT, refresh);
    return () => window.removeEventListener(PROVIDER_CREDENTIALS_CHANGED_EVENT, refresh);
  }, []);

  const describeChannel = useCallback((channelId?: string): ModalityChannelLookup => {
    const globalBaseUrl = globalConfig.baseUrl.trim();
    const globalApiKey = globalConfig.apiKey.trim();
    if (!channelId) {
      return { name: t('settings.modality.globalDefaultChannel'), missing: false, baseUrl: globalBaseUrl, apiKey: globalApiKey };
    }
    const found = providers.find((provider) => provider.id === channelId);
    if (!found) {
      return { name: t('settings.modality.removedChannel'), missing: true, baseUrl: globalBaseUrl, apiKey: globalApiKey };
    }
    return {
      name: found.name,
      missing: false,
      baseUrl: found.baseUrl.trim() || globalBaseUrl,
      apiKey: found.apiKey.trim() || globalApiKey,
    };
  }, [globalConfig.apiKey, globalConfig.baseUrl, providers, t]);

  return { channels, describeChannel, providers };
}
