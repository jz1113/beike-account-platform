import { useState, useEffect, useMemo } from 'react';
import type { RefObject } from 'react';
import { ArrowDown, Camera, Info, Sparkle } from 'lucide-react';
import { useShallow } from 'zustand/react/shallow';
import { useAppStore, type GenerationTask } from '@client/store';
import { localizeCameraAngle, localizeImageEditTitle, useI18n } from '@client/shared/i18n';
import {
  getAspectRatioFromSize,
  formatDisplayModel,
  formatModelNameWithoutVendor,
  formatDepthQualityLabel,
  formatImageQualityLabel,
  isDepthMediaType,
} from '@shared/domain/media/drawing';
import { isAgentTurnTask, isGenerateVideoTask, type FlatBatchItem } from '../model/generateWorkspaceLayout';
import { useGenerateTaskActions } from '../hooks/useGenerateTaskActions';
import FeedSingleCard from './FeedSingleCard';
import FeedExpandedGrid from './FeedExpandedGrid';
import { getBatchWidthClass } from '../model/generateCanvasLayout';

export interface GenerateTaskFeedProps {
  scrollContainerRef: RefObject<HTMLDivElement | null>;
  pageMediaDropProps: Record<string, unknown>;
  taskBatches: { batchId: string; tasks: GenerationTask[] }[];
  visibleFlatBatches: FlatBatchItem[];
  isAgentConversation: boolean;
  hasMoreBatches: boolean;
  loadMoreSentinelRef: RefObject<HTMLDivElement | null>;
  onPinToLatest: () => void;
  onShowToast: (msg: string) => void;
}

