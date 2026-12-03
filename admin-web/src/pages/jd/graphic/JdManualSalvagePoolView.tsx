import {
  DeleteOutlined,
  ExclamationCircleOutlined,
  LinkOutlined,
  ReloadOutlined,
  SearchOutlined,
  ToolOutlined,
} from '@ant-design/icons';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { history, useAccess, useSearchParams } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Card,
  DatePicker,
  Empty,
  Flex,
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
import { jdApi } from '@/services/manage/jd';
import type { JdSkuPoolItem } from '@/services/manage/types';
import { partitionCollectedImages } from './JdGraphicSplitView';
import {
  buildJdThumbImageUrl,
  JdThumb,
  preloadJdSkuImages,
} from './JdSafeImage';
import { buildCleanJdSpecRows } from './jdSkuSpecCleaner';

const { Text } = Typography;
const { RangePicker } = DatePicker;

interface JdManualSalvagePoolViewProps {
  scheduleNodes?: Array<{ label: string; startDate: string; endDate: string }>;
  onChanged?: () => void | Promise<void>;
}

/**
 * 京东图文「人工回捞池」视图：
 * 集中展示 AI 视觉筛图零匹配自动放弃的商品，完整保留全部采集原图供人工复核挑图或放弃删除。
 */
export const JdManualSalvagePoolView: React.FC<
  JdManualSalvagePoolViewProps
