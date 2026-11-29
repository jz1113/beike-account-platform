import { getModelDisplayName } from '@client/shared/models/modelDisplayNames';
import { ArrowRight } from 'lucide-react';
import { useI18n } from '@client/shared/i18n';
import { isOfficialOpenAIHost } from '@client/shared/models/modalityPreferences';
import { isMetasoBase, isMoarkBase } from '@shared/domain/media/videoChannels';
import { ServiceShowcaseIntro, ServiceShowcaseSteps } from '../ServiceShowcaseOverview';
import {
  PROTOCOL_OPTIONS,
  apiProviderDisplayName,
  type ApiProvider,
} from '../../model/apiProviders';
import { loadStoredModalityModels, type ModalityKind } from '../../application/modalityModelStorage';
import { MODALITY_KINDS, canonicalProviderId, isProviderModel } from '../../application/providerCredentialSync';
import {
  ProviderBrandAvatar,
  cleanProviderDescription,
} from './ProviderBasicConfigCard';

interface ProviderLinkedSummary {
  total: number;
  counts: Record<ModalityKind, number>;
  sampleNames: string[];
}

const OPENAI_MODALITIES: readonly ModalityKind[] = ['chat', 'image', 'voice'];

/** 汇总当前服务商在四大模态中已绑定的模型数量与代表模型名。 */
export function collectProviderLinkedModels(providerId: string, kinds: readonly ModalityKind[] = MODALITY_KINDS): ProviderLinkedSummary {
  const counts: Record<ModalityKind, number> = { chat: 0, image: 0, video: 0, voice: 0 };
  const seenNames = new Set<string>();
  let total = 0;

  for (const kind of kinds) {
    const matched = loadStoredModalityModels(kind).filter((item) => isProviderModel(item, providerId));
    counts[kind] = matched.length;
    total += matched.length;
    for (const item of matched) {
      const label = getModelDisplayName(item.modelId) ?? (item.name || item.modelId || '').trim();
      if (label) seenNames.add(label);
    }
  }

  return { total, counts, sampleNames: Array.from(seenNames) };
}

function supportedCapabilities(provider: ApiProvider, linkedCounts: Record<ModalityKind, number>): Set<ModalityKind> {
  const active = new Set<ModalityKind>();
  for (const kind of MODALITY_KINDS) {
    if (linkedCounts[kind] > 0) active.add(kind);
  }
  if (isMoarkBase(provider.baseUrl)) return new Set(['chat', 'image', 'video']);
  if (isMetasoBase(provider.baseUrl)) {
    active.add('image');
    active.add('video');
    return active;
  }
  if (provider.providerType === 'sandai') {
    active.add('video');
    return active;
  }
  if (provider.id === 'fal_official' || provider.providerType === 'fal') {
    active.add('image');
    active.add('video');
    return active;
  }
  return new Set<ModalityKind>(MODALITY_KINDS);
}

interface ProviderShowcaseCardProps {
  provider: ApiProvider;
  onEdit: () => void;
  onToggleEnabled: () => void;
}

export function ProviderShowcaseCard({
  provider,
  onEdit,
  onToggleEnabled,
}: ProviderShowcaseCardProps) {
  const { t } = useI18n();
  const displayName = apiProviderDisplayName(provider, t);
  const shortDesc = cleanProviderDescription(provider.description);
  const protocolOpt = PROTOCOL_OPTIONS.find((item) => item.id === provider.providerType);
  const protocolLabel = protocolOpt ? cleanProviderDescription(t(protocolOpt.labelKey)) : provider.providerType;
  const brandDescription = shortDesc === protocolLabel ? '' : shortDesc;
  const hasKey = Boolean(provider.apiKey.trim());
  const directOpenAI = isOfficialOpenAIHost(provider.baseUrl)
    || (!provider.baseUrl.trim() && canonicalProviderId(provider.id) === 'openai_official');
  const linked = collectProviderLinkedModels(provider.id, directOpenAI ? OPENAI_MODALITIES : MODALITY_KINDS);
  const capabilities = directOpenAI ? new Set(OPENAI_MODALITIES) : supportedCapabilities(provider, linked.counts);

  const scopeDefaultKey = directOpenAI ? 'settings.provider.scopeOpenAIModalities'
    : provider.providerType === 'sandai' ? 'serviceSettings.sandFormat'
    : isMetasoBase(provider.baseUrl)
    ? 'settings.provider.scopeMetasoH3'
    : provider.id === 'fal_official' || provider.providerType === 'fal'
      ? 'settings.provider.scopeVisualModalities'
      : 'settings.provider.scopeAllModalities';

  const statusText = !provider.enabled
    ? t('settings.provider.stateDisabled')
    : hasKey
      ? t('settings.provider.stateReady')
      : t('settings.provider.statePending');
  const enabledLabel = t(provider.enabled ? 'settings.api.providerEnabled' : 'settings.api.providerDisabled');

  const rows = [
    {
      id: 'address',
      label: t('settings.provider.connectStepTitle'),
      value: provider.baseUrl.trim() || t('settings.provider.addressUnset'),
    },
    {
      id: 'status',
      label: t('settings.provider.credentialsStepTitle'),
      value: statusText,
    },
    {
      id: 'scope',
      label: t('settings.provider.useModelsStepTitle'),
      value: linked.total > 0
        ? t('settings.provider.scopeWithLinked', { count: linked.total })
        : t(scopeDefaultKey),
    },
  ];

  return (
    <section
      aria-label={displayName}
      className="settings-provider-showcase @container/provider flex flex-1 flex-col rounded-2xl border p-4 text-[var(--settings-text)] @[840px]/settings-modal:p-6"
    >
      <header className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 items-center gap-3">
          <ProviderBrandAvatar provider={provider} size="lg" />
          <div className="min-w-0">
            <h2 className="text-base font-semibold tracking-tight [overflow-wrap:anywhere]">
              {displayName}
            </h2>
            {brandDescription && (
              <p className="mt-0.5 text-xs leading-5 text-slate-600 [overflow-wrap:anywhere] dark:text-stone-400">
                {brandDescription}
              </p>
            )}
          </div>
        </div>
        <button
          type="button"
          role="switch"
          aria-checked={provider.enabled}
          aria-label={enabledLabel}
          title={enabledLabel}
          onClick={onToggleEnabled}
          className="inline-flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-lg"
        >
          <span className={`flex h-5 w-9 items-center rounded-full p-0.5 transition-colors ${provider.enabled ? 'bg-indigo-600' : 'bg-slate-400 dark:bg-zinc-600'}`}>
            <span className={`h-4 w-4 rounded-full bg-white shadow-sm transition-transform ${provider.enabled ? 'translate-x-4' : ''}`} />
          </span>
        </button>
      </header>

      <ServiceShowcaseIntro
        title={t('settings.provider.showcaseTitle')}
        description={t('settings.provider.showcaseProtocolHint', { protocol: protocolLabel })}
        capabilities={capabilities}
      />
      <ServiceShowcaseSteps rows={rows} />

      <footer className="flex justify-end pt-4 @[440px]/provider:pt-5">
        <button
          type="button"
          onClick={onEdit}
          className="settings-button-primary h-auto! min-h-11! max-w-full cursor-pointer py-2! text-center"
        >
          {t(hasKey ? 'settings.provider.editConfigCta' : 'settings.provider.configureKey')}
          <ArrowRight aria-hidden="true" className="h-4 w-4 shrink-0" />
        </button>
      </footer>
    </section>
  );
}
