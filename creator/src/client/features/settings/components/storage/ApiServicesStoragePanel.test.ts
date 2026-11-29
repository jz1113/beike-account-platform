import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { ApiServicesStoragePanel } from './ApiServicesStoragePanel';

const baseProps = (provider: 'oss' | 'qiniu') => ({
  storageEnabled: true,
  setStorageEnabled: vi.fn(),
  storageProvider: provider,
  setStorageProvider: vi.fn(),
  storageAccountId: '',
  setStorageAccountId: vi.fn(),
  storageEndpoint: provider === 'oss' ? 'oss-cn-beijing.aliyuncs.com' : '',
  setStorageEndpoint: vi.fn(),
  storageAccessKeyId: '',
  setStorageAccessKeyId: vi.fn(),
  storageSecretAccessKey: '',
  setStorageSecretAccessKey: vi.fn(),
  showStorageSecret: false,
  setShowStorageSecret: vi.fn(),
  storageBucketName: '',
  setStorageBucketName: vi.fn(),
  storagePublicDomain: '',
  setStoragePublicDomain: vi.fn(),
  storageApiPrefix: 'seedance/',
  setStorageApiPrefix: vi.fn(),
  storageMaterialsPrefix: 'canvas-materials/',
  setStorageMaterialsPrefix: vi.fn(),
  storageZone: 'z2',
  setStorageZone: vi.fn(),
  isTestingStorage: false,
  handleTestStorage: async () => {},
  isMigratingStorage: false,
  setIsMigratingStorage: vi.fn(),
  handleSaveStorageConfig: vi.fn(),
  showToast: vi.fn(),
});

describe('ApiServicesStoragePanel', () => {
  it('renders only Alibaba Cloud OSS and Qiniu Cloud without Cloudinary', () => {
    const ossHtml = renderToStaticMarkup(createElement(ApiServicesStoragePanel, baseProps('oss')));
    expect(ossHtml).toContain('>阿里云 OSS<');
    expect(ossHtml).toContain('>七牛云<');
    expect(ossHtml).not.toContain('Cloudinary');
    expect(ossHtml).toContain('Endpoint');
    expect(ossHtml).toContain('AK ID');
    expect(ossHtml).toContain('AK Secret');
    expect(ossHtml).toContain('autoComplete="off"');
    expect(ossHtml).toContain('autoComplete="new-password"');
    expect(ossHtml).toContain('data-lpignore="true"');

    const qiniuHtml = renderToStaticMarkup(createElement(ApiServicesStoragePanel, baseProps('qiniu')));
    expect(qiniuHtml).toContain('存储区域');
    expect(qiniuHtml).toContain('外链域名');
    expect(qiniuHtml).toContain('Access Key');
    expect(qiniuHtml).toContain('Secret Key');
    expect(qiniuHtml).toContain('华南-广东 (z2)');
    expect(qiniuHtml).toContain('aria-haspopup="listbox"');
    expect(qiniuHtml).not.toContain('<select');
    expect(qiniuHtml).not.toContain('Cloudinary');

    const hanoiHtml = renderToStaticMarkup(createElement(ApiServicesStoragePanel, { ...baseProps('qiniu'), storageZone: 'ap-southeast-2' }));
    expect(hanoiHtml).toContain('亚太-河内 (ap-southeast-2)');
  });
});
