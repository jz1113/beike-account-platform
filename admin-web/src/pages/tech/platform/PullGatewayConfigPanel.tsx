import {
  ApiOutlined,
  CopyOutlined,
  DownloadOutlined,
  DownOutlined,
  EyeInvisibleOutlined,
  EyeOutlined,
  QuestionCircleOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
} from '@ant-design/icons';
import { history } from '@umijs/max';
import {
  App,
  Button,
  Card,
  Col,
  Collapse,
  Dropdown,
  Flex,
  Form,
  Input,
  InputNumber,
  Popconfirm,
  Row,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import dayjs from 'dayjs';
import React, { useEffect, useRef, useState } from 'react';
import { platformApi } from '@/services/manage/platform';
import type { PlatformPullConfig } from '@/services/manage/types';
import {
  MEITUAN_STANDARD_ENDPOINTS,
  PLATFORM_BIZ_META,
  type StandardEndpointSpec,
} from './platformMeta';

const { Text } = Typography;

function randomCharsFromAlphabet(alphabet: string, length: number): string {
  const cryptoObj =
    typeof globalThis !== 'undefined' ? globalThis.crypto : undefined;
  if (!cryptoObj || typeof cryptoObj.getRandomValues !== 'function') {
    throw new Error(
      '当前浏览器环境不支持安全随机数生成（crypto.getRandomValues），请手动输入密钥',
    );
  }
  const size = alphabet.length;
  const maxUnbiased = Math.floor(256 / size) * size;
  const buf = new Uint8Array(Math.max(length * 2, 16));
  let out = '';
  while (out.length < length) {
    cryptoObj.getRandomValues(buf);
    for (let i = 0; i < buf.length && out.length < length; i++) {
      const byte = buf[i];
      if (byte < maxUnbiased) {
        out += alphabet[byte % size];
      }
    }
  }
  return out;
}

function randomHex(length: number): string {
  return randomCharsFromAlphabet('0123456789abcdef', length);
}

function randomAlphaNum(length: number): string {
  return randomCharsFromAlphabet(
    'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789',
    length,
  );
}

export interface PullGatewayConfigPanelProps {
  config: PlatformPullConfig;
  onSaved: (saved: PlatformPullConfig) => Promise<void>;
  onJumpDebug: (endpointKey: string) => void;
  onPreviewDoc: () => void;
  onDownloadDoc: (masked: boolean) => Promise<void>;
  docDownloading?: boolean;
}

export const PullGatewayConfigPanel: React.FC<PullGatewayConfigPanelProps> = ({
  config,
  onSaved,
  onJumpDebug,
  onPreviewDoc,
  onDownloadDoc,
  docDownloading,
}) => {
  const { message } = App.useApp();
  const [form] = Form.useForm<PlatformPullConfig>();
  const [showSecret, setShowSecret] = useState(false);
  const [showStaticKey, setShowStaticKey] = useState(false);
  const [saving, setSaving] = useState(false);

  const enabledWatch = Form.useWatch('enabled', form) ?? config.enabled;
  const strictWatch =
    Form.useWatch('strictSignCheck', form) ?? config.strictSignCheck;
  const protocolWatch = Form.useWatch('protocol', form) ?? config.protocol;
  const hostWatch = Form.useWatch('host', form) ?? config.host;
  const supplierNameWatch =
    Form.useWatch('supplierName', form) ?? config.supplierName;
  const supplierCodeWatch =
    Form.useWatch('supplierCode', form) ?? config.supplierCode;
  const appSecretWatch = Form.useWatch('appSecret', form) ?? config.appSecret;
  const staticKeyWatch =
    Form.useWatch('appSeverAuthStaticKey', form) ??
    config.appSeverAuthStaticKey;
  const requiredDateParamWatch =
    Form.useWatch('requiredDateParam', form) ?? config.requiredDateParam;

  const meta = PLATFORM_BIZ_META.meituan_novel;
  const lastConfigSignatureRef = useRef<string | null>(null);
  const configSignature = `${config.bizLine}:${config.updatedAt ?? ''}`;

  useEffect(() => {
    const versionChanged = lastConfigSignatureRef.current !== configSignature;
    if (!versionChanged && form.isFieldsTouched()) {
      return;
    }
    lastConfigSignatureRef.current = configSignature;
    form.setFieldsValue(config);
    setShowSecret(false);
    setShowStaticKey(false);
  }, [config, configSignature, form]);

  const copyText = async (text: string, tip: string) => {
    if (!text) {
      message.warning('当前字段为空，暂无可复制内容');
      return;
    }
    try {
      await navigator.clipboard.writeText(text);
      message.success(tip);
    } catch {
      message.warning('剪贴板受限，请手动选择复制');
    }
  };

  const trimmedHost = (hostWatch || '').trim();
  const liveBaseUrl = trimmedHost
    ? `${protocolWatch || 'https'}://${trimmedHost}`
    : '';

  const compactCredCard = [
    `【${meta.title} · 三方拉取对接凭证卡】`,
    `供稿主体：${supplierNameWatch || config.supplierName}`,
    ...(supplierCodeWatch ? [`合作编码：${supplierCodeWatch}`] : []),
    `服务网关：${liveBaseUrl || '（待配置域名）'}`,
    `验签方式：${meta.authBadge}`,
    `APP_SECRET：${appSecretWatch || ''}`,
    `appSeverAuthStaticKey：${staticKeyWatch || ''}`,
    ...(requiredDateParamWatch
      ? [`必填日期参数：${requiredDateParamWatch}`]
      : []),
    `标准接口数：${MEITUAN_STANDARD_ENDPOINTS.length} 个（完整字段字典与签名代码见配套 .md 对接文档）`,
  ].join('\n');

  const handleFinish = async (values: PlatformPullConfig) => {
    if (saving) return;
    setSaving(true);
    try {
      const saved = await platformApi.savePlatformPullConfig('meituan_novel', {
        ...config,
        ...values,
        authMode: 'meituan_hmac_md5',
        appKey: values.appKey || config.appKey || '',
      });
      lastConfigSignatureRef.current = `${saved.bizLine}:${saved.updatedAt ?? ''}`;
      form.setFieldsValue(saved);
      message.success('美团小说网关配置与验签密钥已保存');
      await onSaved(saved);
    } catch (err) {
      message.error(
        err instanceof Error ? err.message : '保存美团小说网关配置失败',
      );
    } finally {
      setSaving(false);
    }
  };

  const endpointColumns: ColumnsType<StandardEndpointSpec> = [
    {
      title: '编号',
      dataIndex: 'code',
      width: 68,
      render: (val: string) => <Text strong>{val}</Text>,
    },
    {
      title: '请求方法与路径',
      dataIndex: 'path',
      width: 230,
      render: (_, row) => (
        <Space size={6}>
          <Tag color="blue" style={{ margin: 0, fontSize: 11 }}>
            {row.method}
          </Tag>
          <Text code copyable={{ text: row.path }} style={{ fontSize: 12.5 }}>
            {row.path}
          </Text>
        </Space>
      ),
    },
    {
      title: '接口说明',
      dataIndex: 'name',
      width: 175,
      render: (val: string) => <Text>{val}</Text>,
    },
    {
      title: '必传参数',
      dataIndex: 'requiredParams',
      width: 205,
      render: (val: string) => (
        <Space size={4} wrap>
          {val.split(',').map((param) => {
            const p = param.trim();
            return (
              <Tag key={p} style={{ margin: 0, fontSize: 11.5 }}>
                {p}
              </Tag>
            );
          })}
        </Space>
      ),
    },
    {
      title: '完整请求模板',
      key: 'fullUrl',
      ellipsis: true,
      render: (_, row) => {
        const fullUrl = liveBaseUrl
          ? `${liveBaseUrl}${row.path}?${row.queryTemplate}`
          : `${row.path}?${row.queryTemplate}`;
        return (
          <Text code copyable={{ text: fullUrl }} style={{ fontSize: 12 }}>
            {fullUrl}
          </Text>
        );
      },
    },
    {
      title: '操作',
      key: 'action',
      width: 108,
      align: 'right',
      render: (_, row) => (
        <Button
          type="link"
          size="small"
          style={{ padding: 0 }}
          onClick={() => onJumpDebug(row.key)}
        >
          在线联调 →
        </Button>
      ),
    },
  ];

  return (
    <Flex vertical gap={14}>
      {/* 卡片 1：单行精简状态概览与对接文档入口（避免多处重复按钮） */}
      <Card
        variant="outlined"
        style={{
          borderRadius: 12,
          borderColor: 'var(--ant-color-border-secondary)',
        }}
        styles={{ body: { padding: '12px 18px' } }}
      >
        <Flex justify="space-between" align="center" wrap gap={12}>
          <Space size={10} wrap>
            <Tag
              color={enabledWatch ? 'success' : 'default'}
              style={{ margin: 0 }}
            >
              {enabledWatch ? '网关运行中' : '网关已暂停'}
            </Tag>
            <Tag color="purple" style={{ margin: 0 }}>
              {meta.authBadge}
            </Tag>
            <Space size={6}>
              <Text type="secondary" style={{ fontSize: 12.5 }}>
                公网网关：
              </Text>
              <Text
                code
                copyable={{ text: liveBaseUrl || '待配置' }}
                style={{ fontSize: 12.5 }}
              >
                {liveBaseUrl || '待配置域名'}
              </Text>
            </Space>
            <Tag
              color="blue"
              style={{ margin: 0, cursor: 'pointer' }}
              onClick={() => history.push(meta.workspacePath)}
            >
              {`可拉取 ${config.readyCount} ${meta.readyUnit} →`}
            </Tag>
          </Space>

          <Space size={8} wrap>
            <Button
              size="small"
              icon={<CopyOutlined />}
              onClick={() =>
                void copyText(
                  compactCredCard,
                  '已复制精简密钥凭证卡，可直接发送给美团研发',
                )
              }
            >
              复制精简密钥卡
            </Button>
            <Button size="small" icon={<EyeOutlined />} onClick={onPreviewDoc}>
              预览对接文档
            </Button>
            <Space.Compact size="small">
              <Button
                type="primary"
                icon={<DownloadOutlined />}
                loading={docDownloading}
                onClick={() => void onDownloadDoc(false)}
              >
                下载 .md 文档
              </Button>
              <Dropdown
                menu={{
                  items: [
                    {
                      key: 'full',
                      label: '完整版（含真实密钥，私密交付）',
                      onClick: () => void onDownloadDoc(false),
                    },
                    {
                      key: 'masked',
                      label: '脱敏版（密钥打码，群发评审）',
                      onClick: () => void onDownloadDoc(true),
                    },
                  ],
                }}
              >
                <Button
                  type="primary"
                  icon={<DownOutlined />}
                  loading={docDownloading}
                />
              </Dropdown>
            </Space.Compact>
          </Space>
        </Flex>
      </Card>

      {/* 卡片 2：全宽单栏网关域名与验签密钥配置表单 */}
      <Card
        variant="outlined"
        style={{
          borderRadius: 12,
          borderColor: 'var(--ant-color-border-secondary)',
        }}
        title={
          <Space size={8}>
            <SafetyCertificateOutlined style={{ color: 'var(--ant-blue-7)' }} />
            <Text strong style={{ fontSize: 15 }}>
              网关域名与验签密钥配置
            </Text>
          </Space>
        }
        extra={
          config.updatedAt ? (
            <Text type="secondary" style={{ fontSize: 12 }}>
              最近保存：{dayjs(config.updatedAt).format('YYYY-MM-DD HH:mm')}
            </Text>
          ) : null
        }
      >
        <Form
          form={form}
          layout="vertical"
          initialValues={config}
          onFinish={handleFinish}
        >
          {/* 第 1 行：主体与编码 */}
          <Row gutter={16}>
            <Col xs={24} md={14}>
              <Form.Item
                name="supplierName"
                label="供应商签约主体名称"
                rules={[
                  { required: true, message: '请输入供应商签约主体名称' },
                ]}
              >
                <Input placeholder="如：贝壳AGI" />
              </Form.Item>
            </Col>
            <Col xs={24} md={10}>
              <Form.Item name="supplierCode" label="合作方 / 供应商编码">
                <Input placeholder="选填，如 cpid / supplierId" />
              </Form.Item>
            </Col>
          </Row>

          {/* 第 2 行：协议与公网网关域名 */}
          <Row gutter={16}>
            <Col xs={24} md={6}>
              <Form.Item
                name="protocol"
                label="网关协议"
                rules={[{ required: true }]}
              >
                <Select
                  options={[
                    { label: 'https（推荐）', value: 'https' },
                    { label: 'http', value: 'http' },
                  ]}
                />
              </Form.Item>
            </Col>
            <Col xs={24} md={18}>
              <Form.Item
                name="host"
                label="提供给美团的公网网关域名 (host)"
                rules={[{ required: true, message: '请填写公网网关域名' }]}
              >
                <Input placeholder="如：api.beikeagc.online" />
              </Form.Item>
            </Col>
          </Row>

          {/* 第 3 行：两大核心密钥 */}
          <Row gutter={16}>
            <Col xs={24} md={12}>
              <Form.Item label="APP_SECRET（提供给美团侧的签名私钥）" required>
                <Space.Compact style={{ width: '100%' }}>
                  <Form.Item
                    name="appSecret"
                    noStyle
                    rules={[
                      {
                        required: true,
                        message: '请填写或随机生成 APP_SECRET',
                      },
                    ]}
                  >
                    <Input
                      type={showSecret ? 'text' : 'password'}
                      placeholder="16~64 位十六进制密钥"
                      style={{
                        fontFamily:
                          'ui-monospace, SFMono-Regular, Menlo, monospace',
                      }}
                      suffix={
                        <Space size={8}>
                          <Tooltip title={showSecret ? '隐藏明文' : '显示明文'}>
                            <span
                              style={{
                                cursor: 'pointer',
                                color: 'var(--ant-color-text-secondary)',
                              }}
                              onClick={() => setShowSecret((v) => !v)}
                            >
                              {showSecret ? (
                                <EyeInvisibleOutlined />
                              ) : (
                                <EyeOutlined />
                              )}
                            </span>
                          </Tooltip>
                          <Tooltip title="复制 APP_SECRET">
                            <CopyOutlined
                              style={{
                                cursor: 'pointer',
                                color: 'var(--ant-color-text-secondary)',
                              }}
                              onClick={() =>
                                copyText(
                                  form.getFieldValue('appSecret') || '',
                                  'APP_SECRET 已复制',
                                )
                              }
                            />
                          </Tooltip>
                        </Space>
                      }
                    />
                  </Form.Item>
                  <Popconfirm
                    title="确认重新生成 APP_SECRET？"
                    description="生成后需点击「保存配置」，并同步更新给美团侧。"
                    onConfirm={() => {
                      try {
                        form.setFieldValue('appSecret', randomHex(32));
                        setShowSecret(true);
                        message.info(
                          '已生成新 APP_SECRET，请点击「保存配置」生效',
                        );
                      } catch (err) {
                        message.error(
                          err instanceof Error
                            ? err.message
                            : '生成随机 APP_SECRET 失败',
                        );
                      }
                    }}
                  >
                    <Button icon={<ReloadOutlined />}>随机生成</Button>
                  </Popconfirm>
                </Space.Compact>
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item label="appSeverAuthStaticKey（美团静态盐）" required>
                <Space.Compact style={{ width: '100%' }}>
                  <Form.Item
                    name="appSeverAuthStaticKey"
                    noStyle
                    rules={[
                      {
                        required: true,
                        message: '请填写或随机生成静态盐 Key',
                      },
                    ]}
                  >
                    <Input
                      type={showStaticKey ? 'text' : 'password'}
                      placeholder="8~16 位静态盐字符串"
                      style={{
                        fontFamily:
                          'ui-monospace, SFMono-Regular, Menlo, monospace',
                      }}
                      suffix={
                        <Space size={8}>
                          <Tooltip
                            title={showStaticKey ? '隐藏明文' : '显示明文'}
                          >
                            <span
                              style={{
                                cursor: 'pointer',
                                color: 'var(--ant-color-text-secondary)',
                              }}
                              onClick={() => setShowStaticKey((v) => !v)}
                            >
                              {showStaticKey ? (
                                <EyeInvisibleOutlined />
                              ) : (
                                <EyeOutlined />
                              )}
                            </span>
                          </Tooltip>
                          <Tooltip title="复制静态盐 Key">
                            <CopyOutlined
                              style={{
                                cursor: 'pointer',
                                color: 'var(--ant-color-text-secondary)',
                              }}
                              onClick={() =>
                                copyText(
                                  form.getFieldValue('appSeverAuthStaticKey') ||
                                    '',
                                  '静态盐 Key 已复制',
                                )
                              }
                            />
                          </Tooltip>
                        </Space>
                      }
                    />
                  </Form.Item>
                  <Popconfirm
                    title="确认重新生成静态盐 Key？"
                    description="生成后需点击「保存配置」，并同步更新给美团侧。"
                    onConfirm={() => {
                      try {
                        form.setFieldValue(
                          'appSeverAuthStaticKey',
                          randomAlphaNum(8),
                        );
                        setShowStaticKey(true);
                        message.info(
                          '已生成新静态盐 Key，请点击「保存配置」生效',
                        );
                      } catch (err) {
                        message.error(
                          err instanceof Error
                            ? err.message
                            : '生成随机静态盐 Key 失败',
                        );
                      }
                    }}
                  >
                    <Button icon={<ReloadOutlined />}>随机生成</Button>
                  </Popconfirm>
                </Space.Compact>
              </Form.Item>
            </Col>
          </Row>

          {/* 折叠高级安全与限流选填项 */}
          <Collapse
            ghost
            size="small"
            style={{
              marginBottom: 12,
              background: 'var(--ant-color-fill-tertiary)',
              borderRadius: 8,
            }}
            items={[
              {
                key: 'advanced',
                label: (
                  <Text type="secondary" style={{ fontSize: 13 }}>
                    高级安全与限流选填项（IP 白名单 / 强制日期参数 / 并发阈值 /
                    对接备注）
                  </Text>
                ),
                children: (
                  <Row gutter={16} style={{ paddingTop: 6 }}>
                    <Col xs={24} md={6}>
                      <Form.Item
                        name="requiredDateParam"
                        label={
                          <Space size={4}>
                            <span>强制签名日期参数</span>
                            <Tooltip title="仅当双方约定在 sign 中额外拼接日期字段（如 date 或 timestamp）时填写；留空则仅按业务参数排序验签">
                              <QuestionCircleOutlined
                                style={{
                                  color: 'var(--ant-color-text-secondary)',
                                }}
                              />
                            </Tooltip>
                          </Space>
                        }
                      >
                        <Input placeholder="选填，如 date / timestamp" />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={4}>
                      <Form.Item name="rateLimitQps" label="建议并发阈值 (QPS)">
                        <InputNumber
                          min={1}
                          max={500}
                          style={{ width: '100%' }}
                          placeholder="50"
                        />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={7}>
                      <Form.Item
                        name="ipWhitelist"
                        label="合作平台出口 IP 白名单"
                      >
                        <Input placeholder="多个用逗号分隔，留空不限制" />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={7}>
                      <Form.Item name="contactNote" label="对接人 / 备注说明">
                        <Input placeholder="选填，将写入配套 .md 对接文档" />
                      </Form.Item>
                    </Col>
                  </Row>
                ),
              },
            ]}
          />

          {/* 底部开关与保存操作栏 */}
          <Flex
            justify="space-between"
            align="center"
            wrap
            gap={12}
            style={{
              borderTop: '1px solid var(--ant-color-border-secondary)',
              paddingTop: 14,
            }}
          >
            <Space size={24} wrap>
              <Space size={8}>
                <Form.Item name="enabled" valuePropName="checked" noStyle>
                  <Switch checkedChildren="开启" unCheckedChildren="停用" />
                </Form.Item>
                <Text>对外开放拉取网关</Text>
              </Space>
              <Space size={8}>
                <Form.Item
                  name="strictSignCheck"
                  valuePropName="checked"
                  noStyle
                >
                  <Switch checkedChildren="严格" unCheckedChildren="放行" />
                </Form.Item>
                <Text>
                  严格 sign 验签校验
                  {!strictWatch && (
                    <Text
                      type="warning"
                      style={{ marginLeft: 6, fontSize: 12 }}
                    >
                      （当前仅建议内网调试时放行）
                    </Text>
                  )}
                </Text>
              </Space>
            </Space>

            <Space size={10} wrap>
              <Button onClick={() => form.setFieldsValue(config)}>重置</Button>
              <Button
                type="primary"
                loading={saving}
                onClick={() => form.submit()}
              >
                保存配置
              </Button>
            </Space>
          </Flex>
        </Form>
      </Card>

      {/* 卡片 3：全宽美团标准对外拉取接口清单 */}
      <Card
        variant="outlined"
        style={{
          borderRadius: 12,
          borderColor: 'var(--ant-color-border-secondary)',
        }}
        styles={{ body: { padding: 0 } }}
        title={
          <Space size={8}>
            <ApiOutlined style={{ color: 'var(--ant-blue-7)' }} />
            <Text strong style={{ fontSize: 15 }}>
              美团小说三方供稿标准拉取接口清单
            </Text>
            <Tag color="blue">
              {`${MEITUAN_STANDARD_ENDPOINTS.length} 个标准 GET 接口`}
            </Tag>
          </Space>
        }
      >
        <Table<StandardEndpointSpec>
          rowKey="key"
          size="middle"
          pagination={false}
          dataSource={MEITUAN_STANDARD_ENDPOINTS}
          columns={endpointColumns}
          scroll={{ x: 960 }}
        />
      </Card>
    </Flex>
  );
};
