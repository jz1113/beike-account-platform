import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import { getModelCredentials } from '@client/shared/api/gatewayClient';
import { selectableModalityModels } from '@client/shared/models/modalityPreferences';
import { normalizeGatewayBaseUrl } from '@shared/domain/models/gatewayCreds';
import { getPlatformCatalogItemsForModality, hasPlatformRelayCatalog } from '@client/shared/models/platformCatalog';
import { createPortal } from 'react-dom';
import { useI18n } from '@client/shared/i18n';
import React, { useState, useMemo, useEffect } from 'react';
import type { ModalityKind, ModalityVendorOption } from "../../application/modalityModelStorage";
import {
  inferVendorFromModelId,
  localizedModalityVendorName,
  orderedModalityVendors,
} from '../../model/modalityMeta';
import { buildModalityDirectory } from '../../application/modalityDirectory';
import { ModalityChannelSetupDialog } from './ModalityChannelSetupDialog';
import { useModalityModels } from '../../hooks/useModalityModels';
import { useModalityChannels } from '../../hooks/useModalityChannels';
import { ModalityModelCard } from './ModalityModelCard';
import { ModalityGlobalConfigCard } from './ModalityGlobalConfigCard';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import {
  ChevronDown,
  Plus,
  Search,
  Sparkles,
  X,
} from 'lucide-react';

const OTHER_VENDOR_ID = 'other';
const CLOUD_CHANNEL = 'cloud';
const localChannel = (id?: string) => 'local:' + (id ?? '');

interface Props {
  kind: ModalityKind;
  showToast: (msg: string) => void;
  headerActions?: HTMLDivElement | null;
  onOpenApi?: () => void;
}

