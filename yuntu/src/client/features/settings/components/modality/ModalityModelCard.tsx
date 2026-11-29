import { configuredTextProtocol, type TextProtocol } from '@shared/domain/models/deepseek';
import { isOfficialOpenAIHost } from '@client/shared/models/modalityPreferences';
import { useEffect, useState } from 'react';
import type {
  ModalityKind,
  ModalityModelItem,
} from "../../application/modalityModelStorage";
import type { ModalityChannelLookup } from '../../hooks/useModalityChannels';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import type { ModalityDirectoryModel } from '../../application/modalityDirectory';
import { useI18n } from '@client/shared/i18n';
import {
  Eye,
  EyeOff,
  Trash2,
  CheckCircle2,
  ChevronDown,
  RotateCcw,
} from 'lucide-react';

function shouldShowOpenAITemplateSelect(kind: ModalityKind, model: ModalityModelItem, effectiveBaseUrl: string): boolean {
  if (kind !== 'chat') return false;
  const protocol = configuredTextProtocol(model) || 'auto';
  if (protocol === 'gemini' || protocol === 'anthropic') return false;
  return (
    protocol === 'openai'
    || isOfficialOpenAIHost(effectiveBaseUrl)
    || /^(?:gpt-|o[134](?:-|$)|chatgpt-)/i.test(model.modelId.trim())
    || model.apiTemplate === 'responses'
    || model.apiTemplate === 'chat_completions'
  );
}

interface Props {
  kind: ModalityKind;
  entry: ModalityDirectoryModel;
  routeAvailability: ReadonlyMap<string, boolean>;
  cloudReady: boolean;
  onSetup: () => void;
  describeChannel: (channelId?: string) => ModalityChannelLookup;
  defaultExpanded: boolean;
  onUpdate: (routeId: string, updates: Partial<ModalityModelItem>) => boolean;
  onSetDefault: (model: ModalityModelItem) => void;
  onRemove: (routeId: string) => void;
}

