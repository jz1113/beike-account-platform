import { useI18n } from '@client/shared/i18n';
import { extractTaskReferenceImages, resolveTaskPreviewQueue } from './smartEditTypes';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { downloadMediaOrOpen } from '@client/shared/media/downloadMedia';
import { videoPlaybackManager } from '@client/shared/media/videoPlaybackManager';
import { lazy, Suspense, useState, useEffect, useMemo, useRef, useCallback } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { useAppStore } from '@client/store';
import { TOAST_DURATION_MS, useToast } from '@client/shared/hooks/useToast';
import { useSafeTimeout } from '@client/shared/hooks/useSafeTimeout';
import { LightboxInfoPanel } from './LightboxInfoPanel';
import { X } from 'lucide-react';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { LightboxMediaPanel } from './LightboxMediaPanel';
import { useGenerateTaskActions } from '@client/features/generate/hooks/useGenerateTaskActions';
import { isGenerationVideoTask } from '@client/shared/media/generationAttempt';
import { replacePromptReferenceMentions } from '@shared/domain/prompts/prompt-engine/mentions';
import { useLightboxEditActions } from "./useLightboxEditActions";
import { LightboxToolPanel } from "./LightboxToolPanel";
import { openProjectDelivery } from '@client/shared/workspace/projectDeliveryBus';


// 仅在点击对应修图工具时按需加载子模态窗，加速放大预览首屏打开
const MultiAngleModal = lazy(async () => ({ default: (await import('./LightboxMultiAngleModal')).MultiAngleModal }));
const SmartEditModal = lazy(async () => ({ default: (await import('./SmartEditModal')).SmartEditModal }));
const OutpaintModal = lazy(async () => ({ default: (await import('./OutpaintModal')).OutpaintModal }));

