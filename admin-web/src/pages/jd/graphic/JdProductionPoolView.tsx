import {
  AppstoreOutlined,
  CheckCircleOutlined,
  CopyOutlined,
  DownloadOutlined,
  LayoutOutlined,
  LinkOutlined,
  LoadingOutlined,
  PictureOutlined,
  ReloadOutlined,
  RobotOutlined,
  SearchOutlined,
  StopOutlined,
  ThunderboltOutlined,
  UnorderedListOutlined,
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
  Badge,
  Button,
  Card,
  Col,
  DatePicker,
  Empty,
  Flex,
  Image,
  Input,
  Modal,
  Progress,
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
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import { downloadWithAuth } from '@/services/manage/transport';
import type {
  JdFilterJobStatus,
  JdMultiviewJobStatus,
  JdSkuPoolItem,
} from '@/services/manage/types';
import {
  JdBatchMultiviewModal,
  JdMultiviewJobBanner,
} from './JdBatchMultiviewModal';
import { partitionCollectedImages } from './JdGraphicSplitView';
import {
  buildJdThumbImageUrl,
  JD_IMAGE_FALLBACK_DATA_URI,
  JdThumb,
  preloadJdSkuImages,
} from './JdSafeImage';
import { JdVisualAssetLibraryDrawer } from './JdVisualAssetLibraryDrawer';
import {
  buildJdProductionFilterMeta,
  computeJdProductionTrackCounts,
  filterJdProductionItemsByFacets,
  filterJdProductionItemsByTrack,
  type ProductionTrackKey,
  resolveJdProductionBarColor,
  resolveJdProductionCardStatusMeta,
} from './jdProductionPoolTrack';

const { Text } = Typography;
const { RangePicker } = DatePicker;

type SoftTone = 'neutral' | 'red' | 'green' | 'gold' | 'blue';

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

function getMultiviewStatusMeta(mv?: JdSkuPoolItem['multiview']): {
  ready: boolean;
  generating: boolean;
  failed: boolean;
  tone: SoftTone;
  label: string;
  viewHint: string;
} {
  if (mv?.status === 'ready' && mv?.url) {
    const viewHint = mv.hasBack
      ? mv.hasSide
        ? '正/侧/背'
        : '正+背'
      : mv.hasSide
        ? '正+侧'
        : '正视图';
    return {
      ready: true,
      generating: false,
      failed: false,
      tone: 'green',
      label: '已就绪',
      viewHint,
    };
  }
  if (mv?.status === 'generating') {
    return {
      ready: false,
      generating: true,
      failed: false,
      tone: 'blue',
      label: '生成中',
      viewHint: '',
    };
  }
  if (mv?.status === 'failed') {
    return {
      ready: false,
      generating: false,
      failed: true,
      tone: 'red',
      label: '生成失败',
      viewHint: '',
    };
  }
  return {
    ready: false,
    generating: false,
    failed: false,
    tone: 'neutral',
    label: '待生成',
    viewHint: '',
  };
}

interface JdProductionPoolViewProps {
  externalSummary?: {
    pendingAuditPosts?: number;
    scheduleNodes?: Array<{
      label: string;
      startDate: string;
      endDate: string;
    }>;
  };
}

/**
 * 京东图文「制作池」：自动承接任务池采集就绪的商品，汇总 1~5 条产能槽位、自动化制作入口与审核入口。
 */
export const JdProductionPoolView: React.FC<JdProductionPoolViewProps> = ({
  externalSummary,
}) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();

  const [searchParams, setSearchParams] = useSearchParams();
  const searchParamsRef = useRef(searchParams);
  searchParamsRef.current = searchParams;

  const [track, setTrack] = useState<ProductionTrackKey>(() => {
    const raw = searchParams.get('track');
    return raw === 'unproduced' ||
      raw === 'producing' ||
      raw === 'pending_audit' ||
      raw === 'fulfilled' ||
      raw === 'rejected'
      ? raw
      : 'all';
  });
  const [viewMode, setViewMode] = useState<'table' | 'card'>(() =>
    searchParams.get('view') === 'card' ? 'card' : 'table',
  );
  const [dateRange, setDateRange] = useState<[string, string]>(() => {
    const sd = searchParams.get('startDate') || '';
    const ed = searchParams.get('endDate') || '';
    return sd && ed ? [sd, ed] : sd ? [sd, sd] : ['', ''];
  });
  const [catL1Filter, setCatL1Filter] = useState<string>(
    () => searchParams.get('catL1') || 'ALL',
  );
  const [catL2Filter, setCatL2Filter] = useState<string>(
    () => searchParams.get('catL2') || 'ALL',
  );
  const [catL3Filter, setCatL3Filter] = useState<string>(
    () => searchParams.get('catL3') || 'ALL',
  );
  const [maxCountFilter, setMaxCountFilter] = useState<number>(() => {
    const n = Number(searchParams.get('maxCount') || '0');
    return Number.isFinite(n) && n > 0 ? n : 0;
  });
  const [keywordInput, setKeywordInput] = useState<string>(
    () => searchParams.get('keyword') || '',
  );
  const [appliedKeyword, setAppliedKeyword] = useState<string>(
    () => searchParams.get('keyword') || '',
  );
  const [currentPage, setCurrentPage] = useState<number>(() => {
    const p = Number(searchParams.get('page') || '1');
    return Number.isFinite(p) && p > 1 ? Math.floor(p) : 1;
  });
  const [pageSize, setPageSize] = useState<number>(() => {
    const ps = Number(searchParams.get('pageSize') || '24');
    return ps === 48 || ps === 96 ? ps : 24;
  });
  const [selectedRowKeys, setSelectedRowKeys] = useState<React.Key[]>([]);
  const [autoModalOpen, setAutoModalOpen] = useState(false);
  const [autoBatchMode, setAutoBatchMode] = useState<'grid' | 'single'>('grid');
  const [autoBatchState, setAutoBatchState] = useState<{
    running: boolean;
    stopRequested: boolean;
    total: number;
    done: number;
    succeeded: number;
    skipped: number;
    failed: number;
    currentLabel: string;
    failures: Array<{ skuId: string; slotIndex: number; error: string }>;
  }>({
    running: false,
    stopRequested: false,
    total: 0,
    done: 0,
    succeeded: 0,
    skipped: 0,
    failed: 0,
    currentLabel: '',
    failures: [],
  });
  const autoBatchStopRef = useRef(false);
  const unmountedRef = useRef(false);
  useEffect(() => {
    unmountedRef.current = false;
    return () => {
      unmountedRef.current = true;
      autoBatchStopRef.current = true;
    };
  }, []);
  const [multiviewModalOpen, setMultiviewModalOpen] = useState(false);
  const [assetLibOpen, setAssetLibOpen] = useState(false);
  const prevFilterDoneRef = useRef<number>(0);
  const prevFilterRunningRef = useRef<boolean>(false);
  const prevMultiviewDoneRef = useRef<number>(0);
  const prevMultiviewRunningRef = useRef<boolean>(false);

  useEffect(() => {
    const next = new URLSearchParams();
    next.set('tab', 'production');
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

  const queryParams = useMemo(
    () => ({
      progress: 'collected',
      startDate: dateRange[0] || undefined,
      endDate: dateRange[1] || undefined,
      keyword: appliedKeyword || undefined,
    }),
    [dateRange, appliedKeyword],
  );

  const {
    data: poolData,
    isLoading,
    refetch,
  } = useQuery({
    queryKey: ['jd-graphic-skus', 'production', queryParams],
    queryFn: () => jdApi.listJdSkus(queryParams),
    placeholderData: keepPreviousData,
  });

  const { data: aiStatus } = useQuery({
    queryKey: ['jd-graphic-ai-status'],
    queryFn: () => jdApi.getJdAiStatus(),
    enabled: autoModalOpen,
  });

  const { data: filterJob } = useQuery<JdFilterJobStatus>({
    queryKey: ['jd-graphic-filter-job'],
    queryFn: () => jdApi.getJdFilterJob(),
    refetchInterval: (q) => (q.state.data?.running ? 2000 : false),
  });

  const { data: multiviewJob, refetch: refetchMultiviewJob } =
    useQuery<JdMultiviewJobStatus>({
      queryKey: ['jd-graphic-multiview-job'],
      queryFn: () => jdApi.getJdMultiviewJob(),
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
    if (!multiviewJob) return;
    const doneChanged = multiviewJob.done !== prevMultiviewDoneRef.current;
    const justFinished =
      prevMultiviewRunningRef.current && !multiviewJob.running;
    if ((multiviewJob.running && doneChanged) || justFinished) {
      void refetch();
    }
    prevMultiviewDoneRef.current = multiviewJob.done;
    prevMultiviewRunningRef.current = multiviewJob.running;
  }, [multiviewJob, refetch]);

  const handleStopMultiviewJob = async () => {
    try {
      await jdApi.stopJdMultiviewJob();
      message.info('已请求停止批量生成多视图');
      await refetchMultiviewJob();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '停止多视图任务失败');
    }
  };

  const allReadyItems = poolData?.items || [];
  const summary = poolData?.summary;

  const facetFilter = useMemo(
    () => ({
      catL1: catL1Filter,
      catL2: catL2Filter,
      catL3: catL3Filter,
      maxCount: maxCountFilter,
    }),
    [catL1Filter, catL2Filter, catL3Filter, maxCountFilter],
  );

  const facetMatchedItems = useMemo(
    () => filterJdProductionItemsByFacets(allReadyItems, facetFilter),
    [allReadyItems, facetFilter],
  );

  const trackCounts = useMemo(
    () => computeJdProductionTrackCounts(facetMatchedItems),
    [facetMatchedItems],
  );

  const filteredItems = useMemo(
    () => filterJdProductionItemsByTrack(facetMatchedItems, track),
    [facetMatchedItems, track],
  );

  const pagedCardSkus = useMemo(() => {
    const start = (currentPage - 1) * pageSize;
    return filteredItems.slice(start, start + pageSize);
  }, [filteredItems, currentPage, pageSize]);

  useEffect(() => {
    if (pagedCardSkus.length === 0) return;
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
        preloadJdSkuImages(item, { priority: 'low' });
      }
    });
    return () => cancelIdle(id);
  }, [pagedCardSkus]);

  // 基于当前制作池状态胶囊与上级类目动态聚合有数据的筛选选项与数量（有啥筛啥）
  const filterMeta = useMemo(
    () => buildJdProductionFilterMeta(allReadyItems, track, facetFilter),
    [allReadyItems, track, facetFilter],
  );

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
    for (const node of externalSummary?.scheduleNodes ||
      poolData?.schedule?.nodes ||
      []) {
      presets.push({
        label: `${node.label} (${dayjs(node.startDate).format('MM.DD')}-${dayjs(node.endDate).format('MM.DD')})`,
        value: [dayjs(node.startDate), dayjs(node.endDate)],
      });
    }
    return presets;
  }, [externalSummary?.scheduleNodes, poolData?.schedule?.nodes]);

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

  const goToDetail = (skuPoolId: number, item?: JdSkuPoolItem) => {
    const targetItem = item || filteredItems.find((it) => it.id === skuPoolId);
    if (targetItem) {
      preloadJdSkuImages(targetItem, { includeFull: true, priority: 'high' });
    }
    const qs = new URLSearchParams({
      id: String(skuPoolId),
      from: 'production',
    });
    if (dateRange[0]) qs.set('assignDate', dateRange[0]);
    history.push(`/jd/graphic/detail?${qs.toString()}`);
  };

  // 计算自动化制作预览范围（优先已勾选，其次当前列表全部未满额项）
  const autoPreviewStats = useMemo(() => {
    const selectedSet = new Set(selectedRowKeys.map(Number));
    const basePool =
      selectedSet.size > 0
        ? filteredItems.filter((r) => selectedSet.has(r.id))
        : filteredItems;
    const pendingTargets = basePool.filter(
      (r) => r.producedCount < Math.max(1, r.maxCount || 1),
    );
    let remainingSlots = 0;
    const byCluster: Record<
      string,
      { label: string; skus: number; slots: number }
    > = {};
    for (const r of pendingTargets) {
      const rem = Math.max(0, (r.maxCount || 1) - r.producedCount);
      remainingSlots += rem;
      const key = r.skillCluster || 'other';
      const label = r.skillClusterLabel || '未归类';
      if (!byCluster[key]) {
        byCluster[key] = { label, skus: 0, slots: 0 };
      }
      byCluster[key].skus += 1;
      byCluster[key].slots += rem;
    }
    return {
      isSelected: selectedSet.size > 0,
      selectedCount: selectedSet.size,
      targetSkuCount: pendingTargets.length,
      remainingSlots,
      pendingTargets,
      clusterBreakdown: Object.values(byCluster).sort(
        (a, b) => b.slots - a.slots,
      ),
    };
  }, [filteredItems, selectedRowKeys]);

  const handleStopAutoBatch = () => {
    if (!autoBatchState.running) return;
    autoBatchStopRef.current = true;
    setAutoBatchState((prev) => ({ ...prev, stopRequested: true }));
    message.info('已请求停止批量自动制作，等待当前槽位执行完成后停止');
  };

  const handleStartAutoBatch = async () => {
    if (autoBatchState.running) return;
    const tasks: Array<{
      skuPoolId: number;
      skuId: string;
      title: string;
      slotIndex: number;
    }> = [];
    for (const r of autoPreviewStats.pendingTargets) {
      const maxSlots = Math.min(5, Math.max(1, r.maxCount || 1));
      const usedSlots = new Set(
        (r.items || [])
          .map((it) => it.slotIndex)
          .filter((s): s is number => typeof s === 'number' && s >= 1 && s <= 5),
      );
      const missingSlots: number[] = [];
      for (let s = 1; s <= maxSlots; s += 1) {
        if (!usedSlots.has(s)) missingSlots.push(s);
      }
      if (missingSlots.length === 0) {
        continue;
      }
      const needCount = Math.max(0, maxSlots - r.producedCount);
      const slotsToRun =
        needCount > 0 ? missingSlots.slice(0, needCount) : missingSlots;
      for (const slotIndex of slotsToRun) {
        tasks.push({
          skuPoolId: r.id,
          skuId: r.skuId,
          title: r.collectedTitle || r.skuName,
          slotIndex,
        });
      }
    }
    if (tasks.length === 0) {
      message.warning('当前队列暂无待生成的空余槽位');
      return;
    }

    autoBatchStopRef.current = false;
    setAutoBatchState({
      running: true,
      stopRequested: false,
      total: tasks.length,
      done: 0,
      succeeded: 0,
      skipped: 0,
      failed: 0,
      currentLabel: '',
      failures: [],
    });

    let succeeded = 0;
    let skipped = 0;
    let failed = 0;
    let done = 0;

    for (const task of tasks) {
      if (autoBatchStopRef.current || unmountedRef.current) {
        break;
      }
      setAutoBatchState((prev) => ({
        ...prev,
        currentLabel: `${task.skuId} · 槽位 ${task.slotIndex}（${task.title}）`,
      }));
      try {
        const res = await jdApi.generateJdAutoPost(task.skuPoolId, {
          slotIndex: task.slotIndex,
          autoBuildMultiview: true,
          aspectRatio: '3:4',
          mode: autoBatchMode,
          envMode: 'multi_angle',
        });
        if (unmountedRef.current) break;
        if (res.skipped) {
          skipped += 1;
        } else {
          succeeded += 1;
        }
      } catch (err) {
        if (unmountedRef.current) break;
        failed += 1;
        const errMsg = err instanceof Error ? err.message : '生成失败';
        setAutoBatchState((prev) => ({
          ...prev,
          failures: [
            ...prev.failures,
            { skuId: task.skuId, slotIndex: task.slotIndex, error: errMsg },
          ],
        }));
      }
      done += 1;
      if (unmountedRef.current) break;
      setAutoBatchState((prev) => ({
        ...prev,
        done,
        succeeded,
        skipped,
        failed,
      }));
      await refreshAll();
    }

    if (unmountedRef.current) return;
    const stopped = autoBatchStopRef.current;
    autoBatchStopRef.current = false;
    setAutoBatchState((prev) => ({
      ...prev,
      running: false,
      stopRequested: false,
      currentLabel: '',
    }));

    if (stopped) {
      message.info(
        `批量制作已停止：完成 ${done}/${tasks.length}（成功 ${succeeded}，跳过 ${skipped}，失败 ${failed}）`,
      );
    } else if (failed > 0) {
      message.warning(
        `批量制作完成：成功 ${succeeded}，跳过 ${skipped}，失败 ${failed}`,
      );
    } else {
      message.success(
        `批量制作完成：共生成 ${succeeded} 篇种草图文${skipped > 0 ? `，智能跳过 ${skipped} 篇` : ''}`,
      );
    }
  };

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

  const trackItems: Array<{
    key: ProductionTrackKey;
    label: string;
    count: number;
  }> = [
    { key: 'all', label: '全部就绪', count: trackCounts.all },
    { key: 'unproduced', label: '待制作', count: trackCounts.unproduced },
    { key: 'producing', label: '制作中', count: trackCounts.producing },
    { key: 'pending_audit', label: '待审核', count: trackCounts.pending_audit },
    { key: 'fulfilled', label: '已达标', count: trackCounts.fulfilled },
    { key: 'rejected', label: '有驳回', count: trackCounts.rejected },
  ];

  const pendingAuditPosts =
    summary?.pendingAuditPosts ?? externalSummary?.pendingAuditPosts ?? 0;

  return (
    <Flex vertical gap={12}>
      <Card
        variant="outlined"
        styles={{ body: { padding: '16px 20px' } }}
        style={{ borderRadius: 12 }}
      >
        {/* 第 1 行：制作池状态胶囊 + 批量自动制作 / 审核 / 导出成片 */}
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <FilterTabs<ProductionTrackKey>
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
              icon={<LayoutOutlined />}
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => setAssetLibOpen(true)}
            >
              多模态资产库
            </Button>
            <Button
              icon={<PictureOutlined />}
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => setMultiviewModalOpen(true)}
            >
              {multiviewJob?.running
                ? `多视图生成中 (${multiviewJob.done}/${multiviewJob.total})`
                : selectedRowKeys.length > 0
                  ? `批量生成多视图 (${selectedRowKeys.length})`
                  : '批量生成多视图'}
            </Button>
            <Button
              type="primary"
              icon={<ThunderboltOutlined />}
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => setAutoModalOpen(true)}
            >
              {selectedRowKeys.length > 0
                ? `自动制作已选 (${selectedRowKeys.length})`
                : '批量自动制作'}
            </Button>
            {access.canAuditData && (
              <Button
                icon={<CheckCircleOutlined />}
                style={{ height: 36, borderRadius: 9 }}
                onClick={() => history.push('/jd/graphic/audit?from=production')}
              >
                审核
                {pendingAuditPosts > 0 && (
                  <Badge
                    count={pendingAuditPosts}
                    overflowCount={999}
                    style={{
                      marginLeft: 6,
                      backgroundColor: token.colorWarning,
                    }}
                  />
                )}
              </Button>
            )}
            <Button
              icon={<DownloadOutlined />}
              style={{ height: 36, borderRadius: 9 }}
              onClick={() =>
                void downloadWithAuth(
                  '/api/jd/graphic/export-selected.zip?auditStatus=approved',
                  `京东图文过审成片打包_${dayjs().format('YYYYMMDD_HHmm')}.zip`,
                )
              }
            >
              打包过审 ZIP
            </Button>
            <Button
              icon={<DownloadOutlined />}
              style={{ height: 36, borderRadius: 9 }}
              onClick={() =>
                void downloadWithAuth(
                  '/api/jd/graphic/export.xlsx',
                  `京东图文成片台账_${dayjs().format('YYYYMMDD_HHmm')}.xlsx`,
                )
              }
            >
              导出成片
            </Button>
          </Space>
        </Flex>

        {/* 第 2 行：统一 36px 高度的类目 / 训练技能簇 / 可制数 / 日期范围 / 搜索 */}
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
                filterMeta.l1List,
                filterMeta.l1Counts,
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
                filterMeta.l2List,
                filterMeta.l2Counts,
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
                filterMeta.l3List,
                filterMeta.l3Counts,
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
                ...filterMeta.maxList.map((n) => {
                  const cnt = filterMeta.maxCounts[String(n)];
                  return {
                    label:
                      cnt !== undefined
                        ? `可制 ${n} 条 (${cnt})`
                        : `可制 ${n} 条`,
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
                  <SearchOutlined style={{ color: token.colorTextSecondary }} />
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
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              已就绪 {filteredItems.length.toLocaleString()} 个商品
            </Text>
            <Tooltip title="刷新制作池">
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

      <JdMultiviewJobBanner
        job={multiviewJob}
        onStop={() => void handleStopMultiviewJob()}
      />

      {/* 制作池主列表 / 卡片视图 */}
      {isLoading && filteredItems.length === 0 ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Flex justify="center" align="center" style={{ padding: 64 }}>
            <Spin size="large" />
          </Flex>
        </Card>
      ) : filteredItems.length === 0 ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Flex vertical align="center" gap={12} style={{ padding: 40 }}>
            <Empty
              description={
                hasFilter
                  ? '当前筛选条件下没有就绪待制作的商品'
                  : '任务池中暂无已采集完成的商品，请先在「任务池」采集商详'
              }
            />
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
            dataSource={filteredItems}
            scroll={{ x: 1180 }}
            onRow={(record) => ({
              onMouseEnter: () =>
                preloadJdSkuImages(record, { priority: 'high' }),
            })}
            rowSelection={{
              selectedRowKeys,
              onChange: setSelectedRowKeys,
            }}
            pagination={{
              current: currentPage,
              pageSize,
              total: filteredItems.length,
              showSizeChanger: true,
              showQuickJumper: true,
              pageSizeOptions: [24, 48, 96],
              showTotal: (t) => `共 ${t.toLocaleString()} 个就绪商品`,
              onChange: (p, ps) => {
                setCurrentPage(p);
                setPageSize(ps);
              },
            }}
            columns={[
              {
                title: '就绪商品与商详锚点',
                width: 280,
                render: (_, r) => {
                  const displayTitle = r.collectedTitle || r.skuName;
                  const part = partitionCollectedImages(r);
                  const imgCount = part.kept.length;
                  const propCount = Object.keys(r.props || {}).length;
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
                              onClick={() => void copyText(r.skuId, 'SKU 编号')}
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
                          <Text
                            type="secondary"
                            style={{ fontSize: 11.5, flexShrink: 0 }}
                          >
                            {imgCount}图/{propCount}项
                          </Text>
                        </Flex>
                      </div>
                    </Flex>
                  );
                },
              },
              {
                title: '类目与训练技能簇',
                width: 170,
                render: (_, r) => (
                  <div style={{ lineHeight: 1.4, maxWidth: 155 }}>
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
                title: '多视图锚点',
                width: 174,
                render: (_, r) => {
                  const meta = getMultiviewStatusMeta(r.multiview);
                  if (meta.ready && r.multiview?.url) {
                    return (
                      <Flex align="center" gap={8}>
                        <div
                          onClick={(e) => e.stopPropagation()}
                          style={{
                            width: 56,
                            height: 32,
                            borderRadius: 4,
                            overflow: 'hidden',
                            border: `1px solid ${token.colorBorderSecondary}`,
                            background: '#ffffff',
                            flexShrink: 0,
                          }}
                        >
                          <Image
                            src={buildJdImageUrl(r.multiview.url)}
                            alt=""
                            fallback={JD_IMAGE_FALLBACK_DATA_URI}
                            width={56}
                            height={32}
                            style={{
                              objectFit: 'contain',
                              display: 'block',
                              background: '#ffffff',
                            }}
                          />
                        </div>
                        <div style={{ lineHeight: 1.3 }}>
                          <Tag style={softToneStyle(meta.tone, token)}>
                            {meta.label}
                          </Tag>
                          {meta.viewHint && (
                            <Text
                              type="secondary"
                              style={{
                                display: 'block',
                                fontSize: 11,
                                marginTop: 2,
                              }}
                            >
                              {meta.viewHint}
                            </Text>
                          )}
                        </div>
                      </Flex>
                    );
                  }
                  if (meta.generating) {
                    return (
                      <Tag
                        icon={<LoadingOutlined />}
                        style={softToneStyle(meta.tone, token)}
                      >
                        {meta.label}
                      </Tag>
                    );
                  }
                  if (meta.failed) {
                    return (
                      <Tooltip title={r.multiview?.error || '多视图生成失败'}>
                        <Tag style={softToneStyle(meta.tone, token)}>
                          {meta.label}
                        </Tag>
                      </Tooltip>
                    );
                  }
                  return (
                    <Tag style={softToneStyle(meta.tone, token)}>
                      {meta.label}
                    </Tag>
                  );
                },
              },
              {
                title: '制作进度（产出 / 目标）',
                width: 126,
                render: (_, r) => (
                  <div style={{ whiteSpace: 'nowrap' }}>
                    <Text strong style={{ whiteSpace: 'nowrap' }}>
                      {r.producedCount} / {r.maxCount} 条
                    </Text>
                    <div
                      style={{
                        width: 72,
                        height: 4,
                        borderRadius: 99,
                        background: '#f1f5f9',
                        overflow: 'hidden',
                        marginTop: 4,
                      }}
                    >
                      <div
                        style={{
                          width: `${Math.min(100, Math.round((r.producedCount / Math.max(1, r.maxCount)) * 100))}%`,
                          height: '100%',
                          background: resolveJdProductionBarColor(r),
                        }}
                      />
                    </div>
                  </div>
                ),
              },
              {
                title: '成片与审核定级',
                width: 132,
                render: (_, r) => {
                  if (r.producedCount === 0) {
                    return (
                      <Tag style={softToneStyle('neutral', token)}>
                        待自动化制作
                      </Tag>
                    );
                  }
                  return (
                    <Space size={4} style={{ whiteSpace: 'nowrap' }}>
                      {r.approvedCount > 0 && (
                        <Tag style={softToneStyle('green', token)}>
                          过审 {r.approvedCount}
                        </Tag>
                      )}
                      {r.excellentCount > 0 && (
                        <Tag style={softToneStyle('gold', token)}>
                          优质 {r.excellentCount}
                        </Tag>
                      )}
                      {r.pendingCount > 0 && (
                        <Tag style={softToneStyle('gold', token)}>
                          待审 {r.pendingCount}
                        </Tag>
                      )}
                      {r.rejectedCount > 0 && (
                        <Tag style={softToneStyle('red', token)}>
                          驳回 {r.rejectedCount}
                        </Tag>
                      )}
                    </Space>
                  );
                },
              },
              {
                title: '操作',
                width: 148,
                fixed: 'right',
                onHeaderCell: () => ({ style: { whiteSpace: 'nowrap' } }),
                onCell: () => ({ style: { whiteSpace: 'nowrap' } }),
                render: (_, r) => {
                  const jdHref =
                    r.productUrl || `https://item.jd.com/${r.skuId}.html`;
                  return (
                    <Space size={10} style={{ whiteSpace: 'nowrap' }}>
                      <a
                        style={{ fontWeight: 500, whiteSpace: 'nowrap' }}
                        onClick={() => goToDetail(r.id)}
                      >
                        制作详情
                      </a>
                      {r.pendingCount > 0 && access.canAuditData ? (
                        <a
                          style={{ whiteSpace: 'nowrap' }}
                          onClick={() =>
                            history.push('/jd/graphic/audit?from=production')
                          }
                        >
                          去审核
                        </a>
                      ) : (
                        <a
                          href={jdHref}
                          target="_blank"
                          rel="noreferrer"
                          style={{
                            whiteSpace: 'nowrap',
                            color: token.colorTextSecondary,
                          }}
                        >
                          <LinkOutlined /> 原页
                        </a>
                      )}
                    </Space>
                  );
                },
              },
            ]}
          />
        </Card>
      ) : (
        <Row gutter={[14, 14]}>
          {pagedCardSkus.map((r) => (
            <Col xs={24} sm={12} lg={8} xl={6} key={r.id}>
              <Card
                hoverable
                variant="outlined"
                style={{ borderRadius: 12, height: '100%' }}
                styles={{ body: { padding: 14 } }}
                onMouseEnter={() => preloadJdSkuImages(r, { priority: 'high' })}
                onClick={() => goToDetail(r.id, r)}
              >
                <Flex gap={10} align="flex-start">
                  <JdThumb
                    src={buildJdThumbImageUrl(r.coverUrl)}
                    width={56}
                    height={56}
                    borderRadius={8}
                    bordered={false}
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
                      {r.skuId} · {r.skillClusterLabel || r.catL3 || '-'}
                    </Text>
                    <Flex
                      justify="space-between"
                      align="center"
                      style={{ marginTop: 8 }}
                    >
                      {(() => {
                        const statusMeta = resolveJdProductionCardStatusMeta(r);
                        return (
                          <Tag style={softToneStyle(statusMeta.tone, token)}>
                            {statusMeta.label}
                          </Tag>
                        );
                      })()}
                      <Text strong style={{ fontSize: 12 }}>
                        {r.producedCount}/{r.maxCount} 条
                      </Text>
                    </Flex>
                    {(() => {
                      const mvMeta = getMultiviewStatusMeta(r.multiview);
                      return (
                        <Flex
                          align="center"
                          justify="space-between"
                          gap={8}
                          style={{
                            marginTop: 8,
                            paddingTop: 8,
                            borderTop: `1px dashed ${token.colorSplit}`,
                          }}
                        >
                          <Space size={6} align="center">
                            <Text type="secondary" style={{ fontSize: 11.5 }}>
                              16:9 锚点
                            </Text>
                            <Tag
                              icon={
                                mvMeta.generating ? (
                                  <LoadingOutlined />
                                ) : undefined
                              }
                              style={{
                                ...softToneStyle(mvMeta.tone, token),
                                fontSize: 11,
                                lineHeight: '16px',
                                padding: '0 6px',
                              }}
                            >
                              {mvMeta.label}
                            </Tag>
                          </Space>
                          {mvMeta.ready && r.multiview?.url && (
                            <div
                              onClick={(e) => e.stopPropagation()}
                              style={{
                                width: 48,
                                height: 27,
                                borderRadius: 4,
                                overflow: 'hidden',
                                border: `1px solid ${token.colorBorderSecondary}`,
                                background: '#ffffff',
                                flexShrink: 0,
                              }}
                            >
                              <Image
                                src={buildJdImageUrl(r.multiview.url)}
                                alt=""
                                fallback={JD_IMAGE_FALLBACK_DATA_URI}
                                width={48}
                                height={27}
                                style={{
                                  objectFit: 'contain',
                                  display: 'block',
                                  background: '#ffffff',
                                }}
                              />
                            </div>
                          )}
                        </Flex>
                      );
                    })()}
                  </div>
                </Flex>
              </Card>
            </Col>
          ))}
        </Row>
      )}

      {/* 后续全流程自动化队列预览与技能调度窗口 */}
      <Modal
        centered
        width={680}
        open={autoModalOpen}
        closable={!autoBatchState.running}
        mask={{ closable: !autoBatchState.running }}
        title={
          <Space>
            <RobotOutlined style={{ color: token.colorPrimary }} />
            <span>全流程自动化制作流水线调度</span>
          </Space>
        }
        onCancel={() => {
          if (!autoBatchState.running) setAutoModalOpen(false);
        }}
        footer={[
          <Button
            key="close"
            disabled={autoBatchState.running}
            onClick={() => setAutoModalOpen(false)}
          >
            关闭
          </Button>,
          ...(access.canAuditData
            ? [
                <Button
                  key="audit"
                  icon={<CheckCircleOutlined />}
                  disabled={autoBatchState.running}
                  onClick={() => {
                    setAutoModalOpen(false);
                    history.push('/jd/graphic/audit?from=production');
                  }}
                >
                  前往审核队列 ({pendingAuditPosts})
                </Button>,
              ]
            : []),
          autoBatchState.running ? (
            <Button
              key="stop"
              danger
              icon={<StopOutlined />}
              loading={autoBatchState.stopRequested}
              onClick={handleStopAutoBatch}
            >
              {autoBatchState.stopRequested
                ? '正在停止（等待当前槽位）...'
                : '停止执行'}
            </Button>
          ) : (
            <Button
              key="start"
              type="primary"
              icon={<ThunderboltOutlined />}
              disabled={autoPreviewStats.remainingSlots === 0}
              onClick={() => void handleStartAutoBatch()}
            >
              开始顺序执行 ({autoPreviewStats.remainingSlots} 篇)
            </Button>
          ),
        ]}
      >
        <Flex vertical gap={14}>
          <Alert
            type="info"
            showIcon
            title={
              autoPreviewStats.isSelected
                ? `已勾选 ${autoPreviewStats.selectedCount} 个商品，其中 ${autoPreviewStats.targetSkuCount} 个尚有 ${autoPreviewStats.remainingSlots} 篇待生成槽位`
                : `当前制作池筛出 ${autoPreviewStats.targetSkuCount} 个待完成商品，共需自动化生成 ${autoPreviewStats.remainingSlots} 篇种草图文`
            }
            description="将按下方 5 个标准阶段针对待产 SKU 队列逐槽位顺序执行，自动推送至审核队列："
          />

          <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
            <Text strong style={{ fontSize: 13 }}>
              批量出图模式
            </Text>
            <Segmented
              size="small"
              disabled={autoBatchState.running}
              value={autoBatchMode}
              onChange={(val) =>
                setAutoBatchMode(val === 'single' ? 'single' : 'grid')
              }
              options={[
                { label: '4K 四宫格裁切（默认）', value: 'grid' },
                { label: '四镜头单图直出', value: 'single' },
              ]}
            />
          </Flex>

          {(autoBatchState.running || autoBatchState.done > 0) && (
            <Card
              size="small"
              variant="outlined"
              style={{ borderRadius: 10 }}
              title={
                autoBatchState.running
                  ? '流水线顺序执行中'
                  : '最近一次批量执行结果'
              }
            >
              <Flex vertical gap={8}>
                <Progress
                  percent={
                    autoBatchState.total > 0
                      ? Math.round(
                          (autoBatchState.done / autoBatchState.total) * 100,
                        )
                      : 0
                  }
                  status={
                    autoBatchState.running
                      ? 'active'
                      : autoBatchState.failed > 0
                        ? 'exception'
                        : 'success'
                  }
                />
                <Flex justify="space-between" wrap="wrap" gap={8}>
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    进度 {autoBatchState.done} / {autoBatchState.total} · 成功{' '}
                    {autoBatchState.succeeded} · 跳过 {autoBatchState.skipped} ·
                    失败 {autoBatchState.failed}
                  </Text>
                  {autoBatchState.currentLabel && (
                    <Text ellipsis style={{ fontSize: 12, maxWidth: 320 }}>
                      正在生成：{autoBatchState.currentLabel}
                    </Text>
                  )}
                </Flex>
                {autoBatchState.failures.length > 0 && (
                  <Flex vertical gap={2}>
                    {autoBatchState.failures.slice(-5).map((f) => (
                      <Text
                        key={`${f.skuId}-${f.slotIndex}`}
                        type="danger"
                        style={{ fontSize: 11.5 }}
                      >
                        SKU {f.skuId} 槽位 {f.slotIndex}：{f.error}
                      </Text>
                    ))}
                  </Flex>
                )}
              </Flex>
            </Card>
          )}

          <Steps
            size="small"
            current={autoBatchState.running ? 3 : 0}
            items={[
              { title: '1. 锚点读取', description: '800图+参数' },
              { title: '2. 技能路由', description: '匹配6大簇' },
              { title: '3. 文案合标', description: 'SOP去AI味' },
              { title: '4. 3:4 生图', description: '1440×1920' },
              { title: '5. 送审入池', description: '自动推审核' },
            ]}
          />

          {autoPreviewStats.clusterBreakdown.length > 0 && (
            <Card
              size="small"
              variant="outlined"
              title="待自动化生成产能按训练技能簇分布"
              style={{ borderRadius: 10 }}
            >
              <Space wrap size={8}>
                {autoPreviewStats.clusterBreakdown.map((c) => (
                  <Tag
                    key={c.label}
                    color="blue"
                    style={{ padding: '4px 10px' }}
                  >
                    {c.label}：{c.skus} 个商品 · 待产 {c.slots} 篇
                  </Tag>
                ))}
              </Space>
            </Card>
          )}

          <Card
            size="small"
            variant="outlined"
            title="当前 AI 引擎与技能挂载就绪度"
            style={{ borderRadius: 10 }}
          >
            <Flex vertical gap={6}>
              <Text style={{ fontSize: 13 }}>
                调度模式：<b>{aiStatus?.engineLabel || '读取中...'}</b>
              </Text>
              <Text type="secondary" style={{ fontSize: 12.5 }}>
                选图模型：{aiStatus?.imageFilterModel || '-'}（
                {aiStatus?.imageFilterReady ? '已就绪' : '未就绪'}） ·
                标题文案：
                {aiStatus?.copywritingModel || aiStatus?.chatModel || '-'}（
                {(aiStatus?.copywritingReady ?? aiStatus?.chatReady)
                  ? '已就绪'
                  : '未就绪'}
                ）
              </Text>
              <Text type="secondary" style={{ fontSize: 12.5 }}>
                提示词模型：
                {aiStatus?.promptGenModel ||
                  aiStatus?.copywritingModel ||
                  aiStatus?.chatModel ||
                  '-'}
                （
                {(aiStatus?.promptGenReady ?? aiStatus?.chatReady)
                  ? '已就绪'
                  : '未就绪'}
                ） · 最终绘图：
                {aiStatus?.imageModel || '-'}（
                {aiStatus?.imageReady ? '已就绪' : '未就绪'} ·{' '}
                {aiStatus?.imageRatio || '3:4'}）
              </Text>
              <Text type="secondary" style={{ fontSize: 12.5 }}>
                已挂载正式训练技能数：{aiStatus?.skills?.length ?? 0} 个
              </Text>
            </Flex>
          </Card>
        </Flex>
      </Modal>

      <JdBatchMultiviewModal
        open={multiviewModalOpen}
        onClose={() => setMultiviewModalOpen(false)}
        scope={{
          ids:
            selectedRowKeys.length > 0
              ? selectedRowKeys.map(Number)
              : undefined,
          startDate: dateRange[0] || undefined,
          endDate: dateRange[1] || undefined,
          catL1: catL1Filter !== 'ALL' ? catL1Filter : undefined,
          catL2: catL2Filter !== 'ALL' ? catL2Filter : undefined,
          catL3: catL3Filter !== 'ALL' ? catL3Filter : undefined,
          keyword: appliedKeyword || undefined,
        }}
        selectedCount={selectedRowKeys.length}
        job={multiviewJob}
        onStarted={() => void refetchMultiviewJob()}
        onStop={() => void handleStopMultiviewJob()}
      />

      <JdVisualAssetLibraryDrawer
        open={assetLibOpen}
        onClose={() => setAssetLibOpen(false)}
      />
    </Flex>
  );
};
