import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { localizeImageEditTitle, useI18n } from '@client/shared/i18n';
import { Check, FileText, ImageOff, Loader2, Music, RotateCw } from 'lucide-react';
import { getAssetMediaKind, type MergedAssetTask } from '../../model/agentAssetFilter';
import { mediaThumbnailUrl, proxyMediaUrl } from '@client/shared/api/apiClient';
import LazyVideoCover from '@client/shared/media/widgets/LazyVideoCover';
import { formatAssetVideoDuration } from '@client/shared/utils/assetTaskData';

type Task = MergedAssetTask;

interface Props {
  task: Task;
  isSelected: boolean;
  isBatchMode?: boolean;
  onToggleSelect: (id: string, event: Pick<React.MouseEvent, 'stopPropagation'>) => void;
  onClick: (task: Task) => void;
  onUnavailableImage?: (id: string, resultUrl: string, localRecordId?: string) => void;
}

function DocumentAssetCardCover({
  task,
  className = '',
}: {
  task: { prompt?: string; title?: string; referenceImages?: string[] };
  className?: string;
}) {
  const { t } = useI18n();
  const isPpt = /ppt|演示|幻灯片/i.test(task.prompt || '');
  const isWord = /word|企划|策划|专案/i.test(task.prompt || '');
  const badgeLabel = isPpt ? 'PPT' : isWord ? 'DOC' : 'MD';
  const badgeBg = isPpt
    ? 'bg-amber-500 text-white'
    : isWord
    ? 'bg-indigo-600 text-white'
    : 'bg-sky-600 text-white';
  const typeLabel = t(isPpt ? 'assets.picker.history.outline' : isWord ? 'assets.picker.history.proposal' : 'assets.picker.history.document');
  const docTitle = (task.title || task.prompt || t('assets.picker.history.deliverable')).replace(/[\\/:*?"<>|]/g, '').slice(0, 30);

  return (
    <div
      className={`relative flex h-full w-full flex-col justify-between p-3 select-none overflow-hidden ${
        isPpt
          ? 'bg-gradient-to-br from-amber-50/90 via-orange-50/40 to-white dark:from-[#26201a] dark:via-[#1f1c18] dark:to-[#18181b]'
          : isWord
          ? 'bg-gradient-to-br from-indigo-50/90 via-blue-50/40 to-white dark:from-[#1d202b] dark:via-[#191b24] dark:to-[#16171c]'
          : 'bg-gradient-to-br from-sky-50/90 via-slate-50/50 to-white dark:from-[#1b222a] dark:via-[#181b21] dark:to-[#15161a]'
      } ${className}`}
    >
      {/* 顶部标签 */}
      <div className="flex items-center justify-between gap-1 z-10">
        <span
          className={`inline-flex items-center px-1.5 py-0.5 rounded text-[10px] font-bold font-mono tracking-wide ${badgeBg}`}
        >
          {badgeLabel}
        </span>
        <span className="text-[10px] font-medium text-slate-400 dark:text-slate-400">{typeLabel}</span>
      </div>

      {/* 中部文档骨架微缩视觉 */}
      <div className="my-auto space-y-1.5 z-10">
        <p className="text-[11px] font-bold text-slate-800 line-clamp-2 leading-snug dark:text-slate-100">
          {docTitle}
        </p>
        <div className="space-y-1 pt-1 opacity-60">
          <div className="h-1.5 w-4/5 rounded-full bg-slate-200 dark:bg-white/10" />
          <div className="h-1.5 w-full rounded-full bg-slate-200 dark:bg-white/10" />
          <div className="h-1.5 w-2/3 rounded-full bg-slate-200 dark:bg-white/10" />
        </div>
      </div>

      {/* 底部微提示 */}
      <div className="flex items-center justify-between pt-1 border-t border-black/[0.04] dark:border-white/[0.06] text-[9.5px] text-slate-400 z-10">
        <span>{t('assets.picker.history.deliverable')}</span>
        <span className="group-hover:text-indigo-500 dark:group-hover:text-indigo-400 font-medium transition-colors">{t('assets.picker.history.openOnline')}</span>
      </div>

      {/* 浅水印背景图标 */}
      <div className="absolute -right-2 -bottom-2 text-black/[0.03] dark:text-white/[0.04] pointer-events-none transform rotate-12 scale-150">
        <FileText className="w-16 h-16" />
      </div>
    </div>
  );
}

export function MaterialAssetCard({
  task,
  isSelected,
  isBatchMode = false,
  onToggleSelect,
  onClick,
  onUnavailableImage,
}: Props) {
  const { t } = useI18n();
  const kind = getAssetMediaKind(task);
  const isDoc = kind === 'document';
  const isVideo = kind === 'video';
  const { dbId, resultUrl, localRecordId, status } = task;
  const handleImageUnavailable = useCallback(() => {
    if (kind === 'image' && status === 'SUCCESS' && dbId && resultUrl && /^https?:\/\//i.test(resultUrl)) {
      onUnavailableImage?.(dbId, resultUrl, localRecordId);
    }
  }, [kind, status, dbId, resultUrl, localRecordId, onUnavailableImage]);
  const [videoMetadata, setVideoMetadata] = useState<{ url: string; seconds: number }>();
  const durationBadge = isVideo ? formatAssetVideoDuration(task, videoMetadata?.url === task.resultUrl ? videoMetadata?.seconds : undefined) : null;
  const title =
    localizeImageEditTitle(task, t) ||
    task.prompt ||
    t(isDoc ? 'assets.picker.history.document' : kind === 'audio' ? 'assets.audio' : isVideo ? 'assets.video' : 'assets.image');

  const handleCardClick = (e: React.MouseEvent) => {
    if (isBatchMode) {
      onToggleSelect(task.id, e);
    } else {
      onClick(task);
    }
  };

  const cardRadius = kind === 'image' ? 'rounded-[4px]' : 'rounded-lg';
  const cardAspect = isVideo ? 'aspect-video' : 'aspect-square';

  return (
    <div
      className={`group relative flex flex-col cursor-pointer transition-transform ${
        isSelected ? 'scale-[0.98]' : ''
      }`}
    >
      <div
        className={`relative ${cardAspect} w-full overflow-hidden ${cardRadius} bg-slate-100 dark:bg-[#1E1E20] transition-all ${
          isSelected
            ? 'ring-2 ring-slate-900 dark:ring-white shadow-md'
            : ''
        }`}
      >
        <button
          type="button"
          onClick={(e) => onToggleSelect(task.id, e)}
          aria-pressed={isSelected}
          aria-label={t(isSelected ? 'assets.picker.history.unselect' : 'assets.picker.history.select', { name: title })}
          className={`absolute left-2 top-2 z-20 flex h-5 w-5 items-center justify-center rounded-[5px] transition-all cursor-pointer ${
            isSelected
              ? 'border border-slate-900 bg-slate-900 text-white opacity-100 shadow-xs dark:border-white dark:bg-white dark:text-slate-950'
              : isBatchMode
              ? 'border border-slate-400/80 bg-white/90 text-transparent opacity-100 hover:bg-white dark:border-white/75 dark:bg-black/45 dark:hover:bg-black/65'
              : 'border border-white/80 bg-black/40 text-transparent opacity-0 backdrop-blur-xs group-hover:opacity-100 focus-visible:opacity-100 hover:bg-black/60'
          }`}
        >
          {isSelected && <Check className="h-3.5 w-3.5 stroke-[2.8]" />}
        </button>

        {isDoc ? (
          <DocumentAssetCardCover task={task} />
        ) : task.resultUrl ? (
          <AssetMediaPreview
            src={task.resultUrl}
            mediaType={task.mediaType}
            model={task.model}
            title={title}
            posterUrl={task.coverUrl}
            onUnavailable={handleImageUnavailable}
            videoAutoPlay={false}
            onVideoDuration={isVideo ? seconds => {
              const url = task.resultUrl!;
              setVideoMetadata(previous => previous?.url === url && previous.seconds === seconds ? previous : { url, seconds });
            } : undefined}
          />
        ) : task.status === 'IN_PROGRESS' || task.status === 'PENDING' ? (
          <div className="flex h-full w-full flex-col items-center justify-center gap-1.5 p-3 text-slate-400 bg-slate-100 dark:bg-white/[0.04]">
            <Loader2 className="h-5 w-5 text-indigo-500 animate-spin" />
            <span className="text-[11px] text-slate-600 dark:text-slate-300 font-medium">{t('generate.generating')}</span>
          </div>
        ) : kind === 'image' ? (
          <ImagePreviewMessage message={t('assets.picker.history.missingImage')} />
        ) : (
          <div className="flex h-full w-full items-center justify-center text-slate-300 dark:text-white/25">
            <svg className="h-6 w-6" viewBox="0 0 24 24" fill="none" stroke="currentColor">
              <rect width="18" height="18" x="3" y="3" rx="2" strokeWidth="1.5" />
              <circle cx="8.5" cy="8.5" r="1.5" strokeWidth="1.5" />
              <path d="m21 15-5-5L5 21" strokeWidth="1.5" />
            </svg>
          </div>
        )}

        {durationBadge && (
          <span className="absolute bottom-1.5 right-1.5 z-10 px-1.5 py-0.5 rounded bg-black/65 text-[10px] font-mono font-medium text-white backdrop-blur-2xs">
            {durationBadge}
          </span>
        )}
      </div>

      <button type="button" onClick={handleCardClick}
        title={title}
        aria-label={t(isBatchMode ? 'resultTools.promptBatch.select' : isDoc ? 'assets.picker.history.open' : 'assets.picker.history.preview', { name: title })}
        aria-pressed={isBatchMode ? isSelected : undefined}
        disabled={!isBatchMode && !isDoc && !task.resultUrl}
        data-context-media-trigger={!isDoc && kind !== 'audio' && task.resultUrl ? 'true' : undefined}
        data-context-media-type={isVideo ? 'video' : 'image'}
        data-context-media-url={task.resultUrl}
        data-context-media-alt={title}
        data-context-media-title={title}
        data-context-media-prompt={task.prompt}
        data-context-media-id={task.dbId}
        data-context-media-local-id={!task.dbId && !task.canvasProjectId ? task.id : undefined}
        data-context-media-local-record-id={localRecordId}
        data-context-media-source="assets"
        className={`absolute inset-0 z-10 ${cardRadius} cursor-pointer focus-visible:ring-2 focus-visible:ring-indigo-500`} />
    </div>
  );
}

export default React.memo(MaterialAssetCard);

interface AssetMediaPreviewProps {
  src: string;
  mediaType?: string;
  model?: string;
  className?: string;
  objectFit?: 'cover' | 'contain';
  width?: number;
  audioControls?: boolean;
  videoAutoPlay?: boolean;
  posterUrl?: string;
  title?: string;
  onUnavailable?: () => void;
  isVideoPoster?: boolean;
  onVideoDuration?: (seconds: number) => void;
}

const IMAGE_LOAD_TIMEOUT_MS = 12_000;

function ImagePreviewMessage({ message, title, onRetry }: {
  message: string;
  title?: string;
  onRetry?: () => void;
}) {
  const { t } = useI18n();
  return (
    <div className="flex h-full w-full flex-col items-center justify-center gap-2 bg-slate-100 p-3 text-center text-slate-500 dark:bg-white/10 dark:text-slate-400">
      <ImageOff className="h-6 w-6 shrink-0" aria-hidden="true" />
      <span className="text-[11px]">{message}</span>
      {onRetry && (
        <button
          type="button"
          onClick={onRetry}
          aria-label={t('assets.picker.history.retryImage', { name: title || t('assets.image') })}
          className="relative z-20 flex items-center gap-1 rounded-md bg-white px-2 py-1 text-[11px] text-slate-700 hover:bg-slate-200 dark:bg-white/10 dark:text-slate-200 dark:hover:bg-white/20"
        >
          <RotateCw className="h-3 w-3" aria-hidden="true" />
          {t('common.retry')}
        </button>
      )}
    </div>
  );
}

function ImagePreview({ src, objectFit, width, title, onUnavailable, isVideoPoster }: AssetMediaPreviewProps) {
  const { t } = useI18n();
  const sources = useMemo(() => [...new Set([
    mediaThumbnailUrl(src, width || 480),
    proxyMediaUrl(src),
    src.startsWith('//') ? `https:${src}` : src,
  ])].filter(Boolean), [src, width]);
  const container = useRef<HTMLDivElement>(null);
  const [ready, setReady] = useState(false);
  const [load, setLoad] = useState({ attempt: 0, loaded: false });
  const currentSrc = sources[load.attempt];
  const tryNext = useCallback(() => {
    setLoad(current => current === load ? { attempt: load.attempt + 1, loaded: false } : current);
  }, [load]);

  useEffect(() => {
    if (!container.current) return;
    if (typeof IntersectionObserver === 'undefined') { setReady(true); return; }
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) {
        setReady(true);
        observer.disconnect();
      }
    }, { rootMargin: '200px' });
    observer.observe(container.current);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    if (!ready || !currentSrc || load.loaded) return;
    const timeout = window.setTimeout(tryNext, IMAGE_LOAD_TIMEOUT_MS);
    return () => window.clearTimeout(timeout);
  }, [ready, currentSrc, load.loaded, tryNext]);

  useEffect(() => {
    if (!currentSrc) onUnavailable?.();
  }, [currentSrc, onUnavailable]);

  if (!currentSrc) {
    return <ImagePreviewMessage message={t('assets.picker.history.unavailableImage')} title={title}
      onRetry={isVideoPoster ? undefined : () => setLoad({ attempt: 0, loaded: false })} />;
  }

  return (
    <div ref={container} className="relative h-full w-full">
      {ready && (
        <img
          key={currentSrc}
          src={currentSrc}
          alt={title || t('assets.picker.history.generation')}
          decoding="async"
          referrerPolicy="no-referrer"
          onLoad={() => setLoad(current => current === load ? { ...load, loaded: true } : current)}
          onError={tryNext}
          className={`h-full w-full ${objectFit === 'contain' ? 'object-contain' : 'object-cover'} ${load.loaded ? '' : 'opacity-0'}`}
        />
      )}
      {ready && !load.loaded && !isVideoPoster && (
        <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 text-center text-slate-500 dark:text-slate-400">
          <Loader2 className="h-5 w-5 motion-safe:animate-spin" aria-hidden="true" />
          <span className="text-[11px]">{t('assets.picker.history.loadingImage')}</span>
        </div>
      )}
    </div>
  );
}

