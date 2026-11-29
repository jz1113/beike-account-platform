/**
 * 平台「云图」统一算力目录（共享纯内存快照，供前后端同构模型标识与渠道筛选使用）。
 * 注意：仅承载脱敏后的公开模型目录与参考积分单价，严禁写入上游渠道名称、地址或密钥。
 */

export const PLATFORM_PICKER_CHANNEL = '平台算力' as const;
export const CUSTOM_PICKER_CHANNEL = '自配' as const;
export type PlatformPickerChannel = typeof PLATFORM_PICKER_CHANNEL;
export type CustomPickerChannel = typeof CUSTOM_PICKER_CHANNEL;

export function isPlatformPickerProvider(provider?: string | null): boolean {
  const trimmed = (provider || '').trim();
  return trimmed === PLATFORM_PICKER_CHANNEL || trimmed === '云图';
}

const PLATFORM_ROUTE_PREFIX = 'cloud:';

export type PlatformCatalogModality = 'multimodal' | 'image' | 'video' | 'voice';

export interface PlatformRelayCatalogItem {
  modelId: string;
  name: string;
  vendor: string;
  modality: PlatformCatalogModality;
  adapter?: string;
  isThinking?: boolean;
  billing: 'unit' | 'token';
  unit: string;
  points: number;
  priceInPoints: number;
  priceOutPoints: number;
  protocols: string[];
  description?: string;
  badge?: string;
}

const CLOUD_ROUTE_RE = /^cloud:/i;


export function isPlatformCloudRoute(value?: string | null): boolean {
  return typeof value === 'string' && CLOUD_ROUTE_RE.test(value.trim());
}

export function stripPlatformCloudPrefix(value?: string | null): string {
  if (typeof value !== 'string') return '';
  return value.trim().replace(CLOUD_ROUTE_RE, '').trim();
}

export function toPlatformCloudRouteId(modelId: string): string {
  const clean = stripPlatformCloudPrefix(modelId);
  return clean ? `${PLATFORM_ROUTE_PREFIX}${clean}` : '';
}
