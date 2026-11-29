import {
  CloudServerOutlined,
  CloudUploadOutlined,
  SaveOutlined,
} from '@ant-design/icons';
import {
  Alert,
  App,
  Button,
  Divider,
  Flex,
  Form,
  Input,
  Radio,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
  theme,
} from 'antd';
import React, { useEffect, useState } from 'react';

const { Text, Title } = Typography;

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
  const read = (k: string, fb = '') => localStorage.getItem(k) || fb;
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
  const provider = Form.useWatch('provider', form) || 'oss';
  const enabled = Form.useWatch('enabled', form) || false;
  const [testing, setTesting] = useState(false);

  useEffect(() => {
    form.setFieldsValue(readInitialStorageValues());
  }, [form]);

  const persistValues = (values: StorageFormValues) => {
    localStorage.setItem('storage_enabled', String(Boolean(values.enabled)));
    localStorage.setItem('storage_provider', values.provider);
    localStorage.setItem('storage_endpoint', (values.endpoint || '').trim());
    localStorage.setItem(
      'storage_bucket_name',
      (values.bucketName || '').trim(),
    );
    localStorage.setItem(
      'storage_public_domain',
      (values.publicDomain || '').trim(),
    );
    localStorage.setItem(
      'storage_access_key_id',
      (values.accessKeyId || '').trim(),
    );
    localStorage.setItem(
      'storage_secret_access_key',
      (values.secretAccessKey || '').trim(),
    );
    localStorage.setItem(
      'storage_api_prefix',
      (values.apiPrefix || 'seedance/').trim(),
    );
    localStorage.setItem(
      'storage_materials_prefix',
      (values.materialsPrefix || 'canvas-materials/').trim(),
    );
    localStorage.setItem('storage_zone', (values.zone || 'z2').trim());
    window.dispatchEvent(new Event('beike:storage-config-changed'));
  };

  const handleSave = async () => {
    const values = await form.validateFields();
    persistValues(values);
    message.success('云端对象存储配置已保存，同源创作画布即时生效');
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
      const res = await fetch('/api/assets/storage/test', {
        method: 'POST',
        credentials: 'include',
        headers: { 'Content-Type': 'application/json' },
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
      const body = (await res.json().catch(() => ({}))) as {
        success?: boolean;
        error?: string;
        message?: string;
      };
      if (res.ok && body.success) {
        message.success('对象存储连通性与上传权限测试通过');
      } else {
        message.error(body.error || body.message || `探测失败 (${res.status})`);
      }
    } catch (err) {
      message.error(err instanceof Error ? err.message : '存储连通探测失败');
    } finally {
      setTesting(false);
    }
  };

  return (
    <div
      style={{
        border: `1px solid ${token.colorBorderSecondary}`,
        borderRadius: 14,
        background: token.colorBgContainer,
        padding: 22,
        maxWidth: 820,
      }}
    >
      <Form
        form={form}
        layout="vertical"
        initialValues={readInitialStorageValues()}
      >
        <Flex align="center" justify="space-between" gap={12} wrap>
          <Space size={10}>
            <CloudServerOutlined
              style={{ fontSize: 20, color: token.colorPrimary }}
            />
            <div>
              <Space size={8}>
                <Title level={5} style={{ margin: 0 }}>
                  云端对象存储接入
                </Title>
                <Tag
                  color={enabled ? 'success' : 'default'}
                  style={{ margin: 0 }}
                >
                  {enabled ? '已启用自动上传' : '当前使用本地存储'}
                </Tag>
              </Space>
              <Text
                type="secondary"
                style={{ fontSize: 12.5, display: 'block', marginTop: 2 }}
              >
                为画布参考图与生成成品提供阿里云 OSS /
                七牛云公网访问地址，提升视频与参考图直传稳定性。
              </Text>
            </div>
          </Space>
          <Form.Item
            name="enabled"
            valuePropName="checked"
            style={{ margin: 0 }}
          >
            <Switch checkedChildren="开启" unCheckedChildren="关闭" />
          </Form.Item>
        </Flex>

        <Divider style={{ margin: '16px 0' }} />

        <Alert
          type="info"
          showIcon
          style={{ marginBottom: 16 }}
          title="同源实时生效说明"
          description="保存后将同步更新同源创作端（AI 对话、无限画布与视频生成）的参考图和成品持久化上传目标。"
        />

        <Form.Item label="存储服务商" name="provider">
          <Radio.Group optionType="button" buttonStyle="solid">
            <Radio.Button value="oss">阿里云 OSS / S3 兼容</Radio.Button>
            <Radio.Button value="qiniu">七牛云 Kodo</Radio.Button>
          </Radio.Group>
        </Form.Item>

        <Flex gap={16} wrap>
          <Form.Item
            label="Bucket 存储空间名称"
            name="bucketName"
            style={{ flex: '1 1 260px' }}
          >
            <Input placeholder="例如：beike-aigc-media" />
          </Form.Item>
          <Form.Item
            label="公网访问域名（CDN / 绑定域名）"
            name="publicDomain"
            style={{ flex: '1 1 280px' }}
          >
            <Input placeholder="例如：https://cdn.example.com" />
          </Form.Item>
        </Flex>

        {provider === 'oss' ? (
          <Form.Item label="Endpoint 接入点" name="endpoint">
            <Input placeholder="例如：https://oss-cn-beijing.aliyuncs.com" />
          </Form.Item>
        ) : (
          <Form.Item label="七牛云存储区域 (Zone)" name="zone">
            <Select
              options={QINIU_ZONE_OPTIONS.map((z) => ({
                label: z.label,
                value: z.value,
              }))}
            />
          </Form.Item>
        )}

        <Flex gap={16} wrap>
          <Form.Item
            label="AccessKey ID"
            name="accessKeyId"
            style={{ flex: '1 1 260px' }}
          >
            <Input placeholder="填写 AccessKey ID" />
          </Form.Item>
          <Form.Item
            label="SecretAccessKey"
            name="secretAccessKey"
            style={{ flex: '1 1 260px' }}
          >
            <Input.Password placeholder="填写 SecretAccessKey" />
          </Form.Item>
        </Flex>

        <Flex gap={16} wrap>
          <Form.Item
            label="生成参考前缀 (API Prefix)"
            name="apiPrefix"
            style={{ flex: '1 1 220px' }}
          >
            <Input placeholder="seedance/" />
          </Form.Item>
          <Form.Item
            label="画布素材前缀 (Materials Prefix)"
            name="materialsPrefix"
            style={{ flex: '1 1 220px' }}
          >
            <Input placeholder="canvas-materials/" />
          </Form.Item>
        </Flex>

        <Flex justify="space-between" align="center" style={{ marginTop: 8 }}>
          <Button
            icon={<CloudUploadOutlined />}
            loading={testing}
            onClick={handleTest}
          >
            测试上传连通性
          </Button>
          <Button type="primary" icon={<SaveOutlined />} onClick={handleSave}>
            保存存储配置
          </Button>
        </Flex>
      </Form>
    </div>
  );
};
