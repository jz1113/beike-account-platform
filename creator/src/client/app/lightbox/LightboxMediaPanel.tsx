import { memo, useCallback, useLayoutEffect, useRef, useState, type RefObject, type SyntheticEvent } from 'react';
import { useI18n } from '@client/shared/i18n';
import { ChevronLeft, ChevronRight, Loader2, X } from 'lucide-react';
import { openExternalUrl } from '@client/shared/media/downloadMedia';
import { findLoadedImagePreview } from '@client/shared/media/mediaHelper';
import type { GenerationTask } from '@client/store/appStoreTypes';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { releaseCanvasPlayer } from '@client/features/canvas/components/stage/releaseCanvasMedia';

interface Props {
  previewTask: GenerationTask & { localRecordId?: string };
  isVideo: boolean;
  total: number;
  currentIndex: number;
  showPosition: boolean;
  handlePrev: () => void;
  handleNext: () => void;
  videoRef: RefObject<HTMLVideoElement | null>;
  currentVideoSrc: string;
  videoLoadFailed: boolean;
  isVideoLoading: boolean;
  handleVideoCanPlay: () => void;
  handleVideoDuration: (event: SyntheticEvent<HTMLVideoElement>) => void;
  handleVideoError: () => void;
  setIsVideoLoading: (value: boolean) => void;
}

