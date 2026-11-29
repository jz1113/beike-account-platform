import type { Dispatch, JSX, ReactNode, RefObject, SetStateAction } from 'react';
import type { Translator } from '@client/shared/i18n';
import type { CanvasMentionCandidate, CanvasTextRefOption } from './canvasPromptReferenceTypes';
import type { LucideIcon } from 'lucide-react';
import { RichPromptInput, type RichPromptInputRef, type SubjectItem } from '@client/shared/prompt-bar/RichPromptInput';
import { formatMentionDisplayLabel } from '@client/shared/prompt-bar/promptMentionDom';
import { ChevronRight, Search } from 'lucide-react';

type ConnectedChoice = { kind: "media"; key: string; name: string; isVideo: boolean; label: string; subLabel: string | undefined; badge: string; url: string; index: number; shortcut: number | undefined; }
  | { kind: "text"; key: string; name: string; label: string; subLabel: string | undefined; badge: string; token: string; id: string; index: number; shortcut: number | undefined; };

type CandidateChoice = { kind: "candidate"; key: string; candidate: CanvasMentionCandidate; isVideo: boolean; name: string; label: string; subLabel: string; badge: string; url: string | undefined; };

type PromptChoice = ConnectedChoice | CandidateChoice;

interface CanvasPromptContextPanelProps {
  root: RefObject<HTMLDivElement | null>;
  disabled: boolean;
  setMention: Dispatch<SetStateAction<{ query: string; } | null>>;
  leadingSlot: ReactNode;
  ariaLabel: string | undefined;
  t: Translator;
  input: RefObject<RichPromptInputRef | null>;
  value: string;
  onChange: (value: string) => void;
  allSubjects: SubjectItem[];
  references: string[];
  slots: { url: string; name: string; }[];
  resolveMentionSourceNodeId: (mentionName: string, mentionId?: string) => string | null;
  projectId: string | undefined;
  setSwapState: Dispatch<SetStateAction<{ pillEl: HTMLElement; currentName: string; left: number; top: number; } | null>>;
  placeholder: string | undefined;
  textReferences: CanvasTextRefOption[];
  setMenuTop: Dispatch<SetStateAction<number>>;
  setActive: Dispatch<SetStateAction<number>>;
  mention: { query: string; } | null;
  connectedChoices: ConnectedChoice[];
  selectChoice: (chosen: PromptChoice) => void;
  allChoices: PromptChoice[];
  active: number;
  onSubmit: () => void;
  swapState: { pillEl: HTMLElement; currentName: string; left: number; top: number; } | null;
  referenceNodeIds: string[] | undefined;
  CanvasPromptReferenceThumbnail: ({ url, poster, isVideo }: { url: string; poster?: string; isVideo: boolean; }) => JSX.Element;
  listId: string;
  menuTop: number;
  renderChoiceThumb: (item: PromptChoice) => JSX.Element;
  candidateChoices: CandidateChoice[];
  categoryRows: ReadonlyArray<{ key: '图片' | '视频' | '音频' | '文本' | '资产'; label: string; icon: LucideIcon; hasArrow: boolean }>;
  onRequestUpload: (() => void) | undefined;
}

