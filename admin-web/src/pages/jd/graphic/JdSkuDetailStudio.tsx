import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { history, useSearchParams } from '@umijs/max';
import { Button, Flex, Result, Spin, Typography } from 'antd';
import React from 'react';
import { jdApi } from '@/services/manage/jd';
import type { JdSkuPoolItem } from '@/services/manage/types';
import { JdGraphicSplitView } from './JdGraphicSplitView';

const { Text } = Typography;

/**
 * 京东图文「采集后查看」纯净左右分栏页面。
 */
export const JdSkuDetailStudio: React.FC = () => {
  const [searchParams] = useSearchParams();

  const rawId = searchParams.get('id') || searchParams.get('skuId') || '';
  const scopeAssignDate = searchParams.get('assignDate') || '';
  const scopeNodeKey = searchParams.get('nodeKey') || '';

  const {
    data: detailData,
    isLoading,
    error: detailError,
  } = useQuery({
    queryKey: ['jd-graphic-sku-detail', rawId, scopeAssignDate, scopeNodeKey],
    queryFn: () =>
      jdApi.getJdSkuDetail(rawId, {
        assignDate: scopeAssignDate || undefined,
        nodeKey: scopeNodeKey || undefined,
      }),
    enabled: Boolean(rawId),
    placeholderData: keepPreviousData,
  });

  const sku: JdSkuPoolItem | null = detailData?.item || null;

  if (!rawId) {
    return (
      <Result
        status="info"
        title="请从 SKU 列表选择一条商品进入详情页"
        extra={
          <Button type="primary" onClick={() => history.push('/jd/graphic')}>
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
          <Button type="primary" onClick={() => history.push('/jd/graphic')}>
            返回列表
          </Button>
        }
      />
    );
  }

  return <JdGraphicSplitView sku={sku} />;
};
