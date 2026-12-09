import { ArrowLeftOutlined } from '@ant-design/icons';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { history, useSearchParams } from '@umijs/max';
import { App, Button, Flex, Space, Spin, Tag, Typography } from 'antd';
import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { jdApi } from '@/services/manage/jd';
import type { JdContentItem } from '@/services/manage/types';
import { JdAuditFeedbackLogDrawer } from './JdAuditFeedbackLogDrawer';
import {
  type JdGraphicRejectConfirmPayload,
  JdGraphicRejectModal,
} from './JdGraphicRejectModal';
import { JdGraphicSplitView } from './JdGraphicSplitView';
import { preloadJdPostImages, preloadJdSkuImages } from './JdSafeImage';
import {
  type AuditHotkeyGuardParams,
  shouldIgnoreAuditHotkey,
} from './jdGraphicSplitHelpers';

const { Text } = Typography;

export { type AuditHotkeyGuardParams, shouldIgnoreAuditHotkey };

/**
 * 京东图文纯净审核工作台：一屏双栏独立滚动、顶部统一导航、右栏吸底决策条与键盘连审。
 */
export const JdGraphicAuditStudio: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [searchParams] = useSearchParams();
  const fromProduction = searchParams.get('from') === 'production';
  const targetSkuPoolId = Number(searchParams.get('skuPoolId') || 0);
  const targetSkuCode = (searchParams.get('skuId') || '').trim();
  const targetItemId = Number(searchParams.get('itemId') || 0);
  const locateKey = `${targetItemId}|${targetSkuPoolId}|${targetSkuCode}`;
  const initialLocateKeyRef = useRef<string>('');

  const [cursor, setCursor] = useState(0);
  const [overridePost, setOverridePost] = useState<JdContentItem | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [rejectOpen, setRejectOpen] = useState(false);
  const [logDrawerOpen, setLogDrawerOpen] = useState(false);
  const [traceDrawerOpen, setTraceDrawerOpen] = useState(false);

  const { data: pendingList = [], isLoading: pendingLoading } = useQuery({
    queryKey: ['jd-items', 'graphic', { auditStatus: 'pending' }],
    queryFn: () => jdApi.listJdItems('graphic', { auditStatus: 'pending' }),
  });

  const { data: auditStats } = useQuery({
    queryKey: ['jd-graphic-audit-stats'],
    queryFn: () => jdApi.getJdAuditStats(),
  });

  useEffect(() => {
    if (
      locateKey !== '0|0|' &&
      pendingList.length > 0 &&
      initialLocateKeyRef.current !== locateKey
    ) {
      initialLocateKeyRef.current = locateKey;
      const matchedIdx = pendingList.findIndex(
        (it) =>
          (targetItemId > 0 && it.id === targetItemId) ||
          (targetSkuPoolId > 0 && it.skuPoolId === targetSkuPoolId) ||
          (targetSkuCode !== '' && it.skuId === targetSkuCode),
      );
      if (matchedIdx >= 0) {
        setCursor(matchedIdx);
        return;
      }
    }
    if (pendingList.length === 0) {
      setCursor(0);
    } else if (cursor >= pendingList.length) {
      setCursor(pendingList.length - 1);
    }
  }, [
    cursor,
    locateKey,
    pendingList,
    targetItemId,
    targetSkuCode,
    targetSkuPoolId,
  ]);

  const current: JdContentItem | null = pendingList[cursor] || null;

  useEffect(() => {
    setOverridePost(null);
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

  const activeItem: JdContentItem | null = useMemo(() => {
    if (!overridePost) return current;
    const latestFromSku = resolvedSku?.items?.find(
      (it) => it.id === overridePost.id,
    );
    const latestFromPending = pendingList.find(
      (it) => it.id === overridePost.id,
    );
    return latestFromSku || latestFromPending || overridePost;
  }, [overridePost, current, resolvedSku?.items, pendingList]);

  useEffect(() => {
    setRejectOpen(false);
  }, [activeItem?.id]);

  useEffect(() => {
    // 延后并降级邻帖预加载为低优先级，绝不抢占当前待审帖首屏 6 个并发连接
    let idleId: number | undefined;
    const timerId = window.setTimeout(() => {
      const runPreload = () => {
        if (resolvedSku) {
          preloadJdSkuImages(resolvedSku, {
            includeFull: false,
            priority: 'low',
          });
          for (const sibling of resolvedSku.items || []) {
            if (sibling.id !== activeItem?.id) {
              preloadJdPostImages(sibling, { priority: 'low' });
            }
          }
        }
        const next1 = pendingList[cursor + 1];
        if (next1) {
          preloadJdPostImages(next1, { priority: 'low' });
        }
        const next2 = pendingList[cursor + 2];
        if (next2) {
          preloadJdPostImages(next2, { priority: 'low' });
        }
        const next3 = pendingList[cursor + 3];
        if (next3) {
          preloadJdPostImages(next3, { priority: 'low' });
        }
      };
      if (typeof window.requestIdleCallback === 'function') {
        idleId = window.requestIdleCallback(runPreload, { timeout: 1200 });
      } else {
        runPreload();
      }
    }, 600);
    return () => {
      window.clearTimeout(timerId);
      if (
        idleId !== undefined &&
        typeof window.cancelIdleCallback === 'function'
      ) {
        window.cancelIdleCallback(idleId);
      }
    };
  }, [resolvedSku, activeItem?.id, pendingList, cursor]);

  const refreshAll = useCallback(async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['jd-items', 'graphic'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-summary', 'graphic'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-skus'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-audit-stats'] }),
      queryClient.invalidateQueries({
        queryKey: ['jd-graphic-audit-feedback'],
      }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-visual-assets'] }),
      queryClient.invalidateQueries({ queryKey: ['bizDashboard'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  }, [queryClient]);

  const handleApprove = useCallback(async () => {
    if (!activeItem || submitting) return;
    setSubmitting(true);
    try {
      await jdApi.auditJdItem(
        'graphic',
        activeItem.id,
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
  }, [activeItem, submitting, message, refreshAll]);

  const handleConfirmReject = async (
    payload: JdGraphicRejectConfirmPayload,
  ) => {
    if (!activeItem || submitting) return;
    setSubmitting(true);
    try {
      await jdApi.auditJdItem(
        'graphic',
        activeItem.id,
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
        const targetSkuPoolId = activeItem.skuPoolId || resolvedSku?.id;
        if (targetSkuPoolId) {
          try {
            await jdApi.generateJdAutoPost(targetSkuPoolId, {
              slotIndex: activeItem.slotIndex || 1,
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
          message.warning(
            '已驳回该条成品（未关联商品池ID，请前往制作池重生成）',
          );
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

  useEffect(() => {
    if (typeof window === 'undefined') return undefined;
    const handleKeyDown = (ev: KeyboardEvent) => {
      const target = ev.target as HTMLElement | null;
      const hasDomOverlay = Boolean(
        document.querySelector(
          '.ant-modal-wrap:not([style*="display: none"]), .ant-image-preview-operations, .ant-image-preview-body',
        ),
      );
      if (
        shouldIgnoreAuditHotkey({
          metaKey: ev.metaKey,
          ctrlKey: ev.ctrlKey,
          altKey: ev.altKey,
          targetTagName: target?.tagName,
          isContentEditable: Boolean(target?.isContentEditable),
          isInsideInputLike: Boolean(
            target?.closest?.(
              'input, textarea, select, [contenteditable="true"]',
            ),
          ),
          modalOrDrawerOpen: rejectOpen || logDrawerOpen || traceDrawerOpen,
          hasDomOverlay,
          submitting,
        })
      ) {
        return;
      }
      if (!activeItem) return;
      const lower = ev.key.toLowerCase();
      if (lower === 'r') {
        if (activeItem.auditStatus !== 'rejected') {
          ev.preventDefault();
          setRejectOpen(true);
        }
      } else if (lower === 'a') {
        if (activeItem.auditStatus !== 'approved') {
          ev.preventDefault();
          void handleApprove();
        }
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [
    activeItem,
    handleApprove,
    logDrawerOpen,
    rejectOpen,
    submitting,
    traceDrawerOpen,
  ]);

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

  const auditToolbarLeft = (
    <Space size={8} align="center" wrap>
      {fromProduction && (
        <Button
          size="small"
          type="text"
          icon={<ArrowLeftOutlined />}
          style={{ paddingInline: 4, fontSize: 12.5 }}
          onClick={() => history.push('/jd/graphic?tab=production')}
        >
          制作池
        </Button>
      )}
      {(auditStats?.needsAdjustCount ?? 0) > 0 && (
        <Tag
          color="warning"
          style={{
            margin: 0,
            borderRadius: 999,
            fontSize: 11.5,
            cursor: 'pointer',
          }}
          onClick={() => history.push('/jd/graphic?tab=assets')}
        >
          待调整资产 {auditStats?.needsAdjustCount}
        </Tag>
      )}
      {!current && (
        <Space size={6} align="center">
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
      )}
    </Space>
  );

  const auditDecisionBar = (
    <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
      <Text type="secondary" style={{ fontSize: 11.5 }}>
        快捷键：R 驳回 · A 通过
      </Text>

      <Space size={10}>
        <Button
          color="red"
          variant="solid"
          disabled={
            !activeItem || submitting || activeItem.auditStatus === 'rejected'
          }
          style={{ minWidth: 86, height: 34, borderRadius: 8, fontWeight: 500 }}
          onClick={() => setRejectOpen(true)}
        >
          {activeItem?.auditStatus === 'rejected' ? '已驳回' : '驳回'}
        </Button>

        <Button
          color="green"
          variant="solid"
          loading={submitting}
          disabled={!activeItem || activeItem.auditStatus === 'approved'}
          style={{ minWidth: 86, height: 34, borderRadius: 8, fontWeight: 500 }}
          onClick={() => void handleApprove()}
        >
          {activeItem?.auditStatus === 'approved' ? '已通过' : '通过'}
        </Button>
      </Space>
    </Flex>
  );

  return (
    <>
      <JdGraphicSplitView
        auditMode
        editableCopy
        sku={resolvedSku}
        forcedPost={activeItem}
        fallbackItem={activeItem || current}
        auditToolbarLeft={auditToolbarLeft}
        onOpenAuditLog={() => setLogDrawerOpen(true)}
        auditLogCount={auditStats?.deletedEventCount}
        auditDecisionBar={auditDecisionBar}
        traceDrawerOpen={traceDrawerOpen}
        onTraceDrawerOpenChange={setTraceDrawerOpen}
        onSelectPost={(targetPost) => {
          const nextCursor = pendingList.findIndex(
            (item) => item.id === targetPost.id,
          );
          if (nextCursor >= 0) {
            setOverridePost(null);
            setCursor(nextCursor);
          } else {
            setOverridePost(targetPost);
          }
        }}
        onSkuChange={() => {
          void refreshAll();
        }}
        onBack={() => history.push('/jd/graphic?tab=production')}
      />
      <JdGraphicRejectModal
        open={rejectOpen}
        item={activeItem}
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
