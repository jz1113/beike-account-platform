import {
  CloudServerOutlined,
  CloudUploadOutlined,
  DatabaseOutlined,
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
  Space,
  Switch,
  Tag,
  theme,
} from 'antd';
import React, { useEffect, useState } from 'react';
import {
  platformApi,
  type TechStorageConfigView,
  type TechStorageProviderKind,
} from '@/services/manage/platform';
import styles from './AiCloudStoragePanel.module.css';

const VOLC_TOS_REGION_OPTIONS = [
  {
    label: '华北2-北京 (cn-beijing)',
    value: 'cn-beijing',
    endpoint: 'https://tos-s3-cn-beijing.volces.com',
  },
  {
    label: '华东2-上海 (cn-shanghai)',
    value: 'cn-shanghai',
    endpoint: 'https://tos-s3-cn-shanghai.volces.com',
  },
  {
    label: '华南1-广州 (cn-guangzhou)',
    value: 'cn-guangzhou',
    endpoint: 'https://tos-s3-cn-guangzhou.volces.com',
  },
  {
    label: '中国香港 (cn-hongkong)',
    value: 'cn-hongkong',
    endpoint: 'https://tos-s3-cn-hongkong.volces.com',
  },
  {
    label: '亚太东南-柔佛 (ap-southeast-1)',
    value: 'ap-southeast-1',
    endpoint: 'https://tos-s3-ap-southeast-1.volces.com',
  },
];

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
  provider: TechStorageProviderKind;
  region: string;
  endpoint: string;
  bucketName: string;
  publicDomain: string;
  accessKeyId: string;
  secretAccessKey: string;
  apiPrefix: string;
  materialsPrefix: string;
  jdPrefix: string;
  jdAssetsPrefix: string;
  zone: string;
}

function normalizeProvider(raw: string): TechStorageProviderKind {
  if (raw === 'oss' || raw === 'qiniu' || raw === 'tos') return raw;
  return 'tos';
}

function readInitialStorageValues(): StorageFormValues {
  const defaultEndpoint = VOLC_TOS_REGION_OPTIONS[0].endpoint;
  if (typeof window === 'undefined') {
    return {
      enabled: false,
      provider: 'tos',
      region: 'cn-beijing',
      endpoint: defaultEndpoint,
      bucketName: '',
      publicDomain: '',
      accessKeyId: '',
      secretAccessKey: '',
      apiPrefix: 'seedance/',
      materialsPrefix: 'canvas-materials/',
      jdPrefix: '产出图文内容/',
      jdAssetsPrefix: '资产库/',
      zone: 'z2',
    };
  }
  const read = (k: string, fb = '') => {
    try {
      return localStorage.getItem(k) || fb;
    } catch {
      return fb;
    }
  };
  const provider = normalizeProvider(read('storage_provider', 'tos'));
  const region = read('storage_region', 'cn-beijing');
  return {
    enabled: read('storage_enabled') === 'true',
    provider,
    region,
    endpoint:
      read('storage_endpoint') ||
      (provider === 'tos'
        ? VOLC_TOS_REGION_OPTIONS.find((r) => r.value === region)?.endpoint ||
          defaultEndpoint
        : ''),
    bucketName: read('storage_bucket_name'),
    publicDomain: read('storage_public_domain'),
    accessKeyId: read('storage_access_key_id'),
    secretAccessKey: read('storage_secret_access_key'),
    apiPrefix: read('storage_api_prefix', 'seedance/'),
    materialsPrefix: read('storage_materials_prefix', 'canvas-materials/'),
    jdPrefix: read('storage_jd_prefix', '产出图文内容/'),
    jdAssetsPrefix: read('storage_jd_assets_prefix', '资产库/'),
    zone: read('storage_zone', 'z2'),
  };
}

