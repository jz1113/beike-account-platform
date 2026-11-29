import { useI18n } from '@client/shared/i18n';
import { describeServiceError, formatServiceError, LocalizedServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { createPortal } from 'react-dom';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { saveToDownloadDir } from '@client/shared/media/saveDownload';
import { canvasSaveError, hasCanvasReadFailure, hasCanvasSaveFailure } from '../../store/canvasProjectDefaults';
import { exportCanvasProject, restoreCanvasArchive } from "../../application/canvasArchiveStorage";
import { useState, useEffect, useRef } from 'react';
import { retryCanvasProjectRead, saveCanvasProjects } from '../../store/useCanvasStore';
import { readCanvasArchive, type CanvasArchive } from "../../application/canvasArchive";
import type { CanvasProject, StudioScene } from '../../model/types';

export function CanvasSaveStatus({ failuresOnly = false }: { failuresOnly?: boolean } = {}) {
  const { t } = useI18n();
  const [failed, setFailed] = useState(() => hasCanvasReadFailure() || hasCanvasSaveFailure());
  const [saving, setSaving] = useState(false);
  const retryLock = useRef(false);
  useEffect(() => {
    const start = () => setSaving(true);
    const success = () => { setSaving(false); setFailed(false); };
    const failure = () => { setSaving(false); setFailed(true); };
    window.addEventListener('canvas-save-start', start);
    window.addEventListener('canvas-save-complete', success);
    window.addEventListener('canvas-save-error', failure);
    return () => {
      window.removeEventListener('canvas-save-start', start);
      window.removeEventListener('canvas-save-complete', success);
      window.removeEventListener('canvas-save-error', failure);
    };
  }, []);
  if (!failed) return failuresOnly ? null : <span role="status" className="text-xs text-stone-500">{saving ? t('canvasMedia.savingProject') : t('canvasMedia.projectSaved')}</span>;
  return <div role="alert" className="flex max-w-full flex-wrap items-center gap-2 rounded-lg bg-red-950 px-3 py-2 text-xs text-white">
    <span>{hasCanvasReadFailure() ? t('canvasMedia.readFailed') : formatServiceError(canvasSaveError(), t, 'canvasMedia.projectUnsaved')}</span>
    <button type="button" disabled={saving} className="rounded border border-white/40 px-2 py-1"
      onClick={() => {
        if (retryLock.current) return;
        retryLock.current = true;
        setSaving(true);
        const action = hasCanvasReadFailure() ? retryCanvasProjectRead() : saveCanvasProjects();
        void action.catch(() => {}).finally(() => { retryLock.current = false; setSaving(false); });
      }}>{saving ? t('canvasMedia.retrying') : hasCanvasReadFailure() ? t('canvasMedia.retryRead') : t('canvasMedia.retrySave')}</button>
  </div>;
}

export function CanvasArchiveDialog({ mode, snapshot, onClose, onRestored }: {
  mode: 'export' | 'import'; snapshot?: () => CanvasProject;
  onClose: () => void; onRestored: (project: CanvasProject) => void;
}) {
  const { t } = useI18n();
  const [file, setFile] = useState<File>();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<ServiceMessage>();
  const [error, setError] = useState<ServiceMessage>();
  const lock = useRef(false);
  const prepared = useRef<CanvasArchive | undefined>(undefined);
  const errorBox = useRef<HTMLParagraphElement>(null);
  const dialog = useModalDialog(true, () => { if (!lock.current) onClose(); });
  async function run() {
    if (lock.current) return;
    lock.current = true;
    setBusy(true);
    setError(undefined);
    setMessage({ key: 'canvasNodes.archive.preparing' });
    try {
      if (mode === 'export') {
        if (!snapshot) throw new LocalizedServiceError({ key: 'canvasNodes.archive.projectUnavailable' });
        const project = snapshot();
        const blob = await exportCanvasProject(project, setMessage);
        await saveToDownloadDir(`${project.title}.zip`, blob);
        setMessage({ key: 'canvasNodes.archive.exported' });
      } else {
        if (!file) throw new LocalizedServiceError({ key: 'canvasNodes.archive.select' });
        const archive = prepared.current ?? await readCanvasArchive(file, setMessage);
        prepared.current = archive;
        const project = await restoreCanvasArchive(archive, setMessage);
        onClose(); onRestored(project);
      }
    } catch (cause) {
      setMessage(undefined);
      setError(describeServiceError(cause, 'canvasNodes.archive.failed'));
      requestAnimationFrame(() => errorBox.current?.focus());
    } finally { lock.current = false; setBusy(false); }
  }
  const exporting = mode === 'export';
  return createPortal(<div className="fixed inset-0 z-[100] grid place-items-center bg-black/60 p-3">
    <div ref={dialog} role="dialog" aria-modal="true" aria-label={exporting ? t('canvasMedia.export') : t('canvasMedia.import')} tabIndex={-1}
      className="grid max-h-[85dvh] w-full max-w-md gap-4 overflow-y-auto rounded-2xl border border-slate-200 bg-white p-4 text-sm text-slate-900 shadow-xl dark:border-white/20 dark:bg-[#202023] dark:text-stone-200">
      <h2 className="text-base font-semibold">{exporting ? t('canvasMedia.export') : t('canvasMedia.import')}</h2>
      <p className="leading-relaxed text-slate-600 dark:text-stone-400">{exporting
        ? t('canvasMedia.exportHint')
        : t('canvasMedia.importHint')}</p>
      {!exporting && <label className="grid min-w-0 gap-2 font-medium">{t('canvasMedia.backup')}
        <input type="file" accept=".zip,.json,application/zip,application/json" aria-label={t('canvasMedia.backup')} disabled={busy}
          className="min-h-11 w-full min-w-0 rounded-lg border border-slate-300 p-2 text-xs dark:border-white/20"
          onChange={event => {
            const selected = event.currentTarget.files?.[0];
            if (selected) { setFile(selected); prepared.current = undefined; setError(undefined); setMessage(undefined); }
            event.currentTarget.value = '';
          }} />
        {file && <span className="break-all text-xs font-normal">{t('canvasMedia.selected')} {file.name}</span>}
      </label>}
      {message && <p role="status" className="break-words">{t(message.key, message.params)}</p>}
      {error && <p ref={errorBox} role="alert" tabIndex={-1} className="break-words text-red-600 dark:text-red-300">{t(error.key, error.params)}</p>}
      <div className="flex flex-wrap justify-end gap-2">
        <button type="button" disabled={busy} className="min-h-11 rounded-lg border border-slate-300 px-4 dark:border-white/20" onClick={onClose}>{t('common.close')}</button>
        <button type="button" disabled={busy || (!exporting && !file)} className="min-h-11 rounded-lg bg-indigo-600 px-4 text-white disabled:opacity-50" onClick={() => void run()}>
          {busy ? t('canvasNodes.tools.processing') : error ? (exporting ? t('canvasMedia.retryExport') : t('canvasMedia.retryRestore')) : exporting ? t('canvas.exportProject') : t('canvasMedia.restoreNew')}
        </button>
      </div>
    </div>
  </div>, document.body);
}

/** A local diagram preview; it never fetches media or changes the saved view. */
export function CanvasScenePreview({ scene }: { scene?: StudioScene }) {
  const nodes = scene?.nodes.slice(0, 80).map(node => ({
    id: node.id,
    type: node.type,
    x: finite(node.x, 0), y: finite(node.y, 0),
    width: Math.max(40, finite(node.width, 300)),
    height: Math.max(40, finite(node.height, 240)),
  })) ?? [];
  if (!nodes.length) return null;
  const left = Math.min(...nodes.map(n => n.x));
  const top = Math.min(...nodes.map(n => n.y));
  const width = Math.max(...nodes.map(n => n.x + n.width)) - left;
  const height = Math.max(...nodes.map(n => n.y + n.height)) - top;
  const padding = Math.max(width, height) * 0.06;
  const byId = new Map(nodes.map(n => [n.id, n]));
  return <svg aria-hidden="true" viewBox={`${left-padding} ${top-padding} ${width+padding*2} ${height+padding*2}`}
    className="absolute inset-0 h-full w-full p-2 text-slate-400 dark:text-slate-500">
    {scene?.connections.map(edge => {
      const from = byId.get(edge.from), to = byId.get(edge.to);
      if (!from || !to) return null;
      const x = from.x + from.width, y = from.y + from.height / 2;
      const endY = to.y + to.height / 2, mid = (x + to.x) / 2;
      return <path key={edge.id} d={`M${x} ${y} C${mid} ${y} ${mid} ${endY} ${to.x} ${endY}`}
        fill="none" stroke="currentColor" strokeWidth="0.6" vectorEffect="non-scaling-stroke" opacity="0.65" />;
    })}
    {nodes.map(node => <g key={node.id}>
      <rect x={node.x} y={node.y} width={node.width} height={node.height} rx="16"
        fill="currentColor" opacity={node.type === 'text-node' ? 0.18 : 0.3} />
      <rect x={node.x+12} y={node.y+12} width={node.width-24} height="8" rx="4"
        fill={node.type === 'gen-video' ? '#d3a17f' : node.type === 'gen-image' ? '#8d9bc4' : 'currentColor'} opacity="0.8" />
    </g>)}
  </svg>;
}

function finite(value: unknown, fallback: number) {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

export type CanvasProjectScope = 'all' | 'builtin' | 'personal';

/** 格式化与即梦一致的画布最近修改日期（小时前 / 天前 / 月日）。 */
export function formatCanvasModifiedDate(updatedAt: number, locale: string): string {
  const diffMs = Math.max(0, Date.now() - updatedAt);
  const diffHours = Math.floor(diffMs / 3_600_000);
  const diffDays = Math.floor(diffMs / 86_400_000);
  const compactSpaces = (text: string) => (locale.startsWith('zh') || locale.startsWith('ja') ? text.replace(/\s+/g, '') : text);
  if (diffHours < 1) {
    const mins = Math.max(1, Math.floor(diffMs / 60_000));
    return compactSpaces(new Intl.RelativeTimeFormat(locale, { numeric: 'always' }).format(-mins, 'minute'));
  }
  if (diffHours < 24) {
    return compactSpaces(new Intl.RelativeTimeFormat(locale, { numeric: 'always' }).format(-diffHours, 'hour'));
  }
  if (diffDays < 7) {
    return compactSpaces(new Intl.RelativeTimeFormat(locale, { numeric: 'always' }).format(-diffDays, 'day'));
  }
  const target = new Date(updatedAt);
  const sameYear = target.getFullYear() === new Date().getFullYear();
  return new Intl.DateTimeFormat(
    locale,
    sameYear
      ? { month: locale.startsWith('zh') || locale.startsWith('ja') ? 'long' : 'short', day: 'numeric' }
      : { year: 'numeric', month: '2-digit', day: '2-digit' },
  ).format(target);
}
