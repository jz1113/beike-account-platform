import { PHOTOGRAPHY_STYLES } from '../model/canvasPhotographyCatalog';

const STORAGE_KEY = 'beike.canvas.photographyStyles';
const styleIds = new Set<string>(PHOTOGRAPHY_STYLES.map(style => style.id));

interface StyleLibrary {
  favorites: string[];
  recent: string[];
}

function readStyleIds(value: unknown): string[] {
  return Array.isArray(value)
    ? [...new Set(value.filter((id): id is string => typeof id === 'string' && styleIds.has(id)))]
    : [];
}

export function readCanvasStyleLibrary(): StyleLibrary {
  try {
    const saved = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}') as Partial<StyleLibrary> | null;
    return { favorites: readStyleIds(saved?.favorites), recent: readStyleIds(saved?.recent) };
  } catch {
    return { favorites: [], recent: [] };
  }
}

export function saveCanvasStyleLibrary(update: (library: StyleLibrary) => StyleLibrary) {
  const next = update(readCanvasStyleLibrary());
  localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
  return next;
}
