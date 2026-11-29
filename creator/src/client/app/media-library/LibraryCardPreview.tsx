import { useEffect, useRef } from 'react';
import { mediaThumbnailUrl, proxyMediaUrl } from '@client/shared/api/apiClient';
import { useViewVisibility } from '@client/shared/hooks/useSafeTimeout';

type Preview = HTMLImageElement | HTMLVideoElement;
interface Job {
  visible: boolean;
  start: () => void;
  abort: () => void;
}

// 同源网关同时负责页面导航和远端预览。只让两个可视缩略图占用连接。
const jobs = new Map<Preview, Job>();
const waiting = new Set<Job>();
const loading = new Set<Job>();
let observer: IntersectionObserver | undefined;
let pagePaused = false;

function pump() {
  if (document.hidden || pagePaused) return;
  for (const job of waiting) {
    if (loading.size >= 2) break;
    waiting.delete(job);
    loading.add(job);
    job.start();
  }
}

function suspend(job: Job) {
  waiting.delete(job);
  if (loading.delete(job)) job.abort();
}

function syncPage() {
  for (const job of jobs.values()) {
    if (document.hidden || pagePaused) suspend(job);
    else if (job.visible && !loading.has(job)) waiting.add(job);
  }
  pump();
}

function onPageHide() { pagePaused = true; syncPage(); }
function onPageShow() { pagePaused = false; syncPage(); }

function watchPreview(el: Preview, resolveSrc: () => string, failed: () => void) {
  const video = el instanceof HTMLVideoElement;
  const loadedEvent = video ? 'loadedmetadata' : 'load';
  let src = el.hasAttribute('src') ? resolveSrc() : '';
  if (src && el.getAttribute('src') === src && (video ? el.readyState >= 1 : el.complete && el.naturalWidth > 0)) return;

  function unwatch() {
    observer?.unobserve(el);
    jobs.delete(el);
    waiting.delete(job);
    loading.delete(job);
    el.removeEventListener(loadedEvent, finish);
    el.removeEventListener('error', finish);
    if (!jobs.size) {
      observer?.disconnect();
      observer = undefined;
      document.removeEventListener('visibilitychange', syncPage);
      window.removeEventListener('pagehide', onPageHide);
      window.removeEventListener('pageshow', onPageShow);
      pagePaused = false;
    }
  }

  function finish(event: Event) {
    if (!loading.has(job) || el.getAttribute('src') !== src) return;
    // 上一次取消产生的排队事件可能晚于重新入队，依据当前媒体状态确认错误。
    const error = event.type === 'error';
    if (video ? (error ? !el.error : el.readyState < 1) : (!el.complete || error !== (el.naturalWidth === 0))) return;
    unwatch();
    if (error) failed();
    pump();
  }

  const job: Job = {
    visible: false,
    start() {
      el.addEventListener(loadedEvent, finish);
      el.addEventListener('error', finish);
      src ||= resolveSrc();
      el.setAttribute('src', src);
    },
    abort() {
      el.removeEventListener(loadedEvent, finish);
      el.removeEventListener('error', finish);
      el.removeAttribute('src');
      if (video) el.load();
    },
  };
  if (!jobs.size) {
    document.addEventListener('visibilitychange', syncPage);
    window.addEventListener('pagehide', onPageHide);
    window.addEventListener('pageshow', onPageShow);
  }
  jobs.set(el, job);
  if (typeof IntersectionObserver === 'undefined') {
    job.visible = true;
    waiting.add(job);
    pump();
  } else {
    observer ??= new IntersectionObserver(entries => {
      for (const entry of entries) {
        const current = jobs.get(entry.target as Preview);
        if (!current) continue;
        current.visible = entry.isIntersecting;
        if (current.visible && !loading.has(current)) waiting.add(current);
        else if (!current.visible) suspend(current);
      }
      pump();
    });
    observer.observe(el);
  }
  return () => {
    if (jobs.get(el) !== job) return;
    suspend(job);
    unwatch();
    // 一次提交可卸载整页卡片，等所有清理完成再开启下一项。
    queueMicrotask(pump);
  };
}

export function LibraryCardPreview({ url, width, onError }: { url: string; width?: number; onError: () => void }) {
  const active = useViewVisibility();
  const inlineSrc = /^(data|blob):/.test(url) ? url : undefined;
  const image = useRef<HTMLImageElement>(null);
  const video = useRef<HTMLVideoElement>(null);
  const failure = useRef(onError);
  useEffect(() => { failure.current = onError; }, [onError]);
  useEffect(() => {
    const el = image.current || video.current;
    if (!active || !el || inlineSrc) return;
    return watchPreview(el,
      () => width ? mediaThumbnailUrl(url, width) : proxyMediaUrl(url, { asVideo: true }),
      () => failure.current());
  }, [active, url, width, inlineSrc]);
  return width
    ? <img ref={image} src={inlineSrc} onError={inlineSrc ? onError : undefined} draggable={false} fetchPriority="low" decoding="async" alt=""/>
    : <video ref={video} src={inlineSrc} onError={inlineSrc ? onError : undefined} preload="metadata" muted playsInline aria-hidden/>;
}
