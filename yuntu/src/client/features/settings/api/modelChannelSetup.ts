import { writeLocalConfig } from '@client/shared/api/credentialClient';
import { LocalizedServiceError } from '@client/shared/i18n/serviceError';
import { selectableModalityModels } from '@client/shared/models/modalityPreferences';
import { discoverProviderModels } from './providerConnection';
import { loadStoredProviders } from './providerPreferences';
import { sameProviderRoute, type ApiProvider } from '../model/apiProviders';
import type { ModalityKind } from '../model/modalityMeta';
import { parseDiscoveredProviderModels } from '../model/providerModelDiscovery';
import { stageProviderModelBindings, type ProviderModelBinding } from '../application/providerModelBindings';
import { notifyProviderCommit } from '../application/providerCredentialSync';

export function isConfiguredModelChannel(provider: ApiProvider): boolean {
  return provider.enabled !== false && Boolean(provider.baseUrl?.trim() && provider.apiKey?.trim());
}

function currentChannel(expected: ApiProvider) {
  const providers = loadStoredProviders();
  const provider = providers.find(item => item.id === expected.id);
  if (!provider || !isConfiguredModelChannel(provider) || !sameProviderRoute(provider, expected)) {
    throw new LocalizedServiceError({ key: 'settings.modality.directory.channelChanged' });
  }
  return { provider, providers };
}

interface VerifiedModelChannel {
  provider: ApiProvider;
  model: ProviderModelBinding;
}

export async function verifyModelChannel(
  expected: ApiProvider,
  modelId: string,
  kind: ModalityKind,
  signal: AbortSignal,
): Promise<VerifiedModelChannel | undefined> {
  const { provider } = currentChannel(expected);
  const rows = await discoverProviderModels(provider, signal);
  signal.throwIfAborted();
  currentChannel(provider);
  const exactRows = rows.filter(row => row && typeof row === 'object' && 'id' in row
    && typeof row.id === 'string' && row.id.trim() === modelId);
  if (!exactRows.length) return undefined;
  const model = parseDiscoveredProviderModels(exactRows).find(item => item.modality === kind);
  if (!model) throw new LocalizedServiceError({ key: 'settings.modality.directory.channelIncompatible' });
  const candidate = { ...model, id: modelId, channelId: provider.id, isCustom: true };
  if (!selectableModalityModels([candidate], [provider], { kind }).length) {
    throw new LocalizedServiceError({ key: 'settings.modality.directory.channelIncompatible' });
  }
  return { provider, model };
}

export function bindVerifiedModelChannel(verified: VerifiedModelChannel): boolean {
  const { provider, providers } = currentChannel(verified.provider);
  const values: Record<string, string | null> = {};
  if (!stageProviderModelBindings(values, provider.id, providers, [verified.model])) return false;
  writeLocalConfig(values);
  notifyProviderCommit(provider.id);
  return true;
}
