import { describe, expect, it } from 'vitest';
import { normalizeImageUrlToStandardJpg } from '../media/imageUrls';
import {
  collectedProductImageIdentity,
  normalizeCollectedProductImage,
  normalizeCollectedProductImages,
  parseCollectedProductImage,
} from './productImages';

const image = (name: string) => `https://cdn.example.com/${name}.jpg`;

describe('normalizeCollectedProductImages', () => {
  it('merges every alias and preserves uncategorized images without changing known roles', () => {
    expect(normalizeCollectedProductImages({
      product: {
        mainImages: [image('main')], skuImages: [image('sku')],
        detailImages: [image('detail')], descImages: [image('detail2')],
        images: [image('main'), image('sku'), image('detail'), image('extra')],
      },
      images: { main: [image('main2')], skus: [image('sku2')], details: [image('detail3')] },
    })).toEqual({
      mainImgs: [image('main'), image('main2'), image('extra')],
      skuImgs: [image('sku'), image('sku2')], descImgs: [image('detail'), image('detail2'), image('detail3')],
      allImgs: ['main', 'main2', 'extra', 'sku', 'sku2', 'detail', 'detail2', 'detail3'].map(image), coverImg: image('main'),
    });
  });

  it('does not promote a cover or flattened fallback that is already a SKU/detail image', () => {
    const result = normalizeCollectedProductImages({ product: {
      picUrl: image('sku'), images: [image('sku'), image('detail')], skuImages: [image('sku')], detailImages: [image('detail')],
    } });
    expect(result.mainImgs).toEqual([]);
    expect(result.skuImgs).toEqual([image('sku')]);
    expect(result.allImgs).toEqual([image('sku'), image('detail')]);
    expect(result.coverImg).toBe(image('sku'));
  });

  it('selects the best source globally while keeping first category and position', () => {
    const signed = 'https://img14.360buyimg.com/n1/jfs/t1/a.jpg?sign=a%2Fb';
    const high = 'https://img10.360buyimg.com/pcpubliccms/s1440x1440_jfs/t1/a.jpg';
    const result = normalizeCollectedProductImages({ product: { mainImages: [signed], skuImages: ['jfs/t1/a.jpg'], descImages: [high] } });
    expect(result.mainImgs).toEqual([high]);
    expect(result.skuImgs).toEqual([]);
    expect(result.descImgs).toEqual([]);
  });

  it('keeps the first category even if its thumbnail is replaced by a signed high-resolution candidate', () => {
    const low = 'https://img14.360buyimg.com/n5/jfs/t1/a.webp?sign=low';
    const high = 'https://img12.360buyimg.com/n0/s1200x1200_jfs/t1/a.webp?sign=high%2fb&part=+&part=%20';
    const result = normalizeCollectedProductImages({ product: { mainImages: [low], skuImages: [high] } });
    expect(result.mainImgs).toEqual([high]);
    expect(result.skuImgs).toEqual([]);
  });

  it('keeps all 80 images and is idempotent across repeated cleaning', () => {
    const urls = Array.from({ length: 80 }, (_, index) => image(String(index)));
    const result = normalizeCollectedProductImages({ product: { mainImages: urls } });
    expect(result.allImgs).toEqual(urls);
    expect(normalizeCollectedProductImages({ product: { mainImages: result.mainImgs, skuImages: result.skuImgs, detailImages: result.descImgs, images: result.allImgs, picUrl: result.coverImg } })).toEqual(result);
  });

  it('accepts stored legacy image groups and protocol-relative links', () => {
    const result = normalizeCollectedProductImages({ product: { detailUrls: JSON.stringify({ main: ['//cdn.example.com/m.jpg'], skus: [image('s')], details: [image('d')] }) } });
    expect(result.allImgs).toEqual([image('m'), image('s'), image('d')]);
  });
});

const jd = 'https://img10.360buyimg.com/pcpubliccms/s1440x1440_jfs/t1/product.jpg';