export const LightboxMediaPanel = memo(function LightboxMediaPanel({
  previewTask, isVideo, total, currentIndex, showPosition, handlePrev, handleNext,
  videoRef, currentVideoSrc, videoLoadFailed, isVideoLoading,
  handleVideoCanPlay, handleVideoDuration, handleVideoError,
  setIsVideoLoading,
}: Props) {
  const { t } = useI18n();
  const setVideoRef = useCallback((el: HTMLVideoElement | null) => {
    videoRef.current = el;
    const cleanup = releaseCanvasPlayer(el);
    return () => {
      videoRef.current = null;
      cleanup?.();
    };
  }, [videoRef]);

  const resultUrl = previewTask.resultUrl;
  if (!resultUrl) return null;

  return (
    <div className="relative flex items-center justify-center flex-1 max-w-full md:max-w-[calc(100%-420px)] w-full h-full min-h-0 md:h-[80vh] gap-3 sm:gap-5 lg:gap-7 min-w-0 pointer-events-none">
      {total > 1 && (
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation();
            handlePrev();
          }}
          className="shrink-0 w-11 h-11 sm:w-12 sm:h-12 rounded-full bg-black/60 hover:bg-black/90 text-white flex items-center justify-center backdrop-blur-md border border-white/20 transition-all cursor-pointer shadow-xl hover:scale-110 active:scale-95 z-20 group pointer-events-auto"
          title={t('resultTools.previous')}
        >
          <ChevronLeft className="w-6 h-6 stroke-[2.2] group-hover:-translate-x-0.5 transition-transform" />
        </button>
      )}

      <div className="relative flex flex-col items-center justify-center h-full max-w-full min-w-0 flex-1 pointer-events-none">
        <div
          className="w-full flex-1 flex items-center justify-center overflow-hidden min-h-0 relative group/view pointer-events-auto [container-type:size]"
          onClick={(e) => {
            e.stopPropagation();
          }}
        >
          {isVideo ? (
            <div className="relative max-h-full max-w-full inline-flex items-center justify-center rounded-2xl overflow-hidden shadow-2xl">
              {!videoLoadFailed && (
                <div className="absolute top-3 left-3 z-30 px-2 py-0.5 rounded bg-black/45 backdrop-blur-xs text-[10px] text-white/90 font-medium select-none pointer-events-none tracking-tight shadow-2xs">
                  {t('assets.aiGenerated')}
                </div>
              )}

              {isVideoLoading && !videoLoadFailed && (
                <div className="absolute inset-0 flex items-center justify-center z-10 pointer-events-none">
                  <Loader2 className="w-8 h-8 text-white/50 animate-spin" />
                </div>
              )}

              {videoLoadFailed ? (
                <div
                  className="p-6 rounded-2xl bg-black/80 border border-white/10 text-center flex flex-col items-center gap-3 z-10 select-none"
                  onClick={(e) => e.stopPropagation()}
                >
                  <p className="text-sm text-slate-300">{t('resultTools.videoLimited')}</p>
                  <button
                    type="button"
                    onClick={() => void openExternalUrl(resultUrl!)}
                    className="px-4 py-1.5 rounded-xl bg-white/10 hover:bg-white/20 text-white text-xs font-medium transition-colors cursor-pointer dark:bg-[#18191c]/95"
                  >
                    {t('resultTools.openVideo')}
                  </button>
                </div>
              ) : (
                <video
                  key={currentVideoSrc}
                  ref={setVideoRef}
                  src={currentVideoSrc}
                  controls
                  autoPlay
                  loop
                  playsInline
                  preload="auto"
                  data-context-media-trigger="true"
                  data-context-media-type="video"
                  data-context-media-url={resultUrl}
                  data-context-media-alt={previewTask.title || previewTask.prompt}
                  data-context-media-title={previewTask.title}
                  data-context-media-prompt={previewTask.prompt}
                  data-context-media-id={previewTask.dbId}
                  data-context-media-local-id={previewTask.dbId ? undefined : previewTask.id}
                  data-context-media-local-record-id={previewTask.localRecordId}
                  data-context-media-source="lightbox"
                  onCanPlay={handleVideoCanPlay}
                  onLoadedMetadata={handleVideoDuration}
                  onDurationChange={handleVideoDuration}
                  onLoadedData={() => setIsVideoLoading(false)}
                  onError={handleVideoError}
                  className={`max-h-[100cqh] max-w-full object-contain transition-all duration-300 pointer-events-auto bg-black ${
                    isVideoLoading ? 'opacity-0 scale-98' : 'opacity-100 scale-100'
                  }`}
                  onClick={(e) => e.stopPropagation()}
                />
              )}
            </div>
          ) : (
            <LightboxImage
              key={resultUrl}
              resultUrl={resultUrl}
              alt={previewTask.prompt}
              taskId={previewTask.dbId}
              localId={previewTask.dbId ? undefined : previewTask.id}
              localRecordId={previewTask.localRecordId}
              prompt={previewTask.prompt}
              title={previewTask.title}
            />
          )}
        </div>

        {showPosition && total > 1 && currentIndex >= 0 && (
          <div className="mt-3 shrink-0 flex items-center justify-center select-none pointer-events-none">
            <div className="flex items-center justify-center px-3 py-1 rounded-full bg-black/65 backdrop-blur-md text-white text-xs font-mono font-medium shadow-lg border border-white/15">
              <span className="tabular-nums">
                {currentIndex + 1} / {total}
              </span>
            </div>
          </div>
        )}
      </div>

      {total > 1 && (
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation();
            handleNext();
          }}
          className="shrink-0 w-10 h-10 sm:w-11 sm:h-11 rounded-full bg-black/60 hover:bg-black/90 text-white flex items-center justify-center backdrop-blur-md border border-white/20 transition-all cursor-pointer shadow-xl hover:scale-110 active:scale-95 z-20 group pointer-events-auto"
          title={t('resultTools.next')}
        >
          <ChevronRight className="w-6 h-6 stroke-[2.2] group-hover:translate-x-0.5 transition-transform" />
        </button>
      )}
    </div>

  );
});

/** Reuse the actual decoded feed image, including its direct/proxy fallback URL. */
function resolveLightboxImageSources(resultUrl: string) {
  const fullSource = proxyMediaUrl(resultUrl, { width: 1920 });
  const fallbackSources = [...new Set([fullSource, resultUrl])];
  const loaded = findLoadedImagePreview(proxyMediaUrl(resultUrl));
  if (!loaded) return { sources: fallbackSources, preview: null };

  const { src, isThumbnail, width, height } = loaded;
  return {
    // Direct originals are already in the browser cache; avoid fetching them again via the server.
    sources: isThumbnail ? fallbackSources : [src, ...fallbackSources.filter((source) => source !== src)],
    preview: { src, width, height },
  };
}

