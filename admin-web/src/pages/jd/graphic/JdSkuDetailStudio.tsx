import {
  LeftOutlined,
  RightOutlined,
  SlidersOutlined,
} from '@ant-design/icons';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { history, useSearchParams } from '@umijs/max';
import { App, Button, Flex, Result, Space, Spin, Typography } from 'antd';
import React, { useEffect, useMemo, useState } from 'react';
import { jdApi } from '@/services/manage/jd';
import type {
  JdSkuPoolDetailResponse,
  JdSkuPoolItem,
} from '@/services/manage/types';
import {
  JdGraphicSplitView,
  type JdSalvageResolvedPayload,
} from './JdGraphicSplitView';
import { preloadJdPostImages, preloadJdSkuImages } from './JdSafeImage';
import {
  filterJdSalvageItemsBySource,
  normalizeJdSalvageSourceFilter,
} from './jdSalvageHelpers';

const { Text } = Typography;

/**
 * 结合处理前的待回捞列表顺序与最新队列，挑选下一条待回捞 SKU：
 * 1. 优先顺延至原列表中位于 currentSkuId 之后且仍在最新队列的首个商品；
 * 2. 若当前已位于末尾或后继项已被处理，则回绕至最新队列中的首条剩余商品；
 * 3. 若最新队列已清空，返回 null 以触发返回回捞池列表。
 */
export function pickNextSalvageSku(
  prevItems: JdSkuPoolItem[],
  freshItems: JdSkuPoolItem[],
  currentSkuId: number,
): JdSkuPoolItem | null {
  const remaining = freshItems.filter((it) => it.id !== currentSkuId);
  if (remaining.length === 0) return null;
  const remainingById = new Map(remaining.map((it) => [it.id, it]));
  const prevIdx = prevItems.findIndex((it) => it.id === currentSkuId);
  if (prevIdx >= 0) {
    for (let i = prevIdx + 1; i < prevItems.length; i += 1) {
      const match = remainingById.get(prevItems[i].id);
      if (match) return match;
    }
  }
  return remaining[0];
}

const SKU_CACHE_PREFIXES = [
  ['jd-graphic-skus'],
  ['jd-graphic-production-skus'],
  ['jd-graphic-salvage-skus'],
  ['jd-graphic-salvage-queue'],
] as const;

function findCachedSkuPoolItem(
  queryClient: ReturnType<typeof useQueryClient>,
  targetIdOrCode: string | number,
): {
  item: JdSkuPoolItem;
  prevId: number;
  nextId: number;
  position: number;
  total: number;
} | null {
  const strKey = String(targetIdOrCode || '').trim();
  if (!strKey) return null;
  const numId = Number(strKey);
  for (const prefix of SKU_CACHE_PREFIXES) {
    const entries = queryClient.getQueriesData<{ items?: JdSkuPoolItem[] }>({
      queryKey: [...prefix],
    });
    for (const [, cached] of entries) {
      const list = cached?.items;
      if (!Array.isArray(list) || list.length === 0) continue;
      const idx = list.findIndex(
        (it) =>
          (Number.isFinite(numId) && numId > 0 && it.id === numId) ||
          it.skuId === strKey,
      );
      if (idx >= 0) {
        return {
          item: list[idx],
          prevId: idx > 0 ? list[idx - 1].id : 0,
          nextId: idx + 1 < list.length ? list[idx + 1].id : 0,
          position: idx + 1,
          total: list.length,
        };
      }
    }
  }
  return null;
}

function findCachedSkuDetailPlaceholder(
  queryClient: ReturnType<typeof useQueryClient>,
  rawId: string,
): JdSkuPoolDetailResponse | undefined {
  const hit = findCachedSkuPoolItem(queryClient, rawId);
  return hit || undefined;
}

/**
 * 京东图文「采集后查看」纯净左右分栏页面。
 */
