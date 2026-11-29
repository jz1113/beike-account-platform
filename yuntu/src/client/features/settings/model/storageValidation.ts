import { t } from '@client/shared/i18n';

export type StorageProvider = 'oss' | 'qiniu';

export interface StorageDraft {
  provider: StorageProvider;
  accountId: string;
  endpoint: string;
  accessKeyId: string;
  secretAccessKey: string;
  bucketName: string;
  publicDomain: string;
  apiPrefix?: string;
  materialsPrefix?: string;
  zone?: string;
}

export function normalizeStorageProvider(value: string): StorageProvider {
  return value === 'qiniu' ? 'qiniu' : 'oss';
}

export const QINIU_ZONES = [
  { id: 'z2', name: '华南-广东 (z2)', endpoint: 'https://s3.cn-south-1.qiniucs.com' },
  { id: 'z0', name: '华东-浙江 (z0)', endpoint: 'https://s3.cn-east-1.qiniucs.com' },
  { id: 'cn-east-2', name: '华东-浙江2 (cn-east-2)', endpoint: 'https://s3.cn-east-2.qiniucs.com' },
  { id: 'z1', name: '华北-河北 (z1)', endpoint: 'https://s3.cn-north-1.qiniucs.com' },
  { id: 'na0', name: '北美-洛杉矶 (na0)', endpoint: 'https://s3.us-north-1.qiniucs.com' },
  { id: 'as0', name: '亚太-新加坡 (as0)', endpoint: 'https://s3.ap-southeast-1.qiniucs.com' },
  { id: 'ap-southeast-2', name: '亚太-河内 (ap-southeast-2)', endpoint: 'https://s3.ap-southeast-2.qiniucs.com' },
  { id: 'ap-southeast-3', name: '亚太-胡志明 (ap-southeast-3)', endpoint: 'https://s3.ap-southeast-3.qiniucs.com' },
] as const;

export function normalizeStorageUrl(value: string): string {
  const trimmed = value.trim();
  if (!trimmed) return '';
  if (/^https?:\/\//i.test(trimmed)) return trimmed;
  return `https://${trimmed}`;
}

function validHttpUrl(value: string) {
  try {
    const url = new URL(normalizeStorageUrl(value));
    return ['http:', 'https:'].includes(url.protocol) && Boolean(url.hostname) &&
      !url.username && !url.password && !url.search && !url.hash;
  } catch { return false; }
}

export function storageProviderError(provider: string, endpoint: string) {
  if (provider === 'qiniu') return '';
  if (!validHttpUrl(endpoint)) return t('serviceErrors.storageEndpoint');
  const host = new URL(normalizeStorageUrl(endpoint)).hostname.toLowerCase();
  if (/(^|\.)myqcloud\.com$/.test(host)) {
    return t('serviceErrors.storageMismatch', { provider: '阿里云 OSS', actual: 'Tencent COS' });
  }
  if (/(^|\.)(qiniucs|qiniup|clouddn)\.com$/.test(host)) {
    return t('serviceErrors.storageMismatch', { provider: '阿里云 OSS', actual: '七牛云' });
  }
  if (/^oss-(?:accelerate|accelerate-overseas)\.aliyuncs\.com$/.test(host)) {
    return t('serviceErrors.ossRegionEndpoint');
  }
  return '';
}

export function storageConfigError(config: StorageDraft) {
  if (config.provider === 'qiniu') {
    if (!config.bucketName.trim()) return t('serviceErrors.qiniuBucket');
    if (!config.publicDomain.trim()) return t('serviceErrors.qiniuDomain');
    if (!validHttpUrl(config.publicDomain)) return t('serviceErrors.qiniuDomainInvalid');
    if (!config.accessKeyId.trim() || !config.secretAccessKey.trim()) return t('serviceErrors.qiniuKeys');
    return '';
  }

  const endpointError = storageProviderError(config.provider, config.endpoint);
  if (endpointError) return endpointError;
  if (!config.bucketName.trim()) return t('serviceErrors.storageBucket');
  if (!config.accessKeyId.trim() || !config.secretAccessKey.trim()) return t('serviceErrors.storageKeys');
  if (config.publicDomain.trim() && !validHttpUrl(config.publicDomain)) return t('serviceErrors.publicDomainInvalid');
  return '';
}
