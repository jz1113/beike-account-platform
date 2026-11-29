import { extractCaretOffsetFromDOM } from './promptMentionDom';
import type { RichPromptInputProps } from './richPromptTypes';

export function matchMentionTrigger(text: string) {
  return text.match(/@([a-zA-Z0-9_\u4e00-\u9fa5.-]*)$/);
}

export function matchSkillReplacement(text: string) {
  return text.match(/(?:^|\s)([/／]([\p{L}\p{N}\p{M}_.-]*))$/u);
}

export function checkRichPromptTriggers(editor: HTMLElement, {
  onTriggerAtMenu, onCloseAtMenu, onTriggerSlashMenu, onCloseSlashMenu,
}: Pick<RichPromptInputProps, 'onTriggerAtMenu' | 'onCloseAtMenu' | 'onTriggerSlashMenu' | 'onCloseSlashMenu'>) {
  const sel = window.getSelection();
  let isAtMatch = false;
  let isSlashMatch = false;
  if (sel && sel.isCollapsed && sel.rangeCount > 0 && editor.contains(sel.anchorNode)) {
    const range = sel.getRangeAt(0);
    let textBefore = '';
    if (range.startContainer.nodeType === Node.TEXT_NODE) {
      textBefore = (range.startContainer.textContent || '').slice(0, range.startOffset);
    } else if (range.startContainer.nodeType === Node.ELEMENT_NODE && range.startOffset > 0) {
      const prev = range.startContainer.childNodes[range.startOffset - 1];
      if (prev?.nodeType === Node.TEXT_NODE) {
        textBefore = prev.textContent || '';
      }
    }
    if (textBefore) {
      const atMatch = matchMentionTrigger(textBefore);
      if (atMatch && onTriggerAtMenu) {
        isAtMatch = true;
        onTriggerAtMenu(extractCaretOffsetFromDOM(editor), atMatch[1]);
      }
      if (!isAtMatch && onTriggerSlashMenu) {
        const slashMatch = matchSkillReplacement(textBefore);
        if (slashMatch) {
          isSlashMatch = true;
          onTriggerSlashMenu(slashMatch[2]);
        }
      }
    }
  }
  if (!isAtMatch && onCloseAtMenu) {
    onCloseAtMenu();
  }
  if (!isSlashMatch && onCloseSlashMenu) {
    onCloseSlashMenu();
  }
}
