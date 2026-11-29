import { requestCreatorAdminJson } from '@/services/creatorAdminApi';
import {
  CloudServerOutlined,
  CloudUploadOutlined,
  DatabaseOutlined,
  DesktopOutlined,
  FolderOpenOutlined,
  KeyOutlined,
  SaveOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Form,
  Input,
  Radio,
  Select,
  Switch,
  theme,
} from 'antd';
import React, { useState } from 'react';
import styles from './AiCloudStoragePanel.module.css';

type StorageProviderKind = 'oss' | 'qiniu';

const QINIU_ZONE_OPTIONS = [
  {
    label: '华东-浙江 (z0)',
    value: 'z0',
    endpoint: 'https://upload.qiniup.com',
  },
  {
    label: '华东-浙江2 (cn-east-2)',
    value: 'cn-east-2',
    endpoint: 'https://upload-cn-east-2.qiniup.com',
  },
  {
    label: '华北-河北 (z1)',
    value: 'z1',
    endpoint: 'https://upload-z1.qiniup.com',
  },
  {
    label: '华南-广东 (z2)',
    value: 'z2',
    endpoint: 'https://upload-z2.qiniup.com',
  },
  {
    label: '北美 (na0)',
    value: 'na0',
    endpoint: 'https://upload-na0.qiniup.com',
  },
  {
    label: '东南亚-新加坡 (as0)',
    value: 'as0',
    endpoint: 'https://upload-as0.qiniup.com',
  },
];

interface StorageFormValues {
  enabled: boolean;
  provider: StorageProviderKind;
  endpoint: string;
  bucketName: string;
  publicDomain: string;
  accessKeyId: string;
  secretAccessKey: string;
  apiPrefix: string;
  materialsPrefix: string;
  zone: string;
}

function readInitialStorageValues(): StorageFormValues {
  if (typeof window === 'undefined') {
    return {
      enabled: false,
      provider: 'oss',
      endpoint: '',
      bucketName: '',
      publicDomain: '',
      accessKeyId: '',
      secretAccessKey: '',
      apiPrefix: 'seedance/',
      materialsPrefix: 'canvas-materials/',
      zone: 'z2',
    };
  }
  const read = (k: string, fb = '') => {
    try { return localStorage.getItem(k) || fb; }
    catch { return fb; }
  };
  return {
    enabled: read('storage_enabled') === 'true',
    provider: read('storage_provider') === 'qiniu' ? 'qiniu' : 'oss',
    endpoint: read('storage_endpoint'),
    bucketName: read('storage_bucket_name'),
    publicDomain: read('storage_public_domain'),
    accessKeyId: read('storage_access_key_id'),
    secretAccessKey: read('storage_secret_access_key'),
    apiPrefix: read('storage_api_prefix', 'seedance/'),
    materialsPrefix: read('storage_materials_prefix', 'canvas-materials/'),
    zone: read('storage_zone', 'z2'),
  };
}

