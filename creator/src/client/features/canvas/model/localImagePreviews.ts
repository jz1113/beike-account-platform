export type EncodedImagePreview = { blob: Blob; width: number; height: number };
type PreviewUrl = { url: string; users: number; evictionListeners: Set<() => void> };

const maxPreviewCount = 24;
const maxPreviewBytes = 8 * 1024 * 1024;
const maxSourceHashBytes = 16 * 1024 * 1024;
const previews = new Map<string, EncodedImagePreview>();
const cachedPreviews = new Set<EncodedImagePreview>();
const previewUrls = new WeakMap<EncodedImagePreview, PreviewUrl>();
let previewBytes = 0;

function revokeUnusedPreviewUrl(preview: EncodedImagePreview) {
  const entry = previewUrls.get(preview);
  if (!entry || entry.users > 0 || cachedPreviews.has(preview)) return;
  URL.revokeObjectURL(entry.url);
  previewUrls.delete(preview);
}

export function acquireLocalImagePreviewUrl(preview: EncodedImagePreview, onEvicted?: () => void) {
  let entry = previewUrls.get(preview);
  if (!entry) {
    entry = { url: URL.createObjectURL(preview.blob), users: 0, evictionListeners: new Set() };
    previewUrls.set(preview, entry);
  }
  entry.users++;
  if (onEvicted) entry.evictionListeners.add(onEvicted);
  return {
    url: entry.url,
    isCached: () => cachedPreviews.has(preview),
    release() {
      entry.users--;
      if (onEvicted) entry.evictionListeners.delete(onEvicted);
      revokeUnusedPreviewUrl(preview);
    },
  };
}

/** Reuse only compressed previews of identical JPEG bytes across editor sessions. */
export async function localImagePreview(
  source: Blob,
  resize: () => Promise<EncodedImagePreview | undefined>,
  signal: AbortSignal,
): Promise<EncodedImagePreview | undefined> {
  signal.throwIfAborted();
  if (!globalThis.crypto?.subtle || source.size > maxSourceHashBytes) return resize();
  const hash = await source.arrayBuffer().then(bytes => crypto.subtle.digest('SHA-256', bytes)).catch(() => undefined);
  signal.throwIfAborted();
  if (!hash) return resize();
  const key = new Uint8Array(hash).join(',');
  const cached = previews.get(key);
  if (cached) {
    previews.delete(key);
    previews.set(key, cached);
    return cached;
  }

  const preview = await resize();
  signal.throwIfAborted();
  if (!preview || preview.blob.size > maxPreviewBytes) return preview;
  const existing = previews.get(key);
  if (existing) return existing;
  previews.set(key, preview);
  cachedPreviews.add(preview);
  previewBytes += preview.blob.size;
  while (previews.size > maxPreviewCount || previewBytes > maxPreviewBytes) {
    const oldest = previews.keys().next().value!;
    const evicted = previews.get(oldest)!;
    previewBytes -= evicted.blob.size;
    previews.delete(oldest);
    cachedPreviews.delete(evicted);
    previewUrls.get(evicted)?.evictionListeners.forEach(notify => notify());
    revokeUnusedPreviewUrl(evicted);
  }
  return preview;
}
