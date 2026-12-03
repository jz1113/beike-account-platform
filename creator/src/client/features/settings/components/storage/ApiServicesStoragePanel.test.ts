import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { ApiServicesStoragePanel } from './ApiServicesStoragePanel';

const baseProps = (provider: 'tos' | 'oss' | 'qiniu') => ({
  storageEnabled: true,
  setStorageEnabled: vi.fn(),
  storageProvider: provider,
  setStorageProvider: vi.fn(),
  storageAccountId: '',
  setStorageAccountId: vi.fn(),
  storageRegion: 'cn-beijing',
  setStorageRegion: vi.fn(),
  storageEndpoint: provider === 'tos'
    ? 'https://tos-s3-cn-beijing.volces.com'
    : provider === 'oss'
      ? 'oss-cn-beijing.aliyuncs.com'
      : '',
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
  it('renders Volcengine TOS, Alibaba Cloud OSS and Qiniu Cloud without Cloudinary', () => {
    const tosHtml = renderToStaticMarkup(createElement(ApiServicesStoragePanel, baseProps('tos')));
    expect(tosHtml).toContain('>火山引擎 TOS<');
    expect(tosHtml).toContain('所属地域（Region）');
    expect(tosHtml).toContain('华北2-北京 (cn-beijing)');
    expect(tosHtml).toContain('AccessKey ID');
    expect(tosHtml).toContain('SecretAccessKey');

    const ossHtml = renderToStaticMarkup(createElement(ApiServicesStoragePanel, baseProps('oss')));
    expect(ossHtml).toContain('>火山引擎 TOS<');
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