export function ModalityModelCard({
  kind, entry, routeAvailability, cloudReady, onSetup, describeChannel, defaultExpanded, onUpdate, onSetDefault, onRemove,
}: Props) {
  const { t } = useI18n();
  const { modelId, routes, name, cloud } = entry;
  const [selectedRouteId, setSelectedRouteId] = useState('');
  const [revealedRouteId, setRevealedRouteId] = useState('');
  const [detailsOpen, setDetailsOpen] = useState(defaultExpanded);
  const [showCloudDetails, setShowCloudDetails] = useState(false);
  const defaultRoute = routes.find(route => route.isDefault);
  const model = routes.find(route => route.id === selectedRouteId) ?? defaultRoute ?? routes[0];
  const hasMultipleRoutes = routes.length > 1;

  useEffect(() => {
    setDetailsOpen(defaultExpanded);
    setShowCloudDetails(false);
    setRevealedRouteId('');
  }, [defaultExpanded]);

  const needsSetup = !routes.some(route => routeAvailability.get(route.id)) && !(cloud && cloudReady);
  const selectRoute = (routeId: string) => {
    setSelectedRouteId(routeId);
    setRevealedRouteId('');
    setShowCloudDetails(false);
    setDetailsOpen(true);
  };
  const summary = (
    <div className="space-y-1.5 min-w-0">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <ModelIcon modelId={modelId} monochrome className="size-4 shrink-0 object-contain" />
        <span className="text-sm font-semibold leading-5 [overflow-wrap:anywhere]">{name}</span>
        {defaultRoute && <span className="inline-flex items-center gap-1 rounded-full bg-emerald-100 px-1.5 py-0.5 text-[10px] text-emerald-800 dark:bg-emerald-950 dark:text-emerald-300">
          <CheckCircle2 className="size-3" />{t('settings.modality.modelCard.current')}
        </span>}
        {needsSetup && <span className="rounded-full bg-amber-100 px-1.5 py-0.5 text-[10px] font-medium text-amber-800 dark:bg-amber-950 dark:text-amber-200">
          {t('settings.modality.directory.needsSetup')}
        </span>}
        {name !== modelId && <code className="max-w-full text-[11px] text-slate-500 [overflow-wrap:anywhere] dark:text-slate-400">{modelId}</code>}
      </div>
      <div className="flex flex-wrap gap-1.5">
        {cloud && <button type="button" aria-expanded={showCloudDetails}
          onClick={() => {
            setShowCloudDetails(open => !open);
            setDetailsOpen(false);
            setRevealedRouteId('');
          }}
          className="rounded-md border border-indigo-200 bg-indigo-50 px-1.5 py-0.5 text-[11px] text-indigo-800 hover:brightness-110 dark:border-indigo-400/35 dark:bg-indigo-400/10 dark:text-indigo-200">
          {t('settings.modality.directory.cloud')}{!cloudReady && ` · ${t('settings.modality.directory.missingKey')}`}
        </button>}
        {routes.toSorted((a, b) => Number(Boolean(routeAvailability.get(b.id))) - Number(Boolean(routeAvailability.get(a.id)))).map(route => {
          const ready = routeAvailability.get(route.id);
          const status = routeAvailability.has(route.id) ? 'missingKey' : 'inactive';
          return <button key={route.id} type="button" onClick={() => selectRoute(route.id)}
            className={`max-w-full rounded-md border px-1.5 py-0.5 text-left text-[11px] [overflow-wrap:anywhere] hover:brightness-110 ${ready
              ? 'border-slate-200 bg-slate-100 text-slate-800 dark:border-white/10 dark:bg-white/[0.075] dark:text-slate-200'
              : 'border-dashed border-slate-300 text-slate-500 dark:border-white/15 dark:text-slate-400'}`}>
            {describeChannel(route.channelId).name}{!ready && ` · ${t(`settings.modality.directory.${status}`)}`}
          </button>;
        })}
      </div>
    </div>
  );

  const setupAction = (
    <button type="button" onClick={onSetup}
      className={`max-w-full rounded-lg border px-2.5 py-1.5 text-xs font-semibold ${needsSetup
        ? 'border-indigo-300 bg-indigo-50 text-indigo-800 hover:bg-indigo-100 dark:border-indigo-400/40 dark:bg-indigo-400/15 dark:text-indigo-200 dark:hover:bg-indigo-400/25'
        : 'border-slate-200 text-slate-600 hover:bg-slate-100 dark:border-white/10 dark:text-slate-300 dark:hover:bg-white/10'}`}>
      {t(needsSetup ? 'settings.modality.directory.setup' : 'settings.modality.directory.manageChannels')}
    </button>
  );
  const cardClass = `rounded-xl border bg-white px-3 py-2.5 text-slate-900 dark:bg-[#1b1c21] dark:text-slate-100 ${defaultRoute
    ? 'border-indigo-300 dark:border-indigo-400/50'
    : 'border-slate-200 dark:border-white/10'}`;
  const cloudDetails = cloud && showCloudDetails && (
    <div className="mt-2.5 flex flex-wrap items-baseline gap-2 border-t border-slate-100 pt-2.5 text-xs dark:border-white/10">
      <span className="text-slate-500 dark:text-slate-400">{t('settings.modality.modelCard.id')}</span>
      <code className="[overflow-wrap:anywhere]">{cloud.modelId}</code>
    </div>
  );
  if (!model) {
    return <article aria-label={modelId} className={cardClass}>
      <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2">{summary}{setupAction}</div>
      {cloudDetails}
    </article>;
  }

  const channel = describeChannel(model.channelId);
  const { baseUrl: inheritedBaseUrl, apiKey: inheritedApiKey, missing: channelMissing, name: channelName } = channel;
  const showKey = revealedRouteId === model.id;
  const updateActiveRoute = (updates: Partial<ModalityModelItem>) => onUpdate(model.id, updates);

  const hasOverride = Boolean(model.baseUrl?.trim() || model.apiKey?.trim());

  const inheritLabel = channelMissing
    ? t('settings.modality.modelCard.inheritRemoved')
    : model.channelId
      ? t('settings.modality.modelCard.inheritProvider', { name: channelName || t('settings.modality.modelCard.unnamedProvider') })
      : t('settings.modality.modelCard.inheritGlobal');
  const inheritedKeyPlaceholder = inheritedApiKey
    ? `${inheritedApiKey.slice(0, 3)}••••••••${inheritedApiKey.slice(-4)} (${inheritLabel})`
    : `sk-... (${channelMissing || model.channelId ? inheritLabel : t('settings.modality.modelCard.unsetKey')})`;
  const inheritedUrlPlaceholder = inheritedBaseUrl
    ? `${inheritedBaseUrl} (${inheritLabel})`
    : `https://... (${channelMissing || model.channelId ? inheritLabel : t('settings.modality.modelCard.unsetUrl')})`;

  const routeActions = (
    <>
      {!model.isDefault && (
        <button
          type="button"
          onClick={() => onSetDefault(model)}
          className="text-[11px] font-medium text-slate-500 hover:text-indigo-600 dark:hover:text-indigo-400 transition-colors"
        >
          {t('settings.modality.modelCard.setDefault')}
        </button>
      )}
      <button
        type="button"
        onClick={() => onRemove(model.id)}
        className="inline-flex items-center gap-1 text-[11px] text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 transition-colors"
        title={t('settings.modality.modelCard.removeHint')}
        aria-label={t('settings.modality.modelCard.remove')}
      >
        <Trash2 className="w-3 h-3" />
        <span className="hidden sm:inline">{t('settings.modality.modelCard.remove')}</span>
      </button>
    </>
  );

  return (
    <article aria-label={modelId} className={cardClass}>
      <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2">
        {summary}
        <div className="flex flex-wrap items-center justify-end gap-2">
          {setupAction}
          <button
            type="button"
            onClick={() => {
              setDetailsOpen(open => !open);
              setShowCloudDetails(false);
              setRevealedRouteId('');
            }}
            aria-expanded={detailsOpen}
            title={t(detailsOpen ? 'settings.modality.collapseAll' : 'settings.modality.expandAll')}
            className="inline-flex h-7 w-7 items-center justify-center rounded-lg border border-slate-200 text-slate-500 hover:bg-slate-100 dark:border-white/10 dark:text-slate-400 dark:hover:bg-white/10"
          >
            <ChevronDown className={`size-3.5 transition-transform ${detailsOpen ? 'rotate-180' : ''}`} />
          </button>
        </div>
      </div>
      {cloudDetails}

      {/* 表单参数区 */}
      {detailsOpen && (
        <div className="mt-3 space-y-2.5 border-t border-slate-100 pt-3 text-xs dark:border-white/10">
          <div className="flex flex-wrap items-center justify-between gap-2">
            {hasMultipleRoutes && <label className="flex items-center gap-2 text-slate-500">
                <span>{t('settings.modality.modelChannel')}</span>
                <select
                  value={model.id}
                  onChange={event => {
                    setSelectedRouteId(event.target.value);
                    setRevealedRouteId('');
                  }}
                  className="h-8 max-w-[16rem] rounded-lg border border-slate-200/90 bg-slate-50/80 px-2.5 text-xs text-slate-900 dark:border-white/10 dark:bg-[#1a1c20] dark:text-slate-100"
                >
                  {routes.map(route => (
                    <option key={route.id} value={route.id}>
                      {describeChannel(route.channelId).name}{route.isDefault ? ` · ${t('settings.modality.modelCard.current')}` : ''}
                    </option>
                  ))}
                </select>
            </label>}
            <div className="ml-auto flex items-center gap-2.5">{routeActions}</div>
          </div>

          {model.isCustom && (
            <label className="grid grid-cols-[4.5rem_minmax(0,1fr)] items-center gap-2 text-slate-500">
              <span className="text-right text-[11px] font-medium">{t('settings.modality.modelCard.name')}</span>
              <input
                type="text"
                value={model.name}
                onChange={event => updateActiveRoute({ name: event.target.value, namePinned: true })}
                className="h-8 w-full min-w-0 rounded-lg border border-slate-200/90 bg-slate-50/80 px-3 text-xs text-slate-900 outline-none focus:border-indigo-500 dark:border-white/10 dark:bg-white/5 dark:text-slate-100"
              />
            </label>
          )}

          {/* 行 1: MODEL ID */}
          <div className="grid grid-cols-[4.5rem_1fr] items-center gap-2">
            <label className="text-right text-[11px] font-medium leading-none text-slate-500 select-none dark:text-slate-400">
              {t('settings.modality.modelCard.id')}
            </label>
            <input
              key={model.id}
              type="text"
              defaultValue={model.modelId}
              onBlur={event => {
                const input = event.currentTarget;
                const modelId = input.value.trim();
                input.value = modelId || model.modelId;
                if (modelId && modelId !== model.modelId && !updateActiveRoute({ modelId })) input.value = model.modelId;
              }}
              onKeyDown={event => { if (event.key === 'Enter') event.currentTarget.blur(); }}
              className="h-8 w-full rounded-lg border border-slate-200/90 bg-slate-50/80 px-3 font-mono text-xs text-slate-900 outline-none transition-colors placeholder:text-slate-400 focus:border-indigo-500 focus:bg-white dark:border-white/10 dark:bg-white/5 dark:text-slate-100 dark:focus:bg-transparent"
              placeholder={t('settings.modality.modelCard.idHint')}
              aria-label={t('settings.modality.modelCard.id')}
            />
          </div>

          {kind === 'chat' && (
            <label className="grid grid-cols-[4.5rem_1fr] items-center gap-2 text-slate-500">
              <span className="text-right text-[11px] font-medium">{t('settings.modality.modelCard.protocol')}</span>
              <select
                aria-label={t('settings.modality.modelCard.protocol')}
                value={configuredTextProtocol(model) || 'auto'}
                onChange={event => updateActiveRoute({ textProtocol: event.target.value as TextProtocol })}
                className="h-8 rounded-lg border border-slate-200/90 bg-slate-50/80 px-2.5 text-xs text-slate-900 dark:border-white/10 dark:bg-white/5 dark:text-slate-100"
              >
                <option value="auto" className="dark:bg-[#1a1c20]">{t('settings.modality.modelCard.auto')}</option>
                <option value="openai" className="dark:bg-[#1a1c20]">{t('settings.modality.modelCard.openai')}</option>
                <option value="gemini" className="dark:bg-[#1a1c20]">{t('settings.modality.modelCard.gemini')}</option>
                <option value="anthropic" className="dark:bg-[#1a1c20]">{t('settings.modality.modelCard.anthropic')}</option>
              </select>
            </label>
          )}

          {shouldShowOpenAITemplateSelect(kind, model, model.baseUrl || inheritedBaseUrl) && (
            <label className="grid grid-cols-[4.5rem_1fr] items-center gap-2 text-slate-500">
              <span className="text-right text-[11px] font-medium">{t('settings.modality.modelCard.apiTemplate')}</span>
              <select
                aria-label={t('settings.modality.modelCard.apiTemplate')}
                value={model.apiTemplate === 'responses' || model.apiTemplate === 'chat_completions' ? model.apiTemplate : ''}
                onChange={event => updateActiveRoute({ apiTemplate: event.target.value || undefined })}
                className="h-8 rounded-lg border border-slate-200/90 bg-slate-50/80 px-2.5 text-xs text-slate-900 dark:border-white/10 dark:bg-white/5 dark:text-slate-100"
              >
                <option value="" className="dark:bg-[#1a1c20]">
                  {t(isOfficialOpenAIHost(model.baseUrl || inheritedBaseUrl)
                    ? 'settings.modality.modelCard.apiTemplateDefaultOfficial'
                    : 'settings.modality.modelCard.apiTemplateDefaultAuto')}
                </option>
                <option value="responses" className="dark:bg-[#1a1c20]">{t('settings.modality.modelCard.apiTemplateResponses')}</option>
                <option value="chat_completions" className="dark:bg-[#1a1c20]">{t('settings.modality.modelCard.apiTemplateChat')}</option>
              </select>
            </label>
          )}

          {/* 行 2: API KEY 专属覆盖 */}
          <div className="grid grid-cols-[4.5rem_1fr] items-center gap-2">
            <label className="text-right text-[11px] font-medium leading-none text-slate-500 select-none dark:text-slate-400">
              {t('settings.modality.modelCard.key')}
            </label>
            <div className="relative">
              <input
                type={showKey ? 'text' : 'password'}
                value={model.apiKey || ''}
                onChange={(e) => updateActiveRoute({ apiKey: e.target.value })}
                className="h-8 w-full rounded-lg border border-slate-200/90 bg-slate-50/80 px-3 pr-8 font-mono text-xs text-slate-900 outline-none transition-colors placeholder:text-slate-400 focus:border-indigo-500 focus:bg-white dark:border-white/10 dark:bg-white/5 dark:text-slate-100 dark:focus:bg-transparent"
                placeholder={inheritedKeyPlaceholder}
                aria-label={t('settings.modality.modelCard.key')}
              />
              <button
                type="button"
                onClick={() => setRevealedRouteId(showKey ? '' : model.id)}
                className="absolute right-1 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-md text-slate-400 hover:text-slate-700 dark:hover:text-slate-200"
                title={t(showKey ? 'settings.modality.modelCard.hideKey' : 'settings.modality.modelCard.showKey')}
              >
                {showKey ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
              </button>
            </div>
          </div>

          {/* 行 3: BASE URL 专属覆盖 */}
          <div className="grid grid-cols-[4.5rem_1fr] items-center gap-2">
            <label className="text-right text-[11px] font-medium leading-none text-slate-500 select-none dark:text-slate-400">
              {t('settings.modality.modelCard.url')}
            </label>
            <div className="relative">
              <input
                type="text"
                value={model.baseUrl || ''}
                onChange={(e) => updateActiveRoute({ baseUrl: e.target.value })}
                className="w-full h-8 px-3 rounded-lg bg-slate-50/80 dark:bg-white/5 border border-slate-200/90 dark:border-white/10 focus:bg-white dark:focus:bg-transparent focus:border-indigo-500 outline-none text-slate-900 dark:text-slate-100 font-mono text-xs transition-colors placeholder:text-slate-400"
                placeholder={inheritedUrlPlaceholder}
                aria-label={t('settings.modality.modelCard.url')}
              />
            </div>
          </div>

          {/* 恢复全局继承按钮 */}
          {hasOverride && (
            <div className="flex justify-end pt-1">
              <button
                type="button"
                onClick={() => updateActiveRoute({ baseUrl: undefined, apiKey: undefined })}
                className="inline-flex items-center gap-1.5 rounded-lg px-2 py-1 text-[11px] font-medium text-amber-700 hover:bg-amber-50 dark:text-amber-300 dark:hover:bg-amber-950/40 transition-colors"
              >
                <RotateCcw className="h-3 w-3" />
                {t('settings.modality.resetOverride')}
              </button>
            </div>
          )}
        </div>
      )}
    </article>
  );
}
