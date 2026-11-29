import { afterEach, describe, expect, it, vi } from 'vitest';
import { findLoadedImagePreview } from './mediaHelper';

const getDerivedMock = vi.hoisted(() => vi.fn());
vi.mock('@client/shared/media/idbMediaCache', () => ({
  getDerived: getDerivedMock,
  putDerived: vi.fn(async () => undefined),
}));

afterEach(() => {
  vi.unstubAllGlobals();
  getDerivedMock.mockReset();
});

describe('media preview reuse and lightweight download verification', () => {
  it('picks the highest-resolution decoded image in document.images and identifies thumbnails', () => {
    vi.stubGlobal('document', {
      baseURI: 'https://app.example.com/library',
      images: [
        {
          complete: false,
          naturalWidth: 1024,
          naturalHeight: 1024,
          src: 'https://app.example.com/storage/generated/images/hero.png',
        },
        {
          complete: true,
          naturalWidth: 0,
          naturalHeight: 0,
          src: 'https://app.example.com/storage/generated/images/hero.png',
        },
        {
          complete: true,
          naturalWidth: 320,
          naturalHeight: 240,
          src: 'https://app.example.com/storage/generated/images/hero.png?thumb=1&w=320',
        },
        {
          complete: true,
          naturalWidth: 480,
          naturalHeight: 360,
          currentSrc: 'https://app.example.com/api/system/proxy-image?url=https%3A%2F%2Fcdn.example.com%2Fremote.png&w=480',
          src: '',
        },
      ],
    });

    const localThumb = findLoadedImagePreview('/storage/generated/images/hero.png');
    expect(localThumb).toEqual({
      src: 'https://app.example.com/storage/generated/images/hero.png?thumb=1&w=320',
      width: 320,
      height: 240,
      isThumbnail: true,
    });

    const proxiedThumb = findLoadedImagePreview('https://cdn.example.com/remote.png');
    expect(proxiedThumb).toEqual({
      src: 'https://app.example.com/api/system/proxy-image?url=https%3A%2F%2Fcdn.example.com%2Fremote.png&w=480',
      width: 480,
      height: 360,
      isThumbnail: true,
    });
  });

  it('verifies cached blob readability using a 1-byte slice instead of reading the whole buffer', async () => {
    const baseBlob = new Blob([new Uint8Array(4096)], { type: 'image/png' });
    const fullArrayBufferSpy = vi.spyOn(baseBlob, 'arrayBuffer');
    const sliceSpy = vi.spyOn(baseBlob, 'slice');
    getDerivedMock.mockResolvedValueOnce(baseBlob);

    const { fetchMediaBlob } = await import('./downloadMedia');
    const fetched = await fetchMediaBlob('https://cdn.example.com/cached-image.png');

    expect(fetched).toBe(baseBlob);
    expect(fullArrayBufferSpy).not.toHaveBeenCalled();
    expect(sliceSpy).toHaveBeenCalledWith(0, 1);
  });
});
