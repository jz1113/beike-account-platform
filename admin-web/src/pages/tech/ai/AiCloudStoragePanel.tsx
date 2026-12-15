import {
  CheckCircleFilled,
  CheckOutlined,
  CloudServerOutlined,
  CloudSyncOutlined,
  CopyOutlined,
  DatabaseOutlined,
  FolderOpenOutlined,
  FolderOutlined,
  KeyOutlined,
  LockOutlined,
  QuestionCircleOutlined,
  RollbackOutlined,
  SaveOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Form,
  Input,
  Segmented,
  Select,
  Switch,
  Tooltip,
  theme,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useRef, useState } from 'react';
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

const PROVIDER_OPTIONS: { label: string; value: TechStorageProviderKind }[] = [
  { label: '火山引擎 TOS', value: 'tos' },
  { label: '阿里云 OSS', value: 'oss' },
  { label: '七牛云 Kodo', value: 'qiniu' },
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

function formatUpdatedAt(ts?: number): string {
  if (!ts || !Number.isFinite(ts) || ts <= 0) return '';
  const ms = ts > 1e12 ? ts : ts * 1000;
  const parsed = dayjs(ms);
  return parsed.isValid() ? parsed.format('YYYY-MM-DD HH:mm') : '';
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
    secretAccessKey: '',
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
  const enabled = Form.useWatch('enabled', form) ?? initialValues.enabled;
  const region = Form.useWatch('region', form) ?? initialValues.region;
  const zone = Form.useWatch('zone', form) ?? initialValues.zone;
  const endpoint = Form.useWatch('endpoint', form) ?? initialValues.endpoint;
  const bucketName =
    Form.useWatch('bucketName', form) ?? initialValues.bucketName;
  const accessKeyId =
    Form.useWatch('accessKeyId', form) ?? initialValues.accessKeyId;

  const [loadingServer, setLoadingServer] = useState(false);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [slimSyncing, setSlimSyncing] = useState(false);
  const [copiedKey, setCopiedKey] = useState<'endpoint' | 'ak' | null>(null);
  const copyTimerRef = useRef<number | null>(null);
  const [serverView, setServerView] = useState<TechStorageConfigView | null>(
    null,
  );

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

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
      ['storage_jd_assets_prefix', (values.jdAssetsPrefix || '资产库/').trim()],
      ['storage_zone', (values.zone || 'z2').trim()],
      ['storage_enabled', String(Boolean(values.enabled))],
    ];
    try {
      localStorage.removeItem('storage_secret_access_key');
      for (const [key, value] of entries) {
        localStorage.setItem(key, value);
      }
      window.dispatchEvent(new Event('beike:storage-config-changed'));
    } catch {
      // 忽略浏览器隐私模式或配额限制
    }
  };

  useEffect(() => {
    try {
      localStorage.removeItem('storage_secret_access_key');
    } catch {
      // 忽略浏览器隐私模式或存储受限
    }
    let active = true;
    setLoadingServer(true);
    void platformApi
      .getStorageConfig()
      .then((view) => {
        if (!active) return;
        setServerView(view);
        if (view.source === 'server_config' || view.configured) {
          const nextProvider = normalizeProvider(view.provider);
          form.setFieldsValue({
            enabled: view.enabled,
            provider: nextProvider,
            region: view.region || 'cn-beijing',
            endpoint:
              view.endpoint ||
              (nextProvider === 'tos'
                ? VOLC_TOS_REGION_OPTIONS.find((r) => r.value === view.region)
                    ?.endpoint || VOLC_TOS_REGION_OPTIONS[0].endpoint
                : ''),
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
    const resolvedEndpoint =
      values.provider === 'qiniu'
        ? zoneOpt?.endpoint || QINIU_ZONE_OPTIONS[3].endpoint
        : (values.endpoint || '').trim() ||
          (values.provider === 'tos' ? regionOpt?.endpoint || '' : '');
    return {
      enabled: Boolean(values.enabled),
      persistResults: Boolean(values.enabled),
      provider: values.provider,
      region: (values.region || 'cn-beijing').trim(),
      endpoint: resolvedEndpoint,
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
    if (saving || testing || slimSyncing) return;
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
    if (saving || testing || slimSyncing) return;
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
    if (saving || testing || slimSyncing) return;
    setSlimSyncing(true);
    try {
      const res = await platformApi.slimAndSyncStorage({
        syncCloud: true,
        enforceQuota: true,
      });
      const summary = [
        `多视图压缩 ${res.multiviewConverted} 张`,
        res.visualAssetsConverted > 0
          ? `历史视觉资产压缩 ${res.visualAssetsConverted} 张`
          : '纯文本摄影剧本（0原图免占用云存储）',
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

  const handleProviderChange = (next: TechStorageProviderKind) => {
    const currentEndpoint = (form.getFieldValue('endpoint') || '').trim();
    if (next === 'tos' && !currentEndpoint.includes('volces.com')) {
      const reg = (form.getFieldValue('region') as string) || 'cn-beijing';
      const matched = VOLC_TOS_REGION_OPTIONS.find((r) => r.value === reg);
      form.setFieldValue(
        'endpoint',
        matched?.endpoint || VOLC_TOS_REGION_OPTIONS[0].endpoint,
      );
    } else if (
      next === 'oss' &&
      (currentEndpoint.includes('volces.com') ||
        currentEndpoint.includes('qiniup.com'))
    ) {
      form.setFieldValue('endpoint', '');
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

  const handleCopyText = async (
    value: string,
    key: 'endpoint' | 'ak',
    successText: string,
  ) => {
    const text = value.trim();
    if (!text) {
      message.info('当前无可复制内容');
      return;
    }
    try {
      await navigator.clipboard.writeText(text);
      setCopiedKey(key);
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
      copyTimerRef.current = window.setTimeout(() => setCopiedKey(null), 1600);
      message.success(successText);
    } catch {
      message.warning('剪贴板受限，请手动选择复制');
    }
  };

  const matchedTosRegion = useMemo(
    () =>
      VOLC_TOS_REGION_OPTIONS.find((r) => r.value === region) ??
      VOLC_TOS_REGION_OPTIONS[0],
    [region],
  );

  const matchedQiniuZone = useMemo(
    () =>
      QINIU_ZONE_OPTIONS.find((z) => z.value === zone) ?? QINIU_ZONE_OPTIONS[3],
    [zone],
  );

  const effectiveEndpointText =
    provider === 'qiniu'
      ? matchedQiniuZone.endpoint
      : (endpoint || '').trim() ||
        (provider === 'tos' ? matchedTosRegion.endpoint : '');

  const isCustomTosEndpoint =
    provider === 'tos' &&
    Boolean((endpoint || '').trim()) &&
    (endpoint || '').trim() !== matchedTosRegion.endpoint;

  const defaultTosPublicUrl = useMemo(() => {
    const bucket = (bucketName || '').trim();
    if (provider !== 'tos' || !bucket) return '';
    return `https://${bucket}.tos-${matchedTosRegion.value}.volces.com`;
  }, [bucketName, matchedTosRegion.value, provider]);

  const updatedAtLabel = useMemo(
    () => formatUpdatedAt(serverView?.updatedAt),
    [serverView?.updatedAt],
  );

  const toggleDraftChanged =
    serverView !== null && Boolean(enabled) !== Boolean(serverView.enabled);

  const statusMeta = useMemo(() => {
    if (!serverView) return null;
    if (serverView.enabled && serverView.configured) {
      return {
        tone: 'active' as const,
        text:
          serverView.source === 'env'
            ? '已启用 · 环境变量'
            : '已启用 · 服务端配置',
      };
    }
    if (serverView.source === 'server_config' && !serverView.enabled) {
      return {
        tone: 'inactive' as const,
        text: '已停用 · 本地存储',
      };
    }
    return {
      tone: 'unconfigured' as const,
      text: '未配置 · 默认本地',
    };
  }, [serverView]);

  const headerTooltip = updatedAtLabel
    ? `统一托管 AI 创作素材、生成成片与京东图文媒体文件，推荐使用火山引擎 TOS。最近更新：${updatedAtLabel}`
    : '统一托管 AI 创作素材、生成成片与京东图文媒体文件，推荐使用火山引擎 TOS。';

  const endpointTooltip =
    provider === 'tos'
      ? 'S3 兼容接入点，切换地域时自动更新，支持直接编辑与自动归一化虚拟托管域名。'
      : provider === 'oss'
        ? '请填写对应地域的阿里云 OSS Endpoint，如 https://oss-cn-beijing.aliyuncs.com。'
        : '根据所选存储区域自动匹配七牛云上传节点。';

  return (
    <section
      className={styles.workspace}
      aria-labelledby="cloud-storage-heading"
      style={
        {
          '--cs-surface': token.colorBgContainer,
          '--cs-subtle': token.colorFillQuaternary,
          '--cs-subtle-hover': token.colorFillTertiary,
          '--cs-border': token.colorBorderSecondary,
          '--cs-border-strong': token.colorBorder,
          '--cs-ink': token.colorText,
          '--cs-ink-2': token.colorTextSecondary,
          '--cs-muted': token.colorTextTertiary,
          '--cs-primary': token.colorPrimary,
          '--cs-primary-hover': token.colorPrimaryHover,
          '--cs-primary-soft': token.colorPrimaryBg,
          '--cs-primary-border': token.colorPrimaryBorder,
          '--cs-green': token.colorSuccessText,
          '--cs-green-dot': token.colorSuccess,
          '--cs-green-bg': token.colorSuccessBg,
          '--cs-green-border': token.colorSuccessBorder,
          '--cs-amber': token.colorWarningText,
          '--cs-amber-bg': token.colorWarningBg,
          '--cs-amber-border': token.colorWarningBorder,
        } as React.CSSProperties
      }
    >
      <Form
        form={form}
        layout="vertical"
        variant="outlined"
        colon={false}
        autoComplete="off"
        initialValues={initialValues}
        onFinish={handleSave}
        className={styles.form}
      >
        <header className={styles.pageHead}>
          <div className={styles.titleWrap}>
            <div className={styles.brandIcon} aria-hidden>
              <CloudServerOutlined />
            </div>
            <div className={styles.titleLine}>
              <h2 id="cloud-storage-heading">云端对象存储</h2>
              {statusMeta && (
                <Tooltip title={headerTooltip}>
                  <span
                    className={`${styles.statusPill} ${styles[`status_${statusMeta.tone}`]}`}
                  >
                    <span className={styles.statusDot} aria-hidden />
                    {statusMeta.text}
                  </span>
                </Tooltip>
              )}
              {toggleDraftChanged && (
                <span className={styles.draftPill}>开关已变更 · 待保存</span>
              )}
              <Tooltip title={headerTooltip}>
                <button
                  type="button"
                  className={styles.helpIcon}
                  aria-label="查看云端对象存储说明"
                >
                  <QuestionCircleOutlined />
                </button>
              </Tooltip>
            </div>
          </div>

          <div
            className={`${styles.toggleCard} ${enabled ? styles.toggleCardActive : ''}`}
          >
            <label
              className={styles.toggleLabel}
              htmlFor="cloud-storage-enabled"
            >
              启用云存储
            </label>
            <Form.Item name="enabled" valuePropName="checked" noStyle>
              <Switch
                id="cloud-storage-enabled"
                aria-label="启用云存储"
                loading={loadingServer}
              />
            </Form.Item>
          </div>
        </header>

        <div className={styles.panel}>
          {/* 上半区：存储位置（全宽 3 列对称 + 一体化接入点栏） */}
          <section className={styles.section} aria-labelledby="cloud-location">
            <div className={styles.sectionHead}>
              <div className={styles.sectionTitleRow}>
                <span
                  className={`${styles.sectionIcon} ${styles.sectionIconBlue}`}
                  aria-hidden
                >
                  <DatabaseOutlined />
                </span>
                <h3 id="cloud-location">存储位置</h3>
              </div>
              <Form.Item name="provider" noStyle>
                <Segmented<TechStorageProviderKind>
                  className={styles.providerTabs}
                  aria-label="存储服务商"
                  options={PROVIDER_OPTIONS}
                  onChange={handleProviderChange}
                />
              </Form.Item>
            </div>

            <div
              className={`${styles.locationGrid} ${
                provider === 'oss' ? styles.locationGridTwo : ''
              }`}
            >
              <Form.Item
                className={styles.field}
                name="bucketName"
                label={
                  <span className={styles.labelRow}>
                    <span>存储桶名称</span>
                    <span className={styles.labelMeta}>Bucket</span>
                  </span>
                }
              >
                <Input
                  size="large"
                  placeholder="例如 jdtw"
                  autoComplete="off"
                  spellCheck={false}
                />
              </Form.Item>

              {provider === 'tos' && (
                <Form.Item
                  className={styles.field}
                  name="region"
                  label={
                    <span className={styles.labelRow}>
                      <span>存储地域</span>
                      <span className={styles.labelMeta}>Region</span>
                    </span>
                  }
                >
                  <Select
                    size="large"
                    options={VOLC_TOS_REGION_OPTIONS.map(
                      ({ label, value }) => ({
                        label,
                        value,
                      }),
                    )}
                    onChange={handleTosRegionChange}
                  />
                </Form.Item>
              )}

              {provider === 'qiniu' && (
                <Form.Item
                  className={styles.field}
                  name="zone"
                  label={
                    <span className={styles.labelRow}>
                      <span>存储区域</span>
                      <span className={styles.labelMeta}>Zone</span>
                    </span>
                  }
                >
                  <Select
                    size="large"
                    options={QINIU_ZONE_OPTIONS.map(({ label, value }) => ({
                      label,
                      value,
                    }))}
                  />
                </Form.Item>
              )}

              <Form.Item
                className={styles.field}
                name="publicDomain"
                label={
                  <span className={styles.labelRow}>
                    <span>公网 / CDN 域名</span>
                    <span
                      className={
                        provider === 'qiniu'
                          ? styles.labelMetaRequired
                          : styles.labelMeta
                      }
                    >
                      {provider === 'qiniu' ? '必填' : '选填'}
                    </span>
                  </span>
                }
              >
                <Input
                  size="large"
                  placeholder={
                    provider === 'tos'
                      ? defaultTosPublicUrl
                        ? `默认：${defaultTosPublicUrl}`
                        : '留空使用 <Bucket>.tos-<Region>.volces.com'
                      : 'https://cdn.example.com'
                  }
                  autoComplete="off"
                  spellCheck={false}
                />
              </Form.Item>
            </div>

            {/* 一体化等宽接入点栏：支持直接编辑、恢复默认、一键复制 */}
            <div className={styles.endpointBlock}>
              <div
                className={`${styles.endpointBar} ${
                  provider === 'qiniu' ? styles.endpointBarReadonly : ''
                }`}
              >
                <label
                  className={styles.endpointTag}
                  htmlFor="cloud-storage-endpoint"
                >
                  {provider === 'qiniu' ? '上传节点' : '接入点'}
                </label>
                <span className={styles.endpointDivider} aria-hidden />

                {provider === 'qiniu' ? (
                  <code className={styles.endpointCode}>
                    {matchedQiniuZone.endpoint}
                  </code>
                ) : (
                  <Form.Item name="endpoint" noStyle>
                    <Input
                      id="cloud-storage-endpoint"
                      variant="borderless"
                      className={styles.endpointInput}
                      aria-label="接入点（Endpoint）"
                      placeholder={
                        provider === 'tos'
                          ? 'https://tos-s3-cn-beijing.volces.com'
                          : 'https://oss-cn-beijing.aliyuncs.com'
                      }
                      autoComplete="off"
                      spellCheck={false}
                    />
                  </Form.Item>
                )}

                <div className={styles.endpointActions}>
                  {provider === 'qiniu' && (
                    <span className={styles.endpointChip}>随区域自动匹配</span>
                  )}
                  <Tooltip title={endpointTooltip}>
                    <button
                      type="button"
                      className={styles.iconHint}
                      aria-label="查看接入点说明"
                    >
                      <QuestionCircleOutlined />
                    </button>
                  </Tooltip>
                  {isCustomTosEndpoint && (
                    <Tooltip title="恢复当前地域默认接入点">
                      <button
                        type="button"
                        className={styles.iconActionBtn}
                        aria-label="恢复默认接入点"
                        onClick={() =>
                          form.setFieldValue(
                            'endpoint',
                            matchedTosRegion.endpoint,
                          )
                        }
                      >
                        <RollbackOutlined />
                      </button>
                    </Tooltip>
                  )}
                  <Tooltip
                    title={
                      copiedKey === 'endpoint' ? '已复制' : '复制接入点地址'
                    }
                  >
                    <button
                      type="button"
                      className={`${styles.iconActionBtn} ${
                        copiedKey === 'endpoint' ? styles.iconActionSuccess : ''
                      }`}
                      aria-label="复制接入点"
                      onClick={() =>
                        void handleCopyText(
                          effectiveEndpointText,
                          'endpoint',
                          '接入点地址已复制',
                        )
                      }
                    >
                      {copiedKey === 'endpoint' ? (
                        <CheckOutlined />
                      ) : (
                        <CopyOutlined />
                      )}
                    </button>
                  </Tooltip>
                </div>
              </div>
            </div>
          </section>

          {/* 下半区：左右等高双栏（左 2 行访问凭证 | 右 2×2 目录前缀） */}
          <div className={styles.lowerGrid}>
            <section
              className={`${styles.section} ${styles.lowerLeft}`}
              aria-labelledby="cloud-credentials"
            >
              <div className={styles.sectionHead}>
                <div className={styles.sectionTitleRow}>
                  <span
                    className={`${styles.sectionIcon} ${styles.sectionIconAmber}`}
                    aria-hidden
                  >
                    <KeyOutlined />
                  </span>
                  <h3 id="cloud-credentials">访问凭证</h3>
                </div>
                <Tooltip title="凭证仅加密保存在服务端，历史密钥不会在浏览器明文回显">
                  <span className={styles.securityBadge}>
                    <LockOutlined aria-hidden />
                    服务端加密
                  </span>
                </Tooltip>
              </div>

              <div className={styles.credentialStack}>
                <Form.Item
                  className={styles.field}
                  name="accessKeyId"
                  label={
                    <span className={styles.labelRow}>
                      <span>
                        {provider === 'qiniu' ? 'Access Key' : 'AccessKey ID'}
                      </span>
                      <span className={styles.labelMeta}>
                        {provider === 'qiniu' ? 'AK' : 'IAM AK'}
                      </span>
                    </span>
                  }
                >
                  <Input
                    size="large"
                    className={styles.monoInput}
                    placeholder={
                      provider === 'tos'
                        ? '输入火山引擎 IAM AccessKey ID'
                        : '输入 AccessKey ID'
                    }
                    autoComplete="off"
                    spellCheck={false}
                    suffix={
                      (accessKeyId || '').trim() ? (
                        <Tooltip
                          title={
                            copiedKey === 'ak' ? '已复制' : '复制 AccessKey ID'
                          }
                        >
                          <button
                            type="button"
                            className={`${styles.inlineCopyBtn} ${
                              copiedKey === 'ak' ? styles.iconActionSuccess : ''
                            }`}
                            aria-label="复制 AccessKey ID"
                            onClick={() =>
                              void handleCopyText(
                                accessKeyId,
                                'ak',
                                'AccessKey ID 已复制',
                              )
                            }
                          >
                            {copiedKey === 'ak' ? (
                              <CheckOutlined />
                            ) : (
                              <CopyOutlined />
                            )}
                          </button>
                        </Tooltip>
                      ) : null
                    }
                  />
                </Form.Item>

                <Form.Item
                  className={styles.field}
                  name="secretAccessKey"
                  label={
                    <span className={styles.labelRow}>
                      <span>
                        {provider === 'qiniu'
                          ? 'Secret Key'
                          : 'SecretAccessKey'}
                      </span>
                      {serverView?.hasSecret ? (
                        <span className={styles.configuredMeta}>
                          <CheckCircleFilled aria-hidden />
                          已配置
                          {serverView.maskedSecret
                            ? ` · ${serverView.maskedSecret}`
                            : ''}
                        </span>
                      ) : (
                        <span className={styles.labelMeta}>SK</span>
                      )}
                    </span>
                  }
                >
                  <Input.Password
                    size="large"
                    className={styles.monoInput}
                    placeholder={
                      serverView?.hasSecret
                        ? '留空表示保持现有密钥不变'
                        : '输入 Secret Key'
                    }
                    autoComplete="new-password"
                    spellCheck={false}
                  />
                </Form.Item>
              </div>
            </section>

            <section
              className={`${styles.section} ${styles.lowerRight}`}
              aria-labelledby="cloud-folders"
            >
              <div className={styles.sectionHead}>
                <div className={styles.sectionTitleRow}>
                  <span
                    className={`${styles.sectionIcon} ${styles.sectionIconGreen}`}
                    aria-hidden
                  >
                    <FolderOpenOutlined />
                  </span>
                  <h3 id="cloud-folders">目录前缀</h3>
                  <Tooltip title="按业务模块隔离对象存储路径，仅影响后续新上传文件，不移动已有数据">
                    <button
                      type="button"
                      className={styles.helpIcon}
                      aria-label="查看目录前缀说明"
                    >
                      <QuestionCircleOutlined />
                    </button>
                  </Tooltip>
                </div>
                <code className={styles.pathPreviewBadge}>
                  {(bucketName || '').trim() || '<bucket>'}/&lt;前缀&gt;/...
                </code>
              </div>

              <div className={styles.prefixGrid}>
                <Form.Item
                  className={styles.field}
                  name="apiPrefix"
                  label={
                    <span className={styles.labelRow}>
                      <span>AI 生成参考</span>
                      <span className={styles.labelMeta}>任务素材</span>
                    </span>
                  }
                >
                  <Input
                    size="large"
                    className={styles.monoInput}
                    prefix={<FolderOutlined className={styles.prefixIcon} />}
                    placeholder="seedance/"
                    autoComplete="off"
                    spellCheck={false}
                  />
                </Form.Item>

                <Form.Item
                  className={styles.field}
                  name="materialsPrefix"
                  label={
                    <span className={styles.labelRow}>
                      <span>画布素材</span>
                      <span className={styles.labelMeta}>画布上传</span>
                    </span>
                  }
                >
                  <Input
                    size="large"
                    className={styles.monoInput}
                    prefix={<FolderOutlined className={styles.prefixIcon} />}
                    placeholder="canvas-materials/"
                    autoComplete="off"
                    spellCheck={false}
                  />
                </Form.Item>

                <Form.Item
                  className={styles.field}
                  name="jdPrefix"
                  label={
                    <span className={styles.labelRow}>
                      <span>京东产出内容</span>
                      <span className={styles.labelMeta}>图文与视频</span>
                    </span>
                  }
                >
                  <Input
                    size="large"
                    className={styles.monoInput}
                    prefix={<FolderOutlined className={styles.prefixIcon} />}
                    placeholder="产出图文内容/"
                    autoComplete="off"
                    spellCheck={false}
                  />
                </Form.Item>

                <Form.Item
                  className={styles.field}
                  name="jdAssetsPrefix"
                  label={
                    <span className={styles.labelRow}>
                      <span>京东商品与资产前缀</span>
                      <span className={styles.labelMeta}>16:9多视图</span>
                    </span>
                  }
                >
                  <Input
                    size="large"
                    className={styles.monoInput}
                    prefix={<FolderOutlined className={styles.prefixIcon} />}
                    placeholder="资产库/"
                    autoComplete="off"
                    spellCheck={false}
                  />
                </Form.Item>
              </div>
            </section>
          </div>

          {/* 底部操作栏 */}
          <footer className={styles.footer}>
            <Tooltip title="配置保存至服务端且优先级高于 .env；请确保存储桶已开启公共读或绑定可访问域名。">
              <span className={styles.footerBadge}>
                <QuestionCircleOutlined aria-hidden />
                服务端配置优先于 <code>.env</code>
              </span>
            </Tooltip>
            <div className={styles.footerActions}>
              <Tooltip title="压缩本地存量商品多视图与成片并同步上传至云端（纯文本摄影剧本 0 原图免占云存储）">
                <Button
                  type="text"
                  htmlType="button"
                  className={styles.subtleBtn}
                  icon={<CloudSyncOutlined />}
                  loading={slimSyncing}
                  onClick={handleSlimAndSync}
                >
                  瘦身并同步上云
                </Button>
              </Tooltip>
              <Button
                htmlType="button"
                className={styles.secondaryBtn}
                icon={<ThunderboltOutlined />}
                loading={testing}
                onClick={handleTest}
              >
                测试连通性
              </Button>
              <Button
                type="primary"
                htmlType="submit"
                className={styles.primaryBtn}
                icon={<SaveOutlined />}
                loading={saving}
              >
                保存存储配置
              </Button>
            </div>
          </footer>
        </div>
      </Form>
    </section>
  );
};
