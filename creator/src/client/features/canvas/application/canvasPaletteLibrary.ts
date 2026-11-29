import { normalizeCustomPalette } from '../model/canvasPhotography';
import type { CanvasCustomPalette } from '../model/types';

const STORAGE_KEY = 'beike.canvas.photographyPalettes';

interface PaletteLibrary {
  custom: CanvasCustomPalette[];
  favorites: string[];
}

export function readCanvasPaletteLibrary(): PaletteLibrary {
  try {
    const data = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}') as Partial<PaletteLibrary>;
    return {
      custom: Array.isArray(data.custom) ? data.custom.flatMap(item => normalizeCustomPalette(item) ?? []) : [],
      favorites: Array.isArray(data.favorites) ? data.favorites.filter(id => typeof id === 'string') : [],
    };
  } catch {
    return { custom: [], favorites: [] };
  }
}

export function saveCanvasPaletteLibrary(update: (current: PaletteLibrary) => PaletteLibrary) {
  const next = update(readCanvasPaletteLibrary());
  localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
  return next;
}

export async function extractCanvasImagePalette(file: File): Promise<string[]> {
  if (!file.type.startsWith('image/') || file.size > 20 * 1024 * 1024) return [];
  const url = URL.createObjectURL(file);
  try {
    const image = new Image();
    image.src = url;
    await image.decode();
    const canvas = document.createElement('canvas');
    const scale = 128 / Math.max(image.naturalWidth, image.naturalHeight);
    canvas.width = Math.max(1, Math.round(image.naturalWidth * scale));
    canvas.height = Math.max(1, Math.round(image.naturalHeight * scale));
    const context = canvas.getContext('2d', { willReadFrequently: true });
    if (!context) return [];
    context.drawImage(image, 0, 0, canvas.width, canvas.height);
    return dominantColors(context.getImageData(0, 0, canvas.width, canvas.height).data);
  } finally {
    URL.revokeObjectURL(url);
  }
}

function dominantColors(pixels: Uint8ClampedArray) {
  const bins = new Map<number, { count: number; r: number; g: number; b: number }>();
  for (let index = 0; index < pixels.length; index += 4) {
    const [r, g, b, a] = pixels.subarray(index, index + 4);
    if (a < 128) continue;
    const key = ((r >> 5) << 6) | ((g >> 5) << 3) | (b >> 5);
    const bin = bins.get(key) ?? { count: 0, r: 0, g: 0, b: 0 };
    bin.count += 1;
    bin.r += r;
    bin.g += g;
    bin.b += b;
    bins.set(key, bin);
  }
  const colors: number[][] = [];
  for (const { count, r, g, b } of [...bins.values()].sort((a, b) => b.count - a.count)) {
    const color = [r, g, b].map(value => Math.round(value / count));
    if (colors.some(other => other.reduce((distance, value, index) => distance + (value - color[index]) ** 2, 0) < 36 ** 2)) continue;
    colors.push(color);
    if (colors.length === 5) break;
  }
  return colors.map(color => '#' + color.map(value => value.toString(16).padStart(2, '0')).join('').toUpperCase());
}
