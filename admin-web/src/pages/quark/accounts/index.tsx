import {
  AppstoreOutlined,
  CopyOutlined,
  InboxOutlined,
  ReloadOutlined,
  SearchOutlined,
  UnorderedListOutlined,
} from '@ant-design/icons';
import {
  ModalForm,
  PageContainer,
  ProFormDependency,
  ProFormSelect,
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
  Checkbox,
  Col,
  DatePicker,
  Drawer,
  Empty,
  Flex,
  Form,
  type GlobalToken,
  Input,
  Modal,
  Pagination,
  Popconfirm,
  Row,
  Segmented,
  Select,
  Space,
  Spin,
  Table,
  Tag,
  Tooltip,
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
  CustomerRatingEdit,
  QuarkAccount,
  QuarkExportBatch,
  QuarkImportBatch,
  QuarkReviewLog,
  QuarkSourceRow,
} from '@/services/manage/types';

const { Text } = Typography;
const { RangePicker } = DatePicker;

type ReviewTrackKey =
  | 'all'
  | 'pending'
  | 'rejected'
  | 'ready'
  | 'customer_rejected'
  | 'customer_approved';

const TRACK_ITEMS: Array<{
  key: ReviewTrackKey;
  label: string;
  summaryField:
    | 'total'
    | 'pendingReview'
    | 'rejected'
    | 'readyExport'
    | 'customerRejected'
    | 'customerApproved';
}> = [
  { key: 'all', label: '全部账号', summaryField: 'total' },
  { key: 'pending', label: '待终审', summaryField: 'pendingReview' },
  { key: 'rejected', label: '内审驳回', summaryField: 'rejected' },
  { key: 'ready', label: '待交付', summaryField: 'readyExport' },
  {
    key: 'customer_rejected',
    label: '客户驳回',
    summaryField: 'customerRejected',
  },
  {
    key: 'customer_approved',
    label: '客户通过',
    summaryField: 'customerApproved',
  },
];

const VALID_TRACKS: ReviewTrackKey[] = [
  'all',
  'pending',
  'rejected',
  'ready',
  'customer_rejected',
  'customer_approved',
];

type AccountTone =
  | 'neutral'
  | 'red'
  | 'green'
  | 'gold'
  | 'blue'
  | 'purple'
  | 'orange'
  | 'magenta'
  | 'cyan';
type AccountFlow = { label: string; tone: AccountTone };
const LEVEL_TONES: Record<string, AccountTone> = {
  S: 'gold',
  A: 'blue',
  B: 'green',
  C: 'neutral',
  D: 'red',
};
const ORG_TONES = [
  'blue',
  'green',
  'purple',
  'orange',
  'magenta',
  'cyan',
] as const;

function accountToneStyle(tone: AccountTone, token: GlobalToken) {
  if (tone === 'neutral') {
    return {
      background: token.colorFillTertiary,
      color: token.colorTextSecondary,
      borderColor: token.colorBorder,
      transition: 'none',
    };
  }
  return {
    background: token[`${tone}1`],
    color: token[`${tone}9`],
    borderColor: token[`${tone}3`],
    transition: 'none',
  };
}

function getBeikeFlow(acc: QuarkAccount): AccountFlow {
  if (acc.reviewState === 'REJECTED' || acc.status === 'REJECTED') {
    return { label: '内审 不通过', tone: 'red' };
  }
  if (acc.reviewState === 'APPROVED') {
    return { label: '内审 通过', tone: 'green' };
  }
  return { label: '内审 待终审', tone: 'gold' };
}

function getCustomerFlow(acc: QuarkAccount): AccountFlow {
  if (acc.reviewState === 'REJECTED' || acc.status === 'REJECTED') {
    return { label: '未进入交付', tone: 'neutral' };
  }
  if (acc.customerAuditStatus === '审核通过') {
    return { label: '客户 通过', tone: 'green' };
  }
  if (acc.customerAuditStatus === '审核不通过') {
    return { label: '客户 驳回', tone: 'red' };
  }
  if (acc.customerAuditStatus === '待审核') {
    return { label: '客户 待审核', tone: 'gold' };
  }
  if (acc.distributeTime || acc.status === 'EXPORTED') {
    return { label: '客户 已交付', tone: 'blue' };
  }
  return { label: '客户 待交付', tone: 'neutral' };
}

