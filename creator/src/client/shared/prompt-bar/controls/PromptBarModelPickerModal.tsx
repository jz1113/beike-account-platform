import { getModelDisplayName } from '@client/shared/models/modelDisplayNames';
import { useEffect, useLayoutEffect, useState, useMemo, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { ChevronLeft } from 'lucide-react';
import { type PreferenceModelItem } from '../hooks/usePromptBarWorkflowModels';
import { useI18n } from '@client/shared/i18n';
import { usePromptBarPopoverLayout } from '../hooks/usePromptBarPopoverLayout';
import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import { pickerProviderBrands } from '@client/shared/models/providerBrands';
import { useChannelProviderState } from '@client/shared/models/channelPickerFilter';
import { findConfiguredModalityModel } from '@client/shared/models/modalityPreferences';
import {
  ChannelEmptyConnectState,
  ChannelProviderFilterHeader,
} from '@client/shared/models/ChannelProviderTabs';
import { upstreamModelId } from '@shared/domain/models/workflowModels';
import { groupModelsByGeneration, parseModelDetails, type GenerationRowItem } from '@shared/domain/models/modelGrouping';
import { preferredMediaModelName, agentTriggerModelName, looksBroken, ModelRow } from "./PromptBarModelRows";
import type { PickerModality } from "./PromptBarModelRows";

export { mediaModelRowLabels, agentTriggerModelName } from "./PromptBarModelRows";

interface PromptBarModelPickerModalProps {
  isOpen: boolean;
  onClose: () => void;
  triggerRef: RefObject<HTMLElement | null>;
  isUp?: boolean | 'below';
  align?: 'start' | 'center';
  dialogId?: string;
  dialogLabel?: string;
  models: PreferenceModelItem[];
  selectedModelId: string;
  modalityKind?: PickerModality;
  onSelectModel: (modelId: string) => void;
}

export function menuLabelForModel(modelId: string, fallback = '', kind?: PickerModality) {
  const preferred = getModelDisplayName(modelId) ?? preferredMediaModelName(modelId, fallback, kind);
  if (preferred) return preferred;
  if (kind === 'chat') return agentTriggerModelName(modelId, fallback);
  const parsed = parseModelDetails(modelId, kind);
  const variant = parsed.variantKey !== 'default' ? parsed.displayName : '';
  if (looksBroken(parsed.generationLabel) || looksBroken(variant)) return fallback || modelId;
  return variant ? `${parsed.generationLabel} ${variant}` : parsed.generationLabel;
}

function groupKey(model: PreferenceModelItem) {
  return model.upstreamId || model.id;
}

export function samePickerModel(left: string, right: string) {
  return upstreamModelId(left || '').toLowerCase().trim() === upstreamModelId(right || '').toLowerCase().trim();
}

function pickerModelRoutes<T extends { id: string; upstreamId?: string }>(models: readonly T[], groupedModelId: string): T[] {
  return models.filter(model => samePickerModel(model.upstreamId || model.id, groupedModelId));
}

export function pickerSelectionId<T extends { id: string; upstreamId?: string }>(models: T[], groupedModelId: string, selectedModelId: string): string {
  const matches = pickerModelRoutes(models, groupedModelId);
  return matches.find(model => model.id === selectedModelId)?.id || matches[0]?.id || groupedModelId;
}

export function PromptBarModelPickerModal({
  isOpen,
  onClose,
  triggerRef,
  isUp = true,
  align = 'center',
  dialogId,
  dialogLabel,
  models,
  selectedModelId,
  modalityKind = 'chat',
  onSelectModel,
}: PromptBarModelPickerModalProps) {
  const promptBar = usePromptBarBindings();
  const { t } = useI18n();
  const {
    fixedChannels,
    activeChannel,
    providersForChannel,
    activeProvider,
    filteredModels: channelModels,
    connectTargetSection,
    selectChannel,
    selectProvider,
  } = useChannelProviderState({
    models,
    modalityKind,
    selectedModelId,
    isOpen,
    lazyWhenClosed: true,
  });
  const panelWidth = providersForChannel.length ? 360 : { chat: 280, image: 316, video: 292, audio: 300 }[modalityKind];
  const { panelRef, opensUp, panelStyle } = usePromptBarPopoverLayout(isOpen, isUp, triggerRef, panelWidth, 460, false, true, { align, minimumAbove: 120 });
  const [routeChoice, setRouteChoice] = useState<string | null>(null);
  const names = useMemo(() => {
    const map = new Map<string, string>();
    for (const model of channelModels) {
      if (model.name && (model.upstreamId || model.name !== model.id)) {
        map.set(model.id, model.name);
        if (model.upstreamId) map.set(model.upstreamId, model.name);
      }
    }
    return map;
  }, [channelModels]);
  const uniqueModelIds = useMemo(() => {
    const seen = new Set<string>();
    const list: string[] = [];
    for (const model of channelModels) {
      const key = groupKey(model);
      if (key && !seen.has(key)) {
        seen.add(key);
        list.push(key);
      }
    }
    return list;
  }, [channelModels]);

  const generationSections = useMemo(
    () => groupModelsByGeneration(uniqueModelIds, modalityKind),
    [uniqueModelIds, modalityKind],
  );

  const allRows = useMemo(() => {
    const list: GenerationRowItem[] = [];
    for (const section of generationSections) {
      for (const row of section.rows) {
        if (!row.isArchived) list.push(row);
      }
    }
    return list;
  }, [generationSections]);

  const selectedHere = channelModels.some((model) => model.id === selectedModelId);
  const chosenUpstream = selectedHere ? models.find((model) => model.id === selectedModelId)?.upstreamId : undefined;
  const matchesSelection = (candidate: string) => selectedHere && (
    samePickerModel(candidate, selectedModelId) || Boolean(chosenUpstream && samePickerModel(candidate, chosenUpstream))
  );
  const activeRowId = useMemo(() => {
    for (const row of allRows) {
      if (row.allModelIds.some((id) => samePickerModel(id, selectedModelId) || Boolean(chosenUpstream && samePickerModel(id, chosenUpstream)))) return row.rowId;
    }
    return null;
  }, [allRows, chosenUpstream, selectedModelId]);

  const [expandedRowId, setExpandedRowId] = useState<string | null>(activeRowId);
  useLayoutEffect(() => {
    if (!isOpen) return;
    const panel = panelRef.current;
    const selected = panel?.querySelector<HTMLElement>('[aria-pressed="true"]');
    (selected || panel?.querySelector<HTMLElement>('button, [role="button"]'))?.focus({ preventScroll: true });
  }, [isOpen, panelRef]);

  useEffect(() => {
    if (!isOpen) {
      setRouteChoice(null);
    }
  }, [isOpen]);

  useEffect(() => {
    if (isOpen) setExpandedRowId(activeRowId);
  }, [isOpen, activeRowId]);

  useEffect(() => {
    if (!isOpen) return;
    const handleClickOutside = (event: MouseEvent) => {
      const target = event.target as Node;
      if (
        panelRef.current &&
        !panelRef.current.contains(target) &&
        triggerRef.current &&
        !triggerRef.current.contains(target)
      ) {
        onClose();
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        event.stopPropagation();
        onClose();
        triggerRef.current?.focus();
      }
    };
    document.addEventListener('mousedown', handleClickOutside);
    document.addEventListener('keydown', handleKeyDown, true);
    return () => {
      document.removeEventListener('mousedown', handleClickOutside);
      document.removeEventListener('keydown', handleKeyDown, true);
    };
  }, [isOpen, onClose, triggerRef, panelRef]);

  if (!isOpen) return null;

  const openSettings = () => {
    onClose();
    promptBar.readState().navigateToSettings(connectTargetSection);
  };

  const selectRoute = (id: string) => {
    onSelectModel(id);
    onClose();
    triggerRef.current?.focus();
  };
  const chooseModel = (modelId: string) => {
    if (pickerModelRoutes(channelModels, modelId).length > 1) {
      setRouteChoice(modelId);
      return;
    }
    selectRoute(pickerSelectionId(channelModels, modelId, selectedModelId));
  };
  const routeOptions = routeChoice ? pickerModelRoutes(channelModels, routeChoice) : [];

  const routeBrands = pickerProviderBrands(routeOptions.map(route => route.provider));

  const panel = (
    <div
      ref={panelRef}
      id={dialogId}
      style={panelStyle}
      role="dialog"
      aria-label={dialogLabel ?? t('common.selectModel')}
      onMouseDown={event => event.stopPropagation()}
      onClick={event => event.stopPropagation()}
      onWheel={event => event.stopPropagation()}
      onKeyDown={event => {
        event.stopPropagation();
        const choices = Array.from(event.currentTarget.querySelectorAll<HTMLElement>('button:not(:disabled), [role="button"]'));
        const index = choices.indexOf(document.activeElement as HTMLElement);
        if (index < 0) return;
        if (event.key === 'Tab') {
          if (event.shiftKey ? index === 0 : index === choices.length - 1) {
            event.preventDefault();
            onClose();
            triggerRef.current?.focus();
          }
          return;
        }
        if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
        event.preventDefault();
        choices[(index + (event.key === 'ArrowDown' ? 1 : choices.length - 1)) % choices.length]?.focus();
      }}
      className={`fixed ${
        opensUp ? 'origin-bottom' : 'origin-top'
      } overflow-y-auto rounded-2xl border border-slate-200/90 bg-white/95 text-slate-900 shadow-[0_20px_50px_rgba(0,0,0,0.12)] backdrop-blur-xl [scrollbar-width:none] [&::-webkit-scrollbar]:hidden dark:border-white/10 dark:bg-[#18191c]/95 dark:text-slate-100 dark:shadow-[0_20px_50px_rgba(0,0,0,0.45)] z-[10010] animate-fade-in p-1.5 text-left select-none`}
    >
      <ChannelProviderFilterHeader
        fixedChannels={fixedChannels}
        activeChannel={activeChannel}
        onSelectChannel={(name) => {
          selectChannel(name);
          setRouteChoice(null);
        }}
        providers={providersForChannel}
        activeProvider={activeProvider}
        onSelectProvider={(provider) => {
          selectProvider(provider);
          setRouteChoice(null);
        }}
      />
      <div className="space-y-1 py-0.5">
        {routeOptions.length > 1 ? (
          <>
            <button type="button" autoFocus onClick={() => setRouteChoice(null)} className="flex w-full items-center gap-1.5 rounded-xl px-2.5 py-2 text-xs text-slate-500 hover:bg-slate-50 dark:text-slate-400 dark:hover:bg-white/5">
              <ChevronLeft className="h-3.5 w-3.5" /> {t('promptBar.chooseRoute')}
            </button>
            {routeOptions.map((route) => (
              <button key={route.id} type="button" aria-pressed={route.id === selectedModelId} onClick={() => selectRoute(route.id)}
                className="w-full rounded-xl px-2.5 py-2 text-left text-sm [overflow-wrap:anywhere] hover:bg-slate-50 aria-pressed:bg-slate-100 dark:hover:bg-white/5 dark:aria-pressed:bg-white/10">
                {findConfiguredModalityModel(route.id)?.useGlobalChannel
                  ? t('settings.modality.globalDefaultChannel')
                  : routeBrands.get(route.provider || '')?.label || getModelDisplayName(route.upstreamId || route.id) || route.name || route.upstreamId}
              </button>
            ))}
          </>
        ) : generationSections.length === 0 ? (
          <ChannelEmptyConnectState
            activeChannel={activeChannel}
            onSwitchChannel={(channel) => {
              selectChannel(channel);
              setRouteChoice(null);
            }}
            onConnect={openSettings}
          />
        ) : (
          generationSections.map((section, sectionIndex) => {
            const visibleRows = section.rows.filter((row) => !row.isArchived);
            if (!visibleRows.length) return null;
            return (
              <div key={section.vendorId} className={`space-y-0.5 ${sectionIndex > 0 ? 'pt-1.5' : ''}`}>
                {visibleRows.map((row) => (
                  <ModelRow
                    key={row.rowId}
                    row={row}
                    names={names}
                    modalityKind={modalityKind}
                    matchesSelection={matchesSelection}
                    expanded={expandedRowId === row.rowId}
                    onToggle={() => setExpandedRowId((current) => current === row.rowId ? null : row.rowId)}
                    onSelect={chooseModel}
                  />
                ))}
              </div>
            );
          })
        )}
      </div>
    </div>
  );
  const dialogHost = triggerRef.current?.closest('dialog[open]');
  const portalTarget = dialogHost || (typeof document !== 'undefined' ? document.body : null);
  return portalTarget ? createPortal(panel, portalTarget) : panel;
}
