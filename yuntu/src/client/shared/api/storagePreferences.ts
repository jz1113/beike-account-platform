


export interface ClientStorageConfig {
  enabled: boolean;
  persistResults: boolean;
  provider: 'oss' | 'qiniu';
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


/** 读取设置页保存在本机的对象存储配置。storage_enabled 表示全局素材与成品上传。 */
export function readClientStorageConfig(): ClientStorageConfig {
  const read = (key: string, fallback = '') => {
    try { return localStorage.getItem(key) || fallback; } catch { return fallback; }
  };
  const provider = read('storage_provider');
  const enabled = read('storage_enabled') === 'true';
  return {
    enabled,
    persistResults: enabled,
    provider: provider === 'qiniu' ? 'qiniu' : 'oss',
    accountId: read('storage_account_id'),
    endpoint: read('storage_endpoint'),
    accessKeyId: read('storage_access_key_id'),
    secretAccessKey: read('storage_secret_access_key'),
    bucketName: read('storage_bucket_name'),
    publicDomain: read('storage_public_domain'),
    apiPrefix: read('storage_api_prefix', 'seedance/'),
    materialsPrefix: read('storage_materials_prefix', 'canvas-materials/'),
    zone: read('storage_zone', 'z2'),
  };
}


export function storageConfigHeaders(): Record<string, string> {
  // HTTP headers must stay in the byte range; JSON escapes preserve Unicode prefixes.
  const config = JSON.stringify(readClientStorageConfig()).replace(/[\u007f-\uffff]/g,
    (character) => `\\u${character.charCodeAt(0).toString(16).padStart(4, '0')}`);
  return { 'x-storage-config': config };
}