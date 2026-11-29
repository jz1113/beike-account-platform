import { portraitTextureEnabled } from './canvasPortraitTexture';
import type { CanvasNode } from '@client/features/canvas/model/types';

export function fitCanvasVideoSize(width: number, height: number, longestSide: number) {
  return width >= height
    ? { width: longestSide, height: Math.max(1, longestSide * height / width) }
    : { width: Math.max(1, longestSide * width / height), height: longestSide };
}

function customDimensions(node: CanvasNode) {
  if (node.drawing?.aspect !== 'custom') return;
  const width = node.drawing.customWidth || 1024;
  const height = node.drawing.customHeight || 1024;
  if (Number.isFinite(width) && width > 0 && Number.isFinite(height) && height > 0) return [width, height];
}

/** 为预览、标题、连线锚点和画布边界提供统一几何尺寸。 */
export function drawingGeometry(node: CanvasNode) {
  const video = node.generationKind === 'video';
  const fallback = video ? 16 / 9 : 1;
  const [width, height] = customDimensions(node) ?? (node.drawing?.aspect || '').split(':').map(Number);
  const selectedRatio = Number.isFinite(width) && Number.isFinite(height) && width > 0 && height > 0 ? width / height : fallback;
  const hasResult = Boolean(node.imageUrl || node.videoUrl);
  const resultRatio = node.resultWidth && node.resultHeight ? node.resultWidth / node.resultHeight : 0;
  const hasResultRatio = hasResult && Number.isFinite(resultRatio) && resultRatio > 0;
  const ratio = hasResultRatio ? resultRatio : selectedRatio;
  if (node.drawingManuallySized && Number.isFinite(node.width) && node.width > 0) {
    const displayRatio = hasResult && !hasResultRatio && Number.isFinite(node.height) && node.height > 0
      ? node.width / node.height : ratio;
    return { width: node.width, height: Math.max(1, Math.round(node.width / displayRatio)) };
  }
  // Existing results retain their actual dimensions when next-generation settings change.
  if (!hasResult && node.studioSubType === 'motion-control') return { width: 250, height: 250 };
  if (
    !hasResult &&
    (portraitTextureEnabled(node) ||
      node.specialized?.operation?.startsWith('skill:'))
  ) {
    return { width: 540, height: 304 };
  }
  if (!hasResult && Math.abs(ratio - 1) < 0.01) {
    return { width: 250, height: 250 };
  }
  if (!hasResult && Math.abs(ratio - 16 / 9) < 0.02) {
    return { width: 444, height: 250 };
  }
  if (!hasResult && Math.abs(ratio - 9 / 16) < 0.02) {
    return { width: 250, height: 444 };
  }
  const longestSide = video ? 444 : 250;
  return ratio >= 1
    ? { width: longestSide, height: Math.round(longestSide / ratio) }
    : { width: Math.round(longestSide * ratio), height: longestSide };
}

export function calculateDisplayResolution(node: CanvasNode, autoLabel: string) {
  if (node.type === 'drawing') {
    if ((node.imageUrl || node.videoUrl) && node.resultWidth && node.resultHeight) {
      return `${node.resultWidth} × ${node.resultHeight}`;
    }
    if (node.status === 'generating' && node.generationSize) {
      return node.generationSize.replace(/[x*]/, ' × ');
    }
    const dimensions = customDimensions(node);
    if (dimensions) return dimensions.join(' × ');
    const aspect = node.drawing?.aspect || (node.generationKind === 'video' ? '16:9' : '1:1');
    return aspect === 'smart' || aspect === 'auto' ? autoLabel : aspect.replace(':', ' : ');
  }
  if (node.resultWidth && node.resultHeight) return `${node.resultWidth} × ${node.resultHeight}`;
  return '';
}
