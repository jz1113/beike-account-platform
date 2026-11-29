import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  normalizeStorageProvider,
  normalizeStorageUrl,
  QINIU_ZONES,
  storageConfigError,
  type StorageDraft,
} from './storageValidation';

afterEach(() => {
  vi.unstubAllGlobals();
});

const baseDraft = (overrides: Partial<StorageDraft> = {}): StorageDraft => ({
  provider: 'oss',
  accountId: '',
  endpoint: 'oss-cn-beijing.aliyuncs.com',
  accessKeyId: 'ak-test',
  secretAccessKey: 'sk-test',
  bucketName: 'beike-media',
  publicDomain: '',
  apiPrefix: 'seedance/',
  materialsPrefix: 'canvas-materials/',
  zone: 'z2',
  ...overrides,
});

describe('storageValidation', () => {
  it('only allows oss and qiniu and falls back legacy providers to oss', () => {
    expect(normalizeStorageProvider('oss')).toBe('oss');
    expect(normalizeStorageProvider('qiniu')).toBe('qiniu');
    expect(normalizeStorageProvider('cloudinary')).toBe('oss');
    expect(normalizeStorageProvider('unknown')).toBe('oss');
  });

  it('uses official Qiniu dot-style S3 endpoints across all 8 regions', () => {
    expect(QINIU_ZONES.map(zone => zone.id)).toEqual([
      'z2', 'z0', 'cn-east-2', 'z1', 'na0', 'as0', 'ap-southeast-2', 'ap-southeast-3',
    ]);
    expect(QINIU_ZONES.find(zone => zone.id === 'z2')?.endpoint).toBe('https://s3.cn-south-1.qiniucs.com');
    expect(QINIU_ZONES.find(zone => zone.id === 'z0')?.endpoint).toBe('https://s3.cn-east-1.qiniucs.com');
  });

  it('validates Alibaba Cloud OSS configs and rejects mismatched endpoints', () => {
    expect(storageConfigError(baseDraft())).toBe('');
    expect(storageConfigError(baseDraft({ endpoint: 'oss-accelerate.aliyuncs.com' }))).toContain('Endpoint');
    expect(storageConfigError(baseDraft({ endpoint: 'https://s3.cn-south-1.qiniucs.com' }))).toContain('七牛云');
    expect(storageConfigError(baseDraft({ bucketName: '' }))).toContain('存储桶');
  });

  it('validates Qiniu configs including HTTP/HTTPS test domain URLs', () => {
    expect(normalizeStorageUrl('th1b3suy7.hn-bkt.clouddn.com')).toBe('https://th1b3suy7.hn-bkt.clouddn.com');
    expect(normalizeStorageUrl('http://th1b3suy7.hn-bkt.clouddn.com')).toBe('http://th1b3suy7.hn-bkt.clouddn.com');

    expect(storageConfigError(baseDraft({
      provider: 'qiniu',
      endpoint: '',
      publicDomain: 'th1b3suy7.hn-bkt.clouddn.com',
    }))).toBe('');

    expect(storageConfigError(baseDraft({
      provider: 'qiniu',
      endpoint: '',
      publicDomain: 'http://th1b3suy7.hn-bkt.clouddn.com',
    }))).toBe('');

    expect(storageConfigError(baseDraft({
      provider: 'qiniu',
      endpoint: '',
      publicDomain: '',
    }))).toContain('外链域名');
  });
});
