import { useEffect, useRef, useState } from 'react';
import { writeLocalConfig } from '@client/shared/api/credentialClient';
import { selectableModalityModels } from '@client/shared/models/modalityPreferences';
import { useI18n } from '@client/shared/i18n';
import { describeServiceError, LocalizedServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { discoverProviderModels } from '../api/providerConnection';
import { loadStoredProviders } from '../api/providerPreferences';
import { notifyProviderCommit } from '../application/providerCredentialSync';
import { providerModelBindingKey, readBoundProviderModels, stageProviderModelBindings } from '../application/providerModelBindings';
import { sameProviderRoute, type ApiProvider } from '../model/apiProviders';
import { parseDiscoveredProviderModels, type DiscoveredProviderModel } from '../model/providerModelDiscovery';

function savedCatalogProvider(draft: ApiProvider) {
  const providers = loadStoredProviders();
  const provider = providers.find(item => item.id === draft.id);
  if (!provider?.enabled || !draft.enabled || !provider.baseUrl.trim() || !provider.apiKey.trim()
    || !sameProviderRoute(provider, draft)) {
    throw new LocalizedServiceError({ key: 'settings.provider.discovery.saveFirst' });
  }
  return { provider, providers };
}

function readImported(provider: ApiProvider, models: readonly DiscoveredProviderModel[]) {
  return readBoundProviderModels(provider.id, [...new Set(models.map(model => model.modality))]);
}

export function useProviderModelDiscovery(provider: ApiProvider) {
  const { t } = useI18n();
  const requestRef = useRef<AbortController | null>(null);
  const [models, setModels] = useState<DiscoveredProviderModel[] | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [imported, setImported] = useState<Set<string>>(new Set());
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<ServiceMessage>();
  const [notice, setNotice] = useState('');

  useEffect(() => {
    setModels(null);
    setSelected(new Set());
    setImported(new Set());
    setLoading(false);
    setError(undefined);
    setNotice('');
    return () => requestRef.current?.abort();
  }, [provider]);

  const discover = async () => {
    requestRef.current?.abort();
    const request = new AbortController();
    requestRef.current = request;
    setLoading(true);
    setError(undefined);
    setNotice('');
    setModels(null);
    setSelected(new Set());
    try {
      const saved = savedCatalogProvider(provider).provider;
      const rows = await discoverProviderModels(saved, request.signal);
      if (request.signal.aborted) return;
      savedCatalogProvider(saved);
      const results = selectableModalityModels(parseDiscoveredProviderModels(rows).map(model => ({
        ...model, id: model.modelId, channelId: saved.id, isCustom: true,
      })), [saved]);
      setImported(readImported(saved, results));
      setModels(results);
    } catch (cause) {
      if (!request.signal.aborted) setError(describeServiceError(cause, 'serviceErrors.catalogUnavailable'));
    } finally {
      if (!request.signal.aborted) setLoading(false);
    }
  };

  const toggle = (key: string, checked: boolean) => {
    setSelected(previous => {
      const next = new Set(previous);
      if (checked) next.add(key);
      else next.delete(key);
      return next;
    });
  };

  const importSelected = () => {
    if (!models || !selected.size) return;
    try {
      setError(undefined);
      const saved = savedCatalogProvider(provider);
      const values: Record<string, string | null> = {};
      const count = stageProviderModelBindings(values, saved.provider.id, saved.providers,
        models.filter(model => selected.has(providerModelBindingKey(model))));
      if (count > 0) {
        writeLocalConfig(values);
        notifyProviderCommit(saved.provider.id);
      }
      setImported(readImported(saved.provider, models));
      setSelected(new Set());
      setNotice(t('settings.provider.discovery.imported', { count }));
    } catch (cause) {
      setError(describeServiceError(cause, 'serviceErrors.saveConfig'));
    }
  };

  return { models, selected, imported, loading, error, notice, discover, toggle, importSelected };
}
