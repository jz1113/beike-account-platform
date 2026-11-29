import { replacePromptReferenceMentions } from '@shared/domain/prompts/prompt-engine/mentions';
import { inspirationAuthorName, inspirationImageUseOptions, inspirationSourceLabel, inspirationVideoUseOptions, type InspirationUseOptions } from "../../application/inspirationItem";
import { useState, useEffect, useLayoutEffect, useCallback, useMemo, useRef, type CSSProperties } from 'react';
import { createPortal } from 'react-dom';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { downloadMediaOrOpen } from '@client/shared/media/downloadMedia';
import { RotateCcw, Image as ImageIcon, ChevronLeft, ChevronRight, Download, Check } from 'lucide-react';
import { formatDisplayModel } from '@shared/domain/media/drawing';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useScrollLock } from '@client/shared/hooks/useSafeTimeout';
import { videoPlaybackManager } from '@client/shared/media/videoPlaybackManager';
import { confirmAction } from '@client/shared/utils/confirmAction';
import { useAppStore } from '@client/store';
import { useI18n } from '@client/shared/i18n';
import { InspirationPreviewImage, InspirationPromptPanel, InspirationReferences } from "./InspirationPreviewPanels";
import type { Props } from "./InspirationPreviewPanels";

export { MEDIA_FALLBACK_IMG, InspirationReferences } from "./InspirationPreviewPanels";

