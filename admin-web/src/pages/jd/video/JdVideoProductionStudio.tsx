import {
  AppstoreOutlined,
  BookOutlined,
  CloudDownloadOutlined,
  CopyOutlined,
  DeleteOutlined,
  DownOutlined,
  EditOutlined,
  LinkOutlined,
  PlusOutlined,
  ReloadOutlined,
  RobotOutlined,
  SafetyCertificateOutlined,
  SearchOutlined,
  SoundOutlined,
  StopOutlined,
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
  Form,
  Input,
  InputNumber,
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
  Upload,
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
import JdWorkspace from '../components/JdWorkspace';
import { partitionCollectedImages } from '../graphic/JdGraphicSplitView';
import {
  buildJdThumbImageUrl,
  JdThumb,
  preloadJdSkuImages,
} from '../graphic/JdSafeImage';
import { JdVideoProductionPoolView } from './JdVideoProductionPoolView';
import { JdVideoSalvagePoolView } from './JdVideoSalvagePoolView';
import {
  JdVideoSkuImportModal,
  type JdVideoSkuImportReceipt,
} from './JdVideoSkuImportModal';

const { Text } = Typography;
const { RangePicker } = DatePicker;

type VideoWorkspaceMode =
  | 'task_pool'
  | 'production_pool'
  | 'salvage_pool'
  | 'voice_pool'
  | 'archive';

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

function getCollectFlow(sku: JdSkuPoolItem): {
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

const JdVideoProductionStudio: React.FC = () => {
  const { token } = theme.useToken();
  const { message, modal } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();

  const [searchParams, setSearchParams] = useSearchParams();
  const searchParamsRef = useRef(searchParams);
  searchParamsRef.current = searchParams;

  const tabParam = searchParams.get('tab');
  const workspaceMode: VideoWorkspaceMode =
    tabParam === 'production'
      ? 'production_pool'
      : tabParam === 'salvage'
        ? 'salvage_pool'
        : tabParam === 'voices'
          ? 'voice_pool'
          : tabParam === 'archive'
            ? 'archive'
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
    const parsed = Number(searchParams.get('maxCount') || '0');
    return parsed >= 1 && parsed <= 5 ? parsed : 0;
  });
  const [keywordInput, setKeywordInput] = useState<string>(() =>
    initialIsTaskPool ? searchParams.get('keyword') || '' : '',
  );
  const [appliedKeyword, setAppliedKeyword] = useState<string>(() =>
    initialIsTaskPool ? searchParams.get('keyword') || '' : '',
  );
  const [currentPage, setCurrentPage] = useState<number>(() => {
    if (!initialIsTaskPool) return 1;
    const parsed = Number(searchParams.get('page') || '1');
    return Number.isFinite(parsed) ? Math.max(parsed, 1) : 1;
  });
  const [pageSize, setPageSize] = useState<number>(() => {
    if (!initialIsTaskPool) return 24;
    const parsed = Number(searchParams.get('pageSize') || '24');
    return parsed >= 12 ? parsed : 24;
  });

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

  const [importOpen, setImportOpen] = useState(false);
  const [importDefaultDate, setImportDefaultDate] = useState<string>('');
  const [importReceipt, setImportReceipt] =
    useState<JdVideoSkuImportReceipt | null>(null);
  const [sopDrawerOpen, setSopDrawerOpen] = useState(false);
  const [skuModalOpen, setSkuModalOpen] = useState(false);
  const [editingSku, setEditingSku] = useState<JdSkuPoolItem | null>(null);
  const [refFiles, setRefFiles] = useState<File[]>([]);
  const [savingSku, setSavingSku] = useState(false);
  const [skuForm] = Form.useForm();

  const [selectedRowKeys, setSelectedRowKeys] = useState<React.Key[]>([]);
  const [collectingId, setCollectingId] = useState<number>(0);
  const [batchCollecting, setBatchCollecting] = useState(false);
  const [batchFiltering, setBatchFiltering] = useState(false);
  const prevCollectDoneRef = useRef<number>(0);
  const prevCollectRunningRef = useRef<boolean>(false);
  const prevFilterDoneRef = useRef<number>(0);
  const prevFilterRunningRef = useRef<boolean>(false);

  const [previewingVoiceId, setPreviewingVoiceId] = useState<string>('');
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const voicePreviewSeqRef = useRef<number>(0);
  const mountedRef = useRef<boolean>(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      audioRef.current?.pause();
      audioRef.current = null;
    };
  }, []);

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
    queryKey: ['jd-video-skus', queryParams],
    queryFn: () => jdApi.listJdVideoSkus(queryParams),
    placeholderData: keepPreviousData,
  });

  const { data: collectJob, refetch: refetchCollectJob } =
    useQuery<JdCollectJobStatus>({
      queryKey: ['jd-video-collect-job'],
      queryFn: () => jdApi.getJdVideoCollectJob(),
      refetchInterval: (q) => (q.state.data?.running ? 2000 : false),
    });

  const { data: filterJob, refetch: refetchFilterJob } =
    useQuery<JdFilterJobStatus>({
      queryKey: ['jd-video-filter-job'],
      queryFn: () => jdApi.getJdVideoFilterJob(),
      refetchInterval: (q) => (q.state.data?.running ? 2000 : false),
    });

  useEffect(() => {
    if (!collectJob) return;
    const doneChanged = collectJob.done !== prevCollectDoneRef.current;
    const justFinished = prevCollectRunningRef.current && !collectJob.running;
    if ((collectJob.running && doneChanged) || justFinished) {
      void refetch();
      if (justFinished) {
        void queryClient.invalidateQueries({
          queryKey: ['jd-video-production-skus'],
        });
        void queryClient.invalidateQueries({
          queryKey: ['jd-video-salvage-skus'],
        });
      }
    }
    prevCollectDoneRef.current = collectJob.done;
    prevCollectRunningRef.current = collectJob.running;
  }, [collectJob, queryClient, refetch]);

  useEffect(() => {
    if (!filterJob) return;
    const doneChanged = filterJob.done !== prevFilterDoneRef.current;
    const justFinished = prevFilterRunningRef.current && !filterJob.running;
    if ((filterJob.running && doneChanged) || justFinished) {
      void refetch();
      if (justFinished) {
        void queryClient.invalidateQueries({
          queryKey: ['jd-video-production-skus'],
        });
        void queryClient.invalidateQueries({
          queryKey: ['jd-video-salvage-skus'],
        });
      }
    }
    prevFilterDoneRef.current = filterJob.done;
    prevFilterRunningRef.current = filterJob.running;
  }, [filterJob, queryClient, refetch]);

  const { data: voicePoolRes } = useQuery({
    queryKey: ['jd-video-voice-pool'],
    queryFn: () => jdApi.getJdVideoVoicePool(),
  });

  const personas = voicePoolRes?.personas || [];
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
      queryClient.invalidateQueries({ queryKey: ['jd-video-skus'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-video-production-skus'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-video-salvage-skus'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-summary', 'video'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-items', 'video'] }),
      refetch(),
    ]);
  };

  const switchWorkspaceMode = (nextMode: VideoWorkspaceMode) => {
    const next = new URLSearchParams();
    if (nextMode === 'production_pool') next.set('tab', 'production');
    else if (nextMode === 'salvage_pool') next.set('tab', 'salvage');
    else if (nextMode === 'voice_pool') next.set('tab', 'voices');
    else if (nextMode === 'archive') next.set('tab', 'archive');
    setSearchParams(next, { replace: true });
  };

  const copyText = async (val: string, label: string) => {
    try {
      await navigator.clipboard.writeText(val);
      message.success(`已复制${label}：${val}`);
    } catch {
      message.info(`${label}：${val}`);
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
    } else if (dateRange[0]) {
      qs.set('assignDate', dateRange[0]);
    }
    history.push(`/jd/video/detail?${qs.toString()}`);
  };

  const openSkuModal = (sku?: JdSkuPoolItem | null) => {
    setEditingSku(sku || null);
    setRefFiles([]);
    if (sku) {
      skuForm.setFieldsValue({
        skuId: sku.skuId,
        assignDate: sku.assignDate
          ? dayjs(sku.assignDate, 'YYYY-MM-DD')
          : dayjs(),
        skuName: sku.skuName,
        catL1: sku.catL1,
        catL2: sku.catL2,
        catL3: sku.catL3,
        maxCount: sku.maxCount || 5,
        price: sku.price || undefined,
        brand: sku.brand,
        productUrl: sku.productUrl,
        mainImagesText: (sku.mainImages || []).join('\n'),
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
      const mainImages = String(values.mainImagesText || '')
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean);
      const saved = await jdApi.saveJdVideoSku({
        id: editingSku?.id,
        bizType: 'video',
        skuId: values.skuId,
        skuName: values.skuName,
        catL1: values.catL1,
        catL2: values.catL2,
        catL3: values.catL3,
        brand: values.brand,
        price: values.price,
        productUrl: values.productUrl,
        assignDate: assignDateStr,
        maxCount: Math.min(5, Math.max(1, Number(values.maxCount || 5))),
        ...(mainImages.length > 0
          ? { mainImages, coverUrl: mainImages[0] }
          : {}),
      });
      if (refFiles.length > 0 && saved?.id) {
        await jdApi.uploadJdVideoSkuRefImages(saved.id, refFiles);
      }
      message.success(
        editingSku ? '视频 SKU 商品信息已更新' : '已新增至独立视频 SKU 池',
      );
      setSkuModalOpen(false);
      await refreshAll();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '保存视频 SKU 失败');
    } finally {
      setSavingSku(false);
    }
  };

  const handleCollectSingle = async (
    sku: JdSkuPoolItem,
    forceRefresh = false,
  ) => {
    setCollectingId(sku.id);
    try {
      await jdApi.collectJdVideoSku(sku.id, forceRefresh);
      message.success(`视频 SKU ${sku.skuId} 商详采集完成`);
      await refreshAll();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '商详采集失败');
    } finally {
      setCollectingId(0);
    }
  };

  const handleBatchCollect = async (collectAllPending = false) => {
    const ids = selectedRowKeys
      .map((k) => Number(k))
      .filter((n) => Number.isFinite(n) && n > 0);
    if (!collectAllPending && ids.length === 0) {
      message.warning('请先勾选需要采集的视频 SKU，或使用「后台采集待采」');
      return;
    }
    setBatchCollecting(true);
    try {
      const res = await jdApi.startJdVideoCollectJob(
        collectAllPending
          ? {
              startDate: dateRange[0] || undefined,
              endDate: dateRange[1] || undefined,
              catL1: catL1Filter !== 'ALL' ? catL1Filter : undefined,
              catL2: catL2Filter !== 'ALL' ? catL2Filter : undefined,
              catL3: catL3Filter !== 'ALL' ? catL3Filter : undefined,
              keyword: appliedKeyword || undefined,
              onlyPending: true,
            }
          : { ids },
      );
      message.success(
        `已启动视频后台批量采集（${res.scopeLabel || '已选SKU'} · 共 ${res.total} 条）`,
      );
      if (!collectAllPending) {
        setSelectedRowKeys([]);
      }
      await refetchCollectJob();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '启动后台采集失败');
    } finally {
      setBatchCollecting(false);
    }
  };

  const handleBatchFilter = async () => {
    const ids = selectedRowKeys
      .map((k) => Number(k))
      .filter((n) => Number.isFinite(n) && n > 0);
    setBatchFiltering(true);
    try {
      const res = await jdApi.startJdVideoFilterJob(
        ids.length > 0
          ? { ids, mode: 'ai', onlyUnfiltered: false }
          : {
              startDate: dateRange[0] || undefined,
              endDate: dateRange[1] || undefined,
              catL1: catL1Filter !== 'ALL' ? catL1Filter : undefined,
              catL2: catL2Filter !== 'ALL' ? catL2Filter : undefined,
              catL3: catL3Filter !== 'ALL' ? catL3Filter : undefined,
              keyword: appliedKeyword || undefined,
              mode: 'ai',
              onlyUnfiltered: true,
            },
      );
      message.success(
        `已启动视频后台 AI 批量筛图（${res.scopeLabel || '已选SKU'} · 共 ${res.total} 条）`,
      );
      if (ids.length > 0) {
        setSelectedRowKeys([]);
      }
      await refetchFilterJob();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '启动后台筛图失败');
    } finally {
      setBatchFiltering(false);
    }
  };

  const handleImported = async (receipt: JdVideoSkuImportReceipt) => {
    setImportReceipt(receipt);
    await refreshAll();
    if (receipt.created + receipt.updated > 0) {
      message.success('已导入独立视频 SKU 池（与图文池物理隔离）');
    }
  };

  const handlePreviewVoice = async (voicePoolId: string) => {
    const seq = ++voicePreviewSeqRef.current;
    setPreviewingVoiceId(voicePoolId);
    try {
      const res = await jdApi.previewJdVideoVoice({ voicePoolId });
      if (!mountedRef.current || seq !== voicePreviewSeqRef.current) return;
      if (res?.audioDataUrl) {
        if (audioRef.current) audioRef.current.pause();
        const player = new Audio(res.audioDataUrl);
        audioRef.current = player;
        void player.play();
      }
      message.success(
        `试听 ${res.voiceName}（${res.engineUsed} · ${res.providerVoiceId}）`,
      );
    } catch (err) {
      if (!mountedRef.current || seq !== voicePreviewSeqRef.current) return;
      message.error(err instanceof Error ? err.message : '音色试听失败');
    } finally {
      if (mountedRef.current && seq === voicePreviewSeqRef.current) {
        setPreviewingVoiceId('');
      }
    }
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

  return (
    <div style={{ padding: '4px 0 24px' }}>
      <Flex vertical gap={12}>
        {/* 顶层切换条：与京东图文完全对齐的轻量无套盒架构 */}
        <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
          <Space wrap size={12}>
            <Segmented
              value={workspaceMode}
              onChange={(v) => switchWorkspaceMode(v as VideoWorkspaceMode)}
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
                { label: '14人音色池', value: 'voice_pool' },
                { label: '成片台账', value: 'archive' },
              ]}
            />
            {workspaceMode === 'voice_pool' ? (
              <Text type="secondary" style={{ fontSize: 12.5 }}>
                MiniMax Speech 2.8 + 豆包 Seed-TTS 2.0 混编 14
                人男女素人音色池，支持同 SKU 5 槽位自动防撞声轮转与 5 秒重压换声
              </Text>
            ) : workspaceMode === 'archive' ? (
              <Text type="secondary" style={{ fontSize: 12.5 }}>
                统一查看、检索与导出已交付的 9:16 京东种草短视频工单与台账
              </Text>
            ) : (
              summary && (
                <Text type="secondary" style={{ fontSize: 12.5 }}>
                  {workspaceMode === 'task_pool'
                    ? `视频独立池：已采就绪 ${summary.collectedSkus} / 总计 ${summary.totalSkus} 个 SKU（与图文池物理隔离 · 多视图就绪 ${summary.multiviewReadySkus ?? 0}）`
                    : workspaceMode === 'salvage_pool'
                      ? `待人工回捞 ${summary.manualSalvageSkus ?? 0} 个视频 SKU（保留全部采集原图，挑图放行即入制作池）`
                      : `就绪商品 ${summary.collectedSkus} 个 · 槽位产出 ${summary.producedPosts} / ${summary.totalSlots} 条 · 已过审 ${summary.approvedPosts}`}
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
          <JdVideoProductionPoolView
            externalSummary={{
              pendingAuditPosts: summary?.pendingAuditPosts,
              scheduleNodes: schedule?.nodes,
            }}
            personas={personas}
            onOpenVoicePool={() => switchWorkspaceMode('voice_pool')}
          />
        ) : workspaceMode === 'salvage_pool' ? (
          <JdVideoSalvagePoolView
            scheduleNodes={schedule?.nodes}
            onChanged={refreshAll}
          />
        ) : workspaceMode === 'archive' ? (
          <JdWorkspace bizType="video" />
        ) : workspaceMode === 'voice_pool' ? (
          <Card
            variant="outlined"
            style={{ borderRadius: 12 }}
            title="14 人男女素人音色池（MiniMax 2.8 + 豆包 Seed-TTS 2.0 双引擎混编）"
            extra={
              <Space size={12}>
                <Badge
                  status={voicePoolRes?.minimaxReady ? 'success' : 'default'}
                  text="Comfly MiniMax 2.8"
                />
                <Badge
                  status={voicePoolRes?.doubaoReady ? 'success' : 'default'}
                  text="豆包 Seed-TTS 2.0"
                />
              </Space>
            }
          >
            <Table
              rowKey="id"
              size="middle"
              dataSource={personas}
              pagination={false}
              columns={[
                { title: '槽位编号', dataIndex: 'id', width: 96 },
                { title: '人设定位', dataIndex: 'name', width: 150 },
                {
                  title: '性别 / 首选引擎',
                  width: 170,
                  render: (_, p) => (
                    <Space size={6}>
                      <Tag color={p.gender === 'male' ? 'blue' : 'magenta'}>
                        {p.gender === 'male' ? '男' : '女'}
                      </Tag>
                      <Tag color="geekblue">
                        {p.preferredEngine === 'doubao'
                          ? '豆包 2.0'
                          : 'MiniMax 2.8'}
                      </Tag>
                    </Space>
                  ),
                },
                { title: '声线风格', dataIndex: 'style', width: 200 },
                { title: '适配类目', dataIndex: 'categoryHint' },
                {
                  title: '试听',
                  width: 100,
                  render: (_, p) => (
                    <Button
                      size="small"
                      icon={<SoundOutlined />}
                      loading={previewingVoiceId === p.id}
                      onClick={() => void handlePreviewVoice(p.id)}
                    >
                      试听
                    </Button>
                  ),
                },
              ]}
            />
          </Card>
        ) : (
          <>
            {importReceipt && (
              <Alert
                type={importReceipt.total > 0 ? 'success' : 'warning'}
                showIcon
                closable={{ onClose: () => setImportReceipt(null) }}
                title={
                  <span>
                    视频日表「<b>{importReceipt.filename}</b>」
                    {importReceipt.assignDate
                      ? `（归属 ${importReceipt.assignDate}）`
                      : ''}
                    已入独立视频 SKU 池：新增 <b>{importReceipt.created}</b> 条，
                    更新 <b>{importReceipt.updated}</b> 条（与图文池物理隔离）。
                  </span>
                }
              />
            )}

            {/* 主控卡片：与京东图文同款双行结构 */}
            <Card
              variant="outlined"
              styles={{ body: { padding: '16px 20px' } }}
              style={{ borderRadius: 12 }}
            >
              {/* 第 1 行：状态胶囊 + 右侧批量采集/新建/导入分配表 */}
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
                  {selectedRowKeys.length > 0 ? (
                    <Button
                      icon={<CloudDownloadOutlined />}
                      loading={batchCollecting}
                      disabled={Boolean(collectJob?.running)}
                      style={{ height: 36, borderRadius: 9 }}
                      onClick={() => void handleBatchCollect(false)}
                    >
                      后台批量采集 ({selectedRowKeys.length})
                    </Button>
                  ) : (
                    <Button
                      icon={<CloudDownloadOutlined />}
                      loading={batchCollecting}
                      disabled={Boolean(collectJob?.running)}
                      style={{ height: 36, borderRadius: 9 }}
                      onClick={() => void handleBatchCollect(true)}
                    >
                      后台采集待采
                    </Button>
                  )}
                  <Button
                    icon={<RobotOutlined />}
                    loading={batchFiltering}
                    disabled={Boolean(filterJob?.running)}
                    style={{ height: 36, borderRadius: 9 }}
                    onClick={() => void handleBatchFilter()}
                  >
                    {selectedRowKeys.length > 0
                      ? `AI 批量筛图 (${selectedRowKeys.length})`
                      : 'AI 筛未筛图'}
                  </Button>
                  <Button
                    icon={<PlusOutlined />}
                    style={{ height: 36, borderRadius: 9 }}
                    onClick={() => openSkuModal(null)}
                  >
                    手工新增 SKU
                  </Button>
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

              {/* 第 2 行：统一 36px 高度的类目、可制数、日期范围与搜索栏 */}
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

            {(collectJob?.running || (collectJob?.total || 0) > 0) && (
              <Alert
                type={
                  collectJob?.running
                    ? 'info'
                    : collectJob?.failed
                      ? 'warning'
                      : 'success'
                }
                showIcon
                title={
                  <Flex justify="space-between" align="center" wrap gap={8}>
                    <span>
                      视频后台商详采集「{collectJob?.scopeLabel || '当前队列'}」：
                      {collectJob?.done || 0}/{collectJob?.total || 0}（成功{' '}
                      {collectJob?.succeeded || 0} · 失败{' '}
                      {collectJob?.failed || 0}）
                      {collectJob?.stopReason
                        ? ` · ${collectJob.stopReason}`
                        : ''}
                    </span>
                    {collectJob?.running && (
                      <Button
                        size="small"
                        danger
                        icon={<StopOutlined />}
                        onClick={() => void jdApi.stopJdVideoCollectJob()}
                      >
                        停止采集
                      </Button>
                    )}
                  </Flex>
                }
                description={
                  collectJob?.running && (collectJob.total || 0) > 0 ? (
                    <Progress
                      percent={Math.round(
                        ((collectJob.done || 0) /
                          Math.max(1, collectJob.total || 1)) *
                          100,
                      )}
                      size="small"
                      style={{ marginTop: 4 }}
                    />
                  ) : undefined
                }
              />
            )}
            {(filterJob?.running || (filterJob?.total || 0) > 0) && (
              <Alert
                type={
                  filterJob?.running
                    ? 'info'
                    : filterJob?.failed
                      ? 'warning'
                      : 'success'
                }
                showIcon
                title={
                  <Flex justify="space-between" align="center" wrap gap={8}>
                    <span>
                      视频后台 AI 筛图「{filterJob?.scopeLabel || '当前队列'}」：
                      {filterJob?.done || 0}/{filterJob?.total || 0}（成功{' '}
                      {filterJob?.succeeded || 0} · 回捞{' '}
                      {filterJob?.salvageCount || 0} · 失败{' '}
                      {filterJob?.failed || 0}）
                      {filterJob?.stopReason
                        ? ` · ${filterJob.stopReason}`
                        : ''}
                    </span>
                    {filterJob?.running && (
                      <Button
                        size="small"
                        danger
                        icon={<StopOutlined />}
                        onClick={() => void jdApi.stopJdVideoFilterJob()}
                      >
                        停止筛图
                      </Button>
                    )}
                  </Flex>
                }
                description={
                  filterJob?.running && (filterJob.total || 0) > 0 ? (
                    <Progress
                      percent={Math.round(
                        ((filterJob.done || 0) /
                          Math.max(1, filterJob.total || 1)) *
                          100,
                      )}
                      size="small"
                      style={{ marginTop: 4 }}
                    />
                  ) : undefined
                }
              />
            )}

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
                        ? '当前筛选条件下没有匹配的视频 SKU，可点击「重置」查看全部'
                        : '暂未导入京东视频专属 SKU 分配表（与图文池物理隔离）'
                    }
                  />
                  {!hasFilter && (
                    <>
                      <Steps
                        size="small"
                        style={{ maxWidth: 680, width: '100%' }}
                        items={[
                          {
                            title: '1. 导入视频 SKU 表',
                            description: '独立入池与 1~5 条视频配额控制',
                          },
                          {
                            title: '2. 采图 AI 筛图与多视图',
                            description: '生成 16:9 纯白无字净锚点',
                          },
                          {
                            title: '3. MAGI-2 15s 与 5 秒重混',
                            description: '9:16 直出、口播/纯配乐切换及审核',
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
                    showTotal: (t) => `共 ${t.toLocaleString()} 个视频 SKU`,
                    onChange: (p, ps) => {
                      setCurrentPage(p);
                      setPageSize(ps);
                    },
                  }}
                  columns={[
                    {
                      title: '商品信息（视频独立池）',
                      width: 264,
                      render: (_, r) => {
                        const displayTitle = r.collectedTitle || r.skuName;
                        return (
                          <Flex gap={10} align="center">
                            <JdThumb
                              src={buildJdThumbImageUrl(
                                r.coverUrl || r.mainImages?.[0],
                              )}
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
                                  onClick={() => goToDetail(r.id, r)}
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
                            {r.sourceSheet || '视频导表'}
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
                        return (
                          <Flex
                            align="center"
                            gap={6}
                            style={{ whiteSpace: 'nowrap' }}
                          >
                            <Tag style={softToneStyle(c.tone, token)}>
                              {c.label}
                            </Tag>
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
                                : '采集与工坊'}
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
                                          label: '移除该视频 SKU',
                                          danger: true,
                                          onClick: () => {
                                            modal.confirm({
                                              title:
                                                '确认从视频采集池移除该 SKU？',
                                              content:
                                                r.collectedTitle || r.skuName,
                                              okText: '确认移除',
                                              okButtonProps: { danger: true },
                                              onOk: async () => {
                                                await jdApi.deleteJdVideoSku(
                                                  r.id,
                                                );
                                                message.success(
                                                  '已从视频采集池移除',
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
                        onClick={() => goToDetail(r.id, r)}
                      >
                        <Flex gap={10} align="flex-start">
                          <JdThumb
                            src={buildJdThumbImageUrl(
                              r.coverUrl || r.mainImages?.[0],
                            )}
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

      {/* 导入视频 SKU 分配表（含干跑预览与每日归属选择） */}
      <JdVideoSkuImportModal
        open={importOpen}
        defaultAssignDate={importDefaultDate || dateRange[0] || undefined}
        effectiveAnchorDate={schedule?.effectiveAnchorDate}
        onClose={() => {
          setImportOpen(false);
          setImportDefaultDate('');
        }}
        onImported={(receipt) => void handleImported(receipt)}
      />

      {/* 新增 / 编辑视频 SKU 弹窗（同款表单布局 + 本地传图） */}
      <Modal
        centered
        width={580}
        title={
          editingSku
            ? `编辑视频 SKU 信息 · ${editingSku.skuId}`
            : '新增京东视频 SKU（独立池）'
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
            rules={[{ required: true, message: '请输入商品名称' }]}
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
          <Form.Item name="mainImagesText" label="商品主图 URL（可选，每行一条）">
            <Input.TextArea rows={2} placeholder="填写或上传本地参考图后自动标为手工建档可用" />
          </Form.Item>
          <div>
            <Text type="secondary" style={{ fontSize: 12 }}>
              或本地上传高清白底/实拍参考图（JPG/PNG/WEBP）：
            </Text>
            <div style={{ marginTop: 6 }}>
              <Upload
                multiple
                accept=".jpg,.jpeg,.png,.webp"
                beforeUpload={(file) => {
                  setRefFiles((prev) => [...prev, file]);
                  return false;
                }}
                onChange={({ fileList }) => {
                  const keepNames = new Set(fileList.map((f) => f.name));
                  setRefFiles((prev) =>
                    prev.filter((f) => keepNames.has(f.name)),
                  );
                }}
                onRemove={(file) =>
                  setRefFiles((prev) =>
                    prev.filter((f) => f.name !== file.name),
                  )
                }
                fileList={refFiles.map((f, idx) => ({
                  uid: `${idx}-${f.name}`,
                  name: f.name,
                  status: 'done',
                }))}
              >
                <Button icon={<UploadOutlined />}>选择本地参考图</Button>
              </Upload>
            </div>
          </div>
        </Form>
      </Modal>

      {/* 视频 SOP 规范速查抽屉 */}
      <Drawer
        title="京东商品种草短视频项目执行 SOP 速查"
        size={620}
        open={sopDrawerOpen}
        onClose={() => setSopDrawerOpen(false)}
      >
        <Flex vertical gap={14}>
          <Alert
            type="info"
            showIcon
            icon={<SafetyCertificateOutlined />}
            title="核心交付规格：9:16 竖版 1080×1920（14～15s 甜区）· MAGI-2 时间轴直出 + 双模式音画"
          />
          <Descriptions bordered size="small" column={1}>
            <Descriptions.Item label="SKU 物理隔离">
              视频与图文 SKU 池完全独立、互不互通；1 个视频 SKU 最多产 5 条，同品
              5 槽位场景、人设与素人音色自动防碰撞。
            </Descriptions.Item>
            <Descriptions.Item label="9:16 小黄车安全区">
              底部 20% 预留给京东商品挂载卡与交互栏，主体示范落在垂直 18%～76%；口播硬字幕与安全花字统一压制在
              Y≈1440px。
            </Descriptions.Item>
            <Descriptions.Item label="真实感与防穿帮">
              缺背面视角锁定正面至 45°
              绝不强行转身；真人口播为画外音解说，镜头人物保持闭唇自然状态；严禁模型内生水印与字幕。
            </Descriptions.Item>
            <Descriptions.Item label="口播与 5 秒重混">
              15s 口播卡死 52～62 字，禁止直播叫卖腔与 9
              层违禁词；生成后保留纯净裸片支持 5 秒零视频算力换声、改词与切纯配乐模式。
            </Descriptions.Item>
          </Descriptions>
        </Flex>
      </Drawer>
    </div>
  );
};

export default JdVideoProductionStudio;