export function ModalityHubView({ kind, showToast, headerActions, onOpenApi }: Props) {
  const { t } = useI18n();
  const {
    globalConfig,
    updateGlobalConfig,
    saveGlobalConfig,
    selectBaseUrl,
    removeBaseUrlFromHistory,
    selectApiKey,
    removeApiKeyFromHistory,
    models,
    updateModel,
    setModelAsDefault,
    removeModel,
    addCustomModel,
  } = useModalityModels(kind, showToast);
  const { channels, describeChannel, providers } = useModalityChannels(globalConfig);
  const { authenticated, quota } = useAuthSession();
  const cloudReady = authenticated && Boolean(quota?.hasActiveKey);
  const [cloudModels, setCloudModels] = useState(() => getPlatformCatalogItemsForModality(kind));
  const [selectedVendorId, setSelectedVendorId] = useState('');
  const [channelFilter, setChannelFilter] = useState('');
  const [searchQuery, setSearchQuery] = useState('');
  const [expandAllParams, setExpandAllParams] = useState(false);
  const [showGlobal, setShowGlobal] = useState(false);
  const [showManualAdd, setShowManualAdd] = useState(false);
  const [manualModelId, setManualModelId] = useState('');
  const [manualModelName, setManualModelName] = useState('');
  const [manualChannelId, setManualChannelId] = useState('');
  const [setupModelKey, setSetupModelKey] = useState<string>();
  const manualChannel = channels.find(channel => channel.id === manualChannelId) ?? channels[0];

  useEffect(() => {
    const refresh = () => setCloudModels(getPlatformCatalogItemsForModality(kind));
    refresh();
    window.addEventListener('modality_models_updated', refresh);
    window.addEventListener('models_updated', refresh);
    return () => {
      window.removeEventListener('modality_models_updated', refresh);
      window.removeEventListener('models_updated', refresh);
    };
  }, [kind]);

  const modelGroups = useMemo(() => buildModalityDirectory(kind, models, cloudModels), [kind, models, cloudModels]);
  const setupEntry = modelGroups.find(entry => entry.key === setupModelKey);
  const vendorCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const entry of modelGroups) counts.set(entry.vendorId, (counts.get(entry.vendorId) ?? 0) + 1);
    return counts;
  }, [modelGroups]);
  const vendors = useMemo(() => orderedModalityVendors(kind).filter(vendor => vendorCounts.has(vendor.id)), [kind, vendorCounts]);

  const query = searchQuery.trim().toLowerCase();
  const activeVendorId = vendorCounts.has(selectedVendorId) ? selectedVendorId : vendors[0]?.id;
  const filterChannels = new Map<string, string>();
  if (modelGroups.some(group => group.cloud)) filterChannels.set(CLOUD_CHANNEL, t('settings.modality.directory.cloud'));
  for (const { routes } of modelGroups) {
    for (const route of routes) filterChannels.set(localChannel(route.channelId), describeChannel(route.channelId).name);
  }
  const activeChannel = filterChannels.has(channelFilter) ? channelFilter : '';
  const filteredModels = modelGroups.filter(group => {
    if (activeVendorId && group.vendorId !== activeVendorId) return false;
    if (activeChannel && !(activeChannel === CLOUD_CHANNEL && group.cloud)
      && !group.routes.some(route => localChannel(route.channelId) === activeChannel)) return false;
    return !query || [group.modelId, group.name, group.cloud?.modelId ?? '',
      ...group.routes.flatMap(route => [route.modelId, route.name])].some(value => value.toLowerCase().includes(query));
  });

  const routeAvailability = useMemo(() => {
    const available = selectableModalityModels(models, providers, { kind });
    return new Map(available.map(item => {
      const credentials = getModelCredentials(item.id);
      const inheritsKey = credentials.protocol !== 'sandai' && (!credentials.baseUrl
        || normalizeGatewayBaseUrl(credentials.baseUrl) === normalizeGatewayBaseUrl(globalConfig.baseUrl));
      const ready = Boolean((credentials.baseUrl || globalConfig.baseUrl)
        && (credentials.apiKey || (inheritsKey && globalConfig.apiKey)));
      return [item.id, ready];
    }));
  }, [kind, models, providers, globalConfig]);

  const handleManualAddSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const trimmedId = manualModelId.trim();
    if (!trimmedId) return;
    if (!addCustomModel(trimmedId, manualModelName, manualChannel.id, manualChannel.name)) return;
    setSelectedVendorId(inferVendorFromModelId(trimmedId, kind) || OTHER_VENDOR_ID);
    setSearchQuery('');
    setChannelFilter('');
    setManualModelId('');
    setManualModelName('');
    setShowManualAdd(false);
  };

  const controls = (
    <div className="flex flex-wrap items-center justify-end gap-2">
      <button type="button" onClick={() => setShowGlobal(open => !open)} aria-expanded={showGlobal}
        className="h-8 rounded-lg border border-slate-200 px-2 text-xs font-semibold hover:bg-slate-100 sm:px-3 dark:border-white/10 dark:bg-white/5 dark:hover:bg-white/10">
        {t('settings.modality.globalConfigTitle')}
      </button>
      <button type="button" onClick={() => setShowManualAdd(open => !open)} aria-expanded={showManualAdd}
        className="inline-flex h-8 items-center gap-1 rounded-lg bg-indigo-600 px-2 text-xs font-semibold text-white hover:bg-indigo-500 sm:px-3">
        <Plus className="size-3.5" />{t('settings.modality.addModelShort')}
      </button>
    </div>
  );

  return (
    <div className="w-full space-y-4 text-slate-900 dark:text-slate-100" data-modality-directory>
      {headerActions ? createPortal(controls, headerActions) : controls}

      {showGlobal && <ModalityGlobalConfigCard
        globalConfig={globalConfig}
        updateGlobalConfig={updateGlobalConfig}
        saveGlobalConfig={saveGlobalConfig}
        selectBaseUrl={selectBaseUrl}
        removeBaseUrlFromHistory={removeBaseUrlFromHistory}
        selectApiKey={selectApiKey}
        removeApiKeyFromHistory={removeApiKeyFromHistory}
      />}

      {/* 内联手动添加自定义模型面板 */}
      {showManualAdd && (
        <form
          onSubmit={handleManualAddSubmit}
          className="rounded-2xl border border-indigo-200/80 dark:border-indigo-500/30 bg-indigo-50/40 dark:bg-indigo-950/20 p-4 flex flex-col sm:flex-row items-stretch sm:items-end gap-2.5 animate-fade-in"
        >
          <label className="flex-1 min-w-0 space-y-1">
            <span className="block text-[11px] font-medium text-slate-600 dark:text-slate-300">
              {t('settings.modality.modelCard.id')} <span className="text-rose-500">*</span>
            </span>
            <input
              type="text"
              required
              value={manualModelId}
              onChange={e => setManualModelId(e.target.value)}
              placeholder={t('settings.modality.modelCard.idHint')}
              className="h-9 w-full rounded-xl border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1a1c20] px-3 font-mono text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-indigo-500"
            />
          </label>
          <label className="flex-1 min-w-0 space-y-1">
            <span className="block text-[11px] font-medium text-slate-600 dark:text-slate-300">
              {t('settings.modality.modelCard.name')}
            </span>
            <input
              type="text"
              value={manualModelName}
              onChange={e => setManualModelName(e.target.value)}
              placeholder={t('settings.modality.modelCard.name')}
              className="h-9 w-full rounded-xl border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1a1c20] px-3 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-indigo-500"
            />
          </label>
          <label className="flex-1 min-w-0 space-y-1">
            <span className="block text-[11px] font-medium text-slate-600 dark:text-slate-300">
              {t('settings.modality.modelChannel')}
            </span>
            <select
              value={manualChannel.id}
              onChange={event => setManualChannelId(event.target.value)}
              className="h-9 w-full rounded-xl border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1a1c20] px-3 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-indigo-500"
            >
              {channels.map(channel => <option key={channel.id} value={channel.id}>{channel.name}</option>)}
            </select>
          </label>
          <div className="flex items-center gap-2 shrink-0">
            <button
              type="button"
              onClick={() => setShowManualAdd(false)}
              className="h-9 px-3 rounded-xl border border-slate-200 dark:border-white/10 bg-white dark:bg-white/5 text-xs font-medium text-slate-600 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-white/10"
            >
              {t('common.cancel')}
            </button>
            <button
              type="submit"
              disabled={!manualModelId.trim()}
              className="h-9 px-3.5 rounded-xl bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-xs font-semibold text-white inline-flex items-center gap-1"
            >
              <Plus className="w-3.5 h-3.5" />
              {t('common.add')}
            </button>
          </div>
        </form>
      )}

      {/* 2. 模型厂商多行筛选栏（按模型分类，黑白图标） */}
      {vendors.length > 0 && (
        <ModalityVendorNav
          vendors={vendors}
          counts={vendorCounts}
          selectedVendorId={activeVendorId ?? ''}
          onSelectVendor={setSelectedVendorId}
        />
      )}

      {/* 3. 搜索与参数展开栏 */}
      <div className="flex flex-wrap items-center gap-2.5">
        <div className="relative flex-1 min-w-36">
          <Search className="absolute left-3.5 top-1/2 -translate-y-1/2 w-4 h-4 text-slate-400" />
          <input
            type="text"
            value={searchQuery}
            onChange={e => setSearchQuery(e.target.value)}
            aria-label={t('settings.modality.directory.search')}
            placeholder={t('settings.modality.directory.search')}
            className="h-9.5 w-full rounded-xl border border-slate-200/90 dark:border-white/10 bg-white dark:bg-[#1a1c20] pl-10 pr-8 text-xs text-slate-800 dark:text-slate-100 placeholder:text-slate-400 outline-none focus:border-slate-400 dark:focus:border-white/25"
          />
          {searchQuery && (
            <button
              type="button"
              onClick={() => setSearchQuery('')}
              aria-label={t('common.cancel')}
              className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          )}
        </div>

        {filterChannels.size > 0 && <select
          value={activeChannel} onChange={event => setChannelFilter(event.target.value)}
          aria-label={t('settings.modality.directory.allChannels')}
          className="h-9.5 max-w-44 rounded-xl border border-slate-200 bg-white px-2.5 text-xs dark:border-white/10 dark:bg-[#1a1c20]"
        >
          <option value="">{t('settings.modality.directory.allChannels')}</option>
          {[...filterChannels].map(([key, label]) => <option key={key} value={key}>{label}</option>)}
        </select>}
        <span aria-live="polite" className="text-xs text-slate-500 dark:text-slate-400">
          {t('settings.modality.directory.count', { count: filteredModels.length })}
        </span>

        {filteredModels.some(entry => entry.routes.length) && (
          <button
            type="button"
            onClick={() => setExpandAllParams(v => !v)}
            className="h-9.5 px-3.5 shrink-0 rounded-xl border border-slate-200/80 dark:border-white/10 bg-white dark:bg-[#1a1c20] hover:bg-slate-50 dark:hover:bg-white/[0.06] text-xs font-medium text-slate-700 dark:text-slate-200 inline-flex items-center gap-1.5 transition-colors cursor-pointer"
          >
            <ChevronDown className={`w-3.5 h-3.5 transition-transform ${expandAllParams ? 'rotate-180' : ''}`} />
            <span>{t(expandAllParams ? 'settings.modality.collapseAll' : 'settings.modality.expandAll')}</span>
          </button>
        )}
      </div>

      <div className="space-y-4">
        {filteredModels.length > 0 ? vendors.map(vendor => {
          const entries = filteredModels.filter(group => group.vendorId === vendor.id);
          if (!entries.length) return null;
          return (
            <section key={vendor.id} className="space-y-1.5">
              <h2 className="flex items-center gap-2 px-0.5 text-xs font-semibold text-slate-700 dark:text-slate-300">
                <span aria-hidden="true"><ModelIcon modelId={vendor.logoKey} monochrome className="size-4 object-contain" /></span>
                {localizedModalityVendorName(t, vendor.id, vendor.name)}
                <span className="font-normal text-slate-500 dark:text-slate-400">{t('settings.modality.directory.count', { count: entries.length })}</span>
              </h2>
              {entries.map(entry => <ModalityModelCard
                key={entry.key} kind={kind} entry={entry} routeAvailability={routeAvailability} cloudReady={cloudReady}
                describeChannel={describeChannel} defaultExpanded={expandAllParams} onSetup={() => setSetupModelKey(entry.key)}
                onUpdate={updateModel} onSetDefault={setModelAsDefault} onRemove={removeModel}
              />)}
            </section>
          );
        }) : (
          <div className="px-6 py-12 text-center rounded-2xl bg-slate-50/60 dark:bg-white/[0.02] border border-dashed border-slate-200 dark:border-white/10 space-y-3">
            <Sparkles aria-hidden="true" className="w-6 h-6 text-slate-400 mx-auto" />
            <div className="text-sm font-medium text-slate-700 dark:text-slate-300">
              {t(query || activeChannel ? 'settings.modality.noMatch' : 'settings.modality.noModels')}
            </div>
            {!query && !activeChannel && modelGroups.length === 0 && (
              <>
                <p className="mx-auto max-w-lg text-xs leading-relaxed text-slate-500 dark:text-slate-400">
                  {t('settings.modality.noModelsHint')}
                </p>
                {cloudModels.length === 0 && (
                  <p className="mx-auto max-w-lg text-xs leading-relaxed text-amber-700/90 dark:text-amber-300/80">
                    {t('settings.modality.serverCatalogEmptyHint')}
                  </p>
                )}
                <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
                  {onOpenApi && (
                    <button
                      type="button"
                      onClick={onOpenApi}
                      className="h-8 rounded-lg bg-indigo-600 px-3 text-xs font-semibold text-white hover:bg-indigo-500 cursor-pointer"
                    >
                      {t('settings.modality.openApiServices')}
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => setShowManualAdd(true)}
                    className="h-8 rounded-lg border border-slate-200 bg-white px-3 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-white/10 dark:bg-white/5 dark:text-slate-200 dark:hover:bg-white/10 cursor-pointer"
                  >
                    {t('settings.modality.addModelShort')}
                  </button>
                </div>
              </>
            )}
          </div>
        )}
      </div>

      {setupEntry && <ModalityChannelSetupDialog
        key={setupEntry.modelId} kind={kind} entry={setupEntry}
        providers={providers} cloudReady={cloudReady} cloudCatalogKnown={hasPlatformRelayCatalog()} describeChannel={describeChannel}
        onOpenApi={onOpenApi} onClose={() => setSetupModelKey(undefined)}
        onBound={added => {
          showToast(t(added ? 'settings.modality.directory.bound' : 'settings.modality.directory.alreadyBound'));
        }}
      />}

    </div>
  );
}

