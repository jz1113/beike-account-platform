import { FileTextOutlined, SearchOutlined } from '@ant-design/icons';
import type { ProColumns } from '@ant-design/pro-components';
import { PageContainer, ProTable } from '@ant-design/pro-components';
import { useQuery } from '@tanstack/react-query';
import {
  Button,
  Card,
  Flex,
  Input,
  Select,
  Space,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useState } from 'react';
import { novelApi } from '@/services/novel/api';
import type { AdminOperationLogItem } from '@/services/novel/types';

const { Text } = Typography;

const DEPT_PROJECT_MAP: Record<string, { label: string; value: string }[]> = {
  ALL: [
    { label: '全部子项目', value: 'ALL' },
    { label: '夸克引入', value: 'quark_account' },
    { label: '美团小说', value: 'meituan_novel' },
    { label: '京东图文', value: 'jd_graphic' },
    { label: '京东视频', value: 'jd_video' },
  ],
  ali: [
    { label: '全部阿里子项目', value: 'ALL' },
    { label: '夸克引入', value: 'quark_account' },
  ],
  meituan: [
    { label: '全部美团子项目', value: 'ALL' },
    { label: '美团小说', value: 'meituan_novel' },
  ],
  jd: [
    { label: '全部京东子项目', value: 'ALL' },
    { label: '京东图文', value: 'jd_graphic' },
    { label: '京东视频', value: 'jd_video' },
  ],
};

const CATEGORY_TAG: Record<string, { label: string; color: string }> = {
  import: { label: '录入/提报', color: 'blue' },
  audit: { label: '审核质检', color: 'green' },
  publish: { label: '交付/上架', color: 'purple' },
  rule: { label: '规则/供应商', color: 'orange' },
};

const PROJECT_COLOR: Record<string, string> = {
  quark_account: 'cyan',
  meituan_novel: 'purple',
  jd_graphic: 'red',
  jd_video: 'volcano',
};

