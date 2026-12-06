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
import { partitionCollectedImages } from '../graphic/JdGraphicSplitView';
import { buildJdThumbImageUrl, JdThumb } from '../graphic/JdSafeImage';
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
    queryKey: ['jd-video-salvage-skus', queryParams],
    queryFn: () => jdApi.listJdVideoSkus(queryParams),
    placeholderData: keepPreviousData,
  });

  const items = poolData?.items || [];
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

  const openSalvageDetail = (skuPoolId: number) => {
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
    history.push(`/jd/video/detail?${qs.toString()}`);
  };

  return (
    <Flex vertical gap={12}>
      <Alert
        type="warning"
        showIcon
        title={
          <span>
            以下视频商品经 AI 视觉核验后
            <strong>未找到匹配当前标题与规格的图片</strong>
            ，系统已完整保留原始采集图等待人工回捞。进入详情画廊勾选可用图或上传本地参考图后保存即可回归视频制作池。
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
                批量放弃删除 ({selectedRowKeys.length})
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

      {items.length === 0 && !isLoading ? (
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
            dataSource={items}
            scroll={{ x: 980 }}
            rowSelection={
              access.canDeleteData
                ? {
                    selectedRowKeys,
                    onChange: setSelectedRowKeys,
                  }
                : undefined
            }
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
                title: '原图保留与失败原因',
                render: (_, r) => (
                  <Space wrap size={4}>
                    <Tag color="orange" style={{ margin: 0 }}>
                      待人工挑图
                    </Tag>
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      {r.imageFilter?.summary || 'AI 核验未匹配主款图'}
                    </Text>
                  </Space>
                ),
              },
              {
                title: '操作',
                width: 170,
                fixed: 'right',
                render: (_, r) => (
                  <Space size={10}>
                    <a
                      style={{ fontWeight: 500 }}
                      onClick={() => openSalvageDetail(r.id)}
                    >
                      <ToolOutlined /> 挑图回捞
                    </a>
                    <a
                      href={r.productUrl || `https://item.jd.com/${r.skuId}.html`}
                      target="_blank"
                      rel="noreferrer"
                      style={{ color: token.colorTextSecondary }}
                    >
                      <LinkOutlined />
                    </a>
                    {access.canDeleteData && (
                      <a
                        style={{ color: token.colorError }}
                        onClick={() => handleDeleteSingle(r)}
                      >
                        删除
                      </a>
                    )}
                  </Space>
                ),
              },
            ]}
          />
        </Card>
      )}
    </Flex>
  );
};
