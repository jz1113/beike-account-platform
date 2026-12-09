/**
 * 零上层依赖的生图模型静态规格与 ID 特征断言：
 * 供 domain/media/imageCapabilities 与 domain/models/model-adapters 单向共享。
 */

export function sanitizeGptImageModelIdForSize(modelId: string): string {
  const trimmed = modelId.trim();
  const lower = trimmed.toLowerCase();
  if (lower === 'image2-4k') return 'gpt-image-2-4k';
  if (/^gpt-image-2-4k(?:-(?:2k|4k))*$/.test(lower)) return 'gpt-image-2-4k';
  if (/^gpt-image-2-2k(?:-(?:2k|4k))*$/.test(lower)) return 'gpt-image-2-2k';
  return trimmed;
}

export function isDedicated4kModelId(modelId: string): boolean {
  return sanitizeGptImageModelIdForSize(modelId).toLowerCase() === 'gpt-image-2-4k';
}

export function isSuffix2kModelId(modelId: string): boolean {
  return sanitizeGptImageModelIdForSize(modelId).toLowerCase() === 'gpt-image-2-2k';
}

export function imageResolutionRouteBaseId(modelId: string): string | undefined {
  const id = modelId.trim();
  const base = id.replace(/[-_](?:\d+k|\d+px|hd)(?=[-_.]|$)/gi, '');
  if (base === id) return;
  return base.toLowerCase() === 'image2' ? 'gpt-image-2' : base;
}

export const GEMINI_MAX_REFERENCE_IMAGES = 14;

/**
 * Nano Banana Pro / 2 Lite / 2.5 Flash 支持的 10 种标准宽高比
 * @internal 仅供单测使用
 */
export const GEMINI_STANDARD_ASPECT_RATIOS = [
  '1:1',
  '2:3',
  '3:2',
  '3:4',
  '4:3',
  '4:5',
  '5:4',
  '9:16',
  '16:9',
  '21:9',
] as const;

/**
 * Nano Banana 2.1 / 3.1 Flash 支持的 14 种宽高比（新增 1:4, 1:8, 4:1, 8:1）
 * @internal 仅供单测使用
 */
export const GEMINI_EXTENDED_ASPECT_RATIOS = [
  '1:1',
  '1:4',
  '1:8',
  '2:3',
  '3:2',
  '3:4',
  '4:1',
  '4:3',
  '4:5',
  '5:4',
  '8:1',
  '9:16',
  '16:9',
  '21:9',
] as const;

export function isGeminiImageModel(modelId?: string): boolean {
  const id = (modelId || '').trim().toLowerCase();
  if (!id) return false;
  return (
    id.includes('nano-banana') ||
    id.includes('nanobanana') ||
    (id.includes('gemini') && (id.includes('image') || id.includes('banana')))
  );
}

export function isGeminiLiteImageModel(modelId?: string): boolean {
  const id = (modelId || '').trim().toLowerCase();
  return id.includes('flash-lite') || id.includes('banana-2-lite') || id.includes('banana-lite');
}

export function isGeminiLegacy25ImageModel(modelId?: string): boolean {
  const id = (modelId || '').trim().toLowerCase();
  if (id.includes('2.5-flash-image')) return true;
  if (!id.includes('nano-banana') && !id.includes('nanobanana')) return false;
  if (
    id.includes('2.1') ||
    id.includes('3.1') ||
    id.includes('nano-banana-3') ||
    id.includes('pro') ||
    id.includes('lite') ||
    id.includes('-hd') ||
    /-(?:1k|2k|4k)$/i.test(id)
  ) {
    return false;
  }
  return !/nano-banana-2(?:$|-)/.test(id);
}

function geminiSupportsExtendedAspectRatios(modelId?: string): boolean {
  const id = (modelId || '').trim().toLowerCase();
  if (!isGeminiImageModel(id)) return false;
  if (isGeminiLiteImageModel(id) || id.includes('pro') || isGeminiLegacy25ImageModel(id)) return false;
  return id.includes('2.1') || id.includes('3.1-flash') || id.includes('nano-banana-3') || /nano-banana-2(?:$|-)/.test(id);
}

export function geminiSupportedAspectRatios(modelId?: string): readonly string[] {
  return geminiSupportsExtendedAspectRatios(modelId)
    ? GEMINI_EXTENDED_ASPECT_RATIOS
    : GEMINI_STANDARD_ASPECT_RATIOS;
}

export function geminiSupports512px(modelId?: string): boolean {
  const id = (modelId || '').trim().toLowerCase();
  if (id.includes('2.1') || isGeminiLiteImageModel(id) || id.includes('pro') || isGeminiLegacy25ImageModel(id)) {
    return false;
  }
  return id.includes('3.1-flash-image') || /nano-banana-2(?:$|-)/.test(id);
}

export function geminiSupportedResolutions(modelId?: string): ('1K' | '2K' | '4K')[] {
  const id = (modelId || '').trim().toLowerCase();
  if (/(?:-4k|-hd)$/i.test(id)) return ['4K'];
  if (/-2k$/i.test(id)) return ['2K'];
  if (/-1k$/i.test(id) || isGeminiLiteImageModel(id) || isGeminiLegacy25ImageModel(id)) return ['1K'];
  return ['1K', '2K', '4K'];
}

export function geminiSendsImageSize(modelId?: string): boolean {
  if (!isGeminiImageModel(modelId)) return false;
  return !isGeminiLegacy25ImageModel(modelId);
}
