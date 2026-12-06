import { ArrowLeftRight } from 'lucide-react';
import { useI18n, type Translator } from '@client/shared/i18n';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import type { GenerationTask } from '@client/shared/media/creationTypes';
import type { GenerationPromptSource } from './generationBatchSources';
import type { BatchFrameIndexes } from './batchReferences';

export function formatAspectLabel(aspect: string, t: Translator): string {
  return !aspect || aspect === 'smart' || aspect === 'adaptive' || aspect === 'auto' ? t('resultTools.smartRatio') : aspect;
}

export function formatCountSummary(total: number, images: number, videos: number, t: Translator): string {
  const key = images && videos ? 'resultTools.promptBatch.both' : videos ? 'resultTools.promptBatch.videos' : 'resultTools.promptBatch.images';
  return t(key, { total, images, videos });
}

export function taskState(task: GenerationTask | undefined, t: Translator) {
  if (!task) return t('resultTools.promptBatch.checkReceipt');
  if (task.status === 'SUCCESS') return t('generate.completed');
  if (task.submissionRecoveryRequired) return t('resultTools.promptBatch.checkResult');
  if (task.status === 'FAILURE') return t('serviceErrors.generationFailed');
  return t(task.taskId ? 'generate.generating' : task.progress === '0%' ? 'resultTools.promptBatch.waiting' : 'resultTools.promptBatch.submitting');
}

export function BatchFramePair({ frames, source, onChange, select, submittedTask }: {
  frames: BatchFrameIndexes;
  source: GenerationPromptSource;
  onChange?: (frames: BatchFrameIndexes) => void;
  select: boolean;
  submittedTask?: GenerationTask;
}) {
  const { t } = useI18n();
  const canvasImage = t('resultTools.promptBatch.canvasImage');
  const choices = source.media.flatMap((item, index) => item.type === 'image' && item.url && source.mediaNodeIds?.[index] ? [{ item, index }] : []);
  const slot = (role: keyof BatchFrameIndexes, label: string) => {
    const choice = choices.find(({ index }) => index === frames[role]);
    const submittedUrl = role === 'first' ? submittedTask?.firstFrameImage : submittedTask?.lastFrameImage;
    const item = submittedUrl
      ? choices.find(({ item }) => item.url === submittedUrl)?.item ?? { url: submittedUrl, name: canvasImage, thumbnailUrl: undefined }
      : choice?.item;
    const other = role === 'first' ? 'last' : 'first';
    return (
      <div className="min-w-0 flex-1 rounded-xl border border-slate-200 bg-slate-50 p-1.5 dark:border-white/10 dark:bg-white/[0.04]">
        <div className="relative aspect-video overflow-hidden rounded-lg bg-slate-200 dark:bg-black/30">
          {item && <img src={proxyMediaUrl(item.thumbnailUrl || item.url)} alt={t('resultTools.promptBatch.frameDisplay', { name: label, asset: item.name || canvasImage })} className="h-full w-full object-cover" />}
          <span className="absolute left-1.5 top-1.5 rounded-md bg-black/75 px-1.5 py-0.5 font-medium text-white">{label}</span>
        </div>
        {select && onChange ? <select aria-label={t('resultTools.promptBatch.frameAsset', { name: label })} value={choice?.index ?? -1} onChange={event => onChange({ ...frames, [role]: Number(event.target.value) })}
          className="mt-1 w-full truncate rounded-md bg-transparent px-0.5 py-1 text-slate-700 dark:text-slate-200">
          <option value={-1} disabled>{t('resultTools.promptBatch.selectCanvas')}</option>
          {choices.map(({ item, index }) => <option key={index} value={index} disabled={index === frames[other]}>{item.name || t('mediaPreview.numberedImage', { index: index + 1 })}</option>)}
        </select> : <div title={item?.name} className="mt-1 truncate px-0.5 py-1 text-slate-700 dark:text-slate-200">{item?.name || (item ? canvasImage : t('resultTools.promptBatch.waitingImage'))}</div>}
      </div>
    );
  };
  return (
    <div role="group" aria-label={t('promptBar.referenceMedia.frames.firstLast')} className="mt-3 flex max-w-sm items-center gap-2">
      {slot('first', t('mediaPreview.firstFrame'))}
      <button type="button" aria-label={t('resultTools.promptBatch.swap')} title={t('resultTools.promptBatch.swap')} disabled={!onChange || frames.first < 0 || frames.last < 0}
        onClick={() => onChange?.({ first: frames.last, last: frames.first })}
        className="grid size-7 shrink-0 cursor-pointer place-items-center rounded-lg text-slate-600 hover:bg-slate-200 disabled:cursor-default disabled:opacity-35 dark:text-slate-300 dark:hover:bg-white/10">
        <ArrowLeftRight size={14} aria-hidden="true" />
      </button>
      {slot('last', t('mediaPreview.lastFrame'))}
    </div>
  );
}
