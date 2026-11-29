import { useRef, useLayoutEffect, useImperativeHandle, useCallback, useMemo, type ForwardedRef } from 'react';
import { extractPromptMentions } from '@shared/domain/prompts/prompt-engine/mentions';
import type { SubjectItem } from './promptBarConstants';
import { resolveSubjectByMention } from './promptMentions';
import { createMentionNode, extractCaretOffsetFromDOM, extractTextBeforeCaret, extractTextFromDOM, insertPastedTextWithMentions, renderTextToDOM } from './promptMentionDom';
import { selectPill } from './promptMentionSelection';
import { insertCurrentSkillPill, insertMentionPill, insertMentionTrigger, moveCaretToEnd, removeSkillPillNode } from './richPromptSelection';
import { checkRichPromptTriggers } from './richPromptTriggers';
import type { RichPromptInputProps, RichPromptInputRef } from './richPromptTypes';

export function useRichPromptContent({
  value, onChange, suggestion, allSubjects, quickRefImages, skills, enableMentionSwap,
  onTriggerAtMenu, onCloseAtMenu, onTriggerSlashMenu, onCloseSlashMenu,
}: RichPromptInputProps, ref: ForwardedRef<RichPromptInputRef>, clearHoverPreview: () => void) {
  const editorRef = useRef<HTMLDivElement>(null);
  const suggestionRef = useRef<HTMLDivElement>(null);
  const isComposingRef = useRef<boolean>(false);
  const lastSyncedValueRef = useRef<string>('');

  const mentionOptions = useMemo(
    () => (enableMentionSwap || skills?.length ? { enableSwap: enableMentionSwap || undefined, skills } : undefined),
    [enableMentionSwap, skills],
  );

  const getSubjectByTag = useCallback((tag: string): SubjectItem | null => {
    return resolveSubjectByMention(tag, allSubjects, quickRefImages);
  }, [allSubjects, quickRefImages]);

  // 构建主体与技能元数据指纹，当节点标题、缩略图或自定义技能图标异步就绪时刷新已渲染胶囊展示
  const subjectsSignature = allSubjects
    .map((s) => `${s.id}:${s.name}:${s.displayLabel || ''}:${s.thumbnailUrl || s.url}`)
    .join('|');
  const skillsSignature = useMemo(
    () => (skills ?? [])
      .map((s) => `${s.id || ''}:${s.name || ''}:${s.modelIcon || ''}:${s.icon || ''}:${s.meta?.defaultVideoModel || ''}:${s.meta?.defaultImageModel || ''}`)
      .join('|'),
    [skills],
  );
  const lastSubjectsSigRef = useRef<string>(subjectsSignature);
  const lastSkillsSigRef = useRef<string>(skillsSignature);

  useLayoutEffect(() => {
    const editor = editorRef.current;
    if (!editor || isComposingRef.current) return;
    const sigChanged = lastSubjectsSigRef.current !== subjectsSignature || lastSkillsSigRef.current !== skillsSignature;
    lastSubjectsSigRef.current = subjectsSignature;
    lastSkillsSigRef.current = skillsSignature;

    if (!sigChanged && document.activeElement === editor && value === lastSyncedValueRef.current) {
      return;
    }

    if (!value) {
      editor.replaceChildren();
      lastSyncedValueRef.current = '';
      return;
    }

    const domText = extractTextFromDOM(editor);
    if (
      sigChanged ||
      value !== lastSyncedValueRef.current ||
      value !== domText ||
      extractPromptMentions(value).length > editor.querySelectorAll('.inline-mention-pill').length ||
      (value.match(/#\[skill:[^\]]+\]/g)?.length ?? 0) > editor.querySelectorAll('.inline-skill-pill').length
    ) {
      const wasFocused = document.activeElement === editor;
      renderTextToDOM(value, editor, getSubjectByTag, mentionOptions);
      lastSyncedValueRef.current = value;
      if (wasFocused) {
        moveCaretToEnd(editor);
      }
    }
  }, [value, getSubjectByTag, subjectsSignature, skillsSignature, mentionOptions]);

  useLayoutEffect(() => {
    const editor = editorRef.current;
    const preview = suggestionRef.current;
    const pill = editor?.querySelector('.inline-skill-pill');
    if (!suggestion || !editor || !preview) return;
    const resetStyles = () => {
      preview.style.textIndent = '0px';
      preview.style.paddingInlineStart = '0px';
      preview.style.paddingBlockStart = '0px';
    };
    if (!pill) { resetStyles(); return; }

    const positionPreview = () => {
      const bounds = editor.getBoundingClientRect();
      const tag = pill.getBoundingClientRect();
      // 标签后的边距与空格也占据输入位置，建议文字须避开实际光标。
      let contentRight = tag.right;
      const trailingText = editor.lastChild;
      if (trailingText?.nodeType === Node.TEXT_NODE) {
        const trailingRange = document.createRange();
        trailingRange.selectNodeContents(trailingText);
        const trailingBounds = trailingRange.getBoundingClientRect();
        if (trailingBounds.height > 0) contentRight = trailingBounds.right;
      }
      const inset = Math.ceil(contentRight - bounds.left) + 4;
      const fitsBesideTag = bounds.width - inset >= 112;
      preview.style.paddingInlineStart = '0px';
      preview.style.textIndent = fitsBesideTag ? `${inset}px` : '0px';
      preview.style.paddingBlockStart = fitsBesideTag ? '0px' : `${Math.ceil(tag.bottom - bounds.top) + 4}px`;
    };
    positionPreview();
    const observer = new ResizeObserver(positionPreview);
    observer.observe(editor);
    observer.observe(pill);
    return () => { observer.disconnect(); resetStyles(); };
  }, [suggestion, value, getSubjectByTag]);

  const syncEditorValue = useCallback((editor: HTMLElement) => {
    const newText = extractTextFromDOM(editor);
    lastSyncedValueRef.current = newText;
    onChange(newText);
    return newText;
  }, [onChange]);

  useImperativeHandle(ref, () => ({
    focus: () => editorRef.current?.focus(),
    setCursorToEnd: () => {
      const editor = editorRef.current;
      if (!editor) return;
      editor.focus();
      selectPill(editor, null);
      moveCaretToEnd(editor);
    },
    getSelectionStart: () => (editorRef.current ? extractCaretOffsetFromDOM(editorRef.current) : 0),
    insertAtSymbol: () => {
      const editor = editorRef.current;
      if (!editor) return;
      const { query, inserted } = insertMentionTrigger(editor);
      if (inserted) syncEditorValue(editor);
      onTriggerAtMenu?.(extractCaretOffsetFromDOM(editor), query);
    },
    insertMention: (subject: SubjectItem) => {
      const editor = editorRef.current;
      if (!editor) return;
      insertMentionPill(editor, subject, mentionOptions);
      syncEditorValue(editor);
    },
    replaceMentionAtElement: (pillEl: HTMLElement, nextSubject: SubjectItem) => {
      const editor = editorRef.current;
      if (!editor || !editor.contains(pillEl)) return;
      const nextPill = createMentionNode(nextSubject, mentionOptions);
      pillEl.replaceWith(nextPill);
      selectPill(editor, nextPill);
      clearHoverPreview();
      syncEditorValue(editor);
    },
    insertSkill: (skillName: string) => {
      const editor = editorRef.current;
      if (!editor) return;
      insertCurrentSkillPill(editor, skillName, mentionOptions);
      syncEditorValue(editor);
      onCloseSlashMenu?.();
    },
    removeSkillPill: () => {
      const editor = editorRef.current;
      if (!editor) return;
      const skillPill = editor.querySelector('.inline-skill-pill');
      if (!skillPill) return;
      removeSkillPillNode(skillPill);
      syncEditorValue(editor);
    },
    insertPlainText: (text: string) => {
      const editor = editorRef.current;
      if (!editor || !text) return;
      editor.focus();
      selectPill(editor, null);
      const beforeCaret = extractTextBeforeCaret(editor);
      const prefix = beforeCaret && !/[\s，。、；,.!?\n]$/.test(beforeCaret) ? '，' : '';
      const nextText = insertPastedTextWithMentions(editor, `${prefix}${text}`, getSubjectByTag, mentionOptions);
      lastSyncedValueRef.current = nextText;
      onChange(nextText);
    },
  }));

  const checkTriggersAtCursor = () => {
    if (isComposingRef.current || !editorRef.current) return;
    checkRichPromptTriggers(editorRef.current, { onTriggerAtMenu, onCloseAtMenu, onTriggerSlashMenu, onCloseSlashMenu });
  };

  const handleInput = () => {
    if (isComposingRef.current || !editorRef.current) return;
    const editor = editorRef.current;
    selectPill(editor, null);
    if (editor.childNodes.length === 1 && editor.firstChild?.nodeName === 'BR') {
      editor.replaceChildren();
    }
    syncEditorValue(editor);
    checkTriggersAtCursor();
  };

  const acceptSuggestion = () => {
    const editor = editorRef.current;
    if (!editor || !suggestion || isComposingRef.current) return;
    const next = `${extractTextFromDOM(editor).trimEnd()} ${suggestion}`;
    renderTextToDOM(next, editor, getSubjectByTag, mentionOptions);
    editor.focus();
    moveCaretToEnd(editor);
    lastSyncedValueRef.current = next;
    onChange(next);
  };

  const finishComposition = () => {
    isComposingRef.current = false;
    handleInput();
    if (editorRef.current && (lastSubjectsSigRef.current !== subjectsSignature || lastSkillsSigRef.current !== skillsSignature)) {
      lastSubjectsSigRef.current = subjectsSignature;
      lastSkillsSigRef.current = skillsSignature;
      renderTextToDOM(extractTextFromDOM(editorRef.current), editorRef.current, getSubjectByTag, mentionOptions);
      moveCaretToEnd(editorRef.current);
    }
  };

  return { editorRef, suggestionRef, isComposingRef, lastSyncedValueRef, getSubjectByTag, mentionOptions,
    syncEditorValue, checkTriggersAtCursor, handleInput, acceptSuggestion, finishComposition };
}