function VideoPreview(props: AssetMediaPreviewProps) {
  const [posterFailed, setPosterFailed] = useState(false);
  return (
    <>
      <LazyVideoCover src={proxyMediaUrl(props.src, { asVideo: true })} fallbackSrc={props.src}
        objectFit={props.objectFit} autoPlay={props.videoAutoPlay} onDuration={props.onVideoDuration} />
      {props.videoAutoPlay === false && props.posterUrl && !posterFailed && (
        <div className="absolute inset-0">
          <ImagePreview {...props} src={props.posterUrl} isVideoPoster onUnavailable={() => setPosterFailed(true)} />
        </div>
      )}
    </>
  );
}

function AudioPreview({ src, title }: AssetMediaPreviewProps) {
  const { t } = useI18n();
  // The streaming proxy retains audio MIME types and Range requests for seeking.
  const sources = Array.from(new Set([proxyMediaUrl(src, { asVideo: true }), src]));
  const [attempt, setAttempt] = useState(0);
  const [failed, setFailed] = useState(false);
  const [retry, setRetry] = useState(0);
  const audioRef = useRef<HTMLAudioElement>(null);
  const playRequested = useRef(false);
  useEffect(() => {
    if (attempt > 0 && playRequested.current) void audioRef.current?.play().catch(() => {});
  }, [attempt]);
  return (
    <>
      <p className="w-full truncate text-center text-[11px] font-medium text-slate-700 dark:text-slate-200" title={title}>{title || t('assets.audio')}</p>
      {failed ? (
        <div className="flex flex-col items-center gap-2">
          <span role="status" className="text-[11px] text-slate-500 dark:text-slate-400">{t('assets.picker.history.unavailableAudio')}</span>
          <button type="button" onClick={event => { event.stopPropagation(); playRequested.current = false; setFailed(false); setAttempt(0); setRetry(previous => previous + 1); }} className="flex items-center gap-1 rounded-md bg-white px-2 py-1 text-[11px] text-slate-600 hover:bg-slate-200 dark:text-slate-300 dark:hover:bg-white/10 dark:bg-[#18191c]"><RotateCw className="h-3 w-3" />{t('common.reload')}</button>
        </div>
      ) : (
        <audio
          key={`${retry}-${attempt}`}
          ref={audioRef}
          src={sources[attempt]}
          controls
          preload="none"
          data-asset-audio="true"
          aria-label={t('assets.playAudio', { name: title || t('assets.audio') })}
          onPlay={event => {
            playRequested.current = true;
            document.querySelectorAll<HTMLAudioElement>('audio[data-asset-audio]').forEach(audio => {
              if (audio !== event.currentTarget) audio.pause();
            });
          }}
          onPause={event => { if (!event.currentTarget.error) playRequested.current = false; }}
          onError={() => {
            if (attempt < sources.length - 1) setAttempt(attempt + 1);
            else setFailed(true);
          }}
          onClick={event => event.stopPropagation()}
          onKeyDown={event => event.stopPropagation()}
          className="h-8 w-full min-w-0"
        />
      )}
    </>
  );
}

