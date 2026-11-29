import { forwardRef, useId, useState } from 'react';
import { densityComposerInputMaxH } from '@client/shared/ui/layoutClasses';
import { useI18n } from '@client/shared/i18n';
import { PromptPillHoverPreview, type PromptPillHoverPreviewState } from './PromptPillHoverPreview';
import { selectPill } from './promptMentionSelection';
import type { RichPromptInputProps, RichPromptInputRef } from './richPromptTypes';
import { useRichPromptContent } from './useRichPromptContent';
import { useRichPromptPillEvents } from './useRichPromptPillEvents';

export type { SubjectItem } from './promptBarConstants';
export type { DeletedPillInfo } from './promptMentionDom';
export type { RichPromptInputProps, RichPromptInputRef } from './richPromptTypes';
export { resolveSubjectByMention } from './promptMentions';

export const RichPromptInput = forwardRef<RichPromptInputRef, RichPromptInputProps>((props, ref) => {
  const {
    ariaLabel, ariaControls, ariaActiveDescendant, onFocus, onBlur, placeholder, suggestion, leadingSlot,
    dataAssistantInput = false, variant = 'default', expanded = false,
    singleLine = false, wrapAroundReferences = false,
  } = props;
  const { t } = useI18n();
  const suggestionId = useId();
  const [hoverPillPreview, setHoverPillPreview] = useState<PromptPillHoverPreviewState | null>(null);
  const content = useRichPromptContent(props, ref, () => setHoverPillPreview(null));
  const { editorRef, suggestionRef, handleInput, checkTriggersAtCursor, acceptSuggestion, isComposingRef, finishComposition } = content;
  const {
    clearHoveredMention, handleKeyDownInternal, handleEditorClick, handleEditorDoubleClick, handlePaste,
    handleDragStart, handleDragOver, handleDrop, handleMouseOver, handleDragEnd,
  } = useRichPromptPillEvents(props, content, hoverPillPreview, setHoverPillPreview);

  const isComposer = variant === 'composer';
  const isCompact = variant === 'compact';
  const wrapperMinH = singleLine
    ? 'min-h-[24px] sm:min-h-[26px]'
    : isCompact
      ? 'min-h-[32px]'
      : isComposer
        ? (expanded ? 'min-h-[96px] sm:min-h-[108px]' : 'min-h-[74px] sm:min-h-[78px]')
        : 'min-h-[44px] sm:min-h-[50px] md:min-h-[58px] xl:min-h-[68px]';
  const editorMaxH = singleLine
    ? 'max-h-[26px]'
    : isComposer
      ? densityComposerInputMaxH
      : 'max-h-48 xl:max-h-64';
  const editorText = singleLine
    ? 'text-[13.5px] sm:text-[14px]'
    : isCompact
      ? 'text-[14.5px]'
      : isComposer
        ? 'text-[15px] sm:text-[15.5px] xl:text-[16px]'
        : 'text-[14.5px] sm:text-[15.5px] md:text-[16px] xl:text-[17px]';
  const placeholderText = singleLine
    ? 'empty:before:text-[13.5px] sm:empty:before:text-[14px]'
    : isCompact
      ? 'empty:before:text-[14.5px]'
      : 'empty:before:text-[15px] sm:empty:before:text-[15.5px] xl:empty:before:text-[16px]';
  const editorAlignment = suggestion
    ? 'self-stretch [grid-area:1/1] pt-0'
    : singleLine
      ? 'self-center pt-0'
      : isComposer
        ? 'self-start pt-0'
        : 'self-start pt-0.5';
  const wrapperLayout = wrapAroundReferences
    ? 'block'
    : suggestion
      ? 'grid grid-cols-1 overflow-x-hidden'
      : leadingSlot
        ? 'flex flex-wrap content-start overflow-x-hidden'
        : 'flex overflow-x-hidden';
  // Give an empty editor its own line box beside the floated references.
  // Keep the placeholder out of that line so Chromium can paint the caret at its start.
  const editorLayout = wrapAroundReferences
    ? 'min-w-0 empty:relative empty:flow-root empty:w-auto empty:min-h-[26px] empty:before:absolute empty:before:inset-x-0'
    : `min-w-[120px] ${editorMaxH} overflow-x-hidden overflow-y-auto`;

  return (
    <div
      className={`relative w-full flex-1 ${wrapperLayout} ${singleLine ? 'items-center pt-0' : isComposer ? 'items-start pt-1.5' : 'items-start pt-0.5'} ${wrapperMinH} gap-1.5 transition-[min-height] duration-200 ease-out scrollbar-none no-scrollbar`}
      style={{ scrollbarWidth: 'none', msOverflowStyle: 'none' }}
    >
      {leadingSlot}
      <div
        ref={editorRef}
        contentEditable
        role="textbox"
        data-assistant-message-input={dataAssistantInput ? '' : undefined}
        aria-label={ariaLabel ?? t('promptBar.prompt')}
        aria-controls={ariaControls}
        aria-activedescendant={ariaActiveDescendant}
        aria-describedby={suggestion ? suggestionId : undefined}
        aria-multiline="true"
        suppressContentEditableWarning
        onInput={handleInput}
        onFocus={onFocus}
        onBlur={(e) => {
          if (editorRef.current) selectPill(editorRef.current, null);
          setHoverPillPreview(null);
          clearHoveredMention();
          onBlur?.(e);
        }}
        onCompositionStart={() => { isComposingRef.current = true; }}
        onCompositionEnd={finishComposition}
        onKeyDown={handleKeyDownInternal}
        onKeyUp={(event) => { if (event.key !== 'Escape') checkTriggersAtCursor(); }}
        onClick={handleEditorClick}
        onDoubleClick={handleEditorDoubleClick}
        onPaste={handlePaste}
        onDragStart={handleDragStart}
        onDragOver={handleDragOver}
        onDrop={handleDrop}
        onDragEnd={handleDragEnd}
        onMouseOver={handleMouseOver}
        onMouseLeave={() => {
          setHoverPillPreview(null);
          clearHoveredMention();
        }}
        data-placeholder={placeholder || ''}
        aria-placeholder={placeholder || undefined}
        style={{ scrollbarWidth: 'none', msOverflowStyle: 'none' }}
        className={`rich-mention-contenteditable flex-1 w-full ${editorLayout} scrollbar-none no-scrollbar bg-transparent border-0 ring-0 text-slate-900 dark:text-slate-100 ${editorText} leading-[27px] outline-none font-normal p-0 select-text whitespace-pre-wrap break-words empty:before:content-[attr(data-placeholder)] empty:before:font-normal empty:before:text-slate-400 dark:empty:before:text-neutral-400/80 ${placeholderText} empty:before:pointer-events-none ${editorAlignment}`}
      />
      {suggestion && (
        <>
          <div
            ref={suggestionRef}
            data-prompt-suggestion
            className="pointer-events-none flex min-w-0 select-none items-end gap-1.5 sm:block [grid-area:1/1] text-[14px] font-normal leading-[26px] tracking-normal text-neutral-500/80 antialiased dark:text-white/35"
          >
            <span aria-hidden="true" className="line-clamp-2 min-w-0 break-words sm:inline sm:line-clamp-none">{suggestion}</span>
            <kbd aria-hidden="true" className="mb-1 inline-flex h-[18px] w-[30px] shrink-0 items-center justify-center indent-0 rounded-[4px] border border-neutral-300/70 bg-neutral-100/80 p-0 font-sans text-[10px] font-normal leading-none text-neutral-500 sm:mb-0 sm:ml-2 sm:align-[1px] dark:border-white/10 dark:bg-white/[0.05] dark:text-white/45 pointer-coarse:hidden">
              Tab
            </kbd>
            <button
              type="button"
              onClick={acceptSuggestion}
              aria-label={t('promptBar.insertSuggestion')}
              className="pointer-events-auto hidden min-h-8 shrink-0 cursor-pointer items-center rounded-md border border-slate-200 bg-slate-50 px-2 text-xs font-medium text-slate-600 focus-visible:outline-2 focus-visible:outline-blue-500 dark:border-white/15 dark:bg-white/5 dark:text-slate-300 pointer-coarse:inline-flex"
            >
              {t('promptBar.insert')}
            </button>
          </div>
          <span id={suggestionId} className="sr-only">
            {t('promptBar.suggestionHint', { suggestion })}
          </span>
        </>
      )}
      <PromptPillHoverPreview preview={hoverPillPreview} />
    </div>
  );
});

RichPromptInput.displayName = 'RichPromptInput';
