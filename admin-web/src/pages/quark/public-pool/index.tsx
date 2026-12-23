import {
  DownloadOutlined,
  InboxOutlined,
  ReloadOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { useAccess } from '@umijs/max';
import {
  Alert,
  App,
  Badge,
  Button,
  Card,
  Checkbox,
  Descriptions,
  Drawer,
  Empty,
  Flex,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Typography,
  Upload,
  theme,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import { PlatformLogo } from '@/components';
import { FilterTabs } from '@/components/FilterTabs';
import { quarkApi } from '@/services/manage/quark';
import { downloadWithAuth } from '@/services/manage/transport';
import type {
  QuarkBatchItem,
  QuarkPublicPoolImportResult,
  QuarkPublicPoolItem,
  QuarkPublicPoolRequest,
} from '@/services/manage/types';

const { Text } = Typography;
const { TextArea } = Input;

const PLATFORM_OPTIONS = [
  { label: '全部平台', value: '' },
  { label: '抖音', value: '抖音' },
  { label: '小红书', value: '小红书' },
  { label: 'B站', value: 'B站' },
];

const PAGE_SIZE_OPTIONS = [24, 48, 96];

const REQUEST_STATUS_META: Record<
  string,
  { label: string; color: string }
> = {
  PENDING: { label: '审核中', color: 'gold' },
  APPROVED: { label: '已通过', color: 'success' },
  REJECTED: { label: '已拒绝', color: 'error' },
  CANCELLED: { label: '已撤回', color: 'default' },
};

function requestStatusTag(status?: string) {
  if (!status) return <Text type="secondary">—</Text>;
  const meta = REQUEST_STATUS_META[status] || {
    label: status,
    color: 'default',
  };
  return (
    <Tag color={meta.color} style={{ margin: 0 }}>
      {meta.label}
    </Tag>
  );
}

function poolStatusMeta(item: QuarkPublicPoolItem, isAdmin: boolean) {
  if (item.distributionStatus === 'OFFLINE') {
    return { label: '已下架', color: 'default' };
  }
  if (item.distributionStatus === 'ALLOCATED') {
    if (!isAdmin && item.assignedToMe) {
      return { label: '已分发给本机构', color: 'success' };
    }
    return { label: '已分发', color: isAdmin ? 'success' : 'default' };
  }
  return { label: '可申请', color: 'blue' };
}

function isInvalidData(raw?: string) {
  const v = (raw || '').trim().toLowerCase();
  return ['是', '已失效', '失效', '1', 'true', 'yes', 'y'].includes(v);
}

function levelColor(level?: string) {
  switch ((level || '').trim().toUpperCase()) {
    case 'S':
      return 'gold';
    case 'A':
      return 'blue';
    case 'B':
      return 'green';
    case 'C':
      return 'default';
    case 'D':
      return 'red';
    default:
      return 'default';
  }
}

function formatTime(ms?: number) {
  return ms ? dayjs(ms).format('YYYY-MM-DD HH:mm') : '—';
}

const QuarkPublicPoolPage: React.FC = () => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const isAdmin = Boolean(access.canQuarkInternalAudit);

  const [statusFilter, setStatusFilter] = useState('all');
  const [platform, setPlatform] = useState('');
  const [levelFilter, setLevelFilter] = useState('');
  const [keywordInput, setKeywordInput] = useState('');
  const [keyword, setKeyword] = useState('');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(24);

  const [detailItem, setDetailItem] = useState<QuarkPublicPoolItem | null>(
    null,
  );
  const [requestsDrawerOpen, setRequestsDrawerOpen] = useState(false);
  const [requestStatus, setRequestStatus] = useState('ALL');
  const [busyRequestId, setBusyRequestId] = useState<number | null>(null);
  const [busyItemId, setBusyItemId] = useState<number | null>(null);

  // 管理员导入与批次记录
  const [importOpen, setImportOpen] = useState(false);
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importing, setImporting] = useState(false);
  const [importResult, setImportResult] =
    useState<QuarkPublicPoolImportResult | null>(null);
  const [batchesDrawerOpen, setBatchesDrawerOpen] = useState(false);

  // 供应商申请分发
  const [applyItem, setApplyItem] = useState<QuarkPublicPoolItem | null>(null);
  const [applyNote, setApplyNote] = useState('');
  const [applying, setApplying] = useState(false);

  // 管理员拒绝申请 / 下架账号
  const [rejectRequest, setRejectRequest] =
    useState<QuarkPublicPoolRequest | null>(null);
  const [rejectNote, setRejectNote] = useState('');
  const [rejectOffshelf, setRejectOffshelf] = useState(false);
  const [rejecting, setRejecting] = useState(false);

  const [offshelfItem, setOffshelfItem] =
    useState<QuarkPublicPoolItem | null>(null);
  const [offshelfNote, setOffshelfNote] = useState('');
  const [offshelving, setOffshelving] = useState(false);

  const queryParams = useMemo(
    () => ({
      platform: platform || undefined,
      status: statusFilter === 'all' ? undefined : statusFilter,
      level: levelFilter || undefined,
      keyword: keyword || undefined,
      page,
      limit: pageSize,
    }),
    [platform, statusFilter, levelFilter, keyword, page, pageSize],
  );

  const {
    data,
    isLoading,
    isFetching,
    isError,
    error,
    refetch,
  } = useQuery({
    queryKey: ['quark-public-pool', queryParams],
    queryFn: () => quarkApi.listQuarkPublicPool(queryParams),
    placeholderData: keepPreviousData,
  });

  const items = data?.items ?? [];
  const stats = data?.stats;

  const { data: requests = [], isLoading: requestsLoading } = useQuery({
    queryKey: ['quark-public-pool-requests', isAdmin ? 'admin' : 'mine', requestStatus],
    queryFn: () =>
      isAdmin
        ? quarkApi.listQuarkPublicPoolRequests({
            status: requestStatus === 'ALL' ? undefined : requestStatus,
          })
        : quarkApi.listMyQuarkPublicPoolRequests({
            status: requestStatus === 'ALL' ? undefined : requestStatus,
          }),
    enabled: requestsDrawerOpen,
    placeholderData: keepPreviousData,
  });

  const { data: batches = [], isLoading: batchesLoading } = useQuery({
    queryKey: ['quark-public-pool-batches'],
    queryFn: () => quarkApi.listQuarkPublicPoolBatches(),
    enabled: batchesDrawerOpen && isAdmin,
  });

  const levelOptions = useMemo(() => {
    const set = new Set<string>();
    for (const item of items) {
      const lvl = (item.accountLevel || '').trim();
      if (lvl) set.add(lvl);
    }
    if (levelFilter) set.add(levelFilter);
    return Array.from(set).sort((a, b) => a.localeCompare(b, 'zh-CN'));
  }, [items, levelFilter]);

  const tabItems = useMemo(() => {
    const allCount = stats
      ? isAdmin
        ? stats.available + stats.allocated + stats.offline
        : stats.available + stats.allocated
      : undefined;
    if (isAdmin) {
      return [
        { key: 'all', label: '全部', count: allCount },
        { key: 'AVAILABLE', label: '可申请', count: stats?.available },
        { key: 'ALLOCATED', label: '已分发', count: stats?.allocated },
        { key: 'OFFLINE', label: '已下架', count: stats?.offline },
      ];
    }
    return [
      { key: 'all', label: '全部', count: allCount },
      { key: 'AVAILABLE', label: '可申请', count: stats?.available },
      { key: 'ALLOCATED', label: '已分发', count: stats?.allocated },
    ];
  }, [stats, isAdmin]);

  const hasActiveFilter = Boolean(
    keyword || platform || levelFilter || statusFilter !== 'all',
  );

  const resetFilters = () => {
    setKeywordInput('');
    setKeyword('');
    setPlatform('');
    setLevelFilter('');
    setStatusFilter('all');
    setPage(1);
  };

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['quark-public-pool'] }),
      queryClient.invalidateQueries({
        queryKey: ['quark-public-pool-requests'],
      }),
      queryClient.invalidateQueries({
        queryKey: ['quark-public-pool-batches'],
      }),
    ]);
  };

  const handleExport = () => {
    const qs = new URLSearchParams();
    if (platform) qs.set('platform', platform);
    if (statusFilter !== 'all') qs.set('status', statusFilter);
    if (levelFilter) qs.set('level', levelFilter);
    if (keyword) qs.set('keyword', keyword);
    const suffix = qs.toString() ? `?${qs.toString()}` : '';
    void downloadWithAuth(
      `/api/quark/public-pool.xlsx${suffix}`,
      `公共账号池名单_${dayjs().format('YYYYMMDD')}.xlsx`,
    );
  };

  const openApply = (item: QuarkPublicPoolItem) => {
    setApplyItem(item);
    setApplyNote('');
  };

  const submitApply = async () => {
    if (!applyItem) return;
    setApplying(true);
    try {
      await quarkApi.createQuarkPublicPoolRequest(applyItem.id, {
        requestNote: applyNote.trim(),
      });
      message.success('分发申请已提交，请等待贝壳管理员审核');
      setApplyItem(null);
      await refreshAll();
    } finally {
      setApplying(false);
    }
  };

  const cancelRequest = async (requestId: number) => {
    setBusyRequestId(requestId);
    try {
      await quarkApi.cancelQuarkPublicPoolRequest(requestId);
      message.success('申请已撤回');
      await refreshAll();
    } finally {
      setBusyRequestId(null);
    }
  };

  const handleApproveRequest = async (req: QuarkPublicPoolRequest) => {
    setBusyRequestId(req.id);
    try {
      const res = await quarkApi.approveQuarkPublicPoolRequest(req.id);
      message.success(
        `已允许分发给「${req.applicantOrgName}」：${res.syncAction}`,
      );
      await refreshAll();
    } finally {
      setBusyRequestId(null);
    }
  };

  const openReject = (req: QuarkPublicPoolRequest) => {
    setRejectRequest(req);
    setRejectNote('');
    setRejectOffshelf(false);
  };

  const submitReject = async () => {
    if (!rejectRequest) return;
    const note = rejectNote.trim();
    if (!note) {
      message.warning('拒绝分发必须填写拒绝备注');
      return;
    }
    setRejecting(true);
    try {
      await quarkApi.rejectQuarkPublicPoolRequest(rejectRequest.id, {
        reviewNote: note,
        offshelf: rejectOffshelf,
      });
      message.success(
        rejectOffshelf
          ? '已拒绝申请并下架账号'
          : '已拒绝申请，账号保留在公共账号池',
      );
      setRejectRequest(null);
      await refreshAll();
    } finally {
      setRejecting(false);
    }
  };

  const openOffshelf = (item: QuarkPublicPoolItem) => {
    setOffshelfItem(item);
    setOffshelfNote('');
  };

  const submitOffshelf = async () => {
    if (!offshelfItem) return;
    const note = offshelfNote.trim();
    if (!note) {
      message.warning('下架账号必须填写下架备注');
      return;
    }
    setOffshelving(true);
    try {
      await quarkApi.offshelfQuarkPublicPoolItem(offshelfItem.id, note);
      message.success('账号已下架，供应商将不再看到该账号');
      setOffshelfItem(null);
      await refreshAll();
    } finally {
      setOffshelving(false);
    }
  };

  const handleRestore = async (item: QuarkPublicPoolItem) => {
    setBusyItemId(item.id);
    try {
      await quarkApi.restoreQuarkPublicPoolItem(item.id);
      message.success('账号已恢复上架');
      await refreshAll();
    } finally {
      setBusyItemId(null);
    }
  };

  const closeImportModal = () => {
    if (importing) return;
    setImportOpen(false);
    setImportFile(null);
    setImportResult(null);
  };

  const submitImport = async () => {
    if (!importFile) {
      message.warning('请先选择 .xlsx 或 .csv 文件');
      return;
    }
    setImporting(true);
    try {
      const res = await quarkApi.importQuarkPublicPool(importFile);
      setImportResult(res);
      message.success(
        `导入完成：新增 ${res.created} 条，更新 ${res.updated} 条，排除 ${res.rejected} 条`,
      );
      await refreshAll();
    } finally {
      setImporting(false);
    }
  };

  const renderHomepage = (value?: string) =>
    value ? (
      <Text
        ellipsis={{ tooltip: value }}
        copyable={{ text: value }}
        style={{ maxWidth: 200 }}
      >
        {value}
      </Text>
    ) : (
      <Text type="secondary">—</Text>
    );

  const renderNicknameCell = (item: QuarkPublicPoolItem) => (
    <div style={{ minWidth: 0 }}>
      <Text
        strong
        ellipsis={{ tooltip: item.nickname }}
        style={{ display: 'block' }}
      >
        {item.nickname || '—'}
      </Text>
      <Text
        type="secondary"
        style={{ fontSize: 12 }}
        ellipsis={{ tooltip: item.externalId }}
      >
        ID：{item.externalId || '—'}
      </Text>
    </div>
  );

  const renderPlatform = (value: string) => (
    <Flex align="center" gap={6} style={{ whiteSpace: 'nowrap' }}>
      <PlatformLogo platform={value} size={20} />
      <span>{value || '—'}</span>
    </Flex>
  );

  const adminColumns: ColumnsType<QuarkPublicPoolItem> = [
    {
      title: '平台',
      dataIndex: 'platform',
      width: 100,
      render: renderPlatform,
    },
    {
      title: '账号昵称 / 平台ID',
      width: 180,
      render: (_, r) => renderNicknameCell(r),
    },
    {
      title: '主页链接',
      dataIndex: 'homepage',
      width: 220,
      render: renderHomepage,
    },
    {
      title: '等级',
      dataIndex: 'accountLevel',
      width: 72,
      render: (v: string) =>
        v ? (
          <Tag color={levelColor(v)} style={{ margin: 0 }}>
            {v}
          </Tag>
        ) : (
          <Text type="secondary">—</Text>
        ),
    },
    {
      title: '粉丝 / 作品',
      width: 130,
      render: (_, r) => (
        <div style={{ fontSize: 12, lineHeight: '20px' }}>
          <div>粉丝：{r.followersTotal || '—'}</div>
          <div>作品：{r.worksTotal || '—'}</div>
        </div>
      ),
    },
    {
      title: '备注',
      dataIndex: 'note',
      width: 160,
      render: (v: string) =>
        v ? (
          <Text ellipsis={{ tooltip: v }}>{v}</Text>
        ) : (
          <Text type="secondary">—</Text>
        ),
    },
    {
      title: '状态',
      width: 170,
      render: (_, r) => {
        const meta = poolStatusMeta(r, true);
        return (
          <Space size={4} wrap>
            <Tag color={meta.color} style={{ margin: 0 }}>
              {meta.label}
            </Tag>
            {(r.pendingRequestCount ?? 0) > 0 && (
              <Badge count={r.pendingRequestCount} size="small" />
            )}
          </Space>
        );
      },
    },
    {
      title: '审核 / 下架信息',
      width: 210,
      render: (_, r) => {
        const lines: string[] = [];
        if (r.assignedSupplier) lines.push(`获配机构：${r.assignedSupplier}`);
        if (r.lastReviewNote) lines.push(`审核备注：${r.lastReviewNote}`);
        if (r.offshelfNote) lines.push(`下架备注：${r.offshelfNote}`);
        if (lines.length === 0) return <Text type="secondary">—</Text>;
        return (
          <div style={{ lineHeight: '19px' }}>
            {lines.map((line) => (
              <Text
                key={line}
                type="secondary"
                ellipsis={{ tooltip: line }}
                style={{ display: 'block', fontSize: 12 }}
              >
                {line}
              </Text>
            ))}
          </div>
        );
      },
    },
    {
      title: '操作',
      width: 130,
      fixed: 'right',
      render: (_, r) => (
        <Space size={4}>
          <Button
            type="link"
            size="small"
            style={{ padding: 0 }}
            onClick={() => setDetailItem(r)}
          >
            详情
          </Button>
          {r.distributionStatus === 'AVAILABLE' && (
            <Button
              type="link"
              size="small"
              danger
              style={{ padding: 0 }}
              onClick={() => openOffshelf(r)}
            >
              下架
            </Button>
          )}
          {r.distributionStatus === 'OFFLINE' && (
            <Popconfirm
              title="确认恢复上架？"
              description="恢复后供应商可重新查看并申请该账号。"
              onConfirm={() => handleRestore(r)}
            >
              <Button
                type="link"
                size="small"
                loading={busyItemId === r.id}
                style={{ padding: 0 }}
              >
                恢复上架
              </Button>
            </Popconfirm>
          )}
        </Space>
      ),
    },
  ];

  const supplierColumns: ColumnsType<QuarkPublicPoolItem> = [
    {
      title: '平台',
      dataIndex: 'platform',
      width: 100,
      render: renderPlatform,
    },
    {
      title: '账号昵称 / 平台ID',
      width: 180,
      render: (_, r) => renderNicknameCell(r),
    },
    {
      title: '主页链接',
      dataIndex: 'homepage',
      width: 220,
      render: renderHomepage,
    },
    {
      title: '等级',
      dataIndex: 'accountLevel',
      width: 72,
      render: (v: string) =>
        v ? (
          <Tag color={levelColor(v)} style={{ margin: 0 }}>
            {v}
          </Tag>
        ) : (
          <Text type="secondary">—</Text>
        ),
    },
    {
      title: '粉丝 / 作品',
      width: 130,
      render: (_, r) => (
        <div style={{ fontSize: 12, lineHeight: '20px' }}>
          <div>粉丝：{r.followersTotal || '—'}</div>
          <div>作品：{r.worksTotal || '—'}</div>
        </div>
      ),
    },
    {
      title: '备注',
      dataIndex: 'note',
      width: 160,
      render: (v: string) =>
        v ? (
          <Text ellipsis={{ tooltip: v }}>{v}</Text>
        ) : (
          <Text type="secondary">—</Text>
        ),
    },
    {
      title: '分发状态',
      width: 130,
      render: (_, r) => {
        const meta = poolStatusMeta(r, false);
        return (
          <Tag color={meta.color} style={{ margin: 0 }}>
            {meta.label}
          </Tag>
        );
      },
    },
    {
      title: '我的申请',
      width: 190,
      render: (_, r) => {
        if (!r.myRequestStatus) {
          return <Text type="secondary">未申请</Text>;
        }
        return (
          <div>
            {requestStatusTag(r.myRequestStatus)}
            {r.myRequestStatus === 'REJECTED' && r.myRequestReviewNote && (
              <Text
                type="secondary"
                ellipsis={{ tooltip: r.myRequestReviewNote }}
                style={{ display: 'block', fontSize: 12, marginTop: 4 }}
              >
                拒绝备注：{r.myRequestReviewNote}
              </Text>
            )}
          </div>
        );
      },
    },
    {
      title: '操作',
      width: 130,
      fixed: 'right',
      render: (_, r) => {
        if (r.assignedToMe) {
          return (
            <Text type="success" style={{ fontSize: 12 }}>
              已分发给本机构
            </Text>
          );
        }
        if (r.myRequestStatus === 'PENDING' && r.myRequestId) {
          return (
            <Popconfirm
              title="确认撤回该分发申请？"
              onConfirm={() => cancelRequest(r.myRequestId as number)}
            >
              <Button
                type="link"
                size="small"
                danger
                loading={busyRequestId === r.myRequestId}
                style={{ padding: 0 }}
              >
                撤回申请
              </Button>
            </Popconfirm>
          );
        }
        const invalid = isInvalidData(r.invalidData);
        if (r.distributionStatus === 'AVAILABLE' && !invalid) {
          return (
            <Button
              type="link"
              size="small"
              style={{ padding: 0 }}
              onClick={() => openApply(r)}
            >
              {r.myRequestStatus === 'REJECTED' ? '重新申请' : '申请分发'}
            </Button>
          );
        }
        return (
          <Text type="secondary" style={{ fontSize: 12 }}>
            {invalid ? '账号已失效' : '不可申请'}
          </Text>
        );
      },
    },
  ];

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {!isAdmin && (
        <Alert
          type="info"
          showIcon
          style={{ marginBottom: 14 }}
          title="公共账号池由贝壳管理员统一维护，所有合作供应商均可查看名单并导出。如需获取某个账号，请点击「申请分发」，等待贝壳管理员审核。"
        />
      )}

      {isAdmin && (stats?.pendingRequests ?? 0) > 0 && (
        <Alert
          type="warning"
          showIcon
          style={{ marginBottom: 14 }}
          title={`当前有 ${stats?.pendingRequests} 条供应商分发申请待审核`}
          action={
            <Button
              size="small"
              type="primary"
              onClick={() => {
                setRequestStatus('PENDING');
                setRequestsDrawerOpen(true);
              }}
            >
              去处理
            </Button>
          }
        />
      )}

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
          <FilterTabs
            nowrap
            value={statusFilter}
            items={tabItems}
            onChange={(next) => {
              setStatusFilter(next);
              setPage(1);
            }}
          />
          <Space wrap>
            <Button
              icon={<DownloadOutlined />}
              style={{ height: 36, borderRadius: 9 }}
              onClick={handleExport}
            >
              导出名单
            </Button>
            {isAdmin ? (
              <>
                <Badge
                  count={stats?.pendingRequests ?? 0}
                  size="small"
                  offset={[-4, 4]}
                >
                  <Button
                    style={{ height: 36, borderRadius: 9 }}
                    onClick={() => {
                      setRequestStatus('PENDING');
                      setRequestsDrawerOpen(true);
                    }}
                  >
                    分发申请
                  </Button>
                </Badge>
                <Button
                  style={{ height: 36, borderRadius: 9 }}
                  onClick={() => setBatchesDrawerOpen(true)}
                >
                  导入记录
                </Button>
                <Button
                  style={{ height: 36, borderRadius: 9 }}
                  onClick={() =>
                    void downloadWithAuth(
                      '/api/quark/public-pool/template.xlsx',
                      '公共账号池导入模板.xlsx',
                    )
                  }
                >
                  下载模板
                </Button>
                <Button
                  type="primary"
                  style={{ height: 36, borderRadius: 9 }}
                  onClick={() => {
                    setImportFile(null);
                    setImportResult(null);
                    setImportOpen(true);
                  }}
                >
                  导入公共账号
                </Button>
              </>
            ) : (
              <Button
                style={{ height: 36, borderRadius: 9 }}
                onClick={() => {
                  setRequestStatus('ALL');
                  setRequestsDrawerOpen(true);
                }}
              >
                我的申请
              </Button>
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
              style={{ width: 280, borderRadius: 9 }}
              allowClear
              prefix={<SearchOutlined />}
              placeholder="搜索昵称 / 平台ID / 主页链接 / 备注"
              value={keywordInput}
              onChange={(e) => {
                const v = e.target.value;
                setKeywordInput(v);
                if (!v.trim()) {
                  setKeyword('');
                  setPage(1);
                }
              }}
              onPressEnter={() => {
                setKeyword(keywordInput.trim());
                setPage(1);
              }}
            />
            <Button
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => {
                setKeyword(keywordInput.trim());
                setPage(1);
              }}
            >
              搜索
            </Button>
            <Select
              style={{ width: 125, height: 36 }}
              value={platform}
              onChange={(v) => {
                setPlatform(v);
                setPage(1);
              }}
              options={PLATFORM_OPTIONS}
            />
            <Select
              style={{ width: 125, height: 36 }}
              value={levelFilter}
              onChange={(v) => {
                setLevelFilter(v);
                setPage(1);
              }}
              options={[
                { label: '全部等级', value: '' },
                ...levelOptions.map((lvl) => ({ label: lvl, value: lvl })),
              ]}
            />
            <Button
              icon={<ReloadOutlined />}
              style={{ height: 36, borderRadius: 9 }}
              loading={isFetching}
              onClick={() => void refetch()}
            >
              刷新
            </Button>
            {hasActiveFilter && (
              <Button
                style={{ height: 36, borderRadius: 9 }}
                onClick={resetFilters}
              >
                重置
              </Button>
            )}
          </Space>
          <Text type="secondary" style={{ fontSize: 13 }}>
            共 <b>{(data?.total ?? 0).toLocaleString()}</b> 个公共账号
          </Text>
        </Flex>
      </Card>

      <Card variant="outlined" style={{ borderRadius: 12 }}>
        {isError ? (
          <Alert
            type="error"
            showIcon
            title="公共账号池加载失败"
            description={
              error instanceof Error
                ? error.message
                : '请检查网络或重新登录后重试'
            }
            action={
              <Button size="small" onClick={() => void refetch()}>
                重试
              </Button>
            }
          />
        ) : (
          <Table<QuarkPublicPoolItem>
            rowKey="id"
            size="middle"
            loading={isLoading}
            dataSource={items}
            scroll={{ x: isAdmin ? 1290 : 1120 }}
            columns={isAdmin ? adminColumns : supplierColumns}
            pagination={{
              current: page,
              pageSize,
              total: data?.total ?? 0,
              showSizeChanger: true,
              showQuickJumper: true,
              pageSizeOptions: PAGE_SIZE_OPTIONS,
              showTotal: (t) => `共 ${t.toLocaleString()} 个公共账号`,
              onChange: (nextPage, nextPageSize) => {
                if (nextPageSize !== pageSize) {
                  setPageSize(nextPageSize);
                  setPage(1);
                } else {
                  setPage(nextPage);
                }
              },
            }}
            locale={{
              emptyText: (
                <Empty
                  description={
                    isAdmin
                      ? '暂无公共账号，可点击右上角导入'
                      : '当前筛选条件下暂无公共账号'
                  }
                />
              ),
            }}
          />
        )}
      </Card>

      {/* 账号详情抽屉 */}
      <Drawer
        title={
          detailItem ? `公共账号详情：${detailItem.nickname}` : '公共账号详情'
        }
        size={560}
        open={Boolean(detailItem)}
        onClose={() => setDetailItem(null)}
      >
        {detailItem && (
          <Descriptions bordered size="small" column={1}>
            <Descriptions.Item label="平台">
              {detailItem.platform || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="账号昵称">
              {detailItem.nickname || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="平台账号 ID">
              {detailItem.externalId || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="主页链接">
              {detailItem.homepage || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="账号等级">
              {detailItem.accountLevel || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="粉丝总数">
              {detailItem.followersTotal || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="作品总数">
              {detailItem.worksTotal || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="备注">
              {detailItem.note || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="是否失效数据">
              {detailItem.invalidData || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="跨平台昵称重复">
              {detailItem.crossPlatformDup || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="重复状态">
              {detailItem.duplicateStatus || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="分发状态">
              <Tag
                color={poolStatusMeta(detailItem, isAdmin).color}
                style={{ margin: 0 }}
              >
                {poolStatusMeta(detailItem, isAdmin).label}
              </Tag>
            </Descriptions.Item>
            {isAdmin ? (
              <>
                <Descriptions.Item label="审核状态">
                  {detailItem.auditStatus || '—'}
                </Descriptions.Item>
                <Descriptions.Item label="提交时间">
                  {detailItem.submitTime || '—'}
                </Descriptions.Item>
                <Descriptions.Item label="上传状态">
                  {detailItem.uploadStatus || '—'}
                </Descriptions.Item>
                <Descriptions.Item label="机审不通过原因">
                  {detailItem.machineRejectReason || '—'}
                </Descriptions.Item>
                <Descriptions.Item label="获配机构">
                  {detailItem.assignedSupplier || '—'}
                </Descriptions.Item>
                <Descriptions.Item label="获配时间">
                  {formatTime(detailItem.assignedAt)}
                </Descriptions.Item>
                <Descriptions.Item label="最近审核备注">
                  {detailItem.lastReviewNote || '—'}
                </Descriptions.Item>
                <Descriptions.Item label="下架备注">
                  {detailItem.offshelfNote || '—'}
                </Descriptions.Item>
                <Descriptions.Item label="下架时间">
                  {formatTime(detailItem.offshelfAt)}
                </Descriptions.Item>
              </>
            ) : (
              <>
                <Descriptions.Item label="提交时间">
                  {detailItem.submitTime || '—'}
                </Descriptions.Item>
                <Descriptions.Item label="我的申请状态">
                  {requestStatusTag(detailItem.myRequestStatus)}
                </Descriptions.Item>
                <Descriptions.Item label="我的申请审核备注">
                  {detailItem.myRequestReviewNote || '—'}
                </Descriptions.Item>
              </>
            )}
            <Descriptions.Item label="更新时间">
              {formatTime(detailItem.updatedAt)}
            </Descriptions.Item>
          </Descriptions>
        )}
      </Drawer>

      {/* 分发申请抽屉：管理员审核 / 供应商查看我的申请 */}
      <Drawer
        title={isAdmin ? '公共账号池分发申请' : '我的分发申请'}
        size={860}
        open={requestsDrawerOpen}
        onClose={() => setRequestsDrawerOpen(false)}
      >
        <Flex vertical gap={12}>
          <FilterTabs
            value={requestStatus}
            items={[
              { key: 'ALL', label: '全部' },
              { key: 'PENDING', label: '待审核' },
              { key: 'APPROVED', label: '已通过' },
              { key: 'REJECTED', label: '已拒绝' },
              { key: 'CANCELLED', label: '已撤回' },
            ]}
            onChange={setRequestStatus}
          />
          <Table<QuarkPublicPoolRequest>
            rowKey="id"
            size="small"
            loading={requestsLoading}
            dataSource={requests}
            scroll={{ x: 760 }}
            pagination={{ pageSize: 10, showSizeChanger: false }}
            locale={{
              emptyText: <Empty description="暂无分发申请记录" />,
            }}
            columns={[
              {
                title: '申请账号',
                width: 210,
                render: (_, r) => (
                  <div>
                    <Text strong ellipsis={{ tooltip: r.nickname }}>
                      {r.nickname || '—'}
                    </Text>
                    <Text
                      type="secondary"
                      style={{ display: 'block', fontSize: 12 }}
                    >
                      {r.platform || '—'} · {r.externalId || '无平台ID'}
                    </Text>
                  </div>
                ),
              },
              {
                title: '申请机构 / 申请人',
                width: 150,
                render: (_, r) => (
                  <div>
                    <Text>{r.applicantOrgName || '—'}</Text>
                    <Text
                      type="secondary"
                      style={{ display: 'block', fontSize: 12 }}
                    >
                      {r.applicantUserName || '—'}
                    </Text>
                  </div>
                ),
              },
              {
                title: '申请说明',
                dataIndex: 'requestNote',
                width: 170,
                render: (v: string) =>
                  v ? (
                    <Text ellipsis={{ tooltip: v }}>{v}</Text>
                  ) : (
                    <Text type="secondary">—</Text>
                  ),
              },
              {
                title: '状态',
                width: 84,
                render: (_, r) => requestStatusTag(r.status),
              },
              {
                title: '审核 / 拒绝备注',
                dataIndex: 'reviewNote',
                width: 180,
                render: (v: string) =>
                  v ? (
                    <Text ellipsis={{ tooltip: v }}>{v}</Text>
                  ) : (
                    <Text type="secondary">—</Text>
                  ),
              },
              {
                title: '申请时间',
                width: 100,
                render: (_, r) => (
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    {dayjs(r.createdAt).format('MM-DD HH:mm')}
                  </Text>
                ),
              },
              {
                title: '操作',
                width: 150,
                fixed: 'right',
                render: (_, r) => {
                  if (r.status !== 'PENDING') {
                    return <Text type="secondary">—</Text>;
                  }
                  if (isAdmin) {
                    return (
                      <Space size={4}>
                        <Popconfirm
                          title={`确认允许分发给「${r.applicantOrgName}」？`}
                          description="通过后自动同步到账号提报板块；若账号已存在则修改归属机构。"
                          onConfirm={() => handleApproveRequest(r)}
                        >
                          <Button
                            type="link"
                            size="small"
                            style={{ padding: 0 }}
                            loading={busyRequestId === r.id}
                          >
                            允许分发
                          </Button>
                        </Popconfirm>
                        <Button
                          type="link"
                          size="small"
                          danger
                          style={{ padding: 0 }}
                          onClick={() => openReject(r)}
                        >
                          拒绝分发
                        </Button>
                      </Space>
                    );
                  }
                  return (
                    <Popconfirm
                      title="确认撤回该分发申请？"
                      onConfirm={() => cancelRequest(r.id)}
                    >
                      <Button
                        type="link"
                        size="small"
                        danger
                        loading={busyRequestId === r.id}
                        style={{ padding: 0 }}
                      >
                        撤回申请
                      </Button>
                    </Popconfirm>
                  );
                },
              },
            ]}
          />
        </Flex>
      </Drawer>

      {/* 导入结果 / 上传弹窗 */}
      <Modal
        centered
        destroyOnHidden
        title="导入公共账号池"
        width={640}
        open={importOpen}
        onCancel={closeImportModal}
        footer={
          importResult
            ? [
                <Button key="close" type="primary" onClick={closeImportModal}>
                  关闭
                </Button>,
              ]
            : [
                <Button
                  key="cancel"
                  onClick={closeImportModal}
                  disabled={importing}
                >
                  取消
                </Button>,
                <Button
                  key="submit"
                  type="primary"
                  loading={importing}
                  disabled={!importFile}
                  onClick={() => void submitImport()}
                >
                  开始导入
                </Button>,
              ]
        }
      >
        <Flex vertical gap={12}>
          <Alert
            type="info"
            showIcon
            title="导入时自动排除已存在于【夸克授权库】的账号。"
            description="池内重复账号按「平台 + 主页链接」更新已有记录；排除账号原因会严格展示为「该账号已经存在于【夸克授权库】」。"
          />
          {importResult ? (
            <Alert
              type={importResult.rejected > 0 ? 'warning' : 'success'}
              showIcon
              title={`导入完成：共 ${importResult.total} 条，新增 ${importResult.created} 条，更新 ${importResult.updated} 条，排除 ${importResult.rejected} 条`}
              description={
                importResult.exceptions.length > 0 ? (
                  <div
                    style={{
                      maxHeight: 220,
                      overflowY: 'auto',
                      fontSize: 12,
                    }}
                  >
                    {importResult.exceptions.map((ex) => (
                      <div key={`${ex.sheet}-${ex.rowNo}-${ex.reason}`}>
                        第 {ex.rowNo} 行
                        {ex.platform ? `（${ex.platform}）` : ''}：{ex.reason}
                        {ex.homepage ? ` · ${ex.homepage}` : ''}
                      </div>
                    ))}
                  </div>
                ) : undefined
              }
              action={
                importResult.rejected > 0 && importResult.batchId ? (
                  <Button
                    size="small"
                    danger
                    onClick={() =>
                      void downloadWithAuth(
                        `/api/quark/batches/${importResult.batchId}/exceptions.xlsx`,
                        `公共账号池导入异常_${importResult.batchId}.xlsx`,
                      )
                    }
                  >
                    下载异常明细
                  </Button>
                ) : undefined
              }
            />
          ) : (
            <Upload.Dragger
              accept=".xlsx,.csv"
              maxCount={1}
              beforeUpload={() => false}
              onChange={(info) => {
                const next = info.fileList[0]?.originFileObj;
                setImportFile(next ?? null);
              }}
              onRemove={() => setImportFile(null)}
            >
              <p className="ant-upload-drag-icon">
                <InboxOutlined />
              </p>
              <p className="ant-upload-text">点击或拖拽 .xlsx / .csv 文件</p>
              <p className="ant-upload-hint">
                请使用公共账号池标准导入模板（16 列）
              </p>
            </Upload.Dragger>
          )}
        </Flex>
      </Modal>

      {/* 供应商申请分发弹窗 */}
      <Modal
        centered
        destroyOnHidden
        title={`申请分发：${applyItem?.nickname || ''}`}
        open={Boolean(applyItem)}
        confirmLoading={applying}
        okText="提交申请"
        onCancel={() => {
          if (!applying) setApplyItem(null);
        }}
        onOk={() => void submitApply()}
      >
        <Flex vertical gap={12}>
          <Descriptions bordered size="small" column={1}>
            <Descriptions.Item label="平台 / 昵称">
              {applyItem?.platform || '—'} · {applyItem?.nickname || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="账号等级">
              {applyItem?.accountLevel || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="粉丝 / 作品">
              {applyItem?.followersTotal || '—'} /{' '}
              {applyItem?.worksTotal || '—'}
            </Descriptions.Item>
          </Descriptions>
          <div>
            <div style={{ marginBottom: 4, fontSize: 13 }}>
              申请说明（选填）
            </div>
            <TextArea
              rows={3}
              maxLength={500}
              showCount
              value={applyNote}
              onChange={(e) => setApplyNote(e.target.value)}
              placeholder="可补充建联计划或申请说明"
            />
          </div>
        </Flex>
      </Modal>

      {/* 管理员拒绝分发弹窗 */}
      <Modal
        centered
        destroyOnHidden
        title={`拒绝分发申请：${rejectRequest?.nickname || ''}`}
        open={Boolean(rejectRequest)}
        confirmLoading={rejecting}
        okText="确认拒绝"
        okButtonProps={{ danger: true }}
        onCancel={() => {
          if (!rejecting) setRejectRequest(null);
        }}
        onOk={() => void submitReject()}
      >
        <Flex vertical gap={12}>
          <Text type="secondary">
            申请机构：{rejectRequest?.applicantOrgName || '—'}；申请说明：
            {rejectRequest?.requestNote || '无'}
          </Text>
          <div>
            <div style={{ marginBottom: 4, fontSize: 13 }}>
              拒绝备注（必填，供应商可见）
            </div>
            <TextArea
              rows={4}
              maxLength={500}
              showCount
              value={rejectNote}
              onChange={(e) => setRejectNote(e.target.value)}
              placeholder="请填写拒绝原因或限制条件"
            />
          </div>
          <Checkbox
            checked={rejectOffshelf}
            onChange={(e) => setRejectOffshelf(e.target.checked)}
          >
            拒绝的同时下架该账号（下架后供应商不可见，其他待审申请也会关闭）
          </Checkbox>
        </Flex>
      </Modal>

      {/* 管理员单独下架账号弹窗 */}
      <Modal
        centered
        destroyOnHidden
        title={`下架账号：${offshelfItem?.nickname || ''}`}
        open={Boolean(offshelfItem)}
        confirmLoading={offshelving}
        okText="确认下架"
        okButtonProps={{ danger: true }}
        onCancel={() => {
          if (!offshelving) setOffshelfItem(null);
        }}
        onOk={() => void submitOffshelf()}
      >
        <Flex vertical gap={12}>
          <Alert
            type="warning"
            showIcon
            title="下架后供应商将不再看到该账号，且无法继续申请。"
            description="已有待审核申请会同步关闭并记录备注；管理员后续可随时恢复上架。"
          />
          <div>
            <div style={{ marginBottom: 4, fontSize: 13 }}>
              下架备注（必填，仅内部留档）
            </div>
            <TextArea
              rows={4}
              maxLength={500}
              showCount
              value={offshelfNote}
              onChange={(e) => setOffshelfNote(e.target.value)}
              placeholder="请填写下架原因"
            />
          </div>
        </Flex>
      </Modal>

      {/* 管理员导入批次抽屉 */}
      <Drawer
        title="公共账号池导入记录"
        size={760}
        open={batchesDrawerOpen}
        onClose={() => setBatchesDrawerOpen(false)}
      >
        <Table<QuarkBatchItem>
          rowKey="id"
          size="small"
          loading={batchesLoading}
          dataSource={batches}
          pagination={{ pageSize: 10, showSizeChanger: false }}
          locale={{ emptyText: <Empty description="暂无导入记录" /> }}
          columns={[
            {
              title: '批次',
              width: 70,
              render: (_, r) => <Text strong>#{r.id}</Text>,
            },
            {
              title: '文件名 / 操作人 / 时间',
              render: (_, r) => (
                <div>
                  <Text
                    strong
                    ellipsis={{ tooltip: r.filename }}
                    style={{ display: 'block', maxWidth: 320 }}
                  >
                    {r.filename}
                  </Text>
                  <div
                    style={{ fontSize: 12, color: token.colorTextSecondary }}
                  >
                    {r.operatorName || '—'} ·{' '}
                    {dayjs(r.createdAt).format('YYYY-MM-DD HH:mm')}
                  </div>
                </div>
              ),
            },
            {
              title: '总数',
              dataIndex: 'total',
              width: 64,
            },
            {
              title: '新增 / 更新 / 排除',
              width: 150,
              render: (_, r) => (
                <Space size={4}>
                  <Tag color="success" style={{ margin: 0 }}>
                    {r.createdCount}
                  </Tag>
                  <Tag color="blue" style={{ margin: 0 }}>
                    {r.matched}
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
              width: 96,
              render: (_, r) =>
                r.rejected > 0 ? (
                  <Button
                    type="link"
                    size="small"
                    danger
                    style={{ padding: 0 }}
                    onClick={() =>
                      void downloadWithAuth(
                        `/api/quark/batches/${r.id}/exceptions.xlsx`,
                        `公共账号池导入异常_${r.id}.xlsx`,
                      )
                    }
                  >
                    异常明细
                  </Button>
                ) : (
                  <Text type="secondary">全部入库</Text>
                ),
            },
          ]}
        />
      </Drawer>
    </PageContainer>
  );
};

export default QuarkPublicPoolPage;