function AssetMediaPreview(props: AssetMediaPreviewProps) {
  const { t } = useI18n();
  const { src, className = '', audioControls = false } = props;
  const kind = getAssetMediaKind({ ...props, resultUrl: src });
  return (
    <div className={`relative flex h-full w-full items-center justify-center overflow-hidden bg-slate-100 dark:bg-white/10 ${className}`}>
      {kind === 'image' ? (
        <ImagePreview key={src} {...props} />
      ) : kind === 'video' ? (
        <VideoPreview key={JSON.stringify([src, props.posterUrl])} {...props} />
      ) : kind === 'audio' ? (
        <div className="flex w-full min-w-0 flex-col items-center justify-center gap-2.5 px-3 py-3 text-indigo-500 dark:text-indigo-400">
          <Music className="h-7 w-7 shrink-0" />
          {audioControls ? <AudioPreview key={src} {...props} /> : (
            <span className="line-clamp-2 w-full text-center text-[11px] font-medium text-slate-600 dark:text-[#b4b4bc]">
              {props.title || t('assets.audio')}
            </span>
          )}
        </div>
      ) : (
        <div className="flex flex-col items-center gap-2 p-3 text-slate-500 dark:text-slate-400"><FileText className="h-7 w-7" /><span className="text-[11px]">{t('assets.document')}</span></div>
      )}
    </div>
  );
}
