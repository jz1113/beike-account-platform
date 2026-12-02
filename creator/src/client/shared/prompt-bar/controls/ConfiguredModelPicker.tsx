import { modelRouteLabel } from '@shared/domain/models/modelCatalog';
import { useMemo, useRef, useState } from 'react';
import { ChevronDown, ChevronUp } from 'lucide-react';
import { listModelChannels } from '@client/shared/models/channelPickerFilter';
import { upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { selectedTextModel } from '@client/shared/models/modelSelection';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import type { ReasoningEffort } from '@shared/domain/assistant/reasoning';
import { CUSTOM_PICKER_CHANNEL, isPlatformCloudRoute, isPlatformPickerProvider } from '@shared/domain/models/platformRelayCatalog';
import { isPlatformEnterpriseMode } from '@client/shared/models/platformCatalog';
import { hasPlatformRelayCatalog } from '@client/shared/models/platformCatalog';
import { upstreamModelId } from '@shared/domain/models/workflowModels';
import type { PreferenceModelItem } from '../hooks/usePromptBarWorkflowModels';
import {
  menuLabelForModel,
  PromptBarModelPickerModal,
} from './PromptBarModelPickerModal';
import { PromptBarReasoningPill } from './PromptBarReasoningPill';

export interface ConfiguredModelPickerOption {
  id: string;
  name?: string;
  shortName?: string;
  provider?: string;
  upstreamId?: string;
  supportedAspectRatios?: string[];
  supportedResolutions?: string[];
  supportedDurations?: number[];
}

export interface ConfiguredModelPickerProps {
  options: readonly ConfiguredModelPickerOption[];
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
  ariaLabel: string;
  modalityKind?: 'chat' | 'image' | 'video' | 'audio';
  isUp?: boolean;
  emptyLabel?: string;
  className?: string;
  variant?: 'default' | 'agent';
  showReasoning?: boolean;
  reasoningValue?: ReasoningEffort;
  onReasoningChange?: (effort: ReasoningEffort) => void;
}

function splitModelNameAndChannel(rawName: string, explicitProvider?: string) {
  const parts = rawName.split(' · ').map((part) => part.trim()).filter(Boolean);
  const name = parts[0] || rawName.trim();
  const inferredChannel = parts.length > 1 ? parts.slice(1).join(' · ') : '';
  const provider = explicitProvider?.trim() || inferredChannel || undefined;
  return { name, provider };
}

function modalityKindFallback(id: string, modalityKind: 'chat' | 'image' | 'video' | 'audio'): string {
  if (modalityKind === 'image' || modalityKind === 'video') {
    return upstreamModalityModelId(modalityKind, id) || upstreamModelId(id);
  }
  const resolved = selectedTextModel(id).modelId;
  return (resolved ? upstreamModelId(resolved) : upstreamModelId(id)).replace(/^deepseek:/, '');
}

export function toPreferenceModelItems(
  options: readonly ConfiguredModelPickerOption[],
  desc: string,
  modalityKind: 'chat' | 'image' | 'video' | 'audio' = 'chat',
): PreferenceModelItem[] {
  return options.map((option) => {
    const rawName = option.name || option.shortName || option.id;
    const { name, provider } = splitModelNameAndChannel(rawName, option.provider);
    const resolvedUpstream = option.upstreamId
      || (modalityKindFallback(option.id, modalityKind) || upstreamModelId(option.id));
    return {
      id: option.id,
      name,
      desc,
      ...(provider ? { provider } : {}),
      ...(option.supportedAspectRatios ? { supportedAspectRatios: option.supportedAspectRatios } : {}),
      ...(option.supportedResolutions ? { supportedResolutions: option.supportedResolutions } : {}),
      ...(option.supportedDurations ? { supportedDurations: option.supportedDurations } : {}),
      upstreamId: resolvedUpstream,
    };
  });
}

export function ConfiguredModelPicker({
  options,
  value,
  onChange,
  disabled = false,
  ariaLabel,
  modalityKind = 'chat',
  isUp = false,
  emptyLabel = '未配置模型',
  className = '',
  variant = 'default',
  showReasoning = false,
  reasoningValue,
  onReasoningChange,
}: ConfiguredModelPickerProps) {
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);

  const models = useMemo(
    () => toPreferenceModelItems(options, ariaLabel, modalityKind),
    [options, ariaLabel, modalityKind],
  );
  const channels = useMemo(() => listModelChannels(models, modalityKind), [models, modalityKind]);
  const showChatProviderBadge = modalityKind === 'chat' && (channels.length > 1 || listModelChannels(models).length > 1);
  const selected = useMemo(
    () => models.find((item) => item.id === value || item.upstreamId === value) || (!value ? models[0] : undefined),
    [models, value],
  );
  const upstream = selected?.upstreamId || selected?.id || '';
  const label = selected ? menuLabelForModel(upstream, selected.name, modalityKind) : value ? `模型不可用 · ${value}` : emptyLabel;
  const isDisabled = disabled || models.length === 0;
  const isAgent = variant === 'agent';

  return (
    <div className={`relative flex min-w-0 items-center ${showReasoning ? 'gap-1' : ''}`}>
      <button
        ref={triggerRef}
        type="button"
        disabled={isDisabled}
        aria-haspopup="listbox"
        aria-expanded={open && !isDisabled}
        aria-label={ariaLabel}
        title={[label, upstream, modelRouteLabel(upstream), selected?.provider].filter(Boolean).join(' · ')}
        onClick={() => setOpen((current) => !current)}
        className={isAgent
          ? `flex min-h-8 max-w-[220px] min-w-0 cursor-pointer items-center gap-1 rounded-lg px-2 text-[13px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${
            open && !isDisabled
              ? 'bg-slate-100 text-slate-900 dark:bg-white/10 dark:text-white'
              : 'text-slate-800 hover:bg-slate-100 dark:text-slate-100 dark:hover:bg-white/10'
          } ${className}`
          : `flex min-h-10 w-full min-w-0 cursor-pointer items-center justify-between gap-2 rounded-xl border bg-white/95 px-3 text-xs font-semibold text-slate-800 shadow-2xs transition-all disabled:cursor-not-allowed disabled:opacity-50 dark:bg-[#1B1C20]/95 dark:text-slate-100 ${
            open && !isDisabled
              ? 'border-indigo-400 ring-2 ring-indigo-500/15 dark:border-indigo-400/60'
              : 'border-slate-200/90 hover:border-indigo-300 dark:border-white/10 dark:hover:border-indigo-400/40'
          } ${className}`}
      >
        {isAgent ? (
          <>
            {(upstream || value) && (
              <ModelIcon modelId={upstream || value} monochrome className="h-3.5 w-3.5 shrink-0 object-contain" />
            )}
            <span className="min-w-0 whitespace-normal leading-tight [overflow-wrap:anywhere]">{label}</span>
            {hasPlatformRelayCatalog()
              && !isPlatformEnterpriseMode()
              && Boolean(selected?.id || value)
              && !isPlatformCloudRoute(selected?.id || value)
              && !isPlatformPickerProvider(selected?.provider) && (
              <span className="shrink-0 rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium leading-none text-slate-500 dark:bg-white/[0.08] dark:text-zinc-300">
                {CUSTOM_PICKER_CHANNEL}
              </span>
            )}
            {open && !isDisabled ? <ChevronUp className="h-3 w-3 shrink-0" /> : <ChevronDown className="h-3 w-3 shrink-0" />}
          </>
        ) : (
          <>
            <span className="flex min-w-0 items-center gap-2">
              {selected && <ModelIcon modelId={upstream} monochrome className="h-4 w-4 shrink-0" />}
              <span className="min-w-0 whitespace-normal leading-tight [overflow-wrap:anywhere]">{label}</span>
              {hasPlatformRelayCatalog()
                && !isPlatformEnterpriseMode()
                && Boolean(selected?.id || value)
                && !isPlatformCloudRoute(selected?.id || value)
                && !isPlatformPickerProvider(selected?.provider) ? (
                <span className="shrink-0 rounded-md bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-500 dark:bg-white/[0.08] dark:text-zinc-300">
                  {CUSTOM_PICKER_CHANNEL}
                </span>
              ) : modalityKind !== 'image' && modalityKind !== 'video' && selected?.provider && !isPlatformPickerProvider(selected.provider) && (showChatProviderBadge || channels.length > 1) && (
                <span className="hidden shrink-0 rounded-md bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-500 sm:inline dark:bg-white/[0.07] dark:text-slate-400">
                  {selected.provider}
                </span>
              )}
            </span>
            <ChevronDown className={`h-3.5 w-3.5 shrink-0 text-slate-400 transition-transform ${open && !isDisabled ? 'rotate-180' : ''}`} />
          </>
        )}
      </button>
      <PromptBarModelPickerModal
        isOpen={open && !isDisabled}
        onClose={() => setOpen(false)}
        triggerRef={triggerRef}
        isUp={isUp}
        models={models}
        selectedModelId={selected?.id || value}
        modalityKind={modalityKind}
        onSelectModel={(modelId) => {
          onChange(modelId);
          setOpen(false);
        }}
      />
      {showReasoning && modalityKind === 'chat' && (
        <PromptBarReasoningPill
          assistantModel={selected?.id || upstream || value}
          isUp={isUp}
          disabled={isDisabled}
          value={reasoningValue}
          onChange={onReasoningChange}
        />
      )}
    </div>
  );
}
