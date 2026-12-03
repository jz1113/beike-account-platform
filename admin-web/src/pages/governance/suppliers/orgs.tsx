import {
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  SearchOutlined,
  ShopOutlined,
} from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess, useLocation, useModel } from '@umijs/max';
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
import React, { useMemo, useState } from 'react';
import { adminApi } from '@/services/manage/admin';
import { governanceApi } from '@/services/manage/governance';
import { quarkApi } from '@/services/manage/quark';
import type { QuarkGroup } from '@/services/manage/types';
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
import { pickOrgAiBudget } from './aiBudgetApi';
import { OrgAiBudgetModal } from './OrgAiBudgetModal';
import { SupplierOrgModals } from './SupplierOrgModals';
import {
  deleteGovernanceOrgUnified,
  deleteGroupByBiz,
  saveGovernanceOrgUnified,
  type UnifiedSupplierOrgRow,
} from './supplierGovernanceApi';

const { Text } = Typography;

const GovernanceSuppliersOrgsPage: React.FC = () => {
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const location = useLocation();
  const { initialState } = useModel('@@initialState');
  const currentUser = initialState?.currentUser as
    | (API.CurrentUser & {
        orgId?: number;
        orgName?: string;
        allowedProjects?: string[];
      })
    | undefined;

  const isAdmin = Boolean(access.isAdmin);
  const isSupplier = Boolean(access.isSupplier);
  const [budgetOrg, setBudgetOrg] = useState<UnifiedSupplierOrgRow | null>(
    null,
  );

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

  const params = new URLSearchParams(location.search);
  const bizParam = params.get('biz');
  const projFilter = allowedProjects.find((p) => p === bizParam) ?? 'all';
  const deptParam = params.get('dept');
  const projectDept =
    projFilter === 'all' ? undefined : BIZ_SCOPE_META[projFilter].deptKey;
  const permittedDept = allowedDepts.find((dept) => dept === deptParam);
  const deptFilter =
    deptParam === 'all' ? 'all' : (projectDept ?? permittedDept ?? 'all');
  const changeScope = (
    dept: SupplierDeptKey | 'all',
    project: ConcreteGovernanceBiz | 'all',
  ) => {
    if (dept === deptFilter && project === projFilter) return;
    const next = new URLSearchParams(location.search);
    if (project === 'all') next.delete('biz');
    else next.set('biz', project);
    if (dept === 'all' && project === 'all') next.delete('dept');
    else next.set('dept', dept);
    history.push({
      pathname: location.pathname,
      search: next.toString(),
      hash: location.hash,
    });
  };
  const [orgKeyword, setOrgKeyword] = useState<string>('');
  const [orgStatusFilter, setOrgStatusFilter] = useState<
    'ALL' | 'ACTIVE' | 'INACTIVE'
  >('ALL');
  const [orgModalOpen, setOrgModalOpen] = useState(false);
  const [editingOrg, setEditingOrg] = useState<UnifiedSupplierOrgRow | null>(
    null,
  );
  const [groupModalOpen, setGroupModalOpen] = useState(false);
  const [editingGroup, setEditingGroup] = useState<QuarkGroup | null>(null);
  const [presetOrgId, setPresetOrgId] = useState<number | undefined>(undefined);

  const nonQuarkProjects = useMemo(
    () =>
      allowedProjects.filter(
        (p): p is 'meituan_novel' | 'jd_graphic' | 'jd_video' =>
          p !== 'quark_account',
      ),
    [allowedProjects],
  );

  // 超管走全平台聚合接口；非超管按自身授权项目聚合（支持一机构多业务）
  const { data: overview, isLoading: overviewLoading } = useQuery({
    queryKey: [
      'admin-suppliers-overview',
      'organizations',
      currentUser?.userid,
    ],
    queryFn: ({ signal }) => adminApi.getAdminSupplierDirectory(signal),
    enabled: isAdmin,
  });

  const { data: quarkData, isLoading: quarkLoading } = useQuery({
    queryKey: ['gov-orgs-quark'],
    queryFn: async () => {
      const [orgs, groups, members, analytics] = await Promise.all([
        quarkApi.listQuarkOrgs(),
        quarkApi.listQuarkGroups(),
        quarkApi.listQuarkOrgUsers(),
        quarkApi.getQuarkDashboardAnalytics().catch(() => null),
      ]);
      return { orgs, groups, members, analytics };
    },
    enabled: !isAdmin && allowedProjects.includes('quark_account'),
  });

  const { data: nonQuarkData, isLoading: nonQuarkLoading } = useQuery({
    queryKey: ['gov-orgs-nonquark', nonQuarkProjects],
    queryFn: async () => {
      const results = await Promise.all(
        nonQuarkProjects.map(async (biz) => {
          const [orgs, groups, dash] = await Promise.all([
            governanceApi.listBizSuppliers(biz),
            governanceApi.listBizGroups(biz),
            governanceApi.getBizDashboard(biz).catch(() => null),
          ]);
          return { biz, orgs, groups, dash };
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
        const rate =
          o.totalSubmitted > 0
            ? Math.round((o.totalOnline / o.totalSubmitted) * 1000) / 10
            : 0;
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
          passRate: rate,
          createdAt: o.createdAt,
          kind: 'SUPPLIER',
          ...pickOrgAiBudget(o),
        };
      });
    }

    const merged = new Map<number, UnifiedSupplierOrgRow>();
    if (quarkData) {
      const qkStatMap = new Map<
        number,
        { total: number; pending: number; approved: number; online: number }
      >();
      for (const row of quarkData.analytics?.organizations || []) {
        qkStatMap.set(row.orgId, {
          total: row.total,
          pending: row.pendingReview,
          approved: row.approved ?? 0,
          online: row.customerApproved,
        });
      }
      const userCountMap = new Map<number, number>();
      for (const m of quarkData.members) {
        userCountMap.set(m.orgId, (userCountMap.get(m.orgId) || 0) + 1);
      }
      for (const o of quarkData.orgs) {
        if (!isSupplier && o.kind !== 'SUPPLIER') continue;
        const projs = normalizeProjectList(
          o.allowedProjects,
          o.projectScopes,
          o.bizLine || 'quark_account',
        );
        const st = qkStatMap.get(o.id);
        const submitted = st?.total ?? o.accountCount ?? 0;
        const online = st?.online ?? 0;
        merged.set(o.id, {
          id: o.id,
          name: o.name,
          bizLine: projs[0],
          allowedProjects: projs,
          projectScopes: projs.join(','),
          active: o.active,
          groupCount: o.groupCount,
          userCount: userCountMap.get(o.id) ?? o.userCount ?? 0,
          totalSubmitted: submitted,
          totalApproved: st?.approved ?? 0,
          totalOnline: online,
          pendingReview: st?.pending ?? 0,
          passRate:
            submitted > 0 ? Math.round((online / submitted) * 1000) / 10 : 0,
          createdAt: o.createdAt,
          kind: o.kind,
          ...pickOrgAiBudget(o),
        });
      }
    }

    for (const chunk of nonQuarkData || []) {
      const dashMap = new Map<
        number,
        { total: number; pending: number; approved: number; online: number }
      >();
      for (const s of chunk.dash?.suppliers || []) {
        dashMap.set(s.orgId, {
          total: s.total,
          pending: s.pending,
          approved: s.approved,
          online: s.online,
        });
      }
      for (const o of chunk.orgs) {
        const projs = normalizeProjectList(
          o.allowedProjects,
          o.projectScopes,
          chunk.biz,
        );
        const st = dashMap.get(o.id);
        const submitted = st?.total ?? o.accountCount ?? 0;
        const approved = st?.approved ?? 0;
        const online = st?.online ?? 0;
        const pending = st?.pending ?? 0;
        const existing = merged.get(o.id);
        if (existing) {
          existing.totalSubmitted += submitted;
          existing.totalApproved += approved;
          existing.totalOnline += online;
          existing.pendingReview += pending;
          existing.passRate =
            existing.totalSubmitted > 0
              ? Math.round(
                  (existing.totalOnline / existing.totalSubmitted) * 1000,
                ) / 10
              : 0;
        } else {
          merged.set(o.id, {
            id: o.id,
            name: o.name,
            bizLine: projs[0],
            allowedProjects: projs,
            projectScopes: projs.join(','),
            active: o.active,
            groupCount: o.groupCount,
            userCount: o.userCount ?? 0,
            totalSubmitted: submitted,
            totalApproved: approved,
            totalOnline: online,
            pendingReview: pending,
            passRate:
              submitted > 0 ? Math.round((online / submitted) * 1000) / 10 : 0,
            createdAt: o.createdAt,
            kind: o.kind,
            ...pickOrgAiBudget(o),
          });
        }
      }
    }

    return Array.from(merged.values());
  }, [isAdmin, overview?.organizations, quarkData, nonQuarkData, isSupplier]);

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

  const filteredOrgs = useMemo(() => {
    const q = orgKeyword.trim().toLowerCase();
    return allOrgs.filter((org) => {
      if (deptFilter !== 'all') {
        const matchesDept = org.allowedProjects.some(
          (p) => BIZ_SCOPE_META[p].deptKey === deptFilter,
        );
        if (!matchesDept) return false;
      }
      if (projFilter !== 'all' && !org.allowedProjects.includes(projFilter)) {
        return false;
      }
      if (orgStatusFilter === 'ACTIVE' && !org.active) return false;
      if (orgStatusFilter === 'INACTIVE' && org.active) return false;
      if (q) {
        const groupText = activeGroups
          .filter((g) => g.orgId === org.id)
          .map((g) => g.name)
          .join(' ');
        const projText = org.allowedProjects
          .map((p) => getBizScopeMeta(p).label)
          .join(' ');
        if (!`${org.name} ${groupText} ${projText}`.toLowerCase().includes(q)) {
          return false;
        }
      }
      return true;
    });
  }, [
    allOrgs,
    deptFilter,
    projFilter,
    orgStatusFilter,
    orgKeyword,
    activeGroups,
  ]);

  const summaryStats = useMemo(() => {
    const orgIds = new Set(filteredOrgs.map((o) => o.id));
    const groupCount = activeGroups.filter((g) => orgIds.has(g.orgId)).length;
    const memberCount = filteredOrgs.reduce((acc, o) => acc + o.userCount, 0);
    return {
      orgCount: filteredOrgs.length,
      groupCount,
      memberCount,
    };
  }, [filteredOrgs, activeGroups]);

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['admin-suppliers-overview'] }),
      queryClient.invalidateQueries({ queryKey: ['gov-orgs-quark'] }),
      queryClient.invalidateQueries({ queryKey: ['gov-orgs-nonquark'] }),
      queryClient.invalidateQueries({ queryKey: ['gov-members-quark'] }),
      queryClient.invalidateQueries({ queryKey: ['gov-members-nonquark'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-orgs'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-groups'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-org-users'] }),
      queryClient.invalidateQueries({ queryKey: ['biz-suppliers'] }),
      queryClient.invalidateQueries({ queryKey: ['biz-groups'] }),
      queryClient.invalidateQueries({ queryKey: ['biz-supplier-users'] }),
      queryClient.invalidateQueries({ queryKey: ['admin-users'] }),
    ]);
  };

  const canAddOrToggleOrg =
    !isSupplier &&
    (isAdmin || access.canQuarkInternalAudit || access.canAuditData);
  const canDeleteOrg =
    !isSupplier && (isAdmin || access.canDeleteData || access.canAuditData);

  const isLoading = isAdmin ? overviewLoading : quarkLoading || nonQuarkLoading;

  const defaultNewProjects: ConcreteGovernanceBiz[] = useMemo(() => {
    if (projFilter !== 'all') return [projFilter];
    if (deptFilter !== 'all') {
      const deptProjs = SUPPLIER_DEPT_META[deptFilter].projects.filter((p) =>
        allowedProjects.includes(p),
      );
      return deptProjs.length === 1 ? deptProjs : [];
    }
    return allowedProjects.length === 1 ? allowedProjects : [];
  }, [projFilter, deptFilter, allowedProjects]);

  const columns: ColumnsType<UnifiedSupplierOrgRow> = [
    {
      title: '合作机构',
      width: 175,
      render: (_, org) => (
        <Space size={6} wrap align="center">
          <Text strong style={{ fontSize: 13.5 }}>
            {org.name}
          </Text>
          <Tag
            color={org.kind === 'BEIKE' ? 'blue' : 'orange'}
            style={{ margin: 0, fontSize: 11, lineHeight: '18px' }}
          >
            {org.kind === 'BEIKE' ? '自营' : '供应商'}
          </Tag>
        </Space>
      ),
    },
    {
      title: '签约业务 / 子项目',
      width: 215,
      align: 'center',
      render: (_, org) => (
        <Flex justify="center" wrap gap={6}>
          {org.allowedProjects.map((pk) => (
            <BizProjectTag
              key={pk}
              bizLine={pk}
              onClick={
                allowedProjects.length > 1 && allowedProjects.includes(pk)
                  ? () => changeScope(BIZ_SCOPE_META[pk].deptKey, pk)
                  : undefined
              }
            />
          ))}
        </Flex>
      ),
    },
    {
      title: '状态',
      width: 112,
      align: 'center',
      render: (_, org) =>
        canAddOrToggleOrg && org.kind === 'SUPPLIER' ? (
          <Flex justify="center" align="center" gap={6}>
            <Switch
              size="small"
              checked={org.active}
              onChange={async (checked) => {
                await saveGovernanceOrgUnified({
                  id: org.id,
                  name: org.name,
                  kind: org.kind,
                  bizLine: org.allowedProjects[0],
                  projectScopes: org.allowedProjects.join(','),
                  allowedProjects: org.allowedProjects,
                  active: checked,
                });
                message.success(
                  checked ? `已启用「${org.name}」` : `已停用「${org.name}」`,
                );
                await refreshAll();
              }}
            />
            <Text
              style={{
                fontSize: 12,
                color: org.active
                  ? 'var(--ant-green-8)'
                  : 'var(--ant-color-text-secondary)',
              }}
            >
              {org.active ? '合作中' : '停用'}
            </Text>
          </Flex>
        ) : (
          <Tag color={org.active ? 'success' : 'default'} style={{ margin: 0 }}>
            {org.active ? '合作中' : '已停用'}
          </Tag>
        ),
    },
    {
      title: '下辖二级作业小组',
      render: (_, org) => {
        const orgGroups = activeGroups.filter((g) => g.orgId === org.id);
        return (
          <Space size={[6, 6]} wrap align="center">
            {orgGroups.length === 0 ? (
              <Text type="secondary" style={{ fontSize: 12 }}>
                未分组
              </Text>
            ) : (
              orgGroups.map((g) => (
                <Tag
                  key={g.id}
                  style={{
                    padding: '2px 8px',
                    borderRadius: 999,
                    margin: 0,
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 5,
                  }}
                >
                  <span>{g.name}</span>
                  <EditOutlined
                    style={{
                      color: 'var(--ant-color-text-secondary)',
                      cursor: 'pointer',
                    }}
                    onClick={() => {
                      setEditingGroup(g);
                      setPresetOrgId(g.orgId);
                      setGroupModalOpen(true);
                    }}
                  />
                  <Popconfirm
                    title={`确认删除小组「${g.name}」？`}
                    onConfirm={async () => {
                      const targetBiz =
                        org.allowedProjects.find((p) =>
                          allowedProjects.includes(p),
                        ) || org.allowedProjects[0];
                      await deleteGroupByBiz(targetBiz, g.id);
                      message.success('小组已删除');
                      await refreshAll();
                    }}
                  >
                    <DeleteOutlined
                      style={{ color: 'var(--ant-red-7)', cursor: 'pointer' }}
                    />
                  </Popconfirm>
                </Tag>
              ))
            )}
            <Button
              type="dashed"
              size="small"
              shape="round"
              style={{ fontSize: 12, height: 24, paddingInline: 8 }}
              onClick={() => {
                setEditingGroup(null);
                setPresetOrgId(org.id);
                setGroupModalOpen(true);
              }}
            >
              + 加小组
            </Button>
          </Space>
        );
      },
    },
    {
      title: '人员账号',
      width: 96,
      align: 'center',
      render: (_, org) =>
        !isSupplier ? (
          <a
            style={{ fontVariantNumeric: 'tabular-nums', fontWeight: 600 }}
            onClick={() => history.push(`/suppliers/members?orgId=${org.id}`)}
          >
            {org.userCount} 人
          </a>
        ) : (
          <span style={{ fontVariantNumeric: 'tabular-nums' }}>
            {org.userCount} 人
          </span>
        ),
    },
    {
      title: '累计提报 / 供稿',
      width: 135,
      align: 'center',
      render: (_, org) => {
        const singleUnit =
          org.allowedProjects.length === 1
            ? getBizScopeMeta(org.allowedProjects[0]).unitLabel
            : '条';
        return (
          <Text strong style={{ fontVariantNumeric: 'tabular-nums' }}>
            {org.totalSubmitted.toLocaleString()}{' '}
            <Text type="secondary" style={{ fontSize: 11.5, fontWeight: 400 }}>
              {singleUnit}
            </Text>
          </Text>
        );
      },
    },
    {
      title: '内审通过 / 待审',
      width: 165,
      align: 'center',
      render: (_, org) => (
        <Flex
          justify="center"
          align="center"
          gap={6}
          style={{ fontVariantNumeric: 'tabular-nums' }}
        >
          <Text style={{ color: 'var(--ant-green-8)', fontWeight: 600 }}>
            {org.totalApproved.toLocaleString()}
          </Text>
          {org.pendingReview > 0 && (
            <Tag
              color="warning"
              style={{
                margin: 0,
                fontSize: 11,
                lineHeight: '18px',
                cursor:
                  org.allowedProjects.includes('quark_account') &&
                  access.canQuarkInternalAudit
                    ? 'pointer'
                    : 'default',
              }}
              onClick={() => {
                if (
                  org.allowedProjects.includes('quark_account') &&
                  access.canQuarkInternalAudit
                ) {
                  history.push(`/quark/review?orgId=${org.id}`);
                }
              }}
            >
              待 {org.pendingReview}
            </Tag>
          )}
        </Flex>
      ),
    },
    {
      title: '客户通过 / 上架',
      width: 150,
      align: 'center',
      render: (_, org) => (
        <Flex
          justify="center"
          align="center"
          gap={4}
          style={{ fontVariantNumeric: 'tabular-nums' }}
        >
          <Text strong style={{ color: 'var(--ant-green-8)' }}>
            {org.totalOnline.toLocaleString()}
          </Text>
          <Text type="secondary" style={{ fontSize: 12 }}>
            ({org.passRate}%)
          </Text>
        </Flex>
      ),
    },
    {
      title: 'AI 算力预算池（积分）',
      width: 190,
      align: 'center',
      render: (_, org) => {
        if (org.kind !== 'SUPPLIER') {
          return <Text type="secondary">—</Text>;
        }
        if (org.aiBudgetPoints === undefined) {
          return (
            <Text type="secondary" style={{ fontSize: 12 }}>
              未设置
            </Text>
          );
        }
        const budget = org.aiBudgetPoints;
        const allocated = org.aiAllocatedPoints ?? 0;
        const remaining =
          org.aiRemainingPoints ?? Math.max(0, budget - allocated);
        return (
          <Flex
            vertical
            align="center"
            gap={2}
            style={{ fontVariantNumeric: 'tabular-nums' }}
          >
            <Text strong>{budget.toFixed(1)}</Text>
            <Text type="secondary" style={{ fontSize: 11.5 }}>
              已划拨 {allocated.toFixed(1)} · 剩余{' '}
              <span
                style={{
                  color:
                    remaining <= 0 ? 'var(--ant-red-7)' : 'var(--ant-green-8)',
                }}
              >
                {remaining.toFixed(1)}
              </span>
            </Text>
          </Flex>
        );
      },
    },
    {
      title: '操作',
      width: 205,
      align: 'center',
      fixed: 'right',
      render: (_, org) => (
        <Flex justify="center" align="center" gap={10}>
          {isAdmin && org.kind === 'SUPPLIER' && (
            <a onClick={() => setBudgetOrg(org)}>算力预算池</a>
          )}
          {!isSupplier && (
            <a
              onClick={() => history.push(`/suppliers/members?orgId=${org.id}`)}
            >
              成员
            </a>
          )}
          {canAddOrToggleOrg && (
            <a
              onClick={() => {
                setEditingOrg(org);
                setOrgModalOpen(true);
              }}
            >
              编辑
            </a>
          )}
          {canDeleteOrg && org.id !== 1 && (
            <Popconfirm
              title={`确认删除机构「${org.name}」？已有业务数据的机构请改为停用。`}
              onConfirm={async () => {
                await deleteGovernanceOrgUnified(org.id);
                message.success('合作机构已删除');
                await refreshAll();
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
      {allowedProjects.length === 0 ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Empty description="当前账号暂无可管理的供应商板块" />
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
                  <Select<SupplierDeptKey | 'all'>
                    aria-label="筛选机构业务线"
                    style={{ width: 138 }}
                    value={deptFilter}
                    onChange={(v) => changeScope(v, 'all')}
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
                  <Select<ConcreteGovernanceBiz | 'all'>
                    aria-label="筛选机构子项目"
                    style={{ width: 145 }}
                    value={projFilter}
                    onChange={(v) => changeScope(deptFilter, v)}
                    options={[
                      { label: '全部子项目', value: 'all' },
                      ...availableProjectOptions,
                    ]}
                  />
                )}

                <Select
                  style={{ width: 130 }}
                  value={orgStatusFilter}
                  onChange={setOrgStatusFilter}
                  options={[
                    { label: '全部合作状态', value: 'ALL' },
                    { label: '合作启用中', value: 'ACTIVE' },
                    { label: '已停用', value: 'INACTIVE' },
                  ]}
                />

                <Input
                  style={{ width: 215 }}
                  allowClear
                  prefix={
                    <SearchOutlined
                      style={{ color: 'var(--ant-color-text-secondary)' }}
                    />
                  }
                  placeholder="搜索机构名称 / 二级小组"
                  value={orgKeyword}
                  onChange={(e) => setOrgKeyword(e.target.value)}
                />
              </Space>

              <Space wrap size={8}>
                <Text type="secondary" style={{ fontSize: 12.5 }}>
                  共 <b>{summaryStats.orgCount}</b> 家机构 ·{' '}
                  <b>{summaryStats.groupCount}</b> 个小组 ·{' '}
                  <b>{summaryStats.memberCount}</b> 人
                </Text>
                <Button
                  icon={<PlusOutlined />}
                  disabled={
                    allOrgs.filter((o) => o.kind === 'SUPPLIER').length === 0
                  }
                  style={{ height: 32, borderRadius: 8 }}
                  onClick={() => {
                    setEditingGroup(null);
                    setPresetOrgId(
                      isSupplier
                        ? currentUser?.orgId
                        : filteredOrgs.find((o) => o.kind === 'SUPPLIER')?.id ||
                            allOrgs.find((o) => o.kind === 'SUPPLIER')?.id,
                    );
                    setGroupModalOpen(true);
                  }}
                >
                  新增二级小组
                </Button>
                {canAddOrToggleOrg && (
                  <Button
                    type="primary"
                    icon={<ShopOutlined />}
                    style={{ height: 32, borderRadius: 8 }}
                    onClick={() => {
                      setEditingOrg(null);
                      setOrgModalOpen(true);
                    }}
                  >
                    新增合作机构
                  </Button>
                )}
              </Space>
            </Flex>

            <Table<UnifiedSupplierOrgRow>
              bordered
              size="middle"
              rowKey="id"
              loading={isLoading}
              dataSource={filteredOrgs}
              pagination={filteredOrgs.length > 15 ? { pageSize: 15 } : false}
              scroll={{ x: 1620 }}
              locale={{
                emptyText: <Empty description="暂无匹配的合作机构" />,
              }}
              columns={columns}
            />
          </Card>

          <SupplierOrgModals
            allowedProjects={allowedProjects}
            defaultNewProjects={defaultNewProjects}
            isSupplier={isSupplier}
            supplierOrgId={currentUser?.orgId}
            orgs={allOrgs}
            orgModalOpen={orgModalOpen}
            editingOrg={editingOrg}
            onOrgModalOpenChange={setOrgModalOpen}
            groupModalOpen={groupModalOpen}
            editingGroup={editingGroup}
            presetOrgId={presetOrgId}
            onGroupModalOpenChange={setGroupModalOpen}
            onSaved={refreshAll}
          />

          {isAdmin && (
            <OrgAiBudgetModal
              org={budgetOrg}
              onClose={() => setBudgetOrg(null)}
              onSaved={refreshAll}
            />
          )}
        </>
      )}
    </PageContainer>
  );
};

export default GovernanceSuppliersOrgsPage;
