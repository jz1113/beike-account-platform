import type { ProColumns, ProFormInstance } from '@ant-design/pro-components';
import {
  ModalForm,
  PageContainer,
  ProFormDependency,
  ProFormRadio,
  ProFormSelect,
  ProFormSwitch,
  ProFormText,
  ProTable,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useModel } from '@umijs/max';
import {
  App,
  Avatar,
  Badge,
  Button,
  Card,
  Col,
  Flex,
  Popconfirm,
  Row,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useMemo, useRef, useState } from 'react';
import { BrandLogo } from '@/components';
import { novelApi } from '@/services/novel/api';
import type {
  DeptCode,
  ProjectKey,
  UserProfile,
  UserRole,
} from '@/services/novel/types';

const { Text } = Typography;

interface ProjectOptionMeta {
  key: ProjectKey;
  label: string;
  tagColor: string;
}

interface DeptCardMeta {
  deptCode: Exclude<DeptCode, 'supplier'>;
  deptName: string;
  subLabel: string;
  color: string;
  tagColor: string;
  icon?: React.ReactNode;
  projects: ProjectOptionMeta[];
  scopes: string[];
}

const PROJECT_META_MAP: Record<ProjectKey, ProjectOptionMeta> = {
  quark_account: {
    key: 'quark_account',
    label: '夸克引入',
    tagColor: 'cyan',
  },
  meituan_novel: {
    key: 'meituan_novel',
    label: '美团小说',
    tagColor: 'purple',
  },
  jd_graphic: {
    key: 'jd_graphic',
    label: '京东图文',
    tagColor: 'red',
  },
  jd_video: {
    key: 'jd_video',
    label: '京东视频',
    tagColor: 'volcano',
  },
};

const DEPT_CARDS: DeptCardMeta[] = [
  {
    deptCode: 'platform',
    deptName: '平台管理部',
    subLabel: '全平台总控 · 独占中台与技术中心',
    color: '#1677ff',
    tagColor: 'blue',
    projects: [],
    scopes: ['服务器监控', '全平台日志', '组织与中台管控'],
  },
  {
    deptCode: 'ali',
    deptName: '阿里业务部',
    subLabel: '大厂一级部门 · 下辖夸克引入',
    color: '#13c2c2',
    tagColor: 'cyan',
    icon: <BrandLogo brand="ali" size={20} />,
    projects: [PROJECT_META_MAP.quark_account],
    scopes: ['子项目：夸克引入', '终审与客户交付'],
  },
  {
    deptCode: 'meituan',
    deptName: '美团业务部',
    subLabel: '大厂一级部门 · 小说独立子项目',
    color: '#722ed1',
    tagColor: 'purple',
    icon: <BrandLogo brand="meituan" size={20} />,
    projects: [PROJECT_META_MAP.meituan_novel],
    scopes: ['子项目：美团小说', '书目拆章与上架'],
  },
  {
    deptCode: 'jd',
    deptName: '京东业务部',
    subLabel: '大厂一级部门 · 图文/视频可分可合',
    color: '#e1251b',
    tagColor: 'red',
    icon: <BrandLogo brand="jd" size={20} />,
    projects: [PROJECT_META_MAP.jd_graphic, PROJECT_META_MAP.jd_video],
    scopes: ['子项目：京东图文', '子项目：京东视频'],
  },
];

const DEPT_MAP: Record<string, DeptCardMeta> = Object.fromEntries(
  DEPT_CARDS.map((d) => [d.deptCode, d]),
);

function resolveInternalDeptCode(
  u: UserProfile,
): Exclude<DeptCode, 'supplier'> {
  if (u.role === 'admin' || u.deptCode === 'platform') return 'platform';
  if (u.deptCode === 'ali' || u.deptCode === 'meituan' || u.deptCode === 'jd') {
    return u.deptCode;
  }
  if (u.bizLine === 'quark_account' || u.bizLine === 'quark_supplier') {
    return 'ali';
  }
  if (u.bizLine === 'jd_graphic' || u.bizLine === 'jd_video') return 'jd';
  return 'meituan';
}

