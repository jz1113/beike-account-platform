import {
  parseCreationSkillOverridesFromPrompt,
  resolveCreationSkillOptionDisplay,
  type CreationSkillSlot,
} from '@client/shared/skills/model/creationSkillModifiers';
import { stripSkillPromptDirectives } from '@client/shared/skills/model/creationSkillFlows';
import { useI18n } from '@client/shared/i18n';
import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import { Check, ChevronDown, RotateCcw, SlidersHorizontal, X } from 'lucide-react';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { usePromptBarPopoverLayout } from '../hooks/usePromptBarPopoverLayout';

export interface PromptBarSkillSlotsProps {
  skillTitle: string;
  slots: CreationSkillSlot[];
  quickPrompt: string;
  onUpdatePrompt: (nextPrompt: string) => void;
  isUp?: boolean;
  variant?: 'promptBar' | 'assistant';
  onOpenChange?: (open: boolean) => void;
}

const OPTION_ACTIVE_CLASS =
  'bg-white font-medium text-slate-900 shadow-xs ring-1 ring-black/[0.04] dark:bg-white/[0.15] dark:text-white dark:ring-white/[0.08]';
const OPTION_IDLE_CLASS =
  'text-slate-600 hover:bg-white/60 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-white/[0.07] dark:hover:text-white';

function SelectSlotSection({
  slot,
  value,
  onChange,
}: {
  slot: CreationSkillSlot;
  value: string;
  onChange: (nextValue: string) => void;
}) {
  const options = slot.options ?? [];
  const activeOption = options.includes(value) ? value : slot.defaultValue;
  const activeDisplay = resolveCreationSkillOptionDisplay(activeOption);
  const isCompactSegmented = options.length <= 3;
  const isMatrixGrid = options.length > 5;

  return (
    <section aria-label={slot.label}>
      <div className="mb-2 flex items-center justify-between gap-2 px-0.5">
        <span className="text-xs font-medium text-slate-500 dark:text-slate-400">
          {slot.label}
        </span>
      </div>

      {isCompactSegmented ? (
        <div
          role="radiogroup"
          aria-label={slot.label}
          className="grid gap-1 rounded-2xl bg-slate-100/85 p-1 dark:bg-white/[0.06]"
          style={{ gridTemplateColumns: `repeat(${Math.max(options.length, 1)}, minmax(0, 1fr))` }}
        >
          {options.map((option) => {
            const selected = activeOption === option;
            const display = resolveCreationSkillOptionDisplay(option);
            return (
              <button
                key={option}
                type="button"
                role="radio"
                aria-checked={selected}
                onClick={() => onChange(option)}
                className={`rounded-xl px-2 py-1.5 text-center text-[12px] leading-4 transition-all cursor-pointer ${
                  selected ? OPTION_ACTIVE_CLASS : OPTION_IDLE_CLASS
                }`}
              >
                <span className="block truncate">{display.label}</span>
              </button>
            );
          })}
        </div>
      ) : isMatrixGrid ? (
        <div
          role="radiogroup"
          aria-label={slot.label}
          className="grid grid-cols-2 gap-1 rounded-2xl bg-slate-100/85 p-1.5 dark:bg-white/[0.06]"
        >
          {options.map((option) => {
            const selected = activeOption === option;
            const display = resolveCreationSkillOptionDisplay(option);
            return (
              <button
                key={option}
                type="button"
                role="radio"
                aria-checked={selected}
                onClick={() => onChange(option)}
                className={`flex items-center justify-between gap-1.5 rounded-xl px-2.5 py-1.5 text-left text-[12px] leading-4 transition-all cursor-pointer ${
                  selected ? OPTION_ACTIVE_CLASS : OPTION_IDLE_CLASS
                }`}
              >
                <span className="min-w-0 truncate">{display.label}</span>
                {selected && <Check className="h-3.5 w-3.5 shrink-0 text-slate-900 dark:text-white" />}
              </button>
            );
          })}
        </div>
      ) : (
        <div
          role="radiogroup"
          aria-label={slot.label}
          className="flex flex-wrap gap-1 rounded-2xl bg-slate-100/85 p-1 dark:bg-white/[0.06]"
        >
          {options.map((option) => {
            const selected = activeOption === option;
            const display = resolveCreationSkillOptionDisplay(option);
            return (
              <button
                key={option}
                type="button"
                role="radio"
                aria-checked={selected}
                onClick={() => onChange(option)}
                className={`flex-auto whitespace-nowrap rounded-xl px-2.5 py-1.5 text-center text-[12px] leading-4 transition-all cursor-pointer ${
                  selected ? OPTION_ACTIVE_CLASS : OPTION_IDLE_CLASS
                }`}
              >
                {display.label}
              </button>
            );
          })}
        </div>
      )}

      {activeDisplay.description && (
        <p className="mt-1.5 px-1 text-[11px] leading-relaxed text-slate-400 dark:text-slate-500">
          {activeDisplay.description}
        </p>
      )}
    </section>
  );
}

