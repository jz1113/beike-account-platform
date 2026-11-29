import { useEffect, useId, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Check, ChevronDown } from 'lucide-react';
import { useI18n } from '@client/shared/i18n';
import { useAssistantReasoning } from '@client/shared/hooks/useAssistantReasoning';
import { usePromptBarPopoverLayout } from '../hooks/usePromptBarPopoverLayout';
import { loadPromptPreferences, savePromptPreferences } from '../promptBarPreferencesTypes';
import { normalizeReasoningEffort, reasoningCapability } from '@client/shared/models/reasoning';
import { type ReasoningEffort } from '@shared/domain/assistant/reasoning';

interface PromptBarReasoningPillProps {
  assistantModel: string;
  isUp?: boolean;
  disabled?: boolean;
  onOpenChange?: (open: boolean) => void;
  value?: ReasoningEffort;
  onChange?: (effort: ReasoningEffort) => void;
}

export const PromptBarReasoningPill = function PromptBarReasoningPill({
  assistantModel,
  isUp = true,
  disabled = false,
  onOpenChange,
  value: controlledValue,
  onChange: onControlledChange,
}: PromptBarReasoningPillProps) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [storedEffort, setStoredEffort] = useAssistantReasoning(assistantModel);
  const effort = controlledValue ?? storedEffort;
  const panelId = useId();
  const buttonRef = useRef<HTMLButtonElement>(null);
  const { levels } = reasoningCapability(assistantModel);
  const supported = levels.length > 1;
  const isOpen = open && !disabled && supported;
  const { panelRef, opensUp, panelStyle } = usePromptBarPopoverLayout(isOpen, isUp, buttonRef, 152, 240, false, true, { align: 'center' });
  const resolved = normalizeReasoningEffort(assistantModel, effort);
  const label = t(`promptBar.reasoning.levels.${resolved}`);
  const close = () => {
    setOpen(false);
    buttonRef.current?.focus({ preventScroll: true });
  };

  useEffect(() => {
    if (isOpen) panelRef.current?.querySelector<HTMLElement>('[aria-checked="true"]')?.focus({ preventScroll: true });
  }, [isOpen, panelRef, resolved]);

  const persistReasoning = (patch: { reasoningEffort?: ReasoningEffort }) => {
    const prefs = loadPromptPreferences();
    savePromptPreferences({
      ...prefs,
      reasoning: {
        ...prefs.reasoning,
        ...patch,
        modelId: assistantModel || prefs.reasoning.modelId,
      },
    });
  };

  useEffect(() => {
    const prefs = loadPromptPreferences();
    savePromptPreferences({
      ...prefs,
      reasoning: {
        ...prefs.reasoning,
        reasoningEffort: effort,
        modelId: assistantModel || prefs.reasoning.modelId,
      },
    });
  }, [assistantModel, effort]);

  useEffect(() => {
    if (disabled || !supported) setOpen(false);
  }, [disabled, supported]);

  useEffect(() => { onOpenChange?.(isOpen); return () => onOpenChange?.(false); }, [isOpen, onOpenChange]);

  useEffect(() => {
    if (!isOpen) return;
    const handleOutside = (event: MouseEvent) => {
      const target = event.target as Node;
      if (panelRef.current?.contains(target) || buttonRef.current?.contains(target)) return;
      setOpen(false);
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        event.stopPropagation();
        setOpen(false);
        buttonRef.current?.focus({ preventScroll: true });
      }
    };
    document.addEventListener('mousedown', handleOutside);
    document.addEventListener('keydown', handleKeyDown, true);
    return () => {
      document.removeEventListener('mousedown', handleOutside);
      document.removeEventListener('keydown', handleKeyDown, true);
    };
  }, [isOpen, panelRef]);

  if (!supported) return null;

  const panel = isOpen ? (
    <div
      ref={panelRef}
      style={panelStyle}
      id={panelId}
      role="menu"
      aria-label={t('promptBar.reasoning.label')}
      className={`fixed z-[10010] overflow-y-auto rounded-xl border border-slate-200/80 bg-white p-1 text-left shadow-lg dark:border-white/10 dark:bg-[#27282b] dark:text-slate-100 ${opensUp ? 'origin-bottom' : 'origin-top'}`}
    >
      {levels.map((next, index) => (
        <button
          key={next}
          type="button"
          role="menuitemradio"
          aria-checked={next === resolved}
          tabIndex={-1}
          className="flex min-h-8 w-full items-center justify-between gap-2 rounded-lg px-2.5 text-sm text-slate-700 hover:bg-slate-100 focus-visible:bg-slate-100 focus-visible:outline-none aria-checked:bg-slate-100 dark:text-slate-200 dark:hover:bg-white/10 dark:focus-visible:bg-white/10 dark:aria-checked:bg-white/10"
          onClick={() => {
            setStoredEffort(next);
            onControlledChange?.(next);
            persistReasoning({ reasoningEffort: next });
            close();
          }}
          onKeyDown={(event) => {
            const last = levels.length - 1;
            const target = event.key === 'ArrowDown' ? (index + 1) % levels.length
              : event.key === 'ArrowUp' ? (index + last) % levels.length
              : event.key === 'Home' ? 0
              : event.key === 'End' ? last : -1;
            if (target >= 0) {
              event.preventDefault();
              panelRef.current?.querySelectorAll<HTMLButtonElement>('[role="menuitemradio"]')[target]?.focus();
            } else if (event.key === 'Tab') close();
          }}
        >
          {t(`promptBar.reasoning.levels.${next}`)}
          {next === resolved && <Check className="size-3.5" aria-hidden="true" />}
        </button>
      ))}
    </div>
  ) : null;

  const dialogHost = buttonRef.current?.closest('dialog[open]');
  const portalTarget = dialogHost || (typeof document !== 'undefined' ? document.body : null);

  return (
    <div className="relative shrink-0">
      <button
        ref={buttonRef}
        type="button"
        disabled={disabled}
        aria-haspopup="menu"
        aria-controls={isOpen ? panelId : undefined}
        aria-expanded={isOpen}
        aria-label={t('promptBar.reasoning.effort', { level: label })}
        onKeyDown={event => {
          if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
            event.preventDefault();
            setOpen(true);
          }
        }}
        onClick={() => setOpen((current) => !current)}
        className={`flex h-8.5 sm:h-9 shrink-0 cursor-pointer items-center gap-1 rounded-lg px-1.5 text-[13.5px] sm:text-[14px] xl:text-[14.5px] transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${
          isOpen
            ? 'bg-slate-100 text-slate-600 dark:bg-white/10 dark:text-slate-300'
            : 'text-slate-500 hover:bg-slate-100 hover:text-slate-700 dark:text-slate-400 dark:hover:bg-white/10 dark:hover:text-slate-200'
        }`}
        title={t('promptBar.reasoning.current', { level: label })}
      >
        <span>{label}</span>
        <ChevronDown className={`h-3.5 w-3.5 transition-transform ${isOpen ? 'rotate-180' : ''}`} />
      </button>
      {panel && (portalTarget ? createPortal(panel, portalTarget) : panel)}
    </div>
  );
};
