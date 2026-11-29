import {
  CopyOutlined,
  PlusOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import {
  ModalForm,
  ProFormDigit,
  ProFormText,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  DatePicker,
  Divider,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import dayjs from 'dayjs';
import React, { useState } from 'react';

const { Text } = Typography;

interface PlatformKeyDTO {
  id: string;
  keyPrefix: string;
  boundUserEmail?: string;
  boundUserName?: string;
  assignedEmail: string;
  pointsTotal: number;
  pointsUsed: number;
  pointsAvailable: number;
  paidCents: number;
  note: string;
  status: string;
  expiresAt?: string;
  lastUsedAt?: string;
  createdAt?: string;
}

const KEY_STATUS_META: Record<string, { label: string; color: string }> = {
  active: { label: '使用中', color: 'success' },
  disabled: { label: '已停用', color: 'warning' },
  revoked: { label: '已吊销', color: 'error' },
};

async function requestKeysJson<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    credentials: 'include',
    headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
    ...init,
  });
  const body = (await res.json().catch(() => ({}))) as {
    success?: boolean;
    error?: string;
    message?: string;
  } & T;
  if (!res.ok || body.success === false) {
    throw new Error(body.error || body.message || `请求失败 (${res.status})`);
  }
  return body;
}

export const AiKeysPanel: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [createOpen, setCreateOpen] = useState(false);
  const [issuedRawKey, setIssuedRawKey] = useState<string>('');
  const [topupTarget, setTopupTarget] = useState<PlatformKeyDTO | null>(null);
  const [busyKeyId, setBusyKeyId] = useState<string>('');

  const { data: keys = [], isLoading } = useQuery({
    queryKey: ['tech-ai-keys'],
    queryFn: async () => {
      const res = await requestKeysJson<{ keys?: PlatformKeyDTO[] }>(
        '/api/admin/keys',
      );
      return res.keys || [];
    },
  });

  const handleSetStatus = async (
    row: PlatformKeyDTO,
    status: 'active' | 'disabled' | 'revoked',
  ) => {
    setBusyKeyId(row.id);
    try {
      await requestKeysJson(
        `/api/admin/keys/${encodeURIComponent(row.id)}/status`,
        {
          method: 'POST',
          body: JSON.stringify({ status }),
        },
      );
      message.success('算力卡密状态已更新');
      await queryClient.invalidateQueries({ queryKey: ['tech-ai-keys'] });
    } catch (err) {
      message.error(err instanceof Error ? err.message : '更新状态失败');
    } finally {
      setBusyKeyId('');
    }
  };

  const columns: ColumnsType<PlatformKeyDTO> = [
    {
      title: '卡密前缀 / 备注',
      dataIndex: 'keyPrefix',
      width: 230,
      render: (_, r) => (
        <div>
          <Text code copyable={{ text: r.keyPrefix }}>
            {r.keyPrefix}
          </Text>
          {r.note && (
            <div style={{ fontSize: 12, color: '#64748b', marginTop: 2 }}>
              {r.note}
            </div>
          )}
        </div>
      ),
    },
    {
      title: '归属账号',
      key: 'owner',
      width: 190,
      render: (_, r) => (
        <div>
          <Text style={{ fontSize: 13 }}>
            {r.boundUserName ||
              r.boundUserEmail ||
              r.assignedEmail ||
              '通用待绑'}
          </Text>
          {r.boundUserEmail && r.boundUserName && (
            <div style={{ fontSize: 11.5, color: '#64748b' }}>
              {r.boundUserEmail}
            </div>
          )}
        </div>
      ),
    },
    {
      title: '积分余额（可用 / 总额）',
      key: 'points',
      width: 190,
      render: (_, r) => (
        <Text style={{ fontSize: 13, fontVariantNumeric: 'tabular-nums' }}>
          <b>{Number(r.pointsAvailable || 0).toFixed(1)}</b> /{' '}
          {Number(r.pointsTotal || 0).toFixed(1)} 积分
        </Text>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 96,
      render: (status: string) => {
        const meta = KEY_STATUS_META[status] || {
          label: status,
          color: 'default',
        };
        return (
          <Tag color={meta.color} style={{ margin: 0 }}>
            {meta.label}
          </Tag>
        );
      },
    },
    {
      title: '最近调用',
      dataIndex: 'lastUsedAt',
      width: 160,
      render: (v: string) =>
        v ? (
          dayjs(v).format('YYYY-MM-DD HH:mm')
        ) : (
          <Text type="secondary">-</Text>
        ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 200,
      render: (_, r) => (
        <Space size={4}>
          {r.status !== 'revoked' && (
            <Button
              type="link"
              size="small"
              icon={<ThunderboltOutlined />}
              onClick={() => setTopupTarget(r)}
            >
              充值
            </Button>
          )}
          {r.status === 'active' && (
            <Button
              type="link"
              size="small"
              loading={busyKeyId === r.id}
              onClick={() => handleSetStatus(r, 'disabled')}
            >
              停用
            </Button>
          )}
          {r.status === 'disabled' && (
            <Button
              type="link"
              size="small"
              loading={busyKeyId === r.id}
              onClick={() => handleSetStatus(r, 'active')}
            >
              启用
            </Button>
          )}
          {r.status !== 'revoked' && (
            <Popconfirm
              title="吊销后无法恢复，确认吊销？"
              onConfirm={() => handleSetStatus(r, 'revoked')}
            >
              <Button
                type="link"
                size="small"
                danger
                loading={busyKeyId === r.id}
              >
                吊销
              </Button>
            </Popconfirm>
          )}
        </Space>
      ),
    },
  ];

  return (
    <Flex vertical gap={12}>
      <Flex justify="space-between" align="center" wrap gap={10}>
        <Text type="secondary" style={{ fontSize: 12.5 }}>
          签发、充值与管理外部合作方/项目专用算力 Key（共 {keys.length} 张）
        </Text>
        <Button
          type="primary"
          icon={<PlusOutlined />}
          onClick={() => setCreateOpen(true)}
        >
          签发算力卡密
        </Button>
      </Flex>

      <Table
        rowKey="id"
        size="middle"
        loading={isLoading}
        columns={columns}
        dataSource={keys}
        scroll={{ x: 900 }}
        pagination={{ pageSize: 12, showSizeChanger: false }}
      />

      <ModalForm<{
        points: number;
        paidYuan: number;
        assignedEmail?: string;
        note?: string;
      }>
        title="签发新算力卡密"
        open={createOpen}
        onOpenChange={setCreateOpen}
        modalProps={{ centered: true, destroyOnHidden: true }}
        width={440}
        initialValues={{ points: 1000, paidYuan: 0 }}
        onFinish={async (vals) => {
          try {
            const res = await requestKeysJson<{ rawKey: string }>(
              '/api/admin/keys',
              {
                method: 'POST',
                body: JSON.stringify({
                  points: Number(vals.points),
                  paidCents: Math.round(Number(vals.paidYuan || 0) * 100),
                  assignedEmail: vals.assignedEmail?.trim() || '',
                  note: vals.note?.trim() || '',
                }),
              },
            );
            setIssuedRawKey(res.rawKey || '');
            message.success('算力卡密已签发');
            await queryClient.invalidateQueries({ queryKey: ['tech-ai-keys'] });
            return true;
          } catch (err) {
            message.error(err instanceof Error ? err.message : '签发失败');
            return false;
          }
        }}
      >
        <ProFormDigit
          name="points"
          label="初始划拨积分"
          min={1}
          max={100000000}
          rules={[{ required: true }]}
        />
        <ProFormDigit
          name="paidYuan"
          label="对应实收金额（元，内部留痕用）"
          min={0}
          fieldProps={{ precision: 2 }}
        />
        <ProFormText
          name="assignedEmail"
          label="预绑定邮箱（可选）"
          placeholder="填写后该账号可直接激活使用"
        />
        <ProFormText
          name="note"
          label="卡密用途备注"
          placeholder="例如：XX 供应商短视频专项测试额度"
        />
      </ModalForm>

      <ModalForm<{ points: number; paidYuan: number; note?: string }>
        key={topupTarget?.id || 'topup-none'}
        title={`充值算力卡密 · ${topupTarget?.keyPrefix || ''}`}
        open={Boolean(topupTarget)}
        onOpenChange={(open) => {
          if (!open) setTopupTarget(null);
        }}
        modalProps={{ centered: true, destroyOnHidden: true }}
        width={400}
        initialValues={{ points: 500, paidYuan: 0 }}
        onFinish={async (vals) => {
          if (!topupTarget) return true;
          try {
            await requestKeysJson(
              `/api/admin/keys/${encodeURIComponent(topupTarget.id)}/topup`,
              {
                method: 'POST',
                body: JSON.stringify({
                  points: Number(vals.points),
                  paidCents: Math.round(Number(vals.paidYuan || 0) * 100),
                  note: vals.note?.trim() || '',
                }),
              },
            );
            message.success('充值成功');
            setTopupTarget(null);
            await queryClient.invalidateQueries({ queryKey: ['tech-ai-keys'] });
            return true;
          } catch (err) {
            message.error(err instanceof Error ? err.message : '充值失败');
            return false;
          }
        }}
      >
        <ProFormDigit
          name="points"
          label="追加积分"
          min={1}
          max={100000000}
          rules={[{ required: true }]}
        />
        <ProFormDigit
          name="paidYuan"
          label="对应金额（元，可选）"
          min={0}
          fieldProps={{ precision: 2 }}
        />
        <ProFormText name="note" label="充值备注" />
      </ModalForm>

      <Modal
        centered
        destroyOnHidden
        open={Boolean(issuedRawKey)}
        title="请立即保存新签发算力卡密"
        onCancel={() => setIssuedRawKey('')}
        footer={
          <Space>
            <Button
              icon={<CopyOutlined />}
              onClick={() => {
                void navigator.clipboard.writeText(issuedRawKey);
                message.success('已复制完整密钥');
              }}
            >
              复制密钥
            </Button>
            <Button type="primary" onClick={() => setIssuedRawKey('')}>
              我已保存
            </Button>
          </Space>
        }
      >
        <Alert
          type="warning"
          showIcon
          style={{ marginBottom: 12 }}
          title="出于安全原因，完整卡密仅本次展示一次"
        />
        <Text code copyable={{ text: issuedRawKey }} style={{ fontSize: 14 }}>
          {issuedRawKey}
        </Text>
      </Modal>
      <Divider />
      <RedeemBatchesPanel />
    </Flex>
  );
};

interface RedeemBatchDTO {
  id: string;
  name: string;
  batchCode: string;
  points: number;
  count: number;
  redeemedCount: number;
  paidCents: number;
  status: 'active' | 'disabled';
  expiresAt: string;
  note: string;
}

interface IssuedRedeemBatch {
  batch: RedeemBatchDTO;
  codes: string[];
}

const redeemBatchesUrl = '/api/admin/redeem-batches';
const redeemBatchesQueryKey = ['tech-ai-redeem-batches'];

function exportRedeemCodes({ batch, codes }: IssuedRedeemBatch) {
  const csv = new Blob(['\uFEFF', ['兑换卡密', ...codes].join('\r\n')], {
    type: 'text/csv;charset=utf-8',
  });
  const url = URL.createObjectURL(csv);
  const link = document.createElement('a');
  link.href = url;
  link.download = `${batch.batchCode}.csv`;
  link.click();
  URL.revokeObjectURL(url);
}

function RedeemBatchesPanel() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [createOpen, setCreateOpen] = useState(false);
  const [issued, setIssued] = useState<IssuedRedeemBatch | null>(null);
  const [busyBatch, setBusyBatch] = useState<string | null>(null);

  const { data: batches = [], isLoading, error } = useQuery({
    queryKey: redeemBatchesQueryKey,
    queryFn: async () => {
      const res = await requestKeysJson<{ batches: RedeemBatchDTO[] }>(redeemBatchesUrl);
      return res.batches;
    },
  });

  const handleBatchStatus = async (row: RedeemBatchDTO) => {
    const status = row.status === 'active' ? 'disabled' : 'active';
    setBusyBatch(row.id);
    try {
      await requestKeysJson(`${redeemBatchesUrl}/${encodeURIComponent(row.id)}/status`, {
        method: 'POST',
        body: JSON.stringify({ status }),
      });
      await queryClient.invalidateQueries({ queryKey: redeemBatchesQueryKey });
      message.success(status === 'active' ? '批次已启用' : '批次已停用');
    } catch (err) {
      message.error(err instanceof Error ? err.message : '更新卡密批次失败');
    } finally {
      setBusyBatch(null);
    }
  };

  const columns: ColumnsType<RedeemBatchDTO> = [
    {
      title: '批次名称',
      dataIndex: 'name',
      render: (_, row) => (
        <>
          <div>{row.name}</div>
          {row.note && <Text type="secondary">{row.note}</Text>}
        </>
      ),
    },
    { title: '单张积分', dataIndex: 'points' },
    { title: '单张实收（分）', dataIndex: 'paidCents' },
    { title: '已兑换 / 总张数', render: (_, row) => `${row.redeemedCount} / ${row.count}` },
    {
      title: '到期时间',
      dataIndex: 'expiresAt',
      render: (value: string) => value ? dayjs(value).format('YYYY-MM-DD HH:mm') : '长期有效',
    },
    {
      title: '状态',
      dataIndex: 'status',
      render: (status: RedeemBatchDTO['status']) => (
        <Tag color={status === 'active' ? 'success' : 'warning'}>
          {status === 'active' ? '已启用' : '已停用'}
        </Tag>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      render: (_, row) => (
        <Popconfirm
          title={row.status === 'active' ? '停用后，此批次的未兑换卡密将暂停兑换。' : '确认启用该批次？'}
          onConfirm={() => handleBatchStatus(row)}
        >
          <Button type="link" size="small" disabled={busyBatch !== null} loading={busyBatch === row.id}>
            {row.status === 'active' ? '停用' : '启用'}
          </Button>
        </Popconfirm>
      ),
    },
  ];

  return (
    <Flex vertical gap={12}>
      <Flex justify="space-between" align="center" wrap gap={10}>
        <Text strong>一次性卡密批次</Text>
        <Button type="primary" icon={<PlusOutlined />} onClick={() => setCreateOpen(true)}>
          创建卡密批次
        </Button>
      </Flex>
      {error && <Alert type="error" showIcon title={error.message} />}
      <Table
        rowKey="id"
        size="middle"
        loading={isLoading}
        columns={columns}
        dataSource={batches}
        scroll={{ x: 840 }}
        pagination={{ pageSize: 12, showSizeChanger: false }}
      />

      <ModalForm<{
        name: string;
        points: number;
        count: number;
        paidYuan?: number;
        expiresAt?: dayjs.Dayjs;
        note?: string;
      }>
        title="创建卡密批次"
        open={createOpen}
        onOpenChange={setCreateOpen}
        modalProps={{ centered: true, destroyOnHidden: true }}
        width={460}
        dateFormatter={false}
        initialValues={{ points: 100, count: 10, paidYuan: 0 }}
        onFinish={async (values) => {
          try {
            const result = await requestKeysJson<IssuedRedeemBatch>(redeemBatchesUrl, {
              method: 'POST',
              body: JSON.stringify({
                name: values.name.trim(),
                points: values.points,
                count: values.count,
                paidCents: Math.round(Number(values.paidYuan || 0) * 100),
                expiresAt: values.expiresAt?.toISOString() ?? '',
                note: values.note?.trim() ?? '',
              }),
            });
            setIssued(result);
            void queryClient.invalidateQueries({ queryKey: redeemBatchesQueryKey });
            return true;
          } catch (err) {
            message.error(err instanceof Error ? err.message : '创建卡密批次失败');
            return false;
          }
        }}
      >
        <ProFormText
          name="name"
          label="批次名称"
          fieldProps={{ maxLength: 100 }}
          rules={[{ required: true, whitespace: true }]}
        />
        <ProFormDigit name="points" label="单张积分" min={0.01} fieldProps={{ precision: 6 }} rules={[{ required: true }]} />
        <ProFormDigit name="count" label="张数（1~500）" min={1} max={500} fieldProps={{ precision: 0 }} rules={[{ required: true }]} />
        <ProFormDigit name="paidYuan" label="单张实收金额（元，内部留痕用）" min={0} fieldProps={{ precision: 2 }} />
        <Form.Item name="expiresAt" label="到期时间">
          <DatePicker showTime placeholder="长期有效" />
        </Form.Item>
        <ProFormText name="note" label="备注" fieldProps={{ maxLength: 500 }} />
      </ModalForm>

      <Modal
        centered
        destroyOnHidden
        open={issued !== null}
        title={issued ? `保存卡密 · ${issued.batch.name}` : '保存卡密'}
        closable={false}
        keyboard={false}
        mask={{ closable: false }}
        footer={issued && (
          <Space wrap>
            <Button
              icon={<CopyOutlined />}
              onClick={async () => {
                try {
                  await navigator.clipboard.writeText(issued.codes.join('\n'));
                  message.success('已复制全部卡密');
                } catch {
                  message.error('复制失败，请从文本框复制或导出 CSV');
                }
              }}
            >
              复制全部
            </Button>
            <Button onClick={() => exportRedeemCodes(issued)}>导出 CSV</Button>
            <Button type="primary" onClick={() => setIssued(null)}>我已保存</Button>
          </Space>
        )}
      >
        <Alert
          type="warning"
          showIcon
          style={{ marginBottom: 12 }}
          title="完整卡密仅展示一次，请保存后关闭"
        />
        <Input.TextArea
          aria-label="本批次完整卡密"
          readOnly
          value={issued?.codes.join('\n') ?? ''}
          autoSize={{ minRows: 4, maxRows: 12 }}
        />
      </Modal>
    </Flex>
  );
}
