import {
  DownOutlined,
  InboxOutlined,
  ReloadOutlined,
  SearchOutlined,
  SyncOutlined,
} from '@ant-design/icons';
import {
  ModalForm,
  PageContainer,
  ProFormSelect,
  ProFormSwitch,
  ProFormText,
} from '@ant-design/pro-components';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { history, useAccess, useModel, useSearchParams } from '@umijs/max';
import {
  Alert,
  App,
  Badge,
  Button,
  Card,
  Col,
  DatePicker,
  Descriptions,
  Drawer,
  Dropdown,
  Empty,
  Flex,
  Input,
  Modal,
  Popconfirm,
  Progress,
  Row,
  Select,
  Space,
  Table,
  Tag,
  Timeline,
  Typography,
  theme,
  Upload,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { PlatformLogo } from '@/components';
import { FilterTabs } from '@/components/FilterTabs';
import { quarkApi } from '@/services/manage/quark';
import { downloadWithAuth } from '@/services/manage/transport';
import type {
  QuarkAuthItem,
  QuarkBatchItem,
  QuarkCustomerJob,
} from '@/services/manage/types';

const { Text } = Typography;
const { RangePicker } = DatePicker;

type AuthTaskKey = 'all' | 'succeeded' | 'uncalibrated' | 'failed' | 'revoked';

const TASK_VIEWS: Array<{
  key: AuthTaskKey;
  label: string;
  channelVal: string;
  summaryKey:
    | 'total'
    | 'authSuccess'
    | 'authPending'
    | 'authFailed'
    | 'authRevoked';
}> = [
  { key: 'all', label: '全部', channelVal: '', summaryKey: 'total' },
  {
    key: 'succeeded',
    label: '授权成功',
    channelVal: '授权成功',
    summaryKey: 'authSuccess',
  },
  {
    key: 'uncalibrated',
    label: '授权中',
    channelVal: '授权中',
    summaryKey: 'authPending',
  },
  {
    key: 'failed',
    label: '授权失败',
    channelVal: '授权失败',
    summaryKey: 'authFailed',
  },
  {
    key: 'revoked',
    label: '解除授权',
    channelVal: '解除授权',
    summaryKey: 'authRevoked',
  },
];

const QuarkAuthPage: React.FC = () => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const { initialState } = useModel('@@initialState');
  const currentUser = initialState?.currentUser as
    | (API.CurrentUser & { orgId?: number; orgName?: string })
    | undefined;

  // 状态胶囊与高级筛选（对齐原项目 QuarkAuthView）
  const [taskKey, setTaskKey] = useState<AuthTaskKey>('all');
  const [sourceFilter, setSourceFilter] = useState<string>(
    access.isSupplier ? 'SUPPLIER' : '',
  );
  const [tagFilter, setTagFilter] = useState<string>('');
  const [currentPage, setCurrentPage] = useState<number>(1);
  const [pageSize, setPageSize] = useState<number>(24);
  const [keyword, setKeyword] = useState('');
  const [appliedKeyword, setAppliedKeyword] = useState('');
  const [orgFilter, setOrgFilter] = useState<number>(0);
  const [moreOpen, setMoreOpen] = useState(false);
  const [nature, setNature] = useState('');
  const [platform, setPlatform] = useState('');
  const [linked, setLinked] = useState('');
  const [accountLevel, setAccountLevel] = useState('');
  const [submitRange, setSubmitRange] = useState<[string, string]>(['', '']);
  const [linkedRange, setLinkedRange] = useState<[string, string]>(['', '']);

  // 支持从「夸克授权看板」点击统计卡片带参数下钻
  useEffect(() => {
    const qTask = searchParams.get('task') as AuthTaskKey | null;
    const qLinked = searchParams.get('linked');
    const qTag = searchParams.get('tag');
    const qPlatform = searchParams.get('platform');
    const qOrg = Number(searchParams.get('orgId') || 0);
    if (!qTask && !qLinked && !qTag && !qPlatform && !qOrg) return;
    if (qTask && TASK_VIEWS.some((t) => t.key === qTask)) {
      setTaskKey(qTask);
    }
    if (qLinked) {
      setLinked(qLinked);
      setMoreOpen(true);
    }
    if (qTag) {
      setTagFilter(qTag);
      setMoreOpen(true);
    }
    if (qPlatform) {
      setPlatform(qPlatform);
      setMoreOpen(true);
    }
    if (!access.isSupplier && qOrg > 0) {
      setOrgFilter(qOrg);
    }
    setCurrentPage(1);
    setSearchParams({}, { replace: true });
  }, [access.isSupplier, searchParams, setSearchParams]);

  // 登记与客户表弹窗
  const [singleOpen, setSingleOpen] = useState(false);
  const [uploadMode, setUploadMode] = useState<'' | 'supplier' | 'customer'>(
    '',
  );
  const [workFile, setWorkFile] = useState<File | null>(null);
  const [uploadOrgId, setUploadOrgId] = useState<number | undefined>(undefined);
  const [uploading, setUploading] = useState(false);
  const [receipt, setReceipt] = useState<QuarkBatchItem | null>(null);
  const [customerJob, setCustomerJob] = useState<QuarkCustomerJob | null>(null);
  const [syncBusy, setSyncBusy] = useState<'' | 'level' | 'hv'>('');
  const [batchesDrawerOpen, setBatchesDrawerOpen] = useState(false);

  // 详情抽屉与全字段修改弹窗
  const [detailRow, setDetailRow] = useState<QuarkAuthItem | null>(null);
  const [editModalRow, setEditModalRow] = useState<QuarkAuthItem | null>(null);

  const { data: orgs = [] } = useQuery({
    queryKey: ['quark-orgs'],
    queryFn: () => quarkApi.listQuarkOrgs(),
  });

  const supplierOrgs = useMemo(
    () => orgs.filter((o) => o.kind === 'SUPPLIER' && o.active),
    [orgs],
  );

  const summaryFilterParams = useMemo(
    () => ({
      sourceFilter: !access.isSupplier ? sourceFilter || undefined : undefined,
      tag: tagFilter || undefined,
      keyword: appliedKeyword || undefined,
      orgId: !access.isSupplier && orgFilter > 0 ? orgFilter : undefined,
      nature: nature || undefined,
      platform: platform || undefined,
      linked: linked || undefined,
      accountLevel: accountLevel || undefined,
      submitStart: submitRange[0] || undefined,
      submitEnd: submitRange[1] || undefined,
      linkedStart: linkedRange[0] || undefined,
      linkedEnd: linkedRange[1] || undefined,
    }),
    [
      access.isSupplier,
      sourceFilter,
      tagFilter,
      appliedKeyword,
      orgFilter,
      nature,
      platform,
      linked,
      accountLevel,
      submitRange,
      linkedRange,
    ],
  );

  const { data: summary } = useQuery({
    queryKey: ['quark-auth-summary', summaryFilterParams],
    queryFn: ({ signal }) =>
      quarkApi.getQuarkSummary(summaryFilterParams, signal),
    placeholderData: keepPreviousData,
  });

  const channelResultParam = useMemo(
    () => TASK_VIEWS.find((t) => t.key === taskKey)?.channelVal || '',
    [taskKey],
  );

  const {
    data: authPageData,
    isLoading,
    isError: authError,
    error: authErrObj,
    refetch: refetchAuth,
  } = useQuery({
    queryKey: [
      'quark-auth-list',
      channelResultParam,
      summaryFilterParams,
      currentPage,
      pageSize,
    ],
    queryFn: () =>
      quarkApi.listQuarkAuthsPaged({
        channelResult: channelResultParam || undefined,
        ...summaryFilterParams,
        page: currentPage,
        pageSize,
      }),
    placeholderData: keepPreviousData,
  });
  const items = authPageData?.items || [];
  const totalCount = authPageData?.total ?? 0;

  const { data: events = [] } = useQuery({
    queryKey: ['quark-auth-events', detailRow?.id],
    queryFn: () => quarkApi.listQuarkAuthEvents(detailRow?.id || 0),
    enabled: Boolean(detailRow?.id),
  });

  const { data: authBatches = [], isLoading: authBatchesLoading } = useQuery({
    queryKey: ['quark-auth-batches-drawer'],
    queryFn: () => quarkApi.listQuarkBatches(),
    enabled: batchesDrawerOpen,
  });

  const advancedCount =
    Number(Boolean(nature)) +
    Number(Boolean(platform)) +
    Number(Boolean(linked)) +
    Number(Boolean(accountLevel)) +
    Number(Boolean(tagFilter)) +
    Number(Boolean(submitRange[0] || submitRange[1])) +
    Number(Boolean(linkedRange[0] || linkedRange[1]));

  const hasFilter = Boolean(
    taskKey !== 'all' ||
      (!access.isSupplier && sourceFilter !== '') ||
      appliedKeyword ||
      orgFilter > 0 ||
      advancedCount > 0,
  );

  const resetFilters = () => {
    setTaskKey('all');
    setSourceFilter('');
    setTagFilter('');
    setCurrentPage(1);
    setKeyword('');
    setAppliedKeyword('');
    setOrgFilter(0);
    setNature('');
    setPlatform('');
    setLinked('');
    setAccountLevel('');
    setSubmitRange(['', '']);
    setLinkedRange(['', '']);
  };

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['quark-auth-list'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-auth-summary'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  useEffect(() => {
    if (customerJob?.status !== 'RUNNING') return;
    let cancelled = false;
    let inFlight = false;
    const timer = window.setInterval(() => {
      if (inFlight || cancelled) return;
      inFlight = true;
      void (async () => {
        try {
          const next = await quarkApi.getQuarkCustomerJob(customerJob.jobId);
          if (cancelled) return;
          setCustomerJob(next);
          if (next.status === 'COMPLETED') {
            setReceipt(next.batch);
            message.success('客户授权总表同步完成');
            await refreshAll();
          } else if (next.status === 'FAILED') {
            message.error(next.error || '客户授权总表导入失败');
          }
        } catch {
          // 网络抖动时等待下一次轮询
        } finally {
          inFlight = false;
        }
      })();
    }, 1000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [customerJob?.jobId, customerJob?.status]);

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {customerJob && customerJob.status !== 'COMPLETED' && (
        <Alert
          type={customerJob.status === 'FAILED' ? 'error' : 'info'}
          showIcon
          closable={
            customerJob.status === 'FAILED'
              ? { onClose: () => setCustomerJob(null) }
              : undefined
          }
          style={{ marginBottom: 14 }}
          title={
            customerJob.status === 'FAILED'
              ? `客户授权表导入任务 #${customerJob.jobId} 失败：${customerJob.error || '未知错误'}`
              : `客户授权表后台同步中（任务 #${customerJob.jobId}）：已处理 ${customerJob.processed.toLocaleString()} / ${customerJob.total.toLocaleString()} 条`
          }
          description={
            customerJob.status === 'RUNNING' ? (
              <Progress
                size="small"
                status="active"
                percent={
                  customerJob.total > 0
                    ? Math.min(
                        99,
                        Math.round(
                          (customerJob.processed / customerJob.total) * 100,
                        ),
                      )
                    : 10
                }
                style={{ marginTop: 6, marginBottom: 0 }}
              />
            ) : undefined
          }
        />
      )}

      {/* 上传批次结果回执条 */}
      {receipt && (
        <Alert
          type={
            receipt.rejected > 0 || receipt.sheetIssues > 0
              ? 'warning'
              : 'success'
          }
          showIcon
          closable={{ onClose: () => setReceipt(null) }}
          style={{ marginBottom: 14 }}
          title={
            <Flex justify="space-between" align="center" wrap gap={8}>
              <span>
                「{receipt.filename}」同步完成：总计 <b>{receipt.total}</b>{' '}
                行，匹配更新 <b>{receipt.matched}</b> 条，新建{' '}
                <b>{receipt.createdCount}</b> 条，异常未入库{' '}
                <b style={{ color: token.red8 }}>{receipt.rejected}</b> 条
                {receipt.sheetIssues > 0
                  ? `（另有 ${receipt.sheetIssues} 个工作表格式异常已跳过）`
                  : ''}
                。
              </span>
              {receipt.rejected > 0 && (
                <Button
                  size="small"
                  danger
                  onClick={() =>
                    void downloadWithAuth(
                      `/api/quark/batches/${receipt.id}/exceptions.xlsx`,
                      `夸克授权异常明细_${receipt.id}.xlsx`,
                    )
                  }
                >
                  下载异常明细
                </Button>
              )}
            </Flex>
          }
        />
      )}

      {/* 顶部胶囊筛选与操作面板 */}
      <Card
        variant="outlined"
        styles={{ body: { padding: '14px 18px' } }}
        style={{ marginBottom: 16, borderRadius: 12 }}
      >
        <Flex
          justify="space-between"
          align="center"
          wrap
          gap={12}
          style={{ marginBottom: 12 }}
        >
          <FilterTabs<AuthTaskKey>
            nowrap
            value={taskKey}
            showCounts
            items={TASK_VIEWS.map((t) => ({
              key: t.key,
              label: t.label,
              count: summary ? summary[t.summaryKey] : undefined,
            }))}
            onChange={(nextKey) => {
              setTaskKey(nextKey);
              setCurrentPage(1);
            }}
          />

          <Space wrap size={8}>
            {access.canUploadData && (
              <>
                <Button
                  style={{ height: 36, borderRadius: 9 }}
                  onClick={() => setSingleOpen(true)}
                >
                  单条登记
                </Button>
                <Button
                  type={access.isSupplier ? 'primary' : 'default'}
                  style={{ height: 36, borderRadius: 9 }}
                  onClick={() => {
                    setWorkFile(null);
                    setUploadOrgId(
                      access.isSupplier
                        ? currentUser?.orgId
                        : supplierOrgs[0]?.id || 1,
                    );
                    setUploadMode('supplier');
                  }}
                >
                  批量登记
                </Button>
              </>
            )}

            <Button
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => setBatchesDrawerOpen(true)}
            >
              上传记录
            </Button>

            {access.canQuarkInternalAudit && (
              <Button
                style={{ height: 36, borderRadius: 9 }}
                onClick={() => history.push('/rules/databank?tab=library')}
              >
                官方授权库
              </Button>
            )}

            {access.canQuarkInternalAudit && (
              <>
                <Button
                  type="primary"
                  style={{
                    height: 36,
                    borderRadius: 9,
                  }}
                  onClick={() => {
                    setWorkFile(null);
                    setUploadMode('customer');
                  }}
                >
                  上传客户授权表
                </Button>
                <Dropdown
                  menu={{
                    items: [
                      {
                        key: 'level',
                        icon: <SyncOutlined spin={syncBusy === 'level'} />,
                        label: '账号等级自动校准',
                        disabled: Boolean(syncBusy),
                        onClick: async () => {
                          setSyncBusy('level');
                          try {
                            const res =
                              await quarkApi.calibrateQuarkAccountLevel();
                            message.success(
                              `账号等级自动校准完成：共更新 ${res.updated} 条档案`,
                            );
                            await refreshAll();
                          } finally {
                            setSyncBusy('');
                          }
                        },
                      },
                      {
                        key: 'hv',
                        icon: <SyncOutlined spin={syncBusy === 'hv'} />,
                        label: '高价值标签自动校准',
                        disabled: Boolean(syncBusy),
                        onClick: async () => {
                          setSyncBusy('hv');
                          try {
                            const res =
                              await quarkApi.calibrateQuarkHighValue();
                            message.success(
                              `高价值校准完成：新增标记 ${res.newlyMarked} 条（已标 ${res.alreadyMarked} 条）`,
                            );
                            await refreshAll();
                          } finally {
                            setSyncBusy('');
                          }
                        },
                      },
                    ],
                  }}
                >
                  <Button
                    style={{ height: 36, borderRadius: 9 }}
                    loading={Boolean(syncBusy)}
                  >
                    <Space size={4} align="center">
                      <span>校准工具</span>
                      <DownOutlined style={{ fontSize: 11 }} />
                    </Space>
                  </Button>
                </Dropdown>
              </>
            )}
          </Space>
        </Flex>

        <Flex
          justify="space-between"
          align="center"
          wrap
          gap={10}
          style={{ paddingTop: 12, borderTop: `1px solid ${token.colorSplit}` }}
        >
          <Space wrap size={8}>
            <Input
              style={{ width: 230, height: 36 }}
              allowClear
              placeholder="搜索达人昵称 / ID / 夸克号"
              prefix={
                <SearchOutlined style={{ color: token.colorTextSecondary }} />
              }
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              onPressEnter={() => {
                setAppliedKeyword(keyword.trim());
                setCurrentPage(1);
              }}
            />
            <Button
              type="primary"
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => {
                setAppliedKeyword(keyword.trim());
                setCurrentPage(1);
              }}
            >
              查询
            </Button>

            {!access.isSupplier && (
              <>
                <Select
                  style={{ width: 145, height: 36 }}
                  value={sourceFilter}
                  onChange={(v) => {
                    setSourceFilter(String(v));
                    setCurrentPage(1);
                  }}
                  options={[
                    { label: '全部档案来源', value: '' },
                    { label: '供应商已登记', value: 'SUPPLIER' },
                    { label: '客户表待认领', value: 'CUSTOMER' },
                  ]}
                />
                <Select
                  style={{ width: 160, height: 36 }}
                  value={orgFilter}
                  onChange={(v) => {
                    setOrgFilter(v);
                    setCurrentPage(1);
                  }}
                  options={[
                    { label: '全部合作机构', value: 0 },
                    ...orgs.map((o) => ({ label: o.name, value: o.id })),
                  ]}
                />
              </>
            )}

            <Button
              style={{ height: 36, borderRadius: 9 }}
              type={advancedCount > 0 ? 'primary' : 'default'}
              ghost={advancedCount > 0}
              onClick={() => setMoreOpen((v) => !v)}
            >
              高级筛选
              {advancedCount > 0 ? ` (${advancedCount})` : ''}
            </Button>

            {hasFilter && (
              <Button
                style={{ height: 36, borderRadius: 9 }}
                onClick={resetFilters}
              >
                重置
              </Button>
            )}
          </Space>

          <Space size={8}>
            <Text type="secondary" style={{ fontSize: 13 }}>
              共 <b>{totalCount.toLocaleString()}</b> 条档案
            </Text>
            <Button
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => {
                const qs = new URLSearchParams();
                if (channelResultParam)
                  qs.set('channelResult', channelResultParam);
                if (!access.isSupplier && sourceFilter)
                  qs.set('sourceFilter', sourceFilter);
                if (tagFilter) qs.set('tag', tagFilter);
                if (appliedKeyword) qs.set('keyword', appliedKeyword);
                if (!access.isSupplier && orgFilter > 0)
                  qs.set('orgId', String(orgFilter));
                if (nature) qs.set('nature', nature);
                if (platform) qs.set('platform', platform);
                if (linked) qs.set('linked', linked);
                if (accountLevel) qs.set('accountLevel', accountLevel);
                if (submitRange[0]) qs.set('submitStart', submitRange[0]);
                if (submitRange[1]) qs.set('submitEnd', submitRange[1]);
                if (linkedRange[0]) qs.set('linkedStart', linkedRange[0]);
                if (linkedRange[1]) qs.set('linkedEnd', linkedRange[1]);
                void downloadWithAuth(
                  `/api/quark/export.xlsx?${qs.toString()}`,
                  `夸克授权档案_${dayjs().format('YYYYMMDD_HHmm')}.xlsx`,
                );
              }}
            >
              导出筛选结果
            </Button>
            <Button
              style={{ height: 36, borderRadius: 9 }}
              icon={<ReloadOutlined />}
              onClick={() => void refreshAll()}
            />
          </Space>
        </Flex>

        {moreOpen && (
          <div
            style={{
              marginTop: 12,
              paddingTop: 12,
              borderTop: `1px dashed ${token.colorBorderSecondary}`,
            }}
          >
            <Space wrap size={[14, 10]}>
              <Space size={6}>
                <Text type="secondary">性质</Text>
                <Select
                  style={{ width: 125 }}
                  value={nature}
                  onChange={(v) => {
                    setNature(v);
                    setCurrentPage(1);
                  }}
                  options={[
                    { label: '全部性质', value: '' },
                    { label: '普通账号', value: '普通账号' },
                    { label: '高价值账号', value: '高价值账号' },
                  ]}
                />
              </Space>
              <Space size={6}>
                <Text type="secondary">账号标签</Text>
                <Select
                  style={{ width: 125 }}
                  value={tagFilter}
                  onChange={(v) => {
                    setTagFilter(v);
                    setCurrentPage(1);
                  }}
                  options={[
                    { label: '全部标签', value: '' },
                    { label: '25年账号', value: 'year_2025' },
                  ]}
                />
              </Space>
              <Space size={6}>
                <Text type="secondary">平台</Text>
                <Select
                  style={{ width: 115 }}
                  value={platform}
                  onChange={(v) => {
                    setPlatform(v);
                    setCurrentPage(1);
                  }}
                  options={[
                    { label: '全部平台', value: '' },
                    { label: '抖音', value: '抖音' },
                    { label: '小红书', value: '小红书' },
                  ]}
                />
              </Space>
              <Space size={6}>
                <Text type="secondary">关联情况</Text>
                <Select
                  style={{ width: 115 }}
                  value={linked}
                  onChange={(v) => {
                    setLinked(v);
                    setCurrentPage(1);
                  }}
                  options={[
                    { label: '全部', value: '' },
                    { label: '待关联', value: 'pending' },
                    { label: '已关联', value: 'linked' },
                  ]}
                />
              </Space>
              <Space size={6}>
                <Text type="secondary">账号等级</Text>
                <Select
                  style={{ width: 115 }}
                  value={accountLevel}
                  onChange={(v) => {
                    setAccountLevel(v);
                    setCurrentPage(1);
                  }}
                  options={[
                    { label: '全部等级', value: '' },
                    { label: 'S 级', value: 'S' },
                    { label: 'A 级', value: 'A' },
                    { label: 'B 级', value: 'B' },
                    { label: 'C 级', value: 'C' },
                    { label: 'D 级', value: 'D' },
                  ]}
                />
              </Space>
              <Space size={6}>
                <Text type="secondary">提交授权日期</Text>
                <RangePicker
                  value={
                    submitRange[0] && submitRange[1]
                      ? [dayjs(submitRange[0]), dayjs(submitRange[1])]
                      : null
                  }
                  onChange={(ds) => {
                    setSubmitRange([
                      ds?.[0]?.format('YYYY-MM-DD') || '',
                      ds?.[1]?.format('YYYY-MM-DD') || '',
                    ]);
                    setCurrentPage(1);
                  }}
                />
              </Space>
              <Space size={6}>
                <Text type="secondary">后台关联日期</Text>
                <RangePicker
                  value={
                    linkedRange[0] && linkedRange[1]
                      ? [dayjs(linkedRange[0]), dayjs(linkedRange[1])]
                      : null
                  }
                  onChange={(ds) => {
                    setLinkedRange([
                      ds?.[0]?.format('YYYY-MM-DD') || '',
                      ds?.[1]?.format('YYYY-MM-DD') || '',
                    ]);
                    setCurrentPage(1);
                  }}
                />
              </Space>
            </Space>
          </div>
        )}

        {advancedCount > 0 && (
          <Flex
            wrap
            gap={6}
            align="center"
            style={{
              marginTop: 10,
              paddingTop: 10,
              borderTop: `1px dashed ${token.colorBorderSecondary}`,
            }}
          >
            <Text type="secondary" style={{ fontSize: 12 }}>
              已选条件：
            </Text>
            {nature && (
              <Tag
                closable
                onClose={() => {
                  setNature('');
                  setCurrentPage(1);
                }}
              >
                性质：{nature}
              </Tag>
            )}
            {tagFilter && (
              <Tag
                closable
                onClose={() => {
                  setTagFilter('');
                  setCurrentPage(1);
                }}
              >
                25年账号
              </Tag>
            )}
            {platform && (
              <Tag
                closable
                onClose={() => {
                  setPlatform('');
                  setCurrentPage(1);
                }}
              >
                平台：{platform}
              </Tag>
            )}
            {linked && (
              <Tag
                closable
                onClose={() => {
                  setLinked('');
                  setCurrentPage(1);
                }}
              >
                {linked === 'linked' ? '已关联' : '待关联'}
              </Tag>
            )}
            {accountLevel && (
              <Tag
                closable
                onClose={() => {
                  setAccountLevel('');
                  setCurrentPage(1);
                }}
              >
                等级：{accountLevel} 级
              </Tag>
            )}
            {(submitRange[0] || submitRange[1]) && (
              <Tag
                closable
                onClose={() => {
                  setSubmitRange(['', '']);
                  setCurrentPage(1);
                }}
              >
                提交授权：{submitRange[0]} ~ {submitRange[1]}
              </Tag>
            )}
            {(linkedRange[0] || linkedRange[1]) && (
              <Tag
                closable
                onClose={() => {
                  setLinkedRange(['', '']);
                  setCurrentPage(1);
                }}
              >
                后台关联：{linkedRange[0]} ~ {linkedRange[1]}
              </Tag>
            )}
          </Flex>
        )}
      </Card>

      {/* 清爽 7 列授权档案表格（对齐原项目 QuarkAuthView + 真实平台图标） */}
      <Card variant="outlined" style={{ borderRadius: 12 }}>
        {authError ? (
          <Alert
            type="error"
            showIcon
            title="授权档案列表加载失败"
            description={
              authErrObj instanceof Error
                ? authErrObj.message
                : '请检查网络或重新登录后重试'
            }
            action={
              <Button size="small" onClick={() => void refetchAuth()}>
                重试
              </Button>
            }
          />
        ) : (
          <Table<QuarkAuthItem>
            rowKey="id"
            loading={isLoading}
            dataSource={items}
            pagination={{
              current: currentPage,
              pageSize,
              total: totalCount,
              showSizeChanger: true,
              showQuickJumper: true,
              pageSizeOptions: [24, 48, 96],
              showTotal: (t) => `共 ${t.toLocaleString()} 条授权档案`,
              onChange: (p, ps) => {
                setCurrentPage(p);
                setPageSize(ps);
              },
            }}
            locale={{
              emptyText: (
                <Empty description="暂无夸克授权档案，可点击右上角登记上传" />
              ),
            }}
            columns={[
              {
                title: '授权账号',
                render: (_, row) => {
                  const subParts = [
                    row.platform,
                    row.domain || '未分类',
                    row.quarkNickname && row.quarkNickname !== '-'
                      ? `夸克号 ${row.quarkNickname}`
                      : '',
                  ].filter(Boolean);
                  return (
                    <Space
                      size={10}
                      style={{ cursor: 'pointer' }}
                      onClick={() => setDetailRow(row)}
                    >
                      <PlatformLogo platform={row.platform} size={36} />
                      <div>
                        <span style={{ fontWeight: 600 }}>
                          {row.externalNickname || '未填外站昵称'}
                        </span>
                        <div
                          style={{
                            fontSize: 12,
                            color: token.colorTextSecondary,
                          }}
                        >
                          {subParts.join(' · ')}
                        </div>
                      </div>
                    </Space>
                  );
                },
              },
              {
                title: '机构 / 性质',
                width: 185,
                render: (_, row) => (
                  <div>
                    <div>{row.supplierName || '未认领'}</div>
                    {row.nature === '高价值账号' ? (
                      <Tag color="gold" style={{ margin: 0, fontSize: 11 }}>
                        高价值账号
                      </Tag>
                    ) : (
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        {row.nature || '待认领'}
                      </Text>
                    )}
                  </div>
                ),
              },
              {
                title: '关联情况',
                width: 115,
                render: (_, row) => (
                  <Badge
                    status={row.linkedAt ? 'success' : 'warning'}
                    text={row.linkedAt ? '已关联' : '待关联'}
                  />
                ),
              },
              {
                title: '渠道结果',
                width: 125,
                render: (_, row) => (
                  <Tag
                    color={
                      row.platformAuth === '授权成功'
                        ? 'success'
                        : row.platformAuth === '授权失败' ||
                            row.platformAuth === '解除授权'
                          ? 'error'
                          : 'processing'
                    }
                  >
                    {row.platformAuth || '授权中'}
                  </Tag>
                ),
              },
              {
                title: '账号等级',
                width: 115,
                render: (_, row) =>
                  row.accountLevel ? (
                    <Tag color="purple">
                      {row.accountLevel.endsWith('级')
                        ? row.accountLevel
                        : `${row.accountLevel} 级`}
                    </Tag>
                  ) : (
                    <Text type="secondary">—</Text>
                  ),
              },
              {
                title: '提交授权时间',
                dataIndex: 'submitAuthAt',
                width: 150,
                render: (v: string) => v || '—',
              },
              {
                title: '操作',
                width: 135,
                render: (_, row) => (
                  <Space size={12}>
                    <a onClick={() => setDetailRow(row)}>详情</a>
                    {access.canQuarkInternalAudit && (
                      <a
                        style={{ color: token.green8 }}
                        onClick={() => setEditModalRow(row)}
                      >
                        修改
                      </a>
                    )}
                  </Space>
                ),
              },
            ]}
          />
        )}
      </Card>

      {/* 单条登记弹窗（业务明确不留存私信截图） */}
      <ModalForm<Partial<QuarkAuthItem>>
        title="单条登记夸克授权档案"
        open={singleOpen}
        onOpenChange={setSingleOpen}
        width={600}
        modalProps={{ centered: true, destroyOnHidden: true }}
        initialValues={{
          orgId: access.isSupplier ? currentUser?.orgId : supplierOrgs[0]?.id,
          supplierName: access.isSupplier ? currentUser?.orgName : undefined,
          platform: '抖音',
          nature: '普通账号',
          reporter: currentUser?.name || '',
        }}
        onFinish={async (values) => {
          if (
            !access.isSupplier &&
            (!values.orgId || Number(values.orgId) <= 1)
          ) {
            message.warning('请先选择有效的外部供应商机构');
            return false;
          }
          const matchedOrg = supplierOrgs.find(
            (o) => o.id === Number(values.orgId),
          );
          await quarkApi.createQuarkAuth({
            ...values,
            supplierName:
              matchedOrg?.name || values.supplierName || currentUser?.orgName,
          });
          message.success('授权档案已登记，并自动与官方授权库匹配');
          await refreshAll();
          return true;
        }}
      >
        {!access.isSupplier && (
          <ProFormSelect
            name="orgId"
            label="归属合作机构"
            rules={[{ required: true, message: '请选择供应商机构' }]}
            options={supplierOrgs.map((o) => ({ label: o.name, value: o.id }))}
          />
        )}
        <Row gutter={12}>
          <Col span={8}>
            <ProFormSelect
              name="platform"
              label="外站平台"
              rules={[{ required: true }]}
              options={[
                { label: '抖音', value: '抖音' },
                { label: '小红书', value: '小红书' },
              ]}
            />
          </Col>
          <Col span={8}>
            <ProFormSelect
              name="nature"
              label="账号性质"
              options={[
                { label: '普通账号', value: '普通账号' },
                { label: '高价值账号', value: '高价值账号' },
              ]}
            />
          </Col>
          <Col span={8}>
            <ProFormText name="domain" label="内容领域" />
          </Col>
        </Row>
        <Row gutter={12}>
          <Col span={12}>
            <ProFormText
              name="externalNickname"
              label="外站账号昵称"
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={12}>
            <ProFormText name="externalId" label="外站账号 ID" />
          </Col>
        </Row>
        <ProFormText
          name="homepage"
          label="外站完整主页链接"
          rules={[{ required: true }]}
        />
        <Row gutter={12}>
          <Col span={8}>
            <ProFormText
              name="quarkNickname"
              label="夸克昵称"
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={8}>
            <ProFormText
              name="quarkId"
              label="夸克 UID"
              rules={[{ required: true, message: '请填写夸克 UID' }]}
            />
          </Col>
          <Col span={8}>
            <ProFormText
              name="reporter"
              label="登记人"
              rules={[{ required: true, message: '请填写登记人' }]}
            />
          </Col>
        </Row>
      </ModalForm>

      {/* 批量登记 / 上传客户授权表弹窗 */}
      <Modal
        centered
        destroyOnHidden
        title={
          uploadMode === 'customer'
            ? '上传客户官方授权信息表（覆盖同步至官方授权库）'
            : '批量登记供应商授权档案 (.xlsx)'
        }
        open={Boolean(uploadMode)}
        confirmLoading={uploading}
        onCancel={() => setUploadMode('')}
        okText={
          uploadMode === 'customer' ? '提交异步同步任务' : '开始上传并匹配'
        }
        okButtonProps={{ disabled: !workFile }}
        onOk={async () => {
          if (!workFile || !uploadMode) return;
          if (
            uploadMode === 'supplier' &&
            !access.isSupplier &&
            (!uploadOrgId || uploadOrgId <= 1)
          ) {
            message.warning('请先选择有效的外部供应商机构后再上传');
            return;
          }
          setUploading(true);
          try {
            if (uploadMode === 'customer') {
              const job = await quarkApi.importQuarkCustomerAsync(workFile);
              setCustomerJob(job);
              setUploadMode('');
              setWorkFile(null);
              if (job.status === 'COMPLETED') {
                setReceipt(job.batch);
                message.success('工作簿同步处理完成');
                await refreshAll();
              } else {
                message.info(`异步同步任务 #${job.jobId} 已提交，正在处理...`);
              }
            } else {
              const batch = await quarkApi.importQuarkSupplierFile(
                workFile,
                uploadOrgId,
                supplierOrgs.find((o) => o.id === uploadOrgId)?.name,
              );
              setReceipt(batch);
              setUploadMode('');
              message.success('工作簿同步处理完成');
              await refreshAll();
            }
          } finally {
            setUploading(false);
          }
        }}
      >
        <Flex vertical gap={14}>
          <Flex justify="space-between" align="center">
            <Text type="secondary">
              {uploadMode === 'customer'
                ? '支持 .xlsx 或 .csv（UTF-8 / GB18030），按最新报备时间去重覆盖官方授权库并回填档案'
                : '按平台 + 规范主页自动认领官方库授权结果与关联时间'}
            </Text>
            <Button
              size="small"
              type="link"
              onClick={() =>
                void downloadWithAuth(
                  uploadMode === 'customer'
                    ? '/api/quark/import-templates/QUARK_CUSTOMER/download'
                    : '/api/quark/import-templates/QUARK_SUPPLIER/download',
                  uploadMode === 'customer'
                    ? '夸克客户授权信息模板.xlsx'
                    : '夸克供应商批量登记模板.xlsx',
                )
              }
            >
              下载标准模板
            </Button>
          </Flex>

          {uploadMode === 'supplier' && !access.isSupplier && (
            <div>
              <div style={{ marginBottom: 4, fontSize: 13 }}>归属合作机构</div>
              <Select
                style={{ width: '100%' }}
                placeholder="请选择供应商机构"
                value={uploadOrgId && uploadOrgId > 1 ? uploadOrgId : undefined}
                onChange={setUploadOrgId}
                options={supplierOrgs.map((o) => ({
                  label: o.name,
                  value: o.id,
                }))}
              />
            </div>
          )}

          <Upload.Dragger
            accept={uploadMode === 'customer' ? '.xlsx,.csv' : '.xlsx'}
            maxCount={1}
            fileList={
              workFile
                ? [{ uid: '1', name: workFile.name, status: 'done' }]
                : []
            }
            onChange={(info) => {
              if (info.fileList.length === 0) setWorkFile(null);
            }}
            beforeUpload={(f) => {
              setWorkFile(f);
              return false;
            }}
          >
            <p className="ant-upload-drag-icon">
              <InboxOutlined />
            </p>
            <p className="ant-upload-text">点击或拖拽表格文件至此处</p>
          </Upload.Dragger>
        </Flex>
      </Modal>

      {/* 历史上传批次与异常明细抽屉 */}
      <Drawer
        title="夸克授权上传批次记录"
        open={batchesDrawerOpen}
        onClose={() => setBatchesDrawerOpen(false)}
        size="large"
      >
        <Table<QuarkBatchItem>
          rowKey="id"
          size="small"
          loading={authBatchesLoading}
          dataSource={authBatches}
          pagination={{ pageSize: 12 }}
          locale={{ emptyText: <Empty description="暂无授权上传批次记录" /> }}
          columns={[
            {
              title: '批次',
              width: 72,
              render: (_, r) => <Text strong>#{r.id}</Text>,
            },
            {
              title: '类型',
              width: 105,
              render: (_, r) => (
                <Tag
                  color={
                    r.kind === 'CUSTOMER'
                      ? 'cyan'
                      : r.kind === 'HIGH_VALUE'
                        ? 'gold'
                        : 'blue'
                  }
                >
                  {r.kind === 'CUSTOMER'
                    ? '客户授权表'
                    : r.kind === 'HIGH_VALUE'
                      ? '高价值导入'
                      : '供应商登记'}
                </Tag>
              ),
            },
            {
              title: '文件 / 机构',
              ellipsis: true,
              render: (_, r) => (
                <div>
                  <Text strong style={{ fontSize: 13 }}>
                    {r.filename}
                  </Text>
                  <div
                    style={{ fontSize: 12, color: token.colorTextSecondary }}
                  >
                    {r.supplierName || '-'} · {r.operatorName || '-'} ·{' '}
                    {dayjs(r.createdAt).format('MM-DD HH:mm')}
                  </div>
                </div>
              ),
            },
            {
              title: '匹配 / 新建 / 异常',
              width: 145,
              align: 'right',
              render: (_, r) => (
                <Space size={4}>
                  <Tag color="blue" style={{ margin: 0 }}>
                    {r.matched}
                  </Tag>
                  <Tag color="success" style={{ margin: 0 }}>
                    {r.createdCount}
                  </Tag>
                  <Tag
                    color={r.rejected > 0 ? 'error' : 'default'}
                    style={{ margin: 0 }}
                  >
                    {r.rejected}
                  </Tag>
                </Space>
              ),
            },
            {
              title: '操作',
              width: 90,
              render: (_, r) =>
                r.rejected > 0 ? (
                  <a
                    style={{ color: token.red8 }}
                    onClick={() =>
                      void downloadWithAuth(
                        `/api/quark/batches/${r.id}/exceptions.xlsx`,
                        `夸克授权异常明细_${r.id}.xlsx`,
                      )
                    }
                  >
                    异常明细
                  </a>
                ) : (
                  <Text type="secondary">全部入库</Text>
                ),
            },
          ]}
        />
      </Drawer>

      {/* 授权详情抽屉 */}
      <Drawer
        title={
          detailRow
            ? `授权档案详情：${detailRow.externalNickname || detailRow.quarkNickname}`
            : '档案详情'
        }
        size={640}
        open={Boolean(detailRow)}
        onClose={() => setDetailRow(null)}
        extra={
          detailRow && (
            <Space size={8}>
              {access.canQuarkInternalAudit && (
                <Button
                  size="small"
                  type="primary"
                  onClick={() => {
                    setEditModalRow(detailRow);
                  }}
                >
                  修改档案
                </Button>
              )}
              {access.canDeleteData && (
                <Popconfirm
                  title="确认删除该条授权档案？"
                  onConfirm={async () => {
                    await quarkApi.deleteQuarkAuth(detailRow.id);
                    message.success('档案已删除');
                    setDetailRow(null);
                    await refreshAll();
                  }}
                >
                  <Button danger size="small">
                    删除档案
                  </Button>
                </Popconfirm>
              )}
            </Space>
          )
        }
      >
        {detailRow && (
          <Flex vertical gap={18}>
            <Descriptions bordered size="small" column={2}>
              <Descriptions.Item label="合作机构">
                {detailRow.supplierName || '-'}
              </Descriptions.Item>
              <Descriptions.Item label="账号性质">
                {detailRow.nature || '-'}
              </Descriptions.Item>
              <Descriptions.Item label="外站平台 / 昵称">
                {detailRow.platform} · {detailRow.externalNickname}
              </Descriptions.Item>
              <Descriptions.Item label="外站 ID">
                {detailRow.externalId || '-'}
              </Descriptions.Item>
              <Descriptions.Item label="夸克昵称 / UID" span={2}>
                {detailRow.quarkNickname || '-'} ({detailRow.quarkId || '-'})
              </Descriptions.Item>
              <Descriptions.Item label="外站主页" span={2}>
                {detailRow.homepage?.startsWith('http') ? (
                  <a href={detailRow.homepage} target="_blank" rel="noreferrer">
                    {detailRow.homepage}
                  </a>
                ) : (
                  detailRow.homepage || '-'
                )}
              </Descriptions.Item>
              <Descriptions.Item label="提交授权时间">
                {detailRow.submitAuthAt || '—'}
              </Descriptions.Item>
              <Descriptions.Item label="后台关联时间">
                {detailRow.linkedAt || '待关联'}
              </Descriptions.Item>
              <Descriptions.Item label="抖音渠道结果">
                {detailRow.authDouyin || '—'}
              </Descriptions.Item>
              <Descriptions.Item label="小红书渠道结果">
                {detailRow.authXiaohongshu || '—'}
              </Descriptions.Item>
              <Descriptions.Item label="大众点评结果">
                {detailRow.authDianping || '—'}
              </Descriptions.Item>
              <Descriptions.Item label="携程渠道结果">
                {detailRow.authCtrip || '—'}
              </Descriptions.Item>
              <Descriptions.Item label="当前账号等级">
                {detailRow.accountLevel || '—'}{' '}
                {detailRow.accountLevelManual ? '(人工锁定)' : ''}
              </Descriptions.Item>
              <Descriptions.Item label="登记人">
                {detailRow.reporter || '-'}
              </Descriptions.Item>
            </Descriptions>

            <Card size="small" title="流转与同步轨迹">
              {events.length === 0 ? (
                <Text type="secondary">暂无轨迹</Text>
              ) : (
                <Timeline
                  items={events.map((ev) => ({
                    key: ev.id,
                    children: (
                      <div>
                        <Text strong>{ev.action}</Text> ·{' '}
                        <Text type="secondary">
                          {ev.actorName} (
                          {dayjs(ev.createdAt).format('MM-DD HH:mm')})
                        </Text>
                        {ev.detail && (
                          <div
                            style={{
                              fontSize: 12,
                              color: token.colorTextSecondary,
                            }}
                          >
                            {ev.detail}
                          </div>
                        )}
                      </div>
                    ),
                  }))}
                />
              )}
            </Card>
          </Flex>
        )}
      </Drawer>

      {/* 全字段居中编辑弹窗（仅贝壳内部可见） */}
      <ModalForm<Partial<QuarkAuthItem>>
        key={editModalRow ? `edit-auth-${editModalRow.id}` : 'edit-auth-closed'}
        title={
          editModalRow
            ? `修改授权档案：${editModalRow.externalNickname || editModalRow.quarkNickname}`
            : '修改授权档案'
        }
        open={Boolean(editModalRow)}
        onOpenChange={(open) => !open && setEditModalRow(null)}
        width={640}
        modalProps={{ centered: true, destroyOnHidden: true }}
        initialValues={
          editModalRow
            ? {
                submitAuthAt: editModalRow.submitAuthAt || '',
                linkedAt: editModalRow.linkedAt || '',
                authDouyin: editModalRow.authDouyin || '',
                authXiaohongshu: editModalRow.authXiaohongshu || '',
                authDianping: editModalRow.authDianping || '',
                authCtrip: editModalRow.authCtrip || '',
                customerLevel: editModalRow.customerLevel || '',
                accountLevel: editModalRow.accountLevel || '',
                accountLevelManual: Boolean(editModalRow.accountLevelManual),
                auditStatus: editModalRow.auditStatus || 'approved',
                auditNote: editModalRow.auditNote || '',
              }
            : undefined
        }
        onFinish={async (vals) => {
          if (!editModalRow) return false;
          await quarkApi.updateQuarkAuth(editModalRow.id, vals);
          message.success('授权档案已更新');
          setEditModalRow(null);
          setDetailRow(null);
          await refreshAll();
          return true;
        }}
      >
        <Row gutter={12}>
          <Col span={12}>
            <ProFormText
              name="submitAuthAt"
              label="提交授权时间"
              placeholder="YYYY-MM-DD HH:mm:ss"
            />
          </Col>
          <Col span={12}>
            <ProFormText
              name="linkedAt"
              label="后台关联时间"
              placeholder="YYYY-MM-DD HH:mm:ss 或留空"
            />
          </Col>
        </Row>
        <Row gutter={12}>
          <Col span={12}>
            <ProFormSelect
              name="authDouyin"
              label="抖音渠道授权"
              options={[
                { label: '未回传 / 空', value: '' },
                { label: '授权中', value: '授权中' },
                { label: '授权成功', value: '授权成功' },
                { label: '授权失败', value: '授权失败' },
                { label: '解除授权', value: '解除授权' },
              ]}
            />
          </Col>
          <Col span={12}>
            <ProFormSelect
              name="authXiaohongshu"
              label="小红书渠道授权"
              options={[
                { label: '未回传 / 空', value: '' },
                { label: '授权中', value: '授权中' },
                { label: '授权成功', value: '授权成功' },
                { label: '授权失败', value: '授权失败' },
                { label: '解除授权', value: '解除授权' },
              ]}
            />
          </Col>
        </Row>
        <Row gutter={12}>
          <Col span={12}>
            <ProFormSelect
              name="authDianping"
              label="大众点评授权"
              options={[
                { label: '未回传 / 空', value: '' },
                { label: '授权中', value: '授权中' },
                { label: '授权成功', value: '授权成功' },
                { label: '授权失败', value: '授权失败' },
                { label: '解除授权', value: '解除授权' },
              ]}
            />
          </Col>
          <Col span={12}>
            <ProFormSelect
              name="authCtrip"
              label="携程渠道授权"
              options={[
                { label: '未回传 / 空', value: '' },
                { label: '授权中', value: '授权中' },
                { label: '授权成功', value: '授权成功' },
                { label: '授权失败', value: '授权失败' },
                { label: '解除授权', value: '解除授权' },
              ]}
            />
          </Col>
        </Row>
        <Row gutter={12}>
          <Col span={8}>
            <ProFormSelect
              name="customerLevel"
              label="客户评级"
              options={[
                { label: '未定级', value: '' },
                { label: 'SA', value: 'SA' },
                { label: 'S', value: 'S' },
                { label: 'A', value: 'A' },
                { label: 'B', value: 'B' },
                { label: 'C', value: 'C' },
                { label: 'D', value: 'D' },
              ]}
            />
          </Col>
          <Col span={8}>
            <ProFormSelect
              name="accountLevel"
              label="账号等级"
              options={[
                { label: '不指定', value: '' },
                { label: 'S', value: 'S' },
                { label: 'A', value: 'A' },
                { label: 'B', value: 'B' },
                { label: 'C', value: 'C' },
                { label: 'D', value: 'D' },
                { label: '25年账号', value: '25年账号' },
              ]}
            />
          </Col>
          <Col span={8}>
            <ProFormSwitch name="accountLevelManual" label="人工锁定等级" />
          </Col>
        </Row>
        <Row gutter={12}>
          <Col span={8}>
            <ProFormSelect
              name="auditStatus"
              label="内部审核结论"
              options={[
                { label: '已通过', value: 'approved' },
                { label: '待审核', value: 'pending' },
                { label: '已驳回', value: 'rejected' },
              ]}
            />
          </Col>
          <Col span={16}>
            <ProFormText name="auditNote" label="审核备注" />
          </Col>
        </Row>
      </ModalForm>
    </PageContainer>
  );
};

export default QuarkAuthPage;
