import { useEffect, useRef } from 'react';
import { useI18n } from '@client/shared/i18n';

export function CanvasPromptPresetMenu({ anchor, onClose, onCopy, onEdit, onView }: {
  anchor: HTMLButtonElement;
  onClose: (restoreFocus: boolean) => void;
  onCopy: () => void;
  onEdit: () => void;
  onView: () => void;
}) {
  const { t } = useI18n();
  const menu = useRef<HTMLDivElement>(null);
  const rect = anchor.getBoundingClientRect();
  const actions = [
    ['copyPrompt', onCopy],
    ['editPrompt', onEdit],
    ['viewPrompt', onView],
  ] as const;
  useEffect(() => {
    const element = menu.current;
    element?.querySelector('button')?.focus({ preventScroll: true });
    function outside(event: PointerEvent) {
      const target = event.target as Node;
      if (!element?.contains(target) && !anchor.contains(target)) onClose(false);
    }
    const close = () => onClose(true);
    document.addEventListener('pointerdown', outside, true);
    document.addEventListener('scroll', close, true);
    window.addEventListener('resize', close);
    return () => {
      document.removeEventListener('pointerdown', outside, true);
      document.removeEventListener('scroll', close, true);
      window.removeEventListener('resize', close);
    };
  }, [anchor, onClose]);

  return (
    <div ref={menu} role="menu" aria-label={t('canvasNodes.presets.actions')}
      style={{ left: Math.max(8, Math.min(rect.right - 128, window.innerWidth - 136)), top: Math.min(rect.bottom + 4, window.innerHeight - 116) }}
      className="fixed z-10 w-32 rounded-xl border border-zinc-200 bg-white p-1 shadow-lg dark:border-white/12 dark:bg-[#292825]"
      onKeyDown={event => {
        if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
        const buttons = [...event.currentTarget.querySelectorAll('button')];
        const index = buttons.indexOf(document.activeElement as HTMLButtonElement);
        event.preventDefault();
        buttons[(index + (event.key === 'ArrowDown' ? 1 : buttons.length - 1)) % buttons.length]?.focus();
      }}>
      {actions.map(([key, run]) => (
        <button key={key} type="button" role="menuitem" onClick={run}
          className="block min-h-8 w-full rounded-lg px-2.5 text-left text-xs hover:bg-zinc-100 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 dark:hover:bg-white/10">
          {t(`canvasNodes.presets.${key}`)}
        </button>
      ))}
    </div>
  );
}