function TextSlotSection({
  slot,
  value,
  deleteLabel,
  onChange,
}: {
  slot: CreationSkillSlot;
  value: string;
  deleteLabel: string;
  onChange: (nextValue: string) => void;
}) {
  return (
    <section aria-label={slot.label}>
      <div className="mb-1.5 flex items-center justify-between gap-2 px-0.5">
        <span className="text-xs font-medium text-slate-500 dark:text-slate-400">
          {slot.label}
        </span>
      </div>
      <div className="relative">
        <input
          type="text"
          value={value}
          onChange={(event) => onChange(event.target.value)}
          placeholder={slot.placeholder}
          className="w-full rounded-xl border border-slate-200/80 bg-slate-100/70 px-3 py-2 pr-8 text-[12.5px] text-slate-900 placeholder:text-slate-400 transition-colors focus:border-slate-400 focus:bg-white focus:outline-none dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-white dark:placeholder:text-slate-500 dark:focus:border-white/25 dark:focus:bg-white/[0.08]"
        />
        {value && (
          <button
            type="button"
            onClick={() => onChange('')}
            aria-label={`${slot.label} · ${deleteLabel}`}
            className="absolute right-2 top-1/2 -translate-y-1/2 rounded-full p-1 text-slate-400 hover:bg-slate-200/70 hover:text-slate-700 dark:hover:bg-white/10 dark:hover:text-white cursor-pointer"
          >
            <X className="h-3 w-3" />
          </button>
        )}
      </div>
      {slot.hint && (
        <p className="mt-1.5 px-1 text-[11px] leading-relaxed text-slate-400 dark:text-slate-500">
          {slot.hint}
        </p>
      )}
    </section>
  );
}

/**
 * 创作参数设定浮层：
 * 将高级控制集中在干净的弹出面板中，参数覆盖由独立状态承载，不向可见输入框注入【强指令】模板文本。
 */
