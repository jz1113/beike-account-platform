import { useI18n } from '@client/shared/i18n';
import { Ellipsis, Eye, Link2, Plus, Search, SlidersHorizontal, X } from 'lucide-react';
import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { createPortal } from 'react-dom';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import {
  changeCustomPromptTemplate, readCustomPromptTemplates, readRecentCanvasPromptPresets, recordCanvasPromptPresetUse,
  watchCustomPromptTemplates, type TemplateChange,
} from '../../application/canvasCustomPromptTemplates';
import { canvasPromptPresets, type CanvasPromptCategory, type CanvasPromptTemplate } from '../../model/canvasPromptPresets';
import { CanvasPromptPresetDialog } from './CanvasPromptPresetDialog';
import { CanvasPromptPresetMenu } from './CanvasPromptPresetMenu';
import './canvasPromptPresetLibrary.css';

type Library = 'official' | 'custom' | 'recent';
type Category = CanvasPromptCategory | 'all';

const libraries: readonly Library[] = ['custom', 'official', 'recent'];
const control = 'rounded-lg focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 disabled:cursor-not-allowed disabled:opacity-50';
const quiet = 'text-zinc-600 hover:bg-zinc-100 hover:text-zinc-900 dark:text-zinc-300 dark:hover:bg-white/10 dark:hover:text-white';
const normalizeSearch = (value: string) => value.toLowerCase().replace(/\s+/g, '');

