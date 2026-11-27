import { SearchOutlined } from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useAccess } from '@umijs/max';
import {
  Button,
  Card,
  Empty,
  Flex,
  Input,
  Select,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useState } from 'react';
import { novelApi } from '@/services/novel/api';
import type {
  BizOperationLog,
  GovernanceBizLine,
} from '@/services/novel/types';

const { Text } = Typography;

const ACTION_OPTIONS: Record<GovernanceBizLine, string[]> = {
  meituan_novel: [
    '新建书籍',
    '更新书籍',
    '保存章节',
    '批量拆章导入',
    '审核书籍',
    '上架美团',
    '下架书籍',
    '删除书籍',
    '新增合作供应商',
    '更新业务规则',
  ],
  jd_graphic: [
    '提交内容',
    '编辑内容',
    'Excel 批量导入',
    '质检审核',
    '批量质检',
    '标记外投上线',
    '取消外投上线',
    '删除内容',
    '新增合作供应商',
    '更新业务规则',
  ],
  jd_video: [
    '提交内容',
    '编辑内容',
    'Excel 批量导入',
    '质检审核',
    '批量质检',
    '标记外投上线',
    '取消外投上线',
    '删除内容',
    '新增合作供应商',
    '更新业务规则',
  ],
};

export const BizLogsView: React.FC<{ bizLine: GovernanceBizLine }> = ({
  bizLine,
}) => {
  const access = useAccess();
  const queryClient = useQueryClient();

  const [orgFilter, setOrgFilter] = useState<number>(0);
  const [actionType, setActionType] = useState<string>('');
  const [keyword, setKeyword] = useState<string>('');
  const [appliedQ, setAppliedQ] = useState<string>('');
  const [page, setPage] = useState<number>(1);
  const [pageSize, setPageSize] = useState<number>(20);

  const { data: suppliers = [] } = useQuery({
    queryKey: ['biz-suppliers', bizLine],
    queryFn: () => novelApi.listBizSuppliers(bizLine),
  });

  const { data: logsPage, isLoading } = useQuery({
    queryKey: [
      'biz-logs',
      bizLine,
      orgFilter,
      actionType,
      appliedQ,
      page,
      pageSize,
    ],
    queryFn: () =>
      novelApi.listBizLogs(bizLine, {
        orgId: !access.isSupplier && orgFilter > 0 ? orgFilter : undefined,
        actionType: actionType || undefined,
        keyword: appliedQ || undefined,
        page,
        pageSize,
      }),
  });

  return (
    <PageContainer
      header={{
        title:
          bizLine === 'meituan_novel' ? '作业与审核日志' : '作业与质检日志',
        subTitle:
          '记录本业务内日常上传、批量导入、审核结论、上线与规则变更流水',
      }}
    >
      <Card variant="outlined" style={{ borderRadius: 12 }}>
        <Flex
          justify="space-between"
          align="center"
          wrap
          gap={10}
          style={{ marginBottom: 14 }}
        >
          <Space wrap size={8}>
            {!access.isSupplier && (
              <Select
                style={{ width: 170 }}
                value={orgFilter}
                onChange={(v) => {
                  setOrgFilter(v);
                  setPage(1);
                }}
                options={[
                  { label: '全部合作机构', value: 0 },
                  ...suppliers.map((s) => ({ label: s.name, value: s.id })),
                ]}
              />
            )}
            <Select
              style={{ width: 150 }}
              value={actionType}
              onChange={(v) => {
                setActionType(v);
                setPage(1);
              }}
              options={[
                { label: '全部动作类型', value: '' },
                ...ACTION_OPTIONS[bizLine].map((a) => ({ label: a, value: a })),
              ]}
            />
            <Input
              style={{ width: 220 }}
              allowClear
              prefix={<SearchOutlined style={{ color: '#94a3b8' }} />}
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              onPressEnter={() => {
                setAppliedQ(keyword.trim());
                setPage(1);
              }}
            />
            <Button
              type="primary"
              onClick={() => {
                setAppliedQ(keyword.trim());
                setPage(1);
              }}
            >
              查询
            </Button>
          </Space>

          <Space>
            <Text type="secondary" style={{ fontSize: 13 }}>
              共 <b>{(logsPage?.total ?? 0).toLocaleString()}</b> 条记录
            </Text>
            <Button
              onClick={() =>
                void queryClient.invalidateQueries({
                  queryKey: ['biz-logs', bizLine],
                })
              }
            >
              刷新
            </Button>
          </Space>
        </Flex>

        <Table<BizOperationLog>
          rowKey="id"
          size="middle"
          loading={isLoading}
          dataSource={logsPage?.items || []}
          pagination={{
            current: page,
            pageSize,
            total: logsPage?.total ?? 0,
            showSizeChanger: true,
            showQuickJumper: true,
            showTotal: (t) => `共 ${t.toLocaleString()} 条作业记录`,
            onChange: (p, ps) => {
              setPage(p);
              setPageSize(ps);
            },
          }}
          locale={{
            emptyText: (
              <Empty description="暂无作业与审核日志（提交、审核或上架操作后自动记录）" />
            ),
          }}
          columns={[
            {
              title: '动作类型',
              dataIndex: 'actionType',
              width: 135,
              render: (v: string) => {
                const color =
                  v.includes('审核') || v.includes('质检')
                    ? 'purple'
                    : v.includes('上架') || v.includes('上线')
                      ? 'green'
                      : v.includes('删除') || v.includes('下架')
                        ? 'red'
                        : 'blue';
                return <Tag color={color}>{v}</Tag>;
              },
            },
            {
              title: '关联对象 / 标题',
              dataIndex: 'targetTitle',
              width: 240,
              ellipsis: true,
              render: (v: string) => <Text strong>{v || '-'}</Text>,
            },
            {
              title: '详细说明',
              dataIndex: 'detail',
              ellipsis: true,
              render: (v: string) => v || '—',
            },
            ...(!access.isSupplier
              ? [
                  {
                    title: '归属来源',
                    width: 140,
                    render: (_: unknown, r: BizOperationLog) =>
                      r.orgName ? (
                        <Tag color="orange">{r.orgName}</Tag>
                      ) : (
                        <Text type="secondary">内部自营</Text>
                      ),
                  },
                ]
              : []),
            {
              title: '操作人',
              dataIndex: 'actorName',
              width: 110,
            },
            {
              title: '操作时间',
              width: 170,
              render: (_, r) =>
                dayjs(r.createdAt).format('YYYY-MM-DD HH:mm:ss'),
            },
          ]}
        />
      </Card>
    </PageContainer>
  );
};
