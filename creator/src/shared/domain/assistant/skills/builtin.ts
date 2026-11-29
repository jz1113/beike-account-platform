import packages from './compiledSkillPackages.json';
import type { AssistantSkill } from './types';

/** 内置技能与后端快照由同一份技能包目录生成。 */
export const BUILTIN_ASSISTANT_SKILLS = packages as unknown as AssistantSkill[];

/** @internal 仅供单测使用 */
export function getBuiltinAssistantSkill(id: string): AssistantSkill | undefined {
  return BUILTIN_ASSISTANT_SKILLS.find((s) => s.id === id || s.name === id);
}

function resolveSkillCategory(skill: AssistantSkill): string {
  if (skill.category?.trim()) return skill.category.trim();
  const tag = skill.meta?.tags?.[0]?.trim();
  if (tag) return tag;
  return skill.isBuiltin ? '视觉反推与图像生成' : '个人自定义技能';
}

export function groupAssistantSkillsByCategory(
  skills: AssistantSkill[],
): Array<{ category: string; skills: AssistantSkill[] }> {
  const buckets = new Map<string, AssistantSkill[]>();
  for (const skill of skills) {
    const cat = resolveSkillCategory(skill);
    const list = buckets.get(cat);
    if (list) list.push(skill);
    else buckets.set(cat, [skill]);
  }
  return Array.from(buckets.entries())
    .filter(([, list]) => list.length > 0)
    .map(([category, list]) => ({ category, skills: list }));
}
