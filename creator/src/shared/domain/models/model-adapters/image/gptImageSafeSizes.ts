/**
 * comfly gpt-image 尺寸表（Apifox 官方档位：1K / 2K / 4K）
 * @see https://gpt-best.apifox.cn/api-447261009.md
 */

import { sanitizeGptImageModelIdForSize } from '@shared/domain/model-registry/imageModelSpecs';

type GptImageQualityTier = 'low' | 'medium' | 'high';

const DEFAULT_ASPECT_ID = '3:4';

/** Apifox 三档：low=1K, medium=2K(含2048), high=4K(3840/2160) */
const GPT_IMAGE_GATEWAY_SAFE_SIZES: Record<string, Record<GptImageQualityTier, string>> = {
  smart: { low: '1024x1024', medium: '2048x2048', high: '3072x4096' },
  '21:9': { low: '1536x640', medium: '2048x864', high: '3840x1632' },
  '16:9': { low: '1536x864', medium: '2048x1152', high: '3840x2160' },
  '3:2': { low: '1536x1024', medium: '2048x1360', high: '3840x2560' },
  '4:3': { low: '1280x960', medium: '2048x1536', high: '4096x3072' },
  '1:1': { low: '1024x1024', medium: '2048x2048', high: '3072x3072' },
  '3:4': { low: '960x1280', medium: '1536x2048', high: '3072x4096' },
  '2:3': { low: '1024x1536', medium: '1360x2048', high: '2160x3240' },
  '9:16': { low: '864x1536', medium: '1152x2048', high: '2160x3840' },
  '4:5': { low: '1024x1280', medium: '1632x2048', high: '2560x3200' },
  '5:4': { low: '1280x1024', medium: '2048x1632', high: '3200x2560' },
};

/** gpt-image-2-2k 专线：1536 系，避免 2048 触发网关重复追加 -2k */
const GPT_IMAGE_SUFFIX_2K_SIZES: Record<string, string> = {
  smart: '1536x1536',
  '21:9': '1536x640',
  '16:9': '1536x864',
  '3:2': '1536x1024',
  '4:3': '1536x1152',
  '1:1': '1536x1536',
  '3:4': '1536x2048',
  '2:3': '1024x1536',
  '9:16': '1152x2048',
  '4:5': '1280x1600',
  '5:4': '1600x1280',
};

function isKnownAspectId(id?: string): boolean {
  return Boolean(id && id in GPT_IMAGE_GATEWAY_SAFE_SIZES);
}

function resolveGptImageGatewaySize(
  aspectId: string,
  sizeTier: GptImageQualityTier
): string {
  const tier = GPT_IMAGE_GATEWAY_SAFE_SIZES[aspectId] || GPT_IMAGE_GATEWAY_SAFE_SIZES[DEFAULT_ASPECT_ID];
  return tier[sizeTier] || tier.medium;
}

function resolveSizeTierForModel(
  userModelId: string,
  quality: GptImageQualityTier
): GptImageQualityTier {
  const id = sanitizeGptImageModelIdForSize(userModelId).toLowerCase();
  if (id === 'gpt-image-2-4k') return 'high';
  if (id === 'gpt-image-2-2k') return 'medium';
  return quality;
}

/** 按用户选中的 model id 取 Apifox 对齐像素 size */
export function resolveGptImageSizeForModel(
  aspectId: string,
  userModelId: string,
  quality: GptImageQualityTier
): string {
  const resolvedAspect = isKnownAspectId(aspectId) ? aspectId : DEFAULT_ASPECT_ID;
  const id = sanitizeGptImageModelIdForSize(userModelId).toLowerCase();

  if (/gpt-image-1(?:[.-]|$)/.test(id)) {
    const sizes: Record<string, string> = { smart: 'auto', '1:1': '1024x1024', '3:2': '1536x1024', '2:3': '1024x1536' };
    return sizes[resolvedAspect] ?? '1024x1536';
  }
  if (id === 'gpt-image-2-2k') {
    return GPT_IMAGE_SUFFIX_2K_SIZES[resolvedAspect] || GPT_IMAGE_SUFFIX_2K_SIZES[DEFAULT_ASPECT_ID];
  }

  const tier = resolveSizeTierForModel(userModelId, quality);
  return resolveGptImageGatewaySize(resolvedAspect, tier);
}