/** Match the preview's source fallbacks and reuse its decoded image when available. */
export function useLightboxEditImage(resultUrl: string) {
  const [sources] = useState(() => {
    const { sources, preview } = resolveLightboxImageSources(resultUrl);
    return [...new Set(preview ? [preview.src, ...sources] : sources)];
  });
  const [index, setIndex] = useState(0);
  const [size, setSize] = useState<{ width: number; height: number }>();
  const src = sources[index];
  return {
    src,
    size,
    imageProps: {
      src,
      referrerPolicy: 'no-referrer' as const,
      draggable: false,
      onLoad(event: SyntheticEvent<HTMLImageElement>) {
        const { naturalWidth: width, naturalHeight: height } = event.currentTarget;
        setSize({ width, height });
      },
      onError() {
        setSize(undefined);
        setIndex(index + 1);
      },
    },
  };
}

/** Mounted with a URL key so task metadata updates cannot hide an already loaded image. */
function LightboxImage({
  resultUrl,
  alt,
  taskId,
  localId,
  localRecordId,
  prompt,
  title,
}: {
  resultUrl: string;
  alt: string;
  taskId?: string;
  localId?: string;
  localRecordId?: string;
  prompt?: string;
  title?: string;
}) {
  const { t } = useI18n();
  const [{ sources, preview }] = useState(() => resolveLightboxImageSources(resultUrl));
  const [sourceIndex, setSourceIndex] = useState(0);
  const [loaded, setLoaded] = useState(false);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [enlarged, setEnlarged] = useState<ImageSnapshot | null>(null);
  const imageRef = useRef<HTMLImageElement | null>(null);
  const handleImageRef = useCallback((image: HTMLImageElement | null) => {
    imageRef.current = image;
    if (image?.complete && image.naturalWidth > 0) setLoaded(true);
  }, []);
  const imageClass = 'col-start-1 row-start-1 max-h-[100cqh] max-w-full object-contain select-none';

  return (
    <div className={`relative max-h-full max-w-full inline-grid place-items-center rounded-2xl overflow-hidden shadow-2xl ${preview || loaded ? '' : 'min-h-48 min-w-48'}`}>
      <button
        type="button"
        aria-label={t('mediaPreview.viewLarge')}
        aria-haspopup="dialog"
        disabled={!loaded && !preview}
        className="grid max-h-full max-w-full place-items-center rounded-[inherit] enabled:cursor-zoom-in focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-white"
        onClick={() => {
          const image = imageRef.current;
          setEnlarged(image?.complete && image.naturalWidth > 0
            ? { src: sources[sourceIndex], width: image.naturalWidth, height: image.naturalHeight }
            : preview);
        }}
        data-context-media-trigger="true"
        data-context-media-type="image"
        data-context-media-url={resultUrl}
        data-context-media-alt={alt || title}
        data-context-media-title={title}
        data-context-media-prompt={prompt}
        data-context-media-id={taskId}
        data-context-media-local-id={localId}
        data-context-media-local-record-id={localRecordId}
        data-context-media-source="lightbox"
      >
        {preview && !loaded && (
          <img src={preview.src} width={preview.width} height={preview.height} alt="" aria-hidden="true" className={imageClass} decoding="async" referrerPolicy="no-referrer" />
        )}
        <img
          key={`${sources[sourceIndex]}:${attempt}`}
          src={sources[sourceIndex]}
          alt={alt || title}
          loading="eager"
          fetchPriority="high"
          decoding="async"
          referrerPolicy="no-referrer"
          ref={handleImageRef}
          onLoad={() => setLoaded(true)}
          onError={() => {
            if (sourceIndex + 1 < sources.length) setSourceIndex(sourceIndex + 1);
            else setFailed(true);
          }}
          className={`${imageClass} ${loaded ? 'opacity-100' : 'opacity-0'} transition-opacity duration-150`}
        />
      </button>
      <div className="absolute top-3 left-3 z-30 px-2 py-0.5 rounded bg-black/45 backdrop-blur-xs text-[10px] text-white/90 font-medium select-none pointer-events-none tracking-tight shadow-2xs">
        {t('assets.aiGenerated')}
      </div>
      {!loaded && !failed && (
        <div role="status" aria-label={t('resultTools.loadingFull')} className="absolute inset-0 flex items-center justify-center pointer-events-none">
          <Loader2 className="w-8 h-8 text-white/50 animate-spin" />
        </div>
      )}
      {failed && !loaded && (
        <div role="status" className="absolute bottom-3 inset-x-0 text-center text-xs text-white/80">
          {t(preview ? 'resultTools.fullFailed' : 'resultTools.imageFailed')}
          <button type="button" className="ml-2 underline cursor-pointer" onClick={() => {
            setFailed(false);
            setSourceIndex(0);
            setAttempt((value) => value + 1);
          }}>{t('common.retry')}</button>
        </div>
      )}
      {enlarged && <EnlargedImageDialog preview={enlarged} resultUrl={resultUrl} alt={alt || title || ''} onClose={() => setEnlarged(null)} />}
    </div>
  );
}

