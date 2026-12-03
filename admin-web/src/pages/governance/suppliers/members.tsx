import {
  AuditOutlined,
  KeyOutlined,
  PlusOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useAccess, useModel, useSearchParams } from '@umijs/max';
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
import React, { useEffect, useMemo, useState } from 'react';
import { adminApi } from '@/services/manage/admin';
import { governanceApi } from '@/services/manage/governance';
import { quarkApi } from '@/services/manage/quark';
import type { QuarkGroup, UserProfile } from '@/services/manage/types';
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
} from '../components/GovernanceScopeBar';
import { QuotaApprovalsDrawer } from './QuotaApprovalsDrawer';
import { SupplierMemberModals } from './SupplierMemberModals';
import {
  deleteGovernanceSupplierUserUnified,
  saveGovernanceSupplierUserUnified,
  type UnifiedSupplierMemberRow,
  type UnifiedSupplierOrgRow,
} from './supplierGovernanceApi';

const { Text } = Typography;

const GovernanceSuppliersMembersPage: React.FC = () => {
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const [searchParams] = useSearchParams();
  const { initialState } = useModel('@@initialState');
  const currentUser = initialState?.currentUser as
    | (API.CurrentUser & {
        orgId?: number;
        orgName?: string;
        allowedProjects?: string[];
      })
    | undefined;
  const currentUserId = Number(currentUser?.userid || 0);

  const isAdmin = Boolean(access.isAdmin);
  const isSupplier = Boolean(access.isSupplier);
  const canManageAiQuota = Boolean(access.canManageSupplierAiQuota);
  const [approvalsOpen, setApprovalsOpen] = useState(false);

  const allowedProjects = useMemo<ConcreteGovernanceBiz[]>(() => {
    if (isAdmin) return BIZ_SCOPE_ORDER;
    return BIZ_SCOPE_ORDER.filter((pk) => {
      if (pk === 'quark_account') return access.canQuarkManageOrg;
      if (pk === 'meituan_novel') return access.canViewMeituan;
      if (pk === 'jd_graphic') return access.canViewJdGraphic;
      if (pk === 'jd_video') return access.canViewJdVideo;
      return false;
    });
  }, [isAdmin, access]);

  const allowedDepts = useMemo<SupplierDeptKey[]>(() => {
    const set = new Set(allowedProjects.map((p) => BIZ_SCOPE_META[p].deptKey));
    return SUPPLIER_DEPT_ORDER.filter((d) => set.has(d));
  }, [allowedProjects]);

  const orgIdParam = Number(searchParams.get('orgId') || 0);
  const initialOrgId =
    Number.isFinite(orgIdParam) && orgIdParam > 0 ? orgIdParam : 0;

  const [deptFilter, setDeptFilter] = useState<SupplierDeptKey | 'all'>('all');
  const [projFilter, setProjFilter] = useState<ConcreteGovernanceBiz | 'all'>(
    'all',
  );
  const [userOrgFilter, setUserOrgFilter] = useState<number>(initialOrgId);
  const [userGroupFilter, setUserGroupFilter] = useState<number>(0);
  const [userRoleFilter, setUserRoleFilter] = useState<string>('ALL');
  const [userStatusFilter, setUserStatusFilter] = useState<
    'ALL' | 'ACTIVE' | 'INACTIVE'
  >('ALL');
  const [userKeyword, setUserKeyword] = useState<string>('');

  const [userModalOpen, setUserModalOpen] = useState(false);
  const [editingMember, setEditingMember] =
    useState<UnifiedSupplierMemberRow | null>(null);
  const [resetMember, setResetMember] =
    useState<UnifiedSupplierMemberRow | null>(null);
  const [quotaMember, setQuotaMember] =
    useState<UnifiedSupplierMemberRow | null>(null);

  useEffect(() => {
    if (initialOrgId > 0) {
      setUserOrgFilter(initialOrgId);
      setUserGroupFilter(0);
    }
  }, [initialOrgId]);

  const nonQuarkProjects = useMemo(
    () =>
      allowedProjects.filter(
        (p): p is 'meituan_novel' | 'jd_graphic' | 'jd_video' =>
          p !== 'quark_account',
      ),
    [allowedProjects],
  );

  const { data: overview, isLoading: overviewLoading } = useQuery({
    queryKey: ['admin-suppliers-overview', 'members', currentUser?.userid],
    queryFn: ({ signal }) => adminApi.getAdminSuppliersOverview(signal),
    enabled: isAdmin,
  });

  const { data: quarkData, isLoading: quarkLoading } = useQuery({
    queryKey: ['gov-members-quark'],
    queryFn: async () => {
      const [orgs, groups, members] = await Promise.all([
        quarkApi.listQuarkOrgs(),
        quarkApi.listQuarkGroups(),
        quarkApi.listQuarkOrgUsers(),
      ]);
      return { orgs, groups, members };
    },
    enabled: !isAdmin && allowedProjects.includes('quark_account'),
  });

  const { data: nonQuarkData, isLoading: nonQuarkLoading } = useQuery({
    queryKey: ['gov-members-nonquark', nonQuarkProjects],
    queryFn: async () => {
      const results = await Promise.all(
        nonQuarkProjects.map(async (biz) => {
          const [orgs, groups, members] = await Promise.all([
            governanceApi.listBizSuppliers(biz),
            governanceApi.listBizGroups(biz),
            governanceApi.listBizSupplierUsers(biz),
          ]);
          return { biz, orgs, groups, members };
        }),
      );
      return results;
    },
    enabled: !isAdmin && nonQuarkProjects.length > 0,
  });

  const allOrgs = useMemo<UnifiedSupplierOrgRow[]>(() => {
    if (isAdmin) {
      return (overview?.organizations || []).map((o) => {
        const projs = normalizeProjectList(
          o.allowedProjects,
          o.projectScopes,
          o.bizLine,
        );
        return {
          id: o.id,
          name: o.name,
          bizLine: projs[0],
          allowedProjects: projs,
          projectScopes: projs.join(','),
          active: o.active,
          groupCount: o.groupCount,
          userCount: o.userCount,
          totalSubmitted: o.totalSubmitted,
          totalApproved: o.totalApproved,
          totalOnline: o.totalOnline,
          pendingReview: o.pendingReview ?? 0,
          passRate: 0,
          createdAt: o.createdAt,
          kind: 'SUPPLIER',
        };
      });
    }

    const merged = new Map<number, UnifiedSupplierOrgRow>();
    for (const o of quarkData?.orgs || []) {
      if (o.kind !== 'SUPPLIER') continue;
      const projs = normalizeProjectList(
        o.allowedProjects,
        o.projectScopes,
        o.bizLine || 'quark_account',
      );
      merged.set(o.id, {
        id: o.id,
        name: o.name,
        bizLine: projs[0],
        allowedProjects: projs,
        projectScopes: projs.join(','),
        active: o.active,
        groupCount: o.groupCount,
        userCount: o.userCount ?? 0,
        totalSubmitted: o.accountCount,
        totalApproved: 0,
        totalOnline: 0,
        pendingReview: 0,
        passRate: 0,
        createdAt: o.createdAt,
        kind: o.kind,
      });
    }
    for (const chunk of nonQuarkData || []) {
      for (const o of chunk.orgs) {
        if (merged.has(o.id)) continue;
        const projs = normalizeProjectList(
          o.allowedProjects,
          o.projectScopes,
          chunk.biz,
        );
        merged.set(o.id, {
          id: o.id,
          name: o.name,
          bizLine: projs[0],
          allowedProjects: projs,
          projectScopes: projs.join(','),
          active: o.active,
          groupCount: o.groupCount,
          userCount: o.userCount ?? 0,
          totalSubmitted: o.accountCount,
          totalApproved: 0,
          totalOnline: 0,
          pendingReview: 0,
          passRate: 0,
          createdAt: o.createdAt,
          kind: o.kind,
        });
      }
    }
    return Array.from(merged.values());
  }, [isAdmin, overview?.organizations, quarkData?.orgs, nonQuarkData]);

  const activeGroups = useMemo<QuarkGroup[]>(() => {
    if (isAdmin) return overview?.groups || [];
    const groupMap = new Map<number, QuarkGroup>();
    for (const g of quarkData?.groups || []) {
      groupMap.set(g.id, g);
    }
    for (const chunk of nonQuarkData || []) {
      for (const g of chunk.groups) {
        groupMap.set(g.id, g);
      }
    }
    return Array.from(groupMap.values());
  }, [isAdmin, overview?.groups, quarkData?.groups, nonQuarkData]);

  const allMembers = useMemo<UnifiedSupplierMemberRow[]>(() => {
    if (isAdmin) {
      return (overview?.users || []).map((u) => {
        const projs = normalizeProjectList(
          u.allowedProjects,
          u.projectScopes,
          u.supplierBizLine,
        );
        return {
          ...u,
          resolvedBizLine: projs[0],
          resolvedProjects: projs,
        };
      });
    }

    const userMap = new Map<number, UnifiedSupplierMemberRow>();
    const addUser = (u: UserProfile, fallbackBiz: string) => {
      if (userMap.has(u.id)) return;
      const projs = normalizeProjectList(
        u.allowedProjects,
        u.projectScopes,
        fallbackBiz,
      );
      userMap.set(u.id, {
        ...u,
        resolvedBizLine: projs[0],
        resolvedProjects: projs,
      });
    };
    for (const u of quarkData?.members || []) {
      addUser(u, 'quark_account');
    }
    for (const chunk of nonQuarkData || []) {
      for (const u of chunk.members) {
        addUser(u, chunk.biz);
      }
    }
    return Array.from(userMap.values());
  }, [isAdmin, overview?.users, quarkData?.members, nonQuarkData]);

  const availableProjectOptions = useMemo(() => {
    const base =
      deptFilter === 'all'
        ? allowedProjects
        : SUPPLIER_DEPT_META[deptFilter].projects.filter((p) =>
            allowedProjects.includes(p),
          );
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
  }, [deptFilter, allowedProjects]);

  const scopedOrgs = useMemo(() => {
    return allOrgs.filter((o) => {
      if (deptFilter !== 'all') {
        const matchDept = o.allowedProjects.some(
          (p) => BIZ_SCOPE_META[p].deptKey === deptFilter,
        );
        if (!matchDept) return false;
      }
      if (projFilter !== 'all' && !o.allowedProjects.includes(projFilter)) {
        return false;
      }
      return true;
    });
  }, [allOrgs, deptFilter, projFilter]);

  const memberGroupOptions = useMemo(() => {
    const scopeOrg = isSupplier ? currentUser?.orgId : userOrgFilter;
    const allowedOrgIds = new Set(scopedOrgs.map((o) => o.id));
    return activeGroups.filter((g) => {
      if (!allowedOrgIds.has(g.orgId)) return false;
      return !scopeOrg ? true : g.orgId === scopeOrg;
    });
  }, [activeGroups, isSupplier, currentUser?.orgId, userOrgFilter, scopedOrgs]);

  const filteredMembers = useMemo(() => {
    const q = userKeyword.trim().toLowerCase();
    return allMembers.filter((m) => {
      if (deptFilter !== 'all') {
        const matchDept = m.resolvedProjects.some(
          (p) => BIZ_SCOPE_META[p].deptKey === deptFilter,
        );
        if (!matchDept) return false;
      }
      if (projFilter !== 'all' && !m.resolvedProjects.includes(projFilter)) {
        return false;
      }
      if (!isSupplier && userOrgFilter > 0 && m.orgId !== userOrgFilter) {
        return false;
      }
      if (userGroupFilter > 0 && m.groupId !== userGroupFilter) return false;
      if (userRoleFilter !== 'ALL' && m.role !== userRoleFilter) return false;
      if (userStatusFilter === 'ACTIVE' && m.status !== 1) return false;
      if (userStatusFilter === 'INACTIVE' && m.status === 1) return false;
      if (q) {
        const bizLabel = m.resolvedProjects
          .map((p) => getBizScopeMeta(p).label)
          .join(' ');
        if (
          !`${m.nickname || ''} ${m.username || ''} ${m.orgName || ''} ${m.groupName || ''} ${bizLabel}`
            .toLowerCase()
            .includes(q)
        ) {
          return false;
        }
      }
      return true;
    });
  }, [
    allMembers,
    deptFilter,
    projFilter,
    isSupplier,
    userOrgFilter,
    userGroupFilter,
    userRoleFilter,
    userStatusFilter,
    userKeyword,
  ]);

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['admin-suppliers-overview'] }),
      queryClient.invalidateQueries({ queryKey: ['gov-members-quark'] }),
      queryClient.invalidateQueries({ queryKey: ['gov-members-nonquark'] }),
      queryClient.invalidateQueries({ queryKey: ['gov-orgs-quark'] }),
      queryClient.invalidateQueries({ queryKey: ['gov-orgs-nonquark'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-org-users'] }),
      queryClient.invalidateQueries({ queryKey: ['biz-supplier-users'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-orgs'] }),
      queryClient.invalidateQueries({ queryKey: ['biz-suppliers'] }),
      queryClient.invalidateQueries({ queryKey: ['admin-users'] }),
    ]);
  };

  const isLoading = isAdmin ? overviewLoading : quarkLoading || nonQuarkLoading;

  const columns: ColumnsType<UnifiedSupplierMemberRow> = [
    {
      title: '成员姓名 / 登录账号',
      width: 195,
      render: (_, r) => {
        const displayName = r.nickname || r.username;
        return (
          <Flex vertical gap={2}>
            <Text strong style={{ fontSize: 13.5 }}>
              {displayName}
            </Text>
            <Text type="secondary" style={{ fontSize: 12 }}>
              登录号：{r.username}
            </Text>
          </Flex>
        );
      },
    },
    {
      title: '授权业务 / 子项目',
      width: 210,
      align: 'center',
      render: (_, r) => (
        <Flex justify="center" wrap gap={6}>
          {r.resolvedProjects.map((pk) => (
            <BizProjectTag
              key={pk}
              bizLine={pk}
              onClick={
                allowedProjects.length > 1
                  ? () => {
                      setDeptFilter(BIZ_SCOPE_META[pk].deptKey);
                      setProjFilter(pk);
                    }
                  : undefined
              }
            />
          ))}
        </Flex>
      ),
    },
    {
      title: '所属机构 / 二级小组',
      width: 190,
      align: 'center',
      render: (_, r) => (
        <Flex justify="center" align="center" gap={6} wrap>
          <Text strong style={{ color: 'var(--ant-volcano-8)' }}>
            {r.orgName || `机构#${r.orgId}`}
          </Text>
          {r.groupName ? (
            <Tag style={{ margin: 0, borderRadius: 999 }}>{r.groupName}</Tag>
          ) : (
            <Text type="secondary" style={{ fontSize: 12 }}>
              未分组
            </Text>
          )}
        </Flex>
      ),
    },
    {
      title: '岗位角色',
      width: 140,
      align: 'center',
      render: (_, r) => {
        if (r.role === 'biz_lead') {
          return (
            <Tag color="orange" style={{ margin: 0 }}>
              机构管理员
            </Tag>
          );
        }
        if (r.role === 'biz_auditor') {
          return (
            <Tag color="cyan" style={{ margin: 0 }}>
              审核
            </Tag>
          );
        }
        return (
          <Tag color="gold" style={{ margin: 0 }}>
            提报人
          </Tag>
        );
      },
    },
    {
      title: '云图白名单 / AI 额度',
      width: 175,
      align: 'center',
      render: (_, r) => (
        <Flex vertical align="center" gap={2}>
          <Tag
            color={r.yuntuEnabled ? 'purple' : 'default'}
            style={{ margin: 0 }}
          >
            {r.yuntuEnabled ? '特批白名单' : '默认禁用'}
          </Tag>
          <Text
            type="secondary"
            style={{ fontSize: 11.5, fontVariantNumeric: 'tabular-nums' }}
          >
            {r.yuntuEnabled
              ? `余 ${Number(r.aiAvailablePoints ?? 0).toFixed(1)} / ${Number(r.aiQuotaPoints ?? 0).toFixed(1)}`
              : '0 积分'}
          </Text>
        </Flex>
      ),
    },
    {
      title: '状态',
      width: 105,
      align: 'center',
      render: (_, r) => {
        const peerBlocked =
          isSupplier && r.role === 'biz_lead' && r.id !== currentUserId;
        return (
          <Flex justify="center" align="center" gap={6}>
            <Switch
              size="small"
              checked={r.status === 1}
              disabled={r.id === currentUserId || peerBlocked}
              onChange={async (checked) => {
                await saveGovernanceSupplierUserUnified({
                  ...r,
                  projectScopes: r.resolvedProjects.join(','),
                  allowedProjects: r.resolvedProjects,
                  status: checked ? 1 : 0,
                });
                message.success(checked ? '账号已启用' : '账号已停用');
                await refreshAll();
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
        );
      },
    },
    {
      title: '最近登录',
      width: 155,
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
      width: 165,
      align: 'center',
      fixed: 'right',
      render: (_, r) => {
        const peerBlocked =
          isSupplier && r.role === 'biz_lead' && r.id !== currentUserId;
        if (peerBlocked) {
          return (
            <Text type="secondary" style={{ fontSize: 12 }}>
              同级主理人受保护
            </Text>
          );
        }
        return (
          <Flex justify="center" align="center" gap={10}>
            <a
              onClick={() => {
                setEditingMember(r);
                setUserModalOpen(true);
              }}
            >
              编辑
            </a>
            {canManageAiQuota && (
              <a onClick={() => setQuotaMember(r)}>AI配额</a>
            )}
            <a onClick={() => setResetMember(r)}>
              <KeyOutlined /> 改密
            </a>
            {r.id !== currentUserId && (
              <Popconfirm
                title={`确认删除成员「${r.nickname || r.username}」？`}
                onConfirm={async () => {
                  await deleteGovernanceSupplierUserUnified(r.id);
                  message.success('成员账号已删除');
                  await refreshAll();
                }}
              >
                <a style={{ color: 'var(--ant-red-7)' }}>删除</a>
              </Popconfirm>
            )}
          </Flex>
        );
      },
    },
  ];

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {allowedProjects.length === 0 ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Empty description="当前账号暂无可管理的供应商成员" />
        </Card>
      ) : (
        <>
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
                {!isSupplier && allowedDepts.length > 1 && (
                  <Select
                    style={{ width: 130 }}
                    value={deptFilter}
                    onChange={(v) => {
                      setDeptFilter(v);
                      setProjFilter('all');
                      setUserOrgFilter(0);
                      setUserGroupFilter(0);
                    }}
                    options={[
                      { label: '全部业务线', value: 'all' },
                      ...allowedDepts.map((dk) => ({
                        value: dk,
                        label: (
                          <Space size={6} align="center">
                            {SUPPLIER_DEPT_META[dk].icon}
                            <span>{SUPPLIER_DEPT_META[dk].label}</span>
                          </Space>
                        ),
                      })),
                    ]}
                  />
                )}

                {!isSupplier && availableProjectOptions.length > 1 && (
                  <Select
                    style={{ width: 135 }}
                    value={projFilter}
                    onChange={(v) => {
                      setProjFilter(v);
                      setUserOrgFilter(0);
                      setUserGroupFilter(0);
                    }}
                    options={[
                      { label: '全部子项目', value: 'all' },
                      ...availableProjectOptions,
                    ]}
                  />
                )}

                {!isSupplier ? (
                  <Select
                    style={{ width: 145 }}
                    allowClear
                    placeholder="全部合作机构"
                    value={userOrgFilter || undefined}
                    onChange={(v) => {
                      setUserOrgFilter(v ? Number(v) : 0);
                      setUserGroupFilter(0);
                    }}
                    options={[
                      { label: '全部合作机构', value: 0 },
                      ...scopedOrgs.map((o) => ({
                        label: o.name,
                        value: o.id,
                      })),
                    ]}
                  />
                ) : (
                  <Text strong>{currentUser?.orgName || '本机构'}人员账号</Text>
                )}

                <Select
                  style={{ width: 130 }}
                  allowClear
                  placeholder="全部二级小组"
                  value={userGroupFilter || undefined}
                  onChange={(v) => setUserGroupFilter(v ? Number(v) : 0)}
                  options={[
                    { label: '全部二级小组', value: 0 },
                    ...memberGroupOptions.map((g) => ({
                      label:
                        !isSupplier && !userOrgFilter
                          ? `${g.orgName} / ${g.name}`
                          : g.name,
                      value: g.id,
                    })),
                  ]}
                />

                <Select
                  style={{ width: 132 }}
                  value={userRoleFilter}
                  onChange={setUserRoleFilter}
                  options={[
                    { label: '全部岗位角色', value: 'ALL' },
                    { label: '机构管理员', value: 'biz_lead' },
                    { label: '审核', value: 'biz_auditor' },
                    { label: '提报人', value: 'biz_uploader' },
                  ]}
                />

                <Select
                  style={{ width: 105 }}
                  value={userStatusFilter}
                  onChange={setUserStatusFilter}
                  options={[
                    { label: '全部状态', value: 'ALL' },
                    { label: '启用中', value: 'ACTIVE' },
                    { label: '已停用', value: 'INACTIVE' },
                  ]}
                />

                <Input
                  style={{ width: 175 }}
                  allowClear
                  prefix={
                    <SearchOutlined
                      style={{ color: 'var(--ant-color-text-secondary)' }}
                    />
                  }
                  placeholder="搜索姓名 / 登录号 / 机构"
                  value={userKeyword}
                  onChange={(e) => setUserKeyword(e.target.value)}
                />
              </Space>

              <Space wrap size={8}>
                <Text type="secondary" style={{ fontSize: 12.5 }}>
                  共 <b>{filteredMembers.length}</b> 人
                </Text>
                {isAdmin && (
                  <Button
                    icon={<AuditOutlined />}
                    style={{ height: 32, borderRadius: 8 }}
                    onClick={() => setApprovalsOpen(true)}
                  >
                    待审批额度申请
                  </Button>
                )}
                <Button
                  type="primary"
                  icon={<PlusOutlined />}
                  disabled={allOrgs.length === 0}
                  style={{ height: 32, borderRadius: 8 }}
                  onClick={() => {
                    setEditingMember(null);
                    setUserModalOpen(true);
                  }}
                >
                  {isSupplier ? '新增本机构提报员' : '新增供应商成员'}
                </Button>
              </Space>
            </Flex>

            <Table<UnifiedSupplierMemberRow>
              bordered
              size="middle"
              rowKey="id"
              loading={isLoading}
              dataSource={filteredMembers}
              pagination={{ pageSize: 15 }}
              scroll={{ x: 1170 }}
              locale={{
                emptyText: (
                  <Empty description="暂无匹配的供应商成员账号，先创建合作机构后即可开通" />
                ),
              }}
              columns={columns}
            />
          </Card>

          <SupplierMemberModals
            allowedProjects={allowedProjects}
            defaultDeptKey={deptFilter}
            defaultProjectKey={projFilter}
            isSupplier={isSupplier}
            currentUserId={currentUserId}
            supplierOrgId={currentUser?.orgId}
            userOrgFilter={userOrgFilter}
            orgs={allOrgs}
            groups={activeGroups}
            userModalOpen={userModalOpen}
            editingMember={editingMember}
            onUserModalOpenChange={setUserModalOpen}
            resetMember={resetMember}
            onResetMemberChange={setResetMember}
            quotaMember={quotaMember}
            onQuotaMemberChange={setQuotaMember}
            canManageAiQuota={canManageAiQuota}
            onSaved={refreshAll}
          />

          {isAdmin && (
            <QuotaApprovalsDrawer
              open={approvalsOpen}
              onClose={() => setApprovalsOpen(false)}
              onReviewed={refreshAll}
            />
          )}
        </>
      )}
    </PageContainer>
  );
};

export default GovernanceSuppliersMembersPage;
