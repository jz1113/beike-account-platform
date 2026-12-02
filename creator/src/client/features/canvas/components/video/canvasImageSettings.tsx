import { imageAspectChoices, imageCapabilities, imageOutputTier } from '@shared/domain/media/imageCapabilities';
import { getGatewayClientBaseUrl, getModelCredentials } from '@client/shared/api/gatewayClient';
import type { CanvasNode } from '../../model/types';

interface ImageResolutionOption { id: string; short: string; label: string }
interface ImageQualityTierOption { id: 'max' | 'xhigh' | 'high' | 'medium' | 'low'; label: string }
interface ImageModelCapabilities {
  resolutions: ImageResolutionOption[];
  qualities: ImageQualityTierOption[];
  supportsBackground: boolean;
  supportsCustomSize: boolean;
  supportsLora: boolean;
  loraBaseUrl?: string;
  ratios: string[];
}

export function resolveImageModelCapabilities(model = 'gpt-image-2', selection = model): ImageModelCapabilities {
  const credentials = getModelCredentials(selection);
  const base = getGatewayClientBaseUrl(selection);
  const caps = imageCapabilities(model, credentials.protocol, base);
  const supportsCustomSize = Boolean(caps.supportsCustomSize);
  const supportsBackground = Boolean(caps.supportsTransparentBackground);
  const supportsLora = Boolean(caps.supportsLora);
  const ratios = imageAspectChoices(caps);
  const resolutions: ImageResolutionOption[] = caps.resolutions.map(size => ({ id: imageOutputTier(size), short: size, label: size }));
  if (supportsCustomSize) resolutions.push({ id: 'custom', short: '自定义', label: '自定义尺寸' });
  const labels = { max: '最高', xhigh: '极高', high: '高', medium: '中', low: '低' };
  const qualities = [...(caps.qualities ?? [])].reverse().map(id => ({ id, label: labels[id] }));
  return { resolutions, qualities, supportsBackground, supportsCustomSize, supportsLora, loraBaseUrl: base, ratios: supportsCustomSize ? [...ratios, 'custom'] : ratios };
}

export function resolveCanvasImageConfig<T extends Pick<VideoConfig, 'aspect' | 'quality' | 'generationQuality' | 'backgroundMode'>>(
  config: T, model: string, selection = model,
): T {
  const caps = resolveImageModelCapabilities(model, selection);
  const requested = config.aspect === 'auto' ? 'smart' : config.aspect;
  const aspect = caps.ratios.includes(requested) ? requested : caps.ratios.includes('3:4') ? '3:4' : caps.ratios[0];
  const savedResolution = caps.resolutions.find(item => item.id === config.quality || item.short === config.quality);
  const quality = aspect === 'custom' ? 'custom' : savedResolution && savedResolution.id !== 'custom'
    ? savedResolution.id
    : caps.resolutions.find(item => item.id === 'medium')?.id
      ?? caps.resolutions.filter(item => item.id !== 'custom').at(-1)?.id
      ?? (config.quality === 'custom' ? 'medium' : config.quality);
  return {
    ...config, aspect, quality,
    generationQuality: caps.qualities.length
      ? caps.qualities.find(item => item.id === config.generationQuality)?.id ?? 'high'
      : undefined,
    backgroundMode: config.backgroundMode === 'transparent' && !caps.supportsBackground ? undefined : config.backgroundMode,
  };
}

export interface VideoModelCapabilityOption { id: string; label: string; desc?: string }

export type VideoConfig = NonNullable<CanvasNode['drawing']>;
