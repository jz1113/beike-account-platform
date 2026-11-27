import {
  DeleteOutlined,
  EditOutlined,
  SearchOutlined,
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
  Col,
  Empty,
  Flex,
  Input,
  Popconfirm,
  Row,
  Select,
  Space,
  Statistic,
  Switch,
  Table,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { QuarkPillTrack } from '@/pages/quark/components/QuarkPillTrack';
import { novelApi } from '@/services/novel/api';
import type {
  GovernanceBizLine,
  QuarkGroup,
  QuarkOrg,
  UserProfile,
} from '@/services/novel/types';

const { Text } = Typography;

const BIZ_SUPPLIER_TITLES: Record<GovernanceBizLine, string> = {
  meituan_novel: '美团小说签约版权方 / 供应商',
  jd_graphic: '京东图文外包创作供应商',
  jd_video: '京东短视频制作MCN / 供应商',
};

export interface BizSuppliersViewProps {
  bizLine: GovernanceBizLine;
  embedded?: boolean;
  /** 指定单独渲染的二级模块；不传时保留双 Tab 兼容模式 */
  section?: 'orgs' | 'members';
  /** 从外部路由 query (?orgId=) 传入的初始机构过滤 */
  initialOrgId?: number;
  /** 内联插入到单行顶栏右侧的业务线切换器等扩展控件 */
  headerExtra?: React.ReactNode;
}

export const BizSuppliersView: React.FC<BizSuppliersViewProps> = ({
  bizLine,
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

  const [tab, setTab] = useState<'orgs' | 'members'>(section || 'orgs');
  const [userOrgFilter, setUserOrgFilter] = useState<number>(initialOrgId || 0);
  const [userKeyword, setUserKeyword] = useState<string>('');
  const [userRoleFilter, setUserRoleFilter] = useState<string>('ALL');

  useEffect(() => {
    if (initialOrgId !== undefined) {
      setUserOrgFilter(initialOrgId);
    }
  }, [initialOrgId]);

  const [orgModalOpen, setOrgModalOpen] = useState(false);
  const [editingOrg, setEditingOrg] = useState<QuarkOrg | null>(null);

  const [groupModalOpen, setGroupModalOpen] = useState(false);
  const [editingGroup, setEditingGroup] = useState<QuarkGroup | null>(null);
  const [presetOrgId, setPresetOrgId] = useState<number | undefined>(undefined);

  const [userModalOpen, setUserModalOpen] = useState(false);
  const [editingMember, setEditingMember] = useState<UserProfile | null>(null);
  const [resetMember, setResetMember] = useState<UserProfile | null>(null);

  const { data: suppliers = [], isLoading: orgsLoading } = useQuery({
    queryKey: ['biz-suppliers', bizLine],
    queryFn: () => novelApi.listBizSuppliers(bizLine),
  });

  const { data: groups = [] } = useQuery({
    queryKey: ['biz-groups', bizLine],
    queryFn: () => novelApi.listBizGroups(bizLine),
  });

  const { data: members = [], isLoading: membersLoading } = useQuery({
    queryKey: ['biz-supplier-users', bizLine, userOrgFilter],
    queryFn: () =>
      novelApi.listBizSupplierUsers(
        bizLine,
        !access.isSupplier && userOrgFilter > 0 ? userOrgFilter : undefined,
      ),
  });

  const filteredMembers = useMemo(() => {
    const q = userKeyword.trim().toLowerCase();
    return members.filter((m) => {
      if (userRoleFilter !== 'ALL' && m.role !== userRoleFilter) return false;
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
  }, [members, userKeyword, userRoleFilter]);

  const orgSummaryStats = useMemo(() => {
    const activeCount = suppliers.filter((s) => s.active).length;
    const totalSubmitted = suppliers.reduce(
      (acc, s) => acc + (s.accountCount ?? 0),
      0,
    );
    return {
      orgCount: suppliers.length,
      activeCount,
      groupCount: groups.length,
      memberCount: members.length,
      totalSubmitted,
    };
  }, [suppliers, groups.length, members.length]);

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['biz-suppliers', bizLine] }),
      queryClient.invalidateQueries({ queryKey: ['biz-groups', bizLine] }),
      queryClient.invalidateQueries({
        queryKey: ['biz-supplier-users', bizLine],
      }),
      queryClient.invalidateQueries({ queryKey: ['admin-users'] }),
    ]);
  };

  const orgsSectionContent = (
    <Flex vertical gap={14}>
      <Card
        variant="outlined"
        styles={{ body: { padding: '12px 18px' } }}
        style={{ borderRadius: 12 }}
      >
        <Flex justify="space-between" align="center" wrap gap={12}>
          <Space size={10} wrap>
            <Text strong style={{ fontSize: 15 }}>
              {access.isSupplier ? '本机构与作业小组' : '合作供应商与小组'}
            </Text>
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              {access.isSupplier
                ? '按小组划分机构成员，与平台其他业务隔离'
                : `共 ${suppliers.length} 家合作机构`}
            </Text>
          </Space>
          <Space wrap size={8}>
            {headerExtra}
            <Button
              disabled={suppliers.length === 0}
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => {
                setEditingGroup(null);
                setPresetOrgId(
                  access.isSupplier ? currentUser?.orgId : suppliers[0]?.id,
                );
                setGroupModalOpen(true);
              }}
            >
              新增二级小组
            </Button>
            {!access.isSupplier && (
              <Button
                type="primary"
                style={{
                  height: 36,
                  borderRadius: 9,
                }}
                onClick={() => {
                  setEditingOrg(null);
                  setOrgModalOpen(true);
                }}
              >
                新增合作供应商机构
              </Button>
            )}
          </Space>
        </Flex>
      </Card>

      <Row gutter={[12, 12]}>
        <Col xs={12} sm={6}>
          <Card
            size="small"
            variant="outlined"
            style={{ borderRadius: 12 }}
            styles={{ body: { padding: '12px 16px' } }}
          >
            <Statistic
              title={access.isSupplier ? '当前机构' : '签约合作机构'}
              value={orgSummaryStats.orgCount}
              suffix={
                <Text type="secondary" style={{ fontSize: 12 }}>
                  家（{orgSummaryStats.activeCount} 启用）
                </Text>
              }
            />
          </Card>
        </Col>
        <Col xs={12} sm={6}>
          <Card
            size="small"
            variant="outlined"
            style={{ borderRadius: 12 }}
            styles={{ body: { padding: '12px 16px' } }}
          >
            <Statistic
              title="二级作业小组"
              value={orgSummaryStats.groupCount}
              suffix="个"
            />
          </Card>
        </Col>
        <Col xs={12} sm={6}>
          <Card
            size="small"
            variant="outlined"
            style={{ borderRadius: 12 }}
            styles={{ body: { padding: '12px 16px' } }}
          >
            <Statistic
              title="在册成员账号"
              value={orgSummaryStats.memberCount}
              suffix="人"
            />
          </Card>
        </Col>
        <Col xs={12} sm={6}>
          <Card
            size="small"
            variant="outlined"
            style={{ borderRadius: 12 }}
            styles={{ body: { padding: '12px 16px' } }}
          >
            <Statistic
              title="累计供稿总量"
              value={orgSummaryStats.totalSubmitted}
              suffix="条"
            />
          </Card>
        </Col>
      </Row>

      {suppliers.length === 0 && !orgsLoading ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Empty description="暂无签约供应商机构，点击右上角即可为本业务添加合作供应商" />
        </Card>
      ) : (
        <Row gutter={[14, 14]} align="stretch">
          {suppliers.map((org) => {
            const orgGroups = groups.filter((g) => g.orgId === org.id);
            return (
              <Col xs={24} lg={12} key={org.id}>
                <Card
                  size="small"
                  loading={orgsLoading}
                  variant="outlined"
                  style={{ borderRadius: 12, height: '100%' }}
                  title={
                    <Space size={8}>
                      <Tag color={access.isSupplier ? 'blue' : 'orange'}>
                        {access.isSupplier ? '本机构' : '合作供应商'}
                      </Tag>
                      <Text strong style={{ fontSize: 15 }}>
                        {org.name}
                      </Text>
                      {!org.active && <Tag color="error">已停用</Tag>}
                    </Space>
                  }
                  extra={
                    <Space size={10}>
                      <a
                        onClick={() => {
                          if (section === 'orgs') {
                            history.push(
                              `/suppliers/members?biz=${bizLine}&orgId=${org.id}`,
                            );
                          } else {
                            setUserOrgFilter(org.id);
                            setTab('members');
                          }
                        }}
                      >
                        查看成员
                      </a>
                      <a
                        onClick={() => {
                          setEditingGroup(null);
                          setPresetOrgId(org.id);
                          setGroupModalOpen(true);
                        }}
                      >
                        + 加小组
                      </a>
                      {!access.isSupplier && (
                        <>
                          <a
                            onClick={() => {
                              setEditingOrg(org);
                              setOrgModalOpen(true);
                            }}
                          >
                            编辑
                          </a>
                          <Popconfirm
                            title={`确认删除合作供应商「${org.name}」？`}
                            onConfirm={async () => {
                              await novelApi.deleteBizSupplier(bizLine, org.id);
                              message.success('供应商机构已删除');
                              await refreshAll();
                            }}
                          >
                            <a style={{ color: '#ff4d4f' }}>删除</a>
                          </Popconfirm>
                        </>
                      )}
                    </Space>
                  }
                >
                  <Row gutter={[10, 10]} style={{ marginBottom: 12 }}>
                    <Col span={8}>
                      <div
                        style={{
                          padding: '8px 10px',
                          borderRadius: 8,
                          background: '#f8fafc',
                        }}
                      >
                        <div style={{ fontSize: 11.5, color: '#64748b' }}>
                          累计供稿数
                        </div>
                        <div style={{ fontSize: 16, fontWeight: 700 }}>
                          {org.accountCount.toLocaleString()} 条
                        </div>
                      </div>
                    </Col>
                    <Col span={8}>
                      <div
                        style={{
                          padding: '8px 10px',
                          borderRadius: 8,
                          background: '#eff6ff',
                        }}
                      >
                        <div style={{ fontSize: 11.5, color: '#1d4ed8' }}>
                          绑定成员
                        </div>
                        <div
                          style={{
                            fontSize: 16,
                            fontWeight: 700,
                            color: '#2563eb',
                          }}
                        >
                          {org.userCount ?? 0} 人
                        </div>
                      </div>
                    </Col>
                    <Col span={8}>
                      <div
                        style={{
                          padding: '8px 10px',
                          borderRadius: 8,
                          background: '#ecfdf5',
                        }}
                      >
                        <div style={{ fontSize: 11.5, color: '#047857' }}>
                          二级小组
                        </div>
                        <div
                          style={{
                            fontSize: 16,
                            fontWeight: 700,
                            color: '#059669',
                          }}
                        >
                          {orgGroups.length} 个
                        </div>
                      </div>
                    </Col>
                  </Row>

                  {orgGroups.length === 0 ? (
                    <Flex
                      justify="space-between"
                      align="center"
                      style={{
                        padding: '8px 12px',
                        borderRadius: 8,
                        background: '#f8fafc',
                        border: '1px dashed #e2e8f0',
                      }}
                    >
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        暂未划分二级作业小组
                      </Text>
                      <a
                        style={{ fontSize: 12 }}
                        onClick={() => {
                          setEditingGroup(null);
                          setPresetOrgId(org.id);
                          setGroupModalOpen(true);
                        }}
                      >
                        + 划分小组
                      </a>
                    </Flex>
                  ) : (
                    <>
                      <Text
                        type="secondary"
                        style={{
                          fontSize: 12,
                          display: 'block',
                          marginBottom: 8,
                        }}
                      >
                        下辖二级作业小组（{orgGroups.length} 个）
                      </Text>
                      <Space size={[8, 8]} wrap>
                        {orgGroups.map((g) => (
                          <Tag
                            key={g.id}
                            style={{
                              padding: '3px 10px',
                              borderRadius: 999,
                              margin: 0,
                            }}
                          >
                            {g.name}
                            <EditOutlined
                              style={{ marginLeft: 8, cursor: 'pointer' }}
                              onClick={() => {
                                setEditingGroup(g);
                                setPresetOrgId(g.orgId);
                                setGroupModalOpen(true);
                              }}
                            />
                            <Popconfirm
                              title={`确认删除小组「${g.name}」？`}
                              onConfirm={async () => {
                                await novelApi.deleteBizGroup(bizLine, g.id);
                                message.success('小组已删除');
                                await refreshAll();
                              }}
                            >
                              <DeleteOutlined
                                style={{
                                  marginLeft: 6,
                                  color: '#ff4d4f',
                                  cursor: 'pointer',
                                }}
                              />
                            </Popconfirm>
                          </Tag>
                        ))}
                      </Space>
                    </>
                  )}
                </Card>
              </Col>
            );
          })}
        </Row>
      )}
    </Flex>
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
              style={{ width: 190 }}
              allowClear
              placeholder="全部合作供应商成员"
              value={userOrgFilter || undefined}
              onChange={(v) => setUserOrgFilter(v ? Number(v) : 0)}
              options={[
                { label: '全部合作供应商成员', value: 0 },
                ...suppliers.map((o) => ({
                  label: o.name,
                  value: o.id,
                })),
              ]}
            />
          ) : (
            <Text strong>
              {currentUser?.orgName || '本机构'}提报成员（
              {filteredMembers.length}）
            </Text>
          )}
          <Select
            style={{ width: 155 }}
            value={userRoleFilter}
            onChange={setUserRoleFilter}
            options={[
              { label: '全部岗位角色', value: 'ALL' },
              { label: '供应商机构管理员', value: 'biz_lead' },
              { label: '供应商提报员', value: 'biz_uploader' },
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
          disabled={suppliers.length === 0}
          onClick={() => {
            setEditingMember(null);
            setUserModalOpen(true);
          }}
        >
          {access.isSupplier ? '新增本机构提报员' : '开通供应商账号'}
        </Button>
      </Flex>

      <Table<UserProfile>
        size="small"
        rowKey="id"
        loading={membersLoading}
        dataSource={filteredMembers}
        locale={{
          emptyText: (
            <Empty description="暂无匹配的供应商成员账号，先创建合作机构后即可开通" />
          ),
        }}
        columns={[
          {
            title: '姓名 / 登录账号',
            render: (_, r) => (
              <div>
                <Text strong>{r.nickname}</Text>{' '}
                <Text type="secondary">({r.username})</Text>
              </div>
            ),
          },
          {
            title: '所属机构 / 小组',
            render: (_, r) => (
              <span>
                <Tag color="orange">{r.orgName || '-'}</Tag>
                {r.groupName && <Tag>{r.groupName}</Tag>}
              </span>
            ),
          },
          {
            title: '角色',
            width: 155,
            render: (_, r) => (
              <Tag color={r.role === 'biz_lead' ? 'blue' : 'default'}>
                {r.role === 'biz_lead' ? '供应商机构管理员' : '供应商提报员'}
              </Tag>
            ),
          },
          {
            title: '状态',
            width: 85,
            render: (_, r) => (
              <Switch
                size="small"
                checked={r.status === 1}
                disabled={r.id === currentUserId}
                onChange={async (checked) => {
                  await novelApi.saveBizSupplierUser(bizLine, {
                    ...r,
                    status: checked ? 1 : 0,
                  });
                  message.success(checked ? '已启用' : '已停用');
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
                ? dayjs(r.lastLoginAt).format('MM-DD HH:mm')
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
                <a onClick={() => setResetMember(r)}>改密</a>
                {r.id !== currentUserId && (
                  <Popconfirm
                    title={`确认删除成员「${r.nickname}」？`}
                    onConfirm={async () => {
                      await novelApi.deleteBizSupplierUser(bizLine, r.id);
                      message.success('已删除');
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
            <QuarkPillTrack<'orgs' | 'members'>
              value={tab}
              items={[
                {
                  key: 'orgs',
                  label: access.isSupplier
                    ? '本机构与作业小组'
                    : '合作供应商与小组',
                  count: suppliers.length,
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
            onChange={(k) => setTab(k as 'orgs' | 'members')}
            tabBarStyle={{ display: 'none' }}
            items={[
              {
                key: 'orgs',
                label: '供应商与小组',
                children: orgsSectionContent,
              },
              {
                key: 'members',
                label: '供应商成员账号',
                children: membersSectionContent,
              },
            ]}
          />
        </>
      )}

      {/* 新增 / 编辑合作供应商弹窗 */}
      <ModalForm<{ name: string; active: boolean }>
        key={editingOrg ? `org-${editingOrg.id}` : `new-org-${orgModalOpen}`}
        title={
          editingOrg
            ? `编辑合作供应商：${editingOrg.name}`
            : '新增合作供应商机构'
        }
        open={orgModalOpen}
        onOpenChange={setOrgModalOpen}
        width={440}
        modalProps={{ destroyOnHidden: true }}
        initialValues={{
          name: editingOrg?.name || '',
          active: editingOrg ? editingOrg.active : true,
        }}
        onFinish={async (vals) => {
          await novelApi.saveBizSupplier(bizLine, {
            id: editingOrg?.id,
            name: vals.name,
            active: vals.active,
          });
          message.success(editingOrg ? '合作供应商已更新' : '合作供应商已创建');
          await refreshAll();
          return true;
        }}
      >
        <ProFormText
          name="name"
          label="供应商机构名称"
          rules={[{ required: true, message: '请输入机构名称' }]}
        />
        <ProFormSwitch name="active" label="合作启用状态" />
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
          await novelApi.saveBizGroup(bizLine, {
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
            options={suppliers.map((o) => ({ label: o.name, value: o.id }))}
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
              : '开通本业务供应商账号'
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
                    : suppliers[0]?.id,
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
            message.error('请选择合作供应商机构');
            return false;
          }
          const uname = String(vals.username || '').trim();
          await novelApi.saveBizSupplierUser(bizLine, {
            ...editingMember,
            ...vals,
            username: uname,
            nickname: editingMember?.nickname || uname,
            orgId: finalOrgId,
            groupId: Number(vals.groupId || 0),
            status: vals.enabled ? 1 : 0,
          });
          message.success(
            editingMember ? '成员信息已更新' : '供应商账号已开通',
          );
          await refreshAll();
          return true;
        }}
      >
        {!access.isSupplier && (
          <ProFormSelect
            name="orgId"
            label="所属合作供应商机构"
            rules={[{ required: true }]}
            options={suppliers.map((o) => ({ label: o.name, value: o.id }))}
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
                label: '供应商提报员（负责提交业务内容并追踪审核状态）',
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
          await novelApi.resetBizSupplierPassword(
            bizLine,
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
        subTitle: access.isSupplier
          ? `${currentUser?.orgName || '本机构'}小组与提报专员维护`
          : BIZ_SUPPLIER_TITLES[bizLine],
      }}
    >
      {inner}
    </PageContainer>
  );
};