export const AiCloudStoragePanel: React.FC = () => {
  const { message } = App.useApp();
  const { token } = theme.useToken();
  const [form] = Form.useForm<StorageFormValues>();
  const [initialValues] = useState(readInitialStorageValues);
  const provider = Form.useWatch('provider', form) ?? initialValues.provider;
  const [loadingServer, setLoadingServer] = useState(false);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [slimSyncing, setSlimSyncing] = useState(false);
  const [serverView, setServerView] = useState<TechStorageConfigView | null>(
    null,
  );

  const syncLocalStorage = (
    values: StorageFormValues,
    view?: TechStorageConfigView,
  ) => {
    const entries: [string, string][] = [
      ['storage_provider', values.provider],
      ['storage_region', (values.region || 'cn-beijing').trim()],
      ['storage_endpoint', (view?.endpoint || values.endpoint || '').trim()],
      ['storage_bucket_name', (values.bucketName || '').trim()],
      ['storage_public_domain', (values.publicDomain || '').trim()],
      ['storage_access_key_id', (values.accessKeyId || '').trim()],
      ['storage_api_prefix', (values.apiPrefix || 'seedance/').trim()],
      [
        'storage_materials_prefix',
        (values.materialsPrefix || 'canvas-materials/').trim(),
      ],
      ['storage_jd_prefix', (values.jdPrefix || '产出图文内容/').trim()],
      [
        'storage_jd_assets_prefix',
        (values.jdAssetsPrefix || '资产库/').trim(),
      ],
      ['storage_zone', (values.zone || 'z2').trim()],
      ['storage_enabled', String(Boolean(values.enabled))],
    ];
    const secret = (values.secretAccessKey || '').trim();
    if (secret) {
      entries.push(['storage_secret_access_key', secret]);
    }
    try {
      for (const [key, value] of entries) {
        localStorage.setItem(key, value);
      }
      window.dispatchEvent(new Event('beike:storage-config-changed'));
    } catch {
      // 忽略浏览器隐私模式或配额限制
    }
  };

  useEffect(() => {
    let active = true;
    setLoadingServer(true);
    void platformApi
      .getStorageConfig()
      .then((view) => {
        if (!active) return;
        setServerView(view);
        if (view.source === 'server_config' || view.configured) {
          form.setFieldsValue({
            enabled: view.enabled,
            provider: normalizeProvider(view.provider),
            region: view.region || 'cn-beijing',
            endpoint:
              view.endpoint ||
              VOLC_TOS_REGION_OPTIONS.find((r) => r.value === view.region)
                ?.endpoint ||
              VOLC_TOS_REGION_OPTIONS[0].endpoint,
            bucketName: view.bucketName || '',
            publicDomain: view.publicDomain || '',
            accessKeyId: view.accessKeyId || '',
            secretAccessKey: '',
            apiPrefix: view.apiPrefix || 'seedance/',
            materialsPrefix: view.materialsPrefix || 'canvas-materials/',
            jdPrefix: view.jdPrefix || '产出图文内容/',
            jdAssetsPrefix: view.jdAssetsPrefix || '资产库/',
            zone: view.zone || 'z2',
          });
        }
      })
      .catch(() => {
        // 离线或无权限时保留本地草稿
      })
      .finally(() => {
        if (active) setLoadingServer(false);
      });
    return () => {
      active = false;
    };
  }, [form]);

  const buildPayload = (values: StorageFormValues) => {
    const zoneOpt = QINIU_ZONE_OPTIONS.find((z) => z.value === values.zone);
    const regionOpt = VOLC_TOS_REGION_OPTIONS.find(
      (r) => r.value === values.region,
    );
    const endpoint =
      values.provider === 'qiniu'
        ? zoneOpt?.endpoint || QINIU_ZONE_OPTIONS[3].endpoint
        : (values.endpoint || '').trim() ||
          (values.provider === 'tos' ? regionOpt?.endpoint || '' : '');
    return {
      enabled: Boolean(values.enabled),
      persistResults: Boolean(values.enabled),
      provider: values.provider,
      region: (values.region || 'cn-beijing').trim(),
      endpoint,
      bucketName: (values.bucketName || '').trim(),
      publicDomain: (values.publicDomain || '').trim(),
      accessKeyId: (values.accessKeyId || '').trim(),
      secretAccessKey: (values.secretAccessKey || '').trim() || undefined,
      apiPrefix: (values.apiPrefix || 'seedance/').trim(),
      materialsPrefix: (values.materialsPrefix || 'canvas-materials/').trim(),
      jdPrefix: (values.jdPrefix || '产出图文内容/').trim(),
      jdAssetsPrefix: (values.jdAssetsPrefix || '资产库/').trim(),
      zone: (values.zone || 'z2').trim(),
    };
  };

  const handleSave = async (values: StorageFormValues) => {
    setSaving(true);
    try {
      const payload = buildPayload(values);
      const view = await platformApi.saveStorageConfig(payload);
      setServerView(view);
      form.setFieldsValue({
        region: view.region,
        endpoint: view.endpoint,
        secretAccessKey: '',
      });
      syncLocalStorage(values, view);
      message.success('云端存储配置已保存至服务端并同步生效');
    } catch (err) {
      message.error(
        err instanceof Error ? err.message : '保存云端存储配置失败',
      );
    } finally {
      setSaving(false);
    }
  };

  const handleTest = async () => {
    const values = form.getFieldsValue();
    setTesting(true);
    try {
      const res = await platformApi.testStorageConfig(buildPayload(values));
      message.success(
        res.testUrl
          ? `存储连通测试通过（外链示例：${res.testUrl}）`
          : '对象存储连通性与上传权限测试通过',
      );
    } catch (err) {
      message.error(err instanceof Error ? err.message : '存储连通探测失败');
    } finally {
      setTesting(false);
    }
  };

  const handleSlimAndSync = async () => {
    setSlimSyncing(true);
    try {
      const res = await platformApi.slimAndSyncStorage({
        syncCloud: true,
        enforceQuota: true,
      });
      const summary = [
        `多视图压缩 ${res.multiviewConverted} 张`,
        `空镜/人设压缩 ${res.visualAssetsConverted} 张`,
        res.cloudConfigured
          ? `同步资产 ${res.cloudSyncedAssets + res.cloudSyncedMultiviews} 项，图文成片上云 ${res.cloudSyncedPosts ?? 0} 篇`
          : '云端未开启（仅本地瘦身）',
        `释放 ${res.freedMB.toFixed(1)} MB`,
      ].join('，');
      if (res.errors && res.errors.length > 0) {
        message.warning(`${summary}（${res.errors.length} 项存在告警）`);
      } else {
        message.success(`存量瘦身与云端同步完成：${summary}`);
      }
    } catch (err) {
      message.error(
        err instanceof Error ? err.message : '存量瘦身与同步上云失败',
      );
    } finally {
      setSlimSyncing(false);
    }
  };

  const handleTosRegionChange = (nextRegion: string) => {
    const matched = VOLC_TOS_REGION_OPTIONS.find((r) => r.value === nextRegion);
    const currentEndpoint = (form.getFieldValue('endpoint') || '').trim();
    const isStandardTemplate =
      !currentEndpoint ||
      /^https?:\/\/tos(?:-s3)?-[a-z0-9-]+\.volces\.com\/?$/i.test(
        currentEndpoint,
      );
    if (matched && isStandardTemplate) {
      form.setFieldValue('endpoint', matched.endpoint);
    }
  };

  const sourceTag = (() => {
    if (!serverView) return null;
    if (serverView.enabled && serverView.configured) {
      return (
        <Tag color="green" style={{ marginInlineEnd: 0 }}>
          {serverView.source === 'env'
            ? '已启用 · 环境变量 (.env)'
            : '已启用 · 服务端配置'}
        </Tag>
      );
    }
    if (serverView.source === 'server_config' && !serverView.enabled) {
      return <Tag style={{ marginInlineEnd: 0 }}>已停用（本地存储）</Tag>;
    }
    return <Tag style={{ marginInlineEnd: 0 }}>未配置（默认本地存储）</Tag>;
  })();

  return (
    <section
      className={styles.workspace}
      aria-labelledby="cloud-storage-heading"
      style={
        {
          '--storage-border': token.colorBorderSecondary,
          '--storage-secondary': token.colorTextSecondary,
          '--storage-accent': token.colorPrimary,
          '--storage-accent-bg': token.colorPrimaryBg,
          '--storage-subtle': token.colorFillQuaternary,
        } as React.CSSProperties
      }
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
          <span className={styles.cloudMark} aria-hidden>
            <CloudServerOutlined />
          </span>
          <div className={styles.intro}>
            <Space size={8} wrap>
              <h2 id="cloud-storage-heading">云端对象存储</h2>
              {sourceTag}
            </Space>
            <p>
              统一托管 AI
              创作素材、生成成片及京东图文创作媒体文件，推荐使用火山引擎 TOS。
            </p>
          </div>
          <div className={styles.toggle}>
            <label htmlFor="cloud-storage-enabled">启用云存储</label>
            <Form.Item name="enabled" valuePropName="checked" noStyle>
              <Switch
                id="cloud-storage-enabled"
                aria-label="启用云存储"
                loading={loadingServer}
              />
            </Form.Item>
          </div>
        </header>

        <div className={styles.sections}>
          <section className={styles.location} aria-labelledby="cloud-location">
            <div className={styles.sectionHeader}>
              <h3 id="cloud-location">
                <DatabaseOutlined aria-hidden />
                存储位置
              </h3>
              <Form.Item name="provider" noStyle>
                <Radio.Group
                  className={styles.providers}
                  aria-label="存储服务商"
                  optionType="button"
                  onChange={(e) => {
                    const next = e.target.value as TechStorageProviderKind;
                    if (
                      next === 'tos' &&
                      !(form.getFieldValue('endpoint') || '').includes(
                        'volces.com',
                      )
                    ) {
                      const reg =
                        (form.getFieldValue('region') as string) ||
                        'cn-beijing';
                      const matched = VOLC_TOS_REGION_OPTIONS.find(
                        (r) => r.value === reg,
                      );
                      form.setFieldValue(
                        'endpoint',
                        matched?.endpoint ||
                          VOLC_TOS_REGION_OPTIONS[0].endpoint,
                      );
                    }
                  }}
                  options={[
                    { value: 'tos', label: '火山引擎 TOS' },
                    { value: 'oss', label: '阿里云 OSS' },
                    { value: 'qiniu', label: '七牛云 Kodo' },
                  ]}
                />
              </Form.Item>
            </div>
            <div className={styles.locationFields}>
              <Form.Item
                className={styles.field}
                label="存储桶名称（Bucket）"
                name="bucketName"
              >
                <Input placeholder="例如 jdtw" autoComplete="off" />
              </Form.Item>
              <Form.Item
                className={styles.field}
                label="存储地域（Region）"
                name="region"
                hidden={provider !== 'tos'}
              >
                <Select
                  options={VOLC_TOS_REGION_OPTIONS.map(({ label, value }) => ({
                    label,
                    value,
                  }))}
                  onChange={handleTosRegionChange}
                />
              </Form.Item>
              <Form.Item
                className={styles.field}
                label="接入点（Endpoint）"
                name="endpoint"
                hidden={provider === 'qiniu'}
                extra={
                  provider === 'tos'
                    ? 'S3 兼容接入点如 https://tos-s3-cn-beijing.volces.com（支持自动归一化虚拟托管域名）'
                    : undefined
                }
              >
                <Input
                  placeholder={
                    provider === 'tos'
                      ? 'https://tos-s3-cn-beijing.volces.com'
                      : 'https://oss-cn-beijing.aliyuncs.com'
                  }
                  autoComplete="off"
                />
              </Form.Item>
              <Form.Item
                className={styles.field}
                label="存储区域（Zone）"
                name="zone"
                hidden={provider !== 'qiniu'}
              >
                <Select
                  options={QINIU_ZONE_OPTIONS.map(({ label, value }) => ({
                    label,
                    value,
                  }))}
                />
              </Form.Item>
              <Form.Item
                className={styles.field}
                label="公网 / CDN 域名（选填）"
                name="publicDomain"
              >
                <Input
                  placeholder={
                    provider === 'tos'
                      ? '留空默认使用 <Bucket>.tos-<Region>.volces.com'
                      : 'https://cdn.example.com'
                  }
                  autoComplete="off"
                />
              </Form.Item>
            </div>
          </section>

          <section className={styles.group} aria-labelledby="cloud-credentials">
            <h3 id="cloud-credentials">
              <KeyOutlined aria-hidden />
              访问凭证
            </h3>
            <div className={styles.pairedFields}>
              <Form.Item
                className={styles.field}
                label={
                  provider === 'qiniu' ? 'Access Key (AK)' : 'AccessKey ID'
                }
                name="accessKeyId"
              >
                <Input
                  placeholder={
                    provider === 'tos'
                      ? '火山引擎 IAM 访问控制 AccessKey ID'
                      : undefined
                  }
                  autoComplete="off"
                  spellCheck={false}
                />
              </Form.Item>
              <Form.Item
                className={styles.field}
                label={
                  provider === 'qiniu'
                    ? 'Secret Key (SK)'
                    : 'SecretAccessKey (SK)'
                }
                name="secretAccessKey"
              >
                <Input.Password
                  placeholder={
                    serverView?.hasSecret
                      ? `已配置密钥（${serverView.maskedSecret || '****'}，留空保持不变）`
                      : '输入 Secret Key'
                  }
                  autoComplete="new-password"
                  spellCheck={false}
                />
              </Form.Item>
            </div>
          </section>

          <section className={styles.group} aria-labelledby="cloud-folders">
            <h3 id="cloud-folders">
              <FolderOpenOutlined aria-hidden />
              目录前缀
            </h3>
            <div className={styles.pairedFields}>
              <Form.Item
                className={styles.field}
                label="AI 生成参考前缀"
                name="apiPrefix"
              >
                <Input placeholder="seedance/" autoComplete="off" />
              </Form.Item>
              <Form.Item
                className={styles.field}
                label="画布素材前缀"
                name="materialsPrefix"
              >
                <Input placeholder="canvas-materials/" autoComplete="off" />
              </Form.Item>
              <Form.Item
                className={styles.field}
                label="京东产出内容前缀"
                name="jdPrefix"
              >
                <Input placeholder="产出图文内容/" autoComplete="off" />
              </Form.Item>
              <Form.Item
                className={styles.field}
                label="京东资产库前缀"
                name="jdAssetsPrefix"
              >
                <Input placeholder="资产库/" autoComplete="off" />
              </Form.Item>
            </div>
          </section>
        </div>

        <footer className={styles.footer}>
          <span className={styles.scope}>
            配置保存至服务端，优先级高于 .env
            默认环境变量；请确保对应存储桶已开启公共读或配置可访问域名。
          </span>
          <div className={styles.actions}>
            <Button
              htmlType="button"
              icon={<DatabaseOutlined />}
              loading={slimSyncing}
              onClick={handleSlimAndSync}
            >
              瘦身并同步存量资产上云
            </Button>
            <Button
              htmlType="button"
              icon={<CloudUploadOutlined />}
              loading={testing}
              onClick={handleTest}
            >
              测试上传连通性
            </Button>
            <Button
              type="primary"
              htmlType="submit"
              icon={<SaveOutlined />}
              loading={saving}
            >
              保存存储配置
            </Button>
          </div>
        </footer>
      </Form>
    </section>
  );
};