const AdminOperationLogsPage: React.FC = () => {
  const [dept, setDept] = useState<string>('ALL');
  const [bizLine, setBizLine] = useState<string>('ALL');
  const [category, setCategory] = useState<string>('ALL');
  const [keywordInput, setKeywordInput] = useState<string>('');
  const [appliedKeyword, setAppliedKeyword] = useState<string>('');
  const [page, setPage] = useState<number>(1);
  const [pageSize, setPageSize] = useState<number>(20);

  const { data, isLoading, refetch } = useQuery({
    queryKey: [
      'admin-operation-logs',
      dept,
      bizLine,
      category,
      appliedKeyword,
      page,
      pageSize,
    ],
    queryFn: () =>
      novelApi.listAdminOperationLogs({
        dept,
        bizLine,
        category,
        keyword: appliedKeyword || undefined,
        page,
        pageSize,
      }),
  });

  const columns: ProColumns<AdminOperationLogItem>[] = [
    {
      title: '操作时间',
      dataIndex: 'createdAt',
      width: 155,
      render: (_, r) => (
        <Text type="secondary" style={{ fontSize: 12 }}>
          {r.createdAt ? dayjs(r.createdAt).format('YYYY-MM-DD HH:mm:ss') : '-'}
        </Text>
      ),
    },
    {
      title: '所属部门与子项目',
      dataIndex: 'projectLabel',
      width: 210,
      render: (_, r) => (
        <Space size={4}>
          <Tag>{r.deptLabel}</Tag>
          <Tag color={PROJECT_COLOR[r.bizLine] || 'default'}>
            {r.projectLabel}
          </Tag>
        </Space>
      ),
    },
    {
      title: '动作类别',
      dataIndex: 'actionLabel',
      width: 145,
      render: (_, r) => {
        const meta = CATEGORY_TAG[r.category] || {
          label: r.actionLabel,
          color: 'default',
        };
        return <Tag color={meta.color}>{r.actionLabel || meta.label}</Tag>;
      },
    },
    {
      title: '所属机构 / 团队',
      dataIndex: 'orgName',
      width: 135,
      ellipsis: true,
    },
    {
      title: '操作人',
      dataIndex: 'actorName',
      width: 115,
      ellipsis: true,
    },
    {
      title: '操作对象',
      dataIndex: 'targetTitle',
      width: 240,
      ellipsis: true,
    },
    {
      title: '详细说明',
      dataIndex: 'detail',
      ellipsis: true,
    },
  ];

  return (
    <PageContainer
      header={{
        title: (
          <span>
            <FileTextOutlined style={{ marginRight: 8 }} />
            全平台操作日志
          </span>
        ),
        subTitle:
          '统一收口全平台各业务子项目的提报导入、审核质检、交付上架与规则变更审计流水（业务菜单已保持纯净）',
      }}
    >
      <Card
        variant="outlined"
        styles={{ body: { padding: '14px 18px' } }}
        style={{ marginBottom: 16, borderRadius: 12 }}
      >
        <Flex justify="space-between" align="center" wrap gap={10}>
          <Space wrap size={8}>
            <Select
              style={{ width: 145 }}
              value={dept}
              onChange={(v) => {
                setDept(v);
                setBizLine('ALL');
                setPage(1);
              }}
              options={[
                { label: '全部大厂部门', value: 'ALL' },
                { label: '阿里业务部', value: 'ali' },
                { label: '美团业务部', value: 'meituan' },
                { label: '京东业务部', value: 'jd' },
              ]}
            />
            <Select
              style={{ width: 155 }}
              value={bizLine}
              onChange={(v) => {
                setBizLine(v);
                setPage(1);
              }}
              options={DEPT_PROJECT_MAP[dept] || DEPT_PROJECT_MAP.ALL}
            />
            <Select
              style={{ width: 145 }}
              value={category}
              onChange={(v) => {
                setCategory(v);
                setPage(1);
              }}
              options={[
                { label: '全部日志类别', value: 'ALL' },
                { label: '录入与提报导入', value: 'import' },
                { label: '审核与质检', value: 'audit' },
                { label: '交付与上架发布', value: 'publish' },
                { label: '规则与供应商变更', value: 'rule' },
              ]}
            />
            <Input
              style={{ width: 220 }}
              allowClear
              prefix={<SearchOutlined style={{ color: '#94a3b8' }} />}
              value={keywordInput}
              onChange={(e) => setKeywordInput(e.target.value)}
              onPressEnter={() => {
                setAppliedKeyword(keywordInput.trim());
                setPage(1);
              }}
            />
            <Button
              type="primary"
              onClick={() => {
                setAppliedKeyword(keywordInput.trim());
                setPage(1);
              }}
            >
              筛选日志
            </Button>
            {(dept !== 'ALL' ||
              bizLine !== 'ALL' ||
              category !== 'ALL' ||
              appliedKeyword) && (
              <Button
                onClick={() => {
                  setDept('ALL');
                  setBizLine('ALL');
                  setCategory('ALL');
                  setKeywordInput('');
                  setAppliedKeyword('');
                  setPage(1);
                }}
              >
                重置
              </Button>
            )}
          </Space>
          <Text type="secondary" style={{ fontSize: 13 }}>
            匹配审计记录 <b>{(data?.total ?? 0).toLocaleString()}</b> 条
          </Text>
        </Flex>
      </Card>

      <ProTable<AdminOperationLogItem>
        rowKey="id"
        loading={isLoading}
        columns={columns}
        dataSource={data?.items || []}
        search={false}
        scroll={{ x: 1200 }}
        options={{ reload: () => void refetch(), density: true }}
        pagination={{
          current: page,
          pageSize,
          total: data?.total ?? 0,
          showSizeChanger: true,
          onChange: (p, ps) => {
            setPage(p);
            setPageSize(ps);
          },
        }}
      />
    </PageContainer>
  );
};

export default AdminOperationLogsPage;
