import { useI18n } from '@client/shared/i18n';
import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Play,Pause,Volume2,VolumeX } from 'lucide-react';
import { formatMediaClock } from '@client/shared/media/mediaHelper';
import { releaseCanvasPlayer } from '../../application/canvasMediaPlayback';

function formatVideoTime(sec: number) {
  if (!Number.isFinite(sec) || sec < 0) return '0:00';
  return formatMediaClock(sec);
}

/** 画布视频播放器，支持悬浮进度条。 */
export const CanvasVideoPlayer: React.FC<{
  videoUrl: string;
  poster?: string;
  height?: number;
  showCenterPlayButton?: boolean;
  onExtractFrame?: (timeSec: number) => void;
  onLoadedMetadata?: (info: { videoWidth: number; videoHeight: number; duration: number }) => void;
}> = ({ videoUrl, poster, height, showCenterPlayButton = false, onExtractFrame, onLoadedMetadata }) => {
  const { t } = useI18n();
  const videoRef = useRef<HTMLVideoElement>(null);
  const setVideoRef = useCallback((el: HTMLVideoElement | null) => {
    videoRef.current = el;
    const cleanup = releaseCanvasPlayer(el);
    return () => {
      videoRef.current = null;
      cleanup?.();
    };
  }, []);
  const [isPlaying, setIsPlaying] = useState(false);
  const [isHovered, setIsHovered] = useState(false);
  const [isScrubbing, setIsScrubbing] = useState(false);
  const [isMuted, setIsMuted] = useState(true);
  const [currentTime, setCurrentTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [aspectRatio, setAspectRatio] = useState<string | undefined>();

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    const syncDuration = () => setDuration(Number.isFinite(video.duration) ? video.duration : 0);
    syncDuration();
    video.addEventListener('durationchange', syncDuration);
    return () => video.removeEventListener('durationchange', syncDuration);
  }, [videoUrl]);

  const handleTogglePlay = (e?: React.MouseEvent) => {
    e?.stopPropagation();
    const v = videoRef.current;
    if (!v) return;
    if (v.paused) {
      void v.play().catch(() => {});
      setIsPlaying(true);
    } else {
      v.pause();
      setIsPlaying(false);
    }
  };

  const seekTo = (time: number) => {
    const v = videoRef.current;
    if (!v || !Number.isFinite(v.duration) || v.duration <= 0) return;
    const nextTime = Math.max(0, Math.min(time, v.duration));
    v.currentTime = nextTime;
    setCurrentTime(nextTime);
  };

  const seek = (event: React.PointerEvent<HTMLDivElement>) => {
    const video = videoRef.current;
    const rect = event.currentTarget.getBoundingClientRect();
    if (!video || !rect.width) return;
    seekTo((event.clientX - rect.left) / rect.width * video.duration);
  };

  const progressPct = duration > 0 ? Math.max(0, Math.min(100, (currentTime / duration) * 100)) : 0;
  const controlsVisible = isHovered || isPlaying || isScrubbing;

  return (
    <div
      tabIndex={0}
      style={{
        ...(height ? { height } : undefined),
        ...(aspectRatio ? { aspectRatio } : undefined),
      }}
      onMouseEnter={() => {
        setIsHovered(true);
      }}
      onMouseLeave={() => {
        setIsHovered(false);
      }}
      className={`simple-video-player relative w-full ${height || aspectRatio ? '' : 'aspect-[9/16] max-h-[520px]'} ${
        isPlaying ? 'is-playing' : ''
      } ${controlsVisible ? 'is-controls-visible' : ''} bg-[#222225] rounded-2xl overflow-hidden group/video flex items-center justify-center select-none`}
    >
      {showCenterPlayButton && !isPlaying && (
        <button
          type="button"
          onClick={handleTogglePlay}
          className="absolute inset-0 m-auto w-12 h-12 rounded-full bg-black/45 hover:bg-black/60 backdrop-blur-xs text-white flex items-center justify-center transition-all duration-200 shadow-lg cursor-pointer z-10"
          title={t('canvasNodes.video.play')}
        >
          <Play className="w-5 h-5 fill-white text-white ml-0.5" />
        </button>
      )}
      <video
        ref={setVideoRef}
        data-canvas-hover-playback="true"
        src={videoUrl}
        poster={poster}
        draggable={false}
        playsInline
        loop
        muted={isMuted}
        preload="metadata"
        onEnded={() => setIsPlaying(false)}
        onPause={() => setIsPlaying(false)}
        onPlay={() => setIsPlaying(true)}
        onTimeUpdate={(e) => setCurrentTime(e.currentTarget.currentTime)}
        onLoadedMetadata={(e) => {
          const video = e.currentTarget;
          const videoWidth = video.videoWidth;
          const videoHeight = video.videoHeight;
          const dur = Number.isFinite(video.duration) ? video.duration : 0;
          setDuration(dur);
          if (videoWidth && videoHeight) setAspectRatio(`${videoWidth} / ${videoHeight}`);
          onLoadedMetadata?.({
            videoWidth,
            videoHeight,
            duration: dur,
          });
        }}
        className="w-full h-full object-contain select-none cursor-grab"
      />
      <div
        data-simple-video-controls="true"
        className="video-hover-controls nodrag"
        role="group"
        aria-label={t('canvasNodes.video.playback')}
        onPointerDown={(e) => e.stopPropagation()}
        onMouseDown={(e) => e.stopPropagation()}
        onClick={(e) => e.stopPropagation()}
        onDoubleClick={(e) => e.stopPropagation()}
      >
        <button
          type="button"
          className="video-hover-action"
          title={isPlaying ? t('canvasNodes.tools.pause') : t('canvasNodes.video.play')}
          aria-label={isPlaying ? t('canvasNodes.tools.pause') : t('canvasNodes.video.play')}
          onClick={(e) => handleTogglePlay(e)}
        >
          {isPlaying ? <Pause size={16} /> : <Play size={16} />}
        </button>
        <div
          role="slider"
          tabIndex={0}
          aria-label={t('canvasNodes.video.progress')}
          aria-valuemin={0}
          aria-valuemax={duration || 0}
          aria-valuenow={currentTime}
          className="video-progress-track nodrag touch-none"
          onPointerDown={(e) => {
            if (e.button !== 0 || !e.isPrimary) return;
            e.preventDefault();
            e.stopPropagation();
            e.currentTarget.focus({ preventScroll: true });
            e.currentTarget.setPointerCapture(e.pointerId);
            setIsScrubbing(true);
            seek(e);
          }}
          onPointerMove={(e) => {
            if (e.currentTarget.hasPointerCapture(e.pointerId)) seek(e);
          }}
          onLostPointerCapture={() => setIsScrubbing(false)}
          onKeyDown={(event) => {
            const time = videoRef.current?.currentTime ?? currentTime;
            const targets: Record<string, number> = {
              ArrowLeft: time - 1, ArrowDown: time - 1, ArrowRight: time + 1, ArrowUp: time + 1,
              Home: 0, End: videoRef.current?.duration ?? duration,
            };
            if (!Object.hasOwn(targets, event.key)) return;
            event.preventDefault();
            event.stopPropagation();
            seekTo(targets[event.key]);
          }}
        >
          <div className="video-progress-fill" style={{ width: `${progressPct}%` }} />
        </div>
        <span className="video-hover-time">
          {formatVideoTime(currentTime)} / {formatVideoTime(duration)}
        </span>
        <button
          type="button"
          className="video-hover-action"
          title={isMuted ? t('canvasNodes.video.unmute') : t('canvasNodes.video.mute')}
          aria-label={isMuted ? t('canvasNodes.video.unmute') : t('canvasNodes.video.mute')}
          onClick={(e) => {
            e.stopPropagation();
            const next = !isMuted;
            setIsMuted(next);
            if (videoRef.current) videoRef.current.muted = next;
          }}
        >
          {isMuted ? <VolumeX size={16} /> : <Volume2 size={16} />}
        </button>
        {onExtractFrame && (
          <button
            type="button"
            className="video-hover-action video-hover-text-btn"
            onClick={(e) => {
              e.stopPropagation();
              onExtractFrame(videoRef.current?.currentTime ?? 0);
            }}
          >
            {t('canvasNodes.video.capture')}
          </button>
        )}
      </div>
    </div>
  );
};