export const JdSkuDetailStudio: React.FC = () => {
  const [searchParams] = useSearchParams();
  const queryClient = useQueryClient();
  const { message } = App.useApp();

  const rawId = searchParams.get('id') || searchParams.get('skuId') || '';
  const scopeAssignDate = searchParams.get('assignDate') || '';
  const scopeStartDate = searchParams.get('startDate') || '';
  const scopeEndDate = searchParams.get('endDate') || '';
  const scopeNodeKey = searchParams.get('nodeKey') || '';
  const scopeCatL1 = searchParams.get('catL1') || '';
  const scopeCatL2 = searchParams.get('catL2') || '';
  const scopeCatL3 = searchParams.get('catL3') || '';
  const scopeKeyword = searchParams.get('keyword') || '';
  const scopeSource = normalizeJdSalvageSourceFilter(
    searchParams.get('source'),
  );
  const fromTab = searchParams.get('from');
  const salvageBackRoute = useMemo(() => {
    const qs = new URLSearchParams({ tab: 'salvage' });
    if (scopeSource !== 'all') qs.set('source', scopeSource);
    if (scopeStartDate) qs.set('startDate', scopeStartDate);
    if (scopeEndDate) qs.set('endDate', scopeEndDate);
    if (scopeCatL1 && scopeCatL1 !== 'ALL') qs.set('catL1', scopeCatL1);
    if (scopeCatL2 && scopeCatL2 !== 'ALL') qs.set('catL2', scopeCatL2);
    if (scopeCatL3 && scopeCatL3 !== 'ALL') qs.set('catL3', scopeCatL3);
    if (scopeKeyword) qs.set('keyword', scopeKeyword);
    return `/jd/graphic?${qs.toString()}`;
  }, [
    scopeSource,
    scopeStartDate,
    scopeEndDate,
    scopeCatL1,
    scopeCatL2,
    scopeCatL3,
    scopeKeyword,
  ]);
  const backRoute =
    fromTab === 'production'
      ? '/jd/graphic?tab=production'
      : fromTab === 'salvage'
        ? salvageBackRoute
        : '/jd/graphic';

  const [advancingSalvage, setAdvancingSalvage] = useState(false);
  const [manualComposeMode, setManualComposeMode] = useState(false);

  useEffect(() => {
    if (rawId !== undefined) {
      setManualComposeMode(false);
    }
  }, [rawId]);

  const {
    data: detailData,
    isLoading,
    error: detailError,
    refetch,
  } = useQuery({
    queryKey: ['jd-graphic-sku-detail', rawId, scopeAssignDate, scopeNodeKey],
    queryFn: () =>
      jdApi.getJdSkuDetail(rawId, {
        assignDate: scopeAssignDate || undefined,
        nodeKey: scopeNodeKey || undefined,
      }),
    enabled: Boolean(rawId),
    placeholderData: (previousData) =>
      previousData ?? findCachedSkuDetailPlaceholder(queryClient, rawId),
  });

  const sku: JdSkuPoolItem | null = detailData?.item || null;
  const isSalvageContext = Boolean(
    fromTab === 'salvage' ||
      sku?.imageFilter?.status === 'manual_salvage' ||
      sku?.multiview?.status === 'failed',
  );

  const salvageListParams = useMemo(
    () => ({
      progress: 'manual_salvage',
      assignDate: scopeAssignDate || undefined,
      startDate: scopeStartDate || undefined,
      endDate: scopeEndDate || undefined,
      nodeKey: scopeNodeKey || undefined,
      catL1: scopeCatL1 && scopeCatL1 !== 'ALL' ? scopeCatL1 : undefined,
      catL2: scopeCatL2 && scopeCatL2 !== 'ALL' ? scopeCatL2 : undefined,
      catL3: scopeCatL3 && scopeCatL3 !== 'ALL' ? scopeCatL3 : undefined,
      keyword: scopeKeyword || undefined,
    }),
    [
      scopeAssignDate,
      scopeStartDate,
      scopeEndDate,
      scopeNodeKey,
      scopeCatL1,
      scopeCatL2,
      scopeCatL3,
      scopeKeyword,
    ],
  );

  const { data: salvageQueueData } = useQuery({
    queryKey: ['jd-graphic-salvage-queue', salvageListParams],
    queryFn: () => jdApi.listJdSkus(salvageListParams),
    enabled: isSalvageContext,
    placeholderData: keepPreviousData,
  });

  const salvageItems = useMemo(
    () =>
      filterJdSalvageItemsBySource(
        salvageQueueData?.items || [],
        scopeSource,
      ),
    [salvageQueueData?.items, scopeSource],
  );
  const parsedRawId = Number(rawId);
  const isSwitchingSku =
    Boolean(rawId) &&
    Number.isFinite(parsedRawId) &&
    parsedRawId > 0 &&
    Boolean(sku) &&
    sku?.id !== parsedRawId;

  useEffect(() => {
    if (
      (sku &&
        (!Number.isFinite(parsedRawId) ||
          parsedRawId <= 0 ||
          sku.id === parsedRawId)) ||
      detailError
    ) {
      setAdvancingSalvage(false);
    }
  }, [sku, parsedRawId, detailError]);

  const salvageCurrentIdx = salvageItems.findIndex((it) => it.id === sku?.id);

  useEffect(() => {
    if (!sku) return;
    // 优先高优预热当前 SKU 成品图缩略图，避免左栏原图抢占首屏连接池
    for (const post of sku.items || []) {
      preloadJdPostImages(post, { priority: 'high' });
    }

    const scheduleIdle =
      typeof window !== 'undefined' &&
      typeof window.requestIdleCallback === 'function'
        ? (cb: () => void) => window.requestIdleCallback(cb, { timeout: 600 })
        : (cb: () => void) => window.setTimeout(cb, 150);
    const cancelIdle =
      typeof window !== 'undefined' &&
      typeof window.cancelIdleCallback === 'function'
        ? (id: number) => window.cancelIdleCallback(id)
        : (id: number) => window.clearTimeout(id);

    const idleHandle = scheduleIdle(() => {
      preloadJdSkuImages(sku, { includeFull: false, priority: 'low' });
      if (detailData?.prevId) {
        const prevHit = findCachedSkuPoolItem(queryClient, detailData.prevId);
        if (prevHit?.item) {
          preloadJdSkuImages(prevHit.item, {
            includeFull: false,
            priority: 'low',
          });
        }
      }
      if (detailData?.nextId) {
        const nextHit = findCachedSkuPoolItem(queryClient, detailData.nextId);
        if (nextHit?.item) {
          preloadJdSkuImages(nextHit.item, {
            includeFull: false,
            priority: 'low',
          });
        }
      }
      if (isSalvageContext && salvageCurrentIdx >= 0) {
        if (salvageItems[salvageCurrentIdx - 1]) {
          preloadJdSkuImages(salvageItems[salvageCurrentIdx - 1], {
            includeFull: false,
            priority: 'low',
          });
        }
        if (salvageItems[salvageCurrentIdx + 1]) {
          preloadJdSkuImages(salvageItems[salvageCurrentIdx + 1], {
            includeFull: false,
            priority: 'low',
          });
        }
      }
    });

    return () => cancelIdle(idleHandle);
  }, [
    sku,
    detailData?.prevId,
    detailData?.nextId,
    isSalvageContext,
    salvageCurrentIdx,
    salvageItems,
    queryClient,
  ]);

  const navigateToSalvageSku = (targetId: number) => {
    const qs = new URLSearchParams(searchParams);
    qs.set('id', String(targetId));
    qs.delete('skuId');
    if (!qs.get('from')) {
      qs.set('from', 'salvage');
    }
    history.replace(`/jd/graphic/detail?${qs.toString()}`);
  };

  const handleSalvageResolved = async (payload: JdSalvageResolvedPayload) => {
    const prevItems = salvageItems;
    setAdvancingSalvage(true);
    let freshItems: JdSkuPoolItem[] = [];
    try {
      const freshPool = await jdApi.listJdSkus(salvageListParams);
      queryClient.setQueryData(
        ['jd-graphic-salvage-queue', salvageListParams],
        freshPool,
      );
      freshItems = filterJdSalvageItemsBySource(
        freshPool?.items || [],
        scopeSource,
      );
    } catch {
      freshItems = prevItems.filter((it) => it.id !== payload.skuId);
      queryClient.setQueryData(
        ['jd-graphic-salvage-queue', salvageListParams],
        (old: typeof salvageQueueData) =>
          old ? { ...old, items: freshItems } : old,
      );
    }

    void Promise.all([
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-salvage-skus'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-skus'] }),
      queryClient.invalidateQueries({
        queryKey: ['jd-graphic-production-skus'],
      }),
      queryClient.invalidateQueries({ queryKey: ['jd-summary', 'graphic'] }),
    ]);

    const nextSku = pickNextSalvageSku(prevItems, freshItems, payload.skuId);
    if (nextSku) {
      if (payload.action === 'salvaged') {
        message.success(
          `回捞成功（保留 ${payload.keptCount || 1} 张可用图），已自动切换下一条`,
        );
      } else if (payload.action === 'multiview_accepted') {
        message.success('已采用多视图并返回制作池，已自动切换下一条');
      } else {
        message.success('已放弃删除该 SKU，已自动切换下一条待回捞商品');
      }
      if (String(nextSku.id) === rawId) {
        await refetch();
        setAdvancingSalvage(false);
      } else {
        navigateToSalvageSku(nextSku.id);
      }
      return;
    }

    if (payload.action === 'salvaged') {
      message.success(
        `回捞成功（保留 ${payload.keptCount || 1} 张可用图），当前待回捞商品已全部处理完毕`,
      );
    } else if (payload.action === 'multiview_accepted') {
      message.success('已采用多视图并返回制作池，当前待回捞商品已全部处理完毕');
    } else {
      message.success('已放弃删除该 SKU，当前待回捞商品已全部处理完毕');
    }
    setAdvancingSalvage(false);
    history.replace(backRoute);
  };

  if (!rawId) {
    return (
      <Result
        status="info"
        title="请从 SKU 列表选择一条商品进入详情页"
        extra={
          <Button type="primary" onClick={() => history.push(backRoute)}>
            返回列表
          </Button>
        }
      />
    );
  }

  if (isLoading && !sku) {
    return (
      <Flex
        vertical
        align="center"
        justify="center"
        gap={12}
        style={{ padding: 96 }}
      >
        <Spin size="large" />
        <Text type="secondary">正在加载商品详情...</Text>
      </Flex>
    );
  }

  if (detailError || !sku) {
    return (
      <Result
        status="warning"
        title="未找到对应的 SKU 商品记录"
        subTitle={
          detailError instanceof Error
            ? detailError.message
            : '该 SKU 可能已移除或当前账号无权查看'
        }
        extra={
          <Button type="primary" onClick={() => history.push(backRoute)}>
            返回列表
          </Button>
        }
      />
    );
  }

  const hasProducedPosts = (sku?.items?.length || 0) > 0;
  const useCleanAuditView =
    !isSalvageContext && hasProducedPosts && !manualComposeMode;

  const headerExtra =
    isSalvageContext && salvageItems.length > 0 ? (
      <Space size={4} align="center">
        {salvageItems.length > 1 && (
          <Button
            size="small"
            type="text"
            icon={<LeftOutlined />}
            disabled={
              advancingSalvage || isSwitchingSku || salvageCurrentIdx <= 0
            }
            onClick={() => {
              const target = salvageItems[salvageCurrentIdx - 1];
              if (target) navigateToSalvageSku(target.id);
            }}
          />
        )}
        <Text type="secondary" style={{ fontSize: 12.5 }}>
          {salvageCurrentIdx >= 0
            ? `待回捞 ${salvageCurrentIdx + 1} / ${salvageItems.length}`
            : `待回捞 ${salvageItems.length} 条`}
        </Text>
        {(salvageItems.length > 1 || salvageCurrentIdx < 0) && (
          <Button
            size="small"
            type="text"
            icon={<RightOutlined />}
            disabled={
              advancingSalvage ||
              isSwitchingSku ||
              (salvageCurrentIdx >= 0 &&
                salvageCurrentIdx >= salvageItems.length - 1)
            }
            onClick={() => {
              const target =
                salvageCurrentIdx >= 0
                  ? salvageItems[salvageCurrentIdx + 1]
                  : salvageItems[0];
              if (target) navigateToSalvageSku(target.id);
            }}
          />
        )}
      </Space>
    ) : hasProducedPosts && manualComposeMode ? (
      <Button
        size="small"
        icon={<LeftOutlined />}
        style={{ borderRadius: 999, fontSize: 12 }}
        onClick={() => setManualComposeMode(false)}
      >
        返回纯净审核
      </Button>
    ) : undefined;

  return (
    <JdGraphicSplitView
      auditMode={useCleanAuditView}
      editableCopy={useCleanAuditView}
      auditLeftBottomExtra={
        useCleanAuditView ? (
          <Button
            icon={<SlidersOutlined />}
            style={{
              flex: 1,
              height: 34,
              borderRadius: 8,
              fontSize: 12.5,
              fontWeight: 500,
            }}
            onClick={() => setManualComposeMode(true)}
          >
            制作编排
          </Button>
        ) : undefined
      }
      sku={sku}
      editableImages={!useCleanAuditView}
      headerExtra={headerExtra}
      transitioning={advancingSalvage || isSwitchingSku}
      onSalvageResolved={handleSalvageResolved}
      onSkuChange={() => {
        void refetch();
        void queryClient.invalidateQueries({ queryKey: ['jd-graphic-skus'] });
        void queryClient.invalidateQueries({
          queryKey: ['jd-graphic-salvage-skus'],
        });
        void queryClient.invalidateQueries({
          queryKey: ['jd-graphic-salvage-queue'],
        });
        void queryClient.invalidateQueries({
          queryKey: ['jd-summary', 'graphic'],
        });
      }}
      onBack={() => history.push(backRoute)}
    />
  );
};
