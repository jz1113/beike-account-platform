import { readCookie, writeCookie } from '@client/shared/api/cookies';

const STORAGE_KEY = 'beike_workspace_secret';
const COOKIE_NAME = 'beike_workspace';
const COOKIE_MAX_AGE = 60 * 60 * 24 * 365;
export let signedInWorkspaceId: string | undefined;

const workspaceListeners = new Set<(previous?: string) => void>();
export const getSignedInWorkspace = () => signedInWorkspaceId;
export function subscribeSignedInWorkspace(listener: (previous?: string) => void) {
  workspaceListeners.add(listener);
  return () => { workspaceListeners.delete(listener); };
}
export function syncSignedInWorkspace(workspaceId?: string) {
  if (workspaceId === signedInWorkspaceId) return;
  const previous = signedInWorkspaceId;
  signedInWorkspaceId = workspaceId;
  workspaceListeners.forEach(listener => listener(previous));
}

function randomSecret(): string {
  const bytes = new Uint8Array(32);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

export function getWorkspaceSecret(createIfMissing = true): string {
  if (typeof window === 'undefined') return '';
  try {
    const stored = localStorage.getItem(STORAGE_KEY)?.trim();
    if (stored && stored.length >= 32) return stored;
  } catch {
    /* storage disabled */
  }

  const fromCookie = readCookie(COOKIE_NAME)?.trim();
  if (!createIfMissing) return fromCookie && fromCookie.length >= 32 ? fromCookie : '';
  const secret = fromCookie && fromCookie.length >= 32 ? fromCookie : randomSecret();
  try {
    localStorage.setItem(STORAGE_KEY, secret);
  } catch {
    /* ignore */
  }
  writeCookie(COOKIE_NAME, secret, COOKIE_MAX_AGE);
  return secret;
}

export function syncWorkspaceCookie(): void {
  const secret = getWorkspaceSecret();
  if (secret && readCookie(COOKIE_NAME)?.trim() !== secret) {
    writeCookie(COOKIE_NAME, secret, COOKIE_MAX_AGE);
  }
}
