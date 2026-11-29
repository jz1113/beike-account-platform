import { getModelDisplayName } from '@client/shared/models/modelDisplayNames';
import { useState } from 'react';
import { Loader2, Search } from 'lucide-react';
import { useI18n } from '@client/shared/i18n';
import { providerModelBindingKey } from '../../application/providerModelBindings';
import { useProviderModelDiscovery } from '../../hooks/useProviderModelDiscovery';
import type { ApiProvider } from '../../model/apiProviders';

export function ProviderModelDiscovery({ provider }: { provider: ApiProvider }) {
  const { t } = useI18n();
  const [query, setQuery] = useState('');
  const { models, selected, imported, loading, error, notice, discover, toggle, importSelected } = useProviderModelDiscovery(provider);
  const search = query.trim().toLowerCase();
  const visible = models?.filter(model => !search || [getModelDisplayName(model.modelId) ?? model.name, model.name, model.modelId].some(value => value.toLowerCase().includes(search)));

  const startDiscovery = () => {
    setQuery('');
    void discover();
  };

  return (
    <section className="space-y-3 rounded-xl border border-slate-200 p-3 dark:border-white/10" aria-label={t('settings.provider.discovery.open')}>
      <button type="button" onClick={startDiscovery} disabled={loading} className="settings-button-secondary">
        {loading ? <Loader2 aria-hidden="true" size={16} className="animate-spin" /> : <Search aria-hidden="true" size={16} />}
        {t(loading ? 'settings.provider.discovery.loading' : 'settings.provider.discovery.open')}
      </button>
      {error && <p role="alert" className="text-xs text-rose-600 dark:text-rose-400">{t(error.key, error.params)}</p>}
      {notice && <p role="status" className="text-xs text-slate-600 dark:text-slate-300">{notice}</p>}
      {models && !models.length && <p role="status" className="text-xs text-slate-600 dark:text-slate-300">{t('settings.provider.discovery.empty')}</p>}
      {Boolean(models?.length) && (
        <>
          <input type="search" aria-label={t('settings.provider.discovery.search')} placeholder={t('settings.provider.discovery.search')}
            value={query} onChange={event => setQuery(event.target.value)}
            className="w-full rounded-lg border border-slate-200 bg-transparent px-3 py-2 text-xs dark:border-white/10" />
          <ul className="max-h-64 divide-y divide-slate-200 overflow-y-auto dark:divide-white/10">
            {visible?.map(model => {
              const key = providerModelBindingKey(model);
              const label = getModelDisplayName(model.modelId) ?? model.name;
              const bound = imported.has(key);
              return (
                <li key={key}>
                  <label className="flex items-center gap-2 px-1 py-2.5 text-xs">
                    <input type="checkbox" checked={bound || selected.has(key)} disabled={bound} onChange={event => toggle(key, event.target.checked)} />
                    <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                      <span className="block font-medium">{label}</span>
                      {label !== model.modelId && <span className="block text-slate-500 dark:text-slate-400">{model.modelId}</span>}
                    </span>
                    <span className="shrink-0 text-slate-500 dark:text-slate-400">{t(`settings.nav.${model.modality}`)}</span>
                    {bound && <span className="shrink-0 text-slate-500 dark:text-slate-400">{t('settings.provider.discovery.added')}</span>}
                  </label>
                </li>
              );
            })}
          </ul>
          {visible?.length === 0 && <p className="text-xs text-slate-500">{t('settings.provider.discovery.noMatches')}</p>}
          <button type="button" onClick={importSelected} disabled={!selected.size}
            className="settings-button-primary disabled:cursor-not-allowed disabled:opacity-50">
            {t('settings.provider.discovery.import', { count: selected.size })}
          </button>
        </>
      )}
    </section>
  );
}
