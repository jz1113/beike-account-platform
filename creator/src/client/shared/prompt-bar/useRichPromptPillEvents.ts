import { useCallback, useEffect, useRef, type Dispatch, type SetStateAction } from 'react';
import type React from 'react';
import { deleteAdjacentMention, insertPastedTextWithMentions } from './promptMentionDom';
import { deleteSelectedPill, getSelectedPill, handlePillArrowNavigation, isPillElement, movePillToRange, resolveDropCaretRange, selectPill } from './promptMentionSelection';
import { removeSkillPillNode } from './richPromptSelection';
import type { RichPromptInputProps } from './richPromptTypes';
import type { useRichPromptContent } from './useRichPromptContent';
import type { PromptPillHoverPreviewState } from './PromptPillHoverPreview';

export function useRichPromptPillEvents({
  onKeyDown, onPasteFiles, suggestion, onCloseAtMenu, onCloseSlashMenu, onDeletePill,
  onRequestSwapMention, onClickMention, onHoverMention, onActivateMention, onChange,
}: RichPromptInputProps, content: ReturnType<typeof useRichPromptContent>,
hoverPillPreview: PromptPillHoverPreviewState | null,
setHoverPillPreview: Dispatch<SetStateAction<PromptPillHoverPreviewState | null>>) {
  const { editorRef, isComposingRef, lastSyncedValueRef, getSubjectByTag, mentionOptions,
    syncEditorValue, checkTriggersAtCursor, acceptSuggestion } = content;
  const draggedPillRef = useRef<HTMLElement | null>(null);
  const hoveredMentionKeyRef = useRef<string | null>(null);
  const onHoverMentionRef = useRef(onHoverMention);
  onHoverMentionRef.current = onHoverMention;

  const clearHoveredMention = useCallback(() => {
    if (hoveredMentionKeyRef.current !== null) {
      hoveredMentionKeyRef.current = null;
      onHoverMentionRef.current?.(null);
    }
  }, []);

  useEffect(() => () => clearHoveredMention(), [clearHoveredMention]);

  const handleDeleteMentionOrSelected = (backward: boolean): boolean => {
    const editor = editorRef.current;
    if (!editor || isComposingRef.current) return false;
    const selectedDeleted = deleteSelectedPill(editor);
    const deleted = selectedDeleted ?? deleteAdjacentMention(editor, backward);
    if (deleted) {
      setHoverPillPreview(null);
      syncEditorValue(editor);
      onDeletePill?.(deleted);
      onCloseAtMenu?.();
      onCloseSlashMenu?.();
      return true;
    }
    return false;
  };

  useEffect(() => {
    const editor = editorRef.current;
    const beforeInput = (event: InputEvent) => {
      if (!event.cancelable || event.isComposing) return;
      if (
        (event.inputType === 'deleteContentBackward' || event.inputType === 'deleteContentForward') &&
        handleDeleteMentionOrSelected(event.inputType === 'deleteContentBackward')
      ) {
        event.preventDefault();
      }
    };
    editor?.addEventListener('beforeinput', beforeInput);
    return () => editor?.removeEventListener('beforeinput', beforeInput);
  });

  const handleKeyDownInternal = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (e.nativeEvent.isComposing || isComposingRef.current) return;
    const editor = editorRef.current;

    if (suggestion && e.key === 'Tab' && !e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey) {
      e.preventDefault();
      acceptSuggestion();
      return;
    }

    if (
      editor &&
      !e.shiftKey &&
      !e.ctrlKey &&
      !e.metaKey &&
      (e.key === 'ArrowLeft' || e.key === 'ArrowRight')
    ) {
      const navResult = handlePillArrowNavigation(editor, e.key, e.altKey);
      if (navResult) {
        e.preventDefault();
        e.stopPropagation();
        if (navResult === 'moved') {
          syncEditorValue(editor);
        }
        return;
      }
    }

    if (
      !e.altKey &&
      !e.ctrlKey &&
      !e.metaKey &&
      (e.key === 'Backspace' || e.key === 'Delete') &&
      handleDeleteMentionOrSelected(e.key === 'Backspace')
    ) {
      e.preventDefault();
      e.stopPropagation();
      return;
    }

    if (editor && getSelectedPill(editor) && e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
      selectPill(editor, null);
    }

    if (e.key === 'Escape') {
      if (editor) selectPill(editor, null);
      onCloseAtMenu?.();
      onCloseSlashMenu?.();
    }

    onKeyDown?.(e);
  };

  const handleEditorClick = (e: React.MouseEvent<HTMLDivElement>) => {
    const editor = editorRef.current;
    if (!editor) return;
    const target = e.target as HTMLElement | null;
    const swapTrigger = target?.closest('[data-mention-swap-trigger="true"]') as HTMLElement | null;
    if (swapTrigger) {
      const pill = swapTrigger.closest('.inline-mention-pill') as HTMLElement | null;
      if (pill && onRequestSwapMention) {
        e.preventDefault();
        e.stopPropagation();
        selectPill(editor, pill);
        onRequestSwapMention(pill, pill.getAttribute('data-mention-name') || '');
        return;
      }
    }

    const skillRemoveTrigger = target?.closest('[data-skill-remove-trigger="true"]') as HTMLElement | null;
    if (skillRemoveTrigger) {
      const skillPill = skillRemoveTrigger.closest('.inline-skill-pill') as HTMLElement | null;
      if (skillPill && editor.contains(skillPill)) {
        e.preventDefault();
        e.stopPropagation();
        selectPill(editor, null);
        const skillName = removeSkillPillNode(skillPill);
        syncEditorValue(editor);
        onDeletePill?.({ kind: 'skill', name: skillName });
        editor.focus();
        return;
      }
    }

    const pill = target?.closest('.inline-mention-pill, .inline-skill-pill') as HTMLElement | null;
    if (pill && editor.contains(pill)) {
      selectPill(editor, pill);
      if (pill.classList.contains('inline-mention-pill')) {
        onClickMention?.(
          pill,
          pill.getAttribute('data-mention-name') || '',
          pill.getAttribute('data-mention-id') || undefined,
        );
      }
      return;
    }

    selectPill(editor, null);
    checkTriggersAtCursor();
  };

  const handlePaste = (e: React.ClipboardEvent<HTMLDivElement>) => {
    const items = e.clipboardData?.items;
    const pastedFiles: File[] = [];
    if (items) {
      for (let i = 0; i < items.length; i++) {
        const item = items[i];
        if (item.kind === 'file') {
          const file = item.getAsFile();
          if (file) pastedFiles.push(file);
        }
      }
    }
    if (pastedFiles.length > 0 && onPasteFiles) {
      e.preventDefault();
      e.stopPropagation();
      onPasteFiles(pastedFiles);
      return;
    }

    e.preventDefault();
    const pastedText = e.clipboardData.getData('text/plain');
    if (!pastedText) return;

    const editor = editorRef.current;
    if (!editor) return;

    selectPill(editor, null);
    const newText = insertPastedTextWithMentions(editor, pastedText, getSubjectByTag, mentionOptions);
    lastSyncedValueRef.current = newText;
    onChange(newText);
  };

  const handleDragStart = (e: React.DragEvent<HTMLDivElement>) => {
    const target = e.target as HTMLElement | null;
    const pill = target?.closest('.inline-mention-pill, .inline-skill-pill') as HTMLElement | null;
    if (pill && editorRef.current?.contains(pill) && isPillElement(pill)) {
      draggedPillRef.current = pill;
      setHoverPillPreview(null);
      selectPill(editorRef.current, pill);
      e.dataTransfer.effectAllowed = 'move';
      try {
        e.dataTransfer.setData('application/x-beike-inline-pill', pill.getAttribute('data-mention-name') || pill.getAttribute('data-skill-name') || 'pill');
      } catch {
        // 忽略受限环境下的 dataTransfer 异常
      }
    }
  };

  const handleDragOver = (e: React.DragEvent<HTMLDivElement>) => {
    if (!draggedPillRef.current) return;
    e.preventDefault();
    e.stopPropagation();
    e.dataTransfer.dropEffect = 'move';
  };

  const handleDrop = (e: React.DragEvent<HTMLDivElement>) => {
    const dragged = draggedPillRef.current;
    draggedPillRef.current = null;
    const editor = editorRef.current;
    if (!dragged || !editor) return;
    e.preventDefault();
    e.stopPropagation();
    const dropRange = resolveDropCaretRange(editor, e.clientX, e.clientY);
    if (dropRange && movePillToRange(editor, dragged, dropRange)) {
      syncEditorValue(editor);
    }
  };

  const handleMouseOver = (e: React.MouseEvent<HTMLDivElement>) => {
    const target = e.target as HTMLElement | null;
    const pill = target?.closest('.inline-mention-pill') as HTMLElement | null;
    if (!pill || !editorRef.current?.contains(pill)) {
      if (hoverPillPreview) setHoverPillPreview(null);
      clearHoveredMention();
      return;
    }
    const mentionName = pill.getAttribute('data-mention-name') || '';
    const mentionId = pill.getAttribute('data-mention-id') || undefined;
    const mentionKey = `${mentionId || ''}:${mentionName}`;
    if (hoveredMentionKeyRef.current !== mentionKey) {
      hoveredMentionKeyRef.current = mentionKey;
      onHoverMention?.({ mentionName, mentionId });
    }
    const previewUrl = pill.getAttribute('data-mention-preview-url');
    if (!previewUrl) {
      if (hoverPillPreview) setHoverPillPreview(null);
      return;
    }
    const rect = pill.getBoundingClientRect();
    setHoverPillPreview({
      url: previewUrl,
      kind: pill.getAttribute('data-mention-preview-kind') === 'video' ? 'video' : 'image',
      label: pill.getAttribute('data-mention-label') || mentionName,
      left: rect.left + rect.width / 2,
      top: rect.top - 8,
    });
  };

  const handleEditorDoubleClick = (e: React.MouseEvent<HTMLDivElement>) => {
    if (!onActivateMention || !editorRef.current) return;
    const target = e.target as HTMLElement | null;
    const pill = target?.closest('.inline-mention-pill') as HTMLElement | null;
    if (!pill || !editorRef.current.contains(pill)) return;
    e.preventDefault();
    e.stopPropagation();
    onActivateMention({
      mentionName: pill.getAttribute('data-mention-name') || '',
      mentionId: pill.getAttribute('data-mention-id') || undefined,
    });
  };

  return {
    clearHoveredMention, handleKeyDownInternal, handleEditorClick, handleEditorDoubleClick, handlePaste,
    handleDragStart, handleDragOver, handleDrop, handleMouseOver,
    handleDragEnd: () => { draggedPillRef.current = null; },
  };
}
