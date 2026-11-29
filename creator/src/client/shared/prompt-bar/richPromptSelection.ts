import type { SubjectItem } from './promptBarConstants';
import { createMentionNode, createSkillNode, resolveEditorInsertionRange, type MentionNodeOptions } from './promptMentionDom';
import { selectPill } from './promptMentionSelection';
import { matchMentionTrigger, matchSkillReplacement } from './richPromptTriggers';

export function moveCaretToEnd(editor: HTMLElement) {
  const selection = window.getSelection();
  if (!selection) return;
  const range = document.createRange();
  range.selectNodeContents(editor);
  range.collapse(false);
  selection.removeAllRanges();
  selection.addRange(range);
}

export function removeSkillPillNode(pill: Element): string {
  const skillName = pill.getAttribute('data-skill-name') || '';
  const next = pill.nextSibling;
  pill.remove();
  if (next && next.nodeType === Node.TEXT_NODE && /^[ \u00a0]/.test((next as Text).data)) {
    (next as Text).data = (next as Text).data.slice(1);
    if (!(next as Text).data) next.remove();
  }
  return skillName;
}

export function insertMentionTrigger(editor: HTMLElement) {
  selectPill(editor, null);
  const { range, sel } = resolveEditorInsertionRange(editor);
  if (range.collapsed && range.startContainer.nodeType === Node.TEXT_NODE) {
    const textBefore = range.startContainer.textContent?.slice(0, range.startOffset) || '';
    const existingAt = matchMentionTrigger(textBefore);
    if (existingAt) {
      return { query: existingAt[1], inserted: false };
    }
  }
  const atNode = document.createTextNode('@');
  range.deleteContents();
  range.insertNode(atNode);
  const nextRange = document.createRange();
  nextRange.setStartAfter(atNode);
  nextRange.collapse(true);
  if (sel) {
    sel.removeAllRanges();
    sel.addRange(nextRange);
  }
  return { query: '', inserted: true };
}

export function insertMentionPill(editor: HTMLElement, subject: SubjectItem, mentionOptions?: MentionNodeOptions) {
  selectPill(editor, null);
  const resolved = resolveEditorInsertionRange(editor);
  const { sel } = resolved;
  let { range } = resolved;

  let targetTextNode: Text | null = null;
  let targetOffset = 0;
  if (range.startContainer.nodeType === Node.TEXT_NODE && range.startOffset > 0) {
    targetTextNode = range.startContainer as Text;
    targetOffset = range.startOffset;
  } else if (range.startContainer.nodeType === Node.ELEMENT_NODE && range.startOffset > 0) {
    const prev = range.startContainer.childNodes[range.startOffset - 1];
    if (prev?.nodeType === Node.TEXT_NODE) {
      targetTextNode = prev as Text;
      targetOffset = targetTextNode.data.length;
    }
  }
  if (targetTextNode && targetOffset > 0) {
    const textBefore = targetTextNode.textContent?.slice(0, targetOffset) || '';
    const atMatch = matchMentionTrigger(textBefore);
    if (atMatch) {
      const matchStart = textBefore.length - atMatch[0].length;
      const textAfter = targetTextNode.textContent?.slice(targetOffset) || '';
      targetTextNode.textContent = textBefore.slice(0, matchStart) + textAfter;
      range.setStart(targetTextNode, matchStart);
      range.setEnd(targetTextNode, matchStart);
    }
  }

  const pill = createMentionNode(subject, mentionOptions);
  range.deleteContents();
  range.insertNode(pill);

  const spaceNode = document.createTextNode('\u00A0');
  pill.after(spaceNode);

  range = document.createRange();
  range.setStartAfter(spaceNode);
  range.collapse(true);
  if (sel) {
    sel.removeAllRanges();
    sel.addRange(range);
  }

}

export function insertCurrentSkillPill(editor: HTMLElement, skillName: string, mentionOptions?: MentionNodeOptions) {
  editor.focus();
  selectPill(editor, null);
  // 若光标前是斜杠触发词（如 /分镜），先清理该斜杠片段
  const sel = window.getSelection();
  if (sel && sel.rangeCount > 0 && editor.contains(sel.anchorNode)) {
    const curRange = sel.getRangeAt(0);
    if (curRange.collapsed && curRange.startContainer.nodeType === Node.TEXT_NODE) {
      const textNode = curRange.startContainer as Text;
      const before = textNode.data.slice(0, curRange.startOffset);
      const slashMatch = matchSkillReplacement(before);
      if (slashMatch) {
        const cutStart = before.length - slashMatch[1].length;
        textNode.data = before.slice(0, cutStart) + textNode.data.slice(curRange.startOffset);
        if (!textNode.data) textNode.remove();
      }
    }
  }

  const currentSkillPill = editor.querySelector('.inline-skill-pill');
  if (currentSkillPill) {
    removeSkillPillNode(currentSkillPill);
  }

  const pill = createSkillNode(skillName, mentionOptions);
  if (editor.firstChild) {
    editor.insertBefore(pill, editor.firstChild);
  } else {
    editor.appendChild(pill);
  }

  const nextSibling = pill.nextSibling;
  let targetNode: Node = pill;
  if (!nextSibling || nextSibling.nodeType !== Node.TEXT_NODE || !/^[ \u00a0]/.test((nextSibling as Text).data)) {
    const spaceNode = document.createTextNode('\u00A0');
    pill.after(spaceNode);
    targetNode = spaceNode;
  }

  const range = document.createRange();
  range.setStartAfter(targetNode);
  range.collapse(true);
  if (sel) {
    sel.removeAllRanges();
    sel.addRange(range);
  }

}
