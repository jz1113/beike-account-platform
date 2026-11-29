import { extractPillInfo, type DeletedPillInfo } from './promptMentionDom';

export function isPillElement(node: Node | null): node is HTMLElement {
  return (
    node instanceof HTMLElement &&
    (node.classList.contains('inline-mention-pill') || node.classList.contains('inline-skill-pill'))
  );
}

export function getSelectedPill(editor: HTMLElement): HTMLElement | null {
  return editor.querySelector<HTMLElement>('[data-pill-selected="true"]');
}

export function selectPill(editor: HTMLElement, target: HTMLElement | null): void {
  editor.querySelectorAll<HTMLElement>('[data-pill-selected="true"]').forEach((el) => {
    if (el !== target) {
      el.removeAttribute('data-pill-selected');
    }
  });
  if (target && editor.contains(target)) {
    target.setAttribute('data-pill-selected', 'true');
  }
}

function placeCaretAroundNode(node: Node, position: 'before' | 'after'): void {
  const selection = window.getSelection();
  if (!selection) return;
  const range = document.createRange();
  if (position === 'before') {
    range.setStartBefore(node);
  } else {
    range.setEndAfter(node);
    range.collapse(false);
  }
  range.collapse(position === 'before');
  selection.removeAllRanges();
  selection.addRange(range);
}

function setCaretInText(textNode: Text, offset: number): void {
  const selection = window.getSelection();
  if (!selection) return;
  const range = document.createRange();
  const safeOffset = Math.max(0, Math.min(offset, textNode.data.length));
  range.setStart(textNode, safeOffset);
  range.collapse(true);
  selection.removeAllRanges();
  selection.addRange(range);
}

function trimLeadingSingleSpaceAfterRemoval(nextNode: Node | null): void {
  if (nextNode && nextNode.nodeType === Node.TEXT_NODE) {
    const text = nextNode as Text;
    if (/^[ \u00a0]/.test(text.data)) {
      text.data = text.data.slice(1);
      if (text.data.length === 0) {
        text.remove();
      }
    }
  }
}

export function deleteSelectedPill(editor: HTMLElement): DeletedPillInfo | null {
  const selected = getSelectedPill(editor);
  if (!selected) return null;
  const info = extractPillInfo(selected);
  const parent = selected.parentNode;
  if (!parent) return null;

  const marker = document.createTextNode('');
  parent.insertBefore(marker, selected);
  const nextSibling = selected.nextSibling;
  selected.remove();
  trimLeadingSingleSpaceAfterRemoval(nextSibling);

  setCaretInText(marker, 0);
  if (!marker.previousSibling && !marker.nextSibling && parent === editor) {
    marker.remove();
  }
  return info;
}

function findAdjacentPillFromCaret(
  editor: HTMLElement,
  direction: 'left' | 'right',
): HTMLElement | null {
  const selection = window.getSelection();
  if (!selection?.rangeCount) return null;
  const range = selection.getRangeAt(0);
  if (!range.collapsed || !editor.contains(range.startContainer)) return null;

  const backward = direction === 'left';
  const container: Node = range.startContainer;
  const offset = range.startOffset;
  let candidate: Node | null = null;

  const isIgnorableGap = (str: string) =>
    backward ? /^[\u00a0 ]?[\u200b\ufeff]*$/.test(str) : /^[\u200b\ufeff]*$/.test(str);

  if (container.nodeType === Node.TEXT_NODE) {
    const text = container.textContent || '';
    const slice = backward ? text.slice(0, offset) : text.slice(offset);
    if (!isIgnorableGap(slice)) return null;
    candidate = backward ? container.previousSibling : container.nextSibling;
  } else {
    candidate = container.childNodes[offset - (backward ? 1 : 0)] || null;
  }

  while (candidate && candidate.nodeType === Node.TEXT_NODE) {
    if (!isIgnorableGap(candidate.textContent || '')) return null;
    candidate = backward ? candidate.previousSibling : candidate.nextSibling;
  }

  if (isPillElement(candidate) && candidate.getAttribute('data-canvas-pending') !== 'true') {
    return candidate;
  }
  return null;
}

