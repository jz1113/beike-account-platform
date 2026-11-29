import { buildCinemaPrompt } from './canvasCinema';
import { PHOTOGRAPHY_COMPOSITIONS, PHOTOGRAPHY_PALETTES, PHOTOGRAPHY_STYLES } from './canvasPhotographyCatalog';
import type { CanvasCustomPalette, CanvasNode, CanvasPaletteSelection } from './types';

type PhotographyOptions = Pick<NonNullable<CanvasNode['drawing']>, 'cinemaConfig' | 'photography'>;

export const PALETTE_MIN_COLORS = 1;
export const PALETTE_MAX_COLORS = 12;

export function normalizePaletteHex(value: string) {
  const hex = value.trim().replace(/^#/, '');
  return /^[a-f\d]{6}$/i.test(hex) ? '#' + hex.toUpperCase() : undefined;
}

export function normalizeCustomPalette(value: unknown): CanvasCustomPalette | undefined {
  if (!value || typeof value !== 'object') return;
  const { id, name, colors } = value as Partial<CanvasCustomPalette>;
  if (typeof id !== 'string' || !id || typeof name !== 'string' || !name.trim() ||
      !Array.isArray(colors) || colors.length > PALETTE_MAX_COLORS) return;
  const normalized = colors.flatMap(color => typeof color === 'string' ? normalizePaletteHex(color) ?? [] : []);
  if (normalized.length !== colors.length || normalized.length < PALETTE_MIN_COLORS ||
      new Set(normalized).size !== normalized.length) return;
  return { id, name: name.trim().slice(0, 48), colors: normalized };
}

export function resolvePhotographyPalette(selection?: CanvasPaletteSelection | null) {
  if (!selection || typeof selection !== 'object') return;
  if ('presetId' in selection) return PHOTOGRAPHY_PALETTES.find(item => item.id === selection.presetId);
  return normalizeCustomPalette(selection.custom);
}

export function photographyPrompt(options?: PhotographyOptions) {
  const guide = options?.photography;
  const style = PHOTOGRAPHY_STYLES.find(item => item.id === guide?.styleId);
  const composition = PHOTOGRAPHY_COMPOSITIONS.find(item => item.id === guide?.compositionId);
  const colors = resolvePhotographyPalette(guide?.palette)?.colors;
  const camera = buildCinemaPrompt(options?.cinemaConfig);
  const lines = [
    style && `风格：${style.prompt}。`,
    colors && `配色：以 ${colors[0]} 为主色${colors.length > 1 ? `，辅以 ${colors.slice(1).join('、')}` : ''}，用于画面调色与色彩搭配。`,
    composition && `构图：${composition.prompt}。`,
    camera && `相机：${camera}。`,
  ].filter(Boolean);
  return lines.length ? ['【摄影指导】', ...lines].join('\n') : '';
}

export function appendPhotographyPrompt(prompt: string, guidance?: string) {
  if (!guidance || prompt.includes(guidance)) return prompt;
  return prompt.trim() ? `${prompt.trimEnd()}\n\n${guidance}` : guidance;
}
