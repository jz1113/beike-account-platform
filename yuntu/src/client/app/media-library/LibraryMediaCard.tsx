import { useI18n } from '@client/shared/i18n';
import { describeServiceError, formatServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Check, ChevronDown, X } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { collectCustomMedia, removeCollectedMedia, mediaFolderKinds, libraryMediaKey, moveLibraryMedia } from "@client/features/assets/application/customAssetStore";
import { buildScriptStoryboard, storyboardStyle } from '@client/features/sales/model/salesScriptStoryboard';
import '@client/features/sales/components/salesStoryboardTable.css';
import { type LibraryMedia, type LibraryEntry, type ScriptEntry } from './mediaIndex';
import { categoryPathLabel, LibraryMediaCard, MediaDeleteControl, SalesStoryboardTable } from "./LibraryMediaCardContent";
import type { FilterDropdownOption } from "./LibraryMediaCardContent";

export type { FilterDropdownOption } from "./LibraryMediaCardContent";

export function MediaFilterDropdown({ prefix, value, resetValue = '', options, onChange }: {
  prefix: string;
  value: string;
  resetValue?: string;
  options: FilterDropdownOption[];
  onChange: (next: string) => void;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);
  const activeOption = options.find(opt => opt.value === value);

  useEffect(() => {
    if (!open) return;
    function handlePointerDown(event: MouseEvent) {
      if (wrapRef.current && !wrapRef.current.contains(event.target as Node)) {
        setOpen(false);
      }
    }
    window.addEventListener('mousedown', handlePointerDown);
    return () => {
      window.removeEventListener('mousedown', handlePointerDown);
    };
  }, [open]);

  if (!options.length) return null;

  return (
    <div ref={wrapRef} className={`bml-dropdown${open ? ' is-open' : ''}`} onKeyDown={event => {
      if (event.key === 'Escape' && open) {
        event.preventDefault();
        event.stopPropagation();
        setOpen(false);
        wrapRef.current?.querySelector('button')?.focus();
      }
    }}>
      <button
        type="button"
        className="bml-dropdown-trigger"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={t('assets.production.filter', { field: prefix })}
        onClick={() => setOpen(prev => !prev)}
      >
        {activeOption ? (
          <>
            <span className="bml-dropdown-prefix">{prefix}</span>
            <strong className="bml-dropdown-current">{activeOption.label}</strong>
            <span className="bml-dropdown-badge">{activeOption.count}</span>
          </>
        ) : (
          <strong className="bml-dropdown-current">{prefix}</strong>
        )}
        <ChevronDown size={14} className="bml-dropdown-chevron" aria-hidden="true" />
      </button>
      {open && (
        <div className="bml-dropdown-menu" role="listbox" aria-label={t('assets.production.options', { field: prefix })}>
          {options.map(opt => {
            const selected = opt.value === value;
            return (
              <button
                key={opt.value}
                type="button"
                role="option"
                aria-selected={selected}
                className={`bml-dropdown-option${selected ? ' is-selected' : ''}`}
                onClick={() => {
                  onChange(selected ? resetValue : opt.value);
                  setOpen(false);
                }}
              >
                <span className="bml-dropdown-check">{selected && <Check size={13} />}</span>
                <span className="bml-dropdown-option-label">{opt.label}</span>
                <span className="bml-dropdown-option-count">{opt.count}</span>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

function MediaMoveDialog({ items, source, folders, onClose, onMoved }: {
  items: LibraryEntry[]; source: string; folders: string[]; onClose: () => void; onMoved: (path: string) => void;
}) {
  const { t } = useI18n();
  const dialog = useRef<HTMLDialogElement>(null);
  const [destination, setDestination] = useState('');
  const [error, setError] = useState<ServiceMessage>();
  const targets = folders.filter(path => {
    const kind = mediaFolderKinds[path.split('/')[0]];
    return path !== source && (!kind || items.every(item => item.kind === kind));
  });
  const target = targets.includes(destination) ? destination : targets[0] || '';
  useEffect(() => {
    const element = dialog.current;
    element?.showModal();
    return () => element?.close();
  }, []);
  return <dialog ref={dialog} className="bml-move-dialog" aria-label={t('assets.production.moveTarget')} onCancel={onClose}>
    <form onSubmit={event => {
      event.preventDefault();
      try { moveLibraryMedia(items, source, target, folders); onMoved(target); }
      catch (cause) { setError(describeServiceError(cause, 'assets.production.moveFailed')); }
    }}>
      <h3>{t('assets.production.moveHeading', { count: items.length })}</h3>
      <p>{source ? t('assets.production.moveFrom', { source: categoryPathLabel(source, t) }) : t('assets.production.moveHint')}</p>
      {targets.length ? <label>{t('assets.production.moveTarget')}<select autoFocus value={target}
        onChange={event => { setDestination(event.target.value); setError(undefined); }}>
        {targets.map(path => <option key={path} value={path}>{categoryPathLabel(path, t)}</option>)}
      </select></label> : <p>{t('assets.production.moveUnavailable')}</p>}
      {error && <p role="alert">{t(error.key, error.params)}</p>}
      <footer>
        <button type="button" onClick={onClose}>{t('common.cancel')}</button>
        <button type="submit" disabled={!target}>{t('assets.production.move')}</button>
      </footer>
    </form>
  </dialog>;
}

export function MediaLibraryResults({ items, leadingCard, groupRoots, folder, folders, onNotice, onMoved, onPreview, onInsert, onDragChange }: {
  items: LibraryEntry[]; leadingCard?: ReactNode; groupRoots?: readonly string[]; folder: string; folders: string[];
  onNotice: (message: string) => void; onMoved: (path: string) => void; onPreview: (item: LibraryEntry) => void;
  onInsert?: (item: LibraryMedia) => void; onDragChange?: (dragging: boolean) => void;
}) {
  const { t } = useI18n();
  const [moving, setMoving] = useState<LibraryEntry[] | null>(null);
  const groups = new Map<string, LibraryEntry[]>(groupRoots?.map(root => [root, []]));
  if (groupRoots) {
    for (const item of items) {
      const root = item.folders[0]?.split('/')[0] ?? '';
      const group = groups.get(root);
      if (group) group.push(item);
      else groups.set(root, [item]);
    }
  }

  const renderGrid = (entries: LibraryEntry[], firstCard?: ReactNode) => (
    <div className="bml-items grid">
      {firstCard}
      {entries.map(item => (
        <LibraryMediaCard key={libraryMediaKey(item)} item={item} folder={folder} onNotice={onNotice}
          onMove={() => setMoving([item])}
          onPreview={onPreview} onInsert={onInsert} onDragChange={onDragChange}/>
      ))}
    </div>
  );

  return <>
    {groupRoots ? (
      <div className="bml-result-groups">
        {[...groups].filter(([, entries]) => entries.length > 0).map(([root, entries]) => (
          <section key={root} className="bml-result-group">
            <h3>{root ? categoryPathLabel(root, t) : t('assets.production.otherMedia')} <small>{t('assets.totalCount', { count: entries.length })}</small></h3>
            {renderGrid(entries)}
          </section>
        ))}
      </div>
    ) : renderGrid(items, leadingCard)}
    {moving && <MediaMoveDialog items={moving} source={folder} folders={folders} onClose={() => setMoving(null)}
      onMoved={path => { setMoving(null); onNotice(t('assets.production.moved', { count: moving.length, folder: categoryPathLabel(path, t) })); onMoved(path); }}/>}
  </>;
}

export function ScriptDetail({ item, folder, onClose, onNotice, collectionControls }: {
  item: ScriptEntry;
  folder: string;
  collectionControls?: ReactNode;
  onNotice: (value: string) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const { script, depthVideoUrl } = item.record;
  const shots = useMemo(() => buildScriptStoryboard(script, t), [script, t]);
  const [index, setIndex] = useState(0);
  const [failedUrl, setFailedUrl] = useState('');
  const player = useRef<HTMLVideoElement>(null);
  const dialogRef = useModalDialog(true, onClose, { initialFocusSelector: '[data-action-detail-close]' });
  const playbackUrl = depthVideoUrl && proxyMediaUrl(depthVideoUrl, { asVideo: true });
  const shot = shots[index];

  function selectShot(next: number) {
    setIndex(next);
    if (player.current && player.current.readyState >= 1) {
      player.current.currentTime = shots[next].segments[0].beat.start;
    }
  }

  return <div ref={dialogRef} tabIndex={-1} className="bml-script-detail" role="dialog" aria-modal="true" aria-label={t('salesAssets.scriptDetail.title')}>
    <div className="bml-script-heading">
      <div><small>{t('salesAssets.scriptDetail.breadcrumb')}</small><h2>{item.name}</h2></div>
      {collectionControls}
      <div className="bml-detail-actions">
        {item.sources && <MediaDeleteControl sources={item.sources} folder={item.classificationMoved ? '' : folder} onDeleted={onClose} onNotice={onNotice}/>}
        <button onClick={onClose} data-action-detail-close aria-label={t('salesAssets.scriptDetail.close')}><X size={18}/></button>
      </div>
    </div>
    {script.review.length > 0 && <ul>{script.review.map((note, index) => <li key={index}>{note}</li>)}</ul>}
    <div className="bml-script-columns">
      <section className="bml-shot-player" aria-label={t('salesAssets.scriptDetail.player')}>
        <h3>{t('salesAssets.scriptDetail.depth')}</h3>
        {playbackUrl && depthVideoUrl !== failedUrl ? <video key={depthVideoUrl} ref={player} controls playsInline preload="metadata" aria-label={t('salesAssets.scriptDetail.depth')}
          src={playbackUrl}
          onError={() => setFailedUrl(depthVideoUrl || '')}
          onLoadedMetadata={event => { if (shot) event.currentTarget.currentTime = shot.segments[0].beat.start; }}
          onTimeUpdate={event => {
            const time = event.currentTarget.currentTime;
            const next = shots.findIndex(({ segments: [{ beat }] }) => time >= beat.start && time < beat.end);
            if (next >= 0) setIndex(next);
          }}/> : depthVideoUrl ? <>
          <p role="status">{t('salesAssets.scriptDetail.failed')}</p>
          <button type="button" onClick={() => setFailedUrl('')}>{t('salesAssets.scriptDetail.reload')}</button>
        </> : <p role="status">{t(item.record.depthTaskId ? 'salesAssets.scriptDetail.pending' : 'salesAssets.scriptDetail.noDepth')}</p>}
        {shot && <small>{t('salesAssets.scriptDetail.shot', { number: shot.number, range: shot.range })}</small>}
        {shot?.segments[0].beat.actionTemplate && <div className="bml-action-cue"><h4>{t('salesAssets.scriptDetail.reuse')}</h4><p>{shot.segments[0].beat.actionTemplate}</p></div>}
      </section>
      <section className="bml-shot-document" aria-label={t('salesAssets.scriptDetail.reading')}>
        <h3>{t('salesAssets.scriptDetail.overview')}</h3>
        <p className="bml-shot-stats">{t('salesAssets.scriptDetail.stats', { seconds: script.durationSec, shots: script.shots.length, segments: shots.length })}</p>
        <SalesStoryboardTable rows={shots} selected={index} onSelect={selectShot}/>
        {(script.overview || script.visualSpec.styleSummary || script.visualSpec.lighting) && <section className="bml-shot-context">
          <h3>{t('salesAssets.scriptDetail.context')}</h3><p>{script.overview}</p>
          {(script.visualSpec.styleSummary || script.visualSpec.lighting) && <p>{storyboardStyle(script, t)}</p>}
        </section>}
      </section>
    </div>
  </div>;
}

export function MediaCollectionControls({ item, folder, saved, onDone }: {
  item: LibraryEntry; folder: string; saved: string[]; onDone: (message: string, path: string) => void;
}) {
  const { t } = useI18n();
  const paths = saved.filter(path => {
    const kind = mediaFolderKinds[path.split('/')[0]];
    return !kind || item.kind === kind;
  });
  const [selected, setSelected] = useState('');
  const [error, setError] = useState('');
  const target = paths.includes(selected) ? selected : paths[0];
  const [saving, setSaving] = useState(false);
  const saveLock = useRef(false);
  if (!target) return null;
  return (
    <div className="bml-collect">
      <select aria-label={t('assets.picker.collection.folderLabel')} value={target} onChange={e => setSelected(e.target.value)}>
        {paths.map(path => (
          <option key={path} value={path}>{categoryPathLabel(path, t)}</option>
        ))}
      </select>
      <button
        disabled={saving}
        onClick={async () => {
          if (saveLock.current) return;
          saveLock.current = true;
          setSaving(true);
          setError('');
          try {
            await collectCustomMedia(item.name, item.url, item.kind, target);
            onDone(t('assets.picker.collection.addedFolder'), target);
          } catch (cause) {
            setError(formatServiceError(cause, t, 'assets.picker.collection.addFailed'));
          } finally {
            saveLock.current = false;
            setSaving(false);
          }
        }}
      >
        {t('assets.picker.collection.addFolder')}
      </button>
      {saved.includes(folder) && item.folders.includes(folder) && (
        <button
          onClick={() => {
            try {
              removeCollectedMedia(item.url, folder);
              onDone(t('assets.picker.collection.removedFolder'), folder);
            } catch {
              setError(t('assets.picker.collection.removeFailed'));
            }
          }}
        >
          {t('assets.picker.collection.removeFolder')}
        </button>
      )}
      {error && <small role="alert">{error}</small>}
    </div>
  );
}
