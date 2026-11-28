import {
  KeyOutlined,
  SafetyCertificateOutlined,
  SettingOutlined,
  UploadOutlined,
  UserOutlined,
} from '@ant-design/icons';
import {
  ProForm,
  ProFormText,
  ProFormTextArea,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess, useModel } from '@umijs/max';
import {
  Alert,
  App,
  Avatar,
  Button,
  Descriptions,
  Divider,
  Flex,
  Modal,
  Spin,
  Tabs,
  Tag,
  Typography,
  Upload,
} from 'antd';
import React, { useEffect, useState } from 'react';
import { clearWorkspaceTabsStorage } from '@/components/WorkspaceTabs';
import { setAuthToken } from '@/requestErrorConfig';
import { novelApi } from '@/services/novel/api';

const { Text } = Typography;

export type AccountModalTab = 'overview' | 'profile' | 'security';

type AccountProfileModalProps = {
  open: boolean;
  initialTab?: AccountModalTab;
  onClose: () => void;
};

const ROLE_NAME_MAP: Record<string, string> = {
  admin: '超级管理员（平台管理部）',
  biz_lead: '业务部负责人',
  biz_auditor: '业务审核运营',
  biz_uploader: '数据提报专员',
};

export const AccountProfileModal: React.FC<AccountProfileModalProps> = ({
  open,
  initialTab = 'overview',
  onClose,
}) => {
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const { initialState, setInitialState } = useModel('@@initialState');
  const currentUser = initialState?.currentUser as
    | (API.CurrentUser & { orgName?: string; groupName?: string })
    | undefined;

  const [activeTab, setActiveTab] = useState<AccountModalTab>(initialTab);
  const [customAvatar, setCustomAvatar] = useState<string>('');

  useEffect(() => {
    if (open) {
      setActiveTab(initialTab);
    }
  }, [open, initialTab]);

  const { data: me, isLoading } = useQuery({
    queryKey: ['auth-me'],
    queryFn: () => novelApi.getMe(),
    enabled: open,
  });

  const displayAvatar =
    customAvatar ||
    (me?.avatarColor?.startsWith('http') || me?.avatarColor?.startsWith('data:')
      ? me.avatarColor
      : currentUser?.avatar || '/logo.png');

  const handleSaveProfile = async (values: {
    nickname: string;
    email?: string;
    phone?: string;
    department?: string;
    title?: string;
    bio?: string;
  }) => {
    await novelApi.updateProfile({
      nickname: values.nickname,
      email: values.email || '',
      phone: values.phone || '',
      department: values.department || me?.department || '',
      title: values.title || '',
      bio: values.bio || '',
      avatarColor: displayAvatar,
    });
    const freshUser = await initialState?.fetchUserInfo?.();
    if (freshUser) {
      setInitialState((s) => ({ ...s, currentUser: freshUser }));
    }
    await queryClient.invalidateQueries({ queryKey: ['auth-me'] });
    message.success('个人资料已保存');
  };

  const handleChangePassword = async (values: {
    oldPassword: string;
    newPassword: string;
    confirmPassword: string;
  }) => {
    if (values.newPassword !== values.confirmPassword) {
      message.error('两次输入的新密码不一致');
      return false;
    }
    await novelApi.changePassword(values.oldPassword, values.newPassword);
    message.success('登录密码已更新，请使用新密码重新登录');
    onClose();
    setAuthToken('');
    Modal.destroyAll();
    clearWorkspaceTabsStorage();
    queryClient.clear();
    setInitialState((s) => ({ ...s, currentUser: undefined }));
    history.replace('/user/login');
    return true;
  };

  return (
    <Modal
      title="个人中心与账号设置"
      open={open}
      onCancel={onClose}
      footer={null}
      width={680}
      centered
      destroyOnHidden
    >
      {isLoading && !me ? (
        <Flex justify="center" align="center" style={{ minHeight: 240 }}>
          <Spin />
        </Flex>
      ) : (
        <Tabs
          activeKey={activeTab}
          onChange={(k) => setActiveTab(k as AccountModalTab)}
          items={[
            {
              key: 'overview',
              label: (
                <span>
                  <UserOutlined style={{ marginRight: 6 }} />
                  个人信息与权限
                </span>
              ),
              children: (
                <div>
                  <Flex
                    align="center"
                    justify="space-between"
                    style={{
                      padding: '12px 16px',
                      background: '#fafafa',
                      borderRadius: 8,
                      marginBottom: 16,
                    }}
                  >
                    <Flex align="center" gap={14}>
                      <Avatar size={56} src={displayAvatar} />
                      <div>
                        <Flex align="center" gap={8}>
                          <Text strong style={{ fontSize: 16 }}>
                            {me?.nickname || currentUser?.name || '-'}
                          </Text>
                          <Tag color={access.isPlatformAdmin ? 'blue' : 'cyan'}>
                            {ROLE_NAME_MAP[access.role || ''] || access.role}
                          </Tag>
                        </Flex>
                        <Text type="secondary" style={{ fontSize: 13 }}>
                          登录账号：{me?.username || '-'}
                          {me?.phone ? ` · 手机：${me.phone}` : ''}
                        </Text>
                      </div>
                    </Flex>
                    <Button
                      size="small"
                      onClick={() => setActiveTab('profile')}
                    >
                      编辑资料
                    </Button>
                  </Flex>

                  <Descriptions bordered column={2} size="small">
                    <Descriptions.Item label="所属部门">
                      {access.isSupplier
                        ? `${access.canViewQuark ? '阿里业务部·夸克引入供应商' : access.canViewMeituan ? '美团业务部·美团小说供应商' : access.canViewJdGraphic ? '京东业务部·图文供应商' : '京东业务部·视频供应商'}${me?.orgName ? ` · ${me.orgName}` : ''}`
                        : me?.department || currentUser?.group || '-'}
                    </Descriptions.Item>
                    <Descriptions.Item label="岗位职务">
                      {me?.title || currentUser?.title || '-'}
                    </Descriptions.Item>
                    {me?.orgName ? (
                      <Descriptions.Item label="绑定合作机构" span={2}>
                        {me.orgName}
                        {me.groupName ? ` · ${me.groupName}` : ''}
                      </Descriptions.Item>
                    ) : null}
                    <Descriptions.Item label="工作邮箱">
                      {me?.email || '未绑定'}
                    </Descriptions.Item>
                    <Descriptions.Item label="联系电话">
                      {me?.phone || '未登记'}
                    </Descriptions.Item>
                    <Descriptions.Item label="授权子项目范围" span={2}>
                      <Flex gap={6} wrap>
                        {access.deptAllProjects && !access.isPlatformAdmin && (
                          <Tag color="processing">本部门全部子项目</Tag>
                        )}
                        {access.canViewAli && (
                          <Tag color={access.isSupplier ? 'orange' : 'cyan'}>
                            {access.isSupplier
                              ? `阿里业务部 · 夸克引入（${me?.orgName || '供应商空间'}）`
                              : '阿里业务部 · 夸克引入'}
                          </Tag>
                        )}
                        {access.canViewMeituan && (
                          <Tag color="purple">美团业务部 · 美团小说</Tag>
                        )}
                        {access.canViewJdGraphic && (
                          <Tag color="red">京东业务部 · 京东图文</Tag>
                        )}
                        {access.canViewJdVideo && (
                          <Tag color="volcano">京东业务部 · 京东视频</Tag>
                        )}
                        {access.canViewDataCenter && (
                          <Tag color="blue">
                            {access.isPlatformAdmin
                              ? 'AI效能中心（全局管理）'
                              : 'AI效能中心（本业务）'}
                          </Tag>
                        )}
                        {access.canViewTechCenter && (
                          <Tag color="gold">API</Tag>
                        )}
                      </Flex>
                    </Descriptions.Item>
                    <Descriptions.Item label="操作权限范围" span={2}>
                      <Flex gap={6} wrap>
                        {access.canUploadData && (
                          <Tag
                            icon={<SafetyCertificateOutlined />}
                            color="success"
                          >
                            数据提报与编辑
                          </Tag>
                        )}
                        {access.canAuditData && (
                          <Tag color="processing">运营终审与导出</Tag>
                        )}
                        {access.canDeleteData && (
                          <Tag color="error">异常档案清理</Tag>
                        )}
                      </Flex>
                    </Descriptions.Item>
                    {me?.bio ? (
                      <Descriptions.Item label="职责备注" span={2}>
                        {me.bio}
                      </Descriptions.Item>
                    ) : null}
                  </Descriptions>
                </div>
              ),
            },
            {
              key: 'profile',
              label: (
                <span>
                  <SettingOutlined style={{ marginRight: 6 }} />
                  基本资料设置
                </span>
              ),
              children: me ? (
                <Flex gap={28} wrap>
                  <div style={{ flex: 1, minWidth: 320 }}>
                    <ProForm
                      layout="vertical"
                      initialValues={me}
                      onFinish={handleSaveProfile}
                      requiredMark={false}
                      submitter={{
                        searchConfig: { submitText: '保存基本资料' },
                        render: (_, dom) => dom[1],
                      }}
                    >
                      <ProFormText
                        name="username"
                        label="登录账号（不可修改）"
                        disabled
                      />
                      <ProFormText
                        name="nickname"
                        label="姓名 / 昵称"
                        rules={[
                          { required: true, message: '请输入姓名或昵称' },
                        ]}
                      />
                      <Flex gap={12}>
                        <div style={{ flex: 1 }}>
                          <ProFormText name="phone" label="联系电话" />
                        </div>
                        <div style={{ flex: 1 }}>
                          <ProFormText
                            name="email"
                            label="工作邮箱"
                            rules={[
                              { type: 'email', message: '邮箱格式不正确' },
                            ]}
                          />
                        </div>
                      </Flex>
                      <Flex gap={12}>
                        <div style={{ flex: 1 }}>
                          <ProFormText
                            name="department"
                            label="所属部门"
                            disabled={!access.isPlatformAdmin}
                          />
                        </div>
                        <div style={{ flex: 1 }}>
                          <ProFormText name="title" label="岗位职务" />
                        </div>
                      </Flex>
                      <ProFormTextArea
                        name="bio"
                        label="个人职责简介"
                        fieldProps={{ rows: 2 }}
                      />
                    </ProForm>
                  </div>

                  <Flex
                    vertical
                    align="center"
                    style={{ width: 150, paddingTop: 12 }}
                  >
                    <Avatar size={84} src={displayAvatar} />
                    <Divider style={{ margin: '14px 0' }} />
                    <Upload
                      accept="image/*"
                      showUploadList={false}
                      beforeUpload={(file) => {
                        const reader = new FileReader();
                        reader.onload = () => {
                          if (typeof reader.result === 'string') {
                            setCustomAvatar(reader.result);
                            message.info(
                              '头像已预览，点击「保存基本资料」生效',
                            );
                          }
                        };
                        reader.readAsDataURL(file);
                        return false;
                      }}
                    >
                      <Button size="small" icon={<UploadOutlined />}>
                        更换头像
                      </Button>
                    </Upload>
                  </Flex>
                </Flex>
              ) : null,
            },
            {
              key: 'security',
              label: (
                <span>
                  <KeyOutlined style={{ marginRight: 6 }} />
                  修改登录密码
                </span>
              ),
              children: (
                <div style={{ maxWidth: 420, paddingTop: 4 }}>
                  {currentUser?.mustChangePwd && (
                    <Alert
                      type="warning"
                      showIcon
                      style={{ marginBottom: 14 }}
                      title="当前账号仍在使用系统初始密码，请立即修改密码以保障数据安全"
                    />
                  )}
                  <ProForm<{
                    oldPassword: string;
                    newPassword: string;
                    confirmPassword: string;
                  }>
                    layout="vertical"
                    onFinish={handleChangePassword}
                    requiredMark={false}
                    submitter={{
                      searchConfig: { submitText: '确认修改密码' },
                      render: (_, dom) => dom[1],
                    }}
                  >
                    <ProFormText.Password
                      name="oldPassword"
                      label="当前登录密码"
                      rules={[{ required: true, message: '请输入当前密码' }]}
                    />
                    <ProFormText.Password
                      name="newPassword"
                      label="新登录密码"
                      rules={[
                        { required: true, message: '请输入新密码' },
                        { min: 6, message: '新密码不少于 6 位' },
                      ]}
                    />
                    <ProFormText.Password
                      name="confirmPassword"
                      label="确认新密码"
                      rules={[{ required: true, message: '请再次输入新密码' }]}
                    />
                  </ProForm>
                </div>
              ),
            },
          ]}
        />
      )}
    </Modal>
  );
};
