import {
  ApiOutlined,
  BellOutlined,
  BugOutlined,
  CopyOutlined,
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
  ProCard,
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
  Empty,
  Flex,
  Popconfirm,
  Row,
  Select,
  Space,
  Spin,
  Switch,
  Table,
  Tabs,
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
import { platformApi } from '@/services/manage/platform';
import type {
  ApiKeyDirection,
  DailyReportConfig,
  PlatformPullConfig,
  TechApiKey,
} from '@/services/manage/types';
import { DailyReportConfigPanel } from './DailyReportConfigPanel';
import { PlatformDocDrawer } from './PlatformDocDrawer';
import { PullGatewayConfigPanel } from './PullGatewayConfigPanel';
import { PullLiveDebugPanel } from './PullLiveDebugPanel';
import {
  PLATFORM_BIZ_META,
  PLATFORM_BIZ_ORDER,
  type PlatformPullBizKey,
} from './platformMeta';

const { Text } = Typography;

type WorkspaceTab = 'gateway' | 'daily' | 'debug' | 'outbound';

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

function resolveTabFromParams(
  biz: PlatformPullBizKey,
  params: URLSearchParams,
): WorkspaceTab {
  const hasGateway = PLATFORM_BIZ_META[biz].hasPullGateway;
  const qTab = params.get('tab');
  const qSub = params.get('sub');
  if (qTab === 'registry' || qTab === 'outbound') return 'outbound';
  if (qTab === 'daily') return 'daily';
  if (hasGateway && (qTab === 'debug' || qSub === 'debug')) return 'debug';
  return hasGateway ? 'gateway' : 'daily';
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

  const [currentBiz, setCurrentBiz] = useState<PlatformPullBizKey>(initialBiz);
  const [activeTab, setActiveTab] = useState<WorkspaceTab>(() =>
    resolveTabFromParams(initialBiz, searchParams),
  );
  const [debugEndpointKey, setDebugEndpointKey] = useState<string | undefined>(
    undefined,
  );
  const [docDrawerOpen, setDocDrawerOpen] = useState(false);
  const [docDownloading, setDocDownloading] = useState(false);

  // 扩展凭证筛选与编辑弹窗状态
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
    const resolvedBiz = isValidPlatformBiz(qBiz) ? qBiz : currentBiz;
    if (isValidPlatformBiz(qBiz)) {
      setCurrentBiz(qBiz);
    }
    const qTab = searchParams.get('tab');
    const qSub = searchParams.get('sub');
    if (qTab || qSub) {
      setActiveTab(resolveTabFromParams(resolvedBiz, searchParams));
    }
  }, [searchParams, currentBiz]);

  const currentMeta = PLATFORM_BIZ_META[currentBiz];

  const { data: pullConfigs = [], isLoading: configsLoading } = useQuery({
    queryKey: ['platform-pull-configs'],
    queryFn: () => platformApi.listPlatformPullConfigs(),
  });

  const { data: dailyOverview, isLoading: dailyLoading } = useQuery({
    queryKey: ['tech-daily-reports'],
    queryFn: () => platformApi.listDailyReports(),
  });

  const { data: keys = [], isLoading: keysLoading } = useQuery({
    queryKey: ['tech-api-keys'],
    queryFn: () => platformApi.listTechKeys(),
  });

  const meituanConfig: PlatformPullConfig = useMemo(() => {
    const found = pullConfigs.find((c) => c.bizLine === 'meituan_novel');
    return (
      found || {
        bizLine: 'meituan_novel',
        enabled: true,
        supplierName: '贝壳AGI',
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

  const dailyConfigsByBiz = useMemo(() => {
    const map = new Map<string, DailyReportConfig>();
    for (const cfg of dailyOverview?.configs || []) {
      map.set(cfg.bizLine, cfg);
    }
    return map;
  }, [dailyOverview]);

  const currentDailyConfig: DailyReportConfig = useMemo(() => {
    return (
      dailyConfigsByBiz.get(currentBiz) || {
        bizLine: currentBiz,
        enabled: false,
        channelType: 'wecom',
        webhookUrl: '',
        webhookMasked: '',
        hasWebhook: false,
        deadline: '18:00',
        skipWeekend: false,
        lastSentDate: '',
        lastSentAt: 0,
        lastStatus: '',
        lastError: '',
        updatedBy: '',
        updatedAt: 0,
      }
    );
  }, [dailyConfigsByBiz, currentBiz]);

  const handleChangeBiz = (nextBiz: PlatformPullBizKey) => {
    setCurrentBiz(nextBiz);
    setDebugEndpointKey(undefined);
    const hasGateway = PLATFORM_BIZ_META[nextBiz].hasPullGateway;
    const nextTab: WorkspaceTab = hasGateway
      ? activeTab === 'daily' || activeTab === 'outbound'
        ? activeTab
        : 'gateway'
      : activeTab === 'outbound'
        ? 'outbound'
        : 'daily';
    setActiveTab(nextTab);
    const nextParams = new URLSearchParams(searchParams);
    nextParams.set('biz', nextBiz);
    nextParams.set('tab', nextTab);
    nextParams.delete('sub');
    setSearchParams(nextParams, { replace: true });
  };

  const handleChangeTab = (nextTab: WorkspaceTab) => {
    setActiveTab(nextTab);
    const nextParams = new URLSearchParams(searchParams);
    nextParams.set('biz', currentBiz);
    nextParams.set('tab', nextTab);
    nextParams.delete('sub');
    setSearchParams(nextParams, { replace: true });
  };

  const handleDownloadDoc = async (masked: boolean) => {
    setDocDownloading(true);
    try {
      const filename = `贝壳AGI_美团小说_三方供稿拉取接口对接文档${masked ? '_脱敏版' : ''}.md`;
      await platformApi.downloadPlatformPullDoc('meituan_novel', filename, masked);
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
          const dailyCfg = dailyConfigsByBiz.get(pk);
          return {
            value: pk,
            hasPullGateway: bMeta.hasPullGateway,
            gatewayEnabled: meituanConfig.enabled,
            dailyEnabled: Boolean(dailyCfg?.enabled),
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
  }, [dailyConfigsByBiz, meituanConfig.enabled]);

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
      queryClient.invalidateQueries({ queryKey: ['tech-daily-reports'] }),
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
          <LinkOutlined style={{ color: 'var(--ant-blue-7)' }} />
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
            await platformApi.saveTechKey({ ...r, enabled: checked });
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
              await platformApi.deleteTechKey(record.id);
              message.success('接口记录已删除');
              await refreshAllConfigs();
            }}
          >
            <a style={{ color: 'var(--ant-red-7)' }}>删除</a>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  const registryCard = (
    <Card
      variant="outlined"
      style={{ borderRadius: 12, borderColor: 'var(--ant-color-border-secondary)' }}
      styles={{ body: { padding: 0 } }}
      title={
        <Space size={8}>
          <SendOutlined style={{ color: 'var(--ant-blue-7)' }} />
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
                  : `「${currentMeta.title}」当前暂无额外扩展对接凭证，需要时可点击右上角登记`
              }
            />
          ),
        }}
      />
    </Card>
  );

  const tabItems = useMemo(() => {
    const dailyItem = {
      key: 'daily',
      label: (
        <Space size={6}>
          <BellOutlined />
          <span>每日日报推送</span>
          {currentDailyConfig.enabled && (
            <Tag color="success" style={{ margin: 0, fontSize: 11 }}>
              已启用
            </Tag>
          )}
        </Space>
      ),
      children: (
        <DailyReportConfigPanel
          bizLine={currentBiz}
          config={currentDailyConfig}
          sends={dailyOverview?.sends || []}
          loading={dailyLoading}
          onUpdated={refreshAllConfigs}
        />
      ),
    };

    const outboundItem = {
      key: 'outbound',
      label: (
        <Space size={6}>
          <SendOutlined />
          <span>扩展凭证台账</span>
        </Space>
      ),
      children: registryCard,
    };

    if (!currentMeta.hasPullGateway) {
      return [dailyItem, outboundItem];
    }

    return [
      {
        key: 'gateway',
        label: (
          <Space size={6}>
            <ApiOutlined />
            <span>对外拉取网关</span>
          </Space>
        ),
        children: configsLoading ? (
          <Flex justify="center" align="center" style={{ minHeight: 280 }}>
            <Spin size="large" />
          </Flex>
        ) : (
          <PullGatewayConfigPanel
            config={meituanConfig}
            docDownloading={docDownloading}
            onPreviewDoc={() => setDocDrawerOpen(true)}
            onDownloadDoc={handleDownloadDoc}
            onSaved={async () => {
              await refreshAllConfigs();
            }}
            onJumpDebug={(epKey) => {
              setDebugEndpointKey(epKey);
              handleChangeTab('debug');
            }}
          />
        ),
      },
      dailyItem,
      {
        key: 'debug',
        label: (
          <Space size={6}>
            <BugOutlined />
            <span>在线签名联调</span>
          </Space>
        ),
        children: (
          <PullLiveDebugPanel
            config={meituanConfig}
            initialEndpointKey={debugEndpointKey}
          />
        ),
      },
      outboundItem,
    ];
  }, [
    currentMeta.hasPullGateway,
    currentBiz,
    currentDailyConfig,
    dailyOverview?.sends,
    dailyLoading,
    configsLoading,
    meituanConfig,
    docDownloading,
    debugEndpointKey,
    registryCard,
  ]);

  return (
    <ConfigProvider variant="outlined">
      <PageContainer header={{ title: false, breadcrumb: {} }}>
        <ProCard variant="outlined" style={{ borderRadius: 12 }}>
          <Tabs
            activeKey={activeTab}
            onChange={(key) => handleChangeTab(key as WorkspaceTab)}
            tabBarExtraContent={
              <Space wrap size={8}>
                <Select<PlatformPullBizKey>
                  value={currentBiz}
                  style={{ width: 230 }}
                  onChange={handleChangeBiz}
                  options={bizSelectOptions}
                  optionRender={(opt) => {
                    const data = opt.data as {
                      hasPullGateway?: boolean;
                      gatewayEnabled?: boolean;
                      dailyEnabled?: boolean;
                    };
                    return (
                      <Flex
                        justify="space-between"
                        align="center"
                        gap={8}
                        style={{ width: '100%' }}
                      >
                        <span>{opt.label}</span>
                        <Space size={4}>
                          {data.hasPullGateway && (
                            <Tag
                              color={data.gatewayEnabled ? 'blue' : 'default'}
                              style={{ margin: 0, fontSize: 11 }}
                            >
                              {data.gatewayEnabled ? '网关开' : '网关停'}
                            </Tag>
                          )}
                          <Tag
                            color={data.dailyEnabled ? 'success' : 'default'}
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {data.dailyEnabled ? '日报开' : '日报停'}
                          </Tag>
                        </Space>
                      </Flex>
                    );
                  }}
                />
                <Button onClick={() => history.push(currentMeta.workspacePath)}>
                  前往{currentMeta.readyHint}
                </Button>
                <Button
                  icon={<FileTextOutlined />}
                  onClick={() => history.push('/admin/logs?category=api')}
                >
                  调用日志
                </Button>
              </Space>
            }
            items={tabItems}
          />
        </ProCard>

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
          modalProps={{ centered: true, destroyOnHidden: true }}
          initialValues={
            editing || {
              direction: 'outbound',
              channel: currentMeta.channelName,
              enabled: true,
            }
          }
          onFinish={async (values) => {
            await platformApi.saveTechKey({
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
