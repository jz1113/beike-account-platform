import type { SubjectItem } from './promptBarConstants';
import { formatSubjectMention, PROMPT_MENTION_REGEX } from '@shared/domain/prompts/prompt-engine/mentions';
import { createSkillNode, createMentionNode } from "./promptPillNodes";
import type { MentionNodeOptions } from "./promptPillNodes";

export { SKILL_MENTION_REGEX, createSkillNode, formatMentionDisplayLabel, createMentionNode } from "./promptPillNodes";

export type { MentionNodeOptions } from "./promptPillNodes";

export function extractTextFromDOM(container: HTMLElement): string {
  let text = '';
  const traverse = (node: Node) => {
    if (node.nodeType === Node.TEXT_NODE) {
      text += node.textContent || '';
    } else if (node.nodeType === Node.ELEMENT_NODE) {
      const el = node as HTMLElement;
      if (el.hasAttribute('data-skill-name')) {
        text += `#[skill:${el.getAttribute('data-skill-name')}]`;
      } else if (el.hasAttribute('data-mention-name')) {
        const mediaId = el.getAttribute('data-mention-media-id') || '';
        const mentionName = el.getAttribute('data-mention-name') || '';
        text += mediaId ? formatSubjectMention(mediaId, mentionName) : `@${mentionName}`;
      } else if (el.tagName === 'BR') {
        text += '\n';
      } else if (el.tagName === 'DIV' || el.tagName === 'P') {
        if (text.length > 0 && !text.endsWith('\n')) text += '\n';
        el.childNodes.forEach(traverse);
      } else {
        el.childNodes.forEach(traverse);
      }
    }
  };
  container.childNodes.forEach(traverse);
  return text.replace(/\u00A0/g, ' ');
}

function serializeAtomicPill(el: HTMLElement): string | null {
  if (el.hasAttribute('data-skill-name')) {
    return `#[skill:${el.getAttribute('data-skill-name') || ''}]`;
  }
  if (el.hasAttribute('data-mention-name')) {
    const mediaId = el.getAttribute('data-mention-media-id') || '';
    const mentionName = el.getAttribute('data-mention-name') || '';
    return mediaId ? formatSubjectMention(mediaId, mentionName) : `@${mentionName}`;
  }
  return null;
}

export function extractCaretOffsetFromDOM(container: HTMLElement): number {
  const sel = window.getSelection();
  if (!sel || sel.rangeCount === 0 || !container.contains(sel.anchorNode)) {
    return extractTextFromDOM(container).length;
  }
  const range = sel.getRangeAt(0);
  const targetNode = range.startContainer;
  const targetOffset = range.startOffset;
  if (!container.contains(targetNode)) {
    return extractTextFromDOM(container).length;
  }

  let text = '';
  const walkChildren = (parent: Node): boolean => {
    for (let i = 0; i < parent.childNodes.length; i += 1) {
      if (parent === targetNode && i === targetOffset) return true;
      if (walkNode(parent.childNodes[i])) return true;
    }
    return parent === targetNode && targetOffset >= parent.childNodes.length;
  };

  const walkNode = (node: Node): boolean => {
    if (node.nodeType === Node.TEXT_NODE) {
      const content = node.textContent || '';
      if (node === targetNode) {
        text += content.slice(0, Math.max(0, Math.min(targetOffset, content.length)));
        return true;
      }
      text += content;
      return false;
    }
    if (node.nodeType === Node.ELEMENT_NODE) {
      const el = node as HTMLElement;
      const pillText = serializeAtomicPill(el);
      if (pillText !== null) {
        if (el === targetNode) {
          if (targetOffset > 0) text += pillText;
          return true;
        }
        if (el.contains(targetNode)) return true;
        text += pillText;
        return false;
      }
      if (el.tagName === 'BR') {
        if (el === targetNode) {
          if (targetOffset > 0) text += '\n';
          return true;
        }
        text += '\n';
        return false;
      }
      if ((el.tagName === 'DIV' || el.tagName === 'P') && text.length > 0 && !text.endsWith('\n')) {
        text += '\n';
      }
      return walkChildren(el);
    }
    return node === targetNode;
  };

  walkChildren(container);
  return text.replace(/\u00A0/g, ' ').length;
}

