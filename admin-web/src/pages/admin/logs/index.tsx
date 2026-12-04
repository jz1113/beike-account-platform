import {
  CodeOutlined,
  DeleteOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import type { ProColumns } from '@ant-design/pro-components';
import { PageContainer, ProTable } from '@ant-design/pro-components';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { history, useSearchParams } from '@umijs/max';
import {
  App,
  Button,
  Card,
  Flex,
  Input,
  Popconfirm,
  Select,
  Space,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useState } from 'react';
import { adminApi } from '@/services/manage/admin';
import { platformApi } from '@/services/manage/platform';
import type { AdminOperationLogItem } from '@/services/manage/types';

const { Text } = Typography;

const DEPT_PROJECT_MAP: Record<string, { label: string; value: string }[]> = {
  ALL: [
    { label: '全部子项目', value: 'ALL' },
    { label: '夸克引入', value: 'quark_account' },
    { label: '美团小说', value: 'meituan_novel' },
    { label: '京东图文', value: 'jd_graphic' },
    { label: '京东视频', value: 'jd_video' },
    { label: 'AI接口', value: 'ai_gateway' },
    { label: '平台接口', value: 'platform_api' },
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
  platform: [
    { label: '全部接口模块', value: 'ALL' },
    { label: 'AI接口 (调用外部)', value: 'ai_gateway' },
    { label: '平台接口 (拉取/推送)', value: 'platform_api' },
  ],
};

const CATEGORY_TAG: Record<string, { label: string; color: string }> = {
  import: { label: '录入/提报', color: 'blue' },
  audit: { label: '审核质检', color: 'green' },
  publish: { label: '交付/上架', color: 'purple' },
  rule: { label: '规则/配置', color: 'orange' },
  api_platform: { label: '平台接口', color: 'geekblue' },
  api_ai: { label: 'AI接口', color: 'magenta' },
};

const PROJECT_COLOR: Record<string, string> = {
  quark_account: 'cyan',
  meituan_novel: 'purple',
  jd_graphic: 'red',
  jd_video: 'volcano',
  ai_gateway: 'magenta',
  platform_api: 'geekblue',
};

const AdminOperationLogsPage: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [searchParams] = useSearchParams();

  const [dept, setDept] = useState<string>(searchParams.get('dept') || 'ALL');
  const [bizLine, setBizLine] = useState<string>(
    searchParams.get('bizLine') || 'ALL',
  );
  const [category, setCategory] = useState<string>(
    searchParams.get('category') || 'ALL',
  );
  const [keywordInput, setKeywordInput] = useState<string>(
    searchParams.get('keyword') || '',
  );
  const [appliedKeyword, setAppliedKeyword] = useState<string>(
    searchParams.get('keyword') || '',
  );
  const [page, setPage] = useState<number>(1);
  const [pageSize, setPageSize] = useState<number>(20);

  useEffect(() => {
    const qDept = searchParams.get('dept');
    const qBiz = searchParams.get('bizLine');
    const qCat = searchParams.get('category');
    const qKw = searchParams.get('keyword');
    if (qDept) setDept(qDept);
    if (qBiz) setBizLine(qBiz);
    if (qCat) setCategory(qCat);
    if (qKw !== null) {
      setKeywordInput(qKw);
      setAppliedKeyword(qKw);
    }
    if (qDept || qBiz || qCat || qKw !== null) {
      setPage(1);
    }
  }, [searchParams]);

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
      adminApi.listAdminOperationLogs({
        dept,
        bizLine,
        category,
        keyword: appliedKeyword || undefined,
        page,
        pageSize,
      }),
    placeholderData: keepPreviousData,
  });

  const isApiCategory =
    category === 'api' || category === 'api_platform' || category === 'api_ai';

  const handleClearApiLogs = async () => {
    await platformApi.clearLogs();
    message.success('接口调用日志已清空');
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['admin-operation-logs'] }),
      refetch(),
    ]);
  };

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
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      <Card
        variant="outlined"
        styles={{ body: { padding: '14px 18px' } }}
        style={{ marginBottom: 16, borderRadius: 12 }}
      >
        <Flex justify="space-between" align="center" wrap gap={10}>
          <Space wrap size={8}>
            <Select
              style={{ width: 155 }}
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
                { label: '平台中台 (API)', value: 'platform' },
              ]}
            />
            <Select
              style={{ width: 165 }}
              value={bizLine}
              onChange={(v) => {
                setBizLine(v);
                setPage(1);
              }}
              options={DEPT_PROJECT_MAP[dept] || DEPT_PROJECT_MAP.ALL}
            />
            <Select
              style={{ width: 185 }}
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
                { label: '规则与配置变更', value: 'rule' },
                { label: 'API调用汇总（平台+AI）', value: 'api' },
                { label: '平台接口调用（拉取/推送）', value: 'api_platform' },
                { label: 'AI接口调用（外部模型）', value: 'api_ai' },
              ]}
            />
            <Input
              style={{ width: 220 }}
              allowClear
              prefix={
                <SearchOutlined
                  style={{ color: 'var(--ant-color-text-secondary)' }}
                />
              }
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
          <Space size={10} wrap>
            <Text type="secondary" style={{ fontSize: 13 }}>
              匹配审计记录 <b>{(data?.total ?? 0).toLocaleString()}</b> 条
            </Text>
            <Button
              size="small"
              icon={<CodeOutlined />}
              onClick={() => history.push('/ai/channels?view=billing')}
            >
              查看算力账单
            </Button>
            {isApiCategory && (
              <Popconfirm
                title="确定清空所有 API 接口调用日志？"
                onConfirm={handleClearApiLogs}
              >
                <Button size="small" danger icon={<DeleteOutlined />}>
                  清空接口调用日志
                </Button>
              </Popconfirm>
            )}
          </Space>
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
