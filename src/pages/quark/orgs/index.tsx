import {
  ApartmentOutlined,
  DeleteOutlined,
  EditOutlined,
  KeyOutlined,
  PlusOutlined,
  SearchOutlined,
  ShopOutlined,
  TeamOutlined,
} from '@ant-design/icons';
import {
  ModalForm,
  PageContainer,
  ProFormRadio,
  ProFormSelect,
  ProFormSwitch,
  ProFormText,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess, useModel } from '@umijs/max';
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
  Tabs,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { novelApi } from '@/services/novel/api';
import type { QuarkGroup, QuarkOrg, UserProfile } from '@/services/novel/types';
import { QuarkPillTrack } from '../components/QuarkPillTrack';

const { Text } = Typography;

export interface QuarkOrgsAndMembersPageProps {
  embedded?: boolean;
  /** 指定单独渲染的二级模块；不传时保留双 Tab 兼容模式 */
  section?: 'orgs' | 'members';
  /** 从外部路由 query (?orgId=) 传入的初始机构过滤 */
  initialOrgId?: number;
  /** 内联插入到单行顶栏右侧的业务线切换器等扩展控件 */
  headerExtra?: React.ReactNode;
}

const QuarkOrgsAndMembersPage: React.FC<QuarkOrgsAndMembersPageProps> = ({
  embedded,
  section,
  initialOrgId,
  headerExtra,
}) => {
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const { initialState } = useModel('@@initialState');
  const currentUser = initialState?.currentUser as
    | (API.CurrentUser & { orgId?: number; orgName?: string })
    | undefined;
  const currentUserId = Number(currentUser?.userid || 0);

  const [tab, setTab] = useState<string>(section || 'orgs');
  const [orgKeyword, setOrgKeyword] = useState<string>('');
  const [orgStatusFilter, setOrgStatusFilter] = useState<
    'ALL' | 'ACTIVE' | 'INACTIVE'
  >('ALL');
  const [userOrgFilter, setUserOrgFilter] = useState<number>(initialOrgId || 0);
  const [userGroupFilter, setUserGroupFilter] = useState<number>(0);
  const [userKeyword, setUserKeyword] = useState<string>('');
  const [userRoleFilter, setUserRoleFilter] = useState<string>('ALL');

  useEffect(() => {
    if (initialOrgId !== undefined) {
      setUserOrgFilter(initialOrgId);
      setUserGroupFilter(0);
    }
  }, [initialOrgId]);

  // 机构弹窗（仅贝壳内部可见）
  const [orgModalOpen, setOrgModalOpen] = useState(false);
  const [editingOrg, setEditingOrg] = useState<QuarkOrg | null>(null);

  // 小组弹窗（贝壳内部 & 供应商机构管理员均可见）
  const [groupModalOpen, setGroupModalOpen] = useState(false);
  const [editingGroup, setEditingGroup] = useState<QuarkGroup | null>(null);
  const [presetOrgId, setPresetOrgId] = useState<number | undefined>(undefined);

  // 成员弹窗
  const [userModalOpen, setUserModalOpen] = useState(false);
  const [editingMember, setEditingMember] = useState<UserProfile | null>(null);
  const [resetMember, setResetMember] = useState<UserProfile | null>(null);

  const { data: orgs = [], isLoading: orgsLoading } = useQuery({
    queryKey: ['quark-orgs'],
    queryFn: () => novelApi.listQuarkOrgs(),
  });

  const { data: groups = [] } = useQuery({
    queryKey: ['quark-groups'],
    queryFn: () => novelApi.listQuarkGroups(),
  });

  const { data: members = [], isLoading: membersLoading } = useQuery({
    queryKey: ['quark-org-users', userOrgFilter],
    queryFn: () =>
      novelApi.listQuarkOrgUsers(
        !access.isSupplier && userOrgFilter > 0 ? userOrgFilter : undefined,
      ),
  });

  const { data: analytics } = useQuery({
    queryKey: ['quark-dashboard-analytics', 0],
    queryFn: () => novelApi.getQuarkDashboardAnalytics(),
  });

  const orgAnalyticsMap = useMemo(() => {
    const map = new Map<
      number,
      {
        total: number;
        pendingReview: number;
        customerApproved: number;
        passRate: number;
      }
    >();
    for (const row of analytics?.organizations || []) {
      const rate =
        row.total > 0
          ? Math.round((row.customerApproved / row.total) * 1000) / 10
          : 0;
      map.set(row.orgId, {
        total: row.total,
        pendingReview: row.pendingReview,
        customerApproved: row.customerApproved,
        passRate: rate,
      });
    }
    return map;
  }, [analytics?.organizations]);

  const supplierOrgs = useMemo(
    () => orgs.filter((o) => o.kind === 'SUPPLIER'),
    [orgs],
  );

  // 「供应商管理」页聚焦展示外部合作供应商机构（过滤自营占位卡片）
  const visibleOrgs = useMemo(
    () => (access.isSupplier ? orgs : supplierOrgs),
    [access.isSupplier, orgs, supplierOrgs],
  );

  const filteredOrgs = useMemo(() => {
    const q = orgKeyword.trim().toLowerCase();
    return visibleOrgs.filter((org) => {
      if (orgStatusFilter === 'ACTIVE' && !org.active) return false;
      if (orgStatusFilter === 'INACTIVE' && org.active) return false;
      if (q) {
        const orgGroupNames = groups
          .filter((g) => g.orgId === org.id)
          .map((g) => g.name)
          .join(' ');
        if (!`${org.name} ${orgGroupNames}`.toLowerCase().includes(q)) {
          return false;
        }
      }
      return true;
    });
  }, [visibleOrgs, orgKeyword, orgStatusFilter, groups]);

  const memberCountByOrg = useMemo(() => {
    const map = new Map<number, number>();
    for (const m of members) {
      map.set(m.orgId, (map.get(m.orgId) || 0) + 1);
    }
    return map;
  }, [members]);

  const memberGroupsOptions = useMemo(() => {
    const scopeOrg = access.isSupplier ? currentUser?.orgId : userOrgFilter;
    return groups.filter((g) => (!scopeOrg ? true : g.orgId === scopeOrg));
  }, [groups, access.isSupplier, currentUser?.orgId, userOrgFilter]);

  const filteredMembers = useMemo(() => {
    const q = userKeyword.trim().toLowerCase();
    return members.filter((m) => {
      if (userRoleFilter !== 'ALL' && m.role !== userRoleFilter) return false;
      if (userGroupFilter > 0 && m.groupId !== userGroupFilter) return false;
      if (
        q &&
        !`${m.nickname || ''} ${m.username || ''} ${m.orgName || ''} ${m.groupName || ''}`
          .toLowerCase()
          .includes(q)
      ) {
        return false;
      }
      return true;
    });
  }, [members, userKeyword, userRoleFilter, userGroupFilter]);

  const orgSummaryStats = useMemo(() => {
    const activeCount = visibleOrgs.filter((o) => o.active).length;
    const visibleOrgIds = new Set(visibleOrgs.map((o) => o.id));
    const groupCount = groups.filter((g) => visibleOrgIds.has(g.orgId)).length;
    let totalSubmitted = 0;
    let totalApproved = 0;
    for (const o of visibleOrgs) {
      const st = orgAnalyticsMap.get(o.id);
      totalSubmitted += st?.total ?? o.accountCount ?? 0;
      totalApproved += st?.customerApproved ?? 0;
    }
    return {
      orgCount: visibleOrgs.length,
      activeCount,
      groupCount,
      memberCount: members.length,
      totalSubmitted,
      totalApproved,
    };
  }, [visibleOrgs, groups, orgAnalyticsMap, members.length]);

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['quark-orgs'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-groups'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-org-users'] }),
      queryClient.invalidateQueries({ queryKey: ['admin-users'] }),
    ]);
  };

  const orgsSectionContent = (
    <Card
      size="small"
      variant="outlined"
      style={{ borderRadius: 12 }}
      styles={{ body: { padding: '14px 18px' } }}
    >
      {/* 第一行：标题与轻量汇总胶囊 + 右侧业务切换与新建主操作 */}
      <Flex
        justify="space-between"
        align="center"
        wrap
        gap={12}
        style={{ marginBottom: 12 }}
      >
        <Space size={10} wrap align="center">
          <Text strong style={{ fontSize: 15 }}>
            {access.isSupplier ? '本机构与作业小组' : '合作机构管理'}
          </Text>
          <Space size={6} wrap>
            <Tag color="blue" style={{ margin: 0, borderRadius: 999 }}>
              机构 {orgSummaryStats.orgCount} 家（{orgSummaryStats.activeCount}{' '}
              启用）
            </Tag>
            <Tag style={{ margin: 0, borderRadius: 999 }}>
              二级小组 {orgSummaryStats.groupCount} 个
            </Tag>
            <Tag style={{ margin: 0, borderRadius: 999 }}>
              在册成员 {orgSummaryStats.memberCount} 人
            </Tag>
            <Tag style={{ margin: 0, borderRadius: 999 }}>
              累计提报 {orgSummaryStats.totalSubmitted.toLocaleString()} ·
              客户通过{' '}
              <b style={{ color: '#16a34a' }}>
                {orgSummaryStats.totalApproved.toLocaleString()}
              </b>
            </Tag>
          </Space>
        </Space>

        <Space wrap size={8}>
          {headerExtra}
          <Button
            icon={<PlusOutlined />}
            style={{ height: 34, borderRadius: 8 }}
            onClick={() => {
              setEditingGroup(null);
              setPresetOrgId(
                access.isSupplier ? currentUser?.orgId : supplierOrgs[0]?.id,
              );
              setGroupModalOpen(true);
            }}
          >
            新增二级小组
          </Button>
          {access.canQuarkInternalAudit && (
            <Button
              type="primary"
              style={{ height: 34, borderRadius: 8 }}
              icon={<ShopOutlined />}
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

      {/* 第二行：单行紧凑筛选栏 */}
      <Flex
        justify="space-between"
        align="center"
        wrap
        gap={10}
        style={{
          padding: '10px 0 12px',
          borderTop: '1px solid #f1f5f9',
        }}
      >
        <Space wrap size={8}>
          <Input
            style={{ width: 230 }}
            allowClear
            prefix={<SearchOutlined style={{ color: '#94a3b8' }} />}
            placeholder="搜索机构名称 / 二级小组"
            value={orgKeyword}
            onChange={(e) => setOrgKeyword(e.target.value)}
          />
          <Select
            style={{ width: 135 }}
            value={orgStatusFilter}
            onChange={setOrgStatusFilter}
            options={[
              { label: '全部合作状态', value: 'ALL' },
              { label: '合作启用中', value: 'ACTIVE' },
              { label: '已停用', value: 'INACTIVE' },
            ]}
          />
        </Space>
        <Text type="secondary" style={{ fontSize: 12.5 }}>
          共 <b>{filteredOrgs.length}</b> 家机构
        </Text>
      </Flex>

      {/* 高密度标准机构台账表格 */}
      <Table<QuarkOrg>
        size="middle"
        rowKey="id"
        loading={orgsLoading}
        dataSource={filteredOrgs}
        pagination={false}
        scroll={{ x: 940 }}
        locale={{
          emptyText: <Empty description="暂无匹配的合作机构" />,
        }}
        columns={[
          {
            title: '合作机构',
            width: 170,
            render: (_, org) => (
              <Space size={6} wrap>
                <Text strong style={{ fontSize: 13.5 }}>
                  {org.name}
                </Text>
                <Tag
                  color={org.kind === 'BEIKE' ? 'blue' : 'orange'}
                  style={{ margin: 0, fontSize: 11 }}
                >
                  {org.kind === 'BEIKE' ? '自营' : '供应商'}
                </Tag>
              </Space>
            ),
          },
          {
            title: '状态',
            width: 100,
            render: (_, org) =>
              access.canQuarkInternalAudit && org.kind === 'SUPPLIER' ? (
                <Space size={6}>
                  <Switch
                    size="small"
                    checked={org.active}
                    onChange={async (checked) => {
                      await novelApi.saveQuarkOrg({
                        id: org.id,
                        name: org.name,
                        kind: org.kind,
                        active: checked,
                      });
                      message.success(
                        checked
                          ? `已启用「${org.name}」`
                          : `已停用「${org.name}」`,
                      );
                      await refreshAll();
                    }}
                  />
                  <Text
                    style={{
                      fontSize: 12,
                      color: org.active ? '#16a34a' : '#94a3b8',
                    }}
                  >
                    {org.active ? '合作中' : '停用'}
                  </Text>
                </Space>
              ) : (
                <Tag color={org.active ? 'success' : 'default'}>
                  {org.active ? '合作中' : '已停用'}
                </Tag>
              ),
          },
          {
            title: '下辖二级作业小组',
            render: (_, org) => {
              const orgGroups = groups.filter((g) => g.orgId === org.id);
              return (
                <Space size={[6, 6]} wrap>
                  {orgGroups.map((g) => (
                    <Tag
                      key={g.id}
                      style={{
                        padding: '2px 8px',
                        borderRadius: 999,
                        margin: 0,
                      }}
                    >
                      {g.name}
                      <EditOutlined
                        style={{
                          marginLeft: 6,
                          color: '#64748b',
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
                          await novelApi.deleteQuarkGroup(g.id);
                          message.success('小组已删除');
                          await refreshAll();
                        }}
                      >
                        <DeleteOutlined
                          style={{
                            marginLeft: 5,
                            color: '#ff4d4f',
                            cursor: 'pointer',
                          }}
                        />
                      </Popconfirm>
                    </Tag>
                  ))}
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
            width: 84,
            align: 'right',
            render: (_, org) => {
              const count = memberCountByOrg.get(org.id) ?? 0;
              return !access.isSupplier ? (
                <a
                  style={{
                    fontVariantNumeric: 'tabular-nums',
                    fontWeight: 600,
                  }}
                  onClick={() => {
                    if (section === 'orgs') {
                      history.push(
                        `/suppliers/members?biz=quark_account&orgId=${org.id}`,
                      );
                    } else {
                      setUserOrgFilter(org.id);
                      setTab('members');
                    }
                  }}
                >
                  {count} 人
                </a>
              ) : (
                <span style={{ fontVariantNumeric: 'tabular-nums' }}>
                  {count} 人
                </span>
              );
            },
          },
          {
            title: '累计提报',
            width: 92,
            align: 'right',
            render: (_, org) => {
              const stat = orgAnalyticsMap.get(org.id);
              const totalCount = stat?.total ?? org.accountCount ?? 0;
              return (
                <Text strong style={{ fontVariantNumeric: 'tabular-nums' }}>
                  {totalCount.toLocaleString()}
                </Text>
              );
            },
          },
          {
            title: '待终审',
            width: 80,
            align: 'right',
            render: (_, org) => {
              const stat = orgAnalyticsMap.get(org.id);
              const pendingCount = stat?.pendingReview ?? 0;
              if (pendingCount > 0 && access.canQuarkInternalAudit) {
                return (
                  <Tag
                    color="warning"
                    style={{ margin: 0, cursor: 'pointer', fontWeight: 600 }}
                    onClick={() =>
                      history.push(`/ali/quark/review?orgId=${org.id}`)
                    }
                  >
                    {pendingCount.toLocaleString()}
                  </Tag>
                );
              }
              return (
                <Text
                  type={pendingCount > 0 ? 'warning' : 'secondary'}
                  style={{ fontVariantNumeric: 'tabular-nums' }}
                >
                  {pendingCount.toLocaleString()}
                </Text>
              );
            },
          },
          {
            title: '客户通过 / 通过率',
            width: 132,
            align: 'right',
            render: (_, org) => {
              const stat = orgAnalyticsMap.get(org.id);
              const passedCount = stat?.customerApproved ?? 0;
              const passRate = stat?.passRate ?? 0;
              return (
                <Space size={4} style={{ fontVariantNumeric: 'tabular-nums' }}>
                  <Text strong style={{ color: '#16a34a' }}>
                    {passedCount.toLocaleString()}
                  </Text>
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    ({passRate}%)
                  </Text>
                </Space>
              );
            },
          },
          {
            title: '操作',
            width: 135,
            fixed: 'right',
            render: (_, org) => (
              <Space size={10}>
                {!access.isSupplier && (
                  <a
                    onClick={() => {
                      if (section === 'orgs') {
                        history.push(
                          `/suppliers/members?biz=quark_account&orgId=${org.id}`,
                        );
                      } else {
                        setUserOrgFilter(org.id);
                        setTab('members');
                      }
                    }}
                  >
                    成员
                  </a>
                )}
                {access.canQuarkInternalAudit && (
                  <>
                    <a
                      onClick={() => {
                        setEditingOrg(org);
                        setOrgModalOpen(true);
                      }}
                    >
                      编辑
                    </a>
                    {org.id !== 1 && access.canDeleteData && (
                      <Popconfirm
                        title={`确认删除机构「${org.name}」？已有业务数据的机构请改为停用。`}
                        onConfirm={async () => {
                          await novelApi.deleteQuarkOrg(org.id);
                          message.success('机构已删除');
                          await refreshAll();
                        }}
                      >
                        <a style={{ color: '#ff4d4f' }}>删除</a>
                      </Popconfirm>
                    )}
                  </>
                )}
              </Space>
            ),
          },
        ]}
      />
    </Card>
  );

  const membersSectionContent = (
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
        gap={12}
        style={{ marginBottom: 14 }}
      >
        <Space wrap size={8}>
          {headerExtra}
          {!access.isSupplier ? (
            <Select
              style={{ width: 175 }}
              allowClear
              placeholder="全部合作机构"
              value={userOrgFilter || undefined}
              onChange={(v) => {
                setUserOrgFilter(v ? Number(v) : 0);
                setUserGroupFilter(0);
              }}
              options={[
                { label: '全部合作机构', value: 0 },
                ...supplierOrgs.map((o) => ({
                  label: o.name,
                  value: o.id,
                })),
              ]}
            />
          ) : (
            <Text strong>
              {currentUser?.orgName || '本机构'}人员账号（
              {filteredMembers.length}）
            </Text>
          )}
          <Select
            style={{ width: 155 }}
            allowClear
            placeholder="全部二级小组"
            value={userGroupFilter || undefined}
            onChange={(v) => setUserGroupFilter(v ? Number(v) : 0)}
            options={[
              { label: '全部二级小组', value: 0 },
              ...memberGroupsOptions.map((g) => ({
                label:
                  !access.isSupplier && !userOrgFilter
                    ? `${g.orgName} / ${g.name}`
                    : g.name,
                value: g.id,
              })),
            ]}
          />
          <Select
            style={{ width: 155 }}
            value={userRoleFilter}
            onChange={setUserRoleFilter}
            options={[
              { label: '全部岗位角色', value: 'ALL' },
              { label: '供应商机构管理员', value: 'biz_lead' },
              { label: '供应商提报专员', value: 'biz_uploader' },
            ]}
          />
          <Input
            style={{ width: 220 }}
            allowClear
            prefix={<SearchOutlined />}
            placeholder="搜索姓名 / 登录账号 / 小组"
            value={userKeyword}
            onChange={(e) => setUserKeyword(e.target.value)}
          />
        </Space>
        <Button
          type="primary"
          icon={<PlusOutlined />}
          onClick={() => {
            setEditingMember(null);
            setUserModalOpen(true);
          }}
        >
          {access.isSupplier ? '新增本机构提报员' : '新增供应商成员'}
        </Button>
      </Flex>

      <Table<UserProfile>
        size="small"
        rowKey="id"
        loading={membersLoading}
        dataSource={filteredMembers}
        locale={{
          emptyText: <Empty description="暂无匹配的成员账号" />,
        }}
        columns={[
          {
            title: '姓名 / 登录账号',
            render: (_, r) => (
              <div>
                <Text strong>{r.nickname}</Text>{' '}
                <Text type="secondary" style={{ fontSize: 12 }}>
                  ({r.username})
                </Text>
              </div>
            ),
          },
          {
            title: '所属机构 / 小组',
            render: (_, r) => (
              <span>
                {r.orgName || '贝壳自营'}
                {r.groupName ? ` / ${r.groupName}` : ''}
              </span>
            ),
          },
          {
            title: '角色权限',
            width: 210,
            render: (_, r) => {
              if (r.bizLine === 'quark_supplier' || r.orgId > 1) {
                return r.role === 'biz_lead' ? (
                  <Tag color="orange">供应商机构管理员</Tag>
                ) : (
                  <Tag color="gold">供应商提报专员</Tag>
                );
              }
              return (
                <Tag color="cyan">
                  贝壳内部 ·{' '}
                  {r.role === 'biz_lead'
                    ? '主管'
                    : r.role === 'biz_auditor'
                      ? '审核运营'
                      : '上传运营'}
                </Tag>
              );
            },
          },
          {
            title: '状态',
            width: 95,
            render: (_, r) => (
              <Switch
                size="small"
                checked={r.status === 1}
                disabled={r.id === currentUserId}
                onChange={async (checked) => {
                  await novelApi.saveQuarkOrgUser({
                    ...r,
                    status: checked ? 1 : 0,
                  });
                  message.success(checked ? '账号已启用' : '账号已停用');
                  await refreshAll();
                }}
              />
            ),
          },
          {
            title: '最近登录',
            width: 145,
            render: (_, r) =>
              r.lastLoginAt
                ? dayjs(r.lastLoginAt).format('YYYY-MM-DD HH:mm')
                : '从未登录',
          },
          {
            title: '操作',
            width: 185,
            render: (_, r) => (
              <Space size={10}>
                <a
                  onClick={() => {
                    setEditingMember(r);
                    setUserModalOpen(true);
                  }}
                >
                  编辑
                </a>
                <a onClick={() => setResetMember(r)}>
                  <KeyOutlined /> 改密
                </a>
                {r.id !== currentUserId && (
                  <Popconfirm
                    title={`确认删除成员「${r.nickname}」？`}
                    onConfirm={async () => {
                      await novelApi.deleteQuarkOrgUser(r.id);
                      message.success('成员已删除');
                      await refreshAll();
                    }}
                  >
                    <a style={{ color: '#ff4d4f' }}>删除</a>
                  </Popconfirm>
                )}
              </Space>
            ),
          },
        ]}
      />
    </Card>
  );

  const inner = (
    <>
      {section === 'orgs' ? (
        orgsSectionContent
      ) : section === 'members' ? (
        membersSectionContent
      ) : (
        <>
          <Card
            variant="outlined"
            styles={{ body: { padding: '12px 18px' } }}
            style={{ marginBottom: 16, borderRadius: 12 }}
          >
            <QuarkPillTrack
              value={tab}
              items={[
                {
                  key: 'orgs',
                  label: access.isSupplier
                    ? '本机构与作业小组'
                    : '合作供应商与小组',
                  count: visibleOrgs.length,
                },
                {
                  key: 'members',
                  label: access.isSupplier
                    ? '本机构提报员管理'
                    : '供应商成员账号',
                  count: members.length,
                },
              ]}
              onChange={setTab}
            />
          </Card>

          <Tabs
            activeKey={tab}
            onChange={setTab}
            tabBarStyle={{ display: 'none' }}
            items={[
              {
                key: 'orgs',
                label: (
                  <span>
                    <ApartmentOutlined />{' '}
                    {access.isSupplier
                      ? '本机构与作业小组'
                      : '合作供应商与小组'}
                  </span>
                ),
                children: orgsSectionContent,
              },
              {
                key: 'members',
                label: (
                  <span>
                    <TeamOutlined />{' '}
                    {access.isSupplier
                      ? '本机构提报员管理'
                      : '供应商与业务部成员'}
                  </span>
                ),
                children: membersSectionContent,
              },
            ]}
          />
        </>
      )}

      {/* 新增 / 编辑合作供应商机构弹窗 */}
      <ModalForm<{ name: string; active: boolean }>
        key={editingOrg ? `org-${editingOrg.id}` : `new-org-${orgModalOpen}`}
        title={
          editingOrg ? `编辑机构：${editingOrg.name}` : '新增合作供应商机构'
        }
        open={orgModalOpen}
        onOpenChange={setOrgModalOpen}
        width={440}
        modalProps={{ destroyOnHidden: true }}
        initialValues={
          editingOrg
            ? { name: editingOrg.name, active: editingOrg.active }
            : { active: true }
        }
        onFinish={async (vals) => {
          await novelApi.saveQuarkOrg({
            id: editingOrg?.id,
            name: vals.name,
            kind: editingOrg?.kind || 'SUPPLIER',
            active: vals.active,
          });
          message.success('合作供应商机构已保存');
          await refreshAll();
          return true;
        }}
      >
        <ProFormText
          name="name"
          label="供应商机构名称"
          rules={[{ required: true }]}
        />
        <ProFormSwitch name="active" label="机构合作启用状态" />
      </ModalForm>

      {/* 新增 / 编辑二级小组弹窗 */}
      <ModalForm<{ orgId: number; name: string }>
        key={
          editingGroup ? `grp-${editingGroup.id}` : `new-grp-${groupModalOpen}`
        }
        title={editingGroup ? '编辑二级小组' : '新增二级作业小组'}
        open={groupModalOpen}
        onOpenChange={setGroupModalOpen}
        width={440}
        modalProps={{ destroyOnHidden: true }}
        initialValues={{
          orgId: editingGroup?.orgId || presetOrgId,
          name: editingGroup?.name || '',
        }}
        onFinish={async (vals) => {
          await novelApi.saveQuarkGroup({
            id: editingGroup?.id,
            orgId: access.isSupplier
              ? Number(currentUser?.orgId)
              : Number(vals.orgId),
            name: vals.name,
          });
          message.success('二级小组已保存');
          await refreshAll();
          return true;
        }}
      >
        {!access.isSupplier && (
          <ProFormSelect
            name="orgId"
            label="所属合作供应商机构"
            rules={[{ required: true }]}
            options={supplierOrgs.map((o) => ({ label: o.name, value: o.id }))}
          />
        )}
        <ProFormText
          name="name"
          label="二级小组名称"
          rules={[{ required: true }]}
        />
      </ModalForm>

      {/* 新增 / 编辑供应商成员账号弹窗 */}
      <ModalForm<
        Partial<UserProfile> & { password?: string; enabled?: boolean }
      >
        key={
          editingMember ? `mem-${editingMember.id}` : `new-mem-${userModalOpen}`
        }
        title={
          editingMember
            ? `编辑成员：${editingMember.nickname}`
            : access.isSupplier
              ? '新增本机构提报员子账号'
              : '新增供应商机构成员账号'
        }
        open={userModalOpen}
        onOpenChange={setUserModalOpen}
        width={520}
        modalProps={{ destroyOnHidden: true }}
        initialValues={
          editingMember
            ? {
                ...editingMember,
                enabled: editingMember.status === 1,
              }
            : {
                orgId: access.isSupplier
                  ? currentUser?.orgId
                  : userOrgFilter > 1
                    ? userOrgFilter
                    : supplierOrgs[0]?.id,
                groupId: 0,
                role: 'biz_uploader',
                password: '123456',
                enabled: true,
              }
        }
        onFinish={async (vals) => {
          const finalOrgId = access.isSupplier
            ? Number(currentUser?.orgId)
            : Number(vals.orgId || 0);
          if (finalOrgId <= 1) {
            message.error('请选择一个合作供应商机构');
            return false;
          }
          const uname = String(vals.username || '').trim();
          await novelApi.saveQuarkOrgUser({
            ...editingMember,
            ...vals,
            username: uname,
            nickname: editingMember?.nickname || uname,
            orgId: finalOrgId,
            groupId: Number(vals.groupId || 0),
            status: vals.enabled ? 1 : 0,
          });
          message.success(editingMember ? '成员信息已更新' : '成员账号已创建');
          await refreshAll();
          return true;
        }}
      >
        {!access.isSupplier && (
          <ProFormSelect
            name="orgId"
            label="所属合作供应商机构"
            rules={[{ required: true }]}
            options={supplierOrgs.map((o) => ({ label: o.name, value: o.id }))}
          />
        )}

        <ProFormSelect
          name="groupId"
          label="所属二级作业小组（选填）"
          options={[
            { label: '不限小组', value: 0 },
            ...groups
              .filter((g) =>
                access.isSupplier ? g.orgId === currentUser?.orgId : true,
              )
              .map((g) => ({
                label: access.isSupplier ? g.name : `${g.orgName} / ${g.name}`,
                value: g.id,
              })),
          ]}
        />

        {!access.isSupplier && (
          <ProFormRadio.Group
            name="role"
            label="供应商岗位角色"
            rules={[{ required: true }]}
            options={[
              {
                label: '供应商机构管理员（可管理本机构小组与提报员）',
                value: 'biz_lead',
              },
              {
                label: '供应商提报专员（负责提报与授权登记）',
                value: 'biz_uploader',
              },
            ]}
          />
        )}

        <ProFormText
          name="username"
          label="账号名称"
          disabled={Boolean(editingMember)}
          rules={[{ required: true, message: '请输入账号名称' }]}
        />

        {!editingMember && (
          <ProFormText.Password
            name="password"
            label="初始密码（至少 6 位）"
            rules={[{ required: true }, { min: 6 }]}
          />
        )}

        <ProFormSwitch
          name="enabled"
          label="启用状态"
          disabled={editingMember?.id === currentUserId}
        />
      </ModalForm>

      {/* 重置密码弹窗 */}
      <ModalForm<{ newPassword: string }>
        key={resetMember ? `rp-${resetMember.id}` : 'rp-closed'}
        title={`重置「${resetMember?.nickname || resetMember?.username || ''}」的密码`}
        open={Boolean(resetMember)}
        onOpenChange={(open) => !open && setResetMember(null)}
        width={400}
        modalProps={{ destroyOnHidden: true }}
        onFinish={async (vals) => {
          if (!resetMember) return false;
          await novelApi.resetQuarkOrgUserPassword(
            resetMember.id,
            vals.newPassword,
          );
          message.success('密码已重置');
          setResetMember(null);
          return true;
        }}
      >
        <ProFormText.Password
          name="newPassword"
          label="新登录密码（至少 6 位）"
          rules={[{ required: true }, { min: 6 }]}
        />
      </ModalForm>
    </>
  );

  if (embedded) return inner;
  return (
    <PageContainer
      header={{
        title: access.isSupplier ? '本机构小组与成员' : '供应商管理',
      }}
    >
      {inner}
    </PageContainer>
  );
};

export default QuarkOrgsAndMembersPage;
