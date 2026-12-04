import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Radio,
  Select,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import React, { useState } from 'react';
import { requestCreatorAdminJson } from '@/services/creatorAdminApi';

const { Text } = Typography;

type Log = {
  id: string;
  reservationId?: string;
  canReconcile?: boolean;
  legacyUnverified?: boolean;
  model: string;
  modality?: string;
  channelName: string;
  userEmail: string;
  endpoint?: string;
  promptTokens?: number;
  completionTokens?: number;
  totalTokens?: number;
  units?: number;
  rawUpstreamCost?: number;
  rawCurrency?: string;
  costSource?: string;
  costYuan?: number;
  latencyMs?: number;
  status: string;
  errorMessage?: string;
  points: number;
  reservedPoints?: number;
  createdAt: string;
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

function formatPointsValue(val?: number): string {
  const num = Number(val ?? 0);
  if (!Number.isFinite(num) || num === 0) return '0';
  return Number(num.toFixed(6)).toString();
}

function resolveEndpointSource(endpoint?: string): {
  label: string;
  color: string;
} {
  const ep = (endpoint || '').trim().toLowerCase();
  if (ep.startsWith('/jd_graphic'))
    return { label: '京东图文', color: 'orange' };
  if (ep.startsWith('/jd_video'))
    return { label: '京东视频', color: 'volcano' };
  if (ep.startsWith('/meituan_novel'))
    return { label: '美团小说', color: 'gold' };
  if (ep.startsWith('/quark')) return { label: '夸克业务', color: 'cyan' };
  if (ep.startsWith('/api/open/'))
    return { label: '开放接口', color: 'geekblue' };
  if (ep.startsWith('/api/agent/'))
    return { label: 'Skill智能体', color: 'purple' };
  if (ep.startsWith('/api/tech/ai/'))
    return { label: 'API控制台', color: 'blue' };
  if (ep.startsWith('/api/generate/') || ep.startsWith('/api/assistant/')) {
    return { label: '创作空间', color: 'green' };
  }
  return { label: ep ? ep : '平台调度', color: 'default' };
}

function formatUsageDetail(row: Log): React.ReactNode {
  const inTok = Number(row.promptTokens || 0);
  const outTok = Number(row.completionTokens || 0);
  const latency = Number(row.latencyMs || 0);
  const latencyNote =
    latency > 0 && latency <= 86_400_000
      ? `${(latency / 1000).toFixed(latency >= 1000 ? 1 : 2)}s`
      : '';
  if (inTok > 0 || outTok > 0) {
    return (
      <Flex vertical gap={2}>
        <Text style={{ fontSize: 12 }}>
          输入 {inTok.toLocaleString()} / 输出 {outTok.toLocaleString()} tokens
        </Text>
        {latencyNote && (
          <Text type="secondary" style={{ fontSize: 11 }}>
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
    return (
      <Flex vertical gap={2}>
        <Text style={{ fontSize: 12 }}>
          {Number(units.toFixed(2))} {unitLabel}
        </Text>
        {latencyNote && (
          <Text type="secondary" style={{ fontSize: 11 }}>
            耗时 {latencyNote}
          </Text>
        )}
      </Flex>
    );
  }
  return latencyNote ? (
    <Text type="secondary" style={{ fontSize: 12 }}>
      耗时 {latencyNote}
    </Text>
  ) : (
    '—'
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
  row: Log;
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
      confirmLoading={saving}
      onOk={submit}
      onCancel={close}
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
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [target, setTarget] = useState<Log>();
  const [status, setStatus] = useState('');
  const query = useQuery({
    queryKey: ['creator-billing-logs', page, pageSize, status],
    queryFn: () =>
      requestCreatorAdminJson<{ total: number; logs: Log[] }>(
        `/api/admin/logs?limit=${pageSize}&offset=${(page - 1) * pageSize}&status=${encodeURIComponent(status)}`,
      ),
    refetchInterval: (q) =>
      q.state.data?.logs?.some(
        (item) => item.status === 'reserved' || item.status === 'running',
      )
        ? 3000
        : false,
  });
  return (
    <Flex vertical gap={12} style={{ minWidth: 0 }}>
      <Flex justify="space-between" align="center" gap={8}>
        <Select
          aria-label="账单状态"
          style={{ width: 135 }}
          value={status}
          onChange={(value) => {
            setStatus(value);
            setPage(1);
          }}
          options={[{ value: '', label: '全部状态' }, ...billingStatuses]}
        />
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
      <Table<Log>
        rowKey="id"
        size="middle"
        loading={query.isLoading}
        dataSource={query.data?.logs}
        pagination={{
          current: page,
          pageSize,
          total: query.data?.total,
          onChange: (p, size) => {
            setPage(p);
            setPageSize(size);
          },
        }}
        scroll={{ x: 1120 }}
        columns={[
          {
            title: '时间',
            dataIndex: 'createdAt',
            width: 170,
            render: (value: string) => (
              <Tooltip title={value}>
                <span>{formatShanghaiTime(value)}</span>
              </Tooltip>
            ),
          },
          { title: '用户', dataIndex: 'userEmail', width: 150 },
          {
            title: '来源',
            dataIndex: 'endpoint',
            width: 110,
            render: (value: string) => {
              const src = resolveEndpointSource(value);
              return (
                <Tooltip title={value || src.label}>
                  <Tag color={src.color}>{src.label}</Tag>
                </Tooltip>
              );
            },
          },
          { title: '渠道', dataIndex: 'channelName', width: 170 },
          { title: '模型', dataIndex: 'model', width: 160 },
          {
            title: '用量明细',
            key: 'usageDetail',
            width: 190,
            render: (_, row) => formatUsageDetail(row),
          },
          {
            title: '状态',
            dataIndex: 'status',
            width: 100,
            render: (value: string, row) => {
              const state = billingStatusMeta[value];
              return (
                <>
                  <Tag color={state?.color}>
                    {state?.label || value || '未知'}
                  </Tag>
                  {row.errorMessage && <div>{row.errorMessage}</div>}
                </>
              );
            },
          },
          {
            title: '积分',
            width: 140,
            render: (_, row) => {
              const displayPoints =
                row.status === 'reserved'
                  ? (row.reservedPoints ?? row.points)
                  : row.points;
              const basis =
                row.costSource === 'self_hosted_free' ? (
                  <Tag
                    color="green"
                    style={{ marginInlineEnd: 0, fontSize: 11 }}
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
                ) : null;
              return (
                <Flex vertical gap={2}>
                  <Text strong>{formatPointsValue(displayPoints)}</Text>
                  {basis}
                </Flex>
              );
            },
          },
          {
            title: '操作',
            width: 90,
            render: (_, row) =>
              row.canReconcile && row.reservationId ? (
                <Button size="small" type="link" onClick={() => setTarget(row)}>
                  核对上游
                </Button>
              ) : (
                '—'
              ),
          },
        ]}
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
