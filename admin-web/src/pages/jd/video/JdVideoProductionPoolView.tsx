import {
  AppstoreOutlined,
  CheckCircleOutlined,
  CopyOutlined,
  DownloadOutlined,
  LinkOutlined,
  LoadingOutlined,
  PlayCircleOutlined,
  ReloadOutlined,
  SearchOutlined,
  StopOutlined,
  UnorderedListOutlined,
} from '@ant-design/icons';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { history, useAccess, useSearchParams } from '@umijs/max';
import {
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
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { FilterTabs } from '@/components/FilterTabs';
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import { toSafeHttpUrl } from '@/utils/safeUrl';
import type {
  JdContentItem,
  JdCycleNodeSummary,
  JdMultiviewJobStatus,
  JdSkuPoolItem,
  JdVideoBatchJobStatus,
  JdVideoJobItem,
  JdVideoVoicePersona,
} from '@/services/manage/types';
import { partitionCollectedImages } from '../graphic/JdGraphicSplitView';
import {
  buildJdThumbImageUrl,
  JD_IMAGE_FALLBACK_DATA_URI,
  JdThumb,
  preloadJdSkuImages,
} from '../graphic/JdSafeImage';
import {
  computeJdProductionTrackCounts,
  filterJdProductionItemsByTrack,
  isJdSkuActivelyProducing,
  type ProductionTrackKey,
  partitionJdProductionRetryTargets,
  resolveJdProductionBarColor,
  resolveJdProductionCardStatusMeta,
} from '../graphic/jdProductionPoolTrack';
import JdVideoPreviewRemuxDrawer from './JdVideoPreviewRemuxDrawer';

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

const JOB_STATUS_META: Record<string, { color: string; label: string }> = {
  PENDING: { color: 'default', label: '排队中' },
  KEYFRAME_RUNNING: { color: 'processing', label: '1.9:16首镜' },
  MAGI_SUBMITTED: { color: 'processing', label: '2.MAGI-2 15s' },
  RAW_VIDEO_READY: { color: 'cyan', label: '3.QA通过' },
  AUDIO_MUXING: { color: 'geekblue', label: '4.TTS混流' },
  SUCCEEDED: { color: 'success', label: '已完成' },
  FAILED: { color: 'error', label: '失败' },
};

interface JdVideoProductionPoolViewProps {
  externalSummary?: {
    pendingAuditPosts?: number;
    scheduleNodes?: JdCycleNodeSummary[];
  };
  personas: JdVideoVoicePersona[];
}

export const JdVideoProductionPoolView: React.FC<
  JdVideoProductionPoolViewProps
> = ({ externalSummary, personas }) => {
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
    const parsed = Number(searchParams.get('maxCount') || '0');
    return parsed >= 1 && parsed <= 5 ? parsed : 0;
  });
  const [keywordInput, setKeywordInput] = useState<string>(
    () => searchParams.get('keyword') || '',
  );
  const [appliedKeyword, setAppliedKeyword] = useState<string>(
    () => searchParams.get('keyword') || '',
  );
  const [currentPage, setCurrentPage] = useState<number>(() => {
    const parsed = Number(searchParams.get('page') || '1');
    return Number.isFinite(parsed) ? Math.max(parsed, 1) : 1;
  });
  const [pageSize, setPageSize] = useState<number>(() => {
    const parsed = Number(searchParams.get('pageSize') || '24');
    return parsed >= 12 ? parsed : 24;
  });
  const [selectedRowKeys, setSelectedRowKeys] = useState<React.Key[]>([]);
  const [exportingTable, setExportingTable] = useState(false);
  const [enqueuingStage, setEnqueuingStage] = useState<
    'multiview' | 'post' | null
  >(null);
  const [stoppingAuto, setStoppingAuto] = useState(false);
  const [resumingJobId, setResumingJobId] = useState<number>(0);
  const [previewItem, setPreviewItem] = useState<JdContentItem | null>(null);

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
      catL1: catL1Filter !== 'ALL' ? catL1Filter : undefined,
      catL2: catL2Filter !== 'ALL' ? catL2Filter : undefined,
      catL3: catL3Filter !== 'ALL' ? catL3Filter : undefined,
      maxCount: maxCountFilter > 0 ? maxCountFilter : undefined,
      keyword: appliedKeyword || undefined,
    }),
    [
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
    queryKey: ['jd-video-production-skus', queryParams],
    queryFn: () => jdApi.listJdVideoSkus(queryParams),
    placeholderData: keepPreviousData,
    refetchInterval: (q) =>
      q.state.data?.items?.some(
        (it) => it.autoProducing || it.multiview?.status === 'generating',
      )
        ? 3000
        : false,
  });

  const { data: multiviewJob, refetch: refetchMultiviewJob } =
    useQuery<JdMultiviewJobStatus>({
      queryKey: ['jd-video-multiview-job'],
      queryFn: () => jdApi.getJdVideoMultiviewJob(),
      refetchInterval: (q) => (q.state.data?.running ? 2000 : false),
    });

  const { data: videoBatchJob, refetch: refetchVideoBatch } =
    useQuery<JdVideoBatchJobStatus>({
      queryKey: ['jd-video-batch-job'],
      queryFn: () => jdApi.getJdVideoBatchJob(),
      refetchInterval: (q) => (q.state.data?.running ? 2500 : 12000),
    });

  const { data: recentJobs = [] } = useQuery<JdVideoJobItem[]>({
    queryKey: ['jd-video-jobs'],
    queryFn: () => jdApi.listJdVideoJobs({ limit: 20 }),
    refetchInterval: (q) => {
      const list = q.state.data || [];
      return list.some((j) => j.status !== 'SUCCEEDED' && j.status !== 'FAILED')
        ? 3000
        : 12000;
    },
  });

  const prevMvRunningRef = useRef(false);
  useEffect(() => {
    if (!multiviewJob) return;
    if (prevMvRunningRef.current && !multiviewJob.running) {
      void refetch();
      void queryClient.invalidateQueries({ queryKey: ['jd-video-skus'] });
    }
    prevMvRunningRef.current = multiviewJob.running;
  }, [multiviewJob, refetch, queryClient]);

  const prevBatchRunningRef = useRef(false);
  useEffect(() => {
    if (!videoBatchJob) return;
    if (prevBatchRunningRef.current && !videoBatchJob.running) {
      void refetch();
      void queryClient.invalidateQueries({ queryKey: ['jd-video-skus'] });
    }
    prevBatchRunningRef.current = videoBatchJob.running;
  }, [videoBatchJob, refetch, queryClient]);

  const rawItems = poolData?.items || [];
  const summary = poolData?.summary;
  const scheduleNodes =
    poolData?.schedule?.nodes || externalSummary?.scheduleNodes || [];

  const trackCounts = useMemo(
    () => computeJdProductionTrackCounts(rawItems),
    [rawItems],
  );
  const filteredItems = useMemo(
    () => filterJdProductionItemsByTrack(rawItems, track),
    [rawItems, track],
  );
  const retryTargetsSummary = useMemo(() => {
    const selectedSet = new Set(
      selectedRowKeys
        .map((k) => Number(k))
        .filter((n) => Number.isFinite(n) && n > 0),
    );
    const scopeItems =
      selectedSet.size > 0
        ? filteredItems.filter((it) => selectedSet.has(it.id))
        : filteredItems;
    return partitionJdProductionRetryTargets(scopeItems);
  }, [filteredItems, selectedRowKeys]);
  const pagedCardItems = useMemo(() => {
    const start = (currentPage - 1) * pageSize;
    return filteredItems.slice(start, start + pageSize);
  }, [filteredItems, currentPage, pageSize]);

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
    for (const node of scheduleNodes) {
      presets.push({
        label: `${node.label} (${dayjs(node.startDate).format('MM.DD')}-${dayjs(node.endDate).format('MM.DD')})`,
        value: [dayjs(node.startDate), dayjs(node.endDate)],
      });
    }
    return presets;
  }, [scheduleNodes]);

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
    if (ori.data.count === undefined) return ori.data.label;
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
      queryClient.invalidateQueries({ queryKey: ['jd-video-production-skus'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-video-skus'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-video-jobs'] }),
      refetch(),
      refetchMultiviewJob(),
      refetchVideoBatch(),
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

  const goToDetail = (skuId: number) => {
    const qs = new URLSearchParams({ id: String(skuId) });
    if (dateRange[0]) qs.set('assignDate', dateRange[0]);
    history.push(`/jd/video/detail?${qs.toString()}`);
  };

  const handleResumeVideoJob = async (job: JdVideoJobItem) => {
    if (!job.skuPoolId || resumingJobId) return;
    setResumingJobId(job.id);
    try {
      const resumed = await jdApi.generateJdSkuVideo(job.skuPoolId, {
        slotIndex: job.slotIndex || 1,
        audioMode:
          job.audioMode === 'ambient_bgm' ? 'ambient_bgm' : 'voiceover',
        voicePoolId: job.voicePoolId || undefined,
        autoMultiview: true,
        resumeJobId: job.id,
      });
      message.success(
        `已触发任务 ${resumed.jobCode || job.jobCode} 断点续跑（复用已生成阶段，免重复扣费）`,
      );
      await refreshAll();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '断点续跑提交失败');
    } finally {
      setResumingJobId(0);
    }
  };

  const handleEnqueueByStage = async (stage: 'multiview' | 'post') => {
    if (enqueuingStage) return;
    const targetIds =
      stage === 'multiview'
        ? retryTargetsSummary.multiviewIds
        : retryTargetsSummary.postIds;
    if (targetIds.length === 0) {
      message.warning(
        stage === 'multiview'
          ? '当前范围内视频商品多视图均已就绪'
          : '当前范围内暂无多视图已就绪的视频商品，请先补做多视图',
      );
      return;
    }
    setEnqueuingStage(stage);
    try {
      const res = await jdApi.enqueueJdVideoAutoProduce(targetIds, stage);
      setSelectedRowKeys([]);
      if (res.enqueued > 0) {
        message.success(
          stage === 'multiview'
            ? `已将 ${res.enqueued} 个视频商品排入 16:9 多视图生成队列（gpt-image-2）`
            : `已将 ${res.enqueued} 个视频商品排入正式视频生成队列`,
        );
      } else if (res.alreadyRunning > 0) {
        message.info(`所选商品中有 ${res.alreadyRunning} 个已在后台制作中`);
      } else if (stage === 'post' && (res.skippedNoMultiview || 0) > 0) {
        message.info('所选视频商品尚未完成 16:9 多视图生成，请先补做多视图');
      } else {
        message.info(
          stage === 'multiview'
            ? '当前选定视频商品多视图均已就绪'
            : '当前选定视频商品暂无待补做或可重做的槽位',
        );
      }
      await refreshAll();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '排入后台队列失败');
    } finally {
      setEnqueuingStage(null);
    }
  };

  const handleStopAutoProduce = async () => {
    if (stoppingAuto) return;
    setStoppingAuto(true);
    try {
      const res = await jdApi.stopJdVideoAutoProduce();
      message.info(
        res.drained > 0
          ? `已停止排队并清理 ${res.drained} 个待执行任务`
          : '已请求停止视频自动制作队列',
      );
      await refreshAll();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '停止排队失败');
    } finally {
      setStoppingAuto(false);
    }
  };

  const handleExportTable = async () => {
    if (exportingTable) return;
    const selectedIds = selectedRowKeys
      .map((k) => Number(k))
      .filter((n) => Number.isFinite(n) && n > 0);
    const targetAuditStatus =
      track === 'pending_audit'
        ? 'pending'
        : track === 'rejected'
          ? 'rejected'
          : 'approved';
    const selectedSet = new Set(selectedIds);
    const targetItems =
      selectedIds.length > 0
        ? rawItems.filter((r) => selectedSet.has(r.id))
        : filteredItems;
    const matchCount = targetItems.reduce((sum, r) => {
      if (targetAuditStatus === 'pending') return sum + (r.pendingCount || 0);
      if (targetAuditStatus === 'rejected') return sum + (r.rejectedCount || 0);
      return sum + (r.approvedCount || 0);
    }, 0);
    if (matchCount === 0) {
      message.warning(
        targetAuditStatus === 'approved'
          ? '当前选定范围内暂无已过审成片可导出'
          : '当前选定范围内暂无对应状态成片可导出',
      );
      return;
    }
    setExportingTable(true);
    try {
      await jdApi.exportJdContentTableXlsx(
        'video',
        {
          skuPoolIds: selectedIds.length > 0 ? selectedIds : undefined,
          auditStatus: targetAuditStatus,
          startDate: dateRange[0] || undefined,
          endDate: dateRange[1] || undefined,
          catL1: catL1Filter !== 'ALL' ? catL1Filter : undefined,
          catL2: catL2Filter !== 'ALL' ? catL2Filter : undefined,
          catL3: catL3Filter !== 'ALL' ? catL3Filter : undefined,
          maxCount: maxCountFilter > 0 ? maxCountFilter : undefined,
          keyword: appliedKeyword || undefined,
        },
        `京东视频成片表格_${dayjs().format('YYYYMMDD_HHmm')}.xlsx`,
      );
    } finally {
      setExportingTable(false);
    }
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
    { key: 'fulfilled', label: '已过审', count: trackCounts.fulfilled },
    { key: 'rejected', label: '有驳回', count: trackCounts.rejected },
  ];

  const pendingAuditPosts =
    summary?.pendingAuditPosts ?? externalSummary?.pendingAuditPosts ?? 0;

  const renderTrackPrimaryAction = () => {
    const hasSelection = selectedRowKeys.length > 0;
    if (track === 'all') {
      const mvCount = retryTargetsSummary.multiviewIds.length;
      const mvHasFailed = retryTargetsSummary.multiviewFailedCount > 0;
      const mvLabel = hasSelection
        ? mvHasFailed
          ? `多视图重试已选 (${mvCount})`
          : `补做已选多视图 (${mvCount})`
        : mvHasFailed
          ? `多视图重试 / 补做 (${mvCount})`
          : `补做多视图 (${mvCount})`;

      return (
        <Tooltip
          title={
            mvCount === 0
              ? '当前范围内视频商品 16:9 多视图均已就绪'
              : '仅对多视图「待生成/失败」商品生成 16:9 实物档案板（gpt-image-2），不触发正式视频生成'
          }
        >
          <span style={{ display: 'inline-block' }}>
            <Button
              type={mvCount > 0 ? 'primary' : 'default'}
              danger={mvHasFailed}
              icon={<AppstoreOutlined />}
              loading={enqueuingStage === 'multiview'}
              disabled={mvCount === 0 || enqueuingStage !== null}
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => void handleEnqueueByStage('multiview')}
            >
              {mvLabel}
            </Button>
          </span>
        </Tooltip>
      );
    }
    if (track === 'unproduced') {
      const postCount = retryTargetsSummary.postIds.length;
      const mvPendingCount = retryTargetsSummary.multiviewIds.length;
      const postLabel = hasSelection
        ? `正式生视频已选 (${postCount})`
        : `正式生视频 / 补做 (${postCount})`;

      return (
        <Tooltip
          title={
            postCount === 0
              ? mvPendingCount > 0
                ? '请先切至「全部就绪」完成视频商品 16:9 多视图补做后再触发正式视频生成'
                : '当前范围内暂无待制作视频商品'
              : '仅对多视图已就绪的视频商品生成 9:16 首镜与 15s 成片'
          }
        >
          <span style={{ display: 'inline-block' }}>
            <Button
              type={postCount > 0 ? 'primary' : 'default'}
              icon={<ReloadOutlined />}
              loading={enqueuingStage === 'post'}
              disabled={postCount === 0 || enqueuingStage !== null}
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => void handleEnqueueByStage('post')}
            >
              {postLabel}
            </Button>
          </span>
        </Tooltip>
      );
    }
    if (track === 'producing') {
      if (trackCounts.producing === 0) return null;
      return (
        <Button
          danger
          icon={<StopOutlined />}
          loading={stoppingAuto}
          style={{ height: 36, borderRadius: 9 }}
          onClick={() => void handleStopAutoProduce()}
        >
          停止排队 ({trackCounts.producing})
        </Button>
      );
    }
    if (track === 'pending_audit') {
      if (!access.canAuditData) return null;
      return (
        <Button
          type="primary"
          icon={<CheckCircleOutlined />}
          style={{ height: 36, borderRadius: 9 }}
          onClick={() => history.push('/jd/video/audit?from=production')}
        >
          去审核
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
      );
    }
    if (track === 'fulfilled') {
      return (
        <Button
          type="primary"
          icon={<DownloadOutlined />}
          loading={exportingTable}
          style={{ height: 36, borderRadius: 9 }}
          onClick={() => void handleExportTable()}
        >
          {selectedRowKeys.length > 0
            ? `导出表格 (${selectedRowKeys.length})`
            : '导出表格'}
        </Button>
      );
    }
    if (track === 'rejected') {
      const rejPostCount = retryTargetsSummary.postIds.length;
      return (
        <Button
          type="primary"
          icon={<ReloadOutlined />}
          loading={enqueuingStage === 'post'}
          disabled={rejPostCount === 0}
          style={{ height: 36, borderRadius: 9 }}
          onClick={() => void handleEnqueueByStage('post')}
        >
          {hasSelection
            ? `重做已选驳回视频 (${rejPostCount})`
            : `一键重做驳回视频 (${rejPostCount})`}
        </Button>
      );
    }
    return null;
  };

  return (
    <Flex vertical gap={12}>
      <Card
        variant="outlined"
        styles={{ body: { padding: '16px 20px' } }}
        style={{ borderRadius: 12 }}
      >
        {/* 第 1 行：制作池状态胶囊 + 一阶段一动作 */}
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <FilterTabs<ProductionTrackKey>
            value={track}
            showCounts
            items={trackItems}
            onChange={(nextKey) => {
              setTrack(nextKey);
              setSelectedRowKeys([]);
              setCurrentPage(1);
            }}
          />

          <Space wrap size={8}>
            {renderTrackPrimaryAction()}
          </Space>
        </Flex>

        {/* 第 2 行：统一 36px 高度的类目 / 可制数 / 日期范围 / 搜索 / 表卡切换 */}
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
                ...[1, 2, 3, 4, 5].map((n) => {
                  const cnt = maxCountCounts[String(n)];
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
              已就绪 {filteredItems.length.toLocaleString()} 个视频商品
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
                  ? '当前筛选条件下没有就绪待制作的视频商品'
                  : '视频任务池中暂无已采集完成的商品，请先在「任务池」导入并采集商详'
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
              showTotal: (t) => `共 ${t.toLocaleString()} 个就绪视频商品`,
              onChange: (p, ps) => {
                setCurrentPage(p);
                setPageSize(ps);
              },
            }}
            columns={[
              {
                title: '就绪视频商品与商详锚点',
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
                title: '商品类目',
                width: 164,
                render: (_, r) => (
                  <div style={{ lineHeight: 1.4, maxWidth: 150 }}>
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
                  </div>
                ),
              },
              {
                title: '归属日期',
                width: 114,
                render: (_, r) => (
                  <div style={{ lineHeight: 1.4, whiteSpace: 'nowrap' }}>
                    <div style={{ fontSize: 12.5, fontWeight: 600 }}>
                      {r.assignDate || '-'}
                    </div>
                    <Text type="secondary" style={{ fontSize: 11.5 }}>
                      {r.sourceSheet || '视频导表'}
                    </Text>
                  </div>
                ),
              },
              {
                title: '16:9 多视图锚点',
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
                title: '15s 视频成片与重混',
                width: 220,
                render: (_, r) => {
                  const activelyProducing = isJdSkuActivelyProducing(r);
                  const slots = r.items || [];
                  if (slots.length === 0) {
                    if (activelyProducing) {
                      return (
                        <Tag
                          icon={<LoadingOutlined />}
                          style={softToneStyle('blue', token)}
                        >
                          制作中
                        </Tag>
                      );
                    }
                    if (r.multiview?.status === 'failed') {
                      return (
                        <Tooltip title={r.multiview?.error || '多视图生成失败'}>
                          <Tag style={softToneStyle('red', token)}>
                            多视图失败
                          </Tag>
                        </Tooltip>
                      );
                    }
                    return (
                      <Tag style={softToneStyle('neutral', token)}>
                        待 MAGI-2 生成
                      </Tag>
                    );
                  }
                  return (
                    <Space size={4} wrap>
                      {activelyProducing && (
                        <Tag
                          icon={<LoadingOutlined />}
                          style={softToneStyle('blue', token)}
                        >
                          制作中
                        </Tag>
                      )}
                      {slots.map((ct) => (
                        <Button
                          key={ct.id}
                          size="small"
                          icon={<PlayCircleOutlined />}
                          onClick={() => setPreviewItem(ct)}
                        >
                          槽{ct.slotIndex || 1} ({ct.durationSec || 15}s)
                        </Button>
                      ))}
                    </Space>
                  );
                },
              },
              {
                title: '操作',
                width: 148,
                fixed: 'right',
                render: (_, r) => {
                  const jdHref =
                    toSafeHttpUrl(r.productUrl) ||
                    (r.skuId
                      ? `https://item.jd.com/${encodeURIComponent(r.skuId)}.html`
                      : null);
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
                            history.push('/jd/video/audit?from=production')
                          }
                        >
                          去审核
                        </a>
                      ) : jdHref ? (
                        <a
                          href={jdHref}
                          target="_blank"
                          rel="noopener noreferrer"
                          style={{
                            whiteSpace: 'nowrap',
                            color: token.colorTextSecondary,
                          }}
                        >
                          <LinkOutlined /> 原页
                        </a>
                      ) : null}
                    </Space>
                  );
                },
              },
            ]}
          />
        </Card>
      ) : (
        <Row gutter={[14, 14]}>
          {pagedCardItems.map((r) => {
            const stMeta = resolveJdProductionCardStatusMeta(r);
            const mvMeta = getMultiviewStatusMeta(r.multiview);
            return (
              <Col xs={24} sm={12} lg={8} xl={6} key={r.id}>
                <Card
                  hoverable
                  variant="outlined"
                  style={{ borderRadius: 12, height: '100%' }}
                  styles={{ body: { padding: 14 } }}
                  onClick={() => goToDetail(r.id)}
                >
                  <Flex gap={10} align="flex-start">
                    <JdThumb
                      src={buildJdThumbImageUrl(
                        mvMeta.ready ? r.multiview?.url : r.coverUrl,
                      )}
                      width={60}
                      height={60}
                      borderRadius={8}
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
                        {r.skuId} · {mvMeta.label}
                      </Text>
                      <Flex
                        justify="space-between"
                        align="center"
                        style={{ marginTop: 8 }}
                      >
                        <Tag style={softToneStyle(stMeta.tone, token)}>
                          {stMeta.label}
                        </Tag>
                        <Text strong style={{ fontSize: 12 }}>
                          {r.producedCount} / {r.maxCount} 条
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

      {recentJobs.length > 0 && (
        <Card
          size="small"
          variant="outlined"
          style={{ borderRadius: 12 }}
          title="最近视频流水线状态（实时追踪）"
        >
          <Table<JdVideoJobItem>
            rowKey="id"
            size="small"
            dataSource={recentJobs.slice(0, 8)}
            pagination={false}
            columns={[
              { title: '任务编号', dataIndex: 'jobCode', width: 170 },
              { title: 'SKU', dataIndex: 'skuId', width: 130 },
              {
                title: '槽位 / 配音策略',
                width: 210,
                render: (_, j) => (
                  <Space size={4}>
                    <Tag>槽位 {j.slotIndex}</Tag>
                    <Tag color={j.audioMode === 'voiceover' ? 'blue' : 'gold'}>
                      {j.audioMode === 'voiceover' ? '口播字幕' : '纯配乐'}
                    </Tag>
                    {j.voicePoolId ? <Tag>{j.voicePoolId}</Tag> : null}
                  </Space>
                ),
              },
              {
                title: '阶段状态',
                width: 150,
                render: (_, j) => {
                  const meta = JOB_STATUS_META[j.status] || {
                    color: 'default',
                    label: j.status,
                  };
                  return <Tag color={meta.color}>{meta.label}</Tag>;
                },
              },
              {
                title: '成片标题 / 异常',
                render: (_, j) =>
                  j.status === 'FAILED' ? (
                    <Text type="danger" style={{ fontSize: 12 }}>
                      {j.errorMsg}
                    </Text>
                  ) : (
                    <Text style={{ fontSize: 12 }}>{j.title || '-'}</Text>
                  ),
              },
              {
                title: '操作',
                width: 120,
                align: 'right',
                render: (_, j) =>
                  j.status === 'FAILED' ? (
                    <Button
                      size="small"
                      type="link"
                      icon={<ReloadOutlined />}
                      loading={resumingJobId === j.id}
                      onClick={() => void handleResumeVideoJob(j)}
                    >
                      断点续跑
                    </Button>
                  ) : (
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      —
                    </Text>
                  ),
              },
            ]}
          />
        </Card>
      )}

      <JdVideoPreviewRemuxDrawer
        open={Boolean(previewItem)}
        item={previewItem}
        personas={personas}
        onClose={() => setPreviewItem(null)}
        onUpdated={(updated) => setPreviewItem(updated)}
      />
    </Flex>
  );
};
