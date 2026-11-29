import { audienceDimensions } from '@shared/domain/assets/appearanceAudience';

const assetNameOrder = new Intl.Collator('zh-CN', { numeric: true, sensitivity: 'base', ignorePunctuation: true });

export function compareSalesAssetNames(left: string, right: string): number {
  return assetNameOrder.compare(left.trim(), right.trim());
}

export interface SalesAssetCreation {
  referenceImageUrl: string;
  prompt?: string;
  imageUrl?: string;
  promptModel?: string;
  imageModel?: string;
}

export function readSalesAssetCreation(dimensions?: string): SalesAssetCreation | undefined {
  const value = audienceDimensions(audienceDimensions(dimensions).assetCreation);
  if (typeof value.referenceImageUrl !== 'string' || !value.referenceImageUrl.trim()) return undefined;
  return {
    referenceImageUrl: value.referenceImageUrl,
    ...Object.fromEntries(['prompt', 'imageUrl', 'promptModel', 'imageModel'].flatMap((key) =>
      typeof value[key] === 'string' ? [[key, value[key]]] : [])),
  };
}

export const PERSONA_ANGLES = [
  { id: 'front', label: '正面全身', hint: '从头顶到鞋底的正面照' },
  { id: 'side', label: '侧面全身', hint: '左侧 90 度全身照' },
  { id: 'back', label: '背面全身', hint: '背对镜头的全身照' },
  { id: 'face', label: '脸部特写', hint: '正面头肩近景' },
] as const;

export interface AssetViewSet<V extends string> {
  views: Record<V | 'main', string>;
  extraImages: string[];
}
