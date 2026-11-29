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
} from 'antd';
import React, { useState } from 'react';
import { requestCreatorAdminJson } from '@/services/creatorAdminApi';

type Log = {
  id: string;
  reservationId?: string;
  canReconcile?: boolean;
  legacyUnverified?: boolean;
  model: string;
  channelName: string;
  userEmail: string;
  status: string;
  errorMessage?: string;
  points: number;
  reservedPoints?: number;
  createdAt: string;
};

const billingStatuses = [
  { value: 'reserved', label: '已预扣', color: 'processing' },
  { value: 'success', label: '已结算', color: 'success' },
  { value: 'refunded', label: '已退还', color: 'default' },
];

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
  });
  return (
    <Flex vertical gap={12} style={{ minWidth: 0 }}>
      <Flex>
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
        scroll={{ x: 900 }}
        columns={[
          { title: '时间', dataIndex: 'createdAt' },
          { title: '用户', dataIndex: 'userEmail' },
          { title: '渠道', dataIndex: 'channelName' },
          { title: '模型', dataIndex: 'model' },
          {
            title: '状态',
            dataIndex: 'status',
            render: (value: string, row) => {
              const state = billingStatuses.find((item) => item.value === value);
              return (
                <>
                  <Tag color={state?.color}>{state?.label || value || '未知'}</Tag>
                  {row.errorMessage && <div>{row.errorMessage}</div>}
                </>
              );
            },
          },
          {
            title: '积分',
            render: (_, row) => row.reservedPoints ?? row.points,
          },
          {
            title: '操作',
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
