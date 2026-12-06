import {
  FileTextOutlined,
  LeftOutlined,
  RightOutlined,
  StarOutlined,
} from '@ant-design/icons';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { history } from '@umijs/max';
import { App, Button, Flex, Space, Spin, Tag, Typography } from 'antd';
import React, { useEffect, useState } from 'react';
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import type { JdContentItem } from '@/services/manage/types';
import { JdAuditFeedbackLogDrawer } from './JdAuditFeedbackLogDrawer';
import {
  JdGraphicRejectModal,
  type JdGraphicRejectConfirmPayload,
} from './JdGraphicRejectModal';
import { JdGraphicSplitView } from './JdGraphicSplitView';
import { preloadJdImageUrl, preloadJdSkuImages } from './JdSafeImage';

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
  const [logDrawerOpen, setLogDrawerOpen] = useState(false);

  const { data: pendingList = [], isLoading: pendingLoading } = useQuery({
    queryKey: ['jd-items', 'graphic', { auditStatus: 'pending' }],
    queryFn: () => jdApi.listJdItems('graphic', { auditStatus: 'pending' }),
  });

  const { data: auditStats } = useQuery({
    queryKey: ['jd-graphic-audit-stats'],
    queryFn: () => jdApi.getJdAuditStats(),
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
  }, [current?.id]);

  // 无待审成品时，回退拉取第 1 条 SKU，确保点击审核可直接展示左右分栏视图
  const { data: fallbackPool, isLoading: fallbackPoolLoading } = useQuery({
    queryKey: ['jd-graphic-skus', 'audit-fallback'],
    queryFn: () => jdApi.listJdSkus({ limit: 1 }),
    enabled: !pendingLoading && !current,
  });

  const targetSkuKey =
    (current?.skuPoolId ? String(current.skuPoolId) : current?.skuId) ||
    fallbackPool?.items?.[0]?.id ||
    '';

  const { data: skuDetail, isLoading: skuLoading } = useQuery({
    queryKey: ['jd-graphic-sku-detail', 'audit', String(targetSkuKey)],
    queryFn: () => jdApi.getJdSkuDetail(targetSkuKey),
    enabled: Boolean(targetSkuKey),
    placeholderData: keepPreviousData,
  });

  const resolvedSku = skuDetail?.item || null;

  useEffect(() => {
    if (resolvedSku) {
      preloadJdSkuImages(resolvedSku, { includeFull: true, priority: 'low' });
    }
    const nextItem = pendingList[cursor + 1];
    if (nextItem) {
      const nextUrl = nextItem.coverUrl || nextItem.mediaFiles?.[0]?.url;
      if (nextUrl) {
        preloadJdImageUrl(buildJdImageUrl(nextUrl), { priority: 'low' });
      }
    }
  }, [resolvedSku, pendingList, cursor]);

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['jd-items', 'graphic'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-summary', 'graphic'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-skus'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-audit-stats'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-audit-feedback'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-visual-assets'] }),
      queryClient.invalidateQueries({ queryKey: ['bizDashboard'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  const handleApprove = async (grade: 'normal' | 'excellent' = 'normal') => {
    if (!current || submitting) return;
    setSubmitting(true);
    try {
      await jdApi.auditJdItem(
        'graphic',
        current.id,
        'approved',
        grade === 'excellent' ? '优质通过' : '审核通过',
        grade,
      );
      message.success(
        grade === 'excellent' ? '已标为优质通过' : '已审核通过',
      );
      await refreshAll();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '审核通过失败');
    } finally {
      setSubmitting(false);
    }
  };

  const handleConfirmReject = async (
    payload: JdGraphicRejectConfirmPayload,
  ) => {
    if (!current || submitting) return;
    setSubmitting(true);
    try {
      await jdApi.auditJdItem(
        'graphic',
        current.id,
        'rejected',
        payload.reason,
        'rejected',
        {
          reasons: payload.reasons,
          customNote: payload.customNote,
          assetDispositions: payload.assetDispositions,
        },
      );
      setRejectOpen(false);
      if (payload.regenerateNow) {
        const targetSkuPoolId = current.skuPoolId || resolvedSku?.id;
        if (targetSkuPoolId) {
          try {
            await jdApi.generateJdAutoPost(targetSkuPoolId, {
              slotIndex: current.slotIndex || 1,
              mode: 'grid',
              autoBuildMultiview: false,
              useVisualAssets: true,
              forceRegenerate: true,
            });
            message.success('已驳回并重新生成本组图文');
          } catch (regenErr) {
            message.warning(
              `已驳回（黑名单与处置已生效），但重生成失败：${
                regenErr instanceof Error ? regenErr.message : '未知错误'
              }`,
            );
          }
        } else {
          message.warning('已驳回该条成品（未关联商品池ID，请前往制作池重生成）');
        }
      } else {
        message.warning('已驳回并记录资产处置与反馈');
      }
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

  const auditStatsPill = (
    <>
      {auditStats && auditStats.totalAudited > 0 && (
        <Tag
          color="blue"
          style={{ margin: 0, borderRadius: 999, fontSize: 12 }}
        >
          通过率 {auditStats.passRate}% · 优质率 {auditStats.excellentRate}%
        </Tag>
      )}
      {(auditStats?.needsAdjustCount ?? 0) > 0 && (
        <Tag
          color="warning"
          style={{
            margin: 0,
            borderRadius: 999,
            fontSize: 12,
            cursor: 'pointer',
          }}
          onClick={() => history.push('/jd/graphic?tab=assets')}
        >
          待调整资产 {auditStats?.needsAdjustCount}
        </Tag>
      )}
      <Button
        size="small"
        icon={<FileTextOutlined />}
        style={{ borderRadius: 999, fontSize: 12 }}
        onClick={() => setLogDrawerOpen(true)}
      >
        审核与删图日志
        {(auditStats?.deletedEventCount ?? 0) > 0
          ? ` (${auditStats?.deletedEventCount})`
          : ''}
      </Button>
    </>
  );

  const headerExtra = current ? (
    <Space size={8} align="center" wrap>
      {auditStatsPill}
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
    </Space>
  ) : (
    <Space size={8} align="center" wrap>
      {auditStatsPill}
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
      <Button
        color="red"
        variant="solid"
        disabled={!current || submitting}
        style={{ minWidth: 84, height: 36, borderRadius: 8, fontWeight: 500 }}
        onClick={() => setRejectOpen(true)}
      >
        驳回
      </Button>

      <Button
        color="green"
        variant="solid"
        loading={submitting}
        disabled={!current}
        style={{ minWidth: 84, height: 36, borderRadius: 8, fontWeight: 500 }}
        onClick={() => void handleApprove('normal')}
      >
        通过
      </Button>

      <Button
        type="primary"
        icon={<StarOutlined />}
        loading={submitting}
        disabled={!current}
        style={{
          minWidth: 108,
          height: 36,
          borderRadius: 8,
          fontWeight: 600,
          background: '#d97706',
          borderColor: '#d97706',
        }}
        onClick={() => void handleApprove('excellent')}
      >
        优质通过
      </Button>
    </Space>
  );

  return (
    <>
      <JdGraphicSplitView
        sku={resolvedSku}
        forcedPost={current}
        fallbackItem={current}
        headerExtra={headerExtra}
        footerExtra={footerExtra}
        onSelectPost={(targetPost) => {
          const nextCursor = pendingList.findIndex(
            (item) => item.id === targetPost.id,
          );
          if (nextCursor >= 0) {
            setCursor(nextCursor);
          } else {
            message.info(
              `槽位 #${targetPost.slotIndex || ''} 为已审核历史稿件，可在当前画廊对照或前往制作池查看明细`,
            );
          }
        }}
        onSkuChange={() => {
          void refreshAll();
        }}
        onBack={() => history.push('/jd/graphic?tab=production')}
      />
      <JdGraphicRejectModal
        open={rejectOpen}
        item={current}
        loading={submitting}
        onCancel={() => setRejectOpen(false)}
        onConfirm={handleConfirmReject}
      />
      <JdAuditFeedbackLogDrawer
        open={logDrawerOpen}
        onClose={() => setLogDrawerOpen(false)}
      />
    </>
  );
};
