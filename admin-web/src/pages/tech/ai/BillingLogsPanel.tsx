import {
  CopyOutlined,
  ExclamationCircleOutlined,
  ReloadOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  DatePicker,
  Empty,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Popover,
  Radio,
  Select,
  Space,
  Table,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import type { Dayjs } from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { AiChannelLogo, AiVendorLogo } from '@/components';
import { requestCreatorAdminJson } from '@/services/creatorAdminApi';
import {
  BILLING_SOURCE_OPTIONS,
  type BillingLogRow,
  type BillingLogSummary,
  formatBillingUser,
  formatPointsValue,
  resolveBillingChannel,
  resolveEndpointSource,
  resolveModalityLabel,
  summarizeBillingError,
} from './billingLogHelpers';

const { Text } = Typography;

type RelayChannelSummary = {
  id: string;
  name: string;
  protocol?: string;
  baseUrl?: string;
};

const shanghaiTimeFormatter = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'Asia/Shanghai',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hour12: false,
});

function formatShanghaiTime(iso?: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return shanghaiTimeFormatter.format(d).replace(/\//g, '-');
}

function formatUsageDetail(
  row: BillingLogRow,
  warningColor: string,
): React.ReactNode {
  const inTok = Number(row.promptTokens || 0);
  const outTok = Number(row.completionTokens || 0);
  const latency = Number(row.latencyMs || 0);
  const latencyNote =
    latency > 0 && latency <= 86_400_000
      ? `${(latency / 1000).toFixed(latency >= 1000 ? 1 : 2)}s`
      : '';
  const slowLatency = latency >= 30_000;

  if (inTok > 0 || outTok > 0) {
    const tokenText = `输入 ${inTok.toLocaleString()} · 输出 ${outTok.toLocaleString()} tokens`;
    return (
      <Flex
        vertical
        gap={2}
        style={{ fontVariantNumeric: 'tabular-nums', minWidth: 0 }}
      >
        <Tooltip title={tokenText}>
          <Text
            ellipsis
            style={{ fontSize: 12.5, lineHeight: '18px', display: 'block' }}
          >
            输入 {inTok.toLocaleString()} · 输出 {outTok.toLocaleString()}{' '}
            <Text type="secondary" style={{ fontSize: 11.5 }}>
              tokens
            </Text>
          </Text>
        </Tooltip>
        {latencyNote && (
          <Text
            type={slowLatency ? undefined : 'secondary'}
            style={{
              fontSize: 11.5,
              lineHeight: '16px',
              color: slowLatency ? warningColor : undefined,
            }}
          >
            耗时 {latencyNote}
          </Text>
        )}
      </Flex>
    );
  }
  const units = Number(row.units || 0);
  const unitLabel =
    row.modality === 'video'
      ? '秒'
      : row.modality === 'image'
        ? '标准张/倍率'
        : '次';
  if (units > 0) {
    const unitText = `${Number(units.toFixed(2))} ${unitLabel}`;
    return (
      <Flex
        vertical
        gap={2}
        style={{ fontVariantNumeric: 'tabular-nums', minWidth: 0 }}
      >
        <Tooltip title={unitText}>
          <Text
            ellipsis
            style={{ fontSize: 12.5, lineHeight: '18px', display: 'block' }}
          >
            {unitText}
          </Text>
        </Tooltip>
        {latencyNote && (
          <Text
            type={slowLatency ? undefined : 'secondary'}
            style={{
              fontSize: 11.5,
              lineHeight: '16px',
              color: slowLatency ? warningColor : undefined,
            }}
          >
            耗时 {latencyNote}
          </Text>
        )}
      </Flex>
    );
  }
  return latencyNote ? (
    <Text
      type={slowLatency ? undefined : 'secondary'}
      style={{
        fontSize: 12,
        fontVariantNumeric: 'tabular-nums',
        color: slowLatency ? warningColor : undefined,
      }}
    >
      耗时 {latencyNote}
    </Text>
  ) : (
    <Text type="secondary">—</Text>
  );
}

const billingStatuses = [
  { value: 'reserved', label: '已预扣', color: 'processing' },
  { value: 'success', label: '已结算', color: 'success' },
  { value: 'refunded', label: '已退还', color: 'default' },
];

const billingStatusMeta: Record<string, { label: string; color: string }> = {
  running: { label: '生成中', color: 'processing' },
  reserved: { label: '已预扣', color: 'processing' },
  success: { label: '已结算', color: 'success' },
  refunded: { label: '已退还', color: 'default' },
};

function ReconcileDialog({
  row,
  close,
  saved,
}: {
  row: BillingLogRow;
  close(): void;
  saved(): void;
}) {
  const { message } = App.useApp();
  const [source, setSource] = useState<string>();
  const [evidenceId, setEvidenceId] = useState('');
  const [outcome, setOutcome] = useState<string>();
  const [meter, setMeter] = useState('token');
  const [promptTokens, setPrompt] = useState<number | null>(null);
  const [completionTokens, setCompletion] = useState<number | null>(null);
  const [actualUnits, setUnits] = useState<number | null>(null);
  const [saving, setSaving] = useState(false);
  const legacyUsage = row.legacyUnverified && outcome === 'success';
  const id = evidenceId.trim();
  const valid =
    source &&
    outcome &&
    /^[A-Za-z0-9][A-Za-z0-9_.-]{1,95}$/.test(id) &&
    id !== row.reservationId &&
    !/^sk-/i.test(id) &&
    (!legacyUsage ||
      (meter === 'token'
        ? (promptTokens ?? 0) + (completionTokens ?? 0) > 0
        : (actualUnits ?? 0) > 0));
  async function submit() {
    if (!valid || saving || !row.reservationId) return;
    setSaving(true);
    try {
      const usage = !legacyUsage
        ? {}
        : meter === 'token'
          ? {
              promptTokens: promptTokens ?? 0,
              completionTokens: completionTokens ?? 0,
            }
          : { actualUnits };
      const res = await requestCreatorAdminJson<{ message?: string }>(
        `/api/admin/logs/reservations/${encodeURIComponent(row.reservationId)}/reconcile`,
        {
          method: 'POST',
          body: JSON.stringify({
            evidenceSource: source,
            evidenceId: id,
            outcome,
            ...usage,
          }),
        },
      );
      message.success(res.message || '已登记核对结论');
      saved();
      close();
    } catch (error) {
      message.error(error instanceof Error ? error.message : '登记失败');
    } finally {
      setSaving(false);
    }
  }
  return (
    <Modal
      open
      centered
      title="核对上游回执"
      okText="确认并登记"
      cancelText="取消"
      okButtonProps={{ disabled: !valid }}
      cancelButtonProps={{ disabled: saving }}
      confirmLoading={saving}
      closable={!saving}
      mask={{ closable: !saving }}
      onOk={submit}
      onCancel={() => {
        if (!saving) close();
      }}
    >
      <Form layout="vertical">
        <Form.Item label="证据来源" htmlFor="billing-source">
          <Select
            id="billing-source"
            value={source}
            onChange={setSource}
            options={[
              { value: 'provider_invoice', label: '供应商账单' },
              { value: 'provider_receipt', label: '供应商正式回执' },
            ]}
          />
        </Form.Item>
        <Form.Item label="账单或回执公开编号" htmlFor="billing-evidence">
          <Input
            id="billing-evidence"
            value={evidenceId}
            onChange={(event) => setEvidenceId(event.target.value)}
          />
        </Form.Item>
        <Form.Item label="核对结论" htmlFor="billing-outcome">
          <Select
            id="billing-outcome"
            value={outcome}
            onChange={setOutcome}
            options={[
              { value: 'success', label: '上游成功' },
              { value: 'failure', label: '上游失败' },
            ]}
          />
        </Form.Item>
        {legacyUsage && (
          <>
            <Form.Item label="原模型计价方式">
              <Radio.Group
                value={meter}
                onChange={(event) => setMeter(event.target.value)}
                options={[
                  { value: 'token', label: '按 Token' },
                  { value: 'unit', label: '按计量单位' },
                ]}
              />
            </Form.Item>
            {meter === 'token' ? (
              <>
                <Form.Item label="输入 Token 数" htmlFor="billing-input">
                  <InputNumber
                    id="billing-input"
                    value={promptTokens}
                    onChange={setPrompt}
                    min={0}
                    precision={0}
                  />
                </Form.Item>
                <Form.Item label="输出 Token 数" htmlFor="billing-output">
                  <InputNumber
                    id="billing-output"
                    value={completionTokens}
                    onChange={setCompletion}
                    min={0}
                    precision={0}
                  />
                </Form.Item>
              </>
            ) : (
              <Form.Item label="供应商实际计量" htmlFor="billing-units">
                <InputNumber
                  id="billing-units"
                  value={actualUnits}
                  onChange={setUnits}
                  min={0}
                />
              </Form.Item>
            )}
          </>
        )}
      </Form>
    </Modal>
  );
}

export function BillingLogsPanel() {
  const { message } = App.useApp();
  const { token } = theme.useToken();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [target, setTarget] = useState<BillingLogRow>();
  const [status, setStatus] = useState('');
  const [source, setSource] = useState<string>();
  const [channelId, setChannelId] = useState<string>();
  const [modelInput, setModelInput] = useState('');
  const [modelFilter, setModelFilter] = useState('');
  const [userInput, setUserInput] = useState('');
  const [userFilter, setUserFilter] = useState('');
  const [dateRange, setDateRange] = useState<
    [Dayjs | null, Dayjs | null] | null
  >(null);

  useEffect(() => {
    const nextModel = modelInput.trim();
    const nextUser = userInput.trim();
    if (nextModel === modelFilter && nextUser === userFilter) return;
    const timer = window.setTimeout(() => {
      setModelFilter(nextModel);
      setUserFilter(nextUser);
      setPage(1);
    }, 220);
    return () => window.clearTimeout(timer);
  }, [modelInput, userInput, modelFilter, userFilter]);

  const startAt = dateRange?.[0] ? dateRange[0].format('YYYY-MM-DD') : '';
  const endAt = dateRange?.[1] ? dateRange[1].format('YYYY-MM-DD') : '';

  const channelsQuery = useQuery({
    queryKey: ['creator-relay-channels'],
    queryFn: () =>
      requestCreatorAdminJson<{ channels: RelayChannelSummary[] }>(
        '/api/admin/channels',
      ),
    staleTime: 60_000,
    retry: false,
  });

  const channelOptions = useMemo(() => {
    const list = channelsQuery.data?.channels || [];
    return list.map((ch) => {
      const cleanName = resolveBillingChannel({
        channelName: ch.name,
      }).displayName;
      return {
        value: ch.id,
        label: cleanName,
        searchLabel: `${ch.name} ${cleanName}`.toLowerCase(),
        channel: ch,
      };
    });
  }, [channelsQuery.data]);

  const query = useQuery({
    queryKey: [
      'creator-billing-logs',
      page,
      pageSize,
      status,
      source || '',
      channelId || '',
      modelFilter,
      userFilter,
      startAt,
      endAt,
    ],
    queryFn: () => {
      const params = new URLSearchParams({
        limit: String(pageSize),
        offset: String((page - 1) * pageSize),
        status,
      });
      if (source) params.set('source', source);
      if (channelId) params.set('channelId', channelId);
      if (modelFilter) params.set('model', modelFilter);
      if (userFilter) params.set('userId', userFilter);
      if (startAt) params.set('startAt', startAt);
      if (endAt) params.set('endAt', endAt);
      return requestCreatorAdminJson<{
        total: number;
        summary?: BillingLogSummary;
        logs: BillingLogRow[];
      }>(`/api/admin/logs?${params.toString()}`);
    },
    placeholderData: keepPreviousData,
    refetchInterval: (q) =>
      q.state.data?.logs?.some(
        (item) => item.status === 'reserved' || item.status === 'running',
      )
        ? 3000
        : false,
  });

  const logs = query.data?.logs ?? [];
  const hasReconcileRows = logs.some((item) =>
    Boolean(item.canReconcile && item.reservationId),
  );

  const summary = useMemo<BillingLogSummary>(() => {
    if (query.data?.summary) return query.data.summary;
    let successCount = 0;
    let refundedCount = 0;
    let reservedCount = 0;
    let selfHostedFreeCount = 0;
    let settledPoints = 0;
    let reservedPoints = 0;
    let costYuan = 0;
    for (const row of logs) {
      if (row.status === 'success') {
        successCount += 1;
        if (row.costSource === 'self_hosted_free') selfHostedFreeCount += 1;
        settledPoints += Number(row.points || 0);
        costYuan += Number(row.costYuan || 0);
      } else if (row.status === 'refunded') {
        refundedCount += 1;
      } else if (row.status === 'reserved' || row.status === 'running') {
        reservedCount += 1;
        reservedPoints += Number(row.reservedPoints ?? row.points ?? 0);
      }
    }
    return {
      totalCount: query.data?.total ?? logs.length,
      successCount,
      refundedCount,
      reservedCount,
      selfHostedFreeCount,
      settledPoints,
      reservedPoints,
      costYuan,
    };
  }, [query.data, logs]);

  const hasActiveFilter = Boolean(
    status ||
      source ||
      channelId ||
      modelInput.trim() ||
      userInput.trim() ||
      dateRange?.[0] ||
      dateRange?.[1],
  );

  const resetFilters = () => {
    setStatus('');
    setSource(undefined);
    setChannelId(undefined);
    setModelInput('');
    setModelFilter('');
    setUserInput('');
    setUserFilter('');
    setDateRange(null);
    setPage(1);
  };

  const copyErrorText = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      message.success('已复制完整报错内容');
    } catch {
      message.warning('当前环境不支持剪贴板写入');
    }
  };

  const columns: ColumnsType<BillingLogRow> = [
    {
      title: '时间',
      dataIndex: 'createdAt',
      width: 154,
      render: (value: string) => (
        <Tooltip title={value}>
          <Text
            type="secondary"
            style={{
              fontSize: 12.5,
              fontVariantNumeric: 'tabular-nums',
              whiteSpace: 'nowrap',
            }}
          >
            {formatShanghaiTime(value)}
          </Text>
        </Tooltip>
      ),
    },
    {
      title: '用户',
      key: 'user',
      width: 114,
      render: (_, row) => {
        const user = formatBillingUser(row);
        return (
          <Tooltip title={user.tooltip}>
            <div style={{ minWidth: 0, maxWidth: '100%', overflow: 'hidden' }}>
              <Text
                ellipsis
                style={{
                  display: 'block',
                  fontSize: 13,
                  lineHeight: '20px',
                }}
              >
                {user.displayName}
              </Text>
              {user.keyBadge && (
                <Text
                  type="secondary"
                  ellipsis
                  style={{
                    display: 'block',
                    fontSize: 11.5,
                    lineHeight: '16px',
                  }}
                >
                  {user.keyBadge}
                </Text>
              )}
            </div>
          </Tooltip>
        );
      },
    },
    {
      title: '来源',
      dataIndex: 'endpoint',
      width: 96,
      render: (value: string) => {
        const src = resolveEndpointSource(value);
        return (
          <Tooltip title={value || src.label}>
            <Tag color={src.color} style={{ marginInlineEnd: 0 }}>
              {src.label}
            </Tag>
          </Tooltip>
        );
      },
    },
    {
      title: '渠道',
      key: 'channel',
      width: 148,
      render: (_, row) => {
        const ch = resolveBillingChannel(row);
        if (!ch.displayName) {
          return <Text type="secondary">—</Text>;
        }
        const tip = ch.inferredFromError
          ? `由报错信息识别渠道：${ch.displayName}`
          : ch.isPlatformShared
            ? `平台共享渠道 · ${ch.displayName}`
            : ch.displayName;
        return (
          <Tooltip title={tip}>
            <Flex align="center" gap={8} style={{ minWidth: 0 }}>
              <AiChannelLogo name={ch.displayName} size={20} />
              <Text ellipsis style={{ minWidth: 0, fontSize: 13 }}>
                {ch.displayName}
              </Text>
            </Flex>
          </Tooltip>
        );
      },
    },
    {
      title: '模型',
      dataIndex: 'model',
      width: 192,
      render: (_, row) => {
        const modalityLabel = resolveModalityLabel(row.modality);
        return (
          <Flex align="center" gap={8} style={{ minWidth: 0 }}>
            <AiVendorLogo modelId={row.model} size={22} useModelLogo />
            <div style={{ minWidth: 0, flex: 1 }}>
              <Text
                strong
                ellipsis={{ tooltip: row.model }}
                style={{
                  display: 'block',
                  fontSize: 13,
                  lineHeight: '20px',
                }}
              >
                {row.model || '—'}
              </Text>
              {modalityLabel && (
                <Text
                  type="secondary"
                  style={{
                    display: 'block',
                    fontSize: 11.5,
                    lineHeight: '16px',
                  }}
                >
                  {modalityLabel}
                </Text>
              )}
            </div>
          </Flex>
        );
      },
    },
    {
      title: '用量明细',
      key: 'usageDetail',
      width: 186,
      render: (_, row) => formatUsageDetail(row, token.colorWarningText),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 196,
      render: (value: string, row) => {
        const state = billingStatusMeta[value];
        const ch = resolveBillingChannel(row);
        const errInfo = summarizeBillingError(row.errorMessage, ch.displayName);
        return (
          <Flex vertical gap={3} style={{ minWidth: 0 }}>
            <div>
              <Tag color={state?.color} style={{ marginInlineEnd: 0 }}>
                {state?.label || value || '未知'}
              </Tag>
            </div>
            {errInfo.summary && (
              <Popover
                trigger={['hover', 'click']}
                placement="topLeft"
                title={
                  <Flex justify="space-between" align="center" gap={12}>
                    <span>上游返回 / 异常详情</span>
                    <Button
                      size="small"
                      type="link"
                      icon={<CopyOutlined />}
                      style={{ paddingInline: 0, height: 'auto' }}
                      onClick={() => void copyErrorText(errInfo.fullText)}
                    >
                      复制
                    </Button>
                  </Flex>
                }
                content={
                  <div
                    style={{
                      maxWidth: 420,
                      maxHeight: 220,
                      overflow: 'auto',
                      padding: '8px 10px',
                      borderRadius: 6,
                      background: token.colorFillTertiary,
                      border: `1px solid ${token.colorBorderSecondary}`,
                      fontFamily:
                        'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
                      fontSize: 12,
                      lineHeight: '18px',
                      whiteSpace: 'pre-wrap',
                      wordBreak: 'break-word',
                    }}
                  >
                    {errInfo.fullText}
                  </div>
                }
              >
                <Flex
                  align="center"
                  gap={4}
                  style={{
                    minWidth: 0,
                    maxWidth: '100%',
                    cursor: 'pointer',
                    color:
                      value === 'reserved'
                        ? token.colorPrimaryText
                        : token.colorTextSecondary,
                    fontSize: 12,
                    lineHeight: '18px',
                  }}
                >
                  <ExclamationCircleOutlined
                    style={{
                      flexShrink: 0,
                      fontSize: 12,
                      color:
                        value === 'reserved'
                          ? token.colorPrimary
                          : token.colorWarning,
                    }}
                  />
                  <span
                    style={{
                      minWidth: 0,
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    {errInfo.summary}
                  </span>
                </Flex>
              </Popover>
            )}
          </Flex>
        );
      },
    },
    {
      title: '积分',
      width: 114,
      align: 'right',
      render: (_, row) => {
        const displayPoints =
          row.status === 'reserved' || row.status === 'running'
            ? (row.reservedPoints ?? row.points)
            : row.points;
        const numPoints = Number(displayPoints || 0);
        const basis =
          row.costSource === 'self_hosted_free' ? (
            <Tag
              color="green"
              style={{ marginInlineEnd: 0, fontSize: 11, lineHeight: '16px' }}
            >
              自建免扣
            </Tag>
          ) : row.costSource === 'upstream_receipt' ? (
            <Text type="secondary" style={{ fontSize: 11 }}>
              实扣 ¥{Number(row.costYuan || 0).toFixed(4)}
            </Text>
          ) : row.costSource === 'calculated_by_usage' ? (
            <Text type="secondary" style={{ fontSize: 11 }}>
              定价核算
            </Text>
          ) : row.status === 'refunded' && numPoints === 0 ? (
            <Text type="secondary" style={{ fontSize: 11 }}>
              未扣费
            </Text>
          ) : null;
        return (
          <Flex
            vertical
            align="flex-end"
            gap={2}
            style={{ fontVariantNumeric: 'tabular-nums' }}
          >
            <Text
              strong={numPoints > 0}
              type={numPoints === 0 ? 'secondary' : undefined}
            >
              {formatPointsValue(displayPoints)}
            </Text>
            {basis}
          </Flex>
        );
      },
    },
  ];

  if (hasReconcileRows) {
    columns.push({
      title: '操作',
      width: 96,
      align: 'center',
      render: (_, row) =>
        row.canReconcile && row.reservationId ? (
          <Button size="small" type="link" onClick={() => setTarget(row)}>
            核对上游
          </Button>
        ) : (
          <Text type="secondary">—</Text>
        ),
    });
  }

  return (
    <Flex vertical gap={12} style={{ minWidth: 0 }}>
      <Flex
        justify="space-between"
        align="center"
        wrap
        gap={16}
        style={{
          padding: '10px 14px',
          borderRadius: 10,
          background: token.colorFillQuaternary,
          border: `1px solid ${token.colorBorderSecondary}`,
          fontVariantNumeric: 'tabular-nums',
        }}
      >
        <Space size={20} wrap>
          <Space size={6}>
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              匹配记录
            </Text>
            <Text strong>{summary.totalCount.toLocaleString()} 笔</Text>
          </Space>
          <Space size={6}>
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              已结算
            </Text>
            <Text strong style={{ color: token.colorSuccessText }}>
              {summary.successCount.toLocaleString()} 笔
            </Text>
            {summary.selfHostedFreeCount > 0 && (
              <Text type="secondary" style={{ fontSize: 12 }}>
                （含自建免扣 {summary.selfHostedFreeCount.toLocaleString()} 笔）
              </Text>
            )}
          </Space>
          <Space size={6}>
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              已退还/失败
            </Text>
            {summary.refundedCount > 0 && status !== 'refunded' ? (
              <Button
                type="link"
                size="small"
                style={{ paddingInline: 0, height: 'auto', fontWeight: 600 }}
                onClick={() => {
                  setStatus('refunded');
                  setPage(1);
                }}
              >
                {summary.refundedCount.toLocaleString()} 笔
              </Button>
            ) : (
              <Text strong>{summary.refundedCount.toLocaleString()} 笔</Text>
            )}
          </Space>
          {summary.reservedCount > 0 && (
            <Tag
              color="processing"
              style={{ marginInlineEnd: 0, cursor: 'pointer' }}
              onClick={() => {
                setStatus('reserved');
                setPage(1);
              }}
            >
              在途/预扣 {summary.reservedCount.toLocaleString()} 笔
            </Tag>
          )}
        </Space>
        <Space size={8}>
          <Text type="secondary" style={{ fontSize: 12.5 }}>
            累计结算积分
          </Text>
          <Text strong style={{ fontSize: 14 }}>
            {formatPointsValue(summary.settledPoints)}
          </Text>
          {summary.costYuan > 0 && (
            <Text type="secondary" style={{ fontSize: 12 }}>
              （上游成本 ¥{summary.costYuan.toFixed(4)}）
            </Text>
          )}
        </Space>
      </Flex>

      <Flex justify="space-between" align="center" wrap gap={10}>
        <Space wrap size={8}>
          <Select
            aria-label="账单状态"
            style={{ width: 122 }}
            value={status}
            onChange={(value) => {
              setStatus(value);
              setPage(1);
            }}
            options={[{ value: '', label: '全部状态' }, ...billingStatuses]}
          />
          <Select
            allowClear
            aria-label="业务来源"
            placeholder="全部来源"
            style={{ width: 126 }}
            value={source}
            onChange={(value) => {
              setSource(value);
              setPage(1);
            }}
            options={BILLING_SOURCE_OPTIONS.map((item) => ({
              value: item.value,
              label: item.label,
            }))}
          />
          <Select
            allowClear
            showSearch={{
              filterOption: (input, option) =>
                String(option?.searchLabel || '')
                  .toLowerCase()
                  .includes(input.trim().toLowerCase()),
            }}
            aria-label="调用渠道"
            placeholder="全部渠道"
            style={{ width: 168 }}
            value={channelId}
            onChange={(value) => {
              setChannelId(value);
              setPage(1);
            }}
            optionRender={(option) => {
              const ch = option.data.channel as RelayChannelSummary | undefined;
              return (
                <Flex align="center" gap={6}>
                  <AiChannelLogo
                    name={String(option.label || '')}
                    baseUrl={ch?.baseUrl}
                    protocolMode={ch?.protocol}
                    size={16}
                  />
                  <span>{option.label}</span>
                </Flex>
              );
            }}
            options={channelOptions}
          />
          <Input
            allowClear
            aria-label="搜索模型"
            prefix={<SearchOutlined />}
            placeholder="搜索模型 ID"
            style={{ width: 166 }}
            value={modelInput}
            onChange={(e) => {
              setModelInput(e.target.value);
            }}
          />
          <Input
            allowClear
            aria-label="搜索用户"
            placeholder="搜索用户/昵称"
            style={{ width: 132 }}
            value={userInput}
            onChange={(e) => {
              setUserInput(e.target.value);
            }}
          />
          <DatePicker.RangePicker
            allowClear
            style={{ width: 230 }}
            placeholder={['开始日期', '结束日期']}
            value={dateRange}
            onChange={(val) => {
              setDateRange(val);
              setPage(1);
            }}
          />
          {hasActiveFilter && (
            <Button size="small" type="link" onClick={resetFilters}>
              重置筛选
            </Button>
          )}
        </Space>
        <Button
          icon={<ReloadOutlined />}
          loading={query.isFetching}
          onClick={() => void query.refetch()}
        >
          刷新
        </Button>
      </Flex>

      {query.isError && (
        <Alert
          type="error"
          title="读取账单失败"
          description={query.error.message}
          action={<Button onClick={() => void query.refetch()}>重试</Button>}
        />
      )}

      <Table<BillingLogRow>
        rowKey="id"
        size="middle"
        tableLayout="fixed"
        loading={query.isLoading}
        dataSource={logs}
        locale={{
          emptyText: (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description={
                hasActiveFilter ? '当前筛选条件下暂无算力账单' : '暂无算力账单'
              }
            />
          ),
        }}
        pagination={{
          current: page,
          pageSize,
          total: query.data?.total,
          showSizeChanger: true,
          pageSizeOptions: [20, 50, 100],
          showTotal: (t) => `共 ${t.toLocaleString()} 条账单`,
          onChange: (p, size) => {
            setPage(p);
            setPageSize(size);
          },
        }}
        scroll={{ x: hasReconcileRows ? 1296 : 1200 }}
        columns={columns}
      />
      {target && (
        <ReconcileDialog
          key={target.id}
          row={target}
          close={() => setTarget(undefined)}
          saved={() => void query.refetch()}
        />
      )}
    </Flex>
  );
}
