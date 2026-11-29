import { afterEach, expect, it, vi } from 'vitest';
import { formatMarkerCoordinateTag, renderSmartEditComposite } from './smartEditRenderer';

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it('downscales oversized composite exports to 1600px JPEG and releases offscreen pixel buffers', async () => {
  const canvasMock = {
    width: 0,
    height: 0,
    getContext: vi.fn(() => ({
      fillStyle: '',
      strokeStyle: '',
      lineWidth: 1,
      lineCap: 'round',
      lineJoin: 'round',
      fillRect: vi.fn(),
      drawImage: vi.fn(),
      save: vi.fn(),
      restore: vi.fn(),
      beginPath: vi.fn(),
      ellipse: vi.fn(),
      stroke: vi.fn(),
    })),
    toDataURL: vi.fn(() => 'data:image/jpeg;base64,compressed'),
  };
  vi.stubGlobal('document', { createElement: vi.fn(() => canvasMock) });
  vi.stubGlobal('Image', class {
    crossOrigin = '';
    naturalWidth = 4000;
    naturalHeight = 3000;
    onload: (() => void) | null = null;
    onerror: (() => void) | null = null;
    set src(_value: string) {
      this.onload?.();
    }
  });

  const exported = await renderSmartEditComposite({
    imageUrl: '/storage/local/source.png',
    allElements: [{ id: 'c1', type: 'circle', color: '#e51739', lineWidth: 4, startX: 10, startY: 10, endX: 80, endY: 80 }],
    naturalSize: { width: 4000, height: 3000 },
    stageSize: { width: 800, height: 600 },
  });

  expect(exported).toEqual({ dataUrl: 'data:image/jpeg;base64,compressed', width: 1600, height: 1200 });
  expect(canvasMock.toDataURL).toHaveBeenCalledWith('image/jpeg', 0.88);
  expect(canvasMock.width).toBe(0);
  expect(canvasMock.height).toBe(0);
});

it('formats Jimeng point and bbox marker coordinate tags within 0..999', () => {
  expect(formatMarkerCoordinateTag({ id: 'm1', type: 'marker', x: 250, y: 500 }, 500, 1000)).toBe('<point>500 500</point>');
  expect(formatMarkerCoordinateTag({ id: 'm2', type: 'marker', x: 400, y: 800, endX: 100, endY: 200 }, 1000, 1000))
    .toBe('<bbox>100 200 400 799</bbox>');
});
