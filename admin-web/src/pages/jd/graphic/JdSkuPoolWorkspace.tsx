import {
  AppstoreOutlined,
  BookOutlined,
  CopyOutlined,
  DeleteOutlined,
  DownOutlined,
  EditOutlined,
  LinkOutlined,
  PlusOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  SearchOutlined,
  UnorderedListOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { history, useAccess, useSearchParams } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  DatePicker,
  Descriptions,
  Drawer,
  Dropdown,
  Empty,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Row,
  Segmented,
  Select,
  Space,
  Spin,
  Steps,
  Table,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { FilterTabs } from '@/components/FilterTabs';
import { jdApi } from '@/services/manage/jd';
import type {
  JdCollectJobStatus,
  JdFilterJobStatus,
  JdSkuPoolItem,
} from '@/services/manage/types';
import { partitionCollectedImages } from './JdGraphicSplitView';
import { JdManualSalvagePoolView } from './JdManualSalvagePoolView';
import { JdProductionPoolView } from './JdProductionPoolView';
import {
  buildJdThumbImageUrl,
  JdThumb,
  preloadJdSkuImages,
} from './JdSafeImage';
import { JdSkuImportModal, type JdSkuImportReceipt } from './JdSkuImportModal';
import { JdVisualAssetLibraryView } from './JdVisualAssetLibraryDrawer';

const { Text } = Typography;
const { RangePicker } = DatePicker;

type SkuTrackKey = 'all' | 'pending_collect' | 'collected' | 'manual_salvage';

type SoftTone = 'neutral' | 'red' | 'green' | 'gold' | 'blue' | 'orange';

function softToneStyle(
  tone: SoftTone,
  token: ReturnType<typeof theme.useToken>['token'],
) {
  if (tone === 'neutral') {
    return {
      background: token.colorFillTertiary,
      color: token.colorTextSecondary,
      borderColor: token.colorBorder,
      margin: 0,
    };
  }
  return {
    background: token[`${tone}1`],
    color: token[`${tone}9`],
    borderColor: token[`${tone}3`],
    margin: 0,
  };
}

export function getCollectFlow(sku: JdSkuPoolItem): {
  label: string;
  tone: SoftTone;
} {
  if (
    (sku.collectStatus === 'success' || sku.collectStatus === 'manual') &&
    sku.imageFilter?.status === 'manual_salvage'
  ) {
    return { label: '无匹配 待回捞', tone: 'orange' };
  }
  if (sku.collectStatus === 'success') {
    const filterStatus = (sku.imageFilter?.status || '').trim().toLowerCase();
    if (filterStatus === 'ai_filtered' || filterStatus === 'manual_verified') {
      return { label: '已筛选', tone: 'green' };
    }
    return { label: '已采集', tone: 'orange' };
  }
  if (sku.collectStatus === 'manual') {
    return { label: '人工 已建档', tone: 'blue' };
  }
  if (sku.collectStatus === 'failed') {
    return { label: '超10次 已放弃', tone: 'red' };
  }
  if ((sku.collectAttempts ?? 0) > 0) {
    return { label: `待采 (${sku.collectAttempts}/10)`, tone: 'gold' };
  }
  return { label: '商详 待采集', tone: 'gold' };
}

export const JdSkuPoolWorkspace: React.FC = () => {
  const { token } = theme.useToken();
  const { message, modal } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();

  const [searchParams, setSearchParams] = useSearchParams();
  const searchParamsRef = useRef(searchParams);
  searchParamsRef.current = searchParams;

  const tabParam = searchParams.get('tab');
  const workspaceMode:
    | 'task_pool'
    | 'production_pool'
    | 'salvage_pool'
    | 'visual_assets' =
    tabParam === 'production'
      ? 'production_pool'
      : tabParam === 'salvage'
        ? 'salvage_pool'
        : tabParam === 'assets'
          ? 'visual_assets'
          : 'task_pool';
  const initialIsTaskPool = workspaceMode === 'task_pool';

  const [viewMode, setViewMode] = useState<'table' | 'card'>(() =>
    initialIsTaskPool && searchParams.get('view') === 'card' ? 'card' : 'table',
  );
  const [track, setTrack] = useState<SkuTrackKey>(() => {
    if (!initialIsTaskPool) return 'all';
    const raw = searchParams.get('track');
    return raw === 'pending_collect' ||
      raw === 'collected' ||
      raw === 'manual_salvage'
      ? raw
      : 'all';
  });
  const [dateRange, setDateRange] = useState<[string, string]>(() => {
    if (!initialIsTaskPool) return ['', ''];
    const sd = searchParams.get('startDate') || '';
    const ed = searchParams.get('endDate') || '';
    return sd && ed ? [sd, ed] : sd ? [sd, sd] : ['', ''];
  });
  const [catL1Filter, setCatL1Filter] = useState<string>(() =>
    initialIsTaskPool ? searchParams.get('catL1') || 'ALL' : 'ALL',
  );
  const [catL2Filter, setCatL2Filter] = useState<string>(() =>
    initialIsTaskPool ? searchParams.get('catL2') || 'ALL' : 'ALL',
  );
  const [catL3Filter, setCatL3Filter] = useState<string>(() =>
    initialIsTaskPool ? searchParams.get('catL3') || 'ALL' : 'ALL',
  );
  const [maxCountFilter, setMaxCountFilter] = useState<number>(() => {
    if (!initialIsTaskPool) return 0;
    const n = Number(searchParams.get('maxCount') || '0');
    return Number.isFinite(n) && n > 0 ? n : 0;
  });
  const [keywordInput, setKeywordInput] = useState<string>(() =>
    initialIsTaskPool ? searchParams.get('keyword') || '' : '',
  );
  const [appliedKeyword, setAppliedKeyword] = useState<string>(() =>
    initialIsTaskPool ? searchParams.get('keyword') || '' : '',
  );
  const [currentPage, setCurrentPage] = useState<number>(() => {
    if (!initialIsTaskPool) return 1;
    const p = Number(searchParams.get('page') || '1');
    return Number.isFinite(p) && p > 1 ? Math.floor(p) : 1;
  });
  const [pageSize, setPageSize] = useState<number>(() => {
    if (!initialIsTaskPool) return 24;
    const ps = Number(searchParams.get('pageSize') || '24');
    return ps === 48 || ps === 96 ? ps : 24;
  });
  const [selectedRowKeys, setSelectedRowKeys] = useState<React.Key[]>([]);

  useEffect(() => {
    if (workspaceMode !== 'task_pool') return;
    const next = new URLSearchParams();
    if (track !== 'all') next.set('track', track);
    if (viewMode !== 'table') next.set('view', viewMode);
    if (dateRange[0]) next.set('startDate', dateRange[0]);
    if (dateRange[1]) next.set('endDate', dateRange[1]);
    if (catL1Filter !== 'ALL') next.set('catL1', catL1Filter);
    if (catL2Filter !== 'ALL') next.set('catL2', catL2Filter);
    if (catL3Filter !== 'ALL') next.set('catL3', catL3Filter);
    if (maxCountFilter > 0) next.set('maxCount', String(maxCountFilter));
    if (appliedKeyword) next.set('keyword', appliedKeyword);
    if (currentPage > 1) next.set('page', String(currentPage));
    if (pageSize !== 24) next.set('pageSize', String(pageSize));
    if (next.toString() !== searchParamsRef.current.toString()) {
      setSearchParams(next, { replace: true });
    }
  }, [
    workspaceMode,
    track,
    viewMode,
    dateRange,
    catL1Filter,
    catL2Filter,
    catL3Filter,
    maxCountFilter,
    appliedKeyword,
    currentPage,
    pageSize,
    setSearchParams,
  ]);

  // 导入、万邦、编辑 SKU 与 SOP 弹窗状态
  const [importOpen, setImportOpen] = useState(false);
  const [importDefaultDate, setImportDefaultDate] = useState<string>('');
  const [importReceipt, setImportReceipt] = useState<JdSkuImportReceipt | null>(
    null,
  );
  const [sopDrawerOpen, setSopDrawerOpen] = useState(false);
  const [skuModalOpen, setSkuModalOpen] = useState(false);
  const [editingSku, setEditingSku] = useState<JdSkuPoolItem | null>(null);
  const [savingSku, setSavingSku] = useState(false);
  const [skuForm] = Form.useForm();

  // 单条采集 & 服务端后台批量采集状态
  const [collectingId, setCollectingId] = useState<number>(0);
  const prevJobDoneRef = useRef<number>(0);
  const prevJobRunningRef = useRef<boolean>(false);
  const prevFilterDoneRef = useRef<number>(0);
  const prevFilterRunningRef = useRef<boolean>(false);

  const trackParams = useMemo(() => {
    switch (track) {
      case 'pending_collect':
        return { progress: 'pending_collect' };
      case 'collected':
        return { progress: 'collected' };
      case 'manual_salvage':
        return { progress: 'manual_salvage' };
      default:
        return {};
    }
  }, [track]);

  const queryParams = useMemo(
    () => ({
      ...trackParams,
      startDate: dateRange[0] || undefined,
      endDate: dateRange[1] || undefined,
      catL1: catL1Filter !== 'ALL' ? catL1Filter : undefined,
      catL2: catL2Filter !== 'ALL' ? catL2Filter : undefined,
      catL3: catL3Filter !== 'ALL' ? catL3Filter : undefined,
      maxCount: maxCountFilter > 0 ? maxCountFilter : undefined,
      keyword: appliedKeyword || undefined,
    }),
    [
      trackParams,
      dateRange,
      catL1Filter,
      catL2Filter,
      catL3Filter,
      maxCountFilter,
      appliedKeyword,
    ],
  );

  const {
    data: poolData,
    isLoading,
    refetch,
  } = useQuery({
    queryKey: ['jd-graphic-skus', queryParams],
    queryFn: () => jdApi.listJdSkus(queryParams),
    placeholderData: keepPreviousData,
  });

  const { data: collectJob, refetch: refetchCollectJob } =
    useQuery<JdCollectJobStatus>({
      queryKey: ['jd-graphic-collect-job'],
      queryFn: () => jdApi.getJdCollectJob(),
      refetchInterval: (q) => (q.state.data?.running ? 2000 : false),
    });

  const { data: filterJob, refetch: refetchFilterJob } =
    useQuery<JdFilterJobStatus>({
      queryKey: ['jd-graphic-filter-job'],
      queryFn: () => jdApi.getJdFilterJob(),
      refetchInterval: (q) => (q.state.data?.running ? 2000 : false),
    });

  useEffect(() => {
    if (!filterJob) return;
    const doneChanged = filterJob.done !== prevFilterDoneRef.current;
    const justFinished = prevFilterRunningRef.current && !filterJob.running;
    if ((filterJob.running && doneChanged) || justFinished) {
      void refetch();
    }
    prevFilterDoneRef.current = filterJob.done;
    prevFilterRunningRef.current = filterJob.running;
  }, [filterJob, refetch]);

  useEffect(() => {
    if (!collectJob) return;
    const doneChanged = collectJob.done !== prevJobDoneRef.current;
    const justFinished = prevJobRunningRef.current && !collectJob.running;
    if ((collectJob.running && doneChanged) || justFinished) {
      void refetch();
    }
    prevJobDoneRef.current = collectJob.done;
    prevJobRunningRef.current = collectJob.running;
  }, [collectJob, refetch]);

  const skus = poolData?.items || [];
  const summary = poolData?.summary;
  const schedule = poolData?.schedule;
  const dateRangePresets = useMemo(() => {
    const presets: Array<{
      label: string;
      value: [dayjs.Dayjs, dayjs.Dayjs];
    }> = [
      { label: '今日', value: [dayjs(), dayjs()] },
      { label: '近 3 天', value: [dayjs().subtract(2, 'day'), dayjs()] },
      { label: '近 7 天', value: [dayjs().subtract(6, 'day'), dayjs()] },
      { label: '近 30 天', value: [dayjs().subtract(29, 'day'), dayjs()] },
    ];
    for (const node of schedule?.nodes || []) {
      presets.push({
        label: `${node.label} (${dayjs(node.startDate).format('MM.DD')}-${dayjs(node.endDate).format('MM.DD')})`,
        value: [dayjs(node.startDate), dayjs(node.endDate)],
      });
    }
    return presets;
  }, [schedule?.nodes]);

  const catL1Options = poolData?.categories?.catL1 || [];
  const catL2Options = poolData?.categories?.catL2 || [];
  const catL3Options = poolData?.categories?.catL3 || [];
  const catL1Counts = poolData?.categoryCounts?.catL1 || {};
  const catL2Counts = poolData?.categoryCounts?.catL2 || {};
  const catL3Counts = poolData?.categoryCounts?.catL3 || {};
  const maxCountCounts = poolData?.categoryCounts?.maxCount || {};

  const buildCountedCategoryOptions = (
    allLabel: string,
    names: string[],
    counts: Record<string, number>,
  ) => [
    { label: allLabel, value: 'ALL' },
    ...names.map((c) => {
      const cnt = counts[c];
      return {
        label: cnt !== undefined ? `${c} (${cnt})` : c,
        value: c,
        rawName: c,
        count: cnt,
      };
    }),
  ];

  const renderCountedCategoryOption = (ori: {
    data: { label?: React.ReactNode; rawName?: string; count?: number };
  }) => {
    if (ori.data.count === undefined) {
      return ori.data.label;
    }
    return (
      <Flex justify="space-between" align="center" gap={8}>
        <span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>
          {ori.data.rawName}
        </span>
        <Text
          type="secondary"
          style={{
            fontSize: 12,
            flexShrink: 0,
            fontVariantNumeric: 'tabular-nums',
          }}
        >
          {ori.data.count}
        </Text>
      </Flex>
    );
  };

  const hasFilter =
    track !== 'all' ||
    Boolean(dateRange[0] || dateRange[1]) ||
    catL1Filter !== 'ALL' ||
    catL2Filter !== 'ALL' ||
    catL3Filter !== 'ALL' ||
    maxCountFilter > 0 ||
    Boolean(appliedKeyword);

  const resetFilters = () => {
    setTrack('all');
    setDateRange(['', '']);
    setCatL1Filter('ALL');
    setCatL2Filter('ALL');
    setCatL3Filter('ALL');
    setMaxCountFilter(0);
    setKeywordInput('');
    setAppliedKeyword('');
    setCurrentPage(1);
  };

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-skus'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-summary', 'graphic'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-items', 'graphic'] }),
      queryClient.invalidateQueries({
        queryKey: ['bizDashboard', 'jd_graphic'],
      }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
      refetch(),
    ]);
  };

  const copyText = async (val: string, label: string) => {
    try {
      await navigator.clipboard.writeText(val);
      message.success(`已复制${label}：${val}`);
    } catch {
      message.info(`${label}：${val}`);
    }
  };

  const handleCollectSingle = async (
    sku: JdSkuPoolItem,
    forceRefresh = false,
  ) => {
    setCollectingId(sku.id);
    try {
      await jdApi.collectJdSku(sku.id, forceRefresh);
      message.success(`SKU ${sku.skuId} 商详采集完成`);
      await refreshAll();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '商详采集失败');
    } finally {
      setCollectingId(0);
    }
  };

  const handleImported = async (receipt: JdSkuImportReceipt) => {
    setImportReceipt(receipt);
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-skus'] }),
      refetchCollectJob(),
      refetchFilterJob(),
    ]);
    if (receipt.created + receipt.updated > 0) {
      message.success('导入成功，系统已在后台自动排队采集商详并智能筛图');
    }
  };

  const openSkuModal = (sku?: JdSkuPoolItem | null) => {
    setEditingSku(sku || null);
    if (sku) {
      skuForm.setFieldsValue({
        skuId: sku.skuId,
        skuName: sku.skuName,
        assignDate: sku.assignDate
          ? dayjs(sku.assignDate, 'YYYY-MM-DD')
          : dayjs(),
        catL1: sku.catL1,
        catL2: sku.catL2,
        catL3: sku.catL3,
        maxCount: sku.maxCount,
        price: sku.price,
        brand: sku.brand,
        productUrl: sku.productUrl,
      });
    } else {
      skuForm.resetFields();
      skuForm.setFieldsValue({
        maxCount: 5,
        assignDate: dateRange[0] ? dayjs(dateRange[0], 'YYYY-MM-DD') : dayjs(),
      });
    }
    setSkuModalOpen(true);
  };

  const handleSaveSkuModal = async () => {
    const values = await skuForm.validateFields();
    setSavingSku(true);
    try {
      const assignDateStr = values.assignDate
        ? dayjs(values.assignDate).format('YYYY-MM-DD')
        : dateRange[0] || dayjs().format('YYYY-MM-DD');
      await jdApi.saveJdSku({
        id: editingSku?.id,
        ...values,
        assignDate: assignDateStr,
        maxCount: Math.min(5, Math.max(1, Number(values.maxCount || 5))),
      });
      message.success(
        editingSku ? 'SKU 商品信息已更新' : '已新增 SKU 至采集池',
      );
      setSkuModalOpen(false);
      await refreshAll();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '保存 SKU 失败');
    } finally {
      setSavingSku(false);
    }
  };

  const goToDetail = (skuId: number, item?: JdSkuPoolItem) => {
    const targetItem = item || skus.find((it) => it.id === skuId);
    if (targetItem) {
      preloadJdSkuImages(targetItem, { includeFull: true, priority: 'high' });
    }
    const qs = new URLSearchParams({ id: String(skuId) });
    if (targetItem?.imageFilter?.status === 'manual_salvage') {
      qs.set('from', 'salvage');
      if (dateRange[0]) qs.set('startDate', dateRange[0]);
      if (dateRange[1]) qs.set('endDate', dateRange[1]);
      if (catL1Filter !== 'ALL') qs.set('catL1', catL1Filter);
      if (catL2Filter !== 'ALL') qs.set('catL2', catL2Filter);
      if (catL3Filter !== 'ALL') qs.set('catL3', catL3Filter);
      if (appliedKeyword) qs.set('keyword', appliedKeyword);
    } else if (dateRange[0]) {
      qs.set('assignDate', dateRange[0]);
    }
    history.push(`/jd/graphic/detail?${qs.toString()}`);
  };

  const switchWorkspaceMode = (
    nextMode:
      | 'task_pool'
      | 'production_pool'
      | 'salvage_pool'
      | 'visual_assets',
  ) => {
    const next = new URLSearchParams();
    if (nextMode === 'production_pool') {
      next.set('tab', 'production');
    } else if (nextMode === 'salvage_pool') {
      next.set('tab', 'salvage');
    } else if (nextMode === 'visual_assets') {
      next.set('tab', 'assets');
    }
    setSearchParams(next, { replace: true });
  };

  const trackItems: Array<{
    key: SkuTrackKey;
    label: string;
    count?: number;
  }> = [
    { key: 'all', label: '全部 SKU', count: summary?.totalSkus },
    {
      key: 'pending_collect',
      label: '待采商详',
      count: summary?.pendingCollectSkus,
    },
    { key: 'collected', label: '已采就绪', count: summary?.collectedSkus },
    {
      key: 'manual_salvage',
      label: '待人工回捞',
      count: summary?.manualSalvageSkus,
    },
  ];

  const pagedCardSkus = useMemo(() => {
    const start = (currentPage - 1) * pageSize;
    return skus.slice(start, start + pageSize);
  }, [skus, currentPage, pageSize]);

  useEffect(() => {
    if (workspaceMode !== 'task_pool' || pagedCardSkus.length === 0) return;
    const scheduleIdle =
      typeof window !== 'undefined' &&
      typeof window.requestIdleCallback === 'function'
        ? (cb: () => void) => window.requestIdleCallback(cb, { timeout: 600 })
        : (cb: () => void) => window.setTimeout(cb, 150);
    const cancelIdle =
      typeof window !== 'undefined' &&
      typeof window.cancelIdleCallback === 'function'
        ? (id: number) => window.cancelIdleCallback(id)
        : (id: number) => window.clearTimeout(id);
    const id = scheduleIdle(() => {
      for (const item of pagedCardSkus.slice(0, 12)) {
        if (
          item.collectStatus === 'success' ||
          item.collectStatus === 'manual'
        ) {
          preloadJdSkuImages(item, { priority: 'low' });
        }
      }
    });
    return () => cancelIdle(id);
  }, [workspaceMode, pagedCardSkus]);

  return (
    <div style={{ padding: '4px 0 24px' }}>
      <Flex vertical gap={12}>
        {/* 顶层三池切换条：任务池 ↔ 制作池 ↔ 人工回捞池 */}
        <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
          <Space wrap size={12}>
            <Segmented
              value={workspaceMode}
              onChange={(v) =>
                switchWorkspaceMode(
                  v as
                    | 'task_pool'
                    | 'production_pool'
                    | 'salvage_pool'
                    | 'visual_assets',
                )
              }
              options={[
                { label: '任务池', value: 'task_pool' },
                { label: '制作池', value: 'production_pool' },
                {
                  label:
                    (summary?.manualSalvageSkus ?? 0) > 0
                      ? `人工回捞池 (${summary?.manualSalvageSkus})`
                      : '人工回捞池',
                  value: 'salvage_pool',
                },
                { label: '视觉资产库', value: 'visual_assets' },
              ]}
            />
            {workspaceMode === 'visual_assets' ? (
              <Text type="secondary" style={{ fontSize: 12.5 }}>
                统一存放与管理实拍提炼的动作线稿、实景空镜组、部位自适应色卡、素人骨相卡及机位光影规则，供单图四镜头生图编排实时调用
              </Text>
            ) : (
              summary && (
                <Text type="secondary" style={{ fontSize: 12.5 }}>
                  {workspaceMode === 'task_pool'
                    ? `已采就绪 ${summary.collectedSkus} / 总计 ${summary.totalSkus} 个 SKU（筛图匹配自动入制作池${(summary.manualSalvageSkus ?? 0) > 0 ? ` · 待人工回捞 ${summary.manualSalvageSkus} 个` : ''}）${(summary.failedCollectSkus ?? 0) > 0 ? ` · 超10次自动放弃 ${summary.failedCollectSkus} 个` : ''}`
                    : workspaceMode === 'salvage_pool'
                      ? `待人工回捞 ${summary.manualSalvageSkus ?? 0} 个 SKU（已完整保留全部采集原图，手动勾选可用图或放弃删除）`
                      : `就绪商品 ${summary.collectedSkus} 个 · 槽位产出 ${summary.producedPosts} / ${summary.totalSlots} 条 · 已过审 ${summary.approvedPosts}（优质 ${summary.excellentPosts}）`}
                </Text>
              )
            )}
          </Space>

          <Space size={8}>
            <Button
              type="text"
              size="small"
              icon={<BookOutlined />}
              style={{ color: token.colorTextSecondary }}
              onClick={() => setSopDrawerOpen(true)}
            >
              SOP 规范速查
            </Button>
          </Space>
        </Flex>

        {workspaceMode === 'production_pool' ? (
          <JdProductionPoolView
            externalSummary={{
              pendingAuditPosts: summary?.pendingAuditPosts,
              scheduleNodes: schedule?.nodes,
            }}
          />
        ) : workspaceMode === 'salvage_pool' ? (
          <JdManualSalvagePoolView
            scheduleNodes={schedule?.nodes}
            onChanged={refreshAll}
          />
        ) : workspaceMode === 'visual_assets' ? (
          <JdVisualAssetLibraryView active />
        ) : (
          <>
            {/* 导入实时回执横幅 */}
            {importReceipt && (
              <Alert
                type={importReceipt.total > 0 ? 'success' : 'warning'}
                showIcon
                closable={{ onClose: () => setImportReceipt(null) }}
                title={
                  <Flex justify="space-between" align="center" wrap gap={8}>
                    <span>
                      日表「<b>{importReceipt.filename}</b>」
                      {importReceipt.assignDate
                        ? `（归属 ${importReceipt.assignDate}）`
                        : ''}
                      导入完成：新增{' '}
                      <b style={{ color: token.green8 }}>
                        {importReceipt.created}
                      </b>{' '}
                      条，更新 <b>{importReceipt.updated}</b> 条
                      {importReceipt.totalSlots
                        ? `，合计释放产能槽位 ${importReceipt.totalSlots} 条`
                        : ''}
                      {importReceipt.clampedCount
                        ? `（${importReceipt.clampedCount} 条超 5 篇已按 SOP 自动钳制）`
                        : ''}
                      {importReceipt.riskCount
                        ? ` · 检测到 ${importReceipt.riskCount} 条 SOP 禁做类目`
                        : ''}
                      。导入后系统将自动后台采集商详并筛选专属商品图。
                    </span>
                  </Flex>
                }
              />
            )}

            {/* 主控卡片：顶部操作胶囊 + 无套盒轻排期行 + 精简对齐筛选行 */}
            <Card
              variant="outlined"
              styles={{ body: { padding: '16px 20px' } }}
              style={{ borderRadius: 12 }}
            >
              {/* 第 1 行：状态胶囊 + 导入表与批量采集两个按钮 */}
              <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
                <FilterTabs<SkuTrackKey>
                  value={track}
                  showCounts
                  items={trackItems}
                  onChange={(nextKey) => {
                    setTrack(nextKey);
                    setCurrentPage(1);
                  }}
                />

                <Space wrap size={8}>
                  <Button
                    type="primary"
                    icon={<UploadOutlined />}
                    style={{ height: 36, borderRadius: 9 }}
                    onClick={() => {
                      setImportDefaultDate(dateRange[0] || '');
                      setImportOpen(true);
                    }}
                  >
                    导入分配表
                  </Button>
                </Space>
              </Flex>

              {/* 第 2 行：统一 36px 高度的类目、图2同款日期范围选择器与搜索栏 */}
              <Flex
                justify="space-between"
                align="center"
                wrap="wrap"
                gap={8}
                style={{
                  marginTop: 12,
                  paddingTop: 12,
                  borderTop: `1px solid ${token.colorSplit}`,
                }}
              >
                <Space wrap size={8}>
                  <Select
                    style={{ width: 140, height: 36 }}
                    popupMatchSelectWidth={184}
                    value={catL1Filter}
                    onChange={(v) => {
                      setCatL1Filter(v);
                      setCatL2Filter('ALL');
                      setCatL3Filter('ALL');
                      setCurrentPage(1);
                    }}
                    options={buildCountedCategoryOptions(
                      '一级类目',
                      catL1Options,
                      catL1Counts,
                    )}
                    optionRender={renderCountedCategoryOption}
                  />
                  <Select
                    showSearch={{ optionFilterProp: 'label' }}
                    style={{ width: 172, height: 36 }}
                    popupMatchSelectWidth={216}
                    value={catL2Filter}
                    onChange={(v) => {
                      setCatL2Filter(v);
                      setCatL3Filter('ALL');
                      setCurrentPage(1);
                    }}
                    options={buildCountedCategoryOptions(
                      '二级类目',
                      catL2Options,
                      catL2Counts,
                    )}
                    optionRender={renderCountedCategoryOption}
                  />
                  <Select
                    showSearch={{ optionFilterProp: 'label' }}
                    style={{ width: 186, height: 36 }}
                    popupMatchSelectWidth={228}
                    value={catL3Filter}
                    onChange={(v) => {
                      setCatL3Filter(v);
                      setCurrentPage(1);
                    }}
                    options={buildCountedCategoryOptions(
                      '三级类目',
                      catL3Options,
                      catL3Counts,
                    )}
                    optionRender={renderCountedCategoryOption}
                  />
                  <Select
                    style={{ width: 132, height: 36 }}
                    popupMatchSelectWidth={168}
                    value={maxCountFilter}
                    onChange={(v) => {
                      setMaxCountFilter(v);
                      setCurrentPage(1);
                    }}
                    options={[
                      { label: '可制数', value: 0 },
                      ...[1, 2, 3, 4, 5]
                        .filter(
                          (n) =>
                            (maxCountCounts[String(n)] || 0) > 0 ||
                            n === maxCountFilter,
                        )
                        .map((n) => {
                          const cnt = maxCountCounts[String(n)] ?? 0;
                          return {
                            label: `可制 ${n} 条 (${cnt})`,
                            value: n,
                            rawName: `可制 ${n} 条`,
                            count: cnt,
                          };
                        }),
                    ]}
                    optionRender={renderCountedCategoryOption}
                  />

                  <RangePicker
                    style={{ width: 212, height: 36 }}
                    placeholder={['开始日期', '结束日期']}
                    allowClear
                    presets={dateRangePresets}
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
                      style={{ width: 188, height: 36 }}
                      allowClear
                      placeholder="SKU 编号 / 商品名称 / 品牌"
                      prefix={
                        <SearchOutlined
                          style={{ color: token.colorTextSecondary }}
                        />
                      }
                      value={keywordInput}
                      onChange={(e) => {
                        const val = e.target.value;
                        setKeywordInput(val);
                        if (!val && appliedKeyword) {
                          setAppliedKeyword('');
                          setCurrentPage(1);
                        }
                      }}
                      onPressEnter={() => {
                        setAppliedKeyword(keywordInput.trim());
                        setCurrentPage(1);
                      }}
                    />
                    <Button
                      type="primary"
                      style={{ height: 36 }}
                      onClick={() => {
                        setAppliedKeyword(keywordInput.trim());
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

                <Space size={8}>
                  {hasFilter && (
                    <Text type="secondary" style={{ fontSize: 12.5 }}>
                      当前筛选 {skus.length.toLocaleString()} 条
                    </Text>
                  )}
                  <Tooltip title="刷新列表">
                    <Button
                      icon={<ReloadOutlined />}
                      style={{ width: 36, height: 36, borderRadius: 9 }}
                      onClick={() => void refreshAll()}
                    />
                  </Tooltip>
                  <Segmented
                    value={viewMode}
                    onChange={(v) => setViewMode(v as 'table' | 'card')}
                    options={[
                      { value: 'table', icon: <UnorderedListOutlined /> },
                      { value: 'card', icon: <AppstoreOutlined /> },
                    ]}
                  />
                </Space>
              </Flex>
            </Card>

            {/* 主内容区：高密度标准列表视图 / 卡片视图 / 空状态三步引导 */}
            {isLoading && skus.length === 0 ? (
              <Card variant="outlined" style={{ borderRadius: 12 }}>
                <Flex justify="center" align="center" style={{ padding: 64 }}>
                  <Spin size="large" />
                </Flex>
              </Card>
            ) : skus.length === 0 ? (
              <Card variant="outlined" style={{ borderRadius: 12 }}>
                <Flex vertical align="center" gap={20} style={{ padding: 32 }}>
                  <Empty
                    description={
                      hasFilter
                        ? '当前筛选条件下没有匹配的京东 SKU，可点击「重置」查看全部'
                        : '暂未导入京东图文 SKU 分配表'
                    }
                  />
                  {!hasFilter && (
                    <>
                      <Steps
                        size="small"
                        style={{ maxWidth: 680, width: '100%' }}
                        items={[
                          {
                            title: '1. 导入 SKU 分配表',
                            description: '解析 6 列 Excel 并限定 1~5 篇配额',
                          },
                          {
                            title: '2. 采集商详锚点',
                            description: '万邦抓取或粘贴规格建档',
                          },
                          {
                            title: '3. 1~5 槽位画廊与审校',
                            description: 'AI 差异化策划、3:4 出图与分栏质检',
                          },
                        ]}
                      />
                      <Space>
                        <Button
                          type="primary"
                          icon={<UploadOutlined />}
                          onClick={() => setImportOpen(true)}
                        >
                          立即导入分配表
                        </Button>
                        <Button
                          icon={<PlusOutlined />}
                          onClick={() => openSkuModal(null)}
                        >
                          手动新增单个 SKU
                        </Button>
                      </Space>
                    </>
                  )}
                </Flex>
              </Card>
            ) : viewMode === 'table' ? (
              <Card
                variant="outlined"
                style={{ borderRadius: 12 }}
                styles={{ body: { padding: '10px 18px 4px' } }}
              >
                <Table<JdSkuPoolItem>
                  rowKey="id"
                  size="middle"
                  loading={isLoading}
                  dataSource={skus}
                  scroll={{ x: 1020 }}
                  onRow={(record) => ({
                    onMouseEnter: () => {
                      if (
                        record.collectStatus === 'success' ||
                        record.collectStatus === 'manual'
                      ) {
                        preloadJdSkuImages(record, { priority: 'high' });
                      }
                    },
                  })}
                  rowSelection={{
                    selectedRowKeys,
                    onChange: setSelectedRowKeys,
                  }}
                  pagination={{
                    current: currentPage,
                    pageSize,
                    total: skus.length,
                    showSizeChanger: true,
                    showQuickJumper: true,
                    pageSizeOptions: [24, 48, 96],
                    showTotal: (t) => `共 ${t.toLocaleString()} 个 SKU`,
                    onChange: (p, ps) => {
                      setCurrentPage(p);
                      setPageSize(ps);
                    },
                  }}
                  columns={[
                    {
                      title: '商品信息',
                      width: 264,
                      render: (_, r) => {
                        const displayTitle = r.collectedTitle || r.skuName;
                        return (
                          <Flex gap={10} align="center">
                            <JdThumb
                              src={buildJdThumbImageUrl(r.coverUrl)}
                              width={36}
                              height={36}
                              borderRadius={6}
                              iconSize={16}
                              style={{
                                border: `1px solid ${token.colorBorderSecondary}`,
                              }}
                            />
                            <div style={{ minWidth: 0, flex: 1 }}>
                              <Tooltip title={displayTitle}>
                                <a
                                  style={{
                                    display: 'block',
                                    fontWeight: 600,
                                    color: token.colorText,
                                    lineHeight: 1.4,
                                    whiteSpace: 'nowrap',
                                    overflow: 'hidden',
                                    textOverflow: 'ellipsis',
                                  }}
                                  onClick={() => goToDetail(r.id)}
                                >
                                  {displayTitle}
                                </a>
                              </Tooltip>
                              <Flex
                                align="center"
                                gap={6}
                                style={{
                                  fontSize: 12,
                                  color: token.colorTextSecondary,
                                  marginTop: 2,
                                  whiteSpace: 'nowrap',
                                  overflow: 'hidden',
                                }}
                              >
                                <span style={{ flexShrink: 0 }}>
                                  SKU: {r.skuId}{' '}
                                  <CopyOutlined
                                    style={{ cursor: 'pointer' }}
                                    onClick={() =>
                                      void copyText(r.skuId, 'SKU 编号')
                                    }
                                  />
                                </span>
                                {r.brand && (
                                  <span
                                    style={{
                                      overflow: 'hidden',
                                      textOverflow: 'ellipsis',
                                    }}
                                  >
                                    · {r.brand}
                                  </span>
                                )}
                                {r.price > 0 && (
                                  <span
                                    style={{
                                      color: '#d4380d',
                                      fontWeight: 500,
                                      flexShrink: 0,
                                    }}
                                  >
                                    ¥{r.price.toFixed(1)}
                                  </span>
                                )}
                                {r.forbiddenRisk && (
                                  <Tooltip title={r.forbiddenRisk}>
                                    <Tag
                                      color="error"
                                      style={{
                                        margin: 0,
                                        fontSize: 11,
                                        flexShrink: 0,
                                      }}
                                    >
                                      禁做预警
                                    </Tag>
                                  </Tooltip>
                                )}
                              </Flex>
                            </div>
                          </Flex>
                        );
                      },
                    },
                    {
                      title: '商品类目',
                      width: 156,
                      render: (_, r) => (
                        <div style={{ lineHeight: 1.4, maxWidth: 140 }}>
                          <div
                            style={{
                              fontSize: 13,
                              whiteSpace: 'nowrap',
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                            }}
                          >
                            {r.catL3 || r.catL2 || '-'}
                          </div>
                          {(r.catL1 || r.catL2) && (
                            <div
                              style={{
                                fontSize: 11.5,
                                color: token.colorTextSecondary,
                                whiteSpace: 'nowrap',
                                overflow: 'hidden',
                                textOverflow: 'ellipsis',
                              }}
                            >
                              {[r.catL1, r.catL2].filter(Boolean).join(' / ')}
                            </div>
                          )}
                          {r.skillClusterLabel && (
                            <Tag
                              color="blue"
                              style={{
                                margin: '3px 0 0',
                                fontSize: 11,
                                lineHeight: '16px',
                                padding: '0 6px',
                              }}
                            >
                              {r.skillClusterLabel}
                            </Tag>
                          )}
                        </div>
                      ),
                    },
                    {
                      title: '归属日期',
                      width: 116,
                      render: (_, r) => (
                        <div style={{ lineHeight: 1.4, whiteSpace: 'nowrap' }}>
                          <div style={{ fontSize: 12.5, fontWeight: 600 }}>
                            {r.assignDate || '-'}
                          </div>
                          <Text
                            type="secondary"
                            style={{
                              fontSize: 11.5,
                              display: 'block',
                              maxWidth: 100,
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                            }}
                          >
                            {r.sourceSheet || '分配导表'}
                          </Text>
                        </div>
                      ),
                    },
                    {
                      title: '可制作数',
                      width: 88,
                      render: (_, r) => (
                        <Text strong style={{ whiteSpace: 'nowrap' }}>
                          {r.maxCount} 条
                        </Text>
                      ),
                    },
                    {
                      title: '商详状态',
                      width: 128,
                      render: (_, r) => {
                        const c = getCollectFlow(r);
                        const part = partitionCollectedImages(r);
                        const imgCount = part.kept.length;
                        const propCount = Object.keys(r.props || {}).length;
                        const hasAnchors = imgCount > 0 || propCount > 0;
                        const tagNode = (
                          <Tag style={softToneStyle(c.tone, token)}>
                            {c.label}
                          </Tag>
                        );
                        return (
                          <Flex
                            align="center"
                            gap={6}
                            style={{ whiteSpace: 'nowrap' }}
                          >
                            {r.collectStatus === 'failed' && r.collectError ? (
                              <Tooltip title={r.collectError}>
                                {tagNode}
                              </Tooltip>
                            ) : (
                              tagNode
                            )}
                            {hasAnchors && (
                              <Text
                                type="secondary"
                                style={{ fontSize: 11.5, whiteSpace: 'nowrap' }}
                              >
                                {imgCount}图/{propCount}项
                              </Text>
                            )}
                          </Flex>
                        );
                      },
                    },
                    {
                      title: '操作',
                      width: 152,
                      fixed: 'right',
                      onHeaderCell: () => ({
                        style: { whiteSpace: 'nowrap' },
                      }),
                      onCell: () => ({
                        style: { whiteSpace: 'nowrap' },
                      }),
                      render: (_, r) => {
                        const collected =
                          r.collectStatus === 'success' ||
                          r.collectStatus === 'manual';
                        const jdHref =
                          r.productUrl || `https://item.jd.com/${r.skuId}.html`;
                        return (
                          <Space size={10} style={{ whiteSpace: 'nowrap' }}>
                            <a
                              style={{ fontWeight: 500, whiteSpace: 'nowrap' }}
                              onClick={() => goToDetail(r.id, r)}
                            >
                              {r.imageFilter?.status === 'manual_salvage'
                                ? '挑图回捞'
                                : '采集画廊'}
                            </a>
                            <a
                              style={{ whiteSpace: 'nowrap' }}
                              onClick={() =>
                                void handleCollectSingle(r, collected)
                              }
                            >
                              {collectingId === r.id
                                ? '采集中'
                                : collected
                                  ? '重采'
                                  : '采集'}
                            </a>
                            <Dropdown
                              trigger={['click']}
                              menu={{
                                items: [
                                  {
                                    key: 'open_jd',
                                    icon: <LinkOutlined />,
                                    label: '打开京东商详',
                                    onClick: () =>
                                      window.open(
                                        jdHref,
                                        '_blank',
                                        'noopener,noreferrer',
                                      ),
                                  },
                                  {
                                    key: 'edit',
                                    icon: <EditOutlined />,
                                    label: '编辑 SKU 信息',
                                    onClick: () => openSkuModal(r),
                                  },
                                  ...(access.canDeleteData
                                    ? [
                                        { type: 'divider' as const },
                                        {
                                          key: 'delete',
                                          icon: <DeleteOutlined />,
                                          label: '移除该 SKU',
                                          danger: true,
                                          onClick: () => {
                                            modal.confirm({
                                              title: '确认从采集池移除该 SKU？',
                                              content:
                                                r.collectedTitle || r.skuName,
                                              okText: '确认移除',
                                              okButtonProps: { danger: true },
                                              onOk: async () => {
                                                await jdApi.deleteJdSku(r.id);
                                                message.success(
                                                  '已从采集池移除',
                                                );
                                                await refreshAll();
                                              },
                                            });
                                          },
                                        },
                                      ]
                                    : []),
                                ],
                              }}
                            >
                              <a style={{ whiteSpace: 'nowrap' }}>
                                更多 <DownOutlined style={{ fontSize: 10 }} />
                              </a>
                            </Dropdown>
                          </Space>
                        );
                      },
                    },
                  ]}
                />
              </Card>
            ) : (
              <Row gutter={[14, 14]}>
                {pagedCardSkus.map((r) => {
                  const c = getCollectFlow(r);
                  return (
                    <Col xs={24} sm={12} lg={8} xl={6} key={r.id}>
                      <Card
                        hoverable
                        variant="outlined"
                        style={{ borderRadius: 12, height: '100%' }}
                        styles={{ body: { padding: 14 } }}
                        onMouseEnter={() => {
                          if (
                            r.collectStatus === 'success' ||
                            r.collectStatus === 'manual'
                          ) {
                            preloadJdSkuImages(r, { priority: 'high' });
                          }
                        }}
                        onClick={() => goToDetail(r.id, r)}
                      >
                        <Flex gap={10} align="flex-start">
                          <JdThumb
                            src={buildJdThumbImageUrl(r.coverUrl)}
                            width={56}
                            height={56}
                            borderRadius={8}
                            bordered={false}
                            emptyNode={
                              <div
                                style={{
                                  width: '100%',
                                  height: '100%',
                                  borderRadius: 8,
                                  border: '1px dashed #cbd5e1',
                                  display: 'flex',
                                  alignItems: 'center',
                                  justifyContent: 'center',
                                  fontSize: 11,
                                  color: '#64748b',
                                }}
                              >
                                待采集
                              </div>
                            }
                          />
                          <div style={{ minWidth: 0, flex: 1 }}>
                            <div
                              style={{
                                fontWeight: 600,
                                fontSize: 13.5,
                                lineHeight: 1.35,
                                display: '-webkit-box',
                                WebkitLineClamp: 2,
                                WebkitBoxOrient: 'vertical',
                                overflow: 'hidden',
                              }}
                            >
                              {r.collectedTitle || r.skuName}
                            </div>
                            <Text type="secondary" style={{ fontSize: 11.5 }}>
                              {r.skuId} · {r.assignDate || '-'}
                            </Text>
                            <Flex
                              justify="space-between"
                              align="center"
                              style={{ marginTop: 8 }}
                            >
                              <Tag style={softToneStyle(c.tone, token)}>
                                {c.label}
                              </Tag>
                              <Text strong style={{ fontSize: 12 }}>
                                可制 {r.maxCount} 条
                              </Text>
                            </Flex>
                          </div>
                        </Flex>
                      </Card>
                    </Col>
                  );
                })}
              </Row>
            )}
          </>
        )}
      </Flex>

      {/* 导入 SKU 分配表（含干跑预解析预览弹窗与每日归属选择） */}
      <JdSkuImportModal
        open={importOpen}
        defaultAssignDate={importDefaultDate || dateRange[0] || undefined}
        effectiveAnchorDate={schedule?.effectiveAnchorDate}
        onClose={() => {
          setImportOpen(false);
          setImportDefaultDate('');
        }}
        onImported={(receipt) => void handleImported(receipt)}
      />

      {/* 新增 / 编辑 SKU 基本信息弹窗 */}
      <Modal
        centered
        width={580}
        title={
          editingSku ? `编辑 SKU 信息 · ${editingSku.skuId}` : '新增京东 SKU'
        }
        open={skuModalOpen}
        confirmLoading={savingSku}
        destroyOnHidden
        onCancel={() => setSkuModalOpen(false)}
        onOk={() => void handleSaveSkuModal()}
      >
        <Form form={skuForm} layout="vertical">
          <Row gutter={12}>
            <Col span={10}>
              <Form.Item
                name="skuId"
                label="京东 SKU 编号（支持链接）"
                rules={[{ required: true, message: '请输入 SKU 编号' }]}
              >
                <Input disabled={Boolean(editingSku)} />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item
                name="assignDate"
                label="所属分配日期"
                rules={[{ required: true, message: '请选择日期' }]}
              >
                <DatePicker allowClear={false} style={{ width: '100%' }} />
              </Form.Item>
            </Col>
            <Col span={6}>
              <Form.Item
                name="maxCount"
                label="可制上限"
                rules={[{ required: true }]}
              >
                <InputNumber min={1} max={5} style={{ width: '100%' }} />
              </Form.Item>
            </Col>
          </Row>
          <Form.Item
            name="skuName"
            label="SKU 名称"
            rules={[{ required: true }]}
          >
            <Input />
          </Form.Item>
          <Row gutter={12}>
            <Col span={8}>
              <Form.Item name="catL1" label="一级分类">
                <Input />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item name="catL2" label="二级分类">
                <Input />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item name="catL3" label="三级分类">
                <Input />
              </Form.Item>
            </Col>
          </Row>
          <Row gutter={12}>
            <Col span={12}>
              <Form.Item name="brand" label="品牌">
                <Input />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item name="price" label="参考价格（元）">
                <InputNumber min={0} step={1} style={{ width: '100%' }} />
              </Form.Item>
            </Col>
          </Row>
          <Form.Item name="productUrl" label="京东商详页链接">
            <Input suffix={<LinkOutlined />} />
          </Form.Item>
        </Form>
      </Modal>

      {/* SOP 规范速查抽屉 */}
      <Drawer
        title="京东商品种草图文项目执行 SOP 速查"
        size={620}
        open={sopDrawerOpen}
        onClose={() => setSopDrawerOpen(false)}
      >
        <Flex vertical gap={14}>
          <Alert
            type="info"
            showIcon
            icon={<SafetyCertificateOutlined />}
            title="核心交付三要素：标题（12～20字）+ 正文（80～250字）+ 3:4 竖图组图（1440×1920，3～20张）"
          />
          <Descriptions bordered size="small" column={1}>
            <Descriptions.Item label="产能与防雷同">
              1 篇仅挂 1 个 SKU；1 个 SKU 最多 5 篇（按表格可制作数上限），严禁
              5 篇同一创作方向雷同。
            </Descriptions.Item>
            <Descriptions.Item label="全面禁做红线">
              内衣类（禁上身及不露肤摆拍）、蓝帽保健品 / 国药准字药品 /
              一二三类医疗器械（缺广告审查表必驳）。
            </Descriptions.Item>
            <Descriptions.Item label="标题断句铁律">
              空格不算断句（严禁用空格代替标点），双分句必须用中文标点或「｜」；禁用“救星、根源、消肿、样样行、妈生底色”。
            </Descriptions.Item>
            <Descriptions.Item label="正文去 AI 味">
              必须有标点；严禁照抄商详；参数 100%
              精确；严禁“姐妹们/按头安利/用过都说真香/质量杠杠的”万能套话。
            </Descriptions.Item>
            <Descriptions.Item label="图片硬规范">
              1440×1920（3:4竖图）≥1080P；四周预留 8%～10%
              安全边距零截断（占低质 40%）；禁止盗用或抠改商详原图。
            </Descriptions.Item>
            <Descriptions.Item label="品类专条">
              电视/显示器/平板屏幕严禁出现影视画面；Apple
              机身无遮挡截断且禁他牌对比；复杂小家电慎用 AI 防失真。
            </Descriptions.Item>
          </Descriptions>
        </Flex>
      </Drawer>
    </div>
  );
};
