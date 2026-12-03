import { KeyOutlined, PlusOutlined, SearchOutlined } from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useModel } from '@umijs/max';
import {
  App,
  Button,
  Card,
  Empty,
  Flex,
  Input,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import {
  BIZ_SCOPE_META,
  BIZ_SCOPE_ORDER,
  BizProjectTag,
  type ConcreteGovernanceBiz,
  getBizScopeMeta,
  normalizeProjectList,
  SUPPLIER_DEPT_META,
  SUPPLIER_DEPT_ORDER,
  type SupplierDeptKey,
} from '@/pages/governance/components/GovernanceScopeBar';
import { adminApi } from '@/services/manage/admin';
import type { UserProfile, UserRole } from '@/services/manage/types';
import { isExternalSupplier } from '@/utils/supplier';
import { InternalUserModals, type InternalUserRow } from './InternalUserModals';

const { Text } = Typography;

const INTERNAL_DEPT_LABEL: Record<SupplierDeptKey, string> = {
  ali: '阿里业务部',
  meituan: '美团业务部',
  jd: '京东业务部',
};

const ROLE_TAG_MAP: Record<UserRole, { label: string; color: string }> = {
  admin: { label: '超级管理员', color: 'blue' },
  biz_lead: { label: '业务主管', color: 'purple' },
  biz_auditor: { label: '审核运营', color: 'cyan' },
  biz_uploader: { label: '上传运营', color: 'green' },
};

function resolveInternalRow(u: UserProfile): InternalUserRow {
  const isPlatformAdmin = u.role === 'admin' || u.deptCode === 'platform';
  if (isPlatformAdmin) {
    return {
      ...u,
      isPlatformAdmin: true,
      resolvedProjects: BIZ_SCOPE_ORDER,
      resolvedDepts: [],
    };
  }

  let rawScopeStr = u.projectScopes;
  if (rawScopeStr === '*') {
    if (
      u.deptCode === 'ali' ||
      u.deptCode === 'meituan' ||
      u.deptCode === 'jd'
    ) {
      rawScopeStr = SUPPLIER_DEPT_META[u.deptCode].projects.join(',');
    } else {
      rawScopeStr = '';
    }
  }

  const resolvedProjects = normalizeProjectList(
    u.allowedProjects,
    rawScopeStr,
    u.bizLine,
  );
  const resolvedDepts = SUPPLIER_DEPT_ORDER.filter((dk) =>
    resolvedProjects.some((p) => BIZ_SCOPE_META[p].deptKey === dk),
  );

  return {
    ...u,
    isPlatformAdmin: false,
    resolvedProjects,
    resolvedDepts,
  };
}

const UsersPage: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const { initialState } = useModel('@@initialState');
  const currentUserId = Number(initialState?.currentUser?.userid || 0);

  const { data: users = [], isLoading } = useQuery({
    queryKey: ['admin-users'],
    queryFn: () => adminApi.listUsers(),
  });

  const [deptFilter, setDeptFilter] = useState<
    'all' | 'platform' | SupplierDeptKey
  >('all');
  const [projFilter, setProjFilter] = useState<'all' | ConcreteGovernanceBiz>(
    'all',
  );
  const [roleFilter, setRoleFilter] = useState<'ALL' | UserRole>('ALL');
  const [statusFilter, setStatusFilter] = useState<
    'ALL' | 'ACTIVE' | 'INACTIVE'
  >('ALL');
  const [keyword, setKeyword] = useState('');

  const [modalOpen, setModalOpen] = useState(false);
  const [editingUser, setEditingUser] = useState<InternalUserRow | null>(null);
  const [resetPwdUser, setResetPwdUser] = useState<InternalUserRow | null>(
    null,
  );

  const reload = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['admin-users'] }),
      queryClient.invalidateQueries({ queryKey: ['auth-me'] }),
    ]);
  };

  const internalRows = useMemo(
    () =>
      users
        .filter((u) => !isExternalSupplier(u))
        .map((u) => resolveInternalRow(u)),
    [users],
  );

  const supplierCount = useMemo(
    () => users.filter((u) => isExternalSupplier(u)).length,
    [users],
  );

  const availableProjectOptions = useMemo(() => {
    const base: ConcreteGovernanceBiz[] =
      deptFilter === 'ali' || deptFilter === 'meituan' || deptFilter === 'jd'
        ? SUPPLIER_DEPT_META[deptFilter].projects
        : BIZ_SCOPE_ORDER;
    return base.map((pk) => {
      const pm = BIZ_SCOPE_META[pk];
      return {
        value: pk,
        label: (
          <Space size={6} align="center">
            {pm.icon}
            <span>{pm.shortLabel}</span>
          </Space>
        ),
      };
    });
  }, [deptFilter]);

  const filteredUsers = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return internalRows.filter((r) => {
      if (deptFilter === 'platform') {
        if (!r.isPlatformAdmin) return false;
      } else if (deptFilter !== 'all') {
        if (r.isPlatformAdmin || !r.resolvedDepts.includes(deptFilter)) {
          return false;
        }
      }

      if (projFilter !== 'all') {
        if (r.isPlatformAdmin || !r.resolvedProjects.includes(projFilter)) {
          return false;
        }
      }

      if (roleFilter !== 'ALL' && r.role !== roleFilter) return false;
      if (statusFilter === 'ACTIVE' && r.status !== 1) return false;
      if (statusFilter === 'INACTIVE' && r.status === 1) return false;

      if (q) {
        const deptText = r.isPlatformAdmin
          ? '平台管理部'
          : r.resolvedDepts.map((dk) => INTERNAL_DEPT_LABEL[dk]).join(' ');
        const projText = r.resolvedProjects
          .map((pk) => getBizScopeMeta(pk).label)
          .join(' ');
        const searchHaystack =
          `${r.nickname || ''} ${r.username || ''} ${r.phone || ''} ${deptText} ${projText}`.toLowerCase();
        if (!searchHaystack.includes(q)) return false;
      }
      return true;
    });
  }, [internalRows, deptFilter, projFilter, roleFilter, statusFilter, keyword]);

  const defaultScope: 'platform' | 'biz' =
    deptFilter === 'platform' ? 'platform' : 'biz';

  const defaultProjectsForNew = useMemo<ConcreteGovernanceBiz[]>(() => {
    if (projFilter !== 'all') return [projFilter];
    if (
      deptFilter === 'ali' ||
      deptFilter === 'meituan' ||
      deptFilter === 'jd'
    ) {
      return SUPPLIER_DEPT_META[deptFilter].projects;
    }
    return ['quark_account'];
  }, [deptFilter, projFilter]);

  const columns: ColumnsType<InternalUserRow> = [
    {
      title: '成员姓名 / 登录账号',
      width: 165,
      render: (_, r) => (
        <Flex vertical gap={2}>
          <Space size={6} align="center">
            <Text strong style={{ fontSize: 13.5 }}>
              {r.nickname || r.username}
            </Text>
            {r.id === currentUserId && (
              <Tag color="processing" style={{ margin: 0 }}>
                当前
              </Tag>
            )}
          </Space>
          <Text type="secondary" style={{ fontSize: 12 }}>
            登录号：{r.username}
          </Text>
        </Flex>
      ),
    },
    {
      title: '所属部门',
      width: 145,
      align: 'center',
      render: (_, r) => {
        if (r.isPlatformAdmin) {
          return (
            <Tag
              color="blue"
              style={{ margin: 0, cursor: 'pointer' }}
              onClick={() => {
                setDeptFilter('platform');
                setProjFilter('all');
              }}
            >
              平台管理部
            </Tag>
          );
        }
        return (
          <Flex justify="center" wrap gap={4}>
            {r.resolvedDepts.map((dk) => {
              const meta = SUPPLIER_DEPT_META[dk];
              return (
                <Tag
                  key={dk}
                  color={meta.tagColor}
                  onClick={() => {
                    setDeptFilter(dk);
                    setProjFilter('all');
                  }}
                  style={{
                    margin: 0,
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 5,
                    cursor: 'pointer',
                  }}
                >
                  {meta.icon}
                  <span>{INTERNAL_DEPT_LABEL[dk]}</span>
                </Tag>
              );
            })}
          </Flex>
        );
      },
    },
    {
      title: '授权业务 / 子项目',
      width: 205,
      align: 'center',
      render: (_, r) => {
        if (r.isPlatformAdmin) {
          return (
            <Tag color="blue" style={{ margin: 0 }}>
              全平台全部项目
            </Tag>
          );
        }
        return (
          <Flex justify="center" wrap gap={6}>
            {r.resolvedProjects.map((pk) => (
              <BizProjectTag
                key={pk}
                bizLine={pk}
                onClick={() => {
                  setDeptFilter(BIZ_SCOPE_META[pk].deptKey);
                  setProjFilter(pk);
                }}
              />
            ))}
          </Flex>
        );
      },
    },
    {
      title: '岗位角色',
      width: 105,
      align: 'center',
      render: (_, r) => {
        const rm = ROLE_TAG_MAP[r.role] || ROLE_TAG_MAP.biz_uploader;
        return (
          <Tag color={rm.color} style={{ margin: 0 }}>
            {rm.label}
          </Tag>
        );
      },
    },
    {
      title: '手机号',
      width: 120,
      align: 'center',
      render: (_, r) =>
        r.phone ? (
          <Text style={{ fontSize: 13, fontVariantNumeric: 'tabular-nums' }}>
            {r.phone}
          </Text>
        ) : (
          <Text type="secondary">-</Text>
        ),
    },
    {
      title: '云图 / AI 配额',
      width: 175,
      align: 'center',
      render: (_, r) => (
        <Flex vertical align="center" gap={2}>
          <Tag
            color={r.yuntuEnabled ? 'green' : 'default'}
            style={{ margin: 0 }}
          >
            {r.yuntuEnabled ? '云图已开通' : '云图关闭'}
          </Tag>
          <Text
            type="secondary"
            style={{ fontSize: 11.5, fontVariantNumeric: 'tabular-nums' }}
          >
            余 {Number(r.aiAvailablePoints ?? 0).toFixed(1)} /{' '}
            {Number(r.aiQuotaPoints ?? 0).toFixed(1)} 积分
          </Text>
        </Flex>
      ),
    },
    {
      title: '状态',
      width: 95,
      align: 'center',
      render: (_, r) => (
        <Flex justify="center" align="center" gap={6}>
          <Switch
            size="small"
            checked={r.status === 1}
            disabled={r.id === currentUserId}
            onChange={async (checked) => {
              await adminApi.updateUser(r.id, {
                ...r,
                projectScopes: r.isPlatformAdmin
                  ? '*'
                  : r.resolvedProjects.join(','),
                allowedProjects: r.resolvedProjects,
                status: checked ? 1 : 0,
              });
              message.success(checked ? '账号已启用' : '账号已停用');
              await reload();
            }}
          />
          <Text
            style={{
              fontSize: 12,
              color:
                r.status === 1
                  ? 'var(--ant-green-8)'
                  : 'var(--ant-color-text-secondary)',
            }}
          >
            {r.status === 1 ? '启用' : '停用'}
          </Text>
        </Flex>
      ),
    },
    {
      title: '最近登录',
      width: 140,
      align: 'center',
      render: (_, r) =>
        r.lastLoginAt ? (
          <Text style={{ fontSize: 12.5, fontVariantNumeric: 'tabular-nums' }}>
            {dayjs(r.lastLoginAt).format('YYYY-MM-DD HH:mm')}
          </Text>
        ) : (
          <Text type="secondary" style={{ fontSize: 12.5 }}>
            从未登录
          </Text>
        ),
    },
    {
      title: '操作',
      width: 140,
      align: 'center',
      fixed: 'right',
      render: (_, r) => (
        <Flex justify="center" align="center" gap={10}>
          <a
            onClick={() => {
              setEditingUser(r);
              setModalOpen(true);
            }}
          >
            编辑
          </a>
          <a onClick={() => setResetPwdUser(r)}>
            <KeyOutlined /> 改密
          </a>
          {r.id !== currentUserId && (
            <Popconfirm
              title={`确认删除账号「${r.nickname || r.username}」？`}
              onConfirm={async () => {
                await adminApi.deleteUser(r.id);
                message.success('账号已删除');
                await reload();
              }}
            >
              <a style={{ color: 'var(--ant-red-7)' }}>删除</a>
            </Popconfirm>
          )}
        </Flex>
      ),
    },
  ];

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      <Card
        size="small"
        variant="outlined"
        style={{ borderRadius: 12 }}
        styles={{ body: { padding: '14px 18px' } }}
      >
        <Flex
          justify="space-between"
          align="center"
          wrap
          gap={10}
          style={{ marginBottom: 12 }}
        >
          <Space wrap size={8}>
            <Select
              style={{ width: 148 }}
              value={deptFilter}
              onChange={(v) => {
                setDeptFilter(v);
                setProjFilter('all');
              }}
              options={[
                { label: '全部内部部门', value: 'all' },
                { label: '平台管理部', value: 'platform' },
                ...SUPPLIER_DEPT_ORDER.map((dk) => ({
                  value: dk,
                  label: (
                    <Space size={6} align="center">
                      {SUPPLIER_DEPT_META[dk].icon}
                      <span>{INTERNAL_DEPT_LABEL[dk]}</span>
                    </Space>
                  ),
                })),
              ]}
            />

            <Select
              style={{ width: 140 }}
              disabled={deptFilter === 'platform'}
              value={projFilter}
              onChange={(v) => setProjFilter(v)}
              options={[
                { label: '全部子项目', value: 'all' },
                ...availableProjectOptions,
              ]}
            />

            <Select
              style={{ width: 135 }}
              value={roleFilter}
              onChange={(v) => setRoleFilter(v)}
              options={[
                { label: '全部岗位角色', value: 'ALL' },
                { label: '超级管理员', value: 'admin' },
                { label: '业务主管', value: 'biz_lead' },
                { label: '审核运营', value: 'biz_auditor' },
                { label: '上传运营', value: 'biz_uploader' },
              ]}
            />

            <Select
              style={{ width: 108 }}
              value={statusFilter}
              onChange={(v) => setStatusFilter(v)}
              options={[
                { label: '全部状态', value: 'ALL' },
                { label: '启用中', value: 'ACTIVE' },
                { label: '已停用', value: 'INACTIVE' },
              ]}
            />

            <Input
              style={{ width: 195 }}
              allowClear
              prefix={
                <SearchOutlined
                  style={{ color: 'var(--ant-color-text-secondary)' }}
                />
              }
              placeholder="搜索姓名 / 登录号 / 手机号"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
            />
          </Space>

          <Space wrap size={8}>
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              共 <b>{filteredUsers.length}</b> 人
            </Text>
            <Button
              style={{ height: 32, borderRadius: 8 }}
              onClick={() => history.push('/suppliers/members')}
            >
              供应商账号（{supplierCount}）
            </Button>
            <Button
              type="primary"
              icon={<PlusOutlined />}
              style={{ height: 32, borderRadius: 8 }}
              onClick={() => {
                setEditingUser(null);
                setModalOpen(true);
              }}
            >
              新建内部账号
            </Button>
          </Space>
        </Flex>

        <Table<InternalUserRow>
          bordered
          size="middle"
          rowKey="id"
          loading={isLoading}
          dataSource={filteredUsers}
          pagination={{ pageSize: 15 }}
          scroll={{ x: 980 }}
          locale={{
            emptyText: <Empty description="暂无匹配的内部部门成员账号" />,
          }}
          columns={columns}
        />
      </Card>

      <InternalUserModals
        currentUserId={currentUserId}
        defaultProjects={defaultProjectsForNew}
        defaultScope={defaultScope}
        modalOpen={modalOpen}
        editingUser={editingUser}
        onModalOpenChange={setModalOpen}
        resetPwdUser={resetPwdUser}
        onResetPwdUserChange={setResetPwdUser}
        onSaved={reload}
      />
    </PageContainer>
  );
};

export default UsersPage;
