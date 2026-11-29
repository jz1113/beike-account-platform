import { skillDisplayDescription } from '@shared/domain/assistant/skills/skillDisplay';
import type { AssistantSkill } from '@shared/domain/assistant/skills/types';

export function skillShortcutOptions(skills: readonly AssistantSkill[], query: string): AssistantSkill[] {
  const term = query.trim().toLowerCase();
  if (!term) return skills.slice(0, 24);

  return skills.map(skill => {
    const names = [skill.displayName ?? '', skill.name, skill.id].map(name => name.toLowerCase());
    const nameRank = names.includes(term) ? 0 : names.some(name => name.startsWith(term)) ? 1 : 2;
    if (names.some(name => name.includes(term))) return { skill, rank: nameRank };
    const description = `${skillDisplayDescription(skill)} ${skill.description}`.toLowerCase();
    return { skill, rank: description.includes(term) ? 3 : -1 };
  }).filter(({ rank }) => rank >= 0)
    .sort((left, right) => left.rank - right.rank)
    .slice(0, 24)
    .map(({ skill }) => skill);
}
