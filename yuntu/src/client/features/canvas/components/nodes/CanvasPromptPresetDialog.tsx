import { useId, useState } from 'react';
import { ChevronLeft, ChevronRight, Link2, Trash2, X } from 'lucide-react';
import { useI18n } from '@client/shared/i18n';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import type { CanvasPromptTemplate } from '../../model/canvasPromptPresets';

const quiet = 'grid size-8 shrink-0 place-items-center rounded-lg text-zinc-600 hover:bg-zinc-100 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 disabled:opacity-35 dark:text-zinc-300 dark:hover:bg-white/10';
const primary = 'inline-flex min-h-9 items-center gap-2 rounded-lg bg-neutral-800 text-white hover:bg-neutral-700 dark:bg-neutral-100 dark:text-neutral-900 dark:hover:bg-neutral-200 px-3 text-sm font-medium focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 disabled:opacity-45';

export function CanvasPromptPresetDialog({ item, editing, owned, disabled, storageError, previous, next, onClose, onApply, onSave, onDelete }: {
  item: CanvasPromptTemplate;
  editing: boolean;
  owned: boolean;
  storageError?: 'storageError' | 'storageConflict';
  disabled: boolean;
  previous?: () => void;
  next?: () => void;
  onClose: () => void;
  onApply: () => boolean;
  onSave: (values: { name: string; prompt: string }) => Promise<void>;
  onDelete: () => Promise<void>;
}) {
  const { t } = useI18n();
  const titleId = useId();
  const dialog = useModalDialog(true, onClose, { initialFocusSelector: editing ? 'input' : '[data-preset-heading]' });
  const [name, setName] = useState(item.name);
  const [prompt, setPrompt] = useState(item.prompt);
  const [linkError, setError] = useState<'linkFailed'>();
  const error = storageError ?? linkError;
  const newName = name.trim();
  const newPrompt = prompt.trim();
  const unchanged = newName === item.name && newPrompt === item.prompt;

  return (
    <div className="absolute inset-0 z-10 grid place-items-center bg-black/60 p-3 backdrop-blur-[2px]"
      onClick={event => { event.stopPropagation(); if (event.target === event.currentTarget) onClose(); }}>
      <section ref={dialog} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1}
        className="flex max-h-[calc(100dvh-1.5rem)] w-full max-w-[32rem] flex-col overflow-hidden rounded-2xl border border-zinc-200 bg-white p-4 text-zinc-900 shadow-2xl outline-none sm:p-5 dark:border-white/12 dark:bg-[#23221f] dark:text-zinc-100">
        <header className="mb-3 flex shrink-0 items-center gap-1.5">
          <h3 id={titleId} data-preset-heading tabIndex={-1} className="mr-auto min-w-0 break-words text-sm font-semibold outline-none sm:text-base">
            {editing ? t('canvasNodes.presets.editTitle') : item.name}
          </h3>
          {!editing && (previous || next) && <>
            <button type="button" disabled={!previous} onClick={previous} aria-label={t('canvasNodes.presets.previous')} className={quiet}><ChevronLeft size={16} aria-hidden="true" /></button>
            <button type="button" disabled={!next} onClick={next} aria-label={t('canvasNodes.presets.next')} className={quiet}><ChevronRight size={16} aria-hidden="true" /></button>
          </>}
          {!editing && owned && (
            <button type="button" aria-label={t('canvasFields.lighting.deleteTemplate', { name: item.name })}
              className={quiet} onClick={() => void onDelete()}><Trash2 size={15} aria-hidden="true" /></button>
          )}
          <button type="button" aria-label={t('common.close')} onClick={onClose} className={quiet}><X size={16} aria-hidden="true" /></button>
        </header>
        {editing ? (
          <form className="flex min-h-0 flex-col gap-3"
            onSubmit={event => { event.preventDefault(); void onSave({ name: newName, prompt: newPrompt }); }}>
            <input value={name} onChange={event => setName(event.target.value)} aria-label={t('canvasFields.lighting.templateName')}
              className="h-9 shrink-0 rounded-lg border border-zinc-200 bg-zinc-50 px-3 text-sm focus:outline-2 focus:outline-neutral-500 dark:focus:outline-neutral-400 dark:border-white/12 dark:bg-white/6" />
            <textarea aria-label={t('canvasNodes.presets.promptBody')} value={prompt} onChange={event => setPrompt(event.target.value)}
              className="h-[min(42dvh,18rem)] min-h-16 resize-none rounded-xl border border-zinc-200 bg-zinc-50 p-3 text-sm leading-6 focus:outline-2 focus:outline-neutral-500 dark:focus:outline-neutral-400 dark:border-white/10 dark:bg-black/20" />
            {error && <p role="alert" className="text-xs text-rose-600 dark:text-rose-300">{t(`canvasNodes.presets.${error}`)}</p>}
            <div className="flex shrink-0 justify-end gap-2">
              <button type="button" onClick={onClose} className="rounded-lg px-3 py-1.5 text-sm hover:bg-zinc-100 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 dark:hover:bg-white/10">{t('common.cancel')}</button>
              <button type="submit" disabled={!newName || !newPrompt || (owned && unchanged)} className={primary}>
                {t(owned ? 'common.save' : 'canvasNodes.presets.saveAsMine')}
              </button>
            </div>
          </form>
        ) : (
          <>
            <div role="region" aria-label={t('canvasNodes.presets.preview')} tabIndex={0}
              className="h-[min(46dvh,20rem)] min-h-0 overflow-y-auto overscroll-contain whitespace-pre-wrap break-words rounded-xl bg-zinc-100 p-3 text-sm leading-7 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 dark:bg-white/6">
              {item.prompt}
            </div>
            {error && <p role="alert" className="mt-2 text-xs text-rose-600 dark:text-rose-300">{t(`canvasNodes.presets.${error}`)}</p>}
            <div className="mt-4 flex shrink-0 justify-end">
              <button type="button" disabled={disabled} className={primary} onClick={() => { if (!onApply()) setError('linkFailed'); }}>
                <Link2 size={15} aria-hidden="true" />{t('canvasNodes.presets.addToCanvas')}
              </button>
            </div>
          </>
        )}
      </section>
    </div>
  );
}
