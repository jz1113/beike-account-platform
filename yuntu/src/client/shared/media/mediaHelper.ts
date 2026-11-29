/**
 * 视频与图片多模态处理辅助工具
 */

import { resolveRefMediaKind } from './refMediaRegistry';

const BLANK_FRAME_LUMINANCE_THRESHOLD = 12;

function isFrameMostlyBlank(canvas: HTMLCanvasElement): boolean {
  try {
    const ctx = canvas.getContext('2d');
    if (!ctx || canvas.width === 0 || canvas.height === 0) return true;
    const sampleW = Math.min(32, canvas.width);
    const sampleH = Math.min(32, canvas.height);
    const data = ctx.getImageData(0, 0, sampleW, sampleH).data;
    let sum = 0;
    const pixels = data.length / 4;
    for (let i = 0; i < data.length; i += 4) {
      sum += data[i] * 0.299 + data[i + 1] * 0.587 + data[i + 2] * 0.114;
    }
    return sum / pixels < BLANK_FRAME_LUMINANCE_THRESHOLD;
  } catch {
    return true;
  }
}

function waitForVideoFrame(video: HTMLVideoElement): Promise<void> {
  return new Promise((resolve) => {
    if (typeof video.requestVideoFrameCallback === 'function') {
      // A detached, paused video can finish seeking without presenting another frame.
      const callback = video.requestVideoFrameCallback(() => {
        clearTimeout(timeout);
        resolve();
      });
      const timeout = setTimeout(() => {
        video.cancelVideoFrameCallback(callback);
        resolve();
      }, 100);
      return;
    }
    requestAnimationFrame(() => {
      requestAnimationFrame(() => resolve());
    });
  });
}

function captureVideoFrame(video: HTMLVideoElement): string {
  try {
    if (!video.videoWidth || !video.videoHeight) return '';
    const w = Math.min(800, video.videoWidth);
    const h = Math.round((w / video.videoWidth) * video.videoHeight);
    const canvas = document.createElement('canvas');
    canvas.width = w;
    canvas.height = h;
    const ctx = canvas.getContext('2d');
    if (!ctx) return '';
    ctx.drawImage(video, 0, 0, w, h);
    if (isFrameMostlyBlank(canvas)) return '';
    return canvas.toDataURL('image/jpeg', 0.85);
  } catch {
    return '';
  }
}

function buildSeekTimes(duration: number): number[] {
  const fixed = [0.001, 0.05, 0.15, 0.5, 1.0];
  if (!Number.isFinite(duration) || duration <= 0) return fixed;
  const relative = [duration * 0.1, duration * 0.25, duration * 0.5];
  const max = Math.max(0, duration - 0.05);
  const merged = [...fixed, ...relative]
    .map((t) => Math.max(0, Math.min(t, max)))
    .filter((t, i, arr) => arr.indexOf(t) === i)
    .sort((a, b) => a - b);
  return merged;
}

async function seekAndCapture(video: HTMLVideoElement, time: number): Promise<string> {
  await seekVideo(video, time);
  if (video.readyState < HTMLMediaElement.HAVE_CURRENT_DATA) {
    await new Promise<void>((resolve) => {
      const onData = () => {
        video.removeEventListener('loadeddata', onData);
        video.removeEventListener('canplay', onData);
        resolve();
      };
      video.addEventListener('loadeddata', onData);
      video.addEventListener('canplay', onData);
      setTimeout(resolve, 80);
    });
  }
  await waitForVideoFrame(video);
  return captureVideoFrame(video);
}

function seekVideo(video: HTMLVideoElement, time: number): Promise<void> {
  return new Promise((resolve) => {
    const onSeeked = () => {
      video.removeEventListener('seeked', onSeeked);
      resolve();
    };
    video.addEventListener('seeked', onSeeked);
    try {
      const max = Math.max(0, (video.duration || 0) - 0.05);
      video.currentTime = Math.max(0, Math.min(time, max));
    } catch {
      video.removeEventListener('seeked', onSeeked);
      resolve();
    }
  });
}

async function extractThumbnailFromVideoElement(
  video: HTMLVideoElement,
  onDone: () => void,
): Promise<string> {
  try {
    const duration = Number.isFinite(video.duration) && video.duration > 0 ? video.duration : 0;
    const times = buildSeekTimes(duration);
    for (const t of times) {
      const frame = await seekAndCapture(video, t);
      if (frame) return frame;
    }
    return '';
  } finally {
    onDone();
  }
}

export function formatMediaClock(seconds: number, minuteDigits = 1): string {
  const minutes = Math.floor(seconds / 60);
  const remainder = Math.floor(seconds % 60);
  return `${String(minutes).padStart(minuteDigits, '0')}:${String(remainder).padStart(2, '0')}`;
}

