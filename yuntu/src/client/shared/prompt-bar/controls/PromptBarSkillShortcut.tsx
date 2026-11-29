import { useEffect, type RefObject } from 'react';
import { AssistantSkillCardIcon } from '@client/shared/icons/assistant/AssistantIcons';
import { useI18n } from '@client/shared/i18n';
import { skillDisplayDescription } from '@shared/domain/assistant/skills/skillDisplay';
import type { usePromptBarSkillShortcut } from '../hooks/usePromptBarSkillShortcut';
import { usePromptBarPopoverLayout } from '../hooks/usePromptBarPopoverLayout';

export function PromptBarSkillShortcut({
  shortcut, anchorRef, isUp,
}: {
  shortcut: ReturnType<typeof usePromptBarSkillShortcut>;
  anchorRef: RefObject<HTMLElement | null>;
  isUp: boolean;
}) {
  const { t } = useI18n();
  const { panelRef, opensUp, panelStyle } = usePromptBarPopoverLayout(true, isUp, anchorRef, 360, 300);
  const { listId, options, selectedIndex, setActiveIndex, select } = shortcut;
  useEffect(() => {
    panelRef.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' });
  }, [panelRef, options, selectedIndex]);

  return (
    <div
      ref={panelRef}
      style={panelStyle}
      onMouseDown={event => event.preventDefault()}
      className={`absolute z-50 flex w-80 max-w-full flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white p-1.5 text-slate-900 shadow-xl dark:border-white/10 dark:bg-[#18191c] dark:text-slate-100 ${opensUp ? 'bottom-full mb-2' : 'top-full mt-2'}`}
    >
      <div className="flex shrink-0 flex-wrap justify-between gap-x-2 px-2.5 py-1.5 text-[11px] text-slate-500 dark:text-slate-400">
        <span>{t('assistant.slashSkills')}</span>
        <span className="pointer-coarse:hidden">{t('assistant.mentionKeys')}</span>
      </div>
      <div id={listId} role="listbox" aria-label={t('assistant.chooseSkill')} className="min-h-0 overflow-y-auto overscroll-contain">
        {options.map((skill, index) => (
          <button
            key={skill.id}
            id={`${listId}-${index}`}
            type="button"
            role="option"
            tabIndex={-1}
            aria-selected={index === selectedIndex}
            onMouseMove={() => setActiveIndex(index)}
            onClick={() => select(skill)}
            className="flex w-full cursor-pointer items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-left aria-selected:bg-slate-100 dark:aria-selected:bg-white/10"
          >
            <AssistantSkillCardIcon skill={skill} size="sm" className="!h-6 !w-6 shrink-0" />
            <span className="grid min-w-0">
              <span className="truncate text-[13px] font-medium">{skill.displayName || skill.name}</span>
              <span className="truncate text-[11px] text-slate-500 dark:text-slate-400">{skillDisplayDescription(skill)}</span>
            </span>
          </button>
        ))}
      </div>
      {!options.length && <p role="status" className="px-2.5 py-3 text-xs text-slate-500 dark:text-slate-400">{t('assistant.noSkills')}</p>}
    </div>
  );
}