const QuarkAccountsPage: React.FC = () => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const { initialState } = useModel('@@initialState');
  const currentUser = initialState?.currentUser as
    | (API.CurrentUser & { orgId?: number; orgName?: string; groupId?: number })
    | undefined;
  const [searchParams] = useSearchParams();
  const trackQuery = searchParams.get('track') as ReviewTrackKey | null;
  const resolvedTrackQuery: ReviewTrackKey =
    trackQuery && VALID_TRACKS.includes(trackQuery) ? trackQuery : 'all';
  const levelQuery = (searchParams.get('level') || '').trim().toUpperCase();

  // 筛选与分页状态（默认以高密度表格展示，支持 ?track= / ?level= 下钻定位）
  const [track, setTrack] = useState<ReviewTrackKey>(resolvedTrackQuery);
  const [customerLevel, setCustomerLevel] = useState<string>(levelQuery);
  const [keyword, setKeyword] = useState('');
  const [appliedKeyword, setAppliedKeyword] = useState('');
  const [platform, setPlatform] = useState<string>('');
  const [orgFilter, setOrgFilter] = useState<number>(0);
  const [groupFilter, setGroupFilter] = useState<number>(0);
  const [dateRange, setDateRange] = useState<[string, string]>(['', '']);
  const [viewMode, setViewMode] = useState<'card' | 'table'>('table');
  const [currentPage, setCurrentPage] = useState(1);
  const [pageSize, setPageSize] = useState(24);

  useEffect(() => {
    if (trackQuery && VALID_TRACKS.includes(trackQuery)) {
      setTrack(trackQuery);
      setCurrentPage(1);
    }
  }, [trackQuery]);

  useEffect(() => {
    if (levelQuery) {
      setCustomerLevel(levelQuery);
      setCurrentPage(1);
    }
  }, [levelQuery]);

  // 提报弹窗与最近上传回执
  const [singleOpen, setSingleOpen] = useState(false);
  const [batchOpen, setBatchOpen] = useState(false);
  const [batchFile, setBatchFile] = useState<File | null>(null);
  const [batchOrgId, setBatchOrgId] = useState<number | undefined>(undefined);
  const [batchGroupId, setBatchGroupId] = useState<number>(0);
  const [uploading, setUploading] = useState(false);
  const [latestBatch, setLatestBatch] = useState<QuarkImportBatch | null>(null);

  // 批次行明细抽屉
  const [rowsDrawerBatch, setRowsDrawerBatch] =
    useState<QuarkImportBatch | null>(null);

  // 客户评级人工修正弹窗（仅贝壳内部可见）
  const [ratingTarget, setRatingTarget] = useState<QuarkAccount | null>(null);
  const [historyTarget, setHistoryTarget] = useState<QuarkAccount | null>(null);
  const [orgEditTarget, setOrgEditTarget] = useState<QuarkAccount | null>(null);
  const [orgEditForm] = Form.useForm<{ orgId: number; groupId?: number }>();

  // 批次逐行明细分页与终审日志筛选状态
  const [rowsPage, setRowsPage] = useState(1);
  const [rowsPageSize, setRowsPageSize] = useState(20);
  const [logsPage, setLogsPage] = useState(1);
  const [logsPageSize, setLogsPageSize] = useState(15);
  const [logsDecision, setLogsDecision] = useState('');
  const [logsKeywordInput, setLogsKeywordInput] = useState('');
  const [logsKeyword, setLogsKeyword] = useState('');
  const [deliveryRequestKey, setDeliveryRequestKey] = useState(
    () => `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
  );

  // 批次与交付中心抽屉（提报导入批次 + 客户交付包 + 终审日志）
  const [deliveryDrawerOpen, setDeliveryDrawerOpen] = useState(false);
  const [hubTab, setHubTab] = useState<'imports' | 'exports' | 'reviews'>(
    'imports',
  );
  const [autoConfirmDelivery, setAutoConfirmDelivery] = useState(true);
  const [deliveryExportBusy, setDeliveryExportBusy] = useState(false);
  const [revertingAccountId, setRevertingAccountId] = useState(0);

  const { data: exportBatches = [], isLoading: exportsLoading } = useQuery({
    queryKey: ['quark-delivery-exports'],
    queryFn: () => quarkApi.listDeliveryExports(),
    enabled:
      deliveryDrawerOpen &&
      hubTab === 'exports' &&
      access.canQuarkInternalAudit,
  });

  const { data: supplierImports = [], isLoading: supplierImportsLoading } =
    useQuery({
      queryKey: ['quark-imports-supplier', orgFilter],
      queryFn: () =>
        quarkApi.listQuarkImports({
          orgId: !access.isSupplier && orgFilter > 0 ? orgFilter : undefined,
          kind: 'SUPPLIER',
        }),
      enabled: deliveryDrawerOpen && hubTab === 'imports',
    });

  const { data: reviewLogsPage, isLoading: reviewLogsLoading } = useQuery({
    queryKey: [
      'quark-hub-review-logs',
      orgFilter,
      logsDecision,
      logsKeyword,
      logsPage,
      logsPageSize,
    ],
    queryFn: () =>
      quarkApi.listQuarkReviewLogsPaged({
        orgId: !access.isSupplier && orgFilter > 0 ? orgFilter : undefined,
        decision: logsDecision || undefined,
        keyword: logsKeyword || undefined,
        page: logsPage,
        pageSize: logsPageSize,
      }),
    enabled: deliveryDrawerOpen && hubTab === 'reviews',
    placeholderData: keepPreviousData,
  });

  const { data: orgs = [] } = useQuery({
    queryKey: ['quark-orgs'],
    queryFn: () => quarkApi.listQuarkOrgs(),
  });

  const { data: groups = [] } = useQuery({
    queryKey: ['quark-groups'],
    queryFn: () => quarkApi.listQuarkGroups(),
  });

  const supplierOrgs = useMemo(
    () => orgs.filter((o) => o.kind === 'SUPPLIER' && o.active),
    [orgs],
  );

  const { data: summary } = useQuery({
    queryKey: ['quark-accounts-summary', 'tracks', orgFilter],
    queryFn: () =>
      quarkApi.getQuarkAccountTracks(
        !access.isSupplier && orgFilter > 0 ? orgFilter : undefined,
      ),
    placeholderData: keepPreviousData,
  });

  const { data: globalSummary } = useQuery({
    queryKey: ['quark-accounts-summary', 'tracks', 0],
    queryFn: () => quarkApi.getQuarkAccountTracks(undefined),
    enabled:
      deliveryDrawerOpen &&
      hubTab === 'exports' &&
      access.canQuarkInternalAudit,
  });

  const filterGroups = useMemo(() => {
    if (!orgFilter) return [];
    return groups.filter((g) => g.orgId === orgFilter);
  }, [groups, orgFilter]);

  const {
    data: accountsData,
    isLoading,
    isError: accountsError,
    error: accountsErrObj,
    refetch: refetchAccounts,
  } = useQuery({
    queryKey: [
      'quark-accounts-list',
      track,
      customerLevel,
      appliedKeyword,
      platform,
      orgFilter,
      groupFilter,
      dateRange[0],
      dateRange[1],
      currentPage,
      pageSize,
    ],
    queryFn: () =>
      quarkApi.listQuarkAccounts({
        reviewFilter: track === 'all' ? undefined : track,
        customerLevel: customerLevel || undefined,
        keyword: appliedKeyword || undefined,
        platform: platform || undefined,
        orgId: !access.isSupplier && orgFilter > 0 ? orgFilter : undefined,
        groupId:
          !access.isSupplier && groupFilter > 0 ? groupFilter : undefined,
        startDate: dateRange[0] || undefined,
        endDate: dateRange[1] || undefined,
        page: currentPage,
        pageSize,
      }),
    placeholderData: keepPreviousData,
  });

  const { data: batchRowsPage, isLoading: rowsLoading } = useQuery({
    queryKey: [
      'quark-import-rows',
      rowsDrawerBatch?.id,
      rowsPage,
      rowsPageSize,
    ],
    queryFn: () =>
      quarkApi.listQuarkImportRowsPaged(rowsDrawerBatch?.id || 0, {
        page: rowsPage,
        pageSize: rowsPageSize,
      }),
    enabled: Boolean(rowsDrawerBatch?.id),
    placeholderData: keepPreviousData,
  });
  const batchRows = batchRowsPage?.items || [];
  const batchRowsTotal = batchRowsPage?.total ?? 0;

  const { data: ratingHistory = [], isLoading: historyLoading } = useQuery({
    queryKey: ['quark-rating-history', historyTarget?.id],
    queryFn: () => quarkApi.listCustomerRatingHistory(historyTarget?.id || 0),
    enabled: Boolean(historyTarget?.id),
  });

  const allItems = accountsData?.items || [];
  const totalCount = accountsData?.total ?? 0;
  const pagedItems = allItems;

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['quark-accounts-list'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-accounts-summary'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-hub-review-logs'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-review-queue'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-orgs'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-dashboard-analytics'] }),
    ]);
  };

  const handleRevertFromHub = async (accountId: number) => {
    setRevertingAccountId(accountId);
    try {
      await quarkApi.revertReviewAccount(accountId);
      message.success('已将该账号撤回至待终审队列');
      await refreshAll();
    } finally {
      setRevertingAccountId(0);
    }
  };

  const resetFilters = () => {
    setTrack('all');
    setCustomerLevel('');
    setKeyword('');
    setAppliedKeyword('');
    setPlatform('');
    setOrgFilter(0);
    setGroupFilter(0);
    setDateRange(['', '']);
    setCurrentPage(1);
  };

  const hasFilter = Boolean(
    track !== 'all' ||
      customerLevel ||
      appliedKeyword ||
      platform ||
      orgFilter > 0 ||
      groupFilter > 0 ||
      dateRange[0] ||
      dateRange[1],
  );

  const copyText = async (val: string, label: string) => {
    if (!val) return;
    await navigator.clipboard.writeText(val);
    message.success(`${label}已复制`);
  };

  const renderAccountCard = (acc: QuarkAccount) => {
    const beike = getBeikeFlow(acc);
    const cust = getCustomerFlow(acc);
    const orgTone = ORG_TONES[Math.abs(acc.orgId || 0) % ORG_TONES.length];
    const lvlLetter = (acc.customerLevel || '')
      .trim()
      .slice(0, 1)
      .toUpperCase();
    const lvlStyle = accountToneStyle(
      LEVEL_TONES[lvlLetter] || 'neutral',
      token,
    );
    const hasCustResult = Boolean(
      acc.customerLevel ||
        (acc.customerRejectReason && acc.customerRejectReason !== '-') ||
        (acc.customerNote && acc.customerNote !== '-') ||
        acc.customerManual,
    );

    return (
      <Card
        key={acc.id}
        size="small"
        hoverable
        styles={{
          body: {
            padding: 16,
            display: 'flex',
            flexDirection: 'column',
            height: '100%',
          },
        }}
        style={{
          height: '100%',
          borderRadius: 12,
          borderColor: token.colorBorderSecondary,
        }}
      >
        {/* 1. 顶部：平台图标 + 昵称/ID/提报人 + 机构徽章 */}
        <Flex justify="space-between" align="flex-start" gap={10}>
          <Flex gap={10} align="center" style={{ minWidth: 0, flex: 1 }}>
            <PlatformLogo platform={acc.platform} size={38} />

            <div style={{ minWidth: 0, flex: 1 }}>
              <Flex align="center" gap={6} style={{ minWidth: 0 }}>
                <Text
                  strong
                  ellipsis={{ tooltip: acc.nickname }}
                  style={{ fontSize: 15, maxWidth: 140 }}
                >
                  {acc.nickname}
                </Text>
                {acc.category && (
                  <Tag
                    style={{
                      margin: 0,
                      fontSize: 11,
                      borderRadius: 999,
                      paddingInline: 7,
                      maxWidth: 78,
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                    title={acc.category}
                  >
                    {acc.category}
                  </Tag>
                )}
              </Flex>
              <Flex
                align="center"
                gap={6}
                style={{
                  fontSize: 12,
                  color: token.colorTextSecondary,
                  marginTop: 2,
                }}
              >
                <Text
                  ellipsis={{ tooltip: acc.accountId }}
                  style={{
                    fontSize: 12,
                    color: token.colorTextSecondary,
                    maxWidth: 155,
                  }}
                >
                  ID {acc.accountId}
                </Text>
                <a
                  style={{ fontSize: 11, flexShrink: 0 }}
                  onClick={() => void copyText(acc.accountId, '账号 ID')}
                >
                  复制
                </a>
              </Flex>
              {(acc.groupName || acc.reporter) && (
                <Text
                  ellipsis={{
                    tooltip: `${acc.groupName ? `小组 ${acc.groupName}` : ''}${acc.groupName && acc.reporter ? ' · ' : ''}${acc.reporter ? `提报 ${acc.reporter}` : ''}`,
                  }}
                  style={{
                    display: 'block',
                    fontSize: 11.5,
                    color: token.colorTextSecondary,
                    marginTop: 2,
                  }}
                >
                  {acc.groupName ? `小组 ${acc.groupName}` : ''}
                  {acc.groupName && acc.reporter ? ' · ' : ''}
                  {acc.reporter ? `提报 ${acc.reporter}` : ''}
                </Text>
              )}
            </div>
          </Flex>

          <Flex vertical align="flex-end" gap={4} style={{ flexShrink: 0 }}>
            <span
              style={{
                padding: '2px 8px',
                borderRadius: 999,
                fontSize: 11.5,
                fontWeight: 600,
                border: '1px solid',
                ...accountToneStyle(orgTone, token),
              }}
            >
              {acc.orgName || '自营'}
            </span>
            <span style={{ fontSize: 11, color: token.colorTextSecondary }}>
              {dayjs(acc.importedAt || acc.createdAt).format('MM-DD HH:mm')}
            </span>
          </Flex>
        </Flex>

        {/* 2. 双段审核进度胶囊条 */}
        <Flex
          align="center"
          gap={8}
          style={{
            margin: '12px 0',
            padding: '6px 10px',
            borderRadius: 8,
            background: token.colorFillQuaternary,
          }}
        >
          <Tooltip
            title={
              acc.reviewState === 'REJECTED' && acc.reason
                ? `驳回原因：${acc.reason}`
                : undefined
            }
          >
            <span
              style={{
                padding: '2px 9px',
                borderRadius: 999,
                fontSize: 12,
                fontWeight: 600,
                border: '1px solid',
                ...accountToneStyle(beike.tone, token),
              }}
            >
              {beike.label}
            </span>
          </Tooltip>
          <span
            style={{
              flex: 1,
              height: 1,
              background: token.colorBorder,
            }}
          />
          <span
            style={{
              padding: '2px 9px',
              borderRadius: 999,
              fontSize: 12,
              fontWeight: 600,
              border: '1px solid',
              ...accountToneStyle(cust.tone, token),
            }}
          >
            {cust.label}
          </span>
        </Flex>

        {/* 3. 粉丝/作品数 + 客户定级结果盒 */}
        <div style={{ flex: 1 }}>
          <Row
            gutter={8}
            style={{
              background: token.colorFillQuaternary,
              borderRadius: 8,
              padding: '8px 10px',
              marginBottom: 10,
            }}
          >
            <Col span={12}>
              <div style={{ fontSize: 11.5, color: token.colorTextSecondary }}>
                粉丝量
              </div>
              <div
                style={{
                  fontSize: 15,
                  fontWeight: 700,
                  color: token.colorText,
                }}
              >
                {acc.followers?.toLocaleString() ?? '—'}
              </div>
            </Col>
            <Col span={12}>
              <div style={{ fontSize: 11.5, color: token.colorTextSecondary }}>
                作品数
              </div>
              <div
                style={{
                  fontSize: 15,
                  fontWeight: 700,
                  color: token.colorText,
                }}
              >
                {acc.works?.trim() || '—'}
              </div>
            </Col>
          </Row>

          {acc.reviewState === 'REJECTED' && acc.reason ? (
            <div
              style={{
                padding: '6px 10px',
                borderRadius: 8,
                background: token.red1,
                color: token.red8,
                fontSize: 12,
              }}
            >
              内审驳回：{acc.reason}
            </div>
          ) : hasCustResult ? (
            <div
              style={{
                padding: '7px 10px',
                borderRadius: 8,
                background: lvlStyle.background,
                border: `1px solid ${lvlStyle.borderColor}`,
                fontSize: 12,
              }}
            >
              <Flex justify="space-between" align="center">
                <Space size={6}>
                  {acc.customerLevel && (
                    <span
                      style={{
                        fontWeight: 700,
                        color: lvlStyle.color,
                      }}
                    >
                      {acc.customerLevel.endsWith('级')
                        ? acc.customerLevel
                        : `${acc.customerLevel} 级`}
                    </span>
                  )}
                  {acc.customerManual && (
                    <Tag color="gold" style={{ margin: 0, fontSize: 11 }}>
                      人工修正
                    </Tag>
                  )}
                </Space>
                {access.canQuarkInternalAudit && (
                  <Space size={8}>
                    <a
                      style={{ fontSize: 11.5 }}
                      onClick={() => setRatingTarget(acc)}
                    >
                      修正
                    </a>
                    <a
                      style={{ fontSize: 11.5 }}
                      onClick={() => setHistoryTarget(acc)}
                    >
                      历史
                    </a>
                  </Space>
                )}
              </Flex>
              {acc.customerRejectReason && acc.customerRejectReason !== '-' && (
                <Text
                  ellipsis={{ tooltip: acc.customerRejectReason }}
                  style={{
                    display: 'block',
                    color: token.red8,
                    fontSize: 12,
                    marginTop: 4,
                  }}
                >
                  原因：{acc.customerRejectReason}
                </Text>
              )}
              {acc.customerNote && acc.customerNote !== '-' && (
                <Text
                  ellipsis={{ tooltip: acc.customerNote }}
                  style={{
                    display: 'block',
                    color: token.colorTextSecondary,
                    fontSize: 12,
                    marginTop: 2,
                  }}
                >
                  备注：{acc.customerNote}
                </Text>
              )}
            </div>
          ) : (
            <Flex
              justify="space-between"
              align="center"
              style={{ minHeight: 24 }}
            >
              <span style={{ fontSize: 12, color: token.colorTextSecondary }}>
                {acc.status === 'EXPORTED'
                  ? '已交付客户，待评级回执'
                  : '待内审通过后交付'}
              </span>
              {access.canQuarkInternalAudit && acc.status === 'EXPORTED' && (
                <a
                  style={{ fontSize: 12 }}
                  onClick={() => setRatingTarget(acc)}
                >
                  录入评级
                </a>
              )}
            </Flex>
          )}
        </div>

        {/* 4. 底栏：日期与外链 */}
        <Flex
          justify="space-between"
          align="center"
          style={{
            marginTop: 12,
            paddingTop: 10,
            borderTop: `1px solid ${token.colorSplit}`,
            fontSize: 12,
          }}
        >
          <span style={{ color: token.colorTextSecondary }}>
            {acc.distributeTime
              ? `分发 ${acc.distributeTime}`
              : `提报 ${dayjs(acc.importedAt || acc.createdAt).format('YYYY-MM-DD')}`}
          </span>
          <Space size={10}>
            {acc.homepage?.startsWith('http') && (
              <a href={acc.homepage} target="_blank" rel="noreferrer">
                访问主页
              </a>
            )}
            {access.canQuarkInternalAudit && (
              <a onClick={() => setOrgEditTarget(acc)}>修改</a>
            )}
          </Space>
        </Flex>
      </Card>
    );
  };

  const showTrackCounts =
    !groupFilter &&
    !customerLevel &&
    !appliedKeyword &&
    !platform &&
    !dateRange[0] &&
    !dateRange[1];

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {/* 最近一次批量上传实时回执条 */}
      {latestBatch && (
        <Alert
          type={latestBatch.accepted > 0 ? 'success' : 'warning'}
          showIcon
          closable={{ onClose: () => setLatestBatch(null) }}
          style={{ marginBottom: 14 }}
          title={
            <Flex justify="space-between" align="center" wrap gap={8}>
              <span>
                工作簿「{latestBatch.filename}」处理完成：总计{' '}
                <b>{latestBatch.total}</b> 行，成功入库{' '}
                <b style={{ color: token.green8 }}>{latestBatch.accepted}</b>{' '}
                条，重复拦截 <b>{latestBatch.duplicates}</b> 条，格式/门槛未通过{' '}
                <b style={{ color: token.red8 }}>{latestBatch.rejected}</b> 条。
              </span>
              <Space>
                <Button
                  size="small"
                  onClick={() => {
                    setRowsPage(1);
                    setRowsDrawerBatch(latestBatch);
                  }}
                >
                  查看逐行明细
                </Button>
                {latestBatch.rejected + latestBatch.duplicates > 0 && (
                  <Button
                    size="small"
                    danger
                    onClick={() =>
                      void downloadWithAuth(
                        `/api/quark/rejections.xlsx?batchId=${latestBatch.id}`,
                        `提报未通过明细_${latestBatch.id}.xlsx`,
                      )
                    }
                  >
                    下载未通过明细
                  </Button>
                )}
              </Space>
            </Flex>
          }
        />
      )}

      {/* 顶部工具面板：一体化胶囊轨道 + 操作按钮组 + 紧凑筛选行 */}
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
          <FilterTabs<ReviewTrackKey>
            value={track}
            showCounts={showTrackCounts}
            items={TRACK_ITEMS.map((it) => ({
              key: it.key,
              label: it.label,
              count: summary ? summary[it.summaryField] : undefined,
            }))}
            onChange={(nextKey) => {
              setTrack(nextKey);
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
                  单条提报
                </Button>
                <Button
                  type={access.isSupplier ? 'primary' : 'default'}
                  style={{ height: 36, borderRadius: 9 }}
                  onClick={() => {
                    setBatchFile(null);
                    setBatchOrgId(
                      access.isSupplier
                        ? currentUser?.orgId
                        : supplierOrgs[0]?.id || 1,
                    );
                    setBatchGroupId(currentUser?.groupId || 0);
                    setBatchOpen(true);
                  }}
                >
                  批量提报
                </Button>
              </>
            )}
            {access.canQuarkInternalAudit && (
              <Button
                type="primary"
                style={{
                  height: 36,
                  borderRadius: 9,
                }}
                onClick={() => history.push('/quark/review')}
              >
                终审
                {summary?.pendingReview !== undefined && (
                  <Badge
                    count={summary.pendingReview}
                    overflowCount={9999}
                    style={{
                      marginLeft: 6,
                      backgroundColor: token.colorBgContainer,
                      color: token.blue8,
                      fontWeight: 700,
                    }}
                  />
                )}
              </Button>
            )}
            {(access.canUploadData || access.canQuarkInternalAudit) && (
              <Button
                style={{ height: 36, borderRadius: 9 }}
                onClick={() => {
                  setHubTab(
                    access.canQuarkInternalAudit ? 'exports' : 'imports',
                  );
                  setDeliveryRequestKey(
                    `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
                  );
                  setDeliveryDrawerOpen(true);
                }}
              >
                {access.canQuarkInternalAudit ? '交付导出' : '提报批次 / 日志'}
                {access.canQuarkInternalAudit &&
                  (summary?.readyExport ?? 0) > 0 && (
                    <Badge
                      count={summary?.readyExport}
                      overflowCount={9999}
                      style={{
                        marginLeft: 6,
                        backgroundColor: token.green1,
                        color: token.green8,
                        borderColor: token.green3,
                        fontWeight: 700,
                      }}
                    />
                  )}
              </Button>
            )}
            {access.canQuarkInternalAudit && (
              <Button
                style={{ height: 36, borderRadius: 9 }}
                onClick={() => history.push('/quark/distribution')}
              >
                客户评级校准
              </Button>
            )}
          </Space>
        </Flex>

        <Flex
          justify="space-between"
          align="center"
          wrap
          gap={8}
          style={{ paddingTop: 12, borderTop: `1px solid ${token.colorSplit}` }}
        >
          <Space wrap size={6}>
            {!access.isSupplier && (
              <Select
                style={{ width: 128, height: 36 }}
                value={orgFilter}
                onChange={(v) => {
                  setOrgFilter(v);
                  setGroupFilter(0);
                  setCurrentPage(1);
                }}
                options={[
                  { label: '全部合作机构', value: 0 },
                  ...orgs.map((o) => ({ label: o.name, value: o.id })),
                ]}
              />
            )}

            {!access.isSupplier && filterGroups.length > 0 && (
              <Select
                style={{ width: 112, height: 36 }}
                value={groupFilter}
                onChange={(v) => {
                  setGroupFilter(v);
                  setCurrentPage(1);
                }}
                options={[
                  { label: '全部小组', value: 0 },
                  ...filterGroups.map((g) => ({ label: g.name, value: g.id })),
                ]}
              />
            )}

            <Select
              style={{ width: 98, height: 36 }}
              value={platform}
              onChange={(v) => {
                setPlatform(v);
                setCurrentPage(1);
              }}
              options={[
                { label: '全部平台', value: '' },
                { label: '抖音', value: '抖音' },
                { label: '小红书', value: '小红书' },
                { label: '哔哩哔哩', value: 'B站' },
              ]}
            />

            <Select
              style={{ width: 108, height: 36 }}
              value={customerLevel}
              onChange={(v) => {
                setCustomerLevel(v);
                setCurrentPage(1);
              }}
              options={[
                { label: '全部定级', value: '' },
                { label: 'S / A 优质', value: 'SA' },
                { label: 'S 级', value: 'S' },
                { label: 'A 级', value: 'A' },
                { label: 'B 级', value: 'B' },
                { label: 'C 级', value: 'C' },
                { label: 'D 级', value: 'D' },
              ]}
            />

            <RangePicker
              style={{ width: 200, height: 36 }}
              value={
                dateRange[0] && dateRange[1]
                  ? [dayjs(dateRange[0]), dayjs(dateRange[1])]
                  : null
              }
              onChange={(dates) => {
                setDateRange([
                  dates?.[0] ? dates[0].format('YYYY-MM-DD') : '',
                  dates?.[1] ? dates[1].format('YYYY-MM-DD') : '',
                ]);
                setCurrentPage(1);
              }}
            />

            <Space.Compact>
              <Input
                style={{ width: 162, height: 36 }}
                allowClear
                placeholder="昵称 / ID / 提报人"
                prefix={
                  <SearchOutlined style={{ color: token.colorTextSecondary }} />
                }
                value={keyword}
                onChange={(e) => {
                  const val = e.target.value;
                  setKeyword(val);
                  if (!val && appliedKeyword) {
                    setAppliedKeyword('');
                    setCurrentPage(1);
                  }
                }}
                onPressEnter={() => {
                  setAppliedKeyword(keyword.trim());
                  setCurrentPage(1);
                }}
              />
              <Button
                type="primary"
                style={{ height: 36 }}
                onClick={() => {
                  setAppliedKeyword(keyword.trim());
                  setCurrentPage(1);
                }}
              >
                查询
              </Button>
            </Space.Compact>

            {hasFilter && (
              <Button
                style={{ height: 36, borderRadius: 9 }}
                onClick={resetFilters}
              >
                重置
              </Button>
            )}
          </Space>

          <Space size={6} wrap>
            <Text type="secondary" style={{ fontSize: 13 }}>
              共 <b>{totalCount.toLocaleString()}</b> 个账号
            </Text>
            <Button
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => {
                const qs = new URLSearchParams();
                if (track !== 'all') qs.set('reviewFilter', track);
                if (customerLevel) qs.set('customerLevel', customerLevel);
                if (appliedKeyword) qs.set('keyword', appliedKeyword);
                if (platform) qs.set('platform', platform);
                if (!access.isSupplier && orgFilter > 0)
                  qs.set('orgId', String(orgFilter));
                if (!access.isSupplier && groupFilter > 0)
                  qs.set('groupId', String(groupFilter));
                if (dateRange[0]) qs.set('startDate', dateRange[0]);
                if (dateRange[1]) qs.set('endDate', dateRange[1]);
                void downloadWithAuth(
                  `/api/quark/accounts.xlsx?${qs.toString()}`,
                  `夸克提报账号_${dayjs().format('YYYYMMDD_HHmm')}.xlsx`,
                );
              }}
            >
              导出
            </Button>
            <Button
              icon={<ReloadOutlined />}
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => void refreshAll()}
            />
            <Segmented
              value={viewMode}
              onChange={(v) => setViewMode(v as 'card' | 'table')}
              options={[
                { value: 'card', icon: <AppstoreOutlined /> },
                { value: 'table', icon: <UnorderedListOutlined /> },
              ]}
            />
          </Space>
        </Flex>
      </Card>

      {/* 主内容：达人卡片网格视图 / 表格明细视图 */}
      {accountsError ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Alert
            type="error"
            showIcon
            title="提报账号列表加载失败"
            description={
              accountsErrObj instanceof Error
                ? accountsErrObj.message
                : '请检查网络或重新登录后重试'
            }
            action={
              <Button size="small" onClick={() => void refetchAccounts()}>
                重试
              </Button>
            }
          />
        </Card>
      ) : isLoading ? (
        <Card variant="borderless">
          <Flex justify="center" align="center" style={{ padding: 64 }}>
            <Spin size="large" />
          </Flex>
        </Card>
      ) : allItems.length === 0 ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Empty
            description={
              hasFilter
                ? '当前筛选条件下没有匹配的提报账号'
                : '暂无已入库账号，可点击右上角「单条提报」或「批量提报」录入'
            }
          />
        </Card>
      ) : viewMode === 'card' ? (
        <>
          <Row gutter={[14, 14]}>
            {pagedItems.map((acc) => (
              <Col xs={24} sm={12} lg={8} xl={6} key={acc.id}>
                {renderAccountCard(acc)}
              </Col>
            ))}
          </Row>
          <Flex justify="end" style={{ marginTop: 18 }}>
            <Pagination
              current={currentPage}
              pageSize={pageSize}
              total={totalCount}
              showSizeChanger
              showQuickJumper
              showTotal={(t) => `共 ${t.toLocaleString()} 个账号`}
              pageSizeOptions={[12, 24, 48, 96]}
              onChange={(p, ps) => {
                setCurrentPage(p);
                setPageSize(ps);
              }}
            />
          </Flex>
        </>
      ) : (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Table<QuarkAccount>
            rowKey="id"
            size="middle"
            loading={isLoading}
            dataSource={allItems}
            scroll={{ x: 1320 }}
            pagination={{
              current: currentPage,
              pageSize,
              total: totalCount,
              showSizeChanger: true,
              showQuickJumper: true,
              pageSizeOptions: [24, 48, 96],
              showTotal: (t) => `共 ${t.toLocaleString()} 个账号`,
              onChange: (p, ps) => {
                setCurrentPage(p);
                setPageSize(ps);
              },
            }}
            columns={[
              {
                title: '平台',
                dataIndex: 'platform',
                width: 106,
                render: (v: string) => (
                  <Space size={7} align="center">
                    <PlatformLogo platform={v} size={20} />
                    <span>{v}</span>
                  </Space>
                ),
              },
              {
                title: '达人昵称 / ID',
                render: (_, r) => (
                  <div>
                    <Text strong>{r.nickname}</Text>
                    <div
                      style={{ fontSize: 12, color: token.colorTextSecondary }}
                    >
                      ID: {r.accountId}{' '}
                      <CopyOutlined
                        style={{ cursor: 'pointer' }}
                        onClick={() => void copyText(r.accountId, '账号 ID')}
                      />
                    </div>
                  </div>
                ),
              },
              ...(!access.isSupplier
                ? [
                    {
                      title: '所属机构 / 小组',
                      width: 160,
                      render: (_: unknown, r: QuarkAccount) =>
                        `${r.orgName || '-'}${r.groupName ? ` / ${r.groupName}` : ''}`,
                    },
                  ]
                : []),
              {
                title: '粉丝 / 作品',
                width: 140,
                render: (_, r) =>
                  `${r.followers?.toLocaleString() ?? '-'} / ${r.works || '-'}`,
              },
              {
                title: '类目 / 提报人',
                width: 140,
                render: (_, r) => `${r.category || '-'} · ${r.reporter || '-'}`,
              },
              {
                title: '内审进度',
                width: 120,
                render: (_, r) => {
                  const b = getBeikeFlow(r);
                  return (
                    <Tag style={accountToneStyle(b.tone, token)}>{b.label}</Tag>
                  );
                },
              },
              {
                title: '客户审核与定级',
                width: 180,
                render: (_, r) => {
                  const c = getCustomerFlow(r);
                  return (
                    <Space size={4}>
                      <Tag style={accountToneStyle(c.tone, token)}>
                        {c.label}
                      </Tag>
                      {r.customerLevel && (
                        <Tag
                          style={accountToneStyle(
                            LEVEL_TONES[
                              r.customerLevel.trim().charAt(0).toUpperCase()
                            ] || 'neutral',
                            token,
                          )}
                        >
                          {r.customerLevel}
                        </Tag>
                      )}
                    </Space>
                  );
                },
              },
              {
                title: '操作',
                width: 196,
                fixed: 'right',
                render: (_, r) => (
                  <Space size={10} style={{ whiteSpace: 'nowrap' }}>
                    {r.homepage?.startsWith('http') && (
                      <a href={r.homepage} target="_blank" rel="noreferrer">
                        主页
                      </a>
                    )}
                    {access.canQuarkInternalAudit && (
                      <>
                        {r.status === 'EXPORTED' ? (
                          <a onClick={() => setRatingTarget(r)}>评级</a>
                        ) : (
                          <Text type="secondary" style={{ fontSize: 12 }}>
                            待交付
                          </Text>
                        )}
                        <a onClick={() => setHistoryTarget(r)}>记录</a>
                        <a onClick={() => setOrgEditTarget(r)}>修改</a>
                      </>
                    )}
                  </Space>
                ),
              },
            ]}
          />
        </Card>
      )}

      {/* 单条提报弹窗 */}
      <ModalForm<{
        orgId?: number;
        groupId?: number;
        nickname: string;
        accountId: string;
        homepage: string;
        followers?: string;
        works?: string;
        category?: string;
        reporter?: string;
      }>
        title="单条达人账号提报"
        open={singleOpen}
        onOpenChange={setSingleOpen}
        width={560}
        modalProps={{ centered: true, destroyOnHidden: true }}
        initialValues={{
          orgId: access.isSupplier ? currentUser?.orgId : supplierOrgs[0]?.id,
          groupId: currentUser?.groupId || 0,
          reporter: currentUser?.name || '',
        }}
        onFinish={async (values) => {
          if (!access.isSupplier && (!values.orgId || values.orgId <= 1)) {
            message.warning('请先选择有效的外部供应商机构');
            return false;
          }
          await quarkApi.submitSingleQuarkAccount({
            ...values,
            submitDate: dayjs().format('YYYY-MM-DD'),
          });
          message.success('账号已通过校验并入库登记查重');
          await refreshAll();
          return true;
        }}
      >
        {!access.isSupplier && (
          <ProFormSelect
            name="orgId"
            label="归属供应商机构"
            rules={[{ required: true, message: '请选择供应商机构' }]}
            options={supplierOrgs.map((o) => ({ label: o.name, value: o.id }))}
          />
        )}
        <Row gutter={12}>
          <Col span={12}>
            <ProFormText
              name="nickname"
              label="账号昵称（禁止含 Emoji）"
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={12}>
            <ProFormText
              name="accountId"
              label="平台账号 ID"
              rules={[{ required: true }]}
            />
          </Col>
        </Row>
        <ProFormText
          name="homepage"
          label="完整主页链接（支持抖音 / 小红书 / 哔哩哔哩 HTTPS 主页）"
          rules={[{ required: true }]}
        />
        <ProFormDependency name={['homepage']}>
          {({ homepage }) => {
            const raw = String(homepage || '')
              .trim()
              .toLowerCase();
            if (!raw) return null;
            const detected = raw.includes('douyin.com')
              ? { name: '抖音', color: 'blue' }
              : raw.includes('xiaohongshu.com')
                ? { name: '小红书', color: 'red' }
                : raw.includes('bilibili.com')
                  ? { name: '哔哩哔哩 (B站)', color: 'magenta' }
                  : null;
            return (
              <div style={{ marginTop: -10, marginBottom: 12 }}>
                {detected ? (
                  <Tag color={detected.color}>
                    识别平台：{detected.name}（自动清理链接查询参数）
                  </Tag>
                ) : (
                  <Tag color="warning">
                    暂未识别到抖音 / 小红书 / B站主页域名，请填写完整 HTTPS
                    主页链接
                  </Tag>
                )}
              </div>
            );
          }}
        </ProFormDependency>
        <Row gutter={12}>
          <Col span={8}>
            <ProFormText
              name="followers"
              label="粉丝量（支持万/W）"
              rules={[{ required: true, message: '请填写粉丝量' }]}
            />
          </Col>
          <Col span={8}>
            <ProFormText
              name="works"
              label="作品数"
              rules={[{ required: true, message: '请填写作品数' }]}
            />
          </Col>
          <Col span={8}>
            <ProFormText name="category" label="内容类目" />
          </Col>
        </Row>
        <ProFormText name="reporter" label="提报人姓名" />
      </ModalForm>

      {/* 批量提报工作簿弹窗 */}
      <Modal
        centered
        title="批量导入账号提报工作簿 (.xlsx)"
        open={batchOpen}
        confirmLoading={uploading}
        onCancel={() => setBatchOpen(false)}
        okText="确认导入并自动查重"
        okButtonProps={{ disabled: !batchFile }}
        onOk={async () => {
          if (!batchFile) return;
          if (!access.isSupplier && (!batchOrgId || batchOrgId <= 1)) {
            message.warning('请先选择有效的外部供应商机构后再导入');
            return;
          }
          setUploading(true);
          try {
            const batch = await quarkApi.uploadQuarkAccountsWorkbook({
              file: batchFile,
              kind: 'SUPPLIER',
              orgId: batchOrgId,
              groupId: batchGroupId || undefined,
            });
            setLatestBatch(batch);
            setBatchOpen(false);
            message.success(
              `导入完成：有效入库 ${batch.accepted} 条，重复 ${batch.duplicates} 条，驳回 ${batch.rejected} 条`,
            );
            await refreshAll();
          } finally {
            setUploading(false);
          }
        }}
      >
        <Flex vertical gap={14}>
          <Flex justify="space-between" align="center">
            <Text type="secondary">
              请按最新标准模板填写，账号 ID 列请保持文本格式
            </Text>
            <Button
              size="small"
              type="link"
              onClick={() =>
                void downloadWithAuth(
                  '/api/quark/import-templates/SUPPLIER/download',
                  '供应商账号提报模板.xlsx',
                )
              }
            >
              下载提报模板
            </Button>
          </Flex>

          {!access.isSupplier && (
            <Row gutter={12}>
              <Col span={12}>
                <div style={{ marginBottom: 4, fontSize: 13 }}>
                  来源合作机构
                </div>
                <Select
                  style={{ width: '100%' }}
                  placeholder="请选择供应商机构"
                  value={batchOrgId && batchOrgId > 1 ? batchOrgId : undefined}
                  onChange={(v) => {
                    setBatchOrgId(v);
                    setBatchGroupId(0);
                  }}
                  options={supplierOrgs.map((o) => ({
                    label: o.name,
                    value: o.id,
                  }))}
                />
              </Col>
              <Col span={12}>
                <div style={{ marginBottom: 4, fontSize: 13 }}>归属小组</div>
                <Select
                  style={{ width: '100%' }}
                  value={batchGroupId}
                  onChange={setBatchGroupId}
                  options={[
                    { label: '不限小组', value: 0 },
                    ...groups
                      .filter((g) => g.orgId === batchOrgId)
                      .map((g) => ({ label: g.name, value: g.id })),
                  ]}
                />
              </Col>
            </Row>
          )}

          <Upload.Dragger
            accept=".xlsx"
            maxCount={1}
            fileList={
              batchFile
                ? [{ uid: '1', name: batchFile.name, status: 'done' }]
                : []
            }
            onChange={(info) => {
              if (info.fileList.length === 0) setBatchFile(null);
            }}
            beforeUpload={(f) => {
              setBatchFile(f);
              return false;
            }}
          >
            <p className="ant-upload-drag-icon">
              <InboxOutlined />
            </p>
            <p className="ant-upload-text">
              点击或将提报 .xlsx 工作簿拖拽至此处
            </p>
            <p className="ant-upload-hint">
              支持自动截断主页链接参数、换算万/W粉丝量并拦截跨机构重复提报
            </p>
          </Upload.Dragger>
        </Flex>
      </Modal>

      {/* 批次逐行明细抽屉 */}
      <Drawer
        title={
          rowsDrawerBatch
            ? `导入批次逐行对账：${rowsDrawerBatch.filename}`
            : '批次明细'
        }
        size={760}
        open={Boolean(rowsDrawerBatch)}
        onClose={() => setRowsDrawerBatch(null)}
      >
        <Table<QuarkSourceRow>
          size="small"
          rowKey="id"
          loading={rowsLoading}
          dataSource={batchRows}
          pagination={{
            current: rowsPage,
            pageSize: rowsPageSize,
            total: batchRowsTotal,
            showSizeChanger: true,
            showTotal: (t) => `共 ${t.toLocaleString()} 行`,
            onChange: (p, ps) => {
              setRowsPage(p);
              setRowsPageSize(ps);
            },
          }}
          columns={[
            { title: '行号', dataIndex: 'rowNo', width: 65 },
            { title: '平台', dataIndex: 'platform', width: 80 },
            {
              title: '昵称',
              dataIndex: 'nickname',
              width: 130,
              ellipsis: true,
            },
            {
              title: '账号 ID',
              dataIndex: 'accountId',
              width: 140,
              ellipsis: true,
            },
            {
              title: '结果',
              dataIndex: 'outcome',
              width: 95,
              render: (v: string) =>
                v === 'ACCEPTED' ? (
                  <Tag color="success">已入库</Tag>
                ) : v === 'DUPLICATE' ? (
                  <Tag color="warning">重复拦截</Tag>
                ) : (
                  <Tag color="error">未通过</Tag>
                ),
            },
            { title: '说明', dataIndex: 'reason' },
          ]}
        />
      </Drawer>

      {/* 客户评级人工修正弹窗（仅贝壳内部可见） */}
      <ModalForm<{
        auditStatus: string;
        level: string;
        rejectReason: string;
        note: string;
        reason: string;
      }>
        key={ratingTarget ? `rate-${ratingTarget.id}` : 'rate-closed'}
        title={
          ratingTarget
            ? `客户评级人工修正：${ratingTarget.nickname}`
            : '客户评级修正'
        }
        open={Boolean(ratingTarget)}
        onOpenChange={(open) => !open && setRatingTarget(null)}
        width={520}
        modalProps={{ centered: true, destroyOnHidden: true }}
        initialValues={
          ratingTarget
            ? {
                auditStatus: ratingTarget.customerAuditStatus || '审核通过',
                level: ratingTarget.customerLevel || '',
                rejectReason: ratingTarget.customerRejectReason || '',
                note: ratingTarget.customerNote || '',
                reason: '',
              }
            : undefined
        }
        onFinish={async (values) => {
          if (!ratingTarget) return false;
          await quarkApi.saveCustomerRatingManual(ratingTarget.id, values);
          message.success('客户评级修正已保存并记入审计轨迹');
          setRatingTarget(null);
          await refreshAll();
          return true;
        }}
      >
        <Row gutter={12}>
          <Col span={12}>
            <ProFormSelect
              name="auditStatus"
              label="客户审核状态"
              rules={[{ required: true }]}
              options={[
                { label: '待审核', value: '待审核' },
                { label: '审核通过', value: '审核通过' },
                { label: '审核不通过', value: '审核不通过' },
              ]}
            />
          </Col>
          <Col span={12}>
            <ProFormSelect
              name="level"
              label="客户定级（可留空）"
              options={[
                { label: '未定级', value: '' },
                { label: 'S 级', value: 'S' },
                { label: 'A 级', value: 'A' },
                { label: 'B 级', value: 'B' },
                { label: 'C 级', value: 'C' },
                { label: 'D 级', value: 'D' },
              ]}
            />
          </Col>
        </Row>
        <ProFormDependency name={['auditStatus']}>
          {({ auditStatus }) => (
            <ProFormText
              name="rejectReason"
              label="客户不通过原因（审核不通过时必填）"
              rules={
                auditStatus === '审核不通过'
                  ? [
                      {
                        required: true,
                        message: '选择审核不通过时必须填写原因',
                      },
                    ]
                  : undefined
              }
            />
          )}
        </ProFormDependency>
        <ProFormText name="note" label="客户备注" />
        <ProFormText
          name="reason"
          label="本次人工修正原因（必填，写入审计记录）"
          rules={[{ required: true, message: '请填写修正原因' }]}
        />
      </ModalForm>

      {/* 修改提报账号所属机构弹窗（仅贝壳内部可见） */}
      <ModalForm<{
        orgId: number;
        groupId?: number;
      }>
        key={orgEditTarget ? `org-edit-${orgEditTarget.id}` : 'org-edit-closed'}
        form={orgEditForm}
        title={
          orgEditTarget
            ? `修改所属机构：${orgEditTarget.nickname}`
            : '修改所属机构'
        }
        open={Boolean(orgEditTarget)}
        onOpenChange={(open) => !open && setOrgEditTarget(null)}
        width={460}
        modalProps={{ centered: true, destroyOnHidden: true }}
        initialValues={
          orgEditTarget
            ? {
                orgId:
                  orgEditTarget.orgId > 1
                    ? orgEditTarget.orgId
                    : supplierOrgs[0]?.id,
                groupId: orgEditTarget.groupId || 0,
              }
            : undefined
        }
        onFinish={async (values) => {
          if (!orgEditTarget) return false;
          await quarkApi.updateQuarkAccountOrg(orgEditTarget.id, {
            orgId: values.orgId,
            groupId: values.groupId || 0,
          });
          message.success('账号所属机构已更新');
          setOrgEditTarget(null);
          await refreshAll();
          return true;
        }}
      >
        {orgEditTarget && (
          <div
            style={{
              marginBottom: 16,
              padding: '10px 12px',
              borderRadius: 8,
              background: token.colorFillQuaternary,
              border: `1px solid ${token.colorBorderSecondary}`,
              fontSize: 12.5,
            }}
          >
            <Flex justify="space-between" align="center" gap={8}>
              <Text strong>
                {orgEditTarget.platform} · {orgEditTarget.nickname}
              </Text>
              <Text type="secondary">ID: {orgEditTarget.accountId}</Text>
            </Flex>
            <div style={{ marginTop: 4, color: token.colorTextSecondary }}>
              当前归属：{orgEditTarget.orgName || '未分配'}
              {orgEditTarget.groupName ? ` / ${orgEditTarget.groupName}` : ''}
            </div>
          </div>
        )}
        <ProFormSelect
          name="orgId"
          label="所属合作机构"
          rules={[{ required: true, message: '请选择所属合作机构' }]}
          options={supplierOrgs.map((o) => ({ label: o.name, value: o.id }))}
          fieldProps={{
            showSearch: true,
            optionFilterProp: 'label',
            onChange: () => {
              orgEditForm.setFieldValue('groupId', 0);
            },
          }}
        />
        <ProFormDependency name={['orgId']}>
          {({ orgId }) => {
            const orgGroups = groups.filter((g) => g.orgId === orgId);
            if (orgGroups.length === 0) return null;
            return (
              <ProFormSelect
                name="groupId"
                label="归属小组（选填）"
                options={[
                  { label: '不指定小组', value: 0 },
                  ...orgGroups.map((g) => ({ label: g.name, value: g.id })),
                ]}
              />
            );
          }}
        </ProFormDependency>
      </ModalForm>

      {/* 客户评级修正历史弹窗 */}
      <Modal
        centered
        title={
          historyTarget
            ? `客户评级变更记录：${historyTarget.nickname}`
            : '变更记录'
        }
        open={Boolean(historyTarget)}
        onCancel={() => setHistoryTarget(null)}
        footer={null}
        width={680}
      >
        <Table<CustomerRatingEdit>
          size="small"
          rowKey="id"
          loading={historyLoading}
          dataSource={ratingHistory}
          pagination={false}
          columns={[
            {
              title: '时间',
              width: 145,
              render: (_, r) => dayjs(r.createdAt).format('YYYY-MM-DD HH:mm'),
            },
            {
              title: '来源',
              width: 100,
              render: (_, r) => (
                <Tag color={r.source === 'MANUAL' ? 'gold' : 'blue'}>
                  {r.source === 'MANUAL' ? '人工修正' : '表格覆盖'}
                </Tag>
              ),
            },
            {
              title: '变更前 → 变更后',
              render: (_, r) =>
                `${r.before.auditStatus || '未审'}(${r.before.level || '-'}) → ${r.after.auditStatus || '未审'}(${r.after.level || '-'})`,
            },
            { title: '修正说明', dataIndex: 'reason' },
            { title: '操作人', dataIndex: 'actorName', width: 90 },
          ]}
        />
      </Modal>

      {/* 批次与交付中心抽屉（提报导入批次 / 客户交付包 / 终审日志） */}
      <Drawer
        title={
          access.canQuarkInternalAudit
            ? '批次与客户交付中心'
            : '提报导入批次与终审日志'
        }
        open={deliveryDrawerOpen}
        onClose={() => setDeliveryDrawerOpen(false)}
        size="large"
      >
        <div style={{ marginBottom: 14 }}>
          <FilterTabs<'imports' | 'exports' | 'reviews'>
            nowrap
            value={hubTab}
            showCounts={false}
            items={
              access.canQuarkInternalAudit
                ? [
                    { key: 'exports', label: '客户交付包' },
                    { key: 'imports', label: '提报导入批次' },
                    { key: 'reviews', label: '近期终审日志' },
                  ]
                : [
                    { key: 'imports', label: '提报导入批次' },
                    { key: 'reviews', label: '近期终审日志' },
                  ]
            }
            onChange={(nextTab) => {
              setHubTab(nextTab);
              if (nextTab === 'reviews') setLogsPage(1);
            }}
          />
        </div>

        {hubTab === 'imports' ? (
          <>
            {access.canQuarkInternalAudit && (
              <Flex justify="end" style={{ marginBottom: 10 }}>
                <Button
                  size="small"
                  danger
                  onClick={() =>
                    void downloadWithAuth(
                      '/api/quark/rejections.xlsx?batchId=0&kind=SUPPLIER',
                      `全平台提报未通过明细_${dayjs().format('YYYYMMDD')}.xlsx`,
                    )
                  }
                >
                  下载全平台未通过明细 (.xlsx)
                </Button>
              </Flex>
            )}
            <Table<QuarkImportBatch>
              rowKey="id"
              size="small"
              loading={supplierImportsLoading}
              dataSource={supplierImports}
              pagination={{ pageSize: 12 }}
              locale={{
                emptyText: <Empty description="暂无提报导入批次记录" />,
              }}
              columns={[
                {
                  title: '批次',
                  width: 72,
                  render: (_, r) => <Text strong>#{r.id}</Text>,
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
                        style={{
                          fontSize: 12,
                          color: token.colorTextSecondary,
                        }}
                      >
                        {r.orgName || '-'} ·{' '}
                        {dayjs(r.createdAt).format('MM-DD HH:mm')}
                      </div>
                    </div>
                  ),
                },
                {
                  title: '入库 / 重复 / 驳回',
                  width: 150,
                  align: 'right',
                  render: (_, r) => (
                    <Space size={4}>
                      <Tag color="success" style={{ margin: 0 }}>
                        {r.accepted}
                      </Tag>
                      <Tag color="warning" style={{ margin: 0 }}>
                        {r.duplicates}
                      </Tag>
                      <Tag color="error" style={{ margin: 0 }}>
                        {r.rejected}
                      </Tag>
                    </Space>
                  ),
                },
                {
                  title: '操作',
                  width: 155,
                  render: (_, r) => (
                    <Space size={8}>
                      <a
                        onClick={() => {
                          setRowsPage(1);
                          setRowsDrawerBatch(r);
                        }}
                      >
                        逐行明细
                      </a>
                      {r.rejected + r.duplicates > 0 && (
                        <a
                          style={{ color: token.red8 }}
                          onClick={() =>
                            void downloadWithAuth(
                              `/api/quark/rejections.xlsx?batchId=${r.id}`,
                              `提报未通过明细_${r.id}.xlsx`,
                            )
                          }
                        >
                          失败明细
                        </a>
                      )}
                    </Space>
                  ),
                },
              ]}
            />
          </>
        ) : hubTab === 'reviews' ? (
          <>
            <Flex
              justify="space-between"
              align="center"
              wrap
              gap={8}
              style={{ marginBottom: 12 }}
            >
              <Space wrap size={8}>
                <Select
                  style={{ width: 112 }}
                  value={logsDecision}
                  onChange={(v) => {
                    setLogsDecision(v);
                    setLogsPage(1);
                  }}
                  options={[
                    { label: '全部结论', value: '' },
                    { label: '通过', value: 'APPROVED' },
                    { label: '驳回', value: 'REJECTED' },
                    { label: '撤回重审', value: 'REVERT' },
                  ]}
                />
                <Space.Compact>
                  <Input
                    allowClear
                    style={{ width: 170 }}
                    placeholder="搜昵称 / 原因 / 审核人"
                    value={logsKeywordInput}
                    onChange={(e) => {
                      const val = e.target.value;
                      setLogsKeywordInput(val);
                      if (!val && logsKeyword) {
                        setLogsKeyword('');
                        setLogsPage(1);
                      }
                    }}
                    onPressEnter={() => {
                      setLogsKeyword(logsKeywordInput.trim());
                      setLogsPage(1);
                    }}
                  />
                  <Button
                    type="primary"
                    onClick={() => {
                      setLogsKeyword(logsKeywordInput.trim());
                      setLogsPage(1);
                    }}
                  >
                    筛选
                  </Button>
                </Space.Compact>
              </Space>
              <Button
                size="small"
                onClick={() => {
                  const qs = new URLSearchParams();
                  if (!access.isSupplier && orgFilter > 0)
                    qs.set('orgId', String(orgFilter));
                  if (logsDecision) qs.set('decision', logsDecision);
                  if (logsKeyword) qs.set('keyword', logsKeyword);
                  void downloadWithAuth(
                    `/api/quark/review-logs.xlsx?${qs.toString()}`,
                    `夸克终审日志_${dayjs().format('YYYYMMDD_HHmm')}.xlsx`,
                  );
                }}
              >
                导出日志 (.xlsx)
              </Button>
            </Flex>
            <Table<QuarkReviewLog>
              rowKey="id"
              size="small"
              loading={reviewLogsLoading}
              dataSource={reviewLogsPage?.items || []}
              pagination={{
                current: logsPage,
                pageSize: logsPageSize,
                total: reviewLogsPage?.total ?? 0,
                showSizeChanger: true,
                showTotal: (t) => `共 ${t.toLocaleString()} 条`,
                onChange: (p, ps) => {
                  setLogsPage(p);
                  setLogsPageSize(ps);
                },
              }}
              locale={{ emptyText: <Empty description="暂无终审记录" /> }}
              columns={[
                {
                  title: '账号',
                  ellipsis: true,
                  render: (_, r) => (
                    <Flex align="center" gap={10}>
                      <PlatformLogo platform={r.platform} size={22} />
                      <div style={{ minWidth: 0 }}>
                        <Text strong>{r.nickname}</Text>
                        <div
                          style={{
                            fontSize: 12,
                            color: token.colorTextSecondary,
                          }}
                        >
                          {r.platform} · {r.orgName || '-'}
                        </div>
                      </div>
                    </Flex>
                  ),
                },
                {
                  title: '结论',
                  width: 90,
                  render: (_, r) =>
                    r.decision === 'APPROVED' ? (
                      <Tag color="success">通过</Tag>
                    ) : r.decision === 'REVERT' ? (
                      <Tag color="processing">撤回重审</Tag>
                    ) : (
                      <Tag color="error">驳回</Tag>
                    ),
                },
                {
                  title: '说明 / 原因',
                  dataIndex: 'note',
                  ellipsis: true,
                  render: (v: string) => v || '—',
                },
                {
                  title: '审核人 / 时间',
                  width: 155,
                  render: (_, r) =>
                    `${r.reviewer || '-'} · ${dayjs(r.createdAt).format('MM-DD HH:mm')}`,
                },
                ...(access.canQuarkInternalAudit
                  ? [
                      {
                        title: '操作',
                        width: 110,
                        align: 'right' as const,
                        render: (_: unknown, r: QuarkReviewLog) => {
                          if (r.accountStatus === 'EXPORTED') {
                            return <Tag>已交付锁定</Tag>;
                          }
                          if (r.decision === 'REVERT') {
                            return <Tag color="default">已撤回</Tag>;
                          }
                          if (
                            r.accountStatus === 'READY' &&
                            r.reviewState === 'PENDING'
                          ) {
                            return <Tag color="gold">待终审</Tag>;
                          }
                          return (
                            <Popconfirm
                              title="确认将该账号撤回至待终审队列？"
                              description="未交付前可重新核验；若原为驳回将校验查重键是否可用。"
                              okText="确认撤回"
                              cancelText="取消"
                              onConfirm={() =>
                                void handleRevertFromHub(r.accountId)
                              }
                            >
                              <Button
                                size="small"
                                type="link"
                                loading={revertingAccountId === r.accountId}
                              >
                                撤回重审
                              </Button>
                            </Popconfirm>
                          );
                        },
                      },
                    ]
                  : []),
              ]}
            />
          </>
        ) : (
          <>
            {(() => {
              const globalReadyCount =
                globalSummary?.readyExport ?? summary?.readyExport ?? 0;
              const globalPendingCount =
                globalSummary?.pendingReview ?? summary?.pendingReview ?? 0;
              return (
                <Card
                  variant="outlined"
                  size="small"
                  style={{
                    marginBottom: 16,
                    borderRadius: 10,
                    background: token.colorFillQuaternary,
                    borderColor: token.colorBorderSecondary,
                  }}
                >
                  <Flex vertical gap={10}>
                    <Flex justify="space-between" align="center" wrap gap={8}>
                      <div>
                        <Text
                          strong
                          style={{ fontSize: 13.5, color: token.colorText }}
                        >
                          当前全平台待交付汇总池：
                          <span
                            style={{
                              color:
                                globalReadyCount > 0
                                  ? token.green8
                                  : token.colorTextSecondary,
                              marginLeft: 4,
                            }}
                          >
                            {globalReadyCount.toLocaleString()} 条
                          </span>
                        </Text>
                        <div
                          style={{
                            fontSize: 12,
                            color: token.colorTextSecondary,
                            marginTop: 2,
                          }}
                        >
                          每次仅增量导出「终审已通过且尚未导出」的账号；导出后自动转为已交付，不会重复导出历史批次。
                        </div>
                      </div>
                      {globalPendingCount > 0 && (
                        <Button
                          size="small"
                          type="link"
                          onClick={() => {
                            setDeliveryDrawerOpen(false);
                            history.push('/quark/review');
                          }}
                        >
                          去终审 ({globalPendingCount}) →
                        </Button>
                      )}
                    </Flex>

                    <Flex
                      justify="space-between"
                      align="center"
                      wrap
                      gap={12}
                      style={{
                        paddingTop: 8,
                        borderTop: `1px solid ${token.colorBorderSecondary}`,
                      }}
                    >
                      <Checkbox
                        checked={autoConfirmDelivery}
                        onChange={(e) =>
                          setAutoConfirmDelivery(e.target.checked)
                        }
                      >
                        导出后自动锁入正式查重底库
                      </Checkbox>
                      <Space wrap size={8}>
                        <Button
                          type="link"
                          size="small"
                          onClick={() => {
                            setDeliveryDrawerOpen(false);
                            history.push('/quark/distribution');
                          }}
                        >
                          前往客户评级校准 →
                        </Button>
                        <Button
                          type="primary"
                          disabled={globalReadyCount === 0}
                          loading={deliveryExportBusy}
                          onClick={async () => {
                            setDeliveryExportBusy(true);
                            try {
                              const batch = await quarkApi.createDeliveryExport(
                                {
                                  autoConfirm: autoConfirmDelivery,
                                  requestKey: deliveryRequestKey,
                                },
                              );
                              setDeliveryRequestKey(
                                `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
                              );
                              if (!batch.accepted) {
                                message.info(
                                  batch.rejected
                                    ? `本次 ${batch.rejected} 条查重未通过，无可导出账号`
                                    : '当前暂无终审通过且未导出的账号',
                                );
                              } else {
                                message.success(
                                  `已生成交付批次 #${batch.id}：导出 ${batch.accepted} 条，重复打回 ${batch.rejected} 条`,
                                );
                                await downloadWithAuth(
                                  `/api/quark/exports/${batch.id}/file`,
                                  `夸克客户交付表_${batch.batchDay || dayjs().format('YYYYMMDD')}_${batch.id}.xlsx`,
                                );
                              }
                              await Promise.all([
                                refreshAll(),
                                queryClient.invalidateQueries({
                                  queryKey: ['quark-delivery-exports'],
                                }),
                              ]);
                            } finally {
                              setDeliveryExportBusy(false);
                            }
                          }}
                        >
                          查重并生成交付 Excel
                        </Button>
                      </Space>
                    </Flex>
                  </Flex>
                </Card>
              );
            })()}

            <Table<QuarkExportBatch>
              rowKey="id"
              size="small"
              loading={exportsLoading}
              dataSource={exportBatches}
              pagination={{ pageSize: 12 }}
              locale={{
                emptyText: <Empty description="暂无客户交付导出记录" />,
              }}
              columns={[
                {
                  title: '批次',
                  width: 72,
                  render: (_, r) => <Text strong>#{r.id}</Text>,
                },
                {
                  title: '覆盖机构',
                  dataIndex: 'orgName',
                  ellipsis: true,
                  render: (v: string) => v || '全机构汇总',
                },
                {
                  title: '导出条数',
                  dataIndex: 'accepted',
                  width: 84,
                  align: 'right',
                  render: (v: number) => (
                    <b style={{ color: token.green8 }}>{v.toLocaleString()}</b>
                  ),
                },
                {
                  title: '重复拦截',
                  dataIndex: 'rejected',
                  width: 84,
                  align: 'right',
                  render: (v: number) =>
                    v > 0 ? (
                      <Text type="danger">{v.toLocaleString()}</Text>
                    ) : (
                      <Text type="secondary">0</Text>
                    ),
                },
                {
                  title: '状态',
                  width: 90,
                  render: (_, r) => (
                    <Tag color={r.autoConfirm ? 'success' : 'warning'}>
                      {r.autoConfirm ? '已锁键' : '待确认'}
                    </Tag>
                  ),
                },
                {
                  title: '导出时间',
                  width: 130,
                  render: (_, r) =>
                    dayjs(r.createdAt).format('YYYY-MM-DD HH:mm'),
                },
                {
                  title: '操作',
                  width: 130,
                  render: (_, r) => (
                    <Space size={8}>
                      {r.accepted > 0 && (
                        <a
                          onClick={() =>
                            void downloadWithAuth(
                              `/api/quark/exports/${r.id}/file`,
                              `夸克客户交付表_${r.id}.xlsx`,
                            )
                          }
                        >
                          下载
                        </a>
                      )}
                      {!r.autoConfirm && r.accepted > 0 && (
                        <a
                          style={{ color: token.green8 }}
                          onClick={async () => {
                            await quarkApi.confirmDeliveryExport(r.id);
                            message.success(`批次 #${r.id} 已确认锁键`);
                            await queryClient.invalidateQueries({
                              queryKey: ['quark-delivery-exports'],
                            });
                          }}
                        >
                          锁键
                        </a>
                      )}
                    </Space>
                  ),
                },
              ]}
            />
          </>
        )}
      </Drawer>
    </PageContainer>
  );
};

export default QuarkAccountsPage;
