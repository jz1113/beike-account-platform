export const DEPTH_VIDEO_MODEL_ID = 'video-depth-anything' as const;
export const DEPTH_IMAGE_MODEL_ID = 'image-depth-anything' as const;

export const DEPTH_VIDEO_LIMITS = {
  maxDurationSec: 30,
  maxWidthPx: 1280,
  maxDataUrlBytes: 35 * 1024 * 1024,
} as const;

export const DEPTH_IMAGE_LIMITS = {
  maxBytes: 20 * 1024 * 1024,
} as const;

export type DepthVideoStyle = 'mocap' | 'turbo' | 'raw';

export const DEPTH_MODEL_SETUP_COMMAND = 'npm run setup:depth-model';

export type QuickGenMode = 'image' | 'video' | 'depth-image' | 'depth-video' | 'agent' | 'audio' | 'collect';

export function isDepthGenMode(m: QuickGenMode): m is 'depth-image' | 'depth-video' {
  return m === 'depth-image' || m === 'depth-video';
}

const DEPTH_QUALITY_TIERS = ['fast', 'standard', 'high'] as const;
export type DepthQuality = (typeof DEPTH_QUALITY_TIERS)[number];

export function isDepthQuality(value: unknown): value is DepthQuality {
  return typeof value === 'string' && (DEPTH_QUALITY_TIERS as readonly string[]).includes(value);
}