type ImageSnapshot = { src: string; width: number; height: number };

function EnlargedImageDialog({ preview, resultUrl, alt, onClose }: {
  preview: ImageSnapshot;
  resultUrl: string;
  alt: string;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const dialogRef = useRef<HTMLDialogElement>(null);
  // Keep the decoded detail image visible while the unscaled original loads.
  const [sources] = useState(() => {
    const originals = [...new Set([proxyMediaUrl(resultUrl), resultUrl])];
    const alreadyOriginal = originals.some(src => src === preview.src ||
      (src.startsWith('/') && window.location.origin + src === preview.src));
    return alreadyOriginal ? [] : originals;
  });
  const [sourceIndex, setSourceIndex] = useState(0);
  const [originalSize, setOriginalSize] = useState<{ width: number; height: number } | null>(null);
  const size = originalSize || preview;

  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);

  return (
    <dialog ref={dialogRef} aria-label={t('mediaPreview.viewLarge')} data-no-context-menu
      onCancel={event => { event.preventDefault(); onClose(); }}
      onKeyDown={event => event.stopPropagation()}
      onClick={event => { event.stopPropagation(); onClose(); }}
      className="fixed inset-0 m-0 h-dvh w-full max-h-none max-w-none cursor-zoom-out grid-rows-[auto_minmax(0,1fr)] gap-2 overflow-hidden border-0 bg-transparent p-3 text-white backdrop:bg-black/85 open:grid sm:px-5">
      <button type="button" aria-label={t('mediaPreview.close')}
        className="grid size-11 cursor-pointer place-items-center justify-self-end rounded-full border border-white/15 bg-neutral-900 text-white transition-colors hover:bg-neutral-700 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-white">
        <X aria-hidden="true" size={21} />
      </button>
      <div className="grid min-h-0 min-w-0 place-items-center [container-type:size]">
        <div className="relative overflow-hidden rounded-xl sm:rounded-2xl"
          style={{ width: `min(100cqw, ${100 * size.width / size.height}cqh)` }}>
          {!originalSize && <img src={preview.src} alt={alt} width={preview.width} height={preview.height}
            draggable={false} referrerPolicy="no-referrer" className="block h-auto w-full" />}
          {sources[sourceIndex] && <img src={sources[sourceIndex]} alt={originalSize ? alt : ''} aria-hidden={!originalSize}
            draggable={false} referrerPolicy="no-referrer"
            className={originalSize ? 'block h-auto w-full' : 'pointer-events-none absolute inset-0 w-full opacity-0'}
            onLoad={({ currentTarget }) => setOriginalSize({ width: currentTarget.naturalWidth, height: currentTarget.naturalHeight })}
            onError={() => { setOriginalSize(null); setSourceIndex(index => index + 1); }}
          />}
          <span className="pointer-events-none absolute left-3 top-3 rounded bg-black/45 px-2 py-0.5 text-[10px] font-medium text-white/90">
            {t('assets.aiGenerated')}
          </span>
        </div>
      </div>
    </dialog>
  );
}