interface ModalityVendorNavProps {
  vendors: ModalityVendorOption[];
  counts: ReadonlyMap<string, number>;
  selectedVendorId: string;
  onSelectVendor: (vendorId: string) => void;
}

function ModalityVendorNav({
  vendors, counts,
  selectedVendorId,
  onSelectVendor,
}: ModalityVendorNavProps) {
  const { t } = useI18n();

  const chipClass = (isSelected: boolean) =>
    `inline-flex items-center justify-center gap-1.5 min-h-8 px-2.5 rounded-full text-xs transition-all border cursor-pointer active:scale-[0.98] ${
      isSelected
        ? 'bg-indigo-100 text-indigo-900 border-indigo-300 dark:bg-indigo-400/20 dark:text-indigo-100 dark:border-indigo-400/40 font-semibold'
        : 'bg-slate-100/80 hover:bg-slate-200/80 text-slate-600 hover:text-slate-900 border-slate-200/70 dark:bg-white/[0.05] dark:hover:bg-white/[0.1] dark:text-slate-300 dark:hover:text-white dark:border-white/[0.08] font-medium'
    }`;

  return (
    <div className="flex flex-wrap items-center gap-2" data-modality-vendors>
      {vendors.map((vendor) => {
        const isSelected = selectedVendorId === vendor.id;
        const name = localizedModalityVendorName(t, vendor.id, vendor.name);
        return (
          <button
            key={vendor.id}
            type="button"
            data-vendor-id={vendor.id}
            aria-label={name}
            aria-pressed={isSelected}
            onClick={() => onSelectVendor(vendor.id)}
            className={chipClass(isSelected)}
          >
            <ModelIcon modelId={vendor.logoKey} monochrome className="h-[18px] w-[18px] shrink-0 object-contain" />
            <span>{name}</span>
            <span aria-hidden="true" className="text-[10px] opacity-70">{counts.get(vendor.id)}</span>
          </button>
        );
      })}
    </div>
  );
}