export function PromptBarSkillSlots({
  skillTitle,
  slots,
  quickPrompt,
  onUpdatePrompt,
  isUp = false,
  variant = 'promptBar',
  onOpenChange,
}: PromptBarSkillSlotsProps) {
  const promptBar = usePromptBarBindings();
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const buttonRef = useRef<HTMLButtonElement>(null);
  const panelId = useId();
  const isAssistant = variant === 'assistant';
  const panelWidth = isAssistant ? 368 : 448;
  const { panelRef, opensUp, panelStyle } = usePromptBarPopoverLayout(
    open,
    isUp,
    buttonRef,
    panelWidth,
    540,
    false,
    true,
    {
      align: 'start',
      gap: 10,
      verticalBoundarySelector: !isAssistant && !isUp ? '[data-prompt-composer]' : undefined,
    },
  );

  const storeOverrides = promptBar.useSelection((state) => state.creationSkillOverrides);
  const setStoreOverrides = promptBar.useSelection((state) => state.setCreationSkillOverrides);

  const parsedFromPrompt = useMemo(
    () => parseCreationSkillOverridesFromPrompt(quickPrompt, slots),
    [quickPrompt, slots],
  );

  const overrides = useMemo<Record<string, string>>(() => {
    const resolved: Record<string, string> = {};
    for (const slot of slots) {
      const storeVal = (storeOverrides[slot.id] ?? '').trim();
      if (storeVal) {
        resolved[slot.id] = storeVal;
        continue;
      }
      const promptVal = (parsedFromPrompt[slot.id] ?? '').trim();
      if (promptVal) {
        resolved[slot.id] = promptVal;
        continue;
      }
      if (slot.kind === 'select') {
        resolved[slot.id] = slot.defaultValue;
      }
    }
    return resolved;
  }, [slots, storeOverrides, parsedFromPrompt]);

  const modifiedCount = useMemo(
    () =>
      slots.filter((slot) => {
        const value = (overrides[slot.id] ?? '').trim();
        return Boolean(value && value !== slot.defaultValue);
      }).length,
    [slots, overrides],
  );

  useEffect(() => {
    onOpenChange?.(open);
  }, [open, onOpenChange]);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Node | null;
      if (!target) return;
      if (buttonRef.current?.contains(target) || panelRef.current?.contains(target)) return;
      setOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.stopPropagation();
        setOpen(false);
        buttonRef.current?.focus();
      }
    };
    document.addEventListener('pointerdown', onPointerDown, true);
    document.addEventListener('keydown', onKeyDown, true);
    return () => {
      document.removeEventListener('pointerdown', onPointerDown, true);
      document.removeEventListener('keydown', onKeyDown, true);
    };
  }, [open, panelRef]);

  useEffect(() => {
    setOpen(false);
  }, [skillTitle]);

  const commitOverrides = (nextRaw: Record<string, string>) => {
    const cleanOverrides: Record<string, string> = {};
    for (const slot of slots) {
      const value = (nextRaw[slot.id] ?? '').trim();
      if (value && value !== slot.defaultValue) {
        cleanOverrides[slot.id] = value;
      }
    }
    setStoreOverrides(cleanOverrides);

    // 若输入框此前残留旧版【强指令】文本，自动净化为干净草稿，避免污染用户视野
    if (quickPrompt.includes('【强指令·')) {
      const stripped = stripSkillPromptDirectives(quickPrompt);
      onUpdatePrompt(stripped ? `#[skill:${skillTitle}] ${stripped}` : `#[skill:${skillTitle}]`);
    }
  };

  const resetAll = () => {
    commitOverrides({});
  };

  const portalRoot =
    typeof document === 'undefined'
      ? null
      : (buttonRef.current?.closest('dialog[open]') as HTMLElement | null) || document.body;

  const triggerClass = isAssistant
    ? `inline-flex h-7 items-center gap-1 rounded-lg px-2 text-xs font-medium whitespace-nowrap transition-colors cursor-pointer ${
        open
          ? 'bg-neutral-900/8 text-neutral-900 dark:bg-white/15 dark:text-white'
          : modifiedCount > 0
            ? 'bg-neutral-900/5 text-neutral-900 hover:bg-neutral-900/10 dark:bg-white/10 dark:text-white'
            : 'text-neutral-600 hover:bg-neutral-900/5 hover:text-neutral-900 dark:text-neutral-300 dark:hover:bg-white/10 dark:hover:text-white'
      }`
    : `relative flex h-7 shrink-0 items-center gap-1.5 rounded-lg px-2 text-xs font-medium whitespace-nowrap transition-colors cursor-pointer ${
        open
          ? 'bg-slate-900/[0.08] text-slate-900 dark:bg-white/[0.15] dark:text-white'
          : modifiedCount > 0
            ? 'bg-slate-900/[0.045] text-slate-900 hover:bg-slate-900/[0.08] dark:bg-white/[0.08] dark:text-white dark:hover:bg-white/[0.13]'
            : 'text-slate-600 hover:bg-slate-100/80 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-white/[0.08] dark:hover:text-white'
      }`;

  const popover = open && portalRoot ? (
    createPortal(
      <div
        ref={panelRef}
        id={panelId}
        role="dialog"
        aria-label={t('promptBar.creationSettings')}
        style={panelStyle}
        className={`fixed z-[130] overflow-x-hidden overflow-y-auto overscroll-contain rounded-3xl border border-slate-200/80 bg-white/95 p-4 text-slate-900 shadow-[0_20px_50px_rgba(0,0,0,0.12)] backdrop-blur-2xl scrollbar-none dark:border-white/[0.1] dark:bg-[#18191c]/95 dark:text-slate-100 dark:shadow-[0_24px_60px_rgba(0,0,0,0.5)] sm:p-5 ${
          opensUp ? 'origin-bottom-left' : 'origin-top-left'
        }`}
      >
        {slots.length > 1 && (
          <div className="flex items-center justify-between gap-3 border-b border-slate-100 pb-3 dark:border-white/[0.07]">
            <div className="flex min-w-0 items-center gap-2">
              <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-lg bg-slate-100 text-slate-700 dark:bg-white/[0.08] dark:text-slate-200">
                <SlidersHorizontal className="h-3.5 w-3.5" />
              </span>
              <span className="truncate text-[13.5px] font-semibold tracking-tight text-slate-900 dark:text-white">
                {skillTitle}
              </span>
            </div>
            {modifiedCount > 0 && (
              <button
                type="button"
                onClick={resetAll}
                className="inline-flex shrink-0 items-center gap-1 rounded-full px-2.5 py-1 text-[11px] font-medium text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-white/[0.08] dark:hover:text-white cursor-pointer"
              >
                <RotateCcw className="h-3 w-3" />
                <span>{t('promptBar.resetDefaults')}</span>
              </button>
            )}
          </div>
        )}

        <div className={slots.length > 1 ? 'space-y-4 pt-3.5' : undefined}>
          {slots.map((slot) =>
            slot.kind === 'select' && slot.options?.length ? (
              <SelectSlotSection
                key={slot.id}
                slot={slot}
                value={overrides[slot.id] ?? slot.defaultValue}
                onChange={(nextValue) =>
                  commitOverrides({ ...overrides, [slot.id]: nextValue })
                }
              />
            ) : (
              <TextSlotSection
                key={slot.id}
                slot={slot}
                value={overrides[slot.id] ?? ''}
                deleteLabel={t('common.delete')}
                onChange={(nextValue) =>
                  commitOverrides({ ...overrides, [slot.id]: nextValue })
                }
              />
            ),
          )}
        </div>
      </div>,
      portalRoot,
    )
  ) : null;

  return (
    <>
      <button
        ref={buttonRef}
        type="button"
        onClick={() => setOpen((value) => !value)}
        aria-expanded={open}
        aria-controls={open ? panelId : undefined}
        title={t('promptBar.creationSettingsFor', { skill: skillTitle })}
        className={triggerClass}
      >
        <SlidersHorizontal className="h-3.5 w-3.5 shrink-0 opacity-85" />
        <span>{t('promptBar.creationSettings')}</span>
        {modifiedCount > 0 && !open && (
          <span
            aria-hidden="true"
            className="h-1.5 w-1.5 shrink-0 rounded-full bg-slate-900 dark:bg-white"
          />
        )}
        <ChevronDown
          className={`h-3 w-3 shrink-0 opacity-55 transition-transform duration-150 ${
            open ? 'rotate-180 opacity-85' : ''
          }`}
        />
      </button>
      {popover}
    </>
  );
}
