import { getModelDisplayName } from '@client/shared/models/modelDisplayNames';
import { useI18n } from '@client/shared/i18n';
import { isDeepSeekRoute } from '@shared/domain/models/deepseek';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { Check, ChevronDown } from 'lucide-react';
import { textModelDisplayName } from '@shared/domain/models/modelParsing';
import { getModelIcon } from '@client/shared/ui/ModelIcons';
import { compareModelDisplayOrder, getApprovedModel, modelRouteLabel, vendorLabel } from '@shared/domain/models/modelCatalog';
import { getVendorDisplayName, inferVendorId, VENDOR_PRIORITY } from '@shared/domain/models/modelSorting';
import { upstreamModelId } from '@shared/domain/models/workflowModels';
import {
  CUSTOM_PICKER_CHANNEL,
  isPlatformCloudRoute,
  isPlatformPickerProvider,
} from '@shared/domain/models/platformRelayCatalog';
import { hasPlatformRelayCatalog, isPlatformEnterpriseMode } from '@client/shared/models/platformCatalog';
import { normalizeReasoningEffort, reasoningCapability } from '@client/shared/models/reasoning';
import { type ReasoningEffort } from '@shared/domain/assistant/reasoning';
import { pickerProviderBrands } from '@client/shared/models/providerBrands';
import { useChannelProviderState } from '@client/shared/models/channelPickerFilter';
import {
  ChannelEmptyConnectState,
  ChannelProviderFilterHeader,
} from '@client/shared/models/ChannelProviderTabs';
import './modelPicker.css';

const FOCUSABLE = 'button:not(:disabled), input:not(:disabled), textarea:not(:disabled), select:not(:disabled), a[href], summary, [tabindex]:not([tabindex="-1"])';

/** Keep keyboard focus inside an open picker surface. */
function usePickerFocus(isOpen: boolean, onClose?: () => void, initialFocusSelector?: string) {
  const dialogRef = useRef<HTMLDivElement>(null);
  const closeRef = useRef(onClose);
  closeRef.current = onClose;

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!isOpen || !dialog) return;
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const focusable = () => Array.from(dialog.querySelectorAll<HTMLElement>(FOCUSABLE))
      .filter(element => element.getClientRects().length > 0);
    dialog.querySelector<HTMLElement>(initialFocusSelector || '')?.focus();
    if (!dialog.contains(document.activeElement)) (focusable()[0] || dialog).focus();
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.isComposing) return;
      if (event.key === 'Escape' && closeRef.current) {
        event.preventDefault();
        closeRef.current();
      } else if (event.key === 'Tab') {
        const elements = focusable();
        const first = elements[0];
        const last = elements[elements.length - 1];
        if (!first || !dialog.contains(document.activeElement)) {
          event.preventDefault();
          (event.shiftKey ? last || dialog : first || dialog).focus();
        } else if (event.shiftKey && (document.activeElement === first || document.activeElement === dialog)) {
          event.preventDefault();
          last.focus();
        } else if (!event.shiftKey && document.activeElement === last) {
          event.preventDefault();
          first.focus();
        }
      }
    };
    document.addEventListener('keydown', onKeyDown, true);
    return () => {
      document.removeEventListener('keydown', onKeyDown, true);
      if (dialog.contains(document.activeElement) && previousFocus?.isConnected) previousFocus.focus();
    };
  }, [isOpen, initialFocusSelector]);

  return dialogRef;
}

export interface AssistantModelOption { id: string; modelId?: string; name?: string; shortName?: string; provider?: string; badge?: string }

function displayLabel(model: AssistantModelOption) {
  const modelId = model.modelId || model.id;
  return getModelDisplayName(modelId) ?? (textModelDisplayName(modelId) || model.shortName || model.name || '');
}

interface Props {
  models: AssistantModelOption[];
  model: string;
  current: Omit<AssistantModelOption, 'id'>;
  onModelChange: (id: string) => void;
  onConnectSettings: (section?: string) => void;
  effort: ReasoningEffort;
  onEffortChange: (value: ReasoningEffort) => void;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  menuRef: React.RefObject<HTMLDivElement | null>;
  showEffort?: boolean;
  placement?: 'up' | 'down';
}

