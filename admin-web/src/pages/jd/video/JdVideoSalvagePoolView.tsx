import {
  AppstoreOutlined,
  CheckOutlined,
  DeleteOutlined,
  ExclamationCircleOutlined,
  LinkOutlined,
  PictureOutlined,
  ReloadOutlined,
  SearchOutlined,
  ToolOutlined,
} from '@ant-design/icons';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { history, useAccess, useSearchParams } from '@umijs/max';
import {
  App,
  Button,
  Card,
  DatePicker,
  Empty,
  Flex,
  Image,
  Input,
  Select,
  Space,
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
import type { JdSkuPoolItem } from '@/services/manage/types';
import { toSafeHttpUrl } from '@/utils/safeUrl';
import { partitionCollectedImages } from '../graphic/JdGraphicSplitView';
import {
  buildJdThumbImageUrl,
  JD_IMAGE_FALLBACK_DATA_URI,
  JdThumb,
} from '../graphic/JdSafeImage';
import {
  filterJdSalvageItemsBySource,
  isJdImageFilterSalvage,
  isJdMultiviewFailedSalvage,
  type JdSalvageSourceFilter,
  normalizeJdSalvageSourceFilter,
  resolveJdSalvageQuickTargets,
} from '../graphic/jdSalvageHelpers';
import { buildCleanJdSpecRows } from '../graphic/jdSkuSpecCleaner';

const { Text } = Typography;
const { RangePicker } = DatePicker;

interface JdVideoSalvagePoolViewProps {
  scheduleNodes?: Array<{ label: string; startDate: string; endDate: string }>;
  onChanged?: () => void | Promise<void>;
}

/**
 * 京东视频「人工回捞池」视图：
 * 集中展示 AI 视觉筛图零匹配的商品，完整保留原始采集图供人工进入详情画廊复核挑图或放弃删除。
 */
export const JdVideoSalvagePoolView: React.FC<JdVideoSalvagePoolViewProps> = ({
  scheduleNodes,
  onChanged,
}) => {
  const { token } = theme.useToken();
  const { message, modal } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();

  const [searchParams, setSearchParams] = useSearchParams();
  const searchParamsRef = useRef(searchParams);
  searchParamsRef.current = searchParams;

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
  const [keywordInput, setKeywordInput] = useState<string>(
    () => searchParams.get('keyword') || '',
  );
  const [appliedKeyword, setAppliedKeyword] = useState<string>(
    () => searchParams.get('keyword') || '',
  );
  const [sourceFilter, setSourceFilter] = useState<JdSalvageSourceFilter>(() =>
    normalizeJdSalvageSourceFilter(searchParams.get('source')),
  );
  const [selectedRowKeys, setSelectedRowKeys] = useState<React.Key[]>([]);
  const [deletingBatch, setDeletingBatch] = useState(false);
  const [enqueuingMultiview, setEnqueuingMultiview] = useState(false);
  const [acceptingId, setAcceptingId] = useState<number | null>(null);

  useEffect(() => {
    const next = new URLSearchParams();
    next.set('tab', 'salvage');
    if (sourceFilter !== 'all') next.set('source', sourceFilter);
    if (dateRange[0]) next.set('startDate', dateRange[0]);
    if (dateRange[1]) next.set('endDate', dateRange[1]);
    if (catL1Filter !== 'ALL') next.set('catL1', catL1Filter);
    if (catL2Filter !== 'ALL') next.set('catL2', catL2Filter);
    if (catL3Filter !== 'ALL') next.set('catL3', catL3Filter);
    if (appliedKeyword) next.set('keyword', appliedKeyword);
    if (next.toString() !== searchParamsRef.current.toString()) {
      setSearchParams(next, { replace: true });
    }
  }, [
    sourceFilter,
    dateRange,
    catL1Filter,
    catL2Filter,
    catL3Filter,
    appliedKeyword,
    setSearchParams,
  ]);

  const queryParams = useMemo(
    () => ({
      progress: 'manual_salvage',
      startDate: dateRange[0] || undefined,
      endDate: dateRange[1] || undefined,
      catL1: catL1Filter !== 'ALL' ? catL1Filter : undefined,
      catL2: catL2Filter !== 'ALL' ? catL2Filter : undefined,
      catL3: catL3Filter !== 'ALL' ? catL3Filter : undefined,
      keyword: appliedKeyword || undefined,
    }),
    [dateRange, catL1Filter, catL2Filter, catL3Filter, appliedKeyword],
  );

  const {
    data: poolData,
    isLoading,
    refetch,
  } = useQuery({
    queryKey: ['jd-video-salvage-skus', queryParams],
    queryFn: () => jdApi.listJdVideoSkus(queryParams),
    placeholderData: keepPreviousData,
    refetchInterval: (q) =>
      q.state.data?.items?.some(
        (it) => it.autoProducing || it.multiview?.status === 'generating',
      )
        ? 3000
        : false,
  });

  const items = poolData?.items || [];
  const mvFailedCount = useMemo(
    () => items.filter((it) => isJdMultiviewFailedSalvage(it)).length,
    [items],
  );
  const filterSalvageCount = useMemo(
    () => items.filter((it) => isJdImageFilterSalvage(it)).length,
    [items],
  );
  const displayedItems = useMemo(
    () => filterJdSalvageItemsBySource(items, sourceFilter),
    [items, sourceFilter],
  );
  const { salvageTargets, multiviewRetryIds } = useMemo(
    () => resolveJdSalvageQuickTargets(displayedItems, selectedRowKeys),
    [displayedItems, selectedRowKeys],
  );
  const hasSelection = selectedRowKeys.length > 0;
  const hasFilter =
    sourceFilter !== 'all' ||
    Boolean(dateRange[0] || dateRange[1]) ||
    catL1Filter !== 'ALL' ||
    catL2Filter !== 'ALL' ||
    catL3Filter !== 'ALL' ||
    Boolean(appliedKeyword);
  const resetFilters = () => {
    setSourceFilter('all');
    setDateRange(['', '']);
    setCatL1Filter('ALL');
    setCatL2Filter('ALL');
    setCatL3Filter('ALL');
    setKeywordInput('');
    setAppliedKeyword('');
    setSelectedRowKeys([]);
  };
  const catL1Options = poolData?.categories?.catL1 || [];
  const catL2Options = poolData?.categories?.catL2 || [];
  const catL3Options = poolData?.categories?.catL3 || [];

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
    for (const node of scheduleNodes || []) {
      presets.push({
        label: `${node.label} (${dayjs(node.startDate).format('MM.DD')}-${dayjs(node.endDate).format('MM.DD')})`,
        value: [dayjs(node.startDate), dayjs(node.endDate)],
      });
    }
    return presets;
  }, [scheduleNodes]);

  const handleDeleteSingle = (r: JdSkuPoolItem) => {
    modal.confirm({
      title: '确认彻底放弃并删除该视频 SKU？',
      icon: <ExclamationCircleOutlined style={{ color: token.colorError }} />,
      content: `${r.collectedTitle || r.skuName}（SKU: ${r.skuId}）`,
      okText: '确认删除',
      okButtonProps: { danger: true },
      onOk: async () => {
        await jdApi.deleteJdVideoSku(r.id);
        message.success('已从视频商品池移除');
        setSelectedRowKeys((prev) => prev.filter((k) => k !== r.id));
        await refetch();
        await onChanged?.();
      },
    });
  };

  const handleBatchDelete = () => {
    const ids = selectedRowKeys
      .map((k) => Number(k))
      .filter((n) => Number.isFinite(n) && n > 0);
    if (ids.length === 0) {
      message.warning('请先勾选需要放弃删除的商品');
      return;
    }
    modal.confirm({
      title: `确认批量放弃并删除已选的 ${ids.length} 个视频 SKU？`,
      icon: <ExclamationCircleOutlined style={{ color: token.colorError }} />,
      content: '删除后将彻底从视频采集池清理，无法恢复。',
      okText: `确认删除 (${ids.length})`,
      okButtonProps: { danger: true },
      onOk: async () => {
        setDeletingBatch(true);
        try {
          await Promise.all(ids.map((id) => jdApi.deleteJdVideoSku(id)));
          message.success(`已批量移除 ${ids.length} 个视频商品`);
          setSelectedRowKeys([]);
          await refetch();
          await onChanged?.();
        } catch (err) {
          message.error(
            err instanceof Error ? err.message : '批量删除部分失败，请刷新重试',
          );
        } finally {
          setDeletingBatch(false);
        }
      },
    });
  };

  const handleAcceptMultiview = async (r: JdSkuPoolItem) => {
    if (acceptingId !== null) return;
    setAcceptingId(r.id);
    try {
      await jdApi.acceptJdVideoSkuMultiview(r.id);
      message.success('已采用该多视图并放行返回视频制作池');
      setSelectedRowKeys((prev) => prev.filter((k) => k !== r.id));
      await Promise.all([
        refetch(),
        queryClient.invalidateQueries({ queryKey: ['jd-video-skus'] }),
        queryClient.invalidateQueries({
          queryKey: ['jd-video-production-skus'],
        }),
        queryClient.invalidateQueries({ queryKey: ['jd-summary', 'video'] }),
      ]);
      await onChanged?.();
    } catch (err) {
      message.error(
        err instanceof Error ? err.message : '采用多视图返回视频制作池失败',
      );
    } finally {
      setAcceptingId(null);
    }
  };

  const handleBatchRetryMultiview = async () => {
    if (enqueuingMultiview) return;
    if (multiviewRetryIds.length === 0) {
      message.warning('当前范围内暂无可重跑的多视图失败视频商品');
      return;
    }
    setEnqueuingMultiview(true);
    try {
      const res = await jdApi.enqueueJdVideoAutoProduce(
        multiviewRetryIds,
        'multiview',
      );
      setSelectedRowKeys([]);
      if (res.enqueued > 0) {
        message.success(
          `已将 ${res.enqueued} 个多视图失败视频商品排入后台重跑队列（gpt-image-2）`,
        );
      } else if (res.alreadyRunning > 0) {
        message.info(
          `所选视频商品中有 ${res.alreadyRunning} 个已在后台生成多视图`,
        );
      } else {
        message.info('当前选定视频商品无需重跑多视图');
      }
      await Promise.all([
        refetch(),
        queryClient.invalidateQueries({ queryKey: ['jd-video-salvage-skus'] }),
        queryClient.invalidateQueries({ queryKey: ['jd-video-salvage-queue'] }),
        queryClient.invalidateQueries({ queryKey: ['jd-video-skus'] }),
        queryClient.invalidateQueries({
          queryKey: ['jd-video-production-skus'],
        }),
        queryClient.invalidateQueries({ queryKey: ['jd-summary', 'video'] }),
      ]);
      await onChanged?.();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '重跑多视图入队失败');
    } finally {
      setEnqueuingMultiview(false);
    }
  };

  const openSalvageDetail = (skuPoolId: number) => {
    const qs = new URLSearchParams({
      id: String(skuPoolId),
      from: 'salvage',
    });
    if (sourceFilter !== 'all') qs.set('source', sourceFilter);
    if (dateRange[0]) qs.set('startDate', dateRange[0]);
    if (dateRange[1]) qs.set('endDate', dateRange[1]);
    if (catL1Filter !== 'ALL') qs.set('catL1', catL1Filter);
    if (catL2Filter !== 'ALL') qs.set('catL2', catL2Filter);
    if (catL3Filter !== 'ALL') qs.set('catL3', catL3Filter);
    if (appliedKeyword) qs.set('keyword', appliedKeyword);
    history.push(`/jd/video/detail?${qs.toString()}`);
  };

  return (
    <Flex vertical gap={12}>
      <Card
        variant="outlined"
        styles={{ body: { padding: '16px 20px' } }}
        style={{ borderRadius: 12 }}
      >
        {/* 第 1 行：来源分类胶囊 + 右上角多视图补修 / 去回捞快速动作 */}
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <FilterTabs<JdSalvageSourceFilter>
            value={sourceFilter}
            showCounts
            items={[
              { key: 'all', label: '全部', count: items.length },
              {
                key: 'multiview_failed',
                label: '多视图失败',
                count: mvFailedCount,
              },
              {
                key: 'image_filter',
                label: '筛图无匹配',
                count: filterSalvageCount,
              },
            ]}
            onChange={(nextKey) => {
              setSourceFilter(nextKey);
              setSelectedRowKeys([]);
            }}
          />

          <Space wrap size={8}>
            {sourceFilter !== 'image_filter' && (
              <Tooltip
                title={
                  multiviewRetryIds.length === 0
                    ? '当前范围内暂无可重跑的多视图失败视频商品'
                    : '对范围内「多视图失败」视频商品批量重新生成 16:9 实物档案板（gpt-image-2），成功后自动回到视频制作池'
                }
              >
                <span style={{ display: 'inline-block' }}>
                  <Button
                    icon={<AppstoreOutlined />}
                    loading={enqueuingMultiview}
                    disabled={
                      multiviewRetryIds.length === 0 || enqueuingMultiview
                    }
                    style={{ height: 36, borderRadius: 9 }}
                    onClick={() => void handleBatchRetryMultiview()}
                  >
                    {hasSelection
                      ? `重跑已选多视图 (${multiviewRetryIds.length})`
                      : `重跑多视图 (${multiviewRetryIds.length})`}
                  </Button>
                </span>
              </Tooltip>
            )}
            <Button
              type="primary"
              icon={<ToolOutlined />}
              disabled={salvageTargets.length === 0}
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => {
                if (salvageTargets[0]) {
                  openSalvageDetail(salvageTargets[0].id);
                }
              }}
            >
              {hasSelection
                ? `去回捞已选 (${salvageTargets.length})`
                : `去回捞 (${salvageTargets.length})`}
            </Button>
          </Space>
        </Flex>

        {/* 第 2 行：统一 36px 高度的类目、日期、搜索与批量删除 */}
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
              style={{ width: 136, height: 36 }}
              value={catL1Filter}
              onChange={(v) => {
                setCatL1Filter(v);
                setCatL2Filter('ALL');
                setCatL3Filter('ALL');
              }}
              options={[
                { label: '一级类目', value: 'ALL' },
                ...catL1Options.map((c) => ({ label: c, value: c })),
              ]}
            />
            <Select
              style={{ width: 136, height: 36 }}
              value={catL2Filter}
              onChange={(v) => {
                setCatL2Filter(v);
                setCatL3Filter('ALL');
              }}
              options={[
                { label: '二级类目', value: 'ALL' },
                ...catL2Options.map((c) => ({ label: c, value: c })),
              ]}
            />
            <Select
              style={{ width: 136, height: 36 }}
              value={catL3Filter}
              onChange={setCatL3Filter}
              options={[
                { label: '三级类目', value: 'ALL' },
                ...catL3Options.map((c) => ({ label: c, value: c })),
              ]}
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
              onChange={(dates) =>
                setDateRange([
                  dates?.[0] ? dates[0].format('YYYY-MM-DD') : '',
                  dates?.[1] ? dates[1].format('YYYY-MM-DD') : '',
                ])
              }
            />
            <Space.Compact>
              <Input
                style={{ width: 184, height: 36 }}
                allowClear
                placeholder="SKU 编号 / 名称"
                prefix={
                  <SearchOutlined style={{ color: token.colorTextSecondary }} />
                }
                value={keywordInput}
                onChange={(e) => {
                  const val = e.target.value;
                  setKeywordInput(val);
                  if (!val && appliedKeyword) setAppliedKeyword('');
                }}
                onPressEnter={() => setAppliedKeyword(keywordInput.trim())}
              />
              <Button
                type="primary"
                style={{ height: 36 }}
                onClick={() => setAppliedKeyword(keywordInput.trim())}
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
            {access.canDeleteData && (
              <Button
                danger
                icon={<DeleteOutlined />}
                loading={deletingBatch}
                disabled={selectedRowKeys.length === 0}
                style={{ height: 36, borderRadius: 9 }}
                onClick={handleBatchDelete}
              >
                批量放弃删除
                {selectedRowKeys.length > 0
                  ? ` (${selectedRowKeys.length})`
                  : ''}
              </Button>
            )}
            <Tooltip title="刷新回捞池">
              <Button
                icon={<ReloadOutlined />}
                style={{ width: 36, height: 36, borderRadius: 9 }}
                onClick={() => void refetch()}
              />
            </Tooltip>
          </Space>
        </Flex>
      </Card>

      {displayedItems.length === 0 && !isLoading ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Empty description="当前暂无待人工回捞的视频 SKU" />
        </Card>
      ) : (
        <Card
          variant="outlined"
          style={{ borderRadius: 12 }}
          styles={{ body: { padding: '10px 18px 4px' } }}
        >
          <Table<JdSkuPoolItem>
            rowKey="id"
            size="middle"
            loading={isLoading}
            dataSource={displayedItems}
            scroll={{ x: 1120 }}
            rowSelection={{
              selectedRowKeys,
              onChange: setSelectedRowKeys,
            }}
            columns={[
              {
                title: '待回捞视频商品',
                width: 320,
                render: (_, r) => {
                  const part = partitionCollectedImages(r);
                  const specTags = buildCleanJdSpecRows(r.props, {
                    brand: r.brand,
                    skuId: r.skuId,
                  })
                    .rows.slice(0, 2)
                    .map((s) => `${s.key}: ${s.value}`);
                  return (
                    <Flex gap={10} align="center">
                      <JdThumb
                        src={buildJdThumbImageUrl(
                          r.coverUrl || part.kept[0]?.url,
                        )}
                        width={40}
                        height={40}
                        borderRadius={6}
                      />
                      <div style={{ minWidth: 0, flex: 1 }}>
                        <a
                          style={{
                            display: 'block',
                            fontWeight: 600,
                            color: token.colorText,
                            whiteSpace: 'nowrap',
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                          }}
                          onClick={() => openSalvageDetail(r.id)}
                        >
                          {r.collectedTitle || r.skuName}
                        </a>
                        <Space size={4} wrap>
                          <Text type="secondary" style={{ fontSize: 12 }}>
                            {r.skuId}
                          </Text>
                          {specTags.map((t) => (
                            <Tag key={t} style={{ margin: 0, fontSize: 11 }}>
                              {t}
                            </Tag>
                          ))}
                        </Space>
                      </div>
                    </Flex>
                  );
                },
              },
              {
                title: '多视图成图 / 原图与原因',
                width: 440,
                render: (_, r) => {
                  if (isJdMultiviewFailedSalvage(r)) {
                    const mvUrl = (r.multiview?.url || '').trim();
                    const errText =
                      r.multiview?.error || '多视图生成或质检终审未通过';
                    return (
                      <Flex align="center" gap={10}>
                        {mvUrl ? (
                          <div
                            style={{
                              width: 128,
                              height: 72,
                              flexShrink: 0,
                              borderRadius: 6,
                              overflow: 'hidden',
                              border: `1px solid ${token.colorBorderSecondary}`,
                              background: '#ffffff',
                            }}
                          >
                            <Image
                              width={128}
                              height={72}
                              src={buildJdThumbImageUrl(mvUrl)}
                              preview={{ src: buildJdImageUrl(mvUrl) }}
                              fallback={JD_IMAGE_FALLBACK_DATA_URI}
                              alt=""
                              style={{
                                width: 128,
                                height: 72,
                                objectFit: 'contain',
                                display: 'block',
                                background: '#ffffff',
                              }}
                            />
                          </div>
                        ) : (
                          <Flex
                            vertical
                            align="center"
                            justify="center"
                            gap={2}
                            style={{
                              width: 128,
                              height: 72,
                              flexShrink: 0,
                              borderRadius: 6,
                              border: `1px dashed ${token.colorBorder}`,
                              background: token.colorFillQuaternary,
                              color: token.colorTextTertiary,
                              fontSize: 11,
                            }}
                          >
                            <PictureOutlined style={{ fontSize: 15 }} />
                            <span>未出候选图</span>
                          </Flex>
                        )}
                        <div style={{ minWidth: 0, fontSize: 12 }}>
                          <Space size={4} wrap style={{ marginBottom: 4 }}>
                            <Tag color="red" style={{ margin: 0 }}>
                              多视图失败
                            </Tag>
                            {r.multiview?.hasBack ? (
                              <Tag color="blue" style={{ margin: 0 }}>
                                正+背
                              </Tag>
                            ) : (
                              <Tag color="gold" style={{ margin: 0 }}>
                                仅正面
                              </Tag>
                            )}
                          </Space>
                          <Tooltip title={errText}>
                            <div
                              style={{
                                color: token.colorErrorText,
                                display: '-webkit-box',
                                WebkitLineClamp: 2,
                                WebkitBoxOrient: 'vertical',
                                overflow: 'hidden',
                              }}
                            >
                              {errText}
                            </div>
                          </Tooltip>
                        </div>
                      </Flex>
                    );
                  }
                  return (
                    <Space wrap size={4}>
                      <Tag color="orange" style={{ margin: 0 }}>
                        待人工挑图
                      </Tag>
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        {r.imageFilter?.summary || 'AI 核验未匹配主款图'}
                      </Text>
                    </Space>
                  );
                },
              },
              {
                title: '操作',
                width: 242,
                fixed: 'right',
                render: (_, r) => {
                  const jdHref =
                    toSafeHttpUrl(r.productUrl) ||
                    (r.skuId
                      ? `https://item.jd.com/${encodeURIComponent(r.skuId)}.html`
                      : null);
                  if (isJdMultiviewFailedSalvage(r)) {
                    const hasPreview = Boolean((r.multiview?.url || '').trim());
                    return (
                      <Space size={8} wrap={false}>
                        <Tooltip
                          title={
                            hasPreview
                              ? '核准采用当前多视图，立即移回视频制作池'
                              : '暂无已生成的多视图，请进详情重绘或删除'
                          }
                        >
                          <Button
                            size="small"
                            color="green"
                            variant="solid"
                            icon={<CheckOutlined />}
                            disabled={!hasPreview}
                            loading={acceptingId === r.id}
                            onClick={() => void handleAcceptMultiview(r)}
                          >
                            能用 · 返回
                          </Button>
                        </Tooltip>
                        <a
                          style={{ fontWeight: 500 }}
                          onClick={() => openSalvageDetail(r.id)}
                        >
                          详情
                        </a>
                        {jdHref && (
                          <a
                            href={jdHref}
                            target="_blank"
                            rel="noopener noreferrer"
                            style={{ color: token.colorTextSecondary }}
                          >
                            <LinkOutlined />
                          </a>
                        )}
                        {access.canDeleteData && (
                          <a
                            style={{ color: token.colorError }}
                            onClick={() => handleDeleteSingle(r)}
                          >
                            删除
                          </a>
                        )}
                      </Space>
                    );
                  }
                  return (
                    <Space size={10}>
                      <a
                        style={{ fontWeight: 500 }}
                        onClick={() => openSalvageDetail(r.id)}
                      >
                        <ToolOutlined /> 挑图回捞
                      </a>
                      {jdHref && (
                        <a
                          href={jdHref}
                          target="_blank"
                          rel="noopener noreferrer"
                          style={{ color: token.colorTextSecondary }}
                        >
                          <LinkOutlined />
                        </a>
                      )}
                      {access.canDeleteData && (
                        <a
                          style={{ color: token.colorError }}
                          onClick={() => handleDeleteSingle(r)}
                        >
                          删除
                        </a>
                      )}
                    </Space>
                  );
                },
              },
            ]}
          />
        </Card>
      )}
    </Flex>
  );
};
