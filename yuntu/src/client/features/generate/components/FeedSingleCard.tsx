import { memo } from 'react';
import { localizeImageEditTitle, useI18n } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import ErrorNotice from '@client/shared/ui/ErrorNotice';
import type { GenerationTask } from '@client/store';
import { getAspectRatioClass, getSingleMediaContainerClass } from '../model/generateCanvasLayout';
import { isAgentTurnTask } from '../model/generateWorkspaceLayout';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import LazyVideoCover from '@client/shared/media/widgets/LazyVideoCover';
import AIGeneratingCard from '@client/shared/ui/AIGeneratingCard';
import { peekDepthSubmit } from '@client/shared/api/generation/depthGeneration';
import { isDepthImageTask, isDepthVideoTask } from '@client/shared/media/generationAttempt';
import {
  Upload,
  Maximize2,
  Volume2,
} from 'lucide-react';
import FeedCardActionBar from './FeedCardActionBar';
import AgentTurn from './AgentTurn';

export function getFeedImageUrl(
  url?: string | null,
  opts?: { thumb?: boolean; width?: number }
): string {
  if (!url) return '';
  if (
    url.includes('/azhuo/') &&
    (url.includes('.aliyuncs.com') ||
      url.includes('.myqcloud.com') ||
      url.includes('.r2.cloudflarestorage.com') ||
      url.includes('.amazonaws.com'))
  ) {
    return proxyMediaUrl(url, opts ?? { thumb: true, width: 960 });
  }
  return url;
}

interface FeedSingleCardProps {
  primaryTask: GenerationTask;
  mediaSize: string;
  batchTasks: GenerationTask[];
  isBatchVideo: boolean;
  premiumGeneratingTaskId: string | null;
  onPreview: (task: GenerationTask, allTasks: GenerationTask[]) => void;
  onReuse: (task: GenerationTask) => void;
  onRegenerate: (task: GenerationTask, route?: string) => void;
  onRetry: (task: GenerationTask) => void;
  onRetryWithFile: (task: GenerationTask, file: File) => void;
  onCopyPrompt?: (task: GenerationTask) => void;
  onDownload?: (url: string, title?: string) => void;
  onDelete: (task: GenerationTask) => void;
}