export const AiCloudStoragePanel: React.FC = () => {
  const { message } = App.useApp();
  const { token } = theme.useToken();
  const [form] = Form.useForm<StorageFormValues>();
  const [initialValues] = useState(readInitialStorageValues);
  const provider = Form.useWatch('provider', form) ?? initialValues.provider;
  const [testing, setTesting] = useState(false);

  const persistValues = (values: StorageFormValues) => {
    const entries = Object.entries({
      storage_provider: values.provider,
      storage_endpoint: values.endpoint || '',
      storage_bucket_name: values.bucketName || '',
      storage_public_domain: values.publicDomain || '',
      storage_access_key_id: values.accessKeyId || '',
      storage_secret_access_key: values.secretAccessKey || '',
      storage_api_prefix: values.apiPrefix || 'seedance/',
      storage_materials_prefix: values.materialsPrefix || 'canvas-materials/',
      storage_zone: values.zone || 'z2',
      storage_enabled: String(Boolean(values.enabled)),
    });
    const saved: [string, string | null][] = [];
    try {
      for (const [key, value] of entries) {
        const before = localStorage.getItem(key);
        localStorage.setItem(key, value.trim());
        saved.push([key, before]);
      }
    } catch (error) {
      for (const [key, before] of saved.reverse()) {
        if (before === null) localStorage.removeItem(key);
        else localStorage.setItem(key, before);
      }
      throw error;
    }
    window.dispatchEvent(new Event('beike:storage-config-changed'));
  };

  const handleSave = (values: StorageFormValues) => {
    try {
      persistValues(values);
      message.success('云端存储配置已保存');
    } catch {
      message.error('浏览器未能保存存储配置，请检查可用空间和存储权限');
    }
  };

  const handleTest = async () => {
    const values = form.getFieldsValue();
    const zoneOpt = QINIU_ZONE_OPTIONS.find((z) => z.value === values.zone);
    const endpoint =
      values.provider === 'qiniu'
        ? zoneOpt?.endpoint || QINIU_ZONE_OPTIONS[3].endpoint
        : (values.endpoint || '').trim();
    setTesting(true);
    try {
      const res = await requestCreatorAdminJson<{success?: boolean}>('/api/assets/storage/test', {
        method: 'POST',
        body: JSON.stringify({
          config: {
            provider: values.provider,
            endpoint,
            bucketName: (values.bucketName || '').trim(),
            publicDomain: (values.publicDomain || '').trim(),
            accessKeyId: (values.accessKeyId || '').trim(),
            secretAccessKey: (values.secretAccessKey || '').trim(),
            apiPrefix: (values.apiPrefix || 'seedance/').trim(),
            materialsPrefix: (
              values.materialsPrefix || 'canvas-materials/'
            ).trim(),
            zone: (values.zone || 'z2').trim(),
            enabled: true,
            persistResults: false,
          },
        }),
      });
      if (!res.success) throw new Error('未收到存储测试结果');
      message.success('对象存储连通性与上传权限测试通过');
    } catch (err) {
      message.error(err instanceof Error ? err.message : '存储连通探测失败');
    } finally {
      setTesting(false);
    }
  };

  return (
    <section
      className={styles.workspace}
      aria-labelledby="cloud-storage-heading"
      style={{
        '--storage-border': token.colorBorderSecondary,
        '--storage-secondary': token.colorTextSecondary,
        '--storage-accent': token.colorPrimary,
        '--storage-accent-bg': token.colorPrimaryBg,
        '--storage-subtle': token.colorFillQuaternary,
      } as React.CSSProperties}
    >
      <Form
        form={form}
        layout="vertical"
        variant="outlined"
        autoComplete="off"
        initialValues={initialValues}
        onFinish={handleSave}
        className={styles.form}
      >
        <header className={styles.header}>
          <span className={styles.cloudMark} aria-hidden><CloudServerOutlined /></span>
          <div className={styles.intro}>
            <h2 id="cloud-storage-heading">云端存储</h2>
            <p>将画布素材和生成结果上传到对象存储。</p>
          </div>
          <div className={styles.toggle}>
            <label htmlFor="cloud-storage-enabled">自动上传</label>
            <Form.Item name="enabled" valuePropName="checked" noStyle>
              <Switch id="cloud-storage-enabled" aria-label="自动上传" />
            </Form.Item>
          </div>
        </header>

        <div className={styles.sections}>
          <section className={styles.location} aria-labelledby="cloud-location">
            <div className={styles.sectionHeader}>
              <h3 id="cloud-location"><DatabaseOutlined aria-hidden />存储位置</h3>
              <Form.Item name="provider" noStyle>
                <Radio.Group
                  className={styles.providers}
                  aria-label="存储服务商"
                  optionType="button"
                  options={[
                    { value: 'oss', label: '阿里云 OSS / S3 兼容' },
                    { value: 'qiniu', label: '七牛云 Kodo' },
                  ]}
                />
              </Form.Item>
            </div>
            <div className={styles.locationFields}>
              <Form.Item className={styles.field} label="存储空间（Bucket）" name="bucketName">
                <Input placeholder="例如 beike-aigc-media" autoComplete="off" />
              </Form.Item>
              <Form.Item className={styles.field} label="接入点（Endpoint）" name="endpoint" hidden={provider !== 'oss'}>
                <Input placeholder="https://oss-cn-beijing.aliyuncs.com" autoComplete="off" />
              </Form.Item>
              <Form.Item className={styles.field} label="存储区域（Zone）" name="zone" hidden={provider !== 'qiniu'}>
                <Select options={QINIU_ZONE_OPTIONS.map(({ label, value }) => ({ label, value }))} />
              </Form.Item>
              <Form.Item className={styles.field} label="公网访问域名" name="publicDomain">
                <Input placeholder="https://cdn.example.com" autoComplete="off" />
              </Form.Item>
            </div>
          </section>

          <section className={styles.group} aria-labelledby="cloud-credentials">
            <h3 id="cloud-credentials"><KeyOutlined aria-hidden />访问凭证</h3>
            <div className={styles.pairedFields}>
              <Form.Item className={styles.field} label={provider === 'qiniu' ? 'Access Key (AK)' : 'AccessKey ID'} name="accessKeyId">
                <Input autoComplete="off" spellCheck={false} />
              </Form.Item>
              <Form.Item className={styles.field} label={provider === 'qiniu' ? 'Secret Key (SK)' : 'AccessKey Secret'} name="secretAccessKey">
                <Input.Password autoComplete="new-password" spellCheck={false} />
              </Form.Item>
            </div>
          </section>

          <section className={styles.group} aria-labelledby="cloud-folders">
            <h3 id="cloud-folders"><FolderOpenOutlined aria-hidden />上传目录</h3>
            <div className={styles.pairedFields}>
              <Form.Item className={styles.field} label="生成参考素材前缀" name="apiPrefix">
                <Input placeholder="seedance/" autoComplete="off" />
              </Form.Item>
              <Form.Item className={styles.field} label="画布素材前缀" name="materialsPrefix">
                <Input placeholder="canvas-materials/" autoComplete="off" />
              </Form.Item>
            </div>
          </section>
        </div>

        <footer className={styles.footer}>
          <span className={styles.scope}>
            <DesktopOutlined aria-hidden />配置仅保存在当前浏览器，供本站 AI 创作使用。
          </span>
          <div className={styles.actions}>
            <Button
              htmlType="button"
              icon={<CloudUploadOutlined />}
              loading={testing}
              onClick={handleTest}
            >
              测试上传连通性
            </Button>
            <Button type="primary" htmlType="submit" icon={<SaveOutlined />}>
              保存存储配置
            </Button>
          </div>
        </footer>
      </Form>
    </section>
  );
};
