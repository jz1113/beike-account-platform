import { type TranslationKey } from '@client/shared/i18n';
import { useId, useLayoutEffect, useRef, type ComponentType } from 'react';
import { createPortal } from 'react-dom';
import { Check, ChevronDown, Copy, Maximize2, Minimize2, Type } from 'lucide-react';
import type { CanvasPortType, CanvasQuickNodeType } from '../../model/types';
import { useCanvasRichTextEditor, TEXT_BG_OPTIONS, TEXT_PIN_OPTIONS } from "./useCanvasRichTextEditor";
import type { CanvasRichTextEditorProps } from "./useCanvasRichTextEditor";

function PinTagIcon() {
  return (
    <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none">
      <path d="M2.4 8.85 8.85 2.4A1.6 1.6 0 0 1 10 2h3.2A.8.8 0 0 1 14 2.8V6a1.6 1.6 0 0 1-.4 1.15L7.15 13.6a1.2 1.2 0 0 1-1.7 0L2.4 10.55a1.2 1.2 0 0 1 0-1.7Z" stroke="currentColor" strokeWidth="1.4" strokeLinejoin="round" />
      <circle cx="11.15" cy="4.85" r="0.85" fill="currentColor" />
    </svg>
  );
}

export function CanvasRichTextEditor(props: CanvasRichTextEditorProps) {
  const {
    toolbarRef, t, fullscreen, referenceStyle, groupClass, popover, locked,
    setPopover, btnClass, node, activeBgSwatch, onChange, command, showFormatTools,
    dividerEl, formatActions, active, inlineActions, pinTooltip, activePins, handleCopyAll,
    setFullscreen, setEditing, editor, focusEditorAtEnd, selected, syncActiveState, hasRichStructure,
    editing, save,
  } = useCanvasRichTextEditor(props);
  const formatMenuId = useId();
  const formatTrigger = useRef<HTMLButtonElement>(null);
  const formatMenu = useRef<HTMLDivElement>(null);
  const fullscreenTrigger = useRef<HTMLButtonElement>(null);
  const currentFormat = formatActions.find(action => !action.value && active[action.command])
    ?? formatActions.find(action => action.value && active[action.value]) ?? formatActions[0];
  const formatOpen = popover === 'format';
  const formatLabel = t('canvasNodes.richText.blockStyle');
  useLayoutEffect(() => {
    if (formatOpen) formatMenu.current?.querySelector<HTMLElement>('[aria-checked="true"]')?.focus({ preventScroll: true });
  }, [formatOpen]);
  const closeFullscreen = () => {
    setPopover(null);
    setFullscreen(false);
    setEditing(false);
    requestAnimationFrame(() => fullscreenTrigger.current?.focus({ preventScroll: true }));
  };
  const toolbarEl = (
    <div
      ref={toolbarRef}
      role="toolbar"
      aria-label={t('canvasNodes.editor.textFormat')}
      data-canvas-pin-toolbar=""
      data-tapnow-float-toolbar=""
      className={`text-node-rich-toolbar ${
        fullscreen
          ? 'relative'
          : 'canvas-node-toolbar absolute left-1/2 bottom-full mb-9 -translate-x-1/2 z-[120] shadow-[0_8px_24px_rgba(15,23,42,0.12)] dark:shadow-[0_12px_32px_rgba(0,0,0,0.55)]'
      } pointer-events-auto inline-flex h-12 items-center gap-1 rounded-full border border-zinc-200 dark:border-white/10 bg-[#f6f6f6] dark:bg-[#262626]/80 p-1 whitespace-nowrap select-none`}
      onMouseDown={e => { e.preventDefault(); e.stopPropagation(); }}
      onPointerDown={e => e.stopPropagation()}
      onClick={e => e.stopPropagation()}
    >
      {referenceStyle ? (
        <div className={`${groupClass} relative`}>
          <button
            type="button"
            aria-label={t('canvasNodes.editor.backgroundColor')}
            data-tip={t('canvasNodes.editor.backgroundColor')}
            data-popover-open={popover === 'bg' ? 'true' : undefined}
            disabled={locked}
            onMouseDown={e => { e.preventDefault(); e.stopPropagation(); }}
            onClick={() => setPopover(current => current === 'bg' ? null : 'bg')}
            className={btnClass(popover === 'bg')}
          >
            <span
              className="h-5 w-5 rounded-full border border-zinc-300 dark:border-white/30"
              style={{ backgroundColor: node.textBackground ? activeBgSwatch : '#ffffff' }}
            />
          </button>
          {popover === 'bg' && (
            <div
              role="menu"
              aria-label={t('canvasNodes.editor.backgroundOptions')}
              onMouseDown={e => { e.preventDefault(); e.stopPropagation(); }}
              className="text-node-color-palette absolute left-1/2 top-full z-[140] mt-2 flex -translate-x-1/2 items-center gap-1.5 rounded-full border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1a1a1e] px-2.5 py-1.5 shadow-[0_16px_40px_rgba(0,0,0,0.55)]"
            >
              {TEXT_BG_OPTIONS.map(option => {
                const isSelected = (node.textBackground || '') === option.value;
                return (
                  <button
                    key={option.label}
                    type="button"
                    data-tip={t(option.label)}
                    aria-label={t('canvasNodes.editor.background', { color: t(option.label) })}
                    onMouseDown={e => {
                      e.preventDefault();
                      e.stopPropagation();
                      onChange({ textBackground: option.value || undefined });
                      setPopover(null);
                    }}
                    className={`relative flex h-6 w-6 items-center justify-center rounded-full border transition-transform hover:scale-110 cursor-pointer ${
                      isSelected ? 'scale-110 border-white ring-2 ring-white/80' : 'border-black/15 dark:border-white/20'
                    }`}
                    style={{ backgroundColor: option.value ? option.swatch : '#f4f4f5' }}
                  >
                    {option.value === '' && <span className="pointer-events-none h-[1.5px] w-4 rotate-45 rounded-full bg-black/45 dark:bg-white/60" />}
                  </button>
                );
              })}
            </div>
          )}
        </div>
      ) : (
        <input type="color" aria-label={t('canvasNodes.editor.color')} defaultValue={node.textColor || '#334155'} disabled={locked} onInput={e=>command('foreColor',e.currentTarget.value)} onChange={e=>command('foreColor',e.currentTarget.value)} className="h-6 w-6 cursor-pointer overflow-hidden rounded-full border-0 bg-transparent"/>
      )}
      {showFormatTools && (
        <>
          {dividerEl}
          <div className="relative" onBlur={event => {
            if (formatOpen && !event.currentTarget.contains(event.relatedTarget)) setPopover(null);
          }}>
            <button type="button" ref={formatTrigger} disabled={locked}
              aria-label={`${formatLabel} · ${currentFormat.label}`} aria-haspopup="menu"
              aria-expanded={formatOpen} aria-controls={formatOpen ? formatMenuId : undefined}
              data-popover-open={formatOpen ? 'true' : undefined}
              className={btnClass(false, true)} onClick={() => setPopover(formatOpen ? null : 'format')}
              onKeyDown={event => {
                if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
                event.preventDefault();
                event.stopPropagation();
                setPopover('format');
                formatMenu.current?.querySelector<HTMLElement>('[aria-checked="true"]')?.focus({ preventScroll: true });
              }}>
              <Type size={17} aria-hidden="true" />
              <span>{currentFormat.label}</span>
              <ChevronDown size={13} aria-hidden="true" />
            </button>
            {formatOpen && (
              <div id={formatMenuId} ref={formatMenu} role="menu" aria-label={formatLabel}
                className="absolute left-0 top-full z-[140] mt-2 max-h-[50dvh] min-w-36 overflow-y-auto rounded-xl border border-zinc-200 bg-white p-1 text-xs shadow-lg dark:border-white/10 dark:bg-[#1a1a1e]"
                onKeyDown={event => {
                  if (event.key === 'Escape') {
                    event.preventDefault();
                    event.stopPropagation();
                    setPopover(null);
                    formatTrigger.current?.focus({ preventScroll: true });
                    return;
                  }
                  if (!['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return;
                  event.preventDefault();
                  event.stopPropagation();
                  const items = [...event.currentTarget.querySelectorAll<HTMLButtonElement>('button')];
                  const index = items.indexOf(event.target as HTMLButtonElement);
                  const step = event.key === 'ArrowUp' ? -1 : 1;
                  const next = event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1 : (index + step + items.length) % items.length;
                  items[next]?.focus();
                }}>
                {formatActions.map(action => (
                  <button type="button" role="menuitemradio" key={action.value || action.command}
                    tabIndex={-1} aria-checked={action === currentFormat}
                    className="flex w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 py-2 text-left hover:bg-zinc-100 focus-visible:bg-zinc-100 focus-visible:outline-none dark:hover:bg-white/10 dark:focus-visible:bg-white/10"
                    onClick={() => { setPopover(null); command(action.command, action.value); }}>
                    {action.icon}
                    <span className="flex-1">{action.label}</span>
                    {action === currentFormat && <Check size={14} aria-hidden="true" />}
                  </button>
                ))}
              </div>
            )}
          </div>
          {dividerEl}
          <div className={groupClass}>
            {inlineActions.map(action => {
              const isAct = action.command === 'insertHorizontalRule' ? false : !!active[action.command];
              return (
                <button
                  type="button"
                  key={action.label}
                  aria-label={action.label}
                  data-tip={action.label}
                  aria-pressed={action.command === 'insertHorizontalRule' ? undefined : isAct}
                  disabled={locked}
                  onMouseDown={e => { e.preventDefault(); e.stopPropagation(); setPopover(null); command(action.command); }}
                  className={btnClass(isAct)}
                >
                  {action.icon}
                </button>
              );
            })}
          </div>
        </>
      )}
      {dividerEl}
      <div className={groupClass}>
        {referenceStyle && (
          <div className="relative flex items-center" data-canvas-pin-ui="root">
            <button
              type="button"
              aria-label={t('canvasNodes.richText.addTag')}
              data-tip={pinTooltip}
              data-popover-open={popover === 'pin' ? 'true' : undefined}
              disabled={locked}
              onMouseDown={e => { e.preventDefault(); e.stopPropagation(); }}
              onClick={() => setPopover(current => current === 'pin' ? null : 'pin')}
              className={btnClass(popover === 'pin')}
            >
              <PinTagIcon />
              {activePins.length > 0 && (
                <span
                  className="absolute right-1.5 bottom-1.5 h-2 w-2 rounded-full border border-black/20 dark:border-white/40"
                  style={{ backgroundColor: activePins[0] }}
                />
              )}
            </button>
            {popover === 'pin' && (
              <div
                role="toolbar"
                aria-label={t('canvasMedia.toolbar.selectTag')}
                onMouseDown={e => { e.preventDefault(); e.stopPropagation(); }}
                className="absolute left-1/2 top-full z-[140] mt-2 flex -translate-x-1/2 items-center gap-2 rounded-full border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1a1a1e] px-2.5 py-1.5 shadow-[0_16px_40px_rgba(0,0,0,0.55)]"
              >
                <button
                  type="button"
                  data-tip={t('canvasMedia.toolbar.clearTag')}
                  aria-label={t('canvasMedia.toolbar.clearTag')}
                  disabled={activePins.length === 0}
                  onClick={() => onChange({ colorPins: [] })}
                  className="relative flex h-6 w-6 items-center justify-center rounded-full border border-zinc-300 dark:border-white/20 text-zinc-500 dark:text-zinc-300 hover:scale-110 transition-transform disabled:opacity-35 cursor-pointer"
                >
                  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                    <path d="M3.2 8.7 8.7 3.2A1.2 1.2 0 0 1 9.55 2.85H12.2A.8.8 0 0 1 13 3.65v2.65a1.2 1.2 0 0 1-.35.85L7.3 12.8a1 1 0 0 1-1.4 0L3.2 10.1a1 1 0 0 1 0-1.4Z" stroke="currentColor" strokeWidth="1.35" strokeLinejoin="round" />
                    <path d="m4.15 4.15 7.7 7.7" stroke="currentColor" strokeWidth="1.35" strokeLinecap="round" />
                  </svg>
                </button>
                {TEXT_PIN_OPTIONS.map(({ color, label }) => {
                  const pinned = activePins.some(item => item.toLowerCase() === color.toLowerCase());
                  const action = t(pinned ? 'canvasNodes.richText.removeColor' : 'canvasNodes.richText.addColor', { color: t(label) });
                  return (
                    <button
                      key={color}
                      type="button"
                      data-tip={action}
                      aria-label={action}
                      aria-pressed={pinned}
                      onClick={() => {
                        const next = pinned
                          ? activePins.filter(item => item.toLowerCase() !== color.toLowerCase())
                          : [...activePins, color];
                        onChange({ colorPins: next });
                      }}
                      className={`flex h-6 w-6 items-center justify-center rounded-full border transition-transform hover:scale-110 cursor-pointer ${
                        pinned ? 'scale-110 ring-2 ring-white/80 border-white' : 'border-black/15 dark:border-white/25'
                      }`}
                      style={{ backgroundColor: color }}
                    >
                      {pinned && <Check size={12} className="text-white drop-shadow" />}
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        )}
        <button type="button" aria-label={t('canvasNodes.richText.copyAll')} data-tip={t('canvasNodes.richText.copyAll')} className={btnClass(false)} onClick={() => { setPopover(null); handleCopyAll(); }}><Copy size={18}/></button>
        <button ref={fullscreenTrigger} type="button" aria-expanded={fullscreen}
          aria-label={t(fullscreen ? 'canvasNodes.richText.exitFull' : 'canvasNodes.tools.full')}
          data-tip={t(fullscreen ? 'canvasNodes.richText.exitFull' : 'canvasNodes.tools.full')}
          onClick={() => {
            if (fullscreen) {
              closeFullscreen();
              return;
            }
            setPopover(null);
            setFullscreen(true);
            setEditing(!locked);
            requestAnimationFrame(() => {
              if (!locked && editor.current) focusEditorAtEnd(editor.current);
              else fullscreenTrigger.current?.focus({ preventScroll: true });
            });
          }}
          className={btnClass(false)}>{fullscreen ? <Minimize2 size={18} /> : <Maximize2 size={18} />}</button>
      </div>
    </div>
  );
  if (!fullscreen) {
    return <>
      {selected && toolbarEl}
      <div
        data-testid="drawing-preview"
        onDoubleClick={() => {
          if (!locked) {
            setEditing(true);
            requestAnimationFrame(() => {
              if (editor.current) {
                focusEditorAtEnd(editor.current);
                syncActiveState();
              }
            });
          }
        }}
        className={`relative overflow-hidden rounded-[18px] border ${selected ? 'border-zinc-400 dark:border-white/45' : 'border-zinc-200 dark:border-white/[.08]'} bg-white px-4 py-3.5 text-zinc-800 dark:bg-[#1f1f1f] dark:text-zinc-100`}
        style={{height:node.height,color:node.textColor,backgroundColor:referenceStyle && node.textBackground ? node.textBackground : undefined}}
      >
        {(node.colorPins?.length ?? 0) > 0 && (
          <div className="pointer-events-none absolute right-2.5 top-2.5 z-10 flex items-center gap-1">
            {node.colorPins!.map(pin => (
              <span key={pin} className="h-2.5 w-2.5 rounded-full border border-white/40 shadow-sm" style={{ backgroundColor: pin }} />
            ))}
          </div>
        )}
        {!node.content?.trim() && !hasRichStructure && !editing && <span className="pointer-events-none absolute text-sm text-slate-400 dark:text-zinc-500">{t('canvasNodes.editor.editHint')}</span>}
        <div ref={editor} role="textbox" aria-label={t('canvasNodes.editor.textContent')} aria-multiline="true" aria-readonly={!editing || locked} contentEditable={editing && !locked} suppressContentEditableWarning className="canvas-rich-text h-full overflow-auto break-words text-sm leading-6 outline-none" onInput={save} onMouseDown={e=>{if(editing)e.stopPropagation();}} onKeyDown={e=>{if(editing)e.stopPropagation();if(e.key==='Escape'){setEditing(false);editor.current?.blur();}}} onWheel={e=>e.stopPropagation()} onPaste={e=>{if(!editing || locked)return;e.preventDefault();command('insertText',e.clipboardData.getData('text/plain'));}} onDrop={e=>e.preventDefault()} />
      </div>
    </>;
  }
  return <>
    <div data-testid="drawing-preview" style={{height:node.height,visibility:'hidden'}} />
    {createPortal(
      <div role="dialog" aria-modal="true" aria-label={t('canvasNodes.editor.fullEdit')} data-text-node-fullscreen-overlay="true"
        className="fixed inset-0 z-[250] flex items-center justify-center bg-black/[0.72] p-3 sm:p-4"
        onMouseDown={event => { event.stopPropagation(); if (event.button === 0 && event.target === event.currentTarget) closeFullscreen(); }}
        onClick={event => event.stopPropagation()}
        onKeyDown={event => {
          event.stopPropagation();
          if (event.key === 'Escape' && !event.defaultPrevented && !event.nativeEvent.isComposing) closeFullscreen();
        }}>
        <div data-text-node-fullscreen-ui="true"
          className="flex flex-col overflow-hidden rounded-2xl border border-zinc-200 bg-white text-zinc-900 shadow-2xl dark:border-white/15 dark:bg-[#1f1f1f] dark:text-zinc-100"
          style={{ backgroundColor: referenceStyle && node.textBackground ? node.textBackground : undefined }}
          onMouseDown={event => event.stopPropagation()}>
          <div className="flex flex-wrap items-center justify-end gap-2 border-b border-zinc-200 px-3 py-2 dark:border-white/10">
            {toolbarEl}
          </div>
          <div data-scrollable="true" className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden" style={{ overscrollBehavior: 'contain' }}
            onClick={() => { if (!locked) { setEditing(true); editor.current?.focus(); } }}>
            <div ref={editor} role="textbox" aria-label={t('canvasNodes.editor.fullText')} aria-multiline="true" aria-readonly={locked} contentEditable={!locked} suppressContentEditableWarning
              className="canvas-rich-text mx-auto min-h-full w-full max-w-[800px] bg-transparent p-6 outline-none" style={{ color: node.textColor }}
              onInput={save} onMouseDown={e => e.stopPropagation()}
              onWheel={e => e.stopPropagation()} onPaste={e => { if (locked) return; e.preventDefault(); command('insertText', e.clipboardData.getData('text/plain')); }} onDrop={e => e.preventDefault()} />
          </div>
        </div>
      </div>,
      document.body,
    )}
  </>;
}

export interface Entry {
  id: string;
  label: TranslationKey;
  Icon: ComponentType<{ size?: number | string; strokeWidth?: number | string; className?: string }>;
  type: CanvasQuickNodeType;
  description: TranslationKey;
  accepts?: readonly CanvasPortType[];
}
