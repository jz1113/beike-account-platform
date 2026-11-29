import { useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { ArrowLeftRight } from 'lucide-react';
import { useI18n, type Translator } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { imageResolutionLabel } from '@client/shared/prompt-bar/controls/preferences/PromptBarImageTab';
import { usePreferenceModels } from '@client/shared/prompt-bar/hooks/usePromptBarWorkflowModels';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import { useAgentBatchBindings } from './AgentBatchProvider';
import { initialBatchDraft } from './generationBatchDraft';
import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import type { GenerationTask } from '@client/shared/media/creationTypes';
import { canvasAssistantProjectId, getActiveCanvasProjectId, setCanvasVideoFrames, useCanvasVideoFrameSnapshot } from '@client/shared/workspace/canvasWorkspace';
import { DEPENDENT_GENERATION_PROMPT_ISSUE, GENERATION_BATCH_LIMIT, GENERATION_MEDIA_CONCURRENCY_MAX } from '@shared/domain/assistant/generationPrompts';
import { canvasBatchFrameIndexes, canvasBatchNodeId, canvasFrameReferencesForEntry, withCanvasBatchFrameMedia, type GenerationPromptSource } from './generationBatchSources';
import {
  submitGenerationBatch,
  getGenerationMediaConcurrency,
  setGenerationMediaConcurrency,
  subscribeGenerationMediaConcurrency,
  readGenerationBatchReceipts,
  saveGenerationBatchDraft,
  generationBatchTasks,
  type GenerationBatchReceipt,
} from './dispatchGenerationBatch';
import { batchImageParameters, batchVideoParameters, type BatchGenerationSettings, type BatchPromptDraft } from './buildGenerationPromptBatch';
import { prepareBatchVideoPrompt, type BatchFrameIndexes } from './batchReferences';
import { videoDurationFollowsSource, videoDurationOptions, videoRatioOptions, videoResolutionLabel } from '@shared/domain/media/videoCapabilities';
import GenerationBatchSettings, {
  resolveBatchModelSummary,
  resolvePreferredBatchModel,
  applyBatchSettings,
} from './GenerationBatchSettings';

function formatAspectLabel(aspect: string, t: Translator): string {
  return !aspect || aspect === 'smart' || aspect === 'adaptive' || aspect === 'auto' ? t('resultTools.smartRatio') : aspect;
}

function formatCountSummary(total: number, images: number, videos: number, t: Translator): string {
  const key = images && videos ? 'resultTools.promptBatch.both' : videos ? 'resultTools.promptBatch.videos' : 'resultTools.promptBatch.images';
  return t(key, { total, images, videos });
}

function taskState(task: GenerationTask | undefined, t: Translator) {
  if (!task) return t('resultTools.promptBatch.checkReceipt');
  if (task.status === 'SUCCESS') return t('generate.completed');
  if (task.submissionRecoveryRequired) return t('resultTools.promptBatch.checkResult');
  if (task.status === 'FAILURE') return t('serviceErrors.generationFailed');
  return t(task.taskId ? 'generate.generating' : task.progress === '0%' ? 'resultTools.promptBatch.waiting' : 'resultTools.promptBatch.submitting');
}

function BatchFramePair({ frames, source, onChange, select, submittedTask }: {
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

export default function GenerationBatchPanel({
  source,
  disabled = false,
  defaultOpen = false,
}: {
  source: GenerationPromptSource;
  disabled?: boolean;
  defaultOpen?: boolean;
}) {
  const { t } = useI18n();
  const agentBatch = useAgentBatchBindings();
  const promptBar = usePromptBarBindings();
  const [open, setOpen] = useState(defaultOpen);
  const [initial] = useState(() => initialBatchDraft(source, agentBatch.readState));
  const [storedDrafts, setDrafts] = useState<BatchPromptDraft[]>(initial.drafts);
  const [excluded, setExcluded] = useState<string[]>([]);
  const [settings, setSettings] = useState<BatchGenerationSettings>(initial.settings);
  const [error, setError] = useState(() => initial.error
    ? formatServiceError(initial.error, t, 'resultTools.promptBatch.draftError') : '');
  const [notice, setNotice] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const submissionInProgress = useRef(false);
  const concurrency = useSyncExternalStore(subscribeGenerationMediaConcurrency, getGenerationMediaConcurrency, getGenerationMediaConcurrency);
  const { ready: modelsReady, imageModels, videoModels } = usePreferenceModels();
  const sessions = agentBatch.useSelection(state => state.sessions);
  const generationTasks = agentBatch.useSelection(state => state.generationTasks);
  const ready = agentBatch.useSelection(state => state.generationHistoryReady);
  let receipts: GenerationBatchReceipt[] = [];
  let receiptError = '';
  try { receipts = readGenerationBatchReceipts(agentBatch, source.sourceId); }
  catch (cause) { receiptError = cause instanceof Error ? cause.message : '无法读取提交回执'; }

  const tasksByEntry = generationBatchTasks(receipts, { sessions, generationTasks });
  const submitted = new Set(tasksByEntry.keys());
  const canvasProjectId = canvasAssistantProjectId(source.sessionId);
  const frameNodeIds = source.entries.filter(entry => entry.frameIndexes).map(entry => canvasBatchNodeId(source, entry.id));
  const frameSlots = useCanvasVideoFrameSnapshot(canvasProjectId, frameNodeIds);
  const frameSource = (entryId: string) => {
    const slots = frameSlots[canvasBatchNodeId(source, entryId)];
    return slots ? withCanvasBatchFrameMedia(source, slots) : source;
  };
  const drafts = storedDrafts.map(entry => {
    if (!entry.frameIndexes) return entry;
    const task = tasksByEntry.get(entry.id);
    if (task && task.status !== 'FAILURE') return entry;
    const slots = frameSlots[canvasBatchNodeId(source, entry.id)];
    return slots ? { ...entry, frameIndexes: canvasBatchFrameIndexes(frameSource(entry.id), slots) } : entry;
  });
  const selected = drafts.filter(entry => !excluded.includes(entry.id) && !submitted.has(entry.id));
  const imageCount = drafts.filter(entry => entry.mediaType === 'image').length;
  const videoCount = drafts.length - imageCount;
  const firstLastFrames = videoCount > 0 && drafts.every(entry => entry.mediaType === 'image' || Boolean(entry.frameIndexes));
  const soleFrameEntry = drafts.length === 1 && drafts[0].frameIndexes ? drafts[0] : undefined;
  const resultSessionId = receipts[0]?.sessionId || source.legacySessionId;
  const completed = [...tasksByEntry.values()].filter(task => task?.status === 'SUCCESS' && task.resultUrl).length;
  const failed = canvasProjectId ? drafts.filter(entry => {
    const task = tasksByEntry.get(entry.id);
    return task?.status === 'FAILURE' && !task.submissionRecoveryRequired && !task.resultUrl;
  }) : [];

  const persistQuietly = (nextDrafts: BatchPromptDraft[], nextSettings: BatchGenerationSettings) => {
    try {
      const targetDrafts = nextDrafts.length <= GENERATION_BATCH_LIMIT
        ? nextDrafts
        : nextDrafts.filter(entry => !excluded.includes(entry.id) && !submitted.has(entry.id)).slice(0, GENERATION_BATCH_LIMIT);
      if (targetDrafts.length > 0) saveGenerationBatchDraft(source.sourceId, targetDrafts, nextSettings);
    } catch { /* Explicit save/generate surfaces storage errors when needed. */ }
  };

  useEffect(() => {
    if (!modelsReady) return;
    const updates: Partial<BatchGenerationSettings> = {};
    if (imageCount > 0 && imageModels.length > 0) {
      const nextImage = resolvePreferredBatchModel('image', settings.imageModel, imageModels);
      if (nextImage && nextImage !== settings.imageModel) updates.imageModel = nextImage;
    }
    if (videoCount > 0 && videoModels.length > 0) {
      const nextVideo = resolvePreferredBatchModel('video', settings.videoModel, videoModels);
      if (nextVideo && nextVideo !== settings.videoModel) updates.videoModel = nextVideo;
    }
    if (Object.keys(updates).length > 0) {
      const next = {
        ...settings,
        ...updates,
        ...(source.lockedImageAspect ? { imageAspect: source.lockedImageAspect } : {}),
      };
      setSettings(next);
      applyBatchSettings(updates, promptBar.readState());
      persistQuietly(drafts, next);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [modelsReady, imageCount, videoCount, imageModels, videoModels]);

  if (!drafts.length) return null;

  const imageSummary = resolveBatchModelSummary('image', settings.imageModel, imageModels, t);
  const videoSummary = resolveBatchModelSummary('video', settings.videoModel, videoModels, t);
  const imageParams = batchImageParameters(settings, source.lockedImageAspect || settings.imageAspect);
  const videoParams = batchVideoParameters(firstLastFrames ? { ...settings, videoRefMode: 'first_last_frame' } : settings);
  const videoResolution = videoResolutionLabel(videoParams.model, videoParams.resolution, videoParams.baseUrl);
  const imageResolution = imageParams.caps.resolutions.length ? imageResolutionLabel(imageParams.tier) : '';

  const patch = (id: string, change: Partial<BatchPromptDraft>) => {
    if (change.frameIndexes && canvasProjectId) {
      const { first, last } = change.frameIndexes;
      const { mediaNodeIds } = frameSource(id);
      try {
        setCanvasVideoFrames(canvasProjectId, canvasBatchNodeId(source, id), { firstNodeId: mediaNodeIds?.[first], lastNodeId: mediaNodeIds?.[last] });
        setError('');
      } catch (cause) {
        setError(formatServiceError(cause, t, 'resultTools.promptBatch.frameFailed'));
        return;
      }
    }
    setDrafts(old => {
      const next = old.map(entry => (entry.id === id ? { ...entry, ...change } : entry));
      persistQuietly(next, settings);
      return next;
    });
  };

  const handleSettingsChange = (nextSettings: BatchGenerationSettings, changed?: Partial<BatchGenerationSettings>) => {
    const locked = source.lockedImageAspect
      ? { ...nextSettings, imageAspect: source.lockedImageAspect }
      : nextSettings;
    setSettings(locked);
    if (changed && (changed.imageAspect !== undefined || changed.videoAspect !== undefined || changed.videoDuration !== undefined)) {
      setDrafts(old => {
        const next = old.map(entry => {
          if (submitted.has(entry.id) && !failed.includes(entry)) return entry;
          if (entry.mediaType === 'image' && (changed.imageAspect !== undefined || source.lockedImageAspect)) {
            return { ...entry, aspect: source.lockedImageAspect || changed.imageAspect };
          }
          if (entry.mediaType === 'video') {
            return {
              ...entry,
              ...(changed.videoAspect !== undefined ? { aspect: changed.videoAspect } : {}),
              ...(changed.videoDuration !== undefined ? { duration: changed.videoDuration } : {}),
            };
          }
          return entry;
        });
        persistQuietly(next, locked);
        return next;
      });
    } else {
      persistQuietly(drafts, locked);
    }
  };

  const viewResults = () => {
    const state = agentBatch.readState();
    if (canvasProjectId) {
      if (state.currentView !== 'canvas' || getActiveCanvasProjectId() !== canvasProjectId) {
        setError(t('resultTools.promptBatch.needCanvas'));
        return;
      }
      state.setIsAssistantOpen(false);
      window.dispatchEvent(new CustomEvent('canvas:open-history', { detail: { projectId: canvasProjectId } }));
      return;
    }
    if (!resultSessionId || !state.sessions.some(session => session.id === resultSessionId)) {
      setError(t('resultTools.promptBatch.missingSession'));
      return;
    }
    const projectId = state.sessions.find(session => session.id === resultSessionId)?.canvasProjectId;
    if (projectId) {
      if (state.currentView !== 'canvas' || getActiveCanvasProjectId() !== projectId) {
        setError(t('resultTools.promptBatch.needCanvas'));
        return;
      }
      state.setIsAssistantOpen(false);
      window.dispatchEvent(new CustomEvent('canvas:open-history', { detail: { projectId } }));
      return;
    }
    state.switchSession(resultSessionId); state.setCurrentView('generate'); state.setIsAssistantOpen(false);
  };

  const focusResult = (entryId: string) => {
    if (!canvasProjectId || getActiveCanvasProjectId() !== canvasProjectId) return;
    agentBatch.readState().setIsAssistantOpen(false);
    window.dispatchEvent(new CustomEvent('canvas:focus-node', { detail: { projectId: canvasProjectId, nodeId: canvasBatchNodeId(source, entryId) } }));
  };

  const frameErrors = new Map<string, string>();
  const confirmedFrames: Record<string, { first: string; last: string }> = {};
  for (const entry of [...selected, ...failed]) {
    if (!entry.frameIndexes) continue;
    try {
      if (frameSlots[canvasBatchNodeId(source, entry.id)]?.editable === false) throw new Error('请在可编辑的首尾帧视频节点中确认清单');
      const entrySource = frameSource(entry.id);
      canvasFrameReferencesForEntry(entrySource, entry.frameIndexes);
      const prepared = prepareBatchVideoPrompt(entry.prompt, entrySource.media, undefined, entry.frameIndexes);
      if (batchVideoParameters(settings, entry, prepared).mode !== 'first_last_frame') throw new Error('请选择支持首尾帧的视频模型');
      const [first, last] = prepared.imageUrls;
      confirmedFrames[entry.id] = { first, last };
    } catch (cause) {
      frameErrors.set(entry.id, formatServiceError(cause, t, 'resultTools.promptBatch.frameFailed'));
    }
  }
  const canGenerate = !disabled && ready && !submitting && selected.length > 0 && selected.length <= GENERATION_BATCH_LIMIT && !receiptError && !source.legacySessionId && !selected.some(entry => frameErrors.has(entry.id));
  const canRetry = !disabled && ready && !submitting && failed.length > 0 && !receiptError && !source.legacySessionId && !failed.some(entry => frameErrors.has(entry.id));
  const generate = async (retryFailed = false) => {
    if (submissionInProgress.current || !(retryFailed ? canRetry : canGenerate)) return;
    const entries = retryFailed ? failed : selected;
    submissionInProgress.current = true;
    setSubmitting(true);
    try {
      saveGenerationBatchDraft(source.sourceId, drafts.length <= GENERATION_BATCH_LIMIT ? drafts : entries, settings);
      await submitGenerationBatch(agentBatch, {
        sourceId: source.sourceId, entryIds: entries.map(entry => entry.id), kind: source.kind,
        sessionId: source.sessionId, drafts: entries, settings, retryFailed, confirmedFrames,
      });
      setError(''); setNotice('');
    } catch (cause) { setError(formatServiceError(cause, t, 'resultTools.submitFailed')); }
    finally { submissionInProgress.current = false; setSubmitting(false); }
  };

  return (
    <section aria-label={t('resultTools.promptBatch.title')} className="my-3 w-full rounded-2xl border border-slate-200/90 bg-white/95 p-4 text-xs text-slate-700 shadow-sm backdrop-blur-xl dark:border-white/10 dark:bg-[#18191c]/95 dark:text-slate-200">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-semibold text-slate-900 dark:text-slate-100">{formatCountSummary(drafts.length, imageCount, videoCount, t)}</span>
          {canvasProjectId && submitted.size > 0 && <span role="status" className="text-slate-500 dark:text-slate-400">{t('resultTools.promptBatch.progress', { done: completed, total: submitted.size })}</span>}
          {imageCount > 0 && (
            <button
              type="button"
              onClick={() => setOpen(value => !value)}
              title={t('resultTools.promptBatch.settings')}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-slate-200/80 bg-slate-100/90 px-2.5 py-0.5 text-[11px] font-medium text-slate-700 transition-colors hover:bg-slate-200/70 dark:border-white/10 dark:bg-white/10 dark:text-slate-200 dark:hover:bg-white/15"
            >
              <ModelIcon modelId={imageSummary.upstreamId} monochrome className="h-3.5 w-3.5 shrink-0" />
              <span>{imageSummary.label}</span>
              <span className="text-slate-400 dark:text-slate-400">· {formatAspectLabel(imageParams.aspect, t)}{imageResolution && ` · ${imageResolution}`}</span>
            </button>
          )}
          {videoCount > 0 && (
            <button
              type="button"
              onClick={() => setOpen(value => !value)}
              title={t('resultTools.promptBatch.settings')}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-slate-200/80 bg-slate-100/90 px-2.5 py-0.5 text-[11px] font-medium text-slate-700 transition-colors hover:bg-slate-200/70 dark:border-white/10 dark:bg-white/10 dark:text-slate-200 dark:hover:bg-white/15"
            >
              <ModelIcon modelId={videoSummary.upstreamId} monochrome className="h-3.5 w-3.5 shrink-0" />
              <span>{videoSummary.label}</span>
              {firstLastFrames && <span>· {t('resultTools.promptBatch.frames')}</span>}
              <span className="text-slate-400 dark:text-slate-400">· {formatAspectLabel(videoParams.aspect, t)} · {videoResolution} · {videoDurationFollowsSource(videoParams.model, videoParams.mode) ? t('resultTools.promptBatch.followVideo') : t('resultTools.promptBatch.seconds', { count: videoParams.duration })}</span>
            </button>
          )}
          {disabled && (
            <span className="rounded-full bg-amber-500/10 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300">{t('resultTools.promptBatch.afterReply')}</span>
          )}
        </div>
        <div className="flex items-center gap-2">
          {resultSessionId && <button type="button" onClick={viewResults} className="cursor-pointer rounded-xl border border-slate-200/90 bg-white px-3 py-1.5 font-medium text-slate-700 hover:bg-slate-50 dark:border-white/15 dark:bg-white/5 dark:text-slate-200 dark:hover:bg-white/10">{t('resultTools.promptBatch.viewResults')}</button>}
          {!open && selected.length > 0 && <button type="button" disabled={!canGenerate} onClick={() => void generate()} className="cursor-pointer rounded-xl bg-slate-900 px-3 py-1.5 font-semibold text-white disabled:cursor-not-allowed disabled:opacity-40 dark:bg-white dark:text-slate-950">{t('resultTools.promptBatch.generate', { count: selected.length })}</button>}
          <button type="button" onClick={() => setOpen(value => !value)} aria-expanded={open} className="cursor-pointer rounded-xl border border-slate-200/90 bg-slate-100/80 px-3 py-1.5 font-medium text-slate-700 hover:bg-slate-200/70 dark:border-white/10 dark:bg-white/10 dark:text-slate-200 dark:hover:bg-white/15">{t(open ? 'resultTools.promptBatch.collapse' : 'resultTools.promptBatch.expand')}</button>
        </div>
      </div>

      {!ready && <p className="mt-2 text-slate-500" role="status">{t('resultTools.restoring')}</p>}
      {notice && <p className="mt-2 text-emerald-700 dark:text-emerald-300" role="status">{notice}</p>}
      {(error || receiptError) && <p className="mt-2 text-rose-600 dark:text-rose-400" role="alert">{error || formatServiceError(receiptError, t, 'resultTools.promptBatch.receiptError')}</p>}
      {drafts.length > GENERATION_BATCH_LIMIT && <p className="mt-2 text-amber-700 dark:text-amber-300">{t('resultTools.promptBatch.limit', { count: GENERATION_BATCH_LIMIT })}</p>}
      {soleFrameEntry?.frameIndexes && <BatchFramePair frames={soleFrameEntry.frameIndexes} source={frameSource(soleFrameEntry.id)} select={open}
        submittedTask={failed.includes(soleFrameEntry) ? undefined : tasksByEntry.get(soleFrameEntry.id)}
        onChange={!disabled && !submitting && !source.legacySessionId && frameSlots[canvasBatchNodeId(source, soleFrameEntry.id)]?.editable !== false
          && (!submitted.has(soleFrameEntry.id) || failed.includes(soleFrameEntry))
          ? frameIndexes => patch(soleFrameEntry.id, { frameIndexes }) : undefined} />}
      {!open && frameErrors.size > 0 && <p role="alert" className="mt-2 text-rose-600 dark:text-rose-400">{frameErrors.values().next().value}</p>}

      {open && (
        <div className="mt-3 space-y-3">
          <GenerationBatchSettings value={settings} onChange={handleSettingsChange} image={imageCount > 0} video={videoCount > 0} firstLastFrames={firstLastFrames} lockedImageAspect={source.lockedImageAspect} disabled={disabled} />
          <label className="inline-flex items-center gap-2 text-slate-600 dark:text-slate-300">
            {t('resultTools.promptBatch.concurrency')}
            <select value={concurrency} onChange={event => setGenerationMediaConcurrency(Number(event.target.value))}
              className="rounded-md border border-slate-200 bg-white px-2 py-1.5 dark:border-white/10 dark:bg-[#242428]">
              {Array.from({ length: GENERATION_MEDIA_CONCURRENCY_MAX }, (_, index) => <option key={index} value={index + 1}>{index + 1}</option>)}
            </select>
          </label>

          {drafts.length > 1 && submitted.size < drafts.length && (
            <div className="flex flex-wrap items-center gap-2">
              <button type="button" onClick={() => setExcluded([])} className="cursor-pointer rounded-lg border border-slate-200/80 bg-slate-50 px-2.5 py-1 font-medium text-slate-700 hover:bg-slate-100 dark:border-white/10 dark:bg-white/5 dark:text-slate-200 dark:hover:bg-white/10">{t('resultTools.promptBatch.selectNew')}</button>
              <button type="button" onClick={() => setExcluded(drafts.map(entry => entry.id))} className="cursor-pointer rounded-lg border border-slate-200/80 bg-slate-50 px-2.5 py-1 font-medium text-slate-700 hover:bg-slate-100 dark:border-white/10 dark:bg-white/5 dark:text-slate-200 dark:hover:bg-white/10">{t('assets.deselectAll')}</button>
              <span className="text-slate-500 dark:text-slate-400">{t('resultTools.promptBatch.already')}</span>
            </div>
          )}

          <div className="max-h-[32rem] space-y-2 overflow-y-auto">
            {drafts.map(entry => {
              const task = tasksByEntry.get(entry.id);
              const sent = submitted.has(entry.id) || Boolean(source.legacySessionId);
              const terminalFailure = sent && !source.legacySessionId && task?.status === 'FAILURE' && !task.submissionRecoveryRequired;
              const editable = !sent || failed.includes(entry);
              const isVideo = entry.mediaType === 'video';
              const title = entry.defaultTitleNumber === undefined ? entry.title
                : t(isVideo ? 'resultTools.promptBatch.entryVideo' : 'resultTools.promptBatch.entryImage', { number: entry.defaultTitleNumber });
              let prepared: ReturnType<typeof prepareBatchVideoPrompt> | undefined;
              if (isVideo && !sent) {
                try { prepared = prepareBatchVideoPrompt(entry.prompt, entry.frameIndexes ? frameSource(entry.id).media : source.media, entry.referenceIndexes, entry.frameIndexes); }
                catch { /* Submission reports the missing reference on this entry. */ }
              }
              const lockedAspect = !isVideo ? source.lockedImageAspect : undefined;
              const videoSpec = isVideo ? batchVideoParameters(settings, entry, prepared) : undefined;
              const imageSpec = isVideo ? undefined : batchImageParameters(settings, lockedAspect || entry.aspect, entry.imageResolution);
              const followsSource = videoSpec && videoDurationFollowsSource(videoSpec.model, videoSpec.mode);
              const ratios = videoSpec
                ? videoRatioOptions(videoSpec.model, videoSpec.mode, videoSpec.baseUrl)
                : (lockedAspect ? [lockedAspect] : imageSpec?.ratios ?? []);
              const seconds = videoSpec ? videoDurationOptions(videoSpec.model, videoSpec.resolution, videoSpec.mode, videoSpec.baseUrl) : [];
              const showRatio = Boolean(lockedAspect) || (ratios.length > 1 && videoSpec?.mode !== 'motion_control');
              const effectiveAspect = lockedAspect ?? videoSpec?.aspect ?? imageSpec?.aspect ?? '';
              const specSummary = videoSpec
                ? `${videoSummary.label} · ${formatAspectLabel(effectiveAspect, t)} · ${videoResolutionLabel(videoSpec.model, videoSpec.resolution, videoSpec.baseUrl)} · ${videoDurationFollowsSource(videoSpec.model, videoSpec.mode) ? t('resultTools.promptBatch.followVideo') : t('resultTools.promptBatch.seconds', { count: videoSpec.duration })}`
                : [imageSummary.label, formatAspectLabel(effectiveAspect, t), imageSpec?.caps.resolutions.length ? imageResolutionLabel(imageSpec.tier) : ''].filter(Boolean).join(' · ');

              return (
                <article key={entry.id} className="rounded-xl border border-slate-200/80 bg-slate-50/70 p-3 dark:border-white/10 dark:bg-white/[0.03]">
                  <label className="flex cursor-pointer items-center gap-2.5">
                    <input aria-label={t('resultTools.promptBatch.select', { name: title })} type="checkbox" disabled={sent || disabled} checked={!excluded.includes(entry.id) && !sent} onChange={event => setExcluded(old => event.target.checked ? old.filter(id => id !== entry.id) : [...old, entry.id])} className="h-3.5 w-3.5 shrink-0 accent-slate-900 dark:accent-white" />
                    <span className="min-w-0 flex-1 truncate font-medium text-slate-900 dark:text-slate-100">{title}</span>
                    {!terminalFailure && <span className="shrink-0 rounded-full bg-white px-2.5 py-0.5 text-[11px] font-medium text-slate-600 shadow-2xs dark:bg-white/10 dark:text-slate-300">
                      {sent ? (source.legacySessionId ? t('resultTools.promptBatch.oldResult') : taskState(task, t)) : specSummary}
                    </span>}
                  </label>
                  {terminalFailure && (
                    <ErrorNotice size="generation" reason={formatServiceError(task.failReason, t, 'generate.failed')} className="mt-2 min-h-16" />
                  )}
                  {entry.frameIndexes && !soleFrameEntry && <BatchFramePair frames={entry.frameIndexes} source={frameSource(entry.id)} select
                    submittedTask={failed.includes(entry) ? undefined : task}
                    onChange={!disabled && !submitting && editable && frameSlots[canvasBatchNodeId(source, entry.id)]?.editable !== false
                      ? frameIndexes => patch(entry.id, { frameIndexes }) : undefined} />}
                  {frameErrors.has(entry.id) && <p role="alert" className="mt-2 text-rose-600 dark:text-rose-400">{frameErrors.get(entry.id)}</p>}
                  {editable && (
                    <details className="mt-2">
                      <summary className="cursor-pointer text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200">{t(entry.frameIndexes ? 'resultTools.promptBatch.editVideo' : 'resultTools.promptBatch.edit')}</summary>
                      <div className="mt-2.5 flex flex-wrap items-center gap-3">
                        {!entry.frameIndexes && <label className="flex items-center gap-1.5">
                          <span className="text-slate-500 dark:text-slate-400">{t('assets.type')}</span>
                          <select aria-label={t('resultTools.promptBatch.entryField', { name: title, field: t('assets.picker.mediaType') })} value={entry.mediaType} disabled={disabled} onChange={event => patch(entry.id, { mediaType: event.target.value as 'image' | 'video' })} className="rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs dark:border-white/15 dark:bg-[#1B1C20]">
                            <option value="image">{t('assets.image')}</option>
                            <option value="video">{t('assets.video')}</option>
                          </select>
                        </label>}
                        {showRatio && <label className="flex items-center gap-1.5">
                          <span className="text-slate-500 dark:text-slate-400">{t('canvasNodes.video.aspect')}</span>
                          <select aria-label={t('resultTools.promptBatch.entryField', { name: title, field: t('canvasNodes.video.aspect') })} value={lockedAspect || (entry.aspect ? effectiveAspect : '')} disabled={disabled || Boolean(lockedAspect)} onChange={event => patch(entry.id, { aspect: event.target.value || undefined })} className="rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs disabled:opacity-75 dark:border-white/15 dark:bg-[#1B1C20]">
                            {!lockedAspect && <option value="">{t('resultTools.promptBatch.inherit')}</option>}
                            {ratios.map(ratio => <option key={ratio} value={ratio}>{formatAspectLabel(ratio, t)}</option>)}
                          </select>
                        </label>}
                        {videoSpec && !followsSource && seconds.length > 1 && (
                          <label className="flex items-center gap-1.5">
                            <span className="text-slate-500 dark:text-slate-400">{t('resultTools.promptBatch.duration')}</span>
                            <select aria-label={t('resultTools.promptBatch.entryField', { name: title, field: t('resultTools.promptBatch.duration') })} value={entry.duration === undefined ? '' : videoSpec.duration} disabled={disabled} onChange={event => patch(entry.id, { duration: event.target.value ? Number(event.target.value) : undefined })} className="rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs dark:border-white/15 dark:bg-[#1B1C20]">
                              <option value="">{t('resultTools.promptBatch.inherit')}</option>
                              {seconds.map(duration => <option key={duration} value={duration}>{t('resultTools.promptBatch.seconds', { count: duration })}</option>)}
                            </select>
                          </label>
                        )}
                      </div>
                      <textarea aria-label={t('resultTools.promptBatch.entryField', { name: title, field: t('promptBar.prompt') })} value={entry.prompt} disabled={disabled} onChange={event => patch(entry.id, { prompt: event.target.value })} rows={4} className="mt-2 w-full rounded-xl border border-slate-200 bg-white p-2.5 leading-6 text-slate-800 dark:border-white/15 dark:bg-[#1B1C20] dark:text-slate-100" />
                      {!entry.frameIndexes && source.media.length > 0 && (
                        <fieldset className="mt-2 flex flex-wrap gap-2">
                          <legend className="mb-1 text-slate-500 dark:text-slate-400">{t('resultTools.promptBatch.references')}</legend>
                          {source.media.map((item, index) => !item.url || item.type === 'document' || (!isVideo && item.type !== 'image' && source.canvasDraftOperationId) ? null : (
                            <label key={`${index}-${item.url}`} className="flex items-center gap-1 rounded-lg border border-slate-200/80 bg-white px-2 py-1 dark:border-white/10 dark:bg-white/5">
                              <input type="checkbox" disabled={disabled} checked={entry.referenceIndexes?.includes(index) ?? true} onChange={event => {
                                const current = entry.referenceIndexes || source.media.flatMap((media, i) => (media.type !== 'document' && media.url ? [i] : []));
                                patch(entry.id, { referenceIndexes: event.target.checked ? [...current, index].sort((a, b) => a - b) : current.filter(i => i !== index) });
                              }} />
                              {t(item.type === 'video' ? 'assets.video' : 'assets.image')} {entry.mediaType === 'video' ? source.media.slice(0, index + 1).filter(media => media.type === item.type).length : index + 1}{item.name ? `：${item.name}` : ''}
                            </label>
                          ))}
                        </fieldset>
                      )}
                      {entry.issue && <p className="mt-1 text-amber-700 dark:text-amber-300">{entry.issue === DEPENDENT_GENERATION_PROMPT_ISSUE ? t('resultTools.promptBatch.dependent') : entry.issue}</p>}
                    </details>
                  )}
                  {task?.resultUrl && <div className="mt-2 flex flex-wrap gap-3 text-indigo-600 dark:text-indigo-300">
                    <button type="button" onClick={() => agentBatch.readState().setPreviewTask(task)} className="cursor-pointer font-medium hover:underline">{t('resultTools.promptBatch.preview')}</button>
                    {source.canvasDraftOperationId && <button type="button" onClick={() => focusResult(entry.id)} className="cursor-pointer font-medium hover:underline">{t('resultTools.promptBatch.locate')}</button>}
                  </div>}
                </article>
              );
            })}
          </div>

          <div className="flex flex-wrap items-center justify-end gap-2.5 pt-1">
            <button type="button" disabled={disabled || submitting || !selected.length} onClick={() => {
              try { saveGenerationBatchDraft(source.sourceId, drafts.length <= GENERATION_BATCH_LIMIT ? drafts : selected, settings); setError(''); setNotice(t(canvasProjectId ? 'resultTools.promptBatch.savedCanvas' : 'resultTools.promptBatch.saved')); }
              catch (cause) { setError(formatServiceError(cause, t, 'resultTools.promptBatch.saveFailed')); }
            }} className="cursor-pointer rounded-xl border border-slate-200/90 bg-white px-3.5 py-2 font-medium text-slate-700 hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-40 dark:border-white/15 dark:bg-white/5 dark:text-slate-200 dark:hover:bg-white/10">{t('resultTools.promptBatch.save')}</button>
            {failed.length > 0 && <button type="button" disabled={!canRetry} onClick={() => void generate(true)} className="cursor-pointer rounded-xl bg-slate-900 px-4 py-2 font-semibold text-white disabled:cursor-not-allowed disabled:opacity-40 dark:bg-white dark:text-slate-950">{t('resultTools.promptBatch.retry', { count: failed.length })}</button>}
            {selected.length > 0 && <button type="button" disabled={!canGenerate} onClick={() => void generate()} className="cursor-pointer rounded-xl bg-slate-900 px-4 py-2 font-semibold text-white shadow-xs hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-40 dark:bg-white dark:text-slate-950">{t('resultTools.promptBatch.generate', { count: selected.length })}</button>}
          </div>
        </div>
      )}
    </section>
  );
}