/** 从本地 File 提取视频缩略图（供预览组件复用） */
export async function extractVideoThumbnailFromFile(file: File): Promise<string> {
  return new Promise((resolve) => {
    const video = document.createElement('video');
    video.preload = 'auto';
    video.muted = true;
    video.playsInline = true;

    const url = URL.createObjectURL(file);
    let settled = false;

    const finish = (result: string) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve(result);
    };

    const cleanup = () => {
      URL.revokeObjectURL(url);
      try {
        video.removeAttribute('src');
        video.load();
      } catch { /* ignore */ }
    };

    const timer = setTimeout(() => {
      cleanup();
      finish('');
    }, 15000);

    video.onerror = () => {
      cleanup();
      finish('');
    };

    video.onloadedmetadata = async () => {
      const frame = await extractThumbnailFromVideoElement(video, cleanup);
      finish(frame);
    };

    video.src = url;
    try {
      video.load();
    } catch {
      cleanup();
      finish('');
    }
  });
}

/** Saved tasks may point to a video whose storage URL has no file extension. */
export function isTaskVideoReference(task: {referenceVideoUrls?: string[]}, url: string): boolean {
  return task.referenceVideoUrls?.includes(url) ?? isVideoMediaUrl(url);
}

export function isVideoMediaUrl(url?: string | null): boolean {
  if (!url || typeof url !== 'string') return false;
  if (url.startsWith('data:video/')) return true;
  const kind = resolveRefMediaKind(url);
  if (kind) return kind === 'video';
  if (url.startsWith('blob:')) return false;
  return /\.(mp4|webm|mov|m4v|avi)(\?|#|$)/i.test(url)
    || /\/video\//i.test(url)
    || /snssdk\.com|bytecdn\.cn|kwaicdn|kwimgs|v\.kuaishou|yximgs/i.test(url);
}

export async function extractVideoMetadataFromFile(file: File): Promise<{
  thumbnailUrl: string;
  width: number;
  height: number;
  duration: number;
}> {
  const thumbnailUrl = await extractVideoThumbnailFromFile(file);
  return new Promise((resolve, reject) => {
    const video = document.createElement('video');
    video.preload = 'metadata';
    video.muted = true;
    video.playsInline = true;
    const url = URL.createObjectURL(file);
    const cleanup = () => {
      URL.revokeObjectURL(url);
      try { video.removeAttribute('src'); video.load(); } catch { /* ignore */ }
    };
    video.onloadedmetadata = () => {
      const width = video.videoWidth || 0;
      const height = video.videoHeight || 0;
      const duration = Number.isFinite(video.duration) ? video.duration : 0;
      cleanup();
      resolve({ thumbnailUrl, width, height, duration });
    };
    video.onerror = () => {
      cleanup();
      reject(new Error('无法读取视频元数据'));
    };
    video.src = url;
  });
}

export async function extractImageDimensionsFromFile(file: File): Promise<{ width: number; height: number }> {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file);
    const image = new Image();
    image.onload = () => {
      const width = image.naturalWidth || 0;
      const height = image.naturalHeight || 0;
      URL.revokeObjectURL(url);
      resolve({ width, height });
    };
    image.onerror = () => {
      URL.revokeObjectURL(url);
      reject(new Error('无法读取图片尺寸'));
    };
    image.src = url;
  });
}

export interface LoadedImagePreview {
  src: string;
  width: number;
  height: number;
  isThumbnail: boolean;
}

function normalizeStorageIdentity(url: URL): string {
  if (url.pathname.startsWith('/storage/') && (url.searchParams.has('thumb') || url.searchParams.has('w'))) {
    const copy = new URL(url.href);
    copy.searchParams.delete('thumb');
    copy.searchParams.delete('w');
    return copy.href;
  }
  return url.href;
}

function imageIdentity(source: string, base: string): string {
  try {
    const url = new URL(source, base);
    if (url.pathname === '/api/system/proxy-image') {
      const original = url.searchParams.get('url');
      if (original) return normalizeStorageIdentity(new URL(original, base));
    }
    return normalizeStorageIdentity(url);
  } catch {
    return source;
  }
}

/** 查找当前文档中同一原图已完整解码的节点，用于在放大弹窗首帧即时复用占位。 */
export function findLoadedImagePreview(source: string): LoadedImagePreview | null {
  if (typeof document === 'undefined' || !document.images || !source) return null;
  const identity = imageIdentity(source, document.baseURI);
  let best: { el: HTMLImageElement; src: string; isThumbnail: boolean } | null = null;
  const images = document.images;
  for (let i = 0; i < images.length; i += 1) {
    const image = images[i];
    if (!image.complete || image.naturalWidth <= 0) continue;
    const src = image.currentSrc || image.src;
    if (!src || imageIdentity(src, document.baseURI) !== identity) continue;
    if (best && image.naturalWidth <= best.el.naturalWidth) continue;
    let isThumbnail = false;
    try {
      const url = new URL(src, document.baseURI);
      isThumbnail = (url.pathname === '/api/system/proxy-image' || url.pathname.startsWith('/storage/')) &&
        (url.searchParams.has('thumb') || url.searchParams.has('w'));
    } catch {
      /* ignore */
    }
    best = { el: image, src, isThumbnail };
  }
  if (!best) return null;
  return {
    src: best.src,
    width: best.el.naturalWidth,
    height: best.el.naturalHeight,
    isThumbnail: best.isThumbnail,
  };
}