export interface DeletedPillInfo {
  kind: 'mention' | 'skill';
  id?: string;
  name: string;
}

export function extractTextBeforeCaret(container: HTMLElement): string {
  return extractTextFromDOM(container).slice(0, extractCaretOffsetFromDOM(container));
}

function createRichPromptTokenRegex(): RegExp {
  return new RegExp(`(#\\[skill:[^\\]]+\\])|(?:${PROMPT_MENTION_REGEX.source})`, 'gi');
}

export function renderTextToDOM(
  str: string,
  container: HTMLElement,
  getSubjectByTag: (tag: string) => SubjectItem | null,
  options?: MentionNodeOptions,
) {
  container.replaceChildren();
  if (!str) return;

  // 综合匹配技能 token #[skill:xxx] 与 主体 token @...
  const combinedRegex = createRichPromptTokenRegex();
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  while ((match = combinedRegex.exec(str)) !== null) {
    if (match.index > lastIndex) {
      container.appendChild(document.createTextNode(str.slice(lastIndex, match.index)));
    }
    const token = match[0];
    if (token.startsWith('#[skill:') && token.endsWith(']')) {
      const skillName = token.slice(8, -1);
      container.appendChild(createSkillNode(skillName, options));
    } else {
      const sub = getSubjectByTag(token);
      container.appendChild(sub ? createMentionNode(sub, options) : document.createTextNode(token));
    }
    lastIndex = match.index + token.length;
  }
  if (lastIndex < str.length) {
    container.appendChild(document.createTextNode(str.slice(lastIndex)));
  }
}

export function resolveEditorInsertionRange(editor: HTMLElement): { range: Range; sel: Selection | null } {
  editor.focus();
  const sel = window.getSelection();
  let range: Range;
  if (sel && sel.rangeCount > 0 && editor.contains(sel.anchorNode)) {
    range = sel.getRangeAt(0);
  } else {
    range = document.createRange();
    range.selectNodeContents(editor);
    range.collapse(false);
  }
  if (range.collapsed && range.startContainer.nodeType !== Node.TEXT_NODE && range.startOffset > 0) {
    let idx = range.startOffset - 1;
    while (idx >= 0 && range.startContainer.childNodes[idx]?.nodeName === 'BR') {
      idx--;
    }
    const prevChild = idx >= 0 ? range.startContainer.childNodes[idx] : null;
    if (prevChild && prevChild.nodeType === Node.TEXT_NODE) {
      const len = prevChild.textContent?.length || 0;
      range.setStart(prevChild, len);
      range.setEnd(prevChild, len);
    }
  }
  return { range, sel };
}

export function extractPillInfo(pill: HTMLElement): DeletedPillInfo | null {
  if (pill.hasAttribute('data-skill-name')) {
    return {
      kind: 'skill',
      name: pill.getAttribute('data-skill-name') || '',
    };
  }
  if (pill.hasAttribute('data-mention-name')) {
    return {
      kind: 'mention',
      id: pill.getAttribute('data-mention-id') || undefined,
      name: pill.getAttribute('data-mention-name') || '',
    };
  }
  return null;
}