function resolveUserAllowedProjects(u: UserProfile): ProjectKey[] {
  if (Array.isArray(u.allowedProjects) && u.allowedProjects.length > 0) {
    return u.allowedProjects as ProjectKey[];
  }
  const dc = resolveInternalDeptCode(u);
  if (dc === 'platform') {
    return ['quark_account', 'meituan_novel', 'jd_graphic', 'jd_video'];
  }
  if (
    u.bizLine === 'quark_account' ||
    u.bizLine === 'meituan_novel' ||
    u.bizLine === 'jd_graphic' ||
    u.bizLine === 'jd_video'
  ) {
    return [u.bizLine];
  }
  return DEPT_MAP[dc]?.projects.map((p) => p.key) || [];
}

function getRoleTag(record: UserProfile): { label: string; color: string } {
  if (record.role === 'admin') {
    return { label: '超级管理员', color: 'blue' };
  }
  const map: Record<UserRole, { label: string; color: string }> = {
    admin: { label: '超级管理员', color: 'blue' },
    biz_lead: { label: '业务主管', color: 'purple' },
    biz_auditor: { label: '审核运营', color: 'cyan' },
    biz_uploader: { label: '上传运营', color: 'green' },
  };
  return map[record.role] || map.biz_uploader;
}

type ModalValues = {
  username: string;
  phone?: string;
  password?: string;
  enabled?: boolean;
  deptType: Exclude<DeptCode, 'supplier'>;
  projectChoice: string; // '*' | ProjectKey
  role: UserRole;
};

