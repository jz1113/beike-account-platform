import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Drawer,
  Flex,
  Input,
  Modal,
  Segmented,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import dayjs from 'dayjs';
import React, { useState } from 'react';
import {
  listQuotaApprovals,
  type QuotaApprovalRow,
  reviewQuotaApproval,
} from './aiBudgetApi';

const { Text } = Typography;

const STATUS_META: Record<string, { label: string; color: string }> = {
  pending: { label: '待审批', color: 'processing' },
  approved: { label: '已通过', color: 'success' },
  rejected: { label: '已驳回', color: 'error' },
};

export const QUOTA_APPROVALS_QUERY_KEY = ['gov-quota-approvals'];

const fmtPoints = (v?: number) =>
  typeof v === 'number'
    ? v.toLocaleString('zh-CN', { maximumFractionDigits: 2 })
    : '-';

interface Props {
  open: boolean;
  onClose: () => void;
  /** 审批通过后刷新成员列表 */
  onReviewed: () => Promise<void> | void;
}

/** 超管「待审批额度申请」抽屉：供应商机构管理员划拨额度的二级审批。 */
export const QuotaApprovalsDrawer: React.FC<Props> = ({
  open,
  onClose,
  onReviewed,
}) => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [statusFilter, setStatusFilter] = useState<string>('pending');
  const [target, setTarget] = useState<{
    row: QuotaApprovalRow;
    action: 'approve' | 'reject';
  } | null>(null);
  const [note, setNote] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const {
    data = [],
    isLoading,
    error,
  } = useQuery({
    queryKey: [...QUOTA_APPROVALS_QUERY_KEY, statusFilter],
    queryFn: () => listQuotaApprovals(statusFilter),
    enabled: open,
  });

  const closeReview = () => {
    setTarget(null);
    setNote('');
  };

  const submitReview = async () => {
    if (!target) return;
    if (target.action === 'reject' && !note.trim()) {
      message.warning('驳回时请填写审批意见');
      return;
    }
    setSubmitting(true);
    try {
      await reviewQuotaApproval(target.row.id, {
        action: target.action,
        reviewNote: note.trim(),
      });
      message.success(
        target.action === 'approve' ? '已通过该额度申请' : '已驳回该额度申请',
      );
      closeReview();
      await queryClient.invalidateQueries({
        queryKey: QUOTA_APPROVALS_QUERY_KEY,
      });
      await onReviewed();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '审批操作失败');
    } finally {
      setSubmitting(false);
    }
  };

  const columns: ColumnsType<QuotaApprovalRow> = [
    {
      title: '申请对象',
      width: 170,
      render: (_, r) => (
        <Flex vertical gap={2}>
          <Text strong>
            {r.targetNickname ||
              r.targetUsername ||
              `成员#${r.targetUserId ?? '-'}`}
          </Text>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {r.orgName || (r.orgId ? `机构#${r.orgId}` : '-')}
          </Text>
        </Flex>
      ),
    },
    {
      title: '额度变更（积分）',
      width: 170,
      render: (_, r) => (
        <Text style={{ fontVariantNumeric: 'tabular-nums' }}>
          {fmtPoints(r.fromPoints ?? r.oldQuotaPoints)} →{' '}
          <b>
            {fmtPoints(
              r.toPoints ?? r.newQuotaPoints ?? r.requestedQuotaPoints,
            )}
          </b>
        </Text>
      ),
    },
    {
      title: '申请人 / 说明',
      render: (_, r) => (
        <Flex vertical gap={2}>
          <Text>{r.requesterNickname || r.requesterName || '-'}</Text>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {r.reason || '未填写变更说明'}
          </Text>
          {r.reviewNote && (
            <Text type="secondary" style={{ fontSize: 12 }}>
              审批意见：{r.reviewNote}
            </Text>
          )}
        </Flex>
      ),
    },
    {
      title: '状态',
      width: 90,
      render: (_, r) => {
        const meta = STATUS_META[r.status] || {
          label: r.status,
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
      title: '申请时间',
      width: 140,
      render: (_, r) =>
        r.createdAt ? dayjs(r.createdAt).format('MM-DD HH:mm') : '-',
    },
    {
      title: '操作',
      width: 120,
      fixed: 'right',
      render: (_, r) =>
        r.status === 'pending' ? (
          <Space size={8}>
            <a onClick={() => setTarget({ row: r, action: 'approve' })}>通过</a>
            <a
              style={{ color: 'var(--ant-red-7)' }}
              onClick={() => setTarget({ row: r, action: 'reject' })}
            >
              驳回
            </a>
          </Space>
        ) : (
          <Text type="secondary">—</Text>
        ),
    },
  ];

  return (
    <Drawer
      title="待审批额度申请"
      open={open}
      onClose={onClose}
      size={720}
      destroyOnHidden
    >
      <Flex vertical gap={12}>
        <Alert
          type="info"
          showIcon
          title="供应商机构管理员划拨的 AI 额度需经平台超管二级审批，通过后才会实际生效。"
        />
        <Segmented
          value={statusFilter}
          onChange={(v) => setStatusFilter(String(v))}
          options={[
            { label: '待审批', value: 'pending' },
            { label: '已通过', value: 'approved' },
            { label: '已驳回', value: 'rejected' },
          ]}
        />
        {error && (
          <Alert
            type="error"
            showIcon
            title={error instanceof Error ? error.message : '读取审批列表失败'}
          />
        )}
        <Table<QuotaApprovalRow>
          rowKey="id"
          size="middle"
          loading={isLoading}
          columns={columns}
          dataSource={data}
          scroll={{ x: 680 }}
          pagination={{ pageSize: 10, showSizeChanger: false }}
        />
      </Flex>

      <Modal
        centered
        destroyOnHidden
        open={Boolean(target)}
        title={target?.action === 'approve' ? '通过额度申请' : '驳回额度申请'}
        okText={target?.action === 'approve' ? '确认通过' : '确认驳回'}
        okButtonProps={{ danger: target?.action === 'reject' }}
        confirmLoading={submitting}
        onOk={submitReview}
        onCancel={closeReview}
      >
        <Input.TextArea
          rows={3}
          maxLength={200}
          showCount
          value={note}
          onChange={(e) => setNote(e.target.value)}
          placeholder={
            target?.action === 'reject'
              ? '请填写驳回原因（必填）'
              : '审批意见（选填）'
          }
        />
      </Modal>
    </Drawer>
  );
};
