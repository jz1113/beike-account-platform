import { t as translate, type Translator } from '@client/shared/i18n';
import { videoModeText } from '@client/shared/i18n/videoModeText';
import { getVideoModelById } from '@shared/domain/media/video';
import { videoDurationOptions, videoModes, videoRatioOptions, videoResolutionLabel, videoResolutionOptions } from '@shared/domain/media/videoCapabilities';
import type { VideoModelCapabilityOption } from "./canvasImageSettings";

export interface VideoModelCapabilities {
  modes: VideoModelCapabilityOption[];
  ratios: string[];
  resolutions: string[];
  durations: number[];
  customDurationBounds?: { min: number; max: number };
  supportsAudio: boolean;
}

export function formatVideoResolutionPill(model: string, res: string, baseUrl?: string): string {
  const label = videoResolutionLabel(model, res, baseUrl);
  return /^(480|512|540|720|768|1080)P$/i.test(label) ? `${label.slice(0, -1)}p` : label;
}

export function resolveVideoModelCapabilities(
  rawModel: string,
  currentMode?: string,
  currentResolution?: string,
  baseUrl?: string,
  t: Translator = translate,
): VideoModelCapabilities {
  const profile = getVideoModelById(rawModel, baseUrl);
  const mode = currentMode || 'omni';
  const modes = videoModes(rawModel, baseUrl).map(item => videoModeText(item, t));
  const supportedRatios = videoRatioOptions(rawModel, mode, baseUrl);
  const ratios = supportedRatios;

  const resolutions = videoResolutionOptions(rawModel, mode, baseUrl) ?? [];
  const durations = videoDurationOptions(rawModel, currentResolution || resolutions[0], mode, baseUrl);
  const customDurationBounds = durations.length > 12 ? { min: durations[0], max: durations[durations.length - 1] } : undefined;
  const supportsAudio = profile?.audioSupport === 'controllable';

  return { modes, ratios, resolutions, durations, customDurationBounds, supportsAudio };
}