export function renderCanvasPromptContextPanel({
  root, disabled, setMention, leadingSlot, ariaLabel, t,
  input, value, onChange, allSubjects, references, slots, resolveMentionSourceNodeId,
  projectId, setSwapState, placeholder, textReferences, setMenuTop, setActive, mention,
  connectedChoices, selectChoice, allChoices, active, onSubmit, swapState, referenceNodeIds,
  CanvasPromptReferenceThumbnail, listId, menuTop, renderChoiceThumb, candidateChoices, categoryRows, onRequestUpload,
}: CanvasPromptContextPanelProps) {
  return (
    <div
      ref={root}
      data-canvas-editor-body=""
      className={`relative mt-2 mb-1.5 ${disabled ? 'pointer-events-none opacity-60' : ''}`}
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setMention(null);
      }}
    >
      <div data-canvas-prompt-input-row="" className="flex items-start gap-2">
        {leadingSlot}
        <div
          data-canvas-prompt-input-scroll=""
          className="min-h-[80px] max-h-[156px] min-w-0 flex-1 overflow-y-auto no-scrollbar"
        >
          <RichPromptInput
            ariaLabel={ariaLabel || t('canvasFields.prompt')}
            ref={input}
            value={value}
            onChange={onChange}
            allSubjects={allSubjects}
            quickRefImages={references}
            enableMentionSwap={slots.length > 1}
            onHoverMention={(info) => {
              const nodeId = info ? resolveMentionSourceNodeId(info.mentionName, info.mentionId) : null;
              window.dispatchEvent(new CustomEvent('canvas:highlight-ref-node', { detail: { nodeId } }));
            }}
            onActivateMention={(info) => {
              const nodeId = resolveMentionSourceNodeId(info.mentionName, info.mentionId);
              if (nodeId) {
                window.dispatchEvent(
                  new CustomEvent('canvas:focus-node', {
                    detail: { projectId, nodeId, preserveSelection: true },
                  }),
                );
              }
            }}
            onRequestSwapMention={(pillEl, currentMentionName) => {
              const container = root.current;
              if (!container) return;
              const containerRect = container.getBoundingClientRect();
              const pillRect = pillEl.getBoundingClientRect();
              const scale = container.offsetHeight ? containerRect.height / container.offsetHeight : 1;
              setSwapState({
                pillEl,
                currentName: currentMentionName,
                left: scale > 0 ? Math.max(0, (pillRect.left - containerRect.left) / scale) : 0,
                top: scale > 0 ? (pillRect.bottom - containerRect.top) / scale + 6 : 32,
              });
            }}
            placeholder={
              placeholder ||
              (textReferences.length > 0 && !value.trim() ? '@' : t('canvasFields.promptPlaceholder'))
            }
            variant="composer"
            onTriggerAtMenu={(_, query = '') => {
              setSwapState(null);
              const container = root.current;
              const selection = window.getSelection();
              if (container && selection?.rangeCount && container.contains(selection.anchorNode)) {
                const rect = container.getBoundingClientRect();
                const caret = selection.getRangeAt(0).getBoundingClientRect?.();
                const scale = container.offsetHeight ? rect.height / container.offsetHeight : 1;
                setMenuTop(caret && caret.height && scale > 0 ? (caret.bottom - rect.top) / scale + 8 : 28);
              }
              setMention({ query });
              setActive(0);
            }}
            onCloseAtMenu={() => setMention(null)}
            onKeyDown={(event) => {
              if (event.nativeEvent.isComposing) return;
              if (mention) {
                if (event.key === 'Escape') {
                  event.preventDefault();
                  setMention(null);
                  return;
                }
                if (!mention.query && /^[1-9]$/.test(event.key) && connectedChoices.length > 0) {
                  const targetIdx = Number(event.key) - 1;
                  if (connectedChoices[targetIdx]) {
                    event.preventDefault();
                    selectChoice(connectedChoices[targetIdx]);
                    return;
                  }
                }
                if (allChoices.length && ['ArrowDown', 'ArrowUp'].includes(event.key)) {
                  event.preventDefault();
                  setActive((current) => (current + (event.key === 'ArrowDown' ? 1 : allChoices.length - 1)) % allChoices.length);
                  return;
                }
                if (allChoices.length && ['Enter', 'Tab'].includes(event.key)) {
                  event.preventDefault();
                  selectChoice(allChoices[Math.min(active, allChoices.length - 1)]);
                  return;
                }
              }
              if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) {
                event.preventDefault();
                onSubmit();
              }
            }}
          />
        </div>
      </div>

      {/* 内联胶囊原地替换浮层 */}
      {swapState && slots.length > 1 && (
        <div
          data-mention-swap-popover="true"
          style={{ left: swapState.left, top: swapState.top }}
          onMouseDown={(e) => e.preventDefault()}
          className="absolute z-[185] w-48 rounded-2xl border border-slate-200 bg-white p-1.5 shadow-xl dark:border-white/[0.12] dark:bg-[#1e1e22] dark:shadow-[0_18px_48px_rgba(0,0,0,0.8)]"
        >
          <div className="px-2 py-1 text-[11px] font-medium text-slate-400 dark:text-zinc-400">
            {t('canvasNodes.drawing.swapReference')}
          </div>
          <div className="max-h-40 space-y-0.5 overflow-y-auto">
            {slots.map((slot, idx) => {
              const isCurrent = slot.name === swapState.currentName;
              const isVid = slot.name.startsWith('视频');
              return (
                <button
                  key={`${slot.url}-${idx}`}
                  type="button"
                  onClick={() => {
                    input.current?.replaceMentionAtElement(swapState.pillEl, {
                      id: referenceNodeIds?.[idx] ? `canvas-node:${referenceNodeIds[idx]}` : `canvas-ref-${idx}`,
                      name: slot.name,
                      url: slot.url,
                      nodeKind: isVid ? 'video' : 'image',
                    });
                    setSwapState(null);
                  }}
                  className={`flex w-full items-center gap-2 rounded-xl px-2 py-1.5 text-left text-xs transition-colors cursor-pointer ${
                    isCurrent
                      ? 'bg-neutral-200/70 font-medium text-neutral-800 dark:bg-white/12 dark:text-neutral-100'
                      : 'text-slate-700 hover:bg-slate-100 dark:text-zinc-200 dark:hover:bg-white/[0.08]'
                  }`}
                >
                  <span className="block size-6 shrink-0 overflow-hidden rounded-md bg-slate-100 dark:bg-[#2a2a2e]">
                    <CanvasPromptReferenceThumbnail url={slot.url} isVideo={isVid} />
                  </span>
                  <span className="truncate">{formatMentionDisplayLabel(slot.name)}</span>
                </button>
              );
            })}
          </div>
        </div>
      )}

      {/* @ 提及搜索与分类弹窗（同时分区展示已引用与画布参考） */}
      {mention && (
        <div
          id={listId}
          role="listbox"
          aria-label={t('canvasFields.referenceImages')}
          style={{ top: menuTop }}
          className="absolute left-0 z-[180] w-60 overflow-hidden rounded-2xl border border-slate-200 bg-white p-2 text-slate-700 shadow-lg dark:border-white/[0.12] dark:bg-[#1e1e22] dark:text-[#E4E4E7] dark:shadow-[0_18px_48px_rgba(0,0,0,0.8)]"
          onMouseDown={(event) => event.preventDefault()}
        >
          <div className="mb-2 flex items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-xs text-slate-700 dark:border-white/15 dark:bg-[#141417] dark:text-zinc-200">
            <Search size={13} className="shrink-0 text-slate-400 dark:text-zinc-500" />
            <input
              type="text"
              value={mention.query}
              onMouseDown={(e) => e.stopPropagation()}
              onChange={(e) => {
                setMention({ query: e.target.value });
                setActive(0);
              }}
              placeholder={t('common.search')}
              className="w-full bg-transparent text-xs outline-none placeholder:text-slate-400 dark:placeholder:text-zinc-500"
            />
          </div>

          <div className="max-h-48 space-y-0.5 overflow-y-auto">
            {connectedChoices.length > 0 && (
              <>
                <div className="px-2 py-1 text-[11px] font-medium text-slate-400 dark:text-zinc-400">
                  {t('canvasNodes.drawing.referencedSection')}
                </div>
                {connectedChoices.map((item, idx) => {
                  const selected = idx === Math.min(active, allChoices.length - 1);
                  return (
                    <button
                      key={item.key}
                      id={`${listId}-${idx}`}
                      type="button"
                      role="option"
                      aria-selected={selected}
                      onMouseEnter={() => setActive(idx)}
                      onClick={() => selectChoice(item)}
                      className={`flex w-full items-center gap-2.5 rounded-xl px-2 py-1.5 text-left text-xs transition-colors cursor-pointer ${
                        selected
                          ? 'bg-slate-100 font-medium text-slate-900 dark:bg-white/[0.1] dark:text-white'
                          : 'text-slate-600 hover:bg-slate-50 dark:text-zinc-200 dark:hover:bg-white/[0.06]'
                      }`}
                    >
                      {renderChoiceThumb(item)}
                      <span className="min-w-0 flex-1 truncate">
                        {item.label}
                        {item.subLabel ? (
                          <span className="ml-1 text-[11px] text-slate-400 dark:text-zinc-400">· {item.subLabel}</span>
                        ) : null}
                      </span>
                      {item.shortcut ? (
                        <kbd className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] text-slate-400 dark:bg-white/[0.06] dark:text-zinc-400">
                          {item.shortcut}
                        </kbd>
                      ) : null}
                    </button>
                  );
                })}
              </>
            )}

            {candidateChoices.length > 0 && (
              <>
                <div className="mt-1 px-2 py-1 text-[11px] font-medium text-slate-400 dark:text-zinc-400">
                  {t('canvasNodes.drawing.canvasRef')}
                </div>
                {candidateChoices.map((item, rawIdx) => {
                  const index = connectedChoices.length + rawIdx;
                  const selected = index === Math.min(active, allChoices.length - 1);
                  return (
                    <button
                      key={item.key}
                      id={`${listId}-${index}`}
                      type="button"
                      role="option"
                      aria-selected={selected}
                      onMouseEnter={() => setActive(index)}
                      onClick={() => selectChoice(item)}
                      className={`flex w-full items-center gap-2.5 rounded-xl px-2 py-1.5 text-left text-xs transition-colors cursor-pointer ${
                        selected
                          ? 'bg-slate-100 font-medium text-slate-900 dark:bg-white/[0.1] dark:text-white'
                          : 'text-slate-600 hover:bg-slate-50 dark:text-zinc-200 dark:hover:bg-white/[0.06]'
                      }`}
                    >
                      {renderChoiceThumb(item)}
                      <span className="min-w-0 flex-1 truncate">{item.label}</span>
                      <span className="shrink-0 rounded bg-slate-100 px-1.5 py-0.5 text-[10px] text-slate-400 dark:bg-white/[0.06] dark:text-zinc-400">
                        +{item.subLabel}
                      </span>
                    </button>
                  );
                })}
              </>
            )}
          </div>

          {!allChoices.length && (
            <p className="px-2 py-2 text-xs text-slate-500 dark:text-zinc-500">
              {references.length || textReferences.length ? t('canvasFields.noMatches') : t('canvasFields.noReferences')}
            </p>
          )}

          <div className="mt-1.5 border-t border-slate-100 pt-1.5 dark:border-white/[0.08]">
            <div className="px-2 py-1 text-[11px] font-medium text-slate-400 dark:text-zinc-400">{t('canvasFields.mentions')}</div>
            {categoryRows.map((cat) => {
              const Icon = cat.icon;
              return (
                <button
                  key={cat.key}
                  type="button"
                  onClick={() => {
                    if ((cat.key === '图片' || cat.key === '视频') && onRequestUpload) {
                      setMention(null);
                      onRequestUpload();
                      return;
                    }
                    setMention({ query: cat.key === '文本' ? '文本' : cat.key === '图片' ? '图片' : cat.key === '视频' ? '视频' : '' });
                    setActive(0);
                  }}
                  className="flex w-full items-center justify-between rounded-xl px-2 py-1.5 text-xs text-slate-600 hover:bg-slate-50 dark:text-zinc-200 dark:hover:bg-white/[0.06] cursor-pointer"
                >
                  <span className="inline-flex items-center gap-2.5">
                    <Icon size={14} className="text-slate-400 dark:text-zinc-400" />
                    <span>{cat.label}</span>
                  </span>
                  {cat.hasArrow && <ChevronRight size={13} className="text-slate-400 dark:text-zinc-500" />}
                </button>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}
