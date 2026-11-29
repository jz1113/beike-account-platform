import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { useContext, useState } from 'react';
import { createPortal } from 'react-dom';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { translate, useI18n, type TranslationKey } from '@client/shared/i18n';
import { NativeStudioCommandsContext } from '../../hooks/useNativeStudioCommands';
import {
  coverEarbudDockingRule,
  coverLayoutId,
  coverLayoutPreview,
  coverResultReferencePath,
  coverReviewSource,
  coverReviewState,
  coverSubmittedProductUrl,
  coverWorkflowRole,
} from '../../model/coverBatch';
import { compilerSettings, studioNodeMedia } from "../../model/studioConnections";
import { studioNodeTaskId, type StudioTaskCommands } from "../../application/studioTaskState";
import type { CanvasNode } from '../../model/types';
import { saveCanvasProjects } from '../../store/useCanvasStore';

const commonChecklist = [
  'canvasNodes.coverReview.checklistTitle',
  'canvasNodes.coverReview.checklistProduct',
  'canvasNodes.coverReview.checklistLighting',
  'canvasNodes.coverReview.checklistLayout',
] as const satisfies readonly TranslationKey[];

export function CoverResultReview({ node, commands, inline = false }: {
  node: CanvasNode;
  commands: StudioTaskCommands;
  inline?: boolean;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [checked, setChecked] = useState<number[]>([]);
  const [note, setNote] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<TranslationKey>();
  const [dimensions, setDimensions] = useState<{ width: number; height: number }>();
  const dialog = useModalDialog(open, () => setOpen(false));
  const settings = (node.studioRaw?.settings || {}) as Record<string, unknown>;
  const url = node.imageUrl || '';
  const taskId = node.taskId;
  const review = coverReviewState(settings, taskId, url);
  if (!review || !taskId || node.status !== 'success' || settings.beikeCoverReviewUrl !== url) return null;

  const productUrl = coverSubmittedProductUrl(node);
  const submittedPrompt = typeof settings.beikeCoverSubmittedPrompt === 'string' ? settings.beikeCoverSubmittedPrompt : '';
  const checklist = submittedPrompt.includes(coverEarbudDockingRule)
    ? [...commonChecklist, 'canvasNodes.coverReview.checklistEarbuds' as const]
    : commonChecklist;
  const layoutId = coverLayoutId(submittedPrompt);
  const referencePath = coverResultReferencePath(settings, submittedPrompt);
  const title = typeof settings.beikeCoverTitle === 'string' ? settings.beikeCoverTitle
    : Array.from(submittedPrompt.matchAll(/^第\d+行：“(.*)”｜字号：/gm), match => match[1]).join('');

  const decide = async (decision: 'approved' | 'rejected') => {
    const current = commands.read().nodes.find(item => item.id === node.id);
    if (!current || current.isGenerating || studioNodeTaskId(current) !== taskId ||
        studioNodeMedia(current).url !== url || compilerSettings(current).beikeCoverReviewUrl !== url) {
      setError('canvasNodes.coverReview.changed');
      return;
    }
    setSaving(true);
    setError(undefined);
    const previous = compilerSettings(current).beikeCoverReview;
    const next = { taskId, url, decision, ...(decision === 'rejected' ? {
      issues: checklist.filter((_, index) => !checked.includes(index)).map((key) => translate('zh-CN', key)), note: note.trim(),
    } : {}) };
    commands.update(node.id, taskId, { settings: { beikeCoverReview: next } });
    try {
      await saveCanvasProjects();
      setOpen(false);
    } catch {
      const live = commands.read().nodes.find(item => item.id === node.id);
      if (live && compilerSettings(live).beikeCoverReviewUrl === url) {
        commands.update(node.id, taskId, { settings: { beikeCoverReview: previous } });
      }
      setError('canvasNodes.coverReview.saveFailed');
    } finally {
      setSaving(false);
    }
  };

  return <>
    <button type="button" className={inline
      ? 'cursor-pointer rounded-lg bg-zinc-900 px-3 py-2 text-xs font-medium text-white dark:bg-white dark:text-zinc-900'
      : 'pointer-events-auto absolute bottom-2 right-2 z-[55] rounded-full bg-black/75 px-2.5 py-1 text-xs text-white'}
      onMouseDown={event => event.stopPropagation()} onClick={event => {
        event.stopPropagation();
        setChecked([]);
        const lastReview = settings.beikeCoverReview as { note?: string } | undefined;
        setNote(review === 'rejected' ? lastReview?.note || '' : '');
        setDimensions(undefined);
        setError(undefined);
        setOpen(true);
      }}>
      {t(review === 'approved' ? 'canvasNodes.coverReview.approved' : review === 'rejected' ? 'canvasNodes.coverReview.rejected' : 'canvasNodes.coverReview.check')}
    </button>
    {open && createPortal(
      <div className="pointer-events-auto fixed inset-0 z-[1100] grid place-items-center bg-black/65 p-4"
        onMouseDown={event => event.stopPropagation()} onClick={event => event.stopPropagation()}>
        <div ref={dialog} role="dialog" aria-modal="true" aria-label={t('canvasNodes.coverReview.check')} tabIndex={-1}
          className="grid max-h-[90vh] w-full max-w-4xl gap-4 overflow-auto rounded-2xl bg-white p-5 text-sm text-slate-900 dark:bg-[#202020] dark:text-white">
          <div className="flex justify-between gap-2">
            <h2 className="font-semibold">{t('canvasNodes.coverReview.check')} {layoutId}</h2>
            <button type="button" onClick={() => setOpen(false)}>{t('common.close')}</button>
          </div>
          {title && <p className="break-words">{t('canvasNodes.coverReview.title', { title })}</p>}
          <div className="grid grid-cols-3 gap-3">
            <figure><figcaption>{t('canvasNodes.coverReview.result')}</figcaption><img className="h-64 w-full object-contain" src={proxyMediaUrl(url)} alt={t('canvasNodes.coverReview.coverImage')}
              onLoad={event => setDimensions({ width: event.currentTarget.naturalWidth, height: event.currentTarget.naturalHeight })}
              onError={() => setDimensions(undefined)} /></figure>
            {productUrl && <figure><figcaption>{t('canvasNodes.coverReview.product')}</figcaption><img className="h-64 w-full object-contain" src={proxyMediaUrl(productUrl)} alt={t('canvasNodes.coverReview.productRef')} /></figure>}
            {referencePath && <figure><figcaption>{t('canvasNodes.coverReview.sample')}</figcaption><img className="h-64 w-full object-contain" src={referencePath} alt={t('canvasNodes.coverReview.sampleRef')} /></figure>}
          </div>
          {checklist.map((label, index) => <label key={label} className="flex items-start gap-2">
            <input type="checkbox" className="accent-neutral-700 dark:accent-neutral-300" checked={checked.includes(index)} onChange={event =>
              setChecked(current => event.target.checked ? [...current, index] : current.filter(value => value !== index))} />
            {t(label)}
          </label>)}
          <label className="grid gap-1">{t('canvasNodes.coverReview.note')}
            <textarea value={note} maxLength={500} rows={2} onChange={event => setNote(event.target.value)}
              className="rounded-lg border border-slate-300 bg-transparent p-2 dark:border-white/20" />
          </label>
          {dimensions && <p className="text-slate-500 dark:text-slate-300">
            {t('canvasNodes.coverReview.size', dimensions)}
          </p>}
          {error && <ErrorNotice issue={{ key: error }} />}
          <div className="flex justify-end gap-3">
            <button type="button" disabled={saving} onClick={() => void decide('rejected')}>{t('canvasNodes.coverReview.markRejected')}</button>
            <button type="button" disabled={saving || !dimensions || checked.length !== checklist.length}
              className="rounded-lg bg-slate-900 px-3 py-2 text-white disabled:opacity-40 dark:bg-white dark:text-black"
              onClick={() => void decide('approved')}>{t('canvasNodes.coverReview.markApproved')}</button>
          </div>
        </div>
      </div>, document.body)}
  </>;
}

export function CoverWorkflowNode({ node, nodes, onPreview }: {
  node: CanvasNode;
  nodes: CanvasNode[];
  onPreview: (url: string) => void;
}) {
  const { t } = useI18n();
  const commands = useContext(NativeStudioCommandsContext);
  const role = coverWorkflowRole(node);
  const panel = 'flex w-full flex-col gap-2 overflow-hidden rounded-2xl border border-zinc-200 bg-white p-3 text-xs text-zinc-800 dark:border-white/10 dark:bg-[#1f1f1f] dark:text-zinc-200';
  const muted = 'text-zinc-500 dark:text-zinc-400';

  if (role === 'layout') {
    const { url, generated, layout } = coverLayoutPreview(node, nodes);
    const label = t(generated ? 'canvasNodes.coverReview.generated' : 'canvasNodes.coverReview.sample');
    return <div className={panel} style={{ height: node.height }}>
      <div className="flex items-center justify-between gap-2">
        <span className="font-medium">{label}</span>
        {layout && <span className={muted}>{layout}</span>}
      </div>
      {url ? <button type="button" aria-label={t('canvasNodes.coverReview.preview', { name: label })}
        className="min-h-0 flex-1 cursor-pointer overflow-hidden rounded-lg bg-zinc-100 dark:bg-black/25"
        onMouseDown={event => event.stopPropagation()} onClick={event => { event.stopPropagation(); onPreview(url); }}>
        <img key={url} src={proxyMediaUrl(url)} alt={label} className="h-full w-full object-contain" draggable={false} />
      </button> : <div className={`grid flex-1 place-items-center text-center ${muted}`}>
        {t(generated ? 'canvasNodes.coverReview.resultUnavailable' : 'canvasNodes.coverReview.styleWaiting')}
      </div>}
    </div>;
  }

  const result = coverReviewSource(node, nodes);
  const url = result?.status === 'success' && !result.missingMedia ? result.imageUrl : undefined;
  const settings = (result?.studioRaw?.settings as Record<string, unknown> | undefined) ?? {};
  const review = url && coverReviewState(settings, result?.taskId, url);
  const actionable = Boolean(review && settings.beikeCoverReviewUrl === url);
  return <div className={panel} style={{ height: node.height }}>
    <p className="font-medium">{t(review === 'approved' ? 'canvasNodes.coverReview.approvedStatus' : review === 'rejected' ? 'canvasNodes.coverReview.rejected'
      : actionable ? 'canvasNodes.coverReview.pending' : url ? 'canvasNodes.coverReview.ready' : 'canvasNodes.coverReview.idle')}</p>
    {url && <button type="button" aria-label={t('canvasNodes.coverReview.reviewPreview')}
      className="min-h-0 flex-1 cursor-pointer overflow-hidden rounded-lg bg-zinc-100 dark:bg-black/25"
      onMouseDown={event => event.stopPropagation()} onClick={event => { event.stopPropagation(); onPreview(url); }}>
      <img key={url} src={proxyMediaUrl(url)} alt={t('canvasNodes.coverReview.reviewImage')} className="h-full w-full object-contain" draggable={false} />
    </button>}
    {result && commands && actionable && <CoverResultReview key={result.taskId + (url || '')} node={result}
      commands={commands} inline />}
  </div>;
}
