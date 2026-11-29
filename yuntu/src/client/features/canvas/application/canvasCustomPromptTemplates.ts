import { openDB } from 'idb';
import type { CanvasPromptTemplate } from '../model/canvasPromptPresets';

const storageKey = 'qiaodoumayi_prompt_library';

function legacyTemplates(): CanvasPromptTemplate[] {
  try {
    const stored = JSON.parse(window.localStorage.getItem(storageKey) ?? '[]');
    if (!Array.isArray(stored)) return [];
    return stored
      .filter((item) => item && typeof item.id === 'string' && typeof item.name === 'string' && typeof item.prompt === 'string')
      .map(({ id, name, prompt }) => ({ id, name, prompt }));
  } catch {
    return [];
  }
}

const channelName = 'beike.canvas.promptLibrary';
let database: ReturnType<typeof openDB> | undefined;

function openLibrary() {
  return database ??= openDB(channelName, 1, {
    upgrade(db) { db.createObjectStore('library'); },
  }).catch(error => { database = undefined; throw error; });
}

const pendingPrefix = channelName + '.pending.';

export async function readCustomPromptTemplates(): Promise<CanvasPromptTemplate[]> {
  // A page can reload between clicking Save and the IndexedDB transaction committing.
  for (const key of Object.keys(window.localStorage).filter(key => key.startsWith(pendingPrefix))) {
    const entry = window.localStorage.getItem(key);
    if (entry) await commitTemplateChange(JSON.parse(entry) as TemplateChange, key);
  }
  return (await (await openLibrary()).get('library', 'templates')) ?? legacyTemplates();
}

export function watchCustomPromptTemplates(refresh: () => void) {
  const channel = typeof BroadcastChannel === 'undefined' ? undefined : new BroadcastChannel(channelName);
  channel?.addEventListener('message', refresh);
  window.addEventListener('focus', refresh);
  return () => { channel?.close(); window.removeEventListener('focus', refresh); };
}

export type TemplateChange = { previous?: CanvasPromptTemplate; next?: CanvasPromptTemplate };

export function changeCustomPromptTemplate(change: TemplateChange) {
  const key = pendingPrefix + crypto.randomUUID();
  window.localStorage.setItem(key, JSON.stringify(change));
  return commitTemplateChange(change, key);
}

function sameTemplate(left?: CanvasPromptTemplate, right?: CanvasPromptTemplate) {
  return left?.id === right?.id && left?.name === right?.name && left?.prompt === right?.prompt;
}

async function commitTemplateChange({ previous, next }: TemplateChange, key: string) {
  const db = await openLibrary();
  const tx = db.transaction('library', 'readwrite');
  const [saved, receipt] = await Promise.all([tx.store.get('templates'), tx.store.get(key)]);
  let items: CanvasPromptTemplate[] = saved ?? legacyTemplates();
  const id = previous?.id ?? next?.id;
  const stored = items.find(item => item.id === id);
  let conflict: boolean;
  if (typeof receipt === 'boolean') {
    conflict = receipt;
  } else if (!window.localStorage.getItem(key)) {
    // Another tab already committed and cleared this journal entry.
    conflict = !sameTemplate(stored, next);
  } else {
    conflict = !id || Boolean(previous && next && previous.id !== next.id) || !sameTemplate(stored, previous);
    if (!conflict) {
      items = !next ? items.filter(item => item.id !== id) : stored
        ? items.map(item => item.id === id ? next : item)
        : [next, ...items];
      await tx.store.put(items, 'templates');
    }
    await tx.store.put(conflict, key);
  }
  await tx.done;
  window.localStorage.removeItem(key);
  // The receipt is only needed while the journal entry can still be recovered.
  await db.delete('library', key);
  if (!conflict && typeof receipt !== 'boolean' && typeof BroadcastChannel !== 'undefined') {
    const channel = new BroadcastChannel(channelName);
    channel.postMessage(id);
    channel.close();
  }
  return { items, conflict };
}

const recentKey = 'beike.canvas.recentPromptPresets';
const recentLimit = 24;

export function readRecentCanvasPromptPresets(): string[] {
  try {
    const stored: unknown = JSON.parse(window.localStorage.getItem(recentKey) ?? '[]');
    return Array.isArray(stored)
      ? [...new Set(stored.filter((id): id is string => typeof id === 'string'))].slice(0, recentLimit)
      : [];
  } catch {
    return [];
  }
}

export function recordCanvasPromptPresetUse(id: string) {
  const recent = [id, ...readRecentCanvasPromptPresets().filter(current => current !== id)].slice(0, recentLimit);
  try {
    window.localStorage.setItem(recentKey, JSON.stringify(recent));
  } catch {
    // The linked canvas node is already saved through the canvas store.
  }
}