function moveSelectedPillStep(editor: HTMLElement, pill: HTMLElement, direction: 'left' | 'right'): boolean {
  const parent = pill.parentNode;
  if (!parent || !editor.contains(pill)) return false;

  if (direction === 'left') {
    let prev = pill.previousSibling;
    while (prev && prev.nodeType === Node.TEXT_NODE && (prev.textContent || '').length === 0) {
      const toRemove = prev;
      prev = prev.previousSibling;
      toRemove.remove();
    }
    if (!prev) return false;

    const trailingNext = pill.nextSibling;
    if (isPillElement(prev)) {
      trimLeadingSingleSpaceAfterRemoval(trailingNext);
      parent.insertBefore(pill, prev);
      return true;
    }

    if (prev.nodeType === Node.TEXT_NODE) {
      const textNode = prev as Text;
      const chars = Array.from(textNode.data);
      if (chars.length === 0) return false;
      // 若前一个节点仅为单个胶囊后置空格且更前面是胶囊，直接跨过该胶囊
      if (chars.length === 1 && /^[ \u00a0]$/.test(chars[0]) && isPillElement(textNode.previousSibling)) {
        const targetPill = textNode.previousSibling;
        trimLeadingSingleSpaceAfterRemoval(trailingNext);
        parent.insertBefore(pill, targetPill);
        return true;
      }
      const movedChar = chars.pop()!;
      textNode.data = chars.join('');
      if (textNode.data.length === 0) {
        textNode.remove();
      }
      if (trailingNext && trailingNext.nodeType === Node.TEXT_NODE) {
        const afterText = trailingNext as Text;
        if (/^[ \u00a0]/.test(afterText.data)) {
          afterText.data = `${movedChar}${afterText.data.slice(1)}`;
        } else {
          afterText.data = `${movedChar}${afterText.data}`;
        }
      } else {
        pill.after(document.createTextNode(movedChar));
      }
      return true;
    }
    return false;
  }

  // direction === 'right'
  // 先剥离紧随自身的单个分隔空格
  let next = pill.nextSibling;
  if (next && next.nodeType === Node.TEXT_NODE) {
    const nextText = next as Text;
    if (/^[ \u00a0]$/.test(nextText.data) && isPillElement(nextText.nextSibling)) {
      const targetPill = nextText.nextSibling;
      nextText.remove();
      const afterTarget = targetPill.nextSibling;
      if (afterTarget && afterTarget.nodeType === Node.TEXT_NODE && /^[ \u00a0]/.test((afterTarget as Text).data)) {
        const rest = (afterTarget as Text).data.slice(1);
        const sep = document.createTextNode('\u00A0');
        targetPill.after(sep, pill);
        if (rest.length > 0) {
          (afterTarget as Text).data = rest;
        } else {
          afterTarget.remove();
        }
      } else {
        const sep = document.createTextNode('\u00A0');
        targetPill.after(sep, pill);
      }
      return true;
    }
    const stripped = /^[ \u00a0]/.test(nextText.data) ? nextText.data.slice(1) : nextText.data;
    const chars = Array.from(stripped);
    if (chars.length === 0) {
      const afterEmpty = nextText.nextSibling;
      if (isPillElement(afterEmpty)) {
        nextText.remove();
        afterEmpty.after(pill);
        return true;
      }
      return false;
    }
    const movedChar = chars.shift()!;
    const prev = pill.previousSibling;
    if (prev && prev.nodeType === Node.TEXT_NODE) {
      (prev as Text).data += movedChar;
    } else {
      parent.insertBefore(document.createTextNode(movedChar), pill);
    }
    nextText.data = chars.length > 0 ? `\u00A0${chars.join('')}` : '\u00A0';
    return true;
  }

  while (next && next.nodeType === Node.TEXT_NODE && (next.textContent || '').length === 0) {
    const empty = next;
    next = next.nextSibling;
    empty.remove();
  }
  if (isPillElement(next)) {
    next.after(pill);
    return true;
  }
  return false;
}

