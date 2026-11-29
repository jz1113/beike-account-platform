import { useEffect, useId, useMemo, useState, type KeyboardEvent, type RefObject } from 'react';
import { BUILTIN_ASSISTANT_SKILLS, mergeAssistantSkills, type AssistantSkill } from '@shared/domain/assistant/skills';
import { skillActivationPrompt } from '@client/shared/skills/model/creationSkillFlows';
import { skillShortcutOptions } from '@client/shared/skills/model/skillShortcutOptions';
import { usePromptBarBindings } from '../PromptBarProvider';
import { matchSkillReplacement } from '../richPromptTriggers';
import type { RichPromptInputRef } from '../richPromptTypes';

export function usePromptBarSkillShortcut(
  inputRef: RefObject<RichPromptInputRef | null>,
  customSkills: AssistantSkill[],
  enabled: boolean,
) {
  const promptBar = usePromptBarBindings();
  const disabledBuiltinSkillIds = promptBar.useSelection((s) => s.disabledBuiltinSkillIds);
  const listId = useId();
  const [query, setQuery] = useState<string | null>(null);
  const [activeIndex, setActiveIndex] = useState(0);
  const open = enabled && query !== null;
  const options = useMemo(() => {
    if (!open) return [];
    const disabled = new Set(disabledBuiltinSkillIds || []);
    const enabledBuiltins = BUILTIN_ASSISTANT_SKILLS.filter((skill) => !disabled.has(skill.id));
    return skillShortcutOptions(mergeAssistantSkills(customSkills, enabledBuiltins), query);
  }, [customSkills, disabledBuiltinSkillIds, open, query]);
  const selectedIndex = Math.min(activeIndex, Math.max(0, options.length - 1));

  const close = () => setQuery(null);
  useEffect(() => {
    if (!enabled) setQuery(null);
  }, [enabled]);

  const trigger = (nextQuery: string) => {
    if (nextQuery === query) return;
    setQuery(nextQuery);
    setActiveIndex(0);
  };

  const select = (skill: AssistantSkill) => {
    close();
    const state = promptBar.readState();
    const caret = inputRef.current?.getSelectionStart() ?? state.quickPrompt.length;
    const before = state.quickPrompt.slice(0, caret);
    const command = matchSkillReplacement(before)?.[1];
    if (!command) return;
    const draft = before.slice(0, -command.length) + state.quickPrompt.slice(caret);
    state.setQuickGenMode('agent');
    state.setActiveAssistantSkillId(skill.id);
    state.setQuickPrompt(skillActivationPrompt(skill.displayName || skill.name, draft));
    inputRef.current?.focus();
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>): boolean => {
    if (!open) return false;
    const { key } = event;
    const direction = key === 'ArrowDown' ? 1 : key === 'ArrowUp' ? -1 : 0;
    const confirm = !event.shiftKey && (key === 'Enter' || (key === 'Tab' && options.length > 0));
    if (!direction && !confirm && key !== 'Escape') return false;
    event.preventDefault();
    event.stopPropagation();
    if (key === 'Escape') close();
    if (direction && options.length) {
      setActiveIndex((selectedIndex + direction + options.length) % options.length);
    }
    if (confirm && options[selectedIndex]) select(options[selectedIndex]);
    return true;
  };

  return { open, listId, options, selectedIndex, setActiveIndex, trigger, close, select, handleKeyDown };
}
