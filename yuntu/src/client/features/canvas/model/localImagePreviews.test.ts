import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

let localImagePreview: typeof import('./localImagePreviews').localImagePreview;
let acquireLocalImagePreviewUrl: typeof import('./localImagePreviews').acquireLocalImagePreviewUrl;
const jpeg = (contents: string) => new Blob([contents], { type: 'image/jpeg' });
const encoded = (contents: string) => ({ blob: jpeg(contents), width: 4096, height: 3072 });

beforeEach(async () => {
  vi.resetModules();
  ({ localImagePreview, acquireLocalImagePreviewUrl } = await import('./localImagePreviews'));
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('local JPEG previews', () => {
  it('reuses identical bytes across sessions and keeps different bytes separate', async () => {
    const signal = new AbortController().signal;
    const resize = vi.fn().mockResolvedValueOnce(encoded('first')).mockResolvedValueOnce(encoded('second'));
    const first = await localImagePreview(jpeg('aa'), resize, signal);

    expect(await localImagePreview(jpeg('aa'), resize, signal)).toBe(first);
    expect(await localImagePreview(jpeg('ab'), resize, signal)).not.toBe(first);
    expect(resize).toHaveBeenCalledTimes(2);
  });

  it('evicts by encoded bytes and refreshes the order of reused previews', async () => {
    const signal = new AbortController().signal;
    const resize = vi.fn(async () => ({ ...encoded(''), blob: jpeg('a'.repeat(3 * 1024 * 1024)) }));
    const first = await localImagePreview(jpeg('first'), resize, signal);
    const second = await localImagePreview(jpeg('second'), resize, signal);
    expect(await localImagePreview(jpeg('first'), resize, signal)).toBe(first);
    await localImagePreview(jpeg('third'), resize, signal);

    expect(await localImagePreview(jpeg('first'), resize, signal)).toBe(first);
    expect(await localImagePreview(jpeg('second'), resize, signal)).not.toBe(second);
    expect(resize).toHaveBeenCalledTimes(4);
  });

  it('bounds the number of compressed previews even for small images', async () => {
    const signal = new AbortController().signal;
    const resize = vi.fn(async () => encoded('preview'));
    const first = await localImagePreview(jpeg('0'), resize, signal);
    for (let i = 1; i <= 24; i++) await localImagePreview(jpeg(String(i)), resize, signal);

    expect(await localImagePreview(jpeg('0'), resize, signal)).not.toBe(first);
    expect(resize).toHaveBeenCalledTimes(26);
  });

  it('reuses the URL between editors and revokes it after eviction and the last release', async () => {
    const create = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:cached-preview');
    const revoke = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {});
    const signal = new AbortController().signal;
    const resize = async () => encoded('preview');
    const first = (await localImagePreview(jpeg('first'), resize, signal))!;
    const opened = acquireLocalImagePreviewUrl(first);
    opened.release();
    const reopened = acquireLocalImagePreviewUrl((await localImagePreview(jpeg('first'), resize, signal))!);
    expect(reopened.url).toBe(opened.url);
    expect(create).toHaveBeenCalledOnce();
    for (let i = 0; i < 24; i++) await localImagePreview(jpeg(String(i)), resize, signal);
    expect(revoke).not.toHaveBeenCalled();
    reopened.release();
    expect(revoke).toHaveBeenCalledExactlyOnceWith('blob:cached-preview');
  });

  it('revokes a preview URL immediately when the source bypasses the cache', async () => {
    vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:temporary-preview');
    const revoke = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {});
    const lease = acquireLocalImagePreviewUrl(encoded('temporary'));
    lease.release();
    expect(revoke).toHaveBeenCalledExactlyOnceWith('blob:temporary-preview');
  });

  it('lets an editor release an idle preview as soon as it is evicted', async () => {
    vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:idle-preview');
    const revoke = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {});
    const signal = new AbortController().signal;
    const resize = async () => ({ ...encoded(''), blob: jpeg('a'.repeat(4 * 1024 * 1024)) });
    const first = (await localImagePreview(jpeg('first'), resize, signal))!;
    const lease = acquireLocalImagePreviewUrl(first, () => lease.release());
    expect(lease.isCached()).toBe(true);
    await localImagePreview(jpeg('second'), resize, signal);
    await localImagePreview(jpeg('third'), resize, signal);

    expect(lease.isCached()).toBe(false);
    expect(revoke).toHaveBeenCalledExactlyOnceWith('blob:idle-preview');
  });

  it('keeps oversized sources and canceled work out of the reusable cache', async () => {
    const signal = new AbortController().signal;
    const large = new Blob([new Uint8Array(16 * 1024 * 1024 + 1)], { type: 'image/jpeg' });
    const resize = vi.fn(async () => encoded('preview'));
    await localImagePreview(large, resize, signal);
    await localImagePreview(large, resize, signal);
    expect(resize).toHaveBeenCalledTimes(2);

    const controller = new AbortController();
    const cancelResize = vi.fn(async () => {
      controller.abort();
      return encoded('canceled preview');
    });
    await expect(localImagePreview(jpeg('source'), cancelResize, controller.signal)).rejects.toMatchObject({ name: 'AbortError' });
    expect(await localImagePreview(jpeg('source'), resize, signal)).toEqual(encoded('preview'));
    expect(resize).toHaveBeenCalledTimes(3);
  });
});
