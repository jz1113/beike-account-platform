import { memo } from 'react';
import { useI18n } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { type GenerationTask } from '@client/store';
import { getAspectRatioClass, getBatchGridClass } from '../model/generateCanvasLayout';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import AIGeneratingCard from '@client/shared/ui/AIGeneratingCard';
import LazyVideoCover from '@client/shared/media/widgets/LazyVideoCover';
import { isGenerateVideoTask } from '../model/generateWorkspaceLayout';
import { getFeedImageUrl } from './FeedSingleCard';
import { RotateCw, Maximize2, X } from 'lucide-react';
import FeedCardActionBar from './FeedCardActionBar';

interface FeedExpandedGridProps {
  batch: { batchId: string; tasks: GenerationTask[] };
  primaryTask: GenerationTask;
  isBatchVideo: boolean;
  premiumGeneratingTaskId: string | null;
  onPreview: (task: GenerationTask, allTasks: GenerationTask[]) => void;
  onReuse: (task: GenerationTask) => void;
  onRegenerate: (tasks: GenerationTask[]) => void;
  onCopyPrompt?: (task: GenerationTask) => void;
  onDownload?: (url: string, title?: string) => void;
  onDeleteBatch: (tasks: GenerationTask[]) => void;
  onDeleteTask?: (task: GenerationTask) => void;
  onDeleteFailedTasks?: (tasks: GenerationTask[]) => void;
  onRetryTask?: (task: GenerationTask) => void;
}

