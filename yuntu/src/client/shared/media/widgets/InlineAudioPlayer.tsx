import { useEffect, useRef, useState } from 'react';
import { Pause, Play } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useI18n } from '@client/shared/i18n';
import './inlineAudioPlayer.css';

let activeInlineAudio: HTMLAudioElement | null = null;

function formatAudioSeconds(seconds: number) {
  if (!Number.isFinite(seconds) || seconds < 0) return '0:00';
  const total = Math.floor(seconds);
  const mins = Math.floor(total / 60);
  const secs = total % 60;
  return `${mins}:${secs < 10 ? '0' : ''}${secs}`;
}

export default function InlineAudioPlayer({ url, name, onUnavailable }: {
  url: string;
  name: string;
  onUnavailable?: () => void;
}) {
  const { t } = useI18n();
  const audioRef = useRef<HTMLAudioElement>(null);
  const [playing, setPlaying] = useState(false);
  const [currentTime, setCurrentTime] = useState(0);
  const [duration, setDuration] = useState(0);

  useEffect(() => {
    const el = audioRef.current;
    return () => {
      if (el && activeInlineAudio === el) {
        el.pause();
        activeInlineAudio = null;
      }
    };
  }, [url]);

  function togglePlay() {
    const el = audioRef.current;
    if (!el) return;
    if (el.paused) {
      if (activeInlineAudio && activeInlineAudio !== el) {
        activeInlineAudio.pause();
      }
      activeInlineAudio = el;
      void el.play().catch(() => setPlaying(false));
    } else {
      el.pause();
    }
  }

  return (
    <div className={`inline-audio-player${playing ? ' is-playing' : ''}`}>
      <audio
        ref={audioRef}
        src={proxyMediaUrl(url, { asAudio: true })}
        preload="metadata"
        onPlay={() => setPlaying(true)}
        onPause={() => setPlaying(false)}
        onEnded={event => {
          event.currentTarget.currentTime = 0;
          setPlaying(false);
          setCurrentTime(0);
        }}
        onLoadedMetadata={event => {
          const length = event.currentTarget.duration;
          setDuration(Number.isFinite(length) ? length : 0);
        }}
        onError={onUnavailable}
        onTimeUpdate={event => setCurrentTime(event.currentTarget.currentTime || 0)}
      />
      <button
        type="button"
        className="inline-audio-trigger"
        aria-label={t(playing ? 'assets.pauseAudio' : 'assets.playAudio', { name })}
        onClick={togglePlay}
      >
        <span className="inline-audio-cover">
          <span className="inline-audio-play-btn">
            {playing ? <Pause size={22} fill="currentColor" /> : <Play size={22} fill="currentColor" className="inline-audio-play-icon" />}
          </span>
          <span className="inline-audio-waves" aria-hidden>
            <i /><i /><i /><i /><i />
          </span>
          <span className="inline-audio-time">
            {duration > 0 || currentTime > 0
              ? `${formatAudioSeconds(currentTime)} / ${formatAudioSeconds(duration)}`
              : t('assets.clickToPlay')}
          </span>
        </span>
      </button>
    </div>
  );
}