export function CanvasPromptLibraryDialog({
  currentPrompt, disabled, isVideo, onApply, onClose,
}: {
  currentPrompt?: string;
  disabled: boolean;
  isVideo: boolean;
  onApply: (preset: CanvasPromptTemplate) => boolean;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const headingId = useId();
  const searchRef = useRef<HTMLInputElement>(null);
  const gallery = useRef<HTMLDivElement>(null);
  const detailOrigin = useRef<string>(undefined);
  const [customTemplates, setCustomTemplates] = useState<CanvasPromptTemplate[]>([]);
  const [recent] = useState(readRecentCanvasPromptPresets);
  const [library, setLibrary] = useState<Library>('official');
  const [category, setCategory] = useState<Category>('all');
  const [query, setQuery] = useState('');
  const [detail, setDetail] = useState<{ item: CanvasPromptTemplate; editing: boolean; owned: boolean }>();
  const [menu, setMenu] = useState<{ item: CanvasPromptTemplate; anchor: HTMLButtonElement }>();
  const [copyStatus, setCopyStatus] = useState<'copied' | 'copyFailed'>();
  const [adding, setAdding] = useState(false);
  const [newName, setNewName] = useState('');
  const [storageError, setStorageError] = useState<'storageError' | 'storageConflict'>();
  const saving = useRef(false);
  useEffect(() => {
    let active = true;
    const refresh = () => {
      void readCustomPromptTemplates().then(items => { if (active) setCustomTemplates(items); })
        .catch(() => { if (active) setStorageError('storageError'); });
    };
    const stop = watchCustomPromptTemplates(refresh);
    refresh();
    return () => { active = false; stop(); };
  }, []);
  const [linkError, setLinkError] = useState(false);
  const hasDraft = Boolean(currentPrompt?.trim());
  const closeMenu = useCallback((restoreFocus: boolean) => {
    setMenu(undefined);
    if (restoreFocus) menu?.anchor.focus({ preventScroll: true });
  }, [menu]);
  const dialog = useModalDialog(true, () => {
    if (menu) closeMenu(true);
    else onClose();
  }, { initialFocusSelector: 'input[type=search]' });

  const presets = canvasPromptPresets(isVideo);
  const categories: Category[] = ['all', ...new Set(presets.map(item => item.category))];
  const custom = customTemplates.map(item => ({ ...item, category: 'custom' as const, summary: '', aliases: [] }));
  const byId = new Map([...presets, ...custom].map(item => [item.id, item]));
  const items = library === 'official' ? presets : library === 'custom' ? custom : recent.flatMap(id => byId.get(id) ?? []);
  const search = normalizeSearch(query);
  const results = items.filter(item =>
    (library !== 'official' || category === 'all' || category === item.category) &&
    [item.name, item.summary, item.prompt, ...(item.aliases ?? [])].some(text => normalizeSearch(text).includes(search)),
  );

  useEffect(() => { if (gallery.current) gallery.current.scrollTop = 0; }, [library, category, search]);
  const currentIndex = detail ? results.findIndex(item => item.id === detail.item.id) : -1;

  function switchLibrary(next: Library) {
    setLibrary(next);
    setCategory('all');
    setAdding(false);
    setNewName('');
    setLinkError(false);
  }

  function openDetail(item: CanvasPromptTemplate, editing: boolean) {
    closeMenu(false);
    setStorageError(undefined);
    setCopyStatus(undefined);
    detailOrigin.current = item.id;
    setDetail({ item, editing, owned: customTemplates.some(template => template.id === item.id) });
  }

  function closeDetail() {
    const itemId = detailOrigin.current;
    setDetail(undefined);
    requestAnimationFrame(() => {
      const card = [...(gallery.current?.querySelectorAll<HTMLButtonElement>('[data-preset-id]') ?? [])]
        .find(button => button.dataset.presetId === itemId);
      (card ?? searchRef.current)?.focus({ preventScroll: true });
    });
  }

  function apply(item: CanvasPromptTemplate) {
    if (!onApply(item)) return false;
    recordCanvasPromptPresetUse(item.id);
    onClose();
    return true;
  }

  async function copy(item: CanvasPromptTemplate) {
    closeMenu(true);
    try {
      await navigator.clipboard.writeText(item.prompt);
      setCopyStatus('copied');
    } catch {
      setCopyStatus('copyFailed');
    }
  }

  async function saveTemplate(change: TemplateChange) {
    if (saving.current) return false;
    saving.current = true;
    try {
      const { items, conflict } = await changeCustomPromptTemplate(change);
      setCustomTemplates(items);
      setStorageError(conflict ? 'storageConflict' : undefined);
      return !conflict;
    } catch {
      setStorageError('storageError');
      return false;
    } finally { saving.current = false; }
  }

  async function saveDraft(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const name = newName.trim();
    const prompt = currentPrompt?.trim();
    if (disabled || !name || !prompt) return;
    if (await saveTemplate({ next: { id: `custom-${crypto.randomUUID()}`, name, prompt } })) {
      setQuery('');
      switchLibrary('custom');
      searchRef.current?.focus();
    }
  }

  async function saveEdited(item: CanvasPromptTemplate, owned: boolean, values: { name: string; prompt: string }) {
    const next = { ...values, id: owned ? item.id : `custom-${crypto.randomUUID()}` };
    if (await saveTemplate({ previous: owned ? item : undefined, next })) closeDetail();
  }

  return createPortal(
    <div
      className="fixed inset-0 z-[220] grid place-items-center bg-black/55 p-3 sm:p-5"
      onPointerDown={event => event.stopPropagation()}
      onMouseDown={event => event.stopPropagation()}
      onWheel={event => event.stopPropagation()}
      onKeyDown={event => event.stopPropagation()}
      onClick={event => {
        event.stopPropagation();
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div ref={dialog} role="dialog" aria-modal="true" aria-labelledby={headingId} tabIndex={-1} aria-hidden={detail ? true : undefined} inert={Boolean(detail)}
        className="flex h-[min(86dvh,46rem)] w-full max-w-[60rem] flex-col overflow-hidden rounded-3xl border border-zinc-200 bg-white text-zinc-900 shadow-2xl outline-none dark:border-white/12 dark:bg-[#1d1c1b] dark:text-zinc-100">
        <h2 id={headingId} className="sr-only">{t('canvasNodes.presets.title')}</h2>
        <header className="flex min-h-12 shrink-0 items-center gap-2 border-b border-zinc-200/70 px-3 sm:px-4 dark:border-white/8">
          <nav aria-label={t('canvasNodes.presets.libraries')} className="mr-auto flex min-w-0 items-stretch gap-3 self-stretch overflow-x-auto sm:gap-5">
            {libraries.map(item => (
              <button key={item} type="button" aria-pressed={library === item} onClick={() => switchLibrary(item)}
                className="shrink-0 border-b-2 border-transparent px-0.5 text-xs font-medium whitespace-nowrap text-zinc-500 hover:text-zinc-950 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 aria-pressed:border-neutral-600 aria-pressed:text-zinc-900 sm:text-sm dark:text-zinc-400 dark:hover:text-white dark:aria-pressed:border-neutral-300 dark:aria-pressed:text-white">
                {t(`canvasNodes.presets.${item}`)}
              </button>
            ))}
          </nav>
          <button type="button" aria-label={t('common.close')} className={`${control} ${quiet} grid size-8 shrink-0 place-items-center`} onClick={onClose}>
            <X size={16} aria-hidden="true" />
          </button>
        </header>

        {linkError && <p role="alert" className="px-4 pt-2 text-xs text-rose-700 dark:text-rose-300">{t('canvasNodes.presets.linkFailed')}</p>}
        {copyStatus && <p role="status" className="px-4 pt-2 text-xs text-zinc-600 dark:text-zinc-300">{t(`canvasNodes.presets.${copyStatus}`)}</p>}
        {storageError && <p role="status" className="px-4 pt-2 text-xs text-rose-700 dark:text-rose-300">{t(`canvasNodes.presets.${storageError}`)}</p>}

        <div className="flex shrink-0 flex-wrap items-center gap-2 px-3 py-3 text-xs sm:px-4">
          <label className="flex h-8 min-w-28 flex-1 items-center gap-2 rounded-lg bg-zinc-100 px-2.5 focus-within:ring-1 focus-within:ring-neutral-500 dark:focus-within:ring-neutral-400 sm:max-w-72 dark:bg-white/8">
            <Search size={14} className="shrink-0 text-zinc-500 dark:text-zinc-400" aria-hidden="true" />
            <input ref={searchRef} type="search" aria-label={t('canvasNodes.presets.search')} placeholder={t('canvasNodes.presets.search')}
              value={query} onChange={event => { setQuery(event.target.value); setLinkError(false); }}
              className="min-w-0 flex-1 bg-transparent text-zinc-900 outline-none dark:text-white" />
          </label>
          {library === 'official' && (
            <label className={`${control} ${quiet} ml-auto inline-flex h-8 items-center gap-1.5 px-2`}>
              <SlidersHorizontal size={14} aria-hidden="true" />
              <select aria-label={t('canvasNodes.presets.category')} value={category}
                onChange={event => setCategory(event.target.value as Category)}
                className="min-w-0 cursor-pointer rounded bg-transparent focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 dark:[color-scheme:dark]">
                {categories.map(item => <option value={item} key={item}>{t(`canvasNodes.presets.categories.${item}`)}</option>)}
              </select>
            </label>
          )}
          {library === 'custom' && hasDraft && !adding && (
            <button type="button" disabled={disabled} onClick={() => setAdding(true)}
              className={`${control} ${quiet} inline-flex h-8 items-center gap-1.5 px-2.5`}>
              <Plus size={14} aria-hidden="true" />
              {t('canvasNodes.presets.saveDraft')}
            </button>
          )}
        </div>
        {adding && (
          <form onSubmit={saveDraft} className="flex shrink-0 flex-wrap items-center gap-2 px-3 pb-3 text-xs sm:px-4">
            <input autoFocus type="text" aria-label={t('canvasFields.lighting.templateName')} placeholder={t('canvasFields.lighting.templateName')}
              value={newName} onChange={event => setNewName(event.target.value)}
              className={`${control} h-8 min-w-28 flex-1 border border-zinc-200 bg-white px-2.5 sm:max-w-72 dark:border-white/15 dark:bg-black/20`} />
            <button type="submit" disabled={disabled || !newName.trim() || !hasDraft}
              className={`${control} h-8 bg-neutral-800 text-white hover:bg-neutral-700 dark:bg-neutral-100 dark:text-neutral-900 dark:hover:bg-neutral-200 px-3`}>{t('common.save')}</button>
            <button type="button" className={`${control} ${quiet} h-8 px-2.5`}
              onClick={() => { setAdding(false); setNewName(''); searchRef.current?.focus(); }}>{t('common.cancel')}</button>
          </form>
        )}
        <div ref={gallery} className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-3 pb-4 sm:px-4">
          {results.length ? (
            <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,7.15rem),1fr))] gap-x-2.5 gap-y-3">
              {results.map(item => (
                <article key={item.id} className="canvas-preset-card min-w-0">
                  <div className="relative">
                    <button type="button" aria-label={item.name} data-preset-id={item.id} onClick={() => openDetail(item, false)}
                      className={`${control} block h-32 w-full min-w-0 border border-zinc-200/80 bg-zinc-100/80 px-2.5 py-2 text-left text-xs leading-[1.55] text-zinc-600 hover:border-neutral-400 hover:bg-neutral-200/70 dark:border-white/8 dark:bg-white/6 dark:text-zinc-300 dark:hover:border-white/24 dark:hover:bg-white/10`}>
                      <span className="line-clamp-6 whitespace-pre-line break-words">{item.prompt}</span>
                      <Eye size={15} aria-hidden="true" className="canvas-preset-card-action !pointer-events-none absolute right-2 top-2 rounded bg-zinc-100/95 p-0.5 dark:bg-zinc-800" />
                    </button>
                    <button type="button" disabled={disabled}
                      aria-label={t('canvasNodes.presets.applyCard', { name: item.name })}
                      onClick={() => { if (!apply(item)) setLinkError(true); }}
                      className={`${control} canvas-preset-card-action absolute bottom-2 left-1/2 inline-flex min-h-7 -translate-x-1/2 items-center justify-center gap-1 whitespace-nowrap border border-zinc-200 bg-white px-2 text-xs font-medium text-neutral-900 shadow-md hover:bg-neutral-100 dark:border-white/12 dark:bg-neutral-100 dark:hover:bg-neutral-200`}>
                      <Link2 size={12} aria-hidden="true" />{t('canvasNodes.presets.addToCanvas')}
                    </button>
                  </div>
                  <div className="flex min-h-8 items-center gap-0.5 pt-0.5">
                    <span title={item.name} className="min-w-0 flex-1 truncate text-xs font-medium">{item.name}</span>
                    <button type="button" aria-haspopup="menu" aria-expanded={menu?.item.id === item.id}
                      aria-label={t('canvasNodes.presets.cardActions', { name: item.name })}
                      onClick={event => {
                        if (menu?.item.id === item.id) closeMenu(true);
                        else setMenu({ item, anchor: event.currentTarget });
                      }}
                      className={`${control} ${quiet} grid size-7 shrink-0 place-items-center`}>
                      <Ellipsis size={16} aria-hidden="true" />
                    </button>
                  </div>
                </article>
              ))}
            </div>
          ) : (
            <p role="status" className="px-2 py-14 text-center text-sm text-zinc-600 dark:text-zinc-300">
              {t(!search && library === 'custom' ? 'canvasNodes.presets.noCustom'
                : !search && library === 'recent' ? 'canvasNodes.presets.noRecent' : 'canvasNodes.presets.noResults')}
            </p>
          )}
        </div>
        {menu && (
          <CanvasPromptPresetMenu anchor={menu.anchor} onClose={closeMenu}
            onCopy={() => void copy(menu.item)} onEdit={() => openDetail(menu.item, true)}
            onView={() => openDetail(menu.item, false)} />
        )}
      </div>
      {detail && (
        <CanvasPromptPresetDialog key={detail.item.id} item={detail.item} editing={detail.editing}
          owned={detail.owned} disabled={disabled} storageError={storageError}
          previous={currentIndex > 0 ? () => openDetail(results[currentIndex - 1], false) : undefined}
          next={currentIndex >= 0 && currentIndex + 1 < results.length ? () => openDetail(results[currentIndex + 1], false) : undefined}
          onClose={closeDetail} onApply={() => apply(detail.item)} onSave={values => saveEdited(detail.item, detail.owned, values)}
          onDelete={async () => {
            if (await saveTemplate({ previous: detail.item })) closeDetail();
          }} />
      )}
    </div>,
    document.body,
  );
}
