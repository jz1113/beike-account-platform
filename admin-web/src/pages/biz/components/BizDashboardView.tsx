import { SearchOutlined } from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess, useModel } from '@umijs/max';
import {
  Button,
  Card,
  Col,
  Flex,
  Input,
  Row,
  Segmented,
  Select,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import React, { useMemo, useState } from 'react';
import {
  BiConversionFunnel,
  BiDonutChart,
  BiOrgCompareChart,
  type BrandKey,
  BrandLogo,
  KpiMetricCard,
} from '@/components';
import { governanceApi } from '@/services/manage/governance';
import type {
  BizCreatorStat,
  BizSupplierStat,
  GovernanceBizLine,
  JdSkuDailyStat,
} from '@/services/manage/types';
import { JdAbandonedSkuTable } from './JdAbandonedSkuTable';

const { Text } = Typography;

const DONUT_PALETTE = [
  'var(--ant-blue-7)',
  'var(--ant-cyan-8)',
  'var(--ant-green-8)',
  'var(--ant-orange-8)',
  'var(--ant-purple-7)',
  'var(--ant-color-text-secondary)',
];

const BIZ_META: Record<
  GovernanceBizLine,
  {
    title: string;
    brand: BrandKey;
    extraLabel: string;
    onlineLabel: string;
    bucketTitle: string;
    workPath: string;
    auditPath: string;
  }
> = {
  meituan_novel: {
    title: '美团小说 · 业务看板',
    brand: 'meituan',
    extraLabel: '总章节数',
    onlineLabel: '已上架美团',
    bucketTitle: '频道内容结构',
    workPath: '/novel/books',
    auditPath: '/novel/books',
  },
  jd_graphic: {
    title: '京东图文 · 业务看板',
    brand: 'jd',
    extraLabel: '含实拍素材',
    onlineLabel: '已外投上线',
    bucketTitle: '投放阵地分布',
    workPath: '/jd/graphic',
    auditPath: '/jd/graphic/audit',
  },
  jd_video: {
    title: '京东视频 · 业务看板',
    brand: 'jd',
    extraLabel: '含成片文件',
    onlineLabel: '已外投上线',
    bucketTitle: '投放阵地分布',
    workPath: '/jd/video',
    auditPath: '/jd/video/audit',
  },
};

function pct(num: number, den: number): number {
  if (!den || den <= 0) return 0;
  return Math.round((num / den) * 1000) / 10;
}

function downloadCsv(
  filename: string,
  headers: string[],
  rows: (string | number)[][],
) {
  const escapeCell = (val: string | number) =>
    `"${String(val ?? '').replace(/"/g, '""')}"`;
  const lines = [
    headers.map(escapeCell).join(','),
    ...rows.map((r) => r.map(escapeCell).join(',')),
  ];
  const blob = new Blob([`\uFEFF${lines.join('\n')}`], {
    type: 'text/csv;charset=utf-8;',
  });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

const CellDataBar: React.FC<{
  value: number;
  total: number;
  color?: string;
}> = ({ value, total, color = 'var(--ant-blue-7)' }) => {
  const ratio = pct(value, total);
  return (
    <Flex vertical gap={3} style={{ minWidth: 88 }}>
      <Text
        style={{
          fontSize: 11.5,
          color: 'var(--ant-color-text-secondary)',
          fontVariantNumeric: 'tabular-nums',
          textAlign: 'right',
        }}
      >
        {ratio.toFixed(1)}%
      </Text>
      <div
        style={{
          height: 4,
          width: '100%',
          borderRadius: 999,
          backgroundColor: 'var(--ant-color-fill-secondary)',
          overflow: 'hidden',
        }}
      >
        <div
          style={{
            height: '100%',
            width: `${ratio > 0 ? Math.max(ratio, 3) : 0}%`,
            borderRadius: 999,
            backgroundColor: color,
          }}
        />
      </div>
    </Flex>
  );
};

export const BizDashboardView: React.FC<{
  bizLine: GovernanceBizLine;
  embedded?: boolean;
}> = ({ bizLine, embedded }) => {
  const access = useAccess();
  const queryClient = useQueryClient();
  const { initialState } = useModel('@@initialState');
  const currentUser = initialState?.currentUser as
    | (API.CurrentUser & { orgName?: string })
    | undefined;
  const meta = BIZ_META[bizLine];

  const [orgFilter, setOrgFilter] = useState<number>(0);
  const [tableTab, setTableTab] = useState<'suppliers' | 'creators'>(
    access.isSupplier ? 'creators' : 'suppliers',
  );
  const [skuRecordTab, setSkuRecordTab] = useState<'daily' | 'abandoned'>(
    'daily',
  );
  const [keyword, setKeyword] = useState<string>('');

  const { data: orgs = [] } = useQuery({
    queryKey: ['bizSuppliers', bizLine],
    enabled: !access.isSupplier,
    queryFn: ({ signal }) => governanceApi.listBizSuppliers(bizLine, signal),
  });

  const scopedOrgId =
    !access.isSupplier && orgFilter > 0 ? orgFilter : undefined;

  const { data: board, isLoading } = useQuery({
    queryKey: ['bizDashboard', bizLine, scopedOrgId ?? 0],
    queryFn: ({ signal }) =>
      governanceApi.getBizDashboard(bizLine, scopedOrgId, signal),
  });

  const total = board?.total || 0;
  const pending = board?.pending || 0;
  const approved = board?.approved || 0;
  const rejected = board?.rejected || 0;
  const online = board?.online || 0;
  const extraCount = board?.extraCount || 0;
  const passRate = board?.passRate || 0;

  const funnelStages = useMemo(
    () => [
      {
        key: 'total',
        label: '累计入库总规模',
        subLabel: '全量提报',
        value: total,
        color: 'var(--ant-blue-7)',
      },
      {
        key: 'approved',
        label: '内部质检通过',
        subLabel: `通过率 ${passRate.toFixed(1)}%`,
        value: approved,
        color: 'var(--ant-geekblue-7)',
      },
      {
        key: 'online',
        label: meta.onlineLabel,
        subLabel: '正式交付上线',
        value: online,
        color: 'var(--ant-green-8)',
      },
    ],
    [total, approved, online, passRate, meta.onlineLabel],
  );

  const bucketSlices = useMemo(
    () =>
      (board?.buckets || []).map((b, idx) => ({
        key: b.name,
        label: b.name,
        value: b.count,
        color: DONUT_PALETTE[idx % DONUT_PALETTE.length],
      })),
    [board?.buckets],
  );

  const orgCompareItems = useMemo(
    () =>
      [...(board?.suppliers || [])]
        .sort((a, b) => b.online - a.online || b.total - a.total)
        .map((s) => ({
          key: String(s.orgId),
          name: s.orgName,
          primaryValue: s.total,
          secondaryValue: s.approved,
          passRate: pct(s.approved, s.total),
          highlightCount: s.online,
        })),
    [board?.suppliers],
  );

  const keywordNorm = keyword.trim().toLowerCase();

  const filteredSuppliers = useMemo(() => {
    const list = board?.suppliers || [];
    if (!keywordNorm) return list;
    return list.filter((s) => s.orgName.toLowerCase().includes(keywordNorm));
  }, [board?.suppliers, keywordNorm]);

  const filteredCreators = useMemo(() => {
    const list = board?.creators || [];
    if (!keywordNorm) return list;
    return list.filter(
      (c) =>
        c.creatorName.toLowerCase().includes(keywordNorm) ||
        c.orgName.toLowerCase().includes(keywordNorm),
    );
  }, [board?.creators, keywordNorm]);

  const handleExportCsv = () => {
    if (tableTab === 'suppliers') {
      downloadCsv(
        `${meta.title}_合作机构透视.csv`,
        [
          '合作机构',
          '累计提报',
          '提报份额(%)',
          '待审核',
          '内审通过',
          '已驳回',
          meta.onlineLabel,
          '通过率(%)',
        ],
        filteredSuppliers.map((s) => [
          s.orgName,
          s.total,
          pct(s.total, total),
          s.pending,
          s.approved,
          s.rejected,
          s.online,
          pct(s.approved, s.total),
        ]),
      );
      return;
    }

    downloadCsv(
      `${meta.title}_作者制作人透视.csv`,
      [
        '作者 / 制作人',
        '归属机构',
        '累计提报',
        '内审通过',
        meta.onlineLabel,
        '通过率(%)',
      ],
      filteredCreators.map((c) => [
        c.creatorName,
        c.orgName,
        c.total,
        c.approved,
        c.online,
        pct(c.approved, c.total),
      ]),
    );
  };

  const supplierColumns: ColumnsType<BizSupplierStat> = [
    {
      title: '合作机构',
      dataIndex: 'orgName',
      width: 160,
      fixed: 'left',
      render: (name: string) => <Text strong>{name}</Text>,
    },
    {
      title: '提报与质检',
      children: [
        {
          title: '累计提报',
          dataIndex: 'total',
          align: 'right',
          width: 105,
          sorter: (a, b) => a.total - b.total,
          render: (val: number) => (
            <Text strong style={{ fontVariantNumeric: 'tabular-nums' }}>
              {val.toLocaleString()}
            </Text>
          ),
        },
        {
          title: '提报份额',
          key: 'share',
          width: 120,
          render: (_: unknown, r) => (
            <CellDataBar
              value={r.total}
              total={total}
              color="var(--ant-blue-7)"
            />
          ),
        },
        {
          title: '待审核',
          dataIndex: 'pending',
          align: 'right',
          width: 90,
          render: (val: number) =>
            val > 0 ? (
              <Text style={{ color: 'var(--ant-orange-8)', fontWeight: 600 }}>
                {val.toLocaleString()}
              </Text>
            ) : (
              <Text type="secondary">0</Text>
            ),
        },
        {
          title: '内审通过',
          dataIndex: 'approved',
          align: 'right',
          width: 100,
          render: (val: number) => (
            <Text strong style={{ color: 'var(--ant-green-8)' }}>
              {val.toLocaleString()}
            </Text>
          ),
        },
        {
          title: '已驳回',
          dataIndex: 'rejected',
          align: 'right',
          width: 90,
          render: (val: number) =>
            val > 0 ? (
              <Text type="danger">{val.toLocaleString()}</Text>
            ) : (
              <Text type="secondary">0</Text>
            ),
        },
      ],
    },
    {
      title: '交付与通过率',
      children: [
        {
          title: meta.onlineLabel,
          dataIndex: 'online',
          align: 'right',
          width: 110,
          render: (val: number) => val.toLocaleString(),
        },
        {
          title: '质检通过率',
          key: 'passRate',
          align: 'right',
          width: 105,
          render: (_: unknown, r) => {
            const rate = pct(r.approved, r.total);
            return (
              <Tag
                color={rate >= 60 ? 'success' : rate >= 30 ? 'blue' : 'default'}
                style={{
                  marginInlineEnd: 0,
                  fontVariantNumeric: 'tabular-nums',
                }}
              >
                {rate}%
              </Tag>
            );
          },
        },
      ],
    },
  ];

  const creatorColumns: ColumnsType<BizCreatorStat> = [
    {
      title: '作者 / 制作人',
      dataIndex: 'creatorName',
      width: 200,
      fixed: 'left',
      render: (name: string, r) => (
        <Flex vertical gap={2}>
          <Text strong>{name}</Text>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {r.orgName}
          </Text>
        </Flex>
      ),
    },
    {
      title: '提报与交付表现',
      children: [
        {
          title: '累计提报',
          dataIndex: 'total',
          align: 'right',
          width: 105,
          sorter: (a, b) => a.total - b.total,
          render: (val: number) => (
            <Text strong style={{ fontVariantNumeric: 'tabular-nums' }}>
              {val.toLocaleString()}
            </Text>
          ),
        },
        {
          title: '产出份额',
          key: 'share',
          width: 125,
          render: (_: unknown, r) => (
            <CellDataBar
              value={r.total}
              total={total}
              color="var(--ant-blue-7)"
            />
          ),
        },
        {
          title: '内审通过',
          dataIndex: 'approved',
          align: 'right',
          width: 105,
          render: (val: number) => (
            <Text strong style={{ color: 'var(--ant-green-8)' }}>
              {val.toLocaleString()}
            </Text>
          ),
        },
        {
          title: meta.onlineLabel,
          dataIndex: 'online',
          align: 'right',
          width: 110,
          render: (val: number) => val.toLocaleString(),
        },
        {
          title: '质检通过率',
          key: 'rate',
          align: 'right',
          width: 105,
          render: (_: unknown, r) => {
            const rate = pct(r.approved, r.total);
            return (
              <Tag
                color={rate >= 60 ? 'success' : rate >= 30 ? 'blue' : 'default'}
                style={{
                  marginInlineEnd: 0,
                  fontVariantNumeric: 'tabular-nums',
                }}
              >
                {rate}%
              </Tag>
            );
          },
        },
      ],
    },
  ];

  const inner = (
    <Flex vertical gap={16}>
      {/* 顶部控制条 */}
      <Card
        variant="outlined"
        style={{
          borderRadius: 12,
          borderColor: 'var(--ant-color-border-secondary)',
        }}
        styles={{ body: { padding: '12px 16px' } }}
      >
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <Flex align="center" gap={10} wrap="wrap">
            <BrandLogo brand={meta.brand} size={20} />
            <Text
              strong
              style={{ fontSize: 15, color: 'var(--ant-color-text-heading)' }}
            >
              {meta.title}
            </Text>
            <Text
              style={{ fontSize: 12, color: 'var(--ant-color-text-secondary)' }}
            >
              {access.isSupplier
                ? `当前机构：${currentUser?.orgName || '本机构'} · 综合通过率 ${passRate.toFixed(1)}%`
                : `合作机构 ${board?.supplierCount || 0} 家 · 综合通过率 ${passRate.toFixed(1)}%`}
            </Text>
          </Flex>

          <Flex align="center" gap={10}>
            {!access.isSupplier && (
              <Select
                value={orgFilter}
                onChange={(val) => setOrgFilter(val)}
                style={{ width: 168 }}
                options={[
                  { label: '全部合作机构', value: 0 },
                  ...orgs.map((o) => ({ label: o.name, value: o.id })),
                ]}
              />
            )}
            <Button
              loading={isLoading}
              onClick={() =>
                queryClient.invalidateQueries({
                  queryKey: ['bizDashboard', bizLine],
                })
              }
            >
              刷新
            </Button>
          </Flex>
        </Flex>
      </Card>

      {bizLine === 'jd_graphic' && (
        <Card
          variant="outlined"
          style={{
            borderRadius: 12,
            borderColor: 'var(--ant-color-border-secondary)',
          }}
          styles={{ body: { padding: '14px 16px' } }}
          title={
            <Flex align="center" gap={8} wrap="wrap">
              <Text strong style={{ fontSize: 14.5 }}>
                每日商品导入与商详采集记录
              </Text>
              <Tag color="blue" style={{ margin: 0 }}>
                仅制作采集成功商品 · 满10次采集失败自动放弃并移出待采池
              </Tag>
            </Flex>
          }
          extra={
            <Flex align="center" gap={8} wrap="wrap">
              <Button
                size="small"
                onClick={() =>
                  downloadCsv(
                    '京东图文_每日商品导入与采集统计.csv',
                    [
                      '导入日期',
                      '来源表',
                      '当日导入数',
                      '采集成功(可做)',
                      '超10次放弃(已移出待采)',
                      '待采集',
                      '采集成功率(%)',
                    ],
                    (board?.skuDailyStats || []).map((d) => [
                      d.assignDate,
                      d.sourceSheet || '-',
                      d.imported,
                      d.succeeded,
                      d.failed,
                      d.pending,
                      d.successRate,
                    ]),
                  )
                }
              >
                导出每日记录 CSV
              </Button>
              <Button
                size="small"
                disabled={!board?.skuAbandonedItems?.length}
                onClick={() =>
                  downloadCsv(
                    '京东图文_超10次采集放弃商品记录.csv',
                    [
                      'SKU编号',
                      '商品名称',
                      '一级类目',
                      '三级类目',
                      '归属日期',
                      '来源表',
                      '累计采集次数',
                      '最后失败原因',
                    ],
                    (board?.skuAbandonedItems || []).map((it) => [
                      it.skuId,
                      it.skuName,
                      it.catL1 || '-',
                      it.catL3 || '-',
                      it.assignDate || '未指定日期',
                      it.sourceSheet || '-',
                      it.collectAttempts,
                      it.collectError || '',
                    ]),
                  )
                }
              >
                导出放弃记录 CSV
              </Button>
              <Button
                size="small"
                type="primary"
                onClick={() => history.push('/jd/graphic')}
              >
                进入可做商品池
              </Button>
            </Flex>
          }
        >
          <Row gutter={[12, 12]} style={{ marginBottom: 14 }}>
            {[
              {
                label: '累计导入商品',
                val: board?.skuPoolTotal ?? 0,
                color: 'var(--ant-color-text-heading)',
              },
              {
                label: '采集成功（可做商品）',
                val: board?.skuPoolSucceeded ?? 0,
                color: 'var(--ant-green-8)',
              },
              {
                label: '超10次放弃（已移出待采）',
                val: board?.skuPoolFailed ?? 0,
                color: 'var(--ant-red-7)',
              },
              {
                label: '待采集商品',
                val: board?.skuPoolPending ?? 0,
                color: 'var(--ant-orange-8)',
              },
            ].map((stat) => (
              <Col xs={12} sm={6} key={stat.label}>
                <div
                  style={{
                    padding: '10px 12px',
                    borderRadius: 8,
                    background: 'var(--ant-color-fill-quaternary)',
                    border: '1px solid var(--ant-color-border-secondary)',
                  }}
                >
                  <div
                    style={{
                      fontSize: 12,
                      color: 'var(--ant-color-text-secondary)',
                    }}
                  >
                    {stat.label}
                  </div>
                  <div
                    style={{
                      fontSize: 20,
                      fontWeight: 700,
                      marginTop: 2,
                      color: stat.color,
                      fontVariantNumeric: 'tabular-nums',
                    }}
                  >
                    {stat.val.toLocaleString()}
                  </div>
                </div>
              </Col>
            ))}
          </Row>

          <Flex
            justify="space-between"
            align="center"
            style={{ marginBottom: 10 }}
          >
            <Segmented<'daily' | 'abandoned'>
              size="small"
              value={skuRecordTab}
              onChange={setSkuRecordTab}
              options={[
                { label: '按日导入与采集统计', value: 'daily' },
                {
                  label: `超10次放弃商品记录 (${board?.skuAbandonedItems?.length ?? board?.skuPoolFailed ?? 0})`,
                  value: 'abandoned',
                },
              ]}
            />
          </Flex>

          {skuRecordTab === 'abandoned' ? (
            <JdAbandonedSkuTable
              items={board?.skuAbandonedItems || []}
              loading={isLoading}
            />
          ) : (
            <Table<JdSkuDailyStat>
              rowKey="assignDate"
              size="small"
              bordered
              loading={isLoading}
              pagination={false}
              dataSource={board?.skuDailyStats || []}
              locale={{ emptyText: '暂无商品导表与采集统计数据' }}
              columns={[
                {
                  title: '导入日期',
                  dataIndex: 'assignDate',
                  width: 180,
                  render: (d: string, r) => (
                    <Flex vertical gap={1}>
                      <Text strong>{d}</Text>
                      {r.sourceSheet && (
                        <Text type="secondary" style={{ fontSize: 11.5 }}>
                          {r.sourceSheet}
                        </Text>
                      )}
                    </Flex>
                  ),
                },
                {
                  title: '当日导入数',
                  dataIndex: 'imported',
                  align: 'right',
                  render: (v: number) => (
                    <Text strong style={{ fontVariantNumeric: 'tabular-nums' }}>
                      {v.toLocaleString()}
                    </Text>
                  ),
                },
                {
                  title: '采集成功（可做）',
                  dataIndex: 'succeeded',
                  align: 'right',
                  render: (v: number) => (
                    <Text
                      strong
                      style={{
                        color: 'var(--ant-green-8)',
                        fontVariantNumeric: 'tabular-nums',
                      }}
                    >
                      {v.toLocaleString()}
                    </Text>
                  ),
                },
                {
                  title: '超10次放弃（已移出待采）',
                  dataIndex: 'failed',
                  align: 'right',
                  render: (v: number) =>
                    v > 0 ? (
                      <Text
                        type="danger"
                        strong
                        style={{ fontVariantNumeric: 'tabular-nums' }}
                      >
                        {v.toLocaleString()}
                      </Text>
                    ) : (
                      <Text type="secondary">0</Text>
                    ),
                },
                {
                  title: '待采集',
                  dataIndex: 'pending',
                  align: 'right',
                  render: (v: number) => (
                    <span style={{ fontVariantNumeric: 'tabular-nums' }}>
                      {v.toLocaleString()}
                    </span>
                  ),
                },
                {
                  title: '已采成功率',
                  key: 'successRate',
                  width: 135,
                  render: (_: unknown, r) => {
                    const finished = r.succeeded + r.failed;
                    if (finished <= 0) {
                      return <Text type="secondary">待采集</Text>;
                    }
                    return (
                      <CellDataBar
                        value={r.succeeded}
                        total={finished}
                        color="var(--ant-green-8)"
                      />
                    );
                  },
                },
                {
                  title: '操作',
                  width: 120,
                  align: 'center',
                  render: (_, r) => (
                    <Button
                      type="link"
                      size="small"
                      disabled={r.assignDate === '未指定日期'}
                      onClick={() =>
                        history.push(
                          `/jd/graphic?startDate=${encodeURIComponent(r.assignDate)}&endDate=${encodeURIComponent(r.assignDate)}`,
                        )
                      }
                    >
                      查看当日商品
                    </Button>
                  ),
                },
              ]}
              summary={(pageData) => {
                if (pageData.length === 0) return null;
                const sumImp = pageData.reduce((a, b) => a + b.imported, 0);
                const sumSucc = pageData.reduce((a, b) => a + b.succeeded, 0);
                const sumFail = pageData.reduce((a, b) => a + b.failed, 0);
                const sumPend = pageData.reduce((a, b) => a + b.pending, 0);
                const finished = sumSucc + sumFail;
                return (
                  <Table.Summary fixed>
                    <Table.Summary.Row
                      style={{
                        backgroundColor: 'var(--ant-color-fill-tertiary)',
                        fontWeight: 700,
                      }}
                    >
                      <Table.Summary.Cell index={0}>
                        合计（{pageData.length} 天）
                      </Table.Summary.Cell>
                      <Table.Summary.Cell index={1} align="right">
                        {sumImp.toLocaleString()}
                      </Table.Summary.Cell>
                      <Table.Summary.Cell index={2} align="right">
                        <span style={{ color: 'var(--ant-green-8)' }}>
                          {sumSucc.toLocaleString()}
                        </span>
                      </Table.Summary.Cell>
                      <Table.Summary.Cell index={3} align="right">
                        <span style={{ color: 'var(--ant-red-7)' }}>
                          {sumFail.toLocaleString()}
                        </span>
                      </Table.Summary.Cell>
                      <Table.Summary.Cell index={4} align="right">
                        {sumPend.toLocaleString()}
                      </Table.Summary.Cell>
                      <Table.Summary.Cell index={5}>
                        {finished > 0
                          ? `${pct(sumSucc, finished).toFixed(1)}%`
                          : '-'}
                      </Table.Summary.Cell>
                      <Table.Summary.Cell index={6} />
                    </Table.Summary.Row>
                  </Table.Summary>
                );
              }}
            />
          )}
        </Card>
      )}

      {/* 第 1 层：6 张极简高密度 BI 指标卡 */}
      <Row gutter={[14, 14]} align="stretch">
        <Col xs={24} sm={12} md={8} xxl={4}>
          <KpiMetricCard
            title="累计入库总量"
            value={total}
            percent={100}
            tone="blue"
            loading={isLoading}
            footerText="业务线在库作品 / 稿件"
            actionLabel="进工作台"
            onClick={() => history.push(meta.workPath)}
          />
        </Col>
        <Col xs={24} sm={12} md={8} xxl={4}>
          <KpiMetricCard
            title="待质检 / 审核"
            value={pending}
            suffixText={pending > 0 ? '待处理' : '已清零'}
            percent={pct(pending, total)}
            tone="amber"
            valueHighlight={pending > 0 ? 'warning' : 'default'}
            loading={isLoading}
            footerText="等待内部流转审核"
            actionLabel={access.canAuditData ? '去审核' : '查看'}
            onClick={() =>
              history.push(access.canAuditData ? meta.auditPath : meta.workPath)
            }
          />
        </Col>
        <Col xs={24} sm={12} md={8} xxl={4}>
          <KpiMetricCard
            title="内审已通过"
            value={approved}
            suffixText={`${passRate.toFixed(1)}%`}
            percent={passRate}
            tone="green"
            valueHighlight="positive"
            loading={isLoading}
            footerText="已达到交付上线标准"
          />
        </Col>
        <Col xs={24} sm={12} md={8} xxl={4}>
          <KpiMetricCard
            title={meta.onlineLabel}
            value={online}
            suffixText={`${pct(online, total)}%`}
            percent={pct(online, total)}
            tone="cyan"
            loading={isLoading}
            footerText="正式发布上线交付"
          />
        </Col>
        <Col xs={24} sm={12} md={8} xxl={4}>
          <KpiMetricCard
            title={meta.extraLabel}
            value={extraCount}
            tone="indigo"
            loading={isLoading}
            footerText="业务专属扩展维度"
          />
        </Col>
        <Col xs={24} sm={12} md={8} xxl={4}>
          <KpiMetricCard
            title="质检驳回数"
            value={rejected}
            suffixText={`${pct(rejected, total)}%`}
            percent={pct(rejected, total)}
            tone="red"
            valueHighlight={rejected > 0 ? 'danger' : 'default'}
            loading={isLoading}
            footerText="需机构修改重提"
          />
        </Col>
      </Row>

      {/* 第 2 层：转化漏斗 + 结构环形图 */}
      <Row gutter={[16, 16]} align="stretch">
        <Col xs={24} lg={13}>
          <Card
            variant="outlined"
            title="业务线全链路转化漏斗"
            extra={
              <Text
                style={{
                  fontSize: 12,
                  color: 'var(--ant-color-text-secondary)',
                }}
              >
                入库 → 质检 → 上线
              </Text>
            }
            style={{
              borderRadius: 12,
              borderColor: 'var(--ant-color-border-secondary)',
              height: '100%',
            }}
          >
            <BiConversionFunnel
              stages={funnelStages}
              onStageClick={() => history.push(meta.workPath)}
            />
          </Card>
        </Col>

        <Col xs={24} lg={11}>
          <Card
            variant="outlined"
            title={meta.bucketTitle}
            style={{
              borderRadius: 12,
              borderColor: 'var(--ant-color-border-secondary)',
              height: '100%',
            }}
          >
            <BiDonutChart
              centerTitle="结构总量"
              slices={bucketSlices}
              emptyText="暂无频道 / 阵地分布数据"
            />
          </Card>
        </Col>
      </Row>

      {/* 第 3 层：合作机构产质量对比图 */}
      {!access.isSupplier && (
        <Card
          variant="outlined"
          title="合作机构产质量对比（累计提报 vs 内审通过）"
          style={{
            borderRadius: 12,
            borderColor: 'var(--ant-color-border-secondary)',
          }}
        >
          <BiOrgCompareChart
            items={orgCompareItems}
            primaryLabel="累计提报份额"
            secondaryLabel="内审通过贡献"
            highlightLabel={meta.onlineLabel}
          />
        </Card>
      )}

      {/* 第 4 层：多维数据透视表 */}
      <Card
        variant="outlined"
        style={{
          borderRadius: 12,
          borderColor: 'var(--ant-color-border-secondary)',
        }}
        styles={{ body: { padding: '14px 16px' } }}
      >
        <Flex
          justify="space-between"
          align="center"
          wrap="wrap"
          gap={12}
          style={{ marginBottom: 14 }}
        >
          <Flex align="center" gap={12} wrap="wrap">
            <Text
              strong
              style={{ fontSize: 14.5, color: 'var(--ant-color-text-heading)' }}
            >
              多维数据透视表
            </Text>
            {!access.isSupplier && (
              <Segmented
                value={tableTab}
                onChange={(val) => setTableTab(val as 'suppliers' | 'creators')}
                options={[
                  { label: '按合作机构透视', value: 'suppliers' },
                  { label: '按作者 / 制作人透视', value: 'creators' },
                ]}
              />
            )}
          </Flex>

          <Flex align="center" gap={8} wrap="wrap">
            <Input
              allowClear
              prefix={
                <SearchOutlined
                  style={{ color: 'var(--ant-color-text-secondary)' }}
                />
              }
              placeholder="搜索机构或作者姓名"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              style={{ width: 200 }}
            />
            <Button onClick={handleExportCsv}>导出透视表 CSV</Button>
          </Flex>
        </Flex>

        {tableTab === 'suppliers' && !access.isSupplier ? (
          <Table<BizSupplierStat>
            rowKey="orgId"
            size="middle"
            bordered
            loading={isLoading}
            pagination={false}
            dataSource={filteredSuppliers}
            columns={supplierColumns}
            scroll={{ x: 860 }}
            summary={(pageData) => {
              if (pageData.length === 0) return null;
              const sTotal = pageData.reduce((a, b) => a + b.total, 0);
              const sPending = pageData.reduce((a, b) => a + b.pending, 0);
              const sApproved = pageData.reduce((a, b) => a + b.approved, 0);
              const sRejected = pageData.reduce((a, b) => a + b.rejected, 0);
              const sOnline = pageData.reduce((a, b) => a + b.online, 0);
              return (
                <Table.Summary fixed>
                  <Table.Summary.Row
                    style={{
                      backgroundColor: 'var(--ant-color-fill-tertiary)',
                      fontWeight: 700,
                    }}
                  >
                    <Table.Summary.Cell index={0}>
                      合计（{pageData.length} 家机构）
                    </Table.Summary.Cell>
                    <Table.Summary.Cell index={1} align="right">
                      {sTotal.toLocaleString()}
                    </Table.Summary.Cell>
                    <Table.Summary.Cell index={2}>
                      {pct(sTotal, total).toFixed(1)}%
                    </Table.Summary.Cell>
                    <Table.Summary.Cell index={3} align="right">
                      {sPending.toLocaleString()}
                    </Table.Summary.Cell>
                    <Table.Summary.Cell index={4} align="right">
                      <span style={{ color: 'var(--ant-green-8)' }}>
                        {sApproved.toLocaleString()}
                      </span>
                    </Table.Summary.Cell>
                    <Table.Summary.Cell index={5} align="right">
                      {sRejected.toLocaleString()}
                    </Table.Summary.Cell>
                    <Table.Summary.Cell index={6} align="right">
                      {sOnline.toLocaleString()}
                    </Table.Summary.Cell>
                    <Table.Summary.Cell index={7} align="right">
                      {pct(sApproved, sTotal).toFixed(1)}%
                    </Table.Summary.Cell>
                  </Table.Summary.Row>
                </Table.Summary>
              );
            }}
          />
        ) : (
          <Table<BizCreatorStat>
            rowKey={(r) => `${r.orgName}_${r.creatorName}`}
            size="middle"
            bordered
            loading={isLoading}
            pagination={{ pageSize: 12, showSizeChanger: false }}
            dataSource={filteredCreators}
            columns={creatorColumns}
            scroll={{ x: 760 }}
            summary={(pageData) => {
              if (pageData.length === 0) return null;
              const sTotal = pageData.reduce((a, b) => a + b.total, 0);
              const sApproved = pageData.reduce((a, b) => a + b.approved, 0);
              const sOnline = pageData.reduce((a, b) => a + b.online, 0);
              return (
                <Table.Summary fixed>
                  <Table.Summary.Row
                    style={{
                      backgroundColor: 'var(--ant-color-fill-tertiary)',
                      fontWeight: 700,
                    }}
                  >
                    <Table.Summary.Cell index={0}>
                      当页小计（{pageData.length} 人）
                    </Table.Summary.Cell>
                    <Table.Summary.Cell index={1} align="right">
                      {sTotal.toLocaleString()}
                    </Table.Summary.Cell>
                    <Table.Summary.Cell index={2}>—</Table.Summary.Cell>
                    <Table.Summary.Cell index={3} align="right">
                      <span style={{ color: 'var(--ant-green-8)' }}>
                        {sApproved.toLocaleString()}
                      </span>
                    </Table.Summary.Cell>
                    <Table.Summary.Cell index={4} align="right">
                      {sOnline.toLocaleString()}
                    </Table.Summary.Cell>
                    <Table.Summary.Cell index={5} align="right">
                      {pct(sApproved, sTotal).toFixed(1)}%
                    </Table.Summary.Cell>
                  </Table.Summary.Row>
                </Table.Summary>
              );
            }}
          />
        )}
      </Card>
    </Flex>
  );

  if (embedded) return inner;
  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {inner}
    </PageContainer>
  );
};
