import { isVideoFile,type RefMediaKind } from '../api/mediaUpload';

interface RefMediaGlobal {
  __beike_ref_files__?: Map<string, File>;
  __beike_ref_kinds__?: Map<string, RefMediaKind>;
  __beike_ref_names__?: Map<string, string>;
  __beike_ref_identities__?: Map<string, string>;
}

const g = (typeof window !== 'undefined' ? window : globalThis) as unknown as RefMediaGlobal;
if (!g.__beike_ref_files__) {
  g.__beike_ref_files__ = new Map<string, File>();
  g.__beike_ref_kinds__ = new Map<string, RefMediaKind>();
  g.__beike_ref_names__ = new Map<string, string>();
}

const files: Map<string, File> = g.__beike_ref_files__!;
const kinds: Map<string, RefMediaKind> = g.__beike_ref_kinds__!;
const names: Map<string, string> = g.__beike_ref_names__!;
const identities: Map<string, string> = g.__beike_ref_identities__ ||= new Map<string, string>();

/** Identity follows the URL through reordering and duplicate filenames. */
export function getRefMediaIdentity(url: string): string {
  let id = identities.get(url);
  if (!id) {
    id = `media-${globalThis.crypto.randomUUID()}`;
    identities.set(url, id);
  }
  return id;
}

export function resolveRefMediaIdentity(id: string, subjects?: readonly { id?: string; url: string }[]): string | undefined {
  if (id.startsWith('canvas-node:')) return subjects?.find(subject => subject.id === id)?.url;
  for (const [url, identity] of identities) if (identity === id) return url;
  return undefined;
}

const MAX_REF_MEDIA_ENTRIES = 128;

function revokeIfBlobUrl(url: string): void {
  if (url.startsWith('blob:')) URL.revokeObjectURL(url);
}

export function registerRefMedia(url: string, file: File, origName?: string): void {
  if (files.has(url)) {
    files.delete(url);
  }
  files.set(url, file);
  kinds.set(url, isVideoFile(file) ? 'video' : 'image');
  const cleanName = (origName || file.name || '').replace(/\.[^/.]+$/, '').trim();
  if (cleanName) {
    names.set(url, cleanName);
  }
  while (files.size > MAX_REF_MEDIA_ENTRIES) {
    const oldest = files.keys().next().value;
    if (!oldest) break;
    files.delete(oldest);
    kinds.delete(oldest);
    names.delete(oldest);
    identities.delete(oldest);
    revokeIfBlobUrl(oldest);
  }
}

export function registerRefMediaKind(url: string, kind: RefMediaKind): void {
  kinds.set(url, kind);
}

export function registerRefMediaName(url: string, name: string): void {
  const cleanName = (name || '').replace(/\.[^/.]+$/, '').trim();
  if (cleanName) {
    names.set(url, cleanName);
  }
}

export function unregisterRefMedia(url: string): void {
  const hadEntry = files.delete(url) || kinds.delete(url) || names.delete(url) || identities.delete(url);
  if (hadEntry || url.startsWith('blob:')) {
    revokeIfBlobUrl(url);
  }
}

export function resolveRefMediaFile(url: string): File | undefined {
  const file = files.get(url);
  if (file) {
    files.delete(url);
    files.set(url, file);
  }
  return file;
}

export function resolveRefMediaKind(url: string): RefMediaKind | undefined {
  return kinds.get(url);
}

export function resolveRefMediaName(url: string): string | undefined {
  return names.get(url) || files.get(url)?.name?.replace(/\.[^/.]+$/, '').trim();
}

export function revokeRefMediaBlobUrls(): void {
  files.forEach((_, url) => {
    if (url.startsWith('blob:')) URL.revokeObjectURL(url);
  });
}

export function clearRefMediaRegistry(): void {
  revokeRefMediaBlobUrls();
  files.clear();
  kinds.clear();
  names.clear();
  identities.clear();
}