const FeedExpandedGrid = memo(function FeedExpandedGrid({
  batch,
  primaryTask,
  isBatchVideo,
  premiumGeneratingTaskId,
  onPreview,
  onReuse,
  onRegenerate,
  onCopyPrompt,
  onDeleteBatch,
  onDeleteTask,
  onDeleteFailedTasks,
  onRetryTask,
}: FeedExpandedGridProps) {
  const { t } = useI18n();
  // 仅清理确定失败的任务，进行中的任务继续生成。
  const failedTasks = batch.tasks.filter(
    (t) => t.status === 'FAILURE'
  );
  const successTasks = batch.tasks.filter(
    (t) => t.status === 'SUCCESS' && Boolean(t.resultUrl)
  );
  const showClearFailedBtn =
    failedTasks.length > 0 &&
    successTasks.length > 0 &&
    typeof onDeleteFailedTasks === 'function';

  return (
    <div className="w-full space-y-1.5">
      {/* 1. 多图网格（4 张图在一行等分排列，带轻微圆角与间隙） */}
      <div className={`${getBatchGridClass(batch.tasks.length)} gap-2 sm:gap-2.5 w-full`}>
        {batch.tasks.map((task, idx) => {
          const isSuccess = task.status === 'SUCCESS' && Boolean(task.resultUrl);
          const isFailure = task.status === 'FAILURE';
          const isGenerating = !isSuccess && !isFailure;
          const retry = task.submissionRecoveryRequired ? undefined : onRetryTask;

          const firstGeneratingIdx = batch.tasks.findIndex(
            (t) => t.status !== 'SUCCESS' && t.status !== 'FAILURE' && !t.resultUrl
          );
          const showProgressBadge = isGenerating && idx === firstGeneratingIdx;

          return (
            <div
              key={`${task.id || 't'}-${idx}`}
              className={`relative w-full rounded-xl overflow-hidden ring-1 ring-black/[0.08] dark:ring-white/[0.08] shadow-[0_4px_16px_-4px_rgba(0,0,0,0.05)] hover:shadow-[0_10px_24px_-6px_rgba(0,0,0,0.1)] bg-slate-50 dark:bg-zinc-900/60 max-h-[350px] transition-shadow duration-200 group/card ${getAspectRatioClass(
                task.size
              )}`}
            >
              {onDeleteTask && (
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    onDeleteTask(task);
                  }}
                  className={`absolute top-2 right-2 z-30 w-6 h-6 rounded-full flex items-center justify-center transition-all cursor-pointer ${
                    isFailure
                      ? 'text-zinc-500 hover:bg-zinc-200 dark:text-zinc-400 dark:hover:bg-white/10'
                      : isGenerating
                      ? 'bg-black/30 hover:bg-red-600 text-white/90 opacity-80 group-hover/card:opacity-100'
                      : 'bg-black/35 hover:bg-red-600 text-white/90 opacity-0 group-hover/card:opacity-100'
                  }`}
                  title={isFailure ? t('serviceErrors.clearFailed') : t(isGenerating ? 'resultTools.batch.removePending' : 'resultTools.batch.removeImage')}
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              )}

              {isFailure ? (
                <div className="absolute inset-0">
                  <ErrorNotice
                    size="generation"
                    compact
                    reason={formatServiceError(task.failReason, t, 'serviceErrors.generationInterrupted')}
                    className={`size-full ${retry ? 'pb-8' : ''}`}
                  />
                  {retry && (
                    <div className="absolute inset-x-0 bottom-1 flex justify-center">
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          retry(task);
                        }}
                        className="flex cursor-pointer items-center gap-1 rounded-lg bg-zinc-100 px-2 py-1 text-[11px] font-medium text-zinc-700 hover:bg-zinc-200 dark:bg-zinc-800 dark:text-zinc-200 dark:hover:bg-zinc-700"
                      >
                        <RotateCw className="w-3 h-3" />
                        <span>{t('common.retry')}</span>
                      </button>
                    </div>
                  )}
                </div>
              ) : isGenerating ? (
                /* 正在生成中 */
                <AIGeneratingCard
                  task={task}
                  showProgressBadge={showProgressBadge}
                  isVideo={isBatchVideo}
                  variant={task.id === premiumGeneratingTaskId ? 'premium' : 'lite'}
                />
              ) : (
                /* 生成成功 (高清图片展示) */
                <div className="relative w-full h-full">
                  <button type="button" aria-label={t(isGenerateVideoTask(task) ? 'resultTools.batch.previewVideo' : 'resultTools.batch.previewImage')}
                    data-context-media-trigger={task.resultUrl ? 'true' : undefined}
                    data-context-media-type={isGenerateVideoTask(task) ? 'video' : 'image'}
                    data-context-media-url={task.resultUrl}
                    data-context-media-alt={task.title || task.prompt}
                    data-context-media-title={task.title}
                    data-context-media-prompt={task.prompt}
                    data-context-media-id={task.dbId}
                data-context-media-local-id={task.dbId ? undefined : task.id}
                    data-context-media-source="generate"
                    className="block h-full w-full cursor-pointer focus-visible:outline-offset-[-3px]"
                    onClick={() => onPreview(task, batch.tasks)}>
                    {isGenerateVideoTask(task) ? (
                      <LazyVideoCover src={proxyMediaUrl(task.resultUrl!, { asVideo: true })} />
                    ) : <img
                      src={getFeedImageUrl(task.resultUrl, { thumb: true, width: 640 })}
                      alt=""
                      referrerPolicy="no-referrer"
                      onError={(e) => {
                        const target = e.currentTarget;
                        if (!target.dataset.hasRetried && task.resultUrl) {
                          target.dataset.hasRetried = 'true';
                          target.src = proxyMediaUrl(task.resultUrl);
                        }
                      }}
                      className="w-full h-full object-cover cursor-pointer hover:scale-102 transition-transform duration-300 select-none"
                    />}
                  </button>

                  {/* 悬停放大指引 */}
                  <div
                    className="absolute inset-0 bg-slate-950/20 opacity-0 group-hover/card:opacity-100 transition-opacity flex items-center justify-center cursor-pointer pointer-events-none"
                  >
                    <div className="px-2.5 py-1 rounded-xl bg-black/75 text-white text-[11px] font-medium flex items-center gap-1 shadow-md">
                      <Maximize2 className="w-3 h-3" />
                      <span>{t('canvas.zoomIn')}</span>
                    </div>
                  </div>
                </div>
              )}
            </div>
          );
        })}
      </div>

      <FeedCardActionBar
        onReuse={() => onReuse(primaryTask)}
        onCopyPrompt={onCopyPrompt ? () => onCopyPrompt(primaryTask) : undefined}
        onRegenerate={() => onRegenerate(batch.tasks)}
        onDelete={() => onDeleteBatch(batch.tasks)}
        deleteText={t('resultTools.batch.deleteGroup')}
        reEditTitle={t('resultTools.batch.reedit')}
        regenerateTitle={t('resultTools.batch.regenerateGroup')}
        failedCount={showClearFailedBtn ? failedTasks.length : 0}
        onClearFailed={showClearFailedBtn ? () => onDeleteFailedTasks?.(failedTasks) : undefined}
      />
    </div>
  );
});

export default FeedExpandedGrid;
