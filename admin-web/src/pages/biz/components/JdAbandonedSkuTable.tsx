import { Table, Tag, Typography } from 'antd';
import dayjs from 'dayjs';
import React from 'react';
import type { JdSkuAbandonedItem } from '@/services/manage/types';

const { Text } = Typography;

interface JdAbandonedSkuTableProps {
  items: JdSkuAbandonedItem[];
  loading?: boolean;
}

/** 工作台京东图文「满10次采集失败已自动放弃」商品明细表 */
export const JdAbandonedSkuTable: React.FC<JdAbandonedSkuTableProps> = ({
  items,
  loading,
}) => {
  return (
    <Table<JdSkuAbandonedItem>
      rowKey="id"
      size="small"
      bordered
      loading={loading}
      dataSource={items}
      pagination={{ pageSize: 10, showSizeChanger: false }}
      locale={{ emptyText: '暂无因累计采集满 10 次失败而被放弃的商品' }}
      columns={[
        {
          title: 'SKU / 商品名称',
          dataIndex: 'skuName',
          minWidth: 220,
          render: (name: string, r) => (
            <div style={{ minWidth: 0 }}>
              <Text
                strong
                ellipsis={{ tooltip: name || r.skuId }}
                style={{ display: 'block', maxWidth: 300 }}
              >
                {name || '未命名商品'}
              </Text>
              <Text type="secondary" style={{ fontSize: 11.5 }}>
                SKU: {r.skuId}
              </Text>
            </div>
          ),
        },
        {
          title: '所属类目',
          dataIndex: 'catL3',
          width: 150,
          render: (catL3: string, r) => (
            <Text style={{ fontSize: 12.5 }}>
              {[r.catL1, catL3].filter(Boolean).join(' / ') || '-'}
            </Text>
          ),
        },
        {
          title: '归属日期 / 来源表',
          dataIndex: 'assignDate',
          width: 150,
          render: (d: string, r) => (
            <div>
              <Text strong style={{ fontSize: 12.5 }}>
                {d || '未指定日期'}
              </Text>
              {r.sourceSheet && (
                <Text
                  type="secondary"
                  ellipsis={{ tooltip: r.sourceSheet }}
                  style={{ display: 'block', fontSize: 11.5, maxWidth: 140 }}
                >
                  {r.sourceSheet}
                </Text>
              )}
            </div>
          ),
        },
        {
          title: '累计次数',
          dataIndex: 'collectAttempts',
          width: 125,
          align: 'center',
          render: (cnt: number) => (
            <Tag color="error" style={{ margin: 0 }}>
              满 {cnt || 10} 次 · 已放弃
            </Tag>
          ),
        },
        {
          title: '最后失败原因',
          dataIndex: 'collectError',
          minWidth: 220,
          render: (err: string) => (
            <Text
              type="secondary"
              ellipsis={{ tooltip: err || '商品未返回有效查询结果' }}
              style={{ display: 'block', maxWidth: 320, fontSize: 12 }}
            >
              {err || '商品未返回有效查询结果'}
            </Text>
          ),
        },
        {
          title: '放弃时间',
          dataIndex: 'updatedAt',
          width: 140,
          render: (ts: number) => (
            <Text type="secondary" style={{ fontSize: 12 }}>
              {ts > 0 ? dayjs(ts).format('YYYY-MM-DD HH:mm') : '-'}
            </Text>
          ),
        },
      ]}
    />
  );
};