export function GenerateTaskFeed({
  scrollContainerRef,
  pageMediaDropProps,
  taskBatches,
  visibleFlatBatches,
  isAgentConversation,
  hasMoreBatches,
  loadMoreSentinelRef,
  onPinToLatest,
  onShowToast,
}: GenerateTaskFeedProps) {
  const { t } = useI18n();
  const {
    setPreviewTask,
    deleteGenerationTask,
    generationHistoryReady,
  } = useAppStore(useShallow(state => ({
    setPreviewTask: state.setPreviewTask,
    deleteGenerationTask: state.deleteGenerationTask,
    generationHistoryReady: state.generationHistoryReady,
  })));

  const [showScrollBottom, setShowScrollBottom] = useState(false);

  useEffect(() => {
    const el = scrollContainerRef.current;
    if (!el) return;
    const handleScroll = () => {
      const distanceToBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
      setShowScrollBottom(distanceToBottom > 220);
    };
    handleScroll();
    el.addEventListener('scroll', handleScroll, { passive: true });
    return () => el.removeEventListener('scroll', handleScroll);
  }, [scrollContainerRef, visibleFlatBatches]);

  const premiumGeneratingTaskId = useMemo(() => {
    for (let i = visibleFlatBatches.length - 1; i >= 0; i--) {
      const t = visibleFlatBatches[i].batch.tasks[0];
      if (!t) continue;
      if (t.status !== 'SUCCESS' || !t.resultUrl) return t.id;
    }
    return null;
  }, [visibleFlatBatches]);

  const {
    handleReuseTask,
    handleRetryTask,
    handleRegenerateTask,
    handleRegenerateBatch,
    handleRetryWithFile,
  } = useGenerateTaskActions(onShowToast);

  const handleCopyPrompt = (task: GenerationTask) => {
    const prompt = task.prompt?.trim();
    if (!prompt || !navigator.clipboard) {
      onShowToast(t('common.failed'));
      return;
    }
    navigator.clipboard.writeText(prompt).then(
      () => onShowToast(t('common.copied')),
      () => onShowToast(t('common.failed')),
    );
  };

  return (
    <div
      ref={scrollContainerRef}
      data-generate-scroll
      {...pageMediaDropProps}
      className="flex-1 min-h-0 overflow-y-auto [overflow-anchor:none] px-4 sm:px-6 pt-8 sm:pt-10 pb-6 relative"
    >
      {taskBatches.length === 0 && (
        <div className="min-h-[45vh] flex flex-col items-center justify-center gap-2 text-center px-4" role="status" aria-live="polite">
          <p className="text-base font-medium text-slate-600 dark:text-slate-300">{t(generationHistoryReady ? 'generate.emptyTitle' : 'generate.restoringHistory')}</p>
          {generationHistoryReady && <p className="text-sm text-slate-500 dark:text-slate-400">{t('generate.emptyHint')}</p>}
        </div>
      )}
      {taskBatches.length > 0 && (
        <div className="w-full space-y-8 animate-fade-in">
          {hasMoreBatches && (
            <div ref={loadMoreSentinelRef} className="col-span-full h-8 w-full flex items-center justify-center text-xs text-slate-400 py-2" aria-hidden>
              <span>{t('generate.loadingOlder')}</span>
            </div>
          )}
          {visibleFlatBatches.map(({ batch, bIdx, dateLabel }, index) => {
            const showDateLabel = index === 0 || visibleFlatBatches[index - 1].dateLabel !== dateLabel;
            return (
              <div
                key={`${batch.batchId || 'batch'}-${bIdx}`}
                className={`min-w-0 ${batch.tasks.length > 1 ? 'col-span-full' : ''} ${isAgentConversation && !batch.tasks.some(isAgentTurnTask) ? 'mx-auto w-full max-w-3xl' : ''}`}
              >
                <div className="space-y-3">
                  {showDateLabel && (
                    <h2 className={`text-xl font-bold tracking-tight text-slate-900 dark:text-white/95 ${isAgentConversation ? 'max-w-3xl mx-auto' : ''}`}>
                      {dateLabel}
                    </h2>
                  )}
                  {(() => {
                    const isBatchVideo = batch.tasks.some(isGenerateVideoTask);
                    const isBatchDepth = batch.tasks.some((t) =>
                      isDepthMediaType(t.mediaType)
                    );

                    const displayModelFull = formatDisplayModel(batch.model, isBatchVideo);
                    const displayModel = formatModelNameWithoutVendor(batch.model, isBatchVideo);
                    const displayRatio = getAspectRatioFromSize(batch.size);
                    const rawQuality = batch.quality || batch.tasks[0]?.quality;
                    const displayQuality = isBatchDepth
                      ? formatDepthQualityLabel(rawQuality)
                      : isBatchVideo
                      ? rawQuality || batch.tasks[0]?.videoResolution || '720P'
                      : formatImageQualityLabel(rawQuality);

                    const primaryTask = batch.tasks[0];
                    const isSingle = batch.tasks.length === 1;

                    const rawTitle =
                      batch.title || batch.prompt?.slice(0, 20) || t('generate.defaultTitle');
                    const cleanBatchTitle = rawTitle.replace(
                      /^第\s*\d+\s*张\s*[:：]\s*/,
                      ''
                    );
                    const displayBatchTitle = localizeImageEditTitle({ ...primaryTask, title: cleanBatchTitle }, t) || cleanBatchTitle;

                    const isMultiAngle =
                      primaryTask?.taskType === 'multi_angle' ||
                      Boolean(primaryTask?.angleName) ||
                      batch.tasks.some((t) => t.taskType === 'multi_angle') ||
                      cleanBatchTitle.includes('多角度') ||
                      batch.prompt.includes('【全新单视角摄影转换】');

                    const isSmartEdit =
                      primaryTask?.taskType === 'smart_edit' ||
                      batch.tasks.some((t) => t.taskType === 'smart_edit') ||
                      cleanBatchTitle.includes('智能改图') ||
                      batch.prompt.includes('【智能局部图像编辑任务】');

                    const angleName =
                      primaryTask?.angleName ||
                      batch.tasks.find((t) => t.angleName)?.angleName ||
                      (cleanBatchTitle.match(/多角度视角转换\(([^)]+)\)/)?.[1] ?? undefined);

                    const sourceImageUrl =
                      primaryTask?.sourceImageUrl ||
                      primaryTask?.referenceImageUrl ||
                      primaryTask?.images?.[0] ||
                      batch.tasks.find((t) => t.sourceImageUrl || t.referenceImageUrl)?.sourceImageUrl;

                    const isAgentTask = batch.tasks.some(isAgentTurnTask);
                    const previewTask = batch.tasks.find((task) => task.status === 'SUCCESS' && task.resultUrl);

                    return (
                      <div
                        key={`${batch.batchId || 'batch'}-${bIdx}`}
                        className={`space-y-2 transition-all duration-300 ${isAgentTask
                          ? `w-full ${isAgentConversation ? (primaryTask?.agentTurn?.productWidget ? 'max-w-6xl mx-auto' : 'max-w-3xl mx-auto') : ''}`
                          : isSingle
                          // 单项结果宽度由图片决定，标头与操作栏跟随图片宽度
                          ? 'w-fit max-w-full'
                          : `w-full ${getBatchWidthClass(batch.tasks.length)}`}`}
                      >
                        {!isAgentTask && <FeedBatchHeader
                          displayBatchTitle={displayBatchTitle}
                          batchPrompt={batch.prompt}
                          isBatchVideo={isBatchVideo}
                          displayModel={displayModel}
                          displayModelFull={displayModelFull}
                          displayRatio={displayRatio}
                          displayQuality={displayQuality}
                          isMultiAngle={isMultiAngle}
                          angleName={angleName}
                          isSmartEdit={isSmartEdit}
                          sourceImageUrl={sourceImageUrl}
                          onPreviewSourceImage={(url) => {
                            setPreviewTask({
                              id: `preview-source-${Date.now()}`,
                              title: t('resultTools.batch.sourceReference'),
                              prompt: batch.prompt,
                              model: batch.model,
                              size: batch.size,
                              quality: rawQuality || 'medium',
                              resultUrl: url,
                              status: 'SUCCESS',
                              progress: '100%',
                              useReferenceImage: false,
                            });
                          }}
                          onShowDetails={previewTask ? () => setPreviewTask(previewTask, batch.tasks) : undefined}
                        />}

                        {/* 2. 媒体内容展示区域 */}
                        {isSingle ? (
                          /* 单项结果的预览和操作栏各自决定宽度 */
                          <FeedSingleCard
                            primaryTask={primaryTask}
                            mediaSize={batch.size}
                            batchTasks={batch.tasks}
                            isBatchVideo={isBatchVideo}
                            premiumGeneratingTaskId={premiumGeneratingTaskId}
                            onPreview={setPreviewTask}
                            onReuse={handleReuseTask}
                            onRegenerate={handleRegenerateTask}
                            onRetry={handleRetryTask}
                            onRetryWithFile={handleRetryWithFile}
                            onCopyPrompt={handleCopyPrompt}
                            onDelete={(task) => {
                              try {
                                deleteGenerationTask(task.id);
                                onShowToast(t('resultTools.batch.removedCard'));
                              } catch {
                                onShowToast(t('resultTools.batch.removeFailed'));
                              }
                            }}
                          />
                        ) : (
                          /* 2.2 多张图并排平铺网格 (图同款) */
                          <FeedExpandedGrid
                            batch={batch}
                            primaryTask={primaryTask}
                            isBatchVideo={isBatchVideo}
                            premiumGeneratingTaskId={premiumGeneratingTaskId}
                            onPreview={setPreviewTask}
                            onReuse={handleReuseTask}
                            onRegenerate={handleRegenerateBatch}
                            onCopyPrompt={handleCopyPrompt}
                            onDeleteBatch={(tasks) => {
                              tasks.forEach(task => deleteGenerationTask(task.id));
                              onShowToast(t('resultTools.batch.removedGroup'));
                            }}
                            onDeleteTask={(task) => {
                              deleteGenerationTask(task.id);
                              onShowToast(task.status === 'IN_PROGRESS'
                                ? t('resultTools.batch.clearedPending')
                                : t('resultTools.batch.cleared'));
                            }}
                            onDeleteFailedTasks={(tasksToClear) => {
                              const failedTasks = tasksToClear.filter((task) => task.status === 'FAILURE');
                              failedTasks.forEach(task => deleteGenerationTask(task.id));
                              onShowToast(t('resultTools.batch.clearedCount', { count: failedTasks.length }));
                            }}
                            onRetryTask={handleRetryTask}
                          />
                        )}
                      </div>
                    );
                  })()}
                </div>
              </div>
            );
          })}
        </div>
      )}

      {showScrollBottom && (
        <button
          type="button"
          onClick={onPinToLatest}
          aria-label={t('generate.scrollLatest')}
          className="fixed bottom-[calc(var(--prompt-dock-h,10rem)+1rem)] left-1/2 -translate-x-1/2 z-40 flex h-9 w-9 items-center justify-center rounded-full border border-slate-200/90 bg-white/95 text-slate-600 shadow-md backdrop-blur-xs transition-all hover:bg-white hover:text-slate-900 hover:shadow-lg cursor-pointer animate-fade-in dark:hover:text-white dark:text-slate-300 dark:hover:bg-white/10 dark:border-white/10 dark:bg-[#18191c]/95"
        >
          <ArrowDown className="h-4 w-4" />
        </button>
      )}
    </div>
  );
}

