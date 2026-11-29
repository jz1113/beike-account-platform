import { useEffect, useRef } from 'react';
import { useI18n } from '@client/shared/i18n';
import { isConfiguredModelChannel } from '../../api/modelChannelSetup';
import type { ModalityDirectoryModel } from '../../application/modalityDirectory';
import type { ModalityChannelLookup } from '../../hooks/useModalityChannels';
import { useModelChannelChecks } from '../../hooks/useModelChannelChecks';
import type { ApiProvider } from '../../model/apiProviders';
import type { ModalityKind } from '../../model/modalityMeta';

interface Props {
  kind: ModalityKind;
  entry: ModalityDirectoryModel;
  providers: readonly ApiProvider[];
  cloudReady: boolean;
  cloudCatalogKnown: boolean;
  describeChannel: (id?: string) => ModalityChannelLookup;
  onOpenApi?: () => void;
  onClose: () => void;
  onBound: (added: boolean) => void;
}

const actionClass = 'rounded-lg border border-slate-300 px-2.5 py-1.5 text-xs font-medium hover:bg-slate-100 disabled:opacity-45 dark:border-white/15 dark:hover:bg-white/10';

export function ModalityChannelSetupDialog({ kind, entry, providers, cloudReady, cloudCatalogKnown, describeChannel, onOpenApi, onClose, onBound }: Props) {
  const { t } = useI18n();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const { modelId, routes, cloud } = entry;
  const { checks, checking, checkChannels, bind } = useModelChannelChecks(modelId, kind, onBound);
  const boundIds = new Set(routes.flatMap(route => route.channelId ? [route.channelId] : []));
  const candidates = providers.filter(provider => !boundIds.has(provider.id) && isConfiguredModelChannel(provider));
  const knownProviderIds = new Set(providers.map(provider => provider.id));
  const removedIds = [...boundIds].filter(id => !knownProviderIds.has(id));
  const title = t('settings.modality.directory.setupTitle', { name: entry.name });
  const hasGlobalRoute = routes.some(route => !route.channelId && route.useGlobalChannel);
  const hasLegacyRoute = routes.some(route => !route.channelId && !route.useGlobalChannel);
  const cloudStatus = cloud ? cloudReady ? 'listed' : 'missingKey' : cloudCatalogKnown ? 'modelNotListed' : 'catalogUnverified';

  useEffect(() => {
    const dialog = dialogRef.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);

  return (
    <dialog
      ref={dialogRef}
      aria-label={title}
      onCancel={event => { event.preventDefault(); onClose(); }}
      className="fixed inset-0 m-auto max-h-[calc(100dvh-2rem)] w-[min(36rem,calc(100%-2rem))] overflow-y-auto rounded-2xl border border-slate-200 bg-white p-5 text-slate-900 shadow-xl backdrop:bg-black/60 dark:border-white/10 dark:bg-[#212127] dark:text-slate-100"
    >
      <h2 className="break-words text-base font-semibold">{title}</h2>
      <label className="mt-3 block space-y-1 text-xs font-medium">
        <span>{t('settings.modality.modelCard.id')}</span>
        <input readOnly value={modelId} className="h-8 w-full rounded-lg border border-slate-200 bg-white px-2.5 font-mono text-xs dark:border-white/10 dark:bg-[#161619]" />
      </label>
      <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{t('settings.modality.modelChannel')}</h3>
        {candidates.length > 0 && <button type="button" className={actionClass} disabled={checking} onClick={() => void checkChannels(candidates)}>
          {t('settings.modality.directory.verifyUnbound')}
        </button>}
      </div>
      <ul className="mt-2 divide-y divide-slate-100 rounded-lg border border-slate-200 dark:divide-white/10 dark:border-white/10">
        <li aria-label={t('settings.modality.directory.cloud')} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs">
          <span className="font-medium">{t('settings.modality.directory.cloud')}
            {cloud && cloud.modelId !== modelId && <code className="ml-2 text-[11px] text-slate-500 [overflow-wrap:anywhere] dark:text-slate-400">{cloud.modelId}</code>}
          </span>
          <span className="text-slate-500 dark:text-slate-400">{t(`settings.modality.directory.${cloudStatus}`)}</span>
        </li>
        {(hasGlobalRoute || hasLegacyRoute) && <li aria-label={t('settings.modality.globalDefaultChannel')} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs">
          <span className="font-medium">{t('settings.modality.globalDefaultChannel')}</span>
          <span className="text-slate-500 dark:text-slate-400">{t(hasGlobalRoute ? 'settings.modality.directory.channelBound' : 'settings.modality.directory.inactive')}</span>
        </li>}
        {providers.map(provider => {
          const bound = boundIds.has(provider.id);
          const configured = isConfiguredModelChannel(provider);
          const result = checks.get(provider.id);
          const status = bound ? (configured ? 'channelBound' : 'boundUnconfigured')
            : !configured ? 'unconfigured'
            : result?.status === 'verified' ? 'listed'
            : result?.status === 'absent' ? 'modelNotListed'
            : result?.status === 'checking' ? 'verifying' : 'catalogUnverified';
          return (
            <li key={provider.id} aria-label={provider.name} className="flex min-h-[42px] flex-wrap items-center justify-between gap-x-3 gap-y-1 px-3 py-1.5">
              <div className="min-w-0 flex-1 text-xs">
                <div className="font-medium [overflow-wrap:anywhere]">{provider.name}</div>
                {!bound && configured && result?.status === 'error' ? (
                  <div role="alert" className="text-red-700 dark:text-red-300">{t(result.message.key, result.message.params)}</div>
                ) : (
                  <div role="status" className={bound || status === 'listed' ? 'text-emerald-700 dark:text-emerald-300' : 'text-slate-500 dark:text-slate-400'}>
                    {t(`settings.modality.directory.${status}`)}
                  </div>
                )}
              </div>
              {!bound && configured && (result?.status === 'verified' ? (
                <button type="button" className="rounded-lg bg-indigo-600 px-2.5 py-1.5 text-xs font-semibold text-white hover:bg-indigo-500"
                  onClick={() => bind(provider.id)}>{t('settings.modality.directory.bind')}</button>
              ) : (
                <button type="button" className={actionClass} disabled={checking} onClick={() => void checkChannels([provider])}>
                  {t('settings.modality.directory.verify')}
                </button>
              ))}
            </li>
          );
        })}
        {removedIds.map(id => <li key={id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs">
          <span>{describeChannel(id).name}</span>
          <code className="text-slate-500 [overflow-wrap:anywhere] dark:text-slate-400">{id}</code>
        </li>)}
      </ul>
      <p className="mt-3 text-xs leading-relaxed text-slate-600 dark:text-slate-300">{t('settings.modality.directory.verificationHint')}</p>
      <div className="mt-4 flex flex-wrap items-center justify-end gap-2">
        {onOpenApi && <button type="button" className="mr-auto py-2 text-xs font-medium text-indigo-700 dark:text-indigo-300" onClick={onOpenApi}>
          {t('settings.modality.directory.openApi')}
        </button>}
        <button type="button" className={actionClass} onClick={onClose}>{t('common.close')}</button>
      </div>
    </dialog>
  );
}
