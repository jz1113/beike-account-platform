import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from 'react';
import { acquireLocalImagePreviewUrl, localImagePreview, type EncodedImagePreview } from '../model/localImagePreviews';

const maxSide = 1536;
const maxIdlePreviews = 12;

function jpegPreviewSide(length: number, scale: number) {
  const size = Math.max(1, Math.round(length * scale));
  // Whole JPEG blocks let Chromium decode at card size without an intermediate full-size raster.
  const aligned = Math.round(size / 16) * 16;
  return Math.abs(aligned - size) <= size / 100 ? aligned : size;
}

type ImagePreview = { url: string; width: number; height: number };
type PreviewEntry = {
  users: number;
  lease?: ReturnType<typeof acquireLocalImagePreviewUrl>;
  ready: Promise<ImagePreview | undefined>;
};

async function resizeLocalJpeg(source: Blob, signal: AbortSignal): Promise<EncodedImagePreview | undefined> {
  signal.throwIfAborted();
  const bitmap = await createImageBitmap(source);
  let canvas: HTMLCanvasElement | undefined;
  try {
    signal.throwIfAborted();
    const { width, height } = bitmap;
    const scale = maxSide / Math.max(width, height);
    if (scale >= 1) return;
    canvas = document.createElement('canvas');
    canvas.width = jpegPreviewSide(width, scale);
    canvas.height = jpegPreviewSide(height, scale);
    const context = canvas.getContext('2d', { alpha: false });
    if (!context) return;
    context.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
    const surface = canvas;
    const output = await new Promise<Blob | null>(resolve => surface.toBlob(resolve, 'image/jpeg', 0.9));
    signal.throwIfAborted();
    if (output) return { blob: output, width, height };
  } finally {
    bitmap.close();
    if (canvas) canvas.width = canvas.height = 0;
  }
}

function createPreviewCache() {
  const entries = new Map<string, PreviewEntry>();
  const controller = new AbortController();
  let queue: Promise<unknown> = Promise.resolve();
  const remove = (source: string, entry: PreviewEntry) => {
    entry.lease?.release();
    entries.delete(source);
  };
  const trim = () => {
    const idle = [...entries].filter(([, entry]) => entry.users === 0);
    for (const [source, entry] of idle.slice(0, Math.max(0, idle.length - maxIdlePreviews))) remove(source, entry);
  };
  return {
    acquire(source: string) {
      let entry = entries.get(source);
      if (!entry) {
        const ready = queue.then(async () => {
          if (controller.signal.aborted || entries.get(source) !== pending || pending.users === 0) {
            if (entries.get(source) === pending) remove(source, pending);
            return;
          }
          const { signal } = controller;
          const encoded = await (async () => {
            const response = await fetch(source, { signal });
            if (!response.ok || response.headers.get('content-type')?.split(';')[0] !== 'image/jpeg') return;
            const blob = await response.blob();
            return localImagePreview(blob, () => resizeLocalJpeg(blob, signal), signal);
          })().catch(() => undefined);
          if (!encoded || entries.get(source) !== pending) return;
          const lease = acquireLocalImagePreviewUrl(encoded, () => {
            if (pending.users === 0) remove(source, pending);
          });
          pending.lease = lease;
          if (pending.users === 0 && !lease.isCached()) {
            remove(source, pending);
            return;
          }
          return { url: lease.url, width: encoded.width, height: encoded.height };
        });
        const pending: PreviewEntry = { users: 0, ready };
        entries.set(source, pending);
        entry = pending;
        queue = ready.catch(() => undefined);
      }
      entry.users++;
      const current = entry;
      return {
        ready: current.ready,
        release() {
          current.users--;
          if (current.users > 0 || entries.get(source) !== current) return;
          if (current.lease && !current.lease.isCached()) {
            remove(source, current);
            return;
          }
          entries.delete(source);
          entries.set(source, current);
          trim();
        },
      };
    },
    dispose() {
      controller.abort();
      for (const [source, entry] of entries) remove(source, entry);
    },
  };
}

const CanvasImagePreviews = createContext<ReturnType<typeof createPreviewCache> | null>(null);

export function CanvasImagePreviewProvider({ children }: { children: ReactNode }) {
  const [cache] = useState(createPreviewCache);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      queueMicrotask(() => { if (!mounted.current) cache.dispose(); });
    };
  }, [cache]);
  return <CanvasImagePreviews.Provider value={cache}>{children}</CanvasImagePreviews.Provider>;
}

export function useCanvasImagePreview(source?: string) {
  const cache = useContext(CanvasImagePreviews);
  const local = Boolean(cache && source && /^(?:blob:|data:image\/jpeg[;,])/i.test(source));
  const [result, setResult] = useState<{ source: string; preview?: ImagePreview }>();
  useEffect(() => {
    if (!local || !cache || !source) return;
    const request = cache.acquire(source);
    let active = true;
    void request.ready.then(preview => { if (active) setResult({ source, preview }); });
    return () => {
      active = false;
      request.release();
    };
  }, [cache, local, source]);

  const preview = result?.source === source ? result?.preview : undefined;
  return { preview, ready: !local || result?.source === source };
}