interface FeedBatchHeaderProps {
  displayBatchTitle: string;
  batchPrompt: string;
  isBatchVideo: boolean;
  displayModel: string;
  displayModelFull: string;
  displayRatio: string;
  displayQuality: string;
  isMultiAngle?: boolean;
  angleName?: string;
  isSmartEdit?: boolean;
  sourceImageUrl?: string;
  onPreviewSourceImage?: (url: string) => void;
  onShowDetails?: () => void;
}

const headerChipClass =
  'inline-flex shrink-0 items-center gap-1 rounded-full border border-slate-200/80 bg-slate-100/90 px-2 py-0.5 text-[11.5px] font-medium text-slate-700 dark:border-white/10 dark:bg-white/[0.06] dark:text-zinc-200';
const sourceChipClass =
  'inline-flex shrink-0 items-center gap-1 rounded-full border border-slate-200/80 bg-slate-100/90 px-1.5 py-0.5 text-[11px] text-slate-600 hover:bg-slate-200/90 hover:text-slate-900 dark:border-white/10 dark:bg-white/[0.06] dark:text-zinc-300 dark:hover:bg-white/[0.12] dark:hover:text-white cursor-pointer transition-colors';

function SourceChip({ url, label, onPreview }: { url: string; label: string; onPreview?: (url: string) => void }) {
  const { t } = useI18n();
  return (
    <button type="button" onClick={() => onPreview?.(url)} className={sourceChipClass} title={t('mediaPreview.openReferenceImage')}>
      <img src={url} alt={t('resultTools.batch.sourceReference')} className="size-3.5 shrink-0 rounded-xs border border-black/10 object-cover" />
      <span>{label}</span>
    </button>
  );
}