function ImageLightboxModal() {
  const { t, locale } = useI18n();
  const {
    previewTask,
    previewQueue,
    setPreviewTask,
    generationTasks,
    sessions,
    currentView,
    setCurrentView,
    setQuickPrompt,
    setQuickRefImage,
    setQuickGenMode,
    quickRefImage,
  } = useAppStore(
    useShallow((s) => ({
      previewTask: s.previewTask,
      previewQueue: s.previewQueue,
      setPreviewTask: s.setPreviewTask,
      generationTasks: s.generationTasks,
      sessions: s.sessions,
      currentView: s.currentView,
      setCurrentView: s.setCurrentView,
      setQuickPrompt: s.setQuickPrompt,
      setQuickRefImage: s.setQuickRefImage,
      setQuickGenMode: s.setQuickGenMode,
      quickRefImage: s.quickRefImage,
    })),
  );

  const hasPreviewTask = Boolean(previewTask);
  useEffect(() => hasPreviewTask ? videoPlaybackManager.suspend() : undefined, [hasPreviewTask]);

  const [isDownloading, setIsDownloading] = useState(false);
  const [downloadSuccess, setDownloadSuccess] = useState(false);
  const [isPromptExpanded, setIsPromptExpanded] = useState(false);

  const videoRef = useRef<HTMLVideoElement>(null);
  const { show: showToast } = useToast();
  const { setSafeTimeout } = useSafeTimeout();
  const { handleReuseTask, handleRegenerateTask } = useGenerateTaskActions(showToast);

  const isVideo = Boolean(previewTask && isGenerationVideoTask(previewTask));
  const {
    isMultiAngleOpen, setIsMultiAngleOpen,
    isSmartEditOpen, setIsSmartEditOpen,
    isOutpaintOpen, setIsOutpaintOpen,
    handleToolAction, handleSubmitNovelView, handleSubmitSmartEdit, handleSubmitOutpaint,
  } = useLightboxEditActions(previewTask, isVideo, showToast);

  const isGenerateView = currentView === 'generate';
  const isHistoryView = currentView === 'assets';

  useEffect(() => {
    setIsPromptExpanded(false);
  }, [previewTask?.id, previewTask?.resultUrl]);

  // 计算视频播放源（优先走带 Range/防盗链代理的 proxyMediaUrl，避免跨域阻断与防盗链拦截）
  const initialVideoSrc = useMemo(() => {
    if (!previewTask?.resultUrl) return '';
    const raw = previewTask.resultUrl;
    if (raw.startsWith('data:') || raw.startsWith('blob:') || raw.startsWith('/')) {
      return raw;
    }
    return proxyMediaUrl(raw, { asVideo: true });
  }, [previewTask?.resultUrl]);

  const [currentVideoSrc, setCurrentVideoSrc] = useState(initialVideoSrc);
  const [videoMetadata, setVideoMetadata] = useState<{ resultUrl: string; duration: number } | null>(null);
  const actualVideoDuration = videoMetadata?.resultUrl === previewTask?.resultUrl
    ? videoMetadata?.duration : undefined;
  const handleVideoDuration = (event: React.SyntheticEvent<HTMLVideoElement>) => {
    const duration = event.currentTarget.duration;
    if (previewTask?.resultUrl && Number.isFinite(duration) && duration > 0) {
      setVideoMetadata({ resultUrl: previewTask.resultUrl, duration });
    }
  };
  const [videoLoadFailed, setVideoLoadFailed] = useState(false);
  const [isVideoLoading, setIsVideoLoading] = useState(true);

  useEffect(() => {
    setCurrentVideoSrc(initialVideoSrc);
    setVideoLoadFailed(false);
    setIsVideoLoading(true);
  }, [initialVideoSrc]);

  // 视频加载异常时自动在 proxyMediaUrl 与原 URL 之间故障转移
  const handleVideoError = useCallback(() => {
    const raw = previewTask?.resultUrl;
    if (!raw) return;
    if (currentVideoSrc !== raw) {
      setCurrentVideoSrc(raw);
    } else {
      setVideoLoadFailed(true);
      setIsVideoLoading(false);
    }
  }, [previewTask?.resultUrl, currentVideoSrc]);

  // 浏览器可能阻止有声自动播放，失败时以静音重试。
  const handleVideoCanPlay = useCallback(() => {
    setIsVideoLoading(false);
    setVideoLoadFailed(false);
    if (videoRef.current) {
      const playPromise = videoRef.current.play();
      if (playPromise !== undefined) {
        playPromise.catch(() => {
          if (videoRef.current) {
            videoRef.current.muted = true;
            void videoRef.current.play().catch(() => {});
          }
        });
      }
    }
  }, []);



  const livePreviewQueue = useMemo(() => resolveTaskPreviewQueue(
    previewTask, previewQueue, generationTasks, sessions,
  ), [previewTask, previewQueue, generationTasks, sessions]);
  const successTasks = useMemo(() => livePreviewQueue.filter(
    (task) => task.resultUrl && (task.status === 'SUCCESS' || !task.status),
  ), [livePreviewQueue]);

  // 从同批次或会话补齐参考素材，防止翻到缺少引用字段的任务时丢失素材。
  const batchReferenceImages = useMemo(() => {
    if (!previewTask) return [];
    const list: string[] = [];
    const pushIfValid = (val: unknown) => {
      if (typeof val === 'string' && val.trim().length > 0) {
        list.push(val.trim());
      } else if (Array.isArray(val)) {
        val.forEach(pushIfValid);
      }
    };

    const extractFromTask = (task: unknown) => {
      extractTaskReferenceImages(task).forEach(pushIfValid);
    };

    extractFromTask(previewTask);

    if (successTasks && successTasks.length > 0) {
      successTasks.forEach(extractFromTask);
    }

    if (previewQueue && previewQueue.length > 0) {
      previewQueue.forEach(extractFromTask);
    }

    if (previewTask.batchId || previewTask.sessionId) {
      generationTasks.forEach((t) => {
        if (
          (previewTask.batchId && t.batchId === previewTask.batchId) ||
          (previewTask.sessionId && t.sessionId === previewTask.sessionId && t.prompt === previewTask.prompt)
        ) {
          extractFromTask(t);
        }
      });
    }

    return Array.from(new Set(list)).filter(
      (url) => Boolean(url) && url !== previewTask.resultUrl
    );
  }, [previewTask, successTasks, previewQueue, generationTasks]);

  const currentIndex = previewTask
    ? successTasks.findIndex(
        (t) =>
          t.id === previewTask.id ||
          (previewTask.taskId && t.taskId === previewTask.taskId) ||
          (t.resultUrl && t.resultUrl === previewTask.resultUrl),
      )
    : -1;
  const total = successTasks.length;

  const handlePrev = () => {
    if (total > 1 && currentIndex >= 0) {
      const prevIdx = (currentIndex - 1 + total) % total;
      setPreviewTask(successTasks[prevIdx], livePreviewQueue);
    }
  };

  const handleNext = () => {
    if (total > 1 && currentIndex >= 0) {
      const nextIdx = (currentIndex + 1) % total;
      setPreviewTask(successTasks[nextIdx], livePreviewQueue);
    }
  };

  const editing = isMultiAngleOpen || isSmartEditOpen || isOutpaintOpen;
  const dialogRef = useModalDialog(hasPreviewTask, () => {
    if (isMultiAngleOpen) setIsMultiAngleOpen(false);
    else if (isSmartEditOpen) setIsSmartEditOpen(false);
    else if (isOutpaintOpen) setIsOutpaintOpen(false);
    else setPreviewTask(null);
  }, { initialFocusSelector: '[data-close-media-preview]' });

  const handleDownload = async () => {
    if (!previewTask?.resultUrl || isDownloading) return;
    try {
      setIsDownloading(true);
      const ext = isVideo ? 'mp4' : 'png';
      const safeTitle = (previewTask.title || previewTask.prompt || 'beikeyuntu')
        .slice(0, 24)
        .replace(/[\\/:*?"<>|]/g, '_');
      const filename = `${safeTitle}_${Date.now()}.${ext}`;
      await downloadMediaOrOpen(previewTask.resultUrl, filename);
      setDownloadSuccess(true);
      setSafeTimeout(() => {
        setDownloadSuccess(false);
      }, TOAST_DURATION_MS);
    } catch (err) {
      console.error('下载素材异常:', err);
      showToast(locale === 'zh-CN' && err instanceof Error ? err.message : t('mediaPreview.downloadFailed'));
    } finally {
      setIsDownloading(false);
    }
  };



  const handleUsePromptOnly = useCallback(() => {
    if (!previewTask?.prompt) return;
    useAppStore.getState().invalidatePromptAttachments();
    useAppStore.setState({ quickVideoRefMode: 'omni', quickVideoFirstFrame: null,
      quickVideoLastFrame: null, quickVideoMultiFrames: [] });
    setQuickPrompt(replacePromptReferenceMentions(previewTask.prompt));
    setQuickGenMode(isVideo ? 'video' : 'image');
    setQuickRefImage(null);
    setCurrentView('generate');
    setPreviewTask(null);
    showToast(t('mediaPreview.promptLoaded'));
  }, [previewTask?.prompt, isVideo, setQuickPrompt, setQuickGenMode, setQuickRefImage, setCurrentView, setPreviewTask, showToast, t]);

  const handleUseAsReference = useCallback(() => {
    if (!previewTask?.resultUrl) return;
    useAppStore.getState().invalidatePromptAttachments();
    useAppStore.setState({ quickVideoRefMode: 'omni', quickVideoFirstFrame: null,
      quickVideoLastFrame: null, quickVideoMultiFrames: [] });
    setQuickPrompt(replacePromptReferenceMentions(previewTask.prompt || useAppStore.getState().quickPrompt,
      isVideo ? '@视频1' : '@图片1'));
    setQuickGenMode(isVideo ? 'video' : 'image');
    setQuickRefImage(previewTask.resultUrl);
    setCurrentView('generate');
    setPreviewTask(null);
    showToast(t('mediaPreview.referenceAdded'));
  }, [previewTask?.resultUrl, previewTask?.prompt, isVideo, setQuickPrompt, setQuickGenMode, setQuickRefImage, setCurrentView, setPreviewTask, showToast, t]);


  const handleReEdit = useCallback(() => {
    if (!previewTask) return;
    handleReuseTask(previewTask);
    setCurrentView('generate');
    setPreviewTask(null);
    showToast(t('mediaPreview.loadedForEdit'));
  }, [previewTask, handleReuseTask, setCurrentView, setPreviewTask, showToast, t]);

  const handleRegenerate = useCallback(async () => {
    if (!previewTask) return;
    if (!await handleRegenerateTask(previewTask)) return;
    setCurrentView('generate');
    setPreviewTask(null);
    showToast(t('mediaPreview.regenerationQueued'));
  }, [previewTask, handleRegenerateTask, setCurrentView, setPreviewTask, showToast, t]);

  if (!previewTask || !previewTask.resultUrl) return null;

  const createdDate = new Date(previewTask.createdAt || Date.now());
  const date = createdDate.toLocaleDateString(locale, { year: 'numeric', month: '2-digit', day: '2-digit' });
  const dateStr = locale === 'zh-CN' ? date.replace(/\//g, '-') : date;

  return (
    <div
      ref={dialogRef}
      role="dialog"
      aria-modal="true"
      aria-label={t(isVideo ? 'mediaPreview.videoDialog' : 'mediaPreview.imageDialog')}
      tabIndex={-1}
      onKeyDown={(event) => {
        if (editing || event.defaultPrevented || (event.target as HTMLElement).closest('input,textarea,video,[contenteditable=true]')) return;
        if (total > 1 && (event.key === 'ArrowLeft' || event.key === 'ArrowRight')) {
          event.preventDefault();
          if (event.key === 'ArrowLeft') handlePrev(); else handleNext();
        }
      }}
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/65 px-2 pt-12 pb-2 md:p-4 animate-fade-in select-none"
      onClick={() => setPreviewTask(null)}
    >
      {!editing && !isHistoryView && <button type="button" data-close-media-preview aria-label={t('mediaPreview.close')}
        onClick={(event) => { event.stopPropagation(); setPreviewTask(null); }}
        className="absolute right-2 top-2 z-20 flex h-9 w-9 items-center justify-center rounded-full bg-black/70 text-white hover:bg-black">
        <X size={18} />
      </button>}
      <div inert={editing}
        className="w-full max-w-7xl h-full md:h-auto md:max-h-[88vh] grid grid-cols-[minmax(0,1fr)] grid-rows-[minmax(0,1fr)_auto] md:flex md:flex-row items-center justify-center gap-2 md:gap-6 relative pointer-events-none"
      >
        <LightboxMediaPanel
          previewTask={previewTask}
          isVideo={isVideo}
          total={total}
          currentIndex={currentIndex}
          showPosition={!isHistoryView}
          handlePrev={handlePrev}
          handleNext={handleNext}
          videoRef={videoRef}
          currentVideoSrc={currentVideoSrc}
          videoLoadFailed={videoLoadFailed}
          isVideoLoading={isVideoLoading}
          handleVideoCanPlay={handleVideoCanPlay}
          handleVideoDuration={handleVideoDuration}
          handleVideoError={handleVideoError}
          setIsVideoLoading={setIsVideoLoading}
        />

        <div
          className="w-full md:w-[360px] lg:w-[380px] xl:w-[400px] max-h-[50vh] md:max-h-[88vh] flex flex-col gap-3 shrink-0 overflow-y-auto scrollbar-thin scrollbar-thumb-slate-200/90 pr-1 select-none pointer-events-auto"
          onClick={(e) => e.stopPropagation()}
        >
          <LightboxInfoPanel
            previewTask={previewTask}
            isVideo={isVideo}
            actualVideoDuration={actualVideoDuration}
            dateStr={dateStr}
            isDownloading={isDownloading}
            downloadSuccess={downloadSuccess}
            handleDownload={handleDownload}
            isPromptExpanded={isPromptExpanded}
            setIsPromptExpanded={setIsPromptExpanded}
            onUsePromptOnly={handleUsePromptOnly}
            onUseAsReference={handleUseAsReference}
            fallbackReferenceImages={batchReferenceImages}
          />

          {isGenerateView && (
            <LightboxToolPanel
              previewTask={previewTask}
              isVideo={isVideo}
              isCurrentRefImage={quickRefImage === previewTask.resultUrl}
              onUseAsReference={handleUseAsReference}
              onReEdit={handleReEdit}
              onRegenerate={handleRegenerate}
              onDeliverToProject={previewTask.resultUrl ? () => {
                const url = previewTask.resultUrl;
                if (!url) return;
                openProjectDelivery({
                  mediaUrls: [url],
                  defaultBodyText: previewTask.prompt,
                  suggestedProject: isVideo ? 'jd_video' : 'jd_graphic',
                });
              } : undefined}
              onToolAction={handleToolAction}
            />
          )}
        </div>
      </div>

      {isGenerateView && !isVideo && (isMultiAngleOpen || isSmartEditOpen || isOutpaintOpen) && (
        <Suspense fallback={null}>
          {isMultiAngleOpen && <MultiAngleModal
            key={previewTask.resultUrl}
            onClose={() => setIsMultiAngleOpen(false)}
            imageUrl={previewTask.resultUrl}
            originalPrompt={previewTask.prompt}
            onSubmitNovelView={handleSubmitNovelView}
          />}

          {isSmartEditOpen && <SmartEditModal
            key={previewTask.resultUrl}
            onClose={() => setIsSmartEditOpen(false)}
            imageUrl={previewTask.resultUrl}
            onSubmitSmartEdit={handleSubmitSmartEdit}
          />}

          {isOutpaintOpen && <OutpaintModal
            key={previewTask.resultUrl}
            onClose={() => setIsOutpaintOpen(false)}
            imageUrl={previewTask.resultUrl}
            onSubmitOutpaint={handleSubmitOutpaint}
          />}
        </Suspense>
      )}
    </div>
  );
}

export default ImageLightboxModal;
