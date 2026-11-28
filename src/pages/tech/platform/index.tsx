import {
  ApiOutlined,
  BugOutlined,
  CopyOutlined,
  DownloadOutlined,
  DownOutlined,
  EyeInvisibleOutlined,
  EyeOutlined,
  FileTextOutlined,
  LinkOutlined,
  PlusOutlined,
  SendOutlined,
} from '@ant-design/icons';
import {
  ModalForm,
  PageContainer,
  ProFormSelect,
  ProFormSwitch,
  ProFormText,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useSearchParams } from '@umijs/max';
import {
  App,
  Button,
  Card,
  Col,
  ConfigProvider,
  Dropdown,
  Empty,
  Flex,
  Popconfirm,
  Row,
  Select,
  Space,
  Spin,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { BrandLogo } from '@/components';
import {
  BIZ_SCOPE_META,
  SUPPLIER_DEPT_META,
} from '@/pages/governance/components/GovernanceScopeBar';
import { QuarkPillTrack } from '@/pages/quark/components/QuarkPillTrack';
import { novelApi } from '@/services/novel/api';
import type {
  ApiKeyDirection,
  PlatformPullConfig,
  TechApiKey,
} from '@/services/novel/types';
import { PlatformDocDrawer } from './PlatformDocDrawer';
import { PullGatewayConfigPanel } from './PullGatewayConfigPanel';
import { PullLiveDebugPanel } from './PullLiveDebugPanel';
import {
  PLATFORM_BIZ_META,
  PLATFORM_BIZ_ORDER,
  type PlatformPullBizKey,
} from './platformMeta';

const { Text } = Typography;

type WorkspaceSection = 'gateway' | 'debug' | 'outbound';

const PLATFORM_CHANNEL_OPTIONS = [
  '美团-小说业务',
  '阿里-夸克引入',
  '京东-图文业务',
  '京东-视频业务',
  '其他合作平台',
];

const IGNORED_LEGACY_CHANNELS = new Set([
  '通用开放API',
  '项目开放API',
  'AIGC大模型中台',
  '对象存储与公共基础设施',
]);

const DEPT_ORDER: Array<'meituan' | 'ali' | 'jd'> = ['meituan', 'ali', 'jd'];

function isValidPlatformBiz(raw: string | null): raw is PlatformPullBizKey {
  return Boolean(raw && PLATFORM_BIZ_ORDER.includes(raw as PlatformPullBizKey));
}

function maskSecret(s: string): string {
  if (!s) return '-';
  if (s.length <= 8) return '••••••••';
  return `${s.slice(0, 4)}••••••••••••${s.slice(-4)}`;
}

function getBrandKey(
  pk: string,
): 'quark' | 'meituan_novel' | 'jd_graphic' | 'jd_video' {
  if (pk === 'quark_account') return 'quark';
  if (pk === 'meituan_novel') return 'meituan_novel';
  if (pk === 'jd_graphic') return 'jd_graphic';
  return 'jd_video';
}

const TechPlatformPage: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();

  const initialBiz: PlatformPullBizKey = isValidPlatformBiz(
    searchParams.get('biz'),
  )
    ? (searchParams.get('biz') as PlatformPullBizKey)
    : 'meituan_novel';

  const initialSection: WorkspaceSection =
    searchParams.get('tab') === 'registry'
      ? 'outbound'
      : searchParams.get('sub') === 'debug'
        ? 'debug'
        : 'gateway';

  const [currentBiz, setCurrentBiz] = useState<PlatformPullBizKey>(initialBiz);
  const [section, setSection] = useState<WorkspaceSection>(initialSection);
  const [debugEndpointKey, setDebugEndpointKey] = useState<string | undefined>(
    undefined,
  );
  const [docDrawerOpen, setDocDrawerOpen] = useState(false);
  const [docDownloading, setDocDownloading] = useState(false);

  // 扩展/外部接口凭证筛选与编辑状态
  const [channelScope, setChannelScope] = useState<'current' | 'all'>(
    'current',
  );
  const [directionFilter, setDirectionFilter] = useState<
    'all' | ApiKeyDirection
  >('all');
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<TechApiKey | null>(null);
  const [revealedIds, setRevealedIds] = useState<Record<number, boolean>>({});

  useEffect(() => {
    const qBiz = searchParams.get('biz');
    const qTab = searchParams.get('tab');
    const qSub = searchParams.get('sub');
    if (isValidPlatformBiz(qBiz)) {
      setCurrentBiz(qBiz);
    }
    if (qTab === 'registry') {
      setSection('outbound');
    } else if (qSub === 'debug') {
      setSection('debug');
    } else if (qSub === 'gateway') {
      setSection('gateway');
    }
  }, [searchParams]);

  const currentMeta = PLATFORM_BIZ_META[currentBiz];

  const { data: pullConfigs = [], isLoading: configsLoading } = useQuery({
    queryKey: ['platform-pull-configs'],
    queryFn: () => novelApi.listPlatformPullConfigs(),
  });

  const { data: keys = [], isLoading: keysLoading } = useQuery({
    queryKey: ['tech-api-keys'],
    queryFn: () => novelApi.listTechKeys(),
  });

  const meituanConfig: PlatformPullConfig = useMemo(() => {
    const found = pullConfigs.find((c) => c.bizLine === 'meituan_novel');
    return (
      found || {
        bizLine: 'meituan_novel',
        enabled: true,
        supplierName: '贝壳AIGC内容管理平台',
        supplierCode: '',
        protocol: 'https',
        host: '',
        authMode: 'meituan_hmac_md5',
        appKey: '',
        appSecret: '',
        appSeverAuthStaticKey: '',
        strictSignCheck: true,
        requiredDateParam: '',
        ipWhitelist: '',
        rateLimitQps: 50,
        contactNote: '',
        updatedAt: 0,
        readyCount: 0,
      }
    );
  }, [pullConfigs]);

  const channelKeyCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const k of keys) {
      if (IGNORED_LEGACY_CHANNELS.has(k.channel)) continue;
      counts.set(k.channel, (counts.get(k.channel) || 0) + 1);
    }
    return counts;
  }, [keys]);

  const handleChangeBiz = (nextBiz: PlatformPullBizKey) => {
    setCurrentBiz(nextBiz);
    setDebugEndpointKey(undefined);
    if (!PLATFORM_BIZ_META[nextBiz].hasPullGateway) {
      setSection('outbound');
      setChannelScope('current');
    } else if (section === 'outbound') {
      setSection('gateway');
    }
    const nextParams = new URLSearchParams(searchParams);
    nextParams.set('biz', nextBiz);
    setSearchParams(nextParams, { replace: true });
  };

  const handleDownloadDoc = async (masked: boolean) => {
    setDocDownloading(true);
    try {
      const filename = `贝壳AIGC_美团小说_三方供稿拉取接口对接文档${masked ? '_脱敏版' : ''}.md`;
      await novelApi.downloadPlatformPullDoc('meituan_novel', filename, masked);
      message.success(`已下载 ${filename}`);
    } finally {
      setDocDownloading(false);
    }
  };

  const bizSelectOptions = useMemo(() => {
    return DEPT_ORDER.map((dk) => {
      const dept = SUPPLIER_DEPT_META[dk];
      return {
        label: dept.label,
        options: dept.projects.map((pk) => {
          const pm = BIZ_SCOPE_META[pk];
          const bMeta = PLATFORM_BIZ_META[pk as PlatformPullBizKey];
          const regCount = channelKeyCounts.get(bMeta.channelName) || 0;
          return {
            value: pk,
            hasPullGateway: bMeta.hasPullGateway,
            gatewayEnabled: meituanConfig.enabled,
            regCount,
            label: (
              <Space size={6} align="center">
                <BrandLogo brand={getBrandKey(pk)} size={14} />
                <span>{pm.label}</span>
              </Space>
            ),
          };
        }),
      };
    });
  }, [channelKeyCounts, meituanConfig.enabled]);

  const platformKeys = useMemo(() => {
    return keys.filter((k) => {
      if (IGNORED_LEGACY_CHANNELS.has(k.channel)) {
        return false;
      }
      if (
        directionFilter !== 'all' &&
        (k.direction || 'inbound') !== directionFilter
      ) {
        return false;
      }
      if (channelScope === 'current' && k.channel !== currentMeta.channelName) {
        return false;
      }
      return true;
    });
  }, [keys, directionFilter, channelScope, currentMeta.channelName]);

  const refreshAllConfigs = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['platform-pull-configs'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-config'] }),
      queryClient.invalidateQueries({ queryKey: ['platform-pull-doc'] }),
      queryClient.invalidateQueries({ queryKey: ['tech-api-keys'] }),
    ]);
  };

  const toggleReveal = (id: number) => {
    setRevealedIds((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const registryColumns: ColumnsType<TechApiKey> = [
    {
      title: '所属业务平台',
      dataIndex: 'channel',
      width: 145,
      render: (val: string) => <Tag color="geekblue">{val}</Tag>,
    },
    {
      title: '对接方式',
      dataIndex: 'direction',
      width: 110,
      render: (val: ApiKeyDirection) =>
        val === 'outbound' ? (
          <Tag color="purple">上传推送</Tag>
        ) : (
          <Tag color="blue">三方拉取</Tag>
        ),
    },
    {
      title: '接口名称',
      dataIndex: 'name',
      width: 185,
      render: (val: string) => (
        <Space size={6}>
          <LinkOutlined style={{ color: '#1677ff' }} />
          <Text strong>{val}</Text>
        </Space>
      ),
    },
    {
      title: '接口地址 (Endpoint)',
      dataIndex: 'endpoint',
      width: 240,
      ellipsis: true,
      render: (val: string) =>
        val ? (
          <Text code copyable={{ text: val }}>
            {val}
          </Text>
        ) : (
          '-'
        ),
    },
    {
      title: '账号标识 / AppKey',
      dataIndex: 'appKey',
      width: 175,
      render: (val: string) => (val ? <Text copyable>{val}</Text> : '-'),
    },
    {
      title: '接口密钥 / AppSecret',
      dataIndex: 'appSecret',
      width: 235,
      render: (_, r) => {
        const shown = Boolean(revealedIds[r.id]);
        return (
          <Space size={6}>
            <Text code>{shown ? r.appSecret : maskSecret(r.appSecret)}</Text>
            <a onClick={() => toggleReveal(r.id)}>
              {shown ? <EyeInvisibleOutlined /> : <EyeOutlined />}
            </a>
            <a
              onClick={async () => {
                await navigator.clipboard.writeText(r.appSecret);
                message.success('密钥已复制到剪贴板');
              }}
            >
              <CopyOutlined />
            </a>
          </Space>
        );
      },
    },
    {
      title: '启用',
      dataIndex: 'enabled',
      width: 90,
      render: (_, r) => (
        <Switch
          checked={r.enabled}
          checkedChildren="启用"
          unCheckedChildren="停用"
          onChange={async (checked) => {
            await novelApi.saveTechKey({ ...r, enabled: checked });
            message.success(checked ? '接口已启用' : '接口已停用');
            await refreshAllConfigs();
          }}
        />
      ),
    },
    {
      title: '备注',
      dataIndex: 'remark',
      ellipsis: true,
    },
    {
      title: '更新时间',
      dataIndex: 'updatedAt',
      width: 150,
      render: (val: number) =>
        val ? dayjs(val).format('YYYY-MM-DD HH:mm') : '-',
    },
    {
      title: '操作',
      key: 'actions',
      width: 110,
      fixed: 'right',
      render: (_, record) => (
        <Space size={10}>
          <a
            onClick={() => {
              setEditing(record);
              setModalOpen(true);
            }}
          >
            编辑
          </a>
          <Popconfirm
            title={`确认删除接口凭证「${record.name}」？`}
            onConfirm={async () => {
              await novelApi.deleteTechKey(record.id);
              message.success('接口记录已删除');
              await refreshAllConfigs();
            }}
          >
            <a style={{ color: '#ff4d4f' }}>删除</a>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  const registryCard = (
    <Card
      variant="outlined"
      style={{ borderRadius: 12, borderColor: '#e2e8f0' }}
      styles={{ body: { padding: 0 } }}
      title={
        <Space size={8}>
          <SendOutlined style={{ color: '#1677ff' }} />
          <Text strong style={{ fontSize: 15 }}>
            扩展接口与推送凭证登记台账
          </Text>
          <Tag>{`${platformKeys.length} 条记录`}</Tag>
        </Space>
      }
      extra={
        <Space wrap size={8}>
          <Select<'all' | ApiKeyDirection>
            value={directionFilter}
            style={{ width: 120 }}
            onChange={setDirectionFilter}
            options={[
              { label: '全部方式', value: 'all' },
              { label: '上传推送', value: 'outbound' },
              { label: '三方拉取', value: 'inbound' },
            ]}
          />
          <Select<'current' | 'all'>
            value={channelScope}
            style={{ width: 195 }}
            onChange={setChannelScope}
            options={[
              {
                label: `仅看当前（${currentMeta.channelName}）`,
                value: 'current',
              },
              { label: '查看全部业务平台', value: 'all' },
            ]}
          />
          <Button
            type="primary"
            icon={<PlusOutlined />}
            onClick={() => {
              setEditing(null);
              setModalOpen(true);
            }}
          >
            新增接口凭证
          </Button>
        </Space>
      }
    >
      <Table<TechApiKey>
        rowKey="id"
        loading={keysLoading}
        columns={registryColumns}
        dataSource={platformKeys}
        size="middle"
        pagination={{ pageSize: 8, hideOnSinglePage: true }}
        scroll={{ x: 1260 }}
        locale={{
          emptyText: (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description={
                currentMeta.hasPullGateway
                  ? '暂无扩展推送凭证记录，需要额外登记时可点击右上角新增'
                  : `「${currentMeta.title}」当前暂无外部对接接口；如后续开通三方 API，可点击右上角登记`
              }
            />
          ),
        }}
      />
    </Card>
  );

  return (
    <ConfigProvider variant="outlined">
      <PageContainer
        title={false}
        breadcrumb={undefined}
        style={{ background: 'transparent' }}
      >
        {/* 独立干净的顶部导航卡 */}
        <Card
          variant="outlined"
          style={{
            borderRadius: 12,
            borderColor: '#e2e8f0',
            marginBottom: 14,
          }}
          styles={{ body: { padding: '12px 18px' } }}
        >
          <Flex justify="space-between" align="center" wrap gap={12}>
            <Flex align="center" gap={12} wrap>
              <Space size={8} align="center">
                <Text type="secondary" style={{ fontSize: 13 }}>
                  对接业务
                </Text>
                <Select<PlatformPullBizKey>
                  value={currentBiz}
                  style={{ width: 225 }}
                  onChange={handleChangeBiz}
                  options={bizSelectOptions}
                  optionRender={(opt) => {
                    const data = opt.data as {
                      hasPullGateway?: boolean;
                      gatewayEnabled?: boolean;
                      regCount?: number;
                    };
                    return (
                      <Flex
                        justify="space-between"
                        align="center"
                        gap={8}
                        style={{ width: '100%' }}
                      >
                        <span>{opt.label}</span>
                        {data.hasPullGateway ? (
                          <Tag
                            color={data.gatewayEnabled ? 'success' : 'default'}
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {data.gatewayEnabled ? '已接入网关' : '网关暂停'}
                          </Tag>
                        ) : (
                          <Tag style={{ margin: 0, fontSize: 11 }}>
                            {data.regCount
                              ? `${data.regCount} 条凭证`
                              : '表格流转'}
                          </Tag>
                        )}
                      </Flex>
                    );
                  }}
                />
              </Space>

              <span
                style={{
                  width: 1,
                  height: 20,
                  background: '#e2e8f0',
                  display: 'inline-block',
                }}
              />

              {currentMeta.hasPullGateway ? (
                <QuarkPillTrack<WorkspaceSection>
                  value={section}
                  onChange={setSection}
                  nowrap
                  items={[
                    {
                      key: 'gateway',
                      label: '网关与密钥配置',
                      icon: <ApiOutlined />,
                    },
                    {
                      key: 'debug',
                      label: '在线签名联调',
                      icon: <BugOutlined />,
                    },
                    {
                      key: 'outbound',
                      label: '扩展凭证登记',
                      icon: <SendOutlined />,
                    },
                  ]}
                />
              ) : (
                <Space size={6} wrap>
                  <Tag style={{ margin: 0 }}>
                    无外部平台接口 · 表格导入导出交付
                  </Tag>
                  <Tag color="blue" style={{ margin: 0 }}>
                    {currentMeta.authBadge}
                  </Tag>
                </Space>
              )}
            </Flex>

            <Space size={8} wrap>
              {currentMeta.hasPullGateway ? (
                <>
                  <Button
                    icon={<EyeOutlined />}
                    onClick={() => setDocDrawerOpen(true)}
                  >
                    预览对接文档
                  </Button>
                  <Space.Compact>
                    <Button
                      type="primary"
                      icon={<DownloadOutlined />}
                      loading={docDownloading}
                      onClick={() => handleDownloadDoc(false)}
                    >
                      下载 .md 文档
                    </Button>
                    <Dropdown
                      menu={{
                        items: [
                          {
                            key: 'full',
                            label: '下载完整版（含真实密钥，私密交付）',
                            onClick: () => handleDownloadDoc(false),
                          },
                          {
                            key: 'masked',
                            label: '下载脱敏版（密钥掩码，群发评审）',
                            onClick: () => handleDownloadDoc(true),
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
                </>
              ) : (
                <Button
                  type="primary"
                  ghost
                  onClick={() => history.push(currentMeta.workspacePath)}
                >
                  前往{currentMeta.readyHint}
                </Button>
              )}
              <Button
                icon={<FileTextOutlined />}
                onClick={() => history.push('/tech/logs')}
              >
                调用日志
              </Button>
            </Space>
          </Flex>
        </Card>

        {/* 主内容区 */}
        {configsLoading ? (
          <Flex justify="center" align="center" style={{ minHeight: 320 }}>
            <Spin size="large" />
          </Flex>
        ) : currentMeta.hasPullGateway ? (
          <>
            {section === 'gateway' && (
              <PullGatewayConfigPanel
                config={meituanConfig}
                onSaved={async () => {
                  await refreshAllConfigs();
                }}
                onJumpDebug={(epKey) => {
                  setDebugEndpointKey(epKey);
                  setSection('debug');
                }}
              />
            )}
            {section === 'debug' && (
              <PullLiveDebugPanel
                config={meituanConfig}
                initialEndpointKey={debugEndpointKey}
              />
            )}
            {section === 'outbound' && registryCard}
          </>
        ) : (
          <Flex vertical gap={14}>
            <Card
              variant="outlined"
              style={{ borderRadius: 12, borderColor: '#e2e8f0' }}
            >
              <Flex justify="space-between" align="center" wrap gap={12}>
                <Space size={12} align="center">
                  <BrandLogo brand={getBrandKey(currentBiz)} size={28} />
                  <Flex vertical gap={2}>
                    <Space size={8} align="center">
                      <Text strong style={{ fontSize: 15 }}>
                        {currentMeta.title}
                      </Text>
                      <Tag style={{ margin: 0 }}>暂未接入外部接口</Tag>
                    </Space>
                    <Text type="secondary" style={{ fontSize: 13 }}>
                      {currentMeta.modeDesc}
                    </Text>
                  </Flex>
                </Space>
                <Button
                  type="primary"
                  onClick={() => history.push(currentMeta.workspacePath)}
                >
                  进入{currentMeta.readyHint} →
                </Button>
              </Flex>
            </Card>
            {registryCard}
          </Flex>
        )}

        {currentMeta.hasPullGateway && (
          <PlatformDocDrawer
            open={docDrawerOpen}
            bizLine="meituan_novel"
            onClose={() => setDocDrawerOpen(false)}
          />
        )}

        <ModalForm<Partial<TechApiKey>>
          key={
            editing ? `edit-${editing.id}` : `new-${currentBiz}-${modalOpen}`
          }
          title={
            editing
              ? `编辑平台接口：${editing.name}`
              : `新增平台接口（${currentMeta.channelName}）`
          }
          open={modalOpen}
          onOpenChange={setModalOpen}
          width={600}
          modalProps={{ destroyOnHidden: true }}
          initialValues={
            editing || {
              direction: 'outbound',
              channel: currentMeta.channelName,
              enabled: true,
            }
          }
          onFinish={async (values) => {
            await novelApi.saveTechKey({
              ...editing,
              ...values,
              scopeType: 'project',
              projectKeys: [],
              extraConfig: editing?.extraConfig || '',
            });
            message.success('平台接口配置已保存');
            await refreshAllConfigs();
            return true;
          }}
        >
          <Row gutter={16}>
            <Col span={12}>
              <ProFormSelect
                name="channel"
                label="所属业务平台"
                options={PLATFORM_CHANNEL_OPTIONS.map((v) => ({
                  label: v,
                  value: v,
                }))}
                rules={[{ required: true, message: '请选择所属业务平台' }]}
              />
            </Col>
            <Col span={12}>
              <ProFormSelect
                name="direction"
                label="对接方式"
                options={[
                  { label: '上传推送至外部平台', value: 'outbound' },
                  { label: '三方平台来拉取', value: 'inbound' },
                ]}
                rules={[{ required: true, message: '请选择对接方式' }]}
              />
            </Col>
            <Col span={12}>
              <ProFormText
                name="name"
                label="接口名称"
                placeholder={`如：${currentMeta.title}推送网关`}
                rules={[{ required: true, message: '请输入接口名称' }]}
              />
            </Col>
            <Col span={12}>
              <ProFormText
                name="endpoint"
                label="接口地址 (Endpoint)"
                placeholder="https://..."
              />
            </Col>
            <Col span={10}>
              <ProFormText
                name="appKey"
                label="账号标识 / AppKey"
                rules={[{ required: true, message: '请输入 AppKey' }]}
              />
            </Col>
            <Col span={10}>
              <ProFormText.Password
                name="appSecret"
                label="接口密钥 / AppSecret"
                rules={[{ required: true, message: '请输入 AppSecret' }]}
              />
            </Col>
            <Col span={4}>
              <ProFormSwitch name="enabled" label="启用" />
            </Col>
          </Row>
          <ProFormText name="remark" label="备注说明" />
        </ModalForm>
      </PageContainer>
    </ConfigProvider>
  );
};

export default TechPlatformPage;