> = ({ scheduleNodes, onChanged }) => {
  const { token } = theme.useToken();
  const { message, modal } = App.useApp();
  const access = useAccess();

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
  const [selectedRowKeys, setSelectedRowKeys] = useState<React.Key[]>([]);
  const [deletingBatch, setDeletingBatch] = useState(false);

  useEffect(() => {
    const next = new URLSearchParams();
    next.set('tab', 'salvage');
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
    queryKey: ['jd-graphic-salvage-skus', queryParams],
    queryFn: () => jdApi.listJdSkus(queryParams),
    placeholderData: keepPreviousData,
  });

  const items = poolData?.items || [];

  useEffect(() => {
    if (items.length === 0) return;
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
      for (const item of items.slice(0, 12)) {
        preloadJdSkuImages(item, { priority: 'low' });
      }
    });
    return () => cancelIdle(id);
  }, [items]);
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
      title: '确认彻底放弃并删除该 SKU？',
      icon: <ExclamationCircleOutlined style={{ color: token.colorError }} />,
      content: `${r.collectedTitle || r.skuName}（SKU: ${r.skuId}）`,
      okText: '确认删除',
      okButtonProps: { danger: true },
      onOk: async () => {
        await jdApi.deleteJdSku(r.id);
        message.success('已放弃并从数据库移除该商品');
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
      title: `确认批量放弃并删除已选的 ${ids.length} 个 SKU？`,
      icon: <ExclamationCircleOutlined style={{ color: token.colorError }} />,
      content: '删除后将彻底从采集池清理，释放配额与列表空间，无法恢复。',
      okText: `确认删除 (${ids.length})`,
      okButtonProps: { danger: true },
      onOk: async () => {
        setDeletingBatch(true);
        try {
          await Promise.all(ids.map((id) => jdApi.deleteJdSku(id)));
          message.success(`已批量放弃并删除 ${ids.length} 个商品`);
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

  const extractHighlightSpecs = (r: JdSkuPoolItem): string[] => {
    const cleaned = buildCleanJdSpecRows(r.props, {
      brand: r.brand,
      skuId: r.skuId,
      catL1: r.catL1,
      catL2: r.catL2,
      catL3: r.catL3,
    });
    const keys = [
      '颜色',
      '款式',
      '型号',
      '规格',
      '尺码',
      '容量',
      '重量',
      '国补备案型号',
    ];
    const rowMap = new Map(cleaned.rows.map((row) => [row.key, row.value]));
    const tags: string[] = [];
    for (const k of keys) {
      const v = rowMap.get(k);
      if (v) {
        tags.push(`${k}: ${v}`);
      }
      if (tags.length >= 3) break;
    }
    return tags;
  };

  const openSalvageDetail = (skuPoolId: number) => {
    const targetItem = items.find((it) => it.id === skuPoolId);
    if (targetItem) {
      preloadJdSkuImages(targetItem, { includeFull: true, priority: 'high' });
    }
    const qs = new URLSearchParams({
      id: String(skuPoolId),
      from: 'salvage',
    });
    if (dateRange[0]) qs.set('startDate', dateRange[0]);
    if (dateRange[1]) qs.set('endDate', dateRange[1]);
    if (catL1Filter !== 'ALL') qs.set('catL1', catL1Filter);
    if (catL2Filter !== 'ALL') qs.set('catL2', catL2Filter);
    if (catL3Filter !== 'ALL') qs.set('catL3', catL3Filter);
    if (appliedKeyword) qs.set('keyword', appliedKeyword);
    history.push(`/jd/graphic/detail?${qs.toString()}`);
  };

  return (
    <Flex vertical gap={12}>
      <Alert
        type="warning"
        showIcon
        title={
          <span>
            以下商品经 AI 视觉核验后
            <strong>未找到匹配当前标题与规格的图片</strong>
            ，系统已自动放弃强行保底，并<strong>完整保留全部原始采集图</strong>
            （含原主图/规格图/兄弟变体图）等待人工回捞。进入详情页手动勾选可用图或补充上传实拍图即可回归制作池；确认无图可做可直接放弃删除。
          </span>
        }
      />

      <Card
        variant="outlined"
        styles={{ body: { padding: '14px 18px' } }}
        style={{ borderRadius: 12 }}
      >
        <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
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
                style={{ width: 200, height: 36 }}
                allowClear
                placeholder="SKU 编号 / 商品名称 / 品牌"
                prefix={
                  <SearchOutlined style={{ color: token.colorTextSecondary }} />
                }
                value={keywordInput}
                onChange={(e) => {
                  const v = e.target.value;
                  setKeywordInput(v);
                  if (!v) setAppliedKeyword('');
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
            <Tooltip title="刷新回捞列表">
              <Button
                style={{ height: 36 }}
                icon={<ReloadOutlined />}
                onClick={() => void refetch()}
              />
            </Tooltip>
          </Space>

          {access.canDeleteData && (
            <Button
              danger
              icon={<DeleteOutlined />}
              disabled={selectedRowKeys.length === 0}
              loading={deletingBatch}
              style={{ height: 36, borderRadius: 8 }}
              onClick={handleBatchDelete}
            >
              批量放弃删除
              {selectedRowKeys.length > 0 ? ` (${selectedRowKeys.length})` : ''}
            </Button>
          )}
        </Flex>
      </Card>

      <Card
        variant="outlined"
        styles={{ body: { padding: 0 } }}
        style={{ borderRadius: 12, overflow: 'hidden' }}
      >
        <Table<JdSkuPoolItem>
          rowKey="id"
          loading={isLoading}
          dataSource={items}
          scroll={{ x: 1080 }}
          onRow={(record) => ({
            onMouseEnter: () =>
              preloadJdSkuImages(record, { priority: 'high' }),
          })}
          rowSelection={
            access.canDeleteData
              ? {
                  selectedRowKeys,
                  onChange: setSelectedRowKeys,
                }
              : undefined
          }
          locale={{
            emptyText: (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description="暂无待人工回捞商品（全部采集图均已完成筛图或清理）"
              />
            ),
          }}
          pagination={{
            defaultPageSize: 20,
            showSizeChanger: true,
            pageSizeOptions: [20, 50, 100],
            showTotal: (t) => `待回捞 ${t} 条`,
          }}
          columns={[
            {
              title: '商品标题与规格锚点',
              width: 310,
              render: (_, r) => {
                const specs = extractHighlightSpecs(r);
                return (
                  <div style={{ lineHeight: 1.45 }}>
                    <a
                      style={{
                        fontWeight: 600,
                        fontSize: 13.5,
                        color: token.colorText,
                        display: 'block',
                        marginBottom: 4,
                      }}
                      onClick={() => openSalvageDetail(r.id)}
                    >
                      {r.collectedTitle || r.skuName}
                    </a>
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      SKU: {r.skuId}
                      {r.brand ? ` · ${r.brand}` : ''}
                      {r.price > 0 ? ` · ¥${r.price}` : ''}
                    </Text>
                    {specs.length > 0 && (
                      <Flex wrap="wrap" gap={4} style={{ marginTop: 6 }}>
                        {specs.map((sp) => (
                          <Tag
                            key={sp}
                            style={{
                              margin: 0,
                              fontSize: 11,
                              background: token.colorFillTertiary,
                              borderColor: token.colorBorderSecondary,
                            }}
                          >
                            {sp}
                          </Tag>
                        ))}
                      </Flex>
                    )}
                  </div>
                );
              },
            },
            {
              title: '全部保留原图（点击详情页逐张挑图）',
              width: 360,
              render: (_, r) => {
                const imgs = partitionCollectedImages(r).kept.map((e) => e.url);
                const visible = imgs.slice(0, 6);
                const extra = imgs.length - visible.length;
                return (
                  <Flex align="center" gap={6} wrap="wrap">
                    {visible.map((u) => (
                      <JdThumb
                        key={`${r.id}-${u}`}
                        src={buildJdThumbImageUrl(u)}
                        width={46}
                        height={46}
                        borderRadius={6}
                      />
                    ))}
                    {extra > 0 && (
                      <Tag
                        style={{
                          margin: 0,
                          fontSize: 11.5,
                          padding: '2px 8px',
                        }}
                      >
                        +{extra} 张
                      </Tag>
                    )}
                    <Text type="secondary" style={{ fontSize: 11.5 }}>
                      共 {imgs.length} 张原图
                    </Text>
                  </Flex>
                );
              },
            },
            {
              title: 'AI 无匹配说明',
              width: 240,
              render: (_, r) => (
                <div style={{ fontSize: 12, lineHeight: 1.5 }}>
                  <Tag
                    color="orange"
                    style={{ margin: '0 0 4px', fontSize: 11 }}
                  >
                    零匹配 · 已保留全图
                  </Tag>
                  <div style={{ color: token.colorTextSecondary }}>
                    {r.imageFilter?.summary || 'AI 核验未见匹配当前规格的图片'}
                  </div>
                </div>
              ),
            },
            {
              title: '操作',
              width: 176,
              fixed: 'right',
              render: (_, r) => {
                const jdHref =
                  r.productUrl || `https://item.jd.com/${r.skuId}.html`;
                return (
                  <Space size={10} style={{ whiteSpace: 'nowrap' }}>
                    <a
                      style={{ fontWeight: 500 }}
                      onClick={() => openSalvageDetail(r.id)}
                    >
                      <ToolOutlined /> 挑图回捞
                    </a>
                    <Tooltip title="打开京东原商品页核实">
                      <a
                        href={jdHref}
                        target="_blank"
                        rel="noopener noreferrer"
                      >
                        <LinkOutlined />
                      </a>
                    </Tooltip>
                    {access.canDeleteData && (
                      <a
                        style={{ color: token.colorError }}
                        onClick={() => handleDeleteSingle(r)}
                      >
                        放弃删除
                      </a>
                    )}
                  </Space>
                );
              },
            },
          ]}
        />
      </Card>
    </Flex>
  );
};