/** Manufacturer groups share one keyboard-navigable list without changing model routing. */
export default function ModelPicker({
  models, model, current, onModelChange, effort, onEffortChange, open, onOpenChange, menuRef,
  onConnectSettings, showEffort = true, placement = 'up',
}: Props) {
  const { t, locale } = useI18n();
  const [tab, setTab] = useState<'model' | 'effort'>('model');
  const [active, setActive] = useState(model);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const effortRef = useRef<HTMLButtonElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const id = useId();
  const { levels } = reasoningCapability(model);
  const canAdjustEffort = showEffort && levels.length > 1;
  const resolved = normalizeReasoningEffort(model, effort);
  const label = displayLabel({ ...current, id: model });
  const {
    fixedChannels,
    activeChannel,
    providersForChannel,
    activeProvider,
    filteredModels,
    connectTargetSection,
    selectChannel,
    selectProvider,
  } = useChannelProviderState({
    models,
    modalityKind: 'chat',
    selectedModelId: model,
    isOpen: open && tab === 'model',
    lazyWhenClosed: true,
  });
  const brands = useMemo(() => pickerProviderBrands(models.map(item => item.provider)), [models]);
  const groups = groupAssistantModels(filteredModels);
  const visible = groups.flatMap(group => group.models);
  const activeIndex = visible.findIndex(item => item.id === active);
  const close = () => { onOpenChange(false); (tab === 'model' || !canAdjustEffort ? triggerRef : effortRef).current?.focus(); };
  const focusSurface = usePickerFocus(open, undefined, tab === 'model' ? '[role="listbox"]' : 'input');
  const select = (value: string) => { onModelChange(value); close(); };
  const openSettings = () => {
    onOpenChange(false);
    onConnectSettings(connectTargetSection);
  };
  const toggle = (next: 'model' | 'effort') => { setTab(next); onOpenChange(!open || tab !== next); };
  useEffect(() => {
    if (tab === 'effort' && !canAdjustEffort) setTab('model');
  }, [canAdjustEffort, tab]);
  useEffect(() => {
    if (!open) return;
    setActive(model);
    if (tab === 'model') listRef.current?.focus();
    else listRef.current?.querySelector<HTMLInputElement>('input')?.focus();
  }, [open, tab, model]);
  useEffect(() => {
    if (open && tab === 'model') listRef.current?.querySelector('[data-active="true"]')?.scrollIntoView({ block: 'nearest' });
  }, [active, open, tab]);
  return <div className="agent-model-picker" data-placement={placement} ref={menuRef} onBlur={e => { if (!e.currentTarget.contains(e.relatedTarget)) onOpenChange(false); }} onKeyDown={e => {
    if (e.key === 'Escape' && open) { e.stopPropagation(); close(); }
  }}>
    <div className="agent-model-controls">
      <button ref={triggerRef} type="button" className="agent-model-trigger" aria-label={t('assistant.modelChoice', { name: label || t('assistant.noModelSelected') })} aria-haspopup="listbox" aria-expanded={open && tab === 'model'} aria-controls={`${id}-models`} onClick={() => toggle('model')}>
        {getModelIcon(models.find((item) => item.id === model)?.modelId || current.modelId || model, 'w-3.5 h-3.5 shrink-0', true)}
        <span className="min-w-0 whitespace-normal leading-tight [overflow-wrap:anywhere]">{label || t('common.selectModel')}</span>
        {hasPlatformRelayCatalog()
          && !isPlatformEnterpriseMode()
          && Boolean(model)
          && !isPlatformCloudRoute(model)
          && !isPlatformPickerProvider(current.provider || models.find((item) => item.id === model)?.provider) && (
          <span className="shrink-0 rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium leading-none text-slate-500 dark:bg-white/[0.08] dark:text-zinc-300">
            {CUSTOM_PICKER_CHANNEL}
          </span>
        )}
        <ChevronDown size={12} />
      </button>
      {canAdjustEffort && <button ref={effortRef} type="button" className="agent-effort-trigger" aria-label={t('assistant.changeEffort')} aria-haspopup="dialog" aria-expanded={open && tab === 'effort'} onClick={() => toggle('effort')}>
        <span>{t(`promptBar.reasoning.levels.${resolved}`)}</span><ChevronDown size={11} />
      </button>}
    </div>
    {open && tab === 'model' && <section ref={focusSurface} tabIndex={-1} className="agent-popover agent-model-panel" aria-label={t('assistant.modelPicker')}>
      <ChannelProviderFilterHeader
        fixedChannels={fixedChannels}
        activeChannel={activeChannel}
        onSelectChannel={selectChannel}
        providers={providersForChannel}
        activeProvider={activeProvider}
        onSelectProvider={selectProvider}
        compact
        preserveFocusOnClick
      />
      <div ref={listRef} className="agent-model-list" role="listbox" tabIndex={0} id={`${id}-models`} aria-label={t('assistant.modelVendors')} aria-activedescendant={activeIndex >= 0 ? `${id}-option-${active}` : undefined} onKeyDown={e => {
        if (['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) {
          e.preventDefault();
          const next = e.key === 'Home' ? 0 : e.key === 'End' ? visible.length - 1 : Math.max(0, Math.min(visible.length - 1, activeIndex + (e.key === 'ArrowDown' ? 1 : -1)));
          setActive(visible[next]?.id || '');
        }
        if ((e.key === 'Enter' || e.key === ' ') && activeIndex >= 0) { e.preventDefault(); select(visible[activeIndex].id); }
      }}>
        {groups.map(group => <div role="group" aria-label={group.label} key={group.vendor}>
          {group.models.map(item => <button type="button" role="option" tabIndex={-1} id={`${id}-option-${item.id}`} key={item.id} className="agent-model-option" title={`${displayLabel(item)} · ${[item.modelId || item.id, brands.get(item.provider || '')?.label, modelRouteLabel(item.modelId || item.id)].filter(Boolean).join(' · ')}`} aria-selected={item.id === model} data-active={item.id === active} onPointerMove={() => setActive(item.id)} onFocus={() => setActive(item.id)} onClick={() => select(item.id)}>
            {getModelIcon(item.modelId || item.id, 'w-4 h-4 shrink-0', true)}
            <span className="agent-model-option-label"><strong>{displayLabel(item)}</strong>{(isDeepSeekRoute(item.id) || models.some(other => other.id !== item.id && displayLabel(other) === displayLabel(item))) && <small>{isDeepSeekRoute(item.id) ? [t('common.officialSource'), item.badge].filter(Boolean).join(' · ') : brands.get(item.provider || '')?.label || item.badge || item.id}</small>}</span>
            {item.id === model && <Check size={15} />}
          </button>)}
        </div>)}
        {!visible.length && (
          <ChannelEmptyConnectState
            activeChannel={activeChannel}
            onSwitchChannel={selectChannel}
            onConnect={openSettings}
            preserveFocusOnClick
          />
        )}
      </div>
    </section>}
    {canAdjustEffort && open && tab === 'effort' && <section ref={focusSurface} tabIndex={-1} role="dialog" aria-label={t('assistant.effort')} className="agent-popover agent-effort-panel">
      <div className="agent-effort-heading">
        <div className="agent-effort-summary">
          <span className="agent-effort-caption">{t('assistant.effort')}</span>
          <strong key={resolved}>{t(`promptBar.reasoning.levels.${resolved}`)}</strong>
        </div>
      </div>
      <div className="agent-effort-slider" style={{ '--effort-progress': levels.indexOf(resolved) / (levels.length - 1) } as React.CSSProperties}>
        <div className="agent-effort-rail" aria-hidden="true">
          <span className="agent-effort-fill" />
          <div className="agent-effort-ticks">{levels.map((value, index) => <i key={value} data-filled={index <= levels.indexOf(resolved)} />)}</div>
          <span className="agent-effort-thumb" />
        </div>
        <input type="range" className="agent-effort-range" min={0} max={levels.length - 1} step={1} value={Math.max(0, levels.indexOf(resolved))} aria-label={t('assistant.effort')} aria-valuetext={t(`promptBar.reasoning.levels.${resolved}`)} aria-describedby={`${id}-effort-hint`} title={t(`assistant.${resolved}Hint`)} onChange={e => onEffortChange(levels[Number(e.target.value)])} />
        <span id={`${id}-effort-hint`} className="sr-only">{t(`assistant.${resolved}Hint`)} {t('assistant.effortOptions', { options: new Intl.ListFormat(locale).format(levels.map(level => t(`promptBar.reasoning.levels.${level}`))) })}</span>
      </div>
    </section>}
  </div>;
}

/** Group the displayed options without changing the saved route order. */
function groupAssistantModels<T extends { id: string; modelId?: string }>(models: readonly T[]) {
  const groups = new Map<string, { vendor: string; label: string; models: T[] }>();
  const compare = (a: T, b: T) => compareModelDisplayOrder(a.modelId || a.id, b.modelId || b.id);
  for (const model of models.toSorted(compare)) {
    const identity = model.modelId || model.id;
    const approved = getApprovedModel(identity) || getApprovedModel(upstreamModelId(identity));
    const vendor = approved?.vendor || inferVendorId(upstreamModelId(identity)) || 'other';
    let group = groups.get(vendor);
    if (!group) {
      group = {
        vendor,
        label: approved ? vendorLabel(approved.vendor) : getVendorDisplayName(vendor),
        models: [],
      };
      groups.set(vendor, group);
    }
    group.models.push(model);
  }
  return [...groups.values()].sort((a, b) => {
    const catalogOrder = compare(a.models[0], b.models[0]);
    if (catalogOrder) return catalogOrder;
    const aRank = VENDOR_PRIORITY.indexOf(a.vendor);
    const bRank = VENDOR_PRIORITY.indexOf(b.vendor);
    const effectiveARank = aRank >= 0 ? aRank : 999;
    const effectiveBRank = bRank >= 0 ? bRank : 999;
    return effectiveARank - effectiveBRank;
  });
}
