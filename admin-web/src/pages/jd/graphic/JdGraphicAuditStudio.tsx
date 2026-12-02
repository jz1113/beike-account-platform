import { LeftOutlined, RightOutlined } from '@ant-design/icons';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { history } from '@umijs/max';
import {
  App,
  Button,
  Flex,
  Input,
  Popover,
  Space,
  Spin,
  Typography,
} from 'antd';
import React, { useEffect, useState } from 'react';
import { jdApi } from '@/services/manage/jd';
import type { JdContentItem } from '@/services/manage/types';
import { JdGraphicSplitView } from './JdGraphicSplitView';

const { Text } = Typography;

/**
 * 京东图文极简审核页：复用左右分栏视图，顶栏右侧仅保留精简「驳回 / 通过」操作。
 */
export const JdGraphicAuditStudio: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [cursor, setCursor] = useState(0);
  const [submitting, setSubmitting] = useState(false);
  const [rejectOpen, setRejectOpen] = useState(false);
  const [rejectNote, setRejectNote] = useState('');

  const { data: pendingList = [], isLoading: pendingLoading } = useQuery({
    queryKey: ['jd-items', 'graphic', { auditStatus: 'pending' }],
    queryFn: () => jdApi.listJdItems('graphic', { auditStatus: 'pending' }),
  });

  useEffect(() => {
    if (pendingList.length === 0) {
      setCursor(0);
    } else if (cursor >= pendingList.length) {
      setCursor(pendingList.length - 1);
    }
  }, [cursor, pendingList.length]);

  const current: JdContentItem | null = pendingList[cursor] || null;

  useEffect(() => {
    setRejectOpen(false);
    setRejectNote('');
  }, [current?.id]);

  // 无待审成品时，回退拉取第 1 条 SKU，确保点击审核可直接展示左右分栏视图
  const { data: fallbackPool, isLoading: fallbackPoolLoading } = useQuery({
    queryKey: ['jd-graphic-skus', 'audit-fallback'],
    queryFn: () => jdApi.listJdSkus({ limit: 1 }),
    enabled: !pendingLoading && !current,
  });

  const targetSkuKey = current?.skuId || fallbackPool?.items?.[0]?.id || '';

  const { data: skuDetail, isLoading: skuLoading } = useQuery({
    queryKey: ['jd-graphic-sku-detail', 'audit', String(targetSkuKey)],
    queryFn: () => jdApi.getJdSkuDetail(targetSkuKey),
    enabled: Boolean(targetSkuKey),
    placeholderData: keepPreviousData,
  });

  const resolvedSku = skuDetail?.item || null;

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['jd-items', 'graphic'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-summary', 'graphic'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-skus'] }),
      queryClient.invalidateQueries({ queryKey: ['bizDashboard'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  const handleApprove = async () => {
    if (!current || submitting) return;
    setSubmitting(true);
    try {
      await jdApi.auditJdItem(
        'graphic',
        current.id,
        'approved',
        '审核通过',
        'normal',
      );
      message.success('已审核通过');
      await refreshAll();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '审核通过失败');
    } finally {
      setSubmitting(false);
    }
  };

  const handleConfirmReject = async () => {
    if (!current || submitting) return;
    setSubmitting(true);
    try {
      await jdApi.auditJdItem(
        'graphic',
        current.id,
        'rejected',
        rejectNote.trim() || '审核驳回',
        'rejected',
      );
      message.warning('已驳回该条成品');
      setRejectOpen(false);
      setRejectNote('');
      await refreshAll();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '驳回失败');
    } finally {
      setSubmitting(false);
    }
  };

  const isBooting =
    pendingLoading ||
    (!current && fallbackPoolLoading) ||
    (Boolean(targetSkuKey) && skuLoading && !resolvedSku);

  if (isBooting) {
    return (
      <Flex
        vertical
        align="center"
        justify="center"
        gap={12}
        style={{ padding: 96 }}
      >
        <Spin size="large" />
        <Text type="secondary">正在加载审核视图...</Text>
      </Flex>
    );
  }

  const headerExtra = current ? (
    <Space size={4} align="center">
      {pendingList.length > 1 && (
        <Button
          size="small"
          type="text"
          icon={<LeftOutlined />}
          disabled={submitting || cursor <= 0}
          onClick={() => setCursor((c) => Math.max(0, c - 1))}
        />
      )}
      <Text type="secondary" style={{ fontSize: 12.5 }}>
        待审 {cursor + 1} / {pendingList.length}
      </Text>
      {pendingList.length > 1 && (
        <Button
          size="small"
          type="text"
          icon={<RightOutlined />}
          disabled={submitting || cursor >= pendingList.length - 1}
          onClick={() =>
            setCursor((c) => Math.min(pendingList.length - 1, c + 1))
          }
        />
      )}
    </Space>
  ) : (
    <Space size={8} align="center">
      <Text type="secondary" style={{ fontSize: 12.5 }}>
        暂无待审成品
      </Text>
      <Button
        size="small"
        type="link"
        style={{ paddingInline: 4, fontSize: 12.5 }}
        onClick={() => history.push('/jd/graphic?tab=production')}
      >
        返回制作池
      </Button>
    </Space>
  );

  const footerExtra = (
    <Space size={10}>
      <Popover
        trigger="click"
        placement="topRight"
        open={rejectOpen}
        onOpenChange={(next) => {
          if (!current || submitting) return;
          setRejectOpen(next);
        }}
        content={
          <div style={{ width: 280 }}>
            <Input.TextArea
              rows={3}
              maxLength={300}
              placeholder="输入驳回原因（可选）"
              value={rejectNote}
              onChange={(e) => setRejectNote(e.target.value)}
            />
            <Flex justify="flex-end" gap={8} style={{ marginTop: 10 }}>
              <Button
                size="small"
                onClick={() => {
                  setRejectOpen(false);
                  setRejectNote('');
                }}
              >
                取消
              </Button>
              <Button
                size="small"
                type="primary"
                danger
                loading={submitting}
                onClick={() => void handleConfirmReject()}
              >
                确认驳回
              </Button>
            </Flex>
          </div>
        }
      >
        <Button
          color="red"
          variant="solid"
          disabled={!current || submitting}
          style={{ minWidth: 88, height: 36, borderRadius: 8, fontWeight: 500 }}
        >
          驳回
        </Button>
      </Popover>

      <Button
        color="green"
        variant="solid"
        loading={submitting}
        disabled={!current}
        style={{ minWidth: 88, height: 36, borderRadius: 8, fontWeight: 500 }}
        onClick={() => void handleApprove()}
      >
        通过
      </Button>
    </Space>
  );

  return (
    <JdGraphicSplitView
      sku={resolvedSku}
      forcedPost={current}
      fallbackItem={current}
      headerExtra={headerExtra}
      footerExtra={footerExtra}
      onBack={() => history.push('/jd/graphic?tab=production')}
    />
  );
};
