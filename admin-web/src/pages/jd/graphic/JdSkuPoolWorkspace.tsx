import {
  AppstoreOutlined,
  BookOutlined,
  CheckCircleOutlined,
  CloudDownloadOutlined,
  CopyOutlined,
  DeleteOutlined,
  DownOutlined,
  EditOutlined,
  LinkOutlined,
  PictureOutlined,
  PlusOutlined,
  ReloadOutlined,
  RetweetOutlined,
  SafetyCertificateOutlined,
  SearchOutlined,
  StopOutlined,
  UnorderedListOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { history, useAccess } from '@umijs/max';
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
  Image,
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
  theme,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { FilterTabs } from '@/components/FilterTabs';
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import type {
  JdCollectJobStatus,
  JdSkuPoolItem,
} from '@/services/manage/types';
import JdWorkspace from '../components/JdWorkspace';
import { JdSkuImportModal, type JdSkuImportReceipt } from './JdSkuImportModal';
import { JdWanbangModal } from './JdWanbangModal';

const { Text } = Typography;
const { RangePicker } = DatePicker;

type SkuTrackKey =
  | 'all'
  | 'pending_collect'
  | 'collected'
  | 'partial'
  | 'full'
  | 'risk_or_rejected';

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
  if (sku.collectStatus === 'success') {
    return { label: '商详 已采集', tone: 'green' };
  }
  if (sku.collectStatus === 'manual') {
    return { label: '人工 已建档', tone: 'blue' };
  }
  if (sku.collectStatus === 'failed') {
    return { label: '采集 异常', tone: 'red' };
  }
  return { label: '商详 待采集', tone: 'gold' };
}