describe('collected product image URLs', () => {
  it.each([
    ['//img14.360buyimg.com/n0/s60x60_jfs/t1/product.jpg!q70', jd],
    ['jfs/t1/product.jpg', jd],
    ['https://img13.360buyimg.com/n1/jfs/t1/product.jpg.dpg.webp', jd],
    ['https://img.alicdn.com/imgextra/a.jpg_60x60.jpg_.webp', 'https://img.alicdn.com/imgextra/a.jpg'],
    ['https://img.alicdn.com/imgextra/a.png_300x300.jpg', 'https://img.alicdn.com/imgextra/a.png'],
    ['https://cdn.example.com/native.webp', 'https://cdn.example.com/native.webp'],
    ['https://img10.360buyimg.com/jfs/t1/native.webp', 'https://img10.360buyimg.com/pcpubliccms/s1440x1440_jfs/t1/native.webp'],
    ['https://img.pddpic.com/native.webp', 'https://img.pddpic.com/native.webp'],
    ['https://img14.360buyimg.com/n0/s2000x2000_jfs/t1/product.jpg', 'https://img14.360buyimg.com/n0/s2000x2000_jfs/t1/product.jpg'],
    ['https://img.alicdn.com/a.jpg_80x80q90.jpg?sign=x', ''],
    ['https://img.alicdn.com/a.jpg_80x80.unrecognized', ''],
    ['https://img.alicdn.com/a.jpg_80x80q90.jpg', 'https://img.alicdn.com/a.jpg'],
    ['https://cdn.example.com/a-80x80.jpg', ''],
    ['https://example.com/s60x60/a.jpg', ''],
    ['https://example.com/a.jpg?width=60&height=60', ''],
    ['https://item.jd.com/1234567.html', ''],
    ['https://example.com/video.mp4', ''],
    ['https://example.com/blank.gif', ''],
    ['javascript:alert(1)', ''],
  ])('normalizes %s safely', (source, expected) => {
    expect(normalizeCollectedProductImage(source)).toBe(expected);
  });

  it('keeps every byte of signed addresses', () => {
    const source = 'https://img14.360buyimg.com/n1/jfs/t1/product.jpg?sign=a%2fb+Z&expires=9#keep';
    expect(normalizeCollectedProductImage(source)).toBe(source);
    expect(collectedProductImageIdentity(source)).toBe(collectedProductImageIdentity(jd));
    expect(normalizeCollectedProductImage('https://img14.360buyimg.com/n1/s60x60_jfs/t1/product.jpg?sign=x')).toBe('');
  });

  it.each([
    ['https://img14.360buyimg.com/n5/jfs/t1/a.webp?sign=x', true],
    ['https://img12.360buyimg.com/n0/s1200x1200_jfs/t1/a.webp?sign=x', false],
    ['https://cdn.example.com/a.jpg?imageView2/1/w/80/h/80&sign=x', true],
    ['https://cdn.example.com/a.jpg?x-oss-process=image/resize,w_80,h_80&Signature=x', true],
    ['https://cdn.example.com/a.jpg?w=80&sign=x', true],
  ])('matches Go thumbnail classification for %s', (source, small) => {
    expect(parseCollectedProductImage(source)).toMatchObject({ url: source, small });
  });

  it('preserves empty trailing queries', () => {
    const source = 'https://img14.360buyimg.com/n0/jfs/t1/a.webp?';
    expect(normalizeCollectedProductImage(source)).toBe(source);
  });

  it('does not merge unknown CDN query variants', () => {
    expect(collectedProductImageIdentity('https://cdn.example.com/a.jpg?variant=1'))
      .not.toBe(collectedProductImageIdentity('https://cdn.example.com/a.jpg?variant=2'));
  });

  it('preserves high-resolution and signed URLs during downstream rendering', () => {
    for (const source of [
      'https://img14.360buyimg.com/n0/s2000x2000_jfs/t1/product.jpg',
      'https://img14.360buyimg.com/n0/jfs/t1/a.webp?',
      'https://img.alicdn.com/a.jpg_unknown.webp',
    ]) expect(normalizeImageUrlToStandardJpg(source)).toBe(source);
  });

  it('does not change native formats during downstream rendering', () => {
    for (const source of ['https://img10.360buyimg.com/jfs/t1/a.webp', 'https://img.alicdn.com/a.webp', 'https://img.pddpic.com/a.webp']) {
      expect(normalizeImageUrlToStandardJpg(source)).toMatch(/\.webp$/);
    }
  });
});
