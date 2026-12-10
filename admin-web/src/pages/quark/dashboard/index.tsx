import { SearchOutlined } from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { history, useAccess } from '@umijs/max';
import {
  Alert,
  Button,
  Card,
  Col,
  DatePicker,
  Flex,
  Input,
  Row,
  Segmented,
  Select,
  Space,
  Table,
  Tag,
  Typography,
  theme,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import {
  BiConversionFunnel,
  BiDonutChart,
  BiOrgCompareChart,
  BrandLogo,
  KpiMetricCard,
  PlatformLogo,
} from '@/components';
import { quarkApi } from '@/services/manage/quark';
import type {
  QuarkDashboardMakerStat,
  QuarkDashboardOrgStat,
} from '@/services/manage/types';

const { Text } = Typography;
const { RangePicker } = DatePicker;

const LEVEL_META = [
  { key: 'S', label: 'S 级', color: 'gold9', extra: '头部优质' },
  { key: 'A', label: 'A 级', color: 'blue8', extra: '重点达人' },
  { key: 'B', label: 'B 级', color: 'green8', extra: '标准达标' },
  { key: 'C', label: 'C 级', color: 'colorTextSecondary', extra: '基础备选' },
  { key: 'D', label: 'D 级', color: 'red8', extra: '待观察/淘汰' },
] as const;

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

/** 表格单元格内嵌微缩数据条 */
const CellDataBar: React.FC<{
  value: number;
  total: number;
  color?: string;
  countText?: string;
}> = ({ value, total, color, countText }) => {
  const { token } = theme.useToken();
  const ratio = pct(value, total);
  return (
    <Flex vertical gap={3} style={{ minWidth: 92 }}>
      <Flex justify="space-between" align="center" gap={6}>
        {countText && (
          <Text
            style={{
              fontSize: 12.5,
              fontWeight: 600,
              color: token.colorText,
              fontVariantNumeric: 'tabular-nums',
            }}
          >
            {countText}
          </Text>
        )}
        <Text
          style={{
            fontSize: 11.5,
            color: token.colorTextSecondary,
            fontVariantNumeric: 'tabular-nums',
            marginLeft: 'auto',
          }}
        >
          {ratio.toFixed(1)}%
        </Text>
      </Flex>
      <div
        style={{
          height: 4,
          width: '100%',
          borderRadius: 999,
          backgroundColor: token.colorFillSecondary,
          overflow: 'hidden',
        }}
      >
        <div
          style={{
            height: '100%',
            width: `${ratio > 0 ? Math.max(ratio, 3) : 0}%`,
            borderRadius: 999,
            backgroundColor: color || token.blue7,
          }}
        />
      </div>
    </Flex>
  );
};

interface OrgGroupPivotRow {
  key: string;
  label: string;
  subLabel?: string;
  isGroupRow: boolean;
  total: number;
  approved: number;
  rejected: number;
  distributed: number;
  customerApproved: number;
  makerCount: number;
  children?: OrgGroupPivotRow[];
}

type BoardMode = 'submit' | 'auth';
type PivotDimension = 'orgs' | 'org_groups' | 'makers';

const QuarkDashboardPage: React.FC<{ embedded?: boolean }> = ({ embedded }) => {
  const { token } = theme.useToken();
  const access = useAccess();

  const [boardMode, setBoardMode] = useState<BoardMode>('submit');
  const [orgFilter, setOrgFilter] = useState<number>(0);
  const [dateField, setDateField] = useState<'storage' | 'distribute'>(
    'storage',
  );
  const [dateRange, setDateRange] = useState<[string, string]>(['', '']);
  const [pivotDim, setPivotDim] = useState<PivotDimension>(
    access.isSupplier ? 'org_groups' : 'orgs',
  );
  const [pivotKeyword, setPivotKeyword] = useState<string>('');

  const { data: orgs = [] } = useQuery({
    queryKey: ['quarkOrgs'],
    enabled: !access.isSupplier,
    queryFn: ({ signal }) => quarkApi.listQuarkOrgs(signal),
  });

  const scopedOrgId =
    !access.isSupplier && orgFilter > 0 ? orgFilter : undefined;

  const {
    data: analytics,
    isLoading: analyticsLoading,
    isError: analyticsError,
    error: analyticsErrObj,
    refetch: refetchAnalytics,
  } = useQuery({
    queryKey: [
      'quarkDashboardAnalytics',
      scopedOrgId ?? 0,
      dateRange[0],
      dateRange[1],
      dateRange[0] || dateRange[1] ? dateField : '',
    ],
    enabled: boardMode === 'submit',
    subscribed: boardMode === 'submit',
    queryFn: ({ signal }) =>
      quarkApi.getQuarkDashboardAnalytics(
        {
          orgId: scopedOrgId,
          startDate: dateRange[0] || undefined,
          endDate: dateRange[1] || undefined,
          dateField: dateRange[0] || dateRange[1] ? dateField : undefined,
        },
        signal,
      ),
    placeholderData: keepPreviousData,
  });

  const {
    data: authSummary,
    isLoading: authLoading,
    isError: authError,
    error: authErrObj,
    refetch: refetchAuthSummary,
  } = useQuery({
    queryKey: ['quarkSummary', scopedOrgId ?? 0],
    enabled: boardMode === 'auth',
    subscribed: boardMode === 'auth',
    queryFn: ({ signal }) => quarkApi.getQuarkSummary(scopedOrgId, signal),
    placeholderData: keepPreviousData,
  });

  const sum = analytics?.summary;
  const total = sum?.total || 0;
  const pendingReview = sum?.pendingReview || 0;
  const readyExport = sum?.readyExport || 0;
  const exported = sum?.exported || 0;
  const approvedTotal = readyExport + exported;
  const distributed = sum?.distributed || 0;
  const customerApproved = sum?.customerApproved || 0;
  const customerRejected = sum?.customerRejected || 0;
  const customerPending = sum?.customerPending || 0;
  const dedupKeyCount = sum?.dedupKeyCount || 0;
  const historyRowCount = sum?.historyRowCount || 0;

  const levelStats = analytics?.levelStats || {};
  const levelTotal = useMemo(
    () =>
      LEVEL_META.reduce((acc, item) => acc + (levelStats[item.key] || 0), 0),
    [levelStats],
  );
  const saTotal = (levelStats.S || 0) + (levelStats.A || 0);

  const funnelStages = useMemo(
    () => [
      {
        key: 'all',
        label: '提报入库总数',
        subLabel: '全量在库池',
        value: total,
        color: token.blue8,
      },
      {
        key: 'ready',
        label: '内部审核通过',
        subLabel: '含待导出 + 已导出',
        value: approvedTotal,
        color: token.geekblue8,
      },
      {
        key: 'distributed',
        label: '已交付客户',
        subLabel: '分发表已发出',
        value: distributed,
        color: token.cyan8,
      },
      {
        key: 'customer_approved',
        label: '客户审核通过',
        subLabel: '客户回执确认',
        value: customerApproved,
        color: token.green8,
      },
      {
        key: 'sa',
        label: 'S / A 级优质',
        subLabel: '高价值引入池',
        value: saTotal,
        color: token.gold9,
      },
    ],
    [total, approvedTotal, distributed, customerApproved, saTotal, token],
  );

  const levelSlices = useMemo(
    () =>
      LEVEL_META.map((item) => ({
        key: item.key,
        label: item.label,
        value: levelStats[item.key] || 0,
        color: token[item.color],
        extra: item.extra,
      })),
    [levelStats, token],
  );

  const orgCompareItems = useMemo(
    () =>
      [...(analytics?.organizations || [])]
        .sort(
          (a, b) =>
            b.customerApproved - a.customerApproved || b.total - a.total,
        )
        .map((org) => ({
          key: String(org.orgId),
          name: org.orgName,
          primaryValue: org.total,
          secondaryValue: org.customerApproved,
          passRate: pct(org.customerApproved, org.distributed),
          highlightCount: org.customerSA,
        })),
    [analytics?.organizations],
  );

  const keywordNorm = pivotKeyword.trim().toLowerCase();

  const filteredOrgs = useMemo(() => {
    const list = analytics?.organizations || [];
    if (!keywordNorm) return list;
    return list.filter((x) => x.orgName.toLowerCase().includes(keywordNorm));
  }, [analytics?.organizations, keywordNorm]);

  const filteredMakers = useMemo(() => {
    const list = analytics?.makers || [];
    if (!keywordNorm) return list;
    return list.filter(
      (x) =>
        x.reporter.toLowerCase().includes(keywordNorm) ||
        x.orgName.toLowerCase().includes(keywordNorm) ||
        (x.groupName || '').toLowerCase().includes(keywordNorm),
    );
  }, [analytics?.makers, keywordNorm]);

  /** 按 机构 × 小组 聚合透视，支持下钻展开至小组内制作人 */
  const orgGroupRows = useMemo<OrgGroupPivotRow[]>(() => {
    const makers = analytics?.makers || [];
    const map = new Map<string, OrgGroupPivotRow>();

    for (const m of makers) {
      const grp = m.groupName?.trim() || '未分小组';
      const groupKey = `${m.orgId}::${grp}`;
      let parent = map.get(groupKey);
      if (!parent) {
        parent = {
          key: groupKey,
          label: `${m.orgName} · ${grp}`,
          subLabel: m.orgName,
          isGroupRow: true,
          total: 0,
          approved: 0,
          rejected: 0,
          distributed: 0,
          customerApproved: 0,
          makerCount: 0,
          children: [],
        };
        map.set(groupKey, parent);
      }
      parent.total += m.total;
      parent.approved += m.approved;
      parent.rejected += m.rejected;
      parent.distributed += m.distributed;
      parent.customerApproved += m.customerApproved;
      parent.makerCount += 1;
      parent.children?.push({
        key: `${groupKey}::${m.reporter}`,
        label: m.reporter,
        subLabel: grp,
        isGroupRow: false,
        total: m.total,
        approved: m.approved,
        rejected: m.rejected,
        distributed: m.distributed,
        customerApproved: m.customerApproved,
        makerCount: 1,
      });
    }

    const rows = Array.from(map.values()).sort(
      (a, b) => b.total - a.total || b.customerApproved - a.customerApproved,
    );
    if (!keywordNorm) return rows;
    return rows.filter(
      (r) =>
        r.label.toLowerCase().includes(keywordNorm) ||
        r.children?.some((c) => c.label.toLowerCase().includes(keywordNorm)),
    );
  }, [analytics?.makers, keywordNorm]);

  const makerTotalSum = useMemo(
    () => (analytics?.makers || []).reduce((acc, m) => acc + m.total, 0),
    [analytics?.makers],
  );
  const makerApprovedSum = useMemo(
    () =>
      (analytics?.makers || []).reduce((acc, m) => acc + m.customerApproved, 0),
    [analytics?.makers],
  );

  const goToAuthWithFilter = (params: Record<string, string>) => {
    const qs = new URLSearchParams(params);
    if (!access.isSupplier && orgFilter > 0) {
      qs.set('orgId', String(orgFilter));
    }
    history.push(`/quark/auth?${qs.toString()}`);
  };

  const handleRefresh = () => {
    void (boardMode === 'submit' ? refetchAnalytics() : refetchAuthSummary());
  };

  const handleExportPivotCsv = () => {
    if (pivotDim === 'orgs') {
      downloadCsv(
        '夸克引入_机构透视汇总.csv',
        [
          '合作机构',
          '提报总数',
          '提报份额(%)',
          '内审通过',
          '终审未通过',
          '待终审',
          '已交付客户',
          '客户通过',
          '通过贡献占比(%)',
          '客户通过率(%)',
          'S/A优质数',
        ],
        filteredOrgs.map((r) => [
          r.orgName,
          r.total,
          pct(r.total, total),
          r.approved,
          r.rejected,
          r.pendingReview,
          r.distributed,
          r.customerApproved,
          pct(r.customerApproved, customerApproved),
          pct(r.customerApproved, r.distributed),
          r.customerSA,
        ]),
      );
      return;
    }

    if (pivotDim === 'org_groups') {
      downloadCsv(
        '夸克引入_机构小组透视.csv',
        [
          '机构与作业小组',
          '下辖制作人数',
          '提报总数',
          '内审通过',
          '内审驳回',
          '已交付客户',
          '客户通过',
          '客户通过率(%)',
        ],
        orgGroupRows.map((r) => [
          r.label,
          r.makerCount,
          r.total,
          r.approved,
          r.rejected,
          r.distributed,
          r.customerApproved,
          pct(r.customerApproved, r.distributed),
        ]),
      );
      return;
    }

    downloadCsv(
      '夸克引入_制作人产出透视.csv',
      [
        '提报人',
        '合作机构',
        '作业小组',
        '提报总数',
        '内审通过',
        '内审驳回',
        '已交付客户',
        '客户通过',
        '客户通过率(%)',
      ],
      filteredMakers.map((r) => [
        r.reporter,
        r.orgName,
        r.groupName || '未分组',
        r.total,
        r.approved,
        r.rejected,
        r.distributed,
        r.customerApproved,
        pct(r.customerApproved, r.distributed),
      ]),
    );
  };

  const orgColumns: ColumnsType<QuarkDashboardOrgStat> = [
    {
      title: '合作机构',
      dataIndex: 'orgName',
      width: 150,
      fixed: 'left',
      render: (name: string) => <Text strong>{name}</Text>,
    },
    {
      title: '提报与内部初审',
      children: [
        {
          title: '提报总数',
          dataIndex: 'total',
          align: 'right',
          width: 110,
          sorter: (a, b) => a.total - b.total,
          render: (val: number) => (
            <Text strong style={{ fontVariantNumeric: 'tabular-nums' }}>
              {val.toLocaleString()}
            </Text>
          ),
        },
        {
          title: '提报份额',
          key: 'submitShare',
          width: 130,
          render: (_: unknown, r) => (
            <CellDataBar value={r.total} total={total} color={token.blue7} />
          ),
        },
        {
          title: '内审通过',
          dataIndex: 'approved',
          align: 'right',
          width: 105,
          render: (val: number) => (
            <span style={{ fontVariantNumeric: 'tabular-nums' }}>
              {val.toLocaleString()}
            </span>
          ),
        },
        {
          title: '终审未通过',
          dataIndex: 'rejected',
          align: 'right',
          width: 105,
          render: (val: number) =>
            val > 0 ? (
              <Text
                type="danger"
                style={{ fontVariantNumeric: 'tabular-nums' }}
              >
                {val.toLocaleString()}
              </Text>
            ) : (
              <Text type="secondary">0</Text>
            ),
        },
        {
          title: '待终审',
          dataIndex: 'pendingReview',
          align: 'right',
          width: 90,
          render: (val: number) =>
            val > 0 ? (
              <Text style={{ color: token.gold9, fontWeight: 600 }}>
                {val.toLocaleString()}
              </Text>
            ) : (
              <Text type="secondary">0</Text>
            ),
        },
      ],
    },
    {
      title: '客户交付与质量回执',
      children: [
        {
          title: '已交付客户',
          dataIndex: 'distributed',
          align: 'right',
          width: 110,
          render: (val: number) => (
            <span style={{ fontVariantNumeric: 'tabular-nums' }}>
              {val.toLocaleString()}
            </span>
          ),
        },
        {
          title: '客户通过',
          dataIndex: 'customerApproved',
          align: 'right',
          width: 110,
          sorter: (a, b) => a.customerApproved - b.customerApproved,
          render: (val: number) => (
            <Text
              strong
              style={{
                color: token.green8,
                fontVariantNumeric: 'tabular-nums',
              }}
            >
              {val.toLocaleString()}
            </Text>
          ),
        },
        {
          title: '通过贡献占比',
          key: 'approvedShare',
          width: 135,
          render: (_: unknown, r) => (
            <CellDataBar
              value={r.customerApproved}
              total={customerApproved}
              color={token.green8}
            />
          ),
        },
        {
          title: '客户通过率',
          key: 'passRate',
          align: 'right',
          width: 105,
          sorter: (a, b) =>
            pct(a.customerApproved, a.distributed) -
            pct(b.customerApproved, b.distributed),
          render: (_: unknown, r) => {
            const rate = pct(r.customerApproved, r.distributed);
            return (
              <Tag
                color={rate >= 30 ? 'success' : rate >= 15 ? 'blue' : 'default'}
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
        {
          title: 'S / A 优质数',
          dataIndex: 'customerSA',
          align: 'right',
          width: 110,
          sorter: (a, b) => a.customerSA - b.customerSA,
          render: (val: number) => (
            <Text strong style={{ fontVariantNumeric: 'tabular-nums' }}>
              {val.toLocaleString()}
            </Text>
          ),
        },
      ],
    },
  ];

  const orgGroupColumns: ColumnsType<OrgGroupPivotRow> = [
    {
      title: '机构 · 作业小组（可展开制作人）',
      dataIndex: 'label',
      width: 240,
      fixed: 'left',
      render: (val: string, r) => (
        <Flex align="center" gap={8}>
          <Text strong={r.isGroupRow}>{val}</Text>
          {r.isGroupRow && (
            <Tag style={{ marginInlineEnd: 0, fontSize: 11 }}>
              {r.makerCount} 人
            </Tag>
          )}
        </Flex>
      ),
    },
    {
      title: '提报与内审',
      children: [
        {
          title: '提报总数',
          dataIndex: 'total',
          align: 'right',
          width: 110,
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
          width: 130,
          render: (_: unknown, r) => (
            <CellDataBar
              value={r.total}
              total={makerTotalSum || total}
              color={token.blue7}
            />
          ),
        },
        {
          title: '内审通过',
          dataIndex: 'approved',
          align: 'right',
          width: 100,
          render: (val: number) => val.toLocaleString(),
        },
        {
          title: '内审驳回',
          dataIndex: 'rejected',
          align: 'right',
          width: 95,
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
      title: '客户回执',
      children: [
        {
          title: '已交付',
          dataIndex: 'distributed',
          align: 'right',
          width: 100,
          render: (val: number) => val.toLocaleString(),
        },
        {
          title: '客户通过',
          dataIndex: 'customerApproved',
          align: 'right',
          width: 105,
          render: (val: number) => (
            <Text strong style={{ color: token.green8 }}>
              {val.toLocaleString()}
            </Text>
          ),
        },
        {
          title: '通过贡献占比',
          key: 'approvedShare',
          width: 130,
          render: (_: unknown, r) => (
            <CellDataBar
              value={r.customerApproved}
              total={makerApprovedSum || customerApproved}
              color={token.green8}
            />
          ),
        },
        {
          title: '通过率',
          key: 'rate',
          align: 'right',
          width: 96,
          render: (_: unknown, r) => {
            const rate = pct(r.customerApproved, r.distributed);
            return (
              <Tag
                color={rate >= 30 ? 'success' : rate >= 15 ? 'blue' : 'default'}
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

  const makerColumns: ColumnsType<QuarkDashboardMakerStat> = [
    {
      title: '制作人 / 归属小组',
      dataIndex: 'reporter',
      width: 220,
      fixed: 'left',
      render: (name: string, r) => (
        <Flex vertical gap={2}>
          <Text strong>{name}</Text>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {r.orgName} · {r.groupName || '未分组'}
          </Text>
        </Flex>
      ),
    },
    {
      title: '提报与内审',
      children: [
        {
          title: '提报总数',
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
          key: 'makerShare',
          width: 130,
          render: (_: unknown, r) => (
            <CellDataBar
              value={r.total}
              total={makerTotalSum || total}
              color={token.blue7}
            />
          ),
        },
        {
          title: '内审通过',
          dataIndex: 'approved',
          align: 'right',
          width: 100,
          render: (val: number) => val.toLocaleString(),
        },
        {
          title: '内审驳回',
          dataIndex: 'rejected',
          align: 'right',
          width: 95,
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
      title: '客户回执',
      children: [
        {
          title: '已交付',
          dataIndex: 'distributed',
          align: 'right',
          width: 100,
          render: (val: number) => val.toLocaleString(),
        },
        {
          title: '客户通过',
          dataIndex: 'customerApproved',
          align: 'right',
          width: 105,
          sorter: (a, b) => a.customerApproved - b.customerApproved,
          render: (val: number) => (
            <Text strong style={{ color: token.green8 }}>
              {val.toLocaleString()}
            </Text>
          ),
        },
        {
          title: '通过贡献占比',
          key: 'makerApprovedShare',
          width: 130,
          render: (_: unknown, r) => (
            <CellDataBar
              value={r.customerApproved}
              total={makerApprovedSum || customerApproved}
              color={token.green8}
            />
          ),
        },
        {
          title: '客户通过率',
          key: 'rate',
          align: 'right',
          width: 100,
          render: (_: unknown, r) => {
            const rate = pct(r.customerApproved, r.distributed);
            return (
              <Tag
                color={rate >= 30 ? 'success' : rate >= 15 ? 'blue' : 'default'}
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

  const authTotal = authSummary?.total || 0;
  const authLinked = authSummary?.linkedCount || 0;
  const authSuccess = authSummary?.authSuccess || 0;
  const authPending = authSummary?.authPending || 0;
  const authFailed = authSummary?.authFailed || 0;
  const authRevoked = authSummary?.authRevoked || 0;
  const authYear2025 = authSummary?.year2025Count || 0;
  const authHighValue = authSummary?.highValueCount || 0;
  const douyinSuccess = authSummary?.douyinSuccess || 0;
  const douyinFailed = authSummary?.douyinFailed || 0;
  const xhsSuccess = authSummary?.xhsSuccess || 0;
  const xhsFailed = authSummary?.xhsFailed || 0;

  const authDonutSlices = useMemo(
    () => [
      {
        key: 'success',
        label: '有效已授权',
        value: authSuccess,
        color: token.green8,
      },
      {
        key: 'pending',
        label: '待授权 / 流程中',
        value: authPending,
        color: token.blue8,
      },
      {
        key: 'failed',
        label: '授权失败',
        value: authFailed,
        color: token.red8,
      },
      {
        key: 'revoked',
        label: '已取消授权',
        value: authRevoked,
        color: token.colorTextTertiary,
      },
    ],
    [authSuccess, authPending, authFailed, authRevoked, token],
  );

  const douyinTotal = authSummary?.douyinTotal;
  const xhsTotal = authSummary?.xhsTotal;

  const authPlatformRows = useMemo(
    () => [
      {
        key: 'douyin',
        platform: 'douyin' as const,
        name: '抖音',
        success: douyinSuccess,
        failed: douyinFailed,
        total: douyinTotal ?? douyinSuccess + douyinFailed,
      },
      {
        key: 'xhs',
        platform: 'xhs' as const,
        name: '小红书',
        success: xhsSuccess,
        failed: xhsFailed,
        total: xhsTotal ?? xhsSuccess + xhsFailed,
      },
    ],
    [douyinTotal, douyinSuccess, douyinFailed, xhsTotal, xhsSuccess, xhsFailed],
  );

  const pivotOptions = useMemo(() => {
    const opts: { label: string; value: PivotDimension }[] = [];
    if (!access.isSupplier) {
      opts.push({ label: '按合作机构透视', value: 'orgs' });
    }
    opts.push({ label: '按机构 × 小组透视', value: 'org_groups' });
    opts.push({ label: '按提报制作人透视', value: 'makers' });
    return opts;
  }, [access.isSupplier]);

  const inner = (
    <Flex vertical gap={16}>
      {/* 顶部控制条：项目品牌 + 看板切换 + 合作机构筛选 */}
      <Card
        variant="outlined"
        style={{ borderRadius: 12, borderColor: token.colorBorderSecondary }}
        styles={{ body: { padding: '12px 16px' } }}
      >
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <Flex align="center" gap={12} wrap="wrap">
            <Flex align="center" gap={8}>
              <BrandLogo brand="quark" size={20} />
              <Text strong style={{ fontSize: 15, color: token.colorText }}>
                阿里 · 夸克引入看板
              </Text>
            </Flex>
            <Segmented
              value={boardMode}
              onChange={(val) => setBoardMode(val as BoardMode)}
              options={[
                { label: '账号提报看板', value: 'submit' },
                { label: '夸克授权看板', value: 'auth' },
              ]}
            />
          </Flex>

          <Flex align="center" gap={10} wrap="wrap">
            {boardMode === 'submit' && (
              <Space wrap size={6}>
                <Segmented
                  size="small"
                  value={dateField}
                  onChange={(v) => setDateField(v as 'storage' | 'distribute')}
                  options={[
                    { label: '入库时间', value: 'storage' },
                    { label: '分发时间', value: 'distribute' },
                  ]}
                />
                <Button
                  size="small"
                  type={!dateRange[0] && !dateRange[1] ? 'primary' : 'default'}
                  onClick={() => setDateRange(['', ''])}
                >
                  全部
                </Button>
                <Button
                  size="small"
                  onClick={() =>
                    setDateRange([
                      dayjs().subtract(6, 'day').format('YYYY-MM-DD'),
                      dayjs().format('YYYY-MM-DD'),
                    ])
                  }
                >
                  近7天
                </Button>
                <Button
                  size="small"
                  onClick={() =>
                    setDateRange([
                      dayjs().subtract(29, 'day').format('YYYY-MM-DD'),
                      dayjs().format('YYYY-MM-DD'),
                    ])
                  }
                >
                  近30天
                </Button>
                <Button
                  size="small"
                  onClick={() =>
                    setDateRange([
                      dayjs().startOf('month').format('YYYY-MM-DD'),
                      dayjs().format('YYYY-MM-DD'),
                    ])
                  }
                >
                  本月
                </Button>
                <RangePicker
                  size="small"
                  style={{ width: 215 }}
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
                  }}
                />
              </Space>
            )}
            {boardMode === 'submit' && (
              <Text style={{ fontSize: 12, color: token.colorTextSecondary }}>
                查重底库：{dedupKeyCount.toLocaleString()} 键 / 历史{' '}
                {historyRowCount.toLocaleString()} 条
              </Text>
            )}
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
              onClick={handleRefresh}
              loading={analyticsLoading || authLoading}
            >
              刷新
            </Button>
          </Flex>
        </Flex>
      </Card>

      {boardMode === 'submit' ? (
        <>
          {analyticsError && (
            <Alert
              type="error"
              showIcon
              title="账号提报看板数据加载失败"
              description={
                analyticsErrObj instanceof Error
                  ? analyticsErrObj.message
                  : '请检查网络或重新登录后重试'
              }
              action={
                <Button size="small" onClick={() => void refetchAnalytics()}>
                  重试
                </Button>
              }
            />
          )}
          {/* 第 1 层：6 张极简高密度 BI 指标卡 */}
          <Row gutter={[14, 14]} align="stretch">
            <Col xs={24} sm={12} md={8} xxl={4}>
              <KpiMetricCard
                title="提报入库总数"
                value={total}
                percent={100}
                tone="blue"
                loading={analyticsLoading}
                footerText="有效在库达人总池"
                actionLabel="看台账"
                onClick={() => history.push('/quark/accounts?track=all')}
              />
            </Col>
            <Col xs={24} sm={12} md={8} xxl={4}>
              <KpiMetricCard
                title="待终审队列"
                value={pendingReview}
                suffixText={pendingReview > 0 ? '待处理' : '已清零'}
                percent={pct(pendingReview, total)}
                tone="amber"
                valueHighlight={pendingReview > 0 ? 'warning' : 'default'}
                loading={analyticsLoading}
                footerText="等待内审复核决策"
                actionLabel={access.canQuarkInternalAudit ? '去终审' : '查看'}
                onClick={() =>
                  history.push(
                    access.canQuarkInternalAudit
                      ? '/quark/review'
                      : '/quark/accounts?track=pending',
                  )
                }
              />
            </Col>
            <Col xs={24} sm={12} md={8} xxl={4}>
              <KpiMetricCard
                title="待导出交付"
                value={readyExport}
                suffixText={readyExport > 0 ? '待打包' : undefined}
                percent={pct(readyExport, total)}
                tone="indigo"
                loading={analyticsLoading}
                footerText="内审已过待导出交付"
                actionLabel="去交付"
                onClick={() => history.push('/quark/accounts?track=ready')}
              />
            </Col>
            <Col xs={24} sm={12} md={8} xxl={4}>
              <KpiMetricCard
                title="已交付客户"
                value={distributed}
                suffixText={`${pct(distributed, total)}%`}
                percent={pct(distributed, total)}
                tone="cyan"
                loading={analyticsLoading}
                footerText={`已导出 ${exported.toLocaleString()} · 待导出 ${readyExport.toLocaleString()}`}
                actionLabel="查看"
                onClick={() => history.push('/quark/accounts')}
              />
            </Col>
            <Col xs={24} sm={12} md={8} xxl={4}>
              <KpiMetricCard
                title="客户审核通过"
                value={customerApproved}
                suffixText={`${pct(customerApproved, distributed)}%`}
                percent={pct(customerApproved, distributed)}
                tone="green"
                valueHighlight="positive"
                loading={analyticsLoading}
                footerText={`驳回 ${customerRejected.toLocaleString()} · 待判 ${customerPending.toLocaleString()}`}
                actionLabel="筛选通过"
                onClick={() =>
                  history.push('/quark/accounts?track=customer_approved')
                }
              />
            </Col>
            <Col xs={24} sm={12} md={8} xxl={4}>
              <KpiMetricCard
                title="S / A 优质账号"
                value={saTotal}
                suffixText={`${pct(saTotal, levelTotal)}%`}
                percent={pct(saTotal, levelTotal)}
                tone="purple"
                loading={analyticsLoading}
                footerText={`已定级 ${levelTotal.toLocaleString()} 个达人`}
                actionLabel="看优质"
                onClick={() =>
                  history.push(
                    '/quark/accounts?track=customer_approved&level=SA',
                  )
                }
              />
            </Col>
          </Row>

          {/* 第 2 层：两列可视化 BI 透视图（全链路漏斗 + 等级环形结构） */}
          <Row gutter={[16, 16]} align="stretch">
            <Col xs={24} lg={13}>
              <Card
                variant="outlined"
                title="全链路提报转化漏斗（入库 → S/A 优质）"
                extra={
                  <Text
                    style={{ fontSize: 12, color: token.colorTextSecondary }}
                  >
                    点击环节可钻取明细
                  </Text>
                }
                style={{
                  borderRadius: 12,
                  borderColor: token.colorBorderSecondary,
                  height: '100%',
                }}
              >
                <BiConversionFunnel
                  stages={funnelStages}
                  onStageClick={(stage) => {
                    if (stage.key === 'ready') {
                      history.push('/quark/accounts?track=ready');
                    } else if (stage.key === 'sa') {
                      history.push(
                        '/quark/accounts?track=customer_approved&level=SA',
                      );
                    } else if (stage.key === 'customer_approved') {
                      history.push('/quark/accounts?track=customer_approved');
                    } else {
                      history.push('/quark/accounts?track=all');
                    }
                  }}
                />
              </Card>
            </Col>

            <Col xs={24} lg={11}>
              <Card
                variant="outlined"
                title="客户通过账号等级结构"
                extra={
                  <Text
                    style={{ fontSize: 12, color: token.colorTextSecondary }}
                  >
                    已定级 {levelTotal.toLocaleString()} 个
                  </Text>
                }
                style={{
                  borderRadius: 12,
                  borderColor: token.colorBorderSecondary,
                  height: '100%',
                }}
              >
                <BiDonutChart
                  centerTitle="已定级总量"
                  slices={levelSlices}
                  emptyText="暂无等级分布数据"
                />
              </Card>
            </Col>
          </Row>

          {/* 第 3 层：合作机构产质量双指标对比图 */}
          {!access.isSupplier && (
            <Card
              variant="outlined"
              title="各合作机构产质量对比（提报量份额 vs 客户通过贡献）"
              extra={
                <Text style={{ fontSize: 12, color: token.colorTextSecondary }}>
                  点击机构行可快捷筛选看板范围
                </Text>
              }
              style={{
                borderRadius: 12,
                borderColor: token.colorBorderSecondary,
              }}
            >
              <BiOrgCompareChart
                items={orgCompareItems}
                onItemClick={(item) => {
                  const idNum = Number(item.key);
                  if (Number.isFinite(idNum) && idNum > 0) {
                    setOrgFilter((prev) => (prev === idNum ? 0 : idNum));
                  }
                }}
              />
            </Card>
          )}

          {/* 第 4 层：多维数据透视表 */}
          <Card
            variant="outlined"
            style={{
              borderRadius: 12,
              borderColor: token.colorBorderSecondary,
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
                <Text strong style={{ fontSize: 14.5, color: token.colorText }}>
                  多维数据透视表
                </Text>
                <Segmented
                  value={pivotDim}
                  onChange={(val) => setPivotDim(val as PivotDimension)}
                  options={pivotOptions}
                />
              </Flex>

              <Flex align="center" gap={8} wrap="wrap">
                <Input
                  allowClear
                  prefix={
                    <SearchOutlined
                      style={{ color: token.colorTextSecondary }}
                    />
                  }
                  placeholder="搜索机构 / 小组 / 制作人"
                  value={pivotKeyword}
                  onChange={(e) => setPivotKeyword(e.target.value)}
                  style={{ width: 220 }}
                />
                <Button onClick={handleExportPivotCsv}>导出透视表 CSV</Button>
              </Flex>
            </Flex>

            {!access.isSupplier && pivotDim === 'orgs' ? (
              <Table<QuarkDashboardOrgStat>
                rowKey="orgId"
                size="middle"
                bordered
                loading={analyticsLoading}
                dataSource={filteredOrgs}
                columns={orgColumns}
                pagination={false}
                scroll={{ x: 960 }}
                summary={(pageData) => {
                  if (pageData.length === 0) return null;
                  const sumTotal = pageData.reduce((s, x) => s + x.total, 0);
                  const sumApproved = pageData.reduce(
                    (s, x) => s + x.approved,
                    0,
                  );
                  const sumRejected = pageData.reduce(
                    (s, x) => s + x.rejected,
                    0,
                  );
                  const sumPending = pageData.reduce(
                    (s, x) => s + x.pendingReview,
                    0,
                  );
                  const sumDist = pageData.reduce(
                    (s, x) => s + x.distributed,
                    0,
                  );
                  const sumCustApproved = pageData.reduce(
                    (s, x) => s + x.customerApproved,
                    0,
                  );
                  const sumSA = pageData.reduce((s, x) => s + x.customerSA, 0);
                  return (
                    <Table.Summary fixed>
                      <Table.Summary.Row
                        style={{
                          backgroundColor: token.colorFillQuaternary,
                          fontWeight: 700,
                        }}
                      >
                        <Table.Summary.Cell index={0}>
                          合计（{pageData.length} 家机构）
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={1} align="right">
                          {sumTotal.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={2}>
                          {pct(sumTotal, total).toFixed(1)}%
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={3} align="right">
                          {sumApproved.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={4} align="right">
                          {sumRejected.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={5} align="right">
                          {sumPending.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={6} align="right">
                          {sumDist.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={7} align="right">
                          <span style={{ color: token.green8 }}>
                            {sumCustApproved.toLocaleString()}
                          </span>
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={8}>
                          {pct(sumCustApproved, customerApproved).toFixed(1)}%
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={9} align="right">
                          {pct(sumCustApproved, sumDist).toFixed(1)}%
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={10} align="right">
                          {sumSA.toLocaleString()}
                        </Table.Summary.Cell>
                      </Table.Summary.Row>
                    </Table.Summary>
                  );
                }}
              />
            ) : pivotDim === 'org_groups' ? (
              <Table<OrgGroupPivotRow>
                rowKey="key"
                size="middle"
                bordered
                loading={analyticsLoading}
                dataSource={orgGroupRows}
                columns={orgGroupColumns}
                pagination={{ pageSize: 12, showSizeChanger: false }}
                scroll={{ x: 920 }}
                summary={(pageData) => {
                  if (pageData.length === 0) return null;
                  const sumTotal = pageData.reduce((s, x) => s + x.total, 0);
                  const sumApproved = pageData.reduce(
                    (s, x) => s + x.approved,
                    0,
                  );
                  const sumRejected = pageData.reduce(
                    (s, x) => s + x.rejected,
                    0,
                  );
                  const sumDist = pageData.reduce(
                    (s, x) => s + x.distributed,
                    0,
                  );
                  const sumCustApproved = pageData.reduce(
                    (s, x) => s + x.customerApproved,
                    0,
                  );
                  return (
                    <Table.Summary fixed>
                      <Table.Summary.Row
                        style={{
                          backgroundColor: token.colorFillQuaternary,
                          fontWeight: 700,
                        }}
                      >
                        <Table.Summary.Cell index={0}>
                          当页小计（{pageData.length} 个小组）
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={1} align="right">
                          {sumTotal.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={2}>—</Table.Summary.Cell>
                        <Table.Summary.Cell index={3} align="right">
                          {sumApproved.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={4} align="right">
                          {sumRejected.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={5} align="right">
                          {sumDist.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={6} align="right">
                          <span style={{ color: token.green8 }}>
                            {sumCustApproved.toLocaleString()}
                          </span>
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={7}>—</Table.Summary.Cell>
                        <Table.Summary.Cell index={8} align="right">
                          {pct(sumCustApproved, sumDist).toFixed(1)}%
                        </Table.Summary.Cell>
                      </Table.Summary.Row>
                    </Table.Summary>
                  );
                }}
              />
            ) : (
              <Table<QuarkDashboardMakerStat>
                rowKey={(r) => `${r.orgId}_${r.groupName}_${r.reporter}`}
                size="middle"
                bordered
                loading={analyticsLoading}
                dataSource={filteredMakers}
                columns={makerColumns}
                pagination={{ pageSize: 12, showSizeChanger: false }}
                scroll={{ x: 920 }}
                summary={(pageData) => {
                  if (pageData.length === 0) return null;
                  const sumTotal = pageData.reduce((s, x) => s + x.total, 0);
                  const sumApproved = pageData.reduce(
                    (s, x) => s + x.approved,
                    0,
                  );
                  const sumRejected = pageData.reduce(
                    (s, x) => s + x.rejected,
                    0,
                  );
                  const sumDist = pageData.reduce(
                    (s, x) => s + x.distributed,
                    0,
                  );
                  const sumCustApproved = pageData.reduce(
                    (s, x) => s + x.customerApproved,
                    0,
                  );
                  return (
                    <Table.Summary fixed>
                      <Table.Summary.Row
                        style={{
                          backgroundColor: token.colorFillQuaternary,
                          fontWeight: 700,
                        }}
                      >
                        <Table.Summary.Cell index={0}>
                          当页小计（{pageData.length} 名制作人）
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={1} align="right">
                          {sumTotal.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={2}>—</Table.Summary.Cell>
                        <Table.Summary.Cell index={3} align="right">
                          {sumApproved.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={4} align="right">
                          {sumRejected.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={5} align="right">
                          {sumDist.toLocaleString()}
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={6} align="right">
                          <span style={{ color: token.green8 }}>
                            {sumCustApproved.toLocaleString()}
                          </span>
                        </Table.Summary.Cell>
                        <Table.Summary.Cell index={7}>—</Table.Summary.Cell>
                        <Table.Summary.Cell index={8} align="right">
                          {pct(sumCustApproved, sumDist).toFixed(1)}%
                        </Table.Summary.Cell>
                      </Table.Summary.Row>
                    </Table.Summary>
                  );
                }}
              />
            )}
          </Card>
        </>
      ) : (
        /* 夸克授权看板：极简指标卡 + 结构环形图 + 平台覆盖对比 + 平台透视表 */
        <>
          {authError && (
            <Alert
              type="error"
              showIcon
              title="夸克授权看板数据加载失败"
              description={
                authErrObj instanceof Error
                  ? authErrObj.message
                  : '请检查网络或重新登录后重试'
              }
              action={
                <Button size="small" onClick={() => void refetchAuthSummary()}>
                  重试
                </Button>
              }
            />
          )}
          <Row gutter={[14, 14]} align="stretch">
            <Col xs={24} sm={12} md={8} xxl={4}>
              <KpiMetricCard
                title="授权入库总账号"
                value={authTotal}
                percent={100}
                tone="blue"
                loading={authLoading}
                footerText="夸克授权全量名单池"
                actionLabel="看明细"
                onClick={() => goToAuthWithFilter({})}
              />
            </Col>
            <Col xs={24} sm={12} md={8} xxl={4}>
              <KpiMetricCard
                title="已匹配绑定"
                value={authLinked}
                suffixText={`${pct(authLinked, authTotal)}%`}
                percent={pct(authLinked, authTotal)}
                tone="cyan"
                loading={authLoading}
                footerText={`待绑定 ${(authSummary?.pendingLink || 0).toLocaleString()} 个`}
                actionLabel="去查看"
                onClick={() => goToAuthWithFilter({ linked: 'linked' })}
              />
            </Col>
            <Col xs={24} sm={12} md={8} xxl={4}>
              <KpiMetricCard
                title="有效已授权"
                value={authSuccess}
                suffixText={`${pct(authSuccess, authTotal)}%`}
                percent={pct(authSuccess, authTotal)}
                tone="green"
                valueHighlight="positive"
                loading={authLoading}
                footerText={`授权流程中 ${authPending.toLocaleString()} 个`}
                actionLabel="筛已授权"
                onClick={() => goToAuthWithFilter({ task: 'succeeded' })}
              />
            </Col>
            <Col xs={24} sm={12} md={8} xxl={4}>
              <KpiMetricCard
                title="授权失败 / 已取消"
                value={authFailed + authRevoked}
                suffixText={`${pct(authFailed + authRevoked, authTotal)}%`}
                percent={pct(authFailed + authRevoked, authTotal)}
                tone="red"
                valueHighlight={
                  authFailed + authRevoked > 0 ? 'danger' : 'default'
                }
                loading={authLoading}
                footerText={`失败 ${authFailed.toLocaleString()} · 取消 ${authRevoked.toLocaleString()}`}
                actionLabel="查异常"
                onClick={() => goToAuthWithFilter({ task: 'failed' })}
              />
            </Col>
            <Col xs={24} sm={12} md={8} xxl={4}>
              <KpiMetricCard
                title="2025 年存量账号"
                value={authYear2025}
                suffixText={`${pct(authYear2025, authTotal)}%`}
                percent={pct(authYear2025, authTotal)}
                tone="indigo"
                loading={authLoading}
                footerText="2025 历史入库沉淀"
                actionLabel="看存量"
                onClick={() => goToAuthWithFilter({ tag: 'year_2025' })}
              />
            </Col>
            <Col xs={24} sm={12} md={8} xxl={4}>
              <KpiMetricCard
                title="高价值重点账号"
                value={authHighValue}
                percent={pct(authHighValue, authTotal)}
                tone="purple"
                loading={authLoading}
                footerText="重点派单与跟进对象"
                actionLabel="高价值台账"
                onClick={() => history.push('/quark/highvalue')}
              />
            </Col>
          </Row>

          <Row gutter={[16, 16]} align="stretch">
            <Col xs={24} lg={11}>
              <Card
                variant="outlined"
                title="账号授权结果分布"
                extra={
                  <Text
                    style={{ fontSize: 12, color: token.colorTextSecondary }}
                  >
                    点击图例可下钻查看列表
                  </Text>
                }
                style={{
                  borderRadius: 12,
                  borderColor: token.colorBorderSecondary,
                  height: '100%',
                }}
              >
                <BiDonutChart
                  centerTitle="授权入库"
                  slices={authDonutSlices}
                  emptyText="暂无授权分布数据"
                  onSliceClick={(slice) => {
                    if (slice.key === 'success') {
                      goToAuthWithFilter({ task: 'succeeded' });
                    } else if (slice.key === 'pending') {
                      goToAuthWithFilter({ task: 'uncalibrated' });
                    } else if (slice.key === 'failed') {
                      goToAuthWithFilter({ task: 'failed' });
                    } else if (slice.key === 'revoked') {
                      goToAuthWithFilter({ task: 'revoked' });
                    }
                  }}
                />
              </Card>
            </Col>

            <Col xs={24} lg={13}>
              <Card
                variant="outlined"
                title="核心内容平台授权覆盖对比"
                extra={
                  <Text
                    style={{ fontSize: 12, color: token.colorTextSecondary }}
                  >
                    按外站平台分拆成功率
                  </Text>
                }
                style={{
                  borderRadius: 12,
                  borderColor: token.colorBorderSecondary,
                  height: '100%',
                }}
              >
                <Flex vertical gap={16}>
                  {authPlatformRows.map((row) => {
                    const rate = pct(row.success, row.total);
                    return (
                      <div
                        key={row.key}
                        style={{
                          padding: '12px 14px',
                          borderRadius: 10,
                          border: `1px solid ${token.colorSplit}`,
                          backgroundColor: token.colorFillQuaternary,
                        }}
                      >
                        <Flex
                          justify="space-between"
                          align="center"
                          style={{ marginBottom: 10 }}
                        >
                          <Flex align="center" gap={10}>
                            <PlatformLogo platform={row.platform} size={22} />
                            <div>
                              <Text strong style={{ fontSize: 14 }}>
                                {row.name}
                              </Text>
                              <div
                                style={{
                                  fontSize: 12,
                                  color: token.colorTextSecondary,
                                }}
                              >
                                已进入授权 {row.total.toLocaleString()} 个 ·
                                成功率 {rate}%
                              </div>
                            </div>
                          </Flex>

                          <Button
                            size="small"
                            onClick={() =>
                              goToAuthWithFilter({ platform: row.name })
                            }
                          >
                            查看明细
                          </Button>
                        </Flex>

                        <CellDataBar
                          value={row.success}
                          total={row.total}
                          color={
                            row.platform === 'douyin'
                              ? token.colorText
                              : token.red7
                          }
                          countText={`已授权 ${row.success.toLocaleString()} / 失败 ${row.failed.toLocaleString()}`}
                        />
                      </div>
                    );
                  })}
                </Flex>
              </Card>
            </Col>
          </Row>

          <Card
            variant="outlined"
            title="授权平台透视汇总"
            style={{
              borderRadius: 12,
              borderColor: token.colorBorderSecondary,
            }}
          >
            <Table
              rowKey="key"
              size="middle"
              bordered
              loading={authLoading}
              pagination={false}
              dataSource={authPlatformRows}
              columns={[
                {
                  title: '内容平台',
                  dataIndex: 'name',
                  render: (name: string, r) => (
                    <Flex align="center" gap={8}>
                      <PlatformLogo platform={r.platform} size={18} />
                      <Text strong>{name}</Text>
                    </Flex>
                  ),
                },
                {
                  title: '授权总规模',
                  dataIndex: 'total',
                  align: 'right',
                  render: (val: number) => val.toLocaleString(),
                },
                {
                  title: '有效已授权',
                  dataIndex: 'success',
                  align: 'right',
                  render: (val: number) => (
                    <Text strong style={{ color: token.green8 }}>
                      {val.toLocaleString()}
                    </Text>
                  ),
                },
                {
                  title: '授权失败',
                  dataIndex: 'failed',
                  align: 'right',
                  render: (val: number) => (
                    <Text type={val > 0 ? 'danger' : 'secondary'}>
                      {val.toLocaleString()}
                    </Text>
                  ),
                },
                {
                  title: '平台授权成功占比',
                  key: 'share',
                  width: 180,
                  render: (_: unknown, r) => (
                    <CellDataBar
                      value={r.success}
                      total={r.total}
                      color={token.green8}
                    />
                  ),
                },
              ]}
              summary={(pageData) => {
                const sTotal = pageData.reduce((a, b) => a + b.total, 0);
                const sSuccess = pageData.reduce((a, b) => a + b.success, 0);
                const sFailed = pageData.reduce((a, b) => a + b.failed, 0);
                return (
                  <Table.Summary fixed>
                    <Table.Summary.Row
                      style={{
                        backgroundColor: token.colorFillQuaternary,
                        fontWeight: 700,
                      }}
                    >
                      <Table.Summary.Cell index={0}>合计</Table.Summary.Cell>
                      <Table.Summary.Cell index={1} align="right">
                        {sTotal.toLocaleString()}
                      </Table.Summary.Cell>
                      <Table.Summary.Cell index={2} align="right">
                        <span style={{ color: token.green8 }}>
                          {sSuccess.toLocaleString()}
                        </span>
                      </Table.Summary.Cell>
                      <Table.Summary.Cell index={3} align="right">
                        {sFailed.toLocaleString()}
                      </Table.Summary.Cell>
                      <Table.Summary.Cell index={4}>
                        {pct(sSuccess, sTotal).toFixed(1)}%
                      </Table.Summary.Cell>
                    </Table.Summary.Row>
                  </Table.Summary>
                );
              }}
            />
          </Card>
        </>
      )}
    </Flex>
  );

  if (embedded) return inner;
  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {inner}
    </PageContainer>
  );
};

export default QuarkDashboardPage;
