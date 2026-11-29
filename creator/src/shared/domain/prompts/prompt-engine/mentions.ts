/**
 * GPT Image 2 @mention 解析与规范化：将自定义主体名映射为上游认可的 @图片N 槽位。
 */

export const PROMPT_MENTION_REGEX =
  /(@\["(?:\\.|[^"\\])*","(?:\\.|[^"\\])*"\]|@"(?:\\.|[^"\\])*"|@(?:insp_\d+|图片\d+|视频\d+|主体\d*|模特\d*|[a-zA-Z0-9_\u4e00-\u9fa5.-]+)|\{\{\s*(?:Mixed|Image|图)?\s*\d+\s*\}\})/gi;

export function parseSubjectMention(token: string): { id: string; name: string } | null {
  if (!token.startsWith('@[')) return null;
  try {
    const value: unknown = JSON.parse(token.slice(1));
    if (Array.isArray(value) && value.length === 2 && value.every(item => typeof item === 'string')) {
      return { id: value[0], name: value[1] };
    }
  } catch { /* An incomplete token remains editable text. */ }
  return null;
}

export function formatSubjectMention(id: string, name: string): string {
  return `@${JSON.stringify([id, name])}`;
}

/** Quotes preserve filenames containing spaces or punctuation as one mention. */
function formatPromptMention(name: string): string {
  return /^[a-zA-Z0-9_\u4e00-\u9fa5.-]+$/.test(name) ? `@${name}` : `@${JSON.stringify(name)}`;
}

export function mentionTokenToName(token: string): string {
  const subject = parseSubjectMention(token);
  if (subject) return subject.name;
  if (token.startsWith('@"')) {
    try {
      const name: unknown = JSON.parse(token.slice(1));
      if (typeof name === 'string') return name;
    } catch { /* Incomplete quoted mentions remain plain text. */ }
  }
  return token.replace(/^@/, '').replace(/[{}]/g, '').trim();
}

export function extractPromptMentions(prompt: string): string[] {
  if (!prompt) return [];
  const regex = new RegExp(PROMPT_MENTION_REGEX.source, 'gi');
  const matches: string[] = [];
  let match: RegExpExecArray | null;
  while ((match = regex.exec(prompt)) !== null) {
    matches.push(match[0]);
  }
  return matches;
}

/** A shortcut that replaces the reference pool must also replace its old tokens. */
export function replacePromptReferenceMentions(prompt: string, replacement = ''): string {
  return prompt.replace(new RegExp(PROMPT_MENTION_REGEX.source, 'gi'), () => replacement)
    .replace(/[ \t]{2,}/g, ' ').trim();
}

export function isStandardImageMention(name: string): boolean {
  return /^(?:图片|图)\d+$/i.test(name.trim());
}

export function isGenericSubjectMention(name: string): boolean {
  const lower = name.trim().toLowerCase();
  return ['主体', '模特', '参考图', '商品图', '主图', '人物', '商品', '图片', '图'].includes(lower);
}

function isResolvableSeqMention(name: string, imageCount: number): boolean {
  const match = name.match(/^(?:主体|模特|参考图|商品图|主图|图片|图|insp_|insp)(\d+)$/i);
  if (!match) return false;
  const idx = parseInt(match[1], 10) - 1;
  return idx >= 0 && idx < imageCount;
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

function replaceMentionName(text: string, name: string, slot: string): string {
  if (!name || isStandardImageMention(name)) return text;
  const serialized = formatPromptMention(name);
  if (serialized.startsWith('@"')) {
    text = text.replace(new RegExp(escapeRegExp(serialized), 'gi'), slot);
  }
  const escaped = escapeRegExp(name);
  const pattern = new RegExp(`@${escaped}(?![a-zA-Z0-9_\\u4e00-\\u9fa5.-])`, 'gi');
  let next = text.replace(pattern, slot);
  const nameNoExt = name.replace(/\.[^/.]+$/, '');
  if (nameNoExt && nameNoExt !== name) {
    const patternNoExt = new RegExp(
      `@${escapeRegExp(nameNoExt)}(?![a-zA-Z0-9_\\u4e00-\\u9fa5.-])`,
      'gi',
    );
    next = next.replace(patternNoExt, slot);
  }
  return next;
}

/**
 * 将 orderedMentionNames[i] 对应的 @ 名改写为 @图片{i+1}，保留已有 @图片N 不变。
 */
export function normalizeReferenceMentions(
  prompt: string,
  orderedMentionNames: string[],
): string {
  if (!prompt || orderedMentionNames.length === 0) return prompt;
  let text = prompt;
  orderedMentionNames.forEach((name, idx) => {
    if (!name) return;
    const slot = `@图片${idx + 1}`;
    text = replaceMentionName(text, name, slot);
  });
  return text.replace(new RegExp(PROMPT_MENTION_REGEX.source, 'gi'), token => {
    if (parseSubjectMention(token)) return token;
    const name = mentionTokenToName(token);
    if (isGenericSubjectMention(name)) return '@图片1';
    const sequence = name.match(/^(?:主体|模特|参考图|商品图|主图|图|insp_?|image|img|mixed\s*)(\d+)$/i);
    return sequence ? `@图片${Number(sequence[1])}` : token;
  });
}

/**
 * 找出 prompt 中无法映射到参考图列表的 @mention（用于提交前校验）。
 */
export function findUnresolvedMentions(
  prompt: string,
  orderedMentionNames: string[],
): string[] {
  if (!prompt) return [];
  const resolved = new Set<string>();
  orderedMentionNames.forEach((name, idx) => {
    if (name) {
      resolved.add(name.toLowerCase());
      resolved.add(name.replace(/\.[^/.]+$/, '').toLowerCase());
    }
    resolved.add(`图片${idx + 1}`);
    resolved.add(`图${idx + 1}`);
  });

  const unresolved: string[] = [];
  for (const token of extractPromptMentions(prompt)) {
    const name = mentionTokenToName(token);
    if (!name) continue;
    if (parseSubjectMention(token)) {
      unresolved.push(name);
      continue;
    }
    if (isStandardImageMention(name)) {
      const index = Number(name.match(/\d+$/)?.[0]);
      if (index >= 1 && index <= orderedMentionNames.length) continue;
      unresolved.push(name);
      continue;
    }
    if (isGenericSubjectMention(name)) {
      if (orderedMentionNames.length > 0) continue;
      unresolved.push(name);
      continue;
    }
    if (isResolvableSeqMention(name, orderedMentionNames.length)) continue;
    const key = name.toLowerCase();
    const keyNoExt = name.replace(/\.[^/.]+$/, '').toLowerCase();
    if (!resolved.has(key) && !resolved.has(keyNoExt)) {
      unresolved.push(name);
    }
  }
  return [...new Set(unresolved)];
}