export function handlePillArrowNavigation(
  editor: HTMLElement,
  key: 'ArrowLeft' | 'ArrowRight',
  altKey: boolean,
): 'selected' | 'crossed' | 'moved' | false {
  const direction = key === 'ArrowLeft' ? 'left' : 'right';
  const selected = getSelectedPill(editor);

  if (selected) {
    if (altKey) {
      const moved = moveSelectedPillStep(editor, selected, direction);
      if (moved) {
        selectPill(editor, selected);
        return 'moved';
      }
      return 'selected';
    }

    selectPill(editor, null);
    if (direction === 'left') {
      placeCaretAroundNode(selected, 'before');
    } else {
      const next = selected.nextSibling;
      if (next && next.nodeType === Node.TEXT_NODE && /^[ \u00a0]/.test((next as Text).data)) {
        setCaretInText(next as Text, 1);
      } else {
        placeCaretAroundNode(selected, 'after');
      }
    }
    return 'crossed';
  }

  if (altKey) return false;
  const adjacent = findAdjacentPillFromCaret(editor, direction);
  if (!adjacent) return false;
  selectPill(editor, adjacent);
  return 'selected';
}

export function resolveDropCaretRange(
  editor: HTMLElement,
  clientX: number,
  clientY: number,
): Range | null {
  let rawRange: Range | null = null;
  const docWithCaret = document as Document & {
    caretPositionFromPoint?: (x: number, y: number) => { offsetNode: Node; offset: number } | null;
  };
  if (typeof document.caretRangeFromPoint === 'function') {
    rawRange = document.caretRangeFromPoint(clientX, clientY);
  } else if (typeof docWithCaret.caretPositionFromPoint === 'function') {
    const pos = docWithCaret.caretPositionFromPoint(clientX, clientY);
    if (pos) {
      rawRange = document.createRange();
      rawRange.setStart(pos.offsetNode, pos.offset);
      rawRange.collapse(true);
    }
  }
  if (!rawRange || !editor.contains(rawRange.startContainer)) return null;

  // 若落点在某个内联胶囊内部，按左右半区吸附到该胶囊前或后
  const hostPill = (
    rawRange.startContainer instanceof HTMLElement
      ? rawRange.startContainer.closest('.inline-mention-pill, .inline-skill-pill')
      : rawRange.startContainer.parentElement?.closest('.inline-mention-pill, .inline-skill-pill')
  ) as HTMLElement | null;

  if (hostPill && editor.contains(hostPill)) {
    const rect = hostPill.getBoundingClientRect();
    const snapped = document.createRange();
    if (clientX < rect.left + rect.width / 2) {
      snapped.setStartBefore(hostPill);
    } else {
      const next = hostPill.nextSibling;
      if (next && next.nodeType === Node.TEXT_NODE && /^[ \u00a0]/.test((next as Text).data)) {
        snapped.setStart(next, 1);
      } else {
        snapped.setStartAfter(hostPill);
      }
    }
    snapped.collapse(true);
    return snapped;
  }

  return rawRange;
}

export function movePillToRange(
  editor: HTMLElement,
  pill: HTMLElement,
  targetRange: Range,
): boolean {
  if (!editor.contains(pill) || !editor.contains(targetRange.startContainer)) return false;
  if (pill.contains(targetRange.startContainer)) return false;

  // 若目标点紧邻自身原位则跳过
  if (
    targetRange.startContainer === pill.parentNode &&
    (targetRange.startOffset === Array.prototype.indexOf.call(pill.parentNode.childNodes, pill) ||
      targetRange.startOffset === Array.prototype.indexOf.call(pill.parentNode.childNodes, pill) + 1)
  ) {
    return false;
  }

  const oldNext = pill.nextSibling;
  pill.remove();
  trimLeadingSingleSpaceAfterRemoval(oldNext);

  targetRange.collapse(true);
  targetRange.insertNode(pill);

  const afterPill = pill.nextSibling;
  if (!afterPill || (afterPill.nodeType === Node.TEXT_NODE && !/^[ \u00a0\n]/.test((afterPill as Text).data)) || isPillElement(afterPill)) {
    const sep = document.createTextNode('\u00A0');
    pill.after(sep);
  }

  selectPill(editor, pill);
  return true;
}