const UsersPage: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const { initialState } = useModel('@@initialState');
  const currentUserId = Number(initialState?.currentUser?.userid || 0);
  const formRef = useRef<ProFormInstance>(undefined);

  const { data: users = [], isLoading } = useQuery({
    queryKey: ['admin-users'],
    queryFn: () => novelApi.listUsers(),
  });

  const [deptFilter, setDeptFilter] = useState<
    Exclude<DeptCode, 'supplier'> | 'SHOW_ALL'
  >('SHOW_ALL');
  const [modalOpen, setModalOpen] = useState(false);
  const [editingUser, setEditingUser] = useState<UserProfile | null>(null);
  const [resetPwdUser, setResetPwdUser] = useState<UserProfile | null>(null);

  const reload = async () => {
    await queryClient.invalidateQueries({ queryKey: ['admin-users'] });
  };

  const isExternalSupplier = (u: UserProfile) =>
    u.role !== 'admin' &&
    (u.deptCode === 'supplier' ||
      u.bizLine === 'quark_supplier' ||
      u.orgId > 1);

  const internalUsers = useMemo(
    () => users.filter((u) => !isExternalSupplier(u)),
    [users],
  );
  const supplierCount = useMemo(
    () => users.filter((u) => isExternalSupplier(u)).length,
    [users],
  );

  const deptCounts = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const u of internalUsers) {
      const key = resolveInternalDeptCode(u);
      counts[key] = (counts[key] || 0) + 1;
    }
    return counts;
  }, [internalUsers]);

  const filteredUsers = useMemo(() => {
    if (deptFilter === 'SHOW_ALL') return internalUsers;
    return internalUsers.filter(
      (u) => resolveInternalDeptCode(u) === deptFilter,
    );
  }, [internalUsers, deptFilter]);

  const columns: ProColumns<UserProfile>[] = [
    {
      title: '账号名称',
      dataIndex: 'nickname',
      width: 195,
      render: (_, record) => {
        const dc = resolveInternalDeptCode(record);
        const card = DEPT_MAP[dc] || DEPT_CARDS[1];
        return (
          <Space size={10}>
            <Avatar style={{ backgroundColor: card.color }}>
              {record.nickname?.slice(0, 1) ||
                record.username.slice(0, 1).toUpperCase()}
            </Avatar>
            <div>
              <Space size={6}>
                <Text strong>{record.nickname || record.username}</Text>
                {record.id === currentUserId && (
                  <Tag color="processing">当前</Tag>
                )}
              </Space>
              <div style={{ fontSize: 12, color: '#8c8c8c' }}>
                登录号：{record.username}
              </div>
            </div>
          </Space>
        );
      },
    },
    {
      title: '所属部门',
      dataIndex: 'deptCode',
      width: 145,
      render: (_, record) => {
        const dc = resolveInternalDeptCode(record);
        const card = DEPT_MAP[dc] || DEPT_CARDS[1];
        return <Tag color={card.tagColor}>{card.deptName}</Tag>;
      },
    },
    {
      title: '授权项目范围',
      dataIndex: 'projectScopes',
      width: 230,
      render: (_, record) => {
        const dc = resolveInternalDeptCode(record);
        if (dc === 'platform') {
          return <Tag color="blue">全平台全部项目</Tag>;
        }
        const projs = resolveUserAllowedProjects(record);
        return (
          <Space size={[4, 4]} wrap>
            {record.deptAllProjects && <Tag color="processing">全部项目</Tag>}
            {projs.map((pk) => {
              const pm = PROJECT_META_MAP[pk];
              return (
                <Tag key={pk} color={pm?.tagColor || 'default'}>
                  {pm?.label || pk}
                </Tag>
              );
            })}
          </Space>
        );
      },
    },
    {
      title: '岗位角色',
      dataIndex: 'role',
      width: 130,
      render: (_, record) => {
        const rm = getRoleTag(record);
        return <Tag color={rm.color}>{rm.label}</Tag>;
      },
    },
    {
      title: '手机号',
      dataIndex: 'phone',
      width: 130,
      render: (_, r) => r.phone || <Text type="secondary">-</Text>,
    },
    {
      title: '隔离边界',
      key: 'centerAccess',
      width: 185,
      render: (_, record) => {
        if (record.role === 'admin') {
          return (
            <Space size={4}>
              <Tag color="blue">数据中心</Tag>
              <Tag color="gold">技术中心</Tag>
            </Space>
          );
        }
        return (
          <Text type="secondary" style={{ fontSize: 12 }}>
            跨大厂隔离 · 屏蔽中台
          </Text>
        );
      },
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 90,
      render: (_, record) => (
        <Switch
          checked={record.status === 1}
          disabled={record.id === currentUserId}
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
      width: 180,
      fixed: 'right',
      render: (_, record) =>
        [
          <a
            key="edit"
            onClick={() => {
              setEditingUser(record);
              setModalOpen(true);
            }}
          >
            编辑
          </a>,
          <a key="pwd" onClick={() => setResetPwdUser(record)}>
            改密
          </a>,
          record.id !== currentUserId ? (
            <Popconfirm
              key="del"
              title={`确认删除账号「${record.nickname || record.username}」？`}
              onConfirm={async () => {
                await novelApi.deleteUser(record.id);
                message.success('账号已删除');
                await reload();
              }}
            >
              <a style={{ color: '#ff4d4f' }}>删除</a>
            </Popconfirm>
          ) : null,
        ].filter(Boolean),
    },
  ];

  const defaultDeptForNew: Exclude<DeptCode, 'supplier'> =
    deptFilter !== 'SHOW_ALL' ? deptFilter : 'ali';

  return (
    <PageContainer
      header={{
        title: '内部部门与账号',
        subTitle:
          '四大一级部门（平台管理部 / 阿里 / 美团 / 京东），全部下拉固定选配，各业务供应商统一移至「供应商管理」',
        extra: [
          <Button
            key="suppliers-overview"
            onClick={() => history.push('/suppliers')}
          >
            前往供应商管理（{supplierCount} 个账号）
          </Button>,
        ],
      }}
    >
      <Row gutter={[12, 12]} style={{ marginBottom: 18 }}>
        {DEPT_CARDS.map((card) => {
          const selected = deptFilter === card.deptCode;
          return (
            <Col xs={24} sm={12} xl={6} key={card.deptCode}>
              <Card
                hoverable
                size="small"
                variant="outlined"
                onClick={() =>
                  setDeptFilter((prev) =>
                    prev === card.deptCode ? 'SHOW_ALL' : card.deptCode,
                  )
                }
                style={{
                  height: '100%',
                  borderColor: selected ? card.color : undefined,
                  boxShadow: selected ? `0 0 0 2px ${card.color}22` : undefined,
                }}
              >
                <Flex
                  justify="space-between"
                  align="center"
                  style={{ marginBottom: 8 }}
                >
                  <Space size={8}>
                    {card.icon}
                    <div>
                      <div style={{ fontWeight: 600, fontSize: 13.5 }}>
                        {card.deptName}
                      </div>
                      <Text type="secondary" style={{ fontSize: 11 }}>
                        {card.subLabel}
                      </Text>
                    </div>
                  </Space>
                  <Badge
                    count={`${deptCounts[card.deptCode] || 0}人`}
                    showZero
                    style={{ backgroundColor: card.color }}
                  />
                </Flex>
                <Space size={[4, 4]} wrap>
                  {card.scopes.map((s) => (
                    <Tag key={s} style={{ margin: 0, fontSize: 11 }}>
                      {s}
                    </Tag>
                  ))}
                </Space>
              </Card>
            </Col>
          );
        })}
      </Row>

      <ProTable<UserProfile>
        rowKey="id"
        loading={isLoading}
        columns={columns}
        dataSource={filteredUsers}
        search={false}
        scroll={{ x: 1240 }}
        pagination={{ pageSize: 10 }}
        headerTitle={
          deptFilter === 'SHOW_ALL'
            ? `内部部门成员（${internalUsers.length}）`
            : `${DEPT_MAP[deptFilter]?.deptName}成员（${filteredUsers.length}）`
        }
        options={{ reload: () => void reload(), density: true }}
        toolBarRender={() => [
          deptFilter !== 'SHOW_ALL' ? (
            <Button key="all" onClick={() => setDeptFilter('SHOW_ALL')}>
              显示全部部门
            </Button>
          ) : null,
          <Button
            key="add"
            type="primary"
            onClick={() => {
              setEditingUser(null);
              setModalOpen(true);
            }}
          >
            新建内部账号
          </Button>,
        ]}
      />

      <ModalForm<ModalValues>
        formRef={formRef}
        key={editingUser ? `edit-${editingUser.id}` : `new-${modalOpen}`}
        title={
          editingUser
            ? `编辑账号：${editingUser.nickname || editingUser.username}`
            : '新建内部账号'
        }
        open={modalOpen}
        onOpenChange={setModalOpen}
        width={500}
        modalProps={{ destroyOnHidden: true }}
        initialValues={
          editingUser
            ? (() => {
                const dc = resolveInternalDeptCode(editingUser);
                const allowed = resolveUserAllowedProjects(editingUser);
                return {
                  username: editingUser.username,
                  phone: editingUser.phone,
                  deptType: dc,
                  projectChoice: editingUser.deptAllProjects
                    ? '*'
                    : allowed[0] || '*',
                  role: editingUser.role,
                  enabled: editingUser.status === 1,
                };
              })()
            : {
                deptType: defaultDeptForNew,
                projectChoice: '*',
                role:
                  defaultDeptForNew === 'platform' ? 'admin' : 'biz_auditor',
                password: '123456',
                enabled: true,
              }
        }
        onValuesChange={(changed, all) => {
          if (changed.deptType) {
            const dt = changed.deptType as Exclude<DeptCode, 'supplier'>;
            if (dt === 'platform') {
              formRef.current?.setFieldsValue({
                role: 'admin',
                projectChoice: '*',
              });
            } else {
              formRef.current?.setFieldsValue({
                role:
                  all.role === 'admin'
                    ? 'biz_auditor'
                    : all.role || 'biz_auditor',
                projectChoice: '*',
              });
            }
          }
        }}
        onFinish={async (values) => {
          const dt = values.deptType || 'ali';
          const isPlatAdmin = dt === 'platform' || values.role === 'admin';
          const finalDeptCode: Exclude<DeptCode, 'supplier'> = isPlatAdmin
            ? 'platform'
            : dt;
          const deptMeta = DEPT_MAP[finalDeptCode] || DEPT_CARDS[1];

          let finalRole: UserRole = values.role;
          let projectScopes = '*';
          let primaryBizLine = 'ALL';

          if (isPlatAdmin) {
            finalRole = 'admin';
          } else {
            if (finalRole === 'admin') {
              finalRole = 'biz_auditor';
            }
            const choice = values.projectChoice || '*';
            if (choice === '*') {
              projectScopes = '*';
              primaryBizLine = deptMeta.projects[0]?.key || 'meituan_novel';
            } else {
              projectScopes = choice;
              primaryBizLine = choice;
            }
          }

          const payload: Partial<UserProfile> = {
            ...editingUser,
            username: values.username.trim(),
            nickname: editingUser?.nickname || values.username.trim(),
            phone: values.phone?.trim() || '',
            role: finalRole,
            deptCode: finalDeptCode,
            projectScopes,
            bizLine: primaryBizLine as UserProfile['bizLine'],
            orgId: !isPlatAdmin && finalDeptCode === 'ali' ? 1 : 0,
            groupId: 0,
            avatarColor: editingUser?.avatarColor || deptMeta.color,
            status: editingUser ? (values.enabled ? 1 : 0) : 1,
          };

          if (editingUser) {
            await novelApi.updateUser(editingUser.id, payload);
            message.success('账号权限已更新');
          } else {
            await novelApi.createUser({
              ...payload,
              password: values.password || '123456',
            });
            message.success('新内部账号已创建');
          }
          await reload();
          return true;
        }}
      >
        <Row gutter={12}>
          <Col span={12}>
            <ProFormSelect
              name="deptType"
              label="所属部门"
              rules={[{ required: true, message: '请选择部门' }]}
              options={[
                { label: '平台管理部', value: 'platform' },
                { label: '阿里业务部', value: 'ali' },
                { label: '美团业务部', value: 'meituan' },
                { label: '京东业务部', value: 'jd' },
              ]}
            />
          </Col>

          <ProFormDependency name={['deptType']}>
            {({ deptType }) => {
              if (deptType === 'platform') {
                return (
                  <Col span={12}>
                    <ProFormSelect
                      name="role"
                      label="岗位角色"
                      disabled
                      options={[{ label: '超级管理员', value: 'admin' }]}
                    />
                  </Col>
                );
              }
              const meta =
                DEPT_MAP[deptType as Exclude<DeptCode, 'supplier'>] ||
                DEPT_CARDS[1];
              const projOptions = [
                {
                  label: `全部项目（${meta.projects.map((p) => p.label).join('+')}）`,
                  value: '*',
                },
                ...(meta.projects.length > 1
                  ? meta.projects.map((p) => ({
                      label: `仅看：${p.label}`,
                      value: p.key,
                    }))
                  : []),
              ];
              return (
                <Col span={12}>
                  <ProFormSelect
                    name="projectChoice"
                    label="授权项目"
                    rules={[{ required: true, message: '请选择授权项目' }]}
                    options={projOptions}
                  />
                </Col>
              );
            }}
          </ProFormDependency>
        </Row>

        <ProFormDependency name={['deptType']}>
          {({ deptType }) =>
            deptType !== 'platform' ? (
              <ProFormRadio.Group
                name="role"
                label="岗位角色"
                rules={[{ required: true }]}
                options={[
                  { label: '业务主管', value: 'biz_lead' },
                  { label: '审核运营', value: 'biz_auditor' },
                  { label: '上传运营', value: 'biz_uploader' },
                ]}
              />
            ) : null
          }
        </ProFormDependency>

        <Row gutter={12}>
          <Col span={12}>
            <ProFormText
              name="username"
              label="账号名称"
              disabled={Boolean(editingUser)}
              rules={[{ required: true, message: '请输入账号名称' }]}
            />
          </Col>
          <Col span={12}>
            <ProFormText name="phone" label="手机号（选填）" />
          </Col>
        </Row>

        {!editingUser ? (
          <ProFormText.Password
            name="password"
            label="初始密码"
            rules={[
              { required: true, message: '请输入初始密码' },
              { min: 6, message: '密码至少 6 位' },
            ]}
          />
        ) : (
          <ProFormSwitch
            name="enabled"
            label="账号启用状态"
            disabled={editingUser.id === currentUserId}
          />
        )}
      </ModalForm>

      <ModalForm<{ newPassword: string }>
        key={resetPwdUser ? `pwd-${resetPwdUser.id}` : 'pwd-closed'}
        title={`重置「${resetPwdUser?.nickname || resetPwdUser?.username || ''}」密码`}
        open={Boolean(resetPwdUser)}
        onOpenChange={(open) => !open && setResetPwdUser(null)}
        width={400}
        modalProps={{ destroyOnHidden: true }}
        onFinish={async (values) => {
          if (!resetPwdUser) return false;
          await novelApi.resetUserPassword(resetPwdUser.id, values.newPassword);
          message.success('密码已重置');
          setResetPwdUser(null);
          return true;
        }}
      >
        <ProFormText.Password
          name="newPassword"
          label="新密码（至少 6 位）"
          rules={[
            { required: true, message: '请输入新密码' },
            { min: 6, message: '密码至少 6 位' },
          ]}
        />
      </ModalForm>
    </PageContainer>
  );
};

export default UsersPage;
