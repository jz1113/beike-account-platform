import { useLayoutEffect, useRef, type RefObject } from 'react';
import { Check, ChevronDown } from 'lucide-react';
import { useI18n } from '@client/shared/i18n';
import { densityComposerPill } from '@client/shared/ui/layoutClasses';
import type { QuickGenMode } from '@shared/domain/media/depthVideo';

interface PromptBarModeSelectorProps {
  isUp: boolean;
  quickGenMode: QuickGenMode;
  isOpen: boolean;
  onToggle: () => void;
  menuRef: RefObject<HTMLDivElement | null>;
  modeButtonClass: string;
  onSelectMode: (mode: QuickGenMode) => void;
}

export function PromptBarModeSelector({
  isUp,
  quickGenMode,
  isOpen,
  onToggle,
  menuRef,
  modeButtonClass,
  onSelectMode,
}: PromptBarModeSelectorProps) {
  const { t } = useI18n();
  const trigger = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    if (isOpen) menuRef.current?.querySelector<HTMLElement>('[aria-pressed="true"]')?.focus();
  }, [isOpen, menuRef]);

  return (
    <div className="relative" ref={menuRef} onKeyDown={event => {
      if (!isOpen) return;
      if (event.key === 'Escape') {
        trigger.current?.focus();
        return;
      }
      if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
      event.preventDefault();
      const choices = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[aria-pressed]'));
      const index = choices.indexOf(document.activeElement as HTMLButtonElement);
      choices[(index + (event.key === 'ArrowDown' ? 1 : choices.length - 1)) % choices.length]?.focus();
    }}>
      <button
        type="button"
        ref={trigger}
        aria-expanded={isOpen}
        onClick={onToggle}
        className={`${densityComposerPill} rounded-full flex items-center gap-1.5 transition-all cursor-pointer border-0 shrink-0 ${modeButtonClass}`}
      >
        <span className="text-[13.5px] sm:text-[14px] xl:text-[14.5px]">{t(`promptBar.modes.${quickGenMode}`)}</span>
        <ChevronDown
          className={`w-3.5 h-3.5 opacity-60 ml-0.5 transition-transform duration-200 ${
            isOpen ? 'rotate-180' : ''
          }`}
        />
      </button>

      {/* 模式切换菜单 */}
      {isOpen && (
        <div
          className={`absolute left-0 ${
            isUp ? 'bottom-full mb-2 origin-bottom-left' : 'top-full mt-2 origin-top-left'
          } w-44 rounded-2xl bg-white dark:bg-[#18191c]/95 dark:backdrop-blur-xl border border-slate-200/90 dark:border-white/10 shadow-[0_16px_40px_rgba(0,0,0,0.12)] p-1.5 z-50 animate-fade-in text-left space-y-0.5 select-none text-slate-900 dark:text-slate-100`}
        >
          {(['collect', 'agent', 'video', 'image', 'audio'] as const).map(mode => (
            <button
              key={mode}
              type="button"
              aria-pressed={quickGenMode === mode}
              onClick={() => {
                onSelectMode(mode);
                trigger.current?.focus();
              }}
              className={`w-full px-3 py-2 rounded-xl text-left transition-colors cursor-pointer flex items-center justify-between group ${
                quickGenMode === mode
                  ? 'bg-slate-100/90 dark:bg-white/15 text-slate-950 dark:text-white font-semibold'
                  : 'text-slate-800 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-white/10'
              }`}
            >
              <span className="text-[13.5px] font-medium text-slate-900 dark:text-white">
                {t(`promptBar.modes.${mode}`)}
              </span>
              {quickGenMode === mode && <Check className="w-4 h-4 text-slate-900 dark:text-white stroke-[2.2]" />}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
