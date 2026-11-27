import type { ProColumns } from '@ant-design/pro-components';
import {
  ModalForm,
  PageContainer,
  ProFormText,
  ProTable,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history } from '@umijs/max';
import {
  Alert,
  App,
  Avatar,
  Badge,
  Button,
  Card,
  Col,
  Flex,
  Row,
  Select,
  Space,
  Statistic,
  Switch,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import { BrandLogo } from '@/components';
import { QuarkPillTrack } from '@/pages/quark/components/QuarkPillTrack';
import { novelApi } from '@/services/novel/api';
import type {
  AdminSupplierOrgItem,
  AdminSupplierUserItem,
} from '@/services/novel/types';

const { Text } = Typography;

interface BizVisualMeta {
  color: string;
  tagColor: string;
  icon: React.ReactNode;
}

const BIZ_VISUAL_MAP: Record<string, BizVisualMeta> = {
  quark_account: {
    color: '#1677ff',
    tagColor: 'blue',
    icon: <BrandLogo brand="quark" size={14} />,
  },
  meituan_novel: {
    color: '#722ed1',
    tagColor: 'gold',
    icon: <BrandLogo brand="meituan" size={14} />,
  },
  jd_graphic: {
    color: '#e1251b',
    tagColor: 'red',
    icon: <BrandLogo brand="jd" size={14} />,
  },
  jd_video: {
    color: '#fa541c',
    tagColor: 'volcano',
    icon: <BrandLogo brand="jd" size={14} />,
  },
};

function getBizMeta(bizLine: string): BizVisualMeta {
  return BIZ_VISUAL_MAP[bizLine] || BIZ_VISUAL_MAP.quark_account;
}

const AdminSuppliersPage: React.FC<{
  embedded?: boolean;
  onSelectBizManage?: (bizLine: string) => void;
}> = ({ embedded, onSelectBizManage }) => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [deptFilter, setDeptFilter] = useState<string>('ALL');
  const [bizFilter, setBizFilter] = useState<string>('ALL');
  const [orgFilter, setOrgFilter] = useState<number>(0);
  const [viewTab, setViewTab] = useState<'orgs' | 'users'>('orgs');
  const [resetPwdUser, setResetPwdUser] =
    useState<AdminSupplierUserItem | null>(null);

  const { data: overview, isLoading } = useQuery({
    queryKey: ['admin-suppliers-overview'],
    queryFn: () => novelApi.getAdminSuppliersOverview(),
  });

  const reload = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['admin-suppliers-overview'] }),
      queryClient.invalidateQueries({ queryKey: ['admin-users'] }),
    ]);
  };

  const byBiz = overview?.byBiz ?? [];
  const organizations = overview?.organizations ?? [];
  const supplierUsers = overview?.users ?? [];

  const filteredByBizCards = useMemo(() => {
    if (deptFilter === 'ALL') return byBiz;
    return byBiz.filter((b) => b.deptCode === deptFilter);
  }, [byBiz, deptFilter]);

  const filteredOrgs = useMemo(() => {
    return organizations.filter((o) => {
      if (deptFilter !== 'ALL' && o.deptCode !== deptFilter) return false;
      if (bizFilter !== 'ALL' && o.bizLine !== bizFilter) return false;
      return true;
    });
  }, [organizations, deptFilter, bizFilter]);

  const orgSelectOptions = useMemo(() => {
    return filteredOrgs.map((o) => ({
      label: `${o.bizLabel} · ${o.name}${o.active ? '' : '（已停用）'}`,
      value: o.id,
    }));
  }, [filteredOrgs]);

  const filteredUsers = useMemo(() => {
    const allowedBizSet =
      deptFilter === 'ALL'
        ? null
        : new Set(
            byBiz
              .filter((b) => b.deptCode === deptFilter)
              .map((b) => b.bizLine),
          );
    return supplierUsers.filter((u) => {
      if (allowedBizSet && !allowedBizSet.has(u.supplierBizLine)) {
        return false;
      }
      if (bizFilter !== 'ALL' && u.supplierBizLine !== bizFilter) {
        return false;
      }
      if (orgFilter > 0 && u.orgId !== orgFilter) {
        return false;
      }
      return true;
    });
  }, [supplierUsers, byBiz, deptFilter, bizFilter, orgFilter]);

  const orgColumns: ProColumns<AdminSupplierOrgItem>[] = [
    {
      title: '归属业务板块',
      dataIndex: 'bizLabel',
      width: 195,
      render: (_, record) => {
        const meta = getBizMeta(record.bizLine);
        return (
          <Tag color={meta.tagColor} icon={meta.icon}>
            {record.bizLabel}
          </Tag>
        );
      },
    },
    {
      title: '合作供应商机构',
      dataIndex: 'name',
      width: 190,
      render: (_, record) => <Text strong>{record.name}</Text>,
    },
    {
      title: '合作状态',
      dataIndex: 'active',
      width: 100,
      render: (_, record) =>
        record.active ? (
          <Tag color="success">启用中</Tag>
        ) : (
          <Tag color="default">已停用</Tag>
        ),
    },
    {
      title: '二级小组数',
      dataIndex: 'groupCount',
      width: 105,
      align: 'right',
      render: (_, record) => <Text>{record.groupCount} 组</Text>,
    },
    {
      title: '绑定子账号',
      dataIndex: 'userCount',
      width: 105,
      align: 'right',
      render: (_, record) => <Text>{record.userCount} 人</Text>,
    },
    {
      title: '累计提报 / 供稿',
      dataIndex: 'totalSubmitted',
      width: 145,
      align: 'right',
      render: (_, record) => (
        <Text strong>
          {record.totalSubmitted.toLocaleString()} {record.unitLabel}
        </Text>
      ),
    },
    {
      title: '审核通过',
      dataIndex: 'totalApproved',
      width: 120,
      align: 'right',
      render: (_, record) => (
        <Text style={{ color: '#52c41a', fontWeight: 500 }}>
          {record.totalApproved.toLocaleString()}
        </Text>
      ),
    },
    {
      title: '客户通过 / 已上架',
      dataIndex: 'totalOnline',
      width: 145,
      align: 'right',
      render: (_, record) => (
        <Text style={{ color: '#1677ff', fontWeight: 500 }}>
          {record.totalOnline.toLocaleString()}
        </Text>
      ),
    },
    {
      title: '接入时间',
      dataIndex: 'createdAt',
      width: 145,
      render: (_, record) => (
        <Text type="secondary" style={{ fontSize: 12 }}>
          {record.createdAt
            ? dayjs(record.createdAt).format('YYYY-MM-DD HH:mm')
            : '-'}
        </Text>
      ),
    },
    {
      title: '所属业务维护',
      valueType: 'option',
      width: 165,
      fixed: 'right',
      render: (_, record) => [
        <Button
          key="goto"
          type="link"
          size="small"
          onClick={() =>
            onSelectBizManage
              ? onSelectBizManage(record.bizLine)
              : history.push(`/suppliers/orgs?biz=${record.bizLine}`)
          }
        >
          进入该业务供应商管理
        </Button>,
      ],
    },
  ];

  const userColumns: ProColumns<AdminSupplierUserItem>[] = [
    {
      title: '成员信息',
      dataIndex: 'nickname',
      width: 205,
      render: (_, record) => {
        const meta = getBizMeta(record.supplierBizLine);
        return (
          <Space size={10}>
            <Avatar style={{ backgroundColor: meta.color }}>
              {record.nickname?.slice(0, 1) ||
                record.username.slice(0, 1).toUpperCase()}
            </Avatar>
            <div>
              <Text strong>{record.nickname}</Text>
              <div style={{ fontSize: 12, color: '#8c8c8c' }}>
                账号：{record.username}
              </div>
            </div>
          </Space>
        );
      },
    },
    {
      title: '严格归属业务线',
      dataIndex: 'supplierBizLabel',
      width: 200,
      render: (_, record) => {
        const meta = getBizMeta(record.supplierBizLine);
        return (
          <Tag color={meta.tagColor} icon={meta.icon}>
            {record.supplierBizLabel}
          </Tag>
        );
      },
    },
    {
      title: '所属供应商机构 / 小组',
      dataIndex: 'orgName',
      width: 210,
      render: (_, record) => (
        <Flex vertical gap={2}>
          <Text strong style={{ color: '#d46b08' }}>
            {record.orgName || `机构#${record.orgId}`}
          </Text>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {record.groupName ? `小组：${record.groupName}` : '未限定二级小组'}
          </Text>
        </Flex>
      ),
    },
    {
      title: '供应商侧角色',
      dataIndex: 'role',
      width: 225,
      render: (_, record) =>
        record.role === 'biz_lead' ? (
          <Tag color="orange">供应商机构管理员（管理本机构小组与专员）</Tag>
        ) : (
          <Tag color="gold">供应商提报专员（业务提报/授权登记）</Tag>
        ),
    },
    {
      title: '数据隔离边界',
      key: 'isolation',
      width: 210,
      render: () => (
        <Tag color="default">仅可见本业务本机构数据 · 严禁跨业务串访</Tag>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 95,
      render: (_, record) => (
        <Switch
          checked={record.status === 1}
          checkedChildren="启用"
          unCheckedChildren="停用"
          onChange={async (checked) => {
            await novelApi.updateUser(record.id, {
              ...record,
              status: checked ? 1 : 0,
            });
            message.success(checked ? '账号已启用' : '账号已停用');
            await reload();
          }}
        />
      ),
    },
    {
      title: '最近登录',
      dataIndex: 'lastLoginAt',
      width: 145,
      render: (_, record) => (
        <Text type="secondary" style={{ fontSize: 12 }}>
          {record.lastLoginAt
            ? dayjs(record.lastLoginAt).format('YYYY-MM-DD HH:mm')
            : '从未登录'}
        </Text>
      ),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 195,
      fixed: 'right',
      render: (_, record) => [
        <a key="pwd" onClick={() => setResetPwdUser(record)}>
          重置密码
        </a>,
        <a
          key="biz"
          onClick={() =>
            onSelectBizManage
              ? onSelectBizManage(record.supplierBizLine)
              : history.push(`/suppliers/orgs?biz=${record.supplierBizLine}`)
          }
        >
          所属业务维护
        </a>,
      ],
    },
  ];

  const inner = (
    <>
      <Alert
        type="info"
        showIcon
        style={{ marginBottom: 16 }}
        title="业务隔离原则：阿里·夸克引入、美团·美团小说、京东·京东图文、京东·京东视频各自的供应商机构、小组及子账号均归属对应业务独立维护，互不可见、互不混淆。"
      />

      <Card
        variant="outlined"
        style={{ marginBottom: 16, borderRadius: 12 }}
        styles={{ body: { padding: '16px 20px' } }}
      >
        <Row gutter={[16, 12]}>
          <Col xs={12} sm={8} lg={4}>
            <Statistic
              title="在册供应商机构"
              value={overview?.totalOrgs ?? 0}
              suffix={`(${overview?.activeOrgs ?? 0} 启用)`}
            />
          </Col>
          <Col xs={12} sm={8} lg={4}>
            <Statistic
              title="二级作业小组"
              value={overview?.totalGroups ?? 0}
              suffix="组"
            />
          </Col>
          <Col xs={12} sm={8} lg={4}>
            <Statistic
              title="供应商子账号"
              value={overview?.totalUsers ?? 0}
              suffix="人"
            />
          </Col>
          <Col xs={12} sm={8} lg={4}>
            <Statistic
              title="累计提报 / 供稿总量"
              value={overview?.totalSubmitted ?? 0}
            />
          </Col>
          <Col xs={12} sm={8} lg={4}>
            <Statistic
              title="累计审核通过"
              value={overview?.totalApproved ?? 0}
              styles={{ content: { color: '#52c41a' } }}
            />
          </Col>
          <Col xs={12} sm={8} lg={4}>
            <Statistic
              title="客户通过 / 已上架"
              value={overview?.totalOnline ?? 0}
              styles={{ content: { color: '#1677ff' } }}
            />
          </Col>
        </Row>
      </Card>

      <Row gutter={[12, 12]} style={{ marginBottom: 16 }}>
        {filteredByBizCards.map((item) => {
          const meta = getBizMeta(item.bizLine);
          const selected = bizFilter === item.bizLine;
          return (
            <Col xs={24} sm={12} xl={6} key={item.bizLine}>
              <Card
                hoverable
                size="small"
                variant="outlined"
                onClick={() => {
                  setBizFilter((prev) =>
                    prev === item.bizLine ? 'ALL' : item.bizLine,
                  );
                  setOrgFilter(0);
                }}
                style={{
                  height: '100%',
                  borderRadius: 12,
                  borderColor: selected ? meta.color : undefined,
                  boxShadow: selected ? `0 0 0 2px ${meta.color}22` : undefined,
                }}
              >
                <Flex
                  justify="space-between"
                  align="center"
                  style={{ marginBottom: 10 }}
                >
                  <Space size={8}>
                    <span
                      style={{
                        width: 28,
                        height: 28,
                        borderRadius: 7,
                        background: `${meta.color}18`,
                        color: meta.color,
                        display: 'inline-flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                      }}
                    >
                      {meta.icon}
                    </span>
                    <Text strong style={{ fontSize: 13.5 }}>
                      {item.bizLabel}
                    </Text>
                  </Space>
                  <Badge
                    count={`${item.orgCount}家`}
                    showZero
                    style={{ backgroundColor: meta.color }}
                  />
                </Flex>

                <Row gutter={[8, 6]} style={{ marginBottom: 10 }}>
                  <Col span={8}>
                    <Text type="secondary" style={{ fontSize: 11 }}>
                      小组 / 成员
                    </Text>
                    <div style={{ fontWeight: 600, fontSize: 13 }}>
                      {item.groupCount}组 / {item.userCount}人
                    </div>
                  </Col>
                  <Col span={8}>
                    <Text type="secondary" style={{ fontSize: 11 }}>
                      累计提报
                    </Text>
                    <div style={{ fontWeight: 600, fontSize: 13 }}>
                      {item.totalSubmitted.toLocaleString()} {item.unitLabel}
                    </div>
                  </Col>
                  <Col span={8}>
                    <Text type="secondary" style={{ fontSize: 11 }}>
                      通过 / 上架
                    </Text>
                    <div
                      style={{
                        fontWeight: 600,
                        fontSize: 13,
                        color: '#1677ff',
                      }}
                    >
                      {item.totalOnline.toLocaleString()}
                    </div>
                  </Col>
                </Row>

                <Flex justify="space-between" align="center">
                  <Text type="secondary" style={{ fontSize: 11 }}>
                    启用中：{item.activeOrgCount}/{item.orgCount}
                  </Text>
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    onClick={(e) => {
                      e.stopPropagation();
                      if (onSelectBizManage) {
                        onSelectBizManage(item.bizLine);
                      } else {
                        history.push(`/suppliers/orgs?biz=${item.bizLine}`);
                      }
                    }}
                  >
                    管理该业务供应商 →
                  </Button>
                </Flex>
              </Card>
            </Col>
          );
        })}
      </Row>

      <Card
        variant="outlined"
        styles={{ body: { padding: '12px 18px' } }}
        style={{ marginBottom: 16, borderRadius: 12 }}
      >
        <Flex justify="space-between" align="center" wrap gap={12}>
          <QuarkPillTrack<'orgs' | 'users'>
            value={viewTab}
            items={[
              {
                key: 'orgs',
                label: '合作供应商机构统计表',
                count: filteredOrgs.length,
              },
              {
                key: 'users',
                label: '各业务供应商账号明细',
                count: filteredUsers.length,
              },
            ]}
            onChange={(next) => setViewTab(next)}
          />
          <Space wrap size={8}>
            <Select
              style={{ width: 160 }}
              value={deptFilter}
              onChange={(val) => {
                setDeptFilter(val);
                setBizFilter('ALL');
                setOrgFilter(0);
              }}
              options={[
                { label: '全部大厂部门', value: 'ALL' },
                { label: '阿里业务部', value: 'ali' },
                { label: '美团业务部', value: 'meituan' },
                { label: '京东业务部', value: 'jd' },
              ]}
            />
            <Select
              style={{ width: 200 }}
              value={bizFilter}
              onChange={(val) => {
                setBizFilter(val);
                setOrgFilter(0);
              }}
              options={[
                { label: '全部子项目供应商', value: 'ALL' },
                ...filteredByBizCards.map((b) => ({
                  label: b.bizLabel,
                  value: b.bizLine,
                })),
              ]}
            />
            {viewTab === 'users' && (
              <Select
                style={{ width: 240 }}
                value={orgFilter}
                onChange={setOrgFilter}
                options={[
                  { label: '全部合作供应商机构', value: 0 },
                  ...orgSelectOptions,
                ]}
              />
            )}
          </Space>
        </Flex>
      </Card>

      {viewTab === 'orgs' ? (
        <ProTable<AdminSupplierOrgItem>
          rowKey="id"
          loading={isLoading}
          columns={orgColumns}
          dataSource={filteredOrgs}
          search={false}
          scroll={{ x: 1320 }}
          pagination={{ pageSize: 12 }}
          headerTitle={`合作供应商机构统计总表（${filteredOrgs.length}）`}
          options={{ reload: () => void reload(), density: true }}
        />
      ) : (
        <ProTable<AdminSupplierUserItem>
          rowKey="id"
          loading={isLoading}
          columns={userColumns}
          dataSource={filteredUsers}
          search={false}
          scroll={{ x: 1380 }}
          pagination={{ pageSize: 12 }}
          headerTitle={`各业务在册供应商账号明细（${filteredUsers.length}）`}
          options={{ reload: () => void reload(), density: true }}
        />
      )}

      <ModalForm<{ newPassword: string }>
        key={resetPwdUser ? `sup-pwd-${resetPwdUser.id}` : 'sup-pwd-closed'}
        title={`重置「${resetPwdUser?.nickname ?? ''}」的登录密码`}
        open={Boolean(resetPwdUser)}
        onOpenChange={(open) => !open && setResetPwdUser(null)}
        width={420}
        modalProps={{ destroyOnHidden: true }}
        onFinish={async (values) => {
          if (!resetPwdUser) return false;
          await novelApi.resetUserPassword(resetPwdUser.id, values.newPassword);
          message.success('供应商账号密码已重置');
          setResetPwdUser(null);
          return true;
        }}
      >
        <ProFormText.Password
          name="newPassword"
          label="新登录密码（至少 6 位）"
          rules={[
            { required: true, message: '请输入新密码' },
            { min: 6, message: '密码长度至少 6 位' },
          ]}
        />
      </ModalForm>
    </>
  );

  if (embedded) return inner;
  return (
    <PageContainer
      header={{
        title: '全平台供应商统计',
        subTitle:
          '各业务线拥有并独立管理自己的供应商，严禁跨业务混用；超级管理员在此统筹查看全平台合作供应商规模与产出统计',
        extra: [
          <Button
            key="internal-users"
            onClick={() => history.push('/admin/users')}
          >
            前往内部部门与账号
          </Button>,
        ],
      }}
    >
      {inner}
    </PageContainer>
  );
};

export default AdminSuppliersPage;