export const JdSkuPoolWorkspace: React.FC = () => {
  const { token } = theme.useToken();
  const { message, modal } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();

  const [workspaceMode, setWorkspaceMode] = useState<'sku_list' | 'ledger'>(
    'sku_list',
  );
  const [viewMode, setViewMode] = useState<'table' | 'card'>('table');
  const [track, setTrack] = useState<SkuTrackKey>('all');
  const [dateRange, setDateRange] = useState<[string, string]>(() => {
    if (typeof window === 'undefined') return ['', ''];
    const sp = new URLSearchParams(window.location.search);
    const sd = sp.get('startDate') || '';
    const ed = sp.get('endDate') || '';
    return sd && ed ? [sd, ed] : sd ? [sd, sd] : ['', ''];
  });
  const [catL1Filter, setCatL1Filter] = useState<string>('ALL');
  const [skillClusterFilter, setSkillClusterFilter] = useState<string>('ALL');
  const [catL3Filter, setCatL3Filter] = useState<string>('ALL');
  const [maxCountFilter, setMaxCountFilter] = useState<number>(0);
  const [keywordInput, setKeywordInput] = useState<string>('');
  const [appliedKeyword, setAppliedKeyword] = useState<string>('');
  const [currentPage, setCurrentPage] = useState(1);
  const [pageSize, setPageSize] = useState(24);
  const [selectedRowKeys, setSelectedRowKeys] = useState<React.Key[]>([]);

  // 导入、万邦、编辑 SKU 与 SOP 弹窗状态
  const [importOpen, setImportOpen] = useState(false);
  const [importDefaultDate, setImportDefaultDate] = useState<string>('');
  const [importReceipt, setImportReceipt] = useState<JdSkuImportReceipt | null>(
    null,
  );
  const [wanbangOpen, setWanbangOpen] = useState(false);
  const [sopDrawerOpen, setSopDrawerOpen] = useState(false);
  const [skuModalOpen, setSkuModalOpen] = useState(false);
  const [editingSku, setEditingSku] = useState<JdSkuPoolItem | null>(null);
  const [savingSku, setSavingSku] = useState(false);
  const [skuForm] = Form.useForm();

  // 单条采集 & 服务端后台批量采集状态
  const [collectingId, setCollectingId] = useState<number>(0);
  const [shufflingQuota, setShufflingQuota] = useState(false);
  const [jobAlertDismissed, setJobAlertDismissed] = useState(false);
  const prevJobDoneRef = useRef<number>(0);
  const prevJobRunningRef = useRef<boolean>(false);

  const trackParams = useMemo(() => {
    switch (track) {
      case 'pending_collect':
        return { progress: 'pending_collect' };
      case 'collected':
        return { progress: 'collected' };
      case 'partial':
        return { progress: 'partial' };
      case 'full':
        return { progress: 'full' };
      case 'risk_or_rejected':
        return { progress: 'risk_or_rejected' };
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
      skillCluster:
        skillClusterFilter !== 'ALL' ? skillClusterFilter : undefined,
      catL3: catL3Filter !== 'ALL' ? catL3Filter : undefined,
      maxCount: maxCountFilter > 0 ? maxCountFilter : undefined,
      keyword: appliedKeyword || undefined,
    }),
    [
      trackParams,
      dateRange,
      catL1Filter,
      skillClusterFilter,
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

  const { data: wanbangStatus } = useQuery({
    queryKey: ['jd-graphic-wanbang'],
    queryFn: () => jdApi.getWanbangConfig(),
  });

  const { data: collectJob, refetch: refetchCollectJob } =
    useQuery<JdCollectJobStatus>({
      queryKey: ['jd-graphic-collect-job'],
      queryFn: () => jdApi.getJdCollectJob(),
      refetchInterval: (q) => (q.state.data?.running ? 2000 : false),
    });

  useEffect(() => {
    if (!collectJob) return;
    if (collectJob.running && jobAlertDismissed) {
      setJobAlertDismissed(false);
    }
    const doneChanged = collectJob.done !== prevJobDoneRef.current;
    const justFinished = prevJobRunningRef.current && !collectJob.running;
    if ((collectJob.running && doneChanged) || justFinished) {
      void refetch();
    }
    prevJobDoneRef.current = collectJob.done;
    prevJobRunningRef.current = collectJob.running;
  }, [collectJob, jobAlertDismissed, refetch]);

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
  const catL3Options = poolData?.categories?.catL3 || [];
  const catL1Counts = poolData?.categoryCounts?.catL1 || {};
  const catL3Counts = poolData?.categoryCounts?.catL3 || {};
  const maxCountCounts = poolData?.categoryCounts?.maxCount || {};
  const skillClusterOptions = poolData?.skillClusters || [];
  const activeSkillClusterLabel =
    skillClusterOptions.find((c) => c.key === skillClusterFilter)?.label ||
    skillClusterFilter;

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
    skillClusterFilter !== 'ALL' ||
    catL3Filter !== 'ALL' ||
    maxCountFilter > 0 ||
    Boolean(appliedKeyword);

  const resetFilters = () => {
    setTrack('all');
    setDateRange(['', '']);
    setCatL1Filter('ALL');
    setSkillClusterFilter('ALL');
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
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-wanbang'] }),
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

  const startBackgroundCollectJob = async (payload: {
    ids?: number[];
    assignDate?: string;
    startDate?: string;
    endDate?: string;
    catL1?: string;
    skillCluster?: string;
    presetScope?: string;
    catL3?: string;
    keyword?: string;
    limit?: number;
    perCategoryTarget?: number;
    minCategoryPoolSize?: number;
  }) => {
    try {
      setJobAlertDismissed(false);
      await jdApi.startJdCollectJob({
        ...payload,
        onlyPending: true,
        concurrency: 5,
        maxAttempts: 10,
      });
      await refetchCollectJob();
      message.success(
        '已启动服务端后台批量采集（最优并发 5 · 失败自动重试最多 10 次，主图按 800×800 高清校验）',
      );
    } catch (err) {
      message.error(
        err instanceof Error ? err.message : '启动后台批量采集失败',
      );
    }
  };

  const handleBatchCollectClick = async () => {
    if (collectJob?.running) {
      message.info('当前已有批量采集任务在后台运行');
      return;
    }
    const selectedSet = new Set(selectedRowKeys.map(Number));
    if (selectedSet.size > 0) {
      const ids = Array.from(selectedSet);
      setSelectedRowKeys([]);
      await startBackgroundCollectJob({ ids });
      return;
    }

    const pendingTargets = skus.filter(
      (s) => s.collectStatus !== 'success' && s.collectStatus !== 'manual',
    );
    if (pendingTargets.length === 0) {
      message.info('当前筛选范围内没有需要采集的待采 SKU');
      return;
    }

    const filterPayload = {
      startDate: dateRange[0] || undefined,
      endDate: dateRange[1] || undefined,
      catL1: catL1Filter !== 'ALL' ? catL1Filter : undefined,
      skillCluster:
        skillClusterFilter !== 'ALL' ? skillClusterFilter : undefined,
      catL3: catL3Filter !== 'ALL' ? catL3Filter : undefined,
      keyword: appliedKeyword || undefined,
    };

    if (pendingTargets.length <= 20) {
      await startBackgroundCollectJob(filterPayload);
      return;
    }

    const isWholePoolScope =
      catL3Filter === 'ALL' &&
      skillClusterFilter === 'ALL' &&
      catL1Filter === 'ALL' &&
      !dateRange[0] &&
      !dateRange[1] &&
      !appliedKeyword;

    if (isWholePoolScope) {
      modal.confirm({
        title: '头部大类目定量采集（每类满 100 条有图）',
        content:
          '测试阶段无需全量抓取：系统将仅针对池内 ≥250 条的头部主力三级类目，自动补齐至每类 100 个有效高清有图商品（已达标类目自动跳过，失败或无图商品自动顺延替补）。',
        okText: '头部大类目各采满 100 条有图',
        cancelText: '取消',
        onOk: () =>
          startBackgroundCollectJob({
            presetScope: 'head_100_with_images',
          }),
      });
      return;
    }

    const scopeDesc =
      catL3Filter !== 'ALL'
        ? `三级类目「${catL3Filter}」`
        : skillClusterFilter !== 'ALL'
          ? `技能簇「${activeSkillClusterLabel}」`
          : catL1Filter !== 'ALL'
            ? `一级类目「${catL1Filter}」`
            : dateRange[0] && dateRange[1]
              ? `日期「${dateRange[0]} ~ ${dateRange[1]}」`
              : '当前筛选范围';

    const capAt100 = pendingTargets.length > 100;
    modal.confirm({
      title: capAt100 ? '定量采满每类 100 条有图商品' : '启动后台批量商详采集',
      content: capAt100
        ? `${scopeDesc}下当前有 ${pendingTargets.length} 条待采 SKU，测试阶段默认将各三级类目补齐至 100 个有效有图商品后自动停止（单条失败最多重试 10 次，无图自动替补）。`
        : `确定为${scopeDesc}下共 ${pendingTargets.length} 条待采 SKU 启动后台并发采集？（单条失败最多重试 10 次，自动将主图规范为清晰 800×800）`,
      okText: capAt100
        ? '立即每类采满 100 条有图'
        : `立即采集 ${pendingTargets.length} 条`,
      cancelText: '取消',
      onOk: () =>
        startBackgroundCollectJob(
          capAt100
            ? { ...filterPayload, perCategoryTarget: 100 }
            : filterPayload,
        ),
    });
  };

  const handleShuffleQuotaClick = () => {
    const selectedSet = new Set(selectedRowKeys.map(Number));
    const hasSelected = selectedSet.size > 0;
    const countLabel = hasSelected
      ? `已勾选 ${selectedSet.size} 个 SKU`
      : `当前筛选范围 ${skus.length.toLocaleString()} 个 SKU`;
    modal.confirm({
      title: '灰度乱序分配可制作条数（1~5 条）',
      content: `将为${countLabel}按三级类目分层均衡、Fisher-Yates 真乱序分配 1~5 条可制作配额，方便后续灰度对比不同篇数投放效果（已产出成片数量大于随机值的 SKU 将自动保底不缩减）。`,
      okText: '立即乱序分配',
      cancelText: '取消',
      onOk: async () => {
        setShufflingQuota(true);
        try {
          const res = await jdApi.shuffleJdSkuMaxCount(
            hasSelected
              ? {
                  ids: Array.from(selectedSet),
                  minCount: 1,
                  maxCount: 5,
                }
              : {
                  startDate: dateRange[0] || undefined,
                  endDate: dateRange[1] || undefined,
                  catL1: catL1Filter !== 'ALL' ? catL1Filter : undefined,
                  skillCluster:
                    skillClusterFilter !== 'ALL'
                      ? skillClusterFilter
                      : undefined,
                  catL3: catL3Filter !== 'ALL' ? catL3Filter : undefined,
                  keyword: appliedKeyword || undefined,
                  minCount: 1,
                  maxCount: 5,
                },
          );
          if (hasSelected) {
            setSelectedRowKeys([]);
          }
          const d = res.distribution || {};
          message.success(
            `已乱序更新 ${res.updated} 条（总槽位 ${res.totalSlots}：1条=${d['1'] || 0}、2条=${d['2'] || 0}、3条=${d['3'] || 0}、4条=${d['4'] || 0}、5条=${d['5'] || 0}）`,
          );
          await refreshAll();
        } catch (err) {
          message.error(
            err instanceof Error ? err.message : '乱序分配可制作条数失败',
          );
        } finally {
          setShufflingQuota(false);
        }
      },
    });
  };

  const handleImported = async (receipt: JdSkuImportReceipt) => {
    setImportReceipt(receipt);
    const freshData = await jdApi.listJdSkus({});
    await queryClient.invalidateQueries({ queryKey: ['jd-graphic-skus'] });
    if (receipt.autoCollectPending) {
      const pendingTargets = (freshData.items || [])
        .filter(
          (s) => s.collectStatus !== 'success' && s.collectStatus !== 'manual',
        )
        .slice(0, 10);
      if (pendingTargets.length > 0) {
        await startBackgroundCollectJob({
          ids: pendingTargets.map((s) => s.id),
        });
      }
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

  const goToDetail = (skuId: number) => {
    const qs = new URLSearchParams({ id: String(skuId) });
    if (dateRange[0]) qs.set('assignDate', dateRange[0]);
    history.push(`/jd/graphic/detail?${qs.toString()}`);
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
    { key: 'partial', label: '制作中', count: summary?.partialSkus },
    { key: 'full', label: '已满额', count: summary?.fullSkus },
    {
      key: 'risk_or_rejected',
      label: '风险与打回',
      count: summary?.riskOrRejectedSkus,
    },
  ];

  const pagedCardSkus = useMemo(() => {
    const start = (currentPage - 1) * pageSize;
    return skus.slice(start, start + pageSize);
  }, [skus, currentPage, pageSize]);

  const totalPendingCollect = summary?.pendingCollectSkus ?? 0;

  return (
    <div style={{ padding: '4px 0 24px' }}>
      <Flex vertical gap={12}>
        {/* 顶层轻量模式切换条 */}
        <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
          <Space wrap size={12}>
            <Segmented
              value={workspaceMode}
              onChange={(v) => setWorkspaceMode(v as 'sku_list' | 'ledger')}
              options={[
                { label: 'SKU 采集与任务池', value: 'sku_list' },
                { label: '全量稿件台账', value: 'ledger' },
              ]}
            />
            {summary && (
              <Text type="secondary" style={{ fontSize: 12.5 }}>
                槽位产出 {summary.producedPosts} / {summary.totalSlots} 条 ·
                已过审 {summary.approvedPosts}（优质 {summary.excellentPosts}）
              </Text>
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

        {workspaceMode === 'ledger' ? (
          <JdWorkspace bizType="graphic" />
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
                      。
                    </span>
                    {totalPendingCollect > 0 && !collectJob?.running && (
                      <Button
                        size="small"
                        type="primary"
                        ghost
                        icon={<CloudDownloadOutlined />}
                        onClick={() =>
                          void startBackgroundCollectJob({
                            assignDate: importReceipt.assignDate || undefined,
                            limit: 20,
                          })
                        }
                      >
                        立即采集待采 SKU（前 20 条）
                      </Button>
                    )}
                  </Flex>
                }
              />
            )}

            {/* 服务端后台批量采集实时进度反馈条 */}
            {collectJob && collectJob.total > 0 && !jobAlertDismissed && (
              <Alert
                type={
                  collectJob.running
                    ? 'info'
                    : collectJob.failed > 0 || collectJob.stopReason
                      ? 'warning'
                      : 'success'
                }
                showIcon
                closable={
                  collectJob.running
                    ? false
                    : { onClose: () => setJobAlertDismissed(true) }
                }
                title={
                  <Flex justify="space-between" align="center" wrap gap={10}>
                    <span>
                      {collectJob.running
                        ? `后台采集「${collectJob.scopeLabel}」中（${collectJob.done} / ${collectJob.total} · 成功 ${collectJob.succeeded} · 失败 ${collectJob.failed}${collectJob.concurrency ? ` · 并发 ${collectJob.concurrency}` : ''}${collectJob.totalRetries ? ` · 重试 ${collectJob.totalRetries} 次` : ''}）${collectJob.currentSkus?.length ? ` · 当前：${collectJob.currentSkus.slice(0, 2).join(', ')}` : ''}`
                        : `批量采集「${collectJob.scopeLabel}」已结束：成功 ${collectJob.succeeded} 条（重试救活 ${collectJob.retriedPass ?? 0} 条），失败 ${collectJob.failed} 条（失败项已自动隐藏并记入工作台每日统计）${collectJob.stopReason ? `（${collectJob.stopReason}）` : ''}`}
                    </span>
                    <Space size={8}>
                      {collectJob.running && (
                        <Button
                          size="small"
                          danger
                          icon={<StopOutlined />}
                          onClick={() => {
                            void jdApi
                              .stopJdCollectJob()
                              .then(() => refetchCollectJob());
                          }}
                        >
                          停止采集
                        </Button>
                      )}
                      {!collectJob.running &&
                        (collectJob.failures?.length ?? 0) > 0 &&
                        !wanbangStatus?.configured && (
                          <Button
                            size="small"
                            type="primary"
                            onClick={() => setWanbangOpen(true)}
                          >
                            配置万邦凭据
                          </Button>
                        )}
                    </Space>
                  </Flex>
                }
                description={
                  <Flex vertical gap={6}>
                    <Progress
                      percent={Math.round(
                        ((collectJob.done || 0) /
                          Math.max(1, collectJob.total)) *
                          100,
                      )}
                      size="small"
                      status={collectJob.running ? 'active' : 'normal'}
                    />
                    {(collectJob.failures?.length ?? 0) > 0 && (
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        失败样例：{collectJob.failures?.[0]?.skuId} —{' '}
                        {collectJob.failures?.[0]?.error}
                      </Text>
                    )}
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
                  <Button
                    icon={<CloudDownloadOutlined />}
                    loading={Boolean(collectJob?.running)}
                    style={{ height: 36, borderRadius: 9 }}
                    onClick={() => void handleBatchCollectClick()}
                  >
                    {collectJob?.running
                      ? `后台采集中 (${collectJob.done}/${collectJob.total})`
                      : selectedRowKeys.length > 0
                        ? `采集已选 (${selectedRowKeys.length})`
                        : '批量采集商详'}
                  </Button>
                  <Button
                    icon={<RetweetOutlined />}
                    loading={shufflingQuota}
                    style={{ height: 36, borderRadius: 9 }}
                    onClick={handleShuffleQuotaClick}
                  >
                    {selectedRowKeys.length > 0
                      ? `乱序已选 (${selectedRowKeys.length})`
                      : '乱序 1~5 条'}
                  </Button>
                  <Button
                    icon={<CheckCircleOutlined />}
                    style={{ height: 36, borderRadius: 9 }}
                    onClick={() => history.push('/jd/graphic/audit')}
                  >
                    审核
                    {(summary?.pendingAuditPosts ?? 0) > 0 && (
                      <Badge
                        count={summary?.pendingAuditPosts}
                        overflowCount={999}
                        style={{
                          marginLeft: 6,
                          backgroundColor: token.colorWarning,
                        }}
                      />
                    )}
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
                      setSkillClusterFilter('ALL');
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
                    style={{ width: 206, height: 36 }}
                    value={skillClusterFilter}
                    onChange={(v) => {
                      setSkillClusterFilter(v);
                      setCatL3Filter('ALL');
                      setCurrentPage(1);
                    }}
                    options={[
                      { label: '全部训练技能簇', value: 'ALL' },
                      ...skillClusterOptions.map((c) => ({
                        label: `${c.label} (${c.total})`,
                        value: c.key,
                      })),
                    ]}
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
                            {r.coverUrl ? (
                              <Image
                                src={buildJdImageUrl(r.coverUrl)}
                                alt={displayTitle}
                                width={36}
                                height={36}
                                preview={false}
                                style={{
                                  borderRadius: 6,
                                  objectFit: 'cover',
                                  border: `1px solid ${token.colorBorderSecondary}`,
                                  flexShrink: 0,
                                }}
                              />
                            ) : (
                              <div
                                style={{
                                  width: 36,
                                  height: 36,
                                  borderRadius: 6,
                                  background: '#f8fafc',
                                  border: '1px solid #e2e8f0',
                                  color: '#94a3b8',
                                  display: 'flex',
                                  alignItems: 'center',
                                  justifyContent: 'center',
                                  flexShrink: 0,
                                }}
                              >
                                <PictureOutlined style={{ fontSize: 16 }} />
                              </div>
                            )}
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
                      title: '可制作 / 产出',
                      width: 98,
                      render: (_, r) => (
                        <div style={{ whiteSpace: 'nowrap' }}>
                          <Text strong style={{ whiteSpace: 'nowrap' }}>
                            {r.producedCount} / {r.maxCount} 条
                          </Text>
                          <div
                            style={{
                              width: 64,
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
                                background:
                                  r.producedCount >= r.maxCount
                                    ? '#16a34a'
                                    : '#2563eb',
                              }}
                            />
                          </div>
                        </div>
                      ),
                    },
                    {
                      title: '商详采集',
                      width: 128,
                      render: (_, r) => {
                        const c = getCollectFlow(r);
                        const imgCount =
                          (r.mainImages?.length || 0) +
                          (r.skuImages?.length || 0);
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
                      title: '成片与定级',
                      width: 112,
                      render: (_, r) => {
                        if (r.producedCount === 0) {
                          return (
                            <Tag style={softToneStyle('neutral', token)}>
                              成片 待制作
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
                              onClick={() => goToDetail(r.id)}
                            >
                              采集画廊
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
                        onClick={() => goToDetail(r.id)}
                      >
                        <Flex gap={10} align="flex-start">
                          {r.coverUrl ? (
                            <img
                              src={buildJdImageUrl(r.coverUrl)}
                              alt={r.skuName}
                              style={{
                                width: 56,
                                height: 56,
                                borderRadius: 8,
                                objectFit: 'cover',
                                flexShrink: 0,
                              }}
                            />
                          ) : (
                            <div
                              style={{
                                width: 56,
                                height: 56,
                                borderRadius: 8,
                                background: '#f8fafc',
                                border: '1px dashed #cbd5e1',
                                display: 'flex',
                                alignItems: 'center',
                                justifyContent: 'center',
                                fontSize: 11,
                                color: '#64748b',
                                flexShrink: 0,
                              }}
                            >
                              待采集
                            </div>
                          )}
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
                                {r.producedCount}/{r.maxCount} 条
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

      {/* 万邦采集凭据配置与连通测试弹窗 */}
      <JdWanbangModal
        open={wanbangOpen}
        status={wanbangStatus}
        defaultTestSku={skus[0]?.skuId || '100007751145'}
        onClose={() => setWanbangOpen(false)}
        onSaved={() => void refreshAll()}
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