const FeedSingleCard = memo(function FeedSingleCard({
  primaryTask,
  mediaSize,
  batchTasks,
  isBatchVideo,
  premiumGeneratingTaskId,
  onPreview,
  onReuse,
  onRegenerate,
  onRetry,
  onRetryWithFile,
  onCopyPrompt,
  onDelete,
}: FeedSingleCardProps) {
  const { t } = useI18n();
  if (isAgentTurnTask(primaryTask)) {
    return <AgentTurn task={primaryTask} onRegenerate={onRegenerate} onDelete={onDelete} />;
  }

  if (primaryTask.status === 'FAILURE') {
    const isDepthTask = isDepthImageTask(primaryTask) || isDepthVideoTask(primaryTask);
    const needsFile = isDepthTask
      && (primaryTask.failReason?.includes('无法读取上传文件') || !peekDepthSubmit(primaryTask.id));
    const canRetry = !primaryTask.submissionRecoveryRequired;
    const reason = formatServiceError(primaryTask.failReason, t, 'serviceErrors.canvasGenerationFailed');
    const routeHint = /模型分组.*(?:没可用|无可用|没有可用)源站/.test(primaryTask.failReason || '')
      ? t('serviceErrors.switchRoute') : '';
    return (
      <div className="w-[min(28rem,100%)]">
        <ErrorNotice size="generation" reason={reason} hint={routeHint} className="min-h-28" />
        <div className="mt-2">
          <FeedCardActionBar
            onReuse={() => onReuse(primaryTask)}
            reEditLabel={t('serviceErrors.editPrompt')}
            onRegenerate={canRetry && !needsFile ? () => onRetry(primaryTask) : undefined}
            regenerateLabel={t('common.retry')}
            onCopyPrompt={onCopyPrompt ? () => onCopyPrompt(primaryTask) : undefined}
            onDelete={() => onDelete(primaryTask)}
            deleteText={t('serviceErrors.deleteFailed')}
            deleteLabel={t('resultTools.batch.deleteRecord')}
            extraAction={canRetry && needsFile ? (
              <label className="relative inline-flex min-h-8 cursor-pointer items-center gap-1.5 rounded-md px-2 text-xs font-medium text-slate-700 hover:bg-zinc-100 focus-within:outline-2 focus-within:outline-sky-500 dark:text-slate-200 dark:hover:bg-white/10">
                <Upload className="size-3.5 shrink-0" aria-hidden="true" />
                <span>{t('resultTools.batch.reselect')}</span>
                <input
                  type="file"
                  accept={isDepthVideoTask(primaryTask) ? 'video/*' : 'image/*'}
                  className="absolute inset-0 size-full cursor-pointer opacity-0"
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    if (file) onRetryWithFile(primaryTask, file);
                    e.target.value = '';
                  }}
                />
              </label>
            ) : undefined}
          />
        </div>
      </div>
    );
  }

  return (
    <div className="w-fit max-w-full space-y-1.5">
      <div
        className={`relative rounded-xl overflow-hidden ring-1 ring-black/[0.08] dark:ring-white/[0.08] shadow-[0_4px_20px_-4px_rgba(0,0,0,0.06)] hover:shadow-[0_12px_28px_-6px_rgba(0,0,0,0.12)] bg-white dark:bg-zinc-900/60 max-h-[350px] transition-all duration-300 ${getSingleMediaContainerClass(mediaSize)} ${getAspectRatioClass(primaryTask.size)}`}
      >
        {primaryTask.status === 'SUCCESS' && primaryTask.resultUrl ? (
          /* 生成成功状态 */
          <div className="relative w-full h-full group/media">
            {primaryTask.mediaType === 'audio' || primaryTask.resultUrl.endsWith('.mp3') || primaryTask.resultUrl.endsWith('.wav') ? (
              <div className="w-full h-full flex flex-col items-center justify-center p-5 bg-gradient-to-br from-indigo-950/40 via-slate-900/60 to-purple-950/40 backdrop-blur-md">
                <div className="w-12 h-12 rounded-2xl bg-indigo-500/20 border border-indigo-400/30 flex items-center justify-center mb-3 text-indigo-400 shadow-lg">
                  <Volume2 className="w-6 h-6" />
                </div>
                <div className="text-center px-4 max-w-full mb-3">
                  <p className="text-xs sm:text-sm font-semibold text-white/95 truncate" title={primaryTask.title || primaryTask.prompt}>
                    {primaryTask.title || t('resultTools.batch.generatedAudio')}
                  </p>
                  <p className="text-[11px] text-slate-400 mt-0.5 line-clamp-2" title={primaryTask.prompt}>
                    {primaryTask.prompt}
                  </p>
                </div>
                <audio
                  src={proxyMediaUrl(primaryTask.resultUrl)}
                  controls
                  className="w-full max-w-[280px] h-9 outline-none rounded-lg"
                  preload="metadata"
                />
              </div>
            ) : (
              <button
                type="button"
                aria-label={t(isBatchVideo ? 'resultTools.batch.previewVideo' : 'resultTools.batch.previewImage')}
                data-context-media-trigger={primaryTask.resultUrl ? 'true' : undefined}
                data-context-media-type={isBatchVideo ? 'video' : 'image'}
                data-context-media-url={primaryTask.resultUrl}
                data-context-media-alt={localizeImageEditTitle(primaryTask, t) || primaryTask.title || primaryTask.prompt}
                data-context-media-title={primaryTask.title}
                data-context-media-prompt={primaryTask.prompt}
                data-context-media-id={primaryTask.dbId}
                data-context-media-local-id={primaryTask.dbId ? undefined : primaryTask.id}
                data-context-media-source="generate"
                className="block w-full h-full cursor-pointer focus-visible:outline-offset-[-3px]"
                onClick={() => onPreview(primaryTask, batchTasks)}
                title={t('resultTools.batch.fullPreview')}
              >
                {isBatchVideo ? <LazyVideoCover src={proxyMediaUrl(primaryTask.resultUrl!)} /> : <img
                  src={getFeedImageUrl(primaryTask.resultUrl, { thumb: true, width: 960 })}
                  alt={localizeImageEditTitle(primaryTask, t) || t('resultTools.batch.result')}
                  loading="lazy"
                  referrerPolicy="no-referrer"
                  onError={(e) => {
                    const target = e.currentTarget;
                    if (!target.dataset.hasRetried && primaryTask.resultUrl) {
                      target.dataset.hasRetried = 'true';
                      target.src = proxyMediaUrl(primaryTask.resultUrl);
                    }
                  }}
                  className="w-full h-full object-cover transition-transform duration-300 group-hover/media:scale-102 cursor-pointer select-none"
                />}
              </button>
            )}

            <div className="absolute inset-0 bg-slate-950/25 opacity-0 group-hover/media:opacity-100 transition-opacity flex items-center justify-center pointer-events-none">
              <div className="px-3 py-1.5 rounded-xl bg-black/75 text-white text-xs font-medium flex items-center gap-1.5 shadow-lg">
                <Maximize2 className="w-3.5 h-3.5" />
                <span>{t('resultTools.batch.zoomHint')}</span>
              </div>
            </div>
          </div>
        ) : (
          /* 生成中 / 未就绪动画状态 */
          <div className="absolute inset-0 z-10">
            <AIGeneratingCard
              task={primaryTask}
              showProgressBadge={true}
              isVideo={Boolean(isBatchVideo)}
              variant={primaryTask.id === premiumGeneratingTaskId ? 'premium' : 'lite'}
            />
          </div>
        )}
      </div>

      <FeedCardActionBar
        onReuse={() => onReuse(primaryTask)}
        onCopyPrompt={onCopyPrompt ? () => onCopyPrompt(primaryTask) : undefined}
        onRegenerate={() => onRegenerate(primaryTask)}
        regenerateDisabled={primaryTask.submissionRecoveryRequired}
        onDelete={() => onDelete(primaryTask)}
        deleteText={t('resultTools.batch.deleteGroup')}
        reEditTitle={t('resultTools.batch.reedit')}
        regenerateTitle={t(primaryTask.submissionRecoveryRequired ? 'resultTools.batch.recheck' : 'resultTools.batch.regenerate')}
      />
    </div>
  );
});

export default FeedSingleCard;
