import { portraitTextureEnabled } from '../../model/canvasPortraitTexture';
import { useCanvasNodeIssue } from '../CanvasNodeIssue';
import { resolveCanvasImageConfig } from '../video/CanvasVideoPlayer';
import { isCanvasGridSkillTitle } from '../stage/CanvasImageToolSubmenus';
import { CoverResultReview } from '../cover/CoverWorkflowNodes';
import { CanvasDrawingPromptPanel } from './CanvasDrawingPromptPanel';
import { CanvasGenerationPreview } from '../CanvasGenerationPreview';
import { Image as ImageIcon, WandSparkles, Video } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import type { CanvasNode } from '../../model/types';
import { drawingGeometry } from '../../model/canvasNodeGeometry';
import { CanvasDrawingResultFan } from './CanvasDrawingResultFan';
import { VideoPromptReviewDialog, VideoPromptSkillBadge } from '../video/StudioStoryboardDialog';

import { useCanvasDrawingNodeActions } from '../../hooks/useCanvasDrawingNodeActions';

export function CanvasDrawingNode({
  node, projectId, nodes, selected = false, highlighted = false, showResultFan, onPreview,
}: {
  node: CanvasNode; projectId: string; nodes: CanvasNode[];
  selected?: boolean; highlighted?: boolean; showResultFan: boolean; onPreview?: (url: string) => void;
}) {
  const {
    t, studioCommands, submitting, editorAnchor, motion, isVideo, review, imagePreview,
    imagePreviewReady, setFailedImageUrl, imageLoadFailed, geometry, showGeneration, hasMedia,
    promptSkill, promptSkillLabel, matchingOptimization, hasCoverReview, hasReviewNode,
    resultRuns, activeRunIdx, switchNodeRun,
    updateNode, config, models, selectedModel, videoModel,
    videoMode, duration, busy, uploading, recovering, optimizing,
    nodeIssue, errorText, refs, referenceNames, frameNodes, firstFrame, lastFrame,
    linkedNodes, linkedTextNodes, change, uploadReferences, handleMoveMediaRef, handleReorderMediaRef,
    optimizationRequest, generate,
  } = useCanvasDrawingNodeActions({ node, projectId, nodes, resolveCanvasImageConfig });

  const recovered = errorText === t('canvasMedia.optimizationRecovered');
  useCanvasNodeIssue(recovered ? undefined : nodeIssue);

  const syncResultDimensions = (resultWidth: number, resultHeight: number) => {
    if (!resultWidth || !resultHeight || (node.resultWidth === resultWidth && node.resultHeight === resultHeight)) return;
    const dimensions = { resultWidth, resultHeight };
    updateNode(projectId, node.id, node.drawingManuallySized
      ? { ...dimensions, height: drawingGeometry({ ...node, ...dimensions }).height }
      : dimensions);
  };

  const isPortraitTextureNode =
    !isVideo &&
    Boolean(
      portraitTextureEnabled(node) ||
        isCanvasGridSkillTitle(node.title) ||
        node.specialized?.operation?.startsWith('skill:'),
    );

  return (
    <div ref={editorAnchor} className="pointer-events-none relative text-slate-600 dark:text-slate-300" aria-label={motion ? t('canvasNodes.drawing.motionNode') : isVideo ? t('canvasNodes.drawing.videoNode') : t('canvasNodes.drawing.imageNode')}>
      {review && <VideoPromptReviewDialog key={review.id} review={review} />}
      {isVideo && !motion && review && (
        <div className="pointer-events-auto mb-1.5 flex items-center justify-between gap-1.5">
          <VideoPromptSkillBadge skillId={promptSkill?.id} model={videoModel} label={promptSkillLabel} />
        </div>
      )}

      <div className="relative mx-auto" style={{ width: geometry.width, height: geometry.height }}>
        {!isVideo && studioCommands && hasCoverReview && !hasReviewNode && <CoverResultReview key={node.taskId + (node.imageUrl || '')} node={node} commands={studioCommands} />}
        <div
          data-testid="drawing-preview"
          data-compact-gen-preview="true"
          data-drawing-image-unavailable={imageLoadFailed || undefined}
          style={{ width: geometry.width, height: geometry.height }}
          className={`pointer-events-auto relative z-10 mx-auto flex items-center justify-center overflow-hidden rounded-2xl transition-[border-color,box-shadow] ${
            hasMedia
              ? highlighted ? 'ring-1 ring-[var(--canvas-node-selection)]' : 'ring-1 ring-slate-200/80 dark:ring-white/10'
              : isPortraitTextureNode
                ? selected || highlighted
                  ? 'border border-zinc-500 dark:border-white/55 bg-slate-100 dark:bg-[#1f1f1f]'
                  : 'border border-black/[0.12] dark:border-white/[0.1] bg-slate-100 dark:bg-[#1f1f1f]'
                : selected || highlighted
                  ? 'border border-zinc-500 dark:border-white/55 bg-white dark:bg-[#1f1f1f]'
                  : 'border border-black/[0.12] dark:border-white/[0.1] bg-white dark:bg-[#1f1f1f]'
          }`}
        >
          {showGeneration ? (
            <CanvasGenerationPreview embedded taskKey={node.taskId || node.id} progressNumber={submitting && node.status !== 'generating' ? undefined : node.progress} className="h-full w-full" />
          ) : isVideo && node.videoUrl ? (
            <video
              src={proxyMediaUrl(node.videoUrl)} controls playsInline preload="metadata"
              draggable={false} onDoubleClick={() => onPreview?.(node.videoUrl!)}
              onLoadedMetadata={(event) => {
                const { videoWidth, videoHeight } = event.currentTarget;
                syncResultDimensions(videoWidth, videoHeight);
              }}
              className="h-full w-full object-contain cursor-grab active:cursor-grabbing"
            />
          ) : imageLoadFailed ? (
            <div className="flex flex-col items-center gap-2 px-3 text-center text-xs text-zinc-600 dark:text-zinc-300">
              <p role="status">{busy ? t('canvasNodes.drawing.generating') : t('canvasNodes.drawing.imageUnavailable')}</p>
              {!busy && (
                <button
                  type="button"
                  className="rounded-md border border-current px-2 py-1 hover:opacity-75"
                  onMouseDown={(event) => event.stopPropagation()}
                  onClick={(event) => {
                    event.stopPropagation();
                    setFailedImageUrl(undefined);
                  }}
                >
                  {t('canvasNodes.drawing.retryImage')}
                </button>
              )}
            </div>
          ) : node.imageUrl ? (
            imagePreviewReady && <img
              key={node.imageUrl}
              src={imagePreview?.url || proxyMediaUrl(node.imageUrl)} alt={t('canvasNodes.drawing.imageResult')}
              onError={(event) => {
                const original = proxyMediaUrl(node.imageUrl);
                if (imagePreview && event.currentTarget.getAttribute('src') !== original) {
                  event.currentTarget.src = original;
                  return;
                }
                setFailedImageUrl(node.imageUrl);
              }}
              onLoad={(event) => {
                const img = event.currentTarget;
                syncResultDimensions(imagePreview?.width ?? img.naturalWidth, imagePreview?.height ?? img.naturalHeight);
              }}
              className="h-full w-full cursor-grab object-contain active:cursor-grabbing" draggable={false}
            />
          ) : busy ? (
            <CanvasGenerationPreview embedded taskKey={node.taskId || node.id} progressNumber={node.progress} className="h-full w-full" />
          ) : isPortraitTextureNode ? (
            <div className="pointer-events-none flex flex-col items-center justify-center gap-2 text-center">
              <svg width="56" height="56" viewBox="0 0 64 64" fill="none" aria-hidden="true" className="text-slate-400/50 dark:text-white/22">
                <circle cx="42" cy="20" r="5" fill="currentColor" />
                <path
                  d="M10 46L25.5 25.5C26.7 23.9 29.1 23.9 30.3 25.5L41 39.5L46.2 33C47.4 31.5 49.7 31.5 50.9 33L56 46H10Z"
                  fill="currentColor"
                />
              </svg>
            </div>
          ) : !motion ? (
            <div className="pointer-events-none flex flex-col items-center justify-center gap-2.5 px-4 text-center">
              {isVideo ? (
                <Video aria-hidden="true" className="h-10 w-10 text-zinc-400/75 dark:text-white/25 stroke-[1.5]" />
              ) : (
                <ImageIcon aria-hidden="true" className="h-10 w-10 text-zinc-400/75 dark:text-white/25 stroke-[1.5]" />
              )}
              <span className="sr-only">{isVideo ? t('canvasNodes.titles.video') : t('canvasNodes.titles.image')}</span>
            </div>
          ) : (
            <div className="pointer-events-none absolute inset-3 flex flex-col items-center justify-center gap-2.5 rounded-[10px] border border-dashed border-slate-300/80 dark:border-white/[0.12] bg-[#f5f5f7] dark:bg-[#202022] px-4 text-center">
              <WandSparkles aria-hidden="true" className="h-8 w-8 text-slate-400 dark:text-[#b6b6bf]/70 stroke-[1.5]" />
              <span className="text-lg font-medium tracking-wider text-[#686872] dark:text-[#b6b6bf]">{t('canvasNodes.titles.motion')}</span>
              <span className="text-xs opacity-70">{t('canvasNodes.drawing.motionHint')}</span>
            </div>
          )}
        </div>

        {hasMedia && showResultFan && resultRuns.length > 1 && (
          <CanvasDrawingResultFan
            runs={resultRuns}
            activeIndex={activeRunIdx}
            activeVideoUrl={node.videoUrl}
            isVideo={isVideo}
            width={geometry.width}
            height={geometry.height}
            onSelect={index => switchNodeRun(projectId, node.id, index)}
          />
        )}
      </div>

      {selected && (
        <CanvasDrawingPromptPanel
          editorAnchor={editorAnchor} node={node} projectId={projectId} nodes={nodes} isVideo={isVideo} config={config}
          models={models} selectedModel={selectedModel} videoModel={videoModel} videoMode={videoMode} duration={duration}
          busy={busy} uploading={uploading} recovering={recovering} optimizing={optimizing}
          error={recovered ? errorText : ''} refs={refs} referenceNames={referenceNames}
          frameUrls={frameNodes ? { first: firstFrame, last: lastFrame } : undefined}
          linkedNodes={linkedNodes} linkedTextNodes={linkedTextNodes} matchingOptimization={matchingOptimization}
          resultOptimization={hasMedia ? node.runs?.[activeRunIdx]?.promptOptimization : undefined}
          onChangeConfig={change} onUploadFiles={(files) => void uploadReferences(files)}
          onMoveMediaRef={handleMoveMediaRef} onReorderMediaRef={handleReorderMediaRef}
          onCancelOptimize={() => optimizationRequest.current?.abort()}
          onOptimize={() => void generate(true)}
          onGenerate={() => void generate()}
        />
      )}
    </div>
  );
}