/**
 * 结果标头：第一行为提示词标题或任务类型胶囊，第二行为弱化的模型与规格参数。
 * 宽度不参与撑开父容器（w-0 min-w-full），始终跟随下方图片宽度并单行截断。
 */
function FeedBatchHeader({
  displayBatchTitle,
  batchPrompt,
  isBatchVideo,
  displayModel,
  displayModelFull,
  displayRatio,
  displayQuality,
  isMultiAngle,
  angleName,
  isSmartEdit,
  sourceImageUrl,
  onPreviewSourceImage,
  onShowDetails,
}: FeedBatchHeaderProps) {
  const { t } = useI18n();
  const angle = angleName ? localizeCameraAngle(angleName, t) : undefined;
  const separator = <span aria-hidden="true" className="shrink-0 text-slate-300 dark:text-white/20">·</span>;

  return (
    <div className="@container w-0 min-w-full space-y-1 px-0.5 select-none">
      <div className="flex min-w-0 items-center gap-1.5">
        {isMultiAngle ? (
          <>
            <span className={headerChipClass} title={angle ? t('resultTools.batch.angleLabel', { angle }) : t('mediaPreview.multiAngle')}>
              <Camera aria-hidden="true" className="size-3.5 text-indigo-500 dark:text-indigo-400" />
              <span className="truncate">{[t('mediaPreview.multiAngle'), angle].filter(Boolean).join(' · ')}</span>
            </span>
            {sourceImageUrl && <SourceChip url={sourceImageUrl} label={t('assets.image')} onPreview={onPreviewSourceImage} />}
          </>
        ) : isSmartEdit ? (
          <>
            <span className={headerChipClass} title={t('mediaPreview.smartEdit')}>
              <Sparkle aria-hidden="true" className="size-3.5 text-[#007AFF]" />
              <span>{t('mediaPreview.smartEdit')}</span>
            </span>
            {sourceImageUrl && <SourceChip url={sourceImageUrl} label={t('resultTools.smart.source')} onPreview={onPreviewSourceImage} />}
          </>
        ) : (
          <span className="min-w-0 truncate text-[13.5px] font-medium text-slate-900 dark:text-white/95" title={batchPrompt}>
            {displayBatchTitle}
          </span>
        )}
      </div>

      <div className="flex min-w-0 items-center gap-1.5 whitespace-nowrap text-[11.5px] text-slate-400 dark:text-white/45">
        <span className="min-w-0 truncate" title={displayModelFull}>
          {isBatchVideo ? t('resultTools.batch.videoModel', { model: displayModel }) : displayModel}
        </span>
        {separator}
        <span className="shrink-0">{displayRatio}</span>
        {separator}
        <span className="shrink-0">{displayQuality}</span>
        {onShowDetails && (
          <button
            type="button"
            onClick={onShowDetails}
            className="ml-auto inline-flex shrink-0 items-center gap-1 pl-1 hover:text-slate-700 dark:hover:text-white/85 cursor-pointer transition-colors"
            title={t('resultTools.batch.angleDetails')}
            aria-label={t('resultTools.batch.details')}
          >
            <span className="hidden @min-[200px]:inline">{t('resultTools.batch.details')}</span>
            <Info aria-hidden="true" className="size-3" />
          </button>
        )}
      </div>
    </div>
  );
}