export default function InspirationModal({ item, allItems, isOpen, onClose, onUsePrompt, onNavigate, initialFocusSelector }: Props) {
  const { locale, t } = useI18n();
  const dismissReferenceRef = useRef<(() => void) | null>(null);
  const registerReferencePreview = useCallback((dismiss: (() => void) | null) => { dismissReferenceRef.current = dismiss; }, []);
  const dialogRef = useModalDialog(isOpen, () => {
    if (dismissReferenceRef.current) dismissReferenceRef.current();
    else onClose();
  }, { initialFocusSelector });
  useScrollLock(isOpen, '[data-hub-scroll]');
  const [isDownloading, setIsDownloading] = useState(false);
  const [downloadSuccess, setDownloadSuccess] = useState(false);
  const [downloadError, setDownloadError] = useState<string>();
  const [applyError, setApplyError] = useState<string>();
  const videoSrc = item?.video || item?.image;
  const [failedVideo, setFailedVideo] = useState<string>();
  const videoRef = useRef<HTMLVideoElement>(null);
  const videoLoadFailed = !!videoSrc && failedVideo === videoSrc;
  const [failedImage, setFailedImage] = useState<string>();
  const [mediaSize, setMediaSize] = useState<{ source: string; ratio: number }>();
  const recordMediaSize = useCallback((source: string, width: number, height: number) => {
    if (!width || !height) return;
    const ratio = width / height;
    setMediaSize(previous => previous?.source === source && previous.ratio === ratio ? previous : { source, ratio });
  }, []);
  const downloadTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const pendingConfirmation = useRef<AbortController | null>(null);

  useLayoutEffect(() => () => pendingConfirmation.current?.abort(), [isOpen]);

  useEffect(() => {
    if (isOpen) return videoPlaybackManager.suspend();
  }, [isOpen]);

  useEffect(() => {
    return () => {
      if (downloadTimerRef.current) clearTimeout(downloadTimerRef.current);
    };
  }, []);

  const currentIndex = item ? allItems.findIndex(i => i.id === item.id) : -1;
  const total = allItems.length;

  const handlePrev = useCallback(() => {
    if (total > 1 && onNavigate && currentIndex >= 0) {
      const prevIdx = (currentIndex - 1 + total) % total;
      onNavigate(allItems[prevIdx]);
    }
  }, [total, onNavigate, currentIndex, allItems]);

  const handleNext = useCallback(() => {
    if (total > 1 && onNavigate && currentIndex >= 0) {
      const nextIdx = (currentIndex + 1) % total;
      onNavigate(allItems[nextIdx]);
    }
  }, [total, onNavigate, currentIndex, allItems]);

  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (!isOpen || !item || e.defaultPrevented || e.isComposing) return;
      const target = e.target;
      if (target instanceof Element && target.closest('input, textarea, select, video, [contenteditable="true"], [data-inspiration-reference-preview], [aria-expanded="true"][aria-controls]')) return;
      if (e.key === 'ArrowLeft') {
        e.preventDefault();
        handlePrev();
      } else if (e.key === 'ArrowRight') {
        e.preventDefault();
        handleNext();
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [isOpen, item, onClose, handlePrev, handleNext]);

  const isVideo = item ? (item.mediaType === 'video' || !!item.video || isVideoMediaUrl(item.image)) : false;

  useEffect(() => {
    const video = videoRef.current;
    if (!isOpen || !video || !videoSrc) return;
    const readSize = () => recordMediaSize(videoSrc, video.videoWidth, video.videoHeight);
    video.addEventListener('loadedmetadata', readSize);
    video.addEventListener('resize', readSize);
    readSize();
    return () => {
      video.removeEventListener('loadedmetadata', readSize);
      video.removeEventListener('resize', readSize);
    };
  }, [isOpen, isVideo, videoSrc, recordMediaSize]);

  const handleApply = async (prompt: string, options: InspirationUseOptions) => {
    const references = [options.referenceImages, options.referenceVideoUrls, options.referenceAudioUrls];
    if (references.some(urls => urls?.some(url => url.startsWith('blob:')))) {
      setApplyError(t('home.temporaryReferences'));
      return;
    }
    setApplyError(undefined);
    const draft = useAppStore.getState();
    const hasDraft = draft.quickPrompt.trim() || draft.quickRefImages.length || draft.quickRefImage
      || draft.quickVideoAudioRefs.length || draft.quickVideoFirstFrame || draft.quickVideoLastFrame
      || draft.quickVideoMultiFrames.length || draft.pendingAttachmentReads;
    if (hasDraft) {
      pendingConfirmation.current?.abort();
      const confirmation = new AbortController();
      pendingConfirmation.current = confirmation;
      const confirmed = await confirmAction({
        title: t('home.replaceDraft'),
        description: t('home.replaceDraftDescription'),
        cancelText: t('home.keepDraft'),
        confirmText: t('home.replace'),
        danger: true,
        signal: confirmation.signal,
      });
      if (pendingConfirmation.current === confirmation) pendingConfirmation.current = null;
      if (!confirmed || !dialogRef.current?.isConnected) return;
    }
    setApplyError(onUsePrompt(prompt, options));
  };

  const handleDownload = async () => {
    if (!item) return;
    const url = item.video || item.image;
    if (!url || isDownloading) return;
    setIsDownloading(true);
    setDownloadError(undefined);
    try {
      const ext = isVideo ? 'mp4' : 'jpg';
      const filename = `${item.title || 'inspiration'}_${Date.now()}.${ext}`;
      await downloadMediaOrOpen(url, filename);
      setDownloadSuccess(true);
      if (downloadTimerRef.current) clearTimeout(downloadTimerRef.current);
      downloadTimerRef.current = setTimeout(() => {
        setDownloadSuccess(false);
      }, 2000);
    } catch (err) {
      setDownloadError(locale === 'zh-CN' && err instanceof Error ? err.message : t('mediaPreview.downloadFailed'));
    } finally {
      setIsDownloading(false);
    }
  };

  const authorName = inspirationAuthorName(item?.author, locale);

  const qualityLabel = useMemo(() => {
    if (isVideo) {
      return item?.quality || '';
    }
    if (item?.quality) {
      const q = String(item.quality).toUpperCase();
      if (q.includes('4K')) return '4K';
      if (q.includes('2K')) return '2K';
      if (q.includes('1K')) return '1K';
      return item.quality;
    }
    const model = String(item?.model || '').toLowerCase();
    if (model.includes('4k')) return '4K';
    if (model.includes('2k')) return '2K';
    return '';
  }, [isVideo, item?.quality, item?.model]);

  const modelLabel = useMemo(() => {
    if (!item) return '';
    return item.model ? formatDisplayModel(item.model) : '';
  }, [item]);

  const durationLabel = useMemo(() => {
    if (!isVideo || !item) return null;
    const dur = item.actualVideoDuration ?? item.videoDuration;
    if (typeof dur === 'number' && dur > 0) return `${dur.toLocaleString(locale, { maximumFractionDigits: 1 })}s`;
    return null;
  }, [isVideo, item, locale]);

  const aspectRatio = item?.aspectRatio || null;
  const metadata = [modelLabel, isVideo ? durationLabel : qualityLabel, aspectRatio].filter(Boolean);
  const [mediaWidth, mediaHeight] = (aspectRatio || '').split(':').map(Number);
  const mediaSource = isVideo ? videoSrc : item?.image;
  const ratio = mediaSize && mediaSize.source === mediaSource
    ? mediaSize.ratio
    : mediaWidth > 0 && mediaHeight > 0 ? mediaWidth / mediaHeight : undefined;
  const fitMedia = Boolean(ratio) && !(isVideo ? videoLoadFailed : failedImage === item?.image);
  const showNavigation = total > 1;
  const mediaLayout = fitMedia ? {
    '--preview-ratio': ratio,
    '--preview-nav-width': showNavigation ? '7rem' : '0px',
  } as CSSProperties : undefined;
  const navigationClass = 'row-start-2 flex size-11 items-center justify-center rounded-full border border-white/20 bg-black/60 text-white shadow-xl backdrop-blur-md transition-colors hover:bg-black/90 cursor-pointer pointer-events-auto sm:row-start-1';

  if (!isOpen || !item || typeof document === 'undefined') return null;
  const prompt = item.referencePrompt?.trim() ? item.referencePrompt : item.prompt;
  const useOptions = isVideo ? inspirationVideoUseOptions(item) : inspirationImageUseOptions(item);
  const canRecreate = Boolean(prompt.trim() || useOptions.referenceImages?.some(url => url.trim()));

  return createPortal(
    <div
      ref={dialogRef}
      role="dialog"
      aria-modal="true"
      aria-label={item.title}
      tabIndex={-1}
      className="fixed inset-0 z-[9999] overflow-y-auto overscroll-contain bg-black/60 flex items-start justify-center px-4 pb-4 pt-16 sm:px-6 lg:px-10 lg:py-12 select-none font-sans animate-fade-in cursor-zoom-out"
      onClick={onClose}
    >
      <div className="relative flex w-full max-w-[1920px] flex-col items-center justify-center gap-4 pointer-events-none lg:my-auto lg:flex-row lg:gap-6 xl:gap-8">
        <div
          className={`grid w-full min-w-0 items-center pointer-events-none ${
            showNavigation ? 'grid-cols-2 gap-x-2 gap-y-5 sm:grid-cols-[auto_minmax(0,1fr)_auto] sm:gap-x-3' : 'grid-cols-1'
          } ${
            fitMedia ? 'sm:max-w-[calc(45dvh*var(--preview-ratio)+var(--preview-nav-width))] lg:max-w-[calc(86dvh*var(--preview-ratio)+var(--preview-nav-width))]' : 'lg:w-auto'
          }`}
          style={mediaLayout}
        >
          {showNavigation && (
            <button
              type="button"
              data-preview-navigation="previous"
              onClick={(e) => {
                e.stopPropagation();
                handlePrev();
              }}
              className={`${navigationClass} col-start-1 justify-self-end`}
              title={t('common.previous')}
            >
              <ChevronLeft className="w-6 h-6 stroke-[2.2]" />
            </button>
          )}

          <div
            className={`relative col-span-full row-start-1 flex w-full min-w-0 items-center justify-center justify-self-center pointer-events-none ${
              showNavigation ? 'sm:col-span-1 sm:col-start-2' : ''
            } ${fitMedia ? 'max-w-[calc(45dvh*var(--preview-ratio))] lg:max-w-[calc(86dvh*var(--preview-ratio))]' : ''}`}
          >
            {isVideo ? (
              <div className={`relative max-w-full ${fitMedia ? 'w-full' : ''}`}>
                <video
                  key={videoSrc}
                  ref={videoRef}
                  src={videoLoadFailed ? undefined : videoSrc}
                  poster={item.poster}
                  controls={!videoLoadFailed}
                  autoPlay
                  loop
                  playsInline
                  preload="metadata"
                  data-context-media-trigger="true"
                  data-context-media-type="video"
                  data-context-media-url={item.video || item.image}
                  data-context-media-alt={item.title}
                  data-context-media-title={item.title}
                  data-context-media-prompt={item.prompt}
                  data-context-media-source="home"
                  data-context-media-built-in={!('publishedKind' in item) ? 'true' : undefined}
                  data-context-media-home-published={'publishedKind' in item ? 'true' : undefined}
                  onError={() => setFailedVideo(videoSrc)}
                  onClick={(e) => e.stopPropagation()}
                  className={`block h-auto max-h-[45dvh] lg:max-h-[86dvh] ${fitMedia ? 'w-full' : 'w-auto'} max-w-full object-contain rounded-3xl shadow-[0_25px_60px_rgba(0,0,0,0.22)] border border-white/60 select-none bg-black cursor-default pointer-events-auto`}
                />
                {videoLoadFailed && (
                  <div className="absolute inset-0 flex items-center justify-center rounded-3xl bg-black/70 pointer-events-auto">
                    <p className="text-sm text-white/90">{t('mediaPreview.videoMissing')}</p>
                  </div>
                )}
              </div>
            ) : (
              <InspirationPreviewImage
                key={item.image}
                item={item}
                fillWidth={fitMedia}
                onMediaSize={recordMediaSize}
                failed={failedImage === item.image}
                onFailed={() => setFailedImage(item.image)}
              />
            )}
          </div>

          {showNavigation && (
            <button
              type="button"
              data-preview-navigation="next"
              onClick={(e) => {
                e.stopPropagation();
                handleNext();
              }}
              className={`${navigationClass} col-start-2 justify-self-start sm:col-start-3`}
              title={t('common.next')}
            >
              <ChevronRight className="w-6 h-6 stroke-[2.2]" />
            </button>
          )}
        </div>

        <div
          className="relative flex w-full shrink-0 flex-col rounded-3xl border border-slate-200/90 bg-white p-5 text-slate-900 shadow-2xl pointer-events-auto sm:p-7 lg:max-h-[min(86dvh,calc(100dvh-6rem))] lg:w-[clamp(340px,30vw,600px)] lg:overflow-y-auto dark:border-white/10 dark:bg-[#1B1B1E] dark:text-[#EDEDED]"
          onClick={(e) => e.stopPropagation()}
        >

          <div className="space-y-4">
            <div className="flex shrink-0 items-center justify-between gap-2 pb-3.5 border-b border-slate-100 dark:border-white/[0.06]">
              <div className="flex items-center gap-2.5 min-w-0">
                <div className="w-8 h-8 rounded-full overflow-hidden bg-white dark:bg-[#26262B] border border-slate-200/80 dark:border-white/10 flex items-center justify-center shadow-xs shrink-0 select-none p-0.5">
                  <img
                    src="/app_logo.png"
                    alt={authorName}
                    draggable={false}
                    data-no-context-menu="true"
                    className="w-full h-full object-contain"
                  />
                </div>
                <span className="text-[14px] font-semibold text-slate-900 dark:text-white truncate max-w-[150px] sm:max-w-[180px]">
                  {authorName}
                </span>
              </div>

              <div className="flex items-center gap-1.5 shrink-0">
                <button
                  type="button"
                  onClick={handleDownload}
                  disabled={isDownloading}
                  className="w-9 h-9 rounded-xl bg-transparent hover:bg-slate-100 dark:hover:bg-white/10 text-slate-700 dark:text-[#C7C7CC] hover:text-slate-900 dark:hover:text-white flex items-center justify-center transition-all cursor-pointer active:scale-95 disabled:opacity-50"
                  title={t(isVideo ? 'mediaPreview.downloadVideo' : 'mediaPreview.downloadImage')}
                >
                  {downloadSuccess ? (
                    <Check className="w-4.5 h-4.5 text-emerald-600 stroke-[2.2]" />
                  ) : (
                    <Download className="w-4.5 h-4.5 stroke-[1.8]" />
                  )}
                </button>
              </div>
            </div>

            {downloadError && <p role="status" className="text-sm text-amber-700 dark:text-amber-300">{downloadError}</p>}

            <div className="shrink-0 text-xs text-slate-400 dark:text-[#8E8E93] font-sans">
              <span>{inspirationSourceLabel(item.date, locale)}</span>
            </div>

            <InspirationPromptPanel itemId={item.id} prompt={item.prompt} isVideo={isVideo} />

            <div className="shrink-0 pt-3 border-t border-slate-100 dark:border-white/[0.06] flex items-center flex-wrap gap-x-2.5 gap-y-1.5 text-[12px] sm:text-[12.5px] text-slate-500 dark:text-[#8E8E93] select-none">
              {!!item.referenceImages?.length &&
                <InspirationReferences key={item.id} images={item.referenceImages} labels={item.referenceLabels} mode={item.videoRefMode} onPreviewChange={registerReferencePreview}/>
              }
              {metadata.length > 0 && <span className="break-words font-normal">
                {!!item.referenceImages?.length && <span className="mr-2.5 text-slate-300 dark:text-white/20">|</span>}
                {metadata.join(' | ')}
              </span>}
            </div>
          </div>

          {applyError && <p role="status" className="mt-4 text-sm text-amber-700 dark:text-amber-300">{applyError}</p>}
          <div className="shrink-0 pt-4 mt-4 border-t border-slate-100 dark:border-white/[0.06] flex items-stretch gap-3 text-center">
            {canRecreate && <button
              type="button"
              onClick={() => void handleApply(prompt, useOptions)}
              className="flex-1 h-11 sm:h-12 rounded-xl sm:rounded-2xl bg-transparent hover:bg-slate-100 dark:hover:bg-white/10 text-slate-800 dark:text-[#EDEDED] font-medium text-[13.5px] sm:text-[14px] flex items-center justify-center gap-2 transition-all active:scale-98 cursor-pointer"
            >
              <RotateCcw className="w-4 h-4 text-slate-700 dark:text-[#E5E5EA] stroke-[2.2]" />
              <span>{t('mediaPreview.recreate')}</span>
            </button>}

            <button
              type="button"
              onClick={() => void handleApply(
                replacePromptReferenceMentions(prompt),
                isVideo
                  ? { ...useOptions, referenceImages: [item.video || item.image], videoRefMode: 'omni', referenceAudioUrls: [], referenceVideoUrls: [item.video || item.image] }
                  : { ...useOptions, referenceImages: [item.image] },
              )}
              className="flex-1 h-11 sm:h-12 rounded-xl sm:rounded-2xl bg-transparent hover:bg-slate-100 dark:hover:bg-white/10 text-slate-800 dark:text-[#EDEDED] font-medium text-[13.5px] sm:text-[14px] flex items-center justify-center gap-2 transition-all active:scale-98 cursor-pointer"
            >
              <ImageIcon className="w-4 h-4 text-slate-700 dark:text-[#E5E5EA] stroke-[2.2]" />
              <span>{t(isVideo ? 'mediaPreview.useMedia' : 'mediaPreview.useImage')}</span>
            </button>
          </div>
        </div>
      </div>
    </div>,
    document.body
  );
}
