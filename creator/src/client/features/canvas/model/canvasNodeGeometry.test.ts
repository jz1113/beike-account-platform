import { describe, expect, it } from 'vitest';
import type { CanvasNode } from './types';
import { calculateDisplayResolution, drawingGeometry } from './canvasNodeGeometry';
import { nodeBounds } from './canvasGraph';

const custom: CanvasNode = {
  id: 'custom', type: 'drawing', x: 10, y: 20, width: 250, height: 250, createdAt: 1,
  drawing: { model: 'gpt-image-2', aspect: 'custom', customWidth: 1024, customHeight: 2048, quality: 'custom', count: 1, references: [] },
};

describe('canvas drawing display geometry', () => {
  it('uses explicit custom pixels for the preview, its bounds and its dimension label', () => {
    expect(drawingGeometry(custom)).toEqual({ width: 125, height: 250 });
    expect(nodeBounds(custom)).toEqual({ x: 72.5, y: 20, width: 125, height: 250 });
    expect(calculateDisplayResolution(custom, 'Auto')).toBe('1024 × 2048');
    const smart = { ...custom, drawing: { ...custom.drawing!, aspect: 'smart' } };
    expect(drawingGeometry(smart)).toEqual({ width: 250, height: 250 });
    expect(calculateDisplayResolution(smart, '自适应')).toBe('自适应');
  });

  it('uses returned pixels even when the next draft has a different aspect', () => {
    const result = { ...custom, imageUrl: '/result', resultWidth: 1500, resultHeight: 1000 };
    expect(drawingGeometry(result)).toEqual({ width: 250, height: 167 });
    expect(calculateDisplayResolution(result, 'Auto')).toBe('1500 × 1000');
    expect(drawingGeometry({ ...result, drawingManuallySized: true, width: 600 })).toEqual({ width: 600, height: 400 });
    expect(drawingGeometry({ ...result, resultWidth: undefined, drawingManuallySized: true, width: 600, height: 450 }))
      .toEqual({ width: 600, height: 450 });
  });

  it('keeps the layout of special-purpose empty cards', () => {
    expect(drawingGeometry({ ...custom, title: '人像质感调节' })).toEqual({ width: 540, height: 304 });
    expect(drawingGeometry({ ...custom, studioSubType: 'motion-control' })).toEqual({ width: 250, height: 250 });
  });
});