export function deleteAdjacentMention(editor: HTMLElement, backward: boolean): DeletedPillInfo | null {
  const selection = window.getSelection();
  if (!selection?.rangeCount) return null;
  const range = selection.getRangeAt(0);
  if (!range.collapsed || !editor.contains(range.startContainer)) return null;
  let container = range.startContainer;
  const offset = range.startOffset;
  let adjacent: Node | null;
  let crossedMultiSpaces = false;
  const canCross = (text: string) => {
    if (/^[\u00a0\u200b\ufeff]*$/.test(text)) return true;
    if (backward && /^ [\u00a0\u200b\ufeff]*$/.test(text)) return true;
    if (!backward || !/^[ \u00a0\u200b\ufeff]+$/.test(text)) return false;
    crossedMultiSpaces = true;
    return true;
  };
  if (container.nodeType === Node.TEXT_NODE) {
    const text = container.textContent || '';
    const remaining = backward ? text.slice(0, offset) : text.slice(offset);
    if (!canCross(remaining)) return null;
    adjacent = backward ? container.previousSibling : container.nextSibling;
  } else {
    adjacent = container.childNodes[offset - (backward ? 1 : 0)] || null;
  }
  while (true) {
    if (!adjacent) {
      if (container === editor || !container.parentNode) return null;
      adjacent = backward ? container.previousSibling : container.nextSibling;
      container = container.parentNode;
      continue;
    }
    if (
      adjacent instanceof HTMLElement &&
      (adjacent.classList.contains('inline-mention-pill') || adjacent.classList.contains('inline-skill-pill'))
    ) {
      if (crossedMultiSpaces && !adjacent.classList.contains('inline-skill-pill')) return null;
      const info = extractPillInfo(adjacent);
      const deletion = range.cloneRange();
      if (backward) deletion.setStartBefore(adjacent);
      else deletion.setEndAfter(adjacent);
      deletion.deleteContents();
      deletion.collapse(true);
      selection.removeAllRanges();
      selection.addRange(deletion);
      return info;
    }
    if (adjacent.nodeType !== Node.TEXT_NODE || !canCross(adjacent.textContent || '')) return null;
    const next: Node | null = backward ? adjacent.previousSibling : adjacent.nextSibling;
    container = adjacent.parentNode!;
    adjacent = next;
  }
}

export function insertPastedTextWithMentions(
  editor: HTMLElement,
  pastedText: string,
  getSubjectByTag: (tag: string) => SubjectItem | null,
  options?: MentionNodeOptions,
): string {
  editor.focus();
  const sel = window.getSelection();
  let range: Range;

  if (sel && sel.rangeCount > 0 && editor.contains(sel.anchorNode)) {
    range = sel.getRangeAt(0);
  } else {
    range = document.createRange();
    range.selectNodeContents(editor);
    range.collapse(false);
  }

  range.deleteContents();

  const regex = createRichPromptTokenRegex();
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  let lastInsertedNode: Node | null = null;

  while ((match = regex.exec(pastedText)) !== null) {
    const matchStart = match.index;
    const matchText = match[0];

    if (matchStart > lastIndex) {
      const textNode = document.createTextNode(pastedText.slice(lastIndex, matchStart));
      range.insertNode(textNode);
      range.setStartAfter(textNode);
      lastInsertedNode = textNode;
    }

    const nextChar = pastedText.slice(matchStart + matchText.length, matchStart + matchText.length + 1);
    const appendTrailingSpace = !/^[ \u00A0]$/.test(nextChar);
    if (matchText.startsWith('#[skill:') && matchText.endsWith(']')) {
      const pill = createSkillNode(matchText.slice(8, -1), options);
      range.insertNode(pill);
      range.setStartAfter(pill);
      lastInsertedNode = pill;
      if (appendTrailingSpace) {
        const spaceNode = document.createTextNode('\u00A0');
        range.insertNode(spaceNode);
        range.setStartAfter(spaceNode);
        lastInsertedNode = spaceNode;
      }
    } else {
      const sub = getSubjectByTag(matchText);
      if (sub) {
        const pill = createMentionNode(sub, options);
        range.insertNode(pill);
        range.setStartAfter(pill);
        lastInsertedNode = pill;
        if (appendTrailingSpace) {
          const spaceNode = document.createTextNode('\u00A0');
          range.insertNode(spaceNode);
          range.setStartAfter(spaceNode);
          lastInsertedNode = spaceNode;
        }
      } else {
        const tagNode = document.createTextNode(matchText);
        range.insertNode(tagNode);
        range.setStartAfter(tagNode);
        lastInsertedNode = tagNode;
      }
    }

    lastIndex = matchStart + matchText.length;
  }

  if (lastIndex < pastedText.length) {
    const remainingNode = document.createTextNode(pastedText.slice(lastIndex));
    range.insertNode(remainingNode);
    range.setStartAfter(remainingNode);
    lastInsertedNode = remainingNode;
  }

  if (lastInsertedNode && sel) {
    range = document.createRange();
    range.setStartAfter(lastInsertedNode);
    range.collapse(true);
    sel.removeAllRanges();
    sel.addRange(range);
  }

  return extractTextFromDOM(editor);
}
